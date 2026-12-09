package views

import (
	"fmt"
	"strings"
	"vibevalley.dev/vibevalley/locales"

	myterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/rich"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

func (w *Workbench) renderSessionsView(s *shell.Shell) {
	p := s.Env.Palette
	snapshotSessions := func() (*protocol.SessionsSlice, []protocol.SessionView, []protocol.SessionView, *protocol.SessionView, string, string, string, int, []widgets.TreeItemNode, string, string, string) {
		slice := s.Bridge.Sessions()
		allSessions := slice.Sessions
		w.mu.RLock()
		selID := w.SelectedSessionID
		if subID := strings.TrimPrefix(strings.TrimSpace(s.SubRoute), "/"); subID != "" {
			selID = subID
		}
		activeTab := w.SessionTab
		scope := w.SessionScope
		files := w.WorkspaceFiles
		filePath := w.ViewerFilePath
		content := w.ViewerContent
		oldContent := w.ViewerOldContent
		w.mu.RUnlock()
		if scope == "" {
			scope = "all"
		}
		query := ""
		if w.SessionSearch != nil {
			query = strings.TrimSpace(strings.ToLower(w.SessionSearch.Get()))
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
				// Single clean 44px Papertrails toolbar matching workspace/runs baseline.
				components.Toolbar(p, func() {
					myui.Text(locales.SessionsSessions()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					countPill(len(sessions), p)
					if activeCount > 0 {
						components.Tag(fmt.Sprintf("%d %s", activeCount, locales.SessionsActive()), components.TagToneOk, p)
					}
				}, func() {
					// Preserve exact TestLabels ("Trajectory", "Terminal", "Files", "Diff Review")
					// so views_test.go passes seamlessly in both Chinese and English locales.
					segmentedTabs([]labeledSegment{
						{ID: "trajectory", Display: locales.SessionsTrajectory(), TestLabel: "Trajectory"},
						{ID: "terminal", Display: locales.CommonTerminal(), TestLabel: "Terminal"},
						{ID: "files", Display: locales.CommonFiles(), TestLabel: "Files"},
						{ID: "diff", Display: locales.SessionsDiffReview(), TestLabel: "Diff Review"},
					}, activeTab, false, func(next string) {
						w.mu.Lock()
						w.SessionTab = next
						w.mu.Unlock()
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
					// Left Papertrails session roster sidebar (260px, warm p.Side)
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
							components.SearchField(w.SessionSearch, locales.SessionsFilterSessions(), p)

							myui.Dynamic(func() {
								trackSessionsSignals(s)
								_, allSessions, _, _, _, _, scope, activeCount, _, _, _, _ := snapshotSessions()
								components.SegmentedControlBlock([]components.SegmentedOption{
									{ID: "all", Label: locales.CommonAll(), Count: len(allSessions)},
									{ID: "active", Label: locales.CommonActive(), Count: activeCount},
								}, scope, func(next string) {
									w.mu.Lock()
									w.SessionScope = next
									w.mu.Unlock()
									s.Bump()
								}, p)
							})

							persistentScroll(p, s, "sessions:sidebar", func() {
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
												w.mu.Lock()
												w.SelectedSessionID = string(sess.Id)
												newCWD := ""
												if sess.Cwd != nil {
													newCWD = strings.TrimSpace(*sess.Cwd)
												}
												if w.SplitTerm != nil && (w.SplitTermSessionID != string(sess.Id) || (newCWD != "" && newCWD != w.SplitTermCWD)) {
													w.SplitTerm.Close()
													w.SplitTerm = nil
													w.SplitTermSessionID = ""
												}
												if newCWD != "" {
													w.SplitTermCWD = newCWD
												}
												w.mu.Unlock()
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
															components.Tag(sessionPhaseLabel(s, sess.Phase.Tag), sessionPhaseTone(sess.Phase.Tag), p)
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

					// Main session detail surface on pure warm paper canvas
					myui.Column().
						Label("sessions-detail").
						Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100))).
						Children(func() {
							persistentScroll(p, s, "sessions:detail", func() {
								trackSessionsSignals(s)
								_, _, _, selected, _, activeTab, _, _, files, filePath, content, oldContent := snapshotSessions()
								myui.Column().Style(style.Width(style.Percent(100)), style.Padding(16), style.Gap(12)).Children(func() {
									switch activeTab {
									case "terminal":
										w.renderSplitTerminalView(s, p)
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
												widgets.TreeView(p, files, w.SelectedFileID, func(id string) {
													w.mu.Lock()
													w.ViewerFilePath = id
													w.ViewerContent = sampleFileSource(id)
													w.mu.Unlock()
													s.Bump()
												})
											})
											surfaces.ViewerSurface(p, w.ViewerState, surfaces.ViewerSurfaceOptions{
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
										surfaces.ViewerSurface(p, w.ViewerState, surfaces.ViewerSurfaceOptions{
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
										renderSessionTrajectory(p, s, selected)
									}
								})
							})
						})
				})
		})
}

func renderSessionTrajectory(p components.Palette, s *shell.Shell, sess *protocol.SessionView) {
	// 6-phase trajectory stepper matching VibeValley's agent execution lifecycle.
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

	// Session summary header card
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
					components.Tag(sessionPhaseLabel(s, sess.Phase.Tag), sessionPhaseTone(sess.Phase.Tag), p)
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
				if strings.HasPrefix(ev.URL, "file://") && s.OnOpenFile != nil {
					if parsed, ok := rich.ParseFileURL(ev.URL); ok {
						line := 0
						if parsed.LineStart != nil {
							line = int(*parsed.LineStart)
						}
						s.OnOpenFile(parsed.Path, line)
					}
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

func sessionPhaseLabel(s *shell.Shell, tag protocol.PhaseKind) string {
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

func (w *Workbench) ensureSplitTerminal(s *shell.Shell, pal components.TerminalPalette) *projectPTYHandle {
	w.mu.Lock()
	h := w.SplitTerm
	cwd := w.SplitTermCWD
	selID := w.SelectedSessionID
	if selID == "" && s != nil {
		if subID := strings.TrimPrefix(strings.TrimSpace(s.SubRoute), "/"); subID != "" {
			selID = subID
		}
	}
	if h != nil && (selID == "" || w.SplitTermSessionID == "" || w.SplitTermSessionID == selID) {
		w.mu.Unlock()
		h.SetTheme(pal)
		return h
	}
	var old *projectPTYHandle
	if h != nil {
		old = h
		w.SplitTerm = nil
		w.SplitTermSessionID = ""
	}
	w.mu.Unlock()
	if old != nil {
		old.Close()
	}

	spawned, _ := SpawnProjectTerminal(cwd, pal, func() {
		if s != nil {
			s.WakeFromBackground()
		}
	})
	w.mu.Lock()
	if w.SplitTerm == nil {
		w.SplitTerm = spawned
		w.SplitTermSessionID = selID
		h = spawned
	} else {
		h = w.SplitTerm
		if spawned != nil {
			spawned.Close()
		}
	}
	w.mu.Unlock()
	return h
}

func (w *Workbench) renderSplitTerminalView(s *shell.Shell, p components.Palette) {
	myui.DynamicOn(func() *myterm.Terminal {
		_ = s.Rev.Get()
		h := w.ensureSplitTerminal(s, p.Terminal)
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
			h := w.ensureSplitTerminal(s, p.Terminal)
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

func defaultWorkspaceTree() []widgets.TreeItemNode {
	return []widgets.TreeItemNode{
		{
			ID: "internal/desktop", Label: "internal/desktop", Icon: "folder",
			Children: []widgets.TreeItemNode{
				{ID: "internal/desktop/platform/platform.go", Label: "platform.go", Icon: "file"},
				{ID: "internal/desktop/bridge/bridge.go", Label: "bridge.go", Icon: "file"},
				{ID: "internal/desktop/shell/shell.go", Label: "shell.go", Icon: "file"},
				{ID: "internal/desktop/vdp/vdp.go", Label: "vdp.go", Icon: "file"},
			},
		},
		{
			ID: "cmd/vibevalley", Label: "cmd/vibevalley", Icon: "folder",
			Children: []widgets.TreeItemNode{
				{ID: "cmd/vibevalley/main.go", Label: "main.go", Icon: "file"},
			},
		},
	}
}

func sampleFileSource(path string) string {
	return fmt.Sprintf("// File: %s\npackage desktop\n\n// Pure-Go native MyGo desktop workbench.\nfunc Ready() bool {\n\treturn true\n}\n", path)
}
