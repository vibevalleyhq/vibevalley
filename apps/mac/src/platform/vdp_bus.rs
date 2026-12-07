//! Low-level VDP (VibeValley DevTools Protocol) flags, telemetry hooks, UI probe
//! response table, hit-testing helpers, and loopback `host.vdpCall` client.
//!
//! Kept free of `shell`, `hosted`, `log`, and `debug` dependencies so lower layers
//! (`log`, `hosted`, `shell`) can publish events and call remote VDP endpoints without
//! forming a cycle with the top-level `debug` host server.

use std::collections::{HashMap, HashSet};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, OnceLock};
use std::time::Duration;

use serde_json::{Value, json};
use tokio::sync::oneshot;
use v_core::sync::{Mutex, RwLock};
use v_net::ws::{WsError, WsFrame};
use vibevalley_protocol::{
    HostVdpCallPayload, VdpCommand, VdpError, VdpLogEntry, VdpLogLevel, VdpNotification, VdpPageFrameEvent, VdpPerfReport, VdpRequest, VdpTarget, VdpUiBounds,
    VdpUiConsoleEvent, VdpUiInspectAtResult, VdpUiNode, VdpUiProbeError, VdpUiProbeResponse, VdpWireMessage,
};
use vibevalley_server::gateway::bridge::{BizCode, Envelope, refusal};

const REMOTE_CALL_DEFAULT_TIMEOUT_MS: u64 = 10_000;
const REMOTE_CALL_MIN_TIMEOUT_MS: u64 = 500;
const REMOTE_CALL_MAX_TIMEOUT_MS: u64 = 60_000;

pub(crate) use v_core::rt::BoxFuture;

static VDP_CONFIGURED_PORT: Mutex<Option<u16>> = Mutex::new(None);
static VDP_ENABLED: AtomicBool = AtomicBool::new(false);
static VDP_LOG_ACTIVE: AtomicBool = AtomicBool::new(false);

pub(crate) fn now_millis() -> i64 {
    v_core::time::now_ms()
}

/// Parses `--remote-debugging-port=<port>` / `--remote-debugging-port <port>` from CLI args,
/// falling back to `VIBEVALLEY_DEBUG_PORT=<port>`. Returns `None` when disabled or invalid.
pub fn parse_debug_port_from<I, S>(args: I, env_port: Option<&str>) -> Option<u16>
where
    I: IntoIterator<Item = S>,
    S: AsRef<str>,
{
    let mut iter = args.into_iter();
    while let Some(arg) = iter.next() {
        let s = arg.as_ref();
        if let Some(raw) = s.strip_prefix("--remote-debugging-port=") {
            return raw.trim().parse::<u16>().ok();
        }
        if s == "--remote-debugging-port" {
            return iter.next().and_then(|next| next.as_ref().trim().parse::<u16>().ok());
        }
    }
    env_port.map(str::trim).filter(|s| !s.is_empty()).and_then(|raw| raw.parse::<u16>().ok())
}

/// Captures `--remote-debugging-port` / `VIBEVALLEY_DEBUG_PORT` once at startup so
/// hosted views created before the main window opens know whether VDP is enabled.
pub fn configure_from_env_and_args() {
    let env_port = vibevalley_env::env::var("VIBEVALLEY_DEBUG_PORT");
    let port = parse_debug_port_from(std::env::args().skip(1), env_port.as_deref());
    *VDP_CONFIGURED_PORT.lock() = port;
    VDP_ENABLED.store(port.is_some(), Ordering::Release);
}

pub(crate) fn configured_port() -> Option<u16> {
    *VDP_CONFIGURED_PORT.lock()
}

pub(crate) fn set_vdp_enabled(enabled: bool) {
    VDP_ENABLED.store(enabled, Ordering::Release);
}

/// Whether VDP remote debugging is enabled for this process.
pub fn vdp_enabled() -> bool {
    VDP_ENABLED.load(Ordering::Acquire)
}

/// Whether VDP live log / frame / UI console streaming is currently active.
pub fn is_vdp_log_active() -> bool {
    VDP_LOG_ACTIVE.load(Ordering::Relaxed)
}

pub(crate) fn set_vdp_log_active(active: bool) {
    VDP_LOG_ACTIVE.store(active, Ordering::Release);
}

// ---------------------------------------------------------------------------
// Dispatcher trait & active VDP sink slot
// ---------------------------------------------------------------------------

pub(crate) trait VdpDispatcher: Send + Sync + 'static {
    fn list_targets(&self, attached: HashSet<String>) -> BoxFuture<'_, Result<Vec<VdpTarget>, VdpError>>;
    fn dispatch(&self, command: VdpCommand, attached_target: Option<String>) -> BoxFuture<'_, Result<Value, VdpError>>;
    fn set_ui_log_enabled(&self, enabled: bool) -> BoxFuture<'_, ()>;
}

pub(crate) type NotificationEmitter = Arc<dyn Fn(VdpNotification) + Send + Sync>;

#[derive(Clone)]
struct ActiveVdpSink {
    emit: NotificationEmitter,
    dispatcher: Arc<dyn VdpDispatcher>,
}

fn active_sink_slot() -> &'static RwLock<Option<ActiveVdpSink>> {
    static SINK: OnceLock<RwLock<Option<ActiveVdpSink>>> = OnceLock::new();
    SINK.get_or_init(|| RwLock::new(None))
}

pub(crate) fn install_active_vdp(emit: NotificationEmitter, dispatcher: Arc<dyn VdpDispatcher>) {
    *active_sink_slot().write() = Some(ActiveVdpSink { emit, dispatcher });
}

pub(crate) fn clear_active_vdp() {
    *active_sink_slot().write() = None;
}

pub(crate) fn emit_notification(notification: VdpNotification) {
    let sink = active_sink_slot().read().clone();
    if let Some(sink) = sink {
        (sink.emit)(notification);
    }
}

// ---------------------------------------------------------------------------
// Process-wide UI probe response table
// ---------------------------------------------------------------------------

fn normalize_ui_probe_result(mut result: Value) -> Value {
    if let Some(obj) = result.as_object_mut()
        && let Some(raw_perf) = obj.remove("perf")
        && let Ok(perf) = serde_json::from_value::<VdpPerfReport>(raw_perf)
        && let Ok(encoded) = serde_json::to_value(&perf)
    {
        obj.insert("perf".to_string(), encoded);
    }
    result
}

pub(crate) struct PendingUiRequests {
    pending: Mutex<HashMap<String, oneshot::Sender<Result<Value, VdpError>>>>,
}

impl PendingUiRequests {
    fn new() -> Self {
        Self {
            pending: Mutex::new(HashMap::new()),
        }
    }

    pub(crate) fn register(&self, req_id: String) -> (oneshot::Receiver<Result<Value, VdpError>>, PendingUiGuard<'_>) {
        let (tx, rx) = oneshot::channel();
        self.pending.lock().insert(req_id.clone(), tx);
        let guard = PendingUiGuard {
            map: &self.pending,
            req_id,
            armed: true,
        };
        (rx, guard)
    }

    pub(crate) fn resolve(&self, value: &Value) -> bool {
        let Ok(resp) = serde_json::from_value::<VdpUiProbeResponse>(value.clone()) else {
            return false;
        };
        let Some(tx) = self.pending.lock().remove(&resp.req_id) else {
            return false;
        };
        let outcome = if let Some(err) = resp.error {
            let vdp_err = match err {
                VdpUiProbeError::Message(msg) => VdpError::internal(msg),
                VdpUiProbeError::Structured { code, message } => {
                    let code = code.and_then(|c| i32::try_from(c).ok()).unwrap_or(VdpError::INTERNAL_ERROR);
                    VdpError::new(code, message.unwrap_or_else(|| "UI probe error".to_string()))
                }
            };
            Err(vdp_err)
        } else {
            Ok(normalize_ui_probe_result(resp.result.unwrap_or(Value::Null)))
        };
        tx.send(outcome).is_ok()
    }
}

pub(crate) struct PendingUiGuard<'a> {
    map: &'a Mutex<HashMap<String, oneshot::Sender<Result<Value, VdpError>>>>,
    req_id: String,
    armed: bool,
}

impl PendingUiGuard<'_> {
    pub(crate) fn disarm(&mut self) {
        self.armed = false;
    }
}

impl Drop for PendingUiGuard<'_> {
    fn drop(&mut self) {
        if self.armed {
            self.map.lock().remove(&self.req_id);
        }
    }
}

pub(crate) fn ui_requests() -> &'static PendingUiRequests {
    static PENDING: OnceLock<PendingUiRequests> = OnceLock::new();
    PENDING.get_or_init(PendingUiRequests::new)
}

/// Resolves an in-flight `UI.*` VDP probe response arriving from a `HostedView`'s engine thread.
pub fn resolve_ui_response(value: &Value) -> bool {
    ui_requests().resolve(value)
}

/// Typed UI log payload decoded once at the `HostedView` action boundary.
#[derive(Debug, Clone, serde::Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct UiLogMessage {
    #[serde(default)]
    pub level: String,
    #[serde(default)]
    pub message: String,
    #[serde(default)]
    pub route: Option<String>,
    #[serde(default)]
    pub trace_id: Option<String>,
    #[serde(default)]
    pub source: Option<String>,
    #[serde(default)]
    pub time: Option<i64>,
}

const UI_LOG_MAX_PER_SECOND: u32 = 30;

struct LevelRateLimit {
    sec: i64,
    count: u32,
}

fn ui_log_allow(level: VdpLogLevel, now_ms: i64) -> bool {
    static LIMITS: OnceLock<Mutex<[LevelRateLimit; 5]>> = OnceLock::new();
    let idx = match level {
        VdpLogLevel::Trace => 0,
        VdpLogLevel::Debug => 1,
        VdpLogLevel::Info => 2,
        VdpLogLevel::Warn => 3,
        VdpLogLevel::Error => 4,
    };
    let sec = now_ms / 1000;
    let mut guard = LIMITS
        .get_or_init(|| Mutex::new(std::array::from_fn(|_| LevelRateLimit { sec: 0, count: 0 })))
        .lock();
    let bucket = &mut guard[idx];
    if bucket.sec != sec {
        bucket.sec = sec;
        bucket.count = 0;
    }
    if bucket.count >= UI_LOG_MAX_PER_SECOND {
        return false;
    }
    bucket.count += 1;
    true
}

/// Records a typed UI log / unhandled-error event into the desktop tracing pipeline
/// (so it lands in `<home>/logs/desktop.log` with redaction even when VDP is off),
/// rate-limited per level, and forwards to VDP when active.
pub fn record_ui_console(view: &str, msg: UiLogMessage) {
    let level = if msg.level.is_empty() {
        VdpLogLevel::Info
    } else {
        VdpLogLevel::from_console_level(&msg.level)
    };
    let timestamp = msg.time.unwrap_or_else(now_millis);
    if ui_log_allow(level, timestamp) {
        let route = msg.route.as_deref().unwrap_or("");
        let trace_id = msg.trace_id.as_deref().unwrap_or("");
        let source = msg.source.as_deref().unwrap_or("console");
        match level {
            VdpLogLevel::Error => tracing::error!(target: "vibevalley_mac::ui", view, route, trace_id, source, "{}", msg.message),
            VdpLogLevel::Warn => tracing::warn!(target: "vibevalley_mac::ui", view, route, trace_id, source, "{}", msg.message),
            VdpLogLevel::Info => tracing::info!(target: "vibevalley_mac::ui", view, route, trace_id, source, "{}", msg.message),
            VdpLogLevel::Debug => tracing::debug!(target: "vibevalley_mac::ui", view, route, trace_id, source, "{}", msg.message),
            VdpLogLevel::Trace => tracing::trace!(target: "vibevalley_mac::ui", view, route, trace_id, source, "{}", msg.message),
        }
    }
    if !vdp_enabled() {
        return;
    }
    emit_notification(VdpNotification::UiConsole(VdpUiConsoleEvent {
        view: view.to_string(),
        level,
        message: msg.message,
        timestamp,
    }));
}

/// Forwards an engine error reported by a `HostedView` to `desktop.log` and VDP (when active).
pub fn emit_ui_error(view: &str, message: &str) {
    record_ui_console(
        view,
        UiLogMessage {
            level: "error".into(),
            message: message.to_string(),
            route: None,
            trace_id: None,
            source: Some("engine".into()),
            time: None,
        },
    );
}

/// Forwards a host tracing event to VDP `Log.entry` subscribers when `Log.enable` is active.
pub fn emit_log_entry(level: VdpLogLevel, source: &str, message: String, fields: Option<Value>) {
    if !is_vdp_log_active() {
        return;
    }
    emit_notification(VdpNotification::LogEntry(VdpLogEntry {
        level,
        source: source.to_string(),
        message,
        timestamp: now_millis(),
        fields,
    }));
}

/// Forwards a GPUI frame timing sample to VDP `Page.frame` subscribers when `Log.enable` is active.
pub fn emit_page_frame(frame_ms: f64, width: f32, height: f32) {
    if !is_vdp_log_active() {
        return;
    }
    emit_notification(VdpNotification::PageFrame(VdpPageFrameEvent {
        frame_ms,
        timestamp: now_millis(),
        width: Some(width),
        height: Some(height),
    }));
}

// ---------------------------------------------------------------------------
// Canvas Inspector hit-testing helpers
// ---------------------------------------------------------------------------

fn contains_point(bounds: &VdpUiBounds, x: f32, y: f32) -> bool {
    bounds.width > 0.0 && bounds.height > 0.0 && x >= bounds.x && x <= (bounds.x + bounds.width) && y >= bounds.y && y <= (bounds.y + bounds.height)
}

fn bounds_area(bounds: &VdpUiBounds) -> f32 {
    (bounds.width.max(0.0)) * (bounds.height.max(0.0))
}

fn is_container_only_node(hit: &VdpUiInspectAtResult) -> bool {
    matches!(hit.role.as_deref(), Some("root" | "route")) || hit.test_id.as_deref().is_some_and(|id| id.starts_with("view:"))
}

/// Chooses the tightest (smallest-area) inspect candidate containing `(x, y)`, preferring leaf nodes over root view wrappers.
pub(crate) fn select_deepest_hit(x: f32, y: f32, candidates: Vec<VdpUiInspectAtResult>) -> Option<VdpUiInspectAtResult> {
    candidates
        .into_iter()
        .filter(|c| c.bounds.as_ref().is_some_and(|b| contains_point(b, x, y)))
        .min_by(|a, b| {
            let a_container = is_container_only_node(a);
            let b_container = is_container_only_node(b);
            a_container.cmp(&b_container).then_with(|| {
                let area_a = a.bounds.as_ref().map_or(f32::MAX, bounds_area);
                let area_b = b.bounds.as_ref().map_or(f32::MAX, bounds_area);
                area_a.total_cmp(&area_b)
            })
        })
}

/// Translates a `vdpProbe` UI node reported by `surface` at window origin `(ox, oy)` into shell window coordinates.
pub(crate) fn hit_from_hosted_node(surface: &str, ox: f32, oy: f32, node: &VdpUiNode) -> Option<VdpUiInspectAtResult> {
    let b = node.bounds?;
    Some(VdpUiInspectAtResult {
        hit: true,
        surface: Some(surface.to_string()),
        test_id: node.test_id.clone(),
        role: node.role.clone(),
        text: node.text.clone(),
        route: node.route.clone(),
        source: node.source.clone(),
        bounds: Some(VdpUiBounds {
            x: b.x + ox,
            y: b.y + oy,
            width: b.width,
            height: b.height,
        }),
    })
}

/// Probes mounted hosted views for Canvas Inspector clicks via the active VDP dispatcher.
pub(crate) async fn inspect_hosted_views_at(
    hosted_views: Vec<(String, f32, f32)>,
    x: f32,
    y: f32,
    native_fallback: Option<VdpUiInspectAtResult>,
    timeout: Duration,
) -> Option<VdpUiInspectAtResult> {
    let dispatcher = active_sink_slot().read().as_ref().map(|s| s.dispatcher.clone());
    let mut candidates = Vec::new();
    if let Some(native) = native_fallback {
        candidates.push(native);
    }
    if let Some(disp) = dispatcher {
        for (surface, ox, oy) in hosted_views {
            if let Ok(val) = disp
                .dispatch(
                    VdpCommand::UiQuery(vibevalley_protocol::VdpUiQueryParams {
                        test_id: None,
                        text: None,
                        role: None,
                        view: Some(surface.clone()),
                    }),
                    None,
                )
                .await
                && let Some(nodes) = val.get("nodes").and_then(Value::as_array)
            {
                for raw in nodes {
                    if let Ok(node) = serde_json::from_value::<VdpUiNode>(raw.clone())
                        && let Some(hit) = hit_from_hosted_node(&surface, ox, oy, &node)
                    {
                        candidates.push(hit);
                    }
                }
            }
        }
    } else {
        let _ = (hosted_views, timeout);
    }
    select_deepest_hit(x, y, candidates)
}

// ---------------------------------------------------------------------------
// HostOp::VdpCall loopback client proxy (for DevToolsApp remote attachment)
// ---------------------------------------------------------------------------

#[derive(Debug)]
pub(crate) enum VdpUrlError {
    InvalidWsUrl(url::ParseError),
    UnsupportedScheme,
    MissingHost,
    NonLoopbackHost(String),
    ZeroPort,
    MissingTarget,
}

impl std::fmt::Display for VdpUrlError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::InvalidWsUrl(err) => write!(f, "invalid wsUrl: {err}"),
            Self::UnsupportedScheme => f.write_str("vdpCall only permits loopback ws:// URLs"),
            Self::MissingHost => f.write_str("wsUrl missing host"),
            Self::NonLoopbackHost(host) => write!(f, "vdpCall refused non-loopback host {host:?}"),
            Self::ZeroPort => f.write_str("vdpCall requires a non-zero port"),
            Self::MissingTarget => f.write_str("vdpCall requires wsUrl or port"),
        }
    }
}

impl std::error::Error for VdpUrlError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::InvalidWsUrl(err) => Some(err),
            _ => None,
        }
    }
}

impl From<url::ParseError> for VdpUrlError {
    fn from(err: url::ParseError) -> Self {
        Self::InvalidWsUrl(err)
    }
}

pub(crate) fn resolve_loopback_ws_url(req: &HostVdpCallPayload) -> Result<String, VdpUrlError> {
    let base = if let Some(ws_url) = req.ws_url.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
        let parsed = url::Url::parse(ws_url)?;
        if parsed.scheme() != "ws" {
            return Err(VdpUrlError::UnsupportedScheme);
        }
        let host = parsed.host_str().ok_or(VdpUrlError::MissingHost)?;
        if !v_net::net::is_loopback_host(host) {
            return Err(VdpUrlError::NonLoopbackHost(host.to_string()));
        }
        parsed
    } else if let Some(port) = req.port {
        if port == 0 {
            return Err(VdpUrlError::ZeroPort);
        }
        url::Url::parse(&format!("ws://127.0.0.1:{port}/devtools"))?
    } else {
        return Err(VdpUrlError::MissingTarget);
    };

    let mut target = base;
    if let Some(token) = req.token.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
        let has_token = target.query_pairs().any(|(k, _)| k == "token");
        if !has_token {
            target.query_pairs_mut().append_pair("token", token);
        }
    }
    Ok(target.into())
}

fn biz_code_for_vdp_error(code: i32) -> BizCode {
    match code {
        VdpError::UNAUTHORIZED => BizCode::Unauthorized,
        VdpError::METHOD_NOT_FOUND => BizCode::RouteNotFound,
        VdpError::INVALID_PARAMS | VdpError::INVALID_REQUEST | VdpError::PARSE_ERROR => BizCode::InvalidInput,
        VdpError::TIMEOUT | VdpError::UNAVAILABLE => BizCode::ServiceUnavailable,
        _ => BizCode::Refused,
    }
}

/// Executes one JSON-RPC call against a local running VibeValley instance's VDP WebSocket
/// on behalf of `DevToolsApp.tsx` (`host.vdpCall`).
pub async fn call_remote_vdp(req: HostVdpCallPayload) -> Envelope {
    let url = match resolve_loopback_ws_url(&req) {
        Ok(url) => url,
        Err(err) => return refusal(BizCode::InvalidInput, err.to_string()),
    };
    let timeout = Duration::from_millis(
        req.timeout_ms
            .unwrap_or(REMOTE_CALL_DEFAULT_TIMEOUT_MS)
            .clamp(REMOTE_CALL_MIN_TIMEOUT_MS, REMOTE_CALL_MAX_TIMEOUT_MS),
    );
    let method = req.method;
    let params = req.params.unwrap_or_else(|| json!({}));
    let session_id = req.session_id;

    let work = async move {
        let mut ws = match v_net::ws::connect(&url).connect().await {
            Ok(conn) => conn,
            Err(WsError::Http { status, .. }) if status == 401 || status == 403 => {
                return refusal(BizCode::Unauthorized, format!("VDP rejected credentials (HTTP {status})"));
            }
            Err(err) => return refusal(BizCode::ServiceUnavailable, format!("VDP connect failed: {err}")),
        };

        let request = VdpRequest::new(1, method, params, session_id);
        if let Err(err) = ws.send_json(&request).await {
            return refusal(BizCode::ServiceUnavailable, format!("VDP send failed: {err}"));
        }

        while let Some(frame) = ws.recv().await {
            match frame {
                Ok(WsFrame::Text(text)) => {
                    if let Ok(VdpWireMessage::Response(resp)) = serde_json::from_str::<VdpWireMessage>(&text)
                        && resp.id == 1
                    {
                        let _ = ws.close().await;
                        return match resp.into_result() {
                            Ok(val) => Envelope::answer::<vibevalley_protocol::host_ops::VdpCall>(vibevalley_protocol::VdpCallResult(val)),
                            Err(err) => refusal(biz_code_for_vdp_error(err.code), err.message),
                        };
                    }
                }
                Ok(WsFrame::Close(_)) => break,
                Ok(_) => {}
                Err(err) => return refusal(BizCode::ServiceUnavailable, format!("VDP read failed: {err}")),
            }
        }
        refusal(BizCode::ServiceUnavailable, "VDP connection closed before response")
    };

    match v_core::task::timeout(timeout, work).await {
        Ok(env) => env,
        Err(_) => refusal(BizCode::ServiceUnavailable, format!("VDP call timed out after {}ms", timeout.as_millis())),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ui_probe_response_normalizes_typed_perf_report_and_drops_malformed_perf() {
        let pending = PendingUiRequests::new();
        let (mut rx, mut guard) = pending.register("req-perf".to_string());
        assert!(pending.resolve(&json!({
            "type": "vdp_ui_res",
            "reqId": "req-perf",
            "result": {
                "view": "vibevalley",
                "nodes": [],
                "perf": {
                    "seq": 2,
                    "heartbeatMs": 16,
                    "longTaskThresholdMs": 50,
                    "viewCommits": [{
                        "seq": 1,
                        "route": "/issues",
                        "fromRoute": "/dashboard",
                        "at": 1_764_000_000_000_i64,
                        "viewCommitMs": 24.5,
                        "firstFrameMs": 31.25
                    }],
                    "longTasks": [{
                        "seq": 2,
                        "route": "/issues",
                        "at": 1_764_000_000_050_i64,
                        "durationMs": 72.5
                    }]
                }
            }
        })));
        guard.disarm();
        let val = rx.try_recv().expect("perf reply ready").expect("perf reply ok");
        let perf: VdpPerfReport = serde_json::from_value(val["perf"].clone()).expect("typed perf report");
        assert_eq!(perf.seq, 2);
        assert_eq!(perf.view_commits.len(), 1);
        assert_eq!(perf.view_commits[0].view_commit_ms, 24.5);
        assert_eq!(perf.view_commits[0].first_frame_ms, Some(31.25));
        assert_eq!(perf.long_tasks.len(), 1);
        assert_eq!(perf.long_tasks[0].duration_ms, 72.5);

        let (mut rx_bad, mut guard_bad) = pending.register("req-bad-perf".to_string());
        assert!(pending.resolve(&json!({
            "type": "vdp_ui_res",
            "reqId": "req-bad-perf",
            "result": {
                "view": "vibevalley",
                "nodes": [],
                "perf": { "seq": "not-a-number" }
            }
        })));
        guard_bad.disarm();
        let bad_val = rx_bad.try_recv().expect("bad perf reply ready").expect("bad perf reply ok");
        assert!(bad_val.get("perf").is_none());
    }

    #[test]
    fn unhandled_ui_error_lands_in_desktop_log_even_without_vdp() {
        use tracing_subscriber::layer::SubscriberExt as _;
        use v_telemetry::{RotatingFileLayer, RotatingLogConfig, RotatingLogSink};

        let dir = tempfile::tempdir().unwrap();
        let log_path = dir.path().join("logs/desktop.log");
        let sink = Arc::new(Mutex::new(RotatingLogSink::open(RotatingLogConfig::new(log_path.clone()))));
        let subscriber = tracing_subscriber::registry().with(RotatingFileLayer::new(sink));

        tracing::subscriber::with_default(subscriber, || {
            record_ui_console(
                "vv",
                UiLogMessage {
                    level: "error".into(),
                    message: "Uncaught TypeError: boom with sk-ui-secret-9999".into(),
                    route: Some("/issues/i298".into()),
                    trace_id: Some("tr_abc123".into()),
                    source: Some("unhandled".into()),
                    time: Some(1_796_000_000_000),
                },
            );
        });

        let body = std::fs::read_to_string(&log_path).unwrap();
        assert!(body.contains("vibevalley_mac::ui"), "expected ui target in desktop.log: {body}");
        assert!(body.contains("Uncaught TypeError: boom"), "expected error message in desktop.log: {body}");
        assert!(body.contains("route=/issues/i298"), "expected route in desktop.log: {body}");
        assert!(body.contains("trace_id=tr_abc123"), "expected trace_id in desktop.log: {body}");
        assert!(body.contains("[REDACTED]"), "expected secret redaction in desktop.log: {body}");
        assert!(!body.contains("sk-ui-secret-9999"), "secret leaked into desktop.log: {body}");
    }
}
