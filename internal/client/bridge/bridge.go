package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// Mode selects whether the desktop client connects to an embedded in-process server or a remote HTTP/SSE gate.
type Mode string

const (
	ModeEmbedded Mode = "embedded"
	ModeRemote   Mode = "remote"
)

// ConnectionStatus reports the current bridge lifecycle phase (driving OpeningView & connection banners).
type ConnectionStatus string

const (
	ConnBooting      ConnectionStatus = "booting"
	ConnReady        ConnectionStatus = "ready"
	ConnReconnecting ConnectionStatus = "reconnecting"
	ConnFailed       ConnectionStatus = "failed"
)

// CallReply carries the decoded response payload and server sequence watermark for an RPC call.
type CallReply struct {
	Seq     int64
	Payload json.RawMessage
}

// InProcTransport is the zero-serialization in-process interface implemented by internal/server/gateway/inproc.
type InProcTransport interface {
	Call(ctx context.Context, op string, body json.RawMessage) (CallReply, error)
	SnapshotBundle() protocol.SliceBundle
	SubscribeSlices(onUpdate func(mask protocol.SliceMask, bundle protocol.SliceBundle)) (unsubscribe func())
}

// Bridge is the desktop client's single reactive state & RPC gateway.
// Its 6 slice readers use lock-free atomic.Pointer loads (< 2ns, zero allocation) so the 120fps
// mygo/ui render loop never blocks on network/server locks or JSON decoding.
type Bridge struct {
	board    atomic.Pointer[protocol.BoardSlice]
	sessions atomic.Pointer[protocol.SessionsSlice]
	collab   atomic.Pointer[protocol.CollabSlice]
	inbox    atomic.Pointer[protocol.InboxSlice]
	ops      atomic.Pointer[protocol.OpsSlice]
	farm     atomic.Pointer[protocol.FarmFrame]

	optimistic *OptimisticTracker

	mu          sync.RWMutex
	mode        Mode
	status      ConnectionStatus
	lastErr     string
	remoteURL   string
	inproc      InProcTransport
	unsub       func()
	remote      *RemoteTransport
	onWake      func()
	onWakeSlice func(mask protocol.SliceMask)
	epoch       atomic.Uint64
}

// SetOnWakeSlice registers a slice-aware wakeup callback that receives the exact SliceMask
// updated on each ApplyBundle/CallOptimistic (or SliceMaskEmpty on status/connection changes).
// When set, it takes precedence over the legacy zero-arg onWake callback.
func (b *Bridge) SetOnWakeSlice(fn func(mask protocol.SliceMask)) {
	b.mu.Lock()
	b.onWakeSlice = fn
	b.mu.Unlock()
}

// NewBridge initializes a Bridge in booting state with empty initialized slices.
func NewBridge(onWake func()) *Bridge {
	b := &Bridge{
		optimistic: NewOptimisticTracker(),
		mode:       ModeEmbedded,
		status:     ConnBooting,
		onWake:     onWake,
	}
	b.board.Store(&protocol.BoardSlice{})
	b.sessions.Store(&protocol.SessionsSlice{})
	b.collab.Store(&protocol.CollabSlice{})
	b.inbox.Store(&protocol.InboxSlice{})
	b.ops.Store(&protocol.OpsSlice{})
	b.farm.Store(&protocol.FarmFrame{})
	return b
}

// --- Lock-free 6-slice getters for 120fps UI render loop ---

func (b *Bridge) Board() *protocol.BoardSlice       { return b.board.Load() }
func (b *Bridge) Sessions() *protocol.SessionsSlice { return b.sessions.Load() }
func (b *Bridge) Collab() *protocol.CollabSlice     { return b.collab.Load() }
func (b *Bridge) Inbox() *protocol.InboxSlice       { return b.inbox.Load() }
func (b *Bridge) Ops() *protocol.OpsSlice           { return b.ops.Load() }
func (b *Bridge) Farm() *protocol.FarmFrame         { return b.farm.Load() }

// Epoch returns a monotonic counter bumped whenever any slice or connection status changes.
func (b *Bridge) Epoch() uint64 { return b.epoch.Load() }

// Optimistic returns the bridge's RequestKey optimistic intent tracker.
func (b *Bridge) Optimistic() *OptimisticTracker { return b.optimistic }

// Mode returns the active connection mode.
func (b *Bridge) Mode() Mode {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.mode
}

// Status returns the current connection status and optional last error message.
func (b *Bridge) Status() (ConnectionStatus, string) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.status, b.lastErr
}

// RemoteURL returns the active remote server URL when in ModeRemote.
func (b *Bridge) RemoteURL() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.remoteURL
}

// SetStatus updates connection status and wakes the UI.
func (b *Bridge) SetStatus(status ConnectionStatus, errMsg string) {
	b.mu.Lock()
	b.status = status
	b.lastErr = errMsg
	b.mu.Unlock()
	b.bumpAndWake(protocol.SliceMaskEmpty)
}

// ApplyBundle atomically publishes all slices named in mask and reconciles optimistic intents.
func (b *Bridge) ApplyBundle(mask protocol.SliceMask, bundle protocol.SliceBundle) {
	if mask == protocol.SliceMaskEmpty {
		mask = protocol.SliceMaskAll
	}
	if mask.Contains(protocol.SliceKindBoard) {
		v := bundle.Board
		b.board.Store(&v)
		b.optimistic.Reconcile(protocol.SliceKindBoard, v.Seq)
	}
	if mask.Contains(protocol.SliceKindSessions) {
		v := bundle.Sessions
		b.sessions.Store(&v)
		b.optimistic.Reconcile(protocol.SliceKindSessions, v.Seq)
	}
	if mask.Contains(protocol.SliceKindCollab) {
		v := bundle.Collab
		b.collab.Store(&v)
		b.optimistic.Reconcile(protocol.SliceKindCollab, v.Seq)
	}
	if mask.Contains(protocol.SliceKindInbox) {
		v := bundle.Inbox
		b.inbox.Store(&v)
		b.optimistic.Reconcile(protocol.SliceKindInbox, v.Seq)
	}
	if mask.Contains(protocol.SliceKindOps) {
		v := bundle.Ops
		b.ops.Store(&v)
		b.optimistic.Reconcile(protocol.SliceKindOps, v.Seq)
	}
	if mask.Contains(protocol.SliceKindFarm) {
		v := bundle.Farm
		b.farm.Store(&v)
		b.optimistic.Reconcile(protocol.SliceKindFarm, v.Seq)
	}
	b.bumpAndWake(mask)
}

// AttachEmbedded switches the bridge into ModeEmbedded with zero-serialization slice updates.
func (b *Bridge) AttachEmbedded(transport InProcTransport) error {
	if transport == nil {
		return errors.New("bridge: nil embedded transport")
	}
	b.detachLocked()

	bundle := transport.SnapshotBundle()
	b.ApplyBundle(protocol.SliceMaskAll, bundle)

	unsub := transport.SubscribeSlices(func(mask protocol.SliceMask, next protocol.SliceBundle) {
		b.ApplyBundle(mask, next)
	})

	b.mu.Lock()
	b.mode = ModeEmbedded
	b.inproc = transport
	b.unsub = unsub
	b.remoteURL = ""
	b.status = ConnReady
	b.lastErr = ""
	b.mu.Unlock()
	b.bumpAndWake(protocol.SliceMaskEmpty)
	return nil
}

// AttachRemote hot-switches the bridge into ModeRemote over HTTP /api/v1 + SSE Last-Event-ID.
func (b *Bridge) AttachRemote(ctx context.Context, baseURL, bearerToken string) error {
	rt, err := NewRemoteTransport(baseURL, bearerToken)
	if err != nil {
		b.SetStatus(ConnFailed, err.Error())
		return err
	}
	b.detachLocked()

	b.mu.Lock()
	b.mode = ModeRemote
	b.remote = rt
	b.remoteURL = rt.BaseURL()
	b.status = ConnReconnecting
	b.lastErr = ""
	b.mu.Unlock()
	b.bumpAndWake(protocol.SliceMaskEmpty)

	// Perform initial snapshot hydration and start SSE watch via TaskGroup.
	if err := rt.HydrateAll(ctx, b); err != nil {
		b.SetStatus(ConnFailed, err.Error())
		return err
	}
	b.SetStatus(ConnReady, "")
	rt.StartSSE(ctx, b)
	return nil
}

// Call invokes a typed VibeValley RPC endpoint over the active transport (in-process or HTTP).
func (b *Bridge) Call(ctx context.Context, op string, reqPayload any) (CallReply, error) {
	var raw json.RawMessage
	if reqPayload != nil {
		if existing, ok := reqPayload.(json.RawMessage); ok {
			raw = existing
		} else {
			enc, err := json.Marshal(reqPayload)
			if err != nil {
				return CallReply{}, err
			}
			raw = enc
		}
	}

	b.mu.RLock()
	mode := b.mode
	inproc := b.inproc
	rt := b.remote
	b.mu.RUnlock()

	if mode == ModeEmbedded {
		if inproc == nil {
			return CallReply{}, errors.New("bridge: embedded server not ready")
		}
		return inproc.Call(ctx, op, raw)
	}
	if rt == nil {
		return CallReply{}, errors.New("bridge: remote transport not connected")
	}
	return rt.Call(ctx, op, raw)
}

// CallOptimistic registers an optimistic intent under requestKey, invokes op, and marks the
// intent to settle only once targetSlice reaches reply.Seq (or clears it immediately on error).
func (b *Bridge) CallOptimistic(ctx context.Context, slice protocol.SliceKind, requestKey, label string, op string, reqPayload any) (CallReply, error) {
	b.optimistic.Register(OptimisticIntent{
		RequestKey: requestKey,
		Slice:      slice,
		Label:      label,
	})
	sliceMask := protocol.SliceMaskFor(slice)
	b.bumpAndWake(sliceMask)

	reply, err := b.Call(ctx, op, reqPayload)
	if err != nil {
		b.optimistic.Fail(requestKey)
		b.bumpAndWake(sliceMask)
		return CallReply{}, err
	}
	b.optimistic.AckReply(requestKey, reply.Seq, b.currentSliceSeq(slice))
	b.bumpAndWake(sliceMask)
	return reply, nil
}

// Close detaches subscriptions and stops background SSE loops.
func (b *Bridge) Close() {
	b.detachLocked()
}

func (b *Bridge) detachLocked() {
	b.mu.Lock()
	unsub := b.unsub
	rt := b.remote
	b.unsub = nil
	b.inproc = nil
	b.remote = nil
	b.mu.Unlock()

	if unsub != nil {
		unsub()
	}
	if rt != nil {
		rt.Close()
	}
}

func (b *Bridge) currentSliceSeq(kind protocol.SliceKind) int64 {
	switch kind {
	case protocol.SliceKindBoard:
		return b.Board().Seq
	case protocol.SliceKindSessions:
		return b.Sessions().Seq
	case protocol.SliceKindCollab:
		return b.Collab().Seq
	case protocol.SliceKindInbox:
		return b.Inbox().Seq
	case protocol.SliceKindOps:
		return b.Ops().Seq
	case protocol.SliceKindFarm:
		return b.Farm().Seq
	default:
		return 0
	}
}

func (b *Bridge) bumpAndWake(mask protocol.SliceMask) {
	b.epoch.Add(1)
	b.mu.RLock()
	wakeSlice := b.onWakeSlice
	wake := b.onWake
	b.mu.RUnlock()
	if wakeSlice != nil {
		wakeSlice(mask)
		return
	}
	if wake != nil {
		wake()
	}
}

// CallJSON invokes op on b with reqPayload and decodes the JSON response payload into Resp.
func CallJSON[Resp any](ctx context.Context, b *Bridge, op string, reqPayload any) (Resp, error) {
	var zero Resp
	if b == nil {
		return zero, errors.New("bridge: nil bridge")
	}
	reply, err := b.Call(ctx, op, reqPayload)
	if err != nil {
		return zero, err
	}
	if len(reply.Payload) == 0 {
		return zero, nil
	}
	var out Resp
	if err := json.Unmarshal(reply.Payload, &out); err != nil {
		return zero, fmt.Errorf("bridge: decode %s response: %w", op, err)
	}
	return out, nil
}

// CallEndpoint invokes a typed protocol.EndpointId on b and decodes the JSON response payload into Resp.
func CallEndpoint[Resp any](ctx context.Context, b *Bridge, ep protocol.EndpointId, reqPayload any) (Resp, error) {
	return CallJSON[Resp](ctx, b, ep.Op(), reqPayload)
}

// DirectInProcTransport is an optional fast-path interface implemented by in-process
// transports to bypass JSON marshal/unmarshal on typed desktop RPC calls.
type DirectInProcTransport interface {
	CallDirect(ctx context.Context, op string, req any) (resp any, seq int64, handled bool, err error)
}

// SessionEventWakeTransport is an optional interface implemented by in-process transports
// to deliver coalesced push wakeups when a session's streaming events update.
type SessionEventWakeTransport interface {
	SubscribeSessionEvents(sessionID string) (<-chan struct{}, func(), bool)
}

// CallTyped executes a typed RPC call over b. In ModeEmbedded with a DirectInProcTransport,
// hot endpoints return Resp directly in-process with zero JSON serialization; remote mode and
// non-fast-path endpoints transparently fall back to Bridge.Call + json.Unmarshal.
func CallTyped[Resp any](ctx context.Context, b *Bridge, op string, req any) (Resp, int64, error) {
	var zero Resp
	if b == nil {
		return zero, 0, errors.New("bridge: nil bridge")
	}

	b.mu.RLock()
	mode := b.mode
	inproc := b.inproc
	b.mu.RUnlock()

	if mode == ModeEmbedded {
		if dt, ok := inproc.(DirectInProcTransport); ok {
			resp, seq, handled, err := dt.CallDirect(ctx, op, req)
			if handled {
				if err != nil {
					return zero, seq, err
				}
				if resp == nil {
					return zero, seq, nil
				}
				if typed, ok := resp.(Resp); ok {
					return typed, seq, nil
				}
			}
		}
	}

	reply, err := b.Call(ctx, op, req)
	if err != nil {
		return zero, 0, err
	}
	trimmed := bytes.TrimSpace(reply.Payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return zero, reply.Seq, nil
	}
	var out Resp
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return zero, reply.Seq, err
	}
	return out, reply.Seq, nil
}

// SubscribeSessionEvents subscribes to push wakeups for sessionID when running in embedded mode.
// Returns (nil, nil, false) in remote mode or when unsupported.
func (b *Bridge) SubscribeSessionEvents(sessionID string) (<-chan struct{}, func(), bool) {
	if b == nil || sessionID == "" {
		return nil, nil, false
	}
	b.mu.RLock()
	mode := b.mode
	inproc := b.inproc
	b.mu.RUnlock()
	if mode != ModeEmbedded || inproc == nil {
		return nil, nil, false
	}
	wt, ok := inproc.(SessionEventWakeTransport)
	if !ok {
		return nil, nil, false
	}
	return wt.SubscribeSessionEvents(sessionID)
}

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
