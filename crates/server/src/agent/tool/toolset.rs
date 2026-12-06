//! Exhaustive mapping from farm tool operations to [`Toolset`] and
//! caller-role permission checks (secondary `can` narrowing).

use vibevalley_protocol::{Agent, Caller, Toolset, endpoint};

use super::registry::Who;
use super::replies::{render, replies};

/// Which caller role invokes a tool.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Role {
    Orchestrator,
    Helper,
    LocalReadOnly,
}

impl Role {
    pub fn from_who(who: &Who) -> Self {
        match who {
            Who::Orchestrator(_) => Self::Orchestrator,
            Who::Helper { .. } => Self::Helper,
            Who::LocalReadOnly => Self::LocalReadOnly,
        }
    }

    fn matches_caller(self, caller: Caller) -> bool {
        matches!((self, caller), (Self::Orchestrator, Caller::Orchestrator) | (Self::Helper, Caller::Session))
    }
}

/// Static toolset membership and role eligibility for a tool `op`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct ToolAccess {
    pub toolset: Toolset,
    pub orchestrator: bool,
    pub helper: bool,
}

impl ToolAccess {
    const fn new(toolset: Toolset, orchestrator: bool, helper: bool) -> Self {
        Self { toolset, orchestrator, helper }
    }

    fn allows_role(self, role: Role) -> bool {
        match role {
            Role::Orchestrator => self.orchestrator,
            Role::Helper => self.helper,
            Role::LocalReadOnly => false,
        }
    }
}

/// Maps every farm tool `op` exhaustively to its [`Toolset`] and allowed agent roles.
pub fn access_of(op: &str) -> Option<ToolAccess> {
    use Toolset::{Channel, Cron, Issue, Library, Media, Memory, Note, Repo, Resource, Session};

    Some(match op {
        "issue.list" | "issue.get" => ToolAccess::new(Issue, true, true),
        "issue.create" | "issue.update" | "issue.status.update" | "issue.comment.create" | "issue.digest.get" | "issue.triage.suggest" => {
            ToolAccess::new(Issue, true, false)
        }
        "issue.diff.get" | "issue.review" => ToolAccess::new(Issue, true, true),
        "issue.split" | "issue.report" | "issue.pr.submit" => ToolAccess::new(Issue, false, true),
        "session.list" => ToolAccess::new(Session, true, true),
        "session.stop" => ToolAccess::new(Session, true, false),
        "channel.message.list" => ToolAccess::new(Channel, true, true),
        "channel.message.send" | "channel.unread.list" => ToolAccess::new(Channel, false, true),
        "channel.list" | "channel.create" | "channel.update" => ToolAccess::new(Channel, true, false),
        "repo.list" => ToolAccess::new(Repo, true, false),
        "cron.create" | "cron.list" | "cron.delete" => ToolAccess::new(Cron, true, false),
        "resource.read" => ToolAccess::new(Resource, true, true),
        "memory.search" | "memory.create" => ToolAccess::new(Memory, true, true),
        "media.image.create" | "media.job.get" | "media.job.list" | "media.job.cancel" | "media.job.download" => ToolAccess::new(Media, true, true),
        "media.speech.create" | "media.dialogue.create" | "media.voiceDesign.create" | "media.understanding.start" => ToolAccess::new(Media, true, false),
        "library.item.list" | "library.item.add" => ToolAccess::new(Library, true, true),
        "note.list"
        | "note.get"
        | "note.content.get"
        | "note.create"
        | "note.version.create"
        | "note.tree.move"
        | "note.link.list"
        | "entity.link.list"
        | "entity.link.upsert"
        | "entity.link.delete"
        | "note.doc.view"
        | "note.doc.appendBlock"
        | "note.canvas.allocateFrame"
        | "note.canvas.drawFlowchart"
        | "note.canvas.addSticky"
        | "note.canvas.pinImage"
        | "note.base.create"
        | "note.base.view"
        | "note.base.mutateColumn"
        | "note.base.mutateView"
        | "note.base.mutateRow"
        | "note.base.upsertRow"
        | "note.base.runAgentColumn"
        | "note.file.list"
        | "note.file.get"
        | "note.file.write"
        | "note.file.delete"
        | "note.suggestion.list"
        | "note.suggestion.create"
        | "note.type.list"
        | "note.type.read"
        | "note.cover.set"
        | "note.asset.import" => ToolAccess::new(Note, true, true),
        _ => return None,
    })
}

/// Returns the [`Toolset`] owning `op`, if mapped.
pub fn toolset_of(op: &str) -> Option<Toolset> {
    access_of(op).map(|a| a.toolset)
}

/// Secondary protocol `can` narrowing: ensures a caller role can only invoke
/// tools allowed both by the tool access table and the protocol `Endpoint.can` contract.
pub fn can_role(op: &str, role: Role) -> bool {
    if role == Role::LocalReadOnly {
        return matches!(op, "issue.list" | "issue.get");
    }
    let Some(access) = access_of(op) else {
        return false;
    };
    if !access.allows_role(role) {
        return false;
    }
    let Some(ep) = endpoint(op) else {
        // Agent-only tools (`resource.read`, `issue.report`, `issue.pr.submit`) have no HTTP endpoint.
        return true;
    };
    if ep.can.iter().any(|caller| role.matches_caller(*caller)) {
        return true;
    }
    // Helpers retain read-only inspection and review access over `/mcp` when enabled by mode.
    role == Role::Helper && matches!(op, "issue.list" | "issue.get" | "issue.diff.get" | "issue.review")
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
