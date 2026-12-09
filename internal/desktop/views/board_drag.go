package views

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/locales"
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
	w.moveIssueOptimistic(s, id, from, to, before, true)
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

func uxText(s *shell.Shell, zh, en string) string {
	if s != nil && s.LocaleCode() == "en" {
		return en
	}
	return zh
}

type boardOptimisticMove struct {
	FromStatus protocol.IssueStatus
	ToStatus   protocol.IssueStatus
	BeforeID   protocol.IssueId
	BaseSeq    int64
	ReqKey     string
}

type boardOptimisticPatch struct {
	Title       *string
	Description *string
	Priority    *protocol.Priority
	BaseSeq     int64
}

type boardUndoKind string

const (
	boardUndoMove   boardUndoKind = "move"
	boardUndoDelete boardUndoKind = "delete"
)

type boardUndoEntry struct {
	ID           int64
	Kind         boardUndoKind
	IssueID      protocol.IssueId
	IssueNumber  int64
	IssueTitle   string
	FromStatus   protocol.IssueStatus
	ToStatus     protocol.IssueStatus
	PrevBeforeID protocol.IssueId
	Snapshot     *protocol.Issue
	Undone       bool
}

type boardUXState struct {
	optimisticMoves   map[protocol.IssueId]boardOptimisticMove
	optimisticEdits   map[protocol.IssueId]boardOptimisticPatch
	optimisticDeleted map[protocol.IssueId]bool
	undoStack         []boardUndoEntry
	nextUndoID        int64
	lastActiveIssueID protocol.IssueId
	createStatus      protocol.IssueStatus
	evidenceOpen      *myui.Signal[bool]
	depsSignals       map[protocol.IssueId]*myui.Signal[bool]
	activityOpen      *myui.Signal[bool]
}

func getBoardUX(w *Workbench) *boardUXState {
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	defer boardExtraMu.Unlock()
	return ensureBoardUXLocked(ex)
}

func ensureBoardUXLocked(ex *boardExtraState) *boardUXState {
	if ex.ux == nil {
		ex.ux = &boardUXState{
			optimisticMoves:   make(map[protocol.IssueId]boardOptimisticMove),
			optimisticEdits:   make(map[protocol.IssueId]boardOptimisticPatch),
			optimisticDeleted: make(map[protocol.IssueId]bool),
			evidenceOpen:      myui.NewSignal(false),
			depsSignals:       make(map[protocol.IssueId]*myui.Signal[bool]),
			activityOpen:      myui.NewSignal(false),
		}
	}
	return ex.ux
}

// #052 / #053 / #064: Project pending optimistic moves, edits, and soft-deletes onto the
// immutable BoardSlice issues without mutating StateFeed truth.
func (w *Workbench) effectiveBoardIssues(board *protocol.BoardSlice) []protocol.Issue {
	if board == nil || len(board.Issues) == 0 {
		return nil
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	if len(ux.optimisticMoves) == 0 && len(ux.optimisticEdits) == 0 && len(ux.optimisticDeleted) == 0 {
		boardExtraMu.Unlock()
		return board.Issues
	}
	out := make([]protocol.Issue, 0, len(board.Issues))
	type movedRec struct {
		iss      protocol.Issue
		beforeID protocol.IssueId
	}
	var moved []movedRec
	for _, raw := range board.Issues {
		if ux.optimisticDeleted[raw.Id] {
			continue
		}
		iss := raw
		if patch, ok := ux.optimisticEdits[iss.Id]; ok {
			if board.Seq > patch.BaseSeq &&
				(patch.Title == nil || iss.Title == *patch.Title) &&
				(patch.Description == nil || iss.Description == *patch.Description) &&
				(patch.Priority == nil || iss.Priority == *patch.Priority) {
				delete(ux.optimisticEdits, iss.Id)
			} else {
				if patch.Title != nil {
					iss.Title = *patch.Title
				}
				if patch.Description != nil {
					iss.Description = *patch.Description
					applyChecklistProgressOverlay(&iss, *patch.Description)
				}
				if patch.Priority != nil {
					iss.Priority = *patch.Priority
				}
			}
		}
		if mv, ok := ux.optimisticMoves[iss.Id]; ok {
			if board.Seq > mv.BaseSeq && normalizeBoardStatus(iss.Status) == normalizeBoardStatus(mv.ToStatus) && mv.BeforeID == "" {
				delete(ux.optimisticMoves, iss.Id)
				out = append(out, iss)
				continue
			}
			iss.Status = mv.ToStatus
			moved = append(moved, movedRec{iss: iss, beforeID: mv.BeforeID})
			continue
		}
		out = append(out, iss)
	}
	boardExtraMu.Unlock()

	for _, mv := range moved {
		if mv.beforeID != "" {
			inserted := false
			for i := range out {
				if out[i].Id == mv.beforeID {
					out = slices.Insert(out, i, mv.iss)
					inserted = true
					break
				}
			}
			if !inserted {
				out = append(out, mv.iss)
			}
		} else {
			out = append(out, mv.iss)
		}
	}
	return out
}

func applyChecklistProgressOverlay(iss *protocol.Issue, desc string) {
	items := ParseMarkdownChecklist(desc)
	if len(items) == 0 {
		return
	}
	passed := int64(0)
	for _, it := range items {
		if it.Checked {
			passed++
		}
	}
	total := int64(len(items))
	iss.Acceptance = &protocol.AcceptanceProgress{Passed: passed, Pending: total - passed, Total: total}
}

func (w *Workbench) effectiveBoardSnap(s *shell.Shell, board *protocol.BoardSlice) ([]protocol.Issue, map[protocol.IssueId]protocol.Issue) {
	if board == nil {
		return nil, map[protocol.IssueId]protocol.Issue{}
	}
	effectiveAll := w.effectiveBoardIssues(board)
	w.mu.RLock()
	scope, repoFilter := w.BoardScope, w.BoardRepoFilter
	w.mu.RUnlock()
	if scope == "" {
		scope = "all"
	}
	query := strings.TrimSpace(strings.ToLower(w.BoardFilter.Peek()))
	filtered := filterBoardIssuesScoped(effectiveAll, query, scope, repoFilter)
	byID := make(map[protocol.IssueId]protocol.Issue, len(effectiveAll))
	for _, iss := range effectiveAll {
		byID[iss.Id] = iss
	}
	return filtered, byID
}

// #052 & #064: Optimistic move with instant local lane/count update, conflict rollback, and Undo toast/Cmd+Z.
func (w *Workbench) moveIssueOptimistic(s *shell.Shell, id protocol.IssueId, from, to protocol.IssueStatus, before protocol.IssueId, recordUndo bool) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	board := s.Bridge.Board()
	var baseSeq, issNum int64
	var issTitle string
	var prevBefore protocol.IssueId
	if board != nil {
		baseSeq = board.Seq
		effective := w.effectiveBoardIssues(board)
		for i, cand := range effective {
			if cand.Id == id {
				if from == "" {
					from = normalizeBoardStatus(cand.Status)
				}
				issNum, issTitle = cand.Number, cand.Title
				for j := i + 1; j < len(effective); j++ {
					if normalizeBoardStatus(effective[j].Status) == normalizeBoardStatus(from) {
						prevBefore = effective[j].Id
						break
					}
				}
				break
			}
		}
	}
	fromNorm, toNorm := normalizeBoardStatus(from), normalizeBoardStatus(to)
	if fromNorm == toNorm && (before == "" || before == id) {
		return
	}
	w.mu.Lock()
	w.NextLocalMsgSeq++
	seq := w.NextLocalMsgSeq
	w.mu.Unlock()
	reqKey := fmt.Sprintf("board:move:%s:%s:%d", id, toNorm, seq)

	ex := getBoardExtra(w)
	var undoID int64
	boardExtraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	ux.optimisticMoves[id] = boardOptimisticMove{
		FromStatus: fromNorm, ToStatus: toNorm, BeforeID: before, BaseSeq: baseSeq, ReqKey: reqKey,
	}
	if recordUndo && fromNorm != toNorm {
		ux.nextUndoID++
		undoID = ux.nextUndoID
		ux.undoStack = append(ux.undoStack, boardUndoEntry{
			ID: undoID, Kind: boardUndoMove, IssueID: id, IssueNumber: issNum,
			IssueTitle: issTitle, FromStatus: fromNorm, ToStatus: toNorm, PrevBeforeID: prevBefore,
		})
		if len(ux.undoStack) > 20 {
			ux.undoStack = ux.undoStack[len(ux.undoStack)-20:]
		}
	}
	boardExtraMu.Unlock()
	ex.bumpChrome(s)
	s.Bump()

	var op string
	var req any
	if fromNorm == toNorm {
		op = protocol.EndpointIssueUpdate.Op()
		beforeStr := string(before)
		req = protocol.IssueUpdateInput{Id: string(id), Before: &beforeStr}
	} else {
		op = protocol.EndpointIssueStatusUpdate.Op()
		inp := protocol.IssueStatusUpdateInput{Id: string(id), Status: toNorm, RequestKey: &reqKey}
		if before != "" && before != id {
			beforeStr := string(before)
			inp.Edit = &protocol.IssueUpdate{Before: &beforeStr}
		}
		req = inp
	}
	onDone := func(_ bridge.CallReply, err error) {
		if err != nil {
			boardExtraMu.Lock()
			if cur, ok := ensureBoardUXLocked(ex).optimisticMoves[id]; ok && cur.ReqKey == reqKey {
				delete(ex.ux.optimisticMoves, id)
			}
			boardExtraMu.Unlock()
			s.NotifyError(uxText(s, "移动工单冲突，已恢复原列", "Move conflict — restored card"), err)
			ex.bumpChrome(s)
			s.Bump()
		}
	}
	if s.Host == nil || s.Host.MainWindow() == nil {
		reply, err := s.Bridge.CallOptimistic(context.Background(), protocol.SliceKindBoard, reqKey, fmt.Sprintf("Move %s -> %s", id, toNorm), op, req)
		onDone(reply, err)
	} else {
		w.RunRPCAsync(s, "board-move-"+string(id), 8*time.Second, op, req, onDone)
	}
	if recordUndo && undoID > 0 {
		title := uxText(s,
			fmt.Sprintf("已移动 #%d 到「%s」", issNum, issueStatusLabel(s, toNorm)),
			fmt.Sprintf("Moved #%d to %s", issNum, issueStatusLabel(s, toNorm)))
		if toNorm == protocol.IssueStatusCanceled {
			title = uxText(s, fmt.Sprintf("已取消工单 #%d", issNum), fmt.Sprintf("Canceled issue #%d", issNum))
		}
		s.NotifyUndo(title, issTitle, "", 6*time.Second, func() { w.undoBoardEntryByID(s, undoID) })
	}
}

// #064: Delete with Undo toast & Cmd+Z recovery (soft-hides immediately, dispatches issue.delete, recreates on Undo).
func (w *Workbench) deleteBoardIssueWithUndo(s *shell.Shell, id protocol.IssueId) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	var snapCopy *protocol.Issue
	if board := s.Bridge.Board(); board != nil {
		if found := findIssueByID(w.effectiveBoardIssues(board), id); found != nil {
			cp := *found
			snapCopy = &cp
		}
	}
	ex := getBoardExtra(w)
	var undoID int64
	boardExtraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	ux.optimisticDeleted[id] = true
	ex.confirmDeleteID = ""
	if snapCopy != nil {
		ux.nextUndoID++
		undoID = ux.nextUndoID
		ux.undoStack = append(ux.undoStack, boardUndoEntry{
			ID: undoID, Kind: boardUndoDelete, IssueID: id, IssueNumber: snapCopy.Number,
			IssueTitle: snapCopy.Title, FromStatus: normalizeBoardStatus(snapCopy.Status), Snapshot: snapCopy,
		})
		if len(ux.undoStack) > 20 {
			ux.undoStack = ux.undoStack[len(ux.undoStack)-20:]
		}
	}
	boardExtraMu.Unlock()

	w.mu.Lock()
	if w.SelectedIssueID == id {
		w.SelectedIssueID = ""
	}
	w.mu.Unlock()
	if s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Remove("board-issue-detail")
	}
	ex.bumpModal(s)
	ex.bumpChrome(s)

	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueDelete.Op(), protocol.IssueDeleteInput{Id: string(id)})
	boardExtraMu.Lock()
	if err != nil {
		delete(ensureBoardUXLocked(ex).optimisticDeleted, id)
		ex.statusNotice = locales.BoardDeleteFailed() + err.Error()
	} else {
		ex.statusNotice = locales.BoardIssueDeleted()
	}
	boardExtraMu.Unlock()
	if err != nil {
		s.NotifyError(uxText(s, "删除工单失败", "Failed to delete issue"), err)
		s.Bump()
		return err
	}
	if undoID > 0 && snapCopy != nil {
		s.NotifyUndo(
			uxText(s, fmt.Sprintf("已删除工单 #%d", snapCopy.Number), fmt.Sprintf("Deleted issue #%d", snapCopy.Number)),
			snapCopy.Title, "", 6*time.Second,
			func() { w.undoBoardEntryByID(s, undoID) },
		)
	}
	s.Bump()
	return nil
}

// UndoLastBoardAction pops the most recent board move/cancel/delete entry (triggered by Cmd+Z).
func (w *Workbench) UndoLastBoardAction(s *shell.Shell) bool {
	if s == nil {
		return false
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	var targetID int64
	for _, entry := range slices.Backward(ux.undoStack) {
		if !entry.Undone {
			targetID = entry.ID
			break
		}
	}
	boardExtraMu.Unlock()
	if targetID == 0 {
		return false
	}
	return w.undoBoardEntryByID(s, targetID)
}

func (w *Workbench) undoBoardEntryByID(s *shell.Shell, entryID int64) bool {
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	var entry *boardUndoEntry
	for i := range ux.undoStack {
		if ux.undoStack[i].ID == entryID && !ux.undoStack[i].Undone {
			ux.undoStack[i].Undone = true
			cp := ux.undoStack[i]
			entry = &cp
			break
		}
	}
	boardExtraMu.Unlock()
	if entry == nil {
		return false
	}
	switch entry.Kind {
	case boardUndoMove:
		w.moveIssueOptimistic(s, entry.IssueID, entry.ToStatus, entry.FromStatus, entry.PrevBeforeID, false)
		s.NotifyInfo(
			uxText(s, fmt.Sprintf("已撤销：#%d 返回「%s」", entry.IssueNumber, issueStatusLabel(s, entry.FromStatus)),
				fmt.Sprintf("Undone: #%d restored to %s", entry.IssueNumber, issueStatusLabel(s, entry.FromStatus))),
			entry.IssueTitle,
		)
		return true
	case boardUndoDelete:
		boardExtraMu.Lock()
		delete(ensureBoardUXLocked(ex).optimisticDeleted, entry.IssueID)
		boardExtraMu.Unlock()
		if entry.Snapshot != nil {
			repo := ""
			if entry.Snapshot.Repo != nil {
				repo = *entry.Snapshot.Repo
			}
			_ = w.CreateBoardIssueWithContext(s, entry.Snapshot.Title, entry.Snapshot.Description, repo, entry.FromStatus, entry.Snapshot.Priority)
		}
		ex.bumpChrome(s)
		s.Bump()
		return true
	}
	return false
}

// #053: Optimistic patch for priority, title, description, and checklist progress.
func (w *Workbench) updateBoardIssueOptimistic(s *shell.Shell, id protocol.IssueId, title, desc string, prio protocol.Priority) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	t, d := strings.TrimSpace(title), strings.TrimSpace(desc)
	var baseSeq int64
	if board := s.Bridge.Board(); board != nil {
		baseSeq = board.Seq
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	prevPatch, hadPrev := ux.optimisticEdits[id]
	patch := boardOptimisticPatch{Priority: &prio, BaseSeq: baseSeq}
	if t != "" {
		patch.Title = &t
	}
	if d != "" {
		patch.Description = &d
	}
	ux.optimisticEdits[id] = patch
	boardExtraMu.Unlock()
	ex.bumpModalMeta(s)
	ex.bumpChrome(s)

	req := protocol.IssueUpdateInput{Id: string(id), Priority: &prio}
	if t != "" {
		req.Title = &t
	}
	if d != "" {
		req.Description = &d
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), req)
	boardExtraMu.Lock()
	if err != nil {
		if hadPrev {
			ux.optimisticEdits[id] = prevPatch
		} else {
			delete(ux.optimisticEdits, id)
		}
		ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
	} else {
		ex.statusNotice = locales.BoardIssueUpdated()
	}
	boardExtraMu.Unlock()
	if err != nil {
		s.NotifyError(uxText(s, "保存工单修改失败", "Failed to save issue update"), err)
	}
	ex.bumpModalMeta(s)
	s.Bump()
	return err
}

// #041: Quick priority update via keyboard (P + 1..4) or modal button.
func (w *Workbench) SetIssuePriorityOptimistic(s *shell.Shell, id protocol.IssueId, prio protocol.Priority) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	var title, desc string
	if board := s.Bridge.Board(); board != nil {
		if iss := findIssueByID(w.effectiveBoardIssues(board), id); iss != nil {
			title, desc = iss.Title, iss.Description
		}
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if ex.editIssueID == id {
		ex.editPriority = prio
	}
	boardExtraMu.Unlock()
	_ = w.updateBoardIssueOptimistic(s, id, title, desc, prio)
}
