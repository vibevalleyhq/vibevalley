//! Dual-loop orchestrator dispatch facade: coordinates durable [`TextLoop`]
//! turns alongside an optional live full-duplex [`VoiceLoopHandle`].

use std::sync::Arc;

use tokio::sync::mpsc;
use vibevalley_oar::BoxFuture;

use super::types::TurnEnvelope;
use crate::voice::{VoiceBackgroundEvent, VoiceControl};

/// Which execution loop handles an orchestrator interaction.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum LoopMode {
    /// Durable request-response text turn loop (DeepSeek / routed LLM + tool execution).
    Text,
    /// Full-duplex realtime voice loop (MOSS Live foreground dispatcher + async workers).
    Voice,
}

/// Outcome of dispatching an input through [`TextLoop`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TextLoopDispatchResult {
    Accepted,
    Rejected,
}

/// Host adapter trait for the durable text orchestrator loop.
pub trait TextLoop: Send + Sync {
    fn enqueue<'a>(&'a self, envelope: TurnEnvelope) -> BoxFuture<'a, TextLoopDispatchResult>;
    fn stop<'a>(&'a self, agent_id: Option<&'a str>) -> BoxFuture<'a, ()>;
}

/// Handle to a running foreground [`crate::voice::VoiceLoop`].
#[derive(Clone)]
pub struct VoiceLoopHandle {
    control_tx: mpsc::Sender<VoiceControl>,
    bg_tx: mpsc::Sender<VoiceBackgroundEvent>,
}

impl VoiceLoopHandle {
    pub fn new(control_tx: mpsc::Sender<VoiceControl>, bg_tx: mpsc::Sender<VoiceBackgroundEvent>) -> Self {
        Self { control_tx, bg_tx }
    }

    pub fn is_open(&self) -> bool {
        !self.control_tx.is_closed()
    }

    pub fn control_sender(&self) -> &mpsc::Sender<VoiceControl> {
        &self.control_tx
    }

    pub fn background_sender(&self) -> &mpsc::Sender<VoiceBackgroundEvent> {
        &self.bg_tx
    }

    pub async fn send_control(&self, cmd: VoiceControl) -> Result<(), mpsc::error::SendError<VoiceControl>> {
        self.control_tx.send(cmd).await
    }

    pub async fn notify_background(&self, event: VoiceBackgroundEvent) -> Result<(), mpsc::error::SendError<VoiceBackgroundEvent>> {
        self.bg_tx.send(event).await
    }

    pub async fn shutdown(&self) {
        let _ = self.control_tx.send(VoiceControl::Shutdown).await;
    }
}

/// Dual-loop dispatch facade unifying [`TextLoop`] and an optional live [`VoiceLoopHandle`].
pub struct LoopDispatcher {
    text: Arc<dyn TextLoop>,
    voice: vibevalley_kit::sync::Mutex<Option<VoiceLoopHandle>>,
}

impl LoopDispatcher {
    pub fn new(text: Arc<dyn TextLoop>) -> Self {
        Self {
            text,
            voice: vibevalley_kit::sync::Mutex::new(None),
        }
    }

    pub fn attach_voice(&self, handle: VoiceLoopHandle) {
        *self.voice.lock() = Some(handle);
    }

    pub fn detach_voice(&self) -> Option<VoiceLoopHandle> {
        self.voice.lock().take()
    }

    pub fn active_voice(&self) -> Option<VoiceLoopHandle> {
        let mut guard = self.voice.lock();
        if guard.as_ref().is_some_and(|h| !h.is_open()) {
            *guard = None;
        }
        guard.clone()
    }

    /// Returns [`LoopMode::Voice`] when an active voice loop is attached, otherwise [`LoopMode::Text`].
    pub fn active_mode(&self) -> LoopMode {
        if self.active_voice().is_some() {
            LoopMode::Voice
        } else {
            LoopMode::Text
        }
    }

    /// Dispatches a turn envelope to the durable text loop.
    pub async fn dispatch_text(&self, envelope: TurnEnvelope) -> TextLoopDispatchResult {
        self.text.enqueue(envelope).await
    }

    /// Pushes a background worker status event to the active voice loop, returning `true` if delivered.
    pub async fn notify_voice(&self, event: VoiceBackgroundEvent) -> bool {
        let Some(handle) = self.active_voice() else {
            return false;
        };
        handle.notify_background(event).await.is_ok()
    }

    /// Stops the text loop for `agent_id` and shuts down any attached voice loop.
    pub async fn stop_all(&self, agent_id: Option<&str>) {
        self.text.stop(agent_id).await;
        if let Some(handle) = self.detach_voice() {
            handle.shutdown().await;
        }
    }
}

#[cfg(test)]
mod tests {
    use vibevalley_kit::sync::Mutex;

    use super::*;
    use crate::orchestrator::Source;

    struct FakeTextLoop {
        enqueued: Mutex<Vec<String>>,
        stopped: Mutex<Vec<Option<String>>>,
    }

    impl FakeTextLoop {
        fn new() -> Self {
            Self {
                enqueued: Mutex::new(Vec::new()),
                stopped: Mutex::new(Vec::new()),
            }
        }
    }

    impl TextLoop for FakeTextLoop {
        fn enqueue<'a>(&'a self, envelope: TurnEnvelope) -> BoxFuture<'a, TextLoopDispatchResult> {
            Box::pin(async move {
                self.enqueued.lock().push(envelope.line);
                TextLoopDispatchResult::Accepted
            })
        }

        fn stop<'a>(&'a self, agent_id: Option<&'a str>) -> BoxFuture<'a, ()> {
            Box::pin(async move {
                self.stopped.lock().push(agent_id.map(str::to_owned));
            })
        }
    }

    #[tokio::test]
    async fn loop_dispatcher_routes_text_and_voice_modes() {
        let text = Arc::new(FakeTextLoop::new());
        let dispatcher = LoopDispatcher::new(text.clone());

        assert_eq!(dispatcher.active_mode(), LoopMode::Text);
        assert!(
            !dispatcher
                .notify_voice(VoiceBackgroundEvent::WorkerProgress {
                    job_id: "j1".into(),
                    summary: "halfway".into(),
                })
                .await
        );

        let res = dispatcher
            .dispatch_text(TurnEnvelope {
                agent: None,
                channel: "general".into(),
                source: Source::User,
                line: "hello".into(),
                from_user: true,
                messages: vec![],
                port: None,
            })
            .await;
        assert_eq!(res, TextLoopDispatchResult::Accepted);
        assert_eq!(text.enqueued.lock().as_slice(), &["hello"]);

        let (ctrl_tx, mut ctrl_rx) = mpsc::channel(8);
        let (bg_tx, mut bg_rx) = mpsc::channel(8);
        dispatcher.attach_voice(VoiceLoopHandle::new(ctrl_tx, bg_tx));
        assert_eq!(dispatcher.active_mode(), LoopMode::Voice);

        assert!(
            dispatcher
                .notify_voice(VoiceBackgroundEvent::WorkerProgress {
                    job_id: "j1".into(),
                    summary: "halfway".into(),
                })
                .await
        );
        assert_eq!(
            bg_rx.recv().await.unwrap(),
            VoiceBackgroundEvent::WorkerProgress {
                job_id: "j1".into(),
                summary: "halfway".into(),
            }
        );

        dispatcher.stop_all(Some("orch-1")).await;
        assert_eq!(dispatcher.active_mode(), LoopMode::Text);
        assert_eq!(text.stopped.lock().as_slice(), &[Some("orch-1".to_string())]);
        assert!(matches!(ctrl_rx.recv().await, Some(VoiceControl::Shutdown)));
    }
}
