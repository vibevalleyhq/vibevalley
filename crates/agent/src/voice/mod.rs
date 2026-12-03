//! First-class full-duplex `VoiceAgent` and `VoiceLoop` built on `vibevalley-realtime` (MOSS Live).
//!
//! Design:
//! - **Dual input channels**: foreground MOSS Live realtime stream (audio, transcripts, barge-in,
//!   tool calls, viewport context) + background `mpsc` event channel (`VoiceBackgroundEvent`) that
//!   injects concise spoken updates back into the live session via `session.commentary.append`.
//! - **Two-tier tool classification**:
//!   - [`VoiceToolTier::Fast`]: low-latency synchronous execution returning directly to MOSS Live.
//!   - [`VoiceToolTier::AsyncDispatch`]: returns an immediate `dispatched` ack so voice never
//!     stalls, while tracking a background job with `steer` and `cancel` handles.
//! - **Clean host/transport boundaries** ([`VoiceToolHost`], [`VoiceTransport`]) so `crates/server`
//!   plugs in real domain services while `crates/agent` unit-tests the full loop offline.

pub mod agent;
pub mod host;
pub mod transport;
pub mod types;

pub use agent::{VoiceAgent, VoiceAgentConfig, VoiceLoop};
pub use host::VoiceToolHost;
pub use transport::{MossLiveTransport, VoiceTransport};
pub use types::{
    DispatchedJob, VoiceBackgroundEvent, VoiceControl, VoiceError, VoiceLoopEvent, VoiceLoopOutcome, VoiceToolInvocation, VoiceToolResult, VoiceToolSpec,
    VoiceToolTier, VoiceViewportContext,
};
