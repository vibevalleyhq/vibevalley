package projects

import (
	"fmt"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) submitChatComposer(s *shell.Shell, repo *RepoEntry, sessionID string) {
	draft := strings.TrimSpace(pg.ChatDraft.Get())
	if sq, ok := SlashQuery(draft); ok && sq != "" {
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
	activeKey := pg.ActiveSessionUIKey
	if activeKey == "" {
		activeKey = pg.activeSessionKeyLocked()
	}
	working := pg.SessionWorking[sessionID]
	hasAttach := len(pg.PendingAttachments) > 0
	if targetKey != "" && activeKey != "" && targetKey != activeKey {
		if ui := pg.SessionUI[targetKey]; ui != nil {
			hasAttach = len(ui.PendingAttachments) > 0
		} else {
			hasAttach = false
		}
	}
	if working && draft != "" && !hasAttach {
		pg.ensureSessionUIMapLocked()
		if targetKey == "" || targetKey == activeKey {
			pg.QueuedPrompts = append(pg.QueuedPrompts, draft)
		}
		if targetKey != "" {
			ui := pg.SessionUI[targetKey]
			if ui == nil {
				ui = pg.defaultSessionUILocked("")
				pg.SessionUI[targetKey] = ui
			}
			ui.QueuedPrompts = append(ui.QueuedPrompts, draft)
		}
		pg.mu.Unlock()
		pg.ChatDraft.Set("")
		pg.bump(s)
		return
	}
	pg.mu.Unlock()
	pg.jumpChatFeedToLatest()
	pg.sendSessionPromptToSessionRPC(s, repo, sessionID, draft, nil, true)
}

func (pg *Page) selectChatAgent(s *shell.Shell, agentID, runtimeID string) {
	pg.mu.Lock()
	pg.ActiveAgentID = agentID
	if runtimeID != "" {
		prevRuntime := pg.ActiveRuntime
		pg.ActiveRuntime = runtimeID
		pg.UserPickedRuntime = true
		if pg.ActivePermissionMode == "" || pg.ActivePermissionMode == defaultPermissionModeForRuntime(prevRuntime) {
			pg.ActivePermissionMode = defaultPermissionModeForRuntime(runtimeID)
		}
		for _, rt := range pg.Runtimes {
			if sameRuntimeID(rt.Id, runtimeID) {
				if dm := defaultModelForRuntimeInfo(rt); dm != "" {
					pg.ActiveModel = dm
				}
				break
			}
		}
		if repo := pg.activeRepoLocked(); repo != nil {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
				sw.Chat.Kind.Runtime = runtimeID
			}
		}
	}
	activeKey := pg.ActiveSessionUIKey
	if activeKey == "" {
		activeKey = pg.activeSessionKeyLocked()
	}
	if activeKey != "" {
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
			ui.ActivePermissionMode = pg.ActivePermissionMode
		}
	}
	pg.mu.Unlock()
	pg.bump(s)
}

func (pg *Page) selectChatModelRPC(s *shell.Shell, sessionID, modelID string) {
	pg.mu.Lock()
	prevModel := pg.ActiveModel
	pg.ActiveModel = modelID
	pg.ModelMenuOpen = false
	targetKey := "sess:" + sessionID
	if sessionID == "" {
		targetKey = pg.ActiveSessionUIKey
		if targetKey == "" {
			targetKey = pg.activeSessionKeyLocked()
		}
	}
	var prevUIModel string
	var hasUI bool
	if targetKey != "" {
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
	pg.mu.Lock()
	prevEffort := pg.ActiveEffort
	pg.ActiveEffort = effort
	pg.ModelMenuOpen = false
	targetKey := "sess:" + sessionID
	if sessionID == "" {
		targetKey = pg.ActiveSessionUIKey
		if targetKey == "" {
			targetKey = pg.activeSessionKeyLocked()
		}
	}
	var prevUIEffort string
	var hasUI bool
	if targetKey != "" {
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
	pg.mu.Lock()
	prevMode := pg.ActivePermissionMode
	pg.ActivePermissionMode = mode
	pg.ModeMenuOpen = false
	targetKey := "sess:" + sessionID
	if sessionID == "" {
		targetKey = pg.ActiveSessionUIKey
		if targetKey == "" {
			targetKey = pg.activeSessionKeyLocked()
		}
	}
	var prevUIMode protocol.SessionPermissionMode
	var hasUI bool
	if targetKey != "" {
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
		models = []string{"claude-sonnet-4-6", "claude-opus-4-6", "gpt-5.4", "gemini-3-pro"}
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
		TelemetryOpen:   pg.TelemetryOpen,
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
