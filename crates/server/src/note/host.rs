//! Server [`NoteHost`] implementation bridging [`vibevalley_note::service::NoteManager`]
//! onto [`Context`], [`Storage`], and [`Media`].

use std::collections::HashMap;
use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_kit::core::time::SharedClock;
use vibevalley_kit::net::outbound::Fetch;
use vibevalley_kit::task::TaskGroup;
use vibevalley_note::host::{ImportedAttachment, IssueAcceptanceNote, NoteBoxFuture, NoteHost};
use vibevalley_note::store_types::{
    FileChangeRow, NewVersion, NoteCommitInput, NoteCreateCommit, NoteListFilter, NoteMetaUpdate, NoteRow, StoredSuggestion, VersionRow,
};
use vibevalley_protocol::{ApiError, EntityLinkListRequest, EntityLinkListResult, MediaJob, SuggestionStatus};

use super::media::Media;
use crate::context::{ApiResultExt, Context};
use crate::storage::Storage;

pub(super) struct ServerNoteHost {
    pub(super) ctx: Arc<Context>,
    pub(super) storage: Arc<Storage>,
    pub(super) media: Arc<Media>,
}

impl NoteHost for ServerNoteHost {
    fn now(&self) -> i64 {
        self.ctx.now()
    }

    fn clock(&self) -> SharedClock {
        self.ctx.clock.clone()
    }

    fn task(&self) -> &TaskGroup {
        &self.ctx.task
    }

    fn download(&self) -> Arc<dyn Fetch> {
        self.ctx.download.clone()
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn get_note_async(&self, id: &str) -> NoteBoxFuture<'_, Result<Option<NoteRow>, ApiError>> {
        let id = id.to_owned();
        Box::pin(async move { self.ctx.service.note.get(&id).await.internal_ctx("note") })
    }

    fn list_notes_async(&self, filter: NoteListFilter) -> NoteBoxFuture<'_, Result<Vec<NoteRow>, ApiError>> {
        Box::pin(async move {
            match filter {
                NoteListFilter::All { note_type, limit } => self.ctx.service.note.list(note_type, limit).await.internal_ctx("note"),
                NoteListFilter::InChannel { channel, note_type } => self.ctx.service.note.list_in_channel(&channel, note_type).await.internal_ctx("note"),
                NoteListFilter::ForIssue { issue_id, note_type } => self.ctx.service.note.list_for_issue(&issue_id, note_type).await.internal_ctx("note"),
                NoteListFilter::Children { parent_id, note_type } => {
                    self.ctx.service.note.list_children(parent_id.as_deref(), note_type).await.internal_ctx("note")
                }
            }
        })
    }

    fn list_versions_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<Vec<VersionRow>, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move { self.ctx.service.note.versions(&note_id).await.internal_ctx("note") })
    }

    fn versions_by_note_ids_async(&self, note_ids: &[String]) -> NoteBoxFuture<'_, Result<HashMap<String, Vec<VersionRow>>, ApiError>> {
        let note_ids = note_ids.to_vec();
        Box::pin(async move { self.ctx.service.note.versions_by_note_ids(&note_ids).await.internal_ctx("note") })
    }

    fn get_version_async(&self, note_id: &str, version: i64) -> NoteBoxFuture<'_, Result<Option<VersionRow>, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move { self.ctx.service.note.version(&note_id, version).await.internal_ctx("note") })
    }

    fn delete_note_async(&self, id: &str) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        let id = id.to_owned();
        Box::pin(async move { self.ctx.service.note.delete(&id).await.internal_ctx("note") })
    }

    fn collab_snapshot_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<Option<Vec<u8>>, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move { self.ctx.service.note.collab_snapshot(&note_id).await.internal_ctx("note") })
    }

    fn upsert_collab_snapshot_async(&self, note_id: &str, snapshot: &[u8], at: i64) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        let note_id = note_id.to_owned();
        let snapshot = snapshot.to_vec();
        Box::pin(async move { self.ctx.service.note.upsert_collab_snapshot(&note_id, &snapshot, at).await.internal_ctx("note") })
    }

    fn file_changes_after_async(&self, note_id: &str, after_seq: i64, limit: i64) -> NoteBoxFuture<'_, Result<Vec<FileChangeRow>, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move { self.ctx.service.note.file_changes_after(&note_id, after_seq, limit).await.internal_ctx("note") })
    }

    fn stored_suggestions_async(&self, note_id: &str, limit: i64) -> NoteBoxFuture<'_, Result<Vec<StoredSuggestion>, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move { self.ctx.service.note.stored_suggestions(&note_id, limit).await.internal_ctx("note") })
    }

    fn stored_suggestion_async(&self, suggestion_id: &str) -> NoteBoxFuture<'_, Result<Option<StoredSuggestion>, ApiError>> {
        let suggestion_id = suggestion_id.to_owned();
        Box::pin(async move { self.ctx.service.note.stored_suggestion(&suggestion_id).await.internal_ctx("note") })
    }

    fn add_suggestion_async(&self, sug: &StoredSuggestion) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        let sug = sug.clone();
        Box::pin(async move { self.ctx.service.note.add_suggestion(&sug).await.internal_ctx("note") })
    }

    fn resolve_suggestion_async(&self, id: &str, status: SuggestionStatus, at: i64, resolved_by: &str) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        let id = id.to_owned();
        let resolved_by = resolved_by.to_owned();
        Box::pin(async move {
            self.ctx
                .service
                .note
                .resolve_suggestion(&id, status, at, &resolved_by)
                .await
                .internal_ctx("note")
        })
    }

    fn list_entity_links_async(&self, req: &EntityLinkListRequest) -> NoteBoxFuture<'_, Result<EntityLinkListResult, ApiError>> {
        let req = req.clone();
        Box::pin(async move { self.ctx.service.link.list_for_entity(&req).await.internal_ctx("note") })
    }

    fn create_note_async(&self, commit: NoteCreateCommit) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.create_note_commit(commit).await.internal_ctx("note") })
    }

    fn commit_note_edit_async(&self, commit: NoteCommitInput) -> NoteBoxFuture<'_, Result<bool, ApiError>> {
        Box::pin(async move { self.ctx.service.commit_note_edit(commit).await.internal_ctx("note") })
    }

    fn add_note_version_async(&self, ver: NewVersion) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.add_note_version(ver).await.internal_ctx("note") })
    }

    fn update_note_meta_async(&self, update: NoteMetaUpdate) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.update_note_meta(update).await })
    }

    fn resolve_issue_ref_async(&self, issue_ref: &str) -> NoteBoxFuture<'_, Result<Option<String>, ApiError>> {
        let issue_ref = issue_ref.to_owned();
        Box::pin(async move { self.ctx.service.issue.resolve_id_or_number(&issue_ref).await.internal_ctx("note") })
    }

    fn issue_acceptance_note_async(&self, issue_ref: &str) -> NoteBoxFuture<'_, Result<Option<IssueAcceptanceNote>, ApiError>> {
        let issue_ref = issue_ref.to_owned();
        Box::pin(async move {
            Ok(self
                .ctx
                .service
                .issue
                .get_by_ref(&issue_ref)
                .await
                .internal_ctx("note")?
                .map(|iss| (iss.number, iss.acceptance_note_id)))
        })
    }

    fn is_acceptance_note_dispatched_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<bool, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move {
            Ok(self
                .ctx
                .service
                .issue
                .find_by_acceptance_note_id(&note_id)
                .await
                .internal_ctx("note")?
                .is_some_and(|issue| issue.executions().next().is_some()))
        })
    }

    fn issue_repo_async(&self, issue_id: &str) -> NoteBoxFuture<'_, Result<Option<Option<String>>, ApiError>> {
        let issue_id = issue_id.to_owned();
        Box::pin(async move { Ok(self.ctx.service.issue.get(&issue_id).await.internal_ctx("note")?.map(|iss| iss.repo)) })
    }

    fn read_attachment_for_import_async(&self, attachment_id: &str) -> NoteBoxFuture<'_, Result<Option<ImportedAttachment>, ApiError>> {
        let attachment_id = attachment_id.to_owned();
        Box::pin(async move {
            let Some(att) = self.storage.by_id_async(&attachment_id).await? else {
                return Ok(None);
            };
            let (_mime, bytes) = self.storage.read_attachment_bytes(&attachment_id).await?;
            Ok(Some((att.name, bytes)))
        })
    }

    fn media_job_async(&self, job_id: &str) -> NoteBoxFuture<'_, Result<MediaJob, ApiError>> {
        let job_id = job_id.to_owned();
        Box::pin(async move { self.media.get_async(&job_id).await })
    }
}
