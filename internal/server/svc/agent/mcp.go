package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

const mcpServerName = "vibevalley"

func defaultServerMCPPort() uint16 {
	return uint16(env.DefaultPort())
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
	return fmt.Sprintf("http://127.0.0.1:%d/mcp", defaultServerMCPPort())
}

func (a *Service) mcpHomeDir() string {
	if strings.TrimSpace(a.home) != "" {
		return a.home
	}
	return env.Home()
}

func (a *Service) mcpHTTPConfigForHost(host oar.McpHostId) oarmcp.McpServerConfig {
	cfg := oarmcp.NewStreamableHTTPConfig(mcpServerName, a.mcpHTTPURL(), true)
	if host == oar.McpHostPi {
		cfg = cfg.WithHeader("Authorization", env.MCPAuthHeaderCommand(a.mcpHomeDir()))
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
	if _, err := oar.InstallProjectMcpHost(*repoRoot, oarHost, &httpCfg, gitExclude); err != nil {
		return protocol.McpListResult{}, mapOarMcpError(err)
	}
	return a.McpList(ctx, protocol.McpListInput{RepoPath: repoRoot}), nil
}

// McpUninstall removes VibeValley MCP from the target host's real project (or legacy global) config file.
func (a *Service) McpUninstall(ctx context.Context, req protocol.McpUninstallInput) (protocol.McpListResult, *protocol.ApiError) {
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
func (a *Service) McpServerList(ctx context.Context, req protocol.McpServerListInput) (protocol.McpServerListResult, *protocol.ApiError) {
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
func (a *Service) McpServerSave(ctx context.Context, req protocol.McpServerSaveInput) (protocol.McpServerListResult, *protocol.ApiError) {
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
func (a *Service) McpServerToggle(ctx context.Context, req protocol.McpServerToggleInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	if _, err := oar.SetHostMcpServerEnabled(toOarMcpHostID(req.Host), req.Name, req.Enabled); err != nil {
		return protocol.McpServerListResult{}, mapOarMcpError(err)
	}
	return a.McpServerList(ctx, protocol.McpServerListInput{Host: req.Host})
}

// McpServerRemove removes a configured MCP server entry from the host's real config file.
func (a *Service) McpServerRemove(ctx context.Context, req protocol.McpServerRemoveInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	if err := oar.RemoveHostMcpServer(toOarMcpHostID(req.Host), req.Name); err != nil {
		return protocol.McpServerListResult{}, mapOarMcpError(err)
	}
	return a.McpServerList(ctx, protocol.McpServerListInput{Host: req.Host})
}

func (a *Service) bindCrewHooks() {
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return
	}
	live.SetCrewHooks(
		func(sessionID string) {
			a.persistLiveCrewSnapshot(context.Background(), sessionID)
			a.notifySessionEvent(sessionID)
		},
		func(sessionID string, reports []sessionmodel.SubagentReport) {
			a.deliverIdleSubagentReports(context.Background(), sessionID, reports)
		},
	)
}

func (a *Service) persistLiveCrewSnapshot(ctx context.Context, sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || a.sessionRepo == nil {
		return
	}
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return
	}
	if snap := live.CrewSnapshot(sid); snap != nil {
		_ = a.sessionRepo.PutCrew(ctx, sid, snap)
	}
}

func (a *Service) deliverIdleSubagentReports(ctx context.Context, sessionID string, reports []sessionmodel.SubagentReport) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || len(reports) == 0 || a.sessionRepo == nil {
		return
	}
	a.mu.Lock()
	live, fake := a.liveRuntime, a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil && live.HasActiveTurn(sid) {
		return
	}
	cfg, _ := a.sessionRepo.Config(ctx, sid)
	runID := core.PrefixedID("run")
	var lastSeq int64
	prompts := make([]string, 0, len(reports))
	for _, rep := range reports {
		prompts = append(prompts, rep.FormatWakeupPrompt())
	}
	wakeupPrompt := strings.Join(prompts, "\n\n")

	s, err := a.sessionRepo.AppendTurn(ctx, sid, "", func(s *protocol.Session, seq int64) ([]protocol.SessionEvent, error) {
		if s.Phase.Tag == protocol.PhaseKindClosed {
			return nil, protocol.NewApiError(protocol.BizCodeSessionRefused, "session is closed")
		}
		now := a.nowMS()
		batch := make([]protocol.SessionEvent, 0, len(reports)+2)
		for i, rep := range reports {
			cp := rep
			evSeq := seq + int64(i)
			lastSeq = evSeq
			ev := protocol.NewSessionEvent(evSeq, 1, now+int64(i), protocol.SessionEventTypeSubagentReport, cp.Body)
			ev.Run = &runID
			ev.SubagentReport = &cp
			batch = append(batch, ev)
		}
		s.Runs++
		s.Phase = protocol.NewPhaseWorking(now, protocol.SessionActionThinking, "working")
		if fake != nil {
			reply := fake.NextReply()
			assistEv := protocol.NewSessionEvent(lastSeq+1, 1, now+int64(len(reports)), protocol.SessionEventTypeAssistantMessage, reply)
			endEv := protocol.NewSessionEvent(lastSeq+2, 1, now+int64(len(reports))+1, protocol.SessionEventTypeRunEnd, string(protocol.OutcomeCompleted))
			assistEv.Run, endEv.Run = &runID, &runID
			batch = append(batch, assistEv, endEv)
			if reply != "" {
				s.Phase = protocol.NewPhaseResting()
				s.LastRun = &protocol.LastRun{Outcome: protocol.OutcomeCompleted, Summary: reply, At: now}
			}
		}
		return batch, nil
	})
	if err != nil || s == nil {
		return
	}
	a.notifySessionEvent(sid)
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	if live != nil && fake == nil {
		a.startLiveTurn(ctx, live, s, cfg, runID, lastSeq, wakeupPrompt, nil)
	}
}

// CrewMcpToolDefs returns the 8 canonical upstream `oar mcp` Crew delegation tool schemas.
func (a *Service) CrewMcpToolDefs() []oarmcp.ToolDef {
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return nil
	}
	return live.CrewMcpToolDefs()
}

// CallCrewMcpTool invokes one of the 8 `oar mcp` Crew delegation tools bound to sessionID.
func (a *Service) CallCrewMcpTool(
	ctx context.Context,
	sessionID string,
	toolName string,
	args json.RawMessage,
) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return oarmcp.ErrorToolResult("live runtime bridge unavailable"), nil
	}
	var fallbackCwd string
	sid := strings.TrimSpace(sessionID)
	if sid != "" && a.sessionRepo != nil {
		if sess, err := a.sessionRepo.Get(ctx, sid); err == nil && sess != nil && sess.Cwd != nil {
			fallbackCwd = strings.TrimSpace(*sess.Cwd)
		}
	}
	res, rpcErr := live.CallCrewMcpTool(ctx, sid, fallbackCwd, toolName, args)
	a.persistLiveCrewSnapshot(ctx, sid)
	return res, rpcErr
}

func (a *Service) resolveCrewSnapshot(ctx context.Context, sessionID string) *protocol.SessionCrewSnapshot {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return nil
	}
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live != nil {
		if snap := live.CrewSnapshot(sid); snap != nil {
			return snap
		}
	}
	if a.sessionRepo != nil {
		if persisted, err := a.sessionRepo.GetCrew(ctx, sid); err == nil && persisted != nil && len(persisted.Members) > 0 {
			return persisted
		}
	}
	return nil
}

// SessionCrew returns the live or persisted heterogeneous OAR Crew roster for req.Id.
func (a *Service) SessionCrew(ctx context.Context, req protocol.SessionCrewInput) (protocol.SessionCrewSnapshot, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionCrewSnapshot{}, apiErr
	}
	if snap := a.resolveCrewSnapshot(ctx, req.Id); snap != nil {
		return *snap, nil
	}
	return protocol.SessionCrewSnapshot{
		MaxConcurrent: 4,
		Members:       []sessionmodel.CrewMemberItem{},
	}, nil
}

// SessionCrewSend steers or sends a follow-up message to a spawned Crew subagent on req.Id.
func (a *Service) SessionCrewSend(ctx context.Context, req protocol.SessionCrewSendInput) (protocol.SessionCrewSendResult, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionCrewSendResult{}, apiErr
	}
	if strings.TrimSpace(req.MemberId) == "" || strings.TrimSpace(req.Message) == "" {
		return protocol.SessionCrewSendResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "memberId and message are required")
	}
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return protocol.SessionCrewSendResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "live runtime bridge unavailable")
	}
	res, err := live.CrewSend(ctx, req.Id, req.MemberId, req.Message, req.Mode)
	if err != nil {
		return protocol.SessionCrewSendResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	a.persistLiveCrewSnapshot(ctx, req.Id)
	a.notifySessionEvent(req.Id)
	return res, nil
}

// SessionCrewStop interrupts or closes a spawned Crew subagent on req.Id.
func (a *Service) SessionCrewStop(ctx context.Context, req protocol.SessionCrewStopInput) (protocol.SessionCrewStopResult, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionCrewStopResult{}, apiErr
	}
	if strings.TrimSpace(req.MemberId) == "" {
		return protocol.SessionCrewStopResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "memberId is required")
	}
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return protocol.SessionCrewStopResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "live runtime bridge unavailable")
	}
	closeMember := req.Close != nil && *req.Close
	res, err := live.CrewStop(ctx, req.Id, req.MemberId, closeMember)
	if err != nil {
		return protocol.SessionCrewStopResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	a.persistLiveCrewSnapshot(ctx, req.Id)
	a.notifySessionEvent(req.Id)
	return res, nil
}
