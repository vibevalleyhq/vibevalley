package domains

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/oar"
	oarmcp "vibevalley.dev/vibevalley/kit/oar/mcp"
)

const mcpServerName = "vibevalley"

func defaultServerMCPPort() uint16 {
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

func mcpHostLabel(h protocol.McpHostId) string {
	switch h {
	case protocol.McpHostIdAntigravity:
		return "Antigravity"
	case protocol.McpHostIdClaude:
		return "Claude Code"
	case protocol.McpHostIdCodex:
		return "Codex"
	case protocol.McpHostIdCursor:
		return "Cursor"
	case protocol.McpHostIdPi:
		return "Pi"
	default:
		return string(h)
	}
}

func toOarMcpHostID(id protocol.McpHostId) oar.McpHostId {
	switch id {
	case protocol.McpHostIdAntigravity:
		return oar.McpHostAntigravity
	case protocol.McpHostIdClaude:
		return oar.McpHostClaude
	case protocol.McpHostIdCodex:
		return oar.McpHostCodex
	case protocol.McpHostIdCursor:
		return oar.McpHostCursor
	case protocol.McpHostIdPi:
		return oar.McpHostPi
	default:
		return oar.McpHostId(id)
	}
}

func fromOarMcpHostID(id oar.McpHostId) protocol.McpHostId {
	switch id {
	case oar.McpHostAntigravity:
		return protocol.McpHostIdAntigravity
	case oar.McpHostClaude:
		return protocol.McpHostIdClaude
	case oar.McpHostCodex:
		return protocol.McpHostIdCodex
	case oar.McpHostCursor:
		return protocol.McpHostIdCursor
	case oar.McpHostPi:
		return protocol.McpHostIdPi
	default:
		return protocol.McpHostId(id)
	}
}

func mapOarTransportKind(spec oar.HostMcpTransport) protocol.McpServerTransportKind {
	if spec.Type == oar.HostTransportStdio {
		return protocol.McpServerTransportKindStdio
	}
	return protocol.McpServerTransportKindStreamableHttp
}

func mapOarMcpInstallStatus(state oar.McpInstallState) protocol.McpInstallStatus {
	switch state.Kind {
	case oar.McpStateInstalled:
		t := protocol.McpServerTransportKindStreamableHttp
		if state.Transport != nil {
			t = mapOarTransportKind(*state.Transport)
		}
		return protocol.McpInstallStatusInstalled(t)
	case oar.McpStateOutdated:
		c := protocol.McpServerTransportKindStreamableHttp
		if state.Current != nil {
			c = mapOarTransportKind(*state.Current)
		}
		return protocol.McpInstallStatusOutdated(c, state.Reason)
	case oar.McpStateUnsupported:
		return protocol.McpInstallStatusUnsupported(state.Reason)
	default:
		return protocol.McpInstallStatusNotInstalled()
	}
}

func mapOarMcpError(err error) *protocol.ApiError {
	if err == nil {
		return nil
	}
	if mie, ok := errors.AsType[*oar.McpInstallError](err); ok {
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

func mapOarHostMcpServer(server oar.HostMcpServer) protocol.McpServerEntry {
	entry := protocol.McpServerEntry{
		Host:       fromOarMcpHostID(server.Host),
		Name:       server.Name,
		Transport:  mapOarTransportKind(server.Transport),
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
			maps.Copy(entry.Env, server.Transport.Env)
		}
	default:
		url := server.Transport.URL
		entry.Url = &url
		if len(server.Transport.Headers) > 0 {
			entry.Headers = make(map[string]string, len(server.Transport.Headers))
			maps.Copy(entry.Headers, server.Transport.Headers)
		}
	}
	return entry
}

func mapOarMcpHostReport(report oar.McpHostReport, httpCfg *oarmcp.McpServerConfig) protocol.McpHostInfo {
	rel := report.ID.ProjectConfigRelPath()
	snippet := oar.RenderMcpSnippet(report.ID, httpCfg)
	return protocol.McpHostInfo{
		Id:             fromOarMcpHostID(report.ID),
		Label:          report.Label,
		Installed:      report.Installed,
		ConfigPath:     report.ConfigPath,
		ProjectRelPath: &rel,
		Status:         mapOarMcpInstallStatus(report.State),
		SupportsHttp:   report.SupportsHTTP,
		HttpSnippet:    &snippet,
	}
}

func (a *AgentService) resolveMcpRepoRoot(requested *string) (*string, *protocol.ApiError) {
	if requested != nil && strings.TrimSpace(*requested) != "" {
		root, err := oar.ResolveProjectRepoRoot(nil, requested)
		if err != nil {
			return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
		}
		return root, nil
	}
	if a.store != nil && strings.TrimSpace(a.store.Home) != "" {
		home := a.store.Home
		return &home, nil
	}
	return nil, nil
}

// SetMCPHTTPURL records the actual bound loopback HTTP URL (e.g. http://127.0.0.1:43123/mcp)
// so host installation configs and discovery endpoints reflect the active listener port.
func (a *AgentService) SetMCPHTTPURL(url string) {
	a.mu.Lock()
	a.mcpURLOverride = strings.TrimSpace(url)
	a.mu.Unlock()
}

func (a *AgentService) mcpHTTPURL() string {
	a.mu.Lock()
	override := a.mcpURLOverride
	a.mu.Unlock()
	if override != "" {
		return override
	}
	return fmt.Sprintf("http://127.0.0.1:%d/mcp", defaultServerMCPPort())
}

func (a *AgentService) mcpHomeDir() string {
	if a.store != nil && strings.TrimSpace(a.store.Home) != "" {
		return a.store.Home
	}
	return env.Home()
}

func (a *AgentService) mcpHTTPConfigForHost(host oar.McpHostId) oarmcp.McpServerConfig {
	cfg := oarmcp.NewStreamableHTTPConfig(mcpServerName, a.mcpHTTPURL(), true)
	if host == oar.McpHostPi {
		cfg = cfg.WithHeader("Authorization", env.MCPAuthHeaderCommand(a.mcpHomeDir()))
	}
	return cfg
}

// McpList returns real installation status of the VibeValley MCP server across supported host clients.
func (a *AgentService) McpList(ctx context.Context, req protocol.McpListInput) protocol.McpListResult {
	_ = ctx
	repoRoot, _ := a.resolveMcpRepoRoot(req.RepoPath)
	httpURL := a.mcpHTTPURL()
	hosts := make([]protocol.McpHostInfo, 0, len(oar.AllMcpHostIds))
	for _, h := range oar.AllMcpHostIds {
		cfg := a.mcpHTTPConfigForHost(h)
		rep := oar.ProjectMcpStatus(repoRoot, h, &cfg)
		hosts = append(hosts, mapOarMcpHostReport(rep, &cfg))
	}
	rawLegacy := oar.DetectLegacyGlobalMcpHosts(mcpServerName)
	var legacy *[]protocol.McpHostId
	if len(rawLegacy) > 0 {
		list := make([]protocol.McpHostId, 0, len(rawLegacy))
		for _, h := range rawLegacy {
			list = append(list, fromOarMcpHostID(h))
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

// McpInstall installs VibeValley MCP into the target host's real project config file.
func (a *AgentService) McpInstall(ctx context.Context, req protocol.McpInstallInput) (protocol.McpListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	repoRoot, apiErr := a.resolveMcpRepoRoot(req.RepoPath)
	if apiErr != nil {
		return protocol.McpListResult{}, apiErr
	}
	if repoRoot == nil {
		return protocol.McpListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "no repository selected for MCP install")
	}
	oarHost := toOarMcpHostID(req.Host)
	httpCfg := a.mcpHTTPConfigForHost(oarHost)
	gitExclude := req.GitExclude != nil && *req.GitExclude
	if _, err := oar.InstallProjectMcpHost(*repoRoot, oarHost, &httpCfg, gitExclude); err != nil {
		return protocol.McpListResult{}, mapOarMcpError(err)
	}
	return a.McpList(ctx, protocol.McpListInput{RepoPath: repoRoot}), nil
}

// McpUninstall removes VibeValley MCP from the target host's real project (or legacy global) config file.
func (a *AgentService) McpUninstall(ctx context.Context, req protocol.McpUninstallInput) (protocol.McpListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	oarHost := toOarMcpHostID(req.Host)
	if req.CleanupLegacyGlobal != nil && *req.CleanupLegacyGlobal {
		if err := oar.CleanupLegacyGlobalMcpHost(oarHost, mcpServerName); err != nil {
			return protocol.McpListResult{}, mapOarMcpError(err)
		}
		return a.McpList(ctx, protocol.McpListInput{RepoPath: req.RepoPath}), nil
	}
	repoRoot, apiErr := a.resolveMcpRepoRoot(req.RepoPath)
	if apiErr != nil {
		return protocol.McpListResult{}, apiErr
	}
	if repoRoot == nil {
		return protocol.McpListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "no repository selected for MCP uninstall")
	}
	if _, err := oar.UninstallProjectMcpHost(*repoRoot, oarHost, mcpServerName); err != nil {
		return protocol.McpListResult{}, mapOarMcpError(err)
	}
	return a.McpList(ctx, protocol.McpListInput{RepoPath: repoRoot}), nil
}

// McpServerList returns configured third-party MCP servers directly from the host's real config file.
func (a *AgentService) McpServerList(ctx context.Context, req protocol.McpServerListInput) (protocol.McpServerListResult, *protocol.ApiError) {
	_ = ctx
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	oarHost := toOarMcpHostID(req.Host)
	rawServers, err := oar.ListHostMcpServers(oarHost)
	if err != nil {
		return protocol.McpServerListResult{}, mapOarMcpError(err)
	}
	servers := make([]protocol.McpServerEntry, 0, len(rawServers))
	for _, s := range rawServers {
		servers = append(servers, mapOarHostMcpServer(s))
	}
	var cfgPath *string
	if len(servers) > 0 && servers[0].ConfigPath != "" {
		p := servers[0].ConfigPath
		cfgPath = &p
	} else if p, ok := oar.HostMcpConfigPath(oarHost); ok {
		cfgPath = &p
	}
	return protocol.McpServerListResult{
		Host:       req.Host,
		ConfigPath: cfgPath,
		Servers:    protocol.NonNilSlice(servers),
	}, nil
}

// McpServerSave creates or updates an MCP server entry in the host's real config file.
func (a *AgentService) McpServerSave(ctx context.Context, req protocol.McpServerSaveInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "mcp server name is required")
	}
	var transport oar.HostMcpTransport
	switch req.Transport {
	case protocol.McpServerTransportKindStdio:
		cmd := ""
		if req.Command != nil {
			cmd = strings.TrimSpace(*req.Command)
		}
		if cmd == "" {
			return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "stdio command must not be empty")
		}
		env := make(map[string]string, len(req.Env))
		maps.Copy(env, req.Env)
		transport = oar.HostMcpTransport{
			Type:    oar.HostTransportStdio,
			Command: cmd,
			Args:    append([]string(nil), req.Args...),
			Env:     env,
		}
	case protocol.McpServerTransportKindStreamableHttp:
		url := ""
		if req.Url != nil {
			url = strings.TrimSpace(*req.Url)
		}
		if url == "" {
			return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "streamableHttp url must not be empty")
		}
		headers := make(map[string]string, len(req.Headers))
		maps.Copy(headers, req.Headers)
		transport = oar.HostMcpTransport{
			Type:    oar.HostTransportStreamableHTTP,
			URL:     url,
			Headers: headers,
		}
	default:
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, fmt.Sprintf("unsupported MCP transport %q", req.Transport))
	}
	cfg := oar.HostMcpConfig{Name: name, Transport: transport}
	if _, err := oar.UpsertHostMcpEntry(toOarMcpHostID(req.Host), req.PreviousName, &cfg, req.Enabled); err != nil {
		return protocol.McpServerListResult{}, mapOarMcpError(err)
	}
	return a.McpServerList(ctx, protocol.McpServerListInput{Host: req.Host})
}

// McpServerToggle toggles enabled state of a configured MCP server entry in the host's real config file.
func (a *AgentService) McpServerToggle(ctx context.Context, req protocol.McpServerToggleInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	if _, err := oar.SetHostMcpServerEnabled(toOarMcpHostID(req.Host), req.Name, req.Enabled); err != nil {
		return protocol.McpServerListResult{}, mapOarMcpError(err)
	}
	return a.McpServerList(ctx, protocol.McpServerListInput{Host: req.Host})
}

// McpServerRemove removes a configured MCP server entry from the host's real config file.
func (a *AgentService) McpServerRemove(ctx context.Context, req protocol.McpServerRemoveInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	if err := oar.RemoveHostMcpServer(toOarMcpHostID(req.Host), req.Name); err != nil {
		return protocol.McpServerListResult{}, mapOarMcpError(err)
	}
	return a.McpServerList(ctx, protocol.McpServerListInput{Host: req.Host})
}
