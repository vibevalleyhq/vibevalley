package views

import (
	"fmt"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/gui/components/biz/chat"
	"vibevalley.dev/vibevalley/locales"
)

func toChatSwarmView(swarm *protocol.SessionSwarmState) *chat.SwarmView {
	if swarm == nil {
		return nil
	}
	view := &chat.SwarmView{
		WorkingCount:  swarm.WorkingCount,
		ActiveCount:   swarm.ActiveCount,
		TotalMessages: swarm.TotalMessages,
		Members:       make([]chat.SwarmMemberView, 0, len(swarm.Members)),
		Messages:      make([]chat.SwarmMessageView, 0, len(swarm.Messages)),
	}
	if swarm.Title != nil {
		view.Title = *swarm.Title
	}
	if swarm.Overview != nil {
		if swarm.Overview.GoalTitle != nil {
			view.GoalTitle = *swarm.Overview.GoalTitle
		}
		if swarm.Overview.GoalLine != nil {
			view.GoalLine = *swarm.Overview.GoalLine
		}
		if len(swarm.Overview.Tasks) > 0 {
			view.Tasks = make(map[string]string, len(swarm.Overview.Tasks))
			maps.Copy(view.Tasks, swarm.Overview.Tasks)
		}
		for _, th := range swarm.Overview.Threads {
			tv := chat.SwarmThreadView{
				ID:      th.Id,
				Title:   th.Title,
				Members: append([]string(nil), th.Members...),
			}
			if th.Goal != nil {
				tv.Goal = *th.Goal
			}
			view.Threads = append(view.Threads, tv)
		}
	}
	for _, m := range swarm.Members {
		mv := chat.SwarmMemberView{
			Name:           m.Name,
			ConversationID: m.ConversationId,
			Role:           string(m.Role),
			State:          string(m.State),
			HasDiff:        m.DiffAdded != nil || m.DiffRemoved != nil,
		}
		if m.Model != nil {
			mv.Model = *m.Model
		}
		if m.Task != nil {
			mv.Task = *m.Task
		}
		if m.DiffAdded != nil {
			mv.DiffAdded = *m.DiffAdded
		}
		if m.DiffRemoved != nil {
			mv.DiffRemoved = *m.DiffRemoved
		}
		view.Members = append(view.Members, mv)
	}
	for _, msg := range swarm.Messages {
		view.Messages = append(view.Messages, chat.SwarmMessageView{
			Seq:   msg.Seq,
			Agent: msg.Agent,
			Text:  msg.Text,
			Time:  msg.Time,
		})
	}
	return view
}

// SwarmPanel renders the multi-agent swarm inspection panel by assembling `kit/ui/components/chat.SwarmPanel`.
func SwarmPanel(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	swarm *protocol.SessionSwarmState,
) {
	if swarm == nil {
		return
	}
	st.mu.Lock()
	activeTab := st.SwarmTab
	if activeTab == "" {
		activeTab = "overview"
	}
	selectedMember := st.SwarmSelectedMember
	agentFilter := st.SwarmAgentFilter
	if agentFilter == "" {
		agentFilter = "all"
	}
	boardReversed := st.SwarmBoardReversed
	memberMap := make(map[string]protocol.SessionSwarmMember, len(swarm.Members))
	for _, m := range swarm.Members {
		memberMap[m.Name] = m
	}
	var transcriptSteps []protocol.SessionChildStep
	if sel, ok := memberMap[selectedMember]; ok && sel.ConversationId != "" {
		transcriptSteps = append([]protocol.SessionChildStep(nil), st.SessionChildSteps[sel.ConversationId]...)
	}
	st.mu.Unlock()

	chat.SwarmPanel(p, chat.SwarmPanelProps{
		Swarm:           toChatSwarmView(swarm),
		ActiveTab:       activeTab,
		SelectedMember:  selectedMember,
		AgentFilter:     agentFilter,
		BoardReversed:   boardReversed,
		BoardQuerySig:   st.SwarmBoardQuery,
		TranscriptSteps: toChatChildSteps(transcriptSteps),
		Zh:              s != nil && s.Locale == protocol.LocaleZh,
		OnSelectTab: func(next string) {
			st.mu.Lock()
			st.SwarmTab = next
			st.mu.Unlock()
			st.bump(s)
		},
		OnClose: func() {
			st.mu.Lock()
			st.SwarmOpen = false
			st.mu.Unlock()
			st.bump(s)
		},
		OnInspectMember: func(mv chat.SwarmMemberView) {
			if raw, ok := memberMap[mv.Name]; ok {
				st.inspectSwarmMember(s, sessionID, raw)
				return
			}
			st.inspectSwarmMember(s, sessionID, protocol.SessionSwarmMember{
				Name:           mv.Name,
				ConversationId: mv.ConversationID,
			})
		},
		OnToggleReverse: func() {
			st.mu.Lock()
			st.SwarmBoardReversed = !st.SwarmBoardReversed
			st.mu.Unlock()
			st.bump(s)
		},
		OnSelectAgentFilt: func(agent string) {
			st.mu.Lock()
			st.SwarmAgentFilter = agent
			st.mu.Unlock()
			st.bump(s)
		},
	})
}

func (st *projectsViewState) inspectSwarmMember(s *shell.Shell, sessionID string, member protocol.SessionSwarmMember) {
	st.mu.Lock()
	st.SwarmTab = "roster"
	st.SwarmSelectedMember = member.Name
	st.mu.Unlock()
	if sessionID != "" && member.ConversationId != "" {
		st.loadChildTranscriptRPC(s, sessionID, member.ConversationId)
	}
	st.bump(s)
}

func (st *projectsViewState) toggleChatExpandedKey(s *shell.Shell, key string) {
	st.mu.Lock()
	if st.ChatExpandedKeys == nil {
		st.ChatExpandedKeys = make(map[string]bool)
	}
	st.ChatExpandedKeys[key] = !st.ChatExpandedKeys[key]
	st.mu.Unlock()
	st.bumpDomains(s, projDomainFeed)
}

func (st *projectsViewState) toggleInteractionOption(s *shell.Shell, requestID, optID string, multi, allowCustom bool) {
	st.mu.Lock()
	if st.InteractionChoices == nil {
		st.InteractionChoices = make(map[string]map[string]bool)
	}
	cur := st.InteractionChoices[requestID]
	if multi {
		if cur == nil {
			cur = make(map[string]bool)
		}
		cur[optID] = !cur[optID]
	} else {
		wasSelected := cur != nil && cur[optID]
		cur = make(map[string]bool)
		if !wasSelected || !allowCustom {
			cur[optID] = true
		}
	}
	st.InteractionChoices[requestID] = cur
	if sig, ok := st.PromptInputs["interaction:"+requestID]; ok && strings.TrimSpace(sig.Peek()) != "" {
		sig.Set("")
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) submitInteractionResponse(
	s *shell.Shell,
	sessionID string,
	req protocol.SessionInteractionRequest,
	picked map[string]bool,
) bool {
	replySig := st.promptInputSignal("interaction", req.RequestId)
	custom := strings.TrimSpace(replySig.Get())
	if custom != "" {
		return st.respondInteractionRPC(s, sessionID, req.RequestId, custom, false)
	}
	var chosenIDs []string
	for _, opt := range req.Options {
		if picked[opt.Id] {
			chosenIDs = append(chosenIDs, opt.Id)
		}
	}
	if len(chosenIDs) == 0 {
		return false
	}
	if s != nil && s.Bridge != nil && sessionID != "" && req.RequestId != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		payload := protocol.SessionRespondInteractionInput{
			Id:        sessionID,
			RequestId: req.RequestId,
			Cancelled: new(false),
		}
		if req.MultiSelect {
			payload.OptionIds = &chosenIDs
		} else {
			payload.OptionId = new(chosenIDs[0])
		}
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionRespondInteraction.Op(), payload); err != nil {
			st.mu.Lock()
			if st.PromptErrors == nil {
				st.PromptErrors = make(map[string]string)
			}
			st.PromptErrors[req.RequestId] = err.Error()
			st.mu.Unlock()
			st.bump(s)
			return false
		}
	}
	st.mu.Lock()
	st.ResolvedRequests[req.RequestId] = true
	st.clearPromptStateLocked(req.RequestId)
	st.mu.Unlock()
	st.InteractionReplyInput.Set("")
	st.loadSessionEventsRPC(s, sessionID)
	st.bump(s)
	return true
}

func (st *projectsViewState) removePendingAttachment(s *shell.Shell, idx int) {
	st.mu.Lock()
	if idx >= 0 && idx < len(st.PendingAttachments) {
		st.PendingAttachments = append(st.PendingAttachments[:idx], st.PendingAttachments[idx+1:]...)
	}
	if idx >= 0 && idx < len(st.PendingAttachNames) {
		st.PendingAttachNames = append(st.PendingAttachNames[:idx], st.PendingAttachNames[idx+1:]...)
	}
	activeKey := st.ActiveSessionUIKey
	if activeKey == "" {
		activeKey = st.activeSessionKeyLocked()
	}
	if ui := st.SessionUI[activeKey]; ui != nil {
		ui.PendingAttachments = append([]string(nil), st.PendingAttachments...)
		ui.PendingAttachNames = append([]string(nil), st.PendingAttachNames...)
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) executeSlashItem(s *shell.Shell, repo *projectRepoEntry, sessionID string, item SlashItem) {
	switch item.Action {
	case SlashActionCompact:
		st.ChatDraft.Set("")
		st.compactSessionRPC(s, sessionID)
	case SlashActionClear:
		st.ChatDraft.Set("")
		st.mu.Lock()
		st.PendingAttachments = nil
		st.PendingAttachNames = nil
		st.EditingSeq = 0
		st.EditingPreview = ""
		st.QueuedPrompts = nil
		activeKey := st.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = st.activeSessionKeyLocked()
		}
		if ui := st.SessionUI[activeKey]; ui != nil {
			ui.Draft = ""
			ui.PendingAttachments = nil
			ui.PendingAttachNames = nil
			ui.EditingSeq = 0
			ui.EditingPreview = ""
			ui.QueuedPrompts = nil
		}
		st.SessionStatusNotice = locales.ChatClearedDraft()
		st.mu.Unlock()
		if repo != nil {
			st.openWorkspaceSessionRPC(s, repo, "")
		}
		st.bump(s)
	case SlashActionStop:
		st.ChatDraft.Set("")
		st.stopSessionRPC(s, sessionID)
	case SlashActionModel:
		st.ChatDraft.Set("")
		st.cycleChatModelRPC(s, sessionID)
	case SlashActionEffort:
		st.ChatDraft.Set("")
		st.cycleChatEffortRPC(s, sessionID)
	case SlashActionPlan:
		st.ChatDraft.Set("")
		st.mu.Lock()
		if st.ActivePermissionMode == protocol.SessionPermissionModePlan {
			st.ActivePermissionMode = protocol.SessionPermissionModeAsk
		} else {
			st.ActivePermissionMode = protocol.SessionPermissionModePlan
		}
		mode := st.ActivePermissionMode
		activeKey := st.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = st.activeSessionKeyLocked()
		}
		if ui := st.SessionUI[activeKey]; ui != nil {
			ui.ActivePermissionMode = mode
		}
		st.mu.Unlock()
		if s != nil && s.Bridge != nil && sessionID != "" {
			ctx, cancel := rpcTimeoutCtx()
			defer cancel()
			_, _ = s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
				Id:             sessionID,
				PermissionMode: new(mode),
			})
		}
		st.bump(s)
	case SlashActionReview:
		st.ChatDraft.Set("")
		st.sendSessionPromptRPC(s, repo, "Review the current uncommitted Git diff and summarize any bugs or risks.")
	default:
		st.ChatDraft.Set("/" + item.Name + " ")
		st.bump(s)
	}
}

func (st *projectsViewState) submitChatComposer(s *shell.Shell, repo *projectRepoEntry, sessionID string) {
	draft := strings.TrimSpace(st.ChatDraft.Get())
	if sq, ok := SlashQuery(draft); ok && sq != "" {
		st.mu.Lock()
		cmds := append([]protocol.SessionSlashCommand(nil), st.SlashCommands...)
		st.mu.Unlock()
		matches := SlashItems(cmds, sq)
		if len(matches) > 0 && strings.EqualFold(matches[0].Name, sq) && matches[0].Action != "" {
			st.executeSlashItem(s, repo, sessionID, matches[0])
			return
		}
	}
	st.mu.Lock()
	st.HistoryIdx = 0
	st.HistorySavedDraft = ""
	st.HistoryRecalled = ""
	if st.DraftBySessionID != nil {
		delete(st.DraftBySessionID, sessionDraftKey(repo, sessionID))
	}
	targetKey := st.sessionKeyForRepoSessionLocked(repo, sessionID)
	activeKey := st.ActiveSessionUIKey
	if activeKey == "" {
		activeKey = st.activeSessionKeyLocked()
	}
	working := st.SessionWorking[sessionID]
	hasAttach := len(st.PendingAttachments) > 0
	if targetKey != "" && activeKey != "" && targetKey != activeKey {
		if ui := st.SessionUI[targetKey]; ui != nil {
			hasAttach = len(ui.PendingAttachments) > 0
		} else {
			hasAttach = false
		}
	}
	if working && draft != "" && !hasAttach {
		st.ensureSessionUIMapLocked()
		if targetKey == "" || targetKey == activeKey {
			st.QueuedPrompts = append(st.QueuedPrompts, draft)
		}
		if targetKey != "" {
			ui := st.SessionUI[targetKey]
			if ui == nil {
				ui = st.defaultSessionUILocked("")
				st.SessionUI[targetKey] = ui
			}
			ui.QueuedPrompts = append(ui.QueuedPrompts, draft)
		}
		st.mu.Unlock()
		st.ChatDraft.Set("")
		st.bump(s)
		return
	}
	st.mu.Unlock()
	st.jumpChatFeedToLatest()
	st.sendSessionPromptToSessionRPC(s, repo, sessionID, draft, nil, true)
}

func (st *projectsViewState) selectChatAgent(s *shell.Shell, agentID, runtimeID string) {
	st.mu.Lock()
	st.ActiveAgentID = agentID
	if runtimeID != "" {
		st.ActiveRuntime = runtimeID
		st.UserPickedRuntime = true
		for _, rt := range st.Runtimes {
			if strings.EqualFold(rt.Id, runtimeID) || (IsAntigravityRuntime(rt.Id) && IsAntigravityRuntime(runtimeID)) {
				if dm := defaultModelForRuntimeInfo(rt); dm != "" {
					st.ActiveModel = dm
				}
				break
			}
		}
		if repo := st.activeRepoLocked(); repo != nil {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
				sw.Chat.Kind.Runtime = runtimeID
			}
		}
	}
	activeKey := st.ActiveSessionUIKey
	if activeKey == "" {
		activeKey = st.activeSessionKeyLocked()
	}
	if activeKey != "" {
		st.ensureSessionUIMapLocked()
		ui := st.SessionUI[activeKey]
		if ui == nil {
			ui = st.defaultSessionUILocked(runtimeID)
			st.SessionUI[activeKey] = ui
		}
		ui.ActiveAgentID = st.ActiveAgentID
		if runtimeID != "" {
			ui.ActiveRuntime = st.ActiveRuntime
			ui.UserPickedRuntime = true
			ui.ActiveModel = st.ActiveModel
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) selectChatModelRPC(s *shell.Shell, sessionID, modelID string) {
	st.mu.Lock()
	prevModel := st.ActiveModel
	st.ActiveModel = modelID
	st.ModelMenuOpen = false
	targetKey := "sess:" + sessionID
	if sessionID == "" {
		targetKey = st.ActiveSessionUIKey
		if targetKey == "" {
			targetKey = st.activeSessionKeyLocked()
		}
	}
	var prevUIModel string
	var hasUI bool
	if targetKey != "" {
		st.ensureSessionUIMapLocked()
		if ui := st.SessionUI[targetKey]; ui != nil {
			prevUIModel = ui.ActiveModel
			hasUI = true
			ui.ActiveModel = modelID
		}
	}
	st.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:    sessionID,
			Model: new(modelID),
		}); err != nil {
			st.mu.Lock()
			st.ActiveModel = prevModel
			if hasUI && st.SessionUI[targetKey] != nil {
				st.SessionUI[targetKey].ActiveModel = prevUIModel
			}
			st.mu.Unlock()
			s.NotifyError(locales.CommonModel(), err)
			st.bump(s)
			return
		}
	}
	st.bump(s)
}

func (st *projectsViewState) selectChatEffortRPC(s *shell.Shell, sessionID, effort string) {
	st.mu.Lock()
	prevEffort := st.ActiveEffort
	st.ActiveEffort = effort
	st.ModelMenuOpen = false
	targetKey := "sess:" + sessionID
	if sessionID == "" {
		targetKey = st.ActiveSessionUIKey
		if targetKey == "" {
			targetKey = st.activeSessionKeyLocked()
		}
	}
	var prevUIEffort string
	var hasUI bool
	if targetKey != "" {
		st.ensureSessionUIMapLocked()
		if ui := st.SessionUI[targetKey]; ui != nil {
			prevUIEffort = ui.ActiveEffort
			hasUI = true
			ui.ActiveEffort = effort
		}
	}
	st.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:     sessionID,
			Effort: new(effort),
		}); err != nil {
			st.mu.Lock()
			st.ActiveEffort = prevEffort
			if hasUI && st.SessionUI[targetKey] != nil {
				st.SessionUI[targetKey].ActiveEffort = prevUIEffort
			}
			st.mu.Unlock()
			s.NotifyError(locales.ChatThoughtLevel(), err)
			st.bump(s)
			return
		}
	}
	st.bump(s)
}

func (st *projectsViewState) selectPermissionModeRPC(s *shell.Shell, sessionID string, mode protocol.SessionPermissionMode) {
	st.mu.Lock()
	prevMode := st.ActivePermissionMode
	st.ActivePermissionMode = mode
	st.ModeMenuOpen = false
	targetKey := "sess:" + sessionID
	if sessionID == "" {
		targetKey = st.ActiveSessionUIKey
		if targetKey == "" {
			targetKey = st.activeSessionKeyLocked()
		}
	}
	var prevUIMode protocol.SessionPermissionMode
	var hasUI bool
	if targetKey != "" {
		st.ensureSessionUIMapLocked()
		if ui := st.SessionUI[targetKey]; ui != nil {
			prevUIMode = ui.ActivePermissionMode
			hasUI = true
			ui.ActivePermissionMode = mode
		}
	}
	st.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:             sessionID,
			PermissionMode: new(mode),
		}); err != nil {
			st.mu.Lock()
			st.ActivePermissionMode = prevMode
			if hasUI && st.SessionUI[targetKey] != nil {
				st.SessionUI[targetKey].ActivePermissionMode = prevUIMode
			}
			st.mu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			st.bump(s)
			return
		}
	}
	st.bump(s)
}

func (st *projectsViewState) forwardAssistantMessageRPC(s *shell.Shell, text string) {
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
	st.mu.Lock()
	if err != nil {
		st.SessionStatusNotice = err.Error()
	} else {
		st.SessionStatusNotice = locales.ChatForwardedToGeneral()
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) cycleChatModelRPC(s *shell.Shell, sessionID string) {
	st.mu.Lock()
	modelOpts, _ := runtimeModelsFor(st.Runtimes, st.ActiveRuntime)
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
		if m == st.ActiveModel {
			next = models[(i+1)%len(models)]
			break
		}
	}
	prevModel := st.ActiveModel
	st.ActiveModel = next
	st.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ChatSwitchedModel(), next)
	st.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:    sessionID,
			Model: new(next),
		}); err != nil {
			st.mu.Lock()
			st.ActiveModel = prevModel
			st.SessionStatusNotice = ""
			st.mu.Unlock()
			s.NotifyError(locales.CommonModel(), err)
			st.bump(s)
			return
		}
	}
	st.bump(s)
}

func (st *projectsViewState) cycleChatEffortRPC(s *shell.Shell, sessionID string) {
	st.mu.Lock()
	_, levels := runtimeModelsFor(st.Runtimes, st.ActiveRuntime)
	if len(levels) == 0 {
		levels = []string{"low", "medium", "high"}
	}
	next := levels[0]
	for i, lv := range levels {
		if lv == st.ActiveEffort {
			next = levels[(i+1)%len(levels)]
			break
		}
	}
	prevEffort := st.ActiveEffort
	st.ActiveEffort = next
	st.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ChatThoughtLevel(), next)
	st.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:     sessionID,
			Effort: new(next),
		}); err != nil {
			st.mu.Lock()
			st.ActiveEffort = prevEffort
			st.SessionStatusNotice = ""
			st.mu.Unlock()
			s.NotifyError(locales.ChatThoughtLevel(), err)
			st.bump(s)
			return
		}
	}
	st.bump(s)
}

func (st *projectsViewState) toggleVoiceDictate(s *shell.Shell) {
	st.mu.Lock()
	st.VoiceRecording = !st.VoiceRecording
	rec := st.VoiceRecording
	if rec {
		st.SessionStatusNotice = locales.ChatListeningForVoiceDictation()
	} else {
		st.SessionStatusNotice = locales.ChatVoiceDictationStopped()
	}
	st.mu.Unlock()
	st.bump(s)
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

// SnapshotProjectsChatUI returns a thread-safe snapshot of `/projects` Agent ChatUI state.
func SnapshotProjectsChatUI(w *Workbench) ProjectsChatSnapshot {
	st := projectsStateFor(w)
	st.mu.Lock()
	defer st.mu.Unlock()
	var sid string
	if repo := st.activeRepoLocked(); repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	exp := make(map[string]bool, len(st.ChatExpandedKeys))
	maps.Copy(exp, st.ChatExpandedKeys)
	return ProjectsChatSnapshot{
		ActiveSessionID: sid,
		ActiveRuntime:   st.ActiveRuntime,
		ActiveModel:     st.ActiveModel,
		ActiveEffort:    st.ActiveEffort,
		PermissionMode:  st.ActivePermissionMode,
		Draft:           st.ChatDraft.Get(),
		EventCount:      len(st.SessionEvents[sid]),
		AttachCount:     len(st.PendingAttachments),
		AttachIDs:       append([]string(nil), st.PendingAttachments...),
		TelemetryOpen:   st.TelemetryOpen,
		TaskHudOpen:     st.TaskHudOpen,
		SwarmOpen:       st.SwarmOpen,
		SwarmTab:        st.SwarmTab,
		SwarmMember:     st.SwarmSelectedMember,
		VoiceRecording:  st.VoiceRecording,
		StatusNotice:    st.SessionStatusNotice,
		ExpandedKeys:    exp,
		ResolvedCount:   len(st.ResolvedRequests),
	}
}
