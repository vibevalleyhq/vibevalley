use std::future::Future;
use std::pin::Pin;
use std::sync::OnceLock;
use std::time::Duration;

use parking_lot::Mutex;
use tokio_util::sync::CancellationToken;
use vibevalley_protocol::HostLiveVoicePhase as Phase;
pub use vibevalley_protocol::HostLiveVoiceState as State;
use vibevalley_realtime::moss::{
    Effect, Error as RealtimeError, Incoming, LiveFrame, LiveReader, LiveWriter, SETUP_TIMEOUT, Session, Setup, ToolCall, connect_async, pcm16_frames_duration,
};
use vibevalley_server::gateway::api::{LiveVoiceOutbound, SharedLiveVoice};

#[derive(Default)]
struct Call {
    state: State,
    stop: Option<CancellationToken>,
    owner: String,
}

fn call() -> &'static Mutex<Call> {
    static CALL: OnceLock<Mutex<Call>> = OnceLock::new();
    CALL.get_or_init(Default::default)
}

pub fn state(owner: &str) -> State {
    let current = call().lock();
    if current.owner == owner { current.state.clone() } else { State::default() }
}

pub fn start(voice: SharedLiveVoice, owner: String) -> Result<State, String> {
    if owner.is_empty() || owner.len() > 128 {
        return Err("voice call requires an owner ID".into());
    }
    let mut current = call().lock();
    if current.state.phase != Phase::Idle {
        if current.owner == owner {
            return Ok(current.state.clone());
        }
        return Err("a voice call is already open".into());
    }
    let cancel = CancellationToken::new();
    current.state = State {
        phase: Phase::Connecting,
        ..State::default()
    };
    current.stop = Some(cancel.clone());
    current.owner = owner;
    let state = current.state.clone();
    drop(current);
    vibevalley_kit::rt::current_or_global_handle().spawn(async move {
        let result = run(voice, cancel).await;
        let mut current = call().lock();
        current.state.phase = Phase::Idle;
        current.state.muted = false;
        current.state.mic_level = 0.0;
        current.state.problem = result.err();
        current.stop = None;
    });
    Ok(state)
}

pub fn stop(owner: Option<&str>) -> State {
    let mut current = call().lock();
    if owner.is_some_and(|id| id != current.owner) {
        return State::default();
    }
    if let Some(stop) = current.stop.take() {
        current.state.phase = Phase::Stopping;
        stop.cancel();
    }
    current.state.clone()
}

pub fn mute(owner: &str, muted: bool) -> State {
    let mut current = call().lock();
    if current.owner != owner {
        return State::default();
    }
    current.state.muted = muted;
    if muted {
        current.state.mic_level = 0.0;
    }
    current.state.clone()
}

trait Audio {
    fn start(&mut self, output_sample_rate: u32) -> Result<(), String>;
    fn microphone(&mut self) -> Result<Vec<u8>, String>;
    fn append(&mut self, bytes: &[u8]) -> Result<(), String>;
    fn completed(&self) -> u64;
    fn cut(&mut self, output_sample_rate: u32) -> Result<(), String>;
    fn stop(&mut self);
}

struct HeldAudio<A: Audio>(A);
impl<A: Audio> std::ops::Deref for HeldAudio<A> {
    type Target = A;
    fn deref(&self) -> &A {
        &self.0
    }
}
impl<A: Audio> std::ops::DerefMut for HeldAudio<A> {
    fn deref_mut(&mut self) -> &mut A {
        &mut self.0
    }
}
impl<A: Audio> Drop for HeldAudio<A> {
    fn drop(&mut self) {
        self.0.stop();
    }
}

#[derive(Debug)]
enum WireError {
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

struct NativeAudio {
    _lease: crate::audio::CallAudio,
}
impl Audio for NativeAudio {
    fn stop(&mut self) {
        crate::audio::capture_stop();
        crate::audio::stop();
    }
    fn start(&mut self, output_sample_rate: u32) -> Result<(), String> {
        crate::audio::capture_start()?;
        self.cut(output_sample_rate)
    }
    fn microphone(&mut self) -> Result<Vec<u8>, String> {
        crate::audio::capture_read()
    }
    fn append(&mut self, bytes: &[u8]) -> Result<(), String> {
        crate::audio::append_bytes(bytes)
    }
    fn completed(&self) -> u64 {
        crate::audio::completed_frames()
    }
    fn cut(&mut self, output_sample_rate: u32) -> Result<(), String> {
        crate::audio::start_pcm(crate::audio::PcmFormat {
            sample_rate: output_sample_rate,
            channels: 1,
        })
    }
}

trait LiveSink: Send {
    fn send_event<'a>(&'a mut self, event: &'a LiveFrame) -> Pin<Box<dyn Future<Output = Result<(), WireError>> + Send + 'a>>;
    fn send_binary<'a>(&'a mut self, frame: Vec<u8>) -> Pin<Box<dyn Future<Output = Result<(), WireError>> + Send + 'a>>;
    fn close(self) -> Pin<Box<dyn Future<Output = ()> + Send>>;
}

trait LiveSource: Send {
    fn recv<'a>(&'a mut self) -> Pin<Box<dyn Future<Output = Result<Incoming, WireError>> + Send + 'a>>;
}

impl LiveSink for LiveWriter {
    fn send_event<'a>(&'a mut self, event: &'a LiveFrame) -> Pin<Box<dyn Future<Output = Result<(), WireError>> + Send + 'a>> {
        Box::pin(async move { self.send_async(event).await.map_err(|e| WireError::Failed(e.to_string())) })
    }

    fn send_binary<'a>(&'a mut self, frame: Vec<u8>) -> Pin<Box<dyn Future<Output = Result<(), WireError>> + Send + 'a>> {
        Box::pin(async move { self.send_binary_async(frame).await.map_err(|e| WireError::Failed(e.to_string())) })
    }

    fn close(self) -> Pin<Box<dyn Future<Output = ()> + Send>> {
        Box::pin(self.close_async())
    }
}

impl LiveSource for LiveReader {
    fn recv<'a>(&'a mut self) -> Pin<Box<dyn Future<Output = Result<Incoming, WireError>> + Send + 'a>> {
        Box::pin(async move { self.recv_async().await.map_err(|e| WireError::Failed(e.to_string())) })
    }
}

async fn run(voice: SharedLiveVoice, cancel: CancellationToken) -> Result<(), String> {
    if cancel.is_cancelled() {
        return Ok(());
    }
    tokio::select! {
        biased;
        () = cancel.cancelled() => return Ok(()),
        () = crate::speech_audio::preempt_for_call() => {}
    }
    let setup_voice = voice.clone();
    let setup_cancel = cancel.clone();
    let Some((audio, line, voice_call)) = tokio::task::spawn_blocking(move || -> Result<_, String> {
        if setup_cancel.is_cancelled() {
            return Ok(None);
        }
        let audio = crate::audio::reserve_for_call()?;
        if setup_cancel.is_cancelled() {
            return Ok(None);
        }
        let grant = setup_voice.grant().map_err(|e| e.message)?;
        let line = setup_voice.moss_line().map_err(|e| e.message)?;
        let voice_call = setup_voice.start(&grant.channel, &grant.uid).map_err(|e| e.message)?;
        Ok(Some((audio, line, voice_call)))
    })
    .await
    .map_err(|e| format!("MOSS voice setup task panicked: {e}"))??
    else {
        return Ok(());
    };
    let result: Result<(), WireError> = async {
        if cancel.is_cancelled() {
            return Ok(());
        }
        let setup = line.setup();
        let url = setup.url();
        let key = vibevalley_kit::core::Secret::new(line.bearer_token());
        let outgoing = line.take_outgoing().ok_or("MOSS outgoing channel already taken")?;
        let (writer, reader) = match connect_async(&url, &key, &cancel).await {
            Ok(pair) => pair,
            Err(RealtimeError::Cancelled) => return Ok(()),
            Err(err) => {
                tracing::warn!(url = %url, error = %err, "MOSS Live connection failed");
                return Err(WireError::Failed(err.to_string()));
            }
        };
        let voice_events = voice.clone();
        let agent_id = voice_call.agent_id.clone();
        session_loop(
            writer,
            reader,
            SessionDriver {
                setup,
                outgoing,
                cancel: cancel.clone(),
            },
            NativeAudio { _lease: audio },
            LiveCallHooks {
                voice: &voice_events,
                agent_id: &agent_id,
                line: line.as_ref(),
            },
        )
        .await
    }
    .await;
    let agent_id = voice_call.agent_id;
    let _ = tokio::task::spawn_blocking(move || voice.stop(&agent_id)).await;
    match result {
        Ok(()) | Err(WireError::Cancelled) => Ok(()),
        Err(WireError::Failed(error)) => {
            tracing::warn!(error = %error, "MOSS Live call ended with error");
            Err(error)
        }
    }
}

enum Heard {
    Input { text: String, turn: Option<String>, is_final: bool },
    Output { text: String, is_final: bool },
}

struct SessionDriver {
    setup: Setup,
    outgoing: tokio::sync::mpsc::Receiver<LiveVoiceOutbound>,
    cancel: CancellationToken,
}

trait CallHooks: Send {
    fn on_heard(&mut self, _heard: Heard) -> Result<(), WireError> {
        Ok(())
    }
    fn on_tool_call(&mut self, _call: ToolCall) {}
    fn muted(&self) -> bool {
        false
    }
    fn ready(&self) {}
    fn on_mic_level(&mut self, _level: f64) {}
}

struct LiveCallHooks<'a> {
    voice: &'a SharedLiveVoice,
    agent_id: &'a str,
    line: &'a dyn vibevalley_server::gateway::api::LiveVoiceLine,
}

impl CallHooks for LiveCallHooks<'_> {
    fn on_heard(&mut self, heard: Heard) -> Result<(), WireError> {
        match heard {
            Heard::Input { text, turn, is_final: false } => {
                let _ = turn;
                call().lock().state.heard = text;
            }
            Heard::Input { text, turn, is_final: true } => {
                let turn_ref = turn.as_deref().filter(|t| !t.is_empty());
                self.voice.heard(self.agent_id, &text, turn_ref).map_err(|e| e.message)?;
                call().lock().state.heard = text;
            }
            Heard::Output { text, is_final: false } => {
                call().lock().state.said = text;
            }
            Heard::Output { text, is_final: true } => {
                self.voice.said(self.agent_id, &text).map_err(|e| e.message)?;
                call().lock().state.said = text;
            }
        }
        Ok(())
    }

    fn on_tool_call(&mut self, call_req: ToolCall) {
        self.line.on_tool_call(call_req);
    }

    fn muted(&self) -> bool {
        call().lock().state.muted
    }

    fn ready(&self) {
        self.line.on_ready();
        call().lock().state.phase = Phase::Live;
    }

    fn on_mic_level(&mut self, raw_level: f64) {
        let mut current = call().lock();
        if current.state.muted {
            current.state.mic_level = 0.0;
        } else {
            let prev = current.state.mic_level;
            let next = if raw_level <= 0.001 { prev * 0.45 } else { prev * 0.5 + raw_level * 0.5 };
            current.state.mic_level = if next < 0.005 { 0.0 } else { next };
        }
    }
}

async fn send_event_or_cancel<W: LiveSink>(writer: &mut W, cancel: &CancellationToken, event: &LiveFrame) -> Result<(), WireError> {
    tokio::select! {
        biased;
        () = cancel.cancelled() => Err(WireError::Cancelled),
        res = writer.send_event(event) => res,
    }
}

async fn send_binary_or_cancel<W: LiveSink>(writer: &mut W, cancel: &CancellationToken, frame: Vec<u8>) -> Result<(), WireError> {
    tokio::select! {
        biased;
        () = cancel.cancelled() => Err(WireError::Cancelled),
        res = writer.send_binary(frame) => res,
    }
}

async fn session_loop<W: LiveSink, R: LiveSource, A: Audio, C: CallHooks>(
    mut writer: W,
    mut reader: R,
    driver: SessionDriver,
    audio: A,
    mut hooks: C,
) -> Result<(), WireError> {
    let mut audio = HeldAudio(audio);
    let SessionDriver { setup, mut outgoing, cancel } = driver;
    let (mut session, first) = Session::new(setup).map_err(|e| WireError::Failed(e.to_string()))?;
    send_event_or_cancel(&mut writer, &cancel, &first).await?;

    let deadline = tokio::time::sleep(SETUP_TIMEOUT);
    tokio::pin!(deadline);
    let mut tick = tokio::time::interval(Duration::from_millis(20));
    tick.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);

    let mut output_rate: u32 = 48_000;
    let mut played_base = Duration::ZERO;

    loop {
        tokio::select! {
            biased;
            () = cancel.cancelled() => {
                audio.stop();
                writer.close().await;
                return Ok(());
            }
            _ = &mut deadline, if !session.is_live() => {
                return Err("MOSS session setup timed out".into());
            }
            next = reader.recv() => match next {
                Ok(Incoming::Text(raw)) => {
                    let cur_played = if session.is_live() {
                        pcm16_frames_duration(audio.completed(), output_rate)
                    } else {
                        Duration::ZERO
                    };
                    if session.is_live() {
                        for receipt in session.on_played(played_base + cur_played) {
                            send_event_or_cancel(&mut writer, &cancel, &receipt).await?;
                        }
                    }
                    let effects = session.on_text(&raw).map_err(|e| WireError::Failed(e.to_string()))?;
                    for effect in effects {
                        match effect {
                            Effect::Send(ev) => send_event_or_cancel(&mut writer, &cancel, &ev).await?,
                            Effect::Ready { session_id, output_pcm_rate } => {
                                let rate = output_pcm_rate
                                    .ok_or_else(|| WireError::Failed("MOSS negotiated unsupported non-PCM output audio".into()))?;
                                output_rate = rate;
                                audio.start(rate)?;
                                if cancel.is_cancelled() {
                                    audio.stop();
                                    writer.close().await;
                                    return Ok(());
                                }
                                hooks.ready();
                                tracing::info!(session_id = %session_id, output_rate = rate, "MOSS Live call live");
                            }
                            Effect::Play { audio: bytes, .. } => audio.append(&bytes)?,
                            Effect::Flush => {
                                played_base += cur_played;
                                audio.cut(output_rate)?;
                            }
                            Effect::ToolCall(tc) => hooks.on_tool_call(tc),
                            Effect::ToolCancelled { call_id, reason } => {
                                tracing::debug!(call_id = %call_id, reason = ?reason, "MOSS cancelled tool call");
                            }
                            Effect::InputTranscript { text, turn, is_final } => {
                                hooks.on_heard(Heard::Input { text, turn, is_final })?;
                            }
                            Effect::OutputTranscript { text, is_final } => {
                                hooks.on_heard(Heard::Output { text, is_final })?;
                            }
                            Effect::Warning { code, message } => {
                                tracing::warn!(code = %code, message = %message, "MOSS Live error event");
                            }
                            Effect::Closing { code, reason, reconnect } => {
                                tracing::info!(code = ?code, reason = ?reason, reconnect = ?reconnect, "MOSS Live closing");
                                return Ok(());
                            }
                        }
                    }
                }
                Ok(Incoming::Audio(bytes)) => {
                    let effects = session.on_binary(&bytes).map_err(|e| WireError::Failed(e.to_string()))?;
                    for effect in effects {
                        match effect {
                            Effect::Play { audio: pcm, .. } => audio.append(&pcm)?,
                            Effect::Send(ev) => send_event_or_cancel(&mut writer, &cancel, &ev).await?,
                            Effect::Flush => {
                                played_base += pcm16_frames_duration(audio.completed(), output_rate);
                                audio.cut(output_rate)?;
                            }
                            Effect::Ready { .. }
                            | Effect::ToolCall(_)
                            | Effect::ToolCancelled { .. }
                            | Effect::InputTranscript { .. }
                            | Effect::OutputTranscript { .. }
                            | Effect::Warning { .. }
                            | Effect::Closing { .. } => {}
                        }
                    }
                }
                Ok(Incoming::Closed(closed)) => {
                    if let Some(err) = closed.into_error(session.is_live()) {
                        return Err(WireError::Failed(err));
                    }
                    return Ok(());
                }
                Err(err) => return Err(err),
            },
            outbound = outgoing.recv(), if session.is_live() => {
                if let Some(msg) = outbound {
                    match msg {
                        LiveVoiceOutbound::Commentary { event_id, content } => {
                            match session.append_commentary(event_id, content) {
                                Ok(checked) => send_event_or_cancel(&mut writer, &cancel, &checked).await?,
                                Err(err) => tracing::warn!(error = %err, "dropped MOSS commentary frame"),
                            }
                        }
                        LiveVoiceOutbound::ToolAnswer { call_id, output } => {
                            match session.tool_output(&call_id, output) {
                                Ok(Some(ev)) => send_event_or_cancel(&mut writer, &cancel, &ev).await?,
                                Ok(None) => {}
                                Err(err) => tracing::warn!(call_id = %call_id, error = %err, "dropped MOSS tool answer"),
                            }
                        }
                    }
                }
            }
            _ = tick.tick(), if session.is_live() => {
                let is_muted = hooks.muted();
                if let Some(ev) = session.set_mic(!is_muted) {
                    send_event_or_cancel(&mut writer, &cancel, &ev).await?;
                }
                let mic_bytes = audio.microphone()?;
                if !mic_bytes.is_empty() {
                    hooks.on_mic_level(if is_muted { 0.0 } else { crate::audio::pcm16_rms_level(&mic_bytes) });
                }
                for tagged in session.push_mic(&mic_bytes) {
                    send_binary_or_cancel(&mut writer, &cancel, tagged).await?;
                }
                let pos = played_base + pcm16_frames_duration(audio.completed(), output_rate);
                for receipt in session.on_played(pos) {
                    send_event_or_cancel(&mut writer, &cancel, &receipt).await?;
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use std::collections::VecDeque;
    use std::sync::Arc;
    use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};

    use futures_util::{SinkExt, StreamExt};
    use serde_json::json;
    use tokio_tungstenite::tungstenite::Message;
    use vibevalley_realtime::moss::LiveModel;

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
    impl Audio for SyntheticAudio {
        fn stop(&mut self) {
            self.probe.started.store(false, Ordering::SeqCst);
        }
        fn start(&mut self, output_sample_rate: u32) -> Result<(), String> {
            self.probe.sample_rate.store(u64::from(output_sample_rate), Ordering::SeqCst);
            self.probe.started.store(true, Ordering::SeqCst);
            Ok(())
        }
        fn microphone(&mut self) -> Result<Vec<u8>, String> {
            Ok(if self.sent {
                vec![]
            } else {
                self.sent = true;
                vec![1; 640]
            })
        }
        fn append(&mut self, bytes: &[u8]) -> Result<(), String> {
            let frames = (bytes.len() / 2) as u64;
            self.probe.played.fetch_add(frames, Ordering::SeqCst);
            self.probe.total_played.fetch_add(frames, Ordering::SeqCst);
            Ok(())
        }
        fn completed(&self) -> u64 {
            let played = self.probe.played.load(Ordering::SeqCst);
            self.cap_frames.map_or(played, |cap| played.min(cap))
        }
        fn cut(&mut self, output_sample_rate: u32) -> Result<(), String> {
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
        let server = tokio::spawn(async move {
            let (tcp, _) = listener.accept().await.unwrap();
            let mut socket = tokio_tungstenite::accept_async(tcp).await.unwrap();
            let attach = socket.next().await.unwrap().unwrap().into_text().unwrap();
            let attach_json: serde_json::Value = serde_json::from_str(&attach).unwrap();
            assert_eq!(attach_json["action"], "attach_session");
            assert_eq!(attach_json["delegation"]["type"], "none");
            assert!(!server_probe.started.load(Ordering::SeqCst));
            socket
                .send(Message::text(
                    r#"{"action":"session_attached","data":{"session_id":"s","memory_scope":"session","delegation":"none"}}"#,
                ))
                .await
                .unwrap();
            let update = socket.next().await.unwrap().unwrap().into_text().unwrap();
            assert_eq!(serde_json::from_str::<serde_json::Value>(&update).unwrap()["action"], "session.update");
            assert!(!server_probe.started.load(Ordering::SeqCst));
            // Absent `error` field in `session.updated` must succeed.
            socket.send(Message::text(r#"{"action":"session.updated","data":{}}"#)).await.unwrap();
            let media_req = socket.next().await.unwrap().unwrap().into_text().unwrap();
            assert_eq!(serde_json::from_str::<serde_json::Value>(&media_req).unwrap()["action"], "media.configure");
            assert!(!server_probe.started.load(Ordering::SeqCst));
            // Server negotiates 24 kHz PCM output.
            socket
                .send(Message::text(
                    r#"{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":24000},"playback":"client"}}"#,
                ))
                .await
                .unwrap();
            for action in ["media.mode", "mic_state"] {
                let message = socket.next().await.unwrap().unwrap().into_text().unwrap();
                assert_eq!(serde_json::from_str::<serde_json::Value>(&message).unwrap()["action"], action);
            }
            socket
                .send(Message::text(
                    r#"{"action":"response.audio.context","data":{"chunk_id":"c","run_id":"r","turn_id":"t"}}"#,
                ))
                .await
                .unwrap();
            // 20 ms of 24 kHz mono PCM16 = 960 bytes.
            socket.send(Message::Binary(vec![0; 960].into())).await.unwrap();
            socket
                .send(Message::text(r#"{"action":"response.audio.done","data":{"run_id":"r","turn_id":"t"}}"#))
                .await
                .unwrap();
            let mut microphone = false;
            let mut chunk = false;
            let mut completed = false;
            while !(microphone && chunk && completed) {
                match tokio::time::timeout(Duration::from_secs(5), socket.next()).await.unwrap().unwrap().unwrap() {
                    Message::Binary(bytes) => {
                        assert_eq!(bytes.len(), 641);
                        assert_eq!(bytes[0], 0);
                        assert!(bytes[1..].iter().all(|b| *b == 1));
                        microphone = true;
                    }
                    Message::Text(text) => {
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
            socket.send(Message::text(r#"{"action":"session.closing"}"#)).await.unwrap();
        });
        let cancel = CancellationToken::new();
        let (writer, reader) = connect_async(&format!("ws://{address}"), &vibevalley_kit::core::Secret::new("sk-test"), &cancel)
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
        let server = tokio::spawn(async move {
            let (tcp, _) = listener.accept().await.unwrap();
            let mut socket = tokio_tungstenite::accept_async(tcp).await.unwrap();
            socket.next().await.unwrap().unwrap();
            socket
                .send(Message::text(
                    r#"{"action":"session_attached","data":{"session_id":"s","memory_scope":"user","delegation":"none"}}"#,
                ))
                .await
                .unwrap();
        });
        let cancel = CancellationToken::new();
        let (writer, reader) = connect_async(&format!("ws://{address}"), &vibevalley_kit::core::Secret::new("sk-test"), &cancel)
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
        let server = tokio::spawn(async move {
            let (tcp, _) = listener.accept().await.unwrap();
            let mut socket = tokio_tungstenite::accept_async(tcp).await.unwrap();
            socket.next().await.unwrap().unwrap();
            socket
                .send(Message::text(
                    r#"{"action":"session_attached","data":{"session_id":"s","memory_scope":"session","delegation":"none"}}"#,
                ))
                .await
                .unwrap();
            socket.next().await.unwrap().unwrap();
            socket.send(Message::text(r#"{"action":"session.updated","data":{"error":""}}"#)).await.unwrap();
            socket.next().await.unwrap().unwrap();
            socket
                .send(Message::text(
                    r#"{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":48000},"playback":"client"}}"#,
                ))
                .await
                .unwrap();
            socket.next().await.unwrap().unwrap();
            socket.next().await.unwrap().unwrap();
            // Send 200 ms of 48 kHz mono PCM (19200 bytes) for run r1 while player reports 100 ms (4800 frames) rendered.
            socket
                .send(Message::text(
                    r#"{"action":"response.audio.context","data":{"chunk_id":"c1","run_id":"r1","turn_id":"t"}}"#,
                ))
                .await
                .unwrap();
            socket.send(Message::Binary(vec![0; 19_200].into())).await.unwrap();
            socket
                .send(Message::text(r#"{"action":"response.interrupted","data":{"run_id":"r1","turn_id":"t"}}"#))
                .await
                .unwrap();
            let stopped = socket.next().await.unwrap().unwrap().into_text().unwrap();
            let stopped_json: serde_json::Value = serde_json::from_str(&stopped).unwrap();
            assert_eq!(stopped_json["action"], "playback.stopped");
            assert_eq!(stopped_json["run_id"], "r1");
            assert_eq!(stopped_json["played_audio_ms"], 100);
            // Late audio and done for interrupted r1 are ignored.
            socket
                .send(Message::text(
                    r#"{"action":"response.audio.context","data":{"chunk_id":"late","run_id":"r1","turn_id":"t"}}"#,
                ))
                .await
                .unwrap();
            socket.send(Message::Binary(vec![0; 960].into())).await.unwrap();
            socket
                .send(Message::text(r#"{"action":"response.audio.done","data":{"run_id":"r1","turn_id":"t"}}"#))
                .await
                .unwrap();
            // Subsequent run r2 after audio.cut() resets completed() to 0 must still receipt via played_base!
            socket
                .send(Message::text(
                    r#"{"action":"response.audio.context","data":{"chunk_id":"c2","run_id":"r2","turn_id":"t2"}}"#,
                ))
                .await
                .unwrap();
            socket.send(Message::Binary(vec![0; 1920].into())).await.unwrap();
            socket
                .send(Message::text(r#"{"action":"response.audio.done","data":{"run_id":"r2","turn_id":"t2"}}"#))
                .await
                .unwrap();
            let mut got_chunk2 = false;
            let mut got_done2 = false;
            while !(got_chunk2 && got_done2) {
                let text = tokio::time::timeout(Duration::from_secs(5), socket.next())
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
            socket.send(Message::text(r#"{"action":"session.closing"}"#)).await.unwrap();
        });
        let cancel = CancellationToken::new();
        let (writer, reader) = connect_async(&format!("ws://{address}"), &vibevalley_kit::core::Secret::new("sk-test"), &cancel)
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
        let worker = tokio::spawn(async move {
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
        tokio::time::timeout(Duration::from_secs(5), waiting.recv()).await.unwrap().unwrap();
        assert!(probe.started.load(Ordering::SeqCst));
        cancel.cancel();
        let result = tokio::time::timeout(Duration::from_secs(1), worker).await.unwrap().unwrap();
        assert!(matches!(result, Err(WireError::Cancelled)));
        assert!(!probe.started.load(Ordering::SeqCst));
    }
}
