//! Every issue owns an acceptance table: created with it and embedded in its body, its standards locked once the issue
//! is dispatched, verdicts and before/after evidence written by row id, and its tally on the board.

use std::sync::Arc;

use crate::support::RouterTestExt as _;

use serde_json::{Value, json};
use vibevalley_oar::scripted::ScriptedRuntime;
use vibevalley_oar::{Capabilities, Installation, McpServer, ModelInfo, Runtime, Session, SessionOptions};
use vibevalley_protocol::Caller;

const PNG_1X1: &str = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==";

struct Recording {
    inner: ScriptedRuntime,
    opened: std::sync::mpsc::Sender<SessionOptions>,
}

impl Runtime for Recording {
    fn id(&self) -> &str {
        self.inner.id()
    }
    fn display_name(&self) -> &str {
        self.inner.display_name()
    }
    fn capabilities(&self) -> Capabilities {
        self.inner.capabilities()
    }
    fn installation(&self) -> vibevalley_oar::BoxFuture<'_, Installation> {
        self.inner.installation()
    }
    fn list_models(&self) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<Vec<ModelInfo>>> {
        self.inner.list_models()
    }
    fn open(&self, opts: SessionOptions) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<Arc<dyn Session>>> {
        let _ = self.opened.send(opts.clone());
        self.inner.open(opts)
    }
}

fn rpc(url: &str, token: &str, id: i64, params: Value) -> Value {
    let _ = rustls::crypto::ring::default_provider().install_default();
    let body = json!({ "jsonrpc": "2.0", "id": id, "method": "tools/call", "params": params });
    let client = vibevalley_kit::http::blocking::Client::builder().no_proxy().build().unwrap();
    client
        .post(url)
        .header("authorization", format!("Bearer {token}"))
        .json(&body)
        .send()
        .expect("POST /mcp")
        .json()
        .expect("a JSON-RPC answer")
}

fn text_of(answer: &Value) -> String {
    answer["result"]["content"][0]["text"].as_str().unwrap_or_default().to_string()
}

fn token_from(opts: &SessionOptions) -> String {
    opts.mcp_servers
        .iter()
        .find_map(|s| match s {
            McpServer::Http { name, headers, .. } if name == "vibevalley" => headers
                .iter()
                .find(|(k, _)| k == "authorization")
                .map(|(_, v)| v.trim_start_matches("Bearer ").to_string()),
            _ => None,
        })
        .expect("the vibevalley door with a bearer token")
}

fn rows_of(view: &Value) -> Vec<(String, String, String, String)> {
    let text = |row: &Value, col: &str| row["cells"][col]["value"].as_str().unwrap_or_default().to_string();
    view["rows"]
        .as_array()
        .unwrap()
        .iter()
        .map(|r| {
            (
                r["id"].as_str().unwrap().to_string(),
                text(r, "c_standard"),
                text(r, "c_kind"),
                text(r, "c_result"),
            )
        })
        .collect()
}

#[test]
fn the_acceptance_table_is_made_with_the_issue_locked_at_dispatch_and_written_by_row() {
    vibevalley_i18n::set_locale("zh");
    let dir = tempfile::tempdir().unwrap();
    let (opened_tx, opened_rx) = std::sync::mpsc::channel();
    let mut registry = vibevalley_oar::Registry::new();
    registry.register(Arc::new(Recording {
        inner: ScriptedRuntime::demo(),
        opened: opened_tx,
    }));
    let app = vibevalley_kit::rt::block_on(vibevalley_server::create_app(vibevalley_server::Config {
        registry: Some(Arc::new(registry)),
        probe_runtimes: false,
        orchestrator_listens: false,
        link_previews: false,
        ..vibevalley_server::Config::under(dir.path())
    }))
    .unwrap();
    let listener = vibevalley_server::gateway::http::serve(app.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
    let door = format!("{}/mcp", listener.url());
    app.set_mcp_url(door.clone());
    let call = |op: &str, p: Value| serde_json::to_value(app.router().call_as(Caller::User, op, p)).unwrap();
    assert_eq!(call("repo.create", json!({ "name": "farm" }))["bizCode"], 0);
    let mut helper = vibevalley_kit::rt::block_on(app.test_internals().agent.profile.store.install_template_async("reviewer")).unwrap();
    helper.runtime = "scripted".into();
    helper.name = "小帮手".into();
    vibevalley_kit::rt::block_on(app.test_internals().agent.profile.store.save_async(helper)).unwrap();

    // Created with the issue, embedded in its body, one pending row per standard.
    let made = call(
        "issue.create",
        json!({
            "title": "首页卡片间距",
            "description": "卡片挤在一起。",
            "repo": "farm",
            "agent": "小帮手",
            "acceptance": ["卡片间距 16px", "深色下边框可见"],
            "acceptancePreset": "ui_review",
        }),
    );
    assert_eq!(made["bizCode"], 0, "{made}");
    let issue = &made["data"];
    let id = issue["id"].as_str().unwrap().to_string();
    let table = issue["acceptanceNoteId"].as_str().expect("an acceptance table").to_string();
    assert_eq!(
        issue["acceptance"],
        json!({ "passed": 0, "failed": 0, "pending": 2, "notApplicable": 0, "total": 2 })
    );
    let body = call("note.doc.view", json!({ "id": issue["bodyNoteId"] }));
    let body_text = body["data"].to_string();
    assert!(body_text.contains("baseEmbed") && body_text.contains(&table), "{body_text}");
    let view = |app_call: &dyn Fn(&str, Value) -> Value| app_call("note.base.view", json!({ "id": table, "viewId": "v_table" }))["data"].clone();
    let before = view(&call);
    assert_eq!(
        rows_of(&before),
        [
            ("r1".into(), "卡片间距 16px".into(), "standard".into(), "pending".into()),
            ("r2".into(), "深色下边框可见".into(), "standard".into(), "pending".into())
        ]
    );
    assert!(before["columns"].as_array().unwrap().iter().any(|c| c["kind"] == "compare"), "{before}");

    // Before dispatch a standard can still be reworded.
    let reworded = call(
        "note.base.mutateRow",
        json!({ "id": table, "op": "update", "rows": [{ "rowId": "r1", "cells": { "c_standard": { "_tag": "text", "value": "卡片间距 12px" } } }] }),
    );
    assert_eq!(reworded["bizCode"], 0, "{reworded}");

    // Dispatched: the standards lock.
    let sent = call("issue.status.update", json!({ "id": id, "status": "todo" }));
    assert_eq!(sent["bizCode"], 0, "{sent}");
    let opts = opened_rx.recv_timeout(std::time::Duration::from_secs(10)).expect("the helper opened");
    let token = token_from(&opts);

    let locked = call(
        "note.base.mutateRow",
        json!({ "id": table, "op": "update", "rows": [{ "rowId": "r1", "cells": { "c_standard": { "_tag": "text", "value": "卡片间距随便" } } }] }),
    );
    assert_ne!(locked["bizCode"], 0, "a dispatched standard is locked: {locked}");
    assert!(locked["message"].as_str().unwrap().contains("r1"), "{locked}");
    let removed = call("note.base.mutateRow", json!({ "id": table, "op": "delete", "rowIds": ["r2"] }));
    assert_ne!(removed["bizCode"], 0, "a dispatched standard cannot be deleted: {removed}");

    // Raw writes of the table's file hold the same lock: a worker with note write tools cannot reword a standard.
    let raw = call("note.file.get", json!({ "id": table, "path": "structure/base.json" }));
    let mut doc: Value = serde_json::from_str(raw["data"]["content"].as_str().unwrap()).unwrap();
    doc["sheets"][0]["rows"][0]["cells"]["c_standard"]["value"] = json!("卡片间距随便");
    let reworded_raw = call(
        "note.file.write",
        json!({ "id": table, "files": [{ "path": "structure/base.json", "content": doc.to_string() }], "origin": "agent:worker" }),
    );
    assert_ne!(reworded_raw["bizCode"], 0, "a raw write cannot reword a dispatched standard: {reworded_raw}");
    let deleted_raw = call("note.file.delete", json!({ "id": table, "path": "structure/base.json" }));
    assert_ne!(deleted_raw["bizCode"], 0, "a raw delete cannot drop dispatched standards: {deleted_raw}");
    let mut verdict: Value = serde_json::from_str(raw["data"]["content"].as_str().unwrap()).unwrap();
    verdict["sheets"][0]["rows"][1]["cells"]["c_proof"] = json!({ "_tag": "text", "value": "看过深色" });
    let proof_raw = call(
        "note.file.write",
        json!({ "id": table, "files": [{ "path": "structure/base.json", "content": verdict.to_string() }] }),
    );
    assert_eq!(proof_raw["bizCode"], 0, "the other columns stay writable: {proof_raw}");
    assert_eq!(rows_of(&view(&call))[0].1, "卡片间距 12px");
    let added = call(
        "note.base.mutateRow",
        json!({ "id": table, "op": "add", "rows": [{ "rowId": "r3", "cells": { "c_standard": { "_tag": "text", "value": "窄屏不换行" } } }] }),
    );
    assert_eq!(added["bizCode"], 0, "{added}");
    let after_add = rows_of(&view(&call));
    assert_eq!(after_add[2], ("r3".into(), "窄屏不换行".into(), "supplement".into(), "pending".into()));

    // The worker writes verdicts by row id; an unknown row writes nothing.
    let shot = dir.path().join("after-light.png");
    std::fs::write(&shot, base64::Engine::decode(&base64::engine::general_purpose::STANDARD, PNG_1X1).unwrap()).unwrap();
    let wrong = rpc(
        &door,
        &token,
        1,
        json!({ "name": "issue_report", "arguments": { "summary": "改好了", "checks": [{ "row": "r9", "result": "pass", "proof": "x" }] } }),
    );
    assert_eq!(wrong["result"]["isError"], true, "{wrong}");
    assert!(text_of(&wrong).contains("r9"), "{wrong}");
    assert_eq!(rows_of(&view(&call))[0].3, "pending");

    let reported = rpc(
        &door,
        &token,
        2,
        json!({ "name": "issue_report", "arguments": {
            "summary": "改好了",
            "checks": [
                { "row": "r1", "result": "pass", "proof": "just vdp issues 通过", "compare": [{ "label": "浅色", "after": shot.to_string_lossy() }] },
                { "row": "r2", "result": "fail", "proof": "深色下边框仍不可见" }
            ]
        } }),
    );
    assert_eq!(reported["result"]["isError"], false, "{reported}");
    let written = view(&call);
    let rows = rows_of(&written);
    assert_eq!((rows[0].3.as_str(), rows[1].3.as_str()), ("pass", "fail"));
    let r1 = &written["rows"][0]["cells"];
    assert_eq!(r1["c_proof"]["value"], "just vdp issues 通过");
    assert_eq!(r1["c_verifier"]["value"], "小帮手 #1", "{r1}");
    assert!(r1["c_verified_at"]["value"].as_str().unwrap().len() == 10, "{r1}");
    let shots = r1["c_compare"]["shots"].as_array().expect("a compare cell");
    assert_eq!(shots[0]["label"], "浅色");
    assert!(shots[0]["after"].as_str().unwrap().starts_with("asset/"), "{r1}");

    // Evidence lands on one side of a pair, here a before for the same group.
    let before_shot = dir.path().join("before-light.png");
    std::fs::copy(&shot, &before_shot).unwrap();
    let attached = call(
        "issue.evidence.attach",
        json!({ "id": id, "row": "r1", "side": "before", "label": "浅色", "sourcePath": before_shot.to_string_lossy() }),
    );
    assert_eq!(attached["bizCode"], 0, "{attached}");
    assert!(attached["data"][0]["before"].as_str().unwrap().starts_with("asset/"), "{attached}");
    assert!(attached["data"][0]["after"].as_str().unwrap().starts_with("asset/"), "{attached}");
    let no_source = call("issue.evidence.attach", json!({ "id": id, "row": "r1", "side": "before" }));
    assert_ne!(no_source["bizCode"], 0, "{no_source}");

    // The board carries the tally.
    let shown = call("issue.get", json!({ "id": id }));
    assert_eq!(
        shown["data"]["acceptance"],
        json!({ "passed": 1, "failed": 1, "pending": 1, "notApplicable": 0, "total": 3 }),
        "{shown}"
    );
    let board = app.test_internals().board;
    let on_board = crate::support::board_issue(board, &id).expect("on the board");
    assert_eq!(on_board.acceptance.map(|p| (p.passed, p.failed, p.total)), Some((1, 1, 3)));

    vibevalley_kit::rt::block_on(app.close());
}
