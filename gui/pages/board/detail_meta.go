package board

import (
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) collectOwnerOptions(s *state.App, board *protocol.BoardSlice) []bizboard.OwnerOption {
	seen := make(map[string]struct{})
	opts := []bizboard.OwnerOption{
		{
			Ref:          protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: "user"},
			Name:         locales.CommonYou(),
			RuntimeLabel: "human",
			Ready:        true,
		},
	}
	seen["human:user"] = struct{}{}

	addAgent := func(id string, ready bool, rt string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		key := "agent:" + id
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		opts = append(opts, bizboard.OwnerOption{
			Ref:          protocol.ActorRef{Kind: protocol.ActorRefKindBot, Id: id},
			Name:         id,
			RuntimeLabel: rt,
			Ready:        ready,
		})
	}

	if s != nil && s.Bridge != nil {
		if bots, err := s.Bridge.Call(s.Tasks().Context(), protocol.OpAgentList, protocol.NoInput{}); err == nil {
			for _, ag := range bots {
				if ag.Enabled && !strings.EqualFold(ag.Id, "orchestrator") {
					addAgent(ag.Id, true, ag.Runtime)
				}
			}
		}
	}
	if board != nil {
		for _, iss := range board.Issues {
			if iss.Owner != nil && iss.Owner.Kind == protocol.ActorRefKindBot {
				addAgent(iss.Owner.Id, true, "bot")
			}
		}
	}
	return opts
}

func (pg *Page) renderIssueRightRailCoreProperties(
	s *state.App,
	p design.Palette,
	board *protocol.BoardSlice,
	iss protocol.Issue,
) {
	// OwnerPicker
	bizboard.OwnerPicker(p, bizboard.OwnerPickerProps{
		Current: iss.Owner,
		Options: pg.collectOwnerOptions(s, board),
		OnSelect: func(next *protocol.ActorRef) {
			if err := pg.UpdateIssueOwner(s, iss.Id, next); err != nil {
				s.NotifyError(locales.BoardPropertyUpdateFailed(), err)
			}
		},
	})
}

func (pg *Page) renderIssueRightRailDateAndTagProperties(
	s *state.App,
	p design.Palette,
	iss protocol.Issue,
) {
	// DatePropertyEditor (StartAt & DueAt)
	var startPtr, duePtr *int64
	if iss.StartAt != nil && int64(*iss.StartAt) > 0 {
		v := int64(*iss.StartAt)
		startPtr = &v
	}
	if iss.DueAt != nil && int64(*iss.DueAt) > 0 {
		v := int64(*iss.DueAt)
		duePtr = &v
	}
	bizboard.DatePropertyEditor(p, bizboard.DatePropertyEditorProps{
		Label: locales.BoardStart(),
		Value: startPtr, MaxDay: duePtr,
		TestIDPrefix: "issue-start",
		OnChange: func(next *int64) {
			if err := pg.UpdateIssueDates(s, iss.Id, next, nil, true, false); err != nil {
				s.NotifyError(locales.BoardPropertyUpdateFailed(), err)
			}
		},
	})
	bizboard.DatePropertyEditor(p, bizboard.DatePropertyEditorProps{
		Label: locales.BoardDue(),
		Value: duePtr, MinDay: startPtr,
		TestIDPrefix: "issue-due",
		OnChange: func(next *int64) {
			if err := pg.UpdateIssueDates(s, iss.Id, nil, next, false, true); err != nil {
				s.NotifyError(locales.BoardPropertyUpdateFailed(), err)
			}
		},
	})

	// TagEditor
	bizboard.TagEditor(p, bizboard.TagEditorProps{
		Tags:        iss.Tags,
		Placeholder: locales.BoardAddTag(),
		OnAdd: func(tag string) {
			if err := pg.AddIssueTag(s, iss, tag); err != nil {
				s.NotifyError(locales.BoardPropertyUpdateFailed(), err)
			}
		},
		OnRemove: func(tag string) {
			if err := pg.RemoveIssueTag(s, iss, tag); err != nil {
				s.NotifyError(locales.BoardPropertyUpdateFailed(), err)
			}
		},
	})
}

func (pg *Page) renderIssueRelationPicker(
	s *state.App,
	p design.Palette,
	board *protocol.BoardSlice,
	iss protocol.Issue,
) {
	allIssues := pg.effectiveBoardIssues(board)
	byID := make(map[protocol.IssueId]protocol.Issue, len(allIssues))
	candidates := make([]bizboard.RelationOption, 0, len(allIssues))
	for _, other := range allIssues {
		byID[other.Id] = other
		if other.Id == iss.Id {
			continue
		}
		candidates = append(candidates, bizboard.RelationOption{
			ID:     string(other.Id),
			Number: other.Number,
			Title:  other.Title,
		})
	}
	var parentOpt *bizboard.RelationOption
	if iss.Parent != nil && *iss.Parent != "" {
		if pIss, ok := byID[*iss.Parent]; ok {
			parentOpt = &bizboard.RelationOption{ID: string(pIss.Id), Number: pIss.Number, Title: pIss.Title}
		} else {
			parentOpt = &bizboard.RelationOption{ID: string(*iss.Parent), Title: string(*iss.Parent)}
		}
	}
	blockedBy := make([]bizboard.RelationOption, 0, len(iss.BlockedBy))
	for _, bid := range iss.BlockedBy {
		if bIss, ok := byID[bid]; ok {
			blockedBy = append(blockedBy, bizboard.RelationOption{ID: string(bIss.Id), Number: bIss.Number, Title: bIss.Title})
		} else {
			blockedBy = append(blockedBy, bizboard.RelationOption{ID: string(bid), Title: string(bid)})
		}
	}
	rels := make([]bizboard.RelationItem, 0, len(iss.Relations))
	for _, r := range iss.Relations {
		item := bizboard.RelationItem{
			Kind:    string(r.Kind),
			IssueID: string(r.Issue),
			Title:   string(r.Issue),
		}
		if rIss, ok := byID[r.Issue]; ok {
			item.Number = rIss.Number
			item.Title = rIss.Title
		}
		rels = append(rels, item)
	}
	bizboard.RelationPicker(p, bizboard.RelationPickerProps{
		Parent:     parentOpt,
		BlockedBy:  blockedBy,
		Relations:  rels,
		Candidates: candidates,
		OnSetParent: func(parentID string) {
			_ = pg.SetIssueParent(s, iss.Id, parentID)
		},
		OnToggleBlockedBy: func(blockerID string) {
			_ = pg.ToggleIssueBlockedBy(s, iss, blockerID)
		},
		OnAddRelation: func(kind, targetID string) {
			_ = pg.AddIssueRelation(s, iss, kind, targetID)
		},
		OnRemoveRelation: func(kind, targetID string) {
			_ = pg.RemoveIssueRelation(s, iss, kind, targetID)
		},
		OnOpenIssue: func(targetID string) {
			pg.SelectIssue(s, protocol.IssueId(targetID))
		},
	})
}

func (pg *Page) pickIssueFiles(s *state.App, id protocol.IssueId) {
	if id == "" {
		return
	}
	if !s.PickFilesAsync(locales.BoardAttachFiles(), true, func(paths []string) {
		s.UpdateOnMain(func() { pg.attachPickedIssueFiles(s, id, paths) })
	}) {
		s.NotifyError(locales.BoardUnableToOpenTheFile(), nil)
	}
}

func (pg *Page) issueAttachmentProps(s *state.App, ex *boardExtraState, iss protocol.Issue) bizboard.AttachmentStripProps {
	locals := ex.localAttachments[iss.Id]

	files := append([]protocol.Attachment(nil), iss.Attachments...)
	seen := make(map[string]struct{}, len(files))
	for _, f := range files {
		seen[f.Id] = struct{}{}
	}
	for _, la := range locals {
		if _, ok := seen[la.ID]; ok && la.ID != "" {
			continue
		}
		files = append(files, protocol.Attachment{
			Id:   la.ID,
			Name: la.Name,
			Type: la.Mime,
		})
	}
	return bizboard.AttachmentStripProps{
		Files: files,
		OnPreviewImage: func(att protocol.Attachment) {
			ensureBoardExt(ex).lightbox = boardLightboxState{
				Open:    true,
				BlockID: att.Id,
				Src:     "/api/v1/attachment/" + att.Id,
				Caption: att.Name,
			}
			ex.bumpModalMeta(s)
		},
		OnOpenFile: func(att protocol.Attachment) {
			s.OpenMarkdownLink("/api/v1/attachment/" + att.Id)
		},
		OnRemove: func(attID string) {
			_ = pg.RemoveIssueAttachment(s, iss, attID)
		},
		OnAttach: func() { pg.pickIssueFiles(s, iss.Id) },
	}
}

func (pg *Page) buildActRunRows(
	s *state.App,
	iss protocol.Issue,
	runs []protocol.Run,
	hist *protocol.IssueHistory,
	convID string,
) []bizboard.ActRunRow {
	var rows []bizboard.ActRunRow
	seenSess := make(map[string]struct{})
	if sessSlice := sessionsSlicePeek(s); sessSlice != nil {
		for i := range sessSlice.Sessions {
			sess := sessSlice.Sessions[i]
			if sid, ok := sess.IssueId(); ok && protocol.IssueId(sid) == iss.Id {
				sCopy := protocol.Session{
					Id:      sess.Id,
					Name:    sess.Name,
					Runtime: sess.Runtime,
					Brief:   sess.Brief,
					HiredAt: sess.HiredAt,
					Runs:    sess.Runs,
				}
				seenSess[string(sess.Id)] = struct{}{}
				rows = append(rows, bizboard.ActRunRow{
					Session:   &sCopy,
					ChannelID: convID,
					Label:     sess.Name,
					Live:      sess.Phase.Tag == "working" || sess.Phase.Tag == "starting",
				})
			}
		}
	}
	if hist != nil {
		for i := range hist.Sessions {
			sess := hist.Sessions[i]
			if _, ok := seenSess[string(sess.Id)]; ok {
				continue
			}
			sCopy := sess
			seenSess[string(sess.Id)] = struct{}{}
			rows = append(rows, bizboard.ActRunRow{
				Session:   &sCopy,
				ChannelID: convID,
				Label:     sess.Name,
			})
		}
	}
	for _, r := range runs {
		if _, ok := seenSess[string(r.Session)]; ok {
			continue
		}
		summary := r.Summary
		if summary == "" {
			summary = fmt.Sprintf("Run %s", r.Id)
		}
		rows = append(rows, bizboard.ActRunRow{
			LastRun: &protocol.IssueLastRun{
				StartedAt: r.StartedAt,
				EndedAt:   r.EndedAt,
				Outcome:   r.Outcome,
			},
			ChannelID: convID,
			Label:     summary,
			Live:      r.EndedAt == nil,
		})
	}
	if len(rows) == 0 && (iss.LastRun != nil || convID != "") {
		rows = append(rows, bizboard.ActRunRow{
			LastRun:   iss.LastRun,
			ChannelID: convID,
			Label:     fmt.Sprintf("#%d", iss.Number),
		})
	}
	return rows
}

func (pg *Page) renderIssueLightboxOverlay(s *state.App, p design.Palette, ex *boardExtraState) {
	lb := ensureBoardExt(ex).lightbox
	if !lb.Open {
		return
	}
	blockeditor.VisualReviewLightbox(p, blockeditor.LightboxProps{
		BlockID: lb.BlockID,
		Src:     lb.Src,
		Caption: lb.Caption,
		OnClose: func() {
			ensureBoardExt(ex).lightbox = boardLightboxState{}
			ex.bumpModalMeta(s)
		},
	})
}

func isClosedIssueStatus(st protocol.IssueStatus) bool {
	norm := normalizeBoardStatus(st)
	return slices.Contains([]protocol.IssueStatus{protocol.IssueStatusDone, protocol.IssueStatusCanceled}, norm)
}
