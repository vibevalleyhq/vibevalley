use std::sync::LazyLock;

use serde::Deserialize;

pub(super) use crate::agent::profile::prompts::render;

#[derive(Deserialize)]
pub(super) struct RegistryReplies {
    pub(super) orchestrator_name: String,
}

#[derive(Deserialize)]
pub(super) struct ToolsetReplies {
    pub(super) denied_role: String,
    pub(super) denied_toolset: String,
    pub(super) denied_disabled: String,
}

#[derive(Deserialize)]
pub(super) struct MemoryReplies {
    pub(super) own_memory: String,
    pub(super) repo_scope: String,
    pub(super) all_repos: String,
    pub(super) saved_helper: String,
    pub(super) saved_orchestrator: String,
}

#[derive(Deserialize)]
pub(super) struct DispatchReplies {
    pub(super) read_only_mode: String,
    pub(super) unknown_tool: String,
    pub(super) unknown_caller: String,
    pub(super) invalid_args: String,
}

#[derive(Deserialize)]
pub(super) struct PlanReplies {
    pub(super) no_repos: String,
    pub(super) not_git_note: String,
    pub(super) no_crons: String,
    pub(super) cron_deleted: String,
    pub(super) cron_orchestrator_only: String,
    pub(super) channel_not_found: String,
    pub(super) invalid_at: String,
    pub(super) empty_placeholder: String,
    pub(super) cron_created_pending: String,
    pub(super) cron_created: String,
}

#[derive(Deserialize)]
pub(super) struct ContentReplies {
    pub(super) library_empty: String,
    pub(super) failed: String,
    pub(super) library_added: String,
    pub(super) content_and_file_conflict: String,
    pub(super) orchestrator_no_file: String,
    pub(super) no_cwd_for_file: String,
    pub(super) cannot_read_file: String,
    pub(super) outside_cwd: String,
}

#[derive(Deserialize)]
pub(super) struct ChatReplies {
    pub(super) deleted_line: String,
    pub(super) attachment_line: String,
    pub(super) note_line: String,
    pub(super) edited_tag: String,
    pub(super) no_unread_in: String,
    pub(super) no_messages_in: String,
    pub(super) older_hint: String,
    pub(super) read_header: String,
    pub(super) cannot_read: String,
    pub(super) orchestrator_no_send: String,
    pub(super) no_unread: String,
    pub(super) unread_row: String,
    pub(super) mentions_you: String,
    pub(super) latest_suffix: String,
    pub(super) unread_next_step: String,
    pub(super) default_repo_suffix: String,
    pub(super) channel_opened: String,
    pub(super) channel_not_found: String,
    pub(super) channel_updated: String,
    pub(super) held_latest: String,
    pub(super) held_header: String,
    pub(super) held_footer: String,
    pub(super) confirm_top_level: String,
    pub(super) absent_suffix: String,
    pub(super) list_sep: String,
    pub(super) sent: String,
}

#[derive(Deserialize)]
pub(super) struct IssueReplies {
    pub(super) auth_done_denied: String,
    pub(super) auth_background_denied: String,
    pub(super) auth_helper_denied: String,
    pub(super) list_empty_wants_user: String,
    pub(super) list_empty: String,
    pub(super) list_more: String,
    pub(super) attachments_header: String,
    pub(super) attachment_item: String,
    pub(super) cwd_line: String,
    pub(super) last_report: String,
    pub(super) none_yet: String,
    pub(super) diff_failed: String,
    pub(super) review_only_reviewer: String,
    pub(super) review_passed: String,
    pub(super) review_rejected: String,
    pub(super) comment_sent: String,
    pub(super) comment_failed: String,
    pub(super) stop_helper_denied: String,
    pub(super) stop_paused: String,
    pub(super) stopped: String,
    pub(super) no_sessions: String,
    pub(super) no_agent_or_runtime: String,
    pub(super) updated: String,
    pub(super) update_failed: String,
    pub(super) status_updated: String,
    pub(super) status_failed: String,
    pub(super) create_helper_denied: String,
    pub(super) create_start_and_draft_conflict: String,
    pub(super) create_auto_pr_denied: String,
    pub(super) create_channel_not_found: String,
    pub(super) create_no_default_repo: String,
    pub(super) create_failed: String,
    pub(super) create_save_failed: String,
    pub(super) deliver_answer_tag: String,
    pub(super) created_prefix: String,
    pub(super) created_drafting: String,
    pub(super) created_draft_failed: String,
    pub(super) created_backlog: String,
    pub(super) created_start_failed: String,
    pub(super) created_queued: String,
    pub(super) assigned_to_repo: String,
    pub(super) assigned_start: String,
    pub(super) created_dispatched: String,
    pub(super) helper_only: String,
    pub(super) not_issue_helper: String,
    pub(super) split_read_only: String,
    pub(super) split_inferred_mandate: String,
    pub(super) split_paused: String,
    pub(super) split_done: String,
    pub(super) report_not_issue_helper: String,
    pub(super) report_drafting_denied: String,
    pub(super) report_readonly_checks_denied: String,
    pub(super) failed: String,
    pub(super) report_readonly_pr_denied: String,
    pub(super) report_recorded: String,
    pub(super) pr_submitted: String,
    pub(super) digest_progress: String,
    pub(super) digest_health_header: String,
    pub(super) digest_health_empty: String,
    pub(super) digest_health_row: String,
    pub(super) digest_triage_header: String,
    pub(super) digest_triage_empty: String,
    pub(super) digest_triage_row: String,
    pub(super) triage_orchestrator_only: String,
    pub(super) triage_created: String,
}

#[derive(Deserialize)]
pub(super) struct ToolReplies {
    pub(super) registry: RegistryReplies,
    pub(super) toolset: ToolsetReplies,
    pub(super) memory: MemoryReplies,
    pub(super) dispatch: DispatchReplies,
    pub(super) plan: PlanReplies,
    pub(super) content: ContentReplies,
    pub(super) chat: ChatReplies,
    pub(super) issue: IssueReplies,
}

static TOOL_REPLIES: LazyLock<ToolReplies> =
    LazyLock::new(|| serde_json::from_str(include_str!("../../../assets/tools/replies.json")).expect("valid tools/replies.json"));

pub(super) fn replies() -> &'static ToolReplies {
    &TOOL_REPLIES
}
