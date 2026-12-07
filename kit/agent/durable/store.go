package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"sync"

	"vibevalley.dev/vibevalley/kit/db"
)

// Read provides read-only durable queries inside a Store.Read or Store.Write transaction.
type Read struct {
	ctx context.Context
	ops StorageRead
}

// Tx provides atomic read/write durable operations inside a Store.Write transaction.
type Tx struct {
	*Read
	write           StorageWrite
	dbTx            *db.Tx
	NowMS           int64
	events          []DocumentEvent
	tasksChanged    bool
	telemetryEvents []TelemetryEvent
}

// Store is the backend-agnostic durable store facade.
type Store struct {
	backend     StorageBackend
	telemetryMu sync.RWMutex
	telemetry   TelemetrySink
}

// NewStore wraps any StorageBackend in a high-level Store.
func NewStore(backend StorageBackend) *Store {
	return &Store{
		backend:   backend,
		telemetry: NoopTelemetrySink{},
	}
}

// NewMemoryStore creates an in-memory Store using the default system clock.
func NewMemoryStore() *Store {
	return NewStore(NewMemoryStorage())
}

// NewMemoryStoreWithClock creates an in-memory Store using a custom clock function.
func NewMemoryStoreWithClock(clock func() int64) *Store {
	return NewStore(NewMemoryStorageWithClock(clock))
}

// OpenSQLiteMemoryStore opens an in-memory SQLite Store with durable migrations applied.
func OpenSQLiteMemoryStore(ctx context.Context) (*Store, error) {
	sqlStore, err := OpenSQLiteMemory(ctx)
	if err != nil {
		return nil, err
	}
	return NewStore(sqlStore), nil
}

// OpenSQLiteMemoryStoreWithClock opens an in-memory SQLite Store with a custom clock.
func OpenSQLiteMemoryStoreWithClock(ctx context.Context, clock func() int64) (*Store, error) {
	sqlStore, err := OpenSQLiteMemoryWithClock(ctx, clock)
	if err != nil {
		return nil, err
	}
	return NewStore(sqlStore), nil
}

// OpenSQLiteFileStore opens a file-backed WAL SQLite Store with split read/write pools.
func OpenSQLiteFileStore(ctx context.Context, path string) (*Store, error) {
	sqlStore, err := OpenSQLiteFile(ctx, path)
	if err != nil {
		return nil, err
	}
	return NewStore(sqlStore), nil
}

// OpenSQLiteFileStoreWithClock opens a file-backed WAL SQLite Store with a custom clock.
func OpenSQLiteFileStoreWithClock(ctx context.Context, path string, clock func() int64) (*Store, error) {
	sqlStore, err := OpenSQLiteFileWithClock(ctx, path, clock)
	if err != nil {
		return nil, err
	}
	return NewStore(sqlStore), nil
}

// OpenSQLiteReadOnlyStore opens an existing SQLite database file in read-only mode.
func OpenSQLiteReadOnlyStore(ctx context.Context, path string) (*Store, error) {
	sqlStore, err := OpenSQLiteReadOnly(ctx, path)
	if err != nil {
		return nil, err
	}
	return NewStore(sqlStore), nil
}

// OpenJSONLStore opens a JSONL directory Store with the given JsonlOptions.
func OpenJSONLStore(dir string, opts JsonlOptions) (*Store, error) {
	js, err := OpenJSONLStorageWithOptions(dir, opts)
	if err != nil {
		return nil, err
	}
	return NewStore(js), nil
}

// OpenJSONLReadOnlyStore opens an existing JSONL directory Store in read-only mode.
func OpenJSONLReadOnlyStore(dir string) (*Store, error) {
	js, err := OpenJSONLStorageReadOnly(dir)
	if err != nil {
		return nil, err
	}
	return NewStore(js), nil
}

// OpenAnyReadOnlyStore opens either a JSONL directory or a SQLite database file in read-only mode.
func OpenAnyReadOnlyStore(ctx context.Context, path string) (*Store, error) {
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return OpenJSONLReadOnlyStore(path)
	}
	return OpenSQLiteReadOnlyStore(ctx, path)
}

// SetTelemetry replaces the Store's telemetry sink (nil resets to NoopTelemetrySink).
func (s *Store) SetTelemetry(sink TelemetrySink) {
	if sink == nil {
		sink = NoopTelemetrySink{}
	}
	s.telemetryMu.Lock()
	s.telemetry = sink
	s.telemetryMu.Unlock()
}

func (s *Store) emitTelemetry(ev TelemetryEvent) {
	s.telemetryMu.RLock()
	sink := s.telemetry
	s.telemetryMu.RUnlock()
	if sink != nil {
		sink.Record(ev)
	}
}

// BackendKind returns the backend identifier ("memory", "jsonl", "sqlite", "postgres", or custom).
func (s *Store) BackendKind() string { return s.backend.Kind() }

// IsReadOnly reports whether the underlying backend is open read-only.
func (s *Store) IsReadOnly() bool { return s.backend.IsReadOnly() }

// NowMS returns the backend clock's current Unix epoch timestamp in milliseconds.
func (s *Store) NowMS() int64 { return s.backend.NowMS() }

// Stats returns a snapshot of write transaction commit statistics.
func (s *Store) Stats() CommitStats { return s.backend.Stats() }

// SubscribeDocuments subscribes to committed DocumentEvents.
func (s *Store) SubscribeDocuments() (<-chan DocumentEvent, func(), error) {
	return s.backend.SubscribeDocuments()
}

// SubscribeTasks subscribes to coalesced task/signal wakeup hints.
func (s *Store) SubscribeTasks() (<-chan struct{}, func(), error) {
	return s.backend.SubscribeTasks()
}

// PruneExpiredBatch removes up to limit expired rows per durable table older than beforeMS.
func (s *Store) PruneExpiredBatch(ctx context.Context, beforeMS int64, limit uint64) (PruneReport, error) {
	return s.backend.PruneExpiredBatch(ctx, beforeMS, limit)
}

// Close closes the underlying storage backend and all live subscriptions.
func (s *Store) Close(ctx context.Context) error {
	return s.backend.Close(ctx)
}

// Read executes fn inside a consistent read transaction.
func (s *Store) Read(ctx context.Context, fn func(r *Read) error) error {
	return s.backend.ReadTx(ctx, func(ops StorageRead) error {
		return fn(&Read{ctx: ctx, ops: ops})
	})
}

// Write executes fn inside an atomic ACID write transaction.
// Document events, task wake hints, and telemetry events are published ONLY after commit succeeds.
func (s *Store) Write(ctx context.Context, fn func(tx *Tx) error) error {
	var stagedTelemetry []TelemetryEvent
	err := s.backend.WriteTx(ctx, func(ops StorageRead, write StorageWrite, dbTx *db.Tx, nowMS int64) (WriteOutcome, error) {
		stagedTelemetry = nil
		tx := &Tx{
			Read:  &Read{ctx: ctx, ops: ops},
			write: write,
			dbTx:  dbTx,
			NowMS: nowMS,
		}
		if err := fn(tx); err != nil {
			return WriteOutcome{}, err
		}
		stagedTelemetry = tx.telemetryEvents
		return WriteOutcome{
			Events:       tx.events,
			TasksChanged: tx.tasksChanged,
		}, nil
	})
	if err != nil {
		return err
	}
	for _, ev := range stagedTelemetry {
		s.emitTelemetry(ev)
	}
	return nil
}

// Read document & query methods

func (r *Read) Document(scope, id, kind string) (*Document, error) {
	return r.ops.Document(r.ctx, scope, id, kind)
}

func (r *Read) DocumentsByKind(scope, kind string) ([]Document, error) {
	return r.ops.DocumentsByKind(r.ctx, scope, kind)
}

func (r *Read) DocumentsByScope(scope, id string) ([]Document, error) {
	return r.ops.DocumentsByScope(r.ctx, scope, id)
}

func (r *Read) QueryDocuments(spec QuerySpec) (CursorPage[Document], error) {
	return r.ops.QueryDocuments(r.ctx, spec)
}

func (r *Read) QueryConversations(spec QuerySpec) (CursorPage[Conversation], error) {
	return r.ops.QueryConversations(r.ctx, spec)
}

func (r *Read) QueryEntries(spec QuerySpec) (CursorPage[Entry], error) {
	return r.ops.QueryEntries(r.ctx, spec)
}

func (r *Read) QuerySubmissions(spec QuerySpec) (CursorPage[Submission], error) {
	return r.ops.QuerySubmissions(r.ctx, spec)
}

func (r *Read) QueryTasks(spec QuerySpec) (CursorPage[Task], error) {
	return r.ops.QueryTasks(r.ctx, spec)
}

func (r *Read) QuerySignals(spec QuerySpec) (CursorPage[Signal], error) {
	return r.ops.QuerySignals(r.ctx, spec)
}

// Tx document, alert, and SQL transaction methods

func (tx *Tx) recordTelemetry(ev TelemetryEvent) {
	tx.telemetryEvents = append(tx.telemetryEvents, ev)
}

// DBTx returns the active *db.Tx when running on a *db.SqlPool-backed SqlStorage, or nil.
func (tx *Tx) DBTx() *db.Tx {
	return tx.dbTx
}

// SQLTx returns the active *sql.Tx when running on a *db.SqlPool-backed SqlStorage, or nil.
func (tx *Tx) SQLTx() *sql.Tx {
	if tx.dbTx == nil {
		return nil
	}
	return tx.dbTx.SQLTx()
}

// PutDocument upserts a versioned JSON document and stages a post-commit DocumentEvent.
func (tx *Tx) PutDocument(scope, id, kind string, state json.RawMessage) (Document, error) {
	if scope == "" || id == "" || kind == "" {
		return Document{}, NewError(ErrInvalid, "document key is empty")
	}
	norm, err := normalizeJSON(state, "null")
	if err != nil {
		return Document{}, err
	}
	rev, err := tx.write.PutDocument(tx.ctx, scope, id, kind, norm, tx.NowMS)
	if err != nil {
		return Document{}, err
	}
	doc := Document{
		ScopeKind:   scope,
		ScopeID:     id,
		DocKind:     kind,
		Rev:         rev,
		State:       norm,
		UpdatedAtMS: tx.NowMS,
	}
	tx.events = append(tx.events, DocumentEvent{
		Document: doc.clone(),
		Retired:  false,
		Durable:  true,
	})
	return doc, nil
}

// DeleteDocument removes an existing document and stages a retired DocumentEvent.
func (tx *Tx) DeleteDocument(scope, id, kind string) error {
	doc, err := tx.Document(scope, id, kind)
	if err != nil {
		return err
	}
	if doc != nil {
		if err := tx.write.DeleteDocument(tx.ctx, scope, id, kind); err != nil {
			return err
		}
		retired := doc.clone()
		retired.UpdatedAtMS = tx.NowMS
		tx.events = append(tx.events, DocumentEvent{
			Document: retired,
			Retired:  true,
			Durable:  true,
		})
	}
	return nil
}

type inboxDocument struct {
	Items []json.RawMessage `json:"items"`
}

// Alert appends value to the conversation's `pi.inbox` document (or `global/inbox` when conversation is empty).
func (tx *Tx) Alert(conversation string, value json.RawMessage) (Document, error) {
	scope := "global"
	id := "inbox"
	if conversation != "" {
		scope = ConversationScope
		id = conversation
	}
	normVal, err := normalizeJSON(value, "null")
	if err != nil {
		return Document{}, err
	}
	existing, err := tx.Document(scope, id, "pi.inbox")
	if err != nil {
		return Document{}, err
	}
	var obj map[string]json.RawMessage
	if existing == nil {
		obj = map[string]json.RawMessage{"items": json.RawMessage("[]")}
	} else {
		obj, err = decodeJSONObject(existing.State)
		if err != nil {
			return Document{}, NewError(ErrInvalid, "inbox document must be an object")
		}
	}
	rawItems, ok := obj["items"]
	if !ok {
		return Document{}, NewError(ErrInvalid, "inbox items must be an array")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(rawItems, &items); err != nil || items == nil {
		return Document{}, NewError(ErrInvalid, "inbox items must be an array")
	}
	items = append(items, normVal)
	itemsJSON, err := json.Marshal(items)
	if err != nil {
		return Document{}, WrapError(ErrJSON, "marshal inbox items", err)
	}
	obj["items"] = itemsJSON
	encoded, err := encodeJSONObject(obj)
	if err != nil {
		return Document{}, err
	}
	return tx.PutDocument(scope, id, "pi.inbox", encoded)
}
