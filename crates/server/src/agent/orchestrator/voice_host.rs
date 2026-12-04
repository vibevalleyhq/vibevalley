//! Server-side host adapter wiring [`vibevalley_agent::voice::VoiceAgent`] and
//! [`vibevalley_agent::orchestrator::LoopDispatcher`] to VibeValley's [`Orchestrator`],
//! `Runtime` (`SessionEngine`), and `Board`.

use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

use serde::Deserialize;
use serde_json::json;
use tokio::sync::{broadcast, mpsc};
use vibevalley_agent::orchestrator::{LoopDispatcher, TextLoop, TextLoopDispatchResult, TurnEnvelope};
use vibevalley_agent::voice::{
    DispatchedJob, VoiceAgent, VoiceAgentConfig, VoiceBackgroundEvent, VoiceToolHost, VoiceToolInvocation, VoiceToolResult, VoiceToolSpec, VoiceViewportContext,
};
use vibevalley_kit::sync::{CancellationToken, Mutex};
use vibevalley_note::canvas::format_canvas_snapshot_for_voice;
use vibevalley_oar::BoxFuture;
use vibevalley_protocol::{
    CanvasAgentPresence, CanvasFramePlacement, CanvasStickyCategory, DEFAULT_ORCHESTRATOR, NoteCanvasAddStickyRequest, NoteCanvasAllocateFrameRequest,
    NoteCanvasApplyTemplateRequest, WhiteboardMeetingTemplateId, WhiteboardTemplateMode,
};

use super::state::Orchestrator;
use super::types::Input;
use crate::context::api::WhiteboardVoiceCommand;
use crate::note::Maker;

const VOICE_BRIEF_WAIT: Duration = Duration::from_secs(60);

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
/// Async dispatch tool name: delegates a question or multi-step task to the durable orchestrator.
pub const TOOL_ASK_ORCHESTRATOR: &str = "ask_orchestrator";
/// Async dispatch tool name: allocates a non-overlapping Frame and dispatches a local agent to draw flowcharts or pin images.
pub const TOOL_WHITEBOARD_DISPATCH_AGENT: &str = "whiteboard_dispatch_agent";

/// Adapts [`Orchestrator`] to [`vibevalley_agent::orchestrator::TextLoop`].
pub struct OrchestratorTextLoop {
    orchestrator: Arc<Orchestrator>,
}

impl OrchestratorTextLoop {
    pub fn new(orchestrator: Arc<Orchestrator>) -> Self {
        Self { orchestrator }
    }
}

impl TextLoop for OrchestratorTextLoop {
    fn enqueue<'a>(&'a self, envelope: TurnEnvelope) -> BoxFuture<'a, TextLoopDispatchResult> {
        Box::pin(async move {
            let accepted = self
                .orchestrator
                .hear(Input {
                    agent: envelope.agent,
                    channel: envelope.channel,
                    source: envelope.source,
                    line: envelope.line,
                    user: envelope.from_user,
                    picked: None,
                    messages: envelope.messages,
                    port: envelope.port,
                    cron_id: None,
                })
                .await;
            if accepted {
                TextLoopDispatchResult::Accepted
            } else {
                TextLoopDispatchResult::Rejected
            }
        })
    }

    fn stop<'a>(&'a self, agent_id: Option<&'a str>) -> BoxFuture<'a, ()> {
        Box::pin(async move {
            self.orchestrator.stop(agent_id).await;
        })
    }
}

struct ActiveVoiceJob {
    cancel: CancellationToken,
}

struct JobGuard {
    jobs: Arc<Mutex<HashMap<String, ActiveVoiceJob>>>,
    job_id: String,
}

impl Drop for JobGuard {
    fn drop(&mut self) {
        self.jobs.lock().remove(&self.job_id);
    }
}

#[derive(Deserialize)]
struct AskOrchestratorArgs {
    question: String,
}

#[derive(Deserialize, Default)]
#[serde(rename_all = "camelCase")]
struct WhiteboardSnapshotArgs {
    #[serde(alias = "note_id")]
    note_id: Option<String>,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct WhiteboardAddStickyArgs {
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    #[serde(default)]
    category: CanvasStickyCategory,
    title: String,
    body: Option<String>,
    #[serde(alias = "frame_id")]
    frame_id: Option<String>,
    #[serde(alias = "near_element_id")]
    near_element_id: Option<String>,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct WhiteboardApplyTemplateArgs {
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    template: WhiteboardMeetingTemplateId,
    #[serde(default)]
    mode: WhiteboardTemplateMode,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct WhiteboardDispatchAgentArgs {
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    #[serde(alias = "frame_title")]
    frame_title: String,
    task: String,
    #[serde(alias = "agent_profile")]
    agent_profile: Option<String>,
    placement: Option<CanvasFramePlacement>,
    #[serde(alias = "near_element_id")]
    near_element_id: Option<String>,
}

fn voice_maker() -> Maker {
    Maker {
        by: format!("orchestrator:{DEFAULT_ORCHESTRATOR}"),
        from: DEFAULT_ORCHESTRATOR.to_owned(),
        run: None,
    }
}

#[derive(Deserialize, Default)]
#[serde(rename_all = "camelCase")]
struct WhiteboardFocusArgs {
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    #[serde(default, alias = "element_ids")]
    element_ids: Vec<String>,
    #[serde(alias = "frame_id")]
    frame_id: Option<String>,
    query: Option<String>,
    #[serde(default, alias = "fit_all")]
    fit_all: bool,
    zoom: Option<f64>,
}

#[derive(Deserialize, Default)]
#[serde(rename_all = "camelCase")]
struct WhiteboardHighlightArgs {
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    #[serde(default, alias = "element_ids")]
    element_ids: Vec<String>,
    query: Option<String>,
    #[serde(default, alias = "dim_others")]
    dim_others: bool,
    #[serde(default)]
    clear: bool,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct WhiteboardAnnotateArgs {
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    #[serde(alias = "element_id")]
    element_id: Option<String>,
    query: Option<String>,
    label: String,
    #[serde(default)]
    category: CanvasStickyCategory,
}

fn match_elements_by_query(doc: &vibevalley_note::canvas::CanvasDocument, query: &str) -> Vec<String> {
    let needle = query.trim().to_ascii_lowercase();
    if needle.is_empty() {
        return Vec::new();
    }
    doc.elements
        .iter()
        .filter_map(|(id, raw)| {
            let text_hit = ["title", "body", "label", "text", "name"]
                .iter()
                .filter_map(|k| raw.get(*k).and_then(|v| v.as_str()))
                .any(|s| s.to_ascii_lowercase().contains(&needle));
            (id.to_ascii_lowercase().contains(&needle) || text_hit).then(|| id.clone())
        })
        .collect()
}

/// Server-side [`VoiceToolHost`] connecting [`VoiceAgent`] to [`Orchestrator`], `Board`, `Whiteboard`, and `Runtime`.
pub struct VoiceAgentHost {
    orchestrator: Arc<Orchestrator>,
    jobs: Arc<Mutex<HashMap<String, ActiveVoiceJob>>>,
    viewport: Arc<Mutex<Option<VoiceViewportContext>>>,
    canvas_tx: broadcast::Sender<WhiteboardVoiceCommand>,
}

impl VoiceAgentHost {
    pub fn new(orchestrator: Arc<Orchestrator>) -> Self {
        let (canvas_tx, _) = broadcast::channel(32);
        Self {
            orchestrator,
            jobs: Arc::new(Mutex::new(HashMap::new())),
            viewport: Arc::new(Mutex::new(None)),
            canvas_tx,
        }
    }

    pub fn subscribe_canvas_commands(&self) -> broadcast::Receiver<WhiteboardVoiceCommand> {
        self.canvas_tx.subscribe()
    }

    /// Number of currently tracked background voice jobs.
    pub fn active_job_count(&self) -> usize {
        self.jobs.lock().len()
    }

    /// Updates or clears the active Whiteboard Meeting viewport/selection context.
    pub fn set_viewport_context(&self, ctx: Option<VoiceViewportContext>) {
        *self.viewport.lock() = ctx;
    }

    /// Returns the latest synced Whiteboard Meeting viewport/selection context.
    pub fn viewport_context(&self) -> Option<VoiceViewportContext> {
        self.viewport.lock().clone()
    }

    fn resolve_whiteboard_id(&self, explicit: Option<&str>) -> Result<String, String> {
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
        Err("no active whiteboard noteId provided or synced in viewport context".into())
    }
}

impl VoiceToolHost for VoiceAgentHost {
    fn tools(&self) -> Vec<VoiceToolSpec> {
        vec![
            VoiceToolSpec::fast(
                TOOL_GET_WORKSPACE_STATUS,
                "Read current active sessions and repository health status without stalling the call.",
                json!({
                    "type": "object",
                    "properties": {}
                }),
            ),
            VoiceToolSpec::fast(
                TOOL_WHITEBOARD_SNAPSHOT,
                "Read a concise summary of frames, categorized stickies, flowchart nodes, images, and current selection on the active whiteboard.",
                json!({
                    "type": "object",
                    "properties": {
                        "noteId": {
                            "type": "string",
                            "description": "Optional canvas note ID; defaults to the active whiteboard in Meeting Mode."
                        }
                    }
                }),
            ),
            VoiceToolSpec::fast(
                TOOL_WHITEBOARD_ADD_STICKY,
                "Instantly add a categorized sticky note (topic, decision, risk, or todo) onto the whiteboard without blocking audio.",
                json!({
                    "type": "object",
                    "properties": {
                        "noteId": {
                            "type": "string",
                            "description": "Optional canvas note ID; defaults to the active whiteboard."
                        },
                        "category": {
                            "type": "string",
                            "enum": ["topic", "decision", "risk", "todo"],
                            "description": "Sticky note category."
                        },
                        "title": {
                            "type": "string",
                            "description": "Short sticky note title."
                        },
                        "body": {
                            "type": "string",
                            "description": "Optional supporting detail."
                        },
                        "frameId": {
                            "type": "string",
                            "description": "Optional target frame ID."
                        },
                        "nearElementId": {
                            "type": "string",
                            "description": "Optional anchor element ID to place next to."
                        }
                    },
                    "required": ["title"]
                }),
            ),
            VoiceToolSpec::fast(
                TOOL_WHITEBOARD_APPLY_TEMPLATE,
                "Lay out a curated 4-zone meeting template (`apply`) or organize an existing freeform whiteboard into semantic template zones (`organize`) without blocking voice audio.",
                json!({
                    "type": "object",
                    "properties": {
                        "noteId": {
                            "type": "string",
                            "description": "Optional canvas note ID; defaults to the active whiteboard."
                        },
                        "template": {
                            "type": "string",
                            "enum": ["architecture", "kickoff", "brainstorm", "retro"],
                            "description": "Meeting template ID."
                        },
                        "mode": {
                            "type": "string",
                            "enum": ["apply", "organize"],
                            "description": "Use `apply` before a meeting to lay out starter zones, or `organize` to reflow existing elements into the template."
                        }
                    },
                    "required": ["template"]
                }),
            ),
            VoiceToolSpec::fast(
                TOOL_WHITEBOARD_FOCUS,
                "Smoothly pan and zoom the user's whiteboard camera onto specific elements, a frame, a keyword query match, or the whole board (`fitAll`).",
                json!({
                    "type": "object",
                    "properties": {
                        "noteId": { "type": "string", "description": "Optional canvas note ID; defaults to the active whiteboard." },
                        "elementIds": { "type": "array", "items": { "type": "string" }, "description": "Target element IDs to frame." },
                        "frameId": { "type": "string", "description": "Optional frame ID to focus." },
                        "query": { "type": "string", "description": "Optional keyword matching card titles/text if IDs are unknown." },
                        "fitAll": { "type": "boolean", "description": "Set true to zoom out and show the entire whiteboard." },
                        "zoom": { "type": "number", "description": "Optional zoom factor (e.g. 0.8 to 1.5)." }
                    }
                }),
            ),
            VoiceToolSpec::fast(
                TOOL_WHITEBOARD_HIGHLIGHT,
                "Spotlight or highlight specific cards/zones on the whiteboard while discussing them, or clear active highlights.",
                json!({
                    "type": "object",
                    "properties": {
                        "noteId": { "type": "string", "description": "Optional canvas note ID; defaults to the active whiteboard." },
                        "elementIds": { "type": "array", "items": { "type": "string" }, "description": "Element IDs to highlight." },
                        "query": { "type": "string", "description": "Optional keyword matching card titles/text to highlight." },
                        "dimOthers": { "type": "boolean", "description": "Dim unrelated parts of the canvas for spotlight focus." },
                        "clear": { "type": "boolean", "description": "Set true to clear all active highlights." }
                    }
                }),
            ),
            VoiceToolSpec::fast(
                TOOL_WHITEBOARD_ANNOTATE,
                "Pin a short callout annotation next to a specific card on the whiteboard and focus/highlight it immediately.",
                json!({
                    "type": "object",
                    "properties": {
                        "noteId": { "type": "string", "description": "Optional canvas note ID; defaults to the active whiteboard." },
                        "elementId": { "type": "string", "description": "Target element ID to annotate next to." },
                        "query": { "type": "string", "description": "Optional keyword matching the target card if elementId is unknown." },
                        "label": { "type": "string", "description": "Short annotation callout text." },
                        "category": { "type": "string", "enum": ["topic", "decision", "risk", "todo"], "description": "Annotation category tone." }
                    },
                    "required": ["label"]
                }),
            ),
            VoiceToolSpec::async_dispatch(
                TOOL_ASK_ORCHESTRATOR,
                "Delegate a question, board action, or coding task to the background orchestrator.",
                json!({
                    "type": "object",
                    "properties": {
                        "question": {
                            "type": "string",
                            "description": "What to ask or instruct the orchestrator to do."
                        }
                    },
                    "required": ["question"]
                }),
            ),
            VoiceToolSpec::async_dispatch(
                TOOL_WHITEBOARD_DISPATCH_AGENT,
                "Allocate a non-overlapping Frame on the whiteboard and dispatch a local agent in the background to draw flowcharts or pin images without blocking voice audio.",
                json!({
                    "type": "object",
                    "properties": {
                        "noteId": {
                            "type": "string",
                            "description": "Optional canvas note ID; defaults to the active whiteboard."
                        },
                        "frameTitle": {
                            "type": "string",
                            "description": "Title for the auto-allocated non-overlapping Frame."
                        },
                        "task": {
                            "type": "string",
                            "description": "Detailed task describing the flowchart or image cards to create inside the Frame."
                        },
                        "agentProfile": {
                            "type": "string",
                            "description": "Optional local agent profile or runtime name to attribute and dispatch."
                        },
                        "placement": {
                            "type": "string",
                            "enum": ["auto", "rightOf", "below"],
                            "description": "Optional Frame placement hint."
                        },
                        "nearElementId": {
                            "type": "string",
                            "description": "Optional anchor element ID."
                        }
                    },
                    "required": ["frameTitle", "task"]
                }),
            ),
        ]
    }

    fn execute_fast<'a>(&'a self, call: &'a VoiceToolInvocation) -> BoxFuture<'a, VoiceToolResult> {
        Box::pin(async move {
            match call.name.as_str() {
                TOOL_GET_WORKSPACE_STATUS => {
                    let roster = self.orchestrator.tool.roster().await;
                    let sessions: Vec<_> = roster
                        .iter()
                        .map(|h| {
                            json!({
                                "id": h.id,
                                "channel": h.channel_id(),
                            })
                        })
                        .collect();
                    let healths = self.orchestrator.issue.repo_health_list(self.orchestrator.ctx.now()).await.unwrap_or_default();
                    let repos: Vec<_> = healths
                        .into_iter()
                        .map(|h| {
                            json!({
                                "repo": h.repo,
                                "status": h.status,
                            })
                        })
                        .collect();
                    VoiceToolResult::ok(
                        json!({
                            "active_sessions": sessions.len(),
                            "sessions": sessions,
                            "repos": repos,
                        })
                        .to_string(),
                    )
                }
                TOOL_WHITEBOARD_SNAPSHOT => {
                    let args: WhiteboardSnapshotArgs = if call.arguments.trim().is_empty() {
                        WhiteboardSnapshotArgs::default()
                    } else {
                        match call.parse_arguments() {
                            Ok(parsed) => parsed,
                            Err(e) => return VoiceToolResult::err(format!("invalid `{TOOL_WHITEBOARD_SNAPSHOT}` arguments: {e}")),
                        }
                    };
                    let note_id = match self.resolve_whiteboard_id(args.note_id.as_deref()) {
                        Ok(id) => id,
                        Err(e) => return VoiceToolResult::err(e),
                    };
                    let selected_ids = self
                        .viewport_context()
                        .filter(|v| v.note_id == note_id)
                        .map(|v| v.selected_ids)
                        .unwrap_or_default();
                    match self.orchestrator.note.canvas_read_document(&note_id).await {
                        Ok((note, doc)) => {
                            let snap = format_canvas_snapshot_for_voice(&note.title, &note.id, &doc, &selected_ids);
                            VoiceToolResult::ok(snap.to_string())
                        }
                        Err(e) => VoiceToolResult::err(e.message),
                    }
                }
                TOOL_WHITEBOARD_ADD_STICKY => {
                    let args: WhiteboardAddStickyArgs = match call.parse_arguments() {
                        Ok(parsed) => parsed,
                        Err(e) => return VoiceToolResult::err(format!("invalid `{TOOL_WHITEBOARD_ADD_STICKY}` arguments: {e}")),
                    };
                    let note_id = match self.resolve_whiteboard_id(args.note_id.as_deref()) {
                        Ok(id) => id,
                        Err(e) => return VoiceToolResult::err(e),
                    };
                    let title = args.title.trim().to_owned();
                    if title.is_empty() {
                        return VoiceToolResult::err("sticky title must be non-empty");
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
                    match self.orchestrator.note.canvas_add_sticky(&maker, &req).await {
                        Ok(res) => VoiceToolResult::ok(
                            json!({
                                "noteId": res.note_id,
                                "seq": res.seq,
                                "frameId": res.frame_id,
                                "createdIds": res.created_ids,
                                "bounds": res.bounds,
                            })
                            .to_string(),
                        ),
                        Err(e) => VoiceToolResult::err(e.message),
                    }
                }
                TOOL_WHITEBOARD_APPLY_TEMPLATE => {
                    let args: WhiteboardApplyTemplateArgs = match call.parse_arguments() {
                        Ok(parsed) => parsed,
                        Err(e) => return VoiceToolResult::err(format!("invalid `{TOOL_WHITEBOARD_APPLY_TEMPLATE}` arguments: {e}")),
                    };
                    let note_id = match self.resolve_whiteboard_id(args.note_id.as_deref()) {
                        Ok(id) => id,
                        Err(e) => return VoiceToolResult::err(e),
                    };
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
                    match self.orchestrator.note.canvas_apply_template(&maker, &req).await {
                        Ok(res) => VoiceToolResult::ok(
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
                        ),
                        Err(e) => VoiceToolResult::err(e.message),
                    }
                }
                TOOL_WHITEBOARD_FOCUS => {
                    let args: WhiteboardFocusArgs = if call.arguments.trim().is_empty() {
                        WhiteboardFocusArgs::default()
                    } else {
                        match call.parse_arguments() {
                            Ok(parsed) => parsed,
                            Err(e) => return VoiceToolResult::err(format!("invalid `{TOOL_WHITEBOARD_FOCUS}` arguments: {e}")),
                        }
                    };
                    let note_id = match self.resolve_whiteboard_id(args.note_id.as_deref()) {
                        Ok(id) => id,
                        Err(e) => return VoiceToolResult::err(e),
                    };
                    let mut target_ids = args.element_ids;
                    if let Some(fid) = args.frame_id.map(|s| s.trim().to_owned()).filter(|s| !s.is_empty()) {
                        target_ids.push(fid);
                    }
                    if target_ids.is_empty()
                        && let Some(query) = args.query.as_deref()
                        && let Ok((_, doc)) = self.orchestrator.note.canvas_read_document(&note_id).await
                    {
                        target_ids = match_elements_by_query(&doc, query);
                    }
                    let fit_all = args.fit_all || target_ids.is_empty();
                    let _ = self.canvas_tx.send(WhiteboardVoiceCommand::Focus {
                        note_id: note_id.clone(),
                        element_ids: target_ids.clone(),
                        fit_all,
                        zoom: args.zoom,
                    });
                    VoiceToolResult::ok(
                        json!({
                            "noteId": note_id,
                            "focusedIds": target_ids,
                            "fitAll": fit_all,
                        })
                        .to_string(),
                    )
                }
                TOOL_WHITEBOARD_HIGHLIGHT => {
                    let args: WhiteboardHighlightArgs = if call.arguments.trim().is_empty() {
                        WhiteboardHighlightArgs::default()
                    } else {
                        match call.parse_arguments() {
                            Ok(parsed) => parsed,
                            Err(e) => return VoiceToolResult::err(format!("invalid `{TOOL_WHITEBOARD_HIGHLIGHT}` arguments: {e}")),
                        }
                    };
                    let note_id = match self.resolve_whiteboard_id(args.note_id.as_deref()) {
                        Ok(id) => id,
                        Err(e) => return VoiceToolResult::err(e),
                    };
                    let mut target_ids = if args.clear { Vec::new() } else { args.element_ids };
                    if !args.clear
                        && target_ids.is_empty()
                        && let Some(query) = args.query.as_deref()
                        && let Ok((_, doc)) = self.orchestrator.note.canvas_read_document(&note_id).await
                    {
                        target_ids = match_elements_by_query(&doc, query);
                    }
                    let clear = args.clear || target_ids.is_empty();
                    let _ = self.canvas_tx.send(WhiteboardVoiceCommand::Highlight {
                        note_id: note_id.clone(),
                        element_ids: target_ids.clone(),
                        dim_others: args.dim_others && !clear,
                        clear,
                    });
                    VoiceToolResult::ok(
                        json!({
                            "noteId": note_id,
                            "highlightedIds": target_ids,
                            "cleared": clear,
                        })
                        .to_string(),
                    )
                }
                TOOL_WHITEBOARD_ANNOTATE => {
                    let args: WhiteboardAnnotateArgs = match call.parse_arguments() {
                        Ok(parsed) => parsed,
                        Err(e) => return VoiceToolResult::err(format!("invalid `{TOOL_WHITEBOARD_ANNOTATE}` arguments: {e}")),
                    };
                    let note_id = match self.resolve_whiteboard_id(args.note_id.as_deref()) {
                        Ok(id) => id,
                        Err(e) => return VoiceToolResult::err(e),
                    };
                    let label = args.label.trim().to_owned();
                    if label.is_empty() {
                        return VoiceToolResult::err("annotation label must be non-empty");
                    }
                    let mut anchor_id = args.element_id.map(|s| s.trim().to_owned()).filter(|s| !s.is_empty());
                    if anchor_id.is_none()
                        && let Some(query) = args.query.as_deref()
                        && let Ok((_, doc)) = self.orchestrator.note.canvas_read_document(&note_id).await
                    {
                        anchor_id = match_elements_by_query(&doc, query).into_iter().next();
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
                    match self.orchestrator.note.canvas_add_sticky(&maker, &req).await {
                        Ok(res) => {
                            let _ = self.canvas_tx.send(WhiteboardVoiceCommand::Focus {
                                note_id: note_id.clone(),
                                element_ids: res.created_ids.clone(),
                                fit_all: false,
                                zoom: None,
                            });
                            let _ = self.canvas_tx.send(WhiteboardVoiceCommand::Highlight {
                                note_id: note_id.clone(),
                                element_ids: res.created_ids.clone(),
                                dim_others: false,
                                clear: false,
                            });
                            VoiceToolResult::ok(
                                json!({
                                    "noteId": res.note_id,
                                    "seq": res.seq,
                                    "createdIds": res.created_ids,
                                })
                                .to_string(),
                            )
                        }
                        Err(e) => VoiceToolResult::err(e.message),
                    }
                }
                other => VoiceToolResult::err(format!("unsupported fast voice tool: {other}")),
            }
        })
    }

    fn dispatch_async<'a>(&'a self, call: VoiceToolInvocation, events: mpsc::Sender<VoiceBackgroundEvent>) -> BoxFuture<'a, Result<DispatchedJob, String>> {
        Box::pin(async move {
            match call.name.as_str() {
                TOOL_ASK_ORCHESTRATOR => {
                    let args: AskOrchestratorArgs = call
                        .parse_arguments()
                        .map_err(|e| format!("invalid `{TOOL_ASK_ORCHESTRATOR}` arguments: {e}"))?;
                    let question = args.question.trim().to_string();
                    if question.is_empty() {
                        return Err("question must be non-empty".into());
                    }

                    let summary = vibevalley_core::text::clip(&question, 120);
                    Ok(self.spawn_voice_job(
                        "voice-job",
                        "orchestrator.voice_job",
                        call.name,
                        summary,
                        events,
                        |orchestrator, job_id_bg, summary_bg, cancel_bg, events| async move {
                            run_voice_brief_and_report(
                                &orchestrator,
                                &events,
                                job_id_bg,
                                summary_bg,
                                &cancel_bg,
                                question,
                                None,
                                "orchestrator did not return a reply in time",
                            )
                            .await;
                        },
                    ))
                }
                TOOL_WHITEBOARD_DISPATCH_AGENT => {
                    let args: WhiteboardDispatchAgentArgs = call
                        .parse_arguments()
                        .map_err(|e| format!("invalid `{TOOL_WHITEBOARD_DISPATCH_AGENT}` arguments: {e}"))?;
                    let note_id = self.resolve_whiteboard_id(args.note_id.as_deref())?;
                    let frame_title = args.frame_title.trim().to_owned();
                    let task = args.task.trim().to_owned();
                    if frame_title.is_empty() || task.is_empty() {
                        return Err("frameTitle and task must be non-empty".into());
                    }
                    let agent_label = args
                        .agent_profile
                        .as_deref()
                        .map(str::trim)
                        .filter(|s| !s.is_empty())
                        .unwrap_or("local-agent")
                        .to_owned();

                    let summary = vibevalley_core::text::clip(&format!("[{agent_label}] {frame_title}: {task}"), 120);
                    Ok(self.spawn_voice_job("voice-wb", "orchestrator.voice_whiteboard_job", call.name, summary, events, move |orchestrator, job_id_bg, summary_bg, cancel_bg, events| async move {
                        let maker = voice_maker();
                        let alloc_req = NoteCanvasAllocateFrameRequest {
                            id: note_id.clone(),
                            title: frame_title.clone(),
                            frame_id: None,
                            width: None,
                            height: None,
                            fill: None,
                            placement: args.placement,
                            near_element_id: args.near_element_id,
                            agent: Some(CanvasAgentPresence {
                                id: Some(format!("agent:{agent_label}")),
                                name: Some(agent_label.clone()),
                                avatar: None,
                                color: None,
                                status: Some("分配画布区域…".to_owned()),
                            }),
                            origin: Some(format!("agent:{agent_label}")),
                            summary: Some(format!("Allocate frame `{frame_title}` for {agent_label}")),
                        };

                        let frame = match orchestrator.note.canvas_allocate_frame(&maker, &alloc_req).await {
                            Ok(f) => f,
                            Err(e) => {
                                let _ = events
                                    .send(VoiceBackgroundEvent::WorkerFailed {
                                        job_id: job_id_bg,
                                        error: format!("failed to allocate whiteboard frame: {}", e.message),
                                    })
                                    .await;
                                return;
                            }
                        };

                        let _ = events
                            .send(VoiceBackgroundEvent::WorkerProgress {
                                job_id: job_id_bg.clone(),
                                summary: format!("Allocated frame `{}` ({})", frame.title, frame.frame_id),
                            })
                            .await;

                        let prompt = format!(
                            "Whiteboard collaborative meeting dispatch (job={job_id_bg}, agent={agent_label}):\n\
                             Target whiteboard noteId: `{note_id}`\n\
                             Allocated Frame: `{}` (frameId=`{}`)\n\
                             Task: {task}\n\
                             Use `note_canvas_draw_flowchart`, `note_canvas_add_sticky`, or `note_canvas_pin_image` targeting `frameId=\"{}\"` and return a concise 1-sentence spoken summary when done.",
                            frame.title, frame.frame_id, frame.frame_id
                        );
                        let fallback_output = format!("Updated frame `{}` ({})", frame.title, frame.frame_id);
                        run_voice_brief_and_report(&orchestrator, &events, job_id_bg, summary_bg, &cancel_bg, prompt, Some(fallback_output), "whiteboard agent task timed out").await;
                    }))
                }
                other => Err(format!("unsupported async voice tool: {other}")),
            }
        })
    }

    fn steer_job<'a>(&'a self, job_id: &'a str, instruction: &'a str) -> BoxFuture<'a, Result<(), String>> {
        Box::pin(async move {
            let exists = self.jobs.lock().contains_key(job_id);
            if !exists {
                return Err(format!("unknown voice job `{job_id}`"));
            }
            let prompt = format!("[steer {job_id}] {}", instruction.trim());
            if self.orchestrator.brief(prompt).await.is_none() {
                return Err("orchestrator is unavailable to accept steering instruction".into());
            }
            Ok(())
        })
    }

    fn cancel_job<'a>(&'a self, job_id: &'a str, _reason: Option<&'a str>) -> BoxFuture<'a, Result<(), String>> {
        Box::pin(async move {
            let job = self.jobs.lock().remove(job_id);
            if let Some(job) = job {
                job.cancel.cancel();
                self.orchestrator.stop(None).await;
                Ok(())
            } else {
                Err(format!("unknown voice job `{job_id}`"))
            }
        })
    }
}

impl VoiceAgentHost {
    fn spawn_voice_job<F, Fut>(
        &self,
        id_prefix: &str,
        task_name: &'static str,
        tool_name: String,
        summary: String,
        events: mpsc::Sender<VoiceBackgroundEvent>,
        body: F,
    ) -> DispatchedJob
    where
        F: FnOnce(Arc<Orchestrator>, String, String, CancellationToken, mpsc::Sender<VoiceBackgroundEvent>) -> Fut + Send + 'static,
        Fut: std::future::Future<Output = ()> + Send + 'static,
    {
        let job_id = format!("{id_prefix}-{}", uuid::Uuid::now_v7());
        let cancel = CancellationToken::new();
        self.jobs.lock().insert(job_id.clone(), ActiveVoiceJob { cancel: cancel.clone() });

        let orchestrator = self.orchestrator.clone();
        let jobs_bg = self.jobs.clone();
        let job_id_bg = job_id.clone();
        let cancel_bg = cancel.clone();
        let summary_bg = summary.clone();

        self.orchestrator.ctx.spawn(task_name, async move {
            let _guard = JobGuard {
                jobs: jobs_bg,
                job_id: job_id_bg.clone(),
            };
            let _ = events
                .send(VoiceBackgroundEvent::WorkerStarted {
                    job_id: job_id_bg.clone(),
                    tool_name,
                    summary: summary_bg.clone(),
                })
                .await;
            body(orchestrator, job_id_bg, summary_bg, cancel_bg, events).await;
        });

        DispatchedJob { job_id, summary, cancel }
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

#[allow(clippy::too_many_arguments)]
async fn run_voice_brief_and_report(
    orchestrator: &Orchestrator,
    events: &mpsc::Sender<VoiceBackgroundEvent>,
    job_id: String,
    summary: String,
    cancel: &CancellationToken,
    prompt: String,
    empty_fallback: Option<String>,
    timeout_error: &str,
) {
    let answer = tokio::select! {
        biased;
        _ = cancel.cancelled() => return,
        res = orchestrator.brief_wait(prompt, VOICE_BRIEF_WAIT) => res,
    };
    if cancel.is_cancelled() {
        return;
    }
    let event = match answer {
        Some(text) if !text.trim().is_empty() => VoiceBackgroundEvent::WorkerCompleted {
            job_id,
            summary,
            output: Some(text),
        },
        Some(_) => VoiceBackgroundEvent::WorkerCompleted {
            job_id,
            summary,
            output: empty_fallback,
        },
        None => VoiceBackgroundEvent::WorkerFailed {
            job_id,
            error: timeout_error.into(),
        },
    };
    let _ = events.send(event).await;
}

impl Orchestrator {
    /// Builds a [`LoopDispatcher`] wrapping this orchestrator's durable text loop.
    pub fn loop_dispatcher(self: &Arc<Self>) -> LoopDispatcher {
        LoopDispatcher::new(Arc::new(OrchestratorTextLoop::new(self.clone())))
    }

    /// Creates a [`VoiceAgentHost`] wired to this orchestrator, `Board`, and `Runtime`.
    pub fn voice_agent_host(self: &Arc<Self>) -> Arc<VoiceAgentHost> {
        Arc::new(VoiceAgentHost::new(self.clone()))
    }

    /// Factory constructing a [`VoiceAgent`] connected to this orchestrator's [`VoiceAgentHost`].
    pub fn build_voice_agent(self: &Arc<Self>, config: VoiceAgentConfig) -> VoiceAgent {
        VoiceAgent::new(config, self.voice_agent_host())
    }
}
