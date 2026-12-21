package projects

import (
	"context"
	"time"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func (pg *Page) openDiffInRightHub(s *state.App, repo *RepoEntry, fp string) {
	if repo == nil || fp == "" {
		return
	}
	repo.Layout.EnsureSession(repo.Path)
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

	ch := GitChange{Path: fp, Status: "M", Staged: staged}
	if matched != nil {
		ch = *matched
	}
	pending := &pendingDiffLoad{repoID: repo.ID, wt: wt, change: ch}
	if !platform.IsAppRunning() || s == nil || !s.HasLiveWindow() {
		pg.applyPendingDiffLoad(pending)
		pg.bumpDomains(s, DomainRightHub)
		return
	}
	pg.loadPendingDiffAsync(s, pending)
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) hydrateRestoredSessionFilesAsync(s *state.App, repo *RepoEntry) {
	if repo == nil {
		return
	}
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
	if !needFile && pendingDiff == nil {
		return
	}
	repoID := repo.ID
	loadAndCommit := func() {
		var content, errMsg, lang string
		if needFile {
			var ferr error
			content, ferr = readRealRepoFile(wt, selFile)
			if ferr != nil {
				errMsg = ferr.Error()
			}
			lang = design.DetectCodeLanguage(selFile)
		}
		var diffOld, diffNew string
		if pendingDiff != nil {
			diffOld, diffNew = gitFileDiffLoader(pendingDiff.wt, pendingDiff.change)
		}
		pg.onMain(s, func() {
			if needFile && pg.ActiveRepoID == repoID && pg.SelectedFilePath == selFile {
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
			if pendingDiff != nil {
				pg.commitPendingDiffLoad(pendingDiff, diffOld, diffNew)
			}
			if platform.IsAppRunning() && s != nil && s.HasLiveWindow() {
				pg.bumpDomains(s, DomainRightHub)
			}
		})
	}
	if !platform.IsAppRunning() || s == nil || !s.HasLiveWindow() {
		loadAndCommit()
		return
	}
	pg.runBackgroundTask("projects-hydrate-session-files", func(context.Context) {
		loadAndCommit()
	})
}

// ── Coalesced & Settled-State Git/Disk Refresh ───────────────────────────────

func (pg *Page) scheduleRepoDiskRefresh(s *state.App, repo *RepoEntry) {
	if repo == nil {
		return
	}
	targetDir := repoTargetDirLocked(repo)
	if targetDir == "" {
		repo.GitLoaded = true
		repo.TreeLoaded = true
		return
	}
	pg.syncExpandedDirsCacheForRepo(repo)
	svc := pg.ensureRepoServiceLocked(s)
	svc.Invalidate(targetDir)
}

// notifySessionEventsSettled triggers a Git/diff refresh only when file mutations have
// stabilized (no in-flight Edit/Bash tool call with Ok == nil, or the turn ended),
// avoiding mid-write diff flicker while ensuring settled changes always appear.
func (pg *Page) notifySessionEventsSettled(s *state.App, sessionID string, events []protocol.SessionEvent, ended bool) {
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

	repo := pg.repoForSessionLocked(sessionID)
	if repo == nil || (repo.Path == "" && repo.ActiveWorktree == "") {
		return
	}
	if ended {
		if maxCompletedMutationSeq > repo.LastSettledEditSeq {
			repo.LastSettledEditSeq = maxCompletedMutationSeq
		}
		pg.scheduleRepoDiskRefresh(s, repo)
		return
	}
	if hasInFlightMutation || maxCompletedMutationSeq <= repo.LastSettledEditSeq {
		return
	}
	repo.LastSettledEditSeq = maxCompletedMutationSeq
	expectedSeq := maxCompletedMutationSeq
	tg := pg.ensureTasksLocked()

	if !platform.IsAppRunning() || s == nil || !s.HasLiveWindow() {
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
		pg.onMain(s, func() {
			evs := pg.SessionEvents[sessionID]
			for _, ev := range evs {
				if ev.Type == protocol.SessionEventTypeToolCall && ev.Ok == nil && ev.Seq > expectedSeq {
					pv := BuildToolPreview(ev)
					if pv.Kind == ToolPreviewEdit || pv.Kind == ToolPreviewBash {
						return
					}
				}
			}
			pg.scheduleRepoDiskRefresh(s, repo)
		})
	})
}
