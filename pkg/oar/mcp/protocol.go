package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Protocol versions, `_meta` keys, capability extensions, and SEP-2243 HTTP headers.
const (
	JSONRPCVersion = "2.0"

	// ProtocolStateless is the SEP-2575 stateless Streamable HTTP MCP protocol version.
	ProtocolStateless = "2026-07-28"

	// MetaProtocolVersion is the SEP-2575 `_meta` key declaring the caller's protocol version.
	MetaProtocolVersion = "io.modelcontextprotocol/protocolVersion"

	// MetaClientCapabilities is the SEP-2575 `_meta` key declaring client capabilities.
	MetaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"

	// MetaServerInfo is the SEP-2575 `_meta` key carrying serverInfo inside `server/discover`.
	MetaServerInfo = "io.modelcontextprotocol/serverInfo"

	// ExtSkills is the SEP-2640 capability extension key for Skills over MCP (`skill://`).
	ExtSkills = "io.modelcontextprotocol/skills"

	// HeaderProtocolVersion is the SEP-2243 HTTP header carrying the MCP protocol version.
	HeaderProtocolVersion = "MCP-Protocol-Version"

	// HeaderMethod is the SEP-2243 HTTP header mirroring JSON-RPC `method` for L7 routing.
	HeaderMethod = "Mcp-Method"

	// HeaderName is the SEP-2243 HTTP header mirroring `params.name` (or target URI).
	HeaderName = "Mcp-Name"
)

// SupportedProtocols lists the SEP-2575 stateless MCP protocol versions accepted by this package.
var SupportedProtocols = []string{
	ProtocolStateless,
}

// InitializeProtocols lists all MCP protocol versions accepted during `initialize` negotiation
// (SEP-2575 stateless plus standard Streamable HTTP MCP releases).
var InitializeProtocols = []string{
	ProtocolStateless,
	"2025-11-25",
	"2025-06-18",
	"2025-03-26",
	"2024-11-05",
}

// Standard JSON-RPC 2.0 and MCP protocol error codes.
const (
	ErrParse            int64 = -32700
	ErrInvalidRequest   int64 = -32600
	ErrMethodNotFound   int64 = -32601
	ErrInvalidParams    int64 = -32602
	ErrInternal         int64 = -32603
	ErrUnauthorized     int64 = -32001
	ErrResourceNotFound int64 = -32002
	// ErrHeaderMismatch indicates an HTTP routing header disagrees with the JSON-RPC body (SEP-2243).
	ErrHeaderMismatch int64 = -32020
)

type rpcIDKind uint8

const (
	rpcIDNull rpcIDKind = iota
	rpcIDInt
	rpcIDUint
	rpcIDString
)

// RpcId is a JSON-RPC 2.0 request/response identifier supporting int64, uint64, string, and null.
type RpcId struct {
	kind rpcIDKind
	i64  int64
	u64  uint64
	str  string
}

// NullID returns a null JSON-RPC identifier.
func NullID() RpcId { return RpcId{kind: rpcIDNull} }

// IntID returns a signed integer JSON-RPC identifier.
func IntID(v int64) RpcId { return RpcId{kind: rpcIDInt, i64: v} }

// UintID returns an unsigned integer JSON-RPC identifier.
func UintID(v uint64) RpcId { return RpcId{kind: rpcIDUint, u64: v} }

// StringID returns a string JSON-RPC identifier.
func StringID(v string) RpcId { return RpcId{kind: rpcIDString, str: v} }

// IsNull reports whether id is null.
func (id RpcId) IsNull() bool { return id.kind == rpcIDNull }

// MarshalJSON encodes RpcId as a JSON integer, string, or null.
func (id RpcId) MarshalJSON() ([]byte, error) {
	switch id.kind {
	case rpcIDNull:
		return []byte("null"), nil
	case rpcIDInt:
		return strconv.AppendInt(nil, id.i64, 10), nil
	case rpcIDUint:
		return strconv.AppendUint(nil, id.u64, 10), nil
	case rpcIDString:
		return json.Marshal(id.str)
	default:
		return []byte("null"), nil
	}
}

// UnmarshalJSON decodes a JSON integer (int64 or uint64), string, or null into RpcId.
func (id *RpcId) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*id = NullID()
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*id = StringID(s)
		return nil
	}
	if trimmed[0] == '-' || (trimmed[0] >= '0' && trimmed[0] <= '9') {
		s := string(trimmed)
		if v, err := strconv.ParseInt(s, 10, 64); err == nil {
			*id = IntID(v)
			return nil
		}
		if v, err := strconv.ParseUint(s, 10, 64); err == nil {
			*id = UintID(v)
			return nil
		}
	}
	return fmt.Errorf("invalid JSON-RPC id: %s", string(trimmed))
}

// RequestMeta is the self-describing `_meta` envelope carried inside `params._meta` (SEP-2575).
type RequestMeta struct {
	ProtocolVersion    string                     `json:"io.modelcontextprotocol/protocolVersion,omitempty"`
	ClientCapabilities json.RawMessage            `json:"io.modelcontextprotocol/clientCapabilities,omitempty"`
	Extra              map[string]json.RawMessage `json:"-"`
}

// MarshalJSON flattens Extra alongside the typed SEP-2575 metadata keys.
func (m RequestMeta) MarshalJSON() ([]byte, error) {
	out := make(map[string]json.RawMessage, len(m.Extra)+2)
	for k, v := range m.Extra {
		if len(bytes.TrimSpace(v)) > 0 {
			out[k] = v
		}
	}
	if m.ProtocolVersion != "" {
		raw, err := json.Marshal(m.ProtocolVersion)
		if err != nil {
			return nil, err
		}
		out[MetaProtocolVersion] = raw
	}
	if trimmed := bytes.TrimSpace(m.ClientCapabilities); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		out[MetaClientCapabilities] = trimmed
	}
	return json.Marshal(out)
}

// UnmarshalJSON decodes known SEP-2575 metadata keys and retains remaining entries in Extra.
func (m *RequestMeta) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*m = RequestMeta{}
		return nil
	}
	if trimmed[0] != '{' {
		return fmt.Errorf("expected JSON object for _meta")
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &rawMap); err != nil {
		return err
	}
	var out RequestMeta
	for k, v := range rawMap {
		val := bytes.TrimSpace(v)
		switch k {
		case MetaProtocolVersion:
			if len(val) == 0 || bytes.Equal(val, []byte("null")) {
				continue
			}
			var s string
			if err := json.Unmarshal(val, &s); err != nil {
				return fmt.Errorf("invalid %s: %w", MetaProtocolVersion, err)
			}
			out.ProtocolVersion = s
		case MetaClientCapabilities:
			if len(val) == 0 || bytes.Equal(val, []byte("null")) {
				continue
			}
			out.ClientCapabilities = slices.Clone(val)
		default:
			if out.Extra == nil {
				out.Extra = make(map[string]json.RawMessage)
			}
			out.Extra[k] = slices.Clone(val)
		}
	}
	*m = out
	return nil
}

// RpcRequest is an incoming JSON-RPC 2.0 request or notification.
type RpcRequest struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      *RpcId          `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// IsNotification returns true when the message omits `id` or passes `id: null`.
func (r *RpcRequest) IsNotification() bool {
	return r == nil || r.ID == nil || r.ID.IsNull()
}

func (r *RpcRequest) effectiveID() RpcId {
	if r == nil || r.ID == nil {
		return NullID()
	}
	return *r.ID
}

type paramsMetaProbe struct {
	Meta json.RawMessage `json:"_meta"`
}

// Meta decodes `params._meta` when present and well-formed.
func (r *RpcRequest) Meta() RequestMeta {
	if r == nil {
		return RequestMeta{}
	}
	trimmed := bytes.TrimSpace(r.Params)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return RequestMeta{}
	}
	var env paramsMetaProbe
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return RequestMeta{}
	}
	metaRaw := bytes.TrimSpace(env.Meta)
	if len(metaRaw) == 0 || metaRaw[0] != '{' {
		return RequestMeta{}
	}
	var meta RequestMeta
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		return RequestMeta{}
	}
	return meta
}

type paramsTargetProbe struct {
	Name json.RawMessage `json:"name"`
	URI  json.RawMessage `json:"uri"`
}

// TargetName extracts the routable target name (`params.name`, falling back to `params.uri`).
// Returns empty string when neither is present as a non-empty string.
func (r *RpcRequest) TargetName() string {
	if r == nil {
		return ""
	}
	trimmed := bytes.TrimSpace(r.Params)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return ""
	}
	var env paramsTargetProbe
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return ""
	}
	if s := decodeTrimmedJSONString(env.Name); s != "" {
		return s
	}
	return decodeTrimmedJSONString(env.URI)
}

type paramsInitVersionProbe struct {
	ProtocolVersion json.RawMessage `json:"protocolVersion"`
}

// InitializeProtocolVersion extracts `params.protocolVersion` for `initialize` requests.
// Returns empty string for other methods or when absent.
func (r *RpcRequest) InitializeProtocolVersion() string {
	if r == nil || strings.TrimSpace(r.Method) != "initialize" {
		return ""
	}
	trimmed := bytes.TrimSpace(r.Params)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return ""
	}
	var env paramsInitVersionProbe
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return ""
	}
	return decodeTrimmedJSONString(env.ProtocolVersion)
}

func decodeTrimmedJSONString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

// RpcError is a structured JSON-RPC 2.0 error payload.
type RpcError struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Error implements the Go error interface.
func (e *RpcError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("rpc error %d: %s", e.Code, e.Message)
}

// NewRpcError constructs an RpcError with code and message.
func NewRpcError(code int64, message string) *RpcError {
	return &RpcError{Code: code, Message: message}
}

// NewRpcErrorWithData constructs an RpcError with code, message, and raw JSON data.
func NewRpcErrorWithData(code int64, message string, data json.RawMessage) *RpcError {
	return &RpcError{Code: code, Message: message, Data: data}
}

// ParseError constructs a JSON-RPC -32700 parse error.
func ParseError(message string) *RpcError {
	return NewRpcError(ErrParse, message)
}

// InvalidRequest constructs a JSON-RPC -32600 invalid request error.
func InvalidRequest(message string) *RpcError {
	return NewRpcError(ErrInvalidRequest, message)
}

// MethodNotFound constructs a JSON-RPC -32601 method not found error.
func MethodNotFound(method string) *RpcError {
	return NewRpcError(ErrMethodNotFound, fmt.Sprintf("method not found: %s", method))
}

// InvalidParams constructs a JSON-RPC -32602 invalid params error.
func InvalidParams(message string) *RpcError {
	return NewRpcError(ErrInvalidParams, message)
}

// InternalError constructs a JSON-RPC -32603 internal error.
func InternalError(message string) *RpcError {
	return NewRpcError(ErrInternal, message)
}

// ResourceNotFound constructs an MCP -32002 resource not found error.
func ResourceNotFound(message string) *RpcError {
	return NewRpcError(ErrResourceNotFound, message)
}

type headerMismatchData struct {
	Header   string  `json:"header"`
	Expected *string `json:"expected"`
	Actual   string  `json:"actual"`
}

// HeaderMismatch constructs a SEP-2243 -32020 header mismatch error with structured data.
// An empty expected string is serialized as JSON null.
func HeaderMismatch(header, expected, actual, message string) *RpcError {
	var expPtr *string
	if expected != "" {
		expCopy := expected
		expPtr = &expCopy
	}
	raw, _ := json.Marshal(headerMismatchData{
		Header:   header,
		Expected: expPtr,
		Actual:   actual,
	})
	return NewRpcErrorWithData(ErrHeaderMismatch, message, raw)
}

// RpcResponse is an outgoing JSON-RPC 2.0 response envelope.
type RpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      RpcId           `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RpcError       `json:"error,omitempty"`
}

// OkResponse constructs a successful JSON-RPC 2.0 response from raw JSON.
func OkResponse(id RpcId, result json.RawMessage) RpcResponse {
	return RpcResponse{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Result:  result,
	}
}

// OkTypedResponse marshals value and wraps it in a successful JSON-RPC 2.0 response.
func OkTypedResponse(id RpcId, value any) RpcResponse {
	raw, err := json.Marshal(value)
	if err != nil {
		return ErrResponse(id, InternalError(fmt.Sprintf("failed to encode response: %v", err)))
	}
	return OkResponse(id, raw)
}

// ErrResponse constructs an error JSON-RPC 2.0 response.
func ErrResponse(id RpcId, rpcErr *RpcError) RpcResponse {
	return RpcResponse{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Error:   rpcErr,
	}
}

// ServerInfo is the server identity returned by `initialize` and `server/discover`.
type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Title   string `json:"title,omitempty"`
}

// NewServerInfo constructs a ServerInfo with name and version.
func NewServerInfo(name, version string) ServerInfo {
	return ServerInfo{Name: name, Version: version}
}

// ToolsCapability declares MCP tools capability options.
type ToolsCapability struct {
	ListChanged *bool `json:"listChanged,omitempty"`
}

// ResourcesCapability declares MCP resources capability options.
type ResourcesCapability struct {
	Subscribe   *bool `json:"subscribe,omitempty"`
	ListChanged *bool `json:"listChanged,omitempty"`
}

// ServerCapabilities declares server capabilities including protocol extensions.
type ServerCapabilities struct {
	Tools      *ToolsCapability           `json:"tools,omitempty"`
	Resources  *ResourcesCapability       `json:"resources,omitempty"`
	Extensions map[string]json.RawMessage `json:"extensions,omitempty"`
}

type skillsExtensionCapability struct {
	DirectoryRead bool `json:"directoryRead"`
}

// WithTools returns a copy of c with default tools capability enabled.
func (c ServerCapabilities) WithTools() ServerCapabilities {
	c.Tools = &ToolsCapability{}
	return c
}

// WithResources returns a copy of c with default resources capability enabled.
func (c ServerCapabilities) WithResources() ServerCapabilities {
	c.Resources = &ResourcesCapability{}
	return c
}

// WithSkillsExtension returns a copy of c advertising the SEP-2640 skills extension.
func (c ServerCapabilities) WithSkillsExtension(directoryRead bool) ServerCapabilities {
	exts := make(map[string]json.RawMessage, len(c.Extensions)+1)
	maps.Copy(exts, c.Extensions)
	raw, _ := json.Marshal(skillsExtensionCapability{DirectoryRead: directoryRead})
	exts[ExtSkills] = raw
	c.Extensions = exts
	return c
}

// InitializeResult is the `initialize` response payload.
type InitializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ServerCapabilities `json:"capabilities"`
	ServerInfo      ServerInfo         `json:"serverInfo"`
	Instructions    string             `json:"instructions,omitempty"`
}

// ServerDiscoverResult is the SEP-2575 `server/discover` response payload.
type ServerDiscoverResult struct {
	SupportedVersions         []string                   `json:"supportedVersions"`
	SupportedProtocolVersions []string                   `json:"supportedProtocolVersions"`
	Capabilities              ServerCapabilities         `json:"capabilities"`
	ServerInfo                ServerInfo                 `json:"serverInfo"`
	Instructions              string                     `json:"instructions,omitempty"`
	Stateless                 bool                       `json:"stateless"`
	Meta                      map[string]json.RawMessage `json:"_meta,omitempty"`
}

// ToolAnnotations conveys optional behavioral hints for an MCP tool definition.
type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    *bool  `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool  `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool  `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool  `json:"openWorldHint,omitempty"`
}

// ToolDef is an MCP tool definition returned by `tools/list`.
type ToolDef struct {
	Name         string           `json:"name"`
	Description  string           `json:"description"`
	InputSchema  json.RawMessage  `json:"inputSchema"`
	OutputSchema json.RawMessage  `json:"outputSchema,omitempty"`
	Annotations  *ToolAnnotations `json:"annotations,omitempty"`
}

// ToolCallParams carries parameters for `tools/call`.
type ToolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// ResourceDef is a standard MCP resource entry returned by `resources/list`.
type ResourceDef struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ResourceTemplateDef is a standard MCP resource URI template returned by `resources/templates/list`.
type ResourceTemplateDef struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ResourceReadParams carries parameters for `resources/read`.
type ResourceReadParams struct {
	URI string `json:"uri"`
}

// ResourceContent is a single content item returned by `resources/read` or embedded inside a resource ContentBlock.
type ResourceContent struct {
	URI      string  `json:"uri"`
	MimeType string  `json:"mimeType,omitempty"`
	Text     *string `json:"text,omitempty"`
	Blob     *string `json:"blob,omitempty"`
}

// TextResourceContent constructs a text ResourceContent.
func TextResourceContent(uri, mimeType, text string) ResourceContent {
	t := text
	return ResourceContent{
		URI:      uri,
		MimeType: mimeType,
		Text:     &t,
	}
}

// ContentBlock type tags.
const (
	ContentTypeText     = "text"
	ContentTypeImage    = "image"
	ContentTypeResource = "resource"
)

// ContentBlock is a typed MCP tool result content block tagged by `type` ("text", "image", or "resource").
type ContentBlock struct {
	Type     string           `json:"type"`
	Text     string           `json:"text,omitempty"`
	Data     string           `json:"data,omitempty"`
	MimeType string           `json:"mimeType,omitempty"`
	Resource *ResourceContent `json:"resource,omitempty"`
}

// TextBlock constructs a text ContentBlock.
func TextBlock(text string) ContentBlock {
	return ContentBlock{Type: ContentTypeText, Text: text}
}

// ImageBlock constructs an image ContentBlock.
func ImageBlock(data, mimeType string) ContentBlock {
	return ContentBlock{Type: ContentTypeImage, Data: data, MimeType: mimeType}
}

// ResourceBlock constructs an embedded resource ContentBlock.
func ResourceBlock(resource ResourceContent) ContentBlock {
	r := resource
	return ContentBlock{Type: ContentTypeResource, Resource: &r}
}

type textBlockWire struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type imageBlockWire struct {
	Type     string `json:"type"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

type resourceBlockWire struct {
	Type     string          `json:"type"`
	Resource ResourceContent `json:"resource"`
}

type contentBlockTagProbe struct {
	Type string `json:"type"`
}

// MarshalJSON encodes ContentBlock using its exact tagged variant shape.
func (b ContentBlock) MarshalJSON() ([]byte, error) {
	switch b.Type {
	case ContentTypeText:
		return json.Marshal(textBlockWire{Type: ContentTypeText, Text: b.Text})
	case ContentTypeImage:
		return json.Marshal(imageBlockWire{Type: ContentTypeImage, Data: b.Data, MimeType: b.MimeType})
	case ContentTypeResource:
		if b.Resource == nil {
			return nil, fmt.Errorf("resource content block missing resource payload")
		}
		return json.Marshal(resourceBlockWire{Type: ContentTypeResource, Resource: *b.Resource})
	default:
		return nil, fmt.Errorf("unknown content block type %q", b.Type)
	}
}

// UnmarshalJSON decodes a tagged ContentBlock ("text", "image", or "resource").
func (b *ContentBlock) UnmarshalJSON(data []byte) error {
	var tag contentBlockTagProbe
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Type {
	case ContentTypeText:
		var w textBlockWire
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		*b = TextBlock(w.Text)
		return nil
	case ContentTypeImage:
		var w imageBlockWire
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		*b = ImageBlock(w.Data, w.MimeType)
		return nil
	case ContentTypeResource:
		var w resourceBlockWire
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		*b = ResourceBlock(w.Resource)
		return nil
	default:
		return fmt.Errorf("unknown content block type %q", tag.Type)
	}
}

// ToolCallResult is the result payload returned by `tools/call`.
type ToolCallResult struct {
	Content           []ContentBlock  `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	IsError           bool            `json:"isError"`
}

type toolCallResultWire struct {
	Content           []ContentBlock  `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	IsError           bool            `json:"isError"`
}

// MarshalJSON ensures empty Content serializes as `[]` rather than `null`.
func (r ToolCallResult) MarshalJSON() ([]byte, error) {
	content := r.Content
	if content == nil {
		content = []ContentBlock{}
	}
	var sc json.RawMessage
	if len(bytes.TrimSpace(r.StructuredContent)) > 0 && !bytes.Equal(bytes.TrimSpace(r.StructuredContent), []byte("null")) {
		sc = r.StructuredContent
	}
	return json.Marshal(toolCallResultWire{
		Content:           content,
		StructuredContent: sc,
		IsError:           r.IsError,
	})
}

// StructuredToolResult serializes value into both StructuredContent and a JSON TextBlock.
func StructuredToolResult(value any, isError bool) ToolCallResult {
	raw, err := json.Marshal(value)
	if err != nil {
		return ErrorToolResult(fmt.Sprintf("failed to serialize structured result: %v", err))
	}
	return ToolCallResult{
		Content:           []ContentBlock{TextBlock(string(raw))},
		StructuredContent: raw,
		IsError:           isError,
	}
}

// TextToolResult constructs a successful single-text ToolCallResult.
func TextToolResult(text string) ToolCallResult {
	return ToolCallResult{
		Content: []ContentBlock{TextBlock(text)},
		IsError: false,
	}
}

// JSONToolResult pretty-prints value as JSON inside a TextToolResult.
func JSONToolResult(value any) ToolCallResult {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return ErrorToolResult(fmt.Sprintf("failed to serialize tool result: %v", err))
	}
	return TextToolResult(string(raw))
}

// ErrorToolResult constructs an error ToolCallResult.
func ErrorToolResult(message string) ToolCallResult {
	return ToolCallResult{
		Content: []ContentBlock{TextBlock(message)},
		IsError: true,
	}
}

// NegotiateInitializeProtocol echoes requested when it is a recognized MCP protocol version,
// otherwise falling back to ProtocolStateless.
func NegotiateInitializeProtocol(requested string) string {
	trimmed := strings.TrimSpace(requested)
	if slices.Contains(InitializeProtocols, trimmed) {
		return trimmed
	}
	return ProtocolStateless
}

// IsSupportedProtocol returns true when version is recognized for SEP-2575 or Streamable HTTP MCP.
func IsSupportedProtocol(version string) bool {
	return slices.Contains(InitializeProtocols, version)
}
