//! End-to-end tests for `debug.*` DevTools diagnostics: disabled-by-default
//! refusal, redaction guarantee across RPC/timeline/trajectories/ZIP bundle,
//! bounded per-lane ring buffers, fault-injection overrides, and multi-kind
//! trajectory inspection.

use crate::support::{RouterTestExt as _, ServerTestExt as _};
use std::fs::File;
use std::io::BufWriter;
use std::path::Path;
use std::sync::{Arc, Mutex};

use serde_json::{Value, json};
use v_oar::voyage::{Header as VoyageHeader, Kind as VoyageKind, Record as VoyageRecord, Writer as VoyageWriter};
use v_oar::{Event as OarEvent, EventKind as OarEventKind, OarObserver, Registry};
use vibevalley_protocol::{BizCode, Caller, DebugBundleResult, DebugSnapshot, DebugTimelinePage};
use vibevalley_server::agent::runtime::Step;
use vibevalley_server::gateway::api::{CallerContext, CallerPrincipal, ClientIdentity, ClientKind, HostDebugBridge, InvokeObserver};
use vibevalley_server::{App, Config};

static DEBUG_TEST_LOCK: Mutex<()> = Mutex::new(());

fn start_server(dir: &Path, debug_enabled: bool, deepseek_key: &str) -> App {
    start_server_with_host(dir, debug_enabled, deepseek_key, None)
}

fn start_server_with_host(dir: &Path, debug_enabled: bool, deepseek_key: &str, host_debug: Option<Arc<dyn HostDebugBridge>>) -> App {
    let mut registry = Registry::new();
    registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
    v_core::rt::block_on(vibevalley_server::app::create_app_with_overrides(
        Config {
            deepseek_api_key: deepseek_key.into(),
            debug_enabled,
            host_debug,
            ..Config::for_test(dir)
        },
        vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
    ))
    .expect("server starts")
}

struct FakeHostDebug {
    snapshot: Mutex<Value>,
}

impl FakeHostDebug {
    fn new(snapshot: Value) -> Arc<Self> {
        Arc::new(Self {
            snapshot: Mutex::new(snapshot),
        })
    }
}

impl HostDebugBridge for FakeHostDebug {
    fn snapshot_json(&self) -> String {
        self.snapshot.lock().unwrap().to_string()
    }
}

/// Parses a ZIP archive via `zip::ZipArchive`, verifying DEFLATE compression and entry integrity.
fn parse_zip_archive(bytes: &[u8]) -> Vec<(String, Vec<u8>)> {
    use std::io::Read as _;

    let mut archive = zip::ZipArchive::new(std::io::Cursor::new(bytes)).expect("valid ZIP archive");
    let mut entries = Vec::with_capacity(archive.len());
    for i in 0..archive.len() {
        let mut file = archive.by_index(i).expect("zip entry");
        assert_eq!(file.compression(), zip::CompressionMethod::Deflated, "expected DEFLATE compression");
        let name = file.name().expect("zip entry name").to_string();
        let mut data = Vec::with_capacity(file.size() as usize);
        file.read_to_end(&mut data).expect("read zip entry");
        entries.push((name, data));
    }
    entries
}

fn write_voyage_file(path: &Path, runtime: &str, session_id: &str, records: &[VoyageRecord]) {
    if let Some(parent) = path.parent() {
        std::fs::create_dir_all(parent).unwrap();
    }
    let file = File::create(path).unwrap();
    let header = VoyageHeader::new(runtime, session_id, 1_732_000_000_000);
    let mut writer = VoyageWriter::new(BufWriter::new(file), header).unwrap();
    for rec in records {
        writer.write(rec).unwrap();
    }
}

#[test]
fn disabled_by_default_refuses_all_nine_endpoints_and_leaves_hub_unobserved() {
    let _guard = DEBUG_TEST_LOCK.lock().unwrap_or_else(|e| e.into_inner());
    let dir = tempfile::tempdir().unwrap();
    let started = start_server(dir.path(), false, "");

    assert!(!started.test_internals().debug.is_enabled());
    assert!(!started.router().has_observer(), "disabled server must not attach observer");
    assert!(!started.router().has_fault_gate(), "disabled server must not attach fault gate");
    assert!(!v_oar::has_observer(), "disabled server must not attach global oar observer");

    let cases: [(&str, Value); 6] = [
        ("debug.snapshot", json!({})),
        ("debug.timeline.list", json!({})),
        ("debug.timeline.clear", json!({})),
        ("debug.trajectory.list", json!({})),
        ("debug.trajectory.get", json!({ "id": "orchestrator" })),
        ("debug.override.set", json!({ "rpcDelayMs": 0, "sliceDelayMs": 0 })),
    ];
    for (op, payload) in cases {
        let user_env = started.router().call_as_sync(Caller::User, op, payload.clone());
        assert_eq!(
            user_env.biz_code,
            BizCode::Refused.code(),
            "{op} should refuse when debug_enabled=false, got {user_env:?}"
        );
        assert!(!user_env.message.is_empty());

        let session_env = started.router().call_as_sync(Caller::Session, op, payload);
        assert_eq!(
            session_env.biz_code,
            BizCode::Forbidden.code(),
            "{op} must reject non-User callers with Forbidden"
        );
    }
    let bundle_user = started.router().call_as_sync(Caller::User, "debug.bundle.export", json!({}));
    assert_eq!(bundle_user.biz_code, 0, "debug.bundle.export works in normal mode (#299)");
    let bundle_session = started.router().call_as_sync(Caller::Session, "debug.bundle.export", json!({}));
    assert_eq!(bundle_session.biz_code, BizCode::Forbidden.code());

    let weak = Arc::downgrade(started.router());
    v_core::rt::block_on(started.close());
    drop(started);
    assert_eq!(weak.strong_count(), 0, "Router dropped cleanly without Arc cycle");
}

#[test]
fn redaction_scrubs_secrets_across_rpc_timeline_trajectories_and_exported_zip() {
    v_core::testing::async_test(async {
        let _guard = DEBUG_TEST_LOCK.lock().unwrap_or_else(|e| e.into_inner());
        let dir = tempfile::tempdir().unwrap();
        let live_secret = "live-deepseek-secret-xyz987654";
        let sk_token = "sk-antigravitySecretToken998877";
        let bearer_token = "Bearer eyJhbGciOiJIUzI1NiJ9.SuperSecretPayload";
        let ghp_token = "ghp_GitHubPersonalSecretToken1234";
        let plain_api_key = "plain-header-api-key-secret";

        let started = start_server_with_host(
            dir.path(),
            true,
            live_secret,
            Some(FakeHostDebug::new(json!({
                "routes": {
                    "current": "/issues",
                    "nativeWorkspace": true,
                    "panel": "files",
                    "inspectorOpen": false,
                    "projects": [{ "name": format!("proj-{live_secret}") }]
                },
                "clients": [{
                    "id": "workbench-1",
                    "kind": "gpuiWorkbench",
                    "label": "Main Window",
                    "watches": ["slice:board", "slice:sessions"],
                    "subscriptions": ["issue.watch"]
                }],
                "bundleMode": "nshc",
                "loopbackUrl": "http://127.0.0.1:8790",
                "bootMs": 88,
                "lastFrameMs": 19.4,
                "frames": [{
                    "seq": 1,
                    "time": 1_732_000_000_500_i64,
                    "durationUs": 19_400,
                    "slow": true,
                    "summary": format!("Shell::render {sk_token}")
                }],
                "caches": [{ "name": "panes", "entries": 2, "detail": "2 open" }],
                "perf": {
                    "responsiveness": {
                        "status": "stalled",
                        "activeRoute": "/video",
                        "hitchCount50ms": 3,
                        "severeFreezeCount200ms": 1,
                        "inputToPaint": { "count": 4, "meanMs": 12.0, "p50Ms": 10.0, "p95Ms": 62.5, "p99Ms": 62.5, "maxMs": 62.5 },
                        "heartbeatStalls": { "count": 1, "meanMs": 240.0, "p50Ms": 240.0, "p95Ms": 240.0, "p99Ms": 240.0, "maxMs": 240.0 },
                        "slowHostOps": { "count": 1, "meanMs": 28.0, "p50Ms": 28.0, "p95Ms": 28.0, "p99Ms": 28.0, "maxMs": 28.0 },
                        "recentOffenders": [{
                            "seq": 1,
                            "kind": "main_thread_heartbeat",
                            "label": "heartbeat_stall",
                            "ms": 240.0,
                            "route": "/video",
                            "atMs": 1000.0,
                            "severe": true
                        }]
                    }
                }
            }))),
        );

        assert!(started.test_internals().debug.is_enabled());
        assert!(started.router().has_observer());
        assert!(started.router().has_fault_gate());
        assert!(v_oar::has_observer());

        let call_ctx = CallerContext {
            caller: Caller::User,
            principal: CallerPrincipal::LocalOwner,
            client: Some(ClientIdentity {
                id: "cli-1".into(),
                kind: ClientKind::Cli,
                label: "CLI".into(),
            }),
            trace_id: "42".into(),
        };
        let created = started.router().call_with(
            &call_ctx,
            "issue.create",
            json!({
                "title": format!("Fix auth with {live_secret} and {sk_token}"),
                "description": format!("Header: {bearer_token} / {ghp_token}")
            }),
        );
        assert_eq!(created.biz_code, 0, "{}", created.message);

        let collector = started.test_internals().debug.collector();
        collector.on_call_start(&call_ctx, "setting.update", &json!({ "apiKey": plain_api_key, "authorization": bearer_token }));
        collector.on_call_end(&call_ctx, "setting.update", 0, 1_250);
        collector.on_event(
            "sess-secret",
            &OarEvent {
                seq: 1,
                agent_path: vec![],
                at_ms: 1_732_000_000_600,
                kind: OarEventKind::TextDelta {
                    text: format!("leaked {live_secret} {sk_token} {ghp_token}"),
                },
            },
        );

        (started.test_internals().runtime.trajectory().step(
            "sess-secret",
            "",
            Step::Asked {
                text: format!("Use {live_secret} and {sk_token} with {bearer_token}"),
                attachments: vec![],
                send_key: None,
            },
        ))
        .await;
        (started.test_internals().runtime.trajectory().flush(true)).await;
        let mut vrec = VoyageRecord::new(VoyageKind::Frame, "sess-secret".into(), 1_732_000_000_700);
        vrec.seq = 0;
        vrec.frame_type = "text_delta".into();
        vrec.raw = format!(r#"{{"apiKey":"{plain_api_key}","msg":"{live_secret} {ghp_token}"}}"#).into_bytes();
        write_voyage_file(&dir.path().join("records/sess-secret.jsonl"), "claude", "sess-secret", &[vrec]);

        let snap_env = started.router().call_as_sync(Caller::User, "debug.snapshot", json!({}));
        assert_eq!(snap_env.biz_code, 0, "{}", snap_env.message);
        let snap: DebugSnapshot = serde_json::from_value(snap_env.data.clone().unwrap()).unwrap();
        assert_eq!(snap.overview.bundle_mode.as_deref(), Some("nshc"));
        assert_eq!(snap.overview.loopback_url.as_deref(), Some("http://127.0.0.1:8790"));
        assert_eq!(snap.overview.boot_ms, Some(88));
        assert_eq!(snap.overview.active_clients, 1);
        let resp = snap.responsiveness.expect("debug.snapshot must forward host perf.responsiveness");
        assert_eq!(resp.status, vibevalley_protocol::DebugResponsivenessStatus::Stalled);
        assert_eq!(resp.severe_freeze_count_200ms, 1);
        assert_eq!(resp.recent_offenders.len(), 1);
        assert_eq!(resp.recent_offenders[0].label, "heartbeat_stall");

        let tl1: DebugTimelinePage = serde_json::from_value(
            started
                .router()
                .call_as_sync(Caller::User, "debug.timeline.list", json!({ "lane": "gpui_frame" }))
                .data
                .unwrap(),
        )
        .unwrap();
        let tl2: DebugTimelinePage = serde_json::from_value(
            started
                .router()
                .call_as_sync(Caller::User, "debug.timeline.list", json!({ "lane": "gpui_frame" }))
                .data
                .unwrap(),
        )
        .unwrap();
        assert_eq!(tl1.events.len(), 1);
        assert_eq!(tl2.events.len(), 1);

        let all_tl = started
            .router()
            .call_as_sync(Caller::User, "debug.timeline.list", json!({ "limit": 500 }))
            .data
            .unwrap();
        let traj_list = started.router().call_as_sync(Caller::User, "debug.trajectory.list", json!({})).data.unwrap();
        let traj_get = started
            .router()
            .call_as_sync(Caller::User, "debug.trajectory.get", json!({ "id": "sess-secret" }))
            .data
            .unwrap();

        let export_env = started.router().call_as_sync(Caller::User, "debug.bundle.export", json!({}));
        assert_eq!(export_env.biz_code, 0, "{}", export_env.message);
        let exported: DebugBundleResult = serde_json::from_value(export_env.data.unwrap()).unwrap();
        assert!(Path::new(&exported.path).is_file());
        assert!(exported.size_bytes > 0);
        assert!(exported.redacted_count > 0, "expected redactions during export");
        assert_eq!(
            exported.files,
            vec![
                "overview.json",
                "routes.json",
                "timeline.json",
                "graph.json",
                "state-cache.json",
                "overrides.json",
                "trajectories.json",
                "oar-wire.json",
                "metrics.json",
                "settings.json",
                "logs.json",
                "crashes.json",
            ]
        );

        let zip_bytes = std::fs::read(&exported.path).unwrap();
        let entries = parse_zip_archive(&zip_bytes);
        assert_eq!(entries.len(), 12);

        let forbidden = [live_secret, sk_token, "eyJhbGciOiJIUzI1NiJ9.SuperSecretPayload", ghp_token, plain_api_key];
        for (label, text) in [
            ("snapshot", snap_env.data.unwrap().to_string()),
            ("timeline", all_tl.to_string()),
            ("trajectory.list", traj_list.to_string()),
            ("trajectory.get", traj_get.to_string()),
        ] {
            for secret in forbidden {
                assert!(!text.contains(secret), "raw secret {secret} leaked in {label}: {text}");
            }
        }
        for (name, data) in &entries {
            let text = std::str::from_utf8(data).expect("valid utf-8 JSON entry");
            let parsed: Value = serde_json::from_str(text).unwrap_or_else(|e| panic!("{name} invalid JSON: {e}"));
            assert!(!parsed.is_null(), "{name} should be non-null JSON");
            for secret in forbidden {
                assert!(!text.contains(secret), "raw secret {secret} leaked in zip entry {name}");
            }
        }

        started.close().await;
        assert!(!v_oar::has_observer());
    });
}
