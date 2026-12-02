//! Web server facade (`net-web`) encapsulating `axum`, SSE channel adapters, server WebSockets,
//! graceful shutdown serving, and loopback test servers.

mod server;
pub mod sse;
mod test_server;
pub mod ws;

pub use axum::{Json, Router, body, extract, handler, http, middleware, response, routing, serve};
pub use server::serve_graceful;
pub use test_server::TestServer;
