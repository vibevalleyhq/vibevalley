//! Standalone issue comments & public-channel session routing over a scripted
//! session: worker sessions seat in `#general` without creating hidden issue
//! threads, reports and comments live in `issue_comment`, comments wake the
//! worker directly, and public-channel `@session` mentions drain ambient
//! `channel_delivery` rows together.

use crate::support::RouterTestExt as _;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::{Duration, Instant};

use serde_json::{Value, json};
use v_oar::scripted::{Script, ScriptedRuntime};
use v_oar::{Capabilities, Installation, ModelInfo, Runtime, Session, SessionOptions};
use vibevalley_protocol::{Caller, DEFAULT_ORCHESTRATOR, ParticipantId};

#[test]
fn the_watch_routes_the_chat_to_a_session() {
    v_core::testing::async_test(async {
        vibevalley_core::i18n::set_locale("zh");
        let dir = tempfile::tempdir().unwrap();
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(ScriptedRuntime::demo()));
        let started = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config {
                orchestrator_listens: true,
                ..vibevalley_server::Config::for_test(dir.path())
            },
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();
        let hub = started.router().clone();
        let chat = started.test_internals().channel.clone();
        let call = |op: &str, p: Value| {
            let e = hub.call_as_sync(Caller::User, op, p);
            assert_eq!(e.biz_code, 0, "{op}: {}", e.message);
            e.data.unwrap_or(Value::Null)
        };
        let mut helper = (started.test_internals().agent.profile.store.install_template("reviewer")).await.unwrap();
        helper.runtime = "scripted".into();
        let helper = (started.test_internals().agent.profile.store.save(helper)).await.unwrap();
        call("repo.create", json!({ "name": "farm" }));
        let issue = call("issue.create", json!({ "title": "say hello", "repo": "farm", "agent": helper.id }));
        let id = issue["id"].as_str().unwrap().to_string();
        call("issue.status.update", json!({ "id": id, "status": "todo" }));
        let session = crate::support::await_transition_with(started.ctx(), Duration::from_secs(30), "the session", async || {
            let issues = started.test_internals().board.issues().await.unwrap_or_default();
            crate::support::board_sessions(started.test_internals().board)
                .into_iter()
                .find(|x| vibevalley_protocol::session_issue_id(&issues, &x.id) == Some(id.as_str()))
        })
        .await;
        let runs = |sid: &str| -> usize {
            let events = hub
                .call_as_sync(Caller::User, "session.event.list", json!({ "id": sid }))
                .data
                .unwrap_or(Value::Null);
            events["events"]
                .as_array()
                .map(|a| a.iter().filter(|e| e["type"] == "run/end").count())
                .unwrap_or(0)
        };
        crate::support::wait_until_live(started.ctx(), Duration::from_secs(30), "the first run to end", || {
            (runs(&session.id) >= 1).then_some(())
        });

        // No hidden issue thread is created; the worker session is seated directly in #general.
        let general = chat.default_channel();
        crate::support::wait_until_channel_event(&chat, Duration::from_secs(30), "the session seated in #general", || {
            (chat.home_of(&session.id).as_deref() == Some(general.as_str())).then_some(())
        });
        assert!(chat.issue_thread_id(&id).is_none(), "must not create hidden issue thread");
        assert!(call("issue.conversation.get", json!({ "id": id })).is_null());

        // The report lands in standalone `issue_comment` from the agent.
        crate::support::wait_until_settled(Some(started.ctx()), Duration::from_secs(30), "the report comment", || {
            let rows = call("issue.comment.list", json!({ "id": id }));
            rows.as_array()?.iter().any(|c| c["author"]["kind"] == "agent").then_some(())
        });

        // A standalone comment wakes the session for a second round without opening a hidden thread.
        call("issue.comment.create", json!({ "id": id, "text": "再说一遍" }));
        assert!(chat.issue_thread_id(&id).is_none(), "issue.comment.create must not open hidden thread");
        let comments = call("issue.comment.list", json!({ "id": id }));
        assert!(comments.as_array().unwrap().iter().any(|c| c["body"] == "再说一遍"), "{comments}");
        crate::support::wait_until_live(started.ctx(), Duration::from_secs(30), "the second run to end", || {
            (runs(&session.id) >= 2).then_some(())
        });

        // Words around in #general wait in SQLite `channel_delivery` for the session's next wake.
        call("channel.message.send", json!({ "id": general, "text": "大家好", "sendKey": "around" }));
        let listed = call("channel.message.list", json!({ "id": general }));
        let around_id = listed.as_array().unwrap().iter().find(|m| m["text"] == "大家好").unwrap()["id"]
            .as_str()
            .unwrap()
            .to_string();
        // Wait until the orchestrator settles its own delivery so only the session's passive delivery stays pending.
        crate::support::wait_until_settled(Some(started.ctx()), Duration::from_secs(30), "1 pending delivery on ambient message", || {
            let preview = call("channel.message.previewDelete", json!({ "id": around_id }));
            preview["does"].to_string().contains("1 份不再送").then_some(())
        });

        // A mention wakes it, with the words that waited.
        call(
            "channel.message.send",
            json!({ "id": general, "text": format!("@{} 看一下", session.id), "sendKey": "named" }),
        );
        crate::support::wait_until_live(started.ctx(), Duration::from_secs(30), "the third run to end", || {
            (runs(&session.id) >= 3).then_some(())
        });
        let events = call("session.event.list", json!({ "id": session.id }));
        let asked = events.to_string();
        assert!(asked.contains("[输入] 有 2 条给你的新消息"), "{asked}");
        crate::support::wait_until_settled(Some(started.ctx()), Duration::from_secs(30), "ambient delivery settled", || {
            let preview = call("channel.message.previewDelete", json!({ "id": around_id }));
            (preview["does"].as_array()?.len() == 1).then_some(())
        });
        started.close().await;
    });
}

struct BlockingRuntime {
    id: String,
    entered: tokio::sync::mpsc::Sender<()>,
    release: Arc<tokio::sync::Mutex<tokio::sync::mpsc::Receiver<()>>>,
}

impl Runtime for BlockingRuntime {
    fn id(&self) -> &str {
        &self.id
    }

    fn display_name(&self) -> &str {
        "Blocking Test"
    }

    fn capabilities(&self) -> Capabilities {
        ScriptedRuntime::new(&self.id, Script::new()).capabilities()
    }

    fn installation(&self) -> v_oar::BoxFuture<'_, Installation> {
        Box::pin(async {
            Installation::Available {
                version: None,
                path: PathBuf::from("(blocking-test)"),
            }
        })
    }

    fn list_models(&self) -> v_oar::BoxFuture<'_, v_oar::Result<Vec<ModelInfo>>> {
        Box::pin(async { Ok(vec![]) })
    }

    fn open(&self, opts: SessionOptions) -> v_oar::BoxFuture<'_, v_oar::Result<Arc<dyn Session>>> {
        Box::pin(async move {
            let _ = self.entered.send(()).await;
            let mut rx = self.release.lock().await;
            let _ = v_core::task::timeout(Duration::from_secs(15), rx.recv()).await;
            drop(rx);
            ScriptedRuntime::demo().open(opts).await
        })
    }
}

#[test]
fn regression_slow_session_wakeup_does_not_block_chat_say_in_other_channels() {
    v_core::testing::async_test(async {
        vibevalley_core::i18n::set_locale("zh");
        let dir = tempfile::tempdir().unwrap();
        let (entered_tx, mut entered_rx) = tokio::sync::mpsc::channel::<()>(4);
        let (release_tx, release_rx) = tokio::sync::mpsc::channel::<()>(4);
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(BlockingRuntime {
            id: "blocking".into(),
            entered: entered_tx,
            release: Arc::new(tokio::sync::Mutex::new(release_rx)),
        }));
        let started = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config::for_test(dir.path()),
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();
        let hub = started.router().clone();
        let call = |op: &str, p: Value| {
            let e = hub.call_as_sync(Caller::User, op, p);
            assert_eq!(e.biz_code, 0, "{op}: {}", e.message);
            e.data.unwrap_or(Value::Null)
        };

        let mut helper = (started.test_internals().agent.profile.store.install_template("reviewer")).await.unwrap();
        helper.runtime = "blocking".into();
        helper.name = "慢速帮手".into();
        (started.test_internals().agent.profile.store.save(helper)).await.unwrap();
        let direct = call("channel.direct.create", json!({ "agent": "慢速帮手" })).as_str().unwrap().to_string();
        let other = call("channel.create", json!({ "name": "other" })).as_str().unwrap().to_string();

        // Sending to the slow direct channel must return immediately without waiting for `runtime.open`.
        let started_at = Instant::now();
        call("channel.message.send", json!({ "id": direct, "text": "开始干活", "sendKey": "slow-1" }));
        assert!(
            started_at.elapsed() < Duration::from_secs(1),
            "Chat::say blocked on slow direct wakeup: {:?}",
            started_at.elapsed()
        );
        (async { v_core::task::timeout(Duration::from_secs(5), entered_rx.recv()).await })
            .await
            .ok()
            .flatten()
            .expect("direct talk lane entered BlockingRuntime::open");

        // While `BlockingRuntime::open` is actively blocked, writing in `#other` returns immediately.
        let other_at = Instant::now();
        call("channel.message.send", json!({ "id": other, "text": "另一个频道不阻塞", "sendKey": "fast-1" }));
        assert!(
            other_at.elapsed() < Duration::from_secs(1),
            "Chat::say in another channel was blocked by slow runtime.open: {:?}",
            other_at.elapsed()
        );
        let msgs = call("channel.message.list", json!({ "id": other }));
        let fast_msg = msgs.as_array().unwrap().iter().find(|m| m["text"] == "另一个频道不阻塞").unwrap();
        let fast_id = fast_msg["id"].as_str().unwrap().to_string();

        // Deleting a message withdraws its pending deliveries immediately.
        let orch_pid = ParticipantId::agent(DEFAULT_ORCHESTRATOR);
        assert!(
            (started.test_internals().channel.pending_deliveries_all())
                .await
                .unwrap()
                .iter()
                .any(|d| d.recipient == orch_pid && d.message_id == fast_id)
        );
        call("channel.message.delete", json!({ "id": fast_id }));
        assert!(
            !(started.test_internals().channel.pending_deliveries_all())
                .await
                .unwrap()
                .iter()
                .any(|d| d.recipient == orch_pid && d.message_id == fast_id)
        );

        // Unblock `runtime.open` and verify the direct-channel talk settles and reports cleanly.
        let _ = release_tx.try_send(());
        // The report arrives through the outbox, so it can land before the talk lane settles its delivery: wait for both.
        crate::support::await_settled_with(
            None,
            Duration::from_secs(30),
            "direct talk report landed and its delivery settled",
            async || {
                let rows = call("channel.message.list", json!({ "id": direct }));
                let reported = rows.as_array()?.iter().any(|m| m["kind"] == "report");
                let settled = started
                    .test_internals()
                    .channel
                    .pending_deliveries_all()
                    .await
                    .ok()?
                    .iter()
                    .all(|d| d.channel_id != direct);
                (reported && settled).then_some(())
            },
        )
        .await;
        started.close().await;
    });
}

struct ResumableTalkRuntime {
    id: String,
    inner: ScriptedRuntime,
    resumes: Arc<std::sync::Mutex<Vec<Option<String>>>>,
}

impl Runtime for ResumableTalkRuntime {
    fn id(&self) -> &str {
        &self.id
    }

    fn display_name(&self) -> &str {
        "Resumable Talk Test"
    }

    fn capabilities(&self) -> Capabilities {
        Capabilities {
            resume: true,
            ..self.inner.capabilities()
        }
    }

    fn installation(&self) -> v_oar::BoxFuture<'_, Installation> {
        self.inner.installation()
    }

    fn list_models(&self) -> v_oar::BoxFuture<'_, v_oar::Result<Vec<ModelInfo>>> {
        self.inner.list_models()
    }

    fn open(&self, mut opts: SessionOptions) -> v_oar::BoxFuture<'_, v_oar::Result<Arc<dyn Session>>> {
        self.resumes.lock().unwrap().push(opts.resume.clone());
        opts.resume = None;
        self.inner.open(opts)
    }
}

#[test]
fn pr2_direct_talk_reopen_passes_resume() {
    v_core::testing::async_test(async {
        use v_oar::scripted::Step as ScriptStep;

        vibevalley_core::i18n::set_locale("zh");
        let dir = tempfile::tempdir().unwrap();
        let resumes = Arc::new(std::sync::Mutex::new(Vec::new()));

        let open_server = async |resumes: Arc<std::sync::Mutex<Vec<Option<String>>>>, reply: &str| {
            let mut registry = v_oar::Registry::new();
            registry.register(Arc::new(ResumableTalkRuntime {
                id: "resumable".into(),
                inner: ScriptedRuntime::new("resumable", Script::new().turn(vec![ScriptStep::text(reply)])),
                resumes,
            }));
            vibevalley_server::app::create_app_with_overrides(
                vibevalley_server::Config::for_test(dir.path()),
                vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
            )
            .await
            .unwrap()
        };

        let s1 = open_server(resumes.clone(), "round-1").await;
        let mut helper = (s1.test_internals().agent.profile.store.install_template("reviewer")).await.unwrap();
        helper.runtime = "resumable".into();
        helper.name = "接续帮手".into();
        let helper = (s1.test_internals().agent.profile.store.save(helper)).await.unwrap();
        let direct = s1
            .router()
            .call_as_sync(Caller::User, "channel.direct.create", json!({ "agent": "接续帮手" }))
            .data
            .unwrap()
            .as_str()
            .unwrap()
            .to_string();

        s1.router()
            .call_as_sync(Caller::User, "channel.message.send", json!({ "id": direct, "text": "第一轮", "sendKey": "t1" }));
        crate::support::wait_until_channel_event(s1.test_internals().channel, Duration::from_secs(30), "first direct talk report", || {
            let rows = s1.router().call_as_sync(Caller::User, "channel.message.list", json!({ "id": direct })).data?;
            rows.as_array()?.iter().any(|m| m["kind"] == "report" && m["text"] == "round-1").then_some(())
        });
        let session = (s1.test_internals().runtime.session_engine().talker(&helper.id, &direct))
            .await
            .expect("talker session");
        assert_eq!(resumes.lock().unwrap().as_slice(), &[None]);
        s1.close().await;
        drop(s1);

        // Reopen server so live process map is empty and `talk` must call `open_talk` with `resume`.
        let s2 = open_server(resumes.clone(), "round-2").await;
        s2.router()
            .call_as_sync(Caller::User, "channel.message.send", json!({ "id": direct, "text": "第二轮", "sendKey": "t2" }));
        crate::support::wait_until_channel_event(s2.test_internals().channel, Duration::from_secs(30), "second direct talk report", || {
            let rows = s2.router().call_as_sync(Caller::User, "channel.message.list", json!({ "id": direct })).data?;
            rows.as_array()?.iter().any(|m| m["kind"] == "report" && m["text"] == "round-2").then_some(())
        });
        let recorded = resumes.lock().unwrap();
        assert_eq!(recorded.len(), 2);
        assert_eq!(recorded[0], None);
        assert!(
            recorded[1].as_deref().is_some_and(|v| v.starts_with("scripted-")),
            "expected non-empty resume id for {}, got {:?}",
            session.id,
            *recorded
        );
        s2.close().await;
    });
}

#[test]
fn pr2_deleted_channel_message_withdraws_pending_mailbox_before_claim() {
    v_core::testing::async_test(async {
        use vibevalley_server::agent::runtime::MailboxStatus;

        vibevalley_core::i18n::set_locale("zh");
        let dir = tempfile::tempdir().unwrap();
        let (entered_tx, mut entered_rx) = tokio::sync::mpsc::channel::<()>(4);
        let (release_tx, release_rx) = tokio::sync::mpsc::channel::<()>(4);
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(BlockingRuntime {
            id: "blocking".into(),
            entered: entered_tx,
            release: Arc::new(tokio::sync::Mutex::new(release_rx)),
        }));
        let started = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config::for_test(dir.path()),
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();
        let call = |op: &str, p: Value| {
            let e = started.router().call_as_sync(Caller::User, op, p);
            assert_eq!(e.biz_code, 0, "{op}: {}", e.message);
            e.data.unwrap_or(Value::Null)
        };

        let mut helper = (started.test_internals().agent.profile.store.install_template("reviewer")).await.unwrap();
        helper.runtime = "blocking".into();
        helper.name = "信箱帮手".into();
        let helper = (started.test_internals().agent.profile.store.save(helper)).await.unwrap();
        let direct = call("channel.direct.create", json!({ "agent": "信箱帮手" })).as_str().unwrap().to_string();

        // First message enters BlockingRuntime::open so the lane thread is busy before second is claimed.
        call("channel.message.send", json!({ "id": direct, "text": "第一条", "sendKey": "mb-1" }));
        (async { v_core::task::timeout(Duration::from_secs(5), entered_rx.recv()).await })
            .await
            .ok()
            .flatten()
            .unwrap();

        call("channel.message.send", json!({ "id": direct, "text": "撤回这条", "sendKey": "mb-2" }));
        let msgs = call("channel.message.list", json!({ "id": direct }));
        let msg2_id = msgs.as_array().unwrap().iter().find(|m| m["text"] == "撤回这条").unwrap()["id"]
            .as_str()
            .unwrap()
            .to_string();
        let owner = format!("agent:{}", helper.id);
        crate::support::await_settled_with(Some(started.ctx()), Duration::from_secs(30), "second message queued in mailbox", async || {
            let entries = started.test_internals().runtime.mailbox_entries(&owner).await.ok()?;
            entries.into_iter().find(|e| e.payload == "撤回这条" && e.status == MailboxStatus::Pending)
        })
        .await;

        call("channel.message.delete", json!({ "id": msg2_id }));
        crate::support::await_settled_with(
            Some(started.ctx()),
            Duration::from_secs(30),
            "deleted channel message withdraws pending mailbox entry",
            async || {
                let entries = started.test_internals().runtime.mailbox_entries(&owner).await.ok()?;
                entries.into_iter().find(|e| e.payload == "撤回这条" && e.status == MailboxStatus::Withdrawn)
            },
        )
        .await;

        // Release BlockingRuntime so the first delivery finishes and the withdrawn second message is skipped.
        let _ = release_tx.try_send(());
        let _ = release_tx.try_send(());
        crate::support::await_settled_with(
            Some(started.ctx()),
            Duration::from_secs(30),
            "first direct talk report landed and all deliveries cleared",
            async || {
                let rows = call("channel.message.list", json!({ "id": direct }));
                let reports = rows.as_array()?.iter().filter(|m| m["kind"] == "report").count();
                let pending = started.test_internals().channel.pending_deliveries_all().await.ok()?;
                (reports == 1 && pending.iter().all(|d| d.channel_id != direct)).then_some(())
            },
        )
        .await;
        let entries = (started.test_internals().runtime.mailbox_entries(&owner)).await.unwrap();
        assert_eq!(entries.iter().find(|e| e.payload == "撤回这条").unwrap().status, MailboxStatus::Withdrawn);
        started.close().await;
    });
}

#[test]
fn regression_channel_delete_withdraws_pending_mailbox_by_source_message_across_direct_issue_and_orchestrator() {
    v_core::testing::async_test(async {
        use vibevalley_server::agent::runtime::{MailboxSource, MailboxStatus};

        vibevalley_core::i18n::set_locale("zh");
        let dir = tempfile::tempdir().unwrap();
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(ScriptedRuntime::demo()));
        let started = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config::for_test(dir.path()),
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();
        let call = |op: &str, p: Value| {
            let e = started.router().call_as_sync(Caller::User, op, p);
            assert_eq!(e.biz_code, 0, "{op}: {}", e.message);
            e.data.unwrap_or(Value::Null)
        };

        let general = started.test_internals().channel.default_channel();
        call(
            "channel.message.send",
            json!({ "id": general, "text": "待撤回消息", "sendKey": "multi-withdraw" }),
        );
        let msgs = call("channel.message.list", json!({ "id": general }));
        let msg_id = msgs.as_array().unwrap().iter().find(|m| m["text"] == "待撤回消息").unwrap()["id"]
            .as_str()
            .unwrap()
            .to_string();

        let runtime = started.test_internals().runtime;
        (runtime.enqueue_mailbox(
            "agent:direct-1",
            "direct:direct-1:msg",
            MailboxSource::ChannelDirect,
            Some(&msg_id),
            "待撤回消息",
        ))
        .await
        .unwrap();
        (runtime.enqueue_mailbox("issue:42", "issue:42:msg", MailboxSource::IssueComment, Some(&msg_id), "待撤回消息"))
            .await
            .unwrap();
        (runtime.enqueue_mailbox(
            "orchestrator",
            "orchestrator:orchestrator:msg",
            MailboxSource::ChannelOrchestrator,
            Some(&msg_id),
            "待撤回消息",
        ))
        .await
        .unwrap();

        call("channel.message.delete", json!({ "id": msg_id }));
        crate::support::await_settled_with(
            Some(started.ctx()),
            Duration::from_secs(30),
            "all three pending mailbox rows withdrawn by source_message_id",
            async || {
                let direct_w = runtime
                    .mailbox_entries("agent:direct-1")
                    .await
                    .ok()?
                    .iter()
                    .any(|e| e.status == MailboxStatus::Withdrawn);
                let issue_w = runtime
                    .mailbox_entries("issue:42")
                    .await
                    .ok()?
                    .iter()
                    .any(|e| e.status == MailboxStatus::Withdrawn);
                let orch_w = runtime
                    .mailbox_entries("orchestrator")
                    .await
                    .ok()?
                    .iter()
                    .any(|e| e.status == MailboxStatus::Withdrawn);
                (direct_w && issue_w && orch_w).then_some(())
            },
        )
        .await;
        started.close().await;
    });
}

#[test]
fn regression_issue_comment_clears_asking_in_board_slice_before_returning() {
    v_core::testing::async_test(async {
        use v_oar::scripted::Step as ScriptStep;
        use vibevalley_protocol::{BoardSlice, InboxKind, InboxSlice, IssueStageKind, IssueStatus, SliceKind};

        vibevalley_core::i18n::set_locale("zh");
        let dir = tempfile::tempdir().unwrap();
        let script = Script::new()
            .turn(vec![ScriptStep::text("Ask the user: Which port? (options: 8797 | 8080)\n")])
            .turn(vec![ScriptStep::Sleep(Duration::from_millis(80)), ScriptStep::text("Configured port 8797.")]);
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(ScriptedRuntime::new("scripted", script)));
        let started = (vibevalley_server::app::create_app_with_overrides(
            vibevalley_server::Config::for_test(dir.path()),
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();
        let hub = started.router().clone();
        let call = |op: &str, p: Value| {
            let e = hub.call_as_sync(Caller::User, op, p);
            assert_eq!(e.biz_code, 0, "{op}: {}", e.message);
            e.data.unwrap_or(Value::Null)
        };
        let board_slice = async || -> BoardSlice {
            started.ctx().feed.flush().await;
            serde_json::from_str(&started.ctx().feed.snapshot_json(SliceKind::Board)).unwrap()
        };
        let inbox_slice = async || -> InboxSlice {
            started.ctx().feed.flush().await;
            serde_json::from_str(&started.ctx().feed.snapshot_json(SliceKind::Inbox)).unwrap()
        };

        let mut helper = (started.test_internals().agent.profile.store.install_template("reviewer")).await.unwrap();
        helper.runtime = "scripted".into();
        let helper = (started.test_internals().agent.profile.store.save(helper)).await.unwrap();
        call("repo.create", json!({ "name": "clock" }));
        let issue = call("issue.create", json!({ "title": "Pick port", "repo": "clock", "agent": helper.id }));
        let id = issue["id"].as_str().unwrap().to_string();
        call("issue.status.update", json!({ "id": id, "status": "todo" }));

        crate::support::await_transition_with(started.ctx(), Duration::from_secs(30), "issue reaches asking stage", async || {
            let board = board_slice().await;
            let item = board.issues.iter().find(|i| i.id == id)?;
            (item.status == IssueStatus::InProgress && item.stage.state == IssueStageKind::Asking).then_some(())
        })
        .await;
        assert!(inbox_slice().await.items.iter().any(|item| item.kind == InboxKind::Ask));

        // Record every post-Asking board state transition while answering so we
        // verify there is no spurious intermediate `InReview` flicker.
        let states = Arc::new(std::sync::Mutex::new(Vec::<(IssueStatus, IssueStageKind)>::new()));
        let states_sub = states.clone();
        let id_sub = id.clone();
        let mut board_sub = started.ctx().feed.subscribe(SliceKind::Board);
        let mut prev: Option<(IssueStatus, IssueStageKind)> = {
            let frame = board_sub.borrow_and_update(false);
            serde_json::from_str::<BoardSlice>(&frame.json)
                .ok()
                .and_then(|b| b.issues.into_iter().find(|i| i.id == id_sub).map(|i| (i.status, i.stage.state)))
        };
        started.ctx().spawn("test-asking-transition", async move {
            while board_sub.changed().await {
                let frame = board_sub.borrow_and_update(false);
                if let Ok(b) = serde_json::from_str::<BoardSlice>(&frame.json)
                    && let Some(item) = b.issues.into_iter().find(|i| i.id == id_sub)
                {
                    let next = (item.status, item.stage.state);
                    if prev != Some(next) {
                        prev = Some(next);
                        states_sub.lock().unwrap().push(next);
                    }
                }
            }
        });

        call("issue.comment.create", json!({ "id": id, "text": "用 8797" }));
        assert!(started.test_internals().channel.issue_thread_id(&id).is_none());

        // Immediately on return (no polling): BoardSlice must no longer be `Asking`
        // and InboxSlice must have dropped the `Ask` item.
        let board_now = board_slice().await;
        let item_now = board_now.issues.iter().find(|i| i.id == id).expect("issue present");
        assert!(item_now.questions.is_empty(), "questions still present: {:?}", item_now.questions);
        assert_ne!(item_now.stage.state, IssueStageKind::Asking, "still Asking immediately after comment");
        assert!(!inbox_slice().await.items.iter().any(|item| item.kind == InboxKind::Ask));

        crate::support::await_transition_with(started.ctx(), Duration::from_secs(30), "second round settles in_review", async || {
            let board = board_slice().await;
            let item = board.issues.iter().find(|i| i.id == id)?;
            (item.status == IssueStatus::InReview && item.stage.state == IssueStageKind::Reviewing).then_some(())
        })
        .await;

        // The very first transition after answering must enter `Working`, never `InReview`.
        let seen = states.lock().unwrap();
        assert!(
            seen.first().is_some_and(|&(s, k)| s == IssueStatus::InProgress && k == IssueStageKind::Working),
            "expected first transition after comment to be (InProgress, Working), saw: {:?}",
            *seen
        );
        started.close().await;
    });
}
