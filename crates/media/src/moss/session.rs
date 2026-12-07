//! Sans-IO MOSS Live session: feed it what the socket and the player report, send what it returns.
//!
//! It owns every rule a call must follow and nothing that touches a device or a socket:
//! the setup order (`attach_session` → `change_voice` → `session.update` → `media.configure` →
//! `media.mode` → `client_context.update` → `mic_state`), playback receipts against what the
//! player really rendered, cutting a reply with an honest `played_audio_ms`, dropping late audio of
//! an ended reply, the tool-call round trip, and the cumulative instruction budget.
//! The caller owns time: [`SETUP_TIMEOUT`] and keepalive are its job.

use std::collections::{HashSet, VecDeque};
use std::time::Duration;

use super::delegation_protocol::{InboundEvent, OutboundFrame, decode_inbound};
use super::error::Limit;
use super::frame::{self, VideoSource};
use super::live::{
    Append, AppendStatus, Attach, Attached, AudioContext, BinaryProtocol, ChunkRef, ClientContext, ClientEvent, DecodeError, Delegation, EndStatus, Endpoint,
    ExecutionMode, ID_BYTES, INSTRUCTIONS_CHARS, InputAudio, InputFormat, ItemKind, LiveFrame, MediaConfig, MediaConfigured, MemoryScope, OutputAudio,
    OutputFormat, PERSONA_PROMPT_CHARS, Patch, Persona, PlaybackMode, ResponseCreate, ServerEvent, SessionPatch, Tool, ToolCall, ToolOutputItem, TurnRef,
    action_of, decode,
};
use super::modalities::{AudioProfile, VideoStreamConfig};
use super::model::LiveModel;

/// How long setup may take before the caller gives up.
pub const SETUP_TIMEOUT: Duration = Duration::from_secs(20);
/// Ended runs, seen chunks and seen calls are remembered this far back.
const REMEMBERED: usize = 512;

/// Everything one session asks for. [`Session::resume`] hands it back with the session id filled in.
#[derive(Debug, Clone)]
pub struct Setup {
    pub(crate) endpoint: Endpoint,
    pub(crate) attach: Attach,
    pub(crate) voice: Option<String>,
    pub(crate) session: SessionPatch,
    pub(crate) media: MediaConfig,
    pub(crate) context: Option<ClientContext>,
    /// Microphone state once live.
    pub(crate) mic: bool,
}

impl Setup {
    pub(crate) fn new(endpoint: Endpoint) -> Self {
        Self {
            endpoint,
            attach: Attach::default(),
            voice: None,
            session: SessionPatch::default(),
            media: MediaConfig::default(),
            context: None,
            mic: true,
        }
    }

    /// Configures a two-way MOSS Live voice call (16 kHz PCM16 uplink, 48 kHz PCM16 downlink, client receipts).
    pub fn call(model: LiveModel) -> Self {
        let mut setup = Self::new(Endpoint::new(model));
        setup.media = MediaConfig {
            output_audio: Some(OutputAudio {
                format: OutputFormat::Pcm16,
                sample_rate: Some(48_000),
                bitrate: None,
            }),
            input_audio: Some(InputAudio {
                format: InputFormat::Pcm16,
                sample_rate: Some(16_000),
                bitrate: None,
            }),
            playback: Some(PlaybackMode::Client),
            profile: None,
            video_stream: None,
        };
        setup
    }

    /// Configures a dictation-only MOSS Live ASR session (16 kHz PCM16 uplink, server playback, no tools).
    pub fn dictation(model: LiveModel) -> Self {
        let mut setup = Self::new(Endpoint::new(model));
        setup.session.tools = Some(Vec::new());
        setup.media = MediaConfig {
            output_audio: None,
            input_audio: Some(InputAudio {
                format: InputFormat::Pcm16,
                sample_rate: Some(16_000),
                bitrate: None,
            }),
            playback: Some(PlaybackMode::Server),
            profile: None,
            video_stream: None,
        };
        setup
    }

    pub fn with_persona(mut self, name: impl Into<String>, prompt: impl Into<String>) -> Self {
        self.session.persona = Patch::Set(Persona {
            name: name.into(),
            aliases: Vec::new(),
            prompt: prompt.into().chars().take(PERSONA_PROMPT_CHARS).collect(),
        });
        self
    }

    pub fn with_instructions(mut self, text: impl Into<String>) -> Self {
        self.session.instructions = Some(text.into().chars().take(INSTRUCTIONS_CHARS).collect());
        self
    }

    pub fn with_sync_tool(mut self, name: impl Into<String>, description: impl Into<String>, parameters: &impl serde::Serialize) -> Result<Self, Limit> {
        let tool = Tool::function(name, description, parameters, ExecutionMode::Sync).map_err(|e| Limit::new("tool parameters", e, "valid JSON schema"))?;
        self.session.tools.get_or_insert_with(Vec::new).push(tool);
        Ok(self)
    }

    pub fn with_read_only_sync_tool(
        mut self,
        name: impl Into<String>,
        description: impl Into<String>,
        parameters: &impl serde::Serialize,
    ) -> Result<Self, Limit> {
        let tool = Tool::function(name, description, parameters, ExecutionMode::Sync)
            .map_err(|e| Limit::new("tool parameters", e, "valid JSON schema"))?
            .read_only();
        self.session.tools.get_or_insert_with(Vec::new).push(tool);
        Ok(self)
    }

    pub fn with_time_zone(mut self, time_zone: impl Into<String>) -> Self {
        let tz = time_zone.into();
        if !tz.trim().is_empty() {
            self.context = Some(ClientContext { time_zone: tz });
        }
        self
    }

    pub fn with_voice(mut self, voice_name: impl Into<String>) -> Self {
        self.voice = Some(voice_name.into());
        self
    }

    pub fn with_user(mut self, user: impl Into<String>) -> Self {
        self.endpoint.user = Some(user.into());
        self
    }

    pub fn with_memory_scope(mut self, scope: MemoryScope) -> Self {
        self.attach.memory_scope = scope;
        self
    }

    pub fn with_client_delegation(mut self) -> Self {
        self.attach.delegation = Delegation::Client;
        self
    }

    pub fn with_server_delegation(mut self) -> Self {
        self.attach.delegation = Delegation::Server;
        self
    }

    pub fn with_audio_profile(mut self, profile: AudioProfile) -> Self {
        self.media.profile = Some(profile);
        self
    }

    pub fn with_video_stream(mut self, video: VideoStreamConfig) -> Self {
        self.media.video_stream = Some(video);
        self
    }

    pub fn url(&self) -> String {
        self.endpoint.url()
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Phase {
    Attaching,
    Voicing,
    Configuring,
    Negotiating,
    Live,
    Closed,
}

#[derive(Debug)]
pub enum Effect {
    Send(LiveFrame),
    /// Setup is done; open the player for `output_pcm_rate` when client playback uses PCM.
    Ready {
        session_id: String,
        output_pcm_rate: Option<u32>,
    },
    /// Queue this audio. Its receipt goes out once [`Session::on_played`] passes its end.
    Play {
        audio: Vec<u8>,
        length: Duration,
    },
    /// Stop the player now and drop everything queued.
    Flush,
    /// Server VAD detected the user began speaking.
    SpeechStarted,
    /// Server finished generating a response turn.
    ResponseEnded {
        run_id: String,
    },
    ToolCall(ToolCall),
    /// Stop that call; a result that still arrives is dropped by [`Session::tool_output`].
    ToolCancelled {
        call_id: String,
        reason: Option<String>,
    },
    /// Decoded client-delegation frame routed on the same live WebSocket for [`super::DelegationBridge`].
    DelegationEvent(InboundEvent),
    InputTranscript {
        text: String,
        turn: Option<String>,
        is_final: bool,
    },
    OutputTranscript {
        text: String,
        is_final: bool,
    },
    Warning {
        code: String,
        message: String,
    },
    /// MOSS is closing the session; `reconnect` invites [`Session::resume`].
    Closing {
        code: Option<String>,
        reason: Option<String>,
        reconnect: Option<bool>,
    },
}

#[derive(Debug, thiserror::Error)]
pub enum SessionError {
    #[error("MOSS refused the session: {0}")]
    Refused(String),
    #[error("MOSS broke the realtime protocol: {0}")]
    Protocol(String),
    #[error(transparent)]
    Decode(#[from] DecodeError),
    #[error(transparent)]
    Limit(#[from] Limit),
    #[error("the MOSS session is not live")]
    NotLive,
    #[error("MOSS never asked for tool call `{0}`")]
    UnknownCall(String),
}

fn protocol(what: impl Into<String>) -> SessionError {
    SessionError::Protocol(what.into())
}

fn id_ok(id: &str) -> bool {
    !id.is_empty() && id.len() <= ID_BYTES
}

#[derive(Debug, Default)]
struct Remembered {
    order: VecDeque<String>,
    set: HashSet<String>,
}

impl Remembered {
    fn insert(&mut self, key: String) -> bool {
        if self.set.contains(&key) {
            return false;
        }
        if self.order.len() == REMEMBERED
            && let Some(old) = self.order.pop_front()
        {
            self.set.remove(&old);
        }
        self.order.push_back(key.clone());
        self.set.insert(key)
    }

    fn contains(&self, key: &str) -> bool {
        self.set.contains(key)
    }
}

#[derive(Debug)]
struct Queued {
    chunk: ChunkRef,
    start: Duration,
    end: Duration,
}

/// Stream positions are total audio rendered from [`Effect::Play`], not wall time.
#[derive(Debug, Default)]
struct Playback {
    pending: Option<AudioContext>,
    discard_next: bool,
    last: Option<ChunkRef>,
    queue: VecDeque<Queued>,
    queued_end: Duration,
    played: Duration,
    finished: Vec<TurnRef>,
    ended: Remembered,
    seen: Remembered,
}

impl Playback {
    fn context(&mut self, ctx: AudioContext) -> Result<(), SessionError> {
        if !id_ok(&ctx.run_id) || !id_ok(&ctx.chunk_id) || ctx.turn_id.len() > ID_BYTES {
            return Err(protocol("audio context ids are empty or too long"));
        }
        if self.pending.is_some() {
            return Err(protocol("two audio contexts arrived without audio between them"));
        }
        self.discard_next = false;
        if self.ended.contains(&ctx.run_id) || !self.seen.insert(format!("{}\n{}", ctx.run_id, ctx.chunk_id)) {
            self.discard_next = true;
            return Ok(());
        }
        self.pending = Some(ctx);
        Ok(())
    }

    fn queue(&mut self, chunk: ChunkRef, length: Duration) {
        let start = self.queued_end.max(self.played);
        self.queued_end = start + length;
        self.last = Some(chunk.clone());
        self.queue.push_back(Queued {
            chunk,
            start,
            end: self.queued_end,
        });
    }

    fn drain(&mut self, receipts: bool) -> Vec<LiveFrame> {
        let mut out = Vec::new();
        while self.queue.front().is_some_and(|q| q.end <= self.played) {
            let Some(done) = self.queue.pop_front() else { break };
            if receipts {
                out.push(LiveFrame(ClientEvent::ChunkPlayed(done.chunk)));
            }
        }
        let busy = |run: &str, queue: &VecDeque<Queued>, pending: &Option<AudioContext>| {
            queue.iter().any(|q| q.chunk.run_id == run) || pending.as_ref().is_some_and(|p| p.run_id == run)
        };
        let mut waiting = Vec::new();
        for turn in std::mem::take(&mut self.finished) {
            if busy(&turn.run_id, &self.queue, &self.pending) {
                waiting.push(turn);
                continue;
            }
            self.ended.insert(turn.run_id.clone());
            if receipts {
                out.push(LiveFrame(ClientEvent::PlaybackCompleted(turn)));
            }
        }
        self.finished = waiting;
        out
    }

    /// Cuts `run` (every run when empty). The player flush drops all queued audio, so every queued run ends with it.
    fn cut(&mut self, run: &str, receipts: bool) -> Vec<Effect> {
        let mut out: Vec<Effect> = self.drain(receipts).into_iter().map(Effect::Send).collect();
        let hits = |r: &str| run.is_empty() || r == run;
        let queued = self.queue.iter().any(|q| hits(&q.chunk.run_id));
        let pending = self.pending.as_ref().is_some_and(|p| hits(&p.run_id));
        let finished = self.finished.iter().any(|t| hits(&t.run_id));
        if !queued && !pending && !finished {
            if !run.is_empty() {
                self.ended.insert(run.to_owned());
            }
            return out;
        }
        let mut stopped: Vec<(TurnRef, Duration)> = Vec::new();
        if queued {
            out.insert(0, Effect::Flush);
            for (i, q) in std::mem::take(&mut self.queue).into_iter().enumerate() {
                if stopped.iter().any(|(t, _)| t.run_id == q.chunk.run_id) {
                    continue;
                }
                let heard = if i == 0 {
                    self.played.saturating_sub(q.start).min(q.end - q.start)
                } else {
                    Duration::ZERO
                };
                stopped.push((
                    TurnRef {
                        run_id: q.chunk.run_id,
                        turn_id: q.chunk.turn_id,
                    },
                    heard,
                ));
            }
            self.queued_end = self.played;
            self.last = None;
        }
        if pending && let Some(p) = self.pending.take() {
            self.discard_next = true;
            if !stopped.iter().any(|(t, _)| t.run_id == p.run_id) {
                stopped.push((p.turn(), Duration::ZERO));
            }
        }
        let cut: HashSet<String> = stopped.iter().map(|(t, _)| t.run_id.clone()).collect();
        self.finished.retain(|t| !cut.contains(&t.run_id) && !hits(&t.run_id));
        if !run.is_empty() {
            self.ended.insert(run.to_owned());
        }
        for (turn, heard) in stopped {
            self.ended.insert(turn.run_id.clone());
            if receipts {
                out.push(Effect::Send(LiveFrame(ClientEvent::PlaybackStopped {
                    run_id: turn.run_id,
                    turn_id: turn.turn_id,
                    played_audio_ms: heard.as_millis() as u64,
                })));
            }
        }
        out
    }
}

#[derive(Debug, Default)]
struct Calls {
    seen: Remembered,
    cancelled: Remembered,
    open: HashSet<String>,
    answered: HashSet<String>,
}

impl Calls {
    fn offer(&mut self, call: ToolCall) -> Option<ToolCall> {
        if !id_ok(&call.call_id) {
            tracing::warn!(len = call.call_id.len(), "MOSS tool call id is empty or too long; ignored");
            return None;
        }
        if !self.seen.insert(call.call_id.clone()) {
            return None;
        }
        self.open.insert(call.call_id.clone());
        Some(call)
    }

    fn cancel(&mut self, call_id: &str) -> bool {
        let fresh = self.cancelled.insert(call_id.to_owned());
        let was_open = self.open.remove(call_id);
        let was_answered = self.answered.remove(call_id);
        fresh && (was_open || was_answered || self.seen.contains(call_id))
    }

    fn answer(&mut self, call_id: &str) -> Result<bool, SessionError> {
        if self.cancelled.contains(call_id) {
            return Ok(false);
        }
        if !self.open.remove(call_id) {
            return Err(SessionError::UnknownCall(call_id.to_owned()));
        }
        self.answered.insert(call_id.to_owned());
        Ok(true)
    }

    fn acknowledged(&mut self, call_id: &str) -> bool {
        self.answered.remove(call_id)
    }
}

#[derive(Debug)]
pub struct Session {
    setup: Setup,
    phase: Phase,
    session_id: Option<String>,
    resumed: bool,
    media: MediaConfigured,
    mic: bool,
    playback: Playback,
    calls: Calls,
    mic_buf: std::collections::VecDeque<u8>,
}

impl Session {
    /// Checks `setup` against the documented limits and returns the session with its first frame.
    pub fn new(setup: Setup) -> Result<(Self, LiveFrame), SessionError> {
        if setup.attach.memory_scope == MemoryScope::User && setup.endpoint.user.is_none() {
            return Err(Limit::new("memory_scope", "user", "a stable Endpoint user").into());
        }
        ClientEvent::SessionUpdate {
            session: setup.session.clone(),
        }
        .check()?;
        ClientEvent::MediaConfigure(setup.media.clone()).check()?;
        if let Some(voice) = &setup.voice {
            ClientEvent::ChangeVoice { voice_name: voice.clone() }.check()?;
        }
        if let Some(context) = &setup.context {
            ClientEvent::ClientContext { context: context.clone() }.check()?;
        }
        let first = LiveFrame(ClientEvent::Attach(setup.attach.clone()));
        Ok((
            Self {
                setup,
                phase: Phase::Attaching,
                session_id: None,
                resumed: false,
                media: MediaConfigured::default(),
                mic: false,
                playback: Playback::default(),
                calls: Calls::default(),
                mic_buf: std::collections::VecDeque::new(),
            },
            first,
        ))
    }

    /// The same setup aimed at this session; MOSS may still start a fresh one ([`Session::resumed`] says).
    pub fn resume(&self) -> Setup {
        let mut setup = self.setup.clone();
        setup.attach.session_id = self.session_id.clone().or(setup.attach.session_id);
        setup
    }

    pub fn url(&self) -> String {
        self.setup.endpoint.url()
    }

    pub fn is_live(&self) -> bool {
        self.phase == Phase::Live
    }

    pub fn session_id(&self) -> Option<&str> {
        self.session_id.as_deref()
    }

    /// MOSS continued the session asked for in `attach.session_id`.
    pub fn resumed(&self) -> bool {
        self.resumed
    }

    pub fn on_text(&mut self, raw: &str) -> Result<Vec<Effect>, SessionError> {
        let event = decode(raw)?;
        if event == ServerEvent::Unknown {
            if self.setup.attach.delegation == Delegation::Client && self.phase != Phase::Closed {
                match decode_inbound(raw) {
                    Ok(InboundEvent::Other) => {}
                    Ok(ev) => return Ok(vec![Effect::DelegationEvent(ev)]),
                    Err(e) => return Err(protocol(e.to_string())),
                }
            }
            tracing::debug!(
                action = action_of(raw).as_deref().unwrap_or("?"),
                "MOSS frame this client does not know; ignored"
            );
            return Ok(Vec::new());
        }
        let forward_live_error = self.setup.attach.delegation == Delegation::Client && self.phase == Phase::Live && matches!(event, ServerEvent::Error { .. });
        let mut effects = self.on_event(event)?;
        if forward_live_error && let Ok(ev @ InboundEvent::Error { .. }) = decode_inbound(raw) {
            effects.push(Effect::DelegationEvent(ev));
        }
        Ok(effects)
    }

    pub(crate) fn on_event(&mut self, event: ServerEvent) -> Result<Vec<Effect>, SessionError> {
        let mut out = Vec::new();
        match (self.phase, event) {
            (Phase::Closed, _) | (_, ServerEvent::Unknown) => {}
            (_, ServerEvent::Closing { data }) => {
                self.phase = Phase::Closed;
                out.push(Effect::Closing {
                    code: data.code,
                    reason: data.reason,
                    reconnect: data.reconnect,
                });
            }
            (Phase::Attaching, ServerEvent::Attached { data }) => self.attached(data, &mut out)?,
            (Phase::Voicing, ServerEvent::VoiceChanged) => self.configure(&mut out),
            (Phase::Configuring, ServerEvent::SessionUpdated { data }) => {
                if let Some(error) = data.error {
                    return Err(SessionError::Refused(error));
                }
                self.phase = Phase::Negotiating;
                out.push(Effect::Send(LiveFrame(ClientEvent::MediaConfigure(self.setup.media.clone()))));
            }
            (Phase::Negotiating, ServerEvent::MediaConfigured { data }) => self.negotiated(data, &mut out)?,
            (Phase::Live, event) => self.live(event, &mut out)?,
            (_, ServerEvent::Error { data }) => return Err(SessionError::Refused(format!("{}: {}", data.error.code, data.error.message))),
            (
                _,
                ServerEvent::AudioContext { .. }
                | ServerEvent::ToolCall { .. }
                | ServerEvent::ResponseDone { .. }
                | ServerEvent::Attached { .. }
                | ServerEvent::SessionUpdated { .. }
                | ServerEvent::MediaConfigured { .. },
            ) => return Err(protocol("a frame arrived out of setup order")),
            (
                _,
                ServerEvent::VoiceChanged
                | ServerEvent::SpeechStarted
                | ServerEvent::InputTranscript { .. }
                | ServerEvent::InputTranscriptDone { .. }
                | ServerEvent::OutputTranscript { .. }
                | ServerEvent::OutputTranscriptDone { .. }
                | ServerEvent::AudioDone { .. }
                | ServerEvent::AudioStop { .. }
                | ServerEvent::ResponseEnded { .. }
                | ServerEvent::Interrupted { .. }
                | ServerEvent::ToolCancel { .. }
                | ServerEvent::ItemCreated { .. },
            ) => {}
        }
        Ok(out)
    }

    /// One downlink binary frame: the audio of the last `response.audio.context`.
    pub fn on_binary(&mut self, audio: &[u8]) -> Result<Vec<Effect>, SessionError> {
        if self.phase != Phase::Live {
            return Err(protocol("audio arrived before setup finished"));
        }
        if std::mem::take(&mut self.playback.discard_next) {
            return Ok(Vec::new());
        }
        let output = self.media.output();
        let Some(ctx) = self.playback.pending.take() else {
            return match (output.format, self.playback.last.clone()) {
                (OutputFormat::Mp3, Some(_)) => Ok(vec![Effect::Play {
                    audio: audio.to_vec(),
                    length: Duration::ZERO,
                }]),
                _ => Err(protocol("audio arrived without response.audio.context")),
            };
        };
        let length = match (ctx.duration_ms, output.pcm_rate()) {
            (Some(ms), _) => Duration::from_millis(u64::from(ms)),
            (None, Some(rate)) => {
                if audio.is_empty() || !audio.len().is_multiple_of(2) {
                    return Err(protocol("PCM audio is empty or splits a sample"));
                }
                frame::pcm16_duration(audio.len(), rate)
            }
            (None, None) => return Err(protocol("compressed audio arrived without duration_ms")),
        };
        let chunk = ctx.chunk();
        self.playback.queue(chunk, length);
        let mut out = vec![Effect::Play { audio: audio.to_vec(), length }];
        if length.is_zero() {
            out.extend(self.receipts().into_iter().map(Effect::Send));
        }
        Ok(out)
    }

    /// The player has rendered `position` of the audio handed out by [`Effect::Play`]; returns the receipts now due.
    pub fn on_played(&mut self, position: Duration) -> Vec<LiveFrame> {
        self.playback.played = self.playback.played.max(position);
        self.receipts()
    }

    /// Tags one uplink audio payload; a muted microphone streams PCM silence of the same length.
    pub(crate) fn uplink(&self, audio: &[u8]) -> Option<Vec<u8>> {
        if self.phase != Phase::Live {
            return None;
        }
        if self.mic {
            return Some(frame::audio(audio));
        }
        let opus = self.media.input_audio.is_some_and(|i| i.format == InputFormat::Opus);
        (!opus).then(|| frame::silent_audio(audio.len()))
    }

    /// Buffers captured 16 kHz mono PCM16 bytes and yields tagged 20 ms (640-byte payload) uplink frames.
    pub fn push_mic(&mut self, pcm: &[u8]) -> Vec<Vec<u8>> {
        if self.phase != Phase::Live {
            return Vec::new();
        }
        if !pcm.is_empty() {
            self.mic_buf.extend(pcm.iter().copied());
        }
        let mut frames = Vec::new();
        while self.mic_buf.len() >= frame::UPLINK_FRAME_BYTES {
            let chunk: Vec<u8> = self.mic_buf.drain(..frame::UPLINK_FRAME_BYTES).collect();
            if let Some(tagged) = self.uplink(&chunk) {
                frames.push(tagged);
            }
        }
        frames
    }

    pub fn set_mic(&mut self, enabled: bool) -> Option<LiveFrame> {
        if self.phase != Phase::Live || self.mic == enabled {
            return None;
        }
        self.mic = enabled;
        Some(LiveFrame(ClientEvent::MicState { enabled }))
    }

    /// Encodes a validated `session.instructions.append` frame for hot context updates during a live call.
    pub fn append_instructions(&mut self, event_id: impl Into<String>, content: impl Into<String>) -> Result<LiveFrame, SessionError> {
        if self.phase != Phase::Live {
            return Err(SessionError::NotLive);
        }
        let frame = ClientEvent::AppendInstructions(Append {
            content: content.into(),
            delegation_id: None,
            event_id: Some(event_id.into()),
            status: None,
        });
        frame.check()?;
        Ok(LiveFrame(frame))
    }

    /// Encodes a validated `session.commentary.append` frame for the active session.
    pub fn append_commentary(&mut self, event_id: impl Into<String>, content: impl Into<String>) -> Result<LiveFrame, SessionError> {
        if self.phase != Phase::Live {
            return Err(SessionError::NotLive);
        }
        let frame = ClientEvent::AppendCommentary(Append {
            content: content.into(),
            delegation_id: None,
            event_id: Some(event_id.into()),
            status: Some(AppendStatus::Completed),
        });
        frame.check()?;
        Ok(LiveFrame(frame))
    }

    /// Encodes a validated client-delegation frame from [`super::DelegationBridge`] onto this live session.
    pub fn send_delegation_frame(&mut self, frame: OutboundFrame) -> Result<LiveFrame, SessionError> {
        if self.phase != Phase::Live {
            return Err(SessionError::NotLive);
        }
        let event = match frame {
            OutboundFrame::ThinkingAppend {
                event_id,
                delegation_id,
                content,
                status,
            } => ClientEvent::AppendThinking(Append {
                content,
                delegation_id: Some(delegation_id),
                event_id: Some(event_id),
                status: Some(status),
            }),
            OutboundFrame::CommentaryAppend {
                event_id,
                delegation_id,
                content,
                status,
            } => ClientEvent::AppendCommentary(Append {
                content,
                delegation_id: Some(delegation_id),
                event_id: Some(event_id),
                status: Some(status),
            }),
            OutboundFrame::InstructionsAppend {
                event_id,
                delegation_id,
                content,
                status,
            } => ClientEvent::AppendInstructions(Append {
                content,
                delegation_id,
                event_id: Some(event_id),
                status,
            }),
            OutboundFrame::DelegationCancel { delegation_id } => ClientEvent::DelegationCancel { delegation_id },
            OutboundFrame::AttachSession { .. } => {
                return Err(protocol("attach_session is managed by Session::new"));
            }
        };
        event.check()?;
        Ok(LiveFrame(event))
    }

    /// True once `media.configured` confirmed a realtime video stream configuration.
    pub fn video_stream_negotiated(&self) -> bool {
        self.media.video_stream.is_some()
    }

    /// Toggles camera or screen-share uplink; refuses enabling until `media.configured` confirms `video_stream`.
    pub fn set_video_state(&mut self, source: VideoSource, enabled: bool) -> Result<LiveFrame, SessionError> {
        if self.phase != Phase::Live {
            return Err(SessionError::NotLive);
        }
        if enabled && self.media.video_stream.is_none() {
            return Err(SessionError::Refused("video_stream was not negotiated in media.configured".to_owned()));
        }
        Ok(LiveFrame(ClientEvent::VideoState { source, enabled }))
    }

    /// Selects the active video stream focus; requires a negotiated `video_stream`.
    pub fn set_video_stream_focus(&mut self, source: VideoSource) -> Result<LiveFrame, SessionError> {
        if self.phase != Phase::Live {
            return Err(SessionError::NotLive);
        }
        if self.media.video_stream.is_none() {
            return Err(SessionError::Refused("video_stream was not negotiated in media.configured".to_owned()));
        }
        Ok(LiveFrame(ClientEvent::VideoStreamFocus { source }))
    }

    /// The answer to a call from [`Effect::ToolCall`]; `None` when MOSS already cancelled it.
    /// `response.create` follows by itself once MOSS confirms the item.
    pub fn tool_output(&mut self, call_id: &str, output: impl Into<String>) -> Result<Option<LiveFrame>, SessionError> {
        if self.phase != Phase::Live {
            return Err(SessionError::NotLive);
        }
        if !self.calls.answer(call_id)? {
            return Ok(None);
        }
        Ok(Some(LiveFrame(ClientEvent::ToolOutput {
            item: ToolOutputItem {
                kind: ItemKind::FunctionCallOutput,
                call_id: call_id.to_owned(),
                output: output.into(),
            },
        })))
    }

    fn receipts(&mut self) -> Vec<LiveFrame> {
        let receipts = self.media.playback() == PlaybackMode::Client;
        self.playback.drain(receipts)
    }

    fn attached(&mut self, data: Attached, out: &mut Vec<Effect>) -> Result<(), SessionError> {
        if !id_ok(&data.session_id) {
            return Err(protocol("session id is empty or too long"));
        }
        if data.memory_scope != self.setup.attach.memory_scope || data.delegation != self.setup.attach.delegation {
            return Err(SessionError::Refused(format!(
                "asked for {:?} memory and {:?} delegation, got {:?} and {:?}",
                self.setup.attach.memory_scope, self.setup.attach.delegation, data.memory_scope, data.delegation
            )));
        }
        self.resumed = self.setup.attach.session_id.as_deref() == Some(data.session_id.as_str());
        if self.setup.attach.delegation == Delegation::Client {
            out.push(Effect::DelegationEvent(InboundEvent::SessionAttached {
                session_id: data.session_id.clone(),
                delegation: "client".to_owned(),
                memory_scope: Some(
                    match data.memory_scope {
                        MemoryScope::Session => "session",
                        MemoryScope::User => "user",
                    }
                    .to_owned(),
                ),
            }));
        }
        self.session_id = Some(data.session_id);
        match &self.setup.voice {
            Some(voice) => {
                self.phase = Phase::Voicing;
                out.push(Effect::Send(LiveFrame(ClientEvent::ChangeVoice { voice_name: voice.clone() })));
            }
            None => self.configure(out),
        }
        Ok(())
    }

    fn configure(&mut self, out: &mut Vec<Effect>) {
        self.phase = Phase::Configuring;
        out.push(Effect::Send(LiveFrame(ClientEvent::SessionUpdate {
            session: self.setup.session.clone(),
        })));
    }

    fn negotiated(&mut self, data: MediaConfigured, out: &mut Vec<Effect>) -> Result<(), SessionError> {
        if let Some(error) = data.error {
            return Err(SessionError::Refused(error));
        }
        self.media = data.clone();
        self.phase = Phase::Live;
        self.mic = self.setup.mic;
        out.push(Effect::Send(LiveFrame(ClientEvent::MediaMode {
            binary_protocol: BinaryProtocol::TaggedV1,
        })));
        if let Some(context) = &self.setup.context {
            out.push(Effect::Send(LiveFrame(ClientEvent::ClientContext { context: context.clone() })));
        }
        out.push(Effect::Send(LiveFrame(ClientEvent::MicState { enabled: self.mic })));
        out.push(Effect::Ready {
            session_id: self.session_id.clone().unwrap_or_default(),
            output_pcm_rate: data.output().pcm_rate(),
        });
        Ok(())
    }

    fn live(&mut self, event: ServerEvent, out: &mut Vec<Effect>) -> Result<(), SessionError> {
        let receipts = self.media.playback() == PlaybackMode::Client;
        match event {
            ServerEvent::AudioContext { data } => self.playback.context(data)?,
            ServerEvent::AudioDone { data } => {
                if !self.playback.ended.contains(&data.run_id) {
                    self.playback.finished.push(data);
                }
                out.extend(self.receipts().into_iter().map(Effect::Send));
            }
            ServerEvent::AudioStop { data } => out.extend(self.playback.cut(&data.run_id, receipts)),
            ServerEvent::Interrupted { data } => out.extend(self.playback.cut(&data.run_id, receipts)),
            ServerEvent::ResponseEnded { data } => {
                if matches!(data.status, EndStatus::Aborted | EndStatus::Failed) {
                    out.extend(self.playback.cut(&data.run_id, receipts));
                }
                out.push(Effect::ResponseEnded { run_id: data.run_id });
            }
            ServerEvent::ToolCall { data } => out.extend(self.calls.offer(data).map(Effect::ToolCall)),
            ServerEvent::ResponseDone { data } => {
                for call in data.calls() {
                    out.extend(self.calls.offer(call.clone()).map(Effect::ToolCall));
                }
            }
            ServerEvent::ToolCancel { data } => {
                if self.calls.cancel(&data.call_id) {
                    out.push(Effect::ToolCancelled {
                        call_id: data.call_id,
                        reason: data.reason,
                    });
                }
            }
            ServerEvent::ItemCreated { data } => {
                if data.item.kind == ItemKind::FunctionCallOutput && self.calls.acknowledged(&data.item.call_id) {
                    out.push(Effect::Send(LiveFrame(ClientEvent::ResponseCreate {
                        response: ResponseCreate {
                            call_ids: vec![data.item.call_id],
                        },
                    })));
                }
            }
            ServerEvent::MediaConfigured { data } => {
                if data.error.is_none() {
                    self.media = data;
                }
            }
            ServerEvent::InputTranscript { data } => out.push(Effect::InputTranscript {
                text: data.text,
                turn: data.turn,
                is_final: false,
            }),
            ServerEvent::InputTranscriptDone { data } => out.push(Effect::InputTranscript {
                text: data.text,
                turn: data.turn,
                is_final: true,
            }),
            ServerEvent::OutputTranscript { data } => out.push(Effect::OutputTranscript {
                text: data.text,
                is_final: false,
            }),
            ServerEvent::OutputTranscriptDone { data } => out.push(Effect::OutputTranscript {
                text: data.text,
                is_final: true,
            }),
            ServerEvent::Error { data } => out.push(Effect::Warning {
                code: data.error.code.to_string(),
                message: data.error.message,
            }),
            ServerEvent::Attached { .. } => return Err(protocol("session_attached arrived twice")),
            ServerEvent::SpeechStarted => out.push(Effect::SpeechStarted),
            ServerEvent::SessionUpdated { .. } | ServerEvent::VoiceChanged | ServerEvent::Closing { .. } | ServerEvent::Unknown => {}
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use serde_json::{Value, json};

    use super::*;
    use crate::moss::live::OutputAudio;
    use crate::moss::model::LiveModel;

    fn wire(f: &LiveFrame) -> Value {
        serde_json::from_str(&f.to_json()).unwrap()
    }

    fn sent(effects: &[Effect]) -> Vec<Value> {
        effects
            .iter()
            .filter_map(|e| match e {
                Effect::Send(ev) => Some(wire(ev)),
                _ => None,
            })
            .collect()
    }

    fn feed(s: &mut Session, frame: Value) -> Vec<Effect> {
        s.on_text(&frame.to_string()).unwrap()
    }

    fn setup() -> Setup {
        Setup::call(LiveModel::Live)
            .with_persona("小谷", "p")
            .with_instructions("i".repeat(100))
            .with_sync_tool("get_workspace_status", "status", &json!({ "type": "object" }))
            .unwrap()
    }

    fn live(setup: Setup, media: Value) -> Session {
        let (mut s, _) = Session::new(setup).unwrap();
        feed(
            &mut s,
            json!({ "action": "session_attached", "data": { "session_id": "s1", "memory_scope": "session", "delegation": "none" } }),
        );
        feed(&mut s, json!({ "action": "session.updated", "data": { "error": "" } }));
        feed(&mut s, json!({ "action": "media.configured", "data": media }));
        assert!(s.is_live());
        s
    }

    fn context(run: &str, chunk: &str) -> Value {
        json!({ "action": "response.audio.context", "data": { "run_id": run, "turn_id": "t", "chunk_id": chunk } })
    }

    /// 100 ms of 48 kHz mono PCM.
    const PCM_100MS: [u8; 9600] = [0; 9600];

    #[test]
    fn setup_runs_in_the_documented_order_and_reports_what_moss_agreed_to() {
        let mut setup = setup();
        setup.voice = Some("voice-1".into());
        setup.context = Some(ClientContext {
            time_zone: "Asia/Shanghai".into(),
        });
        let (mut s, first) = Session::new(setup).unwrap();
        assert_eq!(wire(&first)["action"], "attach_session");
        let out = feed(
            &mut s,
            json!({ "action": "session_attached", "data": { "session_id": "s1", "memory_scope": "session", "delegation": "none" } }),
        );
        assert_eq!(sent(&out), [json!({ "action": "change_voice", "voice_name": "voice-1" })]);
        let out = feed(&mut s, json!({ "action": "voice_changed", "data": { "name": "暖暖" } }));
        assert_eq!(sent(&out)[0]["action"], "session.update");
        let out = feed(&mut s, json!({ "action": "session.updated", "data": { "error": "" } }));
        assert_eq!(sent(&out)[0]["action"], "media.configure");
        let out = feed(
            &mut s,
            json!({ "action": "media.configured", "data": { "output_audio": { "format": "pcm16", "sample_rate": 24000 }, "playback": "client" } }),
        );
        let actions: Vec<_> = sent(&out).iter().map(|v| v["action"].as_str().unwrap().to_owned()).collect();
        assert_eq!(actions, ["media.mode", "client_context.update", "mic_state"]);
        let Some(Effect::Ready { session_id, output_pcm_rate }) = out.last() else {
            panic!("no Ready")
        };
        assert_eq!(session_id, "s1");
        assert_eq!(*output_pcm_rate, Some(24_000));
        assert_eq!(s.resume().attach.session_id.as_deref(), Some("s1"));
    }

    #[test]
    fn setup_fails_when_moss_refuses_or_changes_the_options() {
        let (mut s, _) = Session::new(setup()).unwrap();
        let err = s
            .on_text(r#"{"action":"session_attached","data":{"session_id":"s","memory_scope":"user","delegation":"none"}}"#)
            .unwrap_err();
        assert!(matches!(err, SessionError::Refused(_)));
        let (mut s, _) = Session::new(setup()).unwrap();
        feed(
            &mut s,
            json!({ "action": "session_attached", "data": { "session_id": "s", "memory_scope": "session", "delegation": "none" } }),
        );
        let err = s.on_text(r#"{"action":"session.updated","data":{"error":"bad tools"}}"#).unwrap_err();
        assert!(matches!(err, SessionError::Refused(e) if e == "bad tools"));
        let (mut s, _) = Session::new(setup()).unwrap();
        let err = s
            .on_text(r#"{"action":"error","data":{"error":{"code":"invalid_session_option","message":"m"}}}"#)
            .unwrap_err();
        assert!(matches!(err, SessionError::Refused(e) if e.starts_with("invalid_session_option")));
        let (mut s, _) = Session::new(setup()).unwrap();
        assert!(s.on_binary(&[0, 0]).is_err());
        let mut user = setup();
        user.attach.memory_scope = MemoryScope::User;
        assert!(Session::new(user).is_err());
    }

    #[test]
    fn receipts_follow_what_the_player_really_rendered() {
        let mut s = live(setup(), json!({}));
        feed(&mut s, context("r1", "c1"));
        let out = s.on_binary(&PCM_100MS).unwrap();
        assert!(matches!(&out[..], [Effect::Play { length, .. }] if *length == Duration::from_millis(100)));
        feed(&mut s, context("r1", "c2"));
        s.on_binary(&PCM_100MS).unwrap();
        assert!(
            sent(&feed(
                &mut s,
                json!({ "action": "response.audio.done", "data": { "run_id": "r1", "turn_id": "t" } })
            ))
            .is_empty()
        );
        assert!(s.on_played(Duration::from_millis(99)).is_empty());
        let first: Vec<_> = s.on_played(Duration::from_millis(100)).iter().map(wire).collect();
        assert_eq!(
            first,
            [json!({ "action": "playback.chunk.completed", "run_id": "r1", "turn_id": "t", "chunk_id": "c1" })]
        );
        let rest: Vec<_> = s.on_played(Duration::from_millis(200)).iter().map(wire).collect();
        assert_eq!(rest[1], json!({ "action": "playback.completed", "run_id": "r1", "turn_id": "t" }));
        assert_eq!(rest[0]["chunk_id"], "c2");
    }

    #[test]
    fn regression_a_stopped_reply_reports_its_heard_audio_and_drops_late_frames() {
        let mut s = live(setup(), json!({}));
        for chunk in ["c1", "c2"] {
            feed(&mut s, context("r1", chunk));
            s.on_binary(&PCM_100MS).unwrap();
        }
        let due = s.on_played(Duration::from_millis(130));
        assert_eq!(due.iter().map(wire).collect::<Vec<_>>()[0]["chunk_id"], "c1");
        let out = feed(&mut s, json!({ "action": "response.audio.stop", "data": { "run_id": "r1", "turn_id": "t" } }));
        assert!(matches!(out[0], Effect::Flush));
        assert_eq!(
            sent(&out),
            [json!({ "action": "playback.stopped", "run_id": "r1", "turn_id": "t", "played_audio_ms": 30 })]
        );
        feed(&mut s, context("r1", "c3"));
        assert!(s.on_binary(&PCM_100MS).unwrap().is_empty());
        assert!(feed(&mut s, json!({ "action": "response.audio.done", "data": { "run_id": "r1", "turn_id": "t" } })).is_empty());
        assert!(
            feed(
                &mut s,
                json!({ "action": "response.interrupted", "data": { "run_id": "r1", "turn_id": "t", "text": "我" } }),
            )
            .is_empty()
        );
        feed(&mut s, context("r2", "c1"));
        let out = s.on_binary(&PCM_100MS).unwrap();
        assert!(matches!(&out[..], [Effect::Play { length, .. }] if *length == Duration::from_millis(100)));
        let due: Vec<_> = s.on_played(Duration::from_millis(230)).iter().map(wire).collect();
        assert_eq!(
            due,
            [json!({ "action": "playback.chunk.completed", "run_id": "r2", "turn_id": "t", "chunk_id": "c1" })]
        );
    }

    #[test]
    fn server_playback_sends_no_receipts_and_mp3_tails_join_the_last_chunk() {
        let mut s = live(
            setup(),
            json!({ "output_audio": { "format": "mp3", "sample_rate": 16000 }, "playback": "server" }),
        );
        feed(
            &mut s,
            json!({ "action": "response.audio.context", "data": { "run_id": "r", "turn_id": "t", "chunk_id": "c", "duration_ms": 40 } }),
        );
        s.on_binary(&[1, 2, 3]).unwrap();
        let tail = s.on_binary(&[4]).unwrap();
        assert!(matches!(&tail[..], [Effect::Play { length, .. }] if length.is_zero()));
        feed(&mut s, json!({ "action": "response.audio.done", "data": { "run_id": "r", "turn_id": "t" } }));
        assert!(s.on_played(Duration::from_secs(1)).is_empty());
        let mut pcm = live(setup(), json!({}));
        assert!(pcm.on_binary(&PCM_100MS).is_err());
    }

    #[test]
    fn a_tool_call_runs_once_and_its_answer_is_confirmed_before_the_reply() {
        let mut s = live(setup(), json!({}));
        let call = json!({ "call_id": "c1", "name": "get_workspace_status", "arguments": "{\"question\":\"几张工单\"}" });
        let out = feed(&mut s, json!({ "action": "response.function_call_arguments.done", "data": call }));
        let [Effect::ToolCall(call_seen)] = &out[..] else { panic!("no tool call") };
        assert_eq!(call_seen.arguments::<Value>().unwrap()["question"], "几张工单");
        let mut repeat = call.clone();
        repeat["type"] = "function_call".into();
        repeat["status"] = "completed".into();
        let out = feed(
            &mut s,
            json!({ "action": "response.done", "data": { "response": { "status": "completed", "output": [repeat] } } }),
        );
        assert!(out.is_empty());
        let answer = s.tool_output("c1", "3 张").unwrap().unwrap();
        assert_eq!(
            wire(&answer),
            json!({ "action": "conversation.item.create", "item": { "type": "function_call_output", "call_id": "c1", "output": "3 张" } })
        );
        assert!(matches!(s.tool_output("c1", "again"), Err(SessionError::UnknownCall(_))));
        let out = feed(
            &mut s,
            json!({ "action": "conversation.item.created", "data": { "item": { "type": "function_call_output", "call_id": "c1" } } }),
        );
        assert_eq!(sent(&out), [json!({ "action": "response.create", "response": { "call_ids": ["c1"] } })]);
        assert!(
            feed(
                &mut s,
                json!({ "action": "conversation.item.created", "data": { "item": { "type": "function_call_output", "call_id": "c1" } } })
            )
            .is_empty()
        );
    }

    #[test]
    fn a_cancelled_call_drops_its_late_result() {
        let mut s = live(setup(), json!({}));
        feed(
            &mut s,
            json!({ "action": "response.function_call_arguments.done", "data": { "call_id": "c9", "name": "t", "arguments": "{}" } }),
        );
        let out = feed(
            &mut s,
            json!({ "action": "response.function_call.cancel_requested", "data": { "call_id": "c9", "reason": "user" } }),
        );
        assert!(matches!(&out[..], [Effect::ToolCancelled { call_id, .. }] if call_id == "c9"));
        assert!(s.tool_output("c9", "late").unwrap().is_none());
        // Duplicate cancel is ignored.
        assert!(
            feed(
                &mut s,
                json!({ "action": "response.function_call.cancel_requested", "data": { "call_id": "c9", "reason": "user" } }),
            )
            .is_empty()
        );
    }

    #[test]
    fn cancel_after_async_dispatch_ack_still_emits_tool_cancelled_once() {
        let mut s = live(setup(), json!({}));
        feed(
            &mut s,
            json!({ "action": "response.function_call_arguments.done", "data": { "call_id": "c-async", "name": "t", "arguments": "{}" } }),
        );
        assert!(s.tool_output("c-async", r#"{"status":"dispatched"}"#).unwrap().is_some());
        let out = feed(
            &mut s,
            json!({ "action": "response.function_call.cancel_requested", "data": { "call_id": "c-async", "reason": "barge_in" } }),
        );
        assert!(matches!(&out[..], [Effect::ToolCancelled { call_id, .. }] if call_id == "c-async"));
        // Second cancel for the same call is ignored.
        assert!(
            feed(
                &mut s,
                json!({ "action": "response.function_call.cancel_requested", "data": { "call_id": "c-async", "reason": "barge_in" } }),
            )
            .is_empty()
        );
    }

    #[test]
    fn cut_while_pending_does_not_discard_next_runs_audio_or_break_context_pairing() {
        let mut s = live(setup(), json!({}));
        // r1 sends AudioContext, then is stopped before its binary frame arrives.
        feed(&mut s, context("r1", "c1"));
        let cut = feed(&mut s, json!({ "action": "response.audio.stop", "data": { "run_id": "r1", "turn_id": "t" } }));
        assert_eq!(
            sent(&cut),
            [json!({ "action": "playback.stopped", "run_id": "r1", "turn_id": "t", "played_audio_ms": 0 })]
        );
        // r2 immediately begins with AudioContext + binary + next AudioContext.
        feed(&mut s, context("r2", "c1"));
        let played = s.on_binary(&PCM_100MS).unwrap();
        assert!(matches!(&played[..], [Effect::Play { length, .. }] if *length == Duration::from_millis(100)));
        feed(&mut s, context("r2", "c2"));
        let played2 = s.on_binary(&PCM_100MS).unwrap();
        assert!(matches!(&played2[..], [Effect::Play { length, .. }] if *length == Duration::from_millis(100)));
    }

    #[test]
    fn caller_frames_are_checked_against_limits() {
        let mut s = live(setup(), json!({}));
        assert!(s.append_commentary("ev-1", "进度更新").is_ok());
        assert!(s.append_commentary("", "进度更新").is_err());
        assert!(matches!(s.append_commentary("ev-2", "x".repeat(2001)), Err(SessionError::Limit(_))));
        let mut bad_setup = setup();
        bad_setup.media = MediaConfig {
            output_audio: Some(OutputAudio {
                format: OutputFormat::Opus,
                sample_rate: Some(24_000),
                bitrate: None,
            }),
            ..MediaConfig::default()
        };
        assert!(matches!(Session::new(bad_setup), Err(SessionError::Limit(_))));
    }

    #[test]
    fn a_muted_microphone_streams_tagged_silence() {
        let mut s = live(setup(), json!({}));
        assert_eq!(s.uplink(&[5, 5]).unwrap(), [0, 5, 5]);
        assert_eq!(wire(&s.set_mic(false).unwrap()), json!({ "action": "mic_state", "enabled": false }));
        assert!(s.set_mic(false).is_none());
        assert_eq!(s.uplink(&[5, 5]).unwrap(), [0, 0, 0]);
        assert!(s.push_mic(&[5u8; 320]).is_empty());
        let frames = s.push_mic(&[5u8; 320]);
        assert_eq!(frames.len(), 1);
        assert_eq!(frames[0].len(), 641);
        assert_eq!(&frames[0], &[0u8; 641]);
    }

    #[test]
    fn closing_ends_the_session_and_invites_a_resume() {
        let mut s = live(setup(), json!({}));
        let out = feed(
            &mut s,
            json!({ "action": "session.closing", "data": { "code": 4000, "reason": "drain", "reconnect": true } }),
        );
        assert!(matches!(&out[..], [Effect::Closing { code, reconnect, .. }] if *reconnect == Some(true) && code.as_deref() == Some("4000")));
        assert!(!s.is_live());
        let (mut again, first) = Session::new(s.resume()).unwrap();
        assert_eq!(wire(&first)["session_id"], "s1");
        feed(&mut again, json!({ "action": "session_attached", "data": { "session_id": "s1" } }));
        assert!(again.resumed());
    }

    #[test]
    fn client_delegation_routes_events_and_outbound_frames_on_single_session() {
        let setup = Setup::call(LiveModel::Live).with_client_delegation();
        let (mut s, first) = Session::new(setup).unwrap();
        assert_eq!(wire(&first)["delegation"]["type"], "client");

        let attached_effects = feed(
            &mut s,
            json!({ "action": "session_attached", "data": { "session_id": "s-del", "memory_scope": "session", "delegation": "client" } }),
        );
        assert!(attached_effects.iter().any(|e| matches!(
            e,
            Effect::DelegationEvent(InboundEvent::SessionAttached { session_id, delegation, .. })
                if session_id == "s-del" && delegation == "client"
        )));
        feed(&mut s, json!({ "action": "session.updated", "data": { "error": "" } }));
        feed(&mut s, json!({ "action": "media.configured", "data": {} }));
        assert!(s.is_live());

        let created = feed(
            &mut s,
            json!({
                "action": "session.delegation.created",
                "data": {
                    "delegation": { "id": "d-1", "target": "client" },
                    "objective": "inspect repo status",
                    "purpose": "task",
                    "context": [{ "role": "user", "content": "check repo" }]
                }
            }),
        );
        assert!(matches!(
            &created[..],
            [Effect::DelegationEvent(InboundEvent::DelegationCreated(d))] if d.delegation_id == "d-1"
        ));

        let thinking = s
            .send_delegation_frame(OutboundFrame::ThinkingAppend {
                event_id: "ev-t1".into(),
                delegation_id: "d-1".into(),
                content: "running git status".into(),
                status: AppendStatus::InProgress,
            })
            .unwrap();
        assert_eq!(wire(&thinking)["action"], "session.thinking.append");
        assert_eq!(wire(&thinking)["delegation_id"], "d-1");

        let acked = feed(
            &mut s,
            json!({ "action": "session.thinking.appended", "data": { "client_event_id": "ev-t1", "delegation_id": "d-1" } }),
        );
        assert!(matches!(
            &acked[..],
            [Effect::DelegationEvent(InboundEvent::ThinkingAppended { client_event_id: Some(id), .. })] if id == "ev-t1"
        ));

        let cancelled = feed(
            &mut s,
            json!({ "action": "session.delegation.cancelled", "data": { "delegation_id": "d-1", "reason": "user_cancelled" } }),
        );
        assert!(matches!(
            &cancelled[..],
            [Effect::DelegationEvent(InboundEvent::DelegationCancelled { delegation_id, .. })] if delegation_id == "d-1"
        ));
    }

    #[test]
    fn video_state_refuses_enable_until_media_configured_confirms_video_stream() {
        let mut s = live(setup(), json!({}));
        assert!(!s.video_stream_negotiated());
        assert!(matches!(s.set_video_state(VideoSource::Camera, true), Err(SessionError::Refused(_))));
        assert!(matches!(s.set_video_stream_focus(VideoSource::Screen), Err(SessionError::Refused(_))));
        // Turning video off is always allowed even without negotiated stream.
        assert_eq!(
            wire(&s.set_video_state(VideoSource::Camera, false).unwrap()),
            json!({ "action": "video.state", "source": "camera", "enabled": false })
        );

        let mut with_video = live(
            setup().with_video_stream(VideoStreamConfig {
                codec: crate::moss::VideoCodec::H264,
                width: Some(1280),
                height: Some(720),
                fps: Some(1),
                bitrate: None,
            }),
            json!({ "video_stream": { "codec": "h264", "fps": 1, "width": 1280, "height": 720 } }),
        );
        assert!(with_video.video_stream_negotiated());
        assert_eq!(
            wire(&with_video.set_video_state(VideoSource::Screen, true).unwrap()),
            json!({ "action": "video.state", "source": "screen", "enabled": true })
        );
        assert_eq!(
            wire(&with_video.set_video_stream_focus(VideoSource::Screen).unwrap()),
            json!({ "action": "video.stream_focus", "source": "screen" })
        );
    }
}
