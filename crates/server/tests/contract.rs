//! The server as the bridge and HTTP door see it: envelopes, per-domain slice
//! feeds, ordered farm effects, live events, subscriptions, and Spine hooks.

use crate::support::{RouterTestExt as _, ServerTestExt as _};
use std::sync::Arc;
use std::sync::Mutex;
use std::time::{Duration, Instant};

use serde_json::{Value, json};
use vibevalley_core::SliceMask;
use vibevalley_protocol::{Caller, CommitCount, GameEffect, GameEffectReward, NoticeLevel, SliceKind};
use vibevalley_server::context::LiveState;
use vibevalley_server::gateway::api::{CallerContext, CallerPrincipal, ClientIdentity, ClientKind, HostDebugBridge, InvokeObserver, Server, ServerExt as _};
use vibevalley_server::gateway::bridge::Outlet;
use vibevalley_server::{App, Config, create_app};

fn app(dir: &std::path::Path) -> App {
    v_core::rt::block_on(create_app(Config::for_test(dir))).unwrap()
}

#[test]
fn envelopes_are_vibevalleys() {
    let dir = tempfile::tempdir().unwrap();
    let started = app(dir.path());
    let router = started.router();
    let health = serde_json::to_value(router.call("server.health.get", Value::Null)).unwrap();
    assert_eq!(health["bizCode"], 0);
    assert_eq!(health["message"], "ok");
    assert_eq!(health["data"]["ok"], true);
    assert_eq!(serde_json::to_value(router.call("no.such.op", json!({}))).unwrap()["bizCode"], 100005);
    assert_eq!(serde_json::to_value(router.call("issue.list", json!({}))).unwrap()["bizCode"], 0);
    v_core::rt::block_on(started.close());
}

#[test]
fn input_is_decoded_by_the_endpoints_type() {
    let dir = tempfile::tempdir().unwrap();
    let started = app(dir.path());
    let router = started.router();
    let missing = serde_json::to_value(router.call("issue.get", json!({}))).unwrap();
    assert_eq!(missing["bizCode"], 100001);
    assert!(missing["message"].as_str().unwrap().contains("id"), "{missing}");
    let wrong = serde_json::to_value(router.call("issue.get", json!({ "id": 3 }))).unwrap();
    assert_eq!(wrong["bizCode"], 100001);
    assert_eq!(wrong["message"].as_str().unwrap().split(':').next(), Some("id"));
    let refused = serde_json::to_value(router.call("issue.get", json!({ "id": "i9" }))).unwrap();
    assert_eq!(refused["bizCode"], 300001);
    assert!(!refused["message"].as_str().unwrap().is_empty());
    v_core::rt::block_on(started.close());
}

#[test]
fn an_endpoint_without_a_result_answers_the_void_envelope_and_null_data_is_kept() {
    let dir = tempfile::tempdir().unwrap();
    let started = app(dir.path());
    let router = started.router();
    let created = router.call("issue.create", json!({ "title": "Void envelope check" }));
    assert_eq!(created.biz_code, 0, "{}", created.message);
    let id = created.data.unwrap()["id"].as_str().unwrap().to_string();
    let conv = serde_json::to_value(router.call("issue.conversation.get", json!({ "id": id }))).unwrap();
    assert_eq!(conv["bizCode"], 0);
    assert_eq!(conv["message"], "ok");
    assert_eq!(conv["data"], Value::Null);
    assert!(conv["traceId"].as_str().is_some_and(|s| !s.is_empty()));
    let del = serde_json::to_value(router.call("issue.delete", json!({ "id": id }))).unwrap();
    assert_eq!(del["bizCode"], 0);
    assert_eq!(del["message"], "ok");
    assert!(del.get("data").is_none());
    assert!(del["traceId"].as_str().is_some_and(|s| !s.is_empty()));
    v_core::rt::block_on(started.close());
}

#[test]
fn callers_are_held_to_can() {
    let dir = tempfile::tempdir().unwrap();
    let started = app(dir.path());
    // server.health.get is for the user and remote callers only.
    let env = serde_json::to_value(started.router().call_as_sync(Caller::Session, "server.health.get", Value::Null)).unwrap();
    assert_eq!(env["bizCode"], 200002);
    v_core::rt::block_on(started.close());
}

#[test]
fn a_new_slice_watcher_gets_current_snapshot_then_coalesced_updates_only_when_dirty() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let started = app(dir.path());
        let stop = v_core::sync::CancellationToken::new();
        let stopped = stop.clone();
        let (tx, rx) = std::sync::mpsc::channel();
        let server = started.server();
        let watch = std::thread::spawn(move || {
            server.watch_slice(SliceKind::Board, None, &stopped, &mut |_seq, val| {
                let _ = tx.send(val.clone());
            });
        });
        let initial = rx.recv_timeout(Duration::from_secs(1)).unwrap();
        let base_seq = initial["seq"].as_i64().unwrap();
        assert!(base_seq >= 1);

        let issues: Vec<_> = (1..=5).map(|n| vibevalley_protocol::Issue::new(format!("i{n}"), n, "t", n)).collect();
        started.test_internals().service.seed_for_test(&issues, &[]).await.unwrap();
        started.ctx().mark_dirty(SliceMask::BOARD);

        let deadline = Instant::now() + Duration::from_secs(2);
        let mut last = rx.recv_timeout(Duration::from_secs(2)).unwrap();
        while last["issues"].as_array().map_or(0, Vec::len) < 5 && Instant::now() < deadline {
            if let Ok(next) = rx.recv_timeout(Duration::from_millis(300)) {
                last = next;
            }
        }
        assert!(last["seq"].as_i64().unwrap() > base_seq);
        assert_eq!(last["issues"].as_array().unwrap().len(), 5);
        assert!(rx.recv_timeout(Duration::from_millis(350)).is_err(), "no extra frame after burst");

        // Marking an unrelated slice dirty makes no extra Board frame.
        started.ctx().mark_dirty(SliceMask::OPS);
        assert!(rx.recv_timeout(Duration::from_millis(350)).is_err());

        stop.cancel();
        watch.join().unwrap();
        started.close().await;
    });
}

#[test]
fn live_events_reach_every_receiver() {
    let live = LiveState::new();
    let (mut a, mut b) = (live.subscribe_live(), live.subscribe_live());
    live.publish_notice(0, NoticeLevel::Info, "hello");
    for rx in [&mut a, &mut b] {
        let ev = v_core::rt::block_on(async { v_core::task::timeout(Duration::from_secs(1), rx.recv()).await.unwrap().unwrap() });
        let e = serde_json::to_value(ev).unwrap();
        assert_eq!((e["type"].as_str(), e["text"].as_str()), (Some("notice"), Some("hello")));
    }
}

/// Polls `future` on a plain thread with no Tokio context, the way the desktop's GPUI executors poll the bridge.
fn poll_outside_tokio<F: std::future::Future + Send + 'static>(future: F) -> F::Output
where
    F::Output: Send + 'static,
{
    struct Unpark(std::thread::Thread);
    impl std::task::Wake for Unpark {
        fn wake(self: Arc<Self>) {
            self.0.unpark();
        }
    }
    std::thread::spawn(move || {
        assert!(tokio::runtime::Handle::try_current().is_err());
        let waker = std::task::Waker::from(Arc::new(Unpark(std::thread::current())));
        let mut cx = std::task::Context::from_waker(&waker);
        let mut future = std::pin::pin!(future);
        let deadline = Instant::now() + Duration::from_secs(10);
        loop {
            if let std::task::Poll::Ready(out) = future.as_mut().poll(&mut cx) {
                return out;
            }
            assert!(Instant::now() < deadline, "future polled outside Tokio never finished");
            std::thread::park_timeout(Duration::from_millis(50));
        }
    })
    .join()
    .expect("a router entry point polled outside Tokio must not panic")
}

#[test]
fn regression_router_async_entry_points_complete_when_polled_outside_tokio() {
    let dir = tempfile::tempdir().unwrap();
    let started = app(dir.path());
    let router = Arc::clone(started.router());
    let general = started.test_internals().channel.default_channel();

    let listed = poll_outside_tokio(Arc::clone(&router).call_with(CallerContext::local(), "channel.list".into(), json!({})));
    assert_eq!(listed.biz_code, 0, "{}", listed.message);
    let (id, _rx) =
        poll_outside_tokio(Arc::clone(&router).subscribe_with(CallerContext::local(), "channel.follow".into(), json!({ "id": general, "after": 0 }))).unwrap();
    router.unsubscribe(id);
    let snapshot = poll_outside_tokio(Arc::clone(&router).snapshot_slice_json(SliceKind::Board));
    assert!(serde_json::from_str::<Value>(&snapshot).unwrap().is_object());
    assert!(poll_outside_tokio(Arc::clone(&router).slice_stream(SliceKind::Board)).is_some());
    v_core::rt::block_on(started.close());
}

#[test]
fn subscriptions_send_until_stopped_and_refuse_before_the_first_event() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let started = app(dir.path());
        let router = started.router();
        let general = started.test_internals().channel.default_channel();

        let refused = router.subscribe("channel.follow", json!({ "id": "nope", "after": 0 })).unwrap_err();
        assert_eq!(serde_json::to_value(refused).unwrap()["bizCode"], 500001);
        let bad = router.subscribe("channel.follow", json!({ "id": "c1" })).unwrap_err();
        assert_eq!(serde_json::to_value(bad).unwrap()["bizCode"], 100001);
        let (id, mut rx) = router.subscribe("channel.follow", json!({ "id": general, "after": 0 })).unwrap();
        let sent = router.call_as_sync(Caller::User, "channel.message.send", json!({ "id": general, "text": "hi" }));
        assert_eq!(sent.biz_code, 0, "{}", sent.message);
        let first = (async { v_core::task::timeout(Duration::from_secs(2), rx.recv()).await })
            .await
            .unwrap()
            .unwrap();
        assert_eq!(first["_tag"], "Message");
        router.unsubscribe(id);
        let ended = (async { v_core::task::timeout(Duration::from_secs(2), async { while rx.recv().await.is_some() {} }).await }).await;
        assert!(ended.is_ok());
        assert!(rx.is_closed());
        started.close().await;
    });
}

#[test]
fn regression_slow_workbench_skips_revisions_and_farm_slice_and_http_receive_ordered_effects() {
    v_core::testing::async_test(async {
        struct Window(std::sync::mpsc::Sender<Value>);
        impl Outlet for Window {
            fn send(&self, name: &str, frame: Value) {
                assert_eq!(name, "frame:slice:board");
                let _ = self.0.send(frame);
            }
        }

        let dir = tempfile::tempdir().unwrap();
        let started = app(dir.path());
        let listener = vibevalley_server::gateway::http::serve(started.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
        let mut wire = v_net::http::loopback_client()
            .get(format!("{}/api/v1/slice/farm", listener.url()))
            .header("authorization", format!("Bearer {}", listener.local_token().unwrap()))
            .send()
            .await
            .unwrap()
            .into_sse_stream();

        let farm_stop = v_core::sync::CancellationToken::new();
        let farm_stopped = farm_stop.clone();
        let (farm_tx, farm_rx) = std::sync::mpsc::channel();
        let farm_server = started.server();
        let farm_thread = std::thread::spawn(move || {
            farm_server.watch_slice(SliceKind::Farm, None, &farm_stopped, &mut |_seq, val| {
                let _ = farm_tx.send(val.clone());
            });
        });
        let initial_farm = farm_rx.recv_timeout(Duration::from_secs(2)).unwrap();
        let first_wire_ev = wire.next_event().await.unwrap().expect("farm SSE event");
        assert_eq!(serde_json::from_str::<Value>(first_wire_ev.data.trim()).unwrap(), initial_farm);

        let bridge = vibevalley_server::gateway::bridge::Bridge::new(started.server(), 1);
        let window = |id: &str| {
            let (tx, rx) = std::sync::mpsc::channel();
            let identity = ClientIdentity {
                id: id.into(),
                kind: ClientKind::GpuiWorkbench,
                label: id.into(),
            };
            let client = bridge.attach(identity, Arc::new(Window(tx)));
            client.watch("slice:board").unwrap();
            (client, move || rx.recv_timeout(Duration::from_secs(2)).unwrap())
        };
        let (fast, next_fast) = window("fast");
        let (slow, next_slow) = window("slow");
        let first_fast = next_fast();
        let first_slow = next_slow();
        fast.applied_slice("slice:board", first_fast["rev"].as_u64().unwrap());

        let push_update = |n: i64| {
            let eff = GameEffect::Reward(GameEffectReward {
                session_id: None,
                coins: n,
                streak: 1,
            });
            started.ctx().live.push_farm_effect(eff.clone());
            started.ctx().live.set_commits(Some(CommitCount { total: n, repos: vec![] }));
            started.ctx().mark_dirty(SliceMask::BOARD | SliceMask::FARM);
            eff
        };
        let begin = Instant::now();
        let mut effects = vec![serde_json::to_value(push_update(20)).unwrap()];
        let leading = next_fast();
        assert_eq!(leading["data"]["commits"]["total"], 20);
        assert!(farm_rx.try_recv().is_err(), "farm coalesces effects across the 200ms window");
        fast.applied_slice("slice:board", leading["rev"].as_u64().unwrap());
        effects.push(serde_json::to_value(push_update(55)).unwrap());
        effects.push(serde_json::to_value(push_update(110)).unwrap());
        let final_fast = next_fast();
        let final_farm = farm_rx.recv_timeout(Duration::from_secs(2)).unwrap();
        assert!(begin.elapsed() >= Duration::from_millis(vibevalley_protocol::STATE_EVERY_MS));
        assert_eq!(final_farm["effects"], Value::Array(effects));
        let next_wire_ev = wire.next_event().await.unwrap().expect("farm SSE event");
        assert_eq!(serde_json::from_str::<Value>(next_wire_ev.data.trim()).unwrap(), final_farm);
        assert_eq!(final_fast["data"]["commits"]["total"], 110);
        assert!(final_fast["data"].get("effects").is_none(), "board slice carries no game effects");

        slow.applied_slice("slice:board", first_slow["rev"].as_u64().unwrap());
        let final_slow = next_slow();
        assert_eq!(final_slow["data"]["seq"], final_fast["data"]["seq"]);
        assert_eq!(final_slow["rev"], 2, "only initial and newest snapshots reach the slow window");

        slow.unwatch("slice:board");
        slow.watch("slice:board").unwrap();
        let reopened = next_slow();
        assert!(reopened["rev"].as_u64() > final_slow["rev"].as_u64());
        slow.applied_slice("slice:board", final_slow["rev"].as_u64().unwrap());
        drop(slow);
        fast.applied_slice("slice:board", final_fast["rev"].as_u64().unwrap());
        push_update(125);
        let updated_fast = next_fast();
        assert_eq!(updated_fast["data"]["commits"]["total"], 125);

        farm_stop.cancel();
        farm_thread.join().unwrap();
        drop(listener);
        started.close().await;
    });
}

#[test]
fn spine_observer_fault_gate_and_host_debug_bridge_work() {
    v_core::testing::async_test(async {
        #[derive(Default)]
        struct TestObserver {
            starts: Mutex<Vec<(String, Option<ClientKind>, String)>>,
            ends: Mutex<Vec<(String, u32)>>,
        }
        impl InvokeObserver for TestObserver {
            fn on_call_start(&self, ctx: &CallerContext, op: &str, _payload: &Value) {
                self.starts
                    .lock()
                    .unwrap()
                    .push((op.to_string(), ctx.client.as_ref().map(|c| c.kind), ctx.trace_id.clone()));
            }
            fn on_call_end(&self, _ctx: &CallerContext, op: &str, biz_code: u32, _duration_us: u64) {
                self.ends.lock().unwrap().push((op.to_string(), biz_code));
            }
            fn on_apply(&self, _seq: i64, _dirty: vibevalley_core::SliceMask, _transitions: &[vibevalley_core::Transition], _duration_us: u64) {}
        }

        struct TestHostDebug;
        impl HostDebugBridge for TestHostDebug {
            fn snapshot_json(&self) -> String {
                json!({ "shell": "ready" }).to_string()
            }
        }

        let dir = tempfile::tempdir().unwrap();
        let obs = Arc::new(TestObserver::default());
        let started = (vibevalley_server::app::create_app_with_overrides(
            Config {
                debug_enabled: true,
                host_debug: Some(Arc::new(TestHostDebug)),
                ..Config::for_test(dir.path())
            },
            vibevalley_server::app::TestOverrides::new().with_invoke_observer(obs.clone()),
        ))
        .await
        .unwrap();
        let router = started.router();
        assert_eq!(
            serde_json::from_str::<Value>(&router.host_debug().unwrap().snapshot_json()).unwrap(),
            json!({ "shell": "ready" })
        );

        let set_override = router.call_as_sync(Caller::User, "debug.override.set", json!({ "rpcDelayMs": 15, "sliceDelayMs": 0 }));
        assert_eq!(set_override.biz_code, 0, "{}", set_override.message);

        let ctx = CallerContext {
            caller: Caller::User,
            principal: CallerPrincipal::LocalOwner,
            client: Some(ClientIdentity {
                id: "dev-1".into(),
                kind: ClientKind::DevTools,
                label: "DevTools".into(),
            }),
            trace_id: "99".into(),
        };
        let t0 = Instant::now();
        let env = router.call_with(&ctx, "server.health.get", Value::Null);
        assert_eq!(env.biz_code, 0);
        assert!(t0.elapsed() >= Duration::from_millis(12));

        let starts = obs.starts.lock().unwrap();
        let ends = obs.ends.lock().unwrap();
        assert!(starts.contains(&("server.health.get".into(), Some(ClientKind::DevTools), "99".into())));
        assert!(ends.contains(&("server.health.get".into(), 0)));
        started.close().await;
    });
}
