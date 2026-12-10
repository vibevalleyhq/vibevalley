package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// CallJSON invokes op on b with reqPayload and decodes the JSON response payload into Resp.
func CallJSON[Resp any](ctx context.Context, b *Bridge, op string, reqPayload any) (Resp, error) {
	var zero Resp
	if b == nil {
		return zero, errors.New("bridge: nil bridge")
	}
	reply, err := b.Call(ctx, op, reqPayload)
	if err != nil {
		return zero, err
	}
	if len(reply.Payload) == 0 {
		return zero, nil
	}
	var out Resp
	if err := json.Unmarshal(reply.Payload, &out); err != nil {
		return zero, fmt.Errorf("bridge: decode %s response: %w", op, err)
	}
	return out, nil
}

// CallEndpoint invokes a typed protocol.EndpointId on b and decodes the JSON response payload into Resp.
func CallEndpoint[Resp any](ctx context.Context, b *Bridge, ep protocol.EndpointId, reqPayload any) (Resp, error) {
	return CallJSON[Resp](ctx, b, ep.Op(), reqPayload)
}
