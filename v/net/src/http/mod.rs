//! Outbound async HTTP client facade (`net`) and always-available UTF-8-safe SSE decoder.

mod client;
mod sse;

pub use client::{
    ByteChunkStream, Client, ClientBuilder, DEFAULT_MAX_BODY_BYTES, DEFAULT_MAX_ERR_BODY_BYTES, HttpError, Method, RequestBuilder, Response, client,
    install_tls, loopback_client,
};
pub use sse::{SseDecoder, SseError, SseEvent};
pub use sse::{SseDriveError, SseStream, drive_sse_events, drive_sse_lines};
pub use v_core::core::IntoBearer;
