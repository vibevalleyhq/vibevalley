//! Consolidated durable outbox side-effect dispatchers (`OUTBOX_SESSION_REPORTED`,
//! `OUTBOX_ISSUE_SETTLED`).
//!
//! Single registration point for cross-domain subscribers without coupling to fat [`crate::context::Context`].

use std::sync::Weak;

use crate::agent::Agent;
use crate::agent::runtime::{OUTBOX_SESSION_REPORTED, OutboxSessionReported, Runtime};
use crate::game::Game;
use crate::issue::Board;
use crate::orchestration::{ConnectorWorkflow, IssueChat, SessionChat};
use crate::outbox::{OUTBOX_ISSUE_SETTLED, Outbox, OutboxIssueSettled};

/// Optional weak handles to every subscriber of [`OUTBOX_SESSION_REPORTED`].
#[derive(Default)]
pub(crate) struct SessionReportedTargets {
    pub issue_chat: Option<Weak<IssueChat>>,
    pub session_chat: Option<Weak<SessionChat>>,
    pub agent: Option<Weak<Agent>>,
    pub game: Option<Weak<Game>>,
    pub runtime: Option<Weak<Runtime>>,
    pub connector: Option<Weak<ConnectorWorkflow>>,
}

/// Registers the single durable [`OUTBOX_SESSION_REPORTED`] handler on `outbox`.
pub(crate) fn register_session_reported_outbox(outbox: &Outbox, targets: SessionReportedTargets) {
    outbox.register(OUTBOX_SESSION_REPORTED, move |delivery| {
        let ic = targets.issue_chat.clone();
        let sc = targets.session_chat.clone();
        let ag = targets.agent.clone();
        let g = targets.game.clone();
        let rt = targets.runtime.clone();
        let conn = targets.connector.clone();
        async move {
            let report: OutboxSessionReported = delivery.decode().map_err(|e| format!("invalid {OUTBOX_SESSION_REPORTED} payload: {e}"))?;
            if let Some(ic) = ic.as_ref().and_then(Weak::upgrade) {
                ic.handle_report(&report).await.map_err(|e| e.message)?;
            }
            if let Some(sc) = sc.as_ref().and_then(Weak::upgrade) {
                sc.handle_report(&report).await;
            }
            if let Some(rt) = rt.as_ref().and_then(Weak::upgrade)
                && let Some(reported) = rt.session(&report.id).await
            {
                if let Some(ag) = ag.as_ref().and_then(Weak::upgrade) {
                    ag.memory.keep_session_reported(&reported).await;
                    ag.profile
                        .fleet
                        .on_session_reported(&reported.runtime, report.spent.as_ref().and_then(|s| s.cny).map(|n| n.0));
                }
                if let Some(g) = g.as_ref().and_then(Weak::upgrade) {
                    g.record_session_report(&reported, report.outcome).await;
                }
            }
            if let Some(conn) = conn.as_ref().and_then(Weak::upgrade) {
                conn.on_session_reported(&report).await;
            }
            Ok::<(), String>(())
        }
    });
}

/// Registers the durable [`OUTBOX_ISSUE_SETTLED`] handler on `outbox` so queue wake-ups survive restarts.
pub(crate) fn register_issue_settled_outbox(outbox: &Outbox, board: Weak<Board>) {
    outbox.register(OUTBOX_ISSUE_SETTLED, move |delivery| {
        let board = board.clone();
        async move {
            let settled: OutboxIssueSettled = delivery.decode().map_err(|e| format!("invalid {OUTBOX_ISSUE_SETTLED} payload: {e}"))?;
            if let Some(board) = board.upgrade() {
                tracing::debug!(issue_id = %settled.issue_id, status = ?settled.status, "outbox.issue_settled refreshing queue");
                board.refresh_queue_unlocked().await;
            }
            Ok::<(), String>(())
        }
    });
}
