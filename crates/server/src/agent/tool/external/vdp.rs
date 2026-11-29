//! `vv_vdp_*` live desktop inspection and debugging MCP tools (loopback VDP WebSocket).

use std::path::{Path, PathBuf};
use std::time::Duration;

use base64::Engine;
use futures_util::{SinkExt, StreamExt};
use serde::Deserialize;
use serde::de::DeserializeOwned;
use serde_json::{Value, json};
use tokio::net::TcpStream;
use tokio_tungstenite::tungstenite::Error as WsError;
use tokio_tungstenite::tungstenite::Message as WsMessage;
use tokio_tungstenite::tungstenite::client::IntoClientRequest;
use tokio_tungstenite::{MaybeTlsStream, WebSocketStream};
use vibevalley_mcp::{ContentBlock, ToolCallResult, ToolDef, scrub_tool_result};
use vibevalley_protocol::{
    AttachmentUpload, Secret, VdpCaptureScreenshotParams, VdpCommand, VdpDispatchKeyParams, VdpDispatchMouseParams, VdpEndpointInfo, VdpInputResult,
    VdpMouseButton, VdpMouseEventKind, VdpRequest, VdpScreenshotResult, VdpScreenshotTarget, VdpShellNavigateParams, VdpShellResizeParams,
    VdpShellSetThemeParams, VdpTargetListResult, VdpTypeTextParams, VdpUiPressParams, VdpUiPressResult, VdpUiQueryParams, VdpUiQueryResult, VdpVersionInfo,
    VdpWireMessage, home,
};

use super::{decode_args, format_api_error, non_empty_trimmed, tool_def};
use crate::agent::tool::ToolRegistry;

const DEFAULT_RPC_TIMEOUT: Duration = Duration::from_secs(10);

#[derive(Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
struct VdpOverrideArgs {
    #[serde(default)]
    home: Option<String>,
    #[serde(default)]
    port: Option<u16>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
struct VdpDiscoverArgs {
    #[serde(default)]
    extra_homes: Vec<String>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct VdpNavigateArgs {
    route: String,
    #[serde(flatten)]
    target: VdpOverrideArgs,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct VdpResizeArgs {
    width: f32,
    height: f32,
    #[serde(flatten)]
    target: VdpOverrideArgs,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "lowercase")]
enum ThemeMode {
    Light,
    Dark,
    Toggle,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct VdpThemeArgs {
    mode: ThemeMode,
    #[serde(flatten)]
    target: VdpOverrideArgs,
}

#[derive(Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
struct VdpUiQueryArgs {
    #[serde(default)]
    test_id: Option<String>,
    #[serde(default)]
    text: Option<String>,
    #[serde(default)]
    role: Option<String>,
    #[serde(default)]
    view: Option<String>,
    #[serde(flatten)]
    target: VdpOverrideArgs,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct VdpUiPressArgs {
    test_id: String,
    #[serde(default)]
    view: Option<String>,
    #[serde(flatten)]
    target: VdpOverrideArgs,
}

#[derive(Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
struct VdpScreenshotArgs {
    #[serde(default)]
    target: Option<VdpScreenshotTarget>,
    #[serde(default)]
    width: Option<u32>,
    #[serde(default)]
    height: Option<u32>,
    #[serde(default)]
    out_path: Option<String>,
    #[serde(default)]
    upload_attachment: bool,
    #[serde(default)]
    attachment_name: Option<String>,
    #[serde(flatten)]
    vdp: VdpOverrideArgs,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "lowercase")]
enum InputKind {
    Key,
    Type,
    Click,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct VdpInputArgs {
    kind: InputKind,
    #[serde(default)]
    keys: Option<String>,
    #[serde(default)]
    text: Option<String>,
    #[serde(default)]
    x: Option<f32>,
    #[serde(default)]
    y: Option<f32>,
    #[serde(default)]
    right: bool,
    #[serde(flatten)]
    target: VdpOverrideArgs,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct VdpCallArgs {
    method: String,
    #[serde(default)]
    params: Option<Value>,
    #[serde(default)]
    session_id: Option<String>,
    #[serde(flatten)]
    target: VdpOverrideArgs,
}

pub(super) fn tool_definitions() -> Vec<ToolDef> {
    let vdp_target_props = || {
        json!({
            "home": { "type": "string", "description": "Optional VibeValley home directory override containing debug.json." },
            "port": { "type": "integer", "minimum": 1, "maximum": 65535, "description": "Optional loopback VDP port override." }
        })
    };

    let merge_vdp_props = |mut props: serde_json::Map<String, Value>| -> Value {
        if let Value::Object(target_map) = vdp_target_props() {
            props.extend(target_map);
        }
        Value::Object(props)
    };

    vec![
        tool_def(
            "vv_vdp_discover",
            "Discover running local debuggable VibeValley instances (never returns auth tokens).",
            json!({
                "type": "object",
                "properties": {
                    "extraHomes": {
                        "type": "array",
                        "items": { "type": "string" },
                        "description": "Optional extra VibeValley home directories to scan for debug.json."
                    }
                }
            }),
        ),
        tool_def(
            "vv_vdp_targets",
            "List live inspectable VDP targets (shell, view:*, diorama, webview, server) on a running VibeValley app.",
            json!({
                "type": "object",
                "properties": vdp_target_props()
            }),
        ),
        tool_def(
            "vv_vdp_state",
            "Get live Shell.getState snapshot (active route, theme, window bounds, panes) from a running VibeValley app.",
            json!({
                "type": "object",
                "properties": vdp_target_props()
            }),
        ),
        tool_def(
            "vv_vdp_navigate",
            "Navigate the live VibeValley desktop app to a route (e.g. /issues, /library, /farm, /chat, /settings).",
            json!({
                "type": "object",
                "properties": merge_vdp_props(serde_json::from_value(json!({
                    "route": { "type": "string", "description": "Target route path (e.g. /issues, /library, /farm)." }
                })).expect("static schema")),
                "required": ["route"]
            }),
        ),
        tool_def(
            "vv_vdp_resize",
            "Resize the live VibeValley desktop window in logical pixels.",
            json!({
                "type": "object",
                "properties": merge_vdp_props(serde_json::from_value(json!({
                    "width": { "type": "number", "exclusiveMinimum": 0, "description": "Target window width in logical pixels." },
                    "height": { "type": "number", "exclusiveMinimum": 0, "description": "Target window height in logical pixels." }
                })).expect("static schema")),
                "required": ["width", "height"]
            }),
        ),
        tool_def(
            "vv_vdp_theme",
            "Switch or toggle the live VibeValley desktop theme.",
            json!({
                "type": "object",
                "properties": merge_vdp_props(serde_json::from_value(json!({
                    "mode": { "type": "string", "enum": ["light", "dark", "toggle"], "description": "Target theme mode." }
                })).expect("static schema")),
                "required": ["mode"]
            }),
        ),
        tool_def(
            "vv_vdp_ui_query",
            "Query mounted UI nodes and measured layout bounds by testId, text substring, or semantic role.",
            json!({
                "type": "object",
                "properties": merge_vdp_props(serde_json::from_value(json!({
                    "testId": { "type": "string", "description": "Exact or matching testID." },
                    "text": { "type": "string", "description": "Text substring to match." },
                    "role": { "type": "string", "description": "Semantic/accessibility role." },
                    "view": { "type": "string", "description": "Optional view id (e.g. workbench)." }
                })).expect("static schema"))
            }),
        ),
        tool_def(
            "vv_vdp_ui_press",
            "Press a mounted UI element in the live app by its testID without needing pixel coordinates.",
            json!({
                "type": "object",
                "properties": merge_vdp_props(serde_json::from_value(json!({
                    "testId": { "type": "string", "description": "Element testID to press." },
                    "view": { "type": "string", "description": "Optional view id (e.g. workbench)." }
                })).expect("static schema")),
                "required": ["testId"]
            }),
        ),
        tool_def(
            "vv_vdp_screenshot",
            "Capture a live PNG screenshot via Page.captureScreenshot, optionally save to outPath and/or upload as a VibeValley attachment, and return both an inline image block and a text summary.",
            json!({
                "type": "object",
                "properties": merge_vdp_props(serde_json::from_value(json!({
                    "target": { "type": "string", "enum": ["shell", "webview"], "description": "Capture target surface (default shell)." },
                    "width": { "type": "integer", "minimum": 1, "description": "Optional capture width." },
                    "height": { "type": "integer", "minimum": 1, "description": "Optional capture height." },
                    "outPath": { "type": "string", "description": "Optional destination path to save the decoded PNG file." },
                    "uploadAttachment": { "type": "boolean", "description": "When true, upload the captured PNG via attachment.create and include attachmentId in the summary." },
                    "attachmentName": { "type": "string", "description": "Optional filename when uploadAttachment is true (default screenshot.png)." }
                })).expect("static schema"))
            }),
        ),
        tool_def(
            "vv_vdp_input",
            "Inject keyboard or mouse input into the live VibeValley window.",
            json!({
                "type": "object",
                "properties": merge_vdp_props(serde_json::from_value(json!({
                    "kind": { "type": "string", "enum": ["key", "type", "click"], "description": "Input event kind." },
                    "keys": { "type": "string", "description": "Keystroke descriptor when kind is 'key' (e.g. cmd-k, enter, escape)." },
                    "text": { "type": "string", "description": "UTF-8 text to type when kind is 'type'." },
                    "x": { "type": "number", "description": "Logical X coordinate when kind is 'click'." },
                    "y": { "type": "number", "description": "Logical Y coordinate when kind is 'click'." },
                    "right": { "type": "boolean", "description": "Use right mouse button instead of left when kind is 'click'." }
                })).expect("static schema")),
                "required": ["kind"]
            }),
        ),
        tool_def(
            "vv_vdp_call",
            "Send a raw VDP JSON-RPC 2.0 command (escape hatch for any VDP method).",
            json!({
                "type": "object",
                "properties": merge_vdp_props(serde_json::from_value(json!({
                    "method": { "type": "string", "description": "VDP JSON-RPC method name (e.g. Page.getMetrics, UI.getTree, Server.slice)." },
                    "params": { "type": "object", "description": "Optional JSON params object." },
                    "sessionId": { "type": "string", "description": "Optional attached VDP target session id." }
                })).expect("static schema")),
                "required": ["method"]
            }),
        ),
    ]
}

struct ResolvedVdpEndpoint {
    ws_url: String,
    token: Option<Secret>,
}

fn effective_home(tools: &ToolRegistry, server_home: Option<&Path>) -> PathBuf {
    server_home
        .map(Path::to_path_buf)
        .or_else(|| tools.runtime.config().data_dir.parent().map(Path::to_path_buf))
        .unwrap_or_else(home::home)
}

fn resolve_vdp_endpoint(default_home: &Path, target: &VdpOverrideArgs) -> Result<ResolvedVdpEndpoint, String> {
    let override_home = non_empty_trimmed(target.home.clone()).map(PathBuf::from);
    if let Some(port) = target.port {
        let mut extra = Vec::new();
        if let Some(ref h) = override_home {
            extra.push(h.clone());
        }
        extra.push(default_home.to_path_buf());
        let matched = override_home
            .as_deref()
            .and_then(home::read_debug_endpoint)
            .filter(|info| info.port == port)
            .or_else(|| home::read_debug_endpoint(default_home).filter(|info| info.port == port))
            .or_else(|| home::discover_local_debug_endpoints(&extra).into_iter().find(|info| info.port == port));
        let token = matched.and_then(|info| Secret::new(info.token).trimmed());
        return Ok(ResolvedVdpEndpoint {
            ws_url: format!("ws://127.0.0.1:{port}/devtools"),
            token,
        });
    }

    if let Some(home_dir) = override_home {
        let Some(info) = home::read_debug_endpoint(&home_dir) else {
            return Err(format!(
                "Unreachable: no live VDP debug endpoint in {} (missing or stale debug.json)",
                home_dir.display()
            ));
        };
        return Ok(ResolvedVdpEndpoint {
            ws_url: info.ws_url,
            token: Secret::new(info.token).trimmed(),
        });
    }

    if let Some(info) = home::read_debug_endpoint(default_home) {
        return Ok(ResolvedVdpEndpoint {
            ws_url: info.ws_url,
            token: Secret::new(info.token).trimmed(),
        });
    }

    let mut discovered = home::discover_local_debug_endpoints(&[]);
    match discovered.len() {
        0 => Err("Unreachable: no live VDP debug endpoints found".into()),
        1 => {
            let info: VdpEndpointInfo = discovered.remove(0);
            Ok(ResolvedVdpEndpoint {
                ws_url: info.ws_url,
                token: Secret::new(info.token).trimmed(),
            })
        }
        _ => {
            let listing = discovered
                .iter()
                .map(|ep| format!("{} port={} home={}", ep.channel, ep.port, ep.home))
                .collect::<Vec<_>>()
                .join("; ");
            Err(format!("AmbiguousTarget: multiple live VDP instances found ({listing}); pass `home` or `port`"))
        }
    }
}

struct VdpWsClient {
    ws: WebSocketStream<MaybeTlsStream<TcpStream>>,
    next_id: u64,
}

impl VdpWsClient {
    async fn connect(endpoint: &ResolvedVdpEndpoint) -> Result<Self, String> {
        let _ = rustls::crypto::ring::default_provider().install_default();
        let mut request = endpoint
            .ws_url
            .as_str()
            .into_client_request()
            .map_err(|e| format!("InvalidValue: invalid VDP WebSocket URL {:?}: {e}", endpoint.ws_url))?;
        if let Some(tok) = endpoint.token.as_ref().filter(|t| !t.is_empty()) {
            let header_value = format!("Bearer {}", tok.expose())
                .parse()
                .map_err(|_| "InvalidValue: VDP token contains invalid HTTP header characters".to_owned())?;
            request.headers_mut().insert("Authorization", header_value);
        }
        request.headers_mut().insert("X-VibeValley-Client", "mcp".parse().expect("valid static header"));

        let connect_res = tokio::time::timeout(Duration::from_secs(5), tokio_tungstenite::connect_async(request))
            .await
            .map_err(|_| format!("Unreachable: timed out connecting to {}", endpoint.ws_url))?;

        let (ws, _) = match connect_res {
            Ok(pair) => pair,
            Err(WsError::Http(resp)) => {
                let status = resp.status().as_u16();
                let body = resp.body().as_deref().map(|b| String::from_utf8_lossy(b).into_owned()).unwrap_or_default();
                return Err(format!("VDP HTTP {status}: {}", body.trim()));
            }
            Err(err) => return Err(format!("Unreachable: cannot connect to VDP at {}: {err}", endpoint.ws_url)),
        };

        Ok(Self { ws, next_id: 1 })
    }

    async fn call_raw(&mut self, method: &str, params: Value, session_id: Option<String>, timeout: Duration) -> Result<Value, String> {
        let id = self.next_id;
        self.next_id = self.next_id.saturating_add(1);
        let req = VdpRequest::new(id, method, params, session_id);
        let wire = serde_json::to_string(&req).map_err(|e| format!("Encode: {e}"))?;
        self.ws
            .send(WsMessage::Text(wire.into()))
            .await
            .map_err(|e| format!("Disconnected: failed to send VDP request {method}: {e}"))?;

        tokio::time::timeout(timeout, async {
            loop {
                match self.ws.next().await {
                    Some(Ok(WsMessage::Text(text))) => {
                        let msg: VdpWireMessage = serde_json::from_str(text.as_str()).map_err(|e| format!("Decode: {e}"))?;
                        match msg {
                            VdpWireMessage::Response(res) if res.id == id => {
                                return res.into_result().map_err(|err| format!("{} (code {})", err.message, err.code));
                            }
                            VdpWireMessage::Response(_) | VdpWireMessage::Event(_) => continue,
                        }
                    }
                    Some(Ok(WsMessage::Ping(payload))) => {
                        let _ = self.ws.send(WsMessage::Pong(payload)).await;
                    }
                    Some(Ok(WsMessage::Pong(_) | WsMessage::Binary(_) | WsMessage::Frame(_))) => continue,
                    Some(Ok(WsMessage::Close(_))) | None => {
                        return Err(format!("Disconnected: VDP connection closed while waiting for {method}"));
                    }
                    Some(Err(err)) => return Err(format!("Disconnected: VDP WebSocket error: {err}")),
                }
            }
        })
        .await
        .map_err(|_| format!("Timeout: VDP call {method} timed out after {}ms", timeout.as_millis()))?
    }

    async fn call_command(&mut self, cmd: &VdpCommand, timeout: Duration) -> Result<Value, String> {
        self.call_raw(cmd.method(), cmd.to_params(), None, timeout).await
    }

    async fn call_typed<T: DeserializeOwned>(&mut self, cmd: &VdpCommand, timeout: Duration) -> Result<T, String> {
        let value = self.call_command(cmd, timeout).await?;
        serde_json::from_value(value).map_err(|e| format!("Decode: {e}"))
    }

    async fn close(mut self) {
        let _ = self.ws.close(None).await;
    }
}

fn redact_vdp_result(mut result: ToolCallResult, secrets: &[&Secret]) -> ToolCallResult {
    let raw: Vec<&str> = secrets.iter().map(|s| s.expose()).collect();
    scrub_tool_result(&mut result, &raw);
    result
}

async fn with_vdp_ws<F, Fut>(tools: &ToolRegistry, server_home: Option<&Path>, override_args: &VdpOverrideArgs, f: F) -> ToolCallResult
where
    F: FnOnce(VdpWsClient) -> Fut,
    Fut: std::future::Future<Output = Result<(ToolCallResult, VdpWsClient), (String, VdpWsClient)>>,
{
    let default_home = effective_home(tools, server_home);
    let endpoint = match resolve_vdp_endpoint(&default_home, override_args) {
        Ok(ep) => ep,
        Err(msg) => return ToolCallResult::error(msg),
    };
    let secrets: Vec<&Secret> = endpoint.token.iter().collect();
    let ws = match VdpWsClient::connect(&endpoint).await {
        Ok(ws) => ws,
        Err(msg) => return redact_vdp_result(ToolCallResult::error(msg), &secrets),
    };
    let res = match f(ws).await {
        Ok((res, ws)) => {
            ws.close().await;
            res
        }
        Err((msg, ws)) => {
            ws.close().await;
            ToolCallResult::error(msg)
        }
    };
    redact_vdp_result(res, &secrets)
}

pub(super) async fn tool_vdp_discover(tools: &ToolRegistry, server_home: Option<&Path>, raw_args: Value) -> ToolCallResult {
    let args: VdpDiscoverArgs = match decode_args("vv_vdp_discover", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let mut extra: Vec<PathBuf> = args
        .extra_homes
        .into_iter()
        .filter_map(|p| {
            let trimmed = p.trim();
            (!trimmed.is_empty()).then(|| PathBuf::from(trimmed))
        })
        .collect();
    extra.push(effective_home(tools, server_home));

    let discovered = home::discover_local_debug_endpoints(&extra);
    let tokens: Vec<Secret> = discovered.iter().map(|ep| Secret::new(ep.token.clone())).collect();
    let instances: Vec<VdpVersionInfo> = discovered.into_iter().map(|ep| ep.version_info()).collect();
    let secrets: Vec<&Secret> = tokens.iter().collect();
    redact_vdp_result(
        ToolCallResult::json(&json!({
            "count": instances.len(),
            "instances": instances,
        })),
        &secrets,
    )
}

pub(super) async fn tool_vdp_targets(tools: &ToolRegistry, server_home: Option<&Path>, raw_args: Value) -> ToolCallResult {
    let args: VdpOverrideArgs = match decode_args("vv_vdp_targets", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    with_vdp_ws(tools, server_home, &args, |mut ws| async move {
        match ws.call_typed::<VdpTargetListResult>(&VdpCommand::TargetList, DEFAULT_RPC_TIMEOUT).await {
            Ok(res) => Ok((ToolCallResult::json(&res), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}

pub(super) async fn tool_vdp_state(tools: &ToolRegistry, server_home: Option<&Path>, raw_args: Value) -> ToolCallResult {
    let args: VdpOverrideArgs = match decode_args("vv_vdp_state", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    with_vdp_ws(tools, server_home, &args, |mut ws| async move {
        match ws.call_command(&VdpCommand::ShellGetState, DEFAULT_RPC_TIMEOUT).await {
            Ok(val) => Ok((ToolCallResult::json(&val), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}

pub(super) async fn tool_vdp_navigate(tools: &ToolRegistry, server_home: Option<&Path>, raw_args: Value) -> ToolCallResult {
    let args: VdpNavigateArgs = match decode_args("vv_vdp_navigate", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let route = args.route.trim().to_string();
    if route.is_empty() {
        return ToolCallResult::error("vv_vdp_navigate requires a non-empty route");
    }
    with_vdp_ws(tools, server_home, &args.target, |mut ws| async move {
        let cmd = VdpCommand::ShellNavigate(VdpShellNavigateParams { route });
        match ws.call_command(&cmd, DEFAULT_RPC_TIMEOUT).await {
            Ok(val) => Ok((ToolCallResult::json(&val), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}

pub(super) async fn tool_vdp_resize(tools: &ToolRegistry, server_home: Option<&Path>, raw_args: Value) -> ToolCallResult {
    let args: VdpResizeArgs = match decode_args("vv_vdp_resize", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    if !args.width.is_finite() || !args.height.is_finite() || args.width <= 0.0 || args.height <= 0.0 {
        return ToolCallResult::error("vv_vdp_resize requires positive finite width and height");
    }
    with_vdp_ws(tools, server_home, &args.target, |mut ws| async move {
        let cmd = VdpCommand::ShellResize(VdpShellResizeParams {
            width: args.width,
            height: args.height,
        });
        match ws.call_command(&cmd, DEFAULT_RPC_TIMEOUT).await {
            Ok(val) => Ok((ToolCallResult::json(&val), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}

pub(super) async fn tool_vdp_theme(tools: &ToolRegistry, server_home: Option<&Path>, raw_args: Value) -> ToolCallResult {
    let args: VdpThemeArgs = match decode_args("vv_vdp_theme", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let dark = match args.mode {
        ThemeMode::Dark => Some(true),
        ThemeMode::Light => Some(false),
        ThemeMode::Toggle => None,
    };
    with_vdp_ws(tools, server_home, &args.target, |mut ws| async move {
        let cmd = VdpCommand::ShellSetTheme(VdpShellSetThemeParams { dark });
        match ws.call_command(&cmd, DEFAULT_RPC_TIMEOUT).await {
            Ok(val) => Ok((ToolCallResult::json(&val), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}

pub(super) async fn tool_vdp_ui_query(tools: &ToolRegistry, server_home: Option<&Path>, raw_args: Value) -> ToolCallResult {
    let args: VdpUiQueryArgs = match decode_args("vv_vdp_ui_query", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    with_vdp_ws(tools, server_home, &args.target, |mut ws| async move {
        let cmd = VdpCommand::UiQuery(VdpUiQueryParams {
            test_id: non_empty_trimmed(args.test_id),
            text: non_empty_trimmed(args.text),
            role: non_empty_trimmed(args.role),
            view: non_empty_trimmed(args.view),
        });
        match ws.call_typed::<VdpUiQueryResult>(&cmd, DEFAULT_RPC_TIMEOUT).await {
            Ok(res) => Ok((ToolCallResult::json(&res), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}

pub(super) async fn tool_vdp_ui_press(tools: &ToolRegistry, server_home: Option<&Path>, raw_args: Value) -> ToolCallResult {
    let args: VdpUiPressArgs = match decode_args("vv_vdp_ui_press", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let test_id = args.test_id.trim().to_string();
    if test_id.is_empty() {
        return ToolCallResult::error("vv_vdp_ui_press requires a non-empty testId");
    }
    with_vdp_ws(tools, server_home, &args.target, |mut ws| async move {
        let cmd = VdpCommand::UiPress(VdpUiPressParams {
            test_id,
            view: non_empty_trimmed(args.view),
        });
        match ws.call_typed::<VdpUiPressResult>(&cmd, DEFAULT_RPC_TIMEOUT).await {
            Ok(res) => Ok((ToolCallResult::json(&res), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}

pub(super) async fn tool_vdp_screenshot(tools: &ToolRegistry, server_home: Option<&Path>, raw_args: Value) -> ToolCallResult {
    let args: VdpScreenshotArgs = match decode_args("vv_vdp_screenshot", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let out_path = non_empty_trimmed(args.out_path).map(PathBuf::from);
    let upload_attachment = args.upload_attachment;
    let attachment_name = non_empty_trimmed(args.attachment_name)
        .or_else(|| out_path.as_ref().and_then(|p| p.file_name()).and_then(|n| n.to_str()).map(ToString::to_string))
        .unwrap_or_else(|| "screenshot.png".into());

    let default_home = effective_home(tools, server_home);
    let endpoint = match resolve_vdp_endpoint(&default_home, &args.vdp) {
        Ok(ep) => ep,
        Err(msg) => return ToolCallResult::error(msg),
    };
    let secrets: Vec<&Secret> = endpoint.token.iter().collect();
    let mut ws = match VdpWsClient::connect(&endpoint).await {
        Ok(ws) => ws,
        Err(msg) => return redact_vdp_result(ToolCallResult::error(msg), &secrets),
    };
    let cmd = VdpCommand::PageCaptureScreenshot(VdpCaptureScreenshotParams {
        target: args.target,
        width: args.width,
        height: args.height,
    });
    let shot_res = ws.call_typed::<VdpScreenshotResult>(&cmd, DEFAULT_RPC_TIMEOUT).await;
    ws.close().await;

    let shot = match shot_res {
        Ok(s) => s,
        Err(msg) => return redact_vdp_result(ToolCallResult::error(msg), &secrets),
    };

    let raw_b64 = shot.data.trim().to_string();
    let bytes = match base64::engine::general_purpose::STANDARD.decode(&raw_b64) {
        Ok(b) => b,
        Err(err) => {
            return redact_vdp_result(ToolCallResult::error(format!("Decode: invalid screenshot base64 payload: {err}")), &secrets);
        }
    };

    if let Some(ref path) = out_path {
        if let Some(parent) = path.parent().filter(|p| !p.as_os_str().is_empty())
            && let Err(err) = tokio::fs::create_dir_all(parent).await
        {
            return redact_vdp_result(
                ToolCallResult::error(format!("File: failed to create directory {}: {err}", parent.display())),
                &secrets,
            );
        }
        if let Err(err) = tokio::fs::write(path, &bytes).await {
            return redact_vdp_result(ToolCallResult::error(format!("File: failed to write {}: {err}", path.display())), &secrets);
        }
    }

    let mime = if shot.mime.trim().is_empty() { "image/png".to_string() } else { shot.mime };

    let uploaded = if upload_attachment {
        let req = AttachmentUpload {
            name: attachment_name,
            r#type: mime.clone(),
            data: raw_b64.clone(),
        };
        match tools.storage.attach_async(req).await {
            Ok(att) => Some(att),
            Err(err) => return redact_vdp_result(ToolCallResult::error(format_api_error(&err)), &secrets),
        }
    } else {
        None
    };

    let mut summary = format!("Captured {}x{} screenshot ({mime}, {} bytes)", shot.width, shot.height, bytes.len());
    if let Some(ref path) = out_path {
        summary.push_str(&format!(" saved to {}", path.display()));
    }
    if let Some(ref att) = uploaded {
        summary.push_str(&format!(" attachmentId={}", att.id));
    }

    redact_vdp_result(
        ToolCallResult {
            content: vec![
                ContentBlock::Image {
                    data: raw_b64,
                    mime_type: mime,
                },
                ContentBlock::Text { text: summary },
            ],
            is_error: false,
        },
        &secrets,
    )
}

pub(super) async fn tool_vdp_input(tools: &ToolRegistry, server_home: Option<&Path>, raw_args: Value) -> ToolCallResult {
    let args: VdpInputArgs = match decode_args("vv_vdp_input", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let cmd = match args.kind {
        InputKind::Key => {
            let Some(keys) = non_empty_trimmed(args.keys) else {
                return ToolCallResult::error("vv_vdp_input with kind='key' requires non-empty 'keys'");
            };
            VdpCommand::InputDispatchKey(VdpDispatchKeyParams { keys })
        }
        InputKind::Type => {
            let Some(text) = args.text else {
                return ToolCallResult::error("vv_vdp_input with kind='type' requires 'text'");
            };
            VdpCommand::InputTypeText(VdpTypeTextParams { text })
        }
        InputKind::Click => {
            let (Some(x), Some(y)) = (args.x, args.y) else {
                return ToolCallResult::error("vv_vdp_input with kind='click' requires numeric 'x' and 'y'");
            };
            if !x.is_finite() || !y.is_finite() {
                return ToolCallResult::error("vv_vdp_input click coordinates must be finite numbers");
            }
            VdpCommand::InputDispatchMouse(VdpDispatchMouseParams {
                kind: VdpMouseEventKind::Click,
                x,
                y,
                button: Some(if args.right { VdpMouseButton::Right } else { VdpMouseButton::Left }),
                end_x: None,
                end_y: None,
            })
        }
    };

    with_vdp_ws(tools, server_home, &args.target, |mut ws| async move {
        match ws.call_typed::<VdpInputResult>(&cmd, DEFAULT_RPC_TIMEOUT).await {
            Ok(res) => Ok((ToolCallResult::json(&res), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}

pub(super) async fn tool_vdp_call(tools: &ToolRegistry, server_home: Option<&Path>, raw_args: Value) -> ToolCallResult {
    let args: VdpCallArgs = match decode_args("vv_vdp_call", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let method = args.method.trim().to_string();
    if method.is_empty() {
        return ToolCallResult::error("vv_vdp_call requires a non-empty method");
    }
    let params = args.params.filter(|v| !v.is_null()).unwrap_or_else(|| json!({}));
    let session_id = non_empty_trimmed(args.session_id);
    with_vdp_ws(tools, server_home, &args.target, |mut ws| async move {
        match ws.call_raw(&method, params, session_id, DEFAULT_RPC_TIMEOUT).await {
            Ok(val) => Ok((ToolCallResult::json(&val), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}
