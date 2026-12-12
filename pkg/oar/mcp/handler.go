package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

// RequestContext holds per-request metadata passed to McpHandler implementations.
type RequestContext struct {
	// ProtocolVersion negotiated from MCP-Protocol-Version header or `_meta`.
	ProtocolVersion string
	// Meta is the decoded SEP-2575 `params._meta` envelope.
	Meta RequestMeta
	// BearerToken is the optional Bearer token supplied by HTTP transport.
	BearerToken string
	// CallerHint is extracted from X-VibeValley-Agent, X-VibeValley-Runtime, or User-Agent.
	CallerHint string
}

// McpHandler is the narrow server handler interface shared by HTTP and stdio MCP transports.
type McpHandler interface {
	ServerInfo() ServerInfo
	Capabilities() ServerCapabilities
	SupportedProtocols() []string
	// Skills returns an optional static SEP-2640 skill catalog served via
	// `skills/list`, `skills/get`, and `resources/read` (`skill://`).
	Skills() *SkillCatalog
	// ResolveSkills is an optional per-request dynamic SEP-2640 skill catalog hook.
	// Returning nil falls back to Skills().
	ResolveSkills(ctx context.Context, reqCtx *RequestContext) *SkillCatalog
	// ResolveInstructions returns optional server-level instructions included in
	// `initialize` responses (e.g. compact progressive-discovery domain/plugin rosters).
	ResolveInstructions(ctx context.Context, reqCtx *RequestContext) string
	// AuthorizeRead is checked before serving `skills/*` and `skill://` reads.
	AuthorizeRead(ctx context.Context, reqCtx *RequestContext) *RpcError
	ListTools(ctx context.Context, reqCtx *RequestContext) ([]ToolDef, *RpcError)
	CallTool(ctx context.Context, reqCtx *RequestContext, name string, arguments json.RawMessage) (ToolCallResult, *RpcError)
	ListResources(ctx context.Context, reqCtx *RequestContext) ([]ResourceDef, *RpcError)
	ListResourceTemplates(ctx context.Context, reqCtx *RequestContext) ([]ResourceTemplateDef, *RpcError)
	ReadResource(ctx context.Context, reqCtx *RequestContext, uri string) (ResourceContent, *RpcError)
}

// BaseMcpHandler provides default no-op implementations for all optional McpHandler methods.
// Embed BaseMcpHandler in custom handlers and override only the needed methods.
type BaseMcpHandler struct {
	Info         ServerInfo
	SkillCatalog *SkillCatalog
}

// ServerInfo returns b.Info.
func (b BaseMcpHandler) ServerInfo() ServerInfo { return b.Info }

// Capabilities returns default tools capability plus skills extension when SkillCatalog is non-empty.
func (b BaseMcpHandler) Capabilities() ServerCapabilities {
	caps := ServerCapabilities{}.WithTools()
	if !b.SkillCatalog.IsEmpty() {
		caps = caps.WithSkillsExtension(true)
	}
	return caps
}

// SupportedProtocols returns a copy of SupportedProtocols.
func (BaseMcpHandler) SupportedProtocols() []string { return slices.Clone(SupportedProtocols) }

// Skills returns b.SkillCatalog.
func (b BaseMcpHandler) Skills() *SkillCatalog { return b.SkillCatalog }

// ResolveSkills returns b.SkillCatalog (nil falls back to handler.Skills() during dispatch).
func (b BaseMcpHandler) ResolveSkills(context.Context, *RequestContext) *SkillCatalog {
	return b.SkillCatalog
}

// ResolveInstructions returns empty instructions by default.
func (BaseMcpHandler) ResolveInstructions(context.Context, *RequestContext) string { return "" }

// AuthorizeRead permits reads by default.
func (BaseMcpHandler) AuthorizeRead(context.Context, *RequestContext) *RpcError { return nil }

// ListTools returns an empty tool list by default.
func (BaseMcpHandler) ListTools(context.Context, *RequestContext) ([]ToolDef, *RpcError) {
	return []ToolDef{}, nil
}

// CallTool returns an unknown-tool error result by default.
func (BaseMcpHandler) CallTool(_ context.Context, _ *RequestContext, name string, _ json.RawMessage) (ToolCallResult, *RpcError) {
	return ErrorToolResult(fmt.Sprintf("unknown tool: %s", name)), nil
}

// ListResources returns an empty resource list by default.
func (BaseMcpHandler) ListResources(context.Context, *RequestContext) ([]ResourceDef, *RpcError) {
	return []ResourceDef{}, nil
}

// ListResourceTemplates returns an empty template list by default.
func (BaseMcpHandler) ListResourceTemplates(context.Context, *RequestContext) ([]ResourceTemplateDef, *RpcError) {
	return []ResourceTemplateDef{}, nil
}

// ReadResource returns a -32002 resource not found error by default.
func (BaseMcpHandler) ReadResource(_ context.Context, _ *RequestContext, uri string) (ResourceContent, *RpcError) {
	return ResourceContent{}, ResourceNotFound(fmt.Sprintf("resource not found: %s", uri))
}
