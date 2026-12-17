package notes

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Commit only the active cell. A stale focus-leave event must never write the next draft.
func (st *Page) finishBaseEdit(s *shell.Shell, id string) bool {
	st.mu.Lock()
	r, c := st.BaseEditRowID, st.BaseEditColID
	if r == "" {
		st.mu.Unlock()
		return true
	}
	doc := st.activeBaseDocLocked(id)
	if doc == nil || len(doc.Sheets) == 0 {
		st.mu.Unlock()
		return false
	}
	sheet := doc.Sheets[0]
	st.mu.Unlock()
	for _, col := range sheet.Columns {
		if col.ID != c {
			continue
		}
		draft := st.BaseEditDraft.Peek()
		for _, row := range sheet.Rows {
			if row.ID == r && note.CellAsText(row.Cells[c]) == draft {
				st.cancelBaseEdit(s)
				return true
			}
		}
		return st.updateBaseCellRPC(s, id, r, c, col.Kind, draft)
	}
	return false
}

func (st *Page) beginBaseEdit(s *shell.Shell, row protocol.BaseRow, col protocol.BaseColumn) {
	st.mu.Lock()
	if st.BaseEditRowID != "" {
		st.mu.Unlock()
		return
	}
	st.BaseEditRowID, st.BaseEditColID = row.ID, col.ID
	st.baseFocusPending = true
	st.baseRevealRow = row.ID
	st.BaseViewKind = protocol.BaseViewKindTable
	st.mu.Unlock()
	st.BaseError.Set("")
	st.BaseEditDraft.Set(note.CellAsText(row.Cells[col.ID]))
	st.BaseSelectedID.Set(row.ID)
	st.bump(s)
}

func (st *Page) cancelBaseEdit(s *shell.Shell) {
	st.mu.Lock()
	st.BaseEditRowID, st.BaseEditColID = "", ""
	st.mu.Unlock()
	st.BaseError.Set("")
	st.bump(s)
}

func renderBaseInput(p design.Palette, s *shell.Shell, st *Page, noteID string, b baseViewSnapshot, row protocol.BaseRow, i int) {
	col := b.columns[i]
	submit := func() bool {
		st.mu.Lock()
		active := st.BaseEditRowID == row.ID && st.BaseEditColID == col.ID
		st.mu.Unlock()
		return active && st.SelectedNoteID.Peek() == noteID && st.finishBaseEdit(s, noteID)
	}
	inp := design.BareInput(st.BaseEditDraft, p)
	inp.Label("base-cell-input")
	inp.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.PaddingX(4), style.Radius(design.DefaultRadii.SM), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Focus), style.FontSize(13), style.TextColor(p.Ink))
	if col.Kind == protocol.BaseColumnKindNumber || col.Kind == protocol.BaseColumnKindRating {
		inp.Style(style.TextAlign(style.End), style.FontFeatures("tnum"))
	}
	if col.Kind == protocol.BaseColumnKindDate {
		inp.Placeholder("YYYY-MM-DD")
	}
	// A filter refresh rebuilds the grid. Only a newly opened cell may claim focus.
	st.mu.Lock()
	focus := st.baseFocusPending
	st.baseFocusPending = false
	st.mu.Unlock()
	if focus {
		inp.AutoFocus(myui.FocusOptions{})
	}
	inp.OnFocus(func(in bool) {
		if !in && !inp.Composing() {
			submit()
		}
	})
	inp.OnSubmit(func() {
		if !inp.Composing() {
			submit()
		}
	})
	inp.OnTextKey(func(k myui.TextKey) bool {
		if inp.Composing() {
			return false
		}
		switch k.Key {
		case myui.KeyEscape:
			st.cancelBaseEdit(s)
			return true
		case myui.KeyTab:
			if !submit() || b.isAcceptance {
				return true
			}
			delta := 1
			if k.Mods&myui.Shift != 0 {
				delta = -1
			}
			for ri, current := range b.rows {
				if current.ID != row.ID {
					continue
				}
				for j := i + delta; ; j += delta {
					if j < 0 || j >= len(b.columns) {
						ri += delta
						if ri < 0 || ri >= len(b.rows) {
							return true
						}
						if delta > 0 {
							j = 0
						} else {
							j = len(b.columns) - 1
						}
					}

					next := b.columns[j]
					if next.Kind == protocol.BaseColumnKindText || next.Kind == protocol.BaseColumnKindDate || next.Kind == protocol.BaseColumnKindNumber || next.Kind == protocol.BaseColumnKindUrl || next.Kind == protocol.BaseColumnKindRating {
						st.beginBaseEdit(s, b.rows[ri], next)
						return true
					}
				}
			}
			return true
		}
		return false
	})

}

func baseIssueLabel(s *shell.Shell, id string) string {
	if id != "" && s != nil && s.Bridge != nil {
		if board := s.Bridge.Board(); board != nil {
			for _, issue := range board.Issues {
				if issue.Id == id {
					return fmt.Sprintf("#%d %s", issue.Number, issue.Title)
				}
			}
		}
	}
	return id
}

func renderBaseChoice(p design.Palette, s *shell.Shell, st *Page, noteID string, row protocol.BaseRow, col protocol.BaseColumn, txt string) {
	m := design.Menu(nil, p)
	m.Trigger.Label("base-cell-"+row.ID+"-"+col.ID).Style(style.Width(style.Fill), style.Height(30), style.Justify(style.Start), style.FocusVisible(style.Background(p.Selected)), style.Align(style.Center), style.Direction(style.Horizontal), style.Cursor(style.CursorPointer)).Children(func() {
		if txt == "" {
			design.Text("—", design.RoleMuted, p)
			return
		}
		if col.Kind == protocol.BaseColumnKindIssueRef {
			design.Ellipsis(baseIssueLabel(s, txt), design.RoleBody, p, style.MinWidth(0), style.TextColor(p.Link))
			return
		}
		design.Tag(baseDisplay(col, txt), baseSelectTone(txt), p).Style(style.NoShrink(false)).Tooltip(baseDisplay(col, txt))
	})
	m.Popup(270, func() {
		choose := func(id, label string) {
			icon := ""
			if txt == id {
				icon = "check"
			}
			m.Item(icon, label, "", false, func() {
				if st.finishBaseEdit(s, noteID) {
					st.updateBaseCellRPC(s, noteID, row.ID, col.ID, col.Kind, id)
				}
			}).Label("base-choice-" + id)
		}
		if col.Kind == protocol.BaseColumnKindIssueRef {
			board := s.Bridge.Board()
			if board == nil || len(board.Issues) == 0 {
				design.Text(locales.NotesIssueEmpty(), design.RoleMuted, p)
			} else {
				for _, issue := range board.Issues {
					choose(issue.Id, fmt.Sprintf("#%d %s", issue.Number, issue.Title))
				}
			}
		} else if col.Options != nil {
			for _, opt := range *col.Options {
				choose(opt.Value, baseDisplay(col, opt.Value))
			}
		}
		if txt != "" {
			m.Separator()
			choose("", locales.NotesClearValue())
		}
	})
}

func renderBaseRules(p design.Palette, s *shell.Shell, st *Page, b baseViewSnapshot) {
	label := locales.NotesSort()
	icon := "moveUp"
	if b.sortDesc {
		icon = "moveDown"

	}
	for _, c := range b.columns {
		if c.ID == b.sortColID {
			label = locales.NotesSort() + " " + c.Name
		}
	}
	trigger := design.ActionButtonWithIcon(icon, label, design.ButtonSecondary, p).Label("base-sort-cycle").OnClick(func() { st.baseSortOpen.Set(!st.baseSortOpen.Peek()) })
	design.Popover(trigger, st.baseSortOpen, design.PopoverOptions{Width: 280}, func() {
		set := func(id string, desc bool) {
			st.mu.Lock()
			st.BaseSortColID, st.BaseSortDesc = id, desc
			st.mu.Unlock()
			st.baseSortOpen.Set(false)
			st.bump(s)
		}
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2), style.MaxHeight(340), style.Overflow(style.Scroll)).Children(func() {
			design.MenuRow("undo", locales.NotesSortDefault(), "", false, p).Label("base-sort-clear").OnClick(func() { set("", false) })
			for _, col := range b.columns {
				myui.Row().Style(style.Height(28), style.NoShrink(true), style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Ellipsis(col.Name, design.RoleBody, p, style.Grow(1), style.MinWidth(0))
					design.IconButton("moveUp", design.PickLocale(!notesIsEn(s), "升序", "Ascending"), b.sortColID == col.ID && !b.sortDesc, p).Label("base-sort-asc-" + col.ID).OnClick(func() { set(col.ID, false) })
					design.IconButton("moveDown", design.PickLocale(!notesIsEn(s), "降序", "Descending"), b.sortColID == col.ID && b.sortDesc, p).Label("base-sort-desc-" + col.ID).OnClick(func() { set(col.ID, true) })
				})
			}
		})
	}, p)
	if b.viewKind == protocol.BaseViewKindBoard {
		if c := groupingColumn(b.columns, b.groupByCol); c != nil {
			m := design.Menu(nil, p)
			m.Trigger.Label("base-group-cycle").Style(style.Height(28), style.PaddingX(8), style.Justify(style.Center), style.Background(p.Side), style.Radius(design.DefaultRadii.MD)).Children(func() { design.Text(locales.NotesGroup()+" "+c.Name, design.RoleBody, p) })
			m.Popup(232, func() {
				for _, col := range b.columns {
					switch col.Kind {
					case protocol.BaseColumnKindSelect, protocol.BaseColumnKindDate, protocol.BaseColumnKindAgentRef:
						icon := ""
						if col.ID == c.ID {
							icon = "check"
						}
						m.Item(icon, col.Name, "", false, func() { st.mu.Lock(); st.BaseGroupByCol = col.ID; st.mu.Unlock(); st.bump(s) }).Label("base-group-" + col.ID)
					}
				}
			})
		}
	}
	myui.Show(func() bool { return strings.TrimSpace(st.BaseFilterQuery.Get()) != "" }, func() {
		design.ActionButton(locales.AgentsClearFilters(), design.ButtonGhost, p).Label("base-clear-filter").OnClick(func() { st.BaseFilterQuery.Set("") })
	})
}

func groupingColumn(cols []protocol.BaseColumn, id string) *protocol.BaseColumn {
	for i := range cols {
		if cols[i].ID == id {
			return &cols[i]
		}
	}
	return firstColumnOfKind(cols, protocol.BaseColumnKindSelect)
}

func (st *Page) resetBaseView() {
	st.mu.Lock()
	st.BaseViewKind = protocol.BaseViewKindTable
	st.BaseSortColID, st.BaseGroupByCol, st.BaseEditRowID, st.BaseEditColID = "", "", "", ""
	st.BaseSortDesc = false
	st.baseRevealRow = ""
	st.BaseNewColKind = protocol.BaseColumnKindText
	st.mu.Unlock()
	st.BaseError.Set("")
	st.BaseFilterQuery.Set("")
	st.BaseNewColName.Set("")
	st.BaseOptions.Set("")
	st.BaseSelectedID.Set("")
	if st.baseAddColSig != nil {
		st.baseAddColSig.Set(false)
		st.baseSortOpen.Set(false)
	}
}
