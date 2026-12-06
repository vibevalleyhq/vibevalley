//! Exhaustive mapping from farm tool operations to [`Toolset`] and
//! caller-role permission checks (secondary `can` narrowing).

use vibevalley_protocol::{Agent, Caller, ExecutionPolicy, Session, SessionController, SessionPermissionMode, Toolset, endpoint};

use super::registry::Who;
use super::replies::{render, replies};
use crate::agent::runtime::RunMode;

/// Returns whether `session` is a user-controlled workspace session running in ReadOnly (Plan) mode.
pub fn is_readonly_workspace_session(session: &Session) -> bool {
    session.controller == SessionController::User
        && matches!(
            session.policy,
            ExecutionPolicy::DirectCwd {
                permission_mode: SessionPermissionMode::ReadOnly,
                ..
            }
        )
}

/// Returns whether `session` is a direct user-controlled workspace session in `RunMode::Execution`
/// (excluding ReadOnly/Plan mode), eligible for user-authorized issue management tools over `/mcp`.
pub fn is_user_execution_session(session: &Session, mode: RunMode) -> bool {
    session.controller == SessionController::User && mode == RunMode::Execution && !is_readonly_workspace_session(session)
}

/// Ops elevated for direct user workspace sessions (`Role::UserSession`) but denied to background helpers.
pub fn is_user_session_issue_op(op: &str) -> bool {
    matches!(op, "issue.create" | "issue.update" | "issue.status.update" | "issue.comment.create")
}

/// Which caller role invokes a tool.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Role {
    Orchestrator,
    UserSession,
    Helper,
    ReadOnly,
}

impl Role {
    pub fn from_who(who: &Who) -> Self {
        match who {
            Who::Orchestrator(_) => Self::Orchestrator,
            Who::Helper { session, mode } if is_user_execution_session(session, *mode) => Self::UserSession,
            Who::Helper { .. } => Self::Helper,
            Who::LocalReadOnly => Self::ReadOnly,
        }
    }

    pub fn for_session(session: Option<&Session>, mode: Option<RunMode>) -> Self {
        match session {
            Some(s) if is_user_execution_session(s, mode.unwrap_or(RunMode::Execution)) => Self::UserSession,
            _ => Self::Helper,
        }
    }

    fn matches_caller(self, caller: Caller) -> bool {
        matches!(
            (self, caller),
            (Self::Orchestrator, Caller::Orchestrator) | (Self::Helper | Self::UserSession, Caller::Session)
        )
    }
}

/// Static toolset membership, role eligibility, and read-only classification for a tool `op`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct ToolAccess {
    pub toolset: Toolset,
    pub orchestrator: bool,
    pub helper: bool,
    pub read_only: bool,
}

impl ToolAccess {
    const fn rw(toolset: Toolset, orchestrator: bool, helper: bool) -> Self {
        Self {
            toolset,
            orchestrator,
            helper,
            read_only: false,
        }
    }

    const fn ro(toolset: Toolset, orchestrator: bool, helper: bool) -> Self {
        Self {
            toolset,
            orchestrator,
            helper,
            read_only: true,
        }
    }

    fn allows_role(self, op: &str, role: Role) -> bool {
        match role {
            Role::Orchestrator => self.orchestrator,
            Role::UserSession => self.helper || is_user_session_issue_op(op),
            Role::Helper => self.helper,
            Role::ReadOnly => false,
        }
    }
}

/// Maps every farm tool `op` exhaustively to its [`Toolset`], allowed agent roles, and read-only status.
pub fn access_of(op: &str) -> Option<ToolAccess> {
    use Toolset::{Channel, Cron, Issue, Library, Media, Memory, Note, Repo, Resource, Session};

    Some(match op {
        "issue.list" | "issue.get" => ToolAccess::ro(Issue, true, true),
        "issue.create" | "issue.update" | "issue.status.update" | "issue.comment.create" | "issue.triage.suggest" => ToolAccess::rw(Issue, true, false),
        "issue.digest.get" => ToolAccess::ro(Issue, true, false),
        "issue.diff.get" | "issue.review" => ToolAccess::rw(Issue, true, true),
        "issue.split" | "issue.report" | "issue.pr.submit" => ToolAccess::rw(Issue, false, true),
        "session.list" => ToolAccess::ro(Session, true, true),
        "session.stop" => ToolAccess::rw(Session, true, false),
        "channel.message.list" => ToolAccess::ro(Channel, true, true),
        "channel.unread.list" => ToolAccess::ro(Channel, false, true),
        "channel.message.send" => ToolAccess::rw(Channel, false, true),
        "channel.list" => ToolAccess::ro(Channel, true, false),
        "channel.create" | "channel.update" => ToolAccess::rw(Channel, true, false),
        "repo.list" => ToolAccess::ro(Repo, true, false),
        "cron.list" => ToolAccess::ro(Cron, true, false),
        "cron.create" | "cron.delete" => ToolAccess::rw(Cron, true, false),
        "resource.read" | "workspace.search" | "workspace.fetch" => ToolAccess::ro(Resource, true, true),
        "memory.search" => ToolAccess::ro(Memory, true, true),
        "memory.create" => ToolAccess::rw(Memory, true, true),
        "media.job.get" | "media.job.list" => ToolAccess::ro(Media, true, true),
        "media.image.create" | "media.job.cancel" | "media.job.download" => ToolAccess::rw(Media, true, true),
        "media.speech.create" | "media.dialogue.create" | "media.voiceDesign.create" | "media.understanding.start" => ToolAccess::rw(Media, true, false),
        "library.item.list" => ToolAccess::ro(Library, true, true),
        "library.item.add" => ToolAccess::rw(Library, true, true),
        "note.list"
        | "note.get"
        | "note.content.get"
        | "note.link.list"
        | "entity.link.list"
        | "note.doc.view"
        | "note.base.view"
        | "note.file.list"
        | "note.file.get"
        | "note.suggestion.list"
        | "note.type.list"
        | "note.type.read" => ToolAccess::ro(Note, true, true),
        "note.create"
        | "note.version.create"
        | "note.tree.move"
        | "entity.link.upsert"
        | "entity.link.delete"
        | "note.doc.appendBlock"
        | "note.canvas.allocateFrame"
        | "note.canvas.drawFlowchart"
        | "note.canvas.addSticky"
        | "note.canvas.pinImage"
        | "note.canvas.applyTemplate"
        | "note.canvas.meetingWrapUp"
        | "note.canvas.patch"
        | "note.base.create"
        | "note.base.mutateColumn"
        | "note.base.mutateView"
        | "note.base.mutateRow"
        | "note.base.upsertRow"
        | "note.base.runAgentColumn"
        | "note.file.write"
        | "note.file.delete"
        | "note.suggestion.create"
        | "note.cover.set"
        | "note.asset.import" => ToolAccess::rw(Note, true, true),
        _ => return None,
    })
}

/// Returns whether `op` is a strictly read-only inspection operation.
pub fn is_readonly_op(op: &str) -> bool {
    access_of(op).is_some_and(|a| a.read_only)
}

/// Returns the [`Toolset`] owning `op`, if mapped.
pub fn toolset_of(op: &str) -> Option<Toolset> {
    access_of(op).map(|a| a.toolset)
}

/// Secondary protocol `can` narrowing: ensures a caller role can only invoke
/// tools allowed both by the tool access table and the protocol `Endpoint.can` contract.
pub fn can_role(op: &str, role: Role) -> bool {
    if role == Role::ReadOnly {
        return matches!(op, "issue.list" | "issue.get");
    }
    let Some(access) = access_of(op) else {
        return false;
    };
    if !access.allows_role(op, role) {
        return false;
    }
    let Some(ep) = endpoint(op) else {
        // Agent-only tools (`resource.read`, `issue.report`, `issue.pr.submit`) have no HTTP endpoint.
        return true;
    };
    if ep.can.iter().any(|caller| role.matches_caller(*caller)) {
        return true;
    }
    // Helpers retain read-only inspection and review access over `/mcp` when enabled by mode;
    // direct user workspace sessions additionally gain user-authorized issue management ops.
    matches!(role, Role::Helper | Role::UserSession) && matches!(op, "issue.list" | "issue.get" | "issue.diff.get" | "issue.review")
        || (role == Role::UserSession && is_user_session_issue_op(op))
}

/// Checks whether `agent` (if backed by a profile) is permitted to list or run
/// `op`/`tool_name` in `role`, enforcing `can_role`, `Agent.toolsets`, and `disallowed_tools`.
pub fn allows(agent: Option<&Agent>, op: &str, tool_name: &str, role: Role) -> bool {
    if !can_role(op, role) {
        return false;
    }
    let Some(ts) = toolset_of(op) else {
        return false;
    };
    let Some(profile) = agent else {
        return true;
    };
    if !profile.toolsets.contains(&ts) {
        return false;
    }
    !profile.disallowed_tools.iter().any(|blocked| blocked == tool_name || blocked == op)
}

/// Formats a refusal message in the model's language when a tool call is blocked.
pub fn denied_message(agent: Option<&Agent>, op: &str, tool_name: &str, role: Role) -> String {
    let r = &replies().toolset;
    if !can_role(op, role) {
        return render(&r.denied_role, &[("tool_name", tool_name)]);
    }
    if let (Some(profile), Some(ts)) = (agent, toolset_of(op))
        && !profile.toolsets.contains(&ts)
    {
        return render(&r.denied_toolset, &[("toolset", ts.as_str()), ("tool_name", tool_name)]);
    }
    render(&r.denied_disabled, &[("tool_name", tool_name)])
}
