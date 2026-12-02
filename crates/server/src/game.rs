//! Thin server-side [`FarmHost`] adapter wiring [`vibevalley_farm::Game`] to
//! [`Context`](crate::context::Context) and [`Repo`](crate::repo::Repo).

use std::path::Path;
use std::sync::Arc;

use vibevalley_core::SliceMask;
pub use vibevalley_farm::Game;
use vibevalley_farm::{FarmBoxFuture, FarmHost};
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{CommitCount, GameEffect, Issue, Millis, Progress, Repo as RepoContribution};

use crate::context::Context;
use crate::repo::Repo;

struct ServerFarmHost {
    ctx: Arc<Context>,
    repo: Arc<Repo>,
}

impl FarmHost for ServerFarmHost {
    fn now(&self) -> Millis {
        self.ctx.now()
    }

    fn task_group(&self) -> &TaskGroup {
        &self.ctx.task
    }

    fn commits_snapshot(&self) -> Option<CommitCount> {
        self.ctx.live.commits_snapshot()
    }

    fn set_commits(&self, commits: Option<CommitCount>) {
        self.ctx.live.set_commits(commits);
    }

    fn set_progress(&self, progress: Option<Progress>) {
        self.ctx.live.set_progress(progress);
    }

    fn push_farm_effects(&self, effects: Vec<GameEffect>) {
        self.ctx.live.push_farm_effects(effects);
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn count_repo_contributions(&self, git_emails: Vec<String>) -> FarmBoxFuture<'_, Vec<RepoContribution>> {
        Box::pin(async move { self.repo.contributions_async(git_emails).await })
    }

    fn all_issues(&self) -> FarmBoxFuture<'_, Vec<Issue>> {
        Box::pin(async move { self.ctx.service.issue.all().await.unwrap_or_default() })
    }

    fn issue_for_session(&self, session_id: String) -> FarmBoxFuture<'_, Option<Issue>> {
        Box::pin(async move { self.ctx.service.issue_for_session(&session_id).await.ok().flatten() })
    }
}

pub async fn open_game_async(home: &Path, ctx: Arc<Context>, repo: Arc<Repo>) -> Arc<Game> {
    Game::open_with_host_async(home, Arc::new(ServerFarmHost { ctx, repo })).await
}
