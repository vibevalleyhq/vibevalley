package agent

import (
	"context"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

func permissionAllowRuleKey(tool, summary string, input json.RawMessage) string {
	trimmedSummary := strings.TrimSpace(summary)
	var fields map[string]json.RawMessage
	if len(input) > 0 && json.Unmarshal(input, &fields) == nil {
		server := firstJSONString(fields, "ServerName", "serverName", "server")
		toolName := firstJSONString(fields, "ToolName", "toolName")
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
		if cmd := firstJSONString(fields, "command", "cmd", "CommandLine", "commandLine"); cmd != "" {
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

func firstJSONString(fields map[string]json.RawMessage, keys ...string) string {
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

func isAlwaysAutoAllowedRule(ruleKey string) bool {
	return ruleKey == "mcp:vibevalley/vv_list_tools" || ruleKey == "mcp_title:MCP Tool vv_list_tools"
}

func (b *Bridge) isSessionToolAlwaysAllowed(sessionID, ruleKey string) bool {
	if b == nil || sessionID == "" || ruleKey == "" {
		return false
	}
	b.alwaysAllowedMu.Lock()
	defer b.alwaysAllowedMu.Unlock()
	rules := b.sessionAllowAlways[sessionID]
	return rules[ruleKey]
}

func (b *Bridge) recordSessionToolAlwaysAllowed(sessionID, ruleKey string) {
	if b == nil || sessionID == "" || ruleKey == "" {
		return
	}
	b.alwaysAllowedMu.Lock()
	if b.sessionAllowAlways == nil {
		b.sessionAllowAlways = make(map[string]map[string]bool)
	}
	rules := b.sessionAllowAlways[sessionID]
	if rules == nil {
		rules = make(map[string]bool)
		b.sessionAllowAlways[sessionID] = rules
	}
	rules[ruleKey] = true
	b.alwaysAllowedMu.Unlock()
}

func (b *Bridge) clearSessionToolAlwaysAllowed(sessionID string) {
	if b == nil || sessionID == "" {
		return
	}
	b.alwaysAllowedMu.Lock()
	delete(b.sessionAllowAlways, sessionID)
	b.alwaysAllowedMu.Unlock()
}

func (m *managedLiveSession) setPendingPermRule(reqID, ruleKey string) {
	if m == nil || reqID == "" {
		return
	}
	m.mu.Lock()
	if m.pendingPermRules == nil {
		m.pendingPermRules = make(map[string]string)
	}
	m.pendingPermRules[reqID] = ruleKey
	m.mu.Unlock()
}

func (m *managedLiveSession) getPendingPermRule(reqID string) string {
	if m == nil || reqID == "" {
		return ""
	}
	m.mu.Lock()
	ruleKey := m.pendingPermRules[reqID]
	m.mu.Unlock()
	return ruleKey
}

func (m *managedLiveSession) deletePendingPermRule(reqID string) {
	if m == nil || reqID == "" {
		return
	}
	m.mu.Lock()
	delete(m.pendingPermRules, reqID)
	m.mu.Unlock()
}

func (m *managedLiveSession) takeMatchingPendingPermReqs(ruleKey, excludeReqID string) []string {
	if m == nil || ruleKey == "" {
		return nil
	}
	m.mu.Lock()
	var matched []string
	for id, rk := range m.pendingPermRules {
		if id != excludeReqID && rk == ruleKey {
			matched = append(matched, id)
			delete(m.pendingPermRules, id)
		}
	}
	m.mu.Unlock()
	return matched
}

func (b *Bridge) respondSessionPermWithFallback(ctx context.Context, sess oarcore.Session, requestID string, decision oarcore.PermissionDecision) error {
	err := sess.RespondPermission(ctx, requestID, decision)
	if err != nil && decision.Kind == oarcore.DecisionAllowAlways && isUnsupportedAgentError(err) {
		return sess.RespondPermission(ctx, requestID, oarcore.AllowOnce())
	}
	return err
}

func (b *Bridge) handleLivePermissionRequested(ms *managedLiveSession, sessionID string, k oarcore.EventKind, sink LiveTurnSink) {
	ruleKey := permissionAllowRuleKey(k.Tool, k.Summary, k.Input)
	if ruleKey != "" && (isAlwaysAutoAllowedRule(ruleKey) || b.isSessionToolAlwaysAllowed(sessionID, ruleKey)) {
		if err := b.respondSessionPermWithFallback(context.Background(), ms.sess, k.RequestID, oarcore.AllowAlways()); err == nil {
			return
		}
	}
	ms.setPendingPermRule(k.RequestID, ruleKey)
	if sink.OnPermissionRequest != nil {
		var inStr *string
		if len(k.Input) > 0 {
			s := string(k.Input)
			inStr = &s
		}
		sink.OnPermissionRequest(protocol.SessionPermissionRequest{
			RequestId: k.RequestID,
			Tool:      k.Tool,
			Summary:   k.Summary,
			Input:     inStr,
		})
	}
}
