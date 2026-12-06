//! Editing, deleting, reviewing, and the runs a timeline is made of.

use std::path::Path;

use crate::support::*;
use vibevalley_protocol::{IssueStageKind as StageKind, IssueUpdate, MilestoneKind, Outcome, RunTriggerKind};
use vibevalley_server::issue::{BoardError, NewIssue};

fn new(title: &str, repo: Option<&Path>) -> NewIssue {
    NewIssue {
        title: title.into(),
        repo: repo.map(Path::to_path_buf),
        agent: "t".into(),
        ..Default::default()
    }
}

#[test]
fn an_unsent_issue_is_edited_placed_and_deleted() {
    v_core::testing::async_test(async {
        let w = world(vec![HookRuntime::new("t", quick(), |turn| turn.done("ok"))], |_| {});
        let main = repo(w.dir.path(), "app");
        let a = (w.board.create(new("First", Some(&main)))).await.unwrap();
        let b = (w.board.create(new("Second", Some(&main)))).await.unwrap();
        let edited = (w.board.edit(
            &b.id,
            &IssueUpdate {
                title: Some("Renamed\nwith more words".into()),
                acceptance: Some(vec![" one ".into(), "".into()]),
                agent: Some("".into()),
                before: Some(a.id.clone()),
                ..Default::default()
            },
        ))
        .await
        .unwrap();
        assert_eq!(edited.title, "Renamed");
        assert_eq!(edited.description, "with more words");
        let rows = w.board.acceptance_rows(&edited).await;
        assert_eq!(rows.iter().map(|r| r.standard.as_str()).collect::<Vec<_>>(), ["one"]);
        assert_eq!(edited.assigned_agent(), None);
        let ranks: Vec<(String, Option<i64>)> = board_issues(&w.board).into_iter().map(|i| (i.id, i.rank)).collect();
        let rank = |id: &str| ranks.iter().find(|r| r.0 == id).unwrap().1.unwrap_or(0);
        assert!(rank(&b.id) < rank(&a.id), "{ranks:?}");

        w.board.remove(&b.id).await.unwrap();
        assert!(board_issue(&w.board, &b.id).is_none());
        assert!(board_issue(&w.board, &a.id).is_some());
    });
}

#[test]
fn a_sent_issue_keeps_what_was_asked_and_its_runs_make_the_timeline() {
    v_core::testing::async_test(async {
        let round = std::sync::atomic::AtomicUsize::new(0);
        let w = world(
            vec![HookRuntime::new("t", quick(), move |turn| {
                let n = round.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
                turn.commit("f.txt", &format!("{n}\n"));
                turn.done("Made f.txt");
            })],
            |_| {},
        );
        let main = repo(w.dir.path(), "app");
        let issue = (w.board.create(new("Make f", Some(&main)))).await.unwrap();
        w.board.dispatch_to_agent(&issue.id, "t", "").await.unwrap();
        wait_stage(&w.board, &issue.id, StageKind::Reviewing);

        let refused = (w.board.edit(
            &issue.id,
            &IssueUpdate {
                description: Some("more".into()),
                ..Default::default()
            },
        ))
        .await;
        assert!(matches!(refused, Err(BoardError::Other(_))), "{refused:?}");
        assert!(w.board.remove(&issue.id).await.is_err());
        let renamed = (w.board.edit(
            &issue.id,
            &IssueUpdate {
                title: Some("Make f now".into()),
                ..Default::default()
            },
        ))
        .await
        .unwrap();
        assert_eq!(renamed.title, "Make f now");

        // Failing needs words; failing with findings sends another round.
        assert!(w.board.review(&issue.id, false, &[], "", None).await.is_err());
        (w.board.review(&issue.id, false, &["it is wrong".into()], "", None)).await.unwrap();
        let back = wait_issue(&w.board, &issue.id, "second round handed back", |i| {
            i.stage.state == StageKind::Reviewing && i.findings.len() == 1
        });
        assert!(!back.findings[0].resolved);
        let passed = w.board.review(&issue.id, true, &[], "", None).await.unwrap();
        assert!(passed.reviewed_at.is_some() && passed.findings[0].resolved);

        let runs = w.board.runs(&issue.id).await.unwrap();
        assert_eq!(runs.len(), 2, "{runs:?}");
        assert_eq!(runs[0].triggered_by.kind, RunTriggerKind::Issue);
        assert_eq!(runs[1].triggered_by.kind, RunTriggerKind::Comment);
        assert!(runs.iter().all(|r| r.outcome == Some(Outcome::Completed) && r.summary == "Made f.txt"));
        let timeline = vibevalley_core::brief::milestones_of(&passed, &runs, &[], |_| Some("helper".into()), |_| None, |id| id.to_owned());
        let kinds: Vec<MilestoneKind> = timeline.milestones.iter().map(|m| m.kind).collect();
        assert_eq!(kinds.first(), Some(&MilestoneKind::Opened), "{kinds:?}");
        assert_eq!(kinds.last(), Some(&MilestoneKind::Accepted), "{kinds:?}");
        assert!(kinds.contains(&MilestoneKind::Rejected));
        assert!(timeline.milestones.windows(2).all(|w| w[0].at <= w[1].at), "{:?}", timeline.milestones);
        let reported: Vec<_> = timeline.milestones.iter().filter(|m| m.kind == MilestoneKind::Reported).collect();
        assert_eq!(reported.len(), 2, "{:?}", timeline.milestones);
        assert_eq!(reported[0].run.as_deref(), Some(runs[0].id.as_str()));
        assert_eq!(reported[1].run.as_deref(), Some(runs[1].id.as_str()));
        assert!(
            reported
                .iter()
                .all(|m| m.said.as_deref() == Some("Made f.txt") && !m.text.contains("Made f.txt"))
        );
        let second_start = timeline
            .milestones
            .iter()
            .find(|m| m.kind == MilestoneKind::Started && m.run.as_deref() == Some(runs[1].id.as_str()))
            .expect("comment-triggered run emits Started milestone");
        assert_eq!(second_start.said, None);
    });
}
