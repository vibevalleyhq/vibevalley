package board

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	bizboard "vibevalley.dev/vibevalley/gui/components/board"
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
	ex := pg.boardState()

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
	ex := pg.boardState()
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
	ex := pg.boardState()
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
	ex := pg.boardState()
	pg.extraMu.Lock()
	pending := ex.commentPending[id]
	if pending.text != text {
		pending = pendingComment{text, "board:comment:" + rand.Text()}
		ex.commentPending[id] = pending
	}
	pg.extraMu.Unlock()
	sendKey := pending.key
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{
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
	ex := pg.boardState()
	if !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
		pg.flushBody(s, ex, true)
		pg.extraMu.Lock()
		ready := ensureBoardExtLocked(ex).bodyDocLoaded[iss.BodyNoteId]
		pg.extraMu.Unlock()
		if !ready {
			return errors.New("description unavailable")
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
	uploaded, err := shell.CallServer[uploadResp](context.Background(), s, protocol.EndpointAttachmentCreate, protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(data),
	})
	ex := pg.boardState()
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
	ex := pg.boardState()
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
	ex := pg.boardState()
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
		if _, err = s.Bridge.Call(context.Background(), protocol.EndpointIssueCreate.Op(), protocol.IssueRequest{
			Title:       title,
			Description: &desc,
			Repo:        repo,
			Parent:      &pid,
		}); err != nil {
			break
		}
	}
	ex := pg.boardState()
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
	ex := pg.boardState()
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
		created, err := shell.CallServer[protocol.Note](context.Background(), s, protocol.EndpointNoteCreate, req)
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

// SaveIssueBodyBlocks persists edited DocBlocks into structure/doc.json via note.file.write.
func (pg *Page) SaveIssueBodyBlocks(s *shell.Shell, noteID protocol.NoteId, blocks []protocol.DocBlock) error {
	if s == nil || s.Bridge == nil || noteID == "" {
		return nil
	}
	return pg.writeIssueBody(s, noteID, blocks, true)
}
func (pg *Page) writeIssueBody(s *shell.Shell, noteID protocol.NoteId, blocks []protocol.DocBlock, refresh bool) error {
	doc := note.DocDocument{
		Version: note.DocSchemaVersion,
		Blocks:  blocks,
	}
	rawBytes, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	hash := ext.bodyDocHash[noteID]
	pg.extraMu.Unlock()
	mime, origin := "application/json", note.NoteUserOrigin
	item := protocol.NoteFileWriteItem{Path: note.DocFilePath, Content: string(rawBytes), Mime: &mime}
	if hash != "" {
		item.ExpectedHash = &hash
	}
	result, err := shell.CallServer[protocol.NoteFileWriteResult](context.Background(), s, protocol.EndpointNoteFileWrite, protocol.NoteFileWriteRequest{
		ID: noteID, Origin: &origin, Files: []protocol.NoteFileWriteItem{item},
	})
	if err == nil && result.Suggestions != nil && len(*result.Suggestions) > 0 {
		err = errors.New("body write returned a suggestion")
	}
	pg.extraMu.Lock()
	// Failed writes stay editable locally, but never advance the server revision.
	ext.bodyDocBlocks[noteID] = blocks
	firstFailure := err != nil && !ext.bodyFailed[noteID]
	recovered := err == nil && ext.bodyFailed[noteID]
	if err != nil {
		ext.bodyFailed[noteID] = true
	} else {
		delete(ext.bodyFailed, noteID)
		for _, file := range result.Files {
			if file.Path == note.DocFilePath {
				ext.bodyDocHash[noteID] = file.Hash
			}
		}
	}
	pg.extraMu.Unlock()
	if firstFailure {
		s.NotifyError(s.Text("正文未保存，草稿保留在本窗口", "Body not saved. Draft kept in this window"), err)
	}
	if refresh || firstFailure || recovered {
		ex.bumpModalMeta(s)
	}
	return err
}

// ApplyIssueBodyOps applies incremental CRDT DocMutationOps via note.doc.applyOps.
func (pg *Page) ApplyIssueBodyOps(s *shell.Shell, noteID protocol.NoteId, ops []protocol.DocMutationOp) error {
	if s == nil || s.Bridge == nil || noteID == "" || len(ops) == 0 {
		return nil
	}
	origin := note.NoteUserOrigin
	dv, err := shell.CallServer[protocol.DocView](context.Background(), s, protocol.EndpointNoteDocApplyOps, protocol.NoteDocApplyOpsRequest{
		ID:     noteID,
		Ops:    ops,
		Origin: &origin,
	})
	ex := pg.boardState()
	if err == nil && len(dv.Blocks) > 0 {
		pg.extraMu.Lock()
		ensureBoardExtLocked(ex).bodyDocBlocks[noteID] = dv.Blocks
		pg.extraMu.Unlock()
	}
	ex.bumpModalMeta(s)
	return err
}

// AcceptBodySuggestion accepts an open note suggestion via note.suggestion.accept.
func (pg *Page) AcceptBodySuggestion(s *shell.Shell, iss protocol.Issue, sugID protocol.SuggestionId) error {
	if s == nil || s.Bridge == nil || iss.BodyNoteId == "" || sugID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointNoteSuggestionAccept.Op(), protocol.NoteSuggestionAcceptInput{
		ID:         iss.BodyNoteId,
		Suggestion: sugID,
	})
	if err == nil {
		pg.removeCachedSuggestion(iss.BodyNoteId, sugID)
		pg.LoadIssueBodyDoc(s, iss)
	}
	return err
}

// RejectBodySuggestion rejects an open note suggestion via note.suggestion.reject.
func (pg *Page) RejectBodySuggestion(s *shell.Shell, noteID protocol.NoteId, sugID protocol.SuggestionId) error {
	if s == nil || s.Bridge == nil || noteID == "" || sugID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointNoteSuggestionReject.Op(), protocol.NoteSuggestionAcceptInput{
		ID:         noteID,
		Suggestion: sugID,
	})
	if err == nil {
		pg.removeCachedSuggestion(noteID, sugID)
		pg.boardState().bumpModalMeta(s)
	}
	return err
}

func (pg *Page) removeCachedSuggestion(noteID protocol.NoteId, sugID protocol.SuggestionId) {
	ex := pg.boardState()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	ext := ensureBoardExtLocked(ex)
	cur := ext.bodySuggestions[noteID]
	next := make([]protocol.Suggestion, 0, len(cur))
	for _, sg := range cur {
		if sg.ID != sugID {
			next = append(next, sg)
		}
	}
	ext.bodySuggestions[noteID] = next
}

// MaterializeIssueBodyNote creates a Doc note linked to iss without navigating away from the modal.
func (pg *Page) MaterializeIssueBodyNote(s *shell.Shell, iss protocol.Issue) (protocol.NoteId, error) {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return "", nil
	}
	issStr := string(iss.Id)
	req := protocol.NoteRequest{
		Title:    iss.Title,
		NoteType: protocol.NoteTypeDoc,
		Issue:    &issStr,
	}
	if d := strings.TrimSpace(iss.Description); d != "" {
		req.Markdown = &d
	}
	created, err := shell.CallServer[protocol.Note](context.Background(), s, protocol.EndpointNoteCreate, req)
	ex := pg.boardState()
	if err != nil {
		pg.extraMu.Lock()
		ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
		pg.extraMu.Unlock()
		ex.bumpModalMeta(s)
		return "", err
	}
	if created.ID != "" {
		issCopy := iss
		issCopy.BodyNoteId = created.ID
		pg.LoadIssueBodyDoc(s, issCopy)
		ex.bumpAll(s)
		return created.ID, nil
	}
	ex.bumpModalMeta(s)
	return "", nil
}

// UpdateAcceptanceRowResult updates a row's acceptance result and persists structure/base.json if linked.
func (pg *Page) UpdateAcceptanceRowResult(s *shell.Shell, iss protocol.Issue, rowID string, next protocol.AcceptanceResult) error {
	if s == nil || s.Bridge == nil || iss.AcceptanceNoteId == nil || *iss.AcceptanceNoteId == "" {
		return nil
	}
	accID := *iss.AcceptanceNoteId
	ex := pg.boardState()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	rows := append([]bizboard.AcceptanceRow(nil), ext.acceptanceRows[accID]...)
	for i := range rows {
		if rows[i].ID == rowID {
			rows[i].Result = next
			break
		}
	}
	ext.acceptanceRows[accID] = rows
	baseDoc, hasDoc := ext.acceptanceDocRaw[accID]
	if hasDoc && len(baseDoc.Sheets) > 0 {
		sheet := &baseDoc.Sheets[0]
		resultCol := ""
		for _, col := range sheet.Columns {
			low := strings.ToLower(col.ID + " " + col.Name)
			if strings.Contains(low, "result") || strings.Contains(low, "status") || strings.Contains(low, "pass") {
				resultCol = col.ID
				break
			}
		}
		if resultCol != "" {
			for i := range sheet.Rows {
				if sheet.Rows[i].ID == rowID {
					if sheet.Rows[i].Cells == nil {
						sheet.Rows[i].Cells = make(map[string]protocol.BaseCellValue)
					}
					sheet.Rows[i].Cells[resultCol] = protocol.BaseCellValue{
						Tag:  protocol.BaseCellValueTagText,
						Text: string(next),
					}
					break
				}
			}
		}
		ext.acceptanceDocRaw[accID] = baseDoc
	}
	pg.extraMu.Unlock()

	if hasDoc {
		if rawBytes, err := json.Marshal(baseDoc); err == nil {
			mime := "application/json"
			_, err = s.Bridge.Call(context.Background(), protocol.EndpointNoteFileWrite.Op(), protocol.NoteFileWriteRequest{
				ID: accID,
				Files: []protocol.NoteFileWriteItem{{
					Path:    note.BaseFilePath,
					Content: string(rawBytes),
					Mime:    &mime,
				}},
			})
			ex.bumpModalMeta(s)
			return err
		}
	}
	ex.bumpModalMeta(s)
	return nil
}

// UpdateIssueOwner updates Owner via issue.update (Owner-only model).
func (pg *Page) UpdateIssueOwner(s *shell.Shell, id protocol.IssueId, owner *protocol.ActorRef) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	req := protocol.IssueUpdateInput{Id: string(id), Owner: owner}
	if owner != nil && owner.Kind == protocol.ActorRefKindAgent {
		ag := owner.Id
		req.Agent = &ag
	} else {
		empty := ""
		req.Agent = &empty
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), req)
	pg.boardState().bumpAll(s)
	return err
}

// AddIssueTag appends a unique tag via issue.update.
func (pg *Page) AddIssueTag(s *shell.Shell, iss protocol.Issue, tag string) error {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return nil
	}
	tag = strings.TrimSpace(tag)
	if tag == "" || slices.Contains(iss.Tags, tag) {
		return nil
	}
	next := append(append([]string(nil), iss.Tags...), tag)
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
		Id:   string(iss.Id),
		Tags: &next,
	})
	pg.boardState().bumpAll(s)
	return err
}

// RemoveIssueTag removes a tag via issue.update.
func (pg *Page) RemoveIssueTag(s *shell.Shell, iss protocol.Issue, tag string) error {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return nil
	}
	next := make([]string, 0, len(iss.Tags))
	for _, t := range iss.Tags {
		if t != tag {
			next = append(next, t)
		}
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
		Id:   string(iss.Id),
		Tags: &next,
	})
	pg.boardState().bumpAll(s)
	return err
}

// UpdateIssueDates updates StartAt and/or DueAt via issue.update.
func (pg *Page) UpdateIssueDates(s *shell.Shell, id protocol.IssueId, startAt, dueAt *int64, setStart, setDue bool) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	req := protocol.IssueUpdateInput{Id: string(id)}
	if setStart {
		var v protocol.JsNumber
		if startAt != nil {
			v = protocol.JsNumber(*startAt)
		}
		req.StartAt = &v
	}
	if setDue {
		var v protocol.JsNumber
		if dueAt != nil {
			v = protocol.JsNumber(*dueAt)
		}
		req.DueAt = &v
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), req)
	pg.boardState().bumpAll(s)
	return err
}

// SetIssueParent sets or clears an issue's parent via issue.update.
func (pg *Page) SetIssueParent(s *shell.Shell, id protocol.IssueId, parentID string) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	pVal := strings.TrimSpace(parentID)
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
		Id:     string(id),
		Parent: &pVal,
	})
	pg.boardState().bumpAll(s)
	return err
}

// ToggleIssueBlockedBy adds or removes blockerID from iss.BlockedBy via issue.update.
func (pg *Page) ToggleIssueBlockedBy(s *shell.Shell, iss protocol.Issue, blockerID string) error {
	if s == nil || s.Bridge == nil || iss.Id == "" || blockerID == "" {
		return nil
	}
	next := make([]string, 0, len(iss.BlockedBy)+1)
	found := false
	for _, b := range iss.BlockedBy {
		if string(b) == blockerID {
			found = true
			continue
		}
		next = append(next, string(b))
	}
	if !found {
		next = append(next, blockerID)
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
		Id:        string(iss.Id),
		BlockedBy: &next,
	})
	pg.boardState().bumpAll(s)
	return err
}

// AddIssueRelation adds a typed IssueRelation via issue.update.
func (pg *Page) AddIssueRelation(s *shell.Shell, iss protocol.Issue, kindStr, targetID string) error {
	if s == nil || s.Bridge == nil || iss.Id == "" || targetID == "" {
		return nil
	}
	kind, ok := protocol.ParseIssueRelationKind(kindStr)
	if !ok {
		kind = protocol.IssueRelationKindRelated
	}
	next := append([]protocol.IssueRelation(nil), iss.Relations...)
	for _, r := range next {
		if r.Kind == kind && string(r.Issue) == targetID {
			return nil
		}
	}
	next = append(next, protocol.IssueRelation{Kind: kind, Issue: protocol.IssueId(targetID)})
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
		Id:        string(iss.Id),
		Relations: &next,
	})
	pg.boardState().bumpAll(s)
	return err
}

// RemoveIssueRelation removes a typed IssueRelation via issue.update.
func (pg *Page) RemoveIssueRelation(s *shell.Shell, iss protocol.Issue, kindStr, targetID string) error {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return nil
	}
	next := make([]protocol.IssueRelation, 0, len(iss.Relations))
	for _, r := range iss.Relations {
		if string(r.Kind) == kindStr && string(r.Issue) == targetID {
			continue
		}
		next = append(next, r)
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
		Id:        string(iss.Id),
		Relations: &next,
	})
	pg.boardState().bumpAll(s)
	return err
}

// RemoveIssueAttachment removes an attachment by ID via issue.update.
func (pg *Page) RemoveIssueAttachment(s *shell.Shell, iss protocol.Issue, attID string) error {
	if s == nil || s.Bridge == nil || iss.Id == "" || attID == "" {
		return nil
	}
	next := make([]string, 0, len(iss.Attachments))
	for _, a := range iss.Attachments {
		if a.Id != attID {
			next = append(next, a.Id)
		}
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
		Id:          string(iss.Id),
		Attachments: &next,
	})
	ex := pg.boardState()
	pg.extraMu.Lock()
	locals := ex.localAttachments[iss.Id]
	filtered := make([]boardAttachmentItem, 0, len(locals))
	for _, la := range locals {
		if la.ID != attID {
			filtered = append(filtered, la)
		}
	}
	ex.localAttachments[iss.Id] = filtered
	pg.extraMu.Unlock()
	ex.bumpAll(s)
	return err
}

// DeleteIssueComment deletes a standalone comment via issue.comment.delete.
func (pg *Page) DeleteIssueComment(s *shell.Shell, issueID protocol.IssueId, commentID string) error {
	if s == nil || s.Bridge == nil || issueID == "" || commentID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueCommentDelete.Op(), protocol.IssueCommentDeleteInput{
		Id:        string(issueID),
		CommentId: commentID,
	})
	if err == nil {
		ex := pg.boardState()
		pg.extraMu.Lock()
		ext := ensureBoardExtLocked(ex)
		cur := ext.rawCommentsByIssue[issueID]
		next := make([]protocol.IssueComment, 0, len(cur))
		for _, c := range cur {
			if c.Id != commentID {
				next = append(next, c)
			}
		}
		ext.rawCommentsByIssue[issueID] = next
		pg.extraMu.Unlock()
		ex.bumpModalMeta(s)
	}
	return err
}

// SuggestBoardTriage invokes issue.triage.suggest for a backlog issue and appends the suggestion to the banner.
func (pg *Page) SuggestBoardTriage(s *shell.Shell, issueID protocol.IssueId) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	if issueID == "" {
		if board := s.Bridge.Board(); board != nil {
			for _, iss := range pg.effectiveBoardIssues(board) {
				if normalizeBoardStatus(iss.Status) == protocol.IssueStatusBacklog {
					issueID = iss.Id
					break
				}
			}
		}
	}
	if issueID == "" {
		return nil
	}
	summary := s.Text("建议排期并进入待办", "Suggest moving from Backlog to Todo")
	todoStatus := protocol.IssueStatusTodo
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueTriageSuggest.Op(), protocol.BacklogTriageSuggestInput{
		IssueId: string(issueID),
		Reason:  "board-pulse-triage",
		Summary: &summary,
		Patch:   protocol.TriagePatch{Status: &todoStatus},
	})
	if err == nil {
		ex := pg.boardState()
		var item protocol.BacklogTriageSuggestion
		if len(raw.Payload) > 0 && json.Unmarshal(raw.Payload, &item) == nil && item.Id != "" {
			pg.extraMu.Lock()
			ex.triageItems = append(ex.triageItems, item)
			pg.extraMu.Unlock()
		}
		ex.bumpChrome(s)
	}
	return err
}

// PreviewDeleteIssue runs issue.previewDelete and opens the ImpactPreviewCard confirmation when warnings exist.
func (pg *Page) PreviewDeleteIssue(s *shell.Shell, iss protocol.Issue) error {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return nil
	}
	if prev, err := shell.CallServer[protocol.Preview](context.Background(), s, protocol.EndpointIssuePreviewDelete, protocol.IssueDeleteInput{
		Id: string(iss.Id),
	}); err == nil && len(prev.Does) > 0 {
		ex := pg.boardState()
		issID := iss.Id
		pg.extraMu.Lock()
		ext := ensureBoardExtLocked(ex)
		ext.impactPreview = boardImpactPreviewState{
			Open:         true,
			Title:        fmt.Sprintf("%s #%d", locales.BoardDeleteIssue(), iss.Number),
			Danger:       true,
			ConfirmLabel: locales.BoardDeleteIssue(),
			Preview:      prev,
			OnConfirm: func() {
				_ = pg.DeleteBoardIssue(s, issID)
			},
		}
		pg.extraMu.Unlock()
		ex.bumpChrome(s)
		return nil
	}
	return pg.DeleteBoardIssue(s, iss.Id)
}

// RequestMoveIssueStatus handles closed->active ReopenDialog and issue.status.previewUpdate impact guards.
func (pg *Page) RequestMoveIssueStatus(s *shell.Shell, iss protocol.Issue, to protocol.IssueStatus) {
	if s == nil || iss.Id == "" {
		return
	}
	from := normalizeBoardStatus(iss.Status)
	toNorm := normalizeBoardStatus(to)
	if (from == protocol.IssueStatusDone || from == protocol.IssueStatusCanceled) &&
		toNorm != protocol.IssueStatusDone && toNorm != protocol.IssueStatusCanceled {
		ex := pg.boardState()
		pg.extraMu.Lock()
		ensureBoardExtLocked(ex).reopen = boardReopenState{
			Open:         true,
			IssueID:      iss.Id,
			IssueTitle:   iss.Title,
			TargetStatus: toNorm,
		}
		pg.extraMu.Unlock()
		ex.bumpChrome(s)
		return
	}
	if prev, err := shell.CallServer[protocol.Preview](context.Background(), s, protocol.EndpointIssueStatusPreviewUpdate, protocol.IssueStatusUpdateInput{
		Id:     string(iss.Id),
		Status: toNorm,
	}); err == nil && len(prev.Does) > 0 {
		ex := pg.boardState()
		issID := iss.Id
		pg.extraMu.Lock()
		ensureBoardExtLocked(ex).impactPreview = boardImpactPreviewState{
			Open:         true,
			Title:        fmt.Sprintf("#%d → %s", iss.Number, issueStatusLabel(s, toNorm)),
			Danger:       toNorm == protocol.IssueStatusCanceled,
			ConfirmLabel: issueStatusLabel(s, toNorm),
			Preview:      prev,
			OnConfirm: func() {
				pg.MoveIssueStatus(s, issID, toNorm)
			},
		}
		pg.extraMu.Unlock()
		ex.bumpChrome(s)
		return
	}
	pg.MoveIssueStatus(s, iss.Id, toNorm)
}

// ConfirmReopenIssue confirms reopening a closed issue with an optional reason via issue.status.update.
func (pg *Page) ConfirmReopenIssue(s *shell.Shell, reason string) {
	ex := pg.boardState()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	reopen := ext.reopen
	ext.reopen = boardReopenState{}
	pg.extraMu.Unlock()
	if !reopen.Open || reopen.IssueID == "" {
		ex.bumpChrome(s)
		return
	}
	target := reopen.TargetStatus
	if target == "" {
		target = protocol.IssueStatusTodo
	}
	if s != nil && s.Bridge != nil {
		req := protocol.IssueStatusUpdateInput{
			Id:     string(reopen.IssueID),
			Status: target,
		}
		if r := strings.TrimSpace(reason); r != "" {
			req.Text = &r
		}
		_, _ = s.Bridge.Call(context.Background(), protocol.EndpointIssueStatusUpdate.Op(), req)
	}
	ex.bumpAll(s)
}
