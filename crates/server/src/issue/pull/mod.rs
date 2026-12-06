//! Standalone Pull Requests domain module: branch publication (`repo.pr.submit`),
//! durable `pull` table via `ctx.service.pull`, remote state refresh, GitHub
//! CI/review polling, and `vv://github/...` snapshots.

mod card;
pub mod poll;
pub use crate::repo::publish;
mod service;
pub mod snapshot;

pub use crate::service::pull::{KnownPullEvent, PullRecord, UpsertPullInput};
pub use publish::{Answer, HostRun, HostedRepo, NetFuture, Network, Publisher, hosted_origin};
pub use service::{Pull, PullEnv};
pub use snapshot::{GitHubCheck, GitHubComment, GitHubPullSnapshot, GitHubReview, actions_job_of, checks_fingerprint, checks_verdict};

#[cfg(test)]
mod tests;
