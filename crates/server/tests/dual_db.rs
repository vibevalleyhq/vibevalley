//! Full-stack dual-database E2E verification booting `vibevalley_server::start(...)`
//! on both SQLite (`ServerConfig::under`) and ephemeral local Homebrew PostgreSQL 14
//! (`database_url: Some(...)`) across every server domain plus `durable`, including
//! clean shutdown and reopen persistence verification.

use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;

use base64::Engine as _;
use serde_json::{Value, json};
use tokio::sync::Notify;
use vibevalley_agent::durable::now_ms;
use vibevalley_kit::db::engine::{PostgresPoolConfig, SqlPool, connect_postgres_pool};
use vibevalley_kit::db::qb::exec_raw_sql;
use vibevalley_kit::sync::{CancellationToken, DropGuard};
use vibevalley_kit::web::Router;
use vibevalley_kit::web::extract::Query;
use vibevalley_kit::web::routing::{get, post};
use vibevalley_protocol::{Caller, PublishPlatform, PullRequestState, SliceKind};
use vibevalley_server::channel::Noticing;
use vibevalley_server::connector::{Options as ConnectorOptions, Vendors};
use vibevalley_server::issue::pull::UpsertPullInput;

struct EphemeralPostgres {
    data_dir: PathBuf,
    pg_ctl: PathBuf,
    port: u16,
    _temp: tempfile::TempDir,
}

impl EphemeralPostgres {
    fn start() -> Option<Self> {
        let initdb = ["/opt/homebrew/bin/initdb", "/usr/local/bin/initdb"]
            .into_iter()
            .map(PathBuf::from)
            .find(|p| p.is_file())?;
        let pg_ctl = ["/opt/homebrew/bin/pg_ctl", "/usr/local/bin/pg_ctl"]
            .into_iter()
            .map(PathBuf::from)
            .find(|p| p.is_file())?;

        let temp = tempfile::tempdir().ok()?;
        let data_dir = temp.path().join("pgdata");
        let sock_dir = temp.path().join("sock");
        std::fs::create_dir_all(&sock_dir).ok()?;

        let port = vibevalley_kit::rt::block_on(async {
            let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.ok()?;
            listener.local_addr().ok().map(|a| a.port())
        })?;

        let init = std::process::Command::new(&initdb)
            .arg("-D")
            .arg(&data_dir)
            .args(["--username=postgres", "--auth=trust", "--encoding=UTF8", "--no-sync"])
            .output()
            .ok()?;
        assert!(init.status.success(), "initdb failed: {}", String::from_utf8_lossy(&init.stderr));

        let conf = format!(
            "\nlisten_addresses = '127.0.0.1'\nport = {port}\nunix_socket_directories = '{}'\nfsync = off\nsynchronous_commit = off\nfull_page_writes = off\n",
            sock_dir.display()
        );
        std::fs::OpenOptions::new()
            .append(true)
            .open(data_dir.join("postgresql.conf"))
            .unwrap()
            .write_all(conf.as_bytes())
            .unwrap();

        let log = temp.path().join("postgres.log");
        let start = std::process::Command::new(&pg_ctl)
            .arg("-D")
            .arg(&data_dir)
            .arg("-l")
            .arg(&log)
            .args(["-w", "start"])
            .output()
            .ok()?;
        assert!(
            start.status.success(),
            "pg_ctl start failed: {}\nlog:\n{}",
            String::from_utf8_lossy(&start.stderr),
            std::fs::read_to_string(&log).unwrap_or_default()
        );

        Some(Self {
            data_dir,
            pg_ctl,
            port,
            _temp: temp,
        })
    }

    fn create_database(&self, db_name: &str) {
        let admin_url = format!("postgres://postgres@127.0.0.1:{}/postgres", self.port);
        let name = db_name.to_owned();
        vibevalley_kit::rt::block_on(async move {
            let cfg = PostgresPoolConfig {
                url: admin_url,
                max_connections: 2,
                min_connections: 1,
                acquire_timeout: Duration::from_secs(5),
                idle_timeout: Duration::from_secs(30),
                max_lifetime: Duration::from_secs(60),
                slow_query_threshold: None,
            };
            let pg_pool = connect_postgres_pool(&cfg).await.expect("connect postgres admin db");
            let pool = SqlPool::Postgres(pg_pool);
            exec_raw_sql(&pool, &format!("CREATE DATABASE \"{name}\""))
                .await
                .expect("create test database");
            pool.close().await;
        });
    }

    fn db_url(&self, db_name: &str) -> String {
        format!("postgres://postgres@127.0.0.1:{}/{}", self.port, db_name)
    }
}

impl Drop for EphemeralPostgres {
    fn drop(&mut self) {
        let _ = std::process::Command::new(&self.pg_ctl)
            .arg("-D")
            .arg(&self.data_dir)
            .args(["-m", "immediate", "-w", "stop"])
            .output();
    }
}

struct MockWeixin {
    base_url: String,
    _guard: DropGuard,
}

impl MockWeixin {
    fn start() -> Self {
        let cancel = CancellationToken::new();
        let token = cancel.clone();
        let ready = Arc::new(Notify::new());
        let ready_wait = ready.clone();

        let base_url = vibevalley_kit::rt::block_on(async move {
            let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
            let addr = listener.local_addr().unwrap();
            let base = format!("http://{addr}");
            let base_for_status = base.clone();
            let updates_cancel = token.clone();

            let app = Router::new()
                .route(
                    "/ilink/bot/get_bot_qrcode",
                    post(|| async move {
                        vibevalley_kit::web::Json(json!({
                            "qrcode": "qr-dual-db",
                            "qrcode_img_content": "https://example.com/qr-dual-db"
                        }))
                    }),
                )
                .route(
                    "/ilink/bot/get_qrcode_status",
                    get(move |_q: Query<std::collections::HashMap<String, String>>| {
                        let base = base_for_status.clone();
                        async move {
                            vibevalley_kit::web::Json(json!({
                                "status": "confirmed",
                                "bot_token": "wx-dual-tok",
                                "ilink_bot_id": "wx-bot-dual",
                                "baseurl": base,
                                "ilink_user_id": "wx-user-dual"
                            }))
                        }
                    }),
                )
                .route(
                    "/ilink/bot/getupdates",
                    post(move || {
                        let c = updates_cancel.clone();
                        async move {
                            tokio::select! {
                                _ = c.cancelled() => {},
                                _ = vibevalley_kit::task::sleep(Duration::from_millis(50)) => {},
                            }
                            vibevalley_kit::web::Json(json!({
                                "ret": 0,
                                "msgs": [],
                                "get_updates_buf": "wx-cur-1"
                            }))
                        }
                    }),
                );

            let shutdown = token.cancelled_owned();
            vibevalley_kit::rt::spawn(async move {
                ready_wait.notify_one();
                let _ = vibevalley_kit::web::serve(listener, app).with_graceful_shutdown(shutdown).await;
            });
            ready.notified().await;
            base
        });

        Self {
            base_url,
            _guard: cancel.drop_guard(),
        }
    }
}

fn start_server(home: &Path, database_url: Option<String>, weixin_url: &str) -> vibevalley_server::App {
    let mut registry = vibevalley_oar::Registry::new();
    registry.register(Arc::new(vibevalley_oar::scripted::ScriptedRuntime::demo()));
    let vendors = Vendors {
        weixin: weixin_url.to_string(),
        ..Vendors::default()
    };

    vibevalley_kit::rt::block_on(vibevalley_server::app::create_app_with_overrides(
        vibevalley_server::Config {
            version: "0.1.0-dual-db-test".into(),
            debug_enabled: false,
            database_url,
            ..vibevalley_server::Config::for_test(home)
        },
        vibevalley_server::app::TestOverrides::new()
            .with_registry(Arc::new(registry))
            .with_connector(ConnectorOptions {
                vendors,
                moment: Duration::from_secs(2),
                ..ConnectorOptions::default()
            }),
    ))
    .unwrap()
}

fn ok(started: &vibevalley_server::App, op: &str, payload: Value) -> Value {
    let env = vibevalley_kit::rt::block_on(started.router().call_as(Caller::User, op, payload));
    assert_eq!(env.biz_code, 0, "{op} failed (biz={}): {}", env.biz_code, env.message);
    env.data.unwrap_or(Value::Null)
}

fn run_full_stack_e2e(home: &Path, database_url: Option<String>) {
    let wx = MockWeixin::start();
    let ws_dir = home.join("workspace");
    std::fs::create_dir_all(&ws_dir).unwrap();

    let started = start_server(home, database_url.clone(), &wx.base_url);

    // Install a scripted agent profile for memory / session exercises.
    let mut reviewer = vibevalley_kit::rt::block_on(started.test_internals().agent.profile.store.install_template("reviewer")).unwrap();
    reviewer.runtime = "scripted".into();
    let reviewer = vibevalley_kit::rt::block_on(started.test_internals().agent.profile.store.save(reviewer)).unwrap();

    // 1. work/issue
    let created_issue = ok(
        &started,
        "issue.create",
        json!({ "title": "Dual DB Issue", "description": "Persist across backends" }),
    );
    let issue_id = created_issue["id"].as_str().unwrap().to_string();
    ok(&started, "issue.update", json!({ "id": issue_id, "priority": "high" }));

    // 2. work/session
    let ws_session = ok(
        &started,
        "session.openWorkspace",
        json!({
            "runtime": "scripted",
            "cwd": ws_dir,
            "title": "Dual Workspace",
        }),
    );
    let session_id = ws_session["id"].as_str().unwrap().to_string();
    let session_got = ok(&started, "session.get", json!({ "id": session_id }));
    assert_eq!(session_got["id"], session_id);
    assert_eq!(session_got["runtime"], "scripted");
    ok(&started, "session.send", json!({ "id": session_id, "text": "hello dual db session" }));

    // 3. work/cron
    let cron_created = ok(
        &started,
        "cron.create",
        json!({ "name": "daily-check", "text": "check dual db", "when": { "kind": "once", "at": 4_102_444_800_000_i64 } }),
    );
    let cron_id = cron_created["id"].as_str().unwrap().to_string();
    ok(&started, "cron.update", json!({ "id": cron_id, "enabled": false }));

    // 4. work/pull
    let pull_rec = vibevalley_kit::rt::block_on(started.test_internals().pull.upsert(UpsertPullInput {
        platform: PublishPlatform::Github,
        repo: "acme/dual".into(),
        number: 88,
        url: "https://github.com/acme/dual/pull/88".into(),
        branch: "feat/dual-db".into(),
        base: "main".into(),
        state: PullRequestState::Open,
        issue_id: Some(issue_id.clone()),
        at: now_ms(),
    }))
    .unwrap();
    vibevalley_kit::rt::block_on(
        started
            .test_internals()
            .pull
            .keep_event(&pull_rec.id, "ev-dual-1", Some("round-1"), Some(1)),
    )
    .unwrap();

    // 5. collab/channel + system_code suppression
    let eng_channel = ok(&started, "channel.create", json!({ "name": "dual-eng", "description": "Dual DB channel" }));
    let eng_id = eng_channel.as_str().unwrap().to_string();

    vibevalley_kit::rt::block_on(started.test_internals().channel.notice(Noticing {
        channel: eng_id.clone(),
        text: "Welcome to dual-eng".into(),
        code: "dual_welcome".into(),
        send_key: "dual-welcome-1".into(),
        until_user_speaks: true,
    }));
    vibevalley_kit::rt::block_on(started.test_internals().channel.notice(Noticing {
        channel: eng_id.clone(),
        text: "Welcome to dual-eng".into(),
        code: "dual_welcome".into(),
        send_key: "dual-welcome-2".into(),
        until_user_speaks: true,
    }));
    let notices = ok(&started, "channel.message.list", json!({ "id": eng_id }));
    let welcome_count = notices.as_array().unwrap().iter().filter(|m| m["text"] == "Welcome to dual-eng").count();
    assert_eq!(welcome_count, 1, "repeat system_code notice must be suppressed before user speaks");

    // 6. content/attachment
    let png_bytes = b"\x89PNG\r\n\x1a\ndual-db-png";
    let att = ok(
        &started,
        "attachment.create",
        json!({
            "name": "dual.png",
            "type": "image/png",
            "data": base64::engine::general_purpose::STANDARD.encode(png_bytes),
        }),
    );
    let att_id = att["id"].as_str().unwrap().to_string();

    ok(
        &started,
        "channel.message.send",
        json!({ "id": eng_id, "text": "hello from dual db", "attachments": [att_id], "sendKey": "dual-msg-1" }),
    );
    let msg_list = ok(&started, "channel.message.list", json!({ "id": eng_id }));
    let msg_id = msg_list.as_array().unwrap().iter().find(|m| m["text"] == "hello from dual db").unwrap()["id"]
        .as_str()
        .unwrap()
        .to_string();
    ok(&started, "channel.pin.set", json!({ "id": msg_id, "on": true }));

    // 7. collab/connector (Weixin mock login + channel binding)
    let wx_login = ok(&started, "connector.login", json!({ "id": "weixin" }));
    assert!(
        matches!(wx_login["state"].as_str(), Some("waiting" | "connected")),
        "unexpected weixin login state: {wx_login}"
    );
    let deadline = std::time::Instant::now() + Duration::from_secs(5);
    loop {
        vibevalley_kit::rt::block_on(started.ctx().feed.flush());
        let collab: vibevalley_protocol::CollabSlice = serde_json::from_str(&started.ctx().feed.snapshot_json(SliceKind::Collab)).unwrap();
        if collab.connectors.iter().any(|c| c.id.as_str() == "weixin" && c.state.as_str() == "connected") {
            break;
        }
        assert!(
            std::time::Instant::now() < deadline,
            "connector weixin did not reach connected: {:?}",
            collab.connectors
        );
        vibevalley_kit::rt::block_on(async { vibevalley_kit::task::sleep(Duration::from_millis(25)).await });
    }
    ok(&started, "connector.channel.set", json!({ "id": "weixin", "channel": "#dual-eng" }));

    // 8. content/library
    let lib_item = ok(&started, "library.item.add", json!({ "attachment": att_id }));
    assert_eq!(lib_item["attachment"]["id"], att_id);

    // 9. content/media
    let media_bytes = b"\x89PNG\r\n\x1a\nmedia-input";
    let media_created = ok(
        &started,
        "media.input.create",
        json!({ "kind": "image", "mime": "image/png", "name": "in.png", "size": media_bytes.len() }),
    );
    let media_id = media_created["id"].as_str().unwrap().to_string();
    vibevalley_kit::rt::block_on(
        started
            .test_internals()
            .storage
            .media_input
            .upload(&media_id, Box::new(std::io::Cursor::new(media_bytes.to_vec()))),
    )
    .unwrap();
    let media_listed = ok(&started, "media.input.list", Value::Null);
    assert!(media_listed.as_array().unwrap().iter().any(|m| m["id"] == media_id && m["phase"] == "ready"));

    // 10. note (doc + canvas directory files)
    let md_note = ok(
        &started,
        "note.create",
        json!({
            "title": "Dual Markdown",
            "noteType": "doc",
            "content": "{\"version\":1,\"blocks\":[{\"id\":\"b1\",\"type\":\"heading\",\"level\":1,\"text\":\"Dual DB\"}]}",
            "channel": eng_id
        }),
    );
    let md_note_id = md_note["id"].as_str().unwrap().to_string();

    let store_note = ok(
        &started,
        "note.create",
        json!({ "title": "Dual Store", "noteType": "canvas", "channel": eng_id }),
    );
    let store_note_id = store_note["id"].as_str().unwrap().to_string();
    let written = ok(
        &started,
        "note.file.write",
        json!({
            "id": store_note_id,
            "files": [{ "path": "structure/notes.txt", "content": "persisted" }]
        }),
    );
    assert_eq!(written["seq"], 2);

    // 11. team/memory
    let mem = ok(
        &started,
        "memory.create",
        json!({ "agent": reviewer.id, "text": "dual db persists memory rows cleanly", "repo": "acme/dual" }),
    );
    let mem_id = mem["id"].as_str().unwrap().to_string();
    let mem_found = ok(&started, "memory.search", json!({ "text": "persists memory rows" }));
    assert!(mem_found["found"].as_array().unwrap().iter().any(|m| m["id"] == mem_id));
    let mem_recalled = ok(
        &started,
        "memory.recall",
        json!({ "agent": reviewer.id, "repo": "acme/dual", "text": "dual db memory" }),
    );
    assert!(!mem_recalled["lines"].as_array().unwrap().is_empty());

    // 12. infra/remote (enable, pair.create, pair.exchange, whoami)
    let remote_enabled = ok(&started, "remote.enable", json!({ "bindAddr": "127.0.0.1", "port": 0 }));
    let remote_url = remote_enabled["url"].as_str().unwrap().to_string();
    let pair = ok(&started, "remote.pair.create", json!({}));
    let pair_code = pair["code"].as_str().unwrap().to_string();

    let client = vibevalley_kit::http::Client::builder()
        .no_proxy()
        .timeout(Duration::from_secs(5))
        .build()
        .unwrap();
    let exchanged: Value = vibevalley_kit::rt::block_on(async {
        client
            .post(format!("{remote_url}/api/v1/remote/pair/exchange"))
            .json(&json!({ "code": pair_code, "deviceName": "DualDB CLI", "platform": "cli" }))
            .send()
            .await
            .unwrap()
            .json()
            .await
            .unwrap()
    });
    assert_eq!(exchanged["bizCode"], 0, "{exchanged}");
    let remote_token = exchanged["data"]["token"].as_str().unwrap().to_string();
    let device_id = exchanged["data"]["device"]["id"].as_str().unwrap().to_string();

    let whoami: Value = vibevalley_kit::rt::block_on(async {
        client
            .post(format!("{remote_url}/api/v1/remote/whoami"))
            .header("authorization", format!("Bearer {remote_token}"))
            .json(&json!({}))
            .send()
            .await
            .unwrap()
            .json()
            .await
            .unwrap()
    });
    assert_eq!(whoami["bizCode"], 0, "{whoami}");
    assert_eq!(whoami["data"]["device"]["id"], device_id);

    // 13. durable store sharing the same Database backend
    let durable = vibevalley_kit::rt::block_on(started.test_internals().service.durable()).unwrap();
    vibevalley_kit::rt::block_on(durable.write(|tx| {
        Box::pin(async move {
            tx.create_conversation("dual-conv", "deepseek-flash").await?;
            tx.append_entry("dual-conv", "pi.user", &json!({ "msg": "dual-db" })).await?;
            tx.put_document("dual", "e2e", "state", &json!({ "ok": true })).await?;
            Ok(())
        })
    }))
    .unwrap();
    drop(durable);

    // 14. Batch 2: composite-PK read cursor, DM without peer_id, and pre-hire primary thread words -> hire ingestion
    ok(&started, "channel.markRead", json!({ "id": eng_id, "number": 2 }));
    let dm_id = ok(&started, "channel.direct.create", json!({ "agent": reviewer.id }))
        .as_str()
        .unwrap()
        .to_string();
    ok(
        &started,
        "channel.message.send",
        json!({ "id": dm_id, "text": "dm across dual db", "sendKey": "dual-dm-1" }),
    );
    let pre_issue = ok(
        &started,
        "issue.create",
        json!({ "title": "Pre-hire Dual Issue", "description": "Verify primary thread pre-hire queue", "agent": reviewer.id }),
    );
    let pre_id = pre_issue["id"].as_str().unwrap().to_string();
    ok(
        &started,
        "issue.comment.create",
        json!({ "id": pre_id, "text": "pre-hire dual-db note", "sendKey": "dual-pre-1" }),
    );
    ok(&started, "issue.status.update", json!({ "id": pre_id, "status": "todo" }));
    vibevalley_kit::rt::block_on(async {
        let pre_deadline = tokio::time::Instant::now() + Duration::from_secs(5);
        loop {
            let env = started.router().call_as(Caller::User, "issue.run.list", json!({ "id": pre_id })).await;
            assert_eq!(env.biz_code, 0, "issue.run.list failed: {}", env.message);
            let has_run = env.data.as_ref().and_then(|d| d.as_array()).is_some_and(|runs| !runs.is_empty());
            if has_run || tokio::time::Instant::now() >= pre_deadline {
                break;
            }
            vibevalley_kit::task::sleep(Duration::from_millis(50)).await;
        }
    });

    // 15. Batch 4: canonical entity_link across reopen (related, projects, discusses, agent discovery, parsed mentions)
    let issue_number = created_issue["number"].as_i64().unwrap();
    let peer_issue = ok(&started, "issue.create", json!({ "title": "Dual DB Peer Issue", "repo": "acme/dual" }));
    let peer_id = peer_issue["id"].as_str().unwrap().to_string();
    ok(
        &started,
        "issue.update",
        json!({
            "id": issue_id,
            "repo": "acme/dual",
            "relations": [{ "kind": "related", "issue": peer_id }]
        }),
    );
    ok(
        &started,
        "entity.link.upsert",
        json!({
            "source": { "kind": "issue", "id": issue_id },
            "kind": "in_project",
            "target": { "kind": "project", "id": "acme/extra" }
        }),
    );
    ok(
        &started,
        "entity.link.upsert",
        json!({
            "source": { "kind": "channel", "id": eng_id },
            "kind": "discusses",
            "target": { "kind": "issue", "id": issue_id }
        }),
    );
    let agent_up = vibevalley_kit::rt::block_on(started.router().call_as(
        Caller::Orchestrator,
        "entity.link.upsert",
        json!({
            "source": { "kind": "issue", "id": pre_id },
            "kind": "related",
            "target": { "kind": "issue", "id": issue_id },
            "reason": "Cross-repo dual db link"
        }),
    ));
    assert_eq!(agent_up.biz_code, 0, "agent entity.link.upsert failed: {}", agent_up.message);
    ok(
        &started,
        "channel.message.send",
        json!({
            "id": eng_id,
            "text": format!("Tracking #{issue_number} and [[note:{md_note_id}]]"),
            "sendKey": "dual-mention-1"
        }),
    );

    // Verify slice feed snapshot works before shutdown.
    vibevalley_kit::rt::block_on(started.ctx().feed.flush());
    let board_json = started.ctx().feed.snapshot_json(SliceKind::Board);
    assert!(board_json.contains("Dual DB Issue"));

    // Clean shutdown and reopen to prove full persistence across restart.
    vibevalley_kit::rt::block_on(started.close());

    let reopened = start_server(home, database_url, &wx.base_url);

    let issues = ok(&reopened, "issue.list", json!({}));
    assert!(issues.as_array().unwrap().iter().any(|i| i["id"] == issue_id && i["priority"] == "high"));

    let sessions = ok(&reopened, "session.list", json!({}));
    assert!(sessions.as_array().unwrap().iter().any(|s| s["id"] == session_id && s["runtime"] == "scripted"));

    let crons = ok(&reopened, "cron.list", json!({}));
    assert!(crons.as_array().unwrap().iter().any(|c| c["id"] == cron_id && c["enabled"] == false));

    let pull_reloaded = vibevalley_kit::rt::block_on(reopened.test_internals().pull.find("acme/dual", 88)).expect("pull persisted");
    assert_eq!(pull_reloaded.issue_id.as_deref(), Some(issue_id.as_str()));
    assert_eq!(
        vibevalley_kit::rt::block_on(reopened.test_internals().pull.known_events(&pull_reloaded.id))
            .unwrap()
            .len(),
        1
    );

    let msgs = ok(&reopened, "channel.message.list", json!({ "id": eng_id }));
    assert!(msgs.to_string().contains("hello from dual db"));
    let hello_msg = msgs
        .as_array()
        .unwrap()
        .iter()
        .find(|m| m["text"] == "hello from dual db")
        .expect("hello message persisted");
    assert!(hello_msg["from"].as_str().is_some(), "inline sender id persisted: {hello_msg}");
    assert!(
        !hello_msg["name"].as_str().unwrap_or_default().is_empty(),
        "inline sender name persisted: {hello_msg}"
    );
    let pins = ok(&reopened, "channel.pin.list", json!({ "id": eng_id }));
    assert!(pins.as_array().unwrap().iter().any(|p| p["id"] == msg_id));

    let dm_reopened = ok(&reopened, "channel.direct.create", json!({ "agent": reviewer.id }))
        .as_str()
        .unwrap()
        .to_string();
    assert_eq!(dm_reopened, dm_id);
    let dm_msgs = ok(&reopened, "channel.message.list", json!({ "id": dm_id }));
    assert!(dm_msgs.to_string().contains("dm across dual db"));

    assert!(
        ok(&reopened, "issue.conversation.get", json!({ "id": pre_id })).is_null(),
        "standalone comments must not materialize a hidden issue thread channel"
    );
    let pre_comments = ok(&reopened, "issue.comment.list", json!({ "id": pre_id }));
    assert!(pre_comments.to_string().contains("pre-hire dual-db note"), "{pre_comments}");
    let pre_runs = ok(&reopened, "issue.run.list", json!({ "id": pre_id }));
    assert!(
        !pre_runs.as_array().unwrap().is_empty(),
        "hired session runs must resolve via issue executions after reopen"
    );

    vibevalley_kit::rt::block_on(reopened.ctx().feed.flush());
    let collab: vibevalley_protocol::CollabSlice = serde_json::from_str(&reopened.ctx().feed.snapshot_json(SliceKind::Collab)).unwrap();
    assert!(
        collab
            .connectors
            .iter()
            .any(|c| c.id.as_str() == "weixin" && c.channel.as_deref() == Some("dual-eng"))
    );

    let lib_items = ok(&reopened, "library.item.list", json!({}));
    assert!(lib_items.as_array().unwrap().iter().any(|i| i["attachment"]["id"] == att_id));

    let media_listed = ok(&reopened, "media.input.list", json!({}));
    assert!(media_listed.as_array().unwrap().iter().any(|m| m["id"] == media_id && m["phase"] == "ready"));

    let md_got = ok(&reopened, "note.get", json!({ "id": md_note_id }));
    assert_eq!(md_got["title"], "Dual Markdown");
    let files = ok(&reopened, "note.file.list", json!({ "id": store_note_id, "prefix": "structure/" }));
    assert!(files["files"].as_array().unwrap().iter().any(|f| f["path"] == "structure/notes.txt"));
    let file_got = ok(&reopened, "note.file.get", json!({ "id": store_note_id, "path": "structure/notes.txt" }));
    assert_eq!(file_got["content"], "persisted");

    let mems = ok(&reopened, "memory.list", json!({ "agent": reviewer.id }));
    assert!(mems["memories"].as_array().unwrap().iter().any(|m| m["id"] == mem_id));

    let remote_status = ok(&reopened, "remote.status", json!({}));
    assert!(
        remote_status["devices"]
            .as_array()
            .unwrap()
            .iter()
            .any(|d| d["id"] == device_id && d["name"] == "DualDB CLI")
    );

    let issue_links = ok(&reopened, "entity.link.list", json!({ "entityKind": "issue", "entityId": issue_id }));
    let backlinks = issue_links["backlinks"].as_array().unwrap();
    let outgoing = issue_links["outgoing"].as_array().unwrap();
    assert!(
        backlinks
            .iter()
            .any(|l| l["kind"] == "discusses" && l["sourceKind"] == "channel" && l["sourceId"] == eng_id),
        "discusses link must persist across reopen: {issue_links}"
    );
    assert!(
        outgoing
            .iter()
            .chain(backlinks.iter())
            .any(|l| l["kind"] == "related" && l["origin"] == "agent" && l["reason"] == "Cross-repo dual db link"),
        "agent discovery link + reason must persist: {issue_links}"
    );
    assert!(
        backlinks
            .iter()
            .any(|l| l["kind"] == "mentions" && l["origin"] == "parsed" && l["sourceKind"] == "message"),
        "parsed message mention must persist: {issue_links}"
    );
    let reopened_primary = issues.as_array().unwrap().iter().find(|i| i["id"] == issue_id).unwrap();
    let reopened_peer = issues.as_array().unwrap().iter().find(|i| i["id"] == peer_id).unwrap();
    let projects: Vec<&str> = reopened_primary["projects"].as_array().unwrap().iter().filter_map(|v| v.as_str()).collect();
    assert_eq!(projects, vec!["acme/dual", "acme/extra"]);
    assert!(
        reopened_peer["relations"]
            .as_array()
            .unwrap()
            .iter()
            .any(|r| r["kind"] == "related" && r["issue"] == issue_id),
        "canonical single-row related must hydrate both peers: {reopened_peer}"
    );

    let durable2 = vibevalley_kit::rt::block_on(reopened.test_internals().service.durable()).unwrap();
    let doc = vibevalley_kit::rt::block_on(durable2.read(|rd| Box::pin(rd.document("dual", "e2e", "state"))))
        .unwrap()
        .unwrap();
    assert_eq!(doc.state, json!({ "ok": true }));
    let entries2 = vibevalley_kit::rt::block_on(durable2.read(|rd| Box::pin(rd.entries("dual-conv", 0)))).unwrap();
    assert_eq!(entries2.len(), 1);
    drop(durable2);

    vibevalley_kit::rt::block_on(reopened.close());
}

#[test]
fn full_stack_server_persists_all_domains_on_sqlite() {
    let dir = tempfile::tempdir().unwrap();
    run_full_stack_e2e(dir.path(), None);
}

#[test]
fn full_stack_server_persists_all_domains_on_postgres() {
    let Some(pg) = EphemeralPostgres::start() else {
        eprintln!("skipping full_stack_server_persists_all_domains_on_postgres: initdb/pg_ctl not found");
        return;
    };
    pg.create_database("vibevalley_e2e_dual_db");
    let dir = tempfile::tempdir().unwrap();
    run_full_stack_e2e(dir.path(), Some(pg.db_url("vibevalley_e2e_dual_db")));
}
