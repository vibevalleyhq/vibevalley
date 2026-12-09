package board

import (
	"math"
	"slices"
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// BoardLaneGap and BoardPadX mirror apps/mac/ui/features/issue/views/Board.tsx layout constants.
const (
	BoardLaneGap      float32 = 10
	BoardPadX         float32 = 12
	BoardLaneMinWidth float32 = 288
)

// BoardLaneOrder defines the canonical board lane progression for keyboard & FSM navigation.
var BoardLaneOrder = []protocol.IssueStatus{
	protocol.IssueStatusBacklog,
	protocol.IssueStatusTodo,
	protocol.IssueStatusInProgress,
	protocol.IssueStatusInReview,
	protocol.IssueStatusDone,
	protocol.IssueStatusCanceled,
}

// BoardLaneWidth computes responsive lane width matching boardFsm.test.ts:
// fits all 6 lanes cleanly at 1920px and preserves >= 288px minimum width with horizontal scroll at 1440px/1280px.
func BoardLaneWidth(availW float32, laneCount int) float32 {
	if laneCount <= 0 {
		return BoardLaneMinWidth
	}
	gapTotal := float32(laneCount-1) * BoardLaneGap
	w := (availW - gapTotal) / float32(laneCount)
	if w < BoardLaneMinWidth {
		return BoardLaneMinWidth
	}
	return float32(math.Floor(float64(w)))
}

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

// InitialIssueOverlay returns the idle overlay state.
func InitialIssueOverlay() IssueOverlayState {
	return IssueOverlayState{Kind: OverlayNone}
}

// IsIssueOverlayBlocking reports whether an overlay currently intercepts board shortcuts.
func IsIssueOverlayBlocking(st IssueOverlayState) bool {
	return st.Kind != OverlayNone
}

// IssueOverlayTransition advances the mutually-exclusive overlay FSM matching boardFsm.test.ts.
func IssueOverlayTransition(cur IssueOverlayState, ev IssueOverlayEvent) IssueOverlayState {
	switch ev.Kind {
	case "peek":
		if ev.IssueID == "" {
			return cur
		}
		return IssueOverlayState{Kind: OverlayPeeking, IssueID: ev.IssueID}
	case "openNew":
		return IssueOverlayState{Kind: OverlayNew, Repo: ev.Repo}
	case "openReopen":
		var returnPeek protocol.IssueId
		if cur.Kind == OverlayPeeking {
			returnPeek = cur.IssueID
		}
		return IssueOverlayState{
			Kind:         OverlayReopening,
			IssueID:      ev.IssueID,
			TargetLane:   ev.TargetLane,
			ReturnPeekID: returnPeek,
		}
	case "dismiss":
		if cur.Kind == OverlayReopening && cur.ReturnPeekID != "" {
			return IssueOverlayState{Kind: OverlayPeeking, IssueID: cur.ReturnPeekID}
		}
		return InitialIssueOverlay()
	default:
		return cur
	}
}

// EffectiveIssueOverlay reconciles local overlay state with active sub-route and full-detail selection.
func EffectiveIssueOverlay(cur IssueOverlayState, subRoute, defaultRepo string, fullIssueID protocol.IssueId) IssueOverlayState {
	if subRoute == "new" || subRoute == "/new" {
		return IssueOverlayState{Kind: OverlayNew, Repo: defaultRepo}
	}
	if fullIssueID != "" && cur.Kind == OverlayPeeking && cur.IssueID == fullIssueID {
		return InitialIssueOverlay()
	}
	return cur
}

// BoardDragPhase identifies the 3 phases of the pointer drag FSM.
type BoardDragPhase string

const (
	BoardDragPhaseIdle      BoardDragPhase = "idle"
	BoardDragPhaseMeasuring BoardDragPhase = "measuring"
	BoardDragPhaseDragging  BoardDragPhase = "dragging"
)

// BoardPoint is a logical 2D coordinate for pointer drag hit-testing.
type BoardPoint struct {
	X float32
	Y float32
}

// BoardRect is an axis-aligned rectangle used for lane and card hit-testing.
type BoardRect struct {
	X, Y, W, H float32
}

func (r BoardRect) contains(pt BoardPoint) bool {
	return pt.X >= r.X && pt.X <= r.X+r.W && pt.Y >= r.Y && pt.Y <= r.Y+r.H
}

// BoardLaneRect pairs a lane status with its measured bounding rect.
type BoardLaneRect struct {
	Lane protocol.IssueStatus
	Rect BoardRect
}

// BoardCardRect pairs an issue card ID with its measured bounding rect and lane.
type BoardCardRect struct {
	ID   protocol.IssueId
	Lane protocol.IssueStatus
	Rect BoardRect
}

// BoardDragTargets holds measured lane & card hitboxes captured at drag start.
type BoardDragTargets struct {
	LaneRects []BoardLaneRect
	CardRects []BoardCardRect
	BoardRect BoardRect
}

// BoardDragFSMState models the epoch-fenced pointer drag FSM from boardFsm.test.ts.
type BoardDragFSMState struct {
	Phase    BoardDragPhase
	Epoch    int
	CardID   protocol.IssueId
	FromLane protocol.IssueStatus
	Title    string
	At       BoardPoint
	Over     protocol.IssueStatus
	Before   protocol.IssueId
	Targets  BoardDragTargets
}

// BoardDragFSMEvent drives BoardDragFSMTransition.
type BoardDragFSMEvent struct {
	Kind        string // "start" | "measured" | "move" | "end"
	Epoch       int
	CardID      protocol.IssueId
	FromLane    protocol.IssueStatus
	Title       string
	At          BoardPoint
	Targets     BoardDragTargets
	IsPlaceable func(protocol.IssueId) bool
}

// BoardDropOutcome is the pure result produced when releasing a drag.
type BoardDropOutcome struct {
	Kind   string // "none" | "place" | "drop"
	CardID protocol.IssueId
	Lane   protocol.IssueStatus
	Before protocol.IssueId
}

// InitialBoardDragFSM returns an idle drag state at epoch 0.
func InitialBoardDragFSM() BoardDragFSMState {
	return BoardDragFSMState{Phase: BoardDragPhaseIdle, Epoch: 0}
}

func hitTestDragTargets(targets BoardDragTargets, cardID protocol.IssueId, pt BoardPoint, isPlaceable func(protocol.IssueId) bool) (protocol.IssueStatus, protocol.IssueId) {
	var over protocol.IssueStatus
	for _, lr := range targets.LaneRects {
		if lr.Rect.contains(pt) {
			over = lr.Lane
			break
		}
	}
	if over == "" {
		return "", ""
	}
	var before protocol.IssueId
	for _, cr := range targets.CardRects {
		if cr.ID == cardID {
			continue
		}
		if cr.Lane != "" && cr.Lane != over {
			continue
		}
		if isPlaceable != nil && !isPlaceable(cr.ID) {
			continue
		}
		midY := cr.Rect.Y + cr.Rect.H*0.5
		if pt.Y < midY {
			before = cr.ID
			break
		}
	}
	return over, before
}

// BoardDragFSMTransition transitions idle -> measuring -> dragging -> idle while fencing stale measure() callbacks via Epoch.
func BoardDragFSMTransition(cur BoardDragFSMState, ev BoardDragFSMEvent) BoardDragFSMState {
	switch ev.Kind {
	case "start":
		return BoardDragFSMState{
			Phase:    BoardDragPhaseMeasuring,
			Epoch:    cur.Epoch + 1,
			CardID:   ev.CardID,
			FromLane: ev.FromLane,
			Title:    ev.Title,
			At:       ev.At,
		}
	case "measured":
		if cur.Phase != BoardDragPhaseMeasuring || ev.Epoch != cur.Epoch {
			return cur
		}
		over, before := hitTestDragTargets(ev.Targets, cur.CardID, cur.At, ev.IsPlaceable)
		next := cur
		next.Phase = BoardDragPhaseDragging
		next.Targets = ev.Targets
		next.Over = over
		next.Before = before
		return next
	case "move":
		if cur.Phase == BoardDragPhaseMeasuring {
			next := cur
			next.At = ev.At
			return next
		}
		if cur.Phase != BoardDragPhaseDragging {
			return cur
		}
		over, before := hitTestDragTargets(cur.Targets, cur.CardID, ev.At, ev.IsPlaceable)
		next := cur
		next.At = ev.At
		next.Over = over
		next.Before = before
		return next
	case "end":
		if cur.Phase == BoardDragPhaseIdle {
			return cur
		}
		return BoardDragFSMState{
			Phase: BoardDragPhaseIdle,
			Epoch: cur.Epoch + 1,
		}
	default:
		return cur
	}
}

// BoardDragDropOutcome computes the pure drop action for a dragging state.
func BoardDragDropOutcome(cur BoardDragFSMState, canDrop bool) BoardDropOutcome {
	if cur.Phase != BoardDragPhaseDragging || !canDrop || cur.Over == "" {
		return BoardDropOutcome{Kind: "none"}
	}
	if cur.Over == cur.FromLane {
		return BoardDropOutcome{
			Kind:   "place",
			CardID: cur.CardID,
			Lane:   cur.Over,
			Before: cur.Before,
		}
	}
	return BoardDropOutcome{
		Kind:   "drop",
		CardID: cur.CardID,
		Lane:   cur.Over,
		Before: cur.Before,
	}
}

// BoardKeyResult reports side-effects triggered by HandleBoardKey.
type BoardKeyResult struct {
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

// BoardKeyboardState tracks keyboard focus, overlays, and searchable status/priority menu state on /board.
type BoardKeyboardState struct {
	FocusedID        protocol.IssueId
	Overlay          IssueOverlayState
	StatusMenuOpen   bool
	PriorityMenuOpen bool
	EditMode         bool
	HelpOpen         bool
}

// OfferedStatusMoves returns canonical lane options available for an issue (preserving BoardLaneOrder).
func OfferedStatusMoves(iss protocol.Issue) []protocol.IssueStatus {
	cur := normalizeBoardStatus(iss.Status)
	allowed := map[protocol.IssueStatus]bool{cur: true}
	if len(iss.Moves) > 0 {
		for _, mv := range iss.Moves {
			allowed[normalizeBoardStatus(mv.To)] = true
		}
	} else {
		for _, lane := range BoardLaneOrder[:5] {
			allowed[lane] = true
		}
	}
	out := make([]protocol.IssueStatus, 0, len(allowed))
	for _, lane := range BoardLaneOrder {
		if allowed[lane] {
			out = append(out, lane)
		}
	}
	return out
}

// HandleBoardKey processes board & issue detail keyboard shortcuts (j/k, h/l, c, Space/Enter, e, s + 1..6, ?, Esc).
func HandleBoardKey(kb *BoardKeyboardState, issues []protocol.Issue, key string) BoardKeyResult {
	if kb == nil {
		return BoardKeyResult{}
	}
	k := strings.TrimSpace(key)
	low := strings.ToLower(k)

	// Escape always unwinds highest-priority transient UI cleanly (so subsequent 's'/'p' reopens without a click).
	if low == "escape" || low == "esc" {
		if kb.HelpOpen {
			kb.HelpOpen = false
			return BoardKeyResult{Handled: true}
		}
		if kb.PriorityMenuOpen {
			kb.PriorityMenuOpen = false
			return BoardKeyResult{Handled: true}
		}
		if kb.StatusMenuOpen {
			kb.StatusMenuOpen = false
			return BoardKeyResult{Handled: true}
		}
		if kb.EditMode {
			kb.EditMode = false
			return BoardKeyResult{Handled: true}
		}
		if IsIssueOverlayBlocking(kb.Overlay) {
			kb.Overlay = IssueOverlayTransition(kb.Overlay, IssueOverlayEvent{Kind: "dismiss"})
			return BoardKeyResult{Handled: true}
		}
		kb.FocusedID = ""
		return BoardKeyResult{Handled: true}
	}

	if k == "?" {
		kb.HelpOpen = !kb.HelpOpen
		return BoardKeyResult{Handled: true, ShowHelp: kb.HelpOpen}
	}

	// Find focused issue for status/move/priority operations.
	var focused *protocol.Issue
	focusedIdx := -1
	for i := range issues {
		if issues[i].Id == kb.FocusedID {
			focused = &issues[i]
			focusedIdx = i
			break
		}
	}

	// Number selection inside open priority menu (1..4).
	if kb.PriorityMenuOpen && focused != nil && len(k) == 1 && k[0] >= '1' && k[0] <= '4' {
		prios := []protocol.Priority{protocol.PriorityUrgent, protocol.PriorityHigh, protocol.PriorityMedium, protocol.PriorityLow}
		kb.PriorityMenuOpen = false
		return BoardKeyResult{
			Handled:         true,
			PriorityIssueID: focused.Id,
			NewPriority:     prios[int(k[0]-'1')],
		}
	}

	// Number selection inside open status menu (1..6).
	if kb.StatusMenuOpen && focused != nil && len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		idx := int(k[0] - '1')
		offered := OfferedStatusMoves(*focused)
		if idx >= 0 && idx < len(offered) {
			kb.StatusMenuOpen = false
			return BoardKeyResult{
				Handled:      true,
				MovedIssueID: focused.Id,
				MoveToStatus: offered[idx],
			}
		}
	}

	// Shift+H / Shift+L moves focused issue one lane left/right.
	if k == "H" && focused != nil {
		curLane := normalizeBoardStatus(focused.Status)
		pos := slices.Index(BoardLaneOrder[:5], curLane)
		if pos > 0 {
			return BoardKeyResult{Handled: true, MovedIssueID: focused.Id, MoveToStatus: BoardLaneOrder[pos-1]}
		}
	}
	if k == "L" && focused != nil {
		curLane := normalizeBoardStatus(focused.Status)
		pos := slices.Index(BoardLaneOrder[:5], curLane)
		if pos >= 0 && pos+1 < 5 {
			return BoardKeyResult{Handled: true, MovedIssueID: focused.Id, MoveToStatus: BoardLaneOrder[pos+1]}
		}
	}

	switch low {
	case "s":
		if focused != nil {
			kb.PriorityMenuOpen = false
			kb.StatusMenuOpen = !kb.StatusMenuOpen
			return BoardKeyResult{Handled: true}
		}
	case "p":
		if focused != nil {
			kb.StatusMenuOpen = false
			kb.PriorityMenuOpen = !kb.PriorityMenuOpen
			return BoardKeyResult{Handled: true}
		}
	case "c":
		if !IsIssueOverlayBlocking(kb.Overlay) {
			kb.Overlay = IssueOverlayTransition(kb.Overlay, IssueOverlayEvent{Kind: "openNew"})
			return BoardKeyResult{Handled: true, OpenCreate: true}
		}
	case "e":
		if focused != nil {
			kb.EditMode = true
			return BoardKeyResult{Handled: true, OpenEdit: true}
		}
	case " ", "space":
		if focused != nil && kb.Overlay.Kind == OverlayNone {
			kb.Overlay = IssueOverlayTransition(kb.Overlay, IssueOverlayEvent{Kind: "peek", IssueID: focused.Id})
			return BoardKeyResult{Handled: true}
		}
	case "enter":
		if focused != nil && kb.Overlay.Kind == OverlayNone {
			return BoardKeyResult{Handled: true, OpenDetail: true}
		}
	case "j", "arrowdown":
		if len(issues) == 0 {
			return BoardKeyResult{}
		}
		if focused != nil {
			if nextID, ok := stepBoardCardInLane(issues, focused, 1); ok {
				kb.FocusedID = nextID
				return BoardKeyResult{Handled: true}
			}
		}
		nextIdx := focusedIdx + 1
		if nextIdx >= len(issues) {
			nextIdx = 0
		}
		kb.FocusedID = issues[nextIdx].Id
		return BoardKeyResult{Handled: true}
	case "k", "arrowup":
		if len(issues) == 0 {
			return BoardKeyResult{}
		}
		if focused != nil {
			if prevID, ok := stepBoardCardInLane(issues, focused, -1); ok {
				kb.FocusedID = prevID
				return BoardKeyResult{Handled: true}
			}
		}
		prevIdx := focusedIdx - 1
		if prevIdx < 0 {
			prevIdx = len(issues) - 1
		}
		kb.FocusedID = issues[prevIdx].Id
		return BoardKeyResult{Handled: true}
	case "h", "arrowleft":
		if len(issues) == 0 {
			return BoardKeyResult{}
		}
		if focused == nil {
			kb.FocusedID = issues[0].Id
			return BoardKeyResult{Handled: true}
		}
		if nextID, ok := switchBoardLaneFocus(issues, focused, -1); ok {
			kb.FocusedID = nextID
		}
		return BoardKeyResult{Handled: true}
	case "l", "arrowright":
		if len(issues) == 0 {
			return BoardKeyResult{}
		}
		if focused == nil {
			kb.FocusedID = issues[0].Id
			return BoardKeyResult{Handled: true}
		}
		if nextID, ok := switchBoardLaneFocus(issues, focused, 1); ok {
			kb.FocusedID = nextID
		}
		return BoardKeyResult{Handled: true}
	}
	return BoardKeyResult{}
}

func stepBoardCardInLane(issues []protocol.Issue, focused *protocol.Issue, delta int) (protocol.IssueId, bool) {
	lane := normalizeBoardStatus(focused.Status)
	var same []protocol.IssueId
	curPos := -1
	for _, iss := range issues {
		if normalizeBoardStatus(iss.Status) != lane {
			continue
		}
		if iss.Id == focused.Id {
			curPos = len(same)
		}
		same = append(same, iss.Id)
	}
	if len(same) <= 1 || curPos < 0 {
		return "", false
	}
	nextPos := (curPos + delta + len(same)) % len(same)
	return same[nextPos], true
}

func switchBoardLaneFocus(issues []protocol.Issue, focused *protocol.Issue, dir int) (protocol.IssueId, bool) {
	byLane := make(map[protocol.IssueStatus][]protocol.IssueId, len(BoardLaneOrder))
	curLane := normalizeBoardStatus(focused.Status)
	curRow := 0
	for _, iss := range issues {
		st := normalizeBoardStatus(iss.Status)
		if iss.Id == focused.Id {
			curRow = len(byLane[st])
		}
		byLane[st] = append(byLane[st], iss.Id)
	}
	curLaneIdx := max(slices.Index(BoardLaneOrder, curLane), 0)
	for step := 1; step < len(BoardLaneOrder); step++ {
		candIdx := curLaneIdx + dir*step
		if candIdx < 0 || candIdx >= len(BoardLaneOrder) {
			break
		}
		cards := byLane[BoardLaneOrder[candIdx]]
		if len(cards) == 0 {
			continue
		}
		if curRow >= len(cards) {
			curRow = len(cards) - 1
		}
		return cards[curRow], true
	}
	return "", false
}

// ToggleMarkdownChecklistLine toggles the nth markdown checkbox (`- [ ]` <-> `- [x]`) in body text.
func ToggleMarkdownChecklistLine(body string, index int) (string, bool) {
	lines := strings.Split(body, "\n")
	seen := 0
	for i, ln := range lines {
		trim := strings.TrimSpace(ln)
		if strings.HasPrefix(trim, "- [ ] ") {
			if seen == index {
				lines[i] = strings.Replace(ln, "- [ ] ", "- [x] ", 1)
				return strings.Join(lines, "\n"), true
			}
			seen++
		} else if strings.HasPrefix(trim, "- [x] ") || strings.HasPrefix(trim, "- [X] ") {
			if seen == index {
				if strings.Contains(ln, "- [x] ") {
					lines[i] = strings.Replace(ln, "- [x] ", "- [ ] ", 1)
				} else {
					lines[i] = strings.Replace(ln, "- [X] ", "- [ ] ", 1)
				}
				return strings.Join(lines, "\n"), true
			}
			seen++
		}
	}
	return body, false
}

// IssueChecklistEntry represents a parsed markdown checklist line inside an issue description.
type IssueChecklistEntry struct {
	Index   int
	Text    string
	Checked bool
}

// ParseMarkdownChecklist extracts interactive checkbox lines from markdown text.
func ParseMarkdownChecklist(body string) []IssueChecklistEntry {
	var out []IssueChecklistEntry
	for ln := range strings.SplitSeq(body, "\n") {
		trim := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(trim, "- [ ] "):
			out = append(out, IssueChecklistEntry{Index: len(out), Text: strings.TrimPrefix(trim, "- [ ] "), Checked: false})
		case strings.HasPrefix(trim, "- [x] "):
			out = append(out, IssueChecklistEntry{Index: len(out), Text: strings.TrimPrefix(trim, "- [x] "), Checked: true})
		case strings.HasPrefix(trim, "- [X] "):
			out = append(out, IssueChecklistEntry{Index: len(out), Text: strings.TrimPrefix(trim, "- [X] "), Checked: true})
		}
	}
	return out
}

func mapBoardKeyEvent(ev myui.KeyEvent) string {
	if ev.Key == myui.KeyZ && ev.Mods&(myui.Cmd|myui.Ctrl) != 0 && ev.Mods&myui.Shift == 0 {
		return "Cmd+Z"
	}
	if ev.Mods&(myui.Cmd|myui.Ctrl|myui.Alt) != 0 {
		return ""
	}
	switch ev.Key {
	case myui.KeyEscape:
		return "Escape"
	case myui.KeyEnter:
		return "Enter"
	case myui.KeySpace:
		return " "
	case myui.KeyDown, myui.KeyJ:
		return "j"
	case myui.KeyUp, myui.KeyK:
		return "k"
	case myui.KeyLeft, myui.KeyH:
		if ev.Key == myui.KeyH && ev.Mods&myui.Shift != 0 {
			return "H"
		}
		return "h"
	case myui.KeyRight, myui.KeyL:
		if ev.Key == myui.KeyL && ev.Mods&myui.Shift != 0 {
			return "L"
		}
		return "l"
	case myui.KeyC:
		return "c"
	case myui.KeyE:
		return "e"
	case myui.KeyS:
		return "s"
	case myui.KeyP:
		return "p"
	case myui.Key1:
		return "1"
	case myui.Key2:
		return "2"
	case myui.Key3:
		return "3"
	case myui.Key4:
		return "4"
	case myui.Key5:
		return "5"
	case myui.Key6:
		return "6"
	case myui.KeySlash:
		if ev.Mods&myui.Shift != 0 {
			return "?"
		}
	}
	return ""
}
