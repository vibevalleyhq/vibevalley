//! Standalone issue comments (`issue/comment.rs`):
//! pure issue-domain comment CRUD persisted directly to `issue_comment` via
//! `ctx.service.issue`, emitting [`IssueEvent::Commented`] without creating or
//! touching any hidden `channel` thread.

use vibevalley_core::{IssueEvent, SliceMask};
use vibevalley_i18n::t;
use vibevalley_protocol::{ActorRef, ApiError, BizCode, Caller, Issue, IssueComment, IssueCommentCreateInput};

use super::board::{Board, effective_assignee};
use crate::context::error::{ApiResultExt, refused_t};
use crate::service::issue::NewIssueComment;

fn author_for_caller(caller: Caller, issue: &Issue) -> ActorRef {
    match caller {
        Caller::User | Caller::Remote => ActorRef::self_user(),
        Caller::Orchestrator => ActorRef::Agent {
            id: vibevalley_protocol::DEFAULT_ORCHESTRATOR.to_string(),
        },
        Caller::Session => ActorRef::Agent {
            id: issue.assigned_agent().unwrap_or(vibevalley_protocol::DEFAULT_ORCHESTRATOR).to_string(),
        },
    }
}

impl Board {
    /// Lists standalone comments attached directly to `reference`, oldest first.
    pub async fn list_comments(&self, reference: &str, limit: Option<usize>, before: Option<i64>) -> Result<Vec<IssueComment>, ApiError> {
        let item = self.get_async(reference).await?;
        let limit = limit.map(|n| (n.clamp(1, 500)) as u64);
        self.ctx.service.issue.list_comments(&item.id, limit, before).await.map_internal()
    }

    /// Creates a standalone comment directly on `input.id` without touching `channel`.
    /// Idempotent on `(issue_id, send_key)` and emits [`IssueEvent::Commented`] on insert.
    pub async fn create_comment(&self, caller: Caller, input: &IssueCommentCreateInput) -> Result<IssueComment, ApiError> {
        let (comment, _) = self.create_comment_with_status(caller, input).await?;
        Ok(comment)
    }

    /// Creates a standalone comment directly on `input.id`, returning `(comment, inserted)` so
    /// callers can distinguish a fresh insert from an idempotent `send_key` replay.
    pub(crate) async fn create_comment_with_status(&self, caller: Caller, input: &IssueCommentCreateInput) -> Result<(IssueComment, bool), ApiError> {
        let item = self.get_async(&input.id).await?;
        if item.status.is_closed() {
            return Err(refused_t(BizCode::IssueRefused, "server.issue.closedReopen", &[]));
        }
        let body = input.text.trim();
        let attachment_ids = input.attachments.as_deref().unwrap_or(&[]);
        if body.is_empty() && attachment_ids.is_empty() {
            return Err(refused_t(BizCode::IssueRefused, "server.issue.wordsRequired", &[]));
        }
        let attachments = self.resolve_attachments(attachment_ids).await?;
        let author = author_for_caller(caller, &item);
        let at = self.ctx.now();
        let (comment, inserted) = self
            .ctx
            .service
            .issue
            .create_comment(NewIssueComment {
                id: format!("ic_{}", uuid::Uuid::now_v7()),
                issue_id: item.id.clone(),
                author: author.clone(),
                body: body.to_string(),
                attachments,
                send_key: input.send_key.clone(),
                created_at: at,
            })
            .await
            .map_internal()?;
        if inserted {
            self.ctx.mark_dirty(SliceMask::BOARD | SliceMask::INBOX);
            self.emit_event(IssueEvent::Commented {
                issue_id: item.id.clone(),
                issue_number: item.number,
                status: item.status,
                author,
                assignee: effective_assignee(&item),
                at,
            });
        }
        Ok((comment, inserted))
    }

    /// Persists a session or helper report directly as a standalone `issue_comment`.
    /// Idempotent on `(issue_id, send_key)` and allowed even if the issue closed while draining.
    pub(crate) async fn record_session_comment(
        &self,
        issue_id: &str,
        author: ActorRef,
        body: &str,
        send_key: Option<String>,
    ) -> Result<Option<IssueComment>, ApiError> {
        let trimmed = body.trim();
        if trimmed.is_empty() {
            return Ok(None);
        }
        let at = self.ctx.now();
        let (comment, inserted) = self
            .ctx
            .service
            .issue
            .create_comment(NewIssueComment {
                id: format!("ic_{}", uuid::Uuid::now_v7()),
                issue_id: issue_id.to_string(),
                author,
                body: trimmed.to_string(),
                attachments: Vec::new(),
                send_key,
                created_at: at,
            })
            .await
            .map_internal()?;
        if inserted {
            self.ctx.mark_dirty(SliceMask::BOARD);
        }
        Ok(Some(comment))
    }

    /// Deletes a standalone comment owned by `reference` and withdraws any pending mailbox entry.
    pub async fn delete_comment(&self, reference: &str, comment_id: &str) -> Result<(), ApiError> {
        let item = self.get_async(reference).await?;
        let deleted = self.ctx.service.issue.delete_comment(&item.id, comment_id).await.map_internal()?;
        if !deleted {
            return Err(ApiError::new(
                BizCode::NotFound,
                t("server.issue.issueRef", &[("ref", comment_id.to_string().into())]),
            ));
        }
        if let Err(err) = self.ctx.service.session.withdraw_mailbox_by_message(comment_id, self.ctx.now()).await {
            tracing::warn!(issue_id = %item.id, comment_id, error = %err, "issue.comment failed to withdraw deleted comment mailbox");
        }
        self.ctx.mark_dirty(SliceMask::BOARD);
        Ok(())
    }

    /// Counts standalone comments attached to `reference`.
    pub async fn count_comments(&self, reference: &str) -> Result<u64, ApiError> {
        let item = self.get_async(reference).await?;
        self.ctx.service.issue.count_comments(&item.id).await.map_internal()
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::time::Duration;

    use vibevalley_core::IssueEvent;
    use vibevalley_protocol::{ActorRef, BizCode, Caller, IssueCommentCreateInput, IssueStatus};

    use crate::context::{Context, Http, LiveState, Outbox, StateFeed, TaskGroup};
    use crate::issue::{Board, BoardConfig, NewIssue};
    use crate::service::Service;

    #[tokio::test]
    async fn standalone_issue_comments_crud_events_and_delete_cascade_without_channels() {
        let dir = tempfile::tempdir().unwrap();
        let service = Service::open(dir.path()).await.unwrap();
        let outbox = Arc::new(Outbox::new(service.clone()));
        let http: Arc<dyn crate::context::Fetch> = Arc::new(Http);
        let ctx = Arc::new(Context::new(
            service,
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            vibevalley_kit::core::time::system_clock(),
            http.clone(),
            http,
        ));
        let board = Board::open_work_item_board(ctx.clone(), BoardConfig::under(dir.path()), None, None)
            .await
            .unwrap();

        let issue = board
            .create_async(NewIssue {
                title: "Standalone comment target".into(),
                agent: "coder".into(),
                ..Default::default()
            })
            .await
            .unwrap();
        let mut events = board.subscribe_events();

        // Create comment directly on issue (idempotent on send_key).
        let first = board
            .create_comment(
                Caller::User,
                &IssueCommentCreateInput {
                    id: issue.id.clone(),
                    text: "Looks good, please add tests".into(),
                    send_key: Some("ck-1".into()),
                    attachments: None,
                },
            )
            .await
            .unwrap();
        assert_eq!(first.issue_id, issue.id);
        assert_eq!(first.author, ActorRef::self_user());
        assert_eq!(first.body, "Looks good, please add tests");

        match events.try_recv().expect("create_comment must emit IssueEvent::Commented") {
            IssueEvent::Commented {
                issue_id, author, assignee, ..
            } => {
                assert_eq!(issue_id, issue.id);
                assert_eq!(author, ActorRef::self_user());
                assert_eq!(assignee, Some(ActorRef::Agent { id: "coder".into() }));
            }
            other => panic!("expected IssueEvent::Commented, got {other:?}"),
        }

        // Replaying the same send_key returns the same comment without emitting a duplicate event.
        let replayed = board
            .create_comment(
                Caller::User,
                &IssueCommentCreateInput {
                    id: issue.id.clone(),
                    text: "Looks good, please add tests".into(),
                    send_key: Some("ck-1".into()),
                    attachments: None,
                },
            )
            .await
            .unwrap();
        assert_eq!(replayed.id, first.id);
        assert!(events.try_recv().is_err(), "idempotent replay must not emit duplicate event");

        // Zero hidden issue thread channels were created in SQL.
        assert!(
            ctx.service.channel.all_channels().await.unwrap().is_empty(),
            "standalone issue comments must not create hidden issue thread channels"
        );

        let second = board
            .create_comment(
                Caller::Orchestrator,
                &IssueCommentCreateInput {
                    id: format!("#{}", issue.number),
                    text: "Will follow up".into(),
                    send_key: None,
                    attachments: None,
                },
            )
            .await
            .unwrap();
        assert_eq!(
            second.author,
            ActorRef::Agent {
                id: vibevalley_protocol::DEFAULT_ORCHESTRATOR.to_string(),
            }
        );

        let listed = board.list_comments(&issue.id, None, None).await.unwrap();
        assert_eq!(listed.len(), 2);
        assert_eq!(listed[0].id, first.id);
        assert_eq!(listed[1].id, second.id);
        assert_eq!(board.count_comments(&issue.id).await.unwrap(), 2);

        // Delete one comment, confirm not-found on second delete.
        board.delete_comment(&issue.id, &first.id).await.unwrap();
        assert_eq!(board.count_comments(&issue.id).await.unwrap(), 1);
        let missing = board.delete_comment(&issue.id, &first.id).await.unwrap_err();
        assert_eq!(missing.biz_code, BizCode::NotFound);

        // Closed issue refuses new comments.
        board.move_to_async(&issue.id, IssueStatus::Done, None).await.unwrap();
        let closed_err = board
            .create_comment(
                Caller::User,
                &IssueCommentCreateInput {
                    id: issue.id.clone(),
                    text: "after done".into(),
                    send_key: None,
                    attachments: None,
                },
            )
            .await
            .unwrap_err();
        assert_eq!(closed_err.biz_code, BizCode::IssueRefused);

        // Removing an unsent issue cascades comment deletion.
        let removable = board
            .create_async(NewIssue {
                title: "Cascade test".into(),
                ..Default::default()
            })
            .await
            .unwrap();
        board
            .create_comment(
                Caller::User,
                &IssueCommentCreateInput {
                    id: removable.id.clone(),
                    text: "temp comment".into(),
                    send_key: None,
                    attachments: None,
                },
            )
            .await
            .unwrap();
        board.remove_async(&removable.id).await.unwrap();
        assert_eq!(ctx.service.issue.count_comments(&removable.id).await.unwrap(), 0);

        board.close_async().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }
}
