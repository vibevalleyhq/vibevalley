//! VibeValley's wire protocol and home directory conventions.
//! Every wire type serializes to exact camelCase JSON matching `packages/protocol`.

pub mod contract;
pub mod envelope;
mod ext;
pub mod home;
#[cfg(feature = "host")]
mod host_api;
pub mod mcp_schema;
mod native;
pub mod relay;
pub mod resource;
pub mod secret;
#[cfg(feature = "ts-gen")]
pub mod typescript;
pub mod vdp;
pub mod wire;

pub use contract::*;
pub use envelope::*;
pub use ext::*;
#[cfg(feature = "host")]
pub use host_api::*;
pub use mcp_schema::mcp_input_schema;
pub use native::*;
pub use resource::*;
pub use secret::Secret;
pub use vdp::*;
pub use wire::*;
