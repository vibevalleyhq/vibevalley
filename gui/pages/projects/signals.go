package projects

import (
	"fmt"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
)

func (pg *Page) initDomainSignals() {
	pg.domains = NewDomainSignals(true, false, string(RightTabFiles))
	pg.MountOpenSig = myui.NewSignal(false)
	pg.ArchivedExpandedSig = myui.NewSignal(false)
}

func (pg *Page) sessionMenuOpen() string {
	if pg.domains != nil && pg.domains.SessionMenuOpen != nil {
		return pg.domains.SessionMenuOpen.Peek()
	}
	return ""
}

func (pg *Page) setSessionMenuOpen(id string) {
	if pg.domains != nil && pg.domains.SessionMenuOpen != nil && pg.domains.SessionMenuOpen.Peek() != id {
		pg.domains.SessionMenuOpen.Set(id)
	}
}

func (pg *Page) sidebarVisible() bool {
	if pg.domains != nil && pg.domains.SidebarVisible != nil {
		return pg.domains.SidebarVisible.Peek()
	}
	return true
}

func (pg *Page) setSidebarVisible(visible bool) {
	if pg.domains == nil {
		pg.initDomainSignals()
	}
	if pg.domains.SidebarVisible != nil && pg.domains.SidebarVisible.Peek() != visible {
		pg.domains.SidebarVisible.Set(visible)
	}
}

func (pg *Page) rightPaneOpen() bool {
	if pg.domains != nil && pg.domains.RightPaneOpen != nil {
		return pg.domains.RightPaneOpen.Peek()
	}
	return pg.activeUI().RightPaneOpen
}

func (pg *Page) setRightPaneOpen(open bool) {
	if pg.domains == nil {
		pg.initDomainSignals()
	}
	pg.activeUI().RightPaneOpen = open
	if pg.domains.RightPaneOpen != nil && pg.domains.RightPaneOpen.Peek() != open {
		pg.domains.RightPaneOpen.Set(open)
	}
}

func (pg *Page) activeRightTab() RightHubTab {
	if pg.domains != nil && pg.domains.ActiveRightTab != nil {
		if tab := RightHubTab(pg.domains.ActiveRightTab.Peek()); tab != "" {
			return tab
		}
	}
	if tab := pg.activeUI().ActiveRightTab; tab != "" {
		return tab
	}
	return RightTabFiles
}

func (pg *Page) setActiveRightTab(tab RightHubTab) {
	if tab == "" {
		tab = RightTabFiles
	}
	if pg.domains == nil {
		pg.initDomainSignals()
	}
	pg.activeUI().ActiveRightTab = tab
	if pg.domains.ActiveRightTab != nil && pg.domains.ActiveRightTab.Peek() != string(tab) {
		pg.domains.ActiveRightTab.Set(string(tab))
	}
}

// SidebarVisible reports whether the left repository sidebar is visible.
func (pg *Page) SidebarVisible() bool { return pg.sidebarVisible() }

// SetSidebarVisible sets whether the left repository sidebar is visible.
func (pg *Page) SetSidebarVisible(visible bool) { pg.setSidebarVisible(visible) }

// RightPaneOpen reports whether the right workspace hub pane is open.
func (pg *Page) RightPaneOpen() bool { return pg.rightPaneOpen() }

// SetRightPaneOpen sets whether the right workspace hub pane is open.
func (pg *Page) SetRightPaneOpen(open bool) { pg.setRightPaneOpen(open) }

// ActiveRightTab returns the active tab inside the right workspace hub pane.
func (pg *Page) ActiveRightTab() RightHubTab { return pg.activeRightTab() }

// SetActiveRightTab selects the active tab inside the right workspace hub pane.
func (pg *Page) SetActiveRightTab(tab RightHubTab) { pg.setActiveRightTab(tab) }

// ActiveRuntime returns the active runtime ID for the current session.
func (pg *Page) ActiveRuntime() string { return pg.activeUI().ActiveRuntime }

// SetActiveRuntime overrides the active runtime ID for the current session.
func (pg *Page) SetActiveRuntime(runtimeID string) {
	pg.activeUI().ActiveRuntime = runtimeID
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
	if k := sw.Key(); k != "" {
		return k
	}
	return fmt.Sprintf("%s-%d", repo.ID, activeIdx)
}

func (pg *Page) rightHubFingerprintLocked() RightHubFingerprint {
	ui := pg.activeUI()
	openPaths := make([]string, len(ui.OpenFiles))
	for i, f := range ui.OpenFiles {
		openPaths[i] = f.Path
	}
	termIDs := make([]string, len(ui.RightTerminals))
	for i, t := range ui.RightTerminals {
		termIDs[i] = t.TermID
	}
	tab := pg.activeRightTab()
	var activeWT, trajSess string
	if repo := pg.activeRepoLocked(); repo != nil {
		activeWT = repo.ActiveWorktree
		if tab == RightTabTrajectory {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
				trajSess = sw.SessionID()
			}
		}
	}
	return ComputeRightHubFingerprint(RightHubFingerprintInput{
		ActiveRepoID:       pg.ActiveRepoID,
		ActiveWorktree:     activeWT,
		RightPaneOpen:      pg.rightPaneOpen(),
		ActiveRightTab:     string(tab),
		ActiveOpenFile:     ui.ActiveOpenFile,
		OpenFilePaths:      openPaths,
		ActiveRightTermID:  ui.ActiveRightTermID,
		RightTermIDs:       termIDs,
		SelectedDiffPath:   ui.SelectedDiffPath,
		SelectedDiffStaged: ui.SelectedDiffStaged,
		SelectedFilePath:   ui.SelectedFilePath,
		SelectedCommitHash: ui.SelectedCommitHash,
		DiffMode:           ui.DiffMode,
		TrajectorySession:  trajSess,
	})
}

func (pg *Page) syncAtomicSignals() {
	if pg.domains == nil {
		return
	}
	pg.domains.ApplyAtomic(
		pg.activeSelectionKeyLocked(),
		pg.sessionMenuOpen(),
		pg.sidebarVisible(),
		pg.rightPaneOpen(),
		string(pg.activeRightTab()),
	)
}

func (pg *Page) bumpDomains(s *state.App, mask DomainMask) {
	pg.syncAtomicSignals()
	pg.syncComposerMenuSignals(s)
	if pg.domains != nil {
		pg.domains.Bump(mask)
	}
	s.BumpLocal(pg.rev)
}

func (pg *Page) wakeDomainsFromBackground(s *state.App, mask DomainMask) {
	if s != nil && s.IsLiveUI() {
		s.UpdateOnMain(func() {
			pg.bumpDomains(s, mask)
		})
	}
}
