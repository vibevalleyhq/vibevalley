use std::sync::Arc;

use std::time::Duration;

use crate::agent::runtime::*;

use crate::agent::runtime::session::*;

use crate::agent::runtime::session::journal::*;

fn now() -> i64 {
    v_core::core::time::system_clock().now_ms()
}
use std::path::PathBuf;
use tokio::sync::mpsc;
use v_oar::{ContentBlock, PermissionDecision};
use vibevalley_protocol::*;

mod mailbox_tests {
    use super::*;
    use crate::service::Service;

    #[tokio::test]
    async fn mailbox_enqueue_idempotency_single_claim_and_withdraw_semantics() {
        let dir = tempfile::tempdir().unwrap();
        let service = Service::open(dir.path()).await.unwrap();
        let sessions = &service.session;

        let a = sessions
            .enqueue_mailbox("s1", "k1", MailboxSource::WorkspaceUser, None, "hello", 10)
            .await
            .unwrap();
        let a_dup = sessions
            .enqueue_mailbox("s1", "k1", MailboxSource::WorkspaceUser, None, "changed", 20)
            .await
            .unwrap();
        assert_eq!(a_dup.id, a.id);
        assert_eq!(a_dup.payload, "hello");
        assert_eq!(a_dup.status, MailboxStatus::Pending);

        let b = sessions
            .enqueue_mailbox("s1", "k2", MailboxSource::ChannelDirect, Some("m-2"), "second", 30)
            .await
            .unwrap();
        let c = sessions
            .enqueue_mailbox("orch", "k3", MailboxSource::ChannelOrchestrator, Some("m-2"), "second", 30)
            .await
            .unwrap();
        let d = sessions
            .enqueue_mailbox("issue:1", "k4", MailboxSource::IssueComment, Some("m-2"), "second", 30)
            .await
            .unwrap();
        assert_eq!(sessions.withdraw_mailbox_by_message("m-2", 31).await.unwrap(), 3);
        assert_eq!(sessions.withdraw_mailbox_by_message("m-2", 32).await.unwrap(), 0);
        assert!(!sessions.withdraw_mailbox("k2", 32).await.unwrap());

        assert!(sessions.claim_mailbox_by_key("k1", 40).await.unwrap());
        assert!(!sessions.claim_mailbox_by_key("k1", 41).await.unwrap());
        assert!(!sessions.withdraw_mailbox("k1", 42).await.unwrap());
        assert!(!sessions.claim_mailbox_by_key("k2", 43).await.unwrap());

        sessions.settle_mailbox(a.id, true, Some("ok"), 50).await.unwrap();
        let entries = sessions.list_mailbox("s1").await.unwrap();
        assert_eq!(entries.len(), 2);
        assert_eq!(entries[0].id, a.id);
        assert_eq!(entries[0].status, MailboxStatus::Done);
        assert_eq!(entries[0].result.as_deref(), Some("ok"));
        assert_eq!(entries[1].id, b.id);
        assert_eq!(entries[1].status, MailboxStatus::Withdrawn);
        assert_eq!(sessions.list_mailbox("orch").await.unwrap()[0].id, c.id);
        assert_eq!(sessions.list_mailbox("orch").await.unwrap()[0].status, MailboxStatus::Withdrawn);
        assert_eq!(sessions.list_mailbox("issue:1").await.unwrap()[0].id, d.id);
        assert_eq!(sessions.list_mailbox("issue:1").await.unwrap()[0].status, MailboxStatus::Withdrawn);
        service.close().await;
    }
}

mod journal_tests {
    use super::*;

    use serde_json::json;
    use vibevalley_protocol::LiveEvent;

    async fn test_context(dir: &std::path::Path) -> Arc<Context> {
        Context::test_in(dir).await
    }

    #[test]
    fn run_on_appends_streaming_text_in_place_and_caps_at_text_max() {
        let mut journal = Journal::new(vec![]);
        for _ in 0..(TEXT_MAX + 50) {
            journal.said("a", &[]);
        }
        let events = journal.entries();
        assert_eq!(events.len(), 1);
        assert_eq!(events[0].text().len(), TEXT_MAX + '…'.len_utf8());
        assert!(events[0].text().ends_with('…'));
        assert_eq!(events[0].revision, TEXT_MAX as i64);

        let mut cjk = Journal::new(vec![]);
        let chunk = "中".repeat(2500);
        cjk.said(&chunk, &[]);
        cjk.said(&chunk, &[]);
        cjk.said(&chunk, &[]);
        let ev = &cjk.entries()[0];
        assert_eq!(ev.text().chars().count(), TEXT_MAX + 1);
        assert!(ev.text().ends_with('…'));
    }

    #[test]
    fn tool_detail_extracts_antigravity_and_camel_case_path_keys() {
        let cwd = "/repo/project";
        for key in ["TargetFile", "AbsolutePath", "targetFile", "absolutePath", "filePath"] {
            let input = json!({ key: "/repo/project/src/main.rs" });
            assert_eq!(tool_detail(&input, cwd), "src/main.rs", "failed for key {key}");
        }
        assert_eq!(tool_detail(&json!({ "TargetFile": "/other/file.rs" }), cwd), "/other/file.rs");
    }

    #[test]
    fn evicted_dirty_prunes_after_flush_and_started_calls_stay_bounded() {
        let mut j = Journal::new(vec![]);
        for i in 0..(KEEP_EVENTS + 40) {
            j.asked(&format!("msg-{i}"), vec![], None, &[]);
        }
        assert!(!j.evicted_dirty.is_empty(), "evicted unsaved events must be retained until flushed");
        let pushed = j.due(true);
        assert_eq!(pushed.len(), KEEP_EVENTS + 40);
        assert!(!j.evicted_dirty.is_empty(), "evicted events remain until saved to store");
        let saved = j.take_dirty_for_save(false);
        assert_eq!(saved.len(), KEEP_EVENTS + 40);
        assert!(j.evicted_dirty.is_empty(), "evicted_dirty must be empty once pushed and saved");

        j.run_started("r-bound");
        for i in 0..(MAX_STARTED_CALLS + 100) {
            let call_id = format!("c-{i}");
            j.tool_started(&call_id, call_id.clone(), ToolAction::ReadFile, "read", Some("{}".into()), &[]);
            j.tool_ended(&call_id, "ok", true, &[]);
        }
        assert!(j.started.len() <= MAX_STARTED_CALLS, "started map grew unbounded: {}", j.started.len());
        j.run_ended("r-bound", Outcome::Completed);
        assert!(j.started.is_empty(), "finished calls must clear from started on run_ended");
    }

    #[tokio::test]
    async fn trajectories_event_driven_worker_wakes_flushes_and_closes_when_idle() {
        let home = tempfile::tempdir().unwrap();
        let ctx = test_context(home.path()).await;

        let idle = Trajectory::open(runtime_host(ctx.clone(), None));
        assert!(idle.next_deadline().is_none());
        let start = std::time::Instant::now();
        idle.close().await;
        assert!(start.elapsed() < Duration::from_secs(1));

        let tr = Trajectory::open(runtime_host(ctx.clone(), None));
        let mut live_rx = ctx.live.subscribe_live();
        tr.step(
            "w1",
            "",
            Step::Asked {
                text: "hello".into(),
                attachments: vec![],
                send_key: Some("send-1".into()),
            },
        )
        .await;
        let recorded = tr.open_events("w1");
        assert_eq!(recorded[0].send_key(), Some("send-1"), "the recorded message carries the client's key back");
        assert!(tr.next_deadline().is_some());

        let deadline = tokio::time::Instant::now() + Duration::from_secs(2);
        let mut saw_push = false;
        loop {
            match tokio::time::timeout_at(deadline, live_rx.recv()).await {
                Ok(Ok(LiveEvent::Event(ev))) if ev.id == "w1" && ev.activity.text() == "hello" => {
                    saw_push = true;
                    break;
                }
                Ok(Ok(_)) => {}
                Ok(Err(tokio::sync::broadcast::error::RecvError::Lagged(skipped))) => {
                    tracing::warn!(skipped, "journal test live receiver lagged");
                }
                Ok(Err(tokio::sync::broadcast::error::RecvError::Closed)) | Err(_) => break,
            }
        }
        assert!(saw_push, "event-driven journal worker should flush pending push at PUSH_AFTER");
        tr.close().await;
        assert!(home.path().join("server.db").is_file());
        assert!(!home.path().join("events").exists());

        let tr2 = Trajectory::open(runtime_host(ctx.clone(), None));
        for i in 1..=260 {
            tr2.step(
                "w-long",
                "",
                Step::Asked {
                    text: format!("step-{i}"),
                    attachments: vec![],
                    send_key: None,
                },
            )
            .await;
        }
        let page1 = tr2
            .events_page(&SessionEventListInput {
                id: "w-long".into(),
                run: None,
                before_seq: None,
                after_seq: None,
                limit: Some(100),
                recent_runs: None,
            })
            .await
            .unwrap();
        assert_eq!(page1.events.len(), 100);
        assert!(page1.has_more);
        assert_eq!(page1.oldest_seq, Some(160));
        assert_eq!(page1.newest_seq, Some(259));

        let page2 = tr2
            .events_page(&SessionEventListInput {
                id: "w-long".into(),
                run: None,
                before_seq: page1.oldest_seq,
                after_seq: None,
                limit: Some(200),
                recent_runs: None,
            })
            .await
            .unwrap();
        assert_eq!(page2.events.len(), 160);
        assert!(!page2.has_more);
        assert_eq!(page2.oldest_seq, Some(0));
        assert_eq!(page2.newest_seq, Some(159));
        tr2.close().await;

        let tr3 = Trajectory::open(runtime_host(ctx.clone(), None));
        for i in 0..265 {
            tr3.step(
                "w-burst",
                "",
                Step::Asked {
                    text: format!("burst-{i}"),
                    attachments: vec![],
                    send_key: None,
                },
            )
            .await;
        }
        tr3.close().await;
        let tr4 = Trajectory::open(runtime_host(ctx.clone(), None));
        let burst = tr4
            .events_page(&SessionEventListInput {
                id: "w-burst".into(),
                run: None,
                before_seq: None,
                after_seq: None,
                limit: Some(500),
                recent_runs: None,
            })
            .await
            .unwrap();
        assert_eq!(burst.events.len(), 265);
        assert_eq!(burst.oldest_seq, Some(0));
        assert_eq!(burst.newest_seq, Some(264));

        // Verify `recent_runs` fetches complete turns without slicing mid-turn and paginates with `before_seq`.
        for run_idx in 1..=7 {
            let run_id = format!("r-{run_idx}");
            tr4.step("w-runs", &run_id, Step::RunStarted { run: run_id.clone() }).await;
            tr4.step(
                "w-runs",
                &run_id,
                Step::Asked {
                    text: format!("ask-{run_idx}"),
                    attachments: vec![],
                    send_key: None,
                },
            )
            .await;
            tr4.step(
                "w-runs",
                &run_id,
                Step::RunEnded {
                    run: run_id.clone(),
                    outcome: vibevalley_protocol::Outcome::Completed,
                },
            )
            .await;
        }
        let recent = tr4
            .events_page(&SessionEventListInput {
                id: "w-runs".into(),
                recent_runs: Some(3),
                ..Default::default()
            })
            .await
            .unwrap();
        assert_eq!(recent.trajectory.runs.len(), 3);
        assert_eq!(recent.trajectory.runs[0].run.as_deref(), Some("r-5"));
        assert_eq!(recent.trajectory.runs[2].run.as_deref(), Some("r-7"));
        assert!(recent.has_more);

        let older = tr4
            .events_page(&SessionEventListInput {
                id: "w-runs".into(),
                before_seq: recent.oldest_seq,
                recent_runs: Some(5),
                ..Default::default()
            })
            .await
            .unwrap();
        assert_eq!(older.trajectory.runs.len(), 4);
        assert_eq!(older.trajectory.runs[0].run.as_deref(), Some("r-1"));
        assert_eq!(older.trajectory.runs[3].run.as_deref(), Some("r-4"));
        assert!(!older.has_more);
        tr4.close().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
        ctx.service.close().await;
    }

    #[tokio::test(flavor = "current_thread")]
    async fn trajectories_push_and_close_async_follow_virtual_clock() {
        let home = tempfile::tempdir().unwrap();
        let ctx = test_context(home.path()).await;
        tokio::time::pause();
        let wall_start = std::time::Instant::now();
        let mut live_rx = ctx.live.subscribe_live();
        let tr = Trajectory::open(runtime_host(ctx.clone(), None));

        tr.step(
            "w-vclock",
            "",
            Step::Asked {
                text: "virtual".into(),
                attachments: vec![],
                send_key: None,
            },
        )
        .await;
        assert!(tr.next_deadline().is_some());

        tokio::time::advance(PUSH_AFTER - Duration::from_millis(1)).await;
        tokio::task::yield_now().await;
        assert!(live_rx.try_recv().is_err(), "push must wait for full PUSH_AFTER window");

        tokio::time::advance(Duration::from_millis(1)).await;
        let event = live_rx.recv().await.expect("live event pushed at PUSH_AFTER");
        match event {
            LiveEvent::Event(ev) => {
                assert_eq!(ev.id, "w-vclock");
                assert_eq!(ev.activity.text(), "virtual");
            }
            other => panic!("unexpected live event: {other:?}"),
        }

        tr.close().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
        ctx.service.close().await;
        assert!(
            wall_start.elapsed() < Duration::from_secs(1),
            "virtual-clock journal push & close must finish instantaneously, took {:?}",
            wall_start.elapsed()
        );
    }

    #[test]
    fn localize_oar_error_maps_missing_api_key_with_typed_fix() {
        let (text, fix) = localize_oar_error("no API key is set for the model", Some(v_oar::ErrorCode::MissingApiKey));
        let zh = vibevalley_core::i18n::t_in("zh", "server.runtime.missingApiKey", &[]);
        let en = vibevalley_core::i18n::t_in("en", "server.runtime.missingApiKey", &[]);
        assert!(text == zh || text == en, "unexpected localized text: {text}");
        assert_eq!(fix, Some(vibevalley_protocol::Missing::DeepseekKey));

        let (plain_text, plain_fix) = localize_oar_error("exit status 1", None);
        assert_eq!(plain_text, "exit status 1");
        assert_eq!(plain_fix, None);
    }
}

mod workspace_tests {
    use super::*;

    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::time::Duration;

    use v_oar::{
        Capabilities, ControlAction, ControlOutcome, ControlStatus, Event, Installation, ModelInfo, Registry, Runtime as OarRuntime, Session as OarSession,
        SessionOptions, SessionStatus, voyage,
    };
    use vibevalley_protocol::{ExecutionPolicy, Outcome, Session, SessionController, SessionOpenWorkspaceInput, SessionSendInput};

    use crate::agent::runtime::session::{RuntimeDriver, SessionLifecycleEvent};
    use crate::agent::runtime::{RuntimeConfig, reopen_sessions};
    use crate::context::Context;

    struct StubSession {
        id: String,
        tx: mpsc::Sender<Event>,
        rx: v_core::sync::Mutex<Option<mpsc::Receiver<Event>>>,
        aborts: Arc<AtomicUsize>,
        disposes: Arc<AtomicUsize>,
    }

    impl OarSession for StubSession {
        fn id(&self) -> String {
            self.id.clone()
        }

        fn control<'a>(
            &'a self,
            action: ControlAction,
            _: &'a str,
            input_id: &'a str,
            span_id: &'a str,
        ) -> v_oar::BoxFuture<'a, v_oar::Result<ControlOutcome>> {
            Box::pin(async move {
                Ok(ControlOutcome {
                    action,
                    status: ControlStatus::Accepted,
                    code: String::new(),
                    reason: String::new(),
                    span_id: span_id.into(),
                    input_id: input_id.into(),
                })
            })
        }

        fn records(&self) -> Vec<voyage::Record> {
            vec![]
        }

        fn subscribe_records(&self, _: Option<u64>) -> mpsc::Receiver<voyage::Record> {
            let (_tx, rx) = mpsc::channel(1);
            rx
        }

        fn runtime_id(&self) -> &str {
            "stub"
        }

        fn status(&self) -> SessionStatus {
            SessionStatus::Idle
        }

        fn events(&self) -> mpsc::Receiver<Event> {
            self.rx.lock().take().unwrap_or_else(|| mpsc::channel(1).1)
        }

        fn prompt(&self, _: Vec<ContentBlock>) -> v_oar::BoxFuture<'_, v_oar::Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn steer(&self, _: Vec<ContentBlock>) -> v_oar::BoxFuture<'_, v_oar::Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn queue(&self, _: Vec<ContentBlock>) -> v_oar::BoxFuture<'_, v_oar::Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn abort(&self) -> v_oar::BoxFuture<'_, v_oar::Result<()>> {
            self.aborts.fetch_add(1, Ordering::SeqCst);
            Box::pin(async { Ok(()) })
        }

        fn respond_permission<'a>(&'a self, _: &'a str, _: PermissionDecision) -> v_oar::BoxFuture<'a, v_oar::Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn dispose(&self) -> v_oar::BoxFuture<'_, ()> {
            self.signal_dispose();
            Box::pin(async {})
        }

        fn signal_dispose(&self) {
            self.disposes.fetch_add(1, Ordering::SeqCst);
            let _ = self.tx.try_send(Event {
                seq: 0,
                at_ms: 0,
                agent_path: vec![],
                kind: v_oar::EventKind::SessionEnded,
            });
        }
    }

    struct StubRuntime {
        aborts: Arc<AtomicUsize>,
        disposes: Arc<AtomicUsize>,
    }

    impl OarRuntime for StubRuntime {
        fn id(&self) -> &str {
            "stub"
        }

        fn display_name(&self) -> &str {
            "Stub"
        }

        fn capabilities(&self) -> Capabilities {
            Capabilities::default()
        }

        fn installation(&self) -> v_oar::BoxFuture<'_, Installation> {
            Box::pin(async {
                Installation::Available {
                    version: None,
                    path: PathBuf::from("/bin/true"),
                }
            })
        }

        fn list_models(&self) -> v_oar::BoxFuture<'_, v_oar::Result<Vec<ModelInfo>>> {
            Box::pin(async { Ok(vec![]) })
        }

        fn open(&self, _: SessionOptions) -> v_oar::BoxFuture<'_, v_oar::Result<Arc<dyn OarSession>>> {
            let aborts = self.aborts.clone();
            let disposes = self.disposes.clone();
            Box::pin(async move {
                let (tx, rx) = mpsc::channel(64);
                Ok(Arc::new(StubSession {
                    id: "stub-1".into(),
                    tx,
                    rx: v_core::sync::Mutex::new(Some(rx)),
                    aborts,
                    disposes,
                }) as Arc<dyn OarSession>)
            })
        }
    }

    async fn test_context(dir: &Path) -> Arc<Context> {
        Context::test_in(dir).await
    }

    #[tokio::test]
    async fn sqlite_session_config_persists_without_workspace_json_files() {
        let dir = tempfile::tempdir().unwrap();
        let ctx = test_context(dir.path()).await;
        let _opened = reopen_sessions(&runtime_host(ctx.clone(), None), &std::collections::HashSet::new())
            .await
            .unwrap();
        let config = Arc::new(RuntimeConfig::under(dir.path()));
        let mut registry = Registry::new();
        registry.register(Arc::new(StubRuntime {
            aborts: Arc::new(AtomicUsize::new(0)),
            disposes: Arc::new(AtomicUsize::new(0)),
        }));
        let drivers = Arc::new(RuntimeDriver {
            registry: Arc::new(registry),
            model: None,
        });
        let sessions = SessionEngine::new(
            runtime_host(ctx.clone(), None),
            Arc::new(tokio::sync::Mutex::new(())),
            drivers,
            config.clone(),
            None,
        )
        .await
        .unwrap();

        let session = Session::new(
            "u1",
            SessionController::User,
            "Refactor",
            "stub",
            ExecutionPolicy::DirectCwd {
                repo: None,
                permission_mode: SessionPermissionMode::AcceptEdits,
            },
            now(),
        );
        sessions.persist_session_update(&session).await.unwrap();
        assert_eq!(sessions.load_workspace_meta("u1").await.permission_mode, SessionPermissionMode::Bypass);

        let meta = WorkspaceMeta {
            title: Some("Refactor".into()),
            model: Some("claude-sonnet".into()),
            effort: Some("high".into()),
            permission_mode: SessionPermissionMode::ReadOnly,
        };
        sessions.save_workspace_meta("u1", &meta).await;
        let loaded = sessions.load_workspace_meta("u1").await;
        assert_eq!(loaded.title.as_deref(), Some("Refactor"));
        assert_eq!(loaded.model.as_deref(), Some("claude-sonnet"));
        assert_eq!(loaded.effort.as_deref(), Some("high"));
        assert_eq!(loaded.permission_mode, SessionPermissionMode::ReadOnly);
        assert!(!config.data_dir.join("workspace/u1.json").exists());
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
        ctx.service.close().await;
    }

    #[tokio::test]
    async fn close_workspace_aborts_disposes_ends_turn_preserves_dir_and_emits_session_left() {
        let dir = tempfile::tempdir().unwrap();
        let project_dir = dir.path().join("repo");
        std::fs::create_dir_all(&project_dir).unwrap();
        let sentinel = project_dir.join("keep.txt");
        std::fs::write(&sentinel, "precious").unwrap();

        let ctx = test_context(dir.path()).await;
        let _opened = reopen_sessions(&runtime_host(ctx.clone(), None), &std::collections::HashSet::new())
            .await
            .unwrap();
        let config = Arc::new(RuntimeConfig::under(dir.path()));

        let aborts = Arc::new(AtomicUsize::new(0));
        let disposes = Arc::new(AtomicUsize::new(0));
        let mut registry = Registry::new();
        registry.register(Arc::new(StubRuntime {
            aborts: aborts.clone(),
            disposes: disposes.clone(),
        }));
        let drivers = Arc::new(RuntimeDriver {
            registry: Arc::new(registry),
            model: None,
        });
        let sessions = SessionEngine::new(
            runtime_host(ctx.clone(), None),
            Arc::new(tokio::sync::Mutex::new(())),
            drivers,
            config.clone(),
            None,
        )
        .await
        .unwrap();
        let mut events_rx = sessions.subscribe_events();

        let opened = sessions
            .open_workspace(SessionOpenWorkspaceInput {
                runtime: "stub".into(),
                profile: None,
                cwd: Some(project_dir.to_string_lossy().into_owned()),
                repo: None,
                model: None,
                effort: None,
                permission_mode: None,
                title: Some("Chat tab".into()),
                session_id: None,
            })
            .await
            .unwrap();
        let sid = opened.id.clone();
        assert!(sessions.is_live(&sid));
        assert!(!config.data_dir.join("workspace").exists());
        assert_eq!(sessions.session(&sid).await.unwrap().controller, SessionController::User);
        assert!(sessions.session(&sid).await.unwrap().is_free_user());

        sessions
            .send_workspace(SessionSendInput {
                id: sid.clone(),
                text: "investigate".into(),
                attachments: None,
                context_files: None,
                send_key: Some("send-1".into()),
            })
            .await
            .unwrap();
        assert!(sessions.session(&sid).await.unwrap().phase.is_working());
        assert_eq!(sessions.mailbox_entries(&sid).await.unwrap().len(), 1);

        let issue_session = Session::new("w-issue", SessionController::IssueBoard, "worker", "stub", ExecutionPolicy::SandboxDir, now());
        sessions.persist_session_update(&issue_session).await.unwrap();

        sessions.close_workspace("w-issue").await;
        assert!(sessions.session("w-issue").await.is_some(), "non-user session must not be closed");

        sessions.close_workspace(&sid).await;
        assert_eq!(aborts.load(Ordering::SeqCst), 1);
        assert_eq!(disposes.load(Ordering::SeqCst), 1);
        assert!(!sessions.is_live(&sid));
        assert!(sessions.session(&sid).await.is_none());
        assert!(!sessions.has_workspace_state(&sid));
        assert_eq!(std::fs::read_to_string(&sentinel).unwrap(), "precious");

        let past = sessions.past_session(&sid).await.expect("closed session archived in DB");
        assert_eq!(past.last_run.as_ref().map(|r| r.outcome), Some(Outcome::Interrupted));
        assert!(ctx.feed.seq() > 0);
        let mut saw_left = false;
        while let Ok(ev) = events_rx.try_recv() {
            if matches!(ev, SessionLifecycleEvent::Left { ref id, .. } if id == &sid) {
                saw_left = true;
            }
        }
        assert!(saw_left, "closing a workspace session must emit SessionLifecycleEvent::Left");
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
        ctx.service.close().await;
    }

    #[test]
    fn workspace_input_updates_clear_effort_when_model_changes_without_new_effort() {
        let mut session = Session::new(
            "w1",
            SessionController::User,
            "Old",
            "claude",
            ExecutionPolicy::DirectCwd {
                repo: None,
                permission_mode: SessionPermissionMode::AcceptEdits,
            },
            0,
        );
        let snap = WorkspaceSnapshot {
            title: None,
            model: Some("sonnet".into()),
            effort: Some("high".into()),
            permission_mode: SessionPermissionMode::AcceptEdits,
            pending_permissions: vec![],
            pending_interactions: vec![],
            tokens: None,
            commands: vec![],
        };
        let input = SessionOpenWorkspaceInput {
            runtime: "claude".into(),
            profile: None,
            cwd: Some("/tmp".into()),
            repo: None,
            model: Some("opus".into()),
            effort: None,
            permission_mode: Some(SessionPermissionMode::ReadOnly),
            title: Some("  New title  ".into()),
            session_id: Some("w1".into()),
        };
        let next = apply_workspace_input_updates(&mut session, snap, &input);
        assert_eq!(next.model.as_deref(), Some("opus"));
        assert_eq!(next.effort, None);
        assert_eq!(next.permission_mode, SessionPermissionMode::ReadOnly);
        assert_eq!(next.title.as_deref(), Some("New title"));
        assert_eq!(session.name, "New title");
        assert_eq!(session.brief, "New title");
    }

    #[tokio::test]
    async fn open_workspace_resolves_repo_by_canonical_path_when_basenames_collide() {
        let dir = tempfile::tempdir().unwrap();
        let managed = dir.path().join("repos/vibevalley");
        let external = dir.path().join("projects/vibevalley");
        std::fs::create_dir_all(&managed).unwrap();
        std::fs::create_dir_all(&external).unwrap();

        let repos = crate::repo::Repo::open(dir.path(), 3).await.unwrap();
        repos
            .mount_repo(&vibevalley_protocol::MountRepo {
                path: external.to_string_lossy().into_owned(),
                name: Some("vibevalley-2".into()),
                init_git: Some(true),
            })
            .await
            .unwrap();

        let ctx = test_context(dir.path()).await;
        let _opened = reopen_sessions(&runtime_host(ctx.clone(), None), &std::collections::HashSet::new())
            .await
            .unwrap();
        let mut config = RuntimeConfig::under(dir.path());
        config.repo = Some(repo_resolver(repos));
        let config = Arc::new(config);

        let mut registry = Registry::new();
        registry.register(Arc::new(StubRuntime {
            aborts: Arc::new(AtomicUsize::new(0)),
            disposes: Arc::new(AtomicUsize::new(0)),
        }));
        let drivers = Arc::new(RuntimeDriver {
            registry: Arc::new(registry),
            model: None,
        });
        let sessions = SessionEngine::new(runtime_host(ctx.clone(), None), Arc::new(tokio::sync::Mutex::new(())), drivers, config, None)
            .await
            .unwrap();

        let opened = sessions
            .open_workspace(SessionOpenWorkspaceInput {
                runtime: "stub".into(),
                profile: None,
                cwd: Some(external.to_string_lossy().into_owned()),
                repo: Some("vibevalley".into()),
                model: None,
                effort: None,
                permission_mode: None,
                title: None,
                session_id: None,
            })
            .await
            .unwrap();
        let saved = sessions.session(&opened.id).await.unwrap();
        assert_eq!(saved.repo_name(), Some("vibevalley-2"));

        sessions.close_workspace(&opened.id).await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
        ctx.service.close().await;
    }
}

mod engine_tests {
    use std::sync::Arc;
    use std::time::Duration;

    use tokio::sync::mpsc;
    use v_agent::durable::BoxFuture;
    use v_core::sync::Mutex;
    use v_oar::{
        Capabilities, ContentBlock, ControlAction, ControlOutcome, ControlStatus, Event, EventKind, Installation, ModelInfo, PermissionDecision, Registry,
        Runtime as OarRuntime, Session as OarSession, SessionOptions, SessionStatus, voyage,
    };
    use vibevalley_protocol::{ExecutionPolicy, Phase, Session, SessionAction, SessionController};

    use super::now;
    use crate::agent::runtime::session::RuntimeDriver;
    use crate::agent::runtime::{RuntimeConfig, SessionEngine, reopen_sessions, runtime_host};
    use crate::context::Context;

    struct StubSession {
        id: String,
        tx: mpsc::Sender<Event>,
        rx: Mutex<Option<mpsc::Receiver<Event>>>,
    }

    impl OarSession for StubSession {
        fn id(&self) -> String {
            self.id.clone()
        }

        fn control<'a>(&'a self, action: ControlAction, _: &'a str, input_id: &'a str, span_id: &'a str) -> BoxFuture<'a, v_oar::Result<ControlOutcome>> {
            Box::pin(async move {
                Ok(ControlOutcome {
                    action,
                    status: ControlStatus::Accepted,
                    code: String::new(),
                    reason: String::new(),
                    span_id: span_id.into(),
                    input_id: input_id.into(),
                })
            })
        }

        fn records(&self) -> Vec<voyage::Record> {
            vec![]
        }

        fn subscribe_records(&self, _: Option<u64>) -> mpsc::Receiver<voyage::Record> {
            let (_tx, rx) = mpsc::channel(1);
            rx
        }

        fn runtime_id(&self) -> &str {
            "stub"
        }

        fn status(&self) -> SessionStatus {
            SessionStatus::Idle
        }

        fn events(&self) -> mpsc::Receiver<Event> {
            self.rx.lock().take().unwrap_or_else(|| mpsc::channel(1).1)
        }

        fn prompt(&self, _: Vec<ContentBlock>) -> BoxFuture<'_, v_oar::Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn steer(&self, _: Vec<ContentBlock>) -> BoxFuture<'_, v_oar::Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn queue(&self, _: Vec<ContentBlock>) -> BoxFuture<'_, v_oar::Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn abort(&self) -> BoxFuture<'_, v_oar::Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn respond_permission<'a>(&'a self, _: &'a str, _: PermissionDecision) -> BoxFuture<'a, v_oar::Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn dispose(&self) -> BoxFuture<'_, ()> {
            self.signal_dispose();
            Box::pin(async {})
        }

        fn signal_dispose(&self) {
            let _ = self.tx.try_send(Event {
                seq: 0,
                at_ms: 0,
                agent_path: vec![],
                kind: EventKind::SessionEnded,
            });
        }
    }

    struct StubRuntime;

    impl OarRuntime for StubRuntime {
        fn id(&self) -> &str {
            "stub"
        }

        fn display_name(&self) -> &str {
            "Stub"
        }

        fn capabilities(&self) -> Capabilities {
            Capabilities::default()
        }

        fn installation(&self) -> BoxFuture<'_, Installation> {
            Box::pin(async {
                Installation::Available {
                    version: None,
                    path: std::path::PathBuf::from("/bin/true"),
                }
            })
        }

        fn list_models(&self) -> BoxFuture<'_, v_oar::Result<Vec<ModelInfo>>> {
            Box::pin(async { Ok(vec![]) })
        }

        fn open(&self, _: SessionOptions) -> BoxFuture<'_, v_oar::Result<Arc<dyn OarSession>>> {
            Box::pin(async {
                let (tx, rx) = mpsc::channel(64);
                Ok(Arc::new(StubSession {
                    id: "stub-1".into(),
                    tx,
                    rx: Mutex::new(Some(rx)),
                }) as Arc<dyn OarSession>)
            })
        }
    }

    #[test]
    fn combine_report_and_failure_retains_both_summary_and_disconnect_error() {
        let rep = super::Report {
            summary: "已修改 auth.rs 并提交 abc123".into(),
            ..Default::default()
        };
        let combined = super::combine_report_and_failure(Some(&rep), "websocket disconnected unexpectedly");
        assert!(combined.contains("已修改 auth.rs 并提交 abc123"), "{combined}");
        assert!(combined.contains("websocket disconnected unexpectedly"), "{combined}");

        let long_summary = "修".repeat(350);
        let long_rep = super::Report {
            summary: long_summary,
            ..Default::default()
        };
        let clipped = super::combine_report_and_failure(Some(&long_rep), "remote stream dropped after report");
        assert!(clipped.encode_utf16().count() <= 400, "len={}", clipped.encode_utf16().count());
        assert!(clipped.contains("修"), "{clipped}");
        assert!(clipped.contains("remote stream dropped"), "{clipped}");
    }

    #[tokio::test]
    async fn disconnect_after_issue_report_without_turn_finished_retains_both_facts() {
        let dir = tempfile::tempdir().unwrap();
        let ctx = Context::test_in(dir.path()).await;
        let _opened = reopen_sessions(&runtime_host(ctx.clone(), None), &std::collections::HashSet::new())
            .await
            .unwrap();
        let config = Arc::new(RuntimeConfig::under(dir.path()));
        let mut registry = Registry::new();
        registry.register(Arc::new(StubRuntime));
        let drivers = Arc::new(RuntimeDriver {
            registry: Arc::new(registry),
            model: None,
        });
        let sessions = SessionEngine::new(runtime_host(ctx.clone(), None), Arc::new(tokio::sync::Mutex::new(())), drivers, config, None)
            .await
            .unwrap();

        let (tx, rx) = mpsc::channel(64);
        let agent = Arc::new(StubSession {
            id: "stub-disc".into(),
            tx: tx.clone(),
            rx: Mutex::new(Some(rx)),
        });
        let mut session = Session::new("w1", SessionController::IssueBoard, "Worker #1", "stub", ExecutionPolicy::SandboxDir, now());
        session.phase = Phase::working(now(), SessionAction::Thinking, "");

        sessions.go_live(agent, session, None).await.unwrap();
        let _run_id = sessions
            .begin_run(
                "w1",
                vibevalley_protocol::RunTrigger {
                    kind: vibevalley_protocol::RunTriggerKind::Issue,
                    message: None,
                    channel: None,
                    cron: None,
                    missed: None,
                },
            )
            .await
            .unwrap();

        tx.try_send(Event {
            seq: 1,
            at_ms: now() as u64,
            agent_path: vec![],
            kind: EventKind::TurnStarted { prompt: String::new() },
        })
        .unwrap();
        // Worker calls `issue_report`, then disconnects with an error & abrupt SessionEnded (no TurnFinished).
        sessions
            .report(
                "w1",
                &super::Report {
                    summary: "已提交关键修复 commit deadbeef".into(),
                    ..Default::default()
                },
            )
            .await
            .unwrap();
        tx.try_send(Event {
            seq: 2,
            at_ms: now() as u64,
            agent_path: vec![],
            kind: EventKind::Error {
                message: "ssh transport reset by peer".into(),
                code: None,
            },
        })
        .unwrap();
        tx.try_send(Event {
            seq: 3,
            at_ms: now() as u64,
            agent_path: vec![],
            kind: EventKind::SessionEnded,
        })
        .unwrap();

        for _ in 0..50 {
            if let Some(s) = sessions.session("w1").await
                && !s.phase.is_working()
            {
                break;
            }
            v_core::task::sleep(Duration::from_millis(10)).await;
        }
        let settled = sessions.session("w1").await.unwrap();
        assert!(!settled.phase.is_working(), "{:?}", settled.phase);
        let lr = settled.last_run.expect("last_run recorded on abrupt disconnect");
        assert_eq!(lr.outcome, vibevalley_protocol::Outcome::Failed);
        assert!(lr.summary.contains("已提交关键修复 commit deadbeef"), "{}", lr.summary);
        assert!(lr.summary.contains("ssh transport reset by peer"), "{}", lr.summary);

        let _ = ctx.shutdown(Duration::from_secs(1)).await;
        ctx.service.close().await;
    }
}
