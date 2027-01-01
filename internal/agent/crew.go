package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

const (
	crewMaxPromptSkillRunes  = 12000
	crewMaxBotPreviewRunes   = 240
	crewMaxRecalledMemLines  = 8
)

type crewBotSummary struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Runtime       string   `json:"runtime"`
	Spawnable     bool     `json:"spawnable"`
	Model         string   `json:"model,omitempty"`
	Effort        string   `json:"effort,omitempty"`
	Skills        []string `json:"skills"`
	PromptPreview string   `json:"promptPreview,omitempty"`
}

type crewToolSpawnInput struct {
	Bot            string   `json:"bot"`
	Runtime        string   `json:"runtime"`
	Task           string   `json:"task"`
	Images         []string `json:"images"`
	Name           string   `json:"name"`
	Cwd            string   `json:"cwd"`
	Model          *string  `json:"model"`
	Effort         *string  `json:"effort"`
	ServiceTier    *string  `json:"serviceTier"`
	Resume         *string  `json:"resume"`
	Fork           *string  `json:"fork"`
	Ephemeral      bool     `json:"ephemeral"`
	PermissionMode *string  `json:"permissionMode"`
}

func (a *Service) bindCrewHooks() {
	rt := a.runtimePort()
	if rt == nil {
		return
	}
	rt.SetCrewHooks(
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
	rt := a.runtimePort()
	if rt == nil {
		return
	}
	if snap := rt.CrewSnapshot(sid); snap != nil {
		_ = a.sessionRepo.PutCrew(ctx, sid, snap)
		a.syncIssueCollaboratorsFromCrew(ctx, sid, snap)
	}
}

func (a *Service) syncIssueCollaboratorsFromCrew(ctx context.Context, parentSID string, snap *protocol.SessionCrewSnapshot) {
	if snap == nil || a.sessionRepo == nil {
		return
	}
	parent, err := a.sessionRepo.Get(ctx, parentSID)
	if err != nil || parent == nil || parent.Subject == nil || parent.Subject.Kind != protocol.SessionSubjectKindIssue || parent.Subject.Id == "" {
		return
	}
	issueID := parent.Subject.Id
	existing, err := a.sessionRepo.ListByOwner(ctx, "issue", issueID)
	if err != nil {
		return
	}
	byBot := make(map[string]protocol.Session, len(existing))
	for _, s := range existing {
		if s.Profile != nil && *s.Profile != "" {
			byBot[strings.ToLower(*s.Profile)] = s
		}
	}
	for _, m := range snap.Members {
		key := strings.ToLower(strings.TrimSpace(m.Name))
		if m.ID != "" {
			if _, ok := byBot[strings.ToLower(m.ID)]; ok {
				key = strings.ToLower(m.ID)
			}
		}
		sess, ok := byBot[key]
		if !ok {
			for k, cand := range byBot {
				if strings.EqualFold(cand.Name, m.Name) || (cand.Profile != nil && strings.EqualFold(*cand.Profile, m.ID)) {
					sess = cand
					key = k
					ok = true
					break
				}
			}
		}
		if !ok || sess.Id == parentSID {
			continue
		}
		a.updateCollaboratorState(ctx, sess, m.Status == sessionmodel.CrewStatusRunning, m.SessionID)
	}
}

func (a *Service) updateCollaboratorState(ctx context.Context, sess protocol.Session, running bool, childNativeID string) {
	wantWorking := running
	isWorking := sess.Phase.Tag == protocol.PhaseKindWorking
	if wantWorking != isWorking {
		if wantWorking {
			sess.Phase = protocol.NewPhaseWorking(a.nowMS(), protocol.SessionActionThinking, "working")
		} else {
			sess.Phase = protocol.NewPhaseResting()
		}
		_ = a.sessionRepo.Put(ctx, &sess, false)
	}
	if trimmed := strings.TrimSpace(childNativeID); trimmed != "" {
		if extra, err := a.sessionRepo.Extra(ctx, sess.Id); err == nil {
			if extra == nil || extra.AgentSession == nil || *extra.AgentSession != trimmed {
				next := store.SessionExtra{AgentSession: &trimmed}
				if extra != nil {
					next.Run = extra.Run
				}
				_ = a.sessionRepo.PutExtra(ctx, sess.Id, next)
			}
		}
	}
}

func (a *Service) deliverIdleSubagentReports(ctx context.Context, sessionID string, reports []sessionmodel.SubagentReport) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || len(reports) == 0 || a.sessionRepo == nil {
		return
	}
	rt := a.runtimePort()
	if rt != nil && rt.HasActiveTurn(sid) {
		return
	}
	cfg, _ := a.sessionRepo.Config(ctx, sid)
	runID := xid.Prefixed("run")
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
		batch := make([]protocol.SessionEvent, 0, len(reports))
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
		return batch, nil
	})
	if err != nil || s == nil {
		return
	}
	a.notifySessionEvent(sid)
	if rt != nil {
		a.startTurn(ctx, rt, s, cfg, runID, lastSeq, protocol.SessionSendInput{Text: wakeupPrompt})
	}
}

// CrewMcpToolDefs returns the VibeValley Crew delegation tool schemas (`bots` plus the 8 upstream `oar mcp` tools).
func (a *Service) CrewMcpToolDefs() []oarmcp.ToolDef {
	rt := a.runtimePort()
	if rt == nil {
		return nil
	}
	base := rt.CrewMcpToolDefs()
	if len(base) == 0 {
		return nil
	}
	out := make([]oarmcp.ToolDef, 0, len(base)+1)
	out = append(out, oarmcp.ToolDef{
		Name:         "bots",
		Description:  "List enabled specialist VibeValley Bots (with runtime, availability, model, effort, skills, and prompt preview) for crew/spawn or crew/run.",
		InputSchema:  json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"bots":{"type":"array"}},"required":["bots"]}`),
	})
	for _, def := range base {
		if def.Name == "run" || def.Name == "spawn" {
			def = patchCrewSpawnToolDef(def)
		}
		out = append(out, def)
	}
	return out
}

type crewSpawnJSONSchema struct {
	Type       string                     `json:"type"`
	Properties map[string]json.RawMessage `json:"properties"`
	Required   []string                   `json:"required,omitempty"`
}

func patchCrewSpawnToolDef(def oarmcp.ToolDef) oarmcp.ToolDef {
	if def.Name == "run" {
		def.Description = "Spawn (or resume/fork) a specialist VibeValley Bot or raw runtime subagent and wait for its first turn report. Passing `bot` automatically loads its runtime, model, effort, persona, attached skills, and recalled memories."
	} else {
		def.Description = "Spawn a specialist VibeValley Bot or raw runtime subagent asynchronously in the background and return its handle immediately. Passing `bot` automatically loads its runtime, model, effort, persona, attached skills, and recalled memories."
	}
	var schema crewSpawnJSONSchema
	if err := json.Unmarshal(def.InputSchema, &schema); err != nil {
		return def
	}
	if schema.Properties == nil {
		schema.Properties = make(map[string]json.RawMessage)
	}
	schema.Properties["bot"] = json.RawMessage(`{"type":"string","description":"Optional specialist VibeValley Bot id, name, or @handle (see crew/bots). Either bot or runtime must be provided."}`)
	schema.Properties["permissionMode"] = json.RawMessage(`{"type":"string","enum":["bypass","plan"],"description":"Optional permission policy override for unattended Crew subagents (only bypass or plan)."}`)
	schema.Required = []string{"task"}
	if raw, err := json.Marshal(schema); err == nil {
		def.InputSchema = raw
	}
	return def
}

// CallCrewMcpTool invokes one of the VibeValley Crew delegation tools bound to sessionID.
func (a *Service) CallCrewMcpTool(
	ctx context.Context,
	sessionID string,
	toolName string,
	args json.RawMessage,
) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	rt := a.runtimePort()
	if rt == nil {
		return oarmcp.ErrorToolResult("live runtime bridge unavailable"), nil
	}
	name := strings.TrimSpace(toolName)
	if name == "bots" {
		return a.crewBotsListResult(ctx, rt), nil
	}
	sid := strings.TrimSpace(sessionID)
	var fallbackCwd string
	var parentRepo *string
	var parentIssueID string
	if sid != "" && a.sessionRepo != nil {
		if sess, err := a.sessionRepo.Get(ctx, sid); err == nil && sess != nil {
			if sess.Cwd != nil {
				fallbackCwd = strings.TrimSpace(*sess.Cwd)
			}
			if sess.Policy.Repo != nil && strings.TrimSpace(*sess.Policy.Repo) != "" {
				r := strings.TrimSpace(*sess.Policy.Repo)
				parentRepo = &r
			}
			if sess.Subject != nil && sess.Subject.Kind == protocol.SessionSubjectKindIssue && strings.TrimSpace(sess.Subject.Id) != "" {
				parentIssueID = strings.TrimSpace(sess.Subject.Id)
			}
		}
	}
	if name == "spawn" || name == "run" {
		opts, botID, earlyRes, rpcErr := a.resolveCrewSpawnRequest(ctx, rt, parentRepo, parentIssueID, fallbackCwd, name, args)
		if rpcErr != nil {
			return oarmcp.ToolCallResult{}, rpcErr
		}
		if earlyRes != nil {
			return *earlyRes, nil
		}
		collabSess := a.prepareIssueCollaboratorSession(ctx, parentIssueID, botID, opts.Runtime, parentRepo, fallbackCwd, &opts)
		res, rpcErr := rt.CrewSpawnResolved(ctx, sid, fallbackCwd, opts, botID, name == "run")
		a.finishIssueCollaboratorSpawn(ctx, collabSess, res, name == "run")
		a.persistLiveCrewSnapshot(ctx, sid)
		return res, rpcErr
	}
	res, rpcErr := rt.CallCrewMcpTool(ctx, sid, fallbackCwd, name, args)
	a.persistLiveCrewSnapshot(ctx, sid)
	return res, rpcErr
}

func (a *Service) crewBotsListResult(ctx context.Context, rt RuntimePort) oarmcp.ToolCallResult {
	runtimes := a.RuntimeList(ctx)
	spawnableByRT := make(map[string]bool, len(runtimes))
	for _, info := range runtimes {
		spawnableByRT[NormalizeRuntimeAlias(info.Id)] = info.Installation.Status == protocol.InstallationStatusAvailable
	}
	bots := a.List(ctx)
	out := make([]crewBotSummary, 0, len(bots))
	for _, ag := range bots {
		if !ag.Enabled || strings.EqualFold(ag.Id, "orchestrator") {
			continue
		}
		normRT := NormalizeRuntimeAlias(ag.Runtime)
		spawnable := spawnableByRT[normRT]
		if !spawnable && rt != nil {
			a.mu.Lock()
			settings := a.runtimeSettingsForLocked(normRT)
			a.mu.Unlock()
			if cached, ok := rt.CachedRuntimeInfo(normRT, settings); ok {
				spawnable = cached.Installation.Status == protocol.InstallationStatusAvailable
			}
		}
		skills := ag.Skills
		if skills == nil {
			skills = []string{}
		}
		out = append(out, crewBotSummary{
			ID:            ag.Id,
			Name:          ag.Name,
			Runtime:       normRT,
			Spawnable:     spawnable,
			Model:         ag.Model,
			Effort:        ag.Effort,
			Skills:        skills,
			PromptPreview: truncateCrewRunes(strings.TrimSpace(ag.Persona), crewMaxBotPreviewRunes),
		})
	}
	return oarmcp.StructuredToolResult(struct {
		Bots []crewBotSummary `json:"bots"`
	}{Bots: out}, false)
}

func (a *Service) resolveCrewSpawnRequest(
	ctx context.Context,
	_ RuntimePort,
	parentRepo *string,
	parentIssueID string,
	_ string,
	toolName string,
	rawArgs json.RawMessage,
) (oar.SpawnOptions, string, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
	var in crewToolSpawnInput
	trimmed := bytes.TrimSpace(rawArgs)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := json.Unmarshal(trimmed, &in); err != nil {
			return oar.SpawnOptions{}, "", nil, oarmcp.InvalidParams(fmt.Sprintf("invalid arguments for %s: %v", toolName, err))
		}
	}
	if strings.TrimSpace(in.Task) == "" && len(in.Images) == 0 {
		errRes := oarmcp.ErrorToolResult("task is required")
		return oar.SpawnOptions{}, "", &errRes, nil
	}
	permMode, rpcErr := parseCrewPermissionModeArg(in.PermissionMode)
	if rpcErr != nil {
		return oar.SpawnOptions{}, "", nil, rpcErr
	}

	runtimeID := strings.TrimSpace(in.Runtime)
	name := strings.TrimSpace(in.Name)
	model := copyOptString(in.Model)
	effort := copyOptString(in.Effort)
	botCfg, earlyRes := a.resolveCrewBotDefaults(ctx, in.Bot, parentRepo, parentIssueID, in.Task, runtimeID, name, model, effort)
	if earlyRes != nil {
		return oar.SpawnOptions{}, "", earlyRes, nil
	}
	runtimeID, name, model, effort = botCfg.runtimeID, botCfg.name, botCfg.model, botCfg.effort

	normRT := NormalizeRuntimeAlias(runtimeID)
	if normRT == "" {
		return oar.SpawnOptions{}, "", nil, oarmcp.InvalidParams("either bot or runtime is required")
	}

	model, effort, envVars := a.mergeCrewRuntimeDefaults(normRT, model, effort, botCfg.env)

	var fork *oarcore.SessionFork
	if in.Fork != nil && strings.TrimSpace(*in.Fork) != "" {
		fork = &oarcore.SessionFork{SessionID: strings.TrimSpace(*in.Fork)}
	}

	return oar.SpawnOptions{
		Runtime:            normRT,
		Task:               in.Task,
		Images:             in.Images,
		Name:               name,
		Cwd:                strings.TrimSpace(in.Cwd),
		Model:              model,
		Effort:             effort,
		ServiceTier:        in.ServiceTier,
		Resume:             in.Resume,
		Fork:               fork,
		Ephemeral:          in.Ephemeral,
		Env:                envVars,
		PermissionMode:     permMode,
		AppendSystemPrompt: botCfg.appendSys,
	}, botCfg.botID, nil, nil
}

type crewBotDefaults struct {
	botID     string
	runtimeID string
	name      string
	model     *string
	effort    *string
	env       map[string]string
	appendSys *string
}

func (a *Service) resolveCrewBotDefaults(
	ctx context.Context,
	rawBot string,
	parentRepo *string,
	parentIssueID string,
	task, runtimeID, name string,
	model, effort *string,
) (crewBotDefaults, *oarmcp.ToolCallResult) {
	out := crewBotDefaults{
		runtimeID: runtimeID,
		name:      name,
		model:     model,
		effort:    effort,
	}
	trimmedBot := strings.TrimSpace(rawBot)
	if trimmedBot == "" {
		return out, nil
	}
	bot, ok := a.ResolveChannelAgent(ctx, trimmedBot)
	if !ok {
		errRes := oarmcp.ErrorToolResult(a.unknownCrewBotMessage(ctx, trimmedBot))
		return out, &errRes
	}
	out.botID = bot.Id
	out.env = bot.Env
	out.runtimeID = cmp.Or(out.runtimeID, bot.Runtime)
	out.name = cmp.Or(out.name, bot.Name, bot.Id)
	if out.model == nil {
		out.model = copyOptString(&bot.Model)
	}
	if out.effort == nil {
		out.effort = copyOptString(&bot.Effort)
	}
	if sys := a.buildBotCrewSystemPrompt(ctx, bot, parentRepo, parentIssueID, out.runtimeID, task); sys != "" {
		out.appendSys = &sys
	}
	return out, nil
}

func (a *Service) unknownCrewBotMessage(ctx context.Context, botName string) string {
	var avail []string
	for _, ag := range a.List(ctx) {
		if ag.Enabled && !strings.EqualFold(ag.Id, "orchestrator") {
			avail = append(avail, ag.Id)
		}
	}
	msg := fmt.Sprintf("unknown or disabled bot %q", botName)
	if len(avail) > 0 {
		msg += "; available bots: " + strings.Join(avail, ", ")
	}
	return msg
}

func (a *Service) mergeCrewRuntimeDefaults(normRT string, model, effort *string, botEnv map[string]string) (*string, *string, []oarcore.EnvVar) {
	a.mu.Lock()
	rtSettings := a.runtimeSettingsForLocked(normRT)
	a.mu.Unlock()
	if model == nil {
		model = copyOptString(&rtSettings.DefaultModel)
	}
	if effort == nil {
		effort = copyOptString(&rtSettings.DefaultEffort)
	}
	envMap := make(map[string]string, len(rtSettings.Env)+len(botEnv))
	maps.Copy(envMap, rtSettings.Env)
	maps.Copy(envMap, botEnv)
	var envVars []oarcore.EnvVar
	for k, v := range envMap {
		if strings.TrimSpace(k) != "" {
			envVars = append(envVars, oarcore.EnvVar{Key: k, Value: v})
		}
	}
	return model, effort, envVars
}

func (a *Service) prepareIssueCollaboratorSession(
	ctx context.Context,
	issueID, botID, runtimeID string,
	repo *string,
	cwd string,
	opts *oar.SpawnOptions,
) *protocol.Session {
	if issueID == "" || botID == "" || a.sessionRepo == nil {
		return nil
	}
	collabID := fmt.Sprintf("sess_iss_%s_%s", issueID, botID)
	sess, err := a.sessionRepo.Get(ctx, collabID)
	if err != nil {
		return nil
	}
	now := a.nowMS()
	if sess == nil {
		role := protocol.AgentRoleWorker
		mode := protocol.SessionModeExecute
		subj := protocol.SessionSubjectIssue(issueID)
		profileID := botID
		name := botID
		if ag, ok := a.ResolveChannelAgent(ctx, botID); ok && strings.TrimSpace(ag.Name) != "" {
			name = ag.Name
		}
		var cwdPtr *string
		if strings.TrimSpace(cwd) != "" {
			c := strings.TrimSpace(cwd)
			cwdPtr = &c
		}
		created := protocol.Session{
			Id:         collabID,
			Controller: protocol.SessionControllerIssueBoard,
			Role:       &role,
			Subject:    &subj,
			Mode:       &mode,
			Name:       name,
			Profile:    &profileID,
			Runtime:    runtimeID,
			Cwd:        cwdPtr,
			Policy:     protocol.ExecutionPolicyDirectCwd(repo, protocol.SessionPermissionModeAcceptEdits),
			Bindings:   []protocol.ContextRef{},
			HiredAt:    now,
			Phase:      protocol.NewPhaseWorking(now, protocol.SessionActionThinking, "working"),
		}
		if err := a.sessionRepo.Put(ctx, &created, false); err != nil {
			return nil
		}
		sess = &created
	} else {
		if opts.Resume == nil && NormalizeRuntimeAlias(sess.Runtime) == runtimeID {
			if extra, eErr := a.sessionRepo.Extra(ctx, collabID); eErr == nil && extra != nil && extra.AgentSession != nil && strings.TrimSpace(*extra.AgentSession) != "" {
				rid := strings.TrimSpace(*extra.AgentSession)
				opts.Resume = &rid
			}
		}
		sess.Runtime = runtimeID
		sess.Phase = protocol.NewPhaseWorking(now, protocol.SessionActionThinking, "working")
		_ = a.sessionRepo.Put(ctx, sess, false)
	}
	return sess
}

func (a *Service) finishIssueCollaboratorSpawn(ctx context.Context, sess *protocol.Session, res oarmcp.ToolCallResult, waited bool) {
	if sess == nil || a.sessionRepo == nil {
		return
	}
	var childNativeID string
	if !res.IsError && len(res.Content) > 0 {
		var meta struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal([]byte(res.Content[0].Text), &meta) == nil {
			childNativeID = strings.TrimSpace(meta.SessionID)
		}
	}
	a.updateCollaboratorState(ctx, *sess, !res.IsError && !waited, childNativeID)
}

func (a *Service) buildBotCrewSystemPrompt(ctx context.Context, bot protocol.Agent, repo *string, issueID, runtimeID, task string) string {
	var sections []string
	displayName := cmp.Or(strings.TrimSpace(bot.Name), bot.Id)
	sections = append(sections, fmt.Sprintf("You are acting as specialist Bot %q (id=%s).", displayName, bot.Id))
	if persona := strings.TrimSpace(bot.Persona); persona != "" {
		sections = append(sections, persona)
	}
	if strings.TrimSpace(issueID) != "" {
		issueCtx := fmt.Sprintf("## Issue Collaboration Context\nActive issue id: `%s`.\nRecord findings, pass/fail verdicts, and before/after screenshot evidence directly on this issue via `issue_acceptance_record` (`add_finding`, `check_row`, `attach_compare`), and post a concise summary via `issue_comment`.", strings.TrimSpace(issueID))
		if NormalizeRuntimeAlias(runtimeID) == "codex" {
			issueCtx += "\nFor desktop or browser interaction checks, prefer Codex's native `computer_use` / `browser_use` tools; use VibeValley MCP to write results back to the issue."
		}
		sections = append(sections, issueCtx)
	}
	if len(bot.Skills) > 0 {
		skillByID := make(map[string]protocol.Skill)
		for _, sk := range a.SkillList(ctx) {
			skillByID[strings.ToLower(sk.Id)] = sk
		}
		var skillBuf strings.Builder
		used := 0
		for _, sid := range bot.Skills {
			sk, ok := skillByID[strings.ToLower(strings.TrimSpace(sid))]
			if !ok || strings.TrimSpace(sk.Body) == "" {
				continue
			}
			block := fmt.Sprintf("## Skill: %s (%s)\n%s", cmp.Or(sk.Name, sk.Id), sk.Id, strings.TrimSpace(sk.Body))
			remaining := crewMaxPromptSkillRunes - used
			if remaining <= 0 {
				break
			}
			blockRunes := []rune(block)
			if len(blockRunes) > remaining {
				block = truncateCrewRunes(block, remaining)
			}
			if skillBuf.Len() > 0 {
				skillBuf.WriteString("\n\n")
			}
			skillBuf.WriteString(block)
			used += len([]rune(block))
		}
		if skillBuf.Len() > 0 {
			sections = append(sections, skillBuf.String())
		}
	}
	query := strings.TrimSpace(task)
	var queryPtr *string
	if query != "" {
		queryPtr = &query
	}
	if recall, err := a.MemoryRecall(ctx, protocol.MemoryRecallInput{Agent: bot.Id, Repo: repo, Text: queryPtr}); err == nil && len(recall.Lines) > 0 {
		limit := min(len(recall.Lines), crewMaxRecalledMemLines)
		sections = append(sections, "Long-term memories:\n"+strings.Join(recall.Lines[:limit], "\n"))
	}
	return strings.Join(sections, "\n\n")
}

func parseCrewPermissionModeArg(raw *string) (*oarcore.PermissionMode, *oarmcp.RpcError) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	var mode oarcore.PermissionMode
	switch strings.ToLower(trimmed) {
	case "plan":
		mode = oarcore.PermissionPlan
	case "bypass":
		mode = oarcore.PermissionBypass
	default:
		return nil, oarmcp.InvalidParams(fmt.Sprintf("invalid permissionMode %q for unattended Crew subagent: only bypass or plan is supported (no interactive approval UI)", trimmed))
	}
	return &mode, nil
}

func truncateCrewRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

func (a *Service) resolveCrewSnapshot(ctx context.Context, sessionID string) *protocol.SessionCrewSnapshot {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return nil
	}
	if rt := a.runtimePort(); rt != nil {
		if snap := rt.CrewSnapshot(sid); snap != nil {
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
	rt := a.runtimePort()
	if rt == nil {
		return protocol.SessionCrewSendResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "live runtime bridge unavailable")
	}
	res, err := rt.CrewSend(ctx, req.Id, req.MemberId, req.Message, req.Mode)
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
	rt := a.runtimePort()
	if rt == nil {
		return protocol.SessionCrewStopResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "live runtime bridge unavailable")
	}
	closeMember := req.Close != nil && *req.Close
	res, err := rt.CrewStop(ctx, req.Id, req.MemberId, closeMember)
	if err != nil {
		return protocol.SessionCrewStopResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	a.persistLiveCrewSnapshot(ctx, req.Id)
	a.notifySessionEvent(req.Id)
	return res, nil
}
