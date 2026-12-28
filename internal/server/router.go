package server

import (
	"context"
	"encoding/json"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

// Router implements gateway.Server with exhaustive dispatch across all unified
// protocol.EndpointId ops (including LocalOnly native ops) and note.presence.follow.
type Router struct {
	d        routerDeps
	handlers []endpointBinding
	subMu    sync.Mutex
	subSeq   uint64
	subCan   map[uint64]context.CancelFunc
}

func newRouter(d routerDeps) *Router {
	r := &Router{
		d:      d,
		subCan: make(map[uint64]context.CancelFunc),
	}
	r.registerEndpoints()
	return r
}

// Feed returns the lock-free 6-slice StateFeed.
func (r *Router) Feed() *feed.StateFeed {
	return r.d.store.Feed
}

// Call executes an RPC op through gateway.RunRPC (trace ID, observer, fault gate, RBAC, dispatch).
func (r *Router) Call(ctx context.Context, caller gateway.CallerContext, op string, payload json.RawMessage) protocol.Envelope {
	ctx = WithActor(ctx, r.actorFromCaller(caller))
	return gateway.RunRPC(ctx, r.d.meta, caller, op, payload, r.dispatchEndpoint)
}

// ExecuteForCaller runs epID through the full 4-stage gateway.RunRPC kernel
// (trace ID, InvokeObserver, FaultGate, RBAC CheckCan, payload normalization, handler dispatch,
// and automatic post-RPC StateFeed.FlushPendingSync), preserving any SessionID/AgentID provenance
// already bound on ctx for internal callers such as MCP.
func (r *Router) ExecuteForCaller(
	ctx context.Context,
	caller gateway.CallerContext,
	epID protocol.EndpointId,
	payload json.RawMessage,
) (json.RawMessage, *protocol.ApiError) {
	actor := r.actorFromCaller(caller)
	if existing := ActorFrom(ctx); existing.SessionID != "" || existing.AgentID != "" {
		actor.SessionID = existing.SessionID
		actor.AgentID = existing.AgentID
	}
	ctx = WithActor(ctx, actor)
	env := gateway.RunRPC(ctx, r.d.meta, caller, epID.Op(), payload, r.dispatchEndpoint)
	if env.BizCode != 0 {
		return nil, env.ApiErr()
	}
	return env.Data, nil
}

// CloseSubscriptions cancels all active streaming subscriptions.
func (r *Router) CloseSubscriptions() {
	r.subMu.Lock()
	cancels := r.subCan
	r.subCan = make(map[uint64]context.CancelFunc)
	r.subMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

// Subscribe opens the ephemeral note.presence.follow subscription stream.
func (r *Router) Subscribe(ctx context.Context, caller gateway.CallerContext, name string, payload json.RawMessage) (<-chan gateway.LiveEvent, func(), *protocol.ApiError) {
	id, ok := protocol.SubscriptionIdFromName(name)
	if !ok || id != protocol.SubscriptionNotePresenceFollow {
		return nil, nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unknown subscription "+name)
	}
	spec := id.Spec()
	if denied := gateway.CheckSubscribe(caller, name, spec.Can); denied != nil {
		return nil, nil, denied.ApiErr()
	}
	ctx = WithActor(ctx, r.actorFromCaller(caller))

	var filter subFilterPayload
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &filter)
	}
	targetID := filter.entityID()

	subCtx, rawCancel := context.WithCancel(ctx)
	r.subMu.Lock()
	r.subSeq++
	subID := r.subSeq
	if r.subCan == nil {
		r.subCan = make(map[uint64]context.CancelFunc)
	}
	cancel := func() {
		rawCancel()
		r.subMu.Lock()
		delete(r.subCan, subID)
		r.subMu.Unlock()
	}
	r.subCan[subID] = rawCancel
	r.subMu.Unlock()

	ch := make(chan gateway.LiveEvent, 16)
	presCh, unsubPres := r.d.note.Manager().SubscribePresence()
	r.d.store.Tasks.Go("sub."+name, func(taskCtx context.Context) {
		defer close(ch)
		defer unsubPres()
		defer cancel()

		peers := r.d.note.Manager().PresenceSnapshot(protocol.NoteId(targetID))
		initData, _ := json.Marshal(protocol.NotePresenceEvent{
			Tag:   protocol.NotePresenceEventTagSnapshot,
			Peers: peers,
		})
		select {
		case ch <- gateway.LiveEvent{Event: name, Data: initData}:
		case <-subCtx.Done():
			return
		case <-taskCtx.Done():
			return
		}
		for {
			select {
			case <-subCtx.Done():
				return
			case <-taskCtx.Done():
				return
			case notif, open := <-presCh:
				if !open {
					return
				}
				if targetID != "" && string(notif.NoteID) != targetID {
					continue
				}
				data, err := json.Marshal(notif.Event)
				if err != nil {
					continue
				}
				select {
				case ch <- gateway.LiveEvent{Event: name, Data: data}:
				case <-subCtx.Done():
					return
				case <-taskCtx.Done():
					return
				}
			}
		}
	})
	return ch, cancel, nil
}

func (r *Router) dispatchEndpoint(ctx context.Context, caller gateway.CallerContext, id protocol.EndpointId, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
	if id >= 0 && int(id) < len(r.handlers) && r.handlers[id].callJSON != nil {
		raw, apiErr := r.handlers[id].callJSON(ctx, caller, payload)
		if apiErr == nil && r.d.store != nil && r.d.store.Feed != nil {
			r.d.store.Feed.FlushPendingSync(ctx)
		}
		return raw, apiErr
	}
	return nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unhandled endpoint")
}
