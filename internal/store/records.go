package store

func parseMailboxSource(s string) (MailboxSource, bool) {
	switch MailboxSource(s) {
	case MailboxSourceChannel, MailboxSourceWorkspaceUser, MailboxSourceChannelDirect,
		MailboxSourceChannelOrchestrator, MailboxSourceIssueComment, MailboxSourcePassiveContext:
		return MailboxSource(s), true
	default:
		return "", false
	}
}

func parseMailboxStatus(s string) (MailboxStatus, bool) {
	switch MailboxStatus(s) {
	case MailboxStatusPending, MailboxStatusClaimed, MailboxStatusDone,
		MailboxStatusWithdrawn, MailboxStatusFailed:
		return MailboxStatus(s), true
	default:
		return "", false
	}
}
