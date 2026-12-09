package projects

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

// DomainMask selects which fine-grained Projects UI domains should invalidate.
type DomainMask uint8

const (
	DomainNav DomainMask = 1 << iota
	DomainFeed
	DomainComposer
	DomainRightHub
	DomainAll = DomainNav | DomainFeed | DomainComposer | DomainRightHub
)

// DomainSignals holds the four independent domain revision signals and five
// atomic selection/layout signals for the Projects page.
type DomainSignals struct {
	NavRev          *myui.Signal[uint64]
	FeedRev         *myui.Signal[uint64]
	ComposerRev     *myui.Signal[uint64]
	RightHubRev     *myui.Signal[uint64]
	ActiveSession   *myui.Signal[string]
	SessionMenuOpen *myui.Signal[string]
	SidebarVisible  *myui.Signal[bool]
	RightPaneOpen   *myui.Signal[bool]
	ActiveRightTab  *myui.Signal[string]
}

// NewDomainSignals allocates all domain and atomic signals with initial layout defaults.
func NewDomainSignals(sidebarVisible, rightPaneOpen bool, activeRightTab string) *DomainSignals {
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

// RightHubFingerprint is a comparable snapshot of RightHub-visible state used
// to skip rightHubRev bumps when switching sessions with identical right-pane state.
type RightHubFingerprint struct {
	ActiveRepoID       string
	ActiveWorktree     string
	RightPaneOpen      bool
	ActiveRightTab     string
	ActiveOpenFile     string
	OpenFilesSig       uint64
	ActiveRightTermID  string
	RightTermsSig      uint64
	SelectedDiffPath   string
	SelectedDiffStaged bool
	SelectedFilePath   string
	SelectedCommitHash string
	DiffMode           widgets.DiffMode
	TrajectorySession  string
}

// RightHubFingerprintInput supplies raw fields to ComputeRightHubFingerprint.
type RightHubFingerprintInput struct {
	ActiveRepoID       string
	ActiveWorktree     string
	RightPaneOpen      bool
	ActiveRightTab     string
	ActiveOpenFile     string
	OpenFilePaths      []string
	ActiveRightTermID  string
	RightTermIDs       []string
	SelectedDiffPath   string
	SelectedDiffStaged bool
	SelectedFilePath   string
	SelectedCommitHash string
	DiffMode           widgets.DiffMode
	TrajectorySession  string
}

// ComputeRightHubFingerprint computes a strictly comparable RightHub fingerprint.
func ComputeRightHubFingerprint(in RightHubFingerprintInput) RightHubFingerprint {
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
