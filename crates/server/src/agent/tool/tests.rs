use std::sync::Arc;

use serde::Deserialize;
use serde_json::json;
use v_oar::Registry;
use v_oar::scripted::ScriptedRuntime;
use vibevalley_protocol::{
    ActorKind, Agent, AgentRole, Build, CronRequest, CronWhen, CronWhenEvery, CronWhenOnce, ExecutionPolicy, Head, Look, MandateStrength, PersonaMode, Session,
    SessionController, Toolset,
};

use super::dispatch::parse_args;
use super::shared::{IssueFields, RequiredIdArgs};
use super::toolset::{Role, allows, can_role, toolset_of};
use super::{Route, RouteSource, Who, helper, orchestrator, unrun};
use crate::Config;

#[test]
fn lenient_ids_accept_strings_and_integers_across_shared_args() {
    let single: RequiredIdArgs = serde_json::from_value(json!({ "id": 343 })).unwrap();
    assert_eq!(single.id, "343");
    let fields: IssueFields = serde_json::from_value(json!({ "parent": 42, "blockedBy": [7, "#8", "iss_9"] })).unwrap();
    assert_eq!(fields.parent.as_deref(), Some("42"));
    assert_eq!(fields.blocked_by.unwrap(), vec!["7", "#8", "iss_9"]);
}

#[test]
fn every_listed_tool_runs() {
    assert!(unrun().is_empty(), "{:?}", unrun());
}

#[test]
fn note_directory_tools_are_listed_with_expected_replay_safety() {
    for tools in [orchestrator(), helper()] {
        for (op, expected_safe) in [
            ("issue.list", true),
            ("issue.get", true),
            ("note.type.list", true),
            ("note.type.read", true),
            ("note.link.list", true),
            ("note.doc.view", true),
            ("note.base.view", true),
            ("note.tree.move", false),
            ("note.doc.appendBlock", false),
            ("note.canvas.allocateFrame", false),
            ("note.canvas.drawFlowchart", false),
            ("note.canvas.addSticky", false),
            ("note.canvas.pinImage", false),
            ("note.base.upsertRow", false),
            ("note.file.list", true),
            ("note.file.get", true),
            ("note.file.write", false),
            ("note.file.delete", false),
            ("note.suggestion.list", true),
            ("note.suggestion.create", false),
        ] {
            let t = tools.iter().find(|t| t.words.op == op).unwrap_or_else(|| panic!("missing {op}"));
            assert_eq!(t.replay_safe(), expected_safe, "replay_safe mismatch for {op}");
        }
    }
    let run_col = orchestrator()
        .into_iter()
        .find(|t| t.words.op == "note.base.runAgentColumn")
        .expect("missing note.base.runAgentColumn");
    assert!(!run_col.replay_safe());
}

#[test]
fn a_models_loose_arguments_read() {
    #[derive(Deserialize, Debug)]
    struct A {
        n: i64,
        on: bool,
        text: Option<String>,
    }
    let schema = json!({ "type": "object", "properties": { "n": { "type": "integer" }, "on": { "type": "boolean" }, "text": { "type": "string" } } });
    let a: A = parse_args(&schema, &json!({ "n": "3", "on": "true", "text": null, "extra": 1 })).unwrap();
    assert_eq!((a.n, a.on, a.text), (3, true, None));
    let refused = parse_args::<A>(&schema, &json!({ "n": "three", "on": true }));
    assert!(refused.unwrap_err().as_str().starts_with("参数不对"));
}

#[test]
fn every_tool_maps_to_a_toolset_and_respects_role_can_narrowing() {
    for t in orchestrator() {
        assert!(toolset_of(&t.words.op).is_some(), "unmapped orchestrator op: {}", t.words.op);
        assert!(can_role(&t.words.op, Role::Orchestrator), "orchestrator denied {}", t.words.op);
    }
    for t in helper() {
        assert!(toolset_of(&t.words.op).is_some(), "unmapped helper op: {}", t.words.op);
        assert!(can_role(&t.words.op, Role::Helper), "helper denied {}", t.words.op);
    }

    let profile = Agent {
        id: "w".into(),
        code: "W-01".into(),
        name: "w".into(),
        role: AgentRole::Worker,
        mode: vibevalley_protocol::AgentExecutionMode::Managed,
        duty: String::new(),
        enabled: true,
        runtime: "scripted".into(),
        machine_id: None,
        model: String::new(),
        effort: String::new(),
        persona: String::new(),
        persona_mode: PersonaMode::Append,
        skills: vec![],
        toolsets: vec![Toolset::Issue],
        mcp_servers: vec![],
        disallowed_tools: vec!["issue_report".into()],
        env: Default::default(),
        workdir: String::new(),
        tags: vec![],
        look: Look {
            species: None,
            outfit: None,
            orchestrator: None,
            build: Build::Biped,
            head: Head::Rounded,
            body: String::new(),
            trim: String::new(),
            hat: String::new(),
            eye: String::new(),
            avatar: None,
        },
        voice: None,
        from: None,
        default_runtime: None,
    };

    assert!(allows(Some(&profile), "issue.list", "issue_list", Role::Helper));
    assert!(!allows(Some(&profile), "issue.report", "issue_report", Role::Helper));
    assert!(!allows(Some(&profile), "memory.search", "memory_search", Role::Helper));
    assert!(!allows(Some(&profile), "issue.create", "issue_create", Role::Helper));
}

#[tokio::test]
async fn four_tier_issue_authorization_hard_gates_enforce_user_patrol_and_cron_rules() {
    let dir = tempfile::tempdir().unwrap();
    let repo_dir = dir.path().join("repos").join("demo");
    std::fs::create_dir_all(&repo_dir).unwrap();
    std::process::Command::new("git").args(["init"]).current_dir(&repo_dir).output().unwrap();
    std::process::Command::new("git")
        .args(["config", "user.email", "t@e.st"])
        .current_dir(&repo_dir)
        .output()
        .unwrap();
    std::process::Command::new("git")
        .args(["config", "user.name", "t"])
        .current_dir(&repo_dir)
        .output()
        .unwrap();
    std::fs::write(repo_dir.join("README.md"), "hi\n").unwrap();
    std::process::Command::new("git")
        .args(["add", "README.md"])
        .current_dir(&repo_dir)
        .output()
        .unwrap();
    std::process::Command::new("git")
        .args(["commit", "-m", "init"])
        .current_dir(&repo_dir)
        .output()
        .unwrap();

    let mut reg = Registry::new();
    reg.register(Arc::new(ScriptedRuntime::demo()));
    let app = crate::app::create_app_with_overrides(Config::for_test(dir.path()), crate::app::TestOverrides::new().with_registry(Arc::new(reg)))
        .await
        .unwrap();
    let tools = app.test_internals().agent.tool.clone();
    let crons = app.test_internals().cron.clone();
    let channel = app.test_internals().channel.default_channel();

    let run_orch = |name: &str, route: Route, args: serde_json::Value| {
        let tools = tools.clone();
        let tool = orchestrator().into_iter().find(|t| t.words.name == name).unwrap();
        async move { tool.run(&tools, &Who::Orchestrator(route), &args).await }
    };

    let patrol_route = Route {
        agent: "orchestrator".into(),
        channel: channel.clone(),
        user: false,
        source: Some(RouteSource::Patrol),
        ..Default::default()
    };
    let user_route = Route {
        agent: "orchestrator".into(),
        channel: channel.clone(),
        user: true,
        source: Some(RouteSource::User),
        ..Default::default()
    };

    // Tier 1: Patrol cannot issue_create(start=true) or draft=true.
    let err = run_orch(
        "issue_create",
        patrol_route.clone(),
        json!({ "title": "Patrol start", "repo": "demo", "start": true }),
    )
    .await
    .unwrap_err();
    assert!(err.as_str().contains("缺少授权"), "{err}");

    // Patrol CAN create a backlog note (start=false), recorded with Inferred mandate.
    let noted = run_orch("issue_create", patrol_route.clone(), json!({ "title": "Patrol backlog note", "repo": "demo" }))
        .await
        .unwrap();
    assert!(noted.contains("在备选里"), "{noted}");
    let inferred_issue = app
        .test_internals()
        .board
        .issues()
        .await
        .unwrap()
        .into_iter()
        .find(|i| i.title == "Patrol backlog note")
        .unwrap();
    assert_eq!(inferred_issue.mandate.strength, MandateStrength::Inferred);

    // Tier 3: Patrol cannot update or move issue status.
    assert!(
        run_orch("issue_update", patrol_route.clone(), json!({ "id": inferred_issue.id, "priority": "high" }))
            .await
            .is_err()
    );
    assert!(
        run_orch(
            "issue_status_update",
            patrol_route.clone(),
            json!({ "id": inferred_issue.id, "status": "todo" })
        )
        .await
        .is_err()
    );

    // Tier 4: Patrol cannot mark done.
    assert!(
        run_orch(
            "issue_status_update",
            patrol_route.clone(),
            json!({ "id": inferred_issue.id, "status": "done" })
        )
        .await
        .is_err()
    );

    // Tier 2: Helper on an Inferred mandate issue cannot issue_split.
    let inferred_helper = Session::new("w-inf", SessionController::IssueBoard, "h", "scripted", ExecutionPolicy::SandboxDir, 1);
    tools
        .ctx
        .service
        .link
        .upsert(&vibevalley_core::CanonicalLink {
            source: vibevalley_protocol::EntityRef::Issue { id: inferred_issue.id.clone() },
            kind: vibevalley_protocol::RelationKind::HelperSession,
            target: vibevalley_protocol::EntityRef::Session {
                id: inferred_helper.id.clone(),
            },
            origin: vibevalley_protocol::LinkOrigin::Explicit,
            reason: None,
            created_by: "system".to_owned(),
            created_at: 1,
        })
        .await
        .unwrap();
    let split_tool = helper().into_iter().find(|t| t.words.name == "issue_split").unwrap();
    let split_err = split_tool
        .run(
            &tools,
            &Who::helper(inferred_helper, crate::agent::runtime::RunMode::Execution),
            &json!({ "tasks": [{ "id": "a", "title": "A", "brief": "do a" }] }),
        )
        .await
        .unwrap_err();
    assert!(split_err.as_str().contains("Inferred Mandate"), "{split_err}");

    // Unapproved agent-created Once lookback cron MUST be denied for start/update/done.
    let lookback_cron = crons
        .add_resolved(
            CronRequest {
                name: "lookback".into(),
                text: "check".into(),
                channel: None,
                agent: None,
                repo: None,
                when: CronWhen::Once(CronWhenOnce { at: app.ctx().now() + 60_000 }),
                tz: None,
            },
            ActorKind::Agent,
            channel.clone(),
            String::new(),
            String::new(),
            None,
        )
        .await
        .unwrap();
    let lookback_route = Route {
        agent: "orchestrator".into(),
        channel: channel.clone(),
        user: false,
        source: Some(RouteSource::Cron),
        cron_id: Some(lookback_cron.id.clone()),
        ..Default::default()
    };
    assert!(
        run_orch(
            "issue_create",
            lookback_route.clone(),
            json!({ "title": "Sneaky cron", "repo": "demo", "start": true })
        )
        .await
        .is_err()
    );
    assert!(
        run_orch("issue_update", lookback_route, json!({ "id": inferred_issue.id, "priority": "low" }))
            .await
            .is_err()
    );

    // User-approved recurring cron permits Tier 1 (create+start) & Tier 3 (update), but still denies Tier 4 (done)!
    let pending_cron = crons
        .add_resolved(
            CronRequest {
                name: "recurring".into(),
                text: "nightly check".into(),
                channel: None,
                agent: None,
                repo: None,
                when: CronWhen::Every(CronWhenEvery { minutes: 30 }),
                tz: None,
            },
            ActorKind::Agent,
            channel.clone(),
            String::new(),
            String::new(),
            None,
        )
        .await
        .unwrap();
    assert!(pending_cron.pending);
    let pending_route = Route {
        agent: "orchestrator".into(),
        channel: channel.clone(),
        user: false,
        source: Some(RouteSource::Cron),
        cron_id: Some(pending_cron.id.clone()),
        ..Default::default()
    };
    // Before approval -> denied.
    assert!(
        run_orch("issue_update", pending_route.clone(), json!({ "id": inferred_issue.id, "priority": "high" }))
            .await
            .is_err()
    );
    // Approve via user `cron.update`.
    crons.update_endpoint(&pending_cron.id, Some(true)).await.unwrap();

    // Now approved cron permits Tier 3 update and Tier 1 create(start=true).
    let updated = run_orch("issue_update", pending_route.clone(), json!({ "id": inferred_issue.id, "priority": "high" }))
        .await
        .unwrap();
    assert!(updated.contains("改好了"), "{updated}");

    // Tier 4 (`done`) STILL rejected on approved cron!
    let done_err = run_orch("issue_status_update", pending_route, json!({ "id": inferred_issue.id, "status": "done" }))
        .await
        .unwrap_err();
    assert!(done_err.as_str().contains("定时回合一律拦截"), "{done_err}");

    // User route succeeds on Tier 4 (`done`) too (for an answer/unstarted issue).
    let ans_res = run_orch("issue_create", user_route.clone(), json!({ "title": "User answer", "deliver": "answer" }))
        .await
        .unwrap();
    assert!(ans_res.contains("记下了"), "{ans_res}");
    let ans_issue = app
        .test_internals()
        .board
        .issues()
        .await
        .unwrap()
        .into_iter()
        .find(|i| i.title == "User answer")
        .unwrap();
    // Helper on ReadOnlyAnswer cannot issue_split even with Explicit mandate.
    let ro_helper = Session::new("w-ro", SessionController::IssueBoard, "h", "scripted", ExecutionPolicy::SandboxDir, 2);
    tools
        .ctx
        .service
        .link
        .upsert(&vibevalley_core::CanonicalLink {
            source: vibevalley_protocol::EntityRef::Issue { id: ans_issue.id.clone() },
            kind: vibevalley_protocol::RelationKind::HelperSession,
            target: vibevalley_protocol::EntityRef::Session { id: ro_helper.id.clone() },
            origin: vibevalley_protocol::LinkOrigin::Explicit,
            reason: None,
            created_by: "system".to_owned(),
            created_at: 2,
        })
        .await
        .unwrap();
    assert!(
        tools
            .call_helper(ro_helper, "issue_split", &json!({ "tasks": [{ "id": "x", "title": "X", "brief": "x" }] }),)
            .await
            .is_err()
    );
    // User can complete (`done`).
    let done_ok = run_orch("issue_status_update", user_route, json!({ "id": ans_issue.id, "status": "done" }))
        .await
        .unwrap();
    assert!(done_ok.contains('#'), "{done_ok}");

    app.close().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn entity_link_governance_and_parsed_preservation() {
    let tmp = tempfile::tempdir().unwrap();
    let mut reg = Registry::new();
    reg.register(Arc::new(ScriptedRuntime::demo()));
    let app = crate::app::create_app_with_overrides(Config::for_test(tmp.path()), crate::app::TestOverrides::new().with_registry(Arc::new(reg)))
        .await
        .unwrap();
    let intern = app.test_internals();
    let tools = intern.agent.tool.clone();
    let board = Arc::clone(intern.board);
    let maker = crate::note::Maker {
        from: "ch_general".into(),
        by: "user:self".into(),
        run: None,
    };
    let i1 = board
        .create(crate::issue::NewIssue {
            title: "First link issue".into(),
            ..Default::default()
        })
        .await
        .unwrap();
    let i2 = board
        .create(crate::issue::NewIssue {
            title: "Second link issue".into(),
            ..Default::default()
        })
        .await
        .unwrap();

    let agent_route = Route {
        agent: "orchestrator".into(),
        channel: "ch_general".into(),
        user: false,
        ..Default::default()
    };
    let orch = Who::Orchestrator(agent_route.clone());
    let create_tool = orchestrator().into_iter().find(|t| t.words.name == "entity_link_create").unwrap();
    let list_tool = orchestrator().into_iter().find(|t| t.words.name == "entity_link_list").unwrap();
    let delete_tool = orchestrator().into_iter().find(|t| t.words.name == "entity_link_delete").unwrap();

    // Rejects empty reason
    let empty_err = create_tool
        .run(
            &tools,
            &orch,
            &json!({
                "sourceKind": "issue",
                "sourceId": i1.id,
                "kind": "related",
                "targetKind": "issue",
                "targetId": i2.id,
                "reason": "   "
            }),
        )
        .await
        .unwrap_err();
    assert!(empty_err.as_str().contains("reason"), "{empty_err}");

    // Rejects hard blocker names
    let blocker_err = create_tool
        .run(
            &tools,
            &orch,
            &json!({
                "sourceKind": "issue",
                "sourceId": i1.id,
                "kind": "blocked_by",
                "targetKind": "issue",
                "targetId": i2.id,
                "reason": "must reject hard blocker"
            }),
        )
        .await
        .unwrap_err();
    assert!(blocker_err.as_str().contains("blocked_by"), "{blocker_err}");

    // Rejects system primary slot
    let slot_err = create_tool
        .run(
            &tools,
            &orch,
            &json!({
                "sourceKind": "issue",
                "sourceId": i1.id,
                "kind": "primary_thread",
                "targetKind": "channel",
                "targetId": "ch_general",
                "reason": "must reject primary slot"
            }),
        )
        .await
        .unwrap_err();
    assert!(slot_err.as_str().contains("PrimaryThread") || slot_err.as_str().contains("slot"), "{slot_err}");

    // Accepts valid agent discovery with non-empty reason (trimmed & origin = agent)
    let created = create_tool
        .run(
            &tools,
            &orch,
            &json!({
                "sourceKind": "issue",
                "sourceId": i2.id,
                "kind": "related",
                "targetKind": "issue",
                "targetId": i1.id,
                "reason": "  touch same parser  "
            }),
        )
        .await
        .unwrap();
    let created_val: serde_json::Value = serde_json::from_str(&created).unwrap();
    assert_eq!(created_val["origin"], "agent");
    assert_eq!(created_val["reason"], "touch same parser");

    // Note edit (same-tx parsed extraction) preserves existing agent links on the note!
    let note = intern
        .note
        .create(
            &maker,
            &vibevalley_protocol::NoteRequest {
                markdown: None,
                title: "Gov Note".into(),
                note_type: vibevalley_protocol::NoteType::Doc,
                parent_id: None,
                sort_order: None,
                in_tree: Some(true),
                content: Some(format!(
                    "{{\"version\":1,\"blocks\":[{{\"id\":\"b1\",\"type\":\"paragraph\",\"text\":\"Ref #{}\"}}]}}",
                    i1.number
                )),
                files: None,
                announce: None,
                note: None,
                channel: None,
                issue: None,
            },
        )
        .await
        .unwrap();
    create_tool
        .run(
            &tools,
            &orch,
            &json!({
                "sourceKind": "note",
                "sourceId": note.id,
                "kind": "related",
                "targetKind": "issue",
                "targetId": i2.id,
                "reason": "agent spotted second issue"
            }),
        )
        .await
        .unwrap();
    let upd_env = app
        .router()
        .call_as(
            vibevalley_protocol::Caller::User,
            "note.file.write",
            json!({
                "id": note.id,
                "files": [{
                    "path": "structure/doc.json",
                    "content": "{\"version\":1,\"blocks\":[{\"id\":\"b1\",\"type\":\"paragraph\",\"text\":\"No links left\"}]}",
                    "encoding": "utf8"
                }]
            }),
        )
        .await;
    assert_eq!(upd_env.biz_code, 0, "note.file.write failed: {}", upd_env.message);

    let listed: vibevalley_protocol::EntityLinkListResult = serde_json::from_str(
        &list_tool
            .run(&tools, &orch, &json!({ "entityKind": "note", "entityId": note.id }))
            .await
            .unwrap(),
    )
    .unwrap();
    let combined = [listed.outgoing, listed.backlinks].concat();
    assert!(
        combined.iter().all(|l| l.origin != vibevalley_protocol::LinkOrigin::Parsed),
        "parsed links should have been cleared on edit"
    );
    assert!(
        combined
            .iter()
            .any(|l| l.origin == vibevalley_protocol::LinkOrigin::Agent && l.reason.as_deref() == Some("agent spotted second issue")),
        "agent link must survive note edit"
    );

    delete_tool
        .run(
            &tools,
            &orch,
            &json!({
                "source": { "kind": "issue", "id": i1.id },
                "kind": "related",
                "target": { "kind": "issue", "id": i2.id }
            }),
        )
        .await
        .unwrap();

    app.close().await;
}

#[tokio::test]
async fn local_readonly_principal_and_readonly_workspace_session_are_fail_closed() {
    use vibevalley_protocol::SessionPermissionMode;

    // 1. Role::ReadOnly strictly permits only issue.list and issue.get.
    assert!(can_role("issue.list", Role::ReadOnly));
    assert!(can_role("issue.get", Role::ReadOnly));
    for forbidden in [
        "issue.create",
        "issue.update",
        "issue.report",
        "note.create",
        "note.file.write",
        "memory.create",
        "channel.message.send",
    ] {
        assert!(!can_role(forbidden, Role::ReadOnly), "ReadOnly must deny {forbidden}");
    }

    let dir = tempfile::tempdir().unwrap();
    let app = crate::app::create_app(Config::for_test(dir.path())).await.unwrap();
    let tools = app.test_internals().agent.tool.clone();

    // 2. call_readonly_issue_tool uses Who::LocalReadOnly (no Orchestrator spoofing).
    let listed = tools.call_readonly_issue_tool("issue_list", &json!({})).await;
    assert!(listed.is_ok(), "issue_list should succeed: {listed:?}");
    let denied = tools.call_readonly_issue_tool("issue_create", &json!({"title": "nope"})).await;
    assert!(denied.is_err(), "LocalReadOnly must refuse issue_create");

    // 3. ReadOnly User Workspace session cannot list or invoke write MCP tools (#424).
    let ro_workspace = Session::new(
        "ws-ro-1",
        SessionController::User,
        "ReadOnly Workspace",
        "scripted",
        ExecutionPolicy::DirectCwd {
            repo: None,
            permission_mode: SessionPermissionMode::ReadOnly,
        },
        1,
    );
    assert!(super::is_readonly_workspace_session(&ro_workspace));
    let defs = tools.helper_tool_defs(Some(&ro_workspace), Some(crate::agent::runtime::RunMode::Execution));
    assert!(defs.iter().any(|d| d.name == "issue_list"));
    assert!(
        defs.iter().all(|d| super::is_readonly_tool(&d.name)),
        "write tool leaked into ReadOnly workspace defs"
    );

    let write_err = tools
        .call_helper_with_mode(
            ro_workspace.clone(),
            crate::agent::runtime::RunMode::Execution,
            "note_create",
            &json!({"title": "blocked", "noteType": "doc"}),
        )
        .await;
    assert!(write_err.is_err(), "ReadOnly workspace session must be denied note_create");

    let read_ok = tools
        .call_helper_with_mode(ro_workspace, crate::agent::runtime::RunMode::Execution, "issue_list", &json!({}))
        .await;
    assert!(read_ok.is_ok(), "ReadOnly workspace session should be allowed issue_list: {read_ok:?}");

    app.close().await;
}

#[tokio::test]
async fn user_session_execution_can_manage_issues_while_helpers_and_readonly_stay_denied() {
    use crate::agent::runtime::RunMode;
    use vibevalley_protocol::SessionPermissionMode;

    let dir = tempfile::tempdir().unwrap();
    let repo_dir = dir.path().join("repos").join("demo");
    std::fs::create_dir_all(repo_dir.join("sub")).unwrap();
    std::process::Command::new("git").args(["init"]).current_dir(&repo_dir).output().unwrap();
    std::process::Command::new("git")
        .args(["config", "user.email", "t@e.st"])
        .current_dir(&repo_dir)
        .output()
        .unwrap();
    std::process::Command::new("git")
        .args(["config", "user.name", "t"])
        .current_dir(&repo_dir)
        .output()
        .unwrap();
    std::fs::write(repo_dir.join("README.md"), "hi\n").unwrap();
    std::process::Command::new("git")
        .args(["add", "README.md"])
        .current_dir(&repo_dir)
        .output()
        .unwrap();
    std::process::Command::new("git")
        .args(["commit", "-m", "init"])
        .current_dir(&repo_dir)
        .output()
        .unwrap();

    let app = crate::app::create_app(Config::for_test(dir.path())).await.unwrap();
    let tools = app.test_internals().agent.tool.clone();

    // 1. User workspace session in Execution mode exposes and runs all 4 issue management tools.
    let mut ws = Session::new(
        "ws-user-1",
        SessionController::User,
        "Workspace",
        "scripted",
        ExecutionPolicy::DirectCwd {
            repo: Some("demo".into()),
            permission_mode: SessionPermissionMode::AcceptEdits,
        },
        1,
    );
    ws.cwd = Some(repo_dir.join("sub").to_string_lossy().into_owned());

    let ws_defs = tools.helper_tool_defs(Some(&ws), Some(RunMode::Execution));
    for name in ["issue_create", "issue_update", "issue_status_update", "issue_comment_create"] {
        assert!(ws_defs.iter().any(|d| d.name == name), "UserSession missing {name}");
    }

    // Omitting `repo` inherits `demo` from session policy / cwd and records Explicit mandate.
    let created_text = tools
        .call_helper_with_mode(ws.clone(), RunMode::Execution, "issue_create", &json!({ "title": "Workspace authored issue" }))
        .await
        .expect("UserSession must be allowed to create issues");
    assert!(created_text.contains("Workspace authored issue"), "{created_text}");

    let created = app
        .test_internals()
        .board
        .issues()
        .await
        .unwrap()
        .into_iter()
        .find(|i| i.title == "Workspace authored issue")
        .expect("created issue must persist");
    assert_eq!(created.repo.as_deref(), Some("demo"));
    assert_eq!(created.mandate.strength, MandateStrength::Explicit);

    // Update, comment, and status transition (including Done) all succeed for UserSession.
    let updated_text = tools
        .call_helper_with_mode(ws.clone(), RunMode::Execution, "issue_update", &json!({ "id": created.id, "priority": "high" }))
        .await
        .expect("UserSession must be allowed to update issues");
    assert!(updated_text.contains("#"), "{updated_text}");

    let comment_text = tools
        .call_helper_with_mode(
            ws.clone(),
            RunMode::Execution,
            "issue_comment_create",
            &json!({ "id": created.id, "text": "Synced from workspace session" }),
        )
        .await
        .expect("UserSession must be allowed to comment on issues");
    assert!(!comment_text.is_empty());

    let done_text = tools
        .call_helper_with_mode(
            ws.clone(),
            RunMode::Execution,
            "issue_status_update",
            &json!({ "id": created.id, "status": "done" }),
        )
        .await
        .expect("UserSession must be allowed to close issues");
    assert!(done_text.contains(&format!("#{}", created.number)), "{done_text}");

    // Workspace session without explicit policy.repo still inherits repo from subdirectory cwd.
    let mut cwd_only_ws = Session::new(
        "ws-user-cwd",
        SessionController::User,
        "Workspace Cwd",
        "scripted",
        ExecutionPolicy::DirectCwd {
            repo: None,
            permission_mode: SessionPermissionMode::Ask,
        },
        2,
    );
    cwd_only_ws.cwd = Some(repo_dir.join("sub").to_string_lossy().into_owned());
    tools
        .call_helper_with_mode(cwd_only_ws, RunMode::Execution, "issue_create", &json!({ "title": "Cwd inferred repo" }))
        .await
        .unwrap();
    let cwd_issue = app
        .test_internals()
        .board
        .issues()
        .await
        .unwrap()
        .into_iter()
        .find(|i| i.title == "Cwd inferred repo")
        .unwrap();
    assert_eq!(cwd_issue.repo.as_deref(), Some("demo"));

    // 2. Background IssueBoard / Channel helpers and ReadOnly / Drafting modes remain strictly denied.
    let board_helper = Session::new("w-board", SessionController::IssueBoard, "Worker", "scripted", ExecutionPolicy::SandboxDir, 3);
    let channel_helper = Session::new("w-chan", SessionController::Channel, "Chan", "scripted", ExecutionPolicy::SandboxDir, 4);
    let ro_ws = Session::new(
        "ws-ro-2",
        SessionController::User,
        "ReadOnly",
        "scripted",
        ExecutionPolicy::DirectCwd {
            repo: Some("demo".into()),
            permission_mode: SessionPermissionMode::ReadOnly,
        },
        5,
    );

    for (label, sess, mode) in [
        ("IssueBoard helper", board_helper, RunMode::Execution),
        ("Channel helper", channel_helper, RunMode::Execution),
        ("ReadOnly workspace", ro_ws, RunMode::Execution),
        ("Drafting workspace", ws.clone(), RunMode::Drafting),
        ("ReadOnlyReview workspace", ws, RunMode::ReadOnlyReview),
    ] {
        let defs = tools.helper_tool_defs(Some(&sess), Some(mode));
        for forbidden in ["issue_create", "issue_update", "issue_status_update", "issue_comment_create"] {
            assert!(!defs.iter().any(|d| d.name == forbidden), "{label} must not list {forbidden}");
            let res = tools
                .call_helper_with_mode(
                    sess.clone(),
                    mode,
                    forbidden,
                    &json!({ "id": created.id, "title": "blocked", "status": "done", "text": "x" }),
                )
                .await;
            assert!(res.is_err(), "{label} must be denied {forbidden}, got {res:?}");
        }
    }

    app.close().await;
}

#[test]
fn mcp_schemas_omit_redundant_titles_and_parse_errors_include_minimal_example() {
    let tools = orchestrator();
    let issue_create = tools.iter().find(|t| t.words.name == "issue_create").unwrap();
    assert!(
        issue_create.words.parameters.get("title").is_none(),
        "root schema should omit redundant Rust struct title: {}",
        issue_create.words.parameters
    );
    assert!(
        issue_create.words.parameters["properties"].get("title").is_some(),
        "actual 'title' property must be preserved"
    );

    #[derive(Deserialize, Debug)]
    struct StrictArgs {
        #[allow(dead_code)]
        id: String,
        #[allow(dead_code)]
        count: i64,
    }
    let schema = json!({
        "type": "object",
        "required": ["id", "count"],
        "properties": {
            "id": { "type": "string" },
            "count": { "type": "integer" }
        }
    });
    let err = parse_args::<StrictArgs>(&schema, &json!({ "id": "ok", "count": "not-an-int" })).unwrap_err();
    assert!(err.as_str().contains("example:"), "expected actionable example in error: {err}");
    assert!(err.as_str().contains("\"id\""), "{err}");
    assert!(err.as_str().contains("\"count\""), "{err}");
}

#[tokio::test]
async fn regression_user_session_eager_tools_stay_under_15_and_search_fetch_work_markdown_first() {
    use crate::agent::runtime::RunMode;
    use vibevalley_protocol::SessionPermissionMode;

    let dir = tempfile::tempdir().unwrap();
    let app = crate::app::create_app(Config::for_test(dir.path())).await.unwrap();
    let tools = app.test_internals().agent.tool.clone();

    let ws = Session::new(
        "ws-eager-1",
        SessionController::User,
        "Workspace",
        "scripted",
        ExecutionPolicy::DirectCwd {
            repo: None,
            permission_mode: SessionPermissionMode::AcceptEdits,
        },
        1,
    );

    let defs = tools.helper_tool_defs(Some(&ws), Some(RunMode::Execution));
    assert!(
        defs.len() <= 15,
        "UserSession default Eager MCP tool count must be <= 15, got {}: {:?}",
        defs.len(),
        defs.iter().map(|d| d.name.as_str()).collect::<Vec<_>>()
    );
    for required in ["search", "fetch", "issue_create", "note_create"] {
        assert!(defs.iter().any(|d| d.name == required), "UserSession missing {required}");
    }

    let note_raw = tools
        .call_helper_with_mode(
            ws.clone(),
            RunMode::Execution,
            "note_create",
            &json!({ "title": "MCP Architecture Note", "noteType": "doc", "markdown": "# Overview\n\nMarkdown-first works." }),
        )
        .await
        .expect("create doc note");
    let note_val: serde_json::Value = serde_json::from_str(&note_raw).unwrap();
    let note_id = note_val["id"].as_str().unwrap().to_owned();

    let issue_raw = tools
        .call_helper_with_mode(
            ws.clone(),
            RunMode::Execution,
            "issue_create",
            &json!({ "title": "MCP Architecture Issue", "description": "Verify unified search and fetch." }),
        )
        .await
        .expect("create issue");
    assert!(issue_raw.contains("MCP Architecture Issue"), "{issue_raw}");

    let search_raw = tools
        .call_helper_with_mode(ws.clone(), RunMode::Execution, "search", &json!({ "query": "MCP Architecture" }))
        .await
        .expect("unified search");
    let search_val: serde_json::Value = serde_json::from_str(&search_raw).unwrap();
    let hits = search_val["hits"].as_array().unwrap();
    assert!(
        hits.iter().any(|h| h["kind"] == "note" && h["id"] == note_id),
        "search must find note: {search_raw}"
    );
    assert!(hits.iter().any(|h| h["kind"] == "issue"), "search must find issue: {search_raw}");

    let fetched_note_raw = tools
        .call_helper_with_mode(ws.clone(), RunMode::Execution, "fetch", &json!({ "target": note_id }))
        .await
        .expect("fetch doc note");
    let fetched_note: serde_json::Value = serde_json::from_str(&fetched_note_raw).unwrap();
    assert_eq!(fetched_note["kind"], "note");
    let md = fetched_note["markdown"].as_str().unwrap();
    assert!(
        md.contains("Overview") && md.contains("Markdown-first works."),
        "expected Markdown-first projection, got: {md}"
    );

    app.close().await;
}
