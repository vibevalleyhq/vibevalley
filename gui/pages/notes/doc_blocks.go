package notes

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/dolly"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

func renderNotesExtraDocBlockWithOrd(
	p components.Palette,
	s *shell.Shell,
	st *Page,
	noteID string,
	blk protocol.DocBlock,
	editingBlockID string,
	numberedOrdinal int,
	beginEdit func(blockID, initialText string),
) {
	if editingBlockID == blk.ID {
		renderNotesInlineBlockEditor(p, s, st, noteID, blk.ID, locales.NotesEditBlock(), true)
		return
	}
	cur := blk
	hoverBlockStyle := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(26),
		style.Padding(3, 6),
		style.Radius(components.DefaultRadii.SM),
		style.Hover(style.Background(p.Hover)),
		style.Cursor(style.CursorText),
	}
	switch cur.Kind.Type {
	case protocol.BlockKindTypeHeading:
		txt := ""
		lvl := uint8(2)
		if cur.Kind.Heading != nil {
			txt = cur.Kind.Heading.Text
			lvl = cur.Kind.Heading.Level
		}
		fsize := float32(20)
		fw := 600
		if lvl == 1 {
			fsize = 28
			fw = 600
		} else if lvl >= 3 {
			fsize = 16
			fw = 500
		}
		display := txt
		fg := p.Ink
		if strings.TrimSpace(display) == "" {
			display = locales.NotesEmptyTitlePlaceholder()
			fg = p.Faint
		}
		el := myui.Box().Label("notes-block-" + cur.ID).Style(hoverBlockStyle...).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text(display).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(fsize), style.FontWeight(fw), style.TextColor(fg))
			})
		attachNotesBlockContextMenu(el, s, st, txt)
	case protocol.BlockKindTypeTodo:
		checked := cur.Kind.Todo != nil && cur.Kind.Todo.Checked
		txt := ""
		if cur.Kind.Todo != nil {
			txt = cur.Kind.Todo.Text
		}
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.MinHeight(26), style.Padding(3, 6), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Gap(8), style.Align(style.Center)).Children(func() {
			myui.ButtonBase().
				Label("notes-todo-toggle-"+cur.ID).
				Style(style.Width(16), style.Height(16), style.Radius(components.DefaultRadii.SM), style.Background(p.Page), style.BorderWidth(1.2), style.BorderColor(p.LineStrong), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
				OnClick(func() {
					next := !checked
					st.mu.Lock()
					for i := range st.DocBlocks {
						if st.DocBlocks[i].ID == cur.ID && st.DocBlocks[i].Kind.Todo != nil {
							st.DocBlocks[i].Kind.Todo.Checked = next
							break
						}
					}
					st.mu.Unlock()
					_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
						Op: protocol.DocMutationOpUpdateBlock,
						UpdateBlock: &protocol.DocMutationUpdateBlock{
							Block: protocol.DocBlock{
								ID:   cur.ID,
								Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: next, Text: txt}},
							},
						},
					}}, "toggle todo "+cur.ID)
					st.bumpDoc(s)
				}).
				Children(func() {
					if checked {
						components.Icon("check", 11, p.Accent)
					}
				})
			myui.Box().Style(style.Grow(1), style.MinHeight(20), style.Cursor(style.CursorText)).OnClick(func() { beginEdit(cur.ID, txt) }).Children(func() {
				disp := txt
				fg := p.Ink
				if strings.TrimSpace(disp) == "" {
					disp = locales.NotesTodoItemPlaceholder()
					fg = p.Faint
				} else if checked {
					fg = p.Faint
				}
				myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.TextColor(fg))
			})
		})
	case protocol.BlockKindTypeCallout:
		txt := ""
		title := locales.NotesCallout()
		if cur.Kind.Callout != nil {
			txt = cur.Kind.Callout.Text
			if cur.Kind.Callout.Title != nil && *cur.Kind.Callout.Title != "" {
				title = *cur.Kind.Callout.Title
			}
		}
		el := myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Padding(8, 12, 8, 9), style.Gap(4), style.Radius(components.DefaultRadii.SM), style.Background(p.Wheat.Alpha(0.08)), style.BorderWidth(0, 0, 0, 3), style.BorderColor(p.Wheat), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				disp := txt
				fg := p.Ink
				if strings.TrimSpace(disp) == "" {
					disp = locales.NotesEditCallout()
					fg = p.Faint
				}
				myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.TextColor(fg))
			})
		attachNotesBlockContextMenu(el, s, st, txt)
	case protocol.BlockKindTypeQuote:
		txt := ""
		if cur.Kind.Quote != nil {
			txt = cur.Kind.Quote.Text
		}
		el := myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.PaddingLeft(12), style.PaddingY(4), style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Accent), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				disp := txt
				fg := p.Muted
				if strings.TrimSpace(disp) == "" {
					disp = locales.NotesQuote()
					fg = p.Faint
				}
				myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.Italic(true), style.TextColor(fg))
			})
		attachNotesBlockContextMenu(el, s, st, txt)
	case protocol.BlockKindTypeCode:
		code := ""
		lang := "text"
		if cur.Kind.Code != nil {
			code = cur.Kind.Code.Code
			if cur.Kind.Code.Language != nil && *cur.Kind.Code.Language != "" {
				lang = *cur.Kind.Code.Language
			}
		}
		el := myui.Box().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Radius(components.DefaultRadii.SM), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, code) }).
			Children(func() {
				myui.Box().IgnoreInput(true).Style(style.Width(style.Percent(100))).Children(func() {
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:        lang,
						Code:            code,
						ShowLineNumbers: true,
					})
				})
			})
		attachNotesBlockContextMenu(el, s, st, code)
	case protocol.BlockKindTypeBulleted:
		txt := ""
		if cur.Kind.Bulleted != nil {
			txt = cur.Kind.Bulleted.Text
		}
		el := myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.MinHeight(26), style.Gap(8), style.Padding(3, 6, 3, 10), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Align(style.Start), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text("•").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.TextColor(p.Muted), style.NoShrink(true))
				myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					renderNotesRichInlineTextPlaceholder(p, s, st, txt, locales.NotesBulletedItemPlaceholder())
				})
			})
		attachNotesBlockContextMenu(el, s, st, txt)
	case protocol.BlockKindTypeNumbered:
		txt := ""
		if cur.Kind.Numbered != nil {
			txt = cur.Kind.Numbered.Text
		}
		ord := max(numberedOrdinal, 1)
		el := myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.MinHeight(26), style.Gap(8), style.Padding(3, 6, 3, 10), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Align(style.Start), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text(fmt.Sprintf("%d.", ord)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Muted), style.NoShrink(true))
				myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					renderNotesRichInlineTextPlaceholder(p, s, st, txt, locales.NotesNumberedItemPlaceholder())
				})
			})
		attachNotesBlockContextMenu(el, s, st, txt)
	case protocol.BlockKindTypeDivider:
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.PaddingY(6)).Children(func() {
			myui.Box().Style(style.Grow(1)).Children(func() {
				components.Divider(p)
			})
			components.CompactIconButton("close", locales.CommonDelete(), components.CompactToneDefault, p).
				Label("notes-block-delete-" + cur.ID).
				OnClick(func() { st.deleteDocBlockRPC(s, noteID, cur.ID) })
		})
	case protocol.BlockKindTypeTable:
		if cur.Kind.Table != nil {
			renderNotesTableDocBlock(p, s, st, noteID, cur)
		}
	case protocol.BlockKindTypeToggle:
		title := ""
		if cur.Kind.Toggle != nil {
			title = cur.Kind.Toggle.Title
		}
		chevIcon := "choose"
		if cur.Collapsed != nil && *cur.Collapsed {
			chevIcon = "next"
		}
		myui.Row().Label("notes-block-" + cur.ID).Style(hoverBlockStyle...).
			OnClick(func() { beginEdit(cur.ID, title) }).
			Children(func() {
				components.Icon(chevIcon, 12, p.Muted)
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
			})
	case protocol.BlockKindTypeBaseEmbed:
		renderNotesBaseEmbedDocBlock(p, s, st, cur)
	case protocol.BlockKindTypeMotionScene:
		renderNotesMotionSceneDocBlock(p, s, st, cur)
	case protocol.BlockKindTypeEmbed:
		urlStr := ""
		title := ""
		desc := ""
		if cur.Kind.Embed != nil {
			urlStr = cur.Kind.Embed.Url
			if cur.Kind.Embed.Meta != nil {
				if cur.Kind.Embed.Meta.Title != nil {
					title = *cur.Kind.Embed.Meta.Title
				}
				if cur.Kind.Embed.Meta.Description != nil {
					desc = *cur.Kind.Embed.Meta.Description
				}
			}
		}
		if title == "" {
			title = urlStr
		}
		myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Padding(10), style.Gap(4), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
			OnClick(func() { beginEdit(cur.ID, urlStr) }).
			Children(func() {
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				if desc != "" {
					myui.Text(desc).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
				}
				myui.Text(urlStr).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Accent))
			})
	case protocol.BlockKindTypeMedia:
		renderNotesMediaDocBlock(p, s, st, noteID, cur, beginEdit)
	default:
		txt, _ := cur.Kind.PrimaryText()
		el := myui.Box().Label("notes-block-" + cur.ID).Style(hoverBlockStyle...).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				renderNotesRichInlineTextPlaceholder(p, s, st, txt, locales.NotesClickToWritePrompt())
			})
		attachNotesBlockContextMenu(el, s, st, txt)
	}
}

func renderNotesTableDocBlock(p components.Palette, s *shell.Shell, st *Page, noteID string, cur protocol.DocBlock) {
	tbl := cur.Kind.Table
	st.mu.Lock()
	activeCell := st.editingTableCell
	st.mu.Unlock()
	commitTableCell := func(rowIdx, colIdx int, val string) {
		st.mu.Lock()
		prev := cloneDocBlocksSlice(st.DocBlocks)
		nextTbl := *tbl
		nextTbl.Headers = append([]string(nil), tbl.Headers...)
		nextTbl.Rows = make([][]string, len(tbl.Rows))
		for ri, rr := range tbl.Rows {
			nextTbl.Rows[ri] = append([]string(nil), rr...)
		}
		if rowIdx < 0 && colIdx >= 0 && colIdx < len(nextTbl.Headers) {
			nextTbl.Headers[colIdx] = val
		} else if rowIdx >= 0 && rowIdx < len(nextTbl.Rows) && colIdx >= 0 && colIdx < len(nextTbl.Rows[rowIdx]) {
			nextTbl.Rows[rowIdx][colIdx] = val
		}
		nextBlocks := note.ReplaceBlockByID(st.DocBlocks, cur.ID, func(b *protocol.DocBlock) protocol.DocBlock {
			cp := *b
			cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &nextTbl}
			return cp
		})
		st.editingTableCell = ""
		st.mu.Unlock()
		st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "edit table cell", platform.IsAppRunning())
		st.bumpDoc(s)
	}
	myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
		myui.Column().Style(
			style.Width(style.Percent(100)),
			style.Radius(components.DefaultRadii.LG),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).Children(func() {
			if len(tbl.Headers) > 0 {
				myui.Row().Style(style.Width(style.Percent(100)), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
					for ci, h := range tbl.Headers {
						colIdx := ci
						hdr := h
						cellKey := fmt.Sprintf("%s:h:%d", cur.ID, colIdx)
						if activeCell == cellKey {
							in := myui.TextInput(st.tableCellDraft)
							in.OnSubmit(func() { commitTableCell(-1, colIdx, st.tableCellDraft.Get()) })
							in.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.PaddingX(8), style.FontSize(12), style.TextColor(p.Ink)).
								AutoFocus(myui.FocusOptions{PreventScroll: true})
						} else {
							myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Padding(6, 10), style.Cursor(style.CursorText)).
								OnClick(func() {
									st.tableCellDraft.Set(hdr)
									st.mu.Lock()
									st.editingTableCell = cellKey
									st.mu.Unlock()
									st.bumpDoc(s)
								}).
								Children(func() {
									myui.Text(hdr).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
								})
						}
					}
				})
			}
			for ri, row := range tbl.Rows {
				rowIdx := ri
				myui.Row().Style(style.Width(style.Percent(100)), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
					for ci, cell := range row {
						colIdx := ci
						val := cell
						cellKey := fmt.Sprintf("%s:%d:%d", cur.ID, rowIdx, colIdx)
						if activeCell == cellKey {
							in := myui.TextInput(st.tableCellDraft)
							in.OnSubmit(func() { commitTableCell(rowIdx, colIdx, st.tableCellDraft.Get()) })
							in.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.PaddingX(8), style.FontSize(12), style.TextColor(p.Ink)).
								AutoFocus(myui.FocusOptions{PreventScroll: true})
						} else {
							myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Padding(6, 10), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
								OnClick(func() {
									st.tableCellDraft.Set(val)
									st.mu.Lock()
									st.editingTableCell = cellKey
									st.mu.Unlock()
									st.bumpDoc(s)
								}).
								Children(func() {
									disp := val
									if disp == "" {
										disp = " "
									}
									myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
								})
						}
					}
				})
			}
		})
		myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			components.ActionButtonWithIcon("add", locales.NotesRow(), components.ButtonGhost, p).
				Label("notes-table-add-row-" + cur.ID).
				OnClick(func() {
					st.mu.Lock()
					prev := cloneDocBlocksSlice(st.DocBlocks)
					nextTbl := *tbl
					cols := max(len(nextTbl.Headers), 1)
					nextTbl.Rows = append(append([][]string(nil), tbl.Rows...), make([]string, cols))
					nextBlocks := note.ReplaceBlockByID(st.DocBlocks, cur.ID, func(b *protocol.DocBlock) protocol.DocBlock {
						cp := *b
						cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &nextTbl}
						return cp
					})
					st.mu.Unlock()
					st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "add table row", platform.IsAppRunning())
					st.bumpDoc(s)
				})
			components.ActionButtonWithIcon("add", locales.NotesAddTableColumn(), components.ButtonGhost, p).
				Label("notes-table-add-col-" + cur.ID).
				OnClick(func() {
					st.mu.Lock()
					prev := cloneDocBlocksSlice(st.DocBlocks)
					nextTbl := *tbl
					nextTbl.Headers = append(append([]string(nil), tbl.Headers...), fmt.Sprintf("Col %d", len(tbl.Headers)+1))
					nextTbl.Rows = make([][]string, len(tbl.Rows))
					for ri, rr := range tbl.Rows {
						nextTbl.Rows[ri] = append(append([]string(nil), rr...), "")
					}
					nextBlocks := note.ReplaceBlockByID(st.DocBlocks, cur.ID, func(b *protocol.DocBlock) protocol.DocBlock {
						cp := *b
						cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &nextTbl}
						return cp
					})
					st.mu.Unlock()
					st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "add table col", platform.IsAppRunning())
					st.bumpDoc(s)
				})
			components.ActionButton(locales.CommonDelete(), components.ButtonGhost, p).
				Label("notes-block-delete-" + cur.ID).
				OnClick(func() { st.deleteDocBlockRPC(s, noteID, cur.ID) })
		})
	})
}

func renderNotesBaseEmbedDocBlock(p components.Palette, s *shell.Shell, st *Page, cur protocol.DocBlock) {
	targetID := "note-tracker"
	if cur.Kind.BaseEmbed != nil && cur.Kind.BaseEmbed.NoteId != "" {
		targetID = string(cur.Kind.BaseEmbed.NoteId)
	}
	st.mu.Lock()
	baseDoc := st.activeBaseDocLocked(targetID)
	st.mu.Unlock()

	myui.Column().Label("notes-block-"+cur.ID).Style(style.Padding(10), style.Gap(8), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8)).Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				components.Icon("catalog", 13, p.Accent)
				myui.Text(locales.NotesEmbeddedBase()+targetID).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				fIn := myui.TextInput(st.BaseEmbedFilter)
				fIn.Placeholder(locales.NotesFilterRows2())
				fIn.Style(style.Width(130), style.Height(24), style.PaddingX(6), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
				fIn.Label("notes-base-embed-filter-" + cur.ID)
				components.ActionButton(locales.NotesOpenBase(), components.ButtonSecondary, p).
					Label("notes-open-base-embed-" + cur.ID).
					OnClick(func() {
						st.SelectedNoteID.Set(targetID)
						st.mu.Lock()
						st.ActiveTab = notesTabBase
						st.mu.Unlock()
						st.bump(s)
					})
			})
		})
		// Live filterable mini-table of rows from the embedded Base document
		if baseDoc != nil && len(baseDoc.Sheets) > 0 {
			sheet := baseDoc.Sheets[0]
			titleCol := firstTitleColumn(sheet.Columns)
			statusCol := firstColumnOfKind(sheet.Columns, protocol.BaseColumnKindSelect)
			myui.Column().Label("notes-base-embed-rows-"+cur.ID).Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
				myui.Dynamic(func() {
					filterQ := strings.ToLower(strings.TrimSpace(st.BaseEmbedFilter.Get()))
					for _, rawRow := range sheet.Rows {
						evalRow := note.EvaluateRowFormulas(sheet.Columns, rawRow)
						title := evalRow.ID
						if titleCol != nil {
							if t := note.CellAsText(evalRow.Cells[titleCol.ID]); t != "" {
								title = t
							}
						}
						statusVal := ""
						if statusCol != nil {
							statusVal = note.CellAsText(evalRow.Cells[statusCol.ID])
						}
						if filterQ != "" && !strings.Contains(strings.ToLower(title+" "+statusVal), filterQ) {
							continue
						}
						rowID := evalRow.ID
						myui.ButtonBase().
							Label("base-embed-row-"+cur.ID+"-"+rowID).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Padding(6, 8, 6, 8),
								style.Justify(style.SpaceBetween),
								style.Align(style.Center),
								style.Radius(components.DefaultRadii.MD),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.BaseSelectedID.Set(rowID)
								st.SelectedNoteID.Set(targetID)
								st.mu.Lock()
								st.ActiveTab = notesTabBase
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
								if statusVal != "" {
									components.Tag(baseStatusDisplay(statusVal), baseSelectTone(statusVal), p)
								}
							})
					}
				})
			})
		}
	})
}

func renderNotesMotionSceneDocBlock(p components.Palette, s *shell.Shell, st *Page, cur protocol.DocBlock) {
	title := locales.NotesDollyMotionBlock()
	if cur.Kind.MotionScene != nil && cur.Kind.MotionScene.Title != nil && *cur.Kind.MotionScene.Title != "" {
		title = *cur.Kind.MotionScene.Title
	}
	st.mu.Lock()
	playing := st.MotionBlockPlaying[cur.ID]
	spec := st.DollySpec
	tSecs := st.DollyTimeSecs
	st.mu.Unlock()
	myui.Column().Label("notes-block-"+cur.ID).Style(style.Padding(10), style.Gap(8), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				components.Icon("video", 13, p.Accent)
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
			})
			playLbl := locales.CommonPlay()
			if playing {
				playLbl = locales.CommonPause()
			}
			components.ActionButton(playLbl, components.ButtonSecondary, p).
				Label("notes-dolly-block-toggle-" + cur.ID).
				OnClick(func() {
					st.mu.Lock()
					next := !st.MotionBlockPlaying[cur.ID]
					st.MotionBlockPlaying[cur.ID] = next
					if next {
						st.DollyTimeSecs += 0.25
					}
					st.mu.Unlock()
					st.bump(s)
				})
		})
		specCopy := spec
		myui.Box().Style(style.Width(style.Percent(100)), style.Height(160), style.Radius(components.DefaultRadii.LG), style.Overflow(style.Clip)).Children(func() {
			surfaces.DollyHost(p, playing, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
				dolly.PaintFrame(painter, viewport, &specCopy, tSecs, p.Dark)
			})
		})
	})
}

func renderNotesRichInlineTextPlaceholder(p components.Palette, s *shell.Shell, st *Page, txt, placeholder string) {
	if strings.TrimSpace(txt) == "" && placeholder != "" {
		myui.Text(placeholder).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.LineHeight(1.6), style.TextColor(p.Faint))
		return
	}
	if strings.ContainsAny(txt, "*`[") || strings.Contains(txt, "\n") {
		opts := surfaces.PapertrailsMarkdownOptions(p)
		if st != nil && st.OnOpenMarkdownLink != nil {
			cb := st.OnOpenMarkdownLink
			opts.OnLink = func(url string) { cb(s, url) }
		}
		mymd.View(txt, opts).
			IgnoreInput(true).
			Style(style.Width(style.Percent(100)))
		return
	}
	myui.Text(txt).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.LineHeight(1.6), style.TextColor(p.Ink))
}
