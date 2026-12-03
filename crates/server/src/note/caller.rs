//! Caller-attributed [`Manager`] forwarding helpers mapping [`CallerContext`]
//! onto [`Maker`], actor identity, [`CommitMeta`], and [`AddedBy`].

use std::path::PathBuf;

use vibevalley_note::collab::CommitMeta;
use vibevalley_note::service::{Maker, NOTE_USER_ORIGIN, commit_meta_for_maker};
use vibevalley_protocol::{
    ApiError, BaseColumnMutateRequest, BaseCreateRequest, BaseCreateResult, BaseRowMutateRequest, BaseUpsertRowRequest, BaseViewMutateRequest,
    BaseViewSnapshot, Caller, ComparePair, DocView, IssueEvidenceInput, Note as Wire, NoteAnnotationDeleteRequest, NoteAnnotationMutationResult,
    NoteAnnotationUpsertRequest, NoteCanvasAddStickyRequest, NoteCanvasAllocateFrameRequest, NoteCanvasApplyTemplateRequest, NoteCanvasApplyTemplateResult,
    NoteCanvasDrawFlowchartRequest, NoteCanvasFrameResult,
    NoteCanvasMutationResult, NoteCanvasPinImageRequest, NoteCollabImportRequest, NoteCollabImportResult, NoteDocAppendBlockRequest,
    NoteDocApplyOpsRequest, NoteFileDeleteRequest,
    NoteFileDeleteResult, NoteFileWriteRequest, NoteFileWriteResult, NoteHistoryForkRequest, NoteHistoryRestoreRequest, NoteHistoryUndoOriginRequest,
    NoteRequest, NoteReviewSyncRequest, NoteReviewSyncResult, NoteSuggestionAcceptInput, NoteSuggestionCreateInput, NoteVersionRequest, Suggestion,
};

use super::{AddedBy, Manager};
use crate::context::api::CallerContext;

impl Manager {
    pub(crate) async fn create_for_caller(&self, ctx: &CallerContext, req: &NoteRequest) -> Result<Wire, ApiError> {
        self.create(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn version_for_caller(&self, ctx: &CallerContext, req: &NoteVersionRequest) -> Result<Wire, ApiError> {
        let (m, _, t) = self.caller_meta(ctx);
        self.version_with_meta(&m, req, &t).await
    }

    pub(crate) async fn write_for_caller(&self, ctx: &CallerContext, req: &NoteFileWriteRequest) -> Result<NoteFileWriteResult, ApiError> {
        let (m, _, t) = self.caller_meta(ctx);
        self.write_files_with_meta(&m, req, &t).await
    }

    pub(crate) async fn delete_file_for_caller(&self, ctx: &CallerContext, req: &NoteFileDeleteRequest) -> Result<NoteFileDeleteResult, ApiError> {
        let (m, _, t) = self.caller_meta(ctx);
        self.delete_file_with_meta(&m, req, &t).await
    }

    pub(crate) async fn create_suggestion_for_caller(&self, ctx: &CallerContext, req: &NoteSuggestionCreateInput) -> Result<Suggestion, ApiError> {
        self.create_suggestion(&self.caller_meta(ctx).1, req).await
    }

    pub(crate) async fn accept_suggestion_for_caller(&self, ctx: &CallerContext, req: &NoteSuggestionAcceptInput) -> Result<Suggestion, ApiError> {
        self.accept_suggestion(&self.caller_meta(ctx).1, req).await
    }

    pub(crate) async fn reject_suggestion_for_caller(&self, ctx: &CallerContext, req: &NoteSuggestionAcceptInput) -> Result<Suggestion, ApiError> {
        self.reject_suggestion(&self.caller_meta(ctx).1, &req.id, &req.suggestion).await
    }

    pub(crate) async fn history_restore_for_caller(&self, ctx: &CallerContext, req: &NoteHistoryRestoreRequest) -> Result<Wire, ApiError> {
        self.history_restore(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn history_fork_for_caller(&self, ctx: &CallerContext, req: &NoteHistoryForkRequest) -> Result<Wire, ApiError> {
        self.history_fork(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn history_undo_origin_for_caller(&self, ctx: &CallerContext, req: &NoteHistoryUndoOriginRequest) -> Result<Wire, ApiError> {
        self.history_undo_origin(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn collab_import_for_caller(&self, ctx: &CallerContext, req: &NoteCollabImportRequest) -> Result<NoteCollabImportResult, ApiError> {
        self.collab_import(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn doc_append_block_for_caller(&self, ctx: &CallerContext, req: &NoteDocAppendBlockRequest) -> Result<DocView, ApiError> {
        self.doc_append_block(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn doc_apply_ops_for_caller(&self, ctx: &CallerContext, req: &NoteDocApplyOpsRequest) -> Result<DocView, ApiError> {
        self.doc_apply_ops(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn canvas_allocate_frame_for_caller(
        &self,
        ctx: &CallerContext,
        req: &NoteCanvasAllocateFrameRequest,
    ) -> Result<NoteCanvasFrameResult, ApiError> {
        self.canvas_allocate_frame(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn canvas_draw_flowchart_for_caller(
        &self,
        ctx: &CallerContext,
        req: &NoteCanvasDrawFlowchartRequest,
    ) -> Result<NoteCanvasMutationResult, ApiError> {
        self.canvas_draw_flowchart(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn canvas_add_sticky_for_caller(
        &self,
        ctx: &CallerContext,
        req: &NoteCanvasAddStickyRequest,
    ) -> Result<NoteCanvasMutationResult, ApiError> {
        self.canvas_add_sticky(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn canvas_pin_image_for_caller(
        &self,
        ctx: &CallerContext,
        req: &NoteCanvasPinImageRequest,
    ) -> Result<NoteCanvasMutationResult, ApiError> {
        self.canvas_pin_image(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn canvas_apply_template_for_caller(
        &self,
        ctx: &CallerContext,
        req: &NoteCanvasApplyTemplateRequest,
    ) -> Result<NoteCanvasApplyTemplateResult, ApiError> {
        self.canvas_apply_template(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_create_for_caller(&self, ctx: &CallerContext, req: &BaseCreateRequest) -> Result<BaseCreateResult, ApiError> {
        self.base_create(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_column_mutate_for_caller(&self, ctx: &CallerContext, req: &BaseColumnMutateRequest) -> Result<BaseViewSnapshot, ApiError> {
        self.base_column_mutate(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_view_mutate_for_caller(&self, ctx: &CallerContext, req: &BaseViewMutateRequest) -> Result<BaseViewSnapshot, ApiError> {
        self.base_view_mutate(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_row_mutate_for_caller(&self, ctx: &CallerContext, req: &BaseRowMutateRequest) -> Result<BaseViewSnapshot, ApiError> {
        self.base_row_mutate(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_upsert_row_for_caller(&self, ctx: &CallerContext, req: &BaseUpsertRowRequest) -> Result<BaseViewSnapshot, ApiError> {
        self.base_upsert_row(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn annotation_upsert_for_caller(
        &self,
        ctx: &CallerContext,
        req: &NoteAnnotationUpsertRequest,
    ) -> Result<NoteAnnotationMutationResult, ApiError> {
        self.annotation_upsert(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn annotation_delete_for_caller(
        &self,
        ctx: &CallerContext,
        req: &NoteAnnotationDeleteRequest,
    ) -> Result<NoteAnnotationMutationResult, ApiError> {
        self.annotation_delete(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn base_sync_review_for_caller(&self, ctx: &CallerContext, req: &NoteReviewSyncRequest) -> Result<NoteReviewSyncResult, ApiError> {
        self.base_sync_review(&self.caller_meta(ctx).0, req).await
    }

    pub(crate) async fn issue_evidence_attach_for_caller(&self, ctx: &CallerContext, input: &IssueEvidenceInput) -> Result<Vec<ComparePair>, ApiError> {
        self.issue_evidence_attach(&self.caller_meta(ctx).0, input).await
    }

    pub(crate) async fn added_by_for_caller(&self, caller: &CallerContext) -> AddedBy {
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
