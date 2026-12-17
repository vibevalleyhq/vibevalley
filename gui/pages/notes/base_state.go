package notes

import (
	"crypto/rand"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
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
	if err != nil || (!st.writeNoteFileRPC(s, noteID, protocol.TypeSpec(protocol.NoteTypeBase).EntryPath, encoded, summary) && live) {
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
	st.emitPresenceRPC(s, noteID, "base:"+noteID, summary)
	return true
}

func (st *Page) addBaseRowRPC(s *shell.Shell, noteID string) string {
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

	st.bump(s)
	return rowID
}

func (st *Page) addBaseColumnRPC(s *shell.Shell, noteID, name string, kind protocol.BaseColumnKind) string {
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

	st.bump(s)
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

func (st *Page) updateBaseCellRPC(s *shell.Shell, noteID, rowID, colID string, kind protocol.BaseColumnKind, raw string) bool {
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
	st.bump(s)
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

func (st *Page) shiftBaseRowDateRPC(s *shell.Shell, noteID, rowID, dateColID string, deltaDays int) string {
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
		if st.updateBaseCellRPC(s, noteID, rowID, dateColID, protocol.BaseColumnKindDate, next) {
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
