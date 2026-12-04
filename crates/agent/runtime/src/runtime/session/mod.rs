//! `session.*` runtime engine: agent sessions, their work logs,
//! mailbox deliveries, direct workspace chat, and live watch streams.

pub(crate) mod delivery;
mod door;
pub mod driver;
mod engine;
mod gen_table;
pub mod journal;
pub mod mailbox;
mod manager;
mod news;
pub mod report;
pub mod run;
mod subagent;
mod talk;
mod types;
mod workspace;

pub use driver::{AgentProfileInfo, Drive, HelperPlace, Persona, RunMode, RuntimeDriver, SessionDriver};
pub use engine::{
    ActiveRunSnapshot, DraftEnd, Hire, OUTBOX_SESSION_REPORTED, OutboxSessionReported, PermissionEvent, ReportSettlement, RoundEnd, Rounds, SessionEngine,
    SessionLifecycleEvent, combine_report_and_failure,
};
pub use journal::{Journal, Trajectory};
pub use mailbox::{MailboxEntry, MailboxSource, MailboxStatus};
pub use news::News;
pub use report::{ANSWER_ONLY, Report, ReportQuestion, ReportStatus};
pub use run::trigger_of;
pub use workspace::{WorkspaceMeta, WorkspaceSnapshot, apply_workspace_input_updates};

vibevalley_kit::mirror_enum!(
    pub(super) fn stop_reason_to_outcome(vibevalley_oar::StopReason) -> vibevalley_protocol::Outcome {
        Completed,
    }
    extra {
        vibevalley_oar::StopReason::Aborted => vibevalley_protocol::Outcome::Interrupted,
        vibevalley_oar::StopReason::Error | vibevalley_oar::StopReason::MaxTurns => vibevalley_protocol::Outcome::Failed,
    }
);
