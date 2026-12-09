package workspace

import myui "github.com/egoist/mygo/ui"

// RepoItem is a strictly comparable value for keyed myui.For repo rows.
type RepoItem struct {
	ID           string
	Name         string
	Path         string
	ParentHint   string
	Branch       string
	Expanded     bool
	IsActiveRepo bool
}

// SessionItem is a strictly comparable value for keyed myui.For session rows.
// Selection highlight and context-menu visibility are intentionally excluded so
// switching sessions or opening the context menu never tears down or recreates rows.
type SessionItem struct {
	RowKey     string
	RepoID     string
	RepoName   string
	SessionIdx int
	TabID      uint64
	SessionID  string
	CWD        string
	Runtime    string
	Title      string
	IsWorking  bool
	HasDraft   bool
	DiffBranch string
	LocaleZh   bool
}

// SidebarHeaderState carries reactive header/mount-form state for Sidebar.
type SidebarHeaderState struct {
	RepoCount     int
	AnyExpanded   bool
	MountFormOpen bool
	MountError    string
}

// SidebarProps configures the pure business workspace Sidebar component.
type SidebarProps struct {
	ScrollState           *myui.ScrollState
	ActiveSessionSig      *myui.Signal[string]
	MenuOpenSig           *myui.Signal[string]
	MountOpenSig          *myui.Signal[bool]
	MountPathSig          *myui.Signal[string]
	FallbackActiveSession func() string
	ReadHeader            func() SidebarHeaderState
	ReadRepos             func() []RepoItem
	ReadSessions          func(repoID string) []SessionItem

	OnToggleSidebar     func()
	OnFoldAll           func(nextExpanded bool)
	OnRefreshRepos      func()
	OnToggleMountForm   func()
	OnMountOpenChange   func(open bool)
	OnPickMountFolder   func()
	OnCancelMount       func()
	OnConfirmMount      func(rawPath string)
	OnClickRepo         func(repoID string)
	OnNewSession        func(repoID string)
	OnSelectSession     func(item SessionItem)
	OnToggleSessionMenu func(rowKey string)
	OnSessionMenuChange func(rowKey string)
	OnOpenTrajectory    func(item SessionItem)
	OnNewTerminal       func(item SessionItem)
	OnRevealInFinder    func(item SessionItem)
	OnCopyPath          func(item SessionItem)
	OnCloseSession      func(item SessionItem)
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}
