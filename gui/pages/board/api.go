package board

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// BoardLaneGap and BoardPadX mirror apps/mac/ui/features/issue/views/Board.tsx layout constants.
const (
	BoardLaneGap      float32 = 10
	BoardPadX         float32 = 12
	BoardLaneMinWidth float32 = 288
)

// IssueOverlayKind models the mutually exclusive overlay state machine from IssuesPage.tsx.
type IssueOverlayKind string

const (
	OverlayNone      IssueOverlayKind = "none"
	OverlayPeeking   IssueOverlayKind = "peeking"
	OverlayNew       IssueOverlayKind = "new"
	OverlayReopening IssueOverlayKind = "reopening"
)

// IssueOverlayState represents the current active modal/peek overlay on /board.
type IssueOverlayState struct {
	Kind         IssueOverlayKind
	IssueID      protocol.IssueId
	Repo         string
	TargetLane   protocol.IssueStatus
	ReturnPeekID protocol.IssueId
}

// IssueOverlayEvent drives pure transitions of IssueOverlayState.
type IssueOverlayEvent struct {
	Kind       string // "peek" | "openNew" | "openReopen" | "dismiss"
	IssueID    protocol.IssueId
	Repo       string
	TargetLane protocol.IssueStatus
}

// DragFSMPhase identifies the 3 phases of the pointer drag FSM.
type DragFSMPhase string

const (
	BoardDragPhaseIdle      DragFSMPhase = "idle"
	BoardDragPhaseMeasuring DragFSMPhase = "measuring"
	BoardDragPhaseDragging  DragFSMPhase = "dragging"
)

// Point is a logical 2D coordinate for pointer drag hit-testing.
type Point struct {
	X float32
	Y float32
}

// Rect is an axis-aligned rectangle used for lane and card hit-testing.
type Rect struct {
	X, Y, W, H float32
}

// LaneRect pairs a lane status with its measured bounding rect.
type LaneRect struct {
	Lane protocol.IssueStatus
	Rect Rect
}

// CardRect pairs an issue card ID with its measured bounding rect and lane.
type CardRect struct {
	ID   protocol.IssueId
	Lane protocol.IssueStatus
	Rect Rect
}

// DragTargets holds measured lane & card hitboxes captured at drag start.
type DragTargets struct {
	LaneRects []LaneRect
	CardRects []CardRect
	Rect      Rect
}

// DragFSMState models the epoch-fenced pointer drag FSM from boardFsm.test.ts.
type DragFSMState struct {
	Phase    DragFSMPhase
	Epoch    int
	CardID   protocol.IssueId
	FromLane protocol.IssueStatus
	Title    string
	At       Point
	Over     protocol.IssueStatus
	Before   protocol.IssueId
	Targets  DragTargets
}

// DragFSMEvent drives DragFSMTransition.
type DragFSMEvent struct {
	Kind        string // "start" | "measured" | "move" | "end"
	Epoch       int
	CardID      protocol.IssueId
	FromLane    protocol.IssueStatus
	Title       string
	At          Point
	Targets     DragTargets
	IsPlaceable func(protocol.IssueId) bool
}

// DropOutcome is the pure result produced when releasing a drag.
type DropOutcome struct {
	Kind   string // "none" | "place" | "drop"
	CardID protocol.IssueId
	Lane   protocol.IssueStatus
	Before protocol.IssueId
}

// KeyResult reports side-effects triggered by HandleBoardKey.
type KeyResult struct {
	Handled         bool
	MovedIssueID    protocol.IssueId
	MoveToStatus    protocol.IssueStatus
	PriorityIssueID protocol.IssueId
	NewPriority     protocol.Priority
	OpenCreate      bool
	OpenDetail      bool
	OpenEdit        bool
	ShowHelp        bool
}

// KeyboardState tracks keyboard focus, overlays, and searchable status/priority menu state on /board.
type KeyboardState struct {
	FocusedID        protocol.IssueId
	Overlay          IssueOverlayState
	StatusMenuOpen   bool
	PriorityMenuOpen bool
	EditMode         bool
}

// IssueChecklistEntry represents a parsed markdown checklist line inside an issue description.
type IssueChecklistEntry struct {
	Index   int
	Text    string
	Checked bool
}

// RichIssueDraft holds all fields supported by the upgraded NewIssue composer (I2).
type RichIssueDraft struct {
	RequestKey       string
	Title            string
	Description      string
	Priority         protocol.Priority
	Status           protocol.IssueStatus
	Repo             string
	Owner            *protocol.ActorRef
	Parent           protocol.IssueId
	Tags             []string
	StartAt          *int64
	DueAt            *int64
	AcceptancePreset protocol.AcceptancePreset
	AttachmentIDs    []string
}

// DragPhase models the explicit finite-state machine for Kanban card drag-and-drop.
type DragPhase uint8

const (
	DragIdle DragPhase = iota
	DragDragging
	DragDropTarget
)

// DragState is the single canonical Kanban drag state machine (covering both keyboard and pointer drag).
type DragState struct {
	Phase         DragPhase
	Pointer       bool
	IssueID       protocol.IssueId
	FromStatus    protocol.IssueStatus
	HoverStatus   protocol.IssueStatus
	HoverBeforeID protocol.IssueId
}

// Page owns all desktop Board & Issues UI state, optimistic caches, and async RPC tasks
// on the MyGo main thread with zero mutexes.
type Page struct {
	Filter          *myui.Signal[string]
	Mode            string // "kanban" | "list" | "schedule" | "calendar"
	Scope           string // "all" | "active" | "backlog" | "closed"
	RepoFilter      string
	HideClosed      bool
	SelectedIssueID protocol.IssueId
	Drag            DragState

	nextOpSeq int64
	extra     *boardExtraState
}

// LaneWidth computes responsive lane width matching boardFsm.test.ts:
// fits all 6 lanes cleanly at 1920px and preserves >= 288px minimum width with horizontal scroll at 1440px/1280px.
func LaneWidth(availW float32, laneCount int) float32 {
	return boardLaneWidthImpl(availW, laneCount)
}

// InitialIssueOverlay returns the idle overlay state.
func InitialIssueOverlay() IssueOverlayState {
	return initialIssueOverlayImpl()
}

// IsIssueOverlayBlocking reports whether an overlay currently intercepts board shortcuts.
func IsIssueOverlayBlocking(st IssueOverlayState) bool {
	return isIssueOverlayBlockingImpl(st)
}

// IssueOverlayTransition advances the mutually-exclusive overlay FSM matching boardFsm.test.ts.
func IssueOverlayTransition(cur IssueOverlayState, ev IssueOverlayEvent) IssueOverlayState {
	return issueOverlayTransitionImpl(cur, ev)
}

// EffectiveIssueOverlay reconciles local overlay state with active sub-route and full-detail selection.
func EffectiveIssueOverlay(cur IssueOverlayState, subRoute, defaultRepo string, fullIssueID protocol.IssueId) IssueOverlayState {
	return effectiveIssueOverlayImpl(cur, subRoute, defaultRepo, fullIssueID)
}

// InitialBoardDragFSM returns an idle drag state at epoch 0.
func InitialBoardDragFSM() DragFSMState {
	return initialBoardDragFSMImpl()
}

// DragFSMTransition transitions idle -> measuring -> dragging -> idle while fencing stale measure() callbacks via Epoch.
func DragFSMTransition(cur DragFSMState, ev DragFSMEvent) DragFSMState {
	return boardDragFSMTransitionImpl(cur, ev)
}

// DragDropOutcome computes the pure drop action for a dragging state.
func DragDropOutcome(cur DragFSMState, canDrop bool) DropOutcome {
	return boardDragDropOutcomeImpl(cur, canDrop)
}

// OfferedStatusMoves returns canonical lane options available for an issue (preserving BoardLaneOrder).
func OfferedStatusMoves(iss protocol.Issue) []protocol.IssueStatus {
	return offeredStatusMovesImpl(iss)
}

// HandleBoardKey processes board & issue detail keyboard shortcuts (j/k, h/l, c, Space/Enter, e, s + 1..6, ?, Esc).
func HandleBoardKey(kb *KeyboardState, issues []protocol.Issue, key string) KeyResult {
	return handleBoardKeyImpl(kb, issues, key)
}

// ToggleMarkdownChecklistLine toggles the nth markdown checkbox (`- [ ]` <-> `- [x]`) in body text.
func ToggleMarkdownChecklistLine(body string, index int) (string, bool) {
	return toggleMarkdownChecklistLineImpl(body, index)
}

// ParseMarkdownChecklist extracts interactive checkbox lines from markdown text.
func ParseMarkdownChecklist(body string) []IssueChecklistEntry {
	return parseMarkdownChecklistImpl(body)
}

// LaneStats computes total and blocked/stuck issue counts for a Kanban lane (#007).
func LaneStats(issues []protocol.Issue, status protocol.IssueStatus) (total int, blocked int) {
	return laneStatsImpl(issues, status)
}

// LaneRuleTooltip formats the flow rule tooltip with total and blocked counts for a Kanban lane (#007).
func LaneRuleTooltip(s *state.App, status protocol.IssueStatus, total, blocked int) string {
	return laneRuleTooltipImpl(s, status, total, blocked)
}

// New constructs a Board page initialized with Kanban mode and "all" scope.
func New() *Page {
	return newImpl()
}

// FindIssueByID returns a pointer to the issue matching id inside issues, or nil.
func FindIssueByID(issues []protocol.Issue, id protocol.IssueId) *protocol.Issue {
	return findIssueByIDImpl(issues, id)
}
