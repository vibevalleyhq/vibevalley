//! `repo list|create|mount|unmount` and `repo pr submit`.

use clap::Subcommand;
use vibevalley_protocol::{MountRepo, NewRepo, RepoHealthStatus, RepoSummary, RepoUnmountInput, SubmitBranch, ops};

use crate::client::{Client, Done};
use crate::output::{call_op, line, list_op_empty, mutate_msg, mutate_op, subcommand_group};

subcommand_group!(
    RepoCmd => RepoAction,
    RepoPrCmd => RepoPrAction,
);

#[derive(Debug, Subcommand)]
pub enum RepoAction {
    /// List registered repositories
    #[command(after_help = "Examples:\n  vibevalley repo list")]
    List,
    /// Create or clone a repository under the workspace root
    #[command(after_help = "Examples:\n  vibevalley repo create clock\n  vibevalley repo create web --github https://github.com/me/web")]
    Create {
        /// Repository name
        name: String,
        /// Optional GitHub repository URL to clone
        #[arg(long)]
        github: Option<String>,
    },
    /// Mount an existing local repository folder into the workspace
    #[command(after_help = "Examples:\n  vibevalley repo mount /path/to/project\n  vibevalley repo mount /path/to/folder --name demo --init-git")]
    Mount {
        /// Local directory path
        path: String,
        /// Optional repository name override
        #[arg(long)]
        name: Option<String>,
        /// Initialize a Git repository if the folder is not one yet
        #[arg(long)]
        init_git: bool,
    },
    /// Unmount an external local repository without deleting files on disk
    #[command(after_help = "Examples:\n  vibevalley repo unmount demo")]
    Unmount {
        /// Repository name to unmount
        id: String,
    },
    /// Pull request publishing commands
    Pr(RepoPrCmd),
}

#[derive(Debug, Subcommand)]
pub enum RepoPrAction {
    /// Push a branch and open a pull request
    #[command(
        after_help = "Examples:\n  vibevalley repo pr submit --cwd /path/to/repo --branch feat/topic --sha <sha> --base main --title <title> --body <body> --dry-run"
    )]
    Submit {
        /// Working tree directory
        #[arg(long)]
        cwd: String,
        /// Branch name to push
        #[arg(long)]
        branch: String,
        /// Expected HEAD commit SHA
        #[arg(long)]
        sha: String,
        /// Target base branch
        #[arg(long)]
        base: String,
        /// Pull request title
        #[arg(long)]
        title: String,
        /// Pull request body
        #[arg(long)]
        body: String,
    },
}

pub(super) fn health_status_str(status: RepoHealthStatus) -> &'static str {
    match status {
        RepoHealthStatus::OnTrack => "on_track",
        RepoHealthStatus::AtRisk => "at_risk",
        RepoHealthStatus::OffTrack => "off_track",
    }
}

fn repo_line(repo: &RepoSummary) -> String {
    let health = repo.health.as_ref().map_or("", |h| health_status_str(h.status));
    line(&[
        &repo.name,
        &repo.path,
        if repo.git { "git" } else { "" },
        if repo.pull_request.available { "pr" } else { "" },
        health,
    ])
}

pub async fn run(client: &Client, cmd: RepoCmd) -> Done {
    match cmd.action {
        RepoAction::List => list_op_empty::<ops::RepoList, _>(client, "", repo_line).await,
        RepoAction::Create { name, github } => mutate_op::<ops::RepoCreate>(client, "repo create", &NewRepo { name, github }, repo_line).await,
        RepoAction::Mount { path, name, init_git } => {
            let req = MountRepo {
                path,
                name,
                init_git: init_git.then_some(true),
            };
            mutate_op::<ops::RepoMount>(client, "repo mount", &req, repo_line).await
        }
        RepoAction::Unmount { id } => {
            let msg = format!("unmounted {id}");
            mutate_msg::<ops::RepoUnmount>(client, "repo unmount", &RepoUnmountInput { id }, msg).await
        }
        RepoAction::Pr(pr) => match pr.action {
            RepoPrAction::Submit {
                cwd,
                branch,
                sha,
                base,
                title,
                body,
            } => {
                let req = SubmitBranch {
                    cwd,
                    branch,
                    sha,
                    base,
                    title,
                    body,
                    dry_run: Some(client.dry_run),
                };
                call_op::<ops::RepoPrSubmit>(client, &req, |r| match &r.url {
                    Some(url) => format!("{url}\ncheck: {}", r.check.as_str()),
                    None => format!("preview: {} ({}) -> {}", r.branch, r.sha, r.base),
                })
                .await
            }
        },
    }
}
