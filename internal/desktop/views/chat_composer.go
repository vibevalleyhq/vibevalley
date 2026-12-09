package views

import (
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/gui/components/biz/chat"
)

// ChatComposerOptions parameterizes ChatComposer, Model/Mode Popovers, and FloatingTaskHud.
type ChatComposerOptions struct {
	SessionID             string
	Repo                  *projectRepoEntry
	ActiveRuntime         string
	ActiveAgentID         string
	ActiveModel           string
	ActiveEffort          string
	PermissionMode        protocol.SessionPermissionMode
	Runtimes              []protocol.RuntimeInfo
	Agents                []protocol.Agent
	SlashCommands         []protocol.SessionSlashCommand
	Issues                []protocol.Issue
	Notes                 []protocol.Note
	PendingAttachIDs      []string
	PendingAttachName     []string
	Telemetry             ChatTelemetrySummary
	LastTurnMs            int64
	TelemetryOpen         bool
	ModelMenuOpen         bool
	ModeMenuOpen          bool
	ComposerFocused       bool
	TaskHudOpen           bool
	TaskHudPinned         bool
	SwarmOpen             bool
	VoiceRecording        bool
	Working               bool
	Todos                 *ChatTodoChecklist
	Subagents             []HudSubagentItem
	Swarm                 *protocol.SessionSwarmState
	HudIssues             []HudIssueItem
	EditedFiles           []HudEditedFileItem
	HudSummary            TaskHudSummary
	OpenFileTabs          []MentionTabHint
	EditingSeq            int64
	EditingPreview        string
	VerboseProcess        bool
	AutocompleteIdx       int
	AutocompleteDismissed string
	QueuedPrompts         []string
}

type chatModelOption = chat.ModelOption

var defaultChatModels = []chatModelOption{
	{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6"},
	{ID: "claude-opus-4-6", Label: "Claude Opus 4.6"},
	{ID: "gpt-5.4", Label: "GPT-5.4"},
	{ID: "gemini-3-pro", Label: "Gemini 3 Pro"},
	{ID: "claude-opus-4-6-orch", Label: "Claude Opus 4.6 · Swarm", Orchestrator: true},
}

func runtimeModelsFor(runtimes []protocol.RuntimeInfo, runtimeID string) ([]chatModelOption, []string) {
	for _, rt := range runtimes {
		if strings.EqualFold(rt.Id, runtimeID) || (IsAntigravityRuntime(rt.Id) && IsAntigravityRuntime(runtimeID)) {
			if rt.Models != nil && len(*rt.Models) > 0 {
				opts := make([]chatModelOption, 0, len(*rt.Models))
				var efforts []string
				for _, m := range *rt.Models {
					label := strings.TrimSpace(m.Name)
					if label == "" {
						label = m.Id
					}
					opts = append(opts, chatModelOption{
						ID:           m.Id,
						Label:        label,
						Orchestrator: strings.Contains(strings.ToLower(m.Id), "orch") || strings.Contains(strings.ToLower(label), "swarm"),
					})
					if len(efforts) == 0 && len(m.EffortLevels) > 0 {
						efforts = append([]string(nil), m.EffortLevels...)
					}
				}
				if len(efforts) == 0 {
					efforts = []string{"low", "medium", "high"}
				}
				return opts, efforts
			}
		}
	}
	if IsAntigravityRuntime(runtimeID) {
		return []chatModelOption{
			{ID: "gemini-2.5-pro", Label: "Gemini 2.5 Pro"},
			{ID: "gemini-3-pro", Label: "Gemini 3 Pro"},
			{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6"},
			{ID: "claude-opus-4-6", Label: "Claude Opus 4.6"},
		}, []string{"low", "medium", "high"}
	}
	return defaultChatModels, []string{"low", "medium", "high"}
}

func chatModelDisplayLabel(runtimes []protocol.RuntimeInfo, modelID, runtimeName string) string {
	for _, rt := range runtimes {
		if rt.Models != nil {
			for _, m := range *rt.Models {
				if m.Id == modelID {
					if strings.TrimSpace(m.Name) != "" {
						return m.Name
					}
					return m.Id
				}
			}
		}
	}
	for _, m := range defaultChatModels {
		if m.ID == modelID {
			return m.Label
		}
	}
	if modelID != "" {
		return modelID
	}
	return RuntimeDisplayName(runtimes, runtimeName)
}

func chatPermissionModeDisplay(mode protocol.SessionPermissionMode, zh bool) (icon, label, hint string) {
	return chat.PermissionModeDisplay(string(mode), zh)
}

func buildAgentOptions(opts ChatComposerOptions) []chat.AgentOption {
	if len(opts.Runtimes) > 0 {
		out := make([]chat.AgentOption, 0, len(opts.Runtimes))
		for _, rt := range opts.Runtimes {
			name := strings.TrimSpace(rt.Preset.Label)
			if name == "" {
				name = rt.Id
			}
			if IsAntigravityRuntime(rt.Id) {
				name = "Antigravity (agy)"
			}
			out = append(out, chat.AgentOption{ID: rt.Id, Name: name, Runtime: rt.Id})
		}
		return out
	}
	if len(opts.Agents) > 0 {
		out := make([]chat.AgentOption, 0, len(opts.Agents))
		for _, a := range opts.Agents {
			name := strings.TrimSpace(a.Name)
			if name == "" {
				name = a.Id
			}
			out = append(out, chat.AgentOption{ID: a.Id, Name: name, Runtime: a.Runtime})
		}
		return out
	}
	return []chat.AgentOption{
		{ID: "antigravity", Name: "Antigravity (agy)", Runtime: "antigravity"},
		{ID: "claude", Name: "Claude Code", Runtime: "claude"},
		{ID: "codex", Name: "Codex", Runtime: "codex"},
		{ID: "opencode", Name: "OpenCode", Runtime: "opencode"},
	}
}

func (st *projectsViewState) syncComposerMenuSignals(s *shell.Shell) {
	st.mu.Lock()
	modelOpen, modeOpen, telOpen := st.ModelMenuOpen, st.ModeMenuOpen, st.TelemetryOpen
	st.mu.Unlock()
	if st.ModelMenuSig != nil && st.ModelMenuSig.Peek() != modelOpen {
		st.ModelMenuSig.Set(modelOpen)
	}
	if st.ModeMenuSig != nil && st.ModeMenuSig.Peek() != modeOpen {
		st.ModeMenuSig.Set(modeOpen)
	}
	syncComposerPopoverLayer(s, "chat-model-popover", modelOpen, func() {
		st.mu.Lock()
		st.ModelMenuOpen = false
		st.mu.Unlock()
		st.bumpDomains(s, projDomainComposer)
	})
	syncComposerPopoverLayer(s, "chat-permission-popover", modeOpen, func() {
		st.mu.Lock()
		st.ModeMenuOpen = false
		st.mu.Unlock()
		st.bumpDomains(s, projDomainComposer)
	})
	syncComposerPopoverLayer(s, "chat-telemetry-popover", telOpen, func() {
		st.mu.Lock()
		st.TelemetryOpen = false
		st.mu.Unlock()
		st.bumpDomains(s, projDomainComposer)
	})
}

func syncComposerPopoverLayer(s *shell.Shell, id string, open bool, onClose func()) {
	if s == nil || s.Env == nil || s.Env.Layers == nil {
		return
	}
	if open {
		s.Env.Layers.Push(components.LayerEntry{
			ID:             id,
			Kind:           components.LayerPopover,
			CloseOnEscape:  true,
			CloseOnOutside: true,
			OnDismiss:      onClose,
		})
	} else {
		s.Env.Layers.Remove(id)
	}
}

// FloatingTaskHud renders the top-right floating task radar pill or expanded card via `kit/ui/components/chat`.
func FloatingTaskHud(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions) {
	if !opts.HudSummary.HasContent {
		return
	}
	syncComposerPopoverLayer(s, "chat-task-hud-popover", opts.TaskHudOpen && !opts.TaskHudPinned, func() {
		st.mu.Lock()
		st.TaskHudOpen = false
		st.mu.Unlock()
		st.bumpDomains(s, projDomainComposer|projDomainFeed)
	})
	chat.FloatingTaskHud(p, chat.TaskHudProps{
		SessionID:   opts.SessionID,
		Summary:     opts.HudSummary,
		Todos:       opts.Todos,
		Subagents:   opts.Subagents,
		Swarm:       toChatSwarmView(opts.Swarm),
		Issues:      opts.HudIssues,
		EditedFiles: opts.EditedFiles,
		Telemetry:   opts.Telemetry,
		Working:     opts.Working,
		Open:        opts.TaskHudOpen,
		Pinned:      opts.TaskHudPinned,
		Zh:          s != nil && s.Locale == protocol.LocaleZh,
		OnExpand: func() {
			st.mu.Lock()
			st.TaskHudOpen = true
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer|projDomainFeed)
		},
		OnTogglePin: func() {
			st.mu.Lock()
			st.TaskHudPinned = !st.TaskHudPinned
			if st.TaskHudPinned {
				st.TaskHudOpen = true
			}
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer|projDomainFeed)
		},
		OnCollapse: func() {
			st.mu.Lock()
			st.TaskHudOpen = false
			st.TaskHudPinned = false
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer|projDomainFeed)
		},
		OnJumpToPending: func() {
			st.jumpChatFeedToLatest()
		},
		OnOpenIssue: func(_ HudIssueItem) {
			if s != nil {
				s.Navigate(string(shell.RouteBoard))
			}
		},
		OnOpenSubagent: func(convID string) {
			st.loadChildTranscriptRPC(s, opts.SessionID, convID)
		},
		OnInspectSwarm: func(memberName string) {
			st.mu.Lock()
			st.SwarmOpen = true
			st.SwarmSelectedMember = memberName
			st.SwarmTab = "roster"
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer|projDomainFeed)
		},
		OnOpenFile: func(fp string) {
			if opts.Repo != nil {
				st.openFileInPrimarySource(s, opts.Repo, fp)
			}
		},
		OnCompactContext: func() {
			st.compactSessionRPC(s, opts.SessionID)
		},
	})
}

func buildComposerSnapshot(s *shell.Shell, st *projectsViewState, opts ChatComposerOptions) chat.ComposerSnapshot {
	zh := s != nil && s.Locale == protocol.LocaleZh
	rtName := RuntimeDisplayName(opts.Runtimes, opts.ActiveRuntime)
	models, efforts := runtimeModelsFor(opts.Runtimes, opts.ActiveRuntime)

	var treeFiles []MentionFileItem
	var changes []projectGitChange
	var branch string
	branchAdded, branchRemoved := 0, 0
	if opts.Repo != nil {
		treeFiles = FlattenTreeFiles(opts.Repo.Tree)
		changes = opts.Repo.Changes
		branch = opts.Repo.Branch
		for _, ch := range changes {
			branchAdded += ch.Added
			branchRemoved += ch.Removed
		}
	}
	rankedMentions, gitStatusMap := rankMentionFilesGitFirst(treeFiles, opts.OpenFileTabs, changes, opts.Agents)

	attachments := make([]chat.AttachmentView, 0, len(opts.PendingAttachName))
	for idx, name := range opts.PendingAttachName {
		attID := ""
		if idx < len(opts.PendingAttachIDs) {
			attID = opts.PendingAttachIDs[idx]
		}
		av := chat.AttachmentView{ID: attID, Name: name}
		if cached := st.cachedAttachmentImage(attID); cached != nil && cached.Source != nil {
			av.Image = cached.Source
			av.RawBytes = cached.Raw
		}
		attachments = append(attachments, av)
	}

	st.mu.Lock()
	hintOpen := st.ux.ShortcutHintOpen
	st.mu.Unlock()

	return chat.ComposerSnapshot{
		SessionID:             opts.SessionID,
		RuntimeDisplayName:    rtName,
		ModelTriggerLabel:     chatModelDisplayLabel(opts.Runtimes, opts.ActiveModel, rtName),
		ActiveAgentID:         opts.ActiveAgentID,
		ActiveRuntime:         opts.ActiveRuntime,
		ActiveModel:           opts.ActiveModel,
		ActiveEffort:          opts.ActiveEffort,
		PermissionMode:        string(opts.PermissionMode),
		Agents:                buildAgentOptions(opts),
		Models:                models,
		EffortLevels:          efforts,
		SlashCommands:         slashCommandInputs(opts.SlashCommands),
		MentionFiles:          rankedMentions,
		MentionGitStatus:      gitStatusMap,
		HashRefs:              BuildHashRefItems(opts.Issues, opts.Notes),
		Attachments:           attachments,
		PastedSnippets:        st.activePastedSnippets(),
		QueuedPrompts:         opts.QueuedPrompts,
		Telemetry:             opts.Telemetry,
		LastTurnMs:            opts.LastTurnMs,
		TelemetryOpen:         opts.TelemetryOpen,
		ModelMenuOpen:         opts.ModelMenuOpen,
		ModeMenuOpen:          opts.ModeMenuOpen,
		SwarmOpen:             opts.SwarmOpen,
		Swarm:                 toChatSwarmView(opts.Swarm),
		VoiceRecording:        opts.VoiceRecording,
		Working:               opts.Working,
		EscStopArmed:          st.isEscStopArmed(),
		EditingSeq:            opts.EditingSeq,
		EditingPreview:        opts.EditingPreview,
		VerboseProcess:        opts.VerboseProcess,
		AutocompleteIdx:       opts.AutocompleteIdx,
		AutocompleteDismissed: opts.AutocompleteDismissed,
		Branch:                branch,
		BranchAdded:           branchAdded,
		BranchRemoved:         branchRemoved,
		SentCount:             st.composerSentCount(opts),
		ShortcutHintOpen:      hintOpen,
		Zh:                    zh,
	}
}

// ChatComposer renders the persistent multi-line composer card + footer by assembling `kit/ui/components/chat.Composer`.
func ChatComposer(p components.Palette, s *shell.Shell, st *projectsViewState) {
	readOpts := func() ChatComposerOptions {
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
		if st.composerRev != nil {
			_ = st.composerRev.Get()
		}
		if st.feedRev != nil {
			_ = st.feedRev.Get()
		}
		return st.snapshotComposerOptions(s)
	}

	chat.Composer(p, chat.ComposerProps{
		DraftSig:       st.ChatDraft,
		FocusedSig:     st.ComposerFocusedSig,
		ModelMenuSig:   st.ModelMenuSig,
		ModeMenuSig:    st.ModeMenuSig,
		ModelSearchSig: st.ModelSearch,
		ReadSnapshot: func() chat.ComposerSnapshot {
			return buildComposerSnapshot(s, st, readOpts())
		},
		PeekSnapshot: func() chat.ComposerSnapshot {
			return buildComposerSnapshot(s, st, st.snapshotComposerOptions(s))
		},
		OnBindInput: func(el myui.Element) {
			st.mu.Lock()
			st.ux.ComposerInputRef = el
			st.mu.Unlock()
		},
		OnFocusInput:   func() { st.focusComposerInput() },
		IsInputFocused: func() bool { return st.isComposerFocused() },
		OnFocusChange: func(in bool) {
			st.mu.Lock()
			st.ComposerFocused = in
			st.mu.Unlock()
		},
		OnDraftChange: func(draft string) {
			st.recordActiveDraftChanged(s, draft)
		},
		OnPaste: func(pastedText string) bool {
			imgs := platform.ClipboardReadPastedImages(pastedText)
			if len(imgs) > 0 {
				for _, img := range imgs {
					st.attachBytesRPC(s, img.Name, img.Mime, img.Data)
				}
				return true
			}
			return st.handleSmartPaste(s, pastedText)
		},
		OnHistoryKey: func(inp *myui.TextAreaElement, ev myui.TextKey, draft string) bool {
			return st.handleComposerHistoryKey(inp, ev, draft, st.snapshotComposerOptions(s))
		},
		OnSubmit: func() {
			repo, sid := st.activeSessionTarget()
			st.submitComposerWithUX(s, repo, sid)
		},
		OnExecuteSlash: func(item SlashItem) {
			opts := st.snapshotComposerOptions(s)
			st.executeSlashItemWithUX(s, opts.Repo, opts.SessionID, item)
		},
		OnStepAutocomplete: func(delta, total int) {
			st.mu.Lock()
			st.AutocompleteIdx = (st.AutocompleteIdx + delta + total) % total
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer)
		},
		OnResetAutocomplete: func() {
			st.mu.Lock()
			st.AutocompleteIdx = 0
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer)
		},
		OnDismissMenu: func(draft string) {
			st.mu.Lock()
			st.AutocompleteDismissed = draft
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer)
		},
		OnRemoveQueued: func(i int) {
			st.mu.Lock()
			if i >= 0 && i < len(st.QueuedPrompts) {
				st.QueuedPrompts = append(st.QueuedPrompts[:i], st.QueuedPrompts[i+1:]...)
			}
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer)
		},
		OnCancelEditing: func() {
			st.mu.Lock()
			st.EditingSeq = 0
			st.EditingPreview = ""
			st.mu.Unlock()
			st.ChatDraft.Set("")
			st.bumpDomains(s, projDomainComposer)
		},
		OnRemoveAttachment: func(idx int) {
			st.removePendingAttachment(s, idx)
		},
		OnToggleSnippet: func(i int) {
			st.mu.Lock()
			key := st.activeSnippetKeyLocked()
			if list := st.ux.PastedSnippets[key]; i >= 0 && i < len(list) {
				list[i].Expanded = !list[i].Expanded
				st.ux.PastedSnippets[key] = list
			}
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer)
		},
		OnRemoveSnippet: func(i int) {
			st.mu.Lock()
			key := st.activeSnippetKeyLocked()
			if list := st.ux.PastedSnippets[key]; i >= 0 && i < len(list) {
				st.ux.PastedSnippets[key] = append(list[:i], list[i+1:]...)
			}
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer)
		},
		OnAttachFile: func() {
			opts := st.snapshotComposerOptions(s)
			st.attachCurrentFileRPC(s, opts.Repo)
		},
		OnToggleModelMenu: func() {
			st.mu.Lock()
			opening := !st.ModelMenuOpen
			st.ModelMenuOpen = opening
			st.ModeMenuOpen = false
			st.TelemetryOpen = false
			needRefresh := opening && !st.RuntimesProbed
			st.mu.Unlock()
			if needRefresh {
				st.scheduleRuntimesSync(s, true)
			}
			st.bumpDomains(s, projDomainComposer)
		},
		OnModelMenuWatch: func(open bool) {
			st.mu.Lock()
			changed := st.ModelMenuOpen != open
			st.ModelMenuOpen = open
			st.mu.Unlock()
			if changed {
				st.bumpDomains(s, projDomainComposer)
			}
		},
		OnToggleModeMenu: func() {
			st.mu.Lock()
			st.ModeMenuOpen = !st.ModeMenuOpen
			st.ModelMenuOpen = false
			st.TelemetryOpen = false
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer)
		},
		OnModeMenuWatch: func(open bool) {
			st.mu.Lock()
			changed := st.ModeMenuOpen != open
			st.ModeMenuOpen = open
			st.mu.Unlock()
			if changed {
				st.bumpDomains(s, projDomainComposer)
			}
		},
		OnRefreshAgents: func() {
			st.refreshRuntimesRPC(s)
		},
		OnSelectAgent: func(agentID, runtimeID string) {
			st.selectChatAgent(s, agentID, runtimeID)
		},
		OnSelectModel: func(modelID string) {
			opts := st.snapshotComposerOptions(s)
			st.selectChatModelRPC(s, opts.SessionID, modelID)
		},
		OnSelectEffort: func(effort string) {
			opts := st.snapshotComposerOptions(s)
			st.selectChatEffortRPC(s, opts.SessionID, effort)
		},
		OnSelectPermMode: func(mode string) {
			opts := st.snapshotComposerOptions(s)
			st.selectPermissionModeRPC(s, opts.SessionID, protocol.SessionPermissionMode(mode))
		},
		OnClearDraft: func() {
			opts := st.snapshotComposerOptions(s)
			st.clearDraftWithUndo(s, opts.Repo)
		},
		OnToggleSwarm: func() {
			st.mu.Lock()
			st.SwarmOpen = !st.SwarmOpen
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer|projDomainFeed)
		},
		OnToggleVoice: func() {
			st.toggleVoiceDictate(s)
		},
		OnStop: func() {
			opts := st.snapshotComposerOptions(s)
			if opts.SessionID != "" {
				st.stopSessionRPC(s, opts.SessionID)
			}
		},
		OnToggleVerbose: func() {
			st.mu.Lock()
			st.VerboseProcess = !st.VerboseProcess
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer|projDomainFeed)
		},
		OnToggleTelemetry: func() {
			st.mu.Lock()
			st.TelemetryOpen = !st.TelemetryOpen
			st.ModelMenuOpen = false
			st.ModeMenuOpen = false
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer)
		},
		OnCompactContext: func() {
			opts := st.snapshotComposerOptions(s)
			st.mu.Lock()
			st.TelemetryOpen = false
			st.mu.Unlock()
			st.compactSessionRPC(s, opts.SessionID)
		},
		OnToggleShortcutHint: func() {
			st.mu.Lock()
			st.ux.ShortcutHintOpen = !st.ux.ShortcutHintOpen
			st.mu.Unlock()
			st.bumpDomains(s, projDomainComposer)
		},
		OnClosePopovers: func() bool {
			st.mu.Lock()
			closed := st.ModelMenuOpen || st.ModeMenuOpen || st.TelemetryOpen || st.TaskHudOpen
			st.ModelMenuOpen, st.ModeMenuOpen, st.TelemetryOpen, st.TaskHudOpen = false, false, false, false
			st.mu.Unlock()
			if closed {
				st.bumpDomains(s, projDomainComposer)
			}
			return closed
		},
		OnEscapeStop: func() bool {
			return st.handleComposerEscapeStop(s)
		},
		OnCyclePermMode: func() {
			st.cyclePermissionModeUX(s)
		},
		OnCycleSession: func(delta int) {
			st.cycleActiveRepoSession(s, delta)
		},
		OnNewSession: func() {
			st.openNewSessionOptimistic(s, nil)
		},
		OnArchiveSession: func() {
			st.archiveActiveSessionWithUndo(s)
		},
		RenderFooterLeftSlot: func() {
			opts := readOpts()
			st.renderOtherDraftsPill(p, s, opts.Repo, opts.SessionID, s != nil && s.Locale == protocol.LocaleZh)
		},
	})
}
