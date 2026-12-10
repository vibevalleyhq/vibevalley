package server

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/pkg/core"
)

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
