package projects

import (
	"fmt"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) submitChatComposer(s *state.App, repo *RepoEntry, sessionID string) {
	draft := strings.TrimSpace(pg.ChatDraft.Get())
	if cmd, ok := extractDirectBashCommand(draft); ok {
		pg.runMachineBashRPC(s, repo, sessionID, cmd)
		return
	}
	if sq, ok := chat.SlashQuery(draft); ok && sq != "" {
		cmds := append([]SessionSlashCommand(nil), pg.SlashCommands...)
		matches := SlashItems(cmds, sq)
		if len(matches) > 0 && strings.EqualFold(matches[0].Name, sq) && matches[0].Action != "" {
			pg.executeSlashItem(s, repo, sessionID, matches[0])
			return
		}
	}
	ui := pg.activeUI()
	ui.HistoryIdx = 0
	ui.HistorySavedDraft = ""
	pg.HistoryRecalled = ""
	targetKey := pg.sessionKeyForRepoSessionLocked(repo, sessionID)
	attIDs, attNames := pg.readComposerAttachmentsForKeyLocked(targetKey)
	if draft == "" && len(attIDs) == 0 {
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
	pg.jumpChatFeedToLatest()
	pg.runTurnEffects(s, repo, sessionID, targetKey, effs, false)
}

func (pg *Page) selectChatAgent(s *state.App, agentID, runtimeID string) {
	var activeSID string
	var prevTabRuntime string
	if repo := pg.activeRepoLocked(); repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			activeSID = sw.SessionID()
			prevTabRuntime = sw.Runtime
		}
	}
	ui := pg.activeUI()
	prevAgentID := ui.ActiveAgentID
	prevRuntime := ui.ActiveRuntime
	prevUserPicked := ui.UserPickedRuntime
	prevModel := ui.ActiveModel
	prevEffort := ui.ActiveEffort
	prevPerm := ui.ActivePermissionMode

	runtimeChanged := runtimeID != "" && !sameRuntimeID(prevRuntime, runtimeID)
	if runtimeChanged && activeSID != "" && pg.isSessionBusyLocked(activeSID) {
		return
	}

	ui.ActiveAgentID = agentID
	if runtimeID != "" {
		ui.ActiveRuntime = runtimeID
		ui.UserPickedRuntime = true
		if ui.ActivePermissionMode == "" || ui.ActivePermissionMode == defaultPermissionModeForRuntime(prevRuntime) {
			ui.ActivePermissionMode = defaultPermissionModeForRuntime(runtimeID)
		}

		var dm, defEffort string
		for _, rt := range pg.Runtimes {
			if sameRuntimeID(rt.Id, runtimeID) {
				dm = defaultModelForRuntimeInfo(rt)
				defEffort = defaultEffortForRuntimeModel(rt, dm)
				break
			}
		}
		if runtimeChanged || ui.ActiveModel == "" {
			ui.ActiveModel = dm
			ui.ActiveEffort = defEffort
		}
		if repo := pg.activeRepoLocked(); repo != nil {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
				sw.Runtime = runtimeID
			}
		}
	}

	nextRuntime := ui.ActiveRuntime
	nextModel := ui.ActiveModel
	nextEffort := ui.ActiveEffort
	nextPerm := ui.ActivePermissionMode
	var lastSeq int64
	if activeSID != "" && len(pg.SessionEvents[activeSID]) > 0 {
		lastSeq = pg.SessionEvents[activeSID][len(pg.SessionEvents[activeSID])-1].Seq
	}

	if pg.ModelSearch != nil {
		pg.ModelSearch.Set("")
	}

	if runtimeChanged && activeSID != "" && s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		req := protocol.SessionSetConfigInput{
			Id:      activeSID,
			Runtime: &nextRuntime,
			Model:   &nextModel,
			Effort:  &nextEffort,
		}
		if nextPerm != "" {
			req.PermissionMode = &nextPerm
		}
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, req); err != nil {
			ui.ActiveAgentID = prevAgentID
			ui.ActiveRuntime = prevRuntime
			ui.UserPickedRuntime = prevUserPicked
			ui.ActiveModel = prevModel
			ui.ActiveEffort = prevEffort
			ui.ActivePermissionMode = prevPerm
			if repo := pg.activeRepoLocked(); repo != nil {
				if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sw.SessionID() == activeSID {
					sw.Runtime = prevTabRuntime
				}
			}
			s.NotifyError(locales.ChatAgent(), err)
			pg.bump(s)
			return
		}
		if lastSeq > 0 {
			pg.fetchSessionEventsDeltaAndWake(s, activeSID, lastSeq)
		}
	}

	if runtimeID != "" {
		pg.refreshModelPicker(s, runtimeID, false)
	}
	pg.bump(s)
}

func (pg *Page) selectChatModelRPC(s *state.App, sessionID, modelID string) {
	if pg.ModelMenuSig != nil {
		pg.ModelMenuSig.Set(false)
	}
	ui := pg.sessionUIOrActiveLocked(sessionID)
	prevModel, prevEffort := ui.ActiveModel, ui.ActiveEffort
	_, levels := runtimeModelsFor(pg.Runtimes, ui.ActiveRuntime, modelID)
	nextEffort := modelEffort(pg.Runtimes, ui.ActiveRuntime, modelID, prevEffort, levels)
	ui.ActiveEffort = nextEffort
	ui.ActiveModel = modelID

	if s != nil && s.Bridge != nil && sessionID != "" {
		var effort *string
		if prevEffort != nextEffort {
			effort = &nextEffort
		}
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, protocol.SessionSetConfigInput{
			Id:    sessionID,
			Model: new(modelID), Effort: effort,
		}); err != nil {
			ui.ActiveModel = prevModel
			ui.ActiveEffort = prevEffort
			s.NotifyError(locales.CommonModel(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) selectChatEffortRPC(s *state.App, sessionID, effort string) {
	if pg.ModelMenuSig != nil {
		pg.ModelMenuSig.Set(false)
	}
	ui := pg.sessionUIOrActiveLocked(sessionID)
	prevEffort := ui.ActiveEffort
	ui.ActiveEffort = effort

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, protocol.SessionSetConfigInput{
			Id:     sessionID,
			Effort: new(effort),
		}); err != nil {
			ui.ActiveEffort = prevEffort
			s.NotifyError(locales.ChatThoughtLevel(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) selectPermissionModeRPC(s *state.App, sessionID string, mode protocol.SessionPermissionMode) {
	if pg.ModeMenuSig != nil {
		pg.ModeMenuSig.Set(false)
	}
	ui := pg.sessionUIOrActiveLocked(sessionID)
	prevMode := ui.ActivePermissionMode
	ui.ActivePermissionMode = mode

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, protocol.SessionSetConfigInput{
			Id:             sessionID,
			PermissionMode: new(mode),
		}); err != nil {
			ui.ActivePermissionMode = prevMode
			s.NotifyError(locales.ChannelsError(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) toggleUserQuestionsRPC(s *state.App, sessionID string) {
	ui := pg.sessionUIOrActiveLocked(sessionID)
	prevOff := ui.DisableUserQuestions
	nextOff := !prevOff
	ui.DisableUserQuestions = nextOff

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		nextOn := !nextOff
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, protocol.SessionSetConfigInput{
			Id:            sessionID,
			UserQuestions: &nextOn,
		}); err != nil {
			ui.DisableUserQuestions = prevOff
			s.NotifyError(locales.ChannelsError(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) forwardAssistantMessageRPC(s *state.App, text string) {
	clean := strings.TrimSpace(text)
	if clean == "" || s == nil || s.Bridge == nil {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	err := s.Bridge.CallVoid(ctx, protocol.OpChannelMessageSend, protocol.SayRequest{
		Id:   "general",
		Text: clean,
	})
	if err != nil {
		pg.SessionStatusNotice = err.Error()
	} else {
		pg.SessionStatusNotice = locales.ChatForwardedToGeneral()
	}
	pg.bump(s)
}

func (pg *Page) cycleChatModelRPC(s *state.App, sessionID string) {
	ui := pg.sessionUIOrActiveLocked(sessionID)
	modelOpts, _ := runtimeModelsFor(pg.Runtimes, ui.ActiveRuntime, ui.ActiveModel)
	models := make([]string, 0, len(modelOpts))
	for _, m := range modelOpts {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	if len(models) == 0 {
		return
	}
	next := models[0]
	for i, m := range models {
		if m == ui.ActiveModel {
			next = models[(i+1)%len(models)]
			break
		}
	}
	pg.selectChatModelRPC(s, sessionID, next)
}

func (pg *Page) cycleChatEffortRPC(s *state.App, sessionID string) {
	ui := pg.sessionUIOrActiveLocked(sessionID)
	_, levels := runtimeModelsFor(pg.Runtimes, ui.ActiveRuntime, ui.ActiveModel)
	if len(levels) == 0 {
		return
	}
	next := levels[0]
	for i, lv := range levels {
		if lv == ui.ActiveEffort {
			next = levels[(i+1)%len(levels)]
			break
		}
	}
	prevEffort := ui.ActiveEffort
	ui.ActiveEffort = next
	pg.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ChatThoughtLevel(), next)

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, protocol.SessionSetConfigInput{
			Id:     sessionID,
			Effort: new(next),
		}); err != nil {
			ui.ActiveEffort = prevEffort
			pg.SessionStatusNotice = ""
			s.NotifyError(locales.ChatThoughtLevel(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) toggleVoiceDictate(s *state.App) {
	pg.VoiceRecording = !pg.VoiceRecording
	if pg.VoiceRecording {
		pg.SessionStatusNotice = locales.ChatListeningForVoiceDictation()
	} else {
		pg.SessionStatusNotice = locales.ChatVoiceDictationStopped()
	}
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

// SnapshotChatUI returns a snapshot of `/projects` Agent ChatUI state.
func (pg *Page) SnapshotChatUI() ProjectsChatSnapshot {
	if pg == nil {
		return ProjectsChatSnapshot{}
	}
	pg.drainPendingPolledEvents(nil)
	var sid string
	if repo := pg.activeRepoLocked(); repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	ui := pg.activeUI()
	exp := make(map[string]bool, len(ui.ChatExpandedKeys))
	maps.Copy(exp, ui.ChatExpandedKeys)
	return ProjectsChatSnapshot{
		ActiveSessionID: sid,
		ActiveRuntime:   ui.ActiveRuntime,
		ActiveModel:     ui.ActiveModel,
		ActiveEffort:    ui.ActiveEffort,
		PermissionMode:  ui.ActivePermissionMode,
		Draft:           pg.ChatDraft.Get(),
		EventCount:      len(pg.SessionEvents[sid]),
		AttachCount:     len(ui.PendingAttachments),
		AttachIDs:       append([]string(nil), ui.PendingAttachments...),
		TelemetryOpen:   pg.TelemetryOpenSig != nil && pg.TelemetryOpenSig.Peek(),
		TaskHudOpen:     ui.TaskHudOpen,
		SwarmOpen:       ui.SwarmOpen,
		SwarmTab:        ui.SwarmTab,
		SwarmMember:     ui.SwarmSelectedMember,
		VoiceRecording:  pg.VoiceRecording,
		StatusNotice:    pg.SessionStatusNotice,
		ExpandedKeys:    exp,
		ResolvedCount:   len(pg.ResolvedRequests),
	}
}
