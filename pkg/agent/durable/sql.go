package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	_ "modernc.org/sqlite"

	"vibevalley.dev/vibevalley/pkg/db"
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
	return &SqlStorage{pool: pool, backend: pool.Backend(), ownsPool: true, hub: NewLiveHub(clock)}, nil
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
	return &SqlStorage{pool: pool, backend: pool.Backend(), ownsPool: true, hub: NewLiveHub(clock)}, nil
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
	return &SqlStorage{pool: pool, backend: pool.Backend(), ownsPool: true, readOnly: true, hub: NewLiveHub(NowMS)}, nil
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
	return &SqlStorage{pool: pool, backend: pool.Backend(), hub: NewLiveHub(clock)}, nil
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
	return &SqlStorage{rawDB: sqlDB, backend: db.BackendSQLite, hub: NewLiveHub(clock)}, nil
}

// Migrate applies all pending durable migrations on this SqlStorage.
func (s *SqlStorage) Migrate(ctx context.Context) error {
	if s.readOnly {
		return NewError(ErrInvalid, "sql storage is open read-only")
	}
	s.poolMu.RLock()
	pool, rawDB := s.pool, s.rawDB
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
	pool, rawDB := s.pool, s.rawDB
	s.poolMu.RUnlock()
	if pool == nil && rawDB == nil {
		return nil, nil, NewError(ErrClosed, "")
	}
	return pool, rawDB, nil
}

func runGuarded(onPanic func(), fn func()) {
	panicked := true
	defer func() {
		if panicked {
			onPanic()
		}
	}()
	fn()
	panicked = false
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
		runGuarded(func() { _ = tx.Rollback() }, func() { fnErr = fn(&sqlTxView{exec: tx}) })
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
	runGuarded(func() { _ = rawTx.Rollback() }, func() { fnErr = fn(&sqlTxView{exec: &rawTxExecutor{tx: rawTx, backend: s.backend}}) })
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

	var (
		exec     db.Executor
		dbTx     *db.Tx
		rollback func() error
		commit   func() error
	)
	if pool != nil {
		tx, err := pool.BeginWrite(ctx)
		if err != nil {
			s.hub.RecordFailure()
			return WrapError(ErrSQL, "begin write tx", err)
		}
		exec, dbTx = tx, tx
		rollback = tx.Rollback
		commit = func() error { _, err := tx.Commit(); return err }
	} else {
		rawTx, err := rawDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: false})
		if err != nil {
			s.hub.RecordFailure()
			return WrapError(ErrSQL, "begin raw write tx", err)
		}
		exec = &rawTxExecutor{tx: rawTx, backend: s.backend}
		rollback = rawTx.Rollback
		commit = rawTx.Commit
	}

	view := &sqlTxView{exec: exec}
	var outcome WriteOutcome
	var fnErr error
	runGuarded(func() { _ = rollback(); s.hub.RecordFailure() }, func() { outcome, fnErr = fn(view, view, dbTx, now) })
	if fnErr != nil {
		_ = rollback()
		s.hub.RecordFailure()
		return fnErr
	}
	if err := commit(); err != nil {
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
func (e *rawTxExecutor) ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error) {
	return e.tx.ExecContext(ctx, q, a...)
}
func (e *rawTxExecutor) PrepareContext(ctx context.Context, q string) (*sql.Stmt, error) {
	return e.tx.PrepareContext(ctx, q)
}
func (e *rawTxExecutor) QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	return e.tx.QueryContext(ctx, q, a...)
}
func (e *rawTxExecutor) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	return e.tx.QueryRowContext(ctx, q, a...)
}
func (e *rawTxExecutor) ExecVal(ctx context.Context, q string, a ...db.Val) (sql.Result, error) {
	return e.tx.ExecContext(ctx, q, valsToAny(a)...)
}
func (e *rawTxExecutor) QueryVal(ctx context.Context, q string, a ...db.Val) (*sql.Rows, error) {
	return e.tx.QueryContext(ctx, q, valsToAny(a)...)
}
func (e *rawTxExecutor) QueryRowVal(ctx context.Context, q string, a ...db.Val) *sql.Row {
	return e.tx.QueryRowContext(ctx, q, valsToAny(a)...)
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

func isPG(exec db.Executor) bool { return exec.Backend() == db.BackendPostgres }

// bindSQL rewrites '?' bind placeholders to PostgreSQL '$1..$N' when running on PostgreSQL.
// Callers must only pass static SQL statements containing no literal '?' characters.
func bindSQL(exec db.Executor, q string) string {
	if !isPG(exec) {
		return q
	}
	var b strings.Builder
	b.Grow(len(q) + 16)
	argIdx := 1
	for i := 0; i < len(q); i++ {
		if q[i] == '?' {
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(argIdx))
			argIdx++
		} else {
			b.WriteByte(q[i])
		}
	}
	return b.String()
}

func inPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(n*3 - 2)
	for i := range n {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteByte('?')
	}
	return b.String()
}

// sqlTxView implements StorageRead and StorageWrite on top of a db.Executor.
type sqlTxView struct {
	exec db.Executor
}

func (v *sqlTxView) withSavepoint(ctx context.Context, fn func() error) error {
	if _, err := v.exec.ExecContext(ctx, `SAVEPOINT "durable_op"`); err != nil {
		return WrapError(ErrSQL, "savepoint", err)
	}
	if err := fn(); err != nil {
		_, _ = v.exec.ExecContext(ctx, `ROLLBACK TO SAVEPOINT "durable_op"`)
		_, _ = v.exec.ExecContext(ctx, `RELEASE SAVEPOINT "durable_op"`)
		return err
	}
	if _, err := v.exec.ExecContext(ctx, `RELEASE SAVEPOINT "durable_op"`); err != nil {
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
	var checkpointStr, waitTaskIDsStr, memoStr, resultStr string
	if err := scan(
		&t.ID, &t.ConversationID, &t.OwnerTaskID, &t.DedupKey, &t.Kind, &t.IsModelTask,
		&statusStr, &t.TerminalReason, &restartCount, &restartLimit, &t.PhaseName,
		&checkpointStr, &t.WakeUntilMS, &waitModeStr, &waitTaskIDsStr, &t.WaitSignalName,
		&memoStr, &resultStr, &t.ErrorText, &t.CreatedAtMS, &t.UpdatedAtMS,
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
	if err := json.Unmarshal([]byte(waitTaskIDsStr), &waitIDs); err != nil {
		return Task{}, WrapError(ErrJSON, "decode wait_task_ids_json", err)
	}
	if waitIDs == nil {
		waitIDs = []string{}
	}
	t.WaitTaskIDs = waitIDs
	if t.Checkpoint, err = normalizeJSON(json.RawMessage(checkpointStr), "{}"); err != nil {
		return Task{}, err
	}
	if t.Memo, err = normalizeJSON(json.RawMessage(memoStr), "{}"); err != nil {
		return Task{}, err
	}
	if t.Result, err = normalizeJSON(json.RawMessage(resultStr), "{}"); err != nil {
		return Task{}, err
	}
	return t, nil
}

func scanSequencedSignal(scan func(dest ...any) error) (sequencedSignal, error) {
	var sig Signal
	var insertSeq int64
	var payloadStr string
	if err := scan(
		&sig.ID, &insertSeq, &sig.TaskID, &sig.SignalName, &sig.SignalKey,
		&payloadStr, &sig.Consumed, &sig.ConsumedAtMS, &sig.CreatedAtMS,
	); err != nil {
		return sequencedSignal{}, err
	}
	payload, err := normalizeJSON(json.RawMessage(payloadStr), "{}")
	if err != nil {
		return sequencedSignal{}, err
	}
	sig.Payload = payload
	var seq uint64
	if insertSeq > 0 {
		seq = uint64(insertSeq)
	}
	return sequencedSignal{insertSeq: seq, signal: sig}, nil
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

func queryOptRow[T any](
	ctx context.Context,
	exec db.Executor,
	query string,
	scan func(func(dest ...any) error) (T, error),
	args ...any,
) (*T, error) {
	v, err := scan(exec.QueryRowContext(ctx, bindSQL(exec, query), args...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	return &v, nil
}

// Static SQL statements (parameterized with '?' and rebound for PostgreSQL via bindSQL).
const (
	sqlGetDocument = `SELECT scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms
FROM durable_document
WHERE scope_kind = ? AND scope_id = ? AND doc_kind = ?
LIMIT 1`

	sqlUpsertDocument = `INSERT INTO durable_document (scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms)
VALUES (?, ?, ?, 1, ?, ?)
ON CONFLICT (scope_kind, scope_id, doc_kind) DO UPDATE
SET rev = durable_document.rev + 1,
    state_json = EXCLUDED.state_json,
    updated_at_ms = EXCLUDED.updated_at_ms
RETURNING rev`

	sqlDeleteDocument = `DELETE FROM durable_document
WHERE scope_kind = ? AND scope_id = ? AND doc_kind = ?`

	sqlGetConversation = `SELECT id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
       provider_affinity, metadata_json, created_at_ms, updated_at_ms
FROM durable_conversation
WHERE id = ?
LIMIT 1`

	sqlListAllConversations = `SELECT id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
       provider_affinity, metadata_json, created_at_ms, updated_at_ms
FROM durable_conversation`

	sqlInsertConversation = `INSERT INTO durable_conversation (
    id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
    provider_affinity, metadata_json, created_at_ms, updated_at_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	sqlAdvanceConversationSeq = `UPDATE durable_conversation
SET next_seq = next_seq + 1, updated_at_ms = ?
WHERE id = ?
RETURNING next_seq`

	sqlSetConversationHead = `UPDATE durable_conversation SET head_seq = ? WHERE id = ?`

	sqlResetConversationHead = `UPDATE durable_conversation SET head_seq = next_seq WHERE id = ?`

	sqlInsertEntry = `INSERT INTO durable_entry (conversation_id, seq, kind, payload_json, created_at_ms)
VALUES (?, ?, ?, ?, ?)`

	sqlGetSubmission = `SELECT id, conversation_id, request_id, kind, status, payload_json,
       notify_task_id, result_json, created_at_ms, updated_at_ms
FROM durable_submission
WHERE id = ?
LIMIT 1`

	sqlGetSubmissionByRequest = `SELECT id, conversation_id, request_id, kind, status, payload_json,
       notify_task_id, result_json, created_at_ms, updated_at_ms
FROM durable_submission
WHERE conversation_id = ? AND request_id = ?
LIMIT 1`

	sqlInsertSubmission = `INSERT INTO durable_submission (
    id, conversation_id, request_id, kind, status, payload_json,
    notify_task_id, result_json, created_at_ms, updated_at_ms
) VALUES (?, ?, ?, ?, 'queued', ?, ?, ?, ?, ?)`

	sqlSetSubmissionStatus = `UPDATE durable_submission SET status = ?, updated_at_ms = ? WHERE id = ?`

	sqlSettleSubmission = `UPDATE durable_submission SET status = ?, result_json = ?, updated_at_ms = ? WHERE id = ?`

	sqlGetTask = `SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
       status, terminal_reason, restart_count, restart_limit, phase_name,
       checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
       wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
FROM durable_task
WHERE id = ?
LIMIT 1`

	sqlGetTaskByDedup = `SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
       status, terminal_reason, restart_count, restart_limit, phase_name,
       checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
       wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
FROM durable_task
WHERE owner_task_id = ? AND dedup_key = ? AND dedup_key <> ''
LIMIT 1`

	sqlInsertTask = `INSERT INTO durable_task (
    id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
    status, terminal_reason, restart_count, restart_limit, phase_name,
    checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
    wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	sqlUpdateTask = `UPDATE durable_task
SET status = ?,
    terminal_reason = ?,
    restart_count = ?,
    restart_limit = ?,
    phase_name = ?,
    checkpoint_json = ?,
    wake_until_ms = ?,
    wait_mode = ?,
    wait_task_ids_json = ?,
    wait_signal_name = ?,
    memo_json = ?,
    result_json = ?,
    error_text = ?,
    updated_at_ms = ?
WHERE id = ?`

	sqlGetSignalByKey = `SELECT id, insert_seq, task_id, signal_name, signal_key, payload_json,
       consumed, consumed_at_ms, created_at_ms
FROM durable_signal
WHERE task_id = ? AND signal_name = ? AND signal_key = ?
LIMIT 1`

	sqlInsertSignalAutoSeq = `INSERT INTO durable_signal (
    id, task_id, signal_name, signal_key, payload_json,
    insert_seq, consumed, consumed_at_ms, created_at_ms
) VALUES (
    ?, ?, ?, ?, ?,
    (SELECT COALESCE(MAX(insert_seq), 0) + 1 FROM durable_signal),
    FALSE, 0, ?
)
RETURNING id, insert_seq, task_id, signal_name, signal_key, payload_json, consumed, consumed_at_ms, created_at_ms`

	sqlConsumeFirstSignal = `UPDATE durable_signal
SET consumed = TRUE, consumed_at_ms = ?
WHERE id IN (
    SELECT s.id
    FROM durable_signal s
    WHERE s.task_id = ? AND s.signal_name = ? AND s.consumed = FALSE
    ORDER BY s.insert_seq ASC
    LIMIT 1
)
RETURNING id, insert_seq, task_id, signal_name, signal_key, payload_json, consumed, consumed_at_ms, created_at_ms`

	sqlListExpiredSignalIDs = `SELECT id
FROM durable_signal
WHERE consumed = TRUE
  AND ((consumed_at_ms > 0 AND consumed_at_ms < ?)
       OR (consumed_at_ms = 0 AND created_at_ms < ?))
ORDER BY insert_seq ASC
LIMIT ?`

	sqlListExpiredSubmissionIDs = `SELECT id
FROM durable_submission
WHERE status IN ('done', 'unanswered') AND updated_at_ms < ?
ORDER BY updated_at_ms ASC
LIMIT ?`

	sqlListActiveTaskOwners = `SELECT owner_task_id
FROM durable_task
WHERE status <> 'terminal' AND owner_task_id <> ''`

	sqlListExpiredTerminalTaskIDs = `SELECT id
FROM durable_task
WHERE status = 'terminal' AND updated_at_ms < ?
ORDER BY updated_at_ms ASC
LIMIT ?`

	sqlListPrunableEntrySeqs = `SELECT seq
FROM durable_entry
WHERE conversation_id = ? AND seq < ? AND created_at_ms < ?
ORDER BY seq ASC
LIMIT ?`

	sqlListDistinctTaskConversationIDs = `SELECT DISTINCT conversation_id FROM durable_task`

	sqlListDistinctSubmissionConversationIDs = `SELECT DISTINCT conversation_id FROM durable_submission`

	sqlListActiveDocumentScopeIDs = `SELECT DISTINCT scope_id
FROM durable_document
WHERE scope_kind = ? AND updated_at_ms >= ?`
)

// StorageRead methods

func (v *sqlTxView) Document(ctx context.Context, scope, id, kind string) (*Document, error) {
	return queryOptRow(ctx, v.exec, sqlGetDocument, scanDocument, scope, id, kind)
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
	return queryOptRow(ctx, v.exec, sqlGetConversation, scanConversation, id)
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
	return queryOptRow(ctx, v.exec, sqlGetSubmission, scanSubmission, id)
}

func (v *sqlTxView) SubmissionByRequest(ctx context.Context, conv, requestID string) (*Submission, error) {
	return queryOptRow(ctx, v.exec, sqlGetSubmissionByRequest, scanSubmission, conv, requestID)
}

func (v *sqlTxView) Submissions(ctx context.Context, conv string) ([]Submission, error) {
	page, err := v.QuerySubmissions(ctx, specSubmissions(conv))
	return page.Items, err
}

func (v *sqlTxView) Task(ctx context.Context, id string) (*Task, error) {
	return queryOptRow(ctx, v.exec, sqlGetTask, scanTask, id)
}

func (v *sqlTxView) TaskByDedup(ctx context.Context, owner, key string) (*Task, error) {
	if key == "" {
		return nil, nil
	}
	return queryOptRow(ctx, v.exec, sqlGetTaskByDedup, scanTask, owner, key)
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
	ss, err := queryOptRow(ctx, v.exec, sqlGetSignalByKey, scanSequencedSignal, taskID, name, key)
	if err != nil || ss == nil {
		return nil, err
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
		if err := v.exec.QueryRowContext(
			ctx, bindSQL(v.exec, sqlUpsertDocument), scope, id, kind, string(norm), nowMS,
		).Scan(&rev); err != nil {
			return wrapSQLErr(err)
		}
		return nil
	})
	return rev, err
}

func (v *sqlTxView) DeleteDocument(ctx context.Context, scope, id, kind string) error {
	return v.withSavepoint(ctx, func() error {
		_, err := v.exec.ExecContext(ctx, bindSQL(v.exec, sqlDeleteDocument), scope, id, kind)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) InsertConversation(ctx context.Context, conv Conversation) error {
	meta, err := normalizeJSON(conv.Metadata, "{}")
	if err != nil {
		return err
	}
	return v.withSavepoint(ctx, func() error {
		_, err := v.exec.ExecContext(
			ctx, bindSQL(v.exec, sqlInsertConversation),
			conv.ID, conv.OwnerTaskID, conv.ParentID,
			conv.ForkEntrySeq, conv.HeadSeq, conv.NextSeq,
			conv.ProviderAffinity, string(meta),
			conv.CreatedAtMS, conv.UpdatedAtMS,
		)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) AdvanceSequence(ctx context.Context, conv string, nowMS int64) (int64, bool, error) {
	var nextSeq int64
	var found bool
	err := v.withSavepoint(ctx, func() error {
		err := v.exec.QueryRowContext(ctx, bindSQL(v.exec, sqlAdvanceConversationSeq), nowMS, conv).Scan(&nextSeq)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return wrapSQLErr(err)
		}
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
		_, err := v.exec.ExecContext(
			ctx, bindSQL(v.exec, sqlInsertEntry),
			entry.ConversationID, entry.Seq, entry.Kind, string(payload), entry.CreatedAtMS,
		)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) SetHead(ctx context.Context, conv string, headSeq int64) error {
	return v.withSavepoint(ctx, func() error {
		_, err := v.exec.ExecContext(ctx, bindSQL(v.exec, sqlSetConversationHead), headSeq, conv)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) ResetHead(ctx context.Context, conv string) error {
	return v.withSavepoint(ctx, func() error {
		_, err := v.exec.ExecContext(ctx, bindSQL(v.exec, sqlResetConversationHead), conv)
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
		_, err := v.exec.ExecContext(
			ctx, bindSQL(v.exec, sqlInsertSubmission),
			sub.ID, sub.ConversationID, sub.RequestID, sub.Kind,
			string(payload), sub.NotifyTaskID, string(result),
			sub.CreatedAtMS, sub.CreatedAtMS,
		)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) SetSubmissionStatus(ctx context.Context, id string, status SubmissionStatus, nowMS int64) error {
	return v.withSavepoint(ctx, func() error {
		_, err := v.exec.ExecContext(ctx, bindSQL(v.exec, sqlSetSubmissionStatus), string(status), nowMS, id)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) SettleSubmission(ctx context.Context, id string, status SubmissionStatus, result json.RawMessage, nowMS int64) error {
	norm, err := normalizeJSON(result, "{}")
	if err != nil {
		return err
	}
	return v.withSavepoint(ctx, func() error {
		_, err := v.exec.ExecContext(ctx, bindSQL(v.exec, sqlSettleSubmission), string(status), string(norm), nowMS, id)
		return wrapSQLErr(err)
	})
}

func encodeTaskWritePayload(t Task) (cp, memo, res, waitIDsJSON, waitMode string, err error) {
	cpRaw, err := normalizeJSON(t.Checkpoint, "{}")
	if err != nil {
		return "", "", "", "", "", err
	}
	memoRaw, err := normalizeJSON(t.Memo, "{}")
	if err != nil {
		return "", "", "", "", "", err
	}
	resRaw, err := normalizeJSON(t.Result, "{}")
	if err != nil {
		return "", "", "", "", "", err
	}
	waitIDs := t.WaitTaskIDs
	if waitIDs == nil {
		waitIDs = []string{}
	}
	wBytes, err := json.Marshal(waitIDs)
	if err != nil {
		return "", "", "", "", "", WrapError(ErrJSON, "encode wait_task_ids_json", err)
	}
	if t.WaitMode != nil {
		waitMode = string(*t.WaitMode)
	}
	return string(cpRaw), string(memoRaw), string(resRaw), string(wBytes), waitMode, nil
}

func (v *sqlTxView) InsertTask(ctx context.Context, t Task) error {
	cp, memo, res, waitIDsJSON, waitMode, err := encodeTaskWritePayload(t)
	if err != nil {
		return err
	}
	return v.withSavepoint(ctx, func() error {
		_, err := v.exec.ExecContext(
			ctx, bindSQL(v.exec, sqlInsertTask),
			t.ID, t.ConversationID, t.OwnerTaskID, t.DedupKey,
			t.Kind, t.IsModelTask, string(t.Status), t.TerminalReason,
			int64(t.RestartCount), int64(t.RestartLimit), t.PhaseName,
			cp, t.WakeUntilMS, waitMode, waitIDsJSON,
			t.WaitSignalName, memo, res, t.ErrorText,
			t.CreatedAtMS, t.UpdatedAtMS,
		)
		return wrapSQLErr(err)
	})
}

func (v *sqlTxView) UpdateTask(ctx context.Context, t Task, nowMS int64) (bool, error) {
	cp, memo, res, waitIDsJSON, waitMode, err := encodeTaskWritePayload(t)
	if err != nil {
		return false, err
	}
	var affected int64
	err = v.withSavepoint(ctx, func() error {
		n, err := execRowsAffected(
			ctx, v.exec, sqlUpdateTask,
			string(t.Status), t.TerminalReason,
			int64(t.RestartCount), int64(t.RestartLimit), t.PhaseName,
			cp, t.WakeUntilMS, waitMode, waitIDsJSON,
			t.WaitSignalName, memo, res, t.ErrorText,
			nowMS, t.ID,
		)
		affected = n
		return wrapSQLErr(err)
	})
	return affected > 0, err
}

const pgDurableSignalSeqLockKey int64 = 7382910451

func (v *sqlTxView) InsertSignal(ctx context.Context, signal Signal) (Signal, error) {
	payload, err := normalizeJSON(signal.Payload, "{}")
	if err != nil {
		return Signal{}, err
	}
	var saved Signal
	err = v.withSavepoint(ctx, func() error {
		if isPG(v.exec) {
			// Serialize insert_seq allocation across concurrent PG READ COMMITTED transactions
			// so MAX(insert_seq)+1 never races on durable_signal_order unique index.
			if _, err := v.exec.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1::bigint)`, pgDurableSignalSeqLockKey); err != nil {
				return wrapSQLErr(err)
			}
		}
		ss, err := scanSequencedSignal(v.exec.QueryRowContext(
			ctx, bindSQL(v.exec, sqlInsertSignalAutoSeq),
			signal.ID, signal.TaskID, signal.SignalName, signal.SignalKey, string(payload), signal.CreatedAtMS,
		).Scan)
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
		ss, err := scanSequencedSignal(v.exec.QueryRowContext(
			ctx, bindSQL(v.exec, sqlConsumeFirstSignal), nowMS, taskID, name,
		).Scan)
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

// Prune helpers

const maxPruneInParams = 500

func execRowsAffected(ctx context.Context, exec db.Executor, query string, args ...any) (int64, error) {
	res, err := exec.ExecContext(ctx, bindSQL(exec, query), args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func queryStringCol(ctx context.Context, exec db.Executor, query string, args ...any) ([]string, error) {
	rows, err := exec.QueryContext(ctx, bindSQL(exec, query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func queryInt64Col(ctx context.Context, exec db.Executor, query string, args ...any) ([]int64, error) {
	rows, err := exec.QueryContext(ctx, bindSQL(exec, query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func deleteByStringIDs(ctx context.Context, exec db.Executor, prefixSQL string, ids []string, prefixArgs ...any) (uint64, error) {
	var total uint64
	for start := 0; start < len(ids); start += maxPruneInParams {
		chunk := ids[start:min(start+maxPruneInParams, len(ids))]
		args := make([]any, 0, len(prefixArgs)+len(chunk))
		args = append(args, prefixArgs...)
		for _, id := range chunk {
			args = append(args, id)
		}
		q := prefixSQL + inPlaceholders(len(chunk)) + ")"
		deleted, err := execRowsAffected(ctx, exec, q, args...)
		if err != nil {
			return total, wrapSQLErr(err)
		}
		total += uint64(deleted)
	}
	return total, nil
}

func deleteByInt64IDs(ctx context.Context, exec db.Executor, prefixSQL string, ids []int64, prefixArgs ...any) (uint64, error) {
	var total uint64
	for start := 0; start < len(ids); start += maxPruneInParams {
		chunk := ids[start:min(start+maxPruneInParams, len(ids))]
		args := make([]any, 0, len(prefixArgs)+len(chunk))
		args = append(args, prefixArgs...)
		for _, id := range chunk {
			args = append(args, id)
		}
		q := prefixSQL + inPlaceholders(len(chunk)) + ")"
		deleted, err := execRowsAffected(ctx, exec, q, args...)
		if err != nil {
			return total, wrapSQLErr(err)
		}
		total += uint64(deleted)
	}
	return total, nil
}

func listAllConversationsSQL(ctx context.Context, exec db.Executor) ([]Conversation, error) {
	rows, err := exec.QueryContext(ctx, sqlListAllConversations)
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	defer rows.Close()
	var convs []Conversation
	for rows.Next() {
		c, err := scanConversation(rows.Scan)
		if err != nil {
			return nil, err
		}
		convs = append(convs, c)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapSQLErr(err)
	}
	return convs, nil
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
	expiredSignals, err := queryStringCol(ctx, exec, sqlListExpiredSignalIDs, beforeMS, beforeMS, int64(lim))
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	if report.Signals, err = deleteByStringIDs(ctx, exec, `DELETE FROM durable_signal WHERE id IN (`, expiredSignals); err != nil {
		return PruneReport{}, err
	}

	// 2. Settled submissions older than beforeMS.
	expiredSubs, err := queryStringCol(ctx, exec, sqlListExpiredSubmissionIDs, beforeMS, int64(lim))
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	if report.Submissions, err = deleteByStringIDs(ctx, exec, `DELETE FROM durable_submission WHERE id IN (`, expiredSubs); err != nil {
		return PruneReport{}, err
	}

	// 3. Terminal tasks older than beforeMS not owning any still-active task.
	activeOwnerList, err := queryStringCol(ctx, exec, sqlListActiveTaskOwners)
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	activeOwners := toStringSet(activeOwnerList)
	candLimit := max(lim+len(activeOwners), lim)
	candidateTasks, err := queryStringCol(ctx, exec, sqlListExpiredTerminalTaskIDs, beforeMS, int64(candLimit))
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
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
	if report.Tasks, err = deleteByStringIDs(ctx, exec, `DELETE FROM durable_task WHERE id IN (`, prunableTasks); err != nil {
		return PruneReport{}, err
	}

	// 4. Compacted entries (seq < head_seq) older than beforeMS not referenced by any child fork.
	convs, err := listAllConversationsSQL(ctx, exec)
	if err != nil {
		return PruneReport{}, err
	}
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
		seqs, err := queryInt64Col(ctx, exec, sqlListPrunableEntrySeqs, conv.ID, safeBefore, beforeMS, int64(entriesRemaining))
		if err != nil {
			return PruneReport{}, wrapSQLErr(err)
		}
		if len(seqs) == 0 {
			continue
		}
		entriesRemaining -= len(seqs)
		deleted, err := deleteByInt64IDs(ctx, exec, `DELETE FROM durable_entry WHERE conversation_id = ? AND seq IN (`, seqs, conv.ID)
		if err != nil {
			return PruneReport{}, err
		}
		report.Entries += deleted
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
		taskConvList, err := queryStringCol(ctx, exec, sqlListDistinctTaskConversationIDs)
		if err == nil {
			var subConvList, activeDocList []string
			subConvList, err = queryStringCol(ctx, exec, sqlListDistinctSubmissionConversationIDs)
			if err == nil {
				activeDocList, err = queryStringCol(ctx, exec, sqlListActiveDocumentScopeIDs, ConversationScope, beforeMS)
			}
			if err != nil {
				return PruneReport{}, wrapSQLErr(err)
			}
			taskConvs := toStringSet(taskConvList)
			subConvs := toStringSet(subConvList)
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
			if delDocs, err := deleteByStringIDs(
				ctx, exec, `DELETE FROM durable_document WHERE scope_kind = ? AND scope_id IN (`, prunableConvs, ConversationScope,
			); err != nil {
				return PruneReport{}, err
			} else {
				report.Documents += delDocs
			}
			if delEntries, err := deleteByStringIDs(
				ctx, exec, `DELETE FROM durable_entry WHERE conversation_id IN (`, prunableConvs,
			); err != nil {
				return PruneReport{}, err
			} else {
				report.Entries += delEntries
			}
			if delConvs, err := deleteByStringIDs(
				ctx, exec, `DELETE FROM durable_conversation WHERE id IN (`, prunableConvs,
			); err != nil {
				return PruneReport{}, err
			} else {
				report.Conversations += delConvs
			}
		} else {
			return PruneReport{}, wrapSQLErr(err)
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
