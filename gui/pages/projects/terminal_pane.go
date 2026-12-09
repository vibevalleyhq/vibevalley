package projects

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	myterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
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
	resolveActiveTerm := func() (*RepoEntry, string, *shell.PTYHandle) {
		if s != nil {
			shell.TrackSeqSig(s.SessionsSeq)
			shell.TrackSeqSig(s.BoardSeq)
			s.TrackRev()
		}
		if pg.domains != nil && pg.domains.RightHubRev != nil {
			_ = pg.domains.RightHubRev.Get()
		}
		pg.mu.Lock()
		repo := pg.activeRepoLocked()
		var wt string
		if repo != nil {
			wt = repo.ActiveWorktree
			if wt == "" {
				wt = repo.Path
			}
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
		pg.mu.Unlock()
		return repo, activeID, ptyHandle
	}

	myui.Column().
		Label("projects-terminal-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(8), style.Gap(6), style.Background(p.Page)).
		Children(func() {
			// Toolbar reacts to s.Rev/pg.rev independently of the search bar and Ghostty terminal view.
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
						design.StatusDot(6, dotCol)
						design.MiddlePathText(cwd,
							style.Grow(1),
							style.MinWidth(0),
							style.Font(design.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.Overflow(style.Clip),
						)
					})
					myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
						design.IconButton("search", locales.ProjectsSearchTerminal(), ptyHandle != nil && ptyHandle.SearchOpen(), p).
							Label("projects-term-search-toggle").
							OnClick(func() {
								if ptyHandle == nil {
									return
								}
								open := ptyHandle.ToggleSearchOpen()
								if !open {
									ptyHandle.EndSearch()
								}
								pg.bumpDomains(s, DomainRightHub)
							})
						design.ActionButton("Ctrl+C", design.ButtonSecondary, p).
							Label("projects-term-ctrlc").
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() {
								if ptyHandle != nil {
									_ = ptyHandle.WriteInput([]byte{0x03})
								}
							})
						design.ActionButton(locales.ProjectsClear(), design.ButtonSecondary, p).
							Label("projects-term-clear").
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() {
								if ptyHandle != nil && !ptyHandle.ClearScreen() {
									_ = ptyHandle.WriteInput([]byte("clear\r"))
								}
							})
						design.ActionButton(locales.ProjectsRestart(), design.ButtonSecondary, p).
							Label("projects-term-restart").
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() {
								wt := repo.ActiveWorktree
								if wt == "" {
									wt = repo.Path
								}
								pg.mu.Lock()
								pg.closePTYLocked(termID)
								pg.ensurePTYLocked(s, termID, wt, p.Terminal)
								pg.mu.Unlock()
								pg.bumpDomains(s, DomainRightHub)
							})
						design.IconButton("close", locales.CommonClose(), false, p).
							Label("projects-term-close").
							OnClick(func() {
								pg.closeRightTerminal(s, termID)
								pg.mu.Lock()
								if pg.ActiveRightTab == RightTabTerminal {
									pg.ActiveRightTab = RightTabFiles
								}
								pg.mu.Unlock()
								pg.bumpDomains(s, DomainRightHub)
							})
					})
				})
				if ptyHandle != nil {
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
						pg.openFileInPrimarySource(s, repo, rel)
						return true
					})
				}
			})

			// Terminal search bar is mounted via DynamicOn keyed on (termID, open) so TextInput stays retained while open.
			type termSearchKey struct {
				termID string
				open   bool
			}
			myui.DynamicOn(func() termSearchKey {
				repo, termID, ptyHandle := resolveActiveTerm()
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
				if ptyHandle == nil {
					return
				}
				searchSig := ptyHandle.SearchQuery()
				if searchSig == nil {
					return
				}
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
									style.Font(design.DefaultTypography.Mono),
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
								style.Font(design.DefaultTypography.Mono),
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

func renderProjectSourcePane(p design.Palette, _ *shell.Shell, filePath, content, lang, errMsg string) {
	if filePath == "" {
		myui.Column().
			Label("projects-source-pane").
			Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(24)).
			Children(func() {
				design.Icon("file", 22, p.Faint)
				myui.Text(locales.ProjectsSelectAFileFrom()).Style(
					style.Font(design.DefaultTypography.Sans),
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
						design.Icon("file", 13.5, p.Muted)
						myui.Text(filePath).Style(
							style.Font(design.DefaultTypography.Mono),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
						design.PillBadge(lang, p)
					})
					design.IconButton("copy", locales.ProjectsCopySource(), false, p).OnClick(func() {
						platform.ClipboardWrite(content)
					})
				})
			if errMsg != "" {
				myui.Text(errMsg).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Berry))
				return
			}
			design.ScrollContainer(p, func() {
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
