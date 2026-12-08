package views

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

// boardCardDrag is the typed drag payload carried by mygo/ui Element.Drag / OnDrop
// for native pointer drag-and-drop across Kanban lanes and intra-lane card slots.
type boardCardDrag struct {
	ID   protocol.IssueId
	From protocol.IssueStatus
}

// MoveOrPlaceIssue dispatches an optimistic cross-lane status move (with optional slot
// placement before `before`) or an intra-lane reorder via `issue.update{Before}`.
func (w *Workbench) MoveOrPlaceIssue(s *shell.Shell, id protocol.IssueId, from, to protocol.IssueStatus, before protocol.IssueId) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	if from == to && (before == "" || before == id) {
		return
	}
	w.mu.Lock()
	w.NextLocalMsgSeq++
	seq := w.NextLocalMsgSeq
	w.mu.Unlock()

	if from == to {
		reqKey := fmt.Sprintf("board:place:%s:%s:%d", id, before, seq)
		beforeStr := string(before)
		_, _ = s.Bridge.CallOptimistic(
			context.Background(),
			protocol.SliceKindBoard,
			reqKey,
			fmt.Sprintf("Reorder %s before %s", id, before),
			protocol.EndpointIssueUpdate.Op(),
			protocol.IssueUpdateInput{
				Id:     string(id),
				Before: &beforeStr,
			},
		)
		s.Bump()
		return
	}

	reqKey := fmt.Sprintf("board:move:%s:%s:%d", id, to, seq)
	input := protocol.IssueStatusUpdateInput{
		Id:         string(id),
		Status:     to,
		RequestKey: &reqKey,
	}
	if before != "" && before != id {
		beforeStr := string(before)
		input.Edit = &protocol.IssueUpdate{Before: &beforeStr}
	}
	_, _ = s.Bridge.CallOptimistic(
		context.Background(),
		protocol.SliceKindBoard,
		reqKey,
		fmt.Sprintf("Move %s -> %s", id, to),
		protocol.EndpointIssueStatusUpdate.Op(),
		input,
	)
	s.Bump()
}

func (w *Workbench) setBoardPointerDragging(s *shell.Shell, id protocol.IssueId, active bool) {
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if active {
		ex.pointerDragActive = true
		ex.pointerDragID = id
	} else if ex.pointerDragID == id {
		ex.pointerDragActive = false
		ex.pointerDragID = ""
		ex.hoverLane = ""
		ex.hoverBeforeID = ""
	}
	boardExtraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

func (w *Workbench) setBoardPointerHoverLane(s *shell.Shell, lane protocol.IssueStatus, over bool) {
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	changed := false
	if over {
		if ex.hoverLane != lane || ex.hoverBeforeID != "" {
			ex.hoverLane = lane
			ex.hoverBeforeID = ""
			changed = true
		}
	} else if ex.hoverLane == lane && ex.hoverBeforeID == "" {
		ex.hoverLane = ""
		changed = true
	}
	boardExtraMu.Unlock()
	if changed && s != nil {
		s.Bump()
	}
}

func (w *Workbench) setBoardPointerHoverCard(s *shell.Shell, lane protocol.IssueStatus, cardID protocol.IssueId, over bool) {
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	changed := false
	if over {
		if ex.hoverLane != lane || ex.hoverBeforeID != cardID {
			ex.hoverLane = lane
			ex.hoverBeforeID = cardID
			changed = true
		}
	} else if ex.hoverBeforeID == cardID {
		ex.hoverBeforeID = ""
		changed = true
	}
	boardExtraMu.Unlock()
	if changed && s != nil {
		s.Bump()
	}
}

func (w *Workbench) clearBoardPointerDrag(s *shell.Shell) {
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ex.pointerDragActive = false
	ex.pointerDragID = ""
	ex.hoverLane = ""
	ex.hoverBeforeID = ""
	boardExtraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

func mapBoardKeyEvent(ev myui.KeyEvent) string {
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
		return "h"
	case myui.KeyRight, myui.KeyL:
		return "l"
	case myui.KeyC:
		return "c"
	case myui.KeyE:
		return "e"
	case myui.KeyS:
		return "s"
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

// ensureBoardCommentsLoaded fetches persisted issue comments once per selected issue via TaskGroup.
func (w *Workbench) ensureBoardCommentsLoaded(s *shell.Shell, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" || !platform.IsAppRunning() {
		return
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if ex.commentsLoaded[issueID] || ex.commentsLoading[issueID] {
		boardExtraMu.Unlock()
		return
	}
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	ex.commentsLoading[issueID] = true
	tg := ex.tasks
	boardExtraMu.Unlock()

	tg.Go("board-comments-"+string(issueID), func(ctx context.Context) {
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		raw, err := s.Bridge.Call(callCtx, protocol.EndpointIssueCommentList.Op(), protocol.IssueCommentListInput{Id: string(issueID)})
		boardExtraMu.Lock()
		delete(ex.commentsLoading, issueID)
		ex.commentsLoaded[issueID] = true
		if err == nil && len(raw.Payload) > 0 {
			var items []protocol.IssueComment
			if json.Unmarshal(raw.Payload, &items) == nil && len(items) > 0 {
				merged := make([]boardCommentItem, 0, len(items))
				for _, c := range items {
					author := strings.TrimSpace(c.Author.Id)
					if author == "" {
						author = "user"
					}
					merged = append(merged, boardCommentItem{
						Author: author,
						Text:   c.Body,
						At:     time.UnixMilli(c.CreatedAt),
					})
				}
				ex.localComments[issueID] = merged
			}
		}
		boardExtraMu.Unlock()
		s.WakeFromBackground()
	})
}

func (w *Workbench) shiftIssueScheduleDays(s *shell.Shell, iss protocol.Issue, deltaDays int64) {
	if s == nil || s.Bridge == nil || iss.Id == "" || deltaDays == 0 {
		return
	}
	const dayMs int64 = 86_400_000
	now := time.Now().UnixMilli()
	start := now
	if iss.StartAt != nil {
		start = int64(*iss.StartAt)
	} else if iss.CreatedAt > 0 {
		start = iss.CreatedAt
	}
	due := start + 2*dayMs
	if iss.DueAt != nil {
		due = int64(*iss.DueAt)
	}
	nextStart := protocol.JsNumber(start + deltaDays*dayMs)
	nextDue := protocol.JsNumber(due + deltaDays*dayMs)
	_, _ = s.Bridge.CallOptimistic(
		context.Background(),
		protocol.SliceKindBoard,
		fmt.Sprintf("board:sched:%s:%d", iss.Id, int64(nextStart)),
		fmt.Sprintf("Reschedule %s (%+dd)", iss.Id, deltaDays),
		protocol.EndpointIssueUpdate.Op(),
		protocol.IssueUpdateInput{
			Id:      string(iss.Id),
			StartAt: &nextStart,
			DueAt:   &nextDue,
		},
	)
	s.Bump()
}

func (w *Workbench) attachPickedIssueFiles(s *shell.Shell, issID protocol.IssueId, paths []string) {
	for _, fp := range paths {
		raw, err := os.ReadFile(fp)
		if err != nil {
			continue
		}
		mimeType := http.DetectContentType(raw)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		_ = w.AttachIssueFile(s, issID, filepath.Base(fp), mimeType, raw)
	}
}
