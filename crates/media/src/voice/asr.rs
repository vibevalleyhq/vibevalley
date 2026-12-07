use std::collections::BTreeMap;
use std::sync::{Arc, OnceLock};
use std::time::Duration;

#[cfg(test)]
use crate::moss::connect;
use crate::moss::{Effect, LiveReader, LiveWriter, Session, Setup, pcm16_to_wav};
use v_core::core::{RetryPolicy, sleep_cancelable};
use v_core::sync::CancellationToken;
use v_core::task::Ticker;
use v_core::time::DurationExt;
pub use vibevalley_protocol::HostAsrState as State;
use vibevalley_protocol::{ApiError, BizCode, HostAsrPhase as Phase};

use super::audio_device::{AudioDeviceError, AudioLease, audio_host, capture_reserved, pcm16_rms_level};
use super::ports::{LiveVoiceLine, LiveVoicePort, SharedLiveVoice, VoiceBoxFuture as BoxFuture};
use super::session::{MossHandler, MossTick, OwnerSlot, StopGuard, Stoppable, VoiceSessionError, WireError, connect_moss, run_moss_session};

const PCM_SAMPLE_RATE: u32 = 16_000;
const PCM_BYTES_PER_MS: usize = 32;
const MIN_PAUSE_CUT_BYTES: usize = PCM_BYTES_PER_MS * 1_200;
const MAX_CHUNK_BYTES: usize = PCM_BYTES_PER_MS * 4_500;
const MIN_FLUSH_BYTES: usize = PCM_BYTES_PER_MS * 200;
const MIN_QUIET_FLUSH_BYTES: usize = PCM_BYTES_PER_MS * 400;
const SILENCE_PREROLL_BYTES: usize = PCM_BYTES_PER_MS * 160;
const MAX_DICTATION_PCM_BYTES: usize = PCM_SAMPLE_RATE as usize * 2 * 600;
const VAD_SPEECH_RMS: f64 = 0.15;
const VAD_PAUSE_MS: u64 = 450;
const MAX_CHUNK_RETRIES: usize = 2;
const CHUNK_RETRY_BASE_MS: u64 = 150;
const MAX_CONCURRENT_CHUNKS: usize = 2;

fn dictation() -> &'static OwnerSlot<State> {
    static DICTATION: OnceLock<OwnerSlot<State>> = OnceLock::new();
    DICTATION.get_or_init(OwnerSlot::new)
}

pub fn state(owner: &str) -> State {
    dictation().state(owner)
}

pub fn start(voice: SharedLiveVoice, owner: String) -> Result<State, VoiceSessionError> {
    if owner.is_empty() || owner.len() > 128 {
        return Err(VoiceSessionError::InvalidOwner("dictation requires an owner ID"));
    }
    dictation().try_start(
        owner,
        "speech dictation is already active",
        |s| s.phase == Phase::Idle,
        || Ok(voice),
        || State {
            phase: Phase::Connecting,
            ..State::default()
        },
        |voice, cancel| run(voice, cancel.stop, cancel.abort),
        |s, result| {
            if !s.partial.is_empty() {
                let partial = std::mem::take(&mut s.partial);
                append_segment(&mut s.text, &partial);
            }
            s.phase = Phase::Idle;
            s.mic_level = 0.0;
            s.problem = result.err().map(|e| e.to_string());
        },
    )
}

pub fn stop(owner: Option<&str>) -> State {
    dictation().stop_staged(
        owner,
        |s| s.phase == Phase::Idle,
        |s| {
            s.phase = Phase::Finishing;
            s.mic_level = 0.0;
        },
        |s| {
            s.phase = Phase::Finishing;
        },
    )
}

/// Aborts any active dictation session and awaits microphone lease release so a MOSS Live call can start unblocked.
pub async fn preempt_for_call() {
    let mut rx = dictation().subscribe_idle();
    if dictation().is_idle(|s| s.phase == Phase::Idle) {
        return;
    }
    let _ = stop(None);
    let deadline = v_core::task::sleep(Duration::from_secs(1));
    tokio::pin!(deadline);
    loop {
        if dictation().is_idle(|s| s.phase == Phase::Idle) && !capture_reserved() {
            break;
        }
        tokio::select! {
            biased;
            _ = &mut deadline => break,
            res = rx.changed() => {
                if res.is_err() {
                    break;
                }
            }
        }
    }
}

trait CaptureAudio: Stoppable + Send {
    fn start(&mut self) -> Result<(), AudioDeviceError>;
    fn microphone(&mut self) -> Result<Vec<u8>, AudioDeviceError>;
}

struct NativeCapture {
    _lease: AudioLease,
}

impl Stoppable for NativeCapture {
    fn stop(&mut self) {
        if let Ok(h) = audio_host() {
            h.capture_stop();
        }
    }
}

impl CaptureAudio for NativeCapture {
    fn start(&mut self) -> Result<(), AudioDeviceError> {
        audio_host()?.capture_start()
    }

    fn microphone(&mut self) -> Result<Vec<u8>, AudioDeviceError> {
        audio_host()?.capture_read()
    }
}

trait AsrBackend: Send + Sync {
    fn transcribe_wav(&self, wav: Vec<u8>) -> BoxFuture<'static, Result<String, ApiError>>;
    fn polish_transcript(&self, raw: String) -> BoxFuture<'static, Result<String, ApiError>>;
}

impl AsrBackend for SharedLiveVoice {
    fn transcribe_wav(&self, wav: Vec<u8>) -> BoxFuture<'static, Result<String, ApiError>> {
        LiveVoicePort::transcribe_wav(self.as_ref(), wav)
    }

    fn polish_transcript(&self, raw: String) -> BoxFuture<'static, Result<String, ApiError>> {
        LiveVoicePort::polish_transcript(self.as_ref(), raw)
    }
}

enum RoutePlan {
    Chunked,
    Stream(Box<dyn LiveVoiceLine>),
}

/// Routes composer dictation to dedicated ASR transcription first (`Use::Transcription`),
/// falling back to MOSS Live realtime streaming only when no transcription model is bound.
fn choose_route(voice: &dyn LiveVoicePort) -> Result<RoutePlan, VoiceSessionError> {
    if voice.can_transcribe() {
        Ok(RoutePlan::Chunked)
    } else {
        voice.asr_line().map(RoutePlan::Stream).map_err(VoiceSessionError::Host)
    }
}

fn append_segment(target: &mut String, segment: &str) {
    let piece = segment.trim();
    if piece.is_empty() {
        return;
    }
    if target.is_empty() {
        target.push_str(piece);
        return;
    }
    let last = target.chars().last();
    let first = piece.chars().next();
    let needs_space = last.is_some_and(|ch| ch.is_ascii_alphanumeric()) && first.is_some_and(|ch| ch.is_ascii_alphanumeric());
    if needs_space {
        target.push(' ');
    }
    target.push_str(piece);
}

fn smooth_mic_level(prev: f64, raw_level: f64) -> f64 {
    let clamped = if raw_level.is_finite() { raw_level.clamp(0.0, 1.0) } else { 0.0 };
    if clamped <= 0.0 {
        let decayed = prev * 0.6;
        return if decayed < 0.015 { 0.0 } else { decayed };
    }
    let alpha = if clamped > prev { 0.75 } else { 0.4 };
    let next = if prev <= 0.001 { clamped } else { prev * (1.0 - alpha) + clamped * alpha };
    if next < 0.01 { 0.0 } else { next.clamp(0.0, 1.0) }
}

fn update_mic_level(raw_level: f64) {
    dictation().with_state(|s| {
        if s.phase != Phase::Listening && s.phase != Phase::Connecting {
            s.mic_level = 0.0;
            return;
        }
        s.mic_level = smooth_mic_level(s.mic_level, raw_level);
    });
}

/// Segments continuous 16 kHz mono PCM16 capture on VAD pauses and bounded max windows.
#[derive(Default)]
struct ChunkSegmenter {
    buf: Vec<u8>,
    has_audio: bool,
    has_speech: bool,
    silence_ms: u64,
}

impl ChunkSegmenter {
    fn take_chunk(&mut self) -> Vec<u8> {
        self.has_audio = false;
        self.has_speech = false;
        self.silence_ms = 0;
        std::mem::take(&mut self.buf)
    }

    fn push(&mut self, pcm: &[u8], rms: f64, tick_ms: u64) -> Option<Vec<u8>> {
        if pcm.is_empty() {
            if self.has_speech {
                self.silence_ms = self.silence_ms.saturating_add(tick_ms);
                if self.buf.len() >= MIN_PAUSE_CUT_BYTES && self.silence_ms >= VAD_PAUSE_MS {
                    return Some(self.take_chunk());
                }
            }
            return None;
        }
        self.buf.extend_from_slice(pcm);
        if rms > 0.0 || pcm.iter().any(|&b| b != 0) {
            self.has_audio = true;
        }
        let frame_ms = u64::try_from(pcm.len() / PCM_BYTES_PER_MS).unwrap_or(0).max(tick_ms);
        if rms >= VAD_SPEECH_RMS {
            self.has_speech = true;
            self.silence_ms = 0;
        } else if self.has_speech {
            self.silence_ms = self.silence_ms.saturating_add(frame_ms);
        }
        if self.buf.len() >= MAX_CHUNK_BYTES {
            if self.has_speech {
                return Some(self.take_chunk());
            }
            let drop_len = self.buf.len().saturating_sub(SILENCE_PREROLL_BYTES);
            self.buf.drain(..drop_len);
            self.silence_ms = 0;
            return None;
        }
        if self.has_speech && self.buf.len() >= MIN_PAUSE_CUT_BYTES && self.silence_ms >= VAD_PAUSE_MS {
            return Some(self.take_chunk());
        }
        None
    }

    fn flush(&mut self) -> Option<Vec<u8>> {
        let enough_audio = (self.has_speech && self.buf.len() >= MIN_FLUSH_BYTES) || (self.has_audio && self.buf.len() >= MIN_QUIET_FLUSH_BYTES);
        if enough_audio {
            return Some(self.take_chunk());
        }
        self.buf.clear();
        self.has_audio = false;
        self.has_speech = false;
        self.silence_ms = 0;
        None
    }
}

/// Joins asynchronously transcribed chunks strictly in capture order while exposing ahead completions as `partial`.
#[derive(Default)]
struct ChunkAggregator {
    next_seq: usize,
    completed: BTreeMap<usize, Option<String>>,
    committed: String,
    last_error: Option<VoiceSessionError>,
}

impl ChunkAggregator {
    fn record(&mut self, seq: usize, outcome: Result<String, VoiceSessionError>) -> (String, String) {
        match outcome {
            Ok(text) => {
                let clean = text.trim().to_string();
                self.completed.insert(seq, (!clean.is_empty()).then_some(clean));
            }
            Err(err) => {
                self.last_error = Some(err);
                self.completed.insert(seq, None);
            }
        }
        while let Some(entry) = self.completed.remove(&self.next_seq) {
            self.next_seq += 1;
            if let Some(piece) = entry {
                append_segment(&mut self.committed, &piece);
            }
        }
        let mut ahead = String::new();
        for piece in self.completed.values().flatten() {
            append_segment(&mut ahead, piece);
        }
        (self.committed.clone(), ahead)
    }

    fn finish(mut self) -> Result<String, VoiceSessionError> {
        // Drain any out-of-order completions that could not advance `next_seq` (e.g. if an earlier chunk task panicked).
        for piece in self.completed.into_values().flatten() {
            append_segment(&mut self.committed, &piece);
        }
        if self.committed.trim().is_empty()
            && let Some(err) = self.last_error
        {
            return Err(err);
        }
        Ok(self.committed)
    }
}

fn is_retryable_asr_error(err: &ApiError) -> bool {
    !matches!(err.biz_code, BizCode::VoiceUnavailable | BizCode::InvalidInput)
}

async fn transcribe_chunk_with_retry(
    backend: &dyn AsrBackend,
    wav: Vec<u8>,
    abort: &CancellationToken,
    retry_base_ms: u64,
) -> Result<String, VoiceSessionError> {
    let mut backoff = RetryPolicy::new(
        MAX_CHUNK_RETRIES,
        retry_base_ms.millis(),
        retry_base_ms.saturating_mul(1u64 << MAX_CHUNK_RETRIES).millis(),
    )
    .backoff();
    loop {
        if abort.is_cancelled() {
            return Err(VoiceSessionError::Aborted);
        }
        let result = tokio::select! {
            biased;
            () = abort.cancelled() => return Err(VoiceSessionError::Aborted),
            res = backend.transcribe_wav(wav.clone()) => res,
        };
        match result {
            Ok(text) => return Ok(text),
            Err(err) if is_retryable_asr_error(&err) => {
                let Some(delay) = backoff.next() else {
                    return Err(VoiceSessionError::Host(err));
                };
                if !sleep_cancelable(delay, abort).await {
                    return Err(VoiceSessionError::Aborted);
                }
            }
            Err(err) => return Err(VoiceSessionError::Host(err)),
        }
    }
}

async fn run(voice: SharedLiveVoice, stop_capture: CancellationToken, abort: CancellationToken) -> Result<(), VoiceSessionError> {
    if stop_capture.is_cancelled() || abort.is_cancelled() {
        return Ok(());
    }
    let setup_voice = voice.clone();
    let setup_stop = stop_capture.clone();
    let setup_abort = abort.clone();
    enum Setup {
        Cancelled,
        Chunked(AudioLease),
        Stream(AudioLease, Box<dyn LiveVoiceLine>),
    }
    let setup = v_core::task::try_blocking(
        move || -> Result<Setup, VoiceSessionError> {
            if setup_stop.is_cancelled() || setup_abort.is_cancelled() {
                return Ok(Setup::Cancelled);
            }
            let capture = audio_host()?.reserve_capture()?;
            if setup_stop.is_cancelled() || setup_abort.is_cancelled() {
                return Ok(Setup::Cancelled);
            }
            match choose_route(setup_voice.as_ref())? {
                RoutePlan::Chunked => Ok(Setup::Chunked(capture)),
                RoutePlan::Stream(line) => Ok(Setup::Stream(capture, line)),
            }
        },
        || VoiceSessionError::TaskCancelled("ASR setup task cancelled"),
    )
    .await?;

    match setup {
        Setup::Cancelled => Ok(()),
        Setup::Chunked(lease) => {
            tracing::info!("MOSS ASR dictation routed to chunked /audio/transcriptions");
            run_chunked(lease, voice, stop_capture, abort).await
        }
        Setup::Stream(lease, line) => {
            tracing::info!("MOSS ASR dictation routed to MOSS Live realtime stream");
            run_stream(lease, line, voice, stop_capture, abort).await
        }
    }
}

async fn polish_with_fallback(backend: &dyn AsrBackend, raw: &str, abort: &CancellationToken) -> Option<(String, String)> {
    let trimmed = raw.trim();
    if trimmed.is_empty() || abort.is_cancelled() {
        return None;
    }
    let polished = tokio::select! {
        biased;
        () = abort.cancelled() => return None,
        res = backend.polish_transcript(trimmed.to_string()) => match res {
            Ok(text) if !text.trim().is_empty() => text.trim().to_string(),
            _ => trimmed.to_string(),
        },
    };
    Some((trimmed.to_string(), polished))
}

async fn run_stream(
    lease: AudioLease,
    line: Box<dyn LiveVoiceLine>,
    voice: SharedLiveVoice,
    stop_capture: CancellationToken,
    abort: CancellationToken,
) -> Result<(), VoiceSessionError> {
    // `stop_capture` is a child of `abort`, so cancelling either wakes connect & stream directly.
    if stop_capture.is_cancelled() {
        return Ok(());
    }
    let setup = line.setup();
    let url = setup.url();
    let (writer, reader) = match connect_moss(&url, line.bearer_token(), &stop_capture, "MOSS ASR stream").await {
        Ok(Some(pair)) => pair,
        Ok(None) | Err(WireError::Cancelled) => return Ok(()),
        Err(WireError::Failed(err)) => return Err(VoiceSessionError::Wire(err)),
    };

    let res = stream_session(
        writer,
        reader,
        setup,
        NativeCapture { _lease: lease },
        stop_capture,
        StreamHooks {
            ready: || {
                dictation().with_state(|s| {
                    if s.phase == Phase::Connecting {
                        s.phase = Phase::Listening;
                    }
                });
            },
            on_mic_level: update_mic_level,
            on_transcript: |event| {
                dictation().with_state(|s| match event {
                    TranscriptUpdate::Partial(snapshot) => s.partial = snapshot,
                    TranscriptUpdate::Done(done) => {
                        append_segment(&mut s.text, &done);
                        s.partial.clear();
                    }
                });
            },
        },
    )
    .await;
    if let Err(err) = res {
        tracing::warn!(error = %err, "MOSS ASR stream failed");
        return Err(err);
    }
    let raw = dictation().with_state(|s| {
        if !s.partial.is_empty() {
            let partial = std::mem::take(&mut s.partial);
            append_segment(&mut s.text, &partial);
        }
        s.text.clone()
    });
    if !raw.trim().is_empty() && !abort.is_cancelled() {
        dictation().with_state(|s| s.phase = Phase::Polishing);
        let backend: Arc<dyn AsrBackend> = Arc::new(voice);
        if let Some((raw_text, polished)) = polish_with_fallback(backend.as_ref(), &raw, &abort).await {
            dictation().with_state(|s| {
                s.raw_text = Some(raw_text);
                s.text = polished;
            });
        }
    }
    Ok(())
}

struct ChunkRunOptions {
    tick_interval: Duration,
    retry_base_ms: u64,
}

impl Default for ChunkRunOptions {
    fn default() -> Self {
        Self {
            tick_interval: Duration::from_millis(20),
            retry_base_ms: CHUNK_RETRY_BASE_MS,
        }
    }
}

trait ChunkHooks {
    fn on_phase(&mut self, phase: Phase);
    fn on_mic_level(&mut self, level: f64);
    fn on_transcript(&mut self, committed: String, partial: String);
    fn on_polished(&mut self, raw: String, polished: String);
}

struct SharedStateHooks;
impl ChunkHooks for SharedStateHooks {
    fn on_phase(&mut self, phase: Phase) {
        dictation().with_state(|s| {
            if phase == Phase::Listening && s.phase != Phase::Connecting {
                return;
            }
            s.phase = phase;
            if phase != Phase::Listening {
                s.mic_level = 0.0;
            }
        });
    }

    fn on_mic_level(&mut self, level: f64) {
        update_mic_level(level);
    }

    fn on_transcript(&mut self, committed: String, partial: String) {
        dictation().with_state(|s| {
            s.text = committed;
            s.partial = partial;
        });
    }

    fn on_polished(&mut self, raw: String, polished: String) {
        dictation().with_state(|s| {
            s.raw_text = Some(raw);
            s.text = polished;
            s.partial.clear();
        });
    }
}

async fn run_chunked(lease: AudioLease, voice: SharedLiveVoice, stop_capture: CancellationToken, abort: CancellationToken) -> Result<(), VoiceSessionError> {
    let backend: Arc<dyn AsrBackend> = Arc::new(voice);
    let mut hooks = SharedStateHooks;
    run_chunked_with(
        NativeCapture { _lease: lease },
        backend,
        (stop_capture, abort),
        ChunkRunOptions::default(),
        &mut hooks,
    )
    .await
}

fn spawn_chunk_task(
    in_flight: &mut tokio::task::JoinSet<(usize, Result<String, VoiceSessionError>)>,
    seq: usize,
    pcm: Vec<u8>,
    backend: Arc<dyn AsrBackend>,
    semaphore: Arc<tokio::sync::Semaphore>,
    abort: CancellationToken,
    retry_base_ms: u64,
) {
    in_flight.spawn(async move {
        let permit = tokio::select! {
            biased;
            () = abort.cancelled() => return (seq, Err(VoiceSessionError::Aborted)),
            res = semaphore.acquire_owned() => match res {
                Ok(p) => p,
                Err(_) => return (seq, Err(VoiceSessionError::Aborted)),
            }
        };
        let wav = pcm16_to_wav(&pcm, PCM_SAMPLE_RATE, 1);
        let res = transcribe_chunk_with_retry(backend.as_ref(), wav, &abort, retry_base_ms).await;
        drop(permit);
        (seq, res)
    });
}

async fn run_chunked_with<A: CaptureAudio, H: ChunkHooks>(
    audio: A,
    backend: Arc<dyn AsrBackend>,
    (stop_capture, abort): (CancellationToken, CancellationToken),
    options: ChunkRunOptions,
    hooks: &mut H,
) -> Result<(), VoiceSessionError> {
    let mut audio = StopGuard(audio);
    audio.start()?;
    hooks.on_phase(Phase::Listening);

    let semaphore = Arc::new(tokio::sync::Semaphore::new(MAX_CONCURRENT_CHUNKS));
    let mut in_flight: tokio::task::JoinSet<(usize, Result<String, VoiceSessionError>)> = tokio::task::JoinSet::new();
    let mut segmenter = ChunkSegmenter::default();
    let mut aggregator = ChunkAggregator::default();
    let mut next_seq = 0usize;
    let mut total_pcm_bytes = 0usize;
    let tick_ms = u64::try_from(options.tick_interval.as_millis()).unwrap_or(20).max(1);
    let mut tick = Ticker::periodic(options.tick_interval);

    loop {
        tokio::select! {
            biased;
            () = abort.cancelled() => {
                in_flight.abort_all();
                return Ok(());
            }
            () = stop_capture.cancelled() => break,
            Some(joined) = in_flight.join_next(), if !in_flight.is_empty() => {
                if let Ok((seq, outcome)) = joined {
                    if let Err(ref err) = outcome {
                        tracing::warn!(seq, error = %err, "MOSS ASR chunk transcription failed");
                    }
                    let (committed, partial) = aggregator.record(seq, outcome);
                    hooks.on_transcript(committed, partial);
                }
            }
            _ = tick.tick() => {
                let bytes = audio.0.microphone()?;
                let rms = if bytes.is_empty() { 0.0 } else { pcm16_rms_level(&bytes) };
                if !bytes.is_empty() {
                    hooks.on_mic_level(rms);
                    total_pcm_bytes = total_pcm_bytes.saturating_add(bytes.len());
                }
                if let Some(chunk_pcm) = segmenter.push(&bytes, rms, tick_ms) {
                    let seq = next_seq;
                    next_seq += 1;
                    spawn_chunk_task(
                        &mut in_flight,
                        seq,
                        chunk_pcm,
                        backend.clone(),
                        semaphore.clone(),
                        abort.clone(),
                        options.retry_base_ms,
                    );
                }
                if total_pcm_bytes >= MAX_DICTATION_PCM_BYTES {
                    break;
                }
            }
        }
    }

    if let Ok(tail_bytes) = audio.0.microphone()
        && !tail_bytes.is_empty()
    {
        let rms = pcm16_rms_level(&tail_bytes);
        if let Some(chunk_pcm) = segmenter.push(&tail_bytes, rms, tick_ms) {
            let seq = next_seq;
            next_seq += 1;
            spawn_chunk_task(
                &mut in_flight,
                seq,
                chunk_pcm,
                backend.clone(),
                semaphore.clone(),
                abort.clone(),
                options.retry_base_ms,
            );
        }
    }
    drop(audio);
    hooks.on_mic_level(0.0);

    if let Some(tail_pcm) = segmenter.flush() {
        let seq = next_seq;
        spawn_chunk_task(
            &mut in_flight,
            seq,
            tail_pcm,
            backend.clone(),
            semaphore.clone(),
            abort.clone(),
            options.retry_base_ms,
        );
    }

    if !in_flight.is_empty() {
        hooks.on_phase(Phase::Finishing);
    }
    while !in_flight.is_empty() {
        tokio::select! {
            biased;
            () = abort.cancelled() => {
                in_flight.abort_all();
                return Ok(());
            }
            Some(joined) = in_flight.join_next() => {
                if let Ok((seq, outcome)) = joined {
                    if let Err(ref err) = outcome {
                        tracing::warn!(seq, error = %err, "MOSS ASR chunk transcription failed");
                    }
                    let (committed, partial) = aggregator.record(seq, outcome);
                    hooks.on_transcript(committed, partial);
                }
            }
        }
    }

    let raw = aggregator.finish()?;
    if raw.trim().is_empty() {
        return Ok(());
    }
    hooks.on_phase(Phase::Polishing);
    if let Some((raw_text, polished)) = polish_with_fallback(backend.as_ref(), &raw, &abort).await {
        hooks.on_polished(raw_text, polished);
    }
    Ok(())
}

enum TranscriptUpdate {
    Partial(String),
    Done(String),
}

struct StreamHooks<R, M, T> {
    ready: R,
    on_mic_level: M,
    on_transcript: T,
}

struct AsrMossHandler<A: CaptureAudio, R, M, T> {
    audio: StopGuard<A>,
    hooks: StreamHooks<R, M, T>,
}

impl<A, R, M, T> MossHandler for AsrMossHandler<A, R, M, T>
where
    A: CaptureAudio,
    R: Fn() + Send,
    M: FnMut(f64) + Send,
    T: FnMut(TranscriptUpdate) + Send,
{
    const LABEL: &'static str = "MOSS ASR";

    fn stop_audio(&mut self) {
        self.audio.stop();
    }

    fn on_ready(&mut self, _session_id: &str, _output_pcm_rate: Option<u32>) -> Result<(), WireError> {
        self.audio.start().map_err(WireError::from)
    }

    fn after_ready(&mut self) {
        (self.hooks.ready)();
    }

    fn on_effect(&mut self, effect: Effect) -> Result<(), WireError> {
        match effect {
            Effect::InputTranscript { text, is_final: false, .. } => {
                if !text.is_empty() && text.len() <= 16_000 {
                    (self.hooks.on_transcript)(TranscriptUpdate::Partial(text));
                }
            }
            Effect::InputTranscript { text, is_final: true, .. } => {
                if text.len() > 16_000 {
                    return Err("MOSS transcript is too large".into());
                }
                (self.hooks.on_transcript)(TranscriptUpdate::Done(text));
            }
            Effect::Send(_)
            | Effect::Ready { .. }
            | Effect::Warning { .. }
            | Effect::Closing { .. }
            | Effect::Play { .. }
            | Effect::Flush
            | Effect::SpeechStarted
            | Effect::ResponseEnded { .. }
            | Effect::ToolCall(_)
            | Effect::ToolCancelled { .. }
            | Effect::DelegationEvent(_)
            | Effect::OutputTranscript { .. } => {}
        }
        Ok(())
    }

    fn on_tick(&mut self, _session: &mut Session) -> Result<MossTick, WireError> {
        let mic_bytes = self.audio.microphone()?;
        if !mic_bytes.is_empty() {
            (self.hooks.on_mic_level)(pcm16_rms_level(&mic_bytes));
        }
        Ok(MossTick {
            mic_bytes,
            ..MossTick::default()
        })
    }
}

async fn stream_session<A, R, M, T>(
    writer: LiveWriter,
    reader: LiveReader,
    setup: Setup,
    audio: A,
    cancel: CancellationToken,
    hooks: StreamHooks<R, M, T>,
) -> Result<(), VoiceSessionError>
where
    A: CaptureAudio,
    R: Fn() + Send,
    M: FnMut(f64) + Send,
    T: FnMut(TranscriptUpdate) + Send,
{
    let mut handler = AsrMossHandler {
        audio: StopGuard(audio),
        hooks,
    };
    match run_moss_session(writer, reader, setup, cancel, None, &mut handler).await {
        Ok(_) | Err(WireError::Cancelled) => Ok(()),
        Err(WireError::Failed(err)) => Err(VoiceSessionError::Wire(err)),
    }
}

#[cfg(test)]
mod tests {
    use std::collections::VecDeque;
    use std::sync::Arc;
    use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};

    use crate::moss::LiveModel;
    use v_core::sync::Mutex;

    use super::*;

    fn pcm_tone(ms: usize, amplitude: i16) -> Vec<u8> {
        let mut pcm = vec![0u8; ms * PCM_BYTES_PER_MS];
        let sample = amplitude.to_le_bytes();
        for chunk in pcm.as_chunks_mut::<2>().0 {
            *chunk = sample;
        }
        pcm
    }

    struct StubLine;
    impl LiveVoiceLine for StubLine {
        fn setup(&self) -> Setup {
            Setup::dictation(LiveModel::Live)
        }
        fn bearer_token(&self) -> &str {
            "test-key"
        }
        fn take_outgoing(&self) -> Option<tokio::sync::mpsc::Receiver<super::super::ports::LiveVoiceOutbound>> {
            None
        }
        fn on_ready(&self) {}
        fn on_tool_call(&self, _call: crate::moss::ToolCall) {}
    }

    struct StubVoicePort {
        transcribe_ready: bool,
        live_ready: bool,
    }

    impl LiveVoicePort for StubVoicePort {
        fn grant(&self) -> Result<vibevalley_protocol::VoiceGrant, ApiError> {
            Err(ApiError::new(BizCode::VoiceUnavailable, "unused"))
        }
        fn moss_line(&self) -> Result<Box<dyn LiveVoiceLine>, ApiError> {
            Err(ApiError::new(BizCode::VoiceUnavailable, "unused"))
        }
        fn asr_line(&self) -> Result<Box<dyn LiveVoiceLine>, ApiError> {
            if self.live_ready {
                Ok(Box::new(StubLine))
            } else {
                Err(ApiError::new(BizCode::VoiceUnavailable, "no live key"))
            }
        }
        fn can_transcribe(&self) -> bool {
            self.transcribe_ready
        }
        fn transcribe_wav(&self, _wav: Vec<u8>) -> BoxFuture<'static, Result<String, ApiError>> {
            Box::pin(async { Ok(String::new()) })
        }
        fn polish_transcript(&self, raw: String) -> BoxFuture<'static, Result<String, ApiError>> {
            Box::pin(async move { Ok(raw) })
        }
        fn start(&self, _channel: &str, _uid: &str) -> Result<vibevalley_protocol::VoiceCall, ApiError> {
            Err(ApiError::new(BizCode::VoiceUnavailable, "unused"))
        }
        fn heard(&self, _agent_id: &str, _text: &str, _turn: Option<&str>) -> Result<(), ApiError> {
            Ok(())
        }
        fn said(&self, _agent_id: &str, _text: &str) -> Result<(), ApiError> {
            Ok(())
        }
        fn stop(&self, _agent_id: &str) {}
    }

    #[test]
    fn route_prefers_dedicated_transcription_over_moss_live() {
        let both = StubVoicePort {
            transcribe_ready: true,
            live_ready: true,
        };
        assert!(matches!(choose_route(&both), Ok(RoutePlan::Chunked)));

        let live_only = StubVoicePort {
            transcribe_ready: false,
            live_ready: true,
        };
        assert!(matches!(choose_route(&live_only), Ok(RoutePlan::Stream(_))));

        let neither = StubVoicePort {
            transcribe_ready: false,
            live_ready: false,
        };
        assert_eq!(choose_route(&neither).err().map(|e| e.to_string()).as_deref(), Some("no live key"));
    }

    #[test]
    fn chunk_segmenter_cuts_on_vad_pause_and_max_window_and_skips_pure_silence() {
        let mut seg = ChunkSegmenter::default();

        // 5 seconds of pure silence never emits a chunk.
        for _ in 0..25 {
            assert!(seg.push(&pcm_tone(200, 0), 0.0, 200).is_none());
        }
        assert!(seg.flush().is_none());

        // Speech for 1.2s followed by 460ms of silence cuts cleanly on VAD pause.
        for _ in 0..6 {
            assert!(seg.push(&pcm_tone(200, 4_096), 0.5, 200).is_none());
        }
        assert!(seg.push(&pcm_tone(200, 0), 0.0, 200).is_none());
        assert!(seg.push(&pcm_tone(200, 0), 0.0, 200).is_none());
        let cut = seg.push(&pcm_tone(60, 0), 0.0, 60).expect("pause cut");
        assert!(cut.len() >= MIN_PAUSE_CUT_BYTES);

        // Continuous speech without pauses cuts at MAX_CHUNK_BYTES (4.5s).
        let mut max_cut = None;
        for _ in 0..10 {
            if let Some(chunk) = seg.push(&pcm_tone(500, 4_096), 0.5, 500) {
                max_cut = Some(chunk);
                break;
            }
        }
        assert!(max_cut.is_some_and(|c| c.len() >= MAX_CHUNK_BYTES));

        // Short tail flushes on stop.
        assert!(seg.push(&pcm_tone(300, 4_096), 0.5, 300).is_none());
        assert!(seg.flush().is_some_and(|c| c.len() == 300 * PCM_BYTES_PER_MS));
    }

    #[test]
    fn calibrated_pcm_level_preserves_soft_speech_through_vad_and_drops_quiet_room_noise() {
        let mut seg = ChunkSegmenter::default();
        let quiet_frame = pcm_tone(500, 40); // ~0.0012 raw RMS -> gated at 0.0
        let quiet_level = pcm16_rms_level(&quiet_frame);
        assert_eq!(quiet_level, 0.0);
        for _ in 0..12 {
            assert!(seg.push(&quiet_frame, quiet_level, 500).is_none());
        }
        assert!(!seg.has_speech);

        // Soft speech (~0.0055 raw RMS) over 4.6s must set has_speech and emit a chunk at MAX_CHUNK_BYTES instead of draining.
        let soft_frame = pcm_tone(500, 180);
        let soft_level = pcm16_rms_level(&soft_frame);
        assert!(soft_level >= VAD_SPEECH_RMS, "soft speech level {soft_level} below VAD {VAD_SPEECH_RMS}");
        let mut emitted = None;
        for _ in 0..10 {
            if let Some(chunk) = seg.push(&soft_frame, soft_level, 500) {
                emitted = Some(chunk);
                break;
            }
        }
        assert!(emitted.is_some_and(|c| c.len() >= MAX_CHUNK_BYTES));
    }

    #[test]
    fn smooth_mic_level_has_fast_attack_and_smooth_release() {
        let onset = smooth_mic_level(0.0, 0.6);
        assert!((onset - 0.6).abs() < 1e-6);

        let attack = smooth_mic_level(0.2, 0.8);
        assert!(attack > 0.6, "fast attack should jump toward peak, got {attack}");

        let release = smooth_mic_level(0.8, 0.0);
        assert!(release > 0.4 && release < 0.8, "smooth release should decay gradually, got {release}");

        let floor = smooth_mic_level(0.02, 0.0);
        assert_eq!(floor, 0.0);
    }

    #[test]
    fn chunk_aggregator_orders_out_of_order_chunks_and_tolerates_single_chunk_failure() {
        let mut agg = ChunkAggregator::default();
        // Chunk 1 arrives before chunk 0 -> shows in ahead preview (`partial`).
        let (committed, partial) = agg.record(1, Ok("the logs".into()));
        assert_eq!(committed, "");
        assert_eq!(partial, "the logs");

        // Chunk 0 arrives -> both commit in strict order.
        let (committed, partial) = agg.record(0, Ok("Check".into()));
        assert_eq!(committed, "Check the logs");
        assert_eq!(partial, "");

        // Chunk 2 fails permanently, chunk 3 succeeds -> chunk 3 commits once 2 is marked failed.
        let (committed, partial) = agg.record(3, Ok("now".into()));
        assert_eq!(committed, "Check the logs");
        assert_eq!(partial, "now");
        let (committed, partial) = agg.record(2, Err(VoiceSessionError::Wire("timeout".into())));
        assert_eq!(committed, "Check the logs now");
        assert_eq!(partial, "");
        assert_eq!(agg.finish().unwrap(), "Check the logs now");

        // All chunks failing surfaces the error.
        let mut failed_all = ChunkAggregator::default();
        failed_all.record(0, Err(VoiceSessionError::Wire("network down".into())));
        assert_eq!(failed_all.finish().unwrap_err().to_string(), "network down");

        // An empty silent chunk followed by a failing speech chunk still surfaces the error.
        let mut empty_then_fail = ChunkAggregator::default();
        empty_then_fail.record(0, Ok(String::new()));
        empty_then_fail.record(1, Err(VoiceSessionError::Wire("model rejected".into())));
        assert_eq!(empty_then_fail.finish().unwrap_err().to_string(), "model rejected");
    }

    struct ScriptedCapture {
        frames: VecDeque<Vec<u8>>,
        stop_capture: Option<CancellationToken>,
        stop_after_empty: bool,
        stopped: Arc<AtomicBool>,
    }

    impl Stoppable for ScriptedCapture {
        fn stop(&mut self) {
            self.stopped.store(true, Ordering::SeqCst);
        }
    }

    impl CaptureAudio for ScriptedCapture {
        fn start(&mut self) -> Result<(), AudioDeviceError> {
            Ok(())
        }

        fn microphone(&mut self) -> Result<Vec<u8>, AudioDeviceError> {
            if let Some(frame) = self.frames.pop_front() {
                return Ok(frame);
            }
            if self.stop_after_empty
                && let Some(stop) = self.stop_capture.take()
            {
                stop.cancel();
            }
            Ok(vec![])
        }
    }

    struct ScriptedAsrBackend {
        chunk_calls: AtomicUsize,
        fail_first_attempts: usize,
        chunk_replies: Mutex<VecDeque<String>>,
        polish_reply: Mutex<Option<Result<String, ApiError>>>,
        polish_started: Arc<tokio::sync::Notify>,
        polish_release: Arc<tokio::sync::Notify>,
    }

    impl AsrBackend for ScriptedAsrBackend {
        fn transcribe_wav(&self, wav: Vec<u8>) -> BoxFuture<'static, Result<String, ApiError>> {
            assert!(wav.starts_with(b"RIFF"));
            let call_idx = self.chunk_calls.fetch_add(1, Ordering::SeqCst);
            if call_idx < self.fail_first_attempts {
                return Box::pin(async { Err(ApiError::new(BizCode::VoiceCallFailed, "transient error")) });
            }
            let text = self.chunk_replies.lock().pop_front().unwrap_or_default();
            Box::pin(async move { Ok(text) })
        }

        fn polish_transcript(&self, raw: String) -> BoxFuture<'static, Result<String, ApiError>> {
            let reply = self.polish_reply.lock().take();
            let started = self.polish_started.clone();
            let release = self.polish_release.clone();
            Box::pin(async move {
                started.notify_one();
                release.notified().await;
                reply.unwrap_or(Ok(raw))
            })
        }
    }

    #[derive(Default)]
    struct RecordedHooks {
        phases: Vec<Phase>,
        transcripts: Vec<(String, String)>,
        polished: Option<(String, String)>,
    }

    impl ChunkHooks for RecordedHooks {
        fn on_phase(&mut self, phase: Phase) {
            self.phases.push(phase);
        }
        fn on_mic_level(&mut self, _level: f64) {}
        fn on_transcript(&mut self, committed: String, partial: String) {
            self.transcripts.push((committed, partial));
        }
        fn on_polished(&mut self, raw: String, polished: String) {
            self.polished = Some((raw, polished));
        }
    }

    #[tokio::test]
    async fn chunked_asr_retries_transient_failure_streams_progressively_and_polishes() {
        let stop_capture = CancellationToken::new();
        let abort = CancellationToken::new();
        let stopped = Arc::new(AtomicBool::new(false));

        // Chunk 0: 1.4s speech + 500ms pause -> emits while recording.
        // Chunk 1: 400ms speech tail -> flushed on stop.
        let mut frames = VecDeque::new();
        frames.push_back(pcm_tone(1_400, 4_096));
        frames.push_back(pcm_tone(500, 0));
        frames.push_back(pcm_tone(400, 4_096));

        let capture = ScriptedCapture {
            frames,
            stop_capture: Some(stop_capture.clone()),
            stop_after_empty: true,
            stopped: stopped.clone(),
        };

        let polish_started = Arc::new(tokio::sync::Notify::new());
        let polish_release = Arc::new(tokio::sync::Notify::new());
        let backend = Arc::new(ScriptedAsrBackend {
            chunk_calls: AtomicUsize::new(0),
            fail_first_attempts: 2, // Chunk 0 fails twice transiently and succeeds on 3rd attempt.
            chunk_replies: Mutex::new(VecDeque::from(["呃那个 我想".to_string(), "看一下日志".to_string()])),
            polish_reply: Mutex::new(Some(Ok("我想看一下日志。".to_string()))),
            polish_started: polish_started.clone(),
            polish_release: polish_release.clone(),
        });

        let release_task = {
            let polish_started = polish_started.clone();
            let polish_release = polish_release.clone();
            v_core::task::spawn(async move {
                polish_started.notified().await;
                polish_release.notify_one();
            })
        };

        let mut hooks = RecordedHooks::default();
        run_chunked_with(
            capture,
            backend.clone(),
            (stop_capture, abort),
            ChunkRunOptions {
                tick_interval: Duration::from_millis(10),
                retry_base_ms: 1,
            },
            &mut hooks,
        )
        .await
        .unwrap();
        release_task.await.unwrap();

        assert!(stopped.load(Ordering::SeqCst));
        // 2 failed attempts + 1 success for chunk 0 + 1 success for chunk 1 = 4 calls.
        assert_eq!(backend.chunk_calls.load(Ordering::SeqCst), 4);
        assert_eq!(hooks.phases, vec![Phase::Listening, Phase::Finishing, Phase::Polishing]);
        assert!(hooks.transcripts.iter().any(|(c, _)| c == "呃那个 我想"));
        assert_eq!(hooks.polished, Some(("呃那个 我想看一下日志".to_string(), "我想看一下日志。".to_string())));
    }

    #[tokio::test]
    async fn chunked_asr_preserves_raw_transcript_when_polish_fails_or_non_retryable() {
        let stop_capture = CancellationToken::new();
        let abort = CancellationToken::new();
        let capture = ScriptedCapture {
            frames: VecDeque::from([pcm_tone(400, 4_096)]),
            stop_capture: Some(stop_capture.clone()),
            stop_after_empty: true,
            stopped: Arc::new(AtomicBool::new(false)),
        };

        let polish_started = Arc::new(tokio::sync::Notify::new());
        let polish_release = Arc::new(tokio::sync::Notify::new());
        let backend = Arc::new(ScriptedAsrBackend {
            chunk_calls: AtomicUsize::new(0),
            fail_first_attempts: 0,
            chunk_replies: Mutex::new(VecDeque::from(["raw chunk text".to_string()])),
            polish_reply: Mutex::new(Some(Err(ApiError::new(BizCode::VoiceCallFailed, "polish failed")))),
            polish_started: polish_started.clone(),
            polish_release: polish_release.clone(),
        });

        let release_task = v_core::task::spawn(async move {
            polish_started.notified().await;
            polish_release.notify_one();
        });

        let mut hooks = RecordedHooks::default();
        run_chunked_with(
            capture,
            backend,
            (stop_capture, abort),
            ChunkRunOptions {
                tick_interval: Duration::from_millis(10),
                retry_base_ms: 1,
            },
            &mut hooks,
        )
        .await
        .unwrap();
        release_task.await.unwrap();

        assert_eq!(hooks.polished, Some(("raw chunk text".to_string(), "raw chunk text".to_string())));

        // Non-retryable VoiceUnavailable does NOT retry.
        struct NonRetryableBackend(AtomicUsize);
        impl AsrBackend for NonRetryableBackend {
            fn transcribe_wav(&self, _wav: Vec<u8>) -> BoxFuture<'static, Result<String, ApiError>> {
                self.0.fetch_add(1, Ordering::SeqCst);
                Box::pin(async { Err(ApiError::new(BizCode::VoiceUnavailable, "missing key")) })
            }
            fn polish_transcript(&self, raw: String) -> BoxFuture<'static, Result<String, ApiError>> {
                Box::pin(async move { Ok(raw) })
            }
        }
        let non_retry = NonRetryableBackend(AtomicUsize::new(0));
        let err = transcribe_chunk_with_retry(&non_retry, vec![0; 48], &CancellationToken::new(), 1)
            .await
            .unwrap_err();
        assert_eq!(err.to_string(), "missing key");
        assert_eq!(non_retry.0.load(Ordering::SeqCst), 1);
    }

    struct SyntheticCapture {
        started: Arc<AtomicBool>,
        sent: bool,
    }

    impl Stoppable for SyntheticCapture {
        fn stop(&mut self) {
            self.started.store(false, Ordering::SeqCst);
        }
    }

    impl CaptureAudio for SyntheticCapture {
        fn start(&mut self) -> Result<(), AudioDeviceError> {
            self.started.store(true, Ordering::SeqCst);
            Ok(())
        }

        fn microphone(&mut self) -> Result<Vec<u8>, AudioDeviceError> {
            if self.sent {
                Ok(vec![])
            } else {
                self.sent = true;
                let mut pcm = vec![0u8; 640];
                let sample = 4_096_i16.to_le_bytes();
                for chunk in pcm.as_chunks_mut::<2>().0 {
                    *chunk = sample;
                }
                Ok(pcm)
            }
        }
    }

    #[tokio::test]
    async fn ws_asr_session_streams_audio_and_tracks_partial_and_final_transcripts() {
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();
        let started = Arc::new(AtomicBool::new(false));
        let server_started = started.clone();
        let server = v_core::task::spawn(async move {
            let (tcp, _) = listener.accept().await.unwrap();
            let mut socket = v_net::ws::accept(tcp).await.unwrap();
            let attach = socket.recv().await.unwrap().unwrap().into_text().unwrap();
            let attach_json: serde_json::Value = serde_json::from_str(&attach).unwrap();
            assert_eq!(attach_json["action"], "attach_session");
            assert_eq!(attach_json["delegation"]["type"], "none");
            assert!(!server_started.load(Ordering::SeqCst));
            socket
                .send_text(r#"{"action":"session_attached","data":{"session_id":"asr-1","memory_scope":"session","delegation":"none"}}"#)
                .await
                .unwrap();
            let update = socket.recv().await.unwrap().unwrap().into_text().unwrap();
            assert_eq!(serde_json::from_str::<serde_json::Value>(&update).unwrap()["action"], "session.update");
            socket.send_text(r#"{"action":"session.updated","data":{}}"#).await.unwrap();
            let media_cfg = socket.recv().await.unwrap().unwrap().into_text().unwrap();
            assert_eq!(serde_json::from_str::<serde_json::Value>(&media_cfg).unwrap()["action"], "media.configure");
            socket.send_text(r#"{"action":"media.configured","data":{}}"#).await.unwrap();
            for action in ["media.mode", "mic_state"] {
                let msg = socket.recv().await.unwrap().unwrap().into_text().unwrap();
                assert_eq!(serde_json::from_str::<serde_json::Value>(&msg).unwrap()["action"], action);
            }
            let audio = socket.recv().await.unwrap().unwrap().into_bytes().unwrap();
            assert_eq!(audio.len(), 641);
            assert_eq!(audio[0], 0);
            socket
                .send_text(r#"{"action":"input.transcript.updated","data":{"text":"你好","turn":1}}"#)
                .await
                .unwrap();
            socket
                .send_text(r#"{"action":"input.transcript.updated","data":{"text":"你好世","turn":1}}"#)
                .await
                .unwrap();
            socket
                .send_text(r#"{"action":"input.transcript.done","data":{"text":"你好世界","turn":1}}"#)
                .await
                .unwrap();
            socket.send_text(r#"{"action":"session.closing"}"#).await.unwrap();
        });

        let cancel = CancellationToken::new();
        let (writer, reader) = connect(&format!("ws://{addr}"), &v_core::core::Secret::new("sk-test"), &cancel).await.unwrap();
        let mut updates = Vec::new();
        let mut levels = Vec::new();
        stream_session(
            writer,
            reader,
            Setup::dictation(LiveModel::Live),
            SyntheticCapture {
                started: started.clone(),
                sent: false,
            },
            cancel,
            StreamHooks {
                ready: || {},
                on_mic_level: |lvl| levels.push(lvl),
                on_transcript: |upd| updates.push(upd),
            },
        )
        .await
        .unwrap();
        server.await.unwrap();
        assert!(!started.load(Ordering::SeqCst));
        assert!(levels.iter().any(|l| *l > 0.4));
        assert_eq!(updates.len(), 3);
        assert!(matches!(&updates[0], TranscriptUpdate::Partial(p) if p == "你好"));
        assert!(matches!(&updates[1], TranscriptUpdate::Partial(p) if p == "你好世"));
        assert!(matches!(&updates[2], TranscriptUpdate::Done(d) if d == "你好世界"));
    }

    #[test]
    fn append_transcript_joins_segments_cleanly() {
        let mut out = String::new();
        append_segment(&mut out, "hello");
        append_segment(&mut out, "world");
        assert_eq!(out, "hello world");
        let mut zh = String::new();
        append_segment(&mut zh, "你好");
        append_segment(&mut zh, "世界");
        assert_eq!(zh, "你好世界");
    }
}
