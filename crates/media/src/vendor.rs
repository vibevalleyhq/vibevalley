//! Async MOSS vendor client routed through [`Fetch`], so tests answer offline
//! via [`crate::fake::moss::network`] while production uses no-redirect `v_net::http`.

use std::io::Read;
use std::sync::Arc;
use std::time::{Duration, Instant};

use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use vibevalley_protocol::{
    JsNumber, MediaAudioSegment, MediaAudioUsage, MediaAudioVoice, MediaImageFormat, MediaImageRequest, MediaImageUsage, MediaInputKind,
    MediaSpeakersRequestSegments, MediaSpeakersRequestSpeakers, MediaUnderstandingResult, MediaUnderstandingResultIncompleteReason,
    MediaUnderstandingResultUsage, MediaUnderstandingStatus,
};

use super::Stop;
use v_core::task::try_blocking;
use v_net::http::{SseDecoder, SseError};
use v_net::net::outbound::{Fetch, FetchError, ReadError, Request, Response, read_max_until};
use vibevalley_protocol::{IMAGE_MODELS, MOSS, SPEAKERS_MODELS, SPEECH_MODELS, TRANSCRIPTION_MODELS, UNDERSTANDING_MODELS, VOICE_DESIGN_MODELS};

/// What failed on a vendor call, and whether the call may have taken effect.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Reason {
    Credentials,
    InvalidInput,
    Network,
    Timeout,
    HttpStatus,
    InvalidResponse,
    TooLarge,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Outcome {
    NotSubmitted,
    Rejected,
    Unknown,
}

#[derive(Debug, Clone)]
pub struct VendorError {
    pub reason: Reason,
    pub outcome: Outcome,
    pub status: Option<u16>,
    pub code: Option<String>,
    pub message: Option<String>,
}

impl VendorError {
    pub fn new(reason: Reason, outcome: Outcome) -> VendorError {
        VendorError {
            reason,
            outcome,
            status: None,
            code: None,
            message: None,
        }
    }

    /// Nothing sent counts as refused rather than unknown.
    pub fn unknown(&self) -> bool {
        self.outcome == Outcome::Unknown
    }

    /// Network, timeout, 429, and 5xx are retryable.
    pub fn retryable(&self) -> bool {
        matches!(self.reason, Reason::Network | Reason::Timeout) || (self.reason == Reason::HttpStatus && self.status.is_some_and(|s| s == 429 || s >= 500))
    }
}

impl std::fmt::Display for VendorError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "vendor {:?} ({:?})", self.reason, self.outcome)?;
        if let Some(status) = self.status {
            write!(f, " HTTP {status}")?;
        }
        if let Some(code) = &self.code {
            write!(f, " [{code}]")?;
        }
        if let Some(message) = &self.message {
            write!(f, ": {message}")?;
        }
        Ok(())
    }
}

impl std::error::Error for VendorError {}

impl v_core::core::fault::Reportable for VendorError {
    fn error_class(&self) -> v_core::core::fault::ErrorClass {
        use v_core::core::fault::ErrorClass;
        match self.reason {
            Reason::Credentials => ErrorClass::Unauthorized,
            Reason::InvalidInput | Reason::TooLarge => ErrorClass::InvalidInput,
            Reason::Network | Reason::Timeout => ErrorClass::Unavailable,
            Reason::HttpStatus => self.status.map_or(ErrorClass::Internal, ErrorClass::from_http_status),
            Reason::InvalidResponse => ErrorClass::Internal,
        }
    }
}

fn invalid_input() -> VendorError {
    VendorError::new(Reason::InvalidInput, Outcome::NotSubmitted)
}

fn invalid_response() -> VendorError {
    VendorError::new(Reason::InvalidResponse, Outcome::Unknown)
}

const REJECTED: [u16; 6] = [400, 401, 403, 413, 422, 429];

fn classify_http_status(status: u16, raw: &[u8], rejected_not_found_codes: &[&str], include_code: bool) -> VendorError {
    let parsed = if include_code || (status == 404 && !rejected_not_found_codes.is_empty()) {
        serde_json::from_slice::<WireErrorBody>(raw).ok().and_then(|e| e.error)
    } else {
        None
    };
    let parsed_code = parsed.as_ref().and_then(|e| e.code.clone());
    let parsed_message = parsed.and_then(|e| e.message);
    let missing = status == 404 && parsed_code.as_deref().is_some_and(|c| rejected_not_found_codes.contains(&c));
    let outcome = if REJECTED.contains(&status) || missing {
        Outcome::Rejected
    } else {
        Outcome::Unknown
    };
    VendorError {
        reason: Reason::HttpStatus,
        outcome,
        status: Some(status),
        code: if include_code { parsed_code } else { None },
        message: if include_code { parsed_message } else { None },
    }
}

fn bad_key(key: &str) -> bool {
    key.trim().is_empty() || key.chars().any(char::is_whitespace)
}

/// Account credentials held in memory for a media job.
#[derive(Clone)]
pub struct Account {
    pub connection: String,
    pub revision: i64,
    pub model: String,
    pub fingerprint: String,
    pub key: String,
}

impl std::fmt::Debug for Account {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Account")
            .field("connection", &self.connection)
            .field("revision", &self.revision)
            .field("model", &self.model)
            .field("fingerprint", &self.fingerprint)
            .field("key", &"[REDACTED]")
            .finish()
    }
}

pub fn fingerprint(key: &str) -> String {
    v_core::crypt::sha256_hex(key.as_bytes())
}

/// Reads a response body up to `max` bytes, aborting if `stop` fires.
pub fn read_max(body: &mut dyn Read, max: usize, stop: Option<&Stop>) -> Result<Vec<u8>, VendorError> {
    read_max_until(body, max, || stop.is_some_and(Stop::aborted)).map_err(|e| match e {
        ReadError::TooLarge => VendorError::new(Reason::TooLarge, Outcome::Unknown),
        ReadError::Aborted | ReadError::Io => VendorError::new(Reason::Network, Outcome::Unknown),
    })
}

async fn read_body(mut body: Box<dyn Read + Send>, max: usize, stop: Option<Stop>) -> Result<Vec<u8>, VendorError> {
    try_blocking(
        move || read_max(&mut *body, max, stop.as_ref()),
        || VendorError::new(Reason::Network, Outcome::Unknown),
    )
    .await
}

fn code_points(s: &str, min: usize, max: usize) -> bool {
    let n = s.chars().count();
    n >= min && n <= max
}

fn text_ok(s: &str, max: usize) -> bool {
    code_points(s, 1, max) && s.chars().any(|c| !c.is_whitespace())
}

pub fn audio_id(s: &str) -> bool {
    (1..=256).contains(&s.len()) && s.chars().all(|c| c.is_ascii_alphanumeric() || c == '_' || c == '-')
}

fn https_url(s: &str, max: usize) -> bool {
    s.len() <= max && url::Url::parse(s).is_ok_and(|u| u.scheme() == "https")
}

pub fn audio_mimes(format: &str) -> &'static [&'static str] {
    match format {
        "mp3" => &["audio/mpeg", "audio/mp3"],
        "wav" => &["audio/wav", "audio/x-wav", "audio/wave"],
        "pcm" => &["audio/pcm", "audio/l16", "application/octet-stream"],
        "flac" => &["audio/flac", "audio/x-flac"],
        "aac" => &["audio/aac", "audio/aacp"],
        "opus" => &["audio/opus", "audio/ogg", "application/ogg"],
        _ => &[],
    }
}

const FORMATS: [&str; 6] = ["mp3", "wav", "pcm", "flac", "aac", "opus"];

#[derive(Deserialize)]
struct WireErrorBody {
    error: Option<WireErrorDetail>,
}

#[derive(Deserialize)]
struct WireErrorDetail {
    code: Option<String>,
    message: Option<String>,
}

#[derive(Deserialize)]
struct WireSyncTranscription {
    text: String,
}

#[derive(Deserialize)]
struct WireAudioUsage {
    input_characters: Option<serde_json::Number>,
    prompt_tokens: Option<serde_json::Number>,
    completion_tokens: Option<serde_json::Number>,
    total_tokens: Option<serde_json::Number>,
    input_audio_seconds: Option<serde_json::Number>,
}

fn int_usage(n: Option<serde_json::Number>) -> Option<Option<i64>> {
    match n {
        None => Some(None),
        Some(n) => n.as_i64().filter(|&v| v >= 0).map(Some),
    }
}

fn usage_of(u: WireAudioUsage) -> Option<MediaAudioUsage> {
    let input_audio_seconds = match u.input_audio_seconds {
        None => None,
        Some(n) => Some(JsNumber(n.as_f64().filter(|f| f.is_finite() && *f >= 0.0)?)),
    };
    Some(MediaAudioUsage {
        input_characters: int_usage(u.input_characters)?,
        prompt_tokens: int_usage(u.prompt_tokens)?,
        completion_tokens: int_usage(u.completion_tokens)?,
        total_tokens: int_usage(u.total_tokens)?,
        input_audio_seconds,
    })
}

#[derive(Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct LayoutPrompt {
    summary: LayoutSummary,
    items: Vec<LayoutItem>,
    bbox_format: String,
    bbox_coord_space: String,
}

#[derive(Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct LayoutSummary {
    caption: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    meta: Option<Vec<String>>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    canvas: Option<String>,
}

#[derive(Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct LayoutItem {
    label: String,
    caption: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    text: Option<String>,
    bbox: [f64; 4],
}

#[derive(Deserialize)]
struct WireImageResponse {
    created: Option<i64>,
    data: Vec<WireImageItem>,
    usage: WireImageUsage,
}

#[derive(Deserialize)]
struct WireImageItem {
    url: String,
}

#[derive(Deserialize)]
struct WireImageUsage {
    generated_images: i64,
    output_width: i64,
    output_height: i64,
}

#[derive(Deserialize)]
struct WireSpeechResponse {
    object: String,
    status: String,
    id: String,
    url: String,
    response_format: String,
    content_type: String,
    usage: Option<WireAudioUsage>,
}

#[derive(Deserialize)]
struct WireTaskSubmitted {
    task_id: String,
}

#[derive(Deserialize)]
struct WireSegment {
    speaker: String,
    text: String,
    start: f64,
    end: f64,
}

#[derive(Deserialize)]
struct WireAudioTaskResponse {
    object: String,
    id: String,
    status: String,
    created_at: i64,
    updated_at: i64,
    url: Option<String>,
    response_format: Option<String>,
    content_type: Option<String>,
    text: Option<String>,
    segments: Option<Vec<WireSegment>>,
    usage: Option<WireAudioUsage>,
}

#[derive(Deserialize)]
struct WireSpeechMeta {
    performance: Option<WireSpeechPerformance>,
}

#[derive(Deserialize)]
struct WireSpeechPerformance {
    audio_duration_s: Option<f64>,
}

#[derive(Deserialize)]
#[serde(tag = "type")]
enum WireSpeechSseEvent {
    #[serde(rename = "task.created")]
    TaskCreated { task_id: String },
    #[serde(rename = "speech.created")]
    SpeechCreated {
        format: String,
        sample_rate: i64,
        channels: i64,
        bit_depth: i64,
    },
    #[serde(rename = "speech.audio.delta")]
    AudioDelta { audio: String },
    #[serde(rename = "speech.audio.done")]
    AudioDone {
        usage: Option<WireAudioUsage>,
        meta_info: Option<WireSpeechMeta>,
    },
}

trait SseWireEvent: DeserializeOwned {
    fn event_type(&self) -> &'static str;
}

impl SseWireEvent for WireSpeechSseEvent {
    fn event_type(&self) -> &'static str {
        match self {
            WireSpeechSseEvent::TaskCreated { .. } => "task.created",
            WireSpeechSseEvent::SpeechCreated { .. } => "speech.created",
            WireSpeechSseEvent::AudioDelta { .. } => "speech.audio.delta",
            WireSpeechSseEvent::AudioDone { .. } => "speech.audio.done",
        }
    }
}

#[derive(Deserialize)]
#[serde(tag = "type")]
enum WireTranscriptionSseEvent {
    #[serde(rename = "task.created")]
    TaskCreated { task_id: String },
    #[serde(rename = "transcript.text.delta")]
    TextDelta { delta: String },
    #[serde(rename = "transcript.segment.done")]
    SegmentDone {
        content_index: i64,
        speaker: String,
        text: String,
        start: f64,
        end: f64,
        session_usage: Option<WireAudioUsage>,
    },
    #[serde(rename = "transcript.text.done")]
    TextDone { text: String, usage: Option<WireAudioUsage> },
}

impl SseWireEvent for WireTranscriptionSseEvent {
    fn event_type(&self) -> &'static str {
        match self {
            WireTranscriptionSseEvent::TaskCreated { .. } => "task.created",
            WireTranscriptionSseEvent::TextDelta { .. } => "transcript.text.delta",
            WireTranscriptionSseEvent::SegmentDone { .. } => "transcript.segment.done",
            WireTranscriptionSseEvent::TextDone { .. } => "transcript.text.done",
        }
    }
}

#[derive(Deserialize)]
struct WireUnderstandingResponse {
    model: String,
    status: String,
    incomplete_details: Option<WireIncompleteDetails>,
    output: Vec<WireUnderstandingOutput>,
    usage: WireUnderstandingUsage,
}

#[derive(Deserialize)]
struct WireIncompleteDetails {
    reason: Option<String>,
}

#[derive(Deserialize)]
struct WireUnderstandingOutput {
    content: Vec<WireUnderstandingPart>,
}

#[derive(Deserialize)]
struct WireUnderstandingPart {
    #[serde(rename = "type")]
    kind: String,
    text: Option<String>,
}

#[derive(Deserialize)]
struct WireUnderstandingUsage {
    input_tokens: i64,
    output_tokens: i64,
    total_tokens: i64,
}

#[derive(Deserialize)]
struct WireUploadedFile {
    id: String,
    object: String,
    bytes: i64,
    purpose: String,
    status: Option<String>,
}

#[derive(Deserialize)]
struct WireDeletedFile {
    id: String,
    deleted: bool,
}

#[derive(Deserialize)]
struct WireClonedVoice {
    id: String,
    name: String,
    created_at: i64,
}

/// Generated audio metadata returned by MOSS before local download.
#[derive(Debug, Clone)]
pub struct Generated {
    pub url: String,
    pub format: String,
    pub content_type: String,
    pub usage: Option<MediaAudioUsage>,
}

/// Kind of asynchronous vendor audio task.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TaskKind {
    Speech,
    VoiceGeneration,
    Transcription,
}

/// Polled status of a vendor audio task.
#[derive(Debug, Clone)]
pub enum Task {
    Waiting,
    Failed,
    Audio(TaskKind, Generated),
    Transcription {
        text: String,
        segments: Vec<MediaAudioSegment>,
        usage: Option<MediaAudioUsage>,
    },
}

/// Vendor acceptance state for an uploaded file.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Uploaded {
    Ready,
    Rejected,
    Unknown,
}

fn segment_of(speaker: String, text: String, start: f64, end: f64) -> Option<MediaAudioSegment> {
    if !code_points(&speaker, 1, 256) || !start.is_finite() || !end.is_finite() || start < 0.0 || end < start {
        return None;
    }
    Some(MediaAudioSegment {
        speaker,
        text,
        start: JsNumber(start),
        end: JsNumber(end),
    })
}

#[derive(Debug, Clone)]
pub enum SpeechEvent {
    TaskCreated(String),
    Created { sample_rate: i64, channels: i64, bit_depth: i64 },
    Delta(Vec<u8>),
    Done { usage: Option<MediaAudioUsage>, duration: Option<f64> },
}

#[derive(Debug, Clone)]
pub enum TranscriptionEvent {
    TaskCreated(String),
    Delta(String),
    Segment {
        index: i64,
        segment: MediaAudioSegment,
        usage: Option<MediaAudioUsage>,
    },
    Done {
        text: String,
        usage: Option<MediaAudioUsage>,
    },
}

/// MOSS vendor adapter routed through [`Fetch`].
#[derive(Debug, Clone)]
pub struct MossBody(Value);

#[derive(Clone)]
pub struct Moss {
    pub fetch: Arc<dyn Fetch>,
}

fn json_body(v: &MossBody) -> Option<(String, Box<dyn Read + Send>)> {
    Some(("application/json".into(), Box::new(std::io::Cursor::new(v.0.to_string().into_bytes()))))
}

/// One multipart form field or file part.
pub struct Part {
    pub name: String,
    pub filename: Option<String>,
    pub kind: String,
    pub bytes: Box<dyn Read + Send>,
}

fn sanitize_multipart_header_value(raw: &str) -> String {
    raw.chars().filter(|c| !matches!(c, '"' | '\r' | '\n' | '\0')).collect()
}

fn multipart(parts: Vec<Part>) -> (String, Box<dyn Read + Send>) {
    let boundary = format!("vibevalley-{}", uuid::Uuid::new_v4().simple());
    let mut body: Box<dyn Read + Send> = Box::new(std::io::empty());
    for p in parts {
        let name = sanitize_multipart_header_value(&p.name);
        let mut head = format!("--{boundary}\r\ncontent-disposition: form-data; name=\"{name}\"");
        if let Some(f) = &p.filename {
            let filename = sanitize_multipart_header_value(f);
            let kind = sanitize_multipart_header_value(&p.kind);
            head.push_str(&format!("; filename=\"{filename}\"\r\ncontent-type: {kind}"));
        }
        head.push_str("\r\n\r\n");
        body = Box::new(body.chain(std::io::Cursor::new(head.into_bytes())).chain(p.bytes).chain(&b"\r\n"[..]));
    }
    body = Box::new(body.chain(std::io::Cursor::new(format!("--{boundary}--\r\n").into_bytes())));
    (format!("multipart/form-data; boundary={boundary}"), body)
}

fn validate_image_prompt(r: &MediaImageRequest) -> Result<String, VendorError> {
    if r.id.is_empty()
        || r.id.len() > 80
        || !r.id.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_' || b == b'-')
        || !text_ok(&r.prompt, 4000)
        || !(256..=2048).contains(&r.width)
        || !(256..=2048).contains(&r.height)
        || r.width % 16 != 0
        || r.height % 16 != 0
        || r.width * r.height > 2_097_152
        || r.steps.is_some_and(|s| !(1..=100).contains(&s))
        || r.guidance.is_some_and(|g| !g.0.is_finite() || !(0.0..=10.0).contains(&g.0))
        || r.negative_prompt.as_ref().is_some_and(|s| s.chars().count() > 4000)
    {
        return Err(invalid_input());
    }
    if r.format != MediaImageFormat::Layout {
        return Ok(r.prompt.clone());
    }
    let layout: LayoutPrompt = serde_json::from_str(&r.prompt).map_err(|_| invalid_input())?;
    if !text_ok(&layout.summary.caption, 4000)
        || layout.summary.canvas.as_ref().is_some_and(String::is_empty)
        || layout.summary.meta.as_ref().is_some_and(|m| m.iter().any(String::is_empty))
        || layout.bbox_format != "yxyx"
        || layout.bbox_coord_space != "abs_centralized"
        || layout.items.is_empty()
        || layout.items.len() > 100
    {
        return Err(invalid_input());
    }
    let (h, w) = (r.height as f64 / 2.0, r.width as f64 / 2.0);
    for item in &layout.items {
        let b = item.bbox;
        if item.label.is_empty()
            || !text_ok(&item.caption, 4000)
            || !b.iter().all(|v| v.is_finite())
            || b[0] >= b[2]
            || b[1] >= b[3]
            || b[0] < -h
            || b[2] > h
            || b[1] < -w
            || b[3] > w
        {
            return Err(invalid_input());
        }
    }
    let serialized = serde_json::to_string(&layout).map_err(|_| invalid_input())?;
    if serialized.chars().count() > 4000 {
        return Err(invalid_input());
    }
    Ok(serialized)
}

struct VendorCall<'a> {
    key: &'a str,
    method: &'static str,
    path: &'a str,
    body: Option<(String, Box<dyn Read + Send>)>,
    timeout: Duration,
    audio: bool,
    stop: Option<&'a Stop>,
}

struct SseStreamSpec<'a> {
    key: &'a str,
    path: &'a str,
    body: &'a MossBody,
    timeout: Duration,
    max_event_bytes: usize,
    max_wire_bytes: usize,
    rejected_not_found_codes: &'static [&'static str],
    stop: &'a Stop,
}

impl Moss {
    async fn send(&self, req: VendorCall<'_>, accept: &str) -> Result<Response, VendorError> {
        if bad_key(req.key) {
            return Err(VendorError::new(Reason::Credentials, Outcome::NotSubmitted));
        }
        let headers = vec![("authorization".into(), format!("Bearer {}", req.key)), ("accept".into(), accept.into())];
        let request = Request {
            method: req.method,
            url: format!("{MOSS}{}", req.path),
            headers,
            body: req.body,
            timeout: req.timeout,
        };
        let cancel = req.stop.map(Stop::token).unwrap_or_default();
        self.fetch.clone().fetch(request, cancel).await.map_err(|e| match e {
            FetchError::Timeout => VendorError::new(Reason::Timeout, Outcome::Unknown),
            FetchError::Network(why) => VendorError {
                message: Some(why),
                ..VendorError::new(Reason::Network, Outcome::Unknown)
            },
        })
    }

    async fn call<T: DeserializeOwned>(&self, req: VendorCall<'_>) -> Result<T, VendorError> {
        let audio = req.audio;
        let stop = req.stop.cloned();
        let r = self.send(req, "application/json").await?;
        let raw = read_body(r.body, 1 << 20, stop).await?;
        if !(200..300).contains(&r.status) {
            let not_found_codes: &[&str] = if audio { &["voice_not_found", "task_not_found"] } else { &[] };
            return Err(classify_http_status(r.status, &raw, not_found_codes, true));
        }
        serde_json::from_slice(&raw).map_err(|_| invalid_response())
    }

    async fn stream_sse<W, E, F>(&self, spec: SseStreamSpec<'_>, tx: tokio::sync::mpsc::Sender<E>, mut map_event: F) -> Result<(), StreamError>
    where
        W: SseWireEvent,
        E: Send + 'static,
        F: FnMut(W) -> Result<(E, bool), StreamError> + Send + 'static,
    {
        let started = Instant::now();
        let r = self
            .send(
                VendorCall {
                    key: spec.key,
                    method: "POST",
                    path: spec.path,
                    body: json_body(spec.body),
                    timeout: spec.timeout,
                    audio: true,
                    stop: Some(spec.stop),
                },
                "text/event-stream",
            )
            .await?;
        let status = r.status;
        let media_type = r.media_type();
        if !(200..300).contains(&status) {
            let raw = read_body(r.body, 1 << 20, Some(spec.stop.clone())).await?;
            return Err(StreamError::Vendor(classify_http_status(status, &raw, spec.rejected_not_found_codes, false)));
        }
        if media_type != "text/event-stream" {
            return Err(StreamError::Vendor(invalid_response()));
        }
        let mut body_reader = r.body;
        let stop_read = spec.stop.clone();
        let timeout = spec.timeout;
        let max_event_bytes = spec.max_event_bytes;
        let max_wire_bytes = spec.max_wire_bytes;
        try_blocking(
            move || {
                let mut decoder = SseDecoder::with_max_line_bytes(max_event_bytes);
                let mut buf = [0u8; 16384];
                let mut total = 0usize;
                let mut count = 0usize;
                let mut done = false;
                let too_large = || StreamError::Vendor(VendorError::new(Reason::TooLarge, Outcome::Unknown));
                let bad = || StreamError::Vendor(invalid_response());
                loop {
                    if stop_read.aborted() {
                        return Err(StreamError::Stopped);
                    }
                    if started.elapsed() > timeout {
                        return Err(StreamError::Vendor(VendorError::new(Reason::Timeout, Outcome::Unknown)));
                    }
                    let n = body_reader
                        .read(&mut buf)
                        .map_err(|_| StreamError::Vendor(VendorError::new(Reason::Network, Outcome::Unknown)))?;
                    if n == 0 {
                        break;
                    }
                    total += n;
                    if total > max_wire_bytes {
                        return Err(too_large());
                    }
                    let events = decoder.push_chunk(&buf[..n]).map_err(|e| match e {
                        SseError::LineTooLarge { .. } => too_large(),
                    })?;
                    for ev in events {
                        if ev.retry.is_some() {
                            return Err(bad());
                        }
                        if ev.data.is_empty() && ev.event.is_none() {
                            continue;
                        }
                        if ev.data.len() > max_event_bytes {
                            return Err(too_large());
                        }
                        count += 1;
                        if count > 100_000 {
                            return Err(too_large());
                        }
                        let parsed: W = serde_json::from_str(&ev.data).map_err(|_| bad())?;
                        let name = ev.event.as_deref().unwrap_or("message");
                        if name != "message" && name != parsed.event_type() {
                            return Err(bad());
                        }
                        let (next, is_done) = map_event(parsed)?;
                        tx.blocking_send(next).map_err(|_| StreamError::Mine("stopped".into()))?;
                        if is_done {
                            done = true;
                            break;
                        }
                    }
                    if done {
                        break;
                    }
                }
                if done { Ok(()) } else { Err(bad()) }
            },
            || StreamError::Mine("join error".into()),
        )
        .await
    }

    /// Validates all image request refinements omitted by protocol generation.
    pub fn validate_image_request(r: &MediaImageRequest) -> Result<(), VendorError> {
        validate_image_prompt(r).map(|_| ())
    }

    pub fn prepare_image(model: &str, r: &MediaImageRequest) -> Result<MossBody, VendorError> {
        if !IMAGE_MODELS.contains(&model) {
            return Err(invalid_input());
        }
        let prompt = validate_image_prompt(r)?;
        let mut body = json!({
            "model": model,
            "prompt": prompt,
            "size": format!("{}x{}", r.width, r.height),
            "n": 1,
            "response_format": "url",
            "prompt_enhance": r.enhance,
            "output_watermark": { "enabled": r.watermark },
        });
        if let Some(seed) = r.seed {
            body["seed"] = json!(seed);
        }
        if let Some(steps) = r.steps {
            body["num_inference_steps"] = json!(steps);
        }
        if let Some(guidance) = r.guidance {
            body["guidance_scale"] = json!(guidance.0);
        }
        if let Some(neg) = &r.negative_prompt {
            body["negative_prompt"] = json!(neg);
        }
        Ok(MossBody(body))
    }

    pub async fn image(&self, key: &str, body: &MossBody, width: i64, height: i64, stop: &Stop) -> Result<(String, MediaImageUsage), VendorError> {
        let r: WireImageResponse = self
            .call(VendorCall {
                key,
                method: "POST",
                path: "/images/generations",
                body: json_body(body),
                timeout: Duration::from_secs(900),
                audio: false,
                stop: Some(stop),
            })
            .await?;
        if r.created.is_none() || r.data.len() != 1 || r.usage.generated_images != 1 || r.usage.output_width != width || r.usage.output_height != height {
            return Err(invalid_response());
        }
        let url = &r.data[0].url;
        if !https_url(url, 8192) {
            return Err(invalid_response());
        }
        Ok((url.clone(), MediaImageUsage { images: 1, width, height }))
    }

    pub fn prepare_speech(model: &str, text: &str, voice: &str, format: &str) -> Result<MossBody, VendorError> {
        let flash = is_flash_speech_model(model);
        let pauses_ok = if !flash {
            !text.contains("[pause")
        } else {
            static PAUSE_ANY: std::sync::LazyLock<regex::Regex> = std::sync::LazyLock::new(|| regex::Regex::new(r"\[pause[^\]]*\]").expect("regex"));
            static PAUSE_GOOD: std::sync::LazyLock<regex::Regex> =
                std::sync::LazyLock::new(|| regex::Regex::new(r"^\[pause (?:0\.[1-9]\d*|[1-9](?:\.\d+)?|10(?:\.0+)?)s\]$").expect("regex"));
            PAUSE_ANY.find_iter(text).all(|m| PAUSE_GOOD.is_match(m.as_str()))
        };
        if !SPEECH_MODELS.contains(&model) || !text_ok(text, 10000) || !audio_id(voice) || !FORMATS.contains(&format) || !pauses_ok {
            return Err(invalid_input());
        }
        Ok(MossBody(
            json!({ "model": model, "input": text, "voice_id": voice, "response_format": format, "delivery_method": "url", "stream": false }),
        ))
    }

    fn audio_result(url: String, format: String, content_type: String, usage: Option<WireAudioUsage>) -> Option<Generated> {
        if !https_url(&url, 8192) || !FORMATS.contains(&format.as_str()) || !code_points(&content_type, 1, 256) {
            return None;
        }
        let bare = content_type.split(';').next().unwrap_or("").trim().to_lowercase();
        if !audio_mimes(&format).contains(&bare.as_str()) {
            return None;
        }
        let usage = match usage {
            None => None,
            Some(u) => Some(usage_of(u)?),
        };
        Some(Generated {
            url,
            format,
            content_type,
            usage,
        })
    }

    pub async fn speech_generate(&self, key: &str, body: &MossBody, stop: &Stop) -> Result<Generated, VendorError> {
        let mut b = body.clone();
        b.0["async"] = json!(false);
        let r: WireSpeechResponse = self
            .call(VendorCall {
                key,
                method: "POST",
                path: "/audio/speech",
                body: json_body(&b),
                timeout: Duration::from_secs(300),
                audio: true,
                stop: Some(stop),
            })
            .await?;
        if r.object != "audio.speech" || r.status != "SUCCESS" || !audio_id(&r.id) {
            return Err(invalid_response());
        }
        Self::audio_result(r.url, r.response_format, r.content_type, r.usage).ok_or_else(invalid_response)
    }

    pub async fn submit(&self, key: &str, path: &str, body: &MossBody, stop: &Stop) -> Result<String, VendorError> {
        let r: WireTaskSubmitted = self
            .call(VendorCall {
                key,
                method: "POST",
                path,
                body: json_body(body),
                timeout: Duration::from_secs(300),
                audio: true,
                stop: Some(stop),
            })
            .await?;
        if audio_id(&r.task_id) { Ok(r.task_id) } else { Err(invalid_response()) }
    }

    pub async fn speech_task(&self, key: &str, body: &MossBody, stop: &Stop) -> Result<String, VendorError> {
        let mut b = body.clone();
        b.0["async"] = json!(true);
        self.submit(key, "/audio/speech", &b, stop).await
    }

    pub async fn task(&self, key: &str, id: &str, stop: &Stop) -> Result<Task, VendorError> {
        if !audio_id(id) {
            return Err(invalid_input());
        }
        let path = format!("/audio/tasks/{id}");
        let r: WireAudioTaskResponse = self
            .call(VendorCall {
                key,
                method: "GET",
                path: &path,
                body: None,
                timeout: Duration::from_secs(30),
                audio: true,
                stop: Some(stop),
            })
            .await?;
        let kind = match r.object.as_str() {
            "audio.speech" => TaskKind::Speech,
            "audio.voice_generation" => TaskKind::VoiceGeneration,
            "audio.transcription" => TaskKind::Transcription,
            _ => return Err(invalid_response()),
        };
        if r.id != id || r.updated_at < r.created_at {
            return Err(invalid_response());
        }
        match r.status.as_str() {
            "PENDING" | "PROCESSING" => Ok(Task::Waiting),
            "FAILED" => Ok(Task::Failed),
            "SUCCESS" if kind == TaskKind::Transcription => {
                let text = r.text.ok_or_else(invalid_response)?;
                let segments = match r.segments {
                    None => vec![],
                    Some(list) if list.len() <= 10000 => list
                        .into_iter()
                        .map(|s| segment_of(s.speaker, s.text, s.start, s.end))
                        .collect::<Option<Vec<_>>>()
                        .ok_or_else(invalid_response)?,
                    Some(_) => return Err(invalid_response()),
                };
                let usage = match r.usage {
                    None => None,
                    Some(u) => Some(usage_of(u).ok_or_else(invalid_response)?),
                };
                Ok(Task::Transcription { text, segments, usage })
            }
            "SUCCESS" => {
                let (Some(url), Some(format), Some(content_type)) = (r.url, r.response_format, r.content_type) else {
                    return Err(invalid_response());
                };
                Ok(Task::Audio(
                    kind,
                    Self::audio_result(url, format, content_type, r.usage).ok_or_else(invalid_response)?,
                ))
            }
            _ => Err(invalid_response()),
        }
    }

    /// Streams SSE speech events into `tx`; ends with `Done` or fails.
    pub async fn speech_stream(&self, key: &str, body: &MossBody, stop: &Stop, tx: tokio::sync::mpsc::Sender<SpeechEvent>) -> Result<(), StreamError> {
        let flash = body.0["model"].as_str().is_some_and(is_flash_speech_model);
        if !flash || body.0["response_format"] != "pcm" {
            return Err(StreamError::Vendor(invalid_input()));
        }
        let mut b = body.clone();
        if let Some(o) = b.0.as_object_mut() {
            o.remove("delivery_method");
        }
        b.0["stream"] = json!(true);
        b.0["stream_format"] = json!("sse");
        b.0["async"] = json!(false);
        let (mut frame, mut audio, mut task) = (0i64, 0usize, false);
        self.stream_sse::<WireSpeechSseEvent, _, _>(
            SseStreamSpec {
                key,
                path: "/audio/speech",
                body: &b,
                timeout: Duration::from_secs(300),
                max_event_bytes: 1 << 20,
                max_wire_bytes: 192 << 20,
                rejected_not_found_codes: &["voice_not_found"],
                stop,
            },
            tx,
            move |parsed| {
                let bad = || StreamError::Vendor(invalid_response());
                let mut done = false;
                let next = match parsed {
                    WireSpeechSseEvent::TaskCreated { task_id } => {
                        if task || frame != 0 || !audio_id(&task_id) {
                            return Err(bad());
                        }
                        task = true;
                        SpeechEvent::TaskCreated(task_id)
                    }
                    WireSpeechSseEvent::SpeechCreated {
                        format,
                        sample_rate,
                        channels,
                        bit_depth,
                    } => {
                        if frame != 0
                            || format != "pcm"
                            || !(8000..=192000).contains(&sample_rate)
                            || !(1..=8).contains(&channels)
                            || ![8, 16, 24, 32].contains(&bit_depth)
                        {
                            return Err(bad());
                        }
                        frame = channels * bit_depth / 8;
                        SpeechEvent::Created {
                            sample_rate,
                            channels,
                            bit_depth,
                        }
                    }
                    WireSpeechSseEvent::AudioDelta { audio: raw_audio } => {
                        use base64::Engine;
                        let text: String = raw_audio.chars().filter(|c| *c != '\n' && *c != '\r').collect();
                        if frame == 0 || text.is_empty() {
                            return Err(bad());
                        }
                        let bytes = base64::engine::general_purpose::STANDARD.decode(&text).map_err(|_| bad())?;
                        audio += bytes.len();
                        if bytes.len() > 512 << 10 || audio > 128 << 20 {
                            return Err(StreamError::Vendor(VendorError::new(Reason::TooLarge, Outcome::Unknown)));
                        }
                        if bytes.is_empty() {
                            return Err(bad());
                        }
                        SpeechEvent::Delta(bytes)
                    }
                    WireSpeechSseEvent::AudioDone { usage, meta_info } => {
                        if frame == 0 || audio == 0 || audio % frame as usize != 0 {
                            return Err(bad());
                        }
                        done = true;
                        SpeechEvent::Done {
                            usage: usage.and_then(usage_of),
                            duration: meta_info.and_then(|m| m.performance).and_then(|p| p.audio_duration_s),
                        }
                    }
                };
                Ok((next, done))
            },
        )
        .await
    }

    pub fn prepare_speakers(
        model: &str,
        sp: &[MediaSpeakersRequestSpeakers],
        sg: &[MediaSpeakersRequestSegments],
        format: &str,
    ) -> Result<MossBody, VendorError> {
        if !(1..=100).contains(&sp.len()) || !(1..=1000).contains(&sg.len()) {
            return Err(invalid_input());
        }
        let mut ids = std::collections::HashSet::new();
        for s in sp {
            if !text_ok(&s.id, 256) || !audio_id(&s.voice) || !ids.insert(s.id.as_str()) {
                return Err(invalid_input());
            }
        }
        let mut count = 0;
        for s in sg {
            count += s.text.chars().count();
            if !ids.contains(s.speaker.as_str()) || !text_ok(&s.text, 10000) || count > 10000 {
                return Err(invalid_input());
            }
        }
        if !SPEAKERS_MODELS.contains(&model) || !FORMATS.contains(&format) {
            return Err(invalid_input());
        }
        Ok(MossBody(json!({
            "model": model,
            "speakers": sp.iter().map(|s| json!({ "id": s.id, "voice_id": s.voice })).collect::<Vec<_>>(),
            "segments": sg.iter().map(|s| json!({ "speaker": s.speaker, "text": s.text })).collect::<Vec<_>>(),
            "response_format": format,
            "delivery_method": "url",
            "async": true,
        })))
    }

    pub fn prepare_design(model: &str, text: &str, instruction: &str, format: &str) -> Result<MossBody, VendorError> {
        if !VOICE_DESIGN_MODELS.contains(&model) || !text_ok(text, 10000) || !text_ok(instruction, 10000) || !FORMATS.contains(&format) {
            return Err(invalid_input());
        }
        Ok(MossBody(
            json!({ "model": model, "input": text, "instruction": instruction, "response_format": format, "delivery_method": "url", "create_voice": false, "async": true }),
        ))
    }

    pub fn prepare_transcription(model: &str, file_id: &str, diarize: Option<bool>, keyterms: Option<&Vec<String>>) -> Result<MossBody, VendorError> {
        let terms_ok = keyterms.is_none_or(|k| k.len() <= 20 && k.iter().all(|t| text_ok(t, 30)));
        if !TRANSCRIPTION_MODELS.contains(&model) || !audio_id(file_id) || !terms_ok {
            return Err(invalid_input());
        }
        let mut b = json!({ "model": model, "file_id": file_id, "response_format": "json", "async": true, "stream": false });
        if let Some(d) = diarize {
            b["diarize"] = json!(d);
        }
        if let Some(k) = keyterms {
            b["keyterms"] = json!(k);
        }
        Ok(MossBody(b))
    }

    pub fn streams_transcripts(body: &MossBody) -> bool {
        body.0["model"].as_str().is_some_and(|m| m.starts_with("moss-transcribe-diarize-"))
    }

    pub async fn transcription_stream(
        &self,
        key: &str,
        body: &MossBody,
        stop: &Stop,
        tx: tokio::sync::mpsc::Sender<TranscriptionEvent>,
    ) -> Result<(), StreamError> {
        if !Self::streams_transcripts(body) {
            return Err(StreamError::Vendor(invalid_input()));
        }
        let mut b = body.clone();
        b.0["response_format"] = json!("verbose_json");
        b.0["stream"] = json!(true);
        b.0["async"] = json!(false);
        let (mut first, mut deltas, mut seg_len, mut segs) = (true, 0usize, 0usize, 0usize);
        self.stream_sse::<WireTranscriptionSseEvent, _, _>(
            SseStreamSpec {
                key,
                path: "/audio/transcriptions",
                body: &b,
                timeout: Duration::from_secs(900),
                max_event_bytes: 4 << 20,
                max_wire_bytes: 32 << 20,
                rejected_not_found_codes: &[],
                stop,
            },
            tx,
            move |parsed| {
                let is_first = std::mem::replace(&mut first, false);
                let bad = || StreamError::Vendor(invalid_response());
                let too_large = || StreamError::Vendor(VendorError::new(Reason::TooLarge, Outcome::Unknown));
                let mut done = false;
                let next = match parsed {
                    WireTranscriptionSseEvent::TaskCreated { task_id } => {
                        if !is_first || !audio_id(&task_id) {
                            return Err(bad());
                        }
                        TranscriptionEvent::TaskCreated(task_id)
                    }
                    WireTranscriptionSseEvent::TextDelta { delta } => {
                        deltas += delta.encode_utf16().count();
                        if deltas > 1 << 20 {
                            return Err(too_large());
                        }
                        TranscriptionEvent::Delta(delta)
                    }
                    WireTranscriptionSseEvent::SegmentDone {
                        content_index,
                        speaker,
                        text,
                        start,
                        end,
                        session_usage,
                    } => {
                        let segment = segment_of(speaker, text, start, end).ok_or_else(bad)?;
                        seg_len += segment.text.encode_utf16().count();
                        segs += 1;
                        if segs > 10000 || seg_len > 1 << 20 {
                            return Err(too_large());
                        }
                        TranscriptionEvent::Segment {
                            index: content_index,
                            segment,
                            usage: session_usage.and_then(usage_of),
                        }
                    }
                    WireTranscriptionSseEvent::TextDone { text, usage } => {
                        if text.encode_utf16().count() > 1 << 20 {
                            return Err(too_large());
                        }
                        done = true;
                        TranscriptionEvent::Done {
                            text,
                            usage: usage.and_then(usage_of),
                        }
                    }
                };
                Ok((next, done))
            },
        )
        .await
    }

    pub fn prepare_understanding(model: &str, text: &str, media: &[(MediaInputKind, String)], max_tokens: i64) -> Result<MossBody, VendorError> {
        let images = media.iter().all(|(k, _)| *k == MediaInputKind::Image) && (1..=5).contains(&media.len());
        let video = media.len() == 1 && media[0].0 == MediaInputKind::Video;
        if !UNDERSTANDING_MODELS.contains(&model)
            || !text_ok(text, 64000)
            || !(images || video)
            || !(1..=8192).contains(&max_tokens)
            || media.iter().any(|(_, id)| !text_ok(id, 256))
        {
            return Err(invalid_input());
        }
        let mut content = vec![json!({ "type": "input_text", "text": text })];
        for (kind, id) in media {
            content.push(json!({ "type": if *kind == MediaInputKind::Image { "input_image" } else { "input_video" }, "file_id": id }));
        }
        Ok(MossBody(
            json!({ "model": model, "input": [{ "role": "user", "content": content }], "max_output_tokens": max_tokens }),
        ))
    }

    pub async fn understand(&self, key: &str, body: &MossBody, stop: &Stop) -> Result<MediaUnderstandingResult, VendorError> {
        let r = self
            .send(
                VendorCall {
                    key,
                    method: "POST",
                    path: "/responses",
                    body: json_body(body),
                    timeout: Duration::from_secs(180),
                    audio: false,
                    stop: Some(stop),
                },
                "application/json",
            )
            .await?;
        let status = r.status;
        let raw = read_body(r.body, 1 << 20, Some(stop.clone())).await?;
        if status != 200 {
            return Err(classify_http_status(status, &raw, &[], false));
        }
        let v: WireUnderstandingResponse = serde_json::from_slice(&raw).map_err(|_| invalid_response())?;
        let status = match v.status.as_str() {
            "completed" => MediaUnderstandingStatus::Completed,
            "incomplete" => MediaUnderstandingStatus::Incomplete,
            _ => return Err(invalid_response()),
        };
        if v.output.is_empty() || v.model.is_empty() || v.usage.input_tokens < 0 || v.usage.output_tokens < 0 || v.usage.total_tokens < 0 {
            return Err(invalid_response());
        }
        let mut texts = vec![];
        for item in v.output {
            if item.content.is_empty() {
                return Err(invalid_response());
            }
            for part in item.content {
                if part.kind != "output_text" {
                    return Err(invalid_response());
                }
                texts.push(part.text.ok_or_else(invalid_response)?);
            }
        }
        let cut = status == MediaUnderstandingStatus::Incomplete && v.incomplete_details.and_then(|d| d.reason).as_deref() == Some("max_output_tokens");
        Ok(MediaUnderstandingResult {
            model: v.model,
            text: texts.join("\n"),
            status,
            incomplete_reason: cut.then_some(MediaUnderstandingResultIncompleteReason::MaxOutputTokens),
            usage: MediaUnderstandingResultUsage {
                input_tokens: v.usage.input_tokens,
                output_tokens: v.usage.output_tokens,
                total_tokens: v.usage.total_tokens,
            },
        })
    }

    pub async fn upload(
        &self,
        key: &str,
        file: tokio::fs::File,
        size: i64,
        filename: &str,
        purpose: &str,
        stop: &Stop,
    ) -> Result<(String, Uploaded), VendorError> {
        if !(1..=512_000_000).contains(&size) || !code_points(filename, 1, 256) {
            return Err(invalid_input());
        }
        let file = file.into_std().await;
        let parts = vec![
            Part {
                name: "purpose".into(),
                filename: None,
                kind: String::new(),
                bytes: Box::new(std::io::Cursor::new(purpose.as_bytes().to_vec())),
            },
            Part {
                name: "file".into(),
                filename: Some(filename.into()),
                kind: "application/octet-stream".into(),
                bytes: Box::new(file),
            },
        ];
        let r: WireUploadedFile = self
            .call(VendorCall {
                key,
                method: "POST",
                path: "/files",
                body: Some(multipart(parts)),
                timeout: Duration::from_secs(300),
                audio: false,
                stop: Some(stop),
            })
            .await?;
        if !file_id_ok(&r.id) || r.object != "file" || r.bytes != size || r.purpose != purpose {
            return Err(invalid_response());
        }
        let state = match r.status.as_deref() {
            Some("processed" | "active") => Uploaded::Ready,
            Some("failed") => Uploaded::Rejected,
            _ => Uploaded::Unknown,
        };
        Ok((r.id, state))
    }

    pub async fn delete_file(&self, key: &str, id: &str) -> Result<(), VendorError> {
        if !file_id_ok(id) {
            return Err(invalid_input());
        }
        let path = format!("/files/{}", url::form_urlencoded::byte_serialize(id.as_bytes()).collect::<String>());
        match self
            .call::<WireDeletedFile>(VendorCall {
                key,
                method: "DELETE",
                path: &path,
                body: None,
                timeout: Duration::from_secs(300),
                audio: false,
                stop: None,
            })
            .await
        {
            Ok(r) if r.id == id && r.deleted => Ok(()),
            Ok(_) => Err(invalid_response()),
            Err(e) if e.status == Some(404) => Ok(()),
            Err(e) => Err(e),
        }
    }

    pub async fn clone_voice(&self, key: &str, audio: Vec<u8>, filename: &str, name: Option<&str>, stop: &Stop) -> Result<MediaAudioVoice, VendorError> {
        let mut parts = vec![Part {
            name: "audio_sample".into(),
            filename: Some(filename.into()),
            kind: "application/octet-stream".into(),
            bytes: Box::new(std::io::Cursor::new(audio)),
        }];
        if let Some(n) = name {
            parts.push(Part {
                name: "name".into(),
                filename: None,
                kind: String::new(),
                bytes: Box::new(std::io::Cursor::new(n.as_bytes().to_vec())),
            });
        }
        let r: WireClonedVoice = self
            .call(VendorCall {
                key,
                method: "POST",
                path: "/audio/voices",
                body: Some(multipart(parts)),
                timeout: Duration::from_secs(300),
                audio: true,
                stop: Some(stop),
            })
            .await?;
        if !audio_id(&r.id) {
            return Err(invalid_response());
        }
        Ok(MediaAudioVoice {
            id: r.id,
            name: r.name,
            created_at_seconds: JsNumber(r.created_at as f64),
        })
    }

    /// Probes whether `key` is accepted by MOSS (`GET /audio/voices?limit=1`).
    pub async fn check_key(&self, key: &str, stop: &Stop) -> Result<(), VendorError> {
        let _: Value = self
            .call(VendorCall {
                key,
                method: "GET",
                path: "/audio/voices?limit=1",
                body: None,
                timeout: Duration::from_secs(8),
                audio: true,
                stop: Some(stop),
            })
            .await?;
        Ok(())
    }

    /// Synchronously transcribes an in-memory WAV clip (`POST /audio/transcriptions` multipart).
    pub async fn transcribe_wav(&self, key: &str, model: &str, wav: Vec<u8>, stop: &Stop) -> Result<String, VendorError> {
        if !TRANSCRIPTION_MODELS.contains(&model) || wav.is_empty() {
            return Err(invalid_input());
        }
        let parts = vec![
            Part {
                name: "model".into(),
                filename: None,
                kind: String::new(),
                bytes: Box::new(std::io::Cursor::new(model.as_bytes().to_vec())),
            },
            Part {
                name: "stream".into(),
                filename: None,
                kind: String::new(),
                bytes: Box::new(std::io::Cursor::new(b"false".to_vec())),
            },
            Part {
                name: "file".into(),
                filename: Some("clip.wav".into()),
                kind: "audio/wav".into(),
                bytes: Box::new(std::io::Cursor::new(wav)),
            },
        ];
        let r: WireSyncTranscription = self
            .call(VendorCall {
                key,
                method: "POST",
                path: "/audio/transcriptions",
                body: Some(multipart(parts)),
                timeout: Duration::from_secs(60),
                audio: true,
                stop: Some(stop),
            })
            .await?;
        Ok(r.text)
    }
}

fn is_flash_speech_model(model: &str) -> bool {
    model.starts_with("moss-tts-2.0-flash") || model.starts_with("moss-tts-1.5-flash")
}

fn file_id_ok(id: &str) -> bool {
    code_points(id, 1, 256) && id != "." && id != ".." && !id.chars().any(|c| c.is_whitespace() || c.is_control() || "/\\?#".contains(c))
}

#[derive(Debug)]
pub enum StreamError {
    Vendor(VendorError),
    Mine(String),
    Stopped,
}

impl std::fmt::Display for StreamError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Vendor(err) => err.fmt(f),
            Self::Mine(msg) => f.write_str(msg),
            Self::Stopped => f.write_str("media stream stopped"),
        }
    }
}

impl std::error::Error for StreamError {}

impl v_core::core::fault::Reportable for StreamError {
    fn error_class(&self) -> v_core::core::fault::ErrorClass {
        use v_core::core::fault::ErrorClass;
        match self {
            Self::Vendor(err) => err.error_class(),
            Self::Stopped => ErrorClass::Unavailable,
            Self::Mine(_) => ErrorClass::Internal,
        }
    }
}

impl From<VendorError> for StreamError {
    fn from(e: VendorError) -> StreamError {
        StreamError::Vendor(e)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    struct ChunkedReader {
        chunks: std::collections::VecDeque<Vec<u8>>,
    }

    impl Read for ChunkedReader {
        fn read(&mut self, buf: &mut [u8]) -> std::io::Result<usize> {
            let Some(mut front) = self.chunks.pop_front() else {
                return Ok(0);
            };
            let take = front.len().min(buf.len());
            buf[..take].copy_from_slice(&front[..take]);
            if take < front.len() {
                front.drain(..take);
                self.chunks.push_front(front);
            }
            Ok(take)
        }
    }

    #[tokio::test]
    async fn sse_stream_preserves_multibyte_utf8_across_chunk_splits() {
        // Split a 3-byte UTF-8 CJK character ("你" = E4 BD A0) across two chunks.
        let full = "event: transcript.text.delta\r\ndata: {\"type\":\"transcript.text.delta\",\"delta\":\"你好\"}\r\n\r\ndata: {\"type\":\"transcript.text.done\",\"text\":\"你好\"}\n\n"
            .as_bytes();
        let split = full.windows(3).position(|w| w == "你".as_bytes()).unwrap() + 1;
        let chunks = vec![full[..split].to_vec(), full[split..].to_vec()];
        let fetch: Arc<dyn Fetch> = Arc::new(move |_req: Request| {
            Ok(Response {
                status: 200,
                headers: vec![("content-type".into(), "text/event-stream; charset=utf-8".into())],
                body: Box::new(ChunkedReader { chunks: chunks.clone().into() }),
            })
        });
        let moss = Moss { fetch };
        let model = TRANSCRIPTION_MODELS
            .iter()
            .copied()
            .find(|m| m.starts_with("moss-transcribe-diarize-"))
            .unwrap();
        let body = Moss::prepare_transcription(model, "file_1", None, None).unwrap();
        let (tx, mut rx) = tokio::sync::mpsc::channel(8);
        let stop = Stop::default();
        moss.transcription_stream("sk-test", &body, &stop, tx).await.unwrap();
        let mut events = Vec::new();
        while let Some(ev) = rx.recv().await {
            events.push(ev);
        }
        assert_eq!(events.len(), 2);
        assert!(matches!(&events[0], TranscriptionEvent::Delta(d) if d == "你好"));
        assert!(matches!(&events[1], TranscriptionEvent::Done { text, .. } if text == "你好"));
    }

    #[test]
    fn multipart_sanitizes_quotes_and_newlines_in_headers() {
        let parts = vec![
            Part {
                name: "pur\"pose\r\nx: 1".into(),
                filename: None,
                kind: String::new(),
                bytes: Box::new(std::io::Cursor::new(b"audio".to_vec())),
            },
            Part {
                name: "file".into(),
                filename: Some("bad\"name\r\nEvil: 1.wav".into()),
                kind: "audio/wav\r\nX-Injected: yes".into(),
                bytes: Box::new(std::io::Cursor::new(b"RIFF".to_vec())),
            },
        ];
        let (kind, mut reader) = multipart(parts);
        assert!(kind.starts_with("multipart/form-data; boundary=vibevalley-"));
        let mut raw = Vec::new();
        reader.read_to_end(&mut raw).unwrap();
        let text = String::from_utf8(raw).unwrap();
        assert!(text.contains("name=\"purposex: 1\""));
        assert!(text.contains("filename=\"badnameEvil: 1.wav\"\r\ncontent-type: audio/wavX-Injected: yes\r\n\r\n"));
        assert!(!text.contains("\r\nEvil:"));
        assert!(!text.contains("\r\nX-Injected:"));
    }
}
