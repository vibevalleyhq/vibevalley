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

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type boardStatusColumn struct {
	Status  protocol.IssueStatus
	TitleZh string
	TitleEn string
	Tone    components.TagTone
}

var boardColumns = []boardStatusColumn{
	{Status: protocol.IssueStatusBacklog, TitleZh: "需求池", TitleEn: "Backlog", Tone: components.TagToneNeutral},
	{Status: protocol.IssueStatusTodo, TitleZh: "待办", TitleEn: "Todo", Tone: components.TagToneInfo},
	{Status: protocol.IssueStatusInProgress, TitleZh: "进行中", TitleEn: "In Progress", Tone: components.TagToneInfo},
	{Status: protocol.IssueStatusInReview, TitleZh: "待验收", TitleEn: "In Review", Tone: components.TagToneWait},
	{Status: protocol.IssueStatusDone, TitleZh: "已完成", TitleEn: "Done", Tone: components.TagToneOk},
	{Status: protocol.IssueStatusCanceled, TitleZh: "已取消", TitleEn: "Canceled", Tone: components.TagToneBad},
}

func boardColumnTitle(s *shell.Shell, col boardStatusColumn) string {
	return s.L(col.TitleZh, col.TitleEn)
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
	createOpen        bool
	createTitle       *myui.Signal[string]
	createDesc        *myui.Signal[string]
	editIssueID       protocol.IssueId
	editTitle         *myui.Signal[string]
	editDesc          *myui.Signal[string]
	editPriority      protocol.Priority
	bodyPreviewMode   bool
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
		createTitle:      myui.NewSignal(""),
		createDesc:       myui.NewSignal(""),
		editTitle:        myui.NewSignal(""),
		editDesc:         myui.NewSignal(""),
		editPriority:     protocol.PriorityMedium,
		commentDraft:     myui.NewSignal(""),
		kb:               BoardKeyboardState{Overlay: InitialIssueOverlay()},
		dragFSM:          InitialBoardDragFSM(),
		tasks:            kitcore.NewTaskGroup(context.Background()),
		commentsLoaded:   make(map[protocol.IssueId]bool),
		commentsLoading:  make(map[protocol.IssueId]bool),
		localComments:    make(map[protocol.IssueId][]boardCommentItem),
		localAttachments: make(map[protocol.IssueId][]boardAttachmentItem),
	}
	boardExtras[w] = ex
	return ex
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
	ex.statusNotice = s.L("已派发给编码角色执行", "Dispatched to coding agent")
	boardExtraMu.Unlock()
	s.Bump()
}

// AcceptReviewIssue marks an in_review issue as done and appends an acceptance record.
func (w *Workbench) AcceptReviewIssue(s *shell.Shell, iss protocol.Issue) {
	if s == nil || iss.Id == "" {
		return
	}
	w.MoveIssueStatus(s, iss.Id, protocol.IssueStatusDone)
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ex.localComments[iss.Id] = append(ex.localComments[iss.Id], boardCommentItem{
		Author: s.L("验收通过", "Accepted"),
		Text:   s.L("已确认交付并通过验收", "Accepted delivery and moved to Done"),
		At:     time.Now(),
	})
	ex.statusNotice = s.L("已通过验收", "Issue accepted")
	boardExtraMu.Unlock()
	s.Bump()
}

// RequestChangesOnIssue returns an in_review issue to in_progress and posts a review comment.
func (w *Workbench) RequestChangesOnIssue(s *shell.Shell, iss protocol.Issue, reason string) {
	if s == nil || iss.Id == "" {
		return
	}
	if strings.TrimSpace(reason) == "" {
		reason = s.L("请根据审阅意见补充修改后再次提交验收", "Please address review feedback and resubmit")
	}
	w.MoveIssueStatus(s, iss.Id, protocol.IssueStatusInProgress)
	_ = w.CommentOnBoardIssue(s, iss.Id, reason)
}

func (w *Workbench) selectBoardIssue(s *shell.Shell, issID protocol.IssueId) {
	w.mu.Lock()
	w.SelectedIssueID = issID
	w.mu.Unlock()
	if s != nil && s.Bridge != nil && issID != "" {
		for _, cand := range s.Bridge.Board().Issues {
			if cand.Id == issID {
				ex := getBoardExtra(w)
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
	w.ensureBoardCommentsLoaded(s, issID)
	if s != nil {
		s.Bump()
	}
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
		ex.statusNotice = s.L("创建失败: ", "Create failed: ") + err.Error()
	} else {
		ex.createOpen = false
		ex.createTitle.Set("")
		ex.createDesc.Set("")
		ex.statusNotice = s.L("工单已创建", "Issue created")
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
		ex.statusNotice = s.L("更新失败: ", "Update failed: ") + err.Error()
	} else {
		ex.statusNotice = s.L("已保存工单修改", "Issue updated")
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
		ex.statusNotice = s.L("删除失败: ", "Delete failed: ") + err.Error()
	} else {
		ex.statusNotice = s.L("已删除工单", "Issue deleted")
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
		ex.statusNotice = s.L("评论发送失败: ", "Comment failed: ") + err.Error()
	} else {
		ex.commentDraft.Set("")
		ex.localComments[id] = append(ex.localComments[id], boardCommentItem{
			Author: s.L("你", "You"),
			Text:   text,
			At:     time.Now(),
		})
		ex.statusNotice = s.L("评论已发送", "Comment posted")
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
		ex.statusNotice = s.L("AI 精修失败: ", "Refine failed: ") + err.Error()
	} else {
		ex.statusNotice = s.L("已触发 AI 精修", "Issue refined")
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
		ex.statusNotice = s.L("附件上传失败: ", "Upload failed: ") + err.Error()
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
	ex.statusNotice = s.L("附件已上传", "Attachment uploaded")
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
		s.Toasts.Push(time.Now(), s.L("新工单", "New Issue"), s.L("新建工单草稿已打开 (快捷键 C)", "New issue composer ready (shortcut C)"), components.TagToneInfo, 2500*time.Millisecond)
	}
	s.Bump()
}

func (w *Workbench) renderBoardView(s *shell.Shell) {
	p := s.Env.Palette
	board := s.Bridge.Board()
	if board == nil {
		board = &protocol.BoardSlice{}
	}

	w.mu.RLock()
	mode := w.BoardMode
	scope := w.BoardScope
	repoFilter := w.BoardRepoFilter
	filterOpen := w.BoardFilterOpen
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

	activeFilterCount := 0
	if scope != "all" {
		activeFilterCount++
	}
	if repoFilter != "" {
		activeFilterCount++
	}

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
			// Single clean 44px Papertrails toolbar matching live VDP issues-board-light.png.
			components.Toolbar(p, func() {
				myui.Box().Style(style.Width(216), style.NoShrink(true)).Children(func() {
					components.SearchField(w.BoardFilter, s.L("搜索工单", "Filter issues..."), p)
				})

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
						s.Bump()
					}).
					Children(func() {
						components.Icon("filter", 14, filterIconCol)
						myui.Text(s.L("筛选", "Filter")).Style(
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
			}, func() {
				segmentedTabs([]labeledSegment{
					{ID: "kanban", Display: s.L("看板", "Board"), TestLabel: "Kanban"},
					{ID: "list", Display: s.L("列表", "List"), TestLabel: "List"},
					{ID: "schedule", Display: s.L("甘特图", "Schedule"), TestLabel: "Schedule"},
					{ID: "calendar", Display: s.L("日历", "Calendar"), TestLabel: "Calendar"},
				}, mode, false, func(next string) {
					w.mu.Lock()
					w.BoardMode = next
					w.mu.Unlock()
					s.Bump()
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
						s.Bump()
					}).
					Children(func() {
						components.Icon("settings", 14, p.Muted)
						myui.Text(s.L("显示", "Display")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(400),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
					})

				components.IconButton("refresh", s.L("刷新工单", "Refresh board"), false, p).OnClick(func() {
					s.Bump()
				})
				components.IconButton("sidebarRight", s.L("切换分屏", "Toggle split pane"), s.SplitPaneOpen, p).OnClick(func() {
					s.SplitPaneOpen = !s.SplitPaneOpen
					s.Bump()
				})

				components.ActionButtonWithIcon("add", s.L("新工单", "New Issue"), components.ButtonPrimary, p).OnClick(func() {
					w.triggerNewIssue(s)
				})
			})

			if filterOpen {
				w.renderBoardFilterBar(s, p, board, scope, repoFilter)
			}

			ex := getBoardExtra(w)
			boardExtraMu.Lock()
			createOpen := ex.createOpen
			boardExtraMu.Unlock()
			if createOpen {
				w.renderBoardCreateBar(s, p, repoFilter)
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

			// Centered Issue Detail Modal overlay (matches legacy IssuePeekModal: never squeezes the board).
			if selectedID != "" && drag.Phase == DragIdle {
				if iss := findIssueByID(board.Issues, selectedID); iss != nil {
					w.renderIssueDetailModal(s, p, board, filtered, iss)
				}
			}

			// Quick-Peek modal (Space/Enter) & Keyboard Shortcuts help (?) — hidden at rest so board.png stays 1:1.
			boardExtraMu.Lock()
			overlay := EffectiveIssueOverlay(ex.kb.Overlay, s.SubRoute, repoFilter, selectedID)
			helpOpen := ex.kb.HelpOpen
			boardExtraMu.Unlock()
			if overlay.Kind == OverlayPeeking && selectedID == "" {
				if peekIss := findIssueByID(board.Issues, overlay.IssueID); peekIss != nil {
					w.renderIssuePeekModal(s, p, peekIss)
				}
			}
			if helpOpen {
				w.renderBoardShortcutsModal(s, p)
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
				{ID: "all", Display: s.L("全部", "All"), TestLabel: "Scope All"},
				{ID: "active", Display: s.L("活跃", "Active"), TestLabel: "Scope Active"},
				{ID: "backlog", Display: s.L("需求池", "Backlog"), TestLabel: "Scope Backlog"},
				{ID: "closed", Display: s.L("已结束", "Closed"), TestLabel: "Scope Closed"},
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
							style.FontSize(11.5),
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
	phaseText := s.L("拖拽中", "Dragging")
	if drag.Phase == DragDropTarget {
		phaseText = fmt.Sprintf("%s: %s", s.L("释放目标", "Drop target"), issueStatusLabel(s, drag.HoverStatus))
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
				myui.Text(fmt.Sprintf("%s · %s (%s)", phaseText, drag.IssueID, issueStatusLabel(s, drag.FromStatus))).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.WarnInk),
				)
			})
			components.ActionButton(s.L("取消拖拽", "Cancel Drag"), components.ButtonSecondary, p).OnClick(func() {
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
		Label("drop-placeholder-" + string(col.Status)).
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
						myui.Text(fmt.Sprintf("#%d", dragged.Number)).Style(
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
					style.TextColor(p.Leaf),
					style.NoWrap(true),
				)
			})
			myui.Text(dragged.Title).Style(
				style.Width(style.Percent(100)),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(500),
				style.LineHeight(1.46),
				style.TextColor(p.Ink.Alpha(0.55)),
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
											components.ActionButton("Hover "+col.TitleEn, components.ButtonGhost, p).OnClick(func() {
												w.HoverIssueDrag(s, colStatus)
											})
											components.ActionButton("Drop "+col.TitleEn, components.ButtonPrimary, p).OnClick(func() {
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
													s.L(col.TitleZh+"还是空的", col.TitleEn+" is empty"),
													s.L("选好仓库和角色就能派发，或由外部 Agent 认领推进。", "Pick a repo and agent to dispatch, or let an external agent claim it."),
													s.L("新工单", "New Issue"),
													"C",
													func() { w.triggerNewIssue(s) },
													p,
												)
											} else {
												myui.Row().Style(style.Width(style.Percent(100)), style.PaddingY(32), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
													myui.Box().Style(style.Width(32), style.Height(1), style.Radius(999), style.Background(p.Line))
												})
											}
										}
										renderedBeforeGhost := false
										for i := range colIssues {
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
										if showLaneEndGhost && !renderedBeforeGhost {
											renderBoardDropGhost(s, p, col, draggedIss)
										}
									})
								})
							})
					}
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
					myui.Text(fmt.Sprintf("#%d", iss.Number)).Style(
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
				previewLabel := s.L("媒体预览", "Media Preview")
				if summary.Preview.IsCompare {
					previewLabel = s.L("对比预览", "Compare Preview")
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
							s.L("没有匹配的工单", "No matching issues"),
							s.L("调整搜索词或筛选条件，或新建一张工单。", "Adjust search or filters, or create a new issue."),
							s.L("新工单", "New Issue"),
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
									style.FontSize(12.5),
									style.FontWeight(500),
									style.TextColor(p.Ink),
								)
								countPill(len(colIssues), p)
							})
							myui.Column().Style(
								style.Width(style.Percent(100)),
								style.Radius(10),
								style.Background(p.Card),
								style.BorderWidth(1),
								style.BorderColor(p.ShellBorder),
								style.Overflow(style.Clip),
							).Children(func() {
								for i, iss := range colIssues {
									if i > 0 {
										components.Divider(p)
									}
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
											myui.Text(fmt.Sprintf("#%d", iss.Number)).Style(
												style.Width(36),
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11.5),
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
				myui.Text(s.L("甘特图与排期", "Schedule Timeline")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13.5),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				components.PillBadge(fmt.Sprintf("%d %s", len(sched.Scheduled), s.L("已排期", "scheduled")), p)
				components.PillBadge(fmt.Sprintf("%d %s", len(sched.UnscheduledIds), s.L("未排期", "unscheduled")), p)
			})

			// Date scale header
			myui.Row().Style(style.Width(style.Percent(100)), style.PaddingX(12), style.Align(style.Center), style.Gap(12)).Children(func() {
				myui.Box().Style(style.Width(240 + 80))
				myui.Row().Style(style.Grow(1), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(formatShortDay(winStart)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
					myui.Text(formatShortDay(midMs)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
					myui.Text(s.L("今天 ", "Today ") + formatShortDay(nowMs)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Accent))
					myui.Text(formatShortDay(winEnd)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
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
							s.L("当前排期为空", "No scheduled issues"),
							s.L("给工单加上开始或截止日期后会自动出现在时间线上。", "Add start or due dates to place issues on the timeline."),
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
	dateText := s.L("未排期", "Unscheduled")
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
			style.Radius(10),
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
			myui.Text(fmt.Sprintf("#%d %s", iss.Number, iss.Title)).Style(
				style.Width(240),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.NoWrap(true),
			)
			components.Tag(issueStatusLabel(s, iss.Status), statusTone(iss.Status), p)
			myui.Row().Style(style.Grow(1), style.Height(10), style.Radius(5), style.Background(p.Well), style.Align(style.Center)).Children(func() {
				if leftPct > 0 {
					myui.Box().Style(style.Width(style.Percent(leftPct)), style.Height(10))
				}
				myui.Box().Style(style.Width(style.Percent(widthPct)), style.Height(8), style.Radius(4), style.Background(barColor))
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
				myui.Text(s.L("工单日历", "Issue Calendar")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13.5),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				components.PillBadge(fmt.Sprintf("%d %s", len(dayKeys), s.L("天有排期", "scheduled days")), p)
			})

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					if len(dayKeys) == 0 && len(unscheduled) == 0 {
						components.EmptyCard(s.L("日历暂无排期工单", "Calendar is empty"), "", "", "", nil, p)
						return
					}
					for _, dk := range dayKeys {
						dayIssues := byDay[dk]
						myui.Column().Style(
							style.Width(style.Percent(100)),
							style.Padding(12),
							style.Gap(8),
							style.Radius(10),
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
									style.Radius(8),
									style.Background(p.Card),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Cursor(style.CursorPointer),
								).OnClick(func() {
									w.selectBoardIssue(s, issID)
								}).Children(func() {
									statusMark(normalizeBoardStatus(iss.Status), 13, p)
									myui.Text(fmt.Sprintf("#%d %s", iss.Number, iss.Title)).Style(
										style.Grow(1),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12.5),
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
						myui.Text(fmt.Sprintf("%s (%d)", s.L("未设置日期的工单", "Unscheduled issues"), len(unscheduled))).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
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
	board *protocol.BoardSlice,
	filtered []protocol.Issue,
	iss *protocol.Issue,
) {
	closeModal := func() {
		w.mu.Lock()
		w.SelectedIssueID = ""
		w.mu.Unlock()
		s.Bump()
	}

	// Compute prev/next issue position within the current filtered board list.
	posIdx := -1
	for i := range filtered {
		if filtered[i].Id == iss.Id {
			posIdx = i
			break
		}
	}

	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if ex.editIssueID != iss.Id {
		ex.editIssueID = iss.Id
		ex.editPriority = iss.Priority
		ex.confirmDeleteID = ""
	}
	editPrio := ex.editPriority
	confirmDel := ex.confirmDeleteID == iss.Id
	notice := ex.statusNotice
	statusMenuOpen := ex.kb.StatusMenuOpen
	bodyPreview := ex.bodyPreviewMode
	localComments := append([]boardCommentItem(nil), ex.localComments[iss.Id]...)
	localAtts := append([]boardAttachmentItem(nil), ex.localAttachments[iss.Id]...)
	boardExtraMu.Unlock()

	// Collect sub-issues & reverse blockers for the properties sidebar.
	var subIssues []protocol.Issue
	var blocksIssues []protocol.Issue
	if board != nil {
		for _, other := range board.Issues {
			if other.Parent != nil && *other.Parent == iss.Id {
				subIssues = append(subIssues, other)
			}
			if slices.Contains(other.BlockedBy, iss.Id) {
				blocksIssues = append(blocksIssues, other)
			}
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
			style.ZIndex(900),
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
					style.Radius(12),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 36, Color: p.Float}),
					style.Overflow(style.Clip),
				).
				Children(func() {
					// 44px Modal Top Bar: #Number + Status pill on left; Prev/Next + Drag + Close on right.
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
								myui.Text(fmt.Sprintf("#%d", iss.Number)).Style(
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
									components.IconButton("back", s.L("上一条工单", "Previous Issue"), false, p).
										Label("issue-modal-prev").
										OnClick(func() {
											if prevIdx >= 0 {
												w.selectBoardIssue(s, filtered[prevIdx].Id)
											}
										})
									myui.Text(fmt.Sprintf("%d/%d", posIdx+1, len(filtered))).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(11),
										style.TextColor(p.Faint),
										style.PaddingX(4),
									)
									components.IconButton("next", s.L("下一条工单", "Next Issue"), false, p).
										Label("issue-modal-next").
										OnClick(func() {
											if nextIdx < len(filtered) {
												w.selectBoardIssue(s, filtered[nextIdx].Id)
											}
										})
								}
								issID := iss.Id
								issStatus := iss.Status
								components.IconButton("moveUp", "Drag "+iss.Id, false, p).OnClick(func() {
									w.BeginIssueDrag(s, issID, issStatus)
								})
								components.IconButton("close", s.L("关闭详情", "Close Issue Detail"), false, p).OnClick(closeModal)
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
													style.FontSize(11.5),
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

											// Acceptance progress bar
											if iss.Acceptance != nil && iss.Acceptance.Total > 0 {
												acc := iss.Acceptance
												pct := float32(acc.Passed) / float32(acc.Total) * 100.0
												myui.Column().Label("issue-acceptance-progress").Style(
													style.Gap(6),
													style.Padding(12),
													style.Radius(8),
													style.Background(p.Well),
												).Children(func() {
													myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
														myui.Text(s.L("验收进度", "Acceptance")).Style(
															style.Font(components.DefaultTypography.Sans),
															style.FontSize(11.5),
															style.FontWeight(500),
															style.TextColor(p.Ink),
														)
														myui.Text(fmt.Sprintf("%d/%d", acc.Passed, acc.Total)).Style(
															style.Font(components.DefaultTypography.Mono),
															style.FontSize(11),
															style.TextColor(p.Muted),
														)
													})
													myui.Box().Style(style.Width(style.Percent(100)), style.Height(6), style.Radius(3), style.Background(p.Line)).Children(func() {
														myui.Box().Style(style.Width(style.Percent(pct)), style.Height(6), style.Radius(3), style.Background(p.Accent))
													})
												})
											}

											// Open Findings
											if len(iss.Findings) > 0 {
												myui.Column().Label("issue-findings").Style(style.Gap(6)).Children(func() {
													myui.Text(fmt.Sprintf("%s (%d)", s.L("审阅发现", "Findings"), len(iss.Findings))).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(11.5),
														style.FontWeight(500),
														style.TextColor(p.Muted),
													)
													for _, f := range iss.Findings {
														tone := components.TagToneBad
														if f.Resolved {
															tone = components.TagToneOk
														}
														myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
															components.Tag(boolLabel(f.Resolved, s.L("已解决", "resolved"), s.L("待处理", "open")), tone, p)
															myui.Text(f.Text).Style(
																style.Font(components.DefaultTypography.Sans),
																style.FontSize(12),
																style.TextColor(p.Ink),
															)
														})
													}
												})
											}

											// Open Questions
											if len(iss.Questions) > 0 {
												myui.Column().Label("issue-questions").Style(style.Gap(6)).Children(func() {
													myui.Text(fmt.Sprintf("%s (%d)", s.L("待确认问题", "Questions"), len(iss.Questions))).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(11.5),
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

											// Delivery Evidence & Pull Request
											if iss.DeliveryEvidence != nil || iss.PullRequest != nil {
												myui.Column().Label("issue-delivery-evidence").Style(style.Gap(6)).Children(func() {
													myui.Text(s.L("交付证据", "Delivery Evidence")).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(11.5),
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

											components.Divider(p)

											// Inline CRDT/Markdown Body Editor (View/Edit toggle + interactive checklist items -> issue.update)
											myui.Column().Label("issue-edit-form").Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
												myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
													myui.Text(s.L("正文与检查清单 (Markdown)", "Body & Checklist (Markdown)")).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(11.5),
														style.FontWeight(500),
														style.TextColor(p.Muted),
													)
													modeLbl := s.L("预览", "Preview")
													if bodyPreview {
														modeLbl = s.L("编辑", "Edit")
													}
													components.ActionButton(modeLbl, components.ButtonGhost, p).Label("issue-body-mode-toggle").OnClick(func() {
														boardExtraMu.Lock()
														ex.bodyPreviewMode = !ex.bodyPreviewMode
														boardExtraMu.Unlock()
														s.Bump()
													})
												})

												if bodyPreview {
													previewBody := ex.editDesc.Get()
													if strings.TrimSpace(previewBody) == "" {
														previewBody = s.L("（暂无正文）", "(No description)")
													}
													myui.Box().Label("issue-body-preview").Style(
														style.Width(style.Percent(100)),
														style.Padding(10),
														style.Radius(8),
														style.Background(p.Side),
														style.BorderWidth(1),
														style.BorderColor(p.Line),
													).Children(func() {
														myui.Text(previewBody).Style(
															style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.LineHeight(1.5), style.TextColor(p.Ink))
													})
												} else {
													titleIn := myui.TextInput(ex.editTitle)
													titleIn.Placeholder(s.L("工单标题...", "Issue title..."))
													titleIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12.5))
													descIn := myui.TextInput(ex.editDesc)
													descIn.Placeholder(s.L("支持 - [ ] 检查项...", "Markdown body (supports - [ ] checklists)..."))
													descIn.Style(style.Width(style.Percent(100)), style.Height(64), style.FontSize(12.5))
												}

												// Interactive markdown checklist items persisted via issue.update
												checklist := ParseMarkdownChecklist(ex.editDesc.Get())
												if len(checklist) > 0 {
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

												myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
													issID := iss.Id
													issNum := iss.Number
													components.ActionButton(s.L("保存修改", "Save"), components.ButtonPrimary, p).Label("issue-save-update").OnClick(func() {
														_ = w.UpdateBoardIssue(s, issID, ex.editTitle.Get(), ex.editDesc.Get(), editPrio)
													})
													components.ActionButton(s.L("AI 精修", "Refine"), components.ButtonSecondary, p).Label("issue-refine").OnClick(func() {
														_ = w.RefineBoardIssue(s, issID, ex.editDesc.Get())
													})
													components.ActionButtonWithIcon("attach", s.L("上传附件", "Attach"), components.ButtonSecondary, p).Label("issue-attach").OnClick(func() {
														if s.PickFilesAsync(s.L("选择工单附件", "Attach Files"), true, func(paths []string) {
															w.attachPickedIssueFiles(s, issID, paths)
														}) {
															return
														}
														noteBody := fmt.Sprintf("# Issue #%d\n%s\n", issNum, ex.editTitle.Get())
														_ = w.AttachIssueFile(s, issID, fmt.Sprintf("issue-%d-note.md", issNum), "text/markdown", []byte(noteBody))
													})
												})
											})

											// Attachments Strip
											if len(localAtts) > 0 {
												myui.Row().Label("issue-attachments-strip").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
													for _, att := range localAtts {
														softChip(att.Name, p.Side, p.Line, p.Ink, "attach", p.Muted)
													}
												})
											}

											components.Divider(p)

											// Unified Activity + Comment + Execution Trajectory Timeline
											myui.Column().Label("issue-activity-timeline").Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
												myui.Text(s.L("执行轨迹与评论时间线", "Activity, Trajectory & Comments")).Style(
													style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted))
												if sessSlice := s.Bridge.Sessions(); sessSlice != nil {
													for _, sess := range sessSlice.Sessions {
														if sid, ok := sess.IssueId(); ok && protocol.IssueId(sid) == iss.Id {
															myui.Row().Style(
																style.Width(style.Percent(100)),
																style.Padding(6, 8, 6, 8),
																style.Gap(6),
																style.Align(style.Center),
																style.Radius(6),
																style.Background(p.Side),
															).Children(func() {
																components.StatusDot(6, p.Water)
																myui.Text(fmt.Sprintf("%s · %s (%s)", sess.Name, sess.Runtime, sess.Phase.Tag)).Style(
																	style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Ink))
															})
														}
													}
												}
												for _, cm := range localComments {
													myui.Column().Style(
														style.Width(style.Percent(100)),
														style.Padding(8, 10, 8, 10),
														style.Gap(2),
														style.Radius(6),
														style.Background(p.Side),
													).Children(func() {
														myui.Text(cm.Author).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
														myui.Text(cm.Text).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(p.Ink))
													})
												}
											})

											// Comment composer + Voice Dictate hook -> issue.comment.create
											myui.Column().Label("issue-comment-form").Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
												myui.Row().Style(style.Gap(6), style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
													issID := iss.Id
													cIn := myui.TextInput(ex.commentDraft)
													cIn.Placeholder(s.L("写下评审意见或进展...", "Write a comment..."))
													cIn.Style(style.Grow(1), style.Height(30), style.FontSize(12))
													voiceActive := s.Voice != nil && s.Voice.Snapshot().Active
													components.IconButton("record", s.L("语音听写", "Voice Dictate"), voiceActive, p).Label("issue-voice-dictate").OnClick(func() {
														if s.Voice != nil {
															if s.Voice.Snapshot().Active {
																s.Voice.StopCall()
															} else {
																s.Voice.StartCall("issue-dictate-" + string(issID))
															}
														}
														s.Bump()
													})
													components.ActionButton(s.L("发送", "Post"), components.ButtonSecondary, p).Label("issue-comment-send").OnClick(func() {
														_ = w.CommentOnBoardIssue(s, issID, ex.commentDraft.Get())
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
										myui.Column().Style(style.Gap(14), style.Width(style.Percent(100))).Children(func() {
											// Action bar: Accept / Request Changes (in_review) or Dispatch to Agent (backlog/todo)
											normStatus := normalizeBoardStatus(iss.Status)
											myui.Row().Label("issue-review-dispatch-bar").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
												issCopy := *iss
												if normStatus == protocol.IssueStatusInReview {
													components.ActionButton(s.L("验收通过", "Accept"), components.ButtonPrimary, p).Label("issue-accept").OnClick(func() {
														w.AcceptReviewIssue(s, issCopy)
													})
													components.ActionButton(s.L("打回修改", "Request Changes"), components.ButtonSecondary, p).Label("issue-request-changes").OnClick(func() {
														w.RequestChangesOnIssue(s, issCopy, ex.commentDraft.Get())
													})
												} else if normStatus == protocol.IssueStatusTodo || normStatus == protocol.IssueStatusBacklog {
													components.ActionButton(s.L("派发给角色", "Dispatch to Agent"), components.ButtonPrimary, p).Label("issue-dispatch-agent").OnClick(func() {
														w.DispatchIssueToAgent(s, issCopy)
													})
												}
												components.ActionButton(s.L("状态菜单 (S)", "Status (S)"), components.ButtonGhost, p).Label("todo-status").OnClick(func() {
													boardExtraMu.Lock()
													ex.kb.FocusedID = issCopy.Id
													ex.kb.StatusMenuOpen = !ex.kb.StatusMenuOpen
													boardExtraMu.Unlock()
													s.Bump()
												})
											})

											// Searchable / numbered status menu (toggled by S key or button)
											if statusMenuOpen {
												offered := OfferedStatusMoves(*iss)
												myui.Column().Label("todo-status-search").Style(
													style.Padding(8),
													style.Gap(4),
													style.Radius(8),
													style.Background(p.Page),
													style.BorderWidth(1),
													style.BorderColor(p.Line),
												).Children(func() {
													myui.Text(s.L("选择目标状态 (1-6 / Esc)", "Pick target status (1-6 / Esc)")).Style(
														style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
													myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
														for idx, stOpt := range offered {
															target := stOpt
															issID := iss.Id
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
												myui.Text(s.L("流转状态", "Move Status")).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(11.5),
													style.FontWeight(500),
													style.TextColor(p.Muted),
												)
												myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
													limit := min(len(moves), 3)
													for i := range limit {
														mv := moves[i]
														target := mv.To
														issID := iss.Id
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
													myui.Text(s.L("优先级", "Priority")).Style(
														style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted))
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
																s.Bump()
															})
													}
												})
											})

											// Owner / Tags
											if iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
												myui.Column().Style(style.Gap(4)).Children(func() {
													myui.Text(s.L("负责人", "Assignee")).Style(
														style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted))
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
													myui.Text(s.L("标签", "Tags")).Style(
														style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted))
													myui.Row().Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
														for _, tg := range iss.Tags {
															softChip(tg, p.TagNeutralBg, p.TagNeutralBorder, p.Muted, "", p.Muted)
														}
													})
												})
											}

											if iss.BodyNoteId != "" {
												noteID := iss.BodyNoteId
												components.ActionButtonWithIcon("notes", s.L("打开关联笔记", "Open Body Note"), components.ButtonSecondary, p).OnClick(func() {
													closeModal()
													s.Navigate("/notes/" + noteID)
												})
											}

											// Sub-issues & Dependency Links
											if len(iss.BlockedBy) > 0 || len(blocksIssues) > 0 || len(subIssues) > 0 {
												components.Divider(p)
												myui.Column().Label("issue-dependencies").Style(style.Gap(6)).Children(func() {
													myui.Text(s.L("依赖与子工单", "Sub-issues & Dependencies")).Style(
														style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted))
													if len(iss.BlockedBy) > 0 {
														myui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
															myui.Text(s.L("受阻于:", "Blocked by:")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Berry))
															for _, bid := range iss.BlockedBy {
																targetID := bid
																lbl := string(bid)
																if bIss := findIssueByID(board.Issues, bid); bIss != nil {
																	lbl = fmt.Sprintf("#%d %s", bIss.Number, truncateDisplayCols(bIss.Title, 18))
																}
																components.ActionButton(lbl, components.ButtonGhost, p).Label("dep-blockedby-"+string(targetID)).OnClick(func() {
																	w.selectBoardIssue(s, targetID)
																})
															}
														})
													}
													if len(blocksIssues) > 0 {
														myui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
															myui.Text(s.L("阻塞:", "Blocks:")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.WarnInk))
															for _, blk := range blocksIssues {
																targetID := blk.Id
																components.ActionButton(fmt.Sprintf("#%d", blk.Number), components.ButtonGhost, p).Label("dep-blocks-"+string(targetID)).OnClick(func() {
																	w.selectBoardIssue(s, targetID)
																})
															}
														})
													}
													if len(subIssues) > 0 {
														myui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
															myui.Text(s.L("子工单:", "Sub-issues:")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
															for _, sub := range subIssues {
																targetID := sub.Id
																components.ActionButton(fmt.Sprintf("#%d", sub.Number), components.ButtonGhost, p).Label("dep-sub-"+string(targetID)).OnClick(func() {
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
												issID := iss.Id
												if confirmDel {
													components.ActionButton(s.L("确认删除", "Confirm Delete"), components.ButtonDanger, p).Label("issue-delete-confirm").OnClick(func() {
														_ = w.DeleteBoardIssue(s, issID)
													})
													components.ActionButton(s.L("取消", "Cancel"), components.ButtonGhost, p).OnClick(func() {
														boardExtraMu.Lock()
														ex.confirmDeleteID = ""
														boardExtraMu.Unlock()
														s.Bump()
													})
												} else {
													components.ActionButton(s.L("删除工单", "Delete Issue"), components.ButtonGhost, p).Label("issue-delete").OnClick(func() {
														boardExtraMu.Lock()
														ex.confirmDeleteID = issID
														boardExtraMu.Unlock()
														s.Bump()
													})
												}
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
			tIn.Placeholder(s.L("输入新工单标题...", "New issue title..."))
			tIn.Style(style.Width(280), style.Height(28), style.FontSize(12.5))
			dIn := myui.TextInput(ex.createDesc)
			dIn.Placeholder(s.L("可选描述...", "Optional description..."))
			dIn.Style(style.Grow(1), style.Height(28), style.FontSize(12.5))
			components.ActionButton(s.L("创建工单", "Create"), components.ButtonPrimary, p).Label("board-create-submit").OnClick(func() {
				_ = w.CreateBoardIssue(s, ex.createTitle.Get(), ex.createDesc.Get(), repoFilter, protocol.PriorityMedium)
			})
			components.ActionButton(s.L("取消", "Cancel"), components.ButtonGhost, p).OnClick(func() {
				boardExtraMu.Lock()
				ex.createOpen = false
				boardExtraMu.Unlock()
				s.Bump()
			})
		})
}

func (w *Workbench) renderIssuePeekModal(s *shell.Shell, p components.Palette, iss *protocol.Issue) {
	ex := getBoardExtra(w)
	myui.Box().
		Label("issue-peek-modal").
		Style(
			style.Position(style.Absolute),
			style.Top(72),
			style.Right(28),
			style.Width(420),
			style.Padding(16),
			style.Radius(12),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: style.RGBA(0x1C, 0x19, 0x17, 0.14)}),
		).
		Children(func() {
			myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					myui.Text(fmt.Sprintf("#%d · %s", iss.Number, issueStatusLabel(s, iss.Status))).Style(
						style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Muted))
					components.IconButton("close", s.L("关闭预览 (Esc)", "Close Peek (Esc)"), false, p).Label("peek-close").OnClick(func() {
						boardExtraMu.Lock()
						ex.kb.Overlay = IssueOverlayTransition(ex.kb.Overlay, IssueOverlayEvent{Kind: "dismiss"})
						boardExtraMu.Unlock()
						s.Bump()
					})
				})
				myui.Text(iss.Title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(15), style.FontWeight(600), style.TextColor(p.Ink))
				if strings.TrimSpace(iss.Description) != "" {
					myui.Text(truncateDisplayCols(iss.Description, 140)).Style(
						style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.LineHeight(1.5), style.TextColor(p.Muted))
				}
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					issID := iss.Id
					components.ActionButton(s.L("打开详情", "Open Detail"), components.ButtonPrimary, p).Label("peek-open-detail").OnClick(func() {
						boardExtraMu.Lock()
						ex.kb.Overlay = InitialIssueOverlay()
						boardExtraMu.Unlock()
						w.selectBoardIssue(s, issID)
					})
					components.ActionButton(s.L("移至进行中", "Move In Progress"), components.ButtonSecondary, p).Label("peek-move-progress").OnClick(func() {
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
			style.Radius(10),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
		).
		Children(func() {
			myui.Column().Style(style.Gap(6)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					myui.Text(s.L("工单快捷键", "Board Shortcuts")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
					components.IconButton("close", s.L("关闭", "Close"), false, p).OnClick(func() {
						boardExtraMu.Lock()
						ex.kb.HelpOpen = false
						boardExtraMu.Unlock()
						s.Bump()
					})
				})
				for _, pair := range [][2]string{
					{"j / k", s.L("下一个 / 上一个工单", "Next / previous issue")},
					{"h / l", s.L("左移 / 右移泳道", "Move issue lane left / right")},
					{"Space / Enter", s.L("快速预览 (Peek)", "Quick peek modal")},
					{"s + 1..6", s.L("切换状态菜单", "Open status menu")},
					{"c / e / Esc", s.L("新建 / 编辑 / 关闭", "Create / Edit / Close")},
				} {
					myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween)).Children(func() {
						myui.Text(pair[0]).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Accent))
						myui.Text(pair[1]).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
					})
				}
			})
		})
}

func issueLiveStatusChip(s *shell.Shell, iss protocol.Issue, p components.Palette) (string, style.Color, style.Color, style.Color) {
	switch iss.Stage.State {
	case protocol.IssueStageKindWorking:
		return s.L("执行中", "Working"), p.InfoSoft, p.Water.Alpha(0.24), p.InfoInk
	case protocol.IssueStageKindAsking:
		return s.L("等你拍板", "Asking"), p.WarnSoft, p.Wheat.Alpha(0.35), p.WarnInk
	case protocol.IssueStageKindStuck:
		return s.L("受阻", "Stuck"), p.BadSoft, p.Berry.Alpha(0.3), p.Berry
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
