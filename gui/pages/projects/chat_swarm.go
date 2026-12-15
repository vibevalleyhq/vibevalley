package projects

import (
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func toChatSwarmView(swarm *SessionSwarmState) *chat.SwarmView {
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

// SwarmPanel renders the multi-agent swarm inspection panel by assembling `gui/components/chat.SwarmPanel`.
func SwarmPanel(
	p design.Palette,
	s *shell.Shell,
	pg *Page,
	sessionID string,
	swarm *SessionSwarmState,
) {
	if swarm == nil {
		return
	}
	pg.mu.Lock()
	activeTab := pg.SwarmTab
	if activeTab == "" {
		activeTab = "overview"
	}
	selectedMember := pg.SwarmSelectedMember
	agentFilter := pg.SwarmAgentFilter
	if agentFilter == "" {
		agentFilter = "all"
	}
	boardReversed := pg.SwarmBoardReversed
	memberMap := make(map[string]SessionSwarmMember, len(swarm.Members))
	for _, m := range swarm.Members {
		memberMap[m.Name] = m
	}
	var transcriptSteps []protocol.SessionChildStep
	if sel, ok := memberMap[selectedMember]; ok && sel.ConversationId != "" {
		transcriptSteps = append([]protocol.SessionChildStep(nil), pg.SessionChildSteps[sel.ConversationId]...)
	}
	pg.mu.Unlock()

	chat.AgentTeamPanel(p, chat.AgentTeamPanelProps{
		Swarm:             toChatSwarmView(swarm),
		ActiveTab:         activeTab,
		SelectedMember:    selectedMember,
		AgentFilter:       agentFilter,
		BoardReversed:     boardReversed,
		BoardQuerySig:     pg.SwarmBoardQuery,
		TranscriptSteps:   toChatChildSteps(transcriptSteps),
		Zh:                s != nil && s.Locale == protocol.LocaleZh,
		OverviewScroll:    pg.rightHubScrollState(s, "projects:swarm:overview:"+sessionID),
		RosterListScroll:  pg.rightHubScrollState(s, "projects:swarm:roster:"+sessionID),
		RosterStepsScroll: pg.rightHubScrollState(s, "projects:swarm:steps:"+sessionID+":"+selectedMember),
		BoardScroll:       pg.rightHubScrollState(s, "projects:swarm:board:"+sessionID),
		OnSelectTab: func(next string) {
			pg.mu.Lock()
			pg.SwarmTab = next
			pg.mu.Unlock()
			pg.bump(s)
		},
		OnClose: func() {
			pg.mu.Lock()
			pg.SwarmOpen = false
			pg.mu.Unlock()
			pg.bump(s)
		},
		OnInspectMember: func(mv chat.SwarmMemberView) {
			if raw, ok := memberMap[mv.Name]; ok {
				pg.inspectSwarmMember(s, sessionID, raw)
				return
			}
			pg.inspectSwarmMember(s, sessionID, SessionSwarmMember{
				Name:           mv.Name,
				ConversationId: mv.ConversationID,
			})
		},
		OnToggleReverse: func() {
			pg.mu.Lock()
			pg.SwarmBoardReversed = !pg.SwarmBoardReversed
			pg.mu.Unlock()
			pg.bump(s)
		},
		OnSelectAgentFilt: func(agent string) {
			pg.mu.Lock()
			pg.SwarmAgentFilter = agent
			pg.mu.Unlock()
			pg.bump(s)
		},
	})
}

func (pg *Page) inspectSwarmMember(s *shell.Shell, sessionID string, member SessionSwarmMember) {
	pg.mu.Lock()
	pg.SwarmTab = "roster"
	pg.SwarmSelectedMember = member.Name
	pg.mu.Unlock()
	if sessionID != "" && member.ConversationId != "" {
		pg.loadChildTranscriptRPC(s, sessionID, member.ConversationId)
	}
	pg.bump(s)
}

func (pg *Page) toggleChatExpandedKey(s *shell.Shell, key string) {
	pg.mu.Lock()
	if pg.ChatExpandedKeys == nil {
		pg.ChatExpandedKeys = make(map[string]bool)
	}
	pg.ChatExpandedKeys[key] = !pg.ChatExpandedKeys[key]
	pg.mu.Unlock()
	pg.bumpDomains(s, DomainFeed)
}

func (pg *Page) toggleInteractionOption(s *shell.Shell, requestID, optID string, multi, allowCustom bool) {
	pg.mu.Lock()
	if pg.InteractionChoices == nil {
		pg.InteractionChoices = make(map[string]map[string]bool)
	}
	cur := pg.InteractionChoices[requestID]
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
	pg.InteractionChoices[requestID] = cur
	if sig, ok := pg.PromptInputs["interaction:"+requestID]; ok && strings.TrimSpace(sig.Peek()) != "" {
		sig.Set("")
	}
	pg.mu.Unlock()
	pg.bump(s)
}

func (pg *Page) submitInteractionResponse(
	s *shell.Shell,
	sessionID string,
	req protocol.SessionInteractionRequest,
	picked map[string]bool,
) bool {
	replySig := pg.promptInputSignal("interaction", req.RequestId)
	custom := strings.TrimSpace(replySig.Get())
	if custom != "" {
		return pg.respondInteractionRPC(s, sessionID, req.RequestId, custom, false)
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
			pg.mu.Lock()
			if pg.PromptErrors == nil {
				pg.PromptErrors = make(map[string]string)
			}
			pg.PromptErrors[req.RequestId] = err.Error()
			pg.mu.Unlock()
			pg.bump(s)
			return false
		}
	}
	pg.mu.Lock()
	pg.ResolvedRequests[req.RequestId] = true
	pg.clearPromptStateLocked(req.RequestId)
	pg.mu.Unlock()
	pg.InteractionReplyInput.Set("")
	pg.loadSessionEventsRPC(s, sessionID)
	pg.bump(s)
	return true
}

func (pg *Page) submitMultiQuestionResponse(
	s *shell.Shell,
	sessionID string,
	req protocol.SessionInteractionRequest,
	answers map[string]chat.PromptItemAnswer,
) bool {
	if len(req.Questions) <= 1 {
		// Single-question fast path preserves legacy OptionId/OptionIds/Text fields alongside Answers.
		for _, item := range answers {
			if strings.TrimSpace(item.Text) != "" && !req.MultiSelect {
				return pg.respondInteractionRPC(s, sessionID, req.RequestId, strings.TrimSpace(item.Text), false)
			}
			picked := make(map[string]bool, len(item.Selected))
			for _, sel := range item.Selected {
				picked[sel] = true
			}
			if len(picked) > 0 {
				return pg.submitInteractionResponse(s, sessionID, req, picked)
			}
		}
	}
	wireAnswers := make(map[string]protocol.SessionQuestionItemAnswer, len(answers))
	for qid, ans := range answers {
		var txtPtr *string
		if trimmed := strings.TrimSpace(ans.Text); trimmed != "" {
			txtPtr = &trimmed
		}
		if len(ans.Selected) == 0 && txtPtr == nil {
			continue
		}
		wireAnswers[qid] = protocol.SessionQuestionItemAnswer{
			Selected: append([]string(nil), ans.Selected...),
			Text:     txtPtr,
		}
	}
	if len(wireAnswers) == 0 {
		return false
	}
	if s != nil && s.Bridge != nil && sessionID != "" && req.RequestId != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		payload := protocol.SessionRespondInteractionInput{
			Id:        sessionID,
			RequestId: req.RequestId,
			Cancelled: new(false),
			Answers:   wireAnswers,
		}
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionRespondInteraction.Op(), payload); err != nil {
			pg.mu.Lock()
			if pg.PromptErrors == nil {
				pg.PromptErrors = make(map[string]string)
			}
			pg.PromptErrors[req.RequestId] = err.Error()
			pg.mu.Unlock()
			pg.bump(s)
			return false
		}
	}
	pg.mu.Lock()
	pg.ResolvedRequests[req.RequestId] = true
	pg.clearPromptStateLocked(req.RequestId)
	pg.mu.Unlock()
	pg.InteractionReplyInput.Set("")
	pg.loadSessionEventsRPC(s, sessionID)
	pg.bump(s)
	return true
}

func (pg *Page) removePendingAttachment(s *shell.Shell, idx int) {
	pg.mu.Lock()
	if idx >= 0 && idx < len(pg.PendingAttachments) {
		pg.PendingAttachments = append(pg.PendingAttachments[:idx], pg.PendingAttachments[idx+1:]...)
	}
	if idx >= 0 && idx < len(pg.PendingAttachNames) {
		pg.PendingAttachNames = append(pg.PendingAttachNames[:idx], pg.PendingAttachNames[idx+1:]...)
	}
	activeKey := pg.ActiveSessionUIKey
	if activeKey == "" {
		activeKey = pg.activeSessionKeyLocked()
	}
	if ui := pg.SessionUI[activeKey]; ui != nil {
		ui.PendingAttachments = append([]string(nil), pg.PendingAttachments...)
		ui.PendingAttachNames = append([]string(nil), pg.PendingAttachNames...)
	}
	pg.mu.Unlock()
	pg.bump(s)
}

func (pg *Page) executeSlashItem(s *shell.Shell, repo *RepoEntry, sessionID string, item SlashItem) {
	switch item.Action {
	case SlashActionCompact:
		pg.ChatDraft.Set("")
		pg.compactSessionRPC(s, sessionID)
	case SlashActionClear:
		pg.ChatDraft.Set("")
		pg.mu.Lock()
		pg.PendingAttachments = nil
		pg.PendingAttachNames = nil
		pg.EditingSeq = 0
		pg.EditingPreview = ""
		activeKey := pg.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = pg.activeSessionKeyLocked()
		}
		_ = pg.stepTurnLocked(activeKey, TurnEvent{Kind: TurnEvClearQueue})
		if ui := pg.SessionUI[activeKey]; ui != nil {
			ui.Draft = ""
			ui.PendingAttachments = nil
			ui.PendingAttachNames = nil
			ui.EditingSeq = 0
			ui.EditingPreview = ""
		}
		pg.SessionStatusNotice = locales.ChatClearedDraft()
		pg.mu.Unlock()
		if repo != nil {
			pg.openNewSessionOptimistic(s, repo)
		}
		pg.bump(s)
	case SlashActionStop:
		pg.ChatDraft.Set("")
		pg.stopSessionRPC(s, sessionID)
	case SlashActionModel:
		pg.ChatDraft.Set("")
		pg.cycleChatModelRPC(s, sessionID)
	case SlashActionEffort:
		pg.ChatDraft.Set("")
		pg.cycleChatEffortRPC(s, sessionID)
	case SlashActionPlan:
		pg.ChatDraft.Set("")
		pg.mu.Lock()
		if pg.ActivePermissionMode == protocol.SessionPermissionModePlan {
			pg.ActivePermissionMode = protocol.SessionPermissionModeAsk
		} else {
			pg.ActivePermissionMode = protocol.SessionPermissionModePlan
		}
		mode := pg.ActivePermissionMode
		activeKey := pg.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = pg.activeSessionKeyLocked()
		}
		if ui := pg.SessionUI[activeKey]; ui != nil {
			ui.ActivePermissionMode = mode
		}
		pg.mu.Unlock()
		if s != nil && s.Bridge != nil && sessionID != "" {
			ctx, cancel := rpcTimeoutCtx()
			defer cancel()
			_, _ = s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
				Id:             sessionID,
				PermissionMode: new(mode),
			})
		}
		pg.bump(s)
	case SlashActionReview:
		pg.ChatDraft.Set("")
		pg.sendSessionPromptRPC(s, repo, "Review the current uncommitted Git diff and summarize any bugs or risks.")
	default:
		pg.ChatDraft.Set("/" + item.Name + " ")
		pg.bump(s)
	}
}
