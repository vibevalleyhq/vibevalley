// Package feed implements the lock-free 6-slice StateFeed using atomic.Pointer[SliceSnapshot[T]].
//
// Desktop in-process UI reads typed Go slice pointers with zero allocation and zero JSON decoding;
// external HTTP/SSE clients read pre-encoded canonical JSON with dirty coalescing and Last-Event-ID.
package feed

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// SliceSnapshot holds a deeply immutable published slice snapshot paired with lazily-encoded JSON.
type SliceSnapshot[T any] struct {
	Seq      int64
	Data     T
	JSON     string
	jsonOnce sync.Once
	jsonVal  string
}

// RawJSON encodes Data to canonical JSON at most once on demand, avoiding eager
// json.Marshal overhead in embedded desktop mode when no HTTP/SSE client is listening.
func (s *SliceSnapshot[T]) RawJSON() string {
	if s == nil {
		return "{}"
	}
	if s.JSON != "" {
		return s.JSON
	}
	s.jsonOnce.Do(func() {
		raw, err := json.Marshal(s.Data)
		if err != nil {
			s.jsonVal = "{}"
		} else {
			s.jsonVal = string(raw)
		}
	})
	return s.jsonVal
}

// WatchTopic publishes immutable SliceSnapshot[T] pointers via atomic.Pointer and notifies
// subscribers with non-blocking dirty coalescing (never queuing stale frames).
type WatchTopic[T any] struct {
	latest atomic.Pointer[SliceSnapshot[T]]
	mu     sync.Mutex
	subs   map[chan struct{}]struct{}
	closed bool
}

// NewWatchTopic initializes a WatchTopic with an initial snapshot.
func NewWatchTopic[T any](initial T, seq int64) *WatchTopic[T] {
	w := &WatchTopic[T]{
		subs: make(map[chan struct{}]struct{}),
	}
	w.Publish(seq, initial)
	return w
}

// Load returns the latest immutable snapshot pointer in O(1) with zero locks and zero heap allocations.
func (w *WatchTopic[T]) Load() *SliceSnapshot[T] {
	return w.latest.Load()
}

// Publish atomically swaps the snapshot (pre-encoding JSON once) and wakes all subscribers.
// Monotonic guard: if a newer or equal sequence number has already been published, the stale
// publish is ignored and the current snapshot is returned so WatchTopic never regresses.
func (w *WatchTopic[T]) Publish(seq int64, data T) *SliceSnapshot[T] {
	if cur := w.latest.Load(); cur != nil && seq <= cur.Seq {
		return cur
	}
	snap := &SliceSnapshot[T]{
		Seq:  seq,
		Data: data,
	}

	w.mu.Lock()
	if cur := w.latest.Load(); cur != nil && seq <= cur.Seq {
		w.mu.Unlock()
		return cur
	}
	w.latest.Store(snap)
	for ch := range w.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	w.mu.Unlock()
	return snap
}

// Subscribe returns a 1-buffered notification channel (coalescing bursts) and an unsubscribe func.
func (w *WatchTopic[T]) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	w.mu.Lock()
	if w.closed {
		close(ch)
		w.mu.Unlock()
		return ch, func() {}
	}
	w.subs[ch] = struct{}{}
	w.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			w.mu.Lock()
			if _, ok := w.subs[ch]; ok {
				delete(w.subs, ch)
			}
			w.mu.Unlock()
		})
	}
}

// Close closes all active subscriber channels (called during server shutdown).
func (w *WatchTopic[T]) Close() {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		for ch := range w.subs {
			close(ch)
			delete(w.subs, ch)
		}
	}
	w.mu.Unlock()
}

// RawSliceSnapshot is the type-erased view used by generic HTTP/SSE endpoints.
type RawSliceSnapshot struct {
	Kind protocol.SliceKind
	Seq  int64
	JSON string
}

type domainStampCounters struct {
	settings   atomic.Int64
	providers  atomic.Int64
	agents     atomic.Int64
	runtimes   atomic.Int64
	notes      atomic.Int64
	projects   atomic.Int64
	repos      atomic.Int64
	skills     atomic.Int64
	memory     atomic.Int64
	connectors atomic.Int64
	channels   atomic.Int64
	issues     atomic.Int64
	media      atomic.Int64
}

// StateFeed owns all 6 orthogonal VibeValley projection slices:
// board, sessions, collab, inbox, ops, and farm.
type StateFeed struct {
	seq           atomic.Int64
	board         *WatchTopic[protocol.BoardSlice]
	sessions      *WatchTopic[protocol.SessionsSlice]
	collab        *WatchTopic[protocol.CollabSlice]
	inbox         *WatchTopic[protocol.InboxSlice]
	ops           *WatchTopic[protocol.OpsSlice]
	farm          *WatchTopic[protocol.FarmSlice]
	stamps        domainStampCounters
	dirty         atomic.Uint32
	dirtyCh       chan struct{}
	flusher       atomic.Pointer[func(context.Context, protocol.SliceMask)]
	sessionEvents sessionEventBus
}

// NewStateFeed creates an initialized StateFeed with empty slices at seq 0.
func NewStateFeed() *StateFeed {
	return &StateFeed{
		board:    NewWatchTopic(protocol.BoardSlice{Issues: []protocol.Issue{}}, 0),
		sessions: NewWatchTopic(protocol.SessionsSlice{Sessions: []protocol.SessionView{}, Machines: []protocol.Machine{}}, 0),
		collab:   NewWatchTopic(protocol.CollabSlice{Connectors: []protocol.ConnectorStatus{}}, 0),
		inbox:    NewWatchTopic(protocol.InboxSlice{Items: []protocol.InboxItem{}}, 0),
		ops:      NewWatchTopic(protocol.OpsSlice{Crons: []protocol.CronView{}}, 0),
		farm:     NewWatchTopic(protocol.FarmSlice{}, 0),
		dirtyCh:  make(chan struct{}, 1),
	}
}

// Seq returns the highest published monotonic sequence number across all slices.
func (f *StateFeed) Seq() int64 { return f.seq.Load() }

// NextSeq atomically allocates the next monotonic feed sequence number.
func (f *StateFeed) NextSeq() int64 { return f.seq.Add(1) }

func (f *StateFeed) advanceSeq(seq int64) int64 {
	if seq <= 0 {
		return f.seq.Add(1)
	}
	for {
		cur := f.seq.Load()
		if seq <= cur || f.seq.CompareAndSwap(cur, seq) {
			return seq
		}
	}
}

// DirtyFunc is a nil-safe asynchronous slice invalidation callback passed to L3 services
// for non-DB / KV / in-memory mutations that do not emit WriteTx dirty masks.
type DirtyFunc func(mask protocol.SliceMask)

// Mark invokes fn when non-nil and mask is non-empty.
func (fn DirtyFunc) Mark(mask protocol.SliceMask) {
	if fn != nil && !mask.IsEmpty() {
		fn(mask)
	}
}

// BumpFunc is a nil-safe domain stamp invalidation callback passed to L3 services.
type BumpFunc func(kinds ...protocol.DomainStampKind)

// Bump invokes fn when non-nil and at least one kind is provided.
func (fn BumpFunc) Bump(kinds ...protocol.DomainStampKind) {
	if fn != nil && len(kinds) > 0 {
		fn(kinds...)
	}
}

// BumpDomain increments the atomic monotonic counter for each domain kind and
// marks SliceMaskOps dirty so OpsSlice.Stamps propagates to all subscribers.
func (f *StateFeed) BumpDomain(kinds ...protocol.DomainStampKind) {
	if f == nil || len(kinds) == 0 {
		return
	}
	bumped := false
	for _, k := range kinds {
		switch k {
		case protocol.StampSettings:
			f.stamps.settings.Add(1)
			bumped = true
		case protocol.StampProviders:
			f.stamps.providers.Add(1)
			bumped = true
		case protocol.StampAgents:
			f.stamps.agents.Add(1)
			bumped = true
		case protocol.StampRuntimes:
			f.stamps.runtimes.Add(1)
			bumped = true
		case protocol.StampNotes:
			f.stamps.notes.Add(1)
			bumped = true
		case protocol.StampProjects:
			f.stamps.projects.Add(1)
			bumped = true
		case protocol.StampRepos:
			f.stamps.repos.Add(1)
			bumped = true
		case protocol.StampSkills:
			f.stamps.skills.Add(1)
			bumped = true
		case protocol.StampMemory:
			f.stamps.memory.Add(1)
			bumped = true
		case protocol.StampConnectors:
			f.stamps.connectors.Add(1)
			bumped = true
		case protocol.StampChannels:
			f.stamps.channels.Add(1)
			bumped = true
		case protocol.StampIssues:
			f.stamps.issues.Add(1)
			bumped = true
		case protocol.StampMedia:
			f.stamps.media.Add(1)
			bumped = true
		}
	}
	if bumped {
		f.MarkDirty(protocol.SliceMaskOps)
	}
}

// Stamps returns an atomic snapshot of all monotonic per-domain mutation counters.
func (f *StateFeed) Stamps() protocol.DomainStamps {
	if f == nil {
		return protocol.DomainStamps{}
	}
	return protocol.DomainStamps{
		Settings:   f.stamps.settings.Load(),
		Providers:  f.stamps.providers.Load(),
		Agents:     f.stamps.agents.Load(),
		Runtimes:   f.stamps.runtimes.Load(),
		Notes:      f.stamps.notes.Load(),
		Projects:   f.stamps.projects.Load(),
		Repos:      f.stamps.repos.Load(),
		Skills:     f.stamps.skills.Load(),
		Memory:     f.stamps.memory.Load(),
		Connectors: f.stamps.connectors.Load(),
		Channels:   f.stamps.channels.Load(),
		Issues:     f.stamps.issues.Load(),
		Media:      f.stamps.media.Load(),
	}
}

// BindFlusher registers the L4 slice projector callback invoked by FlushSync.
func (f *StateFeed) BindFlusher(fn func(ctx context.Context, mask protocol.SliceMask)) {
	if f == nil {
		return
	}
	if fn == nil {
		f.flusher.Store(nil)
		return
	}
	f.flusher.Store(&fn)
}

// FlushSync synchronously projects and publishes the slices in mask through the bound L4 projector,
// atomically clearing those pending dirty bits before projection so background flushers do not
// double-project while preserving any bits dirtied concurrently during Flush.
func (f *StateFeed) FlushSync(ctx context.Context, mask protocol.SliceMask) {
	if f == nil || mask.IsEmpty() {
		return
	}
	if fn := f.flusher.Load(); fn != nil && *fn != nil {
		f.dirty.And(^uint32(mask))
		(*fn)(ctx, mask)
	}
}

// FlushPendingSync atomically drains any pending dirty slice bits and projects them
// synchronously through the bound L4 projector at the RPC boundary (read-your-own-writes),
// preserving any concurrent background dirty bits set while projection runs.
func (f *StateFeed) FlushPendingSync(ctx context.Context) {
	if f == nil || f.dirty.Load() == 0 {
		return
	}
	fn := f.flusher.Load()
	if fn == nil || *fn == nil {
		return
	}
	if mask := f.TakeDirty(); !mask.IsEmpty() {
		(*fn)(ctx, mask)
	}
}

// MarkDirty records dirty slice bits for coalesced background projection flushes.
func (f *StateFeed) MarkDirty(mask protocol.SliceMask) {
	if mask == 0 {
		return
	}
	f.dirty.Or(uint32(mask))
	if f.dirtyCh != nil {
		select {
		case f.dirtyCh <- struct{}{}:
		default:
		}
	}
}

// DirtyNotify returns a signal channel notified whenever MarkDirty sets new dirty bits.
func (f *StateFeed) DirtyNotify() <-chan struct{} {
	return f.dirtyCh
}

// TakeDirty atomically reads and clears the pending dirty SliceMask.
func (f *StateFeed) TakeDirty() protocol.SliceMask {
	return protocol.SliceMask(f.dirty.Swap(0))
}

// Typed lock-free topic accessors for zero-copy desktop UI reads.
func (f *StateFeed) Board() *WatchTopic[protocol.BoardSlice]       { return f.board }
func (f *StateFeed) Sessions() *WatchTopic[protocol.SessionsSlice] { return f.sessions }
func (f *StateFeed) Collab() *WatchTopic[protocol.CollabSlice]     { return f.collab }
func (f *StateFeed) Inbox() *WatchTopic[protocol.InboxSlice]       { return f.inbox }
func (f *StateFeed) Ops() *WatchTopic[protocol.OpsSlice]           { return f.ops }
func (f *StateFeed) Farm() *WatchTopic[protocol.FarmSlice]         { return f.farm }

// PublishBoard publishes an updated BoardSlice snapshot.
func (f *StateFeed) PublishBoard(slice protocol.BoardSlice) *SliceSnapshot[protocol.BoardSlice] {
	slice.Seq = f.advanceSeq(slice.Seq)
	return f.board.Publish(slice.Seq, slice)
}

// PublishSessions publishes an updated SessionsSlice snapshot.
func (f *StateFeed) PublishSessions(slice protocol.SessionsSlice) *SliceSnapshot[protocol.SessionsSlice] {
	slice.Seq = f.advanceSeq(slice.Seq)
	return f.sessions.Publish(slice.Seq, slice)
}

// PublishCollab publishes an updated CollabSlice snapshot.
func (f *StateFeed) PublishCollab(slice protocol.CollabSlice) *SliceSnapshot[protocol.CollabSlice] {
	slice.Seq = f.advanceSeq(slice.Seq)
	return f.collab.Publish(slice.Seq, slice)
}

// PublishInbox publishes an updated InboxSlice snapshot.
func (f *StateFeed) PublishInbox(slice protocol.InboxSlice) *SliceSnapshot[protocol.InboxSlice] {
	slice.Seq = f.advanceSeq(slice.Seq)
	return f.inbox.Publish(slice.Seq, slice)
}

// PublishOps publishes an updated OpsSlice snapshot.
func (f *StateFeed) PublishOps(slice protocol.OpsSlice) *SliceSnapshot[protocol.OpsSlice] {
	slice.Seq = f.advanceSeq(slice.Seq)
	return f.ops.Publish(slice.Seq, slice)
}

// PublishFarm publishes an updated FarmSlice snapshot.
func (f *StateFeed) PublishFarm(slice protocol.FarmSlice) *SliceSnapshot[protocol.FarmSlice] {
	slice.Seq = f.advanceSeq(slice.Seq)
	return f.farm.Publish(slice.Seq, slice)
}

// PublishBundle atomically publishes all slices marked in mask (or all 6 when mask == SliceMaskAll).
func (f *StateFeed) PublishBundle(bundle protocol.SliceBundle, mask protocol.SliceMask) int64 {
	seq := f.advanceSeq(bundle.Seq)
	if mask == 0 {
		mask = protocol.SliceMaskAll
	}
	if mask.Contains(protocol.SliceKindBoard) {
		b := bundle.Board
		b.Seq = seq
		f.board.Publish(seq, b)
	}
	if mask.Contains(protocol.SliceKindSessions) {
		s := bundle.Sessions
		s.Seq = seq
		f.sessions.Publish(seq, s)
	}
	if mask.Contains(protocol.SliceKindCollab) {
		c := bundle.Collab
		c.Seq = seq
		f.collab.Publish(seq, c)
	}
	if mask.Contains(protocol.SliceKindInbox) {
		i := bundle.Inbox
		i.Seq = seq
		f.inbox.Publish(seq, i)
	}
	if mask.Contains(protocol.SliceKindOps) {
		o := bundle.Ops
		o.Seq = seq
		f.ops.Publish(seq, o)
	}
	if mask.Contains(protocol.SliceKindFarm) {
		fm := bundle.Farm
		fm.Seq = seq
		f.farm.Publish(seq, fm)
	}
	return seq
}

// Bundle returns a consistent assembled SliceBundle snapshot of all 6 slices.
func (f *StateFeed) Bundle() protocol.SliceBundle {
	b := f.board.Load()
	s := f.sessions.Load()
	c := f.collab.Load()
	i := f.inbox.Load()
	o := f.ops.Load()
	fm := f.farm.Load()
	return protocol.SliceBundle{
		Seq:      f.seq.Load(),
		Board:    b.Data,
		Sessions: s.Data,
		Collab:   c.Data,
		Inbox:    i.Data,
		Ops:      o.Data,
		Farm:     fm.Data,
	}
}

// SnapshotRaw returns the latest pre-encoded JSON snapshot for kind.
func (f *StateFeed) SnapshotRaw(kind protocol.SliceKind) (RawSliceSnapshot, bool) {
	switch kind {
	case protocol.SliceKindBoard:
		s := f.board.Load()
		return RawSliceSnapshot{Kind: kind, Seq: s.Seq, JSON: s.RawJSON()}, true
	case protocol.SliceKindSessions:
		s := f.sessions.Load()
		return RawSliceSnapshot{Kind: kind, Seq: s.Seq, JSON: s.RawJSON()}, true
	case protocol.SliceKindCollab:
		s := f.collab.Load()
		return RawSliceSnapshot{Kind: kind, Seq: s.Seq, JSON: s.RawJSON()}, true
	case protocol.SliceKindInbox:
		s := f.inbox.Load()
		return RawSliceSnapshot{Kind: kind, Seq: s.Seq, JSON: s.RawJSON()}, true
	case protocol.SliceKindOps:
		s := f.ops.Load()
		return RawSliceSnapshot{Kind: kind, Seq: s.Seq, JSON: s.RawJSON()}, true
	case protocol.SliceKindFarm:
		s := f.farm.Load()
		return RawSliceSnapshot{Kind: kind, Seq: s.Seq, JSON: s.RawJSON()}, true
	default:
		return RawSliceSnapshot{}, false
	}
}

// SubscribeKind subscribes to dirty wake signals for a specific SliceKind.
func (f *StateFeed) SubscribeKind(kind protocol.SliceKind) (<-chan struct{}, func(), bool) {
	switch kind {
	case protocol.SliceKindBoard:
		ch, unsub := f.board.Subscribe()
		return ch, unsub, true
	case protocol.SliceKindSessions:
		ch, unsub := f.sessions.Subscribe()
		return ch, unsub, true
	case protocol.SliceKindCollab:
		ch, unsub := f.collab.Subscribe()
		return ch, unsub, true
	case protocol.SliceKindInbox:
		ch, unsub := f.inbox.Subscribe()
		return ch, unsub, true
	case protocol.SliceKindOps:
		ch, unsub := f.ops.Subscribe()
		return ch, unsub, true
	case protocol.SliceKindFarm:
		ch, unsub := f.farm.Subscribe()
		return ch, unsub, true
	default:
		return nil, nil, false
	}
}

// Close closes all 6 slice topics to drain SSE and desktop subscribers cleanly on shutdown.
func (f *StateFeed) Close() {
	f.board.Close()
	f.sessions.Close()
	f.collab.Close()
	f.inbox.Close()
	f.ops.Close()
	f.farm.Close()
	f.sessionEvents.close()
}
