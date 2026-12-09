package projects

import (
	"fmt"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
)

func (pg *Page) initDomainSignals() {
	pg.domains = NewDomainSignals(pg.SidebarVisible, pg.RightPaneOpen, string(pg.ActiveRightTab))
	pg.mountOpenSig = myui.NewSignal(pg.MountFormOpen)
}

func (pg *Page) activeSelectionKeyLocked() string {
	repo := pg.activeRepoLocked()
	if repo == nil {
		return ""
	}
	sessions := repo.Layout.Sessions
	activeIdx := repo.Layout.ActiveSession
	if activeIdx < 0 || activeIdx >= len(sessions) {
		return ""
	}
	sw := sessions[activeIdx]
	if sid := sw.SessionID(); sid != "" {
		return sid
	}
	return fmt.Sprintf("%s-%d", repo.ID, activeIdx)
}

func (pg *Page) rightHubFingerprintLocked() RightHubFingerprint {
	openPaths := make([]string, len(pg.OpenFiles))
	for i, f := range pg.OpenFiles {
		openPaths[i] = f.Path
	}
	termIDs := make([]string, len(pg.RightTerminals))
	for i, t := range pg.RightTerminals {
		termIDs[i] = t.TermID
	}
	var activeWT, trajSess string
	if repo := pg.activeRepoLocked(); repo != nil {
		activeWT = repo.ActiveWorktree
		if pg.ActiveRightTab == RightTabTrajectory {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
				trajSess = sw.SessionID()
			}
		}
	}
	return ComputeRightHubFingerprint(RightHubFingerprintInput{
		ActiveRepoID:       pg.ActiveRepoID,
		ActiveWorktree:     activeWT,
		RightPaneOpen:      pg.RightPaneOpen,
		ActiveRightTab:     string(pg.ActiveRightTab),
		ActiveOpenFile:     pg.ActiveOpenFile,
		OpenFilePaths:      openPaths,
		ActiveRightTermID:  pg.ActiveRightTermID,
		RightTermIDs:       termIDs,
		SelectedDiffPath:   pg.SelectedDiffPath,
		SelectedDiffStaged: pg.SelectedDiffStaged,
		SelectedFilePath:   pg.SelectedFilePath,
		SelectedCommitHash: pg.SelectedCommitHash,
		DiffMode:           pg.DiffMode,
		TrajectorySession:  trajSess,
	})
}

func (pg *Page) applyAtomicSignals(
	activeSelKey, menuOpenID string,
	sidebarVis, rightOpen, mountOpen bool,
	rightTab RightHubTab,
) {
	if pg.domains != nil {
		pg.domains.ApplyAtomic(activeSelKey, menuOpenID, sidebarVis, rightOpen, string(rightTab))
	}
	if pg.mountOpenSig != nil && pg.mountOpenSig.Peek() != mountOpen {
		pg.mountOpenSig.Set(mountOpen)
	}
}

func (pg *Page) syncAtomicSignals() {
	pg.mu.Lock()
	activeSelKey := pg.activeSelectionKeyLocked()
	menuOpenID := pg.SessionMenuOpenID
	sidebarVis := pg.SidebarVisible
	rightOpen := pg.RightPaneOpen
	mountOpen := pg.MountFormOpen
	rightTab := pg.ActiveRightTab
	pg.mu.Unlock()
	pg.applyAtomicSignals(activeSelKey, menuOpenID, sidebarVis, rightOpen, mountOpen, rightTab)
}

func (pg *Page) bumpDomains(s *shell.Shell, mask DomainMask) {
	pg.syncAtomicSignals()
	pg.syncComposerMenuSignals(s)
	if pg.rev != nil {
		pg.rev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if pg.domains != nil {
		pg.domains.Bump(mask)
	}
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (pg *Page) wakeDomainsFromBackground(s *shell.Shell, mask DomainMask) {
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			pg.bumpDomains(s, mask)
		})
	}
}
