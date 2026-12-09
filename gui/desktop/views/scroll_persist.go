package views

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// viewScrollState returns a persistent ScrollState scoped to (s, name).
func viewScrollState(s *shell.Shell, name string) *myui.ScrollState {
	return s.ScrollState(name)
}

// persistentScroll mounts a ScrollContainer OUTSIDE myui.Dynamic backed by s.ScrollState(name).
func persistentScroll(p components.Palette, s *shell.Shell, name string, body func()) myui.Element {
	return s.PersistentScroll(p, name, body)
}

func trackDashboardSignals(s *shell.Shell) {
	trackShellRev(s)
	trackSeqSig(s.BoardSeq)
	trackSeqSig(s.SessionsSeq)
	trackSeqSig(s.CollabSeq)
	trackSeqSig(s.InboxSeq)
}

func trackSessionsSignals(s *shell.Shell) {
	trackShellRev(s)
	trackSeqSig(s.SessionsSeq)
}

func trackInboxSignals(s *shell.Shell) {
	trackShellRev(s)
	trackSeqSig(s.InboxSeq)
	trackSeqSig(s.CollabSeq)
}

func trackRuntimesSignals(s *shell.Shell) {
	trackShellRev(s)
	trackSeqSig(s.SessionsSeq)
	trackSeqSig(s.OpsSeq)
}

func trackAgentsSignals(s *shell.Shell) {
	trackShellRev(s)
	trackSeqSig(s.SessionsSeq)
	trackSeqSig(s.BoardSeq)
}

func trackSettingsSignals(s *shell.Shell) {
	trackShellRev(s)
	trackSeqSig(s.OpsSeq)
	if s != nil && s.ConnSig != nil {
		_ = s.ConnSig.Get()
	}
}

func trackChannelTimeline(s *shell.Shell, local *myui.Signal[int]) {
	if s != nil {
		trackSeqSig(s.CollabSeq)
	}
	if local != nil {
		_ = local.Get()
	}
}

func bumpIntSignal(sig *myui.Signal[int]) {
	if sig != nil {
		sig.Set(sig.Peek() + 1)
	}
}

func bumpChannelUI(s *shell.Shell, ex *channelComposerExtra) {
	if ex != nil {
		bumpIntSignal(ex.hoverRev)
		bumpIntSignal(ex.timelineRev)
	}
	if s != nil {
		s.Bump()
	}
}

func (w *Workbench) renderSettingsView(s *shell.Shell) {
	p := s.Env.Palette
	myui.Row().
		Label("settings-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				trackSettingsSignals(s)
				tab, _, _, _, _, _ := w.snapshotSettingsTab(s)
				w.renderSettingsSidebar(s, p, tab)
			})
			myui.Column().
				Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
				Children(func() {
					myui.Dynamic(func() {
						trackSettingsSignals(s)
						_, pageTitle, _, _, _, _ := w.snapshotSettingsTab(s)
						myui.Row().
							DragWindow().
							Style(
								style.Height(44),
								style.PaddingX(32),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Background(p.Page),
								style.BorderWidth(0, 0, 1, 0),
								style.BorderColor(p.Line),
								style.NoShrink(true),
							).
							Children(func() {
								myui.Row().Style(style.Width(style.Percent(100)), style.MaxWidth(720), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
									myui.Text(pageTitle).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(600),
										style.TextColor(p.Ink),
										style.SingleLine(true),
									)
								})
							})
					})
					myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
						myui.DynamicOn(func() string {
							trackSettingsSignals(s)
							tab, _, _, _, _, _ := w.snapshotSettingsTab(s)
							return tab
						}, func(tab string) {
							persistentScroll(p, s, "settings:"+tab, func() {
								trackSettingsSignals(s)
								w.renderSettingsPageBody(s, p)
							})
						})
					})
				})
		})
}

func renderAgentsView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := getAgentsState(w)
	myui.Column().
		Label("agents-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				trackAgentsSignals(s)
				ensureAgentsLoaded(s, st, false)
				agentsStateMu.Lock()
				allAgents := slices.Clone(st.agents)
				roleFilter := st.roleFilter
				if roleFilter == "" {
					roleFilter = "all"
				}
				agentsStateMu.Unlock()
				allAgents = mergeSessionAgents(s, allAgents)
				orchCount, workerCount := 0, 0
				for _, ag := range allAgents {
					if ag.Role == protocol.AgentRoleOrchestrator {
						orchCount++
					} else {
						workerCount++
					}
				}
				renderAgentsToolbar(s, p, st, roleFilter, orchCount+workerCount, orchCount, workerCount)
			})
			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
				persistentScroll(p, s, "agents:main", func() {
					trackAgentsSignals(s)
					renderAgentsScrollBody(w, s, p, st)
				})
			})
		})
}

func renderRuntimesView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := getRuntimesState(w)
	snapSelected := func() ([]protocol.RuntimeInfo, string, *protocol.RuntimeInfo, bool, bool, bool) {
		ensureRuntimesLoaded(s, st, false)
		runtimesStateMu.Lock()
		defer runtimesStateMu.Unlock()
		list := slices.Clone(st.runtimes)
		selID := st.selectedID
		if selID == "" && len(list) > 0 {
			selID = list[0].Id
			st.selectedID = selID
		}
		var selected *protocol.RuntimeInfo
		for i := range list {
			if list[i].Id == selID {
				cp := list[i]
				selected = &cp
				break
			}
		}
		if selected == nil && len(list) > 0 {
			cp := list[0]
			selected = &cp
			st.selectedID = cp.Id
		}
		return list, selID, selected, st.sidebarOpen, st.inspectorOpen, st.modelPickerOpen
	}

	myui.Row().
		Label("runtimes-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.DynamicOn(func() bool {
				trackRuntimesSignals(s)
				_, _, _, open, _, _ := snapSelected()
				return open
			}, func(open bool) {
				if !open {
					return
				}
				myui.Column().
					Label("runtimes-sidebar").
					Style(
						style.Width(256),
						style.NoShrink(true),
						style.MinHeight(0),
						style.Height(style.Percent(100)),
						style.Background(p.Side),
						style.BorderWidth(0, 1, 0, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Dynamic(func() {
							trackRuntimesSignals(s)
							list, _, _, _, _, _ := snapSelected()
							renderRuntimesSidebarHeader(s, p, st, len(list))
						})
						myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
							persistentScroll(p, s, "runtimes:sidebar", func() {
								trackRuntimesSignals(s)
								list, selID, _, _, _, _ := snapSelected()
								renderRuntimesSidebarList(s, p, st, list, selID)
							})
						})
					})
			})
			myui.Column().
				Label("runtimes-main").
				Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
				Children(func() {
					myui.Dynamic(func() {
						trackRuntimesSignals(s)
						_, _, selected, sidebarOpen, inspectorOpen, _ := snapSelected()
						renderRuntimesDetailTopBar(s, p, st, selected, sidebarOpen, inspectorOpen)
					})
					myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
						persistentScroll(p, s, "runtimes:main", func() {
							trackRuntimesSignals(s)
							_, _, selected, _, _, modelPickerOpen := snapSelected()
							renderRuntimesMainBody(w, s, p, st, selected, modelPickerOpen)
						})
					})
				})
			myui.Dynamic(func() {
				trackRuntimesSignals(s)
				_, _, selected, _, inspectorOpen, _ := snapSelected()
				if inspectorOpen && selected != nil {
					renderRuntimeInspector(s, p, st, *selected)
				}
			})
		})
}

func renderNotesBasePersistent(p components.Palette, s *shell.Shell, st *notesViewState) {
	myui.DynamicOn(func() string {
		if st.docRev != nil {
			_ = st.docRev.Get()
		}
		snap := st.snapshotNotesDoc()
		st.mu.Lock()
		vk := st.BaseViewKind
		st.mu.Unlock()
		return snap.activeEntry.ID + "|" + string(vk)
	}, func(key string) {
		noteID, _, _ := strings.Cut(key, "|")
		renderNotesBaseView(p, s, st, noteID)
	})
}

func renderNotesTabBody(p components.Palette, s *shell.Shell, st *notesViewState) {
	myui.DynamicOn(func() notesTab {
		if st.docRev != nil {
			_ = st.docRev.Get()
		}
		return st.snapshotNotesDoc().activeTab
	}, func(tab notesTab) {
		if tab == notesTabMarkdown {
			persistentScroll(p, s, "notes:markdown", func() {
				if st.docRev != nil {
					_ = st.docRev.Get()
				}
				renderNotesMarkdownPane(p, s, st.snapshotNotesDoc().mdSource)
			})
			return
		}
		if tab == notesTabBase {
			myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Padding(16), style.Background(p.Page)).Children(func() {
				renderNotesBasePersistent(p, s, st)
			})
			return
		}
		myui.Dynamic(func() {
			if st.docRev != nil {
				_ = st.docRev.Get()
			}
			snap := st.snapshotNotesDoc()
			switch tab {
			case notesTabWhiteboard:
				myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).Children(func() { renderNotesWhiteboardView(p, s, st) })
			case notesTabChart:
				renderNotesChartPane(p, s, snap.chartSpec)
			case notesTabDolly:
				renderNotesDollyPane(p, s, st, snap.dollySpec, snap.dollyTime, snap.dollyPlaying)
			case notesTabLibrary:
				renderNotesLibraryGallery(p, s, st, snap.entries)
			case notesTabMedia:
				renderNotesMediaView(p, s, st, snap.activeEntry)
			default:
				renderNotesDocWithOutline(p, s, st, snap.activeEntry, snap.b0Text, snap.b1Text, snap.b2Text, snap.tasks, snap.activeOutline, snap.tocExpanded, snap.toggleExpanded, snap.pendingSugs)
			}
		})
	})
}

type boardRenderSnap struct {
	board      *protocol.BoardSlice
	mode       string
	hideClosed bool
	selectedID protocol.IssueId
	drag       BoardDragState
	filtered   []protocol.Issue
	issueByID  map[protocol.IssueId]protocol.Issue
}

func (w *Workbench) snapshotBoardRender(s *shell.Shell, ex *boardExtraState) boardRenderSnap {
	trackSeqSig(s.BoardSeq)
	trackShellRev(s)
	_ = ex.chromeRev.Get()
	board := s.Bridge.Board()
	if board == nil {
		board = &protocol.BoardSlice{}
	}
	w.mu.RLock()
	mode := w.BoardMode
	scope := w.BoardScope
	repoFilter := w.BoardRepoFilter
	hideClosed := w.BoardHideClosed
	selectedID := w.SelectedIssueID
	drag := w.Drag
	w.mu.RUnlock()
	if mode == "" {
		mode = "kanban"
	}
	if scope == "" {
		scope = "all"
	}
	query := strings.TrimSpace(strings.ToLower(w.BoardFilter.Get()))
	filtered := filterBoardIssuesScoped(board.Issues, query, scope, repoFilter)
	issueByID := make(map[protocol.IssueId]protocol.Issue, len(board.Issues))
	for _, iss := range board.Issues {
		issueByID[iss.Id] = iss
	}
	return boardRenderSnap{
		board:      board,
		mode:       mode,
		hideClosed: hideClosed,
		selectedID: selectedID,
		drag:       drag,
		filtered:   filtered,
		issueByID:  issueByID,
	}
}

func (w *Workbench) renderBoardModesPersistent(s *shell.Shell, p components.Palette, ex *boardExtraState) {
	myui.Dynamic(func() {
		snap := w.snapshotBoardRender(s, ex)
		boardExtraMu.Lock()
		triageItems := append([]protocol.BacklogTriageSuggestion(nil), ex.triageItems...)
		boardExtraMu.Unlock()
		if len(triageItems) > 0 {
			w.renderBoardTriageBanner(s, p, triageItems)
		}
		if snap.drag.Phase != DragIdle {
			w.renderBoardDragBanner(s, p, snap.drag)
		}
	})

	myui.Row().
		Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).
		Children(func() {
			myui.DynamicOn(func() string {
				trackSeqSig(s.BoardSeq)
				trackShellRev(s)
				_ = ex.chromeRev.Get()
				w.mu.RLock()
				mode := w.BoardMode
				hideClosed := w.BoardHideClosed
				w.mu.RUnlock()
				if mode == "" {
					mode = "kanban"
				}
				return mode + "|" + strconv.FormatBool(hideClosed)
			}, func(modeKey string) {
				mode, hideStr, _ := strings.Cut(modeKey, "|")
				hideClosed := hideStr == "true"
				switch mode {
				case "list":
					myui.Column().Label("board-list").Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).Children(func() {
						persistentScroll(p, s, "board:list", func() {
							snap := w.snapshotBoardRender(s, ex)
							w.renderBoardList(s, p, snap.board, snap.filtered, snap.issueByID, snap.selectedID)
						})
					})
				case "schedule":
					myui.Column().Label("board-schedule").Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).Children(func() {
						persistentScroll(p, s, "board:schedule", func() {
							snap := w.snapshotBoardRender(s, ex)
							w.renderBoardSchedule(s, p, snap.board, snap.filtered, snap.selectedID)
						})
					})
				case "calendar":
					myui.Column().Label("board-calendar").Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).Children(func() {
						persistentScroll(p, s, "board:calendar", func() {
							snap := w.snapshotBoardRender(s, ex)
							w.renderBoardCalendar(s, p, snap.board, snap.filtered, snap.selectedID)
						})
					})
				default:
					w.renderBoardKanbanPersistent(s, p, ex, hideClosed)
				}
			})
		})
}

func (w *Workbench) renderBoardKanbanPersistent(s *shell.Shell, p components.Palette, ex *boardExtraState, hideClosed bool) {
	visibleCols := boardColumns
	if hideClosed {
		visibleCols = boardColumns[:4]
	}
	availW := float32(960)
	if c := myui.Current(); c != nil {
		if sz := c.Size().Peek(); sz.Width > 0 {
			railW := float32(76)
			if sz.Width < 640 {
				railW = 68
			}
			availW = max(240, sz.Width-railW-boardPadX*2)
		}
	}
	laneWidth := boardLaneWidth(availW, len(boardColumns))

	myui.Box().
		Label("board-kanban").
		Style(
			style.Grow(1),
			style.MinHeight(0),
			style.Height(style.Percent(100)),
			style.MinWidth(0),
			style.Overflow(style.ScrollX),
			style.Padding(16, boardPadX, 16, boardPadX),
		).
		Children(func() {
			myui.Row().
				Style(
					style.Height(style.Percent(100)),
					style.MinHeight(0),
					style.Gap(boardLaneGap),
					style.Align(style.Stretch),
				).
				Children(func() {
					for _, colSpec := range visibleCols {
						col := colSpec
						colStatus := col.Status
						myui.Column().
							Label("board-col-"+string(colStatus)).
							Style(
								style.Width(laneWidth),
								style.MinWidth(laneWidth),
								style.MaxWidth(laneWidth),
								style.NoShrink(true),
								style.MinHeight(0),
								style.Height(style.Percent(100)),
								style.Radius(components.DefaultRadii.XL),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(style.Transparent),
								style.Padding(10),
								style.Gap(6),
							).
							OnDragOver(func(_ boardCardDrag, over bool) {
								w.setBoardPointerHoverLane(s, colStatus, over)
							}).
							OnDrop(func(d boardCardDrag, _ myui.Point) {
								w.clearBoardPointerDrag(s)
								w.MoveOrPlaceIssue(s, d.ID, protocol.IssueStatus(d.From), colStatus, "")
							}).
							Children(func() {
								myui.Dynamic(func() {
									snap := w.snapshotBoardRender(s, ex)
									w.renderBoardKanbanLaneHeader(s, p, col, snap)
								})
								persistentScroll(p, s, "board:lane:"+string(colStatus), func() {
									snap := w.snapshotBoardRender(s, ex)
									w.renderBoardKanbanLaneCards(s, p, col, visibleCols, snap)
								})
							})
					}
				})
		})
}
