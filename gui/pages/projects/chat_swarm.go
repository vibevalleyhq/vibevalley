package projects

import (
	"encoding/json"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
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
			pg.markViewDirty(s)
		},
		OnClose: func() {
			pg.mu.Lock()
			pg.SwarmOpen = false
			pg.mu.Unlock()
			pg.markViewDirty(s)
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
			pg.markViewDirty(s)
		},
		OnSelectAgentFilt: func(agent string) {
			pg.mu.Lock()
			pg.SwarmAgentFilter = agent
			pg.mu.Unlock()
			pg.markViewDirty(s)
		},
	})
}

func (pg *Page) inspectSwarmMember(s *shell.Shell, sessionID string, member SessionSwarmMember) {
	pg.mu.Lock()
	pg.SwarmTab = "roster"
	pg.SwarmSelectedMember = member.Name
	pg.mu.Unlock()
	if sessionID != "" && member.ConversationId != "" {
		pg.loadChildTranscript(s, sessionID, member.ConversationId)
	}
	pg.markViewDirty(s)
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
	if sig, ok := pg.PromptInputs[chat.PromptSignalKey{Kind: chat.PromptSigInteraction, RequestID: requestID}]; ok && strings.TrimSpace(sig.Peek()) != "" {
		sig.Set("")
	}
	pg.mu.Unlock()
	pg.markViewDirty(s)
}

func (pg *Page) submitInteractionResponse(
	s *shell.Shell,
	sessionID string,
	req protocol.SessionInteractionRequest,
	picked map[string]bool,
) bool {
	replySig := pg.promptInputSignal(chat.PromptSignalKey{Kind: chat.PromptSigInteraction, RequestID: req.RequestId})
	custom := strings.TrimSpace(replySig.Get())
	if custom != "" {
		return pg.respondInteraction(s, sessionID, req.RequestId, custom, false)
	}
	var chosenIDs []string
	var opts []protocol.SessionInteractionOption
	qID := "q1"
	if len(req.Questions) > 0 {
		if req.Questions[0].ID != "" {
			qID = req.Questions[0].ID
		}
		opts = req.Questions[0].Options
	}
	for _, opt := range opts {
		if picked[opt.ID] {
			chosenIDs = append(chosenIDs, opt.ID)
		}
	}
	if len(chosenIDs) == 0 {
		return false
	}
	return pg.submitMultiQuestionResponse(s, sessionID, req, map[string]chat.PromptItemAnswer{
		qID: {Selected: chosenIDs},
	})
}

func (pg *Page) submitMultiQuestionResponse(
	s *shell.Shell,
	sessionID string,
	req protocol.SessionInteractionRequest,
	answers map[string]chat.PromptItemAnswer,
) bool {
	wireAnswers := sessionmodel.CleanQuestionAnswers(answers)
	if len(wireAnswers) == 0 {
		return false
	}
	if s != nil && s.Bridge != nil && sessionID != "" && req.RequestId != "" {
		ctx, cancel := serverCallTimeout()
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
			pg.markViewDirty(s)
			return false
		}
	}
	pg.mu.Lock()
	pg.ResolvedRequests[req.RequestId] = true
	pg.clearPromptStateLocked(req.RequestId)
	pg.mu.Unlock()
	pg.InteractionReplyInput.Set("")
	pg.loadSessionEvents(s, sessionID)
	pg.markViewDirty(s)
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
	if activeKey.IsEmpty() {
		activeKey = pg.activeSessionKeyLocked()
	}
	if ui := pg.SessionUI[activeKey]; ui != nil {
		ui.PendingAttachments = append([]string(nil), pg.PendingAttachments...)
		ui.PendingAttachNames = append([]string(nil), pg.PendingAttachNames...)
	}
	pg.mu.Unlock()
	pg.markViewDirty(s)
}

func (pg *Page) executeSlashItem(s *shell.Shell, repo *RepoEntry, sessionID string, item SlashItem) {
	switch item.Action {
	case chat.SlashActionCrew:
		pg.executeSlashCrew(s, sessionID)
		return
	case SlashActionCompact:
		pg.ChatDraft.Set("")
		pg.compactSession(s, sessionID)
	case SlashActionClear:
		pg.ChatDraft.Set("")
		pg.mu.Lock()
		pg.PendingAttachments = nil
		pg.PendingAttachNames = nil
		pg.EditingSeq = 0
		pg.EditingPreview = ""
		activeKey := pg.ActiveSessionUIKey
		if activeKey.IsEmpty() {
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
		pg.markViewDirty(s)
	case SlashActionStop:
		pg.ChatDraft.Set("")
		pg.stopSession(s, sessionID)
	case SlashActionModel:
		pg.ChatDraft.Set("")
		pg.cycleChatModel(s, sessionID)
	case SlashActionEffort:
		pg.ChatDraft.Set("")
		pg.cycleChatEffort(s, sessionID)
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
		if activeKey.IsEmpty() {
			activeKey = pg.activeSessionKeyLocked()
		}
		if ui := pg.SessionUI[activeKey]; ui != nil {
			ui.ActivePermissionMode = mode
		}
		pg.mu.Unlock()
		if s != nil && s.Bridge != nil && sessionID != "" {
			ctx, cancel := serverCallTimeout()
			defer cancel()
			_, _ = s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
				Id:             sessionID,
				PermissionMode: new(mode),
			})
		}
		pg.markViewDirty(s)
	case SlashActionReview:
		pg.ChatDraft.Set("")
		pg.sendSessionPrompt(s, repo, "Review the current uncommitted Git diff and summarize any bugs or risks.")
	default:
		pg.ChatDraft.Set("/" + item.Name + " ")
		pg.markViewDirty(s)
	}
}

// SessionSlashCommand describes one slash command candidate offered in the session composer.
type SessionSlashCommand struct {
	Name         string  `json:"name"`
	Description  *string `json:"description,omitempty"`
	ArgumentHint *string `json:"argumentHint,omitempty"`
}

type SessionSwarmRole string

const (
	SessionSwarmRoleCoordinator SessionSwarmRole = "coordinator"
	SessionSwarmRoleWorker      SessionSwarmRole = "worker"
)

func ParseSessionSwarmRole(s string) (SessionSwarmRole, bool) {
	switch SessionSwarmRole(s) {
	case SessionSwarmRoleCoordinator, SessionSwarmRoleWorker:
		return SessionSwarmRole(s), true
	default:
		return "", false
	}
}

func (r *SessionSwarmRole) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "SessionSwarmRole", ParseSessionSwarmRole, r)
}

type SessionSwarmMemberState string

const (
	SessionSwarmMemberStateWorking SessionSwarmMemberState = "working"
	SessionSwarmMemberStateWaiting SessionSwarmMemberState = "waiting"
	SessionSwarmMemberStateStopped SessionSwarmMemberState = "stopped"
	SessionSwarmMemberStateKilled  SessionSwarmMemberState = "killed"
)

func ParseSessionSwarmMemberState(s string) (SessionSwarmMemberState, bool) {
	switch SessionSwarmMemberState(s) {
	case SessionSwarmMemberStateWorking, SessionSwarmMemberStateWaiting, SessionSwarmMemberStateStopped, SessionSwarmMemberStateKilled:
		return SessionSwarmMemberState(s), true
	default:
		return "", false
	}
}

func (s *SessionSwarmMemberState) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "SessionSwarmMemberState", ParseSessionSwarmMemberState, s)
}

type SessionSwarmMember struct {
	Name           string                  `json:"name"`
	ConversationId string                  `json:"conversationId"`
	Role           SessionSwarmRole        `json:"role"`
	State          SessionSwarmMemberState `json:"state"`
	WakeMode       *string                 `json:"wakeMode,omitempty"`
	WaitSince      *int64                  `json:"waitSince,omitempty"`
	Model          *string                 `json:"model,omitempty"`
	WorkspaceMode  *string                 `json:"workspaceMode,omitempty"`
	Workspace      *string                 `json:"workspace,omitempty"`
	DiffAdded      *int64                  `json:"diffAdded,omitempty"`
	DiffRemoved    *int64                  `json:"diffRemoved,omitempty"`
	Task           *string                 `json:"task,omitempty"`
}

type SessionSwarmThread struct {
	Id      string   `json:"id"`
	Title   string   `json:"title"`
	Goal    *string  `json:"goal,omitempty"`
	Members []string `json:"members"`
}

func (t SessionSwarmThread) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmThread
	cp := alias(t)
	cp.Members = protocol.NonNilSlice(cp.Members)
	return json.Marshal(cp)
}

type SessionSwarmOverview struct {
	GoalTitle *string              `json:"goalTitle,omitempty"`
	GoalLine  *string              `json:"goalLine,omitempty"`
	Threads   []SessionSwarmThread `json:"threads"`
	Tasks     map[string]string    `json:"tasks"`
}

func (o SessionSwarmOverview) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmOverview
	cp := alias(o)
	cp.Threads = protocol.NonNilSlice(cp.Threads)
	cp.Tasks = protocol.NonNilMap(cp.Tasks)
	return json.Marshal(cp)
}

type SessionSwarmMessage struct {
	Seq   int64   `json:"seq"`
	Agent string  `json:"agent"`
	Text  string  `json:"text"`
	Time  string  `json:"time"`
	Kind  *string `json:"kind,omitempty"`
}

type SessionSwarmState struct {
	SwarmId       string                `json:"swarmId"`
	Title         *string               `json:"title,omitempty"`
	WorkingCount  int64                 `json:"workingCount"`
	ActiveCount   int64                 `json:"activeCount"`
	Members       []SessionSwarmMember  `json:"members"`
	Overview      *SessionSwarmOverview `json:"overview,omitempty"`
	Messages      []SessionSwarmMessage `json:"messages"`
	TotalMessages int64                 `json:"totalMessages"`
}

func (s SessionSwarmState) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmState
	cp := alias(s)
	cp.Members = protocol.NonNilSlice(cp.Members)
	cp.Messages = protocol.NonNilSlice(cp.Messages)
	return json.Marshal(cp)
}
