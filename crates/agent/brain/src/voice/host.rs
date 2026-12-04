//! Host tool-execution boundary for MOSS Live voice sessions.

use tokio::sync::mpsc;
use vibevalley_oar::BoxFuture;

use super::types::{DispatchedJob, VoiceBackgroundEvent, VoiceToolInvocation, VoiceToolResult, VoiceToolSpec};

/// Domain host adapter that supplies two-tier tools (`Fast` vs `AsyncDispatch`) to MOSS Live.
///
/// `crates/server` implements this trait to connect voice calls to VibeValley's `Orchestrator`,
/// `SessionEngine`, `Board`, `Whiteboard`, and `Media` services.
pub trait VoiceToolHost: Send + Sync {
    /// Declares all tools exposed to the MOSS Live session, tagged with their [`super::VoiceToolTier`].
    fn tools(&self) -> Vec<VoiceToolSpec>;

    /// Executes a [`super::VoiceToolTier::Fast`] tool inline and returns its output directly.
    fn execute_fast<'a>(&'a self, call: &'a VoiceToolInvocation) -> BoxFuture<'a, VoiceToolResult>;

    /// Dispatches a [`super::VoiceToolTier::AsyncDispatch`] job in the background and returns
    /// immediately with a [`DispatchedJob`] handle so voice audio never stalls.
    ///
    /// The background worker pushes progress/completion/failure/question updates to `events`.
    fn dispatch_async<'a>(&'a self, call: VoiceToolInvocation, events: mpsc::Sender<VoiceBackgroundEvent>) -> BoxFuture<'a, Result<DispatchedJob, String>>;
}
