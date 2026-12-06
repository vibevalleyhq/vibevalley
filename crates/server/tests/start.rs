//! The whole server from `start`: repos by name, and an issue on one.

use crate::support::RouterTestExt as _;
use std::sync::Arc;

use serde_json::json;
use vibevalley_protocol::Caller;

#[test]
fn a_closed_farm_opens_again_in_the_same_process() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let open = || {
            let mut registry = v_oar::Registry::new();
            registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
            (
                vibevalley_server::Config::for_test(dir.path()),
                vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
            )
        };
        let (cfg, ov) = open();
        let first = vibevalley_server::app::create_app_with_overrides(cfg, ov).await.unwrap();
        let made = first
            .router()
            .call_as_sync(Caller::User, "issue.create", json!({ "title": "kept across a reopen" }));
        assert_eq!(made.biz_code, 0, "{}", made.message);
        first.close().await;
        let (cfg, ov) = open();
        let second = vibevalley_server::app::create_app_with_overrides(cfg, ov)
            .await
            .expect("the board's lock was let go");
        let list = second.router().call_as_sync(Caller::User, "issue.list", json!({})).data.unwrap();
        assert!(list.to_string().contains("kept across a reopen"), "{list}");
        second.close().await;
    });
}

#[test]
fn every_contract_endpoint_and_subscription_is_registered_and_hub_drops_cleanly() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let home = dir.path().join("home");
        let work = dir.path().join("work");
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
        let app = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config {
                home,
                work_root: work.clone(),
                version: "9.8.7-test".into(),
                ..vibevalley_server::Config::for_test(dir.path())
            },
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();

        assert!(work.join("repos").is_dir(), "repos");
        assert!(!work.join("worktrees").exists(), "server must not create worktrees dir");
        assert!(v_net::http::Client::builder().build().is_ok());

        let health = app.router().call_as_sync(Caller::User, "server.health.get", json!({})).data.unwrap();
        assert_eq!(health["version"], "9.8.7-test");
        let setting = app.router().call_as_sync(Caller::User, "setting.get", json!({})).data.unwrap();
        assert_eq!(setting["version"], "9.8.7-test");

        let missing_ops: Vec<&str> = vibevalley_protocol::ENDPOINTS
            .iter()
            .chain(vibevalley_protocol::NATIVE_ENDPOINTS.iter())
            .map(|e| e.op)
            .filter(|op| !app.router().answers(op))
            .collect();
        assert!(missing_ops.is_empty(), "unregistered endpoints: {missing_ops:?}");

        for sub in ["channel.follow", "channel.reports", "note.follow", "note.suggestion.follow", "issue.watch"] {
            assert!(app.router().answers_subscription(sub), "unregistered subscription: {sub}");
        }

        let missing_cron = app.router().call_as_sync(Caller::User, "cron.update", json!({ "id": "missing" }));
        assert_eq!(missing_cron.biz_code, vibevalley_protocol::BizCode::CronNotFound.code());

        assert!(
            !app.router().answers("orchestrator.open"),
            "removed orchestrator.open endpoint must not be registered"
        );
        assert!(
            crate::support::board_sessions(app.test_internals().board).iter().any(|h| h.is_daemon()),
            "daemon orchestrator AgentSession must be active on boot without orchestrator.open"
        );

        let weak = Arc::downgrade(app.router());
        app.close().await;
        drop(app);
        assert_eq!(weak.strong_count(), 0, "Router still held by strong Arc cycle after App::close + drop");
    });
}
