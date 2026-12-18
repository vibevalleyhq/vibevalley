package projects

import (
	"fmt"
	"path/filepath"
	"strings"
	"vibevalley.dev/vibevalley/gui/components/rich"

	myterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/syntax"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

func renderProjectTerminalPane(
	p design.Palette,
	s *shell.Shell,
	pg *Page,
) {
	myui.Column().
		Label("projects-terminal-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Terminal.Background)).
		Children(func() {
			bindProjectTerminalLinkSlot(p, s, pg)
			renderProjectTerminalSearchSlot(p, s, pg)
			renderProjectTerminalViewportSlot(p, s, pg)
		})
}

func resolveActiveProjectTerminal(p design.Palette, s *shell.Shell, pg *Page) (*RepoEntry, string, *shell.PTYHandle) {
	if s != nil {
		shell.TrackSeqSig(s.SessionsSeq)
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
	}
	if pg.domains != nil && pg.domains.RightHubRev != nil {
		_ = pg.domains.RightHubRev.Get()
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()

	repo := pg.activeRepoLocked()
	var wt string
	if repo != nil {
		wt = firstNonEmpty(repo.ActiveWorktree, repo.Path)
	}
	if len(pg.RightTerminals) == 0 && repo != nil {
		seq := pg.NextTabSeq
		pg.NextTabSeq++
		tid := fmt.Sprintf("term-%d", seq)
		pg.RightTerminals = append(pg.RightTerminals, RightTerminalTab{
			TermID: tid,
			Title:  fmt.Sprintf("%s %d", shell.ShellDisplayTitle(shell.ResolveLoginShell()), seq),
		})
		pg.ActiveRightTermID = tid
		pg.ensurePTYLocked(s, tid, wt, p.Terminal)
	}
	activeID := pg.ActiveRightTermID
	if activeID == "" && len(pg.RightTerminals) > 0 {
		activeID = pg.RightTerminals[0].TermID
		pg.ActiveRightTermID = activeID
	}
	var ptyHandle *shell.PTYHandle
	if activeID != "" && repo != nil {
		ptyHandle = pg.ensurePTYLocked(s, activeID, wt, p.Terminal)
	}
	return repo, activeID, ptyHandle
}

func bindProjectTerminalLinkSlot(p design.Palette, s *shell.Shell, pg *Page) {
	// Bind terminal link navigation without rendering a redundant top toolbar.
	myui.Dynamic(func() {
		repo, _, ptyHandle := resolveActiveProjectTerminal(p, s, pg)
		if repo == nil || ptyHandle == nil {
			return
		}
		activeRepo := repo
		activeHandle := ptyHandle
		wt := activeRepo.ActiveWorktree
		repoPath := activeRepo.Path
		activeHandle.SetOpenLink(func(link string) bool {
			res, ok := shell.ResolveTerminalFileLink(link, activeHandle.CWD(), wt, repoPath)
			if !ok {
				return false
			}
			if res.IsDir {
				_ = platform.RevealInFileManager(res.AbsPath)
				return true
			}
			pg.openFileInPrimarySource(s, activeRepo, res.TargetWithLine())
			return true
		})
	})
}

func renderProjectTerminalSearchSlot(p design.Palette, s *shell.Shell, pg *Page) {
	// Terminal search bar is mounted via DynamicOn keyed on (termID, open) so TextInput stays retained while open.
	type termSearchKey struct {
		termID string
		open   bool
	}
	myui.DynamicOn(func() termSearchKey {
		repo, termID, ptyHandle := resolveActiveProjectTerminal(p, s, pg)
		if repo == nil || ptyHandle == nil || !ptyHandle.SearchOpen() || ptyHandle.SearchQuery() == nil {
			return termSearchKey{}
		}
		return termSearchKey{termID: termID, open: true}
	}, func(key termSearchKey) {
		if !key.open {
			return
		}
		pg.mu.Lock()
		ptyHandle := pg.PTYs[key.termID]
		pg.mu.Unlock()
		if ptyHandle == nil || ptyHandle.SearchQuery() == nil {
			return
		}
		renderProjectTerminalSearchBar(p, s, pg, ptyHandle, ptyHandle.SearchQuery())
	})
}

func renderProjectTerminalSearchBar(p design.Palette, s *shell.Shell, pg *Page, ptyHandle *shell.PTYHandle, searchSig *myui.Signal[string]) {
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
			inp := design.BareInput(searchSig, p)
			inp.Placeholder(locales.ProjectsSearchTerminal())
			inp.Label("projects-term-search-input")
			inp.Style(style.Grow(1), style.MinWidth(0), style.Height(22), style.FontSize(11.5))
			inp.OnSubmit(func() {
				ptyHandle.Search(searchSig.Peek())
			})
			myui.Dynamic(func() {
				if s != nil {
					s.TrackRev()
				}
				searchSt := ptyHandle.SearchStatus()
				q := searchSig.Get()
				if q != searchSt.Text {
					ptyHandle.Search(q)
				}
				if searchSt.Total > 0 {
					myui.Textf("%d/%d", searchSt.Selected, searchSt.Total).Style(
						design.FontMono(),
						style.FontSize(11),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
				}
			})
			design.CompactIconButton("moveUp", "Previous match", design.CompactToneDefault, p).
				Label("projects-term-search-prev").
				OnClick(func() { ptyHandle.SearchNext() })
			design.CompactIconButton("moveDown", "Next match", design.CompactToneDefault, p).
				Label("projects-term-search-next").
				OnClick(func() { ptyHandle.SearchPrevious() })
			design.IconButton("close", locales.CommonClose(), false, p).
				Label("projects-term-search-close").
				OnClick(func() {
					ptyHandle.SetSearchOpen(false)
					ptyHandle.EndSearch()
					pg.bumpDomains(s, DomainRightHub)
				})
		})
}

func renderProjectTerminalViewportSlot(p design.Palette, s *shell.Shell, pg *Page) {
	// Mount the official Ghostty terminal view via DynamicOn keyed strictly on *myterm.Terminal
	// so unrelated s.MarkDirty() ticks NEVER rebuild the view, drop focus, or clear its draw hook.
	myui.DynamicOn(func() *shell.PTYHandle {
		_, _, ptyHandle := resolveActiveProjectTerminal(p, s, pg)
		if ptyHandle == nil || ptyHandle.Terminal() == nil {
			return nil
		}
		return ptyHandle
	}, func(ptyHandle *shell.PTYHandle) {
		if ptyHandle == nil || ptyHandle.Terminal() == nil {
			renderProjectTerminalFallback(p, s, pg)
			return
		}
		renderProjectTerminalLiveView(p, s, pg, ptyHandle)
	})
}

func renderProjectTerminalLiveView(p design.Palette, s *shell.Shell, pg *Page, ptyHandle *shell.PTYHandle) {
	myui.Box().
		Style(
			style.Position(style.Relative),
			style.Grow(1),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
			style.Background(p.Terminal.Background),
			style.Overflow(style.Clip),
		).
		Children(func() {
			ptyHandle.BindViewFocus(myterm.View(ptyHandle.Terminal()).Style(
				style.Grow(1),
				style.MinHeight(0),
				style.Width(style.Percent(100)),
				style.Height(style.Percent(100)),
			)).Focus()
			shell.RenderTerminalHoverPill(p, ptyHandle)
		})
	renderProjectTerminalImageBarSlot(p, s, pg)
}

func renderProjectTerminalImageBarSlot(p design.Palette, s *shell.Shell, pg *Page) {
	myui.Dynamic(func() {
		if s != nil {
			s.TrackRev()
		}
		repo, _, curHandle := resolveActiveProjectTerminal(p, s, pg)
		if repo == nil || curHandle == nil {
			return
		}
		imgs := shell.ExtractTerminalImageLinks(curHandle.Text(), 4, curHandle.CWD(), repo.ActiveWorktree, repo.Path)
		if len(imgs) == 0 {
			return
		}
		renderProjectTerminalImageBar(p, s, pg, repo, imgs)
	})
}

func renderProjectTerminalImageBar(p design.Palette, s *shell.Shell, pg *Page, activeRepo *RepoEntry, imgs []shell.ResolvedTerminalFile) {
	myui.Row().
		Label("projects-term-image-bar").
		Style(
			style.Width(style.Percent(100)),
			style.Wrap(true),
			style.Align(style.Center),
			style.Gap(5),
			style.Padding(4, 6, 4, 6),
			style.Radius(6),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			design.Icon("media", 12, p.Muted)
			for idx, img := range imgs {
				it := img
				myui.ButtonBase().
					Label(fmt.Sprintf("projects-term-image-chip-%d", idx)).
					Tooltip(it.AbsPath).
					Style(
						style.Direction(style.Horizontal),
						style.Height(22),
						style.PaddingX(7),
						style.Gap(4),
						style.Align(style.Center),
						style.Radius(5),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						pg.openFileInPrimarySource(s, activeRepo, it.AbsPath)
					}).
					Children(func() {
						design.FileIcon(it.AbsPath, false, false, 11.5, p)
						myui.Text(filepath.Base(it.AbsPath)).Style(
							design.FontMono(),
							style.FontSize(10.5),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
					})
			}
		})
}

func renderProjectTerminalFallback(p design.Palette, s *shell.Shell, pg *Page) {
	myui.Dynamic(func() {
		_, _, curHandle := resolveActiveProjectTerminal(p, s, pg)
		statusMsg := locales.ProjectsStartingTerminal()
		if curHandle != nil && curHandle.ErrMsg() != "" {
			statusMsg = curHandle.ErrMsg()
		}
		myui.Box().
			Label("Terminal").
			Style(
				style.Grow(1),
				style.MinHeight(0),
				style.Width(style.Percent(100)),
				style.Padding(12),
				style.Background(p.Terminal.Background),
			).
			Children(func() {
				design.Text(statusMsg, design.RoleCode, p, style.TextColor(p.Muted))
			})
	})
}

func renderProjectSourcePane(p design.Palette, _ *shell.Shell, filePath, content, lang, errMsg string, focusLine int) {
	if filePath == "" {
		myui.Column().
			Label("projects-source-pane").
			Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(24)).
			Children(func() {
				design.Icon("file", 22, p.Faint)
				design.Text(locales.ProjectsSelectAFileFrom(), design.RoleBody, p, style.TextColor(p.Muted))
			})
		return
	}
	if lang == "" {
		lang = syntax.DetectCodeLanguage(filePath)
	}
	myui.Column().
		Label("projects-source-pane").
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
		).
		Children(func() {
			if errMsg != "" {
				myui.Row().
					Style(
						style.Height(28),
						style.Width(style.Percent(100)),
						style.Padding(0, 6, 0, 8),
						style.Gap(6),
						style.Align(style.Center),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).
					Children(func() {
						design.FileIcon(filePath, false, false, 12, p)
						design.Text(filePath, design.RoleCode, p, style.SingleLine(true))
					})
				design.Text(errMsg, design.RoleCode, p, style.TextColor(p.Berry), style.Padding(10, 12, 10, 12))
				return
			}
			markdown := strings.EqualFold(filepath.Ext(filePath), ".md") || strings.EqualFold(filepath.Ext(filePath), ".markdown")
			preview := myui.NewSignal(false)
			myui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Padding(4, 8), style.NoShrink(true)).Children(func() {
				design.Text(locales.ProjectsReadOnly(), design.RoleCaption, p)
				if markdown {
					myui.Dynamic(func() {
						label := locales.ProjectsMarkdownPreview()
						if preview.Get() {
							label = locales.ProjectsSourceText()
						}
						design.ActionButton(label, design.ButtonGhost, p).Label("projects-toggle-markdown").OnClick(func() { preview.Set(!preview.Peek()) })
					})
				}
			})
			myui.Show(preview.Get, func() {
				myui.ScrollView().Label("projects-markdown-reader").Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Padding(14)).Children(func() {
					rich.RenderMarkdown(p, rich.VvMarkdownProps{Source: content, Selectable: true})
				})
			}, func() {
				widgets.CodeBlock(p, widgets.CodeBlockOptions{
					Title:           filePath,
					FilePath:        filePath,
					Language:        lang,
					Code:            content,
					StateKey:        "projects:source:" + filePath,
					Highlight:       syntax.ShikiHighlight,
					ShowLineNumbers: true,
					FocusLine:       focusLine,
					Flush:           true,
					CopyTooltip:     locales.ProjectsCopySource(),
					OnCopy: func(code string) {
						platform.ClipboardWrite(code)
					},
				})
			})
		})
}
