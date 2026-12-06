//! Dual-backend persistence for content-addressed attachments (`attachment`),
//! staged media inputs (`media_input`), and job input pins (`media_input_pin`).

use std::collections::{HashMap, HashSet};
use std::sync::Arc;

use v_db::{IntoExec, Json, RawQuery, SqlVal, query_all, query_optional, table};
use vibevalley_protocol::{Attachment, MediaInput, MediaInputPhase, MediaInputRequest};

use super::sql::ReborrowExec;
use crate::db::entity::{attachment, media_input, media_input_pin, media_library_item};
use crate::db::enums::DbMediaInputPhase;
use crate::db::{Database, DbError, DbResult, Tx};

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct MediaInputQuota {
    pub bytes: i64,
    pub entries: i64,
}

fn attachment_from_row(row: attachment::Row) -> Attachment {
    Attachment {
        id: row.id,
        name: row.name,
        r#type: row.content_type,
        size: row.size,
        width: None,
        height: None,
    }
}

fn media_input_from_row(row: media_input::Row, can_delete: bool) -> MediaInput {
    let meta = row.metadata.into_inner();
    MediaInput {
        id: row.id,
        kind: meta.kind,
        name: meta.name,
        mime: meta.mime,
        size: meta.size,
        phase: row.phase.into(),
        hash: row.hash,
        created_at: row.created_at,
        expires_at: row.expires_at,
        can_delete,
    }
}

async fn find_media_input_impl(mut db: impl ReborrowExec, id: &str) -> DbResult<Option<MediaInput>> {
    let Some(row) = table(media_input::TABLE).where_eq(media_input::cols::id, id).first(db.as_exec()).await? else {
        return Ok(None);
    };
    let free = !table(media_input_pin::TABLE)
        .where_eq(media_input_pin::cols::input_id, id)
        .exists(db.as_exec())
        .await?;
    Ok(Some(media_input_from_row(row, free)))
}

async fn list_media_inputs_impl(mut db: impl ReborrowExec) -> DbResult<Vec<MediaInput>> {
    let rows = table(media_input::TABLE)
        .order_desc(media_input::cols::created_at)
        .order_asc(media_input::cols::id)
        .get(db.as_exec())
        .await?;
    let pins: Vec<String> = table(media_input_pin::TABLE)
        .distinct()
        .pluck(media_input_pin::cols::input_id, db.as_exec())
        .await?;
    let pinned: HashSet<String> = pins.into_iter().collect();
    Ok(rows
        .into_iter()
        .map(|row| {
            let free = !pinned.contains(&row.id);
            media_input_from_row(row, free)
        })
        .collect())
}

async fn media_input_quota_impl<'a>(db: impl IntoExec<'a>) -> DbResult<MediaInputQuota> {
    let Some(row) = query_optional(
        db,
        "SELECT CAST(COALESCE(SUM(\"size\"), 0) AS BIGINT) AS bytes, COUNT(\"id\") AS entries FROM \"media_input\"",
        &[],
    )
    .await?
    else {
        return Ok(MediaInputQuota::default());
    };
    Ok(MediaInputQuota {
        bytes: row.get_index::<i64>(0)?,
        entries: row.get_index::<i64>(1)?,
    })
}

async fn create_media_input_impl(mut db: impl ReborrowExec, id: &str, req: &MediaInputRequest, created_at: i64, expires_at: i64) -> DbResult<MediaInput> {
    table(media_input::TABLE)
        .insert(|s| {
            s.set(media_input::cols::id, id)
                .set(media_input::cols::metadata, Json(req.clone()))
                .set(media_input::cols::size, req.size)
                .set(media_input::cols::phase, DbMediaInputPhase::Reserved)
                .set(media_input::cols::hash, Option::<String>::None)
                .set(media_input::cols::created_at, created_at)
                .set(media_input::cols::expires_at, expires_at)
        })
        .exec(db.as_exec())
        .await?;
    find_media_input_impl(db, id)
        .await?
        .ok_or_else(|| DbError::not_found(format!("media_input {id} missing after insert")))
}

async fn pin_media_input_impl<'a>(db: impl IntoExec<'a>, input_id: &str, holder: &str) -> DbResult<()> {
    table(media_input_pin::TABLE)
        .upsert(
            &[media_input_pin::cols::input_id.name(), media_input_pin::cols::holder.name()],
            |s| s.set(media_input_pin::cols::input_id, input_id).set(media_input_pin::cols::holder, holder),
            |spec| spec,
        )
        .exec(db)
        .await?;
    Ok(())
}

#[derive(Clone)]
pub struct StorageService {
    db: Arc<Database>,
}

impl StorageService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    pub async fn insert_attachment(&self, id: &str, name: &str, content_type: &str, size: i64, created_at: i64) -> DbResult<()> {
        table(attachment::TABLE)
            .upsert(
                &[attachment::cols::id.name()],
                |s| {
                    s.set(attachment::cols::id, id)
                        .set(attachment::cols::name, name)
                        .set(attachment::cols::content_type, content_type)
                        .set(attachment::cols::size, size)
                        .set(attachment::cols::created_at, created_at)
                },
                |spec| spec,
            )
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    pub async fn find_attachment(&self, id: &str) -> DbResult<Option<Attachment>> {
        Ok(table(attachment::TABLE)
            .where_eq(attachment::cols::id, id)
            .first(self.db.read_pool())
            .await?
            .map(attachment_from_row))
    }

    /// Looks up all requested attachment ids in a single query, returning a map keyed by id.
    pub async fn find_attachments_map(&self, ids: &[String]) -> DbResult<HashMap<String, Attachment>> {
        if ids.is_empty() {
            return Ok(HashMap::new());
        }
        let rows = super::query_chunked(ids, |chunk| async move {
            Ok(table(attachment::TABLE).where_in(attachment::cols::id, chunk).get(self.db.read_pool()).await?)
        })
        .await?;
        Ok(rows.into_iter().map(|row| (row.id.clone(), attachment_from_row(row))).collect())
    }

    pub async fn find_media_input(&self, id: &str) -> DbResult<Option<MediaInput>> {
        find_media_input_impl(self.db.read_pool(), id).await
    }

    pub async fn find_media_input_write(&self, id: &str) -> DbResult<Option<MediaInput>> {
        find_media_input_impl(self.db.write_pool(), id).await
    }

    pub async fn find_media_input_in_tx(&self, tx: &Tx, id: &str) -> DbResult<Option<MediaInput>> {
        let mut guard = tx.lock().await;
        find_media_input_impl(&mut *guard, id).await
    }

    pub async fn list_media_inputs(&self) -> DbResult<Vec<MediaInput>> {
        list_media_inputs_impl(self.db.read_pool()).await
    }

    pub async fn list_media_inputs_write(&self) -> DbResult<Vec<MediaInput>> {
        list_media_inputs_impl(self.db.write_pool()).await
    }

    /// Atomically checks quota (`entries < max_entries && bytes + req.size <= max_bytes`)
    /// and inserts a `reserved` media input row. Returns `Ok(None)` if quota would be exceeded.
    #[allow(clippy::too_many_arguments)]
    pub async fn reserve_media_input(
        &self,
        id: &str,
        req: &MediaInputRequest,
        created_at: i64,
        expires_at: i64,
        max_entries: i64,
        max_bytes: i64,
    ) -> DbResult<Option<MediaInput>> {
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                let quota = media_input_quota_impl(&mut *guard).await?;
                if quota.entries >= max_entries || quota.bytes + req.size > max_bytes {
                    return Ok(None);
                }
                let created = create_media_input_impl(&mut *guard, id, req, created_at, expires_at).await?;
                Ok(Some(created))
            })
            .await
    }

    pub async fn set_media_input_phase(&self, id: &str, phase: MediaInputPhase) -> DbResult<()> {
        super::update_col_by_id(
            self.db.write_pool(),
            media_input::TABLE,
            media_input::cols::id,
            id,
            media_input::cols::phase,
            DbMediaInputPhase::from(phase),
        )
        .await
    }

    pub async fn set_media_input_hash(&self, id: &str, hash: &str) -> DbResult<()> {
        super::update_col_by_id(
            self.db.write_pool(),
            media_input::TABLE,
            media_input::cols::id,
            id,
            media_input::cols::hash,
            Some(hash),
        )
        .await
    }

    pub async fn mark_media_input_ready(&self, id: &str, expires_at: i64) -> DbResult<()> {
        table(media_input::TABLE)
            .where_eq(media_input::cols::id, id)
            .update(|s| {
                s.set(media_input::cols::phase, DbMediaInputPhase::Ready)
                    .set(media_input::cols::expires_at, expires_at)
            })
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    /// Marks any `uploading` inputs interrupted by a crash as `failed`.
    pub async fn fail_uploading_media_inputs(&self) -> DbResult<u64> {
        let affected = table(media_input::TABLE)
            .where_eq(media_input::cols::phase, DbMediaInputPhase::Uploading)
            .update(|s| s.set(media_input::cols::phase, DbMediaInputPhase::Failed))
            .exec(self.db.write_pool())
            .await?;
        Ok(affected)
    }

    /// Transitions an unpinned media input to `deleting`; returns `false` if pinned or missing.
    pub async fn mark_media_input_deleting_if_unpinned(&self, id: &str) -> DbResult<bool> {
        let pool = self.db.write_pool();
        let mut q = RawQuery::new(pool.backend());
        q.sql("UPDATE \"media_input\" SET \"phase\" = ")
            .bind(SqlVal::Text(DbMediaInputPhase::Deleting.as_str().to_owned()))
            .sql(" WHERE \"id\" = ")
            .bind(SqlVal::Text(id.to_owned()))
            .sql(" AND NOT EXISTS (SELECT 1 FROM \"media_input_pin\" WHERE \"media_input_pin\".\"input_id\" = \"media_input\".\"id\")");
        let affected = q.exec(pool).await?;
        Ok(affected > 0)
    }

    pub async fn delete_media_input(&self, id: &str) -> DbResult<()> {
        super::delete_by_id(self.db.write_pool(), media_input::TABLE, media_input::cols::id, id).await
    }

    /// Returns ids of unpinned media inputs that are expired or in `deleting` phase.
    pub async fn list_sweepable_media_input_ids(&self, now_ms: i64) -> DbResult<Vec<String>> {
        let pool = self.db.write_pool();
        let mut q = RawQuery::new(pool.backend());
        q.sql("SELECT \"id\" FROM \"media_input\" WHERE (\"expires_at\" <= ")
            .bind(SqlVal::Int(now_ms))
            .sql(" OR \"phase\" = ")
            .bind(SqlVal::Text(DbMediaInputPhase::Deleting.as_str().to_owned()))
            .sql(") AND NOT EXISTS (SELECT 1 FROM \"media_input_pin\" WHERE \"media_input_pin\".\"input_id\" = \"media_input\".\"id\")");
        let rows = q.query_all(pool).await?;
        rows.into_iter().map(|r| r.get_index::<String>(0).map_err(DbError::from)).collect()
    }

    pub async fn pin_media_input_in_tx(&self, tx: &Tx, input_id: &str, holder: &str) -> DbResult<()> {
        let mut guard = tx.lock().await;
        pin_media_input_impl(&mut *guard, input_id, holder).await
    }

    pub async fn release_media_input_pins(&self, holder: &str) -> DbResult<u64> {
        let affected = table(media_input_pin::TABLE)
            .where_eq(media_input_pin::cols::holder, holder)
            .delete(self.db.write_pool())
            .await?;
        Ok(affected)
    }

    /// Lists `(id, size, created_at)` for attachments created before `before_ms`, oldest first.
    pub async fn list_attachments_older_than(&self, before_ms: i64) -> DbResult<Vec<(String, i64, i64)>> {
        let pool = self.db.read_pool();
        let mut q = RawQuery::new(pool.backend());
        q.sql("SELECT \"id\", \"size\", \"created_at\" FROM \"attachment\" WHERE \"created_at\" < ")
            .bind(SqlVal::Int(before_ms))
            .sql(" ORDER BY \"created_at\" ASC, \"id\" ASC");
        let rows = q.query_all(pool).await?;
        let mut out = Vec::with_capacity(rows.len());
        for row in rows {
            out.push((row.get_index::<String>(0)?, row.get_index::<i64>(1)?, row.get_index::<i64>(2)?));
        }
        Ok(out)
    }

    /// Lists every `attachment.id` currently tracked in the database.
    pub async fn list_all_attachment_ids(&self) -> DbResult<HashSet<String>> {
        let ids: Vec<String> = table(attachment::TABLE).pluck(attachment::cols::id, self.db.read_pool()).await?;
        Ok(ids.into_iter().collect())
    }

    /// Computes the set of attachment IDs / hashes referenced across `media_input`,
    /// active `media_library_item`, `issue`, `issue_comment`, `media_job`, and
    /// non-deleted `channel_message` rows.
    pub async fn list_referenced_attachment_ids(&self) -> DbResult<HashSet<String>> {
        let pool = self.db.read_pool();
        let mut referenced: HashSet<String> = HashSet::new();

        let input_hashes: Vec<Option<String>> = table(media_input::TABLE)
            .where_not_null(media_input::cols::hash)
            .pluck(media_input::cols::hash, pool)
            .await?;
        for hash in input_hashes.into_iter().flatten() {
            referenced.insert(hash);
        }

        let library_ids: Vec<String> = table(media_library_item::TABLE)
            .where_null(media_library_item::cols::removed_at)
            .pluck(media_library_item::cols::attachment_id, pool)
            .await?;
        referenced.extend(library_ids);

        let all_ids: Vec<String> = table(attachment::TABLE).pluck(attachment::cols::id, pool).await?;
        let mut unreferenced: Vec<String> = all_ids.into_iter().filter(|id| !referenced.contains(id)).collect();
        if unreferenced.is_empty() {
            return Ok(referenced);
        }

        let issue_rows = query_all(pool, "SELECT \"attachments\", \"answer\", \"delivery_evidence\" FROM \"issue\"", &[]).await?;
        for row in issue_rows {
            let attachments: String = row.get_index(0)?;
            let answer: Option<String> = row.get_index(1)?;
            let delivery_evidence: Option<String> = row.get_index(2)?;
            let fields = [
                attachments.as_str(),
                answer.as_deref().unwrap_or(""),
                delivery_evidence.as_deref().unwrap_or(""),
            ];
            unreferenced.retain(|id| {
                if fields.iter().any(|text| text.contains(id.as_str())) {
                    referenced.insert(id.clone());
                    false
                } else {
                    true
                }
            });
            if unreferenced.is_empty() {
                return Ok(referenced);
            }
        }

        let comment_rows = query_all(pool, "SELECT \"attachments\", \"body\" FROM \"issue_comment\"", &[]).await?;
        for row in comment_rows {
            let attachments: String = row.get_index(0)?;
            let body: String = row.get_index(1)?;
            unreferenced.retain(|id| {
                if attachments.contains(id.as_str()) || body.contains(id.as_str()) {
                    referenced.insert(id.clone());
                    false
                } else {
                    true
                }
            });
            if unreferenced.is_empty() {
                return Ok(referenced);
            }
        }

        let media_job_rows = query_all(pool, "SELECT \"data\" FROM \"media_job\"", &[]).await?;
        for row in media_job_rows {
            let data: String = row.get_index(0)?;
            unreferenced.retain(|id| {
                if data.contains(id.as_str()) {
                    referenced.insert(id.clone());
                    false
                } else {
                    true
                }
            });
            if unreferenced.is_empty() {
                return Ok(referenced);
            }
        }

        let msg_rows = query_all(pool, "SELECT \"meta\", \"body\" FROM \"channel_message\" WHERE \"deleted_at\" IS NULL", &[]).await?;
        for row in msg_rows {
            let meta: Option<String> = row.get_index(0)?;
            let body: String = row.get_index(1)?;
            let meta_str = meta.as_deref().unwrap_or("");
            unreferenced.retain(|id| {
                if meta_str.contains(id.as_str()) || body.contains(id.as_str()) {
                    referenced.insert(id.clone());
                    false
                } else {
                    true
                }
            });
            if unreferenced.is_empty() {
                break;
            }
        }

        Ok(referenced)
    }

    /// Deletes attachments by ID in SQL-bind-safe chunks.
    pub async fn delete_attachments_batch(&self, ids: &[String]) -> DbResult<u64> {
        if ids.is_empty() {
            return Ok(0);
        }
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                super::delete_by_ids_chunked(&mut *guard, attachment::TABLE, attachment::cols::id, ids).await
            })
            .await
    }
}
