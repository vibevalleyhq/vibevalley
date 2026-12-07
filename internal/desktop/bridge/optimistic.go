package bridge

import (
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// OptimisticIntent tracks one in-flight client write waiting for its server projection watermark.
type OptimisticIntent struct {
	RequestKey string
	Slice      protocol.SliceKind
	Label      string
	ReplySeq   int64
	HasReply   bool
}

// OptimisticTracker holds pending optimistic UI intents and settles them strictly when
// slice.Seq >= reply.Seq, preventing UI flicker/bounceback between RPC reply and slice arrival.
type OptimisticTracker struct {
	mu      sync.Mutex
	intents map[string]OptimisticIntent
}

// NewOptimisticTracker creates an empty OptimisticTracker.
func NewOptimisticTracker() *OptimisticTracker {
	return &OptimisticTracker{
		intents: make(map[string]OptimisticIntent),
	}
}

// Register records a new optimistic intent keyed by RequestKey.
func (t *OptimisticTracker) Register(intent OptimisticIntent) {
	if intent.RequestKey == "" {
		return
	}
	t.mu.Lock()
	t.intents[intent.RequestKey] = intent
	t.mu.Unlock()
}

// AckReply attaches replySeq to requestKey and immediately settles it if currentSliceSeq >= replySeq.
func (t *OptimisticTracker) AckReply(requestKey string, replySeq, currentSliceSeq int64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	it, ok := t.intents[requestKey]
	if !ok {
		return false
	}
	if replySeq > 0 && currentSliceSeq >= replySeq {
		delete(t.intents, requestKey)
		return true
	}
	it.ReplySeq = replySeq
	it.HasReply = true
	t.intents[requestKey] = it
	return false
}

// Reconcile settles all acknowledged intents on slice whose ReplySeq <= currentSeq.
func (t *OptimisticTracker) Reconcile(slice protocol.SliceKind, currentSeq int64) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	settled := 0
	for k, it := range t.intents {
		if it.Slice == slice && it.HasReply && currentSeq >= it.ReplySeq {
			delete(t.intents, k)
			settled++
		}
	}
	return settled
}

// Fail removes a failed optimistic intent immediately so UI reverts cleanly.
func (t *OptimisticTracker) Fail(requestKey string) {
	t.mu.Lock()
	delete(t.intents, requestKey)
	t.mu.Unlock()
}

// HasPending reports whether requestKey is still awaiting slice settlement.
func (t *OptimisticTracker) HasPending(requestKey string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.intents[requestKey]
	return ok
}

// PendingForSlice returns all active optimistic intents for a given slice.
func (t *OptimisticTracker) PendingForSlice(slice protocol.SliceKind) []OptimisticIntent {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]OptimisticIntent, 0)
	for _, it := range t.intents {
		if it.Slice == slice {
			out = append(out, it)
		}
	}
	return out
}

// Count returns total pending optimistic intents across all slices.
func (t *OptimisticTracker) Count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.intents)
}
