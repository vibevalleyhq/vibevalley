use vibevalley_protocol::{Millis, Outcome, Session, SessionController};
use vibevalley_runtime::agent::durable::{Result as DurableResult, Store, SubmissionStatus, Tx};

use super::engine::SessionEngine;
use crate::runtime::Result;
use crate::service::DbError;
use crate::service::session::{SessionExtra, SessionService};

impl SessionEngine {
    pub(super) async fn graded_output_async(&self, session: &Session, extra: &SessionExtra) -> Result<Option<String>> {
        if session.runtime != vibevalley_runtime::agent::runtime::ID {
            return Ok(None);
        }
        let (Some(run), Some(vendor)) = (&extra.run, &extra.agent_session) else {
            return Ok(None);
        };
        let conv = vibevalley_runtime::agent::harness::worker_conversation(vendor);
        let req = format!("work:{run}");
        Ok(self
            .0
            .durable
            .read_with_async((conv.as_str(), req.as_str()), |tx, &(conv, req)| {
                Box::pin(async move {
                    let sub = tx.submission_by_request_async(conv, req).await?;
                    Ok(sub
                        .filter(|s| s.status == SubmissionStatus::Done && s.result["rubricVerdict"]["satisfied"] == true)
                        .and_then(|s| s.result["output"].as_str().map(str::to_owned)))
                })
            })
            .await?)
    }

    pub fn durable_store(&self) -> &Store {
        &self.0.durable
    }
}

pub(crate) async fn interrupt_on_reopen(
    session_svc: &SessionService,
    tx: &mut Tx<'_>,
    session: &Session,
    extra: Option<&SessionExtra>,
    drafting: bool,
    at: Millis,
    summary: &str,
) -> DurableResult<Option<(String, bool)>> {
    let Some(mut extra) = extra.cloned() else { return Ok(None) };
    let Some(id) = extra.run.take() else { return Ok(None) };
    let mut needs_reconciliation = false;
    if let Some(mut run) = session_svc.run_in_tx(tx.transaction(), &id).await.map_err(DbError::into_durable_error)? {
        if run.outcome.is_none() {
            run.ended_at = Some(at);
            run.outcome = Some(Outcome::Interrupted);
            run.summary = summary.into();
            if !drafting && session.controller == SessionController::IssueBoard && session.runtime != vibevalley_runtime::agent::runtime::ID {
                run.needs_reconciliation = true;
            }
            session_svc.put_run_in_tx(tx.transaction(), &run).await.map_err(DbError::into_durable_error)?;
        }
        needs_reconciliation = run.needs_reconciliation;
    }
    session_svc
        .put_extra_in_tx(tx.transaction(), &session.id, &extra)
        .await
        .map_err(DbError::into_durable_error)?;
    Ok(Some((id, needs_reconciliation)))
}
