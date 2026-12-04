//! Consolidated `OUTBOX_SESSION_REPORTED` side-effect dispatcher.
//!
//! Single registration point for all subscribers of [`OUTBOX_SESSION_REPORTED`]
//! (`IssueChat`, `SessionChat`, `Agent` memory/fleet, `Game`, and `ConnectorWorkflow`),
//! replacing duplicate per-workflow registrations that previously overwrote one another.

use std::sync::Weak;

use crate::agent::Agent;
use crate::agent::runtime::{OUTBOX_SESSION_REPORTED, OutboxSessionReported, Runtime};
use crate::context::Context;
use crate::game::Game;
use crate::orchestration::{ConnectorWorkflow, IssueChat, SessionChat};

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

/// Registers the single durable [`OUTBOX_SESSION_REPORTED`] handler on `ctx.outbox`.
pub(crate) fn register_session_reported_outbox(ctx: &Context, targets: SessionReportedTargets) {
    ctx.outbox.register(OUTBOX_SESSION_REPORTED, move |delivery| {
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
