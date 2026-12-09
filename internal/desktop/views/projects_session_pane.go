package views

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"vibevalley.dev/vibevalley/locales"

	myterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/workspace"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

func resolveSessionDiffBranch(sessCwd, primaryBranch string, worktrees []projectWorktreeItem) string {
	if sessCwd == "" || len(worktrees) <= 1 {
		return ""
	}
	cleanCwd := filepath.Clean(sessCwd)
	resolvedCwd, _ := filepath.EvalSymlinks(cleanCwd)
	for _, wt := range worktrees {
		cleanWT := filepath.Clean(wt.Path)
		resolvedWT, _ := filepath.EvalSymlinks(cleanWT)
		if cleanWT == cleanCwd || (resolvedCwd != "" && resolvedWT == resolvedCwd) {
			if wt.Branch != "" && wt.Branch != primaryBranch {
				return wt.Branch
			}
			return ""
		}
	}
	return ""
}

func renderSidebarSessionsList(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	worktrees []projectWorktreeItem,
	isActiveRepo bool,
	activeSessionIdx int,
	sessions []workspace.SessionWorkspace,
	menuOpenID string,
	workingMap map[string]bool,
	indentLeft float32,
) {
	for idx, sw := range sessions {
		sIdx := idx
		chatTab := sw.Chat
		sid := sw.SessionID()
		rowKey := fmt.Sprintf("%s-%d", repo.ID, sIdx)
		if sid != "" {
			rowKey = sid
		}
		rt := chatTab.Kind.Runtime
		title := "Antigravity"
		if chatTab.Kind.Title != nil && *chatTab.Kind.Title != "" {
			title = *chatTab.Kind.Title
		} else if rt != "" && rt != "antigravity" && rt != "agy" {
			title = rt
		}
		sessSelected := isActiveRepo && activeSessionIdx == sIdx
		isWorking := workingMap[sid]
		sBg := style.Transparent
		if sessSelected {
			sBg = p.Selected
		}

		rowAttrs := []style.Attr{
			style.Width(style.Percent(100)),
			style.Height(30),
			style.Padding(0, 6, 0, indentLeft),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(sBg),
		}
		if sessSelected {
			rowAttrs = append(rowAttrs, style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}))
		} else {
			rowAttrs = append(rowAttrs, style.Hover(style.Background(p.Hover)))
		}

		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
			myui.Row().
				Label("sidebar-session-row-" + rowKey).
				Style(rowAttrs...).
				Children(func() {
					myui.ButtonBase().
						Label("project-session-"+repo.Name+"-"+fmt.Sprintf("%d", sIdx)).
						Style(
							style.Direction(style.Horizontal),
							style.Grow(1),
							style.MinWidth(0),
							style.Height(28),
							style.Gap(7),
							style.Align(style.Center),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							curDraft := st.ChatDraft.Peek()
							saveSessionScrollMemo(st, st.lastFeedScrollSession)
							st.mu.Lock()
							st.saveActiveSessionUILocked(curDraft)
							st.ActiveRepoID = repo.ID
							st.SessionMenuOpenID = ""
							repo.Layout.Activate(chatTab.ID)
							wtChanged := false
							if sessCwd := strings.TrimSpace(sw.CWD()); sessCwd != "" {
								cleanCwd := filepath.Clean(sessCwd)
								if info, err := os.Stat(cleanCwd); err == nil && info.IsDir() {
									if filepath.Clean(repo.ActiveWorktree) != cleanCwd {
										repo.ActiveWorktree = cleanCwd
										st.SelectedCommitHash = ""
										st.SelectedCommitDiff = ""
										st.DiffOldText = ""
										st.DiffNewText = ""
										clear(st.ExpandedTreeDirs)
										wtChanged = true
									}
								}
							}
							targetKey := st.sessionKeyForRepoSessionLocked(repo, sid)
							nextDraft, nextFile := st.restoreSessionUILocked(targetKey, sw.Chat.Kind.Runtime)
							st.mu.Unlock()
							st.setWorkbenchSelectedSessionID(sid)
							if st.ChatDraft != nil {
								st.ChatDraft.Set(nextDraft)
							}
							if st.SelectedFileID != nil {
								st.SelectedFileID.Set(nextFile)
							}
							if wtChanged {
								st.scheduleRepoDiskRefresh(s, repo)
							}
							if sid != "" {
								if platform.IsAppRunning() {
									st.mu.Lock()
									tg := st.ensureTasksLocked()
									st.mu.Unlock()
									tg.Go("projects-session-events-"+sid, func(_ context.Context) {
										_, _ = st.fetchSessionEventsAndWake(s, sid)
									})
								} else {
									st.loadSessionEventsRPC(s, sid)
								}
							}
							st.bump(s)
						}).
						Children(func() {
							renderRuntimeEmblem(p, rt, sessSelected, isWorking)
							weight := style.Weight(400)
							fg := p.Muted
							if sessSelected {
								weight = style.Weight(500)
								fg = p.Ink
							}
							myui.Text(title).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(weight),
								style.TextColor(fg),
								style.SingleLine(true),
								style.Overflow(style.Clip),
							)
							if !sessSelected && st.sessionHasUnsentDraft(repo, sid, chatTab.ID) {
								renderSessionDraftBadge(p, s != nil && s.Locale == protocol.LocaleZh)
							}
							if diffBranch := resolveSessionDiffBranch(chatTab.Kind.CWD, repo.Branch, worktrees); diffBranch != "" {
								myui.Row().Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
									components.Icon("branch", 10, p.Faint)
									myui.Text(projectsTruncateRunes(diffBranch, 10)).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								})
							}
						})

					// Subtle ⋯ session context menu trigger
					myui.ButtonBase().
						Label("sidebar-session-more-"+rowKey).
						Tooltip(locales.ProjectsSessionActions()).
						Style(
							style.Width(20),
							style.Height(20),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(4),
							style.Cursor(style.CursorPointer),
							style.NoShrink(true),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.mu.Lock()
							if st.SessionMenuOpenID == rowKey {
								st.SessionMenuOpenID = ""
							} else {
								st.SessionMenuOpenID = rowKey
							}
							st.mu.Unlock()
							st.bump(s)
						}).
						Children(func() {
							components.Icon("more", 12, p.Faint)
						})
				})

			// Inline 5-item Session Action Popover
			if menuOpenID == rowKey {
				myui.Column().
					Label("sidebar-session-menu-"+rowKey).
					Style(
						style.Margin(0, 6, 4, indentLeft),
						style.Padding(4),
						style.Gap(2),
						style.Radius(8),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.LineStrong),
					).
					Children(func() {
						sessionMenuItem(p, "log", locales.ProjectsOpenTrajectory(), "session-action-trajectory-"+rowKey, func() {
							st.mu.Lock()
							st.ActiveRepoID = repo.ID
							st.SessionMenuOpenID = ""
							st.RightPaneOpen = true
							st.ActiveRightTab = rightTabTrajectory
							repo.Layout.Activate(chatTab.ID)
							st.mu.Unlock()
							if sid != "" {
								st.loadSessionEventsRPC(s, sid)
							}
							st.bump(s)
						})
						sessionMenuItem(p, "terminal", locales.ProjectsNewTerminalHere(), "session-action-terminal-"+rowKey, func() {
							st.openNewRightTerminal(p, s, repo)
						})
						sessionMenuItem(p, "folder", locales.ProjectsRevealInFinder(), "session-action-finder-"+rowKey, func() {
							st.mu.Lock()
							st.SessionMenuOpenID = ""
							st.mu.Unlock()
							wt := repo.ActiveWorktree
							if wt == "" {
								wt = repo.Path
							}
							_ = platform.RevealInFileManager(wt)
							st.bump(s)
						})
						sessionMenuItem(p, "copy", locales.ProjectsCopyPath(), "session-action-copy-"+rowKey, func() {
							st.mu.Lock()
							st.SessionMenuOpenID = ""
							st.mu.Unlock()
							wt := repo.ActiveWorktree
							if wt == "" {
								wt = repo.Path
							}
							platform.ClipboardWrite(wt)
							st.bump(s)
						})
						sessionMenuItem(p, "close", locales.ProjectsCloseSession(), "close-session-"+repo.Name+"-"+fmt.Sprintf("%d", sIdx), func() {
							st.mu.Lock()
							st.SessionMenuOpenID = ""
							st.mu.Unlock()
							st.archiveSessionWithUndo(s, repo, chatTab.ID, sid)
						})
					})
			}
		})
	}
}

func renderRuntimeEmblem(p components.Palette, runtime string, selected, working bool) {
	myui.Box().
		Style(
			style.Position(style.Relative),
			style.Width(16),
			style.Height(16),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.NoShrink(true),
		).
		Children(func() {
			components.EngineLogo(runtime, 16, p)
			if working {
				myui.Box().
					Style(
						style.Position(style.Absolute),
						style.Right(-1),
						style.Bottom(-1),
						style.Width(6),
						style.Height(6),
						style.Radius(3),
						style.Background(p.Leaf),
						style.BorderWidth(1),
						style.BorderColor(p.Side),
					)
			}
		})
}

func sessionMenuItem(p components.Palette, iconName, text, label string, onClick func()) {
	myui.ButtonBase().
		Label(label).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(24),
			style.PaddingX(8),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(5),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(onClick).
		Children(func() {
			components.Icon(iconName, 12, p.Muted)
			myui.Text(text).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.FontWeight(400),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
		})
}

func renderProjectsTopBar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	activeRepo *projectRepoEntry,
	sidebarVisible bool,
	rightPaneOpen bool,
	activeRightTab rightHubTab,
) {
	var sessionTitle, repoSub string
	var isWorking bool

	if activeRepo != nil {
		st.mu.Lock()
		sessionTitle = "Antigravity"
		if sess := activeRepo.Layout.ActiveSessionPtr(); sess != nil {
			if sess.Chat.Kind.Title != nil && *sess.Chat.Kind.Title != "" {
				sessionTitle = *sess.Chat.Kind.Title
			}
			isWorking = st.SessionWorking[sess.SessionID()]
		}
		repoSub = activeRepo.Name
		if activeRepo.Branch != "" {
			repoSub += " · " + activeRepo.Branch
		}
		st.mu.Unlock()
	} else {
		sessionTitle = locales.ProjectsProjects()
	}

	// Clean 44px Center Session Header (NO sprawling file/terminal tab strip!)
	myui.Row().
		Label("workspace-session-header").
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(12),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Left: optional expand-sidebar + status dot + active session title + quiet repo·branch subtitle
			myui.Row().Style(style.Align(style.Center), style.Gap(8), style.MinWidth(0)).Children(func() {
				if !sidebarVisible {
					components.IconToggleButton("sidebar", 14, locales.ProjectsShowSidebar(), false, p).
						Label("expand-left-sidebar").
						OnClick(func() {
							st.mu.Lock()
							st.SidebarVisible = true
							st.mu.Unlock()
							st.bump(s)
						})
				}
				if activeRepo != nil {
					dotCol := p.Accent
					if isWorking {
						dotCol = p.Leaf
					}
					components.StatusDot(6, dotCol)
				}
				myui.Text(sessionTitle).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13.5),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				if repoSub != "" {
					myui.Text(repoSub).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.FontWeight(400), style.TextColor(p.Faint), style.SingleLine(true))
				}
				renderTopBarDiffStatPill(p, s, st, activeRepo)
				renderTopBarContextPctPill(p, s, st, activeRepo)
			})

			// Right: quick jump/toggle controls for the Right Hub (文件 / 变更 / 终端 | 切换右侧面板)
			if activeRepo != nil {
				myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
					components.IconToggleButton("folder", 13.5, locales.CommonFiles(), rightPaneOpen && activeRightTab == rightTabFiles, p).
						Label("header-toggle-files").
						OnClick(func() {
							st.refreshRepoDiskState(activeRepo)
							st.switchRightHubTab(s, rightTabFiles, true)
						})

					isGitTab := activeRightTab == rightTabChanges || activeRightTab == rightTabBranches || activeRightTab == rightTabCommits
					components.IconToggleButton("diff", 13.5, locales.ProjectsGitChanges(), rightPaneOpen && isGitTab, p).
						Label("header-toggle-diff").
						OnClick(func() {
							st.refreshRepoDiskState(activeRepo)
							st.switchRightHubTab(s, rightTabChanges, true)
						})

					components.IconToggleButton("terminal", 13.5, locales.CommonTerminal(), rightPaneOpen && activeRightTab == rightTabTerminal, p).
						Label("header-new-terminal").
						OnClick(func() {
							st.openOrFocusRightTerminal(p, s, activeRepo)
						})

					myui.Box().Style(
						style.Width(1),
						style.Height(14),
						style.MarginX(2),
						style.Background(p.Line),
						style.NoShrink(true),
					)

					components.IconToggleButton("sidebarRight", 13.5, locales.ProjectsToggleRightPanel(), rightPaneOpen, p).
						Label("header-toggle-right-pane").
						OnClick(func() {
							st.mu.Lock()
							st.RightPaneOpen = !st.RightPaneOpen
							st.mu.Unlock()
							st.bump(s)
						})
				})
			}
		})
}

type projectSessionPaneSnapshot struct {
	Notice          string
	SwarmOpen       bool
	ActiveSessionID string
	Swarm           *protocol.SessionSwarmState
	FeedOpts        ChatFeedOptions
	ComposerOpts    ChatComposerOptions
}

func sessionDraftKey(repo *projectRepoEntry, sessionID string) string {
	repoID := ""
	if repo != nil {
		repoID = repo.ID
	}
	return repoID + ":" + sessionID
}

func (st *projectsViewState) snapshotSessionPane(s *shell.Shell) projectSessionPaneSnapshot {
	curRev := uint64(0)
	if st.rev != nil {
		curRev = st.rev.Peek()
	}
	shellRev := uint64(0)
	if s != nil && s.Rev != nil {
		shellRev = s.Rev.Peek()
	}
	st.mu.Lock()
	repo := st.activeRepoLocked()
	var activeSessionID string
	var tabRuntime string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			activeSessionID = sw.SessionID()
		}
	}
	// Swap per-session draft when active (repo, session) changes (VV-069).
	draftKey := sessionDraftKey(repo, activeSessionID)
	var restoredDraft string
	shouldRestoreDraft := false
	if st.ChatDraft != nil && draftKey != st.lastDraftSessionKey {
		if st.DraftBySessionID == nil {
			st.DraftBySessionID = make(map[string]string)
		}
		if st.lastDraftSessionKey != "" {
			st.DraftBySessionID[st.lastDraftSessionKey] = st.ChatDraft.Peek()
		}
		st.lastDraftSessionKey = draftKey
		st.HistoryIdx = 0
		st.HistoryRecalled = ""
		restoredDraft = st.DraftBySessionID[draftKey]
		shouldRestoreDraft = true
	}
	if shouldRestoreDraft {
		st.mu.Unlock()
		st.ChatDraft.Set(restoredDraft)
		st.mu.Lock()
		repo = st.activeRepoLocked()
		activeSessionID = ""
		if repo != nil {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
				activeSessionID = sw.SessionID()
			}
		}
	}
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			activeSessionID = sw.SessionID()
			tabRuntime = sw.Chat.Kind.Runtime
		}
	}
	paneKey := st.sessionKeyForRepoSessionLocked(repo, activeSessionID)
	if st.cachedPaneHas && st.cachedPaneRev == curRev && st.cachedShellRev == shellRev && st.cachedPaneSessionID == activeSessionID && st.cachedPaneKey == paneKey {
		cached := st.cachedPaneSnap
		st.mu.Unlock()
		return cached
	}

	var ui *projectSessionUIState
	useAltUI := paneKey != "" && st.ActiveSessionUIKey != "" && paneKey != st.ActiveSessionUIKey
	if useAltUI {
		ui = st.SessionUI[paneKey]
	}
	activeRuntime := tabRuntime
	uiRuntime := st.ActiveRuntime
	uiUserPicked := st.UserPickedRuntime
	activeAgentID := st.ActiveAgentID
	activeModel := st.ActiveModel
	activeEffort := st.ActiveEffort
	permMode := st.ActivePermissionMode
	pendingAttIDs := append([]string(nil), st.PendingAttachments...)
	pendingAttNames := append([]string(nil), st.PendingAttachNames...)
	expanded := cloneBoolMap(st.ChatExpandedKeys)
	activeChildID := st.ActiveChildConvID
	editingSeq := st.EditingSeq
	editingPreview := st.EditingPreview
	queuedPrompts := append([]string(nil), st.QueuedPrompts...)
	copiedKeys := cloneBoolMap(st.CopiedKeys)
	openFileHints := make([]MentionTabHint, 0, len(st.OpenFiles))
	if useAltUI {
		if ui != nil {
			uiRuntime = ui.ActiveRuntime
			uiUserPicked = ui.UserPickedRuntime
			activeAgentID = ui.ActiveAgentID
			activeModel = ui.ActiveModel
			activeEffort = ui.ActiveEffort
			permMode = ui.ActivePermissionMode
			pendingAttIDs = append([]string(nil), ui.PendingAttachments...)
			pendingAttNames = append([]string(nil), ui.PendingAttachNames...)
			expanded = cloneBoolMap(ui.ChatExpandedKeys)
			activeChildID = ui.ActiveChildConvID
			editingSeq = ui.EditingSeq
			editingPreview = ui.EditingPreview
			queuedPrompts = append([]string(nil), ui.QueuedPrompts...)
			copiedKeys = cloneBoolMap(ui.CopiedKeys)
			openFileHints = make([]MentionTabHint, 0, len(ui.OpenFiles))
			for _, f := range ui.OpenFiles {
				openFileHints = append(openFileHints, MentionTabHint{
					Title:  f.Path,
					Active: f.Path == ui.ActiveOpenFile,
					Kind:   "file",
				})
			}
		} else {
			def := st.defaultSessionUILocked(tabRuntime)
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
		for _, f := range st.OpenFiles {
			openFileHints = append(openFileHints, MentionTabHint{
				Title:  f.Path,
				Active: f.Path == st.ActiveOpenFile,
				Kind:   "file",
			})
		}
	}
	if activeRuntime == "" {
		if uiUserPicked && uiRuntime != "" {
			activeRuntime = uiRuntime
		} else {
			activeRuntime, _ = PickPreferredRuntime(st.Runtimes, uiRuntime, uiUserPicked)
		}
	} else if uiUserPicked && uiRuntime != "" && !useAltUI {
		activeRuntime = uiRuntime
	}
	events := append([]protocol.SessionEvent(nil), st.SessionEvents[activeSessionID]...)
	notice := st.SessionStatusNotice
	runtimes := append([]protocol.RuntimeInfo(nil), st.Runtimes...)
	agents := append([]protocol.Agent(nil), st.Agents...)
	slashCmds := append([]protocol.SessionSlashCommand(nil), st.SlashCommands...)
	issues := append([]protocol.Issue(nil), st.RepoIssues...)
	if len(issues) == 0 && s != nil && s.Bridge != nil {
		issues = append(issues, s.Bridge.Board().Issues...)
	}
	notes := append([]protocol.Note(nil), st.RepoNotes...)
	resolved := make(map[string]bool, len(st.ResolvedRequests))
	maps.Copy(resolved, st.ResolvedRequests)
	childSteps := append([]protocol.SessionChildStep(nil), st.SessionChildSteps[activeChildID]...)
	swarm := st.SessionSwarms[activeSessionID]
	swarmOpen := st.SwarmOpen
	telemetryOpen := st.TelemetryOpen
	modelMenuOpen := st.ModelMenuOpen
	modeMenuOpen := st.ModeMenuOpen
	composerFocused := st.ComposerFocused
	taskHudOpen := st.TaskHudOpen
	taskHudPinned := st.TaskHudPinned
	followTail := st.ChatFollowTail
	voiceRec := st.VoiceRecording
	verboseProcess := st.VerboseProcess
	autocompleteIdx := st.AutocompleteIdx
	autocompleteDismissed := st.AutocompleteDismissed
	hasMore := st.SessionHasMore[activeSessionID]
	eventsLoaded := st.SessionEventsLoaded[activeSessionID] || len(events) > 0
	localSendWorking := st.SessionWorking[activeSessionID]
	st.mu.Unlock()

	liveWorking := st.syncLiveSessionStreaming(s, activeSessionID)
	if !eventsLoaded && activeSessionID != "" {
		st.mu.Lock()
		if st.SessionEventsLoaded[activeSessionID] || len(st.SessionEvents[activeSessionID]) > 0 {
			events = append([]protocol.SessionEvent(nil), st.SessionEvents[activeSessionID]...)
			hasMore = st.SessionHasMore[activeSessionID]
			eventsLoaded = true
		}
		st.mu.Unlock()
	}
	mergedEvents := MergeSessionToolResults(events)

	deniedSeqs := ComputeDeniedToolSeqs(mergedEvents)
	turnDurations := ComputeTurnDurations(mergedEvents)
	var lastTurnMs int64
	for _, d := range turnDurations {
		lastTurnMs = d
	}
	telemetry := ComputeChatTelemetry(mergedEvents, 200_000)

	resolved = CollectResolvedRequestIDs(mergedEvents, resolved)
	pendingPrompts, _ := CollectPendingPrompts(mergedEvents, resolved)
	pendingPromptCount := len(pendingPrompts)
	eventWorking := false
	for _, ev := range mergedEvents {
		if ev.Type == protocol.SessionEventTypeRunStart {
			eventWorking = true
		} else if ev.Type == protocol.SessionEventTypeRunEnd || ev.Type == protocol.SessionEventTypeRunError {
			eventWorking = false
		}
	}
	// Newly created / empty resting sessions stay calm/idle unless actively streaming an in-flight turn.
	working := eventWorking || localSendWorking || (liveWorking && len(mergedEvents) > 0)

	todos := ExtractChatTodos(mergedEvents)
	subagents := ExtractHudSubagents(mergedEvents, working)
	editedFiles := ExtractHudEditedFiles(mergedEvents)
	mentionedIssues := ExtractMentionedIssueNumbers(mergedEvents, st.ChatDraft.Peek(), 4)
	hudIssues := ResolveHudIssues(issues, activeSessionID, mentionedIssues, 4)
	hudSummary := SummarizeTaskHud(todos, subagents, swarm, hudIssues, editedFiles, pendingPromptCount, working)

	composerOpts := ChatComposerOptions{
		SessionID:             activeSessionID,
		Repo:                  repo,
		ActiveRuntime:         activeRuntime,
		ActiveAgentID:         activeAgentID,
		ActiveModel:           activeModel,
		ActiveEffort:          activeEffort,
		PermissionMode:        permMode,
		Runtimes:              runtimes,
		Agents:                agents,
		SlashCommands:         slashCmds,
		Issues:                issues,
		Notes:                 notes,
		PendingAttachIDs:      pendingAttIDs,
		PendingAttachName:     pendingAttNames,
		Telemetry:             telemetry,
		LastTurnMs:            lastTurnMs,
		TelemetryOpen:         telemetryOpen,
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
		EventsLoaded:      eventsLoaded,
		ResolvedRequests:  resolved,
		ExpandedKeys:      expanded,
		CopiedKeys:        copiedKeys,
		DeniedToolSeqs:    deniedSeqs,
		TurnDurations:     turnDurations,
		StepDurations:     ComputeStepDurations(mergedEvents),
		ActiveChildConvID: activeChildID,
		ChildSteps:        childSteps,
		FollowTail:        followTail,
		Working:           working,
		HasTaskHud:        hudSummary.HasContent,
		VerboseProcess:    verboseProcess,
		HasMore:           hasMore,
	}

	out := projectSessionPaneSnapshot{
		Notice:          notice,
		SwarmOpen:       swarmOpen,
		ActiveSessionID: activeSessionID,
		Swarm:           swarm,
		FeedOpts:        feedOpts,
		ComposerOpts:    composerOpts,
	}
	st.mu.Lock()
	st.cachedPaneHas = true
	st.cachedPaneRev = curRev
	st.cachedShellRev = shellRev
	st.cachedPaneSessionID = activeSessionID
	st.cachedPaneKey = paneKey
	st.cachedPaneSnap = out
	st.mu.Unlock()
	return out
}

func (st *projectsViewState) snapshotChatFeedOptions(s *shell.Shell) ChatFeedOptions {
	return st.snapshotSessionPane(s).FeedOpts
}

func (st *projectsViewState) hasVisibleFeedContent() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	repo := st.activeRepoLocked()
	if repo == nil {
		return false
	}
	sw := repo.Layout.ActiveSessionPtr()
	if sw == nil {
		return false
	}
	return len(st.SessionEvents[sw.SessionID()]) > 0
}

func (st *projectsViewState) snapshotComposerOptions(s *shell.Shell) ChatComposerOptions {
	return st.snapshotSessionPane(s).ComposerOpts
}

func renderProjectSessionPane(p components.Palette, s *shell.Shell, st *projectsViewState) {
	myui.Column().
		Label("projects-session-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Clip)).
		Children(func() {
			// Real ChatPane.tsx has NO sub-toolbar above ChatFeed — feed sits directly under the primary tab strip.
			myui.Dynamic(func() {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				if st.rev != nil {
					_ = st.rev.Get()
				}
				snap := st.snapshotSessionPane(s)
				if snap.Notice != "" {
					components.NoticeStrip("info", snap.Notice, locales.CommonDismiss(), components.TagToneInfo, func() {
						st.mu.Lock()
						st.SessionStatusNotice = ""
						st.mu.Unlock()
						st.bump(s)
					}, p)
				}

				// Optional collapsible multi-agent SwarmPanel
				if snap.SwarmOpen && snap.Swarm != nil {
					SwarmPanel(p, s, st, snap.ActiveSessionID, snap.Swarm)
				}
			})

			// Feed Viewport (persistent ScrollView) + Absolute Top-Right FloatingTaskHud
			myui.Box().
				Label("chat-feed-viewport").
				Style(
					style.Position(style.Relative),
					style.Grow(1),
					style.MinHeight(0),
					style.Width(style.Percent(100)),
					style.Overflow(style.Clip),
				).
				Children(func() {
					ChatFeed(p, s, st)

					myui.Dynamic(func() {
						if s != nil && s.Rev != nil {
							_ = s.Rev.Get()
						}
						if st.rev != nil {
							_ = st.rev.Get()
						}
						snap := st.snapshotSessionPane(s)
						FloatingTaskHud(p, s, st, snap.ComposerOpts)
					})
				})

			renderChatContextTelemetryDock(p, s, st)
			ChatPromptDock(p, s, st)
			ChatComposer(p, s, st)
		})
}

func renderProjectTerminalPane(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
) {
	resolveActiveTerm := func() (*projectRepoEntry, string, *projectPTYHandle) {
		if s != nil {
			trackSeqSig(s.SessionsSeq)
			trackSeqSig(s.BoardSeq)
			trackShellRev(s)
		}
		if st.rev != nil {
			_ = st.rev.Get()
		}
		st.mu.Lock()
		repo := st.activeRepoLocked()
		var wt string
		if repo != nil {
			wt = repo.ActiveWorktree
			if wt == "" {
				wt = repo.Path
			}
		}
		if len(st.RightTerminals) == 0 && repo != nil {
			seq := st.NextTabSeq
			st.NextTabSeq++
			tid := fmt.Sprintf("term-%d", seq)
			st.RightTerminals = append(st.RightTerminals, rightTerminalTab{
				TermID: tid,
				Title:  fmt.Sprintf("%s %d", shellDisplayTitle(resolveLoginShell()), seq),
			})
			st.ActiveRightTermID = tid
			st.ensurePTYLocked(s, tid, wt, p.Terminal)
		}
		activeID := st.ActiveRightTermID
		if activeID == "" && len(st.RightTerminals) > 0 {
			activeID = st.RightTerminals[0].TermID
			st.ActiveRightTermID = activeID
		}
		var ptyHandle *projectPTYHandle
		if activeID != "" && repo != nil {
			ptyHandle = st.ensurePTYLocked(s, activeID, wt, p.Terminal)
		}
		st.mu.Unlock()
		return repo, activeID, ptyHandle
	}

	myui.Column().
		Label("projects-terminal-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(8), style.Gap(6), style.Background(p.Page)).
		Children(func() {
			// Toolbar + optional search bar react to s.Rev/st.rev independently of the Ghostty terminal view.
			myui.Dynamic(func() {
				repo, termID, ptyHandle := resolveActiveTerm()
				if repo == nil {
					return
				}
				alive := ptyHandle != nil && ptyHandle.IsAlive()
				cwd := repo.ActiveWorktree
				if ptyHandle != nil && ptyHandle.CWD() != "" {
					cwd = ptyHandle.CWD()
				}
				dotCol := p.Leaf
				if !alive {
					dotCol = p.Berry
				}

				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6), style.NoShrink(true)).Children(func() {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(5), style.Overflow(style.Clip)).Children(func() {
						components.StatusDot(6, dotCol)
						components.MiddlePathText(cwd,
							style.Grow(1),
							style.MinWidth(0),
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.Overflow(style.Clip),
						)
					})
					myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
						components.IconButton("search", locales.ProjectsSearchTerminal(), ptyHandle != nil && ptyHandle.searchOpen, p).
							Label("projects-term-search-toggle").
							OnClick(func() {
								if ptyHandle == nil {
									return
								}
								ptyHandle.mu.Lock()
								ptyHandle.searchOpen = !ptyHandle.searchOpen
								open := ptyHandle.searchOpen
								ptyHandle.mu.Unlock()
								if !open {
									ptyHandle.EndSearch()
								}
								st.bump(s)
							})
						components.ActionButton("Ctrl+C", components.ButtonSecondary, p).
							Label("projects-term-ctrlc").
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() {
								if ptyHandle != nil {
									_ = ptyHandle.WriteInput([]byte{0x03})
								}
							})
						components.ActionButton(locales.ProjectsClear(), components.ButtonSecondary, p).
							Label("projects-term-clear").
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() {
								if ptyHandle != nil && !ptyHandle.ClearScreen() {
									_ = ptyHandle.WriteInput([]byte("clear\r"))
								}
							})
						components.ActionButton(locales.ProjectsRestart(), components.ButtonSecondary, p).
							Label("projects-term-restart").
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() {
								wt := repo.ActiveWorktree
								if wt == "" {
									wt = repo.Path
								}
								st.mu.Lock()
								st.closePTYLocked(termID)
								st.ensurePTYLocked(s, termID, wt, p.Terminal)
								st.mu.Unlock()
								st.bump(s)
							})
						components.IconButton("close", locales.CommonClose(), false, p).
							Label("projects-term-close").
							OnClick(func() {
								st.closeRightTerminal(s, termID)
								st.mu.Lock()
								if st.ActiveRightTab == rightTabTerminal {
									st.ActiveRightTab = rightTabFiles
								}
								st.mu.Unlock()
								st.bump(s)
							})
					})
				})
				if ptyHandle != nil {
					ptyHandle.mu.Lock()
					searchOpen := ptyHandle.searchOpen
					searchSig := ptyHandle.searchQuery
					searchSt := ptyHandle.searchStatus
					ptyHandle.mu.Unlock()
					if searchOpen && searchSig != nil {
						myui.Row().
							Label("projects-term-search-bar").
							Style(
								style.Width(style.Percent(100)),
								style.Align(style.Center),
								style.Gap(6),
								style.Padding(4, 6, 4, 6),
								style.Radius(6),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.NoShrink(true),
							).
							Children(func() {
								inp := myui.TextInput(searchSig)
								inp.Placeholder(locales.ProjectsSearchTerminal())
								inp.Label("projects-term-search-input")
								inp.Style(style.Grow(1), style.MinWidth(0), style.Height(22), style.FontSize(11.5))
								inp.OnSubmit(func() {
									ptyHandle.Search(searchSig.Peek())
								})
								myui.Dynamic(func() {
									q := searchSig.Get()
									if q != searchSt.Text {
										ptyHandle.Search(q)
									}
									if searchSt.Total > 0 {
										myui.Textf("%d/%d", searchSt.Selected, searchSt.Total).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(11),
											style.TextColor(p.Muted),
											style.SingleLine(true),
										)
									}
								})
								components.CompactIconButton("moveUp", "Previous match", components.CompactToneDefault, p).
									Label("projects-term-search-prev").
									OnClick(func() { ptyHandle.SearchNext() })
								components.CompactIconButton("moveDown", "Next match", components.CompactToneDefault, p).
									Label("projects-term-search-next").
									OnClick(func() { ptyHandle.SearchPrevious() })
								components.IconButton("close", locales.CommonClose(), false, p).
									Label("projects-term-search-close").
									OnClick(func() {
										ptyHandle.mu.Lock()
										ptyHandle.searchOpen = false
										ptyHandle.mu.Unlock()
										ptyHandle.EndSearch()
										st.bump(s)
									})
							})
					}
					ptyHandle.SetOpenLink(func(link string) bool {
						low := strings.ToLower(link)
						if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "mailto:") {
							return false
						}
						cleanPath := stripTerminalLinkLineCol(link)
						if strings.HasPrefix(cleanPath, "~/") {
							if home, err := os.UserHomeDir(); err == nil {
								cleanPath = filepath.Join(home, cleanPath[2:])
							}
						} else if !filepath.IsAbs(cleanPath) && cwd != "" {
							cleanPath = filepath.Join(cwd, cleanPath)
						}
						rel := cleanPath
						if repo != nil && repo.Path != "" {
							if r, err := filepath.Rel(repo.Path, cleanPath); err == nil && !strings.HasPrefix(r, "..") {
								rel = r
							}
						}
						st.openFileInPrimarySource(s, repo, rel)
						return true
					})
				}
			})

			// Mount the official Ghostty terminal view via DynamicOn keyed strictly on *myterm.Terminal
			// so unrelated s.Bump() ticks NEVER rebuild the view, drop focus, or clear its draw hook.
			myui.DynamicOn(func() *myterm.Terminal {
				_, _, ptyHandle := resolveActiveTerm()
				if ptyHandle == nil {
					return nil
				}
				return ptyHandle.Terminal()
			}, func(term *myterm.Terminal) {
				if term != nil {
					myterm.View(term).Style(
						style.Grow(1),
						style.MinHeight(0),
						style.Width(style.Percent(100)),
						style.Radius(6),
						style.Overflow(style.Clip),
					).Focus()
					return
				}
				myui.Dynamic(func() {
					_, _, ptyHandle := resolveActiveTerm()
					statusMsg := locales.ProjectsStartingTerminal()
					if ptyHandle != nil && ptyHandle.ErrMsg() != "" {
						statusMsg = ptyHandle.ErrMsg()
					}
					myui.Box().
						Label("Terminal").
						Style(
							style.Grow(1),
							style.MinHeight(0),
							style.Width(style.Percent(100)),
							style.Padding(12),
							style.Radius(6),
							style.Background(p.Terminal.Background),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(statusMsg).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.TextColor(p.Muted),
							)
						})
				})
			})
		})
}

func stripTerminalLinkLineCol(link string) string {
	s := strings.TrimSpace(link)
	for range 2 {
		idx := strings.LastIndexByte(s, ':')
		if idx <= 0 {
			break
		}
		tail := s[idx+1:]
		if tail == "" {
			break
		}
		allDigits := true
		for i := range len(tail) {
			if tail[i] < '0' || tail[i] > '9' {
				allDigits = false
				break
			}
		}
		if !allDigits {
			break
		}
		s = s[:idx]
	}
	return s
}

func renderProjectSourcePane(p components.Palette, s *shell.Shell, filePath, content, lang, errMsg string) {
	if filePath == "" {
		myui.Column().
			Label("projects-source-pane").
			Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(24)).
			Children(func() {
				components.Icon("file", 22, p.Faint)
				myui.Text(locales.ProjectsSelectAFileFrom()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Muted),
				)
			})
		return
	}
	if lang == "" {
		lang = detectShikiLanguage(filePath)
	}
	myui.Column().
		Label("projects-source-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(12), style.Gap(8), style.Background(p.Page)).
		Children(func() {
			myui.Row().
				Style(
					style.Height(32),
					style.PaddingX(10),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Radius(7),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						components.Icon("file", 13.5, p.Muted)
						myui.Text(filePath).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
						components.PillBadge(lang, p)
					})
					components.IconButton("copy", locales.ProjectsCopySource(), false, p).OnClick(func() {
						platform.ClipboardWrite(content)
					})
				})
			if errMsg != "" {
				myui.Text(errMsg).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Berry))
				return
			}
			components.ScrollContainer(p, func() {
				widgets.CodeBlock(p, widgets.CodeBlockOptions{
					Language:        lang,
					Code:            content,
					Highlight:       widgets.ShikiHighlight,
					ShowLineNumbers: true,
					OnCopy: func(code string) {
						platform.ClipboardWrite(code)
					},
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderRightHubPane(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
) {
	myui.Column().
		Label("projects-companion-pane").
		Style(
			style.Width(style.Percent(100)),
			style.Grow(1),
			style.MinWidth(0),
			style.MinHeight(0),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Dynamic(func() {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				if st.rev != nil {
					_ = st.rev.Get()
				}
				st.mu.Lock()
				repo := st.activeRepoLocked()
				activeTab := st.ActiveRightTab
				if activeTab == "" {
					activeTab = rightTabFiles
				}
				changedCount := 0
				if repo != nil {
					changedCount = len(repo.Changes)
				}
				st.mu.Unlock()
				if repo == nil {
					return
				}
				renderRightHubTabBar(p, s, st, repo, activeTab, changedCount)
			})

			myui.DynamicOn(func() rightHubTab {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				if st.rev != nil {
					_ = st.rev.Get()
				}
				st.mu.Lock()
				tab := st.ActiveRightTab
				st.mu.Unlock()
				if tab == "" {
					tab = rightTabFiles
				}
				return tab
			}, func(tab rightHubTab) {
				if tab == rightTabTerminal {
					renderRightTerminalTab(p, s, st)
					return
				}
				persistentScroll(p, s, "projects:right:"+string(tab), func() {
					if s != nil && s.Rev != nil {
						_ = s.Rev.Get()
					}
					if st.rev != nil {
						_ = st.rev.Get()
					}
					st.mu.Lock()
					repo := st.activeRepoLocked()
					diffMode := st.DiffMode
					selectedDiffPath := st.SelectedDiffPath
					selectedDiffStaged := st.SelectedDiffStaged
					diffOldText := st.DiffOldText
					diffNewText := st.DiffNewText
					commitNotice := st.CommitNotice
					prNotice := st.PRNotice
					branchNotice := st.BranchNotice
					st.mu.Unlock()
					if repo == nil {
						return
					}
					switch tab {
					case rightTabChanges, rightTabBranches, rightTabCommits:
						renderRightGitSubBar(p, s, st, repo, tab)
						switch tab {
						case rightTabBranches:
							renderRightBranchesTab(p, s, st, repo, branchNotice)
						case rightTabCommits:
							renderRightCommitsTab(p, s, st, repo)
						default:
							renderCompanionGitDiff(p, s, st, repo, diffMode, selectedDiffPath, selectedDiffStaged, diffOldText, diffNewText, commitNotice, prNotice)
						}
					case rightTabTrajectory:
						renderCompanionTrajectoryMinimap(p, s, st, repo)
					default:
						renderRightFilesTab(p, s, st, repo)
					}
				})
			})
		})
}

func renderRightGitSubBar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	activeTab rightHubTab,
) {
	myui.Row().
		Label("projects-git-subbar").
		Style(
			style.Height(34),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(10),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.SegmentedControl([]components.SegmentedOption{
				{ID: string(rightTabChanges), TestLabel: "right-tab-git-changes", Label: locales.ProjectsChanges()},
				{ID: string(rightTabBranches), TestLabel: "right-tab-branches", Label: locales.ProjectsBranches()},
				{ID: string(rightTabCommits), TestLabel: "right-tab-commits", Label: locales.ProjectsCommits()},
			}, string(activeTab), func(id string) {
				st.switchRightHubTab(s, rightHubTab(id), false)
				st.scheduleRepoDiskRefresh(s, repo)
			}, p)
		})
}

func renderRightHubTabBar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	activeTab rightHubTab,
	changedCount int,
) {
	tabIDs := []rightHubTab{
		rightTabFiles, rightTabChanges, rightTabTerminal,
	}
	items := []components.TabItem{
		{ID: string(rightTabFiles), TestLabel: "right-tab-files", Label: locales.CommonFiles()},
		{ID: string(rightTabChanges), TestLabel: "right-tab-changes", Label: locales.ProjectsChanges(), Count: changedCount},
		{ID: string(rightTabTerminal), TestLabel: "right-tab-terminal", Label: locales.CommonTerminal()},
	}
	displayTab := activeTab
	if activeTab == rightTabBranches || activeTab == rightTabCommits {
		displayTab = rightTabChanges
	}
	activeIdx := 0
	for i, id := range tabIDs {
		if id == displayTab {
			activeIdx = i
			break
		}
	}
	tabSig := myui.NewSignal(activeIdx)
	first := true
	myui.Watch(tabSig.Get, func(idx, _ int) {
		if first {
			first = false
			return
		}
		if idx < 0 || idx >= len(tabIDs) {
			return
		}
		picked := tabIDs[idx]
		switch picked {
		case rightTabChanges, rightTabFiles:
			st.switchRightHubTab(s, picked, false)
			st.scheduleRepoDiskRefresh(s, repo)
		case rightTabTerminal:
			st.openOrFocusRightTerminal(p, s, repo)
		}
	})

	myui.Row().
		Label("projects-companion-tabbar").
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(8),
			style.Gap(2),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.Tabs(tabSig, items, components.TabVariantPill, p)

			myui.Box().Style(style.Grow(1))

			myui.ButtonBase().
				Label("collapse-right-pane").
				Tooltip(locales.ProjectsCollapseRightPanel()).
				Style(
					style.Width(24),
					style.Height(24),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(6),
					style.Cursor(style.CursorPointer),
					style.NoShrink(true),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					st.mu.Lock()
					st.RightPaneOpen = false
					st.mu.Unlock()
					st.bump(s)
				}).
				Children(func() {
					components.Icon("close", 12, p.Faint)
				})
		})
}
