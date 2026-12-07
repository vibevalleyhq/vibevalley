//! The board end to end on real temporary git repositories and directoryless
//! issues with the scripted runtime (no quota): Agent autonomy, polymorphic
//! `DeliveryReceipt`, queuing, room limits, questions, interrupts, and recovery.

use std::path::Path;
use std::sync::Arc;
use std::time::Duration;

use crate::support::*;
use v_oar::scripted::{Script, Step};
use v_oar::{PermissionMode, Runtime, StopReason};
use vibevalley_core::Move;
use vibevalley_protocol::{Deliverable, DeliveryReceipt, IssueCanceled, IssueStageKind as StageKind, IssueStatus, Landing, Outcome, Phase, StuckReason};
use vibevalley_server::issue::{Board, BoardError, NewIssue};

fn new(title: &str, repo: Option<&Path>) -> NewIssue {
    NewIssue {
        title: title.into(),
        description: format!("{title}, please."),
        acceptance: vec!["it is there".into()],
        repo: repo.map(Path::to_path_buf),
        agent: "t".into(),
        ..Default::default()
    }
}

fn exists_on(repo: &Path, branch: &str, file: &str) -> bool {
    std::process::Command::new("git")
        .arg("-C")
        .arg(repo)
        .args(["cat-file", "-e", &format!("{branch}:{file}")])
        .status()
        .unwrap()
        .success()
}

#[test]
fn an_issue_runs_directly_in_repo_records_commit_receipt_and_completes() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::new("t", quick(), |turn| {
            turn.commit("feature.txt", "made by the agent\n");
            let sha = git(&turn.cwd, &["rev-parse", "HEAD"]);
            turn.report(&format!(
            r#"{{"status":"done","summary":"Added feature.txt","deliveryReceipt":{{"kind":"commit","sha":"{sha}","branch":"main","summary":"Added feature.txt"}}}}"#
        ));
        });
        let prompts = rt.prompts.clone();
        let w = world(vec![rt], |_| {});
        let main = repo(w.dir.path(), "app");
        let issue = (w.board.create(new("Add the feature", Some(&main)))).await.unwrap();
        assert_eq!((issue.number, issue.status, issue.stage.state), (1, IssueStatus::Backlog, StageKind::Draft));
        // Moving Backlog -> Todo is pure status tracking (no implicit auto-dispatch).
        assert_eq!(w.board.move_to("#1", IssueStatus::Todo, None).await.unwrap(), Move::Track);
        assert!(board_issue(&w.board, "1").unwrap().latest_session_id().is_none());
        w.board.dispatch_to_agent("#1", "t", "").await.unwrap();

        let reviewing = wait_stage(&w.board, "1", StageKind::Reviewing);
        assert_eq!(reviewing.status, IssueStatus::InReview);
        let session = board_session(&w.board, reviewing.latest_session_id().unwrap()).unwrap();
        assert_eq!(session.phase, Phase::done());
        assert_eq!(session.last_run.as_ref().unwrap().summary, "Added feature.txt");
        let session_cwd = session.cwd.clone().unwrap();
        assert_eq!(
            std::fs::canonicalize(&session_cwd).unwrap(),
            std::fs::canonicalize(&main).unwrap(),
            "agent runs in repo dir directly without server-managed worktree"
        );
        assert!(!w.dir.path().join("worktrees").exists());
        assert!(prompts.lock().unwrap()[0].starts_with("Add the feature"));
        assert!(
            prompts.lock().unwrap()[0].contains("- r1 [标准] it is there"),
            "the brief names the acceptance row by id"
        );
        let inbox = board_bundle(&w.board).inbox.items;
        assert_eq!(inbox.len(), 1);
        assert_eq!(inbox[0].kind, vibevalley_protocol::InboxKind::Review);

        let head = git(&main, &["rev-parse", "HEAD"]);
        assert_eq!(
            reviewing.delivery_receipt,
            Some(DeliveryReceipt::Commit {
                sha: head.clone(),
                branch: Some("main".into()),
                summary: Some("Added feature.txt".into()),
            })
        );

        assert_eq!(w.board.move_to("1", IssueStatus::Done, None).await.unwrap(), Move::Complete);
        let done = board_issue(&w.board, "1").unwrap();
        assert_eq!((done.status, done.delivered), (IssueStatus::Done, Some(Landing::Merged)));
        assert_eq!(
            done.delivery_receipt,
            Some(DeliveryReceipt::Commit {
                sha: head,
                branch: Some("main".into()),
                summary: Some("Added feature.txt".into()),
            })
        );
        assert!(exists_on(&main, "main", "feature.txt"));
        assert!(board_bundle(&w.board).sessions.sessions.is_empty(), "its session left");
        assert!(board_bundle(&w.board).inbox.items.is_empty());
    });
}

#[test]
fn directoryless_issue_runs_without_repo_and_accepts_polymorphic_delivery_receipts() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::new("t", quick(), |turn| {
            if turn.prompt.contains("Write design doc") {
                turn.report(r#"{"status":"done","summary":"Drafted note","deliveryReceipt":{"kind":"note","noteId":"n-42","title":"RFC 36","summary":"Architecture notes"}}"#);
            } else {
                turn.report(r#"{"status":"done","summary":"Answered directly","deliveryReceipt":{"kind":"answer","summary":"Shipped without a repository"}}"#);
            }
        });
        let w = world(vec![rt], |_| {});

        let note_issue = (w.board.create(new("Write design doc", None))).await.unwrap();
        assert!(note_issue.repo.is_none());
        w.board.dispatch_to_agent(&note_issue.id, "t", "").await.unwrap();
        let reviewing = wait_stage(&w.board, &note_issue.id, StageKind::Reviewing);
        let sess = board_session(&w.board, reviewing.latest_session_id().unwrap()).unwrap();
        assert!(sess.cwd.is_none(), "directoryless issue session must have cwd = None");
        assert_eq!(
            reviewing.delivery_receipt,
            Some(DeliveryReceipt::Note {
                note_id: "n-42".into(),
                title: Some("RFC 36".into()),
                summary: Some("Architecture notes".into()),
            })
        );
        w.board.move_to(&note_issue.id, IssueStatus::Done, None).await.unwrap();
        let closed_note = board_issue(&w.board, &note_issue.id).unwrap();
        assert_eq!(closed_note.status, IssueStatus::Done);
        assert_eq!(closed_note.delivered, Some(Landing::None));
        assert!(matches!(closed_note.delivery_receipt, Some(DeliveryReceipt::Note { ref note_id, .. }) if note_id == "n-42"));

        // Closing an issue with an explicit PullRequest receipt sets Landing::Submitted.
        let pr_issue = (w.board.create(new("Ship PR", None))).await.unwrap();
        w.board.dispatch_to_agent(&pr_issue.id, "t", "").await.unwrap();
        wait_stage(&w.board, &pr_issue.id, StageKind::Reviewing);
        let pr_receipt = DeliveryReceipt::PullRequest {
            url: "https://github.com/acme/repo/pull/36".into(),
            number: Some(36),
            branch: Some("feat/issue-36".into()),
            summary: Some("Autonomy PR".into()),
        };
        (w.board.move_with_receipt(&pr_issue.id, IssueStatus::Done, None, None, Some(pr_receipt.clone())))
            .await
            .unwrap();
        let closed_pr = board_issue(&w.board, &pr_issue.id).unwrap();
        assert_eq!(closed_pr.delivered, Some(Landing::Submitted));
        assert_eq!(closed_pr.delivery_receipt, Some(pr_receipt));
        assert!(!w.dir.path().join("worktrees").exists());
    });
}

#[test]
fn a_failed_round_is_cured_or_closed_by_hand() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::new("t", quick(), |turn| {
            if turn.index == 0 {
                turn.report(r#"{"status":"failed","summary":"the build broke"}"#);
            } else {
                assert!(turn.prompt.contains("The last round failed"), "{}", turn.prompt);
                turn.commit("fixed.txt", "ok\n");
                turn.done("fixed it");
            }
        });
        let w = world(vec![rt], |_| {});
        let main = repo(w.dir.path(), "app");
        (w.board.create(new("Fragile", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        let stuck = wait_stage(&w.board, "1", StageKind::Stuck);
        assert_eq!((stuck.status, stuck.stage.stuck), (IssueStatus::InProgress, Some(StuckReason::Failed)));
        // regression: the user may still close a failed round by hand; the board never refuses the drag.
        assert!(stuck.moves.iter().any(|m| m.to == IssueStatus::Done));
        assert_eq!(board_bundle(&w.board).inbox.items[0].kind, vibevalley_protocol::InboxKind::Fix);
        // Cure: back to todo with the server's own words.
        assert_eq!(w.board.move_to("1", IssueStatus::Todo, None).await.unwrap(), Move::Round);
        let fixed = wait_stage(&w.board, "1", StageKind::Reviewing);
        assert_eq!(board_session(&w.board, fixed.latest_session_id().unwrap()).unwrap().runs, 2);
        assert_eq!(vibevalley_core::rules::session_ids_of(&fixed).len(), 1, "the same session takes the next round");
    });
}

#[test]
fn a_turn_that_errors_is_a_failed_round() {
    v_core::testing::async_test(async {
        let script = Script::new().turn(vec![Step::text("oops"), Step::finish(StopReason::Error)]);
        let rt = HookRuntime::new("t", script, |_| {});
        let w = world(vec![rt], |_| {});
        let main = repo(w.dir.path(), "app");
        (w.board.create(new("Crash", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        let stuck = wait_stage(&w.board, "1", StageKind::Stuck);
        assert_eq!(stuck.stage.stuck, Some(StuckReason::Failed));
        let s = board_session(&w.board, stuck.latest_session_id().unwrap()).unwrap();
        assert_eq!(s.last_run.unwrap().outcome, Outcome::Failed);
    });
}

#[test]
fn a_question_waits_for_the_answer_and_the_round_goes_on() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::new("t", quick(), |turn| {
            if turn.index == 0 {
                turn.report(r#"{"status":"blocked","summary":"need a port","questions":[{"question":"Which port?","options":["8080","9090"]}]}"#);
            } else {
                assert!(turn.prompt.starts_with("Use 9090"), "{}", turn.prompt);
                turn.commit("port.txt", "9090\n");
                turn.done("port set");
            }
        });
        let w = world(vec![rt], |_| {});
        let main = repo(w.dir.path(), "app");
        (w.board.create(new("Pick a port", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        let asking = wait_stage(&w.board, "1", StageKind::Asking);
        assert_eq!(asking.status, IssueStatus::InProgress);
        assert_eq!(asking.questions[0].options, vec!["8080", "9090"]);
        let inbox = board_bundle(&w.board).inbox.items;
        assert_eq!((inbox[0].kind, inbox[0].text.as_str()), (vibevalley_protocol::InboxKind::Ask, "Which port?"));
        w.board.tell("1", "Use 9090").await.unwrap();
        let done = wait_stage(&w.board, "1", StageKind::Reviewing);
        assert!(done.questions.is_empty());
    });
}

#[test]
fn questions_are_read_from_what_the_agent_said_without_a_report() {
    v_core::testing::async_test(async {
        let script = Script::new().turn(vec![Step::text("I looked.\n\nAsk the user: keep the old API? (options: yes | no)\n")]);
        let w = world(vec![HookRuntime::new("t", script, |_| {})], |_| {});
        let main = repo(w.dir.path(), "app");
        (w.board.create(new("API", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        let asking = wait_stage(&w.board, "1", StageKind::Asking);
        assert_eq!(asking.questions[0].question, "keep the old API?");
    });
}

#[test]
fn an_interrupted_round_resumes_or_completes() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::new("t", slow_first(30_000), |turn| {
            if turn.index == 0 {
                turn.commit("half.txt", "half\n");
            } else {
                assert!(turn.prompt.contains("You were interrupted"));
                turn.commit("rest.txt", "rest\n");
                turn.done("finished");
            }
        });
        let w = world(vec![rt], |_| {});
        let main = repo(w.dir.path(), "app");
        (w.board.create(new("Long", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        let working = wait_stage(&w.board, "1", StageKind::Working);
        assert_eq!(working.status, IssueStatus::InProgress);
        // Telling a working session steers it.
        w.board.tell("1", "also add docs").await.unwrap();
        w.board.stop("1").await.unwrap();
        let stuck = wait_stage(&w.board, "1", StageKind::Stuck);
        assert_eq!(stuck.stage.stuck, Some(StuckReason::Interrupted));
        assert!(!w.board.runs(&stuck.id).await.unwrap().last().unwrap().needs_reconciliation);
        let session = board_session(&w.board, stuck.latest_session_id().unwrap()).unwrap();
        assert!(!session.last_run.unwrap().needs_reconciliation);

        assert!(stuck.moves.iter().any(|m| m.to == IssueStatus::Done), "what is there can be completed");
        assert_eq!(board_bundle(&w.board).inbox.items[0].kind, vibevalley_protocol::InboxKind::Interrupted);
        assert_eq!(w.board.move_to("1", IssueStatus::Todo, None).await.unwrap(), Move::Round);
        wait_stage(&w.board, "1", StageKind::Reviewing);
        w.board.move_to("1", IssueStatus::Done, None).await.unwrap();
        assert!(exists_on(&main, "main", "half.txt") && exists_on(&main, "main", "rest.txt"));
    });
}

#[test]
fn canceling_lets_the_session_go_and_can_be_reopened() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::new("t", slow_first(30_000), |turn| turn.commit("wip.txt", &turn.prompt));
        let w = world(vec![rt], |_| {});
        let main = repo(w.dir.path(), "app");
        (w.board.create(new("Doomed", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        wait_stage(&w.board, "1", StageKind::Working);
        w.board.tell("1", "x").await.unwrap();
        assert_eq!(w.board.move_to("1", IssueStatus::Canceled, None).await.unwrap(), Move::Cancel);
        let canceled = board_issue(&w.board, "1").unwrap();
        assert_eq!((canceled.status, canceled.canceled), (IssueStatus::Canceled, Some(IssueCanceled::Dismissed)));
        assert!(board_bundle(&w.board).sessions.sessions.is_empty());
        // Reopened, it requires words and starts cleanly.
        assert!(matches!(w.board.move_to("1", IssueStatus::Todo, None).await, Err(BoardError::WordsRequired)));
        (w.board.move_to("1", IssueStatus::Todo, Some("try again"))).await.unwrap();
        wait_stage(&w.board, "1", StageKind::Working);
        w.board.stop("1").await.unwrap();

        // Dropped before it was ever sent: nothing to let go.
        (w.board.create(new("Never", Some(&main)))).await.unwrap();
        assert_eq!(w.board.move_to("2", IssueStatus::Canceled, None).await.unwrap(), Move::Drop);
        assert_eq!(w.board.move_to("2", IssueStatus::Backlog, None).await.unwrap(), Move::Revive);
    });
}

#[test]
fn the_queue_waits_for_room_in_the_space_and_sends_the_next() {
    v_core::testing::async_test(async {
        let gate = TurnGate::new();
        let rt = HookRuntime::new("t", gate.script("done"), |turn| {
            turn.commit(&format!("f{}.txt", turn.prompt.len()), "x\n");
            turn.done("ok");
        });
        let w = world(vec![rt], |c| c.space_limit = 1);
        let main = repo(w.dir.path(), "app");
        for title in ["First", "Second"] {
            (w.board.create(new(title, Some(&main)))).await.unwrap();
        }
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        wait_stage(&w.board, "1", StageKind::Working);
        w.board.dispatch_to_agent("2", "t", "").await.unwrap();
        let queued = board_issue(&w.board, "2").unwrap();
        assert_eq!((queued.status, queued.stage.state), (IssueStatus::Todo, StageKind::Queued));
        assert!(queued.queued_at.is_some());
        // When the first round ends there is room: the second goes by itself.
        gate.release();
        wait_stage(&w.board, "1", StageKind::Reviewing);
        wait_stage(&w.board, "2", StageKind::Working);
        // A round for the first now finds no room, and says so.
        assert!(matches!(
            (w.board.move_to("1", IssueStatus::Todo, Some("more"))).await,
            Err(BoardError::NoRoom(_))
        ));
        gate.release();
        wait_stage(&w.board, "2", StageKind::Reviewing);
        // Unqueue before it goes.
        (w.board.create(new("Third", Some(&main)))).await.unwrap();
        (w.board.create(new("Fourth", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent("3", "t", "go").await.unwrap();
        w.board.dispatch_to_agent("4", "t", "").await.unwrap();
        assert_eq!(w.board.move_to("4", IssueStatus::Backlog, None).await.unwrap(), Move::Unqueue);
        gate.release();
        wait_stage(&w.board, "3", StageKind::Reviewing);
        w.board.refresh_queue().await.unwrap();
        assert_eq!(board_issue(&w.board, "4").unwrap().status, IssueStatus::Backlog);
    });
}

#[test]
fn the_per_repo_limit_holds_one_repo_back_and_not_another() {
    v_core::testing::async_test(async {
        let gate = TurnGate::new();
        let rt = HookRuntime::new("t", gate.script("done"), |turn| turn.done("ok"));
        let w = world(vec![rt], |c| {
            c.space_limit = 5;
            c.per_repo = 1;
        });
        let a = repo(w.dir.path(), "a");
        let b = repo(w.dir.path(), "b");
        (w.board.create(new("a1", Some(&a)))).await.unwrap();
        (w.board.create(new("a2", Some(&a)))).await.unwrap();
        (w.board.create(new("b1", Some(&b)))).await.unwrap();
        for n in ["1", "2", "3"] {
            w.board.dispatch_to_agent(n, "t", "").await.unwrap();
        }
        assert_eq!(board_issue(&w.board, "1").unwrap().stage.state, StageKind::Working);
        assert_eq!(board_issue(&w.board, "2").unwrap().stage.state, StageKind::Queued);
        assert_eq!(board_issue(&w.board, "3").unwrap().stage.state, StageKind::Working);
        gate.release_n(3);
        wait_stage(&w.board, "2", StageKind::Reviewing);
    });
}

#[test]
fn words_for_a_queued_issue_go_with_it() {
    v_core::testing::async_test(async {
        let gate = TurnGate::new();
        let rt = HookRuntime::new("t", gate.script("done"), |turn| turn.done("ok"));
        let prompts = rt.prompts.clone();
        let w = world(vec![rt], |c| c.space_limit = 1);
        let main = repo(w.dir.path(), "app");
        (w.board.create(new("One", Some(&main)))).await.unwrap();
        (w.board.create(new("Two", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        w.board.dispatch_to_agent("2", "t", "").await.unwrap();
        w.board.tell("2", "mind the tests").await.unwrap();
        gate.release_n(2);
        wait_stage(&w.board, "2", StageKind::Reviewing);
        let all = prompts.lock().unwrap().clone();
        assert!(all.iter().any(|p| p.starts_with("mind the tests") && p.contains("Two, please.")), "{all:?}");
    });
}

#[test]
fn a_restart_marks_a_working_session_interrupted_and_it_goes_on() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::with_later("t", slow_first(30_000), vec![quick()], |turn| {
            if turn.index == 0 && !turn.prompt.contains("taking this issue up again") {
                turn.commit("before.txt", "x\n");
            } else {
                assert!(turn.prompt.contains("git log"), "{}", turn.prompt);
                turn.commit("after.txt", "y\n");
                turn.done("carried on");
            }
        });
        let runtimes: Vec<Arc<dyn Runtime>> = vec![rt.clone()];
        let w = world(runtimes, |_| {});
        let main = repo(w.dir.path(), "app");
        (w.board.create(new("Survive", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        let working = wait_stage(&w.board, "1", StageKind::Working);
        let session_id = working.latest_session_id().unwrap().clone();
        // Another process cannot take the board while this one holds it.
        let busy = open_board(&w.store, w.registry.clone(), config(w.dir.path()));
        assert!(matches!(busy, Err(BoardError::Busy(_))));
        w.board.close().await;

        let (board, runtime, _ctx) = open_board(&w.store, w.registry.clone(), config(w.dir.path())).unwrap();
        let issue = board_issue(&board, "1").unwrap();
        assert_eq!(issue.stage.stuck, Some(StuckReason::Interrupted));
        let session = board_session(&board, &session_id).unwrap();
        assert_eq!(session.phase, Phase::resting());
        assert_eq!(session.last_run.unwrap().outcome, Outcome::Interrupted);
        assert!(!runtime.session_engine().is_live(&session_id));
        board.move_to("1", IssueStatus::Todo, None).await.unwrap();
        let done = wait_stage(&board, "1", StageKind::Reviewing);
        assert_eq!(done.latest_session_id(), Some(&session_id), "the same session, reopened");
        board.move_to("1", IssueStatus::Done, None).await.unwrap();
        assert!(exists_on(&main, "main", "before.txt") && exists_on(&main, "main", "after.txt"));
    });
}

#[test]
fn an_answer_issue_is_acknowledged_with_its_conclusion() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::new("t", quick(), |turn| {
            turn.report(r#"{"status":"done","summary":"found it","answer":{"conclusion":"It is 42.","evidence":["README.md:1"]}}"#);
        });
        let w = world(vec![rt], |_| {});
        let issue = (w.board.create(NewIssue {
            deliver: Deliverable::Answer,
            ..new("What is it?", None)
        }))
        .await
        .unwrap();
        assert_eq!(issue.deliver, Deliverable::Answer);
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        let reviewing = wait_stage(&w.board, "1", StageKind::Reviewing);
        assert_eq!(reviewing.answer.as_ref().unwrap().conclusion, "It is 42.");
        assert_eq!(reviewing.stage.lead, Some(vibevalley_protocol::IssueAct::Acknowledge));
        w.board.move_to("1", IssueStatus::Done, None).await.unwrap();
        assert_eq!(board_issue(&w.board, "1").unwrap().delivered, Some(Landing::None));
    });
}

#[test]
fn an_answer_issue_in_a_repo_without_a_conclusion_is_stuck() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::new("t", Script::new().turn(vec![]), |_| {});
        let w = world(vec![rt], |_| {});
        let main = repo(w.dir.path(), "app");
        let mut ask = new("Why?", Some(&main));
        ask.deliver = Deliverable::Answer;
        w.board.create(ask).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        let stuck = wait_stage(&w.board, "1", StageKind::Stuck);
        assert_eq!(stuck.stage.stuck, Some(StuckReason::Failed));
    });
}

#[test]
fn a_branch_issue_keeps_its_autonomous_branch() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::new("t", quick(), |turn| {
            git(&turn.cwd, &["checkout", "-q", "-b", "feat/issue-1"]);
            turn.commit("b.txt", "b\n");
            turn.done("ok");
        });
        let w = world(vec![rt], |_| {});
        let main = repo(w.dir.path(), "app");
        let mut b = new("Branch only", Some(&main));
        b.deliver = Deliverable::Branch;
        w.board.create(b).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        wait_stage(&w.board, "1", StageKind::Reviewing);
        w.board.move_to("1", IssueStatus::Done, None).await.unwrap();
        assert_eq!(board_issue(&w.board, "1").unwrap().delivered, Some(Landing::Kept));
        assert!(exists_on(&main, "feat/issue-1", "b.txt") && !exists_on(&main, "main", "b.txt"));
    });
}

#[test]
fn a_quiet_session_is_stuck_until_it_speaks() {
    v_core::testing::async_test(async {
        let gate = TurnGate::new();
        let rt = HookRuntime::new("t", gate.script("back"), |turn| turn.done("ok"));
        let w = world(vec![rt], |c| c.quiet_after = Duration::from_millis(25));
        let main = repo(w.dir.path(), "app");
        (w.board.create(new("Quiet", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        let quiet = wait_issue(&w.board, "1", "quiet", |t| t.stage.stuck == Some(StuckReason::Quiet));
        assert_eq!(quiet.status, IssueStatus::InProgress);
        assert_eq!(board_bundle(&w.board).inbox.items[0].kind, vibevalley_protocol::InboxKind::Quiet);
        gate.release();
        wait_stage(&w.board, "1", StageKind::Reviewing);
    });
}

#[test]
fn permission_requests_are_allowed_when_prompts_are_off() {
    v_core::testing::async_test(async {
        let script = Script::new().turn(vec![
            Step::Permission {
                request_id: "p1".into(),
                tool: "Write".into(),
                input: serde_json::json!({}),
                summary: "write".into(),
                denied: vec![Step::text("denied")],
            },
            Step::text("allowed"),
        ]);
        let w = world(vec![HookRuntime::new("t", script, |turn| turn.done("ok"))], |c| {
            c.permission = PermissionMode::Bypass;
        });
        let main = repo(w.dir.path(), "app");
        (w.board.create(new("Ask first", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        wait_stage(&w.board, "1", StageKind::Reviewing);
    });
}

#[test]
fn snapshot_reads_stored_issues() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::new("t", quick(), |turn| turn.done("ok"));
        let w = world(vec![rt], |_| {});
        let main = repo(w.dir.path(), "app");
        for n in 0..5 {
            (w.board.create(new(&format!("n{n}"), Some(&main)))).await.unwrap();
        }
        let snapshot = Board::snapshot(&w.store).await.unwrap();
        assert_eq!(snapshot.board.issues.len(), 5);
    });
}

#[test]
fn a_queued_issue_waits_for_the_issue_it_is_blocked_by() {
    v_core::testing::async_test(async {
        let rt = HookRuntime::new("t", quick(), |turn| {
            turn.commit(&format!("{}.txt", turn.prompt.lines().next().unwrap().len()), "x\n");
            turn.done("ok");
        });
        let w = world(vec![rt], |_| {});
        let main = repo(w.dir.path(), "app");
        (w.board.create(new("Base", Some(&main)))).await.unwrap();
        let mut after = new("After", Some(&main));
        after.blocked_by = vec!["1".into()];
        w.board.create(after).await.unwrap();
        w.board.dispatch_to_agent("2", "t", "").await.unwrap();
        assert_eq!(board_issue(&w.board, "2").unwrap().stage.state, StageKind::Queued);
        w.board.dispatch_to_agent("1", "t", "").await.unwrap();
        wait_stage(&w.board, "1", StageKind::Reviewing);
        w.board.refresh_queue().await.unwrap();
        assert_eq!(board_issue(&w.board, "2").unwrap().stage.state, StageKind::Queued, "in review is not done");
        w.board.move_to("1", IssueStatus::Done, None).await.unwrap();
        wait_stage(&w.board, "2", StageKind::Reviewing);
        // A cycle is refused.
        let mut circle = new("Circle", Some(&main));
        circle.parent = Some("2".into());
        circle.blocked_by = vec!["2".into()];
        assert!(w.board.create(circle).await.is_err());
    });
}

#[test]
fn regression_concurrent_dispatch_enforces_space_limit() {
    v_core::testing::async_test(async {
        let gate = TurnGate::new();
        let rt = HookRuntime::new("t", gate.script("done"), |turn| turn.done("ok"));
        let w = world(vec![rt], |c| c.space_limit = 1);
        let a = repo(w.dir.path(), "a");
        let b = repo(w.dir.path(), "b");
        (w.board.create(new("First", Some(&a)))).await.unwrap();
        (w.board.create(new("Second", Some(&b)))).await.unwrap();

        let (r1, r2) = (async { tokio::join!(w.board.dispatch_to_agent("1", "t", ""), w.board.dispatch_to_agent("2", "t", "")) }).await;
        assert!(r1.is_ok());
        assert!(r2.is_ok());

        let s1 = board_issue(&w.board, "1").unwrap().stage.state;
        let s2 = board_issue(&w.board, "2").unwrap().stage.state;
        assert_eq!(
            [s1, s2].into_iter().filter(|&s| s == StageKind::Working).count(),
            1,
            "space_limit=1 must allow at most one working issue: ({s1:?}, {s2:?})"
        );
        assert_eq!(
            [s1, s2].into_iter().filter(|&s| s == StageKind::Queued).count(),
            1,
            "second concurrent dispatch must queue: ({s1:?}, {s2:?})"
        );

        gate.release_n(2);
        wait_stage(&w.board, "1", StageKind::Reviewing);
        wait_stage(&w.board, "2", StageKind::Reviewing);
    });
}
