//! Server-side host adapter wiring [`vibevalley_agent::voice::VoiceAgent`] and
//! [`vibevalley_agent::orchestrator::LoopDispatcher`] to VibeValley's [`Orchestrator`],
//! `Runtime` (`SessionEngine`), and `Board`.

use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

use serde::Deserialize;
use serde_json::json;
use tokio::sync::mpsc;
use vibevalley_agent::orchestrator::{LoopDispatcher, TextLoop, TextLoopDispatchResult, TurnEnvelope};
use vibevalley_agent::voice::{
    DispatchedJob, VoiceAgent, VoiceAgentConfig, VoiceBackgroundEvent, VoiceToolHost, VoiceToolInvocation, VoiceToolResult, VoiceToolSpec,
    VoiceViewportContext,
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

/// Server-side [`VoiceToolHost`] connecting [`VoiceAgent`] to [`Orchestrator`], `Board`, `Whiteboard`, and `Runtime`.
pub struct VoiceAgentHost {
    orchestrator: Arc<Orchestrator>,
    jobs: Arc<Mutex<HashMap<String, ActiveVoiceJob>>>,
    viewport: Arc<Mutex<Option<VoiceViewportContext>>>,
}

impl VoiceAgentHost {
    pub fn new(orchestrator: Arc<Orchestrator>) -> Self {
        Self {
            orchestrator,
            jobs: Arc::new(Mutex::new(HashMap::new())),
            viewport: Arc::new(Mutex::new(None)),
        }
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
        if let Some(id) = explicit.map(str::trim).filter(|s| !s.is_empty()) {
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
                    let healths = self
                        .orchestrator
                        .issue
                        .repo_health_list(self.orchestrator.ctx.now())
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
                        agent: Some(CanvasAgentPresence {
                            id: Some(format!("voice:{DEFAULT_ORCHESTRATOR}")),
                            name: Some("MOSS Live".to_owned()),
                            avatar: None,
                            color: Some("water".to_owned()),
                            status: Some("贴便签…".to_owned()),
                        }),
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
                        agent: Some(CanvasAgentPresence {
                            id: Some(format!("voice:{DEFAULT_ORCHESTRATOR}")),
                            name: Some("MOSS Live".to_owned()),
                            avatar: None,
                            color: Some("water".to_owned()),
                            status: Some(status.to_owned()),
                        }),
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
                other => VoiceToolResult::err(format!("unsupported fast voice tool: {other}")),
            }
        })
    }

    fn dispatch_async<'a>(
        &'a self,
        call: VoiceToolInvocation,
        events: mpsc::Sender<VoiceBackgroundEvent>,
    ) -> BoxFuture<'a, Result<DispatchedJob, String>> {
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

                    let job_id = format!("voice-job-{}", uuid::Uuid::now_v7());
                    let cancel = CancellationToken::new();
                    self.jobs.lock().insert(
                        job_id.clone(),
                        ActiveVoiceJob {
                            cancel: cancel.clone(),
                        },
                    );

                    let orchestrator = self.orchestrator.clone();
                    let jobs_bg = self.jobs.clone();
                    let job_id_bg = job_id.clone();
                    let cancel_bg = cancel.clone();
                    let summary = vibevalley_core::text::clip(&question, 120);
                    let summary_bg = summary.clone();
                    let tool_name = call.name;

                    self.orchestrator.ctx.spawn("orchestrator.voice_job", async move {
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

                        let answer = tokio::select! {
                            biased;
                            _ = cancel_bg.cancelled() => return,
                            res = orchestrator.brief_wait(question, VOICE_BRIEF_WAIT) => res,
                        };

                        if cancel_bg.is_cancelled() {
                            return;
                        }

                        match answer {
                            Some(text) if !text.trim().is_empty() => {
                                let _ = events
                                    .send(VoiceBackgroundEvent::WorkerCompleted {
                                        job_id: job_id_bg,
                                        summary: summary_bg,
                                        output: Some(text),
                                    })
                                    .await;
                            }
                            Some(_) => {
                                let _ = events
                                    .send(VoiceBackgroundEvent::WorkerCompleted {
                                        job_id: job_id_bg,
                                        summary: summary_bg,
                                        output: None,
                                    })
                                    .await;
                            }
                            None => {
                                let _ = events
                                    .send(VoiceBackgroundEvent::WorkerFailed {
                                        job_id: job_id_bg,
                                        error: "orchestrator did not return a reply in time".into(),
                                    })
                                    .await;
                            }
                        }
                    });

                    Ok(DispatchedJob {
                        job_id,
                        summary,
                        cancel,
                    })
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

                    let job_id = format!("voice-wb-{}", uuid::Uuid::now_v7());
                    let cancel = CancellationToken::new();
                    self.jobs.lock().insert(
                        job_id.clone(),
                        ActiveVoiceJob {
                            cancel: cancel.clone(),
                        },
                    );

                    let orchestrator = self.orchestrator.clone();
                    let jobs_bg = self.jobs.clone();
                    let job_id_bg = job_id.clone();
                    let cancel_bg = cancel.clone();
                    let summary = vibevalley_core::text::clip(&format!("[{agent_label}] {frame_title}: {task}"), 120);
                    let summary_bg = summary.clone();
                    let tool_name = call.name;

                    self.orchestrator.ctx.spawn("orchestrator.voice_whiteboard_job", async move {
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

                        let answer = tokio::select! {
                            biased;
                            _ = cancel_bg.cancelled() => return,
                            res = orchestrator.brief_wait(prompt, VOICE_BRIEF_WAIT) => res,
                        };

                        if cancel_bg.is_cancelled() {
                            return;
                        }

                        match answer {
                            Some(text) if !text.trim().is_empty() => {
                                let _ = events
                                    .send(VoiceBackgroundEvent::WorkerCompleted {
                                        job_id: job_id_bg,
                                        summary: summary_bg,
                                        output: Some(text),
                                    })
                                    .await;
                            }
                            Some(_) => {
                                let _ = events
                                    .send(VoiceBackgroundEvent::WorkerCompleted {
                                        job_id: job_id_bg,
                                        summary: summary_bg,
                                        output: Some(format!("Updated frame `{}` ({})", frame.title, frame.frame_id)),
                                    })
                                    .await;
                            }
                            None => {
                                let _ = events
                                    .send(VoiceBackgroundEvent::WorkerFailed {
                                        job_id: job_id_bg,
                                        error: "whiteboard agent task timed out".into(),
                                    })
                                    .await;
                            }
                        }
                    });

                    Ok(DispatchedJob {
                        job_id,
                        summary,
                        cancel,
                    })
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
