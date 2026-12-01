//! The MOSS HTTP API through `vibevalley_kit`'s [`Fetch`], one method per operation, plus the MOSS Live connect.

use std::io::{Cursor, Read};
use std::sync::Arc;
use std::time::Duration;

use serde::Serialize;
use serde::de::DeserializeOwned;
use tokio::sync::mpsc;
use tokio_util::sync::CancellationToken;
use vibevalley_kit::core::Secret;
use vibevalley_kit::net::outbound::{Fetch, FetchError, Http, ReadError, Request, Response, read_max_until};
use vibevalley_kit::trace::spawn_blocking_traced;

use super::connect::{LiveReader, LiveWriter, connect_async};
use super::error::{ApiError, Error};
use super::file::{Deleted, File, Upload, file_id_ok};
use super::model::{API_BASE, TranscribeModel};
use super::speech::{AudioBytes, AudioUrl, Deliver, Dialogue, Speech, SpeechChunk, SpeechMode, VoiceDesign, speech_chunk};
use super::sse::{SseDecoder, SseEvent};
use super::task::{Submitted, SubmittedWire, Task, TaskWire, task_id_ok};
use super::transcribe::{Source, TranscribeMode, Transcript, TranscriptChunk, Transcription, transcript_chunk};
use super::voice::{PageWire, Voice, VoicePage, VoiceQuery, VoiceSample};

const SHORT: Duration = Duration::from_secs(30);
const LONG: Duration = Duration::from_secs(300);
const TRANSCRIBE: Duration = Duration::from_secs(900);
const JSON_MAX: usize = 8 << 20;
const ERROR_MAX: usize = 1 << 20;
const AUDIO_MAX: usize = 256 << 20;
const EVENT_MAX: usize = 1 << 20;
const STREAM_BACKLOG: usize = 64;

pub struct Moss {
    fetch: Arc<dyn Fetch>,
    key: Secret,
    base: String,
}

impl Moss {
    pub fn new(key: Secret) -> Self {
        Self::with_fetch(Arc::new(Http), key)
    }

    /// Any [`Fetch`], such as `MemoryFetch` in tests.
    pub fn with_fetch(fetch: Arc<dyn Fetch>, key: Secret) -> Self {
        Self {
            fetch,
            key,
            base: API_BASE.to_owned(),
        }
    }

    pub fn key(&self) -> &Secret {
        &self.key
    }

    /// Opens MOSS Live at `url` ([`super::Setup::url`] or [`super::Session::url`]) with this key.
    pub async fn connect_live_async(&self, url: &str, cancel: &CancellationToken) -> Result<(LiveWriter, LiveReader), Error> {
        connect_async(url, &self.key, cancel).await
    }

    /// One-shot batch transcription of a WAV clip via `POST /audio/transcriptions`.
    pub async fn transcribe_wav_async(&self, model: TranscribeModel, wav: Vec<u8>, cancel: &CancellationToken) -> Result<String, Error> {
        let request = Transcription::new(
            model,
            Source::File {
                bytes: wav,
                filename: "dictation.wav".into(),
            },
        );
        let transcript = self.transcribe_async(request, cancel).await?;
        Ok(transcript.text.trim().to_string())
    }

    /// One cheap authenticated read; a refused key comes back as [`Error::Api`] with [`ApiError::rejects_key`].
    pub async fn check_key_async(&self, cancel: &CancellationToken) -> Result<(), Error> {
        self.voices_async(&VoiceQuery { limit: 1, after: None }, cancel).await.map(drop)
    }

    pub async fn speech_async(&self, speech: &Speech, cancel: &CancellationToken) -> Result<AudioBytes, Error> {
        let mode = SpeechMode::Bytes;
        speech.check(&mode)?;
        let r = self
            .send_async("POST", "/audio/speech", Some(json(&speech.body(&mode))), "audio/*", LONG, cancel)
            .await?;
        let content_type = r.header("content-type").unwrap_or("application/octet-stream").to_owned();
        let bytes = read_async(r.body, AUDIO_MAX, cancel).await?;
        if bytes.is_empty() {
            return Err(Error::decode("MOSS returned empty audio"));
        }
        Ok(AudioBytes { content_type, bytes })
    }

    pub async fn speech_url_async(&self, speech: &Speech, cancel: &CancellationToken) -> Result<AudioUrl, Error> {
        let mode = SpeechMode::Url;
        speech.check(&mode)?;
        self.call_async::<AudioUrl>("POST", "/audio/speech", Some(json(&speech.body(&mode))), LONG, cancel)
            .await?
            .checked()
    }

    pub async fn speech_task_async(&self, speech: &Speech, webhook: Option<&str>, cancel: &CancellationToken) -> Result<Submitted, Error> {
        let mode = SpeechMode::Task { webhook };
        speech.check(&mode)?;
        self.call_async::<SubmittedWire>("POST", "/audio/speech", Some(json(&speech.body(&mode))), LONG, cancel)
            .await?
            .checked()
    }

    /// Flash models only, `format` PCM. The receiver ends after [`SpeechChunk::Done`] or one error.
    pub async fn speech_stream_async(&self, speech: &Speech, cancel: &CancellationToken) -> Result<mpsc::Receiver<Result<SpeechChunk, Error>>, Error> {
        let mode = SpeechMode::Stream;
        speech.check(&mode)?;
        let r = self
            .send_async("POST", "/audio/speech", Some(json(&speech.body(&mode))), "text/event-stream", LONG, cancel)
            .await?;
        stream(r, cancel.clone(), speech_chunk, SpeechChunk::is_last)
    }

    pub async fn dialogue_url_async(&self, dialogue: &Dialogue, cancel: &CancellationToken) -> Result<AudioUrl, Error> {
        dialogue.check()?;
        let body = json(&dialogue.body(&Deliver::Url));
        self.call_async::<AudioUrl>("POST", "/audio/speech/speakers", Some(body), LONG, cancel)
            .await?
            .checked()
    }

    pub async fn dialogue_task_async(&self, dialogue: &Dialogue, webhook: Option<&str>, cancel: &CancellationToken) -> Result<Submitted, Error> {
        dialogue.check()?;
        let body = json(&dialogue.body(&Deliver::Task { webhook }));
        self.call_async::<SubmittedWire>("POST", "/audio/speech/speakers", Some(body), LONG, cancel)
            .await?
            .checked()
    }

    pub async fn design_voice_async(&self, design: &VoiceDesign, cancel: &CancellationToken) -> Result<AudioUrl, Error> {
        design.check()?;
        let body = json(&design.body(&Deliver::Url));
        self.call_async::<AudioUrl>("POST", "/audio/voice/generations", Some(body), LONG, cancel)
            .await?
            .checked()
    }

    pub async fn design_voice_task_async(&self, design: &VoiceDesign, webhook: Option<&str>, cancel: &CancellationToken) -> Result<Submitted, Error> {
        design.check()?;
        let body = json(&design.body(&Deliver::Task { webhook }));
        self.call_async::<SubmittedWire>("POST", "/audio/voice/generations", Some(body), LONG, cancel)
            .await?
            .checked()
    }

    pub async fn voices_async(&self, query: &VoiceQuery, cancel: &CancellationToken) -> Result<VoicePage, Error> {
        let path = query.path()?;
        Ok(self.call_async::<PageWire>("GET", &path, None, SHORT, cancel).await?.into())
    }

    pub async fn create_voice_async(&self, sample: VoiceSample, cancel: &CancellationToken) -> Result<Voice, Error> {
        sample.check()?;
        let mut parts = vec![Part::file("audio_sample", sample.filename, Box::new(Cursor::new(sample.audio)))];
        if let Some(name) = sample.name {
            parts.push(Part::text("name", name));
        }
        let voice = self.call_async::<Voice>("POST", "/audio/voices", Some(multipart(parts)), LONG, cancel).await?;
        if voice.id.is_empty() {
            Err(Error::decode("the new voice has no id"))
        } else {
            Ok(voice)
        }
    }

    pub async fn transcribe_async(&self, request: Transcription, cancel: &CancellationToken) -> Result<Transcript, Error> {
        request.check()?;
        let body = request.body(&TranscribeMode::Whole);
        self.call_async::<Transcript>("POST", "/audio/transcriptions", Some(body), TRANSCRIBE, cancel)
            .await?
            .checked()
    }

    pub async fn transcribe_task_async(&self, request: Transcription, webhook: Option<&str>, cancel: &CancellationToken) -> Result<Submitted, Error> {
        request.check()?;
        let body = request.body(&TranscribeMode::Task { webhook });
        self.call_async::<SubmittedWire>("POST", "/audio/transcriptions", Some(body), LONG, cancel)
            .await?
            .checked()
    }

    /// The receiver ends after [`TranscriptChunk::Done`] or one error.
    pub async fn transcribe_stream_async(
        &self,
        request: Transcription,
        cancel: &CancellationToken,
    ) -> Result<mpsc::Receiver<Result<TranscriptChunk, Error>>, Error> {
        request.check()?;
        let body = request.body(&TranscribeMode::Stream);
        let r = self
            .send_async("POST", "/audio/transcriptions", Some(body), "text/event-stream", TRANSCRIBE, cancel)
            .await?;
        stream(r, cancel.clone(), transcript_chunk, TranscriptChunk::is_last)
    }

    pub async fn task_async(&self, task_id: &str, cancel: &CancellationToken) -> Result<Task, Error> {
        if !task_id_ok(task_id) {
            return Err(Error::Limit(super::Limit::new("task id", task_id, "letters, digits, - _ .")));
        }
        self.call_async::<TaskWire>("GET", &format!("/audio/tasks/{task_id}"), None, SHORT, cancel)
            .await?
            .checked(task_id)
    }

    pub async fn upload_async(&self, upload: Upload, cancel: &CancellationToken) -> Result<File, Error> {
        upload.check()?;
        let size = upload.size;
        let parts = vec![Part::text("purpose", upload.purpose.as_str()), Part::file("file", upload.filename, upload.body)];
        let file = self.call_async::<File>("POST", "/files", Some(multipart(parts)), LONG, cancel).await?;
        if !file_id_ok(&file.id) || file.bytes != size {
            return Err(Error::decode("the uploaded file's id or size does not match"));
        }
        Ok(file)
    }

    /// Deleting a file that is already gone succeeds.
    pub async fn delete_file_async(&self, file_id: &str, cancel: &CancellationToken) -> Result<(), Error> {
        let path = file_path(file_id)?;
        match self.call_async::<Deleted>("DELETE", &path, None, SHORT, cancel).await {
            Ok(d) if d.id == file_id && d.deleted => Ok(()),
            Ok(_) => Err(Error::decode("MOSS did not confirm the delete")),
            Err(Error::Api(e)) if e.status == 404 => Ok(()),
            Err(e) => Err(e),
        }
    }

    /// The short-lived download address of a file; fetch it without the API key.
    pub async fn file_content_url_async(&self, file_id: &str, cancel: &CancellationToken) -> Result<String, Error> {
        let path = format!("{}/content", file_path(file_id)?);
        let r = self.fetch_async("GET", &path, None, "*/*", SHORT, cancel).await?;
        match (r.status, r.header("location")) {
            (301..=303 | 307 | 308, Some(location)) if location.starts_with("https://") => Ok(location.to_owned()),
            (200..=399, _) => Err(Error::decode("MOSS did not redirect to the file content")),
            (status, _) => Err(Error::Api(ApiError::from_response(
                status,
                &read_async(r.body, ERROR_MAX, cancel).await.unwrap_or_default(),
            ))),
        }
    }

    async fn call_async<T: DeserializeOwned>(
        &self,
        method: &'static str,
        path: &str,
        body: Option<(String, Box<dyn Read + Send>)>,
        timeout: Duration,
        cancel: &CancellationToken,
    ) -> Result<T, Error> {
        let r = self.send_async(method, path, body, "application/json", timeout, cancel).await?;
        let raw = read_async(r.body, JSON_MAX, cancel).await?;
        serde_json::from_slice(&raw).map_err(|e| Error::decode(format!("{method} {path}: {e}")))
    }

    /// Sends and turns a non-2xx answer into [`Error::Api`].
    async fn send_async(
        &self,
        method: &'static str,
        path: &str,
        body: Option<(String, Box<dyn Read + Send>)>,
        accept: &str,
        timeout: Duration,
        cancel: &CancellationToken,
    ) -> Result<Response, Error> {
        let r = self.fetch_async(method, path, body, accept, timeout, cancel).await?;
        if (200..300).contains(&r.status) {
            return Ok(r);
        }
        let status = r.status;
        let raw = read_async(r.body, ERROR_MAX, cancel).await.unwrap_or_default();
        Err(Error::Api(ApiError::from_response(status, &raw)))
    }

    async fn fetch_async(
        &self,
        method: &'static str,
        path: &str,
        body: Option<(String, Box<dyn Read + Send>)>,
        accept: &str,
        timeout: Duration,
        cancel: &CancellationToken,
    ) -> Result<Response, Error> {
        let request = Request {
            method,
            url: format!("{}{path}", self.base),
            headers: vec![
                ("authorization".into(), format!("Bearer {}", self.key.expose())),
                ("accept".into(), accept.into()),
            ],
            body,
            timeout,
        };
        self.fetch.clone().fetch_async(request, cancel.clone()).await.map_err(|e| match e {
            _ if cancel.is_cancelled() => Error::Cancelled,
            FetchError::Timeout => Error::Timeout,
            FetchError::Network(msg) => Error::Network(msg),
        })
    }
}

fn file_path(file_id: &str) -> Result<String, Error> {
    if file_id_ok(file_id) {
        Ok(format!("/files/{file_id}"))
    } else {
        Err(Error::Limit(super::Limit::new("file id", file_id, "a path-safe id")))
    }
}

fn json(body: &impl Serialize) -> (String, Box<dyn Read + Send>) {
    let bytes = serde_json::to_vec(body).expect("MOSS request bodies have string keys");
    ("application/json".into(), Box::new(Cursor::new(bytes)))
}

async fn read_async(mut body: Box<dyn Read + Send>, max: usize, cancel: &CancellationToken) -> Result<Vec<u8>, Error> {
    let cancel = cancel.clone();
    spawn_blocking_traced(move || read_max_until(&mut *body, max, || cancel.is_cancelled()))
        .await
        .map_err(|e| Error::Network(e.to_string()))?
        .map_err(|e| match e {
            ReadError::Aborted => Error::Cancelled,
            ReadError::Io => Error::Network("reading the MOSS response failed".into()),
            ReadError::TooLarge => Error::decode(format!("the MOSS response is over {max} bytes")),
        })
}

/// Reads an event stream on a blocking thread and hands out decoded items until `last` or the first error.
fn stream<T: Send + 'static>(
    r: Response,
    cancel: CancellationToken,
    decode: fn(&SseEvent) -> Result<Option<T>, Error>,
    last: fn(&T) -> bool,
) -> Result<mpsc::Receiver<Result<T, Error>>, Error> {
    if r.media_type() != "text/event-stream" {
        return Err(Error::decode(format!("expected an event stream, got `{}`", r.media_type())));
    }
    let (tx, rx) = mpsc::channel(STREAM_BACKLOG);
    let mut body = r.body;
    let _detached = spawn_blocking_traced(move || {
        let fail = |e: Error| drop(tx.blocking_send(Err(e)));
        let mut decoder = SseDecoder::new(EVENT_MAX);
        let mut buf = [0u8; 16 * 1024];
        loop {
            if cancel.is_cancelled() {
                return fail(Error::Cancelled);
            }
            let n = match body.read(&mut buf) {
                Ok(n) => n,
                Err(_) if cancel.is_cancelled() => return fail(Error::Cancelled),
                Err(e) => return fail(Error::Network(format!("the MOSS stream broke: {e}"))),
            };
            let events = if n == 0 {
                decoder.finish().into_iter().collect()
            } else {
                match decoder.push(&buf[..n]) {
                    Ok(events) => events,
                    Err(e) => return fail(e),
                }
            };
            for event in events {
                match decode(&event) {
                    Ok(Some(item)) => {
                        let done = last(&item);
                        if tx.blocking_send(Ok(item)).is_err() || done {
                            return;
                        }
                    }
                    Ok(None) => {}
                    Err(e) => return fail(e),
                }
            }
            if n == 0 {
                return fail(Error::decode("the MOSS stream ended before its final event"));
            }
        }
    });
    Ok(rx)
}

/// One `multipart/form-data` field; file bodies stream.
pub(crate) struct Part {
    name: &'static str,
    filename: Option<String>,
    body: Box<dyn Read + Send>,
}

impl Part {
    pub(crate) fn text(name: &'static str, value: impl Into<String>) -> Self {
        Self {
            name,
            filename: None,
            body: Box::new(Cursor::new(value.into().into_bytes())),
        }
    }

    pub(crate) fn file(name: &'static str, filename: String, body: Box<dyn Read + Send>) -> Self {
        Self {
            name,
            filename: Some(filename),
            body,
        }
    }
}

pub(crate) fn multipart(parts: Vec<Part>) -> (String, Box<dyn Read + Send>) {
    let boundary = format!("vibevalley-{}", uuid::Uuid::new_v4().simple());
    let mut reader: Box<dyn Read + Send> = Box::new(std::io::empty());
    for part in parts {
        let disposition = match &part.filename {
            Some(f) => {
                let f: String = f.chars().map(|c| if c == '"' || c.is_control() { '_' } else { c }).collect();
                let mime = if f.to_ascii_lowercase().ends_with(".wav") {
                    "audio/wav"
                } else {
                    "application/octet-stream"
                };
                format!("form-data; name=\"{}\"; filename=\"{f}\"\r\nContent-Type: {mime}", part.name)
            }
            None => format!("form-data; name=\"{}\"", part.name),
        };
        let head = format!("--{boundary}\r\nContent-Disposition: {disposition}\r\n\r\n");
        reader = Box::new(
            reader
                .chain(Cursor::new(head.into_bytes()))
                .chain(part.body)
                .chain(Cursor::new(b"\r\n".to_vec())),
        );
    }
    reader = Box::new(reader.chain(Cursor::new(format!("--{boundary}--\r\n").into_bytes())));
    (format!("multipart/form-data; boundary={boundary}"), reader)
}
