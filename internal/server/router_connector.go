package server

import (
	"context"
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

func (r *Router) dispatchConnector(ctx context.Context, ep protocol.EndpointId, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
	switch ep {
	case protocol.EndpointConnectorLogin:
		req, err := gateway.DecodeInput[protocol.ConnectorLoginInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.connector.Login(ctx, req))
	case protocol.EndpointConnectorVerify:
		req, err := gateway.DecodeInput[protocol.ConnectorVerifyInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.connector.Verify(ctx, req))
	case protocol.EndpointConnectorLogout:
		req, err := gateway.DecodeInput[protocol.ConnectorLogoutInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.connector.Logout(ctx, req))
	case protocol.EndpointConnectorChannelSet:
		req, err := gateway.DecodeInput[protocol.ConnectorChannelSetInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.connector.SetChannel(ctx, req))
	case protocol.EndpointConnectorOutboxClear:
		req, err := gateway.DecodeInput[protocol.ConnectorOutboxClearInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.connector.ClearOutbox(ctx, req))
	default:
		return nil, protocol.NewApiError(protocol.BizCodeNotFound, "unknown connector endpoint")
	}
}
