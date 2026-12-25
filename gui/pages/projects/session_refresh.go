package projects

import (
	"context"
	"time"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func (pg *Page) openDiffInRightHub(s *state.App, repo *RepoEntry, fp string) {
	if repo == nil || fp == "" {
		return
	}
	repo.Layout.EnsureSession(repo.Path)
	pg.setRightPaneOpen(true)
	pg.setActiveRightTab(RightTabChanges)
	ui := pg.activeUI()
	ui.SelectedDiffPath = fp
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
	ui.SelectedDiffStaged = staged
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
	if s == nil || !s.IsLiveUI() {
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
	ui := pg.activeUI()
	selFile := ui.SelectedFilePath
	needFile := selFile != "" && !isImageFilePath(selFile) && ui.SelectedFileContent == "" && ui.SelectedFileError == ""
	var pendingDiff *pendingDiffLoad
	if ui.SelectedDiffPath != "" && ui.DiffOldText == "" && ui.DiffNewText == "" {
		pendingDiff = &pendingDiffLoad{
			repoID: repo.ID,
			wt:     wt,
			change: GitChange{Path: ui.SelectedDiffPath, Status: "M", Staged: ui.SelectedDiffStaged},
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
			content, ferr = workspace.ReadRepoFile(wt, selFile)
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
			curUI := pg.activeUI()
			if needFile && pg.ActiveRepoID == repoID && curUI.SelectedFilePath == selFile {
				curUI.SelectedFileContent = content
				curUI.SelectedFileError = errMsg
				curUI.SelectedFileLang = lang
				for i := range curUI.OpenFiles {
					if curUI.OpenFiles[i].Path == selFile && curUI.OpenFiles[i].Content == "" {
						curUI.OpenFiles[i].Content = content
						curUI.OpenFiles[i].ErrMsg = errMsg
						curUI.OpenFiles[i].Lang = lang
					}
				}
			}
			if pendingDiff != nil {
				pg.commitPendingDiffLoad(pendingDiff, diffOld, diffNew)
			}
			if s != nil && s.IsLiveUI() {
				pg.bumpDomains(s, DomainRightHub)
			}
		})
	}
	if s == nil || !s.IsLiveUI() {
		loadAndCommit()
		return
	}
	s.Tasks().Go("projects-hydrate-session-files", func(context.Context) {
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
		repo.DiskStatus.Succeed("")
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

	if s == nil || !s.IsLiveUI() {
		pg.scheduleRepoDiskRefresh(s, repo)
		return
	}
	s.Tasks().Go("projects-settled-diff-"+sessionID, func(ctx context.Context) {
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
