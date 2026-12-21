package protocol

// NoInput is the typed placeholder for RPC endpoints that take no request payload.
type NoInput struct{}

// NoOutput is the typed placeholder for void RPC endpoints that return no response payload.
type NoOutput struct{}

// Descriptor binds an EndpointId and its wire Endpoint spec to its compile-time
// request (Req) and response (Resp) Go types so server Router bindings and client
// Bridge.Call invocations share a single compile-time contract.
type Descriptor[Req, Resp any] struct {
	id   EndpointId
	spec Endpoint
}

// Define constructs a typed Descriptor for id and spec.
func Define[Req, Resp any](id EndpointId, spec Endpoint) Descriptor[Req, Resp] {
	return Descriptor[Req, Resp]{id: id, spec: spec}
}

// ID returns the endpoint's compile-time exhaustive EndpointId.
func (d Descriptor[Req, Resp]) ID() EndpointId { return d.id }

// Op returns the endpoint's canonical wire operation string (e.g. "setting.get").
func (d Descriptor[Req, Resp]) Op() string {
	if d.spec.Op != "" {
		return d.spec.Op
	}
	return d.id.Op()
}

// Spec returns the endpoint's wire Endpoint metadata.
func (d Descriptor[Req, Resp]) Spec() Endpoint {
	if d.spec.Op != "" {
		return d.spec
	}
	return d.id.Spec()
}
