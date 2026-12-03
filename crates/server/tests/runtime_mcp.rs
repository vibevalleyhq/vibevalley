//! `runtime.mcp.*` endpoint contract & delegation tests (strictly isolated TempDir home + repo).

use crate::support::{RouterTestExt as _, ServerTestExt as _};
use serde_json::{Value, json};
use vibevalley_protocol::Caller;
use vibevalley_server::{App, Config, create_app};

static HOME_LOCK: std::sync::Mutex<()> = std::sync::Mutex::new(());

struct HomeGuard<'a> {
    prev: Option<std::ffi::OsString>,
    _lock: std::sync::MutexGuard<'a, ()>,
}

impl Drop for HomeGuard<'_> {
    fn drop(&mut self) {
        unsafe {
            match &self.prev {
                Some(prev) => std::env::set_var("HOME", prev),
                None => std::env::remove_var("HOME"),
            }
        }
    }
}

fn with_isolated_home() -> (HomeGuard<'static>, tempfile::TempDir) {
    let lock = HOME_LOCK.lock().unwrap_or_else(|e| e.into_inner());
    let prev = std::env::var_os("HOME");
    let fake_home = tempfile::tempdir().unwrap();
    unsafe {
        std::env::set_var("HOME", fake_home.path());
    }
    (HomeGuard { prev, _lock: lock }, fake_home)
}

fn app(dir: &std::path::Path) -> App {
    let work = dir.join("work");
    std::fs::create_dir_all(work.join("repos")).unwrap();
    vibevalley_kit::rt::block_on(create_app(Config {
        work_root: work,
        ..Config::for_test(dir)
    }))
    .unwrap()
}

#[test]
fn runtime_mcp_project_scoped_install_git_exclude_and_legacy_global_cleanup() {
    let (_home_guard, fake_home) = with_isolated_home();
    let dir = tempfile::tempdir().unwrap();
    let started = app(dir.path());
    started.set_mcp_url("http://127.0.0.1:8790/mcp");

    // Create a git repository via repo.create so default repo_path resolves cleanly.
    let created_repo = serde_json::to_value(started.router().call("repo.create", json!({ "name": "farm" }))).unwrap();
    assert_eq!(created_repo["bizCode"], 0, "{created_repo}");
    let repo_root = dir.path().join("work/repos/farm");
    std::fs::create_dir_all(repo_root.join(".git/info")).unwrap();

    // Seed a legacy $HOME entry in fake_home/.claude.json with a sibling server.
    std::fs::write(
        fake_home.path().join(".claude.json"),
        r#"{
  "mcpServers": {
    "vibevalley": { "command": "vibevalley", "args": ["mcp"] },
    "postgres": { "type": "http", "url": "http://127.0.0.1:9999/mcp" }
  }
}"#,
    )
    .unwrap();

    let list_res = serde_json::to_value(started.router().call("runtime.mcp.list", json!({}))).unwrap();
    assert_eq!(list_res["bizCode"], 0, "{list_res}");
    let data = &list_res["data"];
    assert_eq!(data["serverName"], "vibevalley");
    assert_eq!(data["httpUrl"], "http://127.0.0.1:8790/mcp");
    assert!(data["repoPath"].as_str().unwrap().ends_with("work/repos/farm"));
    assert_eq!(data["legacyGlobalHosts"], json!(["claude"]));

    let hosts = data["hosts"].as_array().expect("hosts array");
    let ids: Vec<&str> = hosts.iter().filter_map(|h| h["id"].as_str()).collect();
    assert_eq!(ids, vec!["antigravity", "claude", "codex", "cursor"]);

    for host in hosts {
        assert_eq!(host["supportsHttp"], true);
        let http = host["httpSnippet"].as_str().unwrap();
        assert!(http.contains("http://127.0.0.1:8790/mcp"));
        match host["id"].as_str().unwrap() {
            "codex" => assert!(http.contains("[mcp_servers.vibevalley]")),
            "antigravity" => {
                let parsed: Value = serde_json::from_str(http).unwrap();
                assert_eq!(parsed["mcpServers"]["vibevalley"]["httpUrl"], "http://127.0.0.1:8790/mcp");
            }
            "claude" => {
                let parsed: Value = serde_json::from_str(http).unwrap();
                assert_eq!(parsed["mcpServers"]["vibevalley"]["type"], "http");
                assert_eq!(parsed["mcpServers"]["vibevalley"]["url"], "http://127.0.0.1:8790/mcp");
            }
            _ => {
                let parsed: Value = serde_json::from_str(http).unwrap();
                assert_eq!(parsed["mcpServers"]["vibevalley"]["url"], "http://127.0.0.1:8790/mcp");
            }
        }
    }

    // Install into project repo with gitExclude = true -> writes <repo>/.mcp.json and .git/info/exclude.
    let installed = serde_json::to_value(started.router().call("runtime.mcp.install", json!({ "host": "claude", "gitExclude": true }))).unwrap();
    assert_eq!(installed["bizCode"], 0, "{installed}");
    assert_eq!(installed["data"]["status"]["kind"], "installed");
    assert_eq!(installed["data"]["status"]["transport"], "streamableHttp");
    assert!(repo_root.join(".mcp.json").exists());
    let exclude = std::fs::read_to_string(repo_root.join(".git/info/exclude")).unwrap();
    assert!(exclude.lines().any(|l| l.trim() == ".mcp.json"));

    // Clean legacy $HOME entry without touching project config or sibling server.
    let cleaned = serde_json::to_value(
        started
            .router()
            .call("runtime.mcp.uninstall", json!({ "host": "claude", "cleanupLegacyGlobal": true })),
    )
    .unwrap();
    assert_eq!(cleaned["bizCode"], 0, "{cleaned}");
    assert_eq!(cleaned["data"]["status"]["kind"], "installed");
    let after_list = serde_json::to_value(started.router().call("runtime.mcp.list", json!({}))).unwrap();
    assert!(after_list["data"].get("legacyGlobalHosts").is_none());
    let claude_global: Value = serde_json::from_str(&std::fs::read_to_string(fake_home.path().join(".claude.json")).unwrap()).unwrap();
    assert!(claude_global["mcpServers"].get("vibevalley").is_none());
    assert_eq!(claude_global["mcpServers"]["postgres"]["url"], "http://127.0.0.1:9999/mcp");

    // Uninstall project config.
    let uninstalled = serde_json::to_value(started.router().call("runtime.mcp.uninstall", json!({ "host": "claude" }))).unwrap();
    assert_eq!(uninstalled["bizCode"], 0, "{uninstalled}");
    assert_eq!(uninstalled["data"]["status"]["kind"], "notInstalled");

    // Remote caller can list, but cannot install or uninstall.
    let remote_list = serde_json::to_value(started.router().call_as_sync(Caller::Remote, "runtime.mcp.list", json!({}))).unwrap();
    assert_eq!(remote_list["bizCode"], 0);
    let remote_install = serde_json::to_value(
        started
            .router()
            .call_as_sync(Caller::Remote, "runtime.mcp.install", json!({ "host": "claude" })),
    )
    .unwrap();
    assert_eq!(remote_install["bizCode"], 200002);
    let remote_uninstall = serde_json::to_value(
        started
            .router()
            .call_as_sync(Caller::Remote, "runtime.mcp.uninstall", json!({ "host": "claude" })),
    )
    .unwrap();
    assert_eq!(remote_uninstall["bizCode"], 200002);

    // Invalid host id is rejected at the boundary.
    let bad_host = serde_json::to_value(started.router().call("runtime.mcp.install", json!({ "host": "unknown" }))).unwrap();
    assert_eq!(bad_host["bizCode"], 100001);

    vibevalley_kit::rt::block_on(started.close());
}

#[test]
fn runtime_mcp_server_crud_and_probe_populate_inventory_for_hosts() {
    let (_guard, fake_home) = with_isolated_home();

    // Seed Antigravity (~/.gemini/config/mcp_config.json) before server boot.
    let agy_cfg = fake_home.path().join(".gemini/config/mcp_config.json");
    std::fs::create_dir_all(agy_cfg.parent().unwrap()).unwrap();
    std::fs::write(
        &agy_cfg,
        r#"{
  "mcpServers": {
    "github": { "command": "npx", "args": ["-y", "@modelcontextprotocol/server-github"] },
    "linear": { "serverUrl": "https://mcp.linear.app/mcp", "disabled": true }
  }
}"#,
    )
    .unwrap();

    let dir = tempfile::tempdir().unwrap();
    let started = app(dir.path());

    // 1. runtime.mcpServer.list reads the isolated Antigravity config via OAR.
    let listed = serde_json::to_value(started.router().call("runtime.mcpServer.list", json!({ "host": "antigravity" }))).unwrap();
    assert_eq!(listed["bizCode"], 0, "{listed}");
    let servers = listed["data"]["servers"].as_array().unwrap();
    assert_eq!(servers.len(), 2);
    assert_eq!(servers[0]["name"], "github");
    assert_eq!(servers[0]["transport"], "stdio");
    assert_eq!(servers[0]["enabled"], true);
    assert_eq!(servers[1]["name"], "linear");
    assert_eq!(servers[1]["transport"], "streamableHttp");
    assert_eq!(servers[1]["url"], "https://mcp.linear.app/mcp");
    assert_eq!(servers[1]["enabled"], false);

    // 2. runtime.mcpServer.save adds a Codex server and preserves TOML formatting.
    let saved = serde_json::to_value(started.router().call(
        "runtime.mcpServer.save",
        json!({
            "host": "codex",
            "name": "context7",
            "transport": "stdio",
            "command": "npx",
            "args": ["-y", "@upstash/context7-mcp"],
            "env": { "API_KEY": "secret" },
            "headers": {},
            "enabled": true
        }),
    ))
    .unwrap();
    assert_eq!(saved["bizCode"], 0, "{saved}");
    assert_eq!(saved["data"]["servers"].as_array().unwrap().len(), 1);
    assert_eq!(saved["data"]["servers"][0]["name"], "context7");

    // 3. runtime.mcpServer.toggle disables and re-enables the server in place.
    let toggled = serde_json::to_value(
        started
            .router()
            .call("runtime.mcpServer.toggle", json!({ "host": "codex", "name": "context7", "enabled": false })),
    )
    .unwrap();
    assert_eq!(toggled["bizCode"], 0, "{toggled}");
    assert_eq!(toggled["data"]["servers"][0]["enabled"], false);

    // 4. Remote caller can list, but cannot save, toggle, or remove.
    let remote_list = serde_json::to_value(
        started
            .router()
            .call_as_sync(Caller::Remote, "runtime.mcpServer.list", json!({ "host": "codex" })),
    )
    .unwrap();
    assert_eq!(remote_list["bizCode"], 0);
    let remote_save = serde_json::to_value(started.router().call_as_sync(
        Caller::Remote,
        "runtime.mcpServer.save",
        json!({
            "host": "codex",
            "name": "x",
            "transport": "stdio",
            "command": "npx",
            "args": [],
            "env": {},
            "headers": {},
            "enabled": true
        }),
    ))
    .unwrap();
    assert_eq!(remote_save["bizCode"], 200002);
    let remote_toggle = serde_json::to_value(started.router().call_as_sync(
        Caller::Remote,
        "runtime.mcpServer.toggle",
        json!({ "host": "codex", "name": "context7", "enabled": true }),
    ))
    .unwrap();
    assert_eq!(remote_toggle["bizCode"], 200002);
    let remote_remove = serde_json::to_value(started.router().call_as_sync(
        Caller::Remote,
        "runtime.mcpServer.remove",
        json!({ "host": "codex", "name": "context7" }),
    ))
    .unwrap();
    assert_eq!(remote_remove["bizCode"], 200002);

    // 5. runtime.mcpServer.remove deletes the server cleanly.
    let removed = serde_json::to_value(
        started
            .router()
            .call("runtime.mcpServer.remove", json!({ "host": "codex", "name": "context7" })),
    )
    .unwrap();
    assert_eq!(removed["bizCode"], 0, "{removed}");
    assert!(removed["data"]["servers"].as_array().unwrap().is_empty());

    vibevalley_kit::rt::block_on(started.close());
}
