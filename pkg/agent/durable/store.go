package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sync"

	_ "modernc.org/sqlite"

	"vibevalley.dev/vibevalley/pkg/db"
)

// Read provides read-only durable queries inside a Store.Read or Store.Write transaction.
type Read struct {
	ctx  context.Context
	exec db.Executor
}

// Tx provides atomic read/write durable operations inside a Store.Write transaction.
type Tx struct {
	*Read
	dbTx            *db.Tx
	NowMS           int64
	spCounter       uint64
	events          []DocumentEvent
	tasksChanged    bool
	telemetryEvents []TelemetryEvent
}

// Store is the SQLite-backed ACID durable store for conversations, entries,
// documents, submissions, tasks, and signals.
type Store struct {
	mu          sync.Mutex // serializes write transactions and close
	poolMu      sync.RWMutex
	pool        *db.SqlPool
	ownsPool    bool
	readOnly    bool
	hub         *liveHub
	telemetryMu sync.RWMutex
	telemetry   TelemetrySink
}

func newStoreFromPool(pool *db.SqlPool, ownsPool, readOnly bool, clock func() int64) *Store {
	return &Store{
		pool:      pool,
		ownsPool:  ownsPool,
		readOnly:  readOnly,
		hub:       newLiveHub(clock),
		telemetry: NoopTelemetrySink{},
	}
}

// NewMemoryStore opens an in-memory SQLite Store using the default system clock.
func NewMemoryStore() *Store { return NewMemoryStoreWithClock(NowMS) }

// NewMemoryStoreWithClock opens an in-memory SQLite Store using a custom clock.
func NewMemoryStoreWithClock(clock func() int64) *Store {
	st, err := OpenSQLiteMemoryStoreWithClock(context.Background(), clock)
	if err != nil {
		panic(fmt.Sprintf("durable: open in-memory sqlite: %v", err))
	}
	return st
}

// OpenSQLiteMemoryStore opens an in-memory SQLite Store with durable migrations applied.
func OpenSQLiteMemoryStore(ctx context.Context) (*Store, error) {
	return OpenSQLiteMemoryStoreWithClock(ctx, NowMS)
}

// OpenSQLiteMemoryStoreWithClock opens an in-memory SQLite Store with a custom clock.
func OpenSQLiteMemoryStoreWithClock(ctx context.Context, clock func() int64) (*Store, error) {
	cfg := db.InMemorySQLiteConfig()
	cfg.SlowQueryThreshold = 0
	pool, err := db.OpenSQLite(ctx, cfg)
	if err != nil {
		return nil, WrapError(ErrSQL, "open sqlite memory pool", err)
	}
	if err := MigratePool(ctx, pool); err != nil {
		_ = pool.Close()
		return nil, err
	}
	return newStoreFromPool(pool, true, false, clock), nil
}

// OpenSQLiteFileStore opens a file-backed WAL SQLite Store with split read/write pools.
func OpenSQLiteFileStore(ctx context.Context, path string) (*Store, error) {
	return OpenSQLiteFileStoreWithClock(ctx, path, NowMS)
}

// OpenSQLiteFileStoreWithClock opens a file-backed WAL SQLite Store with a custom clock.
func OpenSQLiteFileStoreWithClock(ctx context.Context, path string, clock func() int64) (*Store, error) {
	wCfg := db.WriterSQLiteConfig(path).WithServerPragmas()
	wCfg.SlowQueryThreshold = 0
	rCfg := db.ReaderSQLiteConfig(path, 4).WithServerPragmas()
	rCfg.SlowQueryThreshold = 0
	pool, err := db.OpenSQLiteSplit(ctx, path, wCfg, rCfg)
	if err != nil {
		return nil, WrapError(ErrSQL, "open sqlite split pool", err)
	}
	if err := MigratePool(ctx, pool); err != nil {
		_ = pool.Close()
		return nil, err
	}
	return newStoreFromPool(pool, true, false, clock), nil
}

// OpenSQLiteReadOnlyStore opens an existing SQLite database file in read-only mode.
func OpenSQLiteReadOnlyStore(ctx context.Context, path string) (*Store, error) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return nil, NewError(ErrInvalid, fmt.Sprintf("sqlite database does not exist: %s", path))
	}
	rCfg := db.ReaderSQLiteConfig(path, 4)
	rCfg.SlowQueryThreshold = 0
	pool, err := db.OpenSQLite(ctx, rCfg)
	if err != nil {
		return nil, WrapError(ErrSQL, "open sqlite read-only pool", err)
	}
	return newStoreFromPool(pool, true, true, NowMS), nil
}

// OpenPoolStore wraps an externally managed *db.SqlPool and applies durable migrations.
// Closing the returned Store will NOT close the caller's pool.
func OpenPoolStore(ctx context.Context, pool *db.SqlPool) (*Store, error) {
	return OpenPoolStoreWithClock(ctx, pool, NowMS)
}

// OpenPoolStoreWithClock wraps an externally managed *db.SqlPool with a custom clock.
func OpenPoolStoreWithClock(ctx context.Context, pool *db.SqlPool, clock func() int64) (*Store, error) {
	if pool == nil {
		return nil, NewError(ErrInvalid, "sql pool is nil")
	}
	if err := MigratePool(ctx, pool); err != nil {
		return nil, err
	}
	return newStoreFromPool(pool, false, false, clock), nil
}

// Pool returns the underlying *db.SqlPool, or nil if closed.
func (s *Store) Pool() *db.SqlPool {
	s.poolMu.RLock()
	defer s.poolMu.RUnlock()
	return s.pool
}

func (s *Store) getPool() (*db.SqlPool, error) {
	s.poolMu.RLock()
	pool := s.pool
	s.poolMu.RUnlock()
	if s.hub.IsClosed() || pool == nil {
		return nil, NewError(ErrClosed, "")
	}
	return pool, nil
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

func (s *Store) BackendKind() string                                     { return db.BackendSQLite.String() }
func (s *Store) IsReadOnly() bool                                        { return s.readOnly }
func (s *Store) NowMS() int64                                            { return s.hub.NowMS() }
func (s *Store) Stats() CommitStats                                      { return s.hub.Stats() }
func (s *Store) SubscribeDocuments() (<-chan DocumentEvent, func(), error) { return s.hub.SubscribeDocuments() }
func (s *Store) SubscribeTasks() (<-chan struct{}, func(), error)        { return s.hub.SubscribeTasks() }

// Close closes the store, all live subscriptions, and the underlying pool if owned.
func (s *Store) Close(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hub.IsClosed() {
		return nil
	}
	s.hub.MarkClosed()
	s.poolMu.Lock()
	pool := s.pool
	owns := s.ownsPool
	s.pool = nil
	s.poolMu.Unlock()
	if owns && pool != nil {
		if err := pool.Close(); err != nil {
			return WrapError(ErrSQL, "close sqlite pool", err)
		}
	}
	return nil
}

func runGuarded(onPanic func(), fn func()) {
	panicked := true
	defer func() {
		if panicked && onPanic != nil {
			onPanic()
		}
	}()
	fn()
	panicked = false
}

// Read executes fn inside a consistent read transaction.
func (s *Store) Read(ctx context.Context, fn func(r *Read) error) error {
	pool, err := s.getPool()
	if err != nil {
		return err
	}
	dbTx, err := pool.BeginRead(ctx)
	if err != nil {
		return WrapError(ErrSQL, "begin read tx", err)
	}
	defer func() { _ = dbTx.Rollback() }()
	return fn(&Read{ctx: ctx, exec: dbTx})
}

// Write executes fn inside an atomic ACID write transaction.
// Document events, task wake hints, and telemetry events are published ONLY after commit succeeds.
func (s *Store) Write(ctx context.Context, fn func(tx *Tx) error) error {
	if s.readOnly {
		return NewError(ErrInvalid, "durable store is read-only")
	}
	s.mu.Lock()
	pool, err := s.getPool()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.hub.RecordRequest()

	dbTx, err := pool.BeginWrite(ctx)
	if err != nil {
		s.hub.RecordFailure()
		s.mu.Unlock()
		return WrapError(ErrCommit, "begin write tx", err)
	}

	tx := &Tx{
		Read:  &Read{ctx: ctx, exec: dbTx},
		dbTx:  dbTx,
		NowMS: s.hub.NowMS(),
	}

	var fnErr error
	runGuarded(func() {
		_ = dbTx.Rollback()
		s.hub.RecordFailure()
		s.mu.Unlock()
	}, func() {
		fnErr = fn(tx)
	})
	if fnErr != nil {
		_ = dbTx.Rollback()
		s.hub.RecordFailure()
		s.mu.Unlock()
		return fnErr
	}
	if _, err := dbTx.Commit(); err != nil {
		s.hub.RecordFailure()
		s.mu.Unlock()
		return WrapError(ErrCommit, "commit write tx", err)
	}
	s.hub.RecordCommitAndPublish(tx.events, tx.tasksChanged)
	stagedTelemetry := tx.telemetryEvents
	s.mu.Unlock()

	for _, ev := range stagedTelemetry {
		s.emitTelemetry(ev)
	}
	return nil
}

// PruneExpiredBatch removes up to limit expired rows per durable table older than beforeMS.
func (s *Store) PruneExpiredBatch(ctx context.Context, beforeMS int64, limit uint64) (PruneReport, error) {
	if s.readOnly {
		return PruneReport{}, NewError(ErrInvalid, "durable store is read-only")
	}
	if limit == 0 {
		return PruneReport{}, nil
	}
	var report PruneReport
	err := s.Write(ctx, func(tx *Tx) error {
		var err error
		report, err = pruneExpiredBatchSQL(ctx, tx.exec, beforeMS, limit)
		return err
	})
	return report, err
}

// Tx helpers

func (tx *Tx) recordTelemetry(ev TelemetryEvent) {
	tx.telemetryEvents = append(tx.telemetryEvents, ev)
}

func (tx *Tx) DBTx() *db.Tx { return tx.dbTx }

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
	rev, err := tx.putDocumentSQL(scope, id, kind, norm, tx.NowMS)
	if err != nil {
		return Document{}, err
	}
	doc := Document{
		ScopeKind: scope, ScopeID: id, DocKind: kind,
		Rev: rev, State: norm, UpdatedAtMS: tx.NowMS,
	}
	tx.events = append(tx.events, DocumentEvent{Document: doc.clone(), Durable: true})
	return doc, nil
}

// DeleteDocument removes an existing document and stages a retired DocumentEvent.
func (tx *Tx) DeleteDocument(scope, id, kind string) error {
	doc, err := tx.Document(scope, id, kind)
	if err != nil || doc == nil {
		return err
	}
	if err := tx.deleteDocumentSQL(scope, id, kind); err != nil {
		return err
	}
	retired := doc.clone()
	retired.UpdatedAtMS = tx.NowMS
	tx.events = append(tx.events, DocumentEvent{Document: retired, Retired: true, Durable: true})
	return nil
}

// Alert appends value to the conversation's `pi.inbox` document (or `global/inbox` when conversation is empty).
func (tx *Tx) Alert(conversation string, value json.RawMessage) (Document, error) {
	scope, id := "global", "inbox"
	if conversation != "" {
		scope, id = ConversationScope, conversation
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
	} else if obj, err = decodeJSONObject(existing.State); err != nil {
		return Document{}, NewError(ErrInvalid, "inbox document must be an object")
	}
	rawItems, ok := obj["items"]
	if !ok {
		return Document{}, NewError(ErrInvalid, "inbox items must be an array")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(rawItems, &items); err != nil || items == nil {
		return Document{}, NewError(ErrInvalid, "inbox items must be an array")
	}
	itemsJSON, err := json.Marshal(append(items, normVal))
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
