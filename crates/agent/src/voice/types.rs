//! Typed domain models for [`super::VoiceAgent`] and [`super::VoiceLoop`].

use std::time::Duration;

use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use vibevalley_kit::sync::CancellationToken;
use vibevalley_realtime::moss::{Limit, SessionError};

/// Errors produced by [`super::VoiceAgent`] or [`super::VoiceLoop`].
#[derive(Debug, thiserror::Error)]
pub enum VoiceError {
    #[error("voice setup limit exceeded: {0}")]
    Setup(#[from] Limit),
    #[error("MOSS Live session error: {0}")]
    Session(#[from] SessionError),
    #[error("voice transport error: {0}")]
    Transport(String),
    #[error("voice session closed: {0}")]
    Closed(String),
    #[error("voice session cancelled")]
    Cancelled,
}

/// Latency & execution tier for a tool exposed to the live voice model.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum VoiceToolTier {
    /// Low-latency synchronous tool (e.g. workspace status, viewport snapshot, sticky note).
    /// Executes inline and returns the final result directly to MOSS Live.
    Fast,
    /// Heavy or long-running work (e.g. coding task, deep research, multi-step orchestration).
    /// Immediately returns a `dispatched` ack so audio never stalls, while running in the background.
    AsyncDispatch,
}

/// Specification of a tool registered on a MOSS Live voice session.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct VoiceToolSpec {
    pub name: String,
    pub description: String,
    pub parameters: serde_json::Value,
    pub tier: VoiceToolTier,
}

impl VoiceToolSpec {
    pub fn fast(name: impl Into<String>, description: impl Into<String>, parameters: serde_json::Value) -> Self {
        Self {
            name: name.into(),
            description: description.into(),
            parameters,
            tier: VoiceToolTier::Fast,
        }
    }

    pub fn async_dispatch(name: impl Into<String>, description: impl Into<String>, parameters: serde_json::Value) -> Self {
        Self {
            name: name.into(),
            description: description.into(),
            parameters,
            tier: VoiceToolTier::AsyncDispatch,
        }
    }
}

/// A tool call requested by MOSS Live and forwarded to [`super::VoiceToolHost`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct VoiceToolInvocation {
    pub call_id: String,
    pub name: String,
    pub arguments: String,
}

impl VoiceToolInvocation {
    pub fn parse_arguments<T: DeserializeOwned>(&self) -> Result<T, serde_json::Error> {
        serde_json::from_str(&self.arguments)
    }
}

/// Result of executing a [`VoiceToolTier::Fast`] tool.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct VoiceToolResult {
    pub output: String,
    pub is_error: bool,
}

impl VoiceToolResult {
    pub fn ok(output: impl Into<String>) -> Self {
        Self {
            output: output.into(),
            is_error: false,
        }
    }

    pub fn err(message: impl Into<String>) -> Self {
        Self {
            output: message.into(),
            is_error: true,
        }
    }
}

/// Metadata returned synchronously when a [`VoiceToolTier::AsyncDispatch`] job is accepted.
#[derive(Debug, Clone)]
pub struct DispatchedJob {
    pub job_id: String,
    pub summary: String,
    pub cancel: CancellationToken,
}

/// Asynchronous status events pushed from background workers into [`super::VoiceLoop`]
/// for proactive spoken reporting via MOSS Live `session.commentary.append`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum VoiceBackgroundEvent {
    WorkerStarted {
        job_id: String,
        tool_name: String,
        summary: String,
    },
    WorkerProgress {
        job_id: String,
        summary: String,
    },
    WorkerCompleted {
        job_id: String,
        summary: String,
        #[serde(default, skip_serializing_if = "Option::is_none")]
        output: Option<String>,
    },
    WorkerFailed {
        job_id: String,
        error: String,
    },
    WorkerAsking {
        job_id: String,
        question: String,
    },
}

impl VoiceBackgroundEvent {
    pub fn job_id(&self) -> &str {
        match self {
            Self::WorkerStarted { job_id, .. }
            | Self::WorkerProgress { job_id, .. }
            | Self::WorkerCompleted { job_id, .. }
            | Self::WorkerFailed { job_id, .. }
            | Self::WorkerAsking { job_id, .. } => job_id,
        }
    }

    pub fn is_terminal(&self) -> bool {
        matches!(self, Self::WorkerCompleted { .. } | Self::WorkerFailed { .. })
    }

    /// Formats a concise commentary string suitable for MOSS Live proactive spoken reporting.
    pub fn format_for_voice(&self) -> String {
        match self {
            Self::WorkerStarted { job_id, tool_name, summary } => {
                format!("[worker started] job={job_id} tool={tool_name}: {summary}")
            }
            Self::WorkerProgress { job_id, summary } => {
                format!("[worker progress] job={job_id}: {summary}")
            }
            Self::WorkerCompleted { job_id, summary, output } => match output {
                Some(out) if !out.trim().is_empty() => {
                    format!("[worker completed] job={job_id}: {summary}\n{out}")
                }
                _ => format!("[worker completed] job={job_id}: {summary}"),
            },
            Self::WorkerFailed { job_id, error } => {
                format!("[worker failed] job={job_id}: {error}")
            }
            Self::WorkerAsking { job_id, question } => {
                format!("[worker needs input] job={job_id}: {question}")
            }
        }
    }
}

/// Structured viewport & selection snapshot synced from an active Whiteboard Meeting session.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct VoiceViewportContext {
    pub note_id: String,
    pub title: String,
    #[serde(default)]
    pub selected_ids: Vec<String>,
    #[serde(default)]
    pub selected_labels: Vec<String>,
    pub viewport_x: Option<f64>,
    pub viewport_y: Option<f64>,
    pub viewport_w: Option<f64>,
    pub viewport_h: Option<f64>,
    pub zoom: Option<f64>,
    #[serde(default)]
    pub active_agents: Vec<String>,
}

impl VoiceViewportContext {
    /// Formats a concise human/model-readable viewport summary for MOSS Live commentary injection.
    pub fn format_for_voice(&self) -> String {
        let mut parts = vec![format!("Whiteboard: {} (noteId={})", self.title.trim(), self.note_id.trim())];
        if !self.selected_ids.is_empty() {
            if !self.selected_labels.is_empty() {
                parts.push(format!(
                    "Selected ({}): {}",
                    self.selected_ids.len(),
                    self.selected_labels.join(", ")
                ));
            } else {
                parts.push(format!(
                    "Selected ({}): {}",
                    self.selected_ids.len(),
                    self.selected_ids.join(", ")
                ));
            }
        }
        if let (Some(x), Some(y), Some(z)) = (self.viewport_x, self.viewport_y, self.zoom) {
            parts.push(format!("Viewport: x={x:.0}, y={y:.0}, zoom={z:.2}"));
        }
        if !self.active_agents.is_empty() {
            parts.push(format!("Active agents: {}", self.active_agents.join(", ")));
        }
        parts.join(" | ")
    }
}

/// Foreground control commands sent into a running [`super::VoiceLoop`].
#[derive(Debug, Clone)]
pub enum VoiceControl {
    /// Captured 16 kHz mono PCM16 microphone bytes to uplink to MOSS Live.
    PushMic(Vec<u8>),
    /// Mute/unmute microphone state.
    SetMic(bool),
    /// Playback head position reported by the audio renderer for accurate barge-in receipts.
    OnPlayed(Duration),
    /// Concise viewport/whiteboard context snapshot injected into the live session.
    UpdateViewport(String),
    /// Redirect a running background worker job with a new instruction.
    SteerJob { job_id: String, instruction: String },
    /// Cancel a running background worker job.
    CancelJob { job_id: String, reason: Option<String> },
    /// Gracefully shut down the voice loop and cancel any active background jobs.
    Shutdown,
}

impl VoiceControl {
    /// Converts a typed [`VoiceViewportContext`] into a [`VoiceControl::UpdateViewport`] command.
    pub fn from_viewport(ctx: &VoiceViewportContext) -> Self {
        Self::UpdateViewport(ctx.format_for_voice())
    }
}

/// Observable events emitted by [`super::VoiceLoop`] to host UI/audio players/tests.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum VoiceLoopEvent {
    Ready {
        session_id: String,
        output_pcm_rate: Option<u32>,
    },
    PlayAudio {
        audio: Vec<u8>,
        length: Duration,
    },
    /// Barge-in or server-requested audio cut: flush queued audio playback immediately.
    FlushAudio,
    InputTranscript {
        text: String,
        turn: Option<String>,
        is_final: bool,
    },
    OutputTranscript {
        text: String,
        is_final: bool,
    },
    FastToolCompleted {
        call_id: String,
        tool_name: String,
        is_error: bool,
    },
    AsyncJobDispatched {
        job_id: String,
        call_id: String,
        tool_name: String,
        summary: String,
    },
    BackgroundEventInjected {
        job_id: String,
        commentary: String,
    },
    JobSteered {
        job_id: String,
        instruction: String,
    },
    JobCancelled {
        job_id: String,
        reason: Option<String>,
    },
    Warning {
        code: String,
        message: String,
    },
    Closing {
        code: Option<String>,
        reason: Option<String>,
        reconnect: Option<bool>,
    },
}

/// Terminal summary returned when [`super::VoiceLoop::run`] finishes.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct VoiceLoopOutcome {
    pub session_id: Option<String>,
    pub reconnect: bool,
    pub reason: Option<String>,
}
