package agent

import (
	"context"
	"maps"
	"path/filepath"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

// ChannelResidentSessionSpec configures opening or reusing a channel's resident agent session.
type ChannelResidentSessionSpec struct {
	ExistingSessionID string
	ChannelID         string
	ChannelTitle      string
	RepoName          string
	Cwd               string
	MachineID         string
	Agent             protocol.Agent
}

// ChannelTurnCallbacks optionally observes live events during a channel turn.
type ChannelTurnCallbacks struct {
	OnPermissionRequest func(req protocol.SessionPermissionRequest)
}

func defaultChannelPermissionMode(cwd string) protocol.SessionPermissionMode {
	if strings.TrimSpace(cwd) != "" {
		return protocol.SessionPermissionModeAcceptEdits
	}
	return protocol.SessionPermissionModePlan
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

// ResolveChannelAgent resolves an enabled agent profile ID, code, or display name
// to an Agent profile ready to participate in a collaboration channel.
func (a *Service) ResolveChannelAgent(ctx context.Context, raw string) (protocol.Agent, bool) {
	token := strings.TrimSpace(raw)
	token = strings.TrimPrefix(token, "@")
	token = strings.TrimPrefix(token, "agent:")
	token = strings.TrimSpace(token)
	if token == "" || strings.EqualFold(token, "orchestrator") {
		return protocol.Agent{}, false
	}

	all := a.List(ctx)
	for _, ag := range all {
		if !ag.Enabled || strings.EqualFold(ag.Id, "orchestrator") {
			continue
		}
		if strings.EqualFold(ag.Id, token) ||
			(ag.Code != "" && strings.EqualFold(ag.Code, token)) ||
			(ag.Name != "" && strings.EqualFold(ag.Name, token)) {
			return ag, true
		}
	}
	return protocol.Agent{}, false
}

// FirstEnabledAgent returns the first enabled real agent profile configured in the workspace.
func (a *Service) FirstEnabledAgent(ctx context.Context) (protocol.Agent, bool) {
	for _, ag := range a.List(ctx) {
		if ag.Enabled && !strings.EqualFold(ag.Id, "orchestrator") {
			return ag, true
		}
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

// FindChannelSession looks up the latest open SessionControllerChannel session for (channelID, agentID)
// matching the current repository and target machine in SQLite.
func (a *Service) FindChannelSession(ctx context.Context, channelID, agentID, repoName, machineID string) string {
	chID := strings.TrimSpace(channelID)
	agID := strings.TrimSpace(agentID)
	if chID == "" || agID == "" || a.sessionRepo == nil {
		return ""
	}
	wantRepo := strings.TrimSpace(repoName)
	wantMachine := strings.TrimSpace(machineID)
	if wantMachine == "" {
		wantMachine = protocol.LocalMachineId
	}
	sessions, err := a.sessionRepo.ListByOwner(ctx, "channel", chID)
	if err != nil {
		return ""
	}
	for _, s := range sessions {
		if s.Controller != protocol.SessionControllerChannel || s.Phase.Tag == protocol.PhaseKindClosed {
			continue
		}
		if s.Profile == nil || !strings.EqualFold(strings.TrimSpace(*s.Profile), agID) {
			continue
		}
		gotMachine := protocol.LocalMachineId
		if s.Machine != nil && strings.TrimSpace(*s.Machine) != "" {
			gotMachine = strings.TrimSpace(*s.Machine)
		}
		if gotMachine != wantMachine {
			continue
		}
		gotRepo := ""
		if s.Policy.Repo != nil {
			gotRepo = strings.TrimSpace(*s.Policy.Repo)
		}
		if gotRepo != wantRepo {
			continue
		}
		return s.Id
	}
	return ""
}

// EnsureChannelResidentSession reuses an existing open channel session for (ChannelID, Agent.Id)
// from SQLite, or creates a persistent channel-owned session for multi-turn conversation.
func (a *Service) EnsureChannelResidentSession(ctx context.Context, spec ChannelResidentSessionSpec) (string, *protocol.ApiError) {
	rt := NormalizeRuntimeAlias(spec.Agent.Runtime)
	if rt == "" {
		rt = a.defaultChannelRuntime()
	}
	cwd := strings.TrimSpace(spec.Cwd)
	if cwd == "" {
		cwd = strings.TrimSpace(spec.Agent.Workdir)
	}
	machineID := strings.TrimSpace(spec.MachineID)
	if machineID == "" && spec.Agent.MachineId != nil {
		machineID = strings.TrimSpace(*spec.Agent.MachineId)
	}
	if machineID == "" {
		machineID = protocol.LocalMachineId
	}

	existingID := strings.TrimSpace(spec.ExistingSessionID)
	if existingID == "" {
		existingID = a.FindChannelSession(ctx, spec.ChannelID, spec.Agent.Id, spec.RepoName, machineID)
	}
	if existingID != "" {
		if existing, err := a.sessionRepo.Get(ctx, existingID); err == nil && existing != nil {
			sameAgent := existing.Profile != nil && strings.EqualFold(*existing.Profile, spec.Agent.Id)
			existingMachine := protocol.LocalMachineId
			if existing.Machine != nil && strings.TrimSpace(*existing.Machine) != "" {
				existingMachine = strings.TrimSpace(*existing.Machine)
			}
			sameMachine := existingMachine == machineID
			existingRepo := ""
			if existing.Policy.Repo != nil {
				existingRepo = strings.TrimSpace(*existing.Policy.Repo)
			}
			sameRepo := existingRepo == strings.TrimSpace(spec.RepoName)
			notClosed := existing.Phase.Tag != protocol.PhaseKindClosed
			if sameAgent && sameMachine && sameRepo && notClosed {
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
	permMode := defaultChannelPermissionMode(cwd)
	title := spec.Agent.Name
	if strings.TrimSpace(spec.ChannelTitle) != "" {
		title = spec.Agent.Name + " · #" + strings.TrimSpace(spec.ChannelTitle)
	}
	profileID := spec.Agent.Id
	machine := machineID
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

// ChannelTurnRequest specifies one serialized agent turn on a channel session.
type ChannelTurnRequest struct {
	SessionID     string
	Agent         protocol.Agent
	Prompt        string
	SystemContext string
	AttachmentIDs []string
	Callbacks     *ChannelTurnCallbacks
}

// RunChannelTurn executes one serialized turn on a channel session and returns the assistant's reply text.
func (a *Service) RunChannelTurn(ctx context.Context, req ChannelTurnRequest) (string, *protocol.ApiError) {
	prompt := req.Prompt
	if strings.TrimSpace(prompt) == "" {
		if len(req.AttachmentIDs) == 0 {
			return "", nil
		}
		prompt = "Please inspect the attached file(s)."
	}
	s, err := a.sessionRepo.Get(ctx, req.SessionID)
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return "", protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	maxSeq, err := a.sessionRepo.MaxEventSeq(ctx, req.SessionID)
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
		return a.persistFakeChannelTurn(ctx, s, strings.TrimSpace(fake.NextReplyForPrompt(prompt)), runID, now, nextSeq, batch)
	}
	if err := a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: req.SessionID,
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

	openReq := a.buildChannelTurnOpenRequest(ctx, s, req, rtID, rtSettings, mcpURLFn)
	return a.streamLiveChannelTurn(ctx, live, openReq, req, prompt, runID, nextSeq)
}

func (a *Service) persistFakeChannelTurn(
	ctx context.Context,
	s *protocol.Session,
	replyText, runID string,
	now, nextSeq int64,
	batch []protocol.SessionEvent,
) (string, *protocol.ApiError) {
	nextSeq++
	assistEv := protocol.NewSessionEvent(nextSeq, 1, now+1, protocol.SessionEventTypeAssistantMessage, replyText)
	assistEv.Run = &runID
	nextSeq++
	endEv := protocol.NewSessionEvent(nextSeq, 1, now+2, protocol.SessionEventTypeRunEnd, string(protocol.OutcomeCompleted))
	endEv.Run = &runID
	batch = append(batch, assistEv, endEv)
	if err := a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: s.Id,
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

func (a *Service) buildChannelTurnOpenRequest(
	ctx context.Context,
	s *protocol.Session,
	req ChannelTurnRequest,
	rtID string,
	rtSettings protocol.RuntimeSettings,
	mcpURLFn func() string,
) LiveSessionOpen {
	cfg, _ := a.sessionRepo.Config(ctx, req.SessionID)
	runtimeRef, _ := a.sessionRepo.RuntimeRef(ctx, req.SessionID)
	var resumeID *string
	if runtimeRef != nil && runtimeRef.AgentSession != nil && strings.TrimSpace(*runtimeRef.AgentSession) != "" {
		rid := strings.TrimSpace(*runtimeRef.AgentSession)
		resumeID = &rid
	}
	cwd := ""
	if s.Cwd != nil {
		cwd = *s.Cwd
	}
	var binPath *string
	if bp := strings.TrimSpace(rtSettings.BinPath); bp != "" {
		binPath = &bp
	}
	envMap := make(map[string]string, len(rtSettings.Env)+len(req.Agent.Env)+1)
	maps.Copy(envMap, rtSettings.Env)
	maps.Copy(envMap, req.Agent.Env)
	if mcpURLFn != nil {
		if u := strings.TrimSpace(mcpURLFn()); u != "" {
			envMap["VIBEVALLEY_MCP_URL"] = u
		}
	}

	var sysParts []string
	if p := strings.TrimSpace(req.Agent.Persona); p != "" {
		sysParts = append(sysParts, p)
	}
	if sc := strings.TrimSpace(req.SystemContext); sc != "" {
		sysParts = append(sysParts, sc)
	}
	var sysPromptPtr *string
	if len(sysParts) > 0 {
		joined := strings.Join(sysParts, "\n\n")
		sysPromptPtr = &joined
	}

	machineID := protocol.LocalMachineId
	if s.Machine != nil && strings.TrimSpace(*s.Machine) != "" {
		machineID = strings.TrimSpace(*s.Machine)
	}
	openReq := LiveSessionOpen{
		SessionID:          req.SessionID,
		MachineID:          machineID,
		RuntimeID:          rtID,
		Cwd:                cwd,
		PermissionMode:     defaultChannelPermissionMode(cwd),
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
	applyDefaultStringPtr(&openReq.Model, req.Agent.Model, rtSettings.DefaultModel)
	applyDefaultStringPtr(&openReq.Effort, req.Agent.Effort, rtSettings.DefaultEffort)
	return openReq
}

func applyDefaultStringPtr(dst **string, fallbacks ...string) {
	if *dst != nil {
		return
	}
	for _, raw := range fallbacks {
		if v := strings.TrimSpace(raw); v != "" {
			*dst = &v
			return
		}
	}
}

func (a *Service) streamLiveChannelTurn(
	ctx context.Context,
	live LiveRuntimePort,
	openReq LiveSessionOpen,
	req ChannelTurnRequest,
	prompt, runID string,
	nextSeq int64,
) (string, *protocol.ApiError) {
	writer := newSessionStreamWriter(a, req.SessionID, runID, nextSeq)
	if req.Callbacks != nil && req.Callbacks.OnPermissionRequest != nil {
		writer.onPermNotify = req.Callbacks.OnPermissionRequest
	}
	liveAtts := a.resolveLiveAttachments(ctx, req.AttachmentIDs)
	turnErr := live.SendTurn(ctx, LiveTurnRequest{
		Open:        openReq,
		RunID:       runID,
		Prompt:      prompt,
		Attachments: liveAtts,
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

// SteerChannelSession attempts to steer an active live OAR turn on sessionID with
// new mid-turn human input. Returns (false, nil) when idle, in fake mode, or unsupported.
func (a *Service) SteerChannelSession(ctx context.Context, sessionID, prompt string) (bool, error) {
	trimmed := strings.TrimSpace(prompt)
	if strings.TrimSpace(sessionID) == "" || trimmed == "" {
		return false, nil
	}
	a.mu.Lock()
	live, fake := a.liveRuntime, a.fakeRuntime
	a.mu.Unlock()
	if live == nil || fake != nil {
		return false, nil
	}
	steered, err := live.SteerSession(ctx, sessionID, trimmed)
	if err != nil || !steered {
		return false, err
	}
	if maxSeq, seqErr := a.sessionRepo.MaxEventSeq(ctx, sessionID); seqErr == nil {
		ev := protocol.NewSessionEvent(maxSeq+1, 1, a.nowMS(), protocol.SessionEventTypeUserMessage, trimmed)
		_ = a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
			SessionID: sessionID,
			Events:    []protocol.SessionEvent{ev},
		}})
		a.notifySessionEvent(sessionID)
	}
	return true, nil
}

// StopChannelSession aborts an active live OAR turn on sessionID.
func (a *Service) StopChannelSession(ctx context.Context, sessionID string) error {
	if strings.TrimSpace(sessionID) == "" {
		return nil
	}
	a.mu.Lock()
	live, fake := a.liveRuntime, a.fakeRuntime
	a.mu.Unlock()
	if live == nil || fake != nil {
		return nil
	}
	return live.StopSession(ctx, sessionID)
}

// ResetChannelSession closes a channel session in SQLite and disposes any live OAR process.
func (a *Service) ResetChannelSession(ctx context.Context, sessionID string) error {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return nil
	}
	if a.sessionRepo != nil {
		if s, err := a.sessionRepo.Get(ctx, sid); err == nil && s != nil && s.Phase.Tag != protocol.PhaseKindClosed {
			s.Phase = protocol.NewPhaseClosed(a.nowMS(), protocol.SessionCloseDismissed)
			_ = a.sessionRepo.Put(ctx, s, false)
			a.notifySlices(ctx, protocol.SliceMaskSessions)
		}
	}
	a.mu.Lock()
	live, fake := a.liveRuntime, a.fakeRuntime
	a.mu.Unlock()
	if live == nil || fake != nil {
		return nil
	}
	return live.CloseSession(ctx, sid)
}

// ResetChannelSessionsForChannel closes all open channel-owned sessions for channelID (optionally filtered to agentID).
func (a *Service) ResetChannelSessionsForChannel(ctx context.Context, channelID, agentID string) {
	chID := strings.TrimSpace(channelID)
	if chID == "" || a.sessionRepo == nil {
		return
	}
	wantAgent := strings.TrimSpace(agentID)
	sessions, err := a.sessionRepo.ListByOwner(ctx, "channel", chID)
	if err != nil {
		return
	}
	for _, s := range sessions {
		if s.Controller != protocol.SessionControllerChannel || s.Phase.Tag == protocol.PhaseKindClosed {
			continue
		}
		if wantAgent != "" && (s.Profile == nil || !strings.EqualFold(strings.TrimSpace(*s.Profile), wantAgent)) {
			continue
		}
		_ = a.ResetChannelSession(ctx, s.Id)
	}
}

// ChannelSessionPermissionMode returns the persisted or default permission mode for sessionID.
func (a *Service) ChannelSessionPermissionMode(ctx context.Context, sessionID, cwd string) protocol.SessionPermissionMode {
	if strings.TrimSpace(sessionID) != "" {
		if cfg, err := a.sessionRepo.Config(ctx, sessionID); err == nil && cfg != nil && cfg.PermissionMode != nil && *cfg.PermissionMode != "" {
			return *cfg.PermissionMode
		}
	}
	return defaultChannelPermissionMode(cwd)
}

// SetChannelSessionPermissionMode updates a channel resident session's permission mode
// in SQLite and pushes it live to any active OAR runtime session.
func (a *Service) SetChannelSessionPermissionMode(ctx context.Context, sessionID string, mode protocol.SessionPermissionMode) *protocol.ApiError {
	s, err := a.sessionRepo.Get(ctx, sessionID)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	cfg, _ := a.sessionRepo.Config(ctx, sessionID)
	nextCfg := store.SessionConfig{}
	if cfg != nil {
		nextCfg = *cfg
	}
	mCopy := mode
	nextCfg.PermissionMode = &mCopy
	if err := a.sessionRepo.PutConfig(ctx, sessionID, nextCfg); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.Policy = protocol.ExecutionPolicyDirectCwd(s.Policy.Repo, mode)
	if err := a.sessionRepo.Put(ctx, s, false); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.mu.Lock()
	live, fake := a.liveRuntime, a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		_ = live.SetConfig(ctx, sessionID, nil, nil, &mCopy, nil)
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	return nil
}

// ChannelSessionActive reports whether sessionID currently has an active in-flight turn.
func (a *Service) ChannelSessionActive(sessionID string) bool {
	if strings.TrimSpace(sessionID) == "" {
		return false
	}
	a.mu.Lock()
	live, fake := a.liveRuntime, a.fakeRuntime
	a.mu.Unlock()
	if live == nil || fake != nil {
		return false
	}
	return live.HasActiveTurn(sessionID)
}

// IsFakeRuntime reports whether the agent service is running in deterministic offline fake mode.
func (a *Service) IsFakeRuntime() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fakeRuntime != nil
}

func liveWorkingPreview(raw string, maxRunes int) string {
	flat := strings.Join(strings.Fields(raw), " ")
	if flat == "" {
		return ""
	}
	runes := []rune(flat)
	if len(runes) <= maxRunes {
		return flat
	}
	return "…" + strings.TrimSpace(string(runes[len(runes)-(maxRunes-1):]))
}

func liveToolWorkingLabel(name string, meta *sessionmodel.ToolMeta) string {
	cand := ""
	if meta != nil {
		switch {
		case strings.TrimSpace(meta.Summary) != "":
			cand = meta.Summary
		case strings.TrimSpace(meta.Command) != "":
			cand = meta.Command
		case strings.TrimSpace(meta.FilePath) != "":
			cand = filepath.Base(strings.TrimSpace(meta.FilePath))
		case strings.TrimSpace(meta.Query) != "":
			cand = meta.Query
		case strings.TrimSpace(meta.McpTool) != "":
			cand = meta.McpTool
		case strings.TrimSpace(meta.URL) != "":
			cand = meta.URL
		}
	}
	if strings.TrimSpace(cand) == "" {
		cand = name
	}
	flat := strings.Join(strings.Fields(cand), " ")
	runes := []rune(flat)
	if len(runes) > 72 {
		return strings.TrimSpace(string(runes[:71])) + "…"
	}
	return flat
}
