//! Dual-backend persistence for channel rooms, threads, direct messages,
//! unreads, and room metadata updates.

use v_db::{IntoExec, RawQuery, SqlVal, table};
use vibevalley_protocol::Notify;

use super::{ChannelRow, ChannelService, NewChannel, NewThread, UnreadRow, limit_u64};
use crate::db::entity::channel::{self, cols};
use crate::db::entity::channel_message::{self, cols as msg_cols};
use crate::db::enums::{DbChannelNotify, DbChannelType};
use crate::db::{Database, DbError, DbResult, Tx};

fn channel_row_from_model(r: channel::Row) -> ChannelRow {
    ChannelRow {
        id: r.id,
        r#type: r.channel_type.into(),
        is_default: r.is_default,
        root_id: r.root_id,
        root_number: r.root_number,
        last_number: r.last_number,
        reply_count: r.reply_count,
        created_at: r.created_at,
        name: r.name,
        description: r.description,
        repo: r.repo,
        parent_id: r.parent_id,
        revision: r.revision,
        category: r.category,
        position: r.position,
        archived_at: r.archived_at,
        notify: r.notify.into(),
    }
}

async fn default_id_on<'a>(db: impl IntoExec<'a>) -> DbResult<Option<String>> {
    Ok(table(channel::TABLE).where_eq(cols::is_default, true).value(cols::id, db).await?)
}

async fn create_channel_on<'a>(
    db: impl IntoExec<'a>,
    id: &str,
    is_default: bool,
    name: &str,
    description: Option<&str>,
    repo: Option<&str>,
    at: i64,
) -> DbResult<()> {
    table(channel::TABLE)
        .insert(|s| {
            s.set(cols::id, id)
                .set(cols::channel_type, DbChannelType::Channel)
                .set(cols::is_default, is_default)
                .set(cols::root_id, Option::<String>::None)
                .set(cols::root_number, Option::<i64>::None)
                .set(cols::last_number, Option::<i64>::None)
                .set(cols::reply_count, 0i64)
                .set(cols::created_at, at)
                .set(cols::name, Some(name))
                .set(cols::description, description)
                .set(cols::repo, repo)
                .set(cols::parent_id, Option::<String>::None)
                .set(cols::revision, 0i64)
                .set(cols::category, Option::<String>::None)
                .set(cols::position, Option::<i64>::None)
                .set(cols::archived_at, Option::<i64>::None)
                .set(cols::notify, DbChannelNotify::All)
        })
        .exec(db)
        .await?;
    Ok(())
}

pub(super) async fn create_channel_impl(tx: &Tx, ch: &NewChannel<'_>) -> DbResult<()> {
    let mut guard = tx.lock().await;
    create_channel_on(&mut *guard, ch.id, ch.is_default, ch.name, ch.description, ch.repo, ch.at).await
}

pub(super) async fn create_direct_impl(tx: &Tx, id: &str, at: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel::TABLE)
        .upsert(
            &[cols::id.name()],
            |s| {
                s.set(cols::id, id)
                    .set(cols::channel_type, DbChannelType::Direct)
                    .set(cols::is_default, false)
                    .set(cols::root_id, Option::<String>::None)
                    .set(cols::root_number, Option::<i64>::None)
                    .set(cols::last_number, Option::<i64>::None)
                    .set(cols::reply_count, 0i64)
                    .set(cols::created_at, at)
                    .set(cols::name, Option::<String>::None)
                    .set(cols::description, Option::<String>::None)
                    .set(cols::repo, Option::<String>::None)
                    .set(cols::parent_id, Option::<String>::None)
                    .set(cols::revision, 0i64)
                    .set(cols::category, Option::<String>::None)
                    .set(cols::position, Option::<i64>::None)
                    .set(cols::archived_at, Option::<i64>::None)
                    .set(cols::notify, DbChannelNotify::All)
            },
            |spec| spec,
        )
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn clear_default_impl(tx: &Tx) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel::TABLE)
        .where_eq(cols::is_default, true)
        .update(|s| s.set(cols::is_default, false))
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn make_default_impl(tx: &Tx, id: &str) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel::TABLE)
        .where_eq(cols::id, id)
        .where_eq(cols::channel_type, DbChannelType::Channel)
        .update(|s| s.set(cols::is_default, true))
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn update_channel_impl(tx: &Tx, id: &str, description: Option<&str>, repo: Option<&str>) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel::TABLE)
        .where_eq(cols::id, id)
        .where_eq(cols::channel_type, DbChannelType::Channel)
        .update(|s| s.set(cols::description, description).set(cols::repo, repo))
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn create_thread_impl(tx: &Tx, thread: &NewThread<'_>) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel::TABLE)
        .insert(|s| {
            s.set(cols::id, thread.id)
                .set(cols::channel_type, DbChannelType::Thread)
                .set(cols::is_default, false)
                .set(cols::root_id, Some(thread.root_id))
                .set(cols::root_number, Some(thread.root_number))
                .set(cols::last_number, Option::<i64>::None)
                .set(cols::reply_count, 0i64)
                .set(cols::created_at, thread.at)
                .set(cols::name, Option::<String>::None)
                .set(cols::description, Option::<String>::None)
                .set(cols::repo, Option::<String>::None)
                .set(cols::parent_id, Some(thread.parent_id))
                .set(cols::revision, 0i64)
                .set(cols::category, Option::<String>::None)
                .set(cols::position, Option::<i64>::None)
                .set(cols::archived_at, Option::<i64>::None)
                .set(cols::notify, DbChannelNotify::All)
        })
        .exec(&mut *guard)
        .await?;
    Ok(())
}

async fn all_channels_impl<'a>(db: impl IntoExec<'a>) -> DbResult<Vec<ChannelRow>> {
    Ok(table(channel::TABLE)
        .order_asc(cols::id)
        .get(db)
        .await?
        .into_iter()
        .map(channel_row_from_model)
        .collect())
}

async fn recent_channels_impl(db: &Database, n: i64) -> DbResult<Vec<ChannelRow>> {
    let mut q = RawQuery::new(db.backend());
    q.sql("SELECT * FROM \"channel\" ORDER BY COALESCE(\"last_number\", 0) DESC, \"id\" DESC LIMIT ")
        .sql(&limit_u64(n).to_string());
    let rows: Vec<channel::Row> = q.fetch_all(db.read_pool()).await?;
    Ok(rows.into_iter().map(channel_row_from_model).collect())
}

pub(super) async fn touch_channel_impl(tx: &Tx, id: &str, number: i64) -> DbResult<()> {
    let mut q = RawQuery::new(tx.backend());
    q.sql("UPDATE \"channel\" SET \"last_number\" = CASE WHEN COALESCE(\"last_number\", 0) >= ")
        .bind(SqlVal::Int(number))
        .sql(" THEN COALESCE(\"last_number\", 0) ELSE ")
        .bind(SqlVal::Int(number))
        .sql(" END, \"reply_count\" = \"reply_count\" + CASE WHEN \"type\" = 'thread' THEN 1 ELSE 0 END WHERE \"id\" = ")
        .bind(SqlVal::Text(id.to_owned()));
    let mut guard = tx.lock().await;
    q.exec(&mut *guard).await?;
    Ok(())
}

async fn unread_of_impl(db: &Database, participant: &str, channel_id: &str) -> DbResult<Vec<UnreadRow>> {
    let mut q = RawQuery::new(db.backend());
    // Drive from candidate channels (explicit `channel_id` + active memberships) so SQLite
    // probes `channel_message` via `(channel_id, number)` instead of scanning the entire table,
    // and exclude soft-deleted messages (`m.deleted_at IS NULL`).
    q.sql(
        "WITH \"cand\" AS ( \
            SELECT \
                c.\"id\" AS \"id\", \
                c.\"type\" AS \"channel_type\", \
                c.\"root_number\" AS \"root_number\", \
                COALESCE(ch.\"name\", c.\"name\", '') AS \"channel_name\", \
                CASE \
                    WHEN COALESCE(cp.\"read_number\", 0) >= COALESCE(cp.\"from_number\", 0) \
                    THEN COALESCE(cp.\"read_number\", 0) \
                    ELSE COALESCE(cp.\"from_number\", 0) \
                END AS \"floor_number\" \
            FROM \"channel\" c \
            LEFT JOIN \"channel\" ch ON ch.\"id\" = c.\"parent_id\" \
            LEFT JOIN \"channel_participant\" cp \
                ON cp.\"channel_id\" = c.\"id\" AND cp.\"participant_id\" = ",
    )
    .bind(SqlVal::Text(participant.to_owned()))
    .sql(" WHERE c.\"id\" = ")
    .bind(SqlVal::Text(channel_id.to_owned()))
    .sql(
        " OR (cp.\"from_number\" IS NOT NULL AND cp.\"left_at\" IS NULL) \
         ) \
         SELECT \
            u.\"channel_type\" AS \"channel_type\", \
            u.\"root_number\" AS \"root_number\", \
            u.\"channel_name\" AS \"channel_name\", \
            u.\"unread\" AS \"unread\", \
            u.\"mentions_you\" AS \"mentions_you\", \
            lm.\"sender_name\" AS \"latest_sender_name\" \
         FROM ( \
            SELECT \
                cand.\"id\" AS \"id\", \
                cand.\"channel_type\" AS \"channel_type\", \
                cand.\"root_number\" AS \"root_number\", \
                cand.\"channel_name\" AS \"channel_name\", \
                COUNT(m.\"id\") AS \"unread\", \
                CAST(COALESCE(MAX(CASE WHEN EXISTS ( \
                    SELECT 1 FROM \"channel_mention\" x \
                    WHERE x.\"message_id\" = m.\"id\" AND x.\"target_id\" = ",
    )
    .bind(SqlVal::Text(participant.to_owned()))
    .sql(
        ") THEN 1 ELSE 0 END), 0) AS BIGINT) AS \"mentions_you\", \
                COALESCE(MAX(m.\"number\"), 0) AS \"latest\" \
            FROM \"cand\" cand \
            INNER JOIN \"channel_message\" m \
                ON m.\"channel_id\" = cand.\"id\" AND m.\"number\" > cand.\"floor_number\" \
            WHERE m.\"deleted_at\" IS NULL \
              AND m.\"sender_id\" <> ",
    )
    .bind(SqlVal::Text(participant.to_owned()))
    .sql(
        " AND m.\"kind\" <> 'notice' \
            GROUP BY cand.\"id\", cand.\"channel_type\", cand.\"root_number\", cand.\"channel_name\" \
         ) u \
         LEFT JOIN \"channel_message\" lm \
             ON lm.\"channel_id\" = u.\"id\" AND lm.\"number\" = u.\"latest\" \
         ORDER BY u.\"latest\" DESC \
         LIMIT 20",
    );

    let rows = q.query_all(db.read_pool()).await?;
    let mut out = Vec::with_capacity(rows.len());
    for row in rows {
        let mentions_you: i64 = row.get("mentions_you")?;
        let channel_type: DbChannelType = row.get("channel_type")?;
        out.push(UnreadRow {
            r#type: channel_type.into(),
            root_number: row.get("root_number")?,
            channel_name: row.get("channel_name")?,
            unread: row.get("unread")?,
            mentions_you: mentions_you != 0,
            latest_sender_name: row.get("latest_sender_name")?,
        });
    }
    Ok(out)
}

pub(super) async fn bump_revision_impl(tx: &Tx, id: &str) -> DbResult<i64> {
    let mut guard = tx.lock().await;
    let row = table(channel::TABLE)
        .where_eq(cols::id, id)
        .update(|s| s.increment(cols::revision, 1))
        .returning_one(&mut *guard)
        .await?
        .ok_or_else(|| DbError::not_found(format!("channel {id} not found")))?;
    Ok(row.revision)
}

pub(super) async fn rename_channel_impl(tx: &Tx, id: &str, name: Option<&str>) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel::TABLE)
        .where_eq(cols::id, id)
        .where_ne(cols::channel_type, DbChannelType::Direct)
        .update(|s| s.set(cols::name, name))
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn set_category_impl(tx: &Tx, id: &str, category: Option<&str>) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel::TABLE)
        .where_eq(cols::id, id)
        .where_eq(cols::channel_type, DbChannelType::Channel)
        .update(|s| s.set(cols::category, category))
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn place_channel_impl(tx: &Tx, id: &str, position: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    super::super::update_col_by_id(&mut *guard, channel::TABLE, cols::id, id, cols::position, Some(position)).await
}

pub(super) async fn set_archived_impl(tx: &Tx, id: &str, at: Option<i64>) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel::TABLE)
        .where_eq(cols::id, id)
        .where_eq(cols::is_default, false)
        .update(|s| s.set(cols::archived_at, at))
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn set_notify_impl(tx: &Tx, id: &str, notify: Notify) -> DbResult<()> {
    let mut guard = tx.lock().await;
    super::super::update_col_by_id(&mut *guard, channel::TABLE, cols::id, id, cols::notify, DbChannelNotify::from(notify)).await
}

pub(super) async fn delete_channel_impl(tx: &Tx, id: &str) -> DbResult<()> {
    let backend = tx.backend();
    let mut guard = tx.lock().await;

    let mut q_deliv = RawQuery::new(backend);
    q_deliv
        .sql("DELETE FROM \"channel_delivery\" WHERE \"channel_id\" = ")
        .bind(SqlVal::Text(id.to_owned()))
        .sql(" OR \"channel_id\" IN (SELECT \"id\" FROM \"channel\" WHERE \"parent_id\" = ")
        .bind(SqlVal::Text(id.to_owned()))
        .sql(")");
    q_deliv.exec(&mut *guard).await?;

    let mut q_thread_msgs = RawQuery::new(backend);
    q_thread_msgs
        .sql("DELETE FROM \"channel_message\" WHERE \"channel_id\" IN (SELECT \"id\" FROM \"channel\" WHERE \"parent_id\" = ")
        .bind(SqlVal::Text(id.to_owned()))
        .sql(")");
    q_thread_msgs.exec(&mut *guard).await?;

    let mut q_part = RawQuery::new(backend);
    q_part
        .sql("DELETE FROM \"channel_participant\" WHERE \"channel_id\" = ")
        .bind(SqlVal::Text(id.to_owned()))
        .sql(" OR \"channel_id\" IN (SELECT \"id\" FROM \"channel\" WHERE \"parent_id\" = ")
        .bind(SqlVal::Text(id.to_owned()))
        .sql(")");
    q_part.exec(&mut *guard).await?;

    table(channel::TABLE).where_eq(cols::parent_id, Some(id)).delete(&mut *guard).await?;

    table(channel_message::TABLE).where_eq(msg_cols::channel_id, id).delete(&mut *guard).await?;

    table(channel::TABLE)
        .where_eq(cols::id, id)
        .where_eq(cols::is_default, false)
        .delete(&mut *guard)
        .await?;

    Ok(())
}

impl ChannelService {
    crate::service::db_delegate! {
        pub read fn default_id() -> DbResult<Option<String>> => default_id_on;
        pub write fn create_channel(id: &str, is_default: bool, name: &str, description: Option<&str>, repo: Option<&str>, at: i64) -> DbResult<()> => create_channel_on;
        pub read fn all_channels() -> DbResult<Vec<ChannelRow>> => all_channels_impl;
    }

    pub async fn clear_default_in_tx(&self, tx: &Tx) -> DbResult<()> {
        clear_default_impl(tx).await
    }

    pub async fn create_channel_in_tx(&self, tx: &Tx, ch: &NewChannel<'_>) -> DbResult<()> {
        create_channel_impl(tx, ch).await
    }

    pub async fn create_direct_in_tx(&self, tx: &Tx, id: &str, at: i64) -> DbResult<()> {
        create_direct_impl(tx, id, at).await
    }

    pub async fn make_default_in_tx(&self, tx: &Tx, id: &str) -> DbResult<()> {
        make_default_impl(tx, id).await
    }

    pub async fn update_channel_in_tx(&self, tx: &Tx, id: &str, description: Option<&str>, repo: Option<&str>) -> DbResult<()> {
        update_channel_impl(tx, id, description, repo).await
    }

    pub async fn create_thread_in_tx(&self, tx: &Tx, thread: &NewThread<'_>) -> DbResult<()> {
        create_thread_impl(tx, thread).await
    }

    pub async fn touch_channel_in_tx(&self, tx: &Tx, id: &str, number: i64) -> DbResult<()> {
        touch_channel_impl(tx, id, number).await
    }

    pub async fn bump_revision_in_tx(&self, tx: &Tx, id: &str) -> DbResult<i64> {
        bump_revision_impl(tx, id).await
    }

    pub async fn rename_channel_in_tx(&self, tx: &Tx, id: &str, name: Option<&str>) -> DbResult<()> {
        rename_channel_impl(tx, id, name).await
    }

    pub async fn set_category_in_tx(&self, tx: &Tx, id: &str, category: Option<&str>) -> DbResult<()> {
        set_category_impl(tx, id, category).await
    }

    pub async fn place_channel_in_tx(&self, tx: &Tx, id: &str, position: i64) -> DbResult<()> {
        place_channel_impl(tx, id, position).await
    }

    pub async fn set_archived_in_tx(&self, tx: &Tx, id: &str, at: Option<i64>) -> DbResult<()> {
        set_archived_impl(tx, id, at).await
    }

    pub async fn set_notify_in_tx(&self, tx: &Tx, id: &str, notify: Notify) -> DbResult<()> {
        set_notify_impl(tx, id, notify).await
    }

    pub async fn delete_channel_in_tx(&self, tx: &Tx, id: &str) -> DbResult<()> {
        delete_channel_impl(tx, id).await
    }

    pub async fn recent_channels(&self, n: i64) -> DbResult<Vec<ChannelRow>> {
        recent_channels_impl(&self.db, n).await
    }

    pub async fn unread_of(&self, participant: &str, channel_id: &str) -> DbResult<Vec<UnreadRow>> {
        unread_of_impl(&self.db, participant, channel_id).await
    }

    pub async fn topic_threads_in(&self, id: &str) -> DbResult<i64> {
        let mut q = RawQuery::new(self.db.backend());
        q.sql("SELECT COUNT(*) FROM \"channel\" WHERE \"parent_id\" = ")
            .bind(SqlVal::Text(id.to_owned()))
            .sql(
                " AND \"id\" IN ( \
                    SELECT \"target_id\" FROM \"entity_link\" \
                    WHERE \"source_kind\" = 'issue' AND \"target_kind\" = 'channel' AND \"kind\" = 'primary_thread' \
                )",
            );
        Ok(q.query_scalar::<i64>(self.db.read_pool()).await?.unwrap_or(0))
    }
}
