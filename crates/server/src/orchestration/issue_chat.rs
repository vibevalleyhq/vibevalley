//! Issue comment & session report orchestration (`orchestration::issue_chat`):
//! routes standalone [`IssueComment`]s to `@mention` readonly collaborators and
//! primary worker sessions via [`Board`] / [`crate::issue::IssueExecutionPort`],
//! persists durable [`crate::context::Outbox`] session reports into `issue_comment`,
//! seats active issue workers in their parent public channel (without creating
//! hidden `SubjectKind::Issue` thread channels), and delivers public-channel
//! `@session` wakes routed by [`super::delivery::DeliveryRouter`].

use std::sync::Arc;
use std::time::Duration;

use v_core::broadcast::subscribe;
use v_core::schedule::ScheduledHandle;
use v_core::sync::{CancellationToken, Mutex};
use vibevalley_protocol::{ActorRef, ApiError, Caller, ChannelType, IssueCommentCreateInput, NoteViewContext, NoticeLevel, Outcome, ParticipantId, Session};

use crate::agent::runtime::{OutboxSessionReported, Runtime, SessionLifecycleEvent};
use crate::channel::{Chat, Committed, Noticing, QueuedDelivery, Seat, meta_of};
use crate::context::text::{format_note_view_context, head};
use crate::context::{Context, OUTBOX_ISSUE_COMMENTED, OutboxIssueCommented};
use crate::issue::Board;

const HANDED_EMOJI: &str = "👀";
pub(super) const REPORT_MAX: usize = 1500;
pub(super) const CHAT_CLOSE_GRACE: Duration = Duration::from_secs(5);

fn warn(what: &str, e: &ApiError) {
    tracing::warn!(component = "issue_chat", action = what, biz_code = e.biz_code as u32, error = %e.message, "issue-chat action failed");
}

pub(super) fn view_context_of(c: &Committed) -> Option<NoteViewContext> {
    if c.row.deleted_at.is_some() {
        return None;
    }
    meta_of(c.row.meta.as_deref()).view_context
}

fn wake_input(lines: &[String]) -> String {
    let p = crate::issue::phrases::issue_phrases();
    let mut out = format!("{}{}{}", p.wake_input_prefix, lines.len(), p.wake_input_suffix);
    for l in lines {
        out.push('\n');
        out.push_str(l);
    }
    out
}

fn line_of(channel: &Chat, c: &Committed) -> String {
    let name = &c.row.sender_name;
    let from = if c.row.sender_kind == vibevalley_protocol::ActorKind::Agent && c.row.sender_agent.is_some() {
        format!("{} {name}", c.row.sender_id)
    } else {
        name.clone()
    };
    let target = channel.target_of(&c.row.channel_id).unwrap_or_else(|| format!("#{}", c.channel_name));
    let reply = c.row.reply_number.map(|n| format!(" reply={n}")).unwrap_or_default();
    let edited = if c.row.edited_at.is_some() {
        crate::issue::phrases::issue_phrases().edited_tag.as_str()
    } else {
        ""
    };
    let view = view_context_of(c)
        .as_ref()
        .map(|vc| format!("\n  │ {}", format_note_view_context(vc).replace('\n', "\n  │ ")))
        .unwrap_or_default();
    format!(
        "[target={target} msg={}{reply} from={from}]{edited} {}{view}",
        c.row.number,
        c.row.body.trim().replace('\n', "\n  │ ")
    )
}

/// Extracts `@#<positive-number>` issue references outside code blocks/inline code
/// (e.g. `"@#381 fix this"` -> `["#381"]`).
pub(crate) fn extract_at_issue_refs(body: &str) -> Vec<String> {
    let mut out = Vec::new();
    for tok in crate::channel::words::extract_at_tokens(body) {
        if let Some(digits) = tok.strip_prefix('#')
            && !digits.is_empty()
            && digits.chars().all(|c| c.is_ascii_digit())
            && digits.parse::<i64>().is_ok_and(|n| n > 0)
            && !out.iter().any(|existing: &String| existing == &tok)
        {
            out.push(tok);
        }
    }
    out
}

/// Orchestrates standalone issue comments, durable session report comments,
/// public-channel seating for worker sessions, and public-channel `@session` wakes.
pub struct IssueChat {
    ctx: Arc<Context>,
    board: Arc<Board>,
    runtime: Arc<Runtime>,
    channel: Arc<Chat>,
    cancel: CancellationToken,
    coordinator: Mutex<Option<ScheduledHandle>>,
}

impl IssueChat {
    pub fn start(ctx: Arc<Context>, board: Arc<Board>, runtime: Arc<Runtime>, channel: Arc<Chat>) -> Arc<Self> {
        let cancel = ctx.task.child_token();
        let ic = Arc::new(Self {
            ctx: ctx.clone(),
            board,
            runtime: runtime.clone(),
            channel,
            cancel,
            coordinator: Mutex::new(None),
        });

        let w_start = Arc::downgrade(&ic);
        let w_lag = Arc::downgrade(&ic);
        let w_item = Arc::downgrade(&ic);
        let session_events = runtime.session_engine().subscribe_events();
        let coordinator = subscribe("issue_chat.coordinator", session_events)
            .cancel(ic.cancel.clone())
            .on_start(move || async move {
                let Some(ic) = w_start.upgrade() else { return false };
                ic.seat_issue_sessions().await;
                true
            })
            .on_lag(move |_| {
                let w = w_lag.clone();
                async move {
                    let Some(ic) = w.upgrade() else { return false };
                    ic.seat_issue_sessions().await;
                    true
                }
            })
            .spawn_on(&ctx.task, move |ev| {
                let w = w_item.clone();
                async move {
                    let Some(ic) = w.upgrade() else { return false };
                    if let SessionLifecycleEvent::Changed(session) = ev {
                        ic.ensure_session_seat(&session).await;
                    }
                    true
                }
            });
        *ic.coordinator.lock() = Some(coordinator);

        let w_commented = Arc::downgrade(&ic);
        ctx.outbox.register(OUTBOX_ISSUE_COMMENTED, move |delivery| {
            let ic = w_commented.clone();
            async move {
                let ev: OutboxIssueCommented = delivery.decode().map_err(vibevalley_core::error::internal)?;
                if let Some(ic) = ic.upgrade() {
                    ic.handle_commented(&ev).await?;
                }
                Ok::<(), ApiError>(())
            }
        });

        ic
    }

    pub async fn close(&self) {
        self.cancel.cancel();
        let coordinator = self.coordinator.lock().take();
        if let Some(handle) = coordinator {
            handle.stop_timeout(CHAT_CLOSE_GRACE).await;
        }
    }

    /// Independent L4 dispatch rule consuming durable [`OutboxIssueCommented`] events (#358).
    ///
    /// Anti-loop policy: comments authored by an Agent (`!ev.from_user`) persist structured
    /// `mentions` on `issue_comment` but do NOT auto-dispatch another Agent, preventing
    /// Agent-to-Agent `@mention` infinite loops.
    pub(crate) async fn handle_commented(&self, ev: &OutboxIssueCommented) -> Result<(), ApiError> {
        if !ev.from_user {
            return Ok(());
        }
        let primary = self.on_issue(&ev.issue_id).await;
        if let Some(suppressed) = self
            .route_comment_mentions(&ev.issue_id, &ev.comment_id, &ev.body, &ev.mentions, &ev.author, primary.as_ref(), true)
            .await
            && suppressed
        {
            return Ok(());
        }
        if self.cancel.is_cancelled() {
            self.board
                .queue_comment_mailbox(&ev.issue_id, &ev.body, &ev.comment_id)
                .await
                .map_err(ApiError::from)?;
            return Ok(());
        }
        self.board
            .tell_comment(&ev.issue_id, &ev.body, &ev.comment_id, ev.from_user)
            .await
            .map_err(ApiError::from)
    }

    /// Unified Chat UI `@#<number>` dispatch entry point: when a direct chat message
    /// addressed to `profile` mentions `@#<number>` for one or more open issues, records
    /// an idempotent cross-reference comment on each issue; the atomic
    /// `OutboxEvent::IssueCommented` event then drives the exact same [`Self::handle_commented`]
    /// pipeline as issue comments.
    ///
    /// Returns `Some(issue_numbers)` when at least one open issue was dispatched, or `None`
    /// when the message should continue as normal direct chat.
    pub(crate) async fn dispatch_from_chat(&self, profile: &str, channel_id: &str, message_id: &str, body: &str) -> Option<Vec<i64>> {
        let refs = extract_at_issue_refs(body);
        if refs.is_empty() {
            return None;
        }
        let mut dispatched = Vec::new();
        for issue_ref in refs {
            let Ok(issue) = self.board.get(&issue_ref).await else {
                continue;
            };
            if issue.status.is_closed() {
                continue;
            }
            let comment_body = format!("@{profile} {}", body.trim());
            let input = IssueCommentCreateInput {
                id: issue.id.clone(),
                text: comment_body,
                send_key: Some(format!("chat:{message_id}")),
                attachments: None,
            };
            match self.board.create_comment_with_status(Caller::User, &input).await {
                Ok((_, _)) => {
                    // `create_comment_with_status` atomically enqueues `OutboxEvent::IssueCommented`
                    // when inserted; L4 outbox consumer routes dispatch idempotently.
                    dispatched.push(issue.number);
                }
                Err(err) => {
                    warn(&format!("chat dispatch #{}: create_comment", issue.number), &err);
                    self.ctx.live.publish_notice(self.ctx.now(), NoticeLevel::Warn, err.to_string());
                }
            }
        }
        if dispatched.is_empty() {
            return None;
        }
        let nums = dispatched.iter().map(|n| format!("#{n}")).collect::<Vec<_>>().join(", ");
        let _ = self
            .channel
            .notice(Noticing {
                channel: channel_id.to_string(),
                text: format!("Dispatched {nums} to @{profile}."),
                code: "issue_dispatched".into(),
                ..Noticing::default()
            })
            .await;
        Some(dispatched)
    }

    /// Seats an active issue worker directly in its parent public channel (e.g. `#general`)
    /// so `@session` mentions in public channels can reach it without creating a hidden thread.
    pub async fn ensure_session_seat(&self, h: &Session) {
        if !h.is_board_worker() || self.session_issue(&h.id).await.is_none() || self.channel.home_of(&h.id).is_some() {
            return;
        }
        let channel = self.channel_of_session(h);
        if let Err(e) = self
            .channel
            .seat(&Seat {
                id: h.id.clone(),
                name: h.name.clone(),
                agent: h.profile.clone(),
                home: Some(channel),
            })
            .await
        {
            warn(&format!("{}'s seat", h.id), &e);
        }
    }

    /// Persists durable session/helper reports directly to standalone `issue_comment`
    /// (idempotent on `report:<run_id>`), without touching any hidden thread channel.
    pub(crate) async fn handle_report(&self, report: &OutboxSessionReported) -> Result<(), ApiError> {
        let s = match self.board.session(&report.id).await {
            Some(s) => s,
            None => match self.board.past_session(&report.id).await {
                Some(s) => s,
                None => return Ok(()),
            },
        };
        if !(s.is_board_worker() || s.is_readonly_issue_helper()) {
            return Ok(());
        }
        let Some(issue_item) = self.ctx.service.issue_for_session(&s.id).await.ok().flatten() else {
            return Ok(());
        };
        let refining = issue_item.refining.as_ref().is_some_and(|r| r.session == s.id);
        if refining || report.outcome == Outcome::Interrupted {
            return Ok(());
        }
        let author = ActorRef::Agent {
            id: s.profile_id().unwrap_or(&s.id).to_string(),
        };
        let send_key = report.run.as_ref().map(|id| format!("report:{id}"));
        let body = head(&report.summary, REPORT_MAX);
        if let Err(e) = self.board.record_session_comment(&issue_item.id, author, &body, send_key).await {
            warn("the report", &e);
            return Err(e);
        }
        Ok(())
    }

    /// Parses `@<agent>` mentions in a standalone issue comment:
    /// - When the issue has NO actively working primary worker, the first mentioned `@<agent>`
    ///   is dispatched as the primary worker via [`Board::dispatch_to_agent`], and any
    ///   additional `@<other_agent>` joins as a readonly collaborator.
    /// - When the issue ALREADY has an actively working primary worker, `@<same_agent>` wakes/steers
    ///   the primary worker while `@<other_agent>` joins as a readonly collaborator (preventing
    ///   concurrent writable sessions from colliding in the same worktree).
    ///
    /// Returns `None` if no explicit `@<agent>` dispatch/collaboration occurred (caller falls
    /// through to normal primary delivery), `Some(true)` if handled without an extra `tell_comment`,
    /// or `Some(false)` if collaborators were dispatched alongside primary delivery.
    #[allow(clippy::too_many_arguments)]
    async fn route_comment_mentions(
        &self,
        issue_id: &str,
        source_id: &str,
        body: &str,
        structured_mentions: &[ActorRef],
        actor: &ActorRef,
        primary_session: Option<&Session>,
        dispatch_now: bool,
    ) -> Option<bool> {
        let tokens = vibevalley_core::text::extract_at_tokens(body);
        if tokens.is_empty() && structured_mentions.is_empty() {
            return None;
        }
        let issue = self.board.issue(issue_id).await.ok().flatten();
        let primary_session_id = primary_session.map(|s| s.id.as_str());
        let primary_working = primary_session.is_some_and(|s| s.phase.is_working());
        let primary_agent = issue.as_ref().and_then(|i| i.assigned_agent()).map(str::to_string);
        let driver = self.runtime.driver();
        let mut primary_dispatch_agent: Option<String> = None;
        let mut collaborators: Vec<String> = Vec::new();
        let mut explicit_primary_wake = false;
        let mut resolved_agent_ids: Vec<String> = Vec::new();
        for mention in structured_mentions {
            if let ActorRef::Agent { id } = mention
                && !resolved_agent_ids.iter().any(|existing| existing == id)
            {
                resolved_agent_ids.push(id.clone());
            }
        }
        for tok in &tokens {
            if let Some(primary_id) = primary_session_id
                && tok == primary_id
            {
                explicit_primary_wake = true;
                continue;
            }
            if crate::issue::phrases::issue_phrases().everyone_aliases.iter().any(|a| a == tok) {
                explicit_primary_wake = true;
                continue;
            }
            let lookup = tok.strip_prefix("agent:").unwrap_or(tok);
            if let Some(agent) = driver.resolve_mention_agent(lookup)
                && !resolved_agent_ids.iter().any(|existing| existing == &agent.id)
            {
                resolved_agent_ids.push(agent.id);
            }
        }
        for agent_id in resolved_agent_ids {
            if !primary_working {
                if primary_dispatch_agent.is_none() {
                    primary_dispatch_agent = Some(agent_id);
                } else if primary_dispatch_agent.as_deref() != Some(agent_id.as_str()) && !collaborators.iter().any(|existing| existing == &agent_id) {
                    collaborators.push(agent_id);
                }
            } else if primary_agent.as_deref() == Some(agent_id.as_str()) {
                explicit_primary_wake = true;
            } else if !collaborators.iter().any(|existing| existing == &agent_id) {
                collaborators.push(agent_id);
            }
        }
        if primary_dispatch_agent.is_none() && collaborators.is_empty() {
            return None;
        }
        if !dispatch_now {
            return Some(primary_dispatch_agent.is_some() || !explicit_primary_wake);
        }
        let mut activities: Vec<vibevalley_protocol::IssueActivityRecord> = Vec::new();
        let at = self.ctx.now();
        let mut primary_dispatched = false;
        if let Some(agent_id) = primary_dispatch_agent {
            match self.board.dispatch_to_agent(issue_id, &agent_id, body).await {
                Ok(_) => {
                    primary_dispatched = true;
                    activities.push(vibevalley_protocol::IssueActivityRecord {
                        id: format!("ia_{}", uuid::Uuid::now_v7()),
                        issue_id: issue_id.to_string(),
                        actor: actor.clone(),
                        payload: vibevalley_protocol::IssueActivityPayload::MentionDispatched {
                            comment_id: source_id.to_string(),
                            target: ActorRef::Agent { id: agent_id },
                            mode: "primary".into(),
                        },
                        created_at: at,
                    });
                }
                Err(e) => {
                    self.ctx.live.publish_notice(self.ctx.now(), NoticeLevel::Warn, e.to_string());
                }
            }
        }
        let mut all_ok = true;
        for agent_id in &collaborators {
            match super::issue_execution::dispatch_collaborator(&self.board, &self.runtime, issue_id, agent_id, body, source_id).await {
                Ok(_) => {
                    activities.push(vibevalley_protocol::IssueActivityRecord {
                        id: format!("ia_{}", uuid::Uuid::now_v7()),
                        issue_id: issue_id.to_string(),
                        actor: actor.clone(),
                        payload: vibevalley_protocol::IssueActivityPayload::MentionDispatched {
                            comment_id: source_id.to_string(),
                            target: ActorRef::Agent { id: agent_id.clone() },
                            mode: "collaborator".into(),
                        },
                        created_at: at,
                    });
                }
                Err(e) => {
                    all_ok = false;
                    self.ctx.live.publish_notice(self.ctx.now(), NoticeLevel::Warn, e.to_string());
                }
            }
        }
        if explicit_primary_wake && let Some(agent_id) = primary_agent {
            activities.push(vibevalley_protocol::IssueActivityRecord {
                id: format!("ia_{}", uuid::Uuid::now_v7()),
                issue_id: issue_id.to_string(),
                actor: actor.clone(),
                payload: vibevalley_protocol::IssueActivityPayload::MentionDispatched {
                    comment_id: source_id.to_string(),
                    target: ActorRef::Agent { id: agent_id },
                    mode: "wake".into(),
                },
                created_at: at,
            });
        }
        if !activities.is_empty() {
            if let Err(err) = self.ctx.service.issue.append_activities(&activities).await {
                tracing::warn!(issue_id, error = %err, "issue_chat failed to persist MentionDispatched activity");
            } else {
                self.ctx.mark_dirty(vibevalley_core::SliceMask::BOARD);
            }
        }
        Some(primary_dispatched || (all_ok && !explicit_primary_wake))
    }

    async fn issue_sessions(&self) -> Vec<Session> {
        let issues = self.board.issues().await.unwrap_or_default();
        self.board
            .sessions()
            .await
            .unwrap_or_default()
            .into_iter()
            .filter(|x| x.is_board_worker() && vibevalley_protocol::session_issue_id(&issues, &x.id).is_some())
            .collect()
    }

    async fn on_issue(&self, issue: &str) -> Option<Session> {
        if let Ok(Some(item)) = self.board.issue(issue).await
            && let Some(id) = item.latest_session_id()
            && let Some(session) = self.board.session(id).await
            && !session.is_readonly_issue_helper()
        {
            return Some(session);
        }
        let issues = self.board.issues().await.unwrap_or_default();
        self.board
            .sessions()
            .await
            .unwrap_or_default()
            .into_iter()
            .filter(|h| h.is_board_worker() && vibevalley_protocol::session_issue_id(&issues, &h.id) == Some(issue) && !h.is_readonly_issue_helper())
            .max_by_key(|h| h.hired_at)
    }

    pub(crate) async fn session_issue(&self, session_id: &str) -> Option<String> {
        let s = self.board.session(session_id).await?;
        if !s.is_board_worker() {
            return None;
        }
        self.ctx.service.issue_for_session(session_id).await.ok().flatten().map(|i| i.id)
    }

    fn channel_of_session(&self, h: &Session) -> String {
        match h.channel_id().and_then(|c| self.channel.place(c)) {
            Some(p) if p.r#type != ChannelType::Thread && p.name.is_some() => p.id,
            _ => self.channel.default_channel(),
        }
    }

    async fn seat_issue_sessions(&self) {
        for h in self.issue_sessions().await {
            self.ensure_session_seat(&h).await;
        }
    }

    /// Called by [`super::delivery::DeliveryRouter`]'s `AgentAdapter` for live worker session wakes
    /// when a user explicitly `@mentions` the worker session in a public channel.
    pub(crate) async fn deliver_session(&self, session_id: &str, issue_id: &str, delivery: QueuedDelivery, committed: Option<Arc<Committed>>) {
        let sessions = self.runtime.session_engine();
        let pending = self
            .channel
            .pending_deliveries_for(&ParticipantId::session(session_id), delivery.id)
            .await
            .unwrap_or_default();
        let mut settled_ids: Vec<(i64, String)> = Vec::new();
        let mut lines: Vec<String> = Vec::new();
        let mut from_user = false;
        let primary_session = self.board.session(session_id).await;
        for d in pending {
            let loaded = if d.id == delivery.id {
                match committed.clone() {
                    Some(c) => Ok(Some(c)),
                    None => self.channel.committed_of(&d.message_id).await.map(|o| o.map(Arc::new)),
                }
            } else {
                self.channel.committed_of(&d.message_id).await.map(|o| o.map(Arc::new))
            };
            match loaded {
                Ok(Some(ec)) => {
                    let skip_collaborator_check = matches!(
                        ec.row.kind,
                        vibevalley_protocol::MessageKind::Report | vibevalley_protocol::MessageKind::Dispatch | vibevalley_protocol::MessageKind::Notice
                    );
                    if !skip_collaborator_check
                        && let Some(suppressed) = self
                            .route_comment_mentions(issue_id, &ec.row.id, &ec.row.body, &[], &ActorRef::self_user(), primary_session.as_ref(), true)
                            .await
                        && suppressed
                    {
                        let _ = sessions.withdraw_mailbox_by_message(&d.message_id).await;
                        let _ = self.channel.settle_delivery(d.id, true).await;
                        continue;
                    }
                    if ec.row.sender_kind == vibevalley_protocol::ActorKind::User {
                        from_user = true;
                    }
                    lines.push(line_of(&self.channel, &ec));
                    settled_ids.push((d.id, d.message_id));
                }
                Ok(None) => {
                    let _ = self.channel.withdraw_delivery(d.id).await;
                }
                Err(err) => {
                    tracing::warn!(delivery_id = d.id, message_id = %d.message_id, error = %err, "issue.chat failed to load session delivery message");
                }
            }
        }
        if lines.is_empty() {
            return;
        }
        let body = wake_input(&lines);
        let tell_res = self.board.tell_comment(issue_id, &body, &delivery.message_id, from_user).await;
        match tell_res {
            Ok(()) => {
                for (did, _) in &settled_ids {
                    let _ = self.channel.settle_delivery(*did, true).await;
                }
                for (_, mid) in settled_ids {
                    if let Err(e) = self.channel.react(&mid, session_id, HANDED_EMOJI, true).await {
                        warn("👀", &e);
                    }
                }
            }
            Err(e) => {
                let _ = self.channel.settle_delivery(delivery.id, false).await;
                self.ctx.live.publish_notice(self.ctx.now(), NoticeLevel::Warn, e.to_string());
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use vibevalley_protocol::{Caller, IssueCommentCreateInput};

    use super::*;
    use crate::context::{Http, LiveState, Outbox, StateFeed, TaskGroup};
    use crate::service::Service;
    use crate::storage::Storage;

    async fn test_issue_chat(dir: &std::path::Path) -> (Arc<Context>, Arc<Board>, Arc<Chat>, Arc<IssueChat>) {
        let service = Service::open(dir).await.unwrap();
        let outbox = Arc::new(Outbox::new(service.clone()));
        let http: Arc<dyn crate::context::Fetch> = Arc::new(Http);
        let ctx = Arc::new(Context::new(
            service,
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            v_core::core::time::system_clock(),
            http.clone(),
            http,
        ));
        let storage = Storage::open(
            dir,
            crate::storage::StorageEnv::new(ctx.service.clone(), ctx.clock.clone(), ctx.task.clone(), ctx.supervisor.clone()),
        )
        .await
        .unwrap();
        let channel = crate::channel::open_chat(ctx.clone(), storage, false).await.unwrap();
        let (board, runtime) =
            crate::orchestration::open_standalone_board(ctx.clone(), Arc::new(v_oar::Registry::new()), crate::agent::runtime::RuntimeConfig::under(dir))
                .await
                .unwrap();
        let cancel = ctx.task.child_token();
        let ic = Arc::new(IssueChat {
            ctx: ctx.clone(),
            runtime,
            board: board.clone(),
            channel: channel.clone(),
            cancel,
            coordinator: Mutex::new(None),
        });
        (ctx, board, channel, ic)
    }

    #[tokio::test]
    async fn standalone_comment_without_session_creates_no_hidden_channel_or_duplicate() {
        let dir = tempfile::tempdir().unwrap();
        let (ctx, board, channel, ic) = test_issue_chat(dir.path()).await;

        let issue = board
            .create(crate::issue::NewIssue {
                title: "Standalone comment without hidden thread".into(),
                ..Default::default()
            })
            .await
            .unwrap();
        let (comment, inserted) = board
            .create_comment_with_status(
                Caller::User,
                &IssueCommentCreateInput {
                    id: issue.id.clone(),
                    text: "Only once please".into(),
                    send_key: Some("only-once".into()),
                    attachments: None,
                },
            )
            .await
            .unwrap();
        assert!(inserted);
        ic.handle_commented(&OutboxIssueCommented {
            issue_id: comment.issue_id.clone(),
            comment_id: comment.id.clone(),
            author: comment.author.clone(),
            body: comment.body.clone(),
            mentions: comment.mentions.clone(),
            from_user: true,
            created_at: comment.created_at,
        })
        .await
        .unwrap();

        let comments = board.list_comments(&issue.id, None, None).await.unwrap();
        assert_eq!(comments.len(), 1);
        assert_eq!(comments[0].body, "Only once please");
        assert!(channel.issue_thread_id(&issue.id).is_none(), "must not create hidden issue thread channel");

        // Idempotent replay with same send_key keeps exactly 1 comment and zero hidden threads.
        let (replayed, inserted_again) = board
            .create_comment_with_status(
                Caller::User,
                &IssueCommentCreateInput {
                    id: issue.id.clone(),
                    text: "Only once please".into(),
                    send_key: Some("only-once".into()),
                    attachments: None,
                },
            )
            .await
            .unwrap();
        assert!(!inserted_again);
        assert_eq!(replayed.id, comment.id);
        assert_eq!(board.list_comments(&issue.id, None, None).await.unwrap().len(), 1);
        assert!(channel.issue_thread_id(&issue.id).is_none());

        ic.close().await;
        board.close().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }

    #[tokio::test]
    async fn session_report_comment_persists_idempotently_without_hidden_channel() {
        let dir = tempfile::tempdir().unwrap();
        let (ctx, board, channel, ic) = test_issue_chat(dir.path()).await;

        let issue = board
            .create(crate::issue::NewIssue {
                title: "Standalone report comment".into(),
                ..Default::default()
            })
            .await
            .unwrap();
        let first = board
            .record_session_comment(
                &issue.id,
                ActorRef::Agent { id: "coder".into() },
                "Finished implementation",
                Some("report:run-1".into()),
            )
            .await
            .unwrap()
            .expect("comment inserted");
        let second = board
            .record_session_comment(
                &issue.id,
                ActorRef::Agent { id: "coder".into() },
                "Finished implementation",
                Some("report:run-1".into()),
            )
            .await
            .unwrap()
            .expect("idempotent replay returns existing comment");
        assert_eq!(first.id, second.id);
        assert_eq!(board.list_comments(&issue.id, None, None).await.unwrap().len(), 1);
        assert!(channel.issue_thread_id(&issue.id).is_none());

        ic.close().await;
        board.close().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }

    #[test]
    fn extract_at_issue_refs_parses_explicit_at_hash_tokens_only() {
        assert_eq!(extract_at_issue_refs("@#381 帮我重构"), vec!["#381"]);
        assert_eq!(extract_at_issue_refs("先看 @#12 再看 @#34，重复 @#12"), vec!["#12", "#34"]);
        assert!(extract_at_issue_refs("顺便提一下 #381 的背景").is_empty());
        assert!(extract_at_issue_refs("@#0 `@#99` ```\n@#88\n``` email@#77").is_empty());
    }

    #[tokio::test]
    async fn chat_at_issue_dispatch_records_idempotent_comment_and_skips_plain_chat() {
        let dir = tempfile::tempdir().unwrap();
        let (ctx, board, channel, ic) = test_issue_chat(dir.path()).await;

        let issue = board
            .create(crate::issue::NewIssue {
                title: "Dispatch via chat @#1".into(),
                ..Default::default()
            })
            .await
            .unwrap();
        let ch = channel.default_channel();

        // Plain DM without @#number returns None so normal direct chat continues.
        assert_eq!(ic.dispatch_from_chat("claude", &ch, "m-plain", "聊聊 #1 的想法").await, None);
        assert!(board.list_comments(&issue.id, None, None).await.unwrap().is_empty());

        // Explicit @#1 records a cross-reference comment on #1 and returns dispatched issue numbers.
        assert_eq!(
            ic.dispatch_from_chat("claude", &ch, "m-dispatch-1", "@#1 帮我处理这个工单").await,
            Some(vec![issue.number])
        );
        let comments = board.list_comments(&issue.id, None, None).await.unwrap();
        assert_eq!(comments.len(), 1);
        assert_eq!(comments[0].body, "@claude @#1 帮我处理这个工单");

        // Replaying the same chat message_id is idempotent on `chat:<message_id>`.
        assert_eq!(
            ic.dispatch_from_chat("claude", &ch, "m-dispatch-1", "@#1 帮我处理这个工单").await,
            Some(vec![issue.number])
        );
        assert_eq!(board.list_comments(&issue.id, None, None).await.unwrap().len(), 1);

        // Moving Backlog -> Todo is pure status tracking (Move::Track) with zero implicit session spawn.
        let mv = board.move_to(&issue.id, vibevalley_protocol::IssueStatus::Todo, None).await.unwrap();
        assert_eq!(mv, vibevalley_core::Move::Track);
        assert_eq!(board.get(&issue.id).await.unwrap().status, vibevalley_protocol::IssueStatus::Todo);
        assert!(board.get(&issue.id).await.unwrap().latest_session_id().is_none());

        ic.close().await;
        board.close().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }

    #[tokio::test]
    async fn agent_authored_comment_mention_does_not_trigger_auto_dispatch_loop() {
        let dir = tempfile::tempdir().unwrap();
        let (ctx, board, _channel, ic) = test_issue_chat(dir.path()).await;
        let issue = board
            .create(crate::issue::NewIssue {
                title: "Anti-loop guard #358".into(),
                ..Default::default()
            })
            .await
            .unwrap();

        let ev = OutboxIssueCommented {
            issue_id: issue.id.clone(),
            comment_id: "ic_agent_loop".into(),
            author: ActorRef::Agent { id: "agent-a".into() },
            body: "@agent:agent-b 请接手".into(),
            mentions: vec![ActorRef::Agent { id: "agent-b".into() }],
            from_user: false,
            created_at: ctx.now(),
        };
        ic.handle_commented(&ev).await.unwrap();

        let fresh = board.get(&issue.id).await.unwrap();
        assert!(fresh.assigned_agent().is_none(), "agent-authored @mention must never auto-dispatch");
        assert!(fresh.latest_session_id().is_none());
        assert!(ctx.service.issue.list_activities(&issue.id).await.unwrap().is_empty());

        ic.close().await;
        board.close().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }
}
