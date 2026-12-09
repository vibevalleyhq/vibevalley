package gateway

import (
	"bytes"
	"context"
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
)

// InProcBridge wraps a Server for zero-serialization in-process desktop UI integration.
// Slice reads load lock-free atomic.Pointer snapshots directly from StateFeed.
type InProcBridge struct {
	server Server
}

// NewInProcBridge creates an InProcBridge bound to server.
func NewInProcBridge(server Server) *InProcBridge {
	return &InProcBridge{server: server}
}

// Feed returns the underlying lock-free StateFeed (or nil if uninitialized).
func (b *InProcBridge) Feed() *feed.StateFeed {
	if b == nil || b.server == nil {
		return nil
	}
	return b.server.Feed()
}

// Board returns the latest immutable BoardSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Board() *feed.SliceSnapshot[protocol.BoardSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Board().Load()
}

// Sessions returns the latest immutable SessionsSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Sessions() *feed.SliceSnapshot[protocol.SessionsSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Sessions().Load()
}

// Collab returns the latest immutable CollabSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Collab() *feed.SliceSnapshot[protocol.CollabSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Collab().Load()
}

// Inbox returns the latest immutable InboxSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Inbox() *feed.SliceSnapshot[protocol.InboxSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Inbox().Load()
}

// Ops returns the latest immutable OpsSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Ops() *feed.SliceSnapshot[protocol.OpsSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Ops().Load()
}

// Farm returns the latest immutable FarmSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Farm() *feed.SliceSnapshot[protocol.FarmSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Farm().Load()
}

// SubscribeSlice subscribes to coalesced wake notifications for a specific StateFeed slice.
func (b *InProcBridge) SubscribeSlice(kind protocol.SliceKind) (<-chan struct{}, func(), bool) {
	f := b.Feed()
	if f == nil {
		return nil, nil, false
	}
	return f.SubscribeKind(kind)
}

// SubscribeSessionEvents subscribes to coalesced push wakeups for a streaming session.
func (b *InProcBridge) SubscribeSessionEvents(sessionID string) (<-chan struct{}, func(), bool) {
	f := b.Feed()
	if f == nil {
		return nil, nil, false
	}
	return f.SubscribeSessionEvents(sessionID)
}

// CallDirect invokes op as the authenticated local owner using the zero-serialization fast path
// when supported by the underlying server.
func (b *InProcBridge) CallDirect(ctx context.Context, op string, req any) (any, *protocol.ApiError, bool) {
	return b.CallDirectWith(ctx, LocalOwnerContext(), op, req)
}

// CallDirectWith invokes op with an explicit CallerContext using the zero-serialization fast path
// when supported by the underlying server.
func (b *InProcBridge) CallDirectWith(ctx context.Context, caller CallerContext, op string, req any) (any, *protocol.ApiError, bool) {
	if b == nil || b.server == nil {
		return nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "server unavailable"), true
	}
	direct, ok := b.server.(DirectCallServer)
	if !ok {
		return nil, nil, false
	}
	return direct.CallDirect(ctx, caller, op, req)
}

// Call invokes op as the authenticated local owner.
func (b *InProcBridge) Call(ctx context.Context, op string, payload json.RawMessage) protocol.Envelope {
	return b.CallWith(ctx, LocalOwnerContext(), op, payload)
}

// CallWith invokes op using an explicit CallerContext.
func (b *InProcBridge) CallWith(ctx context.Context, caller CallerContext, op string, payload json.RawMessage) protocol.Envelope {
	if b == nil || b.server == nil {
		return protocol.EnvelopeFailure(protocol.NewApiError(protocol.BizCodeServiceUnavailable, "server unavailable"))
	}
	return b.server.Call(ctx, caller, op, payload)
}

// Subscribe opens a server subscription stream as the authenticated local owner.
func (b *InProcBridge) Subscribe(ctx context.Context, name string, payload json.RawMessage) (<-chan LiveEvent, func(), *protocol.ApiError) {
	if b == nil || b.server == nil {
		return nil, nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "server unavailable")
	}
	return b.server.Subscribe(ctx, LocalOwnerContext(), name, payload)
}

// InvokeTyped invokes op on b as local owner, preferring the zero-serialization DirectCallServer
// path when supported and falling back to JSON marshal/unmarshal otherwise.
func InvokeTyped[Req, Resp any](ctx context.Context, b *InProcBridge, op string, req Req) (Resp, *protocol.ApiError) {
	var zero Resp
	if resp, apiErr, handled := b.CallDirect(ctx, op, req); handled {
		if apiErr != nil {
			return zero, apiErr
		}
		if resp == nil {
			return zero, nil
		}
		if typed, ok := resp.(Resp); ok {
			return typed, nil
		}
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return zero, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	env := b.Call(ctx, op, raw)
	if env.BizCode != 0 {
		return zero, env.ApiErr()
	}
	trimmed := bytes.TrimSpace(env.Data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return zero, nil
	}
	var resp Resp
	if err := json.Unmarshal(trimmed, &resp); err != nil {
		return zero, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return resp, nil
}
