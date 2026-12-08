// Package storetypes holds domain persistence value types shared across
// internal/agent and internal/storesql.
package storetypes

import "vibevalley.dev/vibevalley/internal/protocol"

// NewMemory is the insert payload for a newly created agent memory entry.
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

// SessionConfig holds mutable per-session configuration persisted across restarts.
type SessionConfig struct {
	Title          *string
	Model          *string
	Effort         *string
	PermissionMode *protocol.SessionPermissionMode
}

// SessionExtra holds runtime-private per-session resume and active run metadata.
type SessionExtra struct {
	AgentSession *string `json:"agent_session,omitempty"`
	Run          *string `json:"run,omitempty"`
}

// MailboxSource identifies the producer of a durable session mailbox entry.
type MailboxSource string

const (
	MailboxSourceWorkspaceUser       MailboxSource = "workspace_user"
	MailboxSourceChannelDirect       MailboxSource = "channel_direct"
	MailboxSourceChannelOrchestrator MailboxSource = "channel_orchestrator"
	MailboxSourceIssueComment        MailboxSource = "issue_comment"
	MailboxSourcePassiveContext      MailboxSource = "passive_context"
)

// MailboxStatus tracks the lifecycle state of a durable session mailbox entry.
type MailboxStatus string

const (
	MailboxStatusPending   MailboxStatus = "pending"
	MailboxStatusClaimed   MailboxStatus = "claimed"
	MailboxStatusDone      MailboxStatus = "done"
	MailboxStatusFailed    MailboxStatus = "failed"
	MailboxStatusWithdrawn MailboxStatus = "withdrawn"
)

// MailboxEntry is one durable row in session_inbox.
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
