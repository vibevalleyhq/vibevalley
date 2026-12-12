package blocks

import (
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// InboxKindLabel is shared by the dashboard and both inboxes.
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

func InboxKindTone(k protocol.InboxKind) design.TagTone {
	switch k {
	case protocol.InboxKindFix, protocol.InboxKindConflict, protocol.InboxKindBudgetReached:
		return design.TagToneBad
	case protocol.InboxKindAsk, protocol.InboxKindQuiet, protocol.InboxKindInterrupted, protocol.InboxKindCronAsk, protocol.InboxKindReview:
		return design.TagToneWait
	default:
		return design.TagToneNeutral
	}
}
