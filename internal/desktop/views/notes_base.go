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

	// General Delivery Tracker Base with formula column & dates for all 4 views.
	scoreFormula := `IF({status} == "Done", {points} * 2, {points})`
	statusOpts := []protocol.BaseSelectOption{
		{Value: "Todo", Label: strPtr("Todo"), Color: strPtr("slate")},
		{Value: "Doing", Label: strPtr("Doing"), Color: strPtr("amber")},
		{Value: "Done", Label: strPtr("Done"), Color: strPtr("green")},
	}
	trackerDoc := note.BaseDocument{
		Version: note.BaseSchemaVersion,
		Sheets: []protocol.BaseSheet{
			{
				ID:   "main",
				Name: "Delivery Tracker",
				Columns: []protocol.BaseColumn{
					{ID: "title", Name: "Task", Kind: protocol.BaseColumnKindText},
					{
						ID:      "status",
						Name:    "Status",
						Kind:    protocol.BaseColumnKindSelect,
						Options: &statusOpts,
					},
					{ID: "points", Name: "Points", Kind: protocol.BaseColumnKindNumber},
					{ID: "weighted", Name: "Weighted", Kind: protocol.BaseColumnKindFormula, Formula: &scoreFormula},
					{ID: "due", Name: "Due Date", Kind: protocol.BaseColumnKindDate},
				},
				Rows: []protocol.BaseRow{
					{
						ID: "r1",
						Cells: map[string]protocol.BaseCellValue{
							"title":  baseCellText("FugueMax CRDT core"),
							"status": baseCellText("Done"),
							"points": baseCellNumber(8),
							"due":    baseCellText("2026-12-08"),
						},
					},
					{
						ID: "r2",
						Cells: map[string]protocol.BaseCellValue{
							"title":  baseCellText("Base 4-view projection"),
							"status": baseCellText("Doing"),
							"points": baseCellNumber(5),
							"due":    baseCellText("2026-12-09"),
						},
					},
					{
						ID: "r3",
						Cells: map[string]protocol.BaseCellValue{
							"title":  baseCellText("Whiteboard guidance HUD"),
							"status": baseCellText("Todo"),
							"points": baseCellNumber(3),
							"due":    baseCellText("2026-12-10"),
						},
					},
					{
						ID: "r4",
						Cells: map[string]protocol.BaseCellValue{
							"title":  baseCellText("Media library 11-state badges"),
							"status": baseCellText("Done"),
							"points": baseCellNumber(5),
							"due":    baseCellText("2026-12-08"),
						},
					},
				},
				Views: []protocol.BaseViewConfig{
					{ID: "v-table", Name: "Table", Kind: protocol.BaseViewKindTable},
					{ID: "v-board", Name: "Board", Kind: protocol.BaseViewKindBoard, GroupBy: strPtr("status")},
					{ID: "v-gallery", Name: "Gallery", Kind: protocol.BaseViewKindGallery},
					{ID: "v-timeline", Name: "Calendar", Kind: protocol.BaseViewKindTimeline, GroupBy: strPtr("due")},
				},
			},
		},
	}
	docs["note-tracker"] = &trackerDoc

	// Acceptance Base demonstrating IsAcceptanceTable lock badge & progress summary.
	accDoc := note.AcceptanceBaseDocument(
		protocol.AcceptancePresetGeneral,
		[]string{
			"Zero CGo across darwin/windows/linux",
			"CRDT SEC fuzz passes under -race",
			"All 4 Base views project live formulas",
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

func strPtr(s string) *string { return &s }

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
// backed by internal/note schema projection, formula evaluation, and acceptance lock detection.
func renderNotesBaseView(p components.Palette, s *shell.Shell, st *notesViewState, noteID string) {
	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	viewKind := st.BaseViewKind
	selectedSig := st.BaseSelectedID
	st.mu.Unlock()

	if doc == nil || len(doc.Sheets) == 0 {
		myui.Text("Base document has no sheets").Style(style.TextColor(p.Muted))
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
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Gap(10)).
		Children(func() {
			// Toolbar: 4-view switcher + Acceptance lock badge
			myui.Row().
				Label("base-view-toolbar").
				Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).
				Children(func() {
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						viewBtns := []struct {
							kind  protocol.BaseViewKind
							label string
						}{
							{protocol.BaseViewKindTable, "Table"},
							{protocol.BaseViewKindBoard, "Board"},
							{protocol.BaseViewKindGallery, "Gallery"},
							{protocol.BaseViewKindTimeline, "Calendar"},
						}
						for _, vb := range viewBtns {
							cur := vb
							variant := components.ButtonSecondary
							if viewKind == cur.kind {
								variant = components.ButtonPrimary
							}
							components.ActionButton(cur.label, variant, p).
								Label("base-view-btn-" + string(cur.kind)).
								OnClick(func() {
									st.mu.Lock()
									st.BaseViewKind = cur.kind
									st.mu.Unlock()
									st.bump(s)
								})
						}
					})

					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						components.PillBadge(fmt.Sprintf("%d rows", len(evaluatedRows)), p)
						if isAcceptance {
							myui.Row().Label("base-acceptance-lock-badge").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								components.Tag("Acceptance Locked", components.TagToneWait, p)
								components.Tag(
									fmt.Sprintf("Passed %d/%d", accProg.Passed, accProg.Total),
									components.TagToneOk,
									p,
								)
							})
						}
					})
				})

			// Active Base view rendering
			switch viewKind {
			case protocol.BaseViewKindBoard:
				renderBaseBoardView(p, columns, evaluatedRows)
			case protocol.BaseViewKindGallery:
				renderBaseGalleryView(p, columns, evaluatedRows)
			case protocol.BaseViewKindTimeline:
				renderBaseCalendarView(p, columns, evaluatedRows)
			default:
				renderBaseTableView(p, columns, evaluatedRows, selectedSig)
			}
		})
}

func renderBaseTableView(
	p components.Palette,
	columns []protocol.BaseColumn,
	rows []protocol.BaseRow,
	selected *myui.Signal[string],
) {
	tableCols := make([]myui.TableColumn, len(columns))
	for i, c := range columns {
		w := float32(140)
		if i == 0 {
			w = 220
		}
		tableCols[i] = myui.TableColumn{
			Title: c.Name,
			Width: w,
		}
	}

	myui.Column().Label("base-table-view").Style(style.Grow(1)).Children(func() {
		widgets.DataTable(p, widgets.DataTableOptions[protocol.BaseRow, string]{
			Items:     rows,
			Key:       func(r protocol.BaseRow) string { return r.ID },
			Columns:   tableCols,
			Selected:  selected,
			EmptyText: "No base rows",
			RenderCell: func(row protocol.BaseRow, col int) {
				if col < 0 || col >= len(columns) {
					return
				}
				c := columns[col]
				val := row.Cells[c.ID]
				txt := note.CellAsText(val)
				if c.Kind == protocol.BaseColumnKindSelect && txt != "" {
					components.Tag(txt, baseSelectTone(txt), p)
					return
				}
				if c.Kind == protocol.BaseColumnKindFormula {
					myui.Text(txt).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(12),
						style.FontWeight(600),
						style.TextColor(p.Accent),
					)
					return
				}
				myui.Text(txt).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Ink),
				)
			},
		})
	})
}

func renderBaseBoardView(p components.Palette, columns []protocol.BaseColumn, rows []protocol.BaseRow) {
	groupCol := firstColumnOfKind(columns, protocol.BaseColumnKindSelect)
	titleCol := firstTitleColumn(columns)

	order := []string{}
	grouped := make(map[string][]protocol.BaseRow)
	if groupCol != nil && groupCol.Options != nil {
		for _, opt := range *groupCol.Options {
			label := opt.Value
			if opt.Label != nil && *opt.Label != "" {
				label = *opt.Label
			}
			if _, seen := grouped[label]; !seen {
				order = append(order, label)
				grouped[label] = nil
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

	myui.Row().Label("base-board-view").Style(style.Grow(1), style.Gap(10)).Children(func() {
		for _, bucket := range order {
			items := grouped[bucket]
			myui.Column().
				Label("base-board-col-"+strings.ToLower(bucket)).
				Style(
					style.Width(210),
					style.Padding(10),
					style.Gap(8),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Radius(components.DefaultRadii.MD),
				).
				Children(func() {
					myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
						components.Tag(bucket, baseSelectTone(bucket), p)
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
								style.Padding(8),
								style.Gap(4),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Radius(components.DefaultRadii.SM),
							).
							Children(func() {
								myui.Text(title).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(600),
									style.TextColor(p.Ink),
								)
								for _, c := range columns {
									if c.Kind == protocol.BaseColumnKindFormula || c.Kind == protocol.BaseColumnKindDate {
										if txt := note.CellAsText(row.Cells[c.ID]); txt != "" {
											myui.Text(c.Name+": "+txt).Style(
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

func renderBaseGalleryView(p components.Palette, columns []protocol.BaseColumn, rows []protocol.BaseRow) {
	titleCol := firstTitleColumn(columns)
	components.ScrollContainer(p, func() {
		myui.Row().Label("base-gallery-view").Style(style.Gap(10), style.Wrap(true)).Children(func() {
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
						style.Width(210),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Radius(components.DefaultRadii.MD),
						style.Overflow(style.Clip),
					).
					Children(func() {
						// Cover accent strip
						myui.Box().Style(style.Height(28), style.Background(p.Selected))
						myui.Column().Style(style.Padding(10), style.Gap(6)).Children(func() {
							myui.Text(title).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(600),
								style.TextColor(p.Ink),
							)
							for _, c := range columns {
								if titleCol != nil && c.ID == titleCol.ID {
									continue
								}
								txt := note.CellAsText(row.Cells[c.ID])
								if txt == "" {
									continue
								}
								myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									myui.Text(c.Name).Style(style.FontSize(11), style.TextColor(p.Faint))
									if c.Kind == protocol.BaseColumnKindSelect {
										components.Tag(txt, baseSelectTone(txt), p)
									} else {
										myui.Text(txt).Style(style.FontSize(11), style.TextColor(p.Muted))
									}
								})
							}
						})
					})
			}
		})
	})
}

func renderBaseCalendarView(p components.Palette, columns []protocol.BaseColumn, rows []protocol.BaseRow) {
	dateCol := firstColumnOfKind(columns, protocol.BaseColumnKindDate)
	titleCol := firstTitleColumn(columns)

	byDate := make(map[string][]protocol.BaseRow)
	var dates []string
	for _, r := range rows {
		d := "Unscheduled"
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
		myui.Row().Label("base-calendar-view").Style(style.Gap(10), style.Wrap(true)).Children(func() {
			for _, d := range dates {
				items := byDate[d]
				myui.Column().
					Label("base-calendar-day-"+d).
					Style(
						style.Width(210),
						style.Padding(10),
						style.Gap(6),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Radius(components.DefaultRadii.MD),
					).
					Children(func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Text(d).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.FontWeight(600),
								style.TextColor(p.Ink),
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
									style.Padding(6),
									style.Gap(6),
									style.Align(style.Center),
									style.Background(p.Page),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.Radius(components.DefaultRadii.SM),
								).
								Children(func() {
									components.StatusDot(6, p.Accent)
									myui.Text(title).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.TextColor(p.Ink),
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

func baseSelectTone(label string) components.TagTone {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "done", "passed", "ready":
		return components.TagToneOk
	case "doing", "in progress", "pending", "review":
		return components.TagToneWait
	case "failed", "blocked", "rejected":
		return components.TagToneBad
	default:
		return components.TagToneInfo
	}
}
