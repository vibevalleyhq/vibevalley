package board

import (
	"maps"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// renderIssueBodySection renders the materialized BlockEditor body note for the selected issue
// (including open suggestions banner and embedded AcceptanceTable / AcceptanceProgressMark).
func (pg *Page) renderIssueBodySection(
	s *state.App,
	p design.Palette,
	ex *boardExtraState,
	lookupIssue issueLookupFn,
) {
	myui.DynamicOn(func() string {
		_ = boardSliceGet(s)
		state.TrackLocal(ex.modalMetaRev)
		iss, _, _, _ := lookupIssue()
		if iss == nil {
			return ""
		}
		if iss.BodyNoteId == "" {
			return "loading:" + string(iss.Id)
		}
		return "mat:" + string(iss.Id) + ":" + string(iss.BodyNoteId)
	}, func(bodyKey string) {
		if bodyKey == "" {
			return
		}
		if strings.HasPrefix(bodyKey, "loading:") {
			myui.Text(locales.BoardLoadingDescription()).Style(style.TextColor(p.Muted))
			return
		}
		myui.Dynamic(func() {
			_ = ex.modalMetaRev.Get()
			iss, board, _, _ := lookupIssue()
			if iss == nil || iss.BodyNoteId == "" {
				return
			}
			pg.renderMaterializedBodyEditor(s, p, ex, *iss, board)
		})
	})
}

func (pg *Page) renderMaterializedBodyEditor(
	s *state.App,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
	board *protocol.BoardSlice,
) {
	bodyID := iss.BodyNoteId
	ext := ensureBoardExt(ex)
	if !ext.bodyDocLoaded[bodyID] {
		if ext.bodyLoadFailed[bodyID] {
			design.ActionButtonWithIcon("refresh", locales.BoardUnableToLoadDescriptionRetry(), design.ButtonSecondary, p).Label("issue-body-retry-load").OnClick(func() { pg.loadIssueBodyDoc(s, iss) })
		} else {
			myui.Text(locales.BoardLoadingDescription()).Style(style.TextColor(p.Muted))
		}
		return
	}
	failed := ext.bodyFailed[bodyID]
	blocks := ext.bodyDocBlocks[bodyID]
	slash := ext.bodySlash
	sugs := append([]protocol.Suggestion(nil), ext.bodySuggestions[bodyID]...)
	comments := append([]protocol.NoteCommentThread(nil), ext.bodyComments[bodyID]...)
	rawPeers := ext.bodyPresences[bodyID]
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
				myui.Text(locales.BoardUnsavedDraftInThisWindow()).Style(style.TextColor(p.Ink))
				design.ActionButton(locales.ChatRetry(), design.ButtonSecondary, p).Label("issue-body-retry").OnClick(func() { _ = pg.SaveIssueBodyBlocks(s, bodyID, pg.bodyBlocks(ex, bodyID)) })
				design.ActionButton(locales.BoardCopyDraft(), design.ButtonSecondary, p).Label("issue-body-copy").OnClick(func() {
					pg.flushBody(s, ex, false)
					myui.Current().WriteClipboard(note.BlocksToMarkdown(pg.bodyBlocks(ex, bodyID)))
				})
			})
		}
		if len(blocks) == 0 {
			myui.ButtonBase().Label("issue-body-add-first-block").Style(style.Width(style.Percent(100)), style.MinHeight(58), style.Align(style.Start), style.Justify(style.Start), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).OnClick(func() {
				b := newBodyBlock(protocol.BlockKindTypeProse, 0)
				pg.editBodyResult(s, ex, bodyID, []protocol.DocBlock{b}, b.ID, 0)
			}).Children(func() {
				myui.Text(locales.BoardAddADescriptionOrType()).Style(design.FontSans(), style.FontSize(14), style.TextColor(p.Muted))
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
				e := ensureBoardExt(ex)
				e.bodyActiveCommentID = commentID
				e.bodyCommentRailOpen = true
				e.bodyCommentRailTab = blockeditor.CommentRailTabComments
				ex.bumpModalMeta(s)
			},
			OnAcceptSuggestion: func(sugID string) {
				if err := pg.AcceptBodySuggestion(s, iss, protocol.SuggestionId(sugID)); err != nil {
					s.NotifyError(locales.BoardCouldNotUpdateSuggestion(), err)
				}
			},
			OnRejectSuggestion: func(sugID string) {
				if err := pg.RejectBodySuggestion(s, bodyID, protocol.SuggestionId(sugID)); err != nil {
					s.NotifyError(locales.BoardCouldNotUpdateSuggestion(), err)
				}
			},
			OnNavigateNote: func(targetNoteID string) {
				if targetNoteID != "" {
					s.OpenTarget(state.RouteNotes, targetNoteID)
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
				s.OpenMarkdownLink(rawURL)
			},
			OnOpenLightbox: func(blockID, src, caption string) {
				ensureBoardExt(ex).lightbox = boardLightboxState{
					Open:    true,
					BlockID: blockID,
					Src:     src,
					Caption: caption,
				}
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
							ensureBoardExt(ex).bodyCommentRailTab = next
							ex.bumpModalMeta(s)
						},
						OnSubmitDraft: func(draft blockeditor.PendingCommentDraft, body string) {
							pg.submitBodyCommentDraft(s, ex, bodyID, draft, body)
						},
						OnCancelDraft: func() {
							ensureBoardExt(ex).bodyCommentDraft = nil
							ex.bumpModalMeta(s)
						},
						OnSelectComment: func(cid string) {
							ensureBoardExt(ex).bodyActiveCommentID = cid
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
								s.NotifyError(locales.BoardCouldNotUpdateSuggestion(), err)
							}
						},
						OnRejectSuggestion: func(sugID string) {
							if err := pg.RejectBodySuggestion(s, bodyID, protocol.SuggestionId(sugID)); err != nil {
								s.NotifyError(locales.BoardCouldNotUpdateSuggestion(), err)
							}
						},
					})
				}
			})
		}
	})
}

func (pg *Page) renderBodySuggestionsBanner(
	s *state.App,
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
		myui.Textf("%s (%d)", locales.BoardOpenBodySuggestions(), len(sugs)).Style(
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
					design.ActionButton(locales.BoardAccept2(), design.ButtonPrimary, p).
						Label("issue-suggestion-accept-" + string(cur.ID)).
						OnClick(func() {
							if err := pg.AcceptBodySuggestion(s, iss, cur.ID); err != nil {
								s.NotifyError(locales.BoardCouldNotUpdateSuggestion(), err)
							}
						})
					design.ActionButton(locales.NotesReject(), design.ButtonGhost, p).
						Label("issue-suggestion-reject-" + string(cur.ID)).
						OnClick(func() {
							if err := pg.RejectBodySuggestion(s, iss.BodyNoteId, cur.ID); err != nil {
								s.NotifyError(locales.BoardCouldNotUpdateSuggestion(), err)
							}
						})
				})
			})
		}
	})
}

func (pg *Page) renderIssueAcceptanceCard(
	s *state.App,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
	embedNoteID protocol.NoteId,
) {
	accID := embedNoteID
	if accID == "" && iss.AcceptanceNoteId != nil {
		accID = *iss.AcceptanceNoteId
	}
	ext := ensureBoardExt(ex)
	rows := ext.acceptanceRows[accID]
	filter := ext.acceptanceFilter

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
				ensureBoardExt(ex).acceptanceFilter = next
				ex.bumpModalMeta(s)
			},
			OnSetResult: func(rowID string, next protocol.AcceptanceResult) {
				_ = pg.UpdateAcceptanceRowResult(s, iss, rowID, next)
			},
			OnStartReview: preview,
		})
	})
}
