//! Synthesis: one voice (`/audio/speech`), several speakers (`/audio/speech/speakers`), and voice design
//! (`/audio/voice/generations`), with the streaming chunks of flash synthesis.

use base64::Engine;
use serde::{Deserialize, Serialize};

use super::error::{Error, Limit};
use super::model::{DialogueModel, SpeechModel, VoiceDesignModel};
use super::sse::{Fault, SseEvent};

/// Our cap per request; MOSS bills per character and documents no maximum.
pub const INPUT_CHARS: usize = 10_000;
pub const SPEAKERS_MAX: usize = 100;
pub const LINES_MAX: usize = 1000;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum AudioFormat {
    Mp3,
    Wav,
    Pcm,
    Flac,
    Aac,
    Opus,
}

#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
pub struct Usage {
    #[serde(default)]
    pub input_characters: Option<u64>,
    #[serde(default)]
    pub prompt_tokens: Option<u64>,
    #[serde(default)]
    pub completion_tokens: Option<u64>,
    #[serde(default)]
    pub total_tokens: Option<u64>,
    #[serde(default)]
    pub input_audio_seconds: Option<f64>,
    #[serde(default)]
    pub seconds: Option<f64>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct Speech {
    pub model: SpeechModel,
    /// Flash models accept `[pause 0.1s]` … `[pause 10s]` markers.
    pub input: String,
    pub voice_id: String,
    /// English language name such as `Chinese`; `None` detects it.
    pub language: Option<String>,
    pub expected_duration_sec: Option<f64>,
    pub format: AudioFormat,
}

impl Speech {
    pub fn new(model: SpeechModel, input: impl Into<String>, voice_id: impl Into<String>) -> Self {
        Self {
            model,
            input: input.into(),
            voice_id: voice_id.into(),
            language: None,
            expected_duration_sec: None,
            format: AudioFormat::Mp3,
        }
    }

    pub(crate) fn check(&self, mode: &SpeechMode) -> Result<(), Limit> {
        Limit::chars("speech input", &self.input, 1, INPUT_CHARS)?;
        Limit::chars("voice_id", &self.voice_id, 1, 256)?;
        check_pauses(&self.input, self.model.is_flash())?;
        if let Some(d) = self.expected_duration_sec
            && !(d.is_finite() && d > 0.0)
        {
            return Err(Limit::new("expected_duration_sec", d, "a positive number"));
        }
        if matches!(mode, SpeechMode::Stream) {
            if !self.model.is_flash() {
                return Err(Limit::new("streaming model", self.model, "a flash model"));
            }
            if self.format != AudioFormat::Pcm {
                return Err(Limit::new("streaming format", format!("{:?}", self.format), "pcm"));
            }
        }
        Ok(())
    }

    pub(crate) fn body<'a>(&'a self, mode: &'a SpeechMode<'a>) -> SpeechBody<'a> {
        let (delivery, stream, is_async, webhook) = match mode {
            SpeechMode::Bytes => (Some(Delivery::Audio), false, false, None),
            SpeechMode::Url => (Some(Delivery::Url), false, false, None),
            SpeechMode::Task { webhook } => (Some(Delivery::Url), false, true, *webhook),
            SpeechMode::Stream => (None, true, false, None),
        };
        SpeechBody {
            model: self.model,
            input: &self.input,
            voice_id: &self.voice_id,
            language: self.language.as_deref(),
            expected_duration_sec: self.expected_duration_sec,
            response_format: self.format,
            delivery_method: delivery,
            stream,
            stream_format: stream.then_some("sse"),
            is_async,
            webhook_url: webhook,
        }
    }
}

/// `[pause Ns]` with 0.1 ≤ N ≤ 10, flash only.
fn check_pauses(input: &str, flash: bool) -> Result<(), Limit> {
    let mut rest = input;
    while let Some(at) = rest.find("[pause") {
        if !flash {
            return Err(Limit::new("pause markers", "present", "flash models only"));
        }
        let tail = &rest[at..];
        let end = tail.find(']').ok_or_else(|| Limit::new("pause marker", "unclosed", "[pause Ns]"))?;
        let seconds = tail[..end]
            .strip_prefix("[pause ")
            .and_then(|s| s.strip_suffix('s'))
            .and_then(|s| s.parse::<f64>().ok())
            .filter(|s| (0.1..=10.0).contains(s));
        if seconds.is_none() {
            return Err(Limit::new("pause marker", &tail[..=end], "[pause 0.1s] to [pause 10s]"));
        }
        rest = &tail[end + 1..];
    }
    Ok(())
}

pub(crate) enum SpeechMode<'a> {
    Bytes,
    Url,
    Task { webhook: Option<&'a str> },
    Stream,
}

/// How a non-streaming result comes back.
pub(crate) enum Deliver<'a> {
    Url,
    Task { webhook: Option<&'a str> },
}

impl Deliver<'_> {
    fn is_async(&self) -> bool {
        matches!(self, Self::Task { .. })
    }

    fn webhook(&self) -> Option<&str> {
        match self {
            Self::Url => None,
            Self::Task { webhook } => *webhook,
        }
    }
}

#[derive(Serialize)]
#[serde(rename_all = "lowercase")]
pub(crate) enum Delivery {
    Audio,
    Url,
}

#[derive(Serialize)]
pub(crate) struct SpeechBody<'a> {
    model: SpeechModel,
    input: &'a str,
    voice_id: &'a str,
    #[serde(skip_serializing_if = "Option::is_none")]
    language: Option<&'a str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    expected_duration_sec: Option<f64>,
    response_format: AudioFormat,
    #[serde(skip_serializing_if = "Option::is_none")]
    delivery_method: Option<Delivery>,
    stream: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    stream_format: Option<&'static str>,
    #[serde(rename = "async")]
    is_async: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    webhook_url: Option<&'a str>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Speaker {
    pub id: String,
    pub voice_id: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Line {
    /// A [`Speaker::id`].
    pub speaker: String,
    pub text: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Dialogue {
    pub model: DialogueModel,
    pub speakers: Vec<Speaker>,
    pub lines: Vec<Line>,
    pub format: AudioFormat,
}

impl Dialogue {
    pub(crate) fn check(&self) -> Result<(), Limit> {
        Limit::count("speakers", self.speakers.len(), 1, SPEAKERS_MAX)?;
        Limit::count("dialogue lines", self.lines.len(), 1, LINES_MAX)?;
        let mut ids = std::collections::HashSet::new();
        for s in &self.speakers {
            Limit::chars("speaker id", &s.id, 1, 256)?;
            Limit::chars("voice_id", &s.voice_id, 1, 256)?;
            if !ids.insert(s.id.as_str()) {
                return Err(Limit::new("speaker id", &s.id, "unique ids"));
            }
        }
        let mut total = 0;
        for l in &self.lines {
            if !ids.contains(l.speaker.as_str()) {
                return Err(Limit::new("line speaker", &l.speaker, "a declared speaker id"));
            }
            Limit::chars("dialogue line", &l.text, 1, INPUT_CHARS)?;
            total += l.text.chars().count();
        }
        Limit::count("dialogue characters", total, 1, INPUT_CHARS)
    }

    pub(crate) fn body<'a>(&'a self, deliver: &'a Deliver<'a>) -> DialogueBody<'a> {
        DialogueBody {
            model: self.model,
            speakers: &self.speakers,
            segments: &self.lines,
            response_format: self.format,
            delivery_method: Delivery::Url,
            is_async: deliver.is_async(),
            webhook_url: deliver.webhook(),
        }
    }
}

#[derive(Serialize)]
pub(crate) struct DialogueBody<'a> {
    model: DialogueModel,
    speakers: &'a [Speaker],
    segments: &'a [Line],
    response_format: AudioFormat,
    delivery_method: Delivery,
    #[serde(rename = "async")]
    is_async: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    webhook_url: Option<&'a str>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct VoiceDesign {
    pub model: VoiceDesignModel,
    /// Text the designed voice reads.
    pub input: String,
    /// Timbre, age, emotion and pace in words.
    pub instruction: String,
    pub format: AudioFormat,
    /// Also keep the voice; its id comes back as [`AudioUrl::voice_id`].
    pub create_voice: bool,
}

impl VoiceDesign {
    pub(crate) fn check(&self) -> Result<(), Limit> {
        Limit::chars("voice design input", &self.input, 1, INPUT_CHARS)?;
        Limit::chars("voice design instruction", &self.instruction, 1, INPUT_CHARS)
    }

    pub(crate) fn body<'a>(&'a self, deliver: &'a Deliver<'a>) -> VoiceDesignBody<'a> {
        VoiceDesignBody {
            model: self.model,
            input: &self.input,
            instruction: &self.instruction,
            response_format: self.format,
            delivery_method: Delivery::Url,
            create_voice: self.create_voice,
            is_async: deliver.is_async(),
            webhook_url: deliver.webhook(),
        }
    }
}

#[derive(Serialize)]
pub(crate) struct VoiceDesignBody<'a> {
    model: VoiceDesignModel,
    input: &'a str,
    instruction: &'a str,
    response_format: AudioFormat,
    delivery_method: Delivery,
    create_voice: bool,
    #[serde(rename = "async")]
    is_async: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    webhook_url: Option<&'a str>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AudioBytes {
    pub content_type: String,
    pub bytes: Vec<u8>,
}

/// Finished audio MOSS hosts at a short-lived HTTPS URL.
#[derive(Debug, Clone, PartialEq, Deserialize)]
pub struct AudioUrl {
    pub id: String,
    pub url: String,
    pub response_format: AudioFormat,
    pub content_type: String,
    #[serde(default)]
    pub usage: Option<Usage>,
    /// Voice design with `create_voice`.
    #[serde(default)]
    pub voice_id: Option<String>,
}

impl AudioUrl {
    pub(crate) fn checked(self) -> Result<Self, Error> {
        if self.url.starts_with("https://") && !self.id.is_empty() {
            Ok(self)
        } else {
            Err(Error::decode("audio result is missing its id or HTTPS url"))
        }
    }
}

#[derive(Debug, Clone, PartialEq)]
pub enum SpeechChunk {
    Task {
        task_id: String,
    },
    /// Sent once before audio: raw PCM parameters.
    Format {
        sample_rate: u32,
        channels: u16,
        bit_depth: u16,
    },
    Audio(Vec<u8>),
    Done {
        usage: Option<Usage>,
        audio_seconds: Option<f64>,
    },
}

impl SpeechChunk {
    pub(crate) fn is_last(&self) -> bool {
        matches!(self, Self::Done { .. })
    }
}

#[derive(Deserialize)]
#[serde(tag = "type")]
enum SpeechWire {
    #[serde(rename = "task.created")]
    Task { task_id: String },
    #[serde(rename = "speech.created")]
    Created { sample_rate: u32, channels: u16, bit_depth: u16 },
    #[serde(rename = "speech.audio.delta")]
    Delta { audio: String },
    #[serde(rename = "speech.audio.done")]
    Done {
        #[serde(default)]
        usage: Option<Usage>,
        #[serde(default)]
        meta_info: Option<Meta>,
    },
    #[serde(rename = "error")]
    Error(Fault),
    #[serde(other)]
    Other,
}

#[derive(Deserialize)]
struct Meta {
    #[serde(default)]
    performance: Option<Performance>,
}

#[derive(Deserialize)]
struct Performance {
    #[serde(default)]
    audio_duration_s: Option<f64>,
}

pub(crate) fn speech_chunk(event: &SseEvent) -> Result<Option<SpeechChunk>, Error> {
    let wire: SpeechWire = serde_json::from_str(&event.data).map_err(|e| Error::decode(format!("speech stream event: {e}")))?;
    Ok(match wire {
        SpeechWire::Task { task_id } => Some(SpeechChunk::Task { task_id }),
        SpeechWire::Created {
            sample_rate,
            channels,
            bit_depth,
        } => Some(SpeechChunk::Format {
            sample_rate,
            channels,
            bit_depth,
        }),
        SpeechWire::Delta { audio } => {
            let audio: String = audio.chars().filter(|c| !c.is_ascii_whitespace()).collect();
            let bytes = base64::engine::general_purpose::STANDARD
                .decode(audio)
                .map_err(|_| Error::decode("speech audio is not base64"))?;
            Some(SpeechChunk::Audio(bytes))
        }
        SpeechWire::Done { usage, meta_info } => Some(SpeechChunk::Done {
            usage,
            audio_seconds: meta_info.and_then(|m| m.performance).and_then(|p| p.audio_duration_s),
        }),
        SpeechWire::Error(fault) => return Err(fault.into_error()),
        SpeechWire::Other => None,
    })
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;

    #[test]
    fn each_delivery_mode_sends_its_own_fields() {
        let mut s = Speech::new(SpeechModel::Flash15, "你好[pause 0.5s]世界", "v1");
        let url = serde_json::to_value(s.body(&SpeechMode::Url)).unwrap();
        assert_eq!(
            url,
            json!({ "model": "moss-tts-1.5-flash", "input": "你好[pause 0.5s]世界", "voice_id": "v1", "response_format": "mp3",
                "delivery_method": "url", "stream": false, "async": false })
        );
        let task = serde_json::to_value(s.body(&SpeechMode::Task { webhook: Some("https://h") })).unwrap();
        assert_eq!((task["async"].clone(), task["webhook_url"].clone()), (json!(true), json!("https://h")));
        assert!(s.check(&SpeechMode::Stream).is_err());
        s.format = AudioFormat::Pcm;
        s.check(&SpeechMode::Stream).unwrap();
        let stream = serde_json::to_value(s.body(&SpeechMode::Stream)).unwrap();
        assert_eq!((stream["stream_format"].clone(), stream.get("delivery_method")), (json!("sse"), None));
    }

    #[test]
    fn pause_markers_are_flash_only_and_bounded() {
        assert!(check_pauses("a[pause 10s]b[pause 0.1s]", true).is_ok());
        assert!(check_pauses("a[pause 11s]", true).is_err());
        assert!(check_pauses("a[pause 1s", true).is_err());
        assert!(check_pauses("a[pause 1s]", false).is_err());
        assert!(Speech::new(SpeechModel::Pro10, "a[pause 1s]", "v").check(&SpeechMode::Url).is_err());
    }

    #[test]
    fn dialogue_lines_must_name_a_declared_speaker() {
        let mut d = Dialogue {
            model: DialogueModel::Ttsd10,
            speakers: vec![Speaker {
                id: "a".into(),
                voice_id: "v".into(),
            }],
            lines: vec![Line {
                speaker: "a".into(),
                text: "嗨".into(),
            }],
            format: AudioFormat::Wav,
        };
        d.check().unwrap();
        let body = serde_json::to_value(d.body(&Deliver::Task { webhook: None })).unwrap();
        assert_eq!(body["segments"], json!([{ "speaker": "a", "text": "嗨" }]));
        d.lines[0].speaker = "b".into();
        assert!(d.check().is_err());
    }

    #[test]
    fn stream_events_decode_into_chunks() {
        let ev = |data: serde_json::Value| SseEvent {
            event: None,
            data: data.to_string(),
        };
        assert_eq!(
            speech_chunk(&ev(
                json!({ "type": "speech.created", "format": "pcm", "sample_rate": 24000, "channels": 1, "bit_depth": 16 })
            ))
            .unwrap(),
            Some(SpeechChunk::Format {
                sample_rate: 24_000,
                channels: 1,
                bit_depth: 16
            })
        );
        assert_eq!(
            speech_chunk(&ev(json!({ "type": "speech.audio.delta", "audio": "AQI=" }))).unwrap(),
            Some(SpeechChunk::Audio(vec![1, 2]))
        );
        let done = speech_chunk(&ev(
            json!({ "type": "speech.audio.done", "usage": { "input_characters": 4 }, "meta_info": { "performance": { "audio_duration_s": 1.5 } } }),
        ))
        .unwrap()
        .unwrap();
        assert!(matches!(done, SpeechChunk::Done { audio_seconds: Some(s), .. } if s == 1.5));
        assert!(speech_chunk(&ev(json!({ "type": "error", "error": { "code": "voice_not_found", "message": "m" } }))).is_err());
        assert_eq!(speech_chunk(&ev(json!({ "type": "speech.heartbeat" }))).unwrap(), None);
    }
}
