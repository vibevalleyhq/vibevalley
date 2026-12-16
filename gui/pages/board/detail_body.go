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
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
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
	if !ext.bodyDocLoaded[bodyID] {
		failed := ext.bodyLoadFailed[bodyID]
		pg.extraMu.Unlock()
		if failed {
			design.ActionButtonWithIcon("refresh", uxText(s, "无法读取正文，重试", "Unable to load description · Retry"), design.ButtonSecondary, p).Label("issue-body-retry-load").OnClick(func() { pg.ensureIssueBodyDocLoaded(s, iss) })
		} else {
			myui.Text(uxText(s, "正在读取正文…", "Loading description…")).Style(style.TextColor(p.Muted))
		}
		return
	}
	failed := ext.bodyFailed[bodyID]
	blocks := ext.bodyDocBlocks[bodyID]
	slash := ext.bodySlash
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

		if failed {
			myui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
				myui.Text(uxText(s, "正文未保存 · 草稿仅在本窗口", "Unsaved · Draft in this window")).Style(style.TextColor(p.Ink))
				design.ActionButton(uxText(s, "重试", "Retry"), design.ButtonSecondary, p).Label("issue-body-retry").OnClick(func() { _ = pg.SaveIssueBodyBlocks(s, bodyID, pg.bodyBlocks(ex, bodyID)) })
				design.ActionButton(uxText(s, "复制草稿", "Copy draft"), design.ButtonSecondary, p).Label("issue-body-copy").OnClick(func() {
					pg.flushBody(s, ex, false)
					myui.Current().WriteClipboard(note.BlocksToMarkdown(pg.bodyBlocks(ex, bodyID)))
				})
			})
		}
		if len(blocks) == 0 {
			myui.ButtonBase().Label("issue-body-add-first-block").Style(style.Width(style.Percent(100)), style.MinHeight(58), style.Align(style.Start), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).OnClick(func() {
				b := newBodyBlock(protocol.BlockKindTypeProse, 0)
				pg.editBodyResult(s, ex, bodyID, []protocol.DocBlock{b}, b.ID, 0)
			}).Children(func() {
				myui.Text(uxText(s, "添加描述，输入 / 插入内容…", "Add a description or type / for blocks…")).Style(design.FontSans(), style.FontSize(14), style.TextColor(p.Muted))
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
				if err := pg.AcceptBodySuggestion(s, iss, protocol.SuggestionId(sugID)); err != nil {
					s.NotifyError(uxText(s, "无法更新建议", "Could not update suggestion"), err)
				}
			},
			OnRejectSuggestion: func(sugID string) {
				if err := pg.RejectBodySuggestion(s, bodyID, protocol.SuggestionId(sugID)); err != nil {
					s.NotifyError(uxText(s, "无法更新建议", "Could not update suggestion"), err)
				}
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
		pg.bindBodyEditor(s, ex, bodyID, ctx)
		if slash != nil && slash.note == bodyID {
			ctx.RenderAfterBlock = func(bid string) {
				if bid == slash.anchor {
					pg.renderBodyCommands(s, p, ex, slash)
				}
			}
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
							if err := pg.AcceptBodySuggestion(s, iss, protocol.SuggestionId(sugID)); err != nil {
								s.NotifyError(uxText(s, "无法更新建议", "Could not update suggestion"), err)
							}
						},
						OnRejectSuggestion: func(sugID string) {
							if err := pg.RejectBodySuggestion(s, bodyID, protocol.SuggestionId(sugID)); err != nil {
								s.NotifyError(uxText(s, "无法更新建议", "Could not update suggestion"), err)
							}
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
				preview := cur.Path
				if cur.Change.Content != nil && cur.Path == note.DocFilePath {
					if doc, err := note.ParseDocDocument(*cur.Change.Content); err == nil {
						preview = strings.Join(strings.Fields(note.BlocksToMarkdown(doc.Blocks)), " ")
					}
				}
				if cur.Change.Summary != nil && *cur.Change.Summary != "" {
					preview = *cur.Change.Summary
				}
				design.Ellipsis(cur.Author+" · "+preview, design.RoleBody, p,
					style.Grow(1), style.MinWidth(0), design.FontSans(), style.FontSize(12), style.TextColor(p.Ink))
				myui.Row().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
					design.ActionButton(uxText(s, "采纳", "Accept"), design.ButtonPrimary, p).
						Label("issue-suggestion-accept-" + string(cur.ID)).
						OnClick(func() {
							if err := pg.AcceptBodySuggestion(s, iss, cur.ID); err != nil {
								s.NotifyError(uxText(s, "无法更新建议", "Could not update suggestion"), err)
							}
						})
					design.ActionButton(uxText(s, "拒绝", "Reject"), design.ButtonGhost, p).
						Label("issue-suggestion-reject-" + string(cur.ID)).
						OnClick(func() {
							if err := pg.RejectBodySuggestion(s, iss.BodyNoteId, cur.ID); err != nil {
								s.NotifyError(uxText(s, "无法更新建议", "Could not update suggestion"), err)
							}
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
		if len(checklist) == 0 || iss == nil || !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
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
