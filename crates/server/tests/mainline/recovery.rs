use std::io::Write;
use std::path::Path;
use std::process::Command;
use std::sync::Arc;

use crate::support::{execute_sql, inspect_db};
use serde_json::json;
use v_oar::Registry;
use v_oar::scripted::{Script, ScriptedRuntime, Step};
use vibevalley_protocol::Outcome;
use vibevalley_server::agent::runtime::MailboxStatus;
use vibevalley_server::{App, Config, create_app};

use super::{call, git, until};

const HOME_KEY: &str = "VV_TEST_ISSUE_REPLY_HOME";
const WINDOW_KEY: &str = "VV_TEST_ISSUE_REPLY_WINDOW";
const FOLLOW_UP: &str = "save confirmed change";
const UNKNOWN: &str = "save change before disconnect";

fn launch(home: &Path, window: &str) -> (App, vibevalley_server::gateway::http::Listener) {
    let crash_after_commit = window == "git";
    let mut registry = Registry::new();
    registry.register(Arc::new(ScriptedRuntime::new(
        "scripted",
        Script::computed(Arc::new(move |ask| {
            let summary = if ask.prompt.contains(UNKNOWN) {
                UNKNOWN
            } else if ask.prompt.contains(FOLLOW_UP) {
                FOLLOW_UP
            } else {
                "initial"
            };
            let mut file = std::fs::OpenOptions::new()
                .create(true)
                .append(true)
                .open(ask.cwd.join("delivery.txt"))
                .unwrap();
            writeln!(file, "{summary}").unwrap();
            git(&ask.cwd, &["add", "delivery.txt"]);
            git(
                &ask.cwd,
                &[
                    "-c",
                    "user.name=Test",
                    "-c",
                    "user.email=test@example.com",
                    "-c",
                    "commit.gpgsign=false",
                    "commit",
                    "-qm",
                    summary,
                ],
            );
            if crash_after_commit && summary == UNKNOWN {
                std::process::exit(83);
            }
            Ok(vec![
                Step::text(summary),
                Step::Emit(v_oar::EventKind::TurnFinished {
                    reason: v_oar::StopReason::Completed,
                    usage: v_oar::Usage {
                        input_tokens: Some(12),
                        output_tokens: Some(4),
                        cost_usd: None,
                        ..Default::default()
                    },
                }),
            ])
        })),
    )));
    let server = v_core::rt::block_on(vibevalley_server::app::create_app_with_overrides(
        Config::for_test(home),
        vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
    ))
    .unwrap();
    let listener = vibevalley_server::gateway::http::serve(server.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
    server.set_mcp_url(format!("{}/mcp", listener.url()));
    (server, listener)
}

fn issue_id(server: &App) -> String {
    let issue = crate::support::board_issue(server.test_internals().board, "1").unwrap();
    assert!(
        server.test_internals().channel.issue_thread_id(&issue.id).is_none(),
        "standalone comments must not open hidden issue threads"
    );
    issue.id
}

fn count_reports(server: &App, issue: &str, summary: &str) -> usize {
    v_core::rt::block_on(server.test_internals().board.list_comments(issue, None, None))
        .unwrap()
        .iter()
        .filter(|c| c.send_key.as_deref().is_some_and(|k| k.starts_with("report:")) && c.body == summary)
        .count()
}

fn reply_id(server: &App, issue: &str, key: &str) -> String {
    let comments = v_core::rt::block_on(server.test_internals().board.list_comments(issue, None, None)).unwrap();
    let mut matches = comments.iter().filter(|c| c.send_key.as_deref() == Some(key));
    let id = matches.next().expect("reply persisted").id.clone();
    assert!(matches.next().is_none(), "duplicate issue comment: {key}");
    id
}

fn comment(listener: &vibevalley_server::gateway::http::Listener, issue: &str, text: &str) {
    call(listener, "issue.comment.create", json!({"id":issue,"text":text,"sendKey":text}));
}

fn crash_scenario(home: &Path, window: &str, expected_exit: i32) {
    let crashed = Command::new(std::env::current_exe().unwrap())
        .args([
            "--exact",
            "mainline::recovery::regression_replies_and_reports_across_process_exit",
            "--nocapture",
        ])
        .env(HOME_KEY, home)
        .env(WINDOW_KEY, window)
        .output()
        .unwrap();
    assert_eq!(
        crashed.status.code(),
        Some(expected_exit),
        "{window}: {}\n{}",
        String::from_utf8_lossy(&crashed.stdout),
        String::from_utf8_lossy(&crashed.stderr)
    );
}

#[test]
fn regression_replies_and_reports_across_process_exit() {
    v_core::testing::async_test(async {
        if let Some(home) = std::env::var_os(HOME_KEY) {
            let window = std::env::var(WINDOW_KEY).unwrap();
            let (server, listener) = launch(Path::new(&home), &window);
            if window == "message" {
                call(&listener, "repo.create", json!({"name":"demo"}));
                let mut profile = (server.test_internals().agent.profile.store.install_template("reviewer")).await.unwrap();
                profile.runtime = "scripted".into();
                profile.name = "Worker".into();
                (server.test_internals().agent.profile.store.save(profile)).await.unwrap();
                let issue = call(&listener, "issue.create", json!({"title":"Write a file","repo":"demo","agent":"Worker"}));
                call(&listener, "issue.status.update", json!({"id": issue["id"],"status":"todo"}));
                let issue = issue_id(&server);
                until(&server, "first report", || (count_reports(&server, &issue, "initial") == 1).then_some(()));
                // Close the comment dispatcher before posting so the comment + mailbox stay pending in SQLite across exit.
                (server.test_internals().issue_chat.close()).await;
                comment(&listener, &issue, FOLLOW_UP);
                assert!(
                    (server.test_internals().board.list_comments(&issue, None, None))
                        .await
                        .unwrap()
                        .iter()
                        .any(|c| c.send_key.as_deref() == Some(FOLLOW_UP))
                );
                assert_eq!((server.test_internals().board.runs(&issue)).await.unwrap().len(), 1);
                std::process::exit(81);
            }
            let issue = issue_id(&server);
            if matches!(window.as_str(), "report" | "posted") {
                let run = crate::support::await_transition_with(server.ctx(), std::time::Duration::from_secs(30), "settled reply", async || {
                    server
                        .test_internals()
                        .board
                        .runs(&issue)
                        .await
                        .unwrap()
                        .into_iter()
                        .find(|r| r.summary == FOLLOW_UP)
                })
                .await;
                assert_eq!(run.outcome, Some(Outcome::Completed));
                let request = reply_id(&server, &issue, FOLLOW_UP);
                assert!(run.heard.contains(&request));
                let entries = (server.test_internals().runtime.mailbox_entries(&run.session)).await.unwrap();
                let sub = entries
                    .iter()
                    .find(|m| m.source_message_id.as_deref() == Some(request.as_str()))
                    .expect("mailbox entry persisted");
                assert_eq!(sub.status, MailboxStatus::Done);
                assert_eq!(sub.result.as_deref(), Some(run.id.as_str()));
                let mut db = inspect_db(&Path::new(&home).join("server.db"));
                let unsettled_reports: i64 =
                    (sqlx::query_scalar("SELECT COUNT(*) FROM outbox_item WHERE topic = 'work.session.reported' AND status != 'done'").fetch_one(&mut db))
                        .await
                        .unwrap();
                assert!(unsettled_reports > 0);
                if window == "posted" {
                    until(&server, "report posted before outbox acknowledgement", || {
                        (count_reports(&server, &issue, FOLLOW_UP) == 1).then_some(())
                    });
                    std::process::exit(84);
                }
                assert_eq!(count_reports(&server, &issue, FOLLOW_UP), 0);
                std::process::exit(82);
            }
            assert_eq!(window, "git");
            until(&server, "replayed report", || (count_reports(&server, &issue, FOLLOW_UP) == 1).then_some(()));
            comment(&listener, &issue, FOLLOW_UP);
            assert_eq!((server.test_internals().board.runs(&issue)).await.unwrap().len(), 2);
            comment(&listener, &issue, UNKNOWN);
            until(&server, "scripted helper exits after the Git commit", || None::<()>);
        }

        let home = tempfile::tempdir().unwrap();
        crash_scenario(home.path(), "message", 81);
        let mut db = inspect_db(&home.path().join("server.db"));
        execute_sql(
            &mut db,
            "CREATE TRIGGER hold_report BEFORE INSERT ON issue_comment WHEN NEW.send_key LIKE 'report:%' BEGIN SELECT RAISE(ABORT,'report delivery held'); END;",
        );
        crash_scenario(home.path(), "report", 82);
        execute_sql(
        &mut db,
        "DROP TRIGGER hold_report;
                      UPDATE outbox_item SET available_at = 0 WHERE status != 'done';
                      CREATE TRIGGER hold_ack BEFORE UPDATE ON outbox_item WHEN NEW.topic='work.session.reported' AND NEW.status='done' BEGIN SELECT RAISE(ABORT,'ack held'); END;",
    );
        crash_scenario(home.path(), "posted", 84);
        execute_sql(
            &mut db,
            "DROP TRIGGER hold_ack;
         UPDATE outbox_item SET status = 'pending', available_at = 0 WHERE topic = 'work.session.reported' AND status != 'done';",
        );
        crash_scenario(home.path(), "git", 83);
        execute_sql(
            &mut db,
            "CREATE TRIGGER hold_recovery_ins BEFORE INSERT ON session_run WHEN NEW.needs_reconciliation=1 BEGIN SELECT RAISE(ABORT,'recovery held'); END;
         CREATE TRIGGER hold_recovery_upd BEFORE UPDATE ON session_run WHEN NEW.needs_reconciliation=1 BEGIN SELECT RAISE(ABORT,'recovery held'); END;",
        );
        let failed = (create_app(Config::for_test(home.path()))).await;
        assert!(failed.err().expect("interrupted recovery should fail").to_string().contains("recovery held"));
        execute_sql(&mut db, "DROP TRIGGER hold_recovery_ins; DROP TRIGGER hold_recovery_upd;");
        let (server, listener) = launch(home.path(), "verify");
        let issue = issue_id(&server);
        for text in [FOLLOW_UP, UNKNOWN] {
            comment(&listener, &issue, text);
            reply_id(&server, &issue, text);
        }
        let runs = (server.test_internals().board.runs(&issue)).await.unwrap();
        assert_eq!(runs.len(), 3);
        assert_eq!(runs[2].outcome, Some(Outcome::Interrupted));
        let wire = call(&listener, "issue.run.list", json!({"id":issue}));
        assert!(wire[0].get("needsReconciliation").is_none());
        assert!(wire[1].get("needsReconciliation").is_none());
        assert_eq!(wire[2]["needsReconciliation"], true);
        let session = call(&listener, "session.get", json!({"id": runs[2].session}));
        assert_eq!(session["lastRun"]["needsReconciliation"], true);
        let bundle = crate::support::board_bundle(server.test_internals().board);
        assert!(
            bundle
                .sessions
                .sessions
                .iter()
                .find(|s| s.id == runs[2].session)
                .unwrap()
                .last_run
                .as_ref()
                .unwrap()
                .needs_reconciliation
        );

        let request = reply_id(&server, &issue, UNKNOWN);
        assert!(runs[2].heard.contains(&request));
        let entries = (server.test_internals().runtime.mailbox_entries(&runs[2].session)).await.unwrap();
        let unknown = entries
            .iter()
            .find(|m| m.source_message_id.as_deref() == Some(request.as_str()))
            .expect("interrupted mailbox entry persisted");
        assert_eq!(unknown.status, MailboxStatus::Done);
        assert_eq!(unknown.result.as_deref(), Some(runs[2].id.as_str()));
        assert_eq!(count_reports(&server, &issue, FOLLOW_UP), 1);
        assert_eq!(count_reports(&server, &issue, UNKNOWN), 0);
        assert_eq!(runs[1].spent.as_ref().map(|s| s.tokens), Some(16));
        assert!(runs[2].spent.is_none(), "interrupted before its receipt");
        let session = crate::support::board_session(server.test_internals().board, &runs[2].session).unwrap();
        let worktree = Path::new(session.cwd.as_deref().unwrap());
        assert_eq!(
            std::fs::read_to_string(worktree.join("delivery.txt")).unwrap(),
            format!("initial\n{FOLLOW_UP}\n{UNKNOWN}\n")
        );
        let git_log = git(worktree, &["log", "--format=%s", "HEAD"]);
        for summary in [FOLLOW_UP, UNKNOWN] {
            assert_eq!(git_log.lines().filter(|s| *s == summary).count(), 1);
        }
        server.close().await;
    });
}
