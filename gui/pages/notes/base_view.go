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
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

var baseListRowStyle = style.Of(
	style.Radius(6),
	style.Width(style.Percent(100)),
)

type baseViewSnapshot struct {
	viewKind     protocol.BaseViewKind
	columns      []protocol.BaseColumn
	rows         []protocol.BaseRow
	editRowID    string
	editColID    string
	sortColID    string
	sortDesc     bool
	groupByCol   string
	rowPickerRow string
	rowPickerCol string
	isAcceptance bool
	accProg      protocol.AcceptanceProgress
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
	rowPickerRow, rowPickerCol := st.BaseRowPickerTargetRowID, st.BaseRowPickerTargetColID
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
		viewKind:     viewKind,
		editRowID:    editRowID,
		editColID:    editColID,
		sortColID:    sortColID,
		sortDesc:     sortDesc,
		groupByCol:   groupByCol,
		rowPickerRow: rowPickerRow,
		rowPickerCol: rowPickerCol,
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
								addColBtn := design.ActionButtonWithIcon("add", locales.NotesCol(), design.ButtonSecondary, p).
									Label("base-add-col-toggle").
									OnClick(func() {
										st.baseAddColSig.Set(!st.baseAddColSig.Peek())
									})
								addColPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
								design.Popover(addColBtn, st.baseAddColSig, design.PopoverOptions{Width: 320, Placement: &addColPlace}, func() {
									renderBaseAddColPopoverBody(p, s, st, noteID)
								}, p)
							}
							design.Tag(fmt.Sprintf("%d %s", len(b.rows), locales.NotesRows()), design.TagToneNeutral, p)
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
											design.Text(locales.NotesAcceptanceLocked(), design.RoleCaption, p, style.TextColor(p.WarnInk))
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

			// Column sort / filter / group / relation-picker control strip
			myui.Row().
				Label("base-filter-sort-bar").
				Style(style.Gap(8), style.Wrap(true), style.Align(style.Center), style.NoShrink(true)).
				Children(func() {
					fIn := design.BareInput(st.BaseFilterQuery, p)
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
								rowPickerBtn := design.ActionButton(locales.NotesRowPicker(), design.ButtonSecondary, p).
									Label("base-row-picker-open").
									OnClick(func() {
										next := !st.rowPickerSig.Peek()
										st.mu.Lock()
										if st.BaseRowPickerTargetRowID == "" {
											st.BaseRowPickerTargetRowID = b.rows[0].ID
										}
										if st.BaseRowPickerTargetColID == "" && len(b.columns) > 0 {
											st.BaseRowPickerTargetColID = b.columns[0].ID
										}
										st.mu.Unlock()
										st.rowPickerSig.Set(next)
									})
								rowPickerPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
								design.Popover(rowPickerBtn, st.rowPickerSig, design.PopoverOptions{Width: 320, Placement: &rowPickerPlace}, func() {
									curSnap := st.computeBaseViewSnapshot(noteID, false)
									myui.Column().
										Label("base-row-picker-panel").
										Style(style.Width(style.Percent(100)), style.Padding(4), style.Gap(8)).
										Children(func() {
											myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
												design.Text(locales.NotesRelationAgentPillPicker(), design.RoleMuted, p, style.TextColor(p.Ink))
												design.ActionButton(locales.CommonClose(), design.ButtonGhost, p).
													Label("base-row-picker-close").
													OnClick(func() {
														st.rowPickerSig.Set(false)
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
															st.updateBaseCellRPC(s, noteID, curSnap.rowPickerRow, curSnap.rowPickerCol, protocol.BaseColumnKindText, cur.val)
															st.rowPickerSig.Set(false)
															st.bump(s)
														})
												}
											})
										})
								}, p)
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
	// Keep one horizontal viewport across edits and selection changes.
	myui.Row().Label("base-table-view").
		TrackScroll(s.ScrollState("notes:base:columns:"+noteID)).
		Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch), style.Overflow(style.ScrollX),
			style.Radius(design.DefaultRadii.LG), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() { renderBaseTableGrid(p, s, st, noteID, selected) })
}

// The header and virtualized rows must use identical column widths and gaps.
func renderBaseTableGrid(p design.Palette, s *shell.Shell, st *Page, noteID string, selected *myui.Signal[string]) {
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

		const padding, gap = 14, 12
		gridWidth := float32(2*padding + max(0, len(columns)-1)*gap)
		cells := make([][]style.Attr, len(columns))
		for i, col := range columns {
			width := float32(115)
			configured := col.Width != nil && *col.Width > 0
			if configured {
				width = float32(*col.Width)
			}
			if i == 0 {
				width = max(width, 220)
			}
			gridWidth += width
			cells[i] = []style.Attr{style.Width(width), style.NoShrink(true), style.Align(style.Center), style.Overflow(style.Clip)}
			if i == 0 && !configured {
				cells[i] = append(cells[i], style.Grow(1))
			}
		}
		myui.Column().Style(style.Grow(1), style.Width(gridWidth), style.NoShrink(true), style.MinHeight(0)).
			Children(func() {
				// Warm #F6F4EE table header
				myui.Row().
					Style(
						style.Height(36),
						style.PaddingX(padding),
						style.Gap(gap),
						style.Align(style.Center),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).
					Children(func() {
						for i, col := range columns {
							myui.Row().Label("base-header-" + col.ID).Style(cells[i]...).Children(func() {
								design.Text(col.Name, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
							})
						}
					})

				// Give the virtual list a bounded viewport. A second vertical scroller
				// would measure it at full content height and mount every record.
				virtual := len(rows) > 24
				body := myui.Column().Style(style.Grow(1), style.MinHeight(0))
				if !virtual {
					body.TrackScroll(s.ScrollState("notes:base:table:" + noteID)).Style(style.Overflow(style.Scroll))
				}
				body.Children(func() {
					if len(rows) == 0 {
						myui.Box().Style(style.Padding(24), style.Align(style.Center)).Children(func() {
							design.Text(locales.NotesNoBaseRows(), design.RoleMuted, p, style.TextColor(p.Faint))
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
								style.PaddingX(padding),
								style.Gap(gap),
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
									isEditing := editRowID == cur.ID && editColID == colCur.ID

									myui.Row().Style(cells[i]...).Children(func() {
										if isEditing && colCur.Kind != protocol.BaseColumnKindFormula {
											inp := design.BareInput(st.BaseEditDraft, p)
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
											design.Text(txt, design.RoleCode, p, style.TextColor(p.Accent), style.SingleLine(true))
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
													design.Text(txt, design.RoleCode, p, style.TextColor(p.Muted), style.SingleLine(true))
												default:
													weight := 400
													if i == 0 {
														weight = 500
													}
													design.Text(txt, design.RoleMuted, p, style.TextColor(p.Ink), style.FontWeight(weight), style.SingleLine(true))
												}
											})
									})
								}
							})
					}
					if virtual {
						baseList := myui.List(
							rows,
							func(r protocol.BaseRow) string { return r.ID },
							func(r protocol.BaseRow, _ myui.ListRow) {
								renderBaseRow(r)
							},
						).RowHeight(40).RowStyle(baseListRowStyle).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0))
						baseList.Element.TrackScroll(s.ScrollState("notes:base:list:" + noteID))
					} else {
						for _, row := range rows {
							renderBaseRow(row)
						}
					}
				})
			})
	})
}

func renderBaseAddColPopoverBody(p design.Palette, s *shell.Shell, st *Page, noteID string) {
	myui.Column().
		Label("base-add-col-bar").
		Style(style.Width(style.Percent(100)), style.Padding(4), style.Gap(8)).
		Children(func() {
			inp := design.BareInput(st.BaseNewColName, p)
			inp.Placeholder(locales.NotesColumnName())
			inp.Style(style.Width(style.Percent(100)), style.Height(28), style.PaddingX(8), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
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
				myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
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
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
				design.ActionButton(locales.NotesAddColumn(), design.ButtonPrimary, p).Label("base-add-col-confirm").OnClick(func() {
					st.mu.Lock()
					kind := st.BaseNewColKind
					st.mu.Unlock()
					st.addBaseColumnRPC(s, noteID, st.BaseNewColName.Peek(), kind)
				})
			})
		})
}
