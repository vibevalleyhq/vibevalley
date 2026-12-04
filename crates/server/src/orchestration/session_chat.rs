//! Direct-talk session channel bridge (`orchestration::session_chat`):
//! connects [`Board`] / [`crate::agent::runtime::SessionEngine`] with
//! [`crate::channel::Chat`] for session seating, direct-talk reports,
//! message-removal mailbox withdrawals, and direct-channel delivery handled by
//! [`super::delivery::DeliveryRouter`].

use std::sync::Arc;

use vibevalley_i18n::t;
use vibevalley_kit::broadcast::subscribe;
use vibevalley_kit::schedule::ScheduledHandle;
use vibevalley_kit::sync::CancellationToken;
use vibevalley_kit::sync::Mutex;
use vibevalley_protocol::{ChannelType, MessageKind, Outcome, Session};

use super::issue_chat::{CHAT_CLOSE_GRACE, IssueChat, REPORT_MAX, view_context_of};
use crate::channel::{Chat, Committed, Meta, Note, Noticing, QueuedDelivery, Seat, agent_seat_id};
use crate::context::Context;
use crate::context::text::{format_note_view_context, head};
use crate::issue::Board;
use crate::agent::runtime::{MailboxSource, MailboxStatus, OUTBOX_SESSION_REPORTED, OutboxSessionReported, Runtime, SessionLifecycleEvent};

/// Bridges session seating, direct-talk reports, and direct-channel talk onto [`Chat`].
pub struct SessionChat {
    board: Arc<Board>,
    runtime: Arc<Runtime>,
    channel: Arc<Chat>,
    issue_chat: Option<std::sync::Weak<IssueChat>>,
    cancel: CancellationToken,
    subscribers: Mutex<Vec<ScheduledHandle>>,
}

impl SessionChat {
    pub fn start(ctx: Arc<Context>, board: Arc<Board>, runtime: Arc<Runtime>, channel: Arc<Chat>, issue_chat: Option<Arc<IssueChat>>) -> Arc<Self> {
        let removals = channel.subscribe_removals();
        let cancel = ctx.task.child_token();
        let sc = Arc::new(Self {
            board: board.clone(),
            runtime: runtime.clone(),
            channel: channel.clone(),
            issue_chat: issue_chat.as_ref().map(Arc::downgrade),
            cancel,
            subscribers: Mutex::new(Vec::new()),
        });

        {
            let task = ctx.task.clone();
            let svc = ctx.service.clone();
            let b = board.clone();
            let c = channel.clone();
            let ic = issue_chat.as_ref().map(Arc::downgrade);
            channel.ensure_seated(move |who| {
                if c.home_of(who).is_some() {
                    return;
                }
                let who = who.to_string();
                let svc = svc.clone();
                let b = b.clone();
                let c = c.clone();
                let ic = ic.clone();
                task.spawn_named("session_chat.seat", async move {
                    let Some(session) = b.session(&who).await.filter(|x| x.is_board_worker() || x.is_direct_talker()) else {
                        return;
                    };
                    if svc.issue_for_session(&session.id).await.ok().flatten().is_some() {
                        if let Some(ic) = ic.as_ref().and_then(std::sync::Weak::upgrade) {
                            ic.ensure_session_seat(&session).await;
                        }
                    } else {
                        seat_direct_session(&c, &session).await;
                    }
                });
            });
        }

        {
            let ic = issue_chat.as_ref().map(Arc::downgrade);
            let sc_weak = Arc::downgrade(&sc);
            ctx.outbox.register(OUTBOX_SESSION_REPORTED, move |delivery| {
                let ic = ic.clone();
                let sc_weak = sc_weak.clone();
                async move {
                    let report: OutboxSessionReported = delivery.decode().map_err(|e| format!("invalid {OUTBOX_SESSION_REPORTED} payload: {e}"))?;
                    if let Some(ic) = ic.as_ref().and_then(std::sync::Weak::upgrade) {
                        ic.handle_report(&report).await.map_err(|e| e.to_string())?;
                    }
                    if let Some(sc) = sc_weak.upgrade() {
                        sc.handle_report(&report).await;
                    }
                    Ok::<(), String>(())
                }
            });
        }

        let w_rem = Arc::downgrade(&sc);
        let removals_sub = subscribe("session_chat.removals", removals)
            .cancel(sc.cancel.clone())
            .spawn_on(&ctx.task, move |message_id| {
                let w = w_rem.clone();
                async move {
                    let Some(sc) = w.upgrade() else { return false };
                    sc.withdraw_message_mailbox(&message_id).await;
                    true
                }
            });

        let w_start = Arc::downgrade(&sc);
        let w_lag = Arc::downgrade(&sc);
        let w_ev = Arc::downgrade(&sc);
        let session_events = runtime.session_engine().subscribe_events();
        let lifecycle_sub = subscribe("session_chat.lifecycle", session_events)
            .cancel(sc.cancel.clone())
            .on_start(move || async move {
                let Some(sc) = w_start.upgrade() else { return false };
                sc.sync_seats().await;
                true
            })
            .on_lag(move |_| {
                let w = w_lag.clone();
                async move {
                    let Some(sc) = w.upgrade() else { return false };
                    sc.sync_seats().await;
                    true
                }
            })
            .spawn_on(&ctx.task, move |ev| {
                let w = w_ev.clone();
                async move {
                    let Some(sc) = w.upgrade() else { return false };
                    match ev {
                        SessionLifecycleEvent::Changed(session) => {
                            if session.is_direct_talker() && sc.runtime.session_engine().session_issue_id(&session.id).await.is_none() {
                                seat_direct_session(&sc.channel, &session).await;
                            }
                        }
                        SessionLifecycleEvent::Left { id, .. } => {
                            if let Err(e) = sc.channel.leave(&id).await {
                                tracing::warn!(session_id = %id, error = %e.message, "session-chat leave failed");
                            }
                            sessions_left(&sc.board, &sc.channel).await;
                        }
                    }
                    true
                }
            });
        *sc.subscribers.lock() = vec![removals_sub, lifecycle_sub];

        sc
    }

    pub async fn close(&self) {
        self.cancel.cancel();
        let subs = std::mem::take(&mut *self.subscribers.lock());
        for sub in subs {
            sub.stop_timeout(CHAT_CLOSE_GRACE).await;
        }
    }

    async fn sync_seats(&self) {
        let sessions = self.board.sessions().await.unwrap_or_default();
        for h in sessions.iter().filter(|x| x.is_direct_talker()) {
            if self.runtime.session_engine().session_issue_id(&h.id).await.is_none() {
                seat_direct_session(&self.channel, h).await;
            }
        }
        sessions_left(&self.board, &self.channel).await;
    }

    async fn withdraw_message_mailbox(&self, message_id: &str) {
        if let Err(err) = self.runtime.session_engine().withdraw_mailbox_by_message(message_id).await {
            tracing::warn!(message_id, error = %err, "session_chat failed to withdraw removed message mailbox");
        }
    }

    pub(crate) async fn handle_report(&self, report: &OutboxSessionReported) {
        let s = match self.board.session(&report.id).await {
            Some(s) => s,
            None => match self.board.past_session(&report.id).await {
                Some(s) => s,
                None => return,
            },
        };
        if s.is_direct_talker() && self.runtime.session_engine().session_issue_id(&s.id).await.is_none() {
            post_talk_report(&self.channel, &s, report).await;
        }
    }

    /// Durably upserts a direct-talk `session_mailbox` entry immediately upon channel dispatch
    /// so deleting the message withdraws the pending mailbox item even while an earlier turn is
    /// blocked in `Runtime::open`.
    pub(crate) async fn pre_enqueue_direct_mailbox(&self, profile: &str, d: &QueuedDelivery, committed: Option<&Committed>) {
        let Some(c) = committed else { return };
        if c.row.deleted_at.is_some() {
            return;
        }
        let mail_key = direct_mail_key(profile, &d.message_id);
        let sessions = self.runtime.session_engine();
        let mailbox_owner = sessions
            .talker(profile, &d.channel_id)
            .await
            .map(|s| s.id)
            .unwrap_or_else(|| agent_seat_id(profile));
        if let Err(err) = sessions
            .enqueue_mailbox(&mailbox_owner, &mail_key, MailboxSource::ChannelDirect, Some(&d.message_id), &c.row.body)
            .await
        {
            tracing::warn!(delivery_id = d.id, mail_key = %mail_key, error = %err, "session_chat failed to pre-enqueue direct mailbox entry");
        }
    }

    /// Called by [`super::delivery::DeliveryRouter`]'s `AgentAdapter` for helper-profile DM deliveries.
    pub(crate) async fn deliver_direct(&self, profile: &str, d: QueuedDelivery, committed: Option<Arc<Committed>>) {
        let mail_key = direct_mail_key(profile, &d.message_id);
        let sessions = self.runtime.session_engine();
        let c = match committed {
            Some(c) => Some(c),
            None => match self.channel.committed_of(&d.message_id).await {
                Ok(found) => found.map(Arc::new),
                Err(err) => {
                    tracing::warn!(delivery_id = d.id, message_id = %d.message_id, error = %err, "session_chat failed to load committed direct message");
                    None
                }
            },
        };
        let Some(c) = c else {
            self.withdraw_direct(&mail_key, d.id).await;
            return;
        };
        if c.row.deleted_at.is_some() {
            self.withdraw_direct(&mail_key, d.id).await;
            return;
        }
        let mailbox_owner = sessions
            .talker(profile, &d.channel_id)
            .await
            .map(|s| s.id)
            .unwrap_or_else(|| agent_seat_id(profile));
        let mail_entry = match sessions
            .enqueue_mailbox(&mailbox_owner, &mail_key, MailboxSource::ChannelDirect, Some(&d.message_id), &c.row.body)
            .await
        {
            Ok(entry) => Some(entry),
            Err(err) => {
                tracing::warn!(delivery_id = d.id, mail_key = %mail_key, error = %err, "session_chat failed to upsert direct mailbox entry");
                None
            }
        };
        let claimed = sessions.claim_mailbox_by_key(&mail_key).await.unwrap_or(false);
        if !claimed
            && mail_entry
                .as_ref()
                .is_some_and(|e| matches!(e.status, MailboxStatus::Withdrawn | MailboxStatus::Done | MailboxStatus::Claimed))
        {
            return;
        }
        let settle_id = mail_entry.as_ref().map(|e| e.id);
        let words = match view_context_of(&c) {
            Some(vc) => format!("{}\n{}", format_note_view_context(&vc), c.row.body),
            None => c.row.body.clone(),
        };
        if let Some(ic) = self.issue_chat.as_ref().and_then(std::sync::Weak::upgrade)
            && ic.dispatch_from_chat(profile, &d.channel_id, &d.message_id, &words).await.is_some()
        {
            self.settle_direct(settle_id, d.id, true, None).await;
            return;
        }
        enum TalkOutcome {
            Ok(String),
            Err(String),
        }
        let outcome = match self.runtime.driver().profile_info(profile) {
            Some(a) if !a.enabled => TalkOutcome::Err(t("server.channel.profileDisabled", &[("name", a.name.into())])),
            _ => match sessions.talk(profile, &d.channel_id, &words).await {
                Ok(sid) => TalkOutcome::Ok(sid),
                Err(e) => TalkOutcome::Err(e.to_string()),
            },
        };
        let why = match outcome {
            TalkOutcome::Ok(sid) => {
                self.settle_direct(settle_id, d.id, true, Some(&sid)).await;
                return;
            }
            TalkOutcome::Err(why) => why,
        };
        self.settle_direct(settle_id, d.id, false, Some(&why)).await;
        self.channel
            .notice(Noticing {
                channel: d.channel_id,
                text: t("server.channel.talkFailed", &[("why", why.into())]),
                code: "talk_refused".into(),
                ..Noticing::default()
            })
            .await;
    }

    async fn withdraw_direct(&self, mail_key: &str, delivery_id: i64) {
        if let Err(err) = self.runtime.session_engine().withdraw_mailbox(mail_key).await {
            tracing::warn!(delivery_id, mail_key, error = %err, "session_chat failed to withdraw direct mailbox");
        }
        if let Err(err) = self.channel.withdraw_delivery(delivery_id).await {
            tracing::warn!(delivery_id, error = %err.message, "session_chat failed to withdraw direct delivery");
        }
    }

    async fn settle_direct(&self, settle_id: Option<i64>, delivery_id: i64, ok: bool, note: Option<&str>) {
        if let Some(id) = settle_id
            && let Err(err) = self.runtime.session_engine().settle_mailbox(id, ok, note).await
        {
            tracing::warn!(delivery_id, mailbox_id = id, ok, error = %err, "session_chat failed to settle direct mailbox");
        }
        if let Err(err) = self.channel.settle_delivery(delivery_id, ok).await {
            tracing::warn!(delivery_id, ok, error = %err.message, "session_chat failed to settle direct delivery");
        }
    }
}

fn direct_mail_key(agent_id: &str, message_id: &str) -> String {
    format!("direct:{agent_id}:{message_id}")
}

fn talk_channel_of_session(channel: &Chat, h: &Session) -> Option<String> {
    if !h.is_direct_talker() {
        return None;
    }
    let place = channel.place(h.channel_id()?)?;
    if place.r#type == ChannelType::Direct {
        let profile = h.profile_id()?;
        return (place.peer == Some(agent_seat_id(profile))).then_some(place.id);
    }
    Some(place.id)
}

async fn seat_direct_session(channel: &Chat, h: &Session) {
    let Some(target) = talk_channel_of_session(channel, h) else { return };
    if let Err(e) = channel
        .seat(&Seat {
            id: h.id.clone(),
            name: h.name.clone(),
            agent: h.profile.clone(),
            home: Some(target.clone()),
        })
        .await
    {
        tracing::warn!(session_id = %h.id, error = %e.message, "session-chat seat failed");
        return;
    }
    if !channel.members_of(&target).contains(&h.id)
        && let Err(e) = channel.add_follower(&target, &h.id).await
    {
        tracing::warn!(session_id = %h.id, error = %e.message, "session-chat add follower failed");
    }
}

async fn sessions_left(board: &Board, channel: &Chat) {
    let on: Vec<String> = board
        .sessions()
        .await
        .unwrap_or_default()
        .into_iter()
        .filter(|h| h.is_board_worker() || h.is_direct_talker())
        .map(|h| h.id)
        .collect();
    for p in channel.participants() {
        let Some(agent) = p.agent_id.as_deref() else { continue };
        if p.id == agent_seat_id(agent) || p.left_at.is_some() || on.contains(&p.id) {
            continue;
        }
        if let Err(e) = channel.leave(&p.id).await {
            tracing::warn!(participant_id = %p.id, error = %e.message, "session-chat leave failed");
        }
    }
}

async fn post_talk_report(channel: &Chat, h: &Session, f: &OutboxSessionReported) {
    if f.outcome == Outcome::Interrupted {
        return;
    }
    let Some(target) = channel.home_of(&h.id).or_else(|| talk_channel_of_session(channel, h)) else {
        return;
    };
    let note = Note {
        channel: target,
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
    };
    if let Err(e) = channel.note_once(note, f.run.as_ref().map(|id| format!("report:{id}"))).await {
        tracing::warn!(session_id = %h.id, error = %e.message, "session-chat talk report failed");
    }
}
