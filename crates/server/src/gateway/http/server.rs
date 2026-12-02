use std::convert::Infallible;
use std::net::SocketAddr;
use std::time::Duration;

use futures_util::{Stream, StreamExt};
use serde_json::Value;
use tokio::task::JoinHandle;
use tokio_stream::wrappers::BroadcastStream;
use tokio_stream::wrappers::errors::BroadcastStreamRecvError;
use tokio_util::sync::CancellationToken;
use tracing::Instrument;
use vibevalley_kit::core::Secret;
use vibevalley_kit::net::gateway::remote::generate_prefixed_token;
use vibevalley_kit::web::Router;
use vibevalley_kit::web::body::Bytes;
use vibevalley_kit::web::extract::{DefaultBodyLimit, Path, Query, Request, State};
use vibevalley_kit::web::handler::Handler as _;
use vibevalley_kit::web::http::{HeaderMap, StatusCode};
use vibevalley_kit::web::middleware::{self, Next};
use vibevalley_kit::web::response::sse::{Event, KeepAlive, Sse};
use vibevalley_kit::web::response::{IntoResponse, Response};
use vibevalley_kit::web::routing::{get, post};
use vibevalley_protocol::{BizCode, Envelope, SliceKind};

use super::auth::{Authenticated, AuthenticatedQuery, LOCAL_TOKEN_PREFIX, LocalOnly, bearer_token, matches_local_token};
use super::machine_ws;
use super::media;
use super::shared::{FileRangeSpec, FileServeError, HttpState, Shared, refuse, reply, serve_file_range};
use crate::gateway::api::{CallerContext, GatewayPorts, ServerExt as _};

const HEARTBEAT: Duration = Duration::from_secs(20);
const MAX_JSON_BODY_BYTES: usize = 16 * 1024 * 1024;

/// True when explicit `VIBEVALLEY_REMOTE_ALLOW_ALL=1` permits binding any IP
/// (e.g., `0.0.0.0` behind an explicit reverse proxy or LAN deployment).
pub fn is_remote_allow_all() -> bool {
    vibevalley_protocol::env::var_flag("VIBEVALLEY_REMOTE_ALLOW_ALL")
}

/// True when explicit `VIBEVALLEY_REMOTE_ALLOW_LAN=1` permits binding plaintext
/// RFC1918 private LAN IPv4 or IPv6 ULA (`fc00::/7`) addresses.
pub fn is_remote_allow_lan() -> bool {
    vibevalley_protocol::env::var_flag("VIBEVALLEY_REMOTE_ALLOW_LAN")
}

/// True for addresses the remote listener is allowed to bind by default:
/// loopback (`127.0.0.1` / `::1`) or Tailscale CGNAT (`100.64.0.0/10`, WireGuard-encrypted).
/// Refuses plaintext RFC1918 LAN, IPv6 ULA, unspecified (`0.0.0.0`, `::`), and public internet
/// addresses unless LAN opt-in (`allowLan` / `VIBEVALLEY_REMOTE_ALLOW_LAN=1`) or
/// `VIBEVALLEY_REMOTE_ALLOW_ALL=1` is explicitly enabled.
pub fn is_allowed_remote_ip(ip: std::net::IpAddr) -> bool {
    is_allowed_remote_ip_with_lan(ip, false)
}

/// Like [`is_allowed_remote_ip`], additionally permitting RFC1918 private LAN IPv4
/// and IPv6 ULA (`fc00::/7`) when `allow_lan` is explicitly `true`.
pub fn is_allowed_remote_ip_with_lan(ip: std::net::IpAddr, allow_lan: bool) -> bool {
    match ip {
        std::net::IpAddr::V4(v4) => v4.is_loopback() || (v4.octets()[0] == 100 && (v4.octets()[1] & 0b1100_0000) == 64) || (allow_lan && v4.is_private()),
        std::net::IpAddr::V6(v6) => v6.is_loopback() || (allow_lan && (v6.segments()[0] & 0xfe00) == 0xfc00),
    }
}

/// A running listener on the shared `vibevalley-io` runtime. Dropping it
/// cancels the server task and ends active SSE streams; call [`Self::shutdown`]
/// to await graceful drain.
pub struct Listener {
    pub addr: SocketAddr,
    local_token: Option<Secret>,
    shutdown: CancellationToken,
    task: Option<JoinHandle<()>>,
}

impl Listener {
    pub fn url(&self) -> String {
        format!("http://{}", self.addr)
    }

    /// Random Bearer token required for authenticated loopback HTTP requests (`None` on remote listeners).
    pub fn local_token(&self) -> Option<&str> {
        self.local_token.as_ref().map(Secret::expose)
    }

    /// Gracefully stops the listener task and ends active SSE streams asynchronously.
    pub async fn shutdown(mut self) {
        self.shutdown.cancel();
        if let Some(task) = self.task.take() {
            let _ = task.await;
        }
    }
}

impl Drop for Listener {
    fn drop(&mut self) {
        self.shutdown.cancel();
    }
}

/// Serves `server` on `addr` (use port 0 for any free port) as a task on the
/// shared `vibevalley-io` runtime. Only loopback addresses are accepted: this
/// is not a network service.
pub fn serve(server: Shared, addr: SocketAddr) -> std::io::Result<Listener> {
    if !addr.ip().is_loopback() {
        return Err(std::io::Error::new(std::io::ErrorKind::InvalidInput, "loopback addresses only"));
    }
    bind_and_serve(server, None, addr, false)
}

/// Like [`serve`], explicitly supplying non-RPC [`GatewayPorts`] so `Router`
/// does not need to carry them.
pub fn serve_with_ports(server: Shared, ports: GatewayPorts, addr: SocketAddr) -> std::io::Result<Listener> {
    if !addr.ip().is_loopback() {
        return Err(std::io::Error::new(std::io::ErrorKind::InvalidInput, "loopback addresses only"));
    }
    bind_and_serve(server, Some(ports), addr, false)
}

/// Serves `server` for remote clients on `addr` (Tailscale CGNAT or loopback by default;
/// RFC1918 LAN / ULA when `VIBEVALLEY_REMOTE_ALLOW_LAN=1`; any address when `VIBEVALLEY_REMOTE_ALLOW_ALL=1`).
/// Every request requires a valid paired-device Bearer token except `POST /api/v1/remote/pair/exchange`.
pub fn serve_remote(server: Shared, addr: SocketAddr) -> std::io::Result<Listener> {
    serve_remote_with_lan(server, addr, false)
}

/// Like [`serve_remote`], allowing explicit opt-in to plaintext LAN binding via `allow_lan`.
pub fn serve_remote_with_lan(server: Shared, addr: SocketAddr, allow_lan: bool) -> std::io::Result<Listener> {
    let lan_enabled = allow_lan || is_remote_allow_lan();
    if !is_allowed_remote_ip_with_lan(addr.ip(), lan_enabled) && !is_remote_allow_all() {
        return Err(std::io::Error::new(
            std::io::ErrorKind::InvalidInput,
            "remote listener allows loopback or Tailscale addresses only (enable allowLan or VIBEVALLEY_REMOTE_ALLOW_LAN=1 for plaintext LAN)",
        ));
    }
    bind_and_serve(server, None, addr, true)
}

/// Like [`serve_remote`], explicitly supplying non-RPC [`GatewayPorts`].
pub fn serve_remote_with_ports(server: Shared, ports: GatewayPorts, addr: SocketAddr) -> std::io::Result<Listener> {
    if !is_allowed_remote_ip_with_lan(addr.ip(), is_remote_allow_lan()) && !is_remote_allow_all() {
        return Err(std::io::Error::new(
            std::io::ErrorKind::InvalidInput,
            "remote listener allows loopback or Tailscale addresses only (enable allowLan or VIBEVALLEY_REMOTE_ALLOW_LAN=1 for plaintext LAN)",
        ));
    }
    bind_and_serve(server, Some(ports), addr, true)
}

fn bind_and_serve(server: Shared, ports: Option<GatewayPorts>, addr: SocketAddr, is_remote: bool) -> std::io::Result<Listener> {
    let std_listener = std::net::TcpListener::bind(addr)?;
    std_listener.set_nonblocking(true)?;
    let addr = std_listener.local_addr()?;
    let handle = vibevalley_kit::rt::current_or_global_handle();
    let listener = {
        let _guard = handle.enter();
        tokio::net::TcpListener::from_std(std_listener)?
    };
    let shutdown = CancellationToken::new();
    let local_token = (!is_remote).then(|| generate_prefixed_token(LOCAL_TOKEN_PREFIX));
    let app = router_with_shutdown(server, ports, shutdown.clone(), is_remote, local_token.clone());
    let token = shutdown.clone();
    let task = handle.spawn(async move {
        let _ = vibevalley_kit::web::serve(listener, app).with_graceful_shutdown(token.cancelled_owned()).await;
    });
    Ok(Listener {
        addr,
        local_token,
        shutdown,
        task: Some(task),
    })
}

pub fn router(server: Shared) -> Router {
    router_with_shutdown(server, None, CancellationToken::new(), false, Some(generate_prefixed_token(LOCAL_TOKEN_PREFIX)))
}

pub fn router_with_ports(server: Shared, ports: GatewayPorts) -> Router {
    router_with_shutdown(
        server,
        Some(ports),
        CancellationToken::new(),
        false,
        Some(generate_prefixed_token(LOCAL_TOKEN_PREFIX)),
    )
}

fn authenticated_api_routes() -> Router<HttpState> {
    // Each GET path also matches ops of the same shape (POST
    // attachment/create, note/doc/view): those go to `command`.
    Router::new()
        .route("/api/v1/slice/{name}", get(slice).post(command))
        .route("/api/v1/live", get(live).post(command))
        .route("/api/v1/events", get(live).post(command))
        .route("/api/v1/subscribe/{name}", get(subscribe).post(command))
        .route("/api/v1/issue/watch/{id}", get(issue_watch).post(command))
        .route("/api/v1/attachment/{id}", get(attachment).post(command))
        .route("/api/v1/note/{id}/cover", get(note_cover).post(command))
        .route("/api/v1/note/{id}/export.html", get(note_export_html).post(command))
        .route(
            "/api/v1/media/input/{id}/content",
            get(media::content)
                // Streaming uploads enforce their own 512 MB cap in `media::upload`.
                .put(media::upload.layer(DefaultBodyLimit::disable()))
                .post(command),
        )
        .route("/api/v1/media/speech/{id}/stream", get(media::speech).post(command))
        .route("/api/v1/{*path}", post(command).get(not_allowed))
}

fn machine_routes() -> Router<HttpState> {
    Router::new().route("/api/v1/machine/ws", get(machine_ws::upgrade).post(command))
}

fn local_only_routes() -> Router<HttpState> {
    Router::new().route("/mcp", post(mcp).get(not_allowed))
}

async fn trace_request(req: Request, next: Next) -> Response {
    let span = tracing::debug_span!("http.request", method = %req.method(), path = %req.uri().path());
    next.run(req).instrument(span).await
}

fn router_with_shutdown(server: Shared, ports: Option<GatewayPorts>, shutdown: CancellationToken, is_remote: bool, local_token: Option<Secret>) -> Router {
    let state = HttpState {
        server,
        ports,
        shutdown,
        is_remote,
        local_token,
    };
    Router::new()
        .merge(authenticated_api_routes())
        .merge(machine_routes())
        .merge(local_only_routes())
        .fallback(not_found)
        .layer(DefaultBodyLimit::max(MAX_JSON_BODY_BYTES))
        .layer(middleware::from_fn(trace_request))
        .with_state(state)
}

async fn not_found() -> Response {
    refuse(BizCode::RouteNotFound, "no such route")
}

async fn not_allowed() -> Response {
    refuse(BizCode::MethodNotAllowed, "use POST")
}

/// A helper's MCP messages (Streamable HTTP, SEP-2575 stateless + SEP-2243
/// routable headers, answered as plain JSON): one message or a batch.
/// Notifications alone are answered 202.
async fn mcp(State(state): State<HttpState>, _local: LocalOnly, headers: HeaderMap, body: Bytes) -> Response {
    let raw_token = bearer_token(&headers).unwrap_or("");
    if raw_token.starts_with("vv_dev_") {
        return refuse(BizCode::Forbidden, "forbidden");
    }
    let token = if matches_local_token(&state, raw_token) {
        String::new()
    } else if raw_token.starts_with(LOCAL_TOKEN_PREFIX) {
        return refuse(BizCode::Unauthorized, vibevalley_i18n::t("server.remote.unauthorized", &[]));
    } else {
        raw_token.to_string()
    };
    let Some(door) = state.ports().mcp else {
        return refuse(BizCode::ServiceUnavailable, "no MCP here");
    };
    let mcp_headers = vibevalley_mcp::HttpHeaders::from_pairs(headers.iter().filter_map(|(name, value)| value.to_str().ok().map(|val| (name.as_str(), val))));
    let Ok(message_json) = std::str::from_utf8(&body) else {
        let error = vibevalley_mcp::RpcResponse::err(vibevalley_mcp::RpcId::Null, vibevalley_mcp::RpcError::parse_error("parse error"));
        return (
            StatusCode::BAD_REQUEST,
            [
                ("content-type", "application/json"),
                (
                    vibevalley_mcp::HEADER_PROTOCOL_VERSION,
                    mcp_headers.protocol_version.as_deref().unwrap_or(vibevalley_mcp::PROTOCOL_STATELESS),
                ),
                ("cache-control", "no-store"),
            ],
            vibevalley_kit::web::Json(error),
        )
            .into_response();
    };
    let validated = match mcp_headers.validate_raw_json(message_json) {
        Ok(v) => v,
        Err(err) => {
            let status = StatusCode::from_u16(err.status).unwrap_or(StatusCode::BAD_REQUEST);
            let encoded = serde_json::to_string(&err.response)
                .unwrap_or_else(|_| r#"{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"internal error"}}"#.to_string());
            return (
                status,
                [
                    ("content-type", "application/json".to_string()),
                    (vibevalley_mcp::HEADER_PROTOCOL_VERSION, err.headers.protocol_version),
                    ("cache-control", err.headers.cache_control.to_string()),
                ],
                encoded,
            )
                .into_response();
        }
    };
    match crate::gateway::api::dispatch_mcp_message_async(door, token, message_json.to_string()).await {
        Ok(Some(answer_json)) => {
            let resp_headers = vibevalley_mcp::build_response_headers(&validated, Some(&answer_json));
            (
                StatusCode::OK,
                [
                    ("content-type", "application/json".to_string()),
                    (vibevalley_mcp::HEADER_PROTOCOL_VERSION, resp_headers.protocol_version),
                    ("cache-control", resp_headers.cache_control.to_string()),
                ],
                answer_json,
            )
                .into_response()
        }
        Ok(None) => {
            let resp_headers = vibevalley_mcp::build_response_headers(&validated, None);
            (
                StatusCode::ACCEPTED,
                [
                    (vibevalley_mcp::HEADER_PROTOCOL_VERSION, resp_headers.protocol_version),
                    ("cache-control", resp_headers.cache_control.to_string()),
                ],
            )
                .into_response()
        }
        Err(_) => {
            let error = vibevalley_mcp::RpcResponse::err(vibevalley_mcp::RpcId::Null, vibevalley_mcp::RpcError::parse_error("parse error"));
            (
                StatusCode::BAD_REQUEST,
                [
                    ("content-type", "application/json".to_string()),
                    (vibevalley_mcp::HEADER_PROTOCOL_VERSION, validated.negotiated_protocol),
                    ("cache-control", "no-store".to_string()),
                ],
                vibevalley_kit::web::Json(error),
            )
                .into_response()
        }
    }
}

/// The op is read from the URL, not a route parameter: the GET routes
/// hand their POSTs here too.
async fn command(State(state): State<HttpState>, Authenticated(ctx): Authenticated, uri: vibevalley_kit::web::http::Uri, body: Bytes) -> Response {
    let path = uri.path().strip_prefix("/api/v1/").unwrap_or_default();
    let op = path.trim_matches('/').replace('/', ".");
    if vibevalley_protocol::NATIVE_ENDPOINTS.iter().any(|endpoint| endpoint.op == op) {
        return refuse(BizCode::RouteNotFound, "this operation is only available in the native app");
    }
    let payload = if body.is_empty() {
        Value::Object(Default::default())
    } else {
        match serde_json::from_slice(&body) {
            Ok(v) => v,
            Err(e) => return refuse(BizCode::InvalidInput, e.to_string()),
        }
    };
    reply(state.server.call_with_async(ctx, op, payload).await)
}

/// Wraps an SSE event stream with cooperative shutdown cancellation and heartbeat pings.
fn sse_with_shutdown<S>(stream: S, shutdown: CancellationToken) -> Response
where
    S: Stream<Item = Event> + Send + 'static,
{
    let guarded = stream.take_until(shutdown.cancelled_owned()).map(Ok::<Event, Infallible>);
    Sse::new(guarded).keep_alive(KeepAlive::new().interval(HEARTBEAT).text("ping")).into_response()
}

/// `GET /api/v1/slice/{name}`: JSON snapshot when `Accept` contains
/// `application/json` or `?once=1`; otherwise SSE (`id: <seq>\ndata: <json>\n\n`)
/// honoring `Last-Event-ID` or `?after=<seq>` over `WatchStream` with zero
/// blocking OS threads per client.
async fn slice(
    State(state): State<HttpState>,
    Authenticated(ctx): Authenticated,
    Path(name): Path<String>,
    Query(query): Query<std::collections::HashMap<String, String>>,
    headers: HeaderMap,
) -> Response {
    if !ctx.has_remote_client_scope() {
        return refuse(BizCode::Forbidden, "remote scope does not permit slice access");
    }
    let Some(kind) = SliceKind::from_str(&name) else {
        return refuse(BizCode::RouteNotFound, format!("unknown slice {name}"));
    };
    let wants_json = query.get("once").map(String::as_str) == Some("1")
        || headers
            .get("accept")
            .and_then(|v| v.to_str().ok())
            .is_some_and(|accept| accept.contains("application/json"));
    if wants_json {
        let json = state.server.slice_snapshot_json_async(kind).await;
        return (StatusCode::OK, [("content-type", "application/json; charset=utf-8")], json.as_bytes().to_vec()).into_response();
    }
    let after_seq = query.get("after").and_then(|v| v.trim().parse::<i64>().ok()).or_else(|| {
        headers
            .get("last-event-id")
            .and_then(|v| v.to_str().ok())
            .and_then(|v| v.trim().parse::<i64>().ok())
    });

    if let Some(sub) = state.server.clone().subscribe_slice_async(kind).await {
        let topic = sub.topic();
        let watch_stream = sub.into_json_watch_stream(after_seq);
        let server = state.server;
        let stream = watch_stream
            .then(move |(seq, json_str)| {
                let server = server.clone();
                async move {
                    if let Some(gate) = server.fault_gate() {
                        if gate.should_disconnect(topic) {
                            return None;
                        }
                        let delay = gate.delay_ms(topic);
                        if delay > 0 {
                            tokio::time::sleep(Duration::from_millis(delay)).await;
                        }
                    }
                    Some(Event::default().id(seq.to_string()).data(&*json_str))
                }
            })
            .take_while(|ev| std::future::ready(ev.is_some()))
            .filter_map(std::future::ready);
        return sse_with_shutdown(stream, state.shutdown);
    }

    refuse(BizCode::ServiceUnavailable, format!("slice stream unavailable for {name}"))
}

async fn live(State(state): State<HttpState>, Authenticated(ctx): Authenticated) -> Response {
    if !ctx.has_remote_client_scope() {
        return refuse(BizCode::Forbidden, "remote scope does not permit live stream");
    }
    if let Some(rx) = state.server.subscribe_live() {
        let stream = BroadcastStream::new(rx).filter_map(|next| {
            let event = match next {
                Ok(ev) => {
                    let data = serde_json::to_string(&ev).unwrap_or_else(|_| "null".into());
                    Some(Event::default().data(data))
                }
                Err(BroadcastStreamRecvError::Lagged(skipped)) => {
                    tracing::warn!(skipped, "http.sse.live broadcast lagged; skipped live events");
                    Some(Event::default().event("lagged").data(serde_json::json!({ "skipped": skipped }).to_string()))
                }
            };
            std::future::ready(event)
        });
        return sse_with_shutdown(stream, state.shutdown);
    }
    let stream = tokio_stream::wrappers::ReceiverStream::new(state.server.live()).map(|item| {
        let data = serde_json::to_string(&item).unwrap_or_else(|_| "null".into());
        Event::default().data(data)
    });
    sse_with_shutdown(stream, state.shutdown)
}

/// Unsubscribes when the client goes away (the stream is dropped).
struct Subscription {
    server: Shared,
    id: u64,
}

impl Drop for Subscription {
    fn drop(&mut self) {
        self.server.unsubscribe(self.id);
    }
}

#[allow(clippy::result_large_err, reason = "Server::subscribe's contract returns the refusal envelope itself")]
async fn subscribe(
    State(state): State<HttpState>,
    Authenticated(ctx): Authenticated,
    Path(name): Path<String>,
    Query(query): Query<std::collections::HashMap<String, String>>,
) -> Response {
    let payload = match serde_json::from_str::<Value>(query.get("payload").map(String::as_str).unwrap_or("{}")) {
        Ok(v) => v,
        Err(e) => return refuse(BizCode::InvalidInput, e.to_string()),
    };
    match open(state.server, state.shutdown, ctx, name, payload).await {
        Ok(stream) => stream,
        Err(envelope) => reply(envelope),
    }
}

fn default_attachment_mime() -> String {
    "application/octet-stream".into()
}

#[derive(serde::Deserialize)]
struct AttachmentFileReply {
    path: String,
    #[serde(rename = "type", default = "default_attachment_mime")]
    r#type: String,
    #[serde(default)]
    name: String,
}

async fn attachment(State(state): State<HttpState>, AuthenticatedQuery(ctx): AuthenticatedQuery, Path(id): Path<String>, headers: HeaderMap) -> Response {
    let server = state.server;
    let envelope = server.call_with_async(ctx, "attachment.file".into(), serde_json::json!({ "id": id })).await;
    if envelope.biz_code != 0 {
        return reply(envelope);
    }
    let Some(file_info) = envelope.data.and_then(|d| serde_json::from_value::<AttachmentFileReply>(d).ok()) else {
        return refuse(BizCode::InternalError, "attachment.file answered no path");
    };
    let spec = FileRangeSpec {
        path: std::path::Path::new(&file_info.path),
        content_type: &file_info.r#type,
        filename: &file_info.name,
        cache_control: "private, max-age=31536000, immutable",
        truncated_msg: "attachment truncated",
    };
    match serve_file_range(&headers, spec).await {
        Ok(response) => response,
        Err(FileServeError::Open(e)) => refuse(BizCode::NotFound, e.to_string()),
        Err(FileServeError::Seek(e)) => refuse(BizCode::InternalError, e.to_string()),
    }
}

#[derive(serde::Deserialize)]
struct NoteCoverReply {
    cover: Option<vibevalley_protocol::NoteCover>,
}

async fn note_cover(State(state): State<HttpState>, AuthenticatedQuery(ctx): AuthenticatedQuery, Path(id): Path<String>, headers: HeaderMap) -> Response {
    let envelope = state.server.call_with_async(ctx, "note.get".into(), serde_json::json!({ "id": id })).await;
    if envelope.biz_code != 0 {
        return reply(envelope);
    }
    let Some(cover) = envelope
        .data
        .and_then(|d| serde_json::from_value::<NoteCoverReply>(d).ok())
        .and_then(|r| r.cover)
    else {
        return StatusCode::NOT_FOUND.into_response();
    };
    let spec = FileRangeSpec {
        path: std::path::Path::new(&cover.path),
        content_type: &cover.mime,
        filename: "cover",
        cache_control: "private, no-cache",
        truncated_msg: "note cover truncated",
    };
    match serve_file_range(&headers, spec).await {
        Ok(response) => response,
        Err(FileServeError::Open(_)) => StatusCode::NOT_FOUND.into_response(),
        Err(FileServeError::Seek(e)) => refuse(BizCode::InternalError, e.to_string()),
    }
}

#[derive(serde::Deserialize)]
#[serde(rename_all = "camelCase")]
struct NoteExportHtmlQuery {
    version: Option<i64>,
    preset: Option<String>,
    include_speaker_notes: Option<bool>,
}

#[derive(serde::Deserialize)]
struct NoteExportHtmlReply {
    path: String,
    filename: String,
}

async fn note_export_html(
    State(state): State<HttpState>,
    AuthenticatedQuery(ctx): AuthenticatedQuery,
    Path(id): Path<String>,
    Query(query): Query<NoteExportHtmlQuery>,
    headers: HeaderMap,
) -> Response {
    let mut payload = serde_json::Map::new();
    payload.insert("id".to_owned(), Value::String(id));
    if let Some(version) = query.version {
        payload.insert("version".to_owned(), serde_json::json!(version));
    }
    if let Some(preset) = query.preset.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
        payload.insert("preset".to_owned(), Value::String(preset.to_owned()));
    }
    if let Some(notes) = query.include_speaker_notes {
        payload.insert("includeSpeakerNotes".to_owned(), Value::Bool(notes));
    }
    let envelope = state.server.call_with_async(ctx, "note.export.html".into(), Value::Object(payload)).await;
    if envelope.biz_code != 0 {
        return reply(envelope);
    }
    let Some(exported) = envelope.data.and_then(|d| serde_json::from_value::<NoteExportHtmlReply>(d).ok()) else {
        return refuse(BizCode::InternalError, "note.export.html answered no path");
    };
    let spec = FileRangeSpec {
        path: std::path::Path::new(&exported.path),
        content_type: "text/html; charset=utf-8",
        filename: &exported.filename,
        cache_control: "private, no-cache",
        truncated_msg: "exported html truncated",
    };
    match serve_file_range(&headers, spec).await {
        Ok(response) => response,
        Err(FileServeError::Open(e)) => refuse(BizCode::NotFound, e.to_string()),
        Err(FileServeError::Seek(e)) => refuse(BizCode::InternalError, e.to_string()),
    }
}

async fn issue_watch(State(state): State<HttpState>, Authenticated(ctx): Authenticated, Path(id): Path<String>) -> Response {
    match open(state.server, state.shutdown, ctx, "issue.watch".into(), serde_json::json!({ "id": id })).await {
        Ok(stream) => stream,
        Err(envelope) if envelope.biz_code == BizCode::Forbidden.code() || envelope.biz_code == BizCode::Unauthorized.code() => reply(envelope),
        Err(_) => StatusCode::NOT_FOUND.into_response(),
    }
}

/// Opens `name` asynchronously with `ctx`; `Ok` is the event stream, which
/// unsubscribes when the client goes away or the listener shuts down.
#[allow(clippy::result_large_err, reason = "Server::subscribe's contract returns the refusal envelope itself")]
async fn open(server: Shared, shutdown: CancellationToken, ctx: CallerContext, name: String, payload: Value) -> Result<Response, Envelope> {
    let (id, rx) = server.clone().subscribe_with_async(ctx, name, payload).await?;
    let guard = Subscription { server, id };
    let stream = tokio_stream::wrappers::ReceiverStream::new(rx).map(move |item| {
        let _keep = &guard;
        let data = serde_json::to_string(&item).unwrap_or_else(|_| "null".into());
        Event::default().data(data)
    });
    Ok(sse_with_shutdown(stream, shutdown))
}
