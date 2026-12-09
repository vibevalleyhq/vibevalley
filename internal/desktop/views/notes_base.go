package views

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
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

func (st *notesViewState) activeBaseDocLocked(noteID string) *note.BaseDocument {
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

func (st *notesViewState) persistBaseDocRPC(s *shell.Shell, noteID string, doc *note.BaseDocument, summary string) {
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

func (st *notesViewState) addBaseRowRPC(s *shell.Shell, noteID string) string {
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

func (st *notesViewState) addBaseColumnRPC(s *shell.Shell, noteID, name string, kind protocol.BaseColumnKind) string {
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
	st.BaseAddColOpen = false
	st.LastStatusMsg = "已新增列 " + colName
	st.mu.Unlock()

	if st.BaseNewColName != nil {
		st.BaseNewColName.Set("")
	}
	st.persistBaseDocRPC(s, noteID, doc, "add base column "+colName)
	st.bump(s)
	return colID
}

func (st *notesViewState) updateBaseCellRPC(s *shell.Shell, noteID, rowID, colID string, colKind protocol.BaseColumnKind, rawValue string) {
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

// renderNotesBaseView renders the 4 Base views (Table, Board, Gallery, Calendar)
// in crisp Papertrails Warm Light / Dark styling backed by internal/note schema & formula evaluation.
func renderNotesBaseView(p components.Palette, s *shell.Shell, st *notesViewState, noteID string) {
	st.mu.Lock()
	doc, viewKind, selectedSig := st.activeBaseDocLocked(noteID), st.BaseViewKind, st.BaseSelectedID
	st.mu.Unlock()

	if doc == nil || len(doc.Sheets) == 0 {
		myui.Text(locales.NotesBaseDocumentHasNo()).Style(style.TextColor(p.Muted))
		return
	}

	myui.Dynamic(func() {
		if st.docRev != nil {
			_ = st.docRev.Get()
		}
		st.mu.Lock()
		doc = st.activeBaseDocLocked(noteID)
		editRowID, editColID := st.BaseEditRowID, st.BaseEditColID
		addColOpen, newColKind := st.BaseAddColOpen, st.BaseNewColKind
		sortColID, sortDesc, groupByCol := st.BaseSortColID, st.BaseSortDesc, st.BaseGroupByCol
		rowPickerOpen, rowPickerRow, rowPickerCol := st.BaseRowPickerOpen, st.BaseRowPickerTargetRowID, st.BaseRowPickerTargetColID
		st.mu.Unlock()
		filterQ := strings.ToLower(strings.TrimSpace(st.BaseFilterQuery.Get()))

		viewID := string(viewKind)
		snap, err := note.ProjectBaseViewDoc(protocol.NoteId(noteID), doc, protocol.BaseViewRequest{
			ViewId: &viewID,
		})
		sheet := doc.Sheets[0]
		evaluatedRows := make([]protocol.BaseRow, len(sheet.Rows))
		for i, row := range sheet.Rows {
			evaluatedRows[i] = note.EvaluateRowFormulas(sheet.Columns, row)
		}
		if err == nil && len(snap.Rows) > 0 {
			evaluatedRows = snap.Rows
		}
		columns := sheet.Columns
		if err == nil && len(snap.Columns) > 0 {
			columns = snap.Columns
		}

		// Apply live Base table filter & column sort.
		if filterQ != "" {
			filtered := make([]protocol.BaseRow, 0, len(evaluatedRows))
			for _, r := range evaluatedRows {
				matched := strings.Contains(strings.ToLower(r.ID), filterQ)
				if !matched {
					for _, col := range columns {
						if strings.Contains(strings.ToLower(note.CellAsText(r.Cells[col.ID])), filterQ) {
							matched = true
							break
						}
					}
				}
				if matched {
					filtered = append(filtered, r)
				}
			}
			evaluatedRows = filtered
		}
		if sortColID != "" {
			sort.SliceStable(evaluatedRows, func(i, j int) bool {
				a := note.CellAsText(evaluatedRows[i].Cells[sortColID])
				b := note.CellAsText(evaluatedRows[j].Cells[sortColID])
				if fa, ea := strconv.ParseFloat(a, 64); ea == nil {
					if fb, eb := strconv.ParseFloat(b, 64); eb == nil {
						if sortDesc {
							return fa > fb
						}
						return fa < fb
					}
				}
				if sortDesc {
					return a > b
				}
				return a < b
			})
		}

		isAcceptance := note.IsAcceptanceTable(doc)
		var accProg protocol.AcceptanceProgress
		if isAcceptance {
			accProg = note.AcceptanceProgress(doc)
		}

		myui.Column().
			Label("notes-base-view").
			Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Gap(12)).
			Children(func() {
				// Clean Papertrails 4-view segmented bar + add-row/add-col + row count + Acceptance lock badge
				myui.Row().
					Label("base-view-toolbar").
					Style(style.Gap(10), style.Align(style.Center), style.Justify(style.SpaceBetween)).
					Children(func() {
						components.SegmentedControl([]components.SegmentedOption{
							{ID: string(protocol.BaseViewKindTable), TestLabel: "base-view-btn-table", Label: locales.NotesTable()},
							{ID: string(protocol.BaseViewKindBoard), TestLabel: "base-view-btn-board", Label: locales.CommonBoard()},
							{ID: string(protocol.BaseViewKindGallery), TestLabel: "base-view-btn-gallery", Label: locales.NotesGallery()},
							{ID: string(protocol.BaseViewKindTimeline), TestLabel: "base-view-btn-timeline", Label: locales.CommonCalendar()},
						}, string(viewKind), func(id string) {
							st.mu.Lock()
							st.BaseViewKind = protocol.BaseViewKind(id)
							st.mu.Unlock()
							st.bump(s)
						}, p)

						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							if !isAcceptance {
								components.ActionButtonWithIcon("add", locales.NotesRow(), components.ButtonPrimary, p).Label("base-add-row").OnClick(func() {
									st.addBaseRowRPC(s, noteID)
								})
								components.ActionButtonWithIcon("add", locales.NotesCol(), components.ButtonSecondary, p).
									Label("base-add-col-toggle").
									OnClick(func() {
										st.mu.Lock()
										st.BaseAddColOpen = !st.BaseAddColOpen
										st.mu.Unlock()
										st.bump(s)
									})
							}
							components.PillBadge(fmt.Sprintf("%d %s", len(evaluatedRows), locales.NotesRows()), p)
							if isAcceptance {
								myui.Row().Label("base-acceptance-lock-badge").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									myui.Row().
										Style(
											style.PaddingX(8),
											style.PaddingY(3),
											style.Gap(4),
											style.Align(style.Center),
											style.Radius(components.DefaultRadii.MD),
											style.Background(p.WarnSoft),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
										).
										Children(func() {
											components.Icon("lock", 11, p.WarnInk)
											myui.Text(locales.NotesAcceptanceLocked()).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(11),
												style.FontWeight(500),
												style.TextColor(p.WarnInk),
											)
										})
									components.Tag(
										fmt.Sprintf("%s %d/%d", locales.NotesPassed(), accProg.Passed, accProg.Total),
										components.TagToneOk,
										p,
									)
								})
							}
						})
					})

				if addColOpen && !isAcceptance {
					myui.Row().
						Label("base-add-col-bar").
						Style(
							style.Padding(8, 12, 8, 12),
							style.Gap(8),
							style.Align(style.Center),
							style.Radius(components.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.NoShrink(true),
						).
						Children(func() {
							inp := myui.TextInput(st.BaseNewColName)
							inp.Placeholder(locales.NotesColumnName())
							inp.Style(style.Width(180), style.Height(28), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
							inp.Label("base-new-col-name")
							kinds := []struct {
								id   string
								text string
								kind protocol.BaseColumnKind
							}{
								{"text", locales.NotesText(), protocol.BaseColumnKindText},
								{"select", locales.NotesSelect(), protocol.BaseColumnKindSelect},
								{"number", locales.NotesNumber(), protocol.BaseColumnKindNumber},
								{"date", locales.NotesDate(), protocol.BaseColumnKindDate},
							}
							for _, k := range kinds {
								cur := k
								btnKind := components.ButtonSecondary
								if newColKind == cur.kind {
									btnKind = components.ButtonPrimary
								}
								components.ActionButton(cur.text, btnKind, p).
									Label("base-col-kind-" + cur.id).
									OnClick(func() {
										st.mu.Lock()
										st.BaseNewColKind = cur.kind
										st.mu.Unlock()
										st.bump(s)
									})
							}
							components.ActionButton(locales.NotesAddColumn(), components.ButtonPrimary, p).Label("base-add-col-confirm").OnClick(func() {
								st.addBaseColumnRPC(s, noteID, st.BaseNewColName.Get(), newColKind)
							})
						})
				}

				// Column sort / filter / group / relation-picker control strip
				myui.Row().
					Label("base-filter-sort-bar").
					Style(style.Gap(8), style.Wrap(true), style.Align(style.Center), style.NoShrink(true)).
					Children(func() {
						fIn := myui.TextInput(st.BaseFilterQuery)
						fIn.Placeholder(locales.NotesFilterRows())
						fIn.Style(style.Width(170), style.Height(26), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
						fIn.Label("base-filter-input")

						sortIcon := "filter"
						sortLbl := locales.NotesSortDefault()
						if sortColID != "" {
							sortIcon = "moveUp"
							if sortDesc {
								sortIcon = "moveDown"
							}
							sortLbl = fmt.Sprintf("%s %s", locales.NotesSort(), sortColID)
						}
						components.ActionButtonWithIcon(sortIcon, sortLbl, components.ButtonSecondary, p).
							Label("base-sort-cycle").
							OnClick(func() {
								st.cycleBaseSort(s, columns)
							})

						grpLbl := locales.NotesGroupStatus()
						if groupByCol != "" {
							grpLbl = locales.NotesGroup() + groupByCol
						}
						components.ActionButton(grpLbl, components.ButtonSecondary, p).
							Label("base-group-cycle").
							OnClick(func() {
								st.cycleBaseGroupBy(s, columns)
							})

						if !isAcceptance && len(evaluatedRows) > 0 {
							components.ActionButton(locales.NotesRowPicker(), components.ButtonSecondary, p).
								Label("base-row-picker-open").
								OnClick(func() {
									st.mu.Lock()
									st.BaseRowPickerOpen = !st.BaseRowPickerOpen
									if st.BaseRowPickerTargetRowID == "" {
										st.BaseRowPickerTargetRowID = evaluatedRows[0].ID
									}
									if st.BaseRowPickerTargetColID == "" && len(columns) > 0 {
										st.BaseRowPickerTargetColID = columns[0].ID
									}
									st.mu.Unlock()
									st.bump(s)
								})
						}
					})

				// BaseRowPicker relation/person/multi-select picker overlay
				if rowPickerOpen && !isAcceptance {
					myui.Column().
						Label("base-row-picker-panel").
						Style(
							style.Padding(10),
							style.Gap(8),
							style.Radius(components.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Accent),
							style.NoShrink(true),
						).
						Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
								myui.Text(locales.NotesRelationAgentPillPicker()).Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
								components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
									Label("base-row-picker-close").
									OnClick(func() {
										st.mu.Lock()
										st.BaseRowPickerOpen = false
										st.mu.Unlock()
										st.bump(s)
									})
							})
							myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
								for _, pick := range []struct {
									id  string
									val string
								}{
									{"agent-shenkuo", "沈括"},
									{"agent-linhui", "林徽"},
									{"agent-zuchongzhi", "祖冲之"},
									{"rel-iss-5", "#5 Refresh Token"},
									{"rel-iss-14", "#14 首批新员工入职"},
								} {
									cur := pick
									components.ActionButton(cur.val, components.ButtonSecondary, p).
										Label("base-pick-" + cur.id).
										OnClick(func() {
											st.updateBaseCellRPC(s, noteID, rowPickerRow, rowPickerCol, protocol.BaseColumnKindText, cur.val)
											st.mu.Lock()
											st.BaseRowPickerOpen = false
											st.mu.Unlock()
											st.bump(s)
										})
								}
							})
						})
				}

				switch viewKind {
				case protocol.BaseViewKindBoard:
					renderBaseBoardView(p, s, st, noteID, columns, evaluatedRows)
				case protocol.BaseViewKindGallery:
					renderBaseGalleryView(p, s, columns, evaluatedRows)
				case protocol.BaseViewKindTimeline:
					renderBaseCalendarView(p, s, st, noteID, columns, evaluatedRows, isAcceptance)
				default:
					renderBaseTableView(p, s, st, noteID, columns, evaluatedRows, selectedSig, editRowID, editColID, isAcceptance)
				}
			})
	})
}

func renderBaseTableView(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	noteID string,
	columns []protocol.BaseColumn,
	rows []protocol.BaseRow,
	selected *myui.Signal[string],
	editRowID, editColID string,
	isAcceptance bool,
) {
	myui.Dynamic(func() {
		selID := ""
		if selected != nil {
			selID = selected.Get()
		}

		myui.Column().
			Label("base-table-view").
			Style(
				style.Grow(1),
				style.Radius(components.DefaultRadii.LG),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Overflow(style.Clip),
			).
			Children(func() {
				// Warm #F6F4EE table header
				myui.Row().
					Style(
						style.Height(36),
						style.PaddingX(14),
						style.Gap(12),
						style.Align(style.Center),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).
					Children(func() {
						for i, col := range columns {
							w := float32(115)
							if i == 0 {
								w = 0
							}
							attrs := []style.Attr{style.Align(style.Center)}
							if w == 0 {
								attrs = append(attrs, style.Grow(1))
							} else {
								attrs = append(attrs, style.Width(w), style.NoShrink(true))
							}
							myui.Row().Style(attrs...).Children(func() {
								myui.Text(col.Name).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.FontWeight(500),
									style.TextColor(p.Muted),
									style.SingleLine(true),
								)
							})
						}
					})

				// Clean white table rows with hairline dividers & real inline cell editing
				myui.Column().Style(style.Grow(1), style.Overflow(style.Scroll)).Children(func() {
					if len(rows) == 0 {
						myui.Box().Style(style.Padding(24), style.Align(style.Center)).Children(func() {
							myui.Text(locales.NotesNoBaseRows()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Faint),
							)
						})
						return
					}
					renderBaseRow := func(cur protocol.BaseRow) {
						rowBg := p.Page
						if cur.ID == selID {
							rowBg = p.Selected
						}
						myui.Row().
							Label("base-row-"+cur.ID).
							Style(
								style.Width(style.Percent(100)),
								style.Height(40),
								style.PaddingX(14),
								style.Gap(12),
								style.Align(style.Center),
								style.Background(rowBg),
								style.BorderWidth(0, 0, 1, 0),
								style.BorderColor(p.Line.Alpha(0.7)),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if selected != nil {
									selected.Set(cur.ID)
								}
								st.bump(s)
							}).
							Children(func() {
								for i, col := range columns {
									colCur := col
									txt := note.CellAsText(cur.Cells[colCur.ID])
									attrs := []style.Attr{style.Align(style.Center), style.Overflow(style.Clip)}
									if i == 0 {
										attrs = append(attrs, style.Grow(1))
									} else {
										attrs = append(attrs, style.Width(115), style.NoShrink(true))
									}
									isEditing := editRowID == cur.ID && editColID == colCur.ID

									myui.Row().Style(attrs...).Children(func() {
										if isEditing && colCur.Kind != protocol.BaseColumnKindFormula {
											inp := myui.TextInput(st.BaseEditDraft)
											inp.Style(
												style.Grow(1),
												style.Height(26),
												style.PaddingX(6),
												style.Radius(components.DefaultRadii.MD),
												style.Background(p.Page),
												style.BorderWidth(1),
												style.BorderColor(p.Accent),
												style.FontSize(12),
												style.TextColor(p.Ink),
											)
											inp.Label("base-cell-input")
											components.ActionButtonWithIcon("check", "", components.ButtonPrimary, p).
												Label("base-cell-save").
												OnClick(func() {
													st.updateBaseCellRPC(s, noteID, cur.ID, colCur.ID, colCur.Kind, st.BaseEditDraft.Get())
												})
											return
										}

										if colCur.Kind == protocol.BaseColumnKindFormula {
											myui.Text(txt).Style(
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(12),
												style.FontWeight(500),
												style.TextColor(p.Accent),
												style.SingleLine(true),
											)
											return
										}

										myui.ButtonBase().
											Label("base-cell-"+cur.ID+"-"+colCur.ID).
											Style(
												style.Direction(style.Horizontal),
												style.Width(style.Percent(100)),
												style.Height(30),
												style.Align(style.Center),
												style.Justify(style.Start),
												style.Cursor(style.CursorPointer),
											).
											OnClick(func() {
												if selected != nil {
													selected.Set(cur.ID)
												}
												if isAcceptance && colCur.ID != note.AccColResult {
													return
												}
												if colCur.Kind == protocol.BaseColumnKindSelect {
													nextVal := nextBaseSelectOption(colCur, txt)
													st.updateBaseCellRPC(s, noteID, cur.ID, colCur.ID, colCur.Kind, nextVal)
													return
												}
												st.BaseEditDraft.Set(txt)
												st.mu.Lock()
												st.BaseEditRowID = cur.ID
												st.BaseEditColID = colCur.ID
												st.mu.Unlock()
												st.bump(s)
											}).
											Children(func() {
												switch {
												case colCur.Kind == protocol.BaseColumnKindSelect && txt != "":
													components.Tag(baseStatusDisplay(txt), baseSelectTone(txt), p)
												case colCur.Kind == protocol.BaseColumnKindDate:
													myui.Text(txt).Style(
														style.Font(components.DefaultTypography.Mono),
														style.FontSize(11),
														style.TextColor(p.Muted),
														style.SingleLine(true),
													)
												default:
													weight := 400
													if i == 0 {
														weight = 500
													}
													myui.Text(txt).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(12),
														style.FontWeight(weight),
														style.TextColor(p.Ink),
														style.SingleLine(true),
													)
												}
											})
									})
								}
							})
					}
					if len(rows) > 24 {
						widgets.VirtualList(p, widgets.VirtualListOptions[protocol.BaseRow, string]{
							Items:     rows,
							Key:       func(r protocol.BaseRow) string { return r.ID },
							RowHeight: 40,
							RenderRow: func(r protocol.BaseRow, _ myui.ListRow) {
								renderBaseRow(r)
							},
						})
					} else {
						for _, row := range rows {
							renderBaseRow(row)
						}
					}
				})
			})
	})
}

func renderBaseBoardView(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	noteID string,
	columns []protocol.BaseColumn,
	rows []protocol.BaseRow,
) {
	groupCol := firstColumnOfKind(columns, protocol.BaseColumnKindSelect)
	titleCol := firstTitleColumn(columns)

	order := []string{}
	grouped := make(map[string][]protocol.BaseRow)
	if groupCol != nil && groupCol.Options != nil {
		for _, opt := range *groupCol.Options {
			if _, seen := grouped[opt.Value]; !seen {
				order = append(order, opt.Value)
				grouped[opt.Value] = nil
			}
		}
	}
	for _, r := range rows {
		bucket := "Unassigned"
		if groupCol != nil {
			if txt := strings.TrimSpace(note.CellAsText(r.Cells[groupCol.ID])); txt != "" {
				bucket = txt
			}
		}
		if _, seen := grouped[bucket]; !seen {
			order = append(order, bucket)
		}
		grouped[bucket] = append(grouped[bucket], r)
	}

	myui.Row().Label("base-board-view").Style(style.Grow(1), style.Gap(12)).Children(func() {
		for _, bucket := range order {
			items := grouped[bucket]
			myui.Column().
				Label("base-board-col-"+strings.ToLower(bucket)).
				Style(
					style.Width(230),
					style.Padding(12),
					style.Gap(8),
					style.Background(p.Side),
					style.Radius(components.DefaultRadii.XL),
				).
				Children(func() {
					myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
						components.Tag(baseStatusDisplay(bucket), baseSelectTone(bucket), p)
						components.PillBadge(formatCount(len(items)), p)
					})
					for _, row := range items {
						curRow := row
						title := curRow.ID
						if titleCol != nil {
							if t := note.CellAsText(curRow.Cells[titleCol.ID]); t != "" {
								title = t
							}
						}
						myui.Column().
							Label("base-board-card-"+curRow.ID).
							Style(
								style.Padding(11),
								style.Gap(5),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Radius(components.DefaultRadii.LG),
								style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								if groupCol != nil {
									curVal := note.CellAsText(curRow.Cells[groupCol.ID])
									nextVal := nextBaseSelectOption(*groupCol, curVal)
									st.updateBaseCellRPC(s, noteID, curRow.ID, groupCol.ID, groupCol.Kind, nextVal)
								}
							}).
							Children(func() {
								myui.Text(title).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(500),
									style.TextColor(p.Ink),
								)
								for _, col := range columns {
									if col.Kind == protocol.BaseColumnKindFormula || col.Kind == protocol.BaseColumnKindDate {
										if txt := note.CellAsText(curRow.Cells[col.ID]); txt != "" {
											myui.Text(col.Name+": "+txt).Style(
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11),
												style.TextColor(p.Muted),
											)
										}
									}
								}
							})
					}
				})
		}
	})
}

func renderBaseGalleryView(p components.Palette, s *shell.Shell, columns []protocol.BaseColumn, rows []protocol.BaseRow) {
	titleCol := firstTitleColumn(columns)
	components.ScrollContainer(p, func() {
		myui.Row().Label("base-gallery-view").Style(style.Gap(12), style.Wrap(true)).Children(func() {
			for _, row := range rows {
				title := row.ID
				if titleCol != nil {
					if t := note.CellAsText(row.Cells[titleCol.ID]); t != "" {
						title = t
					}
				}
				myui.Column().
					Label("base-gallery-card-"+row.ID).
					Style(
						style.Width(228),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Radius(components.DefaultRadii.LG),
						style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
						style.Overflow(style.Clip),
					).
					Children(func() {
						myui.Box().Style(style.Height(22), style.Background(p.Side))
						myui.Column().Style(style.Padding(12), style.Gap(6)).Children(func() {
							myui.Text(title).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(600),
								style.TextColor(p.Ink),
							)
							for _, col := range columns {
								if titleCol != nil && col.ID == titleCol.ID {
									continue
								}
								txt := note.CellAsText(row.Cells[col.ID])
								if txt == "" {
									continue
								}
								myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									myui.Text(col.Name).Style(style.FontSize(11), style.TextColor(p.Faint))
									if col.Kind == protocol.BaseColumnKindSelect {
										components.Tag(baseStatusDisplay(txt), baseSelectTone(txt), p)
									} else {
										myui.Text(txt).Style(style.FontSize(11), style.TextColor(p.Muted))
									}
								})
							}
						})
					})
			}
		})
	}).TrackScroll(viewScrollState(s, "notes:base:gallery")).Style(style.Grow(1), style.MinHeight(0))
}

func (st *notesViewState) cycleBaseSort(s *shell.Shell, columns []protocol.BaseColumn) {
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

func (st *notesViewState) cycleBaseGroupBy(s *shell.Shell, columns []protocol.BaseColumn) {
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

func (st *notesViewState) shiftBaseRowDateRPC(s *shell.Shell, noteID, rowID, dateColID string, deltaDays int) string {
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

func renderBaseCalendarView(p components.Palette, s *shell.Shell, st *notesViewState, noteID string, columns []protocol.BaseColumn, rows []protocol.BaseRow, isAcceptance bool) {
	dateCol := firstColumnOfKind(columns, protocol.BaseColumnKindDate)
	titleCol := firstTitleColumn(columns)

	byDate := make(map[string][]protocol.BaseRow)
	var dates []string
	for _, r := range rows {
		d := "未排期"
		if dateCol != nil {
			if txt := strings.TrimSpace(note.CellAsText(r.Cells[dateCol.ID])); txt != "" {
				d = txt
			}
		}
		if _, exists := byDate[d]; !exists {
			dates = append(dates, d)
		}
		byDate[d] = append(byDate[d], r)
	}
	sort.Strings(dates)

	components.ScrollContainer(p, func() {
		myui.Row().Label("base-calendar-view").Style(style.Gap(12), style.Wrap(true)).Children(func() {
			for _, d := range dates {
				items := byDate[d]
				myui.Column().
					Label("base-calendar-day-"+d).
					Style(
						style.Width(246),
						style.Padding(12),
						style.Gap(8),
						style.Background(p.Side),
						style.Radius(components.DefaultRadii.XL),
					).
					Children(func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Text(d).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							components.PillBadge(formatCount(len(items)), p)
						})
						for _, row := range items {
							curRow := row
							title := curRow.ID
							if titleCol != nil {
								if t := note.CellAsText(curRow.Cells[titleCol.ID]); t != "" {
									title = t
								}
							}
							myui.Column().
								Style(
									style.Padding(9),
									style.Gap(6),
									style.Background(p.Page),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.Radius(components.DefaultRadii.LG),
									style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
								).
								Children(func() {
									myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
										components.StatusDot(6, p.Accent)
										myui.Text(title).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.TextColor(p.Ink),
										)
									})
									if !isAcceptance && dateCol != nil {
										dcID := dateCol.ID
										myui.Row().Style(style.Gap(4), style.Justify(style.End)).Children(func() {
											components.ActionButton("-1天", components.ButtonGhost, p).
												Label("base-shift-prev-" + curRow.ID).
												OnClick(func() { st.shiftBaseRowDateRPC(s, noteID, curRow.ID, dcID, -1) })
											components.ActionButton("+1天", components.ButtonGhost, p).
												Label("base-shift-next-" + curRow.ID).
												OnClick(func() { st.shiftBaseRowDateRPC(s, noteID, curRow.ID, dcID, 1) })
										})
									}
								})
						}
					})
			}
		})
	}).TrackScroll(viewScrollState(s, "notes:base:calendar")).Style(style.Grow(1), style.MinHeight(0))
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

func baseSelectTone(label string) components.TagTone {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "done", "passed", "pass", "ready", "已完成":
		return components.TagToneOk
	case "doing", "in progress", "pending", "review", "进行中":
		return components.TagToneWait
	case "failed", "blocked", "rejected":
		return components.TagToneBad
	default:
		return components.TagToneInfo
	}
}
