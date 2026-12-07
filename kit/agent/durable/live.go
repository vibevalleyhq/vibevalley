package durable

import (
	"log/slog"
	"sync"
	"sync/atomic"
)

type docKey struct {
	scopeKind string
	scopeID   string
	docKind   string
}

type docSubscriber struct {
	ch     chan DocumentEvent
	closed bool
}

type taskSubscriber struct {
	ch     chan struct{}
	closed bool
}

// LiveHub coordinates document/task wake channels, commit stats, and clock for storage backends.
//
// Lock ordering rule: whenever a backend storage lock and LiveHub.mu are both acquired,
// the backend storage lock MUST always be acquired BEFORE LiveHub.mu.
type LiveHub struct {
	mu      sync.Mutex
	docs    map[*docSubscriber]struct{}
	tasks   map[*taskSubscriber]struct{}
	stats   CommitStats
	closed  atomic.Bool
	clockFn func() int64
}

// NewLiveHub creates a LiveHub using clock (or NowMS if clock is nil).
func NewLiveHub(clock func() int64) *LiveHub {
	if clock == nil {
		clock = NowMS
	}
	return &LiveHub{
		docs:    make(map[*docSubscriber]struct{}),
		tasks:   make(map[*taskSubscriber]struct{}),
		clockFn: clock,
	}
}

// NowMS returns the current timestamp in milliseconds from the configured clock.
func (h *LiveHub) NowMS() int64 {
	return h.clockFn()
}

// IsClosed reports whether the hub has been marked closed.
func (h *LiveHub) IsClosed() bool {
	return h.closed.Load()
}

// MarkClosed marks the hub closed and closes all active subscriber channels.
func (h *LiveHub) MarkClosed() {
	h.closed.Store(true)
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.docs {
		if !sub.closed {
			sub.closed = true
			close(sub.ch)
		}
		delete(h.docs, sub)
	}
	for sub := range h.tasks {
		if !sub.closed {
			sub.closed = true
			close(sub.ch)
		}
		delete(h.tasks, sub)
	}
}

// SubscribeDocuments subscribes to committed DocumentEvents.
// Returns the event channel, an idempotent unsubscribe function, or ErrClosed if closed.
func (h *LiveHub) SubscribeDocuments() (<-chan DocumentEvent, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.IsClosed() {
		return nil, nil, NewError(ErrClosed, "")
	}
	sub := &docSubscriber{ch: make(chan DocumentEvent, 4096)}
	h.docs[sub] = struct{}{}
	unsub := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.docs[sub]; ok {
			delete(h.docs, sub)
			if !sub.closed {
				sub.closed = true
				close(sub.ch)
			}
		}
	}
	return sub.ch, unsub, nil
}

// SubscribeTasks subscribes to coalesced task/signal wake hints (buffer 1).
// Returns the wake channel, an idempotent unsubscribe function, or ErrClosed if closed.
func (h *LiveHub) SubscribeTasks() (<-chan struct{}, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.IsClosed() {
		return nil, nil, NewError(ErrClosed, "")
	}
	sub := &taskSubscriber{ch: make(chan struct{}, 1)}
	h.tasks[sub] = struct{}{}
	unsub := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.tasks[sub]; ok {
			delete(h.tasks, sub)
			if !sub.closed {
				sub.closed = true
				close(sub.ch)
			}
		}
	}
	return sub.ch, unsub, nil
}

// RecordRequest increments the total write transaction request counter.
func (h *LiveHub) RecordRequest() {
	h.mu.Lock()
	h.stats.Requests++
	h.mu.Unlock()
}

// RecordFailure increments the failed write transaction counter.
func (h *LiveHub) RecordFailure() {
	h.mu.Lock()
	h.stats.FailedOps++
	h.mu.Unlock()
}

// RecordCommitAndPublish updates commit stats and publishes document events and task wake hints.
func (h *LiveHub) RecordCommitAndPublish(events []DocumentEvent, tasksChanged bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stats.Batches++
	h.stats.CommittedOps++
	for _, ev := range events {
		for sub := range h.docs {
			if sub.closed {
				continue
			}
			select {
			case sub.ch <- ev:
			default:
				slog.Warn("durable live document subscriber buffer full, dropping event",
					slog.String("scopeKind", ev.Document.ScopeKind),
					slog.String("scopeId", ev.Document.ScopeID),
					slog.String("docKind", ev.Document.DocKind),
				)
			}
		}
	}
	if tasksChanged {
		for sub := range h.tasks {
			if sub.closed {
				continue
			}
			select {
			case sub.ch <- struct{}{}:
			default:
			}
		}
	}
}

// Stats returns a snapshot of commit statistics.
func (h *LiveHub) Stats() CommitStats {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stats
}
