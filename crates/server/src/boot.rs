//! Bootstrap wiring helpers invoked by [`crate::app::create_app`]: runtime
//! registry assembly, outbox registration, and cross-domain event bridges.

mod overrides;
mod skin_bridge;
mod stages;

use std::sync::{Arc, OnceLock};

use vibevalley_agent::{ModelClient, RoutedModelClient, harness::SharedExecution, runtime::VibeValleyRuntime};
use vibevalley_oar::Registry;
use vibevalley_protocol::ProviderScene;

pub(crate) use overrides::apply_env_overrides;
pub use overrides::{Overrides, TestOverrides};
pub(crate) use skin_bridge::spawn_skin_event_bridge;
pub(crate) use stages::{BoardStack, Foundation, open_board_stack, open_foundation};

use crate::agent::{Agent, Profile};
use crate::channel::Chat;
use crate::config::{Config, StartError, failed};
use crate::context::{Context, Fetch, Http, LiveState, Outbox, PublicDownload, StateFeed, TaskGroup};
use crate::game::Game;
use crate::issue::Board;
use crate::orchestration::{ConnectorWorkflow, IssueChat, SessionChat};
use crate::runtime::{OUTBOX_SESSION_REPORTED, OutboxSessionReported, Runtime};
use crate::service::Service;
use crate::setting::Setting;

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
