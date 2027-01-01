package server

import (
	"context"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/agent/plugin"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
)

// CrewGatewaySource returns a GatewaySource exposing the official 8-tool OAR Crew
// namespace (`runtimes`, `run`, `spawn`, `send`, `wait`, `list`, `interrupt`, `close`)
// bound to the calling parent session.
func (m *McpService) CrewGatewaySource() plugin.GatewaySource {
	return plugin.GatewaySourceFunc(m.crewGatewayTools)
}

func resolveCrewParentSessionID(ctx context.Context, toolCtx *tools.ToolContext) string {
	if sid := strings.TrimSpace(ActorFrom(ctx).SessionID); sid != "" {
		return sid
	}
	if toolCtx != nil {
		cand := strings.TrimSpace(toolCtx.ConversationID)
		if cand != "" && cand != "default" && !strings.HasPrefix(cand, "caller:") {
			return cand
		}
	}
	meta := mcpMetaFromContext(ctx)
	if meta.sessionKey != "" && meta.sessionKey != "default" && !strings.HasPrefix(meta.sessionKey, "caller:") {
		return meta.sessionKey
	}
	return ""
}

func (m *McpService) crewGatewayTools(ctx context.Context) []plugin.GatewayToolEntry {
	if m == nil || m.agents == nil {
		return nil
	}
	meta := mcpMetaFromContext(ctx)
	if meta.caller.Caller == protocol.CallerRemote || strings.HasPrefix(meta.actor.SessionID, "crew:") {
		return nil
	}
	defs := m.agents.CrewMcpToolDefs()
	if len(defs) == 0 {
		return nil
	}
	out := make([]plugin.GatewayToolEntry, 0, len(defs))
	for _, def := range defs {
		toolName := def.Name
		readOnly := toolName == "bots" || toolName == "runtimes" || toolName == "list"
		destructive := toolName == "close"
		out = append(out, plugin.GatewayToolEntry{
			Namespace:   "crew",
			Name:        toolName,
			Description: def.Description,
			InputSchema: def.InputSchema,
			ReplaySafe:  readOnly,
			ReadOnly:    readOnly,
			Destructive: destructive,
			Execute: func(execCtx context.Context, args json.RawMessage, toolCtx *tools.ToolContext) tools.ToolOutput {
				parentSID := resolveCrewParentSessionID(execCtx, toolCtx)
				res, rpcErr := m.agents.CallCrewMcpTool(execCtx, parentSID, toolName, args)
				if rpcErr != nil {
					return tools.ToolOutputError(rpcErr.Message)
				}
				return toolCallResultToOutput(res)
			},
		})
	}
	return out
}
