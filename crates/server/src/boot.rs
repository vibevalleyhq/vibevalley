//! Bootstrap wiring helpers invoked by [`crate::app::create_app`]: runtime
//! registry assembly, outbox registration, and cross-domain event bridges
//! (runtime/chat→farm skin).

use std::collections::{HashMap, HashSet};
use std::sync::{Arc, OnceLock};

use vibevalley_agent::{ModelClient, RoutedModelClient, harness::SharedExecution, runtime::VibeValleyRuntime};
use vibevalley_kit::broadcast::{Broadcaster, RecvOutcome};
use vibevalley_kit::core::time::SharedClock;
use vibevalley_oar::Registry;
use vibevalley_protocol::{Phase, ProviderScene};

use crate::agent::{Agent, Profile};
use crate::channel::{ChannelMessageEvent, Chat};
use crate::config::{Config, StartError, failed};
use crate::connector::Options as ConnectorOptions;
use crate::context::{Context, Fetch, Http, LiveState, Outbox, PublicDownload, StateFeed, TaskGroup};
use crate::game::Game;
use crate::issue::{Board, Publisher};
use crate::log::SharedInvokeObserver;
use crate::orchestration::{ConnectorWorkflow, IssueChat, NotifyOptions, SessionChat};
use crate::runtime::{OUTBOX_SESSION_REPORTED, OutboxSessionReported, Runtime, SessionLifecycleEvent};
use crate::service::Service;
use crate::setting::Setting;
use crate::voice::moss::{Realtime, Transcriber};

/// Domain-level test and embedding dependency-injection overrides supplied at
/// server composition time (via [`crate::app::create_app_with_overrides`]).
#[derive(Clone, Default)]
pub struct TestOverrides {
    /// Override runtime registry (tests inject `ScriptedRuntime` here).
    pub registry: Option<Arc<Registry>>,
    /// Shared offline model client for orchestrator and built-in workers.
    pub model_client: Option<Arc<dyn ModelClient>>,
    /// Explicit vendor + download fetchers overriding the network.
    pub media_network: Option<(Arc<dyn Fetch>, Arc<dyn Fetch>)>,
    /// Answers MOSS media/voice vendors offline (`crate::fake::moss::network()`).
    pub offline_media: bool,
    /// Optional RPC invoke observer override for telemetry tests.
    pub invoke_observer: Option<SharedInvokeObserver>,
    /// Optional wall clock override for domain timers/TTLs (`cron`, `remote`, `media`, `issue`, `game`).
    pub clock: Option<SharedClock>,
    pub publisher: Option<Arc<Publisher>>,
    pub connector: Option<ConnectorOptions>,
    pub connector_notify: Option<NotifyOptions>,
    pub voice_realtime: Option<Arc<dyn Realtime>>,
    pub voice_transcriber: Option<Arc<dyn Transcriber>>,
}

/// Compatibility alias for [`TestOverrides`].
pub type Overrides = TestOverrides;

impl TestOverrides {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn with_registry(mut self, registry: Arc<Registry>) -> Self {
        self.registry = Some(registry);
        self
    }

    pub fn with_model_client(mut self, model_client: Arc<dyn ModelClient>) -> Self {
        self.model_client = Some(model_client);
        self
    }

    pub fn with_media_network(mut self, http: Arc<dyn Fetch>, download: Arc<dyn Fetch>) -> Self {
        self.media_network = Some((http, download));
        self
    }

    pub fn offline_media(mut self) -> Self {
        self.offline_media = true;
        self
    }

    pub fn with_invoke_observer(mut self, observer: SharedInvokeObserver) -> Self {
        self.invoke_observer = Some(observer);
        self
    }

    pub fn with_clock(mut self, clock: SharedClock) -> Self {
        self.clock = Some(clock);
        self
    }

    pub fn with_publisher(mut self, publisher: Arc<Publisher>) -> Self {
        self.publisher = Some(publisher);
        self
    }

    pub fn with_connector(mut self, connector: ConnectorOptions) -> Self {
        self.connector = Some(connector);
        self
    }

    pub fn with_connector_notify(mut self, notify: NotifyOptions) -> Self {
        self.connector_notify = Some(notify);
        self
    }

    pub fn with_voice_realtime(mut self, realtime: Arc<dyn Realtime>) -> Self {
        self.voice_realtime = Some(realtime);
        self
    }

    pub fn with_voice_transcriber(mut self, transcriber: Arc<dyn Transcriber>) -> Self {
        self.voice_transcriber = Some(transcriber);
        self
    }
}

pub(crate) fn apply_env_overrides(config: &mut Config, overrides: &mut TestOverrides) {
    if overrides.registry.is_some() || overrides.model_client.is_some() || !vibevalley_protocol::env::var_flag("VIBEVALLEY_TEST_RUNTIMES") {
        return;
    }
    #[cfg(any(test, feature = "fake"))]
    crate::fake::runtime::configure(
        config,
        overrides,
        vibevalley_protocol::env::var_trimmed("VIBEVALLEY_TEST_MODEL_PORT").as_deref(),
    );
    #[cfg(not(any(test, feature = "fake")))]
    {
        let _ = config;
        tracing::warn!("VIBEVALLEY_TEST_RUNTIMES=1 ignored (built without `fake` feature)");
    }
}

pub(crate) async fn open_service(config: &Config) -> Result<Arc<Service>, StartError> {
    for (dir, label) in [
        (&config.home, "the home"),
        (&config.work_root, "the work root"),
        (&config.work_root.join("repos"), "the work root"),
    ] {
        tokio::fs::create_dir_all(dir).await.map_err(|e| failed(label)(&e))?;
    }
    match config.database_url.as_deref() {
        Some(url) => Box::pin(Service::open_url(url)).await.map_err(|e| StartError::from_db(e, None)),
        None => Box::pin(Service::open(&config.home))
            .await
            .map_err(|e| StartError::from_db(e, Some(config.home.join("server.db")))),
    }
}

/// Opens the database service and assembles [`Context`].
pub(crate) async fn open_context(config: &Config, overrides: &TestOverrides) -> Result<Arc<Context>, StartError> {
    let service = open_service(config).await?;
    let (http, download): (Arc<dyn Fetch>, Arc<dyn Fetch>) = match &overrides.media_network {
        Some(network) => network.clone(),
        #[cfg(any(test, feature = "fake"))]
        None if overrides.offline_media => crate::fake::moss::network(),
        #[cfg(not(any(test, feature = "fake")))]
        None if overrides.offline_media => {
            return Err(StartError::new(
                crate::config::StartErrorKind::Boot,
                "offline_media requires the `fake` feature",
            ));
        }
        None => (Arc::new(Http), Arc::new(PublicDownload)),
    };
    let clock = overrides.clock.clone().unwrap_or_else(vibevalley_kit::core::time::system_clock);
    let outbox = Arc::new(Outbox::new(service.clone()).with_clock(clock.clone()));
    Ok(Arc::new(Context::new(
        service,
        TaskGroup::new(),
        Arc::new(LiveState::new()),
        outbox,
        Arc::new(StateFeed::new()),
        clock,
        http,
        download,
    )))
}

/// Seeds the 3 starter guide issues once on a fresh real-server database.
pub(crate) async fn seed_starter_issues_on_boot(config: &Config, overrides: &TestOverrides, setting: &Setting, board: &Board) {
    if !config.probe_runtimes
        || overrides.registry.is_some()
        || overrides.model_client.is_some()
        || overrides.media_network.is_some()
        || overrides.offline_media
    {
        return;
    }
    if let Err(e) = board.seed_starter_issues_if_fresh_async(setting.status().locale).await {
        tracing::warn!(error = %e, "failed to seed starter issues");
    }
}

pub(crate) fn build_runtimes(setting: &Arc<Setting>, home: &std::path::Path, execution: SharedExecution, model: Option<Arc<dyn ModelClient>>) -> Registry {
    let mut registry = Registry::new();
    for r in vibevalley_oar::default_runtimes().list() {
        if r.id() != vibevalley_agent::runtime::ID && r.id() != "scripted" {
            registry.register(r.clone());
        }
    }
    let s_key = setting.clone();
    let s_search = setting.clone();
    let builtin = VibeValleyRuntime::new(
        Arc::new(move || s_key.deepseek_api_key().map(|s| s.expose().to_string())),
        home.join("conversations"),
    )
    .with_execution(Arc::new(OnceLock::from(execution)))
    .with_search(Arc::new(move || s_search.search_settings()));
    let builtin = match model {
        Some(model) => builtin.with_client(model),
        None => {
            let s_route = setting.clone();
            builtin.with_client(Arc::new(RoutedModelClient::new(Arc::new(move |m| {
                s_route.resolve_routed_plan(ProviderScene::Orchestrator, m)
            }))))
        }
    };
    registry.register(Arc::new(builtin));
    registry
}

pub(crate) async fn seat_orchestrators_and_watch(ctx: &Context, profile: &Arc<Profile>, channel: &Arc<Chat>) {
    for orch in profile.orchestrators() {
        if let Err(e) = channel.seat_orchestrator_async(&orch).await {
            tracing::warn!(orchestrator_id = %orch.id, error = %e.message, "failed to seat orchestrator in chat");
        }
    }
    let (c_w, p_w, ctx_seat) = (Arc::downgrade(channel), Arc::downgrade(profile), ctx.clone());
    profile.store.when_kept(Arc::new(move |agent| {
        if let (Some(c), Some(p)) = (c_w.upgrade(), p_w.upgrade())
            && p.is_orchestrator(&agent.id)
        {
            let agent = agent.clone();
            ctx_seat.spawn("channel.seat_orchestrator", async move {
                if let Err(e) = c.seat_orchestrator_async(&agent).await {
                    tracing::warn!(agent_id = %agent.id, error = %e.message, "failed to seat orchestrator in chat");
                }
            });
        }
        Ok(())
    }));
}

#[allow(clippy::too_many_arguments)]
pub(crate) fn register_session_reported_outbox(
    ctx: &Context,
    issue_chat: &Arc<IssueChat>,
    session_chat: &Arc<SessionChat>,
    agent: &Arc<Agent>,
    game: &Arc<Game>,
    runtime: &Arc<Runtime>,
    connector: &Arc<ConnectorWorkflow>,
) {
    let targets = (
        Arc::downgrade(issue_chat),
        Arc::downgrade(session_chat),
        Arc::downgrade(agent),
        Arc::downgrade(game),
        Arc::downgrade(runtime),
        Arc::downgrade(connector),
    );
    ctx.outbox.register(OUTBOX_SESSION_REPORTED, move |delivery| {
        let (ic, sc, ag, g, rt, conn) = targets.clone();
        async move {
            let report: OutboxSessionReported = delivery.decode().map_err(|e| format!("invalid {OUTBOX_SESSION_REPORTED} payload: {e}"))?;
            if let Some(ic) = ic.upgrade() {
                ic.handle_report_async(&report).await.map_err(|e| e.message)?;
            }
            if let Some(sc) = sc.upgrade() {
                sc.handle_report_async(&report).await;
            }
            if let Some(rt) = rt.upgrade()
                && let Some(reported) = rt.session_async(&report.id).await
            {
                if let Some(ag) = ag.upgrade() {
                    ag.memory.keep_session_reported_async(&reported).await;
                    ag.profile
                        .fleet
                        .on_session_reported(&reported.runtime, report.spent.as_ref().and_then(|s| s.cny).map(|n| n.0));
                }
                if let Some(g) = g.upgrade() {
                    g.record_session_report_async(&reported, report.outcome).await;
                }
            }
            if let Some(conn) = conn.upgrade() {
                conn.on_session_reported_async(&report).await;
            }
            Ok::<(), String>(())
        }
    });
}

fn index_sessions(sessions: Vec<vibevalley_protocol::Session>, known: &mut HashMap<String, vibevalley_protocol::Session>, working: &mut HashSet<String>) {
    known.clear();
    working.clear();
    for s in sessions {
        if s.phase.is_working() {
            working.insert(s.id.clone());
        }
        known.insert(s.id.clone(), s);
    }
}

pub(crate) async fn spawn_skin_event_bridge(ctx: &Context, game: &Arc<Game>, runtime: &Arc<Runtime>, channel: &Arc<Chat>) {
    let (mut session_rx, mut doing_rx, mut message_rx) = (runtime.subscribe_events(), runtime.subscribe_doing(), channel.subscribe_message_events());
    let initial_sessions = runtime.list_async().await;
    game.seed_sessions(&initial_sessions);
    let (game, runtime_ref, service, cancel) = (Arc::downgrade(game), Arc::downgrade(runtime), ctx.service.clone(), ctx.task.child_token());

    ctx.spawn("game.event_bridge", async move {
        let (mut known_sessions, mut was_working) = (HashMap::new(), HashSet::new());
        index_sessions(initial_sessions, &mut known_sessions, &mut was_working);
        loop {
            tokio::select! {
                biased;
                _ = cancel.cancelled() => return,
                ev = Broadcaster::recv_logged(&mut session_rx, "game.event_bridge.session") => match ev {
                    RecvOutcome::Item(SessionLifecycleEvent::Changed(session)) => {
                        let Some(g) = game.upgrade() else { return };
                        let others: Vec<&vibevalley_protocol::Session> = known_sessions.values().filter(|s| s.id != session.id).collect();
                        if known_sessions.contains_key(&session.id) { g.on_session_changed(&session, &others); } else { g.on_session_hired(&session, &others); }
                        match &session.phase {
                            Phase::Working(w) => {
                                g.on_session_working(&session, was_working.contains(&session.id), &w.doing);
                                was_working.insert(session.id.clone());
                            }
                            Phase::Done(_) | Phase::Failed(_) | Phase::Resting(_) | Phase::Closed(_) => { was_working.remove(&session.id); }
                        }
                        known_sessions.insert(session.id.clone(), *session);
                    }
                    RecvOutcome::Item(SessionLifecycleEvent::Left { id, closed, merged_commits, .. }) => {
                        was_working.remove(&id);
                        if let Some(g) = game.upgrade() {
                            if let Some(removed) = known_sessions.remove(&id) { g.on_session_left(&removed, closed, merged_commits); } else { g.remove_play(&id); }
                        }
                    }
                    RecvOutcome::Lagged(_) => {
                        if let Some(rt) = runtime_ref.upgrade() {
                            let current = rt.list_async().await;
                            if let Some(g) = game.upgrade() { g.seed_sessions(&current); }
                            index_sessions(current, &mut known_sessions, &mut was_working);
                        }
                    },
                    RecvOutcome::Closed => return,
                },
                ev = Broadcaster::recv_logged(&mut doing_rx, "game.event_bridge.doing") => match ev {
                    RecvOutcome::Item((id, at, doing)) => if let (Some(g), Some(s)) = (game.upgrade(), known_sessions.get(&id)) { g.on_session_doing(s, at, &doing); },
                    RecvOutcome::Lagged(_) => {}
                    RecvOutcome::Closed => return,
                },
                ev = Broadcaster::recv_logged(&mut message_rx, "game.event_bridge.message") => match ev {
                    RecvOutcome::Item(ChannelMessageEvent::Posted { message, thread_issue_id, answers }) => {
                        let Some(g) = game.upgrade() else { return };
                        let thread_worker = if let Some(iid) = thread_issue_id.as_deref() {
                            service
                                .issue
                                .get(iid)
                                .await
                                .ok()
                                .flatten()
                                .and_then(|issue| issue.latest_session_id().cloned())
                                .filter(|sid| known_sessions.get(sid).is_some_and(|s| s.is_board_worker()))
                        } else {
                            None
                        };
                        let mentioned: Vec<String> = message.mentions.iter().filter(|m| known_sessions.contains_key(m.as_str())).cloned().collect();
                        g.on_message_posted(&message.actor, thread_worker.as_deref(), &mentioned, answers.is_some());
                    }
                    RecvOutcome::Item(ChannelMessageEvent::Edited(_)) | RecvOutcome::Lagged(_) => {}
                    RecvOutcome::Closed => return,
                }
            }
        }
    });
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use vibevalley_protocol::{Assignment, Execution, ExecutionPolicy, Issue, Session, SessionClose, SessionController, SessionPermissionMode};

    use super::*;
    use crate::context::{Http, LiveState, Outbox, PublicDownload, StateFeed, TaskGroup};
    use crate::repo::Repo;
    use crate::runtime::RuntimeConfig;
    use crate::service::Service;
    use crate::storage::Storage;

    #[tokio::test]
    async fn skin_event_bridge_clears_play_when_completed_session_leaves_game() {
        let dir = tempfile::tempdir().unwrap();
        let home = dir.path().join("home");
        let work_root = dir.path().join("work");
        let repos_dir = work_root.join("repos");
        tokio::fs::create_dir_all(&home).await.unwrap();
        tokio::fs::create_dir_all(&repos_dir).await.unwrap();

        let service = Service::open(&home).await.unwrap();
        let outbox = Arc::new(Outbox::new(service.clone()));
        let ctx = Arc::new(Context::new(
            service.clone(),
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            vibevalley_kit::core::time::system_clock(),
            Arc::new(Http),
            Arc::new(PublicDownload),
        ));
        let storage = Storage::open_async(&home, ctx.clone()).await.unwrap();
        let channel = crate::channel::open_chat_async(ctx.clone(), storage, false).await.unwrap();
        let repo = Repo::open_async(&work_root, 2).await.unwrap();
        let cfg = RuntimeConfig {
            data_dir: home.join("issues"),
            repos_dir: Some(repos_dir.clone()),
            ..RuntimeConfig::under(&home)
        };
        let (runtime, _) = crate::runtime::open_runtime_with_registry_async(ctx.clone(), None, Arc::new(Registry::new()), cfg)
            .await
            .unwrap();
        let game = crate::game::open_game_async(&home, ctx.clone(), repo).await;

        let mut issue = Issue::new("i1", 1, "Ship harvest", 10);
        issue.repo = Some("demo".into());
        issue.assignments.push(Assignment {
            id: "a1".into(),
            issue: "i1".into(),
            agent: "backend".into(),
            assigned_at: 10,
            ended_at: None,
            executions: vec![Execution::Worker {
                session: "w1".into(),
                started_at: 10,
            }],
        });
        ctx.service.issue.put(&issue).await.unwrap();

        let mut worker = Session::new(
            "w1",
            SessionController::IssueBoard,
            "worker-w1",
            "scripted",
            ExecutionPolicy::DirectCwd {
                repo: Some("demo".into()),
                permission_mode: SessionPermissionMode::Bypass,
            },
            10,
        );
        worker.profile = Some("backend".into());
        ctx.service.session.put(&worker, false).await.unwrap();

        spawn_skin_event_bridge(&ctx, &game, &runtime, &channel).await;
        let mut events = runtime.subscribe_events();
        assert!(game.plays_snapshot().contains_key("w1"));

        runtime
            .session_engine()
            .dismiss_with_close_async("w1", Some(SessionClose::Completed))
            .await
            .unwrap();

        let left = vibevalley_kit::task::timeout(Duration::from_secs(2), events.recv())
            .await
            .expect("timed out waiting for SessionLifecycleEvent::Left")
            .unwrap();
        assert!(
            matches!(
                left,
                SessionLifecycleEvent::Left {
                    ref id,
                    closed: Some(SessionClose::Completed),
                    ..
                } if id == "w1"
            ),
            "expected Completed, got {left:?}"
        );

        let deadline = tokio::time::Instant::now() + Duration::from_secs(2);
        while game.plays_snapshot().contains_key("w1") && tokio::time::Instant::now() < deadline {
            vibevalley_kit::task::sleep(Duration::from_millis(10)).await;
        }
        assert!(!game.plays_snapshot().contains_key("w1"));

        game.close_async().await;
        runtime.close_async().await;
        let _ = ctx.shutdown(Duration::from_secs(2)).await;
        ctx.service.close().await;
    }
}
