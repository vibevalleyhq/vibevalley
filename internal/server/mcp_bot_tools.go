package server

import (
	"context"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
)

func allMcpToolDefs() []oarmcp.ToolDef {
	out := make([]oarmcp.ToolDef, 0, len(mcpToolDefs)+len(mcpBotToolDefs))
	out = append(out, mcpToolDefs...)
	out = append(out, mcpBotToolDefs...)
	return out
}

func (m *McpService) defaultBotAgentID(ctx context.Context) string {
	if aid := strings.TrimSpace(ActorFrom(ctx).AgentID); aid != "" {
		return aid
	}
	return "orchestrator"
}

func (m *McpService) prepareMcpBotToolCall(
	ctx context.Context,
	name string,
	arguments json.RawMessage,
) (json.RawMessage, *oarmcp.ToolCallResult, bool, *oarmcp.RpcError) {
	switch name {
	case "cron_create":
		in, err := decodeMcpArgs[protocol.CronRequest](arguments)
		if err != nil {
			return nil, nil, true, err
		}
		if in.Agent == nil || strings.TrimSpace(*in.Agent) == "" {
			aid := m.defaultBotAgentID(ctx)
			in.Agent = &aid
		}
		return marshalMcpPayload(in), nil, true, nil
	case "cron_update":
		in, err := decodeMcpArgs[protocol.CronUpdateInput](arguments)
		if err != nil {
			return nil, nil, true, err
		}
		res := oarmcp.TextToolResult("updated cron " + in.Id)
		return arguments, &res, true, nil
	case "cron_delete":
		in, err := decodeMcpArgs[protocol.CronDeleteInput](arguments)
		if err != nil {
			return nil, nil, true, err
		}
		res := oarmcp.TextToolResult("deleted cron " + in.Id)
		return arguments, &res, true, nil
	case "memory_list":
		in, err := decodeMcpArgs[protocol.MemorySearchInput](arguments)
		if err != nil {
			return nil, nil, true, err
		}
		if in.Agent == nil || strings.TrimSpace(*in.Agent) == "" {
			aid := m.defaultBotAgentID(ctx)
			in.Agent = &aid
		}
		return marshalMcpPayload(in), nil, true, nil
	case "memory_save":
		in, err := decodeMcpArgs[protocol.MemoryCreateInput](arguments)
		if err != nil {
			return nil, nil, true, err
		}
		if strings.TrimSpace(in.Agent) == "" {
			in.Agent = m.defaultBotAgentID(ctx)
		}
		return marshalMcpPayload(in), nil, true, nil
	case "memory_delete":
		in, err := decodeMcpArgs[protocol.MemoryDeleteInput](arguments)
		if err != nil {
			return nil, nil, true, err
		}
		if strings.TrimSpace(in.Agent) == "" {
			in.Agent = m.defaultBotAgentID(ctx)
		}
		res := oarmcp.TextToolResult("deleted memory " + in.Memory)
		return marshalMcpPayload(in), &res, true, nil
	default:
		return nil, nil, false, nil
	}
}

var mcpBotToolDefs = []oarmcp.ToolDef{
	{
		Name:        "cron_list",
		Description: "List all scheduled cron tasks configured in VibeValley.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	},
	{
		Name:        "cron_create",
		Description: "Create a scheduled task (reminder, daily briefing, periodic check) that proactively wakes the bot and posts results to a channel. `when` supports {kind:'once', at:<unix_ms>}, {kind:'every', minutes:<n>}, {kind:'daily', time:'HH:MM'}, {kind:'weekly', days:[1..7], time:'HH:MM'}, or {kind:'cron', expr:'0 9 * * *'}.",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"required":["name","text","when"],
			"properties":{
				"name":{"type":"string","description":"Short human-readable task name"},
				"text":{"type":"string","description":"Prompt or instruction the bot will execute when the schedule fires"},
				"channel":{"type":"string","description":"Target channel ID to post results to (defaults to general)"},
				"agent":{"type":"string","description":"Agent ID to execute the task (defaults to current bot)"},
				"repo":{"type":"string","description":"Optional repository name for workspace context"},
				"tz":{"type":"string","description":"IANA timezone name such as Asia/Shanghai or UTC"},
				"when":{"type":"object","description":"Schedule specification: {kind:'once'|'every'|'daily'|'weekly'|'cron', ...}"}
			}
		}`),
	},
	{
		Name:        "cron_update",
		Description: "Enable or disable an existing scheduled cron task by id.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"enabled":{"type":"boolean"}}}`),
	},
	{
		Name:        "cron_delete",
		Description: "Permanently delete a scheduled cron task by id.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "memory_list",
		Description: "List or search saved long-term memories for an agent (defaults to current bot).",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"agent":{"type":"string"},"repo":{"type":"string"},"text":{"type":"string"}}}`),
	},
	{
		Name:        "memory_save",
		Description: "Save a durable long-term memory (user preference, decision, recurring habit, or project fact) so the bot remembers it across future conversations.",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"required":["text"],
			"properties":{
				"agent":{"type":"string","description":"Agent ID (defaults to current bot)"},
				"text":{"type":"string","description":"Concise memory statement to remember"},
				"scope":{"type":"string","enum":["agent","repo","farm"],"description":"Visibility scope"},
				"repo":{"type":"string","description":"Optional repo name when scope is repo"}
			}
		}`),
	},
	{
		Name:        "memory_delete",
		Description: "Delete an outdated or incorrect long-term memory by memory id.",
		InputSchema: json.RawMessage(`{"type":"object","required":["memory"],"properties":{"agent":{"type":"string","description":"Agent ID (defaults to current bot)"},"memory":{"type":"string","description":"Memory ID to delete"}}}`),
	},
}
