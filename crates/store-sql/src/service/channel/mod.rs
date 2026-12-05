//! Dual-backend persistence for channels, threads, direct messages, unified
//! room participants/cursors, messages, mentions, and deliveries.

use std::sync::Arc;

use crate::db::Database;

mod message;
mod participant;
mod room;

pub use crate::store_types::{
    ChannelRow, DeliveryRow, DeliveryStatus, MsgRow, NewChannel, NewDelivery, NewMessage, NewThread, ParticipantRow, PlacedRow, SearchParams, UnreadRow,
};

pub type PrimaryThreadLink = (String, String, String);
pub type MessageReceipt = Option<(Option<i64>, bool)>;
pub type MessageLocation = (String, i64);

#[derive(Clone)]
pub struct ChannelService {
    db: Arc<Database>,
}

impl ChannelService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self { db }
    }
}

pub(super) fn limit_u64(n: i64) -> u64 {
    u64::try_from(n).unwrap_or(0)
}

pub(super) fn limit_usize(n: i64) -> usize {
    usize::try_from(n).unwrap_or(0)
}
