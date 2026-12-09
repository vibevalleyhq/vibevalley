package notes

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	bizblock "vibevalley.dev/vibevalley/gui/components/biz/blockeditor"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/locales"
)

// renderNotesDocBlockTree renders the desktop document block tree by building a
// blockeditor.DocContext and delegating all 30 block kinds, recursive children,
// hover gutter, selection, presence, and overlays to gui/components/biz/blockeditor.
func renderNotesDocBlockTree(
	p components.Palette,
	s *shell.Shell,
	st *Page,
	activeEntry noteEntry,
	blocks []protocol.DocBlock,
	editingBlockID string,
	beginEdit func(blockID, initialText string),
) {
	if renderNotesPresentView(p, s, st, activeEntry, blocks) {
		return
	}
	ctx := st.buildDocContext(p, s, activeEntry, blocks, editingBlockID, beginEdit)
	renderNotesDocOverlays(p, s, st, activeEntry, ctx)

	if len(blocks) == 0 {
		return
	}

	ordinals := note.BlockListOrdinals(blocks)
	root := myui.Column().
		Label("notes-blockeditor-tree").
		Style(style.Width(style.Percent(100)), style.Gap(2)).
		OnKey(func(k myui.KeyEvent) bool {
			if k.Mods&(myui.Cmd|myui.Ctrl) != 0 && k.Key == myui.KeyA {
				if c := myui.Current(); c != nil && c.FocusTakesText() {
					return false
				}
				if ctx.OnSelectAll != nil {
					ctx.OnSelectAll()
					return true
				}
			}
			if k.Key == myui.KeyEscape && len(ctx.SelectedBlockIDs) > 0 && ctx.OnClearSelection != nil {
				ctx.OnClearSelection()
				return true
			}
			return false
		})

	root.Children(func() {
		for i := range blocks {
			blk := blocks[i]
			ord := uint32(0)
			if i < len(ordinals) {
				ord = ordinals[i]
			}
			renderNotesBlockAdapter(p, s, st, ctx, activeEntry.ID, blk, 0, ord, editingBlockID, beginEdit)
		}
	})
}

func renderNotesBlockAdapter(
	p components.Palette,
	s *shell.Shell,
	st *Page,
	ctx *bizblock.DocContext,
	noteID string,
	blk protocol.DocBlock,
	depth int,
	ordinal uint32,
	editingBlockID string,
	beginEdit func(blockID, initialText string),
) {
	if editingBlockID != "" && editingBlockID == blk.ID {
		renderNotesInlineBlockEditor(p, s, st, noteID, blk.ID, locales.NotesEditBlock(), true)
		if blk.Children != nil && len(*blk.Children) > 0 &&
			blk.Kind.Type != protocol.BlockKindTypeColumns &&
			blk.Kind.Type != protocol.BlockKindTypeColumn &&
			blk.Kind.Type != protocol.BlockKindTypeToggle {
			myui.Box().
				Label("block-children-" + blk.ID).
				Style(style.Width(style.Percent(100)), style.PaddingLeft(20), style.PaddingTop(2)).
				Children(func() {
					bizblock.RenderBlockList(p, ctx, *blk.Children, depth+1, "")
				})
		}
		return
	}

	// Preserve broken local-image recovery card ("Reveal in Finder") when an image file is missing/corrupt.
	if blk.Kind.Type == protocol.BlockKindTypeMedia && blk.Kind.Media != nil &&
		blk.Kind.Media.MediaKind == protocol.MediaKindImage && strings.TrimSpace(blk.Kind.Media.Src) != "" {
		if health := st.lookupImageHealth(s, blk.Kind.Media.Src, ""); health.Missing {
			renderNotesMediaDocBlock(p, s, st, noteID, blk, beginEdit)
			return
		}
	}

	cur := blk
	txt := docBlockPlainText(cur)
	el := myui.Box().
		Label("notes-block-" + cur.ID).
		Style(style.Width(style.Percent(100))).
		Children(func() {
			bizblock.BlockFrame(p, ctx, cur, depth, ordinal, func() {
				bizblock.RenderBlockBody(p, ctx, cur, depth, ordinal)
				if cur.Children != nil && len(*cur.Children) > 0 &&
					cur.Kind.Type != protocol.BlockKindTypeColumns &&
					cur.Kind.Type != protocol.BlockKindTypeColumn &&
					cur.Kind.Type != protocol.BlockKindTypeToggle {
					myui.Box().
						Label("block-children-" + cur.ID).
						Style(style.Width(style.Percent(100)), style.PaddingLeft(20), style.PaddingTop(2)).
						Children(func() {
							bizblock.RenderBlockList(p, ctx, *cur.Children, depth+1, "")
						})
				}
			})
		})
	if txt != "" {
		attachNotesBlockContextMenu(el, s, st, txt)
	}
}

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
	st.mu.Lock()
	activeEntry := st.selectedEntryLocked()
	blocksCopy := append([]protocol.DocBlock(nil), st.DocBlocks...)
	st.mu.Unlock()
	if activeEntry.ID == "" {
		activeEntry.ID = noteID
	}
	ctx := st.buildDocContext(p, s, activeEntry, blocksCopy, editingBlockID, beginEdit)
	ord := uint32(max(numberedOrdinal, 0))
	renderNotesBlockAdapter(p, s, st, ctx, noteID, blk, 0, ord, editingBlockID, beginEdit)
}

func renderNotesBaseEmbedDocBlock(p components.Palette, s *shell.Shell, st *Page, cur protocol.DocBlock) {
	targetID := "note-tracker"
	if cur.Kind.BaseEmbed != nil && cur.Kind.BaseEmbed.NoteId != "" {
		targetID = string(cur.Kind.BaseEmbed.NoteId)
	}
	st.mu.Lock()
	baseDoc := st.activeBaseDocLocked(targetID)
	st.mu.Unlock()

	myui.Column().Label("notes-base-embed-"+cur.ID).Style(style.Padding(10), style.Gap(8), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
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
