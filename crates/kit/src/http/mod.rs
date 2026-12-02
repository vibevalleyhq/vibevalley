//! Outbound HTTP client facade (`net-client`), blocking test client (`net-client-blocking`),
//! and always-available UTF-8-safe SSE decoder.

#[cfg(feature = "net-client-blocking")]
pub mod blocking;
#[cfg(feature = "net-client")]
mod client;
mod sse;

#[cfg(feature = "net-client")]
pub use crate::core::IntoBearer;
#[cfg(feature = "net-client")]
pub use client::{
    ByteChunkStream, Client, ClientBuilder, DEFAULT_MAX_BODY_BYTES, DEFAULT_MAX_ERR_BODY_BYTES, HttpError, Method, RequestBuilder, Response, client,
    install_tls, loopback_client,
};
pub use sse::{SseDecoder, SseError, SseEvent};
#[cfg(feature = "net-client")]
pub use sse::{SseDriveError, SseStream, drive_sse_events, drive_sse_lines};
