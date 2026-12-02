//! Unified bidirectional WebSocket primitive (`net-ws`) encapsulating `tokio-tungstenite`
//! and `futures-util` behind concrete, non-generic [`WsStream`], [`WsSender`], and [`WsReceiver`].

mod client;
mod driver;

pub use crate::core::IntoBearer;
pub use crate::net::{WsCloseFrame, WsFrame};
pub use client::{WsConnectBuilder, WsError, WsReceiver, WsSender, WsStream, accept, accept_checked, accept_with_headers, connect};
pub use driver::{WsReader, WsWriter};
