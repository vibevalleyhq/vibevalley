use vibevalley_agent::durable::{Store, SubmissionStatus};
use vibevalley_protocol::Session;

use super::engine::SessionEngine;
use crate::runtime::Result;
use crate::store_types::SessionExtra;

impl SessionEngine {
    pub(super) async fn graded_output_async(&self, session: &Session, extra: &SessionExtra) -> Result<Option<String>> {
        if session.runtime != vibevalley_agent::runtime::ID {
            return Ok(None);
        }
        let (Some(run), Some(vendor)) = (&extra.run, &extra.agent_session) else {
            return Ok(None);
        };
        let conv = vibevalley_agent::harness::worker_conversation(vendor);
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
