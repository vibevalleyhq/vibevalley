use std::io;
use std::sync::Arc;
use std::time::Duration;

use tokio::sync::mpsc;
use tracing::instrument::WithSubscriber as _;
use vibevalley_agent::durable::BoxFuture;
use vibevalley_kit::sync::Mutex;
use vibevalley_oar::{
    Capabilities, ContentBlock, ControlAction, ControlOutcome, ControlStatus, Event, EventKind, Installation, ModelInfo, PermissionDecision, Registry,
    Runtime as OarRuntime, Session as OarSession, SessionOptions, SessionStatus, voyage,
};
use vibevalley_protocol::{ExecutionPolicy, Phase, Session, SessionAction, SessionController};

use vibevalley_server::context::{Context, Http, LiveState, Outbox, PublicDownload, StateFeed, TaskGroup};
use vibevalley_server::runtime::session::RuntimeDriver;
use vibevalley_server::runtime::{RuntimeConfig, SessionEngine, reopen_sessions_async, runtime_host};
use vibevalley_server::service::Service;

#[derive(Clone, Default)]
struct SharedBuf(Arc<Mutex<Vec<u8>>>);

struct BufWriter(Arc<Mutex<Vec<u8>>>);

impl io::Write for BufWriter {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        self.0.lock().extend_from_slice(buf);
        Ok(buf.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

impl<'a> tracing_subscriber::fmt::MakeWriter<'a> for SharedBuf {
    type Writer = BufWriter;

    fn make_writer(&'a self) -> Self::Writer {
        BufWriter(self.0.clone())
    }
}

struct StubSession {
    id: String,
    tx: mpsc::Sender<Event>,
    rx: Mutex<Option<mpsc::Receiver<Event>>>,
}

impl OarSession for StubSession {
    fn id(&self) -> String {
        self.id.clone()
    }

    fn control<'a>(&'a self, action: ControlAction, _: &'a str, input_id: &'a str, span_id: &'a str) -> BoxFuture<'a, vibevalley_oar::Result<ControlOutcome>> {
        Box::pin(async move {
            Ok(ControlOutcome {
                action,
                status: ControlStatus::Accepted,
                code: String::new(),
                reason: String::new(),
                span_id: span_id.into(),
                input_id: input_id.into(),
            })
        })
    }

    fn records(&self) -> Vec<voyage::Record> {
        vec![]
    }

    fn subscribe_records(&self, _: Option<u64>) -> mpsc::Receiver<voyage::Record> {
        let (_tx, rx) = mpsc::channel(1);
        rx
    }

    fn runtime_id(&self) -> &str {
        "stub"
    }

    fn status(&self) -> SessionStatus {
        SessionStatus::Idle
    }

    fn events(&self) -> mpsc::Receiver<Event> {
        self.rx.lock().take().unwrap_or_else(|| mpsc::channel(1).1)
    }

    fn prompt(&self, _: Vec<ContentBlock>) -> BoxFuture<'_, vibevalley_oar::Result<()>> {
        Box::pin(async { Ok(()) })
    }

    fn steer(&self, _: Vec<ContentBlock>) -> BoxFuture<'_, vibevalley_oar::Result<()>> {
        Box::pin(async { Ok(()) })
    }

    fn queue(&self, _: Vec<ContentBlock>) -> BoxFuture<'_, vibevalley_oar::Result<()>> {
        Box::pin(async { Ok(()) })
    }

    fn abort(&self) -> BoxFuture<'_, vibevalley_oar::Result<()>> {
        Box::pin(async { Ok(()) })
    }

    fn respond_permission<'a>(&'a self, _: &'a str, _: PermissionDecision) -> BoxFuture<'a, vibevalley_oar::Result<()>> {
        Box::pin(async { Ok(()) })
    }

    fn dispose(&self) -> BoxFuture<'_, ()> {
        self.signal_dispose();
        Box::pin(async {})
    }

    fn signal_dispose(&self) {
        let _ = self.tx.try_send(Event {
            seq: 0,
            at_ms: 0,
            agent_path: vec![],
            kind: EventKind::SessionEnded,
        });
    }
}

struct StubRuntime;

impl OarRuntime for StubRuntime {
    fn id(&self) -> &str {
        "stub"
    }

    fn display_name(&self) -> &str {
        "Stub"
    }

    fn capabilities(&self) -> Capabilities {
        Capabilities::default()
    }

    fn installation(&self) -> BoxFuture<'_, Installation> {
        Box::pin(async {
            Installation::Available {
                version: None,
                path: std::path::PathBuf::from("/bin/true"),
            }
        })
    }

    fn list_models(&self) -> BoxFuture<'_, vibevalley_oar::Result<Vec<ModelInfo>>> {
        Box::pin(async { Ok(vec![]) })
    }

    fn open(&self, _: SessionOptions) -> BoxFuture<'_, vibevalley_oar::Result<Arc<dyn OarSession>>> {
        Box::pin(async {
            let (tx, rx) = mpsc::channel(64);
            Ok(Arc::new(StubSession {
                id: "stub-1".into(),
                tx,
                rx: Mutex::new(Some(rx)),
            }) as Arc<dyn OarSession>)
        })
    }
}

#[tokio::test]
async fn pump_async_quiet_timer_uses_virtual_clock_and_propagates_session_pump_span() {
    let buf = SharedBuf::default();
    let subscriber = tracing_subscriber::fmt()
        .with_max_level(tracing::Level::DEBUG)
        .with_ansi(false)
        .with_writer(buf.clone())
        .finish();

    async {
        let dir = tempfile::tempdir().unwrap();
        let service = Service::open(dir.path()).await.unwrap();
        let outbox = Arc::new(Outbox::new(service.clone()));
        let ctx = Arc::new(Context::new(
            service,
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            vibevalley_kit::core::time::system_clock(),
            Arc::new(Http),
            Arc::new(PublicDownload),
        ));
        let _opened = reopen_sessions_async(&runtime_host(ctx.clone(), None), &std::collections::HashSet::new())
            .await
            .unwrap();
        let mut cfg = RuntimeConfig::under(dir.path());
        cfg.quiet_after = Duration::from_secs(300);
        let config = Arc::new(cfg);
        let mut registry = Registry::new();
        registry.register(Arc::new(StubRuntime));
        let drivers = Arc::new(RuntimeDriver {
            registry: Arc::new(registry),
            model: None,
        });
        let sessions = SessionEngine::new_async(runtime_host(ctx.clone(), None), Arc::new(tokio::sync::Mutex::new(())), drivers, config, None)
            .await
            .unwrap();

        let (tx, rx) = mpsc::channel(64);
        let agent = Arc::new(StubSession {
            id: "stub-quiet".into(),
            tx: tx.clone(),
            rx: Mutex::new(Some(rx)),
        });
        let mut session = Session::new(
            "w-quiet",
            SessionController::IssueBoard,
            "Quiet test",
            "stub",
            ExecutionPolicy::SandboxDir,
            ctx.now(),
        );
        session.phase = Phase::working(ctx.now(), SessionAction::Thinking, "");

        sessions.go_live_async(agent, session, None).await.unwrap();
        // Pause after `go_live_async` commits to SQLite so `sqlx` pool acquisition does not
        // observe auto-advanced virtual time, while `pump_async` still starts under the paused clock.
        tokio::time::pause();
        let wall_start = std::time::Instant::now();
        tokio::task::yield_now().await;

        let live_phase = || ctx.live.session("w-quiet").and_then(|s| s.phase);

        tokio::time::advance(Duration::from_secs(290)).await;
        tokio::task::yield_now().await;
        assert!(
            matches!(live_phase(), Some(Phase::Working(ref w)) if w.quiet_since.is_none()),
            "session must not be quiet before quiet_after elapses"
        );

        tokio::time::advance(Duration::from_secs(15)).await;
        for _ in 0..8 {
            tokio::task::yield_now().await;
            if matches!(live_phase(), Some(Phase::Working(ref w)) if w.quiet_since.is_some()) {
                break;
            }
        }
        assert!(
            matches!(live_phase(), Some(Phase::Working(ref w)) if w.quiet_since.is_some()),
            "session must become quiet once virtual quiet_after elapses"
        );
        assert!(
            wall_start.elapsed() < Duration::from_secs(2),
            "5 virtual minutes must elapse instantaneously, took {:?}",
            wall_start.elapsed()
        );

        tx.try_send(Event {
            seq: 1,
            at_ms: ctx.now() as u64,
            agent_path: vec![],
            kind: EventKind::TextDelta { text: "progress".into() },
        })
        .unwrap();
        for _ in 0..8 {
            tokio::task::yield_now().await;
            if matches!(live_phase(), Some(Phase::Working(ref w)) if w.quiet_since.is_none()) {
                break;
            }
        }
        assert!(
            matches!(live_phase(), Some(Phase::Working(ref w)) if w.quiet_since.is_none()),
            "event arrival must clear quiet_since"
        );

        tokio::time::resume();
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
        ctx.service.close().await;

        let logs = String::from_utf8(buf.0.lock().clone()).unwrap();
        assert!(
            logs.contains("session.pump{session_id=w-quiet generation=1}"),
            "expected session.pump span in tracing output:\n{logs}"
        );
    }
    .with_subscriber(subscriber)
    .await;
}
