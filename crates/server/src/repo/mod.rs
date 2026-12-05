//! `repo.*` and `github.*`: the repositories under `<work root>/repos`,
//! created or cloned by name, their activity and languages, and whether `gh`
//! can open pull requests on them.

mod github;
mod local;
pub mod publish;
mod stats;

use std::path::Path;
use std::sync::Arc;

pub use github::{DEFAULT_GITHUB_API_BASE, GitHubApiError, GitHubRest, TokenSource, github_origin};
pub use local::{Repo, RepoFolder, good_name, repo_problem};
pub use publish::{Answer, HostRun, HostedRepo, NetFuture, Network, Publisher, check_repository, hosted_origin};
pub use stats::{activity_of, contributions_of, stack_of};

use crate::context::Context;
use crate::setting::Setting;

/// Server convenience extensions over [`Repo`].
pub trait RepoServerExt {
    fn open_with_setting(
        work_root: &Path,
        per_repo: usize,
        setting: Option<Arc<Setting>>,
    ) -> impl std::future::Future<Output = Result<Arc<Repo>, String>> + Send;
    fn probe_in_context(self: &Arc<Self>, ctx: &Context);
}

impl RepoServerExt for Repo {
    async fn open_with_setting(work_root: &Path, per_repo: usize, setting: Option<Arc<Setting>>) -> Result<Arc<Repo>, String> {
        let token_source = setting.map(|s| {
            let source: TokenSource = Arc::new(move || s.github_token());
            source
        });
        Repo::open_with_token_source(work_root, per_repo, token_source).await.map_err(|e| e.to_string())
    }

    fn probe_in_context(self: &Arc<Self>, ctx: &Context) {
        self.probe_in_background(&ctx.task);
    }
}

/// Builds a [`Publisher`] wired to live `Setting` GitHub credentials.
pub fn publisher_from_setting(setting: &Arc<Setting>) -> Publisher {
    let s = setting.clone();
    Publisher::default().with_github_token(Arc::new(move || s.github_token()))
}
