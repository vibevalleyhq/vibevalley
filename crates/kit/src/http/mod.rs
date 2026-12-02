//! Outbound HTTP client facade (`net-client`) and always-available UTF-8-safe SSE decoder.

#[cfg(feature = "net-client")]
mod client;
mod sse;

#[cfg(feature = "net-client")]
pub use client::{Client, ClientBuilder, HttpError, Method, RequestBuilder, Response, client, install_tls, loopback_client};
pub use sse::{SseDecoder, SseError, SseEvent};
#[cfg(feature = "net-client")]
pub use sse::{SseDriveError, SseStream, drive_sse_events, drive_sse_lines};
