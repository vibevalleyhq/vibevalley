//! Dual-backend persistence for channel messages, events, search, receipts, and deliveries.

use std::collections::HashMap;

use vibevalley_kit::db::{Col, IntoExec, IntoSqlVal, QbError, RawQuery, SqlNullKind, SqlRow, SqlVal, table};

use super::{ChannelService, DeliveryRow, MsgRow, NewDelivery, NewMessage, PlacedRow, SearchParams, limit_u64, limit_usize};
use crate::db::entity::channel_delivery::{self, cols as deliv_cols};
use crate::db::entity::channel_message::{self, cols as msg_cols};
use crate::db::entity::channel_participant::{self, cols as part_cols};
use crate::db::entity::entity_link::{self, cols as link_cols};
use crate::db::enums::{DbEntityKind, DbRelationKind};
use crate::db::{Database, DbBackend, DbError, DbResult, Tx};

fn opt_text(v: Option<&str>) -> SqlVal {
    match v {
        Some(s) => SqlVal::Text(s.to_owned()),
        None => SqlVal::Null(SqlNullKind::Text),
    }
}

fn opt_i64(v: Option<i64>) -> SqlVal {
    match v {
        Some(n) => SqlVal::Int(n),
        None => SqlVal::Null(SqlNullKind::Int64),
    }
}

fn delivery_row_from_model(r: channel_delivery::Row) -> DeliveryRow {
    DeliveryRow {
        id: r.id,
        message_id: r.message_id,
        channel_id: r.channel_id,
        recipient_kind: r.recipient_kind,
        recipient_id: r.recipient_id,
        reason: r.reason,
        wakes: r.wakes,
        held_by: r.held_by,
        status: r.status,
        created_at: r.created_at,
        settled_at: r.settled_at,
    }
}

fn msg_row_from_model(r: channel_message::Row) -> MsgRow {
    MsgRow {
        id: r.id,
        channel_id: r.channel_id,
        number: r.number,
        sender_id: r.sender_id,
        kind: r.kind,
        body: r.body,
        meta: r.meta,
        send_key: r.send_key,
        created_at: r.created_at,
        revision: r.revision,
        reply_number: r.reply_number,
        edited_at: r.edited_at,
        deleted_at: r.deleted_at,
        pinned_at: r.pinned_at,
        reactions: r.reactions,
        sender_name: r.sender_name,
        sender_kind: r.sender_kind,
        sender_agent: r.sender_agent,
    }
}

const PLACED_MSG_SELECT: &str = "\
    SELECT \
        \"channel_message\".\"id\" AS \"id\", \
        \"channel_message\".\"channel_id\" AS \"channel_id\", \
        \"channel_message\".\"number\" AS \"number\", \
        \"channel_message\".\"sender_id\" AS \"sender_id\", \
        \"channel_message\".\"kind\" AS \"kind\", \
        \"channel_message\".\"body\" AS \"body\", \
        \"channel_message\".\"meta\" AS \"meta\", \
        \"channel_message\".\"send_key\" AS \"send_key\", \
        \"channel_message\".\"created_at\" AS \"created_at\", \
        \"channel_message\".\"revision\" AS \"revision\", \
        \"channel_message\".\"reply_number\" AS \"reply_number\", \
        \"channel_message\".\"edited_at\" AS \"edited_at\", \
        \"channel_message\".\"deleted_at\" AS \"deleted_at\", \
        \"channel_message\".\"pinned_at\" AS \"pinned_at\", \
        \"channel_message\".\"reactions\" AS \"reactions\", \
        \"channel_message\".\"sender_name\" AS \"sender_name\", \
        \"channel_message\".\"sender_kind\" AS \"sender_kind\", \
        \"channel_message\".\"sender_agent\" AS \"sender_agent\", \
        c.\"type\" AS \"channel_type\", \
        c.\"root_number\" AS \"root_number\", \
        COALESCE(c.\"parent_id\", c.\"id\") AS \"top_id\", \
        COALESCE(ch.\"name\", c.\"name\", '') AS \"channel_name\" \
    FROM \"channel_message\" \
    INNER JOIN \"channel\" c ON c.\"id\" = \"channel_message\".\"channel_id\" \
    LEFT JOIN \"channel\" ch ON ch.\"id\" = c.\"parent_id\"";

fn placed_row_from_sql_row(r: &SqlRow) -> Result<PlacedRow, QbError> {
    Ok(PlacedRow {
        row: MsgRow {
            id: r.get("id")?,
            channel_id: r.get("channel_id")?,
            number: r.get("number")?,
            sender_id: r.get("sender_id")?,
            kind: r.get("kind")?,
            body: r.get("body")?,
            meta: r.get("meta")?,
            send_key: r.get("send_key")?,
            created_at: r.get("created_at")?,
            revision: r.get("revision")?,
            reply_number: r.get("reply_number")?,
            edited_at: r.get("edited_at")?,
            deleted_at: r.get("deleted_at")?,
            pinned_at: r.get("pinned_at")?,
            reactions: r.get("reactions")?,
            sender_name: r.get("sender_name")?,
            sender_kind: r.get("sender_kind")?,
            sender_agent: r.get("sender_agent")?,
        },
        channel_type: r.get("channel_type")?,
        root_number: r.get("root_number")?,
        top_id: r.get("top_id")?,
        channel_name: r.get("channel_name")?,
    })
}

async fn messages_cursor_impl<'a>(db: impl IntoExec<'a>, channel_id: &str, col: Col<i64>, gt: bool, cursor: i64, n: i64) -> DbResult<Vec<MsgRow>> {
    let q = table(channel_message::TABLE).where_eq(msg_cols::channel_id, channel_id);
    let q = if gt {
        q.where_gt(col, cursor).order_asc(col)
    } else {
        q.where_lt(col, cursor).order_desc(col)
    };
    Ok(q.limit(limit_usize(n)).get(db).await?.into_iter().map(msg_row_from_model).collect())
}

fn meta_has_file(meta: Option<&str>) -> bool {
    meta.is_some_and(|m| m.contains("\"attachments\""))
}

fn meta_has_image(meta: Option<&str>) -> bool {
    meta.is_some_and(|m| m.contains("\"type\":\"image/"))
}

fn body_has_link(body: &str) -> bool {
    body.contains("http://") || body.contains("https://")
}

pub(super) async fn insert_message_impl(tx: &Tx, msg: &NewMessage<'_>) -> DbResult<i64> {
    let mut q = RawQuery::new(tx.backend());
    q.sql(
        "INSERT INTO \"channel_message\" ( \
            \"id\", \"channel_id\", \"number\", \"sender_id\", \"sender_kind\", \"sender_name\", \"sender_agent\", \
            \"kind\", \"body\", \"meta\", \"system_code\", \"send_key\", \"created_at\", \"revision\", \"reply_number\", \
            \"has_file\", \"has_image\", \"has_link\" \
        ) VALUES (",
    )
    .bind(SqlVal::Text(msg.id.to_owned()))
    .sql(", ")
    .bind(SqlVal::Text(msg.channel_id.to_owned()))
    .sql(", (SELECT COALESCE(MAX(\"number\"), 0) + 1 FROM \"channel_message\" WHERE \"channel_id\" = ")
    .bind(SqlVal::Text(msg.channel_id.to_owned()))
    .sql("), ")
    .bind(SqlVal::Text(msg.sender.to_owned()))
    .sql(", ")
    .bind(SqlVal::Text(msg.sender_kind.to_owned()))
    .sql(", ")
    .bind(SqlVal::Text(msg.sender_name.to_owned()))
    .sql(", ")
    .bind(opt_text(msg.sender_agent))
    .sql(", ")
    .bind(SqlVal::Text(msg.kind.to_owned()))
    .sql(", ")
    .bind(SqlVal::Text(msg.body.to_owned()))
    .sql(", ")
    .bind(opt_text(msg.meta))
    .sql(", ")
    .bind(opt_text(msg.system_code))
    .sql(", ")
    .bind(opt_text(msg.send_key))
    .sql(", ")
    .bind(SqlVal::Int(msg.at))
    .sql(", ")
    .bind(SqlVal::Int(msg.revision))
    .sql(", ")
    .bind(opt_i64(msg.reply_number))
    .sql(", ")
    .bind(SqlVal::Bool(meta_has_file(msg.meta)))
    .sql(", ")
    .bind(SqlVal::Bool(meta_has_image(msg.meta)))
    .sql(", ")
    .bind(SqlVal::Bool(body_has_link(msg.body)))
    .sql(") RETURNING \"number\"");

    let mut guard = tx.lock().await;
    q.query_scalar::<i64>(&mut *guard)
        .await?
        .ok_or_else(|| DbError::custom("insert_message returned no row"))
}

async fn user_mentions_impl(db: &Database, viewer: &str) -> DbResult<Vec<PlacedRow>> {
    let mut q = RawQuery::new(db.backend());
    q.sql(PLACED_MSG_SELECT)
        .sql(
            " INNER JOIN \"channel_mention\" \
                ON \"channel_mention\".\"message_id\" = \"channel_message\".\"id\" \
              LEFT JOIN \"channel_participant\" \
                ON \"channel_participant\".\"channel_id\" = \"channel_message\".\"channel_id\" \
               AND \"channel_participant\".\"participant_id\" = ",
        )
        .bind(SqlVal::Text(viewer.to_owned()))
        .sql(" WHERE \"channel_mention\".\"target_id\" = ")
        .bind(SqlVal::Text(viewer.to_owned()))
        .sql(" AND \"channel_message\".\"sender_id\" <> ")
        .bind(SqlVal::Text(viewer.to_owned()))
        .sql(
            " AND \"channel_message\".\"deleted_at\" IS NULL \
              AND \"channel_message\".\"number\" > COALESCE(\"channel_participant\".\"read_number\", 0) \
              AND NOT EXISTS ( \
                  SELECT 1 FROM \"channel_message\" reply \
                  WHERE reply.\"channel_id\" = \"channel_message\".\"channel_id\" \
                    AND reply.\"sender_id\" = ",
        )
        .bind(SqlVal::Text(viewer.to_owned()))
        .sql(
            " AND reply.\"deleted_at\" IS NULL \
                    AND reply.\"number\" > \"channel_message\".\"number\" \
              ) \
              ORDER BY \"channel_message\".\"id\" ASC",
        );

    let rows = q.query_all(db.read_pool()).await?;
    rows.iter().map(|r| placed_row_from_sql_row(r).map_err(DbError::from)).collect()
}

async fn recent_duplicate_impl<'a>(db: impl IntoExec<'a>, sender: &str, channel_id: &str, body: &str, since: i64) -> DbResult<Option<String>> {
    Ok(table(channel_message::TABLE)
        .where_eq(msg_cols::channel_id, channel_id)
        .where_eq(msg_cols::sender_id, sender)
        .where_eq(msg_cols::body, body)
        .where_gt(msg_cols::created_at, since)
        .order_desc(msg_cols::id)
        .value(msg_cols::id, db)
        .await?)
}

async fn user_unread_impl<'a>(db: impl IntoExec<'a>, channel_id: &str, viewer: &str, read: i64) -> DbResult<i64> {
    Ok(table(channel_message::TABLE)
        .where_eq(msg_cols::channel_id, channel_id)
        .where_gt(msg_cols::number, read)
        .where_ne(msg_cols::sender_id, viewer)
        .where_ne(msg_cols::kind, "notice")
        .where_null(msg_cols::deleted_at)
        .count(db)
        .await?)
}

async fn user_unread_batch_impl(db: &Database, channel_ids: &[String], viewer: &str) -> DbResult<HashMap<String, i64>> {
    let chunk_size = super::super::MAX_SQL_BIND_PARAMS.saturating_sub(2).max(1);
    let backend = db.backend();
    let pool = db.read_pool();
    let rows = super::super::query_chunked_with(channel_ids, chunk_size, |chunk| async move {
        let vals: Vec<SqlVal> = chunk.into_iter().map(SqlVal::Text).collect();
        let mut q = RawQuery::new(backend);
        q.sql(
            "SELECT \"channel_message\".\"channel_id\" AS \"channel_id\", COUNT(\"channel_message\".\"id\") AS \"unread\" \
             FROM \"channel_message\" \
             LEFT JOIN \"channel_participant\" \
                 ON \"channel_participant\".\"channel_id\" = \"channel_message\".\"channel_id\" \
                AND \"channel_participant\".\"participant_id\" = ",
        )
        .bind(SqlVal::Text(viewer.to_owned()))
        .sql(" WHERE \"channel_message\".\"channel_id\" IN (")
        .bind_in(&vals)
        .sql(
            ") AND \"channel_message\".\"number\" > COALESCE(\"channel_participant\".\"read_number\", 0) \
               AND \"channel_message\".\"sender_id\" <> ",
        )
        .bind(SqlVal::Text(viewer.to_owned()))
        .sql(
            " AND \"channel_message\".\"kind\" <> 'notice' \
              AND \"channel_message\".\"deleted_at\" IS NULL \
             GROUP BY \"channel_message\".\"channel_id\"",
        );
        let raw_rows = q.query_all(pool).await?;
        let mut pairs = Vec::with_capacity(raw_rows.len());
        for row in raw_rows {
            pairs.push((row.get::<String>("channel_id")?, row.get::<i64>("unread")?));
        }
        Ok(pairs)
    })
    .await?;
    Ok(rows.into_iter().collect())
}

async fn message_bodies_by_ids_impl(db: &Database, ids: &[String]) -> DbResult<HashMap<String, String>> {
    let backend = db.backend();
    let pool = db.read_pool();
    let rows: Vec<(String, String)> = super::super::query_chunked(ids, |chunk| async move {
        let vals: Vec<SqlVal> = chunk.into_iter().map(SqlVal::Text).collect();
        let mut q = RawQuery::new(backend);
        q.sql("SELECT \"id\", \"body\" FROM \"channel_message\" WHERE \"id\" IN (")
            .bind_in(&vals)
            .sql(")");
        let raw_rows = q.query_all(pool).await?;
        let mut pairs = Vec::with_capacity(raw_rows.len());
        for row in raw_rows {
            pairs.push((row.get_index::<String>(0)?, row.get_index::<String>(1)?));
        }
        Ok(pairs)
    })
    .await?;
    Ok(rows.into_iter().collect())
}

async fn messages_by_channel_numbers_impl(db: &Database, pairs: &[(&str, i64)]) -> DbResult<HashMap<String, MsgRow>> {
    if pairs.is_empty() {
        return Ok(HashMap::new());
    }
    let mut out = HashMap::with_capacity(pairs.len());
    let chunk_size = super::super::batch_chunk_rows(2);
    for chunk in pairs.chunks(chunk_size) {
        let rows = table(channel_message::TABLE)
            .where_any(|mut sub| {
                for &(channel_id, number) in chunk {
                    sub = sub.where_all(|inner| inner.where_eq(msg_cols::channel_id, channel_id).where_eq(msg_cols::number, number));
                }
                sub
            })
            .get(db.read_pool())
            .await?;
        for row in rows {
            let msg = msg_row_from_model(row);
            out.insert(msg.channel_id.clone(), msg);
        }
    }
    Ok(out)
}

async fn latest_number_impl<'a>(db: impl IntoExec<'a>, channel_id: &str) -> DbResult<i64> {
    Ok(table(channel_message::TABLE)
        .where_eq(msg_cols::channel_id, channel_id)
        .max(msg_cols::number, db)
        .await?
        .unwrap_or(0))
}

async fn callers_of_impl(db: &Database, speaker: &str, channel_id: &str, before: &str, n: i64) -> DbResult<Vec<String>> {
    let mut q = RawQuery::new(db.backend());
    q.sql(
        "SELECT \"channel_message\".\"sender_id\" \
         FROM \"channel_message\" \
         INNER JOIN \"channel_mention\" \
             ON \"channel_mention\".\"message_id\" = \"channel_message\".\"id\" \
            AND \"channel_mention\".\"target_id\" = ",
    )
    .bind(SqlVal::Text(speaker.to_owned()))
    .sql(" WHERE \"channel_message\".\"channel_id\" = ")
    .bind(SqlVal::Text(channel_id.to_owned()))
    .sql(" AND \"channel_message\".\"sender_id\" <> ")
    .bind(SqlVal::Text(speaker.to_owned()))
    .sql(" AND \"channel_message\".\"id\" < ")
    .bind(SqlVal::Text(before.to_owned()))
    .sql(
        " AND \"channel_message\".\"id\" > COALESCE( \
             (SELECT MAX(s.\"id\") FROM \"channel_message\" s \
              WHERE s.\"channel_id\" = ",
    )
    .bind(SqlVal::Text(channel_id.to_owned()))
    .sql(" AND s.\"sender_id\" = ")
    .bind(SqlVal::Text(speaker.to_owned()))
    .sql(" AND s.\"id\" < ")
    .bind(SqlVal::Text(before.to_owned()))
    .sql("), '') ORDER BY \"channel_message\".\"id\" DESC LIMIT ")
    .sql(&limit_u64(n).to_string());

    let rows = q.query_all(db.read_pool()).await?;
    rows.into_iter().map(|r| r.get_index::<String>(0).map_err(DbError::from)).collect()
}

async fn unseen_in_impl(db: &Database, channel_id: &str, participant: &str) -> DbResult<Vec<String>> {
    let mut q = RawQuery::new(db.backend());
    q.sql("SELECT \"channel_message\".\"id\" FROM \"channel_message\" WHERE \"channel_message\".\"channel_id\" = ")
        .bind(SqlVal::Text(channel_id.to_owned()))
        .sql(" AND \"channel_message\".\"sender_id\" <> ")
        .bind(SqlVal::Text(participant.to_owned()))
        .sql(
            " AND \"channel_message\".\"number\" > COALESCE( \
                (SELECT \"read_number\" FROM \"channel_participant\" \
                 WHERE \"channel_id\" = ",
        )
        .bind(SqlVal::Text(channel_id.to_owned()))
        .sql(" AND \"participant_id\" = ")
        .bind(SqlVal::Text(participant.to_owned()))
        .sql("), 0) ORDER BY \"channel_message\".\"number\" ASC");

    let rows = q.query_all(db.read_pool()).await?;
    rows.into_iter().map(|r| r.get_index::<String>(0).map_err(DbError::from)).collect()
}

async fn notice_since_user_impl(db: &Database, channel_id: &str, code: &str) -> DbResult<i64> {
    let mut q = RawQuery::new(db.backend());
    q.sql("SELECT COUNT(\"channel_message\".\"id\") AS \"total\" FROM \"channel_message\" WHERE \"channel_message\".\"channel_id\" = ")
        .bind(SqlVal::Text(channel_id.to_owned()))
        .sql(" AND \"channel_message\".\"sender_id\" = 'system' AND \"channel_message\".\"system_code\" = ")
        .bind(SqlVal::Text(code.to_owned()))
        .sql(
            " AND \"channel_message\".\"id\" > COALESCE( \
                (SELECT MAX(u.\"id\") FROM \"channel_message\" u \
                 WHERE u.\"channel_id\" = ",
        )
        .bind(SqlVal::Text(channel_id.to_owned()))
        .sql(" AND u.\"sender_kind\" = 'user'), '')");

    q.query_scalar::<i64>(db.read_pool())
        .await?
        .ok_or_else(|| DbError::custom("notice_since_user returned no row"))
}

pub(super) async fn edit_message_impl(tx: &Tx, id: &str, body: &str, at: i64, revision: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel_message::TABLE)
        .where_eq(msg_cols::id, id)
        .update(|s| {
            s.set(msg_cols::body, body)
                .set(msg_cols::has_link, body_has_link(body))
                .set(msg_cols::edited_at, Some(at))
                .set(msg_cols::revision, revision)
        })
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn delete_message_impl(tx: &Tx, id: &str, at: i64, revision: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel_message::TABLE)
        .where_eq(msg_cols::id, id)
        .update(|s| {
            s.set(msg_cols::body, "")
                .set(msg_cols::meta, Option::<String>::None)
                .set(msg_cols::system_code, Option::<String>::None)
                .set(msg_cols::reactions, Option::<String>::None)
                .set(msg_cols::has_file, false)
                .set(msg_cols::has_image, false)
                .set(msg_cols::has_link, false)
                .set(msg_cols::deleted_at, Some(at))
                .set(msg_cols::revision, revision)
        })
        .exec(&mut *guard)
        .await?;
    Ok(())
}

async fn update_message_field_impl<T, V: IntoSqlVal<T>>(tx: &Tx, id: &str, col: Col<T>, val: V, revision: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel_message::TABLE)
        .where_eq(msg_cols::id, id)
        .update(|s| s.set(col, val).set(msg_cols::revision, revision))
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn message_by_send_key_impl(tx: &Tx, sender: &str, key: &str) -> DbResult<Option<MsgRow>> {
    let mut guard = tx.lock().await;
    Ok(table(channel_message::TABLE)
        .where_eq(msg_cols::sender_id, sender)
        .where_eq(msg_cols::send_key, Some(key))
        .first(&mut *guard)
        .await?
        .map(msg_row_from_model))
}

pub(super) async fn set_reactions_impl(tx: &Tx, id: &str, reactions: Option<&str>, revision: i64) -> DbResult<()> {
    update_message_field_impl(tx, id, msg_cols::reactions, reactions, revision).await
}

pub(super) async fn set_pinned_impl(tx: &Tx, id: &str, at: Option<i64>, revision: i64) -> DbResult<()> {
    update_message_field_impl(tx, id, msg_cols::pinned_at, at, revision).await
}

pub(super) async fn set_meta_impl(tx: &Tx, id: &str, meta: Option<&str>, revision: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel_message::TABLE)
        .where_eq(msg_cols::id, id)
        .update(|s| {
            s.set(msg_cols::meta, meta)
                .set(msg_cols::has_file, meta_has_file(meta))
                .set(msg_cols::has_image, meta_has_image(meta))
                .set(msg_cols::revision, revision)
        })
        .exec(&mut *guard)
        .await?;
    Ok(())
}

async fn search_messages_impl(db: &Database, q: &SearchParams<'_>) -> DbResult<Vec<PlacedRow>> {
    let backend = db.backend();
    let fts_phrase = if !q.text.is_empty() && backend == DbBackend::Sqlite {
        super::super::fts5_trigram_phrase(q.text)
    } else {
        None
    };

    let mut rq = RawQuery::new(backend);
    rq.sql(PLACED_MSG_SELECT);
    if fts_phrase.is_some() {
        rq.sql(" INNER JOIN \"channel_message_fts\" ON \"channel_message_fts\".\"rowid\" = \"channel_message\".\"rowid\"");
    }
    rq.sql(" WHERE \"channel_message\".\"deleted_at\" IS NULL AND \"channel_message\".\"kind\" <> 'notice' AND \"channel_message\".\"created_at\" >= ")
        .bind(SqlVal::Int(q.after))
        .sql(" AND \"channel_message\".\"created_at\" < ")
        .bind(SqlVal::Int(q.before));

    if !q.text.is_empty() {
        if let Some(phrase) = fts_phrase {
            rq.sql(" AND \"channel_message_fts\" MATCH ").bind(SqlVal::Text(phrase));
        } else {
            let pattern = format!("%{}%", super::super::escape_like(&q.text.to_lowercase()));
            rq.sql(" AND LOWER(\"channel_message\".\"body\") LIKE ")
                .bind(SqlVal::Text(pattern))
                .sql(" ESCAPE '\\'");
        }
    }
    if !q.channel.is_empty() {
        rq.sql(" AND (\"channel_message\".\"channel_id\" = ")
            .bind(SqlVal::Text(q.channel.to_owned()))
            .sql(" OR c.\"parent_id\" = ")
            .bind(SqlVal::Text(q.channel.to_owned()))
            .sql(")");
    }
    if !q.sender.is_empty() {
        rq.sql(" AND (\"channel_message\".\"sender_id\" = ")
            .bind(SqlVal::Text(q.sender.to_owned()))
            .sql(" OR LOWER(\"channel_message\".\"sender_name\") = ")
            .bind(SqlVal::Text(q.sender.to_lowercase()))
            .sql(")");
    }
    if q.has_file {
        rq.sql(" AND \"channel_message\".\"has_file\" = ").bind(SqlVal::Bool(true));
    }
    if q.has_image {
        rq.sql(" AND \"channel_message\".\"has_image\" = ").bind(SqlVal::Bool(true));
    }
    if q.has_link {
        rq.sql(" AND \"channel_message\".\"has_link\" = ").bind(SqlVal::Bool(true));
    }

    rq.sql(" ORDER BY \"channel_message\".\"id\" DESC LIMIT ").sql(&limit_u64(q.n).to_string());

    let rows = rq.query_all(db.read_pool()).await?;
    rows.iter().map(|r| placed_row_from_sql_row(r).map_err(DbError::from)).collect()
}

async fn notification_receipt_impl(db: &Database, id: &str, viewer: &str) -> DbResult<Option<(Option<i64>, bool)>> {
    let mut q = RawQuery::new(db.backend());
    q.sql(
        "SELECT \
            \"channel_participant\".\"read_at\" AS \"updated_at\", \
            CAST(CASE WHEN EXISTS ( \
                SELECT 1 FROM \"channel_message\" n \
                WHERE n.\"channel_id\" = \"channel_message\".\"channel_id\" \
                  AND n.\"number\" > \"channel_message\".\"number\" \
                  AND n.\"deleted_at\" IS NULL \
                  AND (n.\"sender_id\" = ",
    )
    .bind(SqlVal::Text(viewer.to_owned()))
    .sql(
        " OR (\"channel_message\".\"kind\" = 'report' AND n.\"kind\" = 'report' AND n.\"sender_id\" = \"channel_message\".\"sender_id\")) \
            ) THEN 1 ELSE 0 END AS BIGINT) AS \"superseded\" \
         FROM \"channel_message\" \
         LEFT JOIN \"channel_participant\" \
             ON \"channel_participant\".\"channel_id\" = \"channel_message\".\"channel_id\" \
            AND \"channel_participant\".\"participant_id\" = ",
    )
    .bind(SqlVal::Text(viewer.to_owned()))
    .sql(
        " AND \"channel_participant\".\"read_number\" >= \"channel_message\".\"number\" \
         WHERE \"channel_message\".\"id\" = ",
    )
    .bind(SqlVal::Text(id.to_owned()));

    let Some(row) = q.query_optional(db.read_pool()).await? else {
        return Ok(None);
    };
    let updated_at: Option<i64> = row.get("updated_at")?;
    let superseded: i64 = row.get("superseded")?;
    Ok(Some((updated_at, superseded != 0)))
}

async fn user_read_reports_impl(db: &Database, viewer: &str) -> DbResult<Vec<(String, i64, i64)>> {
    let mut q = RawQuery::new(db.backend());
    q.sql(
        "SELECT \
            \"channel_message\".\"sender_id\" AS \"sender_id\", \
            \"channel_message\".\"created_at\" AS \"created_at\", \
            COALESCE(\"channel_participant\".\"read_at\", 0) AS \"updated_at\" \
         FROM \"channel_message\" \
         INNER JOIN \"channel_participant\" \
             ON \"channel_participant\".\"channel_id\" = \"channel_message\".\"channel_id\" \
            AND \"channel_participant\".\"participant_id\" = ",
    )
    .bind(SqlVal::Text(viewer.to_owned()))
    .sql(
        " AND \"channel_participant\".\"read_number\" >= \"channel_message\".\"number\" \
         WHERE \"channel_message\".\"kind\" = 'report' \
           AND \"channel_message\".\"deleted_at\" IS NULL \
           AND NOT EXISTS ( \
               SELECT 1 FROM \"channel_message\" n \
               WHERE n.\"channel_id\" = \"channel_message\".\"channel_id\" \
                 AND n.\"sender_id\" = \"channel_message\".\"sender_id\" \
                 AND n.\"kind\" = 'report' \
                 AND n.\"number\" > \"channel_message\".\"number\" \
           )",
    );

    let rows = q.query_all(db.read_pool()).await?;
    let mut out = Vec::with_capacity(rows.len());
    for row in rows {
        out.push((row.get("sender_id")?, row.get("created_at")?, row.get("updated_at")?));
    }
    Ok(out)
}

pub(super) async fn insert_delivery_impl(tx: &Tx, d: &NewDelivery<'_>) -> DbResult<i64> {
    let mut guard = tx.lock().await;
    let saved = table(channel_delivery::TABLE)
        .insert(|s| {
            s.set(deliv_cols::message_id, d.message_id)
                .set(deliv_cols::channel_id, d.channel_id)
                .set(deliv_cols::recipient_kind, d.recipient_kind)
                .set(deliv_cols::recipient_id, d.recipient_id)
                .set(deliv_cols::reason, d.reason)
                .set(deliv_cols::wakes, d.wakes)
                .set(deliv_cols::held_by, d.held_by)
                .set(deliv_cols::status, "pending")
                .set(deliv_cols::created_at, d.at)
                .set(deliv_cols::settled_at, Option::<i64>::None)
        })
        .returning_one(&mut *guard)
        .await?;
    Ok(saved.id)
}

async fn pending_deliveries_all_impl<'a>(db: impl IntoExec<'a>) -> DbResult<Vec<DeliveryRow>> {
    Ok(table(channel_delivery::TABLE)
        .where_eq(deliv_cols::status, "pending")
        .order_asc(deliv_cols::id)
        .get(db)
        .await?
        .into_iter()
        .map(delivery_row_from_model)
        .collect())
}

async fn pending_deliveries_for_recipient_impl<'a>(db: impl IntoExec<'a>, recipient_kind: &str, recipient_id: &str, max_id: i64) -> DbResult<Vec<DeliveryRow>> {
    Ok(table(channel_delivery::TABLE)
        .where_eq(deliv_cols::recipient_kind, recipient_kind)
        .where_eq(deliv_cols::recipient_id, recipient_id)
        .where_eq(deliv_cols::status, "pending")
        .where_lte(deliv_cols::id, max_id)
        .order_asc(deliv_cols::id)
        .get(db)
        .await?
        .into_iter()
        .map(delivery_row_from_model)
        .collect())
}

async fn delivery_is_pending_impl<'a>(db: impl IntoExec<'a>, id: i64) -> DbResult<bool> {
    Ok(table(channel_delivery::TABLE)
        .where_eq(deliv_cols::id, id)
        .where_eq(deliv_cols::status, "pending")
        .exists(db)
        .await?)
}

async fn settle_delivery_impl(db: &Database, id: i64, status: &str, at: i64) -> DbResult<()> {
    super::super::with_write_tx(db, async |tx| {
        let mut guard = tx.lock().await;
        let Some(delivery) = table(channel_delivery::TABLE).where_eq(deliv_cols::id, id).first(&mut *guard).await? else {
            return Ok(());
        };
        let affected = table(channel_delivery::TABLE)
            .where_eq(deliv_cols::id, id)
            .where_eq(deliv_cols::status, "pending")
            .update(|s| s.set(deliv_cols::status, status).set(deliv_cols::settled_at, Some(at)))
            .exec(&mut *guard)
            .await?;
        // Advance monotonic `read_number` atomically for non-human deliveries only
        // (skipping synthetic pre-hire `session:issue:<id>` pool slots).
        if affected > 0
            && status == "delivered"
            && delivery.recipient_kind != "user"
            && !(delivery.recipient_kind == "session" && delivery.recipient_id.starts_with("issue:"))
            && let Some(msg_number) = table(channel_message::TABLE)
                .where_eq(msg_cols::id, delivery.message_id.as_str())
                .value(msg_cols::number, &mut *guard)
                .await?
        {
            let target_participant = if delivery.recipient_kind == "session" {
                delivery.recipient_id.clone()
            } else {
                let agent_prefixed = format!("agent:{}", delivery.recipient_id);
                let found = table(channel_participant::TABLE)
                    .where_any(|sub| {
                        sub.where_eq(part_cols::channel_id, delivery.channel_id.as_str())
                            .where_eq(part_cols::channel_id, "")
                    })
                    .where_any(|sub| {
                        sub.where_eq(part_cols::participant_id, delivery.recipient_id.as_str())
                            .where_eq(part_cols::participant_id, agent_prefixed.as_str())
                            .where_eq(part_cols::agent_id, Some(delivery.recipient_id.as_str()))
                    })
                    .order_desc(part_cols::channel_id)
                    .value(part_cols::participant_id, &mut *guard)
                    .await?;
                found.unwrap_or(agent_prefixed)
            };
            super::participant::set_read_cursor_on(&mut *guard, &target_participant, &delivery.channel_id, msg_number, at).await?;
        }
        Ok(())
    })
    .await
}

pub(super) async fn withdraw_deliveries_for_message_impl(tx: &Tx, message_id: &str, at: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel_delivery::TABLE)
        .where_eq(deliv_cols::message_id, message_id)
        .where_eq(deliv_cols::status, "pending")
        .update(|s| s.set(deliv_cols::status, "withdrawn").set(deliv_cols::settled_at, Some(at)))
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn withdraw_deliveries_for_recipient_impl(tx: &Tx, recipient_kind: &str, recipient_id: &str, at: i64) -> DbResult<()> {
    let mut guard = tx.lock().await;
    table(channel_delivery::TABLE)
        .where_eq(deliv_cols::recipient_kind, recipient_kind)
        .where_eq(deliv_cols::recipient_id, recipient_id)
        .where_eq(deliv_cols::status, "pending")
        .update(|s| s.set(deliv_cols::status, "withdrawn").set(deliv_cols::settled_at, Some(at)))
        .exec(&mut *guard)
        .await?;
    Ok(())
}

async fn message_locations_impl(db: &Database, ids: &[String]) -> DbResult<HashMap<String, (String, i64)>> {
    if ids.is_empty() {
        return Ok(HashMap::new());
    }
    let backend = db.backend();
    let pool = db.read_pool();
    let rows = super::super::query_chunked(ids, |chunk| async move {
        let vals: Vec<SqlVal> = chunk.into_iter().map(SqlVal::Text).collect();
        let mut q = RawQuery::new(backend);
        q.sql("SELECT \"id\", \"channel_id\", \"number\" FROM \"channel_message\" WHERE \"id\" IN (")
            .bind_in(&vals)
            .sql(")");
        let raw_rows = q.query_all(pool).await?;
        let mut out = Vec::with_capacity(raw_rows.len());
        for row in raw_rows {
            out.push((row.get_index::<String>(0)?, (row.get_index::<String>(1)?, row.get_index::<i64>(2)?)));
        }
        Ok(out)
    })
    .await?;
    Ok(rows.into_iter().collect())
}

impl ChannelService {
    pub async fn insert_message_in_tx(&self, tx: &Tx, msg: &NewMessage<'_>) -> DbResult<i64> {
        insert_message_impl(tx, msg).await
    }

    pub async fn message_by_id(&self, id: &str) -> DbResult<Option<MsgRow>> {
        Ok(table(channel_message::TABLE)
            .where_eq(msg_cols::id, id)
            .first(self.db.read_pool())
            .await?
            .map(msg_row_from_model))
    }

    pub async fn message_by_number(&self, channel_id: &str, number: i64) -> DbResult<Option<MsgRow>> {
        Ok(table(channel_message::TABLE)
            .where_eq(msg_cols::channel_id, channel_id)
            .where_eq(msg_cols::number, number)
            .first(self.db.read_pool())
            .await?
            .map(msg_row_from_model))
    }

    pub async fn user_mentions(&self, viewer: &str) -> DbResult<Vec<PlacedRow>> {
        user_mentions_impl(&self.db, viewer).await
    }

    pub async fn messages_before(&self, channel_id: &str, number: i64, n: i64) -> DbResult<Vec<MsgRow>> {
        messages_cursor_impl(self.db.read_pool(), channel_id, msg_cols::number, false, number, n).await
    }

    pub async fn messages_after(&self, channel_id: &str, number: i64, n: i64) -> DbResult<Vec<MsgRow>> {
        messages_cursor_impl(self.db.read_pool(), channel_id, msg_cols::number, true, number, n).await
    }

    pub async fn recent_reports(&self, n: i64) -> DbResult<Vec<MsgRow>> {
        Ok(table(channel_message::TABLE)
            .where_eq(msg_cols::kind, "report")
            .order_desc(msg_cols::id)
            .limit(limit_usize(n))
            .get(self.db.read_pool())
            .await?
            .into_iter()
            .map(msg_row_from_model)
            .collect())
    }

    pub async fn reports_after(&self, after: &str, n: i64) -> DbResult<Vec<MsgRow>> {
        Ok(table(channel_message::TABLE)
            .where_eq(msg_cols::kind, "report")
            .where_gt(msg_cols::id, after)
            .order_asc(msg_cols::id)
            .limit(limit_usize(n))
            .get(self.db.read_pool())
            .await?
            .into_iter()
            .map(msg_row_from_model)
            .collect())
    }

    pub async fn recent_duplicate(&self, sender: &str, channel_id: &str, body: &str, since: i64) -> DbResult<Option<String>> {
        recent_duplicate_impl(self.db.read_pool(), sender, channel_id, body, since).await
    }

    pub async fn dispatches_in(&self, channel_id: &str) -> DbResult<i64> {
        Ok(table(channel_message::TABLE)
            .where_eq(msg_cols::channel_id, channel_id)
            .where_eq(msg_cols::kind, "dispatch")
            .count(self.db.read_pool())
            .await?)
    }

    pub async fn user_unread(&self, channel_id: &str, viewer: &str, read: i64) -> DbResult<i64> {
        user_unread_impl(self.db.read_pool(), channel_id, viewer, read).await
    }

    pub async fn user_unread_batch(&self, channel_ids: &[String], viewer: &str) -> DbResult<HashMap<String, i64>> {
        user_unread_batch_impl(&self.db, channel_ids, viewer).await
    }

    pub async fn message_bodies_by_ids(&self, ids: &[String]) -> DbResult<HashMap<String, String>> {
        message_bodies_by_ids_impl(&self.db, ids).await
    }

    pub async fn messages_by_channel_numbers(&self, pairs: &[(&str, i64)]) -> DbResult<HashMap<String, MsgRow>> {
        messages_by_channel_numbers_impl(&self.db, pairs).await
    }

    pub async fn latest_number(&self, channel_id: &str) -> DbResult<i64> {
        latest_number_impl(self.db.read_pool(), channel_id).await
    }

    pub async fn callers_of(&self, speaker: &str, channel_id: &str, before: &str, n: i64) -> DbResult<Vec<String>> {
        callers_of_impl(&self.db, speaker, channel_id, before, n).await
    }

    pub async fn unseen_in(&self, channel_id: &str, participant: &str) -> DbResult<Vec<String>> {
        unseen_in_impl(&self.db, channel_id, participant).await
    }

    pub async fn notice_since_user(&self, channel_id: &str, code: &str) -> DbResult<i64> {
        notice_since_user_impl(&self.db, channel_id, code).await
    }

    pub async fn messages_changed_after(&self, channel_id: &str, revision: i64, n: i64) -> DbResult<Vec<MsgRow>> {
        messages_cursor_impl(self.db.read_pool(), channel_id, msg_cols::revision, true, revision, n).await
    }

    pub async fn pinned_in(&self, channel_id: &str) -> DbResult<Vec<MsgRow>> {
        Ok(table(channel_message::TABLE)
            .where_eq(msg_cols::channel_id, channel_id)
            .where_not_null(msg_cols::pinned_at)
            .order_desc(msg_cols::pinned_at)
            .get(self.db.read_pool())
            .await?
            .into_iter()
            .map(msg_row_from_model)
            .collect())
    }

    pub async fn search_messages(&self, params: &SearchParams<'_>) -> DbResult<Vec<PlacedRow>> {
        self.db
            .query_metrics()
            .observe(
                "channel.search_messages",
                "SELECT channel_message (search)",
                search_messages_impl(&self.db, params),
            )
            .await
    }

    pub async fn notification_receipt(&self, id: &str, viewer: &str) -> DbResult<Option<(Option<i64>, bool)>> {
        notification_receipt_impl(&self.db, id, viewer).await
    }

    pub async fn user_read_reports(&self, viewer: &str) -> DbResult<Vec<(String, i64, i64)>> {
        user_read_reports_impl(&self.db, viewer).await
    }

    pub async fn insert_delivery_in_tx(&self, tx: &Tx, delivery: &NewDelivery<'_>) -> DbResult<i64> {
        insert_delivery_impl(tx, delivery).await
    }

    pub async fn pending_deliveries_all(&self) -> DbResult<Vec<DeliveryRow>> {
        pending_deliveries_all_impl(self.db.read_pool()).await
    }

    pub async fn pending_deliveries_for_recipient(&self, recipient_kind: &str, recipient_id: &str, max_id: i64) -> DbResult<Vec<DeliveryRow>> {
        pending_deliveries_for_recipient_impl(self.db.read_pool(), recipient_kind, recipient_id, max_id).await
    }

    pub async fn delivery_is_pending(&self, id: i64) -> DbResult<bool> {
        delivery_is_pending_impl(self.db.read_pool(), id).await
    }

    pub async fn pending_deliveries_for_message(&self, message_id: &str) -> DbResult<i64> {
        Ok(table(channel_delivery::TABLE)
            .where_eq(deliv_cols::message_id, message_id)
            .where_eq(deliv_cols::status, "pending")
            .count(self.db.read_pool())
            .await?)
    }

    pub async fn settle_delivery(&self, id: i64, status: &str, at: i64) -> DbResult<()> {
        settle_delivery_impl(&self.db, id, status, at).await
    }

    pub async fn message_locations(&self, ids: &[String]) -> DbResult<HashMap<String, (String, i64)>> {
        message_locations_impl(&self.db, ids).await
    }

    /// Deletes up to `limit` settled (`status != 'pending'`) delivery rows with `settled_at < before_ms`.
    pub async fn prune_settled_deliveries_batch(&self, before_ms: i64, limit: u64) -> DbResult<u64> {
        super::super::prune_by_cutoff_batch(&self.db, channel_delivery::TABLE, deliv_cols::id, limit, |q| {
            q.where_ne(deliv_cols::status, "pending")
                .where_not_null(deliv_cols::settled_at)
                .where_lt(deliv_cols::settled_at, Some(before_ms))
        })
        .await
    }

    /// Reads unread pre-hire user/chat messages in an issue's primary thread (if any).
    pub async fn pre_hire_thread_words(&self, issue_id: &str) -> DbResult<Option<(String, i64, Vec<String>)>> {
        let found = table(entity_link::TABLE)
            .where_eq(link_cols::source_kind, DbEntityKind::Issue)
            .where_eq(link_cols::source_id, issue_id)
            .where_eq(link_cols::target_kind, DbEntityKind::Channel)
            .where_eq(link_cols::kind, DbRelationKind::PrimaryThread)
            .value(link_cols::target_id, self.db.read_pool())
            .await?;
        let Some(thread_id) = found else {
            return Ok(None);
        };
        let latest = latest_number_impl(self.db.read_pool(), &thread_id).await?;
        let bodies = table(channel_message::TABLE)
            .where_eq(msg_cols::channel_id, thread_id.as_str())
            .where_eq(msg_cols::kind, "chat")
            .where_null(msg_cols::deleted_at)
            .order_asc(msg_cols::number)
            .pluck(msg_cols::body, self.db.read_pool())
            .await?;
        Ok(Some((thread_id, latest, bodies)))
    }

    /// Standalone fallback for recording pre-hire words in an issue's primary thread when `Chat` is absent.
    pub async fn append_standalone_issue_thread_word(&self, issue_id: &str, issue_title: &str, body: &str, send_key: Option<&str>, at: i64) -> DbResult<()> {
        let trimmed = body.trim();
        if trimmed.is_empty() {
            return Ok(());
        }
        let issue_id = issue_id.to_owned();
        let issue_title = issue_title.to_owned();
        let trimmed = trimmed.to_owned();
        let send_key = send_key.filter(|k| !k.is_empty()).map(str::to_owned);
        super::super::with_write_tx(&self.db, async |tx| {
            if let Some(key) = send_key.as_deref()
                && message_by_send_key_impl(tx, "user:self", key).await?.is_some()
            {
                return Ok(());
            }
            let existing_thread = {
                let mut guard = tx.lock().await;
                table(entity_link::TABLE)
                    .where_eq(link_cols::source_kind, DbEntityKind::Issue)
                    .where_eq(link_cols::source_id, issue_id.as_str())
                    .where_eq(link_cols::target_kind, DbEntityKind::Channel)
                    .where_eq(link_cols::kind, DbRelationKind::PrimaryThread)
                    .value(link_cols::target_id, &mut *guard)
                    .await?
            };
            let thread_id = match existing_thread {
                Some(tid) => tid,
                None => {
                    let default_ch = match super::room::default_id_impl(tx).await? {
                        Some(id) => id,
                        None => {
                            let id = "c1".to_owned();
                            super::room::create_channel_impl(tx, &id, true, "general", None, None, at).await?;
                            id
                        }
                    };
                    let root_id = format!("m-root-{issue_id}");
                    let root_rev = super::room::bump_revision_impl(tx, &default_ch).await?;
                    let root_num = insert_message_impl(
                        tx,
                        &NewMessage {
                            id: &root_id,
                            channel_id: &default_ch,
                            sender: "system",
                            sender_kind: "system",
                            sender_name: "System",
                            sender_agent: None,
                            kind: "notice",
                            body: &issue_title,
                            meta: None,
                            system_code: None,
                            send_key: None,
                            at,
                            revision: root_rev,
                            reply_number: None,
                        },
                    )
                    .await?;
                    super::room::touch_channel_impl(tx, &default_ch, root_num).await?;
                    let tid = format!("t-issue-{issue_id}");
                    super::room::create_thread_impl(
                        tx,
                        &super::NewThread {
                            id: &tid,
                            root_id: &root_id,
                            root_number: root_num,
                            parent_id: &default_ch,
                            at,
                        },
                    )
                    .await?;
                    super::super::link::set_primary_thread(tx, &issue_id, &tid, at).await?;
                    tid
                }
            };
            let seq = self.db.next_seq_in_tx(tx, "standalone_msg", 0).await?;
            let msg_id = format!("m-{seq}");
            let revision = super::room::bump_revision_impl(tx, &thread_id).await?;
            let number = insert_message_impl(
                tx,
                &NewMessage {
                    id: &msg_id,
                    channel_id: &thread_id,
                    sender: "user:self",
                    sender_kind: "user",
                    sender_name: "用户",
                    sender_agent: None,
                    kind: "chat",
                    body: &trimmed,
                    meta: None,
                    system_code: None,
                    send_key: send_key.as_deref(),
                    at,
                    revision,
                    reply_number: None,
                },
            )
            .await?;
            super::room::touch_channel_impl(tx, &thread_id, number).await?;
            Ok(())
        })
        .await
    }
}
