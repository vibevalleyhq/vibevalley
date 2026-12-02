//! Drafting: a session reads the code read-only and writes the issue up
//! from the user's words: a title, description, acceptance standards and questions,
//! which go onto the issue when its round ends.

use vibevalley_core::Refusal;
use vibevalley_protocol::{Issue, IssueStatus};

use super::board::Board;
use super::execution_port::StartRefineRun;
use super::store::{BoardError, IssueChange, Result};

impl Board {
    /// Sends a drafting session to write the issue up from `words`.
    pub async fn refine_words_async(&self, reference: &str, words: &str) -> Result<String> {
        self.refine_with_async(reference, words, "").await
    }

    /// `refine`, with the issue's discussion so far for the drafting prompt.
    pub async fn refine_with_async(&self, reference: &str, words: &str, discussion: &str) -> Result<String> {
        let _work = self.work.lock().await;
        let issue = self.stored_async(reference).await?;
        if issue.status != IssueStatus::Backlog {
            return Err(BoardError::Other("only an issue in the backlog is drafted".into()));
        }
        if let Some(r) = &issue.refining {
            return Err(BoardError::Refused(Refusal::Drafting { name: r.name.clone() }));
        }
        let (space, repo) = self.room_async(&issue, "").await;
        if space == 0 || repo == 0 {
            return Err(BoardError::NoRoom("no room for a drafting session".into()));
        }
        let local_cwd = self.resolve_issue_cwd_async(&issue, true).await;
        let word = words.trim();
        let body_md = self.read_body_note_markdown_async(&issue).await;
        let standards = self.acceptance_standards_async(&issue).await;
        let mut prompt =
            vibevalley_core::refine::refinement_brief(&issue.title, &body_md, &standards, &issue.questions, word, issue.repo.as_deref(), discussion);
        let attachments = super::board::attachments_brief(&issue, self.storage().map(std::sync::Arc::as_ref));
        if !attachments.is_empty() {
            prompt.push_str("\n\n");
            prompt.push_str(&attachments);
        }
        let started = self
            .execution
            .start_refinement(StartRefineRun {
                issue,
                prompt,
                words: (!word.is_empty()).then(|| word.to_string()),
                local_cwd,
            })
            .await?;
        Ok(started.session_id)
    }

    /// Applies the persisted work-item updates produced by a finished drafting round.
    pub(super) async fn apply_draft_outcome(&self, issue: &Issue, drafted_standards: Option<&[String]>, final_change: IssueChange) {
        if let IssueChange::Drafted {
            ref title, ref description, ..
        } = final_change
            && let Err(e) = self
                .write_body_note_markdown_async(&issue.body_note_id, title, description, issue.acceptance_note_id.as_deref(), self.ctx.now())
                .await
        {
            tracing::warn!(issue_id = %issue.id, error = %e, "issue.refine failed to write drafted body note");
        }
        if let Some(standards) = drafted_standards
            && let Err(e) = self.replace_acceptance_standards_async(issue, standards, self.ctx.now()).await
        {
            tracing::warn!(issue_id = %issue.id, error = %e, "issue.refine failed to write drafted acceptance standards");
        }
        if let Err(e) = self.change_async(&issue.id, final_change).await {
            eprintln!("vibevalley: draft of issue {}: {e}", issue.id);
        }
    }
}
