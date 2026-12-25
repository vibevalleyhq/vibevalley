package projects

import (
	myui "github.com/egoist/mygo/ui"
)

// NewDomainSignals allocates all domain and atomic signals with initial layout defaults.
func newDomainSignalsImpl(sidebarVisible, rightPaneOpen bool, activeRightTab string) *DomainSignals {
	return &DomainSignals{
		NavRev:          myui.NewSignal(uint64(0)),
		FeedRev:         myui.NewSignal(uint64(0)),
		ComposerRev:     myui.NewSignal(uint64(0)),
		RightHubRev:     myui.NewSignal(uint64(0)),
		ActiveSession:   myui.NewSignal(""),
		SessionMenuOpen: myui.NewSignal(""),
		SidebarVisible:  myui.NewSignal(sidebarVisible),
		RightPaneOpen:   myui.NewSignal(rightPaneOpen),
		ActiveRightTab:  myui.NewSignal(activeRightTab),
	}
}

// ApplyAtomic updates only the atomic selection/layout signals whose values changed.
func (d *DomainSignals) ApplyAtomic(activeSelKey, menuOpenID string, sidebarVis, rightOpen bool, rightTab string) {
	if d == nil {
		return
	}
	if d.ActiveSession != nil && d.ActiveSession.Peek() != activeSelKey {
		d.ActiveSession.Set(activeSelKey)
	}
	if d.SessionMenuOpen != nil && d.SessionMenuOpen.Peek() != menuOpenID {
		d.SessionMenuOpen.Set(menuOpenID)
	}
	if d.SidebarVisible != nil && d.SidebarVisible.Peek() != sidebarVis {
		d.SidebarVisible.Set(sidebarVis)
	}
	if d.RightPaneOpen != nil && d.RightPaneOpen.Peek() != rightOpen {
		d.RightPaneOpen.Set(rightOpen)
	}
	if d.ActiveRightTab != nil && d.ActiveRightTab.Peek() != rightTab {
		d.ActiveRightTab.Set(rightTab)
	}
}

// Bump increments only the domain revision signals enabled in mask.
func (d *DomainSignals) Bump(mask DomainMask) {
	if d == nil {
		return
	}
	if mask&DomainNav != 0 && d.NavRev != nil {
		d.NavRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if mask&DomainFeed != 0 && d.FeedRev != nil {
		d.FeedRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if mask&DomainComposer != 0 && d.ComposerRev != nil {
		d.ComposerRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if mask&DomainRightHub != 0 && d.RightHubRev != nil {
		d.RightHubRev.Update(func(v uint64) uint64 { return v + 1 })
	}
}

// ComputeRightHubFingerprint computes a strictly comparable RightHub fingerprint.
func computeRightHubFingerprintImpl(in RightHubFingerprintInput) RightHubFingerprint {
	var openSig uint64 = 14695981039346656037
	for _, fp := range in.OpenFilePaths {
		openSig = fnvMixStr(openSig, fp)
	}
	var termSig uint64 = 14695981039346656037
	for _, tid := range in.RightTermIDs {
		termSig = fnvMixStr(termSig, tid)
	}
	return RightHubFingerprint{
		ActiveRepoID:       in.ActiveRepoID,
		ActiveWorktree:     in.ActiveWorktree,
		RightPaneOpen:      in.RightPaneOpen,
		ActiveRightTab:     in.ActiveRightTab,
		ActiveOpenFile:     in.ActiveOpenFile,
		OpenFilesSig:       openSig,
		ActiveRightTermID:  in.ActiveRightTermID,
		RightTermsSig:      termSig,
		SelectedDiffPath:   in.SelectedDiffPath,
		SelectedDiffStaged: in.SelectedDiffStaged,
		SelectedFilePath:   in.SelectedFilePath,
		SelectedCommitHash: in.SelectedCommitHash,
		DiffMode:           in.DiffMode,
		TrajectorySession:  in.TrajectorySession,
	}
}

func fnvMixStr(h uint64, s string) uint64 {
	h ^= uint64(len(s))
	h *= 1099511628211
	for i := range len(s) {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}
