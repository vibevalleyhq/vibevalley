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
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/crdt"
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

// IssueAcceptanceNote links an issue's numeric number to its optional acceptance note ID.
type IssueAcceptanceNote struct {
	IssueNumber int64
	NoteID      *protocol.NoteId
}

// ImportedAttachment holds the filename and raw bytes returned when importing a chat attachment.
type ImportedAttachment struct {
	Filename string
	Bytes    []byte
}

// NoteHost is the narrow dependency-inversion port decoupling NoteManager from SQLite,
// media jobs, attachments, and server state slices.
type NoteHost interface {
	Now() int64
	Clock() core.Clock
	Tasks() *core.TaskGroup
	Fetcher() UnfurlFetcher
	MarkDirty(mask protocol.SliceMask)

	GetNote(ctx context.Context, id protocol.NoteId) (*NoteRow, error)
	ListNotes(ctx context.Context, filter NoteListFilter) ([]NoteRow, error)
	ListVersions(ctx context.Context, noteID protocol.NoteId) ([]VersionRow, error)
	VersionsByNoteIDs(ctx context.Context, noteIDs []protocol.NoteId) (map[protocol.NoteId][]VersionRow, error)
	GetVersion(ctx context.Context, noteID protocol.NoteId, version int64) (*VersionRow, error)
	DeleteNote(ctx context.Context, id protocol.NoteId) error

	CollabSnapshot(ctx context.Context, noteID protocol.NoteId) ([]byte, bool, error)
	UpsertCollabSnapshot(ctx context.Context, noteID protocol.NoteId, snapshot []byte, at int64) error
	FileChangesAfter(ctx context.Context, noteID protocol.NoteId, afterSeq int64, limit int64) ([]FileChangeRow, error)

	StoredSuggestions(ctx context.Context, noteID protocol.NoteId, limit int64) ([]StoredSuggestion, error)
	StoredSuggestion(ctx context.Context, suggestionID string) (*StoredSuggestion, error)
	AddSuggestion(ctx context.Context, sug StoredSuggestion) error
	ResolveSuggestion(ctx context.Context, id string, status protocol.SuggestionStatus, at int64, resolvedBy string) error

	CreateNote(ctx context.Context, commit NoteCreateCommit) error
	CommitNoteEdit(ctx context.Context, commit NoteCommitInput) (bool, error)
	AddNoteVersion(ctx context.Context, ver NewVersion) error
	UpdateNoteMeta(ctx context.Context, update NoteMetaUpdate) error

	ResolveIssueRef(ctx context.Context, issueRef string) (string, bool, error)
	IssueAcceptanceNote(ctx context.Context, issueRef string) (*IssueAcceptanceNote, error)
	IsAcceptanceNoteDispatched(ctx context.Context, noteID protocol.NoteId) (bool, error)
	IssueRepo(ctx context.Context, issueID string) (repo *string, exists bool, err error)

	ReadAttachmentForImport(ctx context.Context, attachmentID string) (*ImportedAttachment, error)
}

// NoteRow is the SQL persistence projection for a note record.
type NoteRow struct {
	ID                protocol.NoteId
	Title             string
	NoteType          protocol.NoteType
	ParentID          *protocol.NoteId
	SortOrder         int64
	InTree            bool
	Preview           *protocol.NotePreview
	ByID              string
	ByName            string
	Version           int64
	Seq               int64
	HumanTouchedPaths []string
	CreatedAt         int64
	UpdatedAt         int64
}

// NewNote holds creation fields for a new note row.
type NewNote struct {
	ID        protocol.NoteId
	Title     string
	NoteType  protocol.NoteType
	ParentID  *protocol.NoteId
	SortOrder int64
	InTree    bool
	Preview   *protocol.NotePreview
	ByID      string
	ByName    string
	Version   int64
	CreatedAt int64
}

// NewVersion holds fields for an immutable version snapshot record.
type NewVersion struct {
	NoteID    protocol.NoteId
	Version   int64
	StorageID string
	Size      int64
	Note      *string
	ByID      string
	ByName    string
	CreatedAt int64
}

// VersionRow is a persisted version snapshot record.
type VersionRow struct {
	Version   int64
	StorageID string
	Size      int64
	Note      *string
	ByID      string
	ByName    string
	CreatedAt int64
}

// FileChangeRow is one note_change journal row.
type FileChangeRow struct {
	Seq       int64
	Frontiers *string
	Actor     string
	Paths     []string
	Deleted   []string
}

// StoredSuggestion wraps a wire Suggestion with its commit origin metadata.
type StoredSuggestion struct {
	Wire   protocol.Suggestion
	Origin *string
}

// CollabSnapshotRow holds the persisted binary CRDT snapshot for a note.
type CollabSnapshotRow struct {
	NoteID    protocol.NoteId
	Snapshot  []byte
	UpdatedAt int64
}

// NoteListFilterKind discriminates NoteListFilter variants.
type NoteListFilterKind int

const (
	NoteListFilterAll NoteListFilterKind = iota
	NoteListFilterInChannel
	NoteListFilterForIssue
	NoteListFilterChildren
)

// NoteListFilter selects a filtered note list from NoteHost.
type NoteListFilter struct {
	Kind     NoteListFilterKind
	NoteType *protocol.NoteType
	Limit    int64
	Channel  string
	IssueID  string
	ParentID *protocol.NoteId
}

// NoteCreateCommit is the atomic creation payload across note, version, collab, and links.
type NoteCreateCommit struct {
	Note        NewNote
	Version     NewVersion
	DocSnapshot []byte
	IssueID     *string
	ChannelID   *string
	Actor       string
	Frontiers   *string
	Paths       []string
	ParsedLinks []protocol.NoteLinkRef
	SyncPreview *protocol.NotePreview
	At          int64
}

// NoteCommitInput is the atomic edit commit payload across note, note_collab, note_change,
// note_suggestion, entity_link, and linked issue acceptance progress.
type NoteCommitInput struct {
	NoteID             protocol.NoteId
	NoteType           protocol.NoteType
	NewSeq             int64
	NewTitle           *string
	DocSnapshot        []byte
	Actor              string
	RecordHumanTouched bool
	Frontiers          *string
	WrittenPaths       []string
	DeletedPaths       []string
	ParsedLinks        []protocol.NoteLinkRef
	HasParsedLinks     bool
	Preview            *protocol.NotePreview
	Acceptance         *protocol.AcceptanceProgress
	AcceptedSuggestion *AcceptedSuggestionRef
	At                 int64
}

// AcceptedSuggestionRef identifies a suggestion resolved as part of an atomic note commit.
type AcceptedSuggestionRef struct {
	SuggestionID string
	ResolvedBy   string
}

// NoteMetaUpdate is the atomic metadata update payload for renaming, tree ordering, in_tree, and explicit issue link.
type NoteMetaUpdate struct {
	NoteID           protocol.NoteId
	NewTitle         *string
	InTree           *bool
	HasTreeOrder     bool
	ParentID         *protocol.NoteId
	SortOrder        int64
	HasExplicitIssue bool
	ExplicitIssueID  *string
	At               int64
}

// Create initializes a new managed note directory, immutable v1 snapshot, CRDT snapshot, and host record.
func (m *NoteManager) Create(ctx context.Context, maker Maker, req protocol.NoteRequest) (protocol.Note, error) {
	title, err := m.checkTitle(req.Title)
	if err != nil {
		return protocol.Note{}, err
	}
	ty := req.NoteType

	var parentID *protocol.NoteId
	if req.ParentId != nil && strings.TrimSpace(string(*req.ParentId)) != "" {
		pid := protocol.NoteId(strings.TrimSpace(string(*req.ParentId)))
		if _, err := m.row(ctx, pid); err != nil {
			return protocol.Note{}, err
		}
		parentID = &pid
	}
	var sortOrder int64
	if req.SortOrder != nil {
		sortOrder = *req.SortOrder
	}

	var initialFiles []protocol.NoteFileWriteItem
	if req.Files != nil {
		initialFiles = append(initialFiles, (*req.Files)...)
	}
	var entryContent *string
	if req.Content != nil {
		entryContent = req.Content
	} else if req.Markdown != nil {
		seeded := MarkdownEntryContent(ty, title, *req.Markdown)
		entryContent = &seeded
	}
	if entryContent != nil {
		entryPath := protocol.TypeSpec(ty).EntryPath
		hasEntry := false
		for _, f := range initialFiles {
			if f.Path == entryPath {
				hasEntry = true
				break
			}
		}
		if !hasEntry {
			enc := protocol.NoteFileEncodingUtf8
			mime := guessMIME(entryPath, []byte(*entryContent))
			initialFiles = append(initialFiles, protocol.NoteFileWriteItem{
				Path:     entryPath,
				Content:  *entryContent,
				Encoding: &enc,
				Mime:     &mime,
			})
		}
	}

	channelID := cleanOptStr(req.Channel)
	var issueID *string
	if req.Issue != nil && strings.TrimSpace(*req.Issue) != "" {
		resolved, err := m.issueIDForRef(ctx, *req.Issue)
		if err != nil {
			return protocol.Note{}, err
		}
		issueID = &resolved
	}
	inTree := true
	if req.InTree != nil {
		inTree = *req.InTree
	}

	id := protocol.NoteId(newPrefixedID("note"))
	initRes, err := m.Storage.InitDirectory(string(id), ty, title, nil, initialFiles)
	if err != nil {
		return protocol.Note{}, err
	}
	if !inTree {
		if err := m.Storage.SetManifestInTree(string(id), ty, title, new(false)); err != nil {
			_ = m.Storage.DeleteDirectory(string(id))
			return protocol.Note{}, err
		}
	}
	storageID, size, err := m.Storage.SnapshotVersion(string(id))
	if err != nil {
		_ = m.Storage.DeleteDirectory(string(id))
		return protocol.Note{}, err
	}

	at := m.host.Now()
	summary := req.Note
	if summary == nil {
		s := "Create " + title
		summary = &s
	}
	meta := CommitMetaForMaker(maker, summary, at)
	doc := NewCollabDoc()
	if err := ingestFilesIntoDoc(doc, initRes.Raw, nil); err != nil {
		_ = m.Storage.DeleteDirectory(string(id))
		return protocol.Note{}, err
	}
	if err := doc.Commit(meta); err != nil {
		_ = m.Storage.DeleteDirectory(string(id))
		return protocol.Note{}, internalErr("collab commit on create", err)
	}
	frontiersB64 := crdt.EncodeFrontiers(doc.Frontiers())
	docBytes, err := doc.ExportSnapshot()
	if err != nil {
		_ = m.Storage.DeleteDirectory(string(id))
		return protocol.Note{}, internalErr("export snapshot on create", err)
	}

	preview := ExtractNotePreview(ty, initRes.Raw)
	byName := m.actorName(maker.By)
	noteMsg := cleanOptStr(req.Note)
	paths := make([]string, len(initRes.Metas))
	for i, fm := range initRes.Metas {
		paths[i] = fm.Path
	}
	parsedLinks := ExtractNoteParsedLinks(id, title, ty, initRes.Raw)
	if err := m.host.CreateNote(ctx, NoteCreateCommit{
		Note: NewNote{
			ID:        id,
			Title:     title,
			NoteType:  ty,
			ParentID:  parentID,
			SortOrder: sortOrder,
			InTree:    inTree,
			Preview:   &preview,
			ByID:      maker.By,
			ByName:    byName,
			Version:   1,
			CreatedAt: at,
		},
		Version: NewVersion{
			NoteID:    id,
			Version:   1,
			StorageID: storageID,
			Size:      size,
			Note:      noteMsg,
			ByID:      maker.By,
			ByName:    byName,
			CreatedAt: at,
		},
		DocSnapshot: docBytes,
		IssueID:     issueID,
		ChannelID:   channelID,
		Actor:       meta.Author,
		Frontiers:   &frontiersB64,
		Paths:       paths,
		ParsedLinks: parsedLinks,
		At:          at,
	}); err != nil {
		_ = m.Storage.DeleteDirectory(string(id))
		return protocol.Note{}, err
	}
	m.cacheCreatedDoc(id, doc, at)
	m.host.MarkDirty(protocol.SliceMaskCollab)
	return m.Get(ctx, id)
}

// Version creates a new immutable version snapshot (optionally writing entry content first).
func (m *NoteManager) Version(ctx context.Context, maker Maker, req protocol.NoteVersionRequest) (protocol.Note, error) {
	meta := CommitMetaForMaker(maker, req.Note, m.host.Now())
	return m.VersionWithMeta(ctx, maker, req, meta)
}

// VersionWithMeta creates an immutable version snapshot using explicit CommitMeta.
func (m *NoteManager) VersionWithMeta(ctx context.Context, maker Maker, req protocol.NoteVersionRequest, meta crdt.CommitMeta) (protocol.Note, error) {
	m.FlushPendingWrites(ctx, req.ID)
	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	if req.Content != nil {
		entryPath := protocol.TypeSpec(row.NoteType).EntryPath
		enc := protocol.NoteFileEncodingUtf8
		mime := guessMIME(entryPath, []byte(*req.Content))
		origin := meta.Origin
		if _, err := m.WriteFilesWithMeta(ctx, maker, protocol.NoteFileWriteRequest{
			ID: row.ID,
			Files: []protocol.NoteFileWriteItem{{
				Path:     entryPath,
				Content:  *req.Content,
				Encoding: &enc,
				Mime:     &mime,
			}},
			Origin:   &origin,
			Summary:  req.Note,
			Announce: new(false),
		}, meta); err != nil {
			return protocol.Note{}, err
		}
	}

	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	defer unlock()

	fresh, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	nextVer := fresh.Version + 1
	storageID, size, err := m.Storage.SnapshotVersion(string(fresh.ID))
	if err != nil {
		return protocol.Note{}, err
	}
	at := m.host.Now()
	if err := m.host.AddNoteVersion(ctx, NewVersion{
		NoteID:    fresh.ID,
		Version:   nextVer,
		StorageID: storageID,
		Size:      size,
		Note:      cleanOptStr(req.Note),
		ByID:      maker.By,
		ByName:    m.actorName(maker.By),
		CreatedAt: at,
	}); err != nil {
		return protocol.Note{}, err
	}
	m.host.MarkDirty(protocol.SliceMaskCollab)
	return m.Get(ctx, fresh.ID)
}

// Update mutates note metadata (title, parentId, sortOrder, inTree, issue) with cycle-free PageTree checks.
func (m *NoteManager) Update(ctx context.Context, req protocol.NoteUpdateRequest) (protocol.Note, error) {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	at := m.host.Now()

	var newTitle *string
	if req.Title != nil {
		checked, err := m.checkTitle(*req.Title)
		if err != nil {
			return protocol.Note{}, err
		}
		newTitle = &checked
	}

	hasExplicitIssue := false
	var explicitIssueID *string
	if req.Issue != nil {
		hasExplicitIssue = true
		if trimmed := strings.TrimSpace(*req.Issue); trimmed != "" {
			resolved, err := m.issueIDForRef(ctx, trimmed)
			if err != nil {
				return protocol.Note{}, err
			}
			explicitIssueID = &resolved
		}
	}

	touchTree := req.ParentId != nil || req.SortOrder != nil
	nextParent := row.ParentID
	if req.ParentId != nil {
		if trimmed := strings.TrimSpace(*req.ParentId); trimmed == "" {
			nextParent = nil
		} else {
			pid := protocol.NoteId(trimmed)
			nextParent = &pid
		}
	}
	nextSort := row.SortOrder
	if req.SortOrder != nil {
		nextSort = *req.SortOrder
	}

	if touchTree {
		allNotes, err := m.host.ListNotes(ctx, NoteListFilter{Kind: NoteListFilterAll, Limit: 100_000})
		if err != nil {
			return protocol.Note{}, err
		}
		treeMap := make(map[protocol.NoteId]PageTreeNode, len(allNotes))
		for _, n := range allNotes {
			inTree := n.InTree
			treeMap[n.ID] = PageTreeNode{ID: n.ID, ParentID: n.ParentID, SortOrder: n.SortOrder, InTree: &inTree}
		}
		if err := ValidatePageTreeMove(treeMap, row.ID, nextParent); err != nil {
			return protocol.Note{}, err
		}
	}

	targetTitle := row.Title
	if newTitle != nil {
		targetTitle = *newTitle
		if err := m.Storage.SyncManifestTitle(string(row.ID), row.NoteType, targetTitle); err != nil {
			return protocol.Note{}, err
		}
	}
	if req.InTree != nil {
		if err := m.Storage.SetManifestInTree(string(row.ID), row.NoteType, targetTitle, req.InTree); err != nil {
			return protocol.Note{}, err
		}
	}

	if err := m.host.UpdateNoteMeta(ctx, NoteMetaUpdate{
		NoteID:           row.ID,
		NewTitle:         newTitle,
		InTree:           req.InTree,
		HasTreeOrder:     touchTree,
		ParentID:         nextParent,
		SortOrder:        nextSort,
		HasExplicitIssue: hasExplicitIssue,
		ExplicitIssueID:  explicitIssueID,
		At:               at,
	}); err != nil {
		return protocol.Note{}, err
	}
	m.host.MarkDirty(protocol.SliceMaskCollab)
	return m.Get(ctx, row.ID)
}

// MoveInTree moves a note in the PageTree with cycle-free validation.
func (m *NoteManager) MoveInTree(ctx context.Context, req protocol.NoteTreeMoveRequest) (protocol.Note, error) {
	parentStr := ""
	if req.ParentId != nil {
		parentStr = string(*req.ParentId)
	}
	sortOrder := req.SortOrder
	return m.Update(ctx, protocol.NoteUpdateRequest{
		ID:        req.ID,
		ParentId:  &parentStr,
		SortOrder: &sortOrder,
	})
}

// Delete promotes any direct children to the deleted note's parent (preventing orphans),
// removes live & snapshot directories, evicts caches, and deletes the host record.
func (m *NoteManager) Delete(ctx context.Context, id protocol.NoteId) error {
	m.FlushPendingWrites(ctx, id)
	unlock, err := m.docLocks.Lock(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()

	row, err := m.row(ctx, id)
	if err != nil {
		return err
	}

	// Promote direct children before deleting parent.
	allNotes, err := m.host.ListNotes(ctx, NoteListFilter{Kind: NoteListFilterAll, Limit: 100_000})
	if err != nil {
		return err
	}
	treeMap := make(map[protocol.NoteId]PageTreeNode, len(allNotes))
	for _, n := range allNotes {
		inTree := n.InTree
		treeMap[n.ID] = PageTreeNode{ID: n.ID, ParentID: n.ParentID, SortOrder: n.SortOrder, InTree: &inTree}
	}
	if plan, pErr := PlanPageTreeDelete(treeMap, row.ID); pErr == nil {
		at := m.host.Now()
		for _, childID := range plan.PromotedChildID {
			childNode := treeMap[childID]
			if err := m.host.UpdateNoteMeta(ctx, NoteMetaUpdate{
				NoteID:       childID,
				HasTreeOrder: true,
				ParentID:     plan.NewChildParent,
				SortOrder:    childNode.SortOrder,
				At:           at,
			}); err != nil {
				return err
			}
		}
	}

	m.invalidateCollabRoom(id)
	m.presenceMu.Lock()
	delete(m.presenceRooms, id)
	m.presenceMu.Unlock()

	if err := m.host.DeleteNote(ctx, id); err != nil {
		return err
	}
	if err := m.Storage.DeleteDirectory(string(id)); err != nil {
		return err
	}
	m.emitChange(id, protocol.NoteEvent{Tag: protocol.NoteEventTagReset})
	m.host.MarkDirty(protocol.SliceMaskCollab)
	return nil
}

// SetCover sets, repositions, or clears a note cover image.
func (m *NoteManager) SetCover(ctx context.Context, req protocol.NoteCoverSetRequest) (*protocol.NoteCover, error) {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return nil, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return nil, err
	}

	mutation, err := m.Storage.MutateCover(string(row.ID), row.NoteType, row.Title, row.Seq, req)
	if err != nil {
		return nil, err
	}
	if !mutation.TouchedDirectory {
		m.host.MarkDirty(protocol.SliceMaskCollab)
		return mutation.Cover, nil
	}

	freshDisk, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return nil, err
	}
	for _, fm := range mutation.WrittenFiles {
		if raw, ok := freshDisk[fm.Path]; ok {
			if err := upsertSingleFileInDoc(doc, fm.Path, fm.Mime, raw); err != nil {
				return nil, err
			}
		} else if strings.HasPrefix(fm.Path, "asset/") {
			if err := upsertAssetRefInDoc(doc, fm.Path, fm.Mime, fm.Hash); err != nil {
				return nil, err
			}
		}
	}
	for _, del := range mutation.DeletedFiles {
		_ = doc.DeleteStoreEntry(del)
	}
	summary := "Set note cover"
	if req.Clear != nil && *req.Clear {
		summary = "Clear note cover"
	}
	at := m.host.Now()
	meta := crdt.CommitMeta{
		Author:  NoteUserOrigin,
		Origin:  NoteUserOrigin,
		Summary: &summary,
		At:      at,
	}
	if _, err := m.finalizeNoteCommit(ctx, row, noteTxCommit{
		doc:          doc,
		finalFiles:   freshDisk,
		commitMeta:   &meta,
		writtenFiles: mutation.WrittenFiles,
		deletedPaths: mutation.DeletedFiles,
		at:           at,
	}); err != nil {
		m.invalidateCollabRoom(row.ID)
		return nil, err
	}
	return mutation.Cover, nil
}

// Get returns a hydrated wire protocol.Note (including versions, preview, and cover).
func (m *NoteManager) Get(ctx context.Context, id protocol.NoteId) (protocol.Note, error) {
	row, err := m.row(ctx, id)
	if err != nil {
		return protocol.Note{}, err
	}
	vers, err := m.host.ListVersions(ctx, row.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	return m.hydrateNote(row, vers), nil
}

// List lists notes filtered by channel, issue, parentId, or noteType.
func (m *NoteManager) List(ctx context.Context, req protocol.NoteListRequest) ([]protocol.Note, error) {
	var filter NoteListFilter
	switch {
	case req.Channel != nil && strings.TrimSpace(*req.Channel) != "":
		filter = NoteListFilter{Kind: NoteListFilterInChannel, Channel: strings.TrimSpace(*req.Channel), NoteType: req.NoteType}
	case req.Issue != nil && strings.TrimSpace(*req.Issue) != "":
		issueID, err := m.issueIDForRef(ctx, *req.Issue)
		if err != nil {
			return nil, err
		}
		filter = NoteListFilter{Kind: NoteListFilterForIssue, IssueID: issueID, NoteType: req.NoteType}
	case req.ParentId != nil:
		filter = NoteListFilter{Kind: NoteListFilterChildren, ParentID: req.ParentId, NoteType: req.NoteType}
	default:
		filter = NoteListFilter{Kind: NoteListFilterAll, NoteType: req.NoteType, Limit: 1000}
	}
	rows, err := m.host.ListNotes(ctx, filter)
	if err != nil {
		return nil, err
	}
	ids := make([]protocol.NoteId, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	verMap, err := m.host.VersionsByNoteIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Note, len(rows))
	for i := range rows {
		out[i] = m.hydrateNote(&rows[i], verMap[rows[i].ID])
	}
	return out, nil
}

// Read reads the primary entry file (or directory summary) of a note at live head or a version.
func (m *NoteManager) Read(ctx context.Context, req protocol.NoteReadRequest) (protocol.NoteContent, error) {
	if req.Version == nil {
		m.FlushPendingWrites(ctx, req.ID)
	}
	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteContent{}, err
	}
	verNum := row.Version
	var storageID *string
	if req.Version != nil {
		ver, err := m.host.GetVersion(ctx, row.ID, *req.Version)
		if err != nil {
			return protocol.NoteContent{}, err
		}
		if ver == nil {
			return protocol.NoteContent{}, noteNotFoundErr(
				fmt.Sprintf("version %d of note %q not found", *req.Version, row.Title),
			)
		}
		verNum = ver.Version
		storageID = &ver.StorageID
	}
	entryPath := protocol.TypeSpec(row.NoteType).EntryPath
	fc, err := m.Storage.ReadFile(string(row.ID), row.Title, entryPath, storageID)
	if err != nil {
		return protocol.NoteContent{}, err
	}
	return protocol.NoteContent{
		Version: verNum,
		Content: fc.Content,
	}, nil
}

func (m *NoteManager) hydrateNote(row *NoteRow, vers []VersionRow) protocol.Note {
	wireVers := make([]protocol.NoteVersion, len(vers))
	for i, v := range vers {
		noteStr := ""
		if v.Note != nil {
			noteStr = *v.Note
		}
		wireVers[i] = protocol.NoteVersion{
			Version: v.Version,
			Size:    v.Size,
			Note:    noteStr,
			By:      v.ByID,
			ByName:  v.ByName,
			At:      v.CreatedAt,
		}
	}
	var preview *protocol.NotePreview
	if row.Preview != nil {
		p := *row.Preview
		m.Storage.HydratePreview(string(row.ID), &p)
		preview = &p
	} else {
		p := m.Storage.Preview(string(row.ID), row.NoteType, row.Seq)
		preview = &p
	}
	inTree := row.InTree
	return protocol.Note{
		ID:        row.ID,
		Title:     row.Title,
		NoteType:  row.NoteType,
		ParentId:  row.ParentID,
		SortOrder: row.SortOrder,
		InTree:    &inTree,
		By:        row.ByID,
		ByName:    row.ByName,
		Version:   row.Version,
		Seq:       row.Seq,
		Versions:  wireVers,
		At:        row.CreatedAt,
		Updated:   row.UpdatedAt,
		Preview:   preview,
		Cover:     m.Storage.Cover(string(row.ID)),
	}
}
