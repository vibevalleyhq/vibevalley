//! Typed domain models for MOSS Live voice tool execution and viewport sync.

use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use vibevalley_kit::sync::CancellationToken;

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

/// Asynchronous terminal events pushed from background workers into a MOSS Live session
/// for proactive spoken reporting via `session.commentary.append`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum VoiceBackgroundEvent {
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
