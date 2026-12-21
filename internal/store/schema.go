// Package store implements VibeValley's L2 SQLite persistence adapter.
//
// All 38 SQL table definitions (30 business tables, 2 mechanism tables, 6 durable
// agent tables) and internal row structures are kept private inside internal/store.
package store

import "vibevalley.dev/vibevalley/pkg/db"

// SchemaTable is the exhaustive catalog of every server & kit SQL table in server.db
// (excluding the 6 durable_* tables, which live in DurableTable).
type SchemaTable uint8

const (
	TableAttachment SchemaTable = iota
	TableChannel
	TableChannelAgentBinding
	TableChannelMention
	TableChannelMessage
	TableChannelParticipant
	TableConnectorAccount
	TableConnectorInbound
	TableConnectorOutbox
	TableCron
	TableEntityLink
	TableIssue
	TableIssueActivity
	TableIssueComment
	TableMediaInput
	TableMediaInputPin
	TableMediaJob
	TableMediaLibraryItem
	TableMemory
	TableNote
	TableNoteChange
	TableNoteCollab
	TableNoteComment
	TableNoteSuggestion
	TableNoteVersion
	TableProject
	TablePull
	TableRemoteDevice
	TableSession
	TableSessionEvent
	TableSessionInbox
	TableSessionRun
	TableOutboxItem
	TableSeqCounter
)

// AllSchemaTables lists all 31 server + kit tables in server.db.
var AllSchemaTables = []SchemaTable{
	TableAttachment,
	TableChannel,
	TableChannelAgentBinding,
	TableChannelMention,
	TableChannelMessage,
	TableChannelParticipant,
	TableConnectorAccount,
	TableConnectorInbound,
	TableConnectorOutbox,
	TableCron,
	TableEntityLink,
	TableIssue,
	TableIssueActivity,
	TableIssueComment,
	TableMediaInput,
	TableMediaInputPin,
	TableMediaJob,
	TableMediaLibraryItem,
	TableMemory,
	TableNote,
	TableNoteChange,
	TableNoteCollab,
	TableNoteComment,
	TableNoteSuggestion,
	TableNoteVersion,
	TableProject,
	TablePull,
	TableRemoteDevice,
	TableSession,
	TableSessionEvent,
	TableSessionInbox,
	TableSessionRun,
	TableOutboxItem,
	TableSeqCounter,
}

// TableName returns the canonical SQL table name.
func (t SchemaTable) TableName() string {
	switch t {
	case TableAttachment:
		return "attachment"
	case TableChannel:
		return "channel"
	case TableChannelAgentBinding:
		return "channel_agent_binding"
	case TableChannelMention:
		return "channel_mention"
	case TableChannelMessage:
		return "channel_message"
	case TableChannelParticipant:
		return "channel_participant"
	case TableConnectorAccount:
		return "connector_account"
	case TableConnectorInbound:
		return "connector_inbound"
	case TableConnectorOutbox:
		return "connector_outbox"
	case TableCron:
		return "cron"
	case TableEntityLink:
		return "entity_link"
	case TableIssue:
		return "issue"
	case TableIssueActivity:
		return "issue_activity"
	case TableIssueComment:
		return "issue_comment"
	case TableMediaInput:
		return "media_input"
	case TableMediaInputPin:
		return "media_input_pin"
	case TableMediaJob:
		return "media_job"
	case TableMediaLibraryItem:
		return "media_library_item"
	case TableMemory:
		return "memory"
	case TableNote:
		return "note"
	case TableNoteChange:
		return "note_change"
	case TableNoteCollab:
		return "note_collab"
	case TableNoteComment:
		return "note_comment"
	case TableNoteSuggestion:
		return "note_suggestion"
	case TableNoteVersion:
		return "note_version"
	case TableProject:
		return "project"
	case TablePull:
		return "pull"
	case TableRemoteDevice:
		return "remote_device"
	case TableSession:
		return "session"
	case TableSessionEvent:
		return "session_event"
	case TableSessionInbox:
		return "session_inbox"
	case TableSessionRun:
		return "session_run"
	case TableOutboxItem:
		return "outbox_item"
	case TableSeqCounter:
		return "seq_counter"
	default:
		return ""
	}
}

// DurableTable is the exhaustive catalog of all 6 durable agent execution tables.
type DurableTable uint8

const (
	DurableConversation DurableTable = iota
	DurableDocument
	DurableEntry
	DurableSignal
	DurableSubmission
	DurableTask
)

// AllDurableTables lists all 6 durable execution tables.
var AllDurableTables = []DurableTable{
	DurableConversation,
	DurableDocument,
	DurableEntry,
	DurableSignal,
	DurableSubmission,
	DurableTask,
}

// TableName returns the canonical SQL table name.
func (t DurableTable) TableName() string {
	switch t {
	case DurableConversation:
		return "durable_conversation"
	case DurableDocument:
		return "durable_document"
	case DurableEntry:
		return "durable_entry"
	case DurableSignal:
		return "durable_signal"
	case DurableSubmission:
		return "durable_submission"
	case DurableTask:
		return "durable_task"
	default:
		return ""
	}
}

// Private table definitions (exact column order & names matching crates/store-sql + v/db + v/agent).
// Kept unexported so DB table schemas never leak outside internal/store.
var (
	tblAttachment = db.ExpectedTable{
		Name:    "attachment",
		Columns: []string{"id", "name", "type", "size", "created_at"},
	}
	tblChannel = db.ExpectedTable{
		Name: "channel",
		Columns: []string{
			"id", "type", "is_default", "root_id", "root_number", "last_number",
			"reply_count", "created_at", "name", "description", "repo", "parent_id",
			"revision", "category", "position", "archived_at", "notify",
		},
	}
	tblChannelAgentBinding = db.ExpectedTable{
		Name:    "channel_agent_binding",
		Columns: []string{"channel_id", "agent_id", "resident_session_id", "updated_at"},
	}
	tblChannelMention = db.ExpectedTable{
		Name:    "channel_mention",
		Columns: []string{"message_id", "target_id"},
	}
	tblChannelMessage = db.ExpectedTable{
		Name: "channel_message",
		Columns: []string{
			"id", "channel_id", "number", "sender_id", "sender_kind", "sender_name",
			"sender_agent", "kind", "body", "meta", "system_code", "send_key",
			"created_at", "revision", "reply_number", "edited_at", "deleted_at",
			"pinned_at", "reactions", "has_file", "has_image", "has_link",
		},
	}
	tblChannelParticipant = db.ExpectedTable{
		Name: "channel_participant",
		Columns: []string{
			"channel_id", "participant_id", "kind", "name", "agent_id", "is_home",
			"from_number", "read_number", "read_at", "joined_at", "left_at",
		},
	}
	tblConnectorAccount = db.ExpectedTable{
		Name: "connector_account",
		Columns: []string{
			"connector", "secrets", "user_id", "pair_code", "cursor", "reply_context",
			"last_inbound", "paused_until", "connected_at", "channel_id",
		},
	}
	tblConnectorInbound = db.ExpectedTable{
		Name: "connector_inbound",
		Columns: []string{
			"seq", "connector", "ext_id", "from_id", "body", "reply",
			"quoted", "message_id", "created_at", "delivered",
		},
	}
	tblConnectorOutbox = db.ExpectedTable{
		Name: "connector_outbox",
		Columns: []string{
			"seq", "connector", "message_id", "body", "meta", "state",
			"ext_id", "error", "created_at", "available_at", "sent_at", "locked_until",
		},
	}
	tblCron = db.ExpectedTable{
		Name: "cron",
		Columns: []string{
			"id", "name", "body", "channel_id", "agent", "repo", "issue_id",
			"spec", "tz", "enabled", "created_at", "last_run", "set_by", "pending", "revision",
		},
	}
	tblEntityLink = db.ExpectedTable{
		Name: "entity_link",
		Columns: []string{
			"source_kind", "source_id", "kind", "target_kind", "target_id",
			"origin", "reason", "created_by", "created_at",
		},
	}
	tblIssue = db.ExpectedTable{
		Name: "issue",
		Columns: []string{
			"id", "number", "title", "repo", "machine_id", "priority", "status",
			"rank", "deliver", "parent", "created_at", "queued_at", "closed_at",
			"reviewed_at", "canceled", "delivered", "mandate", "constraints", "conflict",
			"last_run", "answer", "delivery_evidence", "blocked_by", "findings",
			"questions", "assignments", "attachments", "tags_json", "start_at", "due_at",
			"owner", "body_note_id", "auto_review", "refining", "acceptance_note_id",
			"acceptance", "revision",
		},
	}
	tblIssueActivity = db.ExpectedTable{
		Name:    "issue_activity",
		Columns: []string{"id", "issue_id", "kind", "actor", "payload", "created_at"},
	}
	tblIssueComment = db.ExpectedTable{
		Name: "issue_comment",
		Columns: []string{
			"id", "issue_id", "author", "body", "mentions", "attachments",
			"send_key", "created_at", "updated_at",
		},
	}
	tblMediaInput = db.ExpectedTable{
		Name:    "media_input",
		Columns: []string{"id", "metadata", "size", "phase", "hash", "created_at", "expires_at"},
	}
	tblMediaInputPin = db.ExpectedTable{
		Name:    "media_input_pin",
		Columns: []string{"input_id", "holder"},
	}
	tblMediaJob = db.ExpectedTable{
		Name:    "media_job",
		Columns: []string{"id", "kind", "phase", "data", "created_at", "updated_at"},
	}
	tblMediaLibraryItem = db.ExpectedTable{
		Name:    "media_library_item",
		Columns: []string{"attachment_id", "kind", "origin", "added_at", "last_at", "source_job_id", "removed_at"},
	}
	tblMemory = db.ExpectedTable{
		Name: "memory",
		Columns: []string{
			"id", "agent", "kind", "scope", "title", "body", "repo", "session",
			"author", "importance", "replaced_by", "created_at", "updated_at",
			"recalled", "recalled_at",
		},
	}
	tblNote = db.ExpectedTable{
		Name: "note",
		Columns: []string{
			"id", "title", "note_type", "parent_id", "sort_order", "in_tree",
			"preview_json", "by_id", "by_name", "version", "seq",
			"human_touched_paths", "created_at", "updated_at",
		},
	}
	tblNoteChange = db.ExpectedTable{
		Name:    "note_change",
		Columns: []string{"note_id", "seq", "kind", "batch_id", "actor", "targets", "payload", "created_at"},
	}
	tblNoteCollab = db.ExpectedTable{
		Name:    "note_collab",
		Columns: []string{"note_id", "snapshot", "updated_at"},
	}
	tblNoteComment = db.ExpectedTable{
		Name: "note_comment",
		Columns: []string{
			"id", "note_id", "parent_id", "block_id", "quote",
			"cursor_start", "cursor_end", "start_offset", "end_offset",
			"author_id", "author_name", "author_kind", "body", "mentions_json",
			"status", "created_at", "updated_at", "resolved_at", "resolved_by",
		},
	}
	tblNoteSuggestion = db.ExpectedTable{
		Name: "note_suggestion",
		Columns: []string{
			"id", "note_id", "path", "author", "origin", "at_rev", "base_hash",
			"change", "cursor_start", "cursor_end", "start_offset", "end_offset",
			"status", "created_at", "resolved_at", "resolved_by",
		},
	}
	tblNoteVersion = db.ExpectedTable{
		Name:    "note_version",
		Columns: []string{"note_id", "version", "storage_id", "size", "note", "by_id", "by_name", "created_at"},
	}
	tblProject = db.ExpectedTable{
		Name: "project",
		Columns: []string{
			"id", "name", "description", "repositories_json", "default_repository",
			"archived", "created_at", "updated_at",
		},
	}
	tblPull = db.ExpectedTable{
		Name: "pull",
		Columns: []string{
			"id", "platform", "repo", "number", "url", "branch", "base", "state",
			"issue_id", "check_fingerprint", "check_revision", "known_events",
			"created_at", "updated_at",
		},
	}
	tblRemoteDevice = db.ExpectedTable{
		Name: "remote_device",
		Columns: []string{
			"id", "name", "platform", "token_hash", "scope", "created_at",
			"last_seen_at", "expires_at", "revoked_at",
		},
	}
	tblSession = db.ExpectedTable{
		Name: "session",
		Columns: []string{
			"id", "controller", "role", "name", "profile", "runtime", "brief", "cwd",
			"policy", "bindings", "hired_at", "runs", "last_run", "spent",
			"tool_connections", "machine", "phase", "departed", "title", "model",
			"effort", "agent_session", "run", "mode",
			"owner_type", "owner_id", "user_questions", "permission_mode", "crew_state",
		},
	}
	tblSessionEvent = db.ExpectedTable{
		Name:    "session_event",
		Columns: []string{"session_id", "seq", "run_id", "event_type", "payload"},
	}
	tblSessionInbox = db.ExpectedTable{
		Name: "session_inbox",
		Columns: []string{
			"id", "recipient_kind", "recipient_id", "idempotency_key", "source",
			"channel_id", "source_message_id", "reason", "wakes", "held_by",
			"payload", "status", "result", "created_at", "updated_at", "locked_until",
		},
	}
	tblSessionRun = db.ExpectedTable{
		Name: "session_run",
		Columns: []string{
			"id", "session", "triggered_by", "heard", "started_at", "ended_at",
			"outcome", "summary", "spent", "subagent_summary",
			"needs_reconciliation", "fix", "pgid",
		},
	}

	// 2 kit/db mechanism tables.
	tblOutboxItem = db.ExpectedTable{
		Name: "outbox_item",
		Columns: []string{
			"id", "topic", "payload_json", "status", "attempts",
			"available_at", "created_at", "last_error", "locked_until",
		},
	}
	tblSeqCounter = db.ExpectedTable{
		Name:    "seq_counter",
		Columns: []string{"name", "last_number"},
	}

	// 6 durable agent tables (v/agent/src/durable/entities/).
	tblDurableConversation = db.ExpectedTable{
		Name: "durable_conversation",
		Columns: []string{
			"id", "owner_task_id", "parent_id", "fork_entry_seq", "head_seq",
			"next_seq", "provider_affinity", "metadata_json", "created_at_ms", "updated_at_ms",
		},
	}
	tblDurableDocument = db.ExpectedTable{
		Name:    "durable_document",
		Columns: []string{"scope_kind", "scope_id", "doc_kind", "rev", "state_json", "updated_at_ms"},
	}
	tblDurableEntry = db.ExpectedTable{
		Name:    "durable_entry",
		Columns: []string{"conversation_id", "seq", "kind", "payload_json", "created_at_ms"},
	}
	tblDurableSignal = db.ExpectedTable{
		Name: "durable_signal",
		Columns: []string{
			"id", "insert_seq", "task_id", "signal_name", "signal_key",
			"payload_json", "consumed", "consumed_at_ms", "created_at_ms",
		},
	}
	tblDurableSubmission = db.ExpectedTable{
		Name: "durable_submission",
		Columns: []string{
			"id", "conversation_id", "request_id", "kind", "status",
			"payload_json", "notify_task_id", "result_json", "created_at_ms", "updated_at_ms",
		},
	}
	tblDurableTask = db.ExpectedTable{
		Name: "durable_task",
		Columns: []string{
			"id", "conversation_id", "owner_task_id", "dedup_key", "kind",
			"is_model_task", "status", "terminal_reason", "restart_count", "restart_limit",
			"phase_name", "checkpoint_json", "wake_until_ms", "wait_mode",
			"wait_task_ids_json", "wait_signal_name", "memo_json", "result_json",
			"error_text", "created_at_ms", "updated_at_ms",
		},
	}
	tblDomainKV = db.ExpectedTable{
		Name:    "domain_kv",
		Columns: []string{"namespace", "key", "value_json", "updated_at"},
	}
	tblAppUser = db.ExpectedTable{
		Name:    "app_user",
		Columns: []string{"id", "handle", "display_name", "email", "avatar_url", "password_hash", "role", "status", "created_at", "updated_at"},
	}
	tblUserIdentity = db.ExpectedTable{
		Name:    "user_identity",
		Columns: []string{"provider", "subject", "user_id", "email", "profile_json", "created_at"},
	}
	tblUserToken = db.ExpectedTable{
		Name:    "user_token",
		Columns: []string{"id", "user_id", "kind", "name", "platform", "token_hash", "token_prefix", "scope", "created_at", "last_used_at", "expires_at", "revoked_at"},
	}
	tblUserInvite = db.ExpectedTable{
		Name:    "user_invite",
		Columns: []string{"code", "role", "created_by", "max_uses", "used_count", "expires_at", "revoked_at", "created_at"},
	}
	tblChannelPolicy = db.ExpectedTable{
		Name:    "channel_policy",
		Columns: []string{"channel_id", "visibility", "created_by", "created_at", "updated_at"},
	}
)

var businessTableDefs = []db.ExpectedTable{
	tblAppUser,
	tblAttachment,
	tblChannel,
	tblChannelAgentBinding,
	tblChannelMention,
	tblChannelMessage,
	tblChannelParticipant,
	tblChannelPolicy,
	tblConnectorAccount,
	tblConnectorInbound,
	tblConnectorOutbox,
	tblCron,
	tblDomainKV,
	tblEntityLink,
	tblIssue,
	tblIssueActivity,
	tblIssueComment,
	tblMediaInput,
	tblMediaInputPin,
	tblMediaJob,
	tblMediaLibraryItem,
	tblMemory,
	tblNote,
	tblNoteChange,
	tblNoteCollab,
	tblNoteComment,
	tblNoteSuggestion,
	tblNoteVersion,
	tblProject,
	tblPull,
	tblRemoteDevice,
	tblSession,
	tblSessionEvent,
	tblSessionInbox,
	tblSessionRun,
	tblUserIdentity,
	tblUserInvite,
	tblUserToken,
}

var kitTableDefs = []db.ExpectedTable{
	tblOutboxItem,
	tblSeqCounter,
}

var durableTableDefs = []db.ExpectedTable{
	tblDurableConversation,
	tblDurableDocument,
	tblDurableEntry,
	tblDurableSignal,
	tblDurableSubmission,
	tblDurableTask,
}

// ExpectedFullSchema returns ExpectedTable descriptors for all 38 tables
// (30 business + 2 mechanism + 6 durable).
func ExpectedFullSchema() []db.ExpectedTable {
	out := make([]db.ExpectedTable, 0, len(businessTableDefs)+len(kitTableDefs)+len(durableTableDefs))
	for _, t := range businessTableDefs {
		out = append(out, t)
	}
	for _, t := range kitTableDefs {
		out = append(out, t)
	}
	for _, t := range durableTableDefs {
		out = append(out, t)
	}
	return out
}
