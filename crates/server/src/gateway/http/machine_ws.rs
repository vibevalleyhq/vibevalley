//! `GET /api/v1/machine/ws`: authenticated bidirectional WebSocket transport for
//! remote execution machines and ephemeral sandboxes.
//!
//! Security wall:
//! - Mounted on both loopback and remote routers; NEVER falls back to `LocalOwner`.
//! - Authenticates strictly via `RemoteAuth` (`Authorization: Bearer <token>` or `?token=`).
//! - Missing/invalid/revoked tokens -> HTTP 401 (`BizCode::Unauthorized`).
//! - Wrong scope (e.g. `remote:default` client token) -> HTTP 403 (`BizCode::Forbidden`);
//!   requires `SCOPE_REMOTE_MACHINE` (`"remote:runtime"`).
//! - Every text frame decodes into strongly typed `MachineWireFrame` at the door;
//!   `MachineMcpRequest` tunnels through `GatewayPorts::mcp` with zero business-domain imports.

use std::sync::Arc;
use std::time::Duration;

use tracing::Instrument as _;
use vibevalley_kit::sync::CancellationToken;
use vibevalley_kit::web::extract::State;
use vibevalley_kit::web::extract::ws::rejection::WebSocketUpgradeRejection;
use vibevalley_kit::web::extract::ws::{WebSocket, WebSocketUpgrade};
use vibevalley_kit::web::response::IntoResponse;
use vibevalley_kit::web::ws::{ServerWs, WsFrame};
use vibevalley_protocol::{BizCode, MachinePing, MachinePong, MachineWireError, MachineWireFrame};

use crate::gateway::api::{MachineConnection, RemoteDeviceIdentity, Server, ServerExt as _, SharedMachineBus};

use super::auth::MachineAuth;
use super::shared::{HttpError, HttpResult, HttpState};

const WS_CHANNEL_CAPACITY: usize = 256;
const HEARTBEAT_INTERVAL: Duration = Duration::from_secs(15);

pub(super) async fn upgrade(
    State(state): State<HttpState>,
    MachineAuth(identity): MachineAuth,
    ws: Result<WebSocketUpgrade, WebSocketUpgradeRejection>,
) -> HttpResult {
    let ports = state.ports();
    let bus = ports
        .machine
        .ok_or_else(|| HttpError::new(BizCode::ServiceUnavailable, "machine bus unavailable"))?;
    let clock = ports.clock.unwrap_or_else(vibevalley_kit::time::system_clock);

    let ws = match ws {
        Ok(ws) => ws,
        Err(rejection) => return Ok(rejection.into_response()),
    };

    let server = state.server;
    let shutdown = state.shutdown;
    let span = tracing::debug_span!("machine.ws", device_id = %identity.device_id);
    Ok(ws.on_upgrade(move |socket| handle_socket(socket, server, shutdown, bus, identity, clock).instrument(span)))
}

async fn handle_socket(
    socket: WebSocket,
    server: Arc<dyn Server>,
    shutdown: CancellationToken,
    bus: SharedMachineBus,
    device: RemoteDeviceIdentity,
    clock: vibevalley_kit::time::SharedClock,
) {
    let (mut ws_tx, mut ws_rx) = ServerWs::new(socket).split();
    let (in_tx, in_rx) = tokio::sync::mpsc::channel::<MachineWireFrame>(WS_CHANNEL_CAPACITY);
    let (out_tx, mut out_rx) = tokio::sync::mpsc::channel::<MachineWireFrame>(WS_CHANNEL_CAPACITY);
    let conn_tasks = vibevalley_kit::task::TaskGroup::new();

    bus.accept_connection(MachineConnection {
        device,
        incoming: in_rx,
        outgoing: out_tx.clone(),
    });

    let mut heartbeat = vibevalley_kit::task::Ticker::periodic_delayed(HEARTBEAT_INTERVAL).with_delay_behavior();

    loop {
        tokio::select! {
            biased;
            _ = shutdown.cancelled() => {
                let _ = ws_tx.close().await;
                break;
            }
            out_frame = out_rx.recv() => match out_frame {
                Some(frame) => {
                    let Ok(text) = serde_json::to_string(&frame) else { continue };
                    if ws_tx.send_text(text).await.is_err() {
                        break;
                    }
                }
                None => {
                    let _ = ws_tx.close().await;
                    break;
                }
            },
            _ = heartbeat.tick() => {
                let ping = MachineWireFrame::MachinePing(MachinePing {
                    ts: clock.now_ms(),
                });
                if let Ok(text) = serde_json::to_string(&ping)
                    && ws_tx.send_text(text).await.is_err()
                {
                    break;
                }
            }
            ws_msg = ws_rx.recv() => match ws_msg {
                Some(Ok(WsFrame::Text(text))) => {
                    match serde_json::from_str::<MachineWireFrame>(&text) {
                        Ok(MachineWireFrame::MachinePing(ping)) => {
                            let pong = MachineWireFrame::MachinePong(MachinePong { ts: ping.ts });
                            let _ = out_tx.try_send(pong);
                            let _ = in_tx.try_send(MachineWireFrame::MachinePing(ping));
                        }
                        Ok(MachineWireFrame::MachineMcpRequest(req)) => {
                            let srv = server.clone();
                            let bus_ref = bus.clone();
                            let tx = out_tx.clone();
                            conn_tasks.spawn_named("machine.ws.mcp_tunnel", async move {
                                let resp = bus_ref.mcp_tunnel_async(srv.mcp(), req).await;
                                let _ = tx.send(MachineWireFrame::MachineMcpResponse(resp)).await;
                            });
                        }
                        Ok(frame) => {
                            if in_tx.send(frame).await.is_err() {
                                break;
                            }
                        }
                        Err(err) => {
                            let wire_err = MachineWireFrame::MachineWireError(MachineWireError {
                                request_id: None,
                                code: "invalid_frame".into(),
                                message: err.to_string(),
                            });
                            let _ = out_tx.try_send(wire_err);
                        }
                    }
                }
                Some(Ok(WsFrame::Ping(payload))) => {
                    if ws_tx.send_pong(payload).await.is_err() {
                        break;
                    }
                }
                Some(Ok(WsFrame::Pong(_))) => {}
                Some(Ok(WsFrame::Binary(_))) => {
                    let wire_err = MachineWireFrame::MachineWireError(MachineWireError {
                        request_id: None,
                        code: "unsupported_binary".into(),
                        message: "machine WebSocket expects UTF-8 JSON text frames".into(),
                    });
                    let _ = out_tx.try_send(wire_err);
                }
                Some(Ok(WsFrame::Close(_))) | Some(Err(_)) | None => break,
            }
        }
    }

    drop(in_tx);
    drop(out_tx);
    let _ = conn_tasks.shutdown(Duration::from_secs(2)).await;
}
