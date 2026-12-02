//! Issue channel bridge (`issue/chat`):
//! connects [`Board`] / [`crate::runtime::SessionEngine`] directly with
//! [`crate::channel::Chat`], subscribing to issue session lifecycle events,
//! durable [`crate::context::Outbox`] reports, and handling issue/session
//! deliveries routed by [`super::delivery::DeliveryRouter`].

use std::collections::HashMap;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::Duration;

use tokio::sync::oneshot;
use vibevalley_i18n::t;
use vibevalley_kit::broadcast::subscribe;
use vibevalley_kit::schedule::ScheduledHandle;
use vibevalley_kit::sync::CancellationToken;
use vibevalley_kit::sync::Mutex;
use vibevalley_protocol::{ApiError, Applied, BizCode, ChannelType, MessageKind, NoteViewContext, NoticeLevel, Outcome, ParticipantId, Session, SubjectKind};

use crate::channel::{Chat, Committed, Meta, Note, Noticing, QueuedDelivery, Saying, Seat, ThreadSubject, meta_of};
use crate::context::Context;
use crate::context::error::{LookIn, missing, refused};
use crate::context::text::{format_note_view_context, head};
use crate::issue::Board;
use crate::runtime::{OUTBOX_SESSION_REPORTED, OutboxSessionReported, Runtime, SessionLifecycleEvent};

const HANDED_EMOJI: &str = "👀";
pub(super) const REPORT_MAX: usize = 1500;
const COMMENT_DELIVERY_TIMEOUT: Duration = Duration::from_secs(10);
pub(super) const CHAT_CLOSE_GRACE: Duration = Duration::from_secs(5);

fn warn(what: &str, e: &ApiError) {
    eprintln!("vibevalley-server: issue-chat: {what}: {}", e.message);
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
    let from = if c.row.sender_kind == "agent" && c.row.sender_agent.is_some() {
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

type DeliveryWaiter = (u64, oneshot::Sender<()>);

/// Bridges session lifecycle events, durable outbox reports, and issue-thread
/// deliveries onto [`Board::tell_message_async`].
pub struct IssueChat {
    ctx: Arc<Context>,
    board: Arc<Board>,
    runtime: Arc<Runtime>,
    channel: Arc<Chat>,
    opening: tokio::sync::Mutex<()>,
    cancel: CancellationToken,
    coordinator: Mutex<Option<ScheduledHandle>>,
    next_waiter_id: AtomicU64,
    delivery_waiters: Mutex<HashMap<String, Vec<DeliveryWaiter>>>,
}

impl IssueChat {
    pub fn start(ctx: Arc<Context>, board: Arc<Board>, runtime: Arc<Runtime>, channel: Arc<Chat>) -> Arc<Self> {
        let cancel = ctx.task.child_token();
        let ic = Arc::new(Self {
            ctx: ctx.clone(),
            board: board.clone(),
            runtime: runtime.clone(),
            channel,
            opening: tokio::sync::Mutex::new(()),
            cancel,
            coordinator: Mutex::new(None),
            next_waiter_id: AtomicU64::new(1),
            delivery_waiters: Mutex::new(HashMap::new()),
        });
        board.set_thread_port(Arc::downgrade(&ic) as std::sync::Weak<dyn crate::issue::IssueThreadPort>);

        let w = Arc::downgrade(&ic);
        ctx.outbox.register(OUTBOX_SESSION_REPORTED, move |delivery| {
            let w = w.clone();
            async move {
                let Some(ic) = w.upgrade() else { return Ok::<(), String>(()) };
                let report: OutboxSessionReported = delivery.decode().map_err(|e| format!("invalid {OUTBOX_SESSION_REPORTED} payload: {e}"))?;
                ic.handle_report_async(&report).await.map_err(|e| e.to_string())
            }
        });

        let w_start = Arc::downgrade(&ic);
        let w_lag = Arc::downgrade(&ic);
        let w_item = Arc::downgrade(&ic);
        let session_events = runtime.session_engine().subscribe_events();
        let coordinator = subscribe("issue_chat.coordinator", session_events)
            .cancel(ic.cancel.clone())
            .on_start(move || async move {
                let Some(ic) = w_start.upgrade() else { return false };
                ic.open_threads().await;
                true
            })
            .on_lag(move |_| {
                let w = w_lag.clone();
                async move {
                    let Some(ic) = w.upgrade() else { return false };
                    ic.open_threads().await;
                    true
                }
            })
            .spawn_on(&ctx.task, move |ev| {
                let w = w_item.clone();
                async move {
                    let Some(ic) = w.upgrade() else { return false };
                    if let SessionLifecycleEvent::Changed(session) = ev {
                        ic.ensure_session_thread_async(&session).await;
                    }
                    true
                }
            });
        *ic.coordinator.lock() = Some(coordinator);

        ic
    }

    pub async fn close_async(&self) {
        self.cancel.cancel();
        self.delivery_waiters.lock().clear();
        let coordinator = self.coordinator.lock().take();
        if let Some(handle) = coordinator {
            handle.stop_timeout(CHAT_CLOSE_GRACE).await;
        }
    }

    /// `issue.comment.create`: router handler returning the current sequence number.
    pub(crate) async fn comment_endpoint_async(&self, issue: &str, text: &str, send_key: Option<&str>) -> Result<Applied, ApiError> {
        self.comment_async(issue, text, send_key.unwrap_or("")).await?;
        Ok(Applied { seq: self.board.seq() })
    }

    /// `issue.comment.create`: writes the user's words into the issue's thread
    /// and awaits its issue-lane delivery without blocking a worker thread so
    /// `BoardSlice` reflects the accepted comment (e.g. leaving `Asking`).
    pub async fn comment_async(&self, issue: &str, text: &str, send_key: &str) -> Result<(), ApiError> {
        let item = self
            .board
            .issue_async(issue)
            .await
            .ok()
            .flatten()
            .ok_or_else(|| missing(t("server.issue.notFound", &[("id", issue.into())]), LookIn::Issue))?;
        if item.status.is_closed() {
            return Err(refused(BizCode::IssueRefused, t("server.issue.closedReopen", &[])));
        }
        if text.trim().is_empty() {
            return Err(refused(BizCode::IssueRefused, t("server.issue.wordsRequired", &[])));
        }
        let channel = match item.latest_session_id() {
            Some(sid) => self.board.session_async(sid).await.and_then(|x| x.channel_id().map(str::to_string)),
            None => None,
        };
        let thread = self.channel.issue_thread_async(&item.id, &item.title, channel.as_deref()).await?;
        let (msg, _) = self
            .channel
            .say_async(Saying {
                text: text.to_string(),
                channel: Some(thread),
                send_key: send_key.to_string(),
                ..Saying::default()
            })
            .await?;
        self.await_comment_delivery(&item.id, &msg.id).await;
        Ok(())
    }

    async fn await_comment_delivery(&self, issue_id: &str, message_id: &str) {
        self.await_comment_delivery_for(issue_id, message_id, COMMENT_DELIVERY_TIMEOUT).await;
    }

    fn register_delivery_waiter(&self, message_id: &str) -> Option<(u64, oneshot::Receiver<()>)> {
        if self.cancel.is_cancelled() {
            return None;
        }
        let waiter_id = self.next_waiter_id.fetch_add(1, Ordering::Relaxed);
        let (tx, rx) = oneshot::channel();
        let mut waiters = self.delivery_waiters.lock();
        if self.cancel.is_cancelled() {
            return None;
        }
        waiters.entry(message_id.to_string()).or_default().push((waiter_id, tx));
        Some((waiter_id, rx))
    }

    async fn wait_for_delivery_signal(&self, issue_id: &str, message_id: &str, waiter_id: u64, rx: oneshot::Receiver<()>, timeout: Duration) -> bool {
        let cancel = self.cancel.clone();
        tokio::select! {
            biased;
            _ = cancel.cancelled() => {
                self.remove_waiter(message_id, waiter_id);
                true
            }
            res = vibevalley_kit::task::timeout(timeout, rx) => match res {
                Ok(Ok(())) | Ok(Err(_)) => true,
                Err(_) => {
                    self.remove_waiter(message_id, waiter_id);
                    tracing::warn!(
                        issue_id,
                        message_id,
                        timeout_ms = timeout.as_millis() as u64,
                        "issue-chat timed out waiting for comment delivery"
                    );
                    false
                }
            }
        }
    }

    async fn await_comment_delivery_for(&self, issue_id: &str, message_id: &str, timeout: Duration) -> bool {
        let Some((waiter_id, rx)) = self.register_delivery_waiter(message_id) else {
            return true;
        };
        // Check DB outside `delivery_waiters` lock so DB I/O never stalls settling lanes.
        let pending = self
            .channel
            .pending_deliveries_all_async()
            .await
            .map(|rows| {
                rows.iter()
                    .any(|d| d.message_id == message_id && matches!(&d.recipient, ParticipantId::Session(_)))
            })
            .unwrap_or(false);
        if !pending {
            self.remove_waiter(message_id, waiter_id);
            return true;
        }
        self.wait_for_delivery_signal(issue_id, message_id, waiter_id, rx, timeout).await
    }

    fn remove_waiter(&self, message_id: &str, waiter_id: u64) {
        let mut waiters = self.delivery_waiters.lock();
        if let Some(list) = waiters.get_mut(message_id) {
            list.retain(|(id, _)| *id != waiter_id);
            if list.is_empty() {
                waiters.remove(message_id);
            }
        }
    }

    fn notify_delivery_settled(&self, message_id: &str) {
        if let Some(waiters) = self.delivery_waiters.lock().remove(message_id) {
            for (_, tx) in waiters {
                let _ = tx.send(());
            }
        }
    }

    /// Ensures an issue session has its thread opened and seat recorded.
    pub async fn ensure_session_thread_async(&self, h: &Session) {
        if !h.is_board_worker() || self.session_issue(&h.id).await.is_none() {
            return;
        }
        let _guard = self.opening.lock().await;
        if self.channel.home_of(&h.id).is_none()
            && let Err(e) = self.open_thread_locked(h).await
        {
            warn(&format!("{}'s thread", h.id), &e);
        }
    }

    pub(crate) async fn handle_report_async(&self, report: &OutboxSessionReported) -> Result<(), ApiError> {
        let s = match self.board.session_async(&report.id).await {
            Some(s) => s,
            None => match self.board.past_session_async(&report.id).await {
                Some(s) => s,
                None => return Ok(()),
            },
        };
        if !(s.is_board_worker() || s.is_readonly_issue_helper()) || self.ctx.service.issue_for_session(&s.id).await.ok().flatten().is_none() {
            return Ok(());
        }
        if let Err(e) = self.post_report(&s, report).await {
            warn("the report", &e);
            return Err(e);
        }
        Ok(())
    }

    /// Parses `@<agent>` discussion mentions and dispatches readonly collaborator sessions.
    /// Returns `None` if no collaborators matched, `Some(true)` if handled without waking
    /// the primary worker, or `Some(false)` if collaborators were dispatched alongside primary delivery.
    async fn dispatch_mentioned_collaborators(&self, issue_id: &str, c: &Committed, primary_session_id: Option<&str>) -> Option<bool> {
        if matches!(c.row.kind.as_str(), "report" | "dispatch" | "notice") {
            return None;
        }
        let tokens = crate::channel::words::extract_at_tokens(&c.row.body);
        if tokens.is_empty() {
            return None;
        }
        let issue = self.board.issue_async(issue_id).await.ok().flatten();
        let primary_agent = issue.as_ref().and_then(|i| i.assigned_agent()).map(str::to_string);
        let driver = self.runtime.driver();
        let mut collaborators = Vec::new();
        let mut explicit_primary_wake = false;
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
            if let Some(agent) = driver.resolve_mention_agent(tok) {
                if primary_session_id.is_some() && primary_agent.as_deref() == Some(agent.id.as_str()) {
                    explicit_primary_wake = true;
                } else if !collaborators.iter().any(|existing: &String| existing == &agent.id) {
                    collaborators.push(agent.id);
                }
            }
        }
        if collaborators.is_empty() {
            return None;
        }
        let mut all_ok = true;
        for agent_id in &collaborators {
            if let Err(e) = super::issue_execution::dispatch_collaborator(&self.board, &self.runtime, issue_id, agent_id, &c.row.body, &c.row.id).await {
                all_ok = false;
                self.ctx.live.publish_notice(self.ctx.now(), NoticeLevel::Warn, e.to_string());
            }
        }
        Some(all_ok && !explicit_primary_wake)
    }

    async fn issue_sessions(&self) -> Vec<Session> {
        let issues = self.board.issues_async().await.unwrap_or_default();
        self.board
            .sessions_async()
            .await
            .unwrap_or_default()
            .into_iter()
            .filter(|x| x.is_board_worker() && vibevalley_protocol::session_issue_id(&issues, &x.id).is_some())
            .collect()
    }

    async fn on_issue(&self, issue: &str) -> Option<Session> {
        if let Ok(Some(item)) = self.board.issue_async(issue).await
            && let Some(id) = item.latest_session_id()
            && let Some(session) = self.board.session_async(id).await
            && !session.is_readonly_issue_helper()
        {
            return Some(session);
        }
        let issues = self.board.issues_async().await.unwrap_or_default();
        self.board
            .sessions_async()
            .await
            .unwrap_or_default()
            .into_iter()
            .filter(|h| h.is_board_worker() && vibevalley_protocol::session_issue_id(&issues, &h.id) == Some(issue) && !h.is_readonly_issue_helper())
            .max_by_key(|h| h.hired_at)
    }

    pub(crate) async fn session_issue(&self, session_id: &str) -> Option<String> {
        let s = self.board.session_async(session_id).await?;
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

    async fn open_threads(&self) {
        let _guard = self.opening.lock().await;
        for h in self.issue_sessions().await {
            if let Err(e) = self.open_thread_locked(&h).await {
                warn(&format!("{}'s thread", h.id), &e);
            }
        }
    }

    async fn open_thread_locked(&self, h: &Session) -> Result<(), ApiError> {
        let Some(issue_item) = self.ctx.service.issue_for_session(&h.id).await.ok().flatten() else {
            return Ok(());
        };
        let issue = &issue_item.id;
        let refining = issue_item.refining.as_ref().is_some_and(|r| r.session == h.id);
        if let Some(thread) = self.channel.thread_about(SubjectKind::Issue, issue) {
            return self.handed_on(h, &thread, refining).await;
        }
        let channel = self.channel_of_session(h);
        let what = if refining {
            t("server.channel.dispatch.draft", &[])
        } else {
            head(&h.brief.split_whitespace().collect::<Vec<_>>().join(" "), 80)
        };
        let repo = h
            .repo_name()
            .map(|r| {
                std::path::Path::new(r)
                    .file_name()
                    .map(|n| n.to_string_lossy().into_owned())
                    .unwrap_or_else(|| r.to_string())
            })
            .unwrap_or_else(|| t("server.channel.dispatch.repo", &[]));
        let text = t(
            "server.channel.dispatch.sent",
            &[
                ("id", h.id.clone().into()),
                ("name", h.name.clone().into()),
                ("repo", repo.into()),
                ("what", what.into()),
            ],
        );
        self.channel
            .note_async(Note {
                channel: channel.clone(),
                from: self.channel.orchestrator_in(&channel),
                kind: MessageKind::Dispatch,
                text,
                meta: Meta {
                    session: Some(h.id.clone()),
                    ..Meta::default()
                },
                topic: Some(ThreadSubject {
                    kind: SubjectKind::Issue,
                    id: issue.to_string(),
                    owner: h.id.clone(),
                }),
                member: None,
                seat: Some(Seat {
                    id: h.id.clone(),
                    name: h.name.clone(),
                    agent: h.profile.clone(),
                    home: None,
                }),
            })
            .await?;
        Ok(())
    }

    async fn handed_on(&self, h: &Session, thread: &str, refining: bool) -> Result<(), ApiError> {
        self.channel
            .seat_async(&Seat {
                id: h.id.clone(),
                name: h.name.clone(),
                agent: h.profile.clone(),
                home: Some(thread.to_string()),
            })
            .await?;
        if self.channel.members_of(thread).contains(&h.id) {
            return Ok(());
        }
        let channel = self.channel_of_session(h);
        let latest = self.channel.latest_async(&channel).await?;
        self.channel.read_up_to_async(&h.id, &channel, latest).await?;
        let nth = self.channel.dispatch_count_async(thread).await? + 2;
        let text = if refining {
            t(
                "server.channel.dispatch.redraft",
                &[("id", h.id.clone().into()), ("name", h.name.clone().into())],
            )
        } else {
            t(
                "server.channel.dispatch.handedOn",
                &[("id", h.id.clone().into()), ("name", h.name.clone().into()), ("nth", nth.into())],
            )
        };
        self.channel
            .note_async(Note {
                channel: thread.to_string(),
                from: self.channel.orchestrator_in(thread),
                kind: MessageKind::Dispatch,
                text,
                meta: Meta {
                    session: Some(h.id.clone()),
                    ..Meta::default()
                },
                topic: None,
                member: Some(h.id.clone()),
                seat: None,
            })
            .await?;
        Ok(())
    }

    async fn deliver_report(&self, note: Note, run: Option<&str>) -> Result<(), ApiError> {
        self.channel.note_once_async(note, run.map(|id| format!("report:{id}"))).await?;
        Ok(())
    }

    async fn post_report(&self, h: &Session, f: &OutboxSessionReported) -> Result<(), ApiError> {
        let issue_item = self.ctx.service.issue_for_session(&h.id).await.ok().flatten();
        let refining = issue_item.as_ref().is_some_and(|i| i.refining.as_ref().is_some_and(|r| r.session == h.id));
        let issue_id = issue_item.as_ref().map(|i| i.id.as_str());
        if refining {
            let Some(thread) = issue_id.and_then(|i| self.channel.issue_thread_id(i)) else {
                return Ok(());
            };
            self.channel
                .notice_async(Noticing {
                    channel: thread,
                    text: f.summary.clone(),
                    code: "issue_refinement".into(),
                    ..Noticing::default()
                })
                .await;
            return Ok(());
        }
        if f.outcome == Outcome::Interrupted {
            return Ok(());
        }
        let Some(thread) = self.channel.home_of(&h.id).or_else(|| issue_id.and_then(|i| self.channel.issue_thread_id(i))) else {
            return Ok(());
        };
        if h.is_readonly_issue_helper() && self.channel.home_of(&h.id).is_none() {
            self.channel
                .seat_async(&Seat {
                    id: h.id.clone(),
                    name: h.name.clone(),
                    agent: h.profile.clone(),
                    home: None,
                })
                .await?;
        }
        self.deliver_report(
            Note {
                channel: thread,
                from: h.id.clone(),
                kind: MessageKind::Report,
                text: head(&f.summary, REPORT_MAX),
                meta: Meta {
                    outcome: Some(f.outcome),
                    spent: f.spent.clone(),
                    run: f.run.clone(),
                    ..Meta::default()
                },
                topic: None,
                member: None,
                seat: None,
            },
            f.run.as_deref(),
        )
        .await?;
        Ok(())
    }

    /// Called by [`super::delivery::DeliveryRouter`]'s `AgentAdapter` for issue-thread messages.
    pub(crate) async fn deliver_issue(&self, issue_id: &str, delivery: QueuedDelivery, committed: Option<Arc<Committed>>) {
        struct SettleGuard<'a> {
            chat: &'a IssueChat,
            message_id: String,
        }
        impl Drop for SettleGuard<'_> {
            fn drop(&mut self) {
                self.chat.notify_delivery_settled(&self.message_id);
            }
        }
        let _settle_guard = SettleGuard {
            chat: self,
            message_id: delivery.message_id.clone(),
        };

        let sessions = self.runtime.session_engine();
        let on = self.on_issue(issue_id).await.map(|s| s.id);
        let c = match committed {
            Some(c) => Some(c),
            None => match self.channel.committed_of_async(&delivery.message_id).await {
                Ok(found) => found.map(Arc::new),
                Err(err) => {
                    tracing::warn!(delivery_id = delivery.id, message_id = %delivery.message_id, error = %err, "issue.chat failed to load committed message");
                    None
                }
            },
        };
        let Some(c) = c else {
            let _ = sessions.withdraw_mailbox_by_message_async(&delivery.message_id).await;
            let _ = self.channel.withdraw_delivery_async(delivery.id).await;
            return;
        };

        if let Some(suppressed) = self.dispatch_mentioned_collaborators(issue_id, &c, on.as_deref()).await
            && suppressed
        {
            if let Err(err) = sessions.withdraw_mailbox_by_message_async(&delivery.message_id).await {
                tracing::warn!(delivery_id = delivery.id, message_id = %delivery.message_id, error = %err, "issue.chat failed to withdraw suppressed mailbox");
            }
            if let Err(err) = self.channel.settle_delivery_async(delivery.id, true).await {
                tracing::warn!(delivery_id = delivery.id, message_id = %delivery.message_id, error = %err, "issue.chat failed to settle suppressed delivery");
            }
            return;
        }
        let mut text = c.row.body.trim().to_string();
        if let Some(vc) = view_context_of(&c) {
            text = format!("{}\n{text}", format_note_view_context(&vc));
        }
        let mut earlier_ids: Vec<(i64, String)> = Vec::new();
        let mut earlier_lines: Vec<String> = Vec::new();
        if let Some(session_id) = on.as_deref() {
            let pending = self
                .channel
                .pending_deliveries_for_async(&ParticipantId::session(session_id), delivery.id)
                .await
                .unwrap_or_default();
            for d in pending {
                if d.id == delivery.id {
                    continue;
                }
                match self.channel.committed_of_async(&d.message_id).await {
                    Ok(Some(ec)) => {
                        earlier_lines.push(line_of(&self.channel, &ec));
                        earlier_ids.push((d.id, d.message_id));
                    }
                    Ok(None) => {
                        let _ = self.channel.withdraw_delivery_async(d.id).await;
                    }
                    Err(err) => {
                        tracing::warn!(delivery_id = d.id, message_id = %d.message_id, error = %err, "issue.chat failed to load earlier session delivery");
                    }
                }
            }
        }
        if !earlier_lines.is_empty() {
            text = format!("{text}\n\n{}", wake_input(&earlier_lines));
        }
        let from_user = c.row.sender_kind == "user";
        let tell_res = self.board.tell_thread_message(issue_id, &text, &delivery.message_id, from_user).await;
        match tell_res {
            Ok(()) => {
                if let Err(err) = self.channel.settle_delivery_async(delivery.id, true).await {
                    tracing::warn!(delivery_id = delivery.id, message_id = %delivery.message_id, error = %err, "issue.chat failed to settle issue delivery");
                }
                for (did, _) in &earlier_ids {
                    let _ = self.channel.settle_delivery_async(*did, true).await;
                }
                if let Some(session_id) = on.as_deref() {
                    for m in std::iter::once(delivery.message_id).chain(earlier_ids.into_iter().map(|(_, mid)| mid)) {
                        if let Err(e) = self.channel.react_async(&m, session_id, HANDED_EMOJI, true).await {
                            warn("👀", &e);
                        }
                    }
                }
            }
            Err(e) => {
                let _ = self.channel.settle_delivery_async(delivery.id, false).await;
                self.ctx.live.publish_notice(self.ctx.now(), NoticeLevel::Warn, e.to_string());
            }
        }
    }

    /// Called by [`super::delivery::DeliveryRouter`]'s `AgentAdapter` for live worker session wakes.
    pub(crate) async fn deliver_session(&self, session_id: &str, issue_id: &str, delivery: QueuedDelivery, committed: Option<Arc<Committed>>) {
        let sessions = self.runtime.session_engine();
        let pending = self
            .channel
            .pending_deliveries_for_async(&ParticipantId::session(session_id), delivery.id)
            .await
            .unwrap_or_default();
        let mut settled_ids: Vec<(i64, String)> = Vec::new();
        let mut lines: Vec<String> = Vec::new();
        let mut from_user = false;
        for d in pending {
            let loaded = if d.id == delivery.id {
                match committed.clone() {
                    Some(c) => Ok(Some(c)),
                    None => self.channel.committed_of_async(&d.message_id).await.map(|o| o.map(Arc::new)),
                }
            } else {
                self.channel.committed_of_async(&d.message_id).await.map(|o| o.map(Arc::new))
            };
            match loaded {
                Ok(Some(ec)) => {
                    if let Some(suppressed) = self.dispatch_mentioned_collaborators(issue_id, &ec, Some(session_id)).await
                        && suppressed
                    {
                        let _ = sessions.withdraw_mailbox_by_message_async(&d.message_id).await;
                        let _ = self.channel.settle_delivery_async(d.id, true).await;
                        continue;
                    }
                    if ec.row.sender_kind == "user" {
                        from_user = true;
                    }
                    lines.push(line_of(&self.channel, &ec));
                    settled_ids.push((d.id, d.message_id));
                }
                Ok(None) => {
                    let _ = self.channel.withdraw_delivery_async(d.id).await;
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
        let tell_res = self.board.tell_thread_message(issue_id, &body, &delivery.message_id, from_user).await;
        match tell_res {
            Ok(()) => {
                for (did, _) in &settled_ids {
                    let _ = self.channel.settle_delivery_async(*did, true).await;
                }
                for (_, mid) in settled_ids {
                    if let Err(e) = self.channel.react_async(&mid, session_id, HANDED_EMOJI, true).await {
                        warn("👀", &e);
                    }
                }
            }
            Err(e) => {
                let _ = self.channel.settle_delivery_async(delivery.id, false).await;
                self.ctx.live.publish_notice(self.ctx.now(), NoticeLevel::Warn, e.to_string());
            }
        }
    }
}

impl crate::issue::IssueThreadPort for IssueChat {
    fn record_pre_hire_words<'a>(
        &'a self,
        issue_id: &'a str,
        issue_title: &'a str,
        words: &'a str,
        send_key: Option<&'a str>,
    ) -> vibevalley_agent::durable::BoxFuture<'a, std::result::Result<(), String>> {
        Box::pin(async move {
            self.channel
                .record_pre_hire_words_async(issue_id, issue_title, words, send_key.map(str::to_owned))
                .await
                .map_err(|e| e.message)
        })
    }

    fn seat_worker_caught_up<'a>(&'a self, issue_id: &'a str, session_id: &'a str, upto: i64) -> vibevalley_agent::durable::BoxFuture<'a, ()> {
        Box::pin(async move {
            if let Some(thread_id) = self.channel.issue_thread_id(issue_id)
                && let Err(e) = self.channel.mark_read_as_async(&ParticipantId::session(session_id), &thread_id, upto).await
            {
                warn("seat_worker_caught_up", &e);
            }
        })
    }
}

#[cfg(test)]
mod tests {
    use std::time::{Duration, Instant};

    use super::*;
    use crate::context::{Http, LiveState, Outbox, StateFeed, TaskGroup};
    use crate::issue::BoardConfig;
    use crate::service::Service;
    use crate::storage::Storage;

    async fn test_issue_chat_async(dir: &std::path::Path) -> (Arc<Context>, Arc<Board>, Arc<Chat>, Arc<IssueChat>) {
        let service = Service::open(dir).await.unwrap();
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
        let storage = Storage::open_async(dir, ctx.clone()).await.unwrap();
        let channel = crate::channel::open_chat_async(ctx.clone(), storage, false).await.unwrap();
        let board = Board::open_standalone_async(ctx.clone(), Arc::new(vibevalley_oar::Registry::new()), BoardConfig::under(dir))
            .await
            .unwrap();
        let cancel = ctx.task.child_token();
        let ic = Arc::new(IssueChat {
            ctx: ctx.clone(),
            runtime: board.runtime().clone(),
            board: board.clone(),
            channel: channel.clone(),
            opening: tokio::sync::Mutex::new(()),
            cancel,
            coordinator: Mutex::new(None),
            next_waiter_id: AtomicU64::new(1),
            delivery_waiters: Mutex::new(HashMap::new()),
        });
        (ctx, board, channel, ic)
    }

    #[tokio::test]
    async fn await_comment_delivery_wakes_on_settle_and_fast_paths_when_settled() {
        let dir = tempfile::tempdir().unwrap();
        let (ctx, board, channel, ic) = test_issue_chat_async(dir.path()).await;
        let thread = channel.issue_thread_async("i-1", "test issue", None).await.unwrap();
        let (msg, _) = channel
            .say_async(Saying {
                channel: Some(thread),
                text: "please check".into(),
                send_key: "comment-wait-1".into(),
                ..Saying::default()
            })
            .await
            .unwrap();

        // 1. Active waiter wakes immediately when the lane settles the delivery.
        let waiter_ic = ic.clone();
        let msg_id = msg.id.clone();
        let waiter = vibevalley_kit::task::spawn(async move { waiter_ic.await_comment_delivery_for("i-1", &msg_id, COMMENT_DELIVERY_TIMEOUT).await });
        while !ic.delivery_waiters.lock().contains_key(&msg.id) {
            assert!(!waiter.is_finished(), "waiter exited before settlement while delivery was pending");
            tokio::task::yield_now().await;
        }
        ic.notify_delivery_settled(&msg.id);
        assert!(waiter.await.unwrap(), "notify_delivery_settled must wake active waiter");
        assert!(ic.delivery_waiters.lock().is_empty());

        // 2. Already-settled delivery in DB returns immediately without leaving a waiter.
        let pending = channel.pending_deliveries_all_async().await.unwrap();
        assert!(!pending.is_empty());
        for d in pending {
            channel.settle_delivery_async(d.id, true).await.unwrap();
        }
        assert!(ic.await_comment_delivery_for("i-1", &msg.id, COMMENT_DELIVERY_TIMEOUT).await);
        assert!(ic.delivery_waiters.lock().is_empty());

        ic.close_async().await;
        board.close_async().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }

    #[tokio::test]
    async fn await_comment_delivery_obeys_virtual_timeout_and_cleans_waiter() {
        let dir = tempfile::tempdir().unwrap();
        let (ctx, board, _channel, ic) = test_issue_chat_async(dir.path()).await;

        tokio::time::pause();
        let (waiter_id, rx) = ic.register_delivery_waiter("m-stuck").expect("waiter registered");
        let wall_start = Instant::now();
        let waiter_ic = ic.clone();
        let waiter = vibevalley_kit::task::spawn(async move {
            waiter_ic
                .wait_for_delivery_signal("i-1", "m-stuck", waiter_id, rx, COMMENT_DELIVERY_TIMEOUT)
                .await
        });

        tokio::task::yield_now().await;
        tokio::time::advance(COMMENT_DELIVERY_TIMEOUT - Duration::from_millis(1)).await;
        tokio::task::yield_now().await;
        assert!(!waiter.is_finished(), "waiter must not time out before full 10s budget");

        tokio::time::advance(Duration::from_millis(1)).await;
        let settled = waiter.await.unwrap();
        assert!(!settled, "unsettled pending delivery must time out");
        assert!(
            wall_start.elapsed() < Duration::from_secs(1),
            "10s virtual timeout must complete instantaneously, took {:?}",
            wall_start.elapsed()
        );
        assert!(
            !ic.delivery_waiters.lock().contains_key("m-stuck"),
            "timed-out waiter must be cleaned up from delivery_waiters"
        );
        tokio::time::resume();

        ic.close_async().await;
        board.close_async().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }

    #[tokio::test]
    async fn regression_issue_comment_does_not_duplicate_in_thread_without_session() {
        let dir = tempfile::tempdir().unwrap();
        let (ctx, board, channel, ic) = test_issue_chat_async(dir.path()).await;

        let issue = board
            .create_async(crate::issue::NewIssue {
                title: "Duplicate comment check".into(),
                ..Default::default()
            })
            .await
            .unwrap();
        let thread = channel.issue_thread_async(&issue.id, &issue.title, None).await.unwrap();
        let (msg, _) = channel
            .say_async(Saying {
                text: "Only once please".into(),
                channel: Some(thread.clone()),
                ..Saying::default()
            })
            .await
            .unwrap();

        let pending = channel.pending_deliveries_all_async().await.unwrap();
        let delivery = pending.into_iter().find(|d| d.message_id == msg.id).expect("issue delivery queued");
        ic.deliver_issue(&issue.id, delivery, None).await;

        let messages = channel.issue_messages_async(&issue.id).await.unwrap();
        let matching: Vec<_> = messages.iter().filter(|m| m.text == "Only once please").collect();
        assert_eq!(matching.len(), 1, "comment must appear exactly once, got {}", matching.len());

        ic.close_async().await;
        board.close_async().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }
}
