package core

import (
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// IssueStatusLabel returns the localized display name for status.
func IssueStatusLabel(status protocol.IssueStatus) string {
	switch status {
	case protocol.IssueStatusBacklog:
		return locales.MobileStatusBacklog()
	case protocol.IssueStatusTodo:
		return locales.MobileStatusTodo()
	case protocol.IssueStatusInProgress:
		return locales.MobileStatusInProgress()
	case protocol.IssueStatusInReview:
		return locales.MobileStatusInReview()
	case protocol.IssueStatusDone:
		return locales.MobileStatusDone()
	case protocol.IssueStatusCanceled:
		return locales.MobileStatusCanceled()
	default:
		return string(status)
	}
}

// ChatAuthorRole selects the same portrait role in a conversation and its inbox notifications.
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

// InboxKindLabel returns the localized category label shared by the dashboard and both inboxes.
func InboxKindLabel(k protocol.InboxKind, fallback string) string {
	switch k {
	case protocol.InboxKindReview:
		return locales.SharedStatusInReview()
	case protocol.InboxKindMention:
		return locales.InboxMention()
	case protocol.InboxKindAsk, protocol.InboxKindCronAsk:
		return locales.MobileAwaitingReply()
	case protocol.InboxKindFix, protocol.InboxKindConflict:
		return locales.InboxFix()
	case protocol.InboxKindBudgetReached:
		return locales.InboxBudget()
	case protocol.InboxKindInterrupted:
		return locales.InboxInterrupted()
	}
	if fallback != "" {
		return fallback
	}
	return locales.InboxInbox()
}
