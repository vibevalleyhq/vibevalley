//! Shared single-owner audio/voice session slot, RAII stop guard, and MOSS realtime WebSocket driver
//! used across `live_voice`, `voice_asr`, and `speech_audio`.

use std::future::Future;
use std::ops::{Deref, DerefMut};
use std::pin::Pin;
use std::time::Duration;

use super::audio_device::AudioDeviceError;
use super::ports::LiveVoiceOutbound;
use crate::moss::{Effect, Error as RealtimeError, Incoming, LiveFrame, LiveReader, LiveWriter, SETUP_TIMEOUT, Session, Setup, connect};
use tokio::sync::{mpsc, watch};
use v_core::core::fault::{ErrorClass, Reportable};
use v_core::sync::{CancellationToken, Mutex};
use v_core::task::{TaskGroup, Ticker};
use vibevalley_protocol::ApiError;

/// Domain error for live voice call, dictation ASR, and streamed TTS speech sessions.
#[derive(Debug, thiserror::Error)]
pub enum VoiceSessionError {
    #[error("{0}")]
    InvalidOwner(&'static str),
    #[error("{0}")]
    AlreadyActive(&'static str),
    #[error(transparent)]
    Audio(#[from] AudioDeviceError),
    #[error("{}", .0.message)]
    Host(#[from] ApiError),
    #[error("{0}")]
    TaskCancelled(&'static str),
    #[error("dictation aborted")]
    Aborted,
    #[error("{0}")]
    Wire(String),
    #[error("speech stream ended without completion")]
    SpeechStreamEnded,
    #[error("invalid speech PCM format")]
    InvalidSpeechFormat,
    #[error("speech audio arrived before its format")]
    AudioBeforeFormat,
    #[error("invalid or out-of-order speech audio")]
    InvalidSpeechAudio,
    #[error("speech chunk contains an incomplete sample frame")]
    IncompleteSampleFrame,
    #[error("speech completed without a format")]
    SpeechDoneWithoutFormat,
    #[error("speech generation failed")]
    SpeechGenerationFailed,
    #[error(transparent)]
    Json(#[from] serde_json::Error),
    #[error(transparent)]
    IntConversion(#[from] std::num::TryFromIntError),
    #[error(transparent)]
    Base64(#[from] base64::DecodeError),
}

impl Reportable for VoiceSessionError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::InvalidOwner(_)
            | Self::InvalidSpeechFormat
            | Self::AudioBeforeFormat
            | Self::InvalidSpeechAudio
            | Self::IncompleteSampleFrame
            | Self::SpeechDoneWithoutFormat
            | Self::Json(_)
            | Self::IntConversion(_)
            | Self::Base64(_) => ErrorClass::InvalidInput,
            Self::AlreadyActive(_) => ErrorClass::Conflict,
            Self::Audio(err) => err.error_class(),
            Self::TaskCancelled(_) | Self::Aborted | Self::Wire(_) | Self::SpeechStreamEnded => ErrorClass::Unavailable,
            Self::Host(_) | Self::SpeechGenerationFailed => ErrorClass::Internal,
        }
    }
}

/// Two-stage cancellation hierarchy for audio sessions:
/// cancelling `stop` requests a graceful stop (finishing in-flight work);
/// cancelling `abort` cancels both `abort` and its child `stop` immediately.
#[derive(Clone)]
pub(crate) struct CancelPair {
    pub(crate) stop: CancellationToken,
    pub(crate) abort: CancellationToken,
}

struct SlotInner<S> {
    state: S,
    stop: Option<CancellationToken>,
    abort: Option<CancellationToken>,
    owner: String,
}

impl<S: Default> Default for SlotInner<S> {
    fn default() -> Self {
        Self {
            state: S::default(),
            stop: None,
            abort: None,
            owner: String::new(),
        }
    }
}

/// Process-wide single-owner audio session slot backed by a [`TaskGroup`] and idle notifier.
pub(crate) struct OwnerSlot<S> {
    inner: Mutex<SlotInner<S>>,
    tasks: TaskGroup,
    idle: watch::Sender<u64>,
}

impl<S: Default> OwnerSlot<S> {
    pub(crate) fn new() -> Self {
        Self {
            inner: Mutex::new(SlotInner::default()),
            tasks: TaskGroup::new(),
            idle: watch::channel(0).0,
        }
    }
}

impl<S: Clone + Default + Send + 'static> OwnerSlot<S> {
    pub(crate) fn state(&self, owner: &str) -> S {
        let current = self.inner.lock();
        if current.owner == owner { current.state.clone() } else { S::default() }
    }

    pub(crate) fn is_idle(&self, pred: impl FnOnce(&S) -> bool) -> bool {
        pred(&self.inner.lock().state)
    }

    pub(crate) fn with_state<R>(&self, f: impl FnOnce(&mut S) -> R) -> R {
        f(&mut self.inner.lock().state)
    }

    pub(crate) fn update_owned(&self, owner: &str, f: impl FnOnce(&mut S)) -> S {
        let mut current = self.inner.lock();
        if current.owner != owner {
            return S::default();
        }
        f(&mut current.state);
        current.state.clone()
    }

    pub(crate) fn subscribe_idle(&self) -> watch::Receiver<u64> {
        self.idle.subscribe()
    }

    #[allow(clippy::too_many_arguments)]
    pub(crate) fn try_start<T, Fut>(
        &'static self,
        owner: String,
        conflict_msg: &'static str,
        is_idle: impl FnOnce(&S) -> bool,
        prepare: impl FnOnce() -> Result<T, VoiceSessionError>,
        init_state: impl FnOnce() -> S,
        run: impl FnOnce(T, CancelPair) -> Fut + Send + 'static,
        finish: impl FnOnce(&mut S, Result<(), VoiceSessionError>) + Send + 'static,
    ) -> Result<S, VoiceSessionError>
    where
        T: Send + 'static,
        Fut: Future<Output = Result<(), VoiceSessionError>> + Send + 'static,
    {
        let mut current = self.inner.lock();
        if !is_idle(&current.state) {
            if current.owner == owner {
                return Ok(current.state.clone());
            }
            return Err(VoiceSessionError::AlreadyActive(conflict_msg));
        }
        let prepared = prepare()?;
        let abort = self.tasks.child_token();
        let stop = abort.child_token();
        current.state = init_state();
        current.stop = Some(stop.clone());
        current.abort = Some(abort.clone());
        current.owner = owner;
        let initial = current.state.clone();
        drop(current);

        self.tasks.spawn(async move {
            let result = run(prepared, CancelPair { stop, abort }).await;
            {
                let mut current = self.inner.lock();
                finish(&mut current.state, result);
                current.stop = None;
                current.abort = None;
            }
            self.idle.send_modify(|seq| *seq = seq.wrapping_add(1));
        });
        Ok(initial)
    }

    /// Single-stage stop: cancels `abort` (which also cancels its child `stop`).
    pub(crate) fn stop(&self, owner: Option<&str>, on_stop: impl FnOnce(&mut S)) -> S {
        let mut current = self.inner.lock();
        if owner.is_some_and(|id| id != current.owner) {
            return S::default();
        }
        current.stop = None;
        if let Some(abort) = current.abort.take() {
            on_stop(&mut current.state);
            abort.cancel();
        }
        current.state.clone()
    }

    /// Two-stage stop: `owner == None` forces immediate abort; matching `owner` cancels graceful
    /// `stop` first and escalates to `abort` on a second stop call.
    pub(crate) fn stop_staged(
        &self,
        owner: Option<&str>,
        is_idle: impl FnOnce(&S) -> bool,
        on_graceful: impl FnOnce(&mut S),
        on_force: impl FnOnce(&mut S),
    ) -> S {
        let mut current = self.inner.lock();
        if owner.is_some_and(|id| id != current.owner) {
            return S::default();
        }
        if owner.is_none() {
            current.stop = None;
            if let Some(abort) = current.abort.take() {
                abort.cancel();
            }
            if !is_idle(&current.state) {
                on_force(&mut current.state);
            }
            return current.state.clone();
        }
        if let Some(stop) = current.stop.take() {
            on_graceful(&mut current.state);
            stop.cancel();
        } else if let Some(abort) = current.abort.take() {
            abort.cancel();
        }
        current.state.clone()
    }
}

/// RAII stop guard ensuring CoreAudio capture/playback is always torn down on exit or unwind.
pub(crate) trait Stoppable {
    fn stop(&mut self);
}

pub(crate) struct StopGuard<T: Stoppable>(pub(crate) T);

impl<T: Stoppable> Deref for StopGuard<T> {
    type Target = T;
    fn deref(&self) -> &T {
        &self.0
    }
}

impl<T: Stoppable> DerefMut for StopGuard<T> {
    fn deref_mut(&mut self) -> &mut T {
        &mut self.0
    }
}

impl<T: Stoppable> Drop for StopGuard<T> {
    fn drop(&mut self) {
        self.0.stop();
    }
}

#[derive(Debug)]
pub(crate) enum WireError {
    Cancelled,
    Failed(String),
}

impl From<String> for WireError {
    fn from(error: String) -> Self {
        Self::Failed(error)
    }
}

impl From<&str> for WireError {
    fn from(error: &str) -> Self {
        Self::Failed(error.into())
    }
}

impl From<AudioDeviceError> for WireError {
    fn from(error: AudioDeviceError) -> Self {
        Self::Failed(error.to_string())
    }
}

pub(crate) trait LiveSink: Send {
    fn send_event<'a>(&'a mut self, event: &'a LiveFrame) -> Pin<Box<dyn Future<Output = Result<(), WireError>> + Send + 'a>>;
    fn send_binary<'a>(&'a mut self, frame: Vec<u8>) -> Pin<Box<dyn Future<Output = Result<(), WireError>> + Send + 'a>>;
    fn close(self) -> Pin<Box<dyn Future<Output = ()> + Send>>;
}

pub(crate) trait LiveSource: Send {
    fn recv<'a>(&'a mut self) -> Pin<Box<dyn Future<Output = Result<Incoming, WireError>> + Send + 'a>>;
}

impl LiveSink for LiveWriter {
    fn send_event<'a>(&'a mut self, event: &'a LiveFrame) -> Pin<Box<dyn Future<Output = Result<(), WireError>> + Send + 'a>> {
        Box::pin(async move { self.send(event).await.map_err(|e| WireError::Failed(e.to_string())) })
    }

    fn send_binary<'a>(&'a mut self, frame: Vec<u8>) -> Pin<Box<dyn Future<Output = Result<(), WireError>> + Send + 'a>> {
        Box::pin(async move { self.send_binary(frame).await.map_err(|e| WireError::Failed(e.to_string())) })
    }

    fn close(self) -> Pin<Box<dyn Future<Output = ()> + Send>> {
        Box::pin(self.close())
    }
}

impl LiveSource for LiveReader {
    fn recv<'a>(&'a mut self) -> Pin<Box<dyn Future<Output = Result<Incoming, WireError>> + Send + 'a>> {
        Box::pin(async move { self.recv().await.map_err(|e| WireError::Failed(e.to_string())) })
    }
}

pub(crate) async fn send_event_or_cancel<W: LiveSink>(writer: &mut W, cancel: &CancellationToken, event: &LiveFrame) -> Result<(), WireError> {
    tokio::select! {
        biased;
        () = cancel.cancelled() => Err(WireError::Cancelled),
        res = writer.send_event(event) => res,
    }
}

pub(crate) async fn send_binary_or_cancel<W: LiveSink>(writer: &mut W, cancel: &CancellationToken, frame: Vec<u8>) -> Result<(), WireError> {
    tokio::select! {
        biased;
        () = cancel.cancelled() => Err(WireError::Cancelled),
        res = writer.send_binary(frame) => res,
    }
}

pub(crate) async fn connect_moss(
    url: &str,
    bearer_token: &str,
    cancel: &CancellationToken,
    label: &'static str,
) -> Result<Option<(LiveWriter, LiveReader)>, WireError> {
    let key = v_core::core::Secret::new(bearer_token);
    match connect(url, &key, cancel).await {
        Ok(pair) => Ok(Some(pair)),
        Err(RealtimeError::Cancelled) => Ok(None),
        Err(err) => {
            tracing::warn!(url = %url, error = %err, "{label} connection failed");
            Err(WireError::Failed(err.to_string()))
        }
    }
}

/// Output of one 20ms MOSS session tick.
#[derive(Default)]
pub(crate) struct MossTick {
    pub(crate) pre_event: Option<LiveFrame>,
    pub(crate) mic_bytes: Vec<u8>,
    pub(crate) post_events: Vec<LiveFrame>,
}

/// Session-specific callbacks plugged into [`run_moss_session`].
pub(crate) trait MossHandler: Send {
    const LABEL: &'static str;

    fn stop_audio(&mut self);
    fn on_ready(&mut self, session_id: &str, output_pcm_rate: Option<u32>) -> Result<(), WireError>;
    fn after_ready(&mut self);
    fn on_effect(&mut self, effect: Effect) -> Result<(), WireError>;
    fn on_tick(&mut self, session: &mut Session) -> Result<MossTick, WireError>;

    fn before_text(&mut self, _session: &mut Session) -> Vec<LiveFrame> {
        Vec::new()
    }

    fn on_audio(&mut self, _session: &mut Session, _bytes: &[u8]) -> Result<Vec<LiveFrame>, WireError> {
        Ok(Vec::new())
    }

    fn on_outbound(&mut self, _session: &mut Session, _msg: LiveVoiceOutbound) -> Option<LiveFrame> {
        None
    }
}

/// Terminal outcome of one WebSocket leg inside [`run_moss_session`].
pub(crate) enum SessionEnd {
    Clean,
    Reconnect { resume_setup: Box<Setup>, reason: String },
}

async fn recv_optional_outbound(rx: &mut Option<&mut mpsc::Receiver<LiveVoiceOutbound>>) -> Option<LiveVoiceOutbound> {
    match rx {
        Some(rx) => rx.recv().await,
        None => std::future::pending().await,
    }
}

/// Shared MOSS realtime WebSocket session loop (setup handshake + timeout, 20ms [`Ticker`],
/// cancel-safe frame dispatch, and reconnectable leg termination).
pub(crate) async fn run_moss_session<W: LiveSink, R: LiveSource, H: MossHandler>(
    mut writer: W,
    mut reader: R,
    setup: Setup,
    cancel: CancellationToken,
    mut outgoing: Option<&mut mpsc::Receiver<LiveVoiceOutbound>>,
    handler: &mut H,
) -> Result<SessionEnd, WireError> {
    let (mut session, first) = Session::new(setup).map_err(|e| WireError::Failed(e.to_string()))?;
    let outcome: Result<SessionEnd, WireError> = async {
        send_event_or_cancel(&mut writer, &cancel, &first).await?;

        let deadline = v_core::task::sleep(SETUP_TIMEOUT);
        tokio::pin!(deadline);
        let mut tick = Ticker::periodic(Duration::from_millis(20));
        let mut tick_count: u64 = 0;
        let mut mic_bytes_window: usize = 0;
        let mut mic_frames_sent_window: usize = 0;
        let mut ws_text_window: usize = 0;
        let mut ws_audio_frames_window: usize = 0;
        let mut ws_audio_bytes_window: usize = 0;

        loop {
            tokio::select! {
                biased;
                () = cancel.cancelled() => return Ok(SessionEnd::Clean),
                _ = &mut deadline, if !session.is_live() => {
                    return Err("MOSS session setup timed out".into());
                }
                next = reader.recv() => match next {
                    Ok(Incoming::Text(raw)) => {
                        ws_text_window += 1;
                        let preview: String = raw.chars().take(180).collect();
                        tracing::debug!(label = H::LABEL, preview = %preview, "moss.ws.rx_text");
                        for ev in handler.before_text(&mut session) {
                            send_event_or_cancel(&mut writer, &cancel, &ev).await?;
                        }
                        let effects = session.on_text(&raw).map_err(|e| WireError::Failed(e.to_string()))?;
                        for effect in effects {
                            match effect {
                                Effect::Send(ev) => send_event_or_cancel(&mut writer, &cancel, &ev).await?,
                                Effect::Ready { session_id, output_pcm_rate } => {
                                    handler.on_ready(&session_id, output_pcm_rate)?;
                                    if cancel.is_cancelled() {
                                        return Ok(SessionEnd::Clean);
                                    }
                                    handler.after_ready();
                                }
                                Effect::Warning { code, message } => {
                                    tracing::warn!(code = %code, message = %message, "{} error event", H::LABEL);
                                }
                                Effect::Closing { code, reason, reconnect } => {
                                    tracing::info!(code = ?code, reason = ?reason, reconnect = ?reconnect, "{} closing", H::LABEL);
                                    if reconnect == Some(true) && session.session_id().is_some() {
                                        return Ok(SessionEnd::Reconnect {
                                            resume_setup: Box::new(session.resume()),
                                            reason: reason.unwrap_or_else(|| "server requested reconnect".to_owned()),
                                        });
                                    }
                                    return Ok(SessionEnd::Clean);
                                }
                                other => handler.on_effect(other)?,
                            }
                        }
                    }
                    Ok(Incoming::Audio(bytes)) => {
                        ws_audio_frames_window += 1;
                        ws_audio_bytes_window += bytes.len();
                        for ev in handler.on_audio(&mut session, &bytes)? {
                            send_event_or_cancel(&mut writer, &cancel, &ev).await?;
                        }
                    }
                    Ok(Incoming::Closed(closed)) => {
                        tracing::info!(label = H::LABEL, closed = ?closed, "moss.ws.closed");
                        let was_live = session.is_live();
                        if was_live
                            && session.session_id().is_some()
                            && matches!(closed, crate::moss::Closed::Dropped | crate::moss::Closed::RetryLater { .. })
                        {
                            return Ok(SessionEnd::Reconnect {
                                resume_setup: Box::new(session.resume()),
                                reason: format!("{closed:?}"),
                            });
                        }
                        if let Some(err) = closed.into_error(was_live) {
                            return Err(WireError::Failed(err));
                        }
                        return Ok(SessionEnd::Clean);
                    }
                    Err(WireError::Failed(err)) if session.is_live() && session.session_id().is_some() => {
                        return Ok(SessionEnd::Reconnect {
                            resume_setup: Box::new(session.resume()),
                            reason: err,
                        });
                    }
                    Err(err) => return Err(err),
                },
                outbound = recv_optional_outbound(&mut outgoing), if session.is_live() => {
                    if let Some(msg) = outbound
                        && let Some(ev) = handler.on_outbound(&mut session, msg)
                    {
                        tracing::info!(label = H::LABEL, "moss.ws.tx_outbound");
                        if let Err(err) = send_event_or_cancel(&mut writer, &cancel, &ev).await {
                            return match err {
                                WireError::Failed(reason) if session.session_id().is_some() => Ok(SessionEnd::Reconnect {
                                    resume_setup: Box::new(session.resume()),
                                    reason,
                                }),
                                other => Err(other),
                            };
                        }
                    }
                }
                _ = tick.tick(), if session.is_live() => {
                    tick_count += 1;
                    let MossTick { pre_event, mic_bytes, post_events } = handler.on_tick(&mut session)?;
                    mic_bytes_window += mic_bytes.len();
                    if let Some(ev) = pre_event
                        && let Err(err) = send_event_or_cancel(&mut writer, &cancel, &ev).await
                    {
                        return match err {
                            WireError::Failed(reason) if session.session_id().is_some() => Ok(SessionEnd::Reconnect {
                                resume_setup: Box::new(session.resume()),
                                reason,
                            }),
                            other => Err(other),
                        };
                    }
                    for tagged in session.push_mic(&mic_bytes) {
                        mic_frames_sent_window += 1;
                        if let Err(err) = send_binary_or_cancel(&mut writer, &cancel, tagged).await {
                            return match err {
                                WireError::Failed(reason) if session.session_id().is_some() => Ok(SessionEnd::Reconnect {
                                    resume_setup: Box::new(session.resume()),
                                    reason,
                                }),
                                other => Err(other),
                            };
                        }
                    }
                    for ev in post_events {
                        if let Err(err) = send_event_or_cancel(&mut writer, &cancel, &ev).await {
                            return match err {
                                WireError::Failed(reason) if session.session_id().is_some() => Ok(SessionEnd::Reconnect {
                                    resume_setup: Box::new(session.resume()),
                                    reason,
                                }),
                                other => Err(other),
                            };
                        }
                    }
                    if tick_count.is_multiple_of(50) {
                        tracing::debug!(
                            label = H::LABEL,
                            sec = tick_count / 50,
                            mic_bytes = mic_bytes_window,
                            mic_ws_frames = mic_frames_sent_window,
                            rx_text = ws_text_window,
                            rx_audio_frames = ws_audio_frames_window,
                            rx_audio_bytes = ws_audio_bytes_window,
                            "moss.pipeline.1s"
                        );
                        mic_bytes_window = 0;
                        mic_frames_sent_window = 0;
                        ws_text_window = 0;
                        ws_audio_frames_window = 0;
                        ws_audio_bytes_window = 0;
                    }
                }
            }
        }
    }
    .await;

    match outcome {
        Ok(SessionEnd::Clean) if cancel.is_cancelled() => {
            handler.stop_audio();
            writer.close().await;
            Ok(SessionEnd::Clean)
        }
        Ok(SessionEnd::Reconnect { resume_setup, reason }) => {
            writer.close().await;
            Ok(SessionEnd::Reconnect { resume_setup, reason })
        }
        Err(WireError::Cancelled) => {
            handler.stop_audio();
            writer.close().await;
            Err(WireError::Cancelled)
        }
        other => other,
    }
}
