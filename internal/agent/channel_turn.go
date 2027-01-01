package agent

import (
	"context"
	"maps"
	"path/filepath"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

func sessionPolicyRepo(s *protocol.Session) string {
	if s == nil || s.Policy.Repo == nil {
		return ""
	}
	return strings.TrimSpace(*s.Policy.Repo)
}

func defaultChannelPermissionMode(repoName, cwd string) protocol.SessionPermissionMode {
	if strings.TrimSpace(repoName) != "" || strings.TrimSpace(cwd) != "" {
		return protocol.SessionPermissionModeAcceptEdits
	}
	return protocol.SessionPermissionModePlan
}

func (a *Service) defaultChannelRuntime() string {
	a.mu.Lock()
	rt := a.runtime
	settingsSnap := a.snapshotRuntimeSettingsLocked()
	a.mu.Unlock()
	if rt == nil {
		return "antigravity"
	}
	defaultSettings := loadRuntimePresets("zh").DefaultSettings
	for _, cand := range []string{"claude", "codex", "antigravity", "vivian"} {
		settings := defaultSettings
		if saved, ok := settingsSnap[cand]; ok {
			settings = saved
		}
		if info, ok := rt.CachedRuntimeInfo(cand, settings); ok && info.Installation.Status == protocol.InstallationStatusAvailable {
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

func blankCodeRange(out []rune, start, end int) {
	for p := start; p < end && p < len(out); p++ {
		if out[p] != '\n' {
			out[p] = ' '
		}
	}
}

func skipFencedCodeBlock(runes []rune, start int) (int, bool) {
	n := len(runes)
	if (runes[start] != '`' && runes[start] != '~') || (start > 0 && runes[start-1] != '\n') {
		return start, false
	}
	fence := runes[start]
	k := start
	for k < n && runes[k] == fence {
		k++
	}
	fenceLen := k - start
	if fenceLen < 3 {
		return start, false
	}
	for j := k; j < n; j++ {
		if runes[j] != '\n' {
			continue
		}
		m := j + 1
		for m < n && runes[m] == fence {
			m++
		}
		if m-(j+1) >= fenceLen {
			return m, true
		}
	}
	return n, true
}

func skipInlineCodeSpan(runes []rune, start int) (int, bool) {
	if runes[start] != '`' {
		return start, false
	}
	n := len(runes)
	k := start
	for k < n && runes[k] == '`' {
		k++
	}
	tickLen := k - start
	for j := k; j < n; j++ {
		if runes[j] != '`' {
			continue
		}
		m := j
		for m < n && runes[m] == '`' {
			m++
		}
		if m-j == tickLen {
			return m, true
		}
		j = m - 1
	}
	return k, false
}

func stripMarkdownCodeForMentions(text string) string {
	if !strings.Contains(text, "`") && !strings.Contains(text, "~") {
		return text
	}
	runes := []rune(text)
	out := make([]rune, len(runes))
	copy(out, runes)
	for i := 0; i < len(runes); {
		if end, ok := skipFencedCodeBlock(runes, i); ok {
			blankCodeRange(out, i, end)
			i = end
			continue
		}
		if end, ok := skipInlineCodeSpan(runes, i); ok {
			blankCodeRange(out, i, end)
			i = end
			continue
		} else if end > i {
			i = end
			continue
		}
		i++
	}
	return string(out)
}

// ExtractExplicitAgentMentions returns all distinct enabled Agent profiles explicitly
// @mentioned in text, preserving order of appearance.
func (a *Service) ExtractExplicitAgentMentions(ctx context.Context, text string) []protocol.Agent {
	cleaned := stripMarkdownCodeForMentions(text)
	if !strings.Contains(cleaned, "@") {
		return nil
	}
	runes := []rune(cleaned)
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

	id := xid.Prefixed("sess")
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
	permMode := defaultChannelPermissionMode(spec.RepoName, cwd)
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
	return id, nil
}

// RunChannelTurnSync executes one serialized turn on a channel resident session and returns the assistant's reply text.
func (a *Service) RunChannelTurnSync(
	ctx context.Context,
	sessionID string,
	agentProfile protocol.Agent,
	prompt string,
	systemContext string,
	attachmentIDs []string,
	callbacks *ChannelTurnCallbacks,
) (string, *protocol.ApiError) {
	if strings.TrimSpace(prompt) == "" {
		if len(attachmentIDs) == 0 {
			return "", nil
		}
		prompt = "Please inspect the attached file(s)."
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
	runID := xid.Prefixed("run")
	nextSeq := maxSeq + 1
	userEv := protocol.NewSessionEvent(nextSeq, 1, now, protocol.SessionEventTypeUserMessage, prompt)
	userEv.Run = &runID
	batch := []protocol.SessionEvent{userEv}

	a.mu.Lock()
	rt := a.runtime
	rtID := NormalizeRuntimeAlias(s.Runtime)
	rtSettings := a.runtimeSettings[rtID]
	mcpURLFn := a.mcpURL
	a.mu.Unlock()

	if err := a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: sessionID,
		Events:    batch,
	}}); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.Runs++
	s.Phase = protocol.NewPhaseWorking(now, protocol.SessionActionThinking, "working")
	_ = a.sessionRepo.Put(ctx, s, false)

	if rt == nil {
		s.Phase = protocol.NewPhaseResting()
		_ = a.sessionRepo.Put(ctx, s, false)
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

	machineID := protocol.LocalMachineId
	if s.Machine != nil && strings.TrimSpace(*s.Machine) != "" {
		machineID = strings.TrimSpace(*s.Machine)
	}
	noQuestions := false
	openReq := LiveSessionOpen{
		SessionID:          sessionID,
		MachineID:          machineID,
		RuntimeID:          rtID,
		Cwd:                cwd,
		PermissionMode:     defaultChannelPermissionMode(sessionPolicyRepo(s), cwd),
		UserQuestions:      &noQuestions,
		BinPath:            binPath,
		Env:                envMap,
		Resume:             resumeID,
		AppendSystemPrompt: sysPromptPtr,
	}
	if userEv.Seq > 1 {
		openReq.HandoffContext = func() string {
			return a.buildSessionHandoffForTurn(context.Background(), sessionID, rtID, userEv.Seq)
		}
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
	if callbacks != nil && callbacks.OnPermissionRequest != nil {
		writer.onPermNotify = callbacks.OnPermissionRequest
	}
	liveAtts := a.resolveLiveAttachments(ctx, attachmentIDs)
	turnErr := rt.SendTurn(ctx, LiveTurnRequest{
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
	rt := a.runtimePort()
	if rt == nil {
		return false, nil
	}
	steered, err := rt.SteerSession(ctx, sessionID, trimmed)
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
	rt := a.runtimePort()
	if rt == nil {
		return nil
	}
	return rt.StopSession(ctx, sessionID)
}

// ResetChannelSession closes and disposes the live OAR process for sessionID.
// ResetChannelSession closes a channel session in SQLite and disposes any live OAR process.
func (a *Service) ResetChannelSession(ctx context.Context, sessionID string) error {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return nil
	}
	if a.sessionRepo != nil {
		if s, err := a.sessionRepo.Get(ctx, sid); err == nil && s != nil && s.Phase.Tag != protocol.PhaseKindClosed {
			s.Phase = protocol.NewPhaseClosed(a.nowMS(), protocol.SessionCloseDismissed)
			s.PendingAction = nil
			s.PendingRequestId = nil
			_ = a.sessionRepo.Put(ctx, s, true)
		}
	}
	if a.inboxRepo != nil {
		_ = a.inboxRepo.SettleBySubjectAndKinds(ctx, store.InboxRecipientUser, "self", store.InboxSubjectSession, sid, []store.InboxEntryKind{store.InboxEntryApproval, store.InboxEntryQuestion}, store.InboxStatusCancelled, a.nowMS())
	}
	rt := a.runtimePort()
	if rt == nil || rt.IsFake() {
		return nil
	}
	return rt.CloseSession(ctx, sid)
}

// ChannelSessionPermissionMode returns the persisted or default permission mode for sessionID.
func (a *Service) ChannelSessionPermissionMode(ctx context.Context, sessionID, repoName, cwd string) protocol.SessionPermissionMode {
	if strings.TrimSpace(sessionID) != "" {
		if cfg, err := a.sessionRepo.Config(ctx, sessionID); err == nil && cfg != nil && cfg.PermissionMode != nil && *cfg.PermissionMode != "" {
			return *cfg.PermissionMode
		}
	}
	return defaultChannelPermissionMode(repoName, cwd)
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
	if rt := a.runtimePort(); rt != nil {
		_ = rt.SetConfig(ctx, sessionID, nil, nil, &mCopy, nil)
	}
	return nil
}

// ChannelSessionActive reports whether sessionID currently has an active in-flight turn.
func (a *Service) ChannelSessionActive(sessionID string) bool {
	if strings.TrimSpace(sessionID) == "" {
		return false
	}
	rt := a.runtimePort()
	if rt == nil {
		return false
	}
	return rt.HasActiveTurn(sessionID)
}

// IsFakeRuntime reports whether the agent service is running in deterministic offline fake mode.
func (a *Service) IsFakeRuntime() bool {
	rt := a.runtimePort()
	return rt != nil && rt.IsFake()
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
