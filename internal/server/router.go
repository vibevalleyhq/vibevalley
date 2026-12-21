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
// protocol.EndpointId ops (including LocalOnly native ops) and 7 SubscriptionId streams.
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

// Subscribe opens a streaming subscription for any of the 7 protocol.SubscriptionIds.
func (r *Router) Subscribe(ctx context.Context, caller gateway.CallerContext, name string, payload json.RawMessage) (<-chan gateway.LiveEvent, func(), *protocol.ApiError) {
	id, ok := protocol.SubscriptionIdFromName(name)
	if !ok {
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

	if err := r.checkSubscribeAccess(ctx, id, targetID); err != nil {
		return nil, nil, err
	}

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

	// Note subscriptions listen to real NoteService change notifications instead of SliceKindCollab.
	if id == protocol.SubscriptionNotePresenceFollow {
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

	if id == protocol.SubscriptionNoteFollow || id == protocol.SubscriptionNoteSuggestionFollow {
		noteCh, unsubNotes := r.d.note.SubscribeChanges()
		r.d.store.Tasks.Go("sub."+name, func(taskCtx context.Context) {
			defer close(ch)
			defer unsubNotes()
			defer cancel()

			emitNote := func(changedID string) bool {
				if targetID != "" && changedID != "*" && changedID != targetID {
					return true
				}
				var data json.RawMessage
				if targetID != "" {
					if n, apiErr := r.d.note.Get(taskCtx, targetID); apiErr == nil {
						data, _ = json.Marshal(n)
					}
				}
				if len(data) == 0 {
					data, _ = json.Marshal(struct {
						NoteID string `json:"noteId"`
						Event  string `json:"event"`
					}{NoteID: changedID, Event: name})
				}
				select {
				case ch <- gateway.LiveEvent{Event: name, Data: data}:
					return true
				case <-subCtx.Done():
					return false
				case <-taskCtx.Done():
					return false
				}
			}

			if !emitNote(targetID) {
				return
			}
			for {
				select {
				case <-subCtx.Done():
					return
				case <-taskCtx.Done():
					return
				case changedID, open := <-noteCh:
					if !open {
						return
					}
					if !emitNote(changedID) {
						return
					}
				}
			}
		})
		return ch, cancel, nil
	}

	sliceKind := protocol.SliceKindCollab
	switch id {
	case protocol.SubscriptionChannelFollow, protocol.SubscriptionChannelReports:
		sliceKind = protocol.SliceKindCollab
	case protocol.SubscriptionSessionWatch:
		sliceKind = protocol.SliceKindSessions
	case protocol.SubscriptionIssueWatch:
		sliceKind = protocol.SliceKindBoard
	}

	buildFilteredPayload := func() (int64, json.RawMessage, bool) {
		if sliceKind == protocol.SliceKindCollab {
			return r.channelSubscriptionPayload(subCtx, caller, targetID)
		}
		raw, found := r.d.store.Feed.SnapshotRaw(sliceKind)
		if !found {
			return 0, nil, false
		}
		if targetID == "" {
			return raw.Seq, json.RawMessage(raw.JSON), true
		}
		switch id {
		case protocol.SubscriptionIssueWatch:
			snap := r.d.store.Feed.Board().Load()
			if snap == nil {
				return 0, nil, false
			}
			for _, iss := range snap.Data.Issues {
				if iss.Id == targetID {
					b, _ := json.Marshal(iss)
					return snap.Seq, b, true
				}
			}
			return snap.Seq, nil, false
		case protocol.SubscriptionSessionWatch:
			snap := r.d.store.Feed.Sessions().Load()
			if snap == nil {
				return 0, nil, false
			}
			for _, sv := range snap.Data.Sessions {
				if sv.Id == targetID {
					b, _ := json.Marshal(sv)
					return snap.Seq, b, true
				}
			}
			return snap.Seq, nil, false
		default:
			return raw.Seq, json.RawMessage(raw.JSON), true
		}
	}

	wake, unsub, _ := r.d.store.Feed.SubscribeKind(sliceKind)
	r.d.store.Tasks.Go("sub."+name, func(taskCtx context.Context) {
		defer close(ch)
		defer unsub()
		defer cancel()

		var lastSeq int64 = -1
		emitIfChanged := func() bool {
			seq, data, ok := buildFilteredPayload()
			if !ok && sliceKind == protocol.SliceKindCollab && caller.Principal.Kind == gateway.PrincipalTeamUser {
				// The target was removed or is no longer visible to this subscriber.
				return false
			}
			if !ok || seq <= lastSeq || len(data) == 0 {
				return true
			}
			lastSeq = seq
			select {
			case ch <- gateway.LiveEvent{Event: name, Data: data}:
				return true
			case <-subCtx.Done():
				return false
			case <-taskCtx.Done():
				return false
			}
		}

		if !emitIfChanged() {
			return
		}
		for {
			select {
			case <-subCtx.Done():
				return
			case <-taskCtx.Done():
				return
			case _, open := <-wake:
				if !open {
					return
				}
				if !emitIfChanged() {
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
