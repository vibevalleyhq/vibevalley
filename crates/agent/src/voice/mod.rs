//! Shared voice tool-host contract and domain types for MOSS Live voice sessions.
//!
//! - **Two-tier tool classification**:
//!   - [`VoiceToolTier::Fast`]: low-latency synchronous execution returning directly to MOSS Live.
//!   - [`VoiceToolTier::AsyncDispatch`]: returns an immediate `dispatched` ack so voice never
//!     stalls, pushing background completion/failure updates via [`VoiceBackgroundEvent`].

pub mod host;
pub mod types;

pub use host::VoiceToolHost;
pub use types::{DispatchedJob, VoiceBackgroundEvent, VoiceToolInvocation, VoiceToolResult, VoiceToolSpec, VoiceToolTier, VoiceViewportContext};
