package notes

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

func renderNotesDocWithOutline(
	p components.Palette,
	s *shell.Shell,
	st *Page,
	activeEntry noteEntry,
	b0Text, b1Text, b2Text string,
	tasks []noteTaskItem,
	activeOutline string,
	tocExpanded bool,
	toggleExpanded bool,
	pendingSugs []noteSuggestionItem,
) {
	outline := []noteOutlineItem{
		{ID: "sec-overview", Title: "研发与人事协同总纲：网关高可用改造与 Q4 入职规范", Level: 0},
		{ID: "sec-sla", Title: "工程指标基线与人事服务 SLA", Level: 1},
		{ID: "sec-eng", Title: "研发侧 · 网关与控制台", Level: 2},
		{ID: "sec-hr", Title: "人事行政 · 招聘与后勤", Level: 2},
		{ID: "sec-metrics", Title: "实时效能指标、图表、内嵌协同台账与关联工单", Level: 1},
	}

	st.mu.Lock()
	editingBlockID := st.EditingBlockID
	loadedCustomDoc := st.LoadedCustomDoc
	serverSynced := st.ServerSynced
	docBlocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
	coverPreset := st.CoverPreset
	coverCleared := st.CoverCleared
	coverCustom := st.CoverCustom
	st.mu.Unlock()

	if loadedCustomDoc || serverSynced {
		outline = nil
		for _, blk := range docBlocks {
			if blk.Kind.Type == protocol.BlockKindTypeHeading && blk.Kind.Heading != nil && strings.TrimSpace(blk.Kind.Heading.Text) != "" {
				lvl := max(int(blk.Kind.Heading.Level)-1, 0)
				outline = append(outline, noteOutlineItem{
					ID:    blk.ID,
					Title: blk.Kind.Heading.Text,
					Level: lvl,
				})
			}
		}
		if len(outline) == 0 && strings.TrimSpace(activeEntry.Title) != "" {
			outline = []noteOutlineItem{{ID: "top", Title: activeEntry.Title, Level: 0}}
		}
	}

	beginEditBlock := func(blockID, initialText string) {
		st.mu.Lock()
		prevEdit := st.EditingBlockID
		st.mu.Unlock()
		if prevEdit != "" && prevEdit != blockID {
			st.commitEditDraftIfDirty(s, activeEntry.ID, false)
		}
		st.EditDraft.Set(initialText)
		st.mu.Lock()
		st.EditingBlockID = blockID
		st.editingTableCell = ""
		st.pendingCaret = -1
		st.editDirty = false
		st.mu.Unlock()
		st.emitPresenceAsync(s, activeEntry.ID, blockID, "editing")
		st.bumpDoc(s)
	}

	focusOrAppendTailBlock := func() {
		st.mu.Lock()
		inCustom := st.LoadedCustomDoc || st.ServerSynced
		blocksCopy := cloneDocBlocksSlice(st.DocBlocks)
		st.mu.Unlock()

		if len(blocksCopy) == 0 && inCustom {
			starter := starterDocBlocksForCreatedNote(activeEntry.Title)
			ops := make([]protocol.DocMutationOp, 0, len(starter))
			for _, b := range starter {
				curB := b
				ops = append(ops, protocol.DocMutationOp{
					Op:          protocol.DocMutationOpInsertBlock,
					InsertBlock: &protocol.DocMutationInsertBlock{Block: curB},
				})
			}
			st.mu.Lock()
			st.DocBlocks = starter
			st.lastPersistedBlocks = cloneDocBlocksSlice(starter)
			st.EditingBlockID = starter[1].ID
			st.pendingCaret = 0
			st.editDirty = false
			st.mu.Unlock()
			st.EditDraft.Set("")
			if activeEntry.ID != "" {
				_ = st.applyDocOpsRPC(s, activeEntry.ID, ops, "initialize starter blocks")
			}
			st.bumpDoc(s)
			return
		}
		if len(blocksCopy) > 0 {
			last := blocksCopy[len(blocksCopy)-1]
			if last.Kind.Type == protocol.BlockKindTypeProse && strings.TrimSpace(docBlockPlainText(last)) == "" {
				beginEditBlock(last.ID, "")
				return
			}
		}
		st.mu.Lock()
		st.NextBlockSeq++
		newID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
		var afterPtr *string
		if len(blocksCopy) > 0 {
			lastID := blocksCopy[len(blocksCopy)-1].ID
			afterPtr = &lastID
		}
		newBlk := protocol.DocBlock{
			ID:   newID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
		}
		prev := cloneDocBlocksSlice(st.DocBlocks)
		next := append(cloneDocBlocksSlice(st.DocBlocks), newBlk)
		st.EditingBlockID = newID
		st.pendingCaret = 0
		st.editDirty = false
		st.mu.Unlock()
		st.EditDraft.Set("")
		_ = afterPtr
		st.commitDocBlocksMutationRPC(s, activeEntry.ID, prev, next, "append prose block", platform.IsAppRunning())
		st.bumpDoc(s)
	}

	myui.Box().
		Label("notes-editor-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Center scrollable document body symmetrically centered inside workspace
			scrollCol := myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.Height(style.Percent(100)),
					style.Overflow(style.Scroll),
					style.Align(style.Center),
					style.Padding(40, 44, 110, 44),
				)
			if st.docScroll != nil {
				scrollCol = scrollCol.TrackScroll(st.docScroll)
			}
			scrollCol.Children(func() {
				myui.Column().
					Style(style.Width(style.Percent(100)), style.MaxWidth(668), style.Gap(15)).
					Children(func() {
						// Rounded panoramic document cover banner (668x160)
						renderNotesDocCoverBanner(p, s, st, coverPreset, coverCleared, coverCustom)

						if loadedCustomDoc || serverSynced {
							renderNotesCustomDocBody(p, s, st, activeEntry, docBlocks, editingBlockID, beginEditBlock, focusOrAppendTailBlock)
						} else {
							renderNotesSeededDocBody(p, s, st, activeEntry, b0Text, b1Text, b2Text, tasks, outline, tocExpanded, toggleExpanded, docBlocks, editingBlockID, beginEditBlock, focusOrAppendTailBlock)
						}
					})
			})

			// Bottom-pinned floating suggestion review card
			if len(pendingSugs) > 0 {
				myui.Column().
					Style(
						style.Position(style.Absolute),
						style.Left(0),
						style.Right(0),
						style.Bottom(24),
						style.PaddingX(44),
						style.Align(style.Center),
					).
					Children(func() {
						myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(668)).Children(func() {
							renderNotesSuggestionCard(p, s, st, pendingSugs[0])
						})
					})
			}

			// Column 3: Right floating 192px 大纲 outline rail inside right gutter (toggleable via #018)
			renderNotesOutlineRail(p, s, st, activeEntry, outline, activeOutline)
		})
}

func renderNotesDocCoverBanner(p components.Palette, s *shell.Shell, st *Page, coverPreset string, coverCleared bool, coverCustom string) {
	if coverCleared || st.CoverWorld == nil || st.CoverSurface == nil {
		return
	}
	coverBox := myui.Box().
		Label("notes-doc-cover").
		Style(
			style.Width(style.Percent(100)),
			style.Height(160),
			style.MarginBottom(10),
			style.Radius(components.DefaultRadii.XL),
			style.Overflow(style.Clip),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		).
		OnClick(func() {
			st.mu.Lock()
			st.CoverPickerOpen = !st.CoverPickerOpen
			st.mu.Unlock()
			st.bump(s)
		})
	if coverPreset == "preset:paper" && coverCustom == "" {
		coverBox.Style(style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Align(style.Center), style.Justify(style.Center)).
			Children(func() {
				myui.Text(locales.NotesPaperCoverClickTo()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			})
	} else if coverCustom != "" {
		coverBox.Style(style.Background(p.WarnSoft), style.BorderWidth(1), style.BorderColor(p.Line), style.Align(style.Center), style.Justify(style.Center)).
			Children(func() {
				myui.Text(locales.NotesCustomCover()+coverCustom).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
			})
	} else {
		coverBox.Draw(func(painter *myui.Painter, bounds myui.Rect) {
			st.mu.Lock()
			if st.CoverSurface != nil {
				st.CoverSurface.Draw(painter, bounds, st.CoverWorld)
			}
			st.mu.Unlock()
		})
	}
}

func renderNotesCustomDocBody(
	p components.Palette,
	s *shell.Shell,
	st *Page,
	activeEntry noteEntry,
	docBlocks []protocol.DocBlock,
	editingBlockID string,
	beginEditBlock func(blockID, initialText string),
	focusOrAppendTailBlock func(),
) {
	if len(docBlocks) > 0 {
		blkWin := widgets.ComputeViewportWindow(len(docBlocks), 0, 720, 44, 6, false)
		if editingBlockID != "" {
			for idx, blk := range docBlocks {
				if blk.ID == editingBlockID {
					if idx < blkWin.Start || idx >= blkWin.End {
						span := max(1, blkWin.End-blkWin.Start)
						start := max(0, idx-span/2)
						end := min(len(docBlocks), start+span)
						start = max(0, end-span)
						blkWin = widgets.ViewportWindow{
							Start:          start,
							End:            end,
							TopSpacerPx:    float32(start) * 44,
							BottomSpacerPx: float32(len(docBlocks)-end) * 44,
						}
					}
					break
				}
			}
		}
		numOrd := 0
		for i := 0; i < blkWin.Start; i++ {
			if docBlocks[i].Kind.Type == protocol.BlockKindTypeNumbered {
				numOrd++
			} else {
				numOrd = 0
			}
		}
		widgets.RenderViewportSpacer(blkWin.TopSpacerPx)
		for i := blkWin.Start; i < blkWin.End; i++ {
			blk := docBlocks[i]
			if blk.Kind.Type == protocol.BlockKindTypeNumbered {
				numOrd++
			} else {
				numOrd = 0
			}
			renderNotesExtraDocBlockWithOrd(p, s, st, activeEntry.ID, blk, editingBlockID, numOrd, beginEditBlock)
		}
		widgets.RenderViewportSpacer(blkWin.BottomSpacerPx)
		// Trailing click-to-type area below the last block so the document always feels alive & editable.
		myui.Box().
			Label("notes-doc-append-tail").
			Style(
				style.Width(style.Percent(100)),
				style.MinHeight(120),
				style.Padding(8, 6),
				style.Cursor(style.CursorText),
			).
			OnClick(focusOrAppendTailBlock)
		return
	}

	titleText := strings.TrimSpace(activeEntry.Title)
	if titleText == "" {
		titleText = locales.NotesEmptyTitlePlaceholder()
	}
	myui.Box().
		Label("notes-empty-doc-title").
		Style(style.Width(style.Percent(100)), style.Padding(4, 6), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
		OnClick(focusOrAppendTailBlock).
		Children(func() {
			myui.Text(titleText).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(28),
				style.FontWeight(600),
				style.LineHeight(1.2),
				style.TextColor(p.Ink),
			)
		})
	myui.Box().
		Label("notes-empty-doc-start").
		Style(style.Width(style.Percent(100)), style.MinHeight(120), style.Padding(8, 6), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
		OnClick(focusOrAppendTailBlock).
		Children(func() {
			myui.Text(locales.NotesClickToWritePrompt()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.TextColor(p.Faint),
			)
		})
}

func renderNotesOutlineRail(p components.Palette, s *shell.Shell, st *Page, activeEntry noteEntry, outline []noteOutlineItem, activeOutline string) {
	st.mu.Lock()
	outlineHidden := st.uxLocked().OutlineHidden
	hasAgentOrig := st.LastAgentOrig != ""
	st.mu.Unlock()
	if outlineHidden {
		return
	}
	myui.Column().
		Label("notes-outline-panel").
		Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Width(192), style.Padding(40, 16, 16, 0)).
		Children(func() {
			myui.Column().Style(style.Width(style.Percent(100)), style.PaddingLeft(12), style.Gap(4), style.BorderWidth(0, 0, 0, 1), style.BorderColor(p.Line)).Children(func() {
				myui.Text(locales.NotesOutline()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Faint), style.PaddingBottom(4))
				for _, item := range outline {
					cur := item
					fg := p.Faint
					if cur.ID == activeOutline {
						fg = p.Accent
					}
					myui.ButtonBase().Label("outline-"+cur.ID).
						Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Justify(style.Start), style.PaddingLeft(float32(cur.Level*10)), style.PaddingY(2), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() {
							st.mu.Lock()
							st.ActiveOutline = cur.ID
							st.mu.Unlock()
							st.emitPresenceRPC(s, activeEntry.ID, cur.ID, "reading")
							st.bump(s)
						}).
						Children(func() {
							myui.Text(nfTruncateRunes(cur.Title, 14)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
						})
				}
				myui.Column().Style(style.PaddingTop(8), style.Gap(4), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
					if hasAgentOrig {
						undoLbl := "回退 AI 改动"
						if notesIsEn(s) {
							undoLbl = "Undo AI origin"
						}
						myui.ButtonBase().Label("notes-undo-origin").Style(style.Direction(style.Horizontal), style.Gap(5), style.PaddingY(3), style.Align(style.Center), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
							OnClick(func() { st.undoOriginRPC(s, activeEntry.ID) }).
							Children(func() {
								components.Icon("undo", 11, p.Faint)
								myui.Text(undoLbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
							})
					}
					mdLbl := "Markdown 视图"
					if notesIsEn(s) {
						mdLbl = "Markdown view"
					}
					myui.ButtonBase().Label("notes-tab-markdown").Style(style.Direction(style.Horizontal), style.Gap(5), style.PaddingY(3), style.Align(style.Center), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() {
							st.mu.Lock()
							st.ActiveTab = notesTabMarkdown
							st.mu.Unlock()
							st.bump(s)
						}).
						Children(func() {
							components.Icon("thread", 11, p.Faint)
							myui.Text(mdLbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
						})
				})
			})
		})
}
