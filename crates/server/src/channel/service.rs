use std::collections::HashMap;
use std::sync::{Arc, Weak};

use tokio::sync::{Mutex as AsyncMutex, MutexGuard as AsyncMutexGuard, broadcast};
use v_core::broadcast::Broadcaster;
use v_core::sync::RwLock;
use v_core::sync::{Snapshot, SnapshotGuard};
use vibevalley_core::SliceMask;
use vibevalley_core::error::{LookIn, internal, missing};
use vibevalley_core::i18n::t;
use vibevalley_core::links::extract_markdown_links;
use vibevalley_protocol::{
    ActorKind, ApiError, ChatMessage, DEFAULT_ORCHESTRATOR, Embed, EntityKind, EntityRef, MessageKind, NoteLinkRef, Notify, ParticipantId, RelationKind,
    SubjectKind, UserMention,
};

use super::dispatch;
use super::model::{ChatModel, Inner, WriteTx};
use super::types::{
    CHANNEL_EVENT_CAPACITY, ChannelDispatched, ChannelEvent, ChannelMessageEvent, FIRST_CHANNEL, HeldBy, KEEP_CHANNELS, Noticing, QueuedDelivery, Reach,
    ThreadSubject, Write, Written, local_user_id, meta_of, meta_text, new_id, refused, to_message,
};
use super::words::{self, ChatTarget};
use crate::context::{AsyncRequestKeys, Context};
use crate::service::channel::ChannelService;
use crate::storage::Storage;
use vibevalley_store_sql::store_types::{MsgRow, NewDelivery, NewMessage, ParticipantRow};

type Seater = Arc<dyn Fn(&str) + Send + Sync>;

/// Shared channel + `@user` mention projection bundle returned by [`Chat::projection_chat_bundle`].
#[derive(Debug, Default)]
pub struct ChatProjectionBundle {
    pub channels: Option<Vec<vibevalley_protocol::Channel>>,
    pub user_mentions: Option<Vec<UserMention>>,
}

/// The chat domain service.
pub struct Chat {
    pub(super) ctx: Arc<Context>,
    pub(super) storage: Arc<Storage>,
    /// Lock-free atomic snapshot of the committed in-memory [`ChatModel`],
    /// used by read-only queries alongside [`ChannelService`]
    /// without contending on `inner`.
    pub(super) snapshot: Arc<Snapshot<ChatModel>>,
    /// Write-side async lock serializing transactions and protecting `reach` and `last_read`.
    inner: AsyncMutex<Inner>,
    /// Highest message number broadcast per channel so slice projections never outrun live events;
    /// updated out-of-band without cloning or republishing [`ChatModel`].
    published_last: RwLock<HashMap<String, i64>>,
    /// Idempotency gate for `channel.thread.create` (`request_key`).
    pub(super) thread_keys: AsyncRequestKeys<String>,
    me: Weak<Chat>,
    pub(super) events: Broadcaster<ChannelEvent>,
    pub(super) removals: Broadcaster<String>,
    message_events: Broadcaster<ChannelMessageEvent>,
    pub(super) dispatches: Broadcaster<ChannelDispatched>,
    pub(super) seaters: RwLock<Vec<Seater>>,
    /// Link previews are read off the web; tests turn it off.
    embeds: bool,
}

impl Chat {
    #[inline]
    pub(super) fn db(&self) -> &ChannelService {
        &self.ctx.service.channel
    }

    /// Opens the chat service on [`Context`] and [`Storage`]: ensures `user:self`, `system`,
    /// the default orchestrator, and `#general` exist, then loads [`ChatModel`].
    pub async fn open(ctx: Arc<Context>, storage: Arc<Storage>, embeds: bool) -> Result<Arc<Chat>, ApiError> {
        let at = ctx.now();
        let db = &ctx.service.channel;
        let local_user = local_user_id();
        for (id, kind, name) in [
            (local_user.as_str(), ActorKind::User, t("server.channel.name.user", &[])),
            ("system", ActorKind::System, "VibeValley".to_string()),
        ] {
            db.upsert_participant(&ParticipantRow::directory(id, kind, name, None, at)).await?;
        }
        db.add_participant(DEFAULT_ORCHESTRATOR, ActorKind::Agent, &t("server.channel.name.orchestrator", &[]), at)
            .await?;
        if db.default_id().await?.is_none() {
            let id = new_id();
            db.create_channel(&id, true, FIRST_CHANNEL, None, None, at).await?;
            db.add_member(&id, DEFAULT_ORCHESTRATOR, 0).await?;
        }
        let system_links = ctx.service.link.list_links_by_kind(RelationKind::PrimaryThread).await?;
        let mut model = ChatModel::default();
        model.load(db.all_channels().await?, db.participants().await?, system_links);
        let snapshot = Arc::new(Snapshot::new(model));
        let mut reach = Reach::default();
        for (channel_id, pid, woken_at) in db.recent_agent_wakes_since_user(512).await? {
            if pid.is_agent() {
                reach.woke(&format!("channel:{channel_id}"), &pid, woken_at);
            }
        }
        let thread_keys = AsyncRequestKeys::new(ctx.clock.clone());
        Ok(Arc::new_cyclic(|me| Chat {
            ctx,
            storage,
            snapshot: snapshot.clone(),
            inner: AsyncMutex::new(Inner {
                reach,
                last_read: HashMap::new(),
                snapshot,
            }),
            published_last: RwLock::default(),
            thread_keys,
            me: me.clone(),
            events: Broadcaster::new(CHANNEL_EVENT_CAPACITY),
            removals: Broadcaster::new(CHANNEL_EVENT_CAPACITY),
            message_events: Broadcaster::new(CHANNEL_EVENT_CAPACITY),
            dispatches: Broadcaster::new(CHANNEL_EVENT_CAPACITY),
            seaters: RwLock::default(),
            embeds,
        }))
    }

    pub fn subscribe_message_events(&self) -> broadcast::Receiver<ChannelMessageEvent> {
        self.message_events.subscribe()
    }

    /// Projects the channel list and/or active `@user` mentions once for a slice flush batch
    /// (`Board`, `Collab`, `Inbox`), sharing a single `user_mentions` lookup and batched SQL reads.
    pub async fn projection_chat_bundle(&self, need_channels: bool, need_mentions: bool) -> Result<ChatProjectionBundle, ApiError> {
        if !need_channels && !need_mentions {
            return Ok(ChatProjectionBundle::default());
        }
        let model = self.model();
        let db = self.db();
        let viewer = local_user_id();

        let recent = if need_channels {
            let mut rows = db.recent_channels(KEEP_CHANNELS).await?;
            rows.reverse();
            rows
        } else {
            Vec::new()
        };

        let fetch_mentions = need_mentions || recent.iter().any(|c| c.notify == Notify::Mentions);
        let raw_mentions = if fetch_mentions { Some(db.user_mentions(&viewer).await?) } else { None };

        let channels = if need_channels {
            let mut list = model.counted_batch(db, &recent, raw_mentions.as_deref()).await?;
            let published_last = self.published_last.read();
            for ch in &mut list {
                if let Some(&published) = published_last.get(&ch.id)
                    && ch.last_number.unwrap_or(0) > published
                {
                    ch.last_number = Some(published);
                }
            }
            Some(list)
        } else {
            None
        };

        let user_mentions = if need_mentions {
            Some(model.user_mentions_from_rows(raw_mentions.unwrap_or_default()))
        } else {
            None
        };

        Ok(ChatProjectionBundle { channels, user_mentions })
    }

    /// Projects committed channels snapshot for `SliceMask::BOARD` and diagnostics.
    pub async fn channels_snapshot(&self) -> Result<Vec<vibevalley_protocol::Channel>, ApiError> {
        Ok(self.projection_chat_bundle(true, false).await?.channels.unwrap_or_default())
    }

    /// Projects the channel list + user mentions bundle for `SliceMask::COLLAB` / `state.get`.
    pub async fn slice_chat(&self) -> Result<vibevalley_protocol::Chat, ApiError> {
        let bundle = self.projection_chat_bundle(true, true).await?;
        Ok(vibevalley_protocol::Chat {
            channels: bundle.channels.unwrap_or_default(),
            user_mentions: bundle.user_mentions.unwrap_or_default(),
        })
    }

    /// Projects active `@user` mentions for `SliceMask::INBOX` and `collab.chat`.
    pub async fn user_mentions_snapshot(&self) -> Result<Vec<UserMention>, ApiError> {
        self.user_mentions_for(&ParticipantId::local_user()).await
    }

    /// Projects active `@mention` inbox items for a specific human participant.
    pub async fn user_mentions_for(&self, viewer: &ParticipantId) -> Result<Vec<UserMention>, ApiError> {
        let model = self.model();
        let rows = self.db().user_mentions(&viewer.to_string()).await?;
        Ok(model.user_mentions_from_rows(rows))
    }

    pub(super) fn emit_event(&self, event: ChannelEvent) {
        match &event {
            ChannelEvent::Removed(m) => {
                self.removals.send(m.id.clone());
            }
            ChannelEvent::Edited(message) => {
                self.message_events.send(ChannelMessageEvent::Edited(message.clone()));
            }
            ChannelEvent::Posted(_) | ChannelEvent::Reacted(_) | ChannelEvent::Pinned(_) | ChannelEvent::UserRead { .. } => {}
        }
        self.events.send(event);
    }

    #[doc(hidden)]
    pub async fn locked(&self) -> AsyncMutexGuard<'_, Inner> {
        self.inner.lock().await
    }

    pub(super) fn model(&self) -> SnapshotGuard<ChatModel> {
        self.snapshot.load()
    }

    /// Marks `SliceMask::COLLAB` dirty after a channel mutation commits.
    pub(super) fn publish_channel(&self) {
        self.ctx.mark_dirty(SliceMask::COLLAB);
    }

    /// Marks `SliceMask::COLLAB | SliceMask::INBOX` dirty after user mention / read-cursor changes.
    pub(super) fn publish_user_mentions(&self) {
        self.ctx.mark_dirty(SliceMask::COLLAB | SliceMask::INBOX);
    }

    pub(super) fn note_published(&self, channel: &str, number: i64) {
        let mut map = self.published_last.write();
        let entry = map.entry(channel.to_string()).or_insert(0);
        *entry = (*entry).max(number);
    }

    pub(super) fn remove_published(&self, channel_ids: &[String]) {
        let mut map = self.published_last.write();
        for id in channel_ids {
            map.remove(id);
        }
    }

    fn publish_message(&self, inner: &Inner, row: &MsgRow, answers: Option<String>) {
        let thread = inner
            .model()
            .thread_topic(&row.channel_id)
            .and_then(|(k, id)| (k == SubjectKind::Issue).then_some(id));
        let message = to_message(row);
        let has_user_mention = message.mentions.iter().any(|m| ParticipantId::parse(m).is_some_and(|p| p.is_human()));
        self.message_events.send(ChannelMessageEvent::Posted {
            message,
            thread_issue_id: thread,
            answers,
        });
        self.note_published(&row.channel_id, row.number);
        let mask = if has_user_mention {
            SliceMask::COLLAB | SliceMask::INBOX
        } else {
            SliceMask::COLLAB
        };
        self.ctx.mark_dirty(mask);
    }

    /// `readThrough`: a read that moves the cursor; a human's is broadcast.
    pub(super) async fn read_through(&self, inner: &mut Inner, who: &str, channel: &str, upto: i64) -> Result<(), ApiError> {
        let at = self.ctx.now();
        let is_human = ParticipantId::parse(who).is_some_and(|p| p.is_human());
        {
            let mut wtx = WriteTx::begin(inner, &self.ctx).await?;
            wtx.set_read(who, channel, upto, at).await?;
            if is_human {
                let events = self.events.clone();
                let ch = channel.to_string();
                wtx.hooks.on_commit(move || {
                    events.send(ChannelEvent::UserRead { channel: ch, upto, at });
                });
            }
            wtx.commit().await?;
        }
        if is_human {
            self.publish_user_mentions();
        }
        Ok(())
    }

    /// Reads back the committed row after a message mutation and publishes its updated channel summary.
    pub(super) async fn finish_message_change(&self, row: &MsgRow) -> Result<ChatMessage, ApiError> {
        let updated = self.db().message_by_id(&row.id).await?;
        let message = to_message(updated.as_ref().unwrap_or(row));
        self.publish_channel();
        Ok(message)
    }

    pub(super) async fn answered(&self, channel: &str, number: Option<i64>) -> Result<(), ApiError> {
        if let Some(n) = number
            && self.db().message_by_number(channel, n).await?.is_none()
        {
            return Err(refused(t("server.channel.noMessage", &[("n", n.into())])));
        }
        Ok(())
    }

    /// `resolveTarget`: an address as `who` would mean it.
    pub(super) async fn resolve_target(&self, inner: &mut Inner, who: &str, target: &str) -> Result<(String, Option<String>), ApiError> {
        let model = inner.model();
        if target.trim().is_empty() {
            return Ok((model.home_of(who).unwrap_or_else(|| model.default_id()), None));
        }
        let parsed = words::parse_chat_target(target).ok_or_else(|| refused(t("server.channel.badTarget", &[("target", target.into())])))?;
        let root = match parsed {
            ChatTarget::Direct(peer) => {
                let direct = model
                    .direct_with(who, &peer)
                    .ok_or_else(|| refused(t("server.channel.noDirect", &[("target", target.trim().into())])))?;
                return Ok((direct.id, None));
            }
            ChatTarget::Channel(_) => None,
            ChatTarget::Thread(n) => Some(n),
        };
        let trimmed = target.trim();
        let text = trimmed.strip_prefix('#').unwrap_or(trimmed);
        let name = text.split(':').next().unwrap_or("");
        let mut channel = model.default_id();
        if !name.is_empty() {
            let found = model.channel_by_name(name).ok_or_else(|| {
                missing(
                    t("server.channel.noChannelNamed", &[("name", name.into()), ("tags", model.channel_tags().into())]),
                    LookIn::Channel,
                )
            })?;
            channel = found.id.clone();
        }
        let Some(root) = root else { return Ok((channel, None)) };
        let row = self
            .db()
            .message_by_number(&channel, root)
            .await?
            .ok_or_else(|| refused(t("server.channel.noMessage", &[("n", root.into())])))?;
        let talk = ThreadSubject {
            kind: SubjectKind::Talk,
            id: String::new(),
            owner: String::new(),
        };
        let thread = {
            let mut wtx = WriteTx::begin(inner, &self.ctx).await?;
            let id = wtx.thread_for(&row.id, row.number, &row.channel_id, &talk).await?;
            wtx.commit().await?;
            id
        };
        Ok((thread.clone(), Some(thread)))
    }

    /// `write`, under the lock: the message, its event, who it names and
    /// follows, the state told; the readers are told after the commit.
    pub(super) async fn write(&self, inner: &mut Inner, w: Write) -> Result<Written, ApiError> {
        let written = {
            let mut wtx = WriteTx::begin(inner, &self.ctx).await?;
            if let Some(key) = w.send_key.as_deref().filter(|k| !k.is_empty())
                && let Some(seen) = wtx.ch().message_by_send_key_in_tx(wtx.conn(), &w.from, key).await?
            {
                wtx.commit().await?;
                Written {
                    absent: vec![],
                    answers: None,
                    thread: String::new(),
                    again: true,
                    row: seen,
                    hop_limit_hit: false,
                }
            } else {
                let sender = wtx
                    .model
                    .participant(&w.from)
                    .cloned()
                    .ok_or_else(|| internal(format!("no participant {}", w.from)))?;
                let id = new_id();
                let (mentions, named) = wtx.prepare_mentions(&w.channel, w.kind, &w.text);
                let mut msg_meta = w.meta.clone().unwrap_or_default();
                if !mentions.is_empty() {
                    msg_meta.mentions = Some(mentions);
                }
                let system_code = msg_meta.code.as_deref().filter(|c| !c.is_empty()).map(str::to_owned);
                let meta = meta_text(Some(&msg_meta));
                let at = self.ctx.now();
                let send_key = w.send_key.clone().filter(|k| !k.is_empty());
                let revision = wtx.ch().bump_revision_in_tx(wtx.conn(), &w.channel).await?;
                let number = wtx
                    .ch()
                    .insert_message_in_tx(
                        wtx.conn(),
                        &NewMessage {
                            id: &id,
                            channel_id: &w.channel,
                            sender: &w.from,
                            sender_kind: sender.kind,
                            sender_name: &sender.name,
                            sender_agent: sender.agent_id.as_deref(),
                            kind: w.kind,
                            body: &w.text,
                            meta: meta.as_deref(),
                            system_code: system_code.as_deref(),
                            send_key: send_key.as_deref(),
                            at,
                            revision,
                            reply_number: w.reply_to,
                        },
                    )
                    .await?;
                wtx.touch_channel(&w.channel, number).await?;
                let mut parsed_links = extract_markdown_links(&w.text);
                if let Some(card) = &msg_meta.note {
                    parsed_links.push(NoteLinkRef {
                        kind: EntityKind::Note,
                        id: card.id.clone(),
                        relation: RelationKind::Embed,
                        title: Some(card.title.clone()),
                    });
                }
                if !parsed_links.is_empty() {
                    wtx.link()
                        .replace_parsed_links_in_tx(wtx.conn(), &EntityRef::Message { id: id.clone() }, &parsed_links, &w.from, at)
                        .await?;
                }
                let row = MsgRow {
                    id: id.clone(),
                    channel_id: w.channel.clone(),
                    number,
                    sender_id: w.from.clone(),
                    kind: w.kind,
                    body: w.text.clone(),
                    meta,
                    send_key,
                    created_at: at,
                    revision,
                    reply_number: w.reply_to,
                    edited_at: None,
                    deleted_at: None,
                    pinned_at: None,
                    reactions: None,
                    sender_name: sender.name,
                    sender_kind: sender.kind,
                    sender_agent: sender.agent_id,
                };
                let absent = wtx.settle_after_insert(&row, &named).await?;
                if let Some(by) = &w.read_by {
                    wtx.set_read(by, &w.channel, number, self.ctx.now()).await?;
                }
                if let Some(member) = &w.member {
                    wtx.add_member(&w.channel, member, "user", number).await?;
                }
                let thread = match &w.thread {
                    Some(subject) => wtx.thread_for(&id, number, &w.channel, subject).await?,
                    None => String::new(),
                };
                let hop_limit_hit = if !w.skip_dispatch
                    && row.kind != MessageKind::Notice
                    && let Some(posted) = wtx.committed_from(&row)
                {
                    let plan = dispatch::plan_deliveries(&wtx.model, &mut wtx.reach, &posted, at);
                    let mut queued = Vec::with_capacity(plan.deliveries.len());
                    for d in plan.deliveries {
                        let did = wtx
                            .ch()
                            .insert_delivery_in_tx(
                                wtx.conn(),
                                &NewDelivery {
                                    message_id: &row.id,
                                    channel_id: &row.channel_id,
                                    recipient: &d.recipient,
                                    reason: d.reason.as_str(),
                                    wakes: d.wakes,
                                    held_by: d.held_by.map(HeldBy::as_str),
                                    at,
                                },
                            )
                            .await?;
                        queued.push(QueuedDelivery {
                            id: did,
                            message_id: row.id.clone(),
                            channel_id: row.channel_id.clone(),
                            recipient: d.recipient,
                            reason: d.reason,
                            wakes: d.wakes,
                            held_by: d.held_by,
                        });
                    }
                    if !queued.is_empty() {
                        let dispatches = self.dispatches.clone();
                        let dispatched = ChannelDispatched {
                            committed: Arc::new(posted),
                            deliveries: queued.clone(),
                        };
                        wtx.hooks.on_commit(move || {
                            dispatches.send(dispatched);
                        });
                    }
                    plan.hop_limit_hit
                } else {
                    false
                };
                wtx.commit().await?;
                Written {
                    absent,
                    answers: None,
                    thread,
                    again: false,
                    row,
                    hop_limit_hit,
                }
            }
        };
        if written.again {
            return Ok(written);
        }
        let model = inner.model();
        let answers = model.answers_of(self.db(), &written.row).await?;
        let written = Written { answers, ..written };
        self.publish_message(inner, &written.row, written.answers.clone());
        self.embed_later(&written.row);
        self.publish_channel();
        let meta = meta_of(written.row.meta.as_deref());
        let human_touched = written.row.sender_kind == ActorKind::User
            || meta
                .mentions
                .is_some_and(|m| m.iter().any(|x| ParticipantId::parse(x).is_some_and(|p| p.is_human())));
        if human_touched {
            self.publish_user_mentions();
        }
        if !written.thread.is_empty() {
            self.publish_channel();
        }
        if let Some(posted) = model.committed_from(&written.row) {
            self.emit_event(ChannelEvent::Posted(Box::new(posted)));
        }
        if written.hop_limit_hit {
            Box::pin(self.notice_locked(
                inner,
                Noticing {
                    channel: w.channel,
                    text: t("server.channel.hopLimit", &[("limit", dispatch::HOP_LIMIT.into())]),
                    code: "hop_limit".into(),
                    until_user_speaks: true,
                    ..Noticing::default()
                },
            ))
            .await;
        }
        Ok(written)
    }

    /// `embedLater`: a message's link previews, read asynchronously after it
    /// is out and then put on it as a change without occupying a blocking thread.
    pub(super) fn embed_later(&self, row: &MsgRow) {
        if !self.embeds || row.kind != MessageKind::Chat || row.deleted_at.is_some() {
            return;
        }
        let links = words::links_in(&row.body);
        if links.is_empty() {
            return;
        }
        let me = self.me.clone();
        let row = row.clone();
        let cancel = self.ctx.task.child_token();
        let fut = async move {
            let mut found: Vec<Embed> = Vec::new();
            for link in &links {
                if cancel.is_cancelled() {
                    return;
                }
                let maybe = tokio::select! {
                    biased;
                    _ = cancel.cancelled() => return,
                    embed = words::read_embed(link) => embed,
                };
                if let Some(embed) = maybe {
                    found.push(embed);
                }
            }
            if cancel.is_cancelled() {
                return;
            }
            let Some(chat) = me.upgrade() else { return };
            let mut inner = chat.locked().await;
            let Ok(Some(current)) = chat.db().message_by_id(&row.id).await else {
                return;
            };
            // Changed meanwhile: its words are not the ones read.
            if current.deleted_at.is_some() || current.body != row.body {
                return;
            }
            let mut meta = meta_of(current.meta.as_deref());
            if found.is_empty() && meta.embeds.is_none() {
                return;
            }
            meta.embeds = Some(found);
            let text = meta_text(Some(&meta));
            let committed = {
                let Ok(wtx) = WriteTx::begin(&mut inner, &chat.ctx).await else {
                    return;
                };
                let Ok(revision) = wtx.ch().bump_revision_in_tx(wtx.conn(), &current.channel_id).await else {
                    return;
                };
                if wtx.ch().set_meta_in_tx(wtx.conn(), &current.id, text.as_deref(), revision).await.is_err() {
                    return;
                }
                wtx.commit().await.is_ok()
            };
            if committed && let Ok(message) = chat.finish_message_change(&current).await {
                chat.emit_event(ChannelEvent::Edited(message));
            }
        };
        self.ctx.task.spawn_named("channel.embed", fut);
    }

    /// Subscribes to removed message IDs without receiving other channel events.
    pub fn subscribe_removals(&self) -> broadcast::Receiver<String> {
        self.removals.subscribe()
    }
}
