package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

// GatewayAdapter bridges internal/server/gateway.InProcBridge into internal/desktop/bridge.InProcTransport
// with zero HTTP overhead and zero JSON decoding on the 6 StateFeed slice reads.
type GatewayAdapter struct {
	inproc *gateway.InProcBridge
}

// NewGatewayAdapter wraps an in-process server gateway bridge for Mode::Embedded desktop execution.
func NewGatewayAdapter(inproc *gateway.InProcBridge) *GatewayAdapter {
	return &GatewayAdapter{inproc: inproc}
}

// Call executes an RPC op directly in-process as the authenticated local owner.
func (a *GatewayAdapter) Call(ctx context.Context, op string, body json.RawMessage) (bridge.CallReply, error) {
	if a == nil || a.inproc == nil {
		return bridge.CallReply{}, errors.New("gateway adapter: inproc bridge unavailable")
	}
	env := a.inproc.Call(ctx, op, body)
	if env.BizCode != 0 {
		return bridge.CallReply{}, fmt.Errorf("rpc %s failed (code %d): %s", op, env.BizCode, env.Message)
	}
	var seq int64
	if f := a.inproc.Feed(); f != nil {
		seq = f.Seq()
	}
	return bridge.CallReply{
		Seq:     seq,
		Payload: env.Data,
	}, nil
}

// CallDirect executes hot typed RPC ops directly in-process without JSON marshal/unmarshal.
func (a *GatewayAdapter) CallDirect(ctx context.Context, op string, req any) (any, int64, bool, error) {
	if a == nil || a.inproc == nil {
		return nil, 0, true, errors.New("gateway adapter: inproc bridge unavailable")
	}
	resp, apiErr, handled := a.inproc.CallDirect(ctx, op, req)
	if !handled {
		return nil, 0, false, nil
	}
	if apiErr != nil {
		return nil, 0, true, fmt.Errorf("rpc %s failed (code %d): %s", op, apiErr.BizCode, apiErr.Message)
	}
	var seq int64
	if f := a.inproc.Feed(); f != nil {
		seq = f.Seq()
	}
	return resp, seq, true, nil
}

// SubscribeSessionEvents subscribes to coalesced push wakeups for a streaming session.
func (a *GatewayAdapter) SubscribeSessionEvents(sessionID string) (<-chan struct{}, func(), bool) {
	if a == nil || a.inproc == nil {
		return nil, nil, false
	}
	return a.inproc.SubscribeSessionEvents(sessionID)
}

// SnapshotBundle reads all 6 orthogonal slices directly from StateFeed with zero serialization.
func (a *GatewayAdapter) SnapshotBundle() protocol.SliceBundle {
	if a == nil || a.inproc == nil {
		return protocol.SliceBundle{}
	}
	if f := a.inproc.Feed(); f != nil {
		return f.Bundle()
	}
	return protocol.SliceBundle{}
}

// SnapshotSlice reads only the single requested slice directly from StateFeed with zero serialization.
func (a *GatewayAdapter) SnapshotSlice(kind protocol.SliceKind) protocol.SliceBundle {
	if a == nil || a.inproc == nil {
		return protocol.SliceBundle{}
	}
	f := a.inproc.Feed()
	if f == nil {
		return protocol.SliceBundle{}
	}
	var out protocol.SliceBundle
	switch kind {
	case protocol.SliceKindBoard:
		if snap := f.Board().Load(); snap != nil {
			out.Board = snap.Data
		}
	case protocol.SliceKindSessions:
		if snap := f.Sessions().Load(); snap != nil {
			out.Sessions = snap.Data
		}
	case protocol.SliceKindCollab:
		if snap := f.Collab().Load(); snap != nil {
			out.Collab = snap.Data
		}
	case protocol.SliceKindInbox:
		if snap := f.Inbox().Load(); snap != nil {
			out.Inbox = snap.Data
		}
	case protocol.SliceKindOps:
		if snap := f.Ops().Load(); snap != nil {
			out.Ops = snap.Data
		}
	case protocol.SliceKindFarm:
		if snap := f.Farm().Load(); snap != nil {
			out.Farm = snap.Data
		}
	}
	return out
}

// SubscribeSlices forwards coalesced StateFeed wakeups across all 6 slice kinds to onUpdate,
// snapshotting only the updated slice instead of all 6 slices on every event.
func (a *GatewayAdapter) SubscribeSlices(onUpdate func(mask protocol.SliceMask, bundle protocol.SliceBundle)) func() {
	if a == nil || a.inproc == nil || onUpdate == nil {
		return func() {}
	}
	kinds := []protocol.SliceKind{
		protocol.SliceKindBoard,
		protocol.SliceKindSessions,
		protocol.SliceKindCollab,
		protocol.SliceKindInbox,
		protocol.SliceKindOps,
		protocol.SliceKindFarm,
	}

	ctx, cancel := context.WithCancel(context.Background())
	tg := kitcore.NewTaskGroup(ctx)

	var unsubs []func()
	for _, kind := range kinds {
		k := kind
		ch, unsub, ok := a.inproc.SubscribeSlice(k)
		if !ok || ch == nil {
			continue
		}
		unsubs = append(unsubs, unsub)
		tg.Go("slice-sub-"+string(k), func(runCtx context.Context) {
			for {
				select {
				case <-runCtx.Done():
					return
				case _, open := <-ch:
					if !open {
						return
					}
					onUpdate(protocol.SliceMaskFor(k), a.SnapshotSlice(k))
				}
			}
		})
	}

	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			for _, u := range unsubs {
				u()
			}
			_ = tg.Shutdown(2 * time.Second)
		})
	}
}
