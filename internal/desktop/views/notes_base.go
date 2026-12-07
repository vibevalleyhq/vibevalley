package views

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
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

// renderNotesBaseView renders the 4 Base views (Table, Board, Gallery, Calendar)
// in crisp Papertrails Warm Light / Dark styling backed by internal/note schema & formula evaluation.
func renderNotesBaseView(p components.Palette, s *shell.Shell, st *notesViewState, noteID string) {
	c := nfColors(p)

	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	viewKind := st.BaseViewKind
	selectedSig := st.BaseSelectedID
	st.mu.Unlock()

	if doc == nil || len(doc.Sheets) == 0 {
		myui.Text(nfTr(s, "当前 Base 暂无数据表", "Base document has no sheets")).Style(style.TextColor(c.muted))
		return
	}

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

	isAcceptance := note.IsAcceptanceTable(doc)
	var accProg protocol.AcceptanceProgress
	if isAcceptance {
		accProg = note.AcceptanceProgress(doc)
	}

	myui.Column().
		Label("notes-base-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Gap(12)).
		Children(func() {
			// Clean Papertrails 4-view segmented bar + row count + Acceptance lock badge
			myui.Row().
				Label("base-view-toolbar").
				Style(style.Gap(10), style.Align(style.Center), style.Justify(style.SpaceBetween)).
				Children(func() {
					nfSegmentedControl(c, string(viewKind), []nfSegOption{
						{ID: string(protocol.BaseViewKindTable), Label: "base-view-btn-table", Text: nfTr(s, "表格", "Table")},
						{ID: string(protocol.BaseViewKindBoard), Label: "base-view-btn-board", Text: nfTr(s, "看板", "Board")},
						{ID: string(protocol.BaseViewKindGallery), Label: "base-view-btn-gallery", Text: nfTr(s, "画廊", "Gallery")},
						{ID: string(protocol.BaseViewKindTimeline), Label: "base-view-btn-timeline", Text: nfTr(s, "日历", "Calendar")},
					}, func(id string) {
						st.mu.Lock()
						st.BaseViewKind = protocol.BaseViewKind(id)
						st.mu.Unlock()
						st.bump(s)
					})

					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						components.PillBadge(fmt.Sprintf("%d %s", len(evaluatedRows), nfTr(s, "条记录", "rows")), p)
						if isAcceptance {
							myui.Row().Label("base-acceptance-lock-badge").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								myui.Row().
									Style(
										style.PaddingX(8),
										style.PaddingY(3),
										style.Gap(4),
										style.Align(style.Center),
										style.Radius(5),
										style.Background(c.sugBg),
										style.BorderWidth(1),
										style.BorderColor(c.sugBorder),
									).
									Children(func() {
										components.Icon("lock", 11, c.sugInk)
										myui.Text(nfTr(s, "验收表已锁定", "Acceptance Locked")).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(11),
											style.FontWeight(500),
											style.TextColor(c.sugInk),
										)
									})
								components.Tag(
									fmt.Sprintf("%s %d/%d", nfTr(s, "通过", "Passed"), accProg.Passed, accProg.Total),
									components.TagToneOk,
									p,
								)
							})
						}
					})
				})

			switch viewKind {
			case protocol.BaseViewKindBoard:
				renderBaseBoardView(p, c, columns, evaluatedRows)
			case protocol.BaseViewKindGallery:
				renderBaseGalleryView(p, c, columns, evaluatedRows)
			case protocol.BaseViewKindTimeline:
				renderBaseCalendarView(p, c, columns, evaluatedRows)
			default:
				renderBaseTableView(p, c, s, columns, evaluatedRows, selectedSig)
			}
		})
}

func renderBaseTableView(
	p components.Palette,
	c nfPalette,
	s *shell.Shell,
	columns []protocol.BaseColumn,
	rows []protocol.BaseRow,
	selected *myui.Signal[string],
) {
	selID := ""
	if selected != nil {
		selID = selected.Get()
	}

	myui.Column().
		Label("base-table-view").
		Style(
			style.Grow(1),
			style.Radius(10),
			style.Background(c.canvasBg),
			style.BorderWidth(1),
			style.BorderColor(c.border),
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
					style.Background(c.chipBg),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(c.border),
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
								style.FontSize(11.5),
								style.FontWeight(600),
								style.TextColor(c.muted),
								style.NoWrap(true),
							)
						})
					}
				})

			// Clean white table rows with hairline dividers
			myui.Column().Style(style.Grow(1), style.Overflow(style.Scroll)).Children(func() {
				if len(rows) == 0 {
					myui.Box().Style(style.Padding(24), style.Align(style.Center)).Children(func() {
						myui.Text(nfTr(s, "暂无记录", "No base rows")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.TextColor(c.faint),
						)
					})
					return
				}
				for _, row := range rows {
					cur := row
					rowBg := c.canvasBg
					if cur.ID == selID {
						rowBg = c.activeRow
					}
					myui.Row().
						Label("base-row-"+cur.ID).
						Style(
							style.Height(40),
							style.PaddingX(14),
							style.Gap(12),
							style.Align(style.Center),
							style.Background(rowBg),
							style.BorderWidth(0, 0, 1, 0),
							style.BorderColor(c.border.Alpha(0.7)),
							style.Hover(style.Background(c.hoverRow)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							if selected != nil {
								selected.Set(cur.ID)
							}
							s.Bump()
						}).
						Children(func() {
							for i, col := range columns {
								txt := note.CellAsText(cur.Cells[col.ID])
								attrs := []style.Attr{style.Align(style.Center), style.Overflow(style.Clip)}
								if i == 0 {
									attrs = append(attrs, style.Grow(1))
								} else {
									attrs = append(attrs, style.Width(115), style.NoShrink(true))
								}
								myui.Row().Style(attrs...).Children(func() {
									switch {
									case col.Kind == protocol.BaseColumnKindSelect && txt != "":
										components.Tag(baseStatusDisplay(txt), baseSelectTone(txt), p)
									case col.Kind == protocol.BaseColumnKindFormula:
										myui.Text(txt).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(12),
											style.FontWeight(600),
											style.TextColor(c.accent),
											style.NoWrap(true),
										)
									case col.Kind == protocol.BaseColumnKindDate:
										myui.Text(txt).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(11.5),
											style.TextColor(c.muted),
											style.NoWrap(true),
										)
									default:
										weight := 400
										if i == 0 {
											weight = 500
										}
										myui.Text(txt).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12.5),
											style.FontWeight(weight),
											style.TextColor(c.ink),
											style.NoWrap(true),
										)
									}
								})
							}
						})
				}
			})
		})
}

func renderBaseBoardView(p components.Palette, c nfPalette, columns []protocol.BaseColumn, rows []protocol.BaseRow) {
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
					style.Background(c.wellBg),
					style.Radius(12),
				).
				Children(func() {
					myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
						components.Tag(baseStatusDisplay(bucket), baseSelectTone(bucket), p)
						components.PillBadge(formatCount(len(items)), p)
					})
					for _, row := range items {
						title := row.ID
						if titleCol != nil {
							if t := note.CellAsText(row.Cells[titleCol.ID]); t != "" {
								title = t
							}
						}
						myui.Column().
							Style(
								style.Padding(11),
								style.Gap(5),
								style.Background(c.canvasBg),
								style.BorderWidth(1),
								style.BorderColor(c.border),
								style.Radius(9),
								style.Shadow(c.cardShadow),
							).
							Children(func() {
								myui.Text(title).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12.5),
									style.FontWeight(500),
									style.TextColor(c.ink),
								)
								for _, col := range columns {
									if col.Kind == protocol.BaseColumnKindFormula || col.Kind == protocol.BaseColumnKindDate {
										if txt := note.CellAsText(row.Cells[col.ID]); txt != "" {
											myui.Text(col.Name+": "+txt).Style(
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11),
												style.TextColor(c.muted),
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

func renderBaseGalleryView(p components.Palette, c nfPalette, columns []protocol.BaseColumn, rows []protocol.BaseRow) {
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
						style.Background(c.canvasBg),
						style.BorderWidth(1),
						style.BorderColor(c.border),
						style.Radius(10),
						style.Shadow(c.cardShadow),
						style.Overflow(style.Clip),
					).
					Children(func() {
						myui.Box().Style(style.Height(22), style.Background(c.wellBg))
						myui.Column().Style(style.Padding(12), style.Gap(6)).Children(func() {
							myui.Text(title).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(600),
								style.TextColor(c.ink),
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
									myui.Text(col.Name).Style(style.FontSize(11), style.TextColor(c.faint))
									if col.Kind == protocol.BaseColumnKindSelect {
										components.Tag(baseStatusDisplay(txt), baseSelectTone(txt), p)
									} else {
										myui.Text(txt).Style(style.FontSize(11.5), style.TextColor(c.muted))
									}
								})
							}
						})
					})
			}
		})
	})
}

func renderBaseCalendarView(p components.Palette, c nfPalette, columns []protocol.BaseColumn, rows []protocol.BaseRow) {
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
						style.Width(226),
						style.Padding(12),
						style.Gap(8),
						style.Background(c.wellBg),
						style.Radius(12),
					).
					Children(func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Text(d).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.FontWeight(600),
								style.TextColor(c.ink),
							)
							components.PillBadge(formatCount(len(items)), p)
						})
						for _, row := range items {
							title := row.ID
							if titleCol != nil {
								if t := note.CellAsText(row.Cells[titleCol.ID]); t != "" {
									title = t
								}
							}
							myui.Row().
								Style(
									style.Padding(9),
									style.Gap(7),
									style.Align(style.Center),
									style.Background(c.canvasBg),
									style.BorderWidth(1),
									style.BorderColor(c.border),
									style.Radius(8),
									style.Shadow(c.cardShadow),
								).
								Children(func() {
									components.StatusDot(6, c.accent)
									myui.Text(title).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.TextColor(c.ink),
									)
								})
						}
					})
			}
		})
	})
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
