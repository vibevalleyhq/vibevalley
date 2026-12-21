package projects

import (
	"fmt"
	"path/filepath"

	myterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/ide"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
)

func renderProjectTerminalPane(
	p design.Palette,
	s *state.App,
	pg *Page,
) {
	resolveActiveTerm := func() (*RepoEntry, string, *workspace.PTYHandle) {
		if s != nil {
			if s.Store != nil {
				if s.Store.Sessions != nil {
					_ = s.Store.Sessions.Get()
				}
				if s.Store.Board != nil {
					_ = s.Store.Board.Get()
				}
			}
			s.TrackRev()
		}
		if pg.domains != nil && pg.domains.RightHubRev != nil {
			_ = pg.domains.RightHubRev.Get()
		}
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
				Title:  fmt.Sprintf("%s %d", workspace.ShellDisplayTitle(workspace.ResolveLoginShell()), seq),
			})
			pg.ActiveRightTermID = tid
			pg.ensurePTYLocked(s, tid, wt, p.Terminal)
		}
		activeID := pg.ActiveRightTermID
		if activeID == "" && len(pg.RightTerminals) > 0 {
			activeID = pg.RightTerminals[0].TermID
			pg.ActiveRightTermID = activeID
		}
		var ptyHandle *workspace.PTYHandle
		if activeID != "" && repo != nil {
			ptyHandle = pg.ensurePTYLocked(s, activeID, wt, p.Terminal)
		}
		return repo, activeID, ptyHandle
	}

	myui.Column().
		Label("projects-terminal-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Terminal.Background)).
		Children(func() {
			// Bind terminal link navigation without rendering a redundant top toolbar.
			myui.Dynamic(func() {
				repo, _, ptyHandle := resolveActiveTerm()
				if repo == nil || ptyHandle == nil {
					return
				}
				activeRepo := repo
				activeHandle := ptyHandle
				wt := activeRepo.ActiveWorktree
				repoPath := activeRepo.Path
				activeHandle.SetOpenLink(func(link string) bool {
					res, ok := workspace.ResolveTerminalFileLink(link, activeHandle.CWD(), wt, repoPath)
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
				ptyHandle := pg.PTYs[key.termID]
				if ptyHandle == nil {
					return
				}
				searchSig := ptyHandle.SearchQuery()
				if searchSig == nil {
					return
				}
				ide.TerminalSearchBar(p, ide.TerminalSearchBarProps{
					Query: searchSig,
					ReadMatchStatus: func(q string) (int, int) {
						if s != nil {
							s.TrackRev()
						}
						searchSt := ptyHandle.SearchStatus()
						if q != searchSt.Text {
							ptyHandle.Search(q)
						}
						return searchSt.Selected, searchSt.Total
					},
					OnSubmit: func(q string) { ptyHandle.Search(q) },
					OnPrev:   func() { ptyHandle.SearchNext() },
					OnNext:   func() { ptyHandle.SearchPrevious() },
					OnClose: func() {
						ptyHandle.SetSearchOpen(false)
						ptyHandle.EndSearch()
						pg.bumpDomains(s, DomainRightHub)
					},
				})
			})

			// Mount the official Ghostty terminal view via DynamicOn keyed strictly on *myterm.Terminal
			// so unrelated s.Bump() ticks NEVER rebuild the view, drop focus, or clear its draw hook.
			myui.DynamicOn(func() *workspace.PTYHandle {
				_, _, ptyHandle := resolveActiveTerm()
				if ptyHandle == nil || ptyHandle.Terminal() == nil {
					return nil
				}
				return ptyHandle
			}, func(ptyHandle *workspace.PTYHandle) {
				if ptyHandle != nil && ptyHandle.Terminal() != nil {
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
							workspace.RenderTerminalHoverPill(p, ptyHandle)
						})
					myui.Dynamic(func() {
						if s != nil {
							s.TrackRev()
						}
						repo, _, curHandle := resolveActiveTerm()
						if repo == nil || curHandle == nil {
							return
						}
						imgs := workspace.ExtractTerminalImageLinks(curHandle.Text(), 4, curHandle.CWD(), repo.ActiveWorktree, repo.Path)
						if len(imgs) == 0 {
							return
						}
						activeRepo := repo
						chips := make([]ide.TerminalImageChip, 0, len(imgs))
						for _, img := range imgs {
							chips = append(chips, ide.TerminalImageChip{
								AbsPath: img.AbsPath,
								Name:    filepath.Base(img.AbsPath),
							})
						}
						ide.TerminalImageBar(p, ide.TerminalImageBarProps{
							Images: chips,
							OnOpenImage: func(absPath string) {
								pg.openFileInPrimarySource(s, activeRepo, absPath)
							},
						})
					})
					return
				}
				myui.Dynamic(func() {
					_, _, curHandle := resolveActiveTerm()
					statusMsg := ""
					if curHandle != nil && curHandle.ErrMsg() != "" {
						statusMsg = curHandle.ErrMsg()
					}
					ide.TerminalEmptyState(p, ide.TerminalEmptyStateProps{
						StatusMessage: statusMsg,
					})
				})
			})
		})
}

func renderProjectSourcePane(p design.Palette, _ *state.App, filePath, content, lang, errMsg string, focusLine int) {
	ide.SourcePane(p, ide.SourcePaneProps{
		FilePath:  filePath,
		Content:   content,
		Lang:      lang,
		ErrMsg:    errMsg,
		FocusLine: focusLine,
		OnCopy: func(code string) {
			platform.ClipboardWrite(code)
		},
		RenderMarkdown: func(md string) {
			rich.RenderMarkdown(p, rich.VvMarkdownProps{Source: md, Selectable: true})
		},
	})
}
