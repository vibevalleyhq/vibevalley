package db

import (
	"context"
	"database/sql"
	"math/rand/v2"
	"sync"
	"time"
)

// DirtyMask is a 64-bit domain-agnostic dirty bitmask (compatible with protocol.SliceMask)
// accumulated inside a transaction and returned only after commit succeeds.
type DirtyMask uint64

const DirtyMaskNone DirtyMask = 0

// DirtyBit returns a DirtyMask with bit n set (0 <= n < 64).
func DirtyBit(n uint) DirtyMask {
	if n >= 64 {
		return 0
	}
	return DirtyMask(1) << n
}

// IsEmpty reports whether no dirty bits are set.
func (m DirtyMask) IsEmpty() bool { return m == 0 }

// Has reports whether all bits in other are set in m.
func (m DirtyMask) Has(other DirtyMask) bool { return (m & other) == other }

// Or returns the bitwise union of m and other.
func (m DirtyMask) Or(other DirtyMask) DirtyMask { return m | other }

// SliceMask is an ergonomic alias for DirtyMask used by StateFeed projection callers.
type SliceMask = DirtyMask

// PostCommitHooks collects dirty bitmasks and FIFO callbacks during a write transaction.
// Side effects MUST NOT run while a transaction is uncommitted or after rollback:
// Fire executes callbacks in registration order ONLY after Commit succeeds, whereas
// Discard drops all queued callbacks without running them.
type PostCommitHooks struct {
	mu        sync.Mutex
	dirty     DirtyMask
	callbacks []func()
	fired     bool
}

// NewPostCommitHooks creates an empty PostCommitHooks collector.
func NewPostCommitHooks() *PostCommitHooks {
	return &PostCommitHooks{}
}

// MarkDirty accumulates mask into the transaction's dirty set.
func (h *PostCommitHooks) MarkDirty(mask DirtyMask) {
	if h == nil || mask == 0 {
		return
	}
	h.mu.Lock()
	h.dirty |= mask
	h.mu.Unlock()
}

// OnCommit registers fn to run in FIFO order ONLY after the surrounding transaction commits.
func (h *PostCommitHooks) OnCommit(fn func()) {
	if h == nil || fn == nil {
		return
	}
	h.mu.Lock()
	h.callbacks = append(h.callbacks, fn)
	h.mu.Unlock()
}

// DirtyMask returns the accumulated dirty mask recorded so far.
func (h *PostCommitHooks) DirtyMask() DirtyMask {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.dirty
}

// CallbackCount returns the number of queued post-commit callbacks.
func (h *PostCommitHooks) CallbackCount() int {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.callbacks)
}

// IsEmpty reports whether no dirty bits or callbacks have been recorded.
func (h *PostCommitHooks) IsEmpty() bool {
	if h == nil {
		return true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.dirty == 0 && len(h.callbacks) == 0
}

// Fire executes all queued callbacks in FIFO registration order and returns the accumulated DirtyMask.
// Subsequent calls to Fire or Discard are no-ops.
func (h *PostCommitHooks) Fire() DirtyMask {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	if h.fired {
		h.mu.Unlock()
		return 0
	}
	h.fired = true
	dirty := h.dirty
	cbs := h.callbacks
	h.callbacks = nil
	h.mu.Unlock()

	for _, cb := range cbs {
		cb()
	}
	return dirty
}

// Discard drops all queued callbacks without running them (rollback/error/retry path).
func (h *PostCommitHooks) Discard() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.fired = true
	h.dirty = 0
	h.callbacks = nil
	h.mu.Unlock()
}

// Tx wraps an active database/sql transaction with dialect awareness and PostCommitHooks.
type Tx struct {
	tx         *sql.Tx
	backend    Backend
	metrics    *QueryMetrics
	hooks      *PostCommitHooks
	pgTxExecFn func(ctx context.Context, tx *sql.Tx, script string) error
	done       bool
}

// Backend returns BackendSQLite or BackendPostgres.
func (t *Tx) Backend() Backend { return t.backend }

// SQLTx returns the underlying *sql.Tx.
func (t *Tx) SQLTx() *sql.Tx { return t.tx }

// Hooks returns the transaction's PostCommitHooks collector.
func (t *Tx) Hooks() *PostCommitHooks { return t.hooks }

// MarkDirty accumulates mask into the transaction's post-commit dirty set.
func (t *Tx) MarkDirty(mask DirtyMask) { t.hooks.MarkDirty(mask) }

// OnCommit registers fn to run in FIFO order ONLY after Commit succeeds.
func (t *Tx) OnCommit(fn func()) { t.hooks.OnCommit(fn) }

// PrepareContext prepares a statement inside the transaction (satisfies sqlc DBTX).
func (t *Tx) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return t.tx.PrepareContext(ctx, query)
}

// ExecContext executes a parameterized write statement inside the transaction (satisfies sqlc DBTX).
func (t *Tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	start := time.Now()
	res, err := t.tx.ExecContext(ctx, query, args...)
	t.metrics.Record("tx.exec", query, time.Since(start))
	return res, err
}

// QueryContext executes a parameterized query inside the transaction (satisfies sqlc DBTX).
func (t *Tx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	start := time.Now()
	rows, err := t.tx.QueryContext(ctx, query, args...)
	t.metrics.Record("tx.query", query, time.Since(start))
	return rows, err
}

// QueryRowContext executes a parameterized single-row query inside the transaction (satisfies sqlc DBTX).
func (t *Tx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	start := time.Now()
	row := t.tx.QueryRowContext(ctx, query, args...)
	t.metrics.Record("tx.query_row", query, time.Since(start))
	return row
}

// ExecVal executes a parameterized write statement inside the transaction.
func (t *Tx) ExecVal(ctx context.Context, query string, args ...Val) (sql.Result, error) {
	return t.ExecContext(ctx, query, valsToDriverArgs(args)...)
}

// QueryVal executes a parameterized query inside the transaction.
func (t *Tx) QueryVal(ctx context.Context, query string, args ...Val) (*sql.Rows, error) {
	return t.QueryContext(ctx, query, valsToDriverArgs(args)...)
}

// QueryRowVal executes a parameterized single-row query inside the transaction.
func (t *Tx) QueryRowVal(ctx context.Context, query string, args ...Val) *sql.Row {
	return t.QueryRowContext(ctx, query, valsToDriverArgs(args)...)
}

// ExecScript executes a multi-statement SQL script inside the transaction.
func (t *Tx) ExecScript(ctx context.Context, script string) error {
	start := time.Now()
	var err error
	if t.backend == BackendPostgres && t.pgTxExecFn != nil {
		err = t.pgTxExecFn(ctx, t.tx, script)
	} else {
		_, err = t.tx.ExecContext(ctx, script)
	}
	t.metrics.Record("tx.script", script, time.Since(start))
	return err
}

// Commit commits the underlying SQL transaction. PostCommitHooks fire in FIFO order
// ONLY if Commit succeeds; if Commit fails, all hooks are discarded without running.
func (t *Tx) Commit() (DirtyMask, error) {
	if t.done {
		return 0, nil
	}
	t.done = true
	if err := t.tx.Commit(); err != nil {
		t.hooks.Discard()
		return 0, err
	}
	return t.hooks.Fire(), nil
}

// Rollback rolls back the underlying SQL transaction and discards all queued PostCommitHooks.
func (t *Tx) Rollback() error {
	if t.done {
		return nil
	}
	t.done = true
	t.hooks.Discard()
	return t.tx.Rollback()
}

// KeyLock provides per-key mutual exclusion for serializing CAS retry loops on the same entity.
type KeyLock[K comparable] struct {
	mu    sync.Mutex
	locks map[K]*keyLockEntry
}

type keyLockEntry struct {
	mu   sync.Mutex
	refs int
}

// NewKeyLock creates an empty per-key lock table.
func NewKeyLock[K comparable]() *KeyLock[K] {
	return &KeyLock[K]{
		locks: make(map[K]*keyLockEntry),
	}
}

// Lock acquires exclusive ownership of key and returns an unlock function.
func (kl *KeyLock[K]) Lock(key K) func() {
	kl.mu.Lock()
	entry, ok := kl.locks[key]
	if !ok {
		entry = &keyLockEntry{}
		kl.locks[key] = entry
	}
	entry.refs++
	kl.mu.Unlock()

	entry.mu.Lock()
	var once sync.Once
	return func() {
		once.Do(func() {
			entry.mu.Unlock()
			kl.mu.Lock()
			entry.refs--
			if entry.refs == 0 {
				delete(kl.locks, key)
			}
			kl.mu.Unlock()
		})
	}
}

// DefaultCASAttempts matches crates/store-sql's default bounded CAS retry budget.
const DefaultCASAttempts = 5

const (
	retryBackoffBase = 2 * time.Millisecond
	retryBackoffMax  = 50 * time.Millisecond
)

// retryBackoffWait sleeps for a bounded jittered exponential delay before the next retry attempt,
// returning ctx.Err() immediately if ctx is cancelled.
func retryBackoffWait(ctx context.Context, attempt int) error {
	shift := min(attempt, 5)
	ceiling := min(retryBackoffBase<<shift, retryBackoffMax)
	half := ceiling / 2
	delay := half + time.Duration(rand.Int64N(int64(half)+1))
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// TxOptions configures RunTxRetry.
type TxOptions struct {
	// MaxAttempts is the total attempt budget (clamped to >= 1).
	MaxAttempts int
	// IsRetryable identifies errors that should trigger a rollback and retry.
	// When nil, defaults to IsRevisionConflict(err) || IsBusyOrLocked(err).
	IsRetryable func(error) bool
	// LockFn optionally acquires a per-key lock across all retry attempts and returns an unlock func.
	LockFn func() func()
}

// RunTx executes fn inside a single write transaction, committing and firing PostCommitHooks
// on nil error or rolling back and discarding hooks on error/panic.
func RunTx[T any](ctx context.Context, pool *SqlPool, fn func(tx *Tx) (T, error)) (T, DirtyMask, error) {
	return RunTxRetry(ctx, pool, TxOptions{MaxAttempts: 1}, fn)
}

// RunTxRetry executes fn inside a write transaction with bounded CAS retries.
// Any hooks registered during a failed/retried attempt are discarded cleanly; only the
// winning committed attempt fires its PostCommitHooks (FIFO) and returns its DirtyMask.
func RunTxRetry[T any](ctx context.Context, pool *SqlPool, opts TxOptions, fn func(tx *Tx) (T, error)) (T, DirtyMask, error) {
	var zero T
	if opts.LockFn != nil {
		unlock := opts.LockFn()
		defer unlock()
	}
	maxAttempts := max(opts.MaxAttempts, 1)
	isRetryable := opts.IsRetryable
	if isRetryable == nil {
		isRetryable = func(err error) bool {
			return IsRevisionConflict(err) || IsBusyOrLocked(err)
		}
	}

	for attempt := range maxAttempts {
		tx, err := pool.BeginWrite(ctx)
		if err != nil {
			if attempt+1 < maxAttempts && isRetryable(err) {
				if waitErr := retryBackoffWait(ctx, attempt); waitErr != nil {
					return zero, 0, waitErr
				}
				continue
			}
			return zero, 0, err
		}

		var val T
		var bodyErr error
		func() {
			defer func() {
				if r := recover(); r != nil {
					_ = tx.Rollback()
					panic(r)
				}
			}()
			val, bodyErr = fn(tx)
		}()

		if bodyErr != nil {
			_ = tx.Rollback()
			if attempt+1 < maxAttempts && isRetryable(bodyErr) {
				if waitErr := retryBackoffWait(ctx, attempt); waitErr != nil {
					return zero, 0, waitErr
				}
				continue
			}
			return zero, 0, bodyErr
		}

		dirty, commitErr := tx.Commit()
		if commitErr != nil {
			if attempt+1 < maxAttempts && isRetryable(commitErr) {
				if waitErr := retryBackoffWait(ctx, attempt); waitErr != nil {
					return zero, 0, waitErr
				}
				continue
			}
			return zero, 0, commitErr
		}
		return val, dirty, nil
	}

	return zero, 0, nil
}

// EventCollector stages strongly typed domain events of type E inside a transaction,
// returning them ONLY if the transaction commits. Retried or rolled-back attempts discard staged events.
type EventCollector[E any] struct {
	events []E
}

// Emit stages a typed domain event for post-commit delivery.
func (c *EventCollector[E]) Emit(ev E) {
	c.events = append(c.events, ev)
}

// EmitAll stages multiple typed domain events in order for post-commit delivery.
func (c *EventCollector[E]) EmitAll(evs []E) {
	c.events = append(c.events, evs...)
}

// RunTxWithEvents executes fn inside a bounded CAS retry transaction and returns
// (value, dirtyMask, committedEvents, err). Events staged during rolled-back or retried
// attempts are discarded and never leak.
func RunTxWithEvents[T any, E any](
	ctx context.Context,
	pool *SqlPool,
	opts TxOptions,
	fn func(tx *Tx, events *EventCollector[E]) (T, error),
) (T, DirtyMask, []E, error) {
	var committed []E
	val, dirty, err := RunTxRetry(ctx, pool, opts, func(tx *Tx) (T, error) {
		collector := &EventCollector[E]{}
		res, err := fn(tx, collector)
		if err != nil {
			return res, err
		}
		tx.OnCommit(func() {
			committed = collector.events
		})
		return res, nil
	})
	if err != nil {
		return val, 0, nil, err
	}
	return val, dirty, committed, nil
}
