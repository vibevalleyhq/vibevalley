//! Pure agent execution runtime (`runtime/`): session engine, event trajectories,
//! and durable delivery mailboxes.
//!
//! Has zero compile-time dependency on `crate::agent` or `crate::issue`:
//! `agent/` implements [`SessionDriver`] and injects it at boot.

mod host;
mod mcp;
mod service;
pub mod session;
mod types;

pub use host::{AtomicTxHook, FinishTurnCommit, RuntimeBoxFuture, RuntimeHost, SessionTx, SessionsSliceSubscription};
pub use service::{Runtime, reopen_sessions_async};
pub use session::{
    ANSWER_ONLY, ActiveRunSnapshot, AgentProfileInfo, DraftEnd, Drive, HelperPlace, Hire, Journal, MailboxEntry, MailboxSource, MailboxStatus, News,
    OUTBOX_SESSION_REPORTED, OutboxSessionReported, PermissionEvent, Persona, Report, ReportQuestion, ReportStatus, RoundEnd, Rounds, RunMode, RuntimeDriver,
    SessionDriver, SessionEngine, SessionLifecycleEvent, Trajectory, WorkspaceSnapshot, combine_report_and_failure, trigger_of,
};
pub(crate) use types::io;
pub use types::{Opened, Result, RuntimeConfig, RuntimeError, Step, WorkspaceRepoResolver};
