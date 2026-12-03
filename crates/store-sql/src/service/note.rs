//! Dual-backend persistence for notes (`note`, `note_version`, `note_change`,
//! `note_suggestion`, `note_collab`), media library items
//! (`media_library_item`), and media jobs (`media_job`).

use std::collections::{BTreeSet, HashMap, HashSet};
use std::sync::Arc;

use vibevalley_kit::db::{Col, IntoExec, IntoSqlVal, RawQuery, SqlRow, SqlVal, table};
use vibevalley_protocol::{
    Attachment, LibraryFileKind, LibraryItem, LibraryListRequest, LibraryOrigin, LibraryOriginKind, LibrarySort, NotePreview, NoteType, Suggestion,
    SuggestionStatus,
};

use super::sql::ReborrowExec;
use super::{MAX_SQL_BIND_PARAMS, with_write_tx};
use crate::db::column::{DbJson, db_json, read_db_json};
use crate::db::entity::{entity_link, media_job, media_library_item, note, note_change, note_collab, note_suggestion, note_version};
use crate::db::enums::{DbEntityKind, DbLibraryOriginKind, DbNoteChangeKind, DbNoteType, DbSuggestionStatus};
use crate::db::{Database, DbBackend, DbError, DbResult, Tx};

pub use vibevalley_note::store_types::{
    CollabSnapshotRow, FileChangeRow, NewNote, NewVersion, NoteCommitInput, NoteCreateCommit, NoteListFilter, NoteMetaUpdate, NoteRow, StoredSuggestion,
    VersionRow,
};
pub use vibevalley_protocol::MediaJobRow;

fn note_row_from_model(r: note::Row) -> NoteRow {
    NoteRow {
        id: r.id,
        title: r.title,
        note_type: r.note_type.into(),
        parent_id: r.parent_id,
        sort_order: r.sort_order,
        in_tree: r.in_tree,
        preview: r.preview_json.map(DbJson::into_inner),
        by_id: r.by_id,
        by_name: r.by_name,
        version: r.version,
        seq: r.seq,
        human_touched_paths: r.human_touched_paths.into_inner(),
        created_at: r.created_at,
        updated_at: r.updated_at,
    }
}

fn version_row_from_model(r: note_version::Row) -> VersionRow {
    VersionRow {
        version: r.version,
        storage_id: r.storage_id,
        size: r.size,
        note: r.note,
        by_id: r.by_id,
        by_name: r.by_name,
        created_at: r.created_at,
    }
}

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
    let origin: DbJson<LibraryOrigin> = row.get_index(1)?;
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

fn decode_stored_suggestion(row: note_suggestion::Row) -> StoredSuggestion {
    StoredSuggestion {
        wire: Suggestion {
            id: row.id,
            note_id: row.note_id,
            path: row.path,
            author: row.author,
            base_rev: row.at_rev,
            base_hash: row.base_hash,
            change: row.change.into_inner(),
            status: row.status.into(),
            created_at: row.created_at,
            resolved_at: row.resolved_at,
            resolved_by: row.resolved_by,
            cursor_start: row.cursor_start,
            cursor_end: row.cursor_end,
            start_offset: row.start_offset.and_then(|n| u32::try_from(n).ok()),
            end_offset: row.end_offset.and_then(|n| u32::try_from(n).ok()),
        },
        origin: row.origin,
    }
}

async fn get_impl<'a>(db: impl IntoExec<'a>, id: &str) -> DbResult<Option<NoteRow>> {
    Ok(table(note::TABLE).where_eq(note::cols::id, id).first(db).await?.map(note_row_from_model))
}

async fn update_note_field_impl<'a, T, V>(db: impl IntoExec<'a>, id: &str, col: Col<T>, val: V, at: i64) -> DbResult<()>
where
    V: IntoSqlVal<T>,
{
    table(note::TABLE)
        .where_eq(note::cols::id, id)
        .update(|s| s.set(col, val).set(note::cols::updated_at, at))
        .exec(db)
        .await?;
    Ok(())
}

async fn list_notes_impl<'a>(db: impl IntoExec<'a>, note_type: Option<NoteType>, limit: Option<usize>) -> DbResult<Vec<NoteRow>> {
    use note::cols as c;
    let rows = table(note::TABLE)
        .where_eq(c::in_tree, true)
        .when_some(note_type, |q, ty| q.where_eq(c::note_type, DbNoteType::from(ty)))
        .order_asc(c::sort_order)
        .order_desc(c::updated_at)
        .order_asc(c::id)
        .when_some(limit, |q, lim| q.limit(lim))
        .get(db)
        .await?;
    Ok(rows.into_iter().map(note_row_from_model).collect())
}

async fn list_linked_notes_impl(mut db: impl ReborrowExec, source_kind: DbEntityKind, source_id: &str, note_type: Option<NoteType>) -> DbResult<Vec<NoteRow>> {
    use entity_link::cols as lc;
    use note::cols as nc;
    let linked_ids: Vec<String> = table(entity_link::TABLE)
        .where_eq(lc::source_kind, source_kind)
        .where_eq(lc::source_id, source_id)
        .where_eq(lc::target_kind, DbEntityKind::Note)
        .pluck(lc::target_id, db.as_exec())
        .await?;
    if linked_ids.is_empty() {
        return Ok(Vec::new());
    }
    let mut out = Vec::with_capacity(linked_ids.len());
    for chunk in linked_ids.chunks(MAX_SQL_BIND_PARAMS - 1) {
        let rows = table(note::TABLE)
            .where_in(nc::id, chunk.iter().map(String::as_str))
            .when_some(note_type, |q, ty| q.where_eq(nc::note_type, DbNoteType::from(ty)))
            .get(db.as_exec())
            .await?;
        out.extend(rows.into_iter().map(note_row_from_model));
    }
    out.sort_by(|a, b| {
        a.sort_order
            .cmp(&b.sort_order)
            .then_with(|| b.updated_at.cmp(&a.updated_at))
            .then_with(|| a.id.cmp(&b.id))
    });
    Ok(out)
}

async fn add_impl<'a>(db: impl IntoExec<'a>, params: NewNote) -> DbResult<()> {
    use note::cols as c;
    table(note::TABLE)
        .insert(|s| {
            s.set(c::id, params.id)
                .set(c::title, params.title)
                .set(c::note_type, DbNoteType::from(params.note_type))
                .set(c::parent_id, params.parent_id)
                .set(c::sort_order, params.sort_order)
                .set(c::in_tree, params.in_tree)
                .set(c::preview_json, params.preview.map(DbJson))
                .set(c::by_id, params.by_id)
                .set(c::by_name, params.by_name)
                .set(c::version, params.version)
                .set(c::seq, 0i64)
                .set(c::human_touched_paths, DbJson(Vec::<String>::new()))
                .set(c::created_at, params.created_at)
                .set(c::updated_at, params.created_at)
        })
        .exec(db)
        .await?;
    Ok(())
}

async fn add_version_impl<'a>(db: impl IntoExec<'a>, params: NewVersion) -> DbResult<()> {
    use note_version::cols as c;
    table(note_version::TABLE)
        .insert(|s| {
            s.set(c::note_id, params.note_id)
                .set(c::version, params.version)
                .set(c::storage_id, params.storage_id)
                .set(c::size, params.size)
                .set(c::note, params.note)
                .set(c::by_id, params.by_id)
                .set(c::by_name, params.by_name)
                .set(c::created_at, params.created_at)
        })
        .exec(db)
        .await?;
    Ok(())
}

async fn versions_impl<'a>(db: impl IntoExec<'a>, note_id: &str) -> DbResult<Vec<VersionRow>> {
    use note_version::cols as c;
    let rows = table(note_version::TABLE).where_eq(c::note_id, note_id).order_asc(c::version).get(db).await?;
    Ok(rows.into_iter().map(version_row_from_model).collect())
}

async fn version_impl<'a>(db: impl IntoExec<'a>, note_id: &str, version: i64) -> DbResult<Option<VersionRow>> {
    use note_version::cols as c;
    Ok(table(note_version::TABLE)
        .where_eq(c::note_id, note_id)
        .where_eq(c::version, version)
        .first(db)
        .await?
        .map(version_row_from_model))
}

async fn add_suggestion_impl<'a>(db: impl IntoExec<'a>, sug: &StoredSuggestion) -> DbResult<()> {
    use note_suggestion::cols as c;
    table(note_suggestion::TABLE)
        .insert(|s| {
            s.set(c::id, sug.wire.id.as_str())
                .set(c::note_id, sug.wire.note_id.as_str())
                .set(c::path, sug.wire.path.as_str())
                .set(c::author, sug.wire.author.as_str())
                .set(c::origin, sug.origin.as_deref())
                .set(c::at_rev, sug.wire.base_rev)
                .set(c::base_hash, sug.wire.base_hash.as_deref())
                .set(c::change, DbJson(sug.wire.change.clone()))
                .set(c::cursor_start, sug.wire.cursor_start.as_deref())
                .set(c::cursor_end, sug.wire.cursor_end.as_deref())
                .set(c::start_offset, sug.wire.start_offset.map(i64::from))
                .set(c::end_offset, sug.wire.end_offset.map(i64::from))
                .set(c::status, DbSuggestionStatus::Open)
                .set(c::created_at, sug.wire.created_at)
                .set(c::resolved_at, None::<i64>)
                .set(c::resolved_by, None::<String>)
        })
        .exec(db)
        .await?;
    Ok(())
}

async fn resolve_suggestion_impl<'a>(db: impl IntoExec<'a>, id: &str, status: SuggestionStatus, at: i64, by: &str) -> DbResult<()> {
    use note_suggestion::cols as c;
    table(note_suggestion::TABLE)
        .where_eq(c::id, id)
        .where_eq(c::status, DbSuggestionStatus::Open)
        .update(|s| {
            s.set(c::status, DbSuggestionStatus::from(status))
                .set(c::resolved_at, Some(at))
                .set(c::resolved_by, Some(by))
        })
        .exec(db)
        .await?;
    Ok(())
}

async fn stored_suggestion_impl<'a>(db: impl IntoExec<'a>, id: &str) -> DbResult<Option<StoredSuggestion>> {
    Ok(table(note_suggestion::TABLE)
        .where_eq(note_suggestion::cols::id, id)
        .first(db)
        .await?
        .map(decode_stored_suggestion))
}

async fn stored_suggestions_impl<'a>(db: impl IntoExec<'a>, note_id: &str, limit: i64) -> DbResult<Vec<StoredSuggestion>> {
    use note_suggestion::cols as c;
    Ok(table(note_suggestion::TABLE)
        .where_eq(c::note_id, note_id)
        .order_asc(c::created_at)
        .order_asc(c::id)
        .limit(usize::try_from(limit).unwrap_or(0))
        .get(db)
        .await?
        .into_iter()
        .map(decode_stored_suggestion)
        .collect())
}

async fn collab_snapshot_impl<'a>(db: impl IntoExec<'a>, note_id: &str) -> DbResult<Option<Vec<u8>>> {
    use note_collab::cols as c;
    Ok(table(note_collab::TABLE).where_eq(c::note_id, note_id).value(c::snapshot, db).await?)
}

async fn list_collab_snapshots_impl<'a>(db: impl IntoExec<'a>, limit: i64) -> DbResult<Vec<CollabSnapshotRow>> {
    use note_collab::cols as c;
    Ok(table(note_collab::TABLE)
        .order_desc(c::updated_at)
        .order_asc(c::note_id)
        .limit(usize::try_from(limit.clamp(1, i64::MAX)).unwrap_or(64))
        .get(db)
        .await?
        .into_iter()
        .map(|m| CollabSnapshotRow {
            note_id: m.note_id,
            snapshot: m.snapshot,
            updated_at: m.updated_at,
        })
        .collect())
}

async fn upsert_collab_snapshot_impl<'a>(db: impl IntoExec<'a>, note_id: &str, snapshot: &[u8], updated_at: i64) -> DbResult<()> {
    use note_collab::cols as c;
    table(note_collab::TABLE)
        .upsert(
            &[c::note_id.name()],
            |s| s.set(c::note_id, note_id).set(c::snapshot, snapshot).set(c::updated_at, updated_at),
            |u| u.update_cols(&[c::snapshot.name(), c::updated_at.name()]),
        )
        .exec(db)
        .await?;
    Ok(())
}

#[allow(clippy::too_many_arguments, reason = "records an atomic note_change row with optional frontiers and path lists")]
async fn add_file_change_impl<'a>(
    db: impl IntoExec<'a>,
    note_id: &str,
    seq: i64,
    actor: &str,
    frontiers: Option<&str>,
    paths: &[String],
    deleted: &[String],
    created_at: i64,
) -> DbResult<()> {
    use note_change::cols as c;
    let payload = db_json(&deleted)?;
    table(note_change::TABLE)
        .insert(|s| {
            s.set(c::note_id, note_id)
                .set(c::seq, seq)
                .set(c::kind, DbNoteChangeKind::Files)
                .set(c::batch_id, frontiers)
                .set(c::actor, actor)
                .set(c::targets, DbJson(paths.to_vec()))
                .set(c::payload, payload)
                .set(c::created_at, created_at)
        })
        .exec(db)
        .await?;
    Ok(())
}

async fn file_changes_after_impl<'a>(db: impl IntoExec<'a>, note_id: &str, seq: i64, limit: i64) -> DbResult<Vec<FileChangeRow>> {
    use note_change::cols as c;
    table(note_change::TABLE)
        .where_eq(c::note_id, note_id)
        .where_eq(c::kind, DbNoteChangeKind::Files)
        .where_gt(c::seq, seq)
        .order_asc(c::seq)
        .limit(usize::try_from(limit).unwrap_or(0))
        .get(db)
        .await?
        .into_iter()
        .map(|r| {
            Ok(FileChangeRow {
                seq: r.seq,
                frontiers: r.batch_id,
                actor: r.actor,
                paths: r.targets.into_inner(),
                deleted: read_db_json(r.payload)?,
            })
        })
        .collect()
}

async fn find_media_job_impl<'a>(db: impl IntoExec<'a>, id: &str) -> DbResult<Option<MediaJobRow>> {
    Ok(table(media_job::TABLE).where_eq(media_job::cols::id, id).first(db).await?.map(media_job_row))
}

async fn count_media_jobs_in_phases_impl<'a>(db: impl IntoExec<'a>, phases: &[&str]) -> DbResult<u64> {
    if phases.is_empty() {
        return Ok(0);
    }
    let count = table(media_job::TABLE)
        .where_in(media_job::cols::phase, phases.iter().copied())
        .count(db)
        .await?;
    Ok(u64::try_from(count).unwrap_or(0))
}

async fn save_media_job_impl<'a>(db: impl IntoExec<'a>, row: &MediaJobRow) -> DbResult<()> {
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
pub struct NoteService {
    db: Arc<Database>,
    locks: Arc<vibevalley_kit::sync::KeyLock<String>>,
}

impl NoteService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self {
            db,
            locks: Arc::new(vibevalley_kit::sync::KeyLock::new()),
        }
    }

    pub async fn get(&self, id: &str) -> DbResult<Option<NoteRow>> {
        get_impl(self.db.read_pool(), id).await
    }

    pub async fn list_in_channel(&self, channel_id: &str, note_type: Option<NoteType>) -> DbResult<Vec<NoteRow>> {
        list_linked_notes_impl(self.db.read_pool(), DbEntityKind::Channel, channel_id, note_type).await
    }

    pub async fn list_for_issue(&self, issue_id: &str, note_type: Option<NoteType>) -> DbResult<Vec<NoteRow>> {
        list_linked_notes_impl(self.db.read_pool(), DbEntityKind::Issue, issue_id, note_type).await
    }

    pub async fn list_children(&self, parent_id: Option<&str>, note_type: Option<NoteType>) -> DbResult<Vec<NoteRow>> {
        use note::cols as c;
        let rows = table(note::TABLE)
            .when_some(parent_id, |q, pid| q.where_eq(c::parent_id, Some(pid)))
            .when(parent_id.is_none(), |q| q.where_null(c::parent_id).where_eq(c::in_tree, true))
            .when_some(note_type, |q, ty| q.where_eq(c::note_type, DbNoteType::from(ty)))
            .order_asc(c::sort_order)
            .order_desc(c::updated_at)
            .order_asc(c::id)
            .get(self.db.read_pool())
            .await?;
        Ok(rows.into_iter().map(note_row_from_model).collect())
    }

    pub async fn list(&self, note_type: Option<NoteType>, limit: i64) -> DbResult<Vec<NoteRow>> {
        list_notes_impl(self.db.read_pool(), note_type, Some(usize::try_from(limit).unwrap_or(0))).await
    }

    pub async fn versions_by_note_ids(&self, note_ids: &[String]) -> DbResult<HashMap<String, Vec<VersionRow>>> {
        use note_version::cols as c;
        let rows = super::query_chunked(note_ids, |chunk| async move {
            Ok(table(note_version::TABLE)
                .where_in(c::note_id, chunk)
                .order_asc(c::note_id)
                .order_asc(c::version)
                .get(self.db.read_pool())
                .await?)
        })
        .await?;
        let mut out: HashMap<String, Vec<VersionRow>> = HashMap::new();
        for row in rows {
            out.entry(row.note_id.clone()).or_default().push(version_row_from_model(row));
        }
        Ok(out)
    }

    pub async fn add_in_tx(&self, tx: &Tx, params: NewNote) -> DbResult<()> {
        let mut guard = tx.lock().await;
        add_impl(&mut *guard, params).await
    }

    pub async fn add_version_in_tx(&self, tx: &Tx, params: NewVersion) -> DbResult<()> {
        let mut guard = tx.lock().await;
        add_version_impl(&mut *guard, params).await
    }

    pub async fn set_version_in_tx(&self, tx: &Tx, id: &str, version: i64, at: i64) -> DbResult<()> {
        let mut guard = tx.lock().await;
        update_note_field_impl(&mut *guard, id, note::cols::version, version, at).await
    }

    pub async fn set_seq_in_tx(&self, tx: &Tx, id: &str, seq: i64, at: i64) -> DbResult<()> {
        let mut guard = tx.lock().await;
        update_note_field_impl(&mut *guard, id, note::cols::seq, seq, at).await
    }

    pub async fn rename_in_tx(&self, tx: &Tx, id: &str, title: &str, at: i64) -> DbResult<()> {
        let mut guard = tx.lock().await;
        update_note_field_impl(&mut *guard, id, note::cols::title, title, at).await
    }

    pub async fn set_preview_in_tx(&self, tx: &Tx, id: &str, preview: Option<&NotePreview>, at: i64) -> DbResult<()> {
        let mut guard = tx.lock().await;
        update_note_field_impl(&mut *guard, id, note::cols::preview_json, preview.cloned().map(DbJson), at).await
    }

    pub async fn delete(&self, id: &str) -> DbResult<()> {
        with_write_tx(&self.db, async |tx| {
            use entity_link::cols as lc;
            use note::cols as nc;
            let mut guard = tx.lock().await;
            // Re-parent direct children to root before deleting so the hierarchy never leaves dangling parents.
            table(note::TABLE)
                .where_eq(nc::parent_id, Some(id))
                .update(|s| s.set(nc::parent_id, None::<String>))
                .exec(&mut *guard)
                .await?;
            table(entity_link::TABLE)
                .where_any(|q| {
                    q.where_all(|q| q.where_eq(lc::source_kind, DbEntityKind::Note).where_eq(lc::source_id, id))
                        .where_all(|q| q.where_eq(lc::target_kind, DbEntityKind::Note).where_eq(lc::target_id, id))
                })
                .delete(&mut *guard)
                .await?;
            super::delete_by_id(&mut *guard, note::TABLE, nc::id, id).await?;
            Ok(())
        })
        .await
    }

    pub async fn versions(&self, note_id: &str) -> DbResult<Vec<VersionRow>> {
        versions_impl(self.db.read_pool(), note_id).await
    }

    pub async fn version(&self, note_id: &str, version: i64) -> DbResult<Option<VersionRow>> {
        version_impl(self.db.read_pool(), note_id, version).await
    }

    pub async fn add_suggestion(&self, suggestion: &StoredSuggestion) -> DbResult<()> {
        add_suggestion_impl(self.db.write_pool(), suggestion).await
    }

    pub async fn resolve_suggestion(&self, id: &str, status: SuggestionStatus, at: i64, by: &str) -> DbResult<()> {
        resolve_suggestion_impl(self.db.write_pool(), id, status, at, by).await
    }

    pub async fn stored_suggestion(&self, id: &str) -> DbResult<Option<StoredSuggestion>> {
        stored_suggestion_impl(self.db.read_pool(), id).await
    }

    pub async fn stored_suggestions(&self, note_id: &str, limit: i64) -> DbResult<Vec<StoredSuggestion>> {
        stored_suggestions_impl(self.db.read_pool(), note_id, limit).await
    }

    pub async fn collab_snapshot(&self, note_id: &str) -> DbResult<Option<Vec<u8>>> {
        collab_snapshot_impl(self.db.read_pool(), note_id).await
    }

    pub async fn list_collab_snapshots(&self, limit: i64) -> DbResult<Vec<CollabSnapshotRow>> {
        list_collab_snapshots_impl(self.db.read_pool(), limit).await
    }

    pub async fn upsert_collab_snapshot(&self, note_id: &str, snapshot: &[u8], updated_at: i64) -> DbResult<()> {
        upsert_collab_snapshot_impl(self.db.write_pool(), note_id, snapshot, updated_at).await
    }

    pub async fn upsert_collab_snapshot_in_tx(&self, tx: &Tx, note_id: &str, snapshot: &[u8], updated_at: i64) -> DbResult<()> {
        let mut guard = tx.lock().await;
        upsert_collab_snapshot_impl(&mut *guard, note_id, snapshot, updated_at).await
    }

    #[allow(clippy::too_many_arguments)]
    pub async fn add_file_change_in_tx(
        &self,
        tx: &Tx,
        note_id: &str,
        seq: i64,
        actor: &str,
        frontiers: Option<&str>,
        paths: &[String],
        deleted: &[String],
        created_at: i64,
    ) -> DbResult<()> {
        let mut guard = tx.lock().await;
        add_file_change_impl(&mut *guard, note_id, seq, actor, frontiers, paths, deleted, created_at).await
    }

    pub async fn pending_legacy_markdown_seeds(&self) -> DbResult<Vec<(String, String)>> {
        let pool = self.db.read_pool();
        let mut q = RawQuery::new(pool.backend());
        q.sql("SELECT \"note_id\", \"payload\" FROM \"note_change\" WHERE \"seq\" = 0 AND \"kind\" = ")
            .bind(SqlVal::Text(DbNoteChangeKind::Files.as_str().to_owned()))
            .sql(" AND \"actor\" = ")
            .bind(SqlVal::Text("migration".to_owned()));
        let rows = q.query_all(pool).await?;
        let mut out = Vec::with_capacity(rows.len());
        for row in rows {
            out.push((row.get_index(0)?, row.get_index(1)?));
        }
        Ok(out)
    }

    pub async fn clear_legacy_markdown_seed_in_tx(&self, tx: &Tx, note_id: &str) -> DbResult<()> {
        use note_change::cols as c;
        let mut guard = tx.lock().await;
        table(note_change::TABLE)
            .where_eq(c::note_id, note_id)
            .where_eq(c::seq, 0i64)
            .where_eq(c::kind, DbNoteChangeKind::Files)
            .where_eq(c::actor, "migration")
            .delete(&mut *guard)
            .await?;
        Ok(())
    }

    pub async fn file_changes_after(&self, note_id: &str, seq: i64, limit: i64) -> DbResult<Vec<FileChangeRow>> {
        file_changes_after_impl(self.db.read_pool(), note_id, seq, limit).await
    }

    /// Returns the set of all persisted note IDs (used by orphan note directory GC).
    pub async fn list_all_note_ids(&self) -> DbResult<HashSet<String>> {
        let ids: Vec<String> = table(note::TABLE).pluck(note::cols::id, self.db.read_pool()).await?;
        Ok(ids.into_iter().collect())
    }

    /// Prunes excess `note_change` rows per note, keeping only the newest `keep_per_note` sequences.
    pub async fn prune_excess_note_changes_batch(&self, keep_per_note: u64, limit: u64) -> DbResult<u64> {
        let (deleted, _) = super::prune_excess_per_parent_batch(
            &self.db,
            note_change::TABLE,
            note_change::cols::note_id,
            note_change::cols::seq,
            keep_per_note,
            limit,
        )
        .await?;
        Ok(deleted)
    }

    // --- Media library ---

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
                        .set(c::origin, DbJson(origin.clone()))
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
                        .set(c::origin, DbJson(origin.clone()))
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
            .observe("note.list_library_items", "SELECT media_library_item JOIN attachment", q.query_all(pool))
            .await?;
        rows.iter().map(library_item_from_sql_row).collect()
    }

    /// Soft-removes generated items (`source_job_id IS NOT NULL`) so they are not re-recorded,
    /// and hard-deletes uploaded/fetched items.
    pub async fn remove_library_item(&self, attachment_id: &str, at: i64) -> DbResult<()> {
        with_write_tx(&self.db, async |tx| {
            use media_library_item::cols as c;
            let mut guard = tx.lock().await;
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

    // --- Media jobs ---

    pub async fn find_media_job(&self, id: &str) -> DbResult<Option<MediaJobRow>> {
        find_media_job_impl(self.db.read_pool(), id).await
    }

    pub async fn find_media_job_in_tx(&self, tx: &Tx, id: &str) -> DbResult<Option<MediaJobRow>> {
        let mut guard = tx.lock().await;
        find_media_job_impl(&mut *guard, id).await
    }

    pub async fn list_recent_media_jobs(&self, limit: u64) -> DbResult<Vec<MediaJobRow>> {
        use media_job::cols as c;
        let rows = table(media_job::TABLE)
            .order_desc(c::created_at)
            .order_asc(c::id)
            .limit(usize::try_from(limit).unwrap_or(usize::MAX))
            .get(self.db.read_pool())
            .await?;
        Ok(rows.into_iter().map(media_job_row).collect())
    }

    pub async fn list_media_jobs_by_phases(&self, phases: &[&str], ascending: bool) -> DbResult<Vec<MediaJobRow>> {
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

    pub async fn count_media_jobs_in_phases_in_tx(&self, tx: &Tx, phases: &[&str]) -> DbResult<u64> {
        let mut guard = tx.lock().await;
        count_media_jobs_in_phases_impl(&mut *guard, phases).await
    }

    #[cfg(test)]
    pub async fn save_media_job(&self, row: &MediaJobRow) -> DbResult<()> {
        save_media_job_impl(self.db.write_pool(), row).await
    }

    pub async fn save_media_job_in_tx(&self, tx: &Tx, row: &MediaJobRow) -> DbResult<()> {
        let mut guard = tx.lock().await;
        save_media_job_impl(&mut *guard, row).await
    }
}

struct SyncNoteLinks<'a> {
    note_id: &'a str,
    ty: NoteType,
    links: &'a [vibevalley_protocol::NoteLinkRef],
    preview: Option<&'a NotePreview>,
    acceptance: Option<&'a vibevalley_protocol::AcceptanceProgress>,
    actor: &'a str,
    at: i64,
}

async fn set_parent_order_conn(mut db: impl ReborrowExec, id: &str, parent_id: Option<&str>, sort_order: i64, at: i64) -> DbResult<Result<(), String>> {
    use note::cols as c;
    if let Some(pid) = parent_id {
        if pid == id {
            return Ok(Err("note cannot be its own parent".to_owned()));
        }
        let Some(parent_row) = get_impl(db.as_exec(), pid).await? else {
            return Ok(Err(format!("parent note {pid} not found")));
        };
        let mut cursor = parent_row.parent_id;
        let mut visited: HashSet<String> = HashSet::from([pid.to_owned()]);
        while let Some(anc) = cursor {
            if anc == id {
                return Ok(Err("cannot move note under one of its descendants".to_owned()));
            }
            if !visited.insert(anc.clone()) {
                break;
            }
            cursor = get_impl(db.as_exec(), &anc).await?.and_then(|r| r.parent_id);
        }
    }
    table(note::TABLE)
        .where_eq(c::id, id)
        .update(|s| s.set(c::parent_id, parent_id).set(c::sort_order, sort_order).set(c::updated_at, at))
        .exec(db.as_exec())
        .await?;
    Ok(Ok(()))
}

async fn record_human_touched_paths_conn(mut db: impl ReborrowExec, note_id: &str, paths: &[String]) -> DbResult<()> {
    use note::cols as c;
    let added: Vec<&String> = paths.iter().filter(|p| p.as_str() != "manifest.json").collect();
    if added.is_empty() {
        return Ok(());
    }
    let Some(existing) = table(note::TABLE).where_eq(c::id, note_id).value(c::human_touched_paths, db.as_exec()).await? else {
        return Ok(());
    };
    let mut set: BTreeSet<String> = existing.into_inner().into_iter().collect();
    let before = set.len();
    for path in added {
        set.insert(path.clone());
    }
    if set.len() != before {
        let updated: Vec<String> = set.into_iter().collect();
        super::update_col_by_id(db.as_exec(), note::TABLE, c::id, note_id, c::human_touched_paths, DbJson(updated)).await?;
    }
    Ok(())
}

impl super::Service {
    async fn sync_note_links_in_tx(&self, tx: &Tx, input: SyncNoteLinks<'_>) -> DbResult<bool> {
        super::link::replace_parsed_links_conn(
            tx,
            &vibevalley_protocol::EntityRef::Note { id: input.note_id.to_owned() },
            input.links,
            input.actor,
            input.at,
        )
        .await?;
        if let Some(preview) = input.preview {
            self.note.set_preview_in_tx(tx, input.note_id, Some(preview), input.at).await?;
        }
        if let Some(progress) = input.acceptance
            && self.issue.set_acceptance_progress_in_tx(tx, input.note_id, progress).await?
        {
            return Ok(true);
        }
        if input.ty == NoteType::Doc
            && let Some(owning_issue) = self.issue.find_by_body_note_id_in_tx(tx, input.note_id).await?
        {
            super::link::replace_parsed_links_conn(
                tx,
                &vibevalley_protocol::EntityRef::Issue { id: owning_issue.id },
                input.links,
                input.actor,
                input.at,
            )
            .await?;
            return Ok(true);
        }
        Ok(false)
    }

    pub async fn create_note_commit(&self, commit: NoteCreateCommit) -> DbResult<()> {
        with_write_tx(&self.database, async |tx| {
            let note_id = commit.note.id.clone();
            let ty = commit.note.note_type;
            {
                let mut guard = tx.lock().await;
                add_impl(&mut *guard, commit.note).await?;
                add_version_impl(&mut *guard, commit.version).await?;
                upsert_collab_snapshot_impl(&mut *guard, &note_id, &commit.doc_snapshot, commit.at).await?;
                update_note_field_impl(&mut *guard, &note_id, note::cols::seq, 1i64, commit.at).await?;
            }
            if let Some(iss) = commit.issue_id {
                super::link::set_explicit_note_issue(tx, &note_id, Some(&iss), &commit.actor, commit.at).await?;
            }
            if let Some(ch) = commit.channel_id {
                super::link::set_explicit_note_channel(tx, &note_id, &ch, &commit.actor, commit.at).await?;
            }
            {
                let mut guard = tx.lock().await;
                add_file_change_impl(
                    &mut *guard,
                    &note_id,
                    1,
                    &commit.actor,
                    commit.frontiers.as_deref(),
                    &commit.paths,
                    &[],
                    commit.at,
                )
                .await?;
            }
            self.sync_note_links_in_tx(
                tx,
                SyncNoteLinks {
                    note_id: &note_id,
                    ty,
                    links: &commit.parsed_links,
                    preview: commit.sync_preview.as_ref(),
                    acceptance: None,
                    actor: &commit.actor,
                    at: commit.at,
                },
            )
            .await?;
            Ok(())
        })
        .await
    }

    pub async fn commit_note_edit(&self, commit: NoteCommitInput) -> DbResult<bool> {
        with_write_tx(&self.database, async |tx| {
            {
                let mut guard = tx.lock().await;
                upsert_collab_snapshot_impl(&mut *guard, &commit.note_id, &commit.doc_snapshot, commit.at).await?;
                if let Some(ref new_title) = commit.new_title {
                    update_note_field_impl(&mut *guard, &commit.note_id, note::cols::title, new_title.as_str(), commit.at).await?;
                }
                update_note_field_impl(&mut *guard, &commit.note_id, note::cols::seq, commit.new_seq, commit.at).await?;
                if commit.record_human_touched {
                    record_human_touched_paths_conn(&mut *guard, &commit.note_id, &commit.written_paths).await?;
                }
                add_file_change_impl(
                    &mut *guard,
                    &commit.note_id,
                    commit.new_seq,
                    &commit.actor,
                    commit.frontiers.as_deref(),
                    &commit.written_paths,
                    &commit.deleted_paths,
                    commit.at,
                )
                .await?;
                if let Some((ref sug_id, ref resolver)) = commit.accepted_suggestion {
                    resolve_suggestion_impl(&mut *guard, sug_id, SuggestionStatus::Accepted, commit.at, resolver).await?;
                }
            }
            match commit.parsed_links {
                Some(ref links) => {
                    self.sync_note_links_in_tx(
                        tx,
                        SyncNoteLinks {
                            note_id: &commit.note_id,
                            ty: commit.note_type,
                            links,
                            preview: commit.preview.as_ref(),
                            acceptance: commit.acceptance.as_ref(),
                            actor: &commit.actor,
                            at: commit.at,
                        },
                    )
                    .await
                }
                None => {
                    if let Some(ref preview) = commit.preview {
                        self.note.set_preview_in_tx(tx, &commit.note_id, Some(preview), commit.at).await?;
                    }
                    Ok(false)
                }
            }
        })
        .await
    }

    pub async fn add_note_version(&self, ver: NewVersion) -> DbResult<()> {
        with_write_tx(&self.database, async |tx| {
            let note_id = ver.note_id.clone();
            let next_ver = ver.version;
            let at = ver.created_at;
            let mut guard = tx.lock().await;
            add_version_impl(&mut *guard, ver).await?;
            update_note_field_impl(&mut *guard, &note_id, note::cols::version, next_ver, at).await
        })
        .await
    }

    pub async fn update_note_meta(&self, update: NoteMetaUpdate) -> Result<(), vibevalley_protocol::ApiError> {
        enum MetaUpdateErr {
            Db(DbError),
            Refused(vibevalley_protocol::ApiError),
        }
        impl From<DbError> for MetaUpdateErr {
            fn from(err: DbError) -> Self {
                Self::Db(err)
            }
        }

        let note_id = update.note_id.clone();
        let update = Arc::new(update);
        vibevalley_kit::db::tx(self)
            .locked(&self.note.locks, note_id)
            .attempts(super::DEFAULT_CAS_ATTEMPTS)
            .retry_if(|err: &MetaUpdateErr| matches!(err, MetaUpdateErr::Db(e) if e.is_revision_conflict()))
            .execute(move |tx| {
                let update = Arc::clone(&update);
                async move {
                    {
                        let mut guard = tx.conn().lock().await;
                        if let Some(ref t) = update.new_title {
                            update_note_field_impl(&mut *guard, &update.note_id, note::cols::title, t.as_str(), update.at).await?;
                        }
                        if let Some(in_tree) = update.in_tree {
                            update_note_field_impl(&mut *guard, &update.note_id, note::cols::in_tree, in_tree, update.at).await?;
                        }
                        if let Some((ref next_parent, next_sort)) = update.tree_order
                            && let Err(msg) = set_parent_order_conn(&mut *guard, &update.note_id, next_parent.as_deref(), next_sort, update.at).await?
                        {
                            return Err(MetaUpdateErr::Refused(vibevalley_core::error::refused(
                                vibevalley_protocol::BizCode::NoteRefused,
                                msg,
                            )));
                        }
                    }
                    if let Some(ref issue_opt) = update.explicit_issue {
                        super::link::set_explicit_note_issue(tx.conn(), &update.note_id, issue_opt.as_deref(), "user:self", update.at).await?;
                    }
                    Ok(())
                }
            })
            .await
            .map_err(|err| match err {
                MetaUpdateErr::Db(db_err) => db_err.into(),
                MetaUpdateErr::Refused(api_err) => api_err,
            })
    }
}
