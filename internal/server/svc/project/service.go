// Package project implements the isolated single-domain logical Project service.
// It explicitly depends only on store.KVService, kit/core.Clock, an optional repo-listing
// seed provider, and a slice-invalidation hook — zero disk/git I/O, zero cross-service imports.
package project

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

const (
	kvNamespace = "project"
	kvKey       = "registry"
)

// Deps declares the explicit, immutable dependencies of the Project service.
type Deps struct {
	KV         *store.KVService
	Clock      kitcore.Clock
	ListRepos  func(ctx context.Context) []protocol.RepoSummary
	SyncSlices func(ctx context.Context, mask protocol.SliceMask)
}

// Service manages first-class logical Projects decoupled from local Git repositories.
// A Project holds 0..N attached Repository names and performs zero disk or git I/O on reads.
type Service struct {
	mu         sync.RWMutex
	kv         *store.KVService
	clock      kitcore.Clock
	listRepos  func(ctx context.Context) []protocol.RepoSummary
	syncSlices func(ctx context.Context, mask protocol.SliceMask)
	projects   map[protocol.ProjectId]protocol.Project
	seeded     bool
}

// New creates a Project Service and loads persisted logical Projects from store.KVService.
func New(deps Deps) *Service {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	svc := &Service{
		kv:         deps.KV,
		clock:      clk,
		listRepos:  deps.ListRepos,
		syncSlices: deps.SyncSlices,
		projects:   make(map[protocol.ProjectId]protocol.Project),
	}
	if svc.kv != nil {
		if raw, ok, err := svc.kv.Get(context.Background(), kvNamespace, kvKey); err == nil && ok {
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

func (p *Service) nowMS() int64 {
	return p.clock.Now().UnixMilli()
}

func (p *Service) notifySessions(ctx context.Context) {
	if p.syncSlices != nil {
		p.syncSlices(ctx, protocol.SliceMaskSessions)
	}
}

func (p *Service) persistLocked(ctx context.Context) {
	if p.kv == nil {
		return
	}
	list := p.sortedListLocked()
	raw, err := json.Marshal(list)
	if err != nil {
		return
	}
	_ = p.kv.Put(ctx, kvNamespace, kvKey, string(raw), p.nowMS())
}

func (p *Service) sortedListLocked() []protocol.Project {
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
func (p *Service) EnsureRepositoryProjects(ctx context.Context) {
	p.mu.RLock()
	alreadySeeded := p.seeded
	p.mu.RUnlock()
	if alreadySeeded || p.listRepos == nil {
		return
	}
	repos := p.listRepos(ctx)
	now := p.nowMS()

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
func (p *Service) List(ctx context.Context) []protocol.Project {
	p.EnsureRepositoryProjects(ctx)
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.sortedListLocked()
}

// Get returns one logical Project by ID.
func (p *Service) Get(id protocol.ProjectId) (protocol.Project, bool) {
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
func (p *Service) Create(ctx context.Context, req protocol.ProjectCreateInput) (protocol.Project, *protocol.ApiError) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "project name is required")
	}
	id := newID("proj")
	if req.Id != nil && strings.TrimSpace(*req.Id) != "" {
		id = strings.TrimSpace(*req.Id)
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

	p.mu.Lock()
	if _, exists := p.projects[id]; exists {
		p.mu.Unlock()
		return protocol.Project{}, protocol.NewApiError(protocol.BizCodeRefused, "project already exists: "+id)
	}
	p.projects[id] = proj
	p.persistLocked(ctx)
	p.mu.Unlock()

	p.notifySessions(ctx)
	return proj, nil
}

// Update updates a logical Project's metadata or attached Repositories.
func (p *Service) Update(ctx context.Context, req protocol.ProjectUpdateInput) (protocol.Project, *protocol.ApiError) {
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
	proj.UpdatedAt = p.nowMS()
	p.projects[id] = proj
	p.persistLocked(ctx)
	p.mu.Unlock()

	p.notifySessions(ctx)
	return proj, nil
}

// Delete removes a logical Project without deleting any Repository files on disk.
func (p *Service) Delete(ctx context.Context, id protocol.ProjectId) *protocol.ApiError {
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

	p.notifySessions(ctx)
	return nil
}

func newID(prefix string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return prefix + "_" + hex.EncodeToString(buf[:])
}
