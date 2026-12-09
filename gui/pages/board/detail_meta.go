package board

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/blockeditor"
	bizboard "vibevalley.dev/vibevalley/gui/components/biz/board"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) collectOwnerOptions(s *shell.Shell, board *protocol.BoardSlice) []bizboard.OwnerOption {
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
			Ref:          protocol.ActorRef{Kind: protocol.ActorRefKindAgent, Id: id},
			Name:         id,
			RuntimeLabel: rt,
			Ready:        ready,
		})
	}

	if board != nil {
		for _, iss := range board.Issues {
			if iss.AssignedAgent != nil {
				addAgent(*iss.AssignedAgent, true, "agent")
			}
			if iss.Owner != nil && iss.Owner.Kind == protocol.ActorRefKindAgent {
				addAgent(iss.Owner.Id, true, "agent")
			}
		}
	}
	if s != nil && s.Bridge != nil {
		if sessSlice := s.Bridge.Sessions(); sessSlice != nil {
			for _, sess := range sessSlice.Sessions {
				addAgent(sess.Name, true, string(sess.Runtime))
			}
		}
	}
	return opts
}

func (pg *Page) renderIssueRightRailMetaControls(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	board *protocol.BoardSlice,
	iss protocol.Issue,
) {
	nowMs := time.Now().UnixMilli()

	// OwnerPicker
	curOwner := iss.Owner
	if curOwner == nil && iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
		curOwner = &protocol.ActorRef{Kind: protocol.ActorRefKindAgent, Id: *iss.AssignedAgent}
	}
	bizboard.OwnerPicker(p, bizboard.OwnerPickerProps{
		Current: curOwner,
		Options: pg.collectOwnerOptions(s, board),
		OnSelect: func(next *protocol.ActorRef) {
			_ = pg.UpdateIssueOwner(s, iss.Id, next)
		},
	})

	// TagEditor
	bizboard.TagEditor(p, bizboard.TagEditorProps{
		Tags:        iss.Tags,
		Placeholder: uxText(s, "添加标签...", "Add tag..."),
		OnAdd: func(tag string) {
			_ = pg.AddIssueTag(s, iss, tag)
		},
		OnRemove: func(tag string) {
			_ = pg.RemoveIssueTag(s, iss, tag)
		},
	})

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
		Label:        uxText(s, "开始日期", "Start Date"),
		Value:        startPtr,
		NowMs:        nowMs,
		TestIDPrefix: "issue-start",
		OnChange: func(next *int64) {
			_ = pg.UpdateIssueDates(s, iss.Id, next, nil, true, false)
		},
	})
	bizboard.DatePropertyEditor(p, bizboard.DatePropertyEditorProps{
		Label:        uxText(s, "截止日期", "Due Date"),
		Value:        duePtr,
		NowMs:        nowMs,
		TestIDPrefix: "issue-due",
		OnChange: func(next *int64) {
			_ = pg.UpdateIssueDates(s, iss.Id, nil, next, false, true)
		},
	})

	// RelationPicker (Parent, BlockedBy, Relations)
	pg.renderIssueRelationPicker(s, p, board, iss)

	// AttachmentStrip (with image lightbox preview & remove)
	pg.renderIssueAttachmentStrip(s, p, ex, iss)
}

func (pg *Page) renderIssueRelationPicker(
	s *shell.Shell,
	p components.Palette,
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

func (pg *Page) renderIssueAttachmentStrip(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
) {
	pg.extraMu.Lock()
	locals := append([]boardAttachmentItem(nil), ex.localAttachments[iss.Id]...)
	pg.extraMu.Unlock()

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
	bizboard.AttachmentStrip(p, bizboard.AttachmentStripProps{
		Files: files,
		OnPreviewImage: func(att protocol.Attachment) {
			pg.extraMu.Lock()
			ensureBoardExtLocked(ex).lightbox = boardLightboxState{
				Open:    true,
				BlockID: att.Id,
				Src:     "/api/v1/attachment/" + att.Id,
				Caption: att.Name,
			}
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
		},
		OnOpenFile: func(att protocol.Attachment) {
			if pg.OnOpenMarkdownLink != nil {
				pg.OnOpenMarkdownLink(s, "/api/v1/attachment/"+att.Id)
			}
		},
		OnRemove: func(attID string) {
			_ = pg.RemoveIssueAttachment(s, iss, attID)
		},
		OnAttach: func() {
			if s.PickFilesAsync(locales.BoardAttachFiles(), true, func(paths []string) {
				pg.attachPickedIssueFiles(s, iss.Id, paths)
			}) {
				return
			}
			noteBody := fmt.Sprintf("# Issue #%d\n%s\n", iss.Number, iss.Title)
			_ = pg.AttachIssueFile(s, iss.Id, fmt.Sprintf("issue-%d-note.md", iss.Number), "text/markdown", []byte(noteBody))
		},
	})
}

func (pg *Page) renderIssueGitHubAndRunsSection(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
) {
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ghRefs := append([]protocol.GitHubRef(nil), ext.githubByIssue[iss.Id]...)
	runs := append([]protocol.Run(nil), ext.runsByIssue[iss.Id]...)
	hist := ext.historyByIssue[iss.Id]
	convID := ext.conversationByIssue[iss.Id]
	pg.extraMu.Unlock()

	if len(ghRefs) > 0 {
		myui.Column().Label("issue-github-cards").Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
			myui.Textf("GitHub (%d)", len(ghRefs)).Style(
				style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(600), style.TextColor(p.Muted))
			for i, ref := range ghRefs {
				cur := ref
				bizboard.GitHubCard(p, bizboard.GitHubCardProps{
					Item:   cur,
					TestID: fmt.Sprintf("issue-github-card-%d", i),
					OnOpenURL: func(rawURL string) {
						if pg.OnOpenMarkdownLink != nil {
							pg.OnOpenMarkdownLink(s, rawURL)
						}
					},
				})
			}
		})
	}

	actRuns := pg.buildActRunRows(s, iss, runs, hist, convID)
	if len(actRuns) > 0 || convID != "" {
		myui.Column().Label("issue-act-lines").Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
			bizboard.ActLines(p, bizboard.ActLinesProps{
				Runs: actRuns,
				OnOpenSession: func(sessionID string) {
					pg.SetSelectedIssue("")
					s.Navigate(string(shell.RouteProjects) + "/" + sessionID)
				},
				OnOpenChannel: func(channelID string) {
					pg.SetSelectedIssue("")
					s.Navigate("/chat/" + channelID)
				},
			})
		})
	}
}

func (pg *Page) buildActRunRows(
	s *shell.Shell,
	iss protocol.Issue,
	runs []protocol.Run,
	hist *protocol.IssueHistory,
	convID string,
) []bizboard.ActRunRow {
	var rows []bizboard.ActRunRow
	seenSess := make(map[string]struct{})
	if s != nil && s.Bridge != nil {
		if sessSlice := s.Bridge.Sessions(); sessSlice != nil {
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

func (pg *Page) renderIssueActivityFeedPanel(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	issID protocol.IssueId,
	localComments []boardCommentItem,
) {
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	rawComments := append([]protocol.IssueComment(nil), ext.rawCommentsByIssue[issID]...)
	pg.extraMu.Unlock()

	comments := rawComments
	if len(comments) == 0 && len(localComments) > 0 {
		for i, cm := range localComments {
			comments = append(comments, protocol.IssueComment{
				Id:        fmt.Sprintf("local-%d", i),
				IssueId:   issID,
				Author:    protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: cm.Author},
				Body:      cm.Text,
				CreatedAt: cm.At.UnixMilli(),
			})
		}
	}

	if len(comments) == 0 {
		return
	}
	bizboard.IssueActivityFeed(p, bizboard.IssueActivityFeedProps{
		Comments: comments,
		NowMs:    time.Now().UnixMilli(),
		OnDeleteComment: func(commentID string) {
			_ = pg.DeleteIssueComment(s, issID, commentID)
		},
	})
}

func (pg *Page) renderManualEvidenceAttachRow(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
) {
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	rowDraft := ext.evidenceRowDraft
	pathDraft := ext.evidencePathDraft
	side := ext.evidenceSide
	pg.extraMu.Unlock()

	myui.Row().Label("issue-evidence-attach-form").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
		rIn := myui.TextInput(rowDraft)
		rIn.Label("issue-evidence-row-input")
		rIn.Placeholder(uxText(s, "验收行 ID", "Row ID"))
		rIn.Style(style.Width(96), style.Height(26), style.FontSize(11))

		pIn := myui.TextInput(pathDraft)
		pIn.Label("issue-evidence-path-input")
		pIn.Placeholder(uxText(s, "证据路径或附件 ID", "Evidence path / att"))
		pIn.Style(style.Grow(1), style.MinWidth(120), style.Height(26), style.FontSize(11))

		sideLbl := string(side)
		components.ActionButton(sideLbl, components.ButtonGhost, p).Label("issue-evidence-side-toggle").OnClick(func() {
			pg.extraMu.Lock()
			e := ensureBoardExtLocked(ex)
			if e.evidenceSide == protocol.EvidenceSideBefore {
				e.evidenceSide = protocol.EvidenceSideAfter
			} else {
				e.evidenceSide = protocol.EvidenceSideBefore
			}
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
		})
		components.ActionButtonWithIcon("attach", uxText(s, "附加证据", "Attach Evidence"), components.ButtonSecondary, p).
			Label("issue-evidence-attach-btn").
			OnClick(func() {
				rowID := strings.TrimSpace(rowDraft.Peek())
				if rowID == "" {
					rowID = "row-1"
				}
				src := strings.TrimSpace(pathDraft.Peek())
				_ = pg.AttachIssueEvidence(s, iss.Id, rowID, side, "", src, "")
			})
	})
}

func (pg *Page) renderIssueLightboxOverlay(s *shell.Shell, p components.Palette, ex *boardExtraState) {
	pg.extraMu.Lock()
	lb := ensureBoardExtLocked(ex).lightbox
	pg.extraMu.Unlock()
	if !lb.Open {
		return
	}
	blockeditor.VisualReviewLightbox(p, blockeditor.LightboxProps{
		BlockID: lb.BlockID,
		Src:     lb.Src,
		Caption: lb.Caption,
		OnClose: func() {
			pg.extraMu.Lock()
			ensureBoardExtLocked(ex).lightbox = boardLightboxState{}
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
		},
	})
}

func isClosedIssueStatus(st protocol.IssueStatus) bool {
	norm := normalizeBoardStatus(st)
	return slices.Contains([]protocol.IssueStatus{protocol.IssueStatusDone, protocol.IssueStatusCanceled}, norm)
}
