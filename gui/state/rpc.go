package state

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"vibevalley.dev/vibevalley/internal/client/bridge"
)

// CallRPC invokes a typed protocol endpoint (Descriptor, EndpointId, or NativeEndpointId) through s.Bridge.
func CallRPC[Resp any, EP interface{ Op() string }](ctx context.Context, s *App, ep EP, req any) (Resp, error) {
	var zero Resp
	if s == nil || s.Bridge == nil {
		return zero, errors.New("state: nil app or bridge")
	}
	resp, _, err := bridge.CallTyped[Resp](ctx, s.Bridge, ep.Op(), req)
	return resp, err
}

// CallRPCAsync invokes a typed protocol endpoint (EndpointId or NativeEndpointId) via s.RunRPCAsync
// and decodes the JSON response into Resp on the UI thread.
func CallRPCAsync[Resp any, EP interface{ Op() string }](
	s *App,
	name string,
	timeout time.Duration,
	ep EP,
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
				onDone(zero, fmt.Errorf("state: decode %s response: %w", ep.Op(), uErr))
			}
			return
		}
		if onDone != nil {
			onDone(out, nil)
		}
	})
}
