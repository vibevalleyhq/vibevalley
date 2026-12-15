package agent

import (
	"context"
	"maps"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
)

// ChannelResidentSessionSpec configures opening or reusing a channel's resident agent session.
type ChannelResidentSessionSpec struct {
	ExistingSessionID string
	ChannelID         string
	ChannelTitle      string
	RepoName          string
	Cwd               string
	Agent             protocol.Agent
}

func (a *Service) defaultChannelRuntime() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, cand := range []string{"claude", "codex", "antigravity", "vivian"} {
		if info, ok := a.probeCache[cand]; ok && info.Installation.Status == protocol.InstallationStatusAvailable {
			return cand
		}
	}
	return "antigravity"
}

// ResolveChannelAgent resolves an agent profile ID, code, name, or built-in "orchestrator" token
// to an enabled Agent profile ready to serve a collaboration channel.
func (a *Service) ResolveChannelAgent(ctx context.Context, raw string) (protocol.Agent, bool) {
	token := strings.TrimSpace(raw)
	token = strings.TrimPrefix(token, "@")
	token = strings.TrimPrefix(token, "agent:")
	token = strings.TrimSpace(token)
	if token == "" {
		return protocol.Agent{}, false
	}

	all := a.List(ctx)
	for _, ag := range all {
		if !ag.Enabled {
			continue
		}
		if strings.EqualFold(ag.Id, token) ||
			(ag.Code != "" && strings.EqualFold(ag.Code, token)) ||
			(ag.Name != "" && strings.EqualFold(ag.Name, token)) {
			return ag, true
		}
	}

	if strings.EqualFold(token, "orchestrator") {
		return protocol.Agent{
			Id:      "orchestrator",
			Code:    "orchestrator",
			Name:    "Orchestrator",
			Role:    protocol.AgentRoleOrchestrator,
			Mode:    protocol.AgentExecutionModeManaged,
			Enabled: true,
			Runtime: a.defaultChannelRuntime(),
		}, true
	}
	return protocol.Agent{}, false
}

// ExtractExplicitAgentMention checks if text explicitly @mentions an enabled Agent profile
// (or @agent:<id>), returning the first matched agent.
func (a *Service) ExtractExplicitAgentMention(ctx context.Context, text string) (protocol.Agent, bool) {
	all := a.ExtractExplicitAgentMentions(ctx, text)
	if len(all) == 0 {
		return protocol.Agent{}, false
	}
	return all[0], true
}

// ExtractExplicitAgentMentions returns all distinct enabled Agent profiles explicitly
// @mentioned in text, preserving order of appearance.
func (a *Service) ExtractExplicitAgentMentions(ctx context.Context, text string) []protocol.Agent {
	if !strings.Contains(text, "@") {
		return nil
	}
	runes := []rune(text)
	var out []protocol.Agent
	seen := make(map[string]bool)
	for i := range len(runes) {
		if runes[i] != '@' {
			continue
		}
		if i > 0 && !unicode.IsSpace(runes[i-1]) && !unicode.IsPunct(runes[i-1]) {
			continue
		}
		j := i + 1
		for j < len(runes) && !unicode.IsSpace(runes[j]) {
			ch := runes[j]
			if unicode.IsPunct(ch) && ch != '-' && ch != '_' && ch != ':' {
				break
			}
			j++
		}
		if j <= i+1 {
			continue
		}
		cand := string(runes[i+1 : j])
		if ag, ok := a.ResolveChannelAgent(ctx, cand); ok && !seen[ag.Id] {
			seen[ag.Id] = true
			out = append(out, ag)
		}
	}
	return out
}

// EnsureChannelResidentSession reuses an existing resident session if still open and matching,
// or creates a persistent channel-bound session for multi-turn conversation and codebase research.
func (a *Service) EnsureChannelResidentSession(ctx context.Context, spec ChannelResidentSessionSpec) (string, *protocol.ApiError) {
	rt := NormalizeRuntimeAlias(spec.Agent.Runtime)
	if rt == "" {
		rt = a.defaultChannelRuntime()
	}
	cwd := strings.TrimSpace(spec.Cwd)
	if cwd == "" {
		cwd = strings.TrimSpace(spec.Agent.Workdir)
	}

	if existingID := strings.TrimSpace(spec.ExistingSessionID); existingID != "" {
		if existing, err := a.sessionRepo.Get(ctx, existingID); err == nil && existing != nil {
			sameAgent := existing.Profile != nil && *existing.Profile == spec.Agent.Id
			notClosed := existing.Phase.Tag != protocol.PhaseKindClosed
			if sameAgent && notClosed {
				changed := false
				if cwd != "" && (existing.Cwd == nil || *existing.Cwd != cwd) {
					cCopy := cwd
					existing.Cwd = &cCopy
					changed = true
				}
				if changed {
					_ = a.sessionRepo.Put(ctx, existing, false)
				}
				return existing.Id, nil
			}
		}
	}

	id := core.PrefixedID("sess")
	role := spec.Agent.Role
	if role == "" {
		role = protocol.AgentRoleWorker
	}
	mode := protocol.SessionModeInteractive
	subj := protocol.SessionSubjectChannel(spec.ChannelID)
	bindings := []protocol.ContextRef{protocol.ContextRefChannel(spec.ChannelID)}
	var primaryRepo *string
	if r := strings.TrimSpace(spec.RepoName); r != "" {
		rCopy := r
		primaryRepo = &rCopy
		bindings = append(bindings, protocol.ContextRefRepository(rCopy))
	}
	var cwdPtr *string
	if cwd != "" {
		cCopy := cwd
		cwdPtr = &cCopy
	}
	permMode := protocol.SessionPermissionModeReadOnly
	title := spec.Agent.Name
	if strings.TrimSpace(spec.ChannelTitle) != "" {
		title = spec.Agent.Name + " · #" + strings.TrimSpace(spec.ChannelTitle)
	}
	profileID := spec.Agent.Id
	machine := protocol.LocalMachineId
	sess := protocol.Session{
		Id:         id,
		Controller: protocol.SessionControllerChannel,
		Role:       &role,
		Subject:    &subj,
		Mode:       &mode,
		Name:       title,
		Profile:    &profileID,
		Runtime:    rt,
		Cwd:        cwdPtr,
		Policy:     protocol.ExecutionPolicyDirectCwd(primaryRepo, permMode),
		Bindings:   bindings,
		HiredAt:    a.nowMS(),
		Machine:    &machine,
		Phase:      protocol.NewPhaseResting(),
	}
	if err := a.sessionRepo.Put(ctx, &sess, false); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	var modelPtr, effortPtr *string
	if m := strings.TrimSpace(spec.Agent.Model); m != "" {
		modelPtr = &m
	}
	if e := strings.TrimSpace(spec.Agent.Effort); e != "" {
		effortPtr = &e
	}
	_ = a.sessionRepo.PutConfig(ctx, id, store.SessionConfig{
		Title:          &title,
		Model:          modelPtr,
		Effort:         effortPtr,
		PermissionMode: &permMode,
	})
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	return id, nil
}

// RunChannelTurnSync executes one serialized turn on a channel resident session and returns the assistant's reply text.
func (a *Service) RunChannelTurnSync(
	ctx context.Context,
	sessionID string,
	agentProfile protocol.Agent,
	prompt string,
	systemContext string,
) (string, *protocol.ApiError) {
	if strings.TrimSpace(prompt) == "" {
		return "", nil
	}
	s, err := a.sessionRepo.Get(ctx, sessionID)
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return "", protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	maxSeq, err := a.sessionRepo.MaxEventSeq(ctx, sessionID)
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	now := a.nowMS()
	runID := core.PrefixedID("run")
	nextSeq := maxSeq + 1
	userEv := protocol.NewSessionEvent(nextSeq, 1, now, protocol.SessionEventTypeUserMessage, prompt)
	userEv.Run = &runID
	batch := []protocol.SessionEvent{userEv}

	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	rtID := NormalizeRuntimeAlias(s.Runtime)
	rtSettings := a.runtimeSettings[rtID]
	mcpURLFn := a.mcpURL
	a.mu.Unlock()

	if fake != nil {
		replyText := strings.TrimSpace(fake.NextReplyForPrompt(prompt))
		nextSeq++
		assistEv := protocol.NewSessionEvent(nextSeq, 1, now+1, protocol.SessionEventTypeAssistantMessage, replyText)
		assistEv.Run = &runID
		nextSeq++
		endEv := protocol.NewSessionEvent(nextSeq, 1, now+2, protocol.SessionEventTypeRunEnd, string(protocol.OutcomeCompleted))
		endEv.Run = &runID
		batch = append(batch, assistEv, endEv)
		if err := a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
			SessionID: sessionID,
			Events:    batch,
		}}); err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		s.Runs++
		s.Phase = protocol.NewPhaseResting()
		s.LastRun = &protocol.LastRun{
			Outcome: protocol.OutcomeCompleted,
			Summary: replyText,
			At:      now,
		}
		_ = a.sessionRepo.Put(ctx, s, false)
		a.notifySlices(ctx, protocol.SliceMaskSessions)
		return replyText, nil
	}

	if err := a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: sessionID,
		Events:    batch,
	}}); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.Runs++
	s.Phase = protocol.NewPhaseWorking(now, protocol.SessionActionThinking, "working")
	_ = a.sessionRepo.Put(ctx, s, false)
	a.notifySlices(ctx, protocol.SliceMaskSessions)

	if live == nil {
		s.Phase = protocol.NewPhaseResting()
		_ = a.sessionRepo.Put(ctx, s, false)
		a.notifySlices(ctx, protocol.SliceMaskSessions)
		return "", nil
	}

	cfg, _ := a.sessionRepo.Config(ctx, sessionID)
	extra, _ := a.sessionRepo.Extra(ctx, sessionID)
	var resumeID *string
	if extra != nil && extra.AgentSession != nil && strings.TrimSpace(*extra.AgentSession) != "" {
		rid := strings.TrimSpace(*extra.AgentSession)
		resumeID = &rid
	}
	cwd := ""
	if s.Cwd != nil {
		cwd = *s.Cwd
	}
	var binPath *string
	if strings.TrimSpace(rtSettings.BinPath) != "" {
		bp := strings.TrimSpace(rtSettings.BinPath)
		binPath = &bp
	}
	envMap := make(map[string]string, len(rtSettings.Env)+len(agentProfile.Env)+1)
	maps.Copy(envMap, rtSettings.Env)
	maps.Copy(envMap, agentProfile.Env)
	if mcpURLFn != nil {
		if u := strings.TrimSpace(mcpURLFn()); u != "" {
			envMap["VIBEVALLEY_MCP_URL"] = u
		}
	}

	var sysParts []string
	if p := strings.TrimSpace(agentProfile.Persona); p != "" {
		sysParts = append(sysParts, p)
	}
	if sc := strings.TrimSpace(systemContext); sc != "" {
		sysParts = append(sysParts, sc)
	}
	var sysPromptPtr *string
	if len(sysParts) > 0 {
		joined := strings.Join(sysParts, "\n\n")
		sysPromptPtr = &joined
	}

	openReq := LiveSessionOpen{
		SessionID:          sessionID,
		RuntimeID:          rtID,
		Cwd:                cwd,
		PermissionMode:     protocol.SessionPermissionModeReadOnly,
		BinPath:            binPath,
		Env:                envMap,
		Resume:             resumeID,
		AppendSystemPrompt: sysPromptPtr,
	}
	if cfg != nil {
		openReq.Model = cfg.Model
		openReq.Effort = cfg.Effort
		if cfg.PermissionMode != nil && *cfg.PermissionMode != "" {
			openReq.PermissionMode = *cfg.PermissionMode
		}
	}
	if openReq.Model == nil && strings.TrimSpace(agentProfile.Model) != "" {
		m := strings.TrimSpace(agentProfile.Model)
		openReq.Model = &m
	}
	if openReq.Model == nil && strings.TrimSpace(rtSettings.DefaultModel) != "" {
		dm := strings.TrimSpace(rtSettings.DefaultModel)
		openReq.Model = &dm
	}
	if openReq.Effort == nil && strings.TrimSpace(agentProfile.Effort) != "" {
		e := strings.TrimSpace(agentProfile.Effort)
		openReq.Effort = &e
	}
	if openReq.Effort == nil && strings.TrimSpace(rtSettings.DefaultEffort) != "" {
		de := strings.TrimSpace(rtSettings.DefaultEffort)
		openReq.Effort = &de
	}

	writer := newSessionStreamWriter(a, sessionID, runID, nextSeq)
	turnErr := live.SendTurn(ctx, LiveTurnRequest{
		Open:   openReq,
		RunID:  runID,
		Prompt: prompt,
	}, writer.sink())

	writer.mu.Lock()
	wasFinished := writer.finished
	reply := strings.TrimSpace(writer.textBuf.String())
	lastErr := strings.TrimSpace(writer.lastError)
	writer.mu.Unlock()
	if !wasFinished {
		outcome := protocol.OutcomeCompleted
		reason := ""
		if turnErr != nil {
			outcome = protocol.OutcomeFailed
			reason = turnErr.Error()
		}
		writer.onTurnFinished(outcome, reason)
	}
	if reply == "" && lastErr != "" {
		return "⚠️ " + lastErr, nil
	}
	if reply == "" && turnErr != nil {
		return "⚠️ " + turnErr.Error(), nil
	}
	return reply, nil
}
