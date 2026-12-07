use std::collections::{HashMap, HashSet, VecDeque};
#[cfg(test)]
use std::future::Future;
#[cfg(test)]
use std::pin::Pin;
use std::sync::OnceLock;
use std::time::Duration;

use crate::moss::{AppendStatus, Effect, InboundEvent, LiveFrame, OutboundFrame, Session, ToolCall, pcm16_frames_duration};
#[cfg(test)]
use crate::moss::{Incoming, Setup, connect};
use tokio::sync::mpsc;
use v_core::sync::{CancellationToken, Mutex};
use vibevalley_core::trajectory::project_trajectory;
pub use vibevalley_protocol::HostLiveVoiceState as State;
use vibevalley_protocol::{HostLiveVoicePhase as Phase, HostLiveVoiceTurnPhase as TurnPhase, SessionEvent, SessionEventKind, SessionTrajectoryProjection};

use super::audio_device::{AudioDeviceError, AudioLease, PcmFormat, audio_host, pcm16_rms_level};
use super::ports::{LiveVoiceLine, LiveVoiceOutbound, SharedLiveVoice};
#[cfg(test)]
use super::session::{LiveSink, LiveSource};
use super::session::{MossHandler, MossTick, OwnerSlot, SessionEnd, StopGuard, Stoppable, VoiceSessionError, WireError, connect_moss, run_moss_session};

/// Bounded automatic resume attempts after a live call drops or the server requests reconnect.
const MAX_RECONNECT_ATTEMPTS: u32 = 3;
const RECONNECT_BACKOFF_MS: [u64; 3] = [800, 2_000, 4_000];
/// Consecutive silent unmuted 20ms ticks before surfacing a gentle microphone-check hint (8s).
const SILENT_MIC_WARNING_TICKS: u64 = 400;
/// Idle auto-hangup threshold when neither human speech, AI audio, nor delegations are active (5 min).
const IDLE_HANGUP_TICKS: u64 = 15_000;

fn call() -> &'static OwnerSlot<State> {
    static CALL: OnceLock<OwnerSlot<State>> = OnceLock::new();
    CALL.get_or_init(OwnerSlot::new)
}

fn user_say_slot() -> &'static Mutex<Option<mpsc::Sender<String>>> {
    static TX: OnceLock<Mutex<Option<mpsc::Sender<String>>>> = OnceLock::new();
    TX.get_or_init(|| Mutex::new(None))
}

struct UserSayGuard;
impl Drop for UserSayGuard {
    fn drop(&mut self) {
        *user_say_slot().lock() = None;
    }
}

pub fn state(owner: &str) -> State {
    if owner.is_empty() {
        call().with_state(|s| s.clone())
    } else {
        call().state(owner)
    }
}

pub fn start(voice: SharedLiveVoice, owner: String) -> Result<State, VoiceSessionError> {
    if owner.is_empty() || owner.len() > 128 {
        return Err(VoiceSessionError::InvalidOwner("voice call requires an owner ID"));
    }
    call().try_start(
        owner,
        "a voice call is already open",
        |s| s.phase == Phase::Idle,
        || Ok(voice),
        || State {
            phase: Phase::Connecting,
            turn_phase: TurnPhase::Idle,
            ..State::default()
        },
        |voice, cancel| run(voice, cancel.abort),
        |s, result| {
            s.phase = Phase::Idle;
            s.turn_phase = TurnPhase::Idle;
            s.muted = false;
            s.mic_level = 0.0;
            s.reconnect_attempt = 0;
            s.mic_silent_warning = false;
            s.problem = result.err().map(|e| e.to_string());
        },
    )
}

pub fn stop(owner: Option<&str>) -> State {
    let owner = owner.filter(|id| !id.is_empty());
    call().stop(owner, |s| {
        s.phase = Phase::Stopping;
        s.turn_phase = TurnPhase::Idle;
    })
}

pub fn mute(owner: &str, muted: bool) -> State {
    if owner.is_empty() {
        call().with_state(|s| {
            s.muted = muted;
            if muted {
                s.mic_level = 0.0;
                s.mic_silent_warning = false;
            }
            s.clone()
        })
    } else {
        call().update_owned(owner, |s| {
            s.muted = muted;
            if muted {
                s.mic_level = 0.0;
                s.mic_silent_warning = false;
            }
        })
    }
}

/// Injects typed user text / snippet context into the currently active MOSS Live call.
pub fn say(owner: &str, text: &str) -> Result<State, VoiceSessionError> {
    let trimmed = text.trim();
    if trimmed.is_empty() {
        return Ok(state(owner));
    }
    let tx = user_say_slot()
        .lock()
        .clone()
        .ok_or_else(|| VoiceSessionError::Wire("no active MOSS Live call".to_owned()))?;
    tx.try_send(trimmed.to_owned())
        .map_err(|_| VoiceSessionError::Wire("MOSS Live message queue is full".to_owned()))?;
    Ok(state(owner))
}

trait Audio: Stoppable + Send {
    fn start(&mut self, output_sample_rate: u32) -> Result<(), AudioDeviceError>;
    fn microphone(&mut self) -> Result<Vec<u8>, AudioDeviceError>;
    fn append(&mut self, bytes: &[u8]) -> Result<(), AudioDeviceError>;
    fn completed(&self) -> u64;
    fn cut(&mut self, output_sample_rate: u32) -> Result<(), AudioDeviceError>;
}

struct NativeAudio {
    _lease: AudioLease,
}
impl Stoppable for NativeAudio {
    fn stop(&mut self) {
        if let Ok(h) = audio_host() {
            h.capture_stop();
            h.stop_output();
        }
    }
}
impl Audio for NativeAudio {
    fn start(&mut self, output_sample_rate: u32) -> Result<(), AudioDeviceError> {
        audio_host()?.start_call_duplex(PcmFormat {
            sample_rate: output_sample_rate,
            channels: 1,
        })
    }
    fn microphone(&mut self) -> Result<Vec<u8>, AudioDeviceError> {
        audio_host()?.capture_read()
    }
    fn append(&mut self, bytes: &[u8]) -> Result<(), AudioDeviceError> {
        audio_host()?.append_bytes(bytes)
    }
    fn completed(&self) -> u64 {
        audio_host().map(|h| h.completed_frames()).unwrap_or(0)
    }
    fn cut(&mut self, output_sample_rate: u32) -> Result<(), AudioDeviceError> {
        audio_host()?.start_pcm(PcmFormat {
            sample_rate: output_sample_rate,
            channels: 1,
        })
    }
}

async fn run(voice: SharedLiveVoice, cancel: CancellationToken) -> Result<(), VoiceSessionError> {
    if cancel.is_cancelled() {
        return Ok(());
    }
    tokio::select! {
        biased;
        () = cancel.cancelled() => return Ok(()),
        () = async {
            super::speech::preempt_for_call().await;
            super::asr::preempt_for_call().await;
        } => {}
    }
    let setup_voice = voice.clone();
    let setup_cancel = cancel.clone();
    let Some((audio, line, voice_call)) = v_core::task::try_blocking(
        move || -> Result<_, VoiceSessionError> {
            if setup_cancel.is_cancelled() {
                return Ok(None);
            }
            let audio = audio_host()?.reserve_for_call()?;
            if setup_cancel.is_cancelled() {
                return Ok(None);
            }
            let grant = setup_voice.grant()?;
            let line = setup_voice.moss_line()?;
            let voice_call = setup_voice.start(&grant.channel, &grant.uid)?;
            Ok(Some((audio, line, voice_call)))
        },
        || VoiceSessionError::TaskCancelled("MOSS voice setup task cancelled"),
    )
    .await?
    else {
        return Ok(());
    };
    let (user_tx, user_rx) = mpsc::channel(32);
    *user_say_slot().lock() = Some(user_tx);
    let _user_say_guard = UserSayGuard;

    let result: Result<(), WireError> = async {
        if cancel.is_cancelled() {
            return Ok(());
        }
        let mut setup = line.setup();
        let mut outgoing = line.take_outgoing().ok_or("MOSS outgoing channel already taken")?;
        let voice_events = voice.clone();
        let agent_id = voice_call.agent_id.clone();
        let mut handler = CallMossHandler::new(
            NativeAudio { _lease: audio },
            LiveCallHooks {
                voice: &voice_events,
                agent_id: &agent_id,
                line: line.as_ref(),
                log: VoiceTrajectoryLog::default(),
            },
            Some(user_rx),
            true,
        );
        let mut attempt: u32 = 0;

        loop {
            if cancel.is_cancelled() {
                return Ok(());
            }
            let url = setup.url();
            let pair = match connect_moss(&url, line.bearer_token(), &cancel, "MOSS Live").await {
                Ok(Some(pair)) => pair,
                Ok(None) => return Ok(()),
                Err(err) => {
                    if attempt == 0 || attempt >= MAX_RECONNECT_ATTEMPTS {
                        return Err(err);
                    }
                    let wait = Duration::from_millis(RECONNECT_BACKOFF_MS[(attempt as usize - 1).min(RECONNECT_BACKOFF_MS.len() - 1)]);
                    tracing::warn!(attempt, wait_ms = wait.as_millis() as u64, "MOSS Live reconnect failed; retrying");
                    attempt += 1;
                    call().with_state(|s| {
                        s.phase = Phase::Reconnecting;
                        s.turn_phase = TurnPhase::Idle;
                        s.reconnect_attempt = attempt;
                    });
                    tokio::select! {
                        biased;
                        () = cancel.cancelled() => return Ok(()),
                        () = v_core::task::sleep(wait) => {}
                    }
                    continue;
                }
            };
            let (writer, reader) = pair;
            match run_moss_session(writer, reader, setup.clone(), cancel.clone(), Some(&mut outgoing), &mut handler).await {
                Ok(SessionEnd::Clean) => return Ok(()),
                Ok(SessionEnd::Reconnect { resume_setup, reason }) => {
                    if cancel.is_cancelled() {
                        return Ok(());
                    }
                    attempt += 1;
                    if attempt > MAX_RECONNECT_ATTEMPTS {
                        return Err(WireError::Failed(format!(
                            "MOSS Live disconnected after {MAX_RECONNECT_ATTEMPTS} reconnect attempts: {reason}"
                        )));
                    }
                    let wait = Duration::from_millis(RECONNECT_BACKOFF_MS[(attempt as usize - 1).min(RECONNECT_BACKOFF_MS.len() - 1)]);
                    tracing::warn!(attempt, wait_ms = wait.as_millis() as u64, reason = %reason, "MOSS Live resuming session");
                    call().with_state(|s| {
                        s.phase = Phase::Reconnecting;
                        s.turn_phase = TurnPhase::Idle;
                        s.reconnect_attempt = attempt;
                    });
                    setup = *resume_setup;
                    tokio::select! {
                        biased;
                        () = cancel.cancelled() => return Ok(()),
                        () = v_core::task::sleep(wait) => {}
                    }
                }
                Err(err) => return Err(err),
            }
        }
    }
    .await;
    let agent_id = voice_call.agent_id;
    let _ = v_core::task::spawn_blocking(move || voice.stop(&agent_id)).await;
    match result {
        Ok(()) | Err(WireError::Cancelled) => Ok(()),
        Err(WireError::Failed(error)) => {
            tracing::warn!(error = %error, "MOSS Live call ended with error");
            Err(VoiceSessionError::Wire(error))
        }
    }
}

enum Heard {
    Input { text: String, turn: Option<String>, is_final: bool },
    Output { text: String, is_final: bool },
}

#[cfg(test)]
struct SessionDriver {
    setup: Setup,
    outgoing: tokio::sync::mpsc::Receiver<LiveVoiceOutbound>,
    cancel: CancellationToken,
}

trait CallHooks: Send {
    fn on_heard(&mut self, _heard: Heard) -> Result<(), WireError> {
        Ok(())
    }
    fn on_user_typed(&mut self, _text: &str) {}
    fn on_tool_call(&mut self, _call: ToolCall) {}
    fn on_tool_cancelled(&mut self, _call_id: &str) {}
    fn on_tool_result(&mut self, _call_id: &str, _output: &str, _is_error: bool) {}
    fn on_delegation_event(&mut self, _event: InboundEvent) {}
    fn on_delegation_outbound(&mut self, _frame: &OutboundFrame) {}
    fn on_turn_phase(&mut self, _phase: TurnPhase) {}
    fn on_mic_silent_warning(&mut self, _silent: bool) {}
    fn muted(&self) -> bool {
        false
    }
    fn ready(&self) {}
    fn on_mic_level(&mut self, _level: f64) {}
}

fn now_epoch_ms() -> i64 {
    v_core::time::now_ms()
}

#[derive(Default)]
struct VoiceTrajectoryLog {
    events: Vec<SessionEvent>,
    next_seq: i64,
    turn_idx: u64,
    last_time_ms: i64,
    current_run_has_response: bool,
    open_user_seq: Option<i64>,
    open_user_prefix: String,
    open_assistant_seq: Option<i64>,
    call_seq_by_id: HashMap<String, i64>,
}

impl VoiceTrajectoryLog {
    fn alloc_seq(&mut self) -> i64 {
        self.next_seq += 1;
        self.next_seq
    }

    fn monotonic_now(&mut self) -> i64 {
        let now = now_epoch_ms().max(self.last_time_ms);
        self.last_time_ms = now;
        now
    }

    fn run_id(&self) -> String {
        format!("voice-turn-{}", self.turn_idx.max(1))
    }

    fn trim(&mut self) {
        const MAX_EVENTS: usize = 240;
        if self.events.len() > MAX_EVENTS {
            let drop_n = self.events.len() - MAX_EVENTS;
            self.events.drain(0..drop_n);
            let min_seq = self.events.first().map_or(i64::MAX, |e| e.seq);
            self.call_seq_by_id.retain(|_, seq| *seq >= min_seq);
        }
    }

    fn project(&self, now: i64) -> SessionTrajectoryProjection {
        project_trajectory(&self.events, now)
    }

    fn upsert_user(&mut self, text: &str, is_final: bool) -> Option<SessionTrajectoryProjection> {
        let trimmed = text.trim();
        if trimmed.is_empty() {
            return None;
        }
        let now = self.monotonic_now();
        if let Some(seq) = self.open_user_seq
            && let Some(ev) = self.events.iter_mut().rev().find(|e| e.seq == seq)
        {
            ev.revision += 1;
            ev.time = now;
            let text = if self.open_user_prefix.is_empty() {
                trimmed.to_owned()
            } else {
                format!("{} {trimmed}", self.open_user_prefix)
            };
            ev.kind = SessionEventKind::UserMessage {
                text,
                attachments: None,
                send_key: None,
            };
            if is_final {
                self.open_user_seq = None;
                self.open_user_prefix.clear();
            }
            return Some(self.project(now));
        }
        // Merge consecutive VAD-split user segments within the same unanswered turn.
        if !self.current_run_has_response
            && self.turn_idx > 0
            && let Some(last) = self.events.last_mut()
            && let SessionEventKind::UserMessage { text: existing, .. } = &mut last.kind
        {
            let prefix = existing.clone();
            if !existing.is_empty() {
                existing.push(' ');
            }
            existing.push_str(trimmed);
            last.revision += 1;
            last.time = now;
            if !is_final {
                self.open_user_seq = Some(last.seq);
                self.open_user_prefix = prefix;
            }
            return Some(self.project(now));
        }
        self.open_assistant_seq = None;
        self.open_user_prefix.clear();
        self.turn_idx += 1;
        self.current_run_has_response = false;
        let seq = self.alloc_seq();
        self.events.push(SessionEvent {
            seq,
            revision: 1,
            time: now,
            run: Some(self.run_id()),
            under: None,
            thread_id: None,
            kind: SessionEventKind::UserMessage {
                text: trimmed.to_owned(),
                attachments: None,
                send_key: None,
            },
        });
        self.open_user_seq = (!is_final).then_some(seq);
        self.trim();
        Some(self.project(now))
    }

    fn upsert_assistant(&mut self, text: &str, is_final: bool) -> Option<SessionTrajectoryProjection> {
        let trimmed = text.trim();
        if trimmed.is_empty() {
            return None;
        }
        let now = self.monotonic_now();
        if self.turn_idx == 0 {
            self.turn_idx = 1;
        }
        self.current_run_has_response = true;
        if let Some(seq) = self.open_assistant_seq
            && let Some(ev) = self.events.iter_mut().rev().find(|e| e.seq == seq)
        {
            ev.revision += 1;
            ev.time = now;
            ev.kind = SessionEventKind::AssistantMessage { text: trimmed.to_owned() };
            if is_final {
                self.open_assistant_seq = None;
            }
            return Some(self.project(now));
        }
        self.open_user_seq = None;
        self.open_user_prefix.clear();
        let seq = self.alloc_seq();
        self.events.push(SessionEvent {
            seq,
            revision: 1,
            time: now,
            run: Some(self.run_id()),
            under: None,
            thread_id: None,
            kind: SessionEventKind::AssistantMessage { text: trimmed.to_owned() },
        });
        self.open_assistant_seq = (!is_final).then_some(seq);
        self.trim();
        Some(self.project(now))
    }

    fn record_tool_call(&mut self, call_req: &ToolCall) -> SessionTrajectoryProjection {
        let now = self.monotonic_now();
        if self.turn_idx == 0 {
            self.turn_idx = 1;
        }
        self.current_run_has_response = true;
        self.open_user_seq = None;
        self.open_user_prefix.clear();
        self.open_assistant_seq = None;
        let seq = self.alloc_seq();
        self.call_seq_by_id.insert(call_req.call_id.clone(), seq);
        let input = (!call_req.arguments.trim().is_empty()).then(|| call_req.arguments.clone());
        self.events.push(SessionEvent {
            seq,
            revision: 1,
            time: now,
            run: Some(self.run_id()),
            under: None,
            thread_id: None,
            kind: SessionEventKind::ToolCall {
                text: call_req.name.clone(),
                action: None,
                action_text: None,
                tool: Some(call_req.name.clone()),
                input,
                output: None,
                ok: None,
                attachments: None,
                connection: None,
            },
        });
        self.trim();
        self.project(now)
    }

    fn record_tool_result(&mut self, call_id: &str, output: &str, is_error: bool) -> SessionTrajectoryProjection {
        let now = self.monotonic_now();
        if self.turn_idx == 0 {
            self.turn_idx = 1;
        }
        let call_seq = self.call_seq_by_id.get(call_id).copied();
        let ok = !is_error;
        let clipped: String = output.chars().take(1200).collect();
        let seq = self.alloc_seq();
        self.events.push(SessionEvent {
            seq,
            revision: 1,
            time: now,
            run: Some(self.run_id()),
            under: None,
            thread_id: None,
            kind: SessionEventKind::ToolResult {
                call: call_seq,
                text: String::new(),
                output: Some(clipped),
                ok: Some(ok),
                attachments: None,
            },
        });
        self.trim();
        self.project(now)
    }
}

struct LiveCallHooks<'a> {
    voice: &'a SharedLiveVoice,
    agent_id: &'a str,
    line: &'a dyn LiveVoiceLine,
    log: VoiceTrajectoryLog,
}

impl CallHooks for LiveCallHooks<'_> {
    fn on_heard(&mut self, heard: Heard) -> Result<(), WireError> {
        match heard {
            Heard::Input { text, turn, is_final: false } => {
                let _ = turn;
                let proj = self.log.upsert_user(&text, false);
                call().with_state(|s| {
                    s.heard.clone_from(&text);
                    if let Some(proj) = proj {
                        s.trajectory = Some(proj);
                    }
                });
            }
            Heard::Input { text, turn, is_final: true } => {
                let turn_ref = turn.as_deref().filter(|t| !t.is_empty());
                if let Err(err) = self.voice.heard(self.agent_id, &text, turn_ref) {
                    tracing::warn!(error = %err.message, "MOSS Live failed to persist user transcript; keeping call alive");
                }
                let proj = self.log.upsert_user(&text, true);
                call().with_state(|s| {
                    s.heard.clone_from(&text);
                    if let Some(proj) = proj {
                        s.trajectory = Some(proj);
                    }
                });
            }
            Heard::Output { text, is_final: false } => {
                let proj = self.log.upsert_assistant(&text, false);
                call().with_state(|s| {
                    s.said.clone_from(&text);
                    if let Some(proj) = proj {
                        s.trajectory = Some(proj);
                    }
                });
            }
            Heard::Output { text, is_final: true } => {
                if let Err(err) = self.voice.said(self.agent_id, &text) {
                    tracing::warn!(error = %err.message, "MOSS Live failed to persist assistant transcript; keeping call alive");
                }
                let proj = self.log.upsert_assistant(&text, true);
                call().with_state(|s| {
                    s.said.clone_from(&text);
                    if let Some(proj) = proj {
                        s.trajectory = Some(proj);
                    }
                });
            }
        }
        Ok(())
    }

    fn on_user_typed(&mut self, text: &str) {
        let proj = self.log.upsert_user(text, true);
        call().with_state(|s| {
            s.heard = text.to_owned();
            if let Some(proj) = proj {
                s.trajectory = Some(proj);
            }
        });
    }

    fn on_tool_call(&mut self, call_req: ToolCall) {
        let proj = self.log.record_tool_call(&call_req);
        call().with_state(|s| {
            s.trajectory = Some(proj);
        });
        self.line.on_tool_call(call_req);
    }

    fn on_tool_cancelled(&mut self, call_id: &str) {
        self.line.on_tool_cancelled(call_id);
    }

    fn on_tool_result(&mut self, call_id: &str, output: &str, is_error: bool) {
        let proj = self.log.record_tool_result(call_id, output, is_error);
        call().with_state(|s| {
            s.trajectory = Some(proj);
        });
    }

    fn on_delegation_event(&mut self, event: InboundEvent) {
        match &event {
            InboundEvent::DelegationCreated(created) => {
                let req = ToolCall::new(created.delegation_id.clone(), "delegation", created.objective.clone());
                let proj = self.log.record_tool_call(&req);
                call().with_state(|s| {
                    s.trajectory = Some(proj);
                });
            }
            InboundEvent::DelegationCancelled { delegation_id, reason, .. } => {
                let proj = self.log.record_tool_result(delegation_id, reason.as_deref().unwrap_or("cancelled"), true);
                call().with_state(|s| {
                    s.trajectory = Some(proj);
                });
            }
            _ => {}
        }
        self.line.on_delegation_event(event);
    }

    fn on_delegation_outbound(&mut self, frame: &OutboundFrame) {
        if let OutboundFrame::CommentaryAppend {
            delegation_id,
            content,
            status,
            ..
        } = frame
        {
            let is_error = matches!(status, AppendStatus::Failed);
            let proj = self.log.record_tool_result(delegation_id, content, is_error);
            call().with_state(|s| {
                s.trajectory = Some(proj);
            });
        }
    }

    fn on_turn_phase(&mut self, phase: TurnPhase) {
        call().with_state(|s| {
            if s.phase == Phase::Live {
                s.turn_phase = phase;
            }
        });
    }

    fn on_mic_silent_warning(&mut self, silent: bool) {
        call().with_state(|s| {
            s.mic_silent_warning = silent;
        });
    }

    fn muted(&self) -> bool {
        call().with_state(|s| s.muted)
    }

    fn ready(&self) {
        self.line.on_ready();
        call().with_state(|s| {
            if matches!(s.phase, Phase::Connecting | Phase::Reconnecting) {
                s.phase = Phase::Live;
                s.turn_phase = TurnPhase::Listening;
                s.reconnect_attempt = 0;
                s.problem = None;
            }
        });
    }

    fn on_mic_level(&mut self, raw_level: f64) {
        call().with_state(|s| {
            if s.muted {
                s.mic_level = 0.0;
            } else {
                let prev = s.mic_level;
                let next = if raw_level <= 0.001 { prev * 0.45 } else { prev * 0.5 + raw_level * 0.5 };
                s.mic_level = if next < 0.005 { 0.0 } else { next };
            }
        });
    }
}

struct CallMossHandler<A: Audio, C: CallHooks> {
    audio: StopGuard<A>,
    hooks: C,
    audio_started: bool,
    output_rate: u32,
    played_base: Duration,
    cur_played: Duration,
    enqueued_frames: u64,
    pending_audio: VecDeque<Vec<u8>>,
    pending_bytes: usize,
    tick_idx: u64,
    max_rms_window: f64,
    user_say_rx: Option<mpsc::Receiver<String>>,
    user_say_seq: u64,
    active_delegations: HashSet<String>,
    turn_phase: TurnPhase,
    silent_mic_ticks: u64,
    mic_ever_active: bool,
    idle_ticks: u64,
    enforce_idle_timeout: bool,
}

impl<A: Audio, C: CallHooks> CallMossHandler<A, C> {
    fn new(audio: A, hooks: C, user_say_rx: Option<mpsc::Receiver<String>>, enforce_idle_timeout: bool) -> Self {
        Self {
            audio: StopGuard(audio),
            hooks,
            audio_started: false,
            output_rate: 48_000,
            played_base: Duration::ZERO,
            cur_played: Duration::ZERO,
            enqueued_frames: 0,
            pending_audio: VecDeque::new(),
            pending_bytes: 0,
            tick_idx: 0,
            max_rms_window: 0.0,
            user_say_rx,
            user_say_seq: 0,
            active_delegations: HashSet::new(),
            turn_phase: TurnPhase::Idle,
            silent_mic_ticks: 0,
            mic_ever_active: false,
            idle_ticks: 0,
            enforce_idle_timeout,
        }
    }

    fn set_turn_phase(&mut self, next: TurnPhase) {
        if self.turn_phase != next {
            self.turn_phase = next;
            self.hooks.on_turn_phase(next);
        }
    }

    fn mark_activity(&mut self) {
        self.idle_ticks = 0;
    }

    /// Feeds pending PCM chunks into CoreAudio while keeping hardware lookahead within 2s
    /// using <=100ms sub-chunks so `completedFrames` / `played_audio_ms` stays accurate on barge-in.
    fn drain_pending_audio(&mut self) -> Result<(), WireError> {
        let max_lookahead = u64::from(self.output_rate.max(1)) * 2;
        while let Some(front) = self.pending_audio.front() {
            let chunk_frames = (front.len() / 2) as u64;
            let in_flight = self.enqueued_frames.saturating_sub(self.audio.completed());
            if in_flight > 0 && in_flight + chunk_frames > max_lookahead {
                break;
            }
            let Some(chunk) = self.pending_audio.pop_front() else {
                break;
            };
            self.pending_bytes = self.pending_bytes.saturating_sub(chunk.len());
            self.audio.append(&chunk)?;
            self.enqueued_frames += chunk_frames;
        }
        Ok(())
    }

    fn enqueue_audio(&mut self, bytes: Vec<u8>) -> Result<(), WireError> {
        if !bytes.is_empty() {
            self.mark_activity();
            self.set_turn_phase(TurnPhase::AssistantSpeaking);
            let max_pending_bytes = self.output_rate.max(1) as usize * 2 * 60;
            if self.pending_bytes.saturating_add(bytes.len()) > max_pending_bytes {
                return Err(WireError::Failed("PCM playback buffer exceeded 60s limit".into()));
            }
            // Slice chunks into <=100ms sub-buffers so CoreAudio completion receipts stay <100ms accurate on barge-in.
            let slice_frames = (self.output_rate.max(1) as usize / 10).max(1);
            let slice_bytes = slice_frames * 2;
            if bytes.len() <= slice_bytes {
                self.pending_bytes += bytes.len();
                self.pending_audio.push_back(bytes);
            } else {
                for sub in bytes.chunks(slice_bytes) {
                    self.pending_bytes += sub.len();
                    self.pending_audio.push_back(sub.to_vec());
                }
            }
        }
        self.drain_pending_audio()
    }

    fn flush_audio(&mut self, played_delta: Duration) -> Result<(), WireError> {
        self.played_base += played_delta;
        self.pending_audio.clear();
        self.pending_bytes = 0;
        self.enqueued_frames = 0;
        self.audio.cut(self.output_rate)?;
        if self.turn_phase == TurnPhase::AssistantSpeaking {
            self.set_turn_phase(if self.active_delegations.is_empty() {
                TurnPhase::Listening
            } else {
                TurnPhase::Delegating
            });
        }
        Ok(())
    }
}

impl<A: Audio, C: CallHooks> MossHandler for CallMossHandler<A, C> {
    const LABEL: &'static str = "MOSS Live";

    fn stop_audio(&mut self) {
        self.audio.stop();
        self.audio_started = false;
    }

    fn before_text(&mut self, session: &mut Session) -> Vec<LiveFrame> {
        self.cur_played = if session.is_live() {
            pcm16_frames_duration(self.audio.completed(), self.output_rate)
        } else {
            Duration::ZERO
        };
        if session.is_live() {
            session.on_played(self.played_base + self.cur_played)
        } else {
            Vec::new()
        }
    }

    fn on_ready(&mut self, session_id: &str, output_pcm_rate: Option<u32>) -> Result<(), WireError> {
        let rate = output_pcm_rate.ok_or_else(|| WireError::Failed("MOSS negotiated unsupported non-PCM output audio".into()))?;
        self.output_rate = rate;
        if self.audio_started {
            // Reconnected leg: keep the active VPIO graph alive and just reset playback counters.
            self.played_base = Duration::ZERO;
            self.cur_played = Duration::ZERO;
            self.pending_audio.clear();
            self.pending_bytes = 0;
            self.enqueued_frames = 0;
            self.audio.cut(rate)?;
        } else {
            self.audio.start(rate)?;
            self.audio_started = true;
        }
        self.turn_phase = TurnPhase::Listening;
        self.mark_activity();
        tracing::info!(session_id = %session_id, output_rate = rate, "MOSS Live call live");
        Ok(())
    }

    fn after_ready(&mut self) {
        self.hooks.ready();
    }

    fn on_effect(&mut self, effect: Effect) -> Result<(), WireError> {
        match effect {
            Effect::Play { audio: bytes, .. } => self.enqueue_audio(bytes)?,
            Effect::Flush => self.flush_audio(self.cur_played)?,
            Effect::SpeechStarted => {
                self.mark_activity();
                self.set_turn_phase(TurnPhase::UserSpeaking);
            }
            Effect::ResponseEnded { .. } => {
                let in_flight = self.enqueued_frames.saturating_sub(self.audio.completed());
                if in_flight == 0 && self.pending_audio.is_empty() && self.turn_phase == TurnPhase::AssistantSpeaking {
                    self.set_turn_phase(if self.active_delegations.is_empty() {
                        TurnPhase::Listening
                    } else {
                        TurnPhase::Delegating
                    });
                }
            }
            Effect::ToolCall(tc) => {
                self.mark_activity();
                self.set_turn_phase(TurnPhase::Thinking);
                tracing::info!(call_id = %tc.call_id, name = %tc.name, "MOSS Live tool call");
                self.hooks.on_tool_call(tc);
            }
            Effect::ToolCancelled { call_id, reason } => {
                tracing::debug!(call_id = %call_id, reason = ?reason, "MOSS cancelled tool call");
                self.hooks.on_tool_cancelled(&call_id);
            }
            Effect::DelegationEvent(event) => {
                self.mark_activity();
                match &event {
                    InboundEvent::DelegationCreated(d) => {
                        self.active_delegations.insert(d.delegation_id.clone());
                        if self.turn_phase != TurnPhase::AssistantSpeaking {
                            self.set_turn_phase(TurnPhase::Delegating);
                        }
                    }
                    InboundEvent::DelegationCancelled { delegation_id, .. } => {
                        self.active_delegations.remove(delegation_id);
                        if self.active_delegations.is_empty() && self.turn_phase == TurnPhase::Delegating {
                            self.set_turn_phase(TurnPhase::Listening);
                        }
                    }
                    _ => {}
                }
                self.hooks.on_delegation_event(event);
            }
            Effect::InputTranscript { text, turn, is_final } => {
                self.mark_activity();
                if is_final && !text.trim().is_empty() {
                    tracing::info!(text = %text, "MOSS Live heard");
                    if self.turn_phase != TurnPhase::AssistantSpeaking {
                        self.set_turn_phase(TurnPhase::Thinking);
                    }
                } else if !text.trim().is_empty() {
                    self.set_turn_phase(TurnPhase::UserSpeaking);
                }
                self.hooks.on_heard(Heard::Input { text, turn, is_final })?;
            }
            Effect::OutputTranscript { text, is_final } => {
                self.mark_activity();
                if is_final && !text.trim().is_empty() {
                    tracing::info!(text = %text, "MOSS Live said");
                }
                self.hooks.on_heard(Heard::Output { text, is_final })?;
            }
            Effect::Send(_) | Effect::Ready { .. } | Effect::Warning { .. } | Effect::Closing { .. } => {}
        }
        Ok(())
    }

    fn on_audio(&mut self, session: &mut Session, bytes: &[u8]) -> Result<Vec<LiveFrame>, WireError> {
        let mut to_send = Vec::new();
        for effect in session.on_binary(bytes).map_err(|e| WireError::Failed(e.to_string()))? {
            match effect {
                Effect::Play { audio: pcm, .. } => self.enqueue_audio(pcm)?,
                Effect::Send(ev) => to_send.push(ev),
                Effect::Flush
                | Effect::SpeechStarted
                | Effect::ResponseEnded { .. }
                | Effect::Ready { .. }
                | Effect::ToolCall(_)
                | Effect::ToolCancelled { .. }
                | Effect::DelegationEvent(_)
                | Effect::InputTranscript { .. }
                | Effect::OutputTranscript { .. }
                | Effect::Warning { .. }
                | Effect::Closing { .. } => {}
            }
        }
        Ok(to_send)
    }

    fn on_outbound(&mut self, session: &mut Session, msg: LiveVoiceOutbound) -> Option<LiveFrame> {
        match msg {
            LiveVoiceOutbound::Commentary { event_id, content } => match session.append_commentary(event_id, content) {
                Ok(checked) => Some(checked),
                Err(err) => {
                    tracing::warn!(error = %err, "dropped MOSS commentary frame");
                    None
                }
            },
            LiveVoiceOutbound::ContextUpdate { event_id, content } => match session.append_instructions(event_id, content) {
                Ok(checked) => Some(checked),
                Err(err) => {
                    tracing::warn!(error = %err, "dropped MOSS context update frame");
                    None
                }
            },
            LiveVoiceOutbound::ToolAnswer { call_id, output, is_error } => {
                self.hooks.on_tool_result(&call_id, &output, is_error);
                match session.tool_output(&call_id, output) {
                    Ok(ev) => ev,
                    Err(err) => {
                        tracing::warn!(call_id = %call_id, error = %err, "dropped MOSS tool answer");
                        None
                    }
                }
            }
            LiveVoiceOutbound::Delegation(frame) => {
                if let OutboundFrame::CommentaryAppend { ref delegation_id, .. } = frame {
                    self.active_delegations.remove(delegation_id);
                    if self.active_delegations.is_empty() && self.turn_phase == TurnPhase::Delegating {
                        self.set_turn_phase(TurnPhase::Listening);
                    }
                }
                self.hooks.on_delegation_outbound(&frame);
                match session.send_delegation_frame(frame) {
                    Ok(checked) => Some(checked),
                    Err(err) => {
                        tracing::warn!(error = %err, "dropped MOSS delegation frame");
                        None
                    }
                }
            }
        }
    }

    fn on_tick(&mut self, session: &mut Session) -> Result<MossTick, WireError> {
        self.tick_idx += 1;
        self.drain_pending_audio()?;
        let is_muted = self.hooks.muted();
        let pre_event = session.set_mic(!is_muted);
        let mic_bytes = self.audio.microphone()?;
        if !mic_bytes.is_empty() {
            let rms = if is_muted { 0.0 } else { pcm16_rms_level(&mic_bytes) };
            if rms > self.max_rms_window {
                self.max_rms_window = rms;
            }
            if rms > 0.01 {
                self.mic_ever_active = true;
                self.silent_mic_ticks = 0;
                self.mark_activity();
                self.hooks.on_mic_silent_warning(false);
            } else if !is_muted && !self.mic_ever_active && self.turn_phase == TurnPhase::Listening {
                self.silent_mic_ticks += 1;
                if self.silent_mic_ticks == SILENT_MIC_WARNING_TICKS {
                    self.hooks.on_mic_silent_warning(true);
                }
            }
            self.hooks.on_mic_level(rms);
        }
        let played_frames = self.audio.completed();
        let in_flight = self.enqueued_frames.saturating_sub(played_frames);
        if in_flight == 0 && self.pending_audio.is_empty() && self.turn_phase == TurnPhase::AssistantSpeaking {
            self.set_turn_phase(if self.active_delegations.is_empty() {
                TurnPhase::Listening
            } else {
                TurnPhase::Delegating
            });
        }
        if self.tick_idx.is_multiple_of(50) {
            tracing::debug!(
                muted = is_muted,
                max_rms = format_args!("{:.4}", self.max_rms_window),
                played_frames,
                "moss.audio.1s"
            );
            self.max_rms_window = 0.0;
        }
        let pos = self.played_base + pcm16_frames_duration(played_frames, self.output_rate);
        let mut post_events = session.on_played(pos);

        // Drain user typed context snippets injected via `host.voiceSay`.
        let mut typed_msgs = Vec::new();
        if let Some(rx) = self.user_say_rx.as_mut() {
            while let Ok(text) = rx.try_recv() {
                typed_msgs.push(text);
            }
        }
        for text in typed_msgs {
            self.mark_activity();
            self.hooks.on_user_typed(&text);
            self.user_say_seq += 1;
            let event_id = format!("user-say-{}-{}", now_epoch_ms(), self.user_say_seq);
            let content = format!("[User typed note]: {text}");
            match session.append_commentary(event_id, content) {
                Ok(frame) => post_events.push(frame),
                Err(err) => tracing::warn!(error = %err, "dropped user typed voice note"),
            }
        }

        // Idle timeout guardrail: auto-hangup after 5 minutes of total silence with no active delegations.
        if self.enforce_idle_timeout && in_flight == 0 && self.pending_audio.is_empty() && self.active_delegations.is_empty() {
            self.idle_ticks += 1;
            if self.idle_ticks >= IDLE_HANGUP_TICKS {
                return Err(WireError::Failed(vibevalley_core::i18n::t("server.voice.moss.idleHangup", &[])));
            }
        } else {
            self.idle_ticks = 0;
        }

        Ok(MossTick {
            pre_event,
            mic_bytes,
            post_events,
        })
    }
}

#[cfg(test)]
async fn session_loop<W: LiveSink, R: LiveSource, A: Audio, C: CallHooks>(
    writer: W,
    reader: R,
    mut driver: SessionDriver,
    audio: A,
    hooks: C,
) -> Result<(), WireError> {
    let mut handler = CallMossHandler::new(audio, hooks, None, false);
    let _ = run_moss_session(writer, reader, driver.setup, driver.cancel, Some(&mut driver.outgoing), &mut handler).await?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use std::collections::VecDeque;
    use std::sync::Arc;
    use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};

    use crate::moss::LiveModel;
    use serde_json::json;
    use v_net::ws::WsFrame;

    use super::*;

    #[derive(Default)]
    struct Probe {
        started: AtomicBool,
        sample_rate: AtomicU64,
        played: AtomicU64,
        total_played: AtomicU64,
    }
    struct SyntheticAudio {
        probe: Arc<Probe>,
        sent: bool,
        cap_frames: Option<u64>,
    }
    impl Stoppable for SyntheticAudio {
        fn stop(&mut self) {
            self.probe.started.store(false, Ordering::SeqCst);
        }
    }
    impl Audio for SyntheticAudio {
        fn start(&mut self, output_sample_rate: u32) -> Result<(), AudioDeviceError> {
            self.probe.sample_rate.store(u64::from(output_sample_rate), Ordering::SeqCst);
            self.probe.started.store(true, Ordering::SeqCst);
            Ok(())
        }
        fn microphone(&mut self) -> Result<Vec<u8>, AudioDeviceError> {
            Ok(if self.sent {
                vec![]
            } else {
                self.sent = true;
                vec![1; 640]
            })
        }
        fn append(&mut self, bytes: &[u8]) -> Result<(), AudioDeviceError> {
            let frames = (bytes.len() / 2) as u64;
            self.probe.played.fetch_add(frames, Ordering::SeqCst);
            self.probe.total_played.fetch_add(frames, Ordering::SeqCst);
            Ok(())
        }
        fn completed(&self) -> u64 {
            let played = self.probe.played.load(Ordering::SeqCst);
            self.cap_frames.map_or(played, |cap| played.min(cap))
        }
        fn cut(&mut self, output_sample_rate: u32) -> Result<(), AudioDeviceError> {
            self.probe.sample_rate.store(u64::from(output_sample_rate), Ordering::SeqCst);
            self.probe.played.store(0, Ordering::SeqCst);
            self.cap_frames = None;
            Ok(())
        }
    }

    fn test_setup() -> Setup {
        Setup::call(LiveModel::Live)
    }

    struct NoopHooks;
    impl CallHooks for NoopHooks {}

    #[tokio::test]
    async fn regression_moss_handshake_tagged_microphone_and_playback_receipts_use_one_socket() {
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let address = listener.local_addr().unwrap();
        let probe = Arc::new(Probe::default());
        let server_probe = probe.clone();
        let server = v_core::task::spawn(async move {
            let (tcp, _) = listener.accept().await.unwrap();
            let mut socket = v_net::ws::accept(tcp).await.unwrap();
            let attach = socket.recv().await.unwrap().unwrap().into_text().unwrap();
            let attach_json: serde_json::Value = serde_json::from_str(&attach).unwrap();
            assert_eq!(attach_json["action"], "attach_session");
            assert_eq!(attach_json["delegation"]["type"], "none");
            assert!(!server_probe.started.load(Ordering::SeqCst));
            socket
                .send_text(r#"{"action":"session_attached","data":{"session_id":"s","memory_scope":"session","delegation":"none"}}"#)
                .await
                .unwrap();
            let update = socket.recv().await.unwrap().unwrap().into_text().unwrap();
            assert_eq!(serde_json::from_str::<serde_json::Value>(&update).unwrap()["action"], "session.update");
            assert!(!server_probe.started.load(Ordering::SeqCst));
            // Absent `error` field in `session.updated` must succeed.
            socket.send_text(r#"{"action":"session.updated","data":{}}"#).await.unwrap();
            let media_req = socket.recv().await.unwrap().unwrap().into_text().unwrap();
            assert_eq!(serde_json::from_str::<serde_json::Value>(&media_req).unwrap()["action"], "media.configure");
            assert!(!server_probe.started.load(Ordering::SeqCst));
            // Server negotiates 24 kHz PCM output.
            socket
                .send_text(r#"{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":24000},"playback":"client"}}"#)
                .await
                .unwrap();
            for action in ["media.mode", "mic_state"] {
                let message = socket.recv().await.unwrap().unwrap().into_text().unwrap();
                assert_eq!(serde_json::from_str::<serde_json::Value>(&message).unwrap()["action"], action);
            }
            socket
                .send_text(r#"{"action":"response.audio.context","data":{"chunk_id":"c","run_id":"r","turn_id":"t"}}"#)
                .await
                .unwrap();
            // 20 ms of 24 kHz mono PCM16 = 960 bytes.
            socket.send_binary(vec![0; 960]).await.unwrap();
            socket
                .send_text(r#"{"action":"response.audio.done","data":{"run_id":"r","turn_id":"t"}}"#)
                .await
                .unwrap();
            let mut microphone = false;
            let mut chunk = false;
            let mut completed = false;
            while !(microphone && chunk && completed) {
                match v_core::task::timeout(Duration::from_secs(5), socket.recv()).await.unwrap().unwrap().unwrap() {
                    WsFrame::Binary(bytes) => {
                        assert_eq!(bytes.len(), 641);
                        assert_eq!(bytes[0], 0);
                        assert!(bytes[1..].iter().all(|b| *b == 1));
                        microphone = true;
                    }
                    WsFrame::Text(text) => {
                        let value: serde_json::Value = serde_json::from_str(&text).unwrap();
                        match value["action"].as_str().unwrap() {
                            "playback.chunk.completed" => {
                                assert_eq!(value["chunk_id"], "c");
                                chunk = true;
                            }
                            "playback.completed" => {
                                assert_eq!(value["run_id"], "r");
                                completed = true;
                            }
                            unexpected => panic!("unexpected {unexpected}"),
                        }
                    }
                    unexpected => panic!("unexpected {unexpected:?}"),
                }
            }
            socket.send_text(r#"{"action":"session.closing"}"#).await.unwrap();
        });
        let cancel = CancellationToken::new();
        let (writer, reader) = connect(&format!("ws://{address}"), &v_core::core::Secret::new("sk-test"), &cancel)
            .await
            .unwrap();
        let (_out, outgoing) = tokio::sync::mpsc::channel(16);
        session_loop(
            writer,
            reader,
            SessionDriver {
                setup: test_setup(),
                outgoing,
                cancel,
            },
            SyntheticAudio {
                probe: probe.clone(),
                sent: false,
                cap_frames: None,
            },
            NoopHooks,
        )
        .await
        .unwrap();
        server.await.unwrap();
        assert!(!probe.started.load(Ordering::SeqCst));
        assert_eq!(probe.sample_rate.load(Ordering::SeqCst), 24_000);
        assert_eq!(probe.total_played.load(Ordering::SeqCst), 480);
    }

    #[tokio::test]
    async fn regression_moss_rejected_setup_never_opens_the_microphone() {
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let address = listener.local_addr().unwrap();
        let server = v_core::task::spawn(async move {
            let (tcp, _) = listener.accept().await.unwrap();
            let mut socket = v_net::ws::accept(tcp).await.unwrap();
            socket.recv().await.unwrap().unwrap();
            socket
                .send_text(r#"{"action":"session_attached","data":{"session_id":"s","memory_scope":"user","delegation":"none"}}"#)
                .await
                .unwrap();
        });
        let cancel = CancellationToken::new();
        let (writer, reader) = connect(&format!("ws://{address}"), &v_core::core::Secret::new("sk-test"), &cancel)
            .await
            .unwrap();
        let (_out, outgoing) = tokio::sync::mpsc::channel(16);
        let probe = Arc::new(Probe::default());
        let result = session_loop(
            writer,
            reader,
            SessionDriver {
                setup: test_setup(),
                outgoing,
                cancel,
            },
            SyntheticAudio {
                probe: probe.clone(),
                sent: false,
                cap_frames: None,
            },
            NoopHooks,
        )
        .await;
        assert!(matches!(result, Err(WireError::Failed(error)) if error.contains("refused")));
        assert!(!probe.started.load(Ordering::SeqCst));
        server.await.unwrap();
    }

    #[tokio::test]
    async fn regression_interrupted_moss_runs_report_played_ms_drop_late_frames_and_keep_subsequent_runs_synced() {
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let address = listener.local_addr().unwrap();
        let server = v_core::task::spawn(async move {
            let (tcp, _) = listener.accept().await.unwrap();
            let mut socket = v_net::ws::accept(tcp).await.unwrap();
            socket.recv().await.unwrap().unwrap();
            socket
                .send_text(r#"{"action":"session_attached","data":{"session_id":"s","memory_scope":"session","delegation":"none"}}"#)
                .await
                .unwrap();
            socket.recv().await.unwrap().unwrap();
            socket.send_text(r#"{"action":"session.updated","data":{"error":""}}"#).await.unwrap();
            socket.recv().await.unwrap().unwrap();
            socket
                .send_text(r#"{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":48000},"playback":"client"}}"#)
                .await
                .unwrap();
            socket.recv().await.unwrap().unwrap();
            socket.recv().await.unwrap().unwrap();
            // Send 200 ms of 48 kHz mono PCM (19200 bytes) for run r1 while player reports 100 ms (4800 frames) rendered.
            socket
                .send_text(r#"{"action":"response.audio.context","data":{"chunk_id":"c1","run_id":"r1","turn_id":"t"}}"#)
                .await
                .unwrap();
            socket.send_binary(vec![0; 19_200]).await.unwrap();
            socket
                .send_text(r#"{"action":"response.interrupted","data":{"run_id":"r1","turn_id":"t"}}"#)
                .await
                .unwrap();
            let stopped = socket.recv().await.unwrap().unwrap().into_text().unwrap();
            let stopped_json: serde_json::Value = serde_json::from_str(&stopped).unwrap();
            assert_eq!(stopped_json["action"], "playback.stopped");
            assert_eq!(stopped_json["run_id"], "r1");
            assert_eq!(stopped_json["played_audio_ms"], 100);
            // Late audio and done for interrupted r1 are ignored.
            socket
                .send_text(r#"{"action":"response.audio.context","data":{"chunk_id":"late","run_id":"r1","turn_id":"t"}}"#)
                .await
                .unwrap();
            socket.send_binary(vec![0; 960]).await.unwrap();
            socket
                .send_text(r#"{"action":"response.audio.done","data":{"run_id":"r1","turn_id":"t"}}"#)
                .await
                .unwrap();
            // Subsequent run r2 after audio.cut() resets completed() to 0 must still receipt via played_base!
            socket
                .send_text(r#"{"action":"response.audio.context","data":{"chunk_id":"c2","run_id":"r2","turn_id":"t2"}}"#)
                .await
                .unwrap();
            socket.send_binary(vec![0; 1920]).await.unwrap();
            socket
                .send_text(r#"{"action":"response.audio.done","data":{"run_id":"r2","turn_id":"t2"}}"#)
                .await
                .unwrap();
            let mut got_chunk2 = false;
            let mut got_done2 = false;
            while !(got_chunk2 && got_done2) {
                let text = v_core::task::timeout(Duration::from_secs(5), socket.recv())
                    .await
                    .unwrap()
                    .unwrap()
                    .unwrap()
                    .into_text()
                    .unwrap();
                let v: serde_json::Value = serde_json::from_str(&text).unwrap();
                match v["action"].as_str().unwrap() {
                    "playback.chunk.completed" if v["run_id"] == "r2" && v["chunk_id"] == "c2" => got_chunk2 = true,
                    "playback.completed" if v["run_id"] == "r2" => got_done2 = true,
                    unexpected => panic!("unexpected {unexpected}: {v}"),
                }
            }
            socket.send_text(r#"{"action":"session.closing"}"#).await.unwrap();
        });
        let cancel = CancellationToken::new();
        let (writer, reader) = connect(&format!("ws://{address}"), &v_core::core::Secret::new("sk-test"), &cancel)
            .await
            .unwrap();
        let (_out, outgoing) = tokio::sync::mpsc::channel(16);
        let probe = Arc::new(Probe::default());
        session_loop(
            writer,
            reader,
            SessionDriver {
                setup: test_setup(),
                outgoing,
                cancel,
            },
            SyntheticAudio {
                probe: probe.clone(),
                sent: true,
                cap_frames: Some(4_800),
            },
            NoopHooks,
        )
        .await
        .unwrap();
        server.await.unwrap();
        assert_eq!(probe.total_played.load(Ordering::SeqCst), 9_600 + 960);
    }

    struct SlowSink {
        sent: usize,
        blocked: tokio::sync::mpsc::Sender<()>,
    }

    impl LiveSink for SlowSink {
        fn send_event<'a>(&'a mut self, _event: &'a LiveFrame) -> Pin<Box<dyn Future<Output = Result<(), WireError>> + Send + 'a>> {
            Box::pin(async move {
                self.sent += 1;
                Ok(())
            })
        }

        fn send_binary<'a>(&'a mut self, _frame: Vec<u8>) -> Pin<Box<dyn Future<Output = Result<(), WireError>> + Send + 'a>> {
            Box::pin(async move {
                let _ = self.blocked.try_send(());
                std::future::pending::<Result<(), WireError>>().await
            })
        }

        fn close(self) -> Pin<Box<dyn Future<Output = ()> + Send>> {
            Box::pin(async {})
        }
    }

    struct StubSource {
        reads: VecDeque<Incoming>,
    }

    impl LiveSource for StubSource {
        fn recv<'a>(&'a mut self) -> Pin<Box<dyn Future<Output = Result<Incoming, WireError>> + Send + 'a>> {
            Box::pin(async move {
                match self.reads.pop_front() {
                    Some(msg) => Ok(msg),
                    None => std::future::pending().await,
                }
            })
        }
    }

    #[tokio::test]
    async fn regression_hangup_interrupts_a_blocked_microphone_send_and_stops_capture() {
        let (blocked, mut waiting) = tokio::sync::mpsc::channel(1);
        let cancel = CancellationToken::new();
        let (_out, outgoing) = tokio::sync::mpsc::channel(16);
        let probe = Arc::new(Probe::default());
        let writer = SlowSink { sent: 0, blocked };
        let reader = StubSource {
            reads: VecDeque::from([
                Incoming::Text(json!({"action":"session_attached","data":{"session_id":"s","memory_scope":"session","delegation":"none"}}).to_string()),
                Incoming::Text(r#"{"action":"session.updated","data":{"error":""}}"#.into()),
                Incoming::Text(r#"{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":48000},"playback":"client"}}"#.into()),
            ]),
        };
        let worker_probe = probe.clone();
        let worker_cancel = cancel.clone();
        let worker = v_core::task::spawn(async move {
            session_loop(
                writer,
                reader,
                SessionDriver {
                    setup: test_setup(),
                    outgoing,
                    cancel: worker_cancel,
                },
                SyntheticAudio {
                    probe: worker_probe,
                    sent: false,
                    cap_frames: None,
                },
                NoopHooks,
            )
            .await
        });
        v_core::task::timeout(Duration::from_secs(5), waiting.recv()).await.unwrap().unwrap();
        assert!(probe.started.load(Ordering::SeqCst));
        cancel.cancel();
        let result = v_core::task::timeout(Duration::from_secs(1), worker).await.unwrap().unwrap();
        assert!(matches!(result, Err(WireError::Cancelled)));
        assert!(!probe.started.load(Ordering::SeqCst));
    }

    #[test]
    fn regression_vad_merged_user_segment_preserves_prior_text_across_interim_updates() {
        let mut log = VoiceTrajectoryLog::default();
        log.upsert_user("Check backend", true);
        log.upsert_user("and also", false);
        log.upsert_user("and also frontend", true);
        assert_eq!(log.events.len(), 1);
        match &log.events[0].kind {
            SessionEventKind::UserMessage { text, .. } => assert_eq!(text, "Check backend and also frontend"),
            other => panic!("expected UserMessage, got {other:?}"),
        }
    }
}
