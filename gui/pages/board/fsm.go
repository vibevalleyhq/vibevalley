package board

import (
	"math"
	"slices"
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// BoardLaneOrder defines the canonical board lane progression for keyboard & FSM navigation.
var boardLaneOrder = []protocol.IssueStatus{
	protocol.IssueStatusBacklog,
	protocol.IssueStatusTodo,
	protocol.IssueStatusInProgress,
	protocol.IssueStatusInReview,
	protocol.IssueStatusDone,
	protocol.IssueStatusCanceled,
}

// LaneWidth computes responsive lane width matching boardFsm.test.ts:
// fits all 6 lanes cleanly at 1920px and preserves >= 288px minimum width with horizontal scroll at 1440px/1280px.
func boardLaneWidthImpl(availW float32, laneCount int) float32 {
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

// InitialIssueOverlay returns the idle overlay state.
func initialIssueOverlayImpl() IssueOverlayState {
	return IssueOverlayState{Kind: OverlayNone}
}

// IsIssueOverlayBlocking reports whether an overlay currently intercepts board shortcuts.
func isIssueOverlayBlockingImpl(st IssueOverlayState) bool {
	return st.Kind != OverlayNone
}

// IssueOverlayTransition advances the mutually-exclusive overlay FSM matching boardFsm.test.ts.
func issueOverlayTransitionImpl(cur IssueOverlayState, ev IssueOverlayEvent) IssueOverlayState {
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
func effectiveIssueOverlayImpl(cur IssueOverlayState, subRoute, defaultRepo string, fullIssueID protocol.IssueId) IssueOverlayState {
	if subRoute == "new" || subRoute == "/new" {
		return IssueOverlayState{Kind: OverlayNew, Repo: defaultRepo}
	}
	if fullIssueID != "" && cur.Kind == OverlayPeeking && cur.IssueID == fullIssueID {
		return InitialIssueOverlay()
	}
	return cur
}

func (r Rect) contains(pt Point) bool {
	return pt.X >= r.X && pt.X <= r.X+r.W && pt.Y >= r.Y && pt.Y <= r.Y+r.H
}

// InitialBoardDragFSM returns an idle drag state at epoch 0.
func initialBoardDragFSMImpl() DragFSMState {
	return DragFSMState{Phase: BoardDragPhaseIdle, Epoch: 0}
}

func hitTestDragTargets(targets DragTargets, cardID protocol.IssueId, pt Point, isPlaceable func(protocol.IssueId) bool) (protocol.IssueStatus, protocol.IssueId) {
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

// DragFSMTransition transitions idle -> measuring -> dragging -> idle while fencing stale measure() callbacks via Epoch.
func boardDragFSMTransitionImpl(cur DragFSMState, ev DragFSMEvent) DragFSMState {
	switch ev.Kind {
	case "start":
		return DragFSMState{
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
		return DragFSMState{
			Phase: BoardDragPhaseIdle,
			Epoch: cur.Epoch + 1,
		}
	default:
		return cur
	}
}

// DragDropOutcome computes the pure drop action for a dragging state.
func boardDragDropOutcomeImpl(cur DragFSMState, canDrop bool) DropOutcome {
	if cur.Phase != BoardDragPhaseDragging || !canDrop || cur.Over == "" {
		return DropOutcome{Kind: "none"}
	}
	if cur.Over == cur.FromLane {
		return DropOutcome{
			Kind:   "place",
			CardID: cur.CardID,
			Lane:   cur.Over,
			Before: cur.Before,
		}
	}
	return DropOutcome{
		Kind:   "drop",
		CardID: cur.CardID,
		Lane:   cur.Over,
		Before: cur.Before,
	}
}

// OfferedStatusMoves returns canonical lane options available for an issue (preserving BoardLaneOrder).
func offeredStatusMovesImpl(iss protocol.Issue) []protocol.IssueStatus {
	cur := normalizeBoardStatus(iss.Status)
	allowed := map[protocol.IssueStatus]bool{cur: true}
	if len(iss.Moves) > 0 {
		for _, mv := range iss.Moves {
			allowed[normalizeBoardStatus(mv.To)] = true
		}
	} else {
		for _, lane := range boardLaneOrder[:5] {
			allowed[lane] = true
		}
	}
	out := make([]protocol.IssueStatus, 0, len(allowed))
	for _, lane := range boardLaneOrder {
		if allowed[lane] {
			out = append(out, lane)
		}
	}
	return out
}

// HandleBoardKey processes board & issue detail keyboard shortcuts (j/k, h/l, c, Space/Enter, e, s + 1..6, ?, Esc).
func handleBoardKeyImpl(kb *KeyboardState, issues []protocol.Issue, key string) KeyResult {
	if kb == nil {
		return KeyResult{}
	}
	k := strings.TrimSpace(key)
	low := strings.ToLower(k)

	// Escape always unwinds highest-priority transient UI cleanly (so subsequent 's'/'p' reopens without a click).
	if low == "escape" || low == "esc" {
		if kb.PriorityMenuOpen {
			kb.PriorityMenuOpen = false
			return KeyResult{Handled: true}
		}
		if kb.StatusMenuOpen {
			kb.StatusMenuOpen = false
			return KeyResult{Handled: true}
		}
		if kb.EditMode {
			kb.EditMode = false
			return KeyResult{Handled: true}
		}
		if IsIssueOverlayBlocking(kb.Overlay) {
			kb.Overlay = IssueOverlayTransition(kb.Overlay, IssueOverlayEvent{Kind: "dismiss"})
			return KeyResult{Handled: true}
		}
		kb.FocusedID = ""
		return KeyResult{Handled: true}
	}

	if k == "?" {
		return KeyResult{Handled: true, ShowHelp: true}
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
		return KeyResult{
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
			return KeyResult{
				Handled:      true,
				MovedIssueID: focused.Id,
				MoveToStatus: offered[idx],
			}
		}
	}

	// Shift+H / Shift+L moves focused issue one lane left/right.
	if k == "H" && focused != nil {
		curLane := normalizeBoardStatus(focused.Status)
		pos := slices.Index(boardLaneOrder[:5], curLane)
		if pos > 0 {
			return KeyResult{Handled: true, MovedIssueID: focused.Id, MoveToStatus: boardLaneOrder[pos-1]}
		}
	}
	if k == "L" && focused != nil {
		curLane := normalizeBoardStatus(focused.Status)
		pos := slices.Index(boardLaneOrder[:5], curLane)
		if pos >= 0 && pos+1 < 5 {
			return KeyResult{Handled: true, MovedIssueID: focused.Id, MoveToStatus: boardLaneOrder[pos+1]}
		}
	}

	switch low {
	case "s":
		if focused != nil {
			kb.PriorityMenuOpen = false
			kb.StatusMenuOpen = !kb.StatusMenuOpen
			return KeyResult{Handled: true}
		}
	case "p":
		if focused != nil {
			kb.StatusMenuOpen = false
			kb.PriorityMenuOpen = !kb.PriorityMenuOpen
			return KeyResult{Handled: true}
		}
	case "c":
		if !IsIssueOverlayBlocking(kb.Overlay) {
			kb.Overlay = IssueOverlayTransition(kb.Overlay, IssueOverlayEvent{Kind: "openNew"})
			return KeyResult{Handled: true, OpenCreate: true}
		}
	case "e":
		if focused != nil {
			kb.EditMode = true
			return KeyResult{Handled: true, OpenEdit: true}
		}
	case " ", "space":
		if focused != nil && kb.Overlay.Kind == OverlayNone {
			kb.Overlay = IssueOverlayTransition(kb.Overlay, IssueOverlayEvent{Kind: "peek", IssueID: focused.Id})
			return KeyResult{Handled: true}
		}
	case "enter":
		if focused != nil && kb.Overlay.Kind == OverlayNone {
			return KeyResult{Handled: true, OpenDetail: true}
		}
	case "j", "arrowdown":
		if len(issues) == 0 {
			return KeyResult{}
		}
		if focused != nil {
			if nextID, ok := stepBoardCardInLane(issues, focused, 1); ok {
				kb.FocusedID = nextID
				return KeyResult{Handled: true}
			}
		}
		nextIdx := focusedIdx + 1
		if nextIdx >= len(issues) {
			nextIdx = 0
		}
		kb.FocusedID = issues[nextIdx].Id
		return KeyResult{Handled: true}
	case "k", "arrowup":
		if len(issues) == 0 {
			return KeyResult{}
		}
		if focused != nil {
			if prevID, ok := stepBoardCardInLane(issues, focused, -1); ok {
				kb.FocusedID = prevID
				return KeyResult{Handled: true}
			}
		}
		prevIdx := focusedIdx - 1
		if prevIdx < 0 {
			prevIdx = len(issues) - 1
		}
		kb.FocusedID = issues[prevIdx].Id
		return KeyResult{Handled: true}
	case "h", "arrowleft":
		if len(issues) == 0 {
			return KeyResult{}
		}
		if focused == nil {
			kb.FocusedID = issues[0].Id
			return KeyResult{Handled: true}
		}
		if nextID, ok := switchBoardLaneFocus(issues, focused, -1); ok {
			kb.FocusedID = nextID
		}
		return KeyResult{Handled: true}
	case "l", "arrowright":
		if len(issues) == 0 {
			return KeyResult{}
		}
		if focused == nil {
			kb.FocusedID = issues[0].Id
			return KeyResult{Handled: true}
		}
		if nextID, ok := switchBoardLaneFocus(issues, focused, 1); ok {
			kb.FocusedID = nextID
		}
		return KeyResult{Handled: true}
	}
	return KeyResult{}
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
	byLane := make(map[protocol.IssueStatus][]protocol.IssueId, len(boardLaneOrder))
	curLane := normalizeBoardStatus(focused.Status)
	curRow := 0
	for _, iss := range issues {
		st := normalizeBoardStatus(iss.Status)
		if iss.Id == focused.Id {
			curRow = len(byLane[st])
		}
		byLane[st] = append(byLane[st], iss.Id)
	}
	curLaneIdx := max(slices.Index(boardLaneOrder, curLane), 0)
	for step := 1; step < len(boardLaneOrder); step++ {
		candIdx := curLaneIdx + dir*step
		if candIdx < 0 || candIdx >= len(boardLaneOrder) {
			break
		}
		cards := byLane[boardLaneOrder[candIdx]]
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
func toggleMarkdownChecklistLineImpl(body string, index int) (string, bool) {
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

// ParseMarkdownChecklist extracts interactive checkbox lines from markdown text.
func parseMarkdownChecklistImpl(body string) []IssueChecklistEntry {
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
