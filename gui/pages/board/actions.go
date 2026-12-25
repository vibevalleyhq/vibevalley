package board

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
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

// MoveIssueStatus dispatches an optimistic issue status transition via Bridge.Call.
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

// SaveIssueBodyBlocks persists edited DocBlocks into structure/doc.json via note.file.write.
func (pg *Page) SaveIssueBodyBlocks(s *state.App, noteID protocol.NoteId, blocks []protocol.DocBlock) error {
	if s == nil || s.Bridge == nil || noteID == "" {
		return nil
	}
	return pg.writeIssueBody(s, noteID, blocks, true)
}

func (pg *Page) writeIssueBody(s *state.App, noteID protocol.NoteId, blocks []protocol.DocBlock, refresh bool) error {
	doc := note.DocDocument{
		Version: note.DocSchemaVersion,
		Blocks:  blocks,
	}
	rawBytes, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	ex := pg.ensureExtra()
	ext := ensureBoardExt(ex)
	hash := ext.bodyDocHash[noteID]
	mime, origin := "application/json", note.NoteUserOrigin
	item := protocol.NoteFileWriteItem{Path: note.DocFilePath, Content: string(rawBytes), Mime: &mime}
	if hash != "" {
		item.ExpectedHash = &hash
	}
	result, err := s.Bridge.Call(context.Background(), protocol.OpNoteFileWrite, protocol.NoteFileWriteRequest{
		ID: noteID, Origin: &origin, Files: []protocol.NoteFileWriteItem{item},
	})
	if err == nil && result.Suggestions != nil && len(*result.Suggestions) > 0 {
		err = fmt.Errorf("body write returned a suggestion")
	}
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
	if firstFailure {
		s.NotifyError(uxText(s, "正文未保存，草稿保留在本窗口", "Body not saved. Draft kept in this window"), err)
	}
	if refresh || firstFailure || recovered {
		ex.bumpModalMeta(s)
	}
	return err
}

// ApplyIssueBodyOps applies incremental CRDT DocMutationOps via note.doc.applyOps.
func (pg *Page) ApplyIssueBodyOps(s *state.App, noteID protocol.NoteId, ops []protocol.DocMutationOp) error {
	if s == nil || s.Bridge == nil || noteID == "" || len(ops) == 0 {
		return nil
	}
	origin := note.NoteUserOrigin
	dv, err := s.Bridge.Call(context.Background(), protocol.OpNoteDocApplyOps, protocol.NoteDocApplyOpsRequest{
		ID:     noteID,
		Ops:    ops,
		Origin: &origin,
	})
	ex := pg.ensureExtra()
	if err == nil && len(dv.Blocks) > 0 {
		ensureBoardExt(ex).bodyDocBlocks[noteID] = dv.Blocks
	}
	ex.bumpModalMeta(s)
	return err
}

// AcceptBodySuggestion accepts an open note suggestion via note.suggestion.accept.
func (pg *Page) AcceptBodySuggestion(s *state.App, iss protocol.Issue, sugID protocol.SuggestionId) error {
	if s == nil || s.Bridge == nil || iss.BodyNoteId == "" || sugID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.OpNoteSuggestionAccept, protocol.NoteSuggestionAcceptInput{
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
func (pg *Page) RejectBodySuggestion(s *state.App, noteID protocol.NoteId, sugID protocol.SuggestionId) error {
	if s == nil || s.Bridge == nil || noteID == "" || sugID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.OpNoteSuggestionReject, protocol.NoteSuggestionAcceptInput{
		ID:         noteID,
		Suggestion: sugID,
	})
	if err == nil {
		pg.removeCachedSuggestion(noteID, sugID)
		pg.ensureExtra().bumpModalMeta(s)
	}
	return err
}

func (pg *Page) removeCachedSuggestion(noteID protocol.NoteId, sugID protocol.SuggestionId) {
	ext := ensureBoardExt(pg.ensureExtra())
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
func (pg *Page) MaterializeIssueBodyNote(s *state.App, iss protocol.Issue) (protocol.NoteId, error) {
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
	created, err := s.Bridge.Call(context.Background(), protocol.OpNoteCreate, req)
	ex := pg.ensureExtra()
	if err != nil {
		ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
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
func (pg *Page) UpdateAcceptanceRowResult(s *state.App, iss protocol.Issue, rowID string, next protocol.AcceptanceResult) error {
	if s == nil || s.Bridge == nil || iss.AcceptanceNoteId == nil || *iss.AcceptanceNoteId == "" {
		return nil
	}
	accID := *iss.AcceptanceNoteId
	ex := pg.ensureExtra()
	ext := ensureBoardExt(ex)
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

	if hasDoc {
		if rawBytes, err := json.Marshal(baseDoc); err == nil {
			mime := "application/json"
			_, err = s.Bridge.Call(context.Background(), protocol.OpNoteFileWrite, protocol.NoteFileWriteRequest{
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
func (pg *Page) UpdateIssueOwner(s *state.App, id protocol.IssueId, owner *protocol.ActorRef) error {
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
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, req)
	pg.ensureExtra().bumpAll(s)
	return err
}

// AddIssueTag appends a unique tag via issue.update.
func (pg *Page) AddIssueTag(s *state.App, iss protocol.Issue, tag string) error {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return nil
	}
	tag = strings.TrimSpace(tag)
	if tag == "" || slices.Contains(iss.Tags, tag) {
		return nil
	}
	next := append(append([]string(nil), iss.Tags...), tag)
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, protocol.IssueUpdateInput{
		Id:   string(iss.Id),
		Tags: &next,
	})
	pg.ensureExtra().bumpAll(s)
	return err
}

// RemoveIssueTag removes a tag via issue.update.
func (pg *Page) RemoveIssueTag(s *state.App, iss protocol.Issue, tag string) error {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return nil
	}
	next := make([]string, 0, len(iss.Tags))
	for _, t := range iss.Tags {
		if t != tag {
			next = append(next, t)
		}
	}
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, protocol.IssueUpdateInput{
		Id:   string(iss.Id),
		Tags: &next,
	})
	pg.ensureExtra().bumpAll(s)
	return err
}

// UpdateIssueDates updates StartAt and/or DueAt via issue.update.
func (pg *Page) UpdateIssueDates(s *state.App, id protocol.IssueId, startAt, dueAt *int64, setStart, setDue bool) error {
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
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, req)
	pg.ensureExtra().bumpAll(s)
	return err
}

// SetIssueParent sets or clears an issue's parent via issue.update.
func (pg *Page) SetIssueParent(s *state.App, id protocol.IssueId, parentID string) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	pVal := strings.TrimSpace(parentID)
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, protocol.IssueUpdateInput{
		Id:     string(id),
		Parent: &pVal,
	})
	pg.ensureExtra().bumpAll(s)
	return err
}

// ToggleIssueBlockedBy adds or removes blockerID from iss.BlockedBy via issue.update.
func (pg *Page) ToggleIssueBlockedBy(s *state.App, iss protocol.Issue, blockerID string) error {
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
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, protocol.IssueUpdateInput{
		Id:        string(iss.Id),
		BlockedBy: &next,
	})
	pg.ensureExtra().bumpAll(s)
	return err
}

// AddIssueRelation adds a typed IssueRelation via issue.update.
func (pg *Page) AddIssueRelation(s *state.App, iss protocol.Issue, kindStr, targetID string) error {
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
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, protocol.IssueUpdateInput{
		Id:        string(iss.Id),
		Relations: &next,
	})
	pg.ensureExtra().bumpAll(s)
	return err
}

// RemoveIssueRelation removes a typed IssueRelation via issue.update.
func (pg *Page) RemoveIssueRelation(s *state.App, iss protocol.Issue, kindStr, targetID string) error {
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
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, protocol.IssueUpdateInput{
		Id:        string(iss.Id),
		Relations: &next,
	})
	pg.ensureExtra().bumpAll(s)
	return err
}

// RemoveIssueAttachment removes an attachment by ID via issue.update.
func (pg *Page) RemoveIssueAttachment(s *state.App, iss protocol.Issue, attID string) error {
	if s == nil || s.Bridge == nil || iss.Id == "" || attID == "" {
		return nil
	}
	next := make([]string, 0, len(iss.Attachments))
	for _, a := range iss.Attachments {
		if a.Id != attID {
			next = append(next, a.Id)
		}
	}
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, protocol.IssueUpdateInput{
		Id:          string(iss.Id),
		Attachments: &next,
	})
	ex := pg.ensureExtra()
	locals := ex.localAttachments[iss.Id]
	filtered := make([]boardAttachmentItem, 0, len(locals))
	for _, la := range locals {
		if la.ID != attID {
			filtered = append(filtered, la)
		}
	}
	ex.localAttachments[iss.Id] = filtered
	ex.bumpAll(s)
	return err
}

// DeleteIssueComment deletes a standalone comment via issue.comment.delete.
func (pg *Page) DeleteIssueComment(s *state.App, issueID protocol.IssueId, commentID string) error {
	if s == nil || s.Bridge == nil || issueID == "" || commentID == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpIssueCommentDelete, protocol.IssueCommentDeleteInput{
		Id:        string(issueID),
		CommentId: commentID,
	})
	if err == nil {
		ex := pg.ensureExtra()
		ext := ensureBoardExt(ex)
		cur := ext.rawCommentsByIssue[issueID]
		next := make([]protocol.IssueComment, 0, len(cur))
		for _, c := range cur {
			if c.Id != commentID {
				next = append(next, c)
			}
		}
		ext.rawCommentsByIssue[issueID] = next
		ex.bumpModalMeta(s)
	}
	return err
}

// SuggestBoardTriage invokes issue.triage.suggest for a backlog issue and appends the suggestion to the banner.
func (pg *Page) SuggestBoardTriage(s *state.App, issueID protocol.IssueId) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	if issueID == "" {
		if board := boardSlicePeek(s); board != nil {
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
	summary := uxText(s, "建议排期并进入待办", "Suggest moving from Backlog to Todo")
	todoStatus := protocol.IssueStatusTodo
	item, err := s.Bridge.Call(context.Background(), protocol.OpIssueTriageSuggest, protocol.BacklogTriageSuggestInput{
		IssueId: string(issueID),
		Reason:  "board-pulse-triage",
		Summary: &summary,
		Patch:   protocol.TriagePatch{Status: &todoStatus},
	})
	if err == nil {
		ex := pg.ensureExtra()
		if item.Id != "" {
			ex.triageItems = append(ex.triageItems, item)
		}
		ex.bumpChrome(s)
	}
	return err
}

// PreviewDeleteIssue runs issue.previewDelete and opens the ImpactPreviewCard confirmation when warnings exist.
func (pg *Page) PreviewDeleteIssue(s *state.App, iss protocol.Issue) error {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return nil
	}
	if prev, err := s.Bridge.Call(context.Background(), protocol.OpIssuePreviewDelete, protocol.IssueDeleteInput{
		Id: string(iss.Id),
	}); err == nil && len(prev.Does) > 0 {
		ex := pg.ensureExtra()
		issID := iss.Id
		ensureBoardExt(ex).impactPreview = boardImpactPreviewState{
			Open:         true,
			Title:        fmt.Sprintf("%s #%d", locales.BoardDeleteIssue(), iss.Number),
			Danger:       true,
			ConfirmLabel: locales.BoardDeleteIssue(),
			Preview:      prev,
			OnConfirm: func() {
				_ = pg.DeleteBoardIssue(s, issID)
			},
		}
		ex.bumpChrome(s)
		return nil
	}
	return pg.DeleteBoardIssue(s, iss.Id)
}

// RequestMoveIssueStatus handles closed->active ReopenDialog and issue.status.previewUpdate impact guards.
func (pg *Page) RequestMoveIssueStatus(s *state.App, iss protocol.Issue, to protocol.IssueStatus) {
	if s == nil || iss.Id == "" {
		return
	}
	from := normalizeBoardStatus(iss.Status)
	toNorm := normalizeBoardStatus(to)
	if (from == protocol.IssueStatusDone || from == protocol.IssueStatusCanceled) &&
		toNorm != protocol.IssueStatusDone && toNorm != protocol.IssueStatusCanceled {
		ex := pg.ensureExtra()
		ensureBoardExt(ex).reopen = boardReopenState{
			Open:         true,
			IssueID:      iss.Id,
			IssueTitle:   iss.Title,
			TargetStatus: toNorm,
		}
		ex.bumpChrome(s)
		return
	}
	if prev, err := s.Bridge.Call(context.Background(), protocol.OpIssueStatusPreviewUpdate, protocol.IssueStatusUpdateInput{
		Id:     string(iss.Id),
		Status: toNorm,
	}); err == nil && len(prev.Does) > 0 {
		ex := pg.ensureExtra()
		issID := iss.Id
		ensureBoardExt(ex).impactPreview = boardImpactPreviewState{
			Open:         true,
			Title:        fmt.Sprintf("#%d → %s", iss.Number, issueStatusLabel(s, toNorm)),
			Danger:       toNorm == protocol.IssueStatusCanceled,
			ConfirmLabel: issueStatusLabel(s, toNorm),
			Preview:      prev,
			OnConfirm: func() {
				pg.MoveIssueStatus(s, issID, toNorm)
			},
		}
		ex.bumpChrome(s)
		return
	}
	pg.MoveIssueStatus(s, iss.Id, toNorm)
}

// ConfirmReopenIssue confirms reopening a closed issue with an optional reason via issue.status.update.
func (pg *Page) ConfirmReopenIssue(s *state.App, reason string) {
	ex := pg.ensureExtra()
	ext := ensureBoardExt(ex)
	reopen := ext.reopen
	ext.reopen = boardReopenState{}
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
		_, _ = s.Bridge.Call(context.Background(), protocol.OpIssueStatusUpdate, req)
	}
	ex.bumpAll(s)
}
