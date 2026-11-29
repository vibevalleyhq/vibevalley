//! `runtime.mcp.*` & `runtime.mcpServer.*` endpoints delegating host probing and
//! configuration management strictly to OAR (`vibevalley_runtime::oar::mcp_install`).

use std::collections::BTreeMap;
use std::path::PathBuf;

use vibevalley_mcp::McpServerConfig;
use vibevalley_protocol::home::default_port;
use vibevalley_protocol::{
    ApiError, BizCode, McpHostId, McpHostInfo, McpInstallInput, McpInstallStatus, McpListInput, McpListResult, McpServerEntry, McpServerListInput,
    McpServerListResult, McpServerRemoveInput, McpServerSaveInput, McpServerToggleInput, McpServerTransportKind, McpUninstallInput,
};
use vibevalley_runtime::oar::mcp_install::{
    HostMcpConfig, HostMcpServer, HostMcpTransport, McpHostId as OarMcpHostId, McpHostReport, McpInstallError, McpInstallState, cleanup_legacy_global_mcp_host,
    detect_legacy_global_mcp_hosts, host_mcp_config_path, install_project_mcp_host, list_host_mcp_servers, list_project_mcp_hosts, remove_host_mcp_server,
    render_mcp_snippet, resolve_project_repo_root, set_host_mcp_server_enabled, uninstall_project_mcp_host, upsert_host_mcp_entry,
};

use super::Runtime;

const MCP_SERVER_NAME: &str = "vibevalley";

fn to_oar_host(host: McpHostId) -> OarMcpHostId {
    match host {
        McpHostId::Antigravity => OarMcpHostId::Antigravity,
        McpHostId::Claude => OarMcpHostId::Claude,
        McpHostId::Codex => OarMcpHostId::Codex,
        McpHostId::Cursor => OarMcpHostId::Cursor,
    }
}

fn from_oar_host(host: OarMcpHostId) -> McpHostId {
    match host {
        OarMcpHostId::Antigravity => McpHostId::Antigravity,
        OarMcpHostId::Claude => McpHostId::Claude,
        OarMcpHostId::Codex => McpHostId::Codex,
        OarMcpHostId::Cursor => McpHostId::Cursor,
    }
}

fn transport_kind(spec: &HostMcpTransport) -> McpServerTransportKind {
    match spec {
        HostMcpTransport::Stdio { .. } => McpServerTransportKind::Stdio,
        HostMcpTransport::StreamableHttp { .. } => McpServerTransportKind::StreamableHttp,
    }
}

fn map_status(state: McpInstallState) -> McpInstallStatus {
    match state {
        McpInstallState::NotInstalled => McpInstallStatus::NotInstalled,
        McpInstallState::Installed { transport } => McpInstallStatus::Installed {
            transport: transport_kind(&transport),
        },
        McpInstallState::Outdated { current, reason } => McpInstallStatus::Outdated {
            current: transport_kind(&current),
            reason,
        },
        McpInstallState::Unsupported { reason } => McpInstallStatus::Unsupported { reason },
    }
}

fn map_error(err: McpInstallError) -> ApiError {
    let code = match err {
        McpInstallError::InvalidServerName(_) | McpInstallError::UnsupportedTransport { .. } => BizCode::InvalidInput,
        McpInstallError::ServerNotFound { .. } => BizCode::NotFound,
        McpInstallError::NoHomeDir(_) | McpInstallError::InvalidConfig { .. } | McpInstallError::Io { .. } => BizCode::RuntimeRefused,
    };
    ApiError::new(code, err.to_string())
}

fn map_host_server(server: HostMcpServer) -> McpServerEntry {
    let (transport, command, args, env, url, headers) = match server.transport {
        HostMcpTransport::Stdio { command, args, env } => (McpServerTransportKind::Stdio, Some(command), args, env, None, BTreeMap::new()),
        HostMcpTransport::StreamableHttp { url, headers, .. } => {
            (McpServerTransportKind::StreamableHttp, None, Vec::new(), BTreeMap::new(), Some(url), headers)
        }
    };
    McpServerEntry {
        host: from_oar_host(server.host),
        name: server.name,
        transport,
        command,
        args,
        env,
        url,
        headers,
        enabled: server.enabled,
        config_path: server.config_path.to_string_lossy().into_owned(),
    }
}

fn build_server_config(input: &McpServerSaveInput) -> Result<HostMcpConfig, ApiError> {
    let name = input.name.trim();
    if name.is_empty() {
        return Err(ApiError::new(BizCode::InvalidInput, "MCP server name must not be empty"));
    }
    let transport = match input.transport {
        McpServerTransportKind::Stdio => {
            let command = input.command.as_deref().map(str::trim).unwrap_or_default();
            if command.is_empty() {
                return Err(ApiError::new(BizCode::InvalidInput, "stdio command must not be empty"));
            }
            HostMcpTransport::Stdio {
                command: command.to_owned(),
                args: input.args.clone(),
                env: input.env.clone(),
            }
        }
        McpServerTransportKind::StreamableHttp => {
            let url = input.url.as_deref().map(str::trim).unwrap_or_default();
            if url.is_empty() {
                return Err(ApiError::new(BizCode::InvalidInput, "streamableHttp url must not be empty"));
            }
            HostMcpTransport::StreamableHttp {
                url: url.to_owned(),
                headers: input.headers.clone(),
                stateless: false,
            }
        }
    };
    Ok(HostMcpConfig {
        name: name.to_owned(),
        transport,
    })
}

fn build_host_server_list(host: McpHostId) -> Result<McpServerListResult, ApiError> {
    let oar_host = to_oar_host(host);
    let servers = list_host_mcp_servers(oar_host)
        .map_err(map_error)?
        .into_iter()
        .map(map_host_server)
        .collect::<Vec<_>>();
    let config_path = servers
        .first()
        .map(|s| s.config_path.clone())
        .or_else(|| host_mcp_config_path(oar_host).map(|p| p.to_string_lossy().into_owned()));
    Ok(McpServerListResult { host, config_path, servers })
}

fn http_config(http_url: &str) -> McpServerConfig {
    McpServerConfig::streamable_http(MCP_SERVER_NAME, http_url, true)
}

fn map_report(report: McpHostReport, http_cfg: &McpServerConfig) -> McpHostInfo {
    let oar_host = report.id;
    McpHostInfo {
        id: from_oar_host(oar_host),
        label: report.label,
        installed: report.installed,
        config_path: report.config_path.map(|p| p.to_string_lossy().into_owned()),
        project_rel_path: Some(oar_host.project_config_rel_path().to_owned()),
        status: map_status(report.state),
        supports_http: report.supports_http,
        http_snippet: Some(render_mcp_snippet(oar_host, http_cfg)),
    }
}

impl Runtime {
    fn mcp_http_url(&self) -> String {
        self.mcp_url().unwrap_or_else(|| format!("http://127.0.0.1:{}/mcp", default_port()))
    }

    fn resolve_mcp_repo_root(&self, requested: Option<&str>) -> Result<Option<PathBuf>, ApiError> {
        let repos_dir = self
            .config()
            .repo
            .as_ref()
            .map(|r| r.root().to_path_buf())
            .or_else(|| self.config().repos_dir.clone());
        resolve_project_repo_root(repos_dir.as_deref(), requested).map_err(|err| ApiError::new(BizCode::InvalidInput, err.to_string()))
    }

    pub(crate) fn list_mcp_hosts_endpoint(&self, input: McpListInput) -> McpListResult {
        let repo_root = self.resolve_mcp_repo_root(input.repo_path.as_deref()).ok().flatten();
        let http_url = self.mcp_http_url();
        let http_cfg = http_config(&http_url);
        let hosts = list_project_mcp_hosts(repo_root.as_deref(), &http_cfg)
            .into_iter()
            .map(|report| map_report(report, &http_cfg))
            .collect();
        let legacy: Vec<McpHostId> = detect_legacy_global_mcp_hosts(MCP_SERVER_NAME).into_iter().map(from_oar_host).collect();
        McpListResult {
            server_name: MCP_SERVER_NAME.to_owned(),
            http_url: Some(http_url),
            repo_path: repo_root.map(|p| p.to_string_lossy().into_owned()),
            legacy_global_hosts: (!legacy.is_empty()).then_some(legacy),
            hosts,
        }
    }

    pub(crate) fn install_mcp_host_endpoint(&self, input: McpInstallInput) -> std::result::Result<McpHostInfo, ApiError> {
        let repo_root = self
            .resolve_mcp_repo_root(input.repo_path.as_deref())?
            .ok_or_else(|| ApiError::new(BizCode::InvalidInput, "no repository selected or registered for project-scoped MCP install"))?;
        let http_url = self.mcp_http_url();
        let http_cfg = http_config(&http_url);
        let git_exclude = input.git_exclude.unwrap_or(false);
        let report = install_project_mcp_host(&repo_root, to_oar_host(input.host), &http_cfg, git_exclude).map_err(map_error)?;
        Ok(map_report(report, &http_cfg))
    }

    pub(crate) fn uninstall_mcp_host_endpoint(&self, input: McpUninstallInput) -> std::result::Result<McpHostInfo, ApiError> {
        let http_url = self.mcp_http_url();
        let http_cfg = http_config(&http_url);
        if input.cleanup_legacy_global == Some(true) {
            let oar_host = to_oar_host(input.host);
            cleanup_legacy_global_mcp_host(oar_host, MCP_SERVER_NAME).map_err(map_error)?;
            let repo_root = self.resolve_mcp_repo_root(input.repo_path.as_deref()).ok().flatten();
            let report = list_project_mcp_hosts(repo_root.as_deref(), &http_cfg)
                .into_iter()
                .find(|r| r.id == oar_host)
                .expect("all hosts present");
            return Ok(map_report(report, &http_cfg));
        }
        let repo_root = self
            .resolve_mcp_repo_root(input.repo_path.as_deref())?
            .ok_or_else(|| ApiError::new(BizCode::InvalidInput, "no repository selected or registered for project-scoped MCP uninstall"))?;
        let report = uninstall_project_mcp_host(&repo_root, to_oar_host(input.host), MCP_SERVER_NAME).map_err(map_error)?;
        Ok(map_report(report, &http_cfg))
    }

    pub(crate) async fn list_host_mcp_servers_endpoint_async(&self, input: McpServerListInput) -> std::result::Result<McpServerListResult, ApiError> {
        crate::spawn_blocking_traced(move || build_host_server_list(input.host))
            .await
            .map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?
    }

    pub(crate) async fn save_host_mcp_server_endpoint_async(&self, input: McpServerSaveInput) -> std::result::Result<McpServerListResult, ApiError> {
        let config = build_server_config(&input)?;
        let host = input.host;
        let previous_name = input.previous_name.clone();
        let enabled = input.enabled;
        crate::spawn_blocking_traced(move || {
            upsert_host_mcp_entry(to_oar_host(host), previous_name.as_deref(), &config, enabled).map_err(map_error)?;
            build_host_server_list(host)
        })
        .await
        .map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?
    }

    pub(crate) async fn toggle_host_mcp_server_endpoint_async(&self, input: McpServerToggleInput) -> std::result::Result<McpServerListResult, ApiError> {
        let host = input.host;
        let name = input.name;
        let enabled = input.enabled;
        crate::spawn_blocking_traced(move || {
            set_host_mcp_server_enabled(to_oar_host(host), &name, enabled).map_err(map_error)?;
            build_host_server_list(host)
        })
        .await
        .map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?
    }

    pub(crate) async fn remove_host_mcp_server_endpoint_async(&self, input: McpServerRemoveInput) -> std::result::Result<McpServerListResult, ApiError> {
        let host = input.host;
        let name = input.name;
        crate::spawn_blocking_traced(move || {
            remove_host_mcp_server(to_oar_host(host), &name).map_err(map_error)?;
            build_host_server_list(host)
        })
        .await
        .map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?
    }
}
