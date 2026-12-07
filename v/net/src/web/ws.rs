//! Server-side WebSocket adapter (`net`) wrapping `axum::extract::ws::WebSocket`
//! with concrete `ServerWs` / `ServerWsSender` / `ServerWsReceiver` methods so callers
//! never import `futures_util::{SinkExt, StreamExt}`.

use axum::extract::ws::{CloseFrame, Message, WebSocket};
use futures_util::stream::{SplitSink, SplitStream};
use futures_util::{SinkExt as _, StreamExt as _};

pub use crate::net::{WsCloseFrame, WsFrame};

fn convert_incoming(msg: Message) -> WsFrame {
    match msg {
        Message::Text(text) => WsFrame::Text(text.as_str().to_owned()),
        Message::Binary(bytes) => WsFrame::Binary(bytes.to_vec()),
        Message::Ping(bytes) => WsFrame::Ping(bytes.to_vec()),
        Message::Pong(bytes) => WsFrame::Pong(bytes.to_vec()),
        Message::Close(frame) => WsFrame::Close(frame.map(|f| WsCloseFrame {
            code: f.code,
            reason: f.reason.as_str().to_owned(),
        })),
    }
}

/// Concrete server-side WebSocket wrapper over `axum::extract::ws::WebSocket`.
pub struct ServerWs(WebSocket);

/// Write half returned by [`ServerWs::split`].
pub struct ServerWsSender(SplitSink<WebSocket, Message>);

/// Read half returned by [`ServerWs::split`].
pub struct ServerWsReceiver(SplitStream<WebSocket>);

impl ServerWs {
    pub fn new(socket: WebSocket) -> Self {
        Self(socket)
    }

    pub fn split(self) -> (ServerWsSender, ServerWsReceiver) {
        let (tx, rx) = self.0.split();
        (ServerWsSender(tx), ServerWsReceiver(rx))
    }
}

/// Error raised by server-side WebSocket send/receive operations.
#[derive(Debug, thiserror::Error)]
#[error("websocket error: {0}")]
pub struct ServerWsError(#[from] pub axum::Error);

impl ServerWsSender {
    pub async fn send_text(&mut self, text: impl Into<String>) -> Result<(), ServerWsError> {
        self.0.send(Message::Text(text.into().into())).await.map_err(ServerWsError)
    }

    pub async fn send_binary(&mut self, bytes: impl Into<Vec<u8>>) -> Result<(), ServerWsError> {
        self.0.send(Message::Binary(bytes.into().into())).await.map_err(ServerWsError)
    }

    pub async fn send_pong(&mut self, payload: impl Into<Vec<u8>>) -> Result<(), ServerWsError> {
        self.0.send(Message::Pong(payload.into().into())).await.map_err(ServerWsError)
    }

    pub async fn close(&mut self) -> Result<(), ServerWsError> {
        self.0.send(Message::Close(None)).await.map_err(ServerWsError)
    }

    pub async fn close_with(&mut self, code: u16, reason: impl Into<String>) -> Result<(), ServerWsError> {
        let frame = CloseFrame {
            code,
            reason: reason.into().into(),
        };
        self.0.send(Message::Close(Some(frame))).await.map_err(ServerWsError)
    }
}

impl ServerWsReceiver {
    pub async fn recv(&mut self) -> Option<Result<WsFrame, ServerWsError>> {
        self.0.next().await.map(|res| res.map(convert_incoming).map_err(ServerWsError))
    }
}
