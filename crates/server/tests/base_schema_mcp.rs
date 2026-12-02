//! Multi-Dimensional Base Row=Page SSOT, Strong Schema Constraints, Views & MCP tests.

use crate::support::RouterTestExt as _;
use std::sync::Arc;

use serde_json::{Value, json};
use vibevalley_protocol::{BizCode, Caller, Envelope};

fn start(dir: &std::path::Path) -> vibevalley_server::App {
    let mut registry = vibevalley_oar::Registry::new();
    registry.register(Arc::new(vibevalley_oar::scripted::ScriptedRuntime::demo()));
    vibevalley_kit::rt::block_on(vibevalley_server::create_app(vibevalley_server::Config {
        registry: Some(Arc::new(registry)),
        probe_runtimes: false,
        tick_crons: false,
        link_previews: false,
        orchestrator_listens: false,
        ..vibevalley_server::Config::under(dir)
    }))
    .unwrap()
}

fn ok(e: Envelope) -> Value {
    assert_eq!(e.biz_code, 0, "{}", e.message);
    e.data.unwrap_or(Value::Null)
}

fn rpc_no_auth(url: &str, id: i64, method: &str, params: Value) -> Value {
    let _ = rustls::crypto::ring::default_provider().install_default();
    let body = json!({ "jsonrpc": "2.0", "id": id, "method": method, "params": params });
    let client = vibevalley_kit::http::blocking::Client::builder().no_proxy().build().unwrap();
    let res = client.post(url).json(&body).send().expect("POST /mcp");
    res.json().expect("JSON-RPC response")
}

fn text_of(answer: &Value) -> String {
    answer["result"]["content"][0]["text"].as_str().unwrap_or_default().to_string()
}

#[test]
fn base_row_page_ssot_strong_schema_and_views() {
    let dir = tempfile::tempdir().unwrap();
    let app = start(dir.path());
    let router = app.router().clone();
    let call = |op: &str, p: Value| router.call_as(Caller::User, op, p);

    // 1. Create a book_shelf Base via note.base.create.
    let created = ok(call(
        "note.base.create",
        json!({
            "title": "My Book Shelf",
            "template": "book_shelf",
            "announce": false
        }),
    ));
    let base_id = created["note"]["id"].as_str().unwrap().to_string();
    let sheet_id = created["snapshot"]["activeSheetId"].as_str().unwrap().to_string();
    assert_eq!(created["note"]["noteType"], "base");

    let cols = created["snapshot"]["columns"].as_array().unwrap();
    let primary_col = cols.iter().find(|c| c["isPrimary"] == true).expect("primary column");
    let primary_col_id = primary_col["id"].as_str().unwrap().to_string();
    assert_eq!(created["snapshot"]["activeView"]["gallery"]["aspectRatio"], "2:3");

    // 2. Starter rows have hidden child Doc pages (inTree: false, parentId: base_id).
    let rows = created["snapshot"]["rows"].as_array().unwrap();
    assert!(!rows.is_empty(), "book_shelf starter should have rows");
    let first_row = &rows[0];
    let first_row_id = first_row["id"].as_str().unwrap().to_string();
    let first_row_note_id = first_row["noteId"].as_str().unwrap().to_string();
    let row_note = ok(call("note.get", json!({ "id": first_row_note_id })));
    assert_eq!(row_note["noteType"], "doc");
    assert_eq!(row_note["parentId"], base_id);
    assert_eq!(row_note["inTree"], false);

    // Renaming backing Doc page syncs back to Base primary column cell.
    let renamed = ok(call("note.update", json!({ "id": first_row_note_id, "title": "Clean Architecture (2nd Ed)" })));
    assert_eq!(renamed["title"], "Clean Architecture (2nd Ed)");
    let view_after_rename = ok(call("note.base.view", json!({ "id": base_id, "sheetId": sheet_id })));
    let synced_row = view_after_rename["rows"].as_array().unwrap().iter().find(|r| r["id"] == first_row_id).unwrap();
    assert_eq!(synced_row["cells"][&primary_col_id]["value"], "Clean Architecture (2nd Ed)");

    // 3. Schema mutation: cannot delete primary column.
    let del_primary = call(
        "note.base.mutateColumn",
        json!({
            "id": base_id,
            "sheetId": sheet_id,
            "op": "delete",
            "columnId": primary_col_id
        }),
    );
    assert_eq!(del_primary.biz_code, BizCode::NoteRefused.code(), "{}", del_primary.message);

    // Add constrained Rating, Progress, Strict Select, Unique ISBN, Pattern & Url columns.
    ok(call(
        "note.base.mutateColumn",
        json!({
            "id": base_id,
            "sheetId": sheet_id,
            "op": "add",
            "column": {
                "id": "isbn",
                "name": "ISBN",
                "kind": "text",
                "constraints": { "required": true, "unique": true, "pattern": "^ISBN-[0-9]+$" }
            }
        }),
    ));
    ok(call(
        "note.base.mutateColumn",
        json!({
            "id": base_id,
            "sheetId": sheet_id,
            "op": "add",
            "column": {
                "id": "shelf_tier",
                "name": "Tier",
                "kind": "select",
                "options": [{ "value": "S", "label": "S" }, { "value": "A", "label": "A" }],
                "constraints": { "strictOptions": true }
            }
        }),
    ));
    ok(call(
        "note.base.mutateColumn",
        json!({
            "id": base_id,
            "sheetId": sheet_id,
            "op": "add",
            "column": {
                "id": "score",
                "name": "Score",
                "kind": "rating",
                "constraints": { "ratingMax": 5 }
            }
        }),
    ));

    // Reject missing required field.
    let missing_req = call(
        "note.base.mutateRow",
        json!({
            "id": base_id,
            "sheetId": sheet_id,
            "op": "add",
            "rows": [{
                "rowId": "book-test-1",
                "cells": {
                    &primary_col_id: { "_tag": "text", "value": "Designing Data-Intensive Applications" }
                }
            }]
        }),
    );
    assert_eq!(missing_req.biz_code, BizCode::NoteRefused.code(), "{}", missing_req.message);

    // Reject invalid pattern & non-strict option.
    let bad_pattern = call(
        "note.base.mutateRow",
        json!({
            "id": base_id,
            "sheetId": sheet_id,
            "op": "add",
            "rows": [{
                "rowId": "book-test-1",
                "cells": {
                    &primary_col_id: { "_tag": "text", "value": "DDIA" },
                    "isbn": { "_tag": "text", "value": "bad-isbn" },
                    "shelf_tier": { "_tag": "text", "value": "Z" }
                }
            }]
        }),
    );
    assert_eq!(bad_pattern.biz_code, BizCode::NoteRefused.code(), "{}", bad_pattern.message);

    // Valid row add succeeds and attaches docBlocks to its backing Doc note.
    let added = ok(call(
        "note.base.mutateRow",
        json!({
            "id": base_id,
            "sheetId": sheet_id,
            "op": "add",
            "rows": [{
                "rowId": "book-test-1",
                "cells": {
                    &primary_col_id: { "_tag": "text", "value": "DDIA" },
                    "isbn": { "_tag": "text", "value": "ISBN-9781449373320" },
                    "shelf_tier": { "_tag": "text", "value": "S" },
                    "score": { "_tag": "number", "value": 5 }
                },
                "docBlocks": [
                    { "id": "b1", "type": "heading", "level": 2, "text": "Reading Notes" },
                    { "id": "b2", "type": "prose", "text": "Chapters 1-4 cover reliability." }
                ]
            }]
        }),
    ));
    let new_row = added["rows"].as_array().unwrap().iter().find(|r| r["id"] == "book-test-1").expect("added row");
    let new_row_note_id = new_row["noteId"].as_str().unwrap().to_string();
    let doc_view = ok(call("note.doc.view", json!({ "id": new_row_note_id })));
    let blocks = doc_view["blocks"].as_array().unwrap();
    assert!(blocks.iter().any(|b| b["text"] == "Reading Notes"), "{doc_view}");

    // Duplicate unique ISBN is rejected.
    let dup_unique = call(
        "note.base.mutateRow",
        json!({
            "id": base_id,
            "sheetId": sheet_id,
            "op": "add",
            "rows": [{
                "rowId": "book-test-2",
                "cells": {
                    &primary_col_id: { "_tag": "text", "value": "Duplicate Book" },
                    "isbn": { "_tag": "text", "value": "ISBN-9781449373320" }
                }
            }]
        }),
    );
    assert_eq!(dup_unique.biz_code, BizCode::NoteRefused.code(), "{}", dup_unique.message);

    // 4. Delete row cleans up its backing child Doc page.
    ok(call(
        "note.base.mutateRow",
        json!({
            "id": base_id,
            "sheetId": sheet_id,
            "op": "delete",
            "rowIds": ["book-test-1"]
        }),
    ));
    let gone = call("note.get", json!({ "id": new_row_note_id }));
    assert_ne!(gone.biz_code, 0, "backing row doc should be deleted with row");

    // 5. Mutate view with OR filterGroup & columnOrder.
    let view_id = created["snapshot"]["activeViewId"].as_str().unwrap().to_string();
    let mutated_view = ok(call(
        "note.base.mutateView",
        json!({
            "id": base_id,
            "sheetId": sheet_id,
            "op": "update",
            "view": {
                "id": view_id,
                "name": "Featured Shelf",
                "kind": "gallery",
                "hideEmptyGroups": true,
                "rowDensity": "compact",
                "showEmptyFields": true,
                "filterGroup": {
                    "conjunction": "or",
                    "rules": [
                        { "columnId": &primary_col_id, "op": "contains", "value": "Clean" }
                    ]
                }
            }
        }),
    ));
    assert_eq!(mutated_view["activeView"]["name"], "Featured Shelf");
    assert_eq!(mutated_view["activeView"]["rowDensity"], "compact");
    assert_eq!(mutated_view["activeView"]["showEmptyFields"], true);
    assert_eq!(mutated_view["rows"].as_array().unwrap().len(), 1);
    let reread = ok(call("note.base.view", json!({ "id": base_id, "sheetId": sheet_id, "viewId": view_id })));
    assert_eq!(reread["activeView"]["rowDensity"], "compact", "the view keeps its row height for every device");
}

#[test]
fn external_mcp_base_tools_create_schema_view_and_row_end_to_end() {
    let dir = tempfile::tempdir().unwrap();
    let app = start(dir.path());
    let listener = vibevalley_server::gateway::http::serve(app.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
    let door = format!("{}/mcp", listener.url());
    app.set_mcp_url(door.clone());

    // 1. vv_base_create (game_library template)
    let created = rpc_no_auth(
        &door,
        1,
        "tools/call",
        json!({
            "name": "vv_base_create",
            "arguments": {
                "title": "Indie Games",
                "template": "game_library"
            }
        }),
    );
    assert_eq!(created["result"]["isError"], false, "{created}");
    let created_json: Value = serde_json::from_str(&text_of(&created)).unwrap();
    let base_id = created_json["note"]["id"].as_str().unwrap().to_string();
    let sheet_id = created_json["snapshot"]["activeSheetId"].as_str().unwrap().to_string();
    let primary_col_id = created_json["snapshot"]["columns"]
        .as_array()
        .unwrap()
        .iter()
        .find(|c| c["isPrimary"] == true)
        .unwrap()["id"]
        .as_str()
        .unwrap()
        .to_string();

    // 2. vv_base_schema_mutate: add a progress column
    let schema_res = rpc_no_auth(
        &door,
        2,
        "tools/call",
        json!({
            "name": "vv_base_schema_mutate",
            "arguments": {
                "id": base_id,
                "sheetId": sheet_id,
                "op": "add",
                "column": { "id": "completion", "name": "Completion", "kind": "progress" }
            }
        }),
    );
    assert_eq!(schema_res["result"]["isError"], false, "{schema_res}");
    assert!(text_of(&schema_res).contains("\"completion\""), "schema_res missing completion: {schema_res}");

    // 3. vv_base_row_mutate: add a row with progress & docBlocks
    let row_res = rpc_no_auth(
        &door,
        3,
        "tools/call",
        json!({
            "name": "vv_base_row_mutate",
            "arguments": {
                "id": base_id,
                "sheetId": sheet_id,
                "op": "add",
                "rows": [{
                    "rowId": "game-hades",
                    "cells": {
                        &primary_col_id: { "_tag": "text", "value": "Hades II" },
                        "completion": { "_tag": "progress", "current": 40, "total": 100 }
                    },
                    "docBlocks": [
                        { "id": "g1", "type": "prose", "text": "Great combat loop" }
                    ]
                }]
            }
        }),
    );
    assert_eq!(row_res["result"]["isError"], false, "{row_res}");

    // 4. vv_base_view_mutate: add a new board view
    let view_res = rpc_no_auth(
        &door,
        4,
        "tools/call",
        json!({
            "name": "vv_base_view_mutate",
            "arguments": {
                "id": base_id,
                "sheetId": sheet_id,
                "op": "add",
                "view": {
                    "id": "view-backlog",
                    "name": "Backlog",
                    "kind": "board"
                }
            }
        }),
    );
    assert_eq!(view_res["result"]["isError"], false, "{view_res}");

    // 5. vv_base_view confirms the added row & Backlog view
    let fetched = rpc_no_auth(
        &door,
        5,
        "tools/call",
        json!({
            "name": "vv_base_view",
            "arguments": { "id": base_id, "sheetId": sheet_id, "viewId": "view-backlog" }
        }),
    );
    assert_eq!(fetched["result"]["isError"], false, "{fetched}");
    let fetched_json: Value = serde_json::from_str(&text_of(&fetched)).unwrap();
    assert_eq!(fetched_json["activeView"]["id"], "view-backlog");
    assert!(fetched_json["rows"].as_array().unwrap().iter().any(|r| r["id"] == "game-hades"));

    drop(listener);
    vibevalley_kit::rt::block_on(app.close());
}
