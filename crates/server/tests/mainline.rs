use crate::support::RouterTestExt as _;
use std::collections::VecDeque;
use std::path::Path;
use std::process::Command;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use serde_json::{Value, json};
use vibevalley_agent::{ChatRequest, Completion, Delta, FinishReason, Message, ModelClient, Role, ToolCall, Usage};
use vibevalley_kit::core::time::{Clock, ManualClock, SharedClock};
use vibevalley_oar::scripted::{Script, ScriptedRuntime, Step};
use vibevalley_oar::{McpServer, Registry};
use vibevalley_protocol::{BizCode, Caller, IssueStageKind, IssueStatus};
use vibevalley_server::{App, Config};

struct Model(Mutex<VecDeque<Completion>>);

impl ModelClient for Model {
    fn complete<'a>(
        &'a self,
        _: &'a ChatRequest,
        on: &'a mut (dyn FnMut(Delta) + Send),
    ) -> vibevalley_oar::BoxFuture<'a, vibevalley_agent::Result<Completion>> {
        let answer = self.0.lock().unwrap().pop_front().unwrap_or_else(|| answer(None));
        if let Some(text) = &answer.message.content {
            on(Delta::Text(text.clone()));
        }
        Box::pin(async move { Ok(answer) })
    }
}

fn answer(tool: Option<ToolCall>) -> Completion {
    let has_tool = tool.is_some();
    Completion {
        message: Message {
            role: Role::Assistant,
            content: tool.is_none().then(|| "已派出。".into()),
            reasoning: None,
            tool_calls: tool.into_iter().collect(),
            tool_call_id: None,
        },
        finish: if has_tool { FinishReason::ToolCalls } else { FinishReason::Stop },
        usage: Usage {
            input: 1,
            output: 1,
            cache_read: 0,
        },
    }
}

fn git(cwd: &Path, args: &[&str]) -> String {
    let out = Command::new("git").arg("-C").arg(cwd).args(args).output().unwrap();
    assert!(out.status.success(), "git {args:?}: {}", String::from_utf8_lossy(&out.stderr));
    String::from_utf8(out.stdout).unwrap().trim().into()
}

fn call(listener: &vibevalley_server::gateway::http::Listener, op: &str, input: Value) -> Value {
    let envelope: Value = vibevalley_kit::rt::block_on(async {
        vibevalley_kit::http::loopback_client()
            .post(format!("{}/api/v1/{}", listener.url(), op.replace('.', "/")))
            .header("authorization", format!("Bearer {}", listener.local_token().unwrap()))
            .json(&input)
            .send()
            .await
            .unwrap()
            .json()
            .await
            .unwrap()
    });
    assert_eq!(envelope["bizCode"], 0, "{op}: {envelope}");
    envelope["data"].clone()
}

fn until<T>(server: &App, what: &str, read: impl FnMut() -> Option<T>) -> T {
    crate::support::wait_until_settled(Some(server.ctx()), Duration::from_secs(20), what, read)
}

fn app_inputs(home: &Path, model: Arc<Model>, clock: SharedClock) -> (Config, vibevalley_server::app::TestOverrides) {
    let mut registry = Registry::new();
    registry.register(Arc::new(ScriptedRuntime::new("scripted", Script::computed(Arc::new(|ask| {
        let file = format!("round-{}.txt", ask.turn + 1);
        std::fs::write(ask.cwd.join(&file), format!("{}\n", ask.prompt)).map_err(|e| e.to_string())?;
        git(&ask.cwd, &["add", &file]);
        git(&ask.cwd, &["-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", &file]);
        let (url, headers) = ask.mcp_servers.iter().find_map(|m| match m {
            McpServer::Http { name, url, headers } if name == "vibevalley" => Some((url, headers)),
            _ => None,
        }).ok_or("missing MCP door")?;
        let reply: Value = vibevalley_kit::rt::block_on(async {
            let mut request = vibevalley_kit::http::loopback_client().post(url);
            for (name, value) in headers { request = request.header(name, value); }
            request.json(&json!({ "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {
                "name": "issue_report", "arguments": { "summary": format!("committed {file}"), "remember": [{ "text": "The mainline uses real git", "scope": "all" }] }
            }})).send().await.map_err(|e| e.to_string())?.json().await.map_err(|e| e.to_string())
        })?;
        if reply.get("error").is_some() || !reply["result"].is_object() || reply["result"]["isError"] == true { return Err(reply.to_string()); }
        Ok(vec![
            Step::text(format!("committed {file}")),
            Step::Emit(vibevalley_oar::EventKind::TurnFinished {
                reason: vibevalley_oar::StopReason::Completed,
                usage: vibevalley_oar::Usage {
                    input_tokens: Some(30),
                    output_tokens: Some(12),
                    cost_usd: Some(0.001),
                    ..Default::default()
                },
            }),
        ])
    })))));
    (
        Config {
            orchestrator_listens: true,
            ..Config::for_test(home)
        },
        vibevalley_server::app::TestOverrides::new()
            .with_registry(Arc::new(registry))
            .with_model_client(model)
            .with_clock(clock),
    )
}

#[test]
fn regression_mainline_dispatch_report_follow_up_merge_schedule_and_reopen() {
    vibevalley_i18n::set_locale("zh");
    let dir = tempfile::tempdir().unwrap();
    let clock = Arc::new(ManualClock::new(1_700_000_000_000));
    let model = Arc::new(Model(Mutex::new(VecDeque::new())));
    let (cfg, ov) = app_inputs(dir.path(), model.clone(), clock.clone());
    let server = vibevalley_kit::rt::block_on(vibevalley_server::app::create_app_with_overrides(cfg, ov)).unwrap();
    let listener = vibevalley_server::gateway::http::serve(server.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
    let url = listener.url();
    server.set_mcp_url(format!("{url}/mcp"));
    call(&listener, "repo.create", json!({ "name": "demo" }));
    let mut helper = vibevalley_kit::rt::block_on(server.test_internals().agent.profile.store.install_template_async("reviewer")).unwrap();
    helper.runtime = "scripted".into();
    helper.name = "Worker".into();
    vibevalley_kit::rt::block_on(server.test_internals().agent.profile.store.save_async(helper)).unwrap();
    let issue = call(&listener, "issue.create", json!({ "title": "Write a file", "repo": "demo", "agent": "Worker" }));
    let id = issue["id"].as_str().unwrap().to_string();
    call(&listener, "issue.status.update", json!({ "id": id, "status": "todo" }));
    let first = until(&server, "first report", || {
        crate::support::board_issue(server.test_internals().board, &id).filter(|i| i.stage.state == IssueStageKind::Reviewing)
    });
    let session = first.latest_session_id().unwrap().clone();
    let worker = crate::support::board_session(server.test_internals().board, &session).unwrap();
    assert_eq!(
        std::fs::canonicalize(worker.cwd.as_ref().unwrap()).unwrap(),
        std::fs::canonicalize(dir.path().join("repos/demo")).unwrap()
    );
    assert!(!dir.path().join("worktrees").exists());
    assert!(server.test_internals().channel.issue_thread_id(&id).is_none());
    until(&server, "report in issue comments", || {
        vibevalley_kit::rt::block_on(server.test_internals().board.list_comments(&id, None, None))
            .unwrap()
            .iter()
            .any(|c| c.body.contains("committed round-1.txt"))
            .then_some(())
    });
    until(&server, "report memory stored", || {
        vibevalley_kit::rt::block_on(server.test_internals().agent.memory.list_async(worker.profile.as_deref().unwrap()))
            .unwrap()
            .iter()
            .any(|m| m.text == "The mainline uses real git")
            .then_some(())
    });
    call(
        &listener,
        "issue.comment.create",
        json!({ "id": id, "text": "Add the second file", "sendKey": "follow-up" }),
    );
    until(&server, "second report", || {
        crate::support::board_session(server.test_internals().board, &session).filter(|s| s.runs >= 2 && !s.phase.is_working())
    });
    let runs = call(&listener, "issue.run.list", json!({ "id": id }));
    assert_eq!(runs.as_array().unwrap().len(), 2, "{runs}");
    assert!(runs.to_string().contains("committed round-2.txt"), "{runs}");
    assert_eq!(runs[0]["spent"], json!({"tokens":42}));
    assert_eq!(runs[1]["spent"], json!({"tokens":42}));
    let timeline = call(&listener, "issue.timeline.get", json!({"id":id}));
    assert_eq!(timeline["spent"], json!({"tokens":84}));
    let last = call(&listener, "session.get", json!({"id":session}));
    assert_eq!(last["lastRun"]["spent"], json!({"tokens":42}));
    let events = call(&listener, "session.event.list", json!({ "id": session }));
    assert!(events.to_string().contains("Add the second file"), "{events}");
    let changes = call(&listener, "issue.diff.get", json!({ "id": id }));
    assert!(changes.to_string().contains("round-2.txt"), "{changes}");
    call(&listener, "issue.status.update", json!({ "id": id, "status": "done" }));
    assert_eq!(
        crate::support::board_issue(server.test_internals().board, &id).unwrap().status,
        IssueStatus::Done
    );
    assert!(dir.path().join("repos/demo/round-2.txt").exists());
    assert!(git(&dir.path().join("repos/demo"), &["log", "--oneline", "main"]).contains("round-2.txt"));

    let draft = call(
        &listener,
        "issue.create",
        json!({ "title": "Draft permissions", "repo": "demo", "agent": "Worker" }),
    );
    let denied = server.router().call_as(Caller::Session, "issue.refine", json!({ "id": draft["id"] }));
    assert_eq!(denied.biz_code, BizCode::Forbidden.code());
    call(
        &listener,
        "issue.comment.create",
        json!({"id":draft["id"], "text":"For the implementer", "sendKey":"queued-before-draft"}),
    );
    let allowed = server.router().call_as(Caller::Orchestrator, "issue.refine", json!({ "id": draft["id"] }));
    assert_eq!(allowed.biz_code, 0, "{allowed:?}");
    until(&server, "assistant draft finished", || {
        crate::support::board_issue(server.test_internals().board, draft["id"].as_str().unwrap()).filter(|i| i.refining.is_none())
    });

    let draft_id = draft["id"].as_str().unwrap();
    assert!(
        vibevalley_kit::rt::block_on(server.test_internals().board.runs_async(draft_id))
            .unwrap()
            .is_empty(),
        "completed draft session leaves no worker run trace"
    );
    assert!(server.test_internals().channel.issue_thread_id(draft_id).is_none());
    let pre_comments = vibevalley_kit::rt::block_on(server.test_internals().board.list_comments(draft_id, None, None)).unwrap();
    assert!(
        pre_comments.iter().any(|c| c.body == "For the implementer"),
        "pre-hire comment remains in standalone issue comments for implementer: {pre_comments:?}"
    );

    model.0.lock().unwrap().extend([
        answer(Some(ToolCall {
            id: "dispatch".into(),
            name: "issue_create".into(),
            arguments: json!({
                "title": "Assistant task", "repo": "demo", "agent": "Worker", "start": true
            })
            .to_string(),
        })),
        answer(None),
    ]);
    call(
        &listener,
        "channel.message.send",
        json!({ "id": server.test_internals().channel.default_channel(), "text": "Please dispatch the assistant task", "sendKey": "dispatch" }),
    );
    let assistant_issue = until(&server, "assistant dispatched", || {
        crate::support::board_issues(server.test_internals().board)
            .into_iter()
            .find(|i| i.title == "Assistant task" && i.was_sent())
    });
    until(&server, "assistant task reported", || {
        crate::support::board_issue(server.test_internals().board, &assistant_issue.id).filter(|i| i.stage.state == IssueStageKind::Reviewing)
    });
    let cron = call(
        &listener,
        "cron.create",
        json!({ "name": "Scheduled task", "text": "Write a scheduled file", "agent": "Worker", "repo": "demo", "when": { "kind": "once", "at": clock.now_ms() + 100 } }),
    );
    clock.advance(Duration::from_millis(150));
    vibevalley_kit::rt::block_on(server.test_internals().orchestration.cron.tick_async());
    let scheduled = until(&server, "cron dispatched", || {
        vibevalley_kit::rt::block_on(
            server
                .test_internals()
                .orchestration
                .issue
                .enrich_issues(crate::support::board_issues(server.test_internals().board)),
        )
        .into_iter()
        .find(|i| i.cron.as_deref() == cron["id"].as_str() && i.was_sent())
    });
    until(&server, "cron reported", || {
        crate::support::board_issue(server.test_internals().board, &scheduled.id).filter(|i| i.stage.state == IssueStageKind::Reviewing)
    });
    vibevalley_kit::rt::block_on(server.test_internals().orchestration.cron.tick_async());
    assert_eq!(
        vibevalley_kit::rt::block_on(
            server
                .test_internals()
                .orchestration
                .issue
                .enrich_issues(crate::support::board_issues(server.test_internals().board)),
        )
        .iter()
        .filter(|i| i.cron.is_some())
        .count(),
        1
    );
    vibevalley_kit::rt::block_on(server.close());
    drop(listener);
    drop(server);

    let (cfg, ov) = app_inputs(dir.path(), model, Arc::new(ManualClock::new(clock.now_ms())));
    let reopened = vibevalley_kit::rt::block_on(vibevalley_server::app::create_app_with_overrides(cfg, ov)).unwrap();
    assert_eq!(
        crate::support::board_issue(reopened.test_internals().board, &id).unwrap().status,
        IssueStatus::Done
    );
    assert_eq!(vibevalley_kit::rt::block_on(reopened.test_internals().board.runs_async(&id)).unwrap().len(), 2);
    assert!(
        vibevalley_kit::rt::block_on(reopened.test_internals().agent.memory.list_async(worker.profile.as_deref().unwrap()),)
            .unwrap()
            .iter()
            .any(|m| m.text == "The mainline uses real git")
    );
    assert!(vibevalley_kit::rt::block_on(reopened.test_internals().runtime.past_session_async(&session)).is_some());
    assert!(reopened.test_internals().channel.issue_thread_id(&id).is_none());
    assert!(
        vibevalley_kit::rt::block_on(reopened.test_internals().board.list_comments(&id, None, None))
            .unwrap()
            .iter()
            .any(|c| c.body == "Add the second file")
    );
    assert_eq!(
        crate::support::board_issue(reopened.test_internals().board, &scheduled.id).unwrap().stage.state,
        IssueStageKind::Reviewing
    );
    vibevalley_kit::rt::block_on(reopened.close());
}

mod recovery;
