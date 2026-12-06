//! Sessions' work logs (VibeValley `journal.test.ts`), `session.*` and the
//! `issue.watch` stream over a scripted session.

use std::sync::Arc;
use std::time::Duration;

use vibevalley_protocol::{SessionEvent, ToolAction};
use vibevalley_server::agent::runtime::{Journal, Trajectory};
use vibevalley_server::context::{Context, Http, LiveState, Outbox, PublicDownload, StateFeed, TaskGroup};
use vibevalley_server::service::Service;

fn line(e: &SessionEvent) -> String {
    let t = serde_json::to_value(e.event_type()).unwrap();
    format!(
        "{} {} {} {} {} {}",
        e.seq,
        t.as_str().unwrap(),
        e.text(),
        e.output().unwrap_or_default(),
        e.under.map(|u| u.to_string()).unwrap_or("-".into()),
        e.call().map(|u| u.to_string()).unwrap_or("-".into())
    )
}

fn bash(j: &mut Journal, call: &str, text: &str, input: Option<&str>, from: &[String]) {
    j.tool_started(call, text.into(), ToolAction::RunCommand, "bash", input.map(String::from), from);
}

#[test]
fn a_streaming_step_grows_in_place_with_its_revision() {
    let mut j = Journal::new(vec![]);
    j.said("测试", &[]);
    assert_eq!((j.entries()[0].seq, j.entries()[0].revision), (0, 0));
    j.said("通过", &[]);
    assert_eq!((j.entries()[0].revision, j.entries()[0].text()), (1, "测试通过"));
}

#[test]
fn reasoning_runs_on() {
    let mut j = Journal::new(vec![]);
    j.thought("先看", &[]);
    j.thought("路由", &[]);
    j.said("好", &[]);
    j.thought("再想想", &[]);
    bash(&mut j, "c1", "ls", Some("{}"), &[]);
    j.thought("看完了", &[]);
    let got: Vec<String> = j
        .entries()
        .iter()
        .map(|s| format!("{}:{}", serde_json::to_value(s.event_type()).unwrap().as_str().unwrap(), s.text()))
        .collect();
    assert_eq!(
        got,
        [
            "assistant/thinking:先看路由",
            "assistant/message:好",
            "assistant/thinking:再想想",
            "tool/call:ls",
            "assistant/thinking:看完了"
        ]
    );
}

#[test]
fn a_sub_agents_steps_go_under_their_call() {
    let task = vec!["task-1".to_string()];
    let ghost = vec!["ghost".to_string()];
    let mut j = Journal::new(vec![]);
    j.tool_started("task-1", "派个帮手".into(), ToolAction::Other, "Task", Some("{}".into()), &[]);
    j.said("帮手先看看", &task);
    bash(&mut j, "c1", "ls", Some("{}"), &task);
    bash(&mut j, "c1", "pwd", Some("{}"), &[]);
    j.tool_ended("c1", "a.ts", true, &task);
    j.said("帮手看完了", &task);
    j.tool_ended("c1", "/work", true, &[]);
    j.tool_ended("task-1", "看完了", true, &[]);
    j.said("好", &[]);
    j.said("，就这样", &ghost);
    let got: Vec<String> = j.entries().iter().map(line).collect();
    assert_eq!(
        got,
        [
            "0 tool/call 派个帮手  - -",
            "1 assistant/message 帮手先看看  0 -",
            "2 tool/call ls  0 -",
            "3 tool/call pwd  - -",
            "4 tool/result  a.ts 0 2",
            "5 assistant/message 帮手看完了  0 -",
            "6 tool/result  /work - 3",
            "7 tool/result  看完了 - 0",
            "8 assistant/message 好  - -",
            "9 assistant/message ，就这样  -1 -",
        ]
    );
}

fn test_ctx(home: &std::path::Path) -> Arc<Context> {
    v_core::rt::block_on(async {
        let service = Service::open(home).await.unwrap();
        Arc::new(Context::new(
            service.clone(),
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            Arc::new(Outbox::new(service)),
            Arc::new(StateFeed::new()),
            v_core::core::time::system_clock(),
            Arc::new(Http),
            Arc::new(PublicDownload),
        ))
    })
}

#[test]
fn a_log_is_kept_read_back_and_only_grows() {
    v_core::testing::async_test(async {
        vibevalley_core::i18n::set_locale("zh");
        let home = tempfile::tempdir().unwrap();
        let ctx = test_ctx(home.path());
        let tr = Trajectory::open(vibevalley_server::agent::runtime::runtime_host(ctx.clone(), None));
        tr.with_log("w1", |j| {
            j.run_started("r7");
            j.asked("加分页", vec![], None, &[]);
            bash(j, "c1", "ls", Some("{}"), &[]);
            j.tool_ended("c1", "a\nb", true, &[]);
            j.run_ended("r7", vibevalley_protocol::Outcome::Completed);
        });
        tr.finish("w1").await;
        let kept = tr.events("w1", None).await.unwrap();
        let types: Vec<String> = kept
            .iter()
            .map(|s| {
                format!(
                    "{}:{}",
                    serde_json::to_value(s.event_type()).unwrap().as_str().unwrap(),
                    s.output().unwrap_or_default()
                )
            })
            .collect();
        assert_eq!(types, ["run/start:", "user/message:", "tool/call:", "tool/result:a\nb", "run/end:"]);
        assert!(
            matches!(kept[2].action_text(), Some("跑命令" | "running a command")),
            "got {:?}",
            kept[2].action_text()
        );
        assert_eq!((tr.events("w1", Some("r7"))).await.unwrap().len(), 5);
        assert_eq!((tr.events("w1", Some("r8"))).await.unwrap().len(), 0);
        assert!(tr.events("../w1", None).await.is_none());
        tr.with_log("w1", |j| {
            j.said("还没说完", &[]);
            j.note(vibevalley_protocol::SessionEventType::RunError, "停了", &[]);
        });
        tr.finish("w1").await;
        let after = tr.events("w1", None).await.unwrap();
        assert_eq!(&after[..5], &kept[..]);
        assert_eq!(after.len(), 7);

        tr.forget("w1").await;
        assert!(tr.events("w1", None).await.is_none());
        tr.close().await;
    });
}

#[test]
fn a_grown_step_is_pushed_once() {
    v_core::testing::async_test(async {
        let home = tempfile::tempdir().unwrap();
        let ctx = test_ctx(home.path());
        let mut live = ctx.live.subscribe_live();
        let tr = Trajectory::open(vibevalley_server::agent::runtime::runtime_host(ctx.clone(), None));
        tr.with_log("w9", |j| {
            j.said("好", &[]);
            j.said("的", &[]);
        });
        let got = (async { v_core::task::timeout(Duration::from_secs(2), live.recv()).await.unwrap().unwrap() }).await;
        let vibevalley_protocol::LiveEvent::Event(e) = got else { panic!("{got:?}") };
        assert_eq!((e.id.as_str(), e.activity.text()), ("w9", "好的"));
        let second = (async { v_core::task::timeout(Duration::from_millis(500), live.recv()).await }).await;
        assert!(second.is_err());
        tr.close().await;
    });
}

#[path = "session/subagent_progress.rs"]
mod subagent_progress;
