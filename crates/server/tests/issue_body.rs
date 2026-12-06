//! Issue = Note Body (`issue.body_note_id` single source of truth, `note.in_tree`
//! visibility, cached `preview_json` projection, zero-copy spec promotion,
//! Agent `note_suggestion` diversion, and orphan cleanup on issue delete).

use crate::support::RouterTestExt as _;
use std::sync::Arc;

use serde_json::{Value, json};
use vibevalley_protocol::{Caller, Envelope};

fn start(dir: &std::path::Path) -> vibevalley_server::App {
    let mut registry = v_oar::Registry::new();
    registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
    v_core::rt::block_on(vibevalley_server::app::create_app_with_overrides(
        vibevalley_server::Config::for_test(dir),
        vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
    ))
    .unwrap()
}

fn ok(e: Envelope) -> Value {
    assert_eq!(e.biz_code, 0, "{}", e.message);
    e.data.unwrap_or(Value::Null)
}

#[test]
fn issue_create_materializes_hidden_body_note_supports_tree_promotion_and_zero_copy_spec() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let app = start(dir.path());
        let hub = app.router().clone();
        let user = |op: &str, p: Value| hub.call_as_sync(Caller::User, op, p);

        // 1. Auto-created embedded body note defaults to `inTree = false` and stays out of `note.list`.
        let created = ok(user(
            "issue.create",
            json!({
                "title": "Single-source body issue",
                "description": "## Context\n\nExisting markdown paragraph.",
            }),
        ));
        let issue_id = created["id"].as_str().unwrap().to_string();
        let body_note_id = created["bodyNoteId"].as_str().expect("bodyNoteId is required").to_string();
        assert!(!body_note_id.is_empty());

        let doc_view = ok(user("note.doc.view", json!({ "id": body_note_id })));
        let blocks = doc_view["blocks"].as_array().unwrap();
        assert!(blocks.len() >= 2, "expected heading and paragraph blocks: {doc_view}");
        assert_eq!(blocks[0]["type"], "heading");
        assert_eq!(blocks[0]["text"], "Context");
        assert_eq!(blocks[1]["type"], "prose");
        assert_eq!(blocks[1]["text"], "Existing markdown paragraph.");

        let listed = ok(user("note.list", json!({})));
        assert!(
            listed.as_array().unwrap().iter().all(|n| n["id"].as_str() != Some(body_note_id.as_str())),
            "hidden body note must not appear in note.list: {listed}"
        );

        // 2. Promoting the body note into `/notes` via `inTree: true` surfaces it cleanly.
        let promoted = ok(user("note.update", json!({ "id": body_note_id, "inTree": true })));
        assert_eq!(promoted["inTree"], true);
        let listed_after_promote = ok(user("note.list", json!({})));
        assert!(
            listed_after_promote
                .as_array()
                .unwrap()
                .iter()
                .any(|n| n["id"].as_str() == Some(body_note_id.as_str())),
            "promoted note should appear in note.list: {listed_after_promote}"
        );

        // 3. Zero-copy project creation from an existing `/notes` spec Doc keeps `inTree = true` intact.
        let spec_note = ok(user(
            "note.create",
            json!({
                "title": "Zero-Copy Architecture Spec",
                "noteType": "doc",
                "content": json!({
                    "version": 1,
                    "blocks": [
                        { "id": "s1", "type": "heading", "level": 1, "text": "Spec Overview" },
                        { "id": "s2", "type": "prose", "text": "Shared directly without copying." }
                    ]
                }).to_string()
            }),
        ));
        let spec_id = spec_note["id"].as_str().unwrap().to_string();
        assert_eq!(spec_note["inTree"], true);

        let linked_issue = ok(user(
            "issue.create",
            json!({
                "title": "Ship Architecture Spec",
                "bodyNoteId": spec_id,
            }),
        ));
        let linked_issue_id = linked_issue["id"].as_str().unwrap().to_string();
        assert_eq!(linked_issue["bodyNoteId"].as_str(), Some(spec_id.as_str()));
        assert!(linked_issue["description"].as_str().unwrap().contains("Spec Overview"));

        // Deleting the unsent spec-backed issue preserves the `inTree = true` spec note.
        ok(user("issue.delete", json!({ "id": linked_issue_id })));
        let fetched_spec = ok(user("note.get", json!({ "id": spec_id })));
        assert_eq!(fetched_spec["inTree"], true);

        // 4. Deleting an unsent issue backed by an unshared `inTree = false` body note deletes the orphan note too.
        let temp_issue = ok(user("issue.create", json!({ "title": "Ephemeral todo" })));
        let temp_id = temp_issue["id"].as_str().unwrap().to_string();
        let temp_note_id = temp_issue["bodyNoteId"].as_str().unwrap().to_string();
        ok(user("issue.delete", json!({ "id": temp_id })));
        let missing_note = user("note.get", json!({ "id": temp_note_id }));
        assert_ne!(missing_note.biz_code, 0, "unshared hidden body note must be cleaned up on issue delete");

        app.close().await;
        drop(app);

        // 5. Reboot persists the exact same bodyNoteId & promoted `inTree` flag.
        let second = start(dir.path());
        let persisted = ok(second.router().call_as_sync(Caller::User, "issue.get", json!({ "id": issue_id })));
        assert_eq!(persisted["bodyNoteId"].as_str(), Some(body_note_id.as_str()));
        second.close().await;
    });
}

#[test]
fn doc_edits_project_board_summary_and_divert_agent_edits_to_suggestions() {
    let dir = tempfile::tempdir().unwrap();
    let app = start(dir.path());
    let hub = app.router().clone();
    let user = |op: &str, p: Value| hub.call_as_sync(Caller::User, op, p);

    let created = ok(user("issue.create", json!({ "title": "Co-edit body flow" })));
    let issue_id = created["id"].as_str().unwrap().to_string();
    let note_id = created["bodyNoteId"].as_str().unwrap().to_string();

    // Editing structure/doc.json refreshes note.preview_json and derived Issue.description summary.
    let doc_json = json!({
        "version": 1,
        "blocks": [
            { "id": "b1", "type": "heading", "level": 2, "text": "Updated Plan" },
            { "id": "b2", "type": "prose", "text": "Synced directly from Doc blocks." }
        ]
    })
    .to_string();
    ok(user(
        "note.file.write",
        json!({
            "id": note_id,
            "files": [{ "path": "structure/doc.json", "content": doc_json, "mime": "application/json" }],
            "summary": "Human doc edit"
        }),
    ));
    let fetched = ok(user("issue.get", json!({ "id": issue_id })));
    let desc = fetched["description"].as_str().unwrap();
    assert!(desc.contains("Updated Plan"), "expected heading summary: {desc}");
    assert!(desc.contains("Synced directly from Doc blocks."), "expected paragraph summary: {desc}");

    // Non-user (agent/orchestrator) issue.update description creates a reviewable note_suggestion instead of overwriting user blocks.
    ok(hub.call_as_sync(
        Caller::Orchestrator,
        "issue.update",
        json!({
            "id": issue_id,
            "description": "## Agent Proposal\n\nSuggested checklist."
        }),
    ));
    let after_agent = ok(user("issue.get", json!({ "id": issue_id })));
    assert_eq!(after_agent["description"].as_str(), Some(desc), "agent edit must not silently overwrite");

    let sugs = ok(user("note.suggestion.list", json!({ "id": note_id })));
    let open_sugs: Vec<&Value> = sugs.as_array().unwrap().iter().filter(|s| s["status"] == "open").collect();
    assert_eq!(open_sugs.len(), 1, "expected 1 open suggestion: {sugs}");
    let sug_id = open_sugs[0]["id"].as_str().unwrap().to_string();

    // Accepting the suggestion applies it to structure/doc.json AND updates preview_json summary on issue.get.
    ok(user("note.suggestion.accept", json!({ "id": note_id, "suggestion": sug_id })));
    let after_accept = ok(user("issue.get", json!({ "id": issue_id })));
    let accepted_desc = after_accept["description"].as_str().unwrap();
    assert!(
        accepted_desc.contains("Agent Proposal"),
        "expected accepted suggestion heading: {accepted_desc}"
    );
    assert!(
        accepted_desc.contains("Suggested checklist."),
        "expected accepted suggestion body: {accepted_desc}"
    );

    v_core::rt::block_on(app.close());
}
