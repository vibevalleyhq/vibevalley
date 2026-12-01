//! Server adapter for [`vibevalley_work::channel`], bridging [`Chat`] to
//! `Context`, `Service`/`Tx`, and `Storage`.

use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{ApiError, Attachment, CallState, EntityKind, EntityRef, NoteLinkRef, NoticeLevel};
pub use vibevalley_work::channel::*;
use vibevalley_work::store_types::{ChannelRow, DeliveryRow, MsgRow, NewDelivery, NewMessage, NewThread, ParticipantRow, PlacedRow, SearchParams, UnreadRow};

use crate::context::Context;
use crate::service::{EntityLinkService, Service, Tx, internal_db};
use crate::storage::Storage;

struct ServerChannelWriteTx {
    service: Arc<Service>,
    tx: Option<Tx>,
}

impl ServerChannelWriteTx {
    fn tx(&self) -> &Tx {
        self.tx.as_ref().expect("channel tx active")
    }
}

impl ChannelWriteTx for ServerChannelWriteTx {
    fn create_channel<'a>(
        &'a mut self,
        id: &'a str,
        is_default: bool,
        name: &'a str,
        description: Option<&'a str>,
        repo: Option<&'a str>,
        at: i64,
    ) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .create_channel_in_tx(self.tx(), id, is_default, name, description, repo, at)
                .await
                .map_err(internal_db)
        })
    }

    fn create_direct<'a>(&'a mut self, id: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.create_direct_in_tx(self.tx(), id, at).await.map_err(internal_db) })
    }

    fn clear_default(&mut self) -> ChannelBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.clear_default_in_tx(self.tx()).await.map_err(internal_db) })
    }

    fn make_default<'a>(&'a mut self, id: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.make_default_in_tx(self.tx(), id).await.map_err(internal_db) })
    }

    fn update_channel<'a>(&'a mut self, id: &'a str, description: Option<&'a str>, repo: Option<&'a str>) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .update_channel_in_tx(self.tx(), id, description, repo)
                .await
                .map_err(internal_db)
        })
    }

    fn create_thread<'a>(&'a mut self, thread: &'a NewThread<'a>) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.create_thread_in_tx(self.tx(), thread).await.map_err(internal_db) })
    }

    fn touch_channel<'a>(&'a mut self, id: &'a str, number: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.touch_channel_in_tx(self.tx(), id, number).await.map_err(internal_db) })
    }

    fn bump_revision<'a>(&'a mut self, id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move { self.service.channel.bump_revision_in_tx(self.tx(), id).await.map_err(internal_db) })
    }

    fn rename_channel<'a>(&'a mut self, id: &'a str, name: Option<&'a str>) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.rename_channel_in_tx(self.tx(), id, name).await.map_err(internal_db) })
    }

    fn set_category<'a>(&'a mut self, id: &'a str, category: Option<&'a str>) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.set_category_in_tx(self.tx(), id, category).await.map_err(internal_db) })
    }

    fn place_channel<'a>(&'a mut self, id: &'a str, position: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.place_channel_in_tx(self.tx(), id, position).await.map_err(internal_db) })
    }

    fn set_archived<'a>(&'a mut self, id: &'a str, at: Option<i64>) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.set_archived_in_tx(self.tx(), id, at).await.map_err(internal_db) })
    }

    fn set_notify<'a>(&'a mut self, id: &'a str, notify: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.set_notify_in_tx(self.tx(), id, notify).await.map_err(internal_db) })
    }

    fn delete_channel<'a>(&'a mut self, id: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.delete_channel_in_tx(self.tx(), id).await.map_err(internal_db) })
    }

    fn upsert_participant<'a>(&'a mut self, p: &'a ParticipantRow) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.upsert_participant_in_tx(self.tx(), p).await.map_err(internal_db) })
    }

    fn participant_left<'a>(&'a mut self, id: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.participant_left_in_tx(self.tx(), id, at).await.map_err(internal_db) })
    }

    fn add_member<'a>(&'a mut self, channel_id: &'a str, participant: &'a str, from: i64, is_home: bool) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .add_member_in_tx(self.tx(), channel_id, participant, from, is_home)
                .await
                .map_err(internal_db)
        })
    }

    fn remove_member<'a>(&'a mut self, channel_id: &'a str, participant: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .remove_member_in_tx(self.tx(), channel_id, participant, at)
                .await
                .map_err(internal_db)
        })
    }

    fn remove_from_all<'a>(&'a mut self, participant: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .remove_from_all_in_tx(self.tx(), participant, at)
                .await
                .map_err(internal_db)
        })
    }

    fn insert_mention<'a>(&'a mut self, message: &'a str, target: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.insert_mention_in_tx(self.tx(), message, target).await.map_err(internal_db) })
    }

    fn delete_mentions_for_message<'a>(&'a mut self, message: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .delete_mentions_for_message_in_tx(self.tx(), message)
                .await
                .map_err(internal_db)
        })
    }

    fn set_read_cursor<'a>(&'a mut self, participant: &'a str, channel_id: &'a str, upto: i64, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .set_read_cursor_in_tx(self.tx(), participant, channel_id, upto, at)
                .await
                .map_err(internal_db)
        })
    }

    fn mark_unread<'a>(&'a mut self, participant: &'a str, channel_id: &'a str, upto: i64, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .mark_unread_in_tx(self.tx(), participant, channel_id, upto, at)
                .await
                .map_err(internal_db)
        })
    }

    fn insert_message<'a>(&'a mut self, msg: &'a NewMessage<'a>) -> ChannelBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move { self.service.channel.insert_message_in_tx(self.tx(), msg).await.map_err(internal_db) })
    }

    fn message_by_send_key<'a>(&'a mut self, sender: &'a str, key: &'a str) -> ChannelBoxFuture<'a, Result<Option<MsgRow>, ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .message_by_send_key_in_tx(self.tx(), sender, key)
                .await
                .map_err(internal_db)
        })
    }

    fn edit_message<'a>(&'a mut self, id: &'a str, body: &'a str, at: i64, revision: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .edit_message_in_tx(self.tx(), id, body, at, revision)
                .await
                .map_err(internal_db)
        })
    }

    fn delete_message<'a>(&'a mut self, id: &'a str, at: i64, revision: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .delete_message_in_tx(self.tx(), id, at, revision)
                .await
                .map_err(internal_db)
        })
    }

    fn set_reactions<'a>(&'a mut self, id: &'a str, reactions: Option<&'a str>, revision: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .set_reactions_in_tx(self.tx(), id, reactions, revision)
                .await
                .map_err(internal_db)
        })
    }

    fn set_pinned<'a>(&'a mut self, id: &'a str, at: Option<i64>, revision: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.set_pinned_in_tx(self.tx(), id, at, revision).await.map_err(internal_db) })
    }

    fn set_meta<'a>(&'a mut self, id: &'a str, meta: Option<&'a str>, revision: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.channel.set_meta_in_tx(self.tx(), id, meta, revision).await.map_err(internal_db) })
    }

    fn insert_delivery<'a>(&'a mut self, delivery: &'a NewDelivery<'a>) -> ChannelBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move { self.service.channel.insert_delivery_in_tx(self.tx(), delivery).await.map_err(internal_db) })
    }

    fn withdraw_deliveries_for_message<'a>(&'a mut self, message_id: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .withdraw_deliveries_for_message_in_tx(self.tx(), message_id, at)
                .await
                .map_err(internal_db)
        })
    }

    fn withdraw_deliveries_for_recipient<'a>(
        &'a mut self,
        recipient_kind: &'a str,
        recipient_id: &'a str,
        at: i64,
    ) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .channel
                .withdraw_deliveries_for_recipient_in_tx(self.tx(), recipient_kind, recipient_id, at)
                .await
                .map_err(internal_db)
        })
    }

    fn set_primary_thread<'a>(&'a mut self, issue_id: &'a str, channel_id: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            EntityLinkService::set_primary_thread_in_tx(self.tx(), issue_id, channel_id, at)
                .await
                .map_err(internal_db)
        })
    }

    fn sync_primary_project<'a>(
        &'a mut self,
        entity: &'a EntityRef,
        project_id: Option<&'a str>,
        actor: &'a str,
        at: i64,
    ) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .link
                .sync_primary_project_in_tx(self.tx(), entity, project_id, actor, at)
                .await
                .map_err(internal_db)
        })
    }

    fn replace_parsed_links<'a>(
        &'a mut self,
        entity: &'a EntityRef,
        links: &'a [NoteLinkRef],
        actor: &'a str,
        at: i64,
    ) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.service
                .link
                .replace_parsed_links_in_tx(self.tx(), entity, links, actor, at)
                .await
                .map_err(internal_db)
        })
    }

    fn delete_links_for_entity<'a>(&'a mut self, kind: EntityKind, id: &'a str) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.link.delete_for_entity_in_tx(self.tx(), kind, id).await.map_err(internal_db) })
    }

    fn commit(mut self: Box<Self>) -> ChannelBoxFuture<'static, Result<(), ApiError>> {
        Box::pin(async move {
            let tx = self.tx.take().expect("channel tx active");
            self.service.commit_tx(tx).await.map_err(internal_db)
        })
    }
}

struct ServerChannelHost {
    ctx: Arc<Context>,
    storage: Arc<Storage>,
}

impl ChannelHost for ServerChannelHost {
    fn now(&self) -> i64 {
        self.ctx.now()
    }

    fn task(&self) -> &TaskGroup {
        &self.ctx.task
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn call_is_live(&self) -> bool {
        self.ctx.live.call_snapshot().0 == CallState::Live
    }

    fn activate_live_call(&self) -> bool {
        self.ctx.live.set_call(CallState::Live, String::new())
    }

    fn publish_notice(&self, at: i64, level: NoticeLevel, message: String) {
        self.ctx.live.publish_notice(at, level, message);
    }

    fn attachment_path_of(&self, id: &str) -> PathBuf {
        self.storage.path_of(id)
    }

    fn find_attachment_async<'a>(&'a self, id: &'a str) -> ChannelBoxFuture<'a, Result<Option<Attachment>, ApiError>> {
        Box::pin(async move { self.ctx.service.storage.find_attachment(id).await.map_err(internal_db) })
    }

    fn connector_accounts_in_channel_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move { self.ctx.service.connector.accounts_in(channel_id).await.map_err(internal_db) })
    }

    fn has_active_helpers_in_channel_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<bool, ApiError>> {
        Box::pin(async move {
            let sessions = self.ctx.service.session.all().await.map_err(internal_db)?;
            Ok(sessions
                .iter()
                .any(|x| (x.is_board_worker() || x.is_direct_talker()) && x.channel_id() == Some(channel_id)))
        })
    }

    fn begin_write_async(&self) -> ChannelBoxFuture<'_, Result<Box<dyn ChannelWriteTx>, ApiError>> {
        Box::pin(async move {
            let tx = self.ctx.service.begin_tx().await.map_err(internal_db)?;
            Ok(Box::new(ServerChannelWriteTx {
                service: self.ctx.service.clone(),
                tx: Some(tx),
            }) as Box<dyn ChannelWriteTx>)
        })
    }

    fn upsert_participant_async<'a>(&'a self, p: &'a ParticipantRow) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.channel.upsert_participant(p).await.map_err(internal_db) })
    }

    fn add_participant_async<'a>(&'a self, id: &'a str, kind: &'a str, name: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.channel.add_participant(id, kind, name, at).await.map_err(internal_db) })
    }

    fn default_channel_id_async(&self) -> ChannelBoxFuture<'_, Result<Option<String>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.default_id().await.map_err(internal_db) })
    }

    fn create_channel_async<'a>(
        &'a self,
        id: &'a str,
        is_default: bool,
        name: &'a str,
        description: Option<&'a str>,
        repo: Option<&'a str>,
        at: i64,
    ) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.ctx
                .service
                .channel
                .create_channel(id, is_default, name, description, repo, at)
                .await
                .map_err(internal_db)
        })
    }

    fn add_member_async<'a>(&'a self, channel_id: &'a str, participant: &'a str, from: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.channel.add_member(channel_id, participant, from).await.map_err(internal_db) })
    }

    fn list_primary_thread_links_async(&self) -> ChannelBoxFuture<'_, Result<Vec<PrimaryThreadLink>, ApiError>> {
        Box::pin(async move {
            self.ctx
                .service
                .link
                .list_links_by_kind(vibevalley_protocol::RelationKind::PrimaryThread)
                .await
                .map_err(internal_db)
        })
    }

    fn settle_delivery_async<'a>(&'a self, id: i64, status: &'a str, at: i64) -> ChannelBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.channel.settle_delivery(id, status, at).await.map_err(internal_db) })
    }

    fn all_channels_async(&self) -> ChannelBoxFuture<'_, Result<Vec<ChannelRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.all_channels().await.map_err(internal_db) })
    }

    fn recent_channels_async(&self, n: i64) -> ChannelBoxFuture<'_, Result<Vec<ChannelRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.recent_channels(n).await.map_err(internal_db) })
    }

    fn participants_async(&self) -> ChannelBoxFuture<'_, Result<Vec<ParticipantRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.participants().await.map_err(internal_db) })
    }

    fn read_cursor_async<'a>(&'a self, participant: &'a str, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<Option<i64>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.read_cursor(participant, channel_id).await.map_err(internal_db) })
    }

    fn unread_of_async<'a>(&'a self, participant: &'a str, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<Vec<UnreadRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.unread_of(participant, channel_id).await.map_err(internal_db) })
    }

    fn topic_threads_in_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.topic_threads_in(channel_id).await.map_err(internal_db) })
    }

    fn message_by_id_async<'a>(&'a self, id: &'a str) -> ChannelBoxFuture<'a, Result<Option<MsgRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.message_by_id(id).await.map_err(internal_db) })
    }

    fn message_by_number_async<'a>(&'a self, channel_id: &'a str, number: i64) -> ChannelBoxFuture<'a, Result<Option<MsgRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.message_by_number(channel_id, number).await.map_err(internal_db) })
    }

    fn user_mentions_async<'a>(&'a self, viewer: &'a str) -> ChannelBoxFuture<'a, Result<Vec<PlacedRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.user_mentions(viewer).await.map_err(internal_db) })
    }

    fn messages_before_async<'a>(&'a self, channel_id: &'a str, number: i64, n: i64) -> ChannelBoxFuture<'a, Result<Vec<MsgRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.messages_before(channel_id, number, n).await.map_err(internal_db) })
    }

    fn messages_after_async<'a>(&'a self, channel_id: &'a str, number: i64, n: i64) -> ChannelBoxFuture<'a, Result<Vec<MsgRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.messages_after(channel_id, number, n).await.map_err(internal_db) })
    }

    fn messages_changed_after_async<'a>(&'a self, channel_id: &'a str, revision: i64, n: i64) -> ChannelBoxFuture<'a, Result<Vec<MsgRow>, ApiError>> {
        Box::pin(async move {
            self.ctx
                .service
                .channel
                .messages_changed_after(channel_id, revision, n)
                .await
                .map_err(internal_db)
        })
    }

    fn recent_reports_async(&self, n: i64) -> ChannelBoxFuture<'_, Result<Vec<MsgRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.recent_reports(n).await.map_err(internal_db) })
    }

    fn reports_after_async<'a>(&'a self, after: &'a str, n: i64) -> ChannelBoxFuture<'a, Result<Vec<MsgRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.reports_after(after, n).await.map_err(internal_db) })
    }

    fn recent_duplicate_async<'a>(
        &'a self,
        sender: &'a str,
        channel_id: &'a str,
        body: &'a str,
        since: i64,
    ) -> ChannelBoxFuture<'a, Result<Option<String>, ApiError>> {
        Box::pin(async move {
            self.ctx
                .service
                .channel
                .recent_duplicate(sender, channel_id, body, since)
                .await
                .map_err(internal_db)
        })
    }

    fn dispatches_in_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.dispatches_in(channel_id).await.map_err(internal_db) })
    }

    fn user_unread_async<'a>(&'a self, channel_id: &'a str, viewer: &'a str, read: i64) -> ChannelBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.user_unread(channel_id, viewer, read).await.map_err(internal_db) })
    }

    fn user_unread_batch_async<'a>(&'a self, channel_ids: &'a [String], viewer: &'a str) -> ChannelBoxFuture<'a, Result<HashMap<String, i64>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.user_unread_batch(channel_ids, viewer).await.map_err(internal_db) })
    }

    fn message_bodies_by_ids_async<'a>(&'a self, ids: &'a [String]) -> ChannelBoxFuture<'a, Result<HashMap<String, String>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.message_bodies_by_ids(ids).await.map_err(internal_db) })
    }

    fn messages_by_channel_numbers_async<'a>(&'a self, pairs: &'a [(&'a str, i64)]) -> ChannelBoxFuture<'a, Result<HashMap<String, MsgRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.messages_by_channel_numbers(pairs).await.map_err(internal_db) })
    }

    fn latest_number_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.latest_number(channel_id).await.map_err(internal_db) })
    }

    fn callers_of_async<'a>(&'a self, speaker: &'a str, channel_id: &'a str, before: &'a str, n: i64) -> ChannelBoxFuture<'a, Result<Vec<String>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.callers_of(speaker, channel_id, before, n).await.map_err(internal_db) })
    }

    fn unseen_in_async<'a>(&'a self, channel_id: &'a str, participant: &'a str) -> ChannelBoxFuture<'a, Result<Vec<String>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.unseen_in(channel_id, participant).await.map_err(internal_db) })
    }

    fn notice_since_user_async<'a>(&'a self, channel_id: &'a str, code: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.notice_since_user(channel_id, code).await.map_err(internal_db) })
    }

    fn pinned_in_async<'a>(&'a self, channel_id: &'a str) -> ChannelBoxFuture<'a, Result<Vec<MsgRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.pinned_in(channel_id).await.map_err(internal_db) })
    }

    fn search_messages_async<'a>(&'a self, params: &'a SearchParams<'a>) -> ChannelBoxFuture<'a, Result<Vec<PlacedRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.search_messages(params).await.map_err(internal_db) })
    }

    fn notification_receipt_async<'a>(&'a self, id: &'a str, viewer: &'a str) -> ChannelBoxFuture<'a, Result<MessageReceipt, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.notification_receipt(id, viewer).await.map_err(internal_db) })
    }

    fn user_read_reports_async<'a>(&'a self, viewer: &'a str) -> ChannelBoxFuture<'a, Result<Vec<ReadReport>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.user_read_reports(viewer).await.map_err(internal_db) })
    }

    fn pending_deliveries_all_async(&self) -> ChannelBoxFuture<'_, Result<Vec<DeliveryRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.pending_deliveries_all().await.map_err(internal_db) })
    }

    fn pending_deliveries_for_recipient_async<'a>(
        &'a self,
        recipient_kind: &'a str,
        recipient_id: &'a str,
        max_id: i64,
    ) -> ChannelBoxFuture<'a, Result<Vec<DeliveryRow>, ApiError>> {
        Box::pin(async move {
            self.ctx
                .service
                .channel
                .pending_deliveries_for_recipient(recipient_kind, recipient_id, max_id)
                .await
                .map_err(internal_db)
        })
    }

    fn delivery_is_pending_async(&self, id: i64) -> ChannelBoxFuture<'_, Result<bool, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.delivery_is_pending(id).await.map_err(internal_db) })
    }

    fn pending_deliveries_for_message_async<'a>(&'a self, message_id: &'a str) -> ChannelBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.pending_deliveries_for_message(message_id).await.map_err(internal_db) })
    }

    fn message_locations_async<'a>(&'a self, ids: &'a [String]) -> ChannelBoxFuture<'a, Result<HashMap<String, MessageLocation>, ApiError>> {
        Box::pin(async move { self.ctx.service.channel.message_locations(ids).await.map_err(internal_db) })
    }
}

/// Opens the [`Chat`] domain service backed by `ctx` and `storage`.
pub async fn open_chat_async(ctx: Arc<Context>, storage: Arc<Storage>, embeds: bool) -> Result<Arc<Chat>, ApiError> {
    Chat::open_async(Arc::new(ServerChannelHost { ctx, storage }), embeds).await
}

#[cfg(test)]
#[path = "channel_tests.rs"]
mod tests;
