//! OAR-owned MCP host probing and atomic configuration management.
//!
//! All coding-agent interactions (probing installations, reading/writing user-level
//! MCP config files, drift detection, and uninstall) live inside OAR so upper layers
//! (`vibevalley-server`, `vibevalley-cli`, UI settings) stay thin and agent-agnostic.

use std::collections::{BTreeMap, HashSet};
use std::fmt;
use std::path::{Path, PathBuf};
use std::str::FromStr;

use serde::{Deserialize, Serialize};
use serde_json::{Map, Value, json};
use toml_edit::{Array, DocumentMut, Item, Table, TableLike, Value as TomlValue};
use vibevalley_mcp::{McpServerConfig, McpTransportSpec};

use super::process::find_binary;
use super::specs::runtime_spec;

#[path = "mcp_project.rs"]
mod project;

pub use project::{
    cleanup_legacy_global_mcp_host, cleanup_legacy_global_mcp_host_in, detect_legacy_global_mcp_hosts, detect_legacy_global_mcp_hosts_in, ensure_git_exclude,
    install_project_mcp_host, install_project_mcp_host_in, list_project_mcp_hosts, list_project_mcp_hosts_in, resolve_project_repo_root,
    uninstall_project_mcp_host, uninstall_project_mcp_host_in,
};

/// Transport configuration parsed from or written to third-party coding agent host configs.
///
/// VibeValley's own server uses `StreamableHttp` exclusively; `Stdio` is retained here solely
/// for managing third-party MCP servers on host inventories and detecting legacy stdio installs.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "camelCase")]
pub enum HostMcpTransport {
    Stdio {
        command: String,
        #[serde(default, skip_serializing_if = "Vec::is_empty")]
        args: Vec<String>,
        #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
        env: BTreeMap<String, String>,
    },
    #[serde(rename_all = "camelCase")]
    StreamableHttp {
        url: String,
        #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
        headers: BTreeMap<String, String>,
        #[serde(default)]
        stateless: bool,
    },
}

impl HostMcpTransport {
    pub fn from_mcp_spec(spec: &McpTransportSpec) -> Self {
        let McpTransportSpec::StreamableHttp { url, headers, stateless } = spec;
        Self::StreamableHttp {
            url: url.clone(),
            headers: headers.clone(),
            stateless: *stateless,
        }
    }
}

/// Named host MCP entry used when configuring third-party host servers.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct HostMcpConfig {
    pub name: String,
    pub transport: HostMcpTransport,
}

impl From<&McpServerConfig> for HostMcpConfig {
    fn from(cfg: &McpServerConfig) -> Self {
        Self {
            name: cfg.name.clone(),
            transport: HostMcpTransport::from_mcp_spec(&cfg.transport),
        }
    }
}

/// Coding agents that OAR knows how to probe and configure for user-level MCP servers.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(rename_all = "kebab-case")]
pub enum McpHostId {
    Antigravity,
    Claude,
    Codex,
    Cursor,
}

#[derive(Clone, Copy)]
enum HostFormat {
    Json {
        url_key: &'static str,
        http_type: Option<&'static str>,
        has_root_disabled: bool,
    },
    Toml,
}

#[derive(Clone, Copy)]
struct HostSpec {
    id: McpHostId,
    slug: &'static str,
    aliases: &'static [&'static str],
    label: &'static str,
    runtime_id: Option<&'static str>,
    user_config_rel: &'static str,
    project_config_rel: &'static str,
    home_markers: &'static [&'static str],
    system_app: Option<&'static str>,
    system_binary: Option<&'static str>,
    format: HostFormat,
}

const HOST_SPECS: [HostSpec; 4] = [
    HostSpec {
        id: McpHostId::Antigravity,
        slug: "antigravity",
        aliases: &["agy", "acp:antigravity"],
        label: "Antigravity",
        runtime_id: Some("antigravity"),
        user_config_rel: ".gemini/config/mcp_config.json",
        project_config_rel: ".gemini/settings.json",
        home_markers: &[".gemini/antigravity-cli", ".gemini/config/mcp_config.json"],
        system_app: None,
        system_binary: None,
        format: HostFormat::Json {
            url_key: "httpUrl",
            http_type: None,
            has_root_disabled: false,
        },
    },
    HostSpec {
        id: McpHostId::Claude,
        slug: "claude",
        aliases: &["claude-code", "claudecode"],
        label: "Claude Code",
        runtime_id: Some("claude"),
        user_config_rel: ".claude.json",
        project_config_rel: ".mcp.json",
        home_markers: &[".claude", ".claude.json"],
        system_app: None,
        system_binary: None,
        format: HostFormat::Json {
            url_key: "url",
            http_type: Some("http"),
            has_root_disabled: true,
        },
    },
    HostSpec {
        id: McpHostId::Codex,
        slug: "codex",
        aliases: &[],
        label: "Codex",
        runtime_id: Some("codex"),
        user_config_rel: ".codex/config.toml",
        project_config_rel: ".codex/config.toml",
        home_markers: &[".codex"],
        system_app: None,
        system_binary: None,
        format: HostFormat::Toml,
    },
    HostSpec {
        id: McpHostId::Cursor,
        slug: "cursor",
        aliases: &[],
        label: "Cursor",
        runtime_id: None,
        user_config_rel: ".cursor/mcp.json",
        project_config_rel: ".cursor/mcp.json",
        home_markers: &[".cursor", "Applications/Cursor.app"],
        system_app: Some("/Applications/Cursor.app"),
        system_binary: Some("cursor"),
        format: HostFormat::Json {
            url_key: "url",
            http_type: None,
            has_root_disabled: false,
        },
    },
];

impl McpHostId {
    pub const ALL: &'static [Self] = &[Self::Antigravity, Self::Claude, Self::Codex, Self::Cursor];

    const fn spec(self) -> &'static HostSpec {
        &HOST_SPECS[self as usize]
    }

    pub fn as_str(self) -> &'static str {
        self.spec().slug
    }

    pub fn label(self) -> &'static str {
        self.spec().label
    }

    /// Matching built-in OAR runtime id when this host is also driven as a runtime.
    pub fn runtime_id(self) -> Option<&'static str> {
        self.spec().runtime_id
    }

    pub fn project_config_rel_path(self) -> &'static str {
        self.spec().project_config_rel
    }

    pub fn project_config_path(self, repo_root: &Path) -> PathBuf {
        repo_root.join(self.project_config_rel_path())
    }

    pub fn supports_stdio(self) -> bool {
        false
    }

    pub fn supports_http(self) -> bool {
        true
    }

    pub fn config_path(self, home_dir: &Path) -> PathBuf {
        home_dir.join(self.spec().user_config_rel)
    }

    pub fn parse(raw: &str) -> Option<Self> {
        let lower = raw.trim().to_ascii_lowercase();
        HOST_SPECS.iter().find(|s| s.slug == lower || s.aliases.contains(&lower.as_str())).map(|s| s.id)
    }
}

impl fmt::Display for McpHostId {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

impl FromStr for McpHostId {
    type Err = String;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Self::parse(s).ok_or_else(|| format!("unknown MCP host `{s}`"))
    }
}

/// Installation state of a desired MCP server entry in one coding agent's config.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum McpInstallState {
    NotInstalled,
    Installed { transport: HostMcpTransport },
    Outdated { current: HostMcpTransport, reason: String },
    Unsupported { reason: String },
}

/// Complete OAR status report for a coding agent's MCP configuration.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct McpHostReport {
    pub id: McpHostId,
    pub label: String,
    pub installed: bool,
    pub config_path: Option<PathBuf>,
    pub state: McpInstallState,
    pub supports_stdio: bool,
    pub supports_http: bool,
}

/// One MCP server entry read from a coding agent's host config.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct HostMcpServer {
    pub host: McpHostId,
    pub name: String,
    pub transport: HostMcpTransport,
    pub enabled: bool,
    pub config_path: PathBuf,
}

impl HostMcpServer {
    fn new(host: McpHostId, name: impl Into<String>, transport: HostMcpTransport, enabled: bool, config_path: PathBuf) -> Self {
        Self {
            host,
            name: name.into(),
            transport,
            enabled,
            config_path,
        }
    }
}

/// Failure while installing or uninstalling an MCP server entry on a coding agent.
#[derive(Debug, thiserror::Error)]
pub enum McpInstallError {
    #[error("cannot determine home directory for MCP host `{0}`")]
    NoHomeDir(McpHostId),
    #[error("MCP host `{host}` does not support the requested transport: {reason}")]
    UnsupportedTransport { host: McpHostId, reason: String },
    #[error("invalid MCP server name `{0}`")]
    InvalidServerName(String),
    #[error("MCP server `{name}` not found in host `{host}` config")]
    ServerNotFound { host: McpHostId, name: String },
    #[error("invalid config file at `{path}`: {message}")]
    InvalidConfig { path: PathBuf, message: String },
    #[error("io error at `{path}`: {message}")]
    Io { path: PathBuf, message: String },
}

pub(super) fn current_home_dir() -> Option<PathBuf> {
    std::env::var_os("HOME").filter(|v| !v.is_empty()).map(PathBuf::from)
}

fn require_home(host: McpHostId) -> Result<PathBuf, McpInstallError> {
    current_home_dir().ok_or(McpInstallError::NoHomeDir(host))
}

pub(super) fn validate_server_name(name: &str) -> Result<&str, McpInstallError> {
    let trimmed = name.trim();
    if trimmed.is_empty() || trimmed != name || name.chars().any(|c| c.is_control()) {
        return Err(McpInstallError::InvalidServerName(name.to_owned()));
    }
    Ok(trimmed)
}

fn validate_transport(host: McpHostId, transport: &HostMcpTransport) -> Result<(), McpInstallError> {
    match transport {
        HostMcpTransport::Stdio { command, .. } if command.trim().is_empty() => Err(McpInstallError::UnsupportedTransport {
            host,
            reason: "stdio command must not be empty".into(),
        }),
        HostMcpTransport::StreamableHttp { .. } if !host.supports_http() => Err(McpInstallError::UnsupportedTransport {
            host,
            reason: "streamableHttp transport is not supported".into(),
        }),
        HostMcpTransport::StreamableHttp { url, .. } if url.trim().is_empty() => Err(McpInstallError::UnsupportedTransport {
            host,
            reason: "streamableHttp url must not be empty".into(),
        }),
        _ => Ok(()),
    }
}

fn detect_installed(host: McpHostId, home_dir: &Path, probe_system: bool) -> bool {
    let spec = host.spec();
    if spec.home_markers.iter().any(|m| home_dir.join(m).exists()) {
        return true;
    }
    if !probe_system {
        return false;
    }
    spec.system_app.is_some_and(|p| Path::new(p).exists())
        || spec.system_binary.and_then(find_binary).is_some()
        || spec.runtime_id.and_then(runtime_spec).and_then(|s| s.binary).and_then(find_binary).is_some()
}

fn headers_match(a: &BTreeMap<String, String>, b: &BTreeMap<String, String>) -> bool {
    fn norm(m: &BTreeMap<String, String>) -> BTreeMap<String, &str> {
        m.iter().map(|(k, v)| (k.to_ascii_lowercase(), v.as_str())).collect()
    }
    a.len() == b.len() && norm(a) == norm(b)
}

fn compare_transport(current: HostMcpTransport, desired: &HostMcpTransport) -> McpInstallState {
    let outdated = |reason: String, cur| McpInstallState::Outdated { current: cur, reason };
    match (&current, desired) {
        (
            HostMcpTransport::Stdio {
                command: cc,
                args: ca,
                env: ce,
            },
            HostMcpTransport::Stdio {
                command: dc,
                args: da,
                env: de,
            },
        ) => {
            if cc != dc {
                outdated(format!("command differs: configured `{cc}`, expected `{dc}`"), current)
            } else if ca != da {
                outdated(format!("args differ: configured `{ca:?}`, expected `{da:?}`"), current)
            } else if ce != de {
                outdated("environment variables differ from desired configuration".into(), current)
            } else {
                McpInstallState::Installed { transport: current }
            }
        }
        (
            HostMcpTransport::StreamableHttp { url: cu, headers: ch, .. },
            HostMcpTransport::StreamableHttp {
                url: du,
                headers: dh,
                stateless: ds,
            },
        ) => {
            if cu.trim() != du.trim() {
                outdated(format!("url differs: configured `{cu}`, expected `{du}`"), current)
            } else if !headers_match(ch, dh) {
                outdated("HTTP headers differ from desired configuration".into(), current)
            } else {
                McpInstallState::Installed {
                    transport: HostMcpTransport::StreamableHttp {
                        url: cu.clone(),
                        headers: ch.clone(),
                        stateless: *ds,
                    },
                }
            }
        }
        (HostMcpTransport::Stdio { .. }, HostMcpTransport::StreamableHttp { .. }) => {
            outdated("transport differs: legacy stdio entry must be upgraded to streamableHttp".into(), current)
        }
        (HostMcpTransport::StreamableHttp { .. }, HostMcpTransport::Stdio { .. }) => {
            outdated("transport differs: configured streamableHttp, expected stdio".into(), current)
        }
    }
}

// ---- Unified Scope + Store --------------------------------------------------

#[derive(Clone, Copy)]
pub(super) enum Scope<'a> {
    User { home: &'a Path },
    Project { home: Option<&'a Path>, repo: Option<&'a Path> },
}

#[derive(Clone, Copy)]
pub(super) struct McpConfigStore<'a> {
    scope: Scope<'a>,
    probe_system: bool,
}

impl<'a> McpConfigStore<'a> {
    pub(super) const fn user(home: &'a Path, probe_system: bool) -> Self {
        Self {
            scope: Scope::User { home },
            probe_system,
        }
    }

    pub(super) const fn project(home: Option<&'a Path>, repo: Option<&'a Path>, probe_system: bool) -> Self {
        Self {
            scope: Scope::Project { home, repo },
            probe_system,
        }
    }

    fn home(&self) -> Option<&'a Path> {
        match self.scope {
            Scope::User { home } => Some(home),
            Scope::Project { home, .. } => home,
        }
    }

    fn config_path(&self, host: McpHostId) -> Option<PathBuf> {
        match self.scope {
            Scope::User { home } => Some(host.config_path(home)),
            Scope::Project { repo, .. } => repo.map(|r| host.project_config_path(r)),
        }
    }

    fn build_report(host: McpHostId, installed: bool, config_path: Option<PathBuf>, state: McpInstallState) -> McpHostReport {
        McpHostReport {
            id: host,
            label: host.label().to_owned(),
            installed,
            config_path,
            state,
            supports_stdio: host.supports_stdio(),
            supports_http: host.supports_http(),
        }
    }

    pub(super) fn probe_report(&self, host: McpHostId, desired: &HostMcpConfig) -> McpHostReport {
        let installed = self.home().is_some_and(|h| detect_installed(host, h, self.probe_system));
        let Some(config_path) = self.config_path(host) else {
            return Self::build_report(host, installed, None, McpInstallState::NotInstalled);
        };
        let state = match validate_server_name(&desired.name) {
            Err(err) => McpInstallState::Unsupported { reason: err.to_string() },
            Ok(name) => match HostDoc::get(host, &config_path, name) {
                Ok(Some(current)) => compare_transport(current, &desired.transport),
                Ok(None) => McpInstallState::NotInstalled,
                Err(err) => McpInstallState::Unsupported { reason: err.to_string() },
            },
        };
        Self::build_report(host, installed, Some(config_path), state)
    }

    pub(super) fn list_reports(&self, desired: &McpServerConfig) -> Vec<McpHostReport> {
        let desired = HostMcpConfig::from(desired);
        McpHostId::ALL.iter().map(|&host| self.probe_report(host, &desired)).collect()
    }

    pub(super) fn install(&self, host: McpHostId, config: &McpServerConfig, git_exclude: bool) -> Result<McpHostReport, McpInstallError> {
        let host_cfg = HostMcpConfig::from(config);
        let config_path = self.config_path(host).ok_or(McpInstallError::NoHomeDir(host))?;
        upsert_entry_at(&config_path, host, None, &host_cfg, true)?;
        if git_exclude && let Scope::Project { repo: Some(repo), .. } = self.scope {
            ensure_git_exclude(repo, host.project_config_rel_path())?;
        }
        Ok(self.probe_report(host, &host_cfg))
    }

    pub(super) fn uninstall(&self, host: McpHostId, server_name: &str) -> Result<McpHostReport, McpInstallError> {
        let name = validate_server_name(server_name)?;
        let config_path = self.config_path(host).ok_or(McpInstallError::NoHomeDir(host))?;
        remove_server_at(&config_path, host, name)?;
        let probe = HostMcpConfig::from(&McpServerConfig::streamable_http(name, "http://127.0.0.1/mcp", true));
        Ok(self.probe_report(host, &probe))
    }

    pub(super) fn list_servers(&self, host: McpHostId) -> Result<Vec<HostMcpServer>, McpInstallError> {
        let config_path = self.config_path(host).ok_or(McpInstallError::NoHomeDir(host))?;
        HostDoc::list(host, &config_path)
    }

    pub(super) fn upsert(&self, host: McpHostId, previous_name: Option<&str>, config: &HostMcpConfig, enabled: bool) -> Result<HostMcpServer, McpInstallError> {
        let config_path = self.config_path(host).ok_or(McpInstallError::NoHomeDir(host))?;
        upsert_entry_at(&config_path, host, previous_name, config, enabled)
    }

    pub(super) fn set_enabled(&self, host: McpHostId, server_name: &str, enabled: bool) -> Result<HostMcpServer, McpInstallError> {
        let name = validate_server_name(server_name)?;
        let config_path = self.config_path(host).ok_or(McpInstallError::NoHomeDir(host))?;
        HostDoc::set_enabled(host, &config_path, name, enabled)
    }

    pub(super) fn remove(&self, host: McpHostId, server_name: &str) -> Result<(), McpInstallError> {
        let config_path = self.config_path(host).ok_or(McpInstallError::NoHomeDir(host))?;
        remove_server_at(&config_path, host, server_name)
    }
}

pub(super) fn upsert_entry_at(
    config_path: &Path,
    host: McpHostId,
    previous_name: Option<&str>,
    config: &HostMcpConfig,
    enabled: bool,
) -> Result<HostMcpServer, McpInstallError> {
    let name = validate_server_name(&config.name)?;
    let prev = previous_name.map(validate_server_name).transpose()?.filter(|&p| p != name);
    validate_transport(host, &config.transport)?;
    HostDoc::upsert(host, config_path, prev, name, &config.transport, enabled)?;
    Ok(HostMcpServer::new(host, name, config.transport.clone(), enabled, config_path.to_path_buf()))
}

pub(super) fn remove_server_at(config_path: &Path, host: McpHostId, server_name: &str) -> Result<(), McpInstallError> {
    HostDoc::remove(host, config_path, validate_server_name(server_name)?)
}

pub(super) fn read_host_server(host: McpHostId, path: &Path, server_name: &str) -> Result<Option<HostMcpTransport>, McpInstallError> {
    HostDoc::get(host, path, server_name)
}

// ---- Public User-Scope API (preserved signatures) ---------------------------

/// Lists all OAR-known coding-agent MCP hosts and their status against `desired`,
/// probing the current user's `$HOME` and system binaries via OAR.
pub fn list_mcp_hosts(desired: &McpServerConfig) -> Vec<McpHostReport> {
    McpHostId::ALL.iter().map(|&host| mcp_status(host, desired)).collect()
}

/// Probes one coding agent's MCP status against `desired` in the current user's `$HOME`.
pub fn mcp_status(host: McpHostId, desired: &McpServerConfig) -> McpHostReport {
    match current_home_dir() {
        Some(home) => McpConfigStore::user(&home, true).probe_report(host, &HostMcpConfig::from(desired)),
        None => McpConfigStore::build_report(
            host,
            false,
            None,
            McpInstallState::Unsupported {
                reason: "HOME directory is not set".into(),
            },
        ),
    }
}

/// Hermetic variant of [`list_mcp_hosts`] scoped strictly to `home_dir` (no system PATH probe).
pub fn list_mcp_hosts_in(home_dir: &Path, desired: &McpServerConfig) -> Vec<McpHostReport> {
    McpConfigStore::user(home_dir, false).list_reports(desired)
}

/// Hermetic variant of [`mcp_status`] scoped strictly to `home_dir` (no system PATH probe).
pub fn mcp_status_in(home_dir: &Path, host: McpHostId, desired: &McpServerConfig) -> McpHostReport {
    McpConfigStore::user(home_dir, false).probe_report(host, &HostMcpConfig::from(desired))
}

/// Atomically installs or updates `config` in `host`'s user-level MCP configuration under `$HOME`.
pub fn install_mcp_host(host: McpHostId, config: &McpServerConfig) -> Result<McpHostReport, McpInstallError> {
    McpConfigStore::user(&require_home(host)?, true).install(host, config, false)
}

/// Hermetic variant of [`install_mcp_host`] scoped strictly to `home_dir`.
pub fn install_mcp_host_in(home_dir: &Path, host: McpHostId, config: &McpServerConfig) -> Result<McpHostReport, McpInstallError> {
    McpConfigStore::user(home_dir, false).install(host, config, false)
}

/// Atomically removes ONLY `server_name` from `host`'s user-level MCP configuration under `$HOME`.
pub fn uninstall_mcp_host(host: McpHostId, server_name: &str) -> Result<McpHostReport, McpInstallError> {
    McpConfigStore::user(&require_home(host)?, true).uninstall(host, server_name)
}

/// Hermetic variant of [`uninstall_mcp_host`] scoped strictly to `home_dir`.
pub fn uninstall_mcp_host_in(home_dir: &Path, host: McpHostId, server_name: &str) -> Result<McpHostReport, McpInstallError> {
    McpConfigStore::user(home_dir, false).uninstall(host, server_name)
}

/// Lists all user-level MCP servers configured on `host` under `$HOME`.
pub fn list_host_mcp_servers(host: McpHostId) -> Result<Vec<HostMcpServer>, McpInstallError> {
    McpConfigStore::user(&require_home(host)?, false).list_servers(host)
}

/// Returns the user-level MCP configuration file path for `host` under `$HOME`, if `$HOME` is set.
pub fn host_mcp_config_path(host: McpHostId) -> Option<PathBuf> {
    current_home_dir().map(|home| host.config_path(&home))
}

/// Hermetic variant of [`list_host_mcp_servers`] scoped strictly to `home_dir`.
pub fn list_host_mcp_servers_in(home_dir: &Path, host: McpHostId) -> Result<Vec<HostMcpServer>, McpInstallError> {
    McpConfigStore::user(home_dir, false).list_servers(host)
}

/// Atomically adds or updates an MCP server entry on `host` under `$HOME`, optionally renaming from `previous_name`.
pub fn upsert_host_mcp_server(host: McpHostId, previous_name: Option<&str>, config: &McpServerConfig, enabled: bool) -> Result<HostMcpServer, McpInstallError> {
    upsert_host_mcp_entry(host, previous_name, &HostMcpConfig::from(config), enabled)
}

/// Hermetic variant of [`upsert_host_mcp_server`] scoped strictly to `home_dir`.
pub fn upsert_host_mcp_server_in(
    home_dir: &Path,
    host: McpHostId,
    previous_name: Option<&str>,
    config: &McpServerConfig,
    enabled: bool,
) -> Result<HostMcpServer, McpInstallError> {
    McpConfigStore::user(home_dir, false).upsert(host, previous_name, &HostMcpConfig::from(config), enabled)
}

/// Atomically adds or updates a third-party or VibeValley MCP server entry (supports both stdio and HTTP) under `$HOME`.
pub fn upsert_host_mcp_entry(host: McpHostId, previous_name: Option<&str>, config: &HostMcpConfig, enabled: bool) -> Result<HostMcpServer, McpInstallError> {
    McpConfigStore::user(&require_home(host)?, false).upsert(host, previous_name, config, enabled)
}

/// Hermetic variant of [`upsert_host_mcp_entry`] scoped strictly to `home_dir`.
pub fn upsert_host_mcp_entry_in(
    home_dir: &Path,
    host: McpHostId,
    previous_name: Option<&str>,
    config: &HostMcpConfig,
    enabled: bool,
) -> Result<HostMcpServer, McpInstallError> {
    McpConfigStore::user(home_dir, false).upsert(host, previous_name, config, enabled)
}

/// Atomically toggles the `enabled` status of an existing MCP server on `host` under `$HOME`.
pub fn set_host_mcp_server_enabled(host: McpHostId, server_name: &str, enabled: bool) -> Result<HostMcpServer, McpInstallError> {
    McpConfigStore::user(&require_home(host)?, false).set_enabled(host, server_name, enabled)
}

/// Hermetic variant of [`set_host_mcp_server_enabled`] scoped strictly to `home_dir`.
pub fn set_host_mcp_server_enabled_in(home_dir: &Path, host: McpHostId, server_name: &str, enabled: bool) -> Result<HostMcpServer, McpInstallError> {
    McpConfigStore::user(home_dir, false).set_enabled(host, server_name, enabled)
}

/// Atomically removes `server_name` from `host`'s user-level MCP configuration under `$HOME`.
pub fn remove_host_mcp_server(host: McpHostId, server_name: &str) -> Result<(), McpInstallError> {
    McpConfigStore::user(&require_home(host)?, false).remove(host, server_name)
}

/// Hermetic variant of [`remove_host_mcp_server`] scoped strictly to `home_dir`.
pub fn remove_host_mcp_server_in(home_dir: &Path, host: McpHostId, server_name: &str) -> Result<(), McpInstallError> {
    McpConfigStore::user(home_dir, false).remove(host, server_name)
}

/// Renders a copyable configuration snippet for `config` in `host`'s native config format.
pub fn render_mcp_snippet(host: McpHostId, config: &McpServerConfig) -> String {
    let cfg = HostMcpConfig::from(config);
    match host.spec().format {
        HostFormat::Toml => CodexTomlDoc::format_snippet(&cfg.name, &cfg.transport),
        HostFormat::Json { .. } => serde_json::to_string_pretty(&json!({
            "mcpServers": { &cfg.name: JsonHostDoc::encode_entry(host, &cfg.transport, true) }
        }))
        .unwrap_or_default(),
    }
}

// ---- Filesystem helpers -----------------------------------------------------

fn io_err(path: &Path, err: impl fmt::Display) -> McpInstallError {
    McpInstallError::Io {
        path: path.to_path_buf(),
        message: err.to_string(),
    }
}

fn invalid_cfg(path: &Path, msg: impl fmt::Display) -> McpInstallError {
    McpInstallError::InvalidConfig {
        path: path.to_path_buf(),
        message: msg.to_string(),
    }
}

pub(super) fn read_optional_file(path: &Path) -> Result<Option<String>, McpInstallError> {
    match std::fs::read_to_string(path) {
        Ok(content) => Ok(Some(content)),
        Err(err) if err.kind() == std::io::ErrorKind::NotFound => Ok(None),
        Err(err) => Err(io_err(path, err)),
    }
}

pub(super) fn write_private_atomic(path: &Path, bytes: &[u8]) -> Result<(), McpInstallError> {
    vibevalley_kit::fs::WriteFile::new(path)
        .private()
        .bytes_sync(bytes)
        .map_err(|e| io_err(path, e))
}

// ---- Format-agnostic dispatch -----------------------------------------------

enum HostDoc {
    Json(JsonHostDoc),
    Toml(CodexTomlDoc),
}

impl HostDoc {
    fn load(host: McpHostId, path: &Path) -> Result<Option<Self>, McpInstallError> {
        let Some(raw) = read_optional_file(path)? else {
            return Ok(None);
        };
        if raw.trim().is_empty() {
            return Ok(None);
        }
        Ok(Some(Self::parse(host, path, &raw)?))
    }

    fn load_or_empty(host: McpHostId, path: &Path) -> Result<Self, McpInstallError> {
        let raw = read_optional_file(path)?.unwrap_or_default();
        if raw.trim().is_empty() {
            return Ok(match host.spec().format {
                HostFormat::Toml => Self::Toml(CodexTomlDoc {
                    path: path.to_path_buf(),
                    doc: DocumentMut::new(),
                }),
                HostFormat::Json { .. } => Self::Json(JsonHostDoc {
                    host,
                    path: path.to_path_buf(),
                    root: Map::new(),
                }),
            });
        }
        Self::parse(host, path, &raw)
    }

    fn parse(host: McpHostId, path: &Path, raw: &str) -> Result<Self, McpInstallError> {
        match host.spec().format {
            HostFormat::Toml => Ok(Self::Toml(CodexTomlDoc {
                path: path.to_path_buf(),
                doc: raw.parse().map_err(|e| invalid_cfg(path, e))?,
            })),
            HostFormat::Json { .. } => match serde_json::from_str::<Value>(raw).map_err(|e| invalid_cfg(path, e))? {
                Value::Object(root) => Ok(Self::Json(JsonHostDoc {
                    host,
                    path: path.to_path_buf(),
                    root,
                })),
                _ => Err(invalid_cfg(path, "root JSON value must be an object")),
            },
        }
    }

    fn list(host: McpHostId, path: &Path) -> Result<Vec<HostMcpServer>, McpInstallError> {
        let Some(doc) = Self::load(host, path)? else {
            return Ok(Vec::new());
        };
        let mut servers = match doc {
            Self::Json(j) => j.list()?,
            Self::Toml(t) => t.list()?,
        };
        servers.sort_by(|a, b| a.name.cmp(&b.name));
        Ok(servers)
    }

    fn get(host: McpHostId, path: &Path, name: &str) -> Result<Option<HostMcpTransport>, McpInstallError> {
        let Some(doc) = Self::load(host, path)? else {
            return Ok(None);
        };
        match doc {
            Self::Json(j) => j.get(name),
            Self::Toml(t) => t.get(name),
        }
    }

    fn upsert(host: McpHostId, path: &Path, prev: Option<&str>, name: &str, transport: &HostMcpTransport, enabled: bool) -> Result<(), McpInstallError> {
        let mut doc = Self::load_or_empty(host, path)?;
        match &mut doc {
            Self::Json(j) => j.upsert(prev, name, transport, enabled)?,
            Self::Toml(t) => t.upsert(prev, name, transport, enabled)?,
        }
        doc.save()
    }

    fn set_enabled(host: McpHostId, path: &Path, name: &str, enabled: bool) -> Result<HostMcpServer, McpInstallError> {
        let Some(mut doc) = Self::load(host, path)? else {
            return Err(McpInstallError::ServerNotFound { host, name: name.to_owned() });
        };
        let server = match &mut doc {
            Self::Json(j) => j.set_enabled(name, enabled)?,
            Self::Toml(t) => t.set_enabled(name, enabled)?,
        };
        doc.save()?;
        Ok(server)
    }

    fn remove(host: McpHostId, path: &Path, name: &str) -> Result<(), McpInstallError> {
        let Some(mut doc) = Self::load(host, path)? else {
            return Ok(());
        };
        let changed = match &mut doc {
            Self::Json(j) => j.remove(name)?,
            Self::Toml(t) => t.remove(name)?,
        };
        if changed {
            doc.save()?;
        }
        Ok(())
    }

    fn save(&self) -> Result<(), McpInstallError> {
        match self {
            Self::Json(j) => {
                let mut encoded = serde_json::to_string_pretty(&Value::Object(j.root.clone())).map_err(|e| io_err(&j.path, e))?;
                encoded.push('\n');
                write_private_atomic(&j.path, encoded.as_bytes())
            }
            Self::Toml(t) => {
                let mut encoded = t.doc.to_string();
                if !encoded.is_empty() && !encoded.ends_with('\n') {
                    encoded.push('\n');
                }
                write_private_atomic(&t.path, encoded.as_bytes())
            }
        }
    }
}

// ---- JSON host codec (Antigravity, Claude Code, Cursor) ---------------------

struct JsonHostDoc {
    host: McpHostId,
    path: PathBuf,
    root: Map<String, Value>,
}

impl JsonHostDoc {
    fn invalid(&self, msg: impl fmt::Display) -> McpInstallError {
        invalid_cfg(&self.path, msg)
    }

    fn has_root_disabled(&self) -> bool {
        matches!(self.host.spec().format, HostFormat::Json { has_root_disabled: true, .. })
    }

    fn claude_disabled(&self) -> HashSet<String> {
        if !self.has_root_disabled() {
            return HashSet::new();
        }
        self.root
            .get("disabledMcpServers")
            .and_then(Value::as_array)
            .map(|items| items.iter().filter_map(Value::as_str).map(str::to_owned).collect())
            .unwrap_or_default()
    }

    fn clear_claude_disabled(&mut self, name: &str) -> bool {
        if !self.has_root_disabled() {
            return false;
        }
        let Some(Value::Array(arr)) = self.root.get_mut("disabledMcpServers") else {
            return false;
        };
        let before = arr.len();
        arr.retain(|v| v.as_str() != Some(name));
        arr.len() != before
    }

    fn servers(&self) -> Result<Option<&Map<String, Value>>, McpInstallError> {
        match self.root.get("mcpServers") {
            None | Some(Value::Null) => Ok(None),
            Some(Value::Object(map)) => Ok(Some(map)),
            Some(_) => Err(self.invalid("`mcpServers` must be a JSON object")),
        }
    }

    fn servers_mut_existing(&mut self) -> Result<Option<&mut Map<String, Value>>, McpInstallError> {
        match self.root.get_mut("mcpServers") {
            None | Some(Value::Null) => Ok(None),
            Some(Value::Object(map)) => Ok(Some(map)),
            Some(_) => Err(invalid_cfg(&self.path, "`mcpServers` must be a JSON object")),
        }
    }

    fn parse_string_map(&self, field: &str, value: Option<&Value>) -> Result<BTreeMap<String, String>, McpInstallError> {
        let Some(val) = value.filter(|v| !v.is_null()) else {
            return Ok(BTreeMap::new());
        };
        let obj = val.as_object().ok_or_else(|| self.invalid(format!("`{field}` must be a JSON object")))?;
        obj.iter()
            .map(|(k, v)| {
                let s = v.as_str().ok_or_else(|| self.invalid(format!("`{field}.{k}` must be a string")))?;
                Ok((k.clone(), s.to_owned()))
            })
            .collect()
    }

    fn decode_entry(&self, entry: &Value, root_disabled: bool) -> Result<(HostMcpTransport, bool), McpInstallError> {
        let obj = entry.as_object().ok_or_else(|| self.invalid("MCP server entry must be a JSON object"))?;
        let entry_disabled = match (obj.get("disabled"), obj.get("enabled")) {
            (Some(v), _) => v.as_bool().ok_or_else(|| self.invalid("`disabled` must be a JSON boolean"))?,
            (None, Some(v)) => !v.as_bool().ok_or_else(|| self.invalid("`enabled` must be a JSON boolean"))?,
            (None, None) => false,
        };
        let enabled = !entry_disabled && !root_disabled;
        if let Some(command) = obj.get("command").and_then(Value::as_str) {
            let args = match obj.get("args") {
                None | Some(Value::Null) => Vec::new(),
                Some(Value::Array(items)) => items
                    .iter()
                    .map(|item| item.as_str().map(str::to_owned).ok_or_else(|| self.invalid("`args` entries must be strings")))
                    .collect::<Result<Vec<_>, _>>()?,
                Some(_) => return Err(self.invalid("`args` must be a JSON array")),
            };
            let env = self.parse_string_map("env", obj.get("env"))?;
            return Ok((
                HostMcpTransport::Stdio {
                    command: command.to_owned(),
                    args,
                    env,
                },
                enabled,
            ));
        }
        if let Some(url) = ["url", "serverUrl", "httpUrl"].into_iter().find_map(|k| obj.get(k).and_then(Value::as_str)) {
            let headers = self.parse_string_map("headers", obj.get("headers"))?;
            return Ok((
                HostMcpTransport::StreamableHttp {
                    url: url.to_owned(),
                    headers,
                    stateless: false,
                },
                enabled,
            ));
        }
        Err(self.invalid("MCP server entry defines neither `command` nor `url`"))
    }

    fn encode_entry(host: McpHostId, transport: &HostMcpTransport, enabled: bool) -> Value {
        let mut obj = Map::new();
        match transport {
            HostMcpTransport::Stdio { command, args, env } => {
                obj.insert("command".into(), json!(command));
                obj.insert("args".into(), json!(args));
                if !env.is_empty() {
                    obj.insert("env".into(), json!(env));
                }
            }
            HostMcpTransport::StreamableHttp { url, headers, .. } => {
                if let HostFormat::Json { url_key, http_type, .. } = host.spec().format {
                    if let Some(ty) = http_type {
                        obj.insert("type".into(), json!(ty));
                    }
                    obj.insert(url_key.into(), json!(url));
                } else {
                    obj.insert("url".into(), json!(url));
                }
                if !headers.is_empty() {
                    obj.insert("headers".into(), json!(headers));
                }
            }
        }
        if !enabled {
            obj.insert("disabled".into(), Value::Bool(true));
        }
        Value::Object(obj)
    }

    fn list(&self) -> Result<Vec<HostMcpServer>, McpInstallError> {
        let Some(servers) = self.servers()? else {
            return Ok(Vec::new());
        };
        let disabled = self.claude_disabled();
        servers
            .iter()
            .map(|(name, entry)| {
                let (transport, enabled) = self.decode_entry(entry, disabled.contains(name))?;
                Ok(HostMcpServer::new(self.host, name.clone(), transport, enabled, self.path.clone()))
            })
            .collect()
    }

    fn get(&self, name: &str) -> Result<Option<HostMcpTransport>, McpInstallError> {
        let Some(servers) = self.servers()? else {
            return Ok(None);
        };
        let disabled = self.claude_disabled();
        servers
            .get(name)
            .map(|entry| self.decode_entry(entry, disabled.contains(name)).map(|(t, _)| t))
            .transpose()
    }

    fn upsert(&mut self, prev: Option<&str>, name: &str, transport: &HostMcpTransport, enabled: bool) -> Result<(), McpInstallError> {
        if let Some(p) = prev {
            self.clear_claude_disabled(p);
        }
        if enabled {
            self.clear_claude_disabled(name);
        }
        let slot = self.root.entry("mcpServers".to_owned()).or_insert_with(|| Value::Object(Map::new()));
        if slot.is_null() {
            *slot = Value::Object(Map::new());
        }
        let servers = slot
            .as_object_mut()
            .ok_or_else(|| invalid_cfg(&self.path, "`mcpServers` must be a JSON object"))?;
        if let Some(p) = prev {
            servers.remove(p);
        }
        servers.insert(name.to_owned(), Self::encode_entry(self.host, transport, enabled));
        Ok(())
    }

    fn set_enabled(&mut self, name: &str, enabled: bool) -> Result<HostMcpServer, McpInstallError> {
        if enabled {
            self.clear_claude_disabled(name);
        }
        let path = self.path.clone();
        let host = self.host;
        let servers = self
            .servers_mut_existing()?
            .ok_or_else(|| McpInstallError::ServerNotFound { host, name: name.to_owned() })?;
        let entry = servers
            .get_mut(name)
            .ok_or_else(|| McpInstallError::ServerNotFound { host, name: name.to_owned() })?;
        let entry_obj = entry
            .as_object_mut()
            .ok_or_else(|| invalid_cfg(&path, "MCP server entry must be a JSON object"))?;
        entry_obj.remove("enabled");
        if enabled {
            entry_obj.remove("disabled");
        } else {
            entry_obj.insert("disabled".into(), Value::Bool(true));
        }
        let snapshot = entry.clone();
        let (transport, final_enabled) = self.decode_entry(&snapshot, false)?;
        Ok(HostMcpServer::new(host, name, transport, final_enabled, path))
    }

    fn remove(&mut self, name: &str) -> Result<bool, McpInstallError> {
        let removed_disabled = self.clear_claude_disabled(name);
        let removed = self.servers_mut_existing()?.is_some_and(|s| s.remove(name).is_some());
        Ok(removed || removed_disabled)
    }
}

// ---- Comment-preserving TOML codec for Codex (~/.codex/config.toml) --------

struct CodexTomlDoc {
    path: PathBuf,
    doc: DocumentMut,
}

impl CodexTomlDoc {
    fn invalid(&self, msg: impl fmt::Display) -> McpInstallError {
        invalid_cfg(&self.path, msg)
    }

    fn collect_table_strings(path: &Path, field: &str, prefix: &str, table: &dyn TableLike, out: &mut BTreeMap<String, String>) -> Result<(), McpInstallError> {
        for (k, v) in table.iter() {
            let full_key = if prefix.is_empty() { k.to_owned() } else { format!("{prefix}.{k}") };
            if let Some(s) = v.as_str() {
                out.insert(full_key, s.to_owned());
            } else if let Some(sub) = v.as_table_like()
                && v.as_table().is_some_and(Table::is_dotted)
            {
                Self::collect_table_strings(path, field, &full_key, sub, out)?;
            } else {
                return Err(invalid_cfg(path, format!("`{field}.{full_key}` must be a string")));
            }
        }
        Ok(())
    }

    fn collect_string_map(&self, field: &str, item: &Item, out: &mut BTreeMap<String, String>) -> Result<(), McpInstallError> {
        let table = item.as_table_like().ok_or_else(|| self.invalid(format!("`{field}` must be a TOML table")))?;
        Self::collect_table_strings(&self.path, field, "", table, out)
    }

    fn decode_entry(&self, name: &str, entry: &dyn TableLike) -> Result<(HostMcpTransport, bool), McpInstallError> {
        let enabled = match entry.get("enabled") {
            None => true,
            Some(item) => item.as_bool().ok_or_else(|| self.invalid("`enabled` must be a boolean"))?,
        };
        let get_str = |key: &str| -> Result<Option<String>, McpInstallError> {
            entry
                .get(key)
                .map(|i| i.as_str().map(str::to_owned).ok_or_else(|| self.invalid(format!("`{key}` must be a string"))))
                .transpose()
        };
        let command = get_str("command")?;
        let args = match entry.get("args") {
            None => Vec::new(),
            Some(item) => item
                .as_array()
                .ok_or_else(|| self.invalid("`args` must be a TOML array"))?
                .iter()
                .map(|v| v.as_str().map(str::to_owned).ok_or_else(|| self.invalid("`args` entries must be strings")))
                .collect::<Result<Vec<_>, _>>()?,
        };
        let mut env = BTreeMap::new();
        if let Some(item) = entry.get("env") {
            self.collect_string_map("env", item, &mut env)?;
        }
        let url = get_str("url")?;
        let mut headers = BTreeMap::new();
        for key in ["headers", "http_headers"] {
            if let Some(item) = entry.get(key) {
                self.collect_string_map(key, item, &mut headers)?;
            }
        }
        if let Some(command) = command {
            return Ok((HostMcpTransport::Stdio { command, args, env }, enabled));
        }
        if let Some(url) = url {
            return Ok((
                HostMcpTransport::StreamableHttp {
                    url,
                    headers,
                    stateless: false,
                },
                enabled,
            ));
        }
        Err(self.invalid(format!("TOML section `[mcp_servers.{name}]` defines neither `command` nor `url`")))
    }

    fn build_server_table(transport: &HostMcpTransport, enabled: bool) -> Table {
        let mut table = Table::new();
        let insert_map = |parent: &mut Table, key: &str, map: &BTreeMap<String, String>| {
            if !map.is_empty() {
                let mut sub = Table::new();
                for (k, v) in map {
                    sub.insert(k, Item::Value(TomlValue::from(v.as_str())));
                }
                parent.insert(key, Item::Table(sub));
            }
        };
        match transport {
            HostMcpTransport::Stdio { command, args, env } => {
                table.insert("command", Item::Value(TomlValue::from(command.as_str())));
                let arr: Array = args.iter().map(String::as_str).collect();
                table.insert("args", Item::Value(TomlValue::Array(arr)));
                insert_map(&mut table, "env", env);
            }
            HostMcpTransport::StreamableHttp { url, headers, .. } => {
                table.insert("url", Item::Value(TomlValue::from(url.as_str())));
                insert_map(&mut table, "http_headers", headers);
            }
        }
        if !enabled {
            table.insert("enabled", Item::Value(TomlValue::from(false)));
        }
        table
    }

    fn format_snippet(name: &str, transport: &HostMcpTransport) -> String {
        let mut doc = DocumentMut::new();
        let mut servers = Table::new();
        servers.set_implicit(true);
        servers.insert(name, Item::Table(Self::build_server_table(transport, true)));
        doc.insert("mcp_servers", Item::Table(servers));
        doc.to_string().trim_end().to_owned()
    }

    fn servers(&self) -> Result<Option<&dyn TableLike>, McpInstallError> {
        let Some(item) = self.doc.get("mcp_servers") else {
            return Ok(None);
        };
        item.as_table_like().map(Some).ok_or_else(|| self.invalid("`mcp_servers` must be a TOML table"))
    }

    fn list(&self) -> Result<Vec<HostMcpServer>, McpInstallError> {
        let Some(servers) = self.servers()? else {
            return Ok(Vec::new());
        };
        servers
            .iter()
            .map(|(name, item)| {
                let entry = item
                    .as_table_like()
                    .ok_or_else(|| self.invalid(format!("`mcp_servers.{name}` must be a TOML table")))?;
                let (transport, enabled) = self.decode_entry(name, entry)?;
                Ok(HostMcpServer::new(McpHostId::Codex, name, transport, enabled, self.path.clone()))
            })
            .collect()
    }

    fn get(&self, name: &str) -> Result<Option<HostMcpTransport>, McpInstallError> {
        let Some(servers) = self.servers()? else {
            return Ok(None);
        };
        let Some(item) = servers.get(name) else {
            return Ok(None);
        };
        let entry = item
            .as_table_like()
            .ok_or_else(|| self.invalid(format!("`mcp_servers.{name}` must be a TOML table")))?;
        self.decode_entry(name, entry).map(|(t, _)| Some(t))
    }

    fn upsert(&mut self, prev: Option<&str>, name: &str, transport: &HostMcpTransport, enabled: bool) -> Result<(), McpInstallError> {
        let entry = Item::Table(Self::build_server_table(transport, enabled));
        match self.doc.get_mut("mcp_servers") {
            None => {
                let mut servers = Table::new();
                servers.set_implicit(true);
                servers.insert(name, entry);
                self.doc.insert("mcp_servers", Item::Table(servers));
            }
            Some(Item::Table(table)) => {
                if let Some(p) = prev {
                    table.remove(p);
                }
                table.insert(name, entry);
            }
            Some(Item::Value(TomlValue::InlineTable(inline))) => {
                let mut table = inline.clone().into_table();
                if let Some(p) = prev {
                    table.remove(p);
                }
                table.insert(name, entry);
                self.doc.insert("mcp_servers", Item::Table(table));
            }
            Some(_) => return Err(self.invalid("`mcp_servers` must be a TOML table")),
        }
        Ok(())
    }

    fn set_enabled(&mut self, name: &str, enabled: bool) -> Result<HostMcpServer, McpInstallError> {
        let not_found = || McpInstallError::ServerNotFound {
            host: McpHostId::Codex,
            name: name.to_owned(),
        };
        let path = self.path.clone();
        let servers = self
            .doc
            .get_mut("mcp_servers")
            .ok_or_else(not_found)?
            .as_table_like_mut()
            .ok_or_else(|| invalid_cfg(&path, "`mcp_servers` must be a TOML table"))?;
        let entry = servers
            .get_mut(name)
            .ok_or_else(not_found)?
            .as_table_like_mut()
            .ok_or_else(|| invalid_cfg(&path, format!("`mcp_servers.{name}` must be a TOML table")))?;
        if enabled {
            entry.remove("enabled");
        } else {
            entry.insert("enabled", Item::Value(TomlValue::from(false)));
        }
        let (transport, final_enabled) = self.decode_entry(name, self.servers()?.unwrap().get(name).unwrap().as_table_like().unwrap())?;
        Ok(HostMcpServer::new(McpHostId::Codex, name, transport, final_enabled, path))
    }

    fn remove(&mut self, name: &str) -> Result<bool, McpInstallError> {
        let (removed, empty) = match self.doc.get_mut("mcp_servers") {
            None => return Ok(false),
            Some(Item::Table(table)) => (table.remove(name).is_some(), table.is_empty()),
            Some(Item::Value(TomlValue::InlineTable(inline))) => (inline.remove(name).is_some(), inline.is_empty()),
            Some(_) => return Err(self.invalid("`mcp_servers` must be a TOML table")),
        };
        if removed && empty {
            self.doc.remove("mcp_servers");
        }
        Ok(removed)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn stdio_cfg(name: &str, cmd: &str, args: &[&str]) -> HostMcpConfig {
        HostMcpConfig {
            name: name.to_owned(),
            transport: HostMcpTransport::Stdio {
                command: cmd.to_owned(),
                args: args.iter().map(|s| (*s).to_owned()).collect(),
                env: BTreeMap::new(),
            },
        }
    }

    fn with_env(mut cfg: HostMcpConfig, k: &str, v: &str) -> HostMcpConfig {
        if let HostMcpTransport::Stdio { ref mut env, .. } = cfg.transport {
            env.insert(k.to_owned(), v.to_owned());
        }
        cfg
    }

    fn http_cfg(name: &str, url: &str) -> McpServerConfig {
        McpServerConfig::streamable_http(name, url, true)
    }

    #[test]
    fn host_id_parse_and_display_round_trip() {
        for &host in McpHostId::ALL {
            assert_eq!(McpHostId::parse(host.as_str()), Some(host));
            assert_eq!(host.to_string().parse::<McpHostId>().unwrap(), host);
        }
        assert_eq!(McpHostId::parse("agy"), Some(McpHostId::Antigravity));
        assert_eq!(McpHostId::parse("acp:antigravity"), Some(McpHostId::Antigravity));
        assert_eq!(McpHostId::parse("claude-code"), Some(McpHostId::Claude));
        assert_eq!(McpHostId::parse("unknown"), None);
    }

    #[test]
    fn full_lifecycle_across_all_hosts_http_and_legacy_stdio_upgrade() {
        let home = tempfile::tempdir().unwrap();
        let legacy_stdio = with_env(
            stdio_cfg("vibevalley", "/usr/local/bin/vibevalley", &["mcp", "--channel", "alpha"]),
            "VIBEVALLEY_CHANNEL",
            "alpha",
        );
        let desired_http = http_cfg("vibevalley", "http://127.0.0.1:8789/mcp")
            .with_header("Authorization", "Bearer tok-123")
            .with_header("MCP-Protocol-Version", vibevalley_mcp::PROTOCOL_STATELESS);
        let drifted_http = http_cfg("vibevalley", "http://127.0.0.1:8790/mcp")
            .with_header("Authorization", "Bearer tok-123")
            .with_header("MCP-Protocol-Version", vibevalley_mcp::PROTOCOL_STATELESS);

        let initial = list_mcp_hosts_in(home.path(), &desired_http);
        assert_eq!(initial.len(), McpHostId::ALL.len());
        for report in &initial {
            assert_eq!(report.state, McpInstallState::NotInstalled, "host={}", report.id);
            assert!(!report.installed, "host={}", report.id);
            assert!(!report.supports_stdio);
            assert!(report.supports_http);
        }

        for &host in McpHostId::ALL {
            upsert_host_mcp_entry_in(home.path(), host, None, &legacy_stdio, true).unwrap();

            #[cfg(unix)]
            {
                use std::os::unix::fs::PermissionsExt;
                let mode = std::fs::metadata(host.config_path(home.path())).unwrap().permissions().mode() & 0o777;
                assert_eq!(mode, 0o600, "host={host} must write 0600 permissions");
            }

            let mode_drift = mcp_status_in(home.path(), host, &desired_http);
            assert!(
                matches!(mode_drift.state, McpInstallState::Outdated { current: HostMcpTransport::Stdio { .. }, ref reason } if reason.contains("legacy stdio")),
                "host={host} got {:?}",
                mode_drift.state
            );

            let http_installed = install_mcp_host_in(home.path(), host, &desired_http).unwrap();
            assert_eq!(
                http_installed.state,
                McpInstallState::Installed {
                    transport: HostMcpTransport::from_mcp_spec(&desired_http.transport),
                },
                "host={host}"
            );

            let url_drift = mcp_status_in(home.path(), host, &drifted_http);
            assert!(
                matches!(url_drift.state, McpInstallState::Outdated { ref reason, .. } if reason.contains("url differs")),
                "host={host} got {:?}",
                url_drift.state
            );

            let removed = uninstall_mcp_host_in(home.path(), host, "vibevalley").unwrap();
            assert_eq!(removed.state, McpInstallState::NotInstalled, "host={host}");
            assert_eq!(mcp_status_in(home.path(), host, &desired_http).state, McpInstallState::NotInstalled);
        }
    }

    #[test]
    fn preserves_sibling_servers_and_user_settings_in_json_hosts() {
        let home = tempfile::tempdir().unwrap();

        let agy_path = McpHostId::Antigravity.config_path(home.path());
        std::fs::create_dir_all(agy_path.parent().unwrap()).unwrap();
        std::fs::write(
            &agy_path,
            r#"{
  "customFlag": true,
  "mcpServers": {
    "github": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-github"],
      "env": { "GITHUB_TOKEN": "keep-me" }
    }
  }
}
"#,
        )
        .unwrap();

        let claude_path = McpHostId::Claude.config_path(home.path());
        std::fs::write(
            &claude_path,
            r#"{
  "numStartups": 42,
  "projects": { "/work/demo": { "allowedTools": ["Read"] } },
  "mcpServers": {
    "postgres": {
      "type": "http",
      "url": "http://127.0.0.1:9999/mcp",
      "headers": { "X-Custom": "yes" }
    }
  }
}
"#,
        )
        .unwrap();

        let cursor_path = McpHostId::Cursor.config_path(home.path());
        std::fs::create_dir_all(cursor_path.parent().unwrap()).unwrap();
        std::fs::write(
            &cursor_path,
            r#"{
  "mcpServers": {
    "linear": { "url": "https://mcp.linear.app/mcp" }
  }
}
"#,
        )
        .unwrap();

        let vv = http_cfg("vibevalley", "http://127.0.0.1:8789/mcp").with_header("Authorization", "Bearer vv-token");

        for host in [McpHostId::Antigravity, McpHostId::Claude, McpHostId::Cursor] {
            let report = install_mcp_host_in(home.path(), host, &vv).unwrap();
            assert!(matches!(report.state, McpInstallState::Installed { .. }), "host={host}");
        }

        let claude_json: Value = serde_json::from_str(&std::fs::read_to_string(&claude_path).unwrap()).unwrap();
        assert_eq!(claude_json["numStartups"], 42);
        assert_eq!(claude_json["projects"]["/work/demo"]["allowedTools"][0], "Read");
        assert_eq!(claude_json["mcpServers"]["postgres"]["url"], "http://127.0.0.1:9999/mcp");
        assert_eq!(claude_json["mcpServers"]["vibevalley"]["type"], "http");
        assert_eq!(claude_json["mcpServers"]["vibevalley"]["url"], "http://127.0.0.1:8789/mcp");
        assert_eq!(claude_json["mcpServers"]["vibevalley"]["headers"]["Authorization"], "Bearer vv-token");

        for host in [McpHostId::Antigravity, McpHostId::Claude, McpHostId::Cursor] {
            uninstall_mcp_host_in(home.path(), host, "vibevalley").unwrap();
        }

        let agy_after: Value = serde_json::from_str(&std::fs::read_to_string(&agy_path).unwrap()).unwrap();
        assert_eq!(agy_after["customFlag"], true);
        assert_eq!(agy_after["mcpServers"]["github"]["env"]["GITHUB_TOKEN"], "keep-me");
        assert!(agy_after["mcpServers"].get("vibevalley").is_none());

        let claude_after: Value = serde_json::from_str(&std::fs::read_to_string(&claude_path).unwrap()).unwrap();
        assert_eq!(claude_after["numStartups"], 42);
        assert_eq!(claude_after["mcpServers"]["postgres"]["headers"]["X-Custom"], "yes");
        assert!(claude_after["mcpServers"].get("vibevalley").is_none());

        let cursor_after: Value = serde_json::from_str(&std::fs::read_to_string(&cursor_path).unwrap()).unwrap();
        assert_eq!(cursor_after["mcpServers"]["linear"]["url"], "https://mcp.linear.app/mcp");
        assert!(cursor_after["mcpServers"].get("vibevalley").is_none());
    }

    #[test]
    fn preserves_comments_keys_and_sibling_servers_in_codex_toml() {
        let home = tempfile::tempdir().unwrap();
        let codex_path = McpHostId::Codex.config_path(home.path());
        std::fs::create_dir_all(codex_path.parent().unwrap()).unwrap();
        let original = r#"# Top-level Codex preferences
model = "o3"
approval_policy = "on-request"

# Sibling server must stay untouched
[mcp_servers.context7]
command = "npx"
args = [
  "-y",
  "@upstash/context7-mcp",
]

[mcp_servers.context7.env]
API_KEY = "keep-secret"

[profiles.fast]
model = "o4-mini"
"#;
        std::fs::write(&codex_path, original).unwrap();

        let stdio = with_env(
            stdio_cfg("vibevalley", "/usr/local/bin/vibevalley", &["mcp", "--channel", "alpha"]),
            "VIBEVALLEY_CHANNEL",
            "alpha",
        );
        let installed = upsert_host_mcp_entry_in(home.path(), McpHostId::Codex, None, &stdio, true).unwrap();
        assert_eq!(installed.transport, stdio.transport);

        let after_install = std::fs::read_to_string(&codex_path).unwrap();
        assert!(after_install.contains("# Top-level Codex preferences"));
        assert!(after_install.contains("model = \"o3\""));
        assert!(after_install.contains("# Sibling server must stay untouched"));
        assert!(after_install.contains("[mcp_servers.context7]"));
        assert!(after_install.contains("API_KEY = \"keep-secret\""));
        assert!(after_install.contains("[profiles.fast]"));
        assert!(after_install.contains("[mcp_servers.vibevalley]"));
        assert!(after_install.contains("[mcp_servers.vibevalley.env]"));

        let sibling_probe = with_env(stdio_cfg("context7", "npx", &["-y", "@upstash/context7-mcp"]), "API_KEY", "keep-secret");
        assert_eq!(
            read_host_server(McpHostId::Codex, &codex_path, "context7").unwrap(),
            Some(sibling_probe.transport.clone()),
        );

        let http = http_cfg("vibevalley", "http://127.0.0.1:8789/mcp").with_header("Authorization", "Bearer abc");
        let updated = install_mcp_host_in(home.path(), McpHostId::Codex, &http).unwrap();
        assert_eq!(
            updated.state,
            McpInstallState::Installed {
                transport: HostMcpTransport::from_mcp_spec(&http.transport),
            }
        );
        let after_update = std::fs::read_to_string(&codex_path).unwrap();
        assert!(!after_update.contains("[mcp_servers.vibevalley.env]"));
        assert!(after_update.contains("[mcp_servers.vibevalley.http_headers]"));
        assert!(after_update.contains("Authorization = \"Bearer abc\""));

        let removed = uninstall_mcp_host_in(home.path(), McpHostId::Codex, "vibevalley").unwrap();
        assert_eq!(removed.state, McpInstallState::NotInstalled);
        let after_remove = std::fs::read_to_string(&codex_path).unwrap();
        assert!(!after_remove.contains("vibevalley"));
        assert!(after_remove.contains("# Top-level Codex preferences"));
        assert!(after_remove.contains("[mcp_servers.context7]"));
        assert!(after_remove.contains("API_KEY = \"keep-secret\""));
        assert!(after_remove.contains("[profiles.fast]"));
    }

    #[test]
    fn refuses_to_overwrite_corrupt_config_files() {
        let home = tempfile::tempdir().unwrap();
        let claude_path = McpHostId::Claude.config_path(home.path());
        std::fs::write(&claude_path, "{ not valid json").unwrap();

        let cfg = http_cfg("vibevalley", "http://127.0.0.1:8789/mcp");
        let err = install_mcp_host_in(home.path(), McpHostId::Claude, &cfg).unwrap_err();
        assert!(matches!(err, McpInstallError::InvalidConfig { .. }), "{err}");
        assert_eq!(std::fs::read_to_string(&claude_path).unwrap(), "{ not valid json");

        let status = mcp_status_in(home.path(), McpHostId::Claude, &cfg);
        assert!(matches!(status.state, McpInstallState::Unsupported { .. }), "{status:?}");
    }

    #[test]
    fn antigravity_accepts_legacy_server_url_and_flags_drift() {
        let home = tempfile::tempdir().unwrap();
        let agy_path = McpHostId::Antigravity.config_path(home.path());
        std::fs::create_dir_all(agy_path.parent().unwrap()).unwrap();
        std::fs::write(&agy_path, r#"{ "mcpServers": { "vibevalley": { "serverUrl": "http://127.0.0.1:8790/mcp" } } }"#).unwrap();

        let desired = http_cfg("vibevalley", "http://127.0.0.1:8789/mcp");
        let report = mcp_status_in(home.path(), McpHostId::Antigravity, &desired);
        assert!(report.installed);
        assert!(matches!(report.state, McpInstallState::Outdated { ref reason, .. } if reason.contains("url differs")));

        let matching = http_cfg("vibevalley", "http://127.0.0.1:8790/mcp");
        let matched = mcp_status_in(home.path(), McpHostId::Antigravity, &matching);
        assert!(matches!(matched.state, McpInstallState::Installed { .. }));
    }

    #[test]
    fn render_mcp_snippet_formats_json_and_toml_for_each_host() {
        let http = http_cfg("vibevalley", "http://127.0.0.1:8789/mcp");

        let claude_http: Value = serde_json::from_str(&render_mcp_snippet(McpHostId::Claude, &http)).unwrap();
        assert_eq!(claude_http["mcpServers"]["vibevalley"]["type"], "http");
        assert_eq!(claude_http["mcpServers"]["vibevalley"]["url"], "http://127.0.0.1:8789/mcp");

        let cursor_http: Value = serde_json::from_str(&render_mcp_snippet(McpHostId::Cursor, &http)).unwrap();
        assert_eq!(cursor_http["mcpServers"]["vibevalley"]["url"], "http://127.0.0.1:8789/mcp");
        assert!(cursor_http["mcpServers"]["vibevalley"].get("type").is_none());

        let agy_http: Value = serde_json::from_str(&render_mcp_snippet(McpHostId::Antigravity, &http)).unwrap();
        assert_eq!(agy_http["mcpServers"]["vibevalley"]["httpUrl"], "http://127.0.0.1:8789/mcp");

        let codex_http = render_mcp_snippet(McpHostId::Codex, &http);
        assert!(codex_http.contains("[mcp_servers.vibevalley]"));
        assert!(codex_http.contains("url = \"http://127.0.0.1:8789/mcp\""));
    }

    #[test]
    fn codex_toml_handles_multiline_strings_and_preserves_formatting() {
        let home = tempfile::tempdir().unwrap();
        let codex_path = McpHostId::Codex.config_path(home.path());
        std::fs::create_dir_all(codex_path.parent().unwrap()).unwrap();

        let original = r#"# Top comment stays intact
developer_instructions = """
# Not a comment
[mcp_servers.vibevalley]
command = "decoy"
"""

[mcp_servers.other]
command = "python3"
args = ["-c", "print('ok')"]
note = '''
[mcp_servers.vibevalley]
url = "http://127.0.0.1:9999/fake"
'''

[mcp_servers.other.env]
MULTILINE = """
line one
[not.a.table]
line two
"""
"#;
        std::fs::write(&codex_path, original).unwrap();

        let desired = http_cfg("vibevalley", "http://127.0.0.1:8789/mcp").with_header("X-Keep", "line1\nline2\n# keep");
        assert_eq!(mcp_status_in(home.path(), McpHostId::Codex, &desired).state, McpInstallState::NotInstalled);

        let installed = install_mcp_host_in(home.path(), McpHostId::Codex, &desired).unwrap();
        let desired_host = HostMcpTransport::from_mcp_spec(&desired.transport);
        assert_eq!(
            installed.state,
            McpInstallState::Installed {
                transport: desired_host.clone(),
            }
        );

        let after_install = std::fs::read_to_string(&codex_path).unwrap();
        assert!(after_install.contains("# Top comment stays intact"));
        assert!(after_install.contains("command = \"decoy\""));
        assert!(after_install.contains("url = \"http://127.0.0.1:9999/fake\""));
        assert!(after_install.contains("[not.a.table]"));

        assert_eq!(
            mcp_status_in(home.path(), McpHostId::Codex, &desired).state,
            McpInstallState::Installed { transport: desired_host }
        );

        let other = with_env(
            stdio_cfg("other", "python3", &["-c", "print('ok')"]),
            "MULTILINE",
            "line one\n[not.a.table]\nline two\n",
        );
        assert_eq!(read_host_server(McpHostId::Codex, &codex_path, "other").unwrap(), Some(other.transport.clone()));

        let removed = uninstall_mcp_host_in(home.path(), McpHostId::Codex, "vibevalley").unwrap();
        assert_eq!(removed.state, McpInstallState::NotInstalled);
        let after_remove = std::fs::read_to_string(&codex_path).unwrap();
        assert!(after_remove.contains("command = \"decoy\""));
        assert!(after_remove.contains("url = \"http://127.0.0.1:9999/fake\""));
        assert_eq!(read_host_server(McpHostId::Codex, &codex_path, "other").unwrap(), Some(other.transport));
    }

    #[test]
    fn host_mcp_inventory_crud_and_enable_toggle_across_all_four_hosts() {
        let home = tempfile::tempdir().unwrap();

        for &host in McpHostId::ALL {
            assert!(list_host_mcp_servers_in(home.path(), host).unwrap().is_empty(), "host={host}");
        }

        let agy_path = McpHostId::Antigravity.config_path(home.path());
        std::fs::create_dir_all(agy_path.parent().unwrap()).unwrap();
        std::fs::write(
            &agy_path,
            r#"{
  "mcpServers": {
    "linear": { "serverUrl": "https://mcp.linear.app/mcp", "disabled": true },
    "fs": { "command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "/tmp"] }
  }
}"#,
        )
        .unwrap();

        let agy_list = list_host_mcp_servers_in(home.path(), McpHostId::Antigravity).unwrap();
        assert_eq!(agy_list.len(), 2);
        assert_eq!(agy_list[0].name, "fs");
        assert!(agy_list[0].enabled);
        assert_eq!(agy_list[0].config_path, agy_path);
        assert_eq!(agy_list[1].name, "linear");
        assert!(!agy_list[1].enabled);
        assert_eq!(
            agy_list[1].transport,
            HostMcpTransport::StreamableHttp {
                url: "https://mcp.linear.app/mcp".into(),
                headers: BTreeMap::new(),
                stateless: false,
            }
        );

        let claude_path = McpHostId::Claude.config_path(home.path());
        std::fs::write(
            &claude_path,
            r#"{
  "numStartups": 7,
  "disabledMcpServers": ["sentry"],
  "mcpServers": {
    "sentry": { "type": "http", "url": "https://mcp.sentry.dev/mcp" }
  }
}"#,
        )
        .unwrap();
        let claude_list = list_host_mcp_servers_in(home.path(), McpHostId::Claude).unwrap();
        assert_eq!(claude_list.len(), 1);
        assert_eq!(claude_list[0].name, "sentry");
        assert!(!claude_list[0].enabled);

        let enabled_claude = set_host_mcp_server_enabled_in(home.path(), McpHostId::Claude, "sentry", true).unwrap();
        assert!(enabled_claude.enabled);
        let claude_after: Value = serde_json::from_str(&std::fs::read_to_string(&claude_path).unwrap()).unwrap();
        assert_eq!(claude_after["numStartups"], 7);
        assert_eq!(claude_after["disabledMcpServers"], json!([]));

        for &host in McpHostId::ALL {
            let created = upsert_host_mcp_entry_in(
                home.path(),
                host,
                None,
                &with_env(stdio_cfg("context7", "npx", &["-y", "@upstash/context7-mcp"]), "API_KEY", "k1"),
                true,
            )
            .unwrap();
            assert_eq!(created.host, host);
            assert!(created.enabled);

            let disabled = set_host_mcp_server_enabled_in(home.path(), host, "context7", false).unwrap();
            assert!(!disabled.enabled);
            assert!(
                list_host_mcp_servers_in(home.path(), host)
                    .unwrap()
                    .iter()
                    .any(|s| s.name == "context7" && !s.enabled),
                "host={host}"
            );

            let reenabled = set_host_mcp_server_enabled_in(home.path(), host, "context7", true).unwrap();
            assert!(reenabled.enabled);

            let renamed = upsert_host_mcp_server_in(
                home.path(),
                host,
                Some("context7"),
                &http_cfg("context7-http", "https://mcp.context7.com/mcp").with_header("Authorization", "Bearer tok"),
                false,
            )
            .unwrap();
            assert_eq!(renamed.name, "context7-http");
            assert!(!renamed.enabled);

            let listed = list_host_mcp_servers_in(home.path(), host).unwrap();
            assert!(!listed.iter().any(|s| s.name == "context7"), "old name should be gone on {host}");
            let found = listed.iter().find(|s| s.name == "context7-http").expect("renamed server present");
            assert!(!found.enabled);
            assert!(matches!(
                found.transport,
                HostMcpTransport::StreamableHttp { ref url, .. } if url == "https://mcp.context7.com/mcp"
            ));

            remove_host_mcp_server_in(home.path(), host, "context7-http").unwrap();
            assert!(
                !list_host_mcp_servers_in(home.path(), host).unwrap().iter().any(|s| s.name == "context7-http"),
                "removed server must stay absent on {host}"
            );

            let missing_err = set_host_mcp_server_enabled_in(home.path(), host, "does-not-exist", true).unwrap_err();
            assert!(matches!(missing_err, McpInstallError::ServerNotFound { .. }), "{missing_err}");
        }
    }
}
