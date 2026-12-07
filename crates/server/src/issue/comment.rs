//! Standalone issue comments (`issue/comment.rs`):
//! pure issue-domain comment CRUD persisted directly to `issue_comment` via
//! `ctx.service.issue` without creating or touching any hidden `channel` thread.

use vibevalley_core::SliceMask;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ActorRef, ApiError, BizCode, Caller, Issue, IssueComment, IssueCommentCreateInput};

use super::board::Board;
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
    /// Parses `@<token>` handles in a comment body into deduplicated structured [`ActorRef`] mentions.
    pub(crate) fn parse_comment_mentions(&self, body: &str) -> Vec<ActorRef> {
        let zh_user = vibevalley_core::i18n::t_in("zh", "server.channel.mention.user", &[]);
        let mut out: Vec<ActorRef> = Vec::new();
        for tok in vibevalley_core::text::extract_at_tokens(body) {
            let trimmed = tok.trim();
            if trimmed.is_empty() || trimmed.starts_with('#') {
                continue;
            }
            let actor = if matches!(trimmed, "user" | "me" | "self") || trimmed == zh_user {
                Some(ActorRef::self_user())
            } else if let Some(agent_id) = trimmed.strip_prefix("agent:") {
                let resolved = self.execution.resolve_agent_key(agent_id);
                (!resolved.is_empty()).then_some(ActorRef::Agent { id: resolved })
            } else {
                let resolved = self.execution.resolve_agent_key(trimmed);
                if self.execution.profile_info(&resolved).is_some() {
                    Some(ActorRef::Agent { id: resolved })
                } else {
                    None
                }
            };
            if let Some(actor) = actor
                && !out.contains(&actor)
            {
                out.push(actor);
            }
        }
        out
    }

    /// Lists standalone comments attached directly to `reference`, oldest first.
    pub async fn list_comments(&self, reference: &str, limit: Option<usize>, before: Option<i64>) -> Result<Vec<IssueComment>, ApiError> {
        let item = self.get(reference).await?;
        let limit = limit.map(|n| (n.clamp(1, 500)) as u64);
        self.ctx.service.issue.list_comments(&item.id, limit, before).await.map_internal()
    }

    /// Creates a standalone comment directly on `input.id` without touching `channel`.
    /// Idempotent on `(issue_id, send_key)`.
    pub async fn create_comment(&self, caller: Caller, input: &IssueCommentCreateInput) -> Result<IssueComment, ApiError> {
        let (comment, _) = self.create_comment_with_status(caller, input).await?;
        Ok(comment)
    }

    /// Creates a standalone comment directly on `input.id`, returning `(comment, inserted)` so
    /// callers can distinguish a fresh insert from an idempotent `send_key` replay.
    pub(crate) async fn create_comment_with_status(&self, caller: Caller, input: &IssueCommentCreateInput) -> Result<(IssueComment, bool), ApiError> {
        let item = self.get(&input.id).await?;
        if item.status.is_closed() {
            return Err(refused_t(BizCode::IssueRefused, "server.issue.closedReopen", &[]));
        }
        let body = input.text.trim();
        let attachment_ids = input.attachments.as_deref().unwrap_or(&[]);
        if body.is_empty() && attachment_ids.is_empty() {
            return Err(refused_t(BizCode::IssueRefused, "server.issue.wordsRequired", &[]));
        }
        let attachments = self.resolve_attachments(attachment_ids).await?;
        let mentions = self.parse_comment_mentions(body);
        let author = author_for_caller(caller, &item);
        let from_user = matches!(caller, Caller::User | Caller::Remote);
        let at = self.ctx.now();
        let comment_id = format!("ic_{}", uuid::Uuid::now_v7());
        let new_comment = NewIssueComment {
            id: comment_id,
            issue_id: item.id.clone(),
            author: author.clone(),
            body: body.to_string(),
            mentions: mentions.clone(),
            attachments,
            send_key: input.send_key.clone(),
            created_at: at,
        };
        let ctx = self.ctx.clone();
        let (comment, inserted) = v_db::tx(self.ctx.service.as_ref())
            .once(|tx| {
                let ctx = ctx.clone();
                async move {
                    let (comment, inserted) = ctx.service.issue.create_comment_in_tx(tx.conn(), new_comment).await.map_internal()?;
                    let should_emit = inserted && !comment.body.is_empty();
                    if should_emit {
                        let ev = crate::context::OutboxEvent::IssueCommented(crate::context::OutboxIssueCommented {
                            issue_id: comment.issue_id.clone(),
                            comment_id: comment.id.clone(),
                            author: comment.author.clone(),
                            body: comment.body.clone(),
                            mentions: comment.mentions.clone(),
                            from_user,
                            created_at: comment.created_at,
                        });
                        ctx.outbox.enqueue_event_in_tx(tx.conn(), &ev).await?;
                    }
                    tx.on_commit(move || {
                        if inserted {
                            ctx.mark_dirty(SliceMask::BOARD | SliceMask::INBOX);
                        }
                        if should_emit {
                            ctx.outbox.wake();
                        }
                    });
                    Ok::<_, ApiError>((comment, inserted))
                }
            })
            .await?;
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
        let mentions = self.parse_comment_mentions(trimmed);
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
                mentions,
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
        let item = self.get(reference).await?;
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
        let item = self.get(reference).await?;
        self.ctx.service.issue.count_comments(&item.id).await.map_internal()
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::time::Duration;

    use vibevalley_protocol::{ActorRef, BizCode, Caller, IssueCommentCreateInput, IssueStatus};

    use crate::context::Context;
    use crate::issue::{Board, BoardConfig, NewIssue};

    #[tokio::test]
    async fn standalone_issue_comments_crud_events_and_delete_cascade_without_channels() {
        let dir = tempfile::tempdir().unwrap();
        let ctx = Context::test_in(dir.path()).await;
        let board = Board::open_work_item_board(
            Arc::new(crate::issue::IssueEnv::new(
                ctx.service.clone(),
                ctx.live.clone(),
                ctx.outbox.clone(),
                ctx.feed.clone(),
                ctx.clock.clone(),
            )),
            BoardConfig::under(dir.path()),
            None,
            None,
        )
        .await
        .unwrap();

        let issue = board
            .create(NewIssue {
                title: "Standalone comment target".into(),
                agent: "coder".into(),
                ..Default::default()
            })
            .await
            .unwrap();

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

        // Replaying the same send_key returns the same comment without creating a duplicate.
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
        assert_eq!(
            board.count_comments(&issue.id).await.unwrap(),
            1,
            "idempotent replay must not insert duplicate comment"
        );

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
        board.move_to(&issue.id, IssueStatus::Done, None).await.unwrap();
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
            .create(NewIssue {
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
        board.remove(&removable.id).await.unwrap();
        assert_eq!(ctx.service.issue.count_comments(&removable.id).await.unwrap(), 0);

        board.close().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }

    #[tokio::test]
    async fn comment_persists_structured_mentions_and_atomically_enqueues_issue_commented_outbox() {
        let dir = tempfile::tempdir().unwrap();
        let ctx = Context::test_in(dir.path()).await;
        let board = Board::open_work_item_board(
            Arc::new(crate::issue::IssueEnv::new(
                ctx.service.clone(),
                ctx.live.clone(),
                ctx.outbox.clone(),
                ctx.feed.clone(),
                ctx.clock.clone(),
            )),
            BoardConfig::under(dir.path()),
            None,
            None,
        )
        .await
        .unwrap();
        let issue = board
            .create(NewIssue {
                title: "Structured mentions & outbox #358".into(),
                ..Default::default()
            })
            .await
            .unwrap();

        let (comment, inserted) = board
            .create_comment_with_status(
                Caller::User,
                &IssueCommentCreateInput {
                    id: issue.id.clone(),
                    text: "请 @agent:coder-1 和 @user 看一下，忽略 `@agent:in-code` 和 foo@bar.com".into(),
                    send_key: Some("mention-k1".into()),
                    attachments: None,
                },
            )
            .await
            .unwrap();
        assert!(inserted);
        assert_eq!(comment.mentions, vec![ActorRef::Agent { id: "coder-1".into() }, ActorRef::self_user()]);

        // Idempotent replay does not enqueue a duplicate outbox event.
        let (_, inserted_again) = board
            .create_comment_with_status(
                Caller::User,
                &IssueCommentCreateInput {
                    id: issue.id.clone(),
                    text: "请 @agent:coder-1 和 @user 看一下".into(),
                    send_key: Some("mention-k1".into()),
                    attachments: None,
                },
            )
            .await
            .unwrap();
        assert!(!inserted_again);

        let outbox_rows = ctx.service.outbox.list().await.unwrap();
        let commented_rows: Vec<_> = outbox_rows.iter().filter(|r| r.topic == crate::context::OUTBOX_ISSUE_COMMENTED).collect();
        assert_eq!(commented_rows.len(), 1, "exactly one work.issue.commented event must be enqueued");
        let ev: crate::context::OutboxIssueCommented = serde_json::from_str(&commented_rows[0].payload_json).unwrap();
        assert_eq!(ev.comment_id, comment.id);
        assert_eq!(ev.mentions, comment.mentions);
        assert!(ev.from_user);

        // Agent report persisted via `record_session_comment` saves mentions but never enqueues `work.issue.commented`.
        let report_cmt = board
            .record_session_comment(&issue.id, ActorRef::Agent { id: "coder-1".into() }, "@user 已处理完成", None)
            .await
            .unwrap()
            .unwrap();
        assert_eq!(report_cmt.mentions, vec![ActorRef::self_user()]);
        let outbox_after = ctx.service.outbox.list().await.unwrap();
        assert_eq!(outbox_after.iter().filter(|r| r.topic == crate::context::OUTBOX_ISSUE_COMMENTED).count(), 1);

        board.close().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }
}
