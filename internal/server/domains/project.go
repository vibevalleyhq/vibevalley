package domains

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	projectKVNamespace = "project"
	projectKVKey       = "registry"
)

// ProjectService manages first-class logical Projects decoupled from local Git repositories.
// A Project holds 0..N attached Repository names and performs zero disk or git I/O on reads.
type ProjectService struct {
	mu       sync.RWMutex
	store    *Store
	repoSvc  *RepoService
	projects map[protocol.ProjectId]protocol.Project
	seeded   bool
}

// OpenProject creates a ProjectService and loads persisted logical Projects from store.SQL.KV.
func OpenProject(store *Store, repoSvc *RepoService) *ProjectService {
	svc := &ProjectService{
		store:    store,
		repoSvc:  repoSvc,
		projects: make(map[protocol.ProjectId]protocol.Project),
	}
	if store != nil && store.SQL != nil && store.SQL.KV != nil {
		if raw, ok, err := store.SQL.KV.Get(context.Background(), projectKVNamespace, projectKVKey); err == nil && ok {
			var list []protocol.Project
			if json.Unmarshal([]byte(raw), &list) == nil {
				for _, proj := range list {
					if strings.TrimSpace(proj.Id) == "" {
						continue
					}
					proj.Repositories = normalizeRepositoryNames(proj.Repositories)
					svc.projects[proj.Id] = proj
				}
			}
		}
	}
	return svc
}

func (p *ProjectService) persistLocked(ctx context.Context) {
	if p.store == nil || p.store.SQL == nil || p.store.SQL.KV == nil {
		return
	}
	list := p.sortedListLocked()
	raw, err := json.Marshal(list)
	if err != nil {
		return
	}
	_ = p.store.SQL.KV.Put(ctx, projectKVNamespace, projectKVKey, string(raw), p.store.NowMS())
}

func (p *ProjectService) sortedListLocked() []protocol.Project {
	out := make([]protocol.Project, 0, len(p.projects))
	for _, proj := range p.projects {
		proj.Repositories = append([]string(nil), proj.Repositories...)
		out = append(out, proj)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func normalizeRepositoryNames(raw []string) []string {
	if len(raw) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		name := strings.TrimSpace(item)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

// EnsureRepositoryProjects lazily seeds a logical Project for any existing local Repository
// that is not yet attached to any Project (idempotent, runs at most once per startup unless forced).
func (p *ProjectService) EnsureRepositoryProjects(ctx context.Context) {
	p.mu.RLock()
	alreadySeeded := p.seeded
	repoSvc := p.repoSvc
	p.mu.RUnlock()
	if alreadySeeded || repoSvc == nil {
		return
	}
	repos := repoSvc.List(ctx)
	now := p.store.NowMS()

	p.mu.Lock()
	if p.seeded {
		p.mu.Unlock()
		return
	}
	p.seeded = true
	attached := make(map[string]struct{}, len(p.projects))
	for _, proj := range p.projects {
		for _, r := range proj.Repositories {
			attached[r] = struct{}{}
		}
	}
	changed := false
	for _, r := range repos {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			continue
		}
		if _, ok := attached[name]; ok {
			continue
		}
		id := "proj_" + name
		if _, exists := p.projects[id]; exists {
			continue
		}
		def := name
		p.projects[id] = protocol.Project{
			Id:                id,
			Name:              name,
			Repositories:      []string{name},
			DefaultRepository: &def,
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		attached[name] = struct{}{}
		changed = true
	}
	if changed {
		p.persistLocked(ctx)
	}
	p.mu.Unlock()
}

// List returns all logical Projects in deterministic order with zero disk/git I/O once seeded.
func (p *ProjectService) List(ctx context.Context) []protocol.Project {
	p.EnsureRepositoryProjects(ctx)
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.sortedListLocked()
}

// Get returns one logical Project by ID.
func (p *ProjectService) Get(id protocol.ProjectId) (protocol.Project, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	proj, ok := p.projects[id]
	if !ok {
		return protocol.Project{}, false
	}
	proj.Repositories = append([]string(nil), proj.Repositories...)
	return proj, true
}

// Create creates a new logical Project (may have 0, 1, or N attached Repositories).
func (p *ProjectService) Create(ctx context.Context, req protocol.ProjectCreateInput) (protocol.Project, *protocol.ApiError) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "project name is required")
	}
	id := NewID("proj")
	if req.Id != nil && strings.TrimSpace(*req.Id) != "" {
		id = strings.TrimSpace(*req.Id)
	}
	repos := normalizeRepositoryNames(req.Repositories)
	var defRepo *string
	if req.DefaultRepository != nil && strings.TrimSpace(*req.DefaultRepository) != "" {
		v := strings.TrimSpace(*req.DefaultRepository)
		defRepo = &v
		repos = normalizeRepositoryNames(append(repos, v))
	} else if len(repos) > 0 {
		v := repos[0]
		defRepo = &v
	}
	desc := ""
	if req.Description != nil {
		desc = strings.TrimSpace(*req.Description)
	}
	now := p.store.NowMS()
	proj := protocol.Project{
		Id:                id,
		Name:              name,
		Description:       desc,
		Repositories:      repos,
		DefaultRepository: defRepo,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	p.mu.Lock()
	if _, exists := p.projects[id]; exists {
		p.mu.Unlock()
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeRefused, "project already exists: "+id)
	}
	p.projects[id] = proj
	p.persistLocked(ctx)
	p.mu.Unlock()

	p.store.SyncSlices(ctx, protocol.SliceMaskSessions)
	return proj, nil
}

// Update updates a logical Project's metadata or attached Repositories.
func (p *ProjectService) Update(ctx context.Context, req protocol.ProjectUpdateInput) (protocol.Project, *protocol.ApiError) {
	id := strings.TrimSpace(req.Id)
	if id == "" {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "project id is required")
	}
	p.mu.Lock()
	proj, ok := p.projects[id]
	if !ok {
		p.mu.Unlock()
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeNotFound, "project not found: "+id)
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			p.mu.Unlock()
			return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "project name cannot be empty")
		}
		proj.Name = name
	}
	if req.Description != nil {
		proj.Description = strings.TrimSpace(*req.Description)
	}
	if req.Repositories != nil {
		proj.Repositories = normalizeRepositoryNames(*req.Repositories)
	}
	if req.DefaultRepository != nil {
		v := strings.TrimSpace(*req.DefaultRepository)
		if v == "" {
			proj.DefaultRepository = nil
		} else {
			proj.DefaultRepository = &v
			proj.Repositories = normalizeRepositoryNames(append(proj.Repositories, v))
		}
	}
	if proj.DefaultRepository != nil {
		if !slices.Contains(proj.Repositories, *proj.DefaultRepository) {
			if len(proj.Repositories) > 0 {
				v := proj.Repositories[0]
				proj.DefaultRepository = &v
			} else {
				proj.DefaultRepository = nil
			}
		}
	}
	if req.Archived != nil {
		proj.Archived = *req.Archived
	}
	proj.UpdatedAt = p.store.NowMS()
	p.projects[id] = proj
	p.persistLocked(ctx)
	p.mu.Unlock()

	p.store.SyncSlices(ctx, protocol.SliceMaskSessions)
	return proj, nil
}

// Delete removes a logical Project without deleting any Repository files on disk.
func (p *ProjectService) Delete(ctx context.Context, id protocol.ProjectId) *protocol.ApiError {
	id = strings.TrimSpace(id)
	if id == "" {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "project id is required")
	}
	p.mu.Lock()
	if _, ok := p.projects[id]; !ok {
		p.mu.Unlock()
		return protocol.NewApiError(protocol.BizCodeNotFound, "project not found: "+id)
	}
	delete(p.projects, id)
	p.persistLocked(ctx)
	p.mu.Unlock()

	p.store.SyncSlices(ctx, protocol.SliceMaskSessions)
	return nil
}

func buildWorkspaceSessionSubject(req protocol.SessionOpenWorkspaceInput) (protocol.SessionSubject, []protocol.ContextRef, *string) {
	var repositories []string
	addRepo := func(raw string) {
		v := strings.TrimSpace(raw)
		if v == "" || slices.Contains(repositories, v) {
			return
		}
		repositories = append(repositories, v)
	}
	for _, r := range req.Repositories {
		addRepo(r)
	}
	if req.Repository != nil {
		addRepo(*req.Repository)
	}
	if req.Repo != nil {
		addRepo(*req.Repo)
	}
	var primaryRepo *string
	if len(repositories) > 0 {
		r0 := repositories[0]
		primaryRepo = &r0
	}

	var subj protocol.SessionSubject
	bindings := make([]protocol.ContextRef, 0, len(repositories)+1)
	if req.ProjectId != nil && strings.TrimSpace(*req.ProjectId) != "" {
		pid := strings.TrimSpace(*req.ProjectId)
		subj = protocol.SessionSubjectProject(pid)
		bindings = append(bindings, protocol.ContextRefProject(pid))
	} else {
		repoName := ""
		if primaryRepo != nil {
			repoName = *primaryRepo
		}
		subj = protocol.SessionSubjectWorkspace(repoName)
	}
	for _, r := range repositories {
		bindings = append(bindings, protocol.ContextRefRepository(r))
	}
	return subj, bindings, primaryRepo
}

func populateSessionProjectView(v *protocol.SessionView, s protocol.Session) {
	if pid, ok := s.ProjectId(); ok {
		v.ProjectId = &pid
	}
	if repos := s.Repositories(); len(repos) > 0 {
		v.Repositories = repos
		r0 := repos[0]
		v.Repo = &r0
	}
}
