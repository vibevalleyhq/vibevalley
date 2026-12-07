//! MOSS Live setup builders and tool-call decoding backed by [`vibevalley_media::moss`],
//! plus key verification and batch WAV transcription backed by [`vibevalley_media::vendor::Moss`].

use std::sync::Arc;
use std::time::Duration;

use v_agent::ToolSpec;
use vibevalley_media::Stop;
pub use vibevalley_media::moss::pcm16_to_wav;
use vibevalley_media::moss::{LiveModel, Setup, ToolCall, split_instruction_chunks};
use vibevalley_media::vendor::{Moss, Reason};
use vibevalley_protocol::TRANSCRIPTION_MODELS;

use super::prompt;
use crate::context::http::Fetch;
use crate::setting::Secret;

const ARGUMENTS_MAX_UTF16: usize = 32_000;
const CALL_ID_MAX_UTF16: usize = 256;

fn moss_tool_parameters(schema: &serde_json::Value) -> serde_json::Value {
    let mut value = schema.clone();
    if let Some(obj) = value.as_object_mut() {
        obj.remove("$schema");
        obj.remove("title");
    }
    value
}

fn local_iana_time_zone() -> Option<String> {
    std::env::var("TZ")
        .ok()
        .map(|tz| tz.trim().trim_start_matches(':').to_owned())
        .filter(|tz| !tz.is_empty() && tz.len() <= 64 && vibevalley_core::cron::given_zone(tz).is_some())
        .or_else(|| {
            jiff::tz::TimeZone::system()
                .iana_name()
                .map(str::to_owned)
                .filter(|tz| !tz.is_empty() && tz.len() <= 64)
        })
}

/// Typed fast-tool registration passed from orchestration into MOSS Live setup,
/// carrying its read-only hint explicitly instead of matching hardcoded tool names.
#[derive(Debug, Clone)]
pub struct VoiceToolSpec {
    pub spec: ToolSpec,
    pub read_only: bool,
}

/// Builds the typed [`Setup`] for a voice call over MOSS Live with native client delegation
/// enabled and scene-scoped [`VoiceToolSpec`] tools registered with read-only hints.
pub fn call_setup(model: LiveModel, persona: &str, greeting: &str, tools: &[VoiceToolSpec], whiteboard: Option<(&str, &str)>) -> Setup {
    let (active_persona, instructions) = match whiteboard {
        Some((note_id, title)) => (
            prompt::whiteboard_meeting_persona(title),
            prompt::whiteboard_meeting_instructions(title, note_id),
        ),
        None => (persona.to_owned(), prompt::moss_instructions(greeting)),
    };
    let mut setup = Setup::call(model)
        .with_client_delegation()
        .with_persona(&prompt::prompts().call_name, &active_persona)
        .with_instructions(instructions);
    if let Some(tz) = local_iana_time_zone() {
        setup = setup.with_time_zone(tz);
    }
    for entry in tools {
        let params = moss_tool_parameters(&entry.spec.parameters);
        setup = if entry.read_only {
            setup
                .with_read_only_sync_tool(&entry.spec.name, &entry.spec.description, &params)
                .expect("voice tool schema serializes")
        } else {
            setup
                .with_sync_tool(&entry.spec.name, &entry.spec.description, &params)
                .expect("voice tool schema serializes")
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

/// Validates basic bounds on an inbound MOSS Live [`ToolCall`] before dispatching to `VoiceWorkflow`.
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
    fn verify<'a>(&'a self, key: &'a Secret, model: &'a str) -> crate::BoxFuture<'a, Verdict>;
}

/// Verifies a MOSS API key via [`Moss::check_key`] (`GET /audio/voices?limit=1`)
/// after validating that `model` is a known [`LiveModel`].
pub struct HttpProbe(pub Arc<dyn Fetch>);

fn redact(key: &Secret, text: &str) -> String {
    text.replace(key.expose(), "[redacted]").chars().take(200).collect()
}

impl Realtime for HttpProbe {
    fn verify<'a>(&'a self, key: &'a Secret, model: &'a str) -> crate::BoxFuture<'a, Verdict> {
        Box::pin(async move {
            if model.parse::<LiveModel>().is_err() {
                return Verdict::Refused(format!("unsupported MOSS Live model: {model}"));
            }
            let moss = Moss { fetch: self.0.clone() };
            let stop = Stop::default();
            match v_core::task::timeout(Duration::from_secs(8), moss.check_key(key.expose(), &stop)).await {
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

/// Typed error returned by [`Transcriber::transcribe_wav`].
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum TranscribeError {
    #[error("unknown MOSS transcription model: {0}")]
    UnknownModel(String),
    #[error("{0}")]
    Upstream(String),
}

impl v_core::core::fault::Reportable for TranscribeError {
    fn error_class(&self) -> v_core::core::fault::ErrorClass {
        match self {
            Self::UnknownModel(_) => v_core::core::fault::ErrorClass::InvalidInput,
            Self::Upstream(_) => v_core::core::fault::ErrorClass::Unavailable,
        }
    }
}

/// One-shot speech-to-text provider used by `Voice::transcribe_wav` for batch ASR fallback.
pub trait Transcriber: Send + Sync {
    fn transcribe_wav<'a>(&'a self, key: &'a Secret, model: &'a str, wav: Vec<u8>) -> crate::BoxFuture<'a, Result<String, TranscribeError>>;
}

/// Transcribes a short WAV clip directly via [`Moss::transcribe_wav`] (`POST /audio/transcriptions`).
pub struct HttpTranscriber(pub Arc<dyn Fetch>);

impl Transcriber for HttpTranscriber {
    fn transcribe_wav<'a>(&'a self, key: &'a Secret, model: &'a str, wav: Vec<u8>) -> crate::BoxFuture<'a, Result<String, TranscribeError>> {
        Box::pin(async move {
            if !TRANSCRIPTION_MODELS.contains(&model) {
                return Err(TranscribeError::UnknownModel(model.to_string()));
            }
            let moss = Moss { fetch: self.0.clone() };
            moss.transcribe_wav(key.expose(), model, wav, &Stop::default())
                .await
                .map_err(|e| TranscribeError::Upstream(redact(key, &e.to_string())))
        })
    }
}

#[cfg(test)]
mod tests {
    use serde_json::{Value, json};
    use vibevalley_media::moss::{Effect, Session};

    use super::*;
    use crate::context::http::{FetchError, Request, Response};

    fn make_call(id: &str, name: &str, arguments: Value) -> ToolCall {
        ToolCall::new(id, name, arguments.to_string())
    }

    fn session_update_frame(setup: Setup, delegation: &str) -> Value {
        let (mut session, _) = Session::new(setup).unwrap();
        let attached = json!({
            "action": "session_attached",
            "data": { "session_id": "s1", "memory_scope": "session", "delegation": delegation }
        });
        let effects = session.on_text(&attached.to_string()).unwrap();
        let Some(frame) = effects.into_iter().find_map(|e| match e {
            Effect::Send(frame) => Some(frame),
            _ => None,
        }) else {
            panic!("expected session.update frame");
        };
        serde_json::from_str(&frame.to_json()).unwrap()
    }

    #[test]
    fn a_tool_call_is_validated_and_bounded() {
        let valid = make_call("c1", "whiteboard_add_sticky", json!({ "title": "风险项" }));
        assert!(validate_tool_call(&valid));

        for bad in [
            make_call("", "get_workspace_status", json!({})),
            make_call(&"x".repeat(257), "get_workspace_status", json!({})),
            make_call("c1", "  ", json!({})),
            ToolCall::new("c1", "whiteboard_add_sticky", "q".repeat(32_001)),
        ] {
            assert!(!validate_tool_call(&bad));
        }
    }

    #[test]
    fn setups_pass_session_limits_and_commentary_chunks_at_append_limit() {
        let specs = vec![
            VoiceToolSpec {
                spec: ToolSpec {
                    name: "get_workspace_status".into(),
                    description: "Read workspace status".into(),
                    parameters: json!({ "$schema": "https://json-schema.org/draft/2020-12/schema", "title": "Empty", "type": "object", "properties": {} }),
                },
                read_only: true,
            },
            VoiceToolSpec {
                spec: ToolSpec {
                    name: "whiteboard_snapshot".into(),
                    description: "Read whiteboard snapshot".into(),
                    parameters: json!({ "type": "object", "properties": {} }),
                },
                read_only: true,
            },
        ];
        let call = call_setup(LiveModel::Live, "你是助手。", "来啦", &specs, None);
        assert_eq!(call.url(), "wss://api.mosi.cn/v1/realtime?model=moss-live-1.0");
        let (_, attach_frame) = Session::new(call.clone()).unwrap();
        let attach_wire: Value = serde_json::from_str(&attach_frame.to_json()).unwrap();
        assert_eq!(attach_wire["delegation"]["type"], "client");

        let update = session_update_frame(call, "client");
        assert_eq!(update["session"]["persona"]["name"], "小谷");
        assert_eq!(update["session"]["persona"]["prompt"], "你是助手。");
        assert_eq!(update["session"]["tools"][0]["name"], "get_workspace_status");
        assert_eq!(update["session"]["tools"][0]["execution_mode"], "sync");
        assert!(update["session"]["tools"][0]["parameters"].get("$schema").is_none());
        assert_eq!(update["session"]["tools"][1]["name"], "whiteboard_snapshot");
        assert_eq!(update["session"]["tools"][1]["execution_mode"], "sync");

        let asr = asr_setup(LiveModel::Live);
        let asr_update = session_update_frame(asr, "none");
        assert_eq!(asr_update["session"]["tools"], json!([]));

        let chunks = commentary_chunks(&format!(" {} ", "字".repeat(4500)));
        let sizes: Vec<usize> = chunks.iter().map(|c| c.chars().count()).collect();
        assert_eq!(sizes, [2000, 2000, 500]);
    }

    #[tokio::test]
    async fn the_key_is_asked_over_https_without_opening_a_session() {
        let probe = |answer: Result<(u16, &'static str), FetchError>| async move {
            let answer = v_core::sync::Mutex::new(Some(answer));
            HttpProbe(Arc::new(move |r: Request| {
                assert_eq!(r.url, "https://api.mosi.cn/v1/audio/voices?limit=1");
                answer.lock().take().unwrap().map(|(status, body)| Response {
                    status,
                    headers: vec![("content-type".into(), "application/json".into())],
                    body: Box::new(std::io::Cursor::new(body.as_bytes().to_vec())),
                })
            }))
            .verify(&Secret::new("test-key"), "moss-live-1.0")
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
                .verify(&Secret::new("test-key"), "not-a-live-model")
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
            .transcribe_wav(&Secret::new("test-key"), "moss-transcribe-diarize-pro", wav)
            .await
            .unwrap();
        assert_eq!(text, "First synthetic speaker. Second synthetic speaker.");
    }
}
