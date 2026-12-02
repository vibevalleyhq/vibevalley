//! Shallow composition root (`create_app`, `App`) assembling the
//! server bottom-up from [`Context`] + [`Service`], deep domain capability modules,
//! and the L4 [`Orchestration`] workflow layer.

use std::sync::Arc;
use std::sync::atomic::AtomicUsize;
use std::time::Duration;

use vibevalley_kit::app::ServiceStatus;

use crate::agent::{Agent, AgentAssemblyParts, AgentDriver, PendingExecution};
pub use crate::boot::{Overrides, TestOverrides};
use crate::boot::{
    apply_env_overrides, build_runtimes, open_context, register_session_reported_outbox, seat_orchestrators_and_watch, seed_starter_issues_on_boot,
    spawn_skin_event_bridge,
};
use crate::channel::{Chat, open_chat_async};
use crate::config::failed;
pub use crate::config::{Config, StartError, StartErrorKind};
use crate::connector::Connector;
use crate::context::{Context, install_tls};
use crate::cron::{Scheduler as CronScheduler, open_scheduler_async};
use crate::debug::DebugKit;
use crate::debug_sources::build_debug_kit;
use crate::game::Game;
use crate::gateway::api::{GatewayMeta, GatewayPorts, Server};
use crate::gateway::remote::Remote;
use crate::issue::{Board, Pull};
use crate::machine::{Machine, machine_bus, open_machine};
use crate::note::Manager as NoteManager;
use crate::orchestration::{IssueChat, Orchestration, OrchestrationParts, SessionChat};
use crate::projection::finish_boot_and_start_feeds;
use crate::provider::Provider;
use crate::repo::{Repo, RepoServerExt as _};
use crate::router::{AppCore, Router};
use crate::runtime::{Runtime, RuntimeConfig, SessionDriver, open_runtime_with_paused_async, repo_resolver};
use crate::service::Service;
use crate::setting::{Setting, SettingConfig};
use crate::storage::{Storage, StorageConfig};
use crate::voice::{Parts as VoiceParts, Voice};

/// White-box test view over [`App`] internals for `crates/server/tests/*`.
#[doc(hidden)]
pub struct TestInternals<'a> {
    pub ctx: &'a Arc<Context>,
    pub service: &'a Arc<Service>,
    pub registry: &'a Arc<vibevalley_oar::Registry>,
    pub setting: &'a Arc<Setting>,
    pub provider: &'a Arc<Provider>,
    pub storage: &'a Arc<Storage>,
    pub repo: &'a Arc<Repo>,
    pub runtime: &'a Arc<Runtime>,
    pub board: &'a Arc<Board>,
    pub pull: &'a Arc<Pull>,
    pub issue_chat: &'a Arc<IssueChat>,
    pub session_chat: &'a Arc<SessionChat>,
    pub agent: &'a Arc<Agent>,
    pub note: &'a Arc<NoteManager>,
    pub channel: &'a Arc<Chat>,
    pub connector: &'a Arc<Connector>,
    pub cron: &'a Arc<CronScheduler>,
    pub voice: &'a Arc<Voice>,
    pub orchestration: &'a Arc<Orchestration>,
    pub machine: &'a Arc<Machine>,
    pub remote: &'a Arc<Remote>,
    pub debug: &'a Arc<DebugKit>,
    pub game: &'a Arc<Game>,
}

const SUPERVISOR_SHUTDOWN_GRACE: Duration = Duration::from_secs(5);

/// Assembled server handle returned by [`create_app`].
pub struct App {
    router: Arc<Router>,
    home_lock: vibevalley_kit::sync::Mutex<Option<crate::home::HomeLock>>,
}

impl App {
    pub fn server(&self) -> Arc<dyn Server> {
        self.router.clone()
    }
    pub fn router(&self) -> &Arc<Router> {
        &self.router
    }
    pub fn ctx(&self) -> &Arc<Context> {
        &self.router.core.ctx
    }
    pub fn set_mcp_url(&self, url: impl Into<String>) {
        self.router.core.runtime.set_mcp_url(url.into());
    }
    pub fn on_system_wake(&self) {
        self.router.core.ctx.task.notify_wake();
    }
    /// Names of all currently running [`vibevalley_kit::app::ManagedService`]s in registration order.
    pub fn running_services(&self) -> Vec<&'static str> {
        self.router.core.ctx.running_services()
    }
    /// Point-in-time lifecycle snapshots for all registered supervised services.
    pub fn service_statuses(&self) -> Vec<ServiceStatus> {
        self.router.core.ctx.service_statuses()
    }

    #[doc(hidden)]
    pub fn test_internals(&self) -> TestInternals<'_> {
        let c = &self.router.core;
        TestInternals {
            ctx: &c.ctx,
            service: &c.ctx.service,
            registry: &c.registry,
            setting: &c.setting,
            provider: &c.provider,
            storage: &c.storage,
            repo: &c.repo,
            runtime: &c.runtime,
            board: &c.board,
            pull: &c.pull,
            issue_chat: &c.orchestration.issue_chat,
            session_chat: &c.orchestration.session_chat,
            agent: &c.agent,
            note: &c.note,
            channel: &c.channel,
            connector: &c.connector,
            cron: &c.cron,
            voice: &c.voice,
            orchestration: &c.orchestration,
            machine: &c.machine,
            remote: &self.router.remote,
            debug: &c.debug,
            game: &c.game,
        }
    }

    /// Cooperatively shuts down supervised background services, every module concurrently,
    /// drains all tracked [`TaskGroup`] tasks, flushes trajectories, and closes the database pools.
    pub async fn close(&self) {
        self.router.close_subscriptions();
        self.router.remote.close_async().await;
        let report = self.router.core.ctx.supervisor.shutdown(SUPERVISOR_SHUTDOWN_GRACE).await;
        if !report.is_clean() {
            tracing::warn!(
                drained = ?report.drained,
                timed_out = ?report.timed_out,
                "app.close supervised services timed out during shutdown"
            );
        }
        self.router.core.close_all_async().await;
        *self.home_lock.lock() = None;
    }
}

/// Opens and starts the full server asynchronously, reading optional
/// `VIBEVALLEY_STORAGE_URL` (defaulting to local filesystem at `config.home`).
pub async fn create_app(config: Config) -> Result<App, StartError> {
    create_app_with_overrides(config, TestOverrides::default()).await
}

/// Opens and starts the full server asynchronously with domain [`TestOverrides`].
pub async fn create_app_with_overrides(config: Config, overrides: TestOverrides) -> Result<App, StartError> {
    let storage_config = StorageConfig::from_env(&config.home).map_err(|e| failed("the storage")(&e))?;
    Box::pin(create_app_inner(config, storage_config, overrides)).await
}

/// Opens and starts the full server asynchronously with an explicit [`StorageConfig`].
pub async fn create_app_with_storage(config: Config, storage_config: StorageConfig) -> Result<App, StartError> {
    Box::pin(create_app_inner(config, storage_config, TestOverrides::default())).await
}

async fn create_app_inner(mut config: Config, storage_config: StorageConfig, mut overrides: TestOverrides) -> Result<App, StartError> {
    let boot_started = std::time::Instant::now();
    install_tls();
    apply_env_overrides(&mut config, &mut overrides);
    let home_lock = crate::home::acquire_lock(&config.home).map_err(StartError::from_home_lock)?;
    let ctx = open_context(&config, &overrides).await?;
    crate::reconcile::run_startup_reconciliation_async(&ctx).await?;
    let active_subscriptions = Arc::new(AtomicUsize::new(0));

    let setting = Setting::open_async(SettingConfig {
        home: config.home.clone(),
        work_root: config.work_root.clone(),
        version: config.version.clone(),
        deepseek_api_key: config.deepseek_api_key.clone(),
        github_token: config.github_token.clone(),
        storage_backend: Some(storage_config.kind().to_string()),
    })
    .await;
    let provider = Arc::new(Provider::new(setting.clone(), ctx.http.clone(), ctx.clock.clone()));
    let storage = Storage::open_with_config_async(&config.home, &storage_config, ctx.clone())
        .await
        .map_err(|e| failed("the storage")(&e.message))?;

    let durable_store = ctx.service.durable().await.map_err(|e| failed("durable execution")(&e))?;
    let pending_execution = PendingExecution::prepare(durable_store, config.tool_permissions.clone());
    let shared_execution = pending_execution.shared();
    let registry = overrides
        .registry
        .clone()
        .unwrap_or_else(|| Arc::new(build_runtimes(&setting, &config.home, shared_execution, overrides.model_client.clone())));
    let machine = open_machine(ctx.clone(), registry.clone(), storage.clone(), config.version.clone());
    let profile = Box::pin(crate::agent::profile::open_profile_with_machines_async(
        ctx.clone(),
        &config.home,
        &config.starters,
        registry.clone(),
        machine.registry().clone(),
        config.probe_runtimes,
    ))
    .await
    .map_err(|e| failed("the profiles")(&e))?;
    let remote = Box::pin(Remote::open(ctx.clone(), setting.clone(), config.version.clone()))
        .await
        .map_err(|e| failed("remote access")(&e.message))?;

    let memory = crate::agent::memory::open_memory(ctx.clone(), profile.clone());
    crate::agent::memory::register_memory_outbox(&ctx, &memory);

    let channel = Box::pin(open_chat_async(ctx.clone(), storage.clone(), config.link_previews))
        .await
        .map_err(|e| failed("the chat")(&e.message))?;
    Box::pin(seat_orchestrators_and_watch(&ctx, &profile, &channel)).await;

    let note = Box::pin(NoteManager::open_async(ctx.clone(), setting.clone(), storage.clone()))
        .await
        .map_err(|e| failed("notes")(&e.message))?;

    let repo = Box::pin(Repo::open_with_setting_async(
        &config.work_root,
        RuntimeConfig::under(&config.home).per_repo,
        Some(setting.clone()),
    ))
    .await
    .map_err(|e| failed("the repos")(&e))?;
    if config.probe_runtimes {
        repo.probe_in_context(&ctx);
    }
    let board_config = RuntimeConfig {
        data_dir: config.home.join("issues"),
        repos_dir: Some(config.work_root.join("repos")),
        repo: Some(repo_resolver(repo.clone())),
        ..RuntimeConfig::under(&config.home)
    };

    let drivers: Arc<dyn SessionDriver> = Arc::new(AgentDriver::new(profile.clone(), Some(memory.clone())));
    let paused_issues = Board::paused_issue_ids_async(&ctx).await.map_err(|e| failed("the board")(&e))?;
    let (runtime, opened) = Box::pin(open_runtime_with_paused_async(
        ctx.clone(),
        Some(storage.clone()),
        drivers,
        board_config,
        &paused_issues,
    ))
    .await
    .map_err(|e| failed("the runtime")(&e))?;
    let board = Box::pin(Board::with_storage(
        ctx.clone(),
        runtime.clone(),
        opened,
        Some(repo.clone()),
        Some(storage.clone()),
    ))
    .await
    .map_err(|e| failed("the board")(&e))?;
    seed_starter_issues_on_boot(&config, &overrides, &setting, &board).await;
    let publisher = overrides.publisher.unwrap_or_else(|| Arc::new(crate::repo::publisher_from_setting(&setting)));
    let pull = Box::pin(Pull::open_async(ctx.clone(), publisher, Some(repo.clone()), Some(board.clone()), None, None))
        .await
        .map_err(|e| failed("the pulls")(&e.message))?;
    pull.start_poller(config.poll_pulls);

    let cron = open_scheduler_async(ctx.clone()).await.map_err(|e| failed("the crons")(&e.message))?;
    let voice = Voice::open(VoiceParts {
        ctx: ctx.clone(),
        setting: setting.clone(),
        realtime: overrides.voice_realtime,
        transcriber: overrides.voice_transcriber,
    });

    let agent = Box::pin(Agent::assemble_async(AgentAssemblyParts {
        ctx: ctx.clone(),
        setting: setting.clone(),
        profile: profile.clone(),
        memory,
        channel: channel.clone(),
        board: board.clone(),
        runtime: runtime.clone(),
        repo: repo.clone(),
        pull: pull.clone(),
        cron: cron.clone(),
        note: note.clone(),
        storage: storage.clone(),
        pending_execution,
        permissions: config.tool_permissions.clone(),
        home: config.home.clone(),
        version: config.version.clone(),
        model_client: overrides.model_client.clone(),
    }))
    .await
    .map_err(|(what, e)| failed(what)(&e))?;

    let (orchestration, connector) = Box::pin(Orchestration::start_async(OrchestrationParts {
        ctx: ctx.clone(),
        setting: setting.clone(),
        channel: channel.clone(),
        board: board.clone(),
        runtime: runtime.clone(),
        cron: cron.clone(),
        pull: pull.clone(),
        note: note.clone(),
        voice: voice.clone(),
        profile,
        orchestrator: agent.orchestrator.clone(),
        orchestrator_listens: config.orchestrator_listens,
        tick_crons: config.tick_crons,
        connector_options: overrides.connector.unwrap_or_default(),
        connector_notify: overrides.connector_notify.unwrap_or_default(),
    }))
    .await
    .map_err(|e| failed("the connectors")(&e.message))?;

    let game = crate::game::open_game_async(&config.home, ctx.clone(), repo.clone()).await;
    game.count_commits(config.git_emails.clone());
    spawn_skin_event_bridge(&ctx, &game, &runtime, &channel).await;
    register_session_reported_outbox(
        &ctx,
        &orchestration.issue_chat,
        &orchestration.session_chat,
        &agent,
        &game,
        &runtime,
        &orchestration.connector,
    );

    let debug = build_debug_kit(
        &ctx,
        &runtime,
        &board,
        &agent,
        &repo,
        &note,
        &channel,
        &cron,
        &setting,
        config.host_debug.clone(),
        config.home.clone(),
        config.work_root.clone(),
        config.version.clone(),
        config.debug_enabled,
        active_subscriptions.clone(),
        boot_started,
    );

    let ports = GatewayPorts {
        mcp: Some(agent.mcp.clone()),
        remote: Some(remote.clone()),
        machine: Some(machine_bus(&machine)),
        media_input: Some(storage.clone()),
        voice: Some(orchestration.voice.clone()),
        speech: Some(note.speech_streams()),
        clock: Some(ctx.clock.clone()),
    };
    let core = Arc::new(AppCore {
        ctx,
        registry,
        version: config.version,
        setting,
        provider,
        storage,
        repo,
        runtime,
        board,
        pull,
        agent,
        note,
        channel,
        connector,
        cron,
        voice,
        orchestration,
        machine,
        debug,
        game,
    });
    let observer = overrides.invoke_observer.or_else(|| config.debug_enabled.then(|| core.debug.collector() as _));
    let fault_gate = config.debug_enabled.then(|| core.debug.collector() as _);
    let gw = GatewayMeta::new(ports, observer, fault_gate, config.host_debug, active_subscriptions);
    core.register_lifecycle();
    let router = Router::new(core.clone(), remote.clone(), gw);

    core.ctx.supervisor.register(core.ctx.outbox.managed_service());
    core.ctx.supervisor.start_all().await.map_err(|e| failed("background services")(&e))?;

    finish_boot_and_start_feeds(&core.ctx, &core.board, &core.channel, &core.cron, &core.note, &core.game, &core.repo);
    core.ctx.feed.flush().await;
    if let Err(e) = core.board.refresh_queue_async().await {
        let _ = core.ctx.supervisor.shutdown(SUPERVISOR_SHUTDOWN_GRACE).await;
        return Err(failed("the queue")(&e));
    }
    remote.restore_if_enabled_async(router.clone()).await;

    Ok(App {
        router,
        home_lock: vibevalley_kit::sync::Mutex::new(Some(home_lock)),
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn test_app_inputs(dir: &std::path::Path) -> (Config, TestOverrides) {
        let mut registry = vibevalley_oar::Registry::new();
        registry.register(Arc::new(vibevalley_oar::scripted::ScriptedRuntime::demo()));
        let cfg = Config {
            tick_crons: true,
            ..Config::for_test(dir)
        };
        (cfg, TestOverrides::new().with_registry(Arc::new(registry)))
    }

    #[test]
    fn second_instance_on_same_home_fails_with_already_running() {
        let dir = tempfile::tempdir().unwrap();

        let (cfg, ov) = test_app_inputs(dir.path());
        let first = vibevalley_kit::rt::block_on(create_app_with_overrides(cfg, ov)).unwrap();
        let (cfg, ov) = test_app_inputs(dir.path());
        let err = match vibevalley_kit::rt::block_on(create_app_with_overrides(cfg, ov)) {
            Ok(_) => panic!("second instance on same home must fail"),
            Err(err) => err,
        };
        assert_eq!(err.kind, StartErrorKind::AlreadyRunning);

        vibevalley_kit::rt::block_on(first.close());
        let (cfg, ov) = test_app_inputs(dir.path());
        let second = vibevalley_kit::rt::block_on(create_app_with_overrides(cfg, ov)).expect("lock released after close");
        vibevalley_kit::rt::block_on(second.close());
    }

    #[test]
    fn reopen_reaps_surviving_orphan_process_group() {
        let dir = tempfile::tempdir().unwrap();

        let (cfg, ov) = test_app_inputs(dir.path());
        let first = vibevalley_kit::rt::block_on(create_app_with_overrides(cfg, ov)).unwrap();
        let run_id = vibevalley_kit::rt::block_on(first.test_internals().runtime.session_engine().begin_run_async(
            "orphan-session",
            vibevalley_protocol::RunTrigger {
                kind: vibevalley_protocol::RunTriggerKind::Runtime,
                message: None,
                channel: None,
                cron: None,
                missed: None,
            },
        ))
        .unwrap();

        // Spawn an isolated process group held outside `first` to simulate a crash where
        // `LineChild::drop` never ran, and register its pgid in `session_run`.
        let mut cmd = tokio::process::Command::new("sleep");
        cmd.arg("60");
        let mut orphan = {
            let _enter = vibevalley_kit::rt::handle().enter();
            vibevalley_oar::spawn_in_process_group(&mut cmd).expect("spawn orphan sleep")
        };
        let pgid = orphan.id().expect("orphan pid");
        vibevalley_kit::rt::block_on(first.test_internals().service.session.set_run_pgid(&run_id, Some(pgid))).unwrap();
        vibevalley_kit::rt::block_on(first.close());

        // Rebooting the server must reap the surviving process group before session reconciliation.
        let (cfg, ov) = test_app_inputs(dir.path());
        let second = vibevalley_kit::rt::block_on(create_app_with_overrides(cfg, ov)).unwrap();
        let status = vibevalley_kit::rt::block_on(async { vibevalley_kit::task::timeout(std::time::Duration::from_secs(3), orphan.wait()).await })
            .expect("orphan process group must be terminated on boot")
            .expect("wait on orphan");
        assert!(!status.success(), "orphan should exit via signal, got {status}");

        let remaining = vibevalley_kit::rt::block_on(second.test_internals().service.session.active_run_pgids()).unwrap();
        assert!(remaining.is_empty(), "pgid must be cleared after boot reap: {remaining:?}");
        vibevalley_kit::rt::block_on(second.close());
    }

    #[test]
    fn bundle_export_works_in_normal_mode_and_includes_metrics_logs_crashes_and_oar_wire() {
        let dir = tempfile::tempdir().unwrap();
        let (mut cfg, ov) = test_app_inputs(dir.path());
        cfg.debug_enabled = false;
        let app = vibevalley_kit::rt::block_on(create_app_with_overrides(cfg, ov)).unwrap();

        vibevalley_kit::trace::write_crash_report(
            dir.path(),
            "vibevalley-server",
            "0.1.0",
            "main",
            "test:1:1",
            "boom sk-fake-bundle-secret-1234",
            "bt",
        )
        .unwrap();

        let res = vibevalley_kit::rt::block_on(
            app.router()
                .invoke_as_async::<vibevalley_protocol::ops::DebugBundleExport>(vibevalley_protocol::Caller::User, ()),
        )
        .expect("diagnostic bundle export must work even when debug_enabled=false");

        for expected in ["metrics.json", "settings.json", "logs.json", "crashes.json", "oar-wire.json"] {
            assert!(
                res.files.iter().any(|f| f == expected),
                "expected {expected} in diagnostic bundle files: {:?}",
                res.files
            );
        }
        assert!(std::path::Path::new(&res.path).is_file());
        vibevalley_kit::rt::block_on(app.close());
    }

    #[test]
    fn server_and_mac_main_install_panic_hook() {
        let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).parent().unwrap().parent().unwrap();
        for rel in ["crates/server/src/main.rs", "apps/mac/src/main.rs"] {
            let src = std::fs::read_to_string(root.join(rel)).unwrap_or_else(|e| panic!("read {rel}: {e}"));
            assert!(src.contains("install_panic_hook"), "{rel} must call vibevalley_kit::trace::install_panic_hook");
        }
    }

    #[test]
    fn supervised_background_services_start_in_order_and_drain_cleanly_on_close() {
        let dir = tempfile::tempdir().unwrap();
        let (cfg, ov) = test_app_inputs(dir.path());
        let app = vibevalley_kit::rt::block_on(create_app_with_overrides(cfg, ov)).unwrap();

        let running = app.running_services();
        for expected in [
            "storage.retention",
            "orchestration.issue_dispatch",
            "orchestration.delivery",
            "connector.prune_history",
            "connector.board_events",
            "orchestration.cron",
            "outbox.dispatch",
        ] {
            assert!(
                running.contains(&expected),
                "expected managed service `{expected}` to be running, got: {running:?}"
            );
        }

        vibevalley_kit::rt::block_on(app.close());

        assert!(app.running_services().is_empty(), "all supervised services must stop after App::close");
        for status in app.service_statuses() {
            assert_eq!(
                status.state,
                vibevalley_kit::app::ServiceState::Stopped,
                "service `{}` did not reach Stopped state: {status:?}",
                status.name
            );
            assert!(status.started_at_ms.is_some());
            assert!(status.stopped_at_ms.is_some());
        }
    }
}
