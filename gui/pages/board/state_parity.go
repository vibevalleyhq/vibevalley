package board

import (
	"slices"
	"strings"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/biz/board"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

const olderClosedVisibleLimit = 5

type boardParityState struct {
	// Full-page IssueView & IssueSheet inspector layout.
	fullPageIssueID     protocol.IssueId
	inspectorOpen       bool
	inspectorDrawerOpen bool
	sheetWide           bool

	// BoardLook & closed-lane OlderLink folding.
	look            bizboard.BoardLook
	showOlderClosed map[protocol.IssueStatus]bool

	// 2-pane interactive Gantt Timeline state.
	timelineScale           bizboard.TimelineScale
	timelineShowUnscheduled bool
	timelineCollapsed       map[string]bool
	timelineScroll          *myui.ScrollState

	// Active issue stage ask/tell/reject & optimistic pending acts.
	askBox       string // "" | "tell" | "reject"
	askText      *myui.Signal[string]
	askBusy      bool
	pendingMove  *bizboard.PendingMove
	pendingWords []bizboard.PendingWord

	// Draft/Backlog TodoTalk & SaveBar state.
	refineOpen    bool
	refineText    *myui.Signal[string]
	todoSaveState bizboard.SaveState
	todoEdited    bool

	// UnifiedIssueActivity filter & per-run steps cache.
	activityFilter string
	runEventsByKey map[string][]protocol.SessionEvent
	subagentOpened map[string]bool

	// Right-side Chat with Orchestrator drawer.
	chatDrawerOpen bool
	chatMessages   map[string][]protocol.ChatMessage
	chatDraft      *myui.Signal[string]
	chatLoading    bool
	chatSending    bool

	// Inspector extra data: repos list & channel/note backlinks.
	repos            []protocol.RepoSummary
	reposLoaded      bool
	backlinksByIssue map[protocol.IssueId][]protocol.EntityLink
}

func newBoardParityState() *boardParityState {
	return &boardParityState{
		inspectorOpen:     true,
		sheetWide:         true,
		look:              bizboard.DefaultBoardLook(),
		showOlderClosed:   make(map[protocol.IssueStatus]bool),
		timelineScale:     bizboard.TimelineScaleMonth,
		timelineCollapsed: make(map[string]bool),
		timelineScroll:    myui.NewScrollState(),
		askText:           myui.NewSignal(""),
		refineText:        myui.NewSignal(""),
		todoSaveState:     bizboard.SaveIdle,
		activityFilter:    bizboard.UnifiedFilterAll,
		runEventsByKey:    make(map[string][]protocol.SessionEvent),
		subagentOpened:    make(map[string]bool),
		chatMessages:      make(map[string][]protocol.ChatMessage),
		chatDraft:         myui.NewSignal(""),
		backlinksByIssue:  make(map[protocol.IssueId][]protocol.EntityLink),
	}
}

func ensureBoardParityLocked(ex *boardExtraState) *boardParityState {
	ext := ensureBoardExtLocked(ex)
	if ext.parity == nil {
		ext.parity = newBoardParityState()
	}
	return ext.parity
}

// FullPageIssue returns the issue ID currently open in Full-Page IssueView, or "".
func (pg *Page) FullPageIssue() protocol.IssueId {
	if pg == nil {
		return ""
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardParityLocked(ex).fullPageIssueID
}

// ExpandIssueToFullPage switches the Board into Full-Page IssueView for id.
func (pg *Page) ExpandIssueToFullPage(s *shell.Shell, id protocol.IssueId) {
	if pg == nil || id == "" {
		return
	}
	pg.SelectIssue(s, id)
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ensureBoardParityLocked(ex).fullPageIssueID = id
	ex.kb.Overlay = InitialIssueOverlay()
	pg.extraMu.Unlock()
	if s != nil && s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Remove("board-issue-detail")
		s.Env.Layers.Remove("board-issue-peek")
	}
	ex.bumpChrome(s)
	ex.bumpModal(s)
}

// ExitFullPageIssue returns from Full-Page IssueView back to the Board view.
func (pg *Page) ExitFullPageIssue(s *shell.Shell) {
	if pg == nil {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	ps.fullPageIssueID = ""
	ps.chatDrawerOpen = false
	pg.extraMu.Unlock()
	pg.mu.Lock()
	pg.SelectedIssueID = ""
	pg.mu.Unlock()
	ex.bumpChrome(s)
	ex.bumpModal(s)
}

// BoardLook returns the current BoardLook presentation settings.
func (pg *Page) BoardLook() bizboard.BoardLook {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardParityLocked(ex).look
}

// SetBoardLook updates BoardLook and keeps legacy DisplayConfig in sync.
func (pg *Page) SetBoardLook(s *shell.Shell, next bizboard.BoardLook) {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ps := ensureBoardParityLocked(ex)
	ps.look = next
	// Keep legacy DisplayConfig synchronized for existing tests/helpers.
	if next.GroupBy != "" && next.GroupBy != "none" {
		if next.GroupBy == "owner" || next.GroupBy == "agent" {
			ext.displayConfig.GroupBy = "assignee"
		} else {
			ext.displayConfig.GroupBy = next.GroupBy
		}
	} else {
		ext.displayConfig.GroupBy = "status"
	}
	if next.Hierarchy == "top_level" {
		ext.displayConfig.Hierarchy = "root"
	} else {
		ext.displayConfig.Hierarchy = "all"
	}
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

// InspectorOpen reports whether the IssueSheet right inspector is open.
func (pg *Page) InspectorOpen() bool {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	ps := ensureBoardParityLocked(ex)
	if ps.sheetWide {
		return ps.inspectorOpen
	}
	return ps.inspectorDrawerOpen
}

// ToggleInspector toggles the IssueSheet right inspector (or drawer when narrow).
func (pg *Page) ToggleInspector(s *shell.Shell) {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	if ps.sheetWide {
		ps.inspectorOpen = !ps.inspectorOpen
	} else {
		ps.inspectorDrawerOpen = !ps.inspectorDrawerOpen
	}
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

// ChatDrawerOpen reports whether the right-side Orchestrator chat drawer is open.
func (pg *Page) ChatDrawerOpen() bool {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardParityLocked(ex).chatDrawerOpen
}

// ToggleChatDrawer toggles the right-side Orchestrator chat drawer (Cmd+.).
func (pg *Page) ToggleChatDrawer(s *shell.Shell) {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	ps.chatDrawerOpen = !ps.chatDrawerOpen
	open := ps.chatDrawerOpen
	pg.extraMu.Unlock()
	if open {
		if issID := pg.activeDetailIssueID(); issID != "" {
			pg.LoadIssueChatMessages(s, pg.issueChannelID(issID))
		}
	}
	ex.bumpModalMeta(s)
}

// TimelineScale returns the current Gantt timeline zoom scale.
func (pg *Page) TimelineScale() bizboard.TimelineScale {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardParityLocked(ex).timelineScale
}

// SetTimelineScale changes the Gantt timeline zoom scale.
func (pg *Page) SetTimelineScale(s *shell.Shell, next bizboard.TimelineScale) {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ensureBoardParityLocked(ex).timelineScale = bizboard.NormalizeTimelineScale(next)
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

// TimelineShowUnscheduled reports whether the Gantt unscheduled drawer is open.
func (pg *Page) TimelineShowUnscheduled() bool {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardParityLocked(ex).timelineShowUnscheduled
}

// SetTimelineShowUnscheduled toggles the Gantt unscheduled drawer.
func (pg *Page) SetTimelineShowUnscheduled(s *shell.Shell, show bool) {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ensureBoardParityLocked(ex).timelineShowUnscheduled = show
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

// ToggleTimelineCollapse toggles a parent row's collapsed state in the Gantt tree.
func (pg *Page) ToggleTimelineCollapse(s *shell.Shell, id string) {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	if ps.timelineCollapsed[id] {
		delete(ps.timelineCollapsed, id)
	} else {
		ps.timelineCollapsed[id] = true
	}
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

// ActivityFilter returns the current UnifiedIssueActivity filter ("all" | "comments").
func (pg *Page) ActivityFilter() string {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardParityLocked(ex).activityFilter
}

// SetActivityFilter switches the UnifiedIssueActivity filter.
func (pg *Page) SetActivityFilter(s *shell.Shell, next string) {
	if next != bizboard.UnifiedFilterComments {
		next = bizboard.UnifiedFilterAll
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ensureBoardParityLocked(ex).activityFilter = next
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

func (pg *Page) activeDetailIssueID() protocol.IssueId {
	if id := pg.FullPageIssue(); id != "" {
		return id
	}
	return pg.SelectedIssue()
}

func (pg *Page) issueChannelID(issueID protocol.IssueId) string {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	convID := ensureBoardExtLocked(ex).conversationByIssue[issueID]
	pg.extraMu.Unlock()
	if strings.TrimSpace(convID) != "" {
		return strings.TrimSpace(convID)
	}
	return "issue-" + string(issueID)
}

// applyBoardLookFiltersAndOrder applies BoardLook Hierarchy & Ordering on top of display filters.
func applyBoardLookFiltersAndOrder(issues []protocol.Issue, look bizboard.BoardLook) []protocol.Issue {
	out := make([]protocol.Issue, 0, len(issues))
	hasChildren := make(map[protocol.IssueId]bool)
	for _, iss := range issues {
		if iss.Parent != nil && *iss.Parent != "" {
			hasChildren[*iss.Parent] = true
		}
	}
	for _, iss := range issues {
		switch look.Hierarchy {
		case "top_level":
			if iss.Parent != nil && *iss.Parent != "" {
				continue
			}
		case "parents_only":
			if !hasChildren[iss.Id] {
				continue
			}
		}
		out = append(out, iss)
	}
	switch look.Ordering {
	case "priority":
		slices.SortStableFunc(out, func(a, b protocol.Issue) int {
			return priorityRank(a.Priority) - priorityRank(b.Priority)
		})
	case "updated":
		slices.SortStableFunc(out, func(a, b protocol.Issue) int {
			return cmpDescInt64(issueUpdatedAt(a), issueUpdatedAt(b))
		})
	case "created":
		slices.SortStableFunc(out, func(a, b protocol.Issue) int {
			return cmpDescInt64(a.CreatedAt, b.CreatedAt)
		})
	}
	return out
}

func priorityRank(pr protocol.Priority) int {
	switch pr {
	case protocol.PriorityUrgent:
		return 0
	case protocol.PriorityHigh:
		return 1
	case protocol.PriorityMedium:
		return 2
	case protocol.PriorityLow:
		return 3
	default:
		return 4
	}
}

func issueUpdatedAt(iss protocol.Issue) int64 {
	best := iss.CreatedAt
	if iss.LastRun != nil {
		if iss.LastRun.EndedAt != nil && *iss.LastRun.EndedAt > best {
			best = *iss.LastRun.EndedAt
		} else if iss.LastRun.StartedAt > best {
			best = iss.LastRun.StartedAt
		}
	}
	if iss.ReviewedAt != nil && *iss.ReviewedAt > best {
		best = *iss.ReviewedAt
	}
	if iss.ClosedAt != nil && *iss.ClosedAt > best {
		best = *iss.ClosedAt
	}
	return best
}

func cmpDescInt64(a, b int64) int {
	if a > b {
		return -1
	}
	if a < b {
		return 1
	}
	return 0
}
