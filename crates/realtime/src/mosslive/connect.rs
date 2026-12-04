//! WebSocket connection and socket attachment helpers for MOSS Live client delegation
//! (`attach_delegation` and `connect_live`).

use std::time::Duration;

use tokio::sync::{mpsc, oneshot};
use tokio::task::JoinHandle;
use vibevalley_kit::core::Secret;
use vibevalley_kit::sync::CancellationToken;
use vibevalley_kit::task::{spawn, timeout};
use vibevalley_kit::ws::{WsCloseFrame, WsError, WsFrame, WsStream};

use super::bridge::{DelegationBridge, RunnerOptions, sender_fn};
use super::error::{LiveError, LiveErrorCode};
use super::protocol::{InboundEvent, MemoryScope, OutboundFrame, decode_inbound};

const DEFAULT_CONNECT_TIMEOUT: Duration = Duration::from_secs(15);

/// Configuration for [`connect_live`] (mirrors `@mossai/mosslive`'s `connectLive`).
pub struct ConnectOptions {
    /// Base WebSocket URL (`wss://api.mosi.cn/v1/realtime` or loopback `ws://` for local tests).
    /// Must not embed credentials, query parameters, or fragments.
    pub url: String,
    /// MOSS platform API key sent strictly in the `Authorization: Bearer` handshake header.
    pub api_key: Secret,
    /// Optional model query parameter (e.g. `"moss-live-1.0"` or a snapshot/newer model id).
    pub model: Option<String>,
    /// Optional stable end-user id query parameter (required when `memory_scope == Some(MemoryScope::User)`).
    pub user: Option<String>,
    /// Optional existing session id to resume (must have been created with `delegation: client`).
    pub session_id: Option<String>,
    /// Optional memory scope (`session` or `user`).
    pub memory_scope: Option<MemoryScope>,
    /// Timeout covering WebSocket handshake + `attach_session` confirmation; default `15s`.
    pub connect_timeout: Duration,
    /// Delegation bridge and runner configuration.
    pub runner: RunnerOptions,
}

impl ConnectOptions {
    pub fn new(url: impl Into<String>, api_key: Secret, runner: RunnerOptions) -> Self {
        Self {
            url: url.into(),
            api_key,
            model: None,
            user: None,
            session_id: None,
            memory_scope: None,
            connect_timeout: DEFAULT_CONNECT_TIMEOUT,
            runner,
        }
    }

    pub fn with_model(mut self, model: impl Into<String>) -> Self {
        self.model = Some(model.into());
        self
    }

    pub fn with_user(mut self, user: impl Into<String>) -> Self {
        self.user = Some(user.into());
        self
    }

    pub fn with_session_id(mut self, session_id: impl Into<String>) -> Self {
        self.session_id = Some(session_id.into());
        self
    }

    pub fn with_memory_scope(mut self, scope: MemoryScope) -> Self {
        self.memory_scope = Some(scope);
        self
    }

    pub fn with_connect_timeout(mut self, timeout: Duration) -> Self {
        self.connect_timeout = timeout;
        self
    }
}

/// Validates and assembles the MOSS Live connection URL per `@mossai/mosslive` rules:
/// only `wss://` or loopback `ws://` (`localhost`, `127.0.0.1`, `[::1]`), with no embedded
/// credentials, pre-existing query string, or fragment.
pub fn build_connect_url(raw_url: &str, model: Option<&str>, user: Option<&str>) -> Result<String, LiveError> {
    let mut parsed = url::Url::parse(raw_url).map_err(|_| LiveError::new(LiveErrorCode::PublicWssUrlRequired))?;
    let is_loopback_ws = parsed.scheme() == "ws" && matches!(parsed.host_str(), Some("localhost" | "127.0.0.1" | "[::1]"));
    if (parsed.scheme() != "wss" && !is_loopback_ws)
        || !parsed.username().is_empty()
        || parsed.password().is_some()
        || parsed.query().is_some()
        || parsed.fragment().is_some()
    {
        return Err(LiveError::new(LiveErrorCode::PublicWssUrlRequired));
    }
    if model.is_some() || user.is_some() {
        let mut q = parsed.query_pairs_mut();
        if let Some(m) = model
            && !m.is_empty()
        {
            q.append_pair("model", m);
        }
        if let Some(u) = user
            && !u.is_empty()
        {
            q.append_pair("user", u);
        }
    }
    Ok(parsed.into())
}

fn validate_api_key(key: &Secret) -> Result<(), LiveError> {
    let raw = key.expose();
    if raw.is_empty() || raw.contains('\r') || raw.contains('\n') {
        return Err(LiveError::new(LiveErrorCode::ApiKeyRequired));
    }
    Ok(())
}

enum SocketWrite {
    Text {
        payload: String,
        reply: oneshot::Sender<Result<(), LiveError>>,
    },
    Binary {
        payload: Vec<u8>,
        reply: oneshot::Sender<Result<(), LiveError>>,
    },
    Close {
        reply: oneshot::Sender<()>,
    },
}

/// Thread-safe handle for sending voice, media, or control frames over a shared MOSS Live socket.
#[derive(Clone)]
pub struct SocketSender {
    tx: mpsc::UnboundedSender<SocketWrite>,
}

impl SocketSender {
    pub async fn send_text(&self, payload: impl Into<String>) -> Result<(), LiveError> {
        let (reply, rx) = oneshot::channel();
        self.tx
            .send(SocketWrite::Text {
                payload: payload.into(),
                reply,
            })
            .map_err(|_| LiveError::new(LiveErrorCode::ConnectionClosed))?;
        rx.await.map_err(|_| LiveError::new(LiveErrorCode::ConnectionClosed))?
    }

    pub async fn send_binary(&self, payload: Vec<u8>) -> Result<(), LiveError> {
        let (reply, rx) = oneshot::channel();
        self.tx
            .send(SocketWrite::Binary { payload, reply })
            .map_err(|_| LiveError::new(LiveErrorCode::ConnectionClosed))?;
        rx.await.map_err(|_| LiveError::new(LiveErrorCode::ConnectionClosed))?
    }

    pub async fn send_frame(&self, frame: &OutboundFrame) -> Result<(), LiveError> {
        self.send_text(frame.to_json()).await
    }

    pub async fn close_socket(&self) {
        let (reply, rx) = oneshot::channel();
        if self.tx.send(SocketWrite::Close { reply }).is_ok()
            && let Err(err) = rx.await
        {
            tracing::debug!(error = %err, "mosslive socket writer stopped before acknowledging close");
        }
    }
}

async fn close_bridge_logged(bridge: &DelegationBridge, reason: &str) {
    if let Err(err) = bridge.close().await {
        tracing::warn!(reason, error = %err, "failed to close mosslive delegation bridge");
    }
}

async fn close_stream_logged(stream: &mut WsStream, reason: &str) {
    if let Err(err) = stream.close().await {
        tracing::warn!(reason, error = %err, "failed to close mosslive websocket stream");
    }
}

/// Non-delegation frames forwarded to the application so audio, video, transcripts,
/// and foreground tools continue working seamlessly on the same WebSocket.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PassthroughFrame {
    Text(String),
    Binary(Vec<u8>),
    Closed(Option<WsCloseFrame>),
}

/// Live WebSocket attached to a [`DelegationBridge`], exposing shared send and passthrough receive channels.
pub struct AttachedDelegation {
    pub bridge: DelegationBridge,
    pub sender: SocketSender,
    pub passthrough: mpsc::UnboundedReceiver<PassthroughFrame>,
    pump_cancel: CancellationToken,
    reader_task: JoinHandle<()>,
    writer_task: JoinHandle<()>,
}

impl AttachedDelegation {
    /// Stops listening for new delegation frames and closes the bridge (awaiting runner settlement).
    /// Does not close the underlying socket automatically unless [`Self::close_all`] is called.
    pub async fn close_bridge(&self) -> Result<(), LiveError> {
        self.pump_cancel.cancel();
        self.bridge.close().await
    }

    /// Closes both the WebSocket and the delegation bridge.
    pub async fn close_all(&self) -> Result<(), LiveError> {
        self.pump_cancel.cancel();
        self.sender.close_socket().await;
        let res = self.bridge.close().await;
        self.reader_task.abort();
        self.writer_task.abort();
        res
    }
}

/// Attaches a [`DelegationBridge`] onto an already-open [`WsStream`].
///
/// Delegation frames (`session_attached`, `session.delegation.*`, `session.*.appended`,
/// and matching `error` frames) are handled by the bridge; all binary frames and unrelated
/// JSON text frames are forwarded unchanged through [`AttachedDelegation::passthrough`].
pub fn attach_delegation(stream: WsStream, options: RunnerOptions, session_id: Option<String>) -> Result<AttachedDelegation, LiveError> {
    attach_delegation_with_backlog(stream, options, session_id, Vec::new())
}

fn attach_delegation_with_backlog(
    stream: WsStream,
    options: RunnerOptions,
    session_id: Option<String>,
    backlog: Vec<PassthroughFrame>,
) -> Result<AttachedDelegation, LiveError> {
    let on_error = options.on_error.clone();
    let (write_tx, mut write_rx) = mpsc::unbounded_channel::<SocketWrite>();
    let sender = SocketSender { tx: write_tx };
    let bridge_sender = {
        let sender = sender.clone();
        sender_fn(move |frame| {
            let sender = sender.clone();
            async move { sender.send_frame(&frame).await }
        })
    };
    let bridge = DelegationBridge::new(options, session_id, bridge_sender)?;
    let (passthrough_tx, passthrough_rx) = mpsc::unbounded_channel::<PassthroughFrame>();
    for item in backlog {
        let _ = passthrough_tx.send(item);
    }

    let (mut ws_sender, mut ws_receiver) = stream.split();
    let pump_cancel = CancellationToken::new();

    let writer_task = spawn(async move {
        while let Some(cmd) = write_rx.recv().await {
            match cmd {
                SocketWrite::Text { payload, reply } => {
                    let res = ws_sender
                        .send_text(payload)
                        .await
                        .map_err(|e| LiveError::with_detail(LiveErrorCode::SendFailed, e.to_string()));
                    let _ = reply.send(res);
                }
                SocketWrite::Binary { payload, reply } => {
                    let res = ws_sender
                        .send_binary(payload)
                        .await
                        .map_err(|e| LiveError::with_detail(LiveErrorCode::SendFailed, e.to_string()));
                    let _ = reply.send(res);
                }
                SocketWrite::Close { reply } => {
                    match timeout(Duration::from_millis(500), ws_sender.close()).await {
                        Ok(Ok(())) => {}
                        Ok(Err(err)) => tracing::warn!(error = %err, "mosslive websocket close failed"),
                        Err(_) => tracing::warn!("mosslive websocket close timed out after 500ms"),
                    }
                    let _ = reply.send(());
                    break;
                }
            }
        }
    });

    let reader_bridge = bridge.clone();
    let reader_cancel = pump_cancel.clone();
    let reader_task = spawn(async move {
        loop {
            let next = tokio::select! {
                biased;
                () = reader_cancel.cancelled() => break,
                frame = ws_receiver.recv() => frame,
            };
            match next {
                Some(Ok(WsFrame::Text(raw))) => match reader_bridge.handle_text(&raw) {
                    Ok(true) => {}
                    Ok(false) => {
                        let _ = passthrough_tx.send(PassthroughFrame::Text(raw));
                    }
                    Err(_) => {
                        if let Some(observer) = &on_error {
                            observer(LiveError::new(LiveErrorCode::InvalidPublicEvent));
                        }
                        close_bridge_logged(&reader_bridge, "invalid_public_event").await;
                        break;
                    }
                },
                Some(Ok(WsFrame::Binary(bytes))) => {
                    let _ = passthrough_tx.send(PassthroughFrame::Binary(bytes));
                }
                Some(Ok(WsFrame::Ping(_) | WsFrame::Pong(_))) => {}
                Some(Ok(WsFrame::Close(frame))) => {
                    let _ = passthrough_tx.send(PassthroughFrame::Closed(frame));
                    close_bridge_logged(&reader_bridge, "ws_close_frame").await;
                    break;
                }
                None => {
                    let _ = passthrough_tx.send(PassthroughFrame::Closed(None));
                    close_bridge_logged(&reader_bridge, "ws_eof").await;
                    break;
                }
                Some(Err(_)) => {
                    if let Some(observer) = &on_error {
                        observer(LiveError::new(LiveErrorCode::ConnectionFailed));
                    }
                    close_bridge_logged(&reader_bridge, "ws_read_error").await;
                    break;
                }
            }
        }
    });

    Ok(AttachedDelegation {
        bridge,
        sender,
        passthrough: passthrough_rx,
        pump_cancel,
        reader_task,
        writer_task,
    })
}

/// Active MOSS Live connection created by [`connect_live`] with `delegation: { type: "client" }`.
pub struct LiveConnection {
    pub session_id: String,
    pub attached: AttachedDelegation,
}

impl LiveConnection {
    pub fn bridge(&self) -> &DelegationBridge {
        &self.attached.bridge
    }

    pub fn sender(&self) -> &SocketSender {
        &self.attached.sender
    }

    pub fn passthrough_mut(&mut self) -> &mut mpsc::UnboundedReceiver<PassthroughFrame> {
        &mut self.attached.passthrough
    }

    /// Closes the WebSocket connection and delegation bridge cleanly.
    pub async fn close(&self) -> Result<(), LiveError> {
        self.attached.close_all().await
    }
}

/// Opens a single MOSS Live WebSocket with `delegation: { type: "client" }`, waits for
/// `session_attached` confirmation, and returns the attached [`LiveConnection`].
pub async fn connect_live(options: ConnectOptions) -> Result<LiveConnection, LiveError> {
    let full_url = build_connect_url(&options.url, options.model.as_deref(), options.user.as_deref())?;
    validate_api_key(&options.api_key)?;
    if options.connect_timeout.is_zero() {
        return Err(LiveError::new(LiveErrorCode::InvalidConnectTimeout));
    }
    options.runner.validate()?;

    let mut stream = vibevalley_kit::ws::connect(&full_url)
        .bearer(&options.api_key)
        .timeout(options.connect_timeout)
        .connect()
        .await
        .map_err(|err| match err {
            WsError::Timeout => LiveError::new(LiveErrorCode::AttachTimeout),
            WsError::Http { status, .. } => LiveError::with_detail(LiveErrorCode::ConnectionFailed, format!("HTTP {status}")),
            other => LiveError::with_detail(LiveErrorCode::ConnectionFailed, other.to_string()),
        })?;

    let attach_frame = OutboundFrame::AttachSession {
        session_id: options.session_id.clone(),
        memory_scope: options.memory_scope,
        delegation: (),
    };
    if let Err(err) = stream.send_text(attach_frame.to_json()).await {
        close_stream_logged(&mut stream, "attach_send_failed").await;
        return Err(LiveError::with_detail(LiveErrorCode::SendFailed, err.to_string()));
    }

    let mut backlog = Vec::new();
    let expected_session = options.session_id.clone();
    let wait_attached = async {
        loop {
            match stream.recv().await {
                Some(Ok(WsFrame::Text(raw))) => match decode_inbound(&raw) {
                    Ok(InboundEvent::SessionAttached { session_id, delegation, .. }) => {
                        if session_id.is_empty() || delegation != "client" {
                            return Err(LiveError::new(LiveErrorCode::ClientDelegationRequired));
                        }
                        if let Some(expected) = &expected_session
                            && expected != &session_id
                        {
                            return Err(LiveError::new(LiveErrorCode::SessionChanged));
                        }
                        return Ok(session_id);
                    }
                    Ok(InboundEvent::Error { code, message, .. }) => {
                        let detail = match (code, message) {
                            (Some(c), Some(m)) if !m.is_empty() => format!("{c}: {m}"),
                            (Some(c), _) => c,
                            (None, Some(m)) => m,
                            (None, None) => String::new(),
                        };
                        return Err(if detail.is_empty() {
                            LiveError::new(LiveErrorCode::AttachRejected)
                        } else {
                            LiveError::with_detail(LiveErrorCode::AttachRejected, detail)
                        });
                    }
                    Ok(InboundEvent::Other) => {
                        backlog.push(PassthroughFrame::Text(raw));
                    }
                    Ok(_) => return Err(LiveError::new(LiveErrorCode::SessionNotAttached)),
                    Err(_) => return Err(LiveError::new(LiveErrorCode::InvalidPublicEvent)),
                },
                Some(Ok(WsFrame::Binary(bytes))) => {
                    backlog.push(PassthroughFrame::Binary(bytes));
                }
                Some(Ok(WsFrame::Ping(_) | WsFrame::Pong(_))) => {}
                Some(Ok(WsFrame::Close(_))) | None => return Err(LiveError::new(LiveErrorCode::ConnectionClosed)),
                Some(Err(err)) => return Err(LiveError::with_detail(LiveErrorCode::ConnectionFailed, err.to_string())),
            }
        }
    };

    let session_id = match timeout(options.connect_timeout, wait_attached).await {
        Ok(Ok(id)) => id,
        Ok(Err(err)) => {
            close_stream_logged(&mut stream, "attach_failed").await;
            return Err(err);
        }
        Err(_) => {
            close_stream_logged(&mut stream, "attach_timeout").await;
            return Err(LiveError::new(LiveErrorCode::AttachTimeout));
        }
    };

    let attached = attach_delegation_with_backlog(stream, options.runner, Some(session_id.clone()), backlog)?;
    Ok(LiveConnection { session_id, attached })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn build_connect_url_enforces_wss_or_loopback_ws_and_clean_base() {
        assert_eq!(
            build_connect_url("wss://api.mosi.cn/v1/realtime", Some("moss-live-1.0"), Some("u 1")).unwrap(),
            "wss://api.mosi.cn/v1/realtime?model=moss-live-1.0&user=u+1"
        );
        assert_eq!(
            build_connect_url("ws://127.0.0.1:9000/v1/realtime", None, None).unwrap(),
            "ws://127.0.0.1:9000/v1/realtime"
        );
        assert_eq!(
            build_connect_url("ws://localhost:9000/rt", Some("moss-live-1.1"), None).unwrap(),
            "ws://localhost:9000/rt?model=moss-live-1.1"
        );

        for bad in [
            "ws://api.mosi.cn/v1/realtime",
            "https://api.mosi.cn/v1/realtime",
            "wss://user:pass@api.mosi.cn/v1/realtime",
            "wss://api.mosi.cn/v1/realtime?model=moss-live-1.0",
            "wss://api.mosi.cn/v1/realtime#frag",
        ] {
            assert_eq!(
                build_connect_url(bad, None, None).unwrap_err().code(),
                LiveErrorCode::PublicWssUrlRequired,
                "expected failure for {bad}"
            );
        }
    }

    #[test]
    fn validate_api_key_rejects_empty_and_crlf() {
        assert!(validate_api_key(&Secret::new("sk-valid")).is_ok());
        assert_eq!(validate_api_key(&Secret::new("")).unwrap_err().code(), LiveErrorCode::ApiKeyRequired);
        assert_eq!(
            validate_api_key(&Secret::new("sk-bad\r\nX-Inject: 1")).unwrap_err().code(),
            LiveErrorCode::ApiKeyRequired
        );
    }
}
