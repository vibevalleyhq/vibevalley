use std::sync::Arc;
use std::time::Instant;

use gpui::App;
use serde_json::{Map, Value};

use super::connection;
use super::debug::ShellDebugHandle;
use super::late;
use super::remote;

pub type ClientsProvider = dyn Fn() -> Vec<vibevalley_server::gateway::bridge::ClientSnapshot> + Send + Sync;

/// The server every hosted view talks to (`call`, slices, `live`,
/// subscriptions), shared app-wide.
pub struct BridgeHub(
    pub vibevalley_server::gateway::bridge::Bridge,
    #[allow(dead_code, reason = "keeps weak client snapshot provider alive for the app lifetime")] Arc<ClientsProvider>,
);

impl gpui::Global for BridgeHub {}

pub use crate::platform::env::{StartupFailure, StartupFailureKind, server_home};
pub use crate::platform::host::types::Replier;

pub struct ServerStartup(pub tokio::sync::watch::Receiver<Option<Result<(), StartupFailure>>>);
impl gpui::Global for ServerStartup {}

/// Control Plane connection mode active in this running desktop process.
pub struct ActiveDesktopConnection(pub Arc<connection::Mode>);
impl gpui::Global for ActiveDesktopConnection {}

pub fn next_client_identity(kind: vibevalley_server::ClientKind, label: impl Into<String>) -> vibevalley_server::ClientIdentity {
    static NEXT_ID: std::sync::atomic::AtomicU64 = std::sync::atomic::AtomicU64::new(1);
    let seq = NEXT_ID.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
    vibevalley_server::ClientIdentity {
        id: format!("{}-{seq}", kind.as_str()),
        kind,
        label: label.into(),
    }
}

pub(super) fn client_identity_for(view: &str, params: &Map<String, Value>) -> vibevalley_server::ClientIdentity {
    let (kind, label) = match view {
        "vv" | "vibevalley" => (vibevalley_server::ClientKind::GpuiWorkbench, view.to_string()),
        "devtools" => (vibevalley_server::ClientKind::DevTools, "devtools".to_string()),
        "sidebar" => {
            let role = params.get("role").and_then(Value::as_str).unwrap_or("sidebar");
            (vibevalley_server::ClientKind::GpuiSidebar, role.to_string())
        }
        "workspace-chat" => (vibevalley_server::ClientKind::GpuiChatPane, "workspace-chat".to_string()),
        "farm-form" | "farm-phone" => (vibevalley_server::ClientKind::GpuiPixel, view.to_string()),
        _ => (vibevalley_server::ClientKind::GpuiShell, view.to_string()),
    };
    next_client_identity(kind, label)
}

pub(super) struct SliceMap<T>([T; 6]);

impl<T> SliceMap<T> {
    const fn index(kind: vibevalley_protocol::SliceKind) -> usize {
        use vibevalley_protocol::SliceKind;
        match kind {
            SliceKind::Board => 0,
            SliceKind::Sessions => 1,
            SliceKind::Collab => 2,
            SliceKind::Inbox => 3,
            SliceKind::Ops => 4,
            SliceKind::Farm => 5,
        }
    }

    pub(super) fn get(&self, kind: vibevalley_protocol::SliceKind) -> &T {
        &self.0[Self::index(kind)]
    }

    pub(super) fn map<U>(self, mut f: impl FnMut(vibevalley_protocol::SliceKind, T) -> U) -> SliceMap<U> {
        let mut iter = self.0.into_iter();
        SliceMap(vibevalley_protocol::SliceKind::ALL.map(|kind| f(kind, iter.next().expect("SliceMap has 6 entries"))))
    }
}

pub(super) fn empty_slice_feeds() -> SliceMap<vibevalley_server::SliceFeed> {
    use vibevalley_protocol::SliceKind;
    use vibevalley_server::SliceFeed;
    let bundle = vibevalley_server::gateway::bridge::fake::empty_bundle(0);
    SliceMap([
        SliceFeed::from_value(SliceKind::Board, bundle.board.seq, &bundle.board),
        SliceFeed::from_value(SliceKind::Sessions, bundle.sessions.seq, &bundle.sessions),
        SliceFeed::from_value(SliceKind::Collab, bundle.collab.seq, &bundle.collab),
        SliceFeed::from_value(SliceKind::Inbox, bundle.inbox.seq, &bundle.inbox),
        SliceFeed::from_value(SliceKind::Ops, bundle.ops.seq, &bundle.ops),
        SliceFeed::from_value(SliceKind::Farm, bundle.farm.seq, &bundle.farm),
    ])
}

/// Fallback server installed when embedded or remote server startup fails.
/// Surfaces the root-cause error on every RPC/subscription call while serving
/// empty static slices so the desktop shell can render startup diagnostics.
pub(super) struct FailedServer {
    reason: String,
    feeds: SliceMap<vibevalley_server::SliceFeed>,
}

impl FailedServer {
    pub(super) fn new(reason: impl Into<String>) -> Self {
        Self {
            reason: reason.into(),
            feeds: empty_slice_feeds(),
        }
    }

    fn unavailable(&self) -> vibevalley_server::gateway::bridge::Envelope {
        use vibevalley_server::gateway::bridge::{ApiError, BizCode, Envelope};
        Envelope::failure(&ApiError::new(
            BizCode::ServiceUnavailable,
            format!("VibeValley server unavailable: {}", self.reason),
        ))
    }
}

impl vibevalley_server::gateway::bridge::Server for FailedServer {
    fn call_with_raw(
        self: Arc<Self>,
        _ctx: vibevalley_server::gateway::bridge::CallerContext,
        _op: String,
        _payload: Value,
    ) -> vibevalley_server::gateway::api::BoxFuture<'static, vibevalley_server::gateway::bridge::Envelope> {
        let envelope = self.unavailable();
        Box::pin(async move { envelope })
    }

    fn slice_snapshot_json(&self, slice: vibevalley_server::gateway::bridge::SliceKind) -> Arc<str> {
        self.feeds.get(slice).snapshot_json()
    }

    fn subscribe_slice(&self, slice: vibevalley_server::gateway::bridge::SliceKind) -> Option<vibevalley_server::SliceSubscription> {
        Some(self.feeds.get(slice).subscribe())
    }

    fn live(&self) -> tokio::sync::mpsc::Receiver<vibevalley_server::gateway::bridge::LiveEvent> {
        let (_tx, rx) = tokio::sync::mpsc::channel(1);
        rx
    }

    fn subscribe_live(&self) -> Option<tokio::sync::broadcast::Receiver<vibevalley_server::gateway::bridge::LiveEvent>> {
        let (_tx, rx) = tokio::sync::broadcast::channel(1);
        Some(rx)
    }

    fn subscribe_with_raw(
        self: Arc<Self>,
        _ctx: vibevalley_server::gateway::bridge::CallerContext,
        _name: String,
        _payload: Value,
    ) -> vibevalley_server::gateway::api::BoxFuture<'static, Result<(u64, tokio::sync::mpsc::Receiver<Value>), vibevalley_server::gateway::bridge::Envelope>>
    {
        let envelope = self.unavailable();
        Box::pin(async move { Err(envelope) })
    }

    fn unsubscribe(&self, _id: u64) {}
}

/// Slow `session.openWorkspace` handshakes across tabs must not starve fast UI
/// RPCs (`session.send`, `channel.message.send`, `runtime.list`, issue mutations).
pub(super) const BRIDGE_CONCURRENCY: usize = 16;

impl BridgeHub {
    /// The real server under VibeValley's own data folder, started off the UI
    /// thread. `VIBEVALLEY_FAKE_SERVER=<dir>` serves fixtures instead
    /// (`state.json`, `responses.json`) for tests and debug scripts;
    /// `VIBEVALLEY_HOME=<dir>` moves the real one.
    pub fn install(cx: &mut App) {
        let boot_started = Instant::now();
        let (ready, startup) = tokio::sync::watch::channel(None);
        cx.set_global(ServerStartup(startup));
        cx.set_global(crate::hosted::serving::RunningServer::new());
        let host_debug = ShellDebugHandle::new();
        cx.set_global(host_debug.clone());
        let host_debug_for_boot = host_debug.clone();
        let (running_tx, running_rx) = tokio::sync::oneshot::channel::<crate::hosted::serving::Running>();
        cx.spawn(async move |cx| {
            if let Ok(running) = running_rx.await {
                let close_now = cx.update(|cx| cx.global_mut::<crate::hosted::serving::RunningServer>().install(running));
                if let Some(running) = close_now {
                    v_core::rt::current_or_global_handle().spawn(async move { running.shutdown().await });
                }
            }
        })
        .detach();
        let server: Arc<dyn vibevalley_server::gateway::bridge::Server> = match vibevalley_env::env::var_os("VIBEVALLEY_FAKE_SERVER") {
            Some(dir) => {
                drop(running_tx);
                cx.set_global(ActiveDesktopConnection(Arc::new(connection::Mode::Embedded)));
                let dir = std::path::Path::new(&dir);
                let read_opt = |file: &'static str| match std::fs::read_to_string(dir.join(file)) {
                    Ok(text) => Ok(Some(text)),
                    Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(None),
                    Err(source) => Err(vibevalley_server::gateway::bridge::fake::FixtureError::Read { file, source }),
                };
                let fake = read_opt("state.json")
                    .and_then(|s| read_opt("responses.json").map(|r| (s, r)))
                    .and_then(|(s, r)| vibevalley_server::gateway::bridge::fake::FakeServer::from_fixture_strs(s.as_deref(), r.as_deref()));
                let _ = ready.send_replace(Some(
                    fake.as_ref()
                        .map(|_| ())
                        .map_err(|e| StartupFailure::simple(StartupFailureKind::ServerBoot, e.to_string(), server_home())),
                ));
                Arc::new(fake.unwrap_or_else(|_| vibevalley_server::gateway::bridge::fake::FakeServer::new()))
            }
            None => match connection::resolve(&server_home()) {
                Ok(resolved) if matches!(resolved.mode, connection::Mode::Remote { .. }) => {
                    drop(running_tx);
                    let active_mode = Arc::new(resolved.mode.clone());
                    cx.set_global(ActiveDesktopConnection(active_mode));
                    let connection::Mode::Remote { url, token, label } = resolved.mode else {
                        unreachable!("checked Mode::Remote above");
                    };
                    tracing::info!(remote_url = %url, "connecting to remote VibeValley control plane");
                    match remote::RemoteServer::new(url.clone(), token, label) {
                        Ok(remote_server) => {
                            host_debug_for_boot.set_boot_info(url, boot_started.elapsed().as_millis() as u64);
                            let _ = ready.send_replace(Some(Ok(())));
                            Arc::new(remote_server)
                        }
                        Err(e) => {
                            let reason = format!("remote control plane: {e}");
                            tracing::error!(error = %reason, "failed to connect to remote control plane");
                            let _ = ready.send_replace(Some(Err(StartupFailure::simple(
                                StartupFailureKind::RemoteConnection,
                                reason.clone(),
                                server_home(),
                            ))));
                            Arc::new(FailedServer::new(reason))
                        }
                    }
                }
                Ok(_) => {
                    cx.set_global(ActiveDesktopConnection(Arc::new(connection::Mode::Embedded)));
                    Arc::new(late::LateServer::spawn(async move {
                        let home = server_home();
                        tracing::info!(home = %home.display(), "starting embedded VibeValley server");
                        let mut config: vibevalley_server::Config = crate::hosted::serving::config(&home, crate::hosted::serving::work_root());
                        config.host_debug = Some(Arc::new(host_debug_for_boot.clone()));
                        match vibevalley_server::create_app(config).await {
                            Ok(app) => {
                                let server = app.server();
                                let preference =
                                    port_preference_from(vibevalley_env::env::var("VIBEVALLEY_PORT").as_deref(), vibevalley_env::home::default_port());
                                // The loopback API: the CLI finds it through server.json, the helpers' MCP door is on it.
                                let bound = match preference {
                                    Ok(pref) => bind_preferred_or_ephemeral(pref, |addr| vibevalley_server::gateway::http::serve(server.clone(), addr))
                                        .map_err(HubBindError::Bind),
                                    Err(err) => Err(HubBindError::Port(err)),
                                };
                                let (listener, announced) = match bound {
                                    Ok(listener) => {
                                        let url = listener.url();
                                        tracing::info!(url = %url, boot_ms = boot_started.elapsed().as_millis() as u64, "embedded VibeValley server listening");
                                        host_debug_for_boot.set_boot_info(url.clone(), boot_started.elapsed().as_millis() as u64);
                                        app.set_mcp_url(format!("{url}/mcp"));
                                        match vibevalley_server::home::announce(&home, &url, listener.local_token().unwrap_or("")) {
                                            Ok(announced) => {
                                                let _ = ready.send_replace(Some(Ok(())));
                                                (Some(listener), Some(announced))
                                            }
                                            Err(e) => {
                                                let reason = format!("server.json: {e}");
                                                tracing::error!(error = %reason, "failed to announce server.json");
                                                let _ =
                                                    ready.send_replace(Some(Err(StartupFailure::simple(StartupFailureKind::HttpBind, reason, home.clone()))));
                                                (Some(listener), None)
                                            }
                                        }
                                    }
                                    Err(e) => {
                                        tracing::error!(error = %e, "failed to bind embedded HTTP listener");
                                        let _ =
                                            ready.send_replace(Some(Err(StartupFailure::simple(StartupFailureKind::HttpBind, e.to_string(), home.clone()))));
                                        (None, None)
                                    }
                                };
                                let wake_task = app.ctx().task.clone();
                                let wake_observer = crate::platform::host::observe_system_wake(move || {
                                    wake_task.notify_wake();
                                });
                                let running = crate::hosted::serving::Running::new(app, listener, announced, Some(wake_observer));
                                if let Err(running) = running_tx.send(running) {
                                    running.shutdown().await;
                                }
                                server
                            }
                            Err(e) => {
                                let failure = StartupFailure::from_start_error(&e, home);
                                tracing::error!(kind = failure.kind.as_str(), error = %failure.summary, "embedded VibeValley server startup failed");
                                let reason = failure.summary.clone();
                                let _ = ready.send_replace(Some(Err(failure)));
                                Arc::new(FailedServer::new(reason))
                            }
                        }
                    }))
                }
                Err(e) => {
                    drop(running_tx);
                    cx.set_global(ActiveDesktopConnection(Arc::new(connection::Mode::Embedded)));
                    let reason = format!("desktop connection config: {e}");
                    tracing::error!(error = %reason, "desktop connection resolution failed");
                    let _ = ready.send_replace(Some(Err(StartupFailure::simple(
                        StartupFailureKind::RemoteConnection,
                        reason.clone(),
                        server_home(),
                    ))));
                    Arc::new(FailedServer::new(reason))
                }
            },
        };
        let bridge = vibevalley_server::gateway::bridge::Bridge::new(server, BRIDGE_CONCURRENCY);
        let bridge_for_clients = bridge.clone();
        let clients_provider: Arc<ClientsProvider> = Arc::new(move || bridge_for_clients.clients_snapshot());
        host_debug.attach_clients(&clients_provider);
        cx.set_global(BridgeHub(bridge, clients_provider));
    }
}

/// Failure returned by [`call_server_typed`] when an in-process server op refuses or fails to decode.
#[derive(Debug)]
pub enum TypedRpcError {
    Rpc(String),
    MissingData,
    Decode(serde_json::Error),
}

impl std::fmt::Display for TypedRpcError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Rpc(msg) => f.write_str(msg),
            Self::MissingData => f.write_str("empty response payload"),
            Self::Decode(err) => write!(f, "{err}"),
        }
    }
}

/// Invokes an in-process server op and decodes the response envelope's `data` once at the boundary.
pub async fn call_server_typed<T: serde::de::DeserializeOwned>(
    server: &Arc<dyn vibevalley_server::gateway::bridge::Server>,
    ctx: vibevalley_server::gateway::bridge::CallerContext,
    op: &str,
    payload: Value,
) -> Result<T, TypedRpcError> {
    use vibevalley_server::gateway::bridge::ServerExt as _;

    let res = server.clone().call_with(ctx, op.to_owned(), payload).await;
    if res.biz_code != 0 {
        return Err(TypedRpcError::Rpc(res.message));
    }
    let val = res.data.ok_or(TypedRpcError::MissingData)?;
    serde_json::from_value(val).map_err(TypedRpcError::Decode)
}

/// Invokes a compile-time typed [`vibevalley_protocol::wire::Op`] without hand-built `json!` or string op names.
pub async fn call_server_op<O>(
    server: &Arc<dyn vibevalley_server::gateway::bridge::Server>,
    ctx: vibevalley_server::gateway::bridge::CallerContext,
    input: &O::Input,
) -> Result<O::Result, TypedRpcError>
where
    O: vibevalley_protocol::wire::Op,
    O::Input: serde::Serialize,
    O::Result: serde::de::DeserializeOwned,
{
    use vibevalley_server::gateway::bridge::ServerExt as _;

    let payload = serde_json::to_value(input).map_err(TypedRpcError::Decode)?;
    let res = server.clone().call_with(ctx, O::NAME.to_owned(), payload).await;
    if res.biz_code != 0 {
        return Err(TypedRpcError::Rpc(res.message));
    }
    serde_json::from_value(res.data.unwrap_or(Value::Null)).map_err(TypedRpcError::Decode)
}

/// Canonical single entry point for native GPUI consumers subscribing to typed zero-JSON
/// server state slices, avoiding scattered `ServerExt::subscribe_typed` wiring across `shell/`.
pub fn watch_typed_slice<T: vibevalley_server::context::TypedSlice>(
    server: &dyn vibevalley_server::gateway::bridge::Server,
) -> Option<tokio::sync::watch::Receiver<Arc<T>>> {
    use vibevalley_server::gateway::bridge::ServerExt as _;
    server.subscribe_typed::<T>()
}

pub(super) struct ChannelOutlet(pub(super) nsh_engine::HostChannel);

impl vibevalley_server::gateway::bridge::Outlet for ChannelOutlet {
    fn send(&self, event: &str, data: Value) {
        let _ = self.0.send(event.to_string(), data);
    }
}

/// Handles desktop Control Plane connection inspection and switching without touching `crates/protocol`.
pub(super) async fn handle_desktop_connection_op(
    op: &str,
    payload: Value,
    home: &std::path::Path,
    active: &connection::Mode,
) -> vibevalley_server::gateway::bridge::Envelope {
    use vibevalley_server::gateway::bridge::{BizCode, Envelope, refusal};

    // State, save and reset all answer with the snapshot.
    let reply_snapshot = || match connection::snapshot(home, active) {
        Ok(snap) => Envelope::answer::<vibevalley_protocol::host_ops::ConnectionState>(snap),
        Err(err) => refusal(BizCode::InternalError, err.to_string()),
    };

    match op {
        "host.connectionState" => reply_snapshot(),
        "host.connectionSave" => {
            let req: connection::ConnectionSaveRequest = match serde_json::from_value(payload) {
                Ok(req) => req,
                Err(err) => return refusal(BizCode::InvalidInput, format!("invalid connection request: {err}")),
            };
            match connection::configure_remote(home, req).await {
                Ok(_) => reply_snapshot(),
                Err(err) => refusal(BizCode::InvalidInput, err.to_string()),
            }
        }
        "host.connectionReset" => match connection::reset(home) {
            Ok(_) => reply_snapshot(),
            Err(err) => refusal(BizCode::InternalError, err.to_string()),
        },
        _ => refusal(BizCode::RouteNotFound, format!("unknown desktop connection op {op}")),
    }
}

#[derive(Debug, PartialEq, Eq)]
pub(super) struct InvalidPortError {
    raw: String,
    source: std::num::ParseIntError,
}

impl std::fmt::Display for InvalidPortError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "invalid VIBEVALLEY_PORT {:?}: {}", self.raw, self.source)
    }
}

impl std::error::Error for InvalidPortError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        Some(&self.source)
    }
}

#[derive(Debug)]
enum HubBindError {
    Port(InvalidPortError),
    Bind(std::io::Error),
}

impl std::fmt::Display for HubBindError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Port(err) => write!(f, "{err}"),
            Self::Bind(err) => write!(f, "vibevalley http: {err}"),
        }
    }
}

impl std::error::Error for HubBindError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Port(err) => Some(err),
            Self::Bind(err) => Some(err),
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum PortPreference {
    Explicit(u16),
    ChannelDefault(u16),
}

pub(super) fn port_preference_from(raw_port: Option<&str>, channel_default: u16) -> Result<PortPreference, InvalidPortError> {
    match raw_port.map(str::trim).filter(|s| !s.is_empty()) {
        Some(raw) => raw
            .parse::<u16>()
            .map(PortPreference::Explicit)
            .map_err(|source| InvalidPortError { raw: raw.to_string(), source }),
        None => Ok(PortPreference::ChannelDefault(channel_default)),
    }
}

pub(super) fn bind_preferred_or_ephemeral<T, F>(preference: PortPreference, mut bind: F) -> std::io::Result<T>
where
    F: FnMut(std::net::SocketAddr) -> std::io::Result<T>,
{
    let loopback = |port: u16| std::net::SocketAddr::from(([127, 0, 0, 1], port));
    match preference {
        PortPreference::Explicit(port) => bind(loopback(port)),
        PortPreference::ChannelDefault(port) => match bind(loopback(port)) {
            Ok(bound) => Ok(bound),
            Err(err) if err.kind() == std::io::ErrorKind::AddrInUse && port != 0 => {
                tracing::warn!(port, "vibevalley http loopback port already in use; falling back to ephemeral port");
                bind(loopback(0))
            }
            Err(err) => Err(err),
        },
    }
}
