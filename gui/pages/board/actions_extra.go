package board

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	bizboard "vibevalley.dev/vibevalley/gui/components/biz/board"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// SaveIssueBodyBlocks persists edited DocBlocks into structure/doc.json via note.file.write.
func (pg *Page) SaveIssueBodyBlocks(s *shell.Shell, noteID protocol.NoteId, blocks []protocol.DocBlock) error {
	if s == nil || s.Bridge == nil || noteID == "" {
		return nil
	}
	doc := note.DocDocument{
		Version: note.DocSchemaVersion,
		Blocks:  blocks,
	}
	rawBytes, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ext.bodyDocBlocks[noteID] = append([]protocol.DocBlock(nil), blocks...)
	pg.extraMu.Unlock()

	mime := "application/json"
	origin := "board-editor"
	_, err = s.Bridge.Call(context.Background(), protocol.EndpointNoteFileWrite.Op(), protocol.NoteFileWriteRequest{
		ID:     noteID,
		Origin: &origin,
		Files: []protocol.NoteFileWriteItem{{
			Path:    note.DocFilePath,
			Content: string(rawBytes),
			Mime:    &mime,
		}},
	})
	ex.bumpModalMeta(s)
	return err
}

// ApplyIssueBodyOps applies incremental CRDT DocMutationOps via note.doc.applyOps.
func (pg *Page) ApplyIssueBodyOps(s *shell.Shell, noteID protocol.NoteId, ops []protocol.DocMutationOp) error {
	if s == nil || s.Bridge == nil || noteID == "" || len(ops) == 0 {
		return nil
	}
	origin := "board-editor"
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointNoteDocApplyOps.Op(), protocol.NoteDocApplyOpsRequest{
		ID:     noteID,
		Ops:    ops,
		Origin: &origin,
	})
	ex := pg.ensureExtra()
	if err == nil && len(raw.Payload) > 0 {
		var dv protocol.DocView
		if json.Unmarshal(raw.Payload, &dv) == nil && len(dv.Blocks) > 0 {
			pg.extraMu.Lock()
			ensureBoardExtLocked(ex).bodyDocBlocks[noteID] = dv.Blocks
			pg.extraMu.Unlock()
		}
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
		pg.ensureExtra().bumpModalMeta(s)
	}
	return err
}

func (pg *Page) removeCachedSuggestion(noteID protocol.NoteId, sugID protocol.SuggestionId) {
	ex := pg.ensureExtra()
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
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointNoteCreate.Op(), req)
	ex := pg.ensureExtra()
	if err != nil {
		pg.extraMu.Lock()
		ex.statusNotice = locales.BoardUpdateFailed() + err.Error()
		pg.extraMu.Unlock()
		ex.bumpModalMeta(s)
		return "", err
	}
	var created protocol.Note
	if len(raw.Payload) > 0 && json.Unmarshal(raw.Payload, &created) == nil && created.ID != "" {
		issCopy := iss
		issCopy.BodyNoteId = created.ID
		pg.LoadIssueBodyDoc(s, issCopy)
		s.Bump()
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
	ex := pg.ensureExtra()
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

// UpdateIssueOwner updates Owner (and AssignedAgent when agent) via issue.update.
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
	pg.ensureExtra().bumpModalMeta(s)
	s.Bump()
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
	pg.ensureExtra().bumpModalMeta(s)
	s.Bump()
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
	pg.ensureExtra().bumpModalMeta(s)
	s.Bump()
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
	pg.ensureExtra().bumpModalMeta(s)
	s.Bump()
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
	pg.ensureExtra().bumpModalMeta(s)
	s.Bump()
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
	pg.ensureExtra().bumpModalMeta(s)
	s.Bump()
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
	pg.ensureExtra().bumpModalMeta(s)
	s.Bump()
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
	pg.ensureExtra().bumpModalMeta(s)
	s.Bump()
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
	ex := pg.ensureExtra()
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
	ex.bumpModalMeta(s)
	s.Bump()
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
		ex := pg.ensureExtra()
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

// AttachIssueEvidence attaches before/after visual evidence to an acceptance row via issue.evidence.attach.
func (pg *Page) AttachIssueEvidence(s *shell.Shell, issueID protocol.IssueId, rowID string, side protocol.EvidenceSide, label, sourcePath, attachmentID string) error {
	if s == nil || s.Bridge == nil || issueID == "" || strings.TrimSpace(rowID) == "" {
		return nil
	}
	if side == "" {
		side = protocol.EvidenceSideAfter
	}
	req := protocol.IssueEvidenceInput{
		Id:   string(issueID),
		Row:  strings.TrimSpace(rowID),
		Side: side,
	}
	if lbl := strings.TrimSpace(label); lbl != "" {
		req.Label = &lbl
	}
	if sp := strings.TrimSpace(sourcePath); sp != "" {
		req.SourcePath = &sp
	}
	if aid := strings.TrimSpace(attachmentID); aid != "" {
		req.AttachmentId = &aid
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueEvidenceAttach.Op(), req)
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardUploadFailed() + err.Error()
	} else {
		ex.statusNotice = uxText(s, "已附加验收证据", "Evidence attached")
	}
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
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
	summary := uxText(s, "建议排期并进入待办", "Suggest moving from Backlog to Todo")
	todoStatus := protocol.IssueStatusTodo
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueTriageSuggest.Op(), protocol.BacklogTriageSuggestInput{
		IssueId: string(issueID),
		Reason:  "board-pulse-triage",
		Summary: &summary,
		Patch:   protocol.TriagePatch{Status: &todoStatus},
	})
	if err == nil {
		ex := pg.ensureExtra()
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
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointIssuePreviewDelete.Op(), protocol.IssueDeleteInput{
		Id: string(iss.Id),
	})
	if err == nil && len(raw.Payload) > 0 {
		var prev protocol.Preview
		if json.Unmarshal(raw.Payload, &prev) == nil && len(prev.Does) > 0 {
			ex := pg.ensureExtra()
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
		ex := pg.ensureExtra()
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
	if s.Bridge != nil {
		raw, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueStatusPreviewUpdate.Op(), protocol.IssueStatusUpdateInput{
			Id:     string(iss.Id),
			Status: toNorm,
		})
		if err == nil && len(raw.Payload) > 0 {
			var prev protocol.Preview
			if json.Unmarshal(raw.Payload, &prev) == nil && len(prev.Does) > 0 {
				ex := pg.ensureExtra()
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
		}
	}
	pg.MoveIssueStatus(s, iss.Id, toNorm)
}

// ConfirmReopenIssue confirms reopening a closed issue with an optional reason via issue.status.update.
func (pg *Page) ConfirmReopenIssue(s *shell.Shell, reason string) {
	ex := pg.ensureExtra()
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
	ex.bumpChrome(s)
	ex.bumpModalMeta(s)
	if s != nil {
		s.Bump()
	}
}
