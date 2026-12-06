//! Single-source declarative catalog of internal farm tools (orchestrator + helper),
//! with JSON Schemas generated directly from Rust types via `schemars::JsonSchema`.

use std::collections::HashMap;
use std::sync::LazyLock;

use serde::Deserialize;
use serde_json::Value;

use super::dispatch::{Run, Tool, parse_args};
use super::registry::{ToolRegistry, Who, Words};
use super::shared::mcp_input_schema;
use super::{chat, content, issue, memory, plan, schema, shared};

const DESCRIPTIONS_JSON: &str = include_str!("../../../assets/tools/descriptions.json");

#[derive(Deserialize)]
struct ToolDesc {
    both: Option<String>,
    orch: Option<String>,
    helper: Option<String>,
}

struct ToolEntry {
    op: &'static str,
    name: &'static str,
    orch_schema: fn() -> Value,
    helper_schema: Option<fn() -> Value>,
    run: Run,
}

macro_rules! typed {
    ($f:path) => {
        |tools: &ToolRegistry, who: &Who, words: &Words, args: &Value| {
            Box::pin(async move {
                let parsed = parse_args(&words.parameters, args)?;
                $f(tools, who, parsed).await
            })
        }
    };
}

macro_rules! entry {
    ($op:literal, $name:literal, $schema:ty $(| $hschema:ty)? => $handler:path) => {
        ToolEntry {
            op: $op,
            name: $name,
            orch_schema: mcp_input_schema::<$schema>,
            helper_schema: entry!(@hschema $($hschema)?),
            run: typed!($handler),
        }
    };
    (@hschema $hschema:ty) => { Some(mcp_input_schema::<$hschema>) };
    (@hschema) => { None };
}

const ORCHESTRATOR_ORDER: &[&str] = &[
    "workspace.search",
    "workspace.fetch",
    "issue.list",
    "issue.get",
    "issue.create",
    "issue.update",
    "issue.status.update",
    "issue.comment.create",
    "issue.review",
    "issue.diff.get",
    "resource.read",
    "session.list",
    "session.stop",
    "channel.message.list",
    "channel.list",
    "channel.create",
    "channel.update",
    "issue.digest.get",
    "issue.triage.suggest",
    "repo.list",
    "cron.create",
    "cron.list",
    "cron.delete",
    "memory.search",
    "memory.create",
    "media.image.create",
    "media.understanding.start",
    "media.speech.create",
    "media.dialogue.create",
    "media.voiceDesign.create",
    "media.job.get",
    "media.job.cancel",
    "media.job.download",
    "media.job.list",
    "library.item.list",
    "library.item.add",
    "note.list",
    "note.get",
    "note.content.get",
    "note.create",
    "note.version.create",
    "note.tree.move",
    "note.link.list",
    "entity.link.list",
    "entity.link.upsert",
    "entity.link.delete",
    "note.doc.view",
    "note.doc.appendBlock",
    "note.canvas.allocateFrame",
    "note.canvas.drawFlowchart",
    "note.canvas.addSticky",
    "note.canvas.pinImage",
    "note.canvas.applyTemplate",
    "note.canvas.meetingWrapUp",
    "note.base.create",
    "note.base.view",
    "note.base.mutateColumn",
    "note.base.mutateView",
    "note.base.mutateRow",
    "note.base.upsertRow",
    "note.base.runAgentColumn",
    "note.type.list",
    "note.type.read",
    "note.file.list",
    "note.file.get",
    "note.file.write",
    "note.file.delete",
    "note.suggestion.list",
    "note.suggestion.create",
    "note.cover.set",
    "note.asset.import",
];

const HELPER_ORDER: &[&str] = &[
    "workspace.search",
    "workspace.fetch",
    "channel.message.send",
    "resource.read",
    "channel.message.list",
    "channel.unread.list",
    "session.list",
    "memory.search",
    "memory.create",
    "issue.list",
    "issue.get",
    "issue.split",
    "issue.report",
    "issue.pr.submit",
    "note.list",
    "note.get",
    "note.content.get",
    "note.create",
    "note.version.create",
    "note.tree.move",
    "note.link.list",
    "entity.link.list",
    "entity.link.upsert",
    "entity.link.delete",
    "note.doc.view",
    "note.doc.appendBlock",
    "note.canvas.allocateFrame",
    "note.canvas.drawFlowchart",
    "note.canvas.addSticky",
    "note.canvas.pinImage",
    "note.canvas.applyTemplate",
    "note.canvas.meetingWrapUp",
    "note.base.create",
    "note.base.view",
    "note.base.mutateColumn",
    "note.base.mutateView",
    "note.base.mutateRow",
    "note.base.upsertRow",
    "note.type.list",
    "note.type.read",
    "note.file.list",
    "note.file.get",
    "note.file.write",
    "note.file.delete",
    "note.suggestion.list",
    "note.suggestion.create",
    "library.item.list",
    "library.item.add",
    "media.image.create",
    "media.job.get",
    "media.job.list",
    "media.job.cancel",
    "media.job.download",
    "note.cover.set",
    "note.asset.import",
];

fn entries() -> Vec<ToolEntry> {
    vec![
        entry!("workspace.search", "search", shared::WorkspaceSearchArgs => content::workspace_search),
        entry!("workspace.fetch", "fetch", shared::WorkspaceFetchArgs => content::workspace_fetch),
        entry!("issue.list", "issue_list", issue::ListArgs => issue::list),
        entry!("issue.get", "issue_get", shared::LooseIdArgs => issue::get),
        entry!("issue.create", "issue_create", issue::CreateArgs => issue::create),
        entry!("issue.update", "issue_update", issue::UpdateArgs => issue::update),
        entry!("issue.status.update", "issue_status_update", issue::StatusArgs => issue::status),
        entry!("issue.comment.create", "issue_comment_create", issue::CommentArgs => issue::comment),
        entry!("issue.review", "issue_review", issue::ReviewArgs => issue::review),
        entry!("issue.diff.get", "issue_diff_get", shared::LooseIdArgs => issue::diff),
        entry!("resource.read", "resource_read", content::ResourceReadArgs => content::resource_read),
        entry!("session.list", "session_list", shared::EmptyArgs => issue::sessions),
        entry!("session.stop", "session_stop", shared::LooseIdArgs => issue::stop),
        entry!("channel.message.list", "channel_message_list", chat::ReadArgs => chat::read),
        entry!("channel.list", "channel_list", shared::EmptyArgs => chat::channels),
        entry!("channel.create", "channel_create", chat::OpenArgs => chat::open),
        entry!("channel.update", "channel_update", chat::UpdateArgs => chat::update),
        entry!("issue.digest.get", "issue_digest_get", issue::DigestArgs => issue::digest_get),
        entry!("issue.triage.suggest", "issue_triage_suggest", issue::TriageSuggestArgs => issue::triage_suggest),
        entry!("repo.list", "repo_list", shared::EmptyArgs => plan::repos),
        entry!("cron.create", "cron_create", plan::CronArgs => plan::cron_create),
        entry!("cron.list", "cron_list", shared::EmptyArgs => plan::cron_list),
        entry!("cron.delete", "cron_delete", shared::LooseIdArgs => plan::cron_delete),
        entry!("memory.search", "memory_search", memory::Args | schema::MemorySearchHelperSchema => memory::search),
        entry!("memory.create", "memory_create", schema::MemoryCreateOrchSchema | schema::MemoryCreateHelperSchema => memory::create),
        entry!("media.image.create", "media_image_create", vibevalley_protocol::MediaImageRequest => content::image_for_who),
        entry!("media.understanding.start", "media_understanding_start", shared::LooseIdArgs => content::understand),
        entry!("media.speech.create", "media_speech_create", vibevalley_protocol::MediaSpeechRequest => content::speech),
        entry!("media.dialogue.create", "media_dialogue_create", vibevalley_protocol::MediaSpeakersRequest => content::dialogue),
        entry!("media.voiceDesign.create", "media_voice_design_create", vibevalley_protocol::MediaVoiceDesignRequest => content::voice_design),
        entry!("media.job.get", "media_job_get", shared::LooseIdArgs => content::job_get),
        entry!("media.job.cancel", "media_job_cancel", shared::LooseIdArgs => content::job_cancel),
        entry!("media.job.download", "media_job_download", shared::LooseIdArgs => content::job_download),
        entry!("media.job.list", "media_job_list", shared::EmptyArgs => content::job_list),
        entry!("library.item.list", "library_item_list", vibevalley_protocol::LibraryListRequest => content::library_list),
        entry!("library.item.add", "library_item_add", schema::LibraryAddOrchSchema | schema::LibraryAddHelperSchema => content::library_add),
        entry!("note.list", "note_list", shared::NoteListArgs | schema::NoteListHelperSchema => content::note_list),
        entry!("note.get", "note_get", shared::LooseIdArgs => content::note_get),
        entry!("note.content.get", "note_content_get", content::NoteContentArgs => content::note_content),
        entry!("note.create", "note_create", schema::NoteCreateOrchSchema | schema::NoteCreateHelperSchema => content::note_create),
        entry!("note.version.create", "note_version_create", schema::NoteVersionOrchSchema | schema::NoteVersionHelperSchema => content::note_version),
        entry!("note.tree.move", "note_tree_move", vibevalley_protocol::NoteTreeMoveRequest => content::note_tree_move),
        entry!("note.link.list", "note_link_list", vibevalley_protocol::EntityLinkListRequest => content::note_link_list),
        entry!("entity.link.list", "entity_link_list", vibevalley_protocol::EntityLinkListRequest => content::entity_link_list),
        entry!("entity.link.upsert", "entity_link_create", shared::EntityLinkCreateArgs => content::entity_link_create),
        entry!("entity.link.delete", "entity_link_delete", vibevalley_protocol::EntityLinkDeleteRequest => content::entity_link_delete),
        entry!("note.doc.view", "note_doc_view", shared::LooseIdArgs => content::note_doc_view),
        entry!("note.doc.appendBlock", "note_doc_append_block", vibevalley_protocol::NoteDocAppendBlockRequest => content::note_doc_append_block),
        entry!("note.canvas.allocateFrame", "note_canvas_allocate_frame", vibevalley_protocol::NoteCanvasAllocateFrameRequest => content::note_canvas_allocate_frame),
        entry!("note.canvas.drawFlowchart", "note_canvas_draw_flowchart", vibevalley_protocol::NoteCanvasDrawFlowchartRequest => content::note_canvas_draw_flowchart),
        entry!("note.canvas.addSticky", "note_canvas_add_sticky", vibevalley_protocol::NoteCanvasAddStickyRequest => content::note_canvas_add_sticky),
        entry!("note.canvas.pinImage", "note_canvas_pin_image", vibevalley_protocol::NoteCanvasPinImageRequest => content::note_canvas_pin_image),
        entry!("note.canvas.applyTemplate", "note_canvas_apply_template", vibevalley_protocol::NoteCanvasApplyTemplateRequest => content::note_canvas_apply_template),
        entry!("note.canvas.meetingWrapUp", "note_canvas_meeting_wrap_up", vibevalley_protocol::NoteCanvasMeetingWrapUpRequest => content::note_canvas_meeting_wrap_up),
        entry!("note.base.create", "note_base_create", vibevalley_protocol::BaseCreateRequest => content::note_base_create),
        entry!("note.base.view", "note_base_view", vibevalley_protocol::BaseViewRequest => content::note_base_view),
        entry!("note.base.mutateColumn", "note_base_schema_mutate", vibevalley_protocol::BaseColumnMutateRequest => content::note_base_schema_mutate),
        entry!("note.base.mutateView", "note_base_view_mutate", vibevalley_protocol::BaseViewMutateRequest => content::note_base_view_mutate),
        entry!("note.base.mutateRow", "note_base_row_mutate", vibevalley_protocol::BaseRowMutateRequest => content::note_base_row_mutate),
        entry!("note.base.upsertRow", "note_base_upsert_row", vibevalley_protocol::BaseUpsertRowRequest => content::note_base_upsert_row),
        entry!("note.base.runAgentColumn", "note_base_run_agent_column", vibevalley_protocol::BaseRunAgentColumnRequest => content::note_base_run_agent_column),
        entry!("note.type.list", "note_type_list", shared::EmptyArgs => content::note_type_list),
        entry!("note.type.read", "note_type_read", vibevalley_protocol::NoteTypeReadRequest => content::note_type_read),
        entry!("note.file.list", "note_file_list", vibevalley_protocol::NoteFileListRequest => content::note_file_list),
        entry!("note.file.get", "note_file_get", vibevalley_protocol::NoteFileGetRequest => content::note_file_get),
        entry!("note.file.write", "note_file_write", vibevalley_protocol::NoteFileWriteRequest => content::note_file_write),
        entry!("note.file.delete", "note_file_delete", vibevalley_protocol::NoteFileDeleteRequest => content::note_file_delete),
        entry!("note.suggestion.list", "note_suggestion_list", shared::LooseIdArgs => content::note_suggestion_list),
        entry!("note.suggestion.create", "note_suggestion_create", vibevalley_protocol::NoteSuggestionCreateInput => content::note_suggestion_create),
        entry!("note.cover.set", "note_cover_set", vibevalley_protocol::NoteCoverSetRequest => content::note_cover_set),
        entry!("note.asset.import", "note_asset_import", vibevalley_protocol::NoteAssetImportRequest => content::note_asset_import),
        entry!("channel.message.send", "channel_message_send", chat::SendArgs => chat::send),
        entry!("channel.unread.list", "channel_unread_list", shared::EmptyArgs => chat::unread),
        entry!("issue.split", "issue_split", issue::SplitArgs => issue::split),
        entry!("issue.report", "issue_report", issue::ReportArgs => issue::report),
        entry!("issue.pr.submit", "issue_pr_submit", issue::PrArgs => issue::pr_submit),
    ]
}

fn build(order: &[&str], for_helper: bool) -> Vec<Tool> {
    let by_op: HashMap<&'static str, ToolEntry> = entries().into_iter().map(|e| (e.op, e)).collect();
    let descs: HashMap<String, ToolDesc> = serde_json::from_str(DESCRIPTIONS_JSON).expect("valid crates/server/assets/tools/descriptions.json");
    order
        .iter()
        .map(|op| {
            let e = by_op.get(op).unwrap_or_else(|| panic!("missing catalog entry for {op}"));
            let desc = descs.get(*op).unwrap_or_else(|| panic!("missing tool description for {op}"));
            let description = if for_helper {
                desc.helper
                    .as_deref()
                    .or(desc.both.as_deref())
                    .unwrap_or_else(|| panic!("tool {op} missing helper description"))
            } else {
                desc.orch
                    .as_deref()
                    .or(desc.both.as_deref())
                    .unwrap_or_else(|| panic!("tool {op} missing orchestrator description"))
            };
            let parameters = if for_helper {
                (e.helper_schema.unwrap_or(e.orch_schema))()
            } else {
                (e.orch_schema)()
            };
            Tool::new(
                Words {
                    op: e.op.to_owned(),
                    name: e.name.to_owned(),
                    description: description.to_owned(),
                    parameters,
                },
                e.run,
            )
        })
        .collect()
}

static ORCHESTRATOR: LazyLock<Vec<Tool>> = LazyLock::new(|| build(ORCHESTRATOR_ORDER, false));
static HELPER: LazyLock<Vec<Tool>> = LazyLock::new(|| build(HELPER_ORDER, true));
static REVIEW_EXTRAS: LazyLock<Vec<&'static Tool>> = LazyLock::new(|| {
    ORCHESTRATOR
        .iter()
        .filter(|t| matches!(t.words.name.as_str(), "issue_diff_get" | "issue_review"))
        .collect()
});
static USER_SESSION_EXTRAS: LazyLock<Vec<&'static Tool>> = LazyLock::new(|| {
    ORCHESTRATOR
        .iter()
        .filter(|t| {
            matches!(
                t.words.name.as_str(),
                "issue_create" | "issue_update" | "issue_status_update" | "issue_comment_create"
            )
        })
        .collect()
});
static HELPER_INDEX: LazyLock<std::collections::HashMap<&'static str, &'static Tool>> = LazyLock::new(|| {
    let mut map = std::collections::HashMap::with_capacity(HELPER.len() + REVIEW_EXTRAS.len() + USER_SESSION_EXTRAS.len());
    for tool in HELPER.iter() {
        map.insert(tool.words.name.as_str(), tool);
    }
    for &tool in REVIEW_EXTRAS.iter().chain(USER_SESSION_EXTRAS.iter()) {
        map.insert(tool.words.name.as_str(), tool);
    }
    map
});
static TOOL_OP_INDEX: LazyLock<std::collections::HashMap<&'static str, &'static str>> = LazyLock::new(|| {
    let mut map = std::collections::HashMap::with_capacity(ORCHESTRATOR.len() + HELPER.len());
    for tool in ORCHESTRATOR.iter().chain(HELPER.iter()) {
        map.insert(tool.words.name.as_str(), tool.words.op.as_str());
    }
    map
});

pub(super) fn orchestrator_tools() -> Vec<Tool> {
    ORCHESTRATOR.clone()
}

pub(super) fn helper_tools() -> Vec<Tool> {
    HELPER.clone()
}

pub(super) fn helper_tools_slice() -> &'static [Tool] {
    &HELPER
}

pub(super) fn review_extra_tools() -> &'static [&'static Tool] {
    &REVIEW_EXTRAS
}

pub(super) fn user_session_extra_tools() -> &'static [&'static Tool] {
    &USER_SESSION_EXTRAS
}

pub(super) fn helper_tool_by_name(name: &str) -> Option<&'static Tool> {
    HELPER_INDEX.get(name).copied()
}

pub(super) fn op_for_tool_name(name: &str) -> Option<&'static str> {
    TOOL_OP_INDEX.get(name).copied()
}
