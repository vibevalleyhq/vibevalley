package shell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"vibevalley.dev/vibevalley/internal/client/bridge"
)

// CallServer invokes a typed protocol endpoint (EndpointId or NativeEndpointId) through s.Bridge and decodes the JSON response into Resp.
func CallServer[Resp any, EP interface{ Op() string }](ctx context.Context, s *Shell, ep EP, req any) (Resp, error) {
	var zero Resp
	if s == nil || s.Bridge == nil {
		return zero, errors.New("shell: nil shell or bridge")
	}
	return bridge.CallJSON[Resp](ctx, s.Bridge, ep.Op(), req)
}

// RequestServer invokes a typed protocol endpoint (EndpointId or NativeEndpointId) via s.RunServerAction and decodes the JSON response into Resp.
func RequestServer[Resp any, EP interface{ Op() string }](
	s *Shell,
	name string,
	timeout time.Duration,
	ep EP,
	req any,
	onDone func(Resp, error),
) {
	if s == nil {
		return
	}
	s.RunServerAction(name, timeout, ep.Op(), req, func(reply bridge.CallReply, err error) {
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
