package domains

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

const mcpProtocolVersion = "2025-03-26"

var _ gateway.McpDoor = (*McpService)(nil)

// McpService implements the stateless Streamable HTTP JSON-RPC 2.0 MCP server (POST /mcp).
type McpService struct {
	issues   *IssueService
	channels *ChannelService
	notes    *NoteService
	agents   *AgentService
}

// NewMcpService creates an McpService wired to the live domain services.
func NewMcpService(issues *IssueService, channels *ChannelService, notes *NoteService, agents *AgentService) *McpService {
	return &McpService{
		issues:   issues,
		channels: channels,
		notes:    notes,
		agents:   agents,
	}
}

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type mcpCapabilities struct {
	Tools     struct{} `json:"tools"`
	Resources struct{} `json:"resources"`
	Prompts   struct{} `json:"prompts"`
}

type mcpServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type mcpInitializeResult struct {
	ProtocolVersion string          `json:"protocolVersion"`
	Capabilities    mcpCapabilities `json:"capabilities"`
	ServerInfo      mcpServerInfo   `json:"serverInfo"`
}

type mcpToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type mcpToolsListResult struct {
	Tools []mcpToolDef `json:"tools"`
}

type mcpToolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type mcpContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpToolCallResult struct {
	Content []mcpContentBlock `json:"content"`
	IsError bool              `json:"isError,omitempty"`
}

type mcpResourceEntry struct {
	URI      string `json:"uri"`
	Name     string `json:"name"`
	MimeType string `json:"mimeType,omitempty"`
}

type mcpResourcesListResult struct {
	Resources []mcpResourceEntry `json:"resources"`
}

type mcpPromptEntry struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type mcpPromptsListResult struct {
	Prompts []mcpPromptEntry `json:"prompts"`
}

func (m *McpService) serverVersion() string {
	if m.agents != nil && m.agents.store != nil && m.agents.store.Version != "" {
		return m.agents.store.Version
	}
	if m.issues != nil && m.issues.store != nil && m.issues.store.Version != "" {
		return m.issues.store.Version
	}
	return "0.1.0"
}

// HandleHTTP implements gateway.McpDoor for stateless JSON-RPC 2.0 Streamable HTTP requests and batches.
func (m *McpService) HandleHTTP(ctx context.Context, headers map[string]string, bearerToken string, body string) gateway.McpReply {
	_ = headers
	_ = bearerToken
	trimmed := bytes.TrimSpace([]byte(body))
	if len(trimmed) == 0 {
		return m.replyJSON(http.StatusOK, makeRPCError(json.RawMessage("null"), -32700, "parse error: empty body"))
	}

	// JSON-RPC 2.0 batch array
	if trimmed[0] == '[' {
		var rawItems []json.RawMessage
		if err := json.Unmarshal(trimmed, &rawItems); err != nil {
			return m.replyJSON(http.StatusOK, makeRPCError(json.RawMessage("null"), -32700, "parse error: "+err.Error()))
		}
		if len(rawItems) == 0 {
			return m.replyJSON(http.StatusOK, makeRPCError(json.RawMessage("null"), -32600, "invalid request: empty batch"))
		}
		responses := make([]jsonRPCResponse, 0, len(rawItems))
		for _, item := range rawItems {
			resp, hasResp := m.handleOne(ctx, item)
			if hasResp {
				responses = append(responses, resp)
			}
		}
		if len(responses) == 0 {
			return gateway.McpReply{
				Status:          http.StatusAccepted,
				ProtocolVersion: mcpProtocolVersion,
				CacheControl:    "no-store",
				Body:            "",
			}
		}
		encoded, _ := json.Marshal(responses)
		return gateway.McpReply{
			Status:          http.StatusOK,
			ProtocolVersion: mcpProtocolVersion,
			CacheControl:    "no-store",
			Body:            string(encoded),
		}
	}

	resp, hasResp := m.handleOne(ctx, trimmed)
	if !hasResp {
		return gateway.McpReply{
			Status:          http.StatusAccepted,
			ProtocolVersion: mcpProtocolVersion,
			CacheControl:    "no-store",
			Body:            "",
		}
	}
	return m.replyJSON(http.StatusOK, resp)
}

func (m *McpService) replyJSON(status int, resp jsonRPCResponse) gateway.McpReply {
	encoded, _ := json.Marshal(resp)
	return gateway.McpReply{
		Status:          status,
		ProtocolVersion: mcpProtocolVersion,
		CacheControl:    "no-store",
		Body:            string(encoded),
	}
}

func makeRPCError(id json.RawMessage, code int, msg string) jsonRPCResponse {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &jsonRPCError{Code: code, Message: msg},
	}
}

func makeRPCResult(id json.RawMessage, v any) jsonRPCResponse {
	raw, err := json.Marshal(v)
	if err != nil {
		return makeRPCError(id, -32603, err.Error())
	}
	return jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  raw,
	}
}

func (m *McpService) handleOne(ctx context.Context, raw []byte) (jsonRPCResponse, bool) {
	var req jsonRPCRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return makeRPCError(json.RawMessage("null"), -32700, "parse error: "+err.Error()), true
	}
	isNotification := len(bytes.TrimSpace(req.ID)) == 0
	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		if isNotification {
			return jsonRPCResponse{}, false
		}
		return makeRPCError(req.ID, -32600, "invalid request"), true
	}
	if isNotification || strings.HasPrefix(req.Method, "notifications/") {
		return jsonRPCResponse{}, false
	}

	switch req.Method {
	case "initialize":
		return makeRPCResult(req.ID, mcpInitializeResult{
			ProtocolVersion: mcpProtocolVersion,
			Capabilities:    mcpCapabilities{},
			ServerInfo: mcpServerInfo{
				Name:    "vibevalley",
				Version: m.serverVersion(),
			},
		}), true

	case "ping":
		return makeRPCResult(req.ID, struct{}{}), true

	case "tools/list":
		return makeRPCResult(req.ID, mcpToolsListResult{
			Tools: builtinMcpTools(),
		}), true

	case "tools/call":
		var params mcpToolCallParams
		if len(bytes.TrimSpace(req.Params)) == 0 || json.Unmarshal(req.Params, &params) != nil || strings.TrimSpace(params.Name) == "" {
			return makeRPCError(req.ID, -32602, "invalid params: tool name is required"), true
		}
		res, rpcErr := m.dispatchTool(ctx, params)
		if rpcErr != nil {
			return makeRPCError(req.ID, rpcErr.Code, rpcErr.Message), true
		}
		return makeRPCResult(req.ID, res), true

	case "resources/list":
		entries := make([]mcpResourceEntry, 0)
		if m.notes != nil {
			if notes, apiErr := m.notes.List(ctx, protocol.NoteListRequest{}); apiErr == nil {
				for _, n := range notes {
					entries = append(entries, mcpResourceEntry{
						URI:      "vibevalley://note/" + n.ID,
						Name:     n.Title,
						MimeType: "application/json",
					})
				}
			}
		}
		return makeRPCResult(req.ID, mcpResourcesListResult{Resources: entries}), true

	case "prompts/list":
		return makeRPCResult(req.ID, mcpPromptsListResult{Prompts: []mcpPromptEntry{}}), true

	default:
		return makeRPCError(req.ID, -32601, "method not found: "+req.Method), true
	}
}

func builtinMcpTools() []mcpToolDef {
	return []mcpToolDef{
		{
			Name:        "issue_list",
			Description: "List VibeValley board issues with optional status/repo/text filters.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"status":{"type":"string"},"repo":{"type":"string"},"text":{"type":"string"},"closed":{"type":"boolean"},"limit":{"type":"integer"}}}`),
		},
		{
			Name:        "issue_create",
			Description: "Create a new VibeValley board issue.",
			InputSchema: json.RawMessage(`{"type":"object","required":["title"],"properties":{"title":{"type":"string"},"description":{"type":"string"},"repo":{"type":"string"},"priority":{"type":"string"}}}`),
		},
		{
			Name:        "note_list",
			Description: "List VibeValley notes with optional noteType/channel/issue filters.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"noteType":{"type":"string"},"channel":{"type":"string"},"issue":{"type":"string"}}}`),
		},
		{
			Name:        "note_create",
			Description: "Create a new VibeValley note (doc, base, canvas, or media).",
			InputSchema: json.RawMessage(`{"type":"object","required":["title"],"properties":{"title":{"type":"string"},"noteType":{"type":"string"},"markdown":{"type":"string"},"content":{"type":"string"}}}`),
		},
		{
			Name:        "note_read",
			Description: "Read a note's metadata and primary entry content by id.",
			InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"version":{"type":"integer"}}}`),
		},
		{
			Name:        "channel_send",
			Description: "Send a chat message to a VibeValley collaboration channel.",
			InputSchema: json.RawMessage(`{"type":"object","required":["text"],"properties":{"id":{"type":"string"},"channel":{"type":"string"},"text":{"type":"string"}}}`),
		},
		{
			Name:        "agent_list",
			Description: "List configured VibeValley agent profiles.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		},
	}
}

func mcpTextResult(v any) mcpToolCallResult {
	b, _ := json.Marshal(v)
	return mcpToolCallResult{
		Content: []mcpContentBlock{{Type: "text", Text: string(b)}},
	}
}

func mcpErrorResult(msg string) mcpToolCallResult {
	return mcpToolCallResult{
		Content: []mcpContentBlock{{Type: "text", Text: msg}},
		IsError: true,
	}
}

func decodeToolArgs[T any](raw json.RawMessage) (T, error) {
	var out T
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return out, nil
	}
	err := json.Unmarshal(trimmed, &out)
	return out, err
}

func (m *McpService) dispatchTool(ctx context.Context, params mcpToolCallParams) (mcpToolCallResult, *jsonRPCError) {
	switch params.Name {
	case "issue_list":
		if m.issues == nil {
			return mcpErrorResult("issue service unavailable"), nil
		}
		filter, err := decodeToolArgs[protocol.IssueFilter](params.Arguments)
		if err != nil {
			return mcpToolCallResult{}, &jsonRPCError{Code: -32602, Message: "invalid issue_list arguments: " + err.Error()}
		}
		return mcpTextResult(m.issues.List(ctx, filter)), nil

	case "issue_create":
		if m.issues == nil {
			return mcpErrorResult("issue service unavailable"), nil
		}
		req, err := decodeToolArgs[protocol.IssueRequest](params.Arguments)
		if err != nil {
			return mcpToolCallResult{}, &jsonRPCError{Code: -32602, Message: "invalid issue_create arguments: " + err.Error()}
		}
		applied, apiErr := m.issues.Create(ctx, req)
		if apiErr != nil {
			return mcpErrorResult(apiErr.Message), nil
		}
		return mcpTextResult(applied.Issue), nil

	case "note_list":
		if m.notes == nil {
			return mcpErrorResult("note service unavailable"), nil
		}
		req, err := decodeToolArgs[protocol.NoteListRequest](params.Arguments)
		if err != nil {
			return mcpToolCallResult{}, &jsonRPCError{Code: -32602, Message: "invalid note_list arguments: " + err.Error()}
		}
		list, apiErr := m.notes.List(ctx, req)
		if apiErr != nil {
			return mcpErrorResult(apiErr.Message), nil
		}
		return mcpTextResult(list), nil

	case "note_create":
		if m.notes == nil {
			return mcpErrorResult("note service unavailable"), nil
		}
		req, err := decodeToolArgs[protocol.NoteRequest](params.Arguments)
		if err != nil {
			return mcpToolCallResult{}, &jsonRPCError{Code: -32602, Message: "invalid note_create arguments: " + err.Error()}
		}
		if req.NoteType == "" {
			req.NoteType = protocol.NoteTypeDoc
		}
		created, apiErr := m.notes.Create(ctx, req)
		if apiErr != nil {
			return mcpErrorResult(apiErr.Message), nil
		}
		return mcpTextResult(created), nil

	case "note_read":
		if m.notes == nil {
			return mcpErrorResult("note service unavailable"), nil
		}
		req, err := decodeToolArgs[protocol.NoteReadRequest](params.Arguments)
		if err != nil || strings.TrimSpace(req.ID) == "" {
			return mcpToolCallResult{}, &jsonRPCError{Code: -32602, Message: "invalid note_read arguments: id is required"}
		}
		content, apiErr := m.notes.ContentGet(ctx, req)
		if apiErr != nil {
			return mcpErrorResult(apiErr.Message), nil
		}
		return mcpTextResult(content), nil

	case "channel_send":
		if m.channels == nil {
			return mcpErrorResult("channel service unavailable"), nil
		}
		var args struct {
			ID      string `json:"id"`
			Channel string `json:"channel"`
			Text    string `json:"text"`
		}
		args, err := decodeToolArgs[struct {
			ID      string `json:"id"`
			Channel string `json:"channel"`
			Text    string `json:"text"`
		}](params.Arguments)
		if err != nil {
			return mcpToolCallResult{}, &jsonRPCError{Code: -32602, Message: "invalid channel_send arguments: " + err.Error()}
		}
		chID := strings.TrimSpace(args.ID)
		if chID == "" {
			chID = strings.TrimSpace(args.Channel)
		}
		if chID == "" {
			chID = "general"
		}
		msg, apiErr := m.channels.Send(ctx, protocol.SayRequest{
			Id:   chID,
			Text: args.Text,
		})
		if apiErr != nil {
			return mcpErrorResult(apiErr.Message), nil
		}
		return mcpTextResult(msg), nil

	case "agent_list":
		if m.agents == nil {
			return mcpErrorResult("agent service unavailable"), nil
		}
		return mcpTextResult(m.agents.List(ctx)), nil

	default:
		return mcpToolCallResult{}, &jsonRPCError{Code: -32602, Message: "unknown tool: " + params.Name}
	}
}
