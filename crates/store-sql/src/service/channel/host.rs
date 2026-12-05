//! Direct [`ChannelWriteTx`] and [`ChannelHost`] implementations backed by [`Service`].

use std::collections::HashMap;
use std::future::Future;
use std::path::PathBuf;
use std::pin::Pin;
use std::sync::Arc;

use v_core::task::TaskGroup;
use vibevalley_core::SliceMask;
use vibevalley_protocol::{ApiError, Attachment, EntityKind, EntityRef, NoteLinkRef, NoticeLevel, RelationKind};

use crate::store_types::{ChannelRow, DeliveryRow, MsgRow, NewDelivery, NewMessage, NewThread, ParticipantRow, PlacedRow, SearchParams, UnreadRow};

use super::super::{Service, Tx, internal_db, link};
use super::{message, participant, room};

pub type ChannelBoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;
pub type PrimaryThreadLink = (String, String, String);
pub type MessageReceipt = Option<(Option<i64>, bool)>;
pub type ReadReport = (String, i64, i64);
pub type MessageLocation = (String, i64);

/// Interactive write transaction port staged alongside `ChatModel`.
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

/// Narrow host port supplying clock, tasks, live state, attachments, and persistence for `Chat`.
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
    fn user_read_reports<'a>(&'a self, viewer: &'a str) -> ChannelBoxFuture<'a, Result<Vec<ReadReport>, ApiError>>;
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

/// Non-persistence host callbacks required by [`SqlChannelHost`].
pub trait ChannelEnv: Send + Sync + 'static {
    fn now(&self) -> i64;
    fn task(&self) -> &TaskGroup;
    fn mark_dirty(&self, mask: SliceMask);
    fn call_is_live(&self) -> bool;
    fn activate_live_call(&self) -> bool;
    fn publish_notice(&self, at: i64, level: NoticeLevel, message: String);
    fn attachment_path_of(&self, id: &str) -> PathBuf;
}

/// Interactive write transaction implementing [`ChannelWriteTx`] directly on [`Tx`].
pub struct SqlChannelWriteTx {
    service: Arc<Service>,
    tx: Option<Tx>,
}

impl SqlChannelWriteTx {
    pub fn new(service: Arc<Service>, tx: Tx) -> Self {
        Self { service, tx: Some(tx) }
    }

    fn tx(&self) -> &Tx {
        self.tx.as_ref().expect("channel tx active")
    }
}

impl ChannelWriteTx for SqlChannelWriteTx {
    fn remove_member<'a>(&'a mut self, channel_id: &'a str, participant_id: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            participant::mark_member_left_impl(self.tx(), Some(channel_id), participant_id, at)
                .await
                .map_err(internal_db)
        })
    }

    fn remove_from_all<'a>(&'a mut self, participant_id: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            participant::mark_member_left_impl(self.tx(), None, participant_id, at)
                .await
                .map_err(internal_db)
        })
    }

    super::super::delegate_async_port! {
        tx = tx,
        future = ChannelBoxFuture,
        err = ApiError,
        map_err = internal_db;

        fn clear_default(&mut self) -> () => room::clear_default_impl;
        fn create_channel<'a>(&'a mut self, id: &'a str, is_default: bool, name: &'a str, description: Option<&'a str>, repo: Option<&'a str>, at: i64) -> () => room::create_channel_impl;
        fn create_direct<'a>(&'a mut self, id: &'a str, at: i64) -> () => room::create_direct_impl;
        fn make_default<'a>(&'a mut self, id: &'a str) -> () => room::make_default_impl;
        fn update_channel<'a>(&'a mut self, id: &'a str, description: Option<&'a str>, repo: Option<&'a str>) -> () => room::update_channel_impl;
        fn create_thread<'a>(&'a mut self, thread: &'a NewThread<'a>) -> () => room::create_thread_impl;
        fn touch_channel<'a>(&'a mut self, id: &'a str, number: i64) -> () => room::touch_channel_impl;
        fn bump_revision<'a>(&'a mut self, id: &'a str) -> i64 => room::bump_revision_impl;
        fn rename_channel<'a>(&'a mut self, id: &'a str, name: Option<&'a str>) -> () => room::rename_channel_impl;
        fn set_category<'a>(&'a mut self, id: &'a str, category: Option<&'a str>) -> () => room::set_category_impl;
        fn place_channel<'a>(&'a mut self, id: &'a str, position: i64) -> () => room::place_channel_impl;
        fn set_archived<'a>(&'a mut self, id: &'a str, at: Option<i64>) -> () => room::set_archived_impl;
        fn set_notify<'a>(&'a mut self, id: &'a str, notify: &'a str) -> () => room::set_notify_impl;
        fn delete_channel<'a>(&'a mut self, id: &'a str) -> () => room::delete_channel_impl;

        fn upsert_participant<'a>(&'a mut self, p: &'a ParticipantRow) -> () => participant::upsert_directory_and_optional_room_impl;
        fn participant_left<'a>(&'a mut self, id: &'a str, at: i64) -> () => participant::participant_left_impl;
        fn add_member<'a>(&'a mut self, channel_id: &'a str, participant_id: &'a str, from: i64, is_home: bool) -> () => participant::add_member_impl;
        fn insert_mention<'a>(&'a mut self, message_id: &'a str, target: &'a str) -> () => participant::insert_mention_impl;
        fn delete_mentions_for_message<'a>(&'a mut self, message_id: &'a str) -> () => participant::delete_mentions_for_message_impl;
        fn set_read_cursor<'a>(&'a mut self, participant_id: &'a str, channel_id: &'a str, upto: i64, at: i64) -> () => participant::set_read_cursor_impl;
        fn mark_unread<'a>(&'a mut self, participant_id: &'a str, channel_id: &'a str, upto: i64, at: i64) -> () => participant::mark_unread_impl;

        fn insert_message<'a>(&'a mut self, msg: &'a NewMessage<'a>) -> i64 => message::insert_message_impl;
        fn message_by_send_key<'a>(&'a mut self, sender: &'a str, key: &'a str) -> Option<MsgRow> => message::message_by_send_key_impl;
        fn edit_message<'a>(&'a mut self, id: &'a str, body: &'a str, at: i64, revision: i64) -> () => message::edit_message_impl;
        fn delete_message<'a>(&'a mut self, id: &'a str, at: i64, revision: i64) -> () => message::delete_message_impl;
        fn set_reactions<'a>(&'a mut self, id: &'a str, reactions: Option<&'a str>, revision: i64) -> () => message::set_reactions_impl;
        fn set_pinned<'a>(&'a mut self, id: &'a str, at: Option<i64>, revision: i64) -> () => message::set_pinned_impl;
        fn set_meta<'a>(&'a mut self, id: &'a str, meta: Option<&'a str>, revision: i64) -> () => message::set_meta_impl;

        fn insert_delivery<'a>(&'a mut self, delivery: &'a NewDelivery<'a>) -> i64 => message::insert_delivery_impl;
        fn withdraw_deliveries_for_message<'a>(&'a mut self, message_id: &'a str, at: i64) -> () => message::withdraw_deliveries_for_message_impl;
        fn withdraw_deliveries_for_recipient<'a>(&'a mut self, recipient_kind: &'a str, recipient_id: &'a str, at: i64) -> () => message::withdraw_deliveries_for_recipient_impl;

        fn set_primary_thread<'a>(&'a mut self, issue_id: &'a str, channel_id: &'a str, at: i64) -> () => link::set_primary_thread;
        fn sync_primary_project<'a>(&'a mut self, entity: &'a EntityRef, project_id: Option<&'a str>, actor: &'a str, at: i64) -> () => link::sync_primary_project_conn;
        fn replace_parsed_links<'a>(&'a mut self, entity: &'a EntityRef, links: &'a [NoteLinkRef], actor: &'a str, at: i64) -> () => link::replace_parsed_links_conn;
        fn delete_links_for_entity<'a>(&'a mut self, kind: EntityKind, id: &'a str) -> () => link::delete_for_entity_conn;
    }

    fn commit(mut self: Box<Self>) -> ChannelBoxFuture<'static, Result<(), ApiError>> {
        Box::pin(async move {
            let tx = self.tx.take().expect("channel tx active");
            self.service.commit_tx(tx).await.map_err(internal_db)
        })
    }
}

/// Direct [`ChannelHost`] implementation backed by [`Service`] and [`ChannelEnv`].
pub struct SqlChannelHost<E> {
    service: Arc<Service>,
    env: E,
}

impl<E> SqlChannelHost<E> {
    pub fn new(service: Arc<Service>, env: E) -> Self {
        Self { service, env }
    }
}

impl<E: ChannelEnv> ChannelHost for SqlChannelHost<E> {
    fn now(&self) -> i64 {
        self.env.now()
    }

    fn task(&self) -> &TaskGroup {
        self.env.task()
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.env.mark_dirty(mask);
    }

    fn call_is_live(&self) -> bool {
        self.env.call_is_live()
    }

    fn activate_live_call(&self) -> bool {
        self.env.activate_live_call()
    }

    fn publish_notice(&self, at: i64, level: NoticeLevel, message: String) {
        self.env.publish_notice(at, level, message);
    }

    fn attachment_path_of(&self, id: &str) -> PathBuf {
        self.env.attachment_path_of(id)
    }

    super::super::delegate_async_port! {
        target = self.service.storage,
        future = ChannelBoxFuture,
        err = ApiError,
        map_err = internal_db;

        fn find_attachment_async<'a>(&'a self, id: &'a str) -> Option<Attachment> => find_attachment;
    }

    super::super::delegate_async_port! {
        target = self.service.connector,
        future = ChannelBoxFuture,
        err = ApiError,
        map_err = internal_db;

        fn connector_accounts_in_channel_async<'a>(&'a self, channel_id: &'a str) -> i64 => accounts_in;
    }

    fn has_active_helpers_in_channel_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<bool, ApiError>> {
        Box::pin(async move {
            let sessions = self.service.session.all().await.map_err(internal_db)?;
            Ok(sessions
                .iter()
                .any(|x| (x.is_board_worker() || x.is_direct_talker()) && x.channel_id() == Some(channel_id)))
        })
    }

    fn begin_write_async(&self) -> ChannelBoxFuture<'_, Result<Box<dyn ChannelWriteTx>, ApiError>> {
        Box::pin(async move {
            let tx = self.service.begin_tx().await.map_err(internal_db)?;
            Ok(Box::new(SqlChannelWriteTx::new(self.service.clone(), tx)) as Box<dyn ChannelWriteTx>)
        })
    }

    fn list_primary_thread_links_async(&self) -> ChannelBoxFuture<'_, Result<Vec<PrimaryThreadLink>, ApiError>> {
        Box::pin(async move { self.service.link.list_links_by_kind(RelationKind::PrimaryThread).await.map_err(internal_db) })
    }

    super::super::delegate_async_port! {
        target = self.service.channel,
        future = ChannelBoxFuture,
        err = ApiError,
        map_err = internal_db;

        fn default_channel_id_async(&self) -> Option<String> => default_id;
        fn all_channels_async(&self) -> Vec<ChannelRow> => all_channels;
        fn recent_channels_async(&self, n: i64) -> Vec<ChannelRow> => recent_channels;
        fn participants_async(&self) -> Vec<ParticipantRow> => participants;
        fn recent_reports_async(&self, n: i64) -> Vec<MsgRow> => recent_reports;
        fn pending_deliveries_all_async(&self) -> Vec<DeliveryRow> => pending_deliveries_all;
        fn delivery_is_pending_async(&self, id: i64) -> bool => delivery_is_pending;
        fn upsert_participant_async<'a>(&'a self, p: &'a ParticipantRow) -> () => upsert_participant;
        fn add_participant_async<'a>(&'a self, id: &'a str, kind: &'a str, name: &'a str, at: i64) -> () => add_participant;
        fn create_channel_async<'a>(&'a self, id: &'a str, is_default: bool, name: &'a str, description: Option<&'a str>, repo: Option<&'a str>, at: i64) -> () => create_channel;
        fn add_member_async<'a>(&'a self, channel_id: &'a str, participant: &'a str, from: i64) -> () => add_member;
        fn settle_delivery_async<'a>(&'a self, id: i64, status: &'a str, at: i64) -> () => settle_delivery;
        fn read_cursor_async<'a>(&'a self, participant: &'a str, channel_id: &'a str) -> Option<i64> => read_cursor;
        fn unread_of_async<'a>(&'a self, participant: &'a str, channel_id: &'a str) -> Vec<UnreadRow> => unread_of;
        fn topic_threads_in_async<'a>(&'a self, channel_id: &'a str) -> i64 => topic_threads_in;
        fn message_by_id_async<'a>(&'a self, id: &'a str) -> Option<MsgRow> => message_by_id;
        fn message_by_number_async<'a>(&'a self, channel_id: &'a str, number: i64) -> Option<MsgRow> => message_by_number;
        fn user_mentions_async<'a>(&'a self, viewer: &'a str) -> Vec<PlacedRow> => user_mentions;
        fn messages_before_async<'a>(&'a self, channel_id: &'a str, number: i64, n: i64) -> Vec<MsgRow> => messages_before;
        fn messages_after_async<'a>(&'a self, channel_id: &'a str, number: i64, n: i64) -> Vec<MsgRow> => messages_after;
        fn messages_changed_after_async<'a>(&'a self, channel_id: &'a str, revision: i64, n: i64) -> Vec<MsgRow> => messages_changed_after;
        fn reports_after_async<'a>(&'a self, after: &'a str, n: i64) -> Vec<MsgRow> => reports_after;
        fn recent_duplicate_async<'a>(&'a self, sender: &'a str, channel_id: &'a str, body: &'a str, since: i64) -> Option<String> => recent_duplicate;
        fn dispatches_in_async<'a>(&'a self, channel_id: &'a str) -> i64 => dispatches_in;
        fn user_unread_async<'a>(&'a self, channel_id: &'a str, viewer: &'a str, read: i64) -> i64 => user_unread;
        fn user_unread_batch_async<'a>(&'a self, channel_ids: &'a [String], viewer: &'a str) -> HashMap<String, i64> => user_unread_batch;
        fn message_bodies_by_ids_async<'a>(&'a self, ids: &'a [String]) -> HashMap<String, String> => message_bodies_by_ids;
        fn messages_by_channel_numbers_async<'a>(&'a self, pairs: &'a [(&'a str, i64)]) -> HashMap<String, MsgRow> => messages_by_channel_numbers;
        fn latest_number_async<'a>(&'a self, channel_id: &'a str) -> i64 => latest_number;
        fn callers_of_async<'a>(&'a self, speaker: &'a str, channel_id: &'a str, before: &'a str, n: i64) -> Vec<String> => callers_of;
        fn unseen_in_async<'a>(&'a self, channel_id: &'a str, participant: &'a str) -> Vec<String> => unseen_in;
        fn notice_since_user_async<'a>(&'a self, channel_id: &'a str, code: &'a str) -> i64 => notice_since_user;
        fn pinned_in_async<'a>(&'a self, channel_id: &'a str) -> Vec<MsgRow> => pinned_in;
        fn search_messages_async<'a>(&'a self, params: &'a SearchParams<'a>) -> Vec<PlacedRow> => search_messages;
        fn notification_receipt_async<'a>(&'a self, id: &'a str, viewer: &'a str) -> MessageReceipt => notification_receipt;
        fn user_read_reports<'a>(&'a self, viewer: &'a str) -> Vec<ReadReport> => user_read_reports;
        fn pending_deliveries_for_recipient_async<'a>(&'a self, recipient_kind: &'a str, recipient_id: &'a str, max_id: i64) -> Vec<DeliveryRow> => pending_deliveries_for_recipient;
        fn pending_deliveries_for_message_async<'a>(&'a self, message_id: &'a str) -> i64 => pending_deliveries_for_message;
        fn message_locations_async<'a>(&'a self, ids: &'a [String]) -> HashMap<String, MessageLocation> => message_locations;
    }
}
