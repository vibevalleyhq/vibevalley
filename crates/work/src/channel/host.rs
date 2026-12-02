//! Narrow persistence, transaction, and runtime host ports (`ChannelHost`, `ChannelWriteTx`)
//! decoupling [`crate::channel::Chat`] from `Context`, `SeaORM`, `Tx`, and `Storage`.

use std::collections::HashMap;
use std::future::Future;
use std::path::PathBuf;
use std::pin::Pin;

use tokio::sync::Mutex as AsyncMutex;
use vibevalley_core::SliceMask;
use vibevalley_i18n::t;
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{ApiError, Attachment, BizCode, EntityKind, EntityRef, NoteLinkRef, NoticeLevel};

use crate::store_types::{ChannelRow, DeliveryRow, MsgRow, NewDelivery, NewMessage, NewThread, ParticipantRow, PlacedRow, SearchParams, UnreadRow};

pub type ChannelBoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;
pub type PrimaryThreadLink = (String, String, String);
pub type MessageReceipt = Option<(Option<i64>, bool)>;
pub type ReadReport = (String, i64, i64);
pub type MessageLocation = (String, i64);

/// Interactive write transaction port staged alongside [`crate::channel::model::ChatModel`].
/// Dropping without [`ChannelWriteTx::commit`] rolls back automatically.
pub trait ChannelWriteTx: Send {
    fn create_channel<'a>(
        &'a mut self,
        id: &'a str,
        is_default: bool,
        name: &'a str,
        description: Option<&'a str>,
        repo: Option<&'a str>,
        at: i64,
    ) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn create_direct<'a>(&'a mut self, id: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn clear_default(&mut self) -> ChannelBoxFuture<'_, Result<(), ApiError>>;
    fn make_default<'a>(&'a mut self, id: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn update_channel<'a>(&'a mut self, id: &'a str, description: Option<&'a str>, repo: Option<&'a str>) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn create_thread<'a>(&'a mut self, thread: &'a NewThread<'a>) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn touch_channel<'a>(&'a mut self, id: &'a str, number: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn bump_revision<'a>(&'a mut self, id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>>;
    fn rename_channel<'a>(&'a mut self, id: &'a str, name: Option<&'a str>) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn set_category<'a>(&'a mut self, id: &'a str, category: Option<&'a str>) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn place_channel<'a>(&'a mut self, id: &'a str, position: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn set_archived<'a>(&'a mut self, id: &'a str, at: Option<i64>) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn set_notify<'a>(&'a mut self, id: &'a str, notify: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn delete_channel<'a>(&'a mut self, id: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>>;

    fn upsert_participant<'a>(&'a mut self, p: &'a ParticipantRow) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn participant_left<'a>(&'a mut self, id: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn add_member<'a>(&'a mut self, channel_id: &'a str, participant: &'a str, from: i64, is_home: bool) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn remove_member<'a>(&'a mut self, channel_id: &'a str, participant: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn remove_from_all<'a>(&'a mut self, participant: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn insert_mention<'a>(&'a mut self, message: &'a str, target: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn delete_mentions_for_message<'a>(&'a mut self, message: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn set_read_cursor<'a>(&'a mut self, participant: &'a str, channel_id: &'a str, upto: i64, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn mark_unread<'a>(&'a mut self, participant: &'a str, channel_id: &'a str, upto: i64, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;

    fn insert_message<'a>(&'a mut self, msg: &'a NewMessage<'a>) -> ChannelBoxFuture<'a, Result<i64, ApiError>>;
    fn message_by_send_key<'a>(&'a mut self, sender: &'a str, key: &'a str) -> ChannelBoxFuture<'a, Result<Option<MsgRow>, ApiError>>;
    fn edit_message<'a>(&'a mut self, id: &'a str, body: &'a str, at: i64, revision: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn delete_message<'a>(&'a mut self, id: &'a str, at: i64, revision: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn set_reactions<'a>(&'a mut self, id: &'a str, reactions: Option<&'a str>, revision: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn set_pinned<'a>(&'a mut self, id: &'a str, at: Option<i64>, revision: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn set_meta<'a>(&'a mut self, id: &'a str, meta: Option<&'a str>, revision: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;

    fn insert_delivery<'a>(&'a mut self, delivery: &'a NewDelivery<'a>) -> ChannelBoxFuture<'a, Result<i64, ApiError>>;
    fn withdraw_deliveries_for_message<'a>(&'a mut self, message_id: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn withdraw_deliveries_for_recipient<'a>(
        &'a mut self,
        recipient_kind: &'a str,
        recipient_id: &'a str,
        at: i64,
    ) -> ChannelBoxFuture<'a, Result<(), ApiError>>;

    fn set_primary_thread<'a>(&'a mut self, issue_id: &'a str, channel_id: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn sync_primary_project<'a>(
        &'a mut self,
        entity: &'a EntityRef,
        project_id: Option<&'a str>,
        actor: &'a str,
        at: i64,
    ) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn replace_parsed_links<'a>(
        &'a mut self,
        entity: &'a EntityRef,
        links: &'a [NoteLinkRef],
        actor: &'a str,
        at: i64,
    ) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn delete_links_for_entity<'a>(&'a mut self, kind: EntityKind, id: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>>;

    fn commit(self: Box<Self>) -> ChannelBoxFuture<'static, Result<(), ApiError>>;
}

/// Narrow host port supplying clock, tasks, live state, attachments, and persistence for [`crate::channel::Chat`].
pub trait ChannelHost: Send + Sync + 'static {
    fn now(&self) -> i64;
    fn task(&self) -> &TaskGroup;
    fn mark_dirty(&self, mask: SliceMask);
    fn call_is_live(&self) -> bool;
    fn activate_live_call(&self) -> bool;
    fn publish_notice(&self, at: i64, level: NoticeLevel, message: String);
    fn attachment_path_of(&self, id: &str) -> PathBuf;
    fn find_attachment_async<'a>(&'a self, id: &'a str) -> ChannelBoxFuture<'a, Result<Option<Attachment>, ApiError>>;
    fn connector_accounts_in_channel_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>>;
    fn has_active_helpers_in_channel_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<bool, ApiError>>;

    fn begin_write_async(&self) -> ChannelBoxFuture<'_, Result<Box<dyn ChannelWriteTx>, ApiError>>;

    fn upsert_participant_async<'a>(&'a self, p: &'a ParticipantRow) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn add_participant_async<'a>(&'a self, id: &'a str, kind: &'a str, name: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn default_channel_id_async(&self) -> ChannelBoxFuture<'_, Result<Option<String>, ApiError>>;
    fn create_channel_async<'a>(
        &'a self,
        id: &'a str,
        is_default: bool,
        name: &'a str,
        description: Option<&'a str>,
        repo: Option<&'a str>,
        at: i64,
    ) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn add_member_async<'a>(&'a self, channel_id: &'a str, participant: &'a str, from: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;
    fn list_primary_thread_links_async(&self) -> ChannelBoxFuture<'_, Result<Vec<PrimaryThreadLink>, ApiError>>;
    fn settle_delivery_async<'a>(&'a self, id: i64, status: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>>;

    fn all_channels_async(&self) -> ChannelBoxFuture<'_, Result<Vec<ChannelRow>, ApiError>>;
    fn recent_channels_async(&self, n: i64) -> ChannelBoxFuture<'_, Result<Vec<ChannelRow>, ApiError>>;
    fn participants_async(&self) -> ChannelBoxFuture<'_, Result<Vec<ParticipantRow>, ApiError>>;
    fn read_cursor_async<'a>(&'a self, participant: &'a str, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<Option<i64>, ApiError>>;
    fn unread_of_async<'a>(&'a self, participant: &'a str, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<Vec<UnreadRow>, ApiError>>;
    fn topic_threads_in_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>>;

    fn message_by_id_async<'a>(&'a self, id: &'a str) -> ChannelBoxFuture<'a, Result<Option<MsgRow>, ApiError>>;
    fn message_by_number_async<'a>(&'a self, channel_id: &'a str, number: i64) -> ChannelBoxFuture<'a, Result<Option<MsgRow>, ApiError>>;
    fn user_mentions_async<'a>(&'a self, viewer: &'a str) -> ChannelBoxFuture<'a, Result<Vec<PlacedRow>, ApiError>>;
    fn messages_before_async<'a>(&'a self, channel_id: &'a str, number: i64, n: i64) -> ChannelBoxFuture<'a, Result<Vec<MsgRow>, ApiError>>;
    fn messages_after_async<'a>(&'a self, channel_id: &'a str, number: i64, n: i64) -> ChannelBoxFuture<'a, Result<Vec<MsgRow>, ApiError>>;
    fn messages_changed_after_async<'a>(&'a self, channel_id: &'a str, revision: i64, n: i64) -> ChannelBoxFuture<'a, Result<Vec<MsgRow>, ApiError>>;
    fn recent_reports_async(&self, n: i64) -> ChannelBoxFuture<'_, Result<Vec<MsgRow>, ApiError>>;
    fn reports_after_async<'a>(&'a self, after: &'a str, n: i64) -> ChannelBoxFuture<'a, Result<Vec<MsgRow>, ApiError>>;
    fn recent_duplicate_async<'a>(
        &'a self,
        sender: &'a str,
        channel_id: &'a str,
        body: &'a str,
        since: i64,
    ) -> ChannelBoxFuture<'a, Result<Option<String>, ApiError>>;
    fn dispatches_in_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>>;
    fn user_unread_async<'a>(&'a self, channel_id: &'a str, viewer: &'a str, read: i64) -> ChannelBoxFuture<'a, Result<i64, ApiError>>;
    fn user_unread_batch_async<'a>(&'a self, channel_ids: &'a [String], viewer: &'a str) -> ChannelBoxFuture<'a, Result<HashMap<String, i64>, ApiError>>;
    fn message_bodies_by_ids_async<'a>(&'a self, ids: &'a [String]) -> ChannelBoxFuture<'a, Result<HashMap<String, String>, ApiError>>;
    fn messages_by_channel_numbers_async<'a>(&'a self, pairs: &'a [(&'a str, i64)]) -> ChannelBoxFuture<'a, Result<HashMap<String, MsgRow>, ApiError>>;
    fn latest_number_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>>;
    fn callers_of_async<'a>(&'a self, speaker: &'a str, channel_id: &'a str, before: &'a str, n: i64) -> ChannelBoxFuture<'a, Result<Vec<String>, ApiError>>;
    fn unseen_in_async<'a>(&'a self, channel_id: &'a str, participant: &'a str) -> ChannelBoxFuture<'a, Result<Vec<String>, ApiError>>;
    fn notice_since_user_async<'a>(&'a self, channel_id: &'a str, code: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>>;
    fn pinned_in_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<Vec<MsgRow>, ApiError>>;
    fn search_messages_async<'a>(&'a self, params: &'a SearchParams<'a>) -> ChannelBoxFuture<'a, Result<Vec<PlacedRow>, ApiError>>;
    fn notification_receipt_async<'a>(&'a self, id: &'a str, viewer: &'a str) -> ChannelBoxFuture<'a, Result<MessageReceipt, ApiError>>;
    fn user_read_reports_async<'a>(&'a self, viewer: &'a str) -> ChannelBoxFuture<'a, Result<Vec<ReadReport>, ApiError>>;
    fn pending_deliveries_all_async(&self) -> ChannelBoxFuture<'_, Result<Vec<DeliveryRow>, ApiError>>;
    fn pending_deliveries_for_recipient_async<'a>(
        &'a self,
        recipient_kind: &'a str,
        recipient_id: &'a str,
        max_id: i64,
    ) -> ChannelBoxFuture<'a, Result<Vec<DeliveryRow>, ApiError>>;
    fn delivery_is_pending_async(&self, id: i64) -> ChannelBoxFuture<'_, Result<bool, ApiError>>;
    fn pending_deliveries_for_message_async<'a>(&'a self, message_id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>>;
    fn message_locations_async<'a>(&'a self, ids: &'a [String]) -> ChannelBoxFuture<'a, Result<HashMap<String, MessageLocation>, ApiError>>;
}

/// Deferred post-commit side-effects fired only after [`ChannelWriteTx::commit`] succeeds.
#[derive(Default)]
pub(super) struct PostCommitHooks {
    hooks: Vec<Box<dyn FnOnce() + Send>>,
}

impl PostCommitHooks {
    pub(super) fn new() -> Self {
        Self::default()
    }

    pub(super) fn on_commit(&mut self, hook: impl FnOnce() + Send + 'static) {
        self.hooks.push(Box::new(hook));
    }

    pub(super) fn fire(self) {
        for hook in self.hooks {
            hook();
        }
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
            let now = crate::now_ms();
            if let Some(done) = seen.1.get(&key).filter(|(expires, _)| *expires > now).map(|(_, done)| done.clone()) {
                return Ok(done);
            }
            let done = work.await?;
            seen.0.retain(|k| k != &key);
            seen.0.push(key.clone());
            seen.1.insert(key, (crate::now_ms() + REQUEST_KEY_TTL_MS, done.clone()));
            while seen.0.len() > REQUEST_KEYS_KEPT {
                let old = seen.0.remove(0);
                seen.1.remove(&old);
            }
            Ok(done)
        }
    }
}
