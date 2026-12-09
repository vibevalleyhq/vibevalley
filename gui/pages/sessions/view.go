package sessions

import (
	"fmt"
	"strings"

	myterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

func trackSessionsSignals(s *shell.Shell) {
	s.TrackRev()
	shell.TrackSeqSig(s.SessionsSeq)
}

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
	AttentionCount int
	Files          []widgets.TreeItemNode
	FilePath       string
	Content        string
	OldContent     string
}

func (pg *Page) snapshotSessions(s *shell.Shell) sessionsSnapshot {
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
	activeCount := 0
	attentionCount := 0
	sessions := make([]protocol.SessionView, 0, len(allSessions))
	for _, sess := range allSessions {
		isActive := isSessionActive(sess)
		isAttention := pg.isSessionAttention(sess)
		if isActive {
			activeCount++
		}
		if isAttention {
			attentionCount++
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
	if selected == nil && len(sessions) > 0 {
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
		AttentionCount: attentionCount,
		Files:          files,
		FilePath:       filePath,
		Content:        content,
		OldContent:     oldContent,
	}
}

// Render mounts the Sessions route inside the Shell main content pane.
func (pg *Page) Render(s *shell.Shell) {
	p := s.Env.Palette
	snapFn := func() sessionsSnapshot { return pg.snapshotSessions(s) }

	myui.Effect(func() {
		trackSessionsSignals(s)
		snap := snapFn()
		if snap.SelectedID != "" {
			pg.ensureSessionLoaded(s, snap.SelectedID)
		}
	})

	myui.Column().
		Label("sessions-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				trackSessionsSignals(s)
				snap := snapFn()
				components.Toolbar(p, func() {
					myui.Text(locales.SessionsSessions()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					ui.CountPill(len(snap.Sessions), p)
					if snap.ActiveCount > 0 {
						components.Tag(fmt.Sprintf("%d %s", snap.ActiveCount, locales.SessionsActive()), components.TagToneOk, p)
					}
				}, func() {
					// Preserve exact TestLabels ("Trajectory", "Terminal", "Files", "Diff Review")
					// so views_test.go passes seamlessly in both Chinese and English locales.
					ui.SegmentedTabs([]ui.LabeledSegment{
						{ID: "trajectory", Display: locales.SessionsTrajectory(), TestLabel: "Trajectory"},
						{ID: "terminal", Display: locales.CommonTerminal(), TestLabel: "Terminal"},
						{ID: "files", Display: locales.CommonFiles(), TestLabel: "Files"},
						{ID: "diff", Display: locales.SessionsDiffReview(), TestLabel: "Diff Review"},
					}, snap.ActiveTab, false, func(next string) {
						pg.mu.Lock()
						pg.SessionTab = next
						pg.mu.Unlock()
						s.Bump()
					}, p)

					components.IconButton("sidebarRight", locales.SessionsSplitTerminal(), s.SplitPaneOpen, p).OnClick(func() {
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
								trackSessionsSignals(s)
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
												widgets.TreeView(p, snap.Files, pg.SelectedFileID, func(id string) {
													pg.mu.Lock()
													pg.ViewerFilePath = id
													pg.ViewerContent = sampleFileSource(id)
													pg.mu.Unlock()
													s.Bump()
												})
											})
											surfaces.ViewerSurface(p, pg.ViewerState, surfaces.ViewerSurfaceOptions{
												FilePath:    snap.FilePath,
												Language:    ui.DetectCodeLanguage(snap.FilePath),
												Content:     snap.Content,
												OldContent:  snap.OldContent,
												DiffLines:   widgets.ComputeLineDiff(snap.OldContent, snap.Content),
												LayoutCache: s.Env.LayoutCache,
												Highlight:   widgets.ShikiHighlight,
												Width:       560,
											})
										})
									case "diff":
										surfaces.ViewerSurface(p, pg.ViewerState, surfaces.ViewerSurfaceOptions{
											FilePath:    snap.FilePath,
											Language:    ui.DetectCodeLanguage(snap.FilePath),
											Content:     snap.Content,
											OldContent:  snap.OldContent,
											DiffLines:   widgets.ComputeLineDiff(snap.OldContent, snap.Content),
											LayoutCache: s.Env.LayoutCache,
											Highlight:   widgets.ShikiHighlight,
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
func (pg *Page) RenderSplitPane(s *shell.Shell) {
	p := s.Env.Palette

	myui.Column().
		Label("workbench-split-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				_ = s.Rev.Get()
				pg.mu.RLock()
				mode := pg.SplitMode
				pg.mu.RUnlock()
				components.Toolbar(p, func() {
					ui.SegmentedTabs([]ui.LabeledSegment{
						{ID: "terminal", Display: locales.CommonTerminal(), TestLabel: "Terminal", Icon: "terminal"},
						{ID: "viewer", Display: locales.RegistryViewer(), TestLabel: "Viewer", Icon: "diff"},
					}, mode, false, func(next string) {
						pg.mu.Lock()
						pg.SplitMode = next
						pg.mu.Unlock()
						s.Bump()
					}, p)
				}, func() {
					components.IconButton("close", locales.RegistryCloseSplitPane(), false, p).OnClick(func() {
						s.SetSplitPaneOpen(false)
						s.Bump()
					})
				})
			})

			myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(10)).Children(func() {
				myui.DynamicOn(func() bool {
					_ = s.Rev.Get()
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
						_ = s.Rev.Get()
						pg.mu.Lock()
						filePath := pg.ViewerFilePath
						content := pg.ViewerContent
						oldContent := pg.ViewerOldContent
						var diffLines []widgets.DiffLine
						if pg.splitDiffComputed && pg.splitDiffPath == filePath && pg.splitDiffOld == oldContent && pg.splitDiffNew == content {
							diffLines = pg.splitDiffLines
						} else {
							pg.mu.Unlock()
							computed := widgets.ComputeLineDiff(oldContent, content)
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
						surfaces.ViewerSurface(p, viewerState, surfaces.ViewerSurfaceOptions{
							FilePath:    filePath,
							Language:    ui.DetectCodeLanguage(filePath),
							Content:     content,
							OldContent:  oldContent,
							DiffLines:   diffLines,
							LayoutCache: s.Env.LayoutCache,
							Highlight:   widgets.ShikiHighlight,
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

func sessionPhaseTone(tag protocol.PhaseKind) components.TagTone {
	switch tag {
	case protocol.PhaseKindWorking:
		return components.TagToneInfo
	case protocol.PhaseKindDone:
		return components.TagToneOk
	case protocol.PhaseKindFailed:
		return components.TagToneBad
	case protocol.PhaseKindResting:
		return components.TagToneWait
	default:
		return components.TagToneNeutral
	}
}

func (pg *Page) renderSplitTerminalView(s *shell.Shell, p components.Palette) {
	myui.DynamicOn(func() *myterm.Terminal {
		_ = s.Rev.Get()
		h := pg.ensureSplitTerminal(s, p.Terminal)
		if h == nil {
			return nil
		}
		return h.Terminal()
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
			_ = s.Rev.Get()
			h := pg.ensureSplitTerminal(s, p.Terminal)
			msg := locales.ProjectsStartingTerminal()
			if h != nil && h.ErrMsg() != "" {
				msg = h.ErrMsg()
			}
			myui.Box().Label("Terminal").Style(
				style.Grow(1),
				style.MinHeight(0),
				style.Width(style.Percent(100)),
				style.Padding(12),
				style.Radius(6),
				style.Background(p.Terminal.Background),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Text(msg).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			})
		})
	})
}
