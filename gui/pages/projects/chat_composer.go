package projects

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// ChatComposerOptions parameterizes ChatComposer, Model/Mode Popovers, and FloatingTaskHud.
type ChatComposerOptions struct {
	SessionID                   string
	Repo                        *RepoEntry
	ActiveRuntime               string
	ActiveAgentID               string
	ActiveModel                 string
	ActiveEffort                string
	PermissionMode              protocol.SessionPermissionMode
	UserQuestionsOff            bool
	Runtimes                    []protocol.RuntimeInfo
	Agents                      []protocol.Agent
	SlashCommands               []SessionSlashCommand
	Issues                      []protocol.Issue
	Notes                       []protocol.Note
	PendingAttachIDs            []string
	PendingAttachName           []string
	Telemetry                   ChatTelemetrySummary
	LastTurnMs                  int64
	TelemetryOpen               bool
	QuotaOpen                   bool
	ModelMenuOpen               bool
	ModelsLoading, ModelsFailed bool
	ModeMenuOpen                bool
	ComposerFocused             bool
	TaskHudOpen                 bool
	TaskHudPinned               bool
	SwarmOpen                   bool
	VoiceRecording              bool
	Working                     bool
	Todos                       *ChatTodoChecklist
	Subagents                   []HudSubagentItem
	Swarm                       *SessionSwarmState
	HudIssues                   []HudIssueItem
	EditedFiles                 []HudEditedFileItem
	HudSummary                  TaskHudSummary
	OpenFileTabs                []MentionTabHint
	EditingSeq                  int64
	EditingPreview              string
	VerboseProcess              bool
	AutocompleteIdx             int
	AutocompleteDismissed       string
	QueuedPrompts               []chat.QueuedPrompt
}

type chatModelOption = chat.ModelOption

// Only advertise models reported by this runtime. Two providers can share
// an ID but offer different names and reasoning capabilities.
func runtimeModelsFor(runtimes []protocol.RuntimeInfo, runtimeID, modelID string) ([]chatModelOption, []string) {
	for _, rt := range runtimes {
		if !sameRuntimeID(rt.Id, runtimeID) || rt.Models == nil {
			continue
		}
		if modelID == "" {
			modelID = defaultModelForRuntimeInfo(rt)
		}
		var opts []chatModelOption
		var levels []string
		seen := make(map[string]bool)
		for _, m := range *rt.Models {
			id := strings.TrimSpace(m.Id)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			label := strings.TrimSpace(m.Name)
			if label == "" {
				label = id
			}
			opts = append(opts, chatModelOption{ID: id, Label: label, Orchestrator: strings.Contains(strings.ToLower(id), "orch") || strings.Contains(strings.ToLower(label), "swarm")})
			if id == modelID {
				for _, level := range m.EffortLevels {
					if v := strings.TrimSpace(level); v != "" && !slices.Contains(levels, v) {
						levels = append(levels, v)
					}
				}
			}
		}
		return opts, levels
	}
	return nil, nil
}

func modelEffort(runtimes []protocol.RuntimeInfo, runtimeID, modelID, current string, levels []string) string {
	if slices.Contains(levels, current) {
		return current
	}
	for _, rt := range runtimes {
		if sameRuntimeID(rt.Id, runtimeID) {
			if modelID == "" {
				modelID = defaultModelForRuntimeInfo(rt)
			}
			if v := defaultEffortForRuntimeModel(rt, modelID); slices.Contains(levels, v) {
				return v
			}
		}
	}
	return ""
}

func chatModelDisplayLabel(runtimes []protocol.RuntimeInfo, modelID, runtimeID string) string {
	for _, rt := range runtimes {
		if !sameRuntimeID(rt.Id, runtimeID) || rt.Models == nil {
			continue
		}
		if modelID == "" {
			modelID = defaultModelForRuntimeInfo(rt)
		}
		for _, m := range *rt.Models {
			if strings.TrimSpace(m.Id) == modelID && strings.TrimSpace(m.Name) != "" {
				return strings.TrimSpace(m.Name)
			}
		}
	}
	if modelID != "" {
		// DeepSeek Harness encodes model IDs as JSON tuples like `["deepseek-official","deepseek-v4-flash"]`.
		if strings.HasPrefix(modelID, "[") && strings.HasSuffix(modelID, "]") {
			var tuple []string
			if err := json.Unmarshal([]byte(modelID), &tuple); err == nil && len(tuple) >= 2 && strings.TrimSpace(tuple[1]) != "" {
				return strings.TrimSpace(tuple[1])
			}
		}
		return modelID
	}
	return RuntimeDisplayName(runtimes, runtimeID)
}

func chatPermissionModeDisplay(mode protocol.SessionPermissionMode, zh bool) (icon, label, hint string) {
	return chat.PermissionModeDisplay(string(mode), zh)
}

func buildAgentOptions(opts ChatComposerOptions) []chat.AgentOption {
	if len(opts.Runtimes) > 0 {
		collect := func(filterAvailable bool) []chat.AgentOption {
			var primary, secondary, rest []chat.AgentOption
			for _, rt := range opts.Runtimes {
				if filterAvailable {
					available := rt.Installation.Status == protocol.InstallationStatusAvailable && rt.Settings.Enabled
					active := opts.ActiveRuntime != "" && sameRuntimeID(rt.Id, opts.ActiveRuntime)
					if !available && !active {
						continue
					}
				}
				name := strings.TrimSpace(rt.Preset.Label)
				if name == "" {
					name = rt.Id
				}
				if IsAntigravityRuntime(rt.Id) {
					name = "Antigravity (agy)"
					primary = append(primary, chat.AgentOption{ID: rt.Id, Name: name, Runtime: rt.Id})
					continue
				}
				if IsPiRuntime(rt.Id) {
					name = "Pi"
					secondary = append(secondary, chat.AgentOption{ID: rt.Id, Name: name, Runtime: rt.Id})
					continue
				}
				rest = append(rest, chat.AgentOption{ID: rt.Id, Name: name, Runtime: rt.Id})
			}
			out := make([]chat.AgentOption, 0, len(primary)+len(secondary)+len(rest))
			out = append(out, primary...)
			out = append(out, secondary...)
			out = append(out, rest...)
			return out
		}
		if visible := collect(true); len(visible) > 0 {
			return visible
		}
		return collect(false)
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
	return nil
}

func (pg *Page) syncComposerMenuSignals(s *shell.Shell) {
	syncAllComposerPopoverLayers(s, pg)
}

func syncComposerPopoverLayer(s *shell.Shell, id string, open bool, onClose func()) {
	if s == nil || s.Env == nil || s.Env.Layers == nil {
		return
	}
	if open {
		s.Env.Layers.Push(design.LayerEntry{
			ID:             id,
			Kind:           design.LayerPopover,
			CloseOnEscape:  true,
			CloseOnOutside: true,
			OnDismiss:      onClose,
		})
	} else {
		s.Env.Layers.Remove(id)
	}
}

// FloatingTaskHud renders the top-right floating task radar pill or expanded card via `gui/components/chat`.
func FloatingTaskHud(p design.Palette, s *shell.Shell, pg *Page, opts ChatComposerOptions) {
	if !opts.HudSummary.HasContent {
		return
	}
	syncComposerPopoverLayer(s, "chat-task-hud-popover", opts.TaskHudOpen && !opts.TaskHudPinned, func() {
		pg.mu.Lock()
		pg.TaskHudOpen = false
		pg.mu.Unlock()
		pg.bumpDomains(s, DomainComposer|DomainFeed)
	})
	chat.AgentTaskList(p, chat.AgentTaskListProps{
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
		ScrollState: pg.rightHubScrollState(s, "projects:task-hud:"+opts.SessionID),
		OnExpand: func() {
			pg.mu.Lock()
			pg.TaskHudOpen = true
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnTogglePin: func() {
			pg.mu.Lock()
			pg.TaskHudPinned = !pg.TaskHudPinned
			if pg.TaskHudPinned {
				pg.TaskHudOpen = true
			}
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnCollapse: func() {
			pg.mu.Lock()
			pg.TaskHudOpen = false
			pg.TaskHudPinned = false
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnJumpToPending: func() {
			pg.jumpChatFeedToLatest()
		},
		OnOpenIssue: func(item HudIssueItem) {
			if s != nil {
				s.OpenTarget(shell.RouteBoard, item.ID)
			}
		},
		OnOpenSubagent: func(convID string) {
			pg.loadChildTranscript(s, opts.SessionID, convID)
		},
		OnInspectSwarm: func(memberName string) {
			pg.mu.Lock()
			pg.SwarmOpen = true
			pg.SwarmSelectedMember = memberName
			pg.SwarmTab = "roster"
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnOpenFile: func(fp string) {
			if opts.Repo != nil {
				pg.openFileInPrimarySource(s, opts.Repo, fp)
			}
		},
		OnCompactContext: func() {
			pg.compactSession(s, opts.SessionID)
		},
	})
}

func buildComposerSnapshot(s *shell.Shell, pg *Page, opts ChatComposerOptions) chat.ComposerSnapshot {
	zh := s != nil && s.Locale == protocol.LocaleZh
	rtName := RuntimeDisplayName(opts.Runtimes, opts.ActiveRuntime)
	models, efforts := runtimeModelsFor(opts.Runtimes, opts.ActiveRuntime, opts.ActiveModel)

	var branch string
	if opts.Repo != nil {
		branch = opts.Repo.Branch
	}
	rankedMentions, gitStatusMap, branchAdded, branchRemoved := pg.cachedComposerMentions(opts)

	attachments := make([]chat.AttachmentView, 0, len(opts.PendingAttachName))
	for idx, name := range opts.PendingAttachName {
		attID := ""
		if idx < len(opts.PendingAttachIDs) {
			attID = opts.PendingAttachIDs[idx]
		}
		av := chat.AttachmentView{
			ID:         attID,
			Name:       name,
			IsDocument: chat.IsDocumentFilename(name),
		}
		if cached := pg.cachedAttachmentImage(attID); cached != nil {
			av.Mime = cached.Mime
			av.Size = cached.Size
			if cached.IsDoc {
				av.IsDocument = true
			}
			if cached.Source != nil {
				av.Image = cached.Source
				av.RawBytes = cached.Raw
			}
		}
		attachments = append(attachments, av)
	}

	pg.mu.Lock()
	hintOpen := pg.ux.ShortcutHintOpen
	compacted := opts.SessionID != "" && opts.SessionID == pg.ux.CompactedSessionID
	_, steerLabel, steerRT, steerRunning := pg.crewSteerSnapshotLocked(opts.SessionID)
	activeMachineID := pg.activeMachineIDLocked()
	pg.mu.Unlock()
	machines := machineOptionsForShell(s, zh)
	machineMenuOpen := pg.MachineMenuSig != nil && pg.MachineMenuSig.Peek()
	quoteText, quoteSource := getComposerQuote(pg, opts.SessionID)

	return chat.ComposerSnapshot{
		SessionID:          opts.SessionID,
		RuntimeDisplayName: rtName,
		ModelTriggerLabel:  chatModelDisplayLabel(opts.Runtimes, opts.ActiveModel, opts.ActiveRuntime),
		ActiveAgentID:      opts.ActiveAgentID,
		ActiveRuntime:      opts.ActiveRuntime,
		ActiveModel:        opts.ActiveModel,
		ActiveEffort:       modelEffort(opts.Runtimes, opts.ActiveRuntime, opts.ActiveModel, opts.ActiveEffort, efforts),
		ActiveMachineID:    activeMachineID,
		ActiveMachineLabel: activeMachineLabel(machines, activeMachineID, zh),
		ModelsLoading:      opts.ModelsLoading, ModelsFailed: opts.ModelsFailed,
		PermissionMode:        string(opts.PermissionMode),
		UserQuestionsOff:      opts.UserQuestionsOff,
		Agents:                buildAgentOptions(opts),
		Models:                models,
		Machines:              machines,
		EffortLevels:          efforts,
		SlashCommands:         slashCommandInputs(opts.SlashCommands),
		MentionFiles:          rankedMentions,
		MentionGitStatus:      gitStatusMap,
		HashRefs:              pg.cachedComposerHashRefs(opts.Issues, opts.Notes),
		Attachments:           attachments,
		PastedSnippets:        pg.activePastedSnippets(),
		QueuedPrompts:         opts.QueuedPrompts,
		Telemetry:             opts.Telemetry,
		LastTurnMs:            opts.LastTurnMs,
		TelemetryOpen:         opts.TelemetryOpen,
		QuotaOpen:             opts.QuotaOpen,
		Quota:                 buildRuntimeQuotaSummary(s, opts, zh),
		ModelMenuOpen:         opts.ModelMenuOpen,
		MachineMenuOpen:       machineMenuOpen,
		ModeMenuOpen:          opts.ModeMenuOpen,
		SwarmOpen:             opts.SwarmOpen,
		Swarm:                 toChatSwarmView(opts.Swarm),
		VoiceRecording:        opts.VoiceRecording,
		Working:               opts.Working,
		EscStopArmed:          pg.isEscStopArmed(),
		EditingSeq:            opts.EditingSeq,
		EditingPreview:        opts.EditingPreview,
		QuoteText:             quoteText,
		QuoteSource:           quoteSource,
		VerboseProcess:        opts.VerboseProcess,
		AutocompleteIdx:       opts.AutocompleteIdx,
		AutocompleteDismissed: opts.AutocompleteDismissed,
		Branch:                branch,
		BranchAdded:           branchAdded,
		BranchRemoved:         branchRemoved,
		SentCount:             pg.composerSentCount(opts),
		ShortcutHintOpen:      hintOpen,
		Compacted:             compacted,
		SteerMemberLabel:      steerLabel,
		SteerMemberRuntime:    steerRT,
		SteerMemberRunning:    steerRunning,
		Zh:                    zh,
	}
}

// ChatComposer renders the persistent multi-line composer card + footer by assembling `gui/components/chat.Composer`.
func ChatComposer(p design.Palette, s *shell.Shell, pg *Page) {
	readOpts := func() ChatComposerOptions {
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
		if s != nil && s.Store != nil && s.Store.Catalog != nil {
			if rev := s.Store.Catalog.RuntimesRev(); rev != nil {
				_ = rev.Get()
			}
		}
		if pg.domains != nil {
			if pg.domains.ComposerRev != nil {
				_ = pg.domains.ComposerRev.Get()
			}
			if pg.domains.FeedRev != nil {
				_ = pg.domains.FeedRev.Get()
			}
		}
		return pg.snapshotComposerOptions(s)
	}

	chat.PromptInput(p, chat.PromptInputProps{
		DraftSig:         pg.ChatDraft,
		FocusedSig:       pg.ComposerFocusedSig,
		ModelMenuSig:     pg.ModelMenuSig,
		MachineMenuSig:   pg.MachineMenuSig,
		ModeMenuSig:      pg.ModeMenuSig,
		TelemetryOpenSig: pg.TelemetryOpenSig,
		QuotaOpenSig:     pg.QuotaOpenSig,
		ModelSearchSig:   pg.ModelSearch,
		ReadSnapshot: func() chat.ComposerSnapshot {
			return buildComposerSnapshot(s, pg, readOpts())
		},
		PeekSnapshot: func() chat.ComposerSnapshot {
			return buildComposerSnapshot(s, pg, pg.snapshotComposerOptions(s))
		},
		OnClearQuote: func() {
			clearComposerQuote(pg)
			pg.bumpDomains(s, DomainComposer)
		},
		OnBindInput: func(el *myui.TextAreaElement) {
			pg.mu.Lock()
			pg.ux.ComposerInputRef = el
			pg.mu.Unlock()
		},
		OnFocusInput:   func() { pg.focusComposerInput() },
		IsInputFocused: func() bool { return pg.isComposerFocused() },
		OnFocusChange: func(in bool) {
			if pg.ComposerFocusedSig != nil {
				pg.ComposerFocusedSig.Set(in)
			}
		},
		OnDraftChange: func(draft string) {
			if draft != "" {
				pg.mu.Lock()
				pg.ux.CompactedSessionID = ""
				pg.mu.Unlock()
			}
			pg.recordActiveDraftChanged(s, draft)
		},
		OnPaste: func(pastedText string) bool {
			if files := platform.ClipboardReadPastedFiles(pastedText); len(files) > 0 {
				pg.HandleChatDroppedPaths(s, files)
				return true
			}
			if imgs := platform.ClipboardReadPastedImages(pastedText); len(imgs) > 0 {
				pg.HandlePastedClipboardImages(s, imgs)
				return true
			}
			return pg.handleSmartPaste(s, pastedText)
		},
		OnHistoryKey: func(inp *myui.TextAreaElement, ev myui.TextKey, draft string) bool {
			return pg.handleComposerHistoryKey(inp, ev, draft, pg.snapshotComposerOptions(s))
		},
		OnSubmit: func() {
			repo, sid := pg.activeSessionTarget()
			pg.submitComposerWithUX(s, repo, sid)
		},
		OnExecuteSlash: func(item SlashItem) {
			opts := pg.snapshotComposerOptions(s)
			pg.executeSlashItemWithUX(s, opts.Repo, opts.SessionID, item)
		},
		OnStepAutocomplete: func(delta, total int) {
			pg.mu.Lock()
			pg.AutocompleteIdx = (pg.AutocompleteIdx + delta + total) % total
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer)
		},
		OnResetAutocomplete: func() {
			pg.mu.Lock()
			pg.AutocompleteIdx = 0
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer)
		},
		OnDismissMenu: func(draft string) {
			pg.mu.Lock()
			pg.AutocompleteDismissed = draft
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer)
		},
		OnTriggerQueued: func(i int) {
			pg.dispatchActiveQueueEvent(s, TurnEvent{Kind: TurnEvTriggerQueued, QueueIndex: i})
		},
		OnEditQueued: func(i int) {
			pg.editQueuedPromptToDraft(s, i)
		},
		OnRemoveQueued: func(i int) {
			pg.dispatchActiveQueueEvent(s, TurnEvent{Kind: TurnEvRemoveQueued, QueueIndex: i})
		},
		OnCancelEditing: func() {
			pg.mu.Lock()
			pg.EditingSeq = 0
			pg.EditingPreview = ""
			pg.mu.Unlock()
			pg.ChatDraft.Set("")
			pg.bumpDomains(s, DomainComposer)
		},
		OnCancelSteer: func() {
			_, sid := pg.activeSessionTarget()
			pg.clearCrewSteerTarget(s, sid)
		},
		OnRemoveAttachment: func(idx int) {
			pg.removePendingAttachment(s, idx)
		},
		OnToggleSnippet: func(i int) {
			pg.mu.Lock()
			key := pg.activeSnippetKeyLocked()
			if list := pg.ux.PastedSnippets[key]; i >= 0 && i < len(list) {
				list[i].Expanded = !list[i].Expanded
				pg.ux.PastedSnippets[key] = list
			}
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer)
		},
		OnRemoveSnippet: func(i int) {
			pg.mu.Lock()
			key := pg.activeSnippetKeyLocked()
			if list := pg.ux.PastedSnippets[key]; i >= 0 && i < len(list) {
				pg.ux.PastedSnippets[key] = append(list[:i], list[i+1:]...)
			}
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer)
		},
		OnAttachFile: func() {
			opts := pg.snapshotComposerOptions(s)
			pg.attachCurrentFile(s, opts.Repo)
		},
		OnDropPaths: func(paths []string) {
			pg.HandleChatDroppedPaths(s, paths)
		},
		OnToggleModelMenu: func() {
			if pg.toggleComposerPopover(pg.ModelMenuSig) {
				if pg.ModelSearch != nil {
					pg.ModelSearch.Set("")
				}
				pg.refreshModelPicker(s, pg.snapshotComposerOptions(s).ActiveRuntime, false)
			}
			pg.bumpDomains(s, DomainComposer)
		},
		OnModelMenuWatch: func(_ bool) {
			pg.bumpDomains(s, DomainComposer)
		},
		OnToggleMachineMenu: func() { pg.toggleMachineMenu(s) },
		OnSelectMachine:     func(id string) { pg.selectChatMachine(s, id) },
		OnCopyText:          platform.ClipboardWrite,
		OnToggleModeMenu: func() {
			pg.toggleComposerPopover(pg.ModeMenuSig)
			pg.bumpDomains(s, DomainComposer)
		},
		OnModeMenuWatch: func(_ bool) {
			pg.bumpDomains(s, DomainComposer)
		},
		OnRefreshAgents: func() {
			pg.refreshModelPicker(s, pg.snapshotComposerOptions(s).ActiveRuntime, true)
		},
		OnSelectAgent: func(agentID, runtimeID string) {
			pg.selectChatAgent(s, agentID, runtimeID)
		},
		OnSelectModel: func(modelID string) {
			opts := pg.snapshotComposerOptions(s)
			pg.selectChatModel(s, opts.SessionID, modelID)
		},
		OnSelectEffort: func(effort string) {
			opts := pg.snapshotComposerOptions(s)
			pg.selectChatEffort(s, opts.SessionID, effort)
		},
		OnSelectPermMode: func(mode chat.SessionPermMode) {
			opts := pg.snapshotComposerOptions(s)
			pg.selectPermissionMode(s, opts.SessionID, toProtocolPermissionMode(mode))
		},
		OnToggleUserQuestions: func() {
			opts := pg.snapshotComposerOptions(s)
			pg.toggleUserQuestions(s, opts.SessionID)
		},
		OnClearDraft: func() {
			opts := pg.snapshotComposerOptions(s)
			pg.clearDraftWithUndo(s, opts.Repo)
		},
		OnToggleSwarm: func() {
			pg.mu.Lock()
			pg.SwarmOpen = !pg.SwarmOpen
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnToggleVoice: func() {
			pg.toggleVoiceDictate(s)
		},
		OnStop: func() {
			opts := pg.snapshotComposerOptions(s)
			if opts.SessionID != "" {
				pg.stopSession(s, opts.SessionID)
			}
		},
		OnToggleVerbose: func() {
			pg.mu.Lock()
			pg.VerboseProcess = !pg.VerboseProcess
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnToggleTelemetry: func() {
			pg.toggleComposerPopover(pg.TelemetryOpenSig)
			pg.bumpDomains(s, DomainComposer)
		},
		OnTelemetryMenuWatch: func(_ bool) {
			pg.bumpDomains(s, DomainComposer)
		},
		OnToggleQuota: func() {
			opening := pg.toggleComposerPopover(pg.QuotaOpenSig)
			pg.mu.Lock()
			needLoad := opening && len(pg.Runtimes) == 0
			pg.mu.Unlock()
			if needLoad {
				pg.scheduleRuntimesSync(s, true)
			}
			pg.bumpDomains(s, DomainComposer)
		},
		OnQuotaMenuWatch: func(_ bool) {
			pg.bumpDomains(s, DomainComposer)
		},
		OnRefreshQuota: func() {
			opts := pg.snapshotComposerOptions(s)
			pg.refreshActiveRuntimeQuota(s, opts.ActiveRuntime)
		},
		OnCompactContext: func() {
			opts := pg.snapshotComposerOptions(s)
			if pg.TelemetryOpenSig != nil {
				pg.TelemetryOpenSig.Set(false)
			}
			pg.compactSession(s, opts.SessionID)
		},
		OnToggleShortcutHint: func() {
			pg.mu.Lock()
			pg.ux.ShortcutHintOpen = !pg.ux.ShortcutHintOpen
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer)
		},
		OnClosePopovers: func() bool {
			closed := pg.closeAllComposerPopovers()
			if closed {
				pg.bumpDomains(s, DomainComposer)
			}
			return closed
		},
		OnEscapeStop: func() bool {
			return pg.handleComposerEscapeStop(s)
		},
		OnCyclePermMode: func() {
			pg.cyclePermissionModeUX(s)
		},
		OnCycleSession: func(delta int) {
			pg.cycleActiveRepoSession(s, delta)
		},
		OnNewSession: func() {
			pg.openNewSessionOptimistic(s, nil)
		},
		OnArchiveSession: func() {
			pg.archiveActiveSessionWithUndo(s)
		},
	})
}

func (pg *Page) composerPopoverSigs() []*myui.Signal[bool] {
	return []*myui.Signal[bool]{
		pg.ModelMenuSig,
		pg.MachineMenuSig,
		pg.ModeMenuSig,
		pg.TelemetryOpenSig,
		pg.QuotaOpenSig,
	}
}

func (pg *Page) toggleComposerPopover(target *myui.Signal[bool]) bool {
	opening := target != nil && !target.Peek()
	for _, sig := range pg.composerPopoverSigs() {
		if sig == nil {
			continue
		}
		if sig == target {
			sig.Set(opening)
		} else {
			sig.Set(false)
		}
	}
	return opening
}

func (pg *Page) closeAllComposerPopovers() bool {
	var closed bool
	for _, sig := range pg.composerPopoverSigs() {
		if sig != nil && sig.Peek() {
			sig.Set(false)
			closed = true
		}
	}
	pg.mu.Lock()
	if pg.TaskHudOpen {
		pg.TaskHudOpen = false
		closed = true
	}
	pg.mu.Unlock()
	return closed
}

func buildRuntimeQuotaSummary(s *shell.Shell, opts ChatComposerOptions, zh bool) chat.RuntimeQuotaSummary {
	rtID := strings.TrimSpace(opts.ActiveRuntime)
	summary := chat.RuntimeQuotaSummary{
		RuntimeID:    rtID,
		RuntimeLabel: RuntimeDisplayName(opts.Runtimes, rtID),
		PrimaryLeft:  -1,
	}
	if s != nil && s.Store != nil && s.Store.Catalog != nil && rtID != "" {
		summary.Refreshing = s.Store.Catalog.IsRuntimeRefreshing(rtID)
	}

	var matched *protocol.RuntimeInfo
	if s != nil && s.Store != nil && s.Store.Catalog != nil && rtID != "" {
		if rt, ok := s.Store.Catalog.RuntimeByID(rtID); ok {
			matched = &rt
		}
	}
	if matched == nil {
		for i := range opts.Runtimes {
			if sameRuntimeID(opts.Runtimes[i].Id, rtID) {
				cp := opts.Runtimes[i]
				matched = &cp
				break
			}
		}
	}
	if matched == nil {
		return summary
	}
	if lbl := strings.TrimSpace(matched.Preset.Label); lbl != "" {
		summary.RuntimeLabel = lbl
	}

	if matched.Usage != nil {
		summary.Status = string(matched.Usage.Status)
		switch matched.Usage.Status {
		case protocol.AccountUsageStatusOk:
			if matched.Usage.Ok != nil {
				if matched.Usage.Ok.Subscription != nil {
					summary.Plan = strings.TrimSpace(*matched.Usage.Ok.Subscription)
				}
				for _, w := range matched.Usage.Ok.Windows {
					used := max(0, min(100, int(math.Round(float64(w.UsedPercent.Get())))))
					left := 100 - used
					resets := ""
					if w.ResetsAt != nil && *w.ResetsAt > 0 {
						resets = formatQuotaResetTime(*w.ResetsAt, zh)
					}
					summary.Windows = append(summary.Windows, chat.QuotaWindowItem{
						Label:    w.Label,
						UsedPct:  used,
						LeftPct:  left,
						ResetsAt: resets,
					})
					if summary.PrimaryLeft < 0 || left < summary.PrimaryLeft {
						summary.PrimaryWindow = w.Label
						summary.PrimaryLeft = left
					}
				}
			}
		case protocol.AccountUsageStatusBalance:
			if matched.Usage.Balance != nil {
				var parts []string
				for _, b := range matched.Usage.Balance.Balances {
					parts = append(parts, formatQuotaBalance(b.Currency, float64(b.Amount.Get())))
				}
				summary.BalanceText = strings.Join(parts, " · ")
				if summary.Plan == "" {
					summary.Plan = strings.TrimSpace(matched.Usage.Balance.Provider)
				}
			}
		case protocol.AccountUsageStatusUnavailable:
			if matched.Usage.Unavailable != nil {
				summary.Reason = strings.TrimSpace(matched.Usage.Unavailable.Reason)
			}
		}
	}

	if summary.PrimaryLeft < 0 && matched.Quota != nil && matched.Quota.Left != nil {
		left := max(0, min(100, int(math.Round(float64(matched.Quota.Left.Get())))))
		summary.PrimaryLeft = left
		if len(summary.Windows) == 0 {
			lbl := "Quota"
			if zh {
				lbl = "配额"
			}
			summary.Windows = append(summary.Windows, chat.QuotaWindowItem{
				Label:   lbl,
				UsedPct: 100 - left,
				LeftPct: left,
			})
		}
	}
	return summary
}

func formatQuotaBalance(currency string, amount float64) string {
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "USD", "$":
		return fmt.Sprintf("$%.2f", amount)
	case "CNY", "RMB", "¥":
		return fmt.Sprintf("¥%.2f", amount)
	case "":
		return fmt.Sprintf("%.2f", amount)
	default:
		return fmt.Sprintf("%.2f %s", amount, strings.ToUpper(strings.TrimSpace(currency)))
	}
}

func formatQuotaResetTime(unixSec int64, zh bool) string {
	if unixSec > 1e12 {
		unixSec /= 1000
	}
	t := time.Unix(unixSec, 0)
	rem := time.Until(t)
	if rem <= 0 {
		if zh {
			return "即将重置"
		}
		return "resets soon"
	}
	if rem < time.Hour {
		mins := max(1, int(rem.Minutes()))
		if zh {
			return fmt.Sprintf("%d 分钟后重置", mins)
		}
		return fmt.Sprintf("resets in %dm", mins)
	}
	if rem < 48*time.Hour {
		hrs := int(rem.Hours())
		mins := int(rem.Minutes()) % 60
		if zh {
			if mins > 0 {
				return fmt.Sprintf("%d小时%d分后重置", hrs, mins)
			}
			return fmt.Sprintf("%d小时后重置", hrs)
		}
		if mins > 0 {
			return fmt.Sprintf("resets in %dh %dm", hrs, mins)
		}
		return fmt.Sprintf("resets in %dh", hrs)
	}
	days := int(rem.Hours() / 24)
	if zh {
		return fmt.Sprintf("%d天后重置", days)
	}
	return fmt.Sprintf("resets in %dd", days)
}

func syncAllComposerPopoverLayers(s *shell.Shell, pg *Page) {
	bind := func(id string, sig *myui.Signal[bool]) {
		open := sig != nil && sig.Peek()
		syncComposerPopoverLayer(s, id, open, func() {
			if sig != nil && sig.Peek() {
				sig.Set(false)
				pg.bumpDomains(s, DomainComposer)
			}
		})
	}
	bind("chat-model-popover", pg.ModelMenuSig)
	bind("chat-machine-popover", pg.MachineMenuSig)
	bind("chat-permission-popover", pg.ModeMenuSig)
	bind("chat-telemetry-popover", pg.TelemetryOpenSig)
	bind("chat-quota-popover", pg.QuotaOpenSig)
}

type composerMentionCacheKey struct {
	repoID      string
	repoPath    string
	branch      string
	treeRoots   int
	treeFirstID string
	treeLastID  string
	changesLen  int
	settledSeq  int64
	openTabsLen int
	agentsLen   int
}

type composerHashRefCacheKey struct {
	issuesLen    int
	firstIssueID string
	lastIssueID  string
	notesLen     int
	firstNoteID  string
	lastNoteID   string
}

type composerMemoCache struct {
	hasMentions   bool
	mentionKey    composerMentionCacheKey
	mentions      []MentionFileItem
	gitStatusMap  map[string]string
	hasHashRefs   bool
	hashKey       composerHashRefCacheKey
	hashRefs      []chat.HashRefItem
	branchAdded   int
	branchRemoved int
}

func makeComposerMentionKey(opts ChatComposerOptions) composerMentionCacheKey {
	k := composerMentionCacheKey{
		openTabsLen: len(opts.OpenFileTabs),
		agentsLen:   len(opts.Agents),
	}
	if opts.Repo != nil {
		k.repoID = opts.Repo.ID
		k.repoPath = opts.Repo.Path
		k.branch = opts.Repo.Branch
		k.treeRoots = len(opts.Repo.Tree)
		if len(opts.Repo.Tree) > 0 {
			k.treeFirstID = opts.Repo.Tree[0].ID
			k.treeLastID = opts.Repo.Tree[len(opts.Repo.Tree)-1].ID
		}
		k.changesLen = len(opts.Repo.Changes)
		k.settledSeq = opts.Repo.LastSettledEditSeq
	}
	return k
}

func makeComposerHashRefKey(issues []protocol.Issue, notes []protocol.Note) composerHashRefCacheKey {
	k := composerHashRefCacheKey{
		issuesLen: len(issues),
		notesLen:  len(notes),
	}
	if len(issues) > 0 {
		k.firstIssueID = string(issues[0].Id)
		k.lastIssueID = string(issues[len(issues)-1].Id)
	}
	if len(notes) > 0 {
		k.firstNoteID = notes[0].ID
		k.lastNoteID = notes[len(notes)-1].ID
	}
	return k
}

func (pg *Page) cachedComposerMentions(opts ChatComposerOptions) ([]MentionFileItem, map[string]string, int, int) {
	key := makeComposerMentionKey(opts)
	if pg != nil {
		pg.mu.Lock()
		if pg.composerCache.hasMentions && pg.composerCache.mentionKey == key {
			m := pg.composerCache.mentions
			gs := pg.composerCache.gitStatusMap
			add, rem := pg.composerCache.branchAdded, pg.composerCache.branchRemoved
			pg.mu.Unlock()
			return m, gs, add, rem
		}
		pg.mu.Unlock()
	}

	var treeFiles []MentionFileItem
	var changes []GitChange
	branchAdded, branchRemoved := 0, 0
	if opts.Repo != nil {
		treeFiles = chat.FlattenTreeFiles(opts.Repo.Tree)
		changes = opts.Repo.Changes
		for _, ch := range changes {
			branchAdded += ch.Added
			branchRemoved += ch.Removed
		}
	}
	rankedMentions, gitStatusMap := rankMentionFilesGitFirst(treeFiles, opts.OpenFileTabs, changes, opts.Agents)

	if pg != nil {
		pg.mu.Lock()
		pg.composerCache.hasMentions = true
		pg.composerCache.mentionKey = key
		pg.composerCache.mentions = rankedMentions
		pg.composerCache.gitStatusMap = gitStatusMap
		pg.composerCache.branchAdded = branchAdded
		pg.composerCache.branchRemoved = branchRemoved
		pg.mu.Unlock()
	}
	return rankedMentions, gitStatusMap, branchAdded, branchRemoved
}

func (pg *Page) cachedComposerHashRefs(issues []protocol.Issue, notes []protocol.Note) []chat.HashRefItem {
	key := makeComposerHashRefKey(issues, notes)
	if pg != nil {
		pg.mu.Lock()
		if pg.composerCache.hasHashRefs && pg.composerCache.hashKey == key {
			refs := pg.composerCache.hashRefs
			pg.mu.Unlock()
			return refs
		}
		pg.mu.Unlock()
	}
	refs := BuildHashRefItems(issues, notes)
	if pg != nil {
		pg.mu.Lock()
		pg.composerCache.hasHashRefs = true
		pg.composerCache.hashKey = key
		pg.composerCache.hashRefs = refs
		pg.mu.Unlock()
	}
	return refs
}

// mergeSessionEventsBySeq merges a delta slice (sorted ascending by Seq) into an existing
// ascending slice, updating matching Seq entries in place and appending newer Seq entries.
func mergeSessionEventsBySeq(existing, delta []protocol.SessionEvent) []protocol.SessionEvent {
	if len(delta) == 0 {
		return existing
	}
	if len(existing) == 0 {
		return delta
	}
	firstDeltaSeq := delta[0].Seq
	cut := len(existing)
	for cut > 0 && existing[cut-1].Seq >= firstDeltaSeq {
		cut--
	}
	out := make([]protocol.SessionEvent, 0, cut+len(delta))
	out = append(out, existing[:cut]...)
	// Merge overlapping tail [cut:] with delta preserving ascending Seq order (delta wins on tie).
	i, j := cut, 0
	for i < len(existing) && j < len(delta) {
		switch {
		case existing[i].Seq < delta[j].Seq:
			out = append(out, existing[i])
			i++
		case existing[i].Seq == delta[j].Seq:
			out = append(out, delta[j])
			i++
			j++
		default:
			out = append(out, delta[j])
			j++
		}
	}
	out = append(out, existing[i:]...)
	out = append(out, delta[j:]...)
	return out
}

type modelProbe struct {
	loading, failed bool
	synced          time.Time
}

// Quota and background probes can arrive late or omit model data.
// A reported empty list is authoritative. Never inherit across configurations.
func mergeRuntimeObservation(old, rt protocol.RuntimeInfo) protocol.RuntimeInfo {
	if old.CheckedAt > rt.CheckedAt {
		return old
	}
	if rt.Models == nil && rt.Installation.Status == protocol.InstallationStatusAvailable &&
		old.Settings.BinPath == rt.Settings.BinPath && maps.Equal(old.Settings.Env, rt.Settings.Env) &&
		(old.MachineId == rt.MachineId || old.MachineId != nil && rt.MachineId != nil && *old.MachineId == *rt.MachineId) {
		rt.Models = old.Models
	}
	return rt
}

// A list request can finish behind a single-runtime refresh. Keep the
// newest observation for each runtime without mutating a shared query slice.
func mergeRuntimeCatalog(prev, next []protocol.RuntimeInfo) []protocol.RuntimeInfo {
	out := append([]protocol.RuntimeInfo(nil), next...)
	for i, rt := range out {
		for _, old := range prev {
			if !sameRuntimeID(old.Id, rt.Id) {
				continue
			}
			out[i] = mergeRuntimeObservation(old, rt)
			break
		}
	}
	return out
}

func (pg *Page) startModelProbeLocked(id string, force bool) bool {
	if pg.modelProbes == nil {
		pg.modelProbes = make(map[string]modelProbe)
	}
	probe := pg.modelProbes[id]
	if probe.loading {
		return false
	}
	if !force && !probe.failed && time.Since(probe.synced) < time.Minute {
		for _, rt := range pg.Runtimes {
			if sameRuntimeID(rt.Id, id) && rt.Models != nil && len(*rt.Models) > 0 {
				return false
			}
		}
	}
	probe.loading = true
	probe.failed = false
	pg.modelProbes[id] = probe
	return true
}

func (pg *Page) refreshModelPicker(s *shell.Shell, id string, force bool) {
	if s == nil || s.Bridge == nil {
		return
	}
	if id == "" {
		pg.scheduleRuntimesSync(s, true)
		return
	}
	pg.mu.Lock()
	if !pg.startModelProbeLocked(id, force) {
		pg.mu.Unlock()
		return
	}
	pg.mu.Unlock()
	pg.bumpDomains(s, DomainComposer)
	s.RunBackground("projects-models-"+id, func(parent context.Context) {
		ctx, cancel := context.WithTimeout(parent, 35*time.Second)
		defer cancel()
		var info protocol.RuntimeInfo
		var list []protocol.RuntimeInfo
		var err error
		if s.Store != nil && s.Store.Catalog != nil {
			info, err = s.Store.Catalog.RefreshRuntime(ctx, id)
			list, _ = s.Store.Catalog.RefreshRuntimes(ctx)
		} else {
			info, err = shell.CallServer[protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeRefresh, protocol.RuntimeRefreshInput{Id: id})
			list, _ = shell.CallServer[[]protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeList, nil)
		}
		pg.mu.Lock()
		pg.finishModelProbeLocked(id, list, info, err == nil)
		pg.mu.Unlock()
		s.UpdateOnMain(func() { pg.bumpDomains(s, DomainComposer) })
	})
}

func (pg *Page) finishModelProbeLocked(id string, list []protocol.RuntimeInfo, info protocol.RuntimeInfo, ok bool) {
	if len(list) == 0 {
		list = pg.Runtimes
	}
	merged := mergeRuntimeCatalog(pg.Runtimes, list)
	idx := -1
	for i, rt := range merged {
		if sameRuntimeID(rt.Id, id) {
			idx = i
			break
		}
	}
	valid := ok && sameRuntimeID(info.Id, id) && info.Models != nil && len(*info.Models) > 0
	if valid {
		if idx < 0 {
			merged = append(merged, info)
		} else if info.CheckedAt >= merged[idx].CheckedAt {
			merged[idx] = info
		}
	}
	pg.Runtimes = merged
	pg.modelProbes[id] = modelProbe{synced: time.Now(), failed: !valid}
}
