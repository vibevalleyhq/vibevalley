//! Shared server door contracts, caller identities, and non-RPC stream/protocol
//! ports used by server domains without depending on `gateway/`.

use std::sync::Arc;

use serde::{Deserialize, Serialize};
pub use vibevalley_protocol::{ApiError, BizCode, Caller, Envelope, LiveEvent, SliceKind};

/// Heap-allocated `Send` future returned by async trait methods across server domains.
pub use v_core::rt::BoxFuture;

/// Persisted remote access listener settings stored under `settings.json`.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct RemoteAccessConfig {
    #[serde(default)]
    pub enabled: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub bind_addr: Option<String>,
    #[serde(default)]
    pub port: u16,
    #[serde(default)]
    pub allow_lan: bool,
    #[serde(default)]
    pub updated_at: vibevalley_protocol::Millis,
}

/// Narrow port allowing remote listener state persistence in `settings.json` without cross-layer imports.
pub trait RemoteConfigStore: Send + Sync {
    fn get_remote_config(&self) -> Option<RemoteAccessConfig>;
    fn save_remote_config<'a>(&'a self, cfg: RemoteAccessConfig) -> BoxFuture<'a, Result<(), ApiError>>;
}

pub mod media {
    //! Binary media transport contracts, separate from JSON RPC.
    use std::{io::Read, sync::Arc};
    use vibevalley_protocol::{ApiError, AttachmentFile, MediaInput};

    use super::BoxFuture;

    pub trait MediaInputs: Send + Sync + 'static {
        fn upload(self: Arc<Self>, id: String, source: Box<dyn Read + Send>) -> BoxFuture<'static, Result<MediaInput, ApiError>>;
        fn content(self: Arc<Self>, id: String) -> BoxFuture<'static, Result<AttachmentFile, ApiError>>;
    }
    pub type SharedMediaInputs = Arc<dyn MediaInputs>;

    pub use vibevalley_media::{SharedSpeechStreams, SpeechClaim, SpeechStreams};
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum ClientKind {
    GpuiWorkbench,
    GpuiChatPane,
    GpuiSidebar,
    GpuiPixel,
    GpuiShell,
    Cli,
    HttpLoopback,
    RemoteDevice,
    Mcp,
    Connector,
    DevTools,
    Internal,
}

impl ClientKind {
    pub const fn as_str(self) -> &'static str {
        match self {
            ClientKind::GpuiWorkbench => "gpuiWorkbench",
            ClientKind::GpuiChatPane => "gpuiChatPane",
            ClientKind::GpuiSidebar => "gpuiSidebar",
            ClientKind::GpuiPixel => "gpuiPixel",
            ClientKind::GpuiShell => "gpuiShell",
            ClientKind::Cli => "cli",
            ClientKind::HttpLoopback => "httpLoopback",
            ClientKind::RemoteDevice => "remoteDevice",
            ClientKind::Mcp => "mcp",
            ClientKind::Connector => "connector",
            ClientKind::DevTools => "devTools",
            ClientKind::Internal => "internal",
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ClientIdentity {
    pub id: String,
    pub kind: ClientKind,
    pub label: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum CallerPrincipal {
    #[default]
    LocalOwner,
    /// Unauthenticated loopback caller (permitted only for health checks).
    LocalAnonymous,
    /// Unauthenticated pairing handshake on `/api/v1/remote/pair/exchange`.
    RemotePairing,
    #[serde(rename_all = "camelCase")]
    RemoteDevice { device_id: String, scope: String },
    #[serde(rename_all = "camelCase")]
    Connector { app: String },
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CallerContext {
    pub caller: Caller,
    pub principal: CallerPrincipal,
    pub client: Option<ClientIdentity>,
    pub trace_id: String,
}

impl CallerContext {
    pub fn local() -> Self {
        Self {
            caller: Caller::User,
            principal: CallerPrincipal::LocalOwner,
            client: None,
            trace_id: vibevalley_protocol::new_trace_id(),
        }
    }

    pub fn from_caller(caller: Caller) -> Self {
        let principal = match caller {
            Caller::Remote => CallerPrincipal::RemoteDevice {
                device_id: String::new(),
                scope: vibevalley_protocol::SCOPE_REMOTE_CLIENT.into(),
            },
            Caller::User | Caller::Orchestrator | Caller::Session => CallerPrincipal::LocalOwner,
        };
        Self {
            caller,
            principal,
            client: None,
            trace_id: vibevalley_protocol::new_trace_id(),
        }
    }

    /// Returns `true` for authenticated local callers or remote devices carrying the full client scope (`remote:default`).
    pub fn has_remote_client_scope(&self) -> bool {
        if matches!(self.principal, CallerPrincipal::LocalAnonymous | CallerPrincipal::RemotePairing) {
            return false;
        }
        self.caller != Caller::Remote
            || matches!(&self.principal, CallerPrincipal::RemoteDevice { scope, .. } if scope == vibevalley_protocol::SCOPE_REMOTE_CLIENT)
    }
}

impl Default for CallerContext {
    fn default() -> Self {
        Self::local()
    }
}

/// Optional fault-injection gate for DevTools Lab & Overrides.
pub trait FaultGate: Send + Sync {
    fn delay_ms(&self, target: &str) -> u64;
    fn should_disconnect(&self, topic: &str) -> bool;
}

pub type SharedFaultGate = Arc<dyn FaultGate>;

/// Optional debug bridge exposing JSON-encoded GPUI shell state to the in-process server.
pub trait HostDebugBridge: Send + Sync {
    fn snapshot_json(&self) -> String;
}

pub type SharedHostDebug = Arc<dyn HostDebugBridge>;

/// The helpers' MCP door (`POST /mcp`): single-pass Streamable HTTP dispatch
/// (SEP-2575 stateless + SEP-2243 routable headers, single or batch JSON-RPC).
pub trait Mcp: Send + Sync + 'static {
    fn handle_http(
        self: Arc<Self>,
        headers: v_oar::mcp::HttpHeaders,
        bearer_token: Option<String>,
        body_json: String,
    ) -> BoxFuture<'static, v_oar::mcp::HttpReply>;
}

pub type SharedMcp = Arc<dyn Mcp>;

/// Authenticated remote mobile device identity returned by [`RemoteAuth::verify_bearer`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RemoteDeviceIdentity {
    pub device_id: String,
    pub name: String,
    pub scope: String,
}

/// Remote mobile access gate: reports whether remote access is enabled and
/// validates Bearer device tokens against paired devices.
pub trait RemoteAuth: Send + Sync + 'static {
    fn is_enabled(&self) -> bool;
    fn verify_bearer(self: Arc<Self>, token: String) -> BoxFuture<'static, Result<RemoteDeviceIdentity, ApiError>>;
    fn verify_signed_media_url(
        self: Arc<Self>,
        path: String,
        device_id: String,
        expires_at: vibevalley_protocol::Millis,
        signature: String,
    ) -> BoxFuture<'static, Result<RemoteDeviceIdentity, ApiError>> {
        let _ = (path, device_id, expires_at, signature);
        Box::pin(async { Err(ApiError::new(vibevalley_protocol::BizCode::Unauthorized, "invalid signed media URL")) })
    }
}

pub type SharedRemoteAuth = Arc<dyn RemoteAuth>;

/// Authenticated bidirectional WebSocket frame channels handed from
/// `gateway::http::machine_ws` to [`MachineBus`].
pub struct MachineConnection {
    pub device: RemoteDeviceIdentity,
    pub incoming: tokio::sync::mpsc::Receiver<vibevalley_protocol::MachineWireFrame>,
    pub outgoing: tokio::sync::mpsc::Sender<vibevalley_protocol::MachineWireFrame>,
}

/// Port connecting the `/api/v1/machine/ws` transport to the machine manager.
pub trait MachineBus: Send + Sync + 'static {
    fn accept_connection(&self, conn: MachineConnection);

    fn mcp_tunnel(
        self: Arc<Self>,
        mcp: Option<SharedMcp>,
        req: vibevalley_protocol::MachineMcpRequest,
    ) -> BoxFuture<'static, vibevalley_protocol::MachineMcpResponse> {
        Box::pin(dispatch_mcp_tunnel(mcp, req))
    }
}

pub type SharedMachineBus = Arc<dyn MachineBus>;

/// Executes a reverse-tunneled MCP JSON-RPC HTTP request against `mcp`,
/// preserving the same single/batch semantics and device-token guard as `POST /mcp`.
pub async fn dispatch_mcp_tunnel(mcp: Option<SharedMcp>, req: vibevalley_protocol::MachineMcpRequest) -> vibevalley_protocol::MachineMcpResponse {
    let reply = |status: u16, body: String| vibevalley_protocol::MachineMcpResponse {
        request_id: req.request_id.clone(),
        status,
        content_type: "application/json".to_string(),
        body,
    };
    if req.session_token.trim().is_empty() {
        return reply(401, r#"{"error":"unauthorized"}"#.to_string());
    }
    if req.session_token.starts_with("vv_dev_") {
        return reply(403, r#"{"error":"forbidden"}"#.to_string());
    }
    if !req.method.eq_ignore_ascii_case("POST") {
        return reply(405, r#"{"error":"use POST"}"#.to_string());
    }
    let normalized_path = req.path.trim().trim_end_matches('/');
    if !normalized_path.is_empty() && normalized_path != "/mcp" {
        return reply(404, r#"{"error":"no such route"}"#.to_string());
    }
    let Some(door) = mcp else {
        return reply(503, r#"{"error":"no MCP here"}"#.to_string());
    };
    let http_reply = door
        .handle_http(v_oar::mcp::HttpHeaders::default(), Some(req.session_token.clone()), req.body.clone())
        .await;
    reply(http_reply.status, http_reply.body.unwrap_or_default())
}

/// Outbound message queued by the server onto an active MOSS Live call.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LiveVoiceOutbound {
    Commentary { event_id: String, content: String },
    ContextUpdate { event_id: String, content: String },
    ToolAnswer { call_id: String, output: String, is_error: bool },
    Delegation(vibevalley_media::moss::OutboundFrame),
}

/// Live MOSS realtime line handle consumed by the desktop host audio pipeline.
pub trait LiveVoiceLine: Send + Sync {
    fn setup(&self) -> vibevalley_media::moss::Setup;
    fn bearer_token(&self) -> &str;
    fn take_outgoing(&self) -> Option<tokio::sync::mpsc::Receiver<LiveVoiceOutbound>>;
    fn on_ready(&self);
    fn on_tool_call(&self, call: vibevalley_media::moss::ToolCall);
    fn on_tool_cancelled(&self, _call_id: &str) {}
    fn on_delegation_event(&self, _event: vibevalley_media::moss::InboundEvent) {}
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

/// Real-time visual-guidance command emitted by voice tools to drive the active native whiteboard.
#[derive(Debug, Clone)]
pub enum WhiteboardVoiceCommand {
    Focus {
        note_id: String,
        element_ids: Vec<String>,
        fit_all: bool,
        zoom: Option<f64>,
    },
    Highlight {
        note_id: String,
        element_ids: Vec<String>,
        dim_others: bool,
        clear: bool,
    },
}

/// Narrow live voice controller port consumed by the desktop host.
pub trait LiveVoicePort: Send + Sync {
    fn grant(&self) -> Result<vibevalley_protocol::VoiceGrant, ApiError>;
    fn moss_line(&self) -> Result<Box<dyn LiveVoiceLine>, ApiError>;
    fn asr_line(&self) -> Result<Box<dyn LiveVoiceLine>, ApiError>;
    fn can_transcribe(&self) -> bool;
    fn transcribe_wav(&self, wav: Vec<u8>) -> BoxFuture<'static, Result<String, ApiError>>;
    fn polish_transcript(&self, raw: String) -> BoxFuture<'static, Result<String, ApiError>>;
    fn start(&self, channel: &str, uid: &str) -> Result<vibevalley_protocol::VoiceCall, ApiError>;
    fn heard(&self, agent_id: &str, text: &str, turn: Option<&str>) -> Result<(), ApiError>;
    fn said(&self, agent_id: &str, text: &str) -> Result<(), ApiError>;
    fn stop(&self, agent_id: &str);
    fn set_viewport_context(&self, _ctx: Option<VoiceViewportContext>) {}
    fn subscribe_canvas_commands(&self) -> Option<tokio::sync::broadcast::Receiver<WhiteboardVoiceCommand>> {
        None
    }
}

pub type SharedLiveVoice = Arc<dyn LiveVoicePort>;

/// Non-RPC stream and protocol ports exposed outside the JSON-RPC and
/// slice/subscription surface (`mcp`, `remote`, `machine`, `media_input`,
/// `voice`, `speech`).
#[derive(Clone, Default)]
pub struct GatewayPorts {
    pub mcp: Option<SharedMcp>,
    pub remote: Option<SharedRemoteAuth>,
    pub machine: Option<SharedMachineBus>,
    pub media_input: Option<media::SharedMediaInputs>,
    pub voice: Option<SharedLiveVoice>,
    pub speech: Option<media::SharedSpeechStreams>,
    pub clock: Option<v_core::time::SharedClock>,
}

/// An envelope refusing with `code`.
pub fn refusal(code: BizCode, message: impl Into<String>) -> Envelope {
    Envelope::failure(&ApiError::new(code, message))
}

/// Decoded subscription request passed from the router/gateway boundary into server domains.
pub(crate) enum DomainSubscription {
    ChannelFollow(<vibevalley_protocol::subscriptions::ChannelFollow as vibevalley_protocol::Subscription>::Payload),
    ChannelReports(<vibevalley_protocol::subscriptions::ChannelReports as vibevalley_protocol::Subscription>::Payload),
    NoteFollow(<vibevalley_protocol::subscriptions::NoteFollow as vibevalley_protocol::Subscription>::Payload),
    NoteSuggestionFollow(<vibevalley_protocol::subscriptions::NoteSuggestionFollow as vibevalley_protocol::Subscription>::Payload),
    NotePresenceFollow(<vibevalley_protocol::subscriptions::NotePresenceFollow as vibevalley_protocol::Subscription>::Payload),
    SessionWatch(<vibevalley_protocol::subscriptions::SessionWatch as vibevalley_protocol::Subscription>::Payload),
    IssueWatch(<vibevalley_protocol::subscriptions::IssueWatch as vibevalley_protocol::Subscription>::Payload),
}

/// Decoded native-only endpoint input passed from the gateway/router boundary into storage.
pub(crate) enum NativeEndpointInput {
    Attachment(String),
    MediaInput(String),
    MediaInputUpload(String, std::path::PathBuf),
}

/// Typed native-only endpoint response returned before gateway JSON encoding.
#[derive(Serialize)]
#[serde(untagged)]
pub(crate) enum NativeEndpointOutput {
    AttachmentFile(vibevalley_protocol::AttachmentFile),
    MediaInput(vibevalley_protocol::MediaInput),
}
