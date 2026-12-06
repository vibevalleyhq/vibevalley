//! The runs of each issue (`Run` in VibeValley's `session/shapes.ts`): one
//! per round a session works, with what set it off and how it ended. The
//! timeline and `issue.run.list` read them.

use vibevalley_protocol::{Millis, Outcome, Phase, PhaseClosed, PhaseDone, PhaseFailed, PhaseResting, Run, RunTrigger, RunTriggerKind, SessionClose, Spent};

use super::engine::SessionEngine;
use crate::runtime::{Result, RuntimeError, Step};

/// Canonical session phase transition guard shared across Runtime Drivers -> SessionEngine -> Orchestration.
/// Closed is terminal (only reopenable via explicit `Working` restart); all other states may transition
/// to `Working`, `Resting`, `Done`, `Failed`, or `Closed`.
pub fn can_transition_phase(from: &Phase, to: &Phase) -> bool {
    match (from, to) {
        (Phase::Closed(_), Phase::Closed(_)) => true,
        (Phase::Closed(_), Phase::Working(_)) => true,
        (Phase::Closed(_), _) => false,
        _ => true,
    }
}

/// Canonical mapping from a settled run [`Outcome`] to the session's resting/terminal [`Phase`].
pub fn settled_phase_for_outcome(outcome: Outcome) -> Phase {
    match outcome {
        Outcome::Completed => Phase::Done(PhaseDone {}),
        Outcome::Interrupted => Phase::Resting(PhaseResting {}),
        Outcome::Failed => Phase::Failed(PhaseFailed {}),
    }
}

/// Terminal closed phase constructor.
pub fn closed_phase(at: Millis, closed: SessionClose) -> Phase {
    Phase::Closed(PhaseClosed { at, closed })
}

/// Canonical resting phase constructor.
pub fn resting_phase() -> Phase {
    Phase::Resting(PhaseResting {})
}

/// Canonical failed phase constructor.
pub fn failed_phase() -> Phase {
    Phase::Failed(PhaseFailed {})
}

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

    pub async fn append_run_heard(&self, session: &str, message_ids: &[String]) -> Result<()> {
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
    pub async fn begin_run(&self, session: &str, trigger: RunTrigger) -> Result<String> {
        self.begin_run_with_heard(session, trigger, Vec::new()).await
    }

    /// A round of `session` starts now with initial `heard` message ids recorded.
    pub(super) async fn begin_run_with_heard(&self, session: &str, trigger: RunTrigger, heard: Vec<String>) -> Result<String> {
        // A round still open (the agent never said it ended) ends here.
        self.end_run(session, Outcome::Interrupted, "", None).await?;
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
        self.record(session, Step::RunStarted { run: id.clone() }).await;
        Ok(id)
    }

    /// The open round of `session`, if any, ends with `outcome`.
    pub async fn end_run(&self, session: &str, outcome: Outcome, summary: &str, spent: Option<Spent>) -> Result<()> {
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
        self.record(session, Step::RunEnded { run: id, outcome }).await;
        Ok(())
    }
}

#[cfg(test)]
mod fsm_tests {
    use super::*;
    use vibevalley_protocol::SessionAction;

    #[test]
    fn regression_session_phase_fsm_invariants() {
        let working = Phase::working(100, SessionAction::Thinking, "");
        let done = settled_phase_for_outcome(Outcome::Completed);
        let resting = settled_phase_for_outcome(Outcome::Interrupted);
        let failed = settled_phase_for_outcome(Outcome::Failed);
        let closed = closed_phase(300, SessionClose::Completed);

        assert!(matches!(done, Phase::Done(_)));
        assert!(matches!(resting, Phase::Resting(_)));
        assert!(matches!(failed, Phase::Failed(_)));
        assert!(matches!(closed, Phase::Closed(ref c) if c.at == 300 && c.closed == SessionClose::Completed));

        // Non-closed states can transition freely across the lifecycle.
        assert!(can_transition_phase(&working, &done));
        assert!(can_transition_phase(&working, &failed));
        assert!(can_transition_phase(&done, &closed));

        // Closed is terminal except for explicit Working reopen or idempotent Closed.
        assert!(!can_transition_phase(&closed, &done));
        assert!(!can_transition_phase(&closed, &resting));
        assert!(!can_transition_phase(&closed, &failed));
        assert!(can_transition_phase(&closed, &working));
        assert!(can_transition_phase(&closed, &closed));
        assert_eq!(resting_phase(), resting);
        assert_eq!(failed_phase(), failed);
    }
}
