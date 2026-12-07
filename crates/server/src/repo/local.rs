use std::collections::{BTreeMap, HashSet};
use std::path::{Path, PathBuf};
use std::sync::Arc;

use serde::{Deserialize, Serialize};
use v_core::core::OptionStrExt as _;
use v_core::sync::CancellationToken;
use v_core::sync::Mutex;
use v_core::task::{TaskGroup, map_bounded};
use vibevalley_core::error::{LookIn, missing, refused as core_refused};
use vibevalley_core::i18n::t;
use vibevalley_core::repo::github_repository;
use vibevalley_protocol::{ApiError, BizCode, GitHubAuthMode, GitHubStatus, MAX_RUNNING, MountRepo, NewRepo, PullRequestCapability, RepoSummary, Validation};

use super::github::{
    GhProbe, GitHubCache, GitHubRest, TokenSource, github_origin, probe_capabilities_for_folders, probe_github_with_runner, probe_single_capability,
};

pub(super) const REPO_CONCURRENCY: usize = 4;

const GITIGNORE: &str = "node_modules/\ndist/\nbuild/\n.env\n.env.*\n!.env.example\n.DS_Store\n__pycache__/\n*.pyc\n.pytest_cache/\n.venv/\n";
const MOUNTS_FILE: &str = ".mounts.json";

pub(super) fn refused(text: String) -> ApiError {
    core_refused(BizCode::RepoRefused, text)
}

/// `^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`.
pub fn good_name(name: &str) -> bool {
    let mut c = name.chars();
    c.next().is_some_and(|f| f.is_ascii_alphanumeric()) && name.len() <= 64 && c.all(|x| x.is_ascii_alphanumeric() || matches!(x, '_' | '.' | '-'))
}

pub fn repo_problem(req: &NewRepo) -> String {
    if !good_name(&req.name) {
        return t("server.repo.badName", &[]);
    }
    if req.github.as_deref().is_some_and(|g| github_repository(g).is_none()) {
        return t("server.repo.badGithub", &[]);
    }
    String::new()
}

async fn open_repo(cwd: &Path) -> Option<v_core::git::Repo> {
    v_core::git::Repo::discover(cwd).await.ok().flatten()
}

async fn git_raw(cwd: &Path, args: &[&str]) -> Result<v_core::git::RawOutput, ApiError> {
    let repo = open_repo(cwd)
        .await
        .ok_or_else(|| refused(format!("{} is not a git repository", cwd.display())))?;
    repo.run(args).await.map_err(|e| refused(e.to_string()))
}

/// Git trimmed output, or `""` on failure.
pub(super) async fn git_quiet(cwd: &Path, args: &[&str]) -> String {
    match git_raw(cwd, args).await {
        Ok(r) if r.ok() => String::from_utf8_lossy(&r.stdout).trim().to_string(),
        _ => String::new(),
    }
}

async fn git(cwd: &Path, args: &[&str]) -> Result<String, ApiError> {
    let r = git_raw(cwd, args).await?;
    if r.ok() {
        Ok(String::from_utf8_lossy(&r.stdout).into_owned())
    } else {
        Err(refused(reason(&r.stderr)))
    }
}

/// Last line of git stderr output.
fn reason(err: &str) -> String {
    err.trim().lines().last().unwrap_or("").to_string()
}

/// Parses unix time in seconds as milliseconds, or `0` when invalid.
pub(super) fn seconds_of(text: &str) -> i64 {
    text.trim()
        .parse::<f64>()
        .ok()
        .filter(|n| n.is_finite() && *n > 0.0)
        .map(|n| (n * 1000.0) as i64)
        .unwrap_or(0)
}

/// Persisted external repository mount record under `<work_root>/repos/.mounts.json`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
struct MountedRepo {
    name: String,
    path: PathBuf,
}

/// A managed folder under the repos root or a mounted external repository.
#[derive(Debug, Clone)]
pub struct RepoFolder {
    pub name: String,
    pub path: PathBuf,
    pub git: bool,
    pub external: bool,
}

#[derive(Debug, Default)]
struct LocalState {
    /// One change at a time per repo name; names being created are hidden from listings.
    pending: HashSet<String>,
    /// Mounted external git repositories stored in `<work_root>/repos/.mounts.json`.
    mounts: Vec<MountedRepo>,
    health_inputs: BTreeMap<String, Option<i64>>,
}

/// Repository manager rooted at `<work_root>/repos` plus persisted external mounts.
#[derive(Debug)]
pub struct Repo {
    root: PathBuf,
    canon_root: PathBuf,
    per_repo: usize,
    pub(super) github_rest: Option<GitHubRest>,
    pub(super) gh_probe: GhProbe,
    pub(super) github: GitHubCache,
    state: Mutex<LocalState>,
    mount_lock: tokio::sync::Mutex<()>,
    pub(super) cancel: CancellationToken,
}

async fn read_mounts(file: &Path) -> Vec<MountedRepo> {
    let Ok(body) = tokio::fs::read_to_string(file).await else {
        return Vec::new();
    };
    let mut parsed = serde_json::from_str::<Vec<MountedRepo>>(&body).unwrap_or_default();
    for m in &mut parsed {
        if let Ok(canon) = tokio::fs::canonicalize(&m.path).await {
            m.path = canon;
        }
    }
    parsed
}

async fn write_mounts(file: &Path, mounts: &[MountedRepo]) -> Result<(), ApiError> {
    let text = serde_json::to_string_pretty(mounts).unwrap_or_else(|_| "[]".to_string()) + "\n";
    v_core::fs::write(file, text.as_bytes()).await.map_err(|e| refused(e.to_string()))
}

fn sanitize_repo_name(raw: &str) -> String {
    let mut cleaned: String = raw
        .chars()
        .map(|c| if c.is_ascii_alphanumeric() || matches!(c, '_' | '.' | '-') { c } else { '-' })
        .collect();
    while cleaned.starts_with(|c: char| !c.is_ascii_alphanumeric()) {
        cleaned.remove(0);
    }
    if cleaned.is_empty() {
        return "repo".to_string();
    }
    if cleaned.len() > 64 {
        cleaned.truncate(64);
    }
    cleaned
}

fn derive_repo_name(dir: &Path, taken: &HashSet<String>) -> String {
    let raw = dir.file_name().and_then(|n| n.to_str()).unwrap_or("repo");
    let base = sanitize_repo_name(raw);
    if !taken.contains(&base) {
        return base;
    }
    for n in 2usize.. {
        let suffix = format!("-{n}");
        let max_base = 64usize.saturating_sub(suffix.len()).max(1);
        let prefix = &base[..base.len().min(max_base)];
        let candidate = format!("{prefix}{suffix}");
        if good_name(&candidate) && !taken.contains(&candidate) {
            return candidate;
        }
    }
    unreachable!()
}

struct PendingGuard<'a> {
    repo: &'a Repo,
    name: String,
}

impl Drop for PendingGuard<'_> {
    fn drop(&mut self) {
        self.repo.state.lock().pending.remove(&self.name);
    }
}

impl Repo {
    /// Opens `<work_root>/repos` (creating it when missing) and loads mounted external repos.
    pub async fn open(work_root: &Path, per_repo: usize) -> std::io::Result<Arc<Repo>> {
        Self::open_with_token_source(work_root, per_repo, None).await
    }

    /// Opens `<work_root>/repos` with optional [`TokenSource`] for GitHub Token resolution.
    pub async fn open_with_token_source(work_root: &Path, per_repo: usize, token: Option<TokenSource>) -> std::io::Result<Arc<Repo>> {
        let root = work_root.join("repos");
        tokio::fs::create_dir_all(&root).await?;
        let canon_root = tokio::fs::canonicalize(&root).await.unwrap_or_else(|_| root.clone());
        let mounts = read_mounts(&root.join(MOUNTS_FILE)).await;
        Ok(Arc::new(Repo {
            root,
            canon_root,
            per_repo,
            github_rest: token.map(GitHubRest::new),
            gh_probe: GhProbe::Cli,
            github: GitHubCache::default(),
            state: Mutex::new(LocalState {
                mounts,
                ..LocalState::default()
            }),
            mount_lock: tokio::sync::Mutex::new(()),
            cancel: CancellationToken::new(),
        }))
    }

    #[cfg(test)]
    pub(super) async fn open_with_github_for_test(work_root: &Path, github_rest: Option<GitHubRest>, gh_probe: GhProbe) -> Arc<Repo> {
        let root = work_root.join("repos");
        tokio::fs::create_dir_all(&root).await.unwrap();
        let canon_root = tokio::fs::canonicalize(&root).await.unwrap();
        Arc::new(Repo {
            root,
            canon_root,
            per_repo: 3,
            github_rest,
            gh_probe,
            github: GitHubCache::default(),
            state: Mutex::default(),
            mount_lock: tokio::sync::Mutex::new(()),
            cancel: CancellationToken::new(),
        })
    }

    pub async fn close(&self) {
        self.cancel.cancel();
        if let Some(handle) = self.github.take_probe() {
            let _ = handle.await;
        }
    }

    pub fn root(&self) -> &Path {
        &self.root
    }

    pub fn max_sessions(&self) -> i64 {
        let n = self.per_repo;
        (if n == 0 || n > MAX_RUNNING { MAX_RUNNING } else { n }) as i64
    }

    /// Returns the mounted external path for `name` when registered in `.mounts.json`.
    pub fn mounted_path(&self, name: &str) -> Option<PathBuf> {
        self.state.lock().mounts.iter().find(|m| m.name == name).map(|m| m.path.clone())
    }

    /// Synchronously resolves the registered repo name for `top` when known via mounts or `repos_dir`.
    pub fn name_for_path_sync(&self, top: &Path) -> Option<String> {
        if let Some(m) = self.state.lock().mounts.iter().find(|m| m.path == top) {
            return Some(m.name.clone());
        }
        if top.parent() == Some(self.root.as_path()) || top.parent() == Some(self.canon_root.as_path()) {
            return top.file_name().map(|n| n.to_string_lossy().into_owned());
        }
        None
    }

    /// Resolves the registered repo name (managed, symlinked, or mounted) matching `top`.
    pub async fn name_for_path(&self, top: &Path) -> Option<String> {
        let canon_top = tokio::fs::canonicalize(top).await.unwrap_or_else(|_| top.to_path_buf());
        self.list().await.into_iter().find(|p| p.path == canon_top).map(|p| p.name)
    }

    /// Lists managed folders (including symlinks to real directories) and mounted external repos.
    pub async fn list(&self) -> Vec<RepoFolder> {
        let (pending, mounts) = {
            let state = self.state.lock();
            (state.pending.clone(), state.mounts.clone())
        };
        let mut out = list_folders(&self.root, &pending).await;
        for m in mounts {
            if pending.contains(&m.name) {
                continue;
            }
            let path = tokio::fs::canonicalize(&m.path).await.unwrap_or_else(|_| m.path.clone());
            if out.iter().any(|p| p.name == m.name || p.path == path) {
                continue;
            }
            let git = tokio::fs::try_exists(path.join(".git")).await.unwrap_or(false);
            out.push(RepoFolder {
                name: m.name,
                path,
                git,
                external: true,
            });
        }
        out.sort_by(|a, b| a.name.cmp(&b.name));
        out
    }

    pub async fn find(&self, name: &str) -> Option<RepoFolder> {
        let trimmed = name.trim();
        if trimmed.is_empty() || trimmed.starts_with('.') || trimmed.contains('/') || trimmed.contains('\\') {
            return None;
        }
        let local = self.root.join(trimmed);
        if tokio::fs::metadata(&local).await.is_ok_and(|m| m.is_dir()) {
            let git = tokio::fs::try_exists(local.join(".git")).await.unwrap_or(false);
            return Some(RepoFolder {
                name: trimmed.to_owned(),
                path: local,
                git,
                external: false,
            });
        }
        if let Some(mounted) = self.mounted_path(trimmed)
            && tokio::fs::metadata(&mounted).await.is_ok_and(|m| m.is_dir())
        {
            let git = tokio::fs::try_exists(mounted.join(".git")).await.unwrap_or(false);
            return Some(RepoFolder {
                name: trimmed.to_owned(),
                path: mounted,
                git,
                external: true,
            });
        }
        None
    }

    /// Resolves a repo hint (registered name, mounted repo, or existing local directory path)
    /// to an existing directory on disk without mutating git state.
    pub async fn resolve_dir(&self, repo_ref: &str) -> Option<PathBuf> {
        let trimmed = repo_ref.trim();
        if trimmed.is_empty() {
            return None;
        }
        if let Some(mounted) = self.mounted_path(trimmed)
            && tokio::fs::metadata(&mounted).await.is_ok_and(|m| m.is_dir())
        {
            return Some(mounted);
        }
        let candidate = self.root.join(trimmed);
        if tokio::fs::metadata(&candidate).await.is_ok_and(|m| m.is_dir()) {
            return Some(tokio::fs::canonicalize(&candidate).await.unwrap_or(candidate));
        }
        let direct = PathBuf::from(trimmed);
        if direct.is_absolute() && tokio::fs::metadata(&direct).await.is_ok_and(|m| m.is_dir()) {
            return Some(tokio::fs::canonicalize(&direct).await.unwrap_or(direct));
        }
        None
    }

    /// Reads the `origin` remote URL of a local repo hint when available.
    pub async fn origin_url(&self, repo_ref: &str) -> Option<String> {
        let dir = self.resolve_dir(repo_ref).await?;
        let url = git_quiet(&dir, &["remote", "get-url", "origin"]).await;
        let trimmed = url.trim();
        (!trimmed.is_empty()).then(|| trimmed.to_string())
    }

    /// Reads the workspace-level `AGENTS.md` (sibling of `<work_root>/repos`), if present.
    pub async fn house_rules(&self) -> String {
        let Some(work_root) = self.root.parent() else {
            return String::new();
        };
        tokio::fs::read_to_string(work_root.join("AGENTS.md"))
            .await
            .map(|s| s.trim().to_string())
            .unwrap_or_default()
    }

    /// Discovers the git root (or main worktree root) for `dir` and returns the matching managed/mounted repo name, if any.
    pub async fn infer_name_for_dir(&self, dir: &Path) -> Option<String> {
        let dir_real = tokio::fs::canonicalize(dir).await.ok()?;
        let git_root_real = match v_core::git::Repo::discover(dir).await.ok().flatten() {
            Some(repo) => {
                let main_root = repo
                    .worktrees()
                    .await
                    .ok()
                    .and_then(|ws| ws.into_iter().find(|w| w.is_main).map(|w| w.path))
                    .unwrap_or_else(|| repo.root().to_path_buf());
                Some(tokio::fs::canonicalize(&main_root).await.unwrap_or(main_root))
            }
            None => None,
        };
        for p in self.list().await {
            let p_real = tokio::fs::canonicalize(&p.path).await.unwrap_or_else(|_| p.path.clone());
            if git_root_real.as_ref() == Some(&p_real) || dir_real == p_real || dir_real.starts_with(&p_real) {
                return Some(p.name);
            }
        }
        None
    }

    /// Inspects working-tree and recent committed diffs for a local directory (used by `issue.diff.get`).
    pub async fn diff_dir(&self, repo_label: &str, dir: &Path) -> Result<vibevalley_protocol::Changes, ApiError> {
        let Some(repo) = v_core::git::Repo::discover(dir).await.ok().flatten() else {
            return Ok(vibevalley_protocol::Changes {
                repo: repo_label.to_string(),
                ..Default::default()
            });
        };
        let status = repo.status().await.map_err(|e| refused(e.to_string()))?;
        let change_code = |change: v_core::git::Change| -> &'static str {
            match change {
                v_core::git::Change::Added | v_core::git::Change::Untracked => "A",
                v_core::git::Change::Deleted => "D",
                v_core::git::Change::Renamed => "R",
                v_core::git::Change::Copied => "C",
                v_core::git::Change::TypeChanged => "T",
                v_core::git::Change::Conflicted => "U",
                v_core::git::Change::Unmodified | v_core::git::Change::Modified | v_core::git::Change::Ignored => "M",
            }
        };
        let uncommitted: Vec<vibevalley_protocol::UncommittedItem> = status
            .entries
            .iter()
            .map(|entry| {
                let change = if entry.index != v_core::git::Change::Unmodified {
                    entry.index
                } else {
                    entry.worktree
                };
                vibevalley_protocol::UncommittedItem {
                    path: entry.path.to_string_lossy().into_owned(),
                    status: change_code(change).into(),
                }
            })
            .collect();

        let default_base = if repo.branch_exists("main").await.unwrap_or(false) {
            Some("main".to_string())
        } else if repo.branch_exists("master").await.unwrap_or(false) {
            Some("master".to_string())
        } else {
            None
        };
        let on_feature_branch = match (&status.branch, &default_base) {
            (Some(cur), Some(base)) => cur != base,
            _ => false,
        };
        let (base_label, committed_diffs, git_commits) = if on_feature_branch {
            let base = default_base.as_deref().unwrap_or("main");
            let from = repo
                .run(&["merge-base", base, "HEAD"])
                .await
                .ok()
                .filter(|o| o.ok())
                .map(|o| o.text())
                .filter(|s| !s.is_empty())
                .unwrap_or_else(|| base.to_string());
            let diffs = repo
                .diff(&v_core::git::DiffTarget::Range { from, to: "HEAD".into() }, None)
                .await
                .unwrap_or_default();
            let commits = repo.log(Some(&format!("{base}..HEAD")), 0, 50).await.unwrap_or_default();
            (base.to_string(), diffs, commits)
        } else {
            let has_parent = repo.commit_id("HEAD~1").await.is_ok();
            let (diffs, commits) = if has_parent {
                (
                    repo.diff(&v_core::git::DiffTarget::Commit("HEAD".into()), None).await.unwrap_or_default(),
                    repo.log(Some("HEAD"), 0, 1).await.unwrap_or_default(),
                )
            } else {
                (Vec::new(), Vec::new())
            };
            (status.branch.clone().unwrap_or_default(), diffs, commits)
        };

        let uncommitted_diffs = if !status.entries.is_empty() {
            repo.diff(&v_core::git::DiffTarget::Uncommitted, None).await.unwrap_or_default()
        } else {
            Vec::new()
        };

        let format_file_diff = |f: v_core::git::FileDiff| -> vibevalley_protocol::ChangedFile {
            let path = f
                .new_path
                .as_ref()
                .or(f.old_path.as_ref())
                .map(|p| p.to_string_lossy().into_owned())
                .unwrap_or_default();
            let mut patch = String::new();
            if !f.hunks.is_empty() {
                let old_name = f
                    .old_path
                    .as_ref()
                    .map(|p| format!("a/{}", p.to_string_lossy()))
                    .unwrap_or_else(|| "/dev/null".into());
                let new_name = f
                    .new_path
                    .as_ref()
                    .map(|p| format!("b/{}", p.to_string_lossy()))
                    .unwrap_or_else(|| "/dev/null".into());
                patch.push_str(&format!("--- {old_name}\n+++ {new_name}\n"));
                for hunk in &f.hunks {
                    patch.push_str(&hunk.header);
                    patch.push('\n');
                    for line in &hunk.lines {
                        match line.kind {
                            v_core::git::LineKind::Context => {
                                patch.push(' ');
                                patch.push_str(&line.text);
                                patch.push('\n');
                            }
                            v_core::git::LineKind::Added => {
                                patch.push('+');
                                patch.push_str(&line.text);
                                patch.push('\n');
                            }
                            v_core::git::LineKind::Removed => {
                                patch.push('-');
                                patch.push_str(&line.text);
                                patch.push('\n');
                            }
                            v_core::git::LineKind::NoNewline => {
                                patch.push_str(&line.text);
                                patch.push('\n');
                            }
                        }
                    }
                }
            }
            vibevalley_protocol::ChangedFile {
                path,
                status: change_code(f.change).into(),
                added: i64::from(f.added),
                removed: i64::from(f.removed),
                patch: (!patch.is_empty()).then_some(patch),
            }
        };

        // Merge committed and uncommitted diffs per path so reviewers never lose committed hunks
        // when a file also has uncommitted edits.
        let mut by_path: BTreeMap<String, vibevalley_protocol::ChangedFile> = BTreeMap::new();
        for f in committed_diffs {
            let cf = format_file_diff(f);
            by_path.insert(cf.path.clone(), cf);
        }
        for f in uncommitted_diffs {
            let cf = format_file_diff(f);
            match by_path.get_mut(&cf.path) {
                Some(existing) => {
                    existing.added = existing.added.saturating_add(cf.added);
                    existing.removed = existing.removed.saturating_add(cf.removed);
                    existing.patch = match (existing.patch.take(), cf.patch) {
                        (Some(mut a), Some(b)) => {
                            if !a.ends_with('\n') {
                                a.push('\n');
                            }
                            a.push_str(&b);
                            Some(a)
                        }
                        (a, b) => a.or(b),
                    };
                }
                None => {
                    by_path.insert(cf.path.clone(), cf);
                }
            }
        }
        let files: Vec<vibevalley_protocol::ChangedFile> = by_path.into_values().collect();
        let commits: Vec<vibevalley_protocol::Commit> = git_commits
            .into_iter()
            .map(|c| vibevalley_protocol::Commit {
                hash: c.short_id,
                subject: c.summary,
                at: c.time.saturating_mul(1000),
            })
            .collect();
        // Compute a deterministic SHA-256 fingerprint over HEAD + all changed file diffs so
        // `Board::verify_approval` detects any post-review committed or uncommitted edits.
        let revision = status.head.as_deref().map(|head| {
            let mut material = String::with_capacity(128 + files.len() * 64);
            material.push_str(head);
            material.push('\n');
            for f in &files {
                material.push_str(&f.path);
                material.push('\0');
                material.push_str(&f.status);
                material.push('\0');
                material.push_str(&f.added.to_string());
                material.push(':');
                material.push_str(&f.removed.to_string());
                material.push('\0');
                if let Some(patch) = &f.patch {
                    material.push_str(patch);
                }
                material.push('\n');
            }
            vibevalley_protocol::ReviewRevision {
                base_commit: head.to_string(),
                tree: v_core::core::secret::sha256_hex(material.as_bytes()),
            }
        });
        Ok(vibevalley_protocol::Changes {
            repo: repo_label.to_string(),
            base: base_label,
            branch: status.branch,
            commits,
            revision,
            since_review: None,
            files,
            uncommitted,
            conflicts: vec![],
            behind: 0,
        })
    }

    /// Zero-I/O snapshot of known repo health inputs populated on repo create/mount/summary scans.
    pub fn cached_health_inputs(&self) -> Vec<vibevalley_core::RepoHealthInput> {
        self.state
            .lock()
            .health_inputs
            .iter()
            .map(|(name, last_commit_at)| vibevalley_core::RepoHealthInput {
                name: name.clone(),
                last_commit_at: *last_commit_at,
            })
            .collect()
    }

    pub async fn summary(&self, p: RepoFolder) -> RepoSummary {
        let max_sessions = self.max_sessions();
        let pull_request = self.capability(&p.name);
        let summary = summary_of(p, max_sessions, pull_request).await;
        if !summary.name.is_empty() {
            self.state.lock().health_inputs.insert(summary.name.clone(), summary.last);
        }
        summary
    }

    pub async fn summaries(&self) -> Vec<RepoSummary> {
        let folders = self.list().await;
        if folders.len() <= 1 {
            let mut out = Vec::with_capacity(folders.len());
            for p in folders {
                out.push(self.summary(p).await);
            }
            let next: BTreeMap<String, Option<i64>> = out.iter().filter(|s| !s.name.is_empty()).map(|s| (s.name.clone(), s.last)).collect();
            self.state.lock().health_inputs = next;
            return out;
        }
        let max_sessions = self.max_sessions();
        let items: Vec<(RepoFolder, PullRequestCapability)> = folders
            .into_iter()
            .map(|p| {
                let cap = self.capability(&p.name);
                (p, cap)
            })
            .collect();
        let summaries: Vec<RepoSummary> = map_bounded(REPO_CONCURRENCY, items, move |(p, pull_request)| async move {
            summary_of(p, max_sessions, pull_request).await
        })
        .await;
        let next: BTreeMap<String, Option<i64>> = summaries.iter().filter(|s| !s.name.is_empty()).map(|s| (s.name.clone(), s.last)).collect();
        self.state.lock().health_inputs = next;
        summaries
    }

    /// Creates a new repository by name, either empty or cloned from GitHub.
    pub async fn create(&self, req: &NewRepo) -> Result<RepoFolder, ApiError> {
        let problem = repo_problem(req);
        if !problem.is_empty() {
            return Err(refused(problem));
        }
        if self.state.lock().mounts.iter().any(|m| m.name == req.name) {
            return Err(refused(t("server.repo.exists", &[("name", req.name.clone().into())])));
        }
        let path = self.root.join(&req.name);
        tokio::fs::create_dir(&path).await.map_err(|e| {
            refused(if e.kind() == std::io::ErrorKind::AlreadyExists {
                t("server.repo.exists", &[("name", req.name.clone().into())])
            } else {
                e.to_string()
            })
        })?;
        self.state.lock().pending.insert(req.name.clone());
        let _pending_guard = PendingGuard {
            repo: self,
            name: req.name.clone(),
        };

        let made = if let Some((_, url)) = req.github.as_deref().and_then(github_repository) {
            let known = self.github_status();
            let known = if known.checked_at != 0 { known } else { self.refresh_github().await };
            if known.logged_in && known.auth_mode == GitHubAuthMode::Gh {
                let origin = github_origin(&url);
                let path_text = path.to_string_lossy().into_owned();
                if self.gh_probe.run(&["repo", "clone", &origin, &path_text]).await.ok {
                    Ok(())
                } else {
                    Err(refused(t("server.repo.cloneFailedGh", &[])))
                }
            } else {
                v_core::git::clone(&url, &path)
                    .await
                    .map(|_| ())
                    .map_err(|_| refused(t("server.repo.cloneFailed", &[])))
            }
        } else {
            ensure_under(&self.root, &req.name).await.map(|_| ())
        };
        drop(_pending_guard);
        match made {
            Ok(()) => {
                let canonical = tokio::fs::canonicalize(&path).await.unwrap_or(path);
                Ok(RepoFolder {
                    name: req.name.clone(),
                    path: canonical,
                    git: true,
                    external: false,
                })
            }
            Err(e) => {
                let _ = tokio::fs::remove_dir_all(&path).await;
                Err(e)
            }
        }
    }

    pub async fn list_summaries(&self) -> Vec<RepoSummary> {
        self.summaries().await
    }

    pub fn validate_repo(&self, req: &NewRepo) -> Validation {
        Validation { problem: repo_problem(req) }
    }

    pub async fn create_repo(&self, req: &NewRepo) -> Result<RepoSummary, ApiError> {
        let p = self.create(req).await?;
        Ok(self.summary(p).await)
    }

    /// Validates and mounts an existing local directory (optionally initializing Git), persisting it across restarts.
    pub async fn mount_repo(&self, req: &MountRepo) -> Result<RepoSummary, ApiError> {
        let raw_path = req.path.trim();
        if raw_path.is_empty() {
            return Err(refused(t("server.repo.mount.emptyPath", &[])));
        }
        let path = PathBuf::from(raw_path);
        let meta = match tokio::fs::metadata(&path).await {
            Ok(meta) => meta,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(refused(t("server.repo.mount.notFound", &[("path", raw_path.into())])));
            }
            Err(e) => return Err(refused(e.to_string())),
        };
        if !meta.is_dir() {
            return Err(refused(t("server.repo.mount.notDir", &[("path", raw_path.into())])));
        }
        let canon = tokio::fs::canonicalize(&path).await.map_err(|e| refused(e.to_string()))?;

        let _guard = self.mount_lock.lock().await;
        let existing = self.list().await;
        if let Some(found) = existing.iter().find(|p| p.path == canon).cloned() {
            if found.git || req.init_git != Some(true) {
                if !found.git {
                    return Err(refused(t("server.repo.mount.notGit", &[("path", canon.display().to_string().into())])));
                }
                return Ok(self.summary(found).await);
            }
            init_external_git(&canon).await?;
            let updated = RepoFolder { git: true, ..found };
            let status = self.github_status();
            let rest = (status.auth_mode == GitHubAuthMode::Token).then_some(self.github_rest.as_ref()).flatten();
            if status.logged_in
                && let Some(cap) = probe_single_capability(&updated.path, true, &self.cancel, rest, &self.gh_probe).await
            {
                self.github.insert_capability(updated.name.clone(), cap);
            }
            return Ok(self.summary(updated).await);
        }

        let has_git = tokio::fs::try_exists(canon.join(".git")).await.unwrap_or(false);
        if !has_git {
            if req.init_git == Some(true) {
                init_external_git(&canon).await?;
            } else {
                return Err(refused(t("server.repo.mount.notGit", &[("path", canon.display().to_string().into())])));
            }
        }

        let mut taken: HashSet<String> = existing.into_iter().map(|p| p.name).collect();
        let mut next = {
            let state = self.state.lock();
            taken.extend(state.pending.iter().cloned());
            state.mounts.clone()
        };
        let name = if let Some(explicit) = req.name.trimmed_non_empty() {
            if !good_name(explicit) {
                return Err(refused(t("server.repo.notRepoName", &[("name", explicit.into())])));
            }
            if taken.contains(explicit) {
                return Err(refused(t("server.repo.exists", &[("name", explicit.into())])));
            }
            explicit.to_string()
        } else {
            derive_repo_name(&canon, &taken)
        };

        next.push(MountedRepo {
            name: name.clone(),
            path: canon.clone(),
        });
        write_mounts(&self.root.join(MOUNTS_FILE), &next).await?;
        self.state.lock().mounts = next;

        let status = self.github_status();
        let rest = (status.auth_mode == GitHubAuthMode::Token).then_some(self.github_rest.as_ref()).flatten();
        if status.logged_in
            && let Some(cap) = probe_single_capability(&canon, true, &self.cancel, rest, &self.gh_probe).await
        {
            self.github.insert_capability(name.clone(), cap);
        }

        Ok(self
            .summary(RepoFolder {
                name,
                path: canon,
                git: true,
                external: true,
            })
            .await)
    }

    /// Removes a mounted external repository from the registry without deleting its folder on disk.
    pub async fn unmount_repo(&self, id: &str) -> Result<(), ApiError> {
        let _guard = self.mount_lock.lock().await;
        let current = self.state.lock().mounts.clone();
        if current.iter().any(|m| m.name == id) {
            let next: Vec<MountedRepo> = current.into_iter().filter(|m| m.name != id).collect();
            write_mounts(&self.root.join(MOUNTS_FILE), &next).await?;
            {
                let mut state = self.state.lock();
                state.mounts = next;
                state.health_inputs.remove(id);
            }
            self.github.remove_capability(id);
            return Ok(());
        }
        if self.find(id).await.is_some() {
            return Err(refused(t("server.repo.mount.unmountManaged", &[("name", id.into())])));
        }
        Err(repo_ref(id))
    }

    /// Clears cached GitHub readiness and per-repo PR capability results after token changes.
    pub fn invalidate_github_cache(&self) {
        self.github.invalidate();
    }

    fn has_token(&self) -> bool {
        self.github_rest.as_ref().is_some_and(GitHubRest::has_token)
    }

    /// Spawns a background `gh` capability probe on `task`.
    pub fn probe_in_background(self: &Arc<Repo>, task: &TaskGroup) {
        let weak = Arc::downgrade(self);
        let cancel = task.child_token();
        let handle = task.spawn_named("repo.probe", async move {
            let Some(repos) = weak.upgrade() else { return };
            if !cancel.is_cancelled() && !repos.cancel.is_cancelled() {
                let _ = repos.refresh_github().await;
            }
        });
        self.github.set_probe(handle);
    }

    pub(super) fn capability(&self, name: &str) -> PullRequestCapability {
        self.github.capability(name)
    }

    pub fn github_status(&self) -> GitHubStatus {
        if let Some(s) = self.github.status()
            && s.checked_at != 0
        {
            return s;
        }
        if self.has_token() {
            return GitHubStatus {
                logged_in: true,
                auth_mode: GitHubAuthMode::Token,
                reason: String::new(),
                ..Default::default()
            };
        }
        GitHubStatus {
            auth_mode: GitHubAuthMode::None,
            reason: t("server.repo.github.unchecked", &[]),
            ..Default::default()
        }
    }

    /// Re-probes GitHub Token / `gh` readiness and refreshes each repo's pull request capability with bounded fan-out.
    pub async fn refresh_github(&self) -> GitHubStatus {
        let rest = self.github_rest.clone();
        let gh = self.gh_probe.clone();
        let probed = tokio::select! {
            biased;
            _ = self.cancel.cancelled() => return self.github_status(),
            status = probe_github_with_runner(&gh, rest.as_ref()) => status,
        };
        let folders: Vec<(String, PathBuf, bool)> = self.list().await.into_iter().map(|p| (p.name, p.path, p.git)).collect();
        let next = probe_capabilities_for_folders(folders, &probed, &self.cancel, rest, &gh, REPO_CONCURRENCY).await;
        self.github.set_status_and_capabilities(probed.clone(), next);
        probed
    }
}

async fn init_external_git(canon: &Path) -> Result<(), ApiError> {
    let initial_short = t("server.repo.commit.initialShort", &[]);
    let repo = v_core::git::init(canon, Some("main")).await.map_err(|e| refused(reason(&e.to_string())))?;
    if repo.head().await.ok().flatten().is_none() {
        let _ = git_raw(canon, &["add", "-A"]).await;
        commit(canon, &initial_short).await?;
    }
    Ok(())
}

pub(super) async fn is_dir_or_dir_symlink(entry: &tokio::fs::DirEntry) -> bool {
    let Ok(ft) = entry.file_type().await else { return false };
    if ft.is_dir() {
        return true;
    }
    ft.is_symlink() && tokio::fs::metadata(entry.path()).await.is_ok_and(|m| m.is_dir())
}

async fn list_folders(root: &Path, pending: &HashSet<String>) -> Vec<RepoFolder> {
    let Ok(mut entries) = tokio::fs::read_dir(root).await else { return vec![] };
    let mut out = Vec::new();
    while let Ok(Some(e)) = entries.next_entry().await {
        if !is_dir_or_dir_symlink(&e).await {
            continue;
        }
        let Ok(name) = e.file_name().into_string() else { continue };
        if name.starts_with('.') || pending.contains(&name) {
            continue;
        }
        let Ok(path) = tokio::fs::canonicalize(e.path()).await else { continue };
        let git = tokio::fs::try_exists(path.join(".git")).await.unwrap_or(false);
        out.push(RepoFolder {
            name,
            path,
            git,
            external: false,
        });
    }
    out.sort_by(|a, b| a.name.cmp(&b.name));
    out
}

async fn summary_of(p: RepoFolder, max_sessions: i64, pull_request: PullRequestCapability) -> RepoSummary {
    let (last, branch) = if p.git {
        let (log_out, head_out) = tokio::join!(
            git_quiet(&p.path, &["log", "--all", "-1", "--format=%at"]),
            git_quiet(&p.path, &["symbolic-ref", "--short", "HEAD"]),
        );
        let mut branch = Some(head_out.trim().to_owned()).filter(|s| !s.is_empty());
        if branch.is_none() {
            let short_rev = git_quiet(&p.path, &["rev-parse", "--short", "HEAD"]).await;
            branch = Some(short_rev.trim().to_owned()).filter(|s| !s.is_empty());
        }
        (seconds_of(&log_out), branch)
    } else {
        (0, None)
    };
    RepoSummary {
        name: p.name,
        path: p.path.to_string_lossy().into_owned(),
        git: p.git,
        external: p.external,
        last: (last > 0).then_some(last),
        branch,
        max_sessions,
        pull_request,
        health: None,
    }
}

async fn ensure_under(repos_root: &Path, name: &str) -> Result<PathBuf, ApiError> {
    if !good_name(name) {
        return Err(refused(t("server.repo.notRepoName", &[("name", name.into())])));
    }
    let made = repos_root.join(name);
    tokio::fs::create_dir_all(&made).await.map_err(|e| refused(e.to_string()))?;
    let path = tokio::fs::canonicalize(&made).await.map_err(|e| refused(e.to_string()))?;
    let root = tokio::fs::canonicalize(repos_root).await.map_err(|e| refused(e.to_string()))?;
    if path.parent() != Some(root.as_path()) {
        return Err(refused(t("server.repo.outside", &[])));
    }
    if !tokio::fs::try_exists(path.join(".git")).await.unwrap_or(false) {
        v_core::git::init(&path, Some("main")).await.map_err(|e| refused(reason(&e.to_string())))?;
        if !tokio::fs::try_exists(path.join(".gitignore")).await.unwrap_or(false) {
            tokio::fs::write(path.join(".gitignore"), GITIGNORE).await.map_err(|e| refused(e.to_string()))?;
        }
        let mut others = 0usize;
        if let Ok(mut d) = tokio::fs::read_dir(&path).await {
            while let Ok(Some(e)) = d.next_entry().await {
                if e.file_name() != ".git" {
                    others += 1;
                }
            }
        }
        if others <= 1 {
            tokio::fs::write(path.join("README.md"), format!("# {name}\n"))
                .await
                .map_err(|e| refused(e.to_string()))?;
        }
        let initial = t("server.repo.commit.initial", &[]);
        git(&path, &["add", "-A"]).await?;
        commit(&path, &initial).await?;
    } else {
        let initial_short = t("server.repo.commit.initialShort", &[]);
        let has_head = match open_repo(&path).await {
            Some(repo) => repo.head().await.ok().flatten().is_some(),
            None => false,
        };
        if !has_head {
            commit(&path, &initial_short).await?;
        }
    }
    Ok(path)
}

/// Commits as the user, falling back to the farm author identity.
async fn commit(path: &Path, message: &str) -> Result<(), ApiError> {
    if git_raw(path, &["commit", "-q", "--allow-empty", "-m", message]).await.is_ok_and(|r| r.ok()) {
        return Ok(());
    }
    let farm = ["-c", "user.name=vibevalley", "-c", "user.email=vibevalley@localhost"];
    let mut args = farm.to_vec();
    args.extend(["commit", "-q", "--allow-empty", "-m", message]);
    git(path, &args).await.map(|_| ())
}

pub(super) fn repo_ref(id: &str) -> ApiError {
    missing(t("server.repoRef", &[("id", id.into())]), LookIn::Repo)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test(flavor = "multi_thread", worker_threads = 2)]
    async fn mounts_external_local_repo_persists_handles_collisions_and_unmounts_safely() {
        let work = tempfile::tempdir().unwrap();
        let ext_root = tempfile::tempdir().unwrap();

        // 1. Create an external git repository with an initial commit and Cargo.toml.
        let ext_one = ext_root.path().join("demo-app");
        std::fs::create_dir_all(&ext_one).unwrap();
        std::fs::write(ext_one.join("Cargo.toml"), "[package]\nname = \"demo-app\"\n").unwrap();
        assert!(
            std::process::Command::new("git")
                .args(["init", "-q"])
                .current_dir(&ext_one)
                .status()
                .unwrap()
                .success()
        );
        assert!(
            std::process::Command::new("git")
                .args(["-c", "user.name=tester", "-c", "user.email=tester@example.com", "add", "-A"])
                .current_dir(&ext_one)
                .status()
                .unwrap()
                .success()
        );
        assert!(
            std::process::Command::new("git")
                .args(["-c", "user.name=tester", "-c", "user.email=tester@example.com", "commit", "-q", "-m", "init"])
                .current_dir(&ext_one)
                .status()
                .unwrap()
                .success()
        );

        // 2. Create a second external folder with the same basename without git.
        let ext_two_parent = ext_root.path().join("other");
        let ext_two = ext_two_parent.join("demo-app");
        std::fs::create_dir_all(&ext_two).unwrap();
        std::fs::write(ext_two.join("package.json"), "{\"scripts\":{\"test\":\"vitest\"}}\n").unwrap();

        // 3. Create a symlink under `<work>/repos` pointing to another external git repo.
        let linked_target = ext_root.path().join("linked-repo");
        std::fs::create_dir_all(&linked_target).unwrap();
        assert!(
            std::process::Command::new("git")
                .args(["init", "-q"])
                .current_dir(&linked_target)
                .status()
                .unwrap()
                .success()
        );
        #[cfg(unix)]
        {
            std::fs::create_dir_all(work.path().join("repos")).unwrap();
            std::os::unix::fs::symlink(&linked_target, work.path().join("repos/linked-repo")).unwrap();
        }

        let repo = Repo::open(work.path(), 3).await.unwrap();

        // Mount external git repo -> succeeds, external = true, canonical path.
        let mounted = repo
            .mount_repo(&MountRepo {
                path: ext_one.display().to_string(),
                name: None,
                init_git: None,
            })
            .await
            .unwrap();
        assert_eq!(mounted.name, "demo-app");
        assert!(mounted.external);
        assert!(mounted.git);
        let canon_one = std::fs::canonicalize(&ext_one).unwrap();
        assert_eq!(mounted.path, canon_one.to_string_lossy());

        // Idempotent re-mount returns the existing entry without duplicating.
        let mounted_again = repo
            .mount_repo(&MountRepo {
                path: ext_one.display().to_string(),
                name: None,
                init_git: None,
            })
            .await
            .unwrap();
        assert_eq!(mounted_again.name, "demo-app");
        assert_eq!(repo.name_for_path(&ext_one).await.as_deref(), Some("demo-app"));

        // Non-git folder is refused unless init_git = Some(true).
        let refused_non_git = repo
            .mount_repo(&MountRepo {
                path: ext_two.display().to_string(),
                name: None,
                init_git: None,
            })
            .await
            .unwrap_err();
        assert_eq!(refused_non_git.biz_code, BizCode::RepoRefused);

        // Mounting with init_git = Some(true) initializes git and avoids name collision -> demo-app-2.
        let mounted_two = repo
            .mount_repo(&MountRepo {
                path: ext_two.display().to_string(),
                name: None,
                init_git: Some(true),
            })
            .await
            .unwrap();
        assert_eq!(mounted_two.name, "demo-app-2");
        assert!(mounted_two.external);
        assert!(mounted_two.git);
        assert!(ext_two.join(".git").exists());

        // Activity, stack, summaries, and contributions work on mounted repos and symlinks.
        let summaries = repo.list_summaries().await;
        assert!(summaries.iter().any(|s| s.name == "demo-app" && s.external));
        assert!(summaries.iter().any(|s| s.name == "demo-app-2" && s.external));
        #[cfg(unix)]
        assert!(summaries.iter().any(|s| s.name == "linked-repo" && !s.external && s.git));

        let activity = repo.activity_endpoint("demo-app").await.unwrap();
        assert_eq!(activity.total, 1);
        let stack = repo.stack("demo-app").await.unwrap();
        assert_eq!(stack.name, "rust");
        let contribs = repo.contributions(vec!["tester@example.com".into()]).await;
        assert!(contribs.iter().any(|c| c.path == canon_one.to_string_lossy() && c.commits == 1));
        repo.close().await;

        // Re-opening persists mounts from .mounts.json.
        let reopened = Repo::open(work.path(), 3).await.unwrap();
        assert_eq!(reopened.mounted_path("demo-app").as_deref(), Some(canon_one.as_path()));
        assert!(reopened.find("demo-app-2").await.is_some());

        // Unmounting removes from registry without deleting user's folder.
        reopened.unmount_repo("demo-app").await.unwrap();
        assert!(canon_one.exists());
        assert!(reopened.find("demo-app").await.is_none());

        // Refuses unmounting a managed repo.
        let managed = reopened
            .create_repo(&NewRepo {
                name: "managed".into(),
                github: None,
            })
            .await
            .unwrap();
        assert!(!managed.external);
        let err = reopened.unmount_repo("managed").await.unwrap_err();
        assert_eq!(err.biz_code, BizCode::RepoRefused);
        reopened.close().await;
    }

    #[test]
    fn validates_repo_names() {
        assert!(good_name("vibevalley") && good_name("a.b-c_d") && !good_name(".x") && !good_name("a b"));
    }

    async fn spawn_github_mock(router: v_net::web::Router) -> (String, v_core::sync::DropGuard) {
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();
        let cancel = CancellationToken::new();
        let guard = cancel.clone().drop_guard();
        v_core::task::spawn(async move {
            let _ = v_net::web::serve(listener, router).with_graceful_shutdown(cancel.cancelled_owned()).await;
        });
        (format!("http://{addr}"), guard)
    }

    fn init_git_with_github_origin(dir: &Path, remote_repo: &str) {
        std::fs::create_dir_all(dir).unwrap();
        for args in [
            vec!["init", "-q"],
            vec!["remote", "add", "origin", &format!("https://github.com/{remote_repo}.git")],
        ] {
            assert!(std::process::Command::new("git").args(&args).current_dir(dir).status().unwrap().success());
        }
    }

    #[tokio::test(flavor = "multi_thread", worker_threads = 2)]
    async fn github_status_distinguishes_token_gh_and_unconfigured_modes() {
        use v_net::web::Json;
        use v_net::web::http::{HeaderMap, StatusCode};
        use v_net::web::routing::get;

        use super::super::github::Run;
        use vibevalley_protocol::Secret;

        let _locale = crate::LOCALE_TEST_LOCK.lock().await;
        vibevalley_core::i18n::set_locale("en");
        let missing_gh = GhProbe::Custom(Arc::new(|_| Run {
            ok: false,
            out: String::new(),
            err: String::new(),
        }));
        let logged_gh = GhProbe::Custom(Arc::new(|args| match args.first().copied() {
            Some("--version") => Run {
                ok: true,
                out: "gh version 2.62.0 (2025-01-01)\n".into(),
                err: String::new(),
            },
            Some("auth") => Run {
                ok: true,
                out: "github.com\n  ✓ Logged in to github.com account cli-user (oauth_token)\n".into(),
                err: String::new(),
            },
            _ => Run {
                ok: false,
                out: String::new(),
                err: String::new(),
            },
        }));

        let router = v_net::web::Router::new()
            .route(
                "/user",
                get(|headers: HeaderMap| async move {
                    if headers.get("authorization").and_then(|v| v.to_str().ok()) == Some("Bearer ghp_valid") {
                        (StatusCode::OK, Json(serde_json::json!({ "login": "octocat" })))
                    } else {
                        (StatusCode::UNAUTHORIZED, Json(serde_json::json!({ "message": "Bad credentials" })))
                    }
                }),
            )
            .route(
                "/repos/acme/writable",
                get(|| async { Json(serde_json::json!({ "permissions": { "push": true } })) }),
            )
            .route(
                "/repos/acme/readonly",
                get(|| async { Json(serde_json::json!({ "permissions": { "push": false } })) }),
            );
        let (base_url, _guard) = spawn_github_mock(router).await;

        let work_token = tempfile::tempdir().unwrap();
        init_git_with_github_origin(&work_token.path().join("repos/writable"), "acme/writable");
        init_git_with_github_origin(&work_token.path().join("repos/readonly"), "acme/readonly");
        let rest = GitHubRest::with_base(base_url.clone(), Arc::new(|| Some(Secret::new("ghp_valid"))));
        let repo_token = Repo::open_with_github_for_test(work_token.path(), Some(rest), missing_gh.clone()).await;
        let status_token = repo_token.refresh_github().await;
        assert_eq!(status_token.auth_mode, GitHubAuthMode::Token);
        assert!(status_token.logged_in);
        assert!(!status_token.installed);
        assert_eq!(status_token.account.as_deref(), Some("octocat"));
        let summaries = repo_token.list_summaries().await;
        let writable = summaries.iter().find(|s| s.name == "writable").unwrap();
        let readonly = summaries.iter().find(|s| s.name == "readonly").unwrap();
        assert!(writable.pull_request.available);
        assert!(!readonly.pull_request.available);
        repo_token.close().await;

        let work_bad = tempfile::tempdir().unwrap();
        let bad_rest = GitHubRest::with_base(base_url, Arc::new(|| Some(Secret::new("ghp_invalid"))));
        let repo_bad = Repo::open_with_github_for_test(work_bad.path(), Some(bad_rest), missing_gh.clone()).await;
        let status_bad = repo_bad.refresh_github().await;
        assert_eq!(status_bad.auth_mode, GitHubAuthMode::None);
        assert!(!status_bad.logged_in);
        assert_eq!(status_bad.reason, t("server.repo.github.tokenInvalid", &[]));
        repo_bad.close().await;

        let work_gh = tempfile::tempdir().unwrap();
        let repo_gh = Repo::open_with_github_for_test(work_gh.path(), None, logged_gh).await;
        let status_gh = repo_gh.refresh_github().await;
        assert_eq!(status_gh.auth_mode, GitHubAuthMode::Gh);
        assert!(status_gh.installed);
        assert!(status_gh.logged_in);
        assert_eq!(status_gh.account.as_deref(), Some("cli-user"));
        repo_gh.close().await;

        let work_none = tempfile::tempdir().unwrap();
        let repo_none = Repo::open_with_github_for_test(work_none.path(), None, missing_gh).await;
        let status_none = repo_none.refresh_github().await;
        assert_eq!(status_none.auth_mode, GitHubAuthMode::None);
        assert!(!status_none.installed);
        assert!(!status_none.logged_in);
        assert_eq!(status_none.reason, t("server.repo.github.noneConfigured", &[]));
        repo_none.close().await;
    }
}
