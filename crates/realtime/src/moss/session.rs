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

use super::error::Limit;
use super::frame;
use super::live::{
    Attach, Attached, AudioContext, BinaryProtocol, ChunkRef, ClientContext, ClientEvent, Closing, DecodeError, EndStatus, Endpoint, ID_BYTES,
    INSTRUCTIONS_CHARS, InputFormat, ItemKind, MediaConfig, MediaConfigured, MemoryScope, OutputFormat, PlaybackMode, ResponseCreate, ServerEvent,
    SessionPatch, ToolCall, ToolCancel, ToolOutputItem, TurnRef, action_of, decode,
};

/// How long setup may take before the caller gives up.
pub const SETUP_TIMEOUT: Duration = Duration::from_secs(20);
/// Ended runs, seen chunks and seen calls are remembered this far back.
const REMEMBERED: usize = 512;

/// Everything one session asks for. [`Session::resume`] hands it back with the session id filled in.
#[derive(Debug, Clone)]
pub struct Setup {
    pub endpoint: Endpoint,
    pub attach: Attach,
    pub voice: Option<String>,
    pub session: SessionPatch,
    pub media: MediaConfig,
    pub context: Option<ClientContext>,
    /// Microphone state once live.
    pub mic: bool,
}

impl Setup {
    pub fn new(endpoint: Endpoint) -> Self {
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
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Phase {
    Attaching,
    Voicing,
    Configuring,
    Negotiating,
    Live,
    Closed,
}

#[derive(Debug)]
pub enum Effect {
    Send(ClientEvent),
    /// Setup is done; open the player for `media.output()`.
    Ready {
        session_id: String,
        media: MediaConfigured,
    },
    /// Queue this audio. Its receipt goes out once [`Session::on_played`] passes its end.
    Play {
        chunk: ChunkRef,
        audio: Vec<u8>,
        length: Duration,
    },
    /// Stop the player now and drop everything queued.
    Flush,
    ToolCall(ToolCall),
    /// Stop that call; a result that still arrives is dropped by [`Session::tool_output`].
    ToolCancelled(ToolCancel),
    /// Transcripts, speech activity, delegation, acknowledgements and errors, for the caller to show or act on.
    Heard(ServerEvent),
    /// MOSS is closing the session; `reconnect` invites [`Session::resume`].
    Closing(Closing),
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
    #[error("the session sends `{0}` itself")]
    Managed(&'static str),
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

    fn drain(&mut self, receipts: bool) -> Vec<ClientEvent> {
        let mut out = Vec::new();
        while self.queue.front().is_some_and(|q| q.end <= self.played) {
            let Some(done) = self.queue.pop_front() else { break };
            if receipts {
                out.push(ClientEvent::ChunkPlayed(done.chunk));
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
                out.push(ClientEvent::PlaybackCompleted(turn));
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
                out.push(Effect::Send(ClientEvent::PlaybackStopped {
                    run_id: turn.run_id,
                    turn_id: turn.turn_id,
                    played_audio_ms: heard.as_millis() as u64,
                }));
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
        self.cancelled.insert(call_id.to_owned());
        self.open.remove(call_id)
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
    instructions: usize,
    appended: usize,
    playback: Playback,
    calls: Calls,
}

impl Session {
    /// Checks `setup` against the documented limits and returns the session with its first frame.
    pub fn new(setup: Setup) -> Result<(Self, ClientEvent), SessionError> {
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
        let first = ClientEvent::Attach(setup.attach.clone());
        let instructions = setup.session.instructions.as_deref().map_or(0, |i| i.chars().count());
        Ok((
            Self {
                setup,
                phase: Phase::Attaching,
                session_id: None,
                resumed: false,
                media: MediaConfigured::default(),
                mic: false,
                instructions,
                appended: 0,
                playback: Playback::default(),
                calls: Calls::default(),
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

    pub fn phase(&self) -> Phase {
        self.phase
    }

    pub fn session_id(&self) -> Option<&str> {
        self.session_id.as_deref()
    }

    /// MOSS continued the session asked for in `attach.session_id`.
    pub fn resumed(&self) -> bool {
        self.resumed
    }

    pub fn media(&self) -> &MediaConfigured {
        &self.media
    }

    pub fn on_text(&mut self, raw: &str) -> Result<Vec<Effect>, SessionError> {
        let event = decode(raw)?;
        if event == ServerEvent::Unknown {
            tracing::debug!(
                action = action_of(raw).as_deref().unwrap_or("?"),
                "MOSS frame this client does not know; ignored"
            );
            return Ok(Vec::new());
        }
        self.on_event(event)
    }

    pub fn on_event(&mut self, event: ServerEvent) -> Result<Vec<Effect>, SessionError> {
        let mut out = Vec::new();
        match (self.phase, event) {
            (Phase::Closed, _) | (_, ServerEvent::Unknown) => {}
            (_, ServerEvent::Closing { data }) => {
                self.phase = Phase::Closed;
                out.push(Effect::Closing(data));
            }
            (Phase::Attaching, ServerEvent::Attached { data }) => self.attached(data, &mut out)?,
            (Phase::Voicing, ServerEvent::VoiceChanged { .. }) => self.configure(&mut out),
            (Phase::Configuring, ServerEvent::SessionUpdated { data }) => {
                if let Some(error) = data.error {
                    return Err(SessionError::Refused(error));
                }
                self.phase = Phase::Negotiating;
                out.push(Effect::Send(ClientEvent::MediaConfigure(self.setup.media.clone())));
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
            (_, event) => out.push(Effect::Heard(event)),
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
                (OutputFormat::Mp3, Some(chunk)) => Ok(vec![Effect::Play {
                    chunk,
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
        self.playback.queue(chunk.clone(), length);
        let mut out = vec![Effect::Play {
            chunk,
            audio: audio.to_vec(),
            length,
        }];
        if length.is_zero() {
            out.extend(self.receipts().into_iter().map(Effect::Send));
        }
        Ok(out)
    }

    /// The player has rendered `position` of the audio handed out by [`Effect::Play`]; returns the receipts now due.
    pub fn on_played(&mut self, position: Duration) -> Vec<ClientEvent> {
        self.playback.played = self.playback.played.max(position);
        self.receipts()
    }

    /// Tags one uplink audio payload; a muted microphone streams PCM silence of the same length.
    pub fn uplink(&self, audio: &[u8]) -> Option<Vec<u8>> {
        if self.phase != Phase::Live {
            return None;
        }
        if self.mic {
            return Some(frame::audio(audio));
        }
        let opus = self.media.input_audio.is_some_and(|i| i.format == InputFormat::Opus);
        (!opus).then(|| frame::silent_audio(audio.len()))
    }

    pub fn set_mic(&mut self, enabled: bool) -> Option<ClientEvent> {
        if self.phase != Phase::Live || self.mic == enabled {
            return None;
        }
        self.mic = enabled;
        Some(ClientEvent::MicState { enabled })
    }

    /// The answer to a call from [`Effect::ToolCall`]; `None` when MOSS already cancelled it.
    /// `response.create` follows by itself once MOSS confirms the item.
    pub fn tool_output(&mut self, call_id: &str, output: impl Into<String>) -> Result<Option<ClientEvent>, SessionError> {
        if self.phase != Phase::Live {
            return Err(SessionError::NotLive);
        }
        if !self.calls.answer(call_id)? {
            return Ok(None);
        }
        Ok(Some(ClientEvent::ToolOutput {
            item: ToolOutputItem {
                kind: ItemKind::FunctionCallOutput,
                call_id: call_id.to_owned(),
                output: output.into(),
            },
        }))
    }

    /// Checks a frame the caller wants to send while live and returns it to send.
    pub fn request(&mut self, event: ClientEvent) -> Result<ClientEvent, SessionError> {
        if self.phase != Phase::Live {
            return Err(SessionError::NotLive);
        }
        event.check()?;
        match &event {
            ClientEvent::Attach(_) => return Err(SessionError::Managed("attach_session")),
            ClientEvent::MediaMode { .. } => return Err(SessionError::Managed("media.mode")),
            ClientEvent::ChunkPlayed(_) | ClientEvent::PlaybackCompleted(_) | ClientEvent::PlaybackStopped { .. } => {
                return Err(SessionError::Managed("playback receipts"));
            }
            ClientEvent::ToolOutput { .. } | ClientEvent::ResponseCreate { .. } => return Err(SessionError::Managed("tool results")),
            ClientEvent::MicState { enabled } => self.mic = *enabled,
            ClientEvent::SessionUpdate { session } => {
                if let Some(i) = &session.instructions {
                    let base = i.chars().count();
                    Limit::count("session instructions with appends", base + self.appended, 0, INSTRUCTIONS_CHARS)?;
                    self.instructions = base;
                }
            }
            ClientEvent::AppendInstructions(a) => {
                let total = self.instructions + self.appended + a.content.chars().count();
                Limit::count("session instructions with appends", total, 0, INSTRUCTIONS_CHARS)?;
                self.appended = total - self.instructions;
            }
            ClientEvent::ChangeVoice { .. }
            | ClientEvent::MediaConfigure(_)
            | ClientEvent::OutputConfigure(_)
            | ClientEvent::ClientContext { .. }
            | ClientEvent::VideoState { .. }
            | ClientEvent::VideoFocus { .. }
            | ClientEvent::AppendThinking(_)
            | ClientEvent::AppendCommentary(_)
            | ClientEvent::AttachFiles { .. }
            | ClientEvent::SubmitDelegation { .. }
            | ClientEvent::ListDelegations
            | ClientEvent::CancelDelegation { .. }
            | ClientEvent::ReviseToolTask { .. }
            | ClientEvent::CancelToolTask { .. }
            | ClientEvent::Ping { .. } => {}
        }
        Ok(event)
    }

    fn receipts(&mut self) -> Vec<ClientEvent> {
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
        self.session_id = Some(data.session_id);
        match &self.setup.voice {
            Some(voice) => {
                self.phase = Phase::Voicing;
                out.push(Effect::Send(ClientEvent::ChangeVoice { voice_name: voice.clone() }));
            }
            None => self.configure(out),
        }
        Ok(())
    }

    fn configure(&mut self, out: &mut Vec<Effect>) {
        self.phase = Phase::Configuring;
        out.push(Effect::Send(ClientEvent::SessionUpdate {
            session: self.setup.session.clone(),
        }));
    }

    fn negotiated(&mut self, data: MediaConfigured, out: &mut Vec<Effect>) -> Result<(), SessionError> {
        if let Some(error) = data.error {
            return Err(SessionError::Refused(error));
        }
        self.media = data.clone();
        self.phase = Phase::Live;
        self.mic = self.setup.mic;
        out.push(Effect::Send(ClientEvent::MediaMode {
            binary_protocol: BinaryProtocol::TaggedV1,
        }));
        if let Some(context) = &self.setup.context {
            out.push(Effect::Send(ClientEvent::ClientContext { context: context.clone() }));
        }
        out.push(Effect::Send(ClientEvent::MicState { enabled: self.mic }));
        out.push(Effect::Ready {
            session_id: self.session_id.clone().unwrap_or_default(),
            media: data,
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
            ServerEvent::Interrupted { data } => {
                out.extend(self.playback.cut(&data.run_id, receipts));
                out.push(Effect::Heard(ServerEvent::Interrupted { data }));
            }
            ServerEvent::ResponseEnded { data } => {
                if matches!(data.status, EndStatus::Aborted | EndStatus::Failed) {
                    out.extend(self.playback.cut(&data.run_id, receipts));
                }
                out.push(Effect::Heard(ServerEvent::ResponseEnded { data }));
            }
            ServerEvent::ToolCall { data } => out.extend(self.calls.offer(data).map(Effect::ToolCall)),
            ServerEvent::ResponseDone { data } => {
                for call in data.calls() {
                    out.extend(self.calls.offer(call.clone()).map(Effect::ToolCall));
                }
            }
            ServerEvent::ToolCancel { data } => {
                if self.calls.cancel(&data.call_id) {
                    out.push(Effect::ToolCancelled(data));
                }
            }
            ServerEvent::ItemCreated { data } => {
                if data.item.kind == ItemKind::FunctionCallOutput && self.calls.acknowledged(&data.item.call_id) {
                    out.push(Effect::Send(ClientEvent::ResponseCreate {
                        response: ResponseCreate {
                            call_ids: vec![data.item.call_id],
                        },
                    }));
                }
            }
            ServerEvent::MediaConfigured { data } => {
                if data.error.is_none() {
                    self.media = data.clone();
                }
                out.push(Effect::Heard(ServerEvent::MediaConfigured { data }));
            }
            ServerEvent::Attached { .. } => return Err(protocol("session_attached arrived twice")),
            other => out.push(Effect::Heard(other)),
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use serde_json::{Value, json};

    use super::*;
    use crate::moss::live::{Append, ExecutionMode, OutputAudio, Patch, Persona, Tool};
    use crate::moss::model::LiveModel;

    fn wire(e: &ClientEvent) -> Value {
        serde_json::from_str(&e.encode()).unwrap()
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
        let mut setup = Setup::new(Endpoint::new(LiveModel::Live));
        setup.session = SessionPatch {
            persona: Patch::Set(Persona {
                name: "小谷".into(),
                aliases: vec![],
                prompt: "p".into(),
            }),
            instructions: Some("i".repeat(100)),
            tools: Some(vec![
                Tool::function("ask_orchestrator", "ask", &json!({ "type": "object" }), ExecutionMode::Sync).unwrap(),
            ]),
        };
        setup
    }

    fn live(setup: Setup, media: Value) -> Session {
        let (mut s, _) = Session::new(setup).unwrap();
        feed(
            &mut s,
            json!({ "action": "session_attached", "data": { "session_id": "s1", "memory_scope": "session", "delegation": "none" } }),
        );
        feed(&mut s, json!({ "action": "session.updated", "data": { "error": "" } }));
        feed(&mut s, json!({ "action": "media.configured", "data": media }));
        assert_eq!(s.phase(), Phase::Live);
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
            location: None,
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
        let Some(Effect::Ready { session_id, media }) = out.last() else {
            panic!("no Ready")
        };
        assert_eq!(session_id, "s1");
        assert_eq!(media.output().pcm_rate(), Some(24_000));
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
        let out = feed(
            &mut s,
            json!({ "action": "response.interrupted", "data": { "run_id": "r1", "turn_id": "t", "text": "我" } }),
        );
        assert!(matches!(&out[..], [Effect::Heard(ServerEvent::Interrupted { .. })]));
        feed(&mut s, context("r2", "c1"));
        let out = s.on_binary(&PCM_100MS).unwrap();
        assert!(matches!(&out[..], [Effect::Play { chunk, .. }] if chunk.run_id == "r2"));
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
        assert!(matches!(&tail[..], [Effect::Play { chunk, length, .. }] if chunk.chunk_id == "c" && length.is_zero()));
        feed(&mut s, json!({ "action": "response.audio.done", "data": { "run_id": "r", "turn_id": "t" } }));
        assert!(s.on_played(Duration::from_secs(1)).is_empty());
        let mut pcm = live(setup(), json!({}));
        assert!(pcm.on_binary(&PCM_100MS).is_err());
    }

    #[test]
    fn a_tool_call_runs_once_and_its_answer_is_confirmed_before_the_reply() {
        let mut s = live(setup(), json!({}));
        let call = json!({ "call_id": "c1", "name": "ask_orchestrator", "arguments": "{\"question\":\"几张工单\"}" });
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
        assert!(matches!(&out[..], [Effect::ToolCancelled(c)] if c.call_id == "c9"));
        assert!(s.tool_output("c9", "late").unwrap().is_none());
    }

    #[test]
    fn caller_frames_are_checked_against_limits_and_the_instruction_budget() {
        let mut s = live(setup(), json!({}));
        assert!(matches!(
            s.request(ClientEvent::PlaybackCompleted(TurnRef::default())),
            Err(SessionError::Managed(_))
        ));
        let mut append = Append::new("x".repeat(2000));
        for _ in 0..7 {
            s.request(ClientEvent::AppendInstructions(append.clone())).unwrap();
        }
        append.content = "x".repeat(1901);
        assert!(matches!(s.request(ClientEvent::AppendInstructions(append)), Err(SessionError::Limit(_))));
        assert!(s.request(ClientEvent::AppendInstructions(Append::new("x".repeat(1900)))).is_ok());
        let media = MediaConfig {
            output_audio: Some(OutputAudio {
                format: OutputFormat::Opus,
                sample_rate: Some(24_000),
                bitrate: None,
            }),
            ..MediaConfig::default()
        };
        assert!(matches!(s.request(ClientEvent::MediaConfigure(media)), Err(SessionError::Limit(_))));
    }

    #[test]
    fn a_muted_microphone_streams_tagged_silence() {
        let mut s = live(setup(), json!({}));
        assert_eq!(s.uplink(&[5, 5]).unwrap(), [0, 5, 5]);
        assert_eq!(wire(&s.set_mic(false).unwrap()), json!({ "action": "mic_state", "enabled": false }));
        assert!(s.set_mic(false).is_none());
        assert_eq!(s.uplink(&[5, 5]).unwrap(), [0, 0, 0]);
    }

    #[test]
    fn closing_ends_the_session_and_invites_a_resume() {
        let mut s = live(setup(), json!({}));
        let out = feed(
            &mut s,
            json!({ "action": "session.closing", "data": { "code": 4000, "reason": "drain", "reconnect": true } }),
        );
        assert!(matches!(&out[..], [Effect::Closing(c)] if c.reconnect == Some(true) && c.code.as_deref() == Some("4000")));
        assert_eq!(s.phase(), Phase::Closed);
        let (mut again, first) = Session::new(s.resume()).unwrap();
        assert_eq!(wire(&first)["session_id"], "s1");
        feed(&mut again, json!({ "action": "session_attached", "data": { "session_id": "s1" } }));
        assert!(again.resumed());
    }
}
