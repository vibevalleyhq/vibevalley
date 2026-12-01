#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

use super::*;
use crate::wire::JsNumber;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub enum SessionAction {
    #[serde(rename = "run_command")]
    RunCommand,
    #[serde(rename = "read_file")]
    ReadFile,
    #[serde(rename = "edit_file")]
    EditFile,
    #[serde(rename = "search")]
    Search,
    #[serde(rename = "web")]
    Web,
    #[serde(rename = "mcp")]
    Mcp,
    #[serde(rename = "wait")]
    Wait,
    #[serde(rename = "other")]
    Other,
    #[serde(rename = "thinking")]
    Thinking,
    #[serde(rename = "speaking_text")]
    SpeakingText,
    #[serde(rename = "none")]
    None,
}

impl SessionAction {
    pub const ALL: [SessionAction; 11] = [
        SessionAction::RunCommand,
        SessionAction::ReadFile,
        SessionAction::EditFile,
        SessionAction::Search,
        SessionAction::Web,
        SessionAction::Mcp,
        SessionAction::Wait,
        SessionAction::Other,
        SessionAction::Thinking,
        SessionAction::SpeakingText,
        SessionAction::None,
    ];

    /// The string on the wire.
    pub fn as_str(self) -> &'static str {
        match self {
            SessionAction::RunCommand => "run_command",
            SessionAction::ReadFile => "read_file",
            SessionAction::EditFile => "edit_file",
            SessionAction::Search => "search",
            SessionAction::Web => "web",
            SessionAction::Mcp => "mcp",
            SessionAction::Wait => "wait",
            SessionAction::Other => "other",
            SessionAction::Thinking => "thinking",
            SessionAction::SpeakingText => "speaking_text",
            SessionAction::None => "none",
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Doing {
    pub action: SessionAction,
    pub label: String,
}

/// A Doing as the frame tells it: its action in the user's words.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct DoingView {
    pub action: SessionAction,
    pub label: String,
    pub action_text: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct PhaseWorking {
    pub since: i64,
    pub quiet_since: Option<i64>,
    pub retry: Option<Retry>,
    pub doing: Doing,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct PhaseWorkingView {
    pub since: i64,
    pub quiet_since: Option<i64>,
    pub retry: Option<Retry>,
    pub doing: DoingView,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct PhaseDone {}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct PhaseFailed {}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct PhaseResting {}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub enum SessionClose {
    #[serde(rename = "merged")]
    Merged,
    #[serde(rename = "completed")]
    Completed,
    #[serde(rename = "dismissed")]
    Dismissed,
    #[serde(rename = "lost")]
    Lost,
}

impl SessionClose {
    pub const ALL: [SessionClose; 4] = [SessionClose::Merged, SessionClose::Completed, SessionClose::Dismissed, SessionClose::Lost];

    /// The string on the wire.
    pub fn as_str(self) -> &'static str {
        match self {
            SessionClose::Merged => "merged",
            SessionClose::Completed => "completed",
            SessionClose::Dismissed => "dismissed",
            SessionClose::Lost => "lost",
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct PhaseClosed {
    pub at: i64,
    pub closed: SessionClose,
}

/// Told apart by `_tag`.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "_tag")]
pub enum Phase {
    #[serde(rename = "working")]
    Working(PhaseWorking),
    #[serde(rename = "done")]
    Done(PhaseDone),
    #[serde(rename = "failed")]
    Failed(PhaseFailed),
    #[serde(rename = "resting")]
    Resting(PhaseResting),
    #[serde(rename = "closed")]
    Closed(PhaseClosed),
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "_tag")]
pub enum PhaseView {
    #[serde(rename = "working")]
    Working(PhaseWorkingView),
    #[serde(rename = "done")]
    Done(PhaseDone),
    #[serde(rename = "failed")]
    Failed(PhaseFailed),
    #[serde(rename = "resting")]
    Resting(PhaseResting),
    #[serde(rename = "closed")]
    Closed(PhaseClosed),
}

/// What an answer issue concludes, as its helper hands it back.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueAnswer {
    pub conclusion: String,
    pub evidence: Vec<String>,
    pub unsure: Vec<String>,
    pub next: Vec<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LastRun {
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<bool>", optional))]
    pub needs_reconciliation: bool,
    pub outcome: Outcome,
    pub summary: String,
    pub at: i64,
    pub spent: Option<Spent>,
    /// The conclusion it handed back in the block an answer issue asks for, when one could be read.
    pub answer: Option<IssueAnswer>,
    #[serde(default)]
    pub fix: Option<Missing>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub enum ToolConnectionStatus {
    #[serde(rename = "unknown")]
    Unknown,
    #[serde(rename = "starting")]
    Starting,
    #[serde(rename = "ready")]
    Ready,
    #[serde(rename = "failed")]
    Failed,
    #[serde(rename = "cancelled")]
    Cancelled,
}

impl ToolConnectionStatus {
    pub const ALL: [ToolConnectionStatus; 5] = [
        ToolConnectionStatus::Unknown,
        ToolConnectionStatus::Starting,
        ToolConnectionStatus::Ready,
        ToolConnectionStatus::Failed,
        ToolConnectionStatus::Cancelled,
    ];

    /// The string on the wire.
    pub fn as_str(self) -> &'static str {
        match self {
            ToolConnectionStatus::Unknown => "unknown",
            ToolConnectionStatus::Starting => "starting",
            ToolConnectionStatus::Ready => "ready",
            ToolConnectionStatus::Failed => "failed",
            ToolConnectionStatus::Cancelled => "cancelled",
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ToolConnection {
    pub server: String,
    pub status: ToolConnectionStatus,
    pub reason: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub enum SubagentStatus {
    PendingInit,
    Running,
    Interrupted,
    Completed,
    Errored,
    Shutdown,
    NotFound,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub enum SubagentStepStatus {
    Pending,
    InProgress,
    Completed,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub struct SubagentStep {
    pub step: String,
    pub status: SubagentStepStatus,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SubagentThread {
    pub thread_id: String,
    pub agent_name: Option<String>,
    pub parent_thread_id: Option<String>,
    pub turn_id: Option<String>,
    pub steps: Option<Vec<SubagentStep>>,
    pub task: Option<String>,
    pub status: Option<SubagentStatus>,
    pub last_activity: Option<String>,
    pub last_action: Option<ToolAction>,
    pub updated_at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SubagentWait {
    pub thread_id: String,
    pub call_id: String,
    pub targets: Vec<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionSubagents {
    pub run: String,
    pub root_thread_id: String,
    pub disconnected_at: Option<i64>,
    pub threads: Vec<SubagentThread>,
    pub waits: Vec<SubagentWait>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub enum SessionController {
    User,
    IssueBoard,
    Channel,
    Daemon,
}

impl SessionController {
    pub const ALL: [SessionController; 4] = [
        SessionController::User,
        SessionController::IssueBoard,
        SessionController::Channel,
        SessionController::Daemon,
    ];

    /// The string on the wire.
    pub fn as_str(self) -> &'static str {
        match self {
            SessionController::User => "user",
            SessionController::IssueBoard => "issueBoard",
            SessionController::Channel => "channel",
            SessionController::Daemon => "daemon",
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum ExecutionPolicy {
    #[serde(rename_all = "camelCase")]
    DirectCwd {
        repo: Option<String>,
        permission_mode: SessionPermissionMode,
    },
    SandboxDir,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum ContextRef {
    #[serde(rename_all = "camelCase")]
    Channel { id: String },
    #[serde(rename_all = "camelCase")]
    Note {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
        id: NoteId,
    },
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Session {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub id: SessionId,
    pub controller: SessionController,
    pub role: Option<AgentRole>,
    pub name: String,
    pub profile: Option<String>,
    pub runtime: String,
    pub brief: String,
    pub cwd: Option<String>,
    pub policy: ExecutionPolicy,
    pub bindings: Vec<ContextRef>,
    pub hired_at: i64,
    pub runs: i64,
    pub last_run: Option<LastRun>,
    pub spent: Option<Spent>,
    pub subagents: Option<SessionSubagents>,
    pub tool_connections: Option<Vec<ToolConnection>>,
    pub telemetry: Option<SessionTelemetry>,
    /// The machine it works on; none for an agent hosted in the server's process.
    pub machine: Option<String>,
    pub phase: Phase,
}

/// reduce never sees these: the words are the frame's (projection/frame.ts).
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionView {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub id: SessionId,
    pub controller: SessionController,
    pub role: Option<AgentRole>,
    pub name: String,
    pub profile: Option<String>,
    pub runtime: String,
    pub brief: String,
    pub cwd: Option<String>,
    pub policy: ExecutionPolicy,
    pub bindings: Vec<ContextRef>,
    pub hired_at: i64,
    pub runs: i64,
    pub last_run: Option<LastRun>,
    pub spent: Option<Spent>,
    pub subagents: Option<SessionSubagents>,
    pub tool_connections: Option<Vec<ToolConnection>>,
    pub telemetry: Option<SessionTelemetry>,
    pub machine: Option<String>,
    pub phase: PhaseView,
    pub phase_text: String,
    /// The issue it executes, if any.
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::IssueId>"))]
    pub issue: Option<IssueId>,
    /// The channel it is bound to, if any.
    pub channel: Option<String>,
    /// The repository it works in, if any.
    pub repo: Option<String>,
    /// The orchestrator a place keeps (a daemon in the orchestrator role).
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<bool>", optional))]
    pub orchestrator: bool,
    /// A session the user started on their own, bound to nothing.
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<bool>", optional))]
    pub free_user: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub enum SessionEventType {
    #[serde(rename = "run/start")]
    RunStart,
    #[serde(rename = "user/message")]
    UserMessage,
    #[serde(rename = "memory/recalled")]
    MemoryRecalled,
    #[serde(rename = "assistant/thinking")]
    AssistantThinking,
    #[serde(rename = "assistant/message")]
    AssistantMessage,
    #[serde(rename = "tool/call")]
    ToolCall,
    #[serde(rename = "tool/result")]
    ToolResult,
    #[serde(rename = "permission/request")]
    PermissionRequest,
    #[serde(rename = "permission/resolved")]
    PermissionResolved,
    #[serde(rename = "interaction/request")]
    InteractionRequest,
    #[serde(rename = "interaction/resolved")]
    InteractionResolved,
    #[serde(rename = "llm/retry")]
    LlmRetry,
    #[serde(rename = "llm/usage")]
    LlmUsage,
    #[serde(rename = "run/error")]
    RunError,
    #[serde(rename = "run/end")]
    RunEnd,
    /// The runtime summarized the conversation to free context; `text` says how much.
    #[serde(rename = "context/compacted")]
    ContextCompacted,
    /// A hook the runtime ran blocked the agent (`ok: false`) or failed without blocking; `tool` names the hook, `text` what it said.
    #[serde(rename = "hook/notice")]
    HookNotice,
}

impl SessionEventType {
    pub const ALL: [SessionEventType; 17] = [
        SessionEventType::RunStart,
        SessionEventType::UserMessage,
        SessionEventType::MemoryRecalled,
        SessionEventType::AssistantThinking,
        SessionEventType::AssistantMessage,
        SessionEventType::ToolCall,
        SessionEventType::ToolResult,
        SessionEventType::PermissionRequest,
        SessionEventType::PermissionResolved,
        SessionEventType::InteractionRequest,
        SessionEventType::InteractionResolved,
        SessionEventType::LlmRetry,
        SessionEventType::LlmUsage,
        SessionEventType::RunError,
        SessionEventType::RunEnd,
        SessionEventType::ContextCompacted,
        SessionEventType::HookNotice,
    ];

    /// The string on the wire.
    pub fn as_str(self) -> &'static str {
        match self {
            SessionEventType::RunStart => "run/start",
            SessionEventType::UserMessage => "user/message",
            SessionEventType::MemoryRecalled => "memory/recalled",
            SessionEventType::AssistantThinking => "assistant/thinking",
            SessionEventType::AssistantMessage => "assistant/message",
            SessionEventType::ToolCall => "tool/call",
            SessionEventType::ToolResult => "tool/result",
            SessionEventType::PermissionRequest => "permission/request",
            SessionEventType::PermissionResolved => "permission/resolved",
            SessionEventType::InteractionRequest => "interaction/request",
            SessionEventType::InteractionResolved => "interaction/resolved",
            SessionEventType::LlmRetry => "llm/retry",
            SessionEventType::LlmUsage => "llm/usage",
            SessionEventType::RunError => "run/error",
            SessionEventType::RunEnd => "run/end",
            SessionEventType::ContextCompacted => "context/compacted",
            SessionEventType::HookNotice => "hook/notice",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub enum ToolAction {
    #[serde(rename = "run_command")]
    RunCommand,
    #[serde(rename = "read_file")]
    ReadFile,
    #[serde(rename = "edit_file")]
    EditFile,
    #[serde(rename = "search")]
    Search,
    #[serde(rename = "web")]
    Web,
    #[serde(rename = "mcp")]
    Mcp,
    #[serde(rename = "wait")]
    Wait,
    #[serde(rename = "other")]
    Other,
}

impl ToolAction {
    pub const ALL: [ToolAction; 8] = [
        ToolAction::RunCommand,
        ToolAction::ReadFile,
        ToolAction::EditFile,
        ToolAction::Search,
        ToolAction::Web,
        ToolAction::Mcp,
        ToolAction::Wait,
        ToolAction::Other,
    ];

    /// The string on the wire.
    pub fn as_str(self) -> &'static str {
        match self {
            ToolAction::RunCommand => "run_command",
            ToolAction::ReadFile => "read_file",
            ToolAction::EditFile => "edit_file",
            ToolAction::Search => "search",
            ToolAction::Web => "web",
            ToolAction::Mcp => "mcp",
            ToolAction::Wait => "wait",
            ToolAction::Other => "other",
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct EventTokens {
    pub input: i64,
    pub cache_read: i64,
    pub output: i64,
    pub cache_write: Option<i64>,
    pub reasoning: Option<i64>,
    pub context_used: Option<i64>,
    pub context_window: Option<i64>,
    /// What the turn cost, in millionths of a US dollar, when the runtime says.
    pub cost_micros: Option<i64>,
}

/// Aggregated token usage, context saturation, and retry/error counts for a session.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionTelemetry {
    pub input_tokens: i64,
    pub cache_read_tokens: i64,
    pub output_tokens: i64,
    pub cache_write_tokens: Option<i64>,
    pub reasoning_tokens: Option<i64>,
    pub context_used: Option<i64>,
    pub context_window: Option<i64>,
    pub llm_retries: i64,
    pub run_errors: i64,
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub enum SessionPermissionMode {
    #[default]
    Ask,
    AcceptEdits,
    Bypass,
    ReadOnly,
    /// Read-only until the agent proposes a plan and the user approves it
    /// (`SessionPermissionRequest::plan`); then the mode before it.
    Plan,
}

impl SessionPermissionMode {
    pub const ALL: [SessionPermissionMode; 5] = [
        SessionPermissionMode::Ask,
        SessionPermissionMode::AcceptEdits,
        SessionPermissionMode::Bypass,
        SessionPermissionMode::ReadOnly,
        SessionPermissionMode::Plan,
    ];

    pub fn as_str(self) -> &'static str {
        match self {
            SessionPermissionMode::Ask => "ask",
            SessionPermissionMode::AcceptEdits => "acceptEdits",
            SessionPermissionMode::Bypass => "bypass",
            SessionPermissionMode::ReadOnly => "readOnly",
            SessionPermissionMode::Plan => "plan",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub enum SessionPermissionDecision {
    AllowOnce,
    AllowAlways,
    Deny,
}

impl SessionPermissionDecision {
    pub const ALL: [SessionPermissionDecision; 3] = [
        SessionPermissionDecision::AllowOnce,
        SessionPermissionDecision::AllowAlways,
        SessionPermissionDecision::Deny,
    ];

    pub fn as_str(self) -> &'static str {
        match self {
            SessionPermissionDecision::AllowOnce => "allowOnce",
            SessionPermissionDecision::AllowAlways => "allowAlways",
            SessionPermissionDecision::Deny => "deny",
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionPermissionRequest {
    pub request_id: String,
    pub tool: String,
    pub summary: String,
    pub input: Option<String>,
    /// A proposed plan (Markdown): allowing approves it and leaves plan mode,
    /// denying with a message keeps planning. Never allowed automatically.
    pub plan: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionInteractionOption {
    pub id: String,
    pub label: String,
    pub description: Option<String>,
    pub warning: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionInteractionRequest {
    pub request_id: String,
    pub question: String,
    pub options: Vec<SessionInteractionOption>,
    pub allow_custom: bool,
    /// A short label for the question ("Color").
    pub header: Option<String>,
    /// Answered with several `optionIds`.
    #[serde(default)]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<bool>", optional))]
    pub multi_select: bool,
}

/// A command the session takes as `/name` (the runtime's built-ins, skills and custom commands).
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionSlashCommand {
    pub name: String,
    pub description: Option<String>,
    pub argument_hint: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionInteractionResolution {
    pub request_id: String,
    pub accepted: bool,
    pub choice: Option<String>,
}

/// Tagged payload of a [`SessionEvent`], carrying only the fields that belong to each event kind.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "type", rename_all_fields = "camelCase")]
pub enum SessionEventKind {
    #[serde(rename = "run/start")]
    RunStart {
        #[serde(default)]
        text: String,
    },
    #[serde(rename = "user/message")]
    UserMessage {
        #[serde(default)]
        text: String,
        /// Attachment ids of the images pasted into the message.
        attachments: Option<Vec<String>>,
        /// The key the client sent it with (`SessionSendInput.send_key`), so the client can tell its own echo apart.
        send_key: Option<String>,
    },
    #[serde(rename = "memory/recalled")]
    MemoryRecalled {
        #[serde(default)]
        text: String,
    },
    #[serde(rename = "assistant/thinking")]
    AssistantThinking {
        #[serde(default)]
        text: String,
    },
    #[serde(rename = "assistant/message")]
    AssistantMessage {
        #[serde(default)]
        text: String,
    },
    #[serde(rename = "tool/call")]
    ToolCall {
        #[serde(default)]
        text: String,
        action: Option<ToolAction>,
        action_text: Option<String>,
        tool: Option<String>,
        input: Option<String>,
        /// Folded from the matching `tool/result` step by trajectory/watch projection.
        output: Option<String>,
        /// Folded from the matching `tool/result` step by trajectory/watch projection.
        ok: Option<bool>,
        /// Folded from the matching `tool/result` step by trajectory/watch projection.
        attachments: Option<Vec<String>>,
        connection: Option<ToolConnection>,
    },
    #[serde(rename = "tool/result")]
    ToolResult {
        call: Option<i64>,
        #[serde(default)]
        text: String,
        output: Option<String>,
        ok: Option<bool>,
        /// Attachment ids of the images returned by the tool.
        attachments: Option<Vec<String>>,
    },
    #[serde(rename = "permission/request")]
    PermissionRequest {
        #[serde(default)]
        text: String,
        tool: Option<String>,
        input: Option<String>,
        permission: Option<SessionPermissionRequest>,
    },
    #[serde(rename = "permission/resolved")]
    PermissionResolved {
        #[serde(default)]
        text: String,
        ok: Option<bool>,
        permission: Option<SessionPermissionRequest>,
    },
    #[serde(rename = "interaction/request")]
    InteractionRequest {
        #[serde(default)]
        text: String,
        interaction: Option<SessionInteractionRequest>,
    },
    #[serde(rename = "interaction/resolved")]
    InteractionResolved {
        #[serde(default)]
        text: String,
        ok: Option<bool>,
        interaction_resolution: Option<SessionInteractionResolution>,
    },
    #[serde(rename = "llm/retry")]
    LlmRetry {
        #[serde(default)]
        text: String,
    },
    #[serde(rename = "llm/usage")]
    LlmUsage {
        #[serde(default)]
        text: String,
        tokens: Option<EventTokens>,
    },
    #[serde(rename = "run/error")]
    RunError {
        #[serde(default)]
        text: String,
        connection: Option<ToolConnection>,
        /// Settings fix target when this step reports a known configuration gap (such as a missing API key).
        #[serde(default)]
        fix: Option<Missing>,
    },
    #[serde(rename = "run/end")]
    RunEnd {
        /// Structured run outcome (`done`, `failed`, `interrupted`, etc.) instead of encoding failure in `text`.
        outcome: Option<Outcome>,
        #[serde(default)]
        text: String,
    },
    #[serde(rename = "context/compacted")]
    ContextCompacted {
        #[serde(default)]
        text: String,
        tokens: Option<EventTokens>,
    },
    #[serde(rename = "hook/notice")]
    HookNotice {
        #[serde(default)]
        text: String,
        tool: Option<String>,
        ok: Option<bool>,
    },
}

impl SessionEventKind {
    pub fn from_type_and_text(r#type: SessionEventType, text: String) -> Self {
        match r#type {
            SessionEventType::RunStart => Self::RunStart { text },
            SessionEventType::UserMessage => Self::UserMessage {
                text,
                attachments: None,
                send_key: None,
            },
            SessionEventType::MemoryRecalled => Self::MemoryRecalled { text },
            SessionEventType::AssistantThinking => Self::AssistantThinking { text },
            SessionEventType::AssistantMessage => Self::AssistantMessage { text },
            SessionEventType::ToolCall => Self::ToolCall {
                text,
                action: None,
                action_text: None,
                tool: None,
                input: None,
                output: None,
                ok: None,
                attachments: None,
                connection: None,
            },
            SessionEventType::ToolResult => Self::ToolResult {
                call: None,
                text,
                output: None,
                ok: None,
                attachments: None,
            },
            SessionEventType::PermissionRequest => Self::PermissionRequest {
                text,
                tool: None,
                input: None,
                permission: None,
            },
            SessionEventType::PermissionResolved => Self::PermissionResolved {
                text,
                ok: None,
                permission: None,
            },
            SessionEventType::InteractionRequest => Self::InteractionRequest { text, interaction: None },
            SessionEventType::InteractionResolved => Self::InteractionResolved {
                text,
                ok: None,
                interaction_resolution: None,
            },
            SessionEventType::LlmRetry => Self::LlmRetry { text },
            SessionEventType::LlmUsage => Self::LlmUsage { text, tokens: None },
            SessionEventType::RunError => Self::RunError {
                text,
                connection: None,
                fix: None,
            },
            SessionEventType::RunEnd => {
                let outcome = match text.as_str() {
                    "completed" => Some(Outcome::Completed),
                    "failed" => Some(Outcome::Failed),
                    "interrupted" => Some(Outcome::Interrupted),
                    _ => None,
                };
                Self::RunEnd { outcome, text }
            }
            SessionEventType::ContextCompacted => Self::ContextCompacted { text, tokens: None },
            SessionEventType::HookNotice => Self::HookNotice { text, tool: None, ok: None },
        }
    }

    pub fn event_type(&self) -> SessionEventType {
        match self {
            Self::RunStart { .. } => SessionEventType::RunStart,
            Self::UserMessage { .. } => SessionEventType::UserMessage,
            Self::MemoryRecalled { .. } => SessionEventType::MemoryRecalled,
            Self::AssistantThinking { .. } => SessionEventType::AssistantThinking,
            Self::AssistantMessage { .. } => SessionEventType::AssistantMessage,
            Self::ToolCall { .. } => SessionEventType::ToolCall,
            Self::ToolResult { .. } => SessionEventType::ToolResult,
            Self::PermissionRequest { .. } => SessionEventType::PermissionRequest,
            Self::PermissionResolved { .. } => SessionEventType::PermissionResolved,
            Self::InteractionRequest { .. } => SessionEventType::InteractionRequest,
            Self::InteractionResolved { .. } => SessionEventType::InteractionResolved,
            Self::LlmRetry { .. } => SessionEventType::LlmRetry,
            Self::LlmUsage { .. } => SessionEventType::LlmUsage,
            Self::RunError { .. } => SessionEventType::RunError,
            Self::RunEnd { .. } => SessionEventType::RunEnd,
            Self::ContextCompacted { .. } => SessionEventType::ContextCompacted,
            Self::HookNotice { .. } => SessionEventType::HookNotice,
        }
    }

    /// Returns `true` when this event reports a run error or failed run end.
    pub fn is_failure(&self) -> bool {
        matches!(
            self,
            Self::RunError { .. }
                | Self::RunEnd {
                    outcome: Some(Outcome::Failed),
                    ..
                }
        )
    }

    pub fn text(&self) -> &str {
        match self {
            Self::RunStart { text }
            | Self::UserMessage { text, .. }
            | Self::MemoryRecalled { text }
            | Self::AssistantThinking { text }
            | Self::AssistantMessage { text }
            | Self::ToolCall { text, .. }
            | Self::ToolResult { text, .. }
            | Self::PermissionRequest { text, .. }
            | Self::PermissionResolved { text, .. }
            | Self::InteractionRequest { text, .. }
            | Self::InteractionResolved { text, .. }
            | Self::LlmRetry { text }
            | Self::LlmUsage { text, .. }
            | Self::RunError { text, .. }
            | Self::RunEnd { text, .. }
            | Self::ContextCompacted { text, .. }
            | Self::HookNotice { text, .. } => text,
        }
    }

    pub fn text_mut(&mut self) -> &mut String {
        match self {
            Self::RunStart { text }
            | Self::UserMessage { text, .. }
            | Self::MemoryRecalled { text }
            | Self::AssistantThinking { text }
            | Self::AssistantMessage { text }
            | Self::ToolCall { text, .. }
            | Self::ToolResult { text, .. }
            | Self::PermissionRequest { text, .. }
            | Self::PermissionResolved { text, .. }
            | Self::InteractionRequest { text, .. }
            | Self::InteractionResolved { text, .. }
            | Self::LlmRetry { text }
            | Self::LlmUsage { text, .. }
            | Self::RunError { text, .. }
            | Self::RunEnd { text, .. }
            | Self::ContextCompacted { text, .. }
            | Self::HookNotice { text, .. } => text,
        }
    }

    /// Concise failure or event summary without inspecting raw text tags.
    pub fn summary(&self) -> &str {
        match self {
            Self::RunError { text, .. } if text.trim().is_empty() => "run/error",
            Self::RunEnd {
                outcome: Some(Outcome::Failed),
                ..
            } => "run/end: failed",
            _ => self.text(),
        }
    }

    /// Applies `f` to every user/tool-originated text field carried by this variant.
    pub fn redact_strings(&mut self, mut f: impl FnMut(String) -> String) {
        let t = self.text_mut();
        *t = f(std::mem::take(t));
        match self {
            Self::ToolCall { input, output, .. } => {
                if let Some(v) = input.take() {
                    *input = Some(f(v));
                }
                if let Some(v) = output.take() {
                    *output = Some(f(v));
                }
            }
            Self::ToolResult { output, .. } => {
                if let Some(v) = output.take() {
                    *output = Some(f(v));
                }
            }
            Self::PermissionRequest { input, permission, .. } => {
                if let Some(v) = input.take() {
                    *input = Some(f(v));
                }
                if let Some(perm) = permission {
                    perm.summary = f(std::mem::take(&mut perm.summary));
                    if let Some(v) = perm.input.take() {
                        perm.input = Some(f(v));
                    }
                }
            }
            Self::PermissionResolved { permission, .. } => {
                if let Some(perm) = permission {
                    perm.summary = f(std::mem::take(&mut perm.summary));
                    if let Some(v) = perm.input.take() {
                        perm.input = Some(f(v));
                    }
                }
            }
            Self::InteractionRequest { interaction, .. } => {
                if let Some(inter) = interaction {
                    inter.question = f(std::mem::take(&mut inter.question));
                    for opt in &mut inter.options {
                        opt.label = f(std::mem::take(&mut opt.label));
                        if let Some(desc) = opt.description.take() {
                            opt.description = Some(f(desc));
                        }
                    }
                }
            }
            Self::InteractionResolved { interaction_resolution, .. } => {
                if let Some(res) = interaction_resolution
                    && let Some(choice) = res.choice.take()
                {
                    res.choice = Some(f(choice));
                }
            }
            Self::RunStart { .. }
            | Self::UserMessage { .. }
            | Self::MemoryRecalled { .. }
            | Self::AssistantThinking { .. }
            | Self::AssistantMessage { .. }
            | Self::LlmRetry { .. }
            | Self::LlmUsage { .. }
            | Self::RunError { .. }
            | Self::RunEnd { .. }
            | Self::ContextCompacted { .. }
            | Self::HookNotice { .. } => {}
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionEvent {
    pub seq: i64,
    /// Increases when this step's streaming text or input changes; independent of transport delivery order.
    pub revision: i64,
    pub time: i64,
    pub run: Option<String>,
    pub under: Option<i64>,
    pub thread_id: Option<String>,
    #[serde(flatten)]
    pub kind: SessionEventKind,
}

impl SessionEvent {
    pub fn new(seq: i64, revision: i64, time: i64, kind: SessionEventKind) -> Self {
        Self {
            seq,
            revision,
            time,
            run: None,
            under: None,
            thread_id: None,
            kind,
        }
    }

    pub fn of(kind: SessionEventKind) -> Self {
        Self::new(0, 0, 0, kind)
    }

    pub fn event_type(&self) -> SessionEventType {
        self.kind.event_type()
    }

    pub fn is_failure(&self) -> bool {
        self.kind.is_failure()
    }

    pub fn text(&self) -> &str {
        self.kind.text()
    }

    pub fn text_mut(&mut self) -> &mut String {
        self.kind.text_mut()
    }

    pub fn summary(&self) -> &str {
        self.kind.summary()
    }

    pub fn call(&self) -> Option<i64> {
        match &self.kind {
            SessionEventKind::ToolResult { call, .. } => *call,
            _ => None,
        }
    }

    pub fn action(&self) -> Option<ToolAction> {
        match &self.kind {
            SessionEventKind::ToolCall { action, .. } => *action,
            _ => None,
        }
    }

    pub fn action_text(&self) -> Option<&str> {
        match &self.kind {
            SessionEventKind::ToolCall { action_text, .. } => action_text.as_deref(),
            _ => None,
        }
    }

    pub fn tool(&self) -> Option<&str> {
        match &self.kind {
            SessionEventKind::ToolCall { tool, .. } | SessionEventKind::PermissionRequest { tool, .. } | SessionEventKind::HookNotice { tool, .. } => {
                tool.as_deref()
            }
            _ => None,
        }
    }

    pub fn input(&self) -> Option<&str> {
        match &self.kind {
            SessionEventKind::ToolCall { input, .. } | SessionEventKind::PermissionRequest { input, .. } => input.as_deref(),
            _ => None,
        }
    }

    pub fn output(&self) -> Option<&str> {
        match &self.kind {
            SessionEventKind::ToolCall { output, .. } | SessionEventKind::ToolResult { output, .. } => output.as_deref(),
            _ => None,
        }
    }

    pub fn ok(&self) -> Option<bool> {
        match &self.kind {
            SessionEventKind::ToolCall { ok, .. }
            | SessionEventKind::ToolResult { ok, .. }
            | SessionEventKind::PermissionResolved { ok, .. }
            | SessionEventKind::InteractionResolved { ok, .. }
            | SessionEventKind::HookNotice { ok, .. } => *ok,
            _ => None,
        }
    }

    pub fn tokens(&self) -> Option<&EventTokens> {
        match &self.kind {
            SessionEventKind::LlmUsage { tokens, .. } | SessionEventKind::ContextCompacted { tokens, .. } => tokens.as_ref(),
            _ => None,
        }
    }

    pub fn connection(&self) -> Option<&ToolConnection> {
        match &self.kind {
            SessionEventKind::ToolCall { connection, .. } | SessionEventKind::RunError { connection, .. } => connection.as_ref(),
            _ => None,
        }
    }

    pub fn permission(&self) -> Option<&SessionPermissionRequest> {
        match &self.kind {
            SessionEventKind::PermissionRequest { permission, .. } | SessionEventKind::PermissionResolved { permission, .. } => permission.as_ref(),
            _ => None,
        }
    }

    pub fn interaction(&self) -> Option<&SessionInteractionRequest> {
        match &self.kind {
            SessionEventKind::InteractionRequest { interaction, .. } => interaction.as_ref(),
            _ => None,
        }
    }

    pub fn interaction_resolution(&self) -> Option<&SessionInteractionResolution> {
        match &self.kind {
            SessionEventKind::InteractionResolved { interaction_resolution, .. } => interaction_resolution.as_ref(),
            _ => None,
        }
    }

    pub fn attachments(&self) -> Option<&[String]> {
        match &self.kind {
            SessionEventKind::UserMessage { attachments, .. }
            | SessionEventKind::ToolCall { attachments, .. }
            | SessionEventKind::ToolResult { attachments, .. } => attachments.as_deref(),
            _ => None,
        }
    }

    pub fn fix(&self) -> Option<Missing> {
        match &self.kind {
            SessionEventKind::RunError { fix, .. } => *fix,
            _ => None,
        }
    }

    pub fn send_key(&self) -> Option<&str> {
        match &self.kind {
            SessionEventKind::UserMessage { send_key, .. } => send_key.as_deref(),
            _ => None,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub enum RunTriggerKind {
    #[serde(rename = "issue")]
    Issue,
    #[serde(rename = "comment")]
    Comment,
    #[serde(rename = "cron")]
    Cron,
    #[serde(rename = "refine")]
    Refine,
    #[serde(rename = "runtime")]
    Runtime,
}

impl RunTriggerKind {
    pub const ALL: [RunTriggerKind; 5] = [
        RunTriggerKind::Issue,
        RunTriggerKind::Comment,
        RunTriggerKind::Cron,
        RunTriggerKind::Refine,
        RunTriggerKind::Runtime,
    ];

    /// The string on the wire.
    pub fn as_str(self) -> &'static str {
        match self {
            RunTriggerKind::Issue => "issue",
            RunTriggerKind::Comment => "comment",
            RunTriggerKind::Cron => "cron",
            RunTriggerKind::Refine => "refine",
            RunTriggerKind::Runtime => "runtime",
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct RunTrigger {
    pub kind: RunTriggerKind,
    pub message: Option<String>,
    /// Where the input was said and its reply belongs.
    pub channel: Option<String>,
    pub cron: Option<String>,
    pub missed: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Run {
    /// The external worker disconnected before acknowledging its changes.
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<bool>", optional))]
    pub needs_reconciliation: bool,
    pub id: String,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub session: SessionId,
    pub subagents: Option<SessionSubagents>,
    pub triggered_by: RunTrigger,
    pub heard: Vec<String>,
    pub started_at: i64,
    pub ended_at: Option<i64>,
    pub outcome: Option<Outcome>,
    pub summary: String,
    pub spent: Option<Spent>,
    /// Settings fix target when this run failed because of a known configuration gap.
    #[serde(default)]
    pub fix: Option<Missing>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactSessionPhaseChanged {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub id: SessionId,
    pub phase: Phase,
    pub channel: Option<String>,
    pub spent: Option<Spent>,
    pub brief: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactSessionSubagentsChanged {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub id: SessionId,
    pub subagents: Option<SessionSubagents>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactSessionChanged {
    pub at: i64,
    pub session: Session,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactSessionLeft {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub id: SessionId,
    pub closed: Option<SessionClose>,
    pub merged: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactSessionToolChanged {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub id: SessionId,
    pub connection: ToolConnection,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactSessionToolsReset {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub id: SessionId,
}

/// A computer the farm's helpers work on. Today the one this server runs on; others join from the command line.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Machine {
    pub id: String,
    pub name: String,
    /// The server's own machine: its helpers run in the server's process.
    pub here: bool,
    /// Reachable now: the server can hire helpers on it.
    pub online: bool,
    pub joined_at: i64,
    #[serde(default)]
    pub platform: Option<MachinePlatform>,
    #[serde(default)]
    pub status: Option<MachineStatus>,
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<bool>", optional))]
    pub ephemeral: bool,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<String>>", optional))]
    pub runtimes: Vec<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactMachineChanged {
    pub at: i64,
    pub machine: Machine,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactMachineRemoved {
    pub at: i64,
    pub id: String,
}

/// `PhaseResting` where nothing else is taken: its `_tag` written.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(tag = "_tag")]
pub enum PhaseRestingOnly {
    #[serde(rename = "resting")]
    Resting(PhaseResting),
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionStopInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionListInput {
    pub profile: Option<String>,
    pub controller: Option<SessionController>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionGetInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionEventListInput {
    pub id: String,
    pub run: Option<String>,
    pub before_seq: Option<i64>,
    pub after_seq: Option<i64>,
    pub limit: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct TrajectoryRunView {
    pub run: Option<String>,
    pub asked: Option<SessionEvent>,
    pub steps: Vec<SessionEvent>,
    /// This run's own footer numbers (`runs` is 1); idle waits between turns are not model or tool time.
    pub summary: TrajectorySummary,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub enum TrajectoryWaterfallLane {
    #[serde(rename = "asked")]
    Asked,
    #[serde(rename = "model")]
    Model,
    #[serde(rename = "tool")]
    Tool,
}

impl TrajectoryWaterfallLane {
    pub const ALL: [TrajectoryWaterfallLane; 3] = [TrajectoryWaterfallLane::Asked, TrajectoryWaterfallLane::Model, TrajectoryWaterfallLane::Tool];

    /// The string on the wire.
    pub fn as_str(self) -> &'static str {
        match self {
            TrajectoryWaterfallLane::Asked => "asked",
            TrajectoryWaterfallLane::Model => "model",
            TrajectoryWaterfallLane::Tool => "tool",
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct TrajectoryLaneSpan {
    pub lane: TrajectoryWaterfallLane,
    pub start: i64,
    pub end: i64,
    pub seq: i64,
}

/// One run on the waterfall: its time range and its share of the track's width.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct TrajectoryWaterfallRun {
    pub start: i64,
    pub end: i64,
    /// Fraction of the track (all shares sum to 1); extreme duration ratios are damped so short runs stay legible.
    pub share: f64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct TrajectoryWaterfall {
    pub runs: Vec<TrajectoryWaterfallRun>,
    pub spans: Vec<TrajectoryLaneSpan>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct TrajectorySummary {
    pub runs: i64,
    pub steps: i64,
    pub model_ms: i64,
    pub tool_ms: i64,
    pub input: i64,
    pub cache_read: i64,
    pub output: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct TrajectoryStepDuration {
    pub seq: i64,
    pub duration_ms: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct TrajectoryStepMeta {
    pub seq: i64,
    pub duration_ms: i64,
    pub readable_input: Option<String>,
    pub collapsed_summary: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionTrajectoryProjection {
    pub shown: Vec<SessionEvent>,
    pub runs: Vec<TrajectoryRunView>,
    pub waterfall: TrajectoryWaterfall,
    pub summary: TrajectorySummary,
    pub step_durations: Vec<TrajectoryStepDuration>,
    pub step_meta: Vec<TrajectoryStepMeta>,
    pub telemetry: SessionTelemetry,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ActivityStep {
    pub step: SessionEvent,
    pub duration_ms: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ActivityEditedFile {
    pub path: String,
    pub line: Option<i64>,
    pub can_diff: bool,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ActivityCommandPreview {
    pub seq: i64,
    pub command: String,
    pub running: bool,
    pub failed: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub enum TodoStepStatus {
    #[serde(rename = "pending")]
    Pending,
    #[serde(rename = "in_progress")]
    InProgress,
    #[serde(rename = "done")]
    Done,
    #[serde(rename = "skipped")]
    Skipped,
    #[serde(rename = "failed")]
    Failed,
}

impl TodoStepStatus {
    pub const ALL: [TodoStepStatus; 5] = [
        TodoStepStatus::Pending,
        TodoStepStatus::InProgress,
        TodoStepStatus::Done,
        TodoStepStatus::Skipped,
        TodoStepStatus::Failed,
    ];

    /// The string on the wire.
    pub fn as_str(self) -> &'static str {
        match self {
            TodoStepStatus::Pending => "pending",
            TodoStepStatus::InProgress => "in_progress",
            TodoStepStatus::Done => "done",
            TodoStepStatus::Skipped => "skipped",
            TodoStepStatus::Failed => "failed",
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct TodoStep {
    pub title: String,
    pub status: TodoStepStatus,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct TodoChecklist {
    pub seq: i64,
    pub steps: Vec<TodoStep>,
    pub done_count: i64,
    pub in_progress_count: i64,
    pub failed_count: i64,
    pub total_count: i64,
    pub active_step: Option<TodoStep>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ActivitySummary {
    pub total_steps: i64,
    pub thinking_count: i64,
    pub read_count: i64,
    pub search_count: i64,
    pub edit_count: i64,
    pub command_count: i64,
    pub other_tool_count: i64,
    pub total_tools: i64,
    pub running_count: i64,
    pub failed_count: i64,
    pub started_at: i64,
    pub duration_ms: i64,
    pub edited_files: Vec<ActivityEditedFile>,
    pub latest_command: Option<ActivityCommandPreview>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum ChatFeedItem {
    #[serde(rename_all = "camelCase")]
    Step {
        key: String,
        step: SessionEvent,
        duration_ms: Option<i64>,
        trailing: bool,
    },
    #[serde(rename_all = "camelCase")]
    Activity {
        key: String,
        steps: Vec<ActivityStep>,
        summary: ActivitySummary,
        trailing: bool,
    },
    /// A subagent (`Task`) call with every step it ran (`SessionEvent::under` leads to it), folded under it.
    #[serde(rename_all = "camelCase")]
    Subagent {
        key: String,
        task: SessionEvent,
        /// From the call until the first step after the group.
        duration_ms: Option<i64>,
        steps: Vec<ActivityStep>,
        summary: ActivitySummary,
        trailing: bool,
    },
}

/// An ANSI colour a command wrote, by its SGR number (30–37 and the bright 90–97).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub enum TerminalColor {
    Black,
    Red,
    Green,
    Yellow,
    Blue,
    Magenta,
    Cyan,
    White,
    BrightBlack,
    BrightRed,
    BrightGreen,
    BrightYellow,
    BrightBlue,
    BrightMagenta,
    BrightCyan,
    BrightWhite,
}

/// A run of command output in one style; escape sequences are already read.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct TerminalSpan {
    pub text: String,
    pub color: Option<TerminalColor>,
    pub bold: bool,
    pub dim: bool,
}

/// One line of command output.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct TerminalLine {
    pub spans: Vec<TerminalSpan>,
}

/// One input field of a tool call as words, for calls the chat has no richer shape for.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct ToolField {
    pub key: String,
    pub value: String,
}

/// What a tool call does, read from its input (and output): the chat's tool cards and permission cards show this
/// instead of raw JSON.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum ToolPreview {
    /// This one edit (`Edit`, `MultiEdit`, `Write`, `NotebookEdit`) as a unified patch built from its own strings,
    /// not the file's working-tree diff.
    #[serde(rename_all = "camelCase")]
    Edit {
        path: String,
        patch: String,
        added: i64,
        removed: i64,
        /// Rows a unified diff view needs for the patch (the longer side of each hunk plus its header).
        rows: i64,
        /// The whole file was written (`Write`).
        created: bool,
    },
    /// A shell command and what it printed. `BashOutput` / `KillShell` name the background shell in `shell`.
    #[serde(rename_all = "camelCase")]
    Command {
        command: String,
        cwd: Option<String>,
        description: Option<String>,
        /// Started in the background; `shell` is the id later calls read it by.
        background: bool,
        shell: Option<String>,
        exit_code: Option<i64>,
        output: Vec<TerminalLine>,
        /// Earlier lines left out of `output`.
        hidden_lines: i64,
    },
    /// A subagent call: what it was asked.
    #[serde(rename_all = "camelCase")]
    Subagent {
        description: Option<String>,
        prompt: String,
        agent: Option<String>,
    },
    /// A file read.
    #[serde(rename_all = "camelCase")]
    Read { path: String, line: Option<i64> },
    /// Any other call: its input as key/value lines.
    #[serde(rename_all = "camelCase")]
    Fields { fields: Vec<ToolField> },
    /// A plan proposed in plan mode (`ExitPlanMode`) and what the user did with it; it stays readable in the history.
    #[serde(rename_all = "camelCase")]
    Plan {
        plan: String,
        outcome: PlanOutcome,
        /// What the user asked to change when they kept planning.
        feedback: Option<String>,
    },
    /// A page fetched (`url`) or a web search (`query`), and the start of what came back.
    #[serde(rename_all = "camelCase")]
    Web {
        url: Option<String>,
        query: Option<String>,
        excerpt: Option<String>,
    },
    /// A tool of an MCP server (`mcp__<server>__<tool>`), with its input as key/value lines.
    #[serde(rename_all = "camelCase")]
    Mcp { server: String, tool: String, fields: Vec<ToolField> },
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub enum PlanOutcome {
    Waiting,
    Approved,
    KeptPlanning,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ToolTarget {
    pub path: String,
    pub line: Option<i64>,
    pub can_diff: bool,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ToolDetails {
    pub headline: String,
    pub formatted_input: String,
    pub output_lines: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ChatTelemetry {
    pub cached_read: i64,
    pub uncached_input: i64,
    pub total_input: i64,
    pub output: i64,
    pub reasoning: i64,
    pub context_used: i64,
    pub context_window: i64,
    pub context_pct: i64,
    pub cache_hit_pct: i64,
    pub turns: i64,
    pub tool_count: i64,
    pub has_data: bool,
    /// The session's reported cost so far, in millionths of a US dollar (0 when no turn reported one).
    #[serde(default)]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<i64>", optional))]
    pub cost_micros: i64,
    /// The last turn that reported a cost.
    pub last_turn_cost_micros: Option<i64>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub enum BoardTextTokenKind {
    #[serde(rename = "text")]
    Text,
    #[serde(rename = "mention")]
    Mention,
    #[serde(rename = "seq")]
    Seq,
    #[serde(rename = "tag")]
    Tag,
}

impl BoardTextTokenKind {
    pub const ALL: [BoardTextTokenKind; 4] = [
        BoardTextTokenKind::Text,
        BoardTextTokenKind::Mention,
        BoardTextTokenKind::Seq,
        BoardTextTokenKind::Tag,
    ];

    /// The string on the wire.
    pub fn as_str(self) -> &'static str {
        match self {
            BoardTextTokenKind::Text => "text",
            BoardTextTokenKind::Mention => "mention",
            BoardTextTokenKind::Seq => "seq",
            BoardTextTokenKind::Tag => "tag",
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BoardTextToken {
    pub kind: BoardTextTokenKind,
    pub value: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ChatToolStepProjection {
    pub seq: i64,
    pub target: Option<ToolTarget>,
    pub details: ToolDetails,
    pub todo: Option<TodoChecklist>,
    /// Edits, commands and subagent calls in their own shape; other calls have none.
    pub preview: Option<ToolPreview>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ChatSessionProjection {
    pub visible_steps: Vec<SessionEvent>,
    pub feed_items: Vec<ChatFeedItem>,
    pub latest_todos: Option<TodoChecklist>,
    pub telemetry: ChatTelemetry,
    pub tool_entries: Vec<ChatToolStepProjection>,
}

/// The visible steps from `from` on, replacing those the projection had there.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct ChatStepSplice {
    pub from: u32,
    pub steps: Vec<SessionEvent>,
}

/// The feed items from `from` on, replacing those the projection had there.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct ChatFeedSplice {
    pub from: u32,
    pub items: Vec<ChatFeedItem>,
}

/// The tool entries from `from` on, replacing those the projection had there.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct ChatToolSplice {
    pub from: u32,
    pub entries: Vec<ChatToolStepProjection>,
}

/// How one event changed a watcher's [`ChatSessionProjection`]: each list keeps its items before `from` and takes the
/// rest from the splice. Applying every delta to the `History` snapshot gives exactly the projection of the same events.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ChatProjectionDelta {
    pub visible: ChatStepSplice,
    pub feed: ChatFeedSplice,
    pub tools: ChatToolSplice,
    pub latest_todos: Option<TodoChecklist>,
    pub telemetry: ChatTelemetry,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionEventPage {
    pub events: Vec<SessionEvent>,
    pub has_more: bool,
    pub oldest_seq: Option<i64>,
    pub newest_seq: Option<i64>,
    /// The server's projection of `events`: what the trajectory views draw (they never fold events themselves).
    pub trajectory: SessionTrajectoryProjection,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionBindingInput {
    pub id: String,
    pub binding: ContextRef,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionContextFile {
    pub path: String,
    pub start_line: Option<i64>,
    pub end_line: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionOpenWorkspaceInput {
    pub session_id: Option<String>,
    pub runtime: String,
    #[serde(default)]
    pub cwd: Option<String>,
    pub repo: Option<String>,
    pub model: Option<String>,
    pub effort: Option<String>,
    pub permission_mode: Option<SessionPermissionMode>,
    pub title: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionCloseWorkspaceInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionWorkspace {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub id: SessionId,
    pub session: Session,
    pub title: Option<String>,
    pub model: Option<String>,
    pub effort: Option<String>,
    pub permission_mode: SessionPermissionMode,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionSendInput {
    pub id: String,
    pub text: String,
    pub attachments: Option<Vec<String>>,
    pub context_files: Option<Vec<SessionContextFile>>,
    /// Chosen by the client for this message; the `user/message` step it records carries it back.
    pub send_key: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionRespondPermissionInput {
    pub id: String,
    pub request_id: String,
    pub decision: SessionPermissionDecision,
    pub message: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionRespondInteractionInput {
    pub id: String,
    pub request_id: String,
    pub option_id: Option<String>,
    /// The options picked on a `multiSelect` question.
    pub option_ids: Option<Vec<String>>,
    pub text: Option<String>,
    pub cancelled: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionSetConfigInput {
    pub id: String,
    pub model: Option<String>,
    pub effort: Option<String>,
    pub permission_mode: Option<SessionPermissionMode>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub enum SessionSwarmRole {
    Coordinator,
    Worker,
}

impl SessionSwarmRole {
    pub const ALL: [SessionSwarmRole; 2] = [SessionSwarmRole::Coordinator, SessionSwarmRole::Worker];

    pub fn as_str(self) -> &'static str {
        match self {
            SessionSwarmRole::Coordinator => "coordinator",
            SessionSwarmRole::Worker => "worker",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub enum SessionSwarmMemberState {
    Working,
    Waiting,
    Stopped,
    Killed,
}

impl SessionSwarmMemberState {
    pub const ALL: [SessionSwarmMemberState; 4] = [
        SessionSwarmMemberState::Working,
        SessionSwarmMemberState::Waiting,
        SessionSwarmMemberState::Stopped,
        SessionSwarmMemberState::Killed,
    ];

    pub fn as_str(self) -> &'static str {
        match self {
            SessionSwarmMemberState::Working => "working",
            SessionSwarmMemberState::Waiting => "waiting",
            SessionSwarmMemberState::Stopped => "stopped",
            SessionSwarmMemberState::Killed => "killed",
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionSwarmMember {
    pub name: String,
    pub conversation_id: String,
    pub role: SessionSwarmRole,
    pub state: SessionSwarmMemberState,
    pub wake_mode: Option<String>,
    pub wait_since: Option<i64>,
    pub model: Option<String>,
    pub workspace_mode: Option<String>,
    pub task: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionSwarmThread {
    pub id: String,
    pub title: String,
    pub goal: Option<String>,
    pub members: Vec<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionSwarmOverview {
    pub goal_title: Option<String>,
    pub goal_line: Option<String>,
    pub threads: Vec<SessionSwarmThread>,
    pub tasks: std::collections::BTreeMap<String, String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionSwarmMessage {
    pub seq: i64,
    pub agent: String,
    pub text: String,
    pub time: String,
    pub kind: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionSwarmState {
    pub swarm_id: String,
    pub title: Option<String>,
    pub working_count: i64,
    pub active_count: i64,
    pub members: Vec<SessionSwarmMember>,
    pub overview: Option<SessionSwarmOverview>,
    pub messages: Vec<SessionSwarmMessage>,
    pub total_messages: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionChildToolCall {
    pub name: String,
    pub args: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionChildStep {
    pub step_index: i64,
    pub source: String,
    pub kind: String,
    pub status: Option<String>,
    pub created_at: Option<String>,
    pub model: Option<String>,
    pub thinking: Option<String>,
    pub content: Option<String>,
    pub error: Option<String>,
    pub tool_calls: Vec<SessionChildToolCall>,
    pub input_tokens: Option<i64>,
    pub cache_read_tokens: Option<i64>,
    pub output_tokens: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionChildTranscriptInput {
    pub id: String,
    pub conversation_id: String,
    pub limit: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionChildTranscript {
    pub conversation_id: String,
    pub steps: Vec<SessionChildStep>,
}

/// Request to manually compact conversation context for a session.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionCompactInput {
    pub id: String,
}

/// Result of manually compacting conversation context for a session.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionCompactResult {
    pub id: String,
    pub compacted: bool,
    pub summary: Option<String>,
    pub reason: Option<String>,
}

/// Request to execute a durable CodeMode JavaScript task within a session's context.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionRunCodeInput {
    pub id: String,
    pub script: String,
    pub seed: Option<crate::JsNumber>,
    pub timeout_ms: Option<i64>,
    pub max_steps: Option<i64>,
}

/// Result of a durable CodeMode script execution.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionRunCodeResult {
    pub id: String,
    pub task_id: String,
    pub output_json: String,
    pub executed_steps: i64,
    pub replayed_calls: i64,
    pub replayed_sleeps: i64,
    pub virtual_now_ms: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionEvalRequest {
    /// Target session or daemon profile id; defaults to the built-in daemon assistant when omitted.
    pub id: Option<String>,
    pub on: JsNumber,
    pub want: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionEval {
    pub id: String,
    pub file: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionApprovalListInput {
    pub id: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct SessionApproval {
    pub id: String,
    pub task_id: String,
    pub tool_call_id: String,
    pub tool_name: String,
    pub arguments_json: String,
    pub reason: String,
    pub requested_at_ms: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionApprovalResolveInput {
    pub id: String,
    pub task_id: String,
    pub tool_call_id: String,
    pub approved: bool,
    pub reason: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionWatchPayload {
    pub id: String,
    pub after_seq: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum SessionWatchEvent {
    #[serde(rename_all = "camelCase")]
    State {
        session: Session,
        title: Option<String>,
        model: Option<String>,
        effort: Option<String>,
        permission_mode: SessionPermissionMode,
        pending_permissions: Vec<SessionPermissionRequest>,
        pending_interactions: Vec<SessionInteractionRequest>,
        tokens: Option<EventTokens>,
        swarm: Option<SessionSwarmState>,
        /// The slash commands the live runtime takes; empty when it lists none.
        #[serde(default)]
        #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<SessionSlashCommand>>", optional))]
        commands: Vec<SessionSlashCommand>,
    },
    #[serde(rename_all = "camelCase")]
    /// The chat as it stands: the snapshot every later `Event` delta applies to.
    History {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
        session: SessionId,
        projection: ChatSessionProjection,
    },
    /// One trajectory event and how it changed the chat.
    #[serde(rename_all = "camelCase")]
    Event {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
        session: SessionId,
        event: SessionEvent,
        delta: ChatProjectionDelta,
    },
    #[serde(rename_all = "camelCase")]
    Missing {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
        session: SessionId,
    },
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "session";
    types: [SessionAction,
    SessionController,
    ExecutionPolicy,
    ContextRef,
    Doing,
    DoingView,
    PhaseWorking,
    PhaseWorkingView,
    PhaseDone,
    PhaseFailed,
    PhaseResting,
    SessionClose,
    PhaseClosed,
    Phase,
    PhaseView,
    IssueAnswer,
    LastRun,
    ToolConnectionStatus,
    ToolConnection,
    SubagentStatus,
    SubagentStepStatus,
    SubagentStep,
    SubagentThread,
    SubagentWait,
    SessionSubagents,
    FactSessionSubagentsChanged,
    Session,
    SessionView,
    SessionEventType,
    SessionEventKind,
    ToolAction,
    EventTokens,
    SessionTelemetry,
    SessionPermissionMode,
    SessionPermissionDecision,
    SessionPermissionRequest,
    SessionInteractionOption,
    SessionInteractionRequest,
    SessionSlashCommand,
    SessionInteractionResolution,
    SessionEvent,
    RunTriggerKind,
    RunTrigger,
    Run,
    FactSessionPhaseChanged,
    FactSessionChanged,
    FactSessionLeft,
    FactSessionToolChanged,
    FactSessionToolsReset,
    Machine,
    FactMachineChanged,
    FactMachineRemoved,
    PhaseRestingOnly,
    SessionStopInput,
    SessionListInput,
    SessionGetInput,
    SessionEventListInput,
    TrajectoryRunView,
    TrajectoryWaterfallLane,
    TrajectoryLaneSpan,
    TrajectoryWaterfallRun,
    TrajectoryWaterfall,
    TrajectorySummary,
    TrajectoryStepDuration,
    TrajectoryStepMeta,
    SessionTrajectoryProjection,
    ActivityStep,
    ActivityEditedFile,
    ActivityCommandPreview,
    TodoStepStatus,
    TodoStep,
    TodoChecklist,
    ActivitySummary,
    ChatFeedItem,
    ToolTarget,
    ToolDetails,
    TerminalColor,
    TerminalSpan,
    TerminalLine,
    ToolField,
    ToolPreview,
    PlanOutcome,
    ChatToolStepProjection,
    ChatTelemetry,
    BoardTextTokenKind,
    BoardTextToken,
    ChatSessionProjection,
    ChatStepSplice,
    ChatFeedSplice,
    ChatToolSplice,
    ChatProjectionDelta,
    SessionEventPage,
    SessionBindingInput,
    SessionContextFile,
    SessionOpenWorkspaceInput,
    SessionCloseWorkspaceInput,
    SessionWorkspace,
    SessionSendInput,
    SessionRespondPermissionInput,
    SessionRespondInteractionInput,
    SessionSetConfigInput,
    SessionSwarmRole,
    SessionSwarmMemberState,
    SessionSwarmMember,
    SessionSwarmThread,
    SessionSwarmOverview,
    SessionSwarmMessage,
    SessionSwarmState,
    SessionChildToolCall,
    SessionChildStep,
    SessionChildTranscriptInput,
    SessionChildTranscript,
    SessionCompactInput,
    SessionCompactResult,
    SessionRunCodeInput,
    SessionRunCodeResult,
    SessionEvalRequest,
    SessionEval,
    SessionApprovalListInput,
    SessionApproval,
    SessionApprovalResolveInput,
    SessionWatchPayload,
    SessionWatchEvent];
    aliases: [];
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn session_event_tagged_union_round_trips_and_uses_typed_outcome_for_failure() {
        let failed = SessionEvent::new(
            1,
            1,
            1000,
            SessionEventKind::RunEnd {
                outcome: Some(Outcome::Failed),
                text: String::new(),
            },
        );
        assert!(failed.is_failure());
        assert_eq!(failed.summary(), "run/end: failed");
        let json = serde_json::to_value(&failed).unwrap();
        assert_eq!(json["type"], "run/end");
        assert_eq!(json["outcome"], "failed");
        assert_eq!(serde_json::from_value::<SessionEvent>(json).unwrap(), failed);

        // Text containing "failed" on a Completed RunEnd must NOT be treated as a failure.
        let completed_with_text = SessionEvent::new(
            2,
            1,
            2000,
            SessionEventKind::RunEnd {
                outcome: Some(Outcome::Completed),
                text: "failed".into(),
            },
        );
        assert!(!completed_with_text.is_failure());

        let err = SessionEvent::new(
            3,
            1,
            3000,
            SessionEventKind::RunError {
                text: "boom".into(),
                connection: None,
                fix: None,
            },
        );
        assert!(err.is_failure());
        assert_eq!(err.summary(), "boom");
    }

    #[test]
    fn adding_session_event_variant_fans_out_to_at_most_two_rust_files() {
        let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).parent().unwrap().parent().unwrap();
        let mut exhaustive_files = Vec::new();
        let mut stack = vec![root.join("crates"), root.join("apps")];
        while let Some(dir) = stack.pop() {
            let Ok(entries) = std::fs::read_dir(&dir) else { continue };
            for entry in entries.flatten() {
                let path = entry.path();
                if path.is_dir() {
                    let name = path.file_name().and_then(|n| n.to_str()).unwrap_or("");
                    if !matches!(name, "target" | "node_modules" | "tests" | "ui") {
                        stack.push(path);
                    }
                    continue;
                }
                if path.extension().and_then(|e| e.to_str()) != Some("rs") {
                    continue;
                }
                if path.ends_with("crates/protocol/src/contract/session.rs") {
                    continue;
                }
                let Ok(content) = std::fs::read_to_string(&path) else { continue };
                let variant_mentions = ["ContextCompacted", "HookNotice", "PermissionResolved", "InteractionResolved", "MemoryRecalled"]
                    .iter()
                    .filter(|v| content.contains(**v))
                    .count();
                if variant_mentions >= 5 {
                    exhaustive_files.push(path.strip_prefix(root).unwrap_or(&path).display().to_string());
                }
            }
        }
        assert!(
            exhaustive_files.len() <= 1,
            "expected <= 1 Rust consumer outside session.rs to list all SessionEvent variants (total <= 2 files to add a variant), found: {exhaustive_files:?}"
        );
    }
}
