package projects

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// ChatComposerOptions parameterizes ChatComposer, Model/Mode Popovers, and FloatingTaskHud.
type chatComposerOptions struct {
	SessionID                   string
	Repo                        *RepoEntry
	ActiveRuntime               string
	ActiveAgentID               string
	ActiveModel                 string
	ActiveEffort                string
	PickerAgentID               string
	PickerRuntime               string
	PermissionMode              protocol.SessionPermissionMode
	UserQuestionsOff            bool
	Runtimes                    []protocol.RuntimeInfo
	Agents                      []protocol.Agent
	SlashCommands               []SessionSlashCommand
	Issues                      []protocol.Issue
	Notes                       []protocol.Note
	PendingAttachIDs            []string
	PendingAttachName           []string
	Telemetry                   chat.TelemetrySummary
	LastTurnMs                  int64
	TelemetryOpen               bool
	QuotaOpen                   bool
	ModelMenuOpen               bool
	ModelsLoading, ModelsFailed bool
	RuntimeRefreshing           bool
	ModeMenuOpen                bool
	ComposerFocused             bool
	TaskHudOpen                 bool
	TaskHudPinned               bool
	SwarmOpen                   bool
	VoiceRecording              bool
	Working                     bool
	Todos                       *chat.TodoChecklist
	Subagents                   []chat.HudSubagentItem
	Swarm                       *SessionSwarmState
	HudIssues                   []chat.HudIssueItem
	EditedFiles                 []chat.HudEditedFileItem
	HudSummary                  chat.TaskHudSummary
	OpenFileTabs                []chat.MentionTabHint
	EditingSeq                  int64
	EditingPreview              string
	VerboseProcess              bool
	AutocompleteIdx             int
	AutocompleteDismissed       string
	QueuedPrompts               []chat.QueuedPrompt
}

// Only advertise models reported by this runtime. Two providers can share
// an ID but offer different names and reasoning capabilities.
func runtimeModelsFor(runtimes []protocol.RuntimeInfo, runtimeID, modelID string) ([]chat.ModelOption, []string) {
	for _, rt := range runtimes {
		if !sameRuntimeID(rt.Id, runtimeID) || rt.Models == nil {
			continue
		}
		if modelID == "" {
			modelID = defaultModelForRuntimeInfo(rt)
		}
		var opts []chat.ModelOption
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
			opts = append(opts, chat.ModelOption{ID: id, Label: label, Orchestrator: strings.Contains(strings.ToLower(id), "orch") || strings.Contains(strings.ToLower(label), "swarm")})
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
	return runtimeDisplayName(runtimes, runtimeID)
}

func chatPermissionModeDisplay(mode protocol.SessionPermissionMode) (icon, label, hint string) {
	return chat.PermissionModeDisplay(string(mode))
}

func buildAgentOptions(opts chatComposerOptions) []chat.AgentOption {
	var out []chat.AgentOption
	seen := make(map[string]bool)
	for _, a := range opts.Agents {
		if !a.Enabled || strings.EqualFold(a.Id, "orchestrator") {
			continue
		}
		name := strings.TrimSpace(a.Name)
		if name == "" {
			name = a.Id
		}
		seen[strings.ToLower(a.Id)] = true
		out = append(out, chat.AgentOption{ID: a.Id, Name: name, Runtime: a.Runtime})
	}
	if len(opts.Runtimes) > 0 {
		collect := func(filterAvailable bool) []chat.AgentOption {
			var primary, secondary, rest []chat.AgentOption
			for _, rt := range opts.Runtimes {
				if seen[strings.ToLower(rt.Id)] {
					continue
				}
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
				if isAntigravityRuntime(rt.Id) {
					name = "Antigravity (agy)"
					primary = append(primary, chat.AgentOption{ID: rt.Id, Name: name, Runtime: rt.Id})
					continue
				}
				if isPiRuntime(rt.Id) {
					name = "Pi"
					secondary = append(secondary, chat.AgentOption{ID: rt.Id, Name: name, Runtime: rt.Id})
					continue
				}
				rest = append(rest, chat.AgentOption{ID: rt.Id, Name: name, Runtime: rt.Id})
			}
			res := make([]chat.AgentOption, 0, len(primary)+len(secondary)+len(rest))
			res = append(res, primary...)
			res = append(res, secondary...)
			res = append(res, rest...)
			return res
		}
		if visible := collect(true); len(visible) > 0 {
			return append(out, visible...)
		}
		return append(out, collect(false)...)
	}
	return out
}

func (pg *Page) syncComposerMenuSignals(s *state.App) {
	syncAllComposerPopoverLayers(s, pg)
}

func syncComposerPopoverLayer(s *state.App, id string, open bool, onClose func()) {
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
func floatingTaskHud(p design.Palette, s *state.App, pg *Page, opts chatComposerOptions) {
	if !opts.HudSummary.HasContent {
		return
	}
	syncComposerPopoverLayer(s, "chat-task-hud-popover", opts.TaskHudOpen && !opts.TaskHudPinned, func() {
		pg.activeUI().TaskHudOpen = false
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
		ScrollState: pg.rightHubScrollState(s, "projects:task-hud:"+opts.SessionID),
		OnExpand: func() {
			pg.activeUI().TaskHudOpen = true
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnTogglePin: func() {
			ui := pg.activeUI()
			ui.TaskHudPinned = !ui.TaskHudPinned
			if ui.TaskHudPinned {
				ui.TaskHudOpen = true
			}
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnCollapse: func() {
			ui := pg.activeUI()
			ui.TaskHudOpen = false
			ui.TaskHudPinned = false
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnJumpToPending: func() {
			pg.jumpChatFeedToLatest()
		},
		OnOpenIssue: func(item chat.HudIssueItem) {
			if s != nil {
				s.OpenTarget(state.RouteBoard, item.ID)
			}
		},
		OnOpenSubagent: func(convID string) {
			pg.loadChildTranscriptRPC(s, opts.SessionID, convID)
		},
		OnInspectSwarm: func(memberName string) {
			ui := pg.activeUI()
			ui.SwarmOpen = true
			ui.SwarmSelectedMember = memberName
			ui.SwarmTab = "roster"
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnOpenFile: func(fp string) {
			if opts.Repo != nil {
				pg.openFileInPrimarySource(s, opts.Repo, fp)
			}
		},
		OnCompactContext: func() {
			pg.compactSessionRPC(s, opts.SessionID)
		},
	})
}

func buildComposerSnapshot(s *state.App, pg *Page, opts chatComposerOptions) chat.ComposerSnapshot {
	rtName := runtimeDisplayName(opts.Runtimes, opts.ActiveRuntime)
	_, activeEfforts := runtimeModelsFor(opts.Runtimes, opts.ActiveRuntime, opts.ActiveModel)
	pickerRuntime := opts.PickerRuntime
	if pickerRuntime == "" {
		pickerRuntime = opts.ActiveRuntime
	}
	activeAgent := cmp.Or(strings.TrimSpace(opts.ActiveAgentID), strings.TrimSpace(opts.ActiveRuntime))
	pickerAgent := cmp.Or(strings.TrimSpace(opts.PickerAgentID), strings.TrimSpace(pickerRuntime))
	pickerIsActive := sameRuntimeID(pickerRuntime, opts.ActiveRuntime) && strings.EqualFold(pickerAgent, activeAgent)
	pickerModel := ""
	if pickerIsActive {
		pickerModel = opts.ActiveModel
	}
	models, efforts := runtimeModelsFor(opts.Runtimes, pickerRuntime, pickerModel)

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

	hintOpen := pg.ux.ShortcutHintOpen
	compacted := opts.SessionID != "" && opts.SessionID == pg.ux.CompactedSessionID
	_, steerLabel, steerRT, steerRunning := pg.crewSteerSnapshotLocked(opts.SessionID)
	activeMachineID := pg.activeMachineIDLocked()
	machines := machineOptionsForShell(s)
	machineMenuOpen := pg.MachineMenuSig != nil && pg.MachineMenuSig.Peek()
	quoteText, quoteSource := getComposerQuote(pg, opts.SessionID)

	return chat.ComposerSnapshot{
		SessionID:          opts.SessionID,
		RuntimeDisplayName: rtName,
		ModelTriggerLabel:  chatModelDisplayLabel(opts.Runtimes, opts.ActiveModel, opts.ActiveRuntime),
		ActiveAgentID:      opts.ActiveAgentID,
		ActiveRuntime:      opts.ActiveRuntime,
		ActiveModel:        opts.ActiveModel,
		ActiveEffort:       modelEffort(opts.Runtimes, opts.ActiveRuntime, opts.ActiveModel, opts.ActiveEffort, activeEfforts),
		PickerAgentID:      pickerAgent,
		PickerRuntime:      pickerRuntime,
		PickerIsActive:     pickerIsActive,
		ActiveMachineID:    activeMachineID,
		ActiveMachineLabel: activeMachineLabel(machines, activeMachineID),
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
		Quota:                 buildRuntimeQuotaSummary(s, opts),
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
	}
}

// ChatComposer renders the persistent multi-line composer card + footer by assembling `gui/components/chat.Composer`.

// refreshPickedRuntimeMarket reloads the model list for the runtime the picker is browsing.
func (pg *Page) refreshPickedRuntimeMarket(s *state.App) {
	runtimeID := pg.ModelPickerRuntime
	if runtimeID == "" {
		runtimeID = pg.snapshotComposerOptions(s).ActiveRuntime
	}
	pg.refreshModelPicker(s, runtimeID, true)
}

// watchModelMenuToggle clears the browsed agent/runtime once the model popover closes.
func (pg *Page) watchModelMenuToggle(s *state.App, open bool) {
	if !open {
		pg.ModelPickerAgentID = ""
		pg.ModelPickerRuntime = ""
	}
	pg.bumpDomains(s, DomainComposer)
}

// selectPickedModelRPC commits the clicked model against the agent/runtime the picker is browsing.
func (pg *Page) selectPickedModelRPC(s *state.App, modelID string) {
	opts := pg.snapshotComposerOptions(s)
	agentID := pg.ModelPickerAgentID
	runtimeID := pg.ModelPickerRuntime
	if runtimeID == "" {
		runtimeID = opts.ActiveRuntime
	}
	pg.selectChatModelRPCWithAgent(s, opts.SessionID, agentID, runtimeID, modelID)
}

func chatComposerImpl(p design.Palette, s *state.App, pg *Page) {
	readOpts := func() chatComposerOptions {
		s.TrackSlices(protocol.SliceMaskSessions | protocol.SliceMaskBoard)
		if pg.domains != nil {
			state.TrackLocal(pg.domains.ComposerRev, pg.domains.FeedRev)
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
		DictationSig:     s.DictationSig,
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
			pg.ux.ComposerInputRef = el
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
				pg.ux.CompactedSessionID = ""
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
		OnExecuteSlash: func(item chat.SlashItem) {
			opts := pg.snapshotComposerOptions(s)
			pg.executeSlashItemWithUX(s, opts.Repo, opts.SessionID, item)
		},
		OnStepAutocomplete: func(delta, total int) {
			pg.AutocompleteIdx = (pg.AutocompleteIdx + delta + total) % total
			pg.bumpDomains(s, DomainComposer)
		},
		OnResetAutocomplete: func() {
			pg.AutocompleteIdx = 0
			pg.bumpDomains(s, DomainComposer)
		},
		OnDismissMenu: func(draft string) {
			pg.AutocompleteDismissed = draft
			pg.bumpDomains(s, DomainComposer)
		},
		OnTriggerQueued: func(i int) {
			repo := pg.activeRepoLocked()
			var sid string
			if repo != nil {
				if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
					sid = sw.SessionID()
				}
			}
			key := pg.sessionKeyForRepoSessionLocked(repo, sid)
			if key.IsEmpty() {
				key = pg.ActiveSessionUIKey
			}
			effs := pg.stepTurnLocked(key, turnEvent{Kind: turnEvTriggerQueued, QueueIndex: i})
			pg.runTurnEffects(s, repo, sid, key, effs, false)
		},
		OnRemoveQueued: func(i int) {
			repo := pg.activeRepoLocked()
			var sid string
			if repo != nil {
				if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
					sid = sw.SessionID()
				}
			}
			key := pg.sessionKeyForRepoSessionLocked(repo, sid)
			if key.IsEmpty() {
				key = pg.ActiveSessionUIKey
			}
			effs := pg.stepTurnLocked(key, turnEvent{Kind: turnEvRemoveQueued, QueueIndex: i})
			pg.runTurnEffects(s, repo, sid, key, effs, false)
		},
		OnCancelEditing: func() {
			ui := pg.activeUI()
			ui.EditingSeq = 0
			ui.EditingPreview = ""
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
			key := pg.activeSnippetKeyLocked()
			if list := pg.ux.PastedSnippets[key]; i >= 0 && i < len(list) {
				list[i].Expanded = !list[i].Expanded
				pg.ux.PastedSnippets[key] = list
			}
			pg.bumpDomains(s, DomainComposer)
		},
		OnRemoveSnippet: func(i int) {
			key := pg.activeSnippetKeyLocked()
			if list := pg.ux.PastedSnippets[key]; i >= 0 && i < len(list) {
				pg.ux.PastedSnippets[key] = append(list[:i], list[i+1:]...)
			}
			pg.bumpDomains(s, DomainComposer)
		},
		OnAttachFile: func() {
			opts := pg.snapshotComposerOptions(s)
			pg.attachCurrentFileRPC(s, opts.Repo)
		},
		OnDropPaths: func(paths []string) {
			pg.HandleChatDroppedPaths(s, paths)
		},
		OnToggleModelMenu: func() {
			opening := pg.ModelMenuSig != nil && !pg.ModelMenuSig.Peek()
			if pg.ModelMenuSig != nil {
				pg.ModelMenuSig.Set(opening)
			}
			if pg.ModeMenuSig != nil {
				pg.ModeMenuSig.Set(false)
			}
			if pg.TelemetryOpenSig != nil {
				pg.TelemetryOpenSig.Set(false)
			}
			if pg.QuotaOpenSig != nil {
				pg.QuotaOpenSig.Set(false)
			}
			if opening {
				if pg.ModelSearch != nil {
					pg.ModelSearch.Set("")
				}
				snap := pg.snapshotComposerOptions(s)
				pg.ModelPickerRuntime = snap.ActiveRuntime
				pg.ModelPickerAgentID = cmp.Or(strings.TrimSpace(snap.ActiveAgentID), strings.TrimSpace(snap.ActiveRuntime))
				pg.refreshModelPicker(s, snap.ActiveRuntime, false)
			} else {
				pg.ModelPickerAgentID = ""
				pg.ModelPickerRuntime = ""
			}
			pg.bumpDomains(s, DomainComposer)
		},
		OnModelMenuWatch: func(open bool) {
			pg.watchModelMenuToggle(s, open)
		},
		OnToggleMachineMenu: func() { pg.toggleMachineMenu(s) },
		OnSelectMachine:     func(id string) { pg.selectChatMachine(s, id) },
		OnToggleModeMenu: func() {
			opening := pg.ModeMenuSig != nil && !pg.ModeMenuSig.Peek()
			if pg.ModeMenuSig != nil {
				pg.ModeMenuSig.Set(opening)
			}
			if pg.ModelMenuSig != nil {
				pg.ModelMenuSig.Set(false)
			}
			if pg.TelemetryOpenSig != nil {
				pg.TelemetryOpenSig.Set(false)
			}
			if pg.QuotaOpenSig != nil {
				pg.QuotaOpenSig.Set(false)
			}
			pg.bumpDomains(s, DomainComposer)
		},
		OnModeMenuWatch: func(_ bool) {
			pg.bumpDomains(s, DomainComposer)
		},
		OnRefreshAgents: func() {
			pg.refreshPickedRuntimeMarket(s)
		},
		OnBrowseAgent: func(agentID, runtimeID string) {
			pg.browseModelPickerAgent(s, agentID, runtimeID)
		},
		OnSelectModel: func(modelID string) {
			pg.selectPickedModelRPC(s, modelID)
		},
		OnSelectEffort: func(effort string) {
			opts := pg.snapshotComposerOptions(s)
			pg.selectChatEffortRPC(s, opts.SessionID, effort)
		},
		OnSelectPermMode: func(mode chat.SessionPermMode) {
			opts := pg.snapshotComposerOptions(s)
			pg.selectPermissionModeRPC(s, opts.SessionID, toProtocolPermissionMode(mode))
		},
		OnToggleUserQuestions: func() {
			opts := pg.snapshotComposerOptions(s)
			pg.toggleUserQuestionsRPC(s, opts.SessionID)
		},
		OnClearDraft: func() {
			opts := pg.snapshotComposerOptions(s)
			pg.clearDraftWithUndo(s, opts.Repo)
		},
		OnToggleSwarm: func() {
			ui := pg.activeUI()
			ui.SwarmOpen = !ui.SwarmOpen
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnToggleVoice: func() {
			pg.toggleVoiceDictate(s)
		},
		OnCancelVoice: func() {
			pg.cancelVoiceDictate(s)
		},
		OnStop: func() {
			opts := pg.snapshotComposerOptions(s)
			if opts.SessionID != "" {
				pg.stopSessionRPC(s, opts.SessionID)
			}
		},
		OnToggleVerbose: func() {
			pg.VerboseProcess = !pg.VerboseProcess
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		},
		OnToggleTelemetry: func() {
			if pg.ModelMenuSig != nil {
				pg.ModelMenuSig.Set(false)
			}
			if pg.ModeMenuSig != nil {
				pg.ModeMenuSig.Set(false)
			}
			if pg.QuotaOpenSig != nil {
				pg.QuotaOpenSig.Set(false)
			}
			if pg.TelemetryOpenSig != nil {
				pg.TelemetryOpenSig.Set(!pg.TelemetryOpenSig.Peek())
			}
			pg.bumpDomains(s, DomainComposer)
		},
		OnTelemetryMenuWatch: func(_ bool) {
			pg.bumpDomains(s, DomainComposer)
		},
		OnToggleQuota: func() {
			if pg.ModelMenuSig != nil {
				pg.ModelMenuSig.Set(false)
			}
			if pg.ModeMenuSig != nil {
				pg.ModeMenuSig.Set(false)
			}
			if pg.TelemetryOpenSig != nil {
				pg.TelemetryOpenSig.Set(false)
			}
			opening := pg.QuotaOpenSig != nil && !pg.QuotaOpenSig.Peek()
			if pg.QuotaOpenSig != nil {
				pg.QuotaOpenSig.Set(opening)
			}
			needLoad := opening && len(pg.Runtimes) == 0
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
			pg.refreshActiveRuntimeQuotaRPC(s, opts.ActiveRuntime)
		},
		OnCompactContext: func() {
			opts := pg.snapshotComposerOptions(s)
			if pg.TelemetryOpenSig != nil {
				pg.TelemetryOpenSig.Set(false)
			}
			pg.compactSessionRPC(s, opts.SessionID)
		},
		OnToggleShortcutHint: func() {
			pg.ux.ShortcutHintOpen = !pg.ux.ShortcutHintOpen
			pg.bumpDomains(s, DomainComposer)
		},
		OnClosePopovers: func() bool {
			modelWas := pg.ModelMenuSig != nil && pg.ModelMenuSig.Peek()
			machineWas := pg.MachineMenuSig != nil && pg.MachineMenuSig.Peek()
			modeWas := pg.ModeMenuSig != nil && pg.ModeMenuSig.Peek()
			if modelWas {
				pg.ModelMenuSig.Set(false)
			}
			if machineWas {
				pg.MachineMenuSig.Set(false)
			}
			if modeWas {
				pg.ModeMenuSig.Set(false)
			}
			telWas := pg.TelemetryOpenSig != nil && pg.TelemetryOpenSig.Peek()
			if telWas {
				pg.TelemetryOpenSig.Set(false)
			}
			quotaWas := pg.QuotaOpenSig != nil && pg.QuotaOpenSig.Peek()
			if quotaWas {
				pg.QuotaOpenSig.Set(false)
			}
			ui := pg.activeUI()
			closed := modelWas || machineWas || modeWas || telWas || quotaWas || ui.TaskHudOpen
			ui.TaskHudOpen = false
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
