//! Dual-backend persistence for unified room-scoped channel participants,
//! mentions, and read watermarks (`channel_participant`, `channel_mention`).

use vibevalley_kit::db::{IntoExec, table};

use super::super::sql::ReborrowExec;
use super::{ChannelService, ParticipantRow};
use crate::db::entity::channel_mention::{self, cols as mention_cols};
use crate::db::entity::channel_participant::{self, cols};
use crate::db::{DbResult, Tx};

fn participant_row_from_model(r: channel_participant::Row) -> ParticipantRow {
    ParticipantRow {
        channel_id: r.channel_id,
        id: r.participant_id,
        kind: r.kind,
        name: r.name,
        agent_id: r.agent_id,
        is_home: r.is_home,
        from_number: r.from_number,
        read_number: r.read_number,
        read_at: r.read_at,
        joined_at: r.joined_at,
        left_at: r.left_at,
    }
}

fn infer_identity(participant_id: &str, dir: Option<ParticipantRow>, at: i64) -> (String, String, Option<String>, i64) {
    if let Some(p) = dir {
        return (p.kind, p.name, p.agent_id, std::cmp::Ord::max(p.joined_at, at));
    }
    if participant_id == "user:self" || participant_id == "user" {
        return ("user".into(), "用户".into(), None, at);
    }
    if let Some(agent) = participant_id.strip_prefix("agent:") {
        return ("agent".into(), agent.to_owned(), Some(agent.to_owned()), at);
    }
    if participant_id == "system" {
        return ("system".into(), "System".into(), None, at);
    }
    ("agent".into(), participant_id.to_owned(), None, at)
}

async fn directory_row<'a>(db: impl IntoExec<'a>, participant_id: &str) -> DbResult<Option<ParticipantRow>> {
    Ok(table(channel_participant::TABLE)
        .where_eq(cols::channel_id, "")
        .where_eq(cols::participant_id, participant_id)
        .first(db)
        .await?
        .map(participant_row_from_model))
}

async fn upsert_directory_and_optional_room_on(mut db: impl ReborrowExec, p: &ParticipantRow) -> DbResult<()> {
    // 1. Always keep global directory row `(channel_id = "", participant_id)` fresh.
    table(channel_participant::TABLE)
        .upsert(
            &[cols::channel_id.name(), cols::participant_id.name()],
            |s| {
                s.set(cols::channel_id, "")
                    .set(cols::participant_id, p.id.as_str())
                    .set(cols::kind, p.kind.as_str())
                    .set(cols::name, p.name.as_str())
                    .set(cols::agent_id, p.agent_id.as_deref())
                    .set(cols::is_home, false)
                    .set(cols::from_number, Option::<i64>::None)
                    .set(cols::read_number, 0i64)
                    .set(cols::read_at, Option::<i64>::None)
                    .set(cols::joined_at, p.joined_at)
                    .set(cols::left_at, p.left_at)
            },
            |spec| {
                spec.update_cols(&[cols::kind.name(), cols::name.name(), cols::agent_id.name()])
                    .set_val(cols::left_at, p.left_at)
            },
        )
        .exec(db.as_exec())
        .await?;

    // 2. If room-scoped fields are set (`!p.channel_id.is_empty()`), upsert that room row too.
    if !p.channel_id.is_empty() {
        table(channel_participant::TABLE)
            .upsert(
                &[cols::channel_id.name(), cols::participant_id.name()],
                |s| {
                    s.set(cols::channel_id, p.channel_id.as_str())
                        .set(cols::participant_id, p.id.as_str())
                        .set(cols::kind, p.kind.as_str())
                        .set(cols::name, p.name.as_str())
                        .set(cols::agent_id, p.agent_id.as_deref())
                        .set(cols::is_home, p.is_home)
                        .set(cols::from_number, p.from_number)
                        .set(cols::read_number, p.read_number)
                        .set(cols::read_at, p.read_at)
                        .set(cols::joined_at, p.joined_at)
                        .set(cols::left_at, p.left_at)
                },
                |spec| {
                    spec.update_cols(&[cols::kind.name(), cols::name.name(), cols::agent_id.name()])
                        .set_raw(cols::is_home, "\"channel_participant\".\"is_home\" OR EXCLUDED.\"is_home\"")
                        .set_raw(
                            cols::from_number,
                            "COALESCE(\"channel_participant\".\"from_number\", EXCLUDED.\"from_number\")",
                        )
                        .set_raw(
                            cols::read_number,
                            "CASE WHEN \"channel_participant\".\"read_number\" >= EXCLUDED.\"read_number\" THEN \"channel_participant\".\"read_number\" ELSE EXCLUDED.\"read_number\" END",
                        )
                        .set_raw(
                            cols::read_at,
                            "COALESCE(EXCLUDED.\"read_at\", \"channel_participant\".\"read_at\")",
                        )
                        .set_val(cols::left_at, p.left_at)
                },
            )
            .exec(db.as_exec())
            .await?;
    }
    Ok(())
}

pub(super) async fn upsert_directory_and_optional_room_impl(tx: &Tx, p: &ParticipantRow) -> DbResult<()> {
    let mut guard = tx.lock().await;
    upsert_directory_and_optional_room_on(&mut *guard, p).await
}

async fn add_participant_impl<'a>(db: impl IntoExec<'a>, id: &str, kind: &str, name: &str, at: i64) -> DbResult<()> {
    table(channel_participant::TABLE)
        .upsert(
            &[cols::channel_id.name(), cols::participant_id.name()],
            |s| {
                s.set(cols::channel_id, "")
                    .set(cols::participant_id, id)
                    .set(cols::kind, kind)
                    .set(cols::name, name)
                    .set(cols::agent_id, Option::<String>::None)
                    .set(cols::is_home, false)
                    .set(cols::from_number, Option::<i64>::None)
                    .set(cols::read_number, 0i64)
                    .set(cols::read_at, Option::<i64>::None)
                    .set(cols::joined_at, at)
                    .set(cols::left_at, Option::<i64>::None)
            },
            |spec| spec,
        )
        .exec(db)
        .await?;
    Ok(())
}

pub(super) async fn participant_left_impl(tx: &Tx, id: &str, at: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel_participant::TABLE)
        .where_eq(cols::participant_id, id)
        .where_null(cols::left_at)
        .update(|s| s.set(cols::left_at, Some(at)))
        .exec(&mut *guard)
        .await?;
    Ok(())
}

async fn participants_impl<'a>(db: impl IntoExec<'a>) -> DbResult<Vec<ParticipantRow>> {
    Ok(table(channel_participant::TABLE)
        .order_asc(cols::joined_at)
        .order_asc(cols::channel_id)
        .order_asc(cols::participant_id)
        .get(db)
        .await?
        .into_iter()
        .map(participant_row_from_model)
        .collect())
}

async fn add_member_on(mut db: impl ReborrowExec, channel_id: &str, participant: &str, from: i64, is_home: bool) -> DbResult<()> {
    let dir = directory_row(db.as_exec(), participant).await?;
    let (kind, name, agent_id, joined_at) = infer_identity(participant, dir, 0);
    table(channel_participant::TABLE)
        .upsert(
            &[cols::channel_id.name(), cols::participant_id.name()],
            |s| {
                s.set(cols::channel_id, channel_id)
                    .set(cols::participant_id, participant)
                    .set(cols::kind, kind.as_str())
                    .set(cols::name, name.as_str())
                    .set(cols::agent_id, agent_id.as_deref())
                    .set(cols::is_home, is_home)
                    .set(cols::from_number, Some(from))
                    .set(cols::read_number, 0i64)
                    .set(cols::read_at, Option::<i64>::None)
                    .set(cols::joined_at, joined_at)
                    .set(cols::left_at, Option::<i64>::None)
            },
            |spec| {
                spec.set_raw(cols::from_number, "COALESCE(\"channel_participant\".\"from_number\", EXCLUDED.\"from_number\")")
                    .set_raw(cols::is_home, "\"channel_participant\".\"is_home\" OR EXCLUDED.\"is_home\"")
                    .set_val(cols::left_at, Option::<i64>::None)
            },
        )
        .exec(db.as_exec())
        .await?;
    Ok(())
}

pub(super) async fn add_member_impl(tx: &Tx, channel_id: &str, participant: &str, from: i64, is_home: bool) -> DbResult<()> {
    let mut guard = tx.lock().await;
    add_member_on(&mut *guard, channel_id, participant, from, is_home).await
}

pub(super) async fn mark_member_left_impl(tx: &Tx, channel_id: Option<&str>, participant: &str, at: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    let mut query = table(channel_participant::TABLE)
        .where_eq(cols::participant_id, participant)
        .where_not_null(cols::from_number)
        .where_null(cols::left_at);
    query = match channel_id {
        Some(ch) => query.where_eq(cols::channel_id, ch),
        None => query.where_ne(cols::channel_id, ""),
    };
    query.update(|s| s.set(cols::left_at, Some(at))).exec(&mut *guard).await?;
    Ok(())
}

pub(super) async fn insert_mention_impl(tx: &Tx, message: &str, target: &str) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel_mention::TABLE)
        .upsert(
            &[mention_cols::message_id.name(), mention_cols::target_id.name()],
            |s| s.set(mention_cols::message_id, message).set(mention_cols::target_id, target),
            |spec| spec,
        )
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn delete_mentions_for_message_impl(tx: &Tx, message: &str) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel_mention::TABLE)
        .where_eq(mention_cols::message_id, message)
        .delete(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn set_read_cursor_on(mut db: impl ReborrowExec, participant: &str, channel_id: &str, upto: i64, at: i64) -> DbResult<()> {
    let dir = directory_row(db.as_exec(), participant).await?;
    let (kind, name, agent_id, joined_at) = infer_identity(participant, dir, at);
    table(channel_participant::TABLE)
        .upsert(
            &[cols::channel_id.name(), cols::participant_id.name()],
            |s| {
                s.set(cols::channel_id, channel_id)
                    .set(cols::participant_id, participant)
                    .set(cols::kind, kind.as_str())
                    .set(cols::name, name.as_str())
                    .set(cols::agent_id, agent_id.as_deref())
                    .set(cols::is_home, false)
                    .set(cols::from_number, Option::<i64>::None)
                    .set(cols::read_number, upto)
                    .set(cols::read_at, Some(at))
                    .set(cols::joined_at, joined_at)
                    .set(cols::left_at, Option::<i64>::None)
            },
            |spec| {
                spec.set_raw(
                    cols::read_number,
                    "CASE WHEN \"channel_participant\".\"read_number\" >= EXCLUDED.\"read_number\" THEN \"channel_participant\".\"read_number\" ELSE EXCLUDED.\"read_number\" END",
                )
                .update_col(cols::read_at)
            },
        )
        .exec(db.as_exec())
        .await?;
    Ok(())
}

pub(super) async fn set_read_cursor_impl(tx: &Tx, participant: &str, channel_id: &str, upto: i64, at: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    set_read_cursor_on(&mut *guard, participant, channel_id, upto, at).await
}

async fn read_cursor_impl<'a>(db: impl IntoExec<'a>, participant: &str, channel_id: &str) -> DbResult<Option<i64>> {
    Ok(table(channel_participant::TABLE)
        .where_eq(cols::channel_id, channel_id)
        .where_eq(cols::participant_id, participant)
        .value(cols::read_number, db)
        .await?)
}

pub(super) async fn mark_unread_impl(tx: &Tx, participant: &str, channel_id: &str, upto: i64, at: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    let dir = directory_row(&mut *guard, participant).await?;
    let (kind, name, agent_id, joined_at) = infer_identity(participant, dir, at);
    table(channel_participant::TABLE)
        .upsert(
            &[cols::channel_id.name(), cols::participant_id.name()],
            |s| {
                s.set(cols::channel_id, channel_id)
                    .set(cols::participant_id, participant)
                    .set(cols::kind, kind.as_str())
                    .set(cols::name, name.as_str())
                    .set(cols::agent_id, agent_id.as_deref())
                    .set(cols::is_home, false)
                    .set(cols::from_number, Option::<i64>::None)
                    .set(cols::read_number, upto)
                    .set(cols::read_at, Some(at))
                    .set(cols::joined_at, joined_at)
                    .set(cols::left_at, Option::<i64>::None)
            },
            |spec| spec.update_cols(&[cols::read_number.name(), cols::read_at.name()]),
        )
        .exec(&mut *guard)
        .await?;
    Ok(())
}

impl ChannelService {
    pub async fn upsert_participant(&self, p: &ParticipantRow) -> DbResult<()> {
        upsert_directory_and_optional_room_on(self.db.write_pool(), p).await
    }

    pub async fn add_participant(&self, id: &str, kind: &str, name: &str, at: i64) -> DbResult<()> {
        add_participant_impl(self.db.write_pool(), id, kind, name, at).await
    }

    pub async fn participants(&self) -> DbResult<Vec<ParticipantRow>> {
        participants_impl(self.db.read_pool()).await
    }

    pub async fn add_member(&self, channel_id: &str, participant: &str, from: i64) -> DbResult<()> {
        add_member_on(self.db.write_pool(), channel_id, participant, from, false).await
    }

    pub async fn set_read_cursor(&self, participant: &str, channel_id: &str, upto: i64, at: i64) -> DbResult<()> {
        set_read_cursor_on(self.db.write_pool(), participant, channel_id, upto, at).await
    }

    pub async fn read_cursor(&self, participant: &str, channel_id: &str) -> DbResult<Option<i64>> {
        read_cursor_impl(self.db.read_pool(), participant, channel_id).await
    }
}
