package projects

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/ide"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/pages/projects/gitprompt"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/git"
)

// ── #045, #056, #066: Keyboard Session Switching, Optimistic New, Archive Undo

func (pg *Page) cycleActiveRepoSession(s *state.App, delta int) bool {
	repo := pg.activeRepoLocked()
	if repo == nil || len(repo.Layout.Sessions) <= 1 {
		return false
	}
	n := len(repo.Layout.Sessions)
	nextIdx := (repo.Layout.ActiveSession + delta + n) % n
	target := repo.Layout.Sessions[nextIdx]
	sessionKey := target.Key()
	sid := target.SessionID()
	cwd := target.CWD()
	rt := target.Runtime

	pg.activateSession(s, repo, sessionKey, sid, cwd, rt, false)
	return true
}

// OpenRuntimeChat starts a new conversation without changing the previous session's runtime.
func (pg *Page) OpenRuntimeChat(s *state.App, runtimeID string) {
	s.Navigate(string(state.RouteProjects))
	repo := pg.activeRepoLocked()
	if repo == nil {
		s.NotifyInfo(locales.SetupChooseProject(runtimeID), "")
		return
	}
	pg.openSessionWithRuntime(s, repo, runtimeID)
}

func (pg *Page) openNewSessionOptimistic(s *state.App, repo *RepoEntry) string {
	return pg.openSessionWithRuntime(s, repo, "")
}

func (pg *Page) openSessionWithRuntime(s *state.App, repo *RepoEntry, runtimeID string) string {
	if repo == nil {
		repo = pg.activeRepoLocked()
	}
	if repo == nil {
		return ""
	}
	placeholderTitle := locales.SettingsNewChat()
	pg.flushActiveSignalsLocked()
	rt := runtimeID
	if rt == "" {
		rt = pg.activeUI().ActiveRuntime
	}
	pg.ActiveRepoID = repo.ID
	pg.ExpandedRepos[repo.ID] = true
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
	if runtimeID != "" {
		pg.activeUI().UserPickedRuntime = true
	}

	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.schedulePersistProjectsState(s)
	pg.focusComposerInput()
	pg.bump(s)

	if s != nil && s.IsLiveUI() {
		plan, ok := pg.prepareOpenWorkspacePlan(repo, newKey)
		if !ok {
			return ""
		}
		s.Tasks().Go("projects-open-session-"+repo.ID, func(_ context.Context) {
			openedSW := callOpenWorkspaceRPC(s, plan.req)
			pg.onMain(s, func() {
				pg.commitOpenedWorkspace(s, repo, newKey, plan, openedSW)
			})
		})
		return ""
	}
	return pg.openWorkspaceSessionRPC(s, repo, newKey)
}

func (pg *Page) archiveActiveSessionWithUndo(s *state.App) {
	repo := pg.activeRepoLocked()
	var sessionKey, sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sessionKey, sid = sw.Key(), sw.SessionID()
		}
	}
	if repo != nil && (sessionKey != "" || sid != "") {
		pg.archiveSessionWithUndo(s, repo, sessionKey, sid)
	}
}

// archiveSessionWithUndo removes a session immediately and offers a 5s Undo toast (#066).
func (pg *Page) archiveSessionWithUndo(s *state.App, repo *RepoEntry, sessionKey string, sessionID string) {
	if repo == nil {
		return
	}
	pg.flushActiveSignalsLocked()
	targetKey := firstNonEmpty(sessionID, sessionKey)
	tabIdx := -1
	var snap archivedSessionSnapshot
	for i, sw := range repo.Layout.Sessions {
		if (sessionID != "" && sw.SessionID() == sessionID) || (targetKey != "" && sw.Key() == targetKey) {
			tabIdx = i
			title := ""
			if sw.Title != nil {
				title = *sw.Title
			}
			snap = archivedSessionSnapshot{
				RepoID: repo.ID, TabIndex: i, SessionID: sw.SessionID(),
				Runtime: sw.Runtime, CWD: sw.CWD(), Title: title,
				Events: append([]protocol.SessionEvent(nil), pg.SessionEvents[sw.SessionID()]...),
			}
			if ui := pg.SessionUI[intSessionKey(sw.SessionID())]; ui != nil {
				copyUI := *ui
				snap.UI = &copyUI
			}
			targetKey = sw.Key()
			break
		}
	}
	if tabIdx < 0 {
		return
	}
	pg.ux.LastArchivedSession = &snap
	repo.Layout.CloseSession(targetKey)
	if len(repo.Layout.Sessions) == 0 {
		repo.Layout.OpenChatSession("", pg.defaultSessionUILocked("").ActiveRuntime, repo.Path, new("Antigravity"))
	}
	var nextSID, nextRT string
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
		nextSID, nextRT = sw.SessionID(), sw.Runtime
	}
	nextDraft, nextFile := pg.restoreSessionUILocked(pg.sessionKeyForRepoSessionLocked(repo, nextSID), nextRT)

	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.hydrateRestoredSessionFilesAsync(s, repo)
	pg.schedulePersistProjectsState(s)
	pg.bump(s)

	var undone atomic.Bool
	title := locales.SettingsSessionArchived()
	if s != nil {
		captured := snap
		s.NotifyUndo(title, captured.Title, "", 5*time.Second, func() {
			undone.Store(true)
			pg.restoreArchivedSession(s, captured)
		})
	}
	if sessionID != "" && s != nil && s.Bridge != nil && s.IsLiveUI() {
		s.Tasks().Go("archive-session-commit-"+sessionID, func(ctx context.Context) {
			timer := time.NewTimer(5200 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
			case <-timer.C:
				if !undone.Load() {
					rpcCtx, cancel := rpcTimeoutCtx()
					defer cancel()
					_ = s.Bridge.CallVoid(rpcCtx, protocol.OpSessionCloseWorkspace, protocol.SessionCloseWorkspaceInput{Id: sessionID})
				}
			}
		})
	}
}

func (pg *Page) restoreArchivedSession(s *state.App, snap archivedSessionSnapshot) {
	var repo *RepoEntry
	for _, r := range pg.Repos {
		if r.ID == snap.RepoID {
			repo = r
			break
		}
	}
	if repo == nil {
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
			pg.SessionUI[intSessionKey(snap.SessionID)] = snap.UI
		}
		if len(snap.Events) > 0 {
			pg.SessionEvents[snap.SessionID] = snap.Events
		}
	}
	nextDraft, nextFile := pg.restoreSessionUILocked(pg.sessionKeyForRepoSessionLocked(repo, snap.SessionID), snap.Runtime)
	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.hydrateRestoredSessionFilesAsync(s, repo)
	pg.schedulePersistProjectsState(s)
	pg.bump(s)
}

// ── #029: File Open 1.2s Highlight & Center Scroll ──────────────────────────

func (pg *Page) setFileFocusTarget(cleanPath string, line int) {
	pg.ux.FileFocusPath = cleanPath
	pg.ux.FileFocusLine = line
}

func (pg *Page) rightHubScrollState(s *state.App, key string) *myui.ScrollState {
	if s != nil {
		return s.ScrollState(key)
	}
	if pg.ux.RightHubScrolls == nil {
		pg.ux.RightHubScrolls = make(map[string]*myui.ScrollState)
	}
	if st, ok := pg.ux.RightHubScrolls[key]; ok && st != nil {
		return st
	}
	st := myui.NewScrollState()
	pg.ux.RightHubScrolls[key] = st
	return st
}

func renderProjectSourcePaneFocused(p design.Palette, s *state.App, pg *Page, open *RightOpenFile) {
	if open == nil {
		renderProjectSourcePane(p, s, "", "", "", "", 0)
		return
	}
	if open.IsImage || isImageFilePath(open.Path) {
		renderProjectImagePane(p, s, pg, open)
		return
	}
	focusLine := 0
	if pg != nil {
		if pg.ux.FileFocusPath == open.Path {
			focusLine = pg.ux.FileFocusLine
		}
	}
	renderProjectSourcePane(p, s, open.Path, open.Content, open.Lang, open.ErrMsg, focusLine)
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
	if pg.ux.ChangeGroupExpanded != nil {
		if v, ok := pg.ux.ChangeGroupExpanded[groupKey]; ok {
			return v
		}
	}
	return !(groupKey == "untracked" && hasTrackedChanges)
}

func (pg *Page) toggleStageFileOptimistic(s *state.App, repo *RepoEntry, wt string, cur GitChange) {
	prevChanges := slices.Clone(repo.Changes)
	nextStaged := !cur.Staged
	for i := range repo.Changes {
		if repo.Changes[i].Path == cur.Path && repo.Changes[i].Staged == cur.Staged {
			repo.Changes[i].Staged = nextStaged
			break
		}
	}
	ui := pg.activeUI()
	if ui.SelectedDiffPath == cur.Path && ui.SelectedDiffStaged == cur.Staged {
		ui.SelectedDiffStaged = nextStaged
	}
	pg.bumpDomains(s, DomainRightHub)

	runGit := func() {
		var err error
		if cur.Staged {
			err = git.Open(wt).Unstage(cur.Path)
		} else {
			err = git.Open(wt).Stage(cur.Path)
		}
		if err != nil {
			repo.Changes = prevChanges
			pg.CommitNotice = err.Error()
			return
		}
		pg.refreshRepoDiskState(repo)
	}
	if s != nil && s.IsLiveUI() {
		s.Tasks().Go("git-stage-"+cur.Path, func(context.Context) {
			runGit()
			pg.wakeDomainsFromBackground(s, DomainRightHub)
		})
		return
	}
	runGit()
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) discardUnstagedFileWithUndo(s *state.App, repo *RepoEntry, wt string, cur GitChange) {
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
		err = git.Open(wt).DiscardFile(cur.Path)
	}
	if err != nil {
		pg.CommitNotice = err.Error()
		pg.bumpDomains(s, DomainRightHub)
		return
	}
	pg.ux.DiscardUndoStack = append(pg.ux.DiscardUndoStack, snap)
	pg.refreshRepoDiskState(repo)
	pg.bumpDomains(s, DomainRightHub)
	if s != nil {
		title, undoLbl := locales.ProjectsFileRestored(), locales.ProjectsUndoDiscard()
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

func renderNonGitEmptyState(p design.Palette, s *state.App, pg *Page, repo *RepoEntry, label, gitErr string) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	ide.NonGitEmptyState(p, ide.NonGitEmptyStateProps{
		Label:    label,
		GitError: gitErr,
		OnInitGit: func() {
			if err := git.Open(wt).Init(context.Background()); err != nil {
				pg.CommitNotice = err.Error()
				pg.bumpDomains(s, DomainRightHub)
				return
			}
			pg.refreshRepoDiskState(repo)
			pg.CommitNotice = locales.ProjectsGitInitialized()
			pg.bumpDomains(s, DomainRightHub)
		},
	})
}

func generateCommitMessageFromChanges(changes []GitChange) string {
	return gitprompt.CommitMessage(changes)
}

func buildGitDiffReviewPrompt(wt string, changes []GitChange) string {
	return gitprompt.DiffReviewPrompt(wt, changes)
}
