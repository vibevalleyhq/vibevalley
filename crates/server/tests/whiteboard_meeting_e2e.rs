//! Full-flow offline E2E test for VibeValley Issue #367 Phase 3:
//! Scripted `VoiceTransport` driving the REAL `VoiceAgent` + `VoiceLoop` + `VoiceAgentHost`
//! + real SQLite/Loro `NoteManager` + `Board` + `NoteWorkflow`:
//!
//! 1. Viewport/selection sync (`VoiceViewportContext` -> `VoiceControl::from_viewport`)
//! 2. `whiteboard_snapshot` (`Fast`)
//! 3. `whiteboard_add_sticky` (`Fast`: `topic`, `risk`, `todo`, + duplicate `todo`)
//! 4. `whiteboard_dispatch_agent` (`AsyncDispatch`: immediate ack while background job allocates
//!    a non-overlapping Frame, draws a flowchart into that Frame, and injects `WorkerCompleted`
//!    back into MOSS Live)
//! 5. `note.canvas.meetingWrapUp` (`createIssues: true` -> real Block Doc minutes + deduped Issues)

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use serde_json::{Value, json};
use tokio::sync::mpsc;
use vibevalley_agent::voice::{
    VoiceAgent, VoiceAgentConfig, VoiceControl, VoiceError, VoiceLoopEvent, VoiceToolHost as _, VoiceToolTier, VoiceTransport, VoiceViewportContext,
};
use vibevalley_agent::{ChatRequest, Completion, Delta, FinishReason, Message, ModelClient, Role, ToolCall as AgentToolCall, Usage};
use vibevalley_kit::sync::CancellationToken;
use vibevalley_oar::BoxFuture;
use vibevalley_protocol::{Caller, Envelope, NoteType};
use vibevalley_realtime::moss::{Incoming, LiveFrame, LiveModel};
use vibevalley_server::Config;
use vibevalley_server::agent::orchestrator::voice_host::{TOOL_WHITEBOARD_ADD_STICKY, TOOL_WHITEBOARD_DISPATCH_AGENT, TOOL_WHITEBOARD_SNAPSHOT};
use vibevalley_server::app::{TestOverrides, create_app_with_overrides};

fn ok(e: Envelope) -> Value {
    assert_eq!(e.biz_code, 0, "{}", e.message);
    e.data.unwrap_or(Value::Null)
}

struct ScriptedTransport {
    inbound: mpsc::Receiver<Incoming>,
    outbound: mpsc::Sender<Value>,
    closed: Arc<AtomicBool>,
}

impl VoiceTransport for ScriptedTransport {
    fn send_frame<'a>(&'a mut self, frame: &'a LiveFrame) -> BoxFuture<'a, Result<(), VoiceError>> {
        let outbound = self.outbound.clone();
        let text = frame.to_json();
        Box::pin(async move {
            let val: Value = serde_json::from_str(&text).unwrap_or_else(|_| json!({ "raw": text }));
            outbound.send(val).await.map_err(|_| VoiceError::Transport("outbound closed".into()))?;
            Ok(())
        })
    }

    fn send_binary<'a>(&'a mut self, _bytes: Vec<u8>) -> BoxFuture<'a, Result<(), VoiceError>> {
        Box::pin(async move { Ok(()) })
    }

    fn recv<'a>(&'a mut self) -> BoxFuture<'a, Result<Incoming, VoiceError>> {
        Box::pin(async move { self.inbound.recv().await.ok_or_else(|| VoiceError::Closed("scripted inbound closed".into())) })
    }

    fn close<'a>(&'a mut self) -> BoxFuture<'a, ()> {
        let closed = self.closed.clone();
        Box::pin(async move {
            closed.store(true, Ordering::SeqCst);
        })
    }
}

/// Scripted orchestrator model that inspects the background `whiteboard_dispatch_agent` prompt,
/// extracts the allocated `noteId` and `frameId`, invokes `note_canvas_draw_flowchart` on the
/// first turn, and returns a spoken completion summary on the second turn.
struct WhiteboardFlowchartModel;

fn extract_backtick_field(text: &str, marker: &str) -> Option<String> {
    let idx = text.find(marker)?;
    let rest = &text[idx + marker.len()..];
    let start = rest.find('`')? + 1;
    let end = rest[start..].find('`')?;
    Some(rest[start..start + end].to_owned())
}

impl ModelClient for WhiteboardFlowchartModel {
    fn complete<'a>(&'a self, request: &'a ChatRequest, on: &'a mut (dyn FnMut(Delta) + Send)) -> BoxFuture<'a, vibevalley_agent::Result<Completion>> {
        let has_tool_result = request.messages.iter().any(|m| m.role == Role::Tool);
        if has_tool_result {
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

        let prompt_text = request.messages.iter().rev().find_map(|m| m.content.as_deref()).unwrap_or("");
        let note_id = extract_backtick_field(prompt_text, "Target whiteboard noteId:").unwrap_or_default();
        let frame_id = extract_backtick_field(prompt_text, "frameId=").unwrap_or_default();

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

async fn moss_handshake(inbound_tx: &mpsc::Sender<Incoming>, outbound_rx: &mut mpsc::Receiver<Value>) {
    let attach = vibevalley_kit::task::timeout(Duration::from_secs(5), outbound_rx.recv())
        .await
        .unwrap()
        .unwrap();
    assert_eq!(attach["action"], "attach_session");
    inbound_tx
        .send(Incoming::Text(
            r#"{"action":"session_attached","data":{"session_id":"wb-meet-1","memory_scope":"session","delegation":"none"}}"#.into(),
        ))
        .await
        .unwrap();

    let update = vibevalley_kit::task::timeout(Duration::from_secs(5), outbound_rx.recv())
        .await
        .unwrap()
        .unwrap();
    assert_eq!(update["action"], "session.update");
    inbound_tx
        .send(Incoming::Text(r#"{"action":"session.updated","data":{"error":""}}"#.into()))
        .await
        .unwrap();

    let media = vibevalley_kit::task::timeout(Duration::from_secs(5), outbound_rx.recv())
        .await
        .unwrap()
        .unwrap();
    assert_eq!(media["action"], "media.configure");
    inbound_tx
        .send(Incoming::Text(
            r#"{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":48000},"input_audio":{"format":"pcm16","sample_rate":16000},"playback":"client"}}"#
                .into(),
        ))
        .await
        .unwrap();

    let mode = vibevalley_kit::task::timeout(Duration::from_secs(5), outbound_rx.recv())
        .await
        .unwrap()
        .unwrap();
    assert_eq!(mode["action"], "media.mode");
    let mic = vibevalley_kit::task::timeout(Duration::from_secs(5), outbound_rx.recv())
        .await
        .unwrap()
        .unwrap();
    assert_eq!(mic["action"], "mic_state");
}

async fn next_outbound_matching(label: &str, outbound_rx: &mut mpsc::Receiver<Value>, pred: impl Fn(&Value) -> bool) -> Value {
    let deadline = tokio::time::Instant::now() + Duration::from_secs(15);
    let mut seen = Vec::new();
    loop {
        let remaining = deadline.saturating_duration_since(tokio::time::Instant::now());
        assert!(!remaining.is_zero(), "timed out waiting for `{label}`; seen={seen:?}");
        let frame = vibevalley_kit::task::timeout(remaining, outbound_rx.recv())
            .await
            .unwrap_or_else(|_| panic!("timeout waiting for `{label}`; seen={seen:?}"))
            .unwrap_or_else(|| panic!("outbound channel closed waiting for `{label}`; seen={seen:?}"));
        if pred(&frame) {
            return frame;
        }
        seen.push(frame);
    }
}

#[test]
fn whiteboard_meeting_full_e2e_voice_loop_tools_and_wrap_up() {
    vibevalley_kit::rt::block_on(async {
        let dir = tempfile::tempdir().unwrap();
        let mut registry = vibevalley_oar::Registry::new();
        registry.register(Arc::new(vibevalley_oar::scripted::ScriptedRuntime::demo()));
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

        // Build real VoiceAgentHost + VoiceAgent wired to the real Orchestrator, NoteManager, and Board.
        let orchestrator = app.test_internals().agent.orchestrator.clone();
        let host = orchestrator.voice_agent_host();

        // Verify tool tier classification on VoiceAgentHost.
        let specs = host.tools();
        assert!(specs.iter().any(|s| s.name == TOOL_WHITEBOARD_SNAPSHOT && s.tier == VoiceToolTier::Fast));
        assert!(specs.iter().any(|s| s.name == TOOL_WHITEBOARD_ADD_STICKY && s.tier == VoiceToolTier::Fast));
        assert!(
            specs
                .iter()
                .any(|s| s.name == TOOL_WHITEBOARD_DISPATCH_AGENT && s.tier == VoiceToolTier::AsyncDispatch)
        );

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
        host.set_viewport_context(Some(viewport.clone()));

        let agent = VoiceAgent::new(
            VoiceAgentConfig::new(LiveModel::Live, "Vibe", "Meeting facilitator", "Keep updates concise."),
            host.clone(),
        );

        let (inbound_tx, inbound_rx) = mpsc::channel(64);
        let (outbound_tx, mut outbound_rx) = mpsc::channel(64);
        let closed = Arc::new(AtomicBool::new(false));
        let transport = Box::new(ScriptedTransport {
            inbound: inbound_rx,
            outbound: outbound_tx,
            closed: closed.clone(),
        });

        let (control_tx, control_rx) = mpsc::channel(32);
        let (bg_tx, bg_rx) = mpsc::channel(32);
        let (event_tx, mut event_rx) = mpsc::channel(64);
        let cancel = CancellationToken::new();

        let loop_task = vibevalley_kit::task::spawn({
            let cancel = cancel.clone();
            async move { agent.run_with_transport(transport, control_rx, bg_tx, bg_rx, Some(event_tx), cancel).await }
        });

        moss_handshake(&inbound_tx, &mut outbound_rx).await;

        // 1. Viewport/selection sync -> MOSS Live commentary frame.
        control_tx.send(VoiceControl::from_viewport(&viewport)).await.unwrap();
        let vp_frame = next_outbound_matching("viewport commentary", &mut outbound_rx, |f| {
            f["action"] == "session.commentary.append" && f["content"].as_str().unwrap_or("").contains("[viewport context]")
        })
        .await;
        assert!(vp_frame["content"].as_str().unwrap().contains("Architecture War Room"));

        // 2. Fast tool: whiteboard_add_sticky (topic, risk, decision, todo, duplicate todo).
        for (call_id, category, title, body) in [
            ("call_stk_1", "topic", "Full-duplex voice control", "Keep audio non-blocking"),
            ("call_stk_2", "decision", "Use Loro CRDT per element", "Prevents overwrite conflicts"),
            ("call_stk_3", "risk", "Frame overlap under burst", "Serialized per-note lock"),
            ("call_stk_4", "todo", "Ship meeting wrap-up", "Archive minutes Doc and issues"),
            ("call_stk_5", "todo", "TODO: ship meeting wrap-up", "Duplicate title should dedupe"),
            ("call_stk_6", "todo", "Verify dark mode contrast", "Run VDP light and dark"),
        ] {
            let tool_msg = json!({
                "action": "response.function_call_arguments.done",
                "data": {
                    "call_id": call_id,
                    "name": TOOL_WHITEBOARD_ADD_STICKY,
                    "arguments": json!({
                        "category": category,
                        "title": title,
                        "body": body
                    }).to_string()
                }
            });
            inbound_tx.send(Incoming::Text(tool_msg.to_string())).await.unwrap();
            let resp = next_outbound_matching(call_id, &mut outbound_rx, |f| {
                f["action"] == "conversation.item.create" && f["item"]["call_id"] == call_id
            })
            .await;
            let payload: Value = serde_json::from_str(resp["item"]["output"].as_str().unwrap()).unwrap();
            assert_eq!(payload["noteId"], board_id);
            assert_eq!(payload["createdIds"].as_array().unwrap().len(), 1);
        }

        // 3. Fast tool: whiteboard_snapshot reflects the stickies just created.
        let snap_msg = json!({
            "action": "response.function_call_arguments.done",
            "data": {
                "call_id": "call_snap_1",
                "name": TOOL_WHITEBOARD_SNAPSHOT,
                "arguments": "{}"
            }
        });
        inbound_tx.send(Incoming::Text(snap_msg.to_string())).await.unwrap();
        let snap_resp = next_outbound_matching("whiteboard_snapshot", &mut outbound_rx, |f| {
            f["action"] == "conversation.item.create" && f["item"]["call_id"] == "call_snap_1"
        })
        .await;
        let snap_json: Value = serde_json::from_str(snap_resp["item"]["output"].as_str().unwrap()).unwrap();
        assert_eq!(snap_json["noteId"], board_id);
        assert_eq!(snap_json["stickies"]["topic"].as_array().unwrap().len(), 1);
        assert_eq!(snap_json["stickies"]["decision"].as_array().unwrap().len(), 1);
        assert_eq!(snap_json["stickies"]["risk"].as_array().unwrap().len(), 1);
        assert_eq!(snap_json["stickies"]["todo"].as_array().unwrap().len(), 3);

        // 4. AsyncDispatch tool: whiteboard_dispatch_agent returns immediate `dispatched` ack
        // while background worker allocates Frame + draws flowchart + injects WorkerCompleted.
        let dispatch_msg = json!({
            "action": "response.function_call_arguments.done",
            "data": {
                "call_id": "call_dispatch_1",
                "name": TOOL_WHITEBOARD_DISPATCH_AGENT,
                "arguments": json!({
                    "frameTitle": "System Flowchart",
                    "task": "Draw MOSS Live to Whiteboard CRDT architecture flow",
                    "agentProfile": "claude"
                }).to_string()
            }
        });
        inbound_tx.send(Incoming::Text(dispatch_msg.to_string())).await.unwrap();

        let ack = next_outbound_matching("whiteboard_dispatch_agent ack", &mut outbound_rx, |f| {
            f["action"] == "conversation.item.create" && f["item"]["call_id"] == "call_dispatch_1"
        })
        .await;
        let ack_json: Value = serde_json::from_str(ack["item"]["output"].as_str().unwrap()).unwrap();
        assert_eq!(ack_json["status"], "dispatched");
        assert!(ack_json["job_id"].as_str().unwrap().starts_with("voice-wb-"));

        // Wait for background worker completion commentary injected into MOSS Live.
        let completed = next_outbound_matching("worker completed commentary", &mut outbound_rx, |f| {
            f["action"] == "session.commentary.append" && f["content"].as_str().unwrap_or("").contains("[worker completed]")
        })
        .await;
        assert!(completed["content"].as_str().unwrap().contains("2-node architecture flowchart"));

        // Cleanly shut down the voice loop.
        control_tx.send(VoiceControl::Shutdown).await.unwrap();
        let _ = vibevalley_kit::task::timeout(Duration::from_secs(5), loop_task).await.unwrap().unwrap();
        assert!(closed.load(Ordering::SeqCst));

        // Verify VoiceLoopEvent emitted both FastToolCompleted and AsyncJobDispatched.
        let mut saw_fast = false;
        let mut saw_async = false;
        while let Ok(ev) = event_rx.try_recv() {
            match ev {
                VoiceLoopEvent::FastToolCompleted { tool_name, is_error, .. } if tool_name == TOOL_WHITEBOARD_SNAPSHOT && !is_error => {
                    saw_fast = true;
                }
                VoiceLoopEvent::AsyncJobDispatched { tool_name, .. } if tool_name == TOOL_WHITEBOARD_DISPATCH_AGENT => {
                    saw_async = true;
                }
                _ => {}
            }
        }
        assert!(saw_fast, "expected FastToolCompleted for whiteboard_snapshot");
        assert!(saw_async, "expected AsyncJobDispatched for whiteboard_dispatch_agent");

        // 5. Call note.canvas.meetingWrapUp with createIssues: true.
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
            assert!(issue["description"].as_str().unwrap_or("").contains(&format!("[[note:{board_id}]]")));
        }

        app.close().await;
    });
}
