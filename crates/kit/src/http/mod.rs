//! Outbound async HTTP client facade (`net`) and always-available UTF-8-safe SSE decoder.

#[cfg(feature = "net")]
mod client;
mod sse;

#[cfg(feature = "net")]
pub use crate::core::IntoBearer;
#[cfg(feature = "net")]
pub use client::{
    ByteChunkStream, Client, ClientBuilder, DEFAULT_MAX_BODY_BYTES, DEFAULT_MAX_ERR_BODY_BYTES, HttpError, Method, RequestBuilder, Response, client,
    install_tls, loopback_client,
};
pub use sse::{SseDecoder, SseError, SseEvent};
#[cfg(feature = "net")]
pub use sse::{SseDriveError, SseStream, drive_sse_events, drive_sse_lines};
