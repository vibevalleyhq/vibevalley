package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	pkgagent "vibevalley.dev/vibevalley/pkg/agent"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

var (
	crewMcpDefsOnce sync.Once
	cachedCrewDefs  []oarmcp.ToolDef
)

// CrewMcpToolDefs returns the canonical 8 upstream `oar mcp` tool definitions.
func (b *Bridge) CrewMcpToolDefs() []oarmcp.ToolDef {
	crewMcpDefsOnce.Do(func() {
		tmp := oar.NewMCPHandler(oar.MCPOptions{})
		defs, _ := tmp.ListTools(context.Background(), nil)
		tmp.Close(context.Background())
		cachedCrewDefs = defs
	})
	out := make([]oarmcp.ToolDef, len(cachedCrewDefs))
	copy(out, cachedCrewDefs)
	return out
}

// SetCrewHooks registers callbacks invoked when a session's Crew state changes or produces typed idle background reports.
func (b *Bridge) SetCrewHooks(onCrewChange func(sessionID string), onIdleReport func(sessionID string, reports []sessionmodel.SubagentReport)) {
	b.crewMu.Lock()
	b.onCrewChange = onCrewChange
	b.onIdleCrewReport = onIdleReport
	b.crewMu.Unlock()
}

func (b *Bridge) peekCrewHandler(sessionID string) *oar.MCPHandler {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return nil
	}
	b.crewMu.Lock()
	defer b.crewMu.Unlock()
	return b.sessionCrews[sid]
}

func (b *Bridge) resolveSessionCwd(sessionID, fallbackCwd string) string {
	if cwd := strings.TrimSpace(fallbackCwd); cwd != "" {
		return cwd
	}
	b.liveMu.Lock()
	if ms := b.liveSessions[sessionID]; ms != nil && strings.TrimSpace(ms.cwd) != "" {
		cwd := ms.cwd
		b.liveMu.Unlock()
		return cwd
	}
	b.liveMu.Unlock()
	return ""
}

func (b *Bridge) getOrCreateCrewHandler(sessionID, fallbackCwd string) *oar.MCPHandler {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		sid = "default"
	}
	cwd := b.resolveSessionCwd(sid, fallbackCwd)

	b.crewMu.Lock()
	if b.sessionCrews == nil {
		b.sessionCrews = make(map[string]*oar.MCPHandler)
	}
	if existing := b.sessionCrews[sid]; existing != nil {
		b.crewMu.Unlock()
		return existing
	}

	var logDir string
	if b.homeDir != "" {
		logDir = filepath.Join(b.homeDir, "crew-logs", sid)
	}

	var envVars []oarcore.EnvVar
	if k := b.deepSeekAPIKey(); k != "" {
		envVars = append(envVars, oarcore.EnvVar{Key: "DEEPSEEK_API_KEY", Value: k})
	}

	h := oar.NewMCPHandler(oar.MCPOptions{
		Crew: oar.CrewOptions{
			Runtimes:       b.Registry,
			MaxRunning:     4,
			MaxDepth:       1,
			Cwd:            cwd,
			LogDir:         logDir,
			Env:            envVars,
			PermissionMode: oarcore.PermissionBypass,
		},
	})
	h.Crew().OnChange(func() {
		b.fireCrewChange(sid)
	})
	h.Crew().OnUnreadReport(func() {
		b.scheduleIdleCrewReportDrain(sid)
	})
	b.sessionCrews[sid] = h
	b.crewMu.Unlock()
	return h
}

func (b *Bridge) fireCrewChange(sessionID string) {
	b.crewMu.Lock()
	fn := b.onCrewChange
	b.crewMu.Unlock()
	if fn != nil && sessionID != "" && sessionID != "default" {
		fn(sessionID)
	}
}

func (b *Bridge) scheduleIdleCrewReportDrain(sessionID string) {
	if b == nil || b.tasks == nil || sessionID == "" || sessionID == "default" {
		return
	}
	b.tasks.Go("oar-crew-idle-drain-"+sessionID, func(ctx context.Context) {
		timer := time.NewTimer(60 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		b.maybeDrainIdleCrewReports(ctx, sessionID)
	})
}

func (b *Bridge) maybeDrainIdleCrewReports(ctx context.Context, sessionID string) {
	if b.HasActiveTurn(sessionID) {
		return
	}
	h := b.peekCrewHandler(sessionID)
	if h == nil || len(h.Crew().UnreadRefs()) == 0 {
		return
	}
	b.crewMu.Lock()
	deliverFn := b.onIdleCrewReport
	b.crewMu.Unlock()
	if deliverFn == nil {
		return
	}
	if b.HasActiveTurn(sessionID) {
		return
	}
	reports, err := h.Crew().Wait(ctx, oar.WaitOptions{Timeout: -1})
	if err != nil || len(reports) == 0 {
		return
	}
	typed := make([]sessionmodel.SubagentReport, 0, len(reports))
	for _, rep := range reports {
		typed = append(typed, rep.ToSessionModel())
	}
	deliverFn(sessionID, typed)
}

// CallCrewMcpTool executes one of the 8 official `oar mcp` Crew delegation tools on behalf of sessionID.
func (b *Bridge) CallCrewMcpTool(
	ctx context.Context,
	sessionID string,
	fallbackCwd string,
	toolName string,
	args json.RawMessage,
) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	name := strings.TrimSpace(toolName)
	switch name {
	case "list":
		if h := b.peekCrewHandler(sessionID); h == nil {
			return oarmcp.StructuredToolResult(struct {
				Agents []oar.SubagentInfo    `json:"agents"`
				Unread []oar.UnreadReportRef `json:"unread"`
			}{
				Agents: []oar.SubagentInfo{},
				Unread: []oar.UnreadReportRef{},
			}, false), nil
		}
	case "runtimes":
		if h := b.peekCrewHandler(sessionID); h == nil {
			tmp := oar.NewMCPHandler(oar.MCPOptions{
				Crew: oar.CrewOptions{Runtimes: b.Registry},
			})
			defer tmp.Close(ctx)
			return tmp.CallTool(ctx, nil, name, args)
		}
	}
	h := b.getOrCreateCrewHandler(sessionID, fallbackCwd)
	return h.CallTool(ctx, nil, name, args)
}

// CrewSpawnResolved spawns a resolved Crew subagent with optional bot-bound child MCP token injection.
func (b *Bridge) CrewSpawnResolved(
	ctx context.Context,
	sessionID string,
	fallbackCwd string,
	opts oar.SpawnOptions,
	botID string,
	waitForFirst bool,
) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	sid := strings.TrimSpace(sessionID)
	h := b.getOrCreateCrewHandler(sid, fallbackCwd)
	normRT := b.NormalizeRuntimeID(opts.Runtime)
	var childTokenKey string
	if normRT != pkgagent.ID && len(opts.McpServers) == 0 {
		key := "crew:" + sid + ":" + xid.Prefixed("sub")
		if srv := b.mcpServerForBotSession(key, normRT, botID); srv != nil {
			opts.McpServers = append(opts.McpServers, *srv)
			childTokenKey = key
		}
	}
	res := h.Crew().Spawn(ctx, opts)
	if res.Refused != nil {
		if childTokenKey != "" {
			b.revokeSessionToken(childTokenKey)
		}
		return oarmcp.StructuredToolResult(struct {
			Kind   string               `json:"kind"`
			Code   oar.SpawnRefusalCode `json:"code"`
			Reason string               `json:"reason"`
		}{Kind: "refused", Code: res.Refused.Code, Reason: res.Refused.Reason}, true), nil
	}
	if waitForFirst {
		rep, err := h.Crew().Next(ctx, res.Agent.ID())
		if err != nil {
			return oarmcp.ErrorToolResult(err.Error()), nil
		}
		if rep == nil {
			return oarmcp.StructuredToolResult(res.Agent.Info(), false), nil
		}
		return oarmcp.StructuredToolResult(rep, false), nil
	}
	info := res.Agent.Info()
	if unread := h.Crew().UnreadRefs(); len(unread) > 0 {
		return oarmcp.StructuredToolResult(struct {
			oar.SubagentInfo
			Unread []oar.UnreadReportRef `json:"unread"`
		}{
			SubagentInfo: info,
			Unread:       unread,
		}, false), nil
	}
	return oarmcp.StructuredToolResult(info, false), nil
}

// CrewSnapshot returns the active heterogeneous Crew roster for sessionID, or nil if no Crew members exist.
func (b *Bridge) CrewSnapshot(sessionID string) *protocol.SessionCrewSnapshot {
	h := b.peekCrewHandler(sessionID)
	if h == nil {
		return nil
	}
	members := h.Crew().MembersSnapshot()
	if len(members) == 0 {
		return nil
	}
	return &protocol.SessionCrewSnapshot{
		MaxConcurrent: h.Crew().MaxRunning(),
		Members:       members,
	}
}

// CrewSend delivers a mid-turn steer, follow-up, or queued message to a spawned Crew subagent.
func (b *Bridge) CrewSend(ctx context.Context, sessionID, memberID, message string, mode *sessionmodel.CrewDeliveryMode) (protocol.SessionCrewSendResult, error) {
	h := b.peekCrewHandler(sessionID)
	if h == nil {
		code := "not_found"
		reason := fmt.Sprintf("no active crew on session %s", sessionID)
		return protocol.SessionCrewSendResult{Accepted: false, Code: &code, Reason: &reason}, nil
	}
	ag := h.Crew().Get(strings.TrimSpace(memberID))
	if ag == nil {
		code := "not_found"
		reason := fmt.Sprintf("unknown crew member %q", memberID)
		return protocol.SessionCrewSendResult{Accepted: false, Code: &code, Reason: &reason}, nil
	}
	var sendMode oar.SendMode
	if mode != nil && *mode != "" {
		sendMode = oar.SendMode(*mode)
	} else if ag.Info().State == oar.SubagentStateRunning {
		sendMode = oar.SendSteer
	} else {
		sendMode = oar.SendFollowup
	}
	res, err := ag.Send(ctx, message, nil, sendMode)
	if err != nil {
		return protocol.SessionCrewSendResult{}, err
	}
	var landed *sessionmodel.CrewDeliveryMode
	if res.Landed != "" {
		if m, ok := sessionmodel.ParseCrewDeliveryMode(string(res.Landed)); ok {
			landed = &m
		}
	}
	var code, reason *string
	if res.Code != "" {
		v := res.Code
		code = &v
	}
	if res.Reason != "" {
		v := res.Reason
		reason = &v
	}
	return protocol.SessionCrewSendResult{
		Accepted: res.Accepted,
		Landed:   landed,
		Code:     code,
		Reason:   reason,
	}, nil
}

// CrewStop interrupts or disposes one spawned Crew subagent without halting sibling workers.
func (b *Bridge) CrewStop(ctx context.Context, sessionID, memberID string, closeMember bool) (protocol.SessionCrewStopResult, error) {
	h := b.peekCrewHandler(sessionID)
	if h == nil {
		reason := fmt.Sprintf("no active crew on session %s", sessionID)
		return protocol.SessionCrewStopResult{Stopped: false, Reason: &reason}, nil
	}
	ag := h.Crew().Get(strings.TrimSpace(memberID))
	if ag == nil {
		reason := fmt.Sprintf("unknown crew member %q", memberID)
		return protocol.SessionCrewStopResult{Stopped: false, Reason: &reason}, nil
	}
	if closeMember {
		if err := ag.Close(ctx); err != nil {
			return protocol.SessionCrewStopResult{}, err
		}
		return protocol.SessionCrewStopResult{Stopped: true}, nil
	}
	out, err := ag.Interrupt(ctx)
	if err != nil {
		return protocol.SessionCrewStopResult{}, err
	}
	stopped := out.Status == oarcore.ControlAccepted
	var reason *string
	if out.Reason != "" {
		v := out.Reason
		reason = &v
	}
	return protocol.SessionCrewStopResult{Stopped: stopped, Reason: reason}, nil
}

func (b *Bridge) readCrewChildSteps(sessionID, conversationID string, limit int) []oarcore.ChildTranscriptStep {
	h := b.peekCrewHandler(sessionID)
	if h == nil {
		return nil
	}
	return h.Crew().ChildTranscript(conversationID, limit)
}

func (b *Bridge) closeCrewForSession(ctx context.Context, sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	b.crewMu.Lock()
	h := b.sessionCrews[sid]
	delete(b.sessionCrews, sid)
	b.crewMu.Unlock()
	if h != nil {
		h.Close(ctx)
	}
	b.revokeSessionPrefix("crew:" + sid + ":")
}

func (b *Bridge) closeAllSessionCrews(ctx context.Context) {
	b.crewMu.Lock()
	all := make([]*oar.MCPHandler, 0, len(b.sessionCrews))
	for sid, h := range b.sessionCrews {
		if h != nil {
			all = append(all, h)
		}
		delete(b.sessionCrews, sid)
	}
	b.crewMu.Unlock()
	for _, h := range all {
		closeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		h.Close(closeCtx)
		cancel()
	}
	b.revokeSessionPrefix("crew:")
}
