//! The issue endpoints over the router and board:
//! VibeValley's payloads in, its envelopes and frames out.

use std::sync::Arc;

use crate::support::*;
use serde_json::{Value, json};
use vibevalley_protocol::Caller;
use vibevalley_server::{App, Config, Router};

fn call(router: &Router, op: &str, payload: Value) -> Value {
    serde_json::to_value(router.call_as_sync(Caller::User, op, payload)).unwrap()
}

fn app_with_registry(dir: &std::path::Path, registry: Arc<v_oar::Registry>) -> App {
    v_core::rt::block_on(vibevalley_server::app::create_app_with_overrides(
        Config::for_test(dir),
        vibevalley_server::app::TestOverrides::new().with_registry(registry),
    ))
    .unwrap()
}

#[test]
fn an_unsent_issue_is_updated_and_deleted() {
    let dir = tempfile::tempdir().unwrap();
    let mut registry = v_oar::Registry::new();
    registry.register(HookRuntime::new("t", quick(), |turn| turn.done("ok")));
    let app = app_with_registry(dir.path(), Arc::new(registry));
    let router = app.router();
    let made = call(router, "issue.create", json!({ "title": "An answer" }));
    let id = made["data"]["id"].as_str().unwrap().to_string();
    assert_eq!(made["data"]["deliver"], "change", "a change unless it is the orchestrator's, repo or none");
    let updated = call(router, "issue.update", json!({ "id": id, "title": "A better question", "acceptance": ["x"] }));
    assert_eq!(updated["data"]["title"], "A better question", "{updated}");
    let no_title = call(router, "issue.update", json!({ "id": id, "title": "  " }));
    assert_eq!(no_title["bizCode"], 300002);
    let preview = call(router, "issue.previewDelete", json!({ "id": id }));
    assert!(preview["data"]["does"][0].as_str().unwrap().contains("A better question"), "{preview}");
    let deleted = call(router, "issue.delete", json!({ "id": id }));
    assert_eq!(deleted["bizCode"], 0);
    assert_eq!(deleted["message"], "ok");
    assert!(deleted["traceId"].as_str().is_some_and(|s| !s.is_empty()));
    assert!(board_issues(app.test_internals().board).is_empty());
    assert_eq!(call(router, "issue.conversation.get", json!({ "id": id }))["bizCode"], 300001);
    v_core::rt::block_on(app.close());
}
