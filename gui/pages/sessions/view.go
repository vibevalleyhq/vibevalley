package sessions

import (
	"fmt"
	"strings"

	myterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/rich"
	"vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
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

// Render mounts the Sessions route inside the Shell main content pane.
func (pg *Page) Render(s *shell.Shell) {
	p := s.Env.Palette
	snapshotSessions := func() (*protocol.SessionsSlice, []protocol.SessionView, []protocol.SessionView, *protocol.SessionView, string, string, string, int, []widgets.TreeItemNode, string, string, string) {
		slice := s.Bridge.Sessions()
		allSessions := slice.Sessions
		pg.mu.RLock()
		selID := pg.SelectedSessionID
		if subID := strings.TrimPrefix(strings.TrimSpace(s.SubRoute), "/"); subID != "" {
			selID = subID
		}
		activeTab := pg.SessionTab
		scope := pg.SessionScope
		files := pg.WorkspaceFiles
		filePath := pg.ViewerFilePath
		content := pg.ViewerContent
		oldContent := pg.ViewerOldContent
		pg.mu.RUnlock()
		if scope == "" {
			scope = "all"
		}
		query := ""
		if pg.SessionSearch != nil {
			query = strings.TrimSpace(strings.ToLower(pg.SessionSearch.Get()))
		}
		activeCount := 0
		sessions := make([]protocol.SessionView, 0, len(allSessions))
		for _, sess := range allSessions {
			isActive := sess.Phase.Tag == protocol.PhaseKindWorking || sess.Phase.Tag == protocol.PhaseKindResting
			if isActive {
				activeCount++
			}
			if scope == "active" && !isActive {
				continue
			}
			if query != "" {
				name := strings.ToLower(sess.Name + " " + string(sess.Id) + " " + sess.Runtime + " " + sess.Brief)
				if !strings.Contains(name, query) {
					continue
				}
			}
			sessions = append(sessions, sess)
		}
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
		return slice, allSessions, sessions, selected, selID, activeTab, scope, activeCount, files, filePath, content, oldContent
	}

	myui.Column().
		Label("sessions-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				trackSessionsSignals(s)
				_, _, sessions, _, _, activeTab, _, activeCount, _, _, _, _ := snapshotSessions()
				components.Toolbar(p, func() {
					myui.Text(locales.SessionsSessions()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					ui.CountPill(len(sessions), p)
					if activeCount > 0 {
						components.Tag(fmt.Sprintf("%d %s", activeCount, locales.SessionsActive()), components.TagToneOk, p)
					}
				}, func() {
					// Preserve exact TestLabels ("Trajectory", "Terminal", "Files", "Diff Review")
					// so views_test.go passes seamlessly in both Chinese and English locales.
					ui.SegmentedTabs([]ui.LabeledSegment{
						{ID: "trajectory", Display: locales.SessionsTrajectory(), TestLabel: "Trajectory"},
						{ID: "terminal", Display: locales.CommonTerminal(), TestLabel: "Terminal"},
						{ID: "files", Display: locales.CommonFiles(), TestLabel: "Files"},
						{ID: "diff", Display: locales.SessionsDiffReview(), TestLabel: "Diff Review"},
					}, activeTab, false, func(next string) {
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
					myui.Column().
						Label("sessions-sidebar").
						Style(
							style.Width(260),
							style.NoShrink(true),
							style.MinHeight(0),
							style.Height(style.Percent(100)),
							style.Background(p.Side),
							style.BorderWidth(0, 1, 0, 0),
							style.BorderColor(p.Line),
							style.Padding(10),
							style.Gap(8),
						).
						Children(func() {
							components.SearchField(pg.SessionSearch, locales.SessionsFilterSessions(), p)

							myui.Dynamic(func() {
								trackSessionsSignals(s)
								_, allSessions, _, _, _, _, scope, activeCount, _, _, _, _ := snapshotSessions()
								components.SegmentedControlBlock([]components.SegmentedOption{
									{ID: "all", Label: locales.CommonAll(), Count: len(allSessions)},
									{ID: "active", Label: locales.CommonActive(), Count: activeCount},
								}, scope, func(next string) {
									pg.mu.Lock()
									pg.SessionScope = next
									pg.mu.Unlock()
									s.Bump()
								}, p)
							})

							s.PersistentScroll(p, "sessions:sidebar", func() {
								trackSessionsSignals(s)
								slice, _, sessions, _, selID, _, _, _, _, _, _, _ := snapshotSessions()
								myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
									if len(sessions) == 0 {
										myui.Text(locales.SessionsNoActiveAgentSessions()).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.TextColor(p.Faint),
											style.Padding(8),
										)
									}
									for i := range sessions {
										sess := sessions[i]
										isSel := string(sess.Id) == selID
										bg := p.Elevated
										border := p.Line
										if isSel {
											bg = p.Selected
											border = p.Accent
										}
										myui.ButtonBase().
											Label("session-"+string(sess.Id)).
											Style(
												style.Direction(style.Vertical),
												style.Align(style.Start),
												style.Width(style.Percent(100)),
												style.Padding(9, 10, 9, 10),
												style.Gap(5),
												style.Radius(components.DefaultRadii.LG),
												style.Background(bg),
												style.BorderWidth(1),
												style.BorderColor(border),
												style.Cursor(style.CursorPointer),
												style.Hover(style.Background(p.Hover)),
											).
											OnClick(func() {
												pg.mu.Lock()
												pg.SelectedSessionID = string(sess.Id)
												newCWD := ""
												if sess.Cwd != nil {
													newCWD = strings.TrimSpace(*sess.Cwd)
												}
												var old *shell.PTYHandle
												if pg.SplitTerm != nil && (pg.SplitTermSessionID != string(sess.Id) || (newCWD != "" && newCWD != pg.SplitTermCWD)) {
													old = pg.SplitTerm
													pg.SplitTerm = nil
													pg.SplitTermSessionID = ""
												}
												if newCWD != "" {
													pg.SplitTermCWD = newCWD
												}
												pg.mu.Unlock()
												if old != nil {
													old.Close()
												}
												s.SubRoute = "/" + string(sess.Id)
												s.Bump()
											}).
											Children(func() {
												name := sess.Name
												if name == "" {
													name = string(sess.Id)
												}
												myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
													components.AgentAvatar(name, sess.Runtime, 26, p)
													myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
														myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(4)).Children(func() {
															myui.Text(name).Style(
																style.Grow(1),
																style.MinWidth(0),
																style.Font(components.DefaultTypography.Sans),
																style.FontSize(12.5),
																style.FontWeight(500),
																style.TextColor(p.Ink),
																style.SingleLine(true),
															)
															components.Tag(sessionPhaseLabel(sess.Phase.Tag), sessionPhaseTone(sess.Phase.Tag), p)
														})
														myui.Textf("%s · %d %s", sess.Runtime, sess.Runs, locales.SessionsRuns2()).Style(
															style.Font(components.DefaultTypography.Mono),
															style.FontSize(10.5),
															style.TextColor(p.Faint),
															style.SingleLine(true),
														)
													})
												})
												if sess.PhaseText != "" {
													myui.Text(sess.PhaseText).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(11.5),
														style.TextColor(p.Muted),
														style.SingleLine(true),
													)
												}
											})
									}

									if len(slice.Machines) > 0 {
										myui.Box().Style(style.Height(6))
										myui.Text(locales.SessionsMachines()).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(10.5),
											style.FontWeight(500),
											style.TextColor(p.Faint),
											style.PaddingX(4),
										)
										for _, m := range slice.Machines {
											tone := components.TagToneNeutral
											statusLabel := locales.SessionsOffline()
											dotCol := p.Idle
											if m.Online {
												tone = components.TagToneOk
												statusLabel = locales.SessionsOnline()
												dotCol = p.Leaf
											}
											myui.Row().Style(
												style.Width(style.Percent(100)),
												style.Padding(6, 8, 6, 8),
												style.Align(style.Center),
												style.Justify(style.SpaceBetween),
												style.Radius(7),
												style.Background(p.Card),
												style.BorderWidth(1),
												style.BorderColor(p.ShellBorder),
											).Children(func() {
												myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
													components.StatusDot(6, dotCol)
													myui.Text(m.Name).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(12),
														style.FontWeight(500),
														style.TextColor(p.Ink),
													)
												})
												components.Tag(statusLabel, tone, p)
											})
										}
									}
								})
							})
						})

					myui.Column().
						Label("sessions-detail").
						Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100))).
						Children(func() {
							s.PersistentScroll(p, "sessions:detail", func() {
								trackSessionsSignals(s)
								_, _, _, selected, _, activeTab, _, _, files, filePath, content, oldContent := snapshotSessions()
								myui.Column().Style(style.Width(style.Percent(100)), style.Padding(16), style.Gap(12)).Children(func() {
									switch activeTab {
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
												widgets.TreeView(p, files, pg.SelectedFileID, func(id string) {
													pg.mu.Lock()
													pg.ViewerFilePath = id
													pg.ViewerContent = sampleFileSource(id)
													pg.mu.Unlock()
													s.Bump()
												})
											})
											surfaces.ViewerSurface(p, pg.ViewerState, surfaces.ViewerSurfaceOptions{
												FilePath:    filePath,
												Language:    "go",
												Content:     content,
												OldContent:  oldContent,
												DiffLines:   widgets.ComputeLineDiff(oldContent, content),
												LayoutCache: s.Env.LayoutCache,
												Highlight:   widgets.ShikiHighlight,
												Width:       560,
											})
										})
									case "diff":
										surfaces.ViewerSurface(p, pg.ViewerState, surfaces.ViewerSurfaceOptions{
											FilePath:    filePath,
											Language:    "go",
											Content:     content,
											OldContent:  oldContent,
											DiffLines:   widgets.ComputeLineDiff(oldContent, content),
											LayoutCache: s.Env.LayoutCache,
											Highlight:   widgets.ShikiHighlight,
											Width:       720,
										})
									default:
										pg.renderSessionTrajectory(p, s, selected)
									}
								})
							})
						})
				})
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

func (pg *Page) renderSessionTrajectory(p components.Palette, s *shell.Shell, sess *protocol.SessionView) {
	phases := []struct {
		id      string
		labelFn func() string
	}{
		{"plan", locales.SessionsPhasePlan},
		{"explore", locales.SessionsPhaseExplore},
		{"edit", locales.SessionsPhaseEdit},
		{"verify", locales.SessionsPhaseVerify},
		{"review", locales.SessionsPhaseReview},
		{"land", locales.SessionsPhaseLand},
	}

	activeIdx := 2
	if sess != nil {
		switch sess.Phase.Tag {
		case protocol.PhaseKindDone:
			activeIdx = 5
		case protocol.PhaseKindFailed:
			activeIdx = 3
		case protocol.PhaseKindResting, protocol.PhaseKindClosed:
			activeIdx = 4
		}
	}

	components.Card(p, func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(10)).Children(func() {
			title := locales.SessionsSessionTrajectory()
			role := "worker"
			sub := locales.SessionsSelectAnActiveSession()
			if sess != nil {
				if sess.Name != "" {
					title = sess.Name
				} else {
					title = string(sess.Id)
				}
				role = sess.Runtime
				if sess.PhaseText != "" {
					sub = sess.PhaseText
				} else if sess.Brief != "" {
					sub = sess.Brief
				}
			}
			myui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
				components.AgentAvatar(title, role, 34, p)
				myui.Column().Style(style.Gap(2)).Children(func() {
					myui.Text(title).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(14.5),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
					myui.Text(sub).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Muted),
					)
				})
			})
			if sess != nil {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.PillBadge(sess.Runtime, p)
					components.Tag(sessionPhaseLabel(sess.Phase.Tag), sessionPhaseTone(sess.Phase.Tag), p)
				})
			}
		})

		myui.Row().
			Label("trajectory-phases").
			Style(style.Gap(6), style.Align(style.Center), style.PaddingTop(4)).
			Children(func() {
				for i, ph := range phases {
					tone := components.TagToneNeutral
					if i < activeIdx {
						tone = components.TagToneOk
					} else if i == activeIdx {
						tone = components.TagToneInfo
					}
					components.Tag(ph.labelFn(), tone, p)
				}
			})
	})

	mdSource := locales.SessionsSessionTrajectoryReadyFor()
	if sess != nil {
		var b strings.Builder
		b.WriteString("## ")
		if sess.Name != "" {
			b.WriteString(sess.Name)
		} else {
			b.WriteString(string(sess.Id))
		}
		b.WriteString("\n\n")
		if sess.Brief != "" {
			b.WriteString(sess.Brief)
			b.WriteString("\n\n")
		}
		b.WriteString("- **" + locales.SessionsRuntime() + "**: `")
		b.WriteString(sess.Runtime)
		b.WriteString("`\n")
		b.WriteString(fmt.Sprintf("- **%s**: %d\n", locales.SessionsRuns(), sess.Runs))
		if sess.PhaseText != "" {
			b.WriteString("- **" + locales.SessionsCurrentPhase() + "**: ")
			b.WriteString(sess.PhaseText)
			b.WriteString("\n")
		}
		if sess.Cwd != nil && *sess.Cwd != "" {
			b.WriteString("- **" + locales.SessionsWorkspace() + "**: `")
			b.WriteString(*sess.Cwd)
			b.WriteString("`\n")
		}
		mdSource = b.String()
	}

	cacheKey := "session-detail:empty"
	if sess != nil {
		cacheKey = "session-detail:" + string(sess.Id)
	}
	components.Card(p, func() {
		rich.VvMarkdown(p, rich.VvMarkdownProps{
			Source:       mdSource,
			Mentions:     true,
			AllowGenUI:   true,
			AllowWidget:  true,
			Width:        680,
			StreamEngine: rich.CachedStreamEngine(cacheKey, true, true),
			Highlight:    widgets.ShikiHighlight,
			Cache:        s.Env.LayoutCache,
			OnIssuePress: func(_ rich.VvIssuePressEvent) {
				s.Navigate(string(shell.RouteBoard))
			},
			OnNotePress: func(ev rich.VvNotePressEvent) {
				s.Navigate(string(shell.RouteNotes) + "/" + ev.ID)
			},
			OnLinkPress: func(ev rich.VvLinkPressEvent) {
				if pg.OnOpenMarkdownLink != nil {
					pg.OnOpenMarkdownLink(s, ev.URL)
				}
			},
			OnCodeCopy: func(code string) {
				platform.ClipboardWrite(code)
			},
			OnImageCopy: func(raw []byte) {
				_ = platform.ClipboardWriteImage(raw)
			},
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
