use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::time::Duration;

use serde_json::{Value, json};
use tokio::net::TcpListener;
use tokio::sync::Notify;
use v_core::core::Secret;
use v_core::sync::Mutex;
use v_core::task::{spawn, timeout};
use v_net::ws::WsFrame;
use vibevalley_media::moss::testing::{
    AdapterContractOptions, AdapterFixture, ContractError, ProgressFixture, verify_adapter_contract, verify_progress_contract,
};
use vibevalley_media::moss::{
    AppendStatus, BoxFuture, ConnectOptions, ContextLine, DelegationBridge, LiveErrorCode, MemoryScope, OutboundFrame, PassthroughFrame, ProgressOptions,
    RunnerError, RunnerOptions, Task, TaskPurpose, TaskRunner, connect_live, runner_fn, sender_fn,
};

fn created_event(id: &str, objective: &str, purpose: &str) -> String {
    json!({
        "action": "session.delegation.created",
        "data": {
            "delegation": { "id": id, "type": "delegation", "target": "client" },
            "objective": objective,
            "purpose": purpose,
            "context": [{ "role": "user", "content": "please check" }]
        }
    })
    .to_string()
}

fn attached_event(session_id: &str) -> String {
    json!({
        "action": "session_attached",
        "data": { "session_id": session_id, "delegation": "client", "memory_scope": "session" }
    })
    .to_string()
}

fn ack_event(action: &str, event_id: &str, delegation_id: &str) -> String {
    json!({
        "action": action,
        "data": { "client_event_id": event_id, "delegation_id": delegation_id }
    })
    .to_string()
}

#[tokio::test]
async fn delegation_bridge_runs_task_emits_progress_and_clears_acks() {
    let sent = Arc::new(Mutex::new(Vec::<OutboundFrame>::new()));
    let sent_clone = sent.clone();
    let runner = runner_fn(|task, ctx| async move {
        assert_eq!(task.session_id, "s-1");
        assert_eq!(task.delegation_id, "d-1");
        assert_eq!(task.purpose, TaskPurpose::Task);
        assert!(ctx.report_progress("  scanning\tworkspace ").unwrap());
        assert!(!ctx.report_progress("scanning workspace").unwrap());
        assert!(ctx.report_progress_with("found 2 files", ProgressOptions::spoken()).unwrap());
        Ok("All checks green.".to_owned())
    });

    let bridge = DelegationBridge::new(
        RunnerOptions::new(runner),
        None,
        sender_fn(move |frame| {
            let sent = sent_clone.clone();
            async move {
                sent.lock().push(frame);
                Ok(())
            }
        }),
    )
    .unwrap();

    // Unrelated events pass through as `false`.
    assert!(!bridge.handle_text(r#"{"action":"input.transcript.done","data":{"text":"hi"}}"#).unwrap());
    // Delegation before attach fails.
    assert_eq!(
        bridge.handle_text(&created_event("d-1", "check", "task")).unwrap_err().code(),
        LiveErrorCode::SessionNotAttached
    );

    assert!(bridge.handle_text(&attached_event("s-1")).unwrap());
    assert_eq!(bridge.session_id().as_deref(), Some("s-1"));
    assert!(bridge.handle_text(&created_event("d-1", "check", "task")).unwrap());

    bridge.when_idle().await;
    bridge.flush().await;

    let frames = sent.lock().clone();
    assert_eq!(frames.len(), 3);
    assert!(matches!(
        &frames[0],
        OutboundFrame::ThinkingAppend { delegation_id, content, status: AppendStatus::InProgress, .. }
            if delegation_id == "d-1" && content == "scanning workspace"
    ));
    assert!(matches!(
        &frames[1],
        OutboundFrame::CommentaryAppend { delegation_id, content, status: AppendStatus::InProgress, .. }
            if delegation_id == "d-1" && content == "found 2 files"
    ));
    assert!(matches!(
        &frames[2],
        OutboundFrame::CommentaryAppend { delegation_id, content, status: AppendStatus::Completed, .. }
            if delegation_id == "d-1" && content == "All checks green."
    ));
    assert_eq!(bridge.stats().pending, 3);

    // Server acks drain pending writes.
    assert!(
        bridge
            .handle_text(&ack_event("session.thinking.appended", frames[0].event_id().unwrap(), "d-1"))
            .unwrap()
    );
    assert!(
        bridge
            .handle_text(&ack_event("session.commentary.appended", frames[1].event_id().unwrap(), "d-1"))
            .unwrap()
    );
    assert!(
        bridge
            .handle_text(&ack_event("session.commentary.appended", frames[2].event_id().unwrap(), "d-1"))
            .unwrap()
    );
    assert_eq!(bridge.stats().pending, 0);

    // Unknown event_id ack returns false (belongs to another caller on the shared socket).
    assert!(!bridge.handle_text(&ack_event("session.commentary.appended", "foreign-id", "d-1")).unwrap());

    bridge.close().await.unwrap();
}

#[tokio::test]
async fn tombstone_deduplication_conflict_and_queue_overflow() {
    let gate = Arc::new(Notify::new());
    let started = Arc::new(Notify::new());
    let runs = Arc::new(AtomicUsize::new(0));
    let sent = Arc::new(Mutex::new(Vec::<OutboundFrame>::new()));

    let runner = {
        let gate = gate.clone();
        let started = started.clone();
        let runs = runs.clone();
        runner_fn(move |task, _ctx| {
            let gate = gate.clone();
            let started = started.clone();
            let runs = runs.clone();
            async move {
                runs.fetch_add(1, Ordering::SeqCst);
                started.notify_waiters();
                if task.delegation_id == "d-1" {
                    gate.notified().await;
                }
                Ok(format!("done {}", task.delegation_id))
            }
        })
    };

    let sent_clone = sent.clone();
    let bridge = DelegationBridge::new(
        RunnerOptions::new(runner).with_max_concurrency(1).with_max_queue(1),
        Some("s-1".into()),
        sender_fn(move |frame| {
            let sent = sent_clone.clone();
            async move {
                sent.lock().push(frame);
                Ok(())
            }
        }),
    )
    .unwrap();

    // Start d-1 (active = 1), queue d-2 (queued = 1), reject d-3 (queue full).
    assert!(bridge.handle_text(&created_event("d-1", "first", "task")).unwrap());
    started.notified().await;
    // Duplicate d-1 with identical payload is a no-op.
    assert!(bridge.handle_text(&created_event("d-1", "first", "task")).unwrap());
    // Conflicting d-1 with different objective errors.
    assert_eq!(
        bridge.handle_text(&created_event("d-1", "tampered", "task")).unwrap_err().code(),
        LiveErrorCode::DelegationConflict
    );

    assert!(bridge.handle_text(&created_event("d-2", "second", "reasoning")).unwrap());
    assert!(bridge.handle_text(&created_event("d-3", "third", "task")).unwrap());
    bridge.flush().await;

    assert!(sent.lock().iter().any(|f| matches!(
        f,
        OutboundFrame::CommentaryAppend { delegation_id, content, status: AppendStatus::Failed, .. }
            if delegation_id == "d-3" && content == "Task queue is full."
    )));

    gate.notify_waiters();
    bridge.when_idle().await;
    bridge.flush().await;
    assert_eq!(runs.load(Ordering::SeqCst), 2);
    bridge.close().await.unwrap();
}

#[tokio::test]
async fn overlong_result_uses_summarizer_or_reports_executor_failure() {
    let sent = Arc::new(Mutex::new(Vec::<OutboundFrame>::new()));
    let sent_clone = sent.clone();
    let errors = Arc::new(Mutex::new(Vec::<LiveErrorCode>::new()));
    let errors_clone = errors.clone();

    // With summarizer -> succeeds with bounded summary.
    let bridge = DelegationBridge::new(
        RunnerOptions::new(runner_fn(|_, _| async move { Ok("字".repeat(2500)) }))
            .with_summarizer(|raw, _task, _cancel, max_chars| async move {
                assert_eq!(max_chars, 2000);
                Ok(raw.chars().take(20).collect())
            })
            .with_on_error(move |err| errors_clone.lock().push(err.code())),
        Some("s-1".into()),
        sender_fn(move |frame| {
            let sent = sent_clone.clone();
            async move {
                sent.lock().push(frame);
                Ok(())
            }
        }),
    )
    .unwrap();

    bridge.handle_text(&created_event("d-sum", "long", "task")).unwrap();
    bridge.when_idle().await;
    bridge.flush().await;
    assert!(errors.lock().is_empty());
    assert!(matches!(
        sent.lock().as_slice(),
        [OutboundFrame::CommentaryAppend { content, status: AppendStatus::Completed, .. }] if content.chars().count() == 20
    ));
    bridge.close().await.unwrap();

    // Without summarizer -> reports ExecutorFailed and Failed commentary.
    let sent2 = Arc::new(Mutex::new(Vec::<OutboundFrame>::new()));
    let sent2_clone = sent2.clone();
    let errors2 = Arc::new(Mutex::new(Vec::<LiveErrorCode>::new()));
    let errors2_clone = errors2.clone();
    let bridge2 = DelegationBridge::new(
        RunnerOptions::new(runner_fn(|_, _| async move { Ok("x".repeat(2001)) })).with_on_error(move |err| errors2_clone.lock().push(err.code())),
        Some("s-1".into()),
        sender_fn(move |frame| {
            let sent = sent2_clone.clone();
            async move {
                sent.lock().push(frame);
                Ok(())
            }
        }),
    )
    .unwrap();

    bridge2.handle_text(&created_event("d-fail", "long", "task")).unwrap();
    bridge2.when_idle().await;
    bridge2.flush().await;
    assert_eq!(*errors2.lock(), vec![LiveErrorCode::ExecutorFailed]);
    assert!(matches!(
        sent2.lock().as_slice(),
        [OutboundFrame::CommentaryAppend { content, status: AppendStatus::Failed, .. }] if content == "Task execution failed."
    ));
    bridge2.close().await.unwrap();
}

#[tokio::test(start_paused = true)]
async fn execution_timeout_preserves_failure_delivery_and_ack_timeout_closes_bridge() {
    let sent = Arc::new(Mutex::new(Vec::<OutboundFrame>::new()));
    let sent_clone = sent.clone();
    let errors = Arc::new(Mutex::new(Vec::<LiveErrorCode>::new()));
    let errors_clone = errors.clone();

    let runner = runner_fn(|_task, ctx| async move {
        ctx.cancel.cancelled().await;
        Err(RunnerError::timed_out("timed out"))
    });

    let bridge = DelegationBridge::new(
        RunnerOptions::new(runner)
            .with_execution_timeout(Some(Duration::from_secs(5)))
            .with_cancel_grace(Duration::from_secs(2))
            .with_ack_timeout(Duration::from_secs(10))
            .with_on_error(move |err| errors_clone.lock().push(err.code())),
        Some("s-1".into()),
        sender_fn(move |frame| {
            let sent = sent_clone.clone();
            async move {
                sent.lock().push(frame);
                Ok(())
            }
        }),
    )
    .unwrap();

    bridge.handle_text(&created_event("d-to", "slow", "task")).unwrap();
    tokio::time::advance(Duration::from_secs(5)).await;
    bridge.when_idle().await;
    bridge.flush().await;

    assert!(matches!(
        sent.lock().as_slice(),
        [OutboundFrame::CommentaryAppend { content, status: AppendStatus::Failed, .. }]
            if content == "Task exceeded the execution time limit."
    ));
    assert_eq!(bridge.stats().pending, 1);

    // Advance past ack_timeout without sending server ack -> DeliveryUnconfirmed closes bridge.
    tokio::time::advance(Duration::from_secs(11)).await;
    tokio::task::yield_now().await;
    assert!(bridge.is_closed());
    assert_eq!(*errors.lock(), vec![LiveErrorCode::DeliveryUnconfirmed]);
    bridge.close().await.unwrap();
}

#[tokio::test(start_paused = true)]
async fn unconfirmed_cancellation_and_rejected_delivery_fail_fast() {
    // 1. Hung runner that ignores cancellation triggers CancellationUnconfirmed on close().
    let hung_errors = Arc::new(Mutex::new(Vec::<LiveErrorCode>::new()));
    let hung_errors_clone = hung_errors.clone();
    let started = Arc::new(Notify::new());
    let started_clone = started.clone();
    let hung = DelegationBridge::new(
        RunnerOptions::new(runner_fn(move |_task, _ctx| {
            let started = started_clone.clone();
            async move {
                started.notify_waiters();
                std::future::pending::<Result<String, RunnerError>>().await
            }
        }))
        .with_cancel_grace(Duration::from_secs(3))
        .with_on_error(move |err| hung_errors_clone.lock().push(err.code())),
        Some("s-1".into()),
        sender_fn(|_| async { Ok(()) }),
    )
    .unwrap();

    hung.handle_text(&created_event("d-hung", "hang", "task")).unwrap();
    started.notified().await;
    let err = hung.close().await.unwrap_err();
    assert_eq!(err.code(), LiveErrorCode::CancellationUnconfirmed);
    assert!(hung_errors.lock().contains(&LiveErrorCode::CancellationUnconfirmed));

    // 2. Server error frame matching client_event_id triggers DeliveryRejected.
    let sent = Arc::new(Mutex::new(Vec::<OutboundFrame>::new()));
    let sent_clone = sent.clone();
    let rej_errors = Arc::new(Mutex::new(Vec::<LiveErrorCode>::new()));
    let rej_errors_clone = rej_errors.clone();
    let rej = DelegationBridge::new(
        RunnerOptions::new(runner_fn(|_, _| async move { Ok("answer".to_owned()) })).with_on_error(move |err| rej_errors_clone.lock().push(err.code())),
        Some("s-1".into()),
        sender_fn(move |frame| {
            let sent = sent_clone.clone();
            async move {
                sent.lock().push(frame);
                Ok(())
            }
        }),
    )
    .unwrap();

    rej.handle_text(&created_event("d-rej", "ask", "task")).unwrap();
    rej.when_idle().await;
    rej.flush().await;
    let ev_id = sent.lock()[0].event_id().unwrap().to_owned();
    assert!(
        rej.handle_text(
            &json!({
                "action": "error",
                "data": { "type": "error", "error": { "code": "unknown_delegation_id", "message": "gone", "client_event_id": ev_id } }
            })
            .to_string()
        )
        .unwrap()
    );
    assert!(rej.is_closed());
    assert_eq!(*rej_errors.lock(), vec![LiveErrorCode::DeliveryRejected]);
    rej.close().await.unwrap();
}

#[tokio::test]
async fn connect_live_over_loopback_ws_runs_delegation_and_passes_media_through() {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();

    let server = spawn(async move {
        let (tcp, _) = listener.accept().await.unwrap();
        let mut ws = v_net::ws::accept_with_headers(tcp, |headers| {
            assert!(headers.iter().any(|(k, v)| k == "authorization" && v == "Bearer sk-live-test"));
        })
        .await
        .unwrap();

        let attach_raw = match ws.recv().await.unwrap().unwrap() {
            WsFrame::Text(t) => t,
            other => panic!("expected attach_session text, got {other:?}"),
        };
        let attach: Value = serde_json::from_str(&attach_raw).unwrap();
        assert_eq!(attach["action"], "attach_session");
        assert_eq!(attach["delegation"]["type"], "client");
        assert_eq!(attach["memory_scope"], "user");

        ws.send_text(attached_event("sess-ws-1")).await.unwrap();
        // Send an unrelated transcript text frame and a binary audio frame, plus a delegation.
        ws.send_text(r#"{"action":"output.transcript.done","data":{"text":"working on it"}}"#)
            .await
            .unwrap();
        ws.send_binary(vec![1, 2, 3, 4]).await.unwrap();
        ws.send_text(created_event("del-ws-1", "find docs", "task")).await.unwrap();

        let mut received = Vec::new();
        while received.len() < 2 {
            match ws.recv().await.unwrap().unwrap() {
                WsFrame::Text(t) => {
                    let v: Value = serde_json::from_str(&t).unwrap();
                    let action = v["action"].as_str().unwrap().to_owned();
                    let ev_id = v["event_id"].as_str().unwrap().to_owned();
                    let ack_action = if action == "session.thinking.append" {
                        "session.thinking.appended"
                    } else {
                        "session.commentary.appended"
                    };
                    ws.send_text(ack_event(ack_action, &ev_id, "del-ws-1")).await.unwrap();
                    received.push(v);
                }
                WsFrame::Close(_) => break,
                _ => {}
            }
        }
        received
    });

    let runner = runner_fn(|task, ctx| async move {
        assert_eq!(task.objective, "find docs");
        ctx.report_progress("searching docs").unwrap();
        Ok("Found 3 docs.".to_owned())
    });

    let mut conn = connect_live(
        ConnectOptions::new(format!("ws://{addr}"), Secret::new("sk-live-test"), RunnerOptions::new(runner))
            .with_model("moss-live-1.0")
            .with_user("user-42")
            .with_memory_scope(MemoryScope::User),
    )
    .await
    .unwrap();

    assert_eq!(conn.session_id, "sess-ws-1");

    // Non-delegation text and binary frames arrive on passthrough.
    let first = timeout(Duration::from_secs(5), conn.passthrough_mut().recv()).await.unwrap().unwrap();
    assert!(matches!(first, PassthroughFrame::Text(t) if t.contains("output.transcript.done")));
    let second = timeout(Duration::from_secs(5), conn.passthrough_mut().recv()).await.unwrap().unwrap();
    assert_eq!(second, PassthroughFrame::Binary(vec![1, 2, 3, 4]));

    let server_received = timeout(Duration::from_secs(5), server).await.unwrap().unwrap();
    assert_eq!(server_received[0]["action"], "session.thinking.append");
    assert_eq!(server_received[0]["content"], "searching docs");
    assert_eq!(server_received[1]["action"], "session.commentary.append");
    assert_eq!(server_received[1]["status"], "completed");
    assert_eq!(server_received[1]["content"], "Found 3 docs.");

    conn.bridge().when_idle().await;
    conn.close().await.unwrap();
}

struct SampleAdapterFixture {
    id: usize,
    started: Arc<Notify>,
    stopped: Arc<AtomicBool>,
    touches: Arc<Mutex<Vec<String>>>,
}

impl AdapterFixture for SampleAdapterFixture {
    fn runner(&self) -> Arc<dyn TaskRunner> {
        let started = self.started.clone();
        let stopped = self.stopped.clone();
        let touches = self.touches.clone();
        let id = self.id;
        runner_fn(move |task, ctx| {
            let started = started.clone();
            let stopped = stopped.clone();
            let touches = touches.clone();
            async move {
                touches.lock().push(format!("fixture-{id}:{}", task.delegation_id));
                if task.delegation_id.contains("long") {
                    started.notify_waiters();
                    ctx.cancel.cancelled().await;
                    stopped.store(true, Ordering::SeqCst);
                    return Err(RunnerError::Cancelled);
                }
                ctx.report_progress("working").unwrap();
                Ok(format!("ok-{id}"))
            }
        })
    }

    fn task(&self) -> Task {
        Task {
            session_id: format!("sess-{}", self.id),
            delegation_id: format!("short-{}", self.id),
            objective: "say hi".into(),
            purpose: TaskPurpose::Task,
            context: vec![ContextLine {
                role: "user".into(),
                content: "hi".into(),
            }],
        }
    }

    fn long_task(&self) -> Task {
        Task {
            session_id: format!("sess-{}", self.id),
            delegation_id: format!("long-{}", self.id),
            objective: "wait forever".into(),
            purpose: TaskPurpose::Task,
            context: Vec::new(),
        }
    }

    fn wait_started(&self) -> BoxFuture<()> {
        let started = self.started.clone();
        Box::pin(async move { started.notified().await })
    }

    fn assert_completed(&self, result: &str) -> BoxFuture<Result<(), ContractError>> {
        let expected = format!("ok-{}", self.id);
        let got = result.to_owned();
        Box::pin(async move {
            if got == expected {
                Ok(())
            } else {
                Err(ContractError::assertion(format!("expected {expected}, got {got}")))
            }
        })
    }

    fn assert_stopped(&self) -> BoxFuture<Result<(), ContractError>> {
        let stopped = self.stopped.load(Ordering::SeqCst);
        Box::pin(async move {
            if stopped {
                Ok(())
            } else {
                Err(ContractError::assertion("long task did not mark stopped"))
            }
        })
    }

    fn assert_isolated_from(&self, other: &Self) -> BoxFuture<Result<(), ContractError>> {
        let mine = self.touches.lock().clone();
        let theirs = other.touches.lock().clone();
        let my_prefix = format!("fixture-{}:", self.id);
        let their_prefix = format!("fixture-{}:", other.id);
        Box::pin(async move {
            if mine.iter().all(|s| s.starts_with(&my_prefix)) && theirs.iter().all(|s| s.starts_with(&their_prefix)) {
                Ok(())
            } else {
                Err(ContractError::assertion(format!("shared state leaked: mine={mine:?} theirs={theirs:?}")))
            }
        })
    }

    fn cleanup(&self) -> BoxFuture<()> {
        Box::pin(async {})
    }
}

struct SampleProgressFixture {
    gate: Arc<Notify>,
}

impl ProgressFixture for SampleProgressFixture {
    fn runner(&self) -> Arc<dyn TaskRunner> {
        let gate = self.gate.clone();
        runner_fn(move |_task, ctx| {
            let gate = gate.clone();
            async move {
                ctx.report_progress("step 1 complete").unwrap();
                gate.notified().await;
                Ok("final result".to_owned())
            }
        })
    }

    fn task(&self) -> Task {
        Task {
            session_id: "s-prog".into(),
            delegation_id: "d-prog".into(),
            objective: "stream progress".into(),
            purpose: TaskPurpose::Task,
            context: Vec::new(),
        }
    }

    fn release(&self) -> BoxFuture<()> {
        let gate = self.gate.clone();
        Box::pin(async move { gate.notify_waiters() })
    }

    fn assert_progress(&self, progress: &[String], result: &str) -> BoxFuture<Result<(), ContractError>> {
        let progress = progress.to_vec();
        let result = result.to_owned();
        Box::pin(async move {
            if progress == ["step 1 complete"] && result == "final result" {
                Ok(())
            } else {
                Err(ContractError::assertion(format!("unexpected progress={progress:?} result={result}")))
            }
        })
    }

    fn cleanup(&self) -> BoxFuture<()> {
        Box::pin(async {})
    }
}

#[tokio::test]
async fn adapter_and_progress_contract_harnesses_verify_runners() {
    let seq = Arc::new(AtomicUsize::new(1));
    verify_adapter_contract(
        {
            let seq = seq.clone();
            move || {
                let id = seq.fetch_add(1, Ordering::SeqCst);
                async move {
                    SampleAdapterFixture {
                        id,
                        started: Arc::new(Notify::new()),
                        stopped: Arc::new(AtomicBool::new(false)),
                        touches: Arc::new(Mutex::new(Vec::new())),
                    }
                }
            }
        },
        AdapterContractOptions::default(),
    )
    .await
    .unwrap();

    let prog = SampleProgressFixture { gate: Arc::new(Notify::new()) };
    verify_progress_contract(&prog, Duration::from_secs(5)).await.unwrap();
}
