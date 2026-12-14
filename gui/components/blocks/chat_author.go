package blocks

import (
	"strings"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// ChatAuthorRole selects the same portrait in a conversation and its inbox notifications.
func ChatAuthorRole(m protocol.ChatMessage) string {
	low := strings.ToLower(m.Name + " " + m.From)
	if m.From == "user:self" || m.From == "user" || m.From == "owner" || m.Name == "你" || m.Name == "You" {
		return "owner"
	}
	if strings.HasPrefix(m.From, "user:") {
		return "member"
	}
	if strings.Contains(low, "orchestrator") || strings.Contains(low, "助手") || strings.Contains(low, "assistant") {
		return "orchestrator"
	}
	return "worker"
}
