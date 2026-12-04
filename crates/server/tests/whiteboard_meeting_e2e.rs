//! Full-flow offline E2E test for VibeValley Whiteboard Meeting Mode:
//! drives the real `VoiceAgentHost` + `Orchestrator` + SQLite/Loro `NoteManager` + `Board`:
//!
//! 1. Viewport/selection sync (`VoiceViewportContext`)
//! 2. `whiteboard_add_sticky` (`Fast`: `topic`, `decision`, `risk`, `todo`, + duplicate `todo`)
//! 3. `whiteboard_snapshot` (`Fast`)
//! 4. `whiteboard_dispatch_agent` (`AsyncDispatch`: immediate ack while background job allocates
//!    a non-overlapping Frame, draws a flowchart into that Frame, and emits `WorkerCompleted`)
//! 5. `note.canvas.meetingWrapUp` (`createIssues: true` -> real Block Doc minutes + deduped Issues)

use std::sync::Arc;
use std::time::Duration;

use serde_json::{Value, json};
use tokio::sync::mpsc;
use vibevalley_agent::voice::{VoiceBackgroundEvent, VoiceToolHost as _, VoiceToolInvocation, VoiceToolTier, VoiceViewportContext};
use vibevalley_agent::{ChatRequest, Completion, Delta, FinishReason, Message, ModelClient, Role, ToolCall as AgentToolCall, Usage};
use vibevalley_oar::BoxFuture;
use vibevalley_protocol::{Caller, Envelope, NoteType};
use vibevalley_server::Config;
use vibevalley_server::agent::orchestrator::voice_host::{TOOL_WHITEBOARD_ADD_STICKY, TOOL_WHITEBOARD_DISPATCH_AGENT, TOOL_WHITEBOARD_SNAPSHOT};
use vibevalley_server::app::{TestOverrides, create_app_with_overrides};

fn ok(e: Envelope) -> Value {
    assert_eq!(e.biz_code, 0, "{}", e.message);
    e.data.unwrap_or(Value::Null)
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

#[test]
fn whiteboard_meeting_full_e2e_voice_host_tools_and_wrap_up() {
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

        // Build real VoiceAgentHost wired to the real Orchestrator, NoteManager, and Board.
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
        host.set_viewport_context(Some(viewport));

        // 1. Fast tool: whiteboard_add_sticky (topic, decision, risk, todo, duplicate todo).
        for (call_id, category, title, body) in [
            ("call_stk_1", "topic", "Full-duplex voice control", "Keep audio non-blocking"),
            ("call_stk_2", "decision", "Use Loro CRDT per element", "Prevents overwrite conflicts"),
            ("call_stk_3", "risk", "Frame overlap under burst", "Serialized per-note lock"),
            ("call_stk_4", "todo", "Ship meeting wrap-up", "Archive minutes Doc and issues"),
            ("call_stk_5", "todo", "TODO: ship meeting wrap-up", "Duplicate title should dedupe"),
            ("call_stk_6", "todo", "Verify dark mode contrast", "Run VDP light and dark"),
        ] {
            let res = host
                .execute_fast(&VoiceToolInvocation {
                    call_id: call_id.into(),
                    name: TOOL_WHITEBOARD_ADD_STICKY.into(),
                    arguments: json!({
                        "category": category,
                        "title": title,
                        "body": body
                    })
                    .to_string(),
                })
                .await;
            assert!(!res.is_error, "{call_id}: {}", res.output);
            let payload: Value = serde_json::from_str(&res.output).unwrap();
            assert_eq!(payload["noteId"], board_id);
            assert_eq!(payload["createdIds"].as_array().unwrap().len(), 1);
        }

        // 2. Fast tool: whiteboard_snapshot reflects the stickies just created.
        let snap_res = host
            .execute_fast(&VoiceToolInvocation {
                call_id: "call_snap_1".into(),
                name: TOOL_WHITEBOARD_SNAPSHOT.into(),
                arguments: "{}".into(),
            })
            .await;
        assert!(!snap_res.is_error, "{}", snap_res.output);
        let snap_json: Value = serde_json::from_str(&snap_res.output).unwrap();
        assert_eq!(snap_json["noteId"], board_id);
        assert_eq!(snap_json["stickies"]["topic"].as_array().unwrap().len(), 1);
        assert_eq!(snap_json["stickies"]["decision"].as_array().unwrap().len(), 1);
        assert_eq!(snap_json["stickies"]["risk"].as_array().unwrap().len(), 1);
        assert_eq!(snap_json["stickies"]["todo"].as_array().unwrap().len(), 3);

        // 3. AsyncDispatch tool: whiteboard_dispatch_agent returns immediate `dispatched` handle
        // while background worker allocates Frame + draws flowchart + emits WorkerCompleted.
        let (bg_tx, mut bg_rx) = mpsc::channel(32);
        let job = host
            .dispatch_async(
                VoiceToolInvocation {
                    call_id: "call_dispatch_1".into(),
                    name: TOOL_WHITEBOARD_DISPATCH_AGENT.into(),
                    arguments: json!({
                        "frameTitle": "System Flowchart",
                        "task": "Draw MOSS Live to Whiteboard CRDT architecture flow",
                        "agentProfile": "claude"
                    })
                    .to_string(),
                },
                bg_tx,
            )
            .await
            .unwrap();
        assert!(job.job_id.starts_with("voice-wb-"));

        let mut completed_output = None;
        let deadline = tokio::time::Instant::now() + Duration::from_secs(15);
        while completed_output.is_none() {
            let remaining = deadline.saturating_duration_since(tokio::time::Instant::now());
            let ev = vibevalley_kit::task::timeout(remaining, bg_rx.recv())
                .await
                .expect("timed out waiting for WorkerCompleted")
                .expect("background event channel closed before WorkerCompleted");
            if let VoiceBackgroundEvent::WorkerCompleted { output, .. } = ev {
                completed_output = output;
            }
        }
        assert!(completed_output.unwrap_or_default().contains("2-node architecture flowchart"));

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
            assert!(issue["description"].as_str().unwrap_or("").contains(&format!("[[note:{board_id}]]")));
        }

        app.close().await;
    });
}
