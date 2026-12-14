package board

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// boardCardDrag aliases the pure business drag payload carried by mygo/ui Element.Drag / OnDrop.
type boardCardDrag = bizboard.CardDrag

// BeginIssueDrag enters DragDragging for issueID from its current status column.
// Dismisses any open issue detail modal so the full Kanban lanes are unobstructed for dropping.
func (pg *Page) BeginIssueDrag(s *shell.Shell, issueID protocol.IssueId, from protocol.IssueStatus) {
	pg.mu.Lock()
	pg.SelectedIssueID = ""
	pg.Drag = BoardDragState{
		Phase:       DragDragging,
		IssueID:     issueID,
		FromStatus:  from,
		HoverStatus: from,
	}
	pg.mu.Unlock()
	pg.ensureExtra().bumpAll(s)
}

// HoverIssueDrag transitions an active drag into DragDropTarget over targetStatus.
func (pg *Page) HoverIssueDrag(s *shell.Shell, targetStatus protocol.IssueStatus) {
	pg.mu.Lock()
	if pg.Drag.Phase == DragIdle {
		pg.mu.Unlock()
		return
	}
	pg.Drag.Phase = DragDropTarget
	pg.Drag.HoverStatus = targetStatus
	pg.mu.Unlock()
	pg.ensureExtra().bumpChrome(s)
}

// CancelIssueDrag resets the Kanban drag FSM back to DragIdle without emitting an RPC.
func (pg *Page) CancelIssueDrag(s *shell.Shell) {
	pg.mu.Lock()
	pg.Drag = BoardDragState{Phase: DragIdle}
	pg.mu.Unlock()
	pg.ensureExtra().bumpChrome(s)
}

// DropIssueDrag completes an active drag onto targetStatus, resets the FSM to DragIdle,
// and dispatches an optimistic status move through s.Bridge.CallOptimistic.
func (pg *Page) DropIssueDrag(s *shell.Shell, targetStatus protocol.IssueStatus) {
	pg.mu.Lock()
	drag := pg.Drag
	pg.Drag = BoardDragState{Phase: DragIdle}
	pg.mu.Unlock()
	if drag.Phase == DragIdle || drag.IssueID == "" {
		pg.ensureExtra().bumpChrome(s)
		return
	}
	if drag.FromStatus != targetStatus {
		pg.MoveIssueStatus(s, drag.IssueID, targetStatus)
		return
	}
	pg.ensureExtra().bumpChrome(s)
}

// MoveOrPlaceIssue dispatches an optimistic cross-lane status move (with optional slot
// placement before `before`) or an intra-lane reorder via `issue.update{Before}`.
func (pg *Page) MoveOrPlaceIssue(s *shell.Shell, id protocol.IssueId, from, to protocol.IssueStatus, before protocol.IssueId) {
	pg.moveIssueOptimistic(s, id, from, to, before, true)
}

func (pg *Page) setBoardPointerDragging(s *shell.Shell, id protocol.IssueId, active bool) {
	pg.mu.Lock()
	if active {
		pg.SelectedIssueID = ""
		pg.Drag = BoardDragState{
			Phase:   DragDragging,
			Pointer: true,
			IssueID: id,
		}
	} else if pg.Drag.Pointer && pg.Drag.IssueID == id {
		pg.Drag = BoardDragState{Phase: DragIdle}
	}
	pg.mu.Unlock()
	pg.ensureExtra().bumpAll(s)
}

func (pg *Page) setBoardPointerHoverLane(s *shell.Shell, lane protocol.IssueStatus, over bool) {
	pg.mu.Lock()
	changed := false
	if pg.Drag.Pointer && pg.Drag.Phase != DragIdle {
		if over {
			if pg.Drag.Phase != DragDropTarget || pg.Drag.HoverStatus != lane || pg.Drag.HoverBeforeID != "" {
				pg.Drag.Phase = DragDropTarget
				pg.Drag.HoverStatus = lane
				pg.Drag.HoverBeforeID = ""
				changed = true
			}
		} else if pg.Drag.HoverStatus == lane && pg.Drag.HoverBeforeID == "" {
			pg.Drag.Phase = DragDragging
			pg.Drag.HoverStatus = ""
			changed = true
		}
	}
	pg.mu.Unlock()
	if changed {
		pg.ensureExtra().bumpChrome(s)
	}
}

func (pg *Page) setBoardPointerHoverCard(s *shell.Shell, lane protocol.IssueStatus, cardID protocol.IssueId, over bool) {
	pg.mu.Lock()
	changed := false
	if pg.Drag.Pointer && pg.Drag.Phase != DragIdle {
		if over {
			if pg.Drag.Phase != DragDropTarget || pg.Drag.HoverStatus != lane || pg.Drag.HoverBeforeID != cardID {
				pg.Drag.Phase = DragDropTarget
				pg.Drag.HoverStatus = lane
				pg.Drag.HoverBeforeID = cardID
				changed = true
			}
		} else if pg.Drag.HoverBeforeID == cardID {
			pg.Drag.HoverBeforeID = ""
			changed = true
		}
	}
	pg.mu.Unlock()
	if changed {
		pg.ensureExtra().bumpChrome(s)
	}
}

func (pg *Page) clearBoardPointerDrag(s *shell.Shell) {
	pg.mu.Lock()
	if pg.Drag.Pointer {
		pg.Drag = BoardDragState{Phase: DragIdle}
	}
	pg.mu.Unlock()
	pg.ensureExtra().bumpChrome(s)
}

// #052 / #053 / #064: Project pending optimistic moves, edits, and soft-deletes onto the
// immutable BoardSlice issues without mutating StateFeed truth.
func (pg *Page) effectiveBoardIssues(board *protocol.BoardSlice) []protocol.Issue {
	if board == nil || len(board.Issues) == 0 {
		return nil
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	if len(ux.optimisticMoves) == 0 && len(ux.optimisticEdits) == 0 && len(ux.optimisticDeleted) == 0 {
		pg.extraMu.Unlock()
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
	pg.extraMu.Unlock()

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

func (pg *Page) effectiveBoardSnap(_ *shell.Shell, board *protocol.BoardSlice) ([]protocol.Issue, map[protocol.IssueId]protocol.Issue) {
	if board == nil {
		return nil, map[protocol.IssueId]protocol.Issue{}
	}
	effectiveAll := pg.effectiveBoardIssues(board)
	pg.mu.RLock()
	scope, repoFilter := pg.Scope, pg.RepoFilter
	pg.mu.RUnlock()
	if scope == "" {
		scope = "all"
	}
	query := strings.TrimSpace(strings.ToLower(pg.Filter.Peek()))
	filtered := filterBoardIssuesScoped(effectiveAll, query, scope, repoFilter)
	byID := make(map[protocol.IssueId]protocol.Issue, len(effectiveAll))
	for _, iss := range effectiveAll {
		byID[iss.Id] = iss
	}
	return filtered, byID
}

// #052 & #064: Optimistic move with instant local lane/count update, conflict rollback, and Undo toast/Cmd+Z.
func (pg *Page) moveIssueOptimistic(s *shell.Shell, id protocol.IssueId, from, to protocol.IssueStatus, before protocol.IssueId, recordUndo bool) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	board := s.Bridge.Board()
	var baseSeq, issNum int64
	var issTitle string
	var prevBefore protocol.IssueId
	if board != nil {
		baseSeq = board.Seq
		effective := pg.effectiveBoardIssues(board)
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
	seq := pg.nextSeq()
	reqKey := fmt.Sprintf("board:move:%s:%s:%d", id, toNorm, seq)

	ex := pg.ensureExtra()
	var undoID int64
	pg.extraMu.Lock()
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
	pg.extraMu.Unlock()
	ex.bumpChrome(s)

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
			pg.extraMu.Lock()
			if cur, ok := ensureBoardUXLocked(ex).optimisticMoves[id]; ok && cur.ReqKey == reqKey {
				delete(ex.ux.optimisticMoves, id)
			}
			pg.extraMu.Unlock()
			s.NotifyError(uxText(s, "移动工单冲突，已恢复原列", "Move conflict — restored card"), err)
			ex.bumpChrome(s)
		}
	}
	if s.Host == nil || s.Host.MainWindow() == nil {
		reply, err := s.Bridge.CallOptimistic(context.Background(), protocol.SliceKindBoard, reqKey, fmt.Sprintf("Move %s -> %s", id, toNorm), op, req)
		onDone(reply, err)
	} else {
		s.RunRPCAsync("board-move-"+string(id), 8*time.Second, op, req, onDone)
	}
	if recordUndo && undoID > 0 {
		title := uxText(s,
			fmt.Sprintf("已移动 #%d 到「%s」", issNum, issueStatusLabel(s, toNorm)),
			fmt.Sprintf("Moved #%d to %s", issNum, issueStatusLabel(s, toNorm)))
		if toNorm == protocol.IssueStatusCanceled {
			title = uxText(s, fmt.Sprintf("已取消工单 #%d", issNum), fmt.Sprintf("Canceled issue #%d", issNum))
		}
		s.NotifyUndo(title, issTitle, "", 6*time.Second, func() { pg.undoBoardEntryByID(s, undoID) })
	}
}

// #064: Delete with Undo toast & Cmd+Z recovery (soft-hides immediately, dispatches issue.delete, recreates on Undo).
func (pg *Page) deleteBoardIssueWithUndo(s *shell.Shell, id protocol.IssueId) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	var snapCopy *protocol.Issue
	if board := s.Bridge.Board(); board != nil {
		if found := FindIssueByID(pg.effectiveBoardIssues(board), id); found != nil {
			cp := *found
			snapCopy = &cp
		}
	}
	ex := pg.ensureExtra()
	var undoID int64
	pg.extraMu.Lock()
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
	pg.extraMu.Unlock()

	pg.mu.Lock()
	if pg.SelectedIssueID == id {
		pg.SelectedIssueID = ""
	}
	pg.mu.Unlock()
	if s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Remove("board-issue-detail")
	}
	ex.bumpModal(s)
	ex.bumpChrome(s)

	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueDelete.Op(), protocol.IssueDeleteInput{Id: string(id)})
	pg.extraMu.Lock()
	if err != nil {
		delete(ensureBoardUXLocked(ex).optimisticDeleted, id)
		ex.statusNotice = locales.BoardDeleteFailed() + err.Error()
	} else {
		ex.statusNotice = locales.BoardIssueDeleted()
	}
	pg.extraMu.Unlock()
	if err != nil {
		s.NotifyError(uxText(s, "删除工单失败", "Failed to delete issue"), err)
		ex.bumpAll(s)
		return err
	}
	if undoID > 0 && snapCopy != nil {
		s.NotifyUndo(
			uxText(s, fmt.Sprintf("已删除工单 #%d", snapCopy.Number), fmt.Sprintf("Deleted issue #%d", snapCopy.Number)),
			snapCopy.Title, "", 6*time.Second,
			func() { pg.undoBoardEntryByID(s, undoID) },
		)
	}
	ex.bumpAll(s)
	return nil
}

// UndoLastBoardAction pops the most recent board move/cancel/delete entry (triggered by Cmd+Z).
func (pg *Page) UndoLastBoardAction(s *shell.Shell) bool {
	if s == nil {
		return false
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	var targetID int64
	for _, entry := range slices.Backward(ux.undoStack) {
		if !entry.Undone {
			targetID = entry.ID
			break
		}
	}
	pg.extraMu.Unlock()
	if targetID == 0 {
		return false
	}
	return pg.undoBoardEntryByID(s, targetID)
}

func (pg *Page) undoBoardEntryByID(s *shell.Shell, entryID int64) bool {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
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
	pg.extraMu.Unlock()
	if entry == nil {
		return false
	}
	switch entry.Kind {
	case boardUndoMove:
		pg.moveIssueOptimistic(s, entry.IssueID, entry.ToStatus, entry.FromStatus, entry.PrevBeforeID, false)
		s.NotifyInfo(
			uxText(s, fmt.Sprintf("已撤销：#%d 返回「%s」", entry.IssueNumber, issueStatusLabel(s, entry.FromStatus)),
				fmt.Sprintf("Undone: #%d restored to %s", entry.IssueNumber, issueStatusLabel(s, entry.FromStatus))),
			entry.IssueTitle,
		)
		return true
	case boardUndoDelete:
		pg.extraMu.Lock()
		delete(ensureBoardUXLocked(ex).optimisticDeleted, entry.IssueID)
		pg.extraMu.Unlock()
		if entry.Snapshot != nil {
			repo := ""
			if entry.Snapshot.Repo != nil {
				repo = *entry.Snapshot.Repo
			}
			_ = pg.CreateBoardIssueWithContext(s, entry.Snapshot.Title, entry.Snapshot.Description, repo, entry.FromStatus, entry.Snapshot.Priority)
		}
		ex.bumpAll(s)
		return true
	}
	return false
}

// #053: Optimistic patch for priority, title, description, and checklist progress.
func (pg *Page) updateBoardIssueOptimistic(s *shell.Shell, id protocol.IssueId, title, desc string, prio protocol.Priority) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	t, d := strings.TrimSpace(title), strings.TrimSpace(desc)
	var baseSeq int64
	if board := s.Bridge.Board(); board != nil {
		baseSeq = board.Seq
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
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
	pg.extraMu.Unlock()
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
	pg.extraMu.Lock()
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
	pg.extraMu.Unlock()
	if err != nil {
		s.NotifyError(uxText(s, "保存工单修改失败", "Failed to save issue update"), err)
	}
	ex.bumpModalMeta(s)
	ex.bumpChrome(s)
	return err
}

// SetIssuePriorityOptimistic applies a quick priority update via keyboard (P + 1..4) or modal button (#041).
func (pg *Page) SetIssuePriorityOptimistic(s *shell.Shell, id protocol.IssueId, prio protocol.Priority) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	var title, desc string
	if board := s.Bridge.Board(); board != nil {
		if iss := FindIssueByID(pg.effectiveBoardIssues(board), id); iss != nil {
			title, desc = iss.Title, iss.Description
		}
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	if ex.editIssueID == id {
		ex.editPriority = prio
	}
	pg.extraMu.Unlock()
	_ = pg.updateBoardIssueOptimistic(s, id, title, desc, prio)
}
