//! The runs of each issue (`Run` in VibeValley's `session/shapes.ts`): one
//! per round a session works, with what set it off and how it ended. The
//! timeline and `issue.run.list` read them.

use vibevalley_protocol::{Outcome, Run, RunTrigger, RunTriggerKind, Spent};

use super::engine::SessionEngine;
use crate::runtime::{Result, RuntimeError, Step};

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
        self.0
            .host
            .tx_append_run_heard(&self.0.durable, id, message_ids.to_vec())
            .await
            .map_err(RuntimeError::Store)?;
        Ok(())
    }

    /// A round of `session` starts now.
    #[doc(hidden)]
    pub async fn begin_run_async(&self, session: &str, trigger: RunTrigger) -> Result<String> {
        self.begin_run_with_heard_async(session, trigger, Vec::new()).await
    }

    /// A round of `session` starts now with initial `heard` message ids recorded.
    pub(super) async fn begin_run_with_heard_async(&self, session: &str, trigger: RunTrigger, heard: Vec<String>) -> Result<String> {
        // A round still open (the agent never said it ended) ends here.
        self.end_run_async(session, Outcome::Interrupted, "", None).await?;
        let next_num = {
            let _write = self.0.write_lock.lock().await;
            self.0.host.next_seq("run", 0).await.map_err(RuntimeError::Store)?
        };
        let id = format!("r{next_num}");
        let run = Run {
            needs_reconciliation: false,
            subagents: None,
            id: id.clone(),
            session: session.into(),
            triggered_by: trigger,
            heard,
            started_at: self.0.host.now(),
            ended_at: None,
            outcome: None,
            summary: String::new(),
            spent: None,
            fix: None,
        };
        let _extra_guard = self.0.extra_lock.lock().await;
        let mut extra = self.extra(session);
        extra.run = Some(id.clone());
        let saved_extra = self
            .0
            .host
            .tx_begin_run(&self.0.durable, session.to_string(), run, extra)
            .await
            .map_err(RuntimeError::Store)?;
        self.0.slots.lock().entry(session.into()).or_default().extra = saved_extra;
        drop(_extra_guard);
        if let Some(pgid) = self.0.live.get(session).and_then(|agent| agent.process_group_id()) {
            let _ = self.0.host.session_run_set_pgid(&id, Some(pgid)).await;
        }
        self.record_async(session, Step::RunStarted { run: id.clone() }).await;
        Ok(id)
    }

    /// The open round of `session`, if any, ends with `outcome`.
    pub async fn end_run_async(&self, session: &str, outcome: Outcome, summary: &str, spent: Option<Spent>) -> Result<()> {
        let _extra_guard = self.0.extra_lock.lock().await;
        let Some((id, extra)) = ({
            let slots = self.0.slots.lock();
            let mut extra = slots.get(session).map(|s| s.extra.clone()).unwrap_or_default();
            extra.run.take().map(|id| (id, extra))
        }) else {
            return Ok(());
        };
        let saved_extra = self
            .0
            .host
            .tx_end_run(
                &self.0.durable,
                session.to_string(),
                id.clone(),
                self.0.host.now(),
                outcome,
                summary.to_string(),
                spent,
                extra,
            )
            .await
            .map_err(RuntimeError::Store)?;
        self.0.slots.lock().entry(session.into()).or_default().extra = saved_extra;
        drop(_extra_guard);
        self.record_async(session, Step::RunEnded { run: id, outcome }).await;
        Ok(())
    }
}
