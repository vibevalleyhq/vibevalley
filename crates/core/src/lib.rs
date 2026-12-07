//! VibeValley's projection and domain rules: core state folding (`reduce`),
//! per-domain slice projections (`board_slice`, `sessions_slice`, `collab_slice`,
//! `inbox_slice`, `ops_slice`, `farm_frame`), and schedules (`cron`).

pub mod brief;
pub mod channel;
pub mod channel_model;
pub mod chat_blocks;
pub mod chat_watch;
pub mod compare;
pub mod core;
pub mod cron;
pub mod deps;
pub mod detail_markdown;
pub mod error;
pub mod events;
pub mod farm_frame;
pub mod game;
pub mod github;
pub mod health;
pub mod i18n;
mod inbox;
pub mod issue_model;
pub mod links;
pub mod moves;
pub mod palette;
pub mod pr;
pub mod projection;
pub mod prompts;
pub mod qr;
pub mod refine;
pub mod repo;
pub mod retro;
pub mod rules;
pub mod scenario;
pub mod schedule;
pub mod sidebar;
pub mod status;
pub mod store_types;
pub mod telemetry;
pub mod text;
pub mod tool_preview;
pub mod trajectory;

pub use crate::core::{
    Applied, Core, SliceMask, Transition, board_slice, collab_slice, cron_from_rules, cron_request_to_rules, cron_to_rules, empty_space_state, farm_frame,
    inbox_slice, ops_slice, reduce, sessions_slice, slice_bundle,
};
pub use crate::deps::{DagNode, DagProblem, blocked_issues, dag_id_valid, dag_problems, dependency_problems};
pub use crate::error::{ApiResultExt, LookIn, internal, internal_ctx, missing, refused, refused_t};
pub use crate::events::{
    LiveSessionSnapshot, OUTBOX_ISSUE_ASSIGNED, OUTBOX_ISSUE_COMMENTED, OUTBOX_ISSUE_EPISODE, OUTBOX_SESSION_REMEMBER, OUTBOX_SESSION_REPORTED, OutboxEvent,
    OutboxIssueAssigned, OutboxIssueCommented, OutboxSessionReported,
};
pub use crate::health::{MorningDigestInput, RepoHealthInput, assess_repo_health, assess_repos_health, build_morning_digest, suggest_backlog_triage};
pub use crate::moves::{Move, Refusal, status_move, status_moves};
pub use crate::projection::{
    BOARD_KEEP_CLOSED_ISSUES, BoardInput, CollabInput, FarmInput, InboxInput, LiveSessionOverlay, LiveSnapshot, OpsInput, SessionInput,
    SharedProjectionContext, derive_issues, derive_single_issue, empty_slice_bundle, overlay_sessions, prepare_shared_context, project_board,
    project_board_shared, project_collab, project_farm, project_farm_shared, project_inbox, project_inbox_shared, project_ops, project_sessions,
    project_sessions_shared,
};
pub use crate::prompts::work_constraints;
pub use crate::retro::issue_retro;
pub use crate::rules::{CanonicalLink, LinkInvariantError, normalize_entity_pair, reject_hard_blocker_relation_name};
pub use crate::status::{issue_order, pick_issues};
pub use crate::telemetry::{apply_session_telemetry, fold_session_telemetry, merge_session_telemetry_usage, settled_session_telemetry};

#[cfg(test)]
mod round2_tests;
