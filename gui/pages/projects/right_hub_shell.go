package projects

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/ide"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func renderRightHubPane(
	p design.Palette,
	s *state.App,
	pg *Page,
	drawer bool,
) {
	myui.Column().
		Label("projects-companion-pane").
		Style(
			style.Width(style.Percent(100)),
			style.Grow(1),
			style.MinWidth(0),
			style.MinHeight(0),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Dynamic(func() {
				s.TrackSlices(protocol.SliceMaskSessions)
				if pg.domains != nil {
					state.TrackLocal(pg.domains.RightHubRev)
					if pg.domains.ActiveRightTab != nil {
						_ = pg.domains.ActiveRightTab.Get()
					}
				}
				repo := pg.activeRepoLocked()
				activeTab := pg.activeRightTab()
				changedCount := 0
				if repo != nil {
					changedCount = len(repo.Changes)
				}
				if repo == nil {
					return
				}
				renderRightHubTabBar(p, s, pg, repo, activeTab, changedCount, drawer)
			})

			myui.DynamicOn(func() RightHubTab {
				var tab RightHubTab
				if pg.domains != nil && pg.domains.ActiveRightTab != nil {
					tab = RightHubTab(pg.domains.ActiveRightTab.Get())
				} else {
					tab = pg.activeRightTab()
				}
				if tab == "" {
					tab = RightTabFiles
				}
				return tab
			}, func(tab RightHubTab) {
				if tab == RightTabTerminal {
					renderRightTerminalTab(p, s, pg)
					return
				}
				renderTabBody := func() {
					s.TrackSlices(protocol.SliceMaskSessions | protocol.SliceMaskBoard)
					if pg.domains != nil {
						state.TrackLocal(pg.domains.RightHubRev)
						if tab == RightTabTrajectory {
							state.TrackLocal(pg.domains.FeedRev)
						}
					}
					repo := pg.activeRepoLocked()
					ui := pg.activeUI()
					diffMode := ui.DiffMode
					selectedDiffPath := ui.SelectedDiffPath
					selectedDiffStaged := ui.SelectedDiffStaged
					diffOldText := ui.DiffOldText
					diffNewText := ui.DiffNewText
					commitNotice := pg.CommitNotice
					prNotice := pg.PRNotice
					branchNotice := pg.BranchNotice
					if repo == nil {
						return
					}
					switch tab {
					case RightTabChanges, RightTabBranches, RightTabCommits:
						renderRightGitSubBar(p, s, pg, repo, tab)
						switch tab {
						case RightTabBranches:
							renderRightBranchesTab(p, s, pg, repo, branchNotice)
						case RightTabCommits:
							renderRightCommitsTab(p, s, pg, repo)
						default:
							renderCompanionGitDiff(p, s, pg, repo, diffMode, selectedDiffPath, selectedDiffStaged, diffOldText, diffNewText, commitNotice, prNotice)
						}
					case RightTabTrajectory:
						renderCompanionTrajectoryMinimap(p, s, pg, repo)
					default:
						renderRightFilesTab(p, s, pg, repo)
					}
				}
				if tab == RightTabChanges || tab == RightTabFiles {
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Percent(100)), style.Height(style.Percent(100))).Children(func() {
						myui.Dynamic(renderTabBody)
					})
					return
				}
				s.PersistentScroll(p, "projects:right:"+string(tab), func() {
					myui.Dynamic(renderTabBody)
				})
			})
		})
}

func renderRightGitSubBar(
	p design.Palette,
	s *state.App,
	pg *Page,
	repo *RepoEntry,
	activeTab RightHubTab,
) {
	ide.GitSubBar(p, ide.GitSubBarProps{
		ActiveTab: string(activeTab),
		OnSelectTab: func(id string) {
			pg.switchRightHubTab(s, RightHubTab(id), false)
			pg.focusWorkspaceRepo(s, repo)
		},
	})
}

func renderRightHubTabBar(
	p design.Palette,
	s *state.App,
	pg *Page,
	repo *RepoEntry,
	activeTab RightHubTab,
	changedCount int,
	drawer bool,
) {
	ide.RightHubTabBar(p, ide.RightHubTabBarProps{
		ActiveTab:    string(activeTab),
		ChangedCount: changedCount,
		Drawer:       drawer,
		OnSelectTab: func(tabID string) {
			picked := RightHubTab(tabID)
			switch picked {
			case RightTabChanges, RightTabFiles:
				pg.switchRightHubTab(s, picked, false)
				pg.focusWorkspaceRepo(s, repo)
			case RightTabTerminal:
				pg.openOrFocusRightTerminal(p, s, repo)
			}
		},
		OnCollapse: func() {
			pg.setRightPaneOpen(false)
			pg.bumpDomains(s, DomainRightHub)
		},
	})
}

func (pg *Page) switchRightHubTab(s *state.App, tab RightHubTab, toggleIfSame bool) {
	if toggleIfSame && pg.rightPaneOpen() && pg.activeRightTab() == tab {
		pg.setRightPaneOpen(false)
	} else {
		pg.setRightPaneOpen(true)
		pg.setActiveRightTab(tab)
	}
	pg.markProjectsPersistDirtyLocked()
	var hydrate *RepoEntry
	if pg.rightPaneOpen() && tab == RightTabChanges {
		hydrate = pg.activeRepoLocked()
	}
	if hydrate != nil {
		pg.hydrateRestoredSessionFilesAsync(s, hydrate)
	}
	pg.schedulePersistProjectsState(s)
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) openOrFocusRightTerminal(p design.Palette, s *state.App, repo *RepoEntry) {
	if repo == nil {
		return
	}
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	pg.setRightPaneOpen(true)
	pg.setActiveRightTab(RightTabTerminal)
	ui := pg.activeUI()
	if len(ui.RightTerminals) == 0 {
		seq := pg.NextTabSeq
		pg.NextTabSeq++
		tid := fmt.Sprintf("term-%d", seq)
		ui.RightTerminals = append(ui.RightTerminals, RightTerminalTab{
			TermID: tid,
			Title:  fmt.Sprintf("%s %d", workspace.ShellDisplayTitle(workspace.ResolveLoginShell()), seq),
		})
		ui.ActiveRightTermID = tid
		pg.ensurePTYLocked(s, tid, wt, p.Terminal)
	} else if ui.ActiveRightTermID == "" {
		ui.ActiveRightTermID = ui.RightTerminals[0].TermID
	}
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) openNewRightTerminal(p design.Palette, s *state.App, repo *RepoEntry) {
	pg.setSessionMenuOpen("")
	pg.openOrFocusRightTerminal(p, s, repo)
}

func (pg *Page) closeOpenRightFile(s *state.App, path string) {
	ui := pg.activeUI()
	next := make([]RightOpenFile, 0, len(ui.OpenFiles))
	for _, f := range ui.OpenFiles {
		if f.Path != path {
			next = append(next, f)
		}
	}
	ui.OpenFiles = next
	if ui.ActiveOpenFile == path {
		if len(next) > 0 {
			ui.ActiveOpenFile = next[len(next)-1].Path
		} else {
			ui.ActiveOpenFile = ""
		}
	}
	pg.schedulePersistProjectsState(s)
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) openFileInPrimarySource(s *state.App, repo *RepoEntry, relPath string) {
	if pg == nil || strings.TrimSpace(relPath) == "" {
		return
	}
	if repo == nil {
		repo = pg.activeRepoLocked()
	}
	if repo == nil {
		return
	}
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	displayPath, absPath, focusLine := resolveRightFileDiskPath(wt, repo.Path, relPath)
	if displayPath == "" {
		displayPath = relPath
	}

	if isImageFilePath(absPath) || isImageFilePath(displayPath) {
		errMsg := ""
		if absPath != "" {
			if info, err := os.Stat(absPath); err != nil {
				errMsg = err.Error()
			} else if info.IsDir() {
				_ = platform.RevealInFileManager(absPath)
				return
			}
		}
		title := filepath.Base(displayPath)
		if absPath != "" {
			title = filepath.Base(absPath)
		}
		entry := RightOpenFile{
			Path:    displayPath,
			AbsPath: absPath,
			Title:   title,
			Lang:    "image",
			ErrMsg:  errMsg,
			IsImage: true,
		}
		ui := pg.activeUI()
		ui.SelectedFilePath = displayPath
		ui.SelectedFileLang = "image"
		ui.SelectedFileContent = ""
		ui.SelectedFileError = errMsg
		pg.setRightPaneOpen(true)
		pg.setActiveRightTab(RightTabFiles)
		ui.ActiveOpenFile = displayPath

		found := false
		for i := range ui.OpenFiles {
			if ui.OpenFiles[i].Path == displayPath {
				ui.OpenFiles[i] = entry
				found = true
				break
			}
		}
		if !found {
			ui.OpenFiles = append(ui.OpenFiles, entry)
		}
		pg.markProjectsPersistDirtyLocked()

		pg.ensureRightPaneWideForSplit(720)
		pg.SelectedFileID.Set(displayPath)
		pg.schedulePersistProjectsState(s)
		pg.bumpDomains(s, DomainRightHub)
		return
	}

	readTarget := displayPath
	if absPath != "" {
		readTarget = absPath
	}
	content, err := workspace.ReadRepoFile(wt, readTarget)
	lang := design.DetectCodeLanguage(displayPath)

	entry := RightOpenFile{
		Path:    displayPath,
		AbsPath: absPath,
		Title:   filepath.Base(displayPath),
		Lang:    lang,
	}
	if err != nil {
		entry.ErrMsg = err.Error()
	} else {
		entry.Content = content
	}

	ui := pg.activeUI()
	ui.SelectedFilePath = displayPath
	ui.SelectedFileLang = lang
	ui.SelectedFileContent = entry.Content
	ui.SelectedFileError = entry.ErrMsg
	pg.setRightPaneOpen(true)
	pg.setActiveRightTab(RightTabFiles)
	ui.ActiveOpenFile = displayPath

	found := false
	for i := range ui.OpenFiles {
		if ui.OpenFiles[i].Path == displayPath {
			ui.OpenFiles[i] = entry
			found = true
			break
		}
	}
	if !found {
		ui.OpenFiles = append(ui.OpenFiles, entry)
	}
	pg.markProjectsPersistDirtyLocked()
	pg.setFileFocusTarget(displayPath, focusLine)
	pg.ensureRightPaneWideForSplit(680)
	if pg.FilesTreeVisible != nil {
		pg.FilesTreeVisible.Set(true)
	}
	pg.SelectedFileID.Set(displayPath)
	pg.schedulePersistProjectsState(s)
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) ensureRightPaneWideForSplit(minW float32) {
	if pg != nil && pg.RightPaneWidth != nil && pg.RightPaneWidth.Peek() < minW {
		pg.RightPaneWidth.Set(minW)
	}
}
