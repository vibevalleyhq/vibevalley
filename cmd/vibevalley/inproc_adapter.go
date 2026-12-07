package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/desktop/bridge"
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

// SubscribeSlices forwards coalesced StateFeed wakeups across all 6 slice kinds to onUpdate.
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
					onUpdate(protocol.SliceMaskFor(k), a.SnapshotBundle())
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
