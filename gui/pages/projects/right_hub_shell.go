package projects

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/locales"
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
				if s != nil && s.Store.Rev != nil {
					_ = s.Store.Rev.Get()
				}
				if pg.domains != nil {
					if pg.domains.RightHubRev != nil {
						_ = pg.domains.RightHubRev.Get()
					}
					if pg.domains.ActiveRightTab != nil {
						_ = pg.domains.ActiveRightTab.Get()
					}
				}
				pg.mu.Lock()
				repo := pg.activeRepoLocked()
				activeTab := pg.ActiveRightTab
				if activeTab == "" {
					activeTab = RightTabFiles
				}
				changedCount := 0
				if repo != nil {
					changedCount = len(repo.Changes)
				}
				pg.mu.Unlock()
				if repo == nil {
					return
				}
				renderRightHubTabBar(p, s, pg, repo, activeTab, changedCount, drawer)
			})

			myui.DynamicOn(func() RightHubTab {
				if s != nil && s.Store.Rev != nil {
					_ = s.Store.Rev.Get()
				}
				var tab RightHubTab
				if pg.domains != nil && pg.domains.ActiveRightTab != nil {
					tab = RightHubTab(pg.domains.ActiveRightTab.Get())
				} else {
					pg.mu.Lock()
					tab = pg.ActiveRightTab
					pg.mu.Unlock()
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
					if s != nil && s.Store.Rev != nil {
						_ = s.Store.Rev.Get()
					}
					if pg.domains != nil && pg.domains.RightHubRev != nil {
						_ = pg.domains.RightHubRev.Get()
					}
					if tab == RightTabTrajectory && pg.domains != nil && pg.domains.FeedRev != nil {
						_ = pg.domains.FeedRev.Get()
					}
					pg.mu.Lock()
					repo := pg.activeRepoLocked()
					diffMode := pg.DiffMode
					selectedDiffPath := pg.SelectedDiffPath
					selectedDiffStaged := pg.SelectedDiffStaged
					diffOldText := pg.DiffOldText
					diffNewText := pg.DiffNewText
					commitNotice := pg.CommitNotice
					prNotice := pg.PRNotice
					branchNotice := pg.BranchNotice
					pg.mu.Unlock()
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
				s.PersistentScroll(p, "projects:right:"+string(tab), renderTabBody)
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
	myui.Row().
		Label("projects-git-subbar").
		Style(
			style.Height(34),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(10),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.SegmentedControl([]design.SegmentedOption{
				{ID: string(RightTabChanges), TestLabel: "right-tab-git-changes", Label: locales.ProjectsChanges()},
				{ID: string(RightTabBranches), TestLabel: "right-tab-branches", Label: locales.ProjectsBranches()},
				{ID: string(RightTabCommits), TestLabel: "right-tab-commits", Label: locales.ProjectsCommits()},
			}, string(activeTab), func(id string) {
				pg.switchRightHubTab(s, RightHubTab(id), false)
				pg.focusWorkspaceRepo(s, repo)
			}, p)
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
	tabIDs := []RightHubTab{
		RightTabFiles, RightTabChanges, RightTabTerminal,
	}
	items := []design.TabItem{
		{ID: string(RightTabFiles), TestLabel: "right-tab-files", Label: locales.CommonFiles()},
		{ID: string(RightTabChanges), TestLabel: "right-tab-changes", Label: locales.ProjectsChanges(), Count: changedCount},
		{ID: string(RightTabTerminal), TestLabel: "right-tab-terminal", Label: locales.CommonTerminal()},
	}
	displayTab := activeTab
	if activeTab == RightTabBranches || activeTab == RightTabCommits {
		displayTab = RightTabChanges
	}
	activeIdx := 0
	for i, id := range tabIDs {
		if id == displayTab {
			activeIdx = i
			break
		}
	}
	tabSig := myui.NewSignal(activeIdx)
	first := true
	myui.Watch(tabSig.Get, func(idx, _ int) {
		if first {
			first = false
			return
		}
		if idx < 0 || idx >= len(tabIDs) {
			return
		}
		picked := tabIDs[idx]
		switch picked {
		case RightTabChanges, RightTabFiles:
			pg.switchRightHubTab(s, picked, false)
			pg.focusWorkspaceRepo(s, repo)
		case RightTabTerminal:
			pg.openOrFocusRightTerminal(p, s, repo)
		}
	})

	myui.Row().
		Label("projects-companion-tabbar").
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(8),
			style.Gap(2),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Tabs(tabSig, items, design.TabVariantPill, p)
			if drawer {
				return // The drawer title bar owns dismissal at compact widths.
			}

			myui.Box().Style(style.Grow(1))

			myui.ButtonBase().
				Label("collapse-right-pane").
				Tooltip(locales.ProjectsCollapseRightPanel()).
				Style(
					style.Width(24),
					style.Height(24),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(6),
					style.Cursor(style.CursorPointer),
					style.NoShrink(true),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					pg.mu.Lock()
					pg.RightPaneOpen = false
					pg.mu.Unlock()
					pg.bumpDomains(s, DomainRightHub)
				}).
				Children(func() {
					design.Icon("close", 12, p.Faint)
				})
		})
}

func (pg *Page) switchRightHubTab(s *state.App, tab RightHubTab, toggleIfSame bool) {
	pg.mu.Lock()
	if toggleIfSame && pg.RightPaneOpen && pg.ActiveRightTab == tab {
		pg.RightPaneOpen = false
	} else {
		pg.RightPaneOpen = true
		pg.ActiveRightTab = tab
	}
	pg.markProjectsPersistDirtyLocked()
	var hydrate *RepoEntry
	if pg.RightPaneOpen && tab == RightTabChanges {
		hydrate = pg.activeRepoLocked()
	}
	pg.mu.Unlock()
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
	pg.mu.Lock()
	pg.RightPaneOpen = true
	pg.ActiveRightTab = RightTabTerminal
	if len(pg.RightTerminals) == 0 {
		seq := pg.NextTabSeq
		pg.NextTabSeq++
		tid := fmt.Sprintf("term-%d", seq)
		pg.RightTerminals = append(pg.RightTerminals, RightTerminalTab{
			TermID: tid,
			Title:  fmt.Sprintf("%s %d", workspace.ShellDisplayTitle(workspace.ResolveLoginShell()), seq),
		})
		pg.ActiveRightTermID = tid
		pg.ensurePTYLocked(s, tid, wt, p.Terminal)
	} else if pg.ActiveRightTermID == "" {
		pg.ActiveRightTermID = pg.RightTerminals[0].TermID
	}
	pg.mu.Unlock()
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) openNewRightTerminal(p design.Palette, s *state.App, repo *RepoEntry) {
	pg.mu.Lock()
	pg.SessionMenuOpenID = ""
	pg.mu.Unlock()
	pg.openOrFocusRightTerminal(p, s, repo)
}

func (pg *Page) closeOpenRightFile(s *state.App, path string) {
	pg.mu.Lock()
	next := make([]RightOpenFile, 0, len(pg.OpenFiles))
	for _, f := range pg.OpenFiles {
		if f.Path != path {
			next = append(next, f)
		}
	}
	pg.OpenFiles = next
	if pg.ActiveOpenFile == path {
		if len(next) > 0 {
			pg.ActiveOpenFile = next[len(next)-1].Path
		} else {
			pg.ActiveOpenFile = ""
		}
	}
	pg.mu.Unlock()
	pg.schedulePersistProjectsState(s)
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) openFileInPrimarySource(s *state.App, repo *RepoEntry, relPath string) {
	if pg == nil || strings.TrimSpace(relPath) == "" {
		return
	}
	if repo == nil {
		pg.mu.Lock()
		repo = pg.activeRepoLocked()
		pg.mu.Unlock()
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

	if IsImageFilePath(absPath) || IsImageFilePath(displayPath) {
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
		pg.mu.Lock()
		pg.SelectedFilePath = displayPath
		pg.SelectedFileLang = "image"
		pg.SelectedFileContent = ""
		pg.SelectedFileError = errMsg
		pg.RightPaneOpen = true
		pg.ActiveRightTab = RightTabFiles
		pg.ActiveOpenFile = displayPath

		found := false
		for i := range pg.OpenFiles {
			if pg.OpenFiles[i].Path == displayPath {
				pg.OpenFiles[i] = entry
				found = true
				break
			}
		}
		if !found {
			pg.OpenFiles = append(pg.OpenFiles, entry)
		}
		pg.markProjectsPersistDirtyLocked()
		pg.mu.Unlock()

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
	content, err := readRealRepoFile(wt, readTarget)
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

	pg.mu.Lock()
	pg.SelectedFilePath = displayPath
	pg.SelectedFileLang = lang
	pg.SelectedFileContent = entry.Content
	pg.SelectedFileError = entry.ErrMsg
	pg.RightPaneOpen = true
	pg.ActiveRightTab = RightTabFiles
	pg.ActiveOpenFile = displayPath

	found := false
	for i := range pg.OpenFiles {
		if pg.OpenFiles[i].Path == displayPath {
			pg.OpenFiles[i] = entry
			found = true
			break
		}
	}
	if !found {
		pg.OpenFiles = append(pg.OpenFiles, entry)
	}
	pg.markProjectsPersistDirtyLocked()
	pg.mu.Unlock()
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
