//! The runs of each issue (`Run` in VibeValley's `session/shapes.ts`): one
//! per round a session works, with what set it off and how it ended. The
//! timeline and `issue.run.list` read them.

use vibevalley_protocol::{Outcome, Run, RunTrigger, RunTriggerKind, Spent};

use super::engine::SessionEngine;
use crate::context::now;
use crate::runtime::{Result, Step};
use crate::service::DbError;

pub fn trigger_of(kind: RunTriggerKind, message: Option<String>) -> RunTrigger {
    let message = message.map(|m| m.trim().to_string()).filter(|m| !m.is_empty());
    RunTrigger {
        kind,
        message,
        channel: None,
        cron: None,
        missed: None,
    }
}

impl SessionEngine {
    pub fn active_run_id(&self, session: &str) -> Option<String> {
        self.extra(session).run
    }

    pub async fn append_run_heard_async(&self, session: &str, message_ids: &[String]) -> Result<()> {
        if message_ids.is_empty() {
            return Ok(());
        }
        let _extra_guard = self.0.extra_lock.lock().await;
        let Some(id) = self.extra(session).run else {
            return Ok(());
        };
        let session_svc = self.0.ctx.service.session.clone();
        self.0
            .durable
            .write_with_async((session_svc, id, message_ids.to_vec()), |tx, ctx| {
                let (session_svc, id, message_ids) = (ctx.0.clone(), ctx.1.clone(), ctx.2.clone());
                Box::pin(async move {
                    if let Some(mut run) = session_svc.run_in_tx(tx.transaction(), &id).await.map_err(DbError::into_durable_error)? {
                        let mut changed = false;
                        for mid in message_ids {
                            if !mid.is_empty() && !run.heard.contains(&mid) {
                                run.heard.push(mid);
                                changed = true;
                            }
                        }
                        if changed {
                            session_svc.put_run_in_tx(tx.transaction(), &run).await.map_err(DbError::into_durable_error)?;
                        }
                    }
                    Ok(())
                })
            })
            .await?;
        Ok(())
    }

    /// A round of `session` starts now.
    pub(super) async fn begin_run_async(&self, session: &str, trigger: RunTrigger) -> Result<String> {
        self.begin_run_with_heard_async(session, trigger, Vec::new()).await
    }

    /// A round of `session` starts now with initial `heard` message ids recorded.
    pub(super) async fn begin_run_with_heard_async(&self, session: &str, trigger: RunTrigger, heard: Vec<String>) -> Result<String> {
        // A round still open (the agent never said it ended) ends here.
        self.end_run_async(session, Outcome::Interrupted, "", None).await?;
        let next_num = {
            let _write = self.0.write_lock.lock().await;
            self.0.ctx.service.next_seq("run", 0).await?
        };
        let id = format!("r{next_num}");
        let run = Run {
            needs_reconciliation: false,
            subagents: None,
            id: id.clone(),
            session: session.into(),
            triggered_by: trigger,
            heard,
            started_at: now(),
            ended_at: None,
            outcome: None,
            summary: String::new(),
            spent: None,
            fix: None,
        };
        let _extra_guard = self.0.extra_lock.lock().await;
        let mut extra = self.extra(session);
        extra.run = Some(id.clone());
        let session_svc = self.0.ctx.service.session.clone();
        let saved_extra = self
            .0
            .durable
            .write_with_async((session_svc, session.to_string(), run, extra), |tx, ctx| {
                let (session_svc, session, run, extra) = (ctx.0.clone(), ctx.1.clone(), ctx.2.clone(), ctx.3.clone());
                Box::pin(async move {
                    session_svc.put_run_in_tx(tx.transaction(), &run).await.map_err(DbError::into_durable_error)?;
                    session_svc
                        .put_extra_in_tx(tx.transaction(), &session, &extra)
                        .await
                        .map_err(DbError::into_durable_error)?;
                    Ok(extra)
                })
            })
            .await?;
        self.0.extras.lock().insert(session.into(), saved_extra);
        drop(_extra_guard);
        self.record_async(session, Step::RunStarted { run: id.clone() }).await;
        Ok(id)
    }

    /// The open round of `session`, if any, ends with `outcome`.
    pub async fn end_run_async(&self, session: &str, outcome: Outcome, summary: &str, spent: Option<Spent>) -> Result<()> {
        let _extra_guard = self.0.extra_lock.lock().await;
        let Some((id, extra)) = ({
            let extras = self.0.extras.lock();
            let mut extra = extras.get(session).cloned().unwrap_or_default();
            extra.run.take().map(|id| (id, extra))
        }) else {
            return Ok(());
        };
        let session_svc = self.0.ctx.service.session.clone();
        let saved_extra = self
            .0
            .durable
            .write_with_async(
                (session_svc, session.to_string(), id.clone(), outcome, summary.to_string(), spent, extra),
                |tx, ctx| {
                    let (session_svc, session, id, outcome, summary, spent, extra) =
                        (ctx.0.clone(), ctx.1.clone(), ctx.2.clone(), ctx.3, ctx.4.clone(), ctx.5.clone(), ctx.6.clone());
                    Box::pin(async move {
                        if let Some(mut run) = session_svc.run_in_tx(tx.transaction(), &id).await.map_err(DbError::into_durable_error)? {
                            run.ended_at = Some(now());
                            run.outcome = Some(outcome);
                            run.summary = summary;
                            run.spent = spent;
                            session_svc.put_run_in_tx(tx.transaction(), &run).await.map_err(DbError::into_durable_error)?;
                        }
                        session_svc
                            .put_extra_in_tx(tx.transaction(), &session, &extra)
                            .await
                            .map_err(DbError::into_durable_error)?;
                        Ok(extra)
                    })
                },
            )
            .await?;
        self.0.extras.lock().insert(session.into(), saved_extra);
        drop(_extra_guard);
        self.record_async(session, Step::RunEnded { run: id, outcome }).await;
        Ok(())
    }
}
