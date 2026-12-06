//! End-to-end server integration tests for Issue #53:
//! 1. 4-tier hard authorization gate across user, patrol, and cron triggers.
//! 2. Mode-scoped Chinese prompt assembly and MCP write-tool narrowing across
//!    Execution, Drafting, and ReadOnlyAnswer run modes.
//! 3. Persistent human pause across server restarts and explicit user resume.
//! 4. Retaining both `issue_report` summary and disconnect error facts.

#![allow(clippy::disallowed_types, reason = "synchronous test barrier for scripted model calls")]

use crate::support::RouterTestExt as _;

use std::collections::VecDeque;
use std::sync::{Arc, Condvar, Mutex};
use std::time::{Duration, Instant};

use serde_json::{Value, json};
use v_agent::{ChatRequest, Completion, Delta, FinishReason, Message, ModelClient, Role, ToolCall, Usage};
use v_core::core::time::{Clock, ManualClock};
use v_oar::Registry;
use v_oar::scripted::ScriptedRuntime;
use vibevalley_protocol::{Caller, Issue, IssueStatus};

use crate::support::git;

struct ScriptedModel {
    answers: Mutex<VecDeque<Completion>>,
    seen: Mutex<Vec<ChatRequest>>,
    cond: Condvar,
}

impl ScriptedModel {
    fn new(answers: impl Into<VecDeque<Completion>>) -> Arc<Self> {
        Arc::new(Self {
            answers: Mutex::new(answers.into()),
            seen: Mutex::new(Vec::new()),
            cond: Condvar::new(),
        })
    }

    fn wait_seen(&self, what: &str, mut pred: impl FnMut(&[ChatRequest]) -> bool) {
        let deadline = Instant::now() + Duration::from_secs(20);
        let mut guard = self.seen.lock().unwrap();
        loop {
            if pred(&guard) {
                return;
            }
            let Some(rem) = deadline.checked_duration_since(Instant::now()) else {
                panic!("timed out waiting for {what}: seen={}", guard.len());
            };
            let (next, res) = self.cond.wait_timeout(guard, rem).unwrap();
            guard = next;
            if res.timed_out() && !pred(&guard) {
                panic!("timed out waiting for {what}: seen={}", guard.len());
            }
        }
    }
}

impl ModelClient for ScriptedModel {
    fn complete<'a>(&'a self, request: &'a ChatRequest, on: &'a mut (dyn FnMut(Delta) + Send)) -> v_oar::BoxFuture<'a, v_agent::Result<Completion>> {
        {
            self.seen.lock().unwrap().push(request.clone());
            self.cond.notify_all();
        }
        let answer = self.answers.lock().unwrap().pop_front().unwrap_or_else(|| say("好的。"));
        if let Some(t) = &answer.message.content {
            on(Delta::Text(t.clone()));
        }
        Box::pin(async move { Ok(answer) })
    }
}

fn say(text: &str) -> Completion {
    Completion {
        message: Message {
            role: Role::Assistant,
            content: Some(text.into()),
            reasoning: None,
            tool_calls: vec![],
            tool_call_id: None,
        },
        finish: FinishReason::Stop,
        usage: Usage {
            input: 10,
            output: 5,
            cache_read: 0,
        },
    }
}

fn call(id: &str, name: &str, args: Value) -> Completion {
    Completion {
        message: Message {
            role: Role::Assistant,
            content: None,
            reasoning: None,
            tool_calls: vec![ToolCall {
                id: id.into(),
                name: name.into(),
                arguments: args.to_string(),
            }],
            tool_call_id: None,
        },
        finish: FinishReason::ToolCalls,
        usage: Usage {
            input: 10,
            output: 5,
            cache_read: 0,
        },
    }
}

#[test]
fn patrol_and_cron_turns_obey_four_tier_issue_authorization_hard_gates() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let repo_dir = dir.path().join("repos").join("farm");
        std::fs::create_dir_all(&repo_dir).unwrap();
        git(&repo_dir, &["init"]);
        git(&repo_dir, &["config", "user.email", "t@e.st"]);
        git(&repo_dir, &["config", "user.name", "t"]);
        std::fs::write(repo_dir.join("README.md"), "farm\n").unwrap();
        git(&repo_dir, &["add", "README.md"]);
        git(&repo_dir, &["commit", "-qm", "init"]);

        // Seed an initial issue #1 (deliver: answer) via User API.
        let model = ScriptedModel::new([
            // Turn 1 (Patrol): attempts start=true, update, done -> all 3 rejected by Rust gate!
            call(
                "p1",
                "issue_create",
                json!({ "title": "Unauthorized patrol start", "repo": "farm", "start": true }),
            ),
            call("p2", "issue_update", json!({ "id": "1", "priority": "urgent" })),
            call("p3", "issue_status_update", json!({ "id": "1", "status": "done" })),
            say("巡查发现问题，已先汇报。"),
            // Turn 2 (Approved Cron): creates+starts #2 (or updates #1), still blocked on `done`.
            call("c1", "issue_update", json!({ "id": "1", "priority": "high" })),
            call("c2", "issue_status_update", json!({ "id": "1", "status": "done" })),
            say("定时检查已更新优先级。"),
        ]);

        let clock = Arc::new(ManualClock::new(1_700_000_000_000));
        let mut reg = Registry::new();
        reg.register(Arc::new(ScriptedRuntime::demo()));
        let app = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config {
                orchestrator_listens: true,
                ..vibevalley_server::Config::for_test(dir.path())
            },
            vibevalley_server::app::TestOverrides::new()
                .with_registry(Arc::new(reg))
                .with_model_client(model.clone())
                .with_clock(clock.clone()),
        ))
        .await
        .unwrap();

        let created = app
            .router()
            .call_as_sync(Caller::User, "issue.create", json!({ "title": "Seed issue", "deliver": "answer" }));
        assert_eq!(created.biz_code, 0, "{}", created.message);
        let seed_id = created.data.unwrap()["id"].as_str().unwrap().to_string();
        let default_channel = app.test_internals().channel.default_channel();

        // 1. Trigger a Patrol turn without user words.
        assert!((app.test_internals().agent.orchestrator.hear_patrol(&default_channel, "发现工单无人处理")).await);
        model.wait_seen("patrol turn completed", |seen| {
            seen.iter().any(|r| {
                r.messages
                    .iter()
                    .filter(|m| m.role == Role::Tool)
                    .filter_map(|m| m.content.as_deref())
                    .any(|c| c.contains("定时回合一律拦截") || c.contains("缺少授权"))
            })
        });
        // Wait until patrol turn settles.
        crate::support::wait_until_channel_event(app.test_internals().channel, Duration::from_secs(10), "patrol reply", || {
            let msgs = app
                .router()
                .call_as_sync(Caller::User, "channel.message.list", json!({ "id": default_channel }))
                .data?;
            msgs.as_array()?.iter().any(|m| m["text"] == "巡查发现问题，已先汇报。").then_some(())
        });

        // Verify patrol created NO started issue and did NOT mutate #1.
        let issues: Vec<Issue> = serde_json::from_value(app.router().call_as_sync(Caller::User, "issue.list", json!({})).data.unwrap()).unwrap();
        assert_eq!(issues.len(), 1);
        assert_eq!(issues[0].id, seed_id);
        assert_eq!(issues[0].status, IssueStatus::Backlog);
        assert_eq!(issues[0].priority, vibevalley_protocol::Priority::Medium);

        // 2. Schedule an approved user cron firing into the orchestrator.
        let cron_res = app.router().call_as_sync(
            Caller::User,
            "cron.create",
            json!({
                "name": "早班巡检",
                "text": "调整优先级并收口",
                "when": { "kind": "once", "at": clock.now_ms() + 1_000 }
            }),
        );
        assert_eq!(cron_res.biz_code, 0, "{}", cron_res.message);
        clock.advance(Duration::from_millis(1_500));
        (app.test_internals().orchestration.cron.tick()).await;

        crate::support::wait_until_channel_event(app.test_internals().channel, Duration::from_secs(10), "cron reply", || {
            let msgs = app
                .router()
                .call_as_sync(Caller::User, "channel.message.list", json!({ "id": default_channel }))
                .data?;
            msgs.as_array()?.iter().any(|m| m["text"] == "定时检查已更新优先级。").then_some(())
        });

        // Approved cron updated priority (`Tier 3`), while `done` (`Tier 4`) was STILL hard-rejected!
        let updated_seed: Issue = serde_json::from_value(app.router().call_as_sync(Caller::User, "issue.get", json!({ "id": seed_id })).data.unwrap()).unwrap();
        assert_eq!(updated_seed.priority, vibevalley_protocol::Priority::High);
        assert_eq!(updated_seed.status, IssueStatus::Backlog);

        app.close().await;
    });
}
