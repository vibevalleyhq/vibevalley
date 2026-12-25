package agent

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
)

const mcpServerName = "vibevalley"

func (a *Service) defaultMCPPort() uint16 {
	if a.defaultMCPPortVal > 0 {
		return a.defaultMCPPortVal
	}
	return 4317
}

func toOarMcpHostID(id protocol.McpHostId) oar.MCPHostID {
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
		return oar.MCPHostID(id)
	}
}

func fromOarMcpHostID(id oar.MCPHostID) protocol.McpHostId {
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

func mapOarTransportKind(spec oar.HostMCPTransport) protocol.McpServerTransportKind {
	if spec.Type == oar.HostTransportStdio {
		return protocol.McpServerTransportKindStdio
	}
	return protocol.McpServerTransportKindStreamableHttp
}

func mapOarMcpInstallStatus(state oar.MCPInstallState) protocol.McpInstallStatus {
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
	if mie, ok := errors.AsType[*oar.MCPInstallError](err); ok {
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

func mapOarHostMcpServer(server oar.HostMCPServer) protocol.McpServerEntry {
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

func mapOarMcpHostReport(report oar.MCPHostReport, httpCfg *oarmcp.McpServerConfig) protocol.McpHostInfo {
	rel := report.ID.ProjectConfigRelPath()
	snippet := oar.RenderMCPSnippet(report.ID, httpCfg)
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

func (a *Service) resolveMcpRepoRoot(requested *string) (*string, *protocol.ApiError) {
	if requested != nil && strings.TrimSpace(*requested) != "" {
		root, err := oar.ResolveProjectRepoRoot(nil, requested)
		if err != nil {
			return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
		}
		return root, nil
	}
	if strings.TrimSpace(a.home) != "" {
		home := a.home
		return &home, nil
	}
	return nil, nil
}

func (a *Service) mcpHTTPURL() string {
	if a.mcpURL != nil {
		if u := strings.TrimSpace(a.mcpURL()); u != "" {
			return u
		}
	}
	return fmt.Sprintf("http://127.0.0.1:%d/mcp", a.defaultMCPPort())
}

func (a *Service) mcpHomeDir() string {
	return strings.TrimSpace(a.home)
}

func (a *Service) mcpHTTPConfigForHost(host oar.MCPHostID) oarmcp.McpServerConfig {
	cfg := oarmcp.NewStreamableHTTPConfig(mcpServerName, a.mcpHTTPURL(), true)
	if host == oar.McpHostPi && a.mcpAuthHeader != nil {
		if hdr := a.mcpAuthHeader(a.mcpHomeDir()); hdr != "" {
			cfg = cfg.WithHeader("Authorization", hdr)
		}
	}
	return cfg
}

// McpList returns real installation status of the VibeValley MCP server across supported host clients.
func (a *Service) McpList(ctx context.Context, req protocol.McpListInput) protocol.McpListResult {
	_ = ctx
	repoRoot, _ := a.resolveMcpRepoRoot(req.RepoPath)
	httpURL := a.mcpHTTPURL()
	hosts := make([]protocol.McpHostInfo, 0, len(oar.AllMcpHostIds))
	for _, h := range oar.AllMcpHostIds {
		cfg := a.mcpHTTPConfigForHost(h)
		rep := oar.ProjectMCPStatus(repoRoot, h, &cfg)
		hosts = append(hosts, mapOarMcpHostReport(rep, &cfg))
	}
	rawLegacy := oar.DetectLegacyGlobalMCPHosts(mcpServerName)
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
func (a *Service) McpInstall(ctx context.Context, req protocol.McpInstallInput) (protocol.McpListResult, *protocol.ApiError) {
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
	if _, err := oar.InstallProjectMCPHost(*repoRoot, oarHost, &httpCfg, gitExclude); err != nil {
		return protocol.McpListResult{}, mapOarMcpError(err)
	}
	a.bumpDomain(protocol.StampRuntimes)
	return a.McpList(ctx, protocol.McpListInput{RepoPath: repoRoot}), nil
}

// McpUninstall removes VibeValley MCP from the target host's real project (or legacy global) config file.
func (a *Service) McpUninstall(ctx context.Context, req protocol.McpUninstallInput) (protocol.McpListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	oarHost := toOarMcpHostID(req.Host)
	if req.CleanupLegacyGlobal != nil && *req.CleanupLegacyGlobal {
		if err := oar.CleanupLegacyGlobalMCPHost(oarHost, mcpServerName); err != nil {
			return protocol.McpListResult{}, mapOarMcpError(err)
		}
		a.bumpDomain(protocol.StampRuntimes)
		return a.McpList(ctx, protocol.McpListInput{RepoPath: req.RepoPath}), nil
	}
	repoRoot, apiErr := a.resolveMcpRepoRoot(req.RepoPath)
	if apiErr != nil {
		return protocol.McpListResult{}, apiErr
	}
	if repoRoot == nil {
		return protocol.McpListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "no repository selected for MCP uninstall")
	}
	if _, err := oar.UninstallProjectMCPHost(*repoRoot, oarHost, mcpServerName); err != nil {
		return protocol.McpListResult{}, mapOarMcpError(err)
	}
	a.bumpDomain(protocol.StampRuntimes)
	return a.McpList(ctx, protocol.McpListInput{RepoPath: repoRoot}), nil
}

// McpServerList returns configured third-party MCP servers directly from the host's real config file.
func (a *Service) McpServerList(ctx context.Context, req protocol.McpServerListInput) (protocol.McpServerListResult, *protocol.ApiError) {
	_ = ctx
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	oarHost := toOarMcpHostID(req.Host)
	rawServers, err := oar.ListHostMCPServers(oarHost)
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
	} else if p, ok := oar.HostMCPConfigPath(oarHost); ok {
		cfgPath = &p
	}
	return protocol.McpServerListResult{
		Host:       req.Host,
		ConfigPath: cfgPath,
		Servers:    protocol.NonNilSlice(servers),
	}, nil
}

// McpServerSave creates or updates an MCP server entry in the host's real config file.
func (a *Service) McpServerSave(ctx context.Context, req protocol.McpServerSaveInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "mcp server name is required")
	}
	var transport oar.HostMCPTransport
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
		transport = oar.HostMCPTransport{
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
		transport = oar.HostMCPTransport{
			Type:    oar.HostTransportStreamableHTTP,
			URL:     url,
			Headers: headers,
		}
	default:
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, fmt.Sprintf("unsupported MCP transport %q", req.Transport))
	}
	cfg := oar.HostMCPConfig{Name: name, Transport: transport}
	if _, err := oar.UpsertHostMCPEntry(toOarMcpHostID(req.Host), req.PreviousName, &cfg, req.Enabled); err != nil {
		return protocol.McpServerListResult{}, mapOarMcpError(err)
	}
	a.bumpDomain(protocol.StampRuntimes)
	return a.McpServerList(ctx, protocol.McpServerListInput{Host: req.Host})
}

// McpServerToggle toggles enabled state of a configured MCP server entry in the host's real config file.
func (a *Service) McpServerToggle(ctx context.Context, req protocol.McpServerToggleInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	if _, err := oar.SetHostMCPServerEnabled(toOarMcpHostID(req.Host), req.Name, req.Enabled); err != nil {
		return protocol.McpServerListResult{}, mapOarMcpError(err)
	}
	a.bumpDomain(protocol.StampRuntimes)
	return a.McpServerList(ctx, protocol.McpServerListInput{Host: req.Host})
}

// McpServerRemove removes a configured MCP server entry from the host's real config file.
func (a *Service) McpServerRemove(ctx context.Context, req protocol.McpServerRemoveInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	if err := oar.RemoveHostMCPServer(toOarMcpHostID(req.Host), req.Name); err != nil {
		return protocol.McpServerListResult{}, mapOarMcpError(err)
	}
	a.bumpDomain(protocol.StampRuntimes)
	return a.McpServerList(ctx, protocol.McpServerListInput{Host: req.Host})
}
