package views

import (
	"fmt"

	myui "github.com/egoist/mygo/ui"
	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
)

type projectsDomainMask = pagesprojects.DomainMask

const (
	projDomainNav      = pagesprojects.DomainNav
	projDomainFeed     = pagesprojects.DomainFeed
	projDomainComposer = pagesprojects.DomainComposer
	projDomainRightHub = pagesprojects.DomainRightHub
	projDomainAll      = pagesprojects.DomainAll
)

type rightHubStateFingerprint = pagesprojects.RightHubFingerprint

func (st *projectsViewState) initDomainSignals() {
	st.navRev = myui.NewSignal(uint64(0))
	st.feedRev = myui.NewSignal(uint64(0))
	st.composerRev = myui.NewSignal(uint64(0))
	st.rightHubRev = myui.NewSignal(uint64(0))
	st.activeSessionSig = myui.NewSignal("")
	st.sessionMenuOpenSig = myui.NewSignal("")
	st.sidebarVisibleSig = myui.NewSignal(st.SidebarVisible)
	st.rightPaneOpenSig = myui.NewSignal(st.RightPaneOpen)
	st.activeRightTabSig = myui.NewSignal(st.ActiveRightTab)
}

func (st *projectsViewState) activeSelectionKeyLocked() string {
	repo := st.activeRepoLocked()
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

func (st *projectsViewState) rightHubFingerprintLocked() rightHubStateFingerprint {
	openPaths := make([]string, len(st.OpenFiles))
	for i, f := range st.OpenFiles {
		openPaths[i] = f.Path
	}
	termIDs := make([]string, len(st.RightTerminals))
	for i, t := range st.RightTerminals {
		termIDs[i] = t.TermID
	}
	var activeWT, trajSess string
	if repo := st.activeRepoLocked(); repo != nil {
		activeWT = repo.ActiveWorktree
		if st.ActiveRightTab == rightTabTrajectory {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
				trajSess = sw.SessionID()
			}
		}
	}
	return pagesprojects.ComputeRightHubFingerprint(pagesprojects.RightHubFingerprintInput{
		ActiveRepoID:       st.ActiveRepoID,
		ActiveWorktree:     activeWT,
		RightPaneOpen:      st.RightPaneOpen,
		ActiveRightTab:     string(st.ActiveRightTab),
		ActiveOpenFile:     st.ActiveOpenFile,
		OpenFilePaths:      openPaths,
		ActiveRightTermID:  st.ActiveRightTermID,
		RightTermIDs:       termIDs,
		SelectedDiffPath:   st.SelectedDiffPath,
		SelectedDiffStaged: st.SelectedDiffStaged,
		SelectedFilePath:   st.SelectedFilePath,
		SelectedCommitHash: st.SelectedCommitHash,
		DiffMode:           st.DiffMode,
		TrajectorySession:  trajSess,
	})
}

func (st *projectsViewState) applyAtomicSignals(
	activeSelKey, menuOpenID string,
	sidebarVis, rightOpen bool,
	rightTab rightHubTab,
) {
	if st.activeSessionSig != nil && st.activeSessionSig.Peek() != activeSelKey {
		st.activeSessionSig.Set(activeSelKey)
	}
	if st.sessionMenuOpenSig != nil && st.sessionMenuOpenSig.Peek() != menuOpenID {
		st.sessionMenuOpenSig.Set(menuOpenID)
	}
	if st.sidebarVisibleSig != nil && st.sidebarVisibleSig.Peek() != sidebarVis {
		st.sidebarVisibleSig.Set(sidebarVis)
	}
	if st.rightPaneOpenSig != nil && st.rightPaneOpenSig.Peek() != rightOpen {
		st.rightPaneOpenSig.Set(rightOpen)
	}
	if st.activeRightTabSig != nil && st.activeRightTabSig.Peek() != rightTab {
		st.activeRightTabSig.Set(rightTab)
	}
}

func (st *projectsViewState) syncAtomicSignals() {
	st.mu.Lock()
	activeSelKey := st.activeSelectionKeyLocked()
	menuOpenID := st.SessionMenuOpenID
	sidebarVis := st.SidebarVisible
	rightOpen := st.RightPaneOpen
	rightTab := st.ActiveRightTab
	st.mu.Unlock()
	st.applyAtomicSignals(activeSelKey, menuOpenID, sidebarVis, rightOpen, rightTab)
}

func (st *projectsViewState) bumpDomains(s *shell.Shell, mask projectsDomainMask) {
	st.syncAtomicSignals()
	st.syncComposerMenuSignals(s)
	if st.rev != nil {
		st.rev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if mask&projDomainNav != 0 && st.navRev != nil {
		st.navRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if mask&projDomainFeed != 0 && st.feedRev != nil {
		st.feedRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if mask&projDomainComposer != 0 && st.composerRev != nil {
		st.composerRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if mask&projDomainRightHub != 0 && st.rightHubRev != nil {
		st.rightHubRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *projectsViewState) wakeDomainsFromBackground(s *shell.Shell, mask projectsDomainMask) {
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			st.bumpDomains(s, mask)
		})
	}
}
