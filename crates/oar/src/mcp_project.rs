//! Project-scoped local MCP installation, `.git/info/exclude` hygiene, and
//! legacy `$HOME` global config detection & cleanup.

use std::path::{Path, PathBuf};

use serde::Deserialize;
use vibevalley_mcp::McpServerConfig;

use super::{
    HostMcpConfig, McpHostId, McpHostReport, McpInstallError, McpInstallState, current_home_dir, detect_installed, probe_host_report_at, read_host_server,
    read_optional_file, remove_server_at, upsert_host_mcp_entry_at, validate_server_name, write_file_atomic,
};

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct MountedRepoEntry {
    name: String,
    path: PathBuf,
}

fn registered_repos_in(repos_dir: &Path) -> Vec<(String, PathBuf)> {
    let mut out: Vec<(String, PathBuf)> = Vec::new();
    if let Ok(entries) = std::fs::read_dir(repos_dir) {
        for entry in entries.flatten() {
            let path = entry.path();
            let name = entry.file_name().to_string_lossy().into_owned();
            if name.starts_with('.') {
                continue;
            }
            if path.is_dir() {
                out.push((name, std::fs::canonicalize(&path).unwrap_or(path)));
            }
        }
    }
    if let Ok(raw) = std::fs::read_to_string(repos_dir.join(".mounts.json"))
        && let Ok(mounts) = serde_json::from_str::<Vec<MountedRepoEntry>>(&raw)
    {
        for m in mounts {
            let canon = std::fs::canonicalize(&m.path).unwrap_or(m.path);
            if !out.iter().any(|(n, p)| n == &m.name || p == &canon) && canon.is_dir() {
                out.push((m.name, canon));
            }
        }
    }
    out.sort_by(|a, b| a.0.cmp(&b.0));
    out
}

/// Resolves an optional repo hint (registered repo name or filesystem directory) against `repos_dir`.
///
/// When `requested` is omitted or blank, defaults to the first registered repository under `repos_dir`.
pub fn resolve_project_repo_root(repos_dir: Option<&Path>, requested: Option<&str>) -> Result<Option<PathBuf>, McpInstallError> {
    let trimmed = requested.map(str::trim).filter(|s| !s.is_empty());
    if let Some(target) = trimmed {
        if let Some(dir) = repos_dir
            && let Some((_, found)) = registered_repos_in(dir).into_iter().find(|(name, _)| name == target)
        {
            return Ok(Some(found));
        }
        let explicit = PathBuf::from(target);
        if explicit.is_dir() {
            return Ok(Some(std::fs::canonicalize(&explicit).unwrap_or(explicit)));
        }
        return Err(McpInstallError::Io {
            path: explicit,
            message: format!("repository path does not exist: {target}"),
        });
    }
    Ok(repos_dir.and_then(|dir| registered_repos_in(dir).into_iter().next().map(|(_, p)| p)))
}

fn probe_project_host_report(home_dir: Option<&Path>, repo_root: Option<&Path>, host: McpHostId, desired: &HostMcpConfig, probe_system: bool) -> McpHostReport {
    let installed = home_dir.is_some_and(|h| detect_installed(host, h, probe_system));
    let Some(repo) = repo_root else {
        return McpHostReport {
            id: host,
            label: host.label().to_owned(),
            installed,
            config_path: None,
            state: McpInstallState::NotInstalled,
            supports_stdio: host.supports_stdio(),
            supports_http: host.supports_http(),
        };
    };
    let config_path = host.project_config_path(repo);
    probe_host_report_at(host, home_dir, config_path, desired, probe_system)
}

/// Lists all coding-agent MCP hosts checked against project-scoped config files inside `repo_root`.
///
/// Only binary installation checks consult `$HOME` / PATH; project MCP state comes strictly from `repo_root`.
pub fn list_project_mcp_hosts(repo_root: Option<&Path>, desired: &McpServerConfig) -> Vec<McpHostReport> {
    let home_dir = current_home_dir();
    list_project_mcp_hosts_in(home_dir.as_deref(), repo_root, desired, true)
}

/// Hermetic variant of [`list_project_mcp_hosts`] scoped explicitly to `home_dir` and `repo_root`.
pub fn list_project_mcp_hosts_in(home_dir: Option<&Path>, repo_root: Option<&Path>, desired: &McpServerConfig, probe_system: bool) -> Vec<McpHostReport> {
    let desired_host = HostMcpConfig::from(desired);
    McpHostId::ALL
        .iter()
        .map(|&host| probe_project_host_report(home_dir, repo_root, host, &desired_host, probe_system))
        .collect()
}

/// Atomically installs or updates `config` into `host`'s project-scoped config file inside `repo_root`.
///
/// When `git_exclude` is `true`, idempotently appends the config's relative path to `<repo>/.git/info/exclude`.
pub fn install_project_mcp_host(repo_root: &Path, host: McpHostId, config: &McpServerConfig, git_exclude: bool) -> Result<McpHostReport, McpInstallError> {
    let home_dir = current_home_dir();
    install_project_mcp_host_in(home_dir.as_deref(), repo_root, host, config, git_exclude, true)
}

/// Hermetic variant of [`install_project_mcp_host`] scoped explicitly to `home_dir` and `repo_root`.
pub fn install_project_mcp_host_in(
    home_dir: Option<&Path>,
    repo_root: &Path,
    host: McpHostId,
    config: &McpServerConfig,
    git_exclude: bool,
    probe_system: bool,
) -> Result<McpHostReport, McpInstallError> {
    let host_cfg = HostMcpConfig::from(config);
    let config_path = host.project_config_path(repo_root);
    upsert_host_mcp_entry_at(&config_path, host, None, &host_cfg, true)?;
    if git_exclude {
        ensure_git_exclude(repo_root, host.project_config_rel_path())?;
    }
    Ok(probe_project_host_report(home_dir, Some(repo_root), host, &host_cfg, probe_system))
}

/// Atomically removes ONLY `server_name` from `host`'s project-scoped config file inside `repo_root`.
pub fn uninstall_project_mcp_host(repo_root: &Path, host: McpHostId, server_name: &str) -> Result<McpHostReport, McpInstallError> {
    let home_dir = current_home_dir();
    uninstall_project_mcp_host_in(home_dir.as_deref(), repo_root, host, server_name, true)
}

/// Hermetic variant of [`uninstall_project_mcp_host`] scoped explicitly to `home_dir` and `repo_root`.
pub fn uninstall_project_mcp_host_in(
    home_dir: Option<&Path>,
    repo_root: &Path,
    host: McpHostId,
    server_name: &str,
    probe_system: bool,
) -> Result<McpHostReport, McpInstallError> {
    let name = validate_server_name(server_name)?;
    let config_path = host.project_config_path(repo_root);
    remove_server_at(&config_path, host, name)?;
    let probe = HostMcpConfig::from(&McpServerConfig::streamable_http(name, "http://127.0.0.1/mcp", true));
    Ok(probe_project_host_report(home_dir, Some(repo_root), host, &probe, probe_system))
}

/// Detects which `$HOME` global host configs still contain a legacy `server_name` entry.
pub fn detect_legacy_global_mcp_hosts(server_name: &str) -> Vec<McpHostId> {
    let Some(home_dir) = current_home_dir() else {
        return Vec::new();
    };
    detect_legacy_global_mcp_hosts_in(&home_dir, server_name)
}

/// Hermetic variant of [`detect_legacy_global_mcp_hosts`] scoped explicitly to `home_dir`.
pub fn detect_legacy_global_mcp_hosts_in(home_dir: &Path, server_name: &str) -> Vec<McpHostId> {
    let Ok(name) = validate_server_name(server_name) else {
        return Vec::new();
    };
    McpHostId::ALL
        .iter()
        .copied()
        .filter(|&host| {
            let path = host.config_path(home_dir);
            matches!(read_host_server(host, &path, name), Ok(Some(_)))
        })
        .collect()
}

/// Atomically removes ONLY `server_name` from `host`'s legacy `$HOME` global config file.
pub fn cleanup_legacy_global_mcp_host(host: McpHostId, server_name: &str) -> Result<(), McpInstallError> {
    let home_dir = current_home_dir().ok_or(McpInstallError::NoHomeDir(host))?;
    cleanup_legacy_global_mcp_host_in(&home_dir, host, server_name)
}

/// Hermetic variant of [`cleanup_legacy_global_mcp_host`] scoped explicitly to `home_dir`.
pub fn cleanup_legacy_global_mcp_host_in(home_dir: &Path, host: McpHostId, server_name: &str) -> Result<(), McpInstallError> {
    let config_path = host.config_path(home_dir);
    remove_server_at(&config_path, host, server_name)
}

fn resolve_git_dir(repo_root: &Path) -> Option<PathBuf> {
    let dot_git = repo_root.join(".git");
    if dot_git.is_dir() {
        return Some(dot_git);
    }
    if dot_git.is_file()
        && let Ok(content) = std::fs::read_to_string(&dot_git)
        && let Some(raw) = content.lines().find_map(|line| line.trim().strip_prefix("gitdir:"))
    {
        let target = PathBuf::from(raw.trim());
        let resolved = if target.is_absolute() { target } else { repo_root.join(target) };
        if resolved.is_dir() {
            return Some(resolved);
        }
    }
    None
}

/// Idempotently appends `rel_path` into `<repo>/.git/info/exclude` if `repo_root` is a git repo.
///
/// Returns `Ok(true)` if the line was added, `Ok(false)` if already present or `repo_root` has no `.git`.
pub fn ensure_git_exclude(repo_root: &Path, rel_path: &str) -> Result<bool, McpInstallError> {
    let Some(git_dir) = resolve_git_dir(repo_root) else {
        return Ok(false);
    };
    let normalized = rel_path.trim().trim_start_matches("./");
    if normalized.is_empty() {
        return Ok(false);
    }
    let exclude_path = git_dir.join("info").join("exclude");
    let existing = read_optional_file(&exclude_path)?.unwrap_or_default();
    let already_present = existing.lines().any(|line| {
        let trimmed = line.trim().trim_start_matches("./");
        trimmed == normalized || trimmed.strip_prefix('/') == Some(normalized)
    });
    if already_present {
        return Ok(false);
    }

    let mut updated = existing;
    if !updated.is_empty() && !updated.ends_with('\n') {
        updated.push('\n');
    }
    updated.push_str(normalized);
    updated.push('\n');
    write_file_atomic(&exclude_path, updated.as_bytes())?;
    Ok(true)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::mcp_install::{HostMcpTransport, upsert_host_mcp_entry_in};

    fn http_cfg(url: &str) -> McpServerConfig {
        McpServerConfig::streamable_http("vibevalley", url, true)
    }

    #[test]
    fn project_scoped_install_writes_exact_host_paths_and_git_exclude_without_touching_home() {
        let home = tempfile::tempdir().unwrap();
        let repo = tempfile::tempdir().unwrap();
        std::fs::create_dir_all(repo.path().join(".git/info")).unwrap();

        let desired = http_cfg("http://127.0.0.1:8790/mcp");

        // Initially not installed in project, and $HOME stays completely untouched.
        let initial = list_project_mcp_hosts_in(Some(home.path()), Some(repo.path()), &desired, false);
        assert_eq!(initial.len(), McpHostId::ALL.len());
        for report in &initial {
            assert_eq!(report.state, McpInstallState::NotInstalled);
            assert_eq!(report.config_path, Some(report.id.project_config_path(repo.path())));
        }

        // Install into all four hosts with git_exclude=true.
        for &host in McpHostId::ALL {
            let report = install_project_mcp_host_in(Some(home.path()), repo.path(), host, &desired, true, false).unwrap();
            assert_eq!(
                report.state,
                McpInstallState::Installed {
                    transport: HostMcpTransport::from_mcp_spec(&desired.transport),
                },
                "host={host}"
            );
            assert!(
                !host.config_path(home.path()).exists(),
                "$HOME must never be written by project install ({host})"
            );
        }

        // Verify exact schemas on disk inside <repo>.
        let claude: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(repo.path().join(".mcp.json")).unwrap()).unwrap();
        assert_eq!(claude["mcpServers"]["vibevalley"]["type"], "http");
        assert_eq!(claude["mcpServers"]["vibevalley"]["url"], "http://127.0.0.1:8790/mcp");

        let cursor: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(repo.path().join(".cursor/mcp.json")).unwrap()).unwrap();
        assert_eq!(cursor["mcpServers"]["vibevalley"]["url"], "http://127.0.0.1:8790/mcp");
        assert!(cursor["mcpServers"]["vibevalley"].get("type").is_none());

        let codex = std::fs::read_to_string(repo.path().join(".codex/config.toml")).unwrap();
        assert!(codex.contains("[mcp_servers.vibevalley]"));
        assert!(codex.contains("url = \"http://127.0.0.1:8790/mcp\""));

        let agy: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(repo.path().join(".gemini/settings.json")).unwrap()).unwrap();
        assert_eq!(agy["mcpServers"]["vibevalley"]["httpUrl"], "http://127.0.0.1:8790/mcp");

        // Verify .git/info/exclude contains each relative path once, and second install is idempotent.
        install_project_mcp_host_in(Some(home.path()), repo.path(), McpHostId::Claude, &desired, true, false).unwrap();
        let exclude = std::fs::read_to_string(repo.path().join(".git/info/exclude")).unwrap();
        for &host in McpHostId::ALL {
            let rel = host.project_config_rel_path();
            assert_eq!(exclude.lines().filter(|l| l.trim() == rel).count(), 1, "expected 1 exclude line for {rel}");
        }

        // Legacy stdio entry inside project config reports Outdated without crashing.
        let legacy_stdio = HostMcpConfig {
            name: "vibevalley".into(),
            transport: HostMcpTransport::Stdio {
                command: "vibevalley".into(),
                args: vec!["mcp".into()],
                env: Default::default(),
            },
        };
        upsert_json_or_toml_project_stdio(repo.path(), McpHostId::Claude, &legacy_stdio);
        let listed = list_project_mcp_hosts_in(Some(home.path()), Some(repo.path()), &desired, false);
        let claude_report = listed.iter().find(|r| r.id == McpHostId::Claude).unwrap();
        assert!(matches!(claude_report.state, McpInstallState::Outdated { .. }));

        // Uninstall project config removes vibevalley cleanly.
        let removed = uninstall_project_mcp_host_in(Some(home.path()), repo.path(), McpHostId::Claude, "vibevalley", false).unwrap();
        assert_eq!(removed.state, McpInstallState::NotInstalled);
    }

    fn upsert_json_or_toml_project_stdio(repo: &Path, host: McpHostId, cfg: &HostMcpConfig) {
        let path = host.project_config_path(repo);
        crate::mcp_install::upsert_host_mcp_entry_at(&path, host, None, cfg, true).unwrap();
    }

    #[test]
    fn detects_and_cleans_legacy_global_home_entries_without_affecting_siblings() {
        let home = tempfile::tempdir().unwrap();
        let sibling = HostMcpConfig {
            name: "github".into(),
            transport: HostMcpTransport::Stdio {
                command: "npx".into(),
                args: vec!["-y".into(), "@modelcontextprotocol/server-github".into()],
                env: Default::default(),
            },
        };
        let legacy = HostMcpConfig {
            name: "vibevalley".into(),
            transport: HostMcpTransport::Stdio {
                command: "vibevalley".into(),
                args: vec!["mcp".into()],
                env: Default::default(),
            },
        };
        for host in [McpHostId::Claude, McpHostId::Codex] {
            upsert_host_mcp_entry_in(home.path(), host, None, &sibling, true).unwrap();
            upsert_host_mcp_entry_in(home.path(), host, None, &legacy, true).unwrap();
        }

        let detected = detect_legacy_global_mcp_hosts_in(home.path(), "vibevalley");
        assert_eq!(detected, vec![McpHostId::Claude, McpHostId::Codex]);

        for host in detected {
            cleanup_legacy_global_mcp_host_in(home.path(), host, "vibevalley").unwrap();
        }
        assert!(detect_legacy_global_mcp_hosts_in(home.path(), "vibevalley").is_empty());

        // Siblings stay intact.
        assert_eq!(crate::mcp_install::list_host_mcp_servers_in(home.path(), McpHostId::Claude).unwrap().len(), 1);
        assert_eq!(crate::mcp_install::list_host_mcp_servers_in(home.path(), McpHostId::Codex).unwrap().len(), 1);
    }
}
