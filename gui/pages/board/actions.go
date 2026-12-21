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

	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// HandleBoardKeyInput processes keyboard navigation & action shortcuts (j/k, h/l, c, Space/Enter, e, s, p, 1..6, ?, Cmd+Z, Esc).
func (pg *Page) HandleBoardKeyInput(s *state.App, key string) BoardKeyResult {
	if s == nil || s.Bridge == nil {
		return BoardKeyResult{}
	}
	if strings.EqualFold(strings.TrimSpace(key), "cmd+z") {
		return BoardKeyResult{Handled: pg.UndoLastBoardAction(s)}
	}
	board := boardSlicePeek(s)
	issues := pg.effectiveBoardIssues(board)
	ex := pg.ensureExtra()
	trimmedKey := strings.TrimSpace(key)
	lowKey := strings.ToLower(trimmedKey)
	if (lowKey == "escape" || lowKey == "esc") && ex.helpOpenSig != nil && ex.helpOpenSig.Peek() {
		ex.helpOpenSig.Set(false)
		ex.bumpAll(s)
		return BoardKeyResult{Handled: true}
	}
	if trimmedKey == "?" {
		next := !(ex.helpOpenSig != nil && ex.helpOpenSig.Peek())
		if ex.helpOpenSig != nil {
			ex.helpOpenSig.Set(next)
		}
		ex.bumpAll(s)
		return BoardKeyResult{Handled: true, ShowHelp: next}
	}

	if ex.kb.FocusedID == "" {
		ex.kb.FocusedID = pg.SelectedIssueID
	}
	res := HandleBoardKey(&ex.kb, issues, key)
	ux := ensureBoardUX(ex)
	if ex.kb.FocusedID != "" {
		ux.lastActiveIssueID = ex.kb.FocusedID
	}
	clearSelected := false
	setCreate := 0
	if res.OpenCreate {
		setCreate = 1
	} else if ex.kb.Overlay.Kind == OverlayNone && lowKey == "escape" {
		setCreate = -1
		clearSelected = true
	}
	focusedID := ex.kb.FocusedID
	statusOpen := ex.kb.StatusMenuOpen

	if setCreate > 0 && ex.createOpenSig != nil {
		ex.createOpenSig.Set(true)
	} else if setCreate < 0 && ex.createOpenSig != nil {
		ex.createOpenSig.Set(false)
	}

	if clearSelected {
		pg.leaveBody(s)
		if pg.SelectedIssueID != "" {
			pg.SelectedIssueID = ""
			res.Handled = true
		}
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
func (pg *Page) ToggleIssueChecklistItem(s *state.App, iss protocol.Issue, idx int) bool {
	if !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
		return false
	}
	ex := pg.ensureExtra()
	curBody := ex.editDesc.Peek()
	if ex.editIssueID != iss.Id || curBody == "" {
		curBody = iss.Description
	}
	updated, ok := ToggleMarkdownChecklistLine(curBody, idx)
	if !ok {
		return false
	}
	ex.editIssueID = iss.Id
	ex.editDesc.Set(updated)
	return pg.UpdateBoardIssue(s, protocol.IssueUpdateInput{Id: iss.Id, Description: &updated}) == nil
}

// DispatchIssueToAgent moves a backlog/todo issue into in_progress with an agent assignment hint.
func (pg *Page) DispatchIssueToAgent(s *state.App, iss protocol.Issue) {
	if s == nil || iss.Id == "" {
		return
	}
	pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusInProgress)
}

// SelectIssue selects an issue on the Board, populates edit buffers, resets modal scroll, and loads details/comments.
func (pg *Page) SelectIssue(s *state.App, issID protocol.IssueId) {
	prevID := pg.SelectedIssueID
	pg.SelectedIssueID = issID
	if prevID != issID {
		pg.leaveBody(s)
	}
	s.RecordSelection(state.RouteBoard, string(issID))
	ex := pg.ensureExtra()
	ux := ensureBoardUX(ex)
	ex.statusNotice = ""
	if issID != "" {
		ex.kb.FocusedID = issID
		ux.lastActiveIssueID = issID
	}
	if ex.splitOpenSig != nil {
		ex.splitOpenSig.Set(false)
	}
	if s != nil && issID != prevID {
		s.ScrollState("board:modal:left").ScrollTo(0, 0)
		s.ScrollState("board:modal:right").ScrollTo(0, 0)
	}
	if s != nil && s.Bridge != nil && issID != "" {
		if board := boardSlicePeek(s); board != nil {
			for _, cand := range pg.effectiveBoardIssues(board) {
				if cand.Id == issID {
					if ex.editIssueID != cand.Id || prevID != issID {
						ex.editIssueID = cand.Id
						ex.bodyPreviewMode = false
						ex.confirmDeleteID = ""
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
func (pg *Page) MoveIssueStatus(s *state.App, issueID protocol.IssueId, to protocol.IssueStatus) {
	pg.moveIssueOptimistic(s, issueID, "", to, "", true)
}

// CreateBoardIssue dispatches issue.create to the live server (inheriting RepoFilter if repo is empty).
func (pg *Page) CreateBoardIssue(s *state.App, title, desc, repo string, prio protocol.Priority) error {
	return pg.CreateBoardIssueWithContext(s, title, desc, repo, "", prio)
}

// CreateBoardIssueWithContext creates an issue inheriting active RepoFilter and lane status (#091).
func (pg *Page) CreateBoardIssueWithContext(s *state.App, title, desc, repo string, status protocol.IssueStatus, prio protocol.Priority) error {
	return pg.CreateRichBoardIssue(s, RichIssueDraft{Title: title, Description: desc, Repo: repo, Status: status, Priority: prio})
}

// DeleteBoardIssue dispatches issue.delete with Undo toast and clears drawer selection on success.
func (pg *Page) DeleteBoardIssue(s *state.App, id protocol.IssueId) error {
	return pg.deleteBoardIssueWithUndo(s, id)
}

type pendingComment struct{ text, key string }

// CommentOnBoardIssue dispatches issue.comment.create for the selected issue.
func (pg *Page) CommentOnBoardIssue(s *state.App, id protocol.IssueId, text string) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	ex := pg.ensureExtra()
	pending := ex.commentPending[id]
	if pending.text != text {
		pending = pendingComment{text, "board:comment:" + rand.Text()}
		ex.commentPending[id] = pending
	}
	sendKey := pending.key
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueCommentCreate, protocol.IssueCommentCreateInput{
		Id:      string(id),
		Text:    text,
		SendKey: &sendKey,
	})
	if err != nil {
		ex.statusNotice = locales.BoardCommentFailed() + err.Error()
		s.NotifyError(locales.BoardCommentFailed(), err)
	} else {
		delete(ex.commentPending, id)
		ex.localComments[id] = append(ex.localComments[id], boardCommentItem{
			Author: locales.CommonYou(),
			Text:   text,
			At:     time.Now(),
		})
		ex.statusNotice = ""
	}
	ex.bumpAll(s)
	return err
}

// AppendIssueContext adds a clarification without replacing the original description.
func (pg *Page) AppendIssueContext(s *state.App, iss protocol.Issue, words string) error {
	words = strings.TrimSpace(words)
	if words == "" {
		return nil
	}
	ex := pg.ensureExtra()
	if !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
		pg.flushBody(s, ex, true)
		if !ensureBoardExt(ex).bodyDocLoaded[iss.BodyNoteId] {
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
func (pg *Page) AttachIssueFile(s *state.App, id protocol.IssueId, name, mimeType string, data []byte) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	uploaded, err := s.Bridge.Call(context.Background(), protocol.OpAttachmentCreate, protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(data),
	})
	ex := pg.ensureExtra()
	if err != nil {
		ex.statusNotice = locales.BoardUploadFailed() + err.Error()
		ex.bumpAll(s)
		return err
	}
	if uploaded.Id != "" {
		var existing []string
		if board := boardSlicePeek(s); board != nil {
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
		_, _ = s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, protocol.IssueUpdateInput{
			Id:          string(id),
			Attachments: &atts,
		})
	}
	ex.localAttachments[id] = append(ex.localAttachments[id], boardAttachmentItem{
		ID:   uploaded.Id,
		Name: name,
		Mime: mimeType,
	})
	ex.statusNotice = locales.BoardAttachmentUploaded()
	ex.bumpAll(s)
	return nil
}

func (pg *Page) attachPickedIssueFiles(s *state.App, issID protocol.IssueId, paths []string) {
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

func (pg *Page) triggerNewIssue(s *state.App) {
	if s == nil {
		return
	}
	pg.TriggerNewIssueInLane(s, "")
}

// TriggerNewIssueInLane opens the create bar inheriting current RepoFilter and target lane Status (#091).
func (pg *Page) TriggerNewIssueInLane(s *state.App, status protocol.IssueStatus) {
	if s == nil {
		return
	}
	if status == "" {
		if pg.Scope == "backlog" {
			status = protocol.IssueStatusBacklog
		} else {
			status = protocol.IssueStatusTodo
		}
	}
	ex := pg.ensureExtra()
	ensureBoardUX(ex).createStatus = status
	ensureBoardExt(ex).richCreate.Status = status
	if ex.createOpenSig != nil {
		ex.createOpenSig.Set(true)
	}
	ex.bumpChrome(s)
}

func (pg *Page) currentCreateStatus() protocol.IssueStatus {
	if status := ensureBoardUX(pg.ensureExtra()).createStatus; status != "" {
		return status
	}
	if pg.Scope == "backlog" {
		return protocol.IssueStatusBacklog
	}
	return protocol.IssueStatusTodo
}

// SplitBoardIssue parses newline-separated task titles and creates linked child sub-issues via issue.create.
func (pg *Page) SplitBoardIssue(s *state.App, parentID protocol.IssueId, rawTasks string) error {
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
	if board := boardSlicePeek(s); board != nil {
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
		if _, err = s.Bridge.Call(context.Background(), protocol.OpIssueCreate, protocol.IssueRequest{
			Title:       title,
			Description: &desc,
			Repo:        repo,
			Parent:      &pid,
		}); err != nil {
			break
		}
	}
	ex := pg.ensureExtra()
	if err != nil {
		ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
	} else {
		ex.statusNotice = locales.BoardSplitCreatedNotice()
		delete(ex.timelineByIssue, parentID)
		ex.splitOpenSig.Set(false)
		ex.splitDraft.Set("")
	}
	ex.bumpModal(s)
	return err
}

// OpenOrCreateIssueBodyNote opens the issue's linked BodyNote doc or creates and links a new Doc note.
func (pg *Page) OpenOrCreateIssueBodyNote(s *state.App, iss protocol.Issue) error {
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
		created, err := s.Bridge.Call(context.Background(), protocol.OpNoteCreate, req)
		if err != nil {
			ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
			ex.bumpModalMeta(s)
			return err
		}
		if created.ID != "" {
			targetID = string(created.ID)
		}
	}
	if targetID != "" {
		s.OpenTarget(state.RouteNotes, targetID)
	}
	return nil
}
