//! Caller-attributed [`Manager`] forwarding helpers mapping [`CallerContext`]
//! onto [`Maker`], actor identity, [`CommitMeta`], and [`AddedBy`].

use std::path::PathBuf;

use vibevalley_note::collab::CommitMeta;
use vibevalley_note::service::{Maker, NOTE_USER_ORIGIN, commit_meta_for_maker};
use vibevalley_protocol::{
    ApiError, BaseColumnMutateRequest, BaseCreateRequest, BaseCreateResult, BaseRowMutateRequest, BaseUpsertRowRequest, BaseViewMutateRequest,
    BaseViewSnapshot, Caller, ComparePair, DocView, IssueEvidenceInput, Note as Wire, NoteAnnotationDeleteRequest, NoteAnnotationMutationResult,
    NoteAnnotationUpsertRequest, NoteCanvasAddStickyRequest, NoteCanvasAllocateFrameRequest, NoteCanvasApplyTemplateRequest, NoteCanvasApplyTemplateResult,
    NoteCanvasDrawFlowchartRequest, NoteCanvasFrameResult, NoteCanvasMutationResult, NoteCanvasPatchRequest, NoteCanvasPinImageRequest,
    NoteCollabImportRequest, NoteCollabImportResult, NoteDocAppendBlockRequest, NoteDocApplyOpsRequest, NoteFileDeleteRequest, NoteFileDeleteResult,
    NoteFileWriteRequest, NoteFileWriteResult, NoteHistoryForkRequest, NoteHistoryRestoreRequest, NoteHistoryUndoOriginRequest, NoteRequest,
    NoteReviewSyncRequest, NoteReviewSyncResult, NoteSuggestionAcceptInput, NoteSuggestionCreateInput, NoteVersionRequest, Suggestion,
};

use super::{AddedBy, Manager};
use crate::context::api::CallerContext;

macro_rules! caller_forward {
    (maker: $($name:ident => $inner:ident ($req:ty) -> $res:ty),* $(,)?) => {
        $(
            pub(crate) async fn $name(&self, ctx: &CallerContext, req: &$req) -> Result<$res, ApiError> {
                self.$inner(&self.caller_meta(ctx).0, req).await
            }
        )*
    };
    (meta: $($name:ident => $inner:ident ($req:ty) -> $res:ty),* $(,)?) => {
        $(
            pub(crate) async fn $name(&self, ctx: &CallerContext, req: &$req) -> Result<$res, ApiError> {
                let (m, _, t) = self.caller_meta(ctx);
                self.$inner(&m, req, &t).await
            }
        )*
    };
    (actor: $($name:ident => $inner:ident ($req:ty) -> $res:ty),* $(,)?) => {
        $(
            pub(crate) async fn $name(&self, ctx: &CallerContext, req: &$req) -> Result<$res, ApiError> {
                self.$inner(&self.caller_meta(ctx).1, req).await
            }
        )*
    };
}

impl Manager {
    caller_forward!(maker:
        create_for_caller => create(NoteRequest) -> Wire,
        history_restore_for_caller => history_restore(NoteHistoryRestoreRequest) -> Wire,
        history_fork_for_caller => history_fork(NoteHistoryForkRequest) -> Wire,
        history_undo_origin_for_caller => history_undo_origin(NoteHistoryUndoOriginRequest) -> Wire,
        collab_import_for_caller => collab_import(NoteCollabImportRequest) -> NoteCollabImportResult,
        doc_append_block_for_caller => doc_append_block(NoteDocAppendBlockRequest) -> DocView,
        doc_apply_ops_for_caller => doc_apply_ops(NoteDocApplyOpsRequest) -> DocView,
        canvas_allocate_frame_for_caller => canvas_allocate_frame(NoteCanvasAllocateFrameRequest) -> NoteCanvasFrameResult,
        canvas_draw_flowchart_for_caller => canvas_draw_flowchart(NoteCanvasDrawFlowchartRequest) -> NoteCanvasMutationResult,
        canvas_add_sticky_for_caller => canvas_add_sticky(NoteCanvasAddStickyRequest) -> NoteCanvasMutationResult,
        canvas_pin_image_for_caller => canvas_pin_image(NoteCanvasPinImageRequest) -> NoteCanvasMutationResult,
        canvas_apply_template_for_caller => canvas_apply_template(NoteCanvasApplyTemplateRequest) -> NoteCanvasApplyTemplateResult,
        canvas_patch_for_caller => canvas_patch(NoteCanvasPatchRequest) -> NoteCanvasMutationResult,
        base_create_for_caller => base_create(BaseCreateRequest) -> BaseCreateResult,
        base_column_mutate_for_caller => base_column_mutate(BaseColumnMutateRequest) -> BaseViewSnapshot,
        base_view_mutate_for_caller => base_view_mutate(BaseViewMutateRequest) -> BaseViewSnapshot,
        base_row_mutate_for_caller => base_row_mutate(BaseRowMutateRequest) -> BaseViewSnapshot,
        base_upsert_row_for_caller => base_upsert_row(BaseUpsertRowRequest) -> BaseViewSnapshot,
        annotation_upsert_for_caller => annotation_upsert(NoteAnnotationUpsertRequest) -> NoteAnnotationMutationResult,
        annotation_delete_for_caller => annotation_delete(NoteAnnotationDeleteRequest) -> NoteAnnotationMutationResult,
        base_sync_review_for_caller => base_sync_review(NoteReviewSyncRequest) -> NoteReviewSyncResult,
        issue_evidence_attach_for_caller => issue_evidence_attach(IssueEvidenceInput) -> Vec<ComparePair>,
    );

    caller_forward!(meta:
        version_for_caller => version_with_meta(NoteVersionRequest) -> Wire,
        write_for_caller => write_files_with_meta(NoteFileWriteRequest) -> NoteFileWriteResult,
        delete_file_for_caller => delete_file_with_meta(NoteFileDeleteRequest) -> NoteFileDeleteResult,
    );

    caller_forward!(actor:
        create_suggestion_for_caller => create_suggestion(NoteSuggestionCreateInput) -> Suggestion,
        accept_suggestion_for_caller => accept_suggestion(NoteSuggestionAcceptInput) -> Suggestion,
    );

    pub(crate) async fn reject_suggestion_for_caller(&self, ctx: &CallerContext, req: &NoteSuggestionAcceptInput) -> Result<Suggestion, ApiError> {
        self.reject_suggestion(&self.caller_meta(ctx).1, &req.id, &req.suggestion).await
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
