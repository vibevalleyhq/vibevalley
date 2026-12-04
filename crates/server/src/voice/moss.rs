//! MOSS Live setup builders and tool-call decoding backed by [`vibevalley_realtime::moss`],
//! plus key verification and batch WAV transcription backed by [`vibevalley_media::vendor::Moss`].

use std::sync::Arc;
use std::time::Duration;

use vibevalley_agent::voice::{VoiceToolSpec, VoiceToolTier};
use vibevalley_media::Stop;
use vibevalley_media::vendor::{Moss, Reason};
use vibevalley_protocol::TRANSCRIPTION_MODELS;
pub use vibevalley_realtime::moss::pcm16_to_wav;
use vibevalley_realtime::moss::{LiveModel, Setup, ToolCall, split_instruction_chunks};

use super::prompt;
use crate::context::http::Fetch;
use crate::setting::Secret;

const ARGUMENTS_MAX_UTF16: usize = 32_000;
const CALL_ID_MAX_UTF16: usize = 256;

/// Builds the typed [`Setup`] for a voice call over MOSS Live, registering fast tools as `Sync`
/// and async dispatch tools as `AsyncEffect`, with scene-aware whiteboard persona when active.
pub fn call_setup(model: LiveModel, persona: &str, greeting: &str, tools: &[VoiceToolSpec], whiteboard: Option<(&str, &str)>) -> Setup {
    let (active_persona, instructions) = match whiteboard {
        Some((note_id, title)) => (
            prompt::whiteboard_meeting_persona(title),
            prompt::whiteboard_meeting_instructions(title, note_id),
        ),
        None => (persona.to_owned(), prompt::moss_instructions(greeting)),
    };
    let mut setup = Setup::call(model)
        .with_persona(&prompt::prompts().call_name, &active_persona)
        .with_instructions(instructions);
    for spec in tools {
        setup = match spec.tier {
            VoiceToolTier::Fast => setup
                .with_sync_tool(&spec.name, &spec.description, &spec.parameters)
                .expect("fast voice tool schema serializes"),
            VoiceToolTier::AsyncDispatch => setup
                .with_async_tool(&spec.name, &spec.description, &spec.parameters)
                .expect("async voice tool schema serializes"),
        };
    }
    setup
}

/// Builds the typed [`Setup`] for dictation-only ASR over MOSS Live (no tools).
pub fn asr_setup(model: LiveModel) -> Setup {
    Setup::dictation(model)
        .with_persona(&prompt::prompts().asr_name, prompt::ASR_PERSONA)
        .with_instructions(prompt::ASR_INSTRUCTIONS)
}

/// Validates basic bounds on an inbound MOSS Live [`ToolCall`] before dispatching to `VoiceAgentHost`.
pub fn validate_tool_call(call: &ToolCall) -> bool {
    !call.name.trim().is_empty()
        && !call.call_id.is_empty()
        && call.call_id.encode_utf16().count() <= CALL_ID_MAX_UTF16
        && call.arguments.encode_utf16().count() <= ARGUMENTS_MAX_UTF16
}

/// Splits commentary text into MOSS-bounded chunks (at most 2000 characters each).
pub fn commentary_chunks(piece: &str) -> Vec<String> {
    split_instruction_chunks(piece)
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Verdict {
    Ok,
    Refused(String),
    Unreachable(String),
    Failed(String),
    Silent,
}

/// How MOSS Live is asked whether it takes a key; a test answers for it.
pub trait Realtime: Send + Sync {
    fn verify_async<'a>(&'a self, key: &'a Secret, model: &'a str) -> crate::BoxFuture<'a, Verdict>;
}

/// Verifies a MOSS API key via [`Moss::check_key`] (`GET /audio/voices?limit=1`)
/// after validating that `model` is a known [`LiveModel`].
pub struct HttpProbe(pub Arc<dyn Fetch>);

fn redact(key: &Secret, text: &str) -> String {
    text.replace(key.expose(), "[redacted]").chars().take(200).collect()
}

impl Realtime for HttpProbe {
    fn verify_async<'a>(&'a self, key: &'a Secret, model: &'a str) -> crate::BoxFuture<'a, Verdict> {
        Box::pin(async move {
            if model.parse::<LiveModel>().is_err() {
                return Verdict::Refused(format!("unsupported MOSS Live model: {model}"));
            }
            let moss = Moss { fetch: self.0.clone() };
            let stop = Stop::default();
            match vibevalley_kit::task::timeout(Duration::from_secs(8), moss.check_key(key.expose(), &stop)).await {
                Err(_) => {
                    stop.abort();
                    Verdict::Silent
                }
                Ok(Ok(())) => Verdict::Ok,
                Ok(Err(err)) if err.reason == Reason::Timeout => Verdict::Silent,
                Ok(Err(err)) if err.reason == Reason::Credentials || matches!(err.status, Some(401 | 403)) => Verdict::Refused(redact(key, &err.to_string())),
                Ok(Err(err)) if err.reason == Reason::Network => Verdict::Unreachable(redact(key, err.message.as_deref().unwrap_or("network error"))),
                Ok(Err(other)) => Verdict::Failed(redact(key, &other.to_string())),
            }
        })
    }
}

/// One-shot speech-to-text provider used by `Voice::transcribe_wav` for batch ASR fallback.
pub trait Transcriber: Send + Sync {
    fn transcribe_wav_async<'a>(&'a self, key: &'a Secret, model: &'a str, wav: Vec<u8>) -> crate::BoxFuture<'a, Result<String, String>>;
}

/// Transcribes a short WAV clip directly via [`Moss::transcribe_wav`] (`POST /audio/transcriptions`).
pub struct HttpTranscriber(pub Arc<dyn Fetch>);

impl Transcriber for HttpTranscriber {
    fn transcribe_wav_async<'a>(&'a self, key: &'a Secret, model: &'a str, wav: Vec<u8>) -> crate::BoxFuture<'a, Result<String, String>> {
        Box::pin(async move {
            if !TRANSCRIPTION_MODELS.contains(&model) {
                return Err(format!("unknown MOSS transcription model: {model}"));
            }
            let moss = Moss { fetch: self.0.clone() };
            moss.transcribe_wav(key.expose(), model, wav, &Stop::default())
                .await
                .map_err(|e| redact(key, &e.to_string()))
        })
    }
}

#[cfg(test)]
mod tests {
    use serde_json::{Value, json};
    use vibevalley_realtime::moss::{Effect, Session};

    use super::*;
    use crate::context::http::{FetchError, Request, Response};

    fn make_call(id: &str, name: &str, arguments: Value) -> ToolCall {
        ToolCall::new(id, name, arguments.to_string())
    }

    fn session_update_frame(setup: Setup) -> Value {
        let (mut session, _) = Session::new(setup).unwrap();
        let effects = session
            .on_text(r#"{"action":"session_attached","data":{"session_id":"s1","memory_scope":"session","delegation":"none"}}"#)
            .unwrap();
        let Some(Effect::Send(frame)) = effects.into_iter().next() else {
            panic!("expected session.update frame");
        };
        serde_json::from_str(&frame.to_json()).unwrap()
    }

    #[test]
    fn a_tool_call_is_validated_and_bounded() {
        let valid = make_call("c1", "whiteboard_add_sticky", json!({ "title": "风险项" }));
        assert!(validate_tool_call(&valid));

        for bad in [
            make_call("", "ask_orchestrator", json!({ "question": "q" })),
            make_call(&"x".repeat(257), "ask_orchestrator", json!({ "question": "q" })),
            make_call("c1", "  ", json!({ "question": "q" })),
            ToolCall::new("c1", "ask_orchestrator", "q".repeat(32_001)),
        ] {
            assert!(!validate_tool_call(&bad));
        }
    }

    #[test]
    fn setups_pass_session_limits_and_commentary_chunks_at_append_limit() {
        let specs = vec![
            VoiceToolSpec::fast("whiteboard_snapshot", "Read whiteboard snapshot", json!({ "type": "object", "properties": {} })),
            VoiceToolSpec::async_dispatch(
                "ask_orchestrator",
                "Ask orchestrator",
                json!({ "type": "object", "properties": { "question": { "type": "string" } }, "required": ["question"] }),
            ),
        ];
        let call = call_setup(LiveModel::Live, "你是助手。", "来啦", &specs, None);
        assert_eq!(call.url(), "wss://api.mosi.cn/v1/realtime?model=moss-live-1.0");
        let update = session_update_frame(call);
        assert_eq!(update["session"]["persona"]["name"], "小谷");
        assert_eq!(update["session"]["persona"]["prompt"], "你是助手。");
        assert_eq!(update["session"]["tools"][0]["name"], "whiteboard_snapshot");
        assert_eq!(update["session"]["tools"][0]["execution_mode"], "sync");
        assert_eq!(update["session"]["tools"][1]["name"], "ask_orchestrator");
        assert_eq!(update["session"]["tools"][1]["execution_mode"], "async_effect");

        let asr = asr_setup(LiveModel::Live);
        let asr_update = session_update_frame(asr);
        assert_eq!(asr_update["session"]["tools"], json!([]));

        let chunks = commentary_chunks(&format!(" {} ", "字".repeat(4500)));
        let sizes: Vec<usize> = chunks.iter().map(|c| c.chars().count()).collect();
        assert_eq!(sizes, [2000, 2000, 500]);
    }

    #[tokio::test]
    async fn the_key_is_asked_over_https_without_opening_a_session() {
        let probe = |answer: Result<(u16, &'static str), FetchError>| async move {
            let answer = vibevalley_kit::sync::Mutex::new(Some(answer));
            HttpProbe(Arc::new(move |r: Request| {
                assert_eq!(r.url, "https://api.mosi.cn/v1/audio/voices?limit=1");
                answer.lock().take().unwrap().map(|(status, body)| Response {
                    status,
                    headers: vec![("content-type".into(), "application/json".into())],
                    body: Box::new(std::io::Cursor::new(body.as_bytes().to_vec())),
                })
            }))
            .verify_async(&Secret::new("test-key"), "moss-live-1.0")
            .await
        };
        assert_eq!(probe(Ok((200, r#"{"object":"list","data":[],"has_more":false}"#))).await, Verdict::Ok);
        assert!(matches!(
            probe(Ok((401, r#"{"error":{"code":"authentication_error","message":"invalid key test-key"}}"#))).await,
            Verdict::Refused(msg) if msg.contains("invalid key [redacted]") && !msg.contains("test-key")
        ));
        assert!(matches!(probe(Ok((503, ""))).await, Verdict::Failed(msg) if msg.contains("503")));
        assert_eq!(probe(Err(FetchError::Timeout)).await, Verdict::Silent);
        assert_eq!(probe(Err(FetchError::Network("dns".into()))).await, Verdict::Unreachable("dns".into()));
        assert!(matches!(
            HttpProbe(Arc::new(|_| unreachable!()))
                .verify_async(&Secret::new("test-key"), "not-a-live-model")
                .await,
            Verdict::Refused(_)
        ));
    }

    #[tokio::test]
    async fn asr_transcriber_round_trips_wav_through_moss_client() {
        let wav = pcm16_to_wav(&[1, 0, 2, 0], 16_000, 1);
        assert_eq!(&wav[0..4], b"RIFF");
        assert_eq!(&wav[8..12], b"WAVE");
        assert_eq!(wav.len(), 48);

        let (vendor, _) = crate::fake::moss::network();
        let text = HttpTranscriber(vendor)
            .transcribe_wav_async(&Secret::new("test-key"), "moss-transcribe-diarize-pro", wav)
            .await
            .unwrap();
        assert_eq!(text, "First synthetic speaker. Second synthetic speaker.");
    }
}
