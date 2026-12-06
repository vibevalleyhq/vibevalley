use std::num::NonZeroUsize;
use std::path::Path;
use std::sync::Arc;
use std::time::Duration;

use v_core::Kit;
use v_core::cache::ReadThrough;
use v_core::sync::CancellationToken;
use v_core::sync::Mutex;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ApiError, BizCode, BranchPublication, Caller, GitHubRef, Millis, PublishPlatform, PullRequest, PullRequestState, SubmitBranch};

use super::super::board::Board;
use super::publish::{self, HostRun, HostRunner, HostedRepo, Publisher, hosted_origin};
use super::snapshot::{self, GitHubPullSnapshot};
use crate::context::error::refused as refuse;
use crate::repo::Repo;
use crate::service::Service;
use crate::service::pull::{KnownPullEvent, PullRecord, UpsertPullInput};

pub(super) const DEFAULT_POLL_SECONDS: u64 = 180;
const CARD_CAPACITY: usize = 256;
/// Long enough that reopening an issue does not ask GitHub again, short enough that a merge shows soon.
const CARD_TTL: Duration = Duration::from_secs(60);

/// Narrow dependencies required by [`Pull`] (decoupled from fat `Context`).
#[derive(Clone)]
pub struct PullEnv {
    pub service: Arc<Service>,
    pub kit: Arc<Kit>,
}

impl PullEnv {
    pub fn new(service: Arc<Service>, kit: Arc<Kit>) -> Self {
        Self { service, kit }
    }

    pub fn now(&self) -> Millis {
        self.kit.clock.now_ms()
    }

    pub fn schedule(&self) -> v_core::schedule::Schedule {
        self.kit.schedule()
    }
}

/// Pull request tracking, publishing, and polling service.
pub struct Pull {
    pub(super) env: PullEnv,
    pub(crate) publisher: Arc<Publisher>,
    pub(crate) repos: Option<Arc<Repo>>,
    pub(crate) board: Option<Arc<Board>>,
    pub(crate) gh: HostRunner,
    pub(crate) glab: HostRunner,
    pub(crate) refresh_lock: tokio::sync::Mutex<()>,
    pub(crate) poll_lock: tokio::sync::Mutex<()>,
    pub(super) closed: std::sync::atomic::AtomicBool,
    pub(super) poller: Mutex<Option<(CancellationToken, tokio::task::JoinHandle<()>)>>,
    /// GitHub cards by URL (`issue.github.list`); only answers GitHub gave are kept.
    pub(super) cards: ReadThrough<String, GitHubRef, ()>,
}

impl Pull {
    /// Constructs a pull request tracking service backed by `env.service.pull`.
    pub async fn open(
        env: PullEnv,
        publisher: Arc<Publisher>,
        repos: Option<Arc<Repo>>,
        board: Option<Arc<Board>>,
        gh: Option<HostRun>,
        glab: Option<HostRun>,
    ) -> Result<Arc<Pull>, ApiError> {
        let clock = env.kit.clock.clone();
        Ok(Arc::new(Pull {
            publisher,
            repos,
            board,
            gh: gh.map_or(HostRunner::Cli("gh"), HostRunner::Custom),
            glab: glab.map_or(HostRunner::Cli("glab"), HostRunner::Custom),
            refresh_lock: tokio::sync::Mutex::new(()),
            poll_lock: tokio::sync::Mutex::new(()),
            closed: Default::default(),
            poller: Mutex::new(None),
            cards: ReadThrough::new(NonZeroUsize::new(CARD_CAPACITY).expect("non-zero"), CARD_TTL, clock),
            env,
        }))
    }

    pub async fn close(&self) {
        self.closed.store(true, std::sync::atomic::Ordering::Relaxed);
        let poller = self.poller.lock().take();
        if let Some((cancel, handle)) = poller {
            cancel.cancel();
            let _ = handle.await;
        }
    }

    pub async fn of_issue(&self, issue_id: &str) -> Result<Option<PullRequest>, ApiError> {
        Ok(self.env.service.pull.for_issue(issue_id).await?)
    }

    pub async fn find(&self, repo: &str, number: i64) -> Option<PullRecord> {
        self.env.service.pull.find(repo, number).await.ok().flatten()
    }

    pub async fn list(&self) -> Result<Vec<PullRecord>, ApiError> {
        Ok(self.env.service.pull.list().await?)
    }

    pub async fn open_pulls(&self) -> Vec<PullRecord> {
        self.env.service.pull.open().await.unwrap_or_default()
    }

    pub async fn upsert(&self, input: UpsertPullInput) -> Result<PullRecord, ApiError> {
        Ok(self.env.service.pull.upsert(input).await?)
    }

    pub async fn set_state(&self, id: &str, state: PullRequestState, at: i64) -> Result<PullRecord, ApiError> {
        Ok(self.env.service.pull.set_state(id, state, at).await?)
    }

    pub async fn observe_checks(&self, id: &str, fingerprint: &str, revision: i64, at: i64) -> Result<PullRecord, ApiError> {
        Ok(self.env.service.pull.observe_checks(id, fingerprint, revision, at).await?)
    }

    pub async fn known_events(&self, pull_id: &str) -> Result<Vec<KnownPullEvent>, ApiError> {
        Ok(self.env.service.pull.known_events(pull_id).await?)
    }

    pub async fn keep_event(&self, pull_id: &str, key: &str, bot_round_key: Option<&str>, bot_round: Option<i64>) -> Result<(), ApiError> {
        Ok(self.env.service.pull.keep_event(pull_id, key, bot_round_key, bot_round).await?)
    }

    async fn infer_farm_repo(&self, cwd: &str) -> Option<String> {
        let repos = self.repos.clone()?;
        repos.infer_name_for_dir(Path::new(cwd)).await
    }

    pub(crate) async fn hosted_repo_of(&self, name: &str, platform: Option<PublishPlatform>) -> Result<HostedRepo, ApiError> {
        if name.contains('/') {
            let chosen = platform.unwrap_or(PublishPlatform::Github);
            let host = match chosen {
                PublishPlatform::Github => "github.com",
                PublishPlatform::Gitlab => "gitlab.com",
            };
            return hosted_origin(&format!("https://{host}/{name}")).ok_or_else(|| refuse(BizCode::RepoRefused, t("server.repo.github.notGithub", &[])));
        }
        let repos = self
            .repos
            .clone()
            .ok_or_else(|| refuse(BizCode::RepoRefused, t("server.repo.github.notGithub", &[])))?;
        let origin = repos
            .origin_url(name)
            .await
            .ok_or_else(|| refuse(BizCode::RepoRefused, t("server.repo.github.notGithub", &[])))?;
        let hosted = hosted_origin(&origin).ok_or_else(|| refuse(BizCode::RepoRefused, t("server.repo.github.notGithub", &[])))?;
        if let Some(want) = platform
            && hosted.platform != want
        {
            return Err(refuse(BizCode::RepoRefused, t("server.repo.github.notGithub", &[])));
        }
        Ok(hosted)
    }

    pub(crate) async fn github_remote(&self, name: &str) -> Result<String, ApiError> {
        Ok(self.hosted_repo_of(name, Some(PublishPlatform::Github)).await?.name)
    }

    pub async fn pull_request_state(&self, repo: &str, number: i64, platform: Option<PublishPlatform>) -> Result<PullRequestState, ApiError> {
        let hosted = self.hosted_repo_of(repo, platform).await?;
        let runner = match hosted.platform {
            PublishPlatform::Github => &self.gh,
            PublishPlatform::Gitlab => &self.glab,
        };
        publish::remote_pull_state(&hosted, number, runner, self.publisher.github_rest()).await
    }

    /// Merges a pull/merge request remotely (`PUT /pulls/{n}/merge` or CLI) and settles any tracked record.
    pub async fn merge_pull(&self, repo: &str, number: i64, platform: Option<PublishPlatform>, method: Option<&str>) -> Result<PullRequestState, ApiError> {
        let hosted = self.hosted_repo_of(repo, platform).await?;
        self.publisher.merge_pull(&hosted, number, method).await?;
        let existing = match self.find(repo, number).await {
            Some(row) => Some(row),
            None => self.find(&hosted.name, number).await,
        };
        if let Some(row) = existing {
            if let Err(err) = self.set_state(&row.id, PullRequestState::Merged, self.env.now()).await {
                tracing::warn!(pull_id = %row.id, error = %err, "pull.merge failed to persist merged PR state");
            }
            if let (Some(board), Some(issue_id)) = (self.board.as_ref(), row.issue_id.as_deref())
                && let Err(err) = board.settle_pull(issue_id, PullRequestState::Merged).await
            {
                tracing::warn!(pull_id = %row.id, issue_id, error = %err, "pull.merge failed to settle linked issue");
            }
        }
        Ok(PullRequestState::Merged)
    }

    /// Publishes a branch via `Publisher::submit_async` and durably tracks non-dry-run
    /// pull/merge requests (both issue-linked and standalone `issue_id = None`).
    pub async fn publish(&self, req: &SubmitBranch, issue_id: Option<&str>) -> Result<BranchPublication, ApiError> {
        let out = self.publisher.submit(req).await?;
        if req.dry_run != Some(true)
            && out.pushed
            && let (Some(number), Some(url)) = (out.number, out.url.as_ref())
        {
            let tracked_repo = self.infer_farm_repo(&req.cwd).await.unwrap_or_else(|| out.repository.clone());
            self.upsert(UpsertPullInput {
                platform: out.platform,
                repo: tracked_repo,
                number,
                url: url.clone(),
                branch: out.branch.clone(),
                base: out.base.clone(),
                state: PullRequestState::Open,
                issue_id: issue_id.map(str::to_owned),
                at: self.env.now(),
            })
            .await?;
            if let (Some(board), Some(id)) = (self.board.as_ref(), issue_id) {
                board.refresh_issue(id).await;
            }
        }
        Ok(out)
    }

    /// Fetches a GitHub pull request snapshot (`checks`, `reviews`, `comments`).
    pub async fn snapshot(&self, repo: &str, number: i64) -> Result<GitHubPullSnapshot, ApiError> {
        let remote = self.github_remote(repo).await?;
        snapshot::fetch_snapshot(&self.gh, self.publisher.github_rest(), &remote, number).await
    }

    /// `repo.pr.submit`: domain router handler for submitting a branch as a PR/MR.
    pub(crate) async fn submit_pr(&self, caller: Caller, req: &SubmitBranch) -> Result<BranchPublication, ApiError> {
        if caller != Caller::User {
            return Err(refuse(BizCode::RepoRefused, t("server.repo.publish.userOnly", &[])));
        }
        let issue_id = if let Some(board) = &self.board {
            board.open_issue_for_branch(&req.cwd, &req.branch).await.map(|i| i.id)
        } else {
            None
        };
        self.publish(req, issue_id.as_deref()).await
    }
}
