use std::path::{Path, PathBuf};

use vibevalley_protocol::{ApiError, Attachment, BizCode, DeliveryReceipt, Issue, Run, Session};

use super::super::store::{BoardError, Result};
use super::Board;

impl Board {
    /// Normalizes an optional advisory repository hint to a registered repo name when matched,
    /// without requiring the path to be a local Git repository.
    pub(in crate::issue) async fn normalize_repo_hint_async(&self, raw: &str) -> String {
        let trimmed = raw.trim();
        if trimmed.is_empty() {
            return String::new();
        }
        if let Some(repos) = &self.repos {
            if let Some(name) = repos.infer_name_for_dir_async(Path::new(trimmed)).await {
                return name;
            }
            if repos.resolve_dir_async(trimmed).await.is_some() {
                return trimmed.to_string();
            }
        }
        trimmed.to_string()
    }

    /// Resolves an optional working directory for an issue session.
    /// Returns `None` for directoryless sessions (no repo hint, remote machine, or non-local path).
    pub(in crate::issue) async fn resolve_issue_cwd_async(&self, issue: &Issue, drive_is_local: bool) -> Option<PathBuf> {
        if !drive_is_local {
            return None;
        }
        let hint = issue.repo.as_deref().map(str::trim).filter(|r| !r.is_empty())?;
        if let Some(repos) = &self.repos
            && let Some(dir) = repos.resolve_dir_async(hint).await
        {
            return Some(dir);
        }
        let path = PathBuf::from(hint);
        if path.is_dir() {
            return Some(path);
        }
        let under_repos = self.config().repos_dir.as_ref()?.join(hint);
        under_repos.is_dir().then_some(under_repos)
    }

    pub(in crate::issue) async fn resolve_attachments_async(&self, ids: &[String]) -> Result<Vec<Attachment>> {
        if ids.is_empty() {
            return Ok(Vec::new());
        }
        if let Some(storage) = &self.storage {
            return storage.of_async(ids).await.map_err(BoardError::Api);
        }
        let map = self.ctx.service.storage.find_attachments_map(ids).await?;
        let mut out = Vec::with_capacity(ids.len());
        for id in ids {
            if out.iter().any(|a: &Attachment| &a.id == id) {
                continue;
            }
            let att = map.get(id).cloned().ok_or_else(|| {
                BoardError::Api(ApiError::new(
                    BizCode::NotFound,
                    vibevalley_i18n::t("server.attachment.noAttachment", &[("id", id.clone().into())]),
                ))
            })?;
            out.push(att);
        }
        Ok(out)
    }

    pub async fn issues_async(&self) -> Result<Vec<Issue>> {
        self.state.issues_async().await
    }

    pub async fn raw_issues_async(&self) -> Result<Vec<Issue>> {
        self.state.raw_issues_async().await
    }

    pub async fn raw_issues_for_board_async(&self, include_ids: &[String]) -> Result<Vec<Issue>> {
        self.state.raw_issues_for_board_async(include_ids).await
    }

    pub async fn projection_snapshot_async(&self) -> Result<(Vec<Session>, Vec<Issue>)> {
        self.state.projection_snapshot_async().await
    }

    pub async fn sessions_async(&self) -> Result<Vec<Session>> {
        self.state.sessions_async().await
    }

    /// By id, number or `#number`.
    pub async fn issue_async(&self, reference: &str) -> Result<Option<Issue>> {
        self.state.issue_async(reference).await
    }

    pub async fn session_async(&self, id: &str) -> Option<Session> {
        self.state.session_async(id).await.ok().flatten()
    }

    /// A session that left the board, as it was when it did.
    pub async fn past_session_async(&self, id: &str) -> Option<Session> {
        self.state.past_session_async(id).await
    }

    /// The issue's runs, oldest first.
    pub async fn runs_async(&self, issue: &str) -> Result<Vec<Run>> {
        let Some(item) = self.issue_async(issue).await? else {
            return Ok(Vec::new());
        };
        let mut sids: Vec<String> = item.executions().map(|e| e.session().to_owned()).collect();
        if let Some(r) = &item.refining
            && !sids.contains(&r.session)
        {
            sids.push(r.session.clone());
        }
        if let Ok(extra_sids) = self.ctx.service.link.helper_session_ids_for_issues(std::slice::from_ref(&item.id)).await {
            for target_id in extra_sids {
                if !sids.contains(&target_id) {
                    sids.push(target_id);
                }
            }
        }
        Ok(self.ctx.service.session.runs_for_sessions(&sids).await?)
    }

    pub(in crate::issue) async fn stored_async(&self, reference: &str) -> Result<Issue> {
        self.issue_async(reference).await?.ok_or_else(|| BoardError::NoIssue(reference.to_string()))
    }

    /// The issue's newest session, while it is on the board.
    pub(in crate::issue) async fn on_board_async(&self, issue: &Issue) -> Option<Session> {
        let id = issue.latest_session_id()?;
        self.session_async(id).await
    }

    /// Marks slices dirty so derived issue projections refresh.
    pub async fn refresh_issue_async(&self, id: &str) {
        self.state.refresh_issue_async(id).await;
    }

    /// Finds an open issue whose active session `cwd`, `delivery_receipt` branch, or
    /// conventional `vibevalley/issue-<n>` branch matches a published branch in `cwd`.
    pub async fn open_issue_for_branch_async(&self, cwd: &str, branch: &str) -> Option<Issue> {
        let cwd_canon = tokio::fs::canonicalize(cwd).await.ok();
        let inferred_repo = match &self.repos {
            Some(repos) => repos.infer_name_for_dir_async(Path::new(cwd)).await,
            None => None,
        };
        let issues = self.issues_async().await.ok()?;
        let sessions = self.sessions_async().await.ok()?;
        for issue in issues {
            if issue.status.is_closed() {
                continue;
            }
            let session = issue.latest_session_id().and_then(|id| sessions.iter().find(|s| s.id == *id));
            let receipt_branch = match issue.delivery_receipt.as_ref() {
                Some(DeliveryReceipt::PullRequest { branch: Some(b), .. }) | Some(DeliveryReceipt::Commit { branch: Some(b), .. }) => Some(b.as_str()),
                _ => None,
            };
            let conventional_branch = format!("vibevalley/issue-{}", issue.number);
            let branch_matches = receipt_branch == Some(branch) || conventional_branch == branch;
            if let Some(wt) = session.and_then(|s| s.cwd.as_deref()) {
                let wt_canon = tokio::fs::canonicalize(wt).await.ok();
                if (wt == cwd || (wt_canon.is_some() && wt_canon == cwd_canon)) && branch_matches {
                    return Some(issue);
                }
            }
            if !branch_matches {
                continue;
            }
            if let (Some(repo), Some(inferred)) = (&issue.repo, &inferred_repo)
                && repo == inferred
            {
                return Some(issue);
            }
            if let Some(repo) = &issue.repo
                && let Some(repos) = &self.repos
                && let Some(dir) = repos.resolve_dir_async(repo).await
                && tokio::fs::canonicalize(&dir).await.ok() == cwd_canon
            {
                return Some(issue);
            }
        }
        None
    }
}
