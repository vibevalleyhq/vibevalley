package state

import (
	"context"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
)

// QuerySnapshot is an immutable point-in-time view of a React-Query-style SWR Query[T].
// Callers always render Data immediately when HasData is true, even while Fetching is true
// (stale-while-revalidate), avoiding blank flashes and UI-thread stalls.
type QuerySnapshot[T any] struct {
	Data      T
	HasData   bool
	Fetching  bool
	Error     string
	UpdatedAt time.Time
	Stale     bool
}

// QueryOptions configures optional cloning and staleness behavior for a Query[T].
type QueryOptions[T any] struct {
	// Clone defensively copies T on reads and writes (recommended for slices/maps).
	Clone func(T) T
	// StaleTime optionally marks cached data stale after this duration elapses.
	// Zero means cached data stays fresh until Invalidate() or force refetch.
	StaleTime time.Duration
	// Now overrides time.Now for deterministic tests.
	Now func() time.Time
}

// Query is a reusable, single-flight, stale-while-revalidate (SWR) reactive cache slot.
// It deduplicates concurrent fetches, protects newer optimistic/direct writes against late
// responses via a monotonic generation counter, and marshals Signal updates onto the UI thread.
type Query[T any] struct {
	mu        sync.Mutex
	data      T
	hasData   bool
	stale     bool
	fetching  bool
	errText   string
	updatedAt time.Time
	gen       uint64
	wait      chan struct{}

	clone     func(T) T
	staleTime time.Duration
	now       func() time.Time
	post      func(func())

	revSig      *myui.Signal[uint64]
	fetchingSig *myui.Signal[bool]
}

// NewQuery constructs a Query[T] that posts UI signal updates through postUI (nil runs inline).
func NewQuery[T any](postUI func(func()), opts ...QueryOptions[T]) *Query[T] {
	q := &Query[T]{
		post:        postUI,
		revSig:      myui.NewSignal[uint64](0),
		fetchingSig: myui.NewSignal(false),
	}
	if len(opts) > 0 {
		q.clone = opts[0].Clone
		q.staleTime = opts[0].StaleTime
		q.now = opts[0].Now
	}
	return q
}

func (q *Query[T]) setPostUI(fn func(func())) {
	if q == nil {
		return
	}
	q.mu.Lock()
	q.post = fn
	q.mu.Unlock()
}

func (q *Query[T]) copyValue(v T) T {
	if q.clone != nil {
		return q.clone(v)
	}
	return v
}

func (q *Query[T]) currentTime() time.Time {
	if q.now != nil {
		return q.now()
	}
	return time.Now()
}

func (q *Query[T]) isStaleLocked() bool {
	if !q.hasData || q.stale {
		return true
	}
	if q.staleTime > 0 && !q.updatedAt.IsZero() && q.currentTime().Sub(q.updatedAt) >= q.staleTime {
		return true
	}
	return false
}

// Rev returns the reactive revision signal bumped whenever data, fetching state, or error changes.
func (q *Query[T]) Rev() *myui.Signal[uint64] {
	if q == nil {
		return nil
	}
	return q.revSig
}

// FetchingSig returns the fine-grained reactive signal indicating whether a fetch is in flight.
func (q *Query[T]) FetchingSig() *myui.Signal[bool] {
	if q == nil {
		return nil
	}
	return q.fetchingSig
}

// Snapshot returns the current SWR state without triggering any network I/O.
func (q *Query[T]) Snapshot() QuerySnapshot[T] {
	if q == nil {
		return QuerySnapshot[T]{}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	var out T
	if q.hasData {
		out = q.copyValue(q.data)
	}
	return QuerySnapshot[T]{
		Data:      out,
		HasData:   q.hasData,
		Fetching:  q.fetching,
		Error:     q.errText,
		UpdatedAt: q.updatedAt,
		Stale:     q.isStaleLocked(),
	}
}

// Peek returns the cached data immediately without triggering any fetch.
func (q *Query[T]) Peek() (T, bool) {
	if q == nil {
		var zero T
		return zero, false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.hasData {
		var zero T
		return zero, false
	}
	return q.copyValue(q.data), true
}

// IsFetching reports whether a fetch is currently in flight.
func (q *Query[T]) IsFetching() bool {
	if q == nil {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.fetching
}

// Invalidate marks the cached value stale while preserving Data for stale-while-revalidate rendering.
func (q *Query[T]) Invalidate() {
	if q == nil {
		return
	}
	q.mu.Lock()
	q.stale = true
	q.mu.Unlock()
}

// SetData writes a fresh value into the cache, superseding any older in-flight fetch.
func (q *Query[T]) SetData(data T) {
	if q == nil {
		return
	}
	cp := q.copyValue(data)
	q.mu.Lock()
	q.gen++
	q.data = cp
	q.hasData = true
	q.stale = false
	q.errText = ""
	q.updatedAt = q.currentTime()
	post := q.post
	q.mu.Unlock()
	q.notify(post, nil)
}

// UpdateData atomically transforms the cached value and bumps Rev when changed is true.
func (q *Query[T]) UpdateData(fn func(cur T, hasData bool) (next T, changed bool)) {
	if q == nil || fn == nil {
		return
	}
	q.mu.Lock()
	var cur T
	if q.hasData {
		cur = q.copyValue(q.data)
	}
	next, changed := fn(cur, q.hasData)
	if !changed {
		q.mu.Unlock()
		return
	}
	q.gen++
	q.data = q.copyValue(next)
	q.hasData = true
	q.errText = ""
	q.updatedAt = q.currentTime()
	post := q.post
	q.mu.Unlock()
	q.notify(post, nil)
}

// Load returns fresh cached data immediately or executes a single-flight fetch.
// When force is true, a fresh fetch runs even if cached data is not stale; concurrent callers
// coalesce onto the active in-flight fetch. On error, prior cached data is preserved (SWR).
func (q *Query[T]) Load(ctx context.Context, force bool, fetch func(context.Context) (T, error)) (T, error) {
	var zero T
	if q == nil || fetch == nil {
		return zero, nil
	}
	for {
		q.mu.Lock()
		if !force && !q.isStaleLocked() {
			out := q.copyValue(q.data)
			q.mu.Unlock()
			return out, nil
		}
		if q.wait != nil {
			ch := q.wait
			q.mu.Unlock()
			select {
			case <-ch:
				// The in-flight fetch just settled; reuse its fresh result on the next check.
				force = false
				continue
			case <-ctx.Done():
				return zero, ctx.Err()
			}
		}
		ch := make(chan struct{})
		q.wait = ch
		q.fetching = true
		q.gen++
		myGen := q.gen
		post := q.post
		q.mu.Unlock()

		fetchingTrue := true
		q.notify(post, &fetchingTrue)

		val, err := fetch(ctx)

		q.mu.Lock()
		superseded := q.gen != myGen
		if err == nil && !superseded {
			q.data = q.copyValue(val)
			q.hasData = true
			q.stale = false
			q.errText = ""
			q.updatedAt = q.currentTime()
		} else if err != nil && !superseded {
			// Preserve existing cached Data (stale-while-revalidate) while surfacing the error.
			q.errText = err.Error()
		}
		var out T
		if q.hasData {
			out = q.copyValue(q.data)
		}
		q.fetching = false
		q.wait = nil
		post = q.post
		close(ch)
		q.mu.Unlock()

		fetchingFalse := false
		q.notify(post, &fetchingFalse)

		if err != nil {
			return out, err
		}
		return out, nil
	}
}

func (q *Query[T]) notify(post func(func()), fetching *bool) {
	update := func() {
		if fetching != nil && q.fetchingSig != nil && q.fetchingSig.Peek() != *fetching {
			q.fetchingSig.Set(*fetching)
		}
		if q.revSig != nil {
			q.revSig.Set(q.revSig.Peek() + 1)
		}
	}
	if post != nil {
		post(update)
		return
	}
	update()
}
