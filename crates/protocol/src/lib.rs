//! VibeValley's wire protocol.
//! Every wire type serializes to exact camelCase JSON matching `packages/protocol`.

pub mod contract;
pub mod envelope;
mod ext;
mod host_api;
mod native;
pub mod relay;
pub mod resource;
pub mod secret;
pub mod trace;
#[cfg(feature = "ts-gen")]
pub mod typescript;
pub mod vdp;
pub mod wire;

pub use contract::*;
pub use envelope::*;
pub use ext::*;
pub use host_api::*;
pub use native::*;
pub use resource::*;
pub use secret::Secret;
pub use trace::{is_valid_trace_id, new_trace_id, normalize_trace_id};
pub use vdp::*;
pub use wire::*;
