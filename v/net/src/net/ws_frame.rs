//! Transport-agnostic WebSocket frame types shared by `kit::ws` (client/loopback) and `kit::web::ws` (server).

/// Reason and status code carried by a WebSocket Close frame.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct WsCloseFrame {
    pub code: u16,
    pub reason: String,
}

/// Incoming WebSocket frame yielded by [`crate::ws::WsStream`] and [`crate::web::ws::ServerWs`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum WsFrame {
    Text(String),
    Binary(Vec<u8>),
    Ping(Vec<u8>),
    Pong(Vec<u8>),
    Close(Option<WsCloseFrame>),
}

impl WsFrame {
    pub fn into_text(self) -> Option<String> {
        match self {
            Self::Text(text) => Some(text),
            _ => None,
        }
    }

    pub fn into_bytes(self) -> Option<Vec<u8>> {
        match self {
            Self::Binary(bytes) | Self::Ping(bytes) | Self::Pong(bytes) => Some(bytes),
            Self::Text(text) => Some(text.into_bytes()),
            Self::Close(_) => None,
        }
    }
}
