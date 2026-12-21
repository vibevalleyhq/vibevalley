package sessions

import (
	"fmt"
	"strings"

	myterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

type sessionsSnapshot struct {
	Slice          *protocol.SessionsSlice
	AllSessions    []protocol.SessionView
	Sessions       []protocol.SessionView
	Selected       *protocol.SessionView
	SelectedID     string
	ActiveTab      string
	Scope          string
	Sort           string
	ActiveCount    int
	RestingCount   int
	AttentionCount int
	Files          []design.TreeItemNode
	FilePath       string
	Content        string
	OldContent     string
}

func (pg *Page) snapshotSessions(s *state.App) sessionsSnapshot {
	slice := s.Bridge.Sessions()
	allSessions := slice.Sessions
	pg.mu.RLock()
	selID := pg.SelectedSessionID
	if subID := strings.TrimPrefix(strings.TrimSpace(s.SubRoute), "/"); subID != "" {
		selID = subID
	}
	activeTab := pg.SessionTab
	scope := pg.SessionScope
	sortMode := pg.SessionSort
	files := pg.WorkspaceFiles
	filePath := pg.ViewerFilePath
	content := pg.ViewerContent
	oldContent := pg.ViewerOldContent
	pg.mu.RUnlock()

	if scope == "" {
		scope = "all"
	}
	if sortMode == "" {
		sortMode = "recent"
	}
	query := ""
	if pg.SessionSearch != nil {
		query = strings.TrimSpace(strings.ToLower(pg.SessionSearch.Get()))
	}
	activeCount, restingCount := 0, 0
	attentionCount := 0
	sessions := make([]protocol.SessionView, 0, len(allSessions))
	for _, sess := range allSessions {
		isActive := isSessionActive(sess)
		isAttention := pg.isSessionAttention(sess)
		if isActive {
			activeCount++
		}
		resting := sess.Phase.Tag == protocol.PhaseKindResting
		if resting {
			restingCount++
		}
		if isAttention {
			attentionCount++
		}
		if scope == "resting" && !resting {
			continue
		}
		if scope == "active" && !isActive {
			continue
		}
		if scope == "attention" && !isAttention {
			continue
		}
		if query != "" {
			haystack := strings.ToLower(sess.Name + " " + string(sess.Id) + " " + sess.Runtime + " " + sess.Brief + " " + sessionProjectName(sess))
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		sessions = append(sessions, sess)
	}
	pg.sortSessions(sessions, sortMode)

	var selected *protocol.SessionView
	for i := range sessions {
		if string(sessions[i].Id) == selID {
			selected = &sessions[i]
			break
		}
	}
	if selected == nil && (scope != "all" || query != "") {
		selID = ""
	}
	if selected == nil && len(sessions) > 0 && (s.SubRoute == "" || scope != "all" || query != "") {
		selected = &sessions[0]
		selID = string(selected.Id)
	}
	return sessionsSnapshot{
		Slice:          slice,
		AllSessions:    allSessions,
		Sessions:       sessions,
		Selected:       selected,
		SelectedID:     selID,
		ActiveTab:      activeTab,
		Scope:          scope,
		Sort:           sortMode,
		ActiveCount:    activeCount,
		RestingCount:   restingCount,
		AttentionCount: attentionCount,
		Files:          files,
		FilePath:       filePath,
		Content:        content,
		OldContent:     oldContent,
	}
}

// Render mounts the Sessions route inside the Shell main content pane.
func (pg *Page) Render(s *state.App) {
	p := s.Env.Palette
	snapFn := func() sessionsSnapshot { return pg.snapshotSessions(s) }

	myui.Watch(func() string {
		s.TrackSlices(protocol.SliceMaskSessions)
		return snapFn().SelectedID
	}, func(sid, _ string) {
		if sid != "" {
			pg.ensureSessionLoaded(s, sid)
		}
	})

	myui.Column().
		Label("sessions-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				s.TrackSlices(protocol.SliceMaskSessions)
				snap := snapFn()
				design.Toolbar(p, func() {
					design.Text(locales.SessionsSessions(), design.RoleHeading, p, style.SingleLine(true))
					design.CountPill(fmt.Sprintf("%d", len(snap.Sessions)), false, p)
					tone := design.TagToneNeutral
					if snap.ActiveCount > 0 {
						tone = design.TagToneOk
					}
					design.Tag(fmt.Sprintf("%d %s", snap.ActiveCount, locales.SessionsActive()), tone, p)
				}, func() {
					// Preserve exact TestLabels ("Trajectory", "Terminal", "Files", "Diff Review")
					// so views_test.go passes seamlessly in both Chinese and English locales.
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "trajectory", Label: locales.SessionsTrajectory(), TestLabel: "Trajectory"},
						{ID: "terminal", Label: locales.CommonTerminal(), TestLabel: "Terminal"},
						{ID: "files", Label: locales.CommonFiles(), TestLabel: "Files"},
						{ID: "diff", Label: locales.SessionsDiffReview(), TestLabel: "Diff Review"},
					}, snap.ActiveTab, func(next string) {
						pg.mu.Lock()
						pg.SessionTab = next
						pg.mu.Unlock()
						s.Bump()
					}, p)

					design.IconButton("sidebarRight", locales.SessionsSplitTerminal(), s.SplitPaneOpen, p).OnClick(func() {
						if s.OnOpenTerminal != nil {
							s.OnOpenTerminal("")
						}
					})
				})
			})

			myui.Row().
				Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Overflow(style.Clip)).
				Children(func() {
					pg.renderRunsSidebar(p, s, snapFn)

					myui.Column().
						Label("sessions-detail").
						Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100))).
						Children(func() {
							s.PersistentScroll(p, "sessions:detail", func() {
								s.TrackSlices(protocol.SliceMaskSessions)
								snap := snapFn()
								myui.Column().Style(style.Width(style.Percent(100)), style.Padding(16), style.Gap(12)).Children(func() {
									switch snap.ActiveTab {
									case "terminal":
										pg.renderSplitTerminalView(s, p)
									case "files":
										myui.Row().Style(style.Grow(1), style.Gap(12)).Children(func() {
											myui.Column().Style(
												style.Width(240),
												style.NoShrink(true),
												style.Background(p.Side),
												style.BorderWidth(1),
												style.BorderColor(p.ShellBorder),
												style.Radius(10),
												style.Padding(8),
											).Children(func() {
												design.TreeView(p, snap.Files, pg.SelectedFileID, func(id string) {
													pg.mu.Lock()
													pg.ViewerFilePath = id
													pg.ViewerContent = sampleFileSource(id)
													pg.mu.Unlock()
													s.Bump()
												})
											})
											design.ViewerSurface(p, pg.ViewerState, design.ViewerSurfaceOptions{
												FilePath:    snap.FilePath,
												Language:    design.DetectCodeLanguage(snap.FilePath),
												Content:     snap.Content,
												OldContent:  snap.OldContent,
												DiffLines:   design.ComputeLineDiff(snap.OldContent, snap.Content),
												LayoutCache: s.Env.LayoutCache,
												Highlight:   design.ShikiHighlight,
												Width:       560,
											})
										})
									case "diff":
										design.ViewerSurface(p, pg.ViewerState, design.ViewerSurfaceOptions{
											FilePath:    snap.FilePath,
											Language:    design.DetectCodeLanguage(snap.FilePath),
											Content:     snap.Content,
											OldContent:  snap.OldContent,
											DiffLines:   design.ComputeLineDiff(snap.OldContent, snap.Content),
											LayoutCache: s.Env.LayoutCache,
											Highlight:   design.ShikiHighlight,
											Width:       720,
										})
									default:
										pg.renderSessionTrajectory(p, s, snap.Selected)
									}
								})
							})
						})
				})

			pg.renderSessionDialogs(p, s, snapFn)
		})
}

// RenderSplitPane renders the right-hand split pane (GPU Terminal or File/Diff Viewer).
// Uses DynamicOn for the terminal mode so the interactive Ghostty terminal view stays
// mounted across unrelated s.Bump() ticks.
func (pg *Page) RenderSplitPane(s *state.App) {
	p := s.Env.Palette

	myui.Column().
		Label("workbench-split-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				_ = s.Store.Rev.Get()
				pg.mu.RLock()
				mode := pg.SplitMode
				pg.mu.RUnlock()
				design.Toolbar(p, func() {
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "terminal", Label: locales.CommonTerminal(), TestLabel: "Terminal", Icon: "terminal"},
						{ID: "viewer", Label: locales.RegistryViewer(), TestLabel: "Viewer", Icon: "diff"},
					}, mode, func(next string) {
						pg.mu.Lock()
						pg.SplitMode = next
						pg.mu.Unlock()
						s.Bump()
					}, p)
				}, func() {
					design.IconButton("close", locales.RegistryCloseSplitPane(), false, p).OnClick(func() {
						s.SetSplitPaneOpen(false)
						s.Bump()
					})
				})
			})

			myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(10)).Children(func() {
				myui.DynamicOn(func() bool {
					_ = s.Store.Rev.Get()
					pg.mu.RLock()
					isTerm := pg.SplitMode == "terminal"
					pg.mu.RUnlock()
					return isTerm
				}, func(isTerm bool) {
					if isTerm {
						pg.renderSplitTerminalView(s, p)
						return
					}
					myui.Dynamic(func() {
						_ = s.Store.Rev.Get()
						pg.mu.Lock()
						filePath := pg.ViewerFilePath
						content := pg.ViewerContent
						oldContent := pg.ViewerOldContent
						var diffLines []design.DiffLine
						if pg.splitDiffComputed && pg.splitDiffPath == filePath && pg.splitDiffOld == oldContent && pg.splitDiffNew == content {
							diffLines = pg.splitDiffLines
						} else {
							pg.mu.Unlock()
							computed := design.ComputeLineDiff(oldContent, content)
							pg.mu.Lock()
							pg.splitDiffPath = filePath
							pg.splitDiffOld = oldContent
							pg.splitDiffNew = content
							pg.splitDiffLines = computed
							pg.splitDiffComputed = true
							diffLines = computed
						}
						viewerState := pg.ViewerState
						pg.mu.Unlock()
						design.ViewerSurface(p, viewerState, design.ViewerSurfaceOptions{
							FilePath:    filePath,
							Language:    design.DetectCodeLanguage(filePath),
							Content:     content,
							OldContent:  oldContent,
							DiffLines:   diffLines,
							LayoutCache: s.Env.LayoutCache,
							Highlight:   design.ShikiHighlight,
							Width:       396,
						})
					})
				})
			})
		})
}

func sessionPhaseLabel(tag protocol.PhaseKind) string {
	switch tag {
	case protocol.PhaseKindWorking:
		return locales.SessionsWorking()
	case protocol.PhaseKindDone:
		return locales.SessionsDone()
	case protocol.PhaseKindFailed:
		return locales.SessionsFailed()
	case protocol.PhaseKindResting:
		return locales.SessionsResting()
	case protocol.PhaseKindClosed:
		return locales.SessionsClosed()
	default:
		if tag == "" {
			return locales.SessionsReady()
		}
		return string(tag)
	}
}

func sessionPhaseTone(tag protocol.PhaseKind) design.TagTone {
	switch tag {
	case protocol.PhaseKindWorking:
		return design.TagToneInfo
	case protocol.PhaseKindDone:
		return design.TagToneOk
	case protocol.PhaseKindFailed:
		return design.TagToneBad
	case protocol.PhaseKindResting:
		return design.TagToneWait
	default:
		return design.TagToneNeutral
	}
}

func (pg *Page) renderSplitTerminalView(s *state.App, p design.Palette) {
	myui.DynamicOn(func() *workspace.PTYHandle {
		_ = s.Store.Rev.Get()
		h := pg.ensureSplitTerminal(s, p.Terminal)
		if h == nil || h.Terminal() == nil {
			return nil
		}
		return h
	}, func(h *workspace.PTYHandle) {
		if h != nil && h.Terminal() != nil {
			myui.Box().
				Style(
					style.Position(style.Relative),
					style.Grow(1),
					style.MinHeight(0),
					style.Width(style.Percent(100)),
					style.Radius(8),
					style.Background(p.Terminal.Background),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					h.BindViewFocus(myterm.View(h.Terminal()).Style(
						style.Grow(1),
						style.MinHeight(0),
						style.Width(style.Percent(100)),
						style.Height(style.Percent(100)),
					)).Focus()
					workspace.RenderTerminalHoverPill(p, h)
				})
			return
		}
		myui.Dynamic(func() {
			_ = s.Store.Rev.Get()
			cur := pg.ensureSplitTerminal(s, p.Terminal)
			msg := locales.ProjectsStartingTerminal()
			if cur != nil && cur.ErrMsg() != "" {
				msg = cur.ErrMsg()
			}
			myui.Box().Label("Terminal").Style(
				style.Grow(1),
				style.MinHeight(0),
				style.Width(style.Percent(100)),
				style.Padding(12),
				style.Radius(8),
				style.Background(p.Terminal.Background),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).Children(func() {
				design.Text(msg, design.RoleCode, p, style.TextColor(p.Muted))
			})
		})
	})
}
