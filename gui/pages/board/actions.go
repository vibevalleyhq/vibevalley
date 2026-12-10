package board

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// HandleBoardKeyInput processes keyboard navigation & action shortcuts (j/k, h/l, c, Space/Enter, e, s, p, 1..6, ?, Cmd+Z, Esc).
func (pg *Page) HandleBoardKeyInput(s *shell.Shell, key string) BoardKeyResult {
	if s == nil || s.Bridge == nil {
		return BoardKeyResult{}
	}
	if strings.EqualFold(strings.TrimSpace(key), "cmd+z") {
		return BoardKeyResult{Handled: pg.UndoLastBoardAction(s)}
	}
	board := s.Bridge.Board()
	issues := pg.effectiveBoardIssues(board)
	ex := pg.ensureExtra()

	pg.mu.RLock()
	selID := pg.SelectedIssueID
	pg.mu.RUnlock()

	pg.extraMu.Lock()
	if ex.kb.FocusedID == "" {
		ex.kb.FocusedID = selID
	}
	res := HandleBoardKey(&ex.kb, issues, key)
	ux := ensureBoardUXLocked(ex)
	if ex.kb.FocusedID != "" {
		ux.lastActiveIssueID = ex.kb.FocusedID
	}
	clearSelected := false
	if res.OpenCreate {
		ex.createOpen = true
	} else if ex.kb.Overlay.Kind == OverlayNone && strings.EqualFold(strings.TrimSpace(key), "escape") {
		ex.createOpen = false
		clearSelected = true
	}
	focusedID := ex.kb.FocusedID
	helpOpen := ex.kb.HelpOpen
	statusOpen := ex.kb.StatusMenuOpen
	pg.extraMu.Unlock()

	if clearSelected {
		pg.mu.Lock()
		if pg.SelectedIssueID != "" {
			pg.SelectedIssueID = ""
			res.Handled = true
		}
		pg.mu.Unlock()
	}
	if ex.helpOpenSig != nil {
		ex.helpOpenSig.Set(helpOpen)
	}
	if ex.statusMenuOpenSig != nil {
		ex.statusMenuOpenSig.Set(statusOpen)
	}

	if res.OpenDetail && focusedID != "" {
		pg.SelectIssue(s, focusedID)
	}
	if res.PriorityIssueID != "" && res.NewPriority != "" {
		pg.SetIssuePriorityOptimistic(s, res.PriorityIssueID, res.NewPriority)
	}
	if res.MovedIssueID != "" && res.MoveToStatus != "" {
		pg.MoveIssueStatus(s, res.MovedIssueID, res.MoveToStatus)
	}
	if res.Handled {
		ex.bumpChrome(s)
		s.Bump()
	}
	return res
}

// ToggleIssueChecklistItem flips the idx-th markdown checkbox in the selected issue's description and persists via issue.update.
func (pg *Page) ToggleIssueChecklistItem(s *shell.Shell, iss protocol.Issue, idx int) bool {
	ex := pg.ensureExtra()
	curBody := ex.editDesc.Peek()
	pg.extraMu.Lock()
	if ex.editIssueID != iss.Id || curBody == "" {
		curBody = iss.Description
	}
	updated, ok := ToggleMarkdownChecklistLine(curBody, idx)
	if ok {
		ex.editIssueID = iss.Id
	}
	pg.extraMu.Unlock()
	if !ok {
		return false
	}
	ex.editDesc.Set(updated)
	_ = pg.updateBoardIssueOptimistic(s, iss.Id, iss.Title, updated, iss.Priority)
	return true
}

// DispatchIssueToAgent moves a backlog/todo issue into in_progress with an agent assignment hint.
func (pg *Page) DispatchIssueToAgent(s *shell.Shell, iss protocol.Issue) {
	if s == nil || iss.Id == "" {
		return
	}
	pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusInProgress)
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ex.statusNotice = locales.BoardDispatchedToCodingAgent()
	pg.extraMu.Unlock()
	s.Bump()
}

// AcceptReviewIssue approves an in_review issue via issue.review (pass=true) -> done.
func (pg *Page) AcceptReviewIssue(s *shell.Shell, iss protocol.Issue) {
	if s == nil || iss.Id == "" {
		return
	}
	if s.Bridge != nil {
		_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueReview.Op(), protocol.IssueReviewInput{
			Id:   string(iss.Id),
			Pass: true,
		})
		if err != nil {
			pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusDone)
		}
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ex.localComments[iss.Id] = append(ex.localComments[iss.Id], boardCommentItem{
		Author: locales.BoardAccepted(),
		Text:   locales.BoardAcceptedDeliveryAndMoved(),
		At:     time.Now(),
	})
	delete(ex.timelineByIssue, iss.Id)
	ex.statusNotice = locales.BoardIssueAccepted()
	pg.extraMu.Unlock()
	pg.ensureBoardIssueDetailsLoaded(s, iss.Id)
	ex.bumpModalMeta(s)
}

// RequestChangesOnIssue returns an in_review issue to in_progress via issue.review (pass=false) and posts feedback.
func (pg *Page) RequestChangesOnIssue(s *shell.Shell, iss protocol.Issue, reason string) {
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
	_ = pg.CommentOnBoardIssue(s, iss.Id, trimmed)
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	delete(ex.timelineByIssue, iss.Id)
	pg.extraMu.Unlock()
	pg.ensureBoardIssueDetailsLoaded(s, iss.Id)
	ex.bumpModalMeta(s)
}

// SelectIssue selects an issue on the Board, populates edit buffers, resets modal scroll, and loads details/comments.
func (pg *Page) SelectIssue(s *shell.Shell, issID protocol.IssueId) {
	pg.mu.Lock()
	prevID := pg.SelectedIssueID
	pg.SelectedIssueID = issID
	pg.mu.Unlock()
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ex.splitOpen = false
	ux := ensureBoardUXLocked(ex)
	if issID != "" {
		ex.kb.FocusedID = issID
		ux.lastActiveIssueID = issID
	}
	pg.extraMu.Unlock()
	if s != nil && issID != prevID {
		s.ScrollState("board:modal:left").ScrollTo(0, 0)
		s.ScrollState("board:modal:right").ScrollTo(0, 0)
	}
	if s != nil && s.Bridge != nil && issID != "" {
		if board := s.Bridge.Board(); board != nil {
			for _, cand := range pg.effectiveBoardIssues(board) {
				if cand.Id == issID {
					syncDrafts := false
					pg.extraMu.Lock()
					if ex.editIssueID != cand.Id {
						ex.editIssueID = cand.Id
						ex.editPriority = cand.Priority
						ex.confirmDeleteID = ""
						syncDrafts = true
					}
					pg.extraMu.Unlock()
					if syncDrafts {
						ex.editTitle.Set(cand.Title)
						ex.editDesc.Set(cand.Description)
					}
					pg.ensureIssueBodyDocLoaded(s, cand)
					break
				}
			}
		}
	}
	pg.ensureBoardCommentsLoaded(s, issID)
	pg.ensureBoardIssueDetailsLoaded(s, issID)
	pg.ensureIssueExtraLoaded(s, issID)
	ex.bumpModal(s)
}

// MoveIssueStatus dispatches an optimistic issue status transition via Bridge.CallOptimistic.
func (pg *Page) MoveIssueStatus(s *shell.Shell, issueID protocol.IssueId, to protocol.IssueStatus) {
	pg.moveIssueOptimistic(s, issueID, "", to, "", true)
}

// CreateBoardIssue dispatches issue.create to the live server (inheriting RepoFilter if repo is empty).
func (pg *Page) CreateBoardIssue(s *shell.Shell, title, desc, repo string, prio protocol.Priority) error {
	return pg.CreateBoardIssueWithContext(s, title, desc, repo, "", prio)
}

// CreateBoardIssueWithContext creates an issue inheriting active RepoFilter and lane status (#091).
func (pg *Page) CreateBoardIssueWithContext(s *shell.Shell, title, desc, repo string, status protocol.IssueStatus, prio protocol.Priority) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil
	}
	if strings.TrimSpace(repo) == "" {
		pg.mu.RLock()
		repo = pg.RepoFilter
		pg.mu.RUnlock()
	}
	if status == "" {
		status = pg.currentCreateStatus()
	}
	seq := pg.nextSeq()
	reqKey := fmt.Sprintf("board:create:%d", seq)
	req := protocol.IssueRequest{Title: title, Priority: &prio, RequestKey: &reqKey}
	if d := strings.TrimSpace(desc); d != "" {
		req.Description = &d
	}
	if r := strings.TrimSpace(repo); r != "" {
		req.Repo = &r
	}
	reply, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueCreate.Op(), req)
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardCreateFailed() + err.Error()
	} else {
		ex.createOpen = false
		ex.statusNotice = locales.BoardIssueCreated()
	}
	pg.extraMu.Unlock()
	if err == nil {
		ex.createTitle.Set("")
		ex.createDesc.Set("")
	}
	if err == nil && status != "" && status != protocol.IssueStatusBacklog && len(reply.Payload) > 0 {
		var created struct {
			Id     protocol.IssueId     `json:"id"`
			Status protocol.IssueStatus `json:"status"`
		}
		if json.Unmarshal(reply.Payload, &created) == nil && created.Id != "" && created.Status != status {
			pg.moveIssueOptimistic(s, created.Id, created.Status, status, "", false)
		}
	}
	s.Bump()
	return err
}

// UpdateBoardIssue dispatches issue.update with edited title, description, and priority.
func (pg *Page) UpdateBoardIssue(s *shell.Shell, id protocol.IssueId, title, desc string, prio protocol.Priority) error {
	return pg.updateBoardIssueOptimistic(s, id, title, desc, prio)
}

// DeleteBoardIssue dispatches issue.delete with Undo toast and clears drawer selection on success.
func (pg *Page) DeleteBoardIssue(s *shell.Shell, id protocol.IssueId) error {
	return pg.deleteBoardIssueWithUndo(s, id)
}

// CommentOnBoardIssue dispatches issue.comment.create for the selected issue.
func (pg *Page) CommentOnBoardIssue(s *shell.Shell, id protocol.IssueId, text string) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	seq := pg.nextSeq()
	sendKey := fmt.Sprintf("board:comment:%s:%d", id, seq)
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{
		Id:      string(id),
		Text:    text,
		SendKey: &sendKey,
	})
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardCommentFailed() + err.Error()
	} else {
		ex.localComments[id] = append(ex.localComments[id], boardCommentItem{
			Author: locales.CommonYou(),
			Text:   text,
			At:     time.Now(),
		})
		ex.statusNotice = locales.BoardCommentPosted()
	}
	pg.extraMu.Unlock()
	if err == nil {
		ex.commentDraft.Set("")
	}
	s.Bump()
	return err
}

// RefineBoardIssue dispatches issue.refine to request AI refinement on an issue.
func (pg *Page) RefineBoardIssue(s *shell.Shell, id protocol.IssueId, hint string) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	req := protocol.IssueRefineInput{Id: string(id)}
	if h := strings.TrimSpace(hint); h != "" {
		req.Text = &h
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueRefine.Op(), req)
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardRefineFailed() + err.Error()
	} else {
		ex.statusNotice = locales.BoardIssueRefined()
	}
	pg.extraMu.Unlock()
	s.Bump()
	return err
}

// AttachIssueFile uploads an attachment via attachment.create and appends it to the issue via issue.update.
func (pg *Page) AttachIssueFile(s *shell.Shell, id protocol.IssueId, name, mimeType string, data []byte) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointAttachmentCreate.Op(), protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(data),
	})
	ex := pg.ensureExtra()
	if err != nil {
		pg.extraMu.Lock()
		ex.statusNotice = locales.BoardUploadFailed() + err.Error()
		pg.extraMu.Unlock()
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
	pg.extraMu.Lock()
	ex.localAttachments[id] = append(ex.localAttachments[id], boardAttachmentItem{
		ID:   uploaded.Id,
		Name: name,
		Mime: mimeType,
	})
	ex.statusNotice = locales.BoardAttachmentUploaded()
	pg.extraMu.Unlock()
	s.Bump()
	return nil
}

func (pg *Page) attachPickedIssueFiles(s *shell.Shell, issID protocol.IssueId, paths []string) {
	for _, fp := range paths {
		raw, err := os.ReadFile(fp)
		if err != nil {
			continue
		}
		mimeType := http.DetectContentType(raw)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		_ = pg.AttachIssueFile(s, issID, filepath.Base(fp), mimeType, raw)
	}
}

func (pg *Page) triggerNewIssue(s *shell.Shell) {
	if s == nil {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ex.createOpen = !ex.createOpen
	pg.extraMu.Unlock()
	if s.Toasts != nil {
		s.Toasts.Push(time.Now(), locales.BoardNewIssue(), locales.BoardNewIssueComposerReady(), design.TagToneInfo, 2500*time.Millisecond)
	}
	ex.bumpChrome(s)
}

// TriggerNewIssueInLane opens the create bar inheriting current RepoFilter and target lane Status (#091).
func (pg *Page) TriggerNewIssueInLane(s *shell.Shell, status protocol.IssueStatus) {
	if s == nil {
		return
	}
	if status == "" {
		pg.mu.RLock()
		scope := pg.Scope
		pg.mu.RUnlock()
		if scope == "backlog" {
			status = protocol.IssueStatusBacklog
		} else {
			status = protocol.IssueStatusTodo
		}
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	ux.createStatus = status
	ex.createOpen = true
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

func (pg *Page) currentCreateStatus() protocol.IssueStatus {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	status := ensureBoardUXLocked(ex).createStatus
	pg.extraMu.Unlock()
	if status != "" {
		return status
	}
	pg.mu.RLock()
	scope := pg.Scope
	pg.mu.RUnlock()
	if scope == "backlog" {
		return protocol.IssueStatusBacklog
	}
	return protocol.IssueStatusTodo
}

// SplitBoardIssue parses newline-separated task titles and dispatches issue.split to create child sub-issues.
func (pg *Page) SplitBoardIssue(s *shell.Shell, parentID protocol.IssueId, rawTasks string) error {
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
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
	} else {
		ex.splitOpen = false
		ex.statusNotice = locales.BoardSplitCreatedNotice()
		delete(ex.timelineByIssue, parentID)
	}
	pg.extraMu.Unlock()
	if err == nil {
		ex.splitDraft.Set("")
	}
	ex.bumpModal(s)
	return err
}

// OpenOrCreateIssueBodyNote opens the issue's linked BodyNote doc or creates and links a new Doc note.
func (pg *Page) OpenOrCreateIssueBodyNote(s *shell.Shell, iss protocol.Issue) error {
	if s == nil || iss.Id == "" {
		return nil
	}
	ex := pg.ensureExtra()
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
			pg.extraMu.Lock()
			ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
			return err
		}
		var created protocol.Note
		if len(raw.Payload) > 0 && json.Unmarshal(raw.Payload, &created) == nil && created.ID != "" {
			targetID = string(created.ID)
		}
	}
	if targetID != "" {
		pg.mu.Lock()
		pg.SelectedIssueID = ""
		pg.mu.Unlock()
		ex.bumpModal(s)
		s.Navigate("/notes/" + targetID)
	}
	return nil
}
