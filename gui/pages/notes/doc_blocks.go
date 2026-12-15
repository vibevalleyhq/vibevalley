package notes

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// renderNotesDocBlockTree renders the desktop document block tree through the single
// isomorphic gui/components/blockeditor.RenderBlockTree component for both read and edit states.
func renderNotesDocBlockTree(
	p design.Palette,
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
	if len(blocks) == 0 {
		return
	}
	ctx := st.buildDocContext(p, s, activeEntry, blocks, editingBlockID, beginEdit)
	bizblock.RenderBlockTree(p, ctx)
}

func renderNotesBaseEmbedDocBlock(p design.Palette, s *shell.Shell, st *Page, cur protocol.DocBlock) {
	targetID := "note-tracker"
	if cur.Kind.BaseEmbed != nil && cur.Kind.BaseEmbed.NoteId != "" {
		targetID = string(cur.Kind.BaseEmbed.NoteId)
	}
	st.mu.Lock()
	baseDoc := st.activeBaseDocLocked(targetID)
	st.mu.Unlock()

	myui.Column().Label("notes-base-embed-"+cur.ID).Style(style.Padding(10), style.Gap(8), style.Radius(design.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8)).Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				design.Icon("catalog", 13, p.Accent)
				design.Text(locales.NotesEmbeddedBase()+targetID, design.RoleMuted, p, style.TextColor(p.Ink))
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				fIn := design.BareInput(st.BaseEmbedFilter, p)
				fIn.Placeholder(locales.NotesFilterRows2())
				fIn.Style(style.Width(130), style.Height(24), style.PaddingX(6), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
				fIn.Label("notes-base-embed-filter-" + cur.ID)
				design.ActionButton(locales.NotesOpenBase(), design.ButtonSecondary, p).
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
								style.Radius(design.DefaultRadii.MD),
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
								design.Text(title, design.RoleMuted, p, style.TextColor(p.Ink))
								if statusVal != "" {
									design.Tag(baseStatusDisplay(statusVal), baseSelectTone(statusVal), p)
								}
							})
					}
				})
			})
		}
	})
}

func renderNotesRichInlineTextPlaceholder(p design.Palette, s *shell.Shell, st *Page, txt, placeholder string) {
	if strings.TrimSpace(txt) == "" && placeholder != "" {
		design.Text(placeholder, design.RoleBody, p, style.TextColor(p.Faint), style.LineHeight(1.6))
		return
	}
	if strings.ContainsAny(txt, "*`[") || strings.Contains(txt, "\n") {
		opts := widgets.PapertrailsMarkdownOptions(p)
		if st != nil && st.OnOpenMarkdownLink != nil {
			cb := st.OnOpenMarkdownLink
			opts.OnLink = func(url string) { cb(s, url) }
		}
		mymd.View(txt, opts).
			IgnoreInput(true).
			Style(style.Width(style.Percent(100)))
		return
	}
	design.Text(txt, design.RoleBody, p, style.LineHeight(1.6))
}
