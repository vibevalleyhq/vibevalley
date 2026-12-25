package projects

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/ide"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/git"
	"vibevalley.dev/vibevalley/pkg/x/date"
)

func renderRightFilesTab(p design.Palette, s *state.App, pg *Page, repo *RepoEntry) {
	ui := pg.activeUI()
	tree := repo.Tree
	changes := append([]GitChange(nil), repo.Changes...)
	expandedDirs := make(map[string]bool, len(ui.ExpandedTreeDirs))
	maps.Copy(expandedDirs, ui.ExpandedTreeDirs)
	openFiles := append([]RightOpenFile(nil), ui.OpenFiles...)
	activeFile := ui.ActiveOpenFile

	gitStatus := computeGitTreeStatus(changes)
	openByPath := make(map[string]*RightOpenFile, len(openFiles))
	openTabs := make([]ide.OpenFileTab, 0, len(openFiles))
	for i := range openFiles {
		of := openFiles[i]
		openByPath[of.Path] = &openFiles[i]
		openTabs = append(openTabs, ide.OpenFileTab{
			Path:  of.Path,
			Title: of.Title,
			Slug:  sanitizeProjectSlug(of.Title),
		})
	}

	ide.FilesPane(p, ide.FilesPaneProps{
		RepoName:       repo.Name,
		Tree:           mapFileTreeNodes(tree, gitStatus),
		ExpandedDirs:   expandedDirs,
		OpenFiles:      openTabs,
		ActiveOpenFile: activeFile,
		TreeWidth:      pg.FilesTreeWidth,
		TreeVisible:    pg.FilesTreeVisible,
		TreeScroll:     pg.rightHubScrollState(s, "projects:files:tree:"+repo.ID),
		RenderOpenFile: func(tab ide.OpenFileTab) {
			if cur := openByPath[tab.Path]; cur != nil {
				renderProjectSourcePaneFocused(p, s, pg, cur)
			}
		},
		OnBackToTree: func() {
			pg.activeUI().ActiveOpenFile = ""
			pg.bumpDomains(s, DomainRightHub)
		},
		OnSelectOpenFile: func(path string) {
			pg.activeUI().ActiveOpenFile = path
			pg.bumpDomains(s, DomainRightHub)
		},
		OnCloseOpenFile: func(path string) {
			pg.closeOpenRightFile(s, path)
		},
		OnCollapseAll: func() {
			clear(pg.activeUI().ExpandedTreeDirs)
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

func mapFileTreeNodes(nodes []design.TreeItemNode, gitStatus map[string]gitTreeMark) []ide.FileTreeNode {
	if len(nodes) == 0 {
		return nil
	}
	out := make([]ide.FileTreeNode, 0, len(nodes))
	for _, n := range nodes {
		mark := gitStatus[filepath.ToSlash(n.ID)]
		out = append(out, ide.FileTreeNode{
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
	s *state.App,
	pg *Page,
	repo *RepoEntry,
	branchNotice string,
) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	branches := append([]GitBranch(nil), repo.Branches...)
	worktrees := append([]WorktreeItem(nil), repo.Worktrees...)
	isGit := repo.IsGit

	if !isGit {
		renderNonGitEmptyState(p, s, pg, repo, "projects-right-branches", "")
		return
	}

	branchItems := make([]ide.BranchItem, len(branches))
	for i, b := range branches {
		branchItems[i] = ide.BranchItem{Name: b.Name, Current: b.Current, Remote: b.Remote, Upstream: b.Upstream}
	}
	wtItems := make([]ide.WorktreeItem, len(worktrees))
	for i, w := range worktrees {
		wtItems[i] = ide.WorktreeItem{Path: w.Path, Branch: w.Branch, Main: w.Main}
	}

	ide.BranchesPane(p, ide.BranchesPaneProps{
		NewBranchInput: pg.NewBranchInput,
		BranchNotice:   branchNotice,
		ActiveWorktree: wt,
		Branches:       branchItems,
		Worktrees:      wtItems,
		OnCreateBranch: func(name string) {
			if err := git.Open(wt).CreateBranch(name); err != nil {
				pg.BranchNotice = err.Error()
			} else {
				pg.NewBranchInput.Set("")
				pg.BranchNotice = locales.ProjectsCreatedCheckedOut() + name
				pg.refreshRepoDiskState(repo)
			}
			pg.bumpDomains(s, DomainRightHub)
		},
		OnCheckoutBranch: func(name string) {
			if err := git.Open(wt).Checkout(name); err != nil {
				pg.BranchNotice = err.Error()
			} else {
				pg.BranchNotice = locales.ProjectsSwitchedTo() + name
				pg.refreshRepoDiskState(repo)
			}
			pg.bumpDomains(s, DomainRightHub)
		},
		OnSelectWorktree: func(wItem ide.WorktreeItem) {
			repo.ActiveWorktree = wItem.Path
			repo.Branch = wItem.Branch
			pg.refreshRepoDiskState(repo)
			pg.bumpDomains(s, DomainRightHub)
		},
	})
}

func renderRightCommitsTab(p design.Palette, s *state.App, pg *Page, repo *RepoEntry) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	commits := append([]GitCommit(nil), repo.CommitsList...)
	ui := pg.activeUI()
	selHash := ui.SelectedCommitHash
	selDiff := ui.SelectedCommitDiff
	isGit := repo.IsGit

	if !isGit {
		renderNonGitEmptyState(p, s, pg, repo, "projects-right-commits", "")
		return
	}

	nowMs := time.Now().UnixMilli()
	commitItems := make([]ide.CommitItem, len(commits))
	for i, c := range commits {
		commitItems[i] = ide.CommitItem{
			Hash:      c.Hash,
			ShortHash: c.ShortHash,
			Subject:   c.Subject,
			Author:    c.Author,
			RelTime:   date.RelativeAgo(c.CommittedAtMs, nowMs, s.LocaleCode()),
		}
	}

	ide.CommitsPane(p, ide.CommitsPaneProps{
		Branch:       repo.Branch,
		Commits:      commitItems,
		SelectedHash: selHash,
		SelectedDiff: selDiff,
		OnBack: func() {
			curUI := pg.activeUI()
			curUI.SelectedCommitHash = ""
			curUI.SelectedCommitDiff = ""
			pg.bumpDomains(s, DomainRightHub)
		},
		OnRefresh: func() {
			pg.refreshRepoDiskState(repo)
			pg.bumpDomains(s, DomainRightHub)
		},
		OnSelectCommit: func(c ide.CommitItem) {
			diffText := git.Open(wt).CommitDiff(c.Hash)
			curUI := pg.activeUI()
			curUI.SelectedCommitHash = c.Hash
			curUI.SelectedCommitDiff = diffText
			pg.bumpDomains(s, DomainRightHub)
		},
		OnCopyDiff: func(code string) {
			platform.ClipboardWrite(code)
		},
	})
}

func renderRightTerminalTab(p design.Palette, s *state.App, pg *Page) {
	myui.Column().
		Label("projects-right-terminal").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			renderProjectTerminalPane(p, s, pg)
		})
}

func renderCompanionGitDiff(
	p design.Palette,
	s *state.App,
	pg *Page,
	repo *RepoEntry,
	diffMode design.DiffMode,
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
	changes := make([]GitChange, len(repo.Changes))
	copy(changes, repo.Changes)
	isGit := repo.IsGit
	gitErr := repo.GitError

	if !isGit {
		renderNonGitEmptyState(p, s, pg, repo, "projects-companion-diff", gitErr)
		return
	}
	zh := s != nil && s.Locale == protocol.LocaleZh

	changeItems := make([]ide.ChangeItem, len(changes))
	for i, c := range changes {
		changeItems[i] = ide.ChangeItem{
			Path:    c.Path,
			Status:  c.Status,
			Staged:  c.Staged,
			Added:   c.Added,
			Removed: c.Removed,
		}
	}
	toProjectChange := func(it ide.ChangeItem) GitChange {
		return GitChange{Path: it.Path, Status: it.Status, Staged: it.Staged, Added: it.Added, Removed: it.Removed}
	}

	ide.ChangesPane(p, ide.ChangesPaneProps{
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
				if zh {
					pg.CommitNotice = "暂无可用于生成摘要的改动"
				} else {
					pg.CommitNotice = "No changes available to summarize"
				}
				pg.bumpDomains(s, DomainRightHub)
				return
			}
			pg.CommitMsg.Set(summary)
			if zh {
				pg.CommitNotice = "已根据改动生成 Commit 摘要"
			} else {
				pg.CommitNotice = "Generated commit summary from changes"
			}
			pg.bumpDomains(s, DomainRightHub)
		},
		OnCommit: func(msg string, stagedCount int) {
			if msg == "" {
				pg.CommitNotice = locales.ProjectsEnterACommitMessage()
				pg.bumpDomains(s, DomainRightHub)
				return
			}
			if stagedCount == 0 {
				pg.CommitNotice = locales.ProjectsStageAtLeastOne()
				pg.bumpDomains(s, DomainRightHub)
				return
			}
			if _, err := git.Open(wt).CommitStaged(msg); err != nil {
				pg.CommitNotice = err.Error()
			} else {
				pg.CommitNotice = fmt.Sprintf("%s: %s", locales.ProjectsCommitted(), msg)
				pg.CommitMsg.Set("")
				pg.refreshRepoDiskState(repo)
			}
			pg.bumpDomains(s, DomainRightHub)
		},
		OnStageAll: func() {
			if err := git.Open(wt).StageAll(); err != nil {
				pg.CommitNotice = err.Error()
			} else {
				pg.CommitNotice = locales.ProjectsStagedAllChangesGit()
				pg.refreshRepoDiskState(repo)
			}
			pg.bumpDomains(s, DomainRightHub)
		},
		OnCreatePR: func() {
			notice := fmt.Sprintf("PR %s -> main", repo.Branch)
			prompt := fmt.Sprintf("Create a pull request from branch `%s` to `main` for `%s` following repository PR guidelines.", repo.Branch, repo.Name)
			pg.jumpChatFeedToLatest()
			pg.sendSessionPromptRPC(s, repo, prompt)
			pg.PRNotice = notice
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
			if pg.ux.ChangeGroupExpanded == nil {
				pg.ux.ChangeGroupExpanded = make(map[string]bool)
			}
			pg.ux.ChangeGroupExpanded[groupKey] = nextExpanded
			pg.bumpDomains(s, DomainRightHub)
		},
		OnSelectFile: func(it ide.ChangeItem) {
			cur := toProjectChange(it)
			ui := pg.activeUI()
			if ui.SelectedDiffPath == cur.Path && ui.SelectedDiffStaged == cur.Staged && (ui.DiffOldText != "" || ui.DiffNewText != "") {
				return
			}
			ui.DiffOldText, ui.DiffNewText = "", ""
			ui.SelectedDiffPath = cur.Path
			ui.SelectedDiffStaged = cur.Staged
			repoID := repo.ID
			pending := &pendingDiffLoad{repoID: repoID, wt: wt, change: cur}
			if s != nil && s.IsLiveUI() {
				pg.bumpDomains(s, DomainRightHub)
				s.Tasks().Go("git-diff-"+cur.Path, func(context.Context) {
					pg.applyPendingDiffLoad(pending)
					pg.wakeDomainsFromBackground(s, DomainRightHub)
				})
				return
			}
			pg.applyPendingDiffLoad(pending)
			pg.bumpDomains(s, DomainRightHub)
		},
		OnDiscardFile: func(it ide.ChangeItem) {
			pg.discardUnstagedFileWithUndo(s, repo, wt, toProjectChange(it))
		},
		OnToggleStageFile: func(it ide.ChangeItem) {
			pg.toggleStageFileOptimistic(s, repo, wt, toProjectChange(it))
		},
		OnSetDiffMode: func(mode design.DiffMode) {
			pg.activeUI().DiffMode = mode
			pg.bumpDomains(s, DomainRightHub)
		},
	})
}
