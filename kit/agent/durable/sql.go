package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	_ "modernc.org/sqlite"

	"vibevalley.dev/vibevalley/kit/db"
)

// SqlStorage is a SQL StorageBackend backed by kit/db.SqlPool (SQLite split WAL or PostgreSQL)
// or a raw *sql.DB, operating over the exact 6 durable tables.
type SqlStorage struct {
	mu       sync.Mutex // serializes write transactions and close
	poolMu   sync.RWMutex
	pool     *db.SqlPool
	rawDB    *sql.DB
	backend  db.Backend
	ownsPool bool
	readOnly bool
	hub      *LiveHub
}

// OpenSQLiteMemory opens an in-memory SQLite SqlStorage and applies durable migrations.
func OpenSQLiteMemory(ctx context.Context) (*SqlStorage, error) {
	return OpenSQLiteMemoryWithClock(ctx, NowMS)
}

// OpenSQLiteMemoryWithClock opens an in-memory SQLite SqlStorage with a custom clock.
func OpenSQLiteMemoryWithClock(ctx context.Context, clock func() int64) (*SqlStorage, error) {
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
	return &SqlStorage{
		pool:     pool,
		backend:  pool.Backend(),
		ownsPool: true,
		readOnly: false,
		hub:      NewLiveHub(clock),
	}, nil
}

// OpenSQLiteFile opens a file-backed WAL SQLite SqlStorage with physically split writer/reader pools
// and applies durable migrations.
func OpenSQLiteFile(ctx context.Context, path string) (*SqlStorage, error) {
	return OpenSQLiteFileWithClock(ctx, path, NowMS)
}

// OpenSQLiteFileWithClock opens a file-backed WAL SQLite SqlStorage with a custom clock.
func OpenSQLiteFileWithClock(ctx context.Context, path string, clock func() int64) (*SqlStorage, error) {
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
	return &SqlStorage{
		pool:     pool,
		backend:  pool.Backend(),
		ownsPool: true,
		readOnly: false,
		hub:      NewLiveHub(clock),
	}, nil
}

// OpenSQLiteReadOnly opens an existing file-backed SQLite database in read-only mode.
func OpenSQLiteReadOnly(ctx context.Context, path string) (*SqlStorage, error) {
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
	return &SqlStorage{
		pool:     pool,
		backend:  pool.Backend(),
		ownsPool: true,
		readOnly: true,
		hub:      NewLiveHub(NowMS),
	}, nil
}

// NewSqlStorage wraps an externally managed *db.SqlPool and applies durable migrations.
// Closing the returned SqlStorage will NOT close the caller's pool.
func NewSqlStorage(ctx context.Context, pool *db.SqlPool) (*SqlStorage, error) {
	return NewSqlStorageWithClock(ctx, pool, NowMS)
}

// NewSqlStorageWithClock wraps an externally managed *db.SqlPool with a custom clock.
func NewSqlStorageWithClock(ctx context.Context, pool *db.SqlPool, clock func() int64) (*SqlStorage, error) {
	if pool == nil {
		return nil, NewError(ErrInvalid, "sql pool is nil")
	}
	if err := MigratePool(ctx, pool); err != nil {
		return nil, err
	}
	return &SqlStorage{
		pool:     pool,
		backend:  pool.Backend(),
		ownsPool: false,
		readOnly: false,
		hub:      NewLiveHub(clock),
	}, nil
}

// NewSqlStorageFromDB wraps an externally managed *sql.DB (SQLite dialect) and applies durable migrations.
// Closing the returned SqlStorage will NOT close the caller's *sql.DB.
func NewSqlStorageFromDB(ctx context.Context, sqlDB *sql.DB) (*SqlStorage, error) {
	return NewSqlStorageFromDBWithClock(ctx, sqlDB, NowMS)
}

// NewSqlStorageFromDBWithClock wraps an externally managed *sql.DB with a custom clock.
func NewSqlStorageFromDBWithClock(ctx context.Context, sqlDB *sql.DB, clock func() int64) (*SqlStorage, error) {
	if sqlDB == nil {
		return nil, NewError(ErrInvalid, "sql.DB is nil")
	}
	if err := MigrateDB(ctx, sqlDB); err != nil {
		return nil, err
	}
	return &SqlStorage{
		rawDB:    sqlDB,
		backend:  db.BackendSQLite,
		ownsPool: false,
		readOnly: false,
		hub:      NewLiveHub(clock),
	}, nil
}

// Migrate applies all pending durable migrations on this SqlStorage.
func (s *SqlStorage) Migrate(ctx context.Context) error {
	if s.readOnly {
		return NewError(ErrInvalid, "sql storage is open read-only")
	}
	s.poolMu.RLock()
	pool := s.pool
	rawDB := s.rawDB
	s.poolMu.RUnlock()
	if s.hub.IsClosed() {
		return NewError(ErrClosed, "")
	}
	if pool != nil {
		return MigratePool(ctx, pool)
	}
	if rawDB != nil {
		return MigrateDB(ctx, rawDB)
	}
	return NewError(ErrClosed, "")
}

// Pool returns the underlying *db.SqlPool if SqlStorage was created with one, or nil.
func (s *SqlStorage) Pool() *db.SqlPool {
	s.poolMu.RLock()
	defer s.poolMu.RUnlock()
	return s.pool
}

func (s *SqlStorage) Kind() string     { return s.backend.String() }
func (s *SqlStorage) IsReadOnly() bool { return s.readOnly }
func (s *SqlStorage) NowMS() int64     { return s.hub.NowMS() }

func (s *SqlStorage) getHandles() (*db.SqlPool, *sql.DB, error) {
	if s.hub.IsClosed() {
		return nil, nil, NewError(ErrClosed, "")
	}
	s.poolMu.RLock()
	pool := s.pool
	rawDB := s.rawDB
	s.poolMu.RUnlock()
	if pool == nil && rawDB == nil {
		return nil, nil, NewError(ErrClosed, "")
	}
	return pool, rawDB, nil
}

func (s *SqlStorage) ReadTx(ctx context.Context, fn func(r StorageRead) error) error {
	pool, rawDB, err := s.getHandles()
	if err != nil {
		return err
	}
	if pool != nil {
		tx, err := pool.BeginRead(ctx)
		if err != nil {
			return WrapError(ErrSQL, "begin read tx", err)
		}
		var fnErr error
		panicked := true
		func() {
			defer func() {
				if panicked {
					_ = tx.Rollback()
				}
			}()
			fnErr = fn(&sqlTxView{exec: tx})
			panicked = false
		}()
		if fnErr != nil {
			_ = tx.Rollback()
			return fnErr
		}
		if _, err := tx.Commit(); err != nil {
			return WrapError(ErrSQL, "commit read tx", err)
		}
		return nil
	}

	rawTx, err := rawDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return WrapError(ErrSQL, "begin raw read tx", err)
	}
	var fnErr error
	panicked := true
	func() {
		defer func() {
			if panicked {
				_ = rawTx.Rollback()
			}
		}()
		fnErr = fn(&sqlTxView{exec: &rawTxExecutor{tx: rawTx, backend: s.backend}})
		panicked = false
	}()
	if fnErr != nil {
		_ = rawTx.Rollback()
		return fnErr
	}
	if err := rawTx.Commit(); err != nil {
		return WrapError(ErrSQL, "commit raw read tx", err)
	}
	return nil
}

func (s *SqlStorage) WriteTx(ctx context.Context, fn func(r StorageRead, w StorageWrite, dbTx *db.Tx, nowMS int64) (WriteOutcome, error)) error {
	if s.readOnly {
		return NewError(ErrInvalid, "sql storage is open read-only")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	pool, rawDB, err := s.getHandles()
	if err != nil {
		return err
	}
	s.hub.RecordRequest()
	now := s.NowMS()

	if pool != nil {
		tx, err := pool.BeginWrite(ctx)
		if err != nil {
			s.hub.RecordFailure()
			return WrapError(ErrSQL, "begin write tx", err)
		}
		view := &sqlTxView{exec: tx}
		var (
			outcome WriteOutcome
			fnErr   error
		)
		panicked := true
		func() {
			defer func() {
				if panicked {
					_ = tx.Rollback()
					s.hub.RecordFailure()
				}
			}()
			outcome, fnErr = fn(view, view, tx, now)
			panicked = false
		}()
		if fnErr != nil {
			_ = tx.Rollback()
			s.hub.RecordFailure()
			return fnErr
		}
		if _, err := tx.Commit(); err != nil {
			s.hub.RecordFailure()
			return WrapError(ErrCommit, err.Error(), err)
		}
		s.hub.RecordCommitAndPublish(outcome.Events, outcome.TasksChanged)
		return nil
	}

	rawTx, err := rawDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: false})
	if err != nil {
		s.hub.RecordFailure()
		return WrapError(ErrSQL, "begin raw write tx", err)
	}
	view := &sqlTxView{exec: &rawTxExecutor{tx: rawTx, backend: s.backend}}
	var (
		outcome WriteOutcome
		fnErr   error
	)
	panicked := true
	func() {
		defer func() {
			if panicked {
				_ = rawTx.Rollback()
				s.hub.RecordFailure()
			}
		}()
		outcome, fnErr = fn(view, view, nil, now)
		panicked = false
	}()
	if fnErr != nil {
		_ = rawTx.Rollback()
		s.hub.RecordFailure()
		return fnErr
	}
	if err := rawTx.Commit(); err != nil {
		s.hub.RecordFailure()
		return WrapError(ErrCommit, err.Error(), err)
	}
	s.hub.RecordCommitAndPublish(outcome.Events, outcome.TasksChanged)
	return nil
}

func (s *SqlStorage) Stats() CommitStats { return s.hub.Stats() }

func (s *SqlStorage) SubscribeDocuments() (<-chan DocumentEvent, func(), error) {
	return s.hub.SubscribeDocuments()
}

func (s *SqlStorage) SubscribeTasks() (<-chan struct{}, func(), error) {
	return s.hub.SubscribeTasks()
}

func (s *SqlStorage) PruneExpiredBatch(ctx context.Context, beforeMS int64, limit uint64) (PruneReport, error) {
	if s.readOnly {
		return PruneReport{}, NewError(ErrInvalid, "durable store is read-only")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	pool, rawDB, err := s.getHandles()
	if err != nil {
		return PruneReport{}, err
	}
	if pool != nil {
		tx, err := pool.BeginWrite(ctx)
		if err != nil {
			return PruneReport{}, WrapError(ErrSQL, "begin prune tx", err)
		}
		report, err := pruneExpiredBatchSQL(ctx, tx, beforeMS, limit)
		if err != nil {
			_ = tx.Rollback()
			return PruneReport{}, err
		}
		if _, err := tx.Commit(); err != nil {
			return PruneReport{}, WrapError(ErrCommit, "commit prune tx", err)
		}
		return report, nil
	}

	rawTx, err := rawDB.BeginTx(ctx, nil)
	if err != nil {
		return PruneReport{}, WrapError(ErrSQL, "begin raw prune tx", err)
	}
	report, err := pruneExpiredBatchSQL(ctx, &rawTxExecutor{tx: rawTx, backend: s.backend}, beforeMS, limit)
	if err != nil {
		_ = rawTx.Rollback()
		return PruneReport{}, err
	}
	if err := rawTx.Commit(); err != nil {
		return PruneReport{}, WrapError(ErrCommit, "commit raw prune tx", err)
	}
	return report, nil
}

func (s *SqlStorage) Close(_ context.Context) error {
	if s.hub.IsClosed() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hub.IsClosed() {
		return nil
	}
	s.hub.MarkClosed()
	s.poolMu.Lock()
	pool := s.pool
	s.pool = nil
	s.rawDB = nil
	s.poolMu.Unlock()
	if s.ownsPool && pool != nil {
		if err := pool.Close(); err != nil {
			return WrapError(ErrSQL, "close sql pool", err)
		}
	}
	return nil
}

// rawTxExecutor adapts *sql.Tx to db.Executor so SqlStorage works with raw *sql.DB too.
type rawTxExecutor struct {
	tx      *sql.Tx
	backend db.Backend
}

func (e *rawTxExecutor) Backend() db.Backend { return e.backend }

func (e *rawTxExecutor) ExecVal(ctx context.Context, query string, args ...db.Val) (sql.Result, error) {
	return e.tx.ExecContext(ctx, query, valsToAny(args)...)
}

func (e *rawTxExecutor) QueryVal(ctx context.Context, query string, args ...db.Val) (*sql.Rows, error) {
	return e.tx.QueryContext(ctx, query, valsToAny(args)...)
}

func (e *rawTxExecutor) QueryRowVal(ctx context.Context, query string, args ...db.Val) *sql.Row {
	return e.tx.QueryRowContext(ctx, query, valsToAny(args)...)
}

func (e *rawTxExecutor) ExecScript(ctx context.Context, script string) error {
	_, err := e.tx.ExecContext(ctx, script)
	return err
}

func valsToAny(vals []db.Val) []any {
	if len(vals) == 0 {
		return nil
	}
	out := make([]any, len(vals))
	for i, v := range vals {
		switch v.Kind {
		case db.ValText:
			out[i] = v.Text
		case db.ValInt:
			out[i] = v.Int
		case db.ValBool:
			out[i] = v.Bool
		case db.ValBytes:
			out[i] = v.Bytes
		case db.ValFloat:
			out[i] = v.Float
		default:
			out[i] = nil
		}
	}
	return out
}

// sqlTxView implements StorageRead and StorageWrite on top of a db.Executor.
type sqlTxView struct {
	exec db.Executor
}

func (v *sqlTxView) withSavepoint(ctx context.Context, fn func() error) error {
	if _, err := v.exec.ExecVal(ctx, `SAVEPOINT "durable_op"`); err != nil {
		return WrapError(ErrSQL, "savepoint", err)
	}
	if err := fn(); err != nil {
		_, _ = v.exec.ExecVal(ctx, `ROLLBACK TO SAVEPOINT "durable_op"`)
		_, _ = v.exec.ExecVal(ctx, `RELEASE SAVEPOINT "durable_op"`)
		return err
	}
	if _, err := v.exec.ExecVal(ctx, `RELEASE SAVEPOINT "durable_op"`); err != nil {
		return WrapError(ErrSQL, "release savepoint", err)
	}
	return nil
}

// Row scanners

func scanDocument(scan func(dest ...any) error) (Document, error) {
	var d Document
	var stateStr string
	if err := scan(&d.ScopeKind, &d.ScopeID, &d.DocKind, &d.Rev, &stateStr, &d.UpdatedAtMS); err != nil {
		return Document{}, err
	}
	state, err := normalizeJSON(json.RawMessage(stateStr), "null")
	if err != nil {
		return Document{}, err
	}
	d.State = state
	return d, nil
}

func scanConversation(scan func(dest ...any) error) (Conversation, error) {
	var c Conversation
	var metaStr string
	if err := scan(
		&c.ID, &c.OwnerTaskID, &c.ParentID, &c.ForkEntrySeq, &c.HeadSeq, &c.NextSeq,
		&c.ProviderAffinity, &metaStr, &c.CreatedAtMS, &c.UpdatedAtMS,
	); err != nil {
		return Conversation{}, err
	}
	meta, err := normalizeJSON(json.RawMessage(metaStr), "{}")
	if err != nil {
		return Conversation{}, err
	}
	c.Metadata = meta
	return c, nil
}

func scanEntry(scan func(dest ...any) error) (Entry, error) {
	var e Entry
	var payloadStr string
	if err := scan(&e.ConversationID, &e.Seq, &e.Kind, &payloadStr, &e.CreatedAtMS); err != nil {
		return Entry{}, err
	}
	payload, err := normalizeJSON(json.RawMessage(payloadStr), "null")
	if err != nil {
		return Entry{}, err
	}
	e.Payload = payload
	return e, nil
}

func scanSubmission(scan func(dest ...any) error) (Submission, error) {
	var s Submission
	var statusStr, payloadStr, resultStr string
	if err := scan(
		&s.ID, &s.ConversationID, &s.RequestID, &s.Kind, &statusStr,
		&payloadStr, &s.NotifyTaskID, &resultStr, &s.CreatedAtMS, &s.UpdatedAtMS,
	); err != nil {
		return Submission{}, err
	}
	st, err := ParseSubmissionStatus(statusStr)
	if err != nil {
		return Submission{}, err
	}
	payload, err := normalizeJSON(json.RawMessage(payloadStr), "null")
	if err != nil {
		return Submission{}, err
	}
	result, err := normalizeJSON(json.RawMessage(resultStr), "{}")
	if err != nil {
		return Submission{}, err
	}
	s.Status = st
	s.Payload = payload
	s.Result = result
	return s, nil
}

func scanTask(scan func(dest ...any) error) (Task, error) {
	var t Task
	var statusStr, waitModeStr string
	var restartCount, restartLimit int64
	var cpStr, waitIDsStr, memoStr, resStr string
	if err := scan(
		&t.ID, &t.ConversationID, &t.OwnerTaskID, &t.DedupKey, &t.Kind, &t.IsModelTask,
		&statusStr, &t.TerminalReason, &restartCount, &restartLimit, &t.PhaseName,
		&cpStr, &t.WakeUntilMS, &waitModeStr, &waitIDsStr, &t.WaitSignalName,
		&memoStr, &resStr, &t.ErrorText, &t.CreatedAtMS, &t.UpdatedAtMS,
	); err != nil {
		return Task{}, err
	}
	st, err := ParseTaskStatus(statusStr)
	if err != nil {
		return Task{}, err
	}
	if restartCount < 0 {
		return Task{}, NewError(ErrInvalid, "invalid restart count")
	}
	if restartLimit < 0 {
		return Task{}, NewError(ErrInvalid, "invalid restart limit")
	}
	t.Status = st
	t.RestartCount = uint32(restartCount)
	t.RestartLimit = uint32(restartLimit)
	if waitModeStr != "" {
		wm, err := ParseWaitMode(waitModeStr)
		if err != nil {
			return Task{}, err
		}
		t.WaitMode = &wm
	}
	var waitIDs []string
	if err := json.Unmarshal([]byte(waitIDsStr), &waitIDs); err != nil {
		return Task{}, WrapError(ErrJSON, "decode wait_task_ids_json", err)
	}
	if waitIDs == nil {
		waitIDs = []string{}
	}
	t.WaitTaskIDs = waitIDs
	if t.Checkpoint, err = normalizeJSON(json.RawMessage(cpStr), "{}"); err != nil {
		return Task{}, err
	}
	if t.Memo, err = normalizeJSON(json.RawMessage(memoStr), "{}"); err != nil {
		return Task{}, err
	}
	if t.Result, err = normalizeJSON(json.RawMessage(resStr), "{}"); err != nil {
		return Task{}, err
	}
	return t, nil
}

func scanSequencedSignal(scan func(dest ...any) error) (sequencedSignal, error) {
	var s Signal
	var insertSeq int64
	var payloadStr string
	if err := scan(
		&s.ID, &insertSeq, &s.TaskID, &s.SignalName, &s.SignalKey,
		&payloadStr, &s.Consumed, &s.ConsumedAtMS, &s.CreatedAtMS,
	); err != nil {
		return sequencedSignal{}, err
	}
	payload, err := normalizeJSON(json.RawMessage(payloadStr), "{}")
	if err != nil {
		return sequencedSignal{}, err
	}
	s.Payload = payload
	var seq uint64
	if insertSeq > 0 {
		seq = uint64(insertSeq)
	}
	return sequencedSignal{insertSeq: seq, signal: s}, nil
}

func execSQLQuery[T any](
	ctx context.Context,
	exec db.Executor,
	schema *entityQuerySchema,
	spec QuerySpec,
	scanRow func(func(dest ...any) error) (T, error),
	lookup func(T, string) FilterValue,
) (CursorPage[T], error) {
	prepared, err := prepareQuery(schema, spec)
	if err != nil {
		return CursorPage[T]{}, err
	}
	built, needsPost, err := buildSQLQuery(schema, prepared, exec.Backend())
	if err != nil {
		return CursorPage[T]{}, err
	}
	rows, err := exec.QueryVal(ctx, built.sql, built.params...)
	if err != nil {
		return CursorPage[T]{}, WrapError(ErrSQL, "query "+schema.table, err)
	}
	defer rows.Close()

	var items []T
	for rows.Next() {
		item, err := scanRow(rows.Scan)
		if err != nil {
			return CursorPage[T]{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return CursorPage[T]{}, WrapError(ErrSQL, "iterate "+schema.table, err)
	}
	return paginateRows(items, prepared, lookup, needsPost), nil
}

// StorageRead methods

func (v *sqlTxView) Document(ctx context.Context, scope, id, kind string) (*Document, error) {
	q := db.From(DocumentTableDef).
		WhereEq("scope_kind", db.TextVal(scope)).
		WhereEq("scope_id", db.TextVal(id)).
		WhereEq("doc_kind", db.TextVal(kind)).
		Limit(1)
	sqlStr, params, err := q.BuildSelect(v.exec.Backend(), nil)
	if err != nil {
		return nil, WrapError(ErrInvalid, "build document query", err)
	}
	doc, err := scanDocument(v.exec.QueryRowVal(ctx, sqlStr, params...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	return &doc, nil
}

func (v *sqlTxView) DocumentsByKind(ctx context.Context, scope, kind string) ([]Document, error) {
	page, err := v.QueryDocuments(ctx, specDocumentsByKind(scope, kind))
	return page.Items, err
}

func (v *sqlTxView) DocumentsByScope(ctx context.Context, scope, id string) ([]Document, error) {
	page, err := v.QueryDocuments(ctx, specDocumentsByScope(scope, id))
	return page.Items, err
}

func (v *sqlTxView) Conversation(ctx context.Context, id string) (*Conversation, error) {
	q := db.From(ConversationTableDef).WhereEq("id", db.TextVal(id)).Limit(1)
	sqlStr, params, err := q.BuildSelect(v.exec.Backend(), nil)
	if err != nil {
		return nil, WrapError(ErrInvalid, "build conversation query", err)
	}
	conv, err := scanConversation(v.exec.QueryRowVal(ctx, sqlStr, params...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	return &conv, nil
}

func (v *sqlTxView) Conversations(ctx context.Context) ([]Conversation, error) {
	page, err := v.QueryConversations(ctx, specConversations())
	return page.Items, err
}

func (v *sqlTxView) ConversationsByOwnerTask(ctx context.Context, ownerTaskID string) ([]Conversation, error) {
	page, err := v.QueryConversations(ctx, specConversationsByOwnerTask(ownerTaskID))
	return page.Items, err
}

func (v *sqlTxView) EntriesFrom(ctx context.Context, conv string, fromSeq int64) ([]Entry, error) {
	page, err := v.QueryEntries(ctx, specEntriesFrom(conv, fromSeq))
	return page.Items, err
}

func (v *sqlTxView) EntriesWithin(ctx context.Context, conv string, firstSeq, lastSeq int64) ([]Entry, error) {
	if lastSeq < firstSeq {
		return []Entry{}, nil
	}
	page, err := v.QueryEntries(ctx, specEntriesWithin(conv, firstSeq, lastSeq))
	return page.Items, err
}

func (v *sqlTxView) Submission(ctx context.Context, id string) (*Submission, error) {
	q := db.From(SubmissionTableDef).WhereEq("id", db.TextVal(id)).Limit(1)
	sqlStr, params, err := q.BuildSelect(v.exec.Backend(), nil)
	if err != nil {
		return nil, WrapError(ErrInvalid, "build submission query", err)
	}
	sub, err := scanSubmission(v.exec.QueryRowVal(ctx, sqlStr, params...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	return &sub, nil
}

func (v *sqlTxView) SubmissionByRequest(ctx context.Context, conv, requestID string) (*Submission, error) {
	q := db.From(SubmissionTableDef).
		WhereEq("conversation_id", db.TextVal(conv)).
		WhereEq("request_id", db.TextVal(requestID)).
		Limit(1)
	sqlStr, params, err := q.BuildSelect(v.exec.Backend(), nil)
	if err != nil {
		return nil, WrapError(ErrInvalid, "build submission_by_request query", err)
	}
	sub, err := scanSubmission(v.exec.QueryRowVal(ctx, sqlStr, params...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	return &sub, nil
}

func (v *sqlTxView) Submissions(ctx context.Context, conv string) ([]Submission, error) {
	page, err := v.QuerySubmissions(ctx, specSubmissions(conv))
	return page.Items, err
}

func (v *sqlTxView) Task(ctx context.Context, id string) (*Task, error) {
	q := db.From(TaskTableDef).WhereEq("id", db.TextVal(id)).Limit(1)
	sqlStr, params, err := q.BuildSelect(v.exec.Backend(), nil)
	if err != nil {
		return nil, WrapError(ErrInvalid, "build task query", err)
	}
	t, err := scanTask(v.exec.QueryRowVal(ctx, sqlStr, params...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	return &t, nil
}

func (v *sqlTxView) TaskByDedup(ctx context.Context, owner, key string) (*Task, error) {
	if key == "" {
		return nil, nil
	}
	q := db.From(TaskTableDef).
		WhereEq("owner_task_id", db.TextVal(owner)).
		WhereEq("dedup_key", db.TextVal(key)).
		WhereNe("dedup_key", db.TextVal("")).
		Limit(1)
	sqlStr, params, err := q.BuildSelect(v.exec.Backend(), nil)
	if err != nil {
		return nil, WrapError(ErrInvalid, "build task_by_dedup query", err)
	}
	t, err := scanTask(v.exec.QueryRowVal(ctx, sqlStr, params...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	return &t, nil
}

func (v *sqlTxView) TasksByConversation(ctx context.Context, conv string) ([]Task, error) {
	page, err := v.QueryTasks(ctx, specTasksByConversation(conv))
	return page.Items, err
}

func (v *sqlTxView) Children(ctx context.Context, owner string) ([]Task, error) {
	page, err := v.QueryTasks(ctx, specChildren(owner))
	return page.Items, err
}

func (v *sqlTxView) TasksByStatus(ctx context.Context, status TaskStatus) ([]Task, error) {
	page, err := v.QueryTasks(ctx, specTasksByStatus(status))
	return page.Items, err
}

func (v *sqlTxView) ActiveTasks(ctx context.Context) ([]Task, error) {
	page, err := v.QueryTasks(ctx, specActiveTasks())
	return page.Items, err
}

func (v *sqlTxView) Signals(ctx context.Context, taskID string, includeConsumed bool) ([]Signal, error) {
	page, err := v.QuerySignals(ctx, specSignals(taskID, includeConsumed))
	return page.Items, err
}

func (v *sqlTxView) SignalByKey(ctx context.Context, taskID, name, key string) (*Signal, error) {
	if key == "" {
		return nil, nil
	}
	q := db.From(SignalTableDef).
		WhereEq("task_id", db.TextVal(taskID)).
		WhereEq("signal_name", db.TextVal(name)).
		WhereEq("signal_key", db.TextVal(key)).
		Limit(1)
	sqlStr, params, err := q.BuildSelect(v.exec.Backend(), nil)
	if err != nil {
		return nil, WrapError(ErrInvalid, "build signal_by_key query", err)
	}
	ss, err := scanSequencedSignal(v.exec.QueryRowVal(ctx, sqlStr, params...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	return &ss.signal, nil
}

func (v *sqlTxView) QueryDocuments(ctx context.Context, spec QuerySpec) (CursorPage[Document], error) {
	return execSQLQuery(ctx, v.exec, &documentSchema, spec, scanDocument, documentField)
}

func (v *sqlTxView) QueryConversations(ctx context.Context, spec QuerySpec) (CursorPage[Conversation], error) {
	return execSQLQuery(ctx, v.exec, &conversationSchema, spec, scanConversation, conversationField)
}

func (v *sqlTxView) QueryEntries(ctx context.Context, spec QuerySpec) (CursorPage[Entry], error) {
	return execSQLQuery(ctx, v.exec, &entrySchema, spec, scanEntry, entryField)
}

func (v *sqlTxView) QuerySubmissions(ctx context.Context, spec QuerySpec) (CursorPage[Submission], error) {
	return execSQLQuery(ctx, v.exec, &submissionSchema, spec, scanSubmission, submissionField)
}

func (v *sqlTxView) QueryTasks(ctx context.Context, spec QuerySpec) (CursorPage[Task], error) {
	return execSQLQuery(ctx, v.exec, &taskSchema, spec, scanTask, taskField)
}

func (v *sqlTxView) QuerySignals(ctx context.Context, spec QuerySpec) (CursorPage[Signal], error) {
	page, err := execSQLQuery(ctx, v.exec, &signalSchema, spec, scanSequencedSignal, signalField)
	if err != nil {
		return CursorPage[Signal]{}, err
	}
	return mapCursorPage(page, func(ss sequencedSignal) Signal { return ss.signal }), nil
}

// StorageWrite methods (each guarded by savepoint so caught constraint errors don't abort outer tx)

func (v *sqlTxView) PutDocument(ctx context.Context, scope, id, kind string, state json.RawMessage, nowMS int64) (int64, error) {
	norm, err := normalizeJSON(state, "null")
	if err != nil {
		return 0, err
	}
	var rev int64
	err = v.withSavepoint(ctx, func() error {
		setter := db.NewSetter().
			Set("scope_kind", db.TextVal(scope)).
			Set("scope_id", db.TextVal(id)).
			Set("doc_kind", db.TextVal(kind)).
			Set("rev", db.IntVal(1)).
			Set("state_json", db.TextVal(string(norm))).
			Set("updated_at_ms", db.IntVal(nowMS))
		upsert := db.NewUpsertSpec().
			Increment("rev", 1).
			UpdateCols("state_json", "updated_at_ms")
		sqlStr, params, err := db.BuildUpsert(v.exec.Backend(), DocumentTableDef, []string{"scope_kind", "scope_id", "doc_kind"}, setter, upsert, true)
		if err != nil {
			return WrapError(ErrInvalid, "build put_document", err)
		}
		doc, err := scanDocument(v.exec.QueryRowVal(ctx, sqlStr, params...).Scan)
		if err != nil {
			return wrapSQLErr(err)
		}
		rev = doc.Rev
		return nil
	})
	return rev, err
}

func (v *sqlTxView) DeleteDocument(ctx context.Context, scope, id, kind string) error {
	return v.withSavepoint(ctx, func() error {
		_, err := db.From(DocumentTableDef).
			WhereEq("scope_kind", db.TextVal(scope)).
			WhereEq("scope_id", db.TextVal(id)).
			WhereEq("doc_kind", db.TextVal(kind)).
			Delete(ctx, v.exec)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) InsertConversation(ctx context.Context, conv Conversation) error {
	meta, err := normalizeJSON(conv.Metadata, "{}")
	if err != nil {
		return err
	}
	return v.withSavepoint(ctx, func() error {
		setter := db.NewSetter().
			Set("id", db.TextVal(conv.ID)).
			Set("owner_task_id", db.TextVal(conv.OwnerTaskID)).
			Set("parent_id", db.TextVal(conv.ParentID)).
			Set("fork_entry_seq", db.IntVal(conv.ForkEntrySeq)).
			Set("head_seq", db.IntVal(conv.HeadSeq)).
			Set("next_seq", db.IntVal(conv.NextSeq)).
			Set("provider_affinity", db.TextVal(conv.ProviderAffinity)).
			Set("metadata_json", db.TextVal(string(meta))).
			Set("created_at_ms", db.IntVal(conv.CreatedAtMS)).
			Set("updated_at_ms", db.IntVal(conv.UpdatedAtMS))
		_, err := db.ExecInsert(ctx, v.exec, ConversationTableDef, setter)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) AdvanceSequence(ctx context.Context, conv string, nowMS int64) (int64, bool, error) {
	var nextSeq int64
	var found bool
	err := v.withSavepoint(ctx, func() error {
		q := db.From(ConversationTableDef).WhereEq("id", db.TextVal(conv))
		setter := db.NewSetter().Increment("next_seq", 1).Set("updated_at_ms", db.IntVal(nowMS))
		sqlStr, params, err := db.BuildUpdate(v.exec.Backend(), q, setter, true)
		if err != nil {
			return WrapError(ErrInvalid, "build advance_sequence", err)
		}
		row, err := scanConversation(v.exec.QueryRowVal(ctx, sqlStr, params...).Scan)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return wrapSQLErr(err)
		}
		nextSeq = row.NextSeq
		found = true
		return nil
	})
	return nextSeq, found, err
}

func (v *sqlTxView) InsertEntry(ctx context.Context, entry Entry) error {
	payload, err := normalizeJSON(entry.Payload, "null")
	if err != nil {
		return err
	}
	return v.withSavepoint(ctx, func() error {
		setter := db.NewSetter().
			Set("conversation_id", db.TextVal(entry.ConversationID)).
			Set("seq", db.IntVal(entry.Seq)).
			Set("kind", db.TextVal(entry.Kind)).
			Set("payload_json", db.TextVal(string(payload))).
			Set("created_at_ms", db.IntVal(entry.CreatedAtMS))
		_, err := db.ExecInsert(ctx, v.exec, EntryTableDef, setter)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) SetHead(ctx context.Context, conv string, headSeq int64) error {
	return v.withSavepoint(ctx, func() error {
		q := db.From(ConversationTableDef).WhereEq("id", db.TextVal(conv))
		_, err := db.ExecUpdate(ctx, v.exec, q, db.NewSetter().Set("head_seq", db.IntVal(headSeq)))
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) ResetHead(ctx context.Context, conv string) error {
	return v.withSavepoint(ctx, func() error {
		q := db.From(ConversationTableDef).WhereEq("id", db.TextVal(conv))
		_, err := db.ExecUpdate(ctx, v.exec, q, db.NewSetter().SetCol("head_seq", "next_seq"))
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) InsertSubmission(ctx context.Context, sub Submission) error {
	payload, err := normalizeJSON(sub.Payload, "null")
	if err != nil {
		return err
	}
	result, err := normalizeJSON(sub.Result, "{}")
	if err != nil {
		return err
	}
	return v.withSavepoint(ctx, func() error {
		setter := db.NewSetter().
			Set("id", db.TextVal(sub.ID)).
			Set("conversation_id", db.TextVal(sub.ConversationID)).
			Set("request_id", db.TextVal(sub.RequestID)).
			Set("kind", db.TextVal(sub.Kind)).
			Set("status", db.TextVal(string(SubmissionQueued))).
			Set("payload_json", db.TextVal(string(payload))).
			Set("notify_task_id", db.TextVal(sub.NotifyTaskID)).
			Set("result_json", db.TextVal(string(result))).
			Set("created_at_ms", db.IntVal(sub.CreatedAtMS)).
			Set("updated_at_ms", db.IntVal(sub.CreatedAtMS))
		_, err := db.ExecInsert(ctx, v.exec, SubmissionTableDef, setter)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) SetSubmissionStatus(ctx context.Context, id string, status SubmissionStatus, nowMS int64) error {
	return v.withSavepoint(ctx, func() error {
		q := db.From(SubmissionTableDef).WhereEq("id", db.TextVal(id))
		setter := db.NewSetter().Set("status", db.TextVal(string(status))).Set("updated_at_ms", db.IntVal(nowMS))
		_, err := db.ExecUpdate(ctx, v.exec, q, setter)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) SettleSubmission(ctx context.Context, id string, status SubmissionStatus, result json.RawMessage, nowMS int64) error {
	norm, err := normalizeJSON(result, "{}")
	if err != nil {
		return err
	}
	return v.withSavepoint(ctx, func() error {
		q := db.From(SubmissionTableDef).WhereEq("id", db.TextVal(id))
		setter := db.NewSetter().
			Set("status", db.TextVal(string(status))).
			Set("result_json", db.TextVal(string(norm))).
			Set("updated_at_ms", db.IntVal(nowMS))
		_, err := db.ExecUpdate(ctx, v.exec, q, setter)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) InsertTask(ctx context.Context, t Task) error {
	cp, err := normalizeJSON(t.Checkpoint, "{}")
	if err != nil {
		return err
	}
	memo, err := normalizeJSON(t.Memo, "{}")
	if err != nil {
		return err
	}
	res, err := normalizeJSON(t.Result, "{}")
	if err != nil {
		return err
	}
	waitIDs := t.WaitTaskIDs
	if waitIDs == nil {
		waitIDs = []string{}
	}
	waitIDsJSON, err := json.Marshal(waitIDs)
	if err != nil {
		return WrapError(ErrJSON, "encode wait_task_ids_json", err)
	}
	waitMode := ""
	if t.WaitMode != nil {
		waitMode = string(*t.WaitMode)
	}
	return v.withSavepoint(ctx, func() error {
		setter := db.NewSetter().
			Set("id", db.TextVal(t.ID)).
			Set("conversation_id", db.TextVal(t.ConversationID)).
			Set("owner_task_id", db.TextVal(t.OwnerTaskID)).
			Set("dedup_key", db.TextVal(t.DedupKey)).
			Set("kind", db.TextVal(t.Kind)).
			Set("is_model_task", db.BoolVal(t.IsModelTask)).
			Set("status", db.TextVal(string(t.Status))).
			Set("terminal_reason", db.TextVal(t.TerminalReason)).
			Set("restart_count", db.IntVal(int64(t.RestartCount))).
			Set("restart_limit", db.IntVal(int64(t.RestartLimit))).
			Set("phase_name", db.TextVal(t.PhaseName)).
			Set("checkpoint_json", db.TextVal(string(cp))).
			Set("wake_until_ms", db.IntVal(t.WakeUntilMS)).
			Set("wait_mode", db.TextVal(waitMode)).
			Set("wait_task_ids_json", db.TextVal(string(waitIDsJSON))).
			Set("wait_signal_name", db.TextVal(t.WaitSignalName)).
			Set("memo_json", db.TextVal(string(memo))).
			Set("result_json", db.TextVal(string(res))).
			Set("error_text", db.TextVal(t.ErrorText)).
			Set("created_at_ms", db.IntVal(t.CreatedAtMS)).
			Set("updated_at_ms", db.IntVal(t.UpdatedAtMS))
		_, err := db.ExecInsert(ctx, v.exec, TaskTableDef, setter)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) UpdateTask(ctx context.Context, t Task, nowMS int64) (bool, error) {
	cp, err := normalizeJSON(t.Checkpoint, "{}")
	if err != nil {
		return false, err
	}
	memo, err := normalizeJSON(t.Memo, "{}")
	if err != nil {
		return false, err
	}
	res, err := normalizeJSON(t.Result, "{}")
	if err != nil {
		return false, err
	}
	waitIDs := t.WaitTaskIDs
	if waitIDs == nil {
		waitIDs = []string{}
	}
	waitIDsJSON, err := json.Marshal(waitIDs)
	if err != nil {
		return false, WrapError(ErrJSON, "encode wait_task_ids_json", err)
	}
	waitMode := ""
	if t.WaitMode != nil {
		waitMode = string(*t.WaitMode)
	}
	var affected int64
	err = v.withSavepoint(ctx, func() error {
		q := db.From(TaskTableDef).WhereEq("id", db.TextVal(t.ID))
		setter := db.NewSetter().
			Set("status", db.TextVal(string(t.Status))).
			Set("terminal_reason", db.TextVal(t.TerminalReason)).
			Set("restart_count", db.IntVal(int64(t.RestartCount))).
			Set("restart_limit", db.IntVal(int64(t.RestartLimit))).
			Set("phase_name", db.TextVal(t.PhaseName)).
			Set("checkpoint_json", db.TextVal(string(cp))).
			Set("wake_until_ms", db.IntVal(t.WakeUntilMS)).
			Set("wait_mode", db.TextVal(waitMode)).
			Set("wait_task_ids_json", db.TextVal(string(waitIDsJSON))).
			Set("wait_signal_name", db.TextVal(t.WaitSignalName)).
			Set("memo_json", db.TextVal(string(memo))).
			Set("result_json", db.TextVal(string(res))).
			Set("error_text", db.TextVal(t.ErrorText)).
			Set("updated_at_ms", db.IntVal(nowMS))
		var err error
		affected, err = db.ExecUpdate(ctx, v.exec, q, setter)
		return wrapSQLErr(err)
	})
	return affected > 0, err
}

const pgDurableSignalSeqLockKey = 7382910451

func (v *sqlTxView) InsertSignal(ctx context.Context, signal Signal) (Signal, error) {
	payload, err := normalizeJSON(signal.Payload, "{}")
	if err != nil {
		return Signal{}, err
	}
	var saved Signal
	err = v.withSavepoint(ctx, func() error {
		if v.exec.Backend() == db.BackendPostgres {
			// Serialize insert_seq allocation across concurrent PG READ COMMITTED transactions
			// so MAX(insert_seq)+1 never races on durable_signal_order unique index.
			lockQ := db.NewRawQuery(v.exec.Backend()).
				SQL(`SELECT pg_advisory_xact_lock(`).
				Bind(db.IntVal(pgDurableSignalSeqLockKey)).
				SQL(`)`)
			if _, err := lockQ.Exec(ctx, v.exec); err != nil {
				return wrapSQLErr(err)
			}
		}
		rq := db.NewRawQuery(v.exec.Backend()).
			SQL(`INSERT INTO "durable_signal" ("id", "task_id", "signal_name", "signal_key", "payload_json", "insert_seq", "consumed", "consumed_at_ms", "created_at_ms") VALUES (`).
			Bind(db.TextVal(signal.ID)).
			SQL(", ").
			Bind(db.TextVal(signal.TaskID)).
			SQL(", ").
			Bind(db.TextVal(signal.SignalName)).
			SQL(", ").
			Bind(db.TextVal(signal.SignalKey)).
			SQL(", ").
			Bind(db.TextVal(string(payload))).
			SQL(`, (SELECT COALESCE(MAX("insert_seq"), 0) + 1 FROM "durable_signal"), `).
			Bind(db.BoolVal(false)).
			SQL(", ").
			Bind(db.IntVal(0)).
			SQL(", ").
			Bind(db.IntVal(signal.CreatedAtMS)).
			SQL(`) RETURNING "id", "insert_seq", "task_id", "signal_name", "signal_key", "payload_json", "consumed", "consumed_at_ms", "created_at_ms"`)
		ss, err := scanSequencedSignal(rq.QueryRow(ctx, v.exec).Scan)
		if err != nil {
			return wrapSQLErr(err)
		}
		saved = ss.signal
		return nil
	})
	return saved, err
}

func (v *sqlTxView) ConsumeFirstSignal(ctx context.Context, taskID, name string, nowMS int64) (*Signal, error) {
	var consumed *Signal
	err := v.withSavepoint(ctx, func() error {
		rq := db.NewRawQuery(v.exec.Backend()).
			SQL(`UPDATE "durable_signal" SET "consumed" = `).
			Bind(db.BoolVal(true)).
			SQL(`, "consumed_at_ms" = `).
			Bind(db.IntVal(nowMS)).
			SQL(` WHERE "id" IN (SELECT "id" FROM "durable_signal" WHERE "task_id" = `).
			Bind(db.TextVal(taskID)).
			SQL(` AND "signal_name" = `).
			Bind(db.TextVal(name)).
			SQL(` AND "consumed" = `).
			Bind(db.BoolVal(false)).
			SQL(` ORDER BY "insert_seq" ASC LIMIT 1) RETURNING "id", "insert_seq", "task_id", "signal_name", "signal_key", "payload_json", "consumed", "consumed_at_ms", "created_at_ms"`)
		ss, err := scanSequencedSignal(rq.QueryRow(ctx, v.exec).Scan)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return wrapSQLErr(err)
		}
		sig := ss.signal
		consumed = &sig
		return nil
	})
	return consumed, err
}

const maxPruneInParams = 500

func pluckStrings(ctx context.Context, exec db.Executor, q *db.Query, col string) ([]string, error) {
	rows, err := q.QueryRows(ctx, exec, col)
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, wrapSQLErr(err)
		}
		out = append(out, s)
	}
	return out, wrapSQLErr(rows.Err())
}

func pluckInt64s(ctx context.Context, exec db.Executor, q *db.Query, col string) ([]int64, error) {
	rows, err := q.QueryRows(ctx, exec, col)
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			return nil, wrapSQLErr(err)
		}
		out = append(out, n)
	}
	return out, wrapSQLErr(rows.Err())
}

func pruneExpiredBatchSQL(ctx context.Context, exec db.Executor, beforeMS int64, limit uint64) (PruneReport, error) {
	if limit == 0 {
		return PruneReport{}, nil
	}
	lim := int(limit)
	if uint64(lim) != limit || lim < 0 {
		lim = int(^uint(0) >> 1)
	}
	var report PruneReport

	// 1. Consumed signals older than beforeMS.
	expiredSignals, err := pluckStrings(ctx, exec, db.From(SignalTableDef).
		WhereEq("consumed", db.BoolVal(true)).
		WhereAny(func(q *db.Query) {
			q.WhereAll(func(a *db.Query) {
				a.WhereGt("consumed_at_ms", db.IntVal(0)).WhereLt("consumed_at_ms", db.IntVal(beforeMS))
			}).WhereAll(func(a *db.Query) {
				a.WhereEq("consumed_at_ms", db.IntVal(0)).WhereLt("created_at_ms", db.IntVal(beforeMS))
			})
		}).
		OrderAsc("insert_seq").
		Limit(lim), "id")
	if err != nil {
		return PruneReport{}, err
	}
	for start := 0; start < len(expiredSignals); start += maxPruneInParams {
		end := min(start+maxPruneInParams, len(expiredSignals))
		deleted, err := db.From(SignalTableDef).WhereInStrings("id", expiredSignals[start:end]).Delete(ctx, exec)
		if err != nil {
			return PruneReport{}, wrapSQLErr(err)
		}
		report.Signals += uint64(deleted)
	}

	// 2. Settled submissions older than beforeMS.
	expiredSubs, err := pluckStrings(ctx, exec, db.From(SubmissionTableDef).
		WhereInStrings("status", []string{string(SubmissionDone), string(SubmissionUnanswered)}).
		WhereLt("updated_at_ms", db.IntVal(beforeMS)).
		OrderAsc("updated_at_ms").
		Limit(lim), "id")
	if err != nil {
		return PruneReport{}, err
	}
	for start := 0; start < len(expiredSubs); start += maxPruneInParams {
		end := min(start+maxPruneInParams, len(expiredSubs))
		deleted, err := db.From(SubmissionTableDef).WhereInStrings("id", expiredSubs[start:end]).Delete(ctx, exec)
		if err != nil {
			return PruneReport{}, wrapSQLErr(err)
		}
		report.Submissions += uint64(deleted)
	}

	// 3. Terminal tasks older than beforeMS not owning any still-active task.
	activeOwnerList, err := pluckStrings(ctx, exec, db.From(TaskTableDef).
		WhereNe("status", db.TextVal(string(TaskTerminal))).
		WhereNe("owner_task_id", db.TextVal("")), "owner_task_id")
	if err != nil {
		return PruneReport{}, err
	}
	activeOwners := make(map[string]struct{}, len(activeOwnerList))
	for _, owner := range activeOwnerList {
		activeOwners[owner] = struct{}{}
	}
	candLimit := max(lim+len(activeOwners), lim)
	candidateTasks, err := pluckStrings(ctx, exec, db.From(TaskTableDef).
		WhereEq("status", db.TextVal(string(TaskTerminal))).
		WhereLt("updated_at_ms", db.IntVal(beforeMS)).
		OrderAsc("updated_at_ms").
		Limit(candLimit), "id")
	if err != nil {
		return PruneReport{}, err
	}
	var prunableTasks []string
	for _, id := range candidateTasks {
		if _, protected := activeOwners[id]; !protected {
			prunableTasks = append(prunableTasks, id)
			if len(prunableTasks) >= lim {
				break
			}
		}
	}
	for start := 0; start < len(prunableTasks); start += maxPruneInParams {
		end := min(start+maxPruneInParams, len(prunableTasks))
		deleted, err := db.From(TaskTableDef).WhereInStrings("id", prunableTasks[start:end]).Delete(ctx, exec)
		if err != nil {
			return PruneReport{}, wrapSQLErr(err)
		}
		report.Tasks += uint64(deleted)
	}

	// 4. Compacted entries (seq < head_seq) older than beforeMS not referenced by any child fork.
	convRows, err := db.From(ConversationTableDef).QueryRows(ctx, exec)
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	var convs []Conversation
	for convRows.Next() {
		c, err := scanConversation(convRows.Scan)
		if err != nil {
			_ = convRows.Close()
			return PruneReport{}, err
		}
		convs = append(convs, c)
	}
	if err := convRows.Err(); err != nil {
		_ = convRows.Close()
		return PruneReport{}, wrapSQLErr(err)
	}
	_ = convRows.Close()

	minChildFork := make(map[string]int64)
	parentHasChildren := make(map[string]struct{})
	for _, conv := range convs {
		if conv.ParentID != "" {
			parentHasChildren[conv.ParentID] = struct{}{}
			if prev, ok := minChildFork[conv.ParentID]; !ok || conv.ForkEntrySeq < prev {
				minChildFork[conv.ParentID] = conv.ForkEntrySeq
			}
		}
	}
	entriesRemaining := lim
	for _, conv := range convs {
		if entriesRemaining == 0 {
			break
		}
		safeBefore := conv.HeadSeq
		if forkSeq, ok := minChildFork[conv.ID]; ok && forkSeq < safeBefore {
			safeBefore = forkSeq
		}
		if safeBefore <= 1 {
			continue
		}
		seqs, err := pluckInt64s(ctx, exec, db.From(EntryTableDef).
			WhereEq("conversation_id", db.TextVal(conv.ID)).
			WhereLt("seq", db.IntVal(safeBefore)).
			WhereLt("created_at_ms", db.IntVal(beforeMS)).
			OrderAsc("seq").
			Limit(entriesRemaining), "seq")
		if err != nil {
			return PruneReport{}, err
		}
		if len(seqs) == 0 {
			continue
		}
		entriesRemaining -= len(seqs)
		for start := 0; start < len(seqs); start += maxPruneInParams {
			end := min(start+maxPruneInParams, len(seqs))
			deleted, err := db.From(EntryTableDef).
				WhereEq("conversation_id", db.TextVal(conv.ID)).
				WhereInInts("seq", seqs[start:end]).
				Delete(ctx, exec)
			if err != nil {
				return PruneReport{}, wrapSQLErr(err)
			}
			report.Entries += uint64(deleted)
		}
	}

	// 5. Stale, unreferenced conversations.
	var staleCandidates []string
	for _, c := range convs {
		if c.UpdatedAtMS < beforeMS {
			if _, hasChildren := parentHasChildren[c.ID]; !hasChildren {
				staleCandidates = append(staleCandidates, c.ID)
			}
		}
	}
	if len(staleCandidates) > 0 {
		taskConvList, err := pluckStrings(ctx, exec, db.From(TaskTableDef).Distinct(), "conversation_id")
		if err != nil {
			return PruneReport{}, err
		}
		taskConvs := toStringSet(taskConvList)

		subConvList, err := pluckStrings(ctx, exec, db.From(SubmissionTableDef).Distinct(), "conversation_id")
		if err != nil {
			return PruneReport{}, err
		}
		subConvs := toStringSet(subConvList)

		activeDocList, err := pluckStrings(ctx, exec, db.From(DocumentTableDef).
			WhereEq("scope_kind", db.TextVal(ConversationScope)).
			WhereGte("updated_at_ms", db.IntVal(beforeMS)).
			Distinct(), "scope_id")
		if err != nil {
			return PruneReport{}, err
		}
		activeDocConvs := toStringSet(activeDocList)

		var prunableConvs []string
		for _, id := range staleCandidates {
			if _, ok := taskConvs[id]; ok {
				continue
			}
			if _, ok := subConvs[id]; ok {
				continue
			}
			if _, ok := activeDocConvs[id]; ok {
				continue
			}
			prunableConvs = append(prunableConvs, id)
			if len(prunableConvs) >= lim {
				break
			}
		}
		for start := 0; start < len(prunableConvs); start += maxPruneInParams {
			end := min(start+maxPruneInParams, len(prunableConvs))
			chunk := prunableConvs[start:end]
			delDocs, err := db.From(DocumentTableDef).
				WhereEq("scope_kind", db.TextVal(ConversationScope)).
				WhereInStrings("scope_id", chunk).
				Delete(ctx, exec)
			if err != nil {
				return PruneReport{}, wrapSQLErr(err)
			}
			report.Documents += uint64(delDocs)

			delEntries, err := db.From(EntryTableDef).WhereInStrings("conversation_id", chunk).Delete(ctx, exec)
			if err != nil {
				return PruneReport{}, wrapSQLErr(err)
			}
			report.Entries += uint64(delEntries)

			delConvs, err := db.From(ConversationTableDef).WhereInStrings("id", chunk).Delete(ctx, exec)
			if err != nil {
				return PruneReport{}, wrapSQLErr(err)
			}
			report.Conversations += uint64(delConvs)
		}
	}

	return report, nil
}

func toStringSet(xs []string) map[string]struct{} {
	m := make(map[string]struct{}, len(xs))
	for _, s := range xs {
		m[s] = struct{}{}
	}
	return m
}

func wrapSQLErr(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*Error](err); ok {
		return err
	}
	return WrapError(ErrSQL, err.Error(), err)
}
