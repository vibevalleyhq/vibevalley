//! Narrow voice server port traits and shared realtime transport frames.
//!
//! Defined in L1 `vibevalley-media` so cross-platform voice runtimes (`live`, `asr`, `speech`)
//! stay completely decoupled from L3 `vibevalley-server` and domain surfaces (`note`, `issue`).

use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;

use vibevalley_protocol::ApiError;

pub type VoiceBoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

/// Outbound message queued by the server onto an active MOSS Live call.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LiveVoiceOutbound {
    Commentary { event_id: String, content: String },
    ContextUpdate { event_id: String, content: String },
    ToolAnswer { call_id: String, output: String, is_error: bool },
    Delegation(crate::moss::OutboundFrame),
}

/// Live MOSS realtime line handle consumed by the cross-platform voice audio pipeline.
pub trait LiveVoiceLine: Send + Sync {
    fn setup(&self) -> crate::moss::Setup;
    fn bearer_token(&self) -> &str;
    fn take_outgoing(&self) -> Option<tokio::sync::mpsc::Receiver<LiveVoiceOutbound>>;
    fn on_ready(&self);
    fn on_tool_call(&self, call: crate::moss::ToolCall);
    fn on_tool_cancelled(&self, _call_id: &str) {}
    fn on_delegation_event(&self, _event: crate::moss::InboundEvent) {}
}

/// Narrow live voice controller port consumed by desktop and mobile voice runtimes.
pub trait LiveVoicePort: Send + Sync {
    fn grant(&self) -> Result<vibevalley_protocol::VoiceGrant, ApiError>;
    fn moss_line(&self) -> Result<Box<dyn LiveVoiceLine>, ApiError>;
    fn asr_line(&self) -> Result<Box<dyn LiveVoiceLine>, ApiError>;
    fn can_transcribe(&self) -> bool;
    fn transcribe_wav(&self, wav: Vec<u8>) -> VoiceBoxFuture<'static, Result<String, ApiError>>;
    fn polish_transcript(&self, raw: String) -> VoiceBoxFuture<'static, Result<String, ApiError>>;
    fn start(&self, channel: &str, uid: &str) -> Result<vibevalley_protocol::VoiceCall, ApiError>;
    fn heard(&self, agent_id: &str, text: &str, turn: Option<&str>) -> Result<(), ApiError>;
    fn said(&self, agent_id: &str, text: &str) -> Result<(), ApiError>;
    fn stop(&self, agent_id: &str);
}

pub type SharedLiveVoice = Arc<dyn LiveVoicePort>;
