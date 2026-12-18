package projects

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizgit "vibevalley.dev/vibevalley/gui/components/git"
	"vibevalley.dev/vibevalley/gui/components/syntax"
	biztrajectory "vibevalley.dev/vibevalley/gui/components/trajectory"
	bizworkspace "vibevalley.dev/vibevalley/gui/components/workspace"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	coretraj "vibevalley.dev/vibevalley/internal/core/trajectory"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func renderRightHubPane(
	p design.Palette,
	s *shell.Shell,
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
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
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
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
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
					if s != nil && s.Rev != nil {
						_ = s.Rev.Get()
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
	s *shell.Shell,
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
	s *shell.Shell,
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

func (pg *Page) switchRightHubTab(s *shell.Shell, tab RightHubTab, toggleIfSame bool) {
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

func (pg *Page) openOrFocusRightTerminal(p design.Palette, s *shell.Shell, repo *RepoEntry) {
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
			Title:  fmt.Sprintf("%s %d", shell.ShellDisplayTitle(shell.ResolveLoginShell()), seq),
		})
		pg.ActiveRightTermID = tid
		pg.ensurePTYLocked(s, tid, wt, p.Terminal)
	} else if pg.ActiveRightTermID == "" {
		pg.ActiveRightTermID = pg.RightTerminals[0].TermID
	}
	pg.mu.Unlock()
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) openNewRightTerminal(p design.Palette, s *shell.Shell, repo *RepoEntry) {
	pg.mu.Lock()
	pg.SessionMenuOpenID = ""
	pg.mu.Unlock()
	pg.openOrFocusRightTerminal(p, s, repo)
}

func (pg *Page) closeOpenRightFile(s *shell.Shell, path string) {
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

func (pg *Page) openFileInPrimarySource(s *shell.Shell, repo *RepoEntry, relPath string) {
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
	lang := syntax.DetectCodeLanguage(displayPath)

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

func renderRightFilesTab(p design.Palette, s *shell.Shell, pg *Page, repo *RepoEntry) {
	pg.mu.Lock()
	tree := repo.Tree
	changes := append([]GitChange(nil), repo.Changes...)
	expandedDirs := make(map[string]bool, len(pg.ExpandedTreeDirs))
	maps.Copy(expandedDirs, pg.ExpandedTreeDirs)
	openFiles := append([]RightOpenFile(nil), pg.OpenFiles...)
	activeFile := pg.ActiveOpenFile
	pg.mu.Unlock()

	gitStatus := computeGitTreeStatus(changes)
	openByPath := make(map[string]*RightOpenFile, len(openFiles))
	openTabs := make([]bizworkspace.OpenFileTab, 0, len(openFiles))
	for i := range openFiles {
		of := openFiles[i]
		openByPath[of.Path] = &openFiles[i]
		openTabs = append(openTabs, bizworkspace.OpenFileTab{
			Path:  of.Path,
			Title: of.Title,
			Slug:  sanitizeProjectSlug(of.Title),
		})
	}

	bizworkspace.FilesPane(p, bizworkspace.FilesPaneProps{
		RepoName:       repo.Name,
		Tree:           mapFileTreeNodes(tree, gitStatus),
		ExpandedDirs:   expandedDirs,
		OpenFiles:      openTabs,
		ActiveOpenFile: activeFile,
		TreeWidth:      pg.FilesTreeWidth,
		TreeVisible:    pg.FilesTreeVisible,
		TreeScroll:     pg.rightHubScrollState(s, "projects:files:tree:"+repo.ID),
		RenderOpenFile: func(tab bizworkspace.OpenFileTab) {
			if cur := openByPath[tab.Path]; cur != nil {
				renderProjectSourcePaneFocused(p, s, pg, cur)
			}
		},
		OnBackToTree: func() {
			pg.mu.Lock()
			pg.ActiveOpenFile = ""
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainRightHub)
		},
		OnSelectOpenFile: func(path string) {
			pg.mu.Lock()
			pg.ActiveOpenFile = path
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainRightHub)
		},
		OnCloseOpenFile: func(path string) {
			pg.closeOpenRightFile(s, path)
		},
		OnCollapseAll: func() {
			pg.mu.Lock()
			clear(pg.ExpandedTreeDirs)
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainRightHub)
		},
		OnToggleDir: func(id string) {
			pg.toggleTreeDir(s, repo, id)
		},
		OnOpenFile: func(id string) {
			pg.openFileInPrimarySource(s, repo, id)
		},
	})
}

func mapFileTreeNodes(nodes []widgets.TreeItemNode, gitStatus map[string]gitTreeMark) []bizworkspace.FileTreeNode {
	if len(nodes) == 0 {
		return nil
	}
	out := make([]bizworkspace.FileTreeNode, 0, len(nodes))
	for _, n := range nodes {
		mark := gitStatus[filepath.ToSlash(n.ID)]
		out = append(out, bizworkspace.FileTreeNode{
			ID:           n.ID,
			Slug:         sanitizeProjectSlug(n.ID),
			Label:        n.Label,
			IsDir:        n.Icon == "folder" || len(n.Children) > 0,
			GitStatus:    mark.code,
			ChangedFiles: mark.count,
			Children:     mapFileTreeNodes(n.Children, gitStatus),
		})
	}
	return out
}

func renderRightBranchesTab(
	p design.Palette,
	s *shell.Shell,
	pg *Page,
	repo *RepoEntry,
	branchNotice string,
) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	pg.mu.Lock()
	branches := append([]GitBranch(nil), repo.Branches...)
	worktrees := append([]WorktreeItem(nil), repo.Worktrees...)
	isGit := repo.IsGit
	pg.mu.Unlock()

	if !isGit {
		renderNonGitEmptyState(p, s, pg, repo, "projects-right-branches", "")
		return
	}

	branchItems := make([]bizgit.BranchItem, len(branches))
	for i, b := range branches {
		branchItems[i] = bizgit.BranchItem{Name: b.Name, Current: b.Current, Remote: b.Remote, Upstream: b.Upstream}
	}
	wtItems := make([]bizgit.WorktreeItem, len(worktrees))
	for i, w := range worktrees {
		wtItems[i] = bizgit.WorktreeItem{Path: w.Path, Branch: w.Branch, Main: w.Main}
	}

	bizgit.BranchesPane(p, bizgit.BranchesPaneProps{
		NewBranchInput: pg.NewBranchInput,
		BranchNotice:   branchNotice,
		ActiveWorktree: wt,
		Branches:       branchItems,
		Worktrees:      wtItems,
		OnCreateBranch: func(name string) {
			if err := gitCreateBranch(wt, name); err != nil {
				pg.mu.Lock()
				pg.BranchNotice = err.Error()
				pg.mu.Unlock()
			} else {
				pg.NewBranchInput.Set("")
				pg.mu.Lock()
				pg.BranchNotice = locales.ProjectsCreatedCheckedOut() + name
				pg.mu.Unlock()
				pg.refreshRepoDiskState(repo)
			}
			pg.bumpDomains(s, DomainRightHub)
		},
		OnCheckoutBranch: func(name string) {
			if err := gitCheckoutBranch(wt, name); err != nil {
				pg.mu.Lock()
				pg.BranchNotice = err.Error()
				pg.mu.Unlock()
			} else {
				pg.mu.Lock()
				pg.BranchNotice = locales.ProjectsSwitchedTo() + name
				pg.mu.Unlock()
				pg.refreshRepoDiskState(repo)
			}
			pg.bumpDomains(s, DomainRightHub)
		},
		OnSelectWorktree: func(wItem bizgit.WorktreeItem) {
			pg.mu.Lock()
			repo.ActiveWorktree = wItem.Path
			repo.Branch = wItem.Branch
			pg.mu.Unlock()
			pg.refreshRepoDiskState(repo)
			pg.bumpDomains(s, DomainRightHub)
		},
	})
}

func renderRightCommitsTab(p design.Palette, s *shell.Shell, pg *Page, repo *RepoEntry) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	pg.mu.Lock()
	commits := append([]GitCommit(nil), repo.CommitsList...)
	selHash := pg.SelectedCommitHash
	selDiff := pg.SelectedCommitDiff
	isGit := repo.IsGit
	pg.mu.Unlock()

	if !isGit {
		renderNonGitEmptyState(p, s, pg, repo, "projects-right-commits", "")
		return
	}

	nowMs := time.Now().UnixMilli()
	commitItems := make([]bizgit.CommitItem, len(commits))
	for i, c := range commits {
		commitItems[i] = bizgit.CommitItem{
			Hash:      c.Hash,
			ShortHash: c.ShortHash,
			Subject:   c.Subject,
			Author:    c.Author,
			RelTime:   shell.RelativeAgo(c.CommittedAtMs, nowMs),
		}
	}

	bizgit.CommitsPane(p, bizgit.CommitsPaneProps{
		Branch:       repo.Branch,
		Commits:      commitItems,
		SelectedHash: selHash,
		SelectedDiff: selDiff,
		OnBack: func() {
			pg.mu.Lock()
			pg.SelectedCommitHash = ""
			pg.SelectedCommitDiff = ""
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainRightHub)
		},
		OnRefresh: func() {
			pg.refreshRepoDiskState(repo)
			pg.bumpDomains(s, DomainRightHub)
		},
		OnSelectCommit: func(c bizgit.CommitItem) {
			diffText := loadRealGitCommitDiff(wt, c.Hash)
			pg.mu.Lock()
			pg.SelectedCommitHash = c.Hash
			pg.SelectedCommitDiff = diffText
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainRightHub)
		},
		OnCopyDiff: func(code string) {
			platform.ClipboardWrite(code)
		},
	})
}

func renderRightTerminalTab(p design.Palette, s *shell.Shell, pg *Page) {
	myui.Column().
		Label("projects-right-terminal").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			renderProjectTerminalPane(p, s, pg)
		})
}

func renderCompanionGitDiff(
	p design.Palette,
	s *shell.Shell,
	pg *Page,
	repo *RepoEntry,
	diffMode widgets.DiffMode,
	selectedDiffPath string,
	selectedDiffStaged bool,
	diffOldText string,
	diffNewText string,
	commitNotice string,
	prNotice string,
) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	pg.mu.Lock()
	changes := make([]GitChange, len(repo.Changes))
	copy(changes, repo.Changes)
	isGit := repo.IsGit
	gitErr := repo.GitError
	pg.mu.Unlock()

	if !isGit {
		renderNonGitEmptyState(p, s, pg, repo, "projects-companion-diff", gitErr)
		return
	}
	zh := s != nil && s.Locale == protocol.LocaleZh

	changeItems := make([]bizgit.ChangeItem, len(changes))
	for i, c := range changes {
		changeItems[i] = bizgit.ChangeItem{
			Path:    c.Path,
			Status:  c.Status,
			Staged:  c.Staged,
			Added:   c.Added,
			Removed: c.Removed,
		}
	}
	toProjectChange := func(it bizgit.ChangeItem) GitChange {
		return GitChange{Path: it.Path, Status: it.Status, Staged: it.Staged, Added: it.Added, Removed: it.Removed}
	}

	bizgit.ChangesPane(p, bizgit.ChangesPaneProps{
		Zh:                 zh,
		CommitMsg:          pg.CommitMsg,
		ListWidth:          pg.ChangesListWidth,
		ListScroll:         pg.rightHubScrollState(s, "projects:changes:list:"+repo.ID),
		Changes:            changeItems,
		CommitsCount:       int(repo.Commits),
		DiffMode:           diffMode,
		SelectedDiffPath:   selectedDiffPath,
		SelectedDiffStaged: selectedDiffStaged,
		DiffOldText:        diffOldText,
		DiffNewText:        diffNewText,
		CommitNotice:       commitNotice,
		PRNotice:           prNotice,
		IsGroupExpanded:    pg.isChangeGroupExpanded,
		OnGenerateCommitMsg: func() {
			summary := generateCommitMessageFromChanges(changes)
			if summary == "" {
				pg.mu.Lock()
				if zh {
					pg.CommitNotice = "暂无可用于生成摘要的改动"
				} else {
					pg.CommitNotice = "No changes available to summarize"
				}
				pg.mu.Unlock()
				pg.bumpDomains(s, DomainRightHub)
				return
			}
			pg.CommitMsg.Set(summary)
			pg.mu.Lock()
			if zh {
				pg.CommitNotice = "已根据改动生成 Commit 摘要"
			} else {
				pg.CommitNotice = "Generated commit summary from changes"
			}
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainRightHub)
		},
		OnCommit: func(msg string, stagedCount int) {
			if msg == "" {
				pg.mu.Lock()
				pg.CommitNotice = locales.ProjectsEnterACommitMessage()
				pg.mu.Unlock()
				pg.bumpDomains(s, DomainRightHub)
				return
			}
			if stagedCount == 0 {
				pg.mu.Lock()
				pg.CommitNotice = locales.ProjectsStageAtLeastOne()
				pg.mu.Unlock()
				pg.bumpDomains(s, DomainRightHub)
				return
			}
			if _, err := gitCommitStaged(wt, msg); err != nil {
				pg.mu.Lock()
				pg.CommitNotice = err.Error()
				pg.mu.Unlock()
			} else {
				pg.mu.Lock()
				pg.CommitNotice = fmt.Sprintf("%s: %s", locales.ProjectsCommitted(), msg)
				pg.mu.Unlock()
				pg.CommitMsg.Set("")
				pg.refreshRepoDiskState(repo)
			}
			pg.bumpDomains(s, DomainRightHub)
		},
		OnStageAll: func() {
			if err := gitStageAll(wt); err != nil {
				pg.mu.Lock()
				pg.CommitNotice = err.Error()
				pg.mu.Unlock()
			} else {
				pg.mu.Lock()
				pg.CommitNotice = locales.ProjectsStagedAllChangesGit()
				pg.mu.Unlock()
				pg.refreshRepoDiskState(repo)
			}
			pg.bumpDomains(s, DomainRightHub)
		},
		OnCreatePR: func() {
			notice := fmt.Sprintf("PR %s -> main", repo.Branch)
			prompt := fmt.Sprintf("Create a pull request from branch `%s` to `main` for `%s` following repository PR guidelines.", repo.Branch, repo.Name)
			pg.jumpChatFeedToLatest()
			pg.sendSessionPrompt(s, repo, prompt)
			pg.mu.Lock()
			pg.PRNotice = notice
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainRightHub)
		},
		OnAIReview: func() {
			prompt := buildGitDiffReviewPrompt(wt, changes, zh)
			pg.jumpChatFeedToLatest()
			pg.sendSessionPrompt(s, repo, prompt)
		},
		OnRefresh: func() {
			pg.refreshRepoDiskState(repo)
			pg.bumpDomains(s, DomainRightHub)
		},
		OnToggleGroup: func(groupKey string, nextExpanded bool) {
			pg.mu.Lock()
			if pg.ux.ChangeGroupExpanded == nil {
				pg.ux.ChangeGroupExpanded = make(map[string]bool)
			}
			pg.ux.ChangeGroupExpanded[groupKey] = nextExpanded
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainRightHub)
		},
		OnSelectFile: func(it bizgit.ChangeItem) {
			cur := toProjectChange(it)
			pg.mu.Lock()
			if pg.SelectedDiffPath == cur.Path && pg.SelectedDiffStaged == cur.Staged && (pg.DiffOldText != "" || pg.DiffNewText != "") {
				pg.mu.Unlock()
				return
			}
			pg.DiffOldText, pg.DiffNewText = "", ""
			pg.SelectedDiffPath = cur.Path
			pg.SelectedDiffStaged = cur.Staged
			repoID := repo.ID
			pg.mu.Unlock()
			pending := &pendingDiffLoad{repoID: repoID, wt: wt, change: cur}
			if platform.IsAppRunning() {
				pg.bumpDomains(s, DomainRightHub)
				pg.runBackgroundTask("git-diff-"+cur.Path, func(context.Context) {
					pg.applyPendingDiffLoad(pending)
					pg.wakeDomainsFromBackground(s, DomainRightHub)
				})
				return
			}
			pg.applyPendingDiffLoad(pending)
			pg.bumpDomains(s, DomainRightHub)
		},
		OnDiscardFile: func(it bizgit.ChangeItem) {
			pg.discardUnstagedFileWithUndo(s, repo, wt, toProjectChange(it))
		},
		OnToggleStageFile: func(it bizgit.ChangeItem) {
			pg.toggleStageFileOptimistic(s, repo, wt, toProjectChange(it))
		},
		OnSetDiffMode: func(mode widgets.DiffMode) {
			pg.mu.Lock()
			pg.DiffMode = mode
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainRightHub)
		},
	})
}

func renderCompanionTrajectoryMinimap(p design.Palette, s *shell.Shell, pg *Page, repo *RepoEntry) {
	pg.mu.Lock()
	var sid string
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
		sid = sw.SessionID()
	}
	events := append([]protocol.SessionEvent(nil), pg.SessionEvents[sid]...)
	working := pg.isSessionBusyLocked(sid)
	pg.mu.Unlock()

	editedFiles := ExtractHudEditedFiles(events)
	nowMs := time.Now().UnixMilli()
	proj := coretraj.ProjectTrajectory(events, nowMs)

	var subagents *protocol.SessionSubagents
	if s != nil && s.Bridge != nil && sid != "" {
		if slice := s.Bridge.Sessions(); slice != nil {
			for i := range slice.Sessions {
				if string(slice.Sessions[i].Id) == sid {
					subagents = slice.Sessions[i].Subagents
					if slice.Sessions[i].Phase.Tag == protocol.PhaseKindWorking {
						working = true
					}
					break
				}
			}
		}
	}

	selectedSeq := myui.NewSignal(int64(-1))
	inspectorTab := myui.NewSignal(biztrajectory.InspectorSummary)
	groups := biztrajectory.BuildRunGroups(proj, biztrajectory.GroupOptions{
		Filter:  biztrajectory.StepFilterAll,
		Working: working,
		NowMs:   nowMs,
	})
	bySeq := make(map[int64]protocol.SessionEvent, len(proj.Shown))
	for _, ev := range proj.Shown {
		bySeq[ev.Seq] = ev
	}
	metaBySeq := make(map[int64]protocol.TrajectoryStepMeta, len(proj.StepMeta))
	for _, m := range proj.StepMeta {
		metaBySeq[m.Seq] = m
	}

	myui.Column().
		Label("projects-companion-history").
		Style(style.Padding(12), style.Gap(10), style.Width(style.Percent(100))).
		Children(func() {
			if len(editedFiles) > 0 {
				renderCompanionEditedFiles(p, s, pg, repo, editedFiles)
			}

			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.CompactIconButton("back", locales.CommonFiles(), design.CompactToneDefault, p).
						Label("trajectory-back-files").
						OnClick(func() {
							pg.switchRightHubTab(s, RightTabFiles, false)
						})
					design.Text(locales.ProjectsExecutionTrajectory(), design.RoleMuted, p, style.TextColor(p.Ink))
				})
				if sid != "" {
					design.IconButton("refresh", locales.ProjectsRefreshTrajectory(), false, p).OnClick(func() {
						pg.loadSessionEvents(s, sid)
						pg.bumpDomains(s, DomainRightHub|DomainFeed)
					})
				}
			})

			if subagents != nil && len(subagents.Threads) > 0 {
				biztrajectory.SubagentProgress(p, biztrajectory.SubagentProgressProps{
					Session:  sid,
					Progress: *subagents,
					NowMs:    nowMs,
				})
			}

			if len(events) == 0 {
				design.Text(locales.ProjectsNoPersistedTrajectoryEvents(), design.RoleMuted, p, style.TextColor(p.Faint), style.Padding(6))
				return
			}

			if len(proj.Waterfall.Spans) > 0 {
				biztrajectory.WaterfallView(p, biztrajectory.WaterfallProps{
					Waterfall:   proj.Waterfall,
					SelectedSeq: selectedSeq.Get,
					ToneOf: func(seq int64, lane protocol.TrajectoryWaterfallLane) biztrajectory.StepTone {
						if ev, ok := bySeq[seq]; ok && lane == protocol.TrajectoryWaterfallLaneTool {
							return biztrajectory.StepToneOf(ev)
						}
						switch lane {
						case protocol.TrajectoryWaterfallLaneAsked:
							return biztrajectory.ToneWheat
						case protocol.TrajectoryWaterfallLaneModel:
							return biztrajectory.ToneWater
						default:
							return biztrajectory.ToneLeaf
						}
					},
					SummaryOf: func(seq int64) string {
						if m, ok := metaBySeq[seq]; ok && m.CollapsedSummary != nil {
							return strings.TrimSpace(*m.CollapsedSummary)
						}
						if ev, ok := bySeq[seq]; ok {
							return strings.TrimSpace(biztrajectory.StepText(ev))
						}
						return ""
					},
					OnPick: func(seq int64) {
						selectedSeq.Set(seq)
					},
				})
			}

			myui.Dynamic(func() {
				seq := selectedSeq.Get()
				if seq < 0 {
					return
				}
				entry, ok := biztrajectory.FindEntry(groups, seq)
				if !ok {
					return
				}
				biztrajectory.StepInspector(p, biztrajectory.StepInspectorProps{
					Row:         entry.Row,
					GroupLabel:  entry.GroupLabel,
					Live:        entry.Live,
					SessionCwd:  repo.Path,
					Tab:         inspectorTab,
					ScrollState: pg.rightHubScrollState(s, "projects:traj:inspector:"+sid),
					OnClose: func() {
						selectedSeq.Set(-1)
					},
					OnOpenFile: func(path string, _ int64) {
						pg.openFileInPrimarySource(s, repo, path)
					},
					OnOpenDiff: func(path string) {
						pg.openFileInPrimarySource(s, repo, path)
						pg.switchRightHubTab(s, RightTabChanges, false)
					},
				})
			})

			biztrajectory.WorkLog(p, biztrajectory.WorkLogProps{
				Steps:       events,
				Trajectory:  &proj,
				NowMs:       nowMs,
				Working:     working,
				ScrollState: pg.rightHubScrollState(s, "projects:traj:worklog:"+sid),
				OnSelectStep: func(seq int64) {
					if selectedSeq.Peek() == seq {
						selectedSeq.Set(-1)
					} else {
						selectedSeq.Set(seq)
					}
				},
			})

			myui.Text(biztrajectory.SummaryText(proj.Summary)).
				Label("projects-trajectory-summary").
				Style(
					design.FontSans(),
					style.FontSize(10.5),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
		})
}

func renderCompanionEditedFiles(p design.Palette, s *shell.Shell, pg *Page, repo *RepoEntry, editedFiles []HudEditedFileItem) {
	myui.Column().Style(style.Gap(4)).Children(func() {
		myui.Textf("%s (%d)", locales.ProjectsEditedFiles(), len(editedFiles)).Style(
			design.FontSans(),
			style.FontSize(11),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.Faint),
		)
		for _, fp := range editedFiles {
			item := fp
			myui.ButtonBase().
				Label("traj-file-"+sanitizeProjectSlug(filepath.Base(item.Path))).
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Height(26),
					style.PaddingX(8),
					style.Gap(6),
					style.Align(style.Center),
					style.Radius(6),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					pg.openFileInPrimarySource(s, repo, item.Path)
				}).
				Children(func() {
					design.Icon("file", 12, p.Accent)
					design.Text(item.Path, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					if item.Added > 0 || item.Removed > 0 {
						myui.Textf("+%d -%d", item.Added, item.Removed).Style(
							design.FontMono(),
							style.FontSize(10.5),
							style.TextColor(p.Faint),
							style.SingleLine(true),
						)
					}
				})
		}
	})
}
