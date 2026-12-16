package server

import (
	"context"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/extensions/vivianplugin"
)

// CrewGatewaySource returns a GatewaySource exposing the official 8-tool OAR Crew
// namespace (`runtimes`, `run`, `spawn`, `send`, `wait`, `list`, `interrupt`, `close`)
// bound to the calling parent session.
func (m *McpService) CrewGatewaySource() vivianplugin.GatewaySource {
	return vivianplugin.GatewaySourceFunc(m.crewGatewayTools)
}

func resolveCrewParentSessionID(ctx context.Context, toolCtx *core.ToolContext) string {
	if sid := strings.TrimSpace(actor.From(ctx).SessionID); sid != "" {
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

func (m *McpService) crewGatewayTools(ctx context.Context) []vivianplugin.GatewayToolEntry {
	if m == nil || m.agents == nil {
		return nil
	}
	meta := mcpMetaFromContext(ctx)
	if meta.caller.Caller == protocol.CallerRemote {
		return nil
	}
	defs := m.agents.CrewMcpToolDefs()
	if len(defs) == 0 {
		return nil
	}
	out := make([]vivianplugin.GatewayToolEntry, 0, len(defs))
	for _, def := range defs {
		toolName := def.Name
		readOnly := toolName == "runtimes" || toolName == "list"
		destructive := toolName == "close"
		out = append(out, vivianplugin.GatewayToolEntry{
			Namespace:   "crew",
			Name:        toolName,
			Description: def.Description,
			InputSchema: def.InputSchema,
			ReplaySafe:  readOnly,
			ReadOnly:    readOnly,
			Destructive: destructive,
			Execute: func(execCtx context.Context, args json.RawMessage, toolCtx *core.ToolContext) core.ToolOutput {
				parentSID := resolveCrewParentSessionID(execCtx, toolCtx)
				res, rpcErr := m.agents.CallCrewMcpTool(execCtx, parentSID, toolName, args)
				if rpcErr != nil {
					return core.ToolOutputError(rpcErr.Message)
				}
				return toolCallResultToOutput(res)
			},
		})
	}
	return out
}
