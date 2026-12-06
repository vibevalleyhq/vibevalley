//! `voice.*` through its endpoints, offline: MOSS Live answered by the test,
//! the orchestrator by a scripted model.

use crate::support::RouterTestExt as _;
use std::collections::VecDeque;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use serde_json::{Value, json};
use v_agent::{ChatRequest, Completion, Delta, FinishReason, Message, ModelClient, Role, Usage};
use vibevalley_media::moss::{Effect, Session, ToolCall};
use vibevalley_protocol::{BizCode, Caller, Envelope, VoiceFix};
use vibevalley_server::app::{TestOverrides, create_app_with_overrides};
use vibevalley_server::gateway::bridge::{LiveVoiceLine as _, LiveVoiceOutbound};
use vibevalley_server::setting::Secret;
use vibevalley_server::voice::moss::{Realtime, Transcriber, Verdict, pcm16_to_wav};
use vibevalley_server::{App, Config};

struct Scripted {
    answers: Mutex<VecDeque<&'static str>>,
    seen: Mutex<Vec<ChatRequest>>,
}

impl ModelClient for Scripted {
    fn complete<'a>(&'a self, request: &'a ChatRequest, on: &'a mut (dyn FnMut(Delta) + Send)) -> v_oar::BoxFuture<'a, v_agent::Result<Completion>> {
        self.seen.lock().unwrap().push(request.clone());
        let text = self.answers.lock().unwrap().pop_front().unwrap_or("好的。");
        on(Delta::Text(text.into()));
        Box::pin(async move {
            Ok(Completion {
                message: Message {
                    role: Role::Assistant,
                    content: Some(text.into()),
                    reasoning: None,
                    tool_calls: vec![],
                    tool_call_id: None,
                },
                finish: FinishReason::Stop,
                usage: Usage {
                    input: 100,
                    output: 10,
                    cache_read: 0,
                },
            })
        })
    }
}

struct Live(Mutex<Verdict>);

impl Realtime for Live {
    fn verify<'a>(&'a self, key: &'a Secret, model: &'a str) -> vibevalley_server::BoxFuture<'a, Verdict> {
        let _ = (key, model);
        assert_eq!((key.expose(), model), ("test-key", "moss-live-1.0"));
        let verdict = self.0.lock().unwrap().clone();
        Box::pin(async move { verdict })
    }
}

struct StubTranscriber;

impl Transcriber for StubTranscriber {
    fn transcribe_wav<'a>(&'a self, key: &'a Secret, model: &'a str, wav: Vec<u8>) -> vibevalley_server::BoxFuture<'a, Result<String, String>> {
        assert_eq!(key.expose(), "test-key");
        assert_eq!(model, "moss-transcribe-diarize-pro");
        assert!(wav.starts_with(b"RIFF"));
        Box::pin(async move { Ok("合成听写结果".into()) })
    }
}

struct Farm {
    _dir: tempfile::TempDir,
    app: App,
    live: Arc<Live>,
    model: Arc<Scripted>,
}

impl Farm {
    fn voice(&self) -> &Arc<vibevalley_server::orchestration::VoiceWorkflow> {
        &self.app.test_internals().orchestration.voice
    }

    fn call(&self, op: &str, payload: Value) -> Envelope {
        self.app.router().call_as_sync(Caller::User, op, payload)
    }

    fn ok(&self, op: &str, payload: Value) -> Value {
        let e = self.call(op, payload);
        assert_eq!(e.biz_code, 0, "{op}: {}", e.message);
        e.data.unwrap_or(Value::Null)
    }

    /// One MOSS account bound to Live.
    fn moss(&self) {
        self.ok(
            "provider.update",
            json!({
                "revision": 0,
                "connections": [{ "id": "moss", "name": "MOSS", "adapter": "moss", "enabled": true, "key": "test-key" }],
                "live": { "connection": "moss", "model": "moss-live-1.0" },
                "image": null, "understanding": null, "speech": null, "speakers": null,
                "voiceDesign": null, "transcription": null, "vision": null
            }),
        );
    }

    fn messages(&self) -> Vec<Value> {
        let general = self.app.test_internals().channel.default_channel();
        self.ok("channel.message.list", json!({ "id": general }))
            .as_array()
            .cloned()
            .unwrap_or_default()
    }

    fn message(&self, text: &str) -> Option<Value> {
        self.messages().into_iter().find(|m| m["text"] == text)
    }
}

impl Drop for Farm {
    fn drop(&mut self) {
        v_core::rt::block_on(self.app.close());
    }
}

fn farm(answers: &[&'static str]) -> Farm {
    vibevalley_core::i18n::set_locale("zh");
    let dir = tempfile::tempdir().unwrap();
    let model = Arc::new(Scripted {
        answers: Mutex::new(answers.iter().copied().collect()),
        seen: Mutex::new(vec![]),
    });
    let mut registry = v_oar::Registry::new();
    registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
    let live = Arc::new(Live(Mutex::new(Verdict::Ok)));
    let app = v_core::rt::block_on(create_app_with_overrides(
        Config {
            orchestrator_listens: true,
            ..Config::for_test(dir.path())
        },
        TestOverrides::new()
            .with_registry(Arc::new(registry))
            .with_model_client(model.clone())
            .with_voice_realtime(live.clone())
            .with_voice_transcriber(Arc::new(StubTranscriber)),
    ))
    .unwrap();
    Farm { _dir: dir, app, live, model }
}

#[test]
fn every_voice_endpoint_is_served_and_retired_endpoints_are_gone() {
    let f = farm(&[]);
    assert!(f.app.router().answers("voice.moss.verify"));
    for retired in [
        "voice.dictate",
        "voice.grant.renew",
        "voice.hear",
        "voice.grant.create",
        "voice.call.start",
        "voice.call.stop",
        "voice.call.hear",
        "voice.call.say",
        "voice.asr.start",
        "voice.asr.stop",
        "voice.asr.transcribe",
    ] {
        assert!(!f.app.router().answers(retired), "retired endpoint still registered: {retired}");
    }
}

#[test]
fn moss_live_is_asked_whether_it_takes_the_bound_key() {
    let f = farm(&[]);
    assert_eq!(
        f.ok("voice.moss.verify", json!(null))["problem"],
        "请先在 AI 服务中为 MOSS Live 绑定已启用的连接"
    );
    f.moss();
    assert_eq!(f.ok("voice.moss.verify", json!(null))["problem"], "");
    *f.live.0.lock().unwrap() = Verdict::Refused("invalid key".into());
    assert_eq!(f.ok("voice.moss.verify", json!(null))["problem"], "MOSS Live 不认这个 Key：invalid key");
    *f.live.0.lock().unwrap() = Verdict::Silent;
    assert_eq!(f.ok("voice.moss.verify", json!(null))["problem"], "MOSS Live 8 秒内没回应");
}

#[test]
fn a_farm_call_runs_over_moss_live() {
    v_core::testing::async_test(async {
        let f = farm(&["一共三张，两张在做。"]);
        f.ok("setting.update", json!({ "voice": { "persona": "你是助手。", "greeting": "我在呢。" } }));
        let none = f.voice().grant().unwrap_err();
        assert_eq!(none.biz_code, BizCode::VoiceUnavailable);
        assert_eq!(none.detail.settings, Some(VoiceFix::Moss));
        f.moss();

        let grant = f.voice().grant().unwrap();
        let (channel, uid) = (grant.channel, grant.uid);
        assert!(
            channel.starts_with("vibevalley-") && uid.parse::<u32>().is_ok_and(|n| (1000..10_000_000).contains(&n)),
            "{channel} {uid}"
        );

        // Unknown grant is refused.
        assert_eq!(
            f.voice().start_with_about("vibevalley-0-nobody", "1000", None).unwrap_err().biz_code,
            BizCode::VoiceUnavailable
        );

        let call = f.voice().start_with_about(&channel, &uid, None).unwrap();
        let agent = format!("moss-{channel}");
        assert_eq!(call.agent_id, agent);
        // A grant starts only one call.
        let again = f.voice().start_with_about(&channel, &uid, None).unwrap_err();
        assert_eq!(again.biz_code, BizCode::VoiceUnavailable);
        assert_eq!(again.message, "这通电话已经在接通");

        // The host's line: where to connect, with which key, and the typed session setup.
        let line = f.voice().moss_line().unwrap();
        let setup = line.setup();
        let (mut session, attach_frame) = Session::new(setup.clone()).unwrap();
        let attach_wire: Value = serde_json::from_str(&attach_frame.to_json()).unwrap();
        assert_eq!(attach_wire["delegation"]["type"], "client");
        let effects = session
            .on_text(r#"{"action":"session_attached","data":{"session_id":"s1","memory_scope":"session","delegation":"client"}}"#)
            .unwrap();
        let mut update_frame = None;
        for effect in effects {
            match effect {
                Effect::Send(frame) => update_frame = Some(frame),
                Effect::DelegationEvent(ev) => line.on_delegation_event(ev),
                _ => {}
            }
        }
        let update: Value = serde_json::from_str(&update_frame.expect("expected session.update frame").to_json()).unwrap();
        assert_eq!(
            (setup.url().as_str(), line.key.expose()),
            ("wss://api.mosi.cn/v1/realtime?model=moss-live-1.0", "test-key")
        );
        assert!(f.voice().moss_line().is_err());
        let mut outgoing = line.take_outgoing().unwrap();
        async fn recv_timeout(rx: &mut tokio::sync::mpsc::Receiver<LiveVoiceOutbound>, wait: Duration) -> Option<LiveVoiceOutbound> {
            v_core::task::timeout(wait, rx.recv()).await.ok().flatten()
        }
        assert_eq!(update["session"]["persona"]["prompt"], "你是助手。");
        let tools = update["session"]["tools"].as_array().unwrap();
        assert!(tools.iter().any(|t| t["name"] == "get_workspace_status" && t["execution_mode"] == "sync"));
        assert!(!tools.iter().any(|t| t["name"] == "ask_orchestrator"));
        assert!(!tools.iter().any(|t| t["name"] == "whiteboard_dispatch_agent"));
        assert!(Session::new(setup).is_ok());

        // Words for the call wait until MOSS session becomes live.
        assert!(f.voice().speak("小吴的测试跑完了。"));
        assert!(outgoing.try_recv().is_err());
        line.on_ready();
        assert!(matches!(
            outgoing.try_recv().unwrap(),
            LiveVoiceOutbound::Commentary { content, .. } if content == "小吴的测试跑完了。"
        ));
        assert!(f.voice().speak("后面的直接送到。"));
        assert!(matches!(
            outgoing.try_recv().unwrap(),
            LiveVoiceOutbound::Commentary { content, .. } if content == "后面的直接送到。"
        ));

        // Fast sync tool executes via v_agent::Tool and returns typed is_error=false.
        let status_call = ToolCall::new("c-status", "get_workspace_status", "{}");
        line.on_tool_call(status_call.clone());
        line.on_tool_call(status_call);
        match recv_timeout(&mut outgoing, Duration::from_secs(10)).await.unwrap() {
            LiveVoiceOutbound::ToolAnswer { call_id, output, is_error } => {
                assert_eq!(call_id, "c-status");
                assert!(!is_error, "{output}");
                let parsed: Value = serde_json::from_str(&output).unwrap();
                assert!(parsed.get("active_sessions").is_some());
            }
            other => panic!("expected sync ToolAnswer, got {other:?}"),
        }
        // Duplicate call_id is executed once.
        assert!(recv_timeout(&mut outgoing, Duration::from_millis(200)).await.is_none());

        // Native MOSS client delegation (`session.delegation.created`) runs on the orchestrator,
        // emits silent `session.thinking.append` progress, and finishes with `session.commentary.append`.
        let created = vibevalley_media::moss::decode_inbound(
        r#"{"action":"session.delegation.created","data":{"delegation":{"id":"del-1","target":"client"},"objective":"现在有几张工单？","purpose":"task","context":[{"role":"user","content":"现在有几张工单？"}]}}"#,
    )
    .unwrap();
        line.on_delegation_event(created);
        let mut saw_thinking = false;
        let mut final_commentary = None;
        let deadline = std::time::Instant::now() + Duration::from_secs(30);
        while final_commentary.is_none() && std::time::Instant::now() < deadline {
            match recv_timeout(&mut outgoing, Duration::from_secs(5))
                .await
                .expect("timed out waiting for delegation frame")
            {
                LiveVoiceOutbound::Delegation(vibevalley_media::moss::OutboundFrame::ThinkingAppend { event_id, delegation_id, .. }) => {
                    assert_eq!(delegation_id, "del-1");
                    saw_thinking = true;
                    line.on_delegation_event(vibevalley_media::moss::InboundEvent::ThinkingAppended {
                        client_event_id: Some(event_id),
                        delegation_id: Some(delegation_id),
                    });
                }
                LiveVoiceOutbound::Delegation(vibevalley_media::moss::OutboundFrame::CommentaryAppend {
                    event_id,
                    delegation_id,
                    content,
                    status,
                }) => {
                    assert_eq!(delegation_id, "del-1");
                    assert_eq!(status, vibevalley_media::moss::AppendStatus::Completed);
                    line.on_delegation_event(vibevalley_media::moss::InboundEvent::CommentaryAppended {
                        client_event_id: Some(event_id),
                        delegation_id: Some(delegation_id),
                    });
                    final_commentary = Some(content);
                }
                other => panic!("unexpected outbound frame during delegation: {other:?}"),
            }
        }
        assert!(saw_thinking, "expected silent thinking progress before commentary");
        assert_eq!(final_commentary.as_deref(), Some("一共三张，两张在做。"));
        assert_eq!(f.model.seen.lock().unwrap().len(), 1);
        let input = f.model.seen.lock().unwrap()[0].messages.last().unwrap().content.clone().unwrap_or_default();
        assert!(input.contains("现在有几张工单？"), "{input}");

        // Heard and said transcripts go into chat; sendKey deduplicates, greeting is skipped.
        (f.voice().heard(&agent, "现在有几张工单？", None, Some("m-1"))).await.unwrap();
        (f.voice().heard(&agent, "现在有几张工单？", None, Some("m-1"))).await.unwrap();
        assert_eq!(f.messages().iter().filter(|m| m["text"] == "现在有几张工单？").count(), 1);
        assert_eq!(f.message("现在有几张工单？").unwrap()["spoken"], true);

        (f.voice().said(&agent, " 我在呢。 ")).await.unwrap();
        (f.voice().said(&agent, "一共三张，两张在做。")).await.unwrap();
        assert!(f.message("我在呢。").is_none());
        let said = f.message("一共三张，两张在做。").expect("kept");
        assert_eq!((said["from"].as_str(), said["spoken"].as_bool()), (Some("orchestrator"), Some(true)), "{said}");

        // The host's socket closing ends the call.
        drop(line);
        assert_eq!(
            (f.voice().heard(&agent, "喂", None, None)).await.unwrap_err().biz_code,
            BizCode::VoiceCallFailed
        );
        assert_eq!((f.voice().said(&agent, "在")).await.unwrap_err().biz_code, BizCode::VoiceCallFailed);
        assert!(!f.voice().speak("没人听"));
        f.voice().stop(&agent).unwrap();
        assert!(f.voice().moss_line().is_ok());
    });
}

#[test]
fn a_moss_call_answering_a_ring_speaks_what_rang() {
    let f = farm(&["#3 做完了，等你验收。"]);
    f.moss();
    let line = f.voice().moss_line().unwrap();
    let mut outgoing = line.take_outgoing().unwrap();
    let _ = line.setup();
    line.on_ready();

    let grant = f.voice().grant().unwrap();
    let call = f.voice().start_with_about(&grant.channel, &grant.uid, Some("#3 等你验收")).unwrap();
    let outbound = v_core::rt::block_on(async { v_core::task::timeout(Duration::from_secs(30), outgoing.recv()).await })
        .ok()
        .flatten()
        .expect("ring commentary delivered");
    assert!(matches!(
        outbound,
        LiveVoiceOutbound::Commentary { content, .. } if content == "#3 做完了，等你验收。"
    ));

    let seen = f.model.seen.lock().unwrap();
    let input = seen[0].messages.last().unwrap().content.clone().unwrap_or_default();
    assert!(
        input.contains("[来源：通话]\n用户接起了你打的电话。你打电话是为了这件事：#3 等你验收"),
        "{input}"
    );
    drop(seen);
    f.voice().stop(&call.agent_id).unwrap();
}

#[test]
fn asr_dictation_and_transcription_work_offline() {
    v_core::testing::async_test(async {
        let f = farm(&[]);
        let missing = f.voice().asr_line().err().expect("asr_line requires live account");
        assert_eq!(missing.biz_code, BizCode::VoiceUnavailable);
        assert_eq!(missing.detail.settings, Some(VoiceFix::Moss));
        assert!(!f.voice().can_transcribe());

        f.ok(
            "provider.update",
            json!({
                "revision": 0,
                "connections": [{ "id": "moss", "name": "MOSS", "adapter": "moss", "enabled": true, "key": "test-key" }],
                "live": { "connection": "moss", "model": "moss-live-1.0" },
                "transcription": { "connection": "moss", "model": "moss-transcribe-diarize-pro" },
                "image": null, "understanding": null, "speech": null, "speakers": null,
                "voiceDesign": null, "vision": null
            }),
        );
        assert!(f.voice().can_transcribe());

        let line = f.voice().asr_line().unwrap();
        let setup = line.setup();
        assert_eq!(setup.url(), "wss://api.mosi.cn/v1/realtime?model=moss-live-1.0");
        assert_eq!(line.bearer_token(), "test-key");
        let (mut session, _) = Session::new(setup).unwrap();
        let effects = session
            .on_text(r#"{"action":"session_attached","data":{"session_id":"s1","memory_scope":"session","delegation":"none"}}"#)
            .unwrap();
        let Some(Effect::Send(update_frame)) = effects.into_iter().next() else {
            panic!("expected session.update frame");
        };
        let update: Value = serde_json::from_str(&update_frame.to_json()).unwrap();
        assert_eq!(update["session"]["tools"], json!([]));

        let bad = (f.voice().transcribe_wav(b"not-wav".to_vec())).await.unwrap_err();
        assert_eq!(bad.biz_code, BizCode::InvalidInput);

        let wav = pcm16_to_wav(&[1, 0, 2, 0], 16_000, 1);
        let transcribed = (f.voice().transcribe_wav(wav)).await.unwrap();
        assert_eq!(transcribed, "合成听写结果");

        // Unbinding Transcription disables batch transcription while leaving Live ASR line available.
        f.ok(
            "provider.update",
            json!({
                "revision": 1,
                "connections": [{ "id": "moss", "name": "MOSS", "adapter": "moss", "enabled": true, "key": "test-key" }],
                "live": { "connection": "moss", "model": "moss-live-1.0" },
                "transcription": null,
                "image": null, "understanding": null, "speech": null, "speakers": null,
                "voiceDesign": null, "vision": null
            }),
        );
        assert!(!f.voice().can_transcribe());
        assert!(f.voice().asr_line().is_ok());

        // Flash transcription model is also recognized as a valid batch ASR target.
        f.ok(
            "provider.update",
            json!({
                "revision": 2,
                "connections": [{ "id": "moss", "name": "MOSS", "adapter": "moss", "enabled": true, "key": "test-key" }],
                "live": { "connection": "moss", "model": "moss-live-1.0" },
                "transcription": { "connection": "moss", "model": "moss-transcribe-diarize-flash-2026-09-02" },
                "image": null, "understanding": null, "speech": null, "speakers": null,
                "voiceDesign": null, "vision": null
            }),
        );
        assert!(f.voice().can_transcribe());
    });
}

#[test]
fn asr_transcript_polish_restores_punctuation_and_preserves_empty_fallback() {
    v_core::testing::async_test(async {
        let f = farm(&["我想看一下日志。", "   "]);
        let polished = (f.voice().polish_transcript("呃 那个 我想我想 看一下 日志")).await.unwrap();
        assert_eq!(polished, "我想看一下日志。");
        let seen = f.model.seen.lock().unwrap();
        assert_eq!(seen.len(), 1);
        assert_eq!(
            seen[0].messages[0].content.as_deref(),
            Some(vibevalley_server::voice::prompt::ASR_POLISH_SYSTEM)
        );
        assert_eq!(seen[0].messages[1].content.as_deref(), Some("呃 那个 我想我想 看一下 日志"));
        drop(seen);

        // Empty model completion falls back cleanly to the trimmed raw transcript.
        let kept = (f.voice().polish_transcript("  keep raw text  ")).await.unwrap();
        assert_eq!(kept, "keep raw text");
    });
}
