use std::collections::HashMap;
use std::num::NonZeroUsize;
use std::path::Path;
use std::sync::Arc;
use std::time::Duration;

use crate::now_ms as now;
use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use vibevalley_i18n::t;
use vibevalley_kit::cache::LruCache;
use vibevalley_kit::http::{HttpError, Method, client as http_client};
use vibevalley_kit::sync::CancellationToken;
use vibevalley_kit::sync::Mutex;
use vibevalley_kit::sync::Snapshot;
use vibevalley_kit::task::map_bounded;
use vibevalley_kit::time::DurationExt;
use vibevalley_protocol::{GitHubAuthMode, GitHubStatus, PullRequestCapability, Secret};

pub const DEFAULT_GITHUB_API_BASE: &str = "https://api.github.com";

pub type TokenSource = Arc<dyn Fn() -> Option<Secret> + Send + Sync>;

const REPO_CAPABILITY_CACHE_CAPACITY: NonZeroUsize = NonZeroUsize::new(256).expect("non-zero capacity");

/// Extracts `owner/name` from a GitHub remote URL, else `""`.
pub fn github_origin(origin: &str) -> String {
    let o = origin.trim();
    let rest = ["git@github.com:", "https://github.com/", "ssh://git@github.com/", "http://github.com/"]
        .iter()
        .find_map(|p| o.strip_prefix(p));
    let Some(rest) = rest else { return String::new() };
    let rest = rest.trim_end_matches('/');
    let rest = rest.strip_suffix(".git").unwrap_or(rest);
    match rest.split_once('/') {
        Some((a, b)) if !a.is_empty() && !b.is_empty() && !b.contains('/') => rest.into(),
        _ => String::new(),
    }
}

pub(super) struct Run {
    pub(super) ok: bool,
    pub(super) out: String,
    pub(super) err: String,
}

const GH_COMMAND_TIMEOUT: Duration = Duration::from_secs(30);

async fn run_async(program: &str, args: &[&str], cwd: Option<&Path>, env: &[(&str, &str)]) -> Run {
    let mut cmd = vibevalley_kit::process::command(program)
        .args(args)
        .envs(env.iter().copied())
        .timeout(GH_COMMAND_TIMEOUT);
    if let Some(cwd) = cwd {
        cmd = cmd.cwd(cwd);
    }
    match cmd.output().await {
        Ok(o) => Run {
            ok: o.success(),
            out: o.stdout_lossy(),
            err: o.stderr_lossy(),
        },
        Err(e) if e.is_timeout() => Run {
            ok: false,
            out: String::new(),
            err: format!("{program} timed out after {}s", GH_COMMAND_TIMEOUT.as_secs()),
        },
        Err(e) => Run {
            ok: false,
            out: String::new(),
            err: e.to_string(),
        },
    }
}

#[derive(Deserialize)]
struct WireGithubError {
    #[serde(default)]
    message: String,
}

#[derive(Deserialize)]
struct WireGithubUser {
    #[serde(default)]
    login: String,
}

#[derive(Deserialize)]
struct WireGithubRestRepoPermissions {
    #[serde(default)]
    admin: bool,
    #[serde(default)]
    maintain: bool,
    #[serde(default)]
    push: bool,
}

#[derive(Deserialize)]
struct WireGithubRestRepo {
    #[serde(default)]
    permissions: Option<WireGithubRestRepoPermissions>,
}

#[derive(Debug)]
pub enum GitHubApiError {
    MissingToken,
    Unauthorized,
    Forbidden,
    NotFound,
    Http(u16, String),
    Network(String),
    Decode,
}

impl GitHubApiError {
    pub fn describe(&self) -> String {
        match self {
            Self::MissingToken => "missing token".into(),
            Self::Unauthorized => "401 unauthorized".into(),
            Self::Forbidden => "403 forbidden".into(),
            Self::NotFound => "404 not found".into(),
            Self::Http(status, msg) if msg.is_empty() => format!("HTTP {status}"),
            Self::Http(status, msg) => format!("HTTP {status}: {msg}"),
            Self::Network(why) => why.clone(),
            Self::Decode => "response decode".into(),
        }
    }
}

impl std::fmt::Display for GitHubApiError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(&self.describe())
    }
}

impl std::error::Error for GitHubApiError {}

impl vibevalley_kit::core::fault::Reportable for GitHubApiError {
    fn error_class(&self) -> vibevalley_kit::core::fault::ErrorClass {
        use vibevalley_kit::core::fault::ErrorClass;
        match self {
            Self::MissingToken | Self::Unauthorized => ErrorClass::Unauthorized,
            Self::Forbidden => ErrorClass::from_http_status(403),
            Self::NotFound => ErrorClass::from_http_status(404),
            Self::Http(status, _) => ErrorClass::from_http_status(*status),
            Self::Network(_) => ErrorClass::Unavailable,
            Self::Decode => ErrorClass::Internal,
        }
    }
}

impl From<GitHubApiError> for vibevalley_protocol::ApiError {
    fn from(err: GitHubApiError) -> Self {
        use vibevalley_kit::core::fault::Reportable as _;
        use vibevalley_protocol::BizCode;
        let code = match err {
            GitHubApiError::Network(_) => BizCode::BadGateway,
            _ => match err.error_class().http_status() {
                401 => BizCode::Unauthorized,
                403 => BizCode::Forbidden,
                404 => BizCode::NotFound,
                429 | 503 => BizCode::ServiceUnavailable,
                _ => BizCode::InternalError,
            },
        };
        Self::new(code, err.describe())
    }
}

const GITHUB_MAX_JSON_BYTES: usize = 16 * 1024 * 1024;
const GITHUB_MAX_LOG_BYTES: usize = 32 * 1024 * 1024;
const GITHUB_HEADERS: [(&str, &str); 3] = [
    ("accept", "application/vnd.github+json"),
    ("user-agent", "vibevalley"),
    ("x-github-api-version", "2022-11-28"),
];

fn map_github_http_error(err: HttpError) -> GitHubApiError {
    match err {
        HttpError::Status { status: 401, .. } => GitHubApiError::Unauthorized,
        HttpError::Status { status: 403, .. } => GitHubApiError::Forbidden,
        HttpError::Status { status: 404, .. } => GitHubApiError::NotFound,
        HttpError::Status { status, body, .. } => {
            let message = serde_json::from_str::<WireGithubError>(&body).map(|e| e.message).unwrap_or_default();
            GitHubApiError::Http(status, message)
        }
        HttpError::Decode(_) => GitHubApiError::Decode,
        other => GitHubApiError::Network(other.to_string()),
    }
}

/// Direct GitHub REST API client backed by [`vibevalley_kit::http::client`].
#[derive(Clone)]
pub struct GitHubRest {
    api_base: String,
    token: TokenSource,
}

impl std::fmt::Debug for GitHubRest {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("GitHubRest")
            .field("api_base", &self.api_base)
            .field("has_token", &self.has_token())
            .finish()
    }
}

impl GitHubRest {
    pub fn new(token: TokenSource) -> Self {
        Self::with_base(DEFAULT_GITHUB_API_BASE, token)
    }

    pub fn with_base(api_base: impl Into<String>, token: TokenSource) -> Self {
        Self {
            api_base: api_base.into().trim_end_matches('/').to_string(),
            token,
        }
    }

    pub fn token(&self) -> Option<Secret> {
        (self.token)().filter(|s| !s.expose().trim().is_empty())
    }

    pub fn has_token(&self) -> bool {
        self.token().is_some()
    }

    async fn send_json<B: Serialize + Sync, T: DeserializeOwned>(
        &self,
        method: Method,
        path: &str,
        query: &[(&str, &str)],
        body: Option<&B>,
    ) -> Result<T, GitHubApiError> {
        let token = self.token().ok_or(GitHubApiError::MissingToken)?;
        let url = format!("{}{}", self.api_base, path);
        let mut req = http_client()
            .request(method, &url)
            .query(query)
            .timeout(15.seconds())
            .bearer(token.expose())
            .headers(GITHUB_HEADERS);
        if let Some(payload) = body {
            req = req.json(payload);
        }
        req.max_body(GITHUB_MAX_JSON_BYTES).send_json().await.map_err(map_github_http_error)
    }

    pub async fn get_json<T: DeserializeOwned>(&self, path: &str, query: &[(&str, &str)]) -> Result<T, GitHubApiError> {
        self.send_json(Method::Get, path, query, Option::<&()>::None).await
    }

    pub async fn post_json<B: Serialize + Sync, T: DeserializeOwned>(&self, path: &str, body: &B) -> Result<T, GitHubApiError> {
        self.send_json(Method::Post, path, &[], Some(body)).await
    }

    pub async fn put_json<B: Serialize + Sync, T: DeserializeOwned>(&self, path: &str, body: &B) -> Result<T, GitHubApiError> {
        self.send_json(Method::Put, path, &[], Some(body)).await
    }

    /// Fetches plain-text content (such as failed Actions job logs), following at most one redirect without leaking auth headers.
    pub async fn get_text_following_redirect_without_auth(&self, path: &str) -> Option<String> {
        let token = self.token()?;
        let url = format!("{}{}", self.api_base, path);
        let client = http_client();
        let resp = client
            .get(&url)
            .timeout(15.seconds())
            .bearer(token.expose())
            .headers(GITHUB_HEADERS)
            .send()
            .await
            .ok()?;
        if resp.is_redirection() {
            let location = resp.header("location")?.to_string();
            return client
                .get(&location)
                .timeout(15.seconds())
                .max_body(GITHUB_MAX_LOG_BYTES)
                .send_text()
                .await
                .ok();
        }
        resp.max_body(GITHUB_MAX_LOG_BYTES).ok_text().await.ok()
    }
}

#[cfg(test)]
pub(super) type GhProbeFn = Arc<dyn Fn(&[&str]) -> Run + Send + Sync>;

#[derive(Clone, Default)]
pub(super) enum GhProbe {
    #[default]
    Cli,
    #[cfg(test)]
    Custom(GhProbeFn),
}

impl std::fmt::Debug for GhProbe {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Cli => f.write_str("GhProbe::Cli"),
            #[cfg(test)]
            Self::Custom(_) => f.write_str("GhProbe::Custom"),
        }
    }
}

impl GhProbe {
    pub(super) async fn run(&self, args: &[&str]) -> Run {
        match self {
            Self::Cli => gh_async(args).await,
            #[cfg(test)]
            Self::Custom(f) => {
                let f = f.clone();
                let owned: Vec<String> = args.iter().map(|s| (*s).to_string()).collect();
                vibevalley_kit::task::blocking(move || {
                    let refs: Vec<&str> = owned.iter().map(String::as_str).collect();
                    f(&refs)
                })
                .await
            }
        }
    }
}

async fn gh_async(args: &[&str]) -> Run {
    let mut r = run_async("gh", args, None, &[("GH_HOST", "github.com"), ("GH_PROMPT_DISABLED", "1")]).await;
    r.out = format!("{}{}", r.out, r.err);
    r
}

fn gh_version_from_output(version: &Run) -> (bool, Option<String>) {
    if !version.ok {
        return (false, None);
    }
    let ver = version
        .out
        .lines()
        .find_map(|l| l.strip_prefix("gh version "))
        .and_then(|rest| rest.split_whitespace().next())
        .map(str::to_string);
    (true, ver)
}

fn parse_github_probe(version: Run, auth: Option<Run>) -> GitHubStatus {
    let mut s = GitHubStatus {
        checked_at: now(),
        auth_mode: GitHubAuthMode::None,
        ..Default::default()
    };
    let (installed, ver) = gh_version_from_output(&version);
    s.installed = installed;
    s.version = ver;
    if !installed {
        s.reason = t("server.repo.github.noneConfigured", &[]);
        return s;
    }
    let Some(auth) = auth else {
        s.reason = t("server.repo.github.noneConfigured", &[]);
        return s;
    };
    if !auth.ok {
        s.reason = t("server.repo.github.noneConfigured", &[]);
        return s;
    }
    let account = auth.out.split("Logged in to github.com account ").nth(1).and_then(|rest| {
        let name: String = rest.chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '-').collect();
        (!name.is_empty()).then_some(name)
    });
    match account {
        Some(a) => {
            s.logged_in = true;
            s.auth_mode = GitHubAuthMode::Gh;
            s.account = Some(a);
        }
        None => s.reason = t("server.repo.github.noneConfigured", &[]),
    }
    s
}

/// Probes local `gh` installation and authentication status asynchronously.
pub async fn probe_github_async() -> GitHubStatus {
    probe_github_with_runner_async(&GhProbe::Cli, None).await
}

pub(super) async fn probe_github_with_runner_async(gh: &GhProbe, rest: Option<&GitHubRest>) -> GitHubStatus {
    let version = gh.run(&["--version"]).await;
    if let Some(rest) = rest.filter(|r| r.has_token()) {
        let (installed, ver) = gh_version_from_output(&version);
        let mut s = GitHubStatus {
            installed,
            version: ver,
            checked_at: now(),
            auth_mode: GitHubAuthMode::None,
            ..Default::default()
        };
        match rest.get_json::<WireGithubUser>("/user", &[]).await {
            Ok(user) => {
                s.logged_in = true;
                s.auth_mode = GitHubAuthMode::Token;
                s.account = (!user.login.is_empty()).then_some(user.login);
            }
            Err(GitHubApiError::Unauthorized | GitHubApiError::Forbidden) => {
                s.reason = t("server.repo.github.tokenInvalid", &[]);
            }
            Err(err) => {
                s.reason = t("server.repo.github.tokenNetwork", &[("why", err.describe().into())]);
            }
        }
        return s;
    }
    if !version.ok {
        return parse_github_probe(version, None);
    }
    let auth = gh.run(&["auth", "status", "--hostname", "github.com", "--active"]).await;
    parse_github_probe(version, Some(auth))
}

#[derive(Debug)]
struct GitHubCacheInner {
    capabilities: LruCache<String, PullRequestCapability>,
    probe: Option<tokio::task::JoinHandle<()>>,
}

/// Cached GitHub readiness (`Snapshot` for lock-free reads), per-repo PR capabilities, and background probe task.
#[derive(Debug)]
pub(super) struct GitHubCache {
    status: Snapshot<Option<GitHubStatus>>,
    inner: Mutex<GitHubCacheInner>,
}

impl Default for GitHubCache {
    fn default() -> Self {
        Self {
            status: Snapshot::new(None),
            inner: Mutex::new(GitHubCacheInner {
                capabilities: LruCache::new(REPO_CAPABILITY_CACHE_CAPACITY),
                probe: None,
            }),
        }
    }
}

impl GitHubCache {
    pub(super) fn invalidate(&self) {
        self.status.set(None);
        self.inner.lock().capabilities.clear();
    }

    pub(super) fn status(&self) -> Option<GitHubStatus> {
        (**self.status.load()).clone()
    }

    pub(super) fn capability(&self, name: &str) -> PullRequestCapability {
        if let Some(c) = self.inner.lock().capabilities.get(name) {
            return c.clone();
        }
        match self.status() {
            Some(s) if !s.reason.is_empty() => PullRequestCapability {
                available: false,
                reason: s.reason,
            },
            _ => PullRequestCapability {
                available: false,
                reason: t("server.repo.notChecked", &[]),
            },
        }
    }

    pub(super) fn set_status_and_capabilities(&self, status: GitHubStatus, next: HashMap<String, PullRequestCapability>) {
        self.status.set(Some(status));
        let mut inner = self.inner.lock();
        inner.capabilities.clear();
        for (name, cap) in next {
            inner.capabilities.insert(name, cap);
        }
    }

    pub(super) fn insert_capability(&self, name: String, cap: PullRequestCapability) {
        self.inner.lock().capabilities.insert(name, cap);
    }

    pub(super) fn remove_capability(&self, name: &str) {
        self.inner.lock().capabilities.remove(name);
    }

    pub(super) fn set_probe(&self, handle: tokio::task::JoinHandle<()>) {
        self.inner.lock().probe = Some(handle);
    }

    pub(super) fn take_probe(&self) -> Option<tokio::task::JoinHandle<()>> {
        self.inner.lock().probe.take()
    }
}

pub(super) async fn probe_capabilities_for_folders_async(
    folders: Vec<(String, std::path::PathBuf, bool)>,
    probed: &GitHubStatus,
    cancel: &CancellationToken,
    rest: Option<GitHubRest>,
    gh: &GhProbe,
    concurrency: usize,
) -> HashMap<String, PullRequestCapability> {
    if !probed.logged_in {
        let mut map = HashMap::with_capacity(folders.len());
        for (name, _, _) in folders {
            if cancel.is_cancelled() {
                break;
            }
            map.insert(
                name,
                PullRequestCapability {
                    available: false,
                    reason: probed.reason.clone(),
                },
            );
        }
        return map;
    }
    let rest_for_caps = (probed.auth_mode == GitHubAuthMode::Token).then_some(rest).flatten();
    let cancel = cancel.clone();
    let gh = gh.clone();
    map_bounded(concurrency, folders, move |(name, path, git)| {
        let cancel = cancel.clone();
        let rest = rest_for_caps.clone();
        let gh = gh.clone();
        async move {
            if cancel.is_cancelled() {
                return None;
            }
            let c = probe_single_capability_async(&path, git, &cancel, rest.as_ref(), &gh).await?;
            Some((name, c))
        }
    })
    .await
    .into_iter()
    .flatten()
    .collect()
}

pub(super) async fn probe_single_capability_async(
    path: &Path,
    git: bool,
    cancel: &CancellationToken,
    rest: Option<&GitHubRest>,
    gh: &GhProbe,
) -> Option<PullRequestCapability> {
    #[derive(Deserialize)]
    struct ViewerPermission {
        #[serde(rename = "viewerPermission")]
        viewer_permission: Option<String>,
    }

    let origin = if git {
        vibevalley_git::read::remote_url(path, "origin")
            .ok()
            .flatten()
            .map(|u| github_origin(&u))
            .unwrap_or_default()
    } else {
        String::new()
    };
    if !git || origin.is_empty() {
        return Some(PullRequestCapability {
            available: false,
            reason: t("server.repo.github.notGithub", &[]),
        });
    }
    if let Some(rest) = rest.filter(|r| r.has_token()) {
        let repo_path = format!("/repos/{origin}");
        let res = tokio::select! {
            biased;
            _ = cancel.cancelled() => return None,
            res = rest.get_json::<WireGithubRestRepo>(&repo_path, &[]) => res,
        };
        return Some(match res {
            Ok(repo) => match repo.permissions {
                Some(p) if p.admin || p.maintain || p.push => PullRequestCapability {
                    available: true,
                    reason: String::new(),
                },
                Some(_) => PullRequestCapability {
                    available: false,
                    reason: t("server.repo.github.readOnly", &[]),
                },
                None => PullRequestCapability {
                    available: false,
                    reason: t("server.repo.github.noPermission", &[]),
                },
            },
            Err(_) => PullRequestCapability {
                available: false,
                reason: t("server.repo.github.noPermission", &[]),
            },
        });
    }
    let view_args = ["repo", "view", &origin, "--json", "viewerPermission"];
    let view = tokio::select! {
        biased;
        _ = cancel.cancelled() => return None,
        view = gh.run(&view_args) => view,
    };
    let permission = if view.ok {
        serde_json::from_str::<ViewerPermission>(&view.out).ok().and_then(|v| v.viewer_permission)
    } else {
        None
    };
    Some(match permission.as_deref() {
        None => PullRequestCapability {
            available: false,
            reason: t("server.repo.github.noPermission", &[]),
        },
        Some("ADMIN" | "MAINTAIN" | "WRITE") => PullRequestCapability {
            available: true,
            reason: String::new(),
        },
        Some(_) => PullRequestCapability {
            available: false,
            reason: t("server.repo.github.readOnly", &[]),
        },
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn github_origin_reads_remotes() {
        assert_eq!(github_origin("git@github.com:botiverse/oar.git"), "botiverse/oar");
        assert_eq!(github_origin("https://gitlab.com/a/b"), "");
    }
}
