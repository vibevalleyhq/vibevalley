package core

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// PermissionRuleKey computes the canonical session-scoped allowAlways rule key for a tool request.
// It returns "" for unidentified generic execute/shell calls so empty metadata never acts as a wildcard.
func PermissionRuleKey(tool, summary string, input json.RawMessage) string {
	trimmedSummary := strings.TrimSpace(summary)
	var fields map[string]json.RawMessage
	if len(input) > 0 && json.Unmarshal(input, &fields) == nil {
		server := firstJSONStringField(fields, "ServerName", "serverName", "server")
		toolName := firstJSONStringField(fields, "ToolName", "toolName")
		if server != "" && toolName != "" {
			return "mcp:" + strings.ToLower(server) + "/" + toolName
		}
	}
	if strings.HasPrefix(trimmedSummary, "MCP Tool ") {
		return "mcp_title:" + trimmedSummary
	}
	lowTool := strings.ToLower(strings.TrimSpace(tool))
	switch lowTool {
	case "", "tool", "bash", "execute", "shell", "command", "run_command":
		if cmd := firstJSONStringField(fields, "command", "cmd", "CommandLine", "commandLine"); cmd != "" {
			return "cmd:" + cmd
		}
		if trimmedSummary != "" {
			return "cmd_summary:" + lowTool + ":" + trimmedSummary
		}
		return ""
	default:
		return "tool:" + lowTool
	}
}

func firstJSONStringField(fields map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		raw, ok := fields[key]
		if !ok || len(raw) == 0 {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

// IsReadOnlyDiscoveryRule reports whether ruleKey identifies VibeValley's read-only gateway discovery tool.
func IsReadOnlyDiscoveryRule(ruleKey string) bool {
	return ruleKey == "mcp:vibevalley/vv_list_tools" || ruleKey == "mcp_title:MCP Tool vv_list_tools"
}

// RespondPermissionWithFallback invokes respond with decision, retrying with AllowOnce when an explicit
// AllowAlways decision is unsupported by the underlying driver.
func RespondPermissionWithFallback(
	ctx context.Context,
	respond func(context.Context, string, PermissionDecision) error,
	requestID string,
	decision PermissionDecision,
) error {
	err := respond(ctx, requestID, decision)
	if err != nil && decision.Kind == DecisionAllowAlways {
		var ae *AgentError
		if errors.As(err, &ae) && ae.Kind == ErrUnsupported {
			return respond(ctx, requestID, AllowOnce())
		}
	}
	return err
}
