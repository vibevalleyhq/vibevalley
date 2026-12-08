package note

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/crdt"
)

// NoteUserOrigin is the canonical origin/author string for local human edits.
const NoteUserOrigin = "user"

const (
	defaultStreamBatchWindow = 25 * time.Millisecond
	maxStreamBatchItems      = 64
	noteTitleMaxRunes        = 200
)

// IsUserActor reports whether actor represents a human user (rather than an AI agent).
func IsUserActor(actor string) bool {
	if actor == NoteUserOrigin {
		return true
	}
	if p, ok := protocol.ParseParticipantId(actor); ok {
		return p.IsHuman()
	}
	return false
}

// Maker identifies the creator or editor of a note mutation.
type Maker struct {
	From string
	By   string
	Run  *string
}

// CommitMetaForActor constructs crdt.CommitMeta from an actor identifier.
func CommitMetaForActor(actor string, summary *string, at int64) crdt.CommitMeta {
	if IsUserActor(actor) {
		return crdt.CommitMeta{
			Author:  NoteUserOrigin,
			Origin:  NoteUserOrigin,
			Summary: summary,
			At:      at,
		}
	}
	ag := actor
	return crdt.CommitMeta{
		Author:  actor,
		Agent:   &ag,
		Origin:  "agent:" + actor,
		Summary: summary,
		At:      at,
	}
}

// CommitMetaForMaker constructs crdt.CommitMeta from a Maker identity.
func CommitMetaForMaker(maker Maker, summary *string, at int64) crdt.CommitMeta {
	if IsUserActor(maker.By) {
		return crdt.CommitMeta{
			Author:  NoteUserOrigin,
			Origin:  NoteUserOrigin,
			Summary: summary,
			At:      at,
		}
	}
	if maker.From != maker.By && maker.From != "" {
		ag := maker.By
		sess := maker.From
		turn := uint32(1)
		return crdt.CommitMeta{
			Author:    maker.By,
			Agent:     &ag,
			SessionID: &sess,
			Turn:      &turn,
			Origin:    fmt.Sprintf("session:%s:turn:%d", sess, turn),
			Summary:   summary,
			At:        at,
		}
	}
	return CommitMetaForActor(maker.By, summary, at)
}

type batchKey struct {
	noteID protocol.NoteId
	origin string
}

type writeBatchResult struct {
	res protocol.NoteFileWriteResult
	err error
}

type pendingWriteBatch struct {
	maker   Maker
	meta    crdt.CommitMeta
	items   []protocol.NoteFileWriteItem
	waiters []chan writeBatchResult
	opCount int
}

// OriginWriteBatcher coalesces rapid consecutive writes from the same (noteID, origin)
// within a configurable time window (default 25ms, max 64 ops) into one atomic CRDT commit.
type OriginWriteBatcher struct {
	mu      sync.Mutex
	window  time.Duration
	buckets map[batchKey]*pendingWriteBatch
}

// NewOriginWriteBatcher creates an OriginWriteBatcher with the default 25ms coalescing window.
func NewOriginWriteBatcher() *OriginWriteBatcher {
	return &OriginWriteBatcher{
		window:  defaultStreamBatchWindow,
		buckets: make(map[batchKey]*pendingWriteBatch),
	}
}

// Window returns the active coalescing window duration.
func (b *OriginWriteBatcher) Window() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.window
}

// SetWindow configures the coalescing window duration (0 disables batching).
func (b *OriginWriteBatcher) SetWindow(d time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.window = d
}

func (b *OriginWriteBatcher) enqueue(
	key batchKey,
	maker Maker,
	meta crdt.CommitMeta,
	items []protocol.NoteFileWriteItem,
) (ch <-chan writeBatchResult, isNew bool, hitCap bool) {
	waiter := make(chan writeBatchResult, 1)
	b.mu.Lock()
	defer b.mu.Unlock()

	batch, exists := b.buckets[key]
	if !exists {
		isNew = true
		batch = &pendingWriteBatch{
			maker: maker,
			meta:  meta.Clone(),
		}
		b.buckets[key] = batch
	}
	if meta.Summary != nil {
		s := *meta.Summary
		batch.meta.Summary = &s
	}
	for _, item := range items {
		replaced := false
		for i := range batch.items {
			if batch.items[i].Path == item.Path {
				batch.items[i] = item
				replaced = true
				break
			}
		}
		if !replaced {
			batch.items = append(batch.items, item)
		}
	}
	batch.waiters = append(batch.waiters, waiter)
	batch.opCount++
	hitCap = batch.opCount >= maxStreamBatchItems
	return waiter, isNew, hitCap
}

func (b *OriginWriteBatcher) takeBucket(key batchKey) (*pendingWriteBatch, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	batch, ok := b.buckets[key]
	if ok {
		delete(b.buckets, key)
	}
	return batch, ok
}

func (b *OriginWriteBatcher) takeNoteBuckets(noteID protocol.NoteId) []struct {
	key   batchKey
	batch *pendingWriteBatch
} {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []struct {
		key   batchKey
		batch *pendingWriteBatch
	}
	for k, v := range b.buckets {
		if k.noteID == noteID {
			out = append(out, struct {
				key   batchKey
				batch *pendingWriteBatch
			}{key: k, batch: v})
			delete(b.buckets, k)
		}
	}
	return out
}

func (b *OriginWriteBatcher) takeAllBuckets() []struct {
	key   batchKey
	batch *pendingWriteBatch
} {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]struct {
		key   batchKey
		batch *pendingWriteBatch
	}, 0, len(b.buckets))
	for k, v := range b.buckets {
		out = append(out, struct {
			key   batchKey
			batch *pendingWriteBatch
		}{key: k, batch: v})
		delete(b.buckets, k)
	}
	return out
}

// NoteChangeNotification pairs a note ID with its emitted NoteEvent.
type NoteChangeNotification struct {
	NoteID protocol.NoteId
	Event  protocol.NoteEvent
}

// NoteSuggestionNotification pairs a note ID with its emitted SuggestionEvent.
type NoteSuggestionNotification struct {
	NoteID protocol.NoteId
	Event  protocol.SuggestionEvent
}

// NotePresenceNotification pairs a note ID with its emitted NotePresenceEvent.
type NotePresenceNotification struct {
	NoteID protocol.NoteId
	Event  protocol.NotePresenceEvent
}

// eventBroadcaster is a lightweight, non-blocking, race-safe typed fan-out channel hub.
type eventBroadcaster[T any] struct {
	mu     sync.Mutex
	buf    int
	nextID uint64
	subs   map[uint64]chan T
}

func newEventBroadcaster[T any](buf int) *eventBroadcaster[T] {
	if buf < 1 {
		buf = 64
	}
	return &eventBroadcaster[T]{
		buf:  buf,
		subs: make(map[uint64]chan T),
	}
}

func (b *eventBroadcaster[T]) Subscribe() (<-chan T, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	id := b.nextID
	ch := make(chan T, b.buf)
	b.subs[id] = ch
	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, id)
			close(ch)
			b.mu.Unlock()
		})
	}
	return ch, unsub
}

func (b *eventBroadcaster[T]) Publish(ev T) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, ch := range b.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// NoteManager owns directory-backed notes, collaborative CRDT editing state, live presence,
// human-touch suggestions, Doc/Base/Canvas mutations, acceptance locking, and URL unfurling.
type NoteManager struct {
	host    NoteHost
	Storage *NoteStorage
	Embed   *Unfurler

	changes          *eventBroadcaster[NoteChangeNotification]
	suggestionEvents *eventBroadcaster[NoteSuggestionNotification]
	presenceEvents   *eventBroadcaster[NotePresenceNotification]

	presenceMu    sync.Mutex
	presenceRooms map[protocol.NoteId]*PresenceHub

	writeBatcher         *OriginWriteBatcher
	collabCache          *CollabRoomCache
	collabFlushScheduled atomic.Bool
	docLocks             *core.KeyLock[protocol.NoteId]
}

// OpenNoteManager creates a NoteManager using default CollabCacheConfig.
func OpenNoteManager(host NoteHost, storage *NoteStorage) *NoteManager {
	return OpenNoteManagerWithConfig(host, storage, DefaultCollabCacheConfig())
}

// OpenNoteManagerWithConfig creates a NoteManager with explicit CollabCacheConfig.
func OpenNoteManagerWithConfig(host NoteHost, storage *NoteStorage, cacheCfg CollabCacheConfig) *NoteManager {
	return &NoteManager{
		host:             host,
		Storage:          storage,
		Embed:            NewUnfurler(host.Clock(), host.Fetcher(), true),
		changes:          newEventBroadcaster[NoteChangeNotification](512),
		suggestionEvents: newEventBroadcaster[NoteSuggestionNotification](512),
		presenceEvents:   newEventBroadcaster[NotePresenceNotification](512),
		presenceRooms:    make(map[protocol.NoteId]*PresenceHub),
		writeBatcher:     NewOriginWriteBatcher(),
		collabCache:      NewCollabRoomCache(cacheCfg),
		docLocks:         core.NewKeyLock[protocol.NoteId](),
	}
}

// SetStreamBatchWindow adjusts the OriginWriteBatcher coalescing window.
func (m *NoteManager) SetStreamBatchWindow(d time.Duration) {
	m.writeBatcher.SetWindow(d)
}

// SubscribeChanges subscribes to live NoteEvent broadcasts.
func (m *NoteManager) SubscribeChanges() (<-chan NoteChangeNotification, func()) {
	return m.changes.Subscribe()
}

// SubscribeSuggestions subscribes to live SuggestionEvent broadcasts.
func (m *NoteManager) SubscribeSuggestions() (<-chan NoteSuggestionNotification, func()) {
	return m.suggestionEvents.Subscribe()
}

// SubscribePresence subscribes to live NotePresenceEvent broadcasts.
func (m *NoteManager) SubscribePresence() (<-chan NotePresenceNotification, func()) {
	return m.presenceEvents.Subscribe()
}

func (m *NoteManager) emitChange(noteID protocol.NoteId, ev protocol.NoteEvent) {
	m.changes.Publish(NoteChangeNotification{NoteID: noteID, Event: ev})
}

func (m *NoteManager) emitSuggestions(noteID protocol.NoteId, list []protocol.Suggestion) {
	m.suggestionEvents.Publish(NoteSuggestionNotification{
		NoteID: noteID,
		Event: protocol.SuggestionEvent{
			Tag:         protocol.SuggestionEventKindSuggestions,
			Suggestions: list,
		},
	})
}

func (m *NoteManager) emitPresence(noteID protocol.NoteId, ev protocol.NotePresenceEvent) {
	m.presenceEvents.Publish(NotePresenceNotification{NoteID: noteID, Event: ev})
}

// CollabCacheStats returns current LRU & dirty-flush diagnostics.
func (m *NoteManager) CollabCacheStats() CollabCacheStats {
	return m.collabCache.Stats()
}

func (m *NoteManager) row(ctx context.Context, id protocol.NoteId) (*NoteRow, error) {
	r, err := m.host.GetNote(ctx, id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, noteNotFoundErr(fmt.Sprintf("note %q not found", id))
	}
	return r, nil
}

func (m *NoteManager) actorName(byID string) string {
	if IsUserActor(byID) {
		return "User"
	}
	return byID
}

func (m *NoteManager) checkTitle(raw string) (string, error) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return "", noteRefusedErr("note title cannot be empty")
	}
	if utf8.RuneCountInString(t) > noteTitleMaxRunes {
		return "", noteRefusedErr(fmt.Sprintf("note title exceeds %d characters", noteTitleMaxRunes))
	}
	return t, nil
}

func (m *NoteManager) issueIDForRef(ctx context.Context, issueRef string) (string, error) {
	trimmed := strings.TrimSpace(issueRef)
	found, ok, err := m.host.ResolveIssueRef(ctx, trimmed)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", &DomainError{
			Class:   ErrorClassNotFound,
			BizCode: protocol.BizCodeIssueNotFound,
			Message: fmt.Sprintf("issue %q not found", trimmed),
		}
	}
	return found, nil
}

func newPrefixedID(prefix string) string {
	return prefix + "_" + core.NewID()
}

func (m *NoteManager) presenceHubFor(noteID protocol.NoteId) *PresenceHub {
	m.presenceMu.Lock()
	defer m.presenceMu.Unlock()
	hub, ok := m.presenceRooms[noteID]
	if !ok {
		hub = NewDefaultPresenceHub(m.host.Clock())
		m.presenceRooms[noteID] = hub
	}
	return hub
}
