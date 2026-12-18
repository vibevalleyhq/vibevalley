package notes

import (
	"crypto/rand"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func baseCellText(s string) protocol.BaseCellValue {
	return protocol.BaseCellValue{Tag: protocol.BaseCellValueTagText, Text: s}
}

func baseCellNumber(n float64) protocol.BaseCellValue {
	return protocol.BaseCellValue{Tag: protocol.BaseCellValueTagNumber, Number: protocol.JsNumber(n)}
}

func defaultBaseDocuments() map[string]*note.BaseDocument {
	docs := make(map[string]*note.BaseDocument)

	scoreFormula := `IF({status} == "Done", {points} * 2, {points})`
	statusOpts := []protocol.BaseSelectOption{
		{Value: "Todo", Label: new("待办"), Color: new("slate")},
		{Value: "Doing", Label: new("进行中"), Color: new("amber")},
		{Value: "Done", Label: new("已完成"), Color: new("green")},
	}
	trackerDoc := note.BaseDocument{
		Version: note.BaseSchemaVersion,
		Sheets: []protocol.BaseSheet{
			{
				ID:   "main",
				Name: "Q4 研发交付与人事行政重点台账",
				Columns: []protocol.BaseColumn{
					{ID: "title", Name: "事项名称", Kind: protocol.BaseColumnKindText},
					{
						ID:      "status",
						Name:    "状态",
						Kind:    protocol.BaseColumnKindSelect,
						Options: &statusOpts,
					},
					{ID: "points", Name: "权重分", Kind: protocol.BaseColumnKindNumber},
					{ID: "weighted", Name: "加权值", Kind: protocol.BaseColumnKindFormula, Formula: &scoreFormula},
					{ID: "due", Name: "截止日期", Kind: protocol.BaseColumnKindDate},
				},
				Rows: []protocol.BaseRow{
					{
						ID: "r1",
						Cells: map[string]protocol.BaseCellValue{
							"title":  baseCellText("网关 OAuth2 PKCE 令牌轮换与限流"),
							"status": baseCellText("Done"),
							"points": baseCellNumber(8),
							"due":    baseCellText("2026-12-08"),
						},
					},
					{
						ID: "r2",
						Cells: map[string]protocol.BaseCellValue{
							"title":  baseCellText("12 月首批 6 位新员工入职设备开通"),
							"status": baseCellText("Doing"),
							"points": baseCellNumber(5),
							"due":    baseCellText("2026-12-09"),
						},
					},
					{
						ID: "r3",
						Cells: map[string]protocol.BaseCellValue{
							"title":  baseCellText("控制台 429 退避横幅与会话续期弹窗"),
							"status": baseCellText("Todo"),
							"points": baseCellNumber(3),
							"due":    baseCellText("2026-12-10"),
						},
					},
					{
						ID: "r4",
						Cells: map[string]protocol.BaseCellValue{
							"title":  baseCellText("11 月研发与产品中心差旅报销抽检"),
							"status": baseCellText("Done"),
							"points": baseCellNumber(5),
							"due":    baseCellText("2026-12-08"),
						},
					},
				},
				Views: []protocol.BaseViewConfig{
					{ID: "v-table", Name: "表格", Kind: protocol.BaseViewKindTable},
					{ID: "v-board", Name: "看板", Kind: protocol.BaseViewKindBoard, GroupBy: new("status")},
					{ID: "v-gallery", Name: "画廊", Kind: protocol.BaseViewKindGallery},
					{ID: "v-timeline", Name: "日历", Kind: protocol.BaseViewKindTimeline, GroupBy: new("due")},
				},
			},
		},
	}
	docs["note-tracker"] = &trackerDoc

	accDoc := note.AcceptanceBaseDocument(
		protocol.AcceptancePresetGeneral,
		[]string{
			"零 CGo 三端交叉编译通过（darwin / windows / linux）",
			"CRDT SEC 并发一致性测试在 -race 下全绿",
			"Base 四视图实时公式投影与验收锁状态一致",
		},
		nil,
		1700000000000,
	)
	if len(accDoc.Sheets) > 0 && len(accDoc.Sheets[0].Rows) > 0 {
		accDoc.Sheets[0].Rows[0].Cells[note.AccColResult] = baseCellText(string(protocol.AcceptanceResultPass))
	}
	docs["note-accept"] = &accDoc
	return docs
}

func (st *Page) activeBaseDocLocked(noteID string) *note.BaseDocument {
	if doc, ok := st.BaseDocs[noteID]; ok && doc != nil {
		return doc
	}
	return nil
}

// Save the candidate sheet before publishing it. Failed writes retain the editor and its draft.
func (st *Page) saveBaseSheet(s *shell.Shell, noteID string, doc *note.BaseDocument, sheet protocol.BaseSheet, summary string) bool {
	next := *doc
	next.Sheets = slices.Clone(doc.Sheets)
	next.Sheets[0] = sheet
	encoded, err := note.SerializeBaseDocument(&next)
	st.mu.Lock()
	live := st.ServerSynced
	st.mu.Unlock()
	if err != nil || (!st.writeNoteFile(s, noteID, protocol.TypeSpec(protocol.NoteTypeBase).EntryPath, encoded, summary) && live) {
		st.BaseError.Set(locales.NotesSaveSyncFailed())
		return false
	}
	st.mu.Lock()
	if st.activeBaseDocLocked(noteID) != doc {
		st.mu.Unlock()
		return false
	}
	doc.Sheets[0] = sheet
	st.BaseEditRowID, st.BaseEditColID = "", ""
	st.mu.Unlock()
	st.BaseError.Set("")
	st.emitPresence(s, noteID, "base:"+noteID, summary)
	return true
}

func (st *Page) addBaseRow(s *shell.Shell, noteID string) string {
	return st.addBaseRowWithCells(s, noteID, map[string]protocol.BaseCellValue{})
}
func (st *Page) addBaseRowWithCells(s *shell.Shell, noteID string, cells map[string]protocol.BaseCellValue) string {
	if !st.finishBaseEdit(s, noteID) {
		return ""
	}
	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	if doc == nil || len(doc.Sheets) == 0 {
		st.mu.Unlock()
		return ""
	}
	sheet := doc.Sheets[0]
	rowID := "r_" + rand.Text()
	sheet.Rows = append(slices.Clip(sheet.Rows), protocol.BaseRow{ID: rowID, Cells: cells})
	st.mu.Unlock()
	if !st.saveBaseSheet(s, noteID, doc, sheet, "add base row "+rowID) {
		return ""
	}
	st.BaseFilterQuery.Set("")
	st.BaseSelectedID.Set(rowID)

	st.markViewDirty(s)
	return rowID
}

func (st *Page) addBaseColumn(s *shell.Shell, noteID, name string, kind protocol.BaseColumnKind) string {
	if !st.finishBaseEdit(s, noteID) {
		return ""
	}
	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	if doc == nil || len(doc.Sheets) == 0 {
		st.mu.Unlock()
		return ""
	}
	sheet := doc.Sheets[0]
	colID := "col_" + rand.Text()
	colName := strings.TrimSpace(name)
	if problem := baseColumnProblem(sheet.Columns, colName); problem != "" {
		st.mu.Unlock()
		return ""
	}
	col := protocol.BaseColumn{ID: colID, Name: colName, Kind: kind}
	if kind == protocol.BaseColumnKindSelect {
		var opts []protocol.BaseSelectOption
		for _, v := range strings.FieldsFunc(st.BaseOptions.Peek(), func(r rune) bool { return r == ',' || r == '，' || r == '\n' }) {
			v = strings.TrimSpace(v)
			if v != "" && !slices.ContainsFunc(opts, func(o protocol.BaseSelectOption) bool { return strings.EqualFold(o.Value, v) }) {
				opts = append(opts, protocol.BaseSelectOption{Value: v, Label: new(v)})
			}
		}
		if len(opts) == 0 {
			st.mu.Unlock()
			return ""
		}
		col.Options = &opts
	}
	sheet.Columns = append(slices.Clip(sheet.Columns), col)
	st.mu.Unlock()
	if !st.saveBaseSheet(s, noteID, doc, sheet, "add base column "+colName) {
		return ""
	}
	if st.baseAddColSig != nil {
		st.baseAddColSig.Set(false)
	}

	if st.BaseNewColName != nil {
		st.BaseNewColName.Set("")
		st.BaseOptions.Set("")
	}

	st.markViewDirty(s)
	return colID
}

func baseColumnProblem(cols []protocol.BaseColumn, name string) string {
	if name == "" {
		return locales.NotesColumnName()
	}
	for _, c := range cols {
		if strings.EqualFold(c.Name, name) {
			return locales.NotesDuplicateColumn()
		}
	}
	return ""
}

func baseDisplay(col protocol.BaseColumn, raw string) string {
	if col.Kind == protocol.BaseColumnKindSelect {
		if col.Options != nil {
			for _, opt := range *col.Options {
				if opt.Value == raw && opt.Label != nil {
					return *opt.Label
				}
			}
		}
		return baseStatusDisplay(raw)
	}
	return raw
}

func (st *Page) updateBaseCell(s *shell.Shell, noteID, rowID, colID string, kind protocol.BaseColumnKind, raw string) bool {
	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	if doc == nil || len(doc.Sheets) == 0 {
		st.mu.Unlock()
		return false
	}
	sheet := doc.Sheets[0]
	sheet.Rows = slices.Clone(sheet.Rows)
	problem := setBaseCell(&sheet, rowID, colID, kind, raw)
	if problem != "" {
		st.mu.Unlock()
		st.BaseError.Set(problem)
		return false
	}
	st.mu.Unlock()
	if !st.saveBaseSheet(s, noteID, doc, sheet, "update base cell "+rowID+"."+colID) {
		return false
	}
	st.markViewDirty(s)
	return true
}

func setBaseCell(sheet *protocol.BaseSheet, rowID, colID string, kind protocol.BaseColumnKind, raw string) string {
	var row *protocol.BaseRow
	for i := range sheet.Rows {
		if sheet.Rows[i].ID == rowID {
			if row != nil {
				return locales.NotesAmbiguousRow()
			}
			row = &sheet.Rows[i]
		}
	}
	if row == nil || kind == protocol.BaseColumnKindFormula {
		return locales.NotesAmbiguousRow()
	}
	cells := maps.Clone(row.Cells)
	if cells == nil {
		cells = make(map[string]protocol.BaseCellValue)
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		delete(cells, colID)
	} else {
		val := note.TextCell(raw)
		switch kind {
		case protocol.BaseColumnKindCheckbox:
			val = protocol.BaseCellValue{Tag: protocol.BaseCellValueTagBool, Bool: trimmed == "true"}
		case protocol.BaseColumnKindNumber, protocol.BaseColumnKindRating:
			v, err := strconv.ParseFloat(trimmed, 64)
			if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
				return locales.NotesInvalidNumber()
			}
			val = note.NumberCell(v)
		case protocol.BaseColumnKindDate:
			if _, err := time.Parse(time.DateOnly, trimmed); err != nil {
				return locales.NotesInvalidDate()
			}
			val = note.TextCell(trimmed)
		case protocol.BaseColumnKindIssueRef:
			val = protocol.BaseCellValue{Tag: protocol.BaseCellValueTagIssueRef, IssueId: protocol.IssueId(raw)}
		}
		cells[colID] = val
	}
	for _, err := range note.ValidateRowCells(sheet, &rowID, cells, sheet.Rows) {
		if err.ColumnID == colID {
			return err.ColumnName + " · " + err.Message
		}
	}
	row.Cells = cells
	return ""
}

func (st *Page) shiftBaseRowDate(s *shell.Shell, noteID, rowID, dateColID string, deltaDays int) string {
	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	if doc == nil || len(doc.Sheets) == 0 || dateColID == "" {
		st.mu.Unlock()
		return ""
	}
	sheet := &doc.Sheets[0]
	for _, row := range sheet.Rows {
		if row.ID != rowID {
			continue
		}
		current := note.CellAsText(row.Cells[dateColID])
		st.mu.Unlock()
		t, err := time.Parse(time.DateOnly, current)
		if err != nil {
			return ""
		}
		next := t.AddDate(0, 0, deltaDays).Format(time.DateOnly)
		if st.updateBaseCell(s, noteID, rowID, dateColID, protocol.BaseColumnKindDate, next) {
			return next
		}
		return ""
	}
	st.mu.Unlock()
	return ""
}

func firstColumnOfKind(columns []protocol.BaseColumn, kind protocol.BaseColumnKind) *protocol.BaseColumn {
	for i := range columns {
		if columns[i].Kind == kind {
			return &columns[i]
		}
	}
	return nil
}

func firstTitleColumn(columns []protocol.BaseColumn) *protocol.BaseColumn {
	for i := range columns {
		if columns[i].Kind == protocol.BaseColumnKindText {
			return &columns[i]
		}
	}
	if len(columns) > 0 {
		return &columns[0]
	}
	return nil
}

func baseStatusDisplay(label string) string {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "done":
		return "已完成"
	case "doing":
		return "进行中"
	case "todo":
		return "待办"
	case "pass", "passed":
		return "通过"
	default:
		return label
	}
}

func baseSelectTone(label string) design.TagTone {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "done", "passed", "pass", "ready", "已完成":
		return design.TagToneOk
	case "doing", "in progress", "pending", "review", "进行中":
		return design.TagToneWait
	case "failed", "blocked", "rejected":
		return design.TagToneBad
	default:
		return design.TagToneInfo
	}
}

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
		return st.updateBaseCell(s, id, r, c, col.Kind, draft)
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
	st.markViewDirty(s)
}

func (st *Page) cancelBaseEdit(s *shell.Shell) {
	st.mu.Lock()
	st.BaseEditRowID, st.BaseEditColID = "", ""
	st.mu.Unlock()
	st.BaseError.Set("")
	st.markViewDirty(s)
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
	popupW := design.MenuWidthCompact
	if col.Kind == protocol.BaseColumnKindIssueRef {
		popupW = design.MenuWidthWide
	}
	m.Popup(popupW, func() {
		choose := func(id, label string) {
			m.OptionItem(txt == id, label, func() {
				if st.finishBaseEdit(s, noteID) {
					st.updateBaseCell(s, noteID, row.ID, col.ID, col.Kind, id)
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
			m.Item("close", locales.NotesClearValue(), "", false, func() {
				if st.finishBaseEdit(s, noteID) {
					st.updateBaseCell(s, noteID, row.ID, col.ID, col.Kind, "")
				}
			}).Label("base-choice-")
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
			st.markViewDirty(s)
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
			m.Popup(design.MenuWidthStandard, func() {
				for _, col := range b.columns {
					switch col.Kind {
					case protocol.BaseColumnKindSelect, protocol.BaseColumnKindDate, protocol.BaseColumnKindAgentRef:
						m.OptionItem(col.ID == c.ID, col.Name, func() { st.mu.Lock(); st.BaseGroupByCol = col.ID; st.mu.Unlock(); st.markViewDirty(s) }).Label("base-group-" + col.ID)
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
