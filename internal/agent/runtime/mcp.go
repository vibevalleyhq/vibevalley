package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/oar"
	oarmcp "vibevalley.dev/vibevalley/kit/oar/mcp"
)

const mcpServerName = "vibevalley"

func defaultMCPPort() uint16 {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("VIBEVALLEY_CHANNEL"))) {
	case "beta":
		return 8788
	case "alpha":
		return 8789
	case "dev":
		return 8790
	default:
		return 8787
	}
}

func toOarMcpHost(id protocol.McpHostId) oar.McpHostId {
	switch id {
	case protocol.McpHostIdAntigravity:
		return oar.McpHostAntigravity
	case protocol.McpHostIdClaude:
		return oar.McpHostClaude
	case protocol.McpHostIdCodex:
		return oar.McpHostCodex
	case protocol.McpHostIdCursor:
		return oar.McpHostCursor
	default:
		return oar.McpHostId(id)
	}
}

func fromOarMcpHost(id oar.McpHostId) protocol.McpHostId {
	switch id {
	case oar.McpHostAntigravity:
		return protocol.McpHostIdAntigravity
	case oar.McpHostClaude:
		return protocol.McpHostIdClaude
	case oar.McpHostCodex:
		return protocol.McpHostIdCodex
	case oar.McpHostCursor:
		return protocol.McpHostIdCursor
	default:
		return protocol.McpHostId(id)
	}
}

func mapTransportKind(spec oar.HostMcpTransport) protocol.McpServerTransportKind {
	if spec.Type == oar.HostTransportStdio {
		return protocol.McpServerTransportKindStdio
	}
	return protocol.McpServerTransportKindStreamableHttp
}

func mapMcpInstallStatus(state oar.McpInstallState) protocol.McpInstallStatus {
	switch state.Kind {
	case oar.McpStateInstalled:
		t := protocol.McpServerTransportKindStreamableHttp
		if state.Transport != nil {
			t = mapTransportKind(*state.Transport)
		}
		return protocol.McpInstallStatusInstalled(t)
	case oar.McpStateOutdated:
		c := protocol.McpServerTransportKindStreamableHttp
		if state.Current != nil {
			c = mapTransportKind(*state.Current)
		}
		return protocol.McpInstallStatusOutdated(c, state.Reason)
	case oar.McpStateUnsupported:
		return protocol.McpInstallStatusUnsupported(state.Reason)
	default:
		return protocol.McpInstallStatusNotInstalled()
	}
}

func mapMcpInstallError(err error) *protocol.ApiError {
	if err == nil {
		return nil
	}
	var mie *oar.McpInstallError
	if errors.As(err, &mie) {
		switch mie.Kind {
		case oar.McpErrInvalidServerName, oar.McpErrUnsupportedTransport:
			return protocol.NewApiError(protocol.BizCodeInvalidInput, mie.Error())
		case oar.McpErrServerNotFound:
			return protocol.NewApiError(protocol.BizCodeNotFound, mie.Error())
		default:
			return protocol.NewApiError(protocol.BizCodeRuntimeRefused, mie.Error())
		}
	}
	return protocol.NewApiError(protocol.BizCodeRuntimeRefused, err.Error())
}

func mapHostMcpServer(server oar.HostMcpServer) protocol.McpServerEntry {
	entry := protocol.McpServerEntry{
		Host:       fromOarMcpHost(server.Host),
		Name:       server.Name,
		Transport:  mapTransportKind(server.Transport),
		Args:       []string{},
		Env:        map[string]string{},
		Headers:    map[string]string{},
		Enabled:    server.Enabled,
		ConfigPath: server.ConfigPath,
	}
	switch server.Transport.Type {
	case oar.HostTransportStdio:
		cmd := server.Transport.Command
		entry.Command = &cmd
		if len(server.Transport.Args) > 0 {
			entry.Args = append([]string(nil), server.Transport.Args...)
		}
		if len(server.Transport.Env) > 0 {
			entry.Env = make(map[string]string, len(server.Transport.Env))
			for k, v := range server.Transport.Env {
				entry.Env[k] = v
			}
		}
	default:
		url := server.Transport.URL
		entry.Url = &url
		if len(server.Transport.Headers) > 0 {
			entry.Headers = make(map[string]string, len(server.Transport.Headers))
			for k, v := range server.Transport.Headers {
				entry.Headers[k] = v
			}
		}
	}
	return entry
}

func buildHostMcpConfig(input protocol.McpServerSaveInput) (oar.HostMcpConfig, *protocol.ApiError) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return oar.HostMcpConfig{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "MCP server name must not be empty")
	}
	var transport oar.HostMcpTransport
	switch input.Transport {
	case protocol.McpServerTransportKindStdio:
		cmd := ""
		if input.Command != nil {
			cmd = strings.TrimSpace(*input.Command)
		}
		if cmd == "" {
			return oar.HostMcpConfig{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "stdio command must not be empty")
		}
		env := make(map[string]string, len(input.Env))
		for k, v := range input.Env {
			env[k] = v
		}
		transport = oar.HostMcpTransport{
			Type:    oar.HostTransportStdio,
			Command: cmd,
			Args:    append([]string(nil), input.Args...),
			Env:     env,
		}
	case protocol.McpServerTransportKindStreamableHttp:
		url := ""
		if input.Url != nil {
			url = strings.TrimSpace(*input.Url)
		}
		if url == "" {
			return oar.HostMcpConfig{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "streamableHttp url must not be empty")
		}
		headers := make(map[string]string, len(input.Headers))
		for k, v := range input.Headers {
			headers[k] = v
		}
		transport = oar.HostMcpTransport{
			Type:      oar.HostTransportStreamableHTTP,
			URL:       url,
			Headers:   headers,
			Stateless: false,
		}
	default:
		return oar.HostMcpConfig{}, protocol.NewApiError(protocol.BizCodeInvalidInput, fmt.Sprintf("unsupported MCP transport %q", input.Transport))
	}
	return oar.HostMcpConfig{
		Name:      name,
		Transport: transport,
	}, nil
}

func buildHostServerList(host protocol.McpHostId) (protocol.McpServerListResult, *protocol.ApiError) {
	oarHost := toOarMcpHost(host)
	rawServers, err := oar.ListHostMcpServers(oarHost)
	if err != nil {
		return protocol.McpServerListResult{}, mapMcpInstallError(err)
	}
	servers := make([]protocol.McpServerEntry, 0, len(rawServers))
	for _, s := range rawServers {
		servers = append(servers, mapHostMcpServer(s))
	}
	var cfgPath *string
	if len(servers) > 0 && servers[0].ConfigPath != "" {
		p := servers[0].ConfigPath
		cfgPath = &p
	} else if p, ok := oar.HostMcpConfigPath(oarHost); ok {
		cfgPath = &p
	}
	return protocol.McpServerListResult{
		Host:       host,
		ConfigPath: cfgPath,
		Servers:    servers,
	}, nil
}

func mcpHTTPConfig(httpURL string) oarmcp.McpServerConfig {
	return oarmcp.NewStreamableHTTPConfig(mcpServerName, httpURL, true)
}

func mapMcpHostReport(report oar.McpHostReport, httpCfg *oarmcp.McpServerConfig) protocol.McpHostInfo {
	rel := report.ID.ProjectConfigRelPath()
	snippet := oar.RenderMcpSnippet(report.ID, httpCfg)
	return protocol.McpHostInfo{
		Id:             fromOarMcpHost(report.ID),
		Label:          report.Label,
		Installed:      report.Installed,
		ConfigPath:     report.ConfigPath,
		ProjectRelPath: &rel,
		Status:         mapMcpInstallStatus(report.State),
		SupportsHttp:   report.SupportsHTTP,
		HttpSnippet:    &snippet,
	}
}

func (r *Runtime) mcpHTTPURL() string {
	if u := r.engine.MCPURL(); u != "" {
		return u
	}
	return fmt.Sprintf("http://127.0.0.1:%d/mcp", defaultMCPPort())
}

func (r *Runtime) resolveMCPRepoRoot(requested *string) (*string, *protocol.ApiError) {
	cfg := r.Config()
	var reposDir *string
	if cfg.Repo != nil && cfg.Repo.Root() != "" {
		root := cfg.Repo.Root()
		reposDir = &root
	} else if cfg.ReposDir != "" {
		dir := cfg.ReposDir
		reposDir = &dir
	}
	root, err := oar.ResolveProjectRepoRoot(reposDir, requested)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	return root, nil
}

// ListMcpHostsEndpoint implements `runtime.mcp.list`.
func (r *Runtime) ListMcpHostsEndpoint(input protocol.McpListInput) protocol.McpListResult {
	repoRoot, _ := r.resolveMCPRepoRoot(input.RepoPath)
	httpURL := r.mcpHTTPURL()
	httpCfg := mcpHTTPConfig(httpURL)
	reports := oar.ListProjectMcpHosts(repoRoot, &httpCfg)
	hosts := make([]protocol.McpHostInfo, 0, len(reports))
	for _, rep := range reports {
		hosts = append(hosts, mapMcpHostReport(rep, &httpCfg))
	}
	rawLegacy := oar.DetectLegacyGlobalMcpHosts(mcpServerName)
	var legacy *[]protocol.McpHostId
	if len(rawLegacy) > 0 {
		list := make([]protocol.McpHostId, 0, len(rawLegacy))
		for _, h := range rawLegacy {
			list = append(list, fromOarMcpHost(h))
		}
		legacy = &list
	}
	return protocol.McpListResult{
		ServerName:        mcpServerName,
		HttpUrl:           &httpURL,
		RepoPath:          repoRoot,
		LegacyGlobalHosts: legacy,
		Hosts:             hosts,
	}
}

// InstallMcpHostEndpoint implements `runtime.mcp.install`.
func (r *Runtime) InstallMcpHostEndpoint(input protocol.McpInstallInput) (protocol.McpHostInfo, *protocol.ApiError) {
	repoRoot, apiErr := r.resolveMCPRepoRoot(input.RepoPath)
	if apiErr != nil {
		return protocol.McpHostInfo{}, apiErr
	}
	if repoRoot == nil {
		return protocol.McpHostInfo{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "no repository selected or registered for project-scoped MCP install")
	}
	httpURL := r.mcpHTTPURL()
	httpCfg := mcpHTTPConfig(httpURL)
	gitExclude := input.GitExclude != nil && *input.GitExclude
	report, err := oar.InstallProjectMcpHost(*repoRoot, toOarMcpHost(input.Host), &httpCfg, gitExclude)
	if err != nil {
		return protocol.McpHostInfo{}, mapMcpInstallError(err)
	}
	return mapMcpHostReport(report, &httpCfg), nil
}

// UninstallMcpHostEndpoint implements `runtime.mcp.uninstall`.
func (r *Runtime) UninstallMcpHostEndpoint(input protocol.McpUninstallInput) (protocol.McpHostInfo, *protocol.ApiError) {
	httpURL := r.mcpHTTPURL()
	httpCfg := mcpHTTPConfig(httpURL)
	oarHost := toOarMcpHost(input.Host)
	if input.CleanupLegacyGlobal != nil && *input.CleanupLegacyGlobal {
		if err := oar.CleanupLegacyGlobalMcpHost(oarHost, mcpServerName); err != nil {
			return protocol.McpHostInfo{}, mapMcpInstallError(err)
		}
		repoRoot, _ := r.resolveMCPRepoRoot(input.RepoPath)
		for _, rep := range oar.ListProjectMcpHosts(repoRoot, &httpCfg) {
			if rep.ID == oarHost {
				return mapMcpHostReport(rep, &httpCfg), nil
			}
		}
		return protocol.McpHostInfo{}, protocol.NewApiError(protocol.BizCodeInternalError, "MCP host missing from report list")
	}
	repoRoot, apiErr := r.resolveMCPRepoRoot(input.RepoPath)
	if apiErr != nil {
		return protocol.McpHostInfo{}, apiErr
	}
	if repoRoot == nil {
		return protocol.McpHostInfo{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "no repository selected or registered for project-scoped MCP uninstall")
	}
	report, err := oar.UninstallProjectMcpHost(*repoRoot, oarHost, mcpServerName)
	if err != nil {
		return protocol.McpHostInfo{}, mapMcpInstallError(err)
	}
	return mapMcpHostReport(report, &httpCfg), nil
}

// ListHostMcpServers implements `runtime.mcpServer.list`.
func (r *Runtime) ListHostMcpServers(ctx context.Context, input protocol.McpServerListInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if err := ctx.Err(); err != nil {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return buildHostServerList(input.Host)
}

// SaveHostMcpServerEndpoint implements `runtime.mcpServer.save`.
func (r *Runtime) SaveHostMcpServerEndpoint(ctx context.Context, input protocol.McpServerSaveInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if err := ctx.Err(); err != nil {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	cfg, apiErr := buildHostMcpConfig(input)
	if apiErr != nil {
		return protocol.McpServerListResult{}, apiErr
	}
	if _, err := oar.UpsertHostMcpEntry(toOarMcpHost(input.Host), input.PreviousName, &cfg, input.Enabled); err != nil {
		return protocol.McpServerListResult{}, mapMcpInstallError(err)
	}
	return buildHostServerList(input.Host)
}

// ToggleHostMcpServerEndpoint implements `runtime.mcpServer.toggle`.
func (r *Runtime) ToggleHostMcpServerEndpoint(ctx context.Context, input protocol.McpServerToggleInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if err := ctx.Err(); err != nil {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := oar.SetHostMcpServerEnabled(toOarMcpHost(input.Host), input.Name, input.Enabled); err != nil {
		return protocol.McpServerListResult{}, mapMcpInstallError(err)
	}
	return buildHostServerList(input.Host)
}

// RemoveHostMcpServerEndpoint implements `runtime.mcpServer.remove`.
func (r *Runtime) RemoveHostMcpServerEndpoint(ctx context.Context, input protocol.McpServerRemoveInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if err := ctx.Err(); err != nil {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := oar.RemoveHostMcpServer(toOarMcpHost(input.Host), input.Name); err != nil {
		return protocol.McpServerListResult{}, mapMcpInstallError(err)
	}
	return buildHostServerList(input.Host)
}
