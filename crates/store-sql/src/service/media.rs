//! Dual-backend persistence for media library items (`media_library_item`)
//! and asynchronous media generation jobs (`media_job`).

use std::sync::Arc;

use v_db::{IntoExec, Json, RawQuery, SqlRow, SqlVal, table};
pub use vibevalley_protocol::MediaJobRow;
use vibevalley_protocol::{Attachment, LibraryFileKind, LibraryItem, LibraryListRequest, LibraryOrigin, LibraryOriginKind, LibrarySort};

use crate::db::entity::{media_job, media_library_item};
use crate::db::enums::DbLibraryOriginKind;
use crate::db::{Database, DbBackend, DbResult, Tx};

fn media_job_row(r: media_job::Row) -> MediaJobRow {
    MediaJobRow {
        id: r.id,
        kind: r.kind,
        phase: r.phase,
        data: r.data,
        created_at: r.created_at,
        updated_at: r.updated_at,
    }
}

fn origin_kind(o: &LibraryOrigin) -> LibraryOriginKind {
    match o {
        LibraryOrigin::Generated { .. } => LibraryOriginKind::Generated,
        LibraryOrigin::Uploaded { .. } => LibraryOriginKind::Uploaded,
        LibraryOrigin::Fetched { .. } => LibraryOriginKind::Fetched,
    }
}

fn library_item_from_sql_row(row: &SqlRow) -> DbResult<LibraryItem> {
    let attachment_id: String = row.get_index(0)?;
    let origin: Json<LibraryOrigin> = row.get_index(1)?;
    let added_at: i64 = row.get_index(2)?;
    let last_at: i64 = row.get_index(3)?;
    let name: String = row.get_index(4)?;
    let content_type: String = row.get_index(5)?;
    let size: i64 = row.get_index(6)?;
    Ok(LibraryItem {
        attachment: Attachment {
            id: attachment_id,
            name,
            r#type: content_type,
            size,
            width: None,
            height: None,
        },
        origin: origin.into_inner(),
        added_at,
        last_at,
    })
}

const LIBRARY_ITEM_SELECT_FROM: &str = "SELECT \"media_library_item\".\"attachment_id\", \"media_library_item\".\"origin\", \
     \"media_library_item\".\"added_at\", \"media_library_item\".\"last_at\", \
     \"attachment\".\"name\", \"attachment\".\"type\", \"attachment\".\"size\" \
     FROM \"media_library_item\" \
     INNER JOIN \"attachment\" ON \"attachment\".\"id\" = \"media_library_item\".\"attachment_id\"";

fn push_media_type_condition(q: &mut RawQuery, media_type: &str) {
    q.sql("(LOWER(\"attachment\".\"type\") = ")
        .bind(SqlVal::Text(media_type.to_owned()))
        .sql(" OR LOWER(\"attachment\".\"type\") LIKE ")
        .bind(SqlVal::Text(format!("{media_type}/%")))
        .sql(")");
}

async fn find_job_impl<'a>(db: impl IntoExec<'a>, id: &str) -> DbResult<Option<MediaJobRow>> {
    Ok(table(media_job::TABLE).where_eq(media_job::cols::id, id).first(db).await?.map(media_job_row))
}

async fn count_jobs_in_phases_impl<'a>(db: impl IntoExec<'a>, phases: &[&str]) -> DbResult<u64> {
    if phases.is_empty() {
        return Ok(0);
    }
    let count = table(media_job::TABLE)
        .where_in(media_job::cols::phase, phases.iter().copied())
        .count(db)
        .await?;
    Ok(u64::try_from(count).unwrap_or(0))
}

async fn save_job_impl<'a>(db: impl IntoExec<'a>, row: &MediaJobRow) -> DbResult<()> {
    use media_job::cols as c;
    table(media_job::TABLE)
        .upsert(
            &[c::id.name()],
            |s| {
                s.set(c::id, row.id.as_str())
                    .set(c::kind, row.kind.as_str())
                    .set(c::phase, row.phase.as_str())
                    .set(c::data, row.data.as_str())
                    .set(c::created_at, row.created_at)
                    .set(c::updated_at, row.updated_at)
            },
            |u| u.update_cols(&[c::phase.name(), c::data.name(), c::updated_at.name()]),
        )
        .exec(db)
        .await?;
    Ok(())
}

#[derive(Clone)]
pub struct MediaService {
    db: Arc<Database>,
}

impl MediaService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    crate::service::db_delegate! {
        pub read fn find_job(id: &str) -> DbResult<Option<MediaJobRow>> => find_job_impl;
        pub tx fn find_job_in_tx(id: &str) -> DbResult<Option<MediaJobRow>> => find_job_impl;
        pub tx fn count_jobs_in_phases_in_tx(phases: &[&str]) -> DbResult<u64> => count_jobs_in_phases_impl;
    }

    pub async fn find_library_item(&self, attachment_id: &str) -> DbResult<Option<LibraryItem>> {
        let pool = self.db.read_pool();
        let mut q = RawQuery::new(pool.backend());
        q.sql(LIBRARY_ITEM_SELECT_FROM)
            .sql(" WHERE \"media_library_item\".\"removed_at\" IS NULL AND \"media_library_item\".\"attachment_id\" = ")
            .bind(SqlVal::Text(attachment_id.to_owned()))
            .sql(" LIMIT 1");
        q.query_optional(pool).await?.as_ref().map(library_item_from_sql_row).transpose()
    }

    /// Inserts or updates a library item; a later arrival on an active item only advances `last_at`.
    pub async fn keep_library_item(&self, attachment_id: &str, origin: &LibraryOrigin, at: i64) -> DbResult<()> {
        use media_library_item::cols as c;
        table(media_library_item::TABLE)
            .upsert(
                &[c::attachment_id.name()],
                |s| {
                    s.set(c::attachment_id, attachment_id)
                        .set(c::kind, DbLibraryOriginKind::from(origin_kind(origin)))
                        .set(c::origin, Json(origin.clone()))
                        .set(c::added_at, at)
                        .set(c::last_at, at)
                        .set(c::source_job_id, None::<String>)
                        .set(c::removed_at, None::<i64>)
                },
                |u| {
                    u.set_raw(
                        c::kind,
                        "CASE WHEN \"media_library_item\".\"removed_at\" IS NOT NULL THEN EXCLUDED.\"kind\" ELSE \"media_library_item\".\"kind\" END",
                    )
                    .set_raw(
                        c::origin,
                        "CASE WHEN \"media_library_item\".\"removed_at\" IS NOT NULL THEN EXCLUDED.\"origin\" ELSE \"media_library_item\".\"origin\" END",
                    )
                    .set_raw(
                        c::last_at,
                        "CASE WHEN \"media_library_item\".\"last_at\" >= EXCLUDED.\"last_at\" THEN \"media_library_item\".\"last_at\" ELSE EXCLUDED.\"last_at\" END",
                    )
                    .set_val(c::removed_at, None::<i64>)
                },
            )
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    /// Records a media job's output attachment once per `(attachment_id, source_job_id)`.
    pub async fn record_generated_library_item(&self, attachment_id: &str, source_job_id: &str, origin: &LibraryOrigin, at: i64) -> DbResult<()> {
        use media_library_item::cols as c;
        table(media_library_item::TABLE)
            .upsert(
                &[],
                |s| {
                    s.set(c::attachment_id, attachment_id)
                        .set(c::kind, DbLibraryOriginKind::from(origin_kind(origin)))
                        .set(c::origin, Json(origin.clone()))
                        .set(c::added_at, at)
                        .set(c::last_at, at)
                        .set(c::source_job_id, Some(source_job_id))
                        .set(c::removed_at, None::<i64>)
                },
                |u| u,
            )
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    pub async fn list_library_items(&self, req: &LibraryListRequest, limit: u64) -> DbResult<Vec<LibraryItem>> {
        let pool = self.db.read_pool();
        let backend = pool.backend();
        let text = req.text.as_deref().unwrap_or("").trim().to_lowercase();
        let fts_phrase = if !text.is_empty() && backend == DbBackend::Sqlite {
            super::fts5_trigram_phrase(&text)
        } else {
            None
        };

        let mut q = RawQuery::new(backend);
        q.sql(LIBRARY_ITEM_SELECT_FROM);
        if fts_phrase.is_some() {
            q.sql(" INNER JOIN \"attachment_fts\" ON \"attachment_fts\".\"rowid\" = \"attachment\".\"rowid\"");
        }
        q.sql(" WHERE \"media_library_item\".\"removed_at\" IS NULL");

        if let Some(kind) = req.origin {
            q.sql(" AND \"media_library_item\".\"kind\" = ")
                .bind(SqlVal::Text(DbLibraryOriginKind::from(kind).as_str().to_owned()));
        }
        if let Some(media_type) = req.r#type {
            match media_type {
                LibraryFileKind::Other => {
                    q.sql(" AND NOT (");
                    push_media_type_condition(&mut q, "image");
                    q.sql(" OR ");
                    push_media_type_condition(&mut q, "audio");
                    q.sql(" OR ");
                    push_media_type_condition(&mut q, "video");
                    q.sql(")");
                }
                LibraryFileKind::Image | LibraryFileKind::Audio | LibraryFileKind::Video => {
                    q.sql(" AND ");
                    push_media_type_condition(&mut q, media_type.as_str());
                }
            }
        }
        if let Some(phrase) = fts_phrase {
            q.sql(" AND attachment_fts MATCH ").bind(SqlVal::Text(phrase));
        } else if !text.is_empty() {
            let pattern = format!("%{}%", super::escape_like(&text));
            q.sql(" AND LOWER(\"attachment\".\"name\") LIKE ")
                .bind(SqlVal::Text(pattern))
                .sql(" ESCAPE '\\'");
        }

        q.sql(" ORDER BY ");
        match req.sort.unwrap_or(LibrarySort::Recent) {
            LibrarySort::Name => q.sql("LOWER(\"attachment\".\"name\") ASC, "),
            LibrarySort::Size => q.sql("\"attachment\".\"size\" DESC, "),
            LibrarySort::Recent => &mut q,
        };
        q.sql(&format!(
            "\"media_library_item\".\"last_at\" DESC, \"media_library_item\".\"attachment_id\" ASC LIMIT {limit}"
        ));

        let rows = self
            .db
            .query_metrics()
            .observe("media.list_library_items", "SELECT media_library_item JOIN attachment", q.query_all(pool))
            .await?;
        rows.iter().map(library_item_from_sql_row).collect()
    }

    /// Soft-removes generated items (`source_job_id IS NOT NULL`) so they are not re-recorded,
    /// and hard-deletes uploaded/fetched items.
    pub async fn remove_library_item(&self, attachment_id: &str, at: i64) -> DbResult<()> {
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                use media_library_item::cols as c;
                let mut guard = tx.conn().lock().await;
                table(media_library_item::TABLE)
                    .where_eq(c::attachment_id, attachment_id)
                    .where_not_null(c::source_job_id)
                    .update(|s| s.set(c::removed_at, Some(at)))
                    .exec(&mut *guard)
                    .await?;
                table(media_library_item::TABLE)
                    .where_eq(c::attachment_id, attachment_id)
                    .where_null(c::source_job_id)
                    .delete(&mut *guard)
                    .await?;
                Ok(())
            })
            .await
    }

    pub async fn list_recent_jobs(&self, limit: u64) -> DbResult<Vec<MediaJobRow>> {
        use media_job::cols as c;
        let rows = table(media_job::TABLE)
            .order_desc(c::created_at)
            .order_asc(c::id)
            .limit(usize::try_from(limit).unwrap_or(usize::MAX))
            .get(self.db.read_pool())
            .await?;
        Ok(rows.into_iter().map(media_job_row).collect())
    }

    pub async fn list_jobs_by_phases(&self, phases: &[&str], ascending: bool) -> DbResult<Vec<MediaJobRow>> {
        use media_job::cols as c;
        if phases.is_empty() {
            return Ok(Vec::new());
        }
        let rows = table(media_job::TABLE)
            .where_in(c::phase, phases.iter().copied())
            .when(ascending, |q| q.order_asc(c::created_at).order_asc(c::id))
            .get(self.db.read_pool())
            .await?;
        Ok(rows.into_iter().map(media_job_row).collect())
    }

    #[cfg(test)]
    pub async fn save_job(&self, row: &MediaJobRow) -> DbResult<()> {
        save_job_impl(self.db.write_pool(), row).await
    }

    pub async fn save_job_in_tx(&self, tx: &Tx, row: &MediaJobRow) -> DbResult<()> {
        let mut guard = tx.lock().await;
        save_job_impl(&mut *guard, row).await
    }
}
