package store

import "vibevalley.dev/vibevalley/internal/protocol"

// NewMemory is the insert payload for a persisted agent memory row.
type NewMemory struct {
	ID         string
	Agent      string
	Kind       protocol.MemoryKind
	Scope      string
	Title      *string
	Body       string
	Repo       *string
	Session    *string
	Author     protocol.ActorKind
	Importance int64
	CreatedAt  int64
}

// SessionConfig holds per-session model/title/effort/permission preferences stored on `session`.
type SessionConfig struct {
	UserQuestions  *bool                           `json:"userQuestions,omitempty"`
	Title          *string                         `json:"title,omitempty"`
	Model          *string                         `json:"model,omitempty"`
	Effort         *string                         `json:"effort,omitempty"`
	PermissionMode *protocol.SessionPermissionMode `json:"permissionMode,omitempty"`
}

// SessionExtra holds runtime session resumption pointers (`agentSession`, active `run`).
type SessionExtra struct {
	AgentSession *string `json:"agentSession,omitempty"`
	Run          *string `json:"run,omitempty"`
}

// MailboxSource categorizes session mailbox entries stored in `session_inbox`.
type MailboxSource string

const (
	MailboxSourceChannel             MailboxSource = "channel"
	MailboxSourceWorkspaceUser       MailboxSource = "workspace_user"
	MailboxSourceChannelDirect       MailboxSource = "channel_direct"
	MailboxSourceChannelOrchestrator MailboxSource = "channel_orchestrator"
	MailboxSourceIssueComment        MailboxSource = "issue_comment"
	MailboxSourcePassiveContext      MailboxSource = "passive_context"
)

func ParseMailboxSource(s string) (MailboxSource, bool) {
	switch MailboxSource(s) {
	case MailboxSourceChannel, MailboxSourceWorkspaceUser, MailboxSourceChannelDirect,
		MailboxSourceChannelOrchestrator, MailboxSourceIssueComment, MailboxSourcePassiveContext:
		return MailboxSource(s), true
	default:
		return "", false
	}
}

// MailboxStatus tracks lifecycle state for a session mailbox row in `session_inbox`.
type MailboxStatus string

const (
	MailboxStatusPending   MailboxStatus = "pending"
	MailboxStatusClaimed   MailboxStatus = "claimed"
	MailboxStatusDone      MailboxStatus = "done"
	MailboxStatusWithdrawn MailboxStatus = "withdrawn"
	MailboxStatusFailed    MailboxStatus = "failed"
)

func ParseMailboxStatus(s string) (MailboxStatus, bool) {
	switch MailboxStatus(s) {
	case MailboxStatusPending, MailboxStatusClaimed, MailboxStatusDone,
		MailboxStatusWithdrawn, MailboxStatusFailed:
		return MailboxStatus(s), true
	default:
		return "", false
	}
}

// MailboxEntry is a session-addressed durable work item in `session_inbox`.
type MailboxEntry struct {
	ID              int64
	SessionID       string
	IdempotencyKey  string
	Source          MailboxSource
	SourceMessageID *string
	Payload         string
	Status          MailboxStatus
	CreatedAt       int64
	UpdatedAt       int64
	Result          *string
}
