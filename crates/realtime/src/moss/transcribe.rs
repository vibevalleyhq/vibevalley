//! Transcription, `POST /audio/transcriptions`: whole answers, streamed segments, or a task to poll.

use std::io::{Cursor, Read};

use serde::{Deserialize, Serialize};

use super::client::{Part, multipart};
use super::error::{Error, Limit};
use super::file::FILE_BYTES;
use super::model::TranscribeModel;
use super::speech::Usage;
use super::sse::{Fault, SseEvent};

pub const KEYTERMS_MAX: usize = 20;
pub const KEYTERM_CHARS: usize = 30;

/// Exactly one input per request; inline base64 is not accepted.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Source {
    File {
        bytes: Vec<u8>,
        filename: String,
    },
    /// From [`super::Moss::upload_async`] with purpose `audio`.
    FileId(String),
    /// Public HTTPS audio; MOSS refuses private and loopback hosts.
    Url(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Transcription {
    pub model: TranscribeModel,
    pub source: Source,
    /// Label speakers on each segment.
    pub diarize: bool,
    /// Words to favour, such as product names.
    pub keyterms: Vec<String>,
}

pub(crate) enum TranscribeMode<'a> {
    Whole,
    Stream,
    Task { webhook: Option<&'a str> },
}

#[derive(Serialize)]
struct JsonBody<'a> {
    model: TranscribeModel,
    #[serde(skip_serializing_if = "Option::is_none")]
    file_id: Option<&'a str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    url: Option<&'a str>,
    diarize: bool,
    #[serde(skip_serializing_if = "<[String]>::is_empty")]
    keyterms: &'a [String],
    response_format: &'static str,
    stream: bool,
    #[serde(rename = "async")]
    is_async: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    webhook_url: Option<&'a str>,
}

impl Transcription {
    pub fn new(model: TranscribeModel, source: Source) -> Self {
        Self {
            model,
            source,
            diarize: false,
            keyterms: Vec::new(),
        }
    }

    pub(crate) fn check(&self) -> Result<(), Limit> {
        Limit::count("keyterms", self.keyterms.len(), 0, KEYTERMS_MAX)?;
        for k in &self.keyterms {
            Limit::chars("keyterm", k, 1, KEYTERM_CHARS)?;
        }
        match &self.source {
            Source::File { bytes, filename } => {
                Limit::count("audio file bytes", bytes.len(), 1, FILE_BYTES)?;
                Limit::chars("audio file name", filename, 1, 256)
            }
            Source::FileId(id) => Limit::chars("file_id", id, 1, 256),
            Source::Url(url) if url.starts_with("https://") || url.starts_with("http://") => Limit::chars("audio url", url, 1, 8192),
            Source::Url(url) => Err(Limit::new("audio url", url, "an http(s) URL")),
        }
    }

    /// `diarized_json` answers with speaker segments, `verbose_json` is the documented stream format.
    fn response_format(&self, mode: &TranscribeMode) -> &'static str {
        match mode {
            TranscribeMode::Stream => "verbose_json",
            TranscribeMode::Whole | TranscribeMode::Task { .. } if self.diarize => "diarized_json",
            TranscribeMode::Whole | TranscribeMode::Task { .. } => "json",
        }
    }

    pub(crate) fn body(self, mode: &TranscribeMode) -> (String, Box<dyn Read + Send>) {
        let response_format = self.response_format(mode);
        let (stream, is_async, webhook) = match mode {
            TranscribeMode::Whole => (false, false, None),
            TranscribeMode::Stream => (true, false, None),
            TranscribeMode::Task { webhook } => (false, true, *webhook),
        };
        let (file_id, url) = match &self.source {
            Source::File { .. } => (None, None),
            Source::FileId(id) => (Some(id.as_str()), None),
            Source::Url(u) => (None, Some(u.as_str())),
        };
        if file_id.is_some() || url.is_some() {
            let body = JsonBody {
                model: self.model,
                file_id,
                url,
                diarize: self.diarize,
                keyterms: &self.keyterms,
                response_format,
                stream,
                is_async,
                webhook_url: webhook,
            };
            let bytes = serde_json::to_vec(&body).expect("transcription body serializes");
            return ("application/json".into(), Box::new(Cursor::new(bytes)));
        }
        let Source::File { bytes, filename } = self.source else {
            unreachable!("file_id and url returned above")
        };
        let mut parts = vec![
            Part::text("model", self.model.as_str()),
            Part::text("diarize", if self.diarize { "true" } else { "false" }),
            Part::text("response_format", response_format),
            Part::text("stream", if stream { "true" } else { "false" }),
            Part::text("async", if is_async { "true" } else { "false" }),
        ];
        if !self.keyterms.is_empty() {
            parts.push(Part::text("keyterms", serde_json::to_string(&self.keyterms).expect("strings serialize")));
        }
        if let Some(w) = webhook {
            parts.push(Part::text("webhook_url", w));
        }
        parts.push(Part::file("file", filename, Box::new(Cursor::new(bytes))));
        multipart(parts)
    }
}

#[derive(Debug, Clone, PartialEq, Deserialize)]
pub struct Segment {
    #[serde(default)]
    pub speaker: String,
    pub text: String,
    pub start: f64,
    pub end: f64,
}

#[derive(Debug, Clone, PartialEq, Deserialize)]
pub struct Transcript {
    pub text: String,
    /// Seconds of audio.
    #[serde(default)]
    pub duration: Option<f64>,
    #[serde(default)]
    pub segments: Vec<Segment>,
    #[serde(default)]
    pub usage: Option<Usage>,
}

impl Transcript {
    pub(crate) fn checked(self) -> Result<Self, Error> {
        if self.segments.iter().all(Segment::sane) {
            Ok(self)
        } else {
            Err(Error::decode("a transcript segment has a bad time range"))
        }
    }
}

impl Segment {
    fn sane(&self) -> bool {
        self.start.is_finite() && self.end.is_finite() && self.start >= 0.0 && self.end >= self.start
    }
}

#[derive(Debug, Clone, PartialEq)]
pub enum TranscriptChunk {
    Task {
        task_id: String,
    },
    /// Append in order.
    Delta(String),
    Segment {
        index: u32,
        segment: Segment,
    },
    Done {
        text: String,
        usage: Option<Usage>,
    },
}

impl TranscriptChunk {
    pub(crate) fn is_last(&self) -> bool {
        matches!(self, Self::Done { .. })
    }
}

#[derive(Deserialize)]
#[serde(tag = "type")]
enum TranscriptWire {
    #[serde(rename = "task.created")]
    Task { task_id: String },
    #[serde(rename = "transcript.text.delta")]
    Delta { delta: String },
    #[serde(rename = "transcript.segment.done")]
    Segment {
        content_index: u32,
        #[serde(flatten)]
        segment: Segment,
    },
    #[serde(rename = "transcript.text.done")]
    Done {
        text: String,
        #[serde(default)]
        usage: Option<Usage>,
    },
    #[serde(rename = "error")]
    Error(Fault),
    #[serde(other)]
    Other,
}

pub(crate) fn transcript_chunk(event: &SseEvent) -> Result<Option<TranscriptChunk>, Error> {
    let wire: TranscriptWire = serde_json::from_str(&event.data).map_err(|e| Error::decode(format!("transcription stream event: {e}")))?;
    Ok(match wire {
        TranscriptWire::Task { task_id } => Some(TranscriptChunk::Task { task_id }),
        TranscriptWire::Delta { delta } => Some(TranscriptChunk::Delta(delta)),
        TranscriptWire::Segment { content_index, segment } if segment.sane() => Some(TranscriptChunk::Segment { index: content_index, segment }),
        TranscriptWire::Segment { .. } => return Err(Error::decode("a transcript segment has a bad time range")),
        TranscriptWire::Done { text, usage } => Some(TranscriptChunk::Done { text, usage }),
        TranscriptWire::Error(fault) => return Err(fault.into_error()),
        TranscriptWire::Other => None,
    })
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;

    fn read(body: (String, Box<dyn Read + Send>)) -> (String, String) {
        let (kind, mut r) = body;
        let mut s = String::new();
        r.read_to_string(&mut s).unwrap();
        (kind, s)
    }

    #[test]
    fn a_hosted_source_goes_as_json_with_the_mode_format() {
        let mut t = Transcription::new(TranscribeModel::DiarizePro, Source::FileId("file-1".into()));
        t.diarize = true;
        t.keyterms = vec!["MOSS".into()];
        let (kind, body) = read(t.clone().body(&TranscribeMode::Whole));
        assert_eq!(kind, "application/json");
        assert_eq!(
            serde_json::from_str::<serde_json::Value>(&body).unwrap(),
            json!({ "model": "moss-transcribe-diarize-pro", "file_id": "file-1", "diarize": true, "keyterms": ["MOSS"],
                "response_format": "diarized_json", "stream": false, "async": false })
        );
        let (_, body) = read(t.body(&TranscribeMode::Stream));
        assert!(body.contains("\"verbose_json\"") && body.contains("\"stream\":true"));
    }

    #[test]
    fn an_inline_file_goes_as_multipart_with_keyterms_as_json() {
        let mut t = Transcription::new(
            TranscribeModel::DiarizePro,
            Source::File {
                bytes: b"RIFF".to_vec(),
                filename: "a.wav".into(),
            },
        );
        t.keyterms = vec!["SGLang".into()];
        let (kind, body) = read(t.body(&TranscribeMode::Task { webhook: None }));
        assert!(kind.starts_with("multipart/form-data; boundary="));
        assert!(body.contains("name=\"keyterms\"\r\n\r\n[\"SGLang\"]\r\n"));
        assert!(body.contains("name=\"async\"\r\n\r\ntrue\r\n"));
        assert!(body.contains("filename=\"a.wav\""));
    }

    #[test]
    fn keyterm_limits_and_sources_are_checked() {
        let mut t = Transcription::new(TranscribeModel::DiarizePro, Source::Url("ftp://x".into()));
        assert!(t.check().is_err());
        t.source = Source::Url("https://example.com/a.mp3".into());
        t.keyterms = vec!["k".into(); KEYTERMS_MAX + 1];
        assert!(t.check().is_err());
        t.keyterms = vec!["x".repeat(KEYTERM_CHARS + 1)];
        assert!(t.check().is_err());
        t.keyterms = vec!["MOSS".into()];
        assert!(t.check().is_ok());
    }

    #[test]
    fn stream_events_decode_into_chunks() {
        let ev = |data: serde_json::Value| SseEvent {
            event: None,
            data: data.to_string(),
        };
        let seg = transcript_chunk(&ev(
            json!({ "type": "transcript.segment.done", "content_index": 0, "speaker": "S01", "start": 0.0, "end": 1.2, "text": "你好" }),
        ))
        .unwrap()
        .unwrap();
        assert!(matches!(seg, TranscriptChunk::Segment { index: 0, segment } if segment.speaker == "S01"));
        assert!(
            transcript_chunk(&ev(
                json!({ "type": "transcript.segment.done", "content_index": 1, "start": 2.0, "end": 1.0, "text": "x" })
            ))
            .is_err()
        );
        assert_eq!(
            transcript_chunk(&ev(json!({ "type": "transcript.text.delta", "delta": "你" }))).unwrap(),
            Some(TranscriptChunk::Delta("你".into()))
        );
        assert!(
            transcript_chunk(&ev(json!({ "type": "transcript.text.done", "text": "你好" })))
                .unwrap()
                .unwrap()
                .is_last()
        );
    }
}
