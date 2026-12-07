package core

import "vibevalley.dev/vibevalley/internal/protocol"

type NewMemory struct {
	Id         string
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

type SessionConfig struct {
	Title          *string
	Model          *string
	Effort         *string
	PermissionMode *protocol.SessionPermissionMode
}

type SessionExtra struct {
	AgentSession *string `json:"agent_session"`
	Run          *string `json:"run,omitempty"`
}

type MailboxSource string

const (
	MailboxSourceWorkspaceUser       MailboxSource = "workspace_user"
	MailboxSourceChannelDirect       MailboxSource = "channel_direct"
	MailboxSourceChannelOrchestrator MailboxSource = "channel_orchestrator"
	MailboxSourceIssueComment        MailboxSource = "issue_comment"
	MailboxSourcePassiveContext      MailboxSource = "passive_context"
)

type MailboxStatus string

const (
	MailboxStatusPending   MailboxStatus = "pending"
	MailboxStatusClaimed   MailboxStatus = "claimed"
	MailboxStatusDone      MailboxStatus = "done"
	MailboxStatusFailed    MailboxStatus = "failed"
	MailboxStatusWithdrawn MailboxStatus = "withdrawn"
)

type MailboxEntry struct {
	Id              int64
	SessionId       string
	IdempotencyKey  string
	Source          MailboxSource
	SourceMessageId *string
	Payload         string
	Status          MailboxStatus
	CreatedAt       int64
	UpdatedAt       int64
	Result          *string
}
