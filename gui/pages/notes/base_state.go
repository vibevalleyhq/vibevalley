package notes

import (
	"fmt"
	"strconv"
	"strings"
	"time"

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
	if doc, ok := st.BaseDocs["note-tracker"]; ok && doc != nil {
		return doc
	}
	fallback := note.BaseDocumentForTemplate(protocol.BaseTemplateKindBlank, "Base")
	st.BaseDocs[noteID] = &fallback
	return &fallback
}

func (st *Page) persistBaseDocRPC(s *shell.Shell, noteID string, doc *note.BaseDocument, summary string) {
	if doc == nil {
		return
	}
	encoded, err := note.SerializeBaseDocument(doc)
	if err == nil {
		entryPath := protocol.TypeSpec(protocol.NoteTypeBase).EntryPath
		st.writeNoteFileRPC(s, noteID, entryPath, encoded, summary)
	}
	st.emitPresenceRPC(s, noteID, "base:"+noteID, summary)
}

func (st *Page) addBaseRowRPC(s *shell.Shell, noteID string) string {
	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	if doc == nil || len(doc.Sheets) == 0 {
		st.mu.Unlock()
		return ""
	}
	sheet := &doc.Sheets[0]
	st.BaseNextRowSeq++
	rowID := fmt.Sprintf("r%d", st.BaseNextRowSeq)
	cells := make(map[string]protocol.BaseCellValue, len(sheet.Columns))
	for _, col := range sheet.Columns {
		switch col.Kind {
		case protocol.BaseColumnKindText:
			cells[col.ID] = baseCellText(fmt.Sprintf("新增事项 %d", st.BaseNextRowSeq))
		case protocol.BaseColumnKindSelect:
			val := "Todo"
			if col.Options != nil && len(*col.Options) > 0 {
				val = (*col.Options)[0].Value
			}
			cells[col.ID] = baseCellText(val)
		case protocol.BaseColumnKindNumber:
			cells[col.ID] = baseCellNumber(3)
		case protocol.BaseColumnKindDate:
			cells[col.ID] = baseCellText("2026-12-15")
		}
	}
	sheet.Rows = append(sheet.Rows, protocol.BaseRow{
		ID:    rowID,
		Cells: cells,
	})
	st.LastStatusMsg = "已新增行 " + rowID
	st.mu.Unlock()

	if st.BaseSelectedID != nil {
		st.BaseSelectedID.Set(rowID)
	}
	st.persistBaseDocRPC(s, noteID, doc, "add base row "+rowID)
	st.bump(s)
	return rowID
}

func (st *Page) addBaseColumnRPC(s *shell.Shell, noteID, name string, kind protocol.BaseColumnKind) string {
	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	if doc == nil || len(doc.Sheets) == 0 {
		st.mu.Unlock()
		return ""
	}
	sheet := &doc.Sheets[0]
	st.BaseNextColSeq++
	colID := fmt.Sprintf("col_%d", st.BaseNextColSeq)
	colName := strings.TrimSpace(name)
	if colName == "" {
		colName = fmt.Sprintf("新列 %d", st.BaseNextColSeq)
	}
	if kind == "" {
		kind = protocol.BaseColumnKindText
	}
	col := protocol.BaseColumn{
		ID:   colID,
		Name: colName,
		Kind: kind,
	}
	if kind == protocol.BaseColumnKindSelect {
		opts := []protocol.BaseSelectOption{
			{Value: "Todo", Label: new("待办"), Color: new("slate")},
			{Value: "Doing", Label: new("进行中"), Color: new("amber")},
			{Value: "Done", Label: new("已完成"), Color: new("green")},
		}
		col.Options = &opts
	}
	sheet.Columns = append(sheet.Columns, col)
	st.LastStatusMsg = "已新增列 " + colName
	st.mu.Unlock()
	if st.baseAddColSig != nil {
		st.baseAddColSig.Set(false)
	}

	if st.BaseNewColName != nil {
		st.BaseNewColName.Set("")
	}
	st.persistBaseDocRPC(s, noteID, doc, "add base column "+colName)
	st.bump(s)
	return colID
}

func (st *Page) updateBaseCellRPC(s *shell.Shell, noteID, rowID, colID string, colKind protocol.BaseColumnKind, rawValue string) {
	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	if doc == nil || len(doc.Sheets) == 0 {
		st.mu.Unlock()
		return
	}
	sheet := &doc.Sheets[0]
	for i := range sheet.Rows {
		if sheet.Rows[i].ID != rowID {
			continue
		}
		if sheet.Rows[i].Cells == nil {
			sheet.Rows[i].Cells = make(map[string]protocol.BaseCellValue)
		}
		switch colKind {
		case protocol.BaseColumnKindNumber:
			if v, err := strconv.ParseFloat(strings.TrimSpace(rawValue), 64); err == nil {
				sheet.Rows[i].Cells[colID] = baseCellNumber(v)
			} else {
				sheet.Rows[i].Cells[colID] = baseCellText(rawValue)
			}
		default:
			sheet.Rows[i].Cells[colID] = baseCellText(rawValue)
		}
		break
	}
	st.BaseEditRowID = ""
	st.BaseEditColID = ""
	st.LastStatusMsg = fmt.Sprintf("已更新单元格 %s.%s", rowID, colID)
	st.mu.Unlock()

	st.persistBaseDocRPC(s, noteID, doc, "update base cell "+rowID+"."+colID)
	st.bump(s)
}

func nextBaseSelectOption(col protocol.BaseColumn, cur string) string {
	if col.Options != nil && len(*col.Options) > 0 {
		opts := *col.Options
		for i, o := range opts {
			if o.Value == cur {
				return opts[(i+1)%len(opts)].Value
			}
		}
		return opts[0].Value
	}
	switch strings.ToLower(strings.TrimSpace(cur)) {
	case "todo":
		return "Doing"
	case "doing":
		return "Done"
	default:
		return "Todo"
	}
}

func (st *Page) cycleBaseSort(s *shell.Shell, columns []protocol.BaseColumn) {
	st.mu.Lock()
	if len(columns) == 0 {
		st.mu.Unlock()
		return
	}
	if st.BaseSortColID == "" {
		st.BaseSortColID = columns[0].ID
		st.BaseSortDesc = false
	} else if !st.BaseSortDesc {
		st.BaseSortDesc = true
	} else {
		nextIdx := 0
		for i, col := range columns {
			if col.ID == st.BaseSortColID {
				nextIdx = i + 1
				break
			}
		}
		if nextIdx >= len(columns) {
			st.BaseSortColID = ""
			st.BaseSortDesc = false
		} else {
			st.BaseSortColID = columns[nextIdx].ID
			st.BaseSortDesc = false
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) cycleBaseGroupBy(s *shell.Shell, columns []protocol.BaseColumn) {
	st.mu.Lock()
	var candidates []string
	for _, col := range columns {
		if col.Kind == protocol.BaseColumnKindSelect || col.Kind == protocol.BaseColumnKindDate || col.Kind == protocol.BaseColumnKindAgentRef {
			candidates = append(candidates, col.ID)
		}
	}
	if len(candidates) > 0 {
		nextIdx := 0
		for i, cid := range candidates {
			if cid == st.BaseGroupByCol {
				nextIdx = (i + 1) % len(candidates)
				break
			}
		}
		st.BaseGroupByCol = candidates[nextIdx]
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) shiftBaseRowDateRPC(s *shell.Shell, noteID, rowID, dateColID string, deltaDays int) string {
	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	if doc == nil || len(doc.Sheets) == 0 || dateColID == "" {
		st.mu.Unlock()
		return ""
	}
	sheet := &doc.Sheets[0]
	var nextDate string
	for i := range sheet.Rows {
		if sheet.Rows[i].ID != rowID {
			continue
		}
		cur := strings.TrimSpace(note.CellAsText(sheet.Rows[i].Cells[dateColID]))
		t, err := time.Parse("2006-01-02", cur)
		if err != nil {
			t = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
		}
		nextDate = t.AddDate(0, 0, deltaDays).Format("2006-01-02")
		if sheet.Rows[i].Cells == nil {
			sheet.Rows[i].Cells = make(map[string]protocol.BaseCellValue)
		}
		sheet.Rows[i].Cells[dateColID] = baseCellText(nextDate)
		break
	}
	st.LastStatusMsg = fmt.Sprintf("已调整 %s 排期至 %s", rowID, nextDate)
	st.mu.Unlock()
	if nextDate != "" {
		st.persistBaseDocRPC(s, noteID, doc, fmt.Sprintf("shift %s date to %s", rowID, nextDate))
		st.bump(s)
	}
	return nextDate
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
