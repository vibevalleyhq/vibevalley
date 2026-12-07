use std::collections::{HashMap, HashSet};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};

use tokio::sync::mpsc;
use v_core::sync::{CancellationToken, Mutex};
use vibevalley_core::i18n::t;
use vibevalley_media::moss::{DelegationBridge, InboundEvent, LiveError, LiveErrorCode, LiveModel, RunnerOptions, Setup, ToolCall, sender_fn};
use vibevalley_protocol::{ApiError, ApiErrorDetail, BizCode, Millis, NoticeLevel, TRANSCRIPTION_MODELS, Validation, VoiceCall, VoiceFix, VoiceGrant};

use super::moss::{self, HttpTranscriber, Realtime, Transcriber, Verdict, VoiceToolSpec};
use crate::context::Context;
use crate::context::api::{LiveVoiceLine, LiveVoiceOutbound};
use crate::setting::{Account, Secret, Setting, Use};

/// How long an unused grant stays valid before expiring.
const GRANT_TTL_SECONDS: Millis = 3600;
/// What a MOSS call holds for its model until the session takes its settings.
const MOSS_PENDING_MAX: usize = 8;
const MOSS_PIECE_MAX: usize = 16_000;
/// The tool calls one MOSS session may make, and at once.
const MOSS_TOOL_CALLS: usize = 64;
const MOSS_TOOLS_AT_ONCE: usize = 4;
/// Bounded outbound frame queue capacity for MOSS Live socket delivery.
const MOSS_OUTGOING_CAP: usize = 256;
/// Bounded inbound MOSS Live tool-call queue capacity.
const MOSS_TOOL_QUEUE_CAP: usize = 64;

fn unavailable(reason: impl Into<String>, settings: Option<VoiceFix>) -> ApiError {
    ApiError {
        biz_code: BizCode::VoiceUnavailable,
        message: reason.into(),
        detail: ApiErrorDetail {
            next: None,
            settings,
            fix: None,
        },
    }
}

pub(crate) fn failed(reason: impl std::fmt::Display) -> ApiError {
    ApiError::new(BizCode::VoiceCallFailed, reason.to_string())
}

/// Dependencies for constructing pure [`Voice`].
pub struct Parts {
    pub ctx: Arc<Context>,
    pub setting: Arc<Setting>,
    /// Optional MOSS Live key probe override (tests).
    pub realtime: Option<Arc<dyn Realtime>>,
    /// Optional MOSS transcription client override (tests).
    pub transcriber: Option<Arc<dyn Transcriber>>,
}

#[derive(Clone, PartialEq)]
enum GrantPhase {
    Issued,
    On,
}

struct Grant {
    expires: Millis,
    phase: GrantPhase,
}

/// A MOSS call's way to its model: shared by the call and the host's line,
/// whichever comes first.
#[derive(Default)]
struct MossShared {
    phase: Mutex<MossPhase>,
}

enum MossPhase {
    /// Commentary waits in `pending` until the session becomes live.
    Waiting {
        pending: Vec<String>,
    },
    Ready {
        out: mpsc::Sender<LiveVoiceOutbound>,
    },
    Closed,
}

impl Default for MossPhase {
    fn default() -> MossPhase {
        MossPhase::Waiting { pending: vec![] }
    }
}

struct Call {
    moss: Arc<MossShared>,
    grant: GrantKey,
    greeting: String,
    hung_up: AtomicBool,
}

type GrantKey = (String, String);

#[derive(Default)]
struct State {
    grants: HashMap<GrantKey, Grant>,
    calls: HashMap<String, Arc<Call>>,
    moss: Option<Arc<MossShared>>,
    live_line: bool,
    stopped: bool,
}

/// Inbound MOSS Live fast tool call emitted by [`MossLine`] for orchestration handling.
pub struct MossToolRequest {
    pub call_id: String,
    pub name: String,
    pub arguments: String,
    pub cancel: CancellationToken,
    shared: Arc<MossShared>,
    tools: Arc<Mutex<Tools>>,
    out: mpsc::Sender<LiveVoiceOutbound>,
    responded: bool,
}

const OUTBOUND_SEND_TIMEOUT: std::time::Duration = std::time::Duration::from_secs(5);

fn send_outbound_reliable(out: &mpsc::Sender<LiveVoiceOutbound>, msg: LiveVoiceOutbound) {
    match out.try_send(msg) {
        Ok(()) => {}
        Err(mpsc::error::TrySendError::Full(msg)) => {
            let tx = out.clone();
            v_core::task::spawn(async move {
                match v_core::task::timeout(OUTBOUND_SEND_TIMEOUT, tx.send(msg)).await {
                    Ok(Ok(())) => {}
                    Ok(Err(_)) => tracing::debug!("voice outbound channel closed before frame could be delivered"),
                    Err(_) => tracing::warn!("voice outbound frame timed out after {:?} under backpressure", OUTBOUND_SEND_TIMEOUT),
                }
            });
        }
        Err(mpsc::error::TrySendError::Closed(_)) => {}
    }
}

impl MossToolRequest {
    /// Sends the tool result back onto the active MOSS Live socket.
    pub fn respond(mut self, answer: &str, is_error: bool) {
        self.responded = true;
        let answer = if answer.is_empty() {
            t("server.voice.moss.toolFailed", &[])
        } else {
            answer.to_string()
        };
        self.tools.lock().in_flight.remove(&self.call_id);
        if self.cancel.is_cancelled() || matches!(*self.shared.phase.lock(), MossPhase::Closed) {
            return;
        }
        send_outbound_reliable(
            &self.out,
            LiveVoiceOutbound::ToolAnswer {
                call_id: self.call_id.clone(),
                output: answer,
                is_error,
            },
        );
    }
}

impl Drop for MossToolRequest {
    fn drop(&mut self) {
        if !self.responded {
            self.tools.lock().in_flight.remove(&self.call_id);
        }
    }
}

pub struct Voice {
    ctx: Arc<Context>,
    setting: Arc<Setting>,
    realtime: Arc<dyn Realtime>,
    transcriber: Arc<dyn Transcriber>,
    state: Mutex<State>,
    commentary: AtomicU64,
}

/// A uniform draw below `n`.
fn random_below(n: u128) -> u128 {
    uuid::Uuid::new_v4().as_u128() % n
}

fn new_channel(at: Millis) -> String {
    const LETTERS: &[u8] = b"0123456789abcdefghijklmnopqrstuvwxyz";
    let tail: String = (0..6).map(|_| LETTERS[random_below(36) as usize] as char).collect();
    format!("vibevalley-{at}-{tail}")
}

fn new_uid() -> String {
    (random_below(9_999_000) + 1000).to_string()
}

#[derive(Debug, Clone, Copy, thiserror::Error)]
#[error("MOSS commentary unavailable or full")]
struct CommentaryUnavailable;

impl Voice {
    pub fn open(p: Parts) -> Arc<Voice> {
        let realtime = p.realtime.unwrap_or_else(|| Arc::new(moss::HttpProbe(p.ctx.http.clone())));
        let transcriber = p.transcriber.unwrap_or_else(|| Arc::new(HttpTranscriber(p.ctx.http.clone())));
        Arc::new(Voice {
            ctx: p.ctx,
            setting: p.setting,
            realtime,
            transcriber,
            state: Mutex::default(),
            commentary: AtomicU64::new(0),
        })
    }

    pub fn warn(&self, what: &str, why: impl std::fmt::Display) {
        self.ctx.live.publish_notice(self.ctx.now(), NoticeLevel::Warn, format!("{what}: {why}"));
    }

    pub(crate) fn stopped() -> ApiError {
        unavailable(t("server.voice.stopped", &[]), None)
    }

    pub fn ensure_running(&self) -> Result<(), ApiError> {
        if self.state.lock().stopped {
            return Err(Self::stopped());
        }
        Ok(())
    }

    pub fn can_transcribe(&self) -> bool {
        self.setting
            .providers()
            .account(Use::Transcription)
            .is_some_and(|account| TRANSCRIPTION_MODELS.contains(&account.model.as_str()))
    }

    /// The account MOSS Live calls on, or why there is none, as the voice page says it.
    fn live_account(&self) -> Result<Account, ApiError> {
        self.setting
            .providers()
            .account(Use::Live)
            .ok_or_else(|| unavailable(t("server.voice.moss.noKey", &[]), Some(VoiceFix::Moss)))
    }

    fn live_model(account: &Account) -> Result<LiveModel, ApiError> {
        account
            .model
            .parse::<LiveModel>()
            .map_err(|err| unavailable(err.to_string(), Some(VoiceFix::Moss)))
    }

    /// An unused grant expires after its TTL; an active call keeps its own until it stops.
    fn prune(state: &mut State, at: i64) {
        state.grants.retain(|_, g| g.phase != GrantPhase::Issued || g.expires > at);
    }

    /// Issues a channel and uid naming a new MOSS Live call.
    pub fn grant(&self) -> Result<VoiceGrant, ApiError> {
        self.live_account()?;
        let channel = new_channel(self.ctx.now());
        let uid = new_uid();
        let mut state = self.state.lock();
        if state.stopped {
            return Err(Self::stopped());
        }
        Self::prune(&mut state, self.ctx.now());
        state.grants.insert(
            (channel.clone(), uid.clone()),
            Grant {
                expires: self.ctx.now() + GRANT_TTL_SECONDS * 1000,
                phase: GrantPhase::Issued,
            },
        );
        Ok(VoiceGrant { channel, uid })
    }

    /// Begins the granted MOSS Live call. When `rang` is true, suppresses the default greeting.
    pub fn start(&self, channel: &str, uid: &str, rang: bool) -> Result<VoiceCall, ApiError> {
        self.live_account()?;
        let voice = self.setting.voice();
        let key = (channel.to_string(), uid.to_string());
        let agent = format!("moss-{}", key.0);
        let mut state = self.state.lock();
        if state.stopped {
            return Err(Self::stopped());
        }
        Self::prune(&mut state, self.ctx.now());
        if state.calls.values().any(|c| !c.hung_up.load(Ordering::SeqCst)) {
            return Err(unavailable(t("server.voice.connecting", &[]), None));
        }
        let grant = state.grants.get_mut(&key).ok_or_else(|| unavailable(t("server.voice.grantGone", &[]), None))?;
        if grant.phase != GrantPhase::Issued {
            return Err(unavailable(t("server.voice.connecting", &[]), None));
        }
        grant.phase = GrantPhase::On;
        let shared = state.moss.get_or_insert_with(Arc::default).clone();
        state.calls.insert(
            agent.clone(),
            Arc::new(Call {
                moss: shared,
                grant: key,
                greeting: if rang { String::new() } else { voice.greeting.trim().to_string() },
                hung_up: AtomicBool::new(false),
            }),
        );
        Ok(VoiceCall { agent_id: agent })
    }

    /// Closes the call's MOSS session.
    fn hang_up(&self, call: &Call) {
        call.hung_up.store(true, Ordering::SeqCst);
        *call.moss.phase.lock() = MossPhase::Closed;
        let mut state = self.state.lock();
        if state.moss.as_ref().is_some_and(|m| Arc::ptr_eq(m, &call.moss)) {
            state.moss = None;
        }
    }

    /// Ends the call. Stopping an unknown or already-ended call is a no-op.
    pub fn stop(&self, agent: &str) -> Result<(), ApiError> {
        let call = {
            let mut state = self.state.lock();
            let call = state.calls.remove(agent);
            if let Some(c) = &call {
                state.grants.remove(&c.grant);
            }
            if state.calls.is_empty() {
                state.live_line = false;
            }
            call
        };
        if let Some(call) = &call {
            self.hang_up(call);
        }
        Ok(())
    }

    fn call(&self, agent: &str) -> Result<Arc<Call>, ApiError> {
        self.state
            .lock()
            .calls
            .get(agent)
            .filter(|c| !c.hung_up.load(Ordering::SeqCst))
            .cloned()
            .ok_or_else(|| failed(t("server.voice.hungUp", &[])))
    }

    /// Verifies `agent` refers to a live call and returns its greeting text.
    pub fn active_call_greeting(&self, agent: &str) -> Result<String, ApiError> {
        Ok(self.call(agent)?.greeting.clone())
    }

    /// Queues or sends one commentary piece to a specific MOSS Live session.
    fn say_piece_on(&self, shared: &MossShared, piece: &str) -> Result<(), CommentaryUnavailable> {
        let mut phase = shared.phase.lock();
        if piece.encode_utf16().count() > MOSS_PIECE_MAX {
            return Err(CommentaryUnavailable);
        }
        match &mut *phase {
            MossPhase::Closed => Err(CommentaryUnavailable),
            MossPhase::Waiting { pending, .. } if pending.len() >= MOSS_PENDING_MAX => Err(CommentaryUnavailable),
            MossPhase::Waiting { pending, .. } => {
                pending.push(piece.to_string());
                Ok(())
            }
            MossPhase::Ready { out } => {
                self.deliver(piece, out);
                Ok(())
            }
        }
    }

    /// Queues or sends one commentary piece to the MOSS Live session.
    fn say_piece(&self, call: &Call, piece: &str) -> Result<(), CommentaryUnavailable> {
        self.say_piece_on(&call.moss, piece)
    }

    fn deliver(&self, piece: &str, out: &mpsc::Sender<LiveVoiceOutbound>) {
        for content in moss::commentary_chunks(piece) {
            let event_id = format!("brief-{}-{}", self.ctx.now(), self.commentary.fetch_add(1, Ordering::SeqCst));
            send_outbound_reliable(out, LiveVoiceOutbound::Commentary { event_id, content });
        }
    }

    pub fn speak_on(&self, agent: &str, text: &str) -> bool {
        let Ok(call) = self.call(agent) else { return false };
        let piece = text.trim();
        if piece.is_empty() {
            return true;
        }
        if let Err(why) = self.say_piece(&call, piece) {
            self.warn("voice: the orchestrator's words were not read out", why);
            return false;
        }
        true
    }

    /// Reads `text` out on the call under way; false when there is none or it could not.
    pub fn speak(&self, text: &str) -> bool {
        let agent = self
            .state
            .lock()
            .calls
            .iter()
            .find(|(_, c)| !c.hung_up.load(Ordering::SeqCst))
            .map(|(id, _)| id.clone());
        agent.is_some_and(|id| self.speak_on(&id, text))
    }

    /// Returns `true` while a MOSS Live session handle is active or connecting.
    pub fn has_live_session(&self) -> bool {
        let state = self.state.lock();
        !state.stopped && (state.live_line || state.moss.is_some())
    }

    /// Pushes a hot incremental scene/selection context patch (`session.instructions.append`)
    /// into an already-live MOSS call without interrupting speech.
    pub fn push_context(&self, content: &str) -> bool {
        let piece = content.trim();
        if piece.is_empty() {
            return false;
        }
        let shared = self.state.lock().moss.clone();
        let Some(shared) = shared else {
            return false;
        };
        let phase = shared.phase.lock();
        let MossPhase::Ready { out } = &*phase else {
            return false;
        };
        let clipped: String = piece.chars().take(1_200).collect();
        let event_id = format!("ctx-{}-{}", self.ctx.now(), self.commentary.fetch_add(1, Ordering::SeqCst));
        send_outbound_reliable(out, LiveVoiceOutbound::ContextUpdate { event_id, content: clipped });
        true
    }

    /// `voice.moss.verify`: whether MOSS Live takes the bound account's key;
    /// the problem is "" when it does. Captures and sends no audio.
    pub async fn verify_moss(&self) -> Validation {
        let Ok(account) = self.live_account() else {
            return Validation {
                problem: t("server.voice.moss.noKey", &[]),
            };
        };
        let why = |key: &str, why: String| t(key, &[("why", why.into())]);
        let problem = match self.realtime.verify(&account.key, &account.model).await {
            Verdict::Ok => String::new(),
            Verdict::Refused(w) => why("server.voice.moss.refused", w),
            Verdict::Unreachable(w) => why("server.voice.moss.unreachable", w),
            Verdict::Failed(w) => why("server.voice.moss.failed", w),
            Verdict::Silent => t("server.voice.moss.silent", &[]),
        };
        Validation { problem }
    }

    /// Opens a MOSS Live session handle along with a stream of inbound
    /// MOSS tool-call requests to be answered by the caller (e.g. `orchestration::voice`).
    pub fn moss_line(
        self: &Arc<Self>,
        tool_specs: Vec<VoiceToolSpec>,
        whiteboard: Option<(String, String)>,
    ) -> Result<(MossLine, mpsc::Receiver<MossToolRequest>), ApiError> {
        let account = self.live_account()?;
        let model = Self::live_model(&account)?;
        let (out, outgoing) = mpsc::channel(MOSS_OUTGOING_CAP);
        let (tool_tx, tool_rx) = mpsc::channel(MOSS_TOOL_QUEUE_CAP);
        let shared = {
            let mut state = self.state.lock();
            if state.stopped {
                return Err(Self::stopped());
            }
            if state.live_line {
                return Err(unavailable(t("server.voice.connecting", &[]), None));
            }
            state.live_line = true;
            state.moss.get_or_insert_with(Arc::default).clone()
        };
        Ok((
            MossLine {
                model,
                key: account.key,
                outgoing: Mutex::new(Some(outgoing)),
                out,
                voice: self.clone(),
                shared,
                tools: Arc::default(),
                tool_specs,
                whiteboard,
                tool_tx,
                delegation: None,
            },
            tool_rx,
        ))
    }

    /// Ends every active call and rejects new grants.
    pub fn close(&self) {
        let calls: Vec<Arc<Call>> = {
            let mut state = self.state.lock();
            state.stopped = true;
            state.grants.clear();
            state.moss = None;
            state.calls.drain().map(|(_, c)| c).collect()
        };
        for call in calls {
            self.hang_up(&call);
        }
    }

    pub(crate) async fn handle_moss_verify(&self) -> Validation {
        self.verify_moss().await
    }

    /// Transcribes raw WAV bytes via MOSS Transcription (`Use::Transcription`).
    pub async fn transcribe_wav(&self, wav: Vec<u8>) -> Result<String, ApiError> {
        self.ensure_running()?;
        if wav.len() <= 44 || wav.len() > (16 << 20) || !wav.starts_with(b"RIFF") || &wav[8..12] != b"WAVE" {
            return Err(ApiError::new(BizCode::InvalidInput, t("server.voice.asr.badAudio", &[])));
        }
        let account = self
            .setting
            .providers()
            .account(Use::Transcription)
            .ok_or_else(|| unavailable(t("server.voice.moss.noTranscribeKey", &[]), Some(VoiceFix::Moss)))?;
        self.transcriber.transcribe_wav(&account.key, &account.model, wav).await.map_err(failed)
    }

    /// Lightweight dictation-only MOSS Live WebSocket credentials (no tools or commentary).
    pub fn asr_line(&self) -> Result<MossAsrLine, ApiError> {
        let account = self.live_account()?;
        let model = Self::live_model(&account)?;
        self.ensure_running()?;
        Ok(MossAsrLine { model, key: account.key })
    }
}

/// Minimal MOSS Live handle used strictly for streaming composer speech dictation.
pub struct MossAsrLine {
    pub model: LiveModel,
    pub key: Secret,
}

impl LiveVoiceLine for MossAsrLine {
    fn setup(&self) -> Setup {
        moss::asr_setup(self.model)
    }

    fn bearer_token(&self) -> &str {
        self.key.expose()
    }

    fn take_outgoing(&self) -> Option<mpsc::Receiver<LiveVoiceOutbound>> {
        None
    }

    fn on_ready(&self) {}

    fn on_tool_call(&self, _call: ToolCall) {}
}

#[derive(Default)]
struct Tools {
    enabled: bool,
    executed: HashSet<String>,
    in_flight: HashMap<String, CancellationToken>,
}

/// The MOSS Live session of a farm call, without its socket: the host
/// drives [`vibevalley_media::moss::Session`] with [`MossLine::setup`],
/// delivers [`MossLine::take_outgoing`] frames, notifies [`MossLine::on_ready`]
/// once the session is live, and forwards [`MossLine::on_tool_call`],
/// [`MossLine::on_tool_cancelled`], and [`MossLine::on_delegation_event`].
pub struct MossLine {
    pub model: LiveModel,
    pub key: Secret,
    /// Outbound commentary, tool answers, and delegation frames for MOSS, in order (taken once by the socket driver).
    pub outgoing: Mutex<Option<mpsc::Receiver<LiveVoiceOutbound>>>,
    out: mpsc::Sender<LiveVoiceOutbound>,
    voice: Arc<Voice>,
    shared: Arc<MossShared>,
    tools: Arc<Mutex<Tools>>,
    tool_specs: Vec<VoiceToolSpec>,
    whiteboard: Option<(String, String)>,
    tool_tx: mpsc::Sender<MossToolRequest>,
    delegation: Option<Arc<DelegationBridge>>,
}

impl MossLine {
    /// Mounts a [`DelegationBridge`] onto this live session's single outbound WebSocket channel.
    pub fn attach_delegation(&mut self, opts: RunnerOptions) -> Result<(), ApiError> {
        let out = self.out.clone();
        let shared = self.shared.clone();
        let sender = sender_fn(move |frame| {
            let out = out.clone();
            let shared = shared.clone();
            async move {
                if matches!(*shared.phase.lock(), MossPhase::Closed) {
                    return Err(LiveError::new(LiveErrorCode::ConnectionClosed));
                }
                out.send(LiveVoiceOutbound::Delegation(frame))
                    .await
                    .map_err(|_| LiveError::new(LiveErrorCode::ConnectionClosed))
            }
        });
        let bridge = DelegationBridge::new(opts, None, sender).map_err(|e| failed(e.to_string()))?;
        self.delegation = Some(Arc::new(bridge));
        Ok(())
    }

    pub fn take_outgoing(&self) -> Option<mpsc::Receiver<LiveVoiceOutbound>> {
        self.outgoing.lock().take()
    }

    /// The session's typed setup: model endpoint, client delegation, scene-aware persona/instructions, and fast tools.
    pub fn setup(&self) -> Setup {
        let voice = self.voice.setting.voice();
        let wb = self.whiteboard.as_ref().map(|(id, title)| (id.as_str(), title.as_str()));
        moss::call_setup(self.model, &voice.persona, &voice.greeting, &self.tool_specs, wb)
    }

    pub fn closed(&self) -> bool {
        matches!(*self.shared.phase.lock(), MossPhase::Closed)
    }

    /// Marks the session live, enables tool execution, and flushes pending commentary.
    pub fn on_ready(&self) {
        let already_ready = matches!(*self.shared.phase.lock(), MossPhase::Ready { .. });
        self.tools.lock().enabled = true;
        let mut phase = self.shared.phase.lock();
        if let MossPhase::Waiting { pending, .. } = &mut *phase {
            for piece in std::mem::take(pending) {
                self.voice.deliver(&piece, &self.out);
            }
            *phase = MossPhase::Ready { out: self.out.clone() };
        }
        drop(phase);
        if !already_ready && let Some((note_id, title)) = &self.whiteboard {
            let board = if title.trim().is_empty() { "current whiteboard" } else { title.trim() };
            let prompt = format!(
                "Live session connected to whiteboard \"{board}\" (noteId={note_id}). Greet the user naturally in one short sentence and ask where to start."
            );
            self.voice.deliver(&prompt, &self.out);
        }
    }

    /// Validates and dispatches one inbound MOSS Live fast tool call to orchestration.
    pub fn on_tool_call(&self, call: ToolCall) {
        if !moss::validate_tool_call(&call) {
            return;
        }
        let cancel = CancellationToken::new();
        {
            let mut tools = self.tools.lock();
            if self.closed() || !tools.enabled || tools.executed.contains(&call.call_id) {
                return;
            }
            if tools.executed.len() >= MOSS_TOOL_CALLS || tools.in_flight.len() >= MOSS_TOOLS_AT_ONCE {
                send_outbound_reliable(
                    &self.out,
                    LiveVoiceOutbound::ToolAnswer {
                        call_id: call.call_id,
                        output: t("server.voice.moss.toolFailed", &[]),
                        is_error: true,
                    },
                );
                return;
            }
            tools.executed.insert(call.call_id.clone());
            tools.in_flight.insert(call.call_id.clone(), cancel.clone());
        }
        let req = MossToolRequest {
            call_id: call.call_id,
            name: call.name,
            arguments: call.arguments,
            cancel,
            shared: self.shared.clone(),
            tools: self.tools.clone(),
            out: self.out.clone(),
            responded: false,
        };
        if let Err(err) = self.tool_tx.try_send(req) {
            // Dropping `err.into_inner()` removes the call from `tools.in_flight` via `MossToolRequest::drop`.
            drop(err.into_inner());
        }
    }

    /// Cancels an in-flight fast tool call requested by MOSS (`response.function_call.cancel_requested`).
    pub fn on_tool_cancelled(&self, call_id: &str) {
        if let Some(cancel) = self.tools.lock().in_flight.remove(call_id) {
            cancel.cancel();
        }
    }

    /// Routes one decoded MOSS Live client-delegation event into the mounted [`DelegationBridge`].
    pub fn on_delegation_event(&self, event: InboundEvent) {
        if let Some(bridge) = &self.delegation
            && let Err(err) = bridge.handle(event)
        {
            tracing::warn!(error = %err, "MOSS delegation bridge rejected inbound event");
        }
    }
}

impl Drop for MossLine {
    /// The line ended (the host's socket closed): its calls, tools, and delegation bridge end with it.
    fn drop(&mut self) {
        *self.shared.phase.lock() = MossPhase::Closed;
        for (_, cancel) in self.tools.lock().in_flight.drain() {
            cancel.cancel();
        }
        if let Some(bridge) = self.delegation.take() {
            self.voice.ctx.spawn("voice.delegation_close", async move {
                let _ = bridge.close().await;
            });
        }
        let ended: Vec<Arc<Call>> = {
            let mut state = self.voice.state.lock();
            state.live_line = false;
            if state.moss.as_ref().is_some_and(|m| Arc::ptr_eq(m, &self.shared)) {
                state.moss = None;
            }
            let ids: Vec<String> = state
                .calls
                .iter()
                .filter(|(_, c)| Arc::ptr_eq(&c.moss, &self.shared))
                .map(|(id, _)| id.clone())
                .collect();
            ids.iter()
                .filter_map(|id| {
                    let call = state.calls.remove(id)?;
                    state.grants.remove(&call.grant);
                    Some(call)
                })
                .collect()
        };
        for call in ended {
            call.hung_up.store(true, Ordering::SeqCst);
        }
    }
}

impl LiveVoiceLine for MossLine {
    fn setup(&self) -> Setup {
        MossLine::setup(self)
    }

    fn bearer_token(&self) -> &str {
        self.key.expose()
    }

    fn take_outgoing(&self) -> Option<mpsc::Receiver<LiveVoiceOutbound>> {
        MossLine::take_outgoing(self)
    }

    fn on_ready(&self) {
        MossLine::on_ready(self)
    }

    fn on_tool_call(&self, call: ToolCall) {
        MossLine::on_tool_call(self, call)
    }

    fn on_tool_cancelled(&self, call_id: &str) {
        MossLine::on_tool_cancelled(self, call_id)
    }

    fn on_delegation_event(&self, event: InboundEvent) {
        MossLine::on_delegation_event(self, event)
    }
}
