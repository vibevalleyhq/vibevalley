//! Resources, notes, the library and media: direct typed calls into domain
//! services and [`super::resource::Resource`] (`vv://`), keeping actor-scoped
//! note/media/library writes strongly typed with zero `block_on`.

use std::path::{Path, PathBuf};

use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::json;
use vibevalley_protocol::{
    BaseColumnMutateRequest, BaseCreateRequest, BaseRowMutateRequest, BaseRunAgentColumnRequest, BaseUpsertRowRequest, BaseViewMutateRequest, BaseViewRequest,
    Caller, EntityLinkDeleteRequest, EntityLinkListRequest, LibraryAddRequest, LibraryListRequest, MediaImageRequest, MediaSource, MediaSpeakersRequest,
    MediaSpeechRequest, MediaVoiceDesignRequest, NoteAssetImportRequest, NoteCanvasAddStickyRequest, NoteCanvasAllocateFrameRequest,
    NoteCanvasApplyTemplateRequest, NoteCanvasDrawFlowchartRequest, NoteCanvasMeetingWrapUpRequest, NoteCanvasPinImageRequest, NoteCoverSetRequest,
    NoteDocAppendBlockRequest, NoteFileDeleteRequest, NoteFileGetRequest, NoteFileListRequest, NoteFileWriteRequest, NoteRequest, NoteSuggestionCreateInput,
    NoteTreeMoveRequest, NoteTypeReadRequest, NoteVersionRequest, Session,
};

use super::registry::{ToolRegistry, Who};
use super::replies::{render, replies};
use super::resource::ResourceReadArgs as McpResourceReadArgs;
use super::shared::{
    EmptyArgs, EntityLinkCreateArgs, LooseIdArgs, NoteListArgs, ToolApiExt, ToolCallError, ToolCaller, ToolDisplayExt, ToolOutcome, ToolTextResult,
    WorkspaceFetchArgs, WorkspaceSearchArgs, base_column_mutate, base_row_mutate, base_run_agent_column, base_upsert_row, base_view, base_view_mutate,
    canvas_add_sticky, canvas_allocate_frame, canvas_apply_template, canvas_draw_flowchart, canvas_meeting_wrap_up, canvas_pin_image, create_base_with_links,
    create_note_with_card, delete_entity_link, doc_append_block, doc_view, given, import_note_asset, json_string, lenient_id, list_entity_links, list_notes,
    set_note_cover, upsert_entity_link, workspace_fetch as shared_workspace_fetch, workspace_search as shared_workspace_search, write_note_files,
};
use crate::note::AddedBy;

macro_rules! json_op {
    ($name:ident($f:ident, $who:pat, $arg:ident : $ty:ty) => $expr:expr) => {
        pub(super) async fn $name($f: &ToolRegistry, $who: &Who, $arg: $ty) -> ToolTextResult {
            json_string(&$expr.await.tool_msg()?)
        }
    };
}

macro_rules! caller_json_op {
    ($name:ident($f:ident, $caller:ident, $arg:ident : $ty:ty) => $expr:expr) => {
        pub(super) async fn $name($f: &ToolRegistry, who: &Who, $arg: $ty) -> ToolTextResult {
            let $caller = ToolCaller::from_who(who);
            json_string(&$expr.await?)
        }
    };
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct ResourceReadArgs {
    pub uri: String,
    pub offset: Option<i64>,
    pub limit: Option<i64>,
}

pub(super) async fn resource_read(f: &ToolRegistry, who: &Who, a: ResourceReadArgs) -> ToolTextResult {
    let reader = match who {
        Who::Helper { session: me, .. } => Some((**me).clone()),
        Who::Orchestrator(_) | Who::LocalReadOnly => None,
    };
    f.resource
        .read(
            reader.as_ref(),
            &McpResourceReadArgs {
                uri: a.uri,
                offset: a.offset,
                limit: a.limit,
            },
        )
        .await
}

fn mandate(who: &Who) -> ToolOutcome<MediaSource> {
    match who {
        Who::Orchestrator(here) if here.user => Ok(MediaSource::Orchestrator {
            agent: here.agent.clone(),
            channel: here.channel.clone(),
        }),
        _ => Err(ToolCallError::denied(vibevalley_core::i18n::t("server.media.userRequired", &[]))),
    }
}

pub(super) async fn image_for_who(f: &ToolRegistry, who: &Who, req: MediaImageRequest) -> ToolTextResult {
    match who {
        Who::Orchestrator(here) => {
            if !here.user {
                return Err(ToolCallError::denied(vibevalley_core::i18n::t("server.media.userRequired", &[])));
            }
            let source = MediaSource::Orchestrator {
                agent: here.agent.clone(),
                channel: here.channel.clone(),
            };
            json_string(&f.note.media.image(req, source).await.tool_msg()?)
        }
        Who::Helper { .. } => json_string(&f.note.media.create_image_for_caller(Caller::Session, req).await.tool_msg()?),
        Who::LocalReadOnly => Err(ToolCallError::denied(replies().dispatch.unknown_caller.clone())),
    }
}

pub(super) async fn understand(f: &ToolRegistry, who: &Who, a: LooseIdArgs) -> ToolTextResult {
    let MediaSource::Orchestrator { agent, channel } = mandate(who)? else {
        return Err(ToolCallError::denied(vibevalley_core::i18n::t("server.media.userRequired", &[])));
    };
    json_string(&f.note.media.start_understanding(&a.id, &agent, &channel).await.tool_msg()?)
}

json_op!(speech(f, who, req: MediaSpeechRequest) => f.note.media.speech(req, mandate(who)?));
json_op!(dialogue(f, who, req: MediaSpeakersRequest) => f.note.media.speakers(req, mandate(who)?));
json_op!(voice_design(f, who, req: MediaVoiceDesignRequest) => f.note.media.voice_design(req, mandate(who)?));
json_op!(job_get(f, _who, a: LooseIdArgs) => f.note.media.get(&a.id));
json_op!(job_list(f, _who, _a: EmptyArgs) => f.note.media.list());
json_op!(job_cancel(f, _who, a: LooseIdArgs) => f.note.media.cancel(&a.id));
json_op!(job_download(f, _who, a: LooseIdArgs) => f.note.media.retry_download(&a.id));

pub(super) async fn library_list(f: &ToolRegistry, _who: &Who, req: LibraryListRequest) -> ToolTextResult {
    let items = f.note.library.list(&req).await.tool_msg()?;
    if items.is_empty() {
        return Ok(replies().content.library_empty.clone());
    }
    json_string(&items)
}

pub(super) async fn library_add(f: &ToolRegistry, who: &Who, req: LibraryAddRequest) -> ToolTextResult {
    let c = &replies().content;
    let by = match who {
        Who::Orchestrator(here) => AddedBy::Agent {
            agent: here.agent.clone(),
            session: None,
            dir: None,
        },
        Who::Helper { session: me, .. } => AddedBy::Agent {
            agent: me.profile.clone().unwrap_or_default(),
            session: Some(me.id.clone()),
            dir: me.cwd.as_deref().map(PathBuf::from),
        },
        Who::LocalReadOnly => return Err(ToolCallError::denied(replies().dispatch.unknown_caller.clone())),
    };
    let item = f
        .note
        .library
        .add(&req, &by)
        .await
        .map_err(|e| ToolCallError::failed(render(&c.failed, &[("msg", &e.message)])))?;
    Ok(render(&c.library_added, &[("name", &item.attachment.name), ("id", &item.attachment.id)]))
}

pub(super) async fn note_list(f: &ToolRegistry, who: &Who, a: NoteListArgs) -> ToolTextResult {
    let mut issue = match given(&a.issue) {
        Some(r) => Some(f.issue(r).await?.id),
        None => None,
    };
    if let (Who::Helper { session: me, .. }, None) = (who, given(&a.channel)) {
        issue = f.ctx.service.issue_for_session(&me.id).await.ok().flatten().map(|i| i.id);
    }
    json_string(&list_notes(f, a.channel, issue, a.note_type, a.parent_id).await.tool_msg()?)
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteContentArgs {
    #[serde(default, deserialize_with = "lenient_id")]
    #[schemars(required)]
    id: String,
    version: Option<i64>,
}

#[derive(Deserialize)]
pub(super) struct NoteCreateArgs {
    #[serde(flatten)]
    req: NoteRequest,
    file: Option<String>,
}

pub(super) async fn note_create(f: &ToolRegistry, who: &Who, mut a: NoteCreateArgs) -> ToolTextResult {
    let c = &replies().content;
    let file = given(&a.file).map(str::to_string);
    if a.req.content.is_some() && file.is_some() {
        return Err(ToolCallError::invalid_input(c.content_and_file_conflict.clone()));
    }
    match who {
        Who::Orchestrator(here) => {
            if file.is_some() {
                return Err(ToolCallError::invalid_input(c.orchestrator_no_file.clone()));
            }
            if given(&a.req.channel).is_none() && !here.channel.is_empty() {
                a.req.channel = Some(here.channel.clone());
            }
            a.req.issue = match given(&a.req.issue) {
                Some(r) => Some(f.issue(r).await?.id),
                None => None,
            };
        }
        Who::Helper { session: me, .. } => {
            if let Some(content) = read_helper_file(f, me, &a.file).await? {
                a.req.content = Some(content);
            }
            if given(&a.req.issue).is_none() {
                a.req.issue = f.ctx.service.issue_for_session(&me.id).await.ok().flatten().map(|i| i.id);
            }
        }
        Who::LocalReadOnly => return Err(ToolCallError::denied(replies().dispatch.unknown_caller.clone())),
    }
    let maker = ToolCaller::from_who(who).maker();
    if let Some(ch) = given(&a.req.channel) {
        a.req.channel = Some(f.chat.place_of(&maker.from, ch).await.tool_msg()?);
    }
    json_string(&create_note_with_card(f, &maker, &a.req).await.tool_msg()?)
}

#[derive(Deserialize)]
pub(super) struct NoteVersionArgs {
    #[serde(flatten)]
    req: NoteVersionRequest,
    file: Option<String>,
}

pub(super) async fn note_version(f: &ToolRegistry, who: &Who, mut a: NoteVersionArgs) -> ToolTextResult {
    if let Who::Helper { session: me, .. } = who
        && let Some(content) = read_helper_file(f, me, &a.file).await?
    {
        a.req.content = Some(content);
    }
    let caller = ToolCaller::from_who(who);
    let maker = caller.maker();
    let meta = caller.commit_meta(f, a.req.note.clone());
    json_string(&f.note.version_with_meta(&maker, &a.req, &meta).await.tool_msg()?)
}

pub(super) async fn note_link_list(f: &ToolRegistry, who: &Who, req: EntityLinkListRequest) -> ToolTextResult {
    entity_link_list(f, who, req).await
}

pub(super) async fn entity_link_list(f: &ToolRegistry, _who: &Who, req: EntityLinkListRequest) -> ToolTextResult {
    json_string(&list_entity_links(f, req).await?)
}

pub(super) async fn entity_link_create(f: &ToolRegistry, who: &Who, args: EntityLinkCreateArgs) -> ToolTextResult {
    json_string(&upsert_entity_link(f, args, &ToolCaller::from_who(who).actor()).await?)
}

pub(super) async fn entity_link_delete(f: &ToolRegistry, _who: &Who, req: EntityLinkDeleteRequest) -> ToolTextResult {
    delete_entity_link(
        f,
        req.source.entity_kind(),
        req.source.id(),
        req.kind,
        req.target.entity_kind(),
        req.target.id(),
    )
    .await?;
    json_string(&json!({ "ok": true }))
}

pub(super) async fn note_base_create(f: &ToolRegistry, who: &Who, req: BaseCreateRequest) -> ToolTextResult {
    let issue = match given(&req.issue) {
        Some(r) => Some(f.issue(r).await?.id),
        None => None,
    };
    json_string(&create_base_with_links(f, &ToolCaller::from_who(who).maker(), req, issue).await.tool_msg()?)
}

json_op!(note_get(f, _who, a: LooseIdArgs) => f.note.get(&a.id));
json_op!(note_content(f, _who, a: NoteContentArgs) => f.note.content(&a.id, a.version));
json_op!(note_tree_move(f, _who, req: NoteTreeMoveRequest) => f.note.move_tree(&req));
caller_json_op!(note_doc_view(f, caller, a: LooseIdArgs) => doc_view(f, &caller, "note_doc_view", &a.id));
caller_json_op!(note_doc_append_block(f, caller, req: NoteDocAppendBlockRequest) => doc_append_block(f, &caller, "note_doc_append_block", req));
caller_json_op!(note_canvas_allocate_frame(f, caller, req: NoteCanvasAllocateFrameRequest) => canvas_allocate_frame(f, &caller, "note_canvas_allocate_frame", req));
caller_json_op!(note_canvas_draw_flowchart(f, caller, req: NoteCanvasDrawFlowchartRequest) => canvas_draw_flowchart(f, &caller, "note_canvas_draw_flowchart", req));
caller_json_op!(note_canvas_add_sticky(f, caller, req: NoteCanvasAddStickyRequest) => canvas_add_sticky(f, &caller, "note_canvas_add_sticky", req));
caller_json_op!(note_canvas_pin_image(f, caller, req: NoteCanvasPinImageRequest) => canvas_pin_image(f, &caller, "note_canvas_pin_image", req));
caller_json_op!(note_canvas_apply_template(f, caller, req: NoteCanvasApplyTemplateRequest) => canvas_apply_template(f, &caller, "note_canvas_apply_template", req));
caller_json_op!(note_canvas_meeting_wrap_up(f, caller, req: NoteCanvasMeetingWrapUpRequest) => canvas_meeting_wrap_up(f, &caller, "note_canvas_meeting_wrap_up", req));
caller_json_op!(note_base_view(f, caller, req: BaseViewRequest) => base_view(f, &caller, "note_base_view", req));
caller_json_op!(note_base_schema_mutate(f, caller, req: BaseColumnMutateRequest) => base_column_mutate(f, &caller, "note_base_schema_mutate", req));
caller_json_op!(note_base_view_mutate(f, caller, req: BaseViewMutateRequest) => base_view_mutate(f, &caller, "note_base_view_mutate", req));
caller_json_op!(note_base_row_mutate(f, caller, req: BaseRowMutateRequest) => base_row_mutate(f, &caller, "note_base_row_mutate", req));
caller_json_op!(note_base_upsert_row(f, caller, req: BaseUpsertRowRequest) => base_upsert_row(f, &caller, "note_base_upsert_row", req));
caller_json_op!(note_base_run_agent_column(f, caller, req: BaseRunAgentColumnRequest) => base_run_agent_column(f, &caller, "note_base_run_agent_column", req));
json_op!(note_type_list(f, _who, _a: EmptyArgs) => f.note.list_types());
json_op!(note_type_read(f, _who, req: NoteTypeReadRequest) => f.note.read_type(&req));
json_op!(note_suggestion_list(f, _who, a: LooseIdArgs) => f.note.suggestions(a.id.trim()));

pub(super) async fn note_file_list(f: &ToolRegistry, _who: &Who, mut req: NoteFileListRequest) -> ToolTextResult {
    req.id = req.id.trim().to_string();
    json_string(&f.note.list_files(&req).await.tool_msg()?)
}

pub(super) async fn note_file_get(f: &ToolRegistry, _who: &Who, mut req: NoteFileGetRequest) -> ToolTextResult {
    req.id = req.id.trim().to_string();
    json_string(&f.note.get_file(&req).await.tool_msg()?)
}

pub(super) async fn note_file_write(f: &ToolRegistry, who: &Who, mut req: NoteFileWriteRequest) -> ToolTextResult {
    req.id = req.id.trim().to_string();
    let caller = ToolCaller::from_who(who);
    let maker = caller.maker();
    let meta = caller.commit_meta(f, req.summary.clone());
    json_string(&write_note_files(f, &maker, &meta, &req).await.tool_msg()?)
}

pub(super) async fn note_file_delete(f: &ToolRegistry, who: &Who, mut req: NoteFileDeleteRequest) -> ToolTextResult {
    req.id = req.id.trim().to_string();
    let caller = ToolCaller::from_who(who);
    let meta = caller.commit_meta(f, req.summary.clone());
    json_string(&f.note.delete_file_with_meta(&caller.maker(), &req, &meta).await.tool_msg()?)
}

pub(super) async fn note_suggestion_create(f: &ToolRegistry, who: &Who, mut req: NoteSuggestionCreateInput) -> ToolTextResult {
    req.id = req.id.trim().to_string();
    json_string(&f.note.create_suggestion(&ToolCaller::from_who(who).actor(), &req).await.tool_msg()?)
}

caller_json_op!(note_cover_set(f, caller, req: NoteCoverSetRequest) => set_note_cover(f, &caller, "note_cover_set", req));
caller_json_op!(note_asset_import(f, caller, req: NoteAssetImportRequest) => import_note_asset(f, &caller, "note_asset_import", req));
caller_json_op!(workspace_search(f, caller, req: WorkspaceSearchArgs) => shared_workspace_search(f, &caller, "search", req));
caller_json_op!(workspace_fetch(f, caller, req: WorkspaceFetchArgs) => shared_workspace_fetch(f, &caller, "fetch", req));

async fn read_helper_file(f: &ToolRegistry, me: &Session, file: &Option<String>) -> ToolOutcome<Option<String>> {
    let c = &replies().content;
    let Some(file) = given(file).map(str::to_string) else {
        return Ok(None);
    };
    let dir = me.cwd.as_deref().ok_or_else(|| ToolCallError::failed(c.no_cwd_for_file.clone()))?.to_string();
    let file_for_err = file.clone();
    let path = f
        .ctx
        .task
        .spawn_blocking(move || inside(Path::new(&dir), &file))
        .await
        .map_err(|e| ToolCallError::failed(render(&c.cannot_read_file, &[("file", &file_for_err), ("err", &e.to_string())])))??;
    tokio::fs::read_to_string(&path)
        .await
        .map(Some)
        .map_err(|e| ToolCallError::failed(render(&c.cannot_read_file, &[("file", &file_for_err), ("err", &e.to_string())])))
}

fn inside(dir: &Path, name: &str) -> ToolOutcome<PathBuf> {
    let c = &replies().content;
    let root = v_core::fs::RootedPath::new(dir).str_err()?;
    let target = root
        .join_str(name)
        .map_err(|_| ToolCallError::denied(render(&c.outside_cwd, &[("name", name)])))?
        .into_path_buf();
    let canonical = target
        .canonicalize()
        .map_err(|e| ToolCallError::failed(render(&c.cannot_read_file, &[("file", name), ("err", &e.to_string())])))?;
    if canonical.starts_with(root.root()) {
        Ok(canonical)
    } else {
        Err(ToolCallError::denied(render(&c.outside_cwd, &[("name", name)])))
    }
}

#[cfg(test)]
mod tests {
    use vibevalley_protocol::{NoteRequest, NoteType};

    #[test]
    fn a_file_outside_the_folder_is_refused() {
        let dir = tempfile::tempdir().unwrap();
        std::fs::write(dir.path().join("a.md"), "x").unwrap();
        assert!(super::inside(dir.path(), "a.md").is_ok());
        assert!(super::inside(dir.path(), "../a.md").is_err());
    }

    #[test]
    fn note_request_accepts_all_4_types() {
        for ty in NoteType::ALL {
            let req = NoteRequest {
                markdown: None,
                title: "Spec".into(),
                note_type: ty,
                parent_id: None,
                sort_order: None,
                in_tree: None,
                content: Some("body".into()),
                files: None,
                announce: None,
                note: None,
                channel: None,
                issue: None,
            };
            assert_eq!(req.note_type, ty);
        }
    }
}
