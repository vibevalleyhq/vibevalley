//! Dual-backend persistence for channel messages, events, search, receipts, and deliveries.

use std::collections::HashMap;
use std::sync::LazyLock;

use v_db::{Col, FromSqlRow, IntoExec, IntoSqlVal, QbError, RawQuery, SqlNullKind, SqlRow, SqlVal, table};
use vibevalley_protocol::ParticipantId;

use super::{ChannelService, DeliveryRow, DeliveryStatus, MsgRow, NewDelivery, NewMessage, PlacedRow, SearchParams, limit_u64, limit_usize};
use crate::db::entity::channel_delivery::{self, cols as deliv_cols};
use crate::db::entity::channel_message::{self, cols as msg_cols};
use crate::db::entity::channel_participant::{self, cols as part_cols};
use crate::db::enums::{DbActorKind, DbChannelType, DbDeliveryRecipientKind, DbDeliveryStatus, DbMessageKind};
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
        recipient: r.recipient_kind.into_participant(r.recipient_id),
        reason: r.reason,
        wakes: r.wakes,
        held_by: r.held_by,
        status: r.status.into(),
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
        kind: r.kind.into(),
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
        sender_kind: r.sender_kind.into(),
        sender_agent: r.sender_agent,
    }
}

static PLACED_MSG_SELECT: LazyLock<String> = LazyLock::new(|| {
    let cols: Vec<String> = channel_message::TABLE
        .columns
        .iter()
        .map(|c| format!("\"channel_message\".\"{c}\" AS \"{c}\""))
        .collect();
    format!(
        "SELECT {}, \
            c.\"type\" AS \"channel_type\", \
            c.\"root_number\" AS \"root_number\", \
            COALESCE(c.\"parent_id\", c.\"id\") AS \"top_id\", \
            COALESCE(ch.\"name\", c.\"name\", '') AS \"channel_name\" \
         FROM \"channel_message\" \
         INNER JOIN \"channel\" c ON c.\"id\" = \"channel_message\".\"channel_id\" \
         LEFT JOIN \"channel\" ch ON ch.\"id\" = c.\"parent_id\"",
        cols.join(", ")
    )
});

fn placed_row_from_sql_row(r: &SqlRow) -> Result<PlacedRow, QbError> {
    let channel_type: DbChannelType = r.get("channel_type")?;
    Ok(PlacedRow {
        row: msg_row_from_model(channel_message::Row::from_sql_row(r)?),
        channel_type: channel_type.into(),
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

#[derive(serde::Deserialize)]
struct MetaAttachments {
    #[serde(default)]
    attachments: Vec<MetaAttachmentItem>,
}

#[derive(serde::Deserialize)]
struct MetaAttachmentItem {
    #[serde(rename = "type", default)]
    mime: String,
}

fn meta_attachment_flags(meta: Option<&str>) -> (bool, bool) {
    let Some(raw) = meta else {
        return (false, false);
    };
    let Ok(parsed) = serde_json::from_str::<MetaAttachments>(raw) else {
        return (false, false);
    };
    let has_file = !parsed.attachments.is_empty();
    let has_image = parsed.attachments.iter().any(|a| a.mime.starts_with("image/"));
    (has_file, has_image)
}

fn meta_has_file(meta: Option<&str>) -> bool {
    meta_attachment_flags(meta).0
}

fn meta_has_image(meta: Option<&str>) -> bool {
    meta_attachment_flags(meta).1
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
    .bind(SqlVal::Text(DbActorKind::from(msg.sender_kind).as_str().to_owned()))
    .sql(", ")
    .bind(SqlVal::Text(msg.sender_name.to_owned()))
    .sql(", ")
    .bind(opt_text(msg.sender_agent))
    .sql(", ")
    .bind(SqlVal::Text(DbMessageKind::from(msg.kind).as_str().to_owned()))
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
    q.sql(&PLACED_MSG_SELECT)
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
        .where_ne(msg_cols::kind, DbMessageKind::Notice)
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
    let channel_id: Option<String> = {
        let mut q = RawQuery::new(tx.backend());
        q.sql("SELECT \"channel_id\" FROM \"channel_message\" WHERE \"id\" = ")
            .bind(SqlVal::Text(id.to_owned()))
            .sql(" AND \"deleted_at\" IS NULL");
        q.query_optional(&mut *guard).await?.map(|row| row.get_index::<String>(0)).transpose()?
    };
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
    if let Some(cid) = channel_id {
        let mut dec = RawQuery::new(tx.backend());
        dec.sql(
            "UPDATE \"channel\" \
             SET \"reply_count\" = CASE WHEN \"reply_count\" > 0 THEN \"reply_count\" - 1 ELSE 0 END \
             WHERE \"id\" = ",
        )
        .bind(SqlVal::Text(cid))
        .sql(" AND \"type\" = 'thread'");
        dec.exec(&mut *guard).await?;
    }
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
    rq.sql(&PLACED_MSG_SELECT);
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

pub(super) async fn insert_delivery_impl(tx: &Tx, d: &NewDelivery<'_>) -> DbResult<i64> {
    let (rk, rid) = DbDeliveryRecipientKind::split(d.recipient);
    let mut guard = tx.lock().await;
    let saved = table(channel_delivery::TABLE)
        .insert(|s| {
            s.set(deliv_cols::message_id, d.message_id)
                .set(deliv_cols::channel_id, d.channel_id)
                .set(deliv_cols::recipient_kind, rk)
                .set(deliv_cols::recipient_id, rid)
                .set(deliv_cols::reason, d.reason)
                .set(deliv_cols::wakes, d.wakes)
                .set(deliv_cols::held_by, d.held_by)
                .set(deliv_cols::status, DbDeliveryStatus::Pending)
                .set(deliv_cols::created_at, d.at)
                .set(deliv_cols::settled_at, Option::<i64>::None)
        })
        .returning_one(&mut *guard)
        .await?;
    Ok(saved.id)
}

async fn pending_deliveries_all_impl<'a>(db: impl IntoExec<'a>) -> DbResult<Vec<DeliveryRow>> {
    Ok(table(channel_delivery::TABLE)
        .where_eq(deliv_cols::status, DbDeliveryStatus::Pending)
        .order_asc(deliv_cols::id)
        .get(db)
        .await?
        .into_iter()
        .map(delivery_row_from_model)
        .collect())
}

async fn pending_deliveries_for_recipient_impl<'a>(db: impl IntoExec<'a>, recipient: &ParticipantId, max_id: i64) -> DbResult<Vec<DeliveryRow>> {
    let (rk, rid) = DbDeliveryRecipientKind::split(recipient);
    Ok(table(channel_delivery::TABLE)
        .where_eq(deliv_cols::recipient_kind, rk)
        .where_eq(deliv_cols::recipient_id, rid)
        .where_eq(deliv_cols::status, DbDeliveryStatus::Pending)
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
        .where_eq(deliv_cols::status, DbDeliveryStatus::Pending)
        .exists(db)
        .await?)
}

async fn settle_delivery_impl(db: &Database, id: i64, status: DeliveryStatus, at: i64) -> DbResult<()> {
    let db_status = DbDeliveryStatus::from(status);
    v_db::tx(db)
        .once(|tx| async move {
            let mut guard = tx.conn().lock().await;
            let Some(delivery) = table(channel_delivery::TABLE).where_eq(deliv_cols::id, id).first(&mut *guard).await? else {
                return Ok(());
            };
            let affected = table(channel_delivery::TABLE)
                .where_eq(deliv_cols::id, id)
                .where_eq(deliv_cols::status, DbDeliveryStatus::Pending)
                .update(|s| s.set(deliv_cols::status, db_status).set(deliv_cols::settled_at, Some(at)))
                .exec(&mut *guard)
                .await?;
            // Advance monotonic `read_number` atomically for non-human deliveries only
            // (skipping synthetic pre-hire `session:issue:<id>` pool slots).
            if affected > 0
                && status == DeliveryStatus::Delivered
                && delivery.recipient_kind != DbDeliveryRecipientKind::User
                && !(delivery.recipient_kind == DbDeliveryRecipientKind::Session && delivery.recipient_id.starts_with("issue:"))
                && let Some(msg_number) = table(channel_message::TABLE)
                    .where_eq(msg_cols::id, delivery.message_id.as_str())
                    .value(msg_cols::number, &mut *guard)
                    .await?
            {
                let target_participant = if delivery.recipient_kind == DbDeliveryRecipientKind::Session {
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
        .where_eq(deliv_cols::status, DbDeliveryStatus::Pending)
        .update(|s| s.set(deliv_cols::status, DbDeliveryStatus::Withdrawn).set(deliv_cols::settled_at, Some(at)))
        .exec(&mut *guard)
        .await?;
    Ok(())
}

pub(super) async fn withdraw_deliveries_for_recipient_impl(tx: &Tx, recipient: &ParticipantId, at: i64) -> DbResult<()> {
    let (rk, rid) = DbDeliveryRecipientKind::split(recipient);
    let mut guard = tx.lock().await;
    table(channel_delivery::TABLE)
        .where_eq(deliv_cols::recipient_kind, rk)
        .where_eq(deliv_cols::recipient_id, rid)
        .where_eq(deliv_cols::status, DbDeliveryStatus::Pending)
        .update(|s| s.set(deliv_cols::status, DbDeliveryStatus::Withdrawn).set(deliv_cols::settled_at, Some(at)))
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

    pub async fn message_by_send_key_in_tx(&self, tx: &Tx, sender: &str, key: &str) -> DbResult<Option<MsgRow>> {
        message_by_send_key_impl(tx, sender, key).await
    }

    pub async fn edit_message_in_tx(&self, tx: &Tx, id: &str, body: &str, at: i64, revision: i64) -> DbResult<()> {
        edit_message_impl(tx, id, body, at, revision).await
    }

    pub async fn delete_message_in_tx(&self, tx: &Tx, id: &str, at: i64, revision: i64) -> DbResult<()> {
        delete_message_impl(tx, id, at, revision).await
    }

    pub async fn set_reactions_in_tx(&self, tx: &Tx, id: &str, reactions: Option<&str>, revision: i64) -> DbResult<()> {
        set_reactions_impl(tx, id, reactions, revision).await
    }

    pub async fn set_pinned_in_tx(&self, tx: &Tx, id: &str, at: Option<i64>, revision: i64) -> DbResult<()> {
        set_pinned_impl(tx, id, at, revision).await
    }

    pub async fn set_meta_in_tx(&self, tx: &Tx, id: &str, meta: Option<&str>, revision: i64) -> DbResult<()> {
        set_meta_impl(tx, id, meta, revision).await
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
            .where_eq(msg_cols::kind, DbMessageKind::Report)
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
            .where_eq(msg_cols::kind, DbMessageKind::Report)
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

    crate::service::db_delegate! {
        pub read fn pending_deliveries_all() -> DbResult<Vec<DeliveryRow>> => pending_deliveries_all_impl;
        pub read fn pending_deliveries_for_recipient(recipient: &ParticipantId, max_id: i64) -> DbResult<Vec<DeliveryRow>> => pending_deliveries_for_recipient_impl;
        pub read fn delivery_is_pending(id: i64) -> DbResult<bool> => delivery_is_pending_impl;
    }

    pub async fn insert_delivery_in_tx(&self, tx: &Tx, delivery: &NewDelivery<'_>) -> DbResult<i64> {
        insert_delivery_impl(tx, delivery).await
    }

    pub async fn withdraw_deliveries_for_message_in_tx(&self, tx: &Tx, message_id: &str, at: i64) -> DbResult<()> {
        withdraw_deliveries_for_message_impl(tx, message_id, at).await
    }

    pub async fn withdraw_deliveries_for_recipient_in_tx(&self, tx: &Tx, recipient: &ParticipantId, at: i64) -> DbResult<()> {
        withdraw_deliveries_for_recipient_impl(tx, recipient, at).await
    }

    pub async fn pending_deliveries_for_message(&self, message_id: &str) -> DbResult<i64> {
        Ok(table(channel_delivery::TABLE)
            .where_eq(deliv_cols::message_id, message_id)
            .where_eq(deliv_cols::status, DbDeliveryStatus::Pending)
            .count(self.db.read_pool())
            .await?)
    }

    /// Loads recent Agent -> Agent waking deliveries that occurred after the last human
    /// message in each channel, ordered oldest-first, to hydrate loop-guard [`Reach`] on startup.
    pub async fn recent_agent_wakes_since_user(&self, limit: i64) -> DbResult<Vec<(String, ParticipantId, i64)>> {
        if limit <= 0 {
            return Ok(Vec::new());
        }
        let mut q = RawQuery::new(self.db.backend());
        q.sql(
            "SELECT d.\"channel_id\", d.\"recipient_kind\", d.\"recipient_id\", d.\"created_at\" \
             FROM \"channel_delivery\" d \
             JOIN \"channel_message\" m ON m.\"id\" = d.\"message_id\" \
             WHERE d.\"wakes\" = 1 \
               AND d.\"held_by\" IS NULL \
               AND m.\"sender_kind\" = 'agent' \
               AND d.\"recipient_kind\" IN ('agent', 'session') \
               AND m.\"number\" > COALESCE( \
                   (SELECT MAX(u.\"number\") FROM \"channel_message\" u \
                    WHERE u.\"channel_id\" = d.\"channel_id\" AND u.\"sender_kind\" = 'user'), \
                   0 \
               ) \
             ORDER BY d.\"id\" DESC \
             LIMIT ",
        )
        .bind(SqlVal::Int(limit));
        let rows = q.query_all(self.db.read_pool()).await?;
        let mut out = Vec::with_capacity(rows.len());
        for row in rows {
            let channel_id = row.get_index::<String>(0)?;
            let kind = row.get_index::<DbDeliveryRecipientKind>(1)?;
            let recipient_id = row.get_index::<String>(2)?;
            let created_at = row.get_index::<i64>(3)?;
            out.push((channel_id, kind.into_participant(recipient_id), created_at));
        }
        out.reverse();
        Ok(out)
    }

    pub async fn settle_delivery(&self, id: i64, status: DeliveryStatus, at: i64) -> DbResult<()> {
        settle_delivery_impl(&self.db, id, status, at).await
    }

    pub async fn message_locations(&self, ids: &[String]) -> DbResult<HashMap<String, (String, i64)>> {
        message_locations_impl(&self.db, ids).await
    }

    /// Deletes up to `limit` settled (`status != 'pending'`) delivery rows with `settled_at < before_ms`.
    pub async fn prune_settled_deliveries_batch(&self, before_ms: i64, limit: u64) -> DbResult<u64> {
        if limit == 0 {
            return Ok(0);
        }
        let limit_i64 = i64::try_from(limit).unwrap_or(i64::MAX);
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                let mut q = RawQuery::new(tx.conn().backend());
                // Literal `status <> 'pending' AND settled_at IS NOT NULL` + `ORDER BY settled_at ASC, id ASC`
                // matches the partial index `channel_delivery_settled_prune`.
                q.sql(
                    "SELECT \"id\" FROM \"channel_delivery\" \
                     WHERE \"status\" <> 'pending' AND \"settled_at\" IS NOT NULL AND \"settled_at\" < ",
                )
                .bind(SqlVal::Int(before_ms))
                .sql(" ORDER BY \"settled_at\" ASC, \"id\" ASC LIMIT ")
                .bind(SqlVal::Int(limit_i64));
                let rows = q.query_all(&mut *guard).await?;
                let mut ids = Vec::with_capacity(rows.len());
                for row in rows {
                    ids.push(row.get_index::<i64>(0)?);
                }
                super::super::delete_by_ids_chunked(&mut *guard, channel_delivery::TABLE, deliv_cols::id, &ids).await
            })
            .await
    }
}

#[cfg(test)]
mod meta_flag_tests {
    use super::{meta_has_file, meta_has_image};

    #[test]
    fn empty_attachments_array_does_not_trigger_file_or_image_flags() {
        assert!(!meta_has_file(None));
        assert!(!meta_has_file(Some(r#"{"attachments":[]}"#)));
        assert!(!meta_has_image(Some(r#"{"attachments":[]}"#)));
        assert!(!meta_has_file(Some(r#"{"note":"literal \"attachments\" word"}"#)));
        assert!(meta_has_file(Some(r#"{"attachments":[{"type":"application/pdf"}]}"#)));
        assert!(!meta_has_image(Some(r#"{"attachments":[{"type":"application/pdf"}]}"#)));
        assert!(meta_has_file(Some(r#"{"attachments":[{"type":"image/png"}]}"#)));
        assert!(meta_has_image(Some(r#"{"attachments":[{"type":"image/png"}]}"#)));
    }
}
