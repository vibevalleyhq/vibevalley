package views

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizgit "vibevalley.dev/vibevalley/gui/components/biz/git"
	bizworkspace "vibevalley.dev/vibevalley/gui/components/biz/workspace"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/workspace"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/shiki"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

func renderRightFilesTab(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	st.mu.Lock()
	tree := repo.Tree
	changes := append([]projectGitChange(nil), repo.Changes...)
	expandedDirs := make(map[string]bool, len(st.ExpandedTreeDirs))
	maps.Copy(expandedDirs, st.ExpandedTreeDirs)
	openFiles := append([]rightOpenFile(nil), st.OpenFiles...)
	activeFile := st.ActiveOpenFile
	st.mu.Unlock()

	gitStatus := computeGitTreeStatus(changes)
	openByPath := make(map[string]*rightOpenFile, len(openFiles))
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
		TreeWidth:      st.FilesTreeWidth,
		TreeVisible:    st.FilesTreeVisible,
		RenderOpenFile: func(tab bizworkspace.OpenFileTab) {
			if cur := openByPath[tab.Path]; cur != nil {
				renderProjectSourcePaneFocused(p, s, st, cur)
			}
		},
		OnBackToTree: func() {
			st.mu.Lock()
			st.ActiveOpenFile = ""
			st.mu.Unlock()
			st.bumpDomains(s, projDomainRightHub)
		},
		OnSelectOpenFile: func(path string) {
			st.mu.Lock()
			st.ActiveOpenFile = path
			st.mu.Unlock()
			st.bumpDomains(s, projDomainRightHub)
		},
		OnCloseOpenFile: func(path string) {
			st.closeOpenRightFile(s, path)
		},
		OnCollapseAll: func() {
			st.mu.Lock()
			clear(st.ExpandedTreeDirs)
			st.mu.Unlock()
			st.bumpDomains(s, projDomainRightHub)
		},
		OnToggleDir: func(id string) {
			st.toggleTreeDir(s, repo, id)
		},
		OnOpenFile: func(id string) {
			st.openFileInPrimarySource(s, repo, id)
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
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	branchNotice string,
) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	branches := append([]projectGitBranch(nil), repo.Branches...)
	worktrees := append([]projectWorktreeItem(nil), repo.Worktrees...)
	isGit := repo.IsGit
	st.mu.Unlock()

	if !isGit {
		renderNonGitEmptyState(p, s, st, repo, "projects-right-branches", "")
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
		NewBranchInput: st.NewBranchInput,
		BranchNotice:   branchNotice,
		ActiveWorktree: wt,
		Branches:       branchItems,
		Worktrees:      wtItems,
		OnCreateBranch: func(name string) {
			if err := gitCreateBranch(wt, name); err != nil {
				st.mu.Lock()
				st.BranchNotice = err.Error()
				st.mu.Unlock()
			} else {
				st.NewBranchInput.Set("")
				st.mu.Lock()
				st.BranchNotice = locales.ProjectsCreatedCheckedOut() + name
				st.mu.Unlock()
				st.refreshRepoDiskState(repo)
			}
			st.bumpDomains(s, projDomainRightHub)
		},
		OnCheckoutBranch: func(name string) {
			if err := gitCheckoutBranch(wt, name); err != nil {
				st.mu.Lock()
				st.BranchNotice = err.Error()
				st.mu.Unlock()
			} else {
				st.mu.Lock()
				st.BranchNotice = locales.ProjectsSwitchedTo() + name
				st.mu.Unlock()
				st.refreshRepoDiskState(repo)
			}
			st.bumpDomains(s, projDomainRightHub)
		},
		OnSelectWorktree: func(wItem bizgit.WorktreeItem) {
			st.mu.Lock()
			repo.ActiveWorktree = wItem.Path
			repo.Branch = wItem.Branch
			st.mu.Unlock()
			st.refreshRepoDiskState(repo)
			st.bumpDomains(s, projDomainRightHub)
		},
	})
}

func renderRightCommitsTab(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	commits := append([]projectGitCommit(nil), repo.CommitsList...)
	selHash := st.SelectedCommitHash
	selDiff := st.SelectedCommitDiff
	isGit := repo.IsGit
	st.mu.Unlock()

	if !isGit {
		renderNonGitEmptyState(p, s, st, repo, "projects-right-commits", "")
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
			st.mu.Lock()
			st.SelectedCommitHash = ""
			st.SelectedCommitDiff = ""
			st.mu.Unlock()
			st.bumpDomains(s, projDomainRightHub)
		},
		OnRefresh: func() {
			st.refreshRepoDiskState(repo)
			st.bumpDomains(s, projDomainRightHub)
		},
		OnSelectCommit: func(c bizgit.CommitItem) {
			diffText := loadRealGitCommitDiff(wt, c.Hash)
			st.mu.Lock()
			st.SelectedCommitHash = c.Hash
			st.SelectedCommitDiff = diffText
			st.mu.Unlock()
			st.bumpDomains(s, projDomainRightHub)
		},
		OnCopyDiff: func(code string) {
			platform.ClipboardWrite(code)
		},
	})
}

func renderRightTerminalTab(p components.Palette, s *shell.Shell, st *projectsViewState) {
	myui.Column().
		Label("projects-right-terminal").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			renderProjectTerminalPane(p, s, st)
		})
}

func renderCompanionGitDiff(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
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
	st.mu.Lock()
	changes := make([]projectGitChange, len(repo.Changes))
	copy(changes, repo.Changes)
	isGit := repo.IsGit
	gitErr := repo.GitError
	st.mu.Unlock()

	if !isGit {
		renderNonGitEmptyState(p, s, st, repo, "projects-companion-diff", gitErr)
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
	toProjectChange := func(it bizgit.ChangeItem) projectGitChange {
		return projectGitChange{Path: it.Path, Status: it.Status, Staged: it.Staged, Added: it.Added, Removed: it.Removed}
	}

	bizgit.ChangesPane(p, bizgit.ChangesPaneProps{
		Zh:                 zh,
		CommitMsg:          st.CommitMsg,
		ListWidth:          st.ChangesListWidth,
		Changes:            changeItems,
		CommitsCount:       int(repo.Commits),
		DiffMode:           diffMode,
		SelectedDiffPath:   selectedDiffPath,
		SelectedDiffStaged: selectedDiffStaged,
		DiffOldText:        diffOldText,
		DiffNewText:        diffNewText,
		CommitNotice:       commitNotice,
		PRNotice:           prNotice,
		IsGroupExpanded:    st.isChangeGroupExpanded,
		OnGenerateCommitMsg: func() {
			summary := generateCommitMessageFromChanges(changes)
			if summary == "" {
				st.mu.Lock()
				if zh {
					st.CommitNotice = "暂无可用于生成摘要的改动"
				} else {
					st.CommitNotice = "No changes available to summarize"
				}
				st.mu.Unlock()
				st.bumpDomains(s, projDomainRightHub)
				return
			}
			st.CommitMsg.Set(summary)
			st.mu.Lock()
			if zh {
				st.CommitNotice = "已根据改动生成 Commit 摘要"
			} else {
				st.CommitNotice = "Generated commit summary from changes"
			}
			st.mu.Unlock()
			st.bumpDomains(s, projDomainRightHub)
		},
		OnCommit: func(msg string, stagedCount int) {
			if msg == "" {
				st.mu.Lock()
				st.CommitNotice = locales.ProjectsEnterACommitMessage()
				st.mu.Unlock()
				st.bumpDomains(s, projDomainRightHub)
				return
			}
			if stagedCount == 0 {
				st.mu.Lock()
				st.CommitNotice = locales.ProjectsStageAtLeastOne()
				st.mu.Unlock()
				st.bumpDomains(s, projDomainRightHub)
				return
			}
			if _, err := gitCommitStaged(wt, msg); err != nil {
				st.mu.Lock()
				st.CommitNotice = err.Error()
				st.mu.Unlock()
			} else {
				st.mu.Lock()
				st.CommitNotice = fmt.Sprintf("%s: %s", locales.ProjectsCommitted(), msg)
				st.mu.Unlock()
				st.CommitMsg.Set("")
				st.refreshRepoDiskState(repo)
			}
			st.bumpDomains(s, projDomainRightHub)
		},
		OnStageAll: func() {
			if err := gitStageAll(wt); err != nil {
				st.mu.Lock()
				st.CommitNotice = err.Error()
				st.mu.Unlock()
			} else {
				st.mu.Lock()
				st.CommitNotice = locales.ProjectsStagedAllChangesGit()
				st.mu.Unlock()
				st.refreshRepoDiskState(repo)
			}
			st.bumpDomains(s, projDomainRightHub)
		},
		OnCreatePR: func() {
			notice := fmt.Sprintf("PR %s -> main", repo.Branch)
			if s.Bridge != nil {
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
			st.mu.Lock()
			st.PRNotice = notice
			st.mu.Unlock()
			st.bumpDomains(s, projDomainRightHub)
		},
		OnAIReview: func() {
			prompt := buildGitDiffReviewPrompt(wt, changes, zh)
			st.jumpChatFeedToLatest()
			st.sendSessionPromptRPC(s, repo, prompt)
		},
		OnRefresh: func() {
			st.refreshRepoDiskState(repo)
			st.bumpDomains(s, projDomainRightHub)
		},
		OnToggleGroup: func(groupKey string, nextExpanded bool) {
			st.mu.Lock()
			if st.ux.ChangeGroupExpanded == nil {
				st.ux.ChangeGroupExpanded = make(map[string]bool)
			}
			st.ux.ChangeGroupExpanded[groupKey] = nextExpanded
			st.mu.Unlock()
			st.bumpDomains(s, projDomainRightHub)
		},
		OnSelectFile: func(it bizgit.ChangeItem) {
			cur := toProjectChange(it)
			st.mu.Lock()
			st.SelectedDiffPath = cur.Path
			st.SelectedDiffStaged = cur.Staged
			repoID := repo.ID
			st.mu.Unlock()
			pending := &pendingDiffLoad{repoID: repoID, wt: wt, change: cur}
			if platform.IsAppRunning() {
				st.bumpDomains(s, projDomainRightHub)
				st.runBackgroundTask("git-diff-"+cur.Path, func(context.Context) {
					st.applyPendingDiffLoad(pending)
					st.wakeDomainsFromBackground(s, projDomainRightHub)
				})
				return
			}
			st.applyPendingDiffLoad(pending)
			st.bumpDomains(s, projDomainRightHub)
		},
		OnDiscardFile: func(it bizgit.ChangeItem) {
			st.discardUnstagedFileWithUndo(s, repo, wt, toProjectChange(it))
		},
		OnToggleStageFile: func(it bizgit.ChangeItem) {
			st.toggleStageFileOptimistic(s, repo, wt, toProjectChange(it))
		},
		OnSetDiffMode: func(mode widgets.DiffMode) {
			st.mu.Lock()
			st.DiffMode = mode
			st.mu.Unlock()
			st.bumpDomains(s, projDomainRightHub)
		},
	})
}

func renderCompanionTrajectoryMinimap(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	st.mu.Lock()
	var sid string
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
		sid = sw.SessionID()
	}
	events := append([]protocol.SessionEvent(nil), st.SessionEvents[sid]...)
	st.mu.Unlock()

	editedFiles := ExtractHudEditedFiles(events)

	myui.Column().
		Label("projects-companion-history").
		Style(style.Padding(12), style.Gap(10), style.Width(style.Percent(100))).
		Children(func() {
			if len(editedFiles) > 0 {
				myui.Column().Style(style.Gap(4)).Children(func() {
					myui.Textf("%s (%d)", locales.ProjectsEditedFiles(), len(editedFiles)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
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
								st.openFileInPrimarySource(s, repo, item.Path)
							}).
							Children(func() {
								components.Icon("file", 12, p.Accent)
								myui.Text(item.Path).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(11.5),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if item.Added > 0 || item.Removed > 0 {
									myui.Textf("+%d -%d", item.Added, item.Removed).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
							})
					}
				})
			}

			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					components.CompactIconButton("back", locales.CommonFiles(), components.CompactToneDefault, p).
						Label("trajectory-back-files").
						OnClick(func() {
							st.switchRightHubTab(s, rightTabFiles, false)
						})
					myui.Text(locales.ProjectsExecutionTrajectory()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
				})
				if sid != "" {
					components.IconButton("refresh", locales.ProjectsRefreshTrajectory(), false, p).OnClick(func() {
						st.loadSessionEventsRPC(s, sid)
						st.bumpDomains(s, projDomainRightHub|projDomainFeed)
					})
				}
			})
			if len(events) == 0 {
				myui.Text(locales.ProjectsNoPersistedTrajectoryEvents()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Faint),
					style.Padding(6),
				)
				return
			}
			stepDurations := ComputeStepDurations(events)
			zh := s != nil && s.Locale == protocol.LocaleZh
			for _, ev := range events {
				cur := ev
				if cur.Type == protocol.SessionEventTypeLlmUsage || cur.Type == protocol.SessionEventTypeRunStart || cur.Type == protocol.SessionEventTypeRunEnd {
					continue
				}
				dotCol := p.Leaf
				if cur.IsFailure() || (cur.Ok != nil && !*cur.Ok) {
					dotCol = p.Berry
				} else if cur.Type == protocol.SessionEventTypePermissionRequest || cur.Type == protocol.SessionEventTypeInteractionRequest {
					dotCol = p.Wheat
				} else if cur.Type == protocol.SessionEventTypeAssistantThinking {
					dotCol = p.Muted
				} else if cur.Type == protocol.SessionEventTypeToolCall && cur.Ok == nil {
					dotCol = p.Water
				}
				title := string(cur.Type)
				detail := cur.Summary()
				var pv ToolPreviewData
				isTool := cur.Type == protocol.SessionEventTypeToolCall
				switch cur.Type {
				case protocol.SessionEventTypeUserMessage:
					if zh {
						title = "用户消息"
					} else {
						title = "User"
					}
				case protocol.SessionEventTypeAssistantMessage:
					if zh {
						title = "回复"
					} else {
						title = "Assistant"
					}
				case protocol.SessionEventTypeAssistantThinking:
					if zh {
						title = "深度思考"
					} else {
						title = "Thinking"
					}
				case protocol.SessionEventTypeToolCall:
					pv = BuildToolPreview(cur)
					verb := ToolOperationVerb(cur, pv, zh)
					if verb != "" {
						title = verb
					} else {
						title = pv.ToolName
					}
					detail = pv.Title
				}
				dur := FormatChatDurationLocale(stepDurations[cur.Seq], zh)
				myui.Column().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(7, 10, 7, 10),
						style.Gap(4),
						style.Radius(8),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
								components.StatusDot(6, dotCol)
								myui.Text(title).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
							})
							myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
								if isTool {
									renderToolHeaderChips(p, pv, zh)
								}
								if dur != "" {
									myui.Text(dur).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(10.5),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
							})
						})
						if txt := strings.TrimSpace(detail); txt != "" {
							fam := components.DefaultTypography.Sans
							if isTool && (pv.Kind == ToolPreviewRead || pv.Kind == ToolPreviewEdit || pv.Kind == ToolPreviewSearch || (pv.Kind == ToolPreviewBash && pv.Description == "")) {
								fam = components.DefaultTypography.Mono
							}
							myui.Text(projectsTruncateRunes(txt, 96)).Style(
								style.Font(fam),
								style.FontSize(11.5),
								style.TextColor(p.Muted),
							)
						}
					})
			}
		})
}

func renderProjectsEmptyState(p components.Palette, s *shell.Shell, _ *projectsViewState) {
	// Quiet centered muted text matching real pane_layout.rs:21-38 (zero giant card!)
	myui.Column().
		Label("projects-empty-state").
		Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(32)).
		Children(func() {
			myui.Text(locales.ProjectsNoProjectOpenYet()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(400),
				style.TextColor(p.Muted),
			)
		})
}

func (st *projectsViewState) switchRightHubTab(s *shell.Shell, tab rightHubTab, toggleIfSame bool) {
	st.mu.Lock()
	if toggleIfSame && st.RightPaneOpen && st.ActiveRightTab == tab {
		st.RightPaneOpen = false
	} else {
		st.RightPaneOpen = true
		st.ActiveRightTab = tab
	}
	st.markProjectsPersistDirtyLocked()
	st.mu.Unlock()
	st.schedulePersistProjectsState(s)
	st.bumpDomains(s, projDomainRightHub)
}

func (st *projectsViewState) openOrFocusRightTerminal(p components.Palette, s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	st.RightPaneOpen = true
	st.ActiveRightTab = rightTabTerminal
	if len(st.RightTerminals) == 0 {
		seq := st.NextTabSeq
		st.NextTabSeq++
		tid := fmt.Sprintf("term-%d", seq)
		st.RightTerminals = append(st.RightTerminals, rightTerminalTab{
			TermID: tid,
			Title:  fmt.Sprintf("%s %d", shellDisplayTitle(resolveLoginShell()), seq),
		})
		st.ActiveRightTermID = tid
		st.ensurePTYLocked(s, tid, wt, p.Terminal)
		repo.Layout.OpenCompanion(workspace.NewTerminalPane(tid))
	} else if st.ActiveRightTermID == "" {
		st.ActiveRightTermID = st.RightTerminals[0].TermID
	}
	st.mu.Unlock()
	st.bumpDomains(s, projDomainRightHub)
}

func (st *projectsViewState) openNewRightTerminal(p components.Palette, s *shell.Shell, repo *projectRepoEntry) {
	st.mu.Lock()
	st.SessionMenuOpenID = ""
	st.mu.Unlock()
	st.openOrFocusRightTerminal(p, s, repo)
}

func (st *projectsViewState) closeRightTerminal(s *shell.Shell, termID string) {
	st.mu.Lock()
	st.closePTYLocked(termID)
	next := make([]rightTerminalTab, 0, len(st.RightTerminals))
	for _, rt := range st.RightTerminals {
		if rt.TermID != termID {
			next = append(next, rt)
		}
	}
	st.RightTerminals = next
	if st.ActiveRightTermID == termID {
		if len(next) > 0 {
			st.ActiveRightTermID = next[len(next)-1].TermID
		} else {
			st.ActiveRightTermID = ""
		}
	}
	st.mu.Unlock()
	st.bumpDomains(s, projDomainRightHub)
}

func (st *projectsViewState) closeOpenRightFile(s *shell.Shell, path string) {
	st.mu.Lock()
	next := make([]rightOpenFile, 0, len(st.OpenFiles))
	for _, f := range st.OpenFiles {
		if f.Path != path {
			next = append(next, f)
		}
	}
	st.OpenFiles = next
	if st.ActiveOpenFile == path {
		if len(next) > 0 {
			st.ActiveOpenFile = next[len(next)-1].Path
		} else {
			st.ActiveOpenFile = ""
		}
	}
	st.mu.Unlock()
	st.schedulePersistProjectsState(s)
	st.bumpDomains(s, projDomainRightHub)
}

func (st *projectsViewState) selectRepo(s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	var tabID workspace.TabID
	var sid, rt, cwd string
	st.mu.Lock()
	st.ExpandedRepos[repo.ID] = true
	st.SelectedCommitHash = ""
	st.SelectedCommitDiff = ""
	st.DiffOldText = ""
	st.DiffNewText = ""
	st.CommitNotice = ""
	st.PRNotice = ""
	st.BranchNotice = ""
	clear(st.ExpandedTreeDirs)
	if sess := repo.Layout.ActiveSessionPtr(); sess != nil {
		tabID = sess.Chat.ID
		sid = sess.SessionID()
		rt = sess.Chat.Kind.Runtime
		cwd = sess.CWD()
	}
	st.mu.Unlock()
	st.activateSession(s, repo, tabID, sid, cwd, rt, true)
}

func (st *projectsViewState) mountRepoPath(s *shell.Shell, rawPath string) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		st.mu.Lock()
		st.MountError = locales.ProjectsPleaseEnterALocal()
		st.mu.Unlock()
		st.bump(s)
		return
	}
	if strings.HasPrefix(clean, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			clean = filepath.Join(home, clean[2:])
		}
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		st.mu.Lock()
		st.MountError = locales.ProjectsDirectoryNotFound() + clean
		st.mu.Unlock()
		st.bump(s)
		return
	}

	name := filepath.Base(clean)
	if s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointRepoValidate.Op(), protocol.NewRepo{Name: name}); err != nil {
			st.mu.Lock()
			st.MountError = err.Error()
			st.mu.Unlock()
			s.NotifyError(locales.ProjectsMountLocalRepo(), err)
			st.bump(s)
			return
		}
		if _, err := s.Bridge.Call(ctx, protocol.EndpointRepoMount.Op(), protocol.MountRepo{Path: clean, Name: new(name)}); err != nil {
			st.mu.Lock()
			st.MountError = err.Error()
			st.mu.Unlock()
			s.NotifyError(locales.ProjectsMountLocalRepo(), err)
			st.bump(s)
			return
		}
	}

	entry := buildRealProjectRepoEntry(name, clean, nil, s.Bridge.Sessions().Sessions)
	st.mu.Lock()
	st.Repos = append(st.Repos, entry)
	st.ActiveRepoID = entry.ID
	st.ExpandedRepos[entry.ID] = true
	st.MountFormOpen = false
	st.MountError = ""
	pendingDiff := st.syncActiveRepoSelectionLocked(entry)
	st.mu.Unlock()
	st.applyPendingDiffLoad(pendingDiff)
	st.MountPathInput.Set("")
	st.bump(s)
}

func (st *projectsViewState) openFileInPrimarySource(s *shell.Shell, repo *projectRepoEntry, relPath string) {
	cleanRel, focusLine := parseFilePathAndLine(relPath)
	if cleanRel != "" {
		relPath = cleanRel
	}
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	content, err := readRealRepoFile(wt, relPath)
	lang := detectShikiLanguage(relPath)

	entry := rightOpenFile{
		Path:  relPath,
		Title: filepath.Base(relPath),
		Lang:  lang,
	}
	if err != nil {
		entry.ErrMsg = err.Error()
	} else {
		entry.Content = content
	}

	st.mu.Lock()
	st.SelectedFilePath = relPath
	st.SelectedFileLang = lang
	st.SelectedFileContent = entry.Content
	st.SelectedFileError = entry.ErrMsg
	st.RightPaneOpen = true
	st.ActiveRightTab = rightTabFiles
	st.ActiveOpenFile = relPath

	found := false
	for i := range st.OpenFiles {
		if st.OpenFiles[i].Path == relPath {
			st.OpenFiles[i] = entry
			found = true
			break
		}
	}
	if !found {
		st.OpenFiles = append(st.OpenFiles, entry)
	}
	repo.Layout.OpenCompanion(workspace.NewFilePane(relPath))
	st.markProjectsPersistDirtyLocked()
	st.mu.Unlock()
	st.markFileFocusHighlight(s, relPath, focusLine)
	st.ensureRightPaneWideForSplit(680)
	if st.FilesTreeVisible != nil {
		st.FilesTreeVisible.Set(true)
	}
	st.SelectedFileID.Set(relPath)
	st.schedulePersistProjectsState(s)
	st.bumpDomains(s, projDomainRightHub)
}

func (st *projectsViewState) ensureRightPaneWideForSplit(minW float32) {
	if st != nil && st.RightPaneWidth != nil && st.RightPaneWidth.Peek() < minW {
		st.RightPaneWidth.Set(minW)
	}
}

func projectsTruncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

func detectShikiLanguage(path string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext == "" || shiki.IsPlainLang(ext) {
		return "text"
	}
	switch ext {
	case "go", "json", "yaml", "yml", "toml", "sh", "bash", "zsh", "sql", "html", "css", "py", "python":
		return ext
	case "ts", "tsx":
		return "typescript"
	case "js", "jsx", "mjs":
		return "javascript"
	case "md", "markdown":
		return "markdown"
	case "rs":
		return "rust"
	default:
		return "go"
	}
}
