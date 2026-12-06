#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use std::collections::BTreeMap;
use std::fmt;
use std::str::FromStr;

use super::*;
use crate::Millis;

/// Machine id for the execution host co-located in the control plane process.
pub const LOCAL_MACHINE_ID: &str = "local";

crate::wire_enum! {
    pub enum MachinePlatform {
        Macos => "macos",
        Linux => "linux",
        Container => "container",
        Other => "other",
    }
}

impl MachinePlatform {
    #[allow(clippy::should_implement_trait)]
    pub fn from_str(s: &str) -> Option<MachinePlatform> {
        Self::from_wire(s)
    }
}

crate::wire_enum! {
    pub enum MachineStatus {
        Online => "online",
        Offline => "offline",
        Draining => "draining",
    }
}

impl MachineStatus {
    #[allow(clippy::should_implement_trait)]
    pub fn from_str(s: &str) -> Option<MachineStatus> {
        Self::from_wire(s)
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RuntimeRefParseError {
    InvalidFormat(String),
    EmptyMachineId(String),
    EmptyRuntimeId(String),
}

impl fmt::Display for RuntimeRefParseError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            RuntimeRefParseError::InvalidFormat(raw) => write!(f, "runtime ref `{raw}` must be formatted as `<machine_id>/<runtime_id>`"),
            RuntimeRefParseError::EmptyMachineId(raw) => write!(f, "runtime ref `{raw}` has an empty machine_id"),
            RuntimeRefParseError::EmptyRuntimeId(raw) => write!(f, "runtime ref `{raw}` has an empty runtime_id"),
        }
    }
}

impl std::error::Error for RuntimeRefParseError {}

crate::wire_types! {
    /// Composite routing target `<machine_id>/<runtime_id>`.
    #[derive(Default, Eq, PartialOrd, Ord, Hash)]
    pub struct RuntimeRef {
        pub machine_id: String,
        pub runtime_id: String,
    }
}

impl RuntimeRef {
    pub fn new(machine_id: impl Into<String>, runtime_id: impl Into<String>) -> Self {
        Self {
            machine_id: machine_id.into(),
            runtime_id: runtime_id.into(),
        }
    }

    pub fn local(runtime_id: impl Into<String>) -> Self {
        Self::new(LOCAL_MACHINE_ID, runtime_id)
    }

    pub fn parse(raw: &str) -> Result<Self, RuntimeRefParseError> {
        raw.parse()
    }

    pub fn is_local(&self) -> bool {
        self.machine_id == LOCAL_MACHINE_ID
    }
}

impl fmt::Display for RuntimeRef {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}/{}", self.machine_id, self.runtime_id)
    }
}

impl FromStr for RuntimeRef {
    type Err = RuntimeRefParseError;

    fn from_str(raw: &str) -> Result<Self, Self::Err> {
        let Some((machine_id, runtime_id)) = raw.split_once('/') else {
            return Err(RuntimeRefParseError::InvalidFormat(raw.to_string()));
        };
        if runtime_id.contains('/') {
            return Err(RuntimeRefParseError::InvalidFormat(raw.to_string()));
        }
        let machine_id = machine_id.trim();
        let runtime_id = runtime_id.trim();
        if machine_id.is_empty() {
            return Err(RuntimeRefParseError::EmptyMachineId(raw.to_string()));
        }
        if runtime_id.is_empty() {
            return Err(RuntimeRefParseError::EmptyRuntimeId(raw.to_string()));
        }
        Ok(Self {
            machine_id: machine_id.to_string(),
            runtime_id: runtime_id.to_string(),
        })
    }
}

crate::wire_types! {
    #[derive(Default)]
    pub struct MachineRuntimeSummary {
        pub id: String,
        pub label: String,
        pub models: Vec<ModelEntry>,
        pub capabilities: Vec<RuntimeCapability>,
        pub available: bool,
    }

    pub struct MachineInfo {
        pub id: String,
        pub name: String,
        pub platform: MachinePlatform,
        pub status: MachineStatus,
        pub here: bool,
        pub ephemeral: bool,
        pub joined_at: Millis,
        pub last_seen_at: Option<Millis>,
        pub runtimes: Vec<MachineRuntimeSummary>,
    }
}

crate::wire_enum! {
    pub enum MachineInputKind {
        Prompt => "prompt",
        Steer => "steer",
        Queue => "queue",
        Abort => "abort",
        SetConfig => "setConfig",
        Dispose => "dispose",
    }
}

impl MachineInputKind {
    #[allow(clippy::should_implement_trait)]
    pub fn from_str(s: &str) -> Option<MachineInputKind> {
        Self::from_wire(s)
    }
}

crate::wire_types! {
    pub struct MachineHello {
        pub machine_id: String,
        pub name: String,
        pub platform: MachinePlatform,
        pub ephemeral: bool,
        pub runtimes: Vec<MachineRuntimeSummary>,
    }

    #[derive(Default, Eq)]
    pub struct MachineHelloAck {
        pub machine_id: String,
        pub server_version: String,
        pub heartbeat_ms: u64,
    }

    #[derive(Default)]
    pub struct MachineInventory {
        pub machine_id: String,
        pub runtimes: Vec<MachineRuntimeSummary>,
    }

    #[derive(Copy, Default, Eq)]
    pub struct MachinePing {
        pub ts: Millis,
    }

    #[derive(Copy, Default, Eq)]
    pub struct MachinePong {
        pub ts: Millis,
    }

    #[derive(Default, Eq)]
    pub struct MachineSessionOpen {
        pub request_id: String,
        pub session_id: String,
        pub runtime_id: String,
        pub repo_ref: Option<String>,
        pub workdir: Option<String>,
        pub system_prompt: Option<String>,
        pub model: Option<String>,
        pub effort: Option<String>,
        pub mcp_session_token: Option<String>,
        #[serde(default)]
        pub env: BTreeMap<String, String>,
    }

    #[derive(Default, Eq)]
    pub struct MachineSessionOpened {
        pub request_id: String,
        pub session_id: String,
        pub ok: bool,
        pub workdir: Option<String>,
        pub error: Option<String>,
    }

    #[derive(Eq)]
    pub struct MachineSessionInput {
        pub request_id: String,
        pub session_id: String,
        pub input_id: String,
        pub kind: MachineInputKind,
        pub text: Option<String>,
        pub model: Option<String>,
        pub effort: Option<String>,
    }

    #[derive(Default, Eq)]
    pub struct MachineSessionAck {
        pub request_id: String,
        pub session_id: String,
        pub input_id: String,
        pub ok: bool,
        pub error: Option<String>,
    }

    /// Lossless permission or interaction decision forwarded over `/api/v1/machine/ws`.
    #[derive(Eq)]
    #[serde(tag = "kind", rename_all = "snake_case")]
    pub enum MachineRespondPayload {
        PermissionAllowOnce,
        PermissionAllowAlways,
        PermissionDeny { message: Option<String> },
        InteractionSelect { option_id: String },
        InteractionSelectMany { option_ids: Vec<String> },
        InteractionCustom { text: String },
        InteractionCancel,
    }

    #[derive(Eq)]
    pub struct MachineSessionRespond {
        pub request_id: String,
        pub session_id: String,
        pub target_id: String,
        pub decision: MachineRespondPayload,
    }

    #[derive(Default, Eq)]
    pub struct MachineSessionAttach {
        pub request_id: String,
        pub session_id: String,
        pub after_seq: u64,
    }

    #[derive(Default, Eq)]
    pub struct MachineSessionEvent {
        pub session_id: String,
        pub seq: u64,
        pub at: Millis,
        pub event_json: String,
        pub terminal: bool,
    }

    #[derive(Default, Eq)]
    pub struct MachineSessionRecord {
        pub session_id: String,
        pub seq: u64,
        pub record_json: String,
    }

    #[derive(Default, Eq)]
    pub struct MachineMcpRequest {
        pub request_id: String,
        pub session_id: String,
        pub session_token: String,
        pub method: String,
        pub path: String,
        pub body: String,
    }

    #[derive(Default, Eq)]
    pub struct MachineMcpResponse {
        pub request_id: String,
        pub status: u16,
        pub content_type: String,
        pub body: String,
    }

    #[derive(Default, Eq)]
    pub struct MachineAttachmentFetch {
        pub request_id: String,
        pub attachment_id: String,
    }

    #[derive(Default, Eq)]
    pub struct MachineAttachmentData {
        pub request_id: String,
        pub ok: bool,
        pub mime: Option<String>,
        pub bytes_b64: Option<String>,
        pub error: Option<String>,
    }

    #[derive(Default, Eq)]
    pub struct MachineWireError {
        pub request_id: Option<String>,
        pub code: String,
        pub message: String,
    }

    /// Bidirectional WebSocket wire frame for `/api/v1/machine/ws`; told apart by `type`.
    #[serde(tag = "type")]
    pub enum MachineWireFrame {
        #[serde(rename = "machine.hello")]
        MachineHello(MachineHello),
        #[serde(rename = "machine.helloAck")]
        MachineHelloAck(MachineHelloAck),
        #[serde(rename = "machine.inventory")]
        MachineInventory(MachineInventory),
        #[serde(rename = "machine.ping")]
        MachinePing(MachinePing),
        #[serde(rename = "machine.pong")]
        MachinePong(MachinePong),
        #[serde(rename = "session.open")]
        MachineSessionOpen(MachineSessionOpen),
        #[serde(rename = "session.opened")]
        MachineSessionOpened(MachineSessionOpened),
        #[serde(rename = "session.input")]
        MachineSessionInput(MachineSessionInput),
        #[serde(rename = "session.ack")]
        MachineSessionAck(MachineSessionAck),
        #[serde(rename = "session.respond")]
        MachineSessionRespond(MachineSessionRespond),
        #[serde(rename = "session.attach")]
        MachineSessionAttach(MachineSessionAttach),
        #[serde(rename = "session.event")]
        MachineSessionEvent(MachineSessionEvent),
        #[serde(rename = "session.record")]
        MachineSessionRecord(MachineSessionRecord),
        #[serde(rename = "mcp.request")]
        MachineMcpRequest(MachineMcpRequest),
        #[serde(rename = "mcp.response")]
        MachineMcpResponse(MachineMcpResponse),
        #[serde(rename = "attachment.fetch")]
        MachineAttachmentFetch(MachineAttachmentFetch),
        #[serde(rename = "attachment.data")]
        MachineAttachmentData(MachineAttachmentData),
        #[serde(rename = "error")]
        MachineWireError(MachineWireError),
    }
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "machine";
    types: [
        MachinePlatform,
        MachineStatus,
        RuntimeRef,
        MachineRuntimeSummary,
        MachineInfo,
        MachineInputKind,
        MachineHello,
        MachineHelloAck,
        MachineInventory,
        MachinePing,
        MachinePong,
        MachineSessionOpen,
        MachineSessionOpened,
        MachineSessionInput,
        MachineSessionAck,
        MachineRespondPayload,
        MachineSessionRespond,
        MachineSessionAttach,
        MachineSessionEvent,
        MachineSessionRecord,
        MachineMcpRequest,
        MachineMcpResponse,
        MachineAttachmentFetch,
        MachineAttachmentData,
        MachineWireError,
        MachineWireFrame,
    ];
    aliases: [];
}
