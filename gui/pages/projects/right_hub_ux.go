package projects

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// ── #045, #056, #066: Keyboard Session Switching, Optimistic New, Archive Undo

func (pg *Page) cycleActiveRepoSession(s *shell.Shell, delta int) bool {
	pg.mu.Lock()
	repo := pg.activeRepoLocked()
	if repo == nil || len(repo.Layout.Sessions) <= 1 {
		pg.mu.Unlock()
		return false
	}
	n := len(repo.Layout.Sessions)
	nextIdx := (repo.Layout.ActiveSession + delta + n) % n
	target := repo.Layout.Sessions[nextIdx]
	tabID := target.Chat.ID
	sid := target.SessionID()
	cwd := target.CWD()
	rt := target.Chat.Kind.Runtime
	pg.mu.Unlock()

	pg.activateSession(s, repo, tabID, sid, cwd, rt, false)
	return true
}

func (pg *Page) openNewSessionOptimistic(s *shell.Shell, repo *RepoEntry) string {
	if repo == nil {
		pg.mu.Lock()
		repo = pg.activeRepoLocked()
		pg.mu.Unlock()
	}
	if repo == nil {
		return ""
	}
	placeholderTitle := "New Chat"
	if s != nil && s.Locale == protocol.LocaleZh {
		placeholderTitle = "新对话"
	}
	curDraft := ""
	if pg.ChatDraft != nil {
		curDraft = pg.ChatDraft.Peek()
	}
	pg.mu.Lock()
	pg.saveActiveSessionUILocked(curDraft)
	pg.ActiveRepoID = repo.ID
	pg.ExpandedRepos[repo.ID] = true
	rt := pg.ActiveRuntime
	if rt == "" {
		rt, _ = PickPreferredRuntime(pg.Runtimes, "", false)
	}
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	tCopy := placeholderTitle
	repo.Layout.OpenChatSession("", rt, wt, &tCopy)
	newKey := pg.sessionKeyForRepoSessionLocked(repo, "")
	nextDraft, nextFile := pg.restoreSessionUILocked(newKey, rt)
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()

	pg.notifySelectSession("")
	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.schedulePersistProjectsState(s)
	pg.focusComposerInput()
	pg.bump(s)

	if platform.IsAppRunning() {
		tg.Go("projects-open-session-"+repo.ID, func(_ context.Context) {
			pg.openWorkspaceSessionRPC(s, repo, "")
			pg.wakeFromBackground(s)
		})
		return ""
	}
	return pg.openWorkspaceSessionRPC(s, repo, "")
}

func (pg *Page) archiveActiveSessionWithUndo(s *shell.Shell) {
	pg.mu.Lock()
	repo := pg.activeRepoLocked()
	var tabID workspace.TabID
	var sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			tabID, sid = sw.Chat.ID, sw.SessionID()
		}
	}
	pg.mu.Unlock()
	if repo != nil && tabID != 0 {
		pg.archiveSessionWithUndo(s, repo, tabID, sid)
	}
}

// archiveSessionWithUndo removes a session immediately and offers a 5s Undo toast (#066).
func (pg *Page) archiveSessionWithUndo(s *shell.Shell, repo *RepoEntry, tabID workspace.TabID, sessionID string) {
	if repo == nil {
		return
	}
	pg.mu.Lock()
	tabIdx := -1
	var snap archivedSessionSnapshot
	for i, sw := range repo.Layout.Sessions {
		if sw.Chat.ID == tabID || (sessionID != "" && sw.SessionID() == sessionID) {
			tabIdx = i
			title := ""
			if sw.Chat.Kind.Title != nil {
				title = *sw.Chat.Kind.Title
			}
			snap = archivedSessionSnapshot{
				RepoID: repo.ID, TabIndex: i, SessionID: sw.SessionID(),
				Runtime: sw.Chat.Kind.Runtime, CWD: sw.CWD(), Title: title,
				Events: append([]protocol.SessionEvent(nil), pg.SessionEvents[sw.SessionID()]...),
			}
			if ui := pg.SessionUI["sess:"+sw.SessionID()]; ui != nil {
				copyUI := *ui
				snap.UI = &copyUI
			}
			break
		}
	}
	if tabIdx < 0 {
		pg.mu.Unlock()
		return
	}
	pg.ux.LastArchivedSession = &snap
	for _, ct := range repo.Layout.CloseTab(tabID) {
		if ct.Kind.Kind == workspace.PaneTerminal && ct.Kind.TerminalID != "" {
			pg.closePTYLocked(ct.Kind.TerminalID)
		}
	}
	if len(repo.Layout.Sessions) == 0 {
		repo.Layout.OpenChatSession("", pg.defaultSessionUILocked("").ActiveRuntime, repo.Path, new("Antigravity"))
	}
	var nextSID, nextRT string
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
		nextSID, nextRT = sw.SessionID(), sw.Chat.Kind.Runtime
	}
	nextDraft, nextFile := pg.restoreSessionUILocked(pg.sessionKeyForRepoSessionLocked(repo, nextSID), nextRT)
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()

	pg.notifySelectSession(nextSID)
	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.hydrateRestoredSessionFilesAsync(s, repo)
	pg.schedulePersistProjectsState(s)
	pg.bump(s)

	var undone atomic.Bool
	title := "Session archived"
	if s != nil && s.Locale == protocol.LocaleZh {
		title = "已归档会话"
	}
	if s != nil {
		captured := snap
		s.NotifyUndo(title, captured.Title, "", 5*time.Second, func() {
			undone.Store(true)
			pg.restoreArchivedSession(s, captured)
		})
	}
	if sessionID != "" && s != nil && s.Bridge != nil && platform.IsAppRunning() {
		tg.Go("archive-session-commit-"+sessionID, func(ctx context.Context) {
			timer := time.NewTimer(5200 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
			case <-timer.C:
				if !undone.Load() {
					rpcCtx, cancel := rpcTimeoutCtx()
					defer cancel()
					_, _ = s.Bridge.Call(rpcCtx, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: sessionID})
				}
			}
		})
	}
}

func (pg *Page) restoreArchivedSession(s *shell.Shell, snap archivedSessionSnapshot) {
	pg.mu.Lock()
	var repo *RepoEntry
	for _, r := range pg.Repos {
		if r.ID == snap.RepoID {
			repo = r
			break
		}
	}
	if repo == nil {
		pg.mu.Unlock()
		return
	}
	var titlePtr *string
	if snap.Title != "" {
		tCopy := snap.Title
		titlePtr = &tCopy
	}
	cwd := snap.CWD
	if cwd == "" {
		cwd = repo.Path
	}
	repo.Layout.OpenChatSession(snap.SessionID, snap.Runtime, cwd, titlePtr)
	if snap.TabIndex >= 0 && snap.TabIndex < len(repo.Layout.Sessions)-1 {
		last := repo.Layout.Sessions[len(repo.Layout.Sessions)-1]
		rest := repo.Layout.Sessions[:len(repo.Layout.Sessions)-1]
		reordered := make([]workspace.SessionWorkspace, 0, len(repo.Layout.Sessions))
		reordered = append(reordered, rest[:snap.TabIndex]...)
		reordered = append(reordered, last)
		reordered = append(reordered, rest[snap.TabIndex:]...)
		repo.Layout.Sessions = reordered
		repo.Layout.ActiveSession = snap.TabIndex
	}
	if snap.SessionID != "" {
		if snap.UI != nil {
			pg.ensureSessionUIMapLocked()
			pg.SessionUI["sess:"+snap.SessionID] = snap.UI
		}
		if len(snap.Events) > 0 {
			pg.SessionEvents[snap.SessionID] = snap.Events
		}
	}
	nextDraft, nextFile := pg.restoreSessionUILocked(pg.sessionKeyForRepoSessionLocked(repo, snap.SessionID), snap.Runtime)
	pg.mu.Unlock()
	pg.notifySelectSession(snap.SessionID)
	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.hydrateRestoredSessionFilesAsync(s, repo)
	pg.schedulePersistProjectsState(s)
	pg.bump(s)
}

// ── #029: File Open 1.2s Highlight & Center Scroll ──────────────────────────

func parseFilePathAndLine(raw string) (string, int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0
	}
	parts := strings.Split(s, ":")
	if len(parts) >= 2 {
		if n, err := strconv.Atoi(parts[len(parts)-1]); err == nil && n > 0 {
			if len(parts) >= 3 {
				if ln, err2 := strconv.Atoi(parts[len(parts)-2]); err2 == nil && ln > 0 {
					return strings.Join(parts[:len(parts)-2], ":"), ln
				}
			}
			return strings.Join(parts[:len(parts)-1], ":"), n
		}
	}
	return s, 0
}

func (pg *Page) markFileFocusHighlight(s *shell.Shell, cleanPath string, line int) {
	pg.mu.Lock()
	pg.ux.FileFocusPath = cleanPath
	pg.ux.FileFocusLine = line
	pg.ux.FileFocusUntil = time.Now().Add(1200 * time.Millisecond)
	if pg.ux.FileFocusScroll == nil {
		pg.ux.FileFocusScroll = myui.NewScrollState()
	}
	scroll := pg.ux.FileFocusScroll
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()
	if scroll != nil {
		if line > 1 {
			scroll.ScrollTo(0, float32(max(0, line-8))*18)
		} else {
			scroll.ScrollTo(0, 0)
		}
	}
	if platform.IsAppRunning() {
		tg.Go("file-focus-fade-"+cleanPath, func(ctx context.Context) {
			timer := time.NewTimer(1250 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
			case <-timer.C:
				pg.wakeDomainsFromBackground(s, DomainRightHub)
			}
		})
	}
}

func renderProjectSourcePaneFocused(p components.Palette, s *shell.Shell, pg *Page, open *RightOpenFile) {
	if open == nil {
		renderProjectSourcePane(p, s, "", "", "", "")
		return
	}
	pg.mu.Lock()
	highlighted := pg.ux.FileFocusPath == open.Path && time.Now().Before(pg.ux.FileFocusUntil)
	focusLine := pg.ux.FileFocusLine
	if pg.ux.FileFocusScroll == nil {
		pg.ux.FileFocusScroll = myui.NewScrollState()
	}
	scroll := pg.ux.FileFocusScroll
	pg.mu.Unlock()
	if !highlighted || open.ErrMsg != "" {
		renderProjectSourcePane(p, s, open.Path, open.Content, open.Lang, open.ErrMsg)
		return
	}
	lang := open.Lang
	if lang == "" {
		lang = detectShikiLanguage(open.Path)
	}
	codeLines := widgets.ShikiHighlight(lang, open.Content, p.Dark)
	if len(codeLines) == 0 {
		codeLines = widgets.PlainCodeLines(open.Content, p.CodeInk)
	}
	myui.Column().Label("projects-source-pane").Style(style.Grow(1), style.MinHeight(0), style.Padding(12), style.Gap(8), style.Background(p.Page)).Children(func() {
		myui.Row().
			Style(style.Height(32), style.PaddingX(10), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(7), style.Background(p.Selected), style.BorderWidth(1), style.BorderColor(p.Accent), style.NoShrink(true)).
			Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					components.Icon("file", 13.5, p.Accent)
					myui.Text(open.Path).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
					if focusLine > 0 {
						components.PillBadge(fmt.Sprintf("L%d", focusLine), p)
					}
				})
				components.IconButton("copy", locales.ProjectsCopySource(), false, p).OnClick(func() { platform.ClipboardWrite(open.Content) })
			})
		components.ScrollContainer(p, func() {
			myui.Column().Style(style.Padding(6, 0, 6, 0), style.Width(style.Percent(100))).Children(func() {
				const rowH = float32(18)
				startIdx, endIdx := 0, len(codeLines)
				if len(codeLines) > 160 {
					center := max(0, focusLine-1)
					startIdx = max(0, center-80)
					endIdx = min(len(codeLines), startIdx+160)
				}
				if startIdx > 0 {
					myui.Box().Style(style.Height(style.Px(float32(startIdx) * rowH)))
				}
				for idx := startIdx; idx < endIdx; idx++ {
					cl := codeLines[idx]
					lineNum := cl.Number
					if lineNum <= 0 {
						lineNum = idx + 1
					}
					isTarget := focusLine > 0 && lineNum == focusLine
					rowBg, numCol := style.Transparent, p.Faint
					if isTarget {
						rowBg, numCol = p.WarnSoft, p.Accent
					}
					var b strings.Builder
					for _, tok := range cl.Tokens {
						b.WriteString(tok.Text)
					}
					row := myui.Row().Style(style.Width(style.Percent(100)), style.MinHeight(18), style.Padding(1, 10, 1, 8), style.Gap(10), style.Background(rowBg))
					if isTarget {
						row.Label("source-line-highlighted")
					}
					row.Children(func() {
						myui.Textf("%4d", lineNum).Style(style.Width(32), style.NoShrink(true), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(numCol))
						myui.Text(b.String()).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.CodeInk))
					})
				}
				if rem := len(codeLines) - endIdx; rem > 0 {
					myui.Box().Style(style.Height(style.Px(float32(rem) * rowH)))
				}
			})
		}).TrackScroll(scroll).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Radius(8), style.Background(p.CodeBg), style.BorderWidth(1), style.BorderColor(p.Line))
	})
}

// ── #017, #057, #071, #078, #089, #100, #101: Git Changes & Terminal Intent ──

func partitionGitChanges(changes []GitChange) (staged, unstaged, untracked []GitChange) {
	for _, ch := range changes {
		switch {
		case ch.Staged:
			staged = append(staged, ch)
		case ch.Status == "A" || ch.Status == "?":
			untracked = append(untracked, ch)
		default:
			unstaged = append(unstaged, ch)
		}
	}
	return staged, unstaged, untracked
}

func (pg *Page) isChangeGroupExpanded(groupKey string, hasTrackedChanges bool) bool {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	if pg.ux.ChangeGroupExpanded != nil {
		if v, ok := pg.ux.ChangeGroupExpanded[groupKey]; ok {
			return v
		}
	}
	return !(groupKey == "untracked" && hasTrackedChanges)
}

func (pg *Page) toggleStageFileOptimistic(s *shell.Shell, repo *RepoEntry, wt string, cur GitChange) {
	pg.mu.Lock()
	prevChanges := slices.Clone(repo.Changes)
	nextStaged := !cur.Staged
	for i := range repo.Changes {
		if repo.Changes[i].Path == cur.Path && repo.Changes[i].Staged == cur.Staged {
			repo.Changes[i].Staged = nextStaged
			break
		}
	}
	if pg.SelectedDiffPath == cur.Path && pg.SelectedDiffStaged == cur.Staged {
		pg.SelectedDiffStaged = nextStaged
	}
	pg.mu.Unlock()
	pg.bumpDomains(s, DomainRightHub)

	runGit := func() {
		var err error
		if cur.Staged {
			err = gitUnstageFile(wt, cur.Path)
		} else {
			err = gitStageFile(wt, cur.Path)
		}
		if err != nil {
			pg.mu.Lock()
			repo.Changes = prevChanges
			pg.CommitNotice = err.Error()
			pg.mu.Unlock()
			return
		}
		pg.refreshRepoDiskState(repo)
	}
	if platform.IsAppRunning() {
		pg.runBackgroundTask("git-stage-"+cur.Path, func(context.Context) {
			runGit()
			pg.wakeDomainsFromBackground(s, DomainRightHub)
		})
		return
	}
	runGit()
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) discardUnstagedFileWithUndo(s *shell.Shell, repo *RepoEntry, wt string, cur GitChange) {
	if repo == nil || cur.Staged || cur.Path == "" {
		return
	}
	fullPath := filepath.Join(wt, filepath.FromSlash(cur.Path))
	snap := discardFileSnapshot{RepoID: repo.ID, Worktree: wt, RelPath: cur.Path, Untracked: cur.Status == "A" || cur.Status == "?", Mode: 0o644}
	if info, err := os.Stat(fullPath); err == nil && !info.IsDir() {
		snap.Existed, snap.Mode = true, info.Mode()
		if data, rerr := os.ReadFile(fullPath); rerr == nil {
			snap.Content = data
		}
	}
	var err error
	if snap.Untracked {
		err = os.Remove(fullPath)
	} else {
		_, err = runGitCommand(wt, "checkout", "--", cur.Path)
	}
	if err != nil {
		pg.mu.Lock()
		pg.CommitNotice = err.Error()
		pg.mu.Unlock()
		pg.bumpDomains(s, DomainRightHub)
		return
	}
	pg.mu.Lock()
	pg.ux.DiscardUndoStack = append(pg.ux.DiscardUndoStack, snap)
	pg.mu.Unlock()
	pg.refreshRepoDiskState(repo)
	pg.bumpDomains(s, DomainRightHub)
	if s != nil {
		title, undoLbl := "File restored", "Undo discard"
		if s.Locale == protocol.LocaleZh {
			title, undoLbl = "已还原文件", "撤销还原"
		}
		captured := snap
		s.NotifyUndo(title, captured.RelPath, undoLbl, 6*time.Second, func() {
			target := filepath.Join(captured.Worktree, filepath.FromSlash(captured.RelPath))
			if captured.Existed {
				_ = os.MkdirAll(filepath.Dir(target), 0o755)
				_ = os.WriteFile(target, captured.Content, captured.Mode)
			} else {
				_ = os.Remove(target)
			}
			pg.refreshRepoDiskState(repo)
			pg.bumpDomains(s, DomainRightHub)
		})
	}
}

func renderNonGitEmptyState(p components.Palette, s *shell.Shell, pg *Page, repo *RepoEntry, label, gitErr string) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	title := "Not a Git repository yet"
	desc := "Initialize Git here to inspect diffs, manage branches, view commit history, and ask AI to review changes."
	btnText := "Initialize Git Repository (git init)"
	if zh {
		title = "当前文件夹尚未初始化 Git 仓库"
		desc = "初始化后即可在此查看变更 Diff、分支、提交历史，并一键让 AI 审查改动。"
		btnText = "初始化 Git 仓库 (git init)"
	}
	if gitErr != "" {
		desc = gitErr
	}
	myui.Column().Label(label).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(24), style.Gap(10)).Children(func() {
		myui.Box().Style(style.Width(42), style.Height(42), style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
			components.Icon("branch", 20, p.Accent)
		})
		myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
		myui.Text(desc).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted), style.MaxWidth(280))
		components.ActionButtonWithIcon("add", btnText, components.ButtonPrimary, p).
			Label("projects-git-init").
			Style(style.Height(28)).
			OnClick(func() {
				if _, err := runGitCommand(wt, "init"); err != nil {
					pg.mu.Lock()
					pg.CommitNotice = err.Error()
					pg.mu.Unlock()
					pg.bumpDomains(s, DomainRightHub)
					return
				}
				pg.refreshRepoDiskState(repo)
				pg.mu.Lock()
				if zh {
					pg.CommitNotice = "已初始化 Git 仓库"
				} else {
					pg.CommitNotice = "Initialized Git repository"
				}
				pg.mu.Unlock()
				pg.bumpDomains(s, DomainRightHub)
			})
	})
}

func generateCommitMessageFromChanges(changes []GitChange) string {
	var target []GitChange
	for _, ch := range changes {
		if ch.Staged {
			target = append(target, ch)
		}
	}
	if len(target) == 0 {
		target = changes
	}
	if len(target) == 0 {
		return ""
	}
	allTests, allDocs, anyAdded := true, true, false
	added, removed := 0, 0
	names := make([]string, 0, min(3, len(target)))
	scope := ""
	for _, ch := range target {
		low := strings.ToLower(ch.Path)
		if !strings.Contains(low, "_test.") && !strings.Contains(low, ".test.") && !strings.Contains(low, "tests/") {
			allTests = false
		}
		if !strings.HasSuffix(low, ".md") && !strings.HasPrefix(low, "docs/") {
			allDocs = false
		}
		if ch.Status == "A" {
			anyAdded = true
		}
		added += ch.Added
		removed += ch.Removed
		if len(names) < 3 {
			names = append(names, filepath.Base(ch.Path))
		}
		dir := filepath.Base(filepath.Dir(filepath.ToSlash(ch.Path)))
		if scope == "" && dir != "." && dir != "/" {
			scope = dir
		}
	}
	kind := "fix"
	switch {
	case allTests:
		kind = "test"
	case allDocs:
		kind = "docs"
	case anyAdded:
		kind = "feat"
	}
	prefix := kind
	if scope != "" {
		prefix = fmt.Sprintf("%s(%s)", kind, scope)
	}
	summary := strings.Join(names, ", ")
	if len(target) > len(names) {
		summary += fmt.Sprintf(" (+%d files)", len(target)-len(names))
	}
	if added > 0 || removed > 0 {
		return fmt.Sprintf("%s: update %s (+%d/-%d)", prefix, summary, added, removed)
	}
	return fmt.Sprintf("%s: update %s", prefix, summary)
}

func buildGitDiffReviewPrompt(wt string, changes []GitChange, zh bool) string {
	var b strings.Builder
	if zh {
		b.WriteString("请审查当前工作区的 Git 改动，重点关注潜在 bug、边界条件、并发安全与代码质量：\n\n")
	} else {
		b.WriteString("Please review the current workspace Git diff and flag bugs, edge cases, concurrency risks, or quality issues:\n\n")
	}
	for _, ch := range changes[:min(20, len(changes))] {
		tag := "unstaged"
		if ch.Staged {
			tag = "staged"
		}
		fmt.Fprintf(&b, "- [%s %s] `%s` (+%d -%d)\n", ch.Status, tag, ch.Path, ch.Added, ch.Removed)
	}
	var diffParts []string
	if stagedOut, err := runGitCommand(wt, "diff", "--cached", "--no-color"); err == nil && strings.TrimSpace(stagedOut) != "" {
		diffParts = append(diffParts, stagedOut)
	}
	if unstagedOut, err := runGitCommand(wt, "diff", "--no-color"); err == nil && strings.TrimSpace(unstagedOut) != "" {
		diffParts = append(diffParts, unstagedOut)
	}
	if combined := strings.TrimSpace(strings.Join(diffParts, "\n")); combined != "" {
		const maxDiff = 10 * 1024
		if len(combined) > maxDiff {
			combined = combined[:maxDiff] + "\n... (diff truncated)"
		}
		b.WriteString("\n```diff\n")
		b.WriteString(combined)
		b.WriteString("\n```")
	}
	return b.String()
}
