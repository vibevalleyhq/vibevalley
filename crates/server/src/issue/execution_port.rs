//! Narrow execution port (`IssueExecutionPort`) separating pure issue work-item
//! operations (`Board`) from concrete session execution (`Runtime` / `SessionEngine`).
//!
//! A pure work-item [`super::Board`] runs against [`NoopIssueExecutionPort`] without
//! opening a `Runtime` or invoking `SessionEngine`, while full-server execution plugs
//! in a runtime-backed adapter and registers L4 orchestration hooks (`IssueAfterRoundHook`).

use std::path::PathBuf;
use std::sync::Arc;

use vibevalley_agent::durable::BoxFuture;
use vibevalley_note::acceptance::AcceptanceRow;
use vibevalley_protocol::{Issue, RunTriggerKind, Session, SessionClose};

use super::board::Board;
use super::store::{BoardError, Result};

/// Narrow agent metadata needed by issue CRUD, ownership normalization, and previews.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct IssueAgentInfo {
    pub name: String,
    pub is_external: bool,
    pub is_orchestrator: bool,
}

/// Outcome of routing a keyed thread message to an issue's existing worker session.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum IssueMessageDelivery {
    /// Already settled or steered directly into an active working turn.
    Handled,
    /// Queued in the worker mailbox; caller may start a follow-up round if open.
    PendingDispatch,
}

/// Claimed mailbox comments drained for the next dispatch round.
#[derive(Debug, Clone, Default)]
pub struct ClaimedIssueWords {
    pub parts: Vec<String>,
    pub claimed_ids: Vec<i64>,
    pub heard_ids: Vec<String>,
}

/// Input payload for starting or continuing an issue's worker session run.
pub struct DispatchIssueRun {
    pub issue: Issue,
    pub session: Option<Session>,
    pub words: Option<String>,
    pub prompt_description: String,
    pub acceptance: Vec<AcceptanceRow>,
    pub heard_ids: Vec<String>,
    pub kind: RunTriggerKind,
    pub local_cwd: Option<PathBuf>,
    pub pre_hire_words: Vec<String>,
}

/// Result returned when an execution port starts or continues an issue run.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DispatchedRun {
    pub session_id: String,
    pub run_id: Option<String>,
}

/// Input payload for starting a read-only backlog refinement (drafting) session.
pub struct StartRefineRun {
    pub issue: Issue,
    pub prompt: String,
    pub words: Option<String>,
    pub local_cwd: Option<PathBuf>,
}

/// Result of launching a refinement session.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct StartedRefinement {
    pub session_id: String,
    pub assigned_agent: Option<String>,
}

/// L4 orchestration hook invoked after a session round settles on [`Board`].
pub trait IssueAfterRoundHook: Send + Sync {
    fn after_round<'a>(&'a self, board: Arc<Board>) -> BoxFuture<'a, ()>;
}

/// Narrow port decoupling [`Board`] work-item operations from concrete session execution.
pub trait IssueExecutionPort: Send + Sync {
    /// Whether direct `Board::move_to_async` / `tell_async` calls should immediately
    /// dispatch a session run. Pure work-item boards return `false` so L4 orchestration
    /// (`IssueDispatch`) owns starting runs in response to [`vibevalley_core::IssueEvent`]s.
    fn supports_direct_dispatch(&self) -> bool {
        true
    }

    fn check_agent(&self, agent: &str) -> Result<()>;

    fn resolve_agent_key(&self, raw: &str) -> String;

    fn profile_info(&self, id: &str) -> Option<IssueAgentInfo>;

    fn dismiss_session<'a>(&'a self, session_id: &'a str, close: Option<SessionClose>) -> BoxFuture<'a, Result<()>>;

    fn abort_turn<'a>(&'a self, session_id: &'a str) -> BoxFuture<'a, Result<()>>;

    fn abort_if_working<'a>(&'a self, session_id: &'a str) -> BoxFuture<'a, Result<()>>;

    fn steer_session<'a>(&'a self, session: &'a Session, words: &'a str) -> BoxFuture<'a, Option<Result<()>>>;

    fn enqueue_session_words<'a>(&'a self, session_id: &'a str, key: &'a str, words: &'a str) -> BoxFuture<'a, Result<()>>;

    fn claim_issue_comments<'a>(&'a self, session_id: &'a str) -> BoxFuture<'a, Result<ClaimedIssueWords>>;

    fn settle_mailboxes<'a>(&'a self, claimed_ids: &'a [i64], run_id: Option<&'a str>, ok: bool) -> BoxFuture<'a, ()>;

    fn deliver_issue_message<'a>(
        &'a self,
        worker_id: &'a str,
        issue_id: &'a str,
        key: &'a str,
        words: &'a str,
        board_session: Option<&'a Session>,
    ) -> BoxFuture<'a, Result<IssueMessageDelivery>>;

    fn has_pending_issue_comments<'a>(&'a self, worker_id: &'a str) -> BoxFuture<'a, bool>;

    fn dispatch_issue_run<'a>(&'a self, req: DispatchIssueRun) -> BoxFuture<'a, Result<DispatchedRun>>;

    fn start_refinement<'a>(&'a self, req: StartRefineRun) -> BoxFuture<'a, Result<StartedRefinement>>;

    fn close<'a>(&'a self) -> BoxFuture<'a, ()>;
}

/// Work-item-only [`IssueExecutionPort`] that never invokes `Runtime` or `SessionEngine`.
#[derive(Debug, Default)]
pub struct NoopIssueExecutionPort;

impl IssueExecutionPort for NoopIssueExecutionPort {
    fn supports_direct_dispatch(&self) -> bool {
        false
    }

    fn check_agent(&self, _agent: &str) -> Result<()> {
        Ok(())
    }

    fn resolve_agent_key(&self, raw: &str) -> String {
        raw.trim().to_string()
    }

    fn profile_info(&self, _id: &str) -> Option<IssueAgentInfo> {
        None
    }

    fn dismiss_session<'a>(&'a self, _session_id: &'a str, _close: Option<SessionClose>) -> BoxFuture<'a, Result<()>> {
        Box::pin(async { Ok(()) })
    }

    fn abort_turn<'a>(&'a self, _session_id: &'a str) -> BoxFuture<'a, Result<()>> {
        Box::pin(async { Ok(()) })
    }

    fn abort_if_working<'a>(&'a self, _session_id: &'a str) -> BoxFuture<'a, Result<()>> {
        Box::pin(async { Ok(()) })
    }

    fn steer_session<'a>(&'a self, _session: &'a Session, _words: &'a str) -> BoxFuture<'a, Option<Result<()>>> {
        Box::pin(async { None })
    }

    fn enqueue_session_words<'a>(&'a self, _session_id: &'a str, _key: &'a str, _words: &'a str) -> BoxFuture<'a, Result<()>> {
        Box::pin(async { Ok(()) })
    }

    fn claim_issue_comments<'a>(&'a self, _session_id: &'a str) -> BoxFuture<'a, Result<ClaimedIssueWords>> {
        Box::pin(async { Ok(ClaimedIssueWords::default()) })
    }

    fn settle_mailboxes<'a>(&'a self, _claimed_ids: &'a [i64], _run_id: Option<&'a str>, _ok: bool) -> BoxFuture<'a, ()> {
        Box::pin(async {})
    }

    fn deliver_issue_message<'a>(
        &'a self,
        _worker_id: &'a str,
        _issue_id: &'a str,
        _key: &'a str,
        _words: &'a str,
        _board_session: Option<&'a Session>,
    ) -> BoxFuture<'a, Result<IssueMessageDelivery>> {
        Box::pin(async { Ok(IssueMessageDelivery::Handled) })
    }

    fn has_pending_issue_comments<'a>(&'a self, _worker_id: &'a str) -> BoxFuture<'a, bool> {
        Box::pin(async { false })
    }

    fn dispatch_issue_run<'a>(&'a self, _req: DispatchIssueRun) -> BoxFuture<'a, Result<DispatchedRun>> {
        Box::pin(async { Err(BoardError::Other("no execution runtime attached to issue board".into())) })
    }

    fn start_refinement<'a>(&'a self, _req: StartRefineRun) -> BoxFuture<'a, Result<StartedRefinement>> {
        Box::pin(async { Err(BoardError::Other("no execution runtime attached to issue board".into())) })
    }

    fn close<'a>(&'a self) -> BoxFuture<'a, ()> {
        Box::pin(async {})
    }
}
