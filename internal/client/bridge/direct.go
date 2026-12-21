package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
)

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

// callTyped executes a typed RPC call over b. In ModeEmbedded with a DirectInProcTransport,
// hot endpoints return Resp directly in-process with zero JSON serialization; remote mode and
// non-fast-path endpoints transparently fall back to Bridge.CallRaw + json.Unmarshal.
func callTyped[Resp any](ctx context.Context, b *Bridge, op string, req any) (Resp, int64, error) {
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

	reply, err := b.CallRaw(ctx, op, req)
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
