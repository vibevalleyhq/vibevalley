package bridge

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// Call invokes a compile-time typed protocol.Descriptor[Req, Resp] over b.
// In ModeEmbedded with a DirectInProcTransport, whitelisted endpoints execute
// directly in-process with zero JSON serialization; remote mode and non-fast-path
// endpoints transparently fall back to CallRaw + json.Unmarshal.
func (b *Bridge) Call[Req, Resp any](ctx context.Context, d protocol.Descriptor[Req, Resp], req Req) (Resp, error) {
	var payload any = req
	if _, noIn := payload.(protocol.NoInput); noIn {
		payload = nil
	}
	resp, _, err := callTyped[Resp](ctx, b, d.Op(), payload)
	return resp, err
}

// CallVoid invokes a void protocol.Descriptor[Req, protocol.NoOutput] over b.
func (b *Bridge) CallVoid[Req any](ctx context.Context, d protocol.Descriptor[Req, protocol.NoOutput], req Req) error {
	_, err := b.Call(ctx, d, req)
	return err
}
