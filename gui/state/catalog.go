package state

import (
	"context"
	"slices"
	"strings"
	"sync"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// CatalogKind identifies one or more shared low-frequency metadata catalogs
// cached in CatalogStore across Desktop and Mobile pages.
type CatalogKind uint8

const (
	CatalogRuntimes CatalogKind = 1 << iota
	CatalogAgents
	CatalogRepos
	CatalogNotes
	CatalogAll = CatalogRuntimes | CatalogAgents | CatalogRepos | CatalogNotes
)

func newSliceQuery[T any](postUI func(func())) *Query[[]T] {
	return NewQuery(postUI, QueryOptions[[]T]{
		Clone: func(s []T) []T { return slices.Clone(s) },
	})
}

type runtimeRefreshFlight struct {
	done chan struct{}
	info protocol.RuntimeInfo
	err  error
}

// CatalogStore is the single-source, single-flight SWR reactive cache for cross-page
// global catalogs (Runtimes, Agents, Repos, Notes). Pages read cached snapshots
// immediately without blocking the UI thread and invalidate/mutate through the shared store.
type CatalogStore struct {
	bridge *bridge.Bridge
	post   func(func())

	runtimes *Query[[]protocol.RuntimeInfo]
	agents   *Query[[]protocol.Agent]
	repos    *Query[[]protocol.RepoSummary]
	notes    *Query[[]protocol.Note]

	refreshMu         sync.Mutex
	refreshingRuntime map[string]*runtimeRefreshFlight
}

// NewCatalogStore constructs a CatalogStore backed by b.
func NewCatalogStore(b *bridge.Bridge, postUI func(func())) *CatalogStore {
	return &CatalogStore{
		bridge:            b,
		post:              postUI,
		runtimes:          newSliceQuery[protocol.RuntimeInfo](postUI),
		agents:            newSliceQuery[protocol.Agent](postUI),
		repos:             newSliceQuery[protocol.RepoSummary](postUI),
		notes:             newSliceQuery[protocol.Note](postUI),
		refreshingRuntime: make(map[string]*runtimeRefreshFlight),
	}
}

func (c *CatalogStore) setPostUI(fn func(func())) {
	if c == nil {
		return
	}
	c.post = fn
	c.runtimes.setPostUI(fn)
	c.agents.setPostUI(fn)
	c.repos.setPostUI(fn)
	c.notes.setPostUI(fn)
}

// RuntimesQuery returns the underlying SWR Query for Runtimes.
func (c *CatalogStore) RuntimesQuery() *Query[[]protocol.RuntimeInfo] {
	if c == nil {
		return nil
	}
	return c.runtimes
}

// AgentsQuery returns the underlying SWR Query for Agents.
func (c *CatalogStore) AgentsQuery() *Query[[]protocol.Agent] {
	if c == nil {
		return nil
	}
	return c.agents
}

// ReposQuery returns the underlying SWR Query for Repos.
func (c *CatalogStore) ReposQuery() *Query[[]protocol.RepoSummary] {
	if c == nil {
		return nil
	}
	return c.repos
}

// NotesQuery returns the underlying SWR Query for Notes.
func (c *CatalogStore) NotesQuery() *Query[[]protocol.Note] {
	if c == nil {
		return nil
	}
	return c.notes
}

// RuntimesRev returns the reactive revision signal for the shared Runtimes catalog.
func (c *CatalogStore) RuntimesRev() *myui.Signal[uint64] { return c.runtimes.Rev() }

// RuntimesFetching returns the reactive fetching signal for the shared Runtimes catalog.
func (c *CatalogStore) RuntimesFetching() *myui.Signal[bool] { return c.runtimes.FetchingSig() }

// AgentsRev returns the reactive revision signal for the shared Agents catalog.
func (c *CatalogStore) AgentsRev() *myui.Signal[uint64] { return c.agents.Rev() }

// AgentsFetching returns the reactive fetching signal for the shared Agents catalog.
func (c *CatalogStore) AgentsFetching() *myui.Signal[bool] { return c.agents.FetchingSig() }

// ReposRev returns the reactive revision signal for the shared Repos catalog.
func (c *CatalogStore) ReposRev() *myui.Signal[uint64] { return c.repos.Rev() }

// NotesRev returns the reactive revision signal for the shared Notes catalog.
func (c *CatalogStore) NotesRev() *myui.Signal[uint64] { return c.notes.Rev() }

// Invalidate marks the selected catalogs stale while preserving cached snapshots (SWR).
func (c *CatalogStore) Invalidate(mask CatalogKind) {
	if c == nil {
		return
	}
	if mask&CatalogRuntimes != 0 {
		c.runtimes.Invalidate()
	}
	if mask&CatalogAgents != 0 {
		c.agents.Invalidate()
	}
	if mask&CatalogRepos != 0 {
		c.repos.Invalidate()
	}
	if mask&CatalogNotes != 0 {
		c.notes.Invalidate()
	}
}

// Runtimes returns the cached runtimes snapshot without triggering an RPC.
func (c *CatalogStore) Runtimes() ([]protocol.RuntimeInfo, bool) {
	if c == nil {
		return nil, false
	}
	return c.runtimes.Peek()
}

// RuntimeByID returns a single cached RuntimeInfo by ID (case-insensitive) without I/O.
func (c *CatalogStore) RuntimeByID(id string) (protocol.RuntimeInfo, bool) {
	id = strings.TrimSpace(id)
	if c == nil || id == "" {
		return protocol.RuntimeInfo{}, false
	}
	list, ok := c.runtimes.Peek()
	if !ok {
		return protocol.RuntimeInfo{}, false
	}
	for _, rt := range list {
		if strings.EqualFold(rt.Id, id) {
			return rt, true
		}
	}
	return protocol.RuntimeInfo{}, false
}

// IsRuntimeRefreshing reports whether a single-runtime refresh for id is currently in flight.
func (c *CatalogStore) IsRuntimeRefreshing(id string) bool {
	if c == nil {
		return false
	}
	key := strings.ToLower(strings.TrimSpace(id))
	if key == "" {
		return false
	}
	c.refreshMu.Lock()
	_, active := c.refreshingRuntime[key]
	c.refreshMu.Unlock()
	return active
}

// LoadRuntimes returns cached runtimes or performs a single-flight runtime.list RPC.
func (c *CatalogStore) LoadRuntimes(ctx context.Context) ([]protocol.RuntimeInfo, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.runtimes.Load(ctx, false, func(callCtx context.Context) ([]protocol.RuntimeInfo, error) {
		return bridge.CallEndpoint[[]protocol.RuntimeInfo](callCtx, c.bridge, protocol.EndpointRuntimeList, nil)
	})
}

// RefreshRuntimes forces a fresh single-flight runtime.list RPC and updates the shared cache.
func (c *CatalogStore) RefreshRuntimes(ctx context.Context) ([]protocol.RuntimeInfo, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.runtimes.Load(ctx, true, func(callCtx context.Context) ([]protocol.RuntimeInfo, error) {
		return bridge.CallEndpoint[[]protocol.RuntimeInfo](callCtx, c.bridge, protocol.EndpointRuntimeList, nil)
	})
}

// RefreshRuntime invokes a single-flight runtime.refresh for id, upserts the refreshed entry
// into the shared cache, and bumps RuntimesRev on both start and completion.
func (c *CatalogStore) RefreshRuntime(ctx context.Context, id string) (protocol.RuntimeInfo, error) {
	trimmed := strings.TrimSpace(id)
	if c == nil || c.bridge == nil || trimmed == "" {
		return protocol.RuntimeInfo{}, nil
	}
	key := strings.ToLower(trimmed)

	c.refreshMu.Lock()
	if existing, ok := c.refreshingRuntime[key]; ok {
		c.refreshMu.Unlock()
		select {
		case <-existing.done:
			return existing.info, existing.err
		case <-ctx.Done():
			return protocol.RuntimeInfo{}, ctx.Err()
		}
	}
	flight := &runtimeRefreshFlight{done: make(chan struct{})}
	c.refreshingRuntime[key] = flight
	c.refreshMu.Unlock()

	c.runtimes.notify(c.post, nil)

	info, err := bridge.CallEndpoint[protocol.RuntimeInfo](ctx, c.bridge, protocol.EndpointRuntimeRefresh, protocol.RuntimeRefreshInput{Id: trimmed})

	c.refreshMu.Lock()
	flight.info = info
	flight.err = err
	delete(c.refreshingRuntime, key)
	close(flight.done)
	c.refreshMu.Unlock()

	if err != nil {
		c.runtimes.notify(c.post, nil)
		return protocol.RuntimeInfo{}, err
	}
	c.UpsertRuntime(info)
	return info, nil
}

// UpsertRuntime merges one updated RuntimeInfo into the shared cache and bumps RuntimesRev.
func (c *CatalogStore) UpsertRuntime(info protocol.RuntimeInfo) {
	if c == nil || strings.TrimSpace(info.Id) == "" {
		return
	}
	c.runtimes.UpdateData(func(cur []protocol.RuntimeInfo, _ bool) ([]protocol.RuntimeInfo, bool) {
		replaced := false
		for i := range cur {
			if strings.EqualFold(cur[i].Id, info.Id) {
				cur[i] = info
				replaced = true
				break
			}
		}
		if !replaced {
			cur = append(cur, info)
		}
		return cur, true
	})
}

// Agents returns the cached agents snapshot without triggering an RPC.
func (c *CatalogStore) Agents() ([]protocol.Agent, bool) {
	if c == nil {
		return nil, false
	}
	return c.agents.Peek()
}

// LoadAgents returns cached agents or performs a single-flight agent.list RPC.
func (c *CatalogStore) LoadAgents(ctx context.Context) ([]protocol.Agent, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.agents.Load(ctx, false, func(callCtx context.Context) ([]protocol.Agent, error) {
		return bridge.CallEndpoint[[]protocol.Agent](callCtx, c.bridge, protocol.EndpointAgentList, nil)
	})
}

// RefreshAgents forces a fresh single-flight agent.list RPC.
func (c *CatalogStore) RefreshAgents(ctx context.Context) ([]protocol.Agent, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.agents.Load(ctx, true, func(callCtx context.Context) ([]protocol.Agent, error) {
		return bridge.CallEndpoint[[]protocol.Agent](callCtx, c.bridge, protocol.EndpointAgentList, nil)
	})
}

// SetAgents replaces the cached agents snapshot and bumps AgentsRev.
func (c *CatalogStore) SetAgents(items []protocol.Agent) {
	if c == nil {
		return
	}
	c.agents.SetData(items)
}

// UpsertAgent merges one updated Agent into the shared cache and bumps AgentsRev.
func (c *CatalogStore) UpsertAgent(ag protocol.Agent) {
	if c == nil || strings.TrimSpace(ag.Id) == "" {
		return
	}
	c.agents.UpdateData(func(cur []protocol.Agent, _ bool) ([]protocol.Agent, bool) {
		replaced := false
		for i := range cur {
			if cur[i].Id == ag.Id {
				cur[i] = ag
				replaced = true
				break
			}
		}
		if !replaced {
			cur = append(cur, ag)
		}
		return cur, true
	})
}

// RemoveAgent deletes an Agent by ID from the shared cache and bumps AgentsRev.
func (c *CatalogStore) RemoveAgent(id string) {
	id = strings.TrimSpace(id)
	if c == nil || id == "" {
		return
	}
	c.agents.UpdateData(func(cur []protocol.Agent, has bool) ([]protocol.Agent, bool) {
		if !has {
			return cur, false
		}
		out := make([]protocol.Agent, 0, len(cur))
		removed := false
		for _, ag := range cur {
			if ag.Id == id {
				removed = true
				continue
			}
			out = append(out, ag)
		}
		return out, removed
	})
}

// Repos returns the cached repos snapshot without triggering an RPC.
func (c *CatalogStore) Repos() ([]protocol.RepoSummary, bool) {
	if c == nil {
		return nil, false
	}
	return c.repos.Peek()
}

// LoadRepos returns cached repos or performs a single-flight repo.list RPC.
func (c *CatalogStore) LoadRepos(ctx context.Context) ([]protocol.RepoSummary, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.repos.Load(ctx, false, func(callCtx context.Context) ([]protocol.RepoSummary, error) {
		return bridge.CallEndpoint[[]protocol.RepoSummary](callCtx, c.bridge, protocol.EndpointRepoList, nil)
	})
}

// RefreshRepos forces a fresh single-flight repo.list RPC.
func (c *CatalogStore) RefreshRepos(ctx context.Context) ([]protocol.RepoSummary, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.repos.Load(ctx, true, func(callCtx context.Context) ([]protocol.RepoSummary, error) {
		return bridge.CallEndpoint[[]protocol.RepoSummary](callCtx, c.bridge, protocol.EndpointRepoList, nil)
	})
}

// SetRepos replaces the cached repos snapshot and bumps ReposRev.
func (c *CatalogStore) SetRepos(items []protocol.RepoSummary) {
	if c == nil {
		return
	}
	c.repos.SetData(items)
}

// InvalidateRepos marks the cached repos snapshot stale without requiring callers to import CatalogKind.
func (c *CatalogStore) InvalidateRepos() {
	c.Invalidate(CatalogRepos)
}

// Notes returns the cached notes index without triggering an RPC.
func (c *CatalogStore) Notes() ([]protocol.Note, bool) {
	if c == nil {
		return nil, false
	}
	return c.notes.Peek()
}

// LoadNotes returns cached notes or performs a single-flight note.list RPC.
func (c *CatalogStore) LoadNotes(ctx context.Context) ([]protocol.Note, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.notes.Load(ctx, false, func(callCtx context.Context) ([]protocol.Note, error) {
		return bridge.CallEndpoint[[]protocol.Note](callCtx, c.bridge, protocol.EndpointNoteList, protocol.NoteListRequest{})
	})
}

// RefreshNotes forces a fresh single-flight note.list RPC.
func (c *CatalogStore) RefreshNotes(ctx context.Context) ([]protocol.Note, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.notes.Load(ctx, true, func(callCtx context.Context) ([]protocol.Note, error) {
		return bridge.CallEndpoint[[]protocol.Note](callCtx, c.bridge, protocol.EndpointNoteList, protocol.NoteListRequest{})
	})
}

// SetNotes replaces the cached notes index and bumps NotesRev.
func (c *CatalogStore) SetNotes(items []protocol.Note) {
	if c == nil {
		return
	}
	c.notes.SetData(items)
}
