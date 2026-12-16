package projects

import (
	"encoding/json"
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// ChatComposerOptions parameterizes ChatComposer, Model/Mode Popovers, and FloatingTaskHud.
type ChatComposerOptions struct {
	SessionID             string
	Repo                  *RepoEntry
	ActiveRuntime         string
	ActiveAgentID         string
	ActiveModel           string
	ActiveEffort          string
	PermissionMode        protocol.SessionPermissionMode
	UserQuestionsOff      bool
	Runtimes              []protocol.RuntimeInfo
	Agents                []protocol.Agent
	SlashCommands         []SessionSlashCommand
	Issues                []protocol.Issue
	Notes                 []protocol.Note
	PendingAttachIDs      []string
	PendingAttachName     []string
	Telemetry             ChatTelemetrySummary
	LastTurnMs            int64
	TelemetryOpen         bool
	QuotaOpen             bool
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
	Swarm                 *SessionSwarmState
	HudIssues             []HudIssueItem
	EditedFiles           []HudEditedFileItem
	HudSummary            TaskHudSummary
	OpenFileTabs          []MentionTabHint
	EditingSeq            int64
	EditingPreview        string
	VerboseProcess        bool
	AutocompleteIdx       int
	AutocompleteDismissed string
	QueuedPrompts         []chat.QueuedPrompt
}

type chatModelOption = chat.ModelOption

var defaultChatModels = []chatModelOption{
	{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6"},
	{ID: "claude-opus-4-6", Label: "Claude Opus 4.6"},
	{ID: "gpt-6.3-astra", Label: "GPT-6.3 Astra"},
	{ID: "gemini-3-pro", Label: "Gemini 3 Pro"},
	{ID: "claude-opus-4-6-orch", Label: "Claude Opus 4.6 · Swarm", Orchestrator: true},
}

func runtimeModelsFor(runtimes []protocol.RuntimeInfo, runtimeID string) ([]chatModelOption, []string) {
	for _, rt := range runtimes {
		if sameRuntimeID(rt.Id, runtimeID) {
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
	if IsPiRuntime(runtimeID) {
		return []chatModelOption{
			{ID: "anthropic/claude-sonnet-4-6", Label: "Claude Sonnet 4.6"},
			{ID: "anthropic/claude-opus-4-6", Label: "Claude Opus 4.6"},
			{ID: "openai/gpt-6.3-astra", Label: "GPT-6.3 Astra"},
		}, []string{"off", "low", "medium", "high", "xhigh"}
	}
	if IsCodexRuntime(runtimeID) {
		return []chatModelOption{
			{ID: "gpt-6.3-astra", Label: "GPT-6.3 Astra"},
			{ID: "gpt-6.2-sol", Label: "GPT-6.2 Sol"},
			{ID: "gpt-6.2-astra", Label: "GPT-6.2 Astra"},
			{ID: "gpt-6.1-terra", Label: "GPT-6.1 Terra"},
		}, []string{"low", "medium", "high", "xhigh"}
	}
	if IsDSHRuntime(runtimeID) {
		return []chatModelOption{
			{ID: `["deepseek-official","deepseek-v4-flash"]`, Label: "deepseek-v4-flash"},
			{ID: `["deepseek-official","deepseek-v4-pro"]`, Label: "DeepSeek-V4-Pro"},
		}, []string{"off", "low", "high", "max"}
	}
	if strings.EqualFold(strings.TrimSpace(runtimeID), "claude") {
		return []chatModelOption{
			{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6"},
			{ID: "claude-opus-4-6", Label: "Claude Opus 4.6"},
			{ID: "claude-haiku-4-5", Label: "Claude Haiku 4.5"},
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
	opts, _ := runtimeModelsFor(runtimes, runtimeName)
	for _, m := range opts {
		if m.ID == modelID && strings.TrimSpace(m.Label) != "" {
			return m.Label
		}
	}
	for _, m := range defaultChatModels {
		if m.ID == modelID {
			return m.Label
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
	return RuntimeDisplayName(runtimes, runtimeName)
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
	return []chat.AgentOption{
		{ID: "antigravity", Name: "Antigravity (agy)", Runtime: "antigravity"},
		{ID: "pi", Name: "Pi", Runtime: "pi"},
		{ID: "claude", Name: "Claude Code", Runtime: "claude"},
		{ID: "codex", Name: "Codex", Runtime: "codex"},
		{ID: "dsh", Name: "DeepSeek Harness", Runtime: "dsh"},
		{ID: "opencode", Name: "OpenCode", Runtime: "opencode"},
	}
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
			pg.loadChildTranscriptRPC(s, opts.SessionID, convID)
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
			pg.compactSessionRPC(s, opts.SessionID)
		},
	})
}

func buildComposerSnapshot(s *shell.Shell, pg *Page, opts ChatComposerOptions) chat.ComposerSnapshot {
	zh := s != nil && s.Locale == protocol.LocaleZh
	rtName := RuntimeDisplayName(opts.Runtimes, opts.ActiveRuntime)
	models, efforts := runtimeModelsFor(opts.Runtimes, opts.ActiveRuntime)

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
	pg.mu.Unlock()
	quoteText, quoteSource := getComposerQuote(pg, opts.SessionID)

	return chat.ComposerSnapshot{
		SessionID:             opts.SessionID,
		RuntimeDisplayName:    rtName,
		ModelTriggerLabel:     chatModelDisplayLabel(opts.Runtimes, opts.ActiveModel, rtName),
		ActiveAgentID:         opts.ActiveAgentID,
		ActiveRuntime:         opts.ActiveRuntime,
		ActiveModel:           opts.ActiveModel,
		ActiveEffort:          opts.ActiveEffort,
		PermissionMode:        string(opts.PermissionMode),
		UserQuestionsOff:      opts.UserQuestionsOff,
		Agents:                buildAgentOptions(opts),
		Models:                models,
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
			imgs := platform.ClipboardReadPastedImages(pastedText)
			if len(imgs) > 0 {
				for _, img := range imgs {
					pg.attachBytesRPC(s, img.Name, img.Mime, img.Data)
				}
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
			pg.mu.Lock()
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
			effs := pg.stepTurnLocked(key, TurnEvent{Kind: TurnEvTriggerQueued, QueueIndex: i})
			pg.mu.Unlock()
			pg.runTurnEffects(s, repo, sid, key, effs, false)
		},
		OnRemoveQueued: func(i int) {
			pg.mu.Lock()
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
			effs := pg.stepTurnLocked(key, TurnEvent{Kind: TurnEvRemoveQueued, QueueIndex: i})
			pg.mu.Unlock()
			pg.runTurnEffects(s, repo, sid, key, effs, false)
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
			pg.mu.Lock()
			needInitialLoad := opening && len(pg.Runtimes) == 0
			pg.mu.Unlock()
			if needInitialLoad {
				pg.scheduleRuntimesSync(s, true)
			}
			pg.bumpDomains(s, DomainComposer)
		},
		OnModelMenuWatch: func(_ bool) {
			pg.bumpDomains(s, DomainComposer)
		},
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
			pg.refreshRuntimesRPC(s)
		},
		OnSelectAgent: func(agentID, runtimeID string) {
			pg.selectChatAgent(s, agentID, runtimeID)
		},
		OnSelectModel: func(modelID string) {
			opts := pg.snapshotComposerOptions(s)
			pg.selectChatModelRPC(s, opts.SessionID, modelID)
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
				pg.stopSessionRPC(s, opts.SessionID)
			}
		},
		OnToggleVerbose: func() {
			pg.mu.Lock()
			pg.VerboseProcess = !pg.VerboseProcess
			pg.mu.Unlock()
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
			pg.mu.Lock()
			pg.ux.ShortcutHintOpen = !pg.ux.ShortcutHintOpen
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainComposer)
		},
		OnClosePopovers: func() bool {
			modelWas := pg.ModelMenuSig != nil && pg.ModelMenuSig.Peek()
			modeWas := pg.ModeMenuSig != nil && pg.ModeMenuSig.Peek()
			if modelWas {
				pg.ModelMenuSig.Set(false)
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
			pg.mu.Lock()
			closed := modelWas || modeWas || telWas || quotaWas || pg.TaskHudOpen
			pg.TaskHudOpen = false
			pg.mu.Unlock()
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
