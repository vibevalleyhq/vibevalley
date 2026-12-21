package projects

import (
	"maps"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type projectSessionPaneSnapshot struct {
	Notice          string
	SwarmOpen       bool
	ActiveSessionID string
	Swarm           *SessionSwarmState
	Crew            *protocol.SessionCrewSnapshot
	FeedOpts        ChatFeedOptions
	ComposerOpts    ChatComposerOptions
}

func (pg *Page) snapshotSessionPane(s *state.App) projectSessionPaneSnapshot {
	pg.drainPendingPolledEvents(s)
	curFeedRev := uint64(0)
	curComposerRev := uint64(0)
	if pg.domains != nil {
		if pg.domains.FeedRev != nil {
			curFeedRev = pg.domains.FeedRev.Peek()
		}
		if pg.domains.ComposerRev != nil {
			curComposerRev = pg.domains.ComposerRev.Peek()
		}
	}
	sessionsSeq := sessionsSliceOf(s).Seq
	boardSeq := boardSliceOf(s).Seq
	repo := pg.activeRepoLocked()
	var activeSessionID string
	var tabRuntime string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			activeSessionID = sw.SessionID()
			tabRuntime = sw.Runtime
		}
	}
	paneKey := pg.sessionKeyForRepoSessionLocked(repo, activeSessionID)
	var restoredDraft, restoredFile string
	shouldApplyRestored := false
	if !paneKey.IsEmpty() && pg.ActiveSessionUIKey != paneKey {
		if pg.ActiveSessionUIKey.IsEmpty() && pg.SessionUI[paneKey] == nil {
			pg.ActiveSessionUIKey = paneKey
			curDraft := ""
			if pg.ChatDraft != nil {
				curDraft = pg.ChatDraft.Peek()
			}
			pg.saveActiveSessionUILocked(curDraft)
		} else {
			if !pg.ActiveSessionUIKey.IsEmpty() && pg.ChatDraft != nil {
				pg.saveActiveSessionUILocked(pg.ChatDraft.Peek())
			}
			restoredDraft, restoredFile = pg.restoreSessionUILocked(paneKey, tabRuntime)
			shouldApplyRestored = true
		}
	}
	if shouldApplyRestored {
		if s != nil && s.IsLiveUI() {
			d, f := restoredDraft, restoredFile
			pg.restoreOnUI(s, paneKey, func() {
				pg.applyRestoredSessionSignals(d, f)
			})
		} else {
			pg.applyRestoredSessionSignals(restoredDraft, restoredFile)
		}
	}
	if pg.cachedPaneHas && pg.cachedPaneFeedRev == curFeedRev && pg.cachedPaneComposerRev == curComposerRev && pg.cachedSessionsSeq == sessionsSeq && pg.cachedBoardSeq == boardSeq && pg.cachedPaneSessionID == activeSessionID && pg.cachedPaneKey == paneKey {
		cached := pg.cachedPaneSnap
		return cached
	}

	var ui *SessionUIState
	useAltUI := !paneKey.IsEmpty() && !pg.ActiveSessionUIKey.IsEmpty() && paneKey != pg.ActiveSessionUIKey
	if useAltUI {
		ui = pg.SessionUI[paneKey]
	}
	activeRuntime := tabRuntime
	uiRuntime := pg.ActiveRuntime
	uiUserPicked := pg.UserPickedRuntime
	activeAgentID := pg.ActiveAgentID
	activeModel := pg.ActiveModel
	activeEffort := pg.ActiveEffort
	permMode := pg.ActivePermissionMode
	userQuestionsOff := pg.DisableUserQuestions
	pendingAttIDs := append([]string(nil), pg.PendingAttachments...)
	pendingAttNames := append([]string(nil), pg.PendingAttachNames...)
	expanded := cloneBoolMap(pg.ChatExpandedKeys)
	activeChildID := pg.ActiveChildConvID
	editingSeq := pg.EditingSeq
	editingPreview := pg.EditingPreview
	queueKey := paneKey
	if queueKey.IsEmpty() {
		queueKey = pg.ActiveSessionUIKey
	}
	queuedPrompts := pg.queuedPromptsForKeyLocked(queueKey)
	copiedKeys := cloneBoolMap(pg.CopiedKeys)
	openFileHints := make([]chat.MentionTabHint, 0, len(pg.OpenFiles))
	if useAltUI {
		if ui != nil {
			uiRuntime = ui.ActiveRuntime
			uiUserPicked = ui.UserPickedRuntime
			activeAgentID = ui.ActiveAgentID
			activeModel = ui.ActiveModel
			activeEffort = ui.ActiveEffort
			permMode = ui.ActivePermissionMode
			userQuestionsOff = ui.DisableUserQuestions
			pendingAttIDs = append([]string(nil), ui.PendingAttachments...)
			pendingAttNames = append([]string(nil), ui.PendingAttachNames...)
			expanded = cloneBoolMap(ui.ChatExpandedKeys)
			activeChildID = ui.ActiveChildConvID
			editingSeq = ui.EditingSeq
			editingPreview = ui.EditingPreview
			copiedKeys = cloneBoolMap(ui.CopiedKeys)
			openFileHints = make([]chat.MentionTabHint, 0, len(ui.OpenFiles))
			for _, f := range ui.OpenFiles {
				openFileHints = append(openFileHints, chat.MentionTabHint{
					Title:  f.Path,
					Active: f.Path == ui.ActiveOpenFile,
					Kind:   "file",
				})
			}
		} else {
			def := pg.defaultSessionUILocked(tabRuntime)
			uiRuntime = def.ActiveRuntime
			uiUserPicked = false
			activeAgentID = ""
			activeModel = def.ActiveModel
			activeEffort = def.ActiveEffort
			permMode = def.ActivePermissionMode
			pendingAttIDs = nil
			pendingAttNames = nil
			expanded = map[string]bool{}
			activeChildID = ""
			editingSeq = 0
			editingPreview = ""
			queuedPrompts = nil
			copiedKeys = map[string]bool{}
		}
	} else {
		for _, f := range pg.OpenFiles {
			openFileHints = append(openFileHints, chat.MentionTabHint{
				Title:  f.Path,
				Active: f.Path == pg.ActiveOpenFile,
				Kind:   "file",
			})
		}
	}
	if activeRuntime == "" {
		if uiUserPicked && uiRuntime != "" {
			activeRuntime = uiRuntime
		} else {
			activeRuntime, _ = PickPreferredRuntime(pg.Runtimes, uiRuntime, uiUserPicked)
		}
	} else if uiUserPicked && uiRuntime != "" && !useAltUI {
		activeRuntime = uiRuntime
	}
	events := append([]protocol.SessionEvent(nil), pg.SessionEvents[activeSessionID]...)
	notice := pg.SessionStatusNotice
	runtimes := append([]protocol.RuntimeInfo(nil), pg.Runtimes...)
	probe := pg.modelProbes[activeRuntime]
	agents := append([]protocol.Agent(nil), pg.Agents...)
	slashCmds := append([]SessionSlashCommand(nil), pg.SlashCommands...)
	issues := append([]protocol.Issue(nil), pg.RepoIssues...)
	if len(issues) == 0 && s != nil {
		issues = append(issues, boardSliceOf(s).Issues...)
	}
	notes := append([]protocol.Note(nil), pg.RepoNotes...)
	resolved := make(map[string]bool, len(pg.ResolvedRequests))
	maps.Copy(resolved, pg.ResolvedRequests)
	childSteps := append([]protocol.SessionChildStep(nil), pg.SessionChildSteps[activeChildID]...)
	swarm := pg.SessionSwarms[activeSessionID]
	crew := cloneSessionCrewSnapshot(pg.SessionCrews[activeSessionID])
	swarmOpen := pg.SwarmOpen
	telemetryOpen := pg.TelemetryOpenSig != nil && pg.TelemetryOpenSig.Peek()
	quotaOpen := pg.QuotaOpenSig != nil && pg.QuotaOpenSig.Peek()
	modelMenuOpen := pg.ModelMenuSig != nil && pg.ModelMenuSig.Peek()
	modeMenuOpen := pg.ModeMenuSig != nil && pg.ModeMenuSig.Peek()
	composerFocused := pg.ComposerFocusedSig != nil && pg.ComposerFocusedSig.Peek()
	taskHudOpen := pg.TaskHudOpen
	taskHudPinned := pg.TaskHudPinned
	followTail := pg.ChatFollowTail
	voiceRec := pg.VoiceRecording
	verboseProcess := pg.VerboseProcess
	autocompleteIdx := pg.AutocompleteIdx
	autocompleteDismissed := pg.AutocompleteDismissed
	hasMore := pg.SessionHasMore[activeSessionID]
	loadingEarlier := pg.SessionLoadingEarlier[activeSessionID]
	eventsReady := pg.SessionEventsStatus[activeSessionID].Loaded || len(events) > 0

	liveWorking := pg.syncLiveSessionStreaming(s, activeSessionID)
	if !eventsReady && activeSessionID != "" {
		if pg.SessionEventsStatus[activeSessionID].Loaded || len(pg.SessionEvents[activeSessionID]) > 0 {
			events = append([]protocol.SessionEvent(nil), pg.SessionEvents[activeSessionID]...)
			hasMore = pg.SessionHasMore[activeSessionID]
			eventsReady = true
		}
	}
	eventsPhase := state.AsyncIdle
	if eventsReady {
		eventsPhase = state.AsyncReady
	} else if pg.SessionEventsStatus[activeSessionID].Busy() {
		eventsPhase = state.AsyncLoading
	}
	derived := pg.sessionDerivedForEvents(activeSessionID, events)
	mergedEvents := derived.mergedEvents
	deniedSeqs := derived.deniedSeqs
	turnDurations := derived.turnDurations
	lastTurnMs := derived.lastTurnMs
	telemetry := derived.telemetry

	resolved = CollectResolvedRequestIDs(mergedEvents, resolved)
	pendingPrompts, _ := CollectPendingPrompts(mergedEvents, resolved)
	pendingPromptCount := len(pendingPrompts)
	eventWorking := derived.eventWorking
	// Sync L1 server facts into single-source TurnMachine and read canonical L2 TurnPhase.
	syncKey := queueKey
	if activeSessionID != "" {
		syncKey = SessionKey(activeSessionID)
	}
	_ = pg.stepTurnLocked(syncKey, TurnEvent{
		Kind:        TurnEvSyncServerFacts,
		EventWork:   eventWorking,
		LiveActive:  liveWorking,
		HasEvents:   len(mergedEvents) > 0 || pg.turnFactsLocked(syncKey).HasEvents,
		GatePending: pendingPromptCount > 0,
	})
	turnState := pg.turnStateForKeyLocked(syncKey)
	if !syncKey.IsEmpty() && syncKey != queueKey {
		queuedPrompts = pg.queuedPromptsForKeyLocked(syncKey)
	}
	working := turnState.Phase.IsBusy()

	todos := derived.todos
	subagents := mergeCrewIntoHudSubagents(ExtractHudSubagents(mergedEvents, working), crew)
	editedFiles := derived.editedFiles
	mentionedIssues := ExtractMentionedIssueNumbers(mergedEvents, pg.ChatDraft.Peek(), 4)
	hudIssues := ResolveHudIssues(issues, activeSessionID, mentionedIssues, 4)
	hudSummary := SummarizeTaskHud(todos, subagents, swarm, hudIssues, editedFiles, pendingPromptCount, working)

	composerOpts := ChatComposerOptions{
		SessionID:        activeSessionID,
		Repo:             repo,
		ActiveRuntime:    activeRuntime,
		ActiveAgentID:    activeAgentID,
		ActiveModel:      activeModel,
		ActiveEffort:     activeEffort,
		PermissionMode:   permMode,
		UserQuestionsOff: userQuestionsOff,
		Runtimes:         runtimes, ModelsLoading: probe.loading, ModelsFailed: probe.failed,
		RuntimeRefreshing:     pg.isRuntimeRefreshing(activeRuntime),
		Agents:                agents,
		SlashCommands:         slashCmds,
		Issues:                issues,
		Notes:                 notes,
		PendingAttachIDs:      pendingAttIDs,
		PendingAttachName:     pendingAttNames,
		Telemetry:             telemetry,
		LastTurnMs:            lastTurnMs,
		TelemetryOpen:         telemetryOpen,
		QuotaOpen:             quotaOpen,
		ModelMenuOpen:         modelMenuOpen,
		ModeMenuOpen:          modeMenuOpen,
		ComposerFocused:       composerFocused,
		TaskHudOpen:           taskHudOpen,
		TaskHudPinned:         taskHudPinned,
		SwarmOpen:             swarmOpen,
		VoiceRecording:        voiceRec,
		Working:               working,
		Todos:                 todos,
		Subagents:             subagents,
		Swarm:                 swarm,
		HudIssues:             hudIssues,
		EditedFiles:           editedFiles,
		HudSummary:            hudSummary,
		OpenFileTabs:          openFileHints,
		EditingSeq:            editingSeq,
		EditingPreview:        editingPreview,
		VerboseProcess:        verboseProcess,
		AutocompleteIdx:       autocompleteIdx,
		AutocompleteDismissed: autocompleteDismissed,
		QueuedPrompts:         queuedPrompts,
	}

	feedOpts := ChatFeedOptions{
		SessionID:         activeSessionID,
		Repo:              repo,
		ActiveRuntime:     activeRuntime,
		Events:            mergedEvents,
		FeedEntries:       derived.feedEntries,
		EventsPhase:       eventsPhase,
		ResolvedRequests:  resolved,
		ExpandedKeys:      expanded,
		CopiedKeys:        copiedKeys,
		DeniedToolSeqs:    deniedSeqs,
		ToolChildren:      derived.toolChildren,
		TurnDurations:     turnDurations,
		StepDurations:     derived.stepDurations,
		ActiveChildConvID: activeChildID,
		ChildSteps:        childSteps,
		FollowTail:        followTail,
		Working:           working,
		HasTaskHud:        hudSummary.HasContent,
		VerboseProcess:    verboseProcess,
		HasMore:           hasMore,
		LoadingEarlier:    loadingEarlier,
	}

	out := projectSessionPaneSnapshot{
		Notice:          notice,
		SwarmOpen:       swarmOpen,
		ActiveSessionID: activeSessionID,
		Swarm:           swarm,
		Crew:            crew,
		FeedOpts:        feedOpts,
		ComposerOpts:    composerOpts,
	}
	pg.cachedPaneHas = true
	pg.cachedPaneFeedRev = curFeedRev
	pg.cachedPaneComposerRev = curComposerRev
	pg.cachedSessionsSeq = sessionsSeq
	pg.cachedBoardSeq = boardSeq
	pg.cachedPaneSessionID = activeSessionID
	pg.cachedPaneKey = paneKey
	pg.cachedPaneSnap = out
	return out
}

func (pg *Page) snapshotChatFeedOptions(s *state.App) ChatFeedOptions {
	return pg.snapshotSessionPane(s).FeedOpts
}

func (pg *Page) snapshotComposerOptions(s *state.App) ChatComposerOptions {
	return pg.snapshotSessionPane(s).ComposerOpts
}
