package projects

import (
	"context"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func (pg *Page) openDiffInRightHub(s *shell.Shell, repo *RepoEntry, fp string) {
	if repo == nil || fp == "" {
		return
	}
	pg.mu.Lock()
	repo.Layout.EnsureSession(repo.Path)
	repo.Layout.OpenCompanion(workspace.NewDiffPane(workspace.DiffSpec{Type: workspace.DiffUncommitted}, fp, repo.Name))
	pg.RightPaneOpen = true
	pg.ActiveRightTab = RightTabChanges
	pg.SelectedDiffPath = fp
	staged := false
	var matched *GitChange
	for i := range repo.Changes {
		if repo.Changes[i].Path == fp {
			cp := repo.Changes[i]
			matched = &cp
			staged = cp.Staged
			break
		}
	}
	pg.SelectedDiffStaged = staged
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	pg.markProjectsPersistDirtyLocked()
	pg.mu.Unlock()

	ch := GitChange{Path: fp, Status: "M", Staged: staged}
	if matched != nil {
		ch = *matched
	}
	if !platform.IsAppRunning() {
		pg.applyPendingDiffLoad(&pendingDiffLoad{repoID: repo.ID, wt: wt, change: ch})
		pg.bumpDomains(s, DomainRightHub)
		return
	}
	pg.runBackgroundTask("projects-open-diff-"+fp, func(context.Context) {
		pg.applyPendingDiffLoad(&pendingDiffLoad{repoID: repo.ID, wt: wt, change: ch})
		pg.wakeDomainsFromBackground(s, DomainRightHub)
	})
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) hydrateRestoredSessionFilesAsync(s *shell.Shell, repo *RepoEntry) {
	if repo == nil {
		return
	}
	pg.mu.Lock()
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	selFile := pg.SelectedFilePath
	needFile := selFile != "" && !IsImageFilePath(selFile) && pg.SelectedFileContent == "" && pg.SelectedFileError == ""
	var pendingDiff *pendingDiffLoad
	if pg.SelectedDiffPath != "" && pg.DiffOldText == "" && pg.DiffNewText == "" {
		pendingDiff = &pendingDiffLoad{
			repoID: repo.ID,
			wt:     wt,
			change: GitChange{Path: pg.SelectedDiffPath, Status: "M", Staged: pg.SelectedDiffStaged},
		}
	}
	pg.mu.Unlock()
	if !needFile && pendingDiff == nil {
		return
	}
	load := func() {
		if needFile {
			content, ferr := readRealRepoFile(wt, selFile)
			var errMsg string
			if ferr != nil {
				errMsg = ferr.Error()
			}
			lang := widgets.DetectCodeLanguage(selFile)
			pg.mu.Lock()
			if pg.ActiveRepoID == repo.ID && pg.SelectedFilePath == selFile {
				pg.SelectedFileContent = content
				pg.SelectedFileError = errMsg
				pg.SelectedFileLang = lang
				for i := range pg.OpenFiles {
					if pg.OpenFiles[i].Path == selFile && pg.OpenFiles[i].Content == "" {
						pg.OpenFiles[i].Content = content
						pg.OpenFiles[i].ErrMsg = errMsg
						pg.OpenFiles[i].Lang = lang
					}
				}
			}
			pg.mu.Unlock()
		}
		pg.applyPendingDiffLoad(pendingDiff)
	}
	if !platform.IsAppRunning() {
		load()
		return
	}
	pg.runBackgroundTask("projects-hydrate-session-files", func(context.Context) {
		load()
		pg.wakeDomainsFromBackground(s, DomainRightHub)
	})
}

// ── Coalesced & Settled-State Git/Disk Refresh ───────────────────────────────

func (pg *Page) scheduleRepoDiskRefresh(s *shell.Shell, repo *RepoEntry) {
	if repo == nil {
		return
	}
	pg.mu.Lock()
	hasDir := strings.TrimSpace(repo.ActiveWorktree) != "" || strings.TrimSpace(repo.Path) != ""
	if !hasDir {
		repo.GitLoaded = true
		repo.TreeLoaded = true
		pg.mu.Unlock()
		return
	}
	pg.mu.Unlock()
	if !platform.IsAppRunning() {
		pg.refreshRepoDiskState(repo)
		return
	}
	pg.mu.Lock()
	if repo.DiskLoading {
		repo.DiskDirty = true
		pg.mu.Unlock()
		return
	}
	repo.DiskLoading = true
	repo.DiskDirty = false
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()

	tg.Go("projects-disk-"+repo.ID, func(_ context.Context) {
		for {
			pg.refreshRepoDiskState(repo)
			pg.mu.Lock()
			if !repo.DiskDirty {
				repo.DiskLoading = false
				pg.mu.Unlock()
				break
			}
			repo.DiskDirty = false
			pg.mu.Unlock()
		}
		pg.wakeDomainsFromBackground(s, DomainRightHub)
	})
}

// notifySessionEventsSettled triggers a Git/diff refresh only when file mutations have
// stabilized (no in-flight Edit/Bash tool call with Ok == nil, or the turn ended),
// avoiding mid-write diff flicker while ensuring settled changes always appear.
func (pg *Page) notifySessionEventsSettled(s *shell.Shell, sessionID string, events []protocol.SessionEvent, ended bool) {
	if sessionID == "" {
		return
	}
	hasInFlightMutation := false
	var maxCompletedMutationSeq int64
	for _, ev := range events {
		if ev.Type != protocol.SessionEventTypeToolCall {
			continue
		}
		pv := BuildToolPreview(ev)
		if pv.Kind != ToolPreviewEdit && pv.Kind != ToolPreviewBash {
			continue
		}
		if ev.Ok == nil && !ended {
			hasInFlightMutation = true
		} else if ev.Seq > maxCompletedMutationSeq {
			maxCompletedMutationSeq = ev.Seq
		}
	}

	pg.mu.Lock()
	repo := pg.repoForSessionLocked(sessionID)
	if repo == nil || (repo.Path == "" && repo.ActiveWorktree == "") {
		pg.mu.Unlock()
		return
	}
	needsDisk := pg.rightHubNeedsDiskLocked()
	if ended {
		if maxCompletedMutationSeq > repo.LastSettledEditSeq {
			repo.LastSettledEditSeq = maxCompletedMutationSeq
		}
		if !needsDisk {
			repo.GitLoaded = false
			pg.mu.Unlock()
			return
		}
		pg.mu.Unlock()
		pg.scheduleRepoDiskRefresh(s, repo)
		return
	}
	if hasInFlightMutation || maxCompletedMutationSeq <= repo.LastSettledEditSeq {
		pg.mu.Unlock()
		return
	}
	repo.LastSettledEditSeq = maxCompletedMutationSeq
	if !needsDisk {
		repo.GitLoaded = false
		pg.mu.Unlock()
		return
	}
	expectedSeq := maxCompletedMutationSeq
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()

	if !platform.IsAppRunning() {
		pg.scheduleRepoDiskRefresh(s, repo)
		return
	}
	tg.Go("projects-settled-diff-"+sessionID, func(ctx context.Context) {
		timer := time.NewTimer(260 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		pg.mu.Lock()
		evs := pg.SessionEvents[sessionID]
		stillStable := true
		for _, ev := range evs {
			if ev.Type == protocol.SessionEventTypeToolCall && ev.Ok == nil && ev.Seq > expectedSeq {
				pv := BuildToolPreview(ev)
				if pv.Kind == ToolPreviewEdit || pv.Kind == ToolPreviewBash {
					stillStable = false
					break
				}
			}
		}
		pg.mu.Unlock()
		if stillStable {
			pg.scheduleRepoDiskRefresh(s, repo)
		}
	})
}
