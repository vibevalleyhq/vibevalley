use std::time::Duration;

use futures_util::stream::{SplitSink, SplitStream};
use futures_util::{SinkExt as _, StreamExt as _};
use tokio::net::TcpStream;
use tokio_tungstenite::tungstenite::client::IntoClientRequest as _;
use tokio_tungstenite::tungstenite::http::{HeaderName, HeaderValue};
use tokio_tungstenite::tungstenite::protocol::CloseFrame;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;
use tokio_tungstenite::tungstenite::{self, Message};
use tokio_tungstenite::{MaybeTlsStream, WebSocketStream};

use crate::core::Secret;
use crate::net::{WsCloseFrame, WsFrame, install_default_tls};
use crate::process::IntoCancelToken;
use crate::sync::CancellationToken;

type InnerSocket = WebSocketStream<MaybeTlsStream<TcpStream>>;

/// Errors returned while connecting, accepting, sending, or receiving WebSocket frames.
#[derive(Debug, thiserror::Error)]
pub enum WsError {
    #[error("invalid WebSocket URL: {0}")]
    InvalidUrl(String),
    #[error("invalid WebSocket header: {0}")]
    InvalidHeader(String),
    #[error("WebSocket handshake rejected with HTTP {status}")]
    Http { status: u16, body: Vec<u8> },
    #[error("WebSocket operation timed out")]
    Timeout,
    #[error("WebSocket operation cancelled")]
    Cancelled,
    #[error("{0}")]
    Transport(String),
}

impl WsError {
    /// Returns the HTTP rejection status code when the handshake was refused by the server.
    pub fn http_status(&self) -> Option<u16> {
        match self {
            Self::Http { status, .. } => Some(*status),
            _ => None,
        }
    }

    /// Returns the HTTP rejection body decoded lossily as UTF-8, or an empty string for non-HTTP errors.
    pub fn body_lossy(&self) -> String {
        match self {
            Self::Http { body, .. } => String::from_utf8_lossy(body).into_owned(),
            _ => String::new(),
        }
    }
}

/// Starts configuring an outbound WebSocket connection to `url`.
pub fn connect(url: impl Into<String>) -> WsConnectBuilder {
    WsConnectBuilder {
        url: url.into(),
        headers: Vec::new(),
        timeout: None,
        cancel: None,
    }
}

/// Accepts an incoming WebSocket handshake on a loopback or plain TCP stream.
pub async fn accept(stream: TcpStream) -> Result<WsStream, WsError> {
    let ws = tokio_tungstenite::accept_async(MaybeTlsStream::Plain(stream))
        .await
        .map_err(|err| WsError::Transport(err.to_string()))?;
    Ok(WsStream(ws))
}

/// Accepts an incoming WebSocket handshake while validating `(path, headers)`.
/// Return `Err((http_status, body))` to reject the handshake with an HTTP error response.
pub async fn accept_checked<F>(stream: TcpStream, check: F) -> Result<WsStream, WsError>
where
    F: FnOnce(&str, &[(String, String)]) -> Result<(), (u16, String)> + Unpin,
{
    #[allow(clippy::result_large_err, reason = "tungstenite handshake callback requires ErrorResponse")]
    let ws = tokio_tungstenite::accept_hdr_async(
        MaybeTlsStream::Plain(stream),
        |req: &tungstenite::handshake::server::Request, res: tungstenite::handshake::server::Response| {
            let path = req.uri().path();
            let headers: Vec<(String, String)> = req
                .headers()
                .iter()
                .map(|(k, v)| (k.as_str().to_ascii_lowercase(), v.to_str().unwrap_or_default().to_owned()))
                .collect();
            match check(path, &headers) {
                Ok(()) => Ok(res),
                Err((status, body)) => {
                    let mut err = tungstenite::handshake::server::ErrorResponse::new(Some(body));
                    if let Ok(code) = tungstenite::http::StatusCode::from_u16(status) {
                        *err.status_mut() = code;
                    }
                    Err(err)
                }
            }
        },
    )
    .await
    .map_err(|err| WsError::Transport(err.to_string()))?;
    Ok(WsStream(ws))
}

/// Accepts an incoming WebSocket handshake while inspecting request headers (`(lowercase_name, value)`).
pub async fn accept_with_headers<F>(stream: TcpStream, inspect: F) -> Result<WsStream, WsError>
where
    F: FnOnce(&[(String, String)]) + Unpin,
{
    accept_checked(stream, |_, headers| {
        inspect(headers);
        Ok(())
    })
    .await
}

/// Fluent outbound WebSocket connection builder.
pub struct WsConnectBuilder {
    url: String,
    headers: Vec<(String, String)>,
    timeout: Option<Duration>,
    cancel: Option<CancellationToken>,
}

impl WsConnectBuilder {
    /// Attaches an `Authorization: Bearer <token>` header when `token` is non-empty.
    pub fn bearer(mut self, token: &str) -> Self {
        if !token.is_empty() {
            self.headers.push(("Authorization".into(), format!("Bearer {token}")));
        }
        self
    }

    /// Attaches an `Authorization: Bearer <token>` header when `token` is `Some` and non-empty.
    pub fn bearer_opt(self, token: Option<&str>) -> Self {
        match token {
            Some(tok) => self.bearer(tok),
            None => self,
        }
    }

    /// Attaches an `Authorization: Bearer <token>` header when `token` is non-empty.
    pub fn bearer_token(self, token: &Secret) -> Self {
        self.bearer(token.expose())
    }

    /// Attaches an `Authorization: Bearer <token>` header from a trimmed [`Secret`] when non-empty.
    pub fn bearer_secret(self, secret: &Secret) -> Self {
        self.bearer(secret.expose().trim())
    }

    /// Attaches an `Authorization: Bearer <token>` header when `token` is `Some` and non-empty.
    pub fn bearer_token_opt(self, token: Option<&Secret>) -> Self {
        match token {
            Some(tok) => self.bearer_token(tok),
            None => self,
        }
    }

    /// Attaches an arbitrary HTTP handshake header.
    pub fn header(mut self, name: impl Into<String>, value: impl Into<String>) -> Self {
        self.headers.push((name.into(), value.into()));
        self
    }

    /// Caps the WebSocket handshake duration.
    pub fn timeout(mut self, timeout: Duration) -> Self {
        self.timeout = Some(timeout);
        self
    }

    /// Cancels the handshake when `token` is triggered.
    pub fn cancel(mut self, token: impl IntoCancelToken) -> Self {
        self.cancel = Some(token.into_cancel_token());
        self
    }

    /// Performs the WebSocket handshake and returns a concrete [`WsStream`].
    pub async fn connect(self) -> Result<WsStream, WsError> {
        install_default_tls();
        let mut request = self.url.as_str().into_client_request().map_err(|err| WsError::InvalidUrl(err.to_string()))?;
        for (name, value) in self.headers {
            let header_name = HeaderName::from_bytes(name.as_bytes()).map_err(|err| WsError::InvalidHeader(err.to_string()))?;
            let header_value = HeaderValue::from_str(&value).map_err(|err| WsError::InvalidHeader(err.to_string()))?;
            request.headers_mut().insert(header_name, header_value);
        }

        let handshake = async {
            match tokio_tungstenite::connect_async(request).await {
                Ok((ws, _)) => Ok(WsStream(ws)),
                Err(tungstenite::Error::Http(resp)) => Err(WsError::Http {
                    status: resp.status().as_u16(),
                    body: resp.body().as_deref().unwrap_or_default().to_vec(),
                }),
                Err(err) => Err(WsError::Transport(err.to_string())),
            }
        };

        match (self.cancel.as_ref(), self.timeout) {
            (Some(token), Some(dur)) => tokio::select! {
                biased;
                () = token.cancelled() => Err(WsError::Cancelled),
                res = tokio::time::timeout(dur, handshake) => res.map_err(|_| WsError::Timeout)?,
            },
            (Some(token), None) => tokio::select! {
                biased;
                () = token.cancelled() => Err(WsError::Cancelled),
                res = handshake => res,
            },
            (None, Some(dur)) => tokio::time::timeout(dur, handshake).await.map_err(|_| WsError::Timeout)?,
            (None, None) => handshake.await,
        }
    }
}

fn convert_incoming(msg: Message) -> Option<WsFrame> {
    match msg {
        Message::Text(text) => Some(WsFrame::Text(text.as_str().to_owned())),
        Message::Binary(bytes) => Some(WsFrame::Binary(bytes.to_vec())),
        Message::Ping(bytes) => Some(WsFrame::Ping(bytes.to_vec())),
        Message::Pong(bytes) => Some(WsFrame::Pong(bytes.to_vec())),
        Message::Close(frame) => Some(WsFrame::Close(frame.map(|f| WsCloseFrame {
            code: u16::from(f.code),
            reason: f.reason.as_str().to_owned(),
        }))),
        Message::Frame(_) => None,
    }
}

/// Concrete bidirectional WebSocket stream (both outbound client and loopback-accepted server).
pub struct WsStream(InnerSocket);

impl std::fmt::Debug for WsStream {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("WsStream").finish_non_exhaustive()
    }
}

/// Write half returned by [`WsStream::split`].
pub struct WsSender(SplitSink<InnerSocket, Message>);

/// Read half returned by [`WsStream::split`].
pub struct WsReceiver(SplitStream<InnerSocket>);

impl WsStream {
    pub async fn send_text(&mut self, text: impl Into<String>) -> Result<(), WsError> {
        self.0
            .send(Message::Text(text.into().into()))
            .await
            .map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn send_binary(&mut self, bytes: impl Into<Vec<u8>>) -> Result<(), WsError> {
        self.0
            .send(Message::Binary(bytes.into().into()))
            .await
            .map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn send_ping(&mut self, payload: impl Into<Vec<u8>>) -> Result<(), WsError> {
        self.0
            .send(Message::Ping(payload.into().into()))
            .await
            .map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn send_pong(&mut self, payload: impl Into<Vec<u8>>) -> Result<(), WsError> {
        self.0
            .send(Message::Pong(payload.into().into()))
            .await
            .map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn send_json<T: serde::Serialize + ?Sized>(&mut self, value: &T) -> Result<(), WsError> {
        let text = serde_json::to_string(value).map_err(|e| WsError::Transport(e.to_string()))?;
        self.send_text(text).await
    }

    pub async fn send_frame(&mut self, frame: WsFrame) -> Result<(), WsError> {
        match frame {
            WsFrame::Text(text) => self.send_text(text).await,
            WsFrame::Binary(bytes) => self.send_binary(bytes).await,
            WsFrame::Ping(payload) => self.send_ping(payload).await,
            WsFrame::Pong(payload) => self.send_pong(payload).await,
            WsFrame::Close(Some(cf)) => self.close_with(cf.code, cf.reason).await,
            WsFrame::Close(None) => self.close().await,
        }
    }

    pub async fn close(&mut self) -> Result<(), WsError> {
        self.0.close(None).await.map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn close_with(&mut self, code: u16, reason: impl Into<String>) -> Result<(), WsError> {
        let frame = CloseFrame {
            code: CloseCode::from(code),
            reason: reason.into().into(),
        };
        self.0.close(Some(frame)).await.map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn flush(&mut self) -> Result<(), WsError> {
        self.0.flush().await.map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn recv(&mut self) -> Option<Result<WsFrame, WsError>> {
        loop {
            match self.0.next().await? {
                Ok(msg) => {
                    if let Some(frame) = convert_incoming(msg) {
                        return Some(Ok(frame));
                    }
                }
                Err(err) => return Some(Err(WsError::Transport(err.to_string()))),
            }
        }
    }

    pub fn split(self) -> (WsSender, WsReceiver) {
        let (tx, rx) = self.0.split();
        (WsSender(tx), WsReceiver(rx))
    }
}

impl WsSender {
    pub async fn send_text(&mut self, text: impl Into<String>) -> Result<(), WsError> {
        self.0
            .send(Message::Text(text.into().into()))
            .await
            .map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn send_binary(&mut self, bytes: impl Into<Vec<u8>>) -> Result<(), WsError> {
        self.0
            .send(Message::Binary(bytes.into().into()))
            .await
            .map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn send_ping(&mut self, payload: impl Into<Vec<u8>>) -> Result<(), WsError> {
        self.0
            .send(Message::Ping(payload.into().into()))
            .await
            .map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn send_pong(&mut self, payload: impl Into<Vec<u8>>) -> Result<(), WsError> {
        self.0
            .send(Message::Pong(payload.into().into()))
            .await
            .map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn send_json<T: serde::Serialize + ?Sized>(&mut self, value: &T) -> Result<(), WsError> {
        let text = serde_json::to_string(value).map_err(|e| WsError::Transport(e.to_string()))?;
        self.send_text(text).await
    }

    pub async fn send_frame(&mut self, frame: WsFrame) -> Result<(), WsError> {
        match frame {
            WsFrame::Text(text) => self.send_text(text).await,
            WsFrame::Binary(bytes) => self.send_binary(bytes).await,
            WsFrame::Ping(payload) => self.send_ping(payload).await,
            WsFrame::Pong(payload) => self.send_pong(payload).await,
            WsFrame::Close(Some(cf)) => self.close_with(cf.code, cf.reason).await,
            WsFrame::Close(None) => self.close().await,
        }
    }

    pub async fn close(&mut self) -> Result<(), WsError> {
        self.0.send(Message::Close(None)).await.map_err(|e| WsError::Transport(e.to_string()))?;
        self.0.flush().await.map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn close_with(&mut self, code: u16, reason: impl Into<String>) -> Result<(), WsError> {
        let frame = CloseFrame {
            code: CloseCode::from(code),
            reason: reason.into().into(),
        };
        self.0.send(Message::Close(Some(frame))).await.map_err(|e| WsError::Transport(e.to_string()))?;
        self.0.flush().await.map_err(|e| WsError::Transport(e.to_string()))
    }

    pub async fn flush(&mut self) -> Result<(), WsError> {
        self.0.flush().await.map_err(|e| WsError::Transport(e.to_string()))
    }
}

impl WsReceiver {
    pub async fn recv(&mut self) -> Option<Result<WsFrame, WsError>> {
        loop {
            match self.0.next().await? {
                Ok(msg) => {
                    if let Some(frame) = convert_incoming(msg) {
                        return Some(Ok(frame));
                    }
                }
                Err(err) => return Some(Err(WsError::Transport(err.to_string()))),
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _};
    use tokio::net::TcpListener;

    use super::*;

    #[tokio::test]
    async fn loopback_ws_roundtrips_text_binary_split_and_close_code() {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();

        let server = tokio::spawn(async move {
            let (tcp, _) = listener.accept().await.unwrap();
            let mut ws = accept(tcp).await.unwrap();
            assert_eq!(ws.recv().await.unwrap().unwrap(), WsFrame::Text("hello".into()));
            assert_eq!(ws.recv().await.unwrap().unwrap(), WsFrame::Binary(vec![1, 2, 3]));
            ws.send_text("world").await.unwrap();
            ws.close_with(1008, "policy").await.unwrap();
        });

        let client = connect(format!("ws://{addr}"))
            .bearer_token(&Secret::new("tok"))
            .header("X-Client", "test")
            .timeout(Duration::from_secs(5))
            .connect()
            .await
            .unwrap();
        let (mut tx, mut rx) = client.split();
        tx.send_text("hello").await.unwrap();
        tx.send_binary(vec![1, 2, 3]).await.unwrap();

        assert_eq!(rx.recv().await.unwrap().unwrap(), WsFrame::Text("world".into()));
        assert_eq!(
            rx.recv().await.unwrap().unwrap(),
            WsFrame::Close(Some(WsCloseFrame {
                code: 1008,
                reason: "policy".into(),
            }))
        );
        server.await.unwrap();
    }

    #[tokio::test]
    async fn handshake_http_rejection_returns_typed_status_and_body() {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();

        let server = tokio::spawn(async move {
            let (mut tcp, _) = listener.accept().await.unwrap();
            let mut buf = [0u8; 512];
            let _ = tcp.read(&mut buf).await;
            let _ = tcp.write_all(b"HTTP/1.1 401 Unauthorized\r\nContent-Length: 6\r\n\r\ndenied").await;
        });

        let err = connect(format!("ws://{addr}")).connect().await.expect_err("must fail");
        assert_eq!(err.http_status(), Some(401));
        assert_eq!(err.body_lossy(), "denied");
        server.await.unwrap();
    }

    #[tokio::test]
    async fn pre_cancelled_connect_short_circuits() {
        let cancel = CancellationToken::new();
        cancel.cancel();
        let err = connect("ws://127.0.0.1:1").cancel(&cancel).connect().await.expect_err("must cancel");
        assert!(matches!(err, WsError::Cancelled));
    }
}
