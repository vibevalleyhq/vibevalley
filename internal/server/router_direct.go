package server

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/kit/core"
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
	if !ok {
		return nil, nil, false
	}
	if !isDirectEndpoint(epID) {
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

	switch epID {
	case protocol.EndpointSessionEventList:
		in, ok := directArg[protocol.SessionEventListInput](req)
		if !ok {
			return nil, nil, false
		}
		res, apiErr := r.d.agent.SessionEventList(ctx, in)
		return finish(res, apiErr)
	case protocol.EndpointSessionList:
		in, ok := directArg[protocol.SessionListInput](req)
		if !ok {
			return nil, nil, false
		}
		return finish(r.d.agent.SessionList(ctx, in), nil)
	case protocol.EndpointSessionGet:
		in, ok := directArg[protocol.SessionGetInput](req)
		if !ok {
			return nil, nil, false
		}
		res, apiErr := r.d.agent.SessionGet(ctx, in.Id)
		return finish(res, apiErr)
	case protocol.EndpointIssueList:
		in, ok := directArg[protocol.IssueFilter](req)
		if !ok {
			return nil, nil, false
		}
		return finish(r.d.issue.List(ctx, in), nil)
	case protocol.EndpointIssueGet:
		in, ok := directArg[protocol.IssueGetInput](req)
		if !ok {
			return nil, nil, false
		}
		res, apiErr := r.d.issue.Get(ctx, in.Id)
		return finish(res, apiErr)
	case protocol.EndpointChannelList:
		return finish(r.d.channel.List(ctx), nil)
	case protocol.EndpointChannelUnreadList:
		return finish(r.d.channel.UnreadList(ctx), nil)
	case protocol.EndpointChannelMessageList:
		in, ok := directArg[protocol.ChannelMessageListInput](req)
		if !ok {
			return nil, nil, false
		}
		res, apiErr := r.d.channel.MessageList(ctx, in)
		return finish(res, apiErr)
	case protocol.EndpointNoteList:
		in, ok := directArg[protocol.NoteListRequest](req)
		if !ok {
			return nil, nil, false
		}
		res, apiErr := r.d.note.List(ctx, in)
		return finish(res, apiErr)
	case protocol.EndpointNoteGet:
		in, ok := directArg[protocol.NoteGetInput](req)
		if !ok {
			return nil, nil, false
		}
		res, apiErr := r.d.note.Get(ctx, in.ID)
		return finish(res, apiErr)
	case protocol.EndpointAgentList:
		return finish(r.d.agent.List(ctx), nil)
	case protocol.EndpointRuntimeList:
		return finish(r.d.agent.RuntimeList(ctx), nil)
	case protocol.EndpointRepoList:
		return finish(r.d.repo.List(ctx), nil)
	case protocol.EndpointProjectList:
		return finish(r.d.project.List(ctx), nil)
	default:
		return nil, nil, false
	}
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
