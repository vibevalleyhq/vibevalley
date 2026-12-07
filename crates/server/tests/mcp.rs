//! A helper reaches the farm through `/mcp`: the board hands it the door
//! and a token, the token names it, and its tools act as it.

use crate::support::{RecordingRuntime as Recording, RouterTestExt as _, mcp_rpc, mcp_text_of as text_of, mcp_token_from};
use std::sync::Arc;
use std::time::Duration;

use base64::Engine as _;
use serde_json::{Value, json};
use v_oar::SessionOptions;
use v_oar::scripted::ScriptedRuntime;
use vibevalley_protocol::{Caller, MachineMcpRequest};

fn rpc(url: &str, token: &str, id: i64, method: &str, params: Value) -> Value {
    mcp_rpc(url, Some(token), id, method, params)
}

fn rpc_no_auth(url: &str, id: i64, method: &str, params: Value) -> Value {
    mcp_rpc(url, None, id, method, params)
}

fn vibevalley_token_from(opts: &SessionOptions, expected_door: &str) -> String {
    mcp_token_from(&opts.mcp_servers, Some(expected_door))
}

fn upload_text_attachment(app: &vibevalley_server::App, name: &str, bytes: &[u8]) -> String {
    let uploaded = app.router().call_as_sync(
        Caller::User,
        "attachment.create",
        json!({
            "name": name,
            "type": "text/plain",
            "data": base64::engine::general_purpose::STANDARD.encode(bytes),
        }),
    );
    assert_eq!(uploaded.biz_code, 0, "{}", uploaded.message);
    uploaded.data.unwrap()["id"].as_str().unwrap().to_string()
}

#[test]
fn loopback_unauthenticated_mcp_reads_issues_and_rejects_mutations_and_tunnels() {
    v_core::testing::async_test(async {
        vibevalley_core::i18n::set_locale("zh");
        let dir = tempfile::tempdir().unwrap();
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(ScriptedRuntime::demo()));
        let app = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config::for_test(dir.path()),
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();
        let listener = vibevalley_server::gateway::http::serve(app.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
        let door = format!("{}/mcp", listener.url());
        app.set_mcp_url(door.clone());

        let call = |op: &str, p| app.router().call_as_sync(Caller::User, op, p);
        assert!(call("repo.create", json!({ "name": "farm" })).data.is_some());
        let att_id = upload_text_attachment(&app, "mockup.txt", b"wireframe details");
        let expected_path = dir.path().join("attachments").join(&att_id);
        let created = call(
            "issue.create",
            json!({
                "title": "external agent reads me",
                "description": "Check attached mockup.",
                "repo": "farm",
                "attachments": [att_id],
            }),
        );
        assert_eq!(created.biz_code, 0, "{}", created.message);
        let issue_id = created.data.unwrap()["id"].as_str().unwrap().to_string();

        // Unauthenticated loopback client can initialize, list tools/resources, and read issues.
        let init = rpc_no_auth(&door, 1, "initialize", json!({ "protocolVersion": "2025-06-18" }));
        assert!(init["result"]["capabilities"]["tools"].is_object(), "{init}");
        assert!(init["result"]["capabilities"]["resources"].is_object(), "{init}");

        let list_res = rpc_no_auth(&door, 2, "tools/call", json!({ "name": "issue_list", "arguments": {} }));
        assert_eq!(list_res["result"]["isError"], false, "{list_res}");
        assert!(text_of(&list_res).contains("external agent reads me") && text_of(&list_res).contains("1 个附件"));

        let get_res = rpc_no_auth(&door, 3, "tools/call", json!({ "name": "issue_get", "arguments": { "id": issue_id } }));
        assert_eq!(get_res["result"]["isError"], false, "{get_res}");
        assert!(text_of(&get_res).contains(&expected_path.display().to_string()), "{get_res}");

        let res_list = rpc_no_auth(&door, 4, "resources/list", json!({}));
        assert!(
            res_list["result"]["resources"]
                .as_array()
                .unwrap()
                .iter()
                .any(|r| r["uri"] == format!("vv://issue/{issue_id}")),
            "{res_list}"
        );
        let tpl_list = rpc_no_auth(&door, 5, "resources/templates/list", json!({}));
        assert!(
            tpl_list["result"]["resourceTemplates"]
                .as_array()
                .unwrap()
                .iter()
                .any(|t| t["uriTemplate"] == "vv://issue/{id}"),
            "{tpl_list}"
        );
        let read_issues = rpc_no_auth(&door, 6, "resources/read", json!({ "uri": "vv://issues" }));
        let issues_json: Value = serde_json::from_str(read_issues["result"]["contents"][0]["text"].as_str().unwrap()).unwrap();
        assert_eq!(issues_json[0]["attachments"][0]["path"], expected_path.to_string_lossy().as_ref());

        let read_one = rpc_no_auth(&door, 7, "resources/read", json!({ "uri": format!("vv://issue/{issue_id}") }));
        let one_json: Value = serde_json::from_str(read_one["result"]["contents"][0]["text"].as_str().unwrap()).unwrap();
        assert_eq!(one_json["issue"]["attachments"][0]["path"], expected_path.to_string_lossy().as_ref());

        // Unauthenticated loopback client cannot read non-issue resources or call mutating/session tools.
        let read_channel = rpc_no_auth(&door, 8, "resources/read", json!({ "uri": "vv://channel/general/messages" }));
        assert!(read_channel["error"].is_object(), "{read_channel}");
        let read_traj = rpc_no_auth(&door, 9, "resources/read", json!({ "uri": "vv://session/w1/trajectory" }));
        assert!(read_traj["error"].is_object(), "{read_traj}");

        for tool_name in ["channel_message_send", "memory_create", "issue_report", "session_list", "resource_read"] {
            let refused = rpc_no_auth(&door, 10, "tools/call", json!({ "name": tool_name, "arguments": {} }));
            assert_eq!(refused["result"]["isError"], true, "{tool_name}: {refused}");
            assert_eq!(text_of(&refused), "没认出你是谁：这些工具只给执行会话用", "{tool_name}: {refused}");
        }

        // Any invalid non-empty token is still rejected even for read-only issue calls.
        let bad_tool = rpc(&door, "not-a-token", 11, "tools/call", json!({ "name": "issue_list", "arguments": {} }));
        assert_eq!(bad_tool["result"]["isError"], true, "{bad_tool}");
        assert_eq!(text_of(&bad_tool), "没认出你是谁：这些工具只给执行会话用");

        let bad_res_list = rpc(&door, "not-a-token", 12, "resources/list", json!({}));
        assert_eq!(bad_res_list["error"]["code"], -32001, "{bad_res_list}");
        let bad_res_read = rpc(&door, "not-a-token", 13, "resources/read", json!({ "uri": "vv://issues" }));
        assert_eq!(bad_res_read["error"]["code"], -32001, "{bad_res_read}");

        // Remote WS MCP tunnel never allows empty/blank session tokens (401).
        let mcp_port = Some(app.test_internals().agent.mcp.clone() as vibevalley_server::context::SharedMcp);
        for blank_token in ["", "   "] {
            let resp = (vibevalley_server::context::dispatch_mcp_tunnel(
                mcp_port.clone(),
                MachineMcpRequest {
                    request_id: "tunnel-empty".into(),
                    session_id: "w1".into(),
                    session_token: blank_token.into(),
                    method: "POST".into(),
                    path: "/mcp".into(),
                    body: json!({ "jsonrpc": "2.0", "id": 1, "method": "resources/list" }).to_string(),
                },
            ))
            .await;
            assert_eq!(resp.status, 401, "blank token {blank_token:?} must return 401: {resp:?}");
        }

        drop(listener);
        app.close().await;
    });
}

#[test]
fn workspace_coding_agent_receives_mcp_door_on_open_and_relaunch() {
    v_core::testing::async_test(async {
        vibevalley_core::i18n::set_locale("zh");
        let dir = tempfile::tempdir().unwrap();

        let (opened_tx, opened_rx) = std::sync::mpsc::channel();
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(Recording::new(ScriptedRuntime::demo(), opened_tx)));
        let app = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config::for_test(dir.path()),
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();
        let listener = vibevalley_server::gateway::http::serve(app.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
        let door = format!("{}/mcp", listener.url());
        app.set_mcp_url(door.clone());

        let call = |op: &str, p| app.router().call_as_sync(Caller::User, op, p);
        assert!(call("repo.create", json!({ "name": "farm" })).data.is_some());
        let repo_cwd = dir.path().join("repos").join("farm");
        let att_id = upload_text_attachment(&app, "brief.txt", b"workspace attachment body");
        let expected_path = dir.path().join("attachments").join(&att_id);
        let created = call(
            "issue.create",
            json!({
                "title": "workspace issue reading",
                "repo": "farm",
                "attachments": [att_id],
            }),
        );
        assert_eq!(created.biz_code, 0, "{}", created.message);
        let issue_id = created.data.unwrap()["id"].as_str().unwrap().to_string();

        // Open a direct workspace coding agent session and verify MCP injection.
        let opened = call(
            "session.openWorkspace",
            json!({
                "runtime": "scripted",
                "cwd": repo_cwd.to_string_lossy(),
                "repo": "farm",
                "title": "Workspace Coder",
            }),
        );
        assert_eq!(opened.biz_code, 0, "{}", opened.message);
        let ws_id = opened.data.unwrap()["id"].as_str().unwrap().to_string();

        let opts = opened_rx.recv_timeout(Duration::from_secs(5)).expect("workspace agent opened");
        let ws_token = vibevalley_token_from(&opts, &door);
        assert_eq!(app.test_internals().runtime.session_engine().who(&ws_token).as_deref(), Some(ws_id.as_str()));

        let list_res = rpc(&door, &ws_token, 1, "tools/call", json!({ "name": "issue_list", "arguments": {} }));
        assert_eq!(list_res["result"]["isError"], false, "{list_res}");
        assert!(text_of(&list_res).contains("workspace issue reading"));

        let get_res = rpc(
            &door,
            &ws_token,
            2,
            "tools/call",
            json!({ "name": "issue_get", "arguments": { "id": issue_id } }),
        );
        assert_eq!(get_res["result"]["isError"], false, "{get_res}");
        assert!(text_of(&get_res).contains(&expected_path.display().to_string()), "{get_res}");

        let res_read = rpc(&door, &ws_token, 3, "resources/read", json!({ "uri": "vv://issues" }));
        let issues: Value = serde_json::from_str(res_read["result"]["contents"][0]["text"].as_str().unwrap()).unwrap();
        assert_eq!(issues[0]["attachments"][0]["path"], expected_path.to_string_lossy().as_ref());

        // Workspace session in Execution mode can also list and invoke user-authorized issue write tools.
        let tools_list = rpc(&door, &ws_token, 4, "tools/list", json!({}));
        let tool_names: Vec<&str> = tools_list["result"]["tools"]
            .as_array()
            .unwrap()
            .iter()
            .filter_map(|t| t["name"].as_str())
            .collect();
        for expected in ["issue_create", "issue_update", "issue_status_update", "issue_comment_create"] {
            assert!(tool_names.contains(&expected), "workspace tools/list missing {expected}: {tool_names:?}");
        }

        let create_res = rpc(
            &door,
            &ws_token,
            5,
            "tools/call",
            json!({ "name": "issue_create", "arguments": { "title": "created from workspace mcp" } }),
        );
        assert_eq!(create_res["result"]["isError"], false, "{create_res}");
        assert!(text_of(&create_res).contains("created from workspace mcp"), "{create_res}");

        let all_issues: Value = call("issue.list", json!({})).data.unwrap();
        let created_ws_issue = all_issues
            .as_array()
            .unwrap()
            .iter()
            .find(|i| i["title"] == "created from workspace mcp")
            .expect("workspace-created issue should be on board");
        assert_eq!(created_ws_issue["repo"], "farm", "workspace issue_create must inherit session repo");
        let created_ws_id = created_ws_issue["id"].as_str().unwrap().to_string();

        let upd_res = rpc(
            &door,
            &ws_token,
            6,
            "tools/call",
            json!({ "name": "issue_update", "arguments": { "id": created_ws_id, "priority": "high" } }),
        );
        assert_eq!(upd_res["result"]["isError"], false, "{upd_res}");

        let status_res = rpc(
            &door,
            &ws_token,
            7,
            "tools/call",
            json!({ "name": "issue_status_update", "arguments": { "id": created_ws_id, "status": "done" } }),
        );
        assert_eq!(status_res["result"]["isError"], false, "{status_res}");

        drop(listener);
        app.close().await;

        // Reopen server and reconnect the persisted workspace session (triggers `launch_workspace_agent_async`).
        let (reopened_tx, reopened_rx) = std::sync::mpsc::channel();
        let mut registry2 = v_oar::Registry::new();
        registry2.register(Arc::new(Recording::new(ScriptedRuntime::demo(), reopened_tx)));
        let app2 = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config::for_test(dir.path()),
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry2)),
        ))
        .await
        .unwrap();
        let listener2 = vibevalley_server::gateway::http::serve(app2.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
        let door2 = format!("{}/mcp", listener2.url());
        app2.set_mcp_url(door2.clone());

        let reconnected = app2.router().call_as_sync(
            Caller::User,
            "session.openWorkspace",
            json!({
                "sessionId": ws_id,
                "runtime": "scripted",
                "cwd": repo_cwd.to_string_lossy(),
                "repo": "farm",
            }),
        );
        assert_eq!(reconnected.biz_code, 0, "{}", reconnected.message);

        let opts2 = reopened_rx.recv_timeout(Duration::from_secs(5)).expect("workspace agent relaunched");
        let ws_token2 = vibevalley_token_from(&opts2, &door2);
        let list_res2 = rpc(&door2, &ws_token2, 1, "tools/call", json!({ "name": "issue_list", "arguments": {} }));
        assert_eq!(list_res2["result"]["isError"], false, "{list_res2}");
        assert!(text_of(&list_res2).contains("workspace issue reading"));

        drop(listener2);
        app2.close().await;
    });
}
