package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// MaxRetryAfter caps server-supplied Retry-After delays.
const MaxRetryAfter = 60 * time.Second

// RetryDecision instructs RetryPolicy.Run whether to retry and with what optional override delay.
type RetryDecision struct {
	Retry bool
	After time.Duration // if > 0, overrides exponential backoff (capped by MaxRetryAfter)
}

// RetryNow requests a retry using the policy's exponential backoff schedule.
func RetryNow() RetryDecision {
	return RetryDecision{Retry: true}
}

// RetryAfter requests a retry honoring the specified delay (capped at MaxRetryAfter).
func RetryAfter(d time.Duration) RetryDecision {
	return RetryDecision{Retry: true, After: d}
}

// StopRetry stops retrying immediately and returns the error.
func StopRetry() RetryDecision {
	return RetryDecision{Retry: false}
}

// RetryPolicy configures exponential backoff with optional jitter and Retry-After support.
type RetryPolicy struct {
	MaxRetries     int
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	Jitter         bool
}

// DefaultRetryPolicy returns the standard policy (3 retries, 250ms..4s, no jitter).
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxRetries:     3,
		InitialBackoff: 250 * time.Millisecond,
		MaxBackoff:     4 * time.Second,
		Jitter:         false,
	}
}

// NoRetryPolicy returns a policy with zero retries.
func NoRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxRetries: 0}
}

// IsRetryableHTTPStatus reports whether an HTTP status code is transiently retryable.
func IsRetryableHTTPStatus(status int) bool {
	switch status {
	case 408, 429, 500, 502, 503, 504:
		return true
	default:
		return false
	}
}

// ParseRetryAfter parses an integer seconds Retry-After header value.
func ParseRetryAfter(raw string) (time.Duration, bool) {
	secs, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(secs) * time.Second, true
}

// DelayFor computes the backoff delay for zero-based attempt, honoring a capped retryAfter when > 0.
func (p RetryPolicy) DelayFor(attempt int, retryAfter time.Duration) time.Duration {
	if retryAfter > 0 {
		if retryAfter > MaxRetryAfter {
			return MaxRetryAfter
		}
		return retryAfter
	}
	base := p.InitialBackoff
	if p.MaxBackoff > 0 && base > p.MaxBackoff {
		base = p.MaxBackoff
	}
	if base <= 0 {
		return 0
	}
	shift := min(max(attempt, 0), 30)
	delay := base << shift
	if delay < 0 || (p.MaxBackoff > 0 && delay > p.MaxBackoff) {
		delay = p.MaxBackoff
	}
	if p.Jitter && delay > 0 {
		half := delay / 2
		if half > 0 {
			delay = half + time.Duration(rand.Int64N(int64(half)+1))
		}
	}
	return delay
}

// SleepContext sleeps for d or returns ctx.Err() immediately if ctx is cancelled.
func SleepContext(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Run executes op with exponential backoff until it succeeds, classify returns Stop,
// retries are exhausted, or ctx is cancelled.
func RunWithRetry[T any](
	ctx context.Context,
	policy RetryPolicy,
	classify func(error) RetryDecision,
	op func(ctx context.Context, attempt int) (T, error),
) (T, error) {
	var zero T
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		val, err := op(ctx, attempt)
		if err == nil {
			return val, nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return zero, ctxErr
		}
		if attempt >= policy.MaxRetries {
			return zero, err
		}
		dec := classify(err)
		if !dec.Retry {
			return zero, err
		}
		delay := policy.DelayFor(attempt, dec.After)
		if sleepErr := SleepContext(ctx, delay); sleepErr != nil {
			return zero, sleepErr
		}
	}
}

// ErrorClass is the eight orthogonal domain-agnostic error categories matching v/core.
type ErrorClass string

const (
	ErrorInvalidInput ErrorClass = "invalid_input"
	ErrorNotFound     ErrorClass = "not_found"
	ErrorUnauthorized ErrorClass = "unauthorized"
	ErrorForbidden    ErrorClass = "forbidden"
	ErrorConflict     ErrorClass = "conflict"
	ErrorRateLimited  ErrorClass = "rate_limited"
	ErrorUnavailable  ErrorClass = "unavailable"
	ErrorInternal     ErrorClass = "internal"
)

// IsRetryable reports whether transient retries are appropriate for c.
func (c ErrorClass) IsRetryable() bool {
	return c == ErrorRateLimited || c == ErrorUnavailable
}

// IsServerFault reports whether c represents an operational fault worth reporting.
func (c ErrorClass) IsServerFault() bool {
	return c == ErrorUnavailable || c == ErrorInternal
}

// HTTPStatus maps ErrorClass to its canonical HTTP status code.
func (c ErrorClass) HTTPStatus() int {
	switch c {
	case ErrorInvalidInput:
		return 400
	case ErrorUnauthorized:
		return 401
	case ErrorForbidden:
		return 403
	case ErrorNotFound:
		return 404
	case ErrorConflict:
		return 409
	case ErrorRateLimited:
		return 429
	case ErrorUnavailable:
		return 503
	default:
		return 500
	}
}

// ErrorClassFromHTTPStatus classifies an HTTP status code into an ErrorClass.
func ErrorClassFromHTTPStatus(status int) ErrorClass {
	switch status {
	case 400, 413, 422:
		return ErrorInvalidInput
	case 401:
		return ErrorUnauthorized
	case 403:
		return ErrorForbidden
	case 404:
		return ErrorNotFound
	case 409:
		return ErrorConflict
	case 429:
		return ErrorRateLimited
	case 502, 503, 504:
		return ErrorUnavailable
	default:
		return ErrorInternal
	}
}

// ErrorClassFromOS classifies standard os/io errors into an ErrorClass.
func ErrorClassFromOS(err error) ErrorClass {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return ErrorNotFound
	case errors.Is(err, os.ErrPermission):
		return ErrorForbidden
	case errors.Is(err, os.ErrInvalid):
		return ErrorInvalidInput
	default:
		return ErrorInternal
	}
}

// PanicHandler is invoked whenever a goroutine managed by TaskGroup recovers from a panic.
type PanicHandler func(taskName string, recovered any, stack []byte)

// TaskGroup manages structured goroutines with cooperative context cancellation,
// panic recovery, periodic tickers, wake signals, and graceful drain on shutdown.
type TaskGroup struct {
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	active   atomic.Int64
	closed   atomic.Bool
	mu       sync.Mutex
	onPanic  PanicHandler
	wakeSeq  atomic.Uint64
	wakeMu   sync.Mutex
	wakeSubs map[chan uint64]struct{}
}

// NewTaskGroup creates a TaskGroup rooted at parent (or context.Background() if nil).
func NewTaskGroup(parent context.Context) *TaskGroup {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &TaskGroup{
		ctx:      ctx,
		cancel:   cancel,
		wakeSubs: make(map[chan uint64]struct{}),
	}
}

// Context returns the root context of the TaskGroup.
func (g *TaskGroup) Context() context.Context {
	return g.ctx
}

// ChildContext returns a cancellable child context linked to the TaskGroup root.
func (g *TaskGroup) ChildContext() (context.Context, context.CancelFunc) {
	return context.WithCancel(g.ctx)
}

// IsCancelled reports whether shutdown cancellation has been requested.
func (g *TaskGroup) IsCancelled() bool {
	return g.ctx.Err() != nil
}

// TaskCount returns the number of currently active managed goroutines.
func (g *TaskGroup) TaskCount() int64 {
	return g.active.Load()
}

// SetPanicHandler registers a custom callback for recovered task panics.
func (g *TaskGroup) SetPanicHandler(h PanicHandler) {
	g.mu.Lock()
	g.onPanic = h
	g.mu.Unlock()
}

// Go spawns a tracked, panic-safe goroutine receiving the group's root context.
// Returns false if the group has already entered Shutdown.
func (g *TaskGroup) Go(name string, fn func(ctx context.Context)) bool {
	if g.closed.Load() {
		return false
	}
	g.wg.Add(1)
	g.active.Add(1)
	go func() { //ward:allow bare-go
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				g.mu.Lock()
				handler := g.onPanic
				g.mu.Unlock()
				if handler != nil {
					handler(name, r, stack)
				} else {
					slog.Error("kit.core task panic recovered",
						slog.String("task", name),
						slog.String("panic", fmt.Sprint(r)),
						slog.String("stack", string(stack)),
					)
				}
			}
			g.active.Add(-1)
			g.wg.Done()
		}()
		fn(g.ctx)
	}()
	return true
}

// Ticker is a handle to a periodic task spawned via TaskGroup.Every or EveryImmediate.
type Ticker struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Cancel signals the ticker to stop without waiting for an in-flight tick.
func (t *Ticker) Cancel() {
	if t != nil && t.cancel != nil {
		t.cancel()
	}
}

// Stop cancels the ticker and waits for its goroutine to exit.
func (t *Ticker) Stop() {
	if t == nil {
		return
	}
	if t.cancel != nil {
		t.cancel()
	}
	if t.done != nil {
		<-t.done
	}
}

// Every spawns a periodic task waiting interval before the first tick.
// Returning false from tick stops the ticker.
func (g *TaskGroup) Every(name string, interval time.Duration, tick func(ctx context.Context) bool) *Ticker {
	return g.spawnTicker(name, interval, false, tick)
}

// EveryImmediate spawns a periodic task that fires immediately and then every interval.
// Returning false from tick stops the ticker.
func (g *TaskGroup) EveryImmediate(name string, interval time.Duration, tick func(ctx context.Context) bool) *Ticker {
	return g.spawnTicker(name, interval, true, tick)
}

func (g *TaskGroup) spawnTicker(name string, interval time.Duration, immediate bool, tick func(ctx context.Context) bool) *Ticker {
	if interval <= 0 {
		interval = time.Millisecond
	}
	tCtx, cancel := context.WithCancel(g.ctx)
	done := make(chan struct{})
	started := g.Go(name, func(_ context.Context) {
		defer close(done)
		if immediate {
			if tCtx.Err() != nil || !tick(tCtx) {
				return
			}
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-tCtx.Done():
				return
			case <-ticker.C:
				if tCtx.Err() != nil || !tick(tCtx) {
					return
				}
			}
		}
	})
	if !started {
		cancel()
		close(done)
	}
	return &Ticker{cancel: cancel, done: done}
}

// NotifyWake advances the monotonic wake counter and notifies all wake subscribers non-blockingly.
func (g *TaskGroup) NotifyWake() uint64 {
	seq := g.wakeSeq.Add(1)
	g.wakeMu.Lock()
	for ch := range g.wakeSubs {
		select {
		case ch <- seq:
		default:
			// Drop stale unread value and send latest seq.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- seq:
			default:
			}
		}
	}
	g.wakeMu.Unlock()
	return seq
}

// WakeCount returns the current monotonic wake sequence number.
func (g *TaskGroup) WakeCount() uint64 {
	return g.wakeSeq.Load()
}

// SubscribeWake returns a buffered channel receiving wake sequences and an unsubscribe function.
func (g *TaskGroup) SubscribeWake() (<-chan uint64, func()) {
	ch := make(chan uint64, 1)
	g.wakeMu.Lock()
	g.wakeSubs[ch] = struct{}{}
	g.wakeMu.Unlock()
	return ch, func() {
		g.wakeMu.Lock()
		delete(g.wakeSubs, ch)
		g.wakeMu.Unlock()
	}
}

// Shutdown cancels the root context, rejects new tasks, and waits up to grace for all tracked
// tasks to exit. Returns true if all tasks drained within grace.
func (g *TaskGroup) Shutdown(grace time.Duration) bool {
	g.closed.Store(true)
	g.cancel()

	done := make(chan struct{})
	go func() { //ward:allow bare-go
		g.wg.Wait()
		close(done)
	}()

	if grace <= 0 {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		slog.Warn("kit.core taskgroup shutdown timed out",
			slog.Int64("remaining", g.active.Load()),
			slog.Int64("timeout_ms", grace.Milliseconds()),
		)
		return false
	}
}
