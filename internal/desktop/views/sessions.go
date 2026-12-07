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
	sessions := slice.Sessions

	w.mu.RLock()
	selID := w.SelectedSessionID
	activeTab := w.SessionTab
	files := w.WorkspaceFiles
	filePath := w.ViewerFilePath
	content := w.ViewerContent
	oldContent := w.ViewerOldContent
	w.mu.RUnlock()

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
		Style(style.Grow(1), style.Height(style.Percent(100))).
		Children(func() {
			viewHeader(p, "terminal", "Sessions & Code Review", formatCount(len(sessions))+" active", func() {
				tabs := []struct {
					id    string
					label string
				}{
					{"trajectory", "Trajectory"},
					{"terminal", "Terminal"},
					{"files", "Files"},
					{"diff", "Diff Review"},
				}
				for _, tab := range tabs {
					t := tab
					variant := components.ButtonSecondary
					if activeTab == t.id {
						variant = components.ButtonPrimary
					}
					components.ActionButton(t.label, variant, p).OnClick(func() {
						w.mu.Lock()
						w.SessionTab = t.id
						w.mu.Unlock()
						s.Bump()
					})
				}
				components.ActionButton("Split Terminal", components.ButtonGhost, p).OnClick(func() {
					if s.OnOpenTerminal != nil {
						s.OnOpenTerminal("")
					}
				})
			})

			myui.Row().
				Style(style.Grow(1), style.Overflow(style.Clip)).
				Children(func() {
					// Left session roster
					myui.Column().
						Label("sessions-sidebar").
						Style(
							style.Width(250),
							style.NoShrink(true),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Padding(10),
							style.Gap(8),
							style.Overflow(style.Scroll),
						).
						Children(func() {
							myui.Text("ACTIVE SESSIONS").Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.FontWeight(600),
								style.TextColor(p.Muted),
							)
							if len(sessions) == 0 {
								myui.Text("No active agent sessions yet.").Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.TextColor(p.Faint),
								)
							}
							for i := range sessions {
								sess := sessions[i]
								isSel := string(sess.Id) == selID
								bg := p.Page
								border := p.Line
								if isSel {
									bg = p.Selected
									border = p.Accent
								}
								myui.ButtonBase().
									Label("session-"+string(sess.Id)).
									Style(
										style.Direction(style.Vertical),
										style.Padding(8),
										style.Gap(4),
										style.Radius(components.DefaultRadii.MD),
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
										myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
											name := sess.Name
											if name == "" {
												name = string(sess.Id)
											}
											myui.Text(name).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12.5),
												style.FontWeight(600),
												style.TextColor(p.Ink),
												style.NoWrap(true),
											)
											components.Tag(string(sess.Phase.Tag), sessionPhaseTone(sess.Phase.Tag), p)
										})
										if sess.PhaseText != "" {
											myui.Text(sess.PhaseText).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(11),
												style.TextColor(p.Muted),
												style.NoWrap(true),
											)
										}
										myui.Text(fmt.Sprintf("%s · %d runs", sess.Runtime, sess.Runs)).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
										)
									})
							}

							if len(slice.Machines) > 0 {
								myui.Text("MACHINES").Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(10.5),
									style.FontWeight(600),
									style.TextColor(p.Muted),
								)
								for _, m := range slice.Machines {
									tone := components.TagToneNeutral
									statusLabel := "offline"
									if m.Online {
										tone = components.TagToneOk
										statusLabel = "online"
									}
									myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingY(2)).Children(func() {
										myui.Text(m.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Ink))
										components.Tag(statusLabel, tone, p)
									})
								}
							}
						})

					// Main session detail surface
					myui.Column().
						Label("sessions-detail").
						Style(style.Grow(1), style.Padding(12), style.Gap(10), style.Overflow(style.Scroll)).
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
										style.BorderColor(p.Line),
										style.Radius(components.DefaultRadii.MD),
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
		id    string
		label string
	}{
		{"plan", "1. Plan"},
		{"explore", "2. Explore"},
		{"edit", "3. Edit"},
		{"verify", "4. Verify"},
		{"review", "5. Review"},
		{"land", "6. Land"},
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

	myui.Row().
		Label("trajectory-phases").
		Style(style.Gap(6), style.Align(style.Center)).
		Children(func() {
			for i, ph := range phases {
				tone := components.TagToneNeutral
				if i < activeIdx {
					tone = components.TagToneOk
				} else if i == activeIdx {
					tone = components.TagToneInfo
				}
				components.Tag(ph.label, tone, p)
			}
		})

	mdSource := "## Session Trajectory\n\nReady for agent execution. Select an active session to inspect streaming tool calls, diffs, and verification output.\n"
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
		b.WriteString("- **Runtime**: `")
		b.WriteString(sess.Runtime)
		b.WriteString("`\n")
		b.WriteString(fmt.Sprintf("- **Runs**: %d\n", sess.Runs))
		if sess.PhaseText != "" {
			b.WriteString("- **Current phase**: ")
			b.WriteString(sess.PhaseText)
			b.WriteString("\n")
		}
		if sess.Cwd != nil && *sess.Cwd != "" {
			b.WriteString("- **Workspace**: `")
			b.WriteString(*sess.Cwd)
			b.WriteString("`\n")
		}
		mdSource = b.String()
	}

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
