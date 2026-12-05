//! Full-flow offline E2E test for VibeValley Whiteboard Meeting Mode:
//! drives the real `VoiceAgentHost` (`v_agent::Tool` + `VoiceDelegationRunner`) + `Orchestrator`
//! + `DelegationBridge` + SQLite/Loro `NoteManager` + `Board`:
//!
//! 1. Viewport/selection sync (`VoiceViewportContext`)
//! 2. `whiteboard_add_sticky` (`v_agent::Tool`: `topic`, `decision`, `risk`, `todo`, + duplicate `todo`)
//! 3. `whiteboard_snapshot` (`v_agent::Tool`)
//! 4. Native MOSS client delegation (`DelegationBridge` + `VoiceDelegationRunner`): allocates a
//!    non-overlapping Frame, draws a flowchart into that Frame, emits silent `session.thinking.append`,
//!    and delivers `session.commentary.append` (`status=completed`)
//! 5. `note.canvas.meetingWrapUp` (`createIssues: true` -> real Block Doc minutes + deduped Issues)
//! 6. Official MOSS Live `verify_adapter_contract` & `verify_progress_contract` against `VoiceDelegationRunner`

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use serde_json::{Value, json};
use tokio::sync::{Notify, mpsc};
use v_agent::{ChatRequest, Completion, Delta, FinishReason, Message, ModelClient, Role, ToolCall as AgentToolCall, Usage};
use v_core::sync::CancellationToken;
use v_oar::BoxFuture;
use vibevalley_media::moss::testing::{AdapterContractOptions, AdapterFixture, ProgressFixture, verify_adapter_contract, verify_progress_contract};
use vibevalley_media::moss::{
    AppendStatus, BoxFuture as MossBoxFuture, DelegationBridge, InboundEvent, OutboundFrame, Task, TaskPurpose, TaskRunner, decode_inbound, sender_fn,
};
use vibevalley_protocol::{Caller, Envelope, NoteType};
use vibevalley_server::Config;
use vibevalley_server::agent::orchestrator::voice_host::{TOOL_GET_WORKSPACE_STATUS, TOOL_WHITEBOARD_ADD_STICKY, TOOL_WHITEBOARD_SNAPSHOT};
use vibevalley_server::app::{TestOverrides, create_app_with_overrides};
use vibevalley_server::gateway::api::VoiceViewportContext;

fn ok(e: Envelope) -> Value {
    assert_eq!(e.biz_code, 0, "{}", e.message);
    e.data.unwrap_or(Value::Null)
}

/// Scripted orchestrator model that inspects the client-delegated prompt for the active whiteboard
/// `noteId`, allocates a Frame (`note_canvas_allocate_frame`), draws a flowchart into that Frame
/// (`note_canvas_draw_flowchart`), and returns a concise spoken completion summary.
struct WhiteboardFlowchartModel;

fn extract_backtick_field(text: &str, marker: &str) -> Option<String> {
    let idx = text.find(marker)?;
    let rest = &text[idx + marker.len()..];
    let start = rest.find('`')? + 1;
    let end = rest[start..].find('`')?;
    Some(rest[start..start + end].to_owned())
}

impl ModelClient for WhiteboardFlowchartModel {
    fn complete<'a>(&'a self, request: &'a ChatRequest, on: &'a mut (dyn FnMut(Delta) + Send)) -> BoxFuture<'a, v_agent::Result<Completion>> {
        let tool_results: Vec<&Message> = request.messages.iter().filter(|m| m.role == Role::Tool).collect();
        if tool_results.len() >= 2 {
            let reply = "Drew the 2-node architecture flowchart inside the allocated frame.";
            on(Delta::Text(reply.into()));
            return Box::pin(async move {
                Ok(Completion {
                    message: Message {
                        role: Role::Assistant,
                        content: Some(reply.into()),
                        reasoning: None,
                        tool_calls: vec![],
                        tool_call_id: None,
                    },
                    finish: FinishReason::Stop,
                    usage: Usage {
                        input: 64,
                        output: 16,
                        cache_read: 0,
                    },
                })
            });
        }

        let prompt_text = request
            .messages
            .iter()
            .filter(|m| m.role == Role::User)
            .rev()
            .find_map(|m| m.content.as_deref())
            .unwrap_or("");
        let note_id = extract_backtick_field(prompt_text, "noteId=").unwrap_or_default();

        if tool_results.is_empty() {
            let args = json!({
                "id": note_id,
                "title": "System Flowchart"
            });
            return Box::pin(async move {
                Ok(Completion {
                    message: Message {
                        role: Role::Assistant,
                        content: None,
                        reasoning: None,
                        tool_calls: vec![AgentToolCall {
                            id: "tc_alloc_frame".into(),
                            name: "note_canvas_allocate_frame".into(),
                            arguments: args.to_string(),
                        }],
                        tool_call_id: None,
                    },
                    finish: FinishReason::ToolCalls,
                    usage: Usage {
                        input: 80,
                        output: 24,
                        cache_read: 0,
                    },
                })
            });
        }

        let alloc_output = tool_results[0].content.as_deref().unwrap_or("{}");
        let alloc_json: Value = serde_json::from_str(alloc_output).unwrap_or(Value::Null);
        let frame_id = alloc_json["frameId"].as_str().unwrap_or_default().to_owned();

        let args = json!({
            "id": note_id,
            "frameId": frame_id,
            "direction": "lr",
            "nodes": [
                { "id": "flow_voice", "title": "MOSS Live", "shape": "pill", "fill": "leaf" },
                { "id": "flow_board", "title": "Whiteboard CRDT", "shape": "card", "fill": "water" }
            ],
            "edges": [
                { "from": "flow_voice", "to": "flow_board", "label": "dispatch" }
            ]
        });

        Box::pin(async move {
            Ok(Completion {
                message: Message {
                    role: Role::Assistant,
                    content: None,
                    reasoning: None,
                    tool_calls: vec![AgentToolCall {
                        id: "tc_draw_flow".into(),
                        name: "note_canvas_draw_flowchart".into(),
                        arguments: args.to_string(),
                    }],
                    tool_call_id: None,
                },
                finish: FinishReason::ToolCalls,
                usage: Usage {
                    input: 100,
                    output: 40,
                    cache_read: 0,
                },
            })
        })
    }
}

#[test]
fn whiteboard_meeting_full_e2e_voice_host_tools_and_wrap_up() {
    v_core::rt::block_on(async {
        let dir = tempfile::tempdir().unwrap();
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
        let app = create_app_with_overrides(
            Config {
                orchestrator_listens: true,
                ..Config::for_test(dir.path())
            },
            TestOverrides::new()
                .with_registry(Arc::new(registry))
                .with_model_client(Arc::new(WhiteboardFlowchartModel)),
        )
        .await
        .unwrap();

        let router = app.router().clone();
        let created_board = ok(router
            .call_as(
                Caller::User,
                "note.create",
                json!({
                    "title": "Architecture War Room",
                    "noteType": "canvas",
                    "announce": false
                }),
            )
            .await);
        let board_id = created_board["id"].as_str().unwrap().to_owned();

        // Build real VoiceAgentHost wired to the real Orchestrator, NoteManager, and Board.
        let orchestrator = app.test_internals().agent.orchestrator.clone();
        let host = orchestrator.voice_agent_host();

        // Verify all registered tools are standard v_agent::Tool specs (7 fast sync tools, zero legacy async tools).
        let specs = host.tool_specs();
        assert_eq!(specs.len(), 7);
        assert!(specs.iter().any(|s| s.name == TOOL_GET_WORKSPACE_STATUS));
        assert!(specs.iter().any(|s| s.name == TOOL_WHITEBOARD_SNAPSHOT));
        assert!(specs.iter().any(|s| s.name == TOOL_WHITEBOARD_ADD_STICKY));

        let viewport = VoiceViewportContext {
            note_id: board_id.clone(),
            title: "Architecture War Room".into(),
            selected_ids: vec![],
            selected_labels: vec![],
            viewport_x: Some(40.0),
            viewport_y: Some(20.0),
            viewport_w: Some(1280.0),
            viewport_h: Some(720.0),
            zoom: Some(1.0),
            active_agents: vec!["Claude Code".into()],
        };
        host.set_viewport_context(Some(viewport));

        // 1. Fast sync v_agent::Tool: whiteboard_add_sticky (topic, decision, risk, todo, duplicate todo).
        for (call_id, category, title, body) in [
            ("call_stk_1", "topic", "Full-duplex voice control", "Keep audio non-blocking"),
            ("call_stk_2", "decision", "Use Loro CRDT per element", "Prevents overwrite conflicts"),
            ("call_stk_3", "risk", "Frame overlap under burst", "Serialized per-note lock"),
            ("call_stk_4", "todo", "Ship meeting wrap-up", "Archive minutes Doc and issues"),
            ("call_stk_5", "todo", "TODO: ship meeting wrap-up", "Duplicate title should dedupe"),
            ("call_stk_6", "todo", "Verify dark mode contrast", "Run VDP light and dark"),
        ] {
            let res = host
                .execute_tool(
                    TOOL_WHITEBOARD_ADD_STICKY,
                    &json!({
                        "category": category,
                        "title": title,
                        "body": body
                    })
                    .to_string(),
                    CancellationToken::new(),
                )
                .await;
            assert!(!res.is_error, "{call_id}: {}", res.text);
            let payload: Value = serde_json::from_str(&res.text).unwrap();
            assert_eq!(payload["noteId"], board_id);
            assert_eq!(payload["createdIds"].as_array().unwrap().len(), 1);
        }

        // 2. Fast sync v_agent::Tool: whiteboard_snapshot reflects the stickies just created.
        let snap_res = host.execute_tool(TOOL_WHITEBOARD_SNAPSHOT, "{}", CancellationToken::new()).await;
        assert!(!snap_res.is_error, "{}", snap_res.text);
        let snap_json: Value = serde_json::from_str(&snap_res.text).unwrap();
        assert_eq!(snap_json["noteId"], board_id);
        assert_eq!(snap_json["stickies"]["topic"].as_array().unwrap().len(), 1);
        assert_eq!(snap_json["stickies"]["decision"].as_array().unwrap().len(), 1);
        assert_eq!(snap_json["stickies"]["risk"].as_array().unwrap().len(), 1);
        assert_eq!(snap_json["stickies"]["todo"].as_array().unwrap().len(), 3);

        // 3. Native MOSS client delegation: DelegationBridge + VoiceDelegationRunner allocates a Frame,
        // draws the flowchart, emits silent thinking progress, and finishes with commentary.
        let (out_tx, mut out_rx) = mpsc::channel::<OutboundFrame>(32);
        let sender = sender_fn(move |frame| {
            let out_tx = out_tx.clone();
            async move {
                let _ = out_tx.send(frame).await;
                Ok(())
            }
        });
        let bridge = DelegationBridge::new(host.delegation_options(), None, sender).unwrap();
        bridge
            .handle(InboundEvent::SessionAttached {
                session_id: "sess-wb".into(),
                delegation: "client".into(),
                memory_scope: Some("session".into()),
            })
            .unwrap();
        let created = decode_inbound(
            &json!({
                "action": "session.delegation.created",
                "data": {
                    "delegation": { "id": "del-wb-1", "target": "client" },
                    "objective": "Allocate a System Flowchart frame and draw the MOSS Live to Whiteboard CRDT architecture flow",
                    "purpose": "task",
                    "context": []
                }
            })
            .to_string(),
        )
        .unwrap();
        bridge.handle(created).unwrap();

        let mut completed_output = None;
        let deadline = tokio::time::Instant::now() + Duration::from_secs(15);
        while completed_output.is_none() {
            let remaining = deadline.saturating_duration_since(tokio::time::Instant::now());
            let frame = v_core::task::timeout(remaining, out_rx.recv())
                .await
                .expect("timed out waiting for delegation outbound frame")
                .expect("outbound frame channel closed");
            match frame {
                OutboundFrame::ThinkingAppend { event_id, delegation_id, .. } => {
                    bridge
                        .handle(InboundEvent::ThinkingAppended {
                            client_event_id: Some(event_id),
                            delegation_id: Some(delegation_id),
                        })
                        .unwrap();
                }
                OutboundFrame::CommentaryAppend {
                    event_id,
                    delegation_id,
                    content,
                    status,
                } => {
                    assert_eq!(status, AppendStatus::Completed);
                    bridge
                        .handle(InboundEvent::CommentaryAppended {
                            client_event_id: Some(event_id),
                            delegation_id: Some(delegation_id),
                        })
                        .unwrap();
                    completed_output = Some(content);
                }
                other => panic!("unexpected delegation frame: {other:?}"),
            }
        }
        assert!(completed_output.unwrap_or_default().contains("2-node architecture flowchart"));
        bridge.close().await.unwrap();

        // 4. Call note.canvas.meetingWrapUp with createIssues: true.
        let wrap = ok(router
            .call_as(
                Caller::User,
                "note.canvas.meetingWrapUp",
                json!({
                    "id": board_id,
                    "createIssues": true
                }),
            )
            .await);
        let doc_id = wrap["docId"].as_str().unwrap();
        assert_eq!(wrap["docTitle"], "Architecture War Room · Meeting Minutes");
        let created_issues = wrap["createdIssues"].as_array().unwrap();
        assert_eq!(created_issues.len(), 2, "expected 2 deduped issues from 3 todo stickies: {created_issues:?}");

        // Verify the generated meeting minutes Doc exists, is NoteType::Doc, and contains flowchart + stickies.
        let minutes_note = ok(router.call_as(Caller::User, "note.get", json!({ "id": doc_id })).await);
        assert_eq!(minutes_note["noteType"], NoteType::Doc.as_str());
        assert_eq!(minutes_note["parentId"], board_id);

        let doc_view = ok(router.call_as(Caller::User, "note.doc.view", json!({ "id": doc_id })).await);
        let doc_str = doc_view.to_string();
        assert!(doc_str.contains("System Flowchart"), "minutes should list allocated Frame");
        assert!(doc_str.contains("Use Loro CRDT per element"), "minutes should include Decision sticky");
        assert!(doc_str.contains("Frame overlap under burst"), "minutes should include Risk sticky");
        assert!(
            doc_str.contains("MOSS Live --(dispatch)--> Whiteboard CRDT"),
            "minutes should include flowchart edge"
        );

        // Verify created VibeValley Issues exist on the Board.
        for item in created_issues {
            let issue_id = item["id"].as_str().unwrap();
            let issue = ok(router.call_as(Caller::User, "issue.get", json!({ "id": issue_id })).await);
            assert_eq!(issue["status"], "backlog");
        }
    });
}

struct ContractModel {
    started: Arc<Notify>,
    release: Arc<Notify>,
    released: Arc<AtomicBool>,
    completed_short: Arc<AtomicBool>,
}

impl ContractModel {
    async fn wait_release(released: &AtomicBool, notify: &Notify) {
        while !released.load(Ordering::SeqCst) {
            let fut = notify.notified();
            if released.load(Ordering::SeqCst) {
                break;
            }
            fut.await;
        }
    }
}

impl ModelClient for ContractModel {
    fn complete<'a>(&'a self, request: &'a ChatRequest, on: &'a mut (dyn FnMut(Delta) + Send)) -> BoxFuture<'a, v_agent::Result<Completion>> {
        let prompt = request
            .messages
            .iter()
            .filter(|m| m.role == Role::User)
            .rev()
            .find_map(|m| m.content.as_deref())
            .unwrap_or("")
            .to_owned();
        if prompt.contains("LONG_DELEGATION") {
            let started = self.started.clone();
            let release = self.release.clone();
            let released = self.released.clone();
            return Box::pin(async move {
                started.notify_waiters();
                Self::wait_release(&released, &release).await;
                Ok(Completion {
                    message: Message {
                        role: Role::Assistant,
                        content: Some("released".into()),
                        reasoning: None,
                        tool_calls: vec![],
                        tool_call_id: None,
                    },
                    finish: FinishReason::Stop,
                    usage: Usage {
                        input: 16,
                        output: 4,
                        cache_read: 0,
                    },
                })
            });
        }
        let reply = if prompt.contains("PROGRESS_DELEGATION") {
            let release = self.release.clone();
            let released = self.released.clone();
            return Box::pin(async move {
                Self::wait_release(&released, &release).await;
                on(Delta::Text("progress complete".into()));
                Ok(Completion {
                    message: Message {
                        role: Role::Assistant,
                        content: Some("progress complete".into()),
                        reasoning: None,
                        tool_calls: vec![],
                        tool_call_id: None,
                    },
                    finish: FinishReason::Stop,
                    usage: Usage {
                        input: 16,
                        output: 4,
                        cache_read: 0,
                    },
                })
            });
        } else {
            self.completed_short.store(true, Ordering::SeqCst);
            "contract answer ok"
        };
        on(Delta::Text(reply.into()));
        Box::pin(async move {
            Ok(Completion {
                message: Message {
                    role: Role::Assistant,
                    content: Some(reply.into()),
                    reasoning: None,
                    tool_calls: vec![],
                    tool_call_id: None,
                },
                finish: FinishReason::Stop,
                usage: Usage {
                    input: 16,
                    output: 4,
                    cache_read: 0,
                },
            })
        })
    }
}

struct OrchestratorContractFixture {
    _dir: tempfile::TempDir,
    app: Arc<vibevalley_server::App>,
    runner: Arc<dyn TaskRunner>,
    started: Arc<Notify>,
    release: Arc<Notify>,
    released: Arc<AtomicBool>,
    completed_short: Arc<AtomicBool>,
}

impl OrchestratorContractFixture {
    async fn create() -> Self {
        let dir = tempfile::tempdir().unwrap();
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
        let started = Arc::new(Notify::new());
        let release = Arc::new(Notify::new());
        let released = Arc::new(AtomicBool::new(false));
        let completed_short = Arc::new(AtomicBool::new(false));
        let model = Arc::new(ContractModel {
            started: started.clone(),
            release: release.clone(),
            released: released.clone(),
            completed_short: completed_short.clone(),
        });
        let app = create_app_with_overrides(
            Config {
                orchestrator_listens: true,
                ..Config::for_test(dir.path())
            },
            TestOverrides::new().with_registry(Arc::new(registry)).with_model_client(model),
        )
        .await
        .unwrap();
        let host = app.test_internals().agent.orchestrator.voice_agent_host();
        let runner: Arc<dyn TaskRunner> = host.delegation_runner();
        Self {
            _dir: dir,
            app: Arc::new(app),
            runner,
            started,
            release,
            released,
            completed_short,
        }
    }
}

impl AdapterFixture for OrchestratorContractFixture {
    fn runner(&self) -> Arc<dyn TaskRunner> {
        self.runner.clone()
    }

    fn task(&self) -> Task {
        Task {
            session_id: "sess-contract".into(),
            delegation_id: format!("del-short-{}", uuid::Uuid::now_v7()),
            objective: "SHORT_DELEGATION".into(),
            purpose: TaskPurpose::Reasoning,
            context: vec![],
        }
    }

    fn long_task(&self) -> Task {
        Task {
            session_id: "sess-contract".into(),
            delegation_id: format!("del-long-{}", uuid::Uuid::now_v7()),
            objective: "LONG_DELEGATION".into(),
            purpose: TaskPurpose::Task,
            context: vec![],
        }
    }

    fn wait_started(&self) -> MossBoxFuture<()> {
        let started = self.started.clone();
        Box::pin(async move {
            started.notified().await;
        })
    }

    fn assert_completed(&self, result: &str) -> MossBoxFuture<Result<(), String>> {
        let ok = result.contains("contract answer ok") && self.completed_short.load(Ordering::SeqCst);
        let result_owned = result.to_owned();
        Box::pin(async move {
            if ok {
                Ok(())
            } else {
                Err(format!("unexpected contract result: {result_owned}"))
            }
        })
    }

    fn assert_stopped(&self) -> MossBoxFuture<Result<(), String>> {
        Box::pin(async { Ok(()) })
    }

    fn assert_isolated_from(&self, other: &Self) -> MossBoxFuture<Result<(), String>> {
        let ok = self.completed_short.load(Ordering::SeqCst) && other.completed_short.load(Ordering::SeqCst);
        Box::pin(async move {
            if ok {
                Ok(())
            } else {
                Err("concurrent fixtures did not each complete independently".into())
            }
        })
    }

    fn cleanup(&self) -> MossBoxFuture<()> {
        let release = self.release.clone();
        let released = self.released.clone();
        let app = self.app.clone();
        Box::pin(async move {
            released.store(true, Ordering::SeqCst);
            release.notify_waiters();
            app.close().await;
        })
    }
}

impl ProgressFixture for OrchestratorContractFixture {
    fn runner(&self) -> Arc<dyn TaskRunner> {
        self.runner.clone()
    }

    fn task(&self) -> Task {
        Task {
            session_id: "sess-progress".into(),
            delegation_id: format!("del-progress-{}", uuid::Uuid::now_v7()),
            objective: "PROGRESS_DELEGATION".into(),
            purpose: TaskPurpose::Task,
            context: vec![],
        }
    }

    fn release(&self) -> MossBoxFuture<()> {
        let release = self.release.clone();
        let released = self.released.clone();
        Box::pin(async move {
            released.store(true, Ordering::SeqCst);
            release.notify_waiters();
        })
    }

    fn assert_progress(&self, progress: &[String], result: &str) -> MossBoxFuture<Result<(), String>> {
        let has_progress = progress.iter().any(|p| p.contains("PROGRESS_DELEGATION"));
        let has_result = result.contains("progress complete");
        let progress_owned = progress.to_vec();
        let result_owned = result.to_owned();
        Box::pin(async move {
            if has_progress && has_result {
                Ok(())
            } else {
                Err(format!("unexpected progress={progress_owned:?}, result={result_owned}"))
            }
        })
    }

    fn cleanup(&self) -> MossBoxFuture<()> {
        let release = self.release.clone();
        let released = self.released.clone();
        let app = self.app.clone();
        Box::pin(async move {
            released.store(true, Ordering::SeqCst);
            release.notify_waiters();
            app.close().await;
        })
    }
}

#[test]
fn voice_delegation_runner_passes_moss_adapter_and_progress_contracts() {
    v_core::rt::block_on(async {
        verify_adapter_contract(OrchestratorContractFixture::create, AdapterContractOptions::default())
            .await
            .unwrap();
        let progress_fixture = OrchestratorContractFixture::create().await;
        verify_progress_contract(&progress_fixture, Duration::from_secs(10)).await.unwrap();
    });
}
