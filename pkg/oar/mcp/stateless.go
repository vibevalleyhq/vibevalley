package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// HttpHeaders holds SEP-2243 Routable Streamable HTTP headers extracted from an incoming HTTP request.
type HttpHeaders struct {
	ProtocolVersion string
	Method          string
	Name            string
	CallerHint      string
}

// ValidatedHttpBody is the result of validating an incoming Streamable HTTP JSON body against HttpHeaders.
type ValidatedHttpBody struct {
	Requests           []RpcRequest
	IsBatch            bool
	NegotiatedProtocol string
	Cacheable          bool
}

// HttpValidationError represents a validation failure produced before invoking the MCP handler.
type HttpValidationError struct {
	Status   int
	Response RpcResponse
	Headers  ResponseHeaders
}

// ResponseHeaders are the HTTP response headers emitted for Streamable HTTP replies.
type ResponseHeaders struct {
	ProtocolVersion string
	CacheControl    string
}

// HttpReply is the complete HTTP response produced by DispatchHTTP.
type HttpReply struct {
	Status  int
	Headers ResponseHeaders
	Body    string
}

// ParseHttpHeaders extracts MCP-Protocol-Version, Mcp-Method, Mcp-Name, and caller hints
// case-insensitively from an http.Header map.
func ParseHttpHeaders(headers http.Header) HttpHeaders {
	if len(headers) == 0 {
		return HttpHeaders{}
	}
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	pairs := make([][2]string, 0, len(headers))
	for _, k := range keys {
		for _, v := range headers[k] {
			pairs = append(pairs, [2]string{k, v})
		}
	}
	return ParseHttpHeaderPairs(pairs)
}

// ParseHttpHeaderPairs extracts SEP-2243 headers case-insensitively from ordered (key, value) pairs.
func ParseHttpHeaderPairs(pairs [][2]string) HttpHeaders {
	var out HttpHeaders
	var runtimeHint string
	var uaHint string
	for _, pair := range pairs {
		key := pair[0]
		trimmed := strings.TrimSpace(pair[1])
		if trimmed == "" {
			continue
		}
		switch {
		case strings.EqualFold(key, HeaderProtocolVersion):
			out.ProtocolVersion = trimmed
		case strings.EqualFold(key, HeaderMethod):
			out.Method = trimmed
		case strings.EqualFold(key, HeaderName):
			out.Name = trimmed
		case strings.EqualFold(key, "x-vibevalley-agent"):
			out.CallerHint = trimmed
		case strings.EqualFold(key, "x-vibevalley-runtime"):
			runtimeHint = trimmed
		case strings.EqualFold(key, "user-agent"):
			uaHint = trimmed
		}
	}
	if out.CallerHint == "" {
		if runtimeHint != "" {
			out.CallerHint = runtimeHint
		} else {
			out.CallerHint = uaHint
		}
	}
	return out
}

// Validate checks present routing headers against a single parsed RpcRequest.
//
// Missing headers are permitted so legacy HTTP clients continue working unchanged.
// Any present header that disagrees with the JSON-RPC body returns -32020 (ErrHeaderMismatch).
func (h HttpHeaders) Validate(req *RpcRequest) *RpcError {
	meta := req.Meta()

	if h.ProtocolVersion != "" {
		if metaVer := strings.TrimSpace(meta.ProtocolVersion); metaVer != "" && h.ProtocolVersion != metaVer {
			return HeaderMismatch(
				HeaderProtocolVersion,
				metaVer,
				h.ProtocolVersion,
				fmt.Sprintf("%s header '%s' does not match _meta protocolVersion '%s'", HeaderProtocolVersion, h.ProtocolVersion, metaVer),
			)
		}
		if initVer := req.InitializeProtocolVersion(); initVer != "" && h.ProtocolVersion != initVer {
			return HeaderMismatch(
				HeaderProtocolVersion,
				initVer,
				h.ProtocolVersion,
				fmt.Sprintf("%s header '%s' does not match initialize protocolVersion '%s'", HeaderProtocolVersion, h.ProtocolVersion, initVer),
			)
		}
	}

	if h.Method != "" {
		bodyMethod := strings.TrimSpace(req.Method)
		if h.Method != bodyMethod {
			return HeaderMismatch(
				HeaderMethod,
				bodyMethod,
				h.Method,
				fmt.Sprintf("%s header '%s' does not match JSON-RPC method '%s'", HeaderMethod, h.Method, bodyMethod),
			)
		}
	}

	if h.Name != "" {
		bodyName := req.TargetName()
		if bodyName != h.Name {
			display := bodyName
			if display == "" {
				display = "<none>"
			}
			return HeaderMismatch(
				HeaderName,
				bodyName,
				h.Name,
				fmt.Sprintf("%s header '%s' does not match request target name '%s'", HeaderName, h.Name, display),
			)
		}
	}

	return nil
}

// ValidateRawJSON parses and validates a single JSON-RPC message or JSON-RPC batch against SEP-2243 headers.
func (h HttpHeaders) ValidateRawJSON(rawJSON string) (*ValidatedHttpBody, *HttpValidationError) {
	fallbackProto := h.ProtocolVersion
	if fallbackProto == "" {
		fallbackProto = ProtocolStateless
	}

	var parsed json.RawMessage
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return nil, &HttpValidationError{
			Status:   http.StatusBadRequest,
			Response: ErrResponse(NullID(), ParseError(fmt.Sprintf("parse error: %v", err))),
			Headers: ResponseHeaders{
				ProtocolVersion: fallbackProto,
				CacheControl:    "no-store",
			},
		}
	}

	trimmed := bytes.TrimSpace(parsed)
	var requests []RpcRequest
	isBatch := false

	if len(trimmed) > 0 && trimmed[0] == '[' {
		isBatch = true
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, &HttpValidationError{
				Status:   http.StatusBadRequest,
				Response: ErrResponse(NullID(), InvalidRequest(fmt.Sprintf("invalid batch: %v", err))),
				Headers: ResponseHeaders{
					ProtocolVersion: fallbackProto,
					CacheControl:    "no-store",
				},
			}
		}
		requests = make([]RpcRequest, 0, len(items))
		for _, item := range items {
			req, err := unmarshalRpcRequest(item)
			if err != nil {
				return nil, &HttpValidationError{
					Status:   http.StatusBadRequest,
					Response: ErrResponse(NullID(), InvalidRequest(fmt.Sprintf("invalid batch item: %v", err))),
					Headers: ResponseHeaders{
						ProtocolVersion: fallbackProto,
						CacheControl:    "no-store",
					},
				}
			}
			requests = append(requests, req)
		}
	} else {
		req, err := unmarshalRpcRequest(trimmed)
		if err != nil {
			return nil, &HttpValidationError{
				Status:   http.StatusBadRequest,
				Response: ErrResponse(NullID(), InvalidRequest(fmt.Sprintf("invalid request: %v", err))),
				Headers: ResponseHeaders{
					ProtocolVersion: fallbackProto,
					CacheControl:    "no-store",
				},
			}
		}
		requests = []RpcRequest{req}
	}

	for i := range requests {
		req := &requests[i]
		if rpcErr := h.Validate(req); rpcErr != nil {
			negotiated := h.ProtocolVersion
			if negotiated == "" {
				negotiated = req.Meta().ProtocolVersion
			}
			if negotiated == "" {
				negotiated = ProtocolStateless
			}
			return nil, &HttpValidationError{
				Status:   http.StatusBadRequest,
				Response: ErrResponse(req.effectiveID(), rpcErr),
				Headers: ResponseHeaders{
					ProtocolVersion: negotiated,
					CacheControl:    "no-store",
				},
			}
		}
	}

	negotiatedProtocol := negotiateResponseProtocol(h, requests)
	cacheable := !isBatch && len(requests) > 0 && isCacheableMethod(strings.TrimSpace(requests[0].Method))

	return &ValidatedHttpBody{
		Requests:           requests,
		IsBatch:            isBatch,
		NegotiatedProtocol: negotiatedProtocol,
		Cacheable:          cacheable,
	}, nil
}

func unmarshalRpcRequest(raw json.RawMessage) (RpcRequest, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return RpcRequest{}, fmt.Errorf("expected JSON object")
	}
	var req RpcRequest
	if err := json.Unmarshal(trimmed, &req); err != nil {
		return RpcRequest{}, err
	}
	return req, nil
}

func isCacheableMethod(method string) bool {
	switch method {
	case "server/discover", "skills/list", "skills/get":
		return true
	default:
		return false
	}
}

func negotiateResponseProtocol(headers HttpHeaders, requests []RpcRequest) string {
	if headers.ProtocolVersion != "" && IsSupportedProtocol(headers.ProtocolVersion) {
		return headers.ProtocolVersion
	}
	for i := range requests {
		req := &requests[i]
		if ver := strings.TrimSpace(req.Meta().ProtocolVersion); ver != "" && IsSupportedProtocol(ver) {
			return ver
		}
		if ver := req.InitializeProtocolVersion(); ver != "" {
			return ver
		}
	}
	for i := range requests {
		if strings.TrimSpace(requests[i].Method) == "initialize" {
			return ProtocolLegacy
		}
	}
	return ProtocolStateless
}

type responseProtocolProbe struct {
	Result struct {
		ProtocolVersion string `json:"protocolVersion"`
	} `json:"result"`
}

// BuildResponseHeaders computes MCP-Protocol-Version and Cache-Control response headers for an HTTP reply.
func BuildResponseHeaders(validated *ValidatedHttpBody, responseJSON string) ResponseHeaders {
	protocolVersion := ProtocolStateless
	cacheControl := "no-store"
	if validated != nil {
		protocolVersion = validated.NegotiatedProtocol
		if validated.Cacheable {
			cacheControl = "private, max-age=60"
		}
	}
	if responseJSON != "" {
		var probe responseProtocolProbe
		if err := json.Unmarshal([]byte(responseJSON), &probe); err == nil {
			if ver := strings.TrimSpace(probe.Result.ProtocolVersion); ver != "" {
				protocolVersion = ver
			}
		}
	}
	return ResponseHeaders{
		ProtocolVersion: protocolVersion,
		CacheControl:    cacheControl,
	}
}

func resolveHandlerSkills(ctx context.Context, handler McpHandler, reqCtx *RequestContext) *SkillCatalog {
	if catalog := handler.ResolveSkills(ctx, reqCtx); catalog != nil {
		return catalog
	}
	return handler.Skills()
}

type toolsListPayload struct {
	Tools []ToolDef `json:"tools"`
}

type resourcesListPayload struct {
	Resources []ResourceDef `json:"resources"`
}

type resourceTemplatesListPayload struct {
	ResourceTemplates []ResourceTemplateDef `json:"resourceTemplates"`
}

type resourceReadPayload struct {
	Contents []ResourceContent `json:"contents"`
}

type skillsListPayload struct {
	Skills []SkillDef `json:"skills"`
}

// DispatchRequest dispatches a single decoded RpcRequest through handler using SEP-2575 stateless
// semantics with full backward compatibility for legacy `initialize` / `notifications/initialized` / `ping`.
//
// Returns nil for JSON-RPC notifications (omitted or null `id`).
func DispatchRequest(ctx context.Context, handler McpHandler, baseCtx *RequestContext, req RpcRequest) *RpcResponse {
	isNotification := req.IsNotification()
	id := req.effectiveID()

	if req.JSONRPC != "" && req.JSONRPC != JSONRPCVersion {
		if isNotification {
			return nil
		}
		resp := ErrResponse(id, InvalidRequest(fmt.Sprintf("unsupported jsonrpc version: %s", req.JSONRPC)))
		return &resp
	}

	method := strings.TrimSpace(req.Method)
	if method == "" {
		if isNotification {
			return nil
		}
		resp := ErrResponse(id, InvalidRequest("missing JSON-RPC method"))
		return &resp
	}

	if isNotification {
		return nil
	}

	reqCtx := buildMcpRequestContext(baseCtx, req)
	resp := dispatchMcpMethod(ctx, handler, &reqCtx, id, method, req.Params)
	return &resp
}

func buildMcpRequestContext(baseCtx *RequestContext, req RpcRequest) RequestContext {
	var reqCtx RequestContext
	if baseCtx != nil {
		reqCtx = *baseCtx
	}
	meta := req.Meta()
	if reqCtx.ProtocolVersion == "" {
		reqCtx.ProtocolVersion = meta.ProtocolVersion
	}
	reqCtx.Meta = meta
	return reqCtx
}

func dispatchMcpMethod(ctx context.Context, handler McpHandler, reqCtx *RequestContext, id RpcId, method string, params json.RawMessage) RpcResponse {
	switch method {
	case "server/discover":
		return dispatchServerDiscover(id, handler)
	case "initialize":
		return dispatchInitialize(ctx, id, handler, reqCtx, params)
	case "notifications/initialized", "ping":
		return OkResponse(id, json.RawMessage("{}"))
	case "tools/list":
		return dispatchToolsList(ctx, id, handler, reqCtx)
	case "tools/call":
		return dispatchToolsCall(ctx, id, handler, reqCtx, params)
	case "resources/list":
		return dispatchResourcesList(ctx, id, handler, reqCtx)
	case "resources/templates/list":
		return dispatchResourceTemplatesList(ctx, id, handler, reqCtx)
	case "resources/read":
		return dispatchResourcesRead(ctx, id, handler, reqCtx, params)
	case "skills/list":
		return dispatchSkillsList(ctx, id, handler, reqCtx, params)
	case "skills/get":
		return dispatchSkillsGet(ctx, id, handler, reqCtx, params)
	default:
		return ErrResponse(id, MethodNotFound(method))
	}
}

func dispatchServerDiscover(id RpcId, handler McpHandler) RpcResponse {
	supported := handler.SupportedProtocols()
	if supported == nil {
		supported = []string{}
	}
	return OkTypedResponse(id, ServerDiscoverResult{
		SupportedProtocolVersions: supported,
		Capabilities:              handler.Capabilities(),
		ServerInfo:                handler.ServerInfo(),
		Stateless:                 true,
	})
}

func dispatchInitialize(ctx context.Context, id RpcId, handler McpHandler, reqCtx *RequestContext, params json.RawMessage) RpcResponse {
	var initParams InitializeParams
	if len(params) > 0 {
		_ = json.Unmarshal(params, &initParams)
	}
	negotiated := strings.TrimSpace(initParams.ProtocolVersion)
	if negotiated == "" {
		negotiated = ProtocolLegacy
	}
	return OkTypedResponse(id, InitializeResult{
		ProtocolVersion: negotiated,
		Capabilities:    handler.Capabilities(),
		ServerInfo:      handler.ServerInfo(),
		Instructions:    strings.TrimSpace(handler.ResolveInstructions(ctx, reqCtx)),
	})
}

func dispatchToolsList(ctx context.Context, id RpcId, handler McpHandler, reqCtx *RequestContext) RpcResponse {
	tools, rpcErr := handler.ListTools(ctx, reqCtx)
	if rpcErr != nil {
		return ErrResponse(id, rpcErr)
	}
	if tools == nil {
		tools = []ToolDef{}
	}
	return OkTypedResponse(id, toolsListPayload{Tools: tools})
}

func dispatchToolsCall(ctx context.Context, id RpcId, handler McpHandler, reqCtx *RequestContext, params json.RawMessage) RpcResponse {
	var call ToolCallParams
	trimmedParams := bytes.TrimSpace(params)
	if len(trimmedParams) > 0 {
		if trimmedParams[0] != '{' {
			return ErrResponse(id, InvalidParams("invalid tools/call params: expected JSON object"))
		}
		if err := json.Unmarshal(trimmedParams, &call); err != nil {
			return ErrResponse(id, InvalidParams(fmt.Sprintf("invalid tools/call params: %v", err)))
		}
	}
	toolName := strings.TrimSpace(call.Name)
	if toolName == "" {
		return ErrResponse(id, InvalidParams("tools/call requires a non-empty tool name"))
	}
	args := bytes.TrimSpace(call.Arguments)
	if len(args) == 0 || args[0] != '{' {
		args = json.RawMessage("{}")
	}
	result, rpcErr := handler.CallTool(ctx, reqCtx, toolName, args)
	if rpcErr != nil {
		return ErrResponse(id, rpcErr)
	}
	return OkTypedResponse(id, result)
}

func dispatchResourcesList(ctx context.Context, id RpcId, handler McpHandler, reqCtx *RequestContext) RpcResponse {
	resources, rpcErr := handler.ListResources(ctx, reqCtx)
	if rpcErr != nil {
		return ErrResponse(id, rpcErr)
	}
	if resources == nil {
		resources = []ResourceDef{}
	}
	if catalog := resolveHandlerSkills(ctx, handler, reqCtx); catalog != nil {
		resources = appendUniqueSkillResources(resources, catalog.AsResources())
	}
	return OkTypedResponse(id, resourcesListPayload{Resources: resources})
}

func appendUniqueSkillResources(resources, skillResources []ResourceDef) []ResourceDef {
	for _, skillRes := range skillResources {
		exists := slices.ContainsFunc(resources, func(existing ResourceDef) bool {
			return existing.URI == skillRes.URI
		})
		if !exists {
			resources = append(resources, skillRes)
		}
	}
	return resources
}

func dispatchResourceTemplatesList(ctx context.Context, id RpcId, handler McpHandler, reqCtx *RequestContext) RpcResponse {
	templates, rpcErr := handler.ListResourceTemplates(ctx, reqCtx)
	if rpcErr != nil {
		return ErrResponse(id, rpcErr)
	}
	if templates == nil {
		templates = []ResourceTemplateDef{}
	}
	if catalog := resolveHandlerSkills(ctx, handler, reqCtx); catalog != nil {
		templates = appendUniqueSkillTemplates(templates, catalog.AsResourceTemplates())
	}
	return OkTypedResponse(id, resourceTemplatesListPayload{ResourceTemplates: templates})
}

func appendUniqueSkillTemplates(templates, skillTemplates []ResourceTemplateDef) []ResourceTemplateDef {
	for _, skillTpl := range skillTemplates {
		exists := slices.ContainsFunc(templates, func(existing ResourceTemplateDef) bool {
			return existing.URITemplate == skillTpl.URITemplate
		})
		if !exists {
			templates = append(templates, skillTpl)
		}
	}
	return templates
}

func dispatchResourcesRead(ctx context.Context, id RpcId, handler McpHandler, reqCtx *RequestContext, params json.RawMessage) RpcResponse {
	var readParams ResourceReadParams
	if len(params) > 0 {
		_ = json.Unmarshal(params, &readParams)
	}
	uri := strings.TrimSpace(readParams.URI)
	if uri == "" {
		return ErrResponse(id, InvalidParams("missing resource uri"))
	}
	if IsSkillURI(uri) {
		return dispatchSkillResourceRead(ctx, id, handler, reqCtx, uri)
	}
	content, rpcErr := handler.ReadResource(ctx, reqCtx, uri)
	if rpcErr != nil {
		return ErrResponse(id, rpcErr)
	}
	return OkTypedResponse(id, resourceReadPayload{Contents: []ResourceContent{content}})
}

func dispatchSkillResourceRead(ctx context.Context, id RpcId, handler McpHandler, reqCtx *RequestContext, uri string) RpcResponse {
	if rpcErr := handler.AuthorizeRead(ctx, reqCtx); rpcErr != nil {
		return ErrResponse(id, rpcErr)
	}
	if catalog := resolveHandlerSkills(ctx, handler, reqCtx); catalog != nil {
		if content, ok := catalog.ReadResource(uri); ok {
			return OkTypedResponse(id, resourceReadPayload{Contents: []ResourceContent{content}})
		}
	}
	return ErrResponse(id, ResourceNotFound(fmt.Sprintf("skill not found: %s", uri)))
}

func dispatchSkillsList(ctx context.Context, id RpcId, handler McpHandler, reqCtx *RequestContext, params json.RawMessage) RpcResponse {
	if rpcErr := handler.AuthorizeRead(ctx, reqCtx); rpcErr != nil {
		return ErrResponse(id, rpcErr)
	}
	var listParams SkillListParams
	if len(params) > 0 {
		_ = json.Unmarshal(params, &listParams)
	}
	skills := []SkillDef{}
	if catalog := resolveHandlerSkills(ctx, handler, reqCtx); catalog != nil {
		skills = catalog.List(listParams.Tag)
	}
	return OkTypedResponse(id, skillsListPayload{Skills: skills})
}

func dispatchSkillsGet(ctx context.Context, id RpcId, handler McpHandler, reqCtx *RequestContext, params json.RawMessage) RpcResponse {
	if rpcErr := handler.AuthorizeRead(ctx, reqCtx); rpcErr != nil {
		return ErrResponse(id, rpcErr)
	}
	var getParams SkillGetParams
	if len(params) > 0 {
		_ = json.Unmarshal(params, &getParams)
	}
	selector := strings.TrimSpace(getParams.URI)
	if selector == "" {
		selector = strings.TrimSpace(getParams.Name)
	}
	if selector == "" {
		return ErrResponse(id, InvalidParams("skills/get requires 'uri' or 'name'"))
	}
	catalog := resolveHandlerSkills(ctx, handler, reqCtx)
	if catalog == nil {
		return ErrResponse(id, ResourceNotFound(fmt.Sprintf("skill not found: %s", selector)))
	}
	doc, ok := catalog.Get(selector, getParams.File)
	if !ok {
		return ErrResponse(id, ResourceNotFound(fmt.Sprintf("skill not found: %s", selector)))
	}
	return OkTypedResponse(id, doc)
}

// DispatchLine parses and dispatches one JSON-RPC line (for stdio transports).
//
// Blank lines return nil; malformed JSON returns a JSON-RPC -32700 parse error.
func DispatchLine(ctx context.Context, handler McpHandler, reqCtx *RequestContext, line string) *RpcResponse {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil
	}
	req, err := unmarshalRpcRequest(json.RawMessage(trimmed))
	if err != nil {
		resp := ErrResponse(NullID(), ParseError(fmt.Sprintf("parse error: %v", err)))
		return &resp
	}
	return DispatchRequest(ctx, handler, reqCtx, req)
}

// DispatchJSON dispatches one JSON-RPC request object or a JSON-RPC batch array and returns serialized JSON.
//
// Returns empty string and nil error when the message (or every item in a batch) is a notification.
func DispatchJSON(ctx context.Context, handler McpHandler, reqCtx *RequestContext, rawJSON string) (string, *RpcError) {
	var parsed json.RawMessage
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return "", ParseError(fmt.Sprintf("parse error: %v", err))
	}
	trimmed := bytes.TrimSpace(parsed)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return "", InvalidRequest(fmt.Sprintf("invalid batch: %v", err))
		}
		responses := make([]RpcResponse, 0, len(items))
		for _, item := range items {
			req, err := unmarshalRpcRequest(item)
			if err != nil {
				return "", InvalidRequest(fmt.Sprintf("invalid batch item: %v", err))
			}
			if resp := DispatchRequest(ctx, handler, reqCtx, req); resp != nil {
				responses = append(responses, *resp)
			}
		}
		if len(responses) == 0 {
			return "", nil
		}
		encoded, err := json.Marshal(responses)
		if err != nil {
			return "", InternalError(err.Error())
		}
		return string(encoded), nil
	}

	req, err := unmarshalRpcRequest(trimmed)
	if err != nil {
		return "", InvalidRequest(fmt.Sprintf("invalid request: %v", err))
	}
	resp := DispatchRequest(ctx, handler, reqCtx, req)
	if resp == nil {
		return "", nil
	}
	encoded, err := json.Marshal(resp)
	if err != nil {
		return "", InternalError(err.Error())
	}
	return string(encoded), nil
}

// DispatchHTTP is the all-in-one SEP-2575 + SEP-2243 Streamable HTTP dispatcher combining
// header validation, single/batch execution, HTTP status mapping (200 / 202 / 400),
// and response header emission.
func DispatchHTTP(ctx context.Context, handler McpHandler, headers HttpHeaders, bearerToken, bodyJSON string) HttpReply {
	validated, valErr := headers.ValidateRawJSON(bodyJSON)
	if valErr != nil {
		raw, _ := json.Marshal(valErr.Response)
		return HttpReply{
			Status:  valErr.Status,
			Headers: valErr.Headers,
			Body:    string(raw),
		}
	}

	reqCtx := &RequestContext{
		ProtocolVersion: validated.NegotiatedProtocol,
		BearerToken:     bearerToken,
		CallerHint:      headers.CallerHint,
	}

	responses := make([]RpcResponse, 0, len(validated.Requests))
	for _, req := range validated.Requests {
		if resp := DispatchRequest(ctx, handler, reqCtx, req); resp != nil {
			responses = append(responses, *resp)
		}
	}

	if len(responses) == 0 {
		return HttpReply{
			Status:  http.StatusAccepted,
			Headers: BuildResponseHeaders(validated, ""),
			Body:    "",
		}
	}

	var bodyStr string
	if validated.IsBatch {
		raw, err := json.Marshal(responses)
		if err == nil {
			bodyStr = string(raw)
		}
	} else {
		raw, err := json.Marshal(responses[0])
		if err == nil {
			bodyStr = string(raw)
		}
	}

	probeInput := ""
	if !validated.IsBatch {
		probeInput = bodyStr
	}
	return HttpReply{
		Status:  http.StatusOK,
		Headers: BuildResponseHeaders(validated, probeInput),
		Body:    bodyStr,
	}
}
