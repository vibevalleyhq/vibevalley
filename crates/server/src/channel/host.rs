//! Concrete server host and write-transaction adapters (`ChannelHost`, `ChannelWriteTx`)
//! backing [`crate::channel::Chat`] directly on [`Context`], [`Storage`], and [`Service`].

use std::collections::HashMap;
use std::future::Future;
use std::path::PathBuf;
use std::sync::Arc;

use tokio::sync::Mutex as AsyncMutex;
use v_core::task::TaskGroup;
use vibevalley_core::SliceMask;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ActorKind, ApiError, Attachment, BizCode, CallState, EntityKind, EntityRef, NoteLinkRef, NoticeLevel, Notify, ParticipantId, RelationKind,
};

use crate::context::Context;
pub(super) use crate::service::PostCommitHooks;
use crate::service::channel::{
    ChannelRow, DeliveryRow, DeliveryStatus, MsgRow, NewChannel, NewDelivery, NewMessage, NewThread, ParticipantRow, PlacedRow, SearchParams, UnreadRow,
};
pub use crate::service::channel::{MessageLocation, MessageReceipt, PrimaryThreadLink};
use crate::service::{Service, Tx, internal_db};
use crate::storage::Storage;

/// Interactive write transaction staged alongside `ChatModel`.
/// Dropping without [`ChannelWriteTx::commit`] rolls back automatically.
pub struct ChannelWriteTx {
    service: Arc<Service>,
    tx: Option<Tx>,
}

impl ChannelWriteTx {
    fn tx(&self) -> &Tx {
        self.tx.as_ref().expect("channel tx active")
    }

    pub async fn create_channel(
        &mut self,
        id: &str,
        is_default: bool,
        name: &str,
        description: Option<&str>,
        repo: Option<&str>,
        at: i64,
    ) -> Result<(), ApiError> {
        let ch = NewChannel {
            id,
            is_default,
            name,
            description,
            repo,
            at,
        };
        self.service.channel.create_channel_in_tx(self.tx(), &ch).await.map_err(internal_db)
    }

    pub async fn create_direct(&mut self, id: &str, at: i64) -> Result<(), ApiError> {
        self.service.channel.create_direct_in_tx(self.tx(), id, at).await.map_err(internal_db)
    }

    pub async fn clear_default(&mut self) -> Result<(), ApiError> {
        self.service.channel.clear_default_in_tx(self.tx()).await.map_err(internal_db)
    }

    pub async fn make_default(&mut self, id: &str) -> Result<(), ApiError> {
        self.service.channel.make_default_in_tx(self.tx(), id).await.map_err(internal_db)
    }

    pub async fn update_channel(&mut self, id: &str, description: Option<&str>, repo: Option<&str>) -> Result<(), ApiError> {
        self.service
            .channel
            .update_channel_in_tx(self.tx(), id, description, repo)
            .await
            .map_err(internal_db)
    }

    pub async fn create_thread(&mut self, thread: &NewThread<'_>) -> Result<(), ApiError> {
        self.service.channel.create_thread_in_tx(self.tx(), thread).await.map_err(internal_db)
    }

    pub async fn touch_channel(&mut self, id: &str, number: i64) -> Result<(), ApiError> {
        self.service.channel.touch_channel_in_tx(self.tx(), id, number).await.map_err(internal_db)
    }

    pub async fn bump_revision(&mut self, id: &str) -> Result<i64, ApiError> {
        self.service.channel.bump_revision_in_tx(self.tx(), id).await.map_err(internal_db)
    }

    pub async fn rename_channel(&mut self, id: &str, name: Option<&str>) -> Result<(), ApiError> {
        self.service.channel.rename_channel_in_tx(self.tx(), id, name).await.map_err(internal_db)
    }

    pub async fn set_category(&mut self, id: &str, category: Option<&str>) -> Result<(), ApiError> {
        self.service.channel.set_category_in_tx(self.tx(), id, category).await.map_err(internal_db)
    }

    pub async fn place_channel(&mut self, id: &str, position: i64) -> Result<(), ApiError> {
        self.service.channel.place_channel_in_tx(self.tx(), id, position).await.map_err(internal_db)
    }

    pub async fn set_archived(&mut self, id: &str, at: Option<i64>) -> Result<(), ApiError> {
        self.service.channel.set_archived_in_tx(self.tx(), id, at).await.map_err(internal_db)
    }

    pub async fn set_notify(&mut self, id: &str, notify: Notify) -> Result<(), ApiError> {
        self.service.channel.set_notify_in_tx(self.tx(), id, notify).await.map_err(internal_db)
    }

    pub async fn delete_channel(&mut self, id: &str) -> Result<(), ApiError> {
        self.service.channel.delete_channel_in_tx(self.tx(), id).await.map_err(internal_db)
    }

    pub async fn upsert_participant(&mut self, p: &ParticipantRow) -> Result<(), ApiError> {
        self.service.channel.upsert_participant_in_tx(self.tx(), p).await.map_err(internal_db)
    }

    pub async fn participant_left(&mut self, id: &str, at: i64) -> Result<(), ApiError> {
        self.service.channel.participant_left_in_tx(self.tx(), id, at).await.map_err(internal_db)
    }

    pub async fn add_member(&mut self, channel_id: &str, participant: &str, from: i64, is_home: bool) -> Result<(), ApiError> {
        self.service
            .channel
            .add_member_in_tx(self.tx(), channel_id, participant, from, is_home)
            .await
            .map_err(internal_db)
    }

    pub async fn remove_member(&mut self, channel_id: &str, participant: &str, at: i64) -> Result<(), ApiError> {
        self.service
            .channel
            .remove_member_in_tx(self.tx(), channel_id, participant, at)
            .await
            .map_err(internal_db)
    }

    pub async fn remove_from_all(&mut self, participant: &str, at: i64) -> Result<(), ApiError> {
        self.service
            .channel
            .remove_from_all_in_tx(self.tx(), participant, at)
            .await
            .map_err(internal_db)
    }

    pub async fn insert_mention(&mut self, message: &str, target: &str) -> Result<(), ApiError> {
        self.service.channel.insert_mention_in_tx(self.tx(), message, target).await.map_err(internal_db)
    }

    pub async fn delete_mentions_for_message(&mut self, message: &str) -> Result<(), ApiError> {
        self.service
            .channel
            .delete_mentions_for_message_in_tx(self.tx(), message)
            .await
            .map_err(internal_db)
    }

    pub async fn set_read_cursor(&mut self, participant: &str, channel_id: &str, upto: i64, at: i64) -> Result<(), ApiError> {
        self.service
            .channel
            .set_read_cursor_in_tx(self.tx(), participant, channel_id, upto, at)
            .await
            .map_err(internal_db)
    }

    pub async fn mark_unread(&mut self, participant: &str, channel_id: &str, upto: i64, at: i64) -> Result<(), ApiError> {
        self.service
            .channel
            .mark_unread_in_tx(self.tx(), participant, channel_id, upto, at)
            .await
            .map_err(internal_db)
    }

    pub async fn insert_message(&mut self, msg: &NewMessage<'_>) -> Result<i64, ApiError> {
        self.service.channel.insert_message_in_tx(self.tx(), msg).await.map_err(internal_db)
    }

    pub async fn message_by_send_key(&mut self, sender: &str, key: &str) -> Result<Option<MsgRow>, ApiError> {
        self.service
            .channel
            .message_by_send_key_in_tx(self.tx(), sender, key)
            .await
            .map_err(internal_db)
    }

    pub async fn edit_message(&mut self, id: &str, body: &str, at: i64, revision: i64) -> Result<(), ApiError> {
        self.service
            .channel
            .edit_message_in_tx(self.tx(), id, body, at, revision)
            .await
            .map_err(internal_db)
    }

    pub async fn delete_message(&mut self, id: &str, at: i64, revision: i64) -> Result<(), ApiError> {
        self.service
            .channel
            .delete_message_in_tx(self.tx(), id, at, revision)
            .await
            .map_err(internal_db)
    }

    pub async fn set_reactions(&mut self, id: &str, reactions: Option<&str>, revision: i64) -> Result<(), ApiError> {
        self.service
            .channel
            .set_reactions_in_tx(self.tx(), id, reactions, revision)
            .await
            .map_err(internal_db)
    }

    pub async fn set_pinned(&mut self, id: &str, at: Option<i64>, revision: i64) -> Result<(), ApiError> {
        self.service.channel.set_pinned_in_tx(self.tx(), id, at, revision).await.map_err(internal_db)
    }

    pub async fn set_meta(&mut self, id: &str, meta: Option<&str>, revision: i64) -> Result<(), ApiError> {
        self.service.channel.set_meta_in_tx(self.tx(), id, meta, revision).await.map_err(internal_db)
    }

    pub async fn insert_delivery(&mut self, delivery: &NewDelivery<'_>) -> Result<i64, ApiError> {
        self.service.channel.insert_delivery_in_tx(self.tx(), delivery).await.map_err(internal_db)
    }

    pub async fn withdraw_deliveries_for_message(&mut self, message_id: &str, at: i64) -> Result<(), ApiError> {
        self.service
            .channel
            .withdraw_deliveries_for_message_in_tx(self.tx(), message_id, at)
            .await
            .map_err(internal_db)
    }

    pub async fn withdraw_deliveries_for_recipient(&mut self, recipient: &ParticipantId, at: i64) -> Result<(), ApiError> {
        self.service
            .channel
            .withdraw_deliveries_for_recipient_in_tx(self.tx(), recipient, at)
            .await
            .map_err(internal_db)
    }

    pub async fn set_primary_thread(&mut self, issue_id: &str, channel_id: &str, at: i64) -> Result<(), ApiError> {
        self.service
            .link
            .set_primary_thread_in_tx(self.tx(), issue_id, channel_id, at)
            .await
            .map_err(internal_db)
    }

    pub async fn sync_primary_project(&mut self, entity: &EntityRef, project_id: Option<&str>, actor: &str, at: i64) -> Result<(), ApiError> {
        self.service
            .link
            .sync_primary_project_in_tx(self.tx(), entity, project_id, actor, at)
            .await
            .map_err(internal_db)
    }

    pub async fn replace_parsed_links(&mut self, entity: &EntityRef, links: &[NoteLinkRef], actor: &str, at: i64) -> Result<(), ApiError> {
        self.service
            .link
            .replace_parsed_links_in_tx(self.tx(), entity, links, actor, at)
            .await
            .map_err(internal_db)
    }

    pub async fn delete_links_for_entity(&mut self, kind: EntityKind, id: &str) -> Result<(), ApiError> {
        self.service.link.delete_for_entity_in_tx(self.tx(), kind, id).await.map_err(internal_db)
    }

    pub async fn commit(mut self) -> Result<(), ApiError> {
        let tx = self.tx.take().expect("channel tx active");
        self.service.commit_tx(tx).await.map_err(internal_db)
    }
}

/// Concrete host supplying clock, tasks, live state, attachments, and persistence for `Chat`.
pub struct ChannelHost {
    ctx: Arc<Context>,
    storage: Arc<Storage>,
}

impl ChannelHost {
    pub fn new(ctx: Arc<Context>, storage: Arc<Storage>) -> Self {
        Self { ctx, storage }
    }

    pub fn now(&self) -> i64 {
        self.ctx.now()
    }

    pub fn task(&self) -> &TaskGroup {
        &self.ctx.task
    }

    pub fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    pub fn call_is_live(&self) -> bool {
        self.ctx.live.call_snapshot().0 == CallState::Live
    }

    pub fn activate_live_call(&self) -> bool {
        self.ctx.live.set_call(CallState::Live, String::new())
    }

    pub fn publish_notice(&self, at: i64, level: NoticeLevel, message: String) {
        self.ctx.live.publish_notice(at, level, message);
    }

    pub fn attachment_path_of(&self, id: &str) -> PathBuf {
        self.storage.path_of(id)
    }

    pub async fn find_attachment(&self, id: &str) -> Result<Option<Attachment>, ApiError> {
        self.ctx.service.storage.find_attachment(id).await.map_err(internal_db)
    }

    pub async fn connector_accounts_in_channel(&self, channel_id: &str) -> Result<i64, ApiError> {
        self.ctx.service.connector.accounts_in(channel_id).await.map_err(internal_db)
    }

    pub async fn has_active_helpers_in_channel(&self, channel_id: &str) -> Result<bool, ApiError> {
        let sessions = self.ctx.service.session.all().await.map_err(internal_db)?;
        Ok(sessions
            .iter()
            .any(|x| (x.is_board_worker() || x.is_direct_talker()) && x.channel_id() == Some(channel_id)))
    }

    pub async fn begin_write(&self) -> Result<ChannelWriteTx, ApiError> {
        let tx = self.ctx.service.begin_tx().await.map_err(internal_db)?;
        Ok(ChannelWriteTx {
            service: self.ctx.service.clone(),
            tx: Some(tx),
        })
    }

    pub async fn list_primary_thread_links(&self) -> Result<Vec<PrimaryThreadLink>, ApiError> {
        self.ctx.service.link.list_links_by_kind(RelationKind::PrimaryThread).await.map_err(internal_db)
    }

    pub async fn default_channel_id(&self) -> Result<Option<String>, ApiError> {
        self.ctx.service.channel.default_id().await.map_err(internal_db)
    }

    pub async fn all_channels(&self) -> Result<Vec<ChannelRow>, ApiError> {
        self.ctx.service.channel.all_channels().await.map_err(internal_db)
    }

    pub async fn recent_channels(&self, n: i64) -> Result<Vec<ChannelRow>, ApiError> {
        self.ctx.service.channel.recent_channels(n).await.map_err(internal_db)
    }

    pub async fn participants(&self) -> Result<Vec<ParticipantRow>, ApiError> {
        self.ctx.service.channel.participants().await.map_err(internal_db)
    }

    pub async fn recent_reports(&self, n: i64) -> Result<Vec<MsgRow>, ApiError> {
        self.ctx.service.channel.recent_reports(n).await.map_err(internal_db)
    }

    pub async fn pending_deliveries_all(&self) -> Result<Vec<DeliveryRow>, ApiError> {
        self.ctx.service.channel.pending_deliveries_all().await.map_err(internal_db)
    }

    pub async fn delivery_is_pending(&self, id: i64) -> Result<bool, ApiError> {
        self.ctx.service.channel.delivery_is_pending(id).await.map_err(internal_db)
    }

    pub async fn upsert_participant(&self, p: &ParticipantRow) -> Result<(), ApiError> {
        self.ctx.service.channel.upsert_participant(p).await.map_err(internal_db)
    }

    pub async fn add_participant(&self, id: &str, kind: ActorKind, name: &str, at: i64) -> Result<(), ApiError> {
        self.ctx.service.channel.add_participant(id, kind, name, at).await.map_err(internal_db)
    }

    pub async fn create_channel(&self, id: &str, is_default: bool, name: &str, description: Option<&str>, repo: Option<&str>, at: i64) -> Result<(), ApiError> {
        self.ctx
            .service
            .channel
            .create_channel(id, is_default, name, description, repo, at)
            .await
            .map_err(internal_db)
    }

    pub async fn add_member(&self, channel_id: &str, participant: &str, from: i64) -> Result<(), ApiError> {
        self.ctx.service.channel.add_member(channel_id, participant, from).await.map_err(internal_db)
    }

    pub async fn settle_delivery(&self, id: i64, status: DeliveryStatus, at: i64) -> Result<(), ApiError> {
        self.ctx.service.channel.settle_delivery(id, status, at).await.map_err(internal_db)
    }

    pub async fn read_cursor(&self, participant: &str, channel_id: &str) -> Result<Option<i64>, ApiError> {
        self.ctx.service.channel.read_cursor(participant, channel_id).await.map_err(internal_db)
    }

    pub async fn unread_of(&self, participant: &str, channel_id: &str) -> Result<Vec<UnreadRow>, ApiError> {
        self.ctx.service.channel.unread_of(participant, channel_id).await.map_err(internal_db)
    }

    pub async fn topic_threads_in(&self, channel_id: &str) -> Result<i64, ApiError> {
        self.ctx.service.channel.topic_threads_in(channel_id).await.map_err(internal_db)
    }

    pub async fn message_by_id(&self, id: &str) -> Result<Option<MsgRow>, ApiError> {
        self.ctx.service.channel.message_by_id(id).await.map_err(internal_db)
    }

    pub async fn message_by_number(&self, channel_id: &str, number: i64) -> Result<Option<MsgRow>, ApiError> {
        self.ctx.service.channel.message_by_number(channel_id, number).await.map_err(internal_db)
    }

    pub async fn user_mentions(&self, viewer: &str) -> Result<Vec<PlacedRow>, ApiError> {
        self.ctx.service.channel.user_mentions(viewer).await.map_err(internal_db)
    }

    pub async fn messages_before(&self, channel_id: &str, number: i64, n: i64) -> Result<Vec<MsgRow>, ApiError> {
        self.ctx.service.channel.messages_before(channel_id, number, n).await.map_err(internal_db)
    }

    pub async fn messages_after(&self, channel_id: &str, number: i64, n: i64) -> Result<Vec<MsgRow>, ApiError> {
        self.ctx.service.channel.messages_after(channel_id, number, n).await.map_err(internal_db)
    }

    pub async fn messages_changed_after(&self, channel_id: &str, revision: i64, n: i64) -> Result<Vec<MsgRow>, ApiError> {
        self.ctx
            .service
            .channel
            .messages_changed_after(channel_id, revision, n)
            .await
            .map_err(internal_db)
    }

    pub async fn reports_after(&self, after: &str, n: i64) -> Result<Vec<MsgRow>, ApiError> {
        self.ctx.service.channel.reports_after(after, n).await.map_err(internal_db)
    }

    pub async fn recent_duplicate(&self, sender: &str, channel_id: &str, body: &str, since: i64) -> Result<Option<String>, ApiError> {
        self.ctx
            .service
            .channel
            .recent_duplicate(sender, channel_id, body, since)
            .await
            .map_err(internal_db)
    }

    pub async fn user_unread(&self, channel_id: &str, viewer: &str, read: i64) -> Result<i64, ApiError> {
        self.ctx.service.channel.user_unread(channel_id, viewer, read).await.map_err(internal_db)
    }

    pub async fn user_unread_batch(&self, channel_ids: &[String], viewer: &str) -> Result<HashMap<String, i64>, ApiError> {
        self.ctx.service.channel.user_unread_batch(channel_ids, viewer).await.map_err(internal_db)
    }

    pub async fn message_bodies_by_ids(&self, ids: &[String]) -> Result<HashMap<String, String>, ApiError> {
        self.ctx.service.channel.message_bodies_by_ids(ids).await.map_err(internal_db)
    }

    pub async fn messages_by_channel_numbers(&self, pairs: &[(&str, i64)]) -> Result<HashMap<String, MsgRow>, ApiError> {
        self.ctx.service.channel.messages_by_channel_numbers(pairs).await.map_err(internal_db)
    }

    pub async fn callers_of(&self, speaker: &str, channel_id: &str, before: &str, n: i64) -> Result<Vec<String>, ApiError> {
        self.ctx.service.channel.callers_of(speaker, channel_id, before, n).await.map_err(internal_db)
    }

    pub async fn unseen_in(&self, channel_id: &str, participant: &str) -> Result<Vec<String>, ApiError> {
        self.ctx.service.channel.unseen_in(channel_id, participant).await.map_err(internal_db)
    }

    pub async fn notice_since_user(&self, channel_id: &str, code: &str) -> Result<i64, ApiError> {
        self.ctx.service.channel.notice_since_user(channel_id, code).await.map_err(internal_db)
    }

    pub async fn pinned_in(&self, channel_id: &str) -> Result<Vec<MsgRow>, ApiError> {
        self.ctx.service.channel.pinned_in(channel_id).await.map_err(internal_db)
    }

    pub async fn search_messages(&self, params: &SearchParams<'_>) -> Result<Vec<PlacedRow>, ApiError> {
        self.ctx.service.channel.search_messages(params).await.map_err(internal_db)
    }

    pub async fn notification_receipt(&self, id: &str, viewer: &str) -> Result<MessageReceipt, ApiError> {
        self.ctx.service.channel.notification_receipt(id, viewer).await.map_err(internal_db)
    }

    pub async fn pending_deliveries_for_recipient(&self, recipient: &ParticipantId, max_id: i64) -> Result<Vec<DeliveryRow>, ApiError> {
        self.ctx
            .service
            .channel
            .pending_deliveries_for_recipient(recipient, max_id)
            .await
            .map_err(internal_db)
    }

    pub async fn pending_deliveries_for_message(&self, message_id: &str) -> Result<i64, ApiError> {
        self.ctx.service.channel.pending_deliveries_for_message(message_id).await.map_err(internal_db)
    }

    pub async fn message_locations(&self, ids: &[String]) -> Result<HashMap<String, MessageLocation>, ApiError> {
        self.ctx.service.channel.message_locations(ids).await.map_err(internal_db)
    }
}

const REQUEST_KEY_MAX: usize = 64;
const REQUEST_KEYS_KEPT: usize = 500;
const REQUEST_KEY_TTL_MS: i64 = 5 * 60_000;

type Answered<T> = (Vec<String>, HashMap<String, (i64, T)>);

/// Async idempotency gate for `channel.thread.create` (`request_key`).
pub(super) struct AsyncRequestKeys<T> {
    seen: AsyncMutex<Answered<T>>,
}

impl<T> Default for AsyncRequestKeys<T> {
    fn default() -> Self {
        Self { seen: AsyncMutex::default() }
    }
}

impl<T: Clone + Send> AsyncRequestKeys<T> {
    pub(super) fn once<'a>(
        &'a self,
        key: Option<&str>,
        now_ms: impl Fn() -> i64 + Send + Sync + 'a,
        work: impl Future<Output = Result<T, ApiError>> + Send + 'a,
    ) -> impl Future<Output = Result<T, ApiError>> + Send + 'a {
        let key = key.filter(|k| !k.is_empty()).map(str::to_owned);
        async move {
            let Some(key) = key else { return work.await };
            if key.chars().count() > REQUEST_KEY_MAX {
                return Err(ApiError::new(
                    BizCode::RequestKeyTooLong,
                    t("server.base.requestKeyLong", &[("max", REQUEST_KEY_MAX.into())]),
                ));
            }
            let mut seen = self.seen.lock().await;
            let now = now_ms();
            if let Some(done) = seen.1.get(&key).filter(|(expires, _)| *expires > now).map(|(_, done)| done.clone()) {
                return Ok(done);
            }
            let done = work.await?;
            seen.0.retain(|k| k != &key);
            seen.0.push(key.clone());
            seen.1.insert(key, (now_ms() + REQUEST_KEY_TTL_MS, done.clone()));
            while seen.0.len() > REQUEST_KEYS_KEPT {
                let old = seen.0.remove(0);
                seen.1.remove(&old);
            }
            Ok(done)
        }
    }
}
