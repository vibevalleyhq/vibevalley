//! Thin L3 server adapter wiring [`vibevalley_note::service::NoteManager`],
//! [`vibevalley_media`], HTML export (`vibevalley_export`), and progressive-disclosure
//! note skill guides (`assets/note/types/`).

pub mod export;
pub mod media;
pub mod types;

use std::collections::HashMap;
use std::ops::Deref;
use std::path::PathBuf;
use std::sync::Arc;

use tokio::sync::broadcast;
use vibevalley_core::SliceMask;
use vibevalley_kit::core::time::SharedClock;
use vibevalley_kit::net::outbound::Fetch;
use vibevalley_kit::task::TaskGroup;
use vibevalley_note::collab::CommitMeta;
use vibevalley_note::host::{ImportedAttachment, IssueAcceptanceNote, NoteBoxFuture, NoteHost};
pub use vibevalley_note::service::{
    EvidenceSource, ExecutedAgentCellOutcome, Maker, NOTE_USER_ORIGIN, NoteManager, PreparedAgentCellTask, PreparedAgentColumnRun, commit_meta_for_maker,
    is_user_actor,
};
use vibevalley_note::store_types::{
    FileChangeRow, NewVersion, NoteCommitInput, NoteCreateCommit, NoteListFilter, NoteMetaUpdate, NoteRow, StoredSuggestion, VersionRow,
};
use vibevalley_protocol::{
    ApiError, BaseColumnMutateRequest, BaseCreateRequest, BaseCreateResult, BaseRowMutateRequest, BaseUpsertRowRequest, BaseViewMutateRequest,
    BaseViewSnapshot, BizCode, Caller, ComparePair, DocView, EntityLinkListRequest, EntityLinkListResult, IssueEvidenceInput, MediaJob, Note as Wire,
    NoteAnnotationDeleteRequest, NoteAnnotationMutationResult, NoteAnnotationUpsertRequest, NoteCollabImportRequest, NoteCollabImportResult,
    NoteDocAppendBlockRequest, NoteDocApplyOpsRequest, NoteExportHtmlRequest, NoteExportHtmlResult, NoteFileDeleteRequest, NoteFileDeleteResult,
    NoteFileWriteRequest, NoteFileWriteResult, NoteHistoryForkRequest, NoteHistoryRestoreRequest, NoteHistoryUndoOriginRequest, NoteRequest,
    NoteReviewSyncRequest, NoteReviewSyncResult, NoteSuggestionAcceptInput, NoteSuggestionCreateInput, NoteVersionRequest, Suggestion, SuggestionStatus,
};

pub use media::{AddedBy, Library, Media, MediaAnnouncement};

use crate::context::api::{CallerContext, media::SharedSpeechStreams};
use crate::context::{ApiResultExt, Context, internal_ctx};
use crate::setting::Setting;
use crate::storage::Storage;

pub(in crate::note) fn refused(text: impl Into<String>) -> ApiError {
    crate::context::refused(BizCode::NoteRefused, text)
}

pub(in crate::note) fn q(e: impl std::fmt::Display) -> ApiError {
    internal_ctx("note", e)
}

struct ServerNoteHost {
    ctx: Arc<Context>,
    storage: Arc<Storage>,
    media: Arc<Media>,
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

/// Server-side note facade composing [`NoteManager`], [`Library`], [`Media`], and caller context helpers.
pub struct Manager {
    inner: Arc<NoteManager>,
    ctx: Arc<Context>,
    pub library: Arc<Library>,
    pub media: Arc<Media>,
}

impl Deref for Manager {
    type Target = NoteManager;

    fn deref(&self) -> &Self::Target {
        &self.inner
    }
}

impl Manager {
    pub async fn open_async(ctx: Arc<Context>, setting: Arc<Setting>, storage: Arc<Storage>) -> Result<Arc<Self>, ApiError> {
        let (media, library) = media::open_media_and_library_async(ctx.clone(), setting, storage.clone()).await?;
        let host: Arc<dyn NoteHost> = Arc::new(ServerNoteHost {
            ctx: ctx.clone(),
            storage: storage.clone(),
            media: media.clone(),
        });
        let inner = NoteManager::open(host, storage.note.clone());
        Ok(Arc::new(Self { inner, ctx, library, media }))
    }

    pub fn say_for_note_event(key: &str, title: &str, note: &str) -> String {
        NoteManager::say_for_note_event(key, title, note)
    }

    pub fn close(&self) {
        self.library.close();
        self.media.close();
    }

    pub fn speech_streams(&self) -> SharedSpeechStreams {
        self.media.clone()
    }

    pub fn subscribe_media_announcements(&self) -> broadcast::Receiver<MediaAnnouncement> {
        self.media.subscribe_announcements()
    }

    pub async fn export_html_async(&self, req: &NoteExportHtmlRequest) -> Result<NoteExportHtmlResult, ApiError> {
        export::export_html_async(self, req).await
    }

    pub(crate) async fn create_for_caller_async(&self, ctx: &CallerContext, req: &NoteRequest) -> Result<Wire, ApiError> {
        self.create_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn version_for_caller_async(&self, ctx: &CallerContext, req: &NoteVersionRequest) -> Result<Wire, ApiError> {
        let (m, _, t) = self.caller_meta(ctx);
        self.version_with_meta_async(&m, req, &t).await
    }

    pub(crate) async fn write_for_caller_async(&self, ctx: &CallerContext, req: &NoteFileWriteRequest) -> Result<NoteFileWriteResult, ApiError> {
        let (m, _, t) = self.caller_meta(ctx);
        self.write_files_with_meta_async(&m, req, &t).await
    }

    pub(crate) async fn delete_file_for_caller_async(&self, ctx: &CallerContext, req: &NoteFileDeleteRequest) -> Result<NoteFileDeleteResult, ApiError> {
        let (m, _, t) = self.caller_meta(ctx);
        self.delete_file_with_meta_async(&m, req, &t).await
    }

    pub(crate) async fn create_suggestion_for_caller_async(&self, ctx: &CallerContext, req: &NoteSuggestionCreateInput) -> Result<Suggestion, ApiError> {
        self.create_suggestion_async(&self.caller_meta(ctx).1, req).await
    }

    pub(crate) async fn accept_suggestion_for_caller_async(&self, ctx: &CallerContext, req: &NoteSuggestionAcceptInput) -> Result<Suggestion, ApiError> {
        self.accept_suggestion_async(&self.caller_meta(ctx).1, req).await
    }

    pub(crate) async fn reject_suggestion_for_caller_async(&self, ctx: &CallerContext, req: &NoteSuggestionAcceptInput) -> Result<Suggestion, ApiError> {
        self.reject_suggestion_async(&self.caller_meta(ctx).1, &req.id, &req.suggestion).await
    }

    pub(crate) async fn history_restore_for_caller_async(&self, ctx: &CallerContext, req: &NoteHistoryRestoreRequest) -> Result<Wire, ApiError> {
        self.history_restore_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn history_fork_for_caller_async(&self, ctx: &CallerContext, req: &NoteHistoryForkRequest) -> Result<Wire, ApiError> {
        self.history_fork_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn history_undo_origin_for_caller_async(&self, ctx: &CallerContext, req: &NoteHistoryUndoOriginRequest) -> Result<Wire, ApiError> {
        self.history_undo_origin_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn collab_import_for_caller_async(&self, ctx: &CallerContext, req: &NoteCollabImportRequest) -> Result<NoteCollabImportResult, ApiError> {
        self.collab_import_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn doc_append_block_for_caller_async(&self, ctx: &CallerContext, req: &NoteDocAppendBlockRequest) -> Result<DocView, ApiError> {
        self.doc_append_block_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn doc_apply_ops_for_caller_async(&self, ctx: &CallerContext, req: &NoteDocApplyOpsRequest) -> Result<DocView, ApiError> {
        self.doc_apply_ops_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_create_for_caller_async(&self, ctx: &CallerContext, req: &BaseCreateRequest) -> Result<BaseCreateResult, ApiError> {
        self.base_create_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_column_mutate_for_caller_async(&self, ctx: &CallerContext, req: &BaseColumnMutateRequest) -> Result<BaseViewSnapshot, ApiError> {
        self.base_column_mutate_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_view_mutate_for_caller_async(&self, ctx: &CallerContext, req: &BaseViewMutateRequest) -> Result<BaseViewSnapshot, ApiError> {
        self.base_view_mutate_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_row_mutate_for_caller_async(&self, ctx: &CallerContext, req: &BaseRowMutateRequest) -> Result<BaseViewSnapshot, ApiError> {
        self.base_row_mutate_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_upsert_row_for_caller_async(&self, ctx: &CallerContext, req: &BaseUpsertRowRequest) -> Result<BaseViewSnapshot, ApiError> {
        self.base_upsert_row_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn annotation_upsert_for_caller_async(
        &self,
        ctx: &CallerContext,
        req: &NoteAnnotationUpsertRequest,
    ) -> Result<NoteAnnotationMutationResult, ApiError> {
        self.annotation_upsert_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn annotation_delete_for_caller_async(
        &self,
        ctx: &CallerContext,
        req: &NoteAnnotationDeleteRequest,
    ) -> Result<NoteAnnotationMutationResult, ApiError> {
        self.annotation_delete_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_sync_review_for_caller_async(&self, ctx: &CallerContext, req: &NoteReviewSyncRequest) -> Result<NoteReviewSyncResult, ApiError> {
        self.base_sync_review_async(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn issue_evidence_attach_for_caller_async(&self, ctx: &CallerContext, input: &IssueEvidenceInput) -> Result<Vec<ComparePair>, ApiError> {
        self.issue_evidence_attach_async(&self.caller_meta(ctx).0, input).await
    }

    pub(crate) async fn added_by_for_caller_async(&self, caller: &CallerContext) -> AddedBy {
        match caller.caller {
            Caller::User | Caller::Remote => AddedBy::User,
            Caller::Orchestrator => AddedBy::Agent {
                agent: caller.client.as_ref().map(|c| c.id.clone()).unwrap_or_default(),
                session: None,
                dir: None,
            },
            Caller::Session => {
                let sid = caller.client.as_ref().map(|c| c.id.clone()).unwrap_or_default();
                let (agent, dir) = self
                    .ctx
                    .service
                    .session
                    .get(&sid)
                    .await
                    .ok()
                    .flatten()
                    .map(|h| (h.profile.unwrap_or_default(), h.cwd.map(PathBuf::from)))
                    .unwrap_or_default();
                AddedBy::Agent {
                    agent,
                    session: (!sid.is_empty()).then_some(sid),
                    dir,
                }
            }
        }
    }

    pub(crate) fn caller_meta(&self, caller: &CallerContext) -> (Maker, String, CommitMeta) {
        let (maker, actor, meta_summary) = caller_identity(caller);
        let at = self.ctx.now();
        let mut commit_meta = commit_meta_for_maker(&maker, meta_summary, at);
        if matches!(caller.caller, Caller::Session)
            && let Some(client) = caller.client.as_ref()
        {
            commit_meta = CommitMeta::session(&actor, &actor, &client.id, 1, None, at);
        }
        (maker, actor, commit_meta)
    }
}

fn caller_identity(caller: &CallerContext) -> (Maker, String, Option<String>) {
    match caller.caller {
        Caller::Session => {
            let sid = caller
                .client
                .as_ref()
                .map(|c| c.id.clone())
                .filter(|s| !s.is_empty())
                .unwrap_or_else(|| "session".to_string());
            (
                Maker {
                    from: sid.clone(),
                    by: sid.clone(),
                    run: None,
                },
                sid,
                None,
            )
        }
        Caller::Orchestrator => {
            let aid = caller
                .client
                .as_ref()
                .map(|c| c.id.clone())
                .filter(|s| !s.is_empty())
                .unwrap_or_else(|| "orchestrator".to_string());
            (
                Maker {
                    from: aid.clone(),
                    by: aid.clone(),
                    run: None,
                },
                aid,
                None,
            )
        }
        Caller::User | Caller::Remote => (
            Maker {
                from: NOTE_USER_ORIGIN.into(),
                by: NOTE_USER_ORIGIN.into(),
                run: None,
            },
            NOTE_USER_ORIGIN.into(),
            None,
        ),
    }
}
