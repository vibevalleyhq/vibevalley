//! `vv_vdp_*` live desktop inspection and debugging MCP tools (loopback VDP WebSocket).

use std::path::{Path, PathBuf};
use std::time::Duration;

use base64::Engine;
use futures_util::{SinkExt, StreamExt};
use schemars::JsonSchema;
use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use tokio::net::TcpStream;
use tokio_tungstenite::tungstenite::Error as WsError;
use tokio_tungstenite::tungstenite::Message as WsMessage;
use tokio_tungstenite::tungstenite::client::IntoClientRequest;
use tokio_tungstenite::{MaybeTlsStream, WebSocketStream};
use vibevalley_mcp::{ContentBlock, ToolCallResult, scrub_tool_result};
use vibevalley_protocol::{
    AttachmentUpload, Secret, VdpCaptureScreenshotParams, VdpCommand, VdpDispatchKeyParams, VdpDispatchMouseParams, VdpEndpointInfo, VdpInputResult,
    VdpMouseButton, VdpMouseEventKind, VdpRequest, VdpScreenshotResult, VdpScreenshotTarget, VdpShellNavigateParams, VdpShellResizeParams,
    VdpShellSetThemeParams, VdpTargetListResult, VdpTypeTextParams, VdpUiPressParams, VdpUiPressResult, VdpUiQueryParams, VdpUiQueryResult, VdpVersionInfo,
    VdpWireMessage, home,
};

use super::util::{ExternalTool, ToolResult};
use crate::agent::tool::ToolRegistry;
use crate::agent::tool::shared::{format_api_error, non_empty_trimmed, require_non_empty};

const DEFAULT_RPC_TIMEOUT: Duration = Duration::from_secs(10);

#[derive(Debug, Default, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct VdpOverrideArgs {
    #[serde(default)]
    home: Option<String>,
    #[serde(default)]
    port: Option<u16>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct VdpTargetArgs<P> {
    #[serde(flatten)]
    params: P,
    #[serde(flatten)]
    target: VdpOverrideArgs,
}

#[derive(Debug, Default, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct VdpDiscoverArgs {
    #[serde(default)]
    extra_homes: Vec<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize, JsonSchema)]
#[serde(rename_all = "lowercase")]
enum ThemeMode {
    Light,
    Dark,
    Toggle,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct VdpThemeArgs {
    mode: ThemeMode,
    #[serde(flatten)]
    target: VdpOverrideArgs,
}

#[derive(Debug, Default, Deserialize, JsonSchema)]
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

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize, JsonSchema)]
#[serde(rename_all = "lowercase")]
enum InputKind {
    Key,
    Type,
    Click,
}

#[derive(Debug, Deserialize, JsonSchema)]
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

#[derive(Debug, Deserialize, JsonSchema)]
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

pub(super) fn tool_definitions() -> Vec<ExternalTool> {
    external_tools! {
        "vv_vdp_discover", "vdp.discover", VdpDiscoverArgs => tool_vdp_discover: "Discover running local debuggable VibeValley instances.";
        "vv_vdp_targets", "vdp.Target.list", VdpOverrideArgs => tool_vdp_targets: "List live inspectable VDP targets on a running VibeValley app.";
        "vv_vdp_state", "vdp.Shell.getState", VdpOverrideArgs => tool_vdp_state: "Get live Shell.getState snapshot (route, theme, bounds, panes).";
        "vv_vdp_navigate", "vdp.Shell.navigate", VdpTargetArgs<VdpShellNavigateParams> => tool_vdp_navigate: "Navigate the live VibeValley desktop app to a route.";
        "vv_vdp_resize", "vdp.Shell.resize", VdpTargetArgs<VdpShellResizeParams> => tool_vdp_resize: "Resize the live VibeValley desktop window in logical pixels.";
        "vv_vdp_theme", "vdp.Shell.setTheme", VdpThemeArgs => tool_vdp_theme: "Switch or toggle the live VibeValley desktop theme.";
        "vv_vdp_ui_query", "vdp.UI.query", VdpTargetArgs<VdpUiQueryParams> => tool_vdp_ui_query: "Query mounted UI nodes and bounds by testId, text, or role.";
        "vv_vdp_ui_press", "vdp.UI.press", VdpTargetArgs<VdpUiPressParams> => tool_vdp_ui_press: "Press a mounted UI element in the live app by its testID.";
        "vv_vdp_screenshot", "vdp.Page.captureScreenshot", VdpScreenshotArgs => tool_vdp_screenshot: "Capture a live PNG screenshot (with optional save or upload).";
        "vv_vdp_input", "vdp.Input.dispatch", VdpInputArgs => tool_vdp_input: "Inject keyboard or mouse input into the live VibeValley window.";
        "vv_vdp_call", "vdp.call", VdpCallArgs => tool_vdp_call: "Send a raw VDP JSON-RPC 2.0 command.";
    }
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
        return Ok(ResolvedVdpEndpoint {
            ws_url: format!("ws://127.0.0.1:{port}/devtools"),
            token: matched.and_then(|info| Secret::new(info.token).trimmed()),
        });
    }
    if let Some(home_dir) = override_home {
        let info = home::read_debug_endpoint(&home_dir).ok_or_else(|| {
            format!(
                "Unreachable: no live VDP debug endpoint in {} (missing or stale debug.json)",
                home_dir.display()
            )
        })?;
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
        let wire = serde_json::to_string(&VdpRequest::new(id, method, params, session_id)).map_err(|e| format!("Encode: {e}"))?;
        self.ws
            .send(WsMessage::Text(wire.into()))
            .await
            .map_err(|e| format!("Disconnected: failed to send VDP request {method}: {e}"))?;

        tokio::time::timeout(timeout, async {
            loop {
                match self.ws.next().await {
                    Some(Ok(WsMessage::Text(text))) => match serde_json::from_str::<VdpWireMessage>(text.as_str()).map_err(|e| format!("Decode: {e}"))? {
                        VdpWireMessage::Response(res) if res.id == id => {
                            return res.into_result().map_err(|err| format!("{} (code {})", err.message, err.code));
                        }
                        VdpWireMessage::Response(_) | VdpWireMessage::Event(_) => continue,
                    },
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
        serde_json::from_value(self.call_command(cmd, timeout).await?).map_err(|e| format!("Decode: {e}"))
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

async fn with_vdp_ws<F, Fut>(tools: &ToolRegistry, server_home: Option<&Path>, override_args: &VdpOverrideArgs, f: F) -> ToolResult
where
    F: FnOnce(VdpWsClient) -> Fut,
    Fut: std::future::Future<Output = Result<(ToolCallResult, VdpWsClient), (String, VdpWsClient)>>,
{
    let default_home = effective_home(tools, server_home);
    let endpoint = resolve_vdp_endpoint(&default_home, override_args)?;
    let secrets: Vec<&Secret> = endpoint.token.iter().collect();
    let ws = match VdpWsClient::connect(&endpoint).await {
        Ok(ws) => ws,
        Err(msg) => return Ok(redact_vdp_result(ToolCallResult::error(msg), &secrets)),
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
    Ok(redact_vdp_result(res, &secrets))
}

async fn run_vdp_command(tools: &ToolRegistry, server_home: Option<&Path>, target: &VdpOverrideArgs, cmd: VdpCommand) -> ToolResult {
    with_vdp_ws(tools, server_home, target, |mut ws| async move {
        match ws.call_command(&cmd, DEFAULT_RPC_TIMEOUT).await {
            Ok(val) => Ok((ToolCallResult::json(&val), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}

async fn run_vdp_typed<T: DeserializeOwned + Serialize>(
    tools: &ToolRegistry,
    server_home: Option<&Path>,
    target: &VdpOverrideArgs,
    cmd: VdpCommand,
) -> ToolResult {
    with_vdp_ws(tools, server_home, target, |mut ws| async move {
        match ws.call_typed::<T>(&cmd, DEFAULT_RPC_TIMEOUT).await {
            Ok(res) => Ok((ToolCallResult::json(&res), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}

async fn tool_vdp_discover(tools: &ToolRegistry, server_home: Option<&Path>, _name: &'static str, args: VdpDiscoverArgs) -> ToolResult {
    let mut extra: Vec<PathBuf> = args
        .extra_homes
        .into_iter()
        .filter_map(|p| non_empty_trimmed(Some(p)).map(PathBuf::from))
        .collect();
    extra.push(effective_home(tools, server_home));
    let discovered = home::discover_local_debug_endpoints(&extra);
    let tokens: Vec<Secret> = discovered.iter().map(|ep| Secret::new(ep.token.clone())).collect();
    let instances: Vec<VdpVersionInfo> = discovered.into_iter().map(|ep| ep.version_info()).collect();
    let secrets: Vec<&Secret> = tokens.iter().collect();
    Ok(redact_vdp_result(
        ToolCallResult::json(&json!({ "count": instances.len(), "instances": instances })),
        &secrets,
    ))
}

async fn tool_vdp_targets(tools: &ToolRegistry, server_home: Option<&Path>, _name: &'static str, args: VdpOverrideArgs) -> ToolResult {
    run_vdp_typed::<VdpTargetListResult>(tools, server_home, &args, VdpCommand::TargetList).await
}

async fn tool_vdp_state(tools: &ToolRegistry, server_home: Option<&Path>, _name: &'static str, args: VdpOverrideArgs) -> ToolResult {
    run_vdp_command(tools, server_home, &args, VdpCommand::ShellGetState).await
}

async fn tool_vdp_navigate(tools: &ToolRegistry, home: Option<&Path>, tool_name: &'static str, args: VdpTargetArgs<VdpShellNavigateParams>) -> ToolResult {
    let route = require_non_empty(tool_name, "route", &args.params.route)?;
    run_vdp_command(tools, home, &args.target, VdpCommand::ShellNavigate(VdpShellNavigateParams { route })).await
}

async fn tool_vdp_resize(tools: &ToolRegistry, home: Option<&Path>, tool_name: &'static str, args: VdpTargetArgs<VdpShellResizeParams>) -> ToolResult {
    let (width, height) = (args.params.width, args.params.height);
    if !width.is_finite() || !height.is_finite() || width <= 0.0 || height <= 0.0 {
        return Err(format!("{tool_name} requires positive finite width and height"));
    }
    run_vdp_command(tools, home, &args.target, VdpCommand::ShellResize(VdpShellResizeParams { width, height })).await
}

async fn tool_vdp_theme(tools: &ToolRegistry, home: Option<&Path>, _name: &'static str, args: VdpThemeArgs) -> ToolResult {
    let dark = match args.mode {
        ThemeMode::Dark => Some(true),
        ThemeMode::Light => Some(false),
        ThemeMode::Toggle => None,
    };
    run_vdp_command(tools, home, &args.target, VdpCommand::ShellSetTheme(VdpShellSetThemeParams { dark })).await
}

async fn tool_vdp_ui_query(tools: &ToolRegistry, home: Option<&Path>, _name: &'static str, args: VdpTargetArgs<VdpUiQueryParams>) -> ToolResult {
    let cmd = VdpCommand::UiQuery(VdpUiQueryParams {
        test_id: non_empty_trimmed(args.params.test_id),
        text: non_empty_trimmed(args.params.text),
        role: non_empty_trimmed(args.params.role),
        view: non_empty_trimmed(args.params.view),
    });
    run_vdp_typed::<VdpUiQueryResult>(tools, home, &args.target, cmd).await
}

async fn tool_vdp_ui_press(tools: &ToolRegistry, home: Option<&Path>, tool_name: &'static str, args: VdpTargetArgs<VdpUiPressParams>) -> ToolResult {
    let cmd = VdpCommand::UiPress(VdpUiPressParams {
        test_id: require_non_empty(tool_name, "testId", &args.params.test_id)?,
        view: non_empty_trimmed(args.params.view),
    });
    run_vdp_typed::<VdpUiPressResult>(tools, home, &args.target, cmd).await
}

async fn tool_vdp_screenshot(tools: &ToolRegistry, server_home: Option<&Path>, _name: &'static str, args: VdpScreenshotArgs) -> ToolResult {
    let out_path = non_empty_trimmed(args.out_path).map(PathBuf::from);
    let upload_attachment = args.upload_attachment;
    let attachment_name = non_empty_trimmed(args.attachment_name)
        .or_else(|| out_path.as_ref().and_then(|p| p.file_name()).and_then(|n| n.to_str()).map(ToString::to_string))
        .unwrap_or_else(|| "screenshot.png".into());
    let cmd = VdpCommand::PageCaptureScreenshot(VdpCaptureScreenshotParams {
        target: args.target,
        width: args.width,
        height: args.height,
    });
    with_vdp_ws(tools, server_home, &args.vdp, |mut ws| async move {
        let shot = match ws.call_typed::<VdpScreenshotResult>(&cmd, DEFAULT_RPC_TIMEOUT).await {
            Ok(s) => s,
            Err(msg) => return Err((msg, ws)),
        };
        let raw_b64 = shot.data.trim().to_string();
        let bytes = match base64::engine::general_purpose::STANDARD.decode(&raw_b64) {
            Ok(b) => b,
            Err(err) => return Err((format!("Decode: invalid screenshot base64 payload: {err}"), ws)),
        };
        if let Some(ref path) = out_path {
            if let Some(parent) = path.parent().filter(|p| !p.as_os_str().is_empty())
                && let Err(err) = tokio::fs::create_dir_all(parent).await
            {
                return Err((format!("File: failed to create directory {}: {err}", parent.display()), ws));
            }
            if let Err(err) = tokio::fs::write(path, &bytes).await {
                return Err((format!("File: failed to write {}: {err}", path.display()), ws));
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
                Err(err) => return Err((format_api_error(&err), ws)),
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
        Ok((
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
            ws,
        ))
    })
    .await
}

async fn tool_vdp_input(tools: &ToolRegistry, home: Option<&Path>, tool_name: &'static str, args: VdpInputArgs) -> ToolResult {
    let cmd = match args.kind {
        InputKind::Key => {
            let keys = non_empty_trimmed(args.keys).ok_or_else(|| format!("{tool_name} with kind='key' requires non-empty 'keys'"))?;
            VdpCommand::InputDispatchKey(VdpDispatchKeyParams { keys })
        }
        InputKind::Type => {
            let text = args.text.ok_or("vv_vdp_input with kind='type' requires 'text'")?;
            VdpCommand::InputTypeText(VdpTypeTextParams { text })
        }
        InputKind::Click => {
            let (Some(x), Some(y)) = (args.x, args.y) else {
                return Err("vv_vdp_input with kind='click' requires numeric 'x' and 'y'".into());
            };
            if !x.is_finite() || !y.is_finite() {
                return Err("vv_vdp_input click coordinates must be finite numbers".into());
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
    run_vdp_typed::<VdpInputResult>(tools, home, &args.target, cmd).await
}

async fn tool_vdp_call(tools: &ToolRegistry, home: Option<&Path>, tool_name: &'static str, args: VdpCallArgs) -> ToolResult {
    let method = require_non_empty(tool_name, "method", &args.method)?;
    let params = args.params.filter(|v| !v.is_null()).unwrap_or_else(|| json!({}));
    let session_id = non_empty_trimmed(args.session_id);
    with_vdp_ws(tools, home, &args.target, |mut ws| async move {
        match ws.call_raw(&method, params, session_id, DEFAULT_RPC_TIMEOUT).await {
            Ok(val) => Ok((ToolCallResult::json(&val), ws)),
            Err(err) => Err((err, ws)),
        }
    })
    .await
}
