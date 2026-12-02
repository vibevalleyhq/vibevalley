//! Dual-backend persistence for notes (`note`, `note_version`, `note_change`,
//! `note_suggestion`, `note_collab`), media library items
//! (`media_library_item`), and media jobs (`media_job`).

use std::collections::{BTreeSet, HashMap, HashSet};
use std::sync::Arc;

use sea_orm::sea_query::{Alias, Condition, Expr, Func, LikeExpr, OnConflict, Order, Query, SelectStatement, SimpleExpr};
use sea_orm::{
    ActiveModelTrait, ActiveValue::Set, ColumnTrait, ConnectionTrait, EntityTrait, ExprTrait, FromQueryResult, PaginatorTrait, QueryFilter, QueryOrder,
    QuerySelect, Update,
};
use vibevalley_protocol::{
    Attachment, LibraryFileKind, LibraryItem, LibraryListRequest, LibraryOrigin, LibraryOriginKind, LibrarySort, NotePreview, NoteType, Suggestion,
    SuggestionStatus,
};

use super::with_write_tx;
use crate::db::column::{DbJson, db_json, read_db_json};
use crate::db::entity::{attachment, entity_link, media_job, media_library_item, note, note_change, note_collab, note_suggestion, note_version};
use crate::db::enums::{DbEntityKind, DbLibraryOriginKind, DbNoteChangeKind, DbNoteType, DbSuggestionStatus};
use crate::db::{Database, DbError, DbResult, Tx};

pub use vibevalley_note::store_types::{
    CollabSnapshotRow, FileChangeRow, NewNote, NewVersion, NoteCommitInput, NoteCreateCommit, NoteListFilter, NoteMetaUpdate, NoteRow, StoredSuggestion,
    VersionRow,
};
pub use vibevalley_protocol::MediaJobRow;

fn note_row_from_model(r: note::Model) -> NoteRow {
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

fn version_row_from_model(r: note_version::Model) -> VersionRow {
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

fn media_job_row(r: media_job::Model) -> MediaJobRow {
    MediaJobRow {
        id: r.id,
        kind: r.kind,
        phase: r.phase,
        data: r.data,
        created_at: r.created_at,
        updated_at: r.updated_at,
    }
}

#[derive(Debug, FromQueryResult)]
struct LibraryQueryRow {
    attachment_id: String,
    origin: DbJson<LibraryOrigin>,
    added_at: i64,
    last_at: i64,
    name: String,
    content_type: String,
    size: i64,
}

fn origin_kind(o: &LibraryOrigin) -> LibraryOriginKind {
    match o {
        LibraryOrigin::Generated { .. } => LibraryOriginKind::Generated,
        LibraryOrigin::Uploaded { .. } => LibraryOriginKind::Uploaded,
        LibraryOrigin::Fetched { .. } => LibraryOriginKind::Fetched,
    }
}

fn library_item_from_row(row: LibraryQueryRow) -> LibraryItem {
    LibraryItem {
        attachment: Attachment {
            id: row.attachment_id,
            name: row.name,
            r#type: row.content_type,
            size: row.size,
        },
        origin: row.origin.into_inner(),
        added_at: row.added_at,
        last_at: row.last_at,
    }
}

fn library_item_select() -> SelectStatement {
    Query::select()
        .column((media_library_item::Entity, media_library_item::Column::AttachmentId))
        .column((media_library_item::Entity, media_library_item::Column::Origin))
        .column((media_library_item::Entity, media_library_item::Column::AddedAt))
        .column((media_library_item::Entity, media_library_item::Column::LastAt))
        .column((attachment::Entity, attachment::Column::Name))
        .expr_as(Expr::col((attachment::Entity, attachment::Column::ContentType)), "content_type")
        .column((attachment::Entity, attachment::Column::Size))
        .from(media_library_item::Entity)
        .inner_join(
            attachment::Entity,
            Expr::col((attachment::Entity, attachment::Column::Id)).equals((media_library_item::Entity, media_library_item::Column::AttachmentId)),
        )
        .and_where(Expr::col((media_library_item::Entity, media_library_item::Column::RemovedAt)).is_null())
        .to_owned()
}

fn media_type_condition(media_type: &str) -> SimpleExpr {
    let lower_type = Func::lower(Expr::col((attachment::Entity, attachment::Column::ContentType)));
    Condition::any()
        .add(Expr::expr(lower_type.clone()).eq(media_type))
        .add(Expr::expr(lower_type).like(format!("{media_type}/%")))
        .into()
}

fn decode_stored_suggestion(row: note_suggestion::Model) -> StoredSuggestion {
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

async fn get_impl<C: ConnectionTrait>(db: &C, id: &str) -> DbResult<Option<NoteRow>> {
    Ok(note::Entity::find_by_id(id.to_owned()).one(db).await?.map(note_row_from_model))
}

async fn update_note_field_impl<C: ConnectionTrait, V: Into<sea_orm::Value>>(db: &C, id: &str, col: note::Column, val: V, at: i64) -> DbResult<()> {
    Update::many(note::Entity)
        .col_expr(col, Expr::value(val))
        .col_expr(note::Column::UpdatedAt, Expr::value(at))
        .filter(note::Column::Id.eq(id))
        .exec(db)
        .await?;
    Ok(())
}

async fn list_notes_impl<C: ConnectionTrait>(db: &C, note_type: Option<NoteType>, limit: Option<u64>) -> DbResult<Vec<NoteRow>> {
    let mut query = note::Entity::find().filter(note::Column::InTree.eq(true));
    if let Some(ty) = note_type {
        query = query.filter(note::Column::NoteType.eq(DbNoteType::from(ty)));
    }
    let mut query = query
        .order_by_asc(note::Column::SortOrder)
        .order_by_desc(note::Column::UpdatedAt)
        .order_by_asc(note::Column::Id);
    if let Some(limit) = limit {
        query = query.limit(limit);
    }
    Ok(query.all(db).await?.into_iter().map(note_row_from_model).collect())
}

async fn list_linked_notes_impl<C: ConnectionTrait>(db: &C, source_kind: DbEntityKind, source_id: &str, note_type: Option<NoteType>) -> DbResult<Vec<NoteRow>> {
    let linked_ids: Vec<String> = entity_link::Entity::find()
        .select_only()
        .column(entity_link::Column::TargetId)
        .filter(entity_link::Column::SourceKind.eq(source_kind))
        .filter(entity_link::Column::SourceId.eq(source_id))
        .filter(entity_link::Column::TargetKind.eq(DbEntityKind::Note))
        .into_tuple::<String>()
        .all(db)
        .await?;
    if linked_ids.is_empty() {
        return Ok(Vec::new());
    }
    let mut out = Vec::new();
    for chunk in linked_ids.chunks(super::MAX_SQL_BIND_PARAMS) {
        let mut q = note::Entity::find().filter(note::Column::Id.is_in(chunk.iter().cloned()));
        if let Some(ty) = note_type {
            q = q.filter(note::Column::NoteType.eq(DbNoteType::from(ty)));
        }
        let rows = q.all(db).await?;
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

async fn add_impl<C: ConnectionTrait>(db: &C, params: NewNote) -> DbResult<()> {
    note::ActiveModel {
        id: Set(params.id),
        title: Set(params.title),
        note_type: Set(params.note_type.into()),
        parent_id: Set(params.parent_id),
        sort_order: Set(params.sort_order),
        in_tree: Set(params.in_tree),
        preview_json: Set(params.preview.map(DbJson)),
        by_id: Set(params.by_id),
        by_name: Set(params.by_name),
        version: Set(params.version),
        seq: Set(0),
        human_touched_paths: Set(DbJson(Vec::new())),
        created_at: Set(params.created_at),
        updated_at: Set(params.created_at),
    }
    .insert(db)
    .await?;
    Ok(())
}

async fn add_version_impl<C: ConnectionTrait>(db: &C, params: NewVersion) -> DbResult<()> {
    note_version::ActiveModel {
        note_id: Set(params.note_id),
        version: Set(params.version),
        storage_id: Set(params.storage_id),
        size: Set(params.size),
        note: Set(params.note),
        by_id: Set(params.by_id),
        by_name: Set(params.by_name),
        created_at: Set(params.created_at),
    }
    .insert(db)
    .await?;
    Ok(())
}

async fn versions_impl<C: ConnectionTrait>(db: &C, note_id: &str) -> DbResult<Vec<VersionRow>> {
    let rows = note_version::Entity::find()
        .filter(note_version::Column::NoteId.eq(note_id))
        .order_by_asc(note_version::Column::Version)
        .all(db)
        .await?;
    Ok(rows.into_iter().map(version_row_from_model).collect())
}

async fn version_impl<C: ConnectionTrait>(db: &C, note_id: &str, version: i64) -> DbResult<Option<VersionRow>> {
    Ok(note_version::Entity::find_by_id((note_id.to_owned(), version))
        .one(db)
        .await?
        .map(version_row_from_model))
}

async fn add_suggestion_impl<C: ConnectionTrait>(db: &C, s: &StoredSuggestion) -> DbResult<()> {
    note_suggestion::ActiveModel {
        id: Set(s.wire.id.clone()),
        note_id: Set(s.wire.note_id.clone()),
        path: Set(s.wire.path.clone()),
        author: Set(s.wire.author.clone()),
        origin: Set(s.origin.clone()),
        at_rev: Set(s.wire.base_rev),
        base_hash: Set(s.wire.base_hash.clone()),
        change: Set(DbJson(s.wire.change.clone())),
        cursor_start: Set(s.wire.cursor_start.clone()),
        cursor_end: Set(s.wire.cursor_end.clone()),
        start_offset: Set(s.wire.start_offset.map(i64::from)),
        end_offset: Set(s.wire.end_offset.map(i64::from)),
        status: Set(DbSuggestionStatus::Open),
        created_at: Set(s.wire.created_at),
        resolved_at: Set(None),
        resolved_by: Set(None),
    }
    .insert(db)
    .await?;
    Ok(())
}

async fn resolve_suggestion_impl<C: ConnectionTrait>(db: &C, id: &str, status: SuggestionStatus, at: i64, by: &str) -> DbResult<()> {
    Update::many(note_suggestion::Entity)
        .col_expr(note_suggestion::Column::Status, Expr::value(DbSuggestionStatus::from(status)))
        .col_expr(note_suggestion::Column::ResolvedAt, Expr::value(Some(at)))
        .col_expr(note_suggestion::Column::ResolvedBy, Expr::value(Some(by.to_owned())))
        .filter(note_suggestion::Column::Id.eq(id))
        .filter(note_suggestion::Column::Status.eq(DbSuggestionStatus::Open))
        .exec(db)
        .await?;
    Ok(())
}

async fn stored_suggestion_impl<C: ConnectionTrait>(db: &C, id: &str) -> DbResult<Option<StoredSuggestion>> {
    Ok(note_suggestion::Entity::find_by_id(id.to_owned()).one(db).await?.map(decode_stored_suggestion))
}

async fn stored_suggestions_impl<C: ConnectionTrait>(db: &C, note_id: &str, limit: i64) -> DbResult<Vec<StoredSuggestion>> {
    Ok(note_suggestion::Entity::find()
        .filter(note_suggestion::Column::NoteId.eq(note_id))
        .order_by_asc(note_suggestion::Column::CreatedAt)
        .order_by_asc(note_suggestion::Column::Id)
        .limit(u64::try_from(limit).unwrap_or(0))
        .all(db)
        .await?
        .into_iter()
        .map(decode_stored_suggestion)
        .collect())
}

async fn collab_snapshot_impl<C: ConnectionTrait>(db: &C, note_id: &str) -> DbResult<Option<Vec<u8>>> {
    Ok(note_collab::Entity::find_by_id(note_id.to_owned()).one(db).await?.map(|m| m.snapshot))
}

async fn list_collab_snapshots_impl<C: ConnectionTrait>(db: &C, limit: i64) -> DbResult<Vec<CollabSnapshotRow>> {
    Ok(note_collab::Entity::find()
        .order_by_desc(note_collab::Column::UpdatedAt)
        .order_by_asc(note_collab::Column::NoteId)
        .limit(u64::try_from(limit.clamp(1, i64::MAX)).unwrap_or(64))
        .all(db)
        .await?
        .into_iter()
        .map(|m| CollabSnapshotRow {
            note_id: m.note_id,
            snapshot: m.snapshot,
            updated_at: m.updated_at,
        })
        .collect())
}

async fn upsert_collab_snapshot_impl<C: ConnectionTrait>(db: &C, note_id: &str, snapshot: &[u8], updated_at: i64) -> DbResult<()> {
    let model = note_collab::ActiveModel {
        note_id: Set(note_id.into()),
        snapshot: Set(snapshot.to_vec()),
        updated_at: Set(updated_at),
    };
    note_collab::Entity::insert(model)
        .on_conflict(
            OnConflict::column(note_collab::Column::NoteId)
                .update_columns([note_collab::Column::Snapshot, note_collab::Column::UpdatedAt])
                .to_owned(),
        )
        .exec(db)
        .await?;
    Ok(())
}

#[allow(clippy::too_many_arguments, reason = "records an atomic note_change row with optional frontiers and path lists")]
async fn add_file_change_impl<C: ConnectionTrait>(
    db: &C,
    note_id: &str,
    seq: i64,
    actor: &str,
    frontiers: Option<&str>,
    paths: &[String],
    deleted: &[String],
    created_at: i64,
) -> DbResult<()> {
    note_change::ActiveModel {
        note_id: Set(note_id.into()),
        seq: Set(seq),
        kind: Set(DbNoteChangeKind::Files),
        batch_id: Set(frontiers.map(str::to_owned)),
        actor: Set(actor.into()),
        targets: Set(DbJson(paths.to_vec())),
        payload: Set(db_json(&deleted)?),
        created_at: Set(created_at),
    }
    .insert(db)
    .await?;
    Ok(())
}

async fn file_changes_after_impl<C: ConnectionTrait>(db: &C, note_id: &str, seq: i64, limit: i64) -> DbResult<Vec<FileChangeRow>> {
    note_change::Entity::find()
        .filter(note_change::Column::NoteId.eq(note_id))
        .filter(note_change::Column::Kind.eq(DbNoteChangeKind::Files))
        .filter(note_change::Column::Seq.gt(seq))
        .order_by_asc(note_change::Column::Seq)
        .limit(u64::try_from(limit).unwrap_or(0))
        .all(db)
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

async fn find_media_job_impl<C: ConnectionTrait>(db: &C, id: &str) -> DbResult<Option<MediaJobRow>> {
    Ok(media_job::Entity::find_by_id(id.to_owned()).one(db).await?.map(media_job_row))
}

async fn count_media_jobs_in_phases_impl<C: ConnectionTrait>(db: &C, phases: &[&str]) -> DbResult<u64> {
    if phases.is_empty() {
        return Ok(0);
    }
    Ok(media_job::Entity::find()
        .filter(media_job::Column::Phase.is_in(phases.iter().copied()))
        .count(db)
        .await?)
}

async fn save_media_job_impl<C: ConnectionTrait>(db: &C, row: &MediaJobRow) -> DbResult<()> {
    let model = media_job::ActiveModel {
        id: Set(row.id.clone()),
        kind: Set(row.kind.clone()),
        phase: Set(row.phase.clone()),
        data: Set(row.data.clone()),
        created_at: Set(row.created_at),
        updated_at: Set(row.updated_at),
    };
    media_job::Entity::insert(model)
        .on_conflict(
            OnConflict::column(media_job::Column::Id)
                .update_columns([media_job::Column::Phase, media_job::Column::Data, media_job::Column::UpdatedAt])
                .to_owned(),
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
        get_impl(self.db.read_conn(), id).await
    }

    pub async fn list_in_channel(&self, channel_id: &str, note_type: Option<NoteType>) -> DbResult<Vec<NoteRow>> {
        list_linked_notes_impl(self.db.read_conn(), DbEntityKind::Channel, channel_id, note_type).await
    }

    pub async fn list_for_issue(&self, issue_id: &str, note_type: Option<NoteType>) -> DbResult<Vec<NoteRow>> {
        list_linked_notes_impl(self.db.read_conn(), DbEntityKind::Issue, issue_id, note_type).await
    }

    pub async fn list_children(&self, parent_id: Option<&str>, note_type: Option<NoteType>) -> DbResult<Vec<NoteRow>> {
        let mut query = note::Entity::find();
        query = match parent_id {
            Some(pid) => query.filter(note::Column::ParentId.eq(pid)),
            None => query.filter(note::Column::ParentId.is_null()).filter(note::Column::InTree.eq(true)),
        };
        if let Some(ty) = note_type {
            query = query.filter(note::Column::NoteType.eq(DbNoteType::from(ty)));
        }
        let rows = query
            .order_by_asc(note::Column::SortOrder)
            .order_by_desc(note::Column::UpdatedAt)
            .order_by_asc(note::Column::Id)
            .all(self.db.read_conn())
            .await?;
        Ok(rows.into_iter().map(note_row_from_model).collect())
    }

    pub async fn list(&self, note_type: Option<NoteType>, limit: i64) -> DbResult<Vec<NoteRow>> {
        list_notes_impl(self.db.read_conn(), note_type, Some(u64::try_from(limit).unwrap_or(0))).await
    }

    pub async fn versions_by_note_ids(&self, note_ids: &[String]) -> DbResult<HashMap<String, Vec<VersionRow>>> {
        let mut out: HashMap<String, Vec<VersionRow>> = HashMap::new();
        if note_ids.is_empty() {
            return Ok(out);
        }
        for chunk in note_ids.chunks(super::MAX_SQL_BIND_PARAMS) {
            let rows = note_version::Entity::find()
                .filter(note_version::Column::NoteId.is_in(chunk.iter().cloned()))
                .order_by_asc(note_version::Column::NoteId)
                .order_by_asc(note_version::Column::Version)
                .all(self.db.read_conn())
                .await?;
            for row in rows {
                let note_id = row.note_id.clone();
                out.entry(note_id).or_default().push(version_row_from_model(row));
            }
        }
        Ok(out)
    }

    pub async fn add_in_tx(&self, tx: &Tx, params: NewNote) -> DbResult<()> {
        add_impl(tx, params).await
    }

    pub async fn add_version_in_tx(&self, tx: &Tx, params: NewVersion) -> DbResult<()> {
        add_version_impl(tx, params).await
    }

    pub async fn set_version_in_tx(&self, tx: &Tx, id: &str, version: i64, at: i64) -> DbResult<()> {
        update_note_field_impl(tx, id, note::Column::Version, version, at).await
    }

    pub async fn set_seq_in_tx(&self, tx: &Tx, id: &str, seq: i64, at: i64) -> DbResult<()> {
        update_note_field_impl(tx, id, note::Column::Seq, seq, at).await
    }

    pub async fn rename_in_tx(&self, tx: &Tx, id: &str, title: &str, at: i64) -> DbResult<()> {
        update_note_field_impl(tx, id, note::Column::Title, title, at).await
    }

    pub async fn set_preview_in_tx(&self, tx: &Tx, id: &str, preview: Option<&NotePreview>, at: i64) -> DbResult<()> {
        update_note_field_impl(tx, id, note::Column::PreviewJson, preview.cloned().map(DbJson), at).await
    }

    pub async fn delete(&self, id: &str) -> DbResult<()> {
        with_write_tx(&self.db, async |tx| {
            // Re-parent direct children to root before deleting so the hierarchy never leaves dangling parents.
            Update::many(note::Entity)
                .col_expr(note::Column::ParentId, Expr::val(Option::<String>::None))
                .filter(note::Column::ParentId.eq(id))
                .exec(tx)
                .await?;
            entity_link::Entity::delete_many()
                .filter(
                    Condition::any()
                        .add(
                            Condition::all()
                                .add(entity_link::Column::SourceKind.eq("note"))
                                .add(entity_link::Column::SourceId.eq(id)),
                        )
                        .add(
                            Condition::all()
                                .add(entity_link::Column::TargetKind.eq("note"))
                                .add(entity_link::Column::TargetId.eq(id)),
                        ),
                )
                .exec(tx)
                .await?;
            super::delete_by_id::<note::Entity, _>(tx, id).await?;
            Ok(())
        })
        .await
    }

    pub async fn versions(&self, note_id: &str) -> DbResult<Vec<VersionRow>> {
        versions_impl(self.db.read_conn(), note_id).await
    }

    pub async fn version(&self, note_id: &str, version: i64) -> DbResult<Option<VersionRow>> {
        version_impl(self.db.read_conn(), note_id, version).await
    }

    pub async fn add_suggestion(&self, suggestion: &StoredSuggestion) -> DbResult<()> {
        add_suggestion_impl(self.db.write_conn(), suggestion).await
    }

    pub async fn resolve_suggestion(&self, id: &str, status: SuggestionStatus, at: i64, by: &str) -> DbResult<()> {
        resolve_suggestion_impl(self.db.write_conn(), id, status, at, by).await
    }

    pub async fn stored_suggestion(&self, id: &str) -> DbResult<Option<StoredSuggestion>> {
        stored_suggestion_impl(self.db.read_conn(), id).await
    }

    pub async fn stored_suggestions(&self, note_id: &str, limit: i64) -> DbResult<Vec<StoredSuggestion>> {
        stored_suggestions_impl(self.db.read_conn(), note_id, limit).await
    }

    pub async fn collab_snapshot(&self, note_id: &str) -> DbResult<Option<Vec<u8>>> {
        collab_snapshot_impl(self.db.read_conn(), note_id).await
    }

    pub async fn list_collab_snapshots(&self, limit: i64) -> DbResult<Vec<CollabSnapshotRow>> {
        list_collab_snapshots_impl(self.db.read_conn(), limit).await
    }

    pub async fn upsert_collab_snapshot(&self, note_id: &str, snapshot: &[u8], updated_at: i64) -> DbResult<()> {
        upsert_collab_snapshot_impl(self.db.write_conn(), note_id, snapshot, updated_at).await
    }

    pub async fn upsert_collab_snapshot_in_tx(&self, tx: &Tx, note_id: &str, snapshot: &[u8], updated_at: i64) -> DbResult<()> {
        upsert_collab_snapshot_impl(tx, note_id, snapshot, updated_at).await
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
        add_file_change_impl(tx, note_id, seq, actor, frontiers, paths, deleted, created_at).await
    }

    pub async fn pending_legacy_markdown_seeds(&self) -> DbResult<Vec<(String, String)>> {
        Ok(note_change::Entity::find()
            .select_only()
            .columns([note_change::Column::NoteId, note_change::Column::Payload])
            .filter(note_change::Column::Seq.eq(0))
            .filter(note_change::Column::Kind.eq(DbNoteChangeKind::Files))
            .filter(note_change::Column::Actor.eq("migration"))
            .into_tuple()
            .all(self.db.read_conn())
            .await?)
    }

    pub async fn clear_legacy_markdown_seed_in_tx(&self, tx: &Tx, note_id: &str) -> DbResult<()> {
        note_change::Entity::delete_many()
            .filter(note_change::Column::NoteId.eq(note_id))
            .filter(note_change::Column::Seq.eq(0))
            .filter(note_change::Column::Kind.eq(DbNoteChangeKind::Files))
            .filter(note_change::Column::Actor.eq("migration"))
            .exec(tx)
            .await?;
        Ok(())
    }

    pub async fn file_changes_after(&self, note_id: &str, seq: i64, limit: i64) -> DbResult<Vec<FileChangeRow>> {
        file_changes_after_impl(self.db.read_conn(), note_id, seq, limit).await
    }

    /// Prunes excess `note_change` rows per note, keeping only the newest `keep_per_note` sequences.
    /// Returns the set of all persisted note IDs (used by orphan note directory GC).
    pub async fn list_all_note_ids(&self) -> DbResult<HashSet<String>> {
        let ids: Vec<String> = note::Entity::find()
            .select_only()
            .column(note::Column::Id)
            .into_tuple()
            .all(self.db.read_conn())
            .await?;
        Ok(ids.into_iter().collect())
    }

    pub async fn prune_excess_note_changes_batch(&self, keep_per_note: u64, limit: u64) -> DbResult<u64> {
        if keep_per_note == 0 || limit == 0 {
            return Ok(0);
        }
        with_write_tx(&self.db, async |tx| {
            let note_ids: Vec<String> = note_change::Entity::find()
                .select_only()
                .column(note_change::Column::NoteId)
                .distinct()
                .into_tuple()
                .all(tx)
                .await?;
            if note_ids.is_empty() {
                return Ok(0);
            }
            let mut remaining = usize::try_from(limit).unwrap_or(usize::MAX);
            let mut deleted = 0u64;
            for note_id in note_ids {
                if remaining == 0 {
                    break;
                }
                let excess_seqs: Vec<i64> = note_change::Entity::find()
                    .select_only()
                    .column(note_change::Column::Seq)
                    .filter(note_change::Column::NoteId.eq(&note_id))
                    .order_by_desc(note_change::Column::Seq)
                    .offset(keep_per_note)
                    .limit(remaining as u64)
                    .into_tuple()
                    .all(tx)
                    .await?;
                if excess_seqs.is_empty() {
                    continue;
                }
                remaining = remaining.saturating_sub(excess_seqs.len());
                for chunk in excess_seqs.chunks(super::MAX_SQL_BIND_PARAMS - 1) {
                    let res = note_change::Entity::delete_many()
                        .filter(note_change::Column::NoteId.eq(&note_id))
                        .filter(note_change::Column::Seq.is_in(chunk.iter().copied()))
                        .exec(tx)
                        .await?;
                    deleted += res.rows_affected;
                }
            }
            Ok(deleted)
        })
        .await
    }

    // --- Media library ---

    pub async fn find_library_item(&self, attachment_id: &str) -> DbResult<Option<LibraryItem>> {
        let mut query = library_item_select();
        query.and_where(Expr::col((media_library_item::Entity, media_library_item::Column::AttachmentId)).eq(attachment_id));
        let conn = self.db.read_conn();
        let row = LibraryQueryRow::find_by_statement(conn.get_database_backend().build(&query)).one(conn).await?;
        Ok(row.map(library_item_from_row))
    }

    /// Inserts or updates a library item; a later arrival on an active item only advances `last_at`.
    pub async fn keep_library_item(&self, attachment_id: &str, origin: &LibraryOrigin, at: i64) -> DbResult<()> {
        let model = media_library_item::ActiveModel {
            attachment_id: Set(attachment_id.into()),
            kind: Set(origin_kind(origin).into()),
            origin: Set(DbJson(origin.clone())),
            added_at: Set(at),
            last_at: Set(at),
            source_job_id: Set(None),
            removed_at: Set(None),
        };
        let excluded = Alias::new("excluded");
        let was_removed = Expr::col((media_library_item::Entity, media_library_item::Column::RemovedAt)).is_not_null();
        let existing_kind = Expr::col((media_library_item::Entity, media_library_item::Column::Kind));
        let excluded_kind = Expr::col((excluded.clone(), media_library_item::Column::Kind));
        let existing_origin = Expr::col((media_library_item::Entity, media_library_item::Column::Origin));
        let excluded_origin = Expr::col((excluded.clone(), media_library_item::Column::Origin));
        let existing_last = Expr::col((media_library_item::Entity, media_library_item::Column::LastAt));
        let excluded_last = Expr::col((excluded, media_library_item::Column::LastAt));
        let on_conflict = OnConflict::column(media_library_item::Column::AttachmentId)
            .value(
                media_library_item::Column::Kind,
                Expr::case(was_removed.clone(), excluded_kind).finally(existing_kind),
            )
            .value(
                media_library_item::Column::Origin,
                Expr::case(was_removed, excluded_origin).finally(existing_origin),
            )
            .value(
                media_library_item::Column::LastAt,
                Expr::case(existing_last.clone().gte(excluded_last.clone()), existing_last).finally(excluded_last),
            )
            .value(media_library_item::Column::RemovedAt, Expr::val(Option::<i64>::None))
            .to_owned();
        media_library_item::Entity::insert(model)
            .on_conflict(on_conflict)
            .exec(self.db.write_conn())
            .await?;
        Ok(())
    }

    /// Records a media job's output attachment once per `(attachment_id, source_job_id)`.
    pub async fn record_generated_library_item(&self, attachment_id: &str, source_job_id: &str, origin: &LibraryOrigin, at: i64) -> DbResult<()> {
        let model = media_library_item::ActiveModel {
            attachment_id: Set(attachment_id.into()),
            kind: Set(origin_kind(origin).into()),
            origin: Set(DbJson(origin.clone())),
            added_at: Set(at),
            last_at: Set(at),
            source_job_id: Set(Some(source_job_id.into())),
            removed_at: Set(None),
        };
        media_library_item::Entity::insert(model)
            .on_conflict_do_nothing()
            .exec(self.db.write_conn())
            .await?;
        Ok(())
    }

    pub async fn list_library_items(&self, req: &LibraryListRequest, limit: u64) -> DbResult<Vec<LibraryItem>> {
        let mut query = library_item_select();
        if let Some(kind) = req.origin {
            query.and_where(Expr::col((media_library_item::Entity, media_library_item::Column::Kind)).eq(DbLibraryOriginKind::from(kind)));
        }
        if let Some(media_type) = req.r#type {
            match media_type {
                LibraryFileKind::Other => {
                    let known = Condition::any()
                        .add(media_type_condition("image"))
                        .add(media_type_condition("audio"))
                        .add(media_type_condition("video"));
                    query.and_where(known.not().into());
                }
                LibraryFileKind::Image | LibraryFileKind::Audio | LibraryFileKind::Video => {
                    query.and_where(media_type_condition(media_type.as_str()));
                }
            }
        }
        let conn = self.db.read_conn();
        let backend = conn.get_database_backend();
        let text = req.text.as_deref().unwrap_or("").trim().to_lowercase();
        if !text.is_empty() {
            if backend == sea_orm::DatabaseBackend::Sqlite
                && let Some(phrase) = super::fts5_trigram_phrase(&text)
            {
                let fts = Alias::new("attachment_fts");
                query
                    .join(
                        sea_orm::sea_query::JoinType::InnerJoin,
                        fts.clone(),
                        Expr::col((fts, Alias::new("rowid"))).equals((attachment::Entity, Alias::new("rowid"))),
                    )
                    .and_where(Expr::cust_with_values("attachment_fts MATCH ?", [sea_orm::Value::from(phrase)]));
            } else {
                let pattern = format!("%{}%", super::escape_like(&text));
                query.and_where(Expr::expr(Func::lower(Expr::col((attachment::Entity, attachment::Column::Name)))).like(LikeExpr::new(pattern).escape('\\')));
            }
        }
        match req.sort.unwrap_or(LibrarySort::Recent) {
            LibrarySort::Name => {
                query.order_by_expr(Func::lower(Expr::col((attachment::Entity, attachment::Column::Name))).into(), Order::Asc);
            }
            LibrarySort::Size => {
                query.order_by((attachment::Entity, attachment::Column::Size), Order::Desc);
            }
            LibrarySort::Recent => {}
        }
        query
            .order_by((media_library_item::Entity, media_library_item::Column::LastAt), Order::Desc)
            .order_by((media_library_item::Entity, media_library_item::Column::AttachmentId), Order::Asc)
            .limit(limit);

        let rows = self
            .db
            .query_metrics()
            .observe(
                "note.list_library_items",
                "SELECT media_library_item JOIN attachment",
                LibraryQueryRow::find_by_statement(backend.build(&query)).all(conn),
            )
            .await?;
        Ok(rows.into_iter().map(library_item_from_row).collect())
    }

    /// Soft-removes generated items (`source_job_id IS NOT NULL`) so they are not re-recorded,
    /// and hard-deletes uploaded/fetched items.
    pub async fn remove_library_item(&self, attachment_id: &str, at: i64) -> DbResult<()> {
        with_write_tx(&self.db, async |tx| {
            Update::many(media_library_item::Entity)
                .col_expr(media_library_item::Column::RemovedAt, Expr::value(Some(at)))
                .filter(media_library_item::Column::AttachmentId.eq(attachment_id))
                .filter(media_library_item::Column::SourceJobId.is_not_null())
                .exec(tx)
                .await?;
            media_library_item::Entity::delete_many()
                .filter(media_library_item::Column::AttachmentId.eq(attachment_id))
                .filter(media_library_item::Column::SourceJobId.is_null())
                .exec(tx)
                .await?;
            Ok(())
        })
        .await
    }

    // --- Media jobs ---

    pub async fn find_media_job(&self, id: &str) -> DbResult<Option<MediaJobRow>> {
        find_media_job_impl(self.db.read_conn(), id).await
    }

    pub async fn find_media_job_in_tx(&self, tx: &Tx, id: &str) -> DbResult<Option<MediaJobRow>> {
        find_media_job_impl(tx, id).await
    }

    pub async fn list_recent_media_jobs(&self, limit: u64) -> DbResult<Vec<MediaJobRow>> {
        let rows = media_job::Entity::find()
            .order_by_desc(media_job::Column::CreatedAt)
            .order_by_asc(media_job::Column::Id)
            .limit(limit)
            .all(self.db.read_conn())
            .await?;
        Ok(rows.into_iter().map(media_job_row).collect())
    }

    pub async fn list_media_jobs_by_phases(&self, phases: &[&str], ascending: bool) -> DbResult<Vec<MediaJobRow>> {
        if phases.is_empty() {
            return Ok(Vec::new());
        }
        let mut query = media_job::Entity::find().filter(media_job::Column::Phase.is_in(phases.iter().copied()));
        if ascending {
            query = query.order_by_asc(media_job::Column::CreatedAt).order_by_asc(media_job::Column::Id);
        }
        let rows = query.all(self.db.read_conn()).await?;
        Ok(rows.into_iter().map(media_job_row).collect())
    }

    pub async fn count_media_jobs_in_phases_in_tx(&self, tx: &Tx, phases: &[&str]) -> DbResult<u64> {
        count_media_jobs_in_phases_impl(tx, phases).await
    }

    #[cfg(test)]
    pub async fn save_media_job(&self, row: &MediaJobRow) -> DbResult<()> {
        save_media_job_impl(self.db.write_conn(), row).await
    }

    pub async fn save_media_job_in_tx(&self, tx: &Tx, row: &MediaJobRow) -> DbResult<()> {
        save_media_job_impl(tx, row).await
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

async fn set_parent_order_conn<C: ConnectionTrait>(conn: &C, id: &str, parent_id: Option<&str>, sort_order: i64, at: i64) -> DbResult<Result<(), String>> {
    if let Some(pid) = parent_id {
        if pid == id {
            return Ok(Err("note cannot be its own parent".to_owned()));
        }
        let Some(parent_row) = get_impl(conn, pid).await? else {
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
            cursor = get_impl(conn, &anc).await?.and_then(|r| r.parent_id);
        }
    }
    Update::many(note::Entity)
        .col_expr(note::Column::ParentId, Expr::value(parent_id.map(str::to_owned)))
        .col_expr(note::Column::SortOrder, Expr::value(sort_order))
        .col_expr(note::Column::UpdatedAt, Expr::value(at))
        .filter(note::Column::Id.eq(id))
        .exec(conn)
        .await?;
    Ok(Ok(()))
}

async fn record_human_touched_paths_conn<C: ConnectionTrait>(conn: &C, note_id: &str, paths: &[String]) -> DbResult<()> {
    let added: Vec<&String> = paths.iter().filter(|p| p.as_str() != "manifest.json").collect();
    if added.is_empty() {
        return Ok(());
    }
    let Some(existing) = note::Entity::find_by_id(note_id.to_owned())
        .select_only()
        .column(note::Column::HumanTouchedPaths)
        .into_tuple::<DbJson<Vec<String>>>()
        .one(conn)
        .await?
    else {
        return Ok(());
    };
    let mut set: BTreeSet<String> = existing.into_inner().into_iter().collect();
    let before = set.len();
    for path in added {
        set.insert(path.clone());
    }
    if set.len() != before {
        let updated: Vec<String> = set.into_iter().collect();
        super::update_col_by_id::<note::Entity, _, _>(conn, note::Column::Id, note_id, note::Column::HumanTouchedPaths, DbJson(updated)).await?;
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
        let svc = self.clone();
        self.transaction::<_, DbError>(move |tx| {
            Box::pin(async move {
                let note_id = commit.note.id.clone();
                let ty = commit.note.note_type;
                add_impl(tx, commit.note).await?;
                add_version_impl(tx, commit.version).await?;
                upsert_collab_snapshot_impl(tx, &note_id, &commit.doc_snapshot, commit.at).await?;
                update_note_field_impl(tx, &note_id, note::Column::Seq, 1i64, commit.at).await?;
                if let Some(iss) = commit.issue_id {
                    super::link::set_explicit_note_issue(tx, &note_id, Some(&iss), &commit.actor, commit.at).await?;
                }
                if let Some(ch) = commit.channel_id {
                    super::link::set_explicit_note_channel(tx, &note_id, &ch, &commit.actor, commit.at).await?;
                }
                add_file_change_impl(tx, &note_id, 1, &commit.actor, commit.frontiers.as_deref(), &commit.paths, &[], commit.at).await?;
                svc.sync_note_links_in_tx(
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
        })
        .await
    }

    pub async fn commit_note_edit(&self, commit: NoteCommitInput) -> DbResult<bool> {
        let svc = self.clone();
        self.transaction::<_, DbError>(move |tx| {
            Box::pin(async move {
                upsert_collab_snapshot_impl(tx, &commit.note_id, &commit.doc_snapshot, commit.at).await?;
                if let Some(ref new_title) = commit.new_title {
                    update_note_field_impl(tx, &commit.note_id, note::Column::Title, new_title.as_str(), commit.at).await?;
                }
                update_note_field_impl(tx, &commit.note_id, note::Column::Seq, commit.new_seq, commit.at).await?;
                if commit.record_human_touched {
                    record_human_touched_paths_conn(tx, &commit.note_id, &commit.written_paths).await?;
                }
                add_file_change_impl(
                    tx,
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
                    resolve_suggestion_impl(tx, sug_id, SuggestionStatus::Accepted, commit.at, resolver).await?;
                }
                match commit.parsed_links {
                    Some(ref links) => {
                        svc.sync_note_links_in_tx(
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
                            svc.note.set_preview_in_tx(tx, &commit.note_id, Some(preview), commit.at).await?;
                        }
                        Ok(false)
                    }
                }
            })
        })
        .await
    }

    pub async fn add_note_version(&self, ver: NewVersion) -> DbResult<()> {
        self.transaction::<_, DbError>(move |tx| {
            Box::pin(async move {
                let note_id = ver.note_id.clone();
                let next_ver = ver.version;
                let at = ver.created_at;
                add_version_impl(tx, ver).await?;
                update_note_field_impl(tx, &note_id, note::Column::Version, next_ver, at).await
            })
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

        let key = update.note_id.clone();
        super::retry_cas(
            &self.note.locks,
            key,
            |err: &MetaUpdateErr| matches!(err, MetaUpdateErr::Db(e) if e.is_revision_conflict()),
            |_| {
                let svc = self.clone();
                let update = update.clone();
                async move {
                    svc.transaction::<_, MetaUpdateErr>(move |tx| {
                        Box::pin(async move {
                            if let Some(ref t) = update.new_title {
                                update_note_field_impl(tx, &update.note_id, note::Column::Title, t.as_str(), update.at).await?;
                            }
                            if let Some(in_tree) = update.in_tree {
                                update_note_field_impl(tx, &update.note_id, note::Column::InTree, in_tree, update.at).await?;
                            }
                            if let Some((ref next_parent, next_sort)) = update.tree_order
                                && let Err(msg) = set_parent_order_conn(tx, &update.note_id, next_parent.as_deref(), next_sort, update.at).await?
                            {
                                return Err(MetaUpdateErr::Refused(vibevalley_core::error::refused(
                                    vibevalley_protocol::BizCode::NoteRefused,
                                    msg,
                                )));
                            }
                            if let Some(ref issue_opt) = update.explicit_issue {
                                super::link::set_explicit_note_issue(tx, &update.note_id, issue_opt.as_deref(), "user:self", update.at).await?;
                            }
                            Ok(())
                        })
                    })
                    .await
                }
            },
        )
        .await
        .map_err(|err| match err {
            MetaUpdateErr::Db(db_err) => db_err.into(),
            MetaUpdateErr::Refused(api_err) => api_err,
        })
    }
}
