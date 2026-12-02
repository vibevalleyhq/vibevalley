//! Resources, notes, the library and media: direct typed calls into domain
//! services and [`crate::agent::mcp::Resource`] (`vv://`), keeping actor-scoped
//! note/media/library writes strongly typed with zero `block_on`.

use std::path::{Path, PathBuf};

use serde::Deserialize;
use serde_json::json;
use vibevalley_note::collab::CommitMeta;
use vibevalley_protocol::{
    BaseColumnMutateRequest, BaseCreateRequest, BaseRowMutateRequest, BaseRunAgentColumnRequest, BaseUpsertRowRequest, BaseViewMutateRequest, BaseViewRequest,
    Caller, EntityLinkDeleteRequest, EntityLinkListRequest, LibraryAddRequest, LibraryListRequest, MediaImageRequest, MediaSource, MediaSpeakersRequest,
    MediaSpeechRequest, MediaVoiceDesignRequest, NoteAssetImportRequest, NoteCoverSetRequest, NoteDocAppendBlockRequest, NoteFileDeleteRequest,
    NoteFileGetRequest, NoteFileListRequest, NoteFileWriteRequest, NoteRequest, NoteSuggestionCreateInput, NoteTreeMoveRequest, NoteTypeReadRequest,
    NoteVersionRequest, Session,
};

use super::registry::{ToolRegistry, Who};
use super::shared::{
    EmptyArgs, EntityLinkCreateArgs, LooseIdArgs, NoteListArgs, create_base_with_links, create_note_with_card, delete_entity_link, given, import_note_asset,
    json_string, lenient_id, list_entity_links, list_notes, run_base_agent_column, set_note_cover, upsert_entity_link, write_note_files,
};
use crate::agent::mcp::ResourceReadArgs as McpResourceReadArgs;
use crate::note::{AddedBy, Maker};

macro_rules! json_op {
    ($name:ident($f:ident, $who:pat, $arg:ident : $ty:ty) => $expr:expr) => {
        pub(super) async fn $name($f: &ToolRegistry, $who: &Who, $arg: $ty) -> Result<String, String> {
            json_string(&$expr.await.map_err(|e| e.message)?)
        }
    };
}

#[derive(Deserialize)]
pub(super) struct ResourceReadArgs {
    pub uri: String,
    pub offset: Option<i64>,
    pub limit: Option<i64>,
}

pub(super) async fn resource_read(f: &ToolRegistry, who: &Who, a: ResourceReadArgs) -> Result<String, String> {
    let reader = match who {
        Who::Helper(me) => Some((**me).clone()),
        Who::Orchestrator(_) => None,
    };
    f.resource
        .read_async(
            reader.as_ref(),
            &McpResourceReadArgs {
                uri: a.uri,
                offset: a.offset,
                limit: a.limit,
            },
        )
        .await
}

fn mandate(who: &Who) -> Result<MediaSource, String> {
    match who {
        Who::Orchestrator(here) if here.user => Ok(MediaSource::Orchestrator {
            agent: here.agent.clone(),
            channel: here.channel.clone(),
        }),
        _ => Err(vibevalley_i18n::t("server.media.userRequired", &[])),
    }
}

pub(super) async fn image_for_who(f: &ToolRegistry, who: &Who, req: MediaImageRequest) -> Result<String, String> {
    match who {
        Who::Orchestrator(here) => {
            if !here.user {
                return Err(vibevalley_i18n::t("server.media.userRequired", &[]));
            }
            let source = MediaSource::Orchestrator {
                agent: here.agent.clone(),
                channel: here.channel.clone(),
            };
            json_string(&f.note.media.image_async(req, source).await.map_err(|e| e.message)?)
        }
        Who::Helper(_) => json_string(&f.note.media.create_image_for_caller_async(Caller::Session, req).await.map_err(|e| e.message)?),
    }
}

pub(super) async fn understand(f: &ToolRegistry, who: &Who, a: LooseIdArgs) -> Result<String, String> {
    let MediaSource::Orchestrator { agent, channel } = mandate(who)? else {
        return Err(vibevalley_i18n::t("server.media.userRequired", &[]));
    };
    json_string(&f.note.media.start_understanding_async(&a.id, &agent, &channel).await.map_err(|e| e.message)?)
}

json_op!(speech(f, who, req: MediaSpeechRequest) => f.note.media.speech_async(req, mandate(who)?));
json_op!(dialogue(f, who, req: MediaSpeakersRequest) => f.note.media.speakers_async(req, mandate(who)?));
json_op!(voice_design(f, who, req: MediaVoiceDesignRequest) => f.note.media.voice_design_async(req, mandate(who)?));
json_op!(job_get(f, _who, a: LooseIdArgs) => f.note.media.get_async(&a.id));
json_op!(job_list(f, _who, _a: EmptyArgs) => f.note.media.list_async());
json_op!(job_cancel(f, _who, a: LooseIdArgs) => f.note.media.cancel_async(&a.id));
json_op!(job_download(f, _who, a: LooseIdArgs) => f.note.media.retry_download_async(&a.id));

pub(super) async fn library_list(f: &ToolRegistry, _who: &Who, req: LibraryListRequest) -> Result<String, String> {
    let items = f.note.library.list_async(&req).await.map_err(|e| e.message)?;
    if items.is_empty() {
        return Ok("素材库里没有这样的文件。".into());
    }
    json_string(&items)
}

pub(super) async fn library_add(f: &ToolRegistry, who: &Who, req: LibraryAddRequest) -> Result<String, String> {
    let by = match who {
        Who::Orchestrator(here) => AddedBy::Agent {
            agent: here.agent.clone(),
            session: None,
            dir: None,
        },
        Who::Helper(me) => AddedBy::Agent {
            agent: me.profile.clone().unwrap_or_default(),
            session: Some(me.id.clone()),
            dir: me.cwd.as_deref().map(PathBuf::from),
        },
    };
    let item = f.note.library.add_async(&req, &by).await.map_err(|e| format!("没成：{}", e.message))?;
    Ok(format!("放进素材库了：「{}」，id={}。", item.attachment.name, item.attachment.id))
}

pub(super) async fn note_list(f: &ToolRegistry, who: &Who, a: NoteListArgs) -> Result<String, String> {
    let mut issue = match given(&a.issue) {
        Some(r) => Some(f.issue(r).await?.id),
        None => None,
    };
    if let (Who::Helper(me), None) = (who, given(&a.channel)) {
        issue = f.ctx.service.issue_for_session(&me.id).await.ok().flatten().map(|i| i.id);
    }
    json_string(&list_notes(f, a.channel, issue, a.note_type, a.parent_id).await.map_err(|e| e.message)?)
}

#[derive(Deserialize)]
pub(super) struct NoteContentArgs {
    #[serde(default, deserialize_with = "lenient_id")]
    id: String,
    version: Option<i64>,
}

fn maker_of(who: &Who) -> Maker {
    match who {
        Who::Helper(me) => Maker {
            from: me.id.clone(),
            by: me.profile.clone().unwrap_or_default(),
            run: None,
        },
        Who::Orchestrator(here) => Maker {
            from: here.agent.clone(),
            by: here.agent.clone(),
            run: None,
        },
    }
}

fn actor_of(who: &Who) -> &str {
    match who {
        Who::Helper(me) => me.profile.as_deref().unwrap_or(""),
        Who::Orchestrator(here) => here.agent.as_str(),
    }
}

#[derive(Deserialize)]
pub(super) struct NoteCreateArgs {
    #[serde(flatten)]
    req: NoteRequest,
    file: Option<String>,
}

pub(super) async fn note_create(f: &ToolRegistry, who: &Who, mut a: NoteCreateArgs) -> Result<String, String> {
    let file = given(&a.file).map(str::to_string);
    if a.req.content.is_some() && file.is_some() {
        return Err("content 和 file 只能填一个".into());
    }
    match who {
        Who::Orchestrator(here) => {
            if file.is_some() {
                return Err("主助手不能用 file，请直接传 content 或 files".into());
            }
            if given(&a.req.channel).is_none() && !here.channel.is_empty() {
                a.req.channel = Some(here.channel.clone());
            }
            a.req.issue = match given(&a.req.issue) {
                Some(r) => Some(f.issue(r).await?.id),
                None => None,
            };
        }
        Who::Helper(me) => {
            if let Some(content) = read_helper_file(f, me, &a.file).await? {
                a.req.content = Some(content);
            }
            if given(&a.req.issue).is_none() {
                a.req.issue = f.ctx.service.issue_for_session(&me.id).await.ok().flatten().map(|i| i.id);
            }
        }
    }
    let maker = maker_of(who);
    if let Some(ch) = given(&a.req.channel) {
        a.req.channel = Some(f.chat.place_of_async(&maker.from, ch).await.map_err(|e| e.message)?);
    }
    json_string(&create_note_with_card(f, &maker, &a.req).await.map_err(|e| e.message)?)
}

#[derive(Deserialize)]
pub(super) struct NoteVersionArgs {
    #[serde(flatten)]
    req: NoteVersionRequest,
    file: Option<String>,
}

fn commit_meta_for_who(f: &ToolRegistry, who: &Who, summary: Option<String>) -> CommitMeta {
    let at = f.ctx.now();
    match who {
        Who::Helper(me) => CommitMeta::session(&me.name, me.profile.as_deref().unwrap_or(""), &me.id, me.runs.max(1) as u32, summary, at),
        Who::Orchestrator(here) => CommitMeta {
            author: here.agent.clone(),
            agent: Some(here.agent.clone()),
            session_id: None,
            turn: None,
            origin: format!("orchestrator:{}", here.agent),
            summary,
            at,
        },
    }
}

pub(super) async fn note_version(f: &ToolRegistry, who: &Who, mut a: NoteVersionArgs) -> Result<String, String> {
    if let Who::Helper(me) = who
        && let Some(content) = read_helper_file(f, me, &a.file).await?
    {
        a.req.content = Some(content);
    }
    let maker = maker_of(who);
    let meta = commit_meta_for_who(f, who, a.req.note.clone());
    json_string(&f.note.version_with_meta_async(&maker, &a.req, &meta).await.map_err(|e| e.message)?)
}

pub(super) async fn note_link_list(f: &ToolRegistry, who: &Who, req: EntityLinkListRequest) -> Result<String, String> {
    entity_link_list(f, who, req).await
}

pub(super) async fn entity_link_list(f: &ToolRegistry, _who: &Who, req: EntityLinkListRequest) -> Result<String, String> {
    json_string(&list_entity_links(f, req).await?)
}

pub(super) async fn entity_link_create(f: &ToolRegistry, who: &Who, args: EntityLinkCreateArgs) -> Result<String, String> {
    json_string(&upsert_entity_link(f, args, &maker_of(who).by).await?)
}

pub(super) async fn entity_link_delete(f: &ToolRegistry, _who: &Who, req: EntityLinkDeleteRequest) -> Result<String, String> {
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

pub(super) async fn note_base_create(f: &ToolRegistry, who: &Who, req: BaseCreateRequest) -> Result<String, String> {
    let issue = match given(&req.issue) {
        Some(r) => Some(f.issue(r).await?.id),
        None => None,
    };
    json_string(&create_base_with_links(f, &maker_of(who), req, issue).await.map_err(|e| e.message)?)
}

json_op!(note_get(f, _who, a: LooseIdArgs) => f.note.get_async(&a.id));
json_op!(note_content(f, _who, a: NoteContentArgs) => f.note.content_async(&a.id, a.version));
json_op!(note_tree_move(f, _who, req: NoteTreeMoveRequest) => f.note.move_tree_async(&req));
json_op!(note_doc_view(f, _who, a: LooseIdArgs) => f.note.doc_view_async(a.id.trim()));
json_op!(note_doc_append_block(f, who, req: NoteDocAppendBlockRequest) => f.note.doc_append_block_async(&maker_of(who), &req));
json_op!(note_base_view(f, _who, req: BaseViewRequest) => f.note.base_view_async(&req));
json_op!(note_base_schema_mutate(f, who, req: BaseColumnMutateRequest) => f.note.base_column_mutate_async(&maker_of(who), &req));
json_op!(note_base_view_mutate(f, who, req: BaseViewMutateRequest) => f.note.base_view_mutate_async(&maker_of(who), &req));
json_op!(note_base_row_mutate(f, who, req: BaseRowMutateRequest) => f.note.base_row_mutate_async(&maker_of(who), &req));
json_op!(note_base_upsert_row(f, who, req: BaseUpsertRowRequest) => f.note.base_upsert_row_async(&maker_of(who), &req));
json_op!(note_base_run_agent_column(f, who, req: BaseRunAgentColumnRequest) => run_base_agent_column(f, &maker_of(who), &req));
json_op!(note_type_list(f, _who, _a: EmptyArgs) => f.note.list_types_async());
json_op!(note_type_read(f, _who, req: NoteTypeReadRequest) => f.note.read_type_async(&req));
json_op!(note_suggestion_list(f, _who, a: LooseIdArgs) => f.note.suggestions_async(a.id.trim()));

pub(super) async fn note_file_list(f: &ToolRegistry, _who: &Who, mut req: NoteFileListRequest) -> Result<String, String> {
    req.id = req.id.trim().to_string();
    json_string(&f.note.list_files_async(&req).await.map_err(|e| e.message)?)
}

pub(super) async fn note_file_get(f: &ToolRegistry, _who: &Who, mut req: NoteFileGetRequest) -> Result<String, String> {
    req.id = req.id.trim().to_string();
    json_string(&f.note.get_file_async(&req).await.map_err(|e| e.message)?)
}

pub(super) async fn note_file_write(f: &ToolRegistry, who: &Who, mut req: NoteFileWriteRequest) -> Result<String, String> {
    req.id = req.id.trim().to_string();
    let maker = maker_of(who);
    let meta = commit_meta_for_who(f, who, req.summary.clone());
    json_string(&write_note_files(f, &maker, &meta, &req).await.map_err(|e| e.message)?)
}

pub(super) async fn note_file_delete(f: &ToolRegistry, who: &Who, mut req: NoteFileDeleteRequest) -> Result<String, String> {
    req.id = req.id.trim().to_string();
    let meta = commit_meta_for_who(f, who, req.summary.clone());
    json_string(&f.note.delete_file_with_meta_async(&maker_of(who), &req, &meta).await.map_err(|e| e.message)?)
}

pub(super) async fn note_suggestion_create(f: &ToolRegistry, who: &Who, mut req: NoteSuggestionCreateInput) -> Result<String, String> {
    req.id = req.id.trim().to_string();
    json_string(&f.note.create_suggestion_async(actor_of(who), &req).await.map_err(|e| e.message)?)
}

pub(super) async fn note_cover_set(f: &ToolRegistry, _who: &Who, req: NoteCoverSetRequest) -> Result<String, String> {
    match set_note_cover(f, &req).await.map_err(|e| e.message)? {
        Some(c) => json_string(&c),
        None => Ok(json!({ "cleared": true, "cover": null }).to_string()),
    }
}

pub(super) async fn note_asset_import(f: &ToolRegistry, who: &Who, req: NoteAssetImportRequest) -> Result<String, String> {
    let res = import_note_asset(f, req, || match who {
        Who::Helper(me) => format!("session:{}", me.id),
        Who::Orchestrator(here) => format!("orchestrator:{}", here.agent),
    })
    .await
    .map_err(|e| e.message)?;
    json_string(&res)
}

async fn read_helper_file(f: &ToolRegistry, me: &Session, file: &Option<String>) -> Result<Option<String>, String> {
    let Some(file) = given(file).map(str::to_string) else {
        return Ok(None);
    };
    let dir = me.cwd.as_deref().ok_or("你没有工作目录，不能用 file")?.to_string();
    let file_for_err = file.clone();
    let path = f
        .ctx
        .task
        .spawn_blocking(move || inside(Path::new(&dir), &file))
        .await
        .map_err(|e| format!("读不了 {file_for_err}：{e}"))??;
    tokio::fs::read_to_string(&path)
        .await
        .map(Some)
        .map_err(|e| format!("读不了 {file_for_err}：{e}"))
}

fn inside(dir: &Path, name: &str) -> Result<PathBuf, String> {
    let root = dir.canonicalize().map_err(|e| e.to_string())?;
    let path = root.join(name).canonicalize().map_err(|e| format!("读不了 {name}：{e}"))?;
    if path.starts_with(&root) {
        Ok(path)
    } else {
        Err(format!("{name} 不在你的工作目录里"))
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
