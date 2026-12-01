use std::collections::HashMap;
use std::sync::Arc;

use tokio::sync::broadcast;
use tokio_util::sync::CancellationToken;
use vibevalley_core::SliceMask;
use vibevalley_core::error::{LookIn, missing};
use vibevalley_i18n::{list, t};
use vibevalley_kit::queue::Sink;
use vibevalley_protocol::{
    ApiError, Channel, ChannelEvent as ProtocolChannelEvent, ChannelUnread, ChannelUpdate, ChatMessage, DEFAULT_ORCHESTRATOR, MessageKind, Notify,
    ParticipantId, Preview, SubjectKind,
};

use super::model::{ChatModel, WriteTx};
use super::service::Chat;
use super::types::{
    AddressedMessage, CATCH_UP_MAX, ChannelDispatched, ChannelEvent, Committed, FIRST_CHANNEL, HeldBy, Info, LOG_KEEP, NO_NUMBER, Place, QueuedDelivery,
    READ_LIMIT, ReadOptions, ReadResult, Reason, Seat, THREAD_TITLE_MAX, head, info_of, local_user_id, new_id, no_channel, notify_of, optional, refused,
    to_message,
};
use super::words;
use crate::store_types::{ChannelRow, DeliveryRow, MsgRow, ParticipantRow};

impl Chat {
    /// `place_of_async`: a place's id, or an address as `from` would say it.
    pub async fn place_of_async(&self, from: &str, channel: &str) -> Result<String, ApiError> {
        if self.model().channel(channel).is_some() {
            return Ok(channel.into());
        }
        let mut inner = self.locked().await;
        if inner.model.channel(channel).is_some() {
            return Ok(channel.into());
        }
        let (place, opened) = self.resolve_target_async(&mut inner, from, channel).await?;
        if let Some(thread) = opened {
            self.publish_channel_async(&inner.model, &thread).await?;
        }
        Ok(place)
    }

    pub fn place_exists(&self, id: &str) -> bool {
        self.place(id).is_some()
    }

    /// `read_async`: an agent reads a place; a read of the newest moves its
    /// cursor.
    pub async fn read_async(&self, who: &str, opt: ReadOptions) -> Result<ReadResult, ApiError> {
        self.prepare_seat(who);
        let mut inner = self.locked().await;
        let (channel, opened) = self.resolve_target_async(&mut inner, who, opt.target.as_deref().unwrap_or("")).await?;
        if let Some(thread) = opened {
            self.publish_channel_async(&inner.model, &thread).await?;
        }
        let row = inner
            .model
            .channel(&channel)
            .cloned()
            .ok_or_else(|| refused(t("server.channel.channelGone", &[])))?;
        let target = inner.model.target_of_channel(&row);
        let limit = match opt.limit {
            Some(l) if l != 0 => l.clamp(1, 100),
            _ => READ_LIMIT,
        };
        let before = opt.before.filter(|b| *b != 0);
        let rows = {
            let host = self.host.as_ref();
            let cursor = host.read_cursor_async(who, &channel).await?.unwrap_or(0);
            if opt.unread {
                host.messages_after_async(&channel, cursor, limit).await?
            } else {
                let mut rows = host.messages_before_async(&channel, before.unwrap_or(NO_NUMBER), limit).await?;
                rows.reverse();
                rows
            }
        };
        if let Some(newest) = rows.last()
            && before.is_none()
        {
            self.read_through_async(&mut inner, who, &channel, newest.number).await?;
        }
        let keep: Vec<String> = inner.model.last_read.keys().cloned().collect();
        for p in keep {
            if inner.model.participant(&p).is_none_or(|x| x.left_at.is_some()) {
                inner.model.last_read.remove(&p);
            }
        }
        inner.model.last_read.insert(who.into(), target.clone());
        let older = match rows.first() {
            Some(oldest) => !self.host.messages_before_async(&channel, oldest.number, 1).await?.is_empty(),
            None => false,
        };
        let messages = rows.iter().map(|r| inner.model.addressed_of(r, self.host.as_ref())).collect();
        Ok(ReadResult { target, messages, older })
    }

    /// `unread_async`: a hint for the one asking; a failure is none, logged.
    pub async fn unread_async(&self, who: &str, channel: Option<&str>) -> Vec<ChannelUnread> {
        self.prepare_seat(who);
        let model = self.snapshot.load_full();
        model.unread_of_async(self.host.as_ref(), who, channel).await.unwrap_or_else(|e| {
            eprintln!("vibevalley-server: chat: unread of {who}: {}", e.message);
            vec![]
        })
    }

    /// Every channel and direct channel, the default first.
    pub async fn list_async(&self) -> Result<Vec<Channel>, ApiError> {
        let model = self.snapshot.load_full();
        let host = self.host.as_ref();
        let mut out = vec![];
        for row in model.channels("channel").iter().chain(model.channels("direct").iter()) {
            out.push(model.counted_async(host, row).await?);
        }
        Ok(out)
    }

    /// `history_async`: a place's messages before a number, oldest first.
    pub async fn history_async(&self, channel: &str, before: Option<i64>, limit: Option<i64>) -> Result<Vec<ChatMessage>, ApiError> {
        let at = if self.model().channel(channel).is_some() {
            channel.to_string()
        } else {
            let mut inner = self.locked().await;
            if inner.model.channel(channel).is_some() {
                channel.to_string()
            } else {
                let local = local_user_id();
                let (place, opened) = self.resolve_target_async(&mut inner, &local, channel).await?;
                if let Some(thread) = opened {
                    self.publish_channel_async(&inner.model, &thread).await?;
                }
                place
            }
        };
        let mut rows = self
            .host
            .messages_before_async(&at, before.unwrap_or(NO_NUMBER), limit.unwrap_or(50).clamp(1, 200))
            .await?;
        rows.reverse();
        Ok(rows.iter().map(to_message).collect())
    }

    pub async fn mark_read_async(&self, channel: &str, number: i64) -> Result<(), ApiError> {
        self.mark_read_as_async(&ParticipantId::local_user(), channel, number).await
    }

    pub async fn mark_read_as_async(&self, who: &ParticipantId, channel: &str, number: i64) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        if inner.model.channel(channel).is_none() {
            return Err(no_channel(channel));
        }
        let who_id = who.to_string();
        if who.is_human() && inner.model.participant(&who_id).is_none() {
            let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
            wtx.ensure_human(who, None).await?;
            wtx.commit().await?;
        }
        self.read_through_async(&mut inner, &who_id, channel, number).await?;
        self.publish_channel_async(&inner.model, channel).await
    }

    /// Unified broadcast subscription for committed channel events.
    pub fn subscribe_events(&self) -> broadcast::Receiver<ChannelEvent> {
        self.events.subscribe()
    }

    /// `messageLocation`: a message's place and the channel it is in.
    pub async fn message_location_async(&self, id: &str) -> Result<Option<(Channel, String)>, ApiError> {
        let Some(m) = self.host.message_by_id_async(id).await? else {
            return Ok(None);
        };
        let model = self.model();
        let Some(row) = model.channel(&m.channel_id) else { return Ok(None) };
        let top = if row.r#type == "thread" {
            row.parent_id.clone().unwrap_or(row.id.clone())
        } else {
            row.id.clone()
        };
        Ok(Some((model.to_channel(row, 0, String::new(), None), top)))
    }

    /// Batch lookup of `(channel_id, message_number)` locations keyed by `message_id`.
    pub async fn message_locations(&self, ids: &[String]) -> HashMap<String, (String, i64)> {
        self.host.message_locations_async(ids).await.unwrap_or_default()
    }

    /// `userReceipt`: when the user read a message, and whether a later one
    /// took its place; none once it is deleted.
    pub async fn user_receipt_async(&self, id: &str) -> Result<Option<(ChatMessage, Option<i64>, bool)>, ApiError> {
        let Some(row) = self.host.message_by_id_async(id).await?.filter(|r| r.deleted_at.is_none()) else {
            return Ok(None);
        };
        let Some((read_at, superseded)) = self.host.notification_receipt_async(id, &local_user_id()).await? else {
            return Ok(None);
        };
        Ok(Some((to_message(&row), read_at, superseded)))
    }

    /// Each speaker's newest report the user has read: (from, at, readAt).
    pub async fn user_read_reports_async(&self) -> Result<Vec<(String, i64, i64)>, ApiError> {
        self.host.user_read_reports_async(&local_user_id()).await
    }

    pub fn home_of(&self, participant: &str) -> Option<String> {
        self.model().home_of(participant)
    }

    /// A posted message as it is now, told as when it was committed.
    pub async fn committed_of_async(&self, message: &str) -> Result<Option<Committed>, ApiError> {
        let row = self.host.message_by_id_async(message).await?;
        let model = self.model();
        Ok(row.filter(|r| r.deleted_at.is_none()).and_then(|r| model.committed_from(&r)))
    }

    /// Non-blocking bounded broadcast stream of committed messages with their pending deliveries.
    pub fn subscribe_dispatches(&self) -> broadcast::Receiver<ChannelDispatched> {
        self.dispatches.subscribe()
    }

    pub async fn pending_deliveries_all_async(&self) -> Result<Vec<QueuedDelivery>, ApiError> {
        Ok(self
            .host
            .pending_deliveries_all_async()
            .await?
            .into_iter()
            .filter_map(queued_from_row)
            .collect())
    }

    pub async fn pending_deliveries_for_async(&self, recipient: &ParticipantId, max_id: i64) -> Result<Vec<QueuedDelivery>, ApiError> {
        Ok(self
            .host
            .pending_deliveries_for_recipient_async(recipient.kind_str(), recipient.raw_id(), max_id)
            .await?
            .into_iter()
            .filter_map(queued_from_row)
            .collect())
    }

    pub async fn delivery_is_pending_async(&self, id: i64) -> Result<bool, ApiError> {
        self.host.delivery_is_pending_async(id).await
    }

    pub async fn settle_delivery_async(&self, id: i64, delivered: bool) -> Result<(), ApiError> {
        let status = if delivered { "delivered" } else { "failed" };
        self.host.settle_delivery_async(id, status, self.host.now()).await
    }

    pub async fn withdraw_delivery_async(&self, id: i64) -> Result<(), ApiError> {
        self.host.settle_delivery_async(id, "withdrawn", self.host.now()).await
    }

    /// Registers or updates a human participant (`user:<id>`).
    pub async fn ensure_human_async(&self, id: &ParticipantId, name: &str) -> Result<(), ApiError> {
        if !id.is_human() {
            return Err(refused(t("server.channel.notYours", &[])));
        }
        let mut inner = self.locked().await;
        let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
        wtx.ensure_human(id, Some(name)).await?;
        wtx.commit().await
    }

    /// Ensures a session's thread is opened and seated before it speaks or reads.
    pub fn ensure_seated(&self, seater: impl Fn(&str) + Send + Sync + 'static) {
        self.seaters.write().push(Arc::new(seater));
    }

    pub(super) fn prepare_seat(&self, who: &str) {
        if ParticipantId::parse(who).is_some_and(|p| p.is_human()) || who == DEFAULT_ORCHESTRATOR || who == "system" || self.home_of(who).is_some() {
            return;
        }
        let seaters = self.seaters.read().clone();
        for f in seaters {
            f(who);
        }
    }

    /// Seats an agent under the name it goes by now.
    pub async fn seat_async(&self, seat: &Seat) -> Result<(), ApiError> {
        if self.model().seat_matches(seat) {
            return Ok(());
        }
        let mut inner = self.locked().await;
        let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
        wtx.seat(seat).await?;
        wtx.commit().await
    }

    /// A participant gone: in nothing, never back; pending session deliveries withdrawn.
    pub async fn leave_async(&self, participant: &str) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        let at = self.host.now();
        let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
        wtx.tx.participant_left(participant, at).await?;
        wtx.tx.remove_from_all(participant, at).await?;
        let pid = ParticipantId::parse(participant).unwrap_or_else(|| ParticipantId::session(participant));
        wtx.tx.withdraw_deliveries_for_recipient(pid.kind_str(), pid.raw_id(), at).await?;
        wtx.model.left(participant, at);
        wtx.reach.left(&pid);
        wtx.commit().await
    }

    pub fn participants(&self) -> Vec<ParticipantRow> {
        self.model().participants().to_vec()
    }

    /// Makes a participant a member of a place from its newest message on.
    pub async fn add_follower_async(&self, channel: &str, participant: &str) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        let Some(last) = inner.model.channel(channel).map(|r| r.last_number.unwrap_or(0)) else {
            return Ok(());
        };
        let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
        wtx.add_member(channel, participant, "user", last).await?;
        wtx.commit().await
    }

    pub fn members_of(&self, channel: &str) -> Vec<String> {
        self.model().members_of(channel)
    }

    pub fn thread_about(&self, kind: SubjectKind, id: &str) -> Option<String> {
        self.model().thread_of_subject(kind.as_str(), id).map(str::to_string)
    }

    pub fn place(&self, id: &str) -> Option<Place> {
        let model = self.model();
        model.channel(id).map(|r| model.place_of(r))
    }

    pub async fn read_up_to_async(&self, participant: &str, channel: &str, number: i64) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
        wtx.set_read(participant, channel, number, self.host.now()).await?;
        wtx.commit().await
    }

    pub async fn latest_async(&self, channel: &str) -> Result<i64, ApiError> {
        self.host.latest_number_async(channel).await
    }

    pub async fn dispatch_count_async(&self, thread: &str) -> Result<i64, ApiError> {
        self.host.dispatches_in_async(thread).await
    }

    /// The newest n messages of a place, oldest first.
    pub async fn recent_rows_async(&self, channel: &str, n: i64) -> Result<Vec<MsgRow>, ApiError> {
        let mut rows = self.host.messages_before_async(channel, NO_NUMBER, n).await?;
        rows.reverse();
        Ok(rows)
    }

    pub async fn rows_after_async(&self, channel: &str, after: i64) -> Result<Vec<MsgRow>, ApiError> {
        self.host.messages_after_async(channel, after, 1000).await
    }

    pub fn addressed_of(&self, row: &MsgRow) -> AddressedMessage {
        self.model().addressed_of(row, self.host.as_ref())
    }

    /// A place as an agent addresses it (`#general`, `#general/12`, `@name`).
    pub fn target_of(&self, channel: &str) -> Option<String> {
        let model = self.model();
        model.channel(channel).map(|row| model.target_of_channel(row))
    }

    pub fn orchestrator_in(&self, channel: &str) -> String {
        self.model().orchestrator_in(channel)
    }

    pub fn default_channel(&self) -> String {
        self.model().default_id()
    }

    pub fn channels(&self) -> Vec<Info> {
        self.model().channels("channel").iter().map(info_of).collect()
    }

    pub fn channel_by_name(&self, name: &str) -> Option<Info> {
        let trimmed = name.trim();
        self.model().channel_by_name(trimmed.strip_prefix('#').unwrap_or(trimmed)).map(info_of)
    }

    /// `topOf`: a thread's parent channel, or the default one.
    pub fn top_of(&self, channel: &str) -> Info {
        let model = self.model();
        model.top_channel(channel).map(info_of).unwrap_or_else(|| Info {
            id: model.default_id(),
            name: FIRST_CHANNEL.into(),
            description: String::new(),
            repo: String::new(),
            default: true,
        })
    }

    /// `addressOf`: (direct, target).
    pub fn address_of(&self, channel: &str) -> (bool, String) {
        let model = self.model();
        if let Some(row) = model.channel(channel).filter(|r| r.r#type == "direct") {
            return (true, model.target_of_channel(row));
        }
        (
            false,
            model
                .top_channel(channel)
                .map(|t| model.target_of_channel(t))
                .unwrap_or_else(|| "#general".into()),
        )
    }

    pub async fn open_channel_async(&self, name: &str, description: &str, repo: &str) -> Result<Info, ApiError> {
        let mut inner = self.locked().await;
        let trimmed = name.trim();
        let clean = trimmed.strip_prefix('#').unwrap_or(trimmed).to_string();
        let taken: Vec<String> = inner.model.channels("channel").into_iter().filter_map(|r| r.name).collect();
        let problem = words::channel_name_problem(&clean, &taken);
        if !problem.is_empty() {
            return Err(refused(problem));
        }
        let (desc, proj) = (optional(Some(description)), optional(Some(repo)));
        let id = new_id();
        let at = self.host.now();
        {
            let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
            wtx.tx.create_channel(&id, false, &clean, desc.as_deref(), proj.as_deref(), at).await?;
            wtx.model.created(ChannelRow {
                name: Some(clean.clone()),
                description: desc.clone(),
                repo: proj.clone(),
                ..ChannelRow::empty(&id, "channel", at)
            });
            wtx.add_member(&id, DEFAULT_ORCHESTRATOR, "manual", 0).await?;
            if let Some(proj_id) = proj.as_deref() {
                wtx.tx
                    .sync_primary_project(&vibevalley_protocol::EntityRef::Channel { id: id.clone() }, Some(proj_id), "user:self", at)
                    .await?;
            }
            wtx.commit().await?;
        }
        self.publish_channel_async(&inner.model, &id).await?;
        Ok(Info {
            id,
            name: clean,
            description: desc.unwrap_or_default(),
            repo: proj.unwrap_or_default(),
            default: false,
        })
    }

    /// `updateChannel`: a thread changes only its title.
    pub async fn update_channel_async(&self, id: &str, upd: ChannelUpdate) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        let row = inner
            .model
            .channel(id)
            .filter(|r| r.r#type != "direct")
            .cloned()
            .ok_or_else(|| no_channel(id))?;
        let only_name = upd.description.is_none() && upd.repo.is_none() && upd.category.is_none() && upd.before.is_none() && upd.members.is_none();
        if row.r#type == "thread" && !only_name {
            return Err(refused(t("server.channel.threadOnlyTitle", &[])));
        }
        let mut name = row.name.clone();
        if let Some(n) = &upd.name {
            let trimmed = n.trim();
            let clean = trimmed.strip_prefix('#').unwrap_or(trimmed);
            if row.r#type == "thread" {
                name = (!clean.is_empty()).then(|| head(clean, THREAD_TITLE_MAX * 2));
            } else {
                let taken: Vec<String> = inner
                    .model
                    .channels("channel")
                    .into_iter()
                    .filter(|c| c.id != id)
                    .filter_map(|c| c.name)
                    .collect();
                let problem = words::channel_name_problem(clean, &taken);
                if !problem.is_empty() {
                    return Err(refused(problem));
                }
                name = Some(clean.to_string());
            }
        }
        let desc = upd.description.as_deref().and_then(|d| optional(Some(d))).or(row.description.clone());
        let proj = match &upd.repo {
            Some(r) => optional(Some(r)),
            None => row.repo.clone(),
        };
        let category = match &upd.category {
            Some(c) => optional(Some(c)),
            None => row.category.clone(),
        };
        // Only an orchestrator is put in a channel: a helper is hired into a place, not seated in one.
        let wanted: Option<Vec<String>> = upd.members.as_ref().map(|ms| {
            let mut out: Vec<String> = vec![];
            for m in ms.iter().map(|m| m.trim()).filter(|m| !m.is_empty()) {
                if !out.iter().any(|o| o == m) {
                    out.push(m.to_string());
                }
            }
            out
        });
        if let Some(not_one) = wanted.iter().flatten().find(|m| !inner.model.is_orchestrator_seat(m)) {
            return Err(refused(t("server.channel.notOrchestrator", &[("id", not_one.as_str().into())])));
        }
        let had = inner.model.members_of(id);
        let joining: Vec<String> = wanted.iter().flatten().filter(|m| !had.contains(m)).cloned().collect();
        let leaving: Vec<String> = match &wanted {
            None => vec![],
            Some(w) => had.iter().filter(|m| inner.model.is_orchestrator_seat(m) && !w.contains(m)).cloned().collect(),
        };
        let order: Option<Vec<String>> = upd.before.as_ref().map(|before| {
            let mut rest: Vec<String> = inner
                .model
                .channels("channel")
                .into_iter()
                .filter(|c| !c.is_default && c.id != id)
                .map(|c| c.id)
                .collect();
            let at = rest.iter().position(|c| c == before).unwrap_or(rest.len());
            rest.insert(at, id.to_string());
            rest
        });
        {
            let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
            let now_ms = self.host.now();
            if row.r#type == "channel" {
                wtx.tx.update_channel(id, desc.as_deref(), proj.as_deref()).await?;
                if upd.repo.is_some() {
                    wtx.tx
                        .sync_primary_project(
                            &vibevalley_protocol::EntityRef::Channel { id: id.to_owned() },
                            proj.as_deref(),
                            "user:self",
                            now_ms,
                        )
                        .await?;
                }
            }
            if name != row.name {
                wtx.tx.rename_channel(id, name.as_deref()).await?;
            }
            if category != row.category {
                wtx.tx.set_category(id, category.as_deref()).await?;
            }
            for m in &joining {
                wtx.add_member(id, m, "manual", 0).await?;
            }
            let at = self.host.now();
            for m in &leaving {
                wtx.tx.remove_member(id, m, at).await?;
                wtx.model.member_removed(id, m);
            }
            for (position, each) in order.iter().flatten().enumerate() {
                wtx.tx.place_channel(each, position as i64).await?;
            }
            let row_type = row.r#type.clone();
            wtx.model.patch(id, |c| {
                if row_type == "channel" {
                    c.description = desc.clone();
                    c.repo = proj.clone();
                }
                c.name = name.clone();
                c.category = category.clone();
            });
            for (position, each) in order.iter().flatten().enumerate() {
                wtx.model.patch(each, |c| c.position = Some(position as i64));
            }
            wtx.commit().await?;
        }
        for each in order.clone().unwrap_or_else(|| vec![id.to_string()]) {
            self.publish_channel_async(&inner.model, &each).await?;
        }
        // Its threads are in the same channel: they show who is in it now too.
        if !joining.is_empty() || !leaving.is_empty() {
            for thread in inner.model.threads_of(id) {
                self.publish_channel_async(&inner.model, &thread.id).await?;
            }
        }
        Ok(())
    }

    pub async fn archive_async(&self, id: &str, on: bool) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        let row = inner
            .model
            .channel(id)
            .filter(|r| r.r#type != "direct")
            .cloned()
            .ok_or_else(|| no_channel(id))?;
        if row.archived_at.is_some() == on {
            return Ok(());
        }
        if row.is_default {
            return Err(refused(t("server.channel.defaultStays", &[])));
        }
        let at = on.then(|| self.host.now());
        {
            let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
            wtx.tx.set_archived(id, at).await?;
            wtx.model.patch(id, |c| c.archived_at = at);
            wtx.commit().await?;
        }
        self.publish_channel_async(&inner.model, id).await
    }

    /// `removable`: a channel nothing points at; (target, threads, said).
    async fn removable_with_async(&self, model: &ChatModel, id: &str) -> Result<(String, usize, i64), ApiError> {
        let row = model.channel(id).filter(|r| r.r#type == "channel").ok_or_else(|| no_channel(id))?;
        if row.is_default {
            return Err(refused(t("server.channel.defaultStays", &[])));
        }
        let topics = self.host.topic_threads_in_async(id).await?;
        let mut why: Vec<String> = Vec::new();
        match self.host.connector_accounts_in_channel_async(id).await {
            Ok(0) => {}
            _ => why.push(t("server.channel.connectorsThere", &[])),
        }
        if self.host.has_active_helpers_in_channel_async(id).await.unwrap_or(false) {
            why.push(t("server.channel.helpersThere", &[]));
        }
        if topics != 0 {
            why.push(t("server.channel.issuesThere", &[("n", topics.into())]));
        }
        if !why.is_empty() {
            return Err(refused(t("server.channel.inUse", &[("why", list(&why).into())])));
        }
        let threads = model.threads_of(id);
        let said = row.last_number.unwrap_or(0) + threads.iter().map(|t| t.reply_count).sum::<i64>();
        Ok((model.target_of_channel(row), threads.len(), said))
    }

    pub async fn preview_remove_channel_async(&self, id: &str) -> Result<Preview, ApiError> {
        let model = self.snapshot.load_full();
        let (target, threads, said) = self.removable_with_async(&model, id).await?;
        Ok(Preview {
            does: vec![t(
                "server.channel.deletesChannel",
                &[("target", target.into()), ("threads", threads.into()), ("said", said.into())],
            )],
        })
    }

    pub async fn remove_channel_async(&self, id: &str) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        self.removable_with_async(&inner.model, id).await?;
        let mut gone: Vec<String> = vec![];
        for c in inner.model.channel(id).into_iter().cloned().chain(inner.model.threads_of(id)) {
            gone.push(inner.model.target_of_channel(&c));
        }
        {
            let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
            wtx.tx.delete_channel(id).await?;
            wtx.tx.delete_links_for_entity(vibevalley_protocol::EntityKind::Channel, id).await?;
            wtx.model.removed(id);
            wtx.reach.channel_removed(id);
            wtx.model.last_read.retain(|_, target| !gone.contains(target));
            wtx.commit().await?;
        }
        self.host.mark_dirty(SliceMask::COLLAB);
        Ok(())
    }

    pub async fn bind_issue_primary_thread_async(&self, issue_id: &str, channel_id: &str) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        if inner.model.channel(channel_id).is_none() {
            return Err(no_channel(channel_id));
        }
        let at = self.host.now();
        {
            let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
            wtx.tx.set_primary_thread(issue_id, channel_id, at).await?;
            wtx.model.set_thread_subject(channel_id, "issue", issue_id);
            wtx.commit().await?;
        }
        self.publish_channel_async(&inner.model, channel_id).await
    }

    pub async fn set_notify_async(&self, id: &str, notify: Notify) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        if inner.model.channel(id).is_none() {
            return Err(no_channel(id));
        }
        {
            let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
            wtx.tx.set_notify(id, notify.as_str()).await?;
            wtx.model.patch(id, |c| c.notify = notify.as_str().into());
            wtx.commit().await?;
        }
        self.publish_channel_async(&inner.model, id).await?;
        self.publish_user_mentions_async(&inner.model).await
    }

    /// `notifyOf`: "none" on the thread or its channel silences both.
    pub fn notify_of(&self, id: &str) -> Notify {
        let model = self.model();
        let c = model.channel(id);
        let top = c.and_then(|c| c.parent_id.as_deref()).and_then(|p| model.channel(p));
        if c.is_some_and(|c| c.notify == "none") || top.is_some_and(|t| t.notify == "none") {
            return Notify::None;
        }
        match c.map(|c| c.notify.as_str()) {
            Some(n) if n != "all" => notify_of(n),
            _ => notify_of(top.map_or("all", |t| t.notify.as_str())),
        }
    }

    /// `createDirect`: the direct channel with a seated agent, made when
    /// there is none.
    pub async fn create_direct_async(&self, peer: &str) -> Result<String, ApiError> {
        {
            let model = self.model();
            if model.participant(peer).is_some_and(|p| p.kind == "agent")
                && let Some(had) = model
                    .channels("direct")
                    .into_iter()
                    .find(|c| model.direct_peer_of(&c.id).as_deref() == Some(peer))
            {
                return Ok(had.id);
            }
        }
        let mut inner = self.locked().await;
        if inner.model.participant(peer).is_none_or(|p| p.kind != "agent") {
            return Err(missing(t("server.channel.noProfileNamed", &[("key", peer.into())]), LookIn::Agent));
        }
        if let Some(had) = inner
            .model
            .channels("direct")
            .into_iter()
            .find(|c| inner.model.direct_peer_of(&c.id).as_deref() == Some(peer))
        {
            return Ok(had.id);
        }
        let id = new_id();
        let at = self.host.now();
        let local = local_user_id();
        {
            let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
            wtx.tx.create_direct(&id, at).await?;
            wtx.model.created(ChannelRow::empty(&id, "direct", at));
            wtx.add_member(&id, &local, "manual", 0).await?;
            wtx.add_member(&id, peer, "manual", 0).await?;
            wtx.commit().await?;
        }
        self.publish_channel_async(&inner.model, &id).await?;
        Ok(id)
    }

    /// Creates or retrieves a direct channel between two participants (Human <-> Human or Human <-> Agent).
    pub async fn create_direct_between_async(&self, from: &ParticipantId, peer: &ParticipantId) -> Result<String, ApiError> {
        let from_id = from.to_string();
        let peer_id = peer.to_string();
        if from_id == peer_id {
            return Err(refused(t("server.channel.badTarget", &[("target", peer_id.into())])));
        }
        if let Some(had) = self.model().direct_with(&from_id, &peer_id) {
            return Ok(had.id);
        }
        let mut inner = self.locked().await;
        if let Some(had) = inner.model.direct_with(&from_id, &peer_id) {
            return Ok(had.id);
        }
        let id = new_id();
        let at = self.host.now();
        {
            let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
            if from.is_human() {
                wtx.ensure_human(from, None).await?;
            }
            if peer.is_human() {
                wtx.ensure_human(peer, None).await?;
            }
            wtx.tx.create_direct(&id, at).await?;
            wtx.model.created(ChannelRow::empty(&id, "direct", at));
            wtx.add_member(&id, &from_id, "manual", 0).await?;
            wtx.add_member(&id, &peer_id, "manual", 0).await?;
            wtx.commit().await?;
        }
        self.publish_channel_async(&inner.model, &id).await?;
        Ok(id)
    }

    pub async fn mark_unread_async(&self, channel: &str, number: i64) -> Result<(), ApiError> {
        self.mark_unread_as_async(&ParticipantId::local_user(), channel, number).await
    }

    pub async fn mark_unread_as_async(&self, who: &ParticipantId, channel: &str, number: i64) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        if inner.model.channel(channel).is_none() {
            return Err(no_channel(channel));
        }
        let who_id = who.to_string();
        let upto = (number - 1).max(0);
        {
            let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
            if who.is_human() {
                wtx.ensure_human(who, None).await?;
            }
            wtx.tx.mark_unread(&who_id, channel, upto, self.host.now()).await?;
            wtx.model.read_back(&who_id, channel, upto);
            wtx.commit().await?;
        }
        self.publish_channel_async(&inner.model, channel).await?;
        self.publish_user_mentions_async(&inner.model).await
    }

    pub async fn make_default_async(&self, id: &str) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        let row = inner.model.channel(id).cloned().ok_or_else(|| no_channel(id))?;
        if row.r#type != "channel" {
            return Err(refused(t("server.channel.defaultIsChannel", &[])));
        }
        let was = inner.model.default_id();
        if id == was {
            return Ok(());
        }
        {
            let mut wtx = WriteTx::begin(&mut inner, self.host.as_ref()).await?;
            wtx.tx.clear_default().await?;
            wtx.tx.make_default(id).await?;
            wtx.model.default_moved(&was, id);
            wtx.commit().await?;
        }
        self.publish_channel_async(&inner.model, &was).await?;
        self.publish_channel_async(&inner.model, id).await
    }

    /// `follow`: what changed in a channel after revision `after`, then each
    /// change from now on; `Reset` when too far behind.
    pub fn follow(&self, channel: &str, after: i64, sink: Sink) -> Result<(), ApiError> {
        if self.model().channel(channel).is_none() {
            return Err(no_channel(channel));
        }
        // Subscribed before the missed ones are read: nothing falls in between.
        let live = self.subscribe_events();
        let host = self.host.clone();
        let channel = channel.to_string();
        let cancel = self.host.task().child_token();
        let fut = async move {
            let missed = match host.messages_changed_after_async(&channel, after, CATCH_UP_MAX as i64 + 1).await {
                Ok(rows) => rows,
                Err(err) => {
                    tracing::error!(channel_id = %channel, after, error = %err, "channel.follow history catch-up failed; emitting reset");
                    let _ = sink.send(&ProtocolChannelEvent::Reset {});
                    return;
                }
            };
            if missed.len() > CATCH_UP_MAX {
                sink.send(&ProtocolChannelEvent::Reset {});
                return;
            }
            let upto = missed.last().map_or(after, |m| m.revision);
            for m in &missed {
                if !sink.send(&ProtocolChannelEvent::Message { message: to_message(m) }) {
                    return;
                }
            }
            relay(live, cancel, &sink, |m| m.channel == channel && m.revision > upto).await;
        };
        self.host.task().spawn_named("channel.follow", fut);
        Ok(())
    }

    /// `reports`: the reports after the one with id `after` (the newest
    /// ones without it), then each one from now on.
    pub fn reports(&self, after: Option<String>, sink: Sink) -> Result<(), ApiError> {
        let live = self.subscribe_events();
        let host = self.host.clone();
        let cancel = self.host.task().child_token();
        let fut = async move {
            let missed = {
                let res = match &after {
                    None => host.recent_reports_async(LOG_KEEP).await.map(|mut rows| {
                        rows.reverse();
                        rows
                    }),
                    Some(a) => host.reports_after_async(a, CATCH_UP_MAX as i64 + 1).await,
                };
                match res {
                    Ok(rows) => rows,
                    Err(err) => {
                        tracing::error!(after = ?after, error = %err, "channel.reports history catch-up failed; emitting reset");
                        let _ = sink.send(&ProtocolChannelEvent::Reset {});
                        return;
                    }
                }
            };
            if missed.len() > CATCH_UP_MAX {
                sink.send(&ProtocolChannelEvent::Reset {});
                return;
            }
            let upto = missed.last().map(|m| m.id.clone()).or(after).unwrap_or_default();
            for m in &missed {
                if !sink.send(&ProtocolChannelEvent::Message { message: to_message(m) }) {
                    return;
                }
            }
            relay(live, cancel, &sink, |m| m.kind == MessageKind::Report && m.id > upto).await;
        };
        self.host.task().spawn_named("channel.reports", fut);
        Ok(())
    }
}

fn queued_from_row(r: DeliveryRow) -> Option<QueuedDelivery> {
    let recipient = ParticipantId::from_parts(&r.recipient_kind, &r.recipient_id)?;
    Some(QueuedDelivery {
        id: r.id,
        message_id: r.message_id,
        channel_id: r.channel_id,
        recipient,
        reason: Reason::from_db(&r.reason),
        wakes: r.wakes,
        held_by: r.held_by.as_deref().and_then(HeldBy::from_db),
    })
}

fn message_of(event: ChannelEvent) -> Option<ChatMessage> {
    match event {
        ChannelEvent::Posted(c) => Some(to_message(&c.row)),
        ChannelEvent::Edited(m) | ChannelEvent::Removed(m) | ChannelEvent::Reacted(m) | ChannelEvent::Pinned(m) => Some(m),
        ChannelEvent::UserRead { .. } => None,
    }
}

/// Each message change that `keep` keeps, until the subscriber stops or the server shuts down.
async fn relay(mut live: broadcast::Receiver<ChannelEvent>, cancel: CancellationToken, sink: &Sink, keep: impl Fn(&ChatMessage) -> bool) {
    loop {
        if sink.stopped() {
            return;
        }
        let next = tokio::select! {
            biased;
            _ = cancel.cancelled() => return,
            _ = sink.stop.cancelled() => return,
            res = live.recv() => res,
        };
        match next {
            Ok(ev) => {
                if let Some(m) = message_of(ev)
                    && keep(&m)
                    && !sink.send(&ProtocolChannelEvent::Message { message: m })
                {
                    return;
                }
            }
            Err(broadcast::error::RecvError::Lagged(skipped)) => {
                tracing::warn!(skipped, "channel subscription broadcast lagged; emitting reset");
                let _ = sink.send(&ProtocolChannelEvent::Reset {});
                return;
            }
            Err(broadcast::error::RecvError::Closed) => return,
        }
    }
}
