//! Web server facade (`net-web`) encapsulating `axum`, SSE channel adapters, server WebSockets,
//! graceful shutdown serving, and loopback test servers.

pub mod pipeline;
mod server;
pub mod sse;
mod test_server;
pub mod ws;

pub use axum::{Json, Router, body, extract, handler, http, middleware, response, routing, serve};
pub use pipeline::{BoxFuture, Middleware, Next, Pipeline};
pub use server::serve_graceful;
pub use test_server::TestServer;
