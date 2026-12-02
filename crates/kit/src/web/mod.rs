//! Web server facade (`net-web`) encapsulating `axum`, graceful shutdown serving, and loopback test servers.

mod server;
mod test_server;

pub use axum::{Json, Router, body, extract, handler, http, middleware, response, routing, serve};
pub use server::serve_graceful;
pub use test_server::TestServer;
