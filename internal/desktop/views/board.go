package views

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

type boardStatusColumn struct {
	Status  protocol.IssueStatus
	EnLabel string
	TitleFn func() string
	Tone    components.TagTone
}

var boardColumns = []boardStatusColumn{
	{Status: protocol.IssueStatusBacklog, EnLabel: "Backlog", TitleFn: locales.SharedStatusBacklog, Tone: components.TagToneNeutral},
	{Status: protocol.IssueStatusTodo, EnLabel: "Todo", TitleFn: locales.SharedStatusTodo, Tone: components.TagToneInfo},
	{Status: protocol.IssueStatusInProgress, EnLabel: "In Progress", TitleFn: locales.SharedStatusInProgress, Tone: components.TagToneInfo},
	{Status: protocol.IssueStatusInReview, EnLabel: "In Review", TitleFn: locales.SharedStatusInReview, Tone: components.TagToneWait},
	{Status: protocol.IssueStatusDone, EnLabel: "Done", TitleFn: locales.SharedStatusDone, Tone: components.TagToneOk},
	{Status: protocol.IssueStatusCanceled, EnLabel: "Canceled", TitleFn: locales.SharedStatusCanceled, Tone: components.TagToneBad},
}

func boardColumnTitle(_ *shell.Shell, col boardStatusColumn) string {
	if col.TitleFn != nil {
		return col.TitleFn()
	}
	return string(col.Status)
}

func issueStatusLabel(s *shell.Shell, st protocol.IssueStatus) string {
	for _, c := range boardColumns {
		if c.Status == st {
			return boardColumnTitle(s, c)
		}
	}
	return string(st)
}

// BeginIssueDrag enters DragDragging for issueID from its current status column.
// Dismisses any open issue detail modal so the full Kanban lanes are unobstructed for dropping.
func (w *Workbench) BeginIssueDrag(s *shell.Shell, issueID protocol.IssueId, from protocol.IssueStatus) {
	w.mu.Lock()
	w.SelectedIssueID = ""
	w.Drag = BoardDragState{
		Phase:       DragDragging,
		IssueID:     issueID,
		FromStatus:  from,
		HoverStatus: from,
	}
	w.mu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// HoverIssueDrag transitions an active drag into DragDropTarget over targetStatus.
func (w *Workbench) HoverIssueDrag(s *shell.Shell, targetStatus protocol.IssueStatus) {
	w.mu.Lock()
	if w.Drag.Phase == DragIdle {
		w.mu.Unlock()
		return
	}
	w.Drag.Phase = DragDropTarget
	w.Drag.HoverStatus = targetStatus
	w.mu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// CancelIssueDrag resets the Kanban drag FSM back to DragIdle without emitting an RPC.
func (w *Workbench) CancelIssueDrag(s *shell.Shell) {
	w.mu.Lock()
	w.Drag = BoardDragState{Phase: DragIdle}
	w.mu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// DropIssueDrag completes an active drag onto targetStatus, resets the FSM to DragIdle,
// and dispatches an optimistic status move through s.Bridge.CallOptimistic.
func (w *Workbench) DropIssueDrag(s *shell.Shell, targetStatus protocol.IssueStatus) {
	w.mu.Lock()
	drag := w.Drag
	w.Drag = BoardDragState{Phase: DragIdle}
	w.mu.Unlock()
	if drag.Phase == DragIdle || drag.IssueID == "" {
		if s != nil {
			s.Bump()
		}
		return
	}
	if drag.FromStatus != targetStatus {
		w.MoveIssueStatus(s, drag.IssueID, targetStatus)
		return
	}
	if s != nil {
		s.Bump()
	}
}

type boardCommentItem struct {
	Author string
	Text   string
	At     time.Time
}

type boardAttachmentItem struct {
	ID   string
	Name string
	Mime string
}

type boardExtraState struct {
	chromeRev         *myui.Signal[uint64]
	modalRev          *myui.Signal[uint64]
	modalMetaRev      *myui.Signal[uint64]
	createOpen        bool
	createTitle       *myui.Signal[string]
	createDesc        *myui.Signal[string]
	editIssueID       protocol.IssueId
	editTitle         *myui.Signal[string]
	editDesc          *myui.Signal[string]
	editPriority      protocol.Priority
	bodyPreviewMode   bool
	splitOpen         bool
	splitDraft        *myui.Signal[string]
	commentDraft      *myui.Signal[string]
	confirmDeleteID   protocol.IssueId
	statusNotice      string
	kb                BoardKeyboardState
	dragFSM           BoardDragFSMState
	pointerDragActive bool
	pointerDragID     protocol.IssueId
	hoverLane         protocol.IssueStatus
	hoverBeforeID     protocol.IssueId
	tasks             *kitcore.TaskGroup
	commentsLoaded    map[protocol.IssueId]bool
	commentsLoading   map[protocol.IssueId]bool
	localComments     map[protocol.IssueId][]boardCommentItem
	localAttachments  map[protocol.IssueId][]boardAttachmentItem
	timelineByIssue   map[protocol.IssueId]*protocol.IssueTimeline
	diffByIssue       map[protocol.IssueId]*protocol.Changes
	loadingMeta       map[protocol.IssueId]bool
	triageItems       []protocol.BacklogTriageSuggestion
	triageLoaded      bool
	triageLoading     bool
}

var (
	boardExtraMu sync.Mutex
	boardExtras  = make(map[*Workbench]*boardExtraState)
)

func getBoardExtra(w *Workbench) *boardExtraState {
	boardExtraMu.Lock()
	defer boardExtraMu.Unlock()
	if ex, ok := boardExtras[w]; ok {
		return ex
	}
	ex := &boardExtraState{
		chromeRev:        myui.NewSignal[uint64](1),
		modalRev:         myui.NewSignal[uint64](1),
		modalMetaRev:     myui.NewSignal[uint64](1),
		createTitle:      myui.NewSignal(""),
		createDesc:       myui.NewSignal(""),
		editTitle:        myui.NewSignal(""),
		editDesc:         myui.NewSignal(""),
		editPriority:     protocol.PriorityMedium,
		splitDraft:       myui.NewSignal(""),
		commentDraft:     myui.NewSignal(""),
		kb:               BoardKeyboardState{Overlay: InitialIssueOverlay()},
		dragFSM:          InitialBoardDragFSM(),
		tasks:            kitcore.NewTaskGroup(context.Background()),
		commentsLoaded:   make(map[protocol.IssueId]bool),
		commentsLoading:  make(map[protocol.IssueId]bool),
		localComments:    make(map[protocol.IssueId][]boardCommentItem),
		localAttachments: make(map[protocol.IssueId][]boardAttachmentItem),
		timelineByIssue:  make(map[protocol.IssueId]*protocol.IssueTimeline),
		diffByIssue:      make(map[protocol.IssueId]*protocol.Changes),
		loadingMeta:      make(map[protocol.IssueId]bool),
	}
	boardExtras[w] = ex
	return ex
}

func (ex *boardExtraState) bumpChrome(s *shell.Shell) {
	bumpSignal(ex.chromeRev)
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (ex *boardExtraState) bumpModal(s *shell.Shell) {
	bumpSignal(ex.modalRev)
	bumpSignal(ex.modalMetaRev)
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (ex *boardExtraState) bumpModalMeta(s *shell.Shell) {
	bumpSignal(ex.modalMetaRev)
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

// HandleBoardKeyInput processes keyboard navigation & action shortcuts (j/k, h/l, c, Space/Enter, e, s, 1..6, ?, Esc).
func (w *Workbench) HandleBoardKeyInput(s *shell.Shell, key string) BoardKeyResult {
	if s == nil || s.Bridge == nil {
		return BoardKeyResult{}
	}
	board := s.Bridge.Board()
	var issues []protocol.Issue
	if board != nil {
		issues = board.Issues
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if ex.kb.FocusedID == "" {
		w.mu.RLock()
		ex.kb.FocusedID = w.SelectedIssueID
		w.mu.RUnlock()
	}
	res := HandleBoardKey(&ex.kb, issues, key)
	if res.OpenCreate {
		ex.createOpen = true
	} else if ex.kb.Overlay.Kind == OverlayNone && strings.EqualFold(strings.TrimSpace(key), "escape") {
		ex.createOpen = false
		w.mu.Lock()
		if w.SelectedIssueID != "" {
			w.SelectedIssueID = ""
			res.Handled = true
		}
		w.mu.Unlock()
	}
	boardExtraMu.Unlock()

	if res.MovedIssueID != "" && res.MoveToStatus != "" {
		w.MoveIssueStatus(s, res.MovedIssueID, res.MoveToStatus)
	}
	if res.Handled {
		s.Bump()
	}
	return res
}

// ToggleIssueChecklistItem flips the idx-th markdown checkbox in the selected issue's description and persists via issue.update.
func (w *Workbench) ToggleIssueChecklistItem(s *shell.Shell, iss protocol.Issue, idx int) bool {
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	curBody := ex.editDesc.Get()
	if ex.editIssueID != iss.Id || curBody == "" {
		curBody = iss.Description
	}
	updated, ok := ToggleMarkdownChecklistLine(curBody, idx)
	if ok {
		ex.editIssueID = iss.Id
		ex.editDesc.Set(updated)
	}
	boardExtraMu.Unlock()
	if !ok {
		return false
	}
	_ = w.UpdateBoardIssue(s, iss.Id, iss.Title, updated, iss.Priority)
	return true
}

// DispatchIssueToAgent moves a backlog/todo issue into in_progress with an agent assignment hint.
func (w *Workbench) DispatchIssueToAgent(s *shell.Shell, iss protocol.Issue) {
	if s == nil || iss.Id == "" {
		return
	}
	w.MoveIssueStatus(s, iss.Id, protocol.IssueStatusInProgress)
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ex.statusNotice = locales.BoardDispatchedToCodingAgent()
	boardExtraMu.Unlock()
	s.Bump()
}

// AcceptReviewIssue approves an in_review issue via issue.review (pass=true) -> done.
func (w *Workbench) AcceptReviewIssue(s *shell.Shell, iss protocol.Issue) {
	if s == nil || iss.Id == "" {
		return
	}
	if s.Bridge != nil {
		_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueReview.Op(), protocol.IssueReviewInput{
			Id:   string(iss.Id),
			Pass: true,
		})
		if err != nil {
			w.MoveIssueStatus(s, iss.Id, protocol.IssueStatusDone)
		}
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ex.localComments[iss.Id] = append(ex.localComments[iss.Id], boardCommentItem{
		Author: locales.BoardAccepted(),
		Text:   locales.BoardAcceptedDeliveryAndMoved(),
		At:     time.Now(),
	})
	delete(ex.timelineByIssue, iss.Id)
	ex.statusNotice = locales.BoardIssueAccepted()
	boardExtraMu.Unlock()
	w.ensureBoardIssueDetailsLoaded(s, iss.Id)
	ex.bumpModalMeta(s)
}

// RequestChangesOnIssue returns an in_review issue to in_progress via issue.review (pass=false) and posts feedback.
func (w *Workbench) RequestChangesOnIssue(s *shell.Shell, iss protocol.Issue, reason string) {
	if s == nil || iss.Id == "" {
		return
	}
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		trimmed = locales.BoardPleaseAddressReviewFeedback()
	}
	if s.Bridge != nil {
		findings := []string{trimmed}
		_, _ = s.Bridge.Call(context.Background(), protocol.EndpointIssueReview.Op(), protocol.IssueReviewInput{
			Id:       string(iss.Id),
			Pass:     false,
			Findings: &findings,
		})
	}
	_ = w.CommentOnBoardIssue(s, iss.Id, trimmed)
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	delete(ex.timelineByIssue, iss.Id)
	boardExtraMu.Unlock()
	w.ensureBoardIssueDetailsLoaded(s, iss.Id)
	ex.bumpModalMeta(s)
}

func (w *Workbench) selectBoardIssue(s *shell.Shell, issID protocol.IssueId) {
	w.mu.Lock()
	w.SelectedIssueID = issID
	w.mu.Unlock()
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ex.splitOpen = false
	boardExtraMu.Unlock()
	if s != nil && s.Bridge != nil && issID != "" {
		if board := s.Bridge.Board(); board != nil {
			for _, cand := range board.Issues {
				if cand.Id == issID {
					boardExtraMu.Lock()
					if ex.editIssueID != cand.Id {
						ex.editIssueID = cand.Id
						ex.editTitle.Set(cand.Title)
						ex.editDesc.Set(cand.Description)
						ex.editPriority = cand.Priority
						ex.confirmDeleteID = ""
					}
					boardExtraMu.Unlock()
					break
				}
			}
		}
	}
	w.ensureBoardCommentsLoaded(s, issID)
	w.ensureBoardIssueDetailsLoaded(s, issID)
	ex.bumpModal(s)
}

// MoveIssueStatus dispatches an optimistic issue status transition via Bridge.CallOptimistic.
func (w *Workbench) MoveIssueStatus(s *shell.Shell, issueID protocol.IssueId, to protocol.IssueStatus) {
	if s == nil || s.Bridge == nil || issueID == "" {
		return
	}
	w.mu.Lock()
	w.NextLocalMsgSeq++
	seq := w.NextLocalMsgSeq
	w.mu.Unlock()

	reqKey := fmt.Sprintf("board:move:%s:%s:%d", issueID, to, seq)
	label := fmt.Sprintf("Move %s -> %s", issueID, to)
	_, _ = s.Bridge.CallOptimistic(
		context.Background(),
		protocol.SliceKindBoard,
		reqKey,
		label,
		protocol.EndpointIssueStatusUpdate.Op(),
		protocol.IssueStatusUpdateInput{
			Id:         string(issueID),
			Status:     to,
			RequestKey: &reqKey,
		},
	)
	s.Bump()
}

// CreateBoardIssue dispatches issue.create to the live server.
func (w *Workbench) CreateBoardIssue(s *shell.Shell, title, desc, repo string, prio protocol.Priority) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil
	}
	w.mu.Lock()
	w.NextLocalMsgSeq++
	seq := w.NextLocalMsgSeq
	w.mu.Unlock()
	reqKey := fmt.Sprintf("board:create:%d", seq)
	req := protocol.IssueRequest{
		Title:      title,
		Priority:   &prio,
		RequestKey: &reqKey,
	}
	if d := strings.TrimSpace(desc); d != "" {
		req.Description = &d
	}
	if r := strings.TrimSpace(repo); r != "" {
		req.Repo = &r
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueCreate.Op(), req)
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardCreateFailed() + err.Error()
	} else {
		ex.createOpen = false
		ex.createTitle.Set("")
		ex.createDesc.Set("")
		ex.statusNotice = locales.BoardIssueCreated()
	}
	boardExtraMu.Unlock()
	s.Bump()
	return err
}

// UpdateBoardIssue dispatches issue.update with edited title, description, and priority.
func (w *Workbench) UpdateBoardIssue(s *shell.Shell, id protocol.IssueId, title, desc string, prio protocol.Priority) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	t := strings.TrimSpace(title)
	d := strings.TrimSpace(desc)
	req := protocol.IssueUpdateInput{
		Id:       string(id),
		Priority: &prio,
	}
	if t != "" {
		req.Title = &t
	}
	if d != "" {
		req.Description = &d
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), req)
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
	} else {
		ex.statusNotice = locales.BoardIssueUpdated()
	}
	boardExtraMu.Unlock()
	s.Bump()
	return err
}

// DeleteBoardIssue dispatches issue.delete and clears drawer selection on success.
func (w *Workbench) DeleteBoardIssue(s *shell.Shell, id protocol.IssueId) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueDelete.Op(), protocol.IssueDeleteInput{Id: string(id)})
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ex.confirmDeleteID = ""
	if err != nil {
		ex.statusNotice = locales.BoardDeleteFailed() + err.Error()
	} else {
		ex.statusNotice = locales.BoardIssueDeleted()
	}
	boardExtraMu.Unlock()
	if err == nil {
		w.mu.Lock()
		if w.SelectedIssueID == id {
			w.SelectedIssueID = ""
		}
		w.mu.Unlock()
	}
	s.Bump()
	return err
}

// CommentOnBoardIssue dispatches issue.comment.create for the selected issue.
func (w *Workbench) CommentOnBoardIssue(s *shell.Shell, id protocol.IssueId, text string) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	w.mu.Lock()
	w.NextLocalMsgSeq++
	seq := w.NextLocalMsgSeq
	w.mu.Unlock()
	sendKey := fmt.Sprintf("board:comment:%s:%d", id, seq)
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{
		Id:      string(id),
		Text:    text,
		SendKey: &sendKey,
	})
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardCommentFailed() + err.Error()
	} else {
		ex.commentDraft.Set("")
		ex.localComments[id] = append(ex.localComments[id], boardCommentItem{
			Author: locales.CommonYou(),
			Text:   text,
			At:     time.Now(),
		})
		ex.statusNotice = locales.BoardCommentPosted()
	}
	boardExtraMu.Unlock()
	s.Bump()
	return err
}

// RefineBoardIssue dispatches issue.refine to request AI refinement on an issue.
func (w *Workbench) RefineBoardIssue(s *shell.Shell, id protocol.IssueId, hint string) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	req := protocol.IssueRefineInput{Id: string(id)}
	if h := strings.TrimSpace(hint); h != "" {
		req.Text = &h
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueRefine.Op(), req)
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardRefineFailed() + err.Error()
	} else {
		ex.statusNotice = locales.BoardIssueRefined()
	}
	boardExtraMu.Unlock()
	s.Bump()
	return err
}

// AttachIssueFile uploads an attachment via attachment.create and appends it to the issue via issue.update.
func (w *Workbench) AttachIssueFile(s *shell.Shell, id protocol.IssueId, name, mimeType string, data []byte) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointAttachmentCreate.Op(), protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(data),
	})
	ex := getBoardExtra(w)
	if err != nil {
		boardExtraMu.Lock()
		ex.statusNotice = locales.BoardUploadFailed() + err.Error()
		boardExtraMu.Unlock()
		s.Bump()
		return err
	}
	var uploaded struct {
		Id string `json:"id"`
	}
	if len(raw.Payload) > 0 {
		_ = json.Unmarshal(raw.Payload, &uploaded)
	}
	if uploaded.Id != "" {
		var existing []string
		if board := s.Bridge.Board(); board != nil {
			for _, iss := range board.Issues {
				if iss.Id == id {
					for _, att := range iss.Attachments {
						existing = append(existing, att.Id)
					}
					break
				}
			}
		}
		atts := append(existing, uploaded.Id)
		_, _ = s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
			Id:          string(id),
			Attachments: &atts,
		})
	}
	boardExtraMu.Lock()
	ex.localAttachments[id] = append(ex.localAttachments[id], boardAttachmentItem{
		ID:   uploaded.Id,
		Name: name,
		Mime: mimeType,
	})
	ex.statusNotice = locales.BoardAttachmentUploaded()
	boardExtraMu.Unlock()
	s.Bump()
	return nil
}

func (w *Workbench) triggerNewIssue(s *shell.Shell) {
	if s == nil {
		return
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ex.createOpen = !ex.createOpen
	boardExtraMu.Unlock()
	if s.Toasts != nil {
		s.Toasts.Push(time.Now(), locales.BoardNewIssue(), locales.BoardNewIssueComposerReady(), components.TagToneInfo, 2500*time.Millisecond)
	}
	ex.bumpChrome(s)
}

// SplitBoardIssue parses newline-separated task titles and dispatches issue.split to create child sub-issues.
func (w *Workbench) SplitBoardIssue(s *shell.Shell, parentID protocol.IssueId, rawTasks string) error {
	if s == nil || s.Bridge == nil || parentID == "" {
		return nil
	}
	var tasks []protocol.IssueChildDraft
	for i, line := range strings.Split(rawTasks, "\n") {
		clean := strings.TrimSpace(line)
		clean = strings.TrimPrefix(clean, "- [ ] ")
		clean = strings.TrimPrefix(clean, "- [x] ")
		clean = strings.TrimPrefix(clean, "- ")
		clean = strings.TrimPrefix(clean, "* ")
		clean = strings.TrimSpace(clean)
		if clean == "" {
			continue
		}
		title := clean
		tasks = append(tasks, protocol.IssueChildDraft{
			Id:    fmt.Sprintf("sub-%d-%d", time.Now().UnixMilli(), i+1),
			Title: &title,
			Brief: clean,
		})
	}
	if len(tasks) == 0 {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueSplit.Op(), protocol.IssueSplitInput{
		Id:    string(parentID),
		Tasks: tasks,
	})
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
	} else {
		ex.splitDraft.Set("")
		ex.splitOpen = false
		ex.statusNotice = locales.BoardSplitCreatedNotice()
		delete(ex.timelineByIssue, parentID)
	}
	boardExtraMu.Unlock()
	ex.bumpModal(s)
	return err
}

func isSyntheticBodyNoteID(issID protocol.IssueId, bodyNoteID protocol.NoteId) bool {
	s := string(bodyNoteID)
	return s == "" || s == "issue-"+string(issID) || s == "note_iss_"+string(issID)
}

// OpenOrCreateIssueBodyNote opens the issue's linked BodyNote doc or creates and links a new Doc note.
func (w *Workbench) OpenOrCreateIssueBodyNote(s *shell.Shell, iss protocol.Issue) error {
	if s == nil || iss.Id == "" {
		return nil
	}
	ex := getBoardExtra(w)
	targetID := string(iss.BodyNoteId)
	if isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
		if s.Bridge == nil {
			return nil
		}
		docType := protocol.NoteTypeDoc
		issStr := string(iss.Id)
		req := protocol.NoteRequest{
			Title:    iss.Title,
			NoteType: docType,
			Issue:    &issStr,
		}
		if d := strings.TrimSpace(iss.Description); d != "" {
			req.Markdown = &d
		}
		raw, err := s.Bridge.Call(context.Background(), protocol.EndpointNoteCreate.Op(), req)
		if err != nil {
			boardExtraMu.Lock()
			ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
			boardExtraMu.Unlock()
			ex.bumpModalMeta(s)
			return err
		}
		var created protocol.Note
		if len(raw.Payload) > 0 && json.Unmarshal(raw.Payload, &created) == nil && created.ID != "" {
			targetID = string(created.ID)
		}
	}
	if targetID != "" {
		w.mu.Lock()
		w.SelectedIssueID = ""
		w.mu.Unlock()
		ex.bumpModal(s)
		s.Navigate("/notes/" + targetID)
	}
	return nil
}

func (w *Workbench) fetchIssueMeta(s *shell.Shell, issueID protocol.IssueId) (*protocol.IssueTimeline, *protocol.Changes) {
	var tlPtr *protocol.IssueTimeline
	if raw, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueTimelineGet.Op(), protocol.IssueTimelineGetInput{Id: string(issueID)}); err == nil && len(raw.Payload) > 0 {
		var tl protocol.IssueTimeline
		if json.Unmarshal(raw.Payload, &tl) == nil {
			tlPtr = &tl
		}
	}
	var chPtr *protocol.Changes
	if raw, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueDiffGet.Op(), protocol.IssueDiffGetInput{Id: string(issueID)}); err == nil && len(raw.Payload) > 0 {
		var ch protocol.Changes
		if json.Unmarshal(raw.Payload, &ch) == nil {
			chPtr = &ch
		}
	}
	return tlPtr, chPtr
}

func (w *Workbench) ensureBoardIssueDetailsLoaded(s *shell.Shell, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" || !platform.IsAppRunning() {
		return
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if ex.loadingMeta[issueID] {
		boardExtraMu.Unlock()
		return
	}
	_, hasTL := ex.timelineByIssue[issueID]
	_, hasDiff := ex.diffByIssue[issueID]
	if hasTL && hasDiff {
		boardExtraMu.Unlock()
		return
	}
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	ex.loadingMeta[issueID] = true
	tg := ex.tasks
	boardExtraMu.Unlock()

	tg.Go("board-issue-meta-"+string(issueID), func(_ context.Context) {
		tl, ch := w.fetchIssueMeta(s, issueID)
		boardExtraMu.Lock()
		delete(ex.loadingMeta, issueID)
		if tl != nil {
			ex.timelineByIssue[issueID] = tl
		}
		if ch != nil {
			ex.diffByIssue[issueID] = ch
		}
		boardExtraMu.Unlock()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { ex.bumpModalMeta(s) })
		} else {
			s.WakeFromBackground()
		}
	})
}

// LoadIssueDetails synchronously refreshes issue timeline and diff metadata for an issue.
func (w *Workbench) LoadIssueDetails(s *shell.Shell, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" {
		return
	}
	ex := getBoardExtra(w)
	tl, ch := w.fetchIssueMeta(s, issueID)
	boardExtraMu.Lock()
	if tl != nil {
		ex.timelineByIssue[issueID] = tl
	}
	if ch != nil {
		ex.diffByIssue[issueID] = ch
	}
	boardExtraMu.Unlock()
	ex.bumpModalMeta(s)
}

// LoadBoardTriage refreshes pending backlog triage suggestions via issue.triage.list.
func (w *Workbench) LoadBoardTriage(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	ex := getBoardExtra(w)
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueTriageList.Op(), struct{}{})
	if err == nil && len(raw.Payload) > 0 {
		var items []protocol.BacklogTriageSuggestion
		if json.Unmarshal(raw.Payload, &items) == nil {
			boardExtraMu.Lock()
			ex.triageItems = items
			ex.triageLoaded = true
			boardExtraMu.Unlock()
			ex.bumpChrome(s)
		}
	}
}

func (w *Workbench) scheduleBoardTriageLoad(s *shell.Shell) {
	if s == nil || s.Bridge == nil || !platform.IsAppRunning() {
		return
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if ex.triageLoaded || ex.triageLoading {
		boardExtraMu.Unlock()
		return
	}
	ex.triageLoading = true
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := ex.tasks
	boardExtraMu.Unlock()

	tg.Go("board-triage-list", func(_ context.Context) {
		raw, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueTriageList.Op(), struct{}{})
		boardExtraMu.Lock()
		ex.triageLoading = false
		ex.triageLoaded = true
		if err == nil && len(raw.Payload) > 0 {
			var items []protocol.BacklogTriageSuggestion
			if json.Unmarshal(raw.Payload, &items) == nil {
				ex.triageItems = items
			}
		}
		boardExtraMu.Unlock()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { ex.bumpChrome(s) })
		} else {
			s.WakeFromBackground()
		}
	})
}

// ConfirmBoardTriage applies a backlog triage suggestion via issue.triage.confirm.
func (w *Workbench) ConfirmBoardTriage(s *shell.Shell, id string) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueTriageConfirm.Op(), protocol.BacklogTriageConfirmInput{Id: id})
	if err == nil {
		ex := getBoardExtra(w)
		boardExtraMu.Lock()
		ex.triageItems = filterOutTriage(ex.triageItems, id)
		boardExtraMu.Unlock()
		ex.bumpChrome(s)
	}
}

// DismissBoardTriage dismisses a backlog triage suggestion via issue.triage.dismiss.
func (w *Workbench) DismissBoardTriage(s *shell.Shell, id string) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueTriageDismiss.Op(), protocol.BacklogTriageDismissInput{Id: id})
	if err == nil {
		ex := getBoardExtra(w)
		boardExtraMu.Lock()
		ex.triageItems = filterOutTriage(ex.triageItems, id)
		boardExtraMu.Unlock()
		ex.bumpChrome(s)
	}
}

func filterOutTriage(items []protocol.BacklogTriageSuggestion, id string) []protocol.BacklogTriageSuggestion {
	out := make([]protocol.BacklogTriageSuggestion, 0, len(items))
	for _, it := range items {
		if it.Id != id {
			out = append(out, it)
		}
	}
	return out
}

func (w *Workbench) renderBoardView(s *shell.Shell) {
	p := s.Env.Palette
	ex := getBoardExtra(w)
	w.scheduleBoardTriageLoad(s)

	createBarMemo := myui.NewMemo(func() bool {
		trackSeqSig(s.BoardSeq)
		trackShellRev(s)
		_ = ex.chromeRev.Get()
		boardExtraMu.Lock()
		v := ex.createOpen
		boardExtraMu.Unlock()
		return v
	})
	modalShellMemo := myui.NewMemo(func() string {
		trackSeqSig(s.BoardSeq)
		trackShellRev(s)
		_ = ex.modalRev.Get()
		w.mu.RLock()
		sel := w.SelectedIssueID
		dragPhase := w.Drag.Phase
		w.mu.RUnlock()
		if sel == "" || dragPhase != DragIdle {
			return ""
		}
		return string(sel)
	})
	overlayMemo := myui.NewMemo(func() string {
		trackSeqSig(s.BoardSeq)
		trackShellRev(s)
		_ = ex.chromeRev.Get()
		w.mu.RLock()
		repoFilter := w.BoardRepoFilter
		selID := w.SelectedIssueID
		w.mu.RUnlock()
		boardExtraMu.Lock()
		overlay := EffectiveIssueOverlay(ex.kb.Overlay, s.SubRoute, repoFilter, selID)
		helpOpen := ex.kb.HelpOpen
		boardExtraMu.Unlock()
		peekID := ""
		if overlay.Kind == OverlayPeeking && selID == "" {
			peekID = string(overlay.IssueID)
		}
		return fmt.Sprintf("%s|%v", peekID, helpOpen)
	})

	myui.Column().
		Label("board-view").
		Focusable().
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		OnKey(func(ev myui.KeyEvent) bool {
			if c := myui.Current(); c != nil && c.FocusTakesText() {
				return false
			}
			key := mapBoardKeyEvent(ev)
			if key == "" {
				return false
			}
			res := w.HandleBoardKeyInput(s, key)
			return res.Handled
		}).
		Children(func() {
			// Single clean 44px Papertrails toolbar: SearchField stays mounted permanently across ticks.
			components.Toolbar(p, func() {
				myui.Box().Style(style.Width(216), style.NoShrink(true)).Children(func() {
					components.SearchField(w.BoardFilter, locales.BoardFilterIssues(), p)
				})

				myui.Dynamic(func() {
					trackSeqSig(s.BoardSeq)
		trackShellRev(s)
					_ = ex.chromeRev.Get()
					w.mu.RLock()
					scope := w.BoardScope
					repoFilter := w.BoardRepoFilter
					filterOpen := w.BoardFilterOpen
					w.mu.RUnlock()
					if scope == "" {
						scope = "all"
					}
					activeFilterCount := 0
					if scope != "all" {
						activeFilterCount++
					}
					if repoFilter != "" {
						activeFilterCount++
					}

					filterBg := p.Page
					filterIconCol := p.Muted
					if filterOpen || activeFilterCount > 0 {
						filterBg = p.Selected
						filterIconCol = p.Accent
					}
					myui.ButtonBase().
						Label("Filter").
						Style(
							style.Direction(style.Horizontal),
							style.Height(28),
							style.PaddingX(10),
							style.Gap(6),
							style.NoShrink(true),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(components.DefaultRadii.MD),
							style.Background(filterBg),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							w.mu.Lock()
							w.BoardFilterOpen = !w.BoardFilterOpen
							w.mu.Unlock()
							ex.bumpChrome(s)
						}).
						Children(func() {
							components.Icon("filter", 14, filterIconCol)
							myui.Text(locales.BoardFilter()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(400),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
							if activeFilterCount > 0 {
								countPill(activeFilterCount, p)
							}
						})
				})
			}, func() {
				myui.Dynamic(func() {
					trackSeqSig(s.BoardSeq)
		trackShellRev(s)
					_ = ex.chromeRev.Get()
					w.mu.RLock()
					mode := w.BoardMode
					hideClosed := w.BoardHideClosed
					w.mu.RUnlock()
					if mode == "" {
						mode = "kanban"
					}
					segmentedTabs([]labeledSegment{
						{ID: "kanban", Display: locales.CommonBoard(), TestLabel: "Kanban"},
						{ID: "list", Display: locales.CommonList(), TestLabel: "List"},
						{ID: "schedule", Display: locales.BoardSchedule(), TestLabel: "Schedule"},
						{ID: "calendar", Display: locales.CommonCalendar(), TestLabel: "Calendar"},
					}, mode, false, func(next string) {
						w.mu.Lock()
						w.BoardMode = next
						w.mu.Unlock()
						ex.bumpChrome(s)
					}, p)

					dispBg := p.Page
					if hideClosed {
						dispBg = p.Selected
					}
					myui.ButtonBase().
						Label("Display").
						Style(
							style.Direction(style.Horizontal),
							style.Height(28),
							style.PaddingX(10),
							style.Gap(6),
							style.NoShrink(true),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(components.DefaultRadii.MD),
							style.Background(dispBg),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							w.mu.Lock()
							w.BoardHideClosed = !w.BoardHideClosed
							w.mu.Unlock()
							ex.bumpChrome(s)
						}).
						Children(func() {
							components.Icon("settings", 14, p.Muted)
							myui.Text(locales.BoardDisplay()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(400),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
						})

					components.IconButton("refresh", locales.BoardRefreshBoard(), false, p).OnClick(func() {
						w.LoadBoardTriage(s)
						ex.bumpChrome(s)
					})
					components.IconButton("sidebarRight", locales.BoardToggleSplitPane(), s.SplitPaneOpen, p).OnClick(func() {
						s.SplitPaneOpen = !s.SplitPaneOpen
						ex.bumpChrome(s)
					})

					components.ActionButtonWithIcon("add", locales.BoardNewIssue(), components.ButtonPrimary, p).OnClick(func() {
						w.triggerNewIssue(s)
					})
				})
			})

			myui.Dynamic(func() {
				trackSeqSig(s.BoardSeq)
		trackShellRev(s)
				_ = ex.chromeRev.Get()
				w.mu.RLock()
				filterOpen := w.BoardFilterOpen
				scope := w.BoardScope
				repoFilter := w.BoardRepoFilter
				w.mu.RUnlock()
				if !filterOpen {
					return
				}
				if scope == "" {
					scope = "all"
				}
				board := s.Bridge.Board()
				if board == nil {
					board = &protocol.BoardSlice{}
				}
				w.renderBoardFilterBar(s, p, board, scope, repoFilter)
			})

			myui.Dynamic(func() {
				if !createBarMemo.Get() {
					return
				}
				w.mu.RLock()
				repoFilter := w.BoardRepoFilter
				w.mu.RUnlock()
				w.renderBoardCreateBar(s, p, repoFilter)
			})

			myui.Dynamic(func() {
				trackSeqSig(s.BoardSeq)
		trackShellRev(s)
				_ = ex.chromeRev.Get()
				board := s.Bridge.Board()
				if board == nil {
					board = &protocol.BoardSlice{}
				}
				w.mu.RLock()
				mode := w.BoardMode
				scope := w.BoardScope
				repoFilter := w.BoardRepoFilter
				hideClosed := w.BoardHideClosed
				selectedID := w.SelectedIssueID
				drag := w.Drag
				w.mu.RUnlock()
				if mode == "" {
					mode = "kanban"
				}
				if scope == "" {
					scope = "all"
				}
				query := strings.TrimSpace(strings.ToLower(w.BoardFilter.Get()))
				filtered := filterBoardIssuesScoped(board.Issues, query, scope, repoFilter)
				issueByID := make(map[protocol.IssueId]protocol.Issue, len(board.Issues))
				for _, iss := range board.Issues {
					issueByID[iss.Id] = iss
				}

				boardExtraMu.Lock()
				triageItems := append([]protocol.BacklogTriageSuggestion(nil), ex.triageItems...)
				boardExtraMu.Unlock()
				if len(triageItems) > 0 {
					w.renderBoardTriageBanner(s, p, triageItems)
				}

				if drag.Phase != DragIdle {
					w.renderBoardDragBanner(s, p, drag)
				}

				myui.Row().
					Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).
					Children(func() {
						switch mode {
						case "list":
							w.renderBoardList(s, p, board, filtered, issueByID, selectedID)
						case "schedule":
							w.renderBoardSchedule(s, p, board, filtered, selectedID)
						case "calendar":
							w.renderBoardCalendar(s, p, board, filtered, selectedID)
						default:
							w.renderBoardKanban(s, p, board, filtered, issueByID, selectedID, drag, hideClosed)
						}
					})
			})

			// Centered Issue Detail Modal overlay (keyed on modalShellMemo so typing never unmounts inputs).
			myui.Dynamic(func() {
				selID := protocol.IssueId(modalShellMemo.Get())
				if selID == "" {
					return
				}
				board := s.Bridge.Board()
				if board == nil {
					return
				}
				if findIssueByID(board.Issues, selID) != nil {
					w.renderIssueDetailModal(s, p, selID)
				}
			})

			// Quick-Peek modal (Space/Enter) & Keyboard Shortcuts help (?)
			myui.Dynamic(func() {
				_ = overlayMemo.Get()
				w.mu.RLock()
				repoFilter := w.BoardRepoFilter
				selID := w.SelectedIssueID
				w.mu.RUnlock()
				boardExtraMu.Lock()
				overlay := EffectiveIssueOverlay(ex.kb.Overlay, s.SubRoute, repoFilter, selID)
				helpOpen := ex.kb.HelpOpen
				boardExtraMu.Unlock()
				if overlay.Kind == OverlayPeeking && selID == "" {
					if board := s.Bridge.Board(); board != nil {
						if peekIss := findIssueByID(board.Issues, overlay.IssueID); peekIss != nil {
							w.renderIssuePeekModal(s, p, peekIss)
						}
					}
				}
				if helpOpen {
					w.renderBoardShortcutsModal(s, p)
				}
			})
		})
}

func (w *Workbench) renderBoardTriageBanner(s *shell.Shell, p components.Palette, items []protocol.BacklogTriageSuggestion) {
	myui.Column().
		Label("board-triage-banner").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.Padding(8, 16, 8, 16),
			style.Gap(6),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Textf("%s (%d)", locales.BoardTriageSuggestions(), len(items)).Style(
				style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Accent))
			for _, item := range items {
				it := item
				myui.Row().
					Label("board-triage-item-"+it.Id).
					Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
					Children(func() {
						myui.Textf("#%d %s — %s", it.IssueNumber, it.IssueTitle, it.Summary).Style(
							style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0))
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.ActionButton(locales.BoardConfirmTriage(), components.ButtonPrimary, p).
								Label("board-triage-confirm-" + it.Id).
								OnClick(func() {
									w.ConfirmBoardTriage(s, it.Id)
								})
							components.ActionButton(locales.BoardDismissTriage(), components.ButtonGhost, p).
								Label("board-triage-dismiss-" + it.Id).
								OnClick(func() {
									w.DismissBoardTriage(s, it.Id)
								})
						})
					})
			}
		})
}

func (w *Workbench) renderBoardFilterBar(s *shell.Shell, p components.Palette, board *protocol.BoardSlice, scope, repoFilter string) {
	repos := collectBoardRepos(board.Issues)
	myui.Row().
		Label("board-filter-bar").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.PaddingY(7),
			style.Gap(10),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			segmentedTabs([]labeledSegment{
				{ID: "all", Display: locales.CommonAll(), TestLabel: "Scope All"},
				{ID: "active", Display: locales.BoardActive(), TestLabel: "Scope Active"},
				{ID: "backlog", Display: locales.BoardBacklog(), TestLabel: "Scope Backlog"},
				{ID: "closed", Display: locales.BoardClosed(), TestLabel: "Scope Closed"},
			}, scope, false, func(next string) {
				w.mu.Lock()
				w.BoardScope = next
				w.mu.Unlock()
				s.Bump()
			}, p)

			if len(repos) > 0 {
				myui.Box().Style(style.Width(1), style.Height(16), style.Background(p.Line))
				for _, rp := range repos {
					repoName := rp
					active := repoFilter == repoName
					bg := p.Elevated
					fg := p.Muted
					border := p.ShellBorder
					if active {
						bg = p.OkSoft
						fg = p.OkInk
						border = p.Accent.Alpha(0.4)
					}
					myui.ButtonBase().Label("repo-filter-"+repoName).Style(
						style.Height(24),
						style.PaddingX(8),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.SM),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(border),
						style.Cursor(style.CursorPointer),
					).OnClick(func() {
						w.mu.Lock()
						if w.BoardRepoFilter == repoName {
							w.BoardRepoFilter = ""
						} else {
							w.BoardRepoFilter = repoName
						}
						w.mu.Unlock()
						s.Bump()
					}).Children(func() {
						myui.Text(repoName).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(fg),
							style.NoWrap(true),
						)
					})
				}
			}
		})
}

func (w *Workbench) renderBoardDragBanner(s *shell.Shell, p components.Palette, drag BoardDragState) {
	phaseText := locales.BoardDragging()
	if drag.Phase == DragDropTarget {
		phaseText = fmt.Sprintf("%s: %s", locales.BoardDropTarget(), issueStatusLabel(s, drag.HoverStatus))
	}
	myui.Row().
		Label("board-drag-banner").
		Style(
			style.PaddingX(16),
			style.PaddingY(7),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.WarnSoft),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Wheat.Alpha(0.45)),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("moveUp", 14, p.WarnInk)
				myui.Textf("%s · %s (%s)", phaseText, drag.IssueID, issueStatusLabel(s, drag.FromStatus)).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.WarnInk),
				)
			})
			components.ActionButton(locales.BoardCancelDrag(), components.ButtonSecondary, p).OnClick(func() {
				w.CancelIssueDrag(s)
			})
		})
}

const (
	boardPadX    float32 = 12
	boardLaneGap float32 = 10
	boardLaneMin float32 = 288
	boardLaneMax float32 = 340
)

// boardLaneWidth mirrors legacy dragFsm.ts:boardLaneWidth so all 6 lanes keep a fixed,
// consistent width without shrinking or jumping during drag, hover, or display toggles.
func boardLaneWidth(availableWidth float32, laneCount int) float32 {
	if availableWidth <= 0 {
		return boardLaneMin
	}
	if laneCount <= 1 {
		w := float32(math.Floor(float64(availableWidth)))
		return min(boardLaneMax, max(boardLaneMin, w))
	}
	gaps := float32(laneCount-1) * boardLaneGap
	if availableWidth >= float32(laneCount)*boardLaneMin+gaps {
		w := float32(math.Floor(float64((availableWidth - gaps) / float32(laneCount))))
		return min(boardLaneMax, w)
	}
	for cols := laneCount - 1; cols >= 2; cols-- {
		cand := float32(math.Floor(float64((availableWidth - float32(cols-1)*boardLaneGap) / float32(cols))))
		if cand >= boardLaneMin {
			return min(boardLaneMax, cand)
		}
	}
	return boardLaneMin
}

func renderBoardDropGhost(s *shell.Shell, p components.Palette, col boardStatusColumn, dragged protocol.Issue) {
	myui.Column().
		Label("drop-placeholder-"+string(col.Status)).
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(76),
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.Leaf.Alpha(0.08)),
			style.Padding(10, 12, 10, 12),
			style.Justify(style.SpaceBetween),
			style.Gap(6),
			style.Overflow(style.Clip),
		).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			inner := myui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(0, r.W-1.5), H: max(0, r.H-1.5)}
			pt.StrokeDashed(inner, p.Leaf, 5, 1.2)
		}).
		Children(func() {
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Gap(8),
				style.Opacity(0.75),
			).Children(func() {
				myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
					statusMark(col.Status, 12, p)
					if dragged.Number > 0 {
						myui.Textf("#%d", dragged.Number).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
					}
				})
				myui.Text(boardColumnTitle(s, col)).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.FontWeight(500),
					style.TextColor(p.OkInk),
					style.NoWrap(true),
				)
			})
			myui.Text(dragged.Title).Style(
				style.Width(style.Percent(100)),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(500),
				style.LineHeight(1.46),
				style.TextColor(p.Muted),
				style.MaxLines(2),
			)
		})
}

func (w *Workbench) renderBoardKanban(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	issueByID map[protocol.IssueId]protocol.Issue,
	selectedID protocol.IssueId,
	drag BoardDragState,
	hideClosed bool,
) {
	grouped := make(map[protocol.IssueStatus][]protocol.Issue, len(boardColumns))
	for _, iss := range issues {
		col := normalizeBoardStatus(iss.Status)
		grouped[col] = append(grouped[col], iss)
	}

	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	pointerDragActive := ex.pointerDragActive
	pointerDragID := ex.pointerDragID
	hoverLane := ex.hoverLane
	hoverBeforeID := ex.hoverBeforeID
	boardExtraMu.Unlock()

	var draggedIss protocol.Issue
	hasDragged := false
	if pointerDragActive && pointerDragID != "" {
		draggedIss, hasDragged = issueByID[pointerDragID]
	} else if drag.Phase != DragIdle && drag.IssueID != "" {
		draggedIss, hasDragged = issueByID[drag.IssueID]
	}

	// Default shows all 6 statuses (backlog, todo, in_progress, in_review, done, canceled).
	// Never dynamically add/remove lanes during drag so card/lane widths stay rock-solid.
	visibleCols := boardColumns
	if hideClosed {
		visibleCols = boardColumns[:4]
	}

	// Primary empty lane gets the full Papertrails lined EmptyCard illustration (Todo first).
	var primaryEmpty protocol.IssueStatus
	if len(grouped[protocol.IssueStatusTodo]) == 0 {
		primaryEmpty = protocol.IssueStatusTodo
	} else {
		for _, col := range visibleCols {
			if len(grouped[col.Status]) == 0 {
				primaryEmpty = col.Status
				break
			}
		}
	}

	myui.Box().
		Label("board-kanban").
		Style(
			style.Grow(1),
			style.Height(style.Percent(100)),
			style.MinWidth(0),
			style.Overflow(style.ScrollX),
			style.Padding(16, boardPadX, 16, boardPadX),
		).
		Children(func() {
			myui.Dynamic(func() {
				availW := float32(960)
				if c := myui.Current(); c != nil {
					if sz := c.Size().Get(); sz.Width > 0 {
						railW := float32(76)
						if sz.Width < 640 {
							railW = 68
						}
						availW = max(240, sz.Width-railW-boardPadX*2)
					}
				}
				laneWidth := boardLaneWidth(availW, len(boardColumns))
				myui.Row().
					Style(
						style.Height(style.Percent(100)),
						style.Gap(boardLaneGap),
						style.Align(style.Stretch),
					).
					Children(func() {
						for _, col := range visibleCols {
							colStatus := col.Status
							colIssues := grouped[colStatus]
							isDropHover := (drag.Phase == DragDropTarget && drag.HoverStatus == colStatus) ||
								(pointerDragActive && hoverLane == colStatus)
							colBg := p.Side
							colBorder := style.Transparent
							if isDropHover {
								colBg = p.Leaf.Alpha(0.14)
								colBorder = p.Leaf
							}
							colAttrs := []style.Attr{
								style.Width(laneWidth),
								style.MinWidth(laneWidth),
								style.MaxWidth(laneWidth),
								style.NoShrink(true),
								style.Height(style.Percent(100)),
								style.Radius(components.DefaultRadii.XL),
								style.Background(colBg),
								style.BorderWidth(1),
								style.BorderColor(colBorder),
								style.Padding(10),
								style.Gap(6),
							}

							showLaneEndGhost := hasDragged &&
								((pointerDragActive && hoverLane == colStatus && hoverBeforeID == "") ||
									(drag.Phase == DragDropTarget && drag.HoverStatus == colStatus))

							myui.Column().
								Label("board-col-" + string(colStatus)).
								Style(colAttrs...).
								OnDragOver(func(_ boardCardDrag, over bool) {
									w.setBoardPointerHoverLane(s, colStatus, over)
								}).
								OnDrop(func(d boardCardDrag, _ myui.Point) {
									w.clearBoardPointerDrag(s)
									w.MoveOrPlaceIssue(s, d.ID, d.From, colStatus, "")
								}).
								Children(func() {
									// Column header: status ring + title + muted count pill (TSX LaneHeader: h-[22px] gap-1.5 px-1)
									myui.Row().Style(
										style.Height(22),
										style.PaddingX(4),
										style.Align(style.Center),
										style.Justify(style.SpaceBetween),
										style.Gap(6),
									).Children(func() {
										myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
											statusMark(colStatus, 14, p)
											myui.Text(boardColumnTitle(s, col)).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.FontWeight(500),
												style.TextColor(p.Ink),
												style.NoWrap(true),
											)
											countPill(len(colIssues), p)
										})
										if drag.Phase != DragIdle && drag.FromStatus != colStatus {
											myui.Row().Style(style.Gap(4)).Children(func() {
												components.ActionButton("Hover "+col.EnLabel, components.ButtonGhost, p).OnClick(func() {
													w.HoverIssueDrag(s, colStatus)
												})
												components.ActionButton("Drop "+col.EnLabel, components.ButtonPrimary, p).OnClick(func() {
													w.HoverIssueDrag(s, colStatus)
													w.DropIssueDrag(s, colStatus)
												})
											})
										}
									})

									components.ScrollContainer(p, func() {
										myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
											if len(colIssues) == 0 && !showLaneEndGhost {
												if colStatus == primaryEmpty {
													components.EmptyCard(
														locales.BoardLaneEmpty(boardColumnTitle(s, col)),
														locales.BoardPickARepoAnd(),
														locales.BoardNewIssue(),
														"C",
														func() { w.triggerNewIssue(s) },
														p,
													)
												} else {
													myui.Row().Style(style.Width(style.Percent(100)), style.PaddingY(32), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
														myui.Box().Style(style.Width(32), style.Height(1), style.Radius(components.DefaultRadii.Full), style.Background(p.Line))
													})
												}
											}
											renderedBeforeGhost := false
											laneWin := widgets.ComputeViewportWindow(len(colIssues), 0, 720, 108, 4, false)
											widgets.RenderViewportSpacer(laneWin.TopSpacerPx)
											for i := laneWin.Start; i < laneWin.End; i++ {
												iss := colIssues[i]
												if hasDragged && pointerDragActive && hoverLane == colStatus && hoverBeforeID == iss.Id && pointerDragID != iss.Id {
													renderBoardDropGhost(s, p, col, draggedIss)
													renderedBeforeGhost = true
												}
												// Collapse source card while pointer-dragging; mygo's dragger.keep keeps its floating copy under the pointer.
												if pointerDragActive && pointerDragID == iss.Id {
													continue
												}
												w.renderBoardIssueCard(
													s, p, board, iss, issueByID,
													iss.Id == selectedID,
													drag.Phase != DragIdle && drag.IssueID == iss.Id,
												)
											}
											widgets.RenderViewportSpacer(laneWin.BottomSpacerPx)
											if showLaneEndGhost && !renderedBeforeGhost {
												renderBoardDropGhost(s, p, col, draggedIss)
											}
										})
									})
								})
						}
					})
			})
		})
}

func (w *Workbench) renderBoardIssueCard(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	iss protocol.Issue,
	issueByID map[protocol.IssueId]protocol.Issue,
	selected bool,
	isDragging bool,
) {
	cardBg := p.Elevated
	border := p.Line
	if selected {
		cardBg = p.Selected
		border = p.Accent
	} else if isDragging {
		border = p.Wheat
	}

	issID := iss.Id
	attrs := []style.Attr{
		style.Direction(style.Vertical),
		style.Align(style.Start),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Overflow(style.Clip),
		style.Radius(components.DefaultRadii.LG),
		style.Background(cardBg),
		style.BorderWidth(1),
		style.BorderColor(border),
		style.Padding(10, 12, 10, 12),
		style.Gap(6),
		style.Cursor(style.CursorPointer),
		style.Hover(style.BorderColor(p.LineStrong), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise})),
	}

	dateLabel := issueCompactDate(iss, board)
	hasProgress := iss.Acceptance != nil && iss.Acceptance.Total > 0
	liveLabel, liveBg, liveBorder, liveFg := issueLiveStatusChip(s, iss, p)
	hasMetaRow := liveLabel != "" || hasProgress || dateLabel != ""

	var parentNum string
	if iss.Parent != nil && *iss.Parent != "" {
		if parentIss, ok := issueByID[*iss.Parent]; ok && parentIss.Number > 0 {
			parentNum = fmt.Sprintf("#%d", parentIss.Number)
		} else {
			parentNum = *iss.Parent
		}
	}
	var blockerNum string
	if len(iss.BlockedBy) > 0 {
		bid := iss.BlockedBy[0]
		if bIss, ok := issueByID[bid]; ok && bIss.Number > 0 {
			blockerNum = fmt.Sprintf("#%d", bIss.Number)
		} else {
			blockerNum = string(bid)
		}
	}
	hasAgent := iss.AssignedAgent != nil && *iss.AssignedAgent != ""
	hasOwner := iss.Owner != nil && iss.Owner.Id != "" && (!hasAgent || iss.Owner.Id != *iss.AssignedAgent)
	hasBottomRow := parentNum != "" || blockerNum != "" || len(iss.Tags) > 0 || hasAgent || hasOwner

	// TSX CardView.tsx:134-135: only show loud PriorityMark for urgent/high.
	showPriority := iss.Priority == protocol.PriorityUrgent || iss.Priority == protocol.PriorityHigh

	cardLane := normalizeBoardStatus(iss.Status)
	myui.ButtonBase().
		Label(fmt.Sprintf("#%d %s", iss.Number, iss.Title)).
		Style(attrs...).
		Drag(boardCardDrag{ID: issID, From: cardLane}).
		OnDragging(func(active bool) {
			w.setBoardPointerDragging(s, issID, active)
		}).
		OnDragOver(func(_ boardCardDrag, over bool) {
			w.setBoardPointerHoverCard(s, cardLane, issID, over)
		}).
		OnDrop(func(d boardCardDrag, _ myui.Point) {
			w.clearBoardPointerDrag(s)
			w.MoveOrPlaceIssue(s, d.ID, d.From, cardLane, issID)
		}).
		OnClick(func() {
			w.selectBoardIssue(s, issID)
		}).
		Children(func() {
			// Row 1: #N · repo on left | PriorityBars on right (TSX CardView.tsx:254-265)
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4)).Children(func() {
					myui.Textf("#%d", iss.Number).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
						style.NoWrap(true),
					)
					if iss.Repo != nil && *iss.Repo != "" {
						myui.Text("·").Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.NoWrap(true),
						)
						myui.Text(*iss.Repo).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.NoWrap(true),
						)
					}
				})
				if showPriority {
					components.PriorityBars(string(iss.Priority), p)
				}
			})

			// Row 2: Crisp 13px issue title (TSX CardView.tsx:268: text-sm leading-[19px] font-medium text-ink)
			myui.Text(iss.Title).Style(
				style.Width(style.Percent(100)),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(500),
				style.LineHeight(1.46),
				style.TextColor(p.Ink),
			)

			// Row 3: Live status chip + ProgressRing + Calendar date
			if hasMetaRow {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
					if liveLabel != "" {
						liveChip := myui.Row().Style(
							style.NoShrink(true),
							style.Align(style.Center),
							style.Radius(components.DefaultRadii.SM),
							style.Background(liveBg),
							style.BorderWidth(1),
							style.BorderColor(liveBorder),
							style.PaddingX(6),
							style.PaddingY(1),
						).Children(func() {
							myui.Text(liveLabel).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(liveFg),
								style.NoWrap(true),
							)
						})
						_ = liveChip
					}
					if hasProgress {
						done := int(iss.Acceptance.Passed + iss.Acceptance.NotApplicable)
						components.ProgressRing(done, int(iss.Acceptance.Total), p)
					}
					if dateLabel != "" {
						myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(4)).Children(func() {
							components.Icon("calendar", 10, p.Muted)
							myui.Text(dateLabel).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(400),
								style.TextColor(p.Faint),
								style.NoWrap(true),
							)
						})
					}
				})
			}

			// Row 4: Parent / Blocker / Tags on left | Real AgentAvatar(s) on bottom-right (TSX CardView.tsx:385-419)
			if hasBottomRow {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.End), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4), style.Overflow(style.Clip)).Children(func() {
						if parentNum != "" {
							softChip("> "+parentNum, p.Side, p.Line, p.Muted, "", p.Muted)
						}
						if blockerNum != "" {
							softChip(blockerNum, p.WarnSoft, p.Wheat.Alpha(0.45), p.WarnInk, "lock", p.WarnInk)
						}
						maxTags := 3
						if parentNum != "" || blockerNum != "" {
							maxTags = 2
						}
						shownTags := min(len(iss.Tags), maxTags)
						for i := range shownTags {
							softChip(iss.Tags[i], p.Side, p.Line, p.Muted, "", p.Muted)
						}
						if len(iss.Tags) > shownTags {
							softChip(fmt.Sprintf("+%d", len(iss.Tags)-shownTags), p.Side, p.Line, p.Faint, "", p.Faint)
						}
					})
					if hasAgent || hasOwner {
						myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(4)).Children(func() {
							if hasOwner {
								components.AgentAvatar(iss.Owner.Id, string(iss.Owner.Kind), 16, p)
							}
							if hasAgent {
								components.AgentAvatar(*iss.AssignedAgent, "worker", 18, p)
							}
						})
					}
				})
			}

			// Optional media preview badge when BoardSummary carries one.
			if summary, ok := board.BoardSummary.ByIssue[iss.Id]; ok && summary.Preview != nil {
				previewLabel := locales.BoardMediaPreview()
				if summary.Preview.IsCompare {
					previewLabel = locales.BoardComparePreview()
				} else if summary.Preview.Url != nil && *summary.Preview.Url != "" {
					previewLabel = *summary.Preview.Url
				}
				softChip(previewLabel, p.Side, p.Line, p.Muted, "image", p.Muted)
			}
		})
}

func (w *Workbench) renderBoardList(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	issueByID map[protocol.IssueId]protocol.Issue,
	selectedID protocol.IssueId,
) {
	grouped := make(map[protocol.IssueStatus][]protocol.Issue, len(boardColumns))
	for _, iss := range issues {
		st := normalizeBoardStatus(iss.Status)
		grouped[st] = append(grouped[st], iss)
	}

	myui.Column().
		Label("board-list").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).
		Children(func() {
			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(14), style.Width(style.Percent(100))).Children(func() {
					if len(issues) == 0 {
						components.EmptyCard(
							locales.BoardNoMatchingIssues(),
							locales.BoardAdjustSearchOrFilters(),
							locales.BoardNewIssue(),
							"C",
							func() { w.triggerNewIssue(s) },
							p,
						)
						return
					}
					for _, col := range boardColumns {
						colIssues := grouped[col.Status]
						if len(colIssues) == 0 {
							continue
						}
						myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.PaddingX(4)).Children(func() {
								statusMark(col.Status, 14, p)
								myui.Text(boardColumnTitle(s, col)).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(500),
									style.TextColor(p.Ink),
								)
								countPill(len(colIssues), p)
							})
							myui.Column().Style(
								style.Width(style.Percent(100)),
								style.Radius(components.DefaultRadii.LG),
								style.Background(p.Card),
								style.BorderWidth(1),
								style.BorderColor(p.ShellBorder),
								style.Overflow(style.Clip),
							).Children(func() {
								renderIssueRow := func(iss protocol.Issue) {
									issID := iss.Id
									bg := style.Transparent
									if issID == selectedID {
										bg = p.Selected
									}
									dt := issueCompactDate(iss, board)
									myui.ButtonBase().
										Label("list-row-"+issID).
										Style(
											style.Direction(style.Horizontal),
											style.Width(style.Percent(100)),
											style.Height(40),
											style.PaddingX(12),
											style.Gap(10),
											style.Align(style.Center),
											style.Background(bg),
											style.Hover(style.Background(p.Hover)),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											w.selectBoardIssue(s, issID)
										}).
										Children(func() {
											components.PriorityBars(string(iss.Priority), p)
											myui.Textf("#%d", iss.Number).Style(
												style.Width(36),
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11),
												style.TextColor(p.Faint),
												style.NoWrap(true),
											)
											myui.Text(iss.Title).Style(
												style.Grow(1),
												style.MinWidth(0),
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.FontWeight(500),
												style.TextColor(p.Ink),
												style.NoWrap(true),
											)
											if iss.Repo != nil && *iss.Repo != "" {
												softChip(*iss.Repo, p.TagNeutralBg, p.TagNeutralBorder, p.Muted, "", p.Muted)
											}
											if iss.Acceptance != nil && iss.Acceptance.Total > 0 {
												components.ProgressRing(int(iss.Acceptance.Passed+iss.Acceptance.NotApplicable), int(iss.Acceptance.Total), p)
											}
											if dt != "" {
												myui.Text(dt).Style(
													style.Font(components.DefaultTypography.Mono),
													style.FontSize(11),
													style.TextColor(p.Faint),
													style.NoWrap(true),
												)
											}
											if iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
												components.AgentAvatar(*iss.AssignedAgent, "worker", 20, p)
											}
										})
								}
								if len(colIssues) > 20 {
									listH := min(float32(len(colIssues))*40, 480)
									myui.Box().Style(style.Width(style.Percent(100)), style.Height(listH)).Children(func() {
										widgets.VirtualList(p, widgets.VirtualListOptions[protocol.Issue, protocol.IssueId]{
											Items:     colIssues,
											Key:       func(it protocol.Issue) protocol.IssueId { return it.Id },
											RowHeight: 40,
											RenderRow: func(it protocol.Issue, _ myui.ListRow) {
												renderIssueRow(it)
											},
										})
									})
								} else {
									for i, iss := range colIssues {
										if i > 0 {
											components.Divider(p)
										}
										renderIssueRow(iss)
									}
								}
							})
						})
					}
					_ = issueByID
				})
			})
		})
}

func (w *Workbench) renderBoardSchedule(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
) {
	byID := make(map[protocol.IssueId]protocol.Issue, len(issues))
	for _, iss := range issues {
		byID[iss.Id] = iss
	}
	sched := board.BoardSummary.Schedule

	const dayMs int64 = 86_400_000
	nowMs := time.Now().UnixMilli()
	winStart := nowMs - 3*dayMs
	winEnd := nowMs + 11*dayMs
	for _, iss := range issues {
		if iss.StartAt != nil && int64(*iss.StartAt) < winStart {
			winStart = int64(*iss.StartAt) - dayMs
		}
		if iss.DueAt != nil && int64(*iss.DueAt) > winEnd {
			winEnd = int64(*iss.DueAt) + dayMs
		}
	}
	if winEnd-winStart < 14*dayMs {
		winEnd = winStart + 14*dayMs
	}
	midMs := winStart + (winEnd-winStart)/2

	myui.Column().
		Label("board-schedule").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("calendar", 15, p.Accent)
				myui.Text(locales.BoardScheduleTimeline()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				components.PillBadge(fmt.Sprintf("%d %s", len(sched.Scheduled), locales.BoardScheduled()), p)
				components.PillBadge(fmt.Sprintf("%d %s", len(sched.UnscheduledIds), locales.BoardUnscheduled2()), p)
			})

			// Date scale header
			myui.Row().Style(style.Width(style.Percent(100)), style.PaddingX(12), style.Align(style.Center), style.Gap(12)).Children(func() {
				myui.Box().Style(style.Width(240 + 80))
				myui.Row().Style(style.Grow(1), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(formatShortDay(winStart)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
					myui.Text(formatShortDay(midMs)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
					myui.Text(locales.BoardToday()+formatShortDay(nowMs)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Accent))
					myui.Text(formatShortDay(winEnd)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
				})
				myui.Box().Style(style.Width(170))
			})

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					if len(sched.Scheduled) > 0 {
						for _, entry := range sched.Scheduled {
							iss, ok := byID[entry.IssueId]
							if !ok {
								continue
							}
							w.renderScheduleRow(s, p, iss, &entry.Span, iss.Id == selectedID, winStart, winEnd)
						}
					} else {
						for _, iss := range issues {
							var span *protocol.IssueScheduleSpan
							if bi, ok := board.BoardSummary.ByIssue[iss.Id]; ok {
								span = bi.Schedule
							}
							w.renderScheduleRow(s, p, iss, span, iss.Id == selectedID, winStart, winEnd)
						}
					}
					if len(issues) == 0 {
						components.EmptyCard(
							locales.BoardNoScheduledIssues(),
							locales.BoardAddStartOrDue(),
							"", "", nil, p,
						)
					}
				})
			})
		})
}

func (w *Workbench) renderScheduleRow(
	s *shell.Shell,
	p components.Palette,
	iss protocol.Issue,
	span *protocol.IssueScheduleSpan,
	selected bool,
	winStart int64,
	winEnd int64,
) {
	const dayMs int64 = 86_400_000
	issID := iss.Id
	bg := p.Card
	border := p.ShellBorder
	if selected {
		bg = p.Selected
		border = p.Accent
	}
	dateText := locales.BoardUnscheduled()
	barColor := p.Accent
	itemStart := iss.CreatedAt
	if itemStart <= 0 {
		itemStart = winStart + 3*dayMs
	}
	itemEnd := itemStart + 2*dayMs
	if span != nil {
		itemStart = span.StartMs
		itemEnd = span.EndMs
		dateText = fmt.Sprintf("%s → %s (%dd)", formatShortDay(span.StartMs), formatShortDay(span.EndMs), span.DurationDays)
		if span.Overdue {
			barColor = p.Berry
		} else if iss.Status == protocol.IssueStatusInProgress {
			barColor = p.Water
		}
	} else if iss.StartAt != nil || iss.DueAt != nil {
		startStr := "—"
		dueStr := "—"
		if iss.StartAt != nil {
			itemStart = int64(*iss.StartAt)
			startStr = formatShortDay(itemStart)
		}
		if iss.DueAt != nil {
			itemEnd = int64(*iss.DueAt)
			dueStr = formatShortDay(itemEnd)
		} else {
			itemEnd = itemStart + 2*dayMs
		}
		dateText = startStr + " → " + dueStr
	}
	totalSpan := float32(max(dayMs, winEnd-winStart))
	leftPct := float32(itemStart-winStart) / totalSpan * 100.0
	if leftPct < 0 {
		leftPct = 0
	}
	if leftPct > 92 {
		leftPct = 92
	}
	widthPct := float32(max(dayMs, itemEnd-itemStart)) / totalSpan * 100.0
	if widthPct < 6 {
		widthPct = 6
	}
	if leftPct+widthPct > 100 {
		widthPct = 100 - leftPct
	}
	issCopy := iss

	myui.ButtonBase().
		Label("schedule-row-"+iss.Id).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Padding(10, 12, 10, 12),
			style.Gap(12),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.LG),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Hover(style.BorderColor(p.LineStrong)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			w.selectBoardIssue(s, issID)
		}).
		Children(func() {
			statusMark(normalizeBoardStatus(iss.Status), 14, p)
			myui.Textf("#%d %s", iss.Number, iss.Title).Style(
				style.Width(240),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.NoWrap(true),
			)
			components.Tag(issueStatusLabel(s, iss.Status), statusTone(iss.Status), p)
			myui.Row().Style(style.Grow(1), style.Height(10), style.Radius(components.DefaultRadii.MD), style.Background(p.Well), style.Align(style.Center)).Children(func() {
				if leftPct > 0 {
					myui.Box().Style(style.Width(style.Percent(leftPct)), style.Height(10))
				}
				myui.Box().Style(style.Width(style.Percent(widthPct)), style.Height(8), style.Radius(components.DefaultRadii.SM), style.Background(barColor))
			})
			myui.Text(dateText).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11),
				style.TextColor(p.Muted),
				style.NoWrap(true),
			)
			myui.Row().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
				components.ActionButton("-1d", components.ButtonGhost, p).OnClick(func() {
					w.shiftIssueScheduleDays(s, issCopy, -1)
				})
				components.ActionButton("+1d", components.ButtonGhost, p).OnClick(func() {
					w.shiftIssueScheduleDays(s, issCopy, 1)
				})
			})
		})
}

func (w *Workbench) renderBoardCalendar(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
) {
	byDay := make(map[string][]protocol.Issue)
	var dayKeys []string
	var unscheduled []protocol.Issue
	for _, iss := range issues {
		d := issueCompactDate(iss, board)
		if d == "" {
			unscheduled = append(unscheduled, iss)
			continue
		}
		if _, ok := byDay[d]; !ok {
			dayKeys = append(dayKeys, d)
		}
		byDay[d] = append(byDay[d], iss)
	}
	slices.Sort(dayKeys)

	myui.Column().
		Label("board-calendar").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("calendar", 15, p.Accent)
				myui.Text(locales.BoardIssueCalendar()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				components.PillBadge(fmt.Sprintf("%d %s", len(dayKeys), locales.BoardScheduledDays()), p)
			})

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					if len(dayKeys) == 0 && len(unscheduled) == 0 {
						components.EmptyCard(locales.BoardCalendarIsEmpty(), "", "", "", nil, p)
						return
					}
					for _, dk := range dayKeys {
						dayIssues := byDay[dk]
						myui.Column().Style(
							style.Width(style.Percent(100)),
							style.Padding(12),
							style.Gap(8),
							style.Radius(components.DefaultRadii.LG),
							style.Background(p.Well),
						).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								components.Icon("calendar", 12.5, p.Accent)
								myui.Text(dk).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(12),
									style.FontWeight(500),
									style.TextColor(p.Ink),
								)
								countPill(len(dayIssues), p)
							})
							for _, iss := range dayIssues {
								issID := iss.Id
								border := p.ShellBorder
								if issID == selectedID {
									border = p.Accent
								}
								myui.ButtonBase().Label("cal-item-"+issID).Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Padding(8, 10, 8, 10),
									style.Gap(8),
									style.Align(style.Center),
									style.Radius(components.DefaultRadii.LG),
									style.Background(p.Card),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Cursor(style.CursorPointer),
								).OnClick(func() {
									w.selectBoardIssue(s, issID)
								}).Children(func() {
									statusMark(normalizeBoardStatus(iss.Status), 13, p)
									myui.Textf("#%d %s", iss.Number, iss.Title).Style(
										style.Grow(1),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(500),
										style.TextColor(p.Ink),
										style.NoWrap(true),
									)
									if iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
										components.AgentAvatar(*iss.AssignedAgent, "worker", 18, p)
									}
								})
							}
						})
					}
					if len(unscheduled) > 0 {
						myui.Textf("%s (%d)", locales.BoardUnscheduledIssues(), len(unscheduled)).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Muted),
						)
					}
				})
			})
		})
}

func (w *Workbench) renderIssueDetailModal(
	s *shell.Shell,
	p components.Palette,
	issID protocol.IssueId,
) {
	ex := getBoardExtra(w)
	closeModal := func() {
		w.mu.Lock()
		w.SelectedIssueID = ""
		w.mu.Unlock()
		if s != nil && s.Env != nil && s.Env.Layers != nil {
			s.Env.Layers.Remove("board-issue-detail")
		}
		ex.bumpModal(s)
	}

	previewMemo := myui.NewMemo(func() bool {
		trackSeqSig(s.BoardSeq)
		trackShellRev(s)
		_ = ex.modalMetaRev.Get()
		boardExtraMu.Lock()
		v := ex.bodyPreviewMode
		boardExtraMu.Unlock()
		return v
	})
	splitMemo := myui.NewMemo(func() bool {
		_ = ex.modalMetaRev.Get()
		boardExtraMu.Lock()
		v := ex.splitOpen
		boardExtraMu.Unlock()
		return v
	})

	lookupIssue := func() (*protocol.Issue, *protocol.BoardSlice, []protocol.Issue, int) {
		board := s.Bridge.Board()
		if board == nil {
			board = &protocol.BoardSlice{}
		}
		w.mu.RLock()
		scope := w.BoardScope
		repoFilter := w.BoardRepoFilter
		w.mu.RUnlock()
		if scope == "" {
			scope = "all"
		}
		query := strings.TrimSpace(strings.ToLower(w.BoardFilter.Peek()))
		filtered := filterBoardIssuesScoped(board.Issues, query, scope, repoFilter)
		iss := findIssueByID(board.Issues, issID)
		posIdx := -1
		for i := range filtered {
			if filtered[i].Id == issID {
				posIdx = i
				break
			}
		}
		return iss, board, filtered, posIdx
	}

	modalZ := 500
	if s != nil && s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Push(components.LayerEntry{
			ID:             "board-issue-detail",
			Kind:           components.LayerModal,
			CloseOnEscape:  true,
			CloseOnOutside: true,
			TrapFocus:      true,
			OnDismiss:      closeModal,
		})
		if z := s.Env.Layers.ZIndexFor("board-issue-detail"); z > 0 {
			modalZ = z
		}
	}

	myui.Box().
		Label("issue-detail-modal-backdrop").
		Style(
			style.Position(style.Absolute),
			style.Top(0),
			style.Left(0),
			style.Right(0),
			style.Bottom(0),
			style.ZIndex(modalZ),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Padding(28),
		).
		Children(func() {
			// Full-bleed translucent scrim: clicking outside the modal card closes it.
			myui.ButtonBase().
				Label("issue-detail-backdrop").
				Style(
					style.Position(style.Absolute),
					style.Top(0),
					style.Left(0),
					style.Right(0),
					style.Bottom(0),
					style.Background(p.Scrim),
				).
				OnClick(closeModal)

			// Centered Papertrails Modal Surface (matches legacy IssuePeekModal.tsx).
			myui.Column().
				Label("issue-detail-modal").
				Style(
					style.Width(style.Percent(88)),
					style.MaxWidth(980),
					style.MinWidth(600),
					style.Height(style.Percent(88)),
					style.MaxHeight(780),
					style.MinHeight(420),
					style.Radius(components.DefaultRadii.XL),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 36, Color: p.Float}),
					style.Overflow(style.Clip),
				).
				Children(func() {
					// 44px Modal Top Bar: #Number + Status pill on left; Prev/Next + Drag + Close on right.
					myui.Dynamic(func() {
						trackSeqSig(s.BoardSeq)
		trackShellRev(s)
						_ = ex.modalMetaRev.Get()
						iss, _, filtered, posIdx := lookupIssue()
						if iss == nil {
							return
						}
						myui.Row().
							Style(
								style.Height(44),
								style.Width(style.Percent(100)),
								style.NoShrink(true),
								style.PaddingX(16),
								style.Gap(8),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Background(p.Side),
								style.BorderWidth(0, 0, 1, 0),
								style.BorderColor(p.Line),
							).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
									statusMark(normalizeBoardStatus(iss.Status), 14, p)
									myui.Textf("#%d", iss.Number).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(12),
										style.FontWeight(500),
										style.TextColor(p.Muted),
									)
									components.Tag(issueStatusLabel(s, iss.Status), statusTone(iss.Status), p)
									if iss.Repo != nil && *iss.Repo != "" {
										softChip(*iss.Repo, p.TagNeutralBg, p.TagNeutralBorder, p.Muted, "", p.Muted)
									}
								})

								myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
									if posIdx >= 0 && len(filtered) > 1 {
										prevIdx := posIdx - 1
										nextIdx := posIdx + 1
										components.IconButton("back", locales.BoardPreviousIssue(), false, p).
											Label("issue-modal-prev").
											OnClick(func() {
												if prevIdx >= 0 {
													w.selectBoardIssue(s, filtered[prevIdx].Id)
												}
											})
										myui.Textf("%d/%d", posIdx+1, len(filtered)).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(11),
											style.TextColor(p.Faint),
											style.PaddingX(4),
										)
										components.IconButton("next", locales.BoardNextIssue(), false, p).
											Label("issue-modal-next").
											OnClick(func() {
												if nextIdx < len(filtered) {
													w.selectBoardIssue(s, filtered[nextIdx].Id)
												}
											})
									}
									curID := iss.Id
									curStatus := iss.Status
									components.IconButton("moveUp", "Drag "+curID, false, p).OnClick(func() {
										w.BeginIssueDrag(s, curID, curStatus)
									})
									components.IconButton("close", locales.BoardCloseIssueDetail(), false, p).OnClick(closeModal)
								})
							})
					})

					// Two-column Papertrails Modal Body: Left main content + Right 268px properties/actions rail.
					myui.Row().
						Style(
							style.Grow(1),
							style.MinHeight(0),
							style.Width(style.Percent(100)),
						).
						Children(func() {
							// Left Main Content Column (scrollable)
							myui.Column().
								Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Height(style.Percent(100)),
									style.Padding(20, 24),
								).
								Children(func() {
									components.ScrollContainer(p, func() {
										myui.Column().Style(style.Gap(16), style.Width(style.Percent(100))).Children(func() {
											// Reactive Summary / Acceptance / Findings / Questions / Evidence header block
											myui.Dynamic(func() {
												trackSeqSig(s.BoardSeq)
		trackShellRev(s)
												_ = ex.modalMetaRev.Get()
												iss, _, _, _ := lookupIssue()
												if iss == nil {
													return
												}
												boardExtraMu.Lock()
												notice := ex.statusNotice
												boardExtraMu.Unlock()

												myui.Column().Style(style.Gap(12), style.Width(style.Percent(100))).Children(func() {
													myui.Text(iss.Title).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(17),
														style.FontWeight(600),
														style.LineHeight(1.35),
														style.TextColor(p.Ink),
													)

													if notice != "" {
														myui.Text(notice).Style(
															style.Font(components.DefaultTypography.Sans),
															style.FontSize(11),
															style.TextColor(p.Accent),
														)
													}

													desc := strings.TrimSpace(iss.Description)
													if desc != "" {
														myui.Text(desc).Style(
															style.Font(components.DefaultTypography.Sans),
															style.FontSize(13),
															style.LineHeight(1.55),
															style.TextColor(p.Ink),
														)
													}

													if iss.Acceptance != nil && iss.Acceptance.Total > 0 {
														acc := iss.Acceptance
														pct := float32(acc.Passed) / float32(acc.Total) * 100.0
														myui.Column().Label("issue-acceptance-progress").Style(
															style.Gap(6),
															style.Padding(12),
															style.Radius(components.DefaultRadii.LG),
															style.Background(p.Well),
														).Children(func() {
															myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
																myui.Text(locales.BoardAcceptance()).Style(
																	style.Font(components.DefaultTypography.Sans),
																	style.FontSize(11),
																	style.FontWeight(500),
																	style.TextColor(p.Ink),
																)
																myui.Textf("%d/%d", acc.Passed, acc.Total).Style(
																	style.Font(components.DefaultTypography.Mono),
																	style.FontSize(11),
																	style.TextColor(p.Muted),
																)
															})
															myui.Box().Style(style.Width(style.Percent(100)), style.Height(6), style.Radius(components.DefaultRadii.SM), style.Background(p.Line)).Children(func() {
																myui.Box().Style(style.Width(style.Percent(pct)), style.Height(6), style.Radius(components.DefaultRadii.SM), style.Background(p.Accent))
															})
														})
													}

													if len(iss.Findings) > 0 {
														myui.Column().Label("issue-findings").Style(style.Gap(6)).Children(func() {
															myui.Textf("%s (%d)", locales.BoardFindings(), len(iss.Findings)).Style(
																style.Font(components.DefaultTypography.Sans),
																style.FontSize(11),
																style.FontWeight(500),
																style.TextColor(p.Muted),
															)
															for _, f := range iss.Findings {
																tone := components.TagToneBad
																if f.Resolved {
																	tone = components.TagToneOk
																}
																myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
																	components.Tag(boolLabel(f.Resolved, locales.BoardResolved(), locales.BoardOpen()), tone, p)
																	myui.Text(f.Text).Style(
																		style.Font(components.DefaultTypography.Sans),
																		style.FontSize(12),
																		style.TextColor(p.Ink),
																	)
																})
															}
														})
													}

													if len(iss.Questions) > 0 {
														myui.Column().Label("issue-questions").Style(style.Gap(6)).Children(func() {
															myui.Textf("%s (%d)", locales.BoardQuestions(), len(iss.Questions)).Style(
																style.Font(components.DefaultTypography.Sans),
																style.FontSize(11),
																style.FontWeight(500),
																style.TextColor(p.Muted),
															)
															for _, q := range iss.Questions {
																myui.Text("• "+q.Question).Style(
																	style.Font(components.DefaultTypography.Sans),
																	style.FontSize(12),
																	style.TextColor(p.Ink),
																)
															}
														})
													}

													if iss.DeliveryEvidence != nil || iss.PullRequest != nil {
														myui.Column().Label("issue-delivery-evidence").Style(style.Gap(6)).Children(func() {
															myui.Text(locales.BoardDeliveryEvidence()).Style(
																style.Font(components.DefaultTypography.Sans),
																style.FontSize(11),
																style.FontWeight(500),
																style.TextColor(p.Muted),
															)
															myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
																if iss.PullRequest != nil {
																	components.PillBadge(fmt.Sprintf("PR #%d (%s)", iss.PullRequest.Number, iss.PullRequest.State), p)
																}
																if iss.DeliveryEvidence != nil {
																	if iss.DeliveryEvidence.MergedCommit != nil && *iss.DeliveryEvidence.MergedCommit != "" {
																		components.PillBadge("commit "+*iss.DeliveryEvidence.MergedCommit, p)
																	}
																	if iss.DeliveryEvidence.Check != nil {
																		components.Tag("checks: "+string(iss.DeliveryEvidence.Check.Status), checkTone(iss.DeliveryEvidence.Check.Status), p)
																	}
																}
															})
														})
													}
												})
											})

											components.Divider(p)

											// Inline Multiline Markdown Body Editor (never unmounts TextAreaBase on s.Bump)
											myui.Column().Label("issue-edit-form").Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
												myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
													myui.Text(locales.BoardBodyChecklistMarkdown()).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(11),
														style.FontWeight(500),
														style.TextColor(p.Muted),
													)
													myui.Dynamic(func() {
														modeLbl := locales.BoardPreview()
														if previewMemo.Get() {
															modeLbl = locales.CommonEdit()
														}
														components.ActionButton(modeLbl, components.ButtonGhost, p).Label("issue-body-mode-toggle").OnClick(func() {
															boardExtraMu.Lock()
															ex.bodyPreviewMode = !ex.bodyPreviewMode
															boardExtraMu.Unlock()
															ex.bumpModalMeta(s)
														})
													})
												})

												myui.Dynamic(func() {
													if previewMemo.Get() {
														myui.Dynamic(func() {
															previewBody := ex.editDesc.Get()
															if strings.TrimSpace(previewBody) == "" {
																previewBody = locales.BoardNoDescription()
															}
															myui.Box().Label("issue-body-preview").Style(
																style.Width(style.Percent(100)),
																style.Padding(10),
																style.Radius(components.DefaultRadii.LG),
																style.Background(p.Side),
																style.BorderWidth(1),
																style.BorderColor(p.Line),
															).Children(func() {
																myui.Text(previewBody).Style(
																	style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.LineHeight(1.5), style.TextColor(p.Ink))
															})
														})
														return
													}
													titleIn := myui.TextInput(ex.editTitle)
													titleIn.Label("issue-edit-title")
													titleIn.Placeholder(locales.BoardIssueTitle())
													titleIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12))

													descIn := myui.TextAreaBase(ex.editDesc)
													descIn.Label("issue-edit-desc")
													descIn.Lines(4, 14)
													descIn.Placeholder(locales.BoardMarkdownBodySupportsChecklists())
													descIn.Style(
														style.Width(style.Percent(100)),
														style.MinHeight(88),
														style.Padding(8, 10, 8, 10),
														style.Radius(components.DefaultRadii.MD),
														style.Background(p.Page),
														style.BorderWidth(1),
														style.BorderColor(p.Line),
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(12),
														style.LineHeight(1.5),
														style.TextColor(p.Ink),
													)
												})

												// Interactive markdown checklist items persisted via issue.update
												myui.Dynamic(func() {
													trackSeqSig(s.BoardSeq)
		trackShellRev(s)
													checklist := ParseMarkdownChecklist(ex.editDesc.Get())
													iss, _, _, _ := lookupIssue()
													if len(checklist) > 0 && iss != nil {
														myui.Column().Label("issue-markdown-checklist").Style(style.Gap(4)).Children(func() {
															issCopy := *iss
															for _, item := range checklist {
																cur := item
																mark := "[ ]"
																if cur.Checked {
																	mark = "[x]"
																}
																components.ActionButton(mark+" "+cur.Text, components.ButtonGhost, p).
																	Label(fmt.Sprintf("issue-checklist-%d", cur.Index)).
																	OnClick(func() {
																		w.ToggleIssueChecklistItem(s, issCopy, cur.Index)
																	})
															}
														})
													}
												})

												myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
													components.ActionButton(locales.CommonSave2(), components.ButtonPrimary, p).Label("issue-save-update").OnClick(func() {
														boardExtraMu.Lock()
														prio := ex.editPriority
														boardExtraMu.Unlock()
														_ = w.UpdateBoardIssue(s, issID, ex.editTitle.Peek(), ex.editDesc.Peek(), prio)
													})
													components.ActionButton(locales.BoardRefine(), components.ButtonSecondary, p).Label("issue-refine").OnClick(func() {
														_ = w.RefineBoardIssue(s, issID, ex.editDesc.Peek())
													})
													components.ActionButtonWithIcon("attach", locales.BoardAttach(), components.ButtonSecondary, p).Label("issue-attach").OnClick(func() {
														if s.PickFilesAsync(locales.BoardAttachFiles(), true, func(paths []string) {
															w.attachPickedIssueFiles(s, issID, paths)
														}) {
															return
														}
														var issNum int64
														if curIss, _, _, _ := lookupIssue(); curIss != nil {
															issNum = curIss.Number
														}
														noteBody := fmt.Sprintf("# Issue #%d\n%s\n", issNum, ex.editTitle.Peek())
														_ = w.AttachIssueFile(s, issID, fmt.Sprintf("issue-%d-note.md", issNum), "text/markdown", []byte(noteBody))
													})
													components.ActionButton(locales.BoardSplitSubIssues(), components.ButtonSecondary, p).Label("issue-split-toggle").OnClick(func() {
														boardExtraMu.Lock()
														ex.splitOpen = !ex.splitOpen
														boardExtraMu.Unlock()
														ex.bumpModalMeta(s)
													})
												})
											})

											// Split Sub-Issues inline composer (toggled via issue-split-toggle)
											myui.Dynamic(func() {
												if !splitMemo.Get() {
													return
												}
												myui.Column().Label("issue-split-form").Style(
													style.Gap(8),
													style.Padding(10),
													style.Radius(components.DefaultRadii.LG),
													style.Background(p.Side),
													style.BorderWidth(1),
													style.BorderColor(p.Line),
													style.Width(style.Percent(100)),
												).Children(func() {
													myui.Text(locales.BoardSplitSubIssues()).Style(
														style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink))
													splitIn := myui.TextAreaBase(ex.splitDraft)
													splitIn.Label("issue-split-input")
													splitIn.Lines(3, 8)
													splitIn.Placeholder(locales.BoardSplitTasksPlaceholder())
													splitIn.Style(
														style.Width(style.Percent(100)),
														style.MinHeight(64),
														style.Padding(8),
														style.Radius(components.DefaultRadii.MD),
														style.Background(p.Page),
														style.BorderWidth(1),
														style.BorderColor(p.Line),
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(12),
														style.TextColor(p.Ink),
													)
													myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
														components.ActionButton(locales.BoardSplitSubIssues(), components.ButtonPrimary, p).Label("issue-split-submit").OnClick(func() {
															_ = w.SplitBoardIssue(s, issID, ex.splitDraft.Peek())
														})
														components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
															boardExtraMu.Lock()
															ex.splitOpen = false
															boardExtraMu.Unlock()
															ex.bumpModalMeta(s)
														})
													})
												})
											})

											// Dynamic Attachments, Timeline, Diff, Trajectory, and Comments
											myui.Dynamic(func() {
												trackSeqSig(s.BoardSeq)
		trackShellRev(s)
												_ = ex.modalMetaRev.Get()
												boardExtraMu.Lock()
												localAtts := append([]boardAttachmentItem(nil), ex.localAttachments[issID]...)
												localComments := append([]boardCommentItem(nil), ex.localComments[issID]...)
												tl := ex.timelineByIssue[issID]
												ch := ex.diffByIssue[issID]
												boardExtraMu.Unlock()

												if len(localAtts) > 0 {
													myui.Row().Label("issue-attachments-strip").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
														for _, att := range localAtts {
															softChip(att.Name, p.Side, p.Line, p.Ink, "attach", p.Muted)
														}
													})
												}

												components.Divider(p)

												// Timeline Milestones + Git Diff Summary + Session Trajectory + Comments
												myui.Column().Label("issue-activity-timeline").Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
													if tl != nil && len(tl.Milestones) > 0 {
														myui.Column().Label("issue-timeline-milestones").Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
															myui.Text(locales.BoardTimeline()).Style(
																style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
															for _, m := range tl.Milestones {
																myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
																	myui.Text(formatShortDay(m.At)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
																	txt := m.Text
																	if m.Who != nil && *m.Who != "" {
																		txt = *m.Who + " · " + txt
																	}
																	myui.Text(txt).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
																})
															}
														})
													}

													if ch != nil {
														myui.Column().Label("issue-diff-panel").Style(
															style.Gap(4),
															style.Padding(8, 10, 8, 10),
															style.Radius(components.DefaultRadii.MD),
															style.Background(p.Side),
															style.BorderWidth(1),
															style.BorderColor(p.Line),
															style.Width(style.Percent(100)),
														).Children(func() {
															myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
																myui.Text(locales.BoardDiffFiles()).Style(
																	style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
																if ch.Branch != nil && *ch.Branch != "" {
																	components.PillBadge(*ch.Branch, p)
																}
															})
															if len(ch.Files) == 0 && len(ch.Uncommitted) == 0 {
																myui.Text(locales.BoardNoDiffChanges()).Style(
																	style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
															} else {
																for _, cf := range ch.Files {
																	myui.Row().Style(style.Gap(8), style.Justify(style.SpaceBetween)).Children(func() {
																		myui.Text(cf.Path).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
																		myui.Textf("+%d -%d", cf.Added, cf.Removed).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
																	})
																}
																for _, uc := range ch.Uncommitted {
																	myui.Textf("[%s] %s", uc.Status, uc.Path).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Accent))
																}
															}
														})
													}

													myui.Text(locales.BoardActivityTrajectoryComments()).Style(
														style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
													if sessSlice := s.Bridge.Sessions(); sessSlice != nil {
														for _, sess := range sessSlice.Sessions {
															if sid, ok := sess.IssueId(); ok && protocol.IssueId(sid) == issID {
																myui.Row().Style(
																	style.Width(style.Percent(100)),
																	style.Padding(6, 8, 6, 8),
																	style.Gap(6),
																	style.Align(style.Center),
																	style.Radius(components.DefaultRadii.MD),
																	style.Background(p.Side),
																).Children(func() {
																	components.StatusDot(6, p.Water)
																	myui.Textf("%s · %s (%s)", sess.Name, sess.Runtime, sess.Phase.Tag).Style(
																		style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Ink))
																})
															}
														}
													}
													for _, cm := range localComments {
														myui.Column().Style(
															style.Width(style.Percent(100)),
															style.Padding(8, 10, 8, 10),
															style.Gap(2),
															style.Radius(components.DefaultRadii.MD),
															style.Background(p.Side),
														).Children(func() {
															myui.Text(cm.Author).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
															myui.Text(cm.Text).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
														})
													}
												})
											})

											// Comment composer + Voice Dictate hook -> issue.comment.create (never rebuilt on s.Bump)
											myui.Column().Label("issue-comment-form").Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
												myui.Row().Style(style.Gap(6), style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
													cIn := myui.TextInput(ex.commentDraft)
													cIn.Placeholder(locales.BoardWriteAComment())
													cIn.Style(style.Grow(1), style.Height(30), style.FontSize(12))
													cIn.OnSubmit(func() {
														_ = w.CommentOnBoardIssue(s, issID, ex.commentDraft.Peek())
													})
													myui.Dynamic(func() {
														trackSeqSig(s.BoardSeq)
		trackShellRev(s)
														voiceActive := s.Voice != nil && s.Voice.Snapshot().Active
														components.IconButton("record", locales.BoardVoiceDictate(), voiceActive, p).Label("issue-voice-dictate").OnClick(func() {
															if s.Voice != nil {
																if s.Voice.Snapshot().Active {
																	s.Voice.StopCall()
																} else {
																	s.Voice.StartCall("issue-dictate-" + string(issID))
																}
															}
															ex.bumpModalMeta(s)
														})
													})
													components.ActionButton(locales.BoardPost(), components.ButtonSecondary, p).Label("issue-comment-send").OnClick(func() {
														_ = w.CommentOnBoardIssue(s, issID, ex.commentDraft.Peek())
													})
												})
											})
										})
									})
								})

							// Right Properties & Actions Rail (268px, bg-side, border-l)
							myui.Column().
								Style(
									style.Width(268),
									style.NoShrink(true),
									style.Height(style.Percent(100)),
									style.Background(p.Side),
									style.BorderWidth(0, 0, 0, 1),
									style.BorderColor(p.Line),
									style.Padding(16),
								).
								Children(func() {
									components.ScrollContainer(p, func() {
										myui.Dynamic(func() {
											trackSeqSig(s.BoardSeq)
		trackShellRev(s)
											_ = ex.modalMetaRev.Get()
											iss, board, _, _ := lookupIssue()
											if iss == nil {
												return
											}
											boardExtraMu.Lock()
											editPrio := ex.editPriority
											if ex.editIssueID != iss.Id {
												editPrio = iss.Priority
											}
											confirmDel := ex.confirmDeleteID == iss.Id
											statusMenuOpen := ex.kb.StatusMenuOpen
											boardExtraMu.Unlock()

											var subIssues []protocol.Issue
											var blocksIssues []protocol.Issue
											for _, other := range board.Issues {
												if other.Parent != nil && *other.Parent == iss.Id {
													subIssues = append(subIssues, other)
												}
												if slices.Contains(other.BlockedBy, iss.Id) {
													blocksIssues = append(blocksIssues, other)
												}
											}

											myui.Column().Style(style.Gap(14), style.Width(style.Percent(100))).Children(func() {
												// Action bar: Accept / Request Changes (in_review) or Dispatch to Agent (backlog/todo)
												normStatus := normalizeBoardStatus(iss.Status)
												myui.Row().Label("issue-review-dispatch-bar").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
													issCopy := *iss
													if normStatus == protocol.IssueStatusInReview {
														components.ActionButton(locales.BoardAccept(), components.ButtonPrimary, p).Label("issue-accept").OnClick(func() {
															w.AcceptReviewIssue(s, issCopy)
														})
														components.ActionButton(locales.BoardRequestChanges(), components.ButtonSecondary, p).Label("issue-request-changes").OnClick(func() {
															w.RequestChangesOnIssue(s, issCopy, ex.commentDraft.Peek())
														})
													} else if normStatus == protocol.IssueStatusTodo || normStatus == protocol.IssueStatusBacklog {
														components.ActionButton(locales.BoardDispatchToAgent(), components.ButtonPrimary, p).Label("issue-dispatch-agent").OnClick(func() {
															w.DispatchIssueToAgent(s, issCopy)
														})
													}
													components.ActionButton(locales.BoardStatusS(), components.ButtonGhost, p).Label("todo-status").OnClick(func() {
														boardExtraMu.Lock()
														ex.kb.FocusedID = issCopy.Id
														ex.kb.StatusMenuOpen = !ex.kb.StatusMenuOpen
														boardExtraMu.Unlock()
														ex.bumpModalMeta(s)
													})
												})

												// Searchable / numbered status menu (toggled by S key or button)
												if statusMenuOpen {
													offered := OfferedStatusMoves(*iss)
													myui.Column().Label("todo-status-search").Style(
														style.Padding(8),
														style.Gap(4),
														style.Radius(components.DefaultRadii.LG),
														style.Background(p.Page),
														style.BorderWidth(1),
														style.BorderColor(p.Line),
													).Children(func() {
														myui.Text(locales.BoardPickTargetStatus1()).Style(
															style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
														myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
															for idx, stOpt := range offered {
																target := stOpt
																components.ActionButton(fmt.Sprintf("%d. %s", idx+1, issueStatusLabel(s, target)), components.ButtonSecondary, p).
																	Label(fmt.Sprintf("status-opt-%d", idx+1)).
																	OnClick(func() {
																		boardExtraMu.Lock()
																		ex.kb.StatusMenuOpen = false
																		boardExtraMu.Unlock()
																		w.MoveIssueStatus(s, issID, target)
																	})
															}
														})
													})
												}

												// Status Moves
												moves := iss.Moves
												if len(moves) == 0 {
													for _, col := range boardColumns[:4] {
														if col.Status != iss.Status {
															moves = append(moves, protocol.IssueMoveOption{To: col.Status, Does: protocol.IssueMoveTrack})
														}
													}
												}
												myui.Column().Style(style.Gap(6)).Children(func() {
													myui.Text(locales.BoardMoveStatus()).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(11),
														style.FontWeight(500),
														style.TextColor(p.Muted),
													)
													myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
														limit := min(len(moves), 3)
														for i := range limit {
															mv := moves[i]
															target := mv.To
															components.ActionButton(issueStatusLabel(s, target), components.ButtonSecondary, p).OnClick(func() {
																w.MoveIssueStatus(s, issID, target)
															})
														}
													})
												})

												// Priority selector
												myui.Column().Style(style.Gap(6)).Children(func() {
													myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
														components.PriorityBars(string(editPrio), p)
														myui.Text(locales.BoardPriority()).Style(
															style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
													})
													myui.Row().Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
														for _, prOpt := range []protocol.Priority{protocol.PriorityUrgent, protocol.PriorityHigh, protocol.PriorityMedium, protocol.PriorityLow} {
															prVal := prOpt
															variant := components.ButtonGhost
															if editPrio == prVal {
																variant = components.ButtonSecondary
															}
															components.ActionButton(strings.ToUpper(string(prVal)), variant, p).
																Label("issue-edit-prio-" + string(prVal)).
																OnClick(func() {
																	boardExtraMu.Lock()
																	ex.editPriority = prVal
																	boardExtraMu.Unlock()
																	ex.bumpModalMeta(s)
																})
														}
													})
												})

												// Owner / Tags
												if iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
													myui.Column().Style(style.Gap(4)).Children(func() {
														myui.Text(locales.BoardAssignee()).Style(
															style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
														myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
															components.AgentAvatar(*iss.AssignedAgent, "worker", 20, p)
															myui.Text(*iss.AssignedAgent).Style(
																style.Font(components.DefaultTypography.Sans),
																style.FontSize(12),
																style.FontWeight(400),
																style.TextColor(p.Ink),
															)
														})
													})
												}

												if len(iss.Tags) > 0 {
													myui.Column().Style(style.Gap(4)).Children(func() {
														myui.Text(locales.BoardTags()).Style(
															style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
														myui.Row().Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
															for _, tg := range iss.Tags {
																softChip(tg, p.TagNeutralBg, p.TagNeutralBorder, p.Muted, "", p.Muted)
															}
														})
													})
												}

												// Linked Body Note (open existing or create & link new Doc note)
												{
													issCopy := *iss
													if !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
														components.ActionButtonWithIcon("notes", locales.BoardOpenBodyNote(), components.ButtonSecondary, p).
															Label("issue-body-note-open").
															OnClick(func() {
																_ = w.OpenOrCreateIssueBodyNote(s, issCopy)
															})
													} else {
														components.ActionButtonWithIcon("notes", locales.BoardCreateBodyNote(), components.ButtonSecondary, p).
															Label("issue-body-note-create").
															OnClick(func() {
																_ = w.OpenOrCreateIssueBodyNote(s, issCopy)
															})
													}
												}

												// Sub-issues & Dependency Links
												if len(iss.BlockedBy) > 0 || len(blocksIssues) > 0 || len(subIssues) > 0 {
													components.Divider(p)
													myui.Column().Label("issue-dependencies").Style(style.Gap(6)).Children(func() {
														myui.Text(locales.BoardSubIssuesDependencies()).Style(
															style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
														if len(iss.BlockedBy) > 0 {
															myui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
																myui.Text(locales.BoardBlockedBy()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Berry))
																for _, bid := range iss.BlockedBy {
																	targetID := bid
																	lbl := string(bid)
																	if bIss := findIssueByID(board.Issues, bid); bIss != nil {
																		lbl = fmt.Sprintf("#%d %s", bIss.Number, truncateDisplayCols(bIss.Title, 18))
																	}
																	components.ActionButton(lbl, components.ButtonGhost, p).Label("dep-blockedby-" + string(targetID)).OnClick(func() {
																		w.selectBoardIssue(s, targetID)
																	})
																}
															})
														}
														if len(blocksIssues) > 0 {
															myui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
																myui.Text(locales.BoardBlocks()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.WarnInk))
																for _, blk := range blocksIssues {
																	targetID := blk.Id
																	components.ActionButton(fmt.Sprintf("#%d", blk.Number), components.ButtonGhost, p).Label("dep-blocks-" + string(targetID)).OnClick(func() {
																		w.selectBoardIssue(s, targetID)
																	})
																}
															})
														}
														if len(subIssues) > 0 {
															myui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
																myui.Text(locales.BoardSubIssues()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
																for _, sub := range subIssues {
																	targetID := sub.Id
																	components.ActionButton(fmt.Sprintf("#%d", sub.Number), components.ButtonGhost, p).Label("dep-sub-" + string(targetID)).OnClick(func() {
																		w.selectBoardIssue(s, targetID)
																	})
																}
															})
														}
													})
												}

												components.Divider(p)

												// Delete issue with two-step confirm -> issue.delete
												myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
													if confirmDel {
														components.ActionButton(locales.CommonConfirmDelete(), components.ButtonDanger, p).Label("issue-delete-confirm").OnClick(func() {
															_ = w.DeleteBoardIssue(s, issID)
														})
														components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
															boardExtraMu.Lock()
															ex.confirmDeleteID = ""
															boardExtraMu.Unlock()
															ex.bumpModalMeta(s)
														})
													} else {
														components.ActionButton(locales.BoardDeleteIssue(), components.ButtonGhost, p).Label("issue-delete").OnClick(func() {
															boardExtraMu.Lock()
															ex.confirmDeleteID = issID
															boardExtraMu.Unlock()
															ex.bumpModalMeta(s)
														})
													}
												})
											})
										})
									})
								})
						})
				})
		})
}

func (w *Workbench) renderBoardCreateBar(s *shell.Shell, p components.Palette, repoFilter string) {
	ex := getBoardExtra(w)
	myui.Row().
		Label("board-create-bar").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			tIn := myui.TextInput(ex.createTitle)
			tIn.Placeholder(locales.BoardNewIssueTitle())
			tIn.Style(style.Width(280), style.Height(28), style.FontSize(12))
			tIn.AutoFocus(myui.FocusOptions{PreventScroll: true})
			dIn := myui.TextInput(ex.createDesc)
			dIn.Placeholder(locales.BoardOptionalDescription())
			dIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
			components.ActionButton(locales.BoardCreate(), components.ButtonPrimary, p).Label("board-create-submit").OnClick(func() {
				_ = w.CreateBoardIssue(s, ex.createTitle.Peek(), ex.createDesc.Peek(), repoFilter, protocol.PriorityMedium)
			})
			components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
				boardExtraMu.Lock()
				ex.createOpen = false
				boardExtraMu.Unlock()
				ex.bumpChrome(s)
			})
		})
}

func (w *Workbench) renderIssuePeekModal(s *shell.Shell, p components.Palette, iss *protocol.Issue) {
	ex := getBoardExtra(w)
	dismissPeek := func() {
		boardExtraMu.Lock()
		ex.kb.Overlay = IssueOverlayTransition(ex.kb.Overlay, IssueOverlayEvent{Kind: "dismiss"})
		boardExtraMu.Unlock()
		if s != nil && s.Env != nil && s.Env.Layers != nil {
			s.Env.Layers.Remove("board-issue-peek")
		}
		ex.bumpChrome(s)
	}
	peekZ := 500
	if s != nil && s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Push(components.LayerEntry{
			ID:             "board-issue-peek",
			Kind:           components.LayerModal,
			CloseOnEscape:  true,
			CloseOnOutside: true,
			OnDismiss:      dismissPeek,
		})
		if z := s.Env.Layers.ZIndexFor("board-issue-peek"); z > 0 {
			peekZ = z
		}
	}
	myui.Box().
		Label("issue-peek-modal").
		Style(
			style.Position(style.Absolute),
			style.Top(72),
			style.Right(28),
			style.ZIndex(peekZ),
			style.Width(420),
			style.Padding(16),
			style.Radius(components.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
		).
		Children(func() {
			myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					myui.Textf("#%d · %s", iss.Number, issueStatusLabel(s, iss.Status)).Style(
						style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
					components.IconButton("close", locales.BoardClosePeekEsc(), false, p).Label("peek-close").OnClick(func() {
						boardExtraMu.Lock()
						ex.kb.Overlay = IssueOverlayTransition(ex.kb.Overlay, IssueOverlayEvent{Kind: "dismiss"})
						boardExtraMu.Unlock()
						s.Bump()
					})
				})
				myui.Text(iss.Title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(15), style.FontWeight(600), style.TextColor(p.Ink))
				if strings.TrimSpace(iss.Description) != "" {
					myui.Text(truncateDisplayCols(iss.Description, 140)).Style(
						style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.LineHeight(1.5), style.TextColor(p.Muted))
				}
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					issID := iss.Id
					components.ActionButton(locales.BoardOpenDetail(), components.ButtonPrimary, p).Label("peek-open-detail").OnClick(func() {
						boardExtraMu.Lock()
						ex.kb.Overlay = InitialIssueOverlay()
						boardExtraMu.Unlock()
						w.selectBoardIssue(s, issID)
					})
					components.ActionButton(locales.BoardMoveInProgress(), components.ButtonSecondary, p).Label("peek-move-progress").OnClick(func() {
						w.MoveIssueStatus(s, issID, protocol.IssueStatusInProgress)
					})
				})
			})
		})
}

func (w *Workbench) renderBoardShortcutsModal(s *shell.Shell, p components.Palette) {
	ex := getBoardExtra(w)
	myui.Box().
		Label("shortcuts").
		Style(
			style.Position(style.Absolute),
			style.Top(72),
			style.Right(28),
			style.Width(320),
			style.Padding(14),
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
		).
		Children(func() {
			myui.Column().Style(style.Gap(6)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					myui.Text(locales.BoardBoardShortcuts()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
					components.IconButton("close", locales.CommonClose(), false, p).OnClick(func() {
						boardExtraMu.Lock()
						ex.kb.HelpOpen = false
						boardExtraMu.Unlock()
						s.Bump()
					})
				})
				for _, pair := range [][2]string{
					{"j / k", locales.BoardNextPreviousIssue()},
					{"h / l", locales.BoardMoveIssueLaneLeft()},
					{"Space / Enter", locales.BoardQuickPeekModal()},
					{"s + 1..6", locales.BoardOpenStatusMenu()},
					{"c / e / Esc", locales.BoardCreateEditClose()},
				} {
					myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween)).Children(func() {
						myui.Text(pair[0]).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Accent))
						myui.Text(pair[1]).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
					})
				}
			})
		})
}

func issueLiveStatusChip(s *shell.Shell, iss protocol.Issue, p components.Palette) (string, style.Color, style.Color, style.Color) {
	switch iss.Stage.State {
	case protocol.IssueStageKindWorking:
		return locales.CommonWorking(), p.InfoSoft, p.Water.Alpha(0.24), p.InfoInk
	case protocol.IssueStageKindAsking:
		return locales.CommonAsking(), p.WarnSoft, p.Wheat.Alpha(0.35), p.WarnInk
	case protocol.IssueStageKindStuck:
		return locales.BoardStuck(), p.BadSoft, p.Berry.Alpha(0.3), p.Berry
	default:
		return "", style.Transparent, style.Transparent, style.Transparent
	}
}

func issueCompactDate(iss protocol.Issue, board *protocol.BoardSlice) string {
	if iss.DueAt != nil && int64(*iss.DueAt) > 0 {
		return formatShortDay(int64(*iss.DueAt))
	}
	if iss.StartAt != nil && int64(*iss.StartAt) > 0 {
		return formatShortDay(int64(*iss.StartAt))
	}
	if board != nil {
		if summary, ok := board.BoardSummary.ByIssue[iss.Id]; ok && summary.Schedule != nil && summary.Schedule.EndMs > 0 {
			return formatShortDay(summary.Schedule.EndMs)
		}
	}
	return ""
}

func collectBoardRepos(issues []protocol.Issue) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, iss := range issues {
		if iss.Repo == nil || *iss.Repo == "" {
			continue
		}
		if _, ok := seen[*iss.Repo]; !ok {
			seen[*iss.Repo] = struct{}{}
			out = append(out, *iss.Repo)
		}
	}
	slices.Sort(out)
	return out
}

func filterBoardIssuesScoped(issues []protocol.Issue, query, scope, repoFilter string) []protocol.Issue {
	out := make([]protocol.Issue, 0, len(issues))
	for _, iss := range issues {
		if repoFilter != "" && (iss.Repo == nil || *iss.Repo != repoFilter) {
			continue
		}
		st := normalizeBoardStatus(iss.Status)
		switch scope {
		case "active":
			if st != protocol.IssueStatusTodo && st != protocol.IssueStatusInProgress && st != protocol.IssueStatusInReview {
				continue
			}
		case "backlog":
			if st != protocol.IssueStatusBacklog {
				continue
			}
		case "closed":
			if st != protocol.IssueStatusDone && st != protocol.IssueStatusCanceled {
				continue
			}
		}
		if query != "" {
			matches := strings.Contains(strings.ToLower(iss.Title), query) ||
				strings.Contains(strings.ToLower(iss.Description), query) ||
				strings.Contains(strings.ToLower(iss.Id), query) ||
				strings.Contains(fmt.Sprintf("#%d", iss.Number), query) ||
				(iss.Repo != nil && strings.Contains(strings.ToLower(*iss.Repo), query)) ||
				(iss.AssignedAgent != nil && strings.Contains(strings.ToLower(*iss.AssignedAgent), query))
			if !matches {
				for _, tg := range iss.Tags {
					if strings.Contains(strings.ToLower(tg), query) {
						matches = true
						break
					}
				}
			}
			if !matches {
				continue
			}
		}
		out = append(out, iss)
	}
	return out
}

func findIssueByID(issues []protocol.Issue, id protocol.IssueId) *protocol.Issue {
	for i := range issues {
		if issues[i].Id == id {
			return &issues[i]
		}
	}
	return nil
}

func formatShortDay(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("01-02")
}

func statusTone(st protocol.IssueStatus) components.TagTone {
	switch st {
	case protocol.IssueStatusDone:
		return components.TagToneOk
	case protocol.IssueStatusCanceled:
		return components.TagToneBad
	case protocol.IssueStatusInReview:
		return components.TagToneWait
	case protocol.IssueStatusInProgress, protocol.IssueStatusTodo:
		return components.TagToneInfo
	default:
		return components.TagToneNeutral
	}
}

func checkTone(st protocol.ProjectCheckStatus) components.TagTone {
	switch st {
	case protocol.ProjectCheckStatusPassed:
		return components.TagToneOk
	case protocol.ProjectCheckStatusFailed:
		return components.TagToneBad
	default:
		return components.TagToneWait
	}
}

func normalizeBoardStatus(st protocol.IssueStatus) protocol.IssueStatus {
	switch st {
	case protocol.IssueStatusBacklog, protocol.IssueStatusTodo, protocol.IssueStatusInProgress,
		protocol.IssueStatusInReview, protocol.IssueStatusDone, protocol.IssueStatusCanceled:
		return st
	case protocol.IssueStatus("queued"):
		return protocol.IssueStatusTodo
	default:
		return protocol.IssueStatusBacklog
	}
}

func boolLabel(v bool, t, f string) string {
	if v {
		return t
	}
	return f
}
