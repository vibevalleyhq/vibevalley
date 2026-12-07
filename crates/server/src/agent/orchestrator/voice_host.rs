//! Server-side voice host converging MOSS Live fast tools onto [`v_agent::Tool`]
//! and background reasoning/tasks onto [`vibevalley_media::moss::TaskRunner`].

use std::sync::Arc;
use std::time::Duration;

use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::json;
use tokio::sync::broadcast;
use v_agent::ai::CancelToken;
use v_agent::{ReplayPolicy, Tool, ToolContext, ToolError, ToolOutput, ToolSpec, TypedTool, TypedToolAdapter, TypedToolOutput};
use v_core::sync::{CancellationToken, Mutex};
use v_oar::BoxFuture;
use vibevalley_media::moss::{BoxFuture as MossBoxFuture, RunContext, RunnerError, RunnerOptions, Task, TaskPurpose, TaskRunner};
use vibevalley_note::canvas::format_canvas_snapshot_for_voice;
use vibevalley_protocol::{
    CanvasAgentPresence, CanvasStickyCategory, DEFAULT_ORCHESTRATOR, NoteCanvasAddStickyRequest, NoteCanvasApplyTemplateRequest, WhiteboardMeetingTemplateId,
    WhiteboardTemplateMode,
};

use super::state::Orchestrator;
use crate::context::api::{VoiceViewportContext, WhiteboardVoiceCommand};
use crate::note::Maker;

const VOICE_DELEGATION_CHUNK_WAIT: Duration = Duration::from_secs(60);
const SUMMARIZE_SYSTEM: &str = "Summarize the following completed task output for spoken live voice playback in concise natural sentences. Keep all key conclusions and stay strictly under the character limit.";

/// Fast tool name: returns a compact JSON snapshot of active sessions and repo health.
pub const TOOL_GET_WORKSPACE_STATUS: &str = "get_workspace_status";
/// Fast tool name: returns a concise summary of frames, stickies, nodes, and current selection on a whiteboard.
pub const TOOL_WHITEBOARD_SNAPSHOT: &str = "whiteboard_snapshot";
/// Fast tool name: instantly posts a categorized sticky note onto a whiteboard.
pub const TOOL_WHITEBOARD_ADD_STICKY: &str = "whiteboard_add_sticky";
/// Fast tool name: applies a 4-zone meeting template (`apply`) or reorganizes an existing board into it (`organize`).
pub const TOOL_WHITEBOARD_APPLY_TEMPLATE: &str = "whiteboard_apply_template";
/// Fast tool name: smoothly pans and zooms the active whiteboard camera onto target elements, a frame, or the full board.
pub const TOOL_WHITEBOARD_FOCUS: &str = "whiteboard_focus";
/// Fast tool name: highlights/spotlights target elements on the active whiteboard (or clears highlights).
pub const TOOL_WHITEBOARD_HIGHLIGHT: &str = "whiteboard_highlight";
/// Fast tool name: attaches a concise callout/annotation sticky near a target element and focuses it.
pub const TOOL_WHITEBOARD_ANNOTATE: &str = "whiteboard_annotate";

#[derive(Deserialize, Default, JsonSchema)]
struct EmptyArgs {}

#[derive(Deserialize, Default, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardSnapshotArgs {
    /// Optional canvas note ID; defaults to the active whiteboard in Meeting Mode.
    #[serde(alias = "note_id")]
    note_id: Option<String>,
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardAddStickyArgs {
    /// Optional canvas note ID; defaults to the active whiteboard.
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    /// Sticky note category.
    #[serde(default)]
    category: CanvasStickyCategory,
    /// Short sticky note title.
    title: String,
    /// Optional supporting detail.
    body: Option<String>,
    /// Optional target frame ID.
    #[serde(alias = "frame_id")]
    frame_id: Option<String>,
    /// Optional anchor element ID to place next to.
    #[serde(alias = "near_element_id")]
    near_element_id: Option<String>,
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardApplyTemplateArgs {
    /// Optional canvas note ID; defaults to the active whiteboard.
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    /// Meeting template ID.
    template: WhiteboardMeetingTemplateId,
    /// Use `apply` before a meeting to lay out starter zones, or `organize` to reflow existing elements.
    #[serde(default)]
    mode: WhiteboardTemplateMode,
}

#[derive(Deserialize, Default, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardFocusArgs {
    /// Optional canvas note ID; defaults to the active whiteboard.
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    /// Target element IDs to frame.
    #[serde(default, alias = "element_ids")]
    element_ids: Vec<String>,
    /// Optional frame ID to focus.
    #[serde(alias = "frame_id")]
    frame_id: Option<String>,
    /// Optional keyword matching card titles/text if IDs are unknown.
    query: Option<String>,
    /// Set true to zoom out and show the entire whiteboard.
    #[serde(default, alias = "fit_all")]
    fit_all: bool,
    /// Optional zoom factor (e.g. 0.8 to 1.5).
    zoom: Option<f64>,
}

#[derive(Deserialize, Default, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardHighlightArgs {
    /// Optional canvas note ID; defaults to the active whiteboard.
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    /// Element IDs to highlight.
    #[serde(default, alias = "element_ids")]
    element_ids: Vec<String>,
    /// Optional keyword matching card titles/text to highlight.
    query: Option<String>,
    /// Dim unrelated parts of the canvas for spotlight focus.
    #[serde(default, alias = "dim_others")]
    dim_others: bool,
    /// Set true to clear all active highlights.
    #[serde(default)]
    clear: bool,
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardAnnotateArgs {
    /// Optional canvas note ID; defaults to the active whiteboard.
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    /// Target element ID to annotate next to.
    #[serde(alias = "element_id")]
    element_id: Option<String>,
    /// Optional keyword matching the target card if elementId is unknown.
    query: Option<String>,
    /// Short annotation callout text.
    label: String,
    /// Annotation category tone.
    #[serde(default)]
    category: CanvasStickyCategory,
}

fn voice_maker() -> Maker {
    Maker {
        by: format!("orchestrator:{DEFAULT_ORCHESTRATOR}"),
        from: DEFAULT_ORCHESTRATOR.to_owned(),
        run: None,
    }
}

fn voice_presence(status: &str) -> CanvasAgentPresence {
    CanvasAgentPresence {
        id: Some(format!("voice:{DEFAULT_ORCHESTRATOR}")),
        name: Some("MOSS Live".to_owned()),
        avatar: None,
        color: Some("water".to_owned()),
        status: Some(status.to_owned()),
    }
}

#[derive(Clone)]
struct VoiceToolEnv {
    orchestrator: Arc<Orchestrator>,
    viewport: Arc<Mutex<Option<VoiceViewportContext>>>,
    canvas_tx: broadcast::Sender<WhiteboardVoiceCommand>,
}

impl VoiceToolEnv {
    fn viewport_context(&self) -> Option<VoiceViewportContext> {
        self.viewport.lock().clone()
    }

    fn resolve_whiteboard_id(&self, explicit: Option<&str>) -> Result<String, ToolError> {
        let is_placeholder = |s: &str| {
            matches!(
                s.to_ascii_lowercase().as_str(),
                "current" | "active" | "default" | "this" | "whiteboard" | "board" | "canvas" | "none" | "null"
            )
        };
        if let Some(id) = explicit.map(str::trim).filter(|s| !s.is_empty() && !is_placeholder(s)) {
            return Ok(id.to_owned());
        }
        if let Some(ctx) = self.viewport.lock().as_ref()
            && !ctx.note_id.trim().is_empty()
        {
            return Ok(ctx.note_id.trim().to_owned());
        }
        Err(ToolError::invalid_input("no active whiteboard noteId provided or synced in viewport context"))
    }
}

struct GetWorkspaceStatusTool(VoiceToolEnv);

impl TypedTool for GetWorkspaceStatusTool {
    type Args = EmptyArgs;
    type Details = serde_json::Value;

    fn name(&self) -> &'static str {
        TOOL_GET_WORKSPACE_STATUS
    }

    fn description(&self) -> &'static str {
        "Read current active sessions and repository health status without stalling the call."
    }

    fn replay(&self) -> ReplayPolicy {
        ReplayPolicy::Safe
    }

    fn execute<'a>(&'a self, _args: Self::Args, _ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, ToolError>> {
        Box::pin(async move {
            let roster = self.0.orchestrator.tool.roster().await;
            let sessions: Vec<_> = roster
                .iter()
                .map(|h| {
                    json!({
                        "id": h.id,
                        "channel": h.channel_id(),
                    })
                })
                .collect();
            let healths = self
                .0
                .orchestrator
                .issue
                .repo_health_list(self.0.orchestrator.ctx.now())
                .await
                .unwrap_or_default();
            let repos: Vec<_> = healths
                .into_iter()
                .map(|h| {
                    json!({
                        "repo": h.repo,
                        "status": h.status,
                    })
                })
                .collect();
            Ok(TypedToolOutput::ok(
                json!({
                    "active_sessions": sessions.len(),
                    "sessions": sessions,
                    "repos": repos,
                })
                .to_string(),
            ))
        })
    }
}

struct WhiteboardSnapshotTool(VoiceToolEnv);

impl TypedTool for WhiteboardSnapshotTool {
    type Args = WhiteboardSnapshotArgs;
    type Details = serde_json::Value;

    fn name(&self) -> &'static str {
        TOOL_WHITEBOARD_SNAPSHOT
    }

    fn description(&self) -> &'static str {
        "Read a concise summary of frames, categorized stickies, flowchart nodes, images, and current selection on the active whiteboard."
    }

    fn replay(&self) -> ReplayPolicy {
        ReplayPolicy::Safe
    }

    fn execute<'a>(&'a self, args: Self::Args, _ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, ToolError>> {
        Box::pin(async move {
            let note_id = self.0.resolve_whiteboard_id(args.note_id.as_deref())?;
            let selected_ids = self
                .0
                .viewport_context()
                .filter(|v| v.note_id == note_id)
                .map(|v| v.selected_ids)
                .unwrap_or_default();
            let (note, doc) = self
                .0
                .orchestrator
                .note
                .canvas_read_document(&note_id)
                .await
                .map_err(|e| ToolError::execution(e.message))?;
            let snap = format_canvas_snapshot_for_voice(&note.title, &note.id, &doc, &selected_ids);
            Ok(TypedToolOutput::ok(snap.to_string()))
        })
    }
}

struct WhiteboardAddStickyTool(VoiceToolEnv);

impl TypedTool for WhiteboardAddStickyTool {
    type Args = WhiteboardAddStickyArgs;
    type Details = serde_json::Value;

    fn name(&self) -> &'static str {
        TOOL_WHITEBOARD_ADD_STICKY
    }

    fn description(&self) -> &'static str {
        "Instantly add a categorized sticky note (topic, decision, risk, or todo) onto the whiteboard without blocking audio."
    }

    fn execute<'a>(&'a self, args: Self::Args, _ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, ToolError>> {
        Box::pin(async move {
            let note_id = self.0.resolve_whiteboard_id(args.note_id.as_deref())?;
            let title = args.title.trim().to_owned();
            if title.is_empty() {
                return Err(ToolError::invalid_input("sticky title must be non-empty"));
            }
            let req = NoteCanvasAddStickyRequest {
                id: note_id,
                category: args.category,
                title,
                body: args.body,
                sticky_id: None,
                frame_id: args.frame_id,
                near_element_id: args.near_element_id,
                x: None,
                y: None,
                w: None,
                h: None,
                agent: Some(voice_presence("贴便签…")),
                origin: Some(format!("voice:{DEFAULT_ORCHESTRATOR}")),
                summary: Some("Add whiteboard sticky from voice meeting".to_owned()),
            };
            let maker = voice_maker();
            let res = self
                .0
                .orchestrator
                .note
                .canvas_add_sticky(&maker, &req)
                .await
                .map_err(|e| ToolError::execution(e.message))?;
            Ok(TypedToolOutput::ok(
                json!({
                    "noteId": res.note_id,
                    "seq": res.seq,
                    "frameId": res.frame_id,
                    "createdIds": res.created_ids,
                    "bounds": res.bounds,
                })
                .to_string(),
            ))
        })
    }
}

struct WhiteboardApplyTemplateTool(VoiceToolEnv);

impl TypedTool for WhiteboardApplyTemplateTool {
    type Args = WhiteboardApplyTemplateArgs;
    type Details = serde_json::Value;

    fn name(&self) -> &'static str {
        TOOL_WHITEBOARD_APPLY_TEMPLATE
    }

    fn description(&self) -> &'static str {
        "Lay out a curated 4-zone meeting template (`apply`) or organize an existing freeform whiteboard into semantic template zones (`organize`) without blocking voice audio."
    }

    fn execute<'a>(&'a self, args: Self::Args, _ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, ToolError>> {
        Box::pin(async move {
            let note_id = self.0.resolve_whiteboard_id(args.note_id.as_deref())?;
            let status = match args.mode {
                WhiteboardTemplateMode::Apply => "铺设会议模板…",
                WhiteboardTemplateMode::Organize => "按模板整理画布…",
            };
            let req = NoteCanvasApplyTemplateRequest {
                id: note_id,
                template: args.template,
                mode: Some(args.mode),
                agent: Some(voice_presence(status)),
                origin: Some(format!("voice:{DEFAULT_ORCHESTRATOR}")),
                summary: Some(format!("Voice {} whiteboard template `{}`", args.mode.as_str(), args.template.as_str())),
            };
            let maker = voice_maker();
            let res = self
                .0
                .orchestrator
                .note
                .canvas_apply_template(&maker, &req)
                .await
                .map_err(|e| ToolError::execution(e.message))?;
            Ok(TypedToolOutput::ok(
                json!({
                    "noteId": res.note_id,
                    "seq": res.seq,
                    "template": res.template,
                    "mode": res.mode,
                    "frameIds": res.frame_ids,
                    "createdIds": res.created_ids,
                    "movedIds": res.moved_ids,
                    "bounds": res.bounds,
                })
                .to_string(),
            ))
        })
    }
}

struct WhiteboardFocusTool(VoiceToolEnv);

impl TypedTool for WhiteboardFocusTool {
    type Args = WhiteboardFocusArgs;
    type Details = serde_json::Value;

    fn name(&self) -> &'static str {
        TOOL_WHITEBOARD_FOCUS
    }

    fn description(&self) -> &'static str {
        "Smoothly pan and zoom the user's whiteboard camera onto specific elements, a frame, a keyword query match, or the whole board (`fitAll`)."
    }

    fn execute<'a>(&'a self, args: Self::Args, _ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, ToolError>> {
        Box::pin(async move {
            let note_id = self.0.resolve_whiteboard_id(args.note_id.as_deref())?;
            let mut target_ids = args.element_ids;
            if let Some(fid) = args.frame_id.map(|s| s.trim().to_owned()).filter(|s| !s.is_empty()) {
                target_ids.push(fid);
            }
            if target_ids.is_empty()
                && let Some(query) = args.query.as_deref()
                && let Ok((_, doc)) = self.0.orchestrator.note.canvas_read_document(&note_id).await
            {
                target_ids = doc.match_element_ids(query);
            }
            let fit_all = args.fit_all || target_ids.is_empty();
            let _ = self.0.canvas_tx.send(WhiteboardVoiceCommand::Focus {
                note_id: note_id.clone(),
                element_ids: target_ids.clone(),
                fit_all,
                zoom: args.zoom,
            });
            Ok(TypedToolOutput::ok(
                json!({
                    "noteId": note_id,
                    "focusedIds": target_ids,
                    "fitAll": fit_all,
                })
                .to_string(),
            ))
        })
    }
}

struct WhiteboardHighlightTool(VoiceToolEnv);

impl TypedTool for WhiteboardHighlightTool {
    type Args = WhiteboardHighlightArgs;
    type Details = serde_json::Value;

    fn name(&self) -> &'static str {
        TOOL_WHITEBOARD_HIGHLIGHT
    }

    fn description(&self) -> &'static str {
        "Spotlight or highlight specific cards/zones on the whiteboard while discussing them, or clear active highlights."
    }

    fn execute<'a>(&'a self, args: Self::Args, _ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, ToolError>> {
        Box::pin(async move {
            let note_id = self.0.resolve_whiteboard_id(args.note_id.as_deref())?;
            let mut target_ids = if args.clear { Vec::new() } else { args.element_ids };
            if !args.clear
                && target_ids.is_empty()
                && let Some(query) = args.query.as_deref()
                && let Ok((_, doc)) = self.0.orchestrator.note.canvas_read_document(&note_id).await
            {
                target_ids = doc.match_element_ids(query);
            }
            let clear = args.clear || target_ids.is_empty();
            let _ = self.0.canvas_tx.send(WhiteboardVoiceCommand::Highlight {
                note_id: note_id.clone(),
                element_ids: target_ids.clone(),
                dim_others: args.dim_others && !clear,
                clear,
            });
            Ok(TypedToolOutput::ok(
                json!({
                    "noteId": note_id,
                    "highlightedIds": target_ids,
                    "cleared": clear,
                })
                .to_string(),
            ))
        })
    }
}

struct WhiteboardAnnotateTool(VoiceToolEnv);

impl TypedTool for WhiteboardAnnotateTool {
    type Args = WhiteboardAnnotateArgs;
    type Details = serde_json::Value;

    fn name(&self) -> &'static str {
        TOOL_WHITEBOARD_ANNOTATE
    }

    fn description(&self) -> &'static str {
        "Pin a short callout annotation next to a specific card on the whiteboard and focus/highlight it immediately."
    }

    fn execute<'a>(&'a self, args: Self::Args, _ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, ToolError>> {
        Box::pin(async move {
            let note_id = self.0.resolve_whiteboard_id(args.note_id.as_deref())?;
            let label = args.label.trim().to_owned();
            if label.is_empty() {
                return Err(ToolError::invalid_input("annotation label must be non-empty"));
            }
            let mut anchor_id = args.element_id.map(|s| s.trim().to_owned()).filter(|s| !s.is_empty());
            if anchor_id.is_none()
                && let Some(query) = args.query.as_deref()
                && let Ok((_, doc)) = self.0.orchestrator.note.canvas_read_document(&note_id).await
            {
                anchor_id = doc.match_element_ids(query).into_iter().next();
            }
            let req = NoteCanvasAddStickyRequest {
                id: note_id.clone(),
                category: args.category,
                title: label,
                body: None,
                sticky_id: None,
                frame_id: None,
                near_element_id: anchor_id,
                x: None,
                y: None,
                w: None,
                h: None,
                agent: Some(voice_presence("标注重点…")),
                origin: Some(format!("voice:{DEFAULT_ORCHESTRATOR}")),
                summary: Some("Add whiteboard annotation from voice meeting".to_owned()),
            };
            let maker = voice_maker();
            let res = self
                .0
                .orchestrator
                .note
                .canvas_add_sticky(&maker, &req)
                .await
                .map_err(|e| ToolError::execution(e.message))?;
            let _ = self.0.canvas_tx.send(WhiteboardVoiceCommand::Focus {
                note_id: note_id.clone(),
                element_ids: res.created_ids.clone(),
                fit_all: false,
                zoom: None,
            });
            let _ = self.0.canvas_tx.send(WhiteboardVoiceCommand::Highlight {
                note_id: note_id.clone(),
                element_ids: res.created_ids.clone(),
                dim_others: false,
                clear: false,
            });
            Ok(TypedToolOutput::ok(
                json!({
                    "noteId": res.note_id,
                    "seq": res.seq,
                    "createdIds": res.created_ids,
                })
                .to_string(),
            ))
        })
    }
}

/// Bridges MOSS Live client delegation (`session.delegation.created`) directly onto [`Orchestrator`].
pub struct VoiceDelegationRunner {
    orchestrator: Arc<Orchestrator>,
    viewport: Arc<Mutex<Option<VoiceViewportContext>>>,
}

impl VoiceDelegationRunner {
    pub fn new(orchestrator: Arc<Orchestrator>, viewport: Arc<Mutex<Option<VoiceViewportContext>>>) -> Self {
        Self { orchestrator, viewport }
    }

    fn format_prompt(&self, task: &Task) -> String {
        let mut lines = Vec::new();
        match task.purpose {
            TaskPurpose::Reasoning => {
                lines.push("[MOSS Live Client Delegation · Reasoning] Answer concisely for live voice playback (1-3 short spoken sentences).".to_owned());
            }
            TaskPurpose::Task => {
                lines.push("[MOSS Live Client Delegation · Task] Execute the requested work and return a concise spoken summary when finished.".to_owned());
            }
        }
        lines.push(format!("Objective: {}", task.objective.trim()));
        if !task.context.is_empty() {
            lines.push("Recent dialogue:".to_owned());
            for entry in &task.context {
                lines.push(format!("- {}: {}", entry.role, entry.content));
            }
        }
        if let Some(wb) = self.viewport.lock().as_ref().filter(|v| !v.note_id.trim().is_empty()) {
            lines.push(format!(
                "Active whiteboard: `{}` (noteId=`{}`, selected={:?}). You may use `note_canvas_allocate_frame`, `note_canvas_draw_flowchart`, `note_canvas_add_sticky`, or `note_canvas_pin_image` directly on this whiteboard.",
                wb.title, wb.note_id, wb.selected_ids
            ));
        }
        lines.join("\n")
    }

    /// Compacts an overlong (>2000 char) delegation result to fit MOSS Live's commentary limit.
    pub async fn summarize_result(&self, result: String, _task: Task, cancel: CancellationToken, max_chars: usize) -> Result<String, RunnerError> {
        if cancel.is_cancelled() {
            return Err(RunnerError::Cancelled);
        }
        let clipped_input = clip_to_chars(&result, 8_000);
        let polished = tokio::select! {
            biased;
            _ = cancel.cancelled() => return Err(RunnerError::Cancelled),
            res = self.orchestrator.polish_text(SUMMARIZE_SYSTEM, &clipped_input) => res,
        };
        let candidate = match polished {
            Ok(text) if !text.trim().is_empty() => text,
            _ => result,
        };
        Ok(clip_to_chars(candidate.trim(), max_chars))
    }
}

impl TaskRunner for VoiceDelegationRunner {
    fn run(&self, task: Task, ctx: RunContext) -> MossBoxFuture<Result<String, RunnerError>> {
        let orchestrator = self.orchestrator.clone();
        let prompt = self.format_prompt(&task);
        Box::pin(async move {
            if ctx.cancel.is_cancelled() {
                return Err(RunnerError::Cancelled);
            }
            let milestone = format!("Working on: {}", clip_to_chars(task.objective.trim(), 120));
            let _ = ctx.report_progress(&milestone);

            let Some(mut reply) = (tokio::select! {
                biased;
                _ = ctx.cancel.cancelled() => return Err(RunnerError::Cancelled),
                opened = orchestrator.brief(prompt) => opened,
            }) else {
                return Err(RunnerError::unavailable("orchestrator is unavailable"));
            };

            let mut chunks: Vec<String> = Vec::new();
            loop {
                tokio::select! {
                    biased;
                    _ = ctx.cancel.cancelled() => {
                        drop(reply);
                        return Err(RunnerError::Cancelled);
                    }
                    next = v_core::task::timeout(VOICE_DELEGATION_CHUNK_WAIT, reply.words.recv()) => {
                        match next {
                            Ok(Some(piece)) => {
                                let trimmed = piece.trim();
                                if !trimmed.is_empty() {
                                    let _ = ctx.report_progress(&clip_to_chars(trimmed, 160));
                                    chunks.push(trimmed.to_owned());
                                }
                            }
                            Ok(None) => break,
                            Err(_) => {
                                drop(reply);
                                return Err(RunnerError::timed_out("orchestrator did not return a reply in time"));
                            }
                        }
                    }
                }
            }

            if ctx.cancel.is_cancelled() {
                return Err(RunnerError::Cancelled);
            }
            let joined = chunks.join("\n").trim().to_owned();
            if joined.is_empty() {
                return Err(RunnerError::failed("orchestrator returned an empty response"));
            }
            Ok(joined)
        })
    }
}

fn clip_to_chars(text: &str, max_chars: usize) -> String {
    if max_chars == 0 {
        return String::new();
    }
    let count = text.chars().count();
    if count <= max_chars {
        return text.to_owned();
    }
    if max_chars == 1 {
        return "…".to_owned();
    }
    let mut out: String = text.chars().take(max_chars - 1).collect();
    out.push('…');
    out
}

/// Server-side voice host exposing [`v_agent::Tool`] fast sync tools and a [`VoiceDelegationRunner`]
/// for MOSS Live native client delegation.
pub struct VoiceAgentHost {
    env: VoiceToolEnv,
    tools: Vec<Box<dyn Tool>>,
}

impl VoiceAgentHost {
    pub fn new(orchestrator: Arc<Orchestrator>) -> Self {
        let (canvas_tx, _) = broadcast::channel(32);
        let env = VoiceToolEnv {
            orchestrator,
            viewport: Arc::new(Mutex::new(None)),
            canvas_tx,
        };
        let tools: Vec<Box<dyn Tool>> = vec![
            Box::new(TypedToolAdapter(GetWorkspaceStatusTool(env.clone()))),
            Box::new(TypedToolAdapter(WhiteboardSnapshotTool(env.clone()))),
            Box::new(TypedToolAdapter(WhiteboardAddStickyTool(env.clone()))),
            Box::new(TypedToolAdapter(WhiteboardApplyTemplateTool(env.clone()))),
            Box::new(TypedToolAdapter(WhiteboardFocusTool(env.clone()))),
            Box::new(TypedToolAdapter(WhiteboardHighlightTool(env.clone()))),
            Box::new(TypedToolAdapter(WhiteboardAnnotateTool(env.clone()))),
        ];
        Self { env, tools }
    }

    pub fn subscribe_canvas_commands(&self) -> broadcast::Receiver<WhiteboardVoiceCommand> {
        self.env.canvas_tx.subscribe()
    }

    /// Updates or clears the active Whiteboard Meeting viewport/selection context.
    pub fn set_viewport_context(&self, ctx: Option<VoiceViewportContext>) {
        *self.env.viewport.lock() = ctx;
    }

    /// Returns the latest synced Whiteboard Meeting viewport/selection context.
    pub fn viewport_context(&self) -> Option<VoiceViewportContext> {
        self.env.viewport_context()
    }

    /// All fast synchronous [`v_agent::Tool`] instances exposed to MOSS Live.
    pub fn tools(&self) -> &[Box<dyn Tool>] {
        &self.tools
    }

    /// Standard [`v_agent::ToolSpec`] list registered on MOSS Live `session.update`.
    pub fn tool_specs(&self) -> Vec<ToolSpec> {
        self.tools.iter().map(|t| t.spec()).collect()
    }

    /// Executes one fast synchronous voice tool via [`v_agent::Tool::execute_with_context`].
    pub async fn execute_tool(&self, name: &str, raw_args: &str, cancel: CancellationToken) -> ToolOutput {
        let Some(tool) = self.tools.iter().find(|t| t.spec().name == name) else {
            return ToolOutput::error(format!("unsupported voice tool: {name}"));
        };
        let args = if raw_args.trim().is_empty() {
            json!({})
        } else {
            match serde_json::from_str::<serde_json::Value>(raw_args) {
                Ok(v) => v,
                Err(e) => return ToolOutput::error(format!("invalid `{name}` arguments: {e}")),
            }
        };
        let ctx = ToolContext::with_cancel(CancelToken::from_tokio(cancel));
        tool.execute_with_context(&args, &ctx).await
    }

    /// Builds the [`VoiceDelegationRunner`] backed by this host's [`Orchestrator`] and viewport.
    pub fn delegation_runner(&self) -> Arc<VoiceDelegationRunner> {
        Arc::new(VoiceDelegationRunner::new(self.env.orchestrator.clone(), self.env.viewport.clone()))
    }

    /// Builds [`RunnerOptions`] configured with [`VoiceDelegationRunner`] and bounded result summarization.
    pub fn delegation_options(&self) -> RunnerOptions {
        let runner = self.delegation_runner();
        let summarizer = runner.clone();
        RunnerOptions::new(runner).with_summarizer(move |result, task, cancel, max_chars| {
            let summarizer = summarizer.clone();
            async move { summarizer.summarize_result(result, task, cancel, max_chars).await }
        })
    }
}

impl Orchestrator {
    /// Creates a [`VoiceAgentHost`] wired to this orchestrator, `Board`, and `Runtime`.
    pub fn voice_agent_host(self: &Arc<Self>) -> Arc<VoiceAgentHost> {
        Arc::new(VoiceAgentHost::new(self.clone()))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn clip_to_chars_preserves_multibyte_boundaries() {
        assert_eq!(clip_to_chars("hello", 5), "hello");
        assert_eq!(clip_to_chars("你好世界完成", 4), "你好世…");
        assert_eq!(clip_to_chars("abc", 1), "…");
        assert_eq!(clip_to_chars("abc", 0), "");
    }
}
