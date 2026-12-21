// Package bridge is Layer 2 of VibeValley's native desktop client (platform <- bridge <- shell <- views).
// It provides lock-free atomic.Pointer reads of all 6 StateFeed slices, dual Mode::Embedded (zero-serialization
// in-process Go calls) & Mode::Remote (HTTP /api/v1 + SSE Last-Event-ID + Bearer) transport hot-switching,
// and optimistic intent reconciliation (settling only once slice.Seq >= reply.Seq).
package bridge

import (
	"context"
	"encoding/json"
	"errors"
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

// CallRaw invokes an untyped VibeValley RPC endpoint over the active transport (in-process or HTTP).
// Prefer the compile-time typed generic Bridge.Call(ctx, protocol.Op..., req) for new callers.
func (b *Bridge) CallRaw(ctx context.Context, op string, reqPayload any) (CallReply, error) {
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

	reply, err := b.CallRaw(ctx, op, reqPayload)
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
