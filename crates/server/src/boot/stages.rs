//! Cohesive bootstrap stage helpers invoked by [`crate::app::create_app`].

use std::sync::Arc;

use crate::agent::runtime::{Runtime, RuntimeConfig, SessionDriver, open_runtime_with_paused, repo_resolver};
use crate::agent::{AgentDriver, Memory, Profile};
use crate::boot::{TestOverrides, seed_starter_issues_on_boot};
use crate::config::{Config, StartError, failed};
use crate::context::Context;
use crate::issue::{Board, Pull};
use crate::provider::Provider;
use crate::repo::{Repo, RepoServerExt as _};
use crate::setting::{Setting, SettingConfig};
use crate::storage::{Storage, StorageConfig};

pub(crate) struct Foundation {
    pub setting: Arc<Setting>,
    pub provider: Arc<Provider>,
    pub storage: Arc<Storage>,
}

pub(crate) struct BoardStack {
    pub repo: Arc<Repo>,
    pub runtime: Arc<Runtime>,
    pub board: Arc<Board>,
    pub pull: Arc<Pull>,
}

pub(crate) async fn open_foundation(ctx: &Arc<Context>, config: &Config, storage_config: &StorageConfig) -> Result<Foundation, StartError> {
    let setting = Setting::open(SettingConfig {
        home: config.home.clone(),
        work_root: config.work_root.clone(),
        version: config.version.clone(),
        deepseek_api_key: config.deepseek_api_key.clone(),
        github_token: config.github_token.clone(),
        storage_backend: Some(storage_config.kind().to_string()),
    })
    .await;
    let provider = Arc::new(Provider::new(setting.clone(), ctx.http.clone(), ctx.clock.clone()));
    let storage = Storage::open_with(
        &config.home,
        crate::storage::StorageEnv::new(ctx.service.clone(), ctx.clock.clone(), ctx.task.clone(), ctx.supervisor.clone()),
        crate::storage::StorageOpenOptions {
            config: Some(storage_config.clone()),
            ..Default::default()
        },
    )
    .await
    .map_err(|e| failed("the storage")(&e.message))?;
    Ok(Foundation { setting, provider, storage })
}

pub(crate) async fn open_board_stack(
    ctx: &Arc<Context>,
    config: &Config,
    overrides: &mut TestOverrides,
    setting: &Arc<Setting>,
    storage: &Arc<Storage>,
    profile: &Arc<Profile>,
    memory: &Arc<Memory>,
) -> Result<BoardStack, StartError> {
    let repo = Box::pin(Repo::open_with_setting(
        &config.work_root,
        RuntimeConfig::under(&config.home).per_repo,
        Some(setting.clone()),
    ))
    .await
    .map_err(|e| failed("the repos")(&e))?;
    if config.probe_runtimes {
        repo.probe_in_context(ctx);
    }
    let board_config = RuntimeConfig {
        data_dir: config.home.join("issues"),
        repos_dir: Some(config.work_root.join("repos")),
        repo: Some(repo_resolver(repo.clone())),
        ..RuntimeConfig::under(&config.home)
    };

    let drivers: Arc<dyn SessionDriver> = Arc::new(AgentDriver::new(profile.clone(), Some(memory.clone())));
    let paused_issues = Board::paused_issue_ids(&ctx.service).await.map_err(|e| failed("the board")(&e))?;
    let (runtime, opened) = Box::pin(open_runtime_with_paused(
        ctx.clone(),
        Some(storage.clone()),
        drivers,
        board_config,
        &paused_issues,
    ))
    .await
    .map_err(|e| failed("the runtime")(&e))?;
    let board = Box::pin(crate::orchestration::open_runtime_board(
        ctx.clone(),
        runtime.clone(),
        opened,
        Some(repo.clone()),
        Some(storage.clone()),
    ))
    .await
    .map_err(|e| failed("the board")(&e))?;
    seed_starter_issues_on_boot(config, overrides, setting, &board).await;
    let publisher = overrides
        .publisher
        .take()
        .unwrap_or_else(|| Arc::new(crate::repo::publisher_from_setting(setting)));
    let pull = Box::pin(Pull::open(
        crate::issue::pull::PullEnv::new(ctx.service.clone(), ctx.kit.clone()),
        publisher,
        Some(repo.clone()),
        Some(board.clone()),
        None,
        None,
    ))
    .await
    .map_err(|e| failed("the pulls")(&e.message))?;
    pull.start_poller(config.poll_pulls);
    Ok(BoardStack { repo, runtime, board, pull })
}
