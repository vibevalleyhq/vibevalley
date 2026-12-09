package notes

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// renderNotesBaseView renders the 4 Base views (Table, Board, Gallery, Calendar)
// in crisp Papertrails Warm Light / Dark styling backed by internal/note schema & formula evaluation.
func renderNotesBaseView(p components.Palette, s *shell.Shell, st *Page, noteID string) {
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
	st *Page,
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
