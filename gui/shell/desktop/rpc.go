package shell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// CallRPC invokes a typed protocol.EndpointId through s.Bridge and decodes the JSON response into Resp.
func CallRPC[Resp any](ctx context.Context, s *Shell, ep protocol.EndpointId, req any) (Resp, error) {
	var zero Resp
	if s == nil || s.Bridge == nil {
		return zero, errors.New("shell: nil shell or bridge")
	}
	return bridge.CallEndpoint[Resp](ctx, s.Bridge, ep, req)
}

// CallRPCOp invokes a raw RPC operation name through s.Bridge and decodes the JSON response into Resp.
func CallRPCOp[Resp any](ctx context.Context, s *Shell, op string, req any) (Resp, error) {
	var zero Resp
	if s == nil || s.Bridge == nil {
		return zero, errors.New("shell: nil shell or bridge")
	}
	return bridge.CallJSON[Resp](ctx, s.Bridge, op, req)
}

// CallRPCAsync invokes a typed protocol.EndpointId via s.RunRPCAsync and decodes the JSON response into Resp.
func CallRPCAsync[Resp any](
	s *Shell,
	name string,
	timeout time.Duration,
	ep protocol.EndpointId,
	req any,
	onDone func(Resp, error),
) {
	if s == nil {
		return
	}
	s.RunRPCAsync(name, timeout, ep.Op(), req, func(reply bridge.CallReply, err error) {
		var zero Resp
		if err != nil {
			if onDone != nil {
				onDone(zero, err)
			}
			return
		}
		if len(reply.Payload) == 0 {
			if onDone != nil {
				onDone(zero, nil)
			}
			return
		}
		var out Resp
		if uErr := json.Unmarshal(reply.Payload, &out); uErr != nil {
			if onDone != nil {
				onDone(zero, fmt.Errorf("shell: decode %s response: %w", ep.Op(), uErr))
			}
			return
		}
		if onDone != nil {
			onDone(out, nil)
		}
	})
}
