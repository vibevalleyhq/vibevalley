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

type subscriber[T any] struct {
	ch     chan T
	closed bool
}

func closeSubscribers[T any](m map[*subscriber[T]]struct{}) {
	for sub := range m {
		if !sub.closed {
			sub.closed = true
			close(sub.ch)
		}
		delete(m, sub)
	}
}

// liveHub coordinates document/task wake channels, commit stats, and clock for Store.
// Lock ordering rule: Store.mu MUST always be acquired BEFORE liveHub.mu.
type liveHub struct {
	mu      sync.Mutex
	docs    map[*subscriber[DocumentEvent]]struct{}
	tasks   map[*subscriber[struct{}]]struct{}
	stats   CommitStats
	closed  atomic.Bool
	clockFn func() int64
}

func newLiveHub(clock func() int64) *liveHub {
	if clock == nil {
		clock = NowMS
	}
	return &liveHub{
		docs:    make(map[*subscriber[DocumentEvent]]struct{}),
		tasks:   make(map[*subscriber[struct{}]]struct{}),
		clockFn: clock,
	}
}

func (h *liveHub) NowMS() int64   { return h.clockFn() }
func (h *liveHub) IsClosed() bool { return h.closed.Load() }

func (h *liveHub) MarkClosed() {
	h.closed.Store(true)
	h.mu.Lock()
	defer h.mu.Unlock()
	closeSubscribers(h.docs)
	closeSubscribers(h.tasks)
}

func subscribeHub[T any](h *liveHub, m map[*subscriber[T]]struct{}, buf int) (<-chan T, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.IsClosed() {
		return nil, nil, NewError(ErrClosed, "")
	}
	sub := &subscriber[T]{ch: make(chan T, buf)}
	m[sub] = struct{}{}
	return sub.ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := m[sub]; ok {
			delete(m, sub)
			if !sub.closed {
				sub.closed = true
				close(sub.ch)
			}
		}
	}, nil
}

func (h *liveHub) SubscribeDocuments() (<-chan DocumentEvent, func(), error) {
	return subscribeHub(h, h.docs, 4096)
}

func (h *liveHub) SubscribeTasks() (<-chan struct{}, func(), error) {
	return subscribeHub(h, h.tasks, 1)
}

func (h *liveHub) RecordRequest() {
	h.mu.Lock()
	h.stats.Requests++
	h.mu.Unlock()
}

func (h *liveHub) RecordFailure() {
	h.mu.Lock()
	h.stats.FailedOps++
	h.mu.Unlock()
}

func (h *liveHub) RecordCommitAndPublish(events []DocumentEvent, tasksChanged bool) {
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

func (h *liveHub) Stats() CommitStats {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stats
}
