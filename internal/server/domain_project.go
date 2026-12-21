// Package project implements the isolated single-domain logical Project service.
// It explicitly depends only on store.ProjectRepo, kit/core.Clock, an optional repo-listing
// seed provider, and a slice-invalidation hook — zero in-memory shadow map, zero KV blob,
// zero disk/git I/O, zero cross-service imports.
package server

import (
	"context"
	"slices"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// projectDeps declares the explicit, immutable dependencies of the Project service.
type projectDeps struct {
	Repo       *store.ProjectRepo
	Clock      kitcore.Clock
	ListRepos  func(ctx context.Context) []protocol.RepoSummary
	SyncSlices feed.SyncFunc
	BumpDomain feed.BumpFunc
}

// projectService manages first-class logical Projects decoupled from local Git repositories.
// All reads and writes go directly to SQLite through store.ProjectRepo.
type projectService struct {
	seedMu     sync.Mutex
	repo       *store.ProjectRepo
	clock      kitcore.Clock
	listRepos  func(ctx context.Context) []protocol.RepoSummary
	syncSlices feed.SyncFunc
	bumpDomain feed.BumpFunc
	seeded     bool
}

// Open constructs a Project service backed directly by store.ProjectRepo.
func openProjectService(_ context.Context, deps projectDeps) *projectService {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	return &projectService{
		repo:       deps.Repo,
		clock:      clk,
		listRepos:  deps.ListRepos,
		syncSlices: deps.SyncSlices,
		bumpDomain: deps.BumpDomain,
	}
}

func (p *projectService) nowMS() int64 {
	return p.clock.Now().UnixMilli()
}

func (p *projectService) notifySessions(ctx context.Context) {
	p.bumpDomain.Bump(protocol.StampProjects)
	p.syncSlices.Sync(ctx, protocol.SliceMaskSessions)
}

func normalizeRepositoryNames(raw []string) []string {
	if len(raw) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		name := strings.TrimSpace(r)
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
// that is not yet attached to any Project (idempotent, runs at most once per startup).
func (p *projectService) EnsureRepositoryProjects(ctx context.Context) {
	if p.repo == nil || p.listRepos == nil {
		return
	}
	p.seedMu.Lock()
	if p.seeded {
		p.seedMu.Unlock()
		return
	}
	p.seeded = true
	p.seedMu.Unlock()

	repos := p.listRepos(ctx)
	if len(repos) == 0 {
		return
	}
	existing, err := p.repo.List(ctx)
	if err != nil {
		return
	}
	attached := make(map[string]struct{}, len(existing))
	existingIDs := make(map[string]struct{}, len(existing))
	for _, proj := range existing {
		existingIDs[proj.Id] = struct{}{}
		for _, r := range proj.Repositories {
			attached[r] = struct{}{}
		}
	}

	now := p.nowMS()
	var toInsert []protocol.Project
	for _, r := range repos {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			continue
		}
		if _, ok := attached[name]; ok {
			continue
		}
		id := "proj_" + name
		if _, exists := existingIDs[id]; exists {
			continue
		}
		def := name
		toInsert = append(toInsert, protocol.Project{
			Id:                id,
			Name:              name,
			Repositories:      []string{name},
			DefaultRepository: &def,
			CreatedAt:         now,
			UpdatedAt:         now,
		})
		attached[name] = struct{}{}
		existingIDs[id] = struct{}{}
	}
	if len(toInsert) > 0 {
		_ = p.repo.UpsertBatch(ctx, toInsert)
	}
}

// List returns all logical Projects in deterministic order directly from SQLite.
func (p *projectService) List(ctx context.Context) []protocol.Project {
	p.EnsureRepositoryProjects(ctx)
	if p.repo == nil {
		return []protocol.Project{}
	}
	list, err := p.repo.List(ctx)
	if err != nil {
		return []protocol.Project{}
	}
	return list
}

// Get returns one logical Project by ID directly from SQLite.
func (p *projectService) Get(ctx context.Context, id protocol.ProjectId) (protocol.Project, bool) {
	if p.repo == nil {
		return protocol.Project{}, false
	}
	proj, err := p.repo.Get(ctx, id)
	if err != nil || proj == nil {
		return protocol.Project{}, false
	}
	return *proj, true
}

// Create creates a new logical Project (may have 0, 1, or N attached Repositories).
func (p *projectService) Create(ctx context.Context, req protocol.ProjectCreateInput) (protocol.Project, *protocol.ApiError) {
	if p.repo == nil {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInternalError, "project repository not configured")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "project name is required")
	}
	id := kitcore.PrefixedID("proj")
	if req.Id != nil && strings.TrimSpace(*req.Id) != "" {
		id = strings.TrimSpace(*req.Id)
	}
	existing, err := p.repo.Get(ctx, id)
	if err != nil {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing != nil {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeRefused, "project already exists: "+id)
	}

	repos := normalizeRepositoryNames(req.Repositories)
	var defRepo *string
	if req.DefaultRepository != nil && strings.TrimSpace(*req.DefaultRepository) != "" {
		v := strings.TrimSpace(*req.DefaultRepository)
		defRepo = &v
		if !slices.Contains(repos, v) {
			repos = append([]string{v}, repos...)
		}
	} else if len(repos) > 0 {
		v := repos[0]
		defRepo = &v
	}
	desc := ""
	if req.Description != nil {
		desc = strings.TrimSpace(*req.Description)
	}
	now := p.nowMS()
	proj := protocol.Project{
		Id:                id,
		Name:              name,
		Description:       desc,
		Repositories:      repos,
		DefaultRepository: defRepo,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	if err := p.repo.Upsert(ctx, proj); err != nil {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	p.notifySessions(ctx)
	return proj, nil
}

// Update updates a logical Project's metadata or attached Repositories.
func (p *projectService) Update(ctx context.Context, req protocol.ProjectUpdateInput) (protocol.Project, *protocol.ApiError) {
	if p.repo == nil {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInternalError, "project repository not configured")
	}
	id := strings.TrimSpace(req.Id)
	if id == "" {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "project id is required")
	}
	existing, err := p.repo.Get(ctx, id)
	if err != nil {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeNotFound, "project not found: "+id)
	}
	proj := *existing
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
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
	proj.UpdatedAt = p.nowMS()

	if err := p.repo.Upsert(ctx, proj); err != nil {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	p.notifySessions(ctx)
	return proj, nil
}

// Delete removes a logical Project without deleting any Repository files on disk.
func (p *projectService) Delete(ctx context.Context, id protocol.ProjectId) *protocol.ApiError {
	if p.repo == nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, "project repository not configured")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "project id is required")
	}
	deleted, err := p.repo.Delete(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !deleted {
		return protocol.NewApiError(protocol.BizCodeNotFound, "project not found: "+id)
	}
	p.notifySessions(ctx)
	return nil
}
