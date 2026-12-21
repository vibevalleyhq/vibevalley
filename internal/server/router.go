package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	debugproto "vibevalley.dev/vibevalley/internal/protocol/debug"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	svcuser "vibevalley.dev/vibevalley/internal/server/svc/user"
	"vibevalley.dev/vibevalley/pkg/core"
)

// Router implements gateway.Server with exhaustive dispatch across all
// protocol.EndpointId ops, 3 NativeEndpointId ops, and 7 SubscriptionId streams.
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

// GatewayServer binds Router's dispatch, feed, subscription, direct-call, and user-slice
// methods into a concrete *gateway.Server for gateway transports and InProcBridge.
func (r *Router) GatewayServer() *gateway.Server {
	if r == nil {
		return nil
	}
	return &gateway.Server{
		Call:              r.Call,
		Feed:              r.Feed,
		Subscribe:         r.Subscribe,
		CallDirect:        r.CallDirect,
		UserSliceSnapshot: r.UserSliceSnapshot,
	}
}

// Feed returns the lock-free 6-slice StateFeed.
func (r *Router) Feed() *feed.StateFeed {
	return r.d.store.Feed
}

// Call executes an RPC op through gateway.RunRPC (trace ID, observer, fault gate, RBAC, dispatch).
func (r *Router) Call(ctx context.Context, caller gateway.CallerContext, op string, payload json.RawMessage) protocol.Envelope {
	ctx = actor.With(ctx, r.actorFromCaller(caller))
	return gateway.RunRPC(ctx, r.d.meta, caller, op, payload, r.dispatchEndpoint, r.dispatchNative)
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
	ctx = actor.With(ctx, r.actorFromCaller(caller))

	var filter subFilterPayload
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &filter)
	}
	targetID := filter.entityID()
	if err := r.checkSubscribeAccess(ctx, id, targetID); err != nil {
		return nil, nil, err
	}

	subCtx, cancel := registerRouterSubscription(r, ctx)
	ch := make(chan gateway.LiveEvent, 16)

	// Note subscriptions listen to real NoteService change notifications instead of SliceKindCollab.
	switch id {
	case protocol.SubscriptionNotePresenceFollow:
		startNotePresenceSubscription(r, subCtx, cancel, ch, name, targetID)
	case protocol.SubscriptionNoteFollow, protocol.SubscriptionNoteSuggestionFollow:
		startNoteChangeSubscription(r, subCtx, cancel, ch, name, targetID)
	default:
		startSliceSubscription(r, subCtx, cancel, caller, ch, id, name, targetID)
	}
	return ch, cancel, nil
}

func registerRouterSubscription(r *Router, ctx context.Context) (context.Context, func()) {
	subCtx, rawCancel := context.WithCancel(ctx)
	r.subMu.Lock()
	r.subSeq++
	subID := r.subSeq
	if r.subCan == nil {
		r.subCan = make(map[uint64]context.CancelFunc)
	}
	r.subCan[subID] = rawCancel
	r.subMu.Unlock()

	cancel := func() {
		rawCancel()
		r.subMu.Lock()
		delete(r.subCan, subID)
		r.subMu.Unlock()
	}
	return subCtx, cancel
}

func sendSubscriptionEvent(subCtx, taskCtx context.Context, ch chan<- gateway.LiveEvent, name string, data json.RawMessage) bool {
	select {
	case ch <- gateway.LiveEvent{Event: name, Data: data}:
		return true
	case <-subCtx.Done():
		return false
	case <-taskCtx.Done():
		return false
	}
}

func startNotePresenceSubscription(r *Router, subCtx context.Context, cancel func(), ch chan gateway.LiveEvent, name, targetID string) {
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
		if !sendSubscriptionEvent(subCtx, taskCtx, ch, name, initData) {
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
				if !sendSubscriptionEvent(subCtx, taskCtx, ch, name, data) {
					return
				}
			}
		}
	})
}

func startNoteChangeSubscription(r *Router, subCtx context.Context, cancel func(), ch chan gateway.LiveEvent, name, targetID string) {
	noteCh, unsubNotes := r.d.note.SubscribeChanges()
	r.d.store.Tasks.Go("sub."+name, func(taskCtx context.Context) {
		defer close(ch)
		defer unsubNotes()
		defer cancel()

		if !emitNoteChangeEvent(r, subCtx, taskCtx, ch, name, targetID, targetID) {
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
				if !emitNoteChangeEvent(r, subCtx, taskCtx, ch, name, targetID, changedID) {
					return
				}
			}
		}
	})
}

func emitNoteChangeEvent(r *Router, subCtx, taskCtx context.Context, ch chan<- gateway.LiveEvent, name, targetID, changedID string) bool {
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
	return sendSubscriptionEvent(subCtx, taskCtx, ch, name, data)
}

func subscriptionSliceKind(id protocol.SubscriptionId) protocol.SliceKind {
	switch id {
	case protocol.SubscriptionChannelFollow, protocol.SubscriptionChannelReports:
		return protocol.SliceKindCollab
	case protocol.SubscriptionSessionWatch:
		return protocol.SliceKindSessions
	case protocol.SubscriptionIssueWatch:
		return protocol.SliceKindBoard
	default:
		return protocol.SliceKindCollab
	}
}

func buildSliceSubscriptionPayload(
	r *Router,
	subCtx context.Context,
	caller gateway.CallerContext,
	id protocol.SubscriptionId,
	sliceKind protocol.SliceKind,
	targetID string,
) (int64, json.RawMessage, bool) {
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
		return marshalBoardIssueSnapshot(r, targetID)
	case protocol.SubscriptionSessionWatch:
		return marshalSessionSnapshot(r, targetID)
	default:
		return raw.Seq, json.RawMessage(raw.JSON), true
	}
}

func marshalBoardIssueSnapshot(r *Router, targetID string) (int64, json.RawMessage, bool) {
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
}

func marshalSessionSnapshot(r *Router, targetID string) (int64, json.RawMessage, bool) {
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
}

func startSliceSubscription(
	r *Router,
	subCtx context.Context,
	cancel func(),
	caller gateway.CallerContext,
	ch chan gateway.LiveEvent,
	id protocol.SubscriptionId,
	name, targetID string,
) {
	sliceKind := subscriptionSliceKind(id)
	wake, unsub, _ := r.d.store.Feed.SubscribeKind(sliceKind)
	r.d.store.Tasks.Go("sub."+name, func(taskCtx context.Context) {
		defer close(ch)
		defer unsub()
		defer cancel()

		var lastSeq int64 = -1
		if !emitSliceSubscriptionIfChanged(r, subCtx, taskCtx, caller, ch, id, sliceKind, name, targetID, &lastSeq) {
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
				if !emitSliceSubscriptionIfChanged(r, subCtx, taskCtx, caller, ch, id, sliceKind, name, targetID, &lastSeq) {
					return
				}
			}
		}
	})
}

func emitSliceSubscriptionIfChanged(
	r *Router,
	subCtx, taskCtx context.Context,
	caller gateway.CallerContext,
	ch chan<- gateway.LiveEvent,
	id protocol.SubscriptionId,
	sliceKind protocol.SliceKind,
	name, targetID string,
	lastSeq *int64,
) bool {
	seq, data, ok := buildSliceSubscriptionPayload(r, subCtx, caller, id, sliceKind, targetID)
	if !ok && sliceKind == protocol.SliceKindCollab && caller.Principal.Kind == gateway.PrincipalTeamUser {
		// The target was removed or is no longer visible to this subscriber.
		return false
	}
	if !ok || seq <= *lastSeq || len(data) == 0 {
		return true
	}
	*lastSeq = seq
	return sendSubscriptionEvent(subCtx, taskCtx, ch, name, data)
}

func (r *Router) dispatchNative(ctx context.Context, _ gateway.CallerContext, id protocol.NativeEndpointId, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
	switch id {
	case protocol.NativeEndpointAttachmentFile:
		req, err := gateway.DecodeInput[protocol.AttachmentFileInput](payload)
		if err != nil {
			return nil, err
		}
		mf, err := r.d.media.OpenAttachment(ctx, req.Id)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(protocol.AttachmentFile{
			Path: filepath.Join(env.HomeSubdirAttachments.PathUnder(r.d.store.Home), "attachments", req.Id),
			Type: mf.ContentType,
			Name: req.Id,
		})
	case protocol.NativeEndpointMediaInputFile:
		req, err := gateway.DecodeInput[protocol.MediaInputFileInput](payload)
		if err != nil {
			return nil, err
		}
		mf, err := r.d.media.OpenMediaInput(ctx, req.Id)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(protocol.AttachmentFile{
			Path: r.d.media.MediaInputLocalPath(req.Id),
			Type: mf.ContentType,
			Name: req.Id,
		})
	case protocol.NativeEndpointMediaInputUploadFile:
		req, err := gateway.DecodeInput[protocol.MediaInputUploadFileInput](payload)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.Path) == "" {
			return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, "path is required")
		}
		f, openErr := os.Open(req.Path)
		if openErr != nil {
			return nil, protocol.NewApiError(protocol.BizCodeNotFound, openErr.Error())
		}
		defer f.Close()
		return r.d.media.UploadMediaInput(ctx, req.Id, "application/octet-stream", f)
	default:
		return nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unknown native endpoint")
	}
}

func (r *Router) dispatchEndpoint(ctx context.Context, caller gateway.CallerContext, id protocol.EndpointId, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
	if id >= 0 && int(id) < len(r.handlers) && r.handlers[id].callJSON != nil {
		return r.handlers[id].callJSON(ctx, caller, payload)
	}
	return nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unhandled endpoint")
}

type routerDeps struct {
	*serverServices
	coord     *domainCoordinator
	store     *serverEnv
	meta      *gateway.GatewayMeta
	debug     *DebugService
	remote    *gateway.RemoteManager
	projector *Projector
	orch      *Orchestration
}

func directArg[T any](req any) (T, bool) {
	var zero T
	if req == nil {
		return zero, true
	}
	switch v := req.(type) {
	case T:
		return v, true
	case *T:
		if v == nil {
			return zero, true
		}
		return *v, true
	default:
		return zero, false
	}
}

// CallDirect implements gateway.DirectCallServer for hot read/streaming endpoints in embedded mode,
// enforcing identical RBAC, trace ID, fault-gate, and observer semantics while eliminating all 4 JSON
// marshal/unmarshal passes on the in-process boundary.
func (r *Router) CallDirect(ctx context.Context, caller gateway.CallerContext, op string, req any) (any, *protocol.ApiError, bool) {
	epID, ok := protocol.EndpointIdFromOp(op)
	if !ok || !isDirectEndpoint(epID) {
		return nil, nil, false
	}
	if int(epID) >= len(r.handlers) || r.handlers[epID].callDirect == nil {
		return nil, nil, false
	}

	if ctx == nil {
		ctx = context.Background()
	}
	trimmedTrace := strings.TrimSpace(caller.TraceID)
	if trimmedTrace == "" || trimmedTrace == "0" {
		trimmedTrace = protocol.NewTraceID()
	}
	caller.TraceID = trimmedTrace
	ctx = core.WithTraceID(ctx, trimmedTrace)
	ctx = actor.With(ctx, r.actorFromCaller(caller))

	isDebug := strings.HasPrefix(op, "debug.")
	var obs gateway.InvokeObserver
	var started time.Time
	if !isDebug && r.d.meta != nil && r.d.meta.Observer != nil {
		obs = r.d.meta.Observer
		started = time.Now() //ward:allow time-now
		var raw json.RawMessage
		if req != nil {
			raw, _ = json.Marshal(req)
		}
		obs.OnCallStart(caller, op, raw)
	}
	finish := func(resp any, apiErr *protocol.ApiError) (any, *protocol.ApiError, bool) {
		if obs != nil {
			var bizCode uint32
			if apiErr != nil {
				bizCode = uint32(apiErr.BizCode)
			}
			elapsedUS := uint64(max(int64(0), time.Since(started).Microseconds()))
			obs.OnCallEnd(caller, op, bizCode, elapsedUS)
		}
		return resp, apiErr, true
	}

	if !isDebug && r.d.meta != nil && r.d.meta.FaultGate != nil {
		if delayMS := r.d.meta.FaultGate.DelayMS(op); delayMS > 0 {
			timer := time.NewTimer(time.Duration(delayMS) * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return finish(nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, ctx.Err().Error()))
			case <-timer.C:
			}
		}
	}

	spec := epID.Spec()
	if denied := gateway.CheckCan(caller, op, spec.Can); denied != nil {
		return finish(nil, denied.ApiErr())
	}

	res, apiErr, handled := r.handlers[epID].callDirect(ctx, caller, req)
	if !handled {
		return nil, nil, false
	}
	return finish(res, apiErr)
}

func isDirectEndpoint(id protocol.EndpointId) bool {
	switch id {
	case protocol.EndpointSessionEventList,
		protocol.EndpointSessionList,
		protocol.EndpointSessionGet,
		protocol.EndpointIssueList,
		protocol.EndpointIssueGet,
		protocol.EndpointChannelList,
		protocol.EndpointChannelUnreadList,
		protocol.EndpointChannelMessageList,
		protocol.EndpointNoteList,
		protocol.EndpointNoteGet,
		protocol.EndpointAgentList,
		protocol.EndpointRuntimeList,
		protocol.EndpointRepoList,
		protocol.EndpointProjectList:
		return true
	default:
		return false
	}
}

type endpointBinding struct {
	callJSON   func(context.Context, gateway.CallerContext, json.RawMessage) (json.RawMessage, *protocol.ApiError)
	callDirect func(context.Context, gateway.CallerContext, any) (any, *protocol.ApiError, bool)
}

func bindOut[Out any](r *Router, id protocol.EndpointId, fn func(context.Context) Out) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return gateway.EncodeResult(fn(ctx))
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			return fn(ctx), nil, true
		},
	}
}

func bindOutErr[Out any](r *Router, id protocol.EndpointId, fn func(context.Context) (Out, *protocol.ApiError)) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return encodePair(fn(ctx))
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			res, err := fn(ctx)
			return res, err, true
		},
	}
}

func bindVoidErr(r *Router, id protocol.EndpointId, fn func(context.Context) *protocol.ApiError) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return nil, fn(ctx)
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			return nil, fn(ctx), true
		},
	}
}

func bindWithInput[In, Out any](
	r *Router,
	id protocol.EndpointId,
	hasOut bool,
	fn func(context.Context, gateway.CallerContext, In) (Out, *protocol.ApiError),
) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, caller gateway.CallerContext, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			req, err := gateway.DecodeInput[In](payload)
			if err != nil {
				return nil, err
			}
			out, apiErr := fn(ctx, caller, req)
			if !hasOut {
				return nil, apiErr
			}
			return encodePair(out, apiErr)
		},
		callDirect: func(ctx context.Context, caller gateway.CallerContext, raw any) (any, *protocol.ApiError, bool) {
			req, ok := directArg[In](raw)
			if !ok {
				return nil, nil, false
			}
			out, apiErr := fn(ctx, caller, req)
			if !hasOut {
				return nil, apiErr, true
			}
			return out, apiErr, true
		},
	}
}

func bindInOut[In, Out any](r *Router, id protocol.EndpointId, fn func(context.Context, In) Out) {
	bindWithInput(r, id, true, func(ctx context.Context, _ gateway.CallerContext, req In) (Out, *protocol.ApiError) {
		return fn(ctx, req), nil
	})
}

func bindInOutErr[In, Out any](r *Router, id protocol.EndpointId, fn func(context.Context, In) (Out, *protocol.ApiError)) {
	bindWithInput(r, id, true, func(ctx context.Context, _ gateway.CallerContext, req In) (Out, *protocol.ApiError) {
		return fn(ctx, req)
	})
}

func bindInVoidErr[In any](r *Router, id protocol.EndpointId, fn func(context.Context, In) *protocol.ApiError) {
	bindWithInput(r, id, false, func(ctx context.Context, _ gateway.CallerContext, req In) (struct{}, *protocol.ApiError) {
		return struct{}{}, fn(ctx, req)
	})
}

func bindCallerOutErr[Out any](r *Router, id protocol.EndpointId, fn func(context.Context, gateway.CallerContext) (Out, *protocol.ApiError)) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, caller gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return encodePair(fn(ctx, caller))
		},
		callDirect: func(ctx context.Context, caller gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			res, err := fn(ctx, caller)
			return res, err, true
		},
	}
}

func bindCallerInOutErr[In, Out any](r *Router, id protocol.EndpointId, fn func(context.Context, gateway.CallerContext, In) (Out, *protocol.ApiError)) {
	bindWithInput(r, id, true, fn)
}

func bindCallerInVoidErr[In any](r *Router, id protocol.EndpointId, fn func(context.Context, gateway.CallerContext, In) *protocol.ApiError) {
	bindWithInput(r, id, false, func(ctx context.Context, caller gateway.CallerContext, req In) (struct{}, *protocol.ApiError) {
		return struct{}{}, fn(ctx, caller, req)
	})
}

func (r *Router) registerEndpoints() {
	r.handlers = make([]endpointBinding, len(protocol.AllEndpointIds))

	// ── Agent / Skill / Runtime / Memory / Machine ───────────────────────────
	bindOut(r, protocol.EndpointAgentList, r.d.agent.List)
	bindInOut(r, protocol.EndpointAgentValidate, r.d.agent.Validate)
	bindInOutErr(r, protocol.EndpointAgentCreate, func(ctx context.Context, req protocol.Agent) (protocol.Agent, *protocol.ApiError) {
		ag, err := r.d.agent.Create(ctx, req)
		if err == nil && ag.Enabled && r.d.channel != nil {
			r.d.channel.SeedDefaultChannelAgents(ctx, []protocol.Agent{ag})
		}
		return ag, err
	})
	bindInOutErr(r, protocol.EndpointAgentUpdate, func(ctx context.Context, req protocol.Agent) (protocol.Agent, *protocol.ApiError) {
		ag, err := r.d.agent.Update(ctx, req)
		if err == nil && ag.Enabled && r.d.channel != nil {
			r.d.channel.SeedDefaultChannelAgents(ctx, []protocol.Agent{ag})
		}
		return ag, err
	})
	bindInVoidErr(r, protocol.EndpointAgentDelete, func(ctx context.Context, req protocol.AgentDeleteInput) *protocol.ApiError {
		err := r.d.agent.Delete(ctx, req.Id)
		if err == nil && r.d.channel != nil {
			r.d.channel.RemoveDeletedAgent(ctx, req.Id)
		}
		return err
	})
	bindOut(r, protocol.EndpointAgentTemplateList, r.d.agent.TemplateList)
	bindInOutErr(r, protocol.EndpointAgentTemplateInstall, func(ctx context.Context, req protocol.AgentTemplateInstallInput) (protocol.Agent, *protocol.ApiError) {
		ag, err := r.d.agent.TemplateInstall(ctx, req)
		if err == nil && ag.Enabled && r.d.channel != nil {
			r.d.channel.SeedDefaultChannelAgents(ctx, []protocol.Agent{ag})
		}
		return ag, err
	})
	bindOut(r, protocol.EndpointSkillList, r.d.agent.SkillList)
	bindInOutErr(r, protocol.EndpointSkillCreate, r.d.agent.SkillCreate)
	bindInOutErr(r, protocol.EndpointSkillUpdate, r.d.agent.SkillUpdate)
	bindInVoidErr(r, protocol.EndpointSkillDelete, func(ctx context.Context, req protocol.SkillDeleteInput) *protocol.ApiError {
		return r.d.agent.SkillDelete(ctx, req.Id)
	})
	bindOut(r, protocol.EndpointRuntimeList, r.d.agent.RuntimeList)
	bindInOutErr(r, protocol.EndpointRuntimeRefresh, func(ctx context.Context, req protocol.RuntimeRefreshInput) (protocol.RuntimeInfo, *protocol.ApiError) {
		return r.d.agent.RuntimeRefresh(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointRuntimeInstall, func(ctx context.Context, req protocol.RuntimeLifecycleInput) (protocol.RuntimeInstallResult, *protocol.ApiError) {
		return r.d.agent.RuntimeInstall(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointRuntimeUpgrade, func(ctx context.Context, req protocol.RuntimeLifecycleInput) (protocol.RuntimeUpgradeResult, *protocol.ApiError) {
		return r.d.agent.RuntimeUpgrade(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointRuntimeAuthLogin, r.d.agent.RuntimeAuthLogin)
	bindInOutErr(r, protocol.EndpointRuntimeAuthLogout, func(ctx context.Context, req protocol.RuntimeLifecycleInput) (protocol.RuntimeAuthLogoutResult, *protocol.ApiError) {
		return r.d.agent.RuntimeAuthLogout(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointRuntimeSettingUpdate, r.d.agent.RuntimeSettingUpdate)
	bindInOut(r, protocol.EndpointRuntimeMcpList, r.d.agent.McpList)
	bindInOutErr(r, protocol.EndpointRuntimeMcpInstall, r.d.agent.McpInstall)
	bindInOutErr(r, protocol.EndpointRuntimeMcpUninstall, r.d.agent.McpUninstall)
	bindInOutErr(r, protocol.EndpointRuntimeMcpServerList, r.d.agent.McpServerList)
	bindInOutErr(r, protocol.EndpointRuntimeMcpServerSave, r.d.agent.McpServerSave)
	bindInOutErr(r, protocol.EndpointRuntimeMcpServerToggle, r.d.agent.McpServerToggle)
	bindInOutErr(r, protocol.EndpointRuntimeMcpServerRemove, r.d.agent.McpServerRemove)
	bindInOutErr(r, protocol.EndpointMemoryList, r.d.agent.MemoryList)
	bindInOutErr(r, protocol.EndpointMemoryRecall, r.d.agent.MemoryRecall)
	bindInOutErr(r, protocol.EndpointMemoryCreate, r.d.agent.MemoryCreate)
	bindInOutErr(r, protocol.EndpointMemorySearch, r.d.agent.MemorySearch)
	bindInVoidErr(r, protocol.EndpointMemoryDelete, r.d.agent.MemoryDelete)
	bindInOutErr(r, protocol.EndpointMemoryPreviewDelete, r.d.agent.MemoryPreviewDelete)
	bindOut(r, protocol.EndpointMachineList, r.d.agent.MachineList)
	bindInOutErr(r, protocol.EndpointMachineExec, r.d.agent.MachineExec)

	// ── Repo / GitHub / Project ──────────────────────────────────────────────
	bindOut(r, protocol.EndpointGithubGet, func(context.Context) protocol.GitHubStatus { return r.d.repo.GitHubGet() })
	bindOut(r, protocol.EndpointGithubRefresh, r.d.repo.GitHubRefresh)
	bindOut(r, protocol.EndpointRepoList, r.d.repo.List)
	bindInOut(r, protocol.EndpointRepoValidate, func(_ context.Context, req protocol.NewRepo) protocol.Validation {
		return r.d.repo.Validate(req)
	})
	bindInOutErr(r, protocol.EndpointRepoCreate, r.d.repo.Create)
	bindInOutErr(r, protocol.EndpointRepoMount, r.d.repo.Mount)
	bindInVoidErr(r, protocol.EndpointRepoUnmount, func(ctx context.Context, req protocol.RepoUnmountInput) *protocol.ApiError {
		return r.d.repo.Unmount(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointRepoTemplateList, func(ctx context.Context, req protocol.RepoTemplateListInput) (protocol.RepoTemplates, *protocol.ApiError) {
		return r.d.repo.Templates(ctx, req.Id)
	})
	bindOut(r, protocol.EndpointProjectList, r.d.project.List)
	bindInOutErr(r, protocol.EndpointProjectCreate, r.d.project.Create)
	bindInOutErr(r, protocol.EndpointProjectUpdate, r.d.project.Update)
	bindInVoidErr(r, protocol.EndpointProjectDelete, func(ctx context.Context, req protocol.ProjectDeleteInput) *protocol.ApiError {
		return r.d.project.Delete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointComputerKillSwitch, r.d.computer.KillSwitch)

	// ── Sessions ─────────────────────────────────────────────────────────────
	bindInVoidErr(r, protocol.EndpointSessionStop, func(ctx context.Context, req protocol.SessionStopInput) *protocol.ApiError {
		return r.d.agent.SessionStop(ctx, req.Id)
	})
	bindInOut(r, protocol.EndpointSessionList, r.d.agent.SessionList)
	bindInOutErr(r, protocol.EndpointSessionGet, func(ctx context.Context, req protocol.SessionGetInput) (protocol.Session, *protocol.ApiError) {
		return r.d.agent.SessionGet(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointSessionEventList, r.d.agent.SessionEventList)
	bindInOutErr(r, protocol.EndpointSessionOpenWorkspace, r.d.agent.SessionOpenWorkspace)
	bindInVoidErr(r, protocol.EndpointSessionCloseWorkspace, func(ctx context.Context, req protocol.SessionCloseWorkspaceInput) *protocol.ApiError {
		return r.d.agent.SessionCloseWorkspace(ctx, req.Id)
	})
	bindInVoidErr(r, protocol.EndpointSessionArchiveSet, r.d.agent.SessionArchiveSet)
	bindInOutErr(r, protocol.EndpointSessionSend, func(ctx context.Context, req protocol.SessionSendInput) (protocol.Session, *protocol.ApiError) {
		if err := r.d.agent.SessionSend(ctx, req); err != nil {
			return protocol.Session{}, err
		}
		return r.d.agent.SessionGet(ctx, req.Id)
	})
	bindInVoidErr(r, protocol.EndpointSessionRespondPermission, r.d.agent.SessionRespondPermission)
	bindInVoidErr(r, protocol.EndpointSessionRespondInteraction, r.d.agent.SessionRespondInteraction)
	bindInOutErr(r, protocol.EndpointSessionSetConfig, func(ctx context.Context, req protocol.SessionSetConfigInput) (protocol.SessionWorkspace, *protocol.ApiError) {
		if err := r.d.agent.SessionSetConfig(ctx, req); err != nil {
			return protocol.SessionWorkspace{}, err
		}
		s, err := r.d.agent.SessionGet(ctx, req.Id)
		if err != nil {
			return protocol.SessionWorkspace{}, err
		}
		return protocol.SessionWorkspace{Id: s.Id, Session: s, Model: req.Model, Effort: req.Effort}, nil
	})
	bindInOutErr(r, protocol.EndpointSessionChildTranscript, r.d.agent.SessionChildTranscript)
	bindInOutErr(r, protocol.EndpointSessionCompact, func(ctx context.Context, req protocol.SessionCompactInput) (protocol.SessionCompactResult, *protocol.ApiError) {
		return r.d.agent.SessionCompact(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointSessionEvalCreate, r.d.agent.SessionEvalCreate)
	bindInOut(r, protocol.EndpointSessionApprovalList, r.d.agent.SessionApprovalList)
	bindInVoidErr(r, protocol.EndpointSessionApprovalResolve, r.d.agent.SessionApprovalResolve)
	bindInOutErr(r, protocol.EndpointSessionCrew, r.d.agent.SessionCrew)
	bindInOutErr(r, protocol.EndpointSessionCrewSend, r.d.agent.SessionCrewSend)
	bindInOutErr(r, protocol.EndpointSessionCrewStop, r.d.agent.SessionCrewStop)

	// ── Issues ───────────────────────────────────────────────────────────────
	bindInOutErr(r, protocol.EndpointIssueCommentList, func(ctx context.Context, req protocol.IssueCommentListInput) ([]protocol.IssueComment, *protocol.ApiError) {
		return r.d.issue.CommentList(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointIssueCommentCreate, r.d.issue.CommentCreate)
	bindInVoidErr(r, protocol.EndpointIssueCommentDelete, func(ctx context.Context, req protocol.IssueCommentDeleteInput) *protocol.ApiError {
		return r.d.issue.CommentDelete(ctx, req.Id, req.CommentId)
	})
	bindInOutErr(r, protocol.EndpointIssueDiffGet, func(ctx context.Context, req protocol.IssueDiffGetInput) (protocol.Changes, *protocol.ApiError) {
		return r.d.issue.Diff(ctx, req.Id)
	})
	bindOut(r, protocol.EndpointIssueHistoryList, r.d.issue.HistoryList)
	bindInOut(r, protocol.EndpointIssueList, r.d.issue.List)
	bindInOutErr(r, protocol.EndpointIssueReview, r.d.issue.Review)
	bindInOutErr(r, protocol.EndpointIssueGet, func(ctx context.Context, req protocol.IssueGetInput) (protocol.Issue, *protocol.ApiError) {
		return r.d.issue.Get(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointIssueTimelineGet, func(ctx context.Context, req protocol.IssueTimelineGetInput) (protocol.IssueTimeline, *protocol.ApiError) {
		return r.d.issue.Timeline(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointIssueCreate, r.d.issue.Create)
	bindInOutErr(r, protocol.EndpointIssueUpdate, r.d.issue.Update)
	bindInVoidErr(r, protocol.EndpointIssueDelete, func(ctx context.Context, req protocol.IssueDeleteInput) *protocol.ApiError {
		return r.d.issue.Delete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointIssuePreviewDelete, func(ctx context.Context, req protocol.IssueDeleteInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.issue.PreviewDelete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointIssueStatusUpdate, r.d.issue.UpdateStatus)
	bindInOutErr(r, protocol.EndpointIssueStatusPreviewUpdate, r.d.issue.PreviewStatusUpdate)
	bindInOut(r, protocol.EndpointIssueRetroGet, func(ctx context.Context, req protocol.IssueRetroGetInput) protocol.IssueRetroReport {
		win := protocol.RetroWindowDays7
		if req.Window != nil {
			win = *req.Window
		}
		return r.d.issue.Retro(ctx, win)
	})
	bindOut(r, protocol.EndpointIssueDigestGet, r.d.issue.Digest)
	bindOut(r, protocol.EndpointIssueTriageList, r.d.issue.TriageList)
	bindInOutErr(r, protocol.EndpointIssueTriageSuggest, r.d.issue.TriageSuggest)
	bindInOutErr(r, protocol.EndpointIssueTriageConfirm, func(ctx context.Context, req protocol.BacklogTriageConfirmInput) (protocol.AppliedIssue, *protocol.ApiError) {
		return r.d.issue.TriageConfirm(ctx, req.Id)
	})
	bindInVoidErr(r, protocol.EndpointIssueTriageDismiss, func(ctx context.Context, req protocol.BacklogTriageDismissInput) *protocol.ApiError {
		return r.d.issue.TriageDismiss(ctx, req.Id)
	})

	// ── Crons / Channels / Connectors ────────────────────────────────────────
	bindInOutErr(r, protocol.EndpointCronCreate, r.d.cron.Create)
	bindOut(r, protocol.EndpointCronList, r.d.cron.List)
	bindInVoidErr(r, protocol.EndpointCronUpdate, r.d.cron.Update)
	bindInVoidErr(r, protocol.EndpointCronDelete, func(ctx context.Context, req protocol.CronDeleteInput) *protocol.ApiError {
		return r.d.cron.Delete(ctx, req.Id)
	})
	bindInVoidErr(r, protocol.EndpointChannelMessageSend, func(ctx context.Context, req protocol.SayRequest) *protocol.ApiError {
		_, err := r.d.channel.Send(ctx, req)
		return err
	})
	bindInOutErr(r, protocol.EndpointChannelCreate, r.d.channel.Create)
	bindInVoidErr(r, protocol.EndpointChannelUpdate, r.d.channel.Update)
	bindInOutErr(r, protocol.EndpointChannelMessageList, r.d.channel.MessageList)
	bindInVoidErr(r, protocol.EndpointChannelMarkRead, r.d.channel.MarkRead)
	bindInOutErr(r, protocol.EndpointChannelMessageUpdate, r.d.channel.MessageUpdate)
	bindInVoidErr(r, protocol.EndpointChannelMessageDelete, func(ctx context.Context, req protocol.ChannelMessageDeleteInput) *protocol.ApiError {
		return r.d.channel.MessageDelete(ctx, req.Id)
	})
	bindInOut(r, protocol.EndpointChannelMessageSearch, r.d.channel.MessageSearch)
	bindInOutErr(r, protocol.EndpointChannelReactionSet, r.d.channel.ReactionSet)
	bindInOutErr(r, protocol.EndpointChannelPinSet, r.d.channel.PinSet)
	bindInOutErr(r, protocol.EndpointChannelPinList, func(ctx context.Context, req protocol.ChannelPinListInput) ([]protocol.ChatMessage, *protocol.ApiError) {
		return r.d.channel.PinList(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointChannelThreadCreate, r.d.channel.ThreadCreate)
	bindInVoidErr(r, protocol.EndpointChannelArchiveSet, r.d.channel.ArchiveSet)
	bindInVoidErr(r, protocol.EndpointChannelDelete, func(ctx context.Context, req protocol.ChannelPinListInput) *protocol.ApiError {
		return r.d.channel.Delete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointChannelPreviewDelete, func(ctx context.Context, req protocol.ChannelPinListInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.channel.PreviewDelete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointChannelDirectCreate, r.d.channel.DirectCreate)
	bindInVoidErr(r, protocol.EndpointChannelNotifySet, r.d.channel.NotifySet)
	bindInVoidErr(r, protocol.EndpointChannelMarkUnread, r.d.channel.MarkUnread)
	bindOut(r, protocol.EndpointChannelList, r.d.channel.List)
	bindOut(r, protocol.EndpointChannelUnreadList, r.d.channel.UnreadList)
	bindInVoidErr(r, protocol.EndpointChannelMemberAdd, r.d.channel.MemberAdd)
	bindInVoidErr(r, protocol.EndpointChannelMemberRemove, r.d.channel.MemberRemove)
	bindInOutErr(r, protocol.EndpointConnectorLogin, r.d.connector.Login)
	bindInOutErr(r, protocol.EndpointConnectorVerify, r.d.connector.Verify)
	bindInOutErr(r, protocol.EndpointConnectorLogout, r.d.connector.Logout)
	bindInOutErr(r, protocol.EndpointConnectorChannelSet, r.d.connector.SetChannel)
	bindInOutErr(r, protocol.EndpointConnectorOutboxClear, r.d.connector.ClearOutbox)

	// ── Media / Library / Attachments / Voice ────────────────────────────────
	bindInOutErr(r, protocol.EndpointMediaDialogueCreate, r.d.media.DialogueCreate)
	bindInOutErr(r, protocol.EndpointMediaVoiceDesignCreate, r.d.media.VoiceDesignCreate)
	bindInOutErr(r, protocol.EndpointMediaCloneCreate, r.d.media.CloneCreate)
	bindInOutErr(r, protocol.EndpointMediaTranscriptionCreate, r.d.media.TranscriptionCreate)
	bindInOutErr(r, protocol.EndpointMediaAudioResume, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
		return r.d.media.AudioResume(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaAudioPreviewCleanup, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.Preview, *protocol.ApiError) {
		return r.d.media.AudioPreviewCleanup(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaAudioCleanup, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
		return r.d.media.AudioCleanup(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaInputCreate, r.d.media.InputCreate)
	bindInOutErr(r, protocol.EndpointMediaInputAdopt, func(ctx context.Context, req protocol.MediaInputAdoptInput) (protocol.MediaInput, *protocol.ApiError) {
		return r.d.media.InputAdopt(ctx, req.Attachment)
	})
	bindOut(r, protocol.EndpointMediaInputList, r.d.media.InputList)
	bindInVoidErr(r, protocol.EndpointMediaInputDelete, func(ctx context.Context, req protocol.MediaJobRequest) *protocol.ApiError {
		return r.d.media.InputDelete(ctx, req.Id)
	})
	bindCallerInOutErr(r, protocol.EndpointMediaImageCreate, func(ctx context.Context, caller gateway.CallerContext, req protocol.MediaImageRequest) (protocol.MediaImageJob, *protocol.ApiError) {
		return r.d.media.ImageCreateWithSource(ctx, req, r.mediaSourceFromCaller(ctx, caller))
	})
	bindInOutErr(r, protocol.EndpointMediaUnderstandingCreate, r.d.media.UnderstandingCreate)
	bindInOutErr(r, protocol.EndpointMediaUnderstandingAuthorize, r.d.media.UnderstandingAuthorize)
	bindInOutErr(r, protocol.EndpointMediaUnderstandingStart, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
		return r.d.media.UnderstandingStart(ctx, req.Id)
	})
	bindCallerInOutErr(r, protocol.EndpointMediaSpeechCreate, func(ctx context.Context, caller gateway.CallerContext, req protocol.MediaSpeechRequest) (protocol.MediaSpeechJob, *protocol.ApiError) {
		return r.d.media.SpeechCreateWithSource(ctx, req, r.mediaSourceFromCaller(ctx, caller))
	})
	bindInOutErr(r, protocol.EndpointMediaSpeechResume, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaSpeechJob, *protocol.ApiError) {
		return r.d.media.SpeechResume(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaUnderstandingCleanup, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
		return r.d.media.UnderstandingCleanup(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaJobGet, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobGet(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaJobCancel, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobCancel(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaJobPreviewRelease, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.Preview, *protocol.ApiError) {
		return r.d.media.JobPreviewRelease(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaJobRelease, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobRelease(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaJobDownload, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobDownload(ctx, req.Id)
	})
	bindOut(r, protocol.EndpointMediaJobList, r.d.media.JobList)
	bindInOutErr(r, protocol.EndpointLibraryItemList, r.d.media.LibraryList)
	bindInOutErr(r, protocol.EndpointLibraryItemAdd, r.d.media.LibraryAdd)
	bindInVoidErr(r, protocol.EndpointLibraryItemDelete, func(ctx context.Context, req protocol.LibraryItemDeleteInput) *protocol.ApiError {
		return r.d.media.LibraryDelete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointAttachmentCreate, r.d.media.AttachmentCreate)
	bindInOutErr(r, protocol.EndpointAttachmentImportPath, r.d.media.AttachmentImportPath)
	bindOutErr(r, protocol.EndpointVoiceMossVerify, r.d.voice.VerifyMoss)
	bindInOutErr(r, protocol.EndpointVoiceCallStart, r.d.voice.StartCall)
	bindInOutErr(r, protocol.EndpointVoiceCallStop, r.d.voice.StopCall)
	bindInOutErr(r, protocol.EndpointVoiceCallMute, r.d.voice.MuteCall)
	bindInOutErr(r, protocol.EndpointVoiceCallSay, r.d.voice.SayCall)
	bindOut(r, protocol.EndpointVoiceCallState, func(_ context.Context) protocol.VoiceCallStatus {
		return r.d.voice.CallStatus()
	})

	// ── Notes & Entity Links ─────────────────────────────────────────────────
	bindInOutErr(r, protocol.EndpointNoteList, r.d.note.List)
	bindInOutErr(r, protocol.EndpointNoteGet, func(ctx context.Context, req protocol.NoteGetInput) (protocol.Note, *protocol.ApiError) {
		return r.d.note.Get(ctx, req.ID)
	})
	bindInOutErr(r, protocol.EndpointNoteContentGet, r.d.note.ContentGet)
	bindInOutErr(r, protocol.EndpointNoteCreate, r.d.note.Create)
	bindInOutErr(r, protocol.EndpointNoteVersionCreate, r.d.note.VersionCreate)
	bindInOutErr(r, protocol.EndpointNoteUpdate, r.d.note.Update)
	bindInVoidErr(r, protocol.EndpointNoteDelete, func(ctx context.Context, req protocol.NoteDeleteInput) *protocol.ApiError {
		return r.d.note.Delete(ctx, req.ID)
	})
	bindInOutErr(r, protocol.EndpointNoteTreeMove, r.d.note.TreeMove)
	bindInOutErr(r, protocol.EndpointNoteLinkList, r.d.note.EntityLinkList)
	bindInOutErr(r, protocol.EndpointNoteDocView, r.d.note.DocView)
	bindInOutErr(r, protocol.EndpointNoteDocAppendBlock, r.d.note.DocAppendBlock)
	bindInOutErr(r, protocol.EndpointNoteDocApplyOps, r.d.note.DocApplyOps)
	bindInOutErr(r, protocol.EndpointNoteCanvasApplyTemplate, r.d.note.CanvasApplyTemplate)
	bindInOutErr(r, protocol.EndpointNoteBaseView, r.d.note.BaseView)
	bindInOutErr(r, protocol.EndpointNoteAnnotationUpsert, r.d.note.AnnotationUpsert)
	bindOut(r, protocol.EndpointNoteTypeList, r.d.note.TypeList)
	bindInOutErr(r, protocol.EndpointNoteTypeRead, r.d.note.TypeRead)
	bindInOutErr(r, protocol.EndpointNoteFileList, r.d.note.FileList)
	bindInOutErr(r, protocol.EndpointNoteFileGet, r.d.note.FileGet)
	bindInOutErr(r, protocol.EndpointNoteFileWrite, r.d.note.FileWrite)
	bindInOutErr(r, protocol.EndpointNoteFileDelete, r.d.note.FileDelete)
	bindInOutErr(r, protocol.EndpointNoteSuggestionList, func(ctx context.Context, req protocol.NoteSuggestionListInput) ([]protocol.Suggestion, *protocol.ApiError) {
		return r.d.note.SuggestionList(ctx, req.ID)
	})
	bindInOutErr(r, protocol.EndpointNoteSuggestionCreate, r.d.note.SuggestionCreate)
	bindInOutErr(r, protocol.EndpointNoteSuggestionAccept, r.d.note.SuggestionAccept)
	bindInOutErr(r, protocol.EndpointNoteSuggestionReject, r.d.note.SuggestionReject)
	bindInOutErr(r, protocol.EndpointNoteCommentList, r.d.note.CommentList)
	bindInOutErr(r, protocol.EndpointNoteCommentCreate, r.d.note.CommentCreate)
	bindInOutErr(r, protocol.EndpointNoteCommentReply, r.d.note.CommentReply)
	bindInOutErr(r, protocol.EndpointNoteCommentResolve, r.d.note.CommentResolve)
	bindInVoidErr(r, protocol.EndpointNoteCommentDelete, r.d.note.CommentDelete)
	bindInOutErr(r, protocol.EndpointNotePresenceList, r.d.note.PresenceList)
	bindInVoidErr(r, protocol.EndpointNotePresenceUpdate, r.d.note.PresenceUpdate)
	bindInOutErr(r, protocol.EndpointNoteHistoryList, r.d.note.HistoryList)
	bindInOutErr(r, protocol.EndpointNoteHistoryPreview, r.d.note.HistoryPreview)
	bindInOutErr(r, protocol.EndpointNoteHistoryRestore, r.d.note.HistoryRestore)
	bindInOutErr(r, protocol.EndpointNoteHistoryFork, r.d.note.HistoryFork)
	bindInOutErr(r, protocol.EndpointNoteHistoryUndoOrigin, r.d.note.HistoryUndoOrigin)
	bindInOutErr(r, protocol.EndpointNoteHistoryCompact, r.d.note.HistoryCompact)
	bindInOutErr(r, protocol.EndpointNoteCoverSet, r.d.note.CoverSet)
	bindInOutErr(r, protocol.EndpointNoteAssetImport, r.d.note.AssetImport)
	bindInOutErr(r, protocol.EndpointNoteExportHtml, r.d.note.ExportHtml)
	bindInOutErr(r, protocol.EndpointNoteEmbedUnfurl, r.d.note.EmbedUnfurl)

	// ── Provider / Setting / Health / Debug / Remote / Game / Auth / User ───
	bindOut(r, protocol.EndpointProviderGet, func(context.Context) protocol.ProviderStatus { return r.d.provider.Get() })
	bindInOutErr(r, protocol.EndpointProviderUpdate, r.d.coord.UpdateProvider)
	bindInOutErr(r, protocol.EndpointProviderVerify, r.d.coord.VerifyProvider)
	bindInOutErr(r, protocol.EndpointProviderVoiceList, r.d.provider.ListVoices)
	bindOut(r, protocol.EndpointSettingGet, func(context.Context) protocol.SettingsStatus { return r.d.setting.Get() })
	bindInOut(r, protocol.EndpointSettingValidate, func(_ context.Context, req protocol.SettingsUpdate) protocol.Validation {
		return r.d.setting.Validate(req)
	})
	bindInOutErr(r, protocol.EndpointSettingUpdate, r.d.coord.UpdateSettings)
	bindOut(r, protocol.EndpointServerHealthGet, func(context.Context) protocol.Health {
		return protocol.Health{Ok: true, Version: r.d.store.Version}
	})
	bindOutErr(r, protocol.EndpointDebugSnapshot, r.d.debug.Snapshot)
	bindOutErr(r, protocol.EndpointDebugTrajectoryList, r.d.debug.TrajectoryList)
	bindInOutErr(r, protocol.EndpointDebugTrajectoryGet, r.d.debug.TrajectoryGet)
	bindInOutErr(r, protocol.EndpointDebugTrajectoryExport, r.d.debug.TrajectoryExport)
	bindInOutErr(r, protocol.EndpointDebugOverrideSet, func(_ context.Context, req debugproto.DebugOverrideConfig) (debugproto.DebugOverrideConfig, *protocol.ApiError) {
		return r.d.debug.OverrideSet(req)
	})
	bindOutErr(r, protocol.EndpointDebugBundleExport, r.d.debug.BundleExport)
	bindOut(r, protocol.EndpointRemoteStatus, r.d.remote.Status)
	bindCallerInOutErr(r, protocol.EndpointRemoteEnable, r.d.remote.Enable)
	bindCallerOutErr(r, protocol.EndpointRemoteDisable, r.d.remote.Disable)
	bindCallerOutErr(r, protocol.EndpointRemotePairCreate, r.d.remote.CreatePairCode)
	bindCallerInOutErr(r, protocol.EndpointRemotePairExchange, r.d.remote.ExchangePairCode)
	bindCallerInVoidErr(r, protocol.EndpointRemoteDeviceRevoke, r.d.remote.RevokeDevice)
	bindCallerOutErr(r, protocol.EndpointRemoteDeviceRotate, r.d.remote.RotateDeviceToken)
	bindCallerInOutErr(r, protocol.EndpointRemoteMediaSign, r.d.remote.SignMedia)
	bindCallerOutErr(r, protocol.EndpointRemoteWhoami, r.remoteWhoamiWithUser)
	bindOut(r, protocol.EndpointGameShopList, func(context.Context) protocol.FarmShopView { return r.d.game.ShopList() })
	bindInOutErr(r, protocol.EndpointGameShopBuy, r.d.game.ShopBuy)
	bindOutErr(r, protocol.EndpointAuthStatus, r.d.user.AuthStatus)
	bindInOutErr(r, protocol.EndpointAuthBootstrap, r.d.user.Bootstrap)
	bindInOutErr(r, protocol.EndpointAuthLogin, r.d.user.Login)
	bindInOutErr(r, protocol.EndpointAuthRegister, r.d.user.Register)
	bindVoidErr(r, protocol.EndpointAuthLogout, r.d.user.Logout)
	bindInVoidErr(r, protocol.EndpointAuthPasswordChange, r.d.user.ChangePassword)
	bindOutErr(r, protocol.EndpointAuthTokenList, r.d.user.TokenList)
	bindInOutErr(r, protocol.EndpointAuthTokenCreate, r.d.user.TokenCreate)
	bindInVoidErr(r, protocol.EndpointAuthTokenRevoke, func(ctx context.Context, req protocol.UserTokenRevokeRequest) *protocol.ApiError {
		return r.d.user.TokenRevoke(ctx, req.Id)
	})
	bindOutErr(r, protocol.EndpointUserMe, r.d.user.Me)
	bindOutErr(r, protocol.EndpointUserList, r.d.user.List)
	bindInOutErr(r, protocol.EndpointUserCreate, r.d.user.Create)
	bindInOutErr(r, protocol.EndpointUserUpdate, r.d.user.Update)
	bindInOutErr(r, protocol.EndpointUserProfileUpdate, r.d.user.UpdateProfile)
	bindInOutErr(r, protocol.EndpointUserInviteCreate, r.d.user.InviteCreate)
	bindOutErr(r, protocol.EndpointUserInviteList, r.d.user.InviteList)
	bindInVoidErr(r, protocol.EndpointUserInviteRevoke, func(ctx context.Context, req protocol.UserInviteRevokeRequest) *protocol.ApiError {
		return r.d.user.InviteRevoke(ctx, req.Code)
	})

	for _, id := range protocol.AllEndpointIds {
		if r.handlers[id].callJSON == nil {
			panic(fmt.Sprintf("server: router missing handler binding for %s (%d)", id.Op(), id))
		}
	}
}

func encodePair[T any](v T, apiErr *protocol.ApiError) (json.RawMessage, *protocol.ApiError) {
	if apiErr != nil {
		return nil, apiErr
	}
	return gateway.EncodeResult(v)
}

type subFilterPayload struct {
	ID        string `json:"id"`
	NoteID    string `json:"noteId"`
	ChannelID string `json:"channelId"`
	SessionID string `json:"sessionId"`
	IssueID   string `json:"issueId"`
}

func (f subFilterPayload) entityID() string {
	for _, v := range []string{f.ID, f.NoteID, f.ChannelID, f.SessionID, f.IssueID} {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func (r *Router) checkSubscribeAccess(ctx context.Context, id protocol.SubscriptionId, targetID string) *protocol.ApiError {
	if (id == protocol.SubscriptionChannelFollow || id == protocol.SubscriptionChannelReports) && targetID != "" && r.d.channel != nil {
		ch, err := r.d.store.SQL.Channel.GetChannel(ctx, targetID)
		if err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		if ch != nil {
			ok, err := r.d.channel.CanAccessChannel(ctx, actor.From(ctx), ch)
			if err != nil {
				return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
			}
			if !ok {
				return protocol.NewApiError(protocol.BizCodeForbidden, "channel access denied")
			}
		}
	}
	return nil
}

// The shared feed is the local owner's view. For a team subscriber only its
// sequence is public; project current membership and read cursors on every wake.
func (r *Router) channelSubscriptionPayload(ctx context.Context, caller gateway.CallerContext, targetID string) (int64, json.RawMessage, bool) {
	base := r.d.store.Feed.Collab().Load()
	if base == nil {
		return 0, nil, false
	}
	slice := base.Data
	if caller.Principal.Kind == gateway.PrincipalTeamUser {
		if r.d.projector == nil {
			return 0, nil, false
		}
		slice = r.d.projector.BuildCollabSliceForActor(ctx, r.actorFromCaller(caller), base.Seq)
		if targetID == "" {
			raw, err := json.Marshal(slice)
			return base.Seq, raw, err == nil
		}
	} else if targetID == "" {
		return base.Seq, json.RawMessage(base.RawJSON()), true
	}
	if slice.Chat != nil {
		for _, item := range slice.Chat.Channels {
			if item.Id == targetID {
				raw, err := json.Marshal(item)
				return base.Seq, raw, err == nil
			}
		}
	}
	return base.Seq, nil, false
}

type userAuthAdapter struct {
	svc *svcuser.Service
}

func (a userAuthAdapter) AuthenticateUserToken(ctx context.Context, token string) (gateway.UserTokenIdentity, bool) {
	if a.svc == nil {
		return gateway.UserTokenIdentity{}, false
	}
	v, ok := a.svc.AuthenticateBearerToken(ctx, token)
	if !ok {
		return gateway.UserTokenIdentity{}, false
	}
	return gateway.UserTokenIdentity{
		TokenID:     v.TokenID,
		UserID:      v.UserID,
		Handle:      v.Handle,
		DisplayName: v.DisplayName,
		Role:        v.Role,
		Scope:       v.Scope,
		Name:        v.Name,
	}, true
}

func (r *Router) actorFromCaller(caller gateway.CallerContext) actor.Context {
	isTeam := r.d.user != nil && r.d.user.IsTeamMode()
	uid := caller.UserID()
	handle := caller.Principal.UserHandle
	if handle == "" {
		handle = uid
	}
	name := caller.Principal.DisplayName
	if name == "" {
		name = "You"
	}
	return actor.Context{
		UserID:      uid,
		Handle:      handle,
		DisplayName: name,
		Role:        caller.EffectiveRole(),
		TokenID:     caller.Principal.TokenID,
		IsTeam:      isTeam,
	}
}

// UserSliceSnapshot implements gateway.UserSliceServer to project per-user CollabSlice
// and InboxSlice for authenticated team users while preserving zero-copy global reads in solo mode.
func (r *Router) UserSliceSnapshot(ctx context.Context, caller gateway.CallerContext, kind protocol.SliceKind) (feed.RawSliceSnapshot, bool) {
	if r.d.projector == nil || r.d.store == nil || r.d.store.Feed == nil {
		return feed.RawSliceSnapshot{}, false
	}
	actor := r.actorFromCaller(caller)
	switch kind {
	case protocol.SliceKindCollab:
		base := r.d.store.Feed.Collab().Load()
		var seq int64
		if base != nil {
			seq = base.Seq
		}
		slice := r.d.projector.BuildCollabSliceForActor(ctx, actor, seq)
		raw, err := json.Marshal(slice)
		if err != nil {
			return feed.RawSliceSnapshot{}, false
		}
		return feed.RawSliceSnapshot{Kind: kind, Seq: seq, JSON: string(raw)}, true
	case protocol.SliceKindInbox:
		base := r.d.store.Feed.Inbox().Load()
		var seq int64
		if base != nil {
			seq = base.Seq
		}
		slice := r.d.projector.BuildInboxSliceForActor(ctx, actor, seq)
		raw, err := json.Marshal(slice)
		if err != nil {
			return feed.RawSliceSnapshot{}, false
		}
		return feed.RawSliceSnapshot{Kind: kind, Seq: seq, JSON: string(raw)}, true
	default:
		return r.d.store.Feed.SnapshotRaw(kind)
	}
}

func (r *Router) remoteWhoamiWithUser(ctx context.Context, caller gateway.CallerContext) (protocol.RemoteWhoami, *protocol.ApiError) {
	out, apiErr := r.d.remote.Whoami(ctx, caller)
	if apiErr != nil {
		return protocol.RemoteWhoami{}, apiErr
	}
	if r.d.user != nil {
		out.TeamMode = r.d.user.IsTeamMode()
		if caller.Principal.Kind == gateway.PrincipalTeamUser || caller.Principal.Kind == gateway.PrincipalLocalOwner {
			if me, err := r.d.user.Me(ctx); err == nil {
				out.User = &me
			}
		}
	}
	return out, nil
}

func (r *Router) mediaSourceFromCaller(ctx context.Context, caller gateway.CallerContext) protocol.MediaSource {
	switch caller.Caller {
	case protocol.CallerOrchestrator, protocol.CallerSession:
		ch := "general"
		if r.d.channel != nil {
			if def := strings.TrimSpace(r.d.channel.DefaultChannelID(ctx)); def != "" {
				ch = def
			}
		}
		agent := protocol.DefaultOrchestrator
		if r.d.channel != nil {
			for _, id := range r.d.channel.ActiveAgentMemberIDs(ctx, ch) {
				if r.d.agent == nil {
					agent = id
					break
				}
				if ag, ok := r.d.agent.ResolveChannelAgent(ctx, id); ok {
					agent = ag.Id
					break
				}
			}
		}
		if agent == protocol.DefaultOrchestrator && r.d.agent != nil {
			if ag, ok := r.d.agent.FirstEnabledAgent(ctx); ok {
				agent = ag.Id
			}
		}
		return protocol.MediaSourceOrchestrator(agent, ch)
	default:
		return protocol.MediaSourceUser()
	}
}
