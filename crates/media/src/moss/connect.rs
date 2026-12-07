//! Unified MOSS Live WebSocket transport: raw audio/control socket ([`connect`], [`LiveWriter`],
//! [`LiveReader`]) and client-delegation socket attachment ([`attach_delegation`], [`connect_live`]).
//! Protocol rules live in [`super::session::Session`] and [`super::bridge::DelegationBridge`].

use std::time::Duration;

use tokio::sync::{mpsc, oneshot};
use tokio::task::JoinHandle;
use v_core::core::Secret;
use v_core::sync::CancellationToken;
use v_core::task::{spawn, timeout};
use v_core::time::DurationExt;
use v_net::ws::{WsCloseFrame, WsError, WsFrame, WsReceiver, WsSender, WsStream};

use super::bridge::{DelegationBridge, RunnerOptions, sender_fn};
use super::delegation_protocol::{InboundEvent, OutboundFrame, decode_inbound};
use super::error::{Error, LiveError, LiveErrorCode, MossApiError};
use super::live::{LiveFrame, MemoryScope};

const CONNECT_TIMEOUT: Duration = Duration::from_secs(20);
const DEFAULT_DELEGATION_CONNECT_TIMEOUT: Duration = Duration::from_secs(15);
const SEND_TIMEOUT: Duration = Duration::from_secs(5);

/// Close codes MOSS documents.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Closed {
    /// 1008: the first frame was not `attach_session`, or a session option was invalid.
    Refused {
        reason: String,
    },
    /// 1013: sessions are full or the server is draining; reconnect with growing pauses.
    RetryLater {
        reason: String,
    },
    Other {
        code: u16,
        reason: String,
    },
    /// The connection ended without a close frame.
    Dropped,
}

impl Closed {
    /// Returns a user-facing error message if the close was abnormal, or `None` for a clean close.
    pub fn into_error(self, is_live: bool) -> Option<String> {
        match self {
            Self::Refused { reason } => Some(format!("MOSS refused the session: {reason}")),
            Self::RetryLater { reason } => Some(format!("MOSS Live is busy, try again later: {reason}")),
            Self::Other { code, reason } if code != 1000 && code != 1001 => Some(format!("MOSS Live closed ({code}): {reason}")),
            Self::Dropped if !is_live => Some("MOSS closed the connection during setup".into()),
            Self::Dropped | Self::Other { .. } => None,
        }
    }
}

#[derive(Debug)]
pub enum Incoming {
    Text(String),
    Audio(Vec<u8>),
    Closed(Closed),
}

pub struct LiveWriter(WsSender);

pub struct LiveReader(WsReceiver);

/// Opens `url` with the key in the `Authorization` header; MOSS refuses keys in the query.
pub async fn connect(url: &str, key: &Secret, cancel: &CancellationToken) -> Result<(LiveWriter, LiveReader), Error> {
    let socket = v_net::ws::connect(url)
        .bearer(key)
        .timeout(CONNECT_TIMEOUT)
        .cancel(cancel)
        .connect()
        .await
        .map_err(map_ws_error)?;
    let (writer, reader) = socket.split();
    Ok((LiveWriter(writer), LiveReader(reader)))
}

v_core::mirror_enum!(
    fn map_ws_error(WsError) -> Error {
        Cancelled, Timeout
    }
    extra {
        WsError::InvalidUrl(e) => Error::Network(format!("invalid MOSS Live address: {e}")),
        WsError::InvalidHeader(_) => Error::Network("the MOSS key is not a valid header value".into()),
        WsError::Http { status, body } => Error::Api(MossApiError::from_response(status, &body)),
        WsError::Transport(e) => Error::Network(format!("MOSS Live connection failed: {e}")),
    }
);

impl LiveWriter {
    pub async fn send(&mut self, frame: &LiveFrame) -> Result<(), Error> {
        match timeout(SEND_TIMEOUT, self.0.send_text(frame.to_json())).await {
            Err(_) => Err(Error::Timeout),
            Ok(Err(e)) => Err(Error::Network(format!("MOSS Live send failed: {e}"))),
            Ok(Ok(())) => Ok(()),
        }
    }

    /// One tagged uplink frame from [`super::Session::push_mic`].
    pub async fn send_binary(&mut self, frame: Vec<u8>) -> Result<(), Error> {
        match timeout(SEND_TIMEOUT, self.0.send_binary(frame)).await {
            Err(_) => Err(Error::Timeout),
            Ok(Err(e)) => Err(Error::Network(format!("MOSS Live send failed: {e}"))),
            Ok(Ok(())) => Ok(()),
        }
    }

    pub async fn close(mut self) {
        let _ = timeout(500.millis(), self.0.close()).await;
    }
}

impl LiveReader {
    /// Next text or audio frame; pings are answered by the socket on the next write.
    pub async fn recv(&mut self) -> Result<Incoming, Error> {
        loop {
            match self.0.recv().await {
                Some(Ok(WsFrame::Text(text))) => return Ok(Incoming::Text(text)),
                Some(Ok(WsFrame::Binary(bytes))) => return Ok(Incoming::Audio(bytes)),
                Some(Ok(WsFrame::Ping(_) | WsFrame::Pong(_))) => {}
                Some(Ok(WsFrame::Close(frame))) => {
                    return Ok(Incoming::Closed(match frame {
                        None => Closed::Dropped,
                        Some(f) => match f.code {
                            1008 => Closed::Refused { reason: f.reason },
                            1013 => Closed::RetryLater { reason: f.reason },
                            code => Closed::Other { code, reason: f.reason },
                        },
                    }));
                }
                None => return Ok(Incoming::Closed(Closed::Dropped)),
                Some(Err(e)) => return Err(Error::Network(format!("MOSS Live connection failed: {e}"))),
            }
        }
    }
}

/// Configuration for [`connect_live`] (MOSS Live client delegation).
pub struct ConnectOptions {
    pub url: String,
    pub api_key: Secret,
    pub model: Option<String>,
    pub user: Option<String>,
    pub session_id: Option<String>,
    pub memory_scope: Option<MemoryScope>,
    pub connect_timeout: Duration,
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
            connect_timeout: DEFAULT_DELEGATION_CONNECT_TIMEOUT,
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

    pub fn with_connect_timeout(mut self, connect_timeout: Duration) -> Self {
        self.connect_timeout = connect_timeout;
        self
    }
}

/// Validates and assembles a MOSS Live WebSocket URL (`wss://` or loopback `ws://`, no credentials/query/fragment).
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
            tracing::debug!(error = %err, "moss socket writer stopped before acknowledging close");
        }
    }
}

async fn close_bridge_logged(bridge: &DelegationBridge, reason: &str) {
    if let Err(err) = bridge.close().await {
        tracing::warn!(reason, error = %err, "failed to close moss delegation bridge");
    }
}

async fn close_stream_logged(stream: &mut WsStream, reason: &str) {
    if let Err(err) = stream.close().await {
        tracing::warn!(reason, error = %err, "failed to close moss websocket stream");
    }
}

/// Non-delegation frames forwarded so audio, video, transcripts, and foreground tools share the socket.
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
    pub async fn close_bridge(&self) -> Result<(), LiveError> {
        self.pump_cancel.cancel();
        self.bridge.close().await
    }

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
                        Ok(Err(err)) => tracing::warn!(error = %err, "moss websocket close failed"),
                        Err(_) => tracing::warn!("moss websocket close timed out after 500ms"),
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

    let mut stream = v_net::ws::connect(&full_url)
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
        for bad in [
            "ws://api.mosi.cn/v1/realtime",
            "https://api.mosi.cn/v1/realtime",
            "wss://user:pass@api.mosi.cn/v1/realtime",
            "wss://api.mosi.cn/v1/realtime?model=moss-live-1.0",
            "wss://api.mosi.cn/v1/realtime#frag",
        ] {
            assert_eq!(build_connect_url(bad, None, None).unwrap_err().code(), LiveErrorCode::PublicWssUrlRequired);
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
