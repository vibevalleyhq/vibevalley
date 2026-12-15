package projects

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func (pg *Page) submitChatComposer(s *shell.Shell, repo *RepoEntry, sessionID string) {
	draft := strings.TrimSpace(pg.ChatDraft.Get())
	if sq, ok := chat.SlashQuery(draft); ok && sq != "" {
		pg.mu.Lock()
		cmds := append([]SessionSlashCommand(nil), pg.SlashCommands...)
		pg.mu.Unlock()
		matches := SlashItems(cmds, sq)
		if len(matches) > 0 && strings.EqualFold(matches[0].Name, sq) && matches[0].Action != "" {
			pg.executeSlashItem(s, repo, sessionID, matches[0])
			return
		}
	}
	pg.mu.Lock()
	pg.HistoryIdx = 0
	pg.HistorySavedDraft = ""
	pg.HistoryRecalled = ""
	if pg.DraftBySessionID != nil {
		delete(pg.DraftBySessionID, sessionDraftKey(repo, sessionID))
	}
	targetKey := pg.sessionKeyForRepoSessionLocked(repo, sessionID)
	attIDs, attNames := pg.readComposerAttachmentsForKeyLocked(targetKey)
	if draft == "" && len(attIDs) == 0 {
		pg.mu.Unlock()
		return
	}
	effs := pg.stepTurnLocked(targetKey, TurnEvent{
		Kind: TurnEvSubmitPrompt,
		Prompt: chat.QueuedPrompt{
			Text:        draft,
			Attachments: attIDs,
			AttachNames: attNames,
		},
	})
	pg.mu.Unlock()
	pg.jumpChatFeedToLatest()
	pg.runTurnEffects(s, repo, sessionID, targetKey, effs, false)
}

func (pg *Page) selectChatAgent(s *shell.Shell, agentID, runtimeID string) {
	pg.mu.Lock()
	pg.ActiveAgentID = agentID

	var (
		probeModelsRT string
		tg            *kitcore.TaskGroup
	)

	if runtimeID != "" {
		prevRuntime := pg.ActiveRuntime
		runtimeChanged := !sameRuntimeID(prevRuntime, runtimeID)
		pg.ActiveRuntime = runtimeID
		pg.UserPickedRuntime = true
		if pg.ActivePermissionMode == "" || pg.ActivePermissionMode == defaultPermissionModeForRuntime(prevRuntime) {
			pg.ActivePermissionMode = defaultPermissionModeForRuntime(runtimeID)
		}

		var dm, defEffort string
		hasProbedModels := false
		for _, rt := range pg.Runtimes {
			if sameRuntimeID(rt.Id, runtimeID) {
				dm = defaultModelForRuntimeInfo(rt)
				defEffort = defaultEffortForRuntimeModel(rt, dm)
				hasProbedModels = rt.Models != nil && len(*rt.Models) > 0
				break
			}
		}
		if runtimeChanged || dm != "" {
			pg.ActiveModel = dm
		}
		if defEffort != "" {
			pg.ActiveEffort = defEffort
		}
		if !hasProbedModels {
			probeModelsRT = runtimeID
		}

		// Only update sw.Runtime in-place for pending drafts (SessionID == "");
		// bound sessions keep their server session's runtime until Send rebinds or forks them.
		if repo := pg.activeRepoLocked(); repo != nil {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sw.SessionID() == "" {
				sw.Runtime = runtimeID
			}
		}
	}

	activeKey := pg.ActiveSessionUIKey
	if activeKey.IsEmpty() {
		activeKey = pg.activeSessionKeyLocked()
	}
	if !activeKey.IsEmpty() {
		pg.ensureSessionUIMapLocked()
		ui := pg.SessionUI[activeKey]
		if ui == nil {
			ui = pg.defaultSessionUILocked(runtimeID)
			pg.SessionUI[activeKey] = ui
		}
		ui.ActiveAgentID = pg.ActiveAgentID
		if runtimeID != "" {
			ui.ActiveRuntime = pg.ActiveRuntime
			ui.UserPickedRuntime = true
			ui.ActiveModel = pg.ActiveModel
			ui.ActiveEffort = pg.ActiveEffort
			ui.ActivePermissionMode = pg.ActivePermissionMode
		}
	}

	if probeModelsRT != "" && s != nil && s.Bridge != nil {
		tg = pg.ensureTasksLocked()
	}
	pg.mu.Unlock()

	if probeModelsRT != "" && tg != nil && s != nil && s.Bridge != nil {
		pg.ensureRuntimeModelsAsync(s, tg, probeModelsRT)
	}
	pg.bump(s)
}

func (pg *Page) ensureRuntimeModelsAsync(s *shell.Shell, tg *kitcore.TaskGroup, runtimeID string) {
	if s == nil || s.Bridge == nil || tg == nil || strings.TrimSpace(runtimeID) == "" {
		return
	}
	tg.Go("probe-runtime-models-"+runtimeID, func(_ context.Context) {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		info, err := shell.CallRPC[protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeRefresh, protocol.RuntimeRefreshInput{Id: runtimeID})
		if err != nil {
			return
		}
		dm := defaultModelForRuntimeInfo(info)
		defEffort := defaultEffortForRuntimeModel(info, dm)

		var syncSID, syncModel string
		pg.mu.Lock()
		updated := false
		for i := range pg.Runtimes {
			if sameRuntimeID(pg.Runtimes[i].Id, info.Id) {
				pg.Runtimes[i] = info
				updated = true
				break
			}
		}
		if !updated {
			pg.Runtimes = append(pg.Runtimes, info)
		}
		if sameRuntimeID(pg.ActiveRuntime, runtimeID) && dm != "" && (pg.ActiveModel == "" || !RuntimeHasModel(pg.Runtimes, runtimeID, pg.ActiveModel)) {
			pg.ActiveModel = dm
			if defEffort != "" {
				pg.ActiveEffort = defEffort
			}
			activeKey := pg.ActiveSessionUIKey
			if activeKey.IsEmpty() {
				activeKey = pg.activeSessionKeyLocked()
			}
			if !activeKey.IsEmpty() && pg.SessionUI[activeKey] != nil {
				pg.SessionUI[activeKey].ActiveModel = dm
				if defEffort != "" {
					pg.SessionUI[activeKey].ActiveEffort = defEffort
				}
			}
			if repo := pg.activeRepoLocked(); repo != nil {
				if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sameRuntimeID(sw.Runtime, runtimeID) && sw.SessionID() != "" {
					syncSID = sw.SessionID()
					syncModel = dm
				}
			}
		}
		pg.mu.Unlock()

		if syncSID != "" && syncModel != "" {
			cfgCtx, cfgCancel := rpcTimeoutCtx()
			_, _ = s.Bridge.Call(cfgCtx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
				Id:    syncSID,
				Model: new(syncModel),
			})
			cfgCancel()
		}
		pg.wakeFromBackground(s)
	})
}

func (pg *Page) selectChatModelRPC(s *shell.Shell, sessionID, modelID string) {
	if pg.ModelMenuSig != nil {
		pg.ModelMenuSig.Set(false)
	}
	pg.mu.Lock()
	prevModel := pg.ActiveModel
	pg.ActiveModel = modelID
	targetKey := SessionKey(sessionID)
	if sessionID == "" {
		targetKey = pg.ActiveSessionUIKey
		if targetKey.IsEmpty() {
			targetKey = pg.activeSessionKeyLocked()
		}
	}
	var prevUIModel string
	var hasUI bool
	if !targetKey.IsEmpty() {
		pg.ensureSessionUIMapLocked()
		if ui := pg.SessionUI[targetKey]; ui != nil {
			prevUIModel = ui.ActiveModel
			hasUI = true
			ui.ActiveModel = modelID
		}
	}
	pg.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:    sessionID,
			Model: new(modelID),
		}); err != nil {
			pg.mu.Lock()
			pg.ActiveModel = prevModel
			if hasUI && pg.SessionUI[targetKey] != nil {
				pg.SessionUI[targetKey].ActiveModel = prevUIModel
			}
			pg.mu.Unlock()
			s.NotifyError(locales.CommonModel(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) selectChatEffortRPC(s *shell.Shell, sessionID, effort string) {
	if pg.ModelMenuSig != nil {
		pg.ModelMenuSig.Set(false)
	}
	pg.mu.Lock()
	prevEffort := pg.ActiveEffort
	pg.ActiveEffort = effort
	targetKey := SessionKey(sessionID)
	if sessionID == "" {
		targetKey = pg.ActiveSessionUIKey
		if targetKey.IsEmpty() {
			targetKey = pg.activeSessionKeyLocked()
		}
	}
	var prevUIEffort string
	var hasUI bool
	if !targetKey.IsEmpty() {
		pg.ensureSessionUIMapLocked()
		if ui := pg.SessionUI[targetKey]; ui != nil {
			prevUIEffort = ui.ActiveEffort
			hasUI = true
			ui.ActiveEffort = effort
		}
	}
	pg.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:     sessionID,
			Effort: new(effort),
		}); err != nil {
			pg.mu.Lock()
			pg.ActiveEffort = prevEffort
			if hasUI && pg.SessionUI[targetKey] != nil {
				pg.SessionUI[targetKey].ActiveEffort = prevUIEffort
			}
			pg.mu.Unlock()
			s.NotifyError(locales.ChatThoughtLevel(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) selectPermissionModeRPC(s *shell.Shell, sessionID string, mode protocol.SessionPermissionMode) {
	if pg.ModeMenuSig != nil {
		pg.ModeMenuSig.Set(false)
	}
	pg.mu.Lock()
	prevMode := pg.ActivePermissionMode
	pg.ActivePermissionMode = mode
	targetKey := SessionKey(sessionID)
	if sessionID == "" {
		targetKey = pg.ActiveSessionUIKey
		if targetKey.IsEmpty() {
			targetKey = pg.activeSessionKeyLocked()
		}
	}
	var prevUIMode protocol.SessionPermissionMode
	var hasUI bool
	if !targetKey.IsEmpty() {
		pg.ensureSessionUIMapLocked()
		if ui := pg.SessionUI[targetKey]; ui != nil {
			prevUIMode = ui.ActivePermissionMode
			hasUI = true
			ui.ActivePermissionMode = mode
		}
	}
	pg.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:             sessionID,
			PermissionMode: new(mode),
		}); err != nil {
			pg.mu.Lock()
			pg.ActivePermissionMode = prevMode
			if hasUI && pg.SessionUI[targetKey] != nil {
				pg.SessionUI[targetKey].ActivePermissionMode = prevUIMode
			}
			pg.mu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) toggleUserQuestionsRPC(s *shell.Shell, sessionID string) {
	pg.mu.Lock()
	prevOff := pg.DisableUserQuestions
	nextOff := !prevOff
	pg.DisableUserQuestions = nextOff
	targetKey := SessionKey(sessionID)
	if sessionID == "" {
		targetKey = pg.ActiveSessionUIKey
		if targetKey.IsEmpty() {
			targetKey = pg.activeSessionKeyLocked()
		}
	}
	var prevUIOff bool
	var hasUI bool
	if !targetKey.IsEmpty() {
		pg.ensureSessionUIMapLocked()
		if ui := pg.SessionUI[targetKey]; ui != nil {
			prevUIOff = ui.DisableUserQuestions
			hasUI = true
			ui.DisableUserQuestions = nextOff
		}
	}
	pg.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		nextOn := !nextOff
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:            sessionID,
			UserQuestions: &nextOn,
		}); err != nil {
			pg.mu.Lock()
			pg.DisableUserQuestions = prevOff
			if hasUI && pg.SessionUI[targetKey] != nil {
				pg.SessionUI[targetKey].DisableUserQuestions = prevUIOff
			}
			pg.mu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) forwardAssistantMessageRPC(s *shell.Shell, text string) {
	clean := strings.TrimSpace(text)
	if clean == "" || s == nil || s.Bridge == nil {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	_, err := s.Bridge.Call(ctx, protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{
		Id:   "general",
		Text: clean,
	})
	pg.mu.Lock()
	if err != nil {
		pg.SessionStatusNotice = err.Error()
	} else {
		pg.SessionStatusNotice = locales.ChatForwardedToGeneral()
	}
	pg.mu.Unlock()
	pg.bump(s)
}

func (pg *Page) cycleChatModelRPC(s *shell.Shell, sessionID string) {
	pg.mu.Lock()
	modelOpts, _ := runtimeModelsFor(pg.Runtimes, pg.ActiveRuntime)
	models := make([]string, 0, len(modelOpts))
	for _, m := range modelOpts {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	if len(models) == 0 {
		models = []string{"claude-sonnet-4-6", "claude-opus-4-6", "gpt-6.3-astra", "gemini-3-pro"}
	}
	next := models[0]
	for i, m := range models {
		if m == pg.ActiveModel {
			next = models[(i+1)%len(models)]
			break
		}
	}
	prevModel := pg.ActiveModel
	pg.ActiveModel = next
	pg.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ChatSwitchedModel(), next)
	pg.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:    sessionID,
			Model: new(next),
		}); err != nil {
			pg.mu.Lock()
			pg.ActiveModel = prevModel
			pg.SessionStatusNotice = ""
			pg.mu.Unlock()
			s.NotifyError(locales.CommonModel(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) cycleChatEffortRPC(s *shell.Shell, sessionID string) {
	pg.mu.Lock()
	_, levels := runtimeModelsFor(pg.Runtimes, pg.ActiveRuntime)
	if len(levels) == 0 {
		levels = []string{"low", "medium", "high"}
	}
	next := levels[0]
	for i, lv := range levels {
		if lv == pg.ActiveEffort {
			next = levels[(i+1)%len(levels)]
			break
		}
	}
	prevEffort := pg.ActiveEffort
	pg.ActiveEffort = next
	pg.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ChatThoughtLevel(), next)
	pg.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:     sessionID,
			Effort: new(next),
		}); err != nil {
			pg.mu.Lock()
			pg.ActiveEffort = prevEffort
			pg.SessionStatusNotice = ""
			pg.mu.Unlock()
			s.NotifyError(locales.ChatThoughtLevel(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) toggleVoiceDictate(s *shell.Shell) {
	pg.mu.Lock()
	pg.VoiceRecording = !pg.VoiceRecording
	rec := pg.VoiceRecording
	if rec {
		pg.SessionStatusNotice = locales.ChatListeningForVoiceDictation()
	} else {
		pg.SessionStatusNotice = locales.ChatVoiceDictationStopped()
	}
	pg.mu.Unlock()
	pg.bump(s)
}

// ProjectsChatSnapshot exposes read-only Agent ChatUI state for behavioral tests and telemetry.
type ProjectsChatSnapshot struct {
	ActiveSessionID string
	ActiveRuntime   string
	ActiveModel     string
	ActiveEffort    string
	PermissionMode  protocol.SessionPermissionMode
	Draft           string
	EventCount      int
	AttachCount     int
	AttachIDs       []string
	TelemetryOpen   bool
	TaskHudOpen     bool
	SwarmOpen       bool
	SwarmTab        string
	SwarmMember     string
	VoiceRecording  bool
	StatusNotice    string
	ExpandedKeys    map[string]bool
	ResolvedCount   int
}

// SnapshotChatUI returns a thread-safe snapshot of `/projects` Agent ChatUI state.
func (pg *Page) SnapshotChatUI() ProjectsChatSnapshot {
	if pg == nil {
		return ProjectsChatSnapshot{}
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()
	var sid string
	if repo := pg.activeRepoLocked(); repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	exp := make(map[string]bool, len(pg.ChatExpandedKeys))
	maps.Copy(exp, pg.ChatExpandedKeys)
	return ProjectsChatSnapshot{
		ActiveSessionID: sid,
		ActiveRuntime:   pg.ActiveRuntime,
		ActiveModel:     pg.ActiveModel,
		ActiveEffort:    pg.ActiveEffort,
		PermissionMode:  pg.ActivePermissionMode,
		Draft:           pg.ChatDraft.Get(),
		EventCount:      len(pg.SessionEvents[sid]),
		AttachCount:     len(pg.PendingAttachments),
		AttachIDs:       append([]string(nil), pg.PendingAttachments...),
		TelemetryOpen:   pg.TelemetryOpenSig != nil && pg.TelemetryOpenSig.Peek(),
		TaskHudOpen:     pg.TaskHudOpen,
		SwarmOpen:       pg.SwarmOpen,
		SwarmTab:        pg.SwarmTab,
		SwarmMember:     pg.SwarmSelectedMember,
		VoiceRecording:  pg.VoiceRecording,
		StatusNotice:    pg.SessionStatusNotice,
		ExpandedKeys:    exp,
		ResolvedCount:   len(pg.ResolvedRequests),
	}
}
