//! First-class [`VoiceAgent`] and [`VoiceLoop`] built on `vibevalley-realtime` (MOSS Live).

use std::collections::{HashMap, VecDeque};
use std::sync::Arc;

use serde_json::json;
use tokio::sync::mpsc;
use vibevalley_kit::core::Secret;
use vibevalley_kit::sync::CancellationToken;
use vibevalley_realtime::moss::{Effect, Incoming, LiveModel, Session, Setup, ToolCall, split_instruction_chunks};

use super::host::VoiceToolHost;
use super::transport::{MossLiveTransport, VoiceTransport};
use super::types::{
    VoiceBackgroundEvent, VoiceControl, VoiceError, VoiceLoopEvent, VoiceLoopOutcome, VoiceToolInvocation, VoiceToolTier,
};

const MAX_PENDING_COMMENTARY: usize = 16;

/// Configuration for a [`VoiceAgent`] session over MOSS Live.
#[derive(Debug, Clone)]
pub struct VoiceAgentConfig {
    pub model: LiveModel,
    pub persona_name: String,
    pub persona_prompt: String,
    pub instructions: String,
}

impl VoiceAgentConfig {
    pub fn new(
        model: LiveModel,
        persona_name: impl Into<String>,
        persona_prompt: impl Into<String>,
        instructions: impl Into<String>,
    ) -> Self {
        Self {
            model,
            persona_name: persona_name.into(),
            persona_prompt: persona_prompt.into(),
            instructions: instructions.into(),
        }
    }
}

/// Foreground full-duplex voice agent facade.
///
/// Combines a [`VoiceAgentConfig`] with a [`VoiceToolHost`] to build MOSS Live [`Setup`] frames
/// and run [`VoiceLoop`] over either a live WebSocket (`connect_and_run`) or an injected
/// [`VoiceTransport`] (`run_with_transport`).
pub struct VoiceAgent {
    config: VoiceAgentConfig,
    host: Arc<dyn VoiceToolHost>,
}

impl VoiceAgent {
    pub fn new(config: VoiceAgentConfig, host: Arc<dyn VoiceToolHost>) -> Self {
        Self { config, host }
    }

    pub fn config(&self) -> &VoiceAgentConfig {
        &self.config
    }

    pub fn host(&self) -> &Arc<dyn VoiceToolHost> {
        &self.host
    }

    /// Builds a validated MOSS Live [`Setup`] registering all tools declared by [`VoiceToolHost`].
    pub fn build_setup(&self) -> Result<Setup, VoiceError> {
        let mut setup = Setup::call(self.config.model)
            .with_persona(&self.config.persona_name, &self.config.persona_prompt)
            .with_instructions(&self.config.instructions);
        for spec in self.host.tools() {
            setup = setup.with_async_tool(spec.name, spec.description, &spec.parameters)?;
        }
        Ok(setup)
    }

    /// Runs the full-duplex [`VoiceLoop`] over a caller-supplied [`VoiceTransport`].
    pub async fn run_with_transport(
        &self,
        transport: Box<dyn VoiceTransport>,
        control_rx: mpsc::Receiver<VoiceControl>,
        bg_tx: mpsc::Sender<VoiceBackgroundEvent>,
        bg_rx: mpsc::Receiver<VoiceBackgroundEvent>,
        event_tx: Option<mpsc::Sender<VoiceLoopEvent>>,
        cancel: CancellationToken,
    ) -> Result<VoiceLoopOutcome, VoiceError> {
        let setup = self.build_setup()?;
        let voice_loop = VoiceLoop::new(setup, self.host.clone(), transport, bg_tx, event_tx)?;
        voice_loop.run(control_rx, bg_rx, cancel).await
    }

    /// Connects to MOSS Live over WebSocket and runs [`VoiceLoop`].
    pub async fn connect_and_run(
        &self,
        api_key: &Secret,
        control_rx: mpsc::Receiver<VoiceControl>,
        bg_tx: mpsc::Sender<VoiceBackgroundEvent>,
        bg_rx: mpsc::Receiver<VoiceBackgroundEvent>,
        event_tx: Option<mpsc::Sender<VoiceLoopEvent>>,
        cancel: CancellationToken,
    ) -> Result<VoiceLoopOutcome, VoiceError> {
        let setup = self.build_setup()?;
        let url = setup.url();
        let transport = MossLiveTransport::connect(&url, api_key, &cancel).await?;
        let voice_loop = VoiceLoop::new(setup, self.host.clone(), Box::new(transport), bg_tx, event_tx)?;
        voice_loop.run(control_rx, bg_rx, cancel).await
    }
}

struct ActiveJob {
    job_id: String,
    call_id: String,
    cancel: CancellationToken,
}

/// Full-duplex MOSS Live voice execution loop with dual input channels (foreground realtime
/// stream + background worker events) and two-tier tool dispatch (`Fast` vs `AsyncDispatch`).
pub struct VoiceLoop {
    session: Session,
    first_frame: Option<vibevalley_realtime::moss::LiveFrame>,
    host: Arc<dyn VoiceToolHost>,
    tool_tiers: HashMap<String, VoiceToolTier>,
    transport: Box<dyn VoiceTransport>,
    bg_tx: mpsc::Sender<VoiceBackgroundEvent>,
    event_tx: Option<mpsc::Sender<VoiceLoopEvent>>,
    active_jobs: HashMap<String, ActiveJob>,
    pending_commentary: VecDeque<String>,
    commentary_seq: u64,
}

impl VoiceLoop {
    pub fn new(
        setup: Setup,
        host: Arc<dyn VoiceToolHost>,
        transport: Box<dyn VoiceTransport>,
        bg_tx: mpsc::Sender<VoiceBackgroundEvent>,
        event_tx: Option<mpsc::Sender<VoiceLoopEvent>>,
    ) -> Result<Self, VoiceError> {
        let tool_tiers = host.tools().into_iter().map(|t| (t.name, t.tier)).collect();
        let (session, first_frame) = Session::new(setup)?;
        Ok(Self {
            session,
            first_frame: Some(first_frame),
            host,
            tool_tiers,
            transport,
            bg_tx,
            event_tx,
            active_jobs: HashMap::new(),
            pending_commentary: VecDeque::new(),
            commentary_seq: 0,
        })
    }

    fn emit(&self, event: VoiceLoopEvent) {
        if let Some(tx) = &self.event_tx {
            let _ = tx.try_send(event);
        }
    }

    async fn send_commentary_chunks(&mut self, text: &str) -> Result<(), VoiceError> {
        let chunks = split_instruction_chunks(text);
        if chunks.is_empty() {
            return Ok(());
        }
        if !self.session.is_live() {
            for chunk in chunks {
                if self.pending_commentary.len() >= MAX_PENDING_COMMENTARY {
                    self.pending_commentary.pop_front();
                }
                self.pending_commentary.push_back(chunk);
            }
            return Ok(());
        }
        for chunk in chunks {
            self.commentary_seq += 1;
            let event_id = format!("voice-commentary-{}", self.commentary_seq);
            let frame = self.session.append_commentary(event_id, chunk)?;
            self.transport.send_frame(&frame).await?;
        }
        Ok(())
    }

    async fn flush_pending_commentary(&mut self) -> Result<(), VoiceError> {
        while let Some(chunk) = self.pending_commentary.pop_front() {
            self.commentary_seq += 1;
            let event_id = format!("voice-commentary-{}", self.commentary_seq);
            let frame = self.session.append_commentary(event_id, chunk)?;
            self.transport.send_frame(&frame).await?;
        }
        Ok(())
    }

    async fn cancel_all_jobs(&mut self, reason: Option<&str>) {
        let jobs: Vec<ActiveJob> = self.active_jobs.drain().map(|(_, job)| job).collect();
        for job in jobs {
            job.cancel.cancel();
            let _ = self.host.cancel_job(&job.job_id, reason).await;
            self.emit(VoiceLoopEvent::JobCancelled {
                job_id: job.job_id,
                reason: reason.map(str::to_owned),
            });
        }
    }

    async fn handle_tool_call(&mut self, call: ToolCall) -> Result<(), VoiceError> {
        let invocation = VoiceToolInvocation {
            call_id: call.call_id.clone(),
            name: call.name.clone(),
            arguments: call.arguments,
        };
        match self.tool_tiers.get(&call.name).copied() {
            Some(VoiceToolTier::Fast) => {
                let result = self.host.execute_fast(&invocation).await;
                if let Some(frame) = self.session.tool_output(&call.call_id, result.output)? {
                    self.transport.send_frame(&frame).await?;
                }
                self.emit(VoiceLoopEvent::FastToolCompleted {
                    call_id: call.call_id,
                    tool_name: call.name,
                    is_error: result.is_error,
                });
            }
            Some(VoiceToolTier::AsyncDispatch) => {
                let output = match self.host.dispatch_async(invocation, self.bg_tx.clone()).await {
                    Ok(dispatched) => {
                        let ack = json!({
                            "status": "dispatched",
                            "job_id": dispatched.job_id,
                            "summary": dispatched.summary,
                        })
                        .to_string();
                        self.active_jobs.insert(
                            dispatched.job_id.clone(),
                            ActiveJob {
                                job_id: dispatched.job_id.clone(),
                                call_id: call.call_id.clone(),
                                cancel: dispatched.cancel,
                            },
                        );
                        self.emit(VoiceLoopEvent::AsyncJobDispatched {
                            job_id: dispatched.job_id,
                            call_id: call.call_id.clone(),
                            tool_name: call.name,
                            summary: dispatched.summary,
                        });
                        ack
                    }
                    Err(err) => json!({
                        "status": "error",
                        "error": err,
                    })
                    .to_string(),
                };
                if let Some(frame) = self.session.tool_output(&call.call_id, output)? {
                    self.transport.send_frame(&frame).await?;
                }
            }
            None => {
                let output = json!({
                    "status": "error",
                    "error": format!("unknown voice tool `{}`", call.name),
                })
                .to_string();
                if let Some(frame) = self.session.tool_output(&call.call_id, output)? {
                    self.transport.send_frame(&frame).await?;
                }
            }
        }
        Ok(())
    }

    async fn handle_effects(&mut self, effects: Vec<Effect>) -> Result<Option<VoiceLoopOutcome>, VoiceError> {
        for effect in effects {
            match effect {
                Effect::Send(frame) => {
                    self.transport.send_frame(&frame).await?;
                }
                Effect::Ready {
                    session_id,
                    output_pcm_rate,
                } => {
                    self.emit(VoiceLoopEvent::Ready {
                        session_id,
                        output_pcm_rate,
                    });
                    self.flush_pending_commentary().await?;
                }
                Effect::Play { audio, length } => {
                    self.emit(VoiceLoopEvent::PlayAudio { audio, length });
                }
                Effect::Flush => {
                    self.emit(VoiceLoopEvent::FlushAudio);
                }
                Effect::ToolCall(call) => {
                    self.handle_tool_call(call).await?;
                }
                Effect::ToolCancelled { call_id, reason } => {
                    let matching_job = self
                        .active_jobs
                        .iter()
                        .find_map(|(job_id, job)| (job.call_id == call_id).then(|| job_id.clone()));
                    if let Some(job_id) = matching_job
                        && let Some(job) = self.active_jobs.remove(&job_id)
                    {
                        job.cancel.cancel();
                        let _ = self.host.cancel_job(&job.job_id, reason.as_deref()).await;
                        self.emit(VoiceLoopEvent::JobCancelled {
                            job_id: job.job_id,
                            reason,
                        });
                    }
                }
                Effect::InputTranscript { text, turn, is_final } => {
                    self.emit(VoiceLoopEvent::InputTranscript { text, turn, is_final });
                }
                Effect::OutputTranscript { text, is_final } => {
                    self.emit(VoiceLoopEvent::OutputTranscript { text, is_final });
                }
                Effect::Warning { code, message } => {
                    self.emit(VoiceLoopEvent::Warning { code, message });
                }
                Effect::Closing { code, reason, reconnect } => {
                    self.emit(VoiceLoopEvent::Closing {
                        code,
                        reason: reason.clone(),
                        reconnect,
                    });
                    return Ok(Some(VoiceLoopOutcome {
                        session_id: self.session.session_id().map(str::to_owned),
                        reconnect: reconnect.unwrap_or(false),
                        reason,
                    }));
                }
            }
        }
        Ok(None)
    }

    async fn handle_background_event(&mut self, event: VoiceBackgroundEvent) -> Result<(), VoiceError> {
        let job_id = event.job_id().to_owned();
        if event.is_terminal() {
            self.active_jobs.remove(&job_id);
        }
        let commentary = event.format_for_voice();
        self.send_commentary_chunks(&commentary).await?;
        self.emit(VoiceLoopEvent::BackgroundEventInjected { job_id, commentary });
        Ok(())
    }

    async fn handle_control(&mut self, cmd: VoiceControl) -> Result<Option<VoiceLoopOutcome>, VoiceError> {
        match cmd {
            VoiceControl::PushMic(pcm) => {
                for frame in self.session.push_mic(&pcm) {
                    self.transport.send_binary(frame).await?;
                }
            }
            VoiceControl::SetMic(enabled) => {
                if let Some(frame) = self.session.set_mic(enabled) {
                    self.transport.send_frame(&frame).await?;
                }
            }
            VoiceControl::OnPlayed(position) => {
                for frame in self.session.on_played(position) {
                    self.transport.send_frame(&frame).await?;
                }
            }
            VoiceControl::UpdateViewport(context) => {
                let trimmed = context.trim();
                if !trimmed.is_empty() {
                    let note = format!("[viewport context]\n{trimmed}");
                    self.send_commentary_chunks(&note).await?;
                }
            }
            VoiceControl::SteerJob { job_id, instruction } => match self.host.steer_job(&job_id, &instruction).await {
                Ok(()) => {
                    self.emit(VoiceLoopEvent::JobSteered { job_id, instruction });
                }
                Err(message) => {
                    self.emit(VoiceLoopEvent::Warning {
                        code: "steer_failed".into(),
                        message,
                    });
                }
            },
            VoiceControl::CancelJob { job_id, reason } => {
                if let Some(job) = self.active_jobs.remove(&job_id) {
                    job.cancel.cancel();
                }
                match self.host.cancel_job(&job_id, reason.as_deref()).await {
                    Ok(()) => {
                        self.emit(VoiceLoopEvent::JobCancelled { job_id, reason });
                    }
                    Err(message) => {
                        self.emit(VoiceLoopEvent::Warning {
                            code: "cancel_failed".into(),
                            message,
                        });
                    }
                }
            }
            VoiceControl::Shutdown => {
                return Ok(Some(VoiceLoopOutcome {
                    session_id: self.session.session_id().map(str::to_owned),
                    reconnect: false,
                    reason: Some("shutdown".into()),
                }));
            }
        }
        Ok(None)
    }

    /// Runs the full-duplex event loop until shutdown, remote close, cancellation, or error.
    pub async fn run(
        mut self,
        mut control_rx: mpsc::Receiver<VoiceControl>,
        mut bg_rx: mpsc::Receiver<VoiceBackgroundEvent>,
        cancel: CancellationToken,
    ) -> Result<VoiceLoopOutcome, VoiceError> {
        if let Some(first) = self.first_frame.take() {
            self.transport.send_frame(&first).await?;
        }

        let mut bg_closed = false;
        let result = loop {
            tokio::select! {
                biased;
                _ = cancel.cancelled() => {
                    break Err(VoiceError::Cancelled);
                }
                ctrl = control_rx.recv() => {
                    match ctrl {
                        Some(cmd) => match self.handle_control(cmd).await {
                            Ok(Some(outcome)) => break Ok(outcome),
                            Ok(None) => {}
                            Err(err) => break Err(err),
                        },
                        None => {
                            break Ok(VoiceLoopOutcome {
                                session_id: self.session.session_id().map(str::to_owned),
                                reconnect: false,
                                reason: Some("control_closed".into()),
                            });
                        }
                    }
                }
                bg = bg_rx.recv(), if !bg_closed => {
                    match bg {
                        Some(event) => {
                            if let Err(err) = self.handle_background_event(event).await {
                                break Err(err);
                            }
                        }
                        None => {
                            bg_closed = true;
                        }
                    }
                }
                incoming = self.transport.recv() => {
                    match incoming {
                        Ok(Incoming::Text(raw)) => {
                            let effects = match self.session.on_text(&raw) {
                                Ok(effects) => effects,
                                Err(err) => break Err(VoiceError::Session(err)),
                            };
                            match self.handle_effects(effects).await {
                                Ok(Some(outcome)) => break Ok(outcome),
                                Ok(None) => {}
                                Err(err) => break Err(err),
                            }
                        }
                        Ok(Incoming::Audio(bytes)) => {
                            let effects = match self.session.on_binary(&bytes) {
                                Ok(effects) => effects,
                                Err(err) => break Err(VoiceError::Session(err)),
                            };
                            match self.handle_effects(effects).await {
                                Ok(Some(outcome)) => break Ok(outcome),
                                Ok(None) => {}
                                Err(err) => break Err(err),
                            }
                        }
                        Ok(Incoming::Closed(closed)) => {
                            let is_live = self.session.is_live();
                            if let Some(err) = closed.into_error(is_live) {
                                break Err(VoiceError::Closed(err));
                            }
                            break Ok(VoiceLoopOutcome {
                                session_id: self.session.session_id().map(str::to_owned),
                                reconnect: false,
                                reason: Some("closed".into()),
                            });
                        }
                        Err(err) => break Err(err),
                    }
                }
            }
        };

        self.cancel_all_jobs(Some("voice_session_ended")).await;
        self.transport.close().await;
        result
    }
}

#[cfg(test)]
mod tests {
    use std::sync::atomic::{AtomicBool, Ordering};
    use std::time::Duration;

    use serde_json::{Value, json};
    use tokio::sync::Notify;
    use vibevalley_kit::sync::Mutex;
    use vibevalley_oar::BoxFuture;
    use vibevalley_realtime::moss::{Closed, Incoming, LiveFrame};

    use super::*;
    use crate::voice::{DispatchedJob, VoiceToolResult, VoiceToolSpec};

    struct MockTransport {
        inbound_rx: mpsc::Receiver<Incoming>,
        outbound_tx: mpsc::Sender<Value>,
        binary_tx: mpsc::Sender<Vec<u8>>,
        closed: Arc<AtomicBool>,
    }

    impl VoiceTransport for MockTransport {
        fn send_frame<'a>(&'a mut self, frame: &'a LiveFrame) -> BoxFuture<'a, Result<(), VoiceError>> {
            Box::pin(async move {
                let parsed: Value = serde_json::from_str(&frame.to_json()).expect("valid MOSS JSON");
                self.outbound_tx
                    .send(parsed)
                    .await
                    .map_err(|e| VoiceError::Transport(e.to_string()))
            })
        }

        fn send_binary<'a>(&'a mut self, bytes: Vec<u8>) -> BoxFuture<'a, Result<(), VoiceError>> {
            Box::pin(async move {
                self.binary_tx
                    .send(bytes)
                    .await
                    .map_err(|e| VoiceError::Transport(e.to_string()))
            })
        }

        fn recv<'a>(&'a mut self) -> BoxFuture<'a, Result<Incoming, VoiceError>> {
            Box::pin(async move {
                Ok(self.inbound_rx.recv().await.unwrap_or(Incoming::Closed(Closed::Dropped)))
            })
        }

        fn close<'a>(&'a mut self) -> BoxFuture<'a, ()> {
            Box::pin(async move {
                self.closed.store(true, Ordering::SeqCst);
            })
        }
    }

    struct MockHost {
        steered: Arc<Mutex<Vec<(String, String)>>>,
        cancelled: Arc<Mutex<Vec<(String, Option<String>)>>>,
        job_release: Arc<Notify>,
    }

    impl MockHost {
        fn new() -> Self {
            Self {
                steered: Arc::new(Mutex::new(Vec::new())),
                cancelled: Arc::new(Mutex::new(Vec::new())),
                job_release: Arc::new(Notify::new()),
            }
        }
    }

    impl VoiceToolHost for MockHost {
        fn tools(&self) -> Vec<VoiceToolSpec> {
            vec![
                VoiceToolSpec::fast(
                    "get_status",
                    "Read workspace status quickly",
                    json!({ "type": "object", "properties": {} }),
                ),
                VoiceToolSpec::async_dispatch(
                    "dispatch_coder",
                    "Dispatch a coding task asynchronously",
                    json!({
                        "type": "object",
                        "properties": { "task": { "type": "string" } },
                        "required": ["task"]
                    }),
                ),
            ]
        }

        fn execute_fast<'a>(&'a self, call: &'a VoiceToolInvocation) -> BoxFuture<'a, VoiceToolResult> {
            Box::pin(async move {
                assert_eq!(call.name, "get_status");
                VoiceToolResult::ok(r#"{"active_sessions":2,"board":"green"}"#)
            })
        }

        fn dispatch_async<'a>(
            &'a self,
            call: VoiceToolInvocation,
            events: mpsc::Sender<VoiceBackgroundEvent>,
        ) -> BoxFuture<'a, Result<DispatchedJob, String>> {
            let release = self.job_release.clone();
            Box::pin(async move {
                let job_id = format!("job-{}", call.call_id);
                let cancel = CancellationToken::new();
                let worker_cancel = cancel.clone();
                let worker_job_id = job_id.clone();
                let tool_name = call.name.clone();
                tokio::spawn(async move {
                    let _ = events
                        .send(VoiceBackgroundEvent::WorkerStarted {
                            job_id: worker_job_id.clone(),
                            tool_name,
                            summary: "Implementing feature".into(),
                        })
                        .await;
                    tokio::select! {
                        _ = worker_cancel.cancelled() => {}
                        _ = release.notified() => {
                            let _ = events
                                .send(VoiceBackgroundEvent::WorkerCompleted {
                                    job_id: worker_job_id,
                                    summary: "Feature implemented".into(),
                                    output: Some("All 12 tests passed".into()),
                                })
                                .await;
                        }
                    }
                });
                Ok(DispatchedJob {
                    job_id,
                    summary: "Dispatched coder worker".into(),
                    cancel,
                })
            })
        }

        fn steer_job<'a>(&'a self, job_id: &'a str, instruction: &'a str) -> BoxFuture<'a, Result<(), String>> {
            let steered = self.steered.clone();
            let job_id = job_id.to_owned();
            let instruction = instruction.to_owned();
            Box::pin(async move {
                steered.lock().push((job_id, instruction));
                Ok(())
            })
        }

        fn cancel_job<'a>(&'a self, job_id: &'a str, reason: Option<&'a str>) -> BoxFuture<'a, Result<(), String>> {
            let cancelled = self.cancelled.clone();
            let job_id = job_id.to_owned();
            let reason = reason.map(str::to_owned);
            Box::pin(async move {
                cancelled.lock().push((job_id, reason));
                Ok(())
            })
        }
    }

    async fn handshake(inbound_tx: &mpsc::Sender<Incoming>, outbound_rx: &mut mpsc::Receiver<Value>) {
        // 1. Client sends attach_session
        let attach = outbound_rx.recv().await.unwrap();
        assert_eq!(attach["action"], "attach_session");
        inbound_tx
            .send(Incoming::Text(
                r#"{"action":"session_attached","data":{"session_id":"sess-1","memory_scope":"session","delegation":"none"}}"#.into(),
            ))
            .await
            .unwrap();

        // 2. Client sends session.update
        let update = outbound_rx.recv().await.unwrap();
        assert_eq!(update["action"], "session.update");
        inbound_tx
            .send(Incoming::Text(r#"{"action":"session.updated","data":{"error":""}}"#.into()))
            .await
            .unwrap();

        // 3. Client sends media.configure
        let media = outbound_rx.recv().await.unwrap();
        assert_eq!(media["action"], "media.configure");
        inbound_tx
            .send(Incoming::Text(
                r#"{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":48000},"input_audio":{"format":"pcm16","sample_rate":16000},"playback":"client"}}"#
                    .into(),
            ))
            .await
            .unwrap();

        // 4. Client sends media.mode + mic_state
        let mode = outbound_rx.recv().await.unwrap();
        assert_eq!(mode["action"], "media.mode");
        let mic = outbound_rx.recv().await.unwrap();
        assert_eq!(mic["action"], "mic_state");
    }

    #[tokio::test]
    async fn voice_loop_handles_fast_tool_async_dispatch_background_injection_steer_cancel_and_barge_in() {
        let (inbound_tx, inbound_rx) = mpsc::channel(32);
        let (outbound_tx, mut outbound_rx) = mpsc::channel(64);
        let (binary_tx, _binary_rx) = mpsc::channel(16);
        let closed = Arc::new(AtomicBool::new(false));

        let host = Arc::new(MockHost::new());
        let agent = VoiceAgent::new(
            VoiceAgentConfig::new(LiveModel::Live, "Vibe", "You are a voice facilitator.", "Keep replies crisp."),
            host.clone(),
        );

        let (control_tx, control_rx) = mpsc::channel(32);
        let (bg_tx, bg_rx) = mpsc::channel(32);
        let (event_tx, mut event_rx) = mpsc::channel(64);
        let cancel = CancellationToken::new();

        let transport = Box::new(MockTransport {
            inbound_rx,
            outbound_tx,
            binary_tx,
            closed: closed.clone(),
        });

        let handle = tokio::spawn({
            let cancel = cancel.clone();
            async move {
                agent
                    .run_with_transport(transport, control_rx, bg_tx, bg_rx, Some(event_tx), cancel)
                    .await
            }
        });

        handshake(&inbound_tx, &mut outbound_rx).await;

        let ready = event_rx.recv().await.unwrap();
        assert_eq!(
            ready,
            VoiceLoopEvent::Ready {
                session_id: "sess-1".into(),
                output_pcm_rate: Some(48_000),
            }
        );

        // 1. Fast tool execution: returns tool output synchronously.
        inbound_tx
            .send(Incoming::Text(
                r#"{"action":"response.function_call_arguments.done","data":{"call_id":"fast-1","name":"get_status","arguments":"{}"}}"#.into(),
            ))
            .await
            .unwrap();
        let fast_out = outbound_rx.recv().await.unwrap();
        assert_eq!(fast_out["action"], "conversation.item.create");
        assert_eq!(fast_out["item"]["call_id"], "fast-1");
        assert!(fast_out["item"]["output"].as_str().unwrap().contains("active_sessions"));
        assert_eq!(
            event_rx.recv().await.unwrap(),
            VoiceLoopEvent::FastToolCompleted {
                call_id: "fast-1".into(),
                tool_name: "get_status".into(),
                is_error: false,
            }
        );

        // 2. AsyncDispatch tool: immediately returns dispatched ack BEFORE worker finishes.
        inbound_tx
            .send(Incoming::Text(
                r#"{"action":"response.function_call_arguments.done","data":{"call_id":"async-1","name":"dispatch_coder","arguments":"{\"task\":\"add tests\"}"}}"#.into(),
            ))
            .await
            .unwrap();

        // Collect outbound frames until we see both the dispatched tool output and WorkerStarted commentary.
        let mut saw_dispatched_ack = false;
        let mut saw_started_commentary = false;
        for _ in 0..2 {
            let frame = outbound_rx.recv().await.unwrap();
            match frame["action"].as_str() {
                Some("conversation.item.create") => {
                    assert_eq!(frame["item"]["call_id"], "async-1");
                    let payload: Value = serde_json::from_str(frame["item"]["output"].as_str().unwrap()).unwrap();
                    assert_eq!(payload["status"], "dispatched");
                    assert_eq!(payload["job_id"], "job-async-1");
                    saw_dispatched_ack = true;
                }
                Some("session.commentary.append") => {
                    assert!(frame["content"].as_str().unwrap().contains("[worker started] job=job-async-1"));
                    saw_started_commentary = true;
                }
                other => panic!("unexpected frame: {other:?} ({frame})"),
            }
        }
        assert!(saw_dispatched_ack && saw_started_commentary);

        // 3. Steer running background job.
        control_tx
            .send(VoiceControl::SteerJob {
                job_id: "job-async-1".into(),
                instruction: "Focus on unit tests first".into(),
            })
            .await
            .unwrap();
        tokio::time::sleep(Duration::from_millis(20)).await;
        assert_eq!(
            host.steered.lock().as_slice(),
            &[("job-async-1".to_string(), "Focus on unit tests first".to_string())]
        );

        // 4. Release worker -> WorkerCompleted injected back into MOSS Live commentary.
        host.job_release.notify_one();
        let completed_frame = outbound_rx.recv().await.unwrap();
        assert_eq!(completed_frame["action"], "session.commentary.append");
        let content = completed_frame["content"].as_str().unwrap();
        assert!(content.contains("[worker completed] job=job-async-1"));
        assert!(content.contains("All 12 tests passed"));

        // 5. Barge-in interruption: server sends audio context + audio, then response.audio.stop cuts playback.
        inbound_tx
            .send(Incoming::Text(
                r#"{"action":"response.audio.context","data":{"run_id":"r1","turn_id":"t1","chunk_id":"c1","duration_ms":200}}"#.into(),
            ))
            .await
            .unwrap();
        inbound_tx.send(Incoming::Audio(vec![0u8; 640])).await.unwrap();
        control_tx.send(VoiceControl::OnPlayed(Duration::from_millis(50))).await.unwrap();
        inbound_tx
            .send(Incoming::Text(
                r#"{"action":"response.audio.stop","data":{"run_id":"r1","turn_id":"t1"}}"#.into(),
            ))
            .await
            .unwrap();

        let stopped_receipt = outbound_rx.recv().await.unwrap();
        assert_eq!(stopped_receipt["action"], "playback.stopped");
        assert_eq!(stopped_receipt["run_id"], "r1");

        // Drain events and confirm FlushAudio was emitted.
        let mut saw_flush = false;
        while let Ok(ev) = event_rx.try_recv() {
            if ev == VoiceLoopEvent::FlushAudio {
                saw_flush = true;
            }
        }
        assert!(saw_flush, "expected FlushAudio event on barge-in");

        // 6. Dispatch another async job and cancel it via VoiceControl::CancelJob.
        inbound_tx
            .send(Incoming::Text(
                r#"{"action":"response.function_call_arguments.done","data":{"call_id":"async-2","name":"dispatch_coder","arguments":"{\"task\":\"refactor\"}"}}"#.into(),
            ))
            .await
            .unwrap();
        // Drain dispatched ack + started commentary
        let _ = outbound_rx.recv().await.unwrap();
        let _ = outbound_rx.recv().await.unwrap();

        control_tx
            .send(VoiceControl::CancelJob {
                job_id: "job-async-2".into(),
                reason: Some("user_interrupted".into()),
            })
            .await
            .unwrap();
        tokio::time::sleep(Duration::from_millis(20)).await;
        assert_eq!(
            host.cancelled.lock().as_slice(),
            &[("job-async-2".to_string(), Some("user_interrupted".to_string()))]
        );

        // 7. Graceful shutdown.
        control_tx.send(VoiceControl::Shutdown).await.unwrap();
        let outcome = handle.await.unwrap().unwrap();
        assert_eq!(outcome.session_id.as_deref(), Some("sess-1"));
        assert_eq!(outcome.reason.as_deref(), Some("shutdown"));
        assert!(closed.load(Ordering::SeqCst));
    }

    #[tokio::test]
    async fn voice_loop_injects_viewport_and_cancels_job_via_control() {
        let (inbound_tx, inbound_rx) = mpsc::channel(32);
        let (outbound_tx, mut outbound_rx) = mpsc::channel(64);
        let (binary_tx, _binary_rx) = mpsc::channel(16);
        let closed = Arc::new(AtomicBool::new(false));

        let host = Arc::new(MockHost::new());
        let agent = VoiceAgent::new(
            VoiceAgentConfig::new(LiveModel::Live, "Vibe", "Facilitator", "Concise"),
            host.clone(),
        );

        let (control_tx, control_rx) = mpsc::channel(32);
        let (bg_tx, bg_rx) = mpsc::channel(32);
        let (event_tx, mut event_rx) = mpsc::channel(64);
        let cancel = CancellationToken::new();

        let transport = Box::new(MockTransport {
            inbound_rx,
            outbound_tx,
            binary_tx,
            closed: closed.clone(),
        });

        let handle = tokio::spawn({
            let cancel = cancel.clone();
            let bg_tx_loop = bg_tx.clone();
            async move {
                agent
                    .run_with_transport(transport, control_rx, bg_tx_loop, bg_rx, Some(event_tx), cancel)
                    .await
            }
        });

        handshake(&inbound_tx, &mut outbound_rx).await;
        let _ = event_rx.recv().await.unwrap();

        // Viewport context injection
        control_tx
            .send(VoiceControl::UpdateViewport("Whiteboard: Architecture Diagram (3 nodes selected)".into()))
            .await
            .unwrap();
        let vp_frame = outbound_rx.recv().await.unwrap();
        assert_eq!(vp_frame["action"], "session.commentary.append");
        assert!(vp_frame["content"].as_str().unwrap().contains("[viewport context]"));
        assert!(vp_frame["content"].as_str().unwrap().contains("Architecture Diagram"));

        // WorkerAsking background event injection
        bg_tx
            .send(VoiceBackgroundEvent::WorkerAsking {
                job_id: "job-ext-1".into(),
                question: "Should I target SQLite or Postgres?".into(),
            })
            .await
            .unwrap();
        let ask_frame = outbound_rx.recv().await.unwrap();
        assert_eq!(ask_frame["action"], "session.commentary.append");
        assert!(ask_frame["content"].as_str().unwrap().contains("[worker needs input] job=job-ext-1"));

        // Dispatch async job then cancel via VoiceControl::CancelJob
        inbound_tx
            .send(Incoming::Text(
                r#"{"action":"response.function_call_arguments.done","data":{"call_id":"c-cancel","name":"dispatch_coder","arguments":"{\"task\":\"long job\"}"}}"#.into(),
            ))
            .await
            .unwrap();
        let _ = outbound_rx.recv().await.unwrap();
        let _ = outbound_rx.recv().await.unwrap();

        control_tx
            .send(VoiceControl::CancelJob {
                job_id: "job-c-cancel".into(),
                reason: Some("changed_mind".into()),
            })
            .await
            .unwrap();
        tokio::time::sleep(Duration::from_millis(20)).await;
        assert_eq!(
            host.cancelled.lock().as_slice(),
            &[("job-c-cancel".to_string(), Some("changed_mind".to_string()))]
        );

        control_tx.send(VoiceControl::Shutdown).await.unwrap();
        let _ = handle.await.unwrap().unwrap();
        assert!(closed.load(Ordering::SeqCst));
    }
}
