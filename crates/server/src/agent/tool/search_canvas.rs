//! Canvas, base-column, and workspace search/fetch helpers extracted from [`super::shared`].

use std::path::PathBuf;

use schemars::JsonSchema;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use vibevalley_note::canvas::{parse_board_json, render_meeting_minutes_markdown, summarize_canvas};
use vibevalley_note::doc::{blocks_to_markdown, parse_doc_document};
use vibevalley_protocol::{
    BaseColumnMutateRequest, BaseRowMutateRequest, BaseRunAgentColumnRequest, BaseRunAgentColumnResult, BaseUpsertRowRequest, BaseViewMutateRequest,
    BaseViewRequest, BaseViewSnapshot, DocView, EntityKind, NoteAssetImportRequest, NoteAssetImportResult, NoteCanvasAddStickyRequest,
    NoteCanvasAllocateFrameRequest, NoteCanvasApplyTemplateRequest, NoteCanvasApplyTemplateResult, NoteCanvasDrawFlowchartRequest, NoteCanvasFrameResult,
    NoteCanvasMeetingWrapUpRequest, NoteCanvasMeetingWrapUpResult, NoteCanvasMutationResult, NoteCanvasPinImageRequest, NoteCanvasWrapUpIssue,
    NoteCoverSetRequest, NoteDocAppendBlockRequest, NoteFileGetRequest, NoteFileListRequest, NoteListRequest, NoteRequest, NoteType, RelationKind,
};

use super::registry::ToolRegistry;
use super::shared::*;
use crate::issue::NewIssue;

macro_rules! note_mut_tool {
    ($fn_name:ident, $method:ident, $req:ty, $res:ty, req_fields: [$($rf:ident => $rn:literal),*], trim: [$($tf:ident),*]) => {
        pub(super) async fn $fn_name(tools: &ToolRegistry, caller: &ToolCaller<'_>, tool_name: &str, mut req: $req) -> Result<$res, String> {
            req.id = require_non_empty(tool_name, "id", &req.id)?;
            $(req.$rf = require_non_empty(tool_name, $rn, &req.$rf)?;)*
            let maker = caller.prepare_origin(&mut req.origin);
            $(req.$tf = non_empty_trimmed(req.$tf);)*
            tools.note.$method(&maker, &req).await.for_caller(caller)
        }
    };
}

pub(super) async fn doc_view(tools: &ToolRegistry, caller: &ToolCaller<'_>, tool_name: &str, id: &str) -> Result<DocView, String> {
    let id = require_non_empty(tool_name, "id", id)?;
    tools.note.doc_view(&id).await.for_caller(caller)
}

note_mut_tool!(doc_append_block, doc_append_block, NoteDocAppendBlockRequest, DocView, req_fields: [], trim: [after_block_id]);
note_mut_tool!(canvas_allocate_frame, canvas_allocate_frame, NoteCanvasAllocateFrameRequest, NoteCanvasFrameResult, req_fields: [title => "title"], trim: []);
note_mut_tool!(canvas_draw_flowchart, canvas_draw_flowchart, NoteCanvasDrawFlowchartRequest, NoteCanvasMutationResult, req_fields: [], trim: []);
note_mut_tool!(canvas_add_sticky, canvas_add_sticky, NoteCanvasAddStickyRequest, NoteCanvasMutationResult, req_fields: [title => "title"], trim: []);
note_mut_tool!(canvas_pin_image, canvas_pin_image, NoteCanvasPinImageRequest, NoteCanvasMutationResult, req_fields: [], trim: []);
note_mut_tool!(canvas_apply_template, canvas_apply_template, NoteCanvasApplyTemplateRequest, NoteCanvasApplyTemplateResult, req_fields: [], trim: []);

pub(super) async fn canvas_meeting_wrap_up(
    tools: &ToolRegistry,
    caller: &ToolCaller<'_>,
    tool_name: &str,
    mut req: NoteCanvasMeetingWrapUpRequest,
) -> Result<NoteCanvasMeetingWrapUpResult, String> {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    req.doc_title = non_empty_trimmed(req.doc_title);
    req.repo = non_empty_trimmed(req.repo);
    req.channel = non_empty_trimmed(req.channel);
    let prepared = tools
        .note
        .canvas_prepare_meeting_wrap_up(&req.id, req.doc_title.as_deref())
        .await
        .for_caller(caller)?;
    let maker = caller.maker();
    let actor = caller.actor();
    let created_doc = tools
        .note
        .create(
            &maker,
            &NoteRequest {
                title: prepared.doc_title.clone(),
                note_type: NoteType::Doc,
                parent_id: Some(prepared.board_note_id.clone()),
                sort_order: None,
                in_tree: Some(true),
                content: Some(prepared.doc_json),
                markdown: None,
                files: None,
                announce: Some(false),
                note: None,
                channel: req.channel.clone(),
                issue: None,
            },
        )
        .await
        .for_caller(caller)?;
    let _ = upsert_entity_link(
        tools,
        EntityLinkCreateArgs {
            source_kind: EntityKind::Note,
            source_id: created_doc.id.clone(),
            kind: RelationKind::Link.as_str().to_owned(),
            target_kind: EntityKind::Note,
            target_id: prepared.board_note_id.clone(),
            reason: "Meeting minutes archived from whiteboard".to_owned(),
        },
        &actor,
    )
    .await;
    let mut created_issues = Vec::new();
    if req.create_issues == Some(true) {
        let repo_path = req.repo.as_deref().map(PathBuf::from);
        for (title, description) in prepared.todo_items {
            if let Ok(issue) = tools
                .issue
                .create(NewIssue {
                    title,
                    description,
                    repo: repo_path.clone(),
                    ..Default::default()
                })
                .await
            {
                let _ = upsert_entity_link(
                    tools,
                    EntityLinkCreateArgs {
                        source_kind: EntityKind::Note,
                        source_id: created_doc.id.clone(),
                        kind: RelationKind::Link.as_str().to_owned(),
                        target_kind: EntityKind::Issue,
                        target_id: issue.id.clone(),
                        reason: "Action item from whiteboard meeting".to_owned(),
                    },
                    &actor,
                )
                .await;
                created_issues.push(NoteCanvasWrapUpIssue {
                    id: issue.id,
                    number: issue.number,
                    title: issue.title,
                });
            }
        }
    }
    Ok(NoteCanvasMeetingWrapUpResult {
        doc_id: created_doc.id,
        doc_title: created_doc.title,
        created_issues,
    })
}
note_mut_tool!(base_column_mutate, base_column_mutate, BaseColumnMutateRequest, BaseViewSnapshot, req_fields: [], trim: [sheet_id, column_id]);
note_mut_tool!(base_view_mutate, base_view_mutate, BaseViewMutateRequest, BaseViewSnapshot, req_fields: [], trim: [sheet_id, view_id]);
note_mut_tool!(base_row_mutate, base_row_mutate, BaseRowMutateRequest, BaseViewSnapshot, req_fields: [], trim: [sheet_id]);
note_mut_tool!(base_upsert_row, base_upsert_row, BaseUpsertRowRequest, BaseViewSnapshot, req_fields: [], trim: [sheet_id, row_id]);

pub(super) async fn base_view(tools: &ToolRegistry, caller: &ToolCaller<'_>, tool_name: &str, mut req: BaseViewRequest) -> Result<BaseViewSnapshot, String> {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.view_id = non_empty_trimmed(req.view_id);
    tools.note.base_view(&req).await.for_caller(caller)
}

pub(super) async fn base_run_agent_column(
    tools: &ToolRegistry,
    caller: &ToolCaller<'_>,
    tool_name: &str,
    mut req: BaseRunAgentColumnRequest,
) -> Result<BaseRunAgentColumnResult, String> {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    req.column_id = require_non_empty(tool_name, "columnId", &req.column_id)?;
    let maker = caller.prepare_origin(&mut req.origin);
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    run_base_agent_column(tools, &maker, &req).await.for_caller(caller)
}

pub(super) async fn set_note_cover(tools: &ToolRegistry, caller: &ToolCaller<'_>, tool_name: &str, mut req: NoteCoverSetRequest) -> Result<Value, String> {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    Ok(match tools.note.set_cover(&req).await.for_caller(caller)? {
        Some(cover) => json!(cover),
        None => json!({ "cleared": true, "cover": null }),
    })
}

pub(super) async fn import_note_asset(
    tools: &ToolRegistry,
    caller: &ToolCaller<'_>,
    tool_name: &str,
    mut req: NoteAssetImportRequest,
) -> Result<NoteAssetImportResult, String> {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    req.origin = Some(non_empty_trimmed(req.origin.take()).unwrap_or_else(|| caller.resolved_origin()));
    tools.note.import_asset(&req).await.for_caller(caller)
}

#[derive(Debug, Clone, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct WorkspaceSearchArgs {
    /// Free-text search query across issues, notes, and memories.
    #[serde(default)]
    pub query: String,
    /// Optional subset of entity kinds to search (`"issue"`, `"note"`, `"memory"`). Defaults to all three.
    #[serde(default)]
    pub kinds: Option<Vec<String>>,
    /// Optional repository name filter.
    #[serde(default)]
    pub repo: Option<String>,
    /// Maximum hits to return (default 20, max 50).
    #[serde(default)]
    pub limit: Option<usize>,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct WorkspaceSearchHit {
    pub kind: &'static str,
    pub id: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub number: Option<i64>,
    pub title: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub status: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub note_type: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub snippet: Option<String>,
    pub uri: String,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct WorkspaceSearchResult {
    pub hits: Vec<WorkspaceSearchHit>,
    pub total: usize,
    pub truncated: bool,
}

#[derive(Debug, Clone, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct WorkspaceFetchArgs {
    /// Target reference: `vv://...` resource URI, `#42` / issue id, or note id.
    #[serde(deserialize_with = "lenient_id")]
    pub target: String,
    /// Optional UTF-16 offset when fetching `vv://` resources.
    #[serde(default)]
    pub offset: Option<i64>,
    /// Optional UTF-16 character limit when fetching `vv://` resources.
    #[serde(default)]
    pub limit: Option<i64>,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct WorkspaceFetchResult {
    pub kind: &'static str,
    pub id: String,
    pub title: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub number: Option<i64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub status: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub priority: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub note_type: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub repo: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub acceptance_note_id: Option<String>,
    pub markdown: String,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub files: Vec<String>,
    pub uri: String,
}

fn compact_snippet(raw: &str, max_chars: usize) -> Option<String> {
    let single: String = raw.split_whitespace().collect::<Vec<_>>().join(" ");
    if single.is_empty() {
        return None;
    }
    let truncated: String = single.chars().take(max_chars).collect();
    if single.chars().count() > max_chars {
        Some(format!("{truncated}…"))
    } else {
        Some(truncated)
    }
}

pub(super) async fn workspace_search(
    tools: &ToolRegistry,
    caller: &ToolCaller<'_>,
    _tool_name: &str,
    args: WorkspaceSearchArgs,
) -> Result<WorkspaceSearchResult, String> {
    let needle = args.query.trim().to_ascii_lowercase();
    let repo_filter = args.repo.as_deref().map(str::trim).filter(|s| !s.is_empty()).map(str::to_ascii_lowercase);
    let limit = args.limit.unwrap_or(20).clamp(1, 50);
    let want_kind = |k: &str| match &args.kinds {
        None => true,
        Some(list) if list.is_empty() => true,
        Some(list) => list.iter().any(|x| x.trim().eq_ignore_ascii_case(k)),
    };

    let (issues_res, notes_res, mems) = tokio::join!(
        async {
            if want_kind("issue") {
                tools.issue.issues().await.ok().unwrap_or_default()
            } else {
                Vec::new()
            }
        },
        async {
            if want_kind("note") {
                tools.note.list(&NoteListRequest::default()).await.ok().unwrap_or_default()
            } else {
                Vec::new()
            }
        },
        async {
            if want_kind("memory") {
                let agent = match caller {
                    ToolCaller::Helper(me) => me.profile.clone().unwrap_or_default(),
                    ToolCaller::Orchestrator(_) | ToolCaller::ExternalMcp { .. } => String::new(),
                };
                let repo = args.repo.as_deref().unwrap_or("").trim();
                tools.memory.search_memories(&agent, repo, args.query.trim(), 0).await.found
            } else {
                Vec::new()
            }
        }
    );

    let mut hits: Vec<WorkspaceSearchHit> = Vec::new();
    for iss in issues_res {
        if let Some(rf) = &repo_filter
            && !iss.repo.as_deref().is_some_and(|r| r.to_ascii_lowercase().contains(rf))
        {
            continue;
        }
        let num_str = format!("#{}", iss.number);
        let matched = needle.is_empty()
            || iss.title.to_ascii_lowercase().contains(&needle)
            || iss.description.to_ascii_lowercase().contains(&needle)
            || num_str == needle
            || iss.id.to_ascii_lowercase() == needle;
        if !matched {
            continue;
        }
        hits.push(WorkspaceSearchHit {
            kind: "issue",
            id: iss.id.clone(),
            number: Some(iss.number),
            title: iss.title,
            status: Some(iss.status.as_str().to_owned()),
            note_type: None,
            snippet: compact_snippet(&iss.description, 140),
            uri: format!("vv://issue/{}", iss.id),
        });
    }

    for note in notes_res {
        let matched = needle.is_empty()
            || note.title.to_ascii_lowercase().contains(&needle)
            || note.id.to_ascii_lowercase() == needle
            || note.note_type.as_str().eq_ignore_ascii_case(&needle);
        if !matched {
            continue;
        }
        hits.push(WorkspaceSearchHit {
            kind: "note",
            id: note.id.clone(),
            number: None,
            title: note.title,
            status: None,
            note_type: Some(note.note_type.as_str().to_owned()),
            snippet: None,
            uri: format!("vv://note/{}", note.id),
        });
    }

    for mem in mems {
        hits.push(WorkspaceSearchHit {
            kind: "memory",
            id: mem.id.clone(),
            number: None,
            title: mem.repo.clone().unwrap_or_else(|| "global".to_owned()),
            status: None,
            note_type: None,
            snippet: compact_snippet(&mem.text, 160),
            uri: format!("vv://memory/{}", mem.id),
        });
    }

    let total = hits.len();
    let truncated = total > limit;
    hits.truncate(limit);
    Ok(WorkspaceSearchResult { hits, total, truncated })
}

pub(super) async fn workspace_fetch(
    tools: &ToolRegistry,
    caller: &ToolCaller<'_>,
    tool_name: &str,
    args: WorkspaceFetchArgs,
) -> Result<WorkspaceFetchResult, String> {
    let target = require_non_empty(tool_name, "target", &args.target)?;
    if target.starts_with("vv://") {
        let reader = match caller {
            ToolCaller::Helper(me) => Some((*me).clone()),
            ToolCaller::Orchestrator(_) | ToolCaller::ExternalMcp { .. } => None,
        };
        let text = tools
            .resource
            .read(
                reader.as_ref(),
                &super::resource::ResourceReadArgs {
                    uri: target.clone(),
                    offset: args.offset,
                    limit: args.limit,
                },
            )
            .await?;
        return Ok(WorkspaceFetchResult {
            kind: "resource",
            id: target.clone(),
            title: target.clone(),
            number: None,
            status: None,
            priority: None,
            note_type: None,
            repo: None,
            acceptance_note_id: None,
            markdown: text,
            files: Vec::new(),
            uri: target,
        });
    }

    let looks_like_note = target.starts_with("note_") || target.starts_with("n_");
    if !looks_like_note && let Ok(iss) = tools.issue(&target).await {
        let mut md = iss.description.clone();
        if let Ok(file) = tools
            .note
            .get_file(&NoteFileGetRequest {
                id: iss.body_note_id.clone(),
                path: "structure/doc.json".to_owned(),
                version: None,
            })
            .await
            && let Ok(doc) = parse_doc_document(&file.content)
        {
            let rendered = blocks_to_markdown(&doc.blocks);
            if !rendered.trim().is_empty() {
                md = rendered;
            }
        }
        return Ok(WorkspaceFetchResult {
            kind: "issue",
            id: iss.id.clone(),
            title: iss.title,
            number: Some(iss.number),
            status: Some(iss.status.as_str().to_owned()),
            priority: Some(iss.priority.as_str().to_owned()),
            note_type: None,
            repo: iss.repo,
            acceptance_note_id: iss.acceptance_note_id,
            markdown: md,
            files: Vec::new(),
            uri: format!("vv://issue/{}", iss.id),
        });
    }

    let note = tools.note.get(&target).await.for_caller(caller)?;
    let files: Vec<String> = tools
        .note
        .list_files(&NoteFileListRequest {
            id: note.id.clone(),
            prefix: None,
        })
        .await
        .map(|r| r.files.into_iter().map(|f| f.path).collect())
        .unwrap_or_default();

    let markdown = match note.note_type {
        NoteType::Doc => match tools
            .note
            .get_file(&NoteFileGetRequest {
                id: note.id.clone(),
                path: "structure/doc.json".to_owned(),
                version: None,
            })
            .await
        {
            Ok(file) => parse_doc_document(&file.content)
                .map(|doc| blocks_to_markdown(&doc.blocks))
                .unwrap_or(file.content),
            Err(_) => String::new(),
        },
        NoteType::Canvas => match tools
            .note
            .get_file(&NoteFileGetRequest {
                id: note.id.clone(),
                path: "structure/board.json".to_owned(),
                version: None,
            })
            .await
        {
            Ok(file) => parse_board_json(&file.content)
                .map(|board| render_meeting_minutes_markdown(&note.title, &note.id, &summarize_canvas(&board)))
                .unwrap_or(file.content),
            Err(_) => String::new(),
        },
        NoteType::Base => match tools
            .note
            .base_view(&BaseViewRequest {
                id: note.id.clone(),
                sheet_id: None,
                view_id: None,
                query: None,
            })
            .await
        {
            Ok(snap) => {
                let sheet_name = snap
                    .sheets
                    .iter()
                    .find(|s| s.id == snap.active_sheet_id)
                    .map_or(snap.active_sheet_id.as_str(), |s| s.name.as_str());
                let cols: Vec<&str> = snap.columns.iter().map(|c| c.name.as_str()).collect();
                format!(
                    "# {}\n\n- Sheet: {}\n- Columns: {}\n- Rows: {}",
                    note.title,
                    sheet_name,
                    cols.join(", "),
                    snap.rows.len()
                )
            }
            Err(_) => String::new(),
        },
        NoteType::Media => tools
            .note
            .get_file(&NoteFileGetRequest {
                id: note.id.clone(),
                path: "structure/media.json".to_owned(),
                version: None,
            })
            .await
            .map(|f| f.content)
            .unwrap_or_default(),
    };

    Ok(WorkspaceFetchResult {
        kind: "note",
        id: note.id.clone(),
        title: note.title,
        number: None,
        status: None,
        priority: None,
        note_type: Some(note.note_type.as_str().to_owned()),
        repo: None,
        acceptance_note_id: None,
        markdown,
        files,
        uri: format!("vv://note/{}", note.id),
    })
}
