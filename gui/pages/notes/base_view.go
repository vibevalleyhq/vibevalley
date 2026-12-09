package notes

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type baseViewSnapshot struct {
	viewKind      protocol.BaseViewKind
	columns       []protocol.BaseColumn
	rows          []protocol.BaseRow
	editRowID     string
	editColID     string
	sortColID     string
	sortDesc      bool
	groupByCol    string
	rowPickerOpen bool
	rowPickerRow  string
	rowPickerCol  string
	isAcceptance  bool
	accProg       protocol.AcceptanceProgress
}

func (st *Page) computeBaseViewSnapshot(noteID string, track bool) baseViewSnapshot {
	if track && st.docRev != nil {
		_ = st.docRev.Get()
	}
	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	viewKind := st.BaseViewKind
	editRowID, editColID := st.BaseEditRowID, st.BaseEditColID
	sortColID, sortDesc, groupByCol := st.BaseSortColID, st.BaseSortDesc, st.BaseGroupByCol
	rowPickerOpen, rowPickerRow, rowPickerCol := st.BaseRowPickerOpen, st.BaseRowPickerTargetRowID, st.BaseRowPickerTargetColID
	st.mu.Unlock()

	filterQ := ""
	if st.BaseFilterQuery != nil {
		if track {
			filterQ = strings.ToLower(strings.TrimSpace(st.BaseFilterQuery.Get()))
		} else {
			filterQ = strings.ToLower(strings.TrimSpace(st.BaseFilterQuery.Peek()))
		}
	}

	out := baseViewSnapshot{
		viewKind:      viewKind,
		editRowID:     editRowID,
		editColID:     editColID,
		sortColID:     sortColID,
		sortDesc:      sortDesc,
		groupByCol:    groupByCol,
		rowPickerOpen: rowPickerOpen,
		rowPickerRow:  rowPickerRow,
		rowPickerCol:  rowPickerCol,
	}
	if doc == nil || len(doc.Sheets) == 0 {
		return out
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

	out.columns = columns
	out.rows = evaluatedRows
	out.isAcceptance = note.IsAcceptanceTable(doc)
	if out.isAcceptance {
		out.accProg = note.AcceptanceProgress(doc)
	}
	return out
}

// renderNotesBaseView renders the 4 Base views (Table, Board, Gallery, Calendar)
// in crisp Papertrails Warm Light / Dark styling backed by internal/note schema & formula evaluation.
func renderNotesBaseView(p design.Palette, s *shell.Shell, st *Page, noteID string) {
	st.mu.Lock()
	doc, viewKind, selectedSig := st.activeBaseDocLocked(noteID), st.BaseViewKind, st.BaseSelectedID
	st.mu.Unlock()

	if doc == nil || len(doc.Sheets) == 0 {
		myui.Text(locales.NotesBaseDocumentHasNo()).Style(style.TextColor(p.Muted))
		return
	}

	myui.Column().
		Label("notes-base-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Gap(12)).
		Children(func() {
			// Clean Papertrails 4-view segmented bar + add-row/add-col + row count + Acceptance lock badge
			myui.Dynamic(func() {
				b := st.computeBaseViewSnapshot(noteID, true)
				myui.Row().
					Label("base-view-toolbar").
					Style(style.Gap(10), style.Align(style.Center), style.Justify(style.SpaceBetween)).
					Children(func() {
						design.SegmentedControl([]design.SegmentedOption{
							{ID: string(protocol.BaseViewKindTable), TestLabel: "base-view-btn-table", Label: locales.NotesTable()},
							{ID: string(protocol.BaseViewKindBoard), TestLabel: "base-view-btn-board", Label: locales.CommonBoard()},
							{ID: string(protocol.BaseViewKindGallery), TestLabel: "base-view-btn-gallery", Label: locales.NotesGallery()},
							{ID: string(protocol.BaseViewKindTimeline), TestLabel: "base-view-btn-timeline", Label: locales.CommonCalendar()},
						}, string(b.viewKind), func(id string) {
							st.mu.Lock()
							st.BaseViewKind = protocol.BaseViewKind(id)
							st.mu.Unlock()
							st.bump(s)
						}, p)

						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							if !b.isAcceptance {
								design.ActionButtonWithIcon("add", locales.NotesRow(), design.ButtonPrimary, p).Label("base-add-row").OnClick(func() {
									st.addBaseRowRPC(s, noteID)
								})
								design.ActionButtonWithIcon("add", locales.NotesCol(), design.ButtonSecondary, p).
									Label("base-add-col-toggle").
									OnClick(func() {
										st.mu.Lock()
										st.BaseAddColOpen = !st.BaseAddColOpen
										st.mu.Unlock()
										st.bump(s)
									})
							}
							design.PillBadge(fmt.Sprintf("%d %s", len(b.rows), locales.NotesRows()), p)
							if b.isAcceptance {
								myui.Row().Label("base-acceptance-lock-badge").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									myui.Row().
										Style(
											style.PaddingX(8),
											style.PaddingY(3),
											style.Gap(4),
											style.Align(style.Center),
											style.Radius(design.DefaultRadii.MD),
											style.Background(p.WarnSoft),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
										).
										Children(func() {
											design.Icon("lock", 11, p.WarnInk)
											myui.Text(locales.NotesAcceptanceLocked()).Style(
												style.Font(design.DefaultTypography.Sans),
												style.FontSize(11),
												style.FontWeight(500),
												style.TextColor(p.WarnInk),
											)
										})
									design.Tag(
										fmt.Sprintf("%s %d/%d", locales.NotesPassed(), b.accProg.Passed, b.accProg.Total),
										design.TagToneOk,
										p,
									)
								})
							}
						})
					})
			})

			myui.Show(func() bool {
				if st.docRev != nil {
					_ = st.docRev.Get()
				}
				st.mu.Lock()
				curDoc := st.activeBaseDocLocked(noteID)
				open := st.BaseAddColOpen && curDoc != nil && !note.IsAcceptanceTable(curDoc)
				st.mu.Unlock()
				return open
			}, func() {
				myui.Row().
					Label("base-add-col-bar").
					Style(
						style.Padding(8, 12, 8, 12),
						style.Gap(8),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.LG),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).
					Children(func() {
						inp := myui.TextInput(st.BaseNewColName)
						inp.Placeholder(locales.NotesColumnName())
						inp.Style(style.Width(180), style.Height(28), style.PaddingX(8), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
						inp.Label("base-new-col-name")
						myui.Dynamic(func() {
							if st.docRev != nil {
								_ = st.docRev.Get()
							}
							st.mu.Lock()
							newColKind := st.BaseNewColKind
							st.mu.Unlock()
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
							myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
								for _, k := range kinds {
									cur := k
									btnKind := design.ButtonSecondary
									if newColKind == cur.kind {
										btnKind = design.ButtonPrimary
									}
									design.ActionButton(cur.text, btnKind, p).
										Label("base-col-kind-" + cur.id).
										OnClick(func() {
											st.mu.Lock()
											st.BaseNewColKind = cur.kind
											st.mu.Unlock()
											st.bump(s)
										})
								}
							})
						})
						design.ActionButton(locales.NotesAddColumn(), design.ButtonPrimary, p).Label("base-add-col-confirm").OnClick(func() {
							st.mu.Lock()
							kind := st.BaseNewColKind
							st.mu.Unlock()
							st.addBaseColumnRPC(s, noteID, st.BaseNewColName.Peek(), kind)
						})
					})
			})

			// Column sort / filter / group / relation-picker control strip
			myui.Row().
				Label("base-filter-sort-bar").
				Style(style.Gap(8), style.Wrap(true), style.Align(style.Center), style.NoShrink(true)).
				Children(func() {
					fIn := myui.TextInput(st.BaseFilterQuery)
					fIn.Placeholder(locales.NotesFilterRows())
					fIn.Style(style.Width(170), style.Height(26), style.PaddingX(8), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
					fIn.Label("base-filter-input")

					myui.Dynamic(func() {
						b := st.computeBaseViewSnapshot(noteID, true)
						myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
							sortIcon := "filter"
							sortLbl := locales.NotesSortDefault()
							if b.sortColID != "" {
								sortIcon = "moveUp"
								if b.sortDesc {
									sortIcon = "moveDown"
								}
								sortLbl = fmt.Sprintf("%s %s", locales.NotesSort(), b.sortColID)
							}
							design.ActionButtonWithIcon(sortIcon, sortLbl, design.ButtonSecondary, p).
								Label("base-sort-cycle").
								OnClick(func() {
									st.cycleBaseSort(s, b.columns)
								})

							grpLbl := locales.NotesGroupStatus()
							if b.groupByCol != "" {
								grpLbl = locales.NotesGroup() + b.groupByCol
							}
							design.ActionButton(grpLbl, design.ButtonSecondary, p).
								Label("base-group-cycle").
								OnClick(func() {
									st.cycleBaseGroupBy(s, b.columns)
								})

							if !b.isAcceptance && len(b.rows) > 0 {
								design.ActionButton(locales.NotesRowPicker(), design.ButtonSecondary, p).
									Label("base-row-picker-open").
									OnClick(func() {
										st.mu.Lock()
										st.BaseRowPickerOpen = !st.BaseRowPickerOpen
										if st.BaseRowPickerTargetRowID == "" {
											st.BaseRowPickerTargetRowID = b.rows[0].ID
										}
										if st.BaseRowPickerTargetColID == "" && len(b.columns) > 0 {
											st.BaseRowPickerTargetColID = b.columns[0].ID
										}
										st.mu.Unlock()
										st.bump(s)
									})
							}
						})
					})
				})

			// BaseRowPicker relation/person/multi-select picker overlay
			myui.Dynamic(func() {
				b := st.computeBaseViewSnapshot(noteID, true)
				if !b.rowPickerOpen || b.isAcceptance {
					return
				}
				myui.Column().
					Label("base-row-picker-panel").
					Style(
						style.Padding(10),
						style.Gap(8),
						style.Radius(design.DefaultRadii.LG),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Accent),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Text(locales.NotesRelationAgentPillPicker()).Style(
								style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
							design.ActionButton(locales.CommonClose(), design.ButtonGhost, p).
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
								design.ActionButton(cur.val, design.ButtonSecondary, p).
									Label("base-pick-" + cur.id).
									OnClick(func() {
										st.updateBaseCellRPC(s, noteID, b.rowPickerRow, b.rowPickerCol, protocol.BaseColumnKindText, cur.val)
										st.mu.Lock()
										st.BaseRowPickerOpen = false
										st.mu.Unlock()
										st.bump(s)
									})
							}
						})
					})
			})

			switch viewKind {
			case protocol.BaseViewKindBoard, protocol.BaseViewKindGallery, protocol.BaseViewKindTimeline:
				myui.Dynamic(func() {
					b := st.computeBaseViewSnapshot(noteID, true)
					switch viewKind {
					case protocol.BaseViewKindBoard:
						renderBaseBoardView(p, s, st, noteID, b.columns, b.rows)
					case protocol.BaseViewKindGallery:
						renderBaseGalleryView(p, s, b.columns, b.rows)
					case protocol.BaseViewKindTimeline:
						renderBaseCalendarView(p, s, st, noteID, b.columns, b.rows, b.isAcceptance)
					}
				})
			default:
				renderBaseTableView(p, s, st, noteID, selectedSig)
			}
		})
}

func renderBaseTableView(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	noteID string,
	selected *myui.Signal[string],
) {
	myui.DynamicOn(func() string {
		var docRev uint64
		if st.docRev != nil {
			docRev = st.docRev.Get()
		}
		filterQ := ""
		if st.BaseFilterQuery != nil {
			filterQ = st.BaseFilterQuery.Get()
		}
		selID := ""
		if selected != nil {
			selID = selected.Get()
		}
		st.mu.Lock()
		editRowID, editColID := st.BaseEditRowID, st.BaseEditColID
		st.mu.Unlock()
		return fmt.Sprintf("%d|%s|%s|%s|%s", docRev, filterQ, selID, editRowID, editColID)
	}, func(_ string) {
		b := st.computeBaseViewSnapshot(noteID, false)
		columns := b.columns
		rows := b.rows
		editRowID, editColID := b.editRowID, b.editColID
		isAcceptance := b.isAcceptance
		selID := ""
		if selected != nil {
			selID = selected.Peek()
		}

		myui.Column().
			Label("base-table-view").
			Style(
				style.Grow(1),
				style.Radius(design.DefaultRadii.LG),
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
									style.Font(design.DefaultTypography.Sans),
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
								style.Font(design.DefaultTypography.Sans),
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
												style.Radius(design.DefaultRadii.MD),
												style.Background(p.Page),
												style.BorderWidth(1),
												style.BorderColor(p.Accent),
												style.FontSize(12),
												style.TextColor(p.Ink),
											)
											inp.Label("base-cell-input")
											design.ActionButtonWithIcon("check", "", design.ButtonPrimary, p).
												Label("base-cell-save").
												OnClick(func() {
													st.updateBaseCellRPC(s, noteID, cur.ID, colCur.ID, colCur.Kind, st.BaseEditDraft.Get())
												})
											return
										}

										if colCur.Kind == protocol.BaseColumnKindFormula {
											myui.Text(txt).Style(
												style.Font(design.DefaultTypography.Mono),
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
													design.Tag(baseStatusDisplay(txt), baseSelectTone(txt), p)
												case colCur.Kind == protocol.BaseColumnKindDate:
													myui.Text(txt).Style(
														style.Font(design.DefaultTypography.Mono),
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
														style.Font(design.DefaultTypography.Sans),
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
