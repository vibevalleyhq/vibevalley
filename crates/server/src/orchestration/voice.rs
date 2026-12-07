//! Cohesive voice call workflow (`orchestration::voice`):
//!
//! Connects [`Voice`] (`crates/server/src/voice`) with [`Chat`] transcript persistence,
//! [`NoteManager`]'s shared [`PresenceHub`] collaboration bus (live whiteboard context +
//! `CanvasGuidance` focus/highlight), and [`Orchestrator`] delegation / ASR polish,
//! implementing [`LiveVoicePort`] directly without intermediate adapter hosts.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use schemars::{JsonSchema, schema_for};
use serde::Deserialize;
use serde::de::DeserializeOwned;
use serde_json::{Value, json};
use v_agent::ToolSpec;
use v_core::sync::{CancellationToken, Mutex};
use vibevalley_media::moss::{BoxFuture as MossBoxFuture, RunContext, RunnerError, RunnerOptions, Task, TaskPurpose, TaskRunner};
use vibevalley_note::canvas::{BOARD_FILE_PATH, format_canvas_snapshot_for_voice};
use vibevalley_note::service::is_user_actor;
use vibevalley_protocol::{
    ApiError, BizCode, CanvasAgentPresence, CanvasGuidance, CanvasGuidanceKind, CanvasStickyCategory, DEFAULT_ORCHESTRATOR, JsNumber,
    NoteCanvasAddStickyRequest, NoteCanvasApplyTemplateRequest, NotePresence, NotePresenceEvent, VoiceCall, VoiceGrant, WhiteboardMeetingTemplateId,
    WhiteboardTemplateMode,
};

use crate::agent::Orchestrator;
use crate::channel::{Chat, Posting, Saying};
use crate::context::Context;
use crate::context::api::{BoxFuture, LiveVoiceLine, LiveVoicePort};
use crate::issue::Board;
use crate::note::{Maker, Manager as NoteManager};
use crate::voice::{MossToolRequest, Voice, VoiceToolSpec, prompt};

const VOICE_DELEGATION_CHUNK_WAIT: Duration = Duration::from_secs(60);
const SUMMARIZE_SYSTEM: &str = "Summarize the following completed task output for spoken live voice playback in concise natural sentences. Keep all key conclusions and stay strictly under the character limit.";

#[derive(Deserialize, Default, JsonSchema)]
struct EmptyArgs {}

#[derive(Deserialize, Default, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardSnapshotArgs {
    /// Optional canvas note ID; defaults to the user's active whiteboard.
    #[serde(alias = "note_id")]
    note_id: Option<String>,
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardAddStickyArgs {
    /// Optional canvas note ID; defaults to the user's active whiteboard.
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

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardApplyTemplateArgs {
    /// Optional canvas note ID; defaults to the user's active whiteboard.
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    template: WhiteboardMeetingTemplateId,
    #[serde(default)]
    mode: WhiteboardTemplateMode,
}

#[derive(Deserialize, Default, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardFocusArgs {
    /// Optional canvas note ID; defaults to the user's active whiteboard.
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

#[derive(Deserialize, Default, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardHighlightArgs {
    /// Optional canvas note ID; defaults to the user's active whiteboard.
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

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct WhiteboardAnnotateArgs {
    /// Optional canvas note ID; defaults to the user's active whiteboard.
    #[serde(alias = "note_id")]
    note_id: Option<String>,
    #[serde(alias = "element_id")]
    element_id: Option<String>,
    query: Option<String>,
    label: String,
    #[serde(default)]
    category: CanvasStickyCategory,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum VoiceFastTool {
    GetWorkspaceStatus,
    WhiteboardSnapshot,
    WhiteboardAddSticky,
    WhiteboardApplyTemplate,
    WhiteboardFocus,
    WhiteboardHighlight,
    WhiteboardAnnotate,
}

impl VoiceFastTool {
    const ALL: &'static [Self] = &[
        Self::GetWorkspaceStatus,
        Self::WhiteboardSnapshot,
        Self::WhiteboardAddSticky,
        Self::WhiteboardApplyTemplate,
        Self::WhiteboardFocus,
        Self::WhiteboardHighlight,
        Self::WhiteboardAnnotate,
    ];

    const fn name(self) -> &'static str {
        match self {
            Self::GetWorkspaceStatus => "get_workspace_status",
            Self::WhiteboardSnapshot => "whiteboard_snapshot",
            Self::WhiteboardAddSticky => "whiteboard_add_sticky",
            Self::WhiteboardApplyTemplate => "whiteboard_apply_template",
            Self::WhiteboardFocus => "whiteboard_focus",
            Self::WhiteboardHighlight => "whiteboard_highlight",
            Self::WhiteboardAnnotate => "whiteboard_annotate",
        }
    }

    const fn description(self) -> &'static str {
        match self {
            Self::GetWorkspaceStatus => "Read current active sessions and repository health status without stalling the call.",
            Self::WhiteboardSnapshot => {
                "Read a concise summary of frames, categorized stickies, flowchart nodes, images, and current selection on the active whiteboard."
            }
            Self::WhiteboardAddSticky => "Instantly add a categorized sticky note (topic, decision, risk, or todo) onto the whiteboard without blocking audio.",
            Self::WhiteboardApplyTemplate => {
                "Lay out a curated 4-zone meeting template (`apply`) or organize an existing freeform whiteboard into semantic template zones (`organize`)."
            }
            Self::WhiteboardFocus => {
                "Smoothly pan and zoom the user's whiteboard camera onto specific elements, a frame, a keyword query match, or the whole board (`fitAll`)."
            }
            Self::WhiteboardHighlight => "Spotlight or highlight specific cards/zones on the whiteboard while discussing them, or clear active highlights.",
            Self::WhiteboardAnnotate => "Pin a short callout annotation next to a specific card on the whiteboard and focus/highlight it immediately.",
        }
    }

    const fn read_only(self) -> bool {
        matches!(self, Self::GetWorkspaceStatus | Self::WhiteboardSnapshot)
    }

    const fn whiteboard_only(self) -> bool {
        !matches!(self, Self::GetWorkspaceStatus)
    }

    fn from_name(name: &str) -> Option<Self> {
        Self::ALL.iter().copied().find(|t| t.name() == name)
    }

    fn parameters_schema(self) -> Value {
        match self {
            Self::GetWorkspaceStatus => serde_json::to_value(schema_for!(EmptyArgs)),
            Self::WhiteboardSnapshot => serde_json::to_value(schema_for!(WhiteboardSnapshotArgs)),
            Self::WhiteboardAddSticky => serde_json::to_value(schema_for!(WhiteboardAddStickyArgs)),
            Self::WhiteboardApplyTemplate => serde_json::to_value(schema_for!(WhiteboardApplyTemplateArgs)),
            Self::WhiteboardFocus => serde_json::to_value(schema_for!(WhiteboardFocusArgs)),
            Self::WhiteboardHighlight => serde_json::to_value(schema_for!(WhiteboardHighlightArgs)),
            Self::WhiteboardAnnotate => serde_json::to_value(schema_for!(WhiteboardAnnotateArgs)),
        }
        .unwrap_or_else(|_| json!({ "type": "object", "properties": {} }))
    }

    fn specs(include_whiteboard: bool) -> Vec<VoiceToolSpec> {
        Self::ALL
            .iter()
            .copied()
            .filter(|t| include_whiteboard || !t.whiteboard_only())
            .map(|t| VoiceToolSpec {
                spec: ToolSpec {
                    name: t.name().to_owned(),
                    description: t.description().to_owned(),
                    parameters: t.parameters_schema(),
                },
                read_only: t.read_only(),
            })
            .collect()
    }
}

fn decode_tool_args<T: DeserializeOwned>(tool_name: &str, raw: &str) -> Result<T, ApiError> {
    let normalized = if raw.trim().is_empty() { "{}" } else { raw };
    match serde_json::from_str::<T>(normalized) {
        Ok(parsed) => Ok(parsed),
        Err(err) => Err(ApiError::new(BizCode::InvalidInput, format!("invalid `{tool_name}` arguments: {err}"))),
    }
}

fn voice_maker() -> Maker {
    Maker {
        by: format!("orchestrator:{DEFAULT_ORCHESTRATOR}"),
        from: DEFAULT_ORCHESTRATOR.to_owned(),
        run: None,
    }
}

fn voice_peer_id() -> String {
    format!("voice:{DEFAULT_ORCHESTRATOR}")
}

fn voice_presence() -> CanvasAgentPresence {
    CanvasAgentPresence {
        id: Some(voice_peer_id()),
        name: Some("MOSS Live".to_owned()),
        avatar: None,
        color: Some("water".to_owned()),
        status: None,
    }
}

fn selected_ids_of(peer: &NotePresence) -> Vec<String> {
    if let Some(ids) = &peer.selected_ids
        && !ids.is_empty()
    {
        return ids.clone();
    }
    peer.selector
        .as_deref()
        .or(peer.node_id.as_deref())
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(|s| vec![s.to_owned()])
        .unwrap_or_default()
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

struct VoiceCore {
    ctx: Arc<Context>,
    voice: Arc<Voice>,
    chat: Arc<Chat>,
    note: Arc<NoteManager>,
    board: Arc<Board>,
    orchestrator: Arc<Orchestrator>,
    in_whiteboard_call: AtomicBool,
    cached_board_title: Mutex<Option<(String, String)>>,
    last_pushed_board: Mutex<Option<(String, Vec<String>)>>,
}

impl VoiceCore {
    fn active_whiteboard(&self) -> Option<(String, String, Vec<String>)> {
        let (note_id, peer) = self.note.active_user_board_presence()?;
        let cached_title = self.cached_board_title.lock().as_ref().filter(|(id, _)| id == &note_id).map(|(_, t)| t.clone());
        let title = cached_title
            .or_else(|| peer.status.as_deref().map(str::trim).filter(|s| !s.is_empty()).map(ToOwned::to_owned))
            .unwrap_or_default();
        Some((note_id, title, selected_ids_of(&peer)))
    }

    fn resolve_whiteboard_id(&self, explicit: Option<&str>) -> Result<String, ApiError> {
        let is_placeholder = |s: &str| {
            matches!(
                s.to_ascii_lowercase().as_str(),
                "current" | "active" | "default" | "this" | "whiteboard" | "board" | "canvas" | "none" | "null"
            )
        };
        if let Some(id) = explicit.map(str::trim).filter(|s| !s.is_empty() && !is_placeholder(s)) {
            return Ok(id.to_owned());
        }
        if let Some((note_id, _, _)) = self.active_whiteboard() {
            return Ok(note_id);
        }
        Err(ApiError::new(
            BizCode::InvalidInput,
            "no active whiteboard noteId provided or active in collaboration presence",
        ))
    }

    async fn on_user_board_presence(&self, note_id: String, peer: NotePresence) {
        let Ok((board_note, board_doc)) = self.note.canvas_read_document(&note_id).await else {
            return;
        };
        *self.cached_board_title.lock() = Some((note_id.clone(), board_note.title.clone()));
        if !self.voice.has_live_session() {
            return;
        }
        let selected_ids = selected_ids_of(&peer);
        let key = (note_id.clone(), selected_ids.clone());
        let changed = {
            let mut prev = self.last_pushed_board.lock();
            if prev.as_ref() == Some(&key) {
                false
            } else {
                *prev = Some(key);
                true
            }
        };
        if !changed {
            return;
        }
        let board_label = if board_note.title.trim().is_empty() {
            note_id.as_str()
        } else {
            board_note.title.trim()
        };
        let selection = if selected_ids.is_empty() {
            "none".to_owned()
        } else {
            selected_ids
                .iter()
                .map(|id| match board_doc.element_str(id).map(|el| el.display_title()) {
                    Some(lbl) if !lbl.trim().is_empty() => {
                        let first_line = lbl.lines().next().unwrap_or(&lbl).trim();
                        format!("{id} ({})", clip_to_chars(first_line, 60))
                    }
                    _ => id.clone(),
                })
                .collect::<Vec<_>>()
                .join(", ")
        };
        let patch = format!("[Active whiteboard context updated] board=\"{board_label}\" noteId={note_id} selected=[{selection}]");
        let _ = self.voice.push_context(&patch);
    }

    async fn execute_fast_tool(&self, name: &str, raw_args: &str, cancel: CancellationToken) -> Result<String, ApiError> {
        if cancel.is_cancelled() {
            return Err(ApiError::new(BizCode::InvalidInput, "cancelled"));
        }
        let Some(tool) = VoiceFastTool::from_name(name) else {
            return Err(ApiError::new(BizCode::InvalidInput, format!("unsupported voice tool: {name}")));
        };
        match tool {
            VoiceFastTool::GetWorkspaceStatus => {
                let _: EmptyArgs = decode_tool_args(name, raw_args)?;
                let sessions: Vec<_> = self
                    .ctx
                    .service
                    .session
                    .all()
                    .await
                    .unwrap_or_default()
                    .into_iter()
                    .filter(vibevalley_core::status::is_farm_worker)
                    .map(|h| json!({ "id": h.id, "channel": h.channel_id() }))
                    .collect();
                let repos: Vec<_> = self
                    .board
                    .repo_health_list(self.ctx.now())
                    .await
                    .unwrap_or_default()
                    .into_iter()
                    .map(|h| json!({ "repo": h.repo, "status": h.status }))
                    .collect();
                Ok(json!({
                    "active_sessions": sessions.len(),
                    "sessions": sessions,
                    "repos": repos,
                })
                .to_string())
            }
            VoiceFastTool::WhiteboardSnapshot => {
                let args: WhiteboardSnapshotArgs = decode_tool_args(name, raw_args)?;
                let note_id = self.resolve_whiteboard_id(args.note_id.as_deref())?;
                let selected_ids = self
                    .active_whiteboard()
                    .filter(|(id, _, _)| id == &note_id)
                    .map(|(_, _, ids)| ids)
                    .unwrap_or_default();
                let (note, doc) = self.note.canvas_read_document(&note_id).await?;
                Ok(format_canvas_snapshot_for_voice(&note.title, &note.id, &doc, &selected_ids).to_string())
            }
            VoiceFastTool::WhiteboardAddSticky => {
                let args: WhiteboardAddStickyArgs = decode_tool_args(name, raw_args)?;
                let note_id = self.resolve_whiteboard_id(args.note_id.as_deref())?;
                let title = args.title.trim().to_owned();
                if title.is_empty() {
                    return Err(ApiError::new(BizCode::InvalidInput, "sticky title must be non-empty"));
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
                    agent: Some(voice_presence()),
                    origin: Some(voice_peer_id()),
                    summary: Some("Add whiteboard sticky from voice meeting".to_owned()),
                };
                let res = self.note.canvas_add_sticky(&voice_maker(), &req).await?;
                Ok(json!({
                    "noteId": res.note_id,
                    "seq": res.seq,
                    "frameId": res.frame_id,
                    "createdIds": res.created_ids,
                    "bounds": res.bounds,
                })
                .to_string())
            }
            VoiceFastTool::WhiteboardApplyTemplate => {
                let args: WhiteboardApplyTemplateArgs = decode_tool_args(name, raw_args)?;
                let note_id = self.resolve_whiteboard_id(args.note_id.as_deref())?;
                let req = NoteCanvasApplyTemplateRequest {
                    id: note_id,
                    template: args.template,
                    mode: Some(args.mode),
                    agent: Some(voice_presence()),
                    origin: Some(voice_peer_id()),
                    summary: Some(format!("Voice {} whiteboard template `{}`", args.mode.as_str(), args.template.as_str())),
                };
                let res = self.note.canvas_apply_template(&voice_maker(), &req).await?;
                Ok(json!({
                    "noteId": res.note_id,
                    "seq": res.seq,
                    "template": res.template,
                    "mode": res.mode,
                    "frameIds": res.frame_ids,
                    "createdIds": res.created_ids,
                    "movedIds": res.moved_ids,
                    "bounds": res.bounds,
                })
                .to_string())
            }
            VoiceFastTool::WhiteboardFocus => {
                let args: WhiteboardFocusArgs = decode_tool_args(name, raw_args)?;
                let note_id = self.resolve_whiteboard_id(args.note_id.as_deref())?;
                let mut target_ids = args.element_ids;
                if let Some(fid) = args.frame_id.map(|s| s.trim().to_owned()).filter(|s| !s.is_empty()) {
                    target_ids.push(fid);
                }
                if target_ids.is_empty()
                    && let Some(query) = args.query.as_deref()
                    && let Ok((_, doc)) = self.note.canvas_read_document(&note_id).await
                {
                    target_ids = doc.match_element_ids(query);
                }
                let fit_all = args.fit_all || target_ids.is_empty();
                let _ = self
                    .note
                    .broadcast_canvas_guidance(
                        &note_id,
                        &voice_peer_id(),
                        "MOSS Live",
                        "",
                        CanvasGuidance {
                            kind: CanvasGuidanceKind::Focus,
                            element_ids: target_ids.clone(),
                            fit_all: Some(fit_all),
                            zoom: args.zoom.map(JsNumber),
                            dim_others: None,
                            clear: None,
                        },
                    )
                    .await;
                Ok(json!({
                    "noteId": note_id,
                    "focusedIds": target_ids,
                    "fitAll": fit_all,
                })
                .to_string())
            }
            VoiceFastTool::WhiteboardHighlight => {
                let args: WhiteboardHighlightArgs = decode_tool_args(name, raw_args)?;
                let note_id = self.resolve_whiteboard_id(args.note_id.as_deref())?;
                let mut target_ids = if args.clear { Vec::new() } else { args.element_ids };
                if !args.clear
                    && target_ids.is_empty()
                    && let Some(query) = args.query.as_deref()
                    && let Ok((_, doc)) = self.note.canvas_read_document(&note_id).await
                {
                    target_ids = doc.match_element_ids(query);
                }
                let clear = args.clear || target_ids.is_empty();
                let _ = self
                    .note
                    .broadcast_canvas_guidance(
                        &note_id,
                        &voice_peer_id(),
                        "MOSS Live",
                        "",
                        CanvasGuidance {
                            kind: CanvasGuidanceKind::Highlight,
                            element_ids: target_ids.clone(),
                            fit_all: None,
                            zoom: None,
                            dim_others: Some(args.dim_others && !clear),
                            clear: Some(clear),
                        },
                    )
                    .await;
                Ok(json!({
                    "noteId": note_id,
                    "highlightedIds": target_ids,
                    "cleared": clear,
                })
                .to_string())
            }
            VoiceFastTool::WhiteboardAnnotate => {
                let args: WhiteboardAnnotateArgs = decode_tool_args(name, raw_args)?;
                let note_id = self.resolve_whiteboard_id(args.note_id.as_deref())?;
                let label = args.label.trim().to_owned();
                if label.is_empty() {
                    return Err(ApiError::new(BizCode::InvalidInput, "annotation label must be non-empty"));
                }
                let mut anchor_id = args.element_id.map(|s| s.trim().to_owned()).filter(|s| !s.is_empty());
                if anchor_id.is_none()
                    && let Some(query) = args.query.as_deref()
                    && let Ok((_, doc)) = self.note.canvas_read_document(&note_id).await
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
                    agent: Some(voice_presence()),
                    origin: Some(voice_peer_id()),
                    summary: Some("Add whiteboard annotation from voice meeting".to_owned()),
                };
                let res = self.note.canvas_add_sticky(&voice_maker(), &req).await?;
                let _ = self
                    .note
                    .broadcast_canvas_guidance(
                        &note_id,
                        &voice_peer_id(),
                        "MOSS Live",
                        "",
                        CanvasGuidance {
                            kind: CanvasGuidanceKind::Focus,
                            element_ids: res.created_ids.clone(),
                            fit_all: Some(false),
                            zoom: None,
                            dim_others: None,
                            clear: None,
                        },
                    )
                    .await;
                let _ = self
                    .note
                    .broadcast_canvas_guidance(
                        &note_id,
                        &voice_peer_id(),
                        "MOSS Live",
                        "",
                        CanvasGuidance {
                            kind: CanvasGuidanceKind::Highlight,
                            element_ids: res.created_ids.clone(),
                            fit_all: None,
                            zoom: None,
                            dim_others: Some(false),
                            clear: Some(false),
                        },
                    )
                    .await;
                Ok(json!({
                    "noteId": res.note_id,
                    "seq": res.seq,
                    "createdIds": res.created_ids,
                })
                .to_string())
            }
        }
    }

    async fn answer_moss_tool(&self, req: MossToolRequest) {
        match self.execute_fast_tool(&req.name, &req.arguments, req.cancel.clone()).await {
            Ok(text) => {
                tracing::info!(tool = %req.name, "voice tool finished");
                req.respond(&text, false);
            }
            Err(err) => {
                tracing::warn!(tool = %req.name, output = %err.message, "voice tool returned error");
                req.respond(&err.message, true);
            }
        }
    }

    fn format_delegation_prompt(&self, task: &Task) -> String {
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
        if let Some((note_id, title, selected_ids)) = self.active_whiteboard() {
            lines.push(format!(
                "Active whiteboard: `{title}` (noteId=`{note_id}`, selected={selected_ids:?}). You may use `note_canvas_allocate_frame`, `note_canvas_draw_flowchart`, `note_canvas_add_sticky`, or `note_canvas_pin_image` directly on this whiteboard."
            ));
        }
        lines.join("\n")
    }

    async fn summarize_delegation_result(&self, result: String, cancel: CancellationToken, max_chars: usize) -> Result<String, RunnerError> {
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

    fn delegation_options(self: &Arc<Self>) -> RunnerOptions {
        let runner = Arc::new(VoiceDelegationRunner(self.clone()));
        let core = self.clone();
        RunnerOptions::new(runner).with_summarizer(move |result, _task, cancel, max_chars| {
            let core = core.clone();
            async move { core.summarize_delegation_result(result, cancel, max_chars).await }
        })
    }

    fn reset_call_scene(&self) {
        self.in_whiteboard_call.store(false, Ordering::Release);
        *self.last_pushed_board.lock() = None;
    }
}

struct VoiceDelegationRunner(Arc<VoiceCore>);

impl TaskRunner for VoiceDelegationRunner {
    fn run(&self, task: Task, ctx: RunContext) -> MossBoxFuture<Result<String, RunnerError>> {
        let core = self.0.clone();
        let prompt = core.format_delegation_prompt(&task);
        Box::pin(async move {
            if ctx.cancel.is_cancelled() {
                return Err(RunnerError::Cancelled);
            }
            let milestone = format!("Working on: {}", clip_to_chars(task.objective.trim(), 120));
            let _ = ctx.report_progress(&milestone);

            let Some(mut reply) = (tokio::select! {
                biased;
                _ = ctx.cancel.cancelled() => return Err(RunnerError::Cancelled),
                opened = core.orchestrator.brief(prompt) => opened,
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
                    piece = reply.next(VOICE_DELEGATION_CHUNK_WAIT) => match piece {
                        Some(piece) => {
                            let trimmed = piece.trim();
                            if !trimmed.is_empty() {
                                let _ = ctx.report_progress(&clip_to_chars(trimmed, 160));
                                chunks.push(trimmed.to_owned());
                            }
                        }
                        None => break,
                    },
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

/// Application-layer voice workflow implementing [`LiveVoicePort`] for [`crate::gateway::api::GatewayPorts`].
pub struct VoiceWorkflow(Arc<VoiceCore>);

impl VoiceWorkflow {
    pub fn start(
        ctx: Arc<Context>,
        voice: Arc<Voice>,
        chat: Arc<Chat>,
        note: Arc<NoteManager>,
        board: Arc<Board>,
        orchestrator: Arc<Orchestrator>,
    ) -> Arc<Self> {
        let core = Arc::new(VoiceCore {
            ctx: ctx.clone(),
            voice,
            chat,
            note: note.clone(),
            board,
            orchestrator,
            in_whiteboard_call: AtomicBool::new(false),
            cached_board_title: Mutex::new(None),
            last_pushed_board: Mutex::new(None),
        });
        let mut presence_rx = note.subscribe_presence();
        let cancel = ctx.token();
        let listener_core = core.clone();
        ctx.spawn("voice.presence_context", async move {
            loop {
                tokio::select! {
                    biased;
                    _ = cancel.cancelled() => break,
                    msg = presence_rx.recv() => match msg {
                        Ok((note_id, NotePresenceEvent::Upsert { peer })) => {
                            if is_user_actor(&peer.id) && peer.path.as_deref() == Some(BOARD_FILE_PATH) {
                                listener_core.on_user_board_presence(note_id, peer).await;
                            }
                        }
                        Ok((note_id, NotePresenceEvent::Remove { peer_id })) => {
                            if is_user_actor(&peer_id) {
                                let mut last = listener_core.last_pushed_board.lock();
                                if last.as_ref().is_some_and(|(id, _)| id == &note_id) {
                                    *last = None;
                                }
                            }
                        }
                        Ok((_, NotePresenceEvent::Snapshot { .. })) => {}
                        Err(tokio::sync::broadcast::error::RecvError::Lagged(_)) => {}
                        Err(tokio::sync::broadcast::error::RecvError::Closed) => break,
                    },
                }
            }
        });
        Arc::new(Self(core))
    }
}

impl LiveVoicePort for VoiceWorkflow {
    fn grant(&self) -> Result<VoiceGrant, ApiError> {
        self.0.voice.grant()
    }

    fn moss_line(&self) -> Result<Box<dyn LiveVoiceLine>, ApiError> {
        let whiteboard = self.0.active_whiteboard().map(|(id, title, _)| (id, title));
        let is_wb = whiteboard.is_some();
        self.0.in_whiteboard_call.store(is_wb, Ordering::Release);
        let tool_specs = VoiceFastTool::specs(is_wb);
        let (mut line, mut tool_rx) = self.0.voice.moss_line(tool_specs, whiteboard)?;
        line.attach_delegation(self.0.delegation_options())?;
        let core = self.0.clone();
        self.0.ctx.spawn("voice.moss_tools", async move {
            while let Some(req) = tool_rx.recv().await {
                let c = core.clone();
                core.ctx.spawn("voice.tool", async move {
                    c.answer_moss_tool(req).await;
                });
            }
        });
        Ok(Box::new(line))
    }

    fn asr_line(&self) -> Result<Box<dyn LiveVoiceLine>, ApiError> {
        self.0.voice.asr_line().map(|line| Box::new(line) as Box<dyn LiveVoiceLine>)
    }

    fn can_transcribe(&self) -> bool {
        self.0.voice.can_transcribe()
    }

    fn transcribe_wav(&self, wav: Vec<u8>) -> BoxFuture<'static, Result<String, ApiError>> {
        let voice = self.0.voice.clone();
        Box::pin(async move { voice.transcribe_wav(wav).await })
    }

    fn polish_transcript(&self, raw: String) -> BoxFuture<'static, Result<String, ApiError>> {
        let core = self.0.clone();
        Box::pin(async move {
            let trimmed = raw.trim();
            if trimmed.is_empty() {
                return Ok(String::new());
            }
            core.voice.ensure_running()?;
            core.orchestrator
                .polish_text(prompt::ASR_POLISH_SYSTEM, trimmed)
                .await
                .map_err(crate::voice::failed)
        })
    }

    fn start(&self, channel: &str, uid: &str) -> Result<VoiceCall, ApiError> {
        self.0.voice.start(channel, uid, false)
    }

    fn heard(&self, agent_id: &str, text: &str, turn: Option<&str>) -> Result<(), ApiError> {
        self.0.voice.active_call_greeting(agent_id)?;
        if self.0.in_whiteboard_call.load(Ordering::Acquire) {
            return Ok(());
        }
        let core = self.0.clone();
        let text = text.to_owned();
        let send_key = turn.unwrap_or("").to_owned();
        self.0.ctx.spawn("voice.heard", async move {
            if let Err(e) = core
                .chat
                .say(Saying {
                    text,
                    send_key,
                    source: Some("voice".into()),
                    ..Default::default()
                })
                .await
            {
                core.voice.warn("voice: the user's spoken words were not kept", e.message);
            }
        });
        Ok(())
    }

    fn said(&self, agent_id: &str, text: &str) -> Result<(), ApiError> {
        let greeting = self.0.voice.active_call_greeting(agent_id)?;
        if self.0.in_whiteboard_call.load(Ordering::Acquire) || text.trim() == greeting {
            return Ok(());
        }
        let core = self.0.clone();
        let text = text.to_owned();
        self.0.ctx.spawn("voice.said", async move {
            if let Err(e) = core
                .chat
                .post(Posting {
                    from: DEFAULT_ORCHESTRATOR.into(),
                    channel: core.chat.default_channel(),
                    text,
                    run: None,
                    send_key: String::new(),
                    made: None,
                    spoken: true,
                })
                .await
            {
                core.voice.warn("voice: the orchestrator's spoken words were not kept", e.message);
            }
        });
        Ok(())
    }

    fn stop(&self, agent_id: &str) {
        self.0.reset_call_scene();
        let _ = self.0.voice.stop(agent_id);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn clip_to_chars_preserves_multibyte_boundaries() {
        assert_eq!(clip_to_chars("hello", 5), "hello");
        assert_eq!(clip_to_chars("hello world", 5), "hell…");
        assert_eq!(clip_to_chars("你好世界欢迎", 4), "你好世…");
        assert_eq!(clip_to_chars("你好", 1), "…");
        assert_eq!(clip_to_chars("你好", 0), "");
    }

    #[test]
    fn fast_tool_specs_scope_by_scene_and_preserve_typed_read_only_flags() {
        let global = VoiceFastTool::specs(false);
        assert_eq!(global.len(), 1);
        assert_eq!(global[0].spec.name, "get_workspace_status");
        assert!(global[0].read_only);

        let wb = VoiceFastTool::specs(true);
        assert_eq!(wb.len(), 7);
        assert_eq!(wb.iter().filter(|t| t.read_only).count(), 2);
        assert!(wb.iter().any(|t| t.spec.name == "whiteboard_snapshot" && t.read_only));
        assert!(wb.iter().any(|t| t.spec.name == "whiteboard_add_sticky" && !t.read_only));
    }

    #[test]
    fn shared_note_presence_bus_drives_whiteboard_fast_tools_guidance_and_stop_cleanup() {
        v_core::testing::async_test(async {
            use vibevalley_protocol::{LOCAL_USER_PARTICIPANT, NotePresenceKind, NotePresenceUpdateRequest, NoteRequest, NoteType, ViewportRect};

            let dir = tempfile::tempdir().expect("tempdir");
            let app = crate::app::create_app_with_overrides(crate::Config::for_test(dir.path()), crate::app::TestOverrides::default())
                .await
                .expect("boot test app");
            let internals = app.test_internals();
            let note_mgr = internals.note.clone();
            let voice_port = app.server().ports().voice.expect("LiveVoicePort attached");
            let wf = internals.orchestration.voice.clone();

            // 1. Without user presence on `structure/board.json`, no whiteboard is active.
            assert!(wf.0.active_whiteboard().is_none());
            assert!(wf.0.resolve_whiteboard_id(None).is_err());

            // 2. Create a canvas whiteboard and publish user presence on `structure/board.json`.
            let created = note_mgr
                .create(
                    &voice_maker(),
                    &NoteRequest {
                        title: "Architecture Convergence Board".to_owned(),
                        note_type: NoteType::Canvas,
                        parent_id: None,
                        sort_order: None,
                        in_tree: None,
                        content: None,
                        markdown: None,
                        files: None,
                        announce: Some(false),
                        note: None,
                        channel: None,
                        issue: None,
                    },
                )
                .await
                .expect("create canvas note");
            let note_id = created.id.to_string();

            let mut presence_rx = note_mgr.subscribe_presence();
            note_mgr
                .update_presence(&NotePresenceUpdateRequest {
                    id: created.id.clone(),
                    presence: Some(NotePresence {
                        id: LOCAL_USER_PARTICIPANT.to_owned(),
                        name: "User".to_owned(),
                        color: Some("blue".to_owned()),
                        avatar: None,
                        kind: NotePresenceKind::Selection,
                        x: None,
                        y: None,
                        w: None,
                        h: None,
                        status: Some("Architecture Convergence Board".to_owned()),
                        node_id: Some("stk_seed".to_owned()),
                        offset: None,
                        end_offset: None,
                        selector: Some("stk_seed".to_owned()),
                        selected_ids: Some(vec!["stk_seed".to_owned()]),
                        guidance: None,
                        path: Some(BOARD_FILE_PATH.to_owned()),
                        viewport: Some(ViewportRect {
                            x: JsNumber(0.0),
                            y: JsNumber(0.0),
                            w: JsNumber(1280.0),
                            h: JsNumber(800.0),
                            zoom: Some(JsNumber(1.0)),
                        }),
                        session_id: None,
                        updated_at: 0,
                    }),
                    peer_id: None,
                })
                .await
                .expect("publish user board presence");

            let (resolved_id, resolved_title, selected) = wf.0.active_whiteboard().expect("active whiteboard from NotePresence");
            assert_eq!(resolved_id, note_id);
            assert_eq!(resolved_title, "Architecture Convergence Board");
            assert_eq!(selected, vec!["stk_seed".to_owned()]);

            // 3. Fast tools resolve the active whiteboard without explicit `noteId`, mutate the canvas,
            //    and emit `CanvasGuidance` (`focus` + `highlight`) onto the shared `NotePresence` bus.
            let sticky_out: Value = serde_json::from_str(
                &wf.0
                    .execute_fast_tool(
                        "whiteboard_add_sticky",
                        r#"{"category":"decision","title":"Eliminate mirror adapters"}"#,
                        CancellationToken::new(),
                    )
                    .await
                    .expect("whiteboard_add_sticky"),
            )
            .expect("json");
            let sticky_id = sticky_out["createdIds"][0].as_str().expect("created sticky id").to_owned();

            let snap_out: Value = serde_json::from_str(
                &wf.0
                    .execute_fast_tool("whiteboard_snapshot", r#"{"noteId":"current"}"#, CancellationToken::new())
                    .await
                    .expect("whiteboard_snapshot"),
            )
            .expect("json");
            assert_eq!(snap_out["noteId"], note_id);

            wf.0.execute_fast_tool(
                "whiteboard_focus",
                &json!({ "query": "Eliminate mirror" }).to_string(),
                CancellationToken::new(),
            )
            .await
            .expect("whiteboard_focus");

            wf.0.execute_fast_tool(
                "whiteboard_highlight",
                &json!({ "elementIds": [sticky_id], "dimOthers": true }).to_string(),
                CancellationToken::new(),
            )
            .await
            .expect("whiteboard_highlight");

            let mut saw_focus = false;
            let mut saw_highlight = false;
            while let Ok((ev_note_id, ev)) = presence_rx.try_recv() {
                if ev_note_id == note_id
                    && let NotePresenceEvent::Upsert { peer } = ev
                    && let Some(g) = peer.guidance
                {
                    match g.kind {
                        CanvasGuidanceKind::Focus if g.element_ids.contains(&sticky_id) => saw_focus = true,
                        CanvasGuidanceKind::Highlight if g.element_ids.contains(&sticky_id) && g.dim_others == Some(true) => {
                            saw_highlight = true;
                        }
                        _ => {}
                    }
                }
            }
            assert!(saw_focus, "whiteboard_focus must broadcast CanvasGuidanceKind::Focus over NotePresence");
            assert!(
                saw_highlight,
                "whiteboard_highlight must broadcast CanvasGuidanceKind::Highlight over NotePresence"
            );

            // 4. `<VoiceWorkflow as LiveVoicePort>::stop` resets `in_whiteboard_call` cleanly (regression fix),
            //    and clearing user `NotePresence` exits whiteboard scene resolution.
            wf.0.in_whiteboard_call.store(true, Ordering::Release);
            LiveVoicePort::stop(&*wf, "orchestrator");
            assert!(
                !wf.0.in_whiteboard_call.load(Ordering::Acquire),
                "LiveVoicePort::stop must reset in_whiteboard_call"
            );
            voice_port.stop("orchestrator");

            note_mgr
                .update_presence(&NotePresenceUpdateRequest {
                    id: created.id,
                    presence: None,
                    peer_id: Some(LOCAL_USER_PARTICIPANT.to_owned()),
                })
                .await
                .expect("clear user board presence");
            assert!(wf.0.active_whiteboard().is_none(), "clearing NotePresence must exit active whiteboard");

            app.close().await;
        });
    }
}
