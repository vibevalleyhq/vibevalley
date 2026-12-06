//! The whole server from `start`: repos by name, and an issue on one.

use crate::support::RouterTestExt as _;
use std::sync::Arc;

use serde_json::json;
use vibevalley_protocol::Caller;

#[test]
fn a_repo_is_made_by_name_and_an_issue_names_it() {
    v_core::testing::async_test(async {
        vibevalley_core::i18n::set_locale("zh");
        let dir = tempfile::tempdir().unwrap();
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
        let app = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config {
                link_previews: true,
                orchestrator_listens: true,
                ..vibevalley_server::Config::for_test(dir.path())
            },
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();
        let router = app.router().clone();
        let call = |op: &str, p| router.call_as_sync(Caller::User, op, p);

        assert!(
            !call("repo.validate", json!({ "name": "bad name" })).data.unwrap()["problem"]
                .as_str()
                .unwrap()
                .is_empty()
        );
        let made = call("repo.create", json!({ "name": "farm" }));
        let summary = made.data.expect("repo.create answers");
        assert_eq!((summary["name"].as_str(), summary["git"].as_bool()), (Some("farm"), Some(true)));
        let again = call("repo.create", json!({ "name": "farm" }));
        assert_eq!(again.biz_code, vibevalley_protocol::BizCode::RepoRefused.code());
        let list = call("repo.list", json!(null)).data.unwrap();
        assert_eq!(list.as_array().unwrap().len(), 1);
        let activity = call("repo.activity.get", json!({ "id": "farm" })).data.unwrap();
        assert_eq!(activity["total"], 1);
        assert_eq!(
            call("repo.activity.get", json!({ "id": "nope" })).biz_code,
            vibevalley_protocol::BizCode::RepoNotFound.code()
        );

        let issue = call("issue.create", json!({ "title": "say hello", "repo": "farm" }));
        let issue = issue.data.unwrap_or_else(|| panic!("{}", issue.message));
        assert_eq!(issue["repo"], "farm");

        // An issue's agent is a profile: a name becomes its id, and the session
        // runs on the profile's runtime.
        let unassigned = issue["id"].as_str().unwrap().to_string();
        // regression: with no agent, todo is a plain lane move, not a refused start.
        let tracked = call("issue.status.previewUpdate", json!({ "id": unassigned, "status": "todo" }));
        assert_eq!(tracked.biz_code, 0, "{}", tracked.message);
        let mut helper = (app.test_internals().agent.profile.store.install_template("reviewer")).await.unwrap();
        helper.runtime = "scripted".into();
        helper.name = "小帮手".into();
        let helper = (app.test_internals().agent.profile.store.save(helper)).await.unwrap();
        let assigned = call("issue.create", json!({ "title": "say hi", "repo": "farm", "agent": "小帮手" }));
        let assigned = assigned.data.unwrap_or_else(|| panic!("{}", assigned.message));
        assert_eq!(assigned["assignments"][0]["agent"], helper.id.as_str());
        let id = assigned["id"].as_str().unwrap().to_string();
        let preview = call("issue.status.previewUpdate", json!({ "id": id, "status": "todo" }));
        let does = preview.data.unwrap_or_else(|| panic!("{}", preview.message));
        assert!(does["does"][0].as_str().unwrap().contains("小帮手"), "{does}");
        let sent = call("issue.status.update", json!({ "id": id, "status": "todo" }));
        assert!(sent.data.is_some(), "{}", sent.message);
        let issue = (app.test_internals().board.issue(&id)).await.unwrap().unwrap();
        let session = crate::support::board_sessions(app.test_internals().board)
            .into_iter()
            .find(|s| Some(&s.id) == issue.latest_session_id())
            .unwrap();
        assert_eq!((session.profile.as_deref(), session.runtime.as_str()), (Some(helper.id.as_str()), "scripted"));
        assert!(session.name.starts_with("小帮手"), "{}", session.name);
        // The user looking at a live session's changes is a `reviewed` entry, once per session.
        let diff = crate::support::wait_until_transition(app.ctx(), std::time::Duration::from_secs(10), "issue.diff.get ready", || {
            let diff = call("issue.diff.get", json!({ "id": id }));
            diff.data.is_some().then_some(diff)
        });
        assert!(diff.data.is_some(), "{}", diff.message);
        let reviewed = crate::support::wait_until_transition(app.ctx(), std::time::Duration::from_secs(5), "reviewed ledger entry written", || {
            let ledger = std::fs::read_to_string(dir.path().join("ledger.jsonl")).unwrap_or_default();
            ledger.lines().find(|l| l.contains("\"reviewed\"")).map(str::to_owned)
        });
        assert!(reviewed.contains(session.id.as_str()), "{reviewed}");
        std::fs::write(dir.path().join("repos/farm/Cargo.toml"), "[package]\nname = \"farm\"\n").unwrap();
        let templates = call("repo.template.list", json!({ "id": "farm" }));
        let templates = templates.data.unwrap_or_else(|| panic!("{}", templates.message));
        assert_eq!(templates["stack"]["test"], "cargo test");
        assert_eq!(templates["recent"], json!(["say hi"]));
        let kinds = templates["kinds"].as_array().unwrap();
        assert!(!kinds.is_empty());
        let texts: Vec<&str> = kinds
            .iter()
            .flat_map(|k| k["templates"].as_array().unwrap())
            .map(|t| t["done"].as_str().unwrap())
            .collect();
        assert!(texts.iter().any(|d| d.contains("`cargo test`")), "{texts:?}");
        assert!(texts.iter().all(|d| !d.contains("{test}")));
        assert_eq!(
            call("repo.template.list", json!({ "id": "nope" })).biz_code,
            vibevalley_protocol::BizCode::RepoNotFound.code()
        );
        app.close().await;
    });
}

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

#[test]
fn sent_issue_hands_over_to_another_profile_and_split_renames_parent() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
        let app = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config::for_test(dir.path()),
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();
        let call = |op: &str, p| app.router().call_as_sync(Caller::User, op, p);

        let repo = call("repo.create", json!({ "name": "handover-repo" }));
        assert_eq!(repo.biz_code, 0, "{}", repo.message);

        let mut alpha = (app.test_internals().agent.profile.store.install_template("reviewer")).await.unwrap();
        alpha.runtime = "scripted".into();
        alpha.name = "Alpha".into();
        let alpha = (app.test_internals().agent.profile.store.save(alpha)).await.unwrap();

        let mut beta = (app.test_internals().agent.profile.store.install_template("reviewer")).await.unwrap();
        beta.runtime = "scripted".into();
        beta.name = "Beta".into();
        let beta = (app.test_internals().agent.profile.store.save(beta)).await.unwrap();

        let created = call("issue.create", json!({ "title": "first title", "repo": "handover-repo", "agent": "Alpha" }))
            .data
            .unwrap();
        let id = created["id"].as_str().unwrap().to_string();

        let split_out = call(
            "issue.split",
            json!({
                "id": id,
                "title": "renamed parent",
                "tasks": [{ "id": "part-a", "brief": "do part a" }]
            }),
        );
        assert_eq!(split_out.biz_code, 0, "{}", split_out.message);
        assert_eq!(call("issue.get", json!({ "id": id })).data.unwrap()["title"], "renamed parent");

        let work = call("issue.create", json!({ "title": "handover work", "repo": "handover-repo", "agent": "Alpha" }))
            .data
            .unwrap();
        let work_id = work["id"].as_str().unwrap().to_string();
        assert_eq!(call("issue.status.update", json!({ "id": work_id, "status": "todo" })).biz_code, 0);

        crate::support::wait_until_transition(app.ctx(), std::time::Duration::from_secs(10), "issue InReview", || {
            crate::support::board_issue(app.test_internals().board, &work_id).filter(|i| i.status == vibevalley_protocol::IssueStatus::InReview)
        });
        assert_eq!(
            crate::support::board_issue(app.test_internals().board, &work_id).unwrap().status,
            vibevalley_protocol::IssueStatus::InReview
        );

        let handed = call(
            "issue.status.update",
            json!({ "id": work_id, "status": "todo", "agent": "Beta", "text": "Finish polishing" }),
        );
        assert_eq!(handed.biz_code, 0, "{}", handed.message);

        let updated = crate::support::board_issue(app.test_internals().board, &work_id).unwrap();
        assert_eq!(updated.assignments.len(), 2);
        assert_eq!(updated.assignments[0].agent, alpha.id);
        assert!(updated.assignments[0].ended_at.is_some());
        assert_eq!(updated.assignments[1].agent, beta.id);
        assert!(updated.assignments[1].ended_at.is_none());

        crate::support::wait_until_transition(app.ctx(), std::time::Duration::from_secs(10), "handover issue InReview", || {
            crate::support::board_issue(app.test_internals().board, &work_id).filter(|i| i.status == vibevalley_protocol::IssueStatus::InReview)
        });
        app.close().await;
    });
}

#[test]
fn external_local_repo_mounts_runs_issue_in_worktree_and_unmounts_safely() {
    v_core::testing::async_test(async {
        vibevalley_core::i18n::set_locale("en");
        let dir = tempfile::tempdir().unwrap();
        let ext_root = tempfile::tempdir().unwrap();
        let ext_repo = ext_root.path().join("external-service");
        std::fs::create_dir_all(&ext_repo).unwrap();
        std::fs::write(ext_repo.join("Cargo.toml"), "[package]\nname = \"external-service\"\n").unwrap();
        assert!(
            std::process::Command::new("git")
                .args(["init", "-q"])
                .current_dir(&ext_repo)
                .status()
                .unwrap()
                .success()
        );
        assert!(
            std::process::Command::new("git")
                .args(["-c", "user.name=tester", "-c", "user.email=tester@example.com", "add", "-A"])
                .current_dir(&ext_repo)
                .status()
                .unwrap()
                .success()
        );
        assert!(
            std::process::Command::new("git")
                .args(["-c", "user.name=tester", "-c", "user.email=tester@example.com", "commit", "-q", "-m", "initial"])
                .current_dir(&ext_repo)
                .status()
                .unwrap()
                .success()
        );

        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
        let app = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config {
                link_previews: true,
                orchestrator_listens: true,
                ..vibevalley_server::Config::for_test(dir.path())
            },
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();
        let router = app.router().clone();
        let call = |op: &str, p| router.call_as_sync(Caller::User, op, p);

        let mounted = call("repo.mount", json!({ "path": ext_repo.display().to_string() }));
        let summary = mounted.data.unwrap_or_else(|| panic!("{}", mounted.message));
        assert_eq!(summary["name"], "external-service");
        assert_eq!(summary["external"], true);
        assert_eq!(summary["git"], true);

        let listed = call("repo.list", json!(null)).data.unwrap();
        assert!(
            listed
                .as_array()
                .unwrap()
                .iter()
                .any(|r| r["name"] == "external-service" && r["external"] == true)
        );

        let activity = call("repo.activity.get", json!({ "id": "external-service" })).data.unwrap();
        assert_eq!(activity["total"], 1);

        let mut helper = (app.test_internals().agent.profile.store.install_template("reviewer")).await.unwrap();
        helper.runtime = "scripted".into();
        helper.name = "Helper".into();
        let _helper = (app.test_internals().agent.profile.store.save(helper)).await.unwrap();

        let created = call(
            "issue.create",
            json!({ "title": "ship external change", "repo": "external-service", "agent": "Helper" }),
        );
        let issue = created.data.unwrap_or_else(|| panic!("{}", created.message));
        let id = issue["id"].as_str().unwrap().to_string();

        let started = call("issue.status.update", json!({ "id": id, "status": "todo" }));
        assert_eq!(started.biz_code, 0, "{}", started.message);

        let finished = crate::support::wait_until_transition(app.ctx(), std::time::Duration::from_secs(10), "external issue InReview", || {
            crate::support::board_issue(app.test_internals().board, &id).filter(|i| i.status == vibevalley_protocol::IssueStatus::InReview)
        });
        assert_eq!(finished.status, vibevalley_protocol::IssueStatus::InReview);

        let unmounted = call("repo.unmount", json!({ "id": "external-service" }));
        assert_eq!(unmounted.biz_code, 0, "{}", unmounted.message);
        assert!(ext_repo.exists(), "unmounting must never delete user external folder");

        app.close().await;
    });
}
