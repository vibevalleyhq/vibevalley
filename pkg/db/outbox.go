package db

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
)

const (
	// DefaultOutboxTable matches existing server.db migrations.
	DefaultOutboxTable = "outbox_item"

	OutboxStatusPending    = "pending"
	OutboxStatusProcessing = "processing"
	OutboxStatusDone       = "done"
	OutboxStatusFailed     = "failed"
)

const outboxSelectCols = "id, topic, payload_json, status, attempts, available_at, created_at, last_error, locked_until"

// OutboxItem represents a single row in outbox_item.
type OutboxItem struct {
	ID          int64
	Topic       string
	PayloadJSON string
	Status      string
	Attempts    int64
	AvailableAt int64
	CreatedAt   int64
	LastError   *string
	LockedUntil *int64
}

func validateOutboxTable(table string) error {
	if err := ValidateIdent(table); err != nil {
		return &OutboxError{InvalidTable: true, Msg: fmt.Sprintf("invalid outbox table %q", table), Cause: err}
	}
	return nil
}

// EnsureOutboxTableSQL returns dialect-specific DDL statements creating the outbox table and indexes.
func EnsureOutboxTableSQL(backend Backend, table string) ([]string, error) {
	if err := validateOutboxTable(table); err != nil {
		return nil, err
	}
	pk := "INTEGER PRIMARY KEY AUTOINCREMENT"
	return []string{
		fmt.Sprintf(
			`CREATE TABLE IF NOT EXISTS "%s" (`+
				`id %s, `+
				`topic TEXT NOT NULL, `+
				`payload_json TEXT NOT NULL, `+
				`status TEXT NOT NULL DEFAULT 'pending', `+
				`attempts BIGINT NOT NULL DEFAULT 0, `+
				`available_at BIGINT NOT NULL, `+
				`created_at BIGINT NOT NULL, `+
				`last_error TEXT, `+
				`locked_until BIGINT`+
				`)`, table, pk),
		fmt.Sprintf(`CREATE INDEX IF NOT EXISTS "%s_claim" ON "%s" (status, available_at, id)`, table, table),
		fmt.Sprintf(`CREATE INDEX IF NOT EXISTS "%s_done_prune" ON "%s" (status, created_at, id)`, table, table),
	}, nil
}

// EnqueueOutboxSQL returns the single-roundtrip parameterized INSERT ... RETURNING id SQL.
func EnqueueOutboxSQL(backend Backend, table string) (string, error) {
	if err := validateOutboxTable(table); err != nil {
		return "", err
	}
	p1 := backend.IndexedPlaceholder(1)
	p2 := backend.IndexedPlaceholder(2)
	p3 := backend.IndexedPlaceholder(3)
	p4 := backend.IndexedPlaceholder(4)
	return fmt.Sprintf(
		`INSERT INTO "%s" (topic, payload_json, status, attempts, available_at, created_at, last_error) `+
			`VALUES (%s, %s, '%s', 0, %s, %s, NULL) RETURNING id`,
		table, p1, p2, OutboxStatusPending, p3, p4,
	), nil
}

// SqlOutbox is a SQLite parameterized SQL transactional outbox store.
type SqlOutbox struct {
	pool  *SqlPool
	table string
}

// NewSqlOutbox creates a SqlOutbox targeting DefaultOutboxTable ("outbox_item").
func NewSqlOutbox(pool *SqlPool) *SqlOutbox {
	return &SqlOutbox{pool: pool, table: DefaultOutboxTable}
}

// NewSqlOutboxTable creates a SqlOutbox targeting a validated custom table name.
func NewSqlOutboxTable(pool *SqlPool, table string) (*SqlOutbox, error) {
	if err := validateOutboxTable(table); err != nil {
		return nil, err
	}
	return &SqlOutbox{pool: pool, table: table}, nil
}

func (o *SqlOutbox) Table() string    { return o.table }
func (o *SqlOutbox) Backend() Backend { return o.pool.Backend() }

// EnsureSchema creates the outbox table and indexes if they do not exist.
func (o *SqlOutbox) EnsureSchema(ctx context.Context) error {
	stmts, err := EnsureOutboxTableSQL(o.Backend(), o.table)
	if err != nil {
		return err
	}
	for _, s := range stmts {
		if _, err := o.pool.Writer().ExecVal(ctx, s); err != nil {
			return &OutboxError{Msg: "ensure outbox schema", Cause: err}
		}
	}
	return nil
}

// EnqueueInTx enqueues an outbox item atomically inside an open transaction and returns its ID.
func (o *SqlOutbox) EnqueueInTx(ctx context.Context, tx Executor, topic, payloadJSON string, createdAt, availableAt int64) (int64, error) {
	sqlStr, err := EnqueueOutboxSQL(tx.Backend(), o.table)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRowVal(ctx, sqlStr, TextVal(topic), TextVal(payloadJSON), IntVal(availableAt), IntVal(createdAt)).Scan(&id); err != nil {
		return 0, &OutboxError{Msg: "enqueue outbox item", Cause: err}
	}
	return id, nil
}

// EnqueueAt enqueues an outbox item directly on the write pool.
func (o *SqlOutbox) EnqueueAt(ctx context.Context, topic, payloadJSON string, createdAt, availableAt int64) (int64, error) {
	return o.EnqueueInTx(ctx, o.pool.Writer(), topic, payloadJSON, createdAt, availableAt)
}

func scanOutboxRows(rows *sql.Rows) ([]OutboxItem, error) {
	var items []OutboxItem
	for rows.Next() {
		var item OutboxItem
		var lastErr sql.NullString
		var lockedUntil sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.Topic, &item.PayloadJSON, &item.Status, &item.Attempts,
			&item.AvailableAt, &item.CreatedAt, &lastErr, &lockedUntil,
		); err != nil {
			return nil, &OutboxError{Msg: "scan outbox row", Cause: err}
		}
		if lastErr.Valid {
			s := lastErr.String
			item.LastError = &s
		}
		if lockedUntil.Valid {
			v := lockedUntil.Int64
			item.LockedUntil = &v
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, &OutboxError{Msg: "iterate outbox rows", Cause: err}
	}
	return items, nil
}

// ClaimWithLease atomically claims up to limit pending items due at or before nowMs.
func (o *SqlOutbox) ClaimWithLease(ctx context.Context, nowMs int64, limit int, leaseMs *int64) ([]OutboxItem, error) {
	if limit <= 0 {
		return nil, nil
	}
	var leaseDeadline Val
	if leaseMs != nil {
		d := max(*leaseMs, 0)
		leaseDeadline = IntVal(nowMs + d)
	} else {
		leaseDeadline = NullVal()
	}

	b := o.Backend()
	p1, p2, p3 := b.IndexedPlaceholder(1), b.IndexedPlaceholder(2), b.IndexedPlaceholder(3)
	sqlStr := fmt.Sprintf(
		`UPDATE "%s" SET status = '%s', attempts = attempts + 1, locked_until = %s `+
			`WHERE id IN (`+
			`SELECT id FROM "%s" WHERE status = '%s' AND available_at <= %s `+
			`ORDER BY available_at ASC, id ASC LIMIT %s`+
			`) AND status = '%s' RETURNING %s`,
		o.table, OutboxStatusProcessing, p3,
		o.table, OutboxStatusPending, p1,
		p2,
		OutboxStatusPending, outboxSelectCols,
	)

	rows, err := o.pool.Writer().QueryVal(ctx, sqlStr, IntVal(nowMs), IntVal(int64(limit)), leaseDeadline)
	if err != nil {
		return nil, &OutboxError{Msg: "claim outbox items", Cause: err}
	}
	defer rows.Close()

	items, err := scanOutboxRows(rows)
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].AvailableAt != items[j].AvailableAt {
			return items[i].AvailableAt < items[j].AvailableAt
		}
		return items[i].ID < items[j].ID
	})
	return items, nil
}

// ClaimWithLeaseByTopic atomically claims up to limit pending items for topic due at or before nowMs.
func (o *SqlOutbox) ClaimWithLeaseByTopic(ctx context.Context, topic string, nowMs int64, limit int, leaseMs *int64) ([]OutboxItem, error) {
	if limit <= 0 {
		return nil, nil
	}
	var leaseDeadline Val
	if leaseMs != nil {
		d := max(*leaseMs, 0)
		leaseDeadline = IntVal(nowMs + d)
	} else {
		leaseDeadline = NullVal()
	}

	b := o.Backend()
	p1, p2, p3, p4 := b.IndexedPlaceholder(1), b.IndexedPlaceholder(2), b.IndexedPlaceholder(3), b.IndexedPlaceholder(4)
	sqlStr := fmt.Sprintf(
		`UPDATE "%s" SET status = '%s', attempts = attempts + 1, locked_until = %s `+
			`WHERE id IN (`+
			`SELECT id FROM "%s" WHERE status = '%s' AND topic = %s AND available_at <= %s `+
			`ORDER BY available_at ASC, id ASC LIMIT %s`+
			`) AND status = '%s' RETURNING %s`,
		o.table, OutboxStatusProcessing, p4,
		o.table, OutboxStatusPending, p1, p2,
		p3,
		OutboxStatusPending, outboxSelectCols,
	)

	rows, err := o.pool.Writer().QueryVal(ctx, sqlStr, TextVal(topic), IntVal(nowMs), IntVal(int64(limit)), leaseDeadline)
	if err != nil {
		return nil, &OutboxError{Msg: "claim outbox items by topic", Cause: err}
	}
	defer rows.Close()

	items, err := scanOutboxRows(rows)
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].AvailableAt != items[j].AvailableAt {
			return items[i].AvailableAt < items[j].AvailableAt
		}
		return items[i].ID < items[j].ID
	})
	return items, nil
}

// RecoverProcessing resets all in-flight processing rows back to pending (boot crash recovery).
func (o *SqlOutbox) RecoverProcessing(ctx context.Context, nowMs int64) (int64, error) {
	p1 := o.Backend().IndexedPlaceholder(1)
	sqlStr := fmt.Sprintf(
		`UPDATE "%s" SET status = '%s', available_at = %s, locked_until = NULL WHERE status = '%s'`,
		o.table, OutboxStatusPending, p1, OutboxStatusProcessing,
	)
	res, err := o.pool.Writer().ExecVal(ctx, sqlStr, IntVal(nowMs))
	if err != nil {
		return 0, &OutboxError{Msg: "recover processing outbox items", Cause: err}
	}
	return res.RowsAffected()
}

// RecoverProcessingByTopic resets in-flight processing rows for topic back to pending on startup.
func (o *SqlOutbox) RecoverProcessingByTopic(ctx context.Context, topic string, nowMs int64) (int64, error) {
	b := o.Backend()
	p1, p2 := b.IndexedPlaceholder(1), b.IndexedPlaceholder(2)
	sqlStr := fmt.Sprintf(
		`UPDATE "%s" SET status = '%s', available_at = %s, locked_until = NULL WHERE status = '%s' AND topic = %s`,
		o.table, OutboxStatusPending, p1, OutboxStatusProcessing, p2,
	)
	res, err := o.pool.Writer().ExecVal(ctx, sqlStr, IntVal(nowMs), TextVal(topic))
	if err != nil {
		return 0, &OutboxError{Msg: "recover processing outbox items by topic", Cause: err}
	}
	return res.RowsAffected()
}

// ReclaimExpiredLeases resets processing items whose locked_until <= nowMs back to pending.
func (o *SqlOutbox) ReclaimExpiredLeases(ctx context.Context, nowMs int64) (int64, error) {
	p1 := o.Backend().IndexedPlaceholder(1)
	sqlStr := fmt.Sprintf(
		`UPDATE "%s" SET status = '%s', available_at = %s, locked_until = NULL `+
			`WHERE status = '%s' AND locked_until IS NOT NULL AND locked_until <= %s`,
		o.table, OutboxStatusPending, p1, OutboxStatusProcessing, p1,
	)
	res, err := o.pool.Writer().ExecVal(ctx, sqlStr, IntVal(nowMs))
	if err != nil {
		return 0, &OutboxError{Msg: "reclaim expired outbox leases", Cause: err}
	}
	return res.RowsAffected()
}

// NextPendingAt returns the earliest available_at among pending items, or nil if none.
func (o *SqlOutbox) NextPendingAt(ctx context.Context) (*int64, error) {
	sqlStr := fmt.Sprintf(
		`SELECT available_at FROM "%s" WHERE status = '%s' ORDER BY available_at ASC, id ASC LIMIT 1`,
		o.table, OutboxStatusPending,
	)
	var v int64
	err := o.pool.Reader().QueryRowVal(ctx, sqlStr).Scan(&v)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, &OutboxError{Msg: "query next pending outbox item", Cause: err}
	}
	return &v, nil
}

// Complete marks item id as done.
func (o *SqlOutbox) Complete(ctx context.Context, id int64) error {
	p1 := o.Backend().IndexedPlaceholder(1)
	sqlStr := fmt.Sprintf(
		`UPDATE "%s" SET status = '%s', last_error = NULL, locked_until = NULL WHERE id = %s`,
		o.table, OutboxStatusDone, p1,
	)
	if _, err := o.pool.Writer().ExecVal(ctx, sqlStr, IntVal(id)); err != nil {
		return &OutboxError{Msg: "complete outbox item", Cause: err}
	}
	return nil
}

// Reschedule returns a processing item to pending at availableAt with error text.
func (o *SqlOutbox) Reschedule(ctx context.Context, id int64, availableAt int64, errMsg string) error {
	b := o.Backend()
	sqlStr := fmt.Sprintf(
		`UPDATE "%s" SET status = '%s', available_at = %s, last_error = %s, locked_until = NULL WHERE id = %s`,
		o.table, OutboxStatusPending, b.IndexedPlaceholder(1), b.IndexedPlaceholder(2), b.IndexedPlaceholder(3),
	)
	if _, err := o.pool.Writer().ExecVal(ctx, sqlStr, IntVal(availableAt), TextVal(errMsg), IntVal(id)); err != nil {
		return &OutboxError{Msg: "reschedule outbox item", Cause: err}
	}
	return nil
}

// Fail marks item id as permanently failed (dead-letter).
func (o *SqlOutbox) Fail(ctx context.Context, id int64, errMsg string) error {
	b := o.Backend()
	sqlStr := fmt.Sprintf(
		`UPDATE "%s" SET status = '%s', last_error = %s, locked_until = NULL WHERE id = %s`,
		o.table, OutboxStatusFailed, b.IndexedPlaceholder(1), b.IndexedPlaceholder(2),
	)
	if _, err := o.pool.Writer().ExecVal(ctx, sqlStr, TextVal(errMsg), IntVal(id)); err != nil {
		return &OutboxError{Msg: "fail outbox item", Cause: err}
	}
	return nil
}

// ListFailed lists up to limit dead-lettered items newest first.
func (o *SqlOutbox) ListFailed(ctx context.Context, limit int) ([]OutboxItem, error) {
	if limit <= 0 {
		return nil, nil
	}
	p1 := o.Backend().IndexedPlaceholder(1)
	sqlStr := fmt.Sprintf(
		`SELECT %s FROM "%s" WHERE status = '%s' ORDER BY id DESC LIMIT %s`,
		outboxSelectCols, o.table, OutboxStatusFailed, p1,
	)
	rows, err := o.pool.Reader().QueryVal(ctx, sqlStr, IntVal(int64(limit)))
	if err != nil {
		return nil, &OutboxError{Msg: "list failed outbox items", Cause: err}
	}
	defer rows.Close()
	return scanOutboxRows(rows)
}

// CountFailed returns the count of dead-lettered items.
func (o *SqlOutbox) CountFailed(ctx context.Context) (int64, error) {
	sqlStr := fmt.Sprintf(`SELECT COUNT(*) FROM "%s" WHERE status = '%s'`, o.table, OutboxStatusFailed)
	var n int64
	if err := o.pool.Reader().QueryRowVal(ctx, sqlStr).Scan(&n); err != nil {
		return 0, &OutboxError{Msg: "count failed outbox items", Cause: err}
	}
	return n, nil
}

// ReplayFailed requeues a single failed item to pending.
func (o *SqlOutbox) ReplayFailed(ctx context.Context, id int64, nowMs int64) (bool, error) {
	b := o.Backend()
	sqlStr := fmt.Sprintf(
		`UPDATE "%s" SET status = '%s', attempts = 0, available_at = %s, last_error = NULL, locked_until = NULL `+
			`WHERE id = %s AND status = '%s'`,
		o.table, OutboxStatusPending, b.IndexedPlaceholder(1), b.IndexedPlaceholder(2), OutboxStatusFailed,
	)
	res, err := o.pool.Writer().ExecVal(ctx, sqlStr, IntVal(nowMs), IntVal(id))
	if err != nil {
		return false, &OutboxError{Msg: "replay failed outbox item", Cause: err}
	}
	aff, err := res.RowsAffected()
	return aff > 0, err
}

// ReplayAllFailed requeues all failed items to pending.
func (o *SqlOutbox) ReplayAllFailed(ctx context.Context, nowMs int64) (int64, error) {
	p1 := o.Backend().IndexedPlaceholder(1)
	sqlStr := fmt.Sprintf(
		`UPDATE "%s" SET status = '%s', attempts = 0, available_at = %s, last_error = NULL, locked_until = NULL `+
			`WHERE status = '%s'`,
		o.table, OutboxStatusPending, p1, OutboxStatusFailed,
	)
	res, err := o.pool.Writer().ExecVal(ctx, sqlStr, IntVal(nowMs))
	if err != nil {
		return 0, &OutboxError{Msg: "replay all failed outbox items", Cause: err}
	}
	return res.RowsAffected()
}

// PruneDoneBatch deletes up to limit completed items created before beforeMs.
func (o *SqlOutbox) PruneDoneBatch(ctx context.Context, beforeMs int64, limit int) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	b := o.Backend()
	sqlStr := fmt.Sprintf(
		`DELETE FROM "%s" WHERE id IN (`+
			`SELECT id FROM "%s" WHERE status = '%s' AND created_at < %s ORDER BY created_at ASC, id ASC LIMIT %s`+
			`)`,
		o.table, o.table, OutboxStatusDone, b.IndexedPlaceholder(1), b.IndexedPlaceholder(2),
	)
	res, err := o.pool.Writer().ExecVal(ctx, sqlStr, IntVal(beforeMs), IntVal(int64(limit)))
	if err != nil {
		return 0, &OutboxError{Msg: "prune done outbox items", Cause: err}
	}
	return res.RowsAffected()
}

// ListAll returns all outbox items ordered by id ASC (diagnostics/testing).
func (o *SqlOutbox) ListAll(ctx context.Context) ([]OutboxItem, error) {
	sqlStr := fmt.Sprintf(`SELECT %s FROM "%s" ORDER BY id ASC`, outboxSelectCols, o.table)
	rows, err := o.pool.Reader().QueryVal(ctx, sqlStr)
	if err != nil {
		return nil, &OutboxError{Msg: "list all outbox items", Cause: err}
	}
	defer rows.Close()
	return scanOutboxRows(rows)
}
