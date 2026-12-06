//! End-to-end offline integration tests for Wave 3B:
//! - `/api/v1/machine/ws` Bearer auth (401) & `remote:runtime` scope enforcement (403 -> 101)
//! - `MachineHello` / `MachineInventory` -> `machine.list` & `SessionsSlice.machines`, ephemeral `MachineRemoved`
//! - PR-first issue dispatch skipping local git worktree creation and forwarding `repo_ref`/`branch`/`base_ref`
//! - Disconnect-resilient remote sessions with `input_id` propagation & lossless `MachineSessionAttach { after_seq }` replay
//! - `MachineMcpRequest` -> `MachineMcpResponse` reverse tunnel & `MachineAttachmentFetch` -> `MachineAttachmentData`
//! - `Hub::on_system_wake()` waking subscribers and pinging connected machines

use crate::support::RouterTestExt as _;
use std::sync::Arc;
use std::time::Duration;

use serde_json::{Value, json};
use v_net::ws::{WsError, WsFrame, WsStream};
use vibevalley_protocol::{
    BizCode, Caller, LOCAL_MACHINE_ID, MachineHello, MachineInventory, MachinePlatform, MachineRuntimeSummary, MachineStatus, MachineWireFrame,
    SCOPE_REMOTE_CLIENT, SCOPE_REMOTE_MACHINE,
};
use vibevalley_server::gateway::http::serve;

fn start_server(dir: &std::path::Path) -> vibevalley_server::App {
    let mut registry = v_oar::Registry::new();
    registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
    v_core::rt::block_on(vibevalley_server::app::create_app_with_overrides(
        vibevalley_server::Config {
            version: "3.0.0-machine-test".into(),
            debug_enabled: false,
            ..vibevalley_server::Config::for_test(dir)
        },
        vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
    ))
    .unwrap()
}

fn http_client() -> v_net::http::Client {
    v_net::http::Client::builder().no_proxy().timeout(Duration::from_secs(5)).build().unwrap()
}

fn enable_remote(started: &vibevalley_server::App) -> String {
    let enabled = started
        .router()
        .call_as_sync(Caller::User, "remote.enable", json!({ "bindAddr": "127.0.0.1", "port": 0 }));
    assert_eq!(enabled.biz_code, 0, "{}", enabled.message);
    enabled.data.unwrap()["url"].as_str().unwrap().to_string()
}

fn pair_device(started: &vibevalley_server::App, remote_url: &str, platform: &str, name: &str, scope: Option<&str>) -> String {
    let code = started.test_internals().remote.pair_create_with_scope(scope).unwrap().code;
    let body: Value = v_core::rt::block_on(async {
        let res = http_client()
            .post(format!("{remote_url}/api/v1/remote/pair/exchange"))
            .json(&json!({ "code": code, "deviceName": name, "platform": platform }))
            .send()
            .await
            .unwrap();
        assert_eq!(res.status(), 200);
        res.json().await.unwrap()
    });
    assert_eq!(body["bizCode"], 0, "{body}");
    body["data"]["token"].as_str().unwrap().to_string()
}

fn ws_url(http_base: &str, query: Option<&str>) -> String {
    let base = http_base.replacen("http://", "ws://", 1);
    match query {
        Some(q) => format!("{base}/api/v1/machine/ws?{q}"),
        None => format!("{base}/api/v1/machine/ws"),
    }
}

async fn connect_ws(url: &str, bearer: Option<&str>) -> Result<WsStream, u16> {
    let builder = v_net::ws::connect(url).bearer(bearer);
    match builder.connect().await {
        Ok(ws) => Ok(ws),
        Err(WsError::Http { status, .. }) => Err(status),
        Err(err) => panic!("unexpected ws error for {url}: {err}"),
    }
}

async fn send_frame(ws: &mut WsStream, frame: &MachineWireFrame) {
    let raw = serde_json::to_string(frame).unwrap();
    ws.send_text(raw).await.unwrap();
}

async fn recv_frame(ws: &mut WsStream) -> MachineWireFrame {
    let deadline = tokio::time::Instant::now() + Duration::from_secs(5);
    loop {
        let msg = tokio::time::timeout_at(deadline, ws.recv())
            .await
            .expect("timed out waiting for WS frame")
            .expect("WS stream closed unexpectedly")
            .expect("WS read error");
        match msg {
            WsFrame::Text(text) => return serde_json::from_str(&text).expect("valid MachineWireFrame"),
            WsFrame::Ping(payload) => {
                let _ = ws.send_pong(payload).await;
            }
            WsFrame::Pong(_) => continue,
            other => panic!("unexpected WS message: {other:?}"),
        }
    }
}

fn runtime_summary(id: &str, label: &str) -> MachineRuntimeSummary {
    MachineRuntimeSummary {
        id: id.into(),
        label: label.into(),
        models: vec![],
        capabilities: vec![],
        available: true,
    }
}

fn sessions_slice(app: &vibevalley_server::App) -> vibevalley_protocol::SessionsSlice {
    v_core::rt::block_on(app.ctx().feed.flush());
    serde_json::from_str(&app.ctx().feed.snapshot_json(vibevalley_protocol::SliceKind::Sessions)).unwrap()
}

#[test]
fn machine_ws_enforces_bearer_auth_and_machine_scope_on_loopback_and_remote() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let started = start_server(dir.path());
        let local_listener = serve(started.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
        let remote_url = enable_remote(&started);

        let client_token = pair_device(&started, &remote_url, "ios", "Client iPhone", Some(SCOPE_REMOTE_CLIENT));
        let machine_token = pair_device(&started, &remote_url, "machine", "Linux Runner", Some(SCOPE_REMOTE_MACHINE));

        (async {
            for base in [local_listener.url(), remote_url.clone()] {
                // Unauthenticated -> 401
                assert_eq!(connect_ws(&ws_url(&base, None), None).await.unwrap_err(), 401, "{base} unauth");
                // Invalid Bearer -> 401
                assert_eq!(
                    connect_ws(&ws_url(&base, None), Some("vv_dev_invalid")).await.unwrap_err(),
                    401,
                    "{base} invalid bearer"
                );
                // Invalid query token -> 401
                assert_eq!(
                    connect_ws(&ws_url(&base, Some("token=vv_dev_invalid")), None).await.unwrap_err(),
                    401,
                    "{base} invalid query"
                );
                // Client scope (`remote:default`) -> 403
                assert_eq!(
                    connect_ws(&ws_url(&base, None), Some(&client_token)).await.unwrap_err(),
                    403,
                    "{base} client scope bearer"
                );
                assert_eq!(
                    connect_ws(&ws_url(&base, Some(&format!("token={client_token}"))), None).await.unwrap_err(),
                    403,
                    "{base} client scope query"
                );
                // Machine scope (`remote:runtime`) -> 101 upgrade via Bearer AND via ?token=
                let mut ws_header = connect_ws(&ws_url(&base, None), Some(&machine_token)).await.expect("bearer upgrade");
                let _ = ws_header.close().await;

                let mut ws_query = connect_ws(&ws_url(&base, Some(&format!("token={machine_token}"))), None)
                    .await
                    .expect("query token upgrade");
                let _ = ws_query.close().await;
            }
        })
        .await;

        // Plain HTTP probe without WS upgrade header still returns 401 / 403 with protocol BizCode before upgrade rejection.
        (async {
            let client = http_client();
            let unauth_resp = client.get(format!("{remote_url}/api/v1/machine/ws")).send().await.unwrap();
            assert_eq!(unauth_resp.status(), 401);
            assert_eq!(unauth_resp.json::<Value>().await.unwrap()["bizCode"], BizCode::Unauthorized.code());

            let wrong_scope_resp = client
                .get(format!("{remote_url}/api/v1/machine/ws"))
                .header("authorization", format!("Bearer {client_token}"))
                .send()
                .await
                .unwrap();
            assert_eq!(wrong_scope_resp.status(), 403);
            assert_eq!(wrong_scope_resp.json::<Value>().await.unwrap()["bizCode"], BizCode::Forbidden.code());
        })
        .await;

        drop(local_listener);
        started.close().await;
    });
}

#[test]
fn machine_hello_inventory_and_ephemeral_sandbox_disconnect_project_into_slices() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let started = start_server(dir.path());
        let remote_url = enable_remote(&started);
        let machine_token = pair_device(&started, &remote_url, "machine", "Fleet Runner", Some(SCOPE_REMOTE_MACHINE));

        // Local machine is always present immediately at boot.
        let initial = started.router().call_as_sync(Caller::User, "machine.list", json!({}));
        assert_eq!(initial.biz_code, 0, "{}", initial.message);
        let list: Vec<vibevalley_protocol::MachineInfo> = serde_json::from_value(initial.data.unwrap()).unwrap();
        assert_eq!(list.len(), 1);
        assert_eq!(list[0].id, LOCAL_MACHINE_ID);
        assert!(list[0].here);
        assert_eq!(list[0].status, MachineStatus::Online);
        assert!(sessions_slice(&started).machines.iter().any(|m| m.id == LOCAL_MACHINE_ID && m.here));

        (async {
            // 1. Connect persistent remote machine `gpu-1`.
            let mut gpu_ws = connect_ws(&ws_url(&remote_url, None), Some(&machine_token)).await.unwrap();
            send_frame(
                &mut gpu_ws,
                &MachineWireFrame::MachineHello(MachineHello {
                    machine_id: "gpu-1".into(),
                    name: "GPU Devbox".into(),
                    platform: MachinePlatform::Linux,
                    ephemeral: false,
                    runtimes: vec![runtime_summary("claude", "Claude Code")],
                }),
            )
            .await;
            match recv_frame(&mut gpu_ws).await {
                MachineWireFrame::MachineHelloAck(ack) => {
                    assert_eq!(ack.machine_id, "gpu-1");
                    assert_eq!(ack.server_version, "3.0.0-machine-test");
                    assert!(ack.heartbeat_ms > 0);
                }
                other => panic!("expected helloAck, got {other:?}"),
            }

            // Send updated inventory adding `codex`.
            send_frame(
                &mut gpu_ws,
                &MachineWireFrame::MachineInventory(MachineInventory {
                    machine_id: "gpu-1".into(),
                    runtimes: vec![runtime_summary("claude", "Claude Code"), runtime_summary("codex", "Codex")],
                }),
            )
            .await;

            crate::support::await_transition(started.ctx(), Duration::from_secs(3), "gpu-1 inventory updated", || {
                let mut found = false;
                if let Ok(slice) =
                    serde_json::from_str::<vibevalley_protocol::SessionsSlice>(&started.ctx().feed.snapshot_json(vibevalley_protocol::SliceKind::Sessions))
                {
                    found = slice
                        .machines
                        .iter()
                        .any(|m| m.id == "gpu-1" && m.online && m.runtimes == vec!["claude", "codex"]);
                }
                found.then_some(())
            })
            .await;

            let listed: Vec<vibevalley_protocol::MachineInfo> =
                serde_json::from_value(started.router().call_as_sync(Caller::User, "machine.list", json!({})).data.unwrap()).unwrap();
            let gpu = listed.iter().find(|m| m.id == "gpu-1").expect("gpu-1 in machine.list");
            assert_eq!(gpu.status, MachineStatus::Online);
            assert_eq!(gpu.runtimes.len(), 2);
            assert!(!gpu.ephemeral);

            // 2. Connect ephemeral sandbox `sbx-9`.
            let mut sbx_ws = connect_ws(&ws_url(&remote_url, None), Some(&machine_token)).await.unwrap();
            send_frame(
                &mut sbx_ws,
                &MachineWireFrame::MachineHello(MachineHello {
                    machine_id: "sbx-9".into(),
                    name: "CI Sandbox #9".into(),
                    platform: MachinePlatform::Container,
                    ephemeral: true,
                    runtimes: vec![runtime_summary("scripted", "Scripted")],
                }),
            )
            .await;
            assert!(matches!(recv_frame(&mut sbx_ws).await, MachineWireFrame::MachineHelloAck(_)));

            crate::support::await_transition(started.ctx(), Duration::from_secs(3), "sbx-9 online", || {
                let slice: vibevalley_protocol::SessionsSlice =
                    serde_json::from_str(&started.ctx().feed.snapshot_json(vibevalley_protocol::SliceKind::Sessions)).ok()?;
                slice.machines.iter().any(|m| m.id == "sbx-9" && m.ephemeral && m.online).then_some(())
            })
            .await;

            // 3. Disconnect ephemeral sandbox -> emitted `MachineRemoved` drops it completely.
            let _ = sbx_ws.close().await;
            drop(sbx_ws);
            crate::support::await_transition(started.ctx(), Duration::from_secs(3), "sbx-9 removed", || {
                let slice: vibevalley_protocol::SessionsSlice =
                    serde_json::from_str(&started.ctx().feed.snapshot_json(vibevalley_protocol::SliceKind::Sessions)).ok()?;
                (!slice.machines.iter().any(|m| m.id == "sbx-9")).then_some(())
            })
            .await;
            let after_sbx: Vec<vibevalley_protocol::MachineInfo> =
                serde_json::from_value(started.router().call_as_sync(Caller::User, "machine.list", json!({})).data.unwrap()).unwrap();
            assert!(!after_sbx.iter().any(|m| m.id == "sbx-9"));

            // 4. Disconnect persistent `gpu-1` -> stays listed with `Offline`.
            let _ = gpu_ws.close().await;
            drop(gpu_ws);
            crate::support::await_transition(started.ctx(), Duration::from_secs(3), "gpu-1 offline", || {
                let slice: vibevalley_protocol::SessionsSlice =
                    serde_json::from_str(&started.ctx().feed.snapshot_json(vibevalley_protocol::SliceKind::Sessions)).ok()?;
                slice
                    .machines
                    .iter()
                    .any(|m| m.id == "gpu-1" && !m.online && m.status == Some(MachineStatus::Offline))
                    .then_some(())
            })
            .await;
        })
        .await;

        started.close().await;
    });
}
