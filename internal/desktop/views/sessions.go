package views

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/rich"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

func (w *Workbench) renderSessionsView(s *shell.Shell) {
	p := s.Env.Palette
	slice := s.Bridge.Sessions()
	allSessions := slice.Sessions

	w.mu.RLock()
	selID := w.SelectedSessionID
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

	myui.Column().
		Label("sessions-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Single clean 44px Papertrails toolbar matching workspace/runs baseline.
			components.Toolbar(p, func() {
				myui.Text(s.L("运行与会话", "Sessions")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
				countPill(len(sessions), p)
				if activeCount > 0 {
					components.Tag(fmt.Sprintf("%d %s", activeCount, s.L("运行中", "active")), components.TagToneOk, p)
				}
			}, func() {
				// Preserve exact TestLabels ("Trajectory", "Terminal", "Files", "Diff Review")
				// so views_test.go passes seamlessly in both Chinese and English locales.
				segmentedTabs([]labeledSegment{
					{ID: "trajectory", Display: s.L("轨迹", "Trajectory"), TestLabel: "Trajectory"},
					{ID: "terminal", Display: s.L("终端", "Terminal"), TestLabel: "Terminal"},
					{ID: "files", Display: s.L("文件", "Files"), TestLabel: "Files"},
					{ID: "diff", Display: s.L("变更审查", "Diff Review"), TestLabel: "Diff Review"},
				}, activeTab, false, func(next string) {
					w.mu.Lock()
					w.SessionTab = next
					w.mu.Unlock()
					s.Bump()
				}, p)

				components.IconButton("sidebarRight", s.L("分屏终端", "Split Terminal"), s.SplitPaneOpen, p).OnClick(func() {
					if s.OnOpenTerminal != nil {
						s.OnOpenTerminal("")
					}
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
							style.Height(style.Percent(100)),
							style.Background(p.Side),
							style.BorderWidth(0, 1, 0, 0),
							style.BorderColor(p.Line),
							style.Padding(10),
							style.Gap(8),
						).
						Children(func() {
							components.SearchField(w.SessionSearch, s.L("搜索会话或队友...", "Filter sessions..."), p)

							components.SegmentedControlBlock([]components.SegmentedOption{
								{ID: "all", Label: s.L("全部", "All"), Count: len(allSessions)},
								{ID: "active", Label: s.L("运行中", "Active"), Count: activeCount},
							}, scope, func(next string) {
								w.mu.Lock()
								w.SessionScope = next
								w.mu.Unlock()
								s.Bump()
							}, p)

							components.ScrollContainer(p, func() {
								myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
									if len(sessions) == 0 {
										myui.Text(s.L("当前没有运行中的执行会话，随时去工单或频道里派活。", "No active agent sessions yet.")).Style(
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
												if sess.Cwd != nil && *sess.Cwd != "" {
													w.TermSnapshot.CWD = *sess.Cwd
												}
												w.mu.Unlock()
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
																style.FontWeight(600),
																style.TextColor(p.Ink),
																style.NoWrap(true),
															)
															components.Tag(sessionPhaseLabel(s, sess.Phase.Tag), sessionPhaseTone(sess.Phase.Tag), p)
														})
														myui.Text(fmt.Sprintf("%s · %d %s", sess.Runtime, sess.Runs, s.L("轮", "runs"))).Style(
															style.Font(components.DefaultTypography.Mono),
															style.FontSize(10.5),
															style.TextColor(p.Faint),
															style.NoWrap(true),
														)
													})
												})
												if sess.PhaseText != "" {
													myui.Text(sess.PhaseText).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(11.5),
														style.TextColor(p.Muted),
														style.NoWrap(true),
													)
												}
											})
									}

									if len(slice.Machines) > 0 {
										myui.Box().Style(style.Height(6))
										myui.Text(s.L("本机与远端环境", "MACHINES")).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(10.5),
											style.FontWeight(600),
											style.TextColor(p.Faint),
											style.PaddingX(4),
										)
										for _, m := range slice.Machines {
											tone := components.TagToneNeutral
											statusLabel := s.L("离线", "offline")
											dotCol := p.Idle
											if m.Online {
												tone = components.TagToneOk
												statusLabel = s.L("在线", "online")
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
						Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)), style.Padding(16), style.Gap(12), style.Overflow(style.Scroll)).
						Children(func() {
							switch activeTab {
							case "terminal":
								surfaces.TerminalSurface(p, w.TerminalState, &workbenchTermBackend{w: w, s: s})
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
}

func renderSessionTrajectory(p components.Palette, s *shell.Shell, sess *protocol.SessionView) {
	// 6-phase trajectory stepper matching VibeValley's agent execution lifecycle.
	phases := []struct {
		id      string
		labelZh string
		labelEn string
	}{
		{"plan", "1. 规划", "1. Plan"},
		{"explore", "2. 探索", "2. Explore"},
		{"edit", "3. 编码", "3. Edit"},
		{"verify", "4. 验证", "4. Verify"},
		{"review", "5. 审阅", "5. Review"},
		{"land", "6. 落地", "6. Land"},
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
			title := s.L("执行轨迹总览", "Session Trajectory")
			role := "worker"
			sub := s.L("选择左侧会话以查看实时工具调用、代码变更与验证记录。", "Select an active session to inspect streaming tool calls and diffs.")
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
					components.Tag(s.L(ph.labelZh, ph.labelEn), tone, p)
				}
			})
	})

	mdSource := s.L(
		"## 运行轨迹\n\n准备就绪。选中任意执行会话后，这里会实时呈现代理规划、工具调用、代码差异与验收结果。\n",
		"## Session Trajectory\n\nReady for agent execution. Select an active session to inspect streaming tool calls, diffs, and verification output.\n",
	)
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
		b.WriteString("- **" + s.L("运行时", "Runtime") + "**: `")
		b.WriteString(sess.Runtime)
		b.WriteString("`\n")
		b.WriteString(fmt.Sprintf("- **%s**: %d\n", s.L("执行轮次", "Runs"), sess.Runs))
		if sess.PhaseText != "" {
			b.WriteString("- **" + s.L("当前阶段", "Current phase") + "**: ")
			b.WriteString(sess.PhaseText)
			b.WriteString("\n")
		}
		if sess.Cwd != nil && *sess.Cwd != "" {
			b.WriteString("- **" + s.L("工作目录", "Workspace") + "**: `")
			b.WriteString(*sess.Cwd)
			b.WriteString("`\n")
		}
		mdSource = b.String()
	}

	components.Card(p, func() {
		rich.VvMarkdown(p, rich.VvMarkdownProps{
			Source:      mdSource,
			Mentions:    true,
			AllowGenUI:  true,
			AllowWidget: true,
			Width:       680,
			Highlight:   widgets.ShikiHighlight,
			Cache:       s.Env.LayoutCache,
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
		})
	})
}

func sessionPhaseLabel(s *shell.Shell, tag protocol.PhaseKind) string {
	switch tag {
	case protocol.PhaseKindWorking:
		return s.L("执行中", "working")
	case protocol.PhaseKindDone:
		return s.L("已完成", "done")
	case protocol.PhaseKindFailed:
		return s.L("失败", "failed")
	case protocol.PhaseKindResting:
		return s.L("待命", "resting")
	case protocol.PhaseKindClosed:
		return s.L("已关闭", "closed")
	default:
		if tag == "" {
			return s.L("就绪", "ready")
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

type workbenchTermBackend struct {
	w *Workbench
	s *shell.Shell
}

func (b *workbenchTermBackend) Snapshot() surfaces.TerminalSnapshot {
	b.w.mu.RLock()
	defer b.w.mu.RUnlock()
	return b.w.TermSnapshot
}

func (b *workbenchTermBackend) WriteInput(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	b.w.mu.Lock()
	snap := &b.w.TermSnapshot
	if snap.Cols > 0 && snap.Rows > 0 && len(snap.Cells) == snap.Cols*snap.Rows {
		for _, ch := range string(data) {
			if ch == '\r' || ch == '\n' {
				if snap.CursorRow+1 < snap.Rows {
					snap.CursorRow++
					snap.CursorCol = 0
				}
				continue
			}
			if snap.CursorRow < snap.Rows && snap.CursorCol < snap.Cols {
				snap.Cells[snap.CursorRow*snap.Cols+snap.CursorCol] = surfaces.TerminalCell{Text: string(ch)}
				snap.CursorCol++
			}
		}
	}
	b.w.mu.Unlock()
	if b.s != nil {
		b.s.Bump()
	}
	return nil
}

func (b *workbenchTermBackend) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	b.w.mu.Lock()
	if b.w.TermSnapshot.Cols != cols || b.w.TermSnapshot.Rows != rows {
		b.w.TermSnapshot.Cols = cols
		b.w.TermSnapshot.Rows = rows
		b.w.TermSnapshot.Cells = make([]surfaces.TerminalCell, cols*rows)
	}
	b.w.mu.Unlock()
	return nil
}

func defaultTerminalSnapshot() surfaces.TerminalSnapshot {
	cols, rows := 80, 24
	cells := make([]surfaces.TerminalCell, cols*rows)
	lines := []string{
		"vibevalley@local ~/vibevalley-dev % CGO_ENABLED=0 go test ./...",
		"ok  vibevalley.dev/vibevalley/internal/desktop/shell   0.42s",
		"ok  vibevalley.dev/vibevalley/internal/desktop/vdp     0.85s",
		"vibevalley@local ~/vibevalley-dev % ",
	}
	for r, line := range lines {
		for c, ch := range line {
			if c >= cols {
				break
			}
			cells[r*cols+c] = surfaces.TerminalCell{Text: string(ch)}
		}
	}
	return surfaces.TerminalSnapshot{
		Cols:        cols,
		Rows:        rows,
		Cells:       cells,
		CursorRow:   len(lines) - 1,
		CursorCol:   len(lines[len(lines)-1]),
		CursorShow:  true,
		CursorStyle: surfaces.CursorBlock,
		Title:       "zsh — vibevalley",
		CWD:         "~/vibevalley-dev",
	}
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
