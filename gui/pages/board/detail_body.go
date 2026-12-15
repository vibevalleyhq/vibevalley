package board

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// renderIssueBodySection renders I1:
// - When iss.BodyNoteId is materialized (not synthetic): open suggestions banner + blockeditor.RenderBlockTree + RenderBaseEmbed mounting AcceptanceTable & AcceptanceProgressMark.
// - When unmaterialized: rich.RenderMarkdown + clickable NoteLinkPills + inline edit toggle + one-click materialize button.
func (pg *Page) renderIssueBodySection(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	lookupIssue issueLookupFn,
	previewMemo *myui.Memo[bool],
	autoSaveIssue func(),
) {
	myui.DynamicOn(func() string {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.modalMetaRev.Get()
		iss, _, _, _ := lookupIssue()
		if iss == nil {
			return ""
		}
		if !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
			return "mat:" + string(iss.Id) + ":" + string(iss.BodyNoteId)
		}
		return "raw:" + string(iss.Id)
	}, func(bodyKey string) {
		if bodyKey == "" {
			return
		}
		if strings.HasPrefix(bodyKey, "mat:") {
			myui.Dynamic(func() {
				shell.TrackSeqSig(s.BoardSeq)
				s.TrackRev()
				_ = ex.modalMetaRev.Get()
				iss, board, _, _ := lookupIssue()
				if iss == nil {
					return
				}
				pg.renderMaterializedBodyEditor(s, p, ex, *iss, board)
			})
			return
		}
		pg.renderUnmaterializedBodyEditor(s, p, ex, lookupIssue, previewMemo, autoSaveIssue)
	})
}

func (pg *Page) renderMaterializedBodyEditor(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
	board *protocol.BoardSlice,
) {
	bodyID := iss.BodyNoteId
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	blocks := append([]protocol.DocBlock(nil), ext.bodyDocBlocks[bodyID]...)
	sugs := append([]protocol.Suggestion(nil), ext.bodySuggestions[bodyID]...)
	comments := append([]protocol.NoteCommentThread(nil), ext.bodyComments[bodyID]...)
	rawPeers := append([]protocol.NotePresence(nil), ext.bodyPresences[bodyID]...)
	railOpen := ext.bodyCommentRailOpen
	railTab := ext.bodyCommentRailTab
	activeCommentID := ext.bodyActiveCommentID
	var draftCopy *blockeditor.PendingCommentDraft
	if ext.bodyCommentDraft != nil {
		cp := *ext.bodyCommentDraft
		draftCopy = &cp
	}
	draftSig := ext.bodyCommentDraftSig
	replySig := ext.bodyCommentReplySig
	boundsReg := ext.bodyBlockBounds
	var initialCaret *int
	if ext.bodyPendingCaret >= 0 {
		c := ext.bodyPendingCaret
		ext.bodyPendingCaret = -1
		initialCaret = &c
	}
	editID := ext.bodyEditBlockID
	editDraft := ext.bodyEditDraft
	selMap := make(map[string]bool, len(ext.bodySelectedIDs))
	maps.Copy(selMap, ext.bodySelectedIDs)
	pg.extraMu.Unlock()

	var peers []blockeditor.BlockPresence
	for _, pr := range rawPeers {
		if pr.ID == "" {
			continue
		}
		bid := ""
		if pr.NodeId != nil {
			bid = *pr.NodeId
		}
		colHex := ""
		if pr.Color != nil {
			colHex = *pr.Color
		}
		peers = append(peers, blockeditor.BlockPresence{
			BlockID:   bid,
			ActorID:   pr.ID,
			Name:      pr.Name,
			IsAgent:   strings.HasPrefix(pr.ID, "agent"),
			ColorHex:  colHex,
			Offset:    pr.Offset,
			EndOffset: pr.EndOffset,
		})
	}
	openComments := 0
	for _, th := range comments {
		if th.Status == protocol.NoteCommentStatusOpen {
			openComments++
		}
	}

	myui.Column().Label("issue-body-block-editor").Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
		pg.renderBodyCollabToolbar(s, p, ex, openComments, len(sugs), railOpen, peers)
		if len(sugs) > 0 {
			pg.renderBodySuggestionsBanner(s, p, iss, sugs)
		}

		if len(blocks) == 0 {
			myui.Row().Style(style.Width(style.Percent(100)), style.Padding(10), style.Gap(8), style.Align(style.Center),
				style.Radius(design.DefaultRadii.MD), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
				myui.Text(uxText(s, "已关联正文文档，点击添加段落块。", "Linked body document — add a block to start editing.")).Style(
					style.Grow(1), design.FontSans(), style.FontSize(12), style.TextColor(p.Muted))
				design.ActionButtonWithIcon("add", uxText(s, "添加段落", "Add Paragraph"), design.ButtonSecondary, p).
					Label("issue-body-add-first-block").
					OnClick(func() {
						blk := blockeditor.DefaultBlockForKind(protocol.BlockKindTypeProse)
						_ = pg.SaveIssueBodyBlocks(s, bodyID, []protocol.DocBlock{blk})
					})
			})
		}

		var issuesList []protocol.Issue
		if board != nil {
			issuesList = board.Issues
		}

		ctx := &blockeditor.DocContext{
			NoteID:           string(bodyID),
			DocTitle:         iss.Title,
			Blocks:           blocks,
			Embedded:         true,
			EditingBlockID:   editID,
			EditDraft:        editDraft,
			InitialCaret:     initialCaret,
			SelectedBlockIDs: selMap,
			Issues:           issuesList,
			Presences:        peers,
			Comments:         comments,
			ActiveCommentID:  activeCommentID,
			Suggestions:      sugs,
			BlockBounds:      boundsReg,
			RenderBaseEmbed: func(noteID, _ string) bool {
				pg.renderIssueAcceptanceCard(s, p, ex, iss, protocol.NoteId(noteID))
				return true
			},
			OnStartEdit: func(blockID, initialText string) {
				pg.extraMu.Lock()
				ext := ensureBoardExtLocked(ex)
				ext.bodyEditBlockID = blockID
				pg.extraMu.Unlock()
				editDraft.Set(initialText)
				ex.bumpModalMeta(s)
			},
			OnStartEditAt: func(blockID, initialText string, caretOffset int) {
				pg.extraMu.Lock()
				ext := ensureBoardExtLocked(ex)
				ext.bodyEditBlockID = blockID
				ext.bodyPendingCaret = caretOffset
				pg.extraMu.Unlock()
				editDraft.Set(initialText)
				ex.bumpModalMeta(s)
			},
			OnCancelEdit: func(_ string) {
				pg.extraMu.Lock()
				ensureBoardExtLocked(ex).bodyEditBlockID = ""
				pg.extraMu.Unlock()
				ex.bumpModalMeta(s)
			},
			OnCommitEdit: func(blockID, text string) {
				pg.extraMu.Lock()
				ensureBoardExtLocked(ex).bodyEditBlockID = ""
				pg.extraMu.Unlock()
				next := updateBlockTextInTree(blocks, blockID, text)
				_ = pg.SaveIssueBodyBlocks(s, bodyID, next)
			},
			OnUpdateBlock: func(updated protocol.DocBlock) {
				next := replaceBlockInTree(blocks, updated)
				_ = pg.SaveIssueBodyBlocks(s, bodyID, next)
			},
			OnInsertBlockAfter: func(afterID string, blk protocol.DocBlock) {
				next := insertBlockAfterInTree(blocks, afterID, blk)
				_ = pg.SaveIssueBodyBlocks(s, bodyID, next)
			},
			OnDeleteBlock: func(blockID string) {
				next := deleteBlockFromTree(blocks, blockID)
				op := protocol.DocMutationOp{
					Op:          protocol.DocMutationOpDeleteBlock,
					DeleteBlock: &protocol.DocMutationDeleteBlock{BlockId: blockID},
				}
				_ = pg.ApplyIssueBodyOps(s, bodyID, []protocol.DocMutationOp{op})
				_ = pg.SaveIssueBodyBlocks(s, bodyID, next)
			},
			OnMoveBlock: func(blockID string, up bool) {
				next := moveBlockInTree(blocks, blockID, up)
				_ = pg.SaveIssueBodyBlocks(s, bodyID, next)
			},
			OnIndentBlock: func(blockID string) {
				if next, ok := blockeditor.IndentBlock(blocks, blockID); ok {
					_ = pg.SaveIssueBodyBlocks(s, bodyID, next)
				}
			},
			OnOutdentBlock: func(blockID string) {
				if next, ok := blockeditor.OutdentBlock(blocks, blockID); ok {
					_ = pg.SaveIssueBodyBlocks(s, bodyID, next)
				}
			},
			OnDropBlock: func(draggedID, targetID string, edge blockeditor.DropEdge) {
				next := blockeditor.ApplyDropEdge(blocks, draggedID, targetID, edge)
				_ = pg.SaveIssueBodyBlocks(s, bodyID, next)
			},
			OnSplitBlock: func(blockID, beforeText, afterText string) {
				next, newID := splitBlockInTree(blocks, blockID, beforeText, afterText)
				pg.extraMu.Lock()
				ext := ensureBoardExtLocked(ex)
				ext.bodyEditBlockID = newID
				ext.bodyPendingCaret = 0
				pg.extraMu.Unlock()
				editDraft.Set(afterText)
				_ = pg.SaveIssueBodyBlocks(s, bodyID, next)
			},
			OnMergeBackward: func(blockID, currentText string) bool {
				next, prevID, caret, ok := mergeBackwardInTree(blocks, blockID, currentText)
				if !ok {
					return false
				}
				pg.extraMu.Lock()
				ext := ensureBoardExtLocked(ex)
				ext.bodyEditBlockID = prevID
				ext.bodyPendingCaret = caret
				pg.extraMu.Unlock()
				_ = pg.SaveIssueBodyBlocks(s, bodyID, next)
				return true
			},
			OnTableMutate: func(blockID, op string, a, b int32, text *string) {
				next := mutateTableInTree(blocks, blockID, op, a, b, text)
				_ = pg.SaveIssueBodyBlocks(s, bodyID, next)
			},
			OnAddComment: func(blockID string, startOffset, endOffset uint32, quote string) {
				pg.beginBodyCommentDraft(s, ex, blockID, startOffset, endOffset, quote)
			},
			OnSelectComment: func(commentID string) {
				pg.extraMu.Lock()
				ext := ensureBoardExtLocked(ex)
				ext.bodyActiveCommentID = commentID
				ext.bodyCommentRailOpen = true
				ext.bodyCommentRailTab = blockeditor.CommentRailTabComments
				pg.extraMu.Unlock()
				ex.bumpModalMeta(s)
			},
			OnAcceptSuggestion: func(sugID string) {
				_ = pg.AcceptBodySuggestion(s, iss, protocol.SuggestionId(sugID))
			},
			OnRejectSuggestion: func(sugID string) {
				_ = pg.RejectBodySuggestion(s, bodyID, protocol.SuggestionId(sugID))
			},
			OnNavigateNote: func(targetNoteID string) {
				if targetNoteID != "" {
					s.OpenTarget(shell.RouteNotes, targetNoteID)
				}
			},
			OnNavigateIssue: func(num uint32) {
				if board != nil {
					for _, cand := range board.Issues {
						if cand.Number == int64(num) {
							pg.SelectIssue(s, cand.Id)
							return
						}
					}
				}
			},
			OnOpenURL: func(rawURL string) {
				if pg.OnOpenMarkdownLink != nil {
					pg.OnOpenMarkdownLink(s, rawURL)
				}
			},
			OnOpenLightbox: func(blockID, src, caption string) {
				pg.extraMu.Lock()
				ensureBoardExtLocked(ex).lightbox = boardLightboxState{
					Open:    true,
					BlockID: blockID,
					Src:     src,
					Caption: caption,
				}
				pg.extraMu.Unlock()
				ex.bumpModalMeta(s)
			},
		}
		if len(blocks) > 0 || railOpen {
			myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(16), style.Align(style.Start)).Children(func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					if len(blocks) > 0 {
						blockeditor.RenderBlockTree(p, ctx)
					}
				})
				if railOpen {
					blockeditor.CommentRail(p, blockeditor.CommentRailProps{
						ActiveTab:       railTab,
						Width:           260,
						Peers:           peers,
						Comments:        comments,
						ActiveCommentID: activeCommentID,
						Draft:           draftCopy,
						DraftText:       draftSig,
						ReplyText:       replySig,
						Suggestions:     sugs,
						ScrollState:     s.ScrollState("board:comment-rail:" + bodyID + ":" + string(railTab)),
						NowMs:           time.Now().UnixMilli(),
						OnTabChange: func(next blockeditor.CommentRailTab) {
							pg.extraMu.Lock()
							ensureBoardExtLocked(ex).bodyCommentRailTab = next
							pg.extraMu.Unlock()
							ex.bumpModalMeta(s)
						},
						OnSubmitDraft: func(draft blockeditor.PendingCommentDraft, body string) {
							pg.submitBodyCommentDraft(s, ex, bodyID, draft, body)
						},
						OnCancelDraft: func() {
							pg.extraMu.Lock()
							ensureBoardExtLocked(ex).bodyCommentDraft = nil
							pg.extraMu.Unlock()
							ex.bumpModalMeta(s)
						},
						OnSelectComment: func(cid string) {
							pg.extraMu.Lock()
							ensureBoardExtLocked(ex).bodyActiveCommentID = cid
							pg.extraMu.Unlock()
							ex.bumpModalMeta(s)
						},
						OnReplyComment: func(cid, body string) {
							pg.replyBodyComment(s, ex, bodyID, cid, body)
						},
						OnResolveComment: func(cid string, resolved bool) {
							pg.resolveBodyComment(s, ex, bodyID, cid, resolved)
						},
						OnDeleteComment: func(cid string) {
							pg.deleteBodyComment(s, ex, bodyID, cid)
						},
						OnAcceptSuggestion: func(sugID string) {
							_ = pg.AcceptBodySuggestion(s, iss, protocol.SuggestionId(sugID))
						},
						OnRejectSuggestion: func(sugID string) {
							_ = pg.RejectBodySuggestion(s, bodyID, protocol.SuggestionId(sugID))
						},
					})
				}
			})
		}
	})
}

func (pg *Page) renderBodySuggestionsBanner(
	s *shell.Shell,
	p design.Palette,
	iss protocol.Issue,
	sugs []protocol.Suggestion,
) {
	myui.Column().Label("issue-body-suggestions").Style(
		style.Width(style.Percent(100)),
		style.Padding(10, 12),
		style.Gap(8),
		style.Radius(design.DefaultRadii.LG),
		style.Background(p.WarnSoft),
		style.BorderWidth(1),
		style.BorderColor(p.Wheat.Alpha(0.45)),
	).Children(func() {
		myui.Textf("%s (%d)", uxText(s, "待处理正文修改建议", "Open Body Suggestions"), len(sugs)).Style(
			design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightMedium), style.TextColor(p.WarnInk))
		for _, sg := range sugs {
			cur := sg
			myui.Row().Label("issue-suggestion-"+string(cur.ID)).Style(
				style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8),
			).Children(func() {
				myui.Textf("%s · %s", cur.Author, cur.Path).Style(
					style.Grow(1), style.MinWidth(0), design.FontSans(), style.FontSize(12), style.TextColor(p.Ink))
				myui.Row().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
					design.ActionButton(uxText(s, "采纳", "Accept"), design.ButtonPrimary, p).
						Label("issue-suggestion-accept-" + string(cur.ID)).
						OnClick(func() {
							_ = pg.AcceptBodySuggestion(s, iss, cur.ID)
						})
					design.ActionButton(uxText(s, "拒绝", "Reject"), design.ButtonGhost, p).
						Label("issue-suggestion-reject-" + string(cur.ID)).
						OnClick(func() {
							_ = pg.RejectBodySuggestion(s, iss.BodyNoteId, cur.ID)
						})
				})
			})
		}
	})
}

func (pg *Page) renderUnmaterializedBodyEditor(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	lookupIssue issueLookupFn,
	previewMemo *myui.Memo[bool],
	autoSaveIssue func(),
) {
	myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
		myui.Show(previewMemo, func() {
			myui.Dynamic(func() {
				previewBody := ex.editDesc.Get()
				if strings.TrimSpace(previewBody) == "" {
					previewBody = locales.BoardNoDescription()
				}
				myui.Column().Label("issue-body-preview").Style(
					style.Width(style.Percent(100)),
					style.Padding(8, 10),
					style.Gap(8),
					style.Radius(design.DefaultRadii.MD),
					style.Background(p.Side),
				).Children(func() {
					rich.VvMarkdown(p, rich.VvMarkdownProps{
						Source:    previewBody,
						Size:      rich.MarkdownSizeDoc,
						Cache:     s.Env.LayoutCache,
						Highlight: widgets.ShikiHighlight,
						OnLinkPress: func(ev rich.VvLinkPressEvent) {
							if pg.OnOpenMarkdownLink != nil {
								pg.OnOpenMarkdownLink(s, ev.URL)
							}
						},
						OnNotePress: func(ev rich.VvNotePressEvent) {
							if ev.ID != "" {
								s.OpenTarget(shell.RouteNotes, ev.ID)
							}
						},
						OnIssuePress: func(ev rich.VvIssuePressEvent) {
							if ev.Number > 0 && s.Bridge != nil {
								if b := s.Bridge.Board(); b != nil {
									for _, cand := range b.Issues {
										if cand.Number == int64(ev.Number) {
											pg.SelectIssue(s, cand.Id)
											return
										}
									}
								}
							}
						},
					})
					pg.renderNoteLinkPills(s, p, previewBody)
				})
			})
		}, func() {
			descIn := design.HeadlessTextArea(ex.editDesc)
			descIn.Label("issue-edit-desc")
			descIn.Lines(3, 14)
			descIn.Placeholder(locales.BoardMarkdownBodySupportsChecklists())
			descIn.Style(
				style.Width(style.Percent(100)),
				style.MinHeight(64),
				style.Padding(6, 6),
				style.Radius(design.DefaultRadii.SM),
				style.Background(style.Transparent),
				style.BorderWidth(0),
				style.Hover(style.Background(p.Hover.Alpha(0.5))),
				style.Focused(style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)),
				design.FontSans(),
				style.FontSize(13),
				style.LineHeight(1.55),
				style.TextColor(p.Ink),
			)
			descIn.OnFocusLeave(autoSaveIssue)
		})

		myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			design.ActionButtonWithIcon("notes", uxText(s, "升级为块级文档", "Materialize Body Note"), design.ButtonSecondary, p).
				Label("issue-materialize-body-note").
				OnClick(func() {
					if curIss, _, _, _ := lookupIssue(); curIss != nil {
						_, _ = pg.MaterializeIssueBodyNote(s, *curIss)
					}
				})
		})
	})
}

func (pg *Page) renderNoteLinkPills(s *shell.Shell, p design.Palette, markdown string) {
	tokens := rich.ScanInlineEntities(markdown, false)
	var pills []rich.InlineEntityToken
	for _, tk := range tokens {
		if tk.Kind == rich.InlineEntityNote || tk.Kind == rich.InlineEntityIssue {
			pills = append(pills, tk)
		}
	}
	if len(pills) == 0 {
		return
	}
	myui.Row().Label("issue-note-link-pills").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
		for _, tk := range pills {
			cur := tk
			lbl := cur.NoteLabel
			targetKey := cur.NoteID
			if cur.Kind == rich.InlineEntityIssue {
				lbl = fmt.Sprintf("#%d", cur.IssueNumber)
				targetKey = fmt.Sprintf("issue-%d", cur.IssueNumber)
			} else if lbl == "" {
				lbl = cur.NoteID
			}
			myui.ButtonBase().
				Label("note-link-pill-"+targetKey).
				Style(
					style.Direction(style.Horizontal),
					style.Height(22),
					style.PaddingX(8),
					style.Gap(4),
					style.Align(style.Center),
					style.Radius(design.DefaultRadii.Full),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Cursor(style.CursorPointer),
					style.Hover(style.BorderColor(p.Accent)),
				).
				OnClick(func() {
					if cur.Kind == rich.InlineEntityNote && cur.NoteID != "" {
						s.OpenTarget(shell.RouteNotes, cur.NoteID)
					} else if cur.Kind == rich.InlineEntityIssue && cur.IssueNumber > 0 && s.Bridge != nil {
						if b := s.Bridge.Board(); b != nil {
							for _, cand := range b.Issues {
								if cand.Number == int64(cur.IssueNumber) {
									pg.SelectIssue(s, cand.Id)
									return
								}
							}
						}
					}
				}).
				Children(func() {
					design.TagWithIcon("notes", lbl, design.TagToneInfo, p)
				})
		}
	})
}

func (pg *Page) renderIssueAcceptanceCard(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
	embedNoteID protocol.NoteId,
) {
	accID := embedNoteID
	if accID == "" && iss.AcceptanceNoteId != nil {
		accID = *iss.AcceptanceNoteId
	}
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	rows := append([]bizboard.AcceptanceRow(nil), ext.acceptanceRows[accID]...)
	filter := ext.acceptanceFilter
	pg.extraMu.Unlock()

	if len(rows) == 0 && iss.Acceptance != nil && iss.Acceptance.Total > 0 {
		myui.Column().Label("issue-acceptance-progress").Style(
			style.Gap(6), style.Padding(12), style.Radius(design.DefaultRadii.LG), style.Background(p.Well),
		).Children(func() {
			bizboard.AcceptanceProgressMark(p, *iss.Acceptance)
		})
		return
	}
	if len(rows) == 0 {
		return
	}

	prog := bizboard.ComputeAcceptanceProgress(rows)
	myui.Column().Label("issue-acceptance-table-wrap").Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
		bizboard.AcceptanceProgressMark(p, prog)
		var preview func()
		if iss.DeliveryEvidence != nil || iss.PullRequest != nil {
			preview = func() { pg.getUX().evidenceOpen.Set(true) }
		}
		bizboard.AcceptanceTable(p, bizboard.AcceptanceTableProps{
			Title:    locales.BoardAcceptance(),
			Rows:     rows,
			Progress: &prog,
			Filter:   filter,
			OnChangeFilter: func(next string) {
				pg.extraMu.Lock()
				ensureBoardExtLocked(ex).acceptanceFilter = next
				pg.extraMu.Unlock()
				ex.bumpModalMeta(s)
			},
			OnSetResult: func(rowID string, next protocol.AcceptanceResult) {
				_ = pg.UpdateAcceptanceRowResult(s, iss, rowID, next)
			},
			OnStartReview: preview,
		})
	})
}

func (pg *Page) renderIssueChecklistBlock(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	lookupIssue issueLookupFn,
) {
	myui.Dynamic(func() {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		checklist := ParseMarkdownChecklist(ex.editDesc.Get())
		iss, _, _, _ := lookupIssue()
		if len(checklist) == 0 || iss == nil {
			return
		}
		checkedCount := 0
		for _, it := range checklist {
			if it.Checked {
				checkedCount++
			}
		}
		pct := float32(checkedCount) / float32(len(checklist)) * 100.0
		myui.Column().Label("issue-markdown-checklist").Style(style.Gap(4)).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(locales.BoardAcceptance()).Style(
					design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
				myui.Textf("%d/%d", checkedCount, len(checklist)).
					Label("issue-checklist-progress").
					Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Accent))
			})
			myui.Box().Style(style.Width(style.Percent(100)), style.Height(4), style.Radius(design.DefaultRadii.SM), style.Background(p.Line)).Children(func() {
				myui.Box().Style(style.Width(style.Percent(pct)), style.Height(4), style.Radius(design.DefaultRadii.SM), style.Background(p.Accent))
			})
			issCopy := *iss
			for _, item := range checklist {
				cur := item
				boxBg, boxBorder, textCol := p.Page, p.LineStrong, p.Ink
				if cur.Checked {
					boxBg, boxBorder, textCol = p.Accent, p.Accent, p.Muted
				}
				myui.ButtonBase().
					Label(fmt.Sprintf("issue-checklist-%d", cur.Index)).
					Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(4, 6, 4, 6),
						style.Gap(8), style.Align(style.Center), style.Justify(style.Start),
						style.Radius(design.DefaultRadii.MD), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
					OnClick(func() { pg.ToggleIssueChecklistItem(s, issCopy, cur.Index) }).
					Children(func() {
						myui.Box().Style(style.Width(15), style.Height(15), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
							style.Radius(design.DefaultRadii.SM), style.Background(boxBg), style.BorderWidth(1), style.BorderColor(boxBorder)).Children(func() {
							if cur.Checked {
								design.Icon("check", 10, p.OnAccent)
							}
						})
						textAttrs := []style.Attr{style.Grow(1), style.MinWidth(0), design.FontSans(), style.FontSize(12), style.TextColor(textCol)}
						if cur.Checked {
							textAttrs = append(textAttrs, style.Strikethrough(true))
						}
						myui.Text(cur.Text).Style(textAttrs...)
					})
			}
		})
	})
}

func updateBlockTextInTree(blocks []protocol.DocBlock, blockID, text string) []protocol.DocBlock {
	out := make([]protocol.DocBlock, len(blocks))
	for i, blk := range blocks {
		if blk.ID == blockID {
			if ptr := blk.Kind.PrimaryTextPtr(); ptr != nil {
				*ptr = text
			}
		}
		if blk.Children != nil && len(*blk.Children) > 0 {
			ch := updateBlockTextInTree(*blk.Children, blockID, text)
			blk.Children = &ch
		}
		out[i] = blk
	}
	return out
}

func replaceBlockInTree(blocks []protocol.DocBlock, target protocol.DocBlock) []protocol.DocBlock {
	out := make([]protocol.DocBlock, len(blocks))
	for i, blk := range blocks {
		if blk.ID == target.ID {
			out[i] = target
			continue
		}
		if blk.Children != nil && len(*blk.Children) > 0 {
			ch := replaceBlockInTree(*blk.Children, target)
			blk.Children = &ch
		}
		out[i] = blk
	}
	return out
}

func insertBlockAfterInTree(blocks []protocol.DocBlock, afterID string, inserted protocol.DocBlock) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks)+1)
	found := false
	for _, blk := range blocks {
		if blk.Children != nil && len(*blk.Children) > 0 {
			ch := insertBlockAfterInTree(*blk.Children, afterID, inserted)
			blk.Children = &ch
		}
		out = append(out, blk)
		if blk.ID == afterID {
			out = append(out, inserted)
			found = true
		}
	}
	if !found && afterID == "" {
		out = append(out, inserted)
	}
	return out
}

func deleteBlockFromTree(blocks []protocol.DocBlock, blockID string) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks))
	for _, blk := range blocks {
		if blk.ID == blockID {
			continue
		}
		if blk.Children != nil && len(*blk.Children) > 0 {
			ch := deleteBlockFromTree(*blk.Children, blockID)
			blk.Children = &ch
		}
		out = append(out, blk)
	}
	return out
}

func moveBlockInTree(blocks []protocol.DocBlock, blockID string, up bool) []protocol.DocBlock {
	out := append([]protocol.DocBlock(nil), blocks...)
	for i := range out {
		if out[i].ID == blockID {
			if up && i > 0 {
				out[i-1], out[i] = out[i], out[i-1]
			} else if !up && i+1 < len(out) {
				out[i], out[i+1] = out[i+1], out[i]
			}
			return out
		}
	}
	return out
}
