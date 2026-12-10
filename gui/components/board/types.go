package board

import "github.com/egoist/mygo/style"

// CardDrag is the typed drag payload carried by mygo/ui Element.Drag / OnDrop
// for native pointer drag-and-drop across Kanban lanes and intra-lane card slots.
type CardDrag struct {
	ID   string
	From string
}

// TriageItem represents a single backlog triage suggestion row.
type TriageItem struct {
	ID          string
	IssueNumber int64
	IssueTitle  string
	Summary     string
}

// TriagePanelProps configures the Board triage suggestions popover panel.
type TriagePanelProps struct {
	Items             []TriageItem
	ShowSuggestTriage bool
	OnConfirm         func(id string)
	OnDismiss         func(id string)
	OnSuggestTriage   func()
}

// FilterPanelProps configures the Board unified filter popover panel (scope, pulse, repo).
type FilterPanelProps struct {
	Scope         string
	Pulse         PulseFilter
	PulseCounts   PulseCounts
	RepoFilter    string
	Repos         []string
	HasActive     bool
	OnChangeScope func(next string)
	OnSelectPulse func(next PulseFilter)
	OnToggleRepo  func(repoName string)
	OnClear       func()
}

// DragBannerProps configures the pure Board active-drag indicator banner.
type DragBannerProps struct {
	PhaseText       string
	IssueID         string
	FromStatusLabel string
	OnCancelDrag    func()
}

// DropGhostProps configures the pure dashed drop-placeholder card shown during drag.
type DropGhostProps struct {
	StatusKey        string
	ColumnTitle      string
	IssueNumber      int64
	IssueTitle       string
	RenderStatusMark func()
}

// CardLiveChip holds the styling and label for an issue's live execution status pill.
type CardLiveChip struct {
	Label  string
	Bg     style.Color
	Border style.Color
	Fg     style.Color
}

// IssueCardProps configures the pure business Kanban IssueCard component.
type IssueCardProps struct {
	ID                  string
	LaneStatus          string
	Number              int64
	Title               string
	Repo                string
	Priority            string // "urgent" | "high" | ...
	Selected            bool
	IsDragging          bool
	LiveChip            *CardLiveChip
	HasProgress         bool
	ProgressDone        int
	ProgressTotal       int
	DateLabel           string
	ParentLabel         string
	BlockerLabel        string
	Tags                []string
	ShowStartInProjects bool
	StartTooltip        string
	StartLabel          string
	OwnerID             string
	OwnerKind           string
	AssignedAgent       string
	PreviewLabel        string

	OnClick           func()
	OnStartInProjects func()
	OnDragging        func(active bool)
	OnDragOver        func(drag CardDrag, over bool)
	OnDrop            func(drag CardDrag)
}
