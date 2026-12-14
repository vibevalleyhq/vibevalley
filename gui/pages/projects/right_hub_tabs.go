package projects

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizgit "vibevalley.dev/vibevalley/gui/components/git"
	bizworkspace "vibevalley.dev/vibevalley/gui/components/workspace"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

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

func mapFileTreeNodes(nodes []widgets.TreeItemNode, gitStatus map[string]string) []bizworkspace.FileTreeNode {
	if len(nodes) == 0 {
		return nil
	}
	out := make([]bizworkspace.FileTreeNode, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, bizworkspace.FileTreeNode{
			ID:        n.ID,
			Slug:      sanitizeProjectSlug(n.ID),
			Label:     n.Label,
			IsDir:     n.Icon == "folder" || len(n.Children) > 0,
			GitStatus: gitStatus[filepath.ToSlash(n.ID)],
			Children:  mapFileTreeNodes(n.Children, gitStatus),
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

	commitItems := make([]bizgit.CommitItem, len(commits))
	for i, c := range commits {
		commitItems[i] = bizgit.CommitItem{
			Hash:      c.Hash,
			ShortHash: c.ShortHash,
			Subject:   c.Subject,
			Author:    c.Author,
			RelTime:   c.RelTime,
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
			if s != nil && s.Bridge != nil {
				ctx, cancel := rpcTimeoutCtx()
				defer cancel()
				dry := true
				if _, err := s.Bridge.Call(ctx, protocol.EndpointRepoPrSubmit.Op(), protocol.SubmitBranch{
					Cwd:    wt,
					Branch: repo.Branch,
					Base:   "main",
					Title:  "feat(" + repo.Name + "): workspace updates",
					DryRun: &dry,
				}); err != nil {
					notice = err.Error()
				}
			}
			pg.mu.Lock()
			pg.PRNotice = notice
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainRightHub)
		},
		OnAIReview: func() {
			prompt := buildGitDiffReviewPrompt(wt, changes, zh)
			pg.jumpChatFeedToLatest()
			pg.sendSessionPromptRPC(s, repo, prompt)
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
			if pg.SelectedDiffPath == cur.Path && pg.SelectedDiffStaged == cur.Staged {
				pg.mu.Unlock()
				return
			}
			pg.SelectedDiffPath = cur.Path
			pg.SelectedDiffStaged = cur.Staged
			repoID := repo.ID
			pg.mu.Unlock()
			pending := &pendingDiffLoad{repoID: repoID, wt: wt, change: cur}
			if platform.IsAppRunning() {
				done := make(chan struct{})
				pg.runBackgroundTask("git-diff-"+cur.Path, func(context.Context) {
					pg.applyPendingDiffLoad(pending)
					close(done)
				})
				timer := time.NewTimer(24 * time.Millisecond)
				defer timer.Stop()
				select {
				case <-done:
					pg.bumpDomains(s, DomainRightHub)
				case <-timer.C:
					pg.mu.Lock()
					if pg.ActiveRepoID == repoID && pg.SelectedDiffPath == cur.Path && pg.SelectedDiffStaged == cur.Staged {
						pg.DiffOldText = ""
						pg.DiffNewText = ""
					}
					pg.mu.Unlock()
					pg.bumpDomains(s, DomainRightHub)
					pg.runBackgroundTask("git-diff-wake-"+cur.Path, func(ctx context.Context) {
						select {
						case <-ctx.Done():
						case <-done:
							pg.wakeDomainsFromBackground(s, DomainRightHub)
						}
					})
				}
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
