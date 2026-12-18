package projects

import (
	"fmt"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) submitChatComposer(s *shell.Shell, repo *RepoEntry, sessionID string) {
	draft := strings.TrimSpace(pg.ChatDraft.Get())
	if cmd, ok := extractDirectBashCommand(draft); ok {
		pg.runMachineBash(s, repo, sessionID, cmd)
		return
	}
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

	if runtimeID != "" {
		prevRuntime := pg.ActiveRuntime
		runtimeChanged := !sameRuntimeID(prevRuntime, runtimeID)
		pg.ActiveRuntime = runtimeID
		pg.UserPickedRuntime = true
		if pg.ActivePermissionMode == "" || pg.ActivePermissionMode == defaultPermissionModeForRuntime(prevRuntime) {
			pg.ActivePermissionMode = defaultPermissionModeForRuntime(runtimeID)
		}

		var dm, defEffort string

		for _, rt := range pg.Runtimes {
			if sameRuntimeID(rt.Id, runtimeID) {
				dm = defaultModelForRuntimeInfo(rt)
				defEffort = defaultEffortForRuntimeModel(rt, dm)

				break
			}
		}
		if runtimeChanged || pg.ActiveModel == "" {
			pg.ActiveModel = dm
			pg.ActiveEffort = defEffort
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

	pg.mu.Unlock()
	if pg.ModelSearch != nil {
		pg.ModelSearch.Set("")
	}
	if runtimeID != "" {
		pg.refreshModelPicker(s, runtimeID, false)
	}
	pg.markViewDirty(s)
}

func (pg *Page) resolveSessionUIKeyLocked(sessionID string) SessionUIKey {
	key := SessionKey(sessionID)
	if sessionID == "" {
		key = pg.ActiveSessionUIKey
		if key.IsEmpty() {
			key = pg.activeSessionKeyLocked()
		}
	}
	return key
}

// applySessionConfig applies an optimistic session configuration mutation to both Page
// and the target SessionUIState, persists it via session.set_config, and rolls back on error.
func (pg *Page) applySessionConfig(
	s *shell.Shell,
	sessionID, errTitle string,
	req protocol.SessionSetConfigInput,
	mutateLocked func(ui *SessionUIState) func(),
) bool {
	pg.mu.Lock()
	targetKey := pg.resolveSessionUIKeyLocked(sessionID)
	var ui *SessionUIState
	if !targetKey.IsEmpty() {
		pg.ensureSessionUIMapLocked()
		ui = pg.SessionUI[targetKey]
	}
	rollbackLocked := mutateLocked(ui)
	pg.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		req.Id = sessionID
		ctx, cancel := serverCallTimeout()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), req); err != nil {
			pg.mu.Lock()
			if rollbackLocked != nil {
				rollbackLocked()
			}
			pg.mu.Unlock()
			s.NotifyError(errTitle, err)
			pg.markViewDirty(s)
			return false
		}
	}
	pg.markViewDirty(s)
	return true
}

func (pg *Page) selectChatModel(s *shell.Shell, sessionID, modelID string) {
	if pg.ModelMenuSig != nil {
		pg.ModelMenuSig.Set(false)
	}
	pg.mu.Lock()
	prevEffort := pg.ActiveEffort
	_, levels := runtimeModelsFor(pg.Runtimes, pg.ActiveRuntime, modelID)
	nextEffort := modelEffort(pg.Runtimes, pg.ActiveRuntime, modelID, prevEffort, levels)
	pg.mu.Unlock()

	req := protocol.SessionSetConfigInput{Model: new(modelID)}
	if prevEffort != nextEffort {
		req.Effort = &nextEffort
	}
	pg.applySessionConfig(s, sessionID, locales.CommonModel(), req, func(ui *SessionUIState) func() {
		prevModel, prevEff := pg.ActiveModel, pg.ActiveEffort
		pg.ActiveModel = modelID
		pg.ActiveEffort = nextEffort
		var prevUIModel, prevUIEff string
		if ui != nil {
			prevUIModel, prevUIEff = ui.ActiveModel, ui.ActiveEffort
			ui.ActiveModel = modelID
			ui.ActiveEffort = nextEffort
		}
		return func() {
			pg.ActiveModel, pg.ActiveEffort = prevModel, prevEff
			if ui != nil {
				ui.ActiveModel, ui.ActiveEffort = prevUIModel, prevUIEff
			}
		}
	})
}

func (pg *Page) selectChatEffort(s *shell.Shell, sessionID, effort string) bool {
	if pg.ModelMenuSig != nil {
		pg.ModelMenuSig.Set(false)
	}
	return pg.applySessionConfig(s, sessionID, locales.ChatThoughtLevel(), protocol.SessionSetConfigInput{
		Effort: new(effort),
	}, func(ui *SessionUIState) func() {
		prev := pg.ActiveEffort
		pg.ActiveEffort = effort
		var prevUI string
		if ui != nil {
			prevUI = ui.ActiveEffort
			ui.ActiveEffort = effort
		}
		return func() {
			pg.ActiveEffort = prev
			if ui != nil {
				ui.ActiveEffort = prevUI
			}
		}
	})
}

func (pg *Page) selectPermissionMode(s *shell.Shell, sessionID string, mode protocol.SessionPermissionMode) {
	if pg.ModeMenuSig != nil {
		pg.ModeMenuSig.Set(false)
	}
	pg.applySessionConfig(s, sessionID, locales.ChannelsError(), protocol.SessionSetConfigInput{
		PermissionMode: new(mode),
	}, func(ui *SessionUIState) func() {
		prev := pg.ActivePermissionMode
		pg.ActivePermissionMode = mode
		var prevUI protocol.SessionPermissionMode
		if ui != nil {
			prevUI = ui.ActivePermissionMode
			ui.ActivePermissionMode = mode
		}
		return func() {
			pg.ActivePermissionMode = prev
			if ui != nil {
				ui.ActivePermissionMode = prevUI
			}
		}
	})
}

func (pg *Page) toggleUserQuestions(s *shell.Shell, sessionID string) {
	pg.mu.Lock()
	nextOff := !pg.DisableUserQuestions
	pg.mu.Unlock()
	nextOn := !nextOff
	pg.applySessionConfig(s, sessionID, locales.ChannelsError(), protocol.SessionSetConfigInput{
		UserQuestions: &nextOn,
	}, func(ui *SessionUIState) func() {
		prev := pg.DisableUserQuestions
		pg.DisableUserQuestions = nextOff
		var prevUI bool
		if ui != nil {
			prevUI = ui.DisableUserQuestions
			ui.DisableUserQuestions = nextOff
		}
		return func() {
			pg.DisableUserQuestions = prev
			if ui != nil {
				ui.DisableUserQuestions = prevUI
			}
		}
	})
}

func (pg *Page) forwardAssistantMessage(s *shell.Shell, text string) {
	clean := strings.TrimSpace(text)
	if clean == "" || s == nil || s.Bridge == nil {
		return
	}
	ctx, cancel := serverCallTimeout()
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
	pg.markViewDirty(s)
}

func (pg *Page) cycleChatModel(s *shell.Shell, sessionID string) {
	pg.mu.Lock()
	modelOpts, _ := runtimeModelsFor(pg.Runtimes, pg.ActiveRuntime, pg.ActiveModel)
	models := make([]string, 0, len(modelOpts))
	for _, m := range modelOpts {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	if len(models) == 0 {
		pg.mu.Unlock()
		return
	}
	next := models[0]
	for i, m := range models {
		if m == pg.ActiveModel {
			next = models[(i+1)%len(models)]
			break
		}
	}
	pg.mu.Unlock()
	pg.selectChatModel(s, sessionID, next)
}

func (pg *Page) cycleChatEffort(s *shell.Shell, sessionID string) {
	pg.mu.Lock()
	_, levels := runtimeModelsFor(pg.Runtimes, pg.ActiveRuntime, pg.ActiveModel)
	if len(levels) == 0 {
		pg.mu.Unlock()
		return
	}
	next := levels[0]
	for i, lv := range levels {
		if lv == pg.ActiveEffort {
			next = levels[(i+1)%len(levels)]
			break
		}
	}
	pg.mu.Unlock()
	if pg.selectChatEffort(s, sessionID, next) {
		pg.mu.Lock()
		pg.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ChatThoughtLevel(), next)
		pg.mu.Unlock()
		pg.markViewDirty(s)
	}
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
	pg.markViewDirty(s)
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
