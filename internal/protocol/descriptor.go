package protocol

import (
	"encoding/json"
	"fmt"
)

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

// Define registers one RPC endpoint in the global protocol registry and returns its
// typed Descriptor[Req, Resp]. Calling Define once at package-var initialization time:
//  1. derives typed NoInput / NoOutput flags from Req / Resp,
//  2. assigns the next sequential EndpointId in declaration order,
//  3. appends to AllEndpointIds and Endpoints,
//  4. registers endpointIdByOp[spec.Op] = id,
//  5. registers the response JSON validator derived from Resp (void null check for NoOutput).
func Define[Req, Resp any](spec Endpoint) Descriptor[Req, Resp] {
	spec.NoInput = isNoInput[Req]()
	spec.NoOutput = isNoOutput[Resp]()
	id := registerEndpoint(spec, resultCheckerFor[Resp]())
	return Descriptor[Req, Resp]{id: id, spec: spec}
}

// DefineExternal registers an RPC endpoint whose typed Req/Resp Go structs live
// in a subpackage (such as internal/protocol/debug). The subpackage binds concrete
// types and registers its typed response validator via BindExternal.
func DefineExternal(spec Endpoint) Descriptor[json.RawMessage, json.RawMessage] {
	spec.NoInput = spec.Input == ""
	spec.NoOutput = spec.Result == ""
	id := registerEndpoint(spec, nil)
	return Descriptor[json.RawMessage, json.RawMessage]{id: id, spec: spec}
}

// BindExternal specializes an external Descriptor created by DefineExternal with
// concrete Req/Resp Go types from a subpackage and updates the unified endpoint
// registry's typed NoInput/NoOutput flags and response validator.
func BindExternal[Req, Resp any](base Descriptor[json.RawMessage, json.RawMessage]) Descriptor[Req, Resp] {
	spec := bindExternalEndpoint(base.id, isNoInput[Req](), isNoOutput[Resp](), resultCheckerFor[Resp]())
	return Descriptor[Req, Resp]{id: base.id, spec: spec}
}

// NewDescriptor constructs a standalone typed Descriptor without mutating the global
// RPC endpoint registry (used for unit test stubs).
func NewDescriptor[Req, Resp any](id EndpointId, spec Endpoint) Descriptor[Req, Resp] {
	spec.NoInput = isNoInput[Req]()
	spec.NoOutput = isNoOutput[Resp]()
	return Descriptor[Req, Resp]{id: id, spec: spec}
}

func isNoInput[Req any]() bool {
	var zero Req
	_, ok := any(zero).(NoInput)
	return ok
}

func isNoOutput[Resp any]() bool {
	var zero Resp
	_, ok := any(zero).(NoOutput)
	return ok
}

func resultCheckerFor[Resp any]() func(op string, raw json.RawMessage) error {
	if isNoOutput[Resp]() {
		return checkVoidResult
	}
	return decodeRelayPayload[Resp]
}

func checkVoidResult(op string, raw json.RawMessage) error {
	if isNullJSON(raw) {
		return nil
	}
	return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
}

// ID returns the endpoint's EndpointId.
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
