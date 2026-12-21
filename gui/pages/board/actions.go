package board

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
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
	setCreate := 0
	if res.OpenCreate {
		setCreate = 1
	} else if ex.kb.Overlay.Kind == OverlayNone && strings.EqualFold(strings.TrimSpace(key), "escape") {
		setCreate = -1
		clearSelected = true
	}
	focusedID := ex.kb.FocusedID
	helpOpen := ex.kb.HelpOpen
	statusOpen := ex.kb.StatusMenuOpen
	pg.extraMu.Unlock()

	if setCreate > 0 && ex.createOpenSig != nil {
		ex.createOpenSig.Set(true)
	} else if setCreate < 0 && ex.createOpenSig != nil {
		ex.createOpenSig.Set(false)
	}

	if clearSelected {
		pg.leaveBody(s)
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
		ex.bumpAll(s)
	}
	return res
}

// ToggleIssueChecklistItem flips the idx-th markdown checkbox in the selected issue's description and persists via issue.update.
func (pg *Page) ToggleIssueChecklistItem(s *shell.Shell, iss protocol.Issue, idx int) bool {
	if !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
		return false
	}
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
	return pg.UpdateBoardIssue(s, protocol.IssueUpdateInput{Id: iss.Id, Description: &updated}) == nil
}

// DispatchIssueToAgent moves a backlog/todo issue into in_progress with an agent assignment hint.
func (pg *Page) DispatchIssueToAgent(s *shell.Shell, iss protocol.Issue) {
	if s == nil || iss.Id == "" {
		return
	}
	pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusInProgress)
}

// SelectIssue selects an issue on the Board, populates edit buffers, resets modal scroll, and loads details/comments.
func (pg *Page) SelectIssue(s *shell.Shell, issID protocol.IssueId) {
	pg.mu.Lock()
	prevID := pg.SelectedIssueID
	pg.SelectedIssueID = issID
	pg.mu.Unlock()
	if prevID != issID {
		pg.leaveBody(s)
	}
	s.RecordSelection(shell.RouteBoard, string(issID))
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	ex.statusNotice = ""
	if issID != "" {
		ex.kb.FocusedID = issID
		ux.lastActiveIssueID = issID
	}
	pg.extraMu.Unlock()
	if ex.splitOpenSig != nil {
		ex.splitOpenSig.Set(false)
	}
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
					if ex.editIssueID != cand.Id || prevID != issID {
						ex.editIssueID = cand.Id
						ex.bodyPreviewMode = false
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
	return pg.CreateRichBoardIssue(s, RichIssueDraft{Title: title, Description: desc, Repo: repo, Status: status, Priority: prio})
}

// DeleteBoardIssue dispatches issue.delete with Undo toast and clears drawer selection on success.
func (pg *Page) DeleteBoardIssue(s *shell.Shell, id protocol.IssueId) error {
	return pg.deleteBoardIssueWithUndo(s, id)
}

type pendingComment struct{ text, key string }

// CommentOnBoardIssue dispatches issue.comment.create for the selected issue.
func (pg *Page) CommentOnBoardIssue(s *shell.Shell, id protocol.IssueId, text string) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	pending := ex.commentPending[id]
	if pending.text != text {
		pending = pendingComment{text, "board:comment:" + rand.Text()}
		ex.commentPending[id] = pending
	}
	pg.extraMu.Unlock()
	sendKey := pending.key
	_, err := s.Bridge.CallRaw(context.Background(), protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{
		Id:      string(id),
		Text:    text,
		SendKey: &sendKey,
	})
	pg.extraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardCommentFailed() + err.Error()
	} else {
		delete(ex.commentPending, id)
		ex.localComments[id] = append(ex.localComments[id], boardCommentItem{
			Author: locales.CommonYou(),
			Text:   text,
			At:     time.Now(),
		})
		ex.statusNotice = ""
	}
	pg.extraMu.Unlock()
	if err != nil {
		s.NotifyError(locales.BoardCommentFailed(), err)
	}
	ex.bumpAll(s)
	return err
}

// AppendIssueContext adds a clarification without replacing the original description.
func (pg *Page) AppendIssueContext(s *shell.Shell, iss protocol.Issue, words string) error {
	words = strings.TrimSpace(words)
	if words == "" {
		return nil
	}
	ex := pg.ensureExtra()
	if !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
		pg.flushBody(s, ex, true)
		pg.extraMu.Lock()
		ready := ensureBoardExtLocked(ex).bodyDocLoaded[iss.BodyNoteId]
		pg.extraMu.Unlock()
		if !ready {
			return fmt.Errorf("description unavailable")
		}
		blocks := pg.bodyBlocks(ex, iss.BodyNoteId)
		b := note.WithPrimaryText(newBodyBlock(protocol.BlockKindTypeProse, 0), words)
		return pg.SaveIssueBodyBlocks(s, iss.BodyNoteId, note.InsertBlockAfter(blocks, nil, b))
	}
	desc := strings.TrimSpace(ex.editDesc.Peek())
	if desc != "" {
		desc += "\n\n"
	}
	desc += words
	if err := pg.UpdateBoardIssue(s, protocol.IssueUpdateInput{Id: iss.Id, Description: &desc}); err != nil {
		return err
	}
	ex.editDesc.Set(desc)
	return nil
}

// AttachIssueFile uploads an attachment via attachment.create and appends it to the issue via issue.update.
func (pg *Page) AttachIssueFile(s *shell.Shell, id protocol.IssueId, name, mimeType string, data []byte) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	type uploadResp struct {
		Id string `json:"id"`
	}
	uploaded, err := shell.CallRPC[uploadResp](context.Background(), s, protocol.EndpointAttachmentCreate, protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(data),
	})
	ex := pg.ensureExtra()
	if err != nil {
		pg.extraMu.Lock()
		ex.statusNotice = locales.BoardUploadFailed() + err.Error()
		pg.extraMu.Unlock()
		ex.bumpAll(s)
		return err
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
		_, _ = s.Bridge.CallRaw(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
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
	ex.bumpAll(s)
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
	pg.TriggerNewIssueInLane(s, "")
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
	ensureBoardExtLocked(ex).richCreate.Status = status
	pg.extraMu.Unlock()
	if ex.createOpenSig != nil {
		ex.createOpenSig.Set(true)
	}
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

// SplitBoardIssue parses newline-separated task titles and creates linked child sub-issues via issue.create.
func (pg *Page) SplitBoardIssue(s *shell.Shell, parentID protocol.IssueId, rawTasks string) error {
	if s == nil || s.Bridge == nil || parentID == "" {
		return nil
	}
	var titles []string
	for line := range strings.SplitSeq(rawTasks, "\n") {
		clean := strings.TrimSpace(line)
		clean = strings.TrimPrefix(clean, "- [ ] ")
		clean = strings.TrimPrefix(clean, "- [x] ")
		clean = strings.TrimPrefix(clean, "- ")
		clean = strings.TrimPrefix(clean, "* ")
		clean = strings.TrimSpace(clean)
		if clean != "" {
			titles = append(titles, clean)
		}
	}
	if len(titles) == 0 {
		return nil
	}
	var repo *string
	if board := s.Bridge.Board(); board != nil {
		for _, iss := range pg.effectiveBoardIssues(board) {
			if iss.Id == parentID {
				repo = iss.Repo
				break
			}
		}
	}
	pid := string(parentID)
	var err error
	for _, title := range titles {
		desc := title
		if _, err = s.Bridge.CallRaw(context.Background(), protocol.EndpointIssueCreate.Op(), protocol.IssueRequest{
			Title:       title,
			Description: &desc,
			Repo:        repo,
			Parent:      &pid,
		}); err != nil {
			break
		}
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
	} else {
		ex.statusNotice = locales.BoardSplitCreatedNotice()
		delete(ex.timelineByIssue, parentID)
	}
	pg.extraMu.Unlock()
	if err == nil {
		ex.splitOpenSig.Set(false)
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
		created, err := shell.CallRPC[protocol.Note](context.Background(), s, protocol.EndpointNoteCreate, req)
		if err != nil {
			pg.extraMu.Lock()
			ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
			return err
		}
		if created.ID != "" {
			targetID = string(created.ID)
		}
	}
	if targetID != "" {
		s.OpenTarget(shell.RouteNotes, targetID)
	}
	return nil
}
