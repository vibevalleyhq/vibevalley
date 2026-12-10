package server

import (
	"context"
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

func (r *Router) dispatchProjectEndpoint(ctx context.Context, id protocol.EndpointId, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
	switch id {
	case protocol.EndpointProjectList:
		return gateway.EncodeResult(r.d.project.List(ctx))
	case protocol.EndpointProjectCreate:
		req, err := gateway.DecodeInput[protocol.ProjectCreateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.project.Create(ctx, req))
	case protocol.EndpointProjectUpdate:
		req, err := gateway.DecodeInput[protocol.ProjectUpdateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.project.Update(ctx, req))
	case protocol.EndpointProjectDelete:
		req, err := gateway.DecodeInput[protocol.ProjectDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.project.Delete(ctx, req.Id)
	default:
		return nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unknown project endpoint")
	}
}
