package state

import (
	"context"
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

type catalogSlot[T any] struct {
	mu     sync.Mutex
	items  []T
	loaded bool
	dirty  bool
	wait   chan struct{}
	rev    *myui.Signal[uint64]
}

func newCatalogSlot[T any]() *catalogSlot[T] {
	return &catalogSlot[T]{
		rev: myui.NewSignal[uint64](0),
	}
}

func (c *catalogSlot[T]) peek() ([]T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded {
		return nil, false
	}
	return append([]T(nil), c.items...), true
}

func (c *catalogSlot[T]) invalidate() {
	c.mu.Lock()
	c.dirty = true
	c.mu.Unlock()
}

func (c *catalogSlot[T]) set(items []T, post func(func())) {
	cp := append([]T(nil), items...)
	c.mu.Lock()
	c.items = cp
	c.loaded = true
	c.dirty = false
	revSig := c.rev
	c.mu.Unlock()
	bumpRev(revSig, post)
}

func (c *catalogSlot[T]) load(ctx context.Context, force bool, fetch func(context.Context) ([]T, error), post func(func())) ([]T, error) {
	for {
		c.mu.Lock()
		if !force && c.loaded && !c.dirty {
			out := append([]T(nil), c.items...)
			c.mu.Unlock()
			return out, nil
		}
		if c.wait != nil {
			ch := c.wait
			c.mu.Unlock()
			select {
			case <-ch:
				// The in-flight fetch just completed; re-check cache unless caller forced a fresh pass.
				force = false
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		ch := make(chan struct{})
		c.wait = ch
		c.mu.Unlock()

		items, err := fetch(ctx)

		c.mu.Lock()
		if err == nil {
			c.items = append([]T(nil), items...)
			c.loaded = true
			c.dirty = false
		}
		out := append([]T(nil), c.items...)
		revSig := c.rev
		c.wait = nil
		close(ch)
		c.mu.Unlock()

		if err != nil {
			return nil, err
		}
		bumpRev(revSig, post)
		return out, nil
	}
}

func bumpRev(sig *myui.Signal[uint64], post func(func())) {
	if sig == nil {
		return
	}
	if post != nil {
		post(func() { sig.Set(sig.Peek() + 1) })
		return
	}
	sig.Set(sig.Peek() + 1)
}

// CatalogStore is the single-source, single-flight reactive cache for cross-page
// global catalogs (Runtimes, Agents, Repos, Notes). Pages read cached snapshots
// without firing redundant RPCs and invalidate the shared store after mutations.
type CatalogStore struct {
	bridge *bridge.Bridge
	post   func(func())

	runtimes *catalogSlot[protocol.RuntimeInfo]
	agents   *catalogSlot[protocol.Agent]
	repos    *catalogSlot[protocol.RepoSummary]
	notes    *catalogSlot[protocol.Note]
}

// NewCatalogStore constructs a CatalogStore backed by b.
func NewCatalogStore(b *bridge.Bridge, postUI func(func())) *CatalogStore {
	return &CatalogStore{
		bridge:   b,
		post:     postUI,
		runtimes: newCatalogSlot[protocol.RuntimeInfo](),
		agents:   newCatalogSlot[protocol.Agent](),
		repos:    newCatalogSlot[protocol.RepoSummary](),
		notes:    newCatalogSlot[protocol.Note](),
	}
}

func (c *CatalogStore) setPostUI(fn func(func())) {
	if c == nil {
		return
	}
	c.post = fn
}

// RuntimesRev returns the reactive revision signal for the shared Runtimes catalog.
func (c *CatalogStore) RuntimesRev() *myui.Signal[uint64] { return c.runtimes.rev }

// AgentsRev returns the reactive revision signal for the shared Agents catalog.
func (c *CatalogStore) AgentsRev() *myui.Signal[uint64] { return c.agents.rev }

// ReposRev returns the reactive revision signal for the shared Repos catalog.
func (c *CatalogStore) ReposRev() *myui.Signal[uint64] { return c.repos.rev }

// NotesRev returns the reactive revision signal for the shared Notes catalog.
func (c *CatalogStore) NotesRev() *myui.Signal[uint64] { return c.notes.rev }

// Invalidate marks the selected catalogs stale so the next reader fetches fresh data.
func (c *CatalogStore) Invalidate(mask CatalogKind) {
	if c == nil {
		return
	}
	if mask&CatalogRuntimes != 0 {
		c.runtimes.invalidate()
	}
	if mask&CatalogAgents != 0 {
		c.agents.invalidate()
	}
	if mask&CatalogRepos != 0 {
		c.repos.invalidate()
	}
	if mask&CatalogNotes != 0 {
		c.notes.invalidate()
	}
}

// Runtimes returns the cached runtimes snapshot without triggering an RPC.
func (c *CatalogStore) Runtimes() ([]protocol.RuntimeInfo, bool) {
	if c == nil {
		return nil, false
	}
	return c.runtimes.peek()
}

// LoadRuntimes returns cached runtimes or performs a single-flight runtime.list RPC.
func (c *CatalogStore) LoadRuntimes(ctx context.Context) ([]protocol.RuntimeInfo, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.runtimes.load(ctx, false, func(callCtx context.Context) ([]protocol.RuntimeInfo, error) {
		return bridge.CallEndpoint[[]protocol.RuntimeInfo](callCtx, c.bridge, protocol.EndpointRuntimeList, nil)
	}, c.post)
}

// RefreshRuntimes forces a fresh single-flight runtime.list RPC and updates the shared cache.
func (c *CatalogStore) RefreshRuntimes(ctx context.Context) ([]protocol.RuntimeInfo, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.runtimes.load(ctx, true, func(callCtx context.Context) ([]protocol.RuntimeInfo, error) {
		return bridge.CallEndpoint[[]protocol.RuntimeInfo](callCtx, c.bridge, protocol.EndpointRuntimeList, nil)
	}, c.post)
}

// RefreshRuntime invokes runtime.refresh for id, upserts the refreshed entry into the shared
// cache, and returns the updated RuntimeInfo.
func (c *CatalogStore) RefreshRuntime(ctx context.Context, id string) (protocol.RuntimeInfo, error) {
	if c == nil || c.bridge == nil || strings.TrimSpace(id) == "" {
		return protocol.RuntimeInfo{}, nil
	}
	info, err := bridge.CallEndpoint[protocol.RuntimeInfo](ctx, c.bridge, protocol.EndpointRuntimeRefresh, protocol.RuntimeRefreshInput{Id: strings.TrimSpace(id)})
	if err != nil {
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
	c.runtimes.mu.Lock()
	replaced := false
	next := make([]protocol.RuntimeInfo, len(c.runtimes.items))
	copy(next, c.runtimes.items)
	for i := range next {
		if strings.EqualFold(next[i].Id, info.Id) {
			next[i] = info
			replaced = true
			break
		}
	}
	if !replaced {
		next = append(next, info)
	}
	c.runtimes.items = next
	c.runtimes.loaded = true
	revSig := c.runtimes.rev
	c.runtimes.mu.Unlock()
	bumpRev(revSig, c.post)
}

// Agents returns the cached agents snapshot without triggering an RPC.
func (c *CatalogStore) Agents() ([]protocol.Agent, bool) {
	if c == nil {
		return nil, false
	}
	return c.agents.peek()
}

// LoadAgents returns cached agents or performs a single-flight agent.list RPC.
func (c *CatalogStore) LoadAgents(ctx context.Context) ([]protocol.Agent, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.agents.load(ctx, false, func(callCtx context.Context) ([]protocol.Agent, error) {
		return bridge.CallEndpoint[[]protocol.Agent](callCtx, c.bridge, protocol.EndpointAgentList, nil)
	}, c.post)
}

// RefreshAgents forces a fresh single-flight agent.list RPC.
func (c *CatalogStore) RefreshAgents(ctx context.Context) ([]protocol.Agent, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.agents.load(ctx, true, func(callCtx context.Context) ([]protocol.Agent, error) {
		return bridge.CallEndpoint[[]protocol.Agent](callCtx, c.bridge, protocol.EndpointAgentList, nil)
	}, c.post)
}

// SetAgents replaces the cached agents snapshot and bumps AgentsRev.
func (c *CatalogStore) SetAgents(items []protocol.Agent) {
	if c == nil {
		return
	}
	c.agents.set(items, c.post)
}

// Repos returns the cached repos snapshot without triggering an RPC.
func (c *CatalogStore) Repos() ([]protocol.RepoSummary, bool) {
	if c == nil {
		return nil, false
	}
	return c.repos.peek()
}

// LoadRepos returns cached repos or performs a single-flight repo.list RPC.
func (c *CatalogStore) LoadRepos(ctx context.Context) ([]protocol.RepoSummary, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.repos.load(ctx, false, func(callCtx context.Context) ([]protocol.RepoSummary, error) {
		return bridge.CallEndpoint[[]protocol.RepoSummary](callCtx, c.bridge, protocol.EndpointRepoList, nil)
	}, c.post)
}

// RefreshRepos forces a fresh single-flight repo.list RPC.
func (c *CatalogStore) RefreshRepos(ctx context.Context) ([]protocol.RepoSummary, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.repos.load(ctx, true, func(callCtx context.Context) ([]protocol.RepoSummary, error) {
		return bridge.CallEndpoint[[]protocol.RepoSummary](callCtx, c.bridge, protocol.EndpointRepoList, nil)
	}, c.post)
}

// SetRepos replaces the cached repos snapshot and bumps ReposRev.
func (c *CatalogStore) SetRepos(items []protocol.RepoSummary) {
	if c == nil {
		return
	}
	c.repos.set(items, c.post)
}

// Notes returns the cached notes index without triggering an RPC.
func (c *CatalogStore) Notes() ([]protocol.Note, bool) {
	if c == nil {
		return nil, false
	}
	return c.notes.peek()
}

// LoadNotes returns cached notes or performs a single-flight note.list RPC.
func (c *CatalogStore) LoadNotes(ctx context.Context) ([]protocol.Note, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.notes.load(ctx, false, func(callCtx context.Context) ([]protocol.Note, error) {
		return bridge.CallEndpoint[[]protocol.Note](callCtx, c.bridge, protocol.EndpointNoteList, protocol.NoteListRequest{})
	}, c.post)
}

// RefreshNotes forces a fresh single-flight note.list RPC.
func (c *CatalogStore) RefreshNotes(ctx context.Context) ([]protocol.Note, error) {
	if c == nil || c.bridge == nil {
		return nil, nil
	}
	return c.notes.load(ctx, true, func(callCtx context.Context) ([]protocol.Note, error) {
		return bridge.CallEndpoint[[]protocol.Note](callCtx, c.bridge, protocol.EndpointNoteList, protocol.NoteListRequest{})
	}, c.post)
}

// SetNotes replaces the cached notes index and bumps NotesRev.
func (c *CatalogStore) SetNotes(items []protocol.Note) {
	if c == nil {
		return
	}
	c.notes.set(items, c.post)
}
