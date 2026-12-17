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

const baseRowHeight = 34

var baseListRowStyle = style.Of(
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
	total        int
	filtered     bool
	groupByCol   string
	isAcceptance bool
	accProg      protocol.AcceptanceProgress
}

func (st *Page) computeBaseViewSnapshot(s *shell.Shell, noteID string, track bool) baseViewSnapshot {
	if track && st.docRev != nil {
		_ = st.docRev.Get()
	}
	st.mu.Lock()
	doc := st.activeBaseDocLocked(noteID)
	viewKind := st.BaseViewKind
	editRowID, editColID := st.BaseEditRowID, st.BaseEditColID
	sortColID, sortDesc, groupByCol := st.BaseSortColID, st.BaseSortDesc, st.BaseGroupByCol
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
		viewKind:   viewKind,
		editRowID:  editRowID,
		editColID:  editColID,
		sortColID:  sortColID,
		sortDesc:   sortDesc,
		groupByCol: groupByCol,
	}
	if doc == nil || len(doc.Sheets) == 0 {
		return out
	}

	viewID := string(viewKind)
	snap, err := note.ProjectBaseViewDoc(protocol.NoteId(noteID), doc, protocol.BaseViewRequest{
		ViewId: &viewID,
	})
	sheet := doc.Sheets[0]
	evaluatedRows := snap.Rows
	if err != nil {
		evaluatedRows = make([]protocol.BaseRow, len(sheet.Rows))
		for i, row := range sheet.Rows {
			evaluatedRows[i] = note.EvaluateRowFormulas(sheet.Columns, row)
		}
	}
	columns := sheet.Columns
	if err == nil && len(snap.Columns) > 0 {
		columns = snap.Columns
	}

	out.total = len(evaluatedRows)
	out.filtered = filterQ != ""
	// Apply live Base table filter & column sort.
	if filterQ != "" {
		filtered := make([]protocol.BaseRow, 0, len(evaluatedRows))
		for _, r := range evaluatedRows {
			matched := r.ID == editRowID
			for _, col := range columns {
				raw := note.CellAsText(r.Cells[col.ID])
				display := baseDisplay(col, raw)
				if col.Kind == protocol.BaseColumnKindIssueRef {
					display = baseIssueLabel(s, raw)
				}
				if strings.Contains(strings.ToLower(display), filterQ) {
					matched = true
					break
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
			if a == "" || b == "" {
				return a != ""
			}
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
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Gap(8)).
		Children(func() {
			// Clean Papertrails 4-view segmented bar + add-row/add-col + row count + Acceptance lock badge
			myui.Dynamic(func() {
				b := st.computeBaseViewSnapshot(s, noteID, true)
				myui.Row().
					Label("base-view-toolbar").
					Style(style.Gap(8), style.Wrap(true), style.NoShrink(true), style.Align(style.Center), style.Justify(style.SpaceBetween)).
					Children(func() {
						design.SegmentedControl([]design.SegmentedOption{
							{ID: string(protocol.BaseViewKindTable), TestLabel: "base-view-btn-table", Label: locales.NotesGridView()},
							{ID: string(protocol.BaseViewKindBoard), TestLabel: "base-view-btn-board", Label: locales.CommonBoard()},
							{ID: string(protocol.BaseViewKindGallery), TestLabel: "base-view-btn-gallery", Label: locales.NotesGallery()},
							{ID: string(protocol.BaseViewKindTimeline), TestLabel: "base-view-btn-timeline", Label: locales.CommonCalendar()},
						}, string(b.viewKind), func(id string) {
							if !st.finishBaseEdit(s, noteID) {
								return
							}
							st.mu.Lock()
							st.BaseViewKind = protocol.BaseViewKind(id)
							st.mu.Unlock()
							st.bump(s)
						}, p)

						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							if !b.isAcceptance {
								design.ActionButtonWithIcon("add", locales.NotesRow(), design.ButtonPrimary, p).Label("base-add-row").OnClick(func() {
									id := st.addBaseRowRPC(s, noteID)
									if title := firstTitleColumn(b.columns); id != "" && title != nil && title.Kind == protocol.BaseColumnKindText {
										st.beginBaseEdit(s, protocol.BaseRow{ID: id}, *title)
									}
								})
								addColBtn := design.ActionButtonWithIcon("add", locales.NotesCol(), design.ButtonSecondary, p).
									Label("base-add-col-toggle").KeepFocus().
									OnClick(func() {
										if st.finishBaseEdit(s, noteID) {
											st.baseAddColSig.Set(!st.baseAddColSig.Peek())
										}
									})
								addColPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
								design.Popover(addColBtn, st.baseAddColSig, design.PopoverOptions{Width: 320, Placement: &addColPlace}, func() {
									renderBaseAddColPopoverBody(p, s, st, noteID)
								}, p)
							}
							count := fmt.Sprint(len(b.rows))
							if b.filtered {
								count += fmt.Sprintf(" / %d", b.total)
							}
							design.Text(count+" "+locales.NotesRows(), design.RoleMuted, p, style.FontFeatures("tnum"), style.SingleLine(true))
							if b.isAcceptance {
								myui.Row().Label("base-acceptance-lock-badge").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									myui.Row().
										Style(
											style.PaddingX(8),
											style.PaddingY(4),
											style.Gap(4),
											style.Align(style.Center),
											style.Radius(design.DefaultRadii.MD),
											style.Background(p.WarnSoft),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
										).
										Children(func() {
											design.Icon("lock", 12, p.WarnInk)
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
					fIn.Style(style.Width(192), style.MaxWidth(style.Percent(100)), style.Height(28), style.PaddingX(8), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(13), style.Focused(style.BorderColor(p.Focus)), style.TextColor(p.Ink))
					fIn.Label("base-filter-input")
					fIn.OnTextKey(func(k myui.TextKey) bool {
						if k.Key != myui.KeyEscape || fIn.Composing() || st.BaseFilterQuery.Peek() == "" {
							return false
						}
						st.BaseFilterQuery.Set("")
						return true
					})

					myui.Dynamic(func() {
						b := st.computeBaseViewSnapshot(s, noteID, true)
						myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
							renderBaseRules(p, s, st, b)

						})
					})
				})
			myui.Dynamic(func() {
				if msg := st.BaseError.Get(); msg != "" {
					myui.Row().Label("base-error").Style(style.Position(style.Absolute), style.Bottom(12), style.Left(12), style.Right(12), style.ZIndex(20), style.Align(style.Center), style.Padding(4, 8), style.Gap(6), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line), style.Radius(design.DefaultRadii.MD)).Children(func() {
						design.Icon("warn", 14, p.WarnInk)
						design.Ellipsis(msg, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.WarnInk)).Tooltip(msg)
						design.IconButton("close", locales.CommonClose(), false, p).Label("base-error-close").OnClick(func() { st.BaseError.Set("") })
					})
				}
			})
			switch viewKind {
			case protocol.BaseViewKindBoard, protocol.BaseViewKindGallery, protocol.BaseViewKindTimeline:
				myui.Dynamic(func() {
					b := st.computeBaseViewSnapshot(s, noteID, true)
					if len(b.rows) == 0 {
						renderBaseEmpty(p, b)
						return
					}
					switch viewKind {
					case protocol.BaseViewKindBoard:
						renderBaseBoardView(p, s, st, noteID, b.columns, b.rows)
					case protocol.BaseViewKindGallery:
						renderBaseGalleryView(p, s, st, noteID, b.columns, b.rows)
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
	viewport := myui.Row()
	size := viewport.Size()
	viewport.Label("base-table-view").
		TrackScroll(s.ScrollState("notes:base:columns:"+noteID)).
		Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch), style.Overflow(style.ScrollX),
			style.Radius(design.DefaultRadii.LG), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() { renderBaseTableGrid(p, s, st, noteID, selected, size) })
}

// The header and virtualized rows must use identical column widths and gaps.
func renderBaseTableGrid(p design.Palette, s *shell.Shell, st *Page, noteID string, selected *myui.Signal[string], size myui.Reader[myui.Size]) {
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
		b := st.computeBaseViewSnapshot(s, noteID, false)
		columns := b.columns
		rows := b.rows
		editRowID, editColID := b.editRowID, b.editColID
		isAcceptance := b.isAcceptance
		selID := ""
		if selected != nil {
			selID = selected.Peek()
		}

		const padding, gap = 12, 12
		gridWidth := float32(2*padding + max(0, len(columns)-1)*gap)
		cells := make([][]style.Attr, len(columns))
		var left, right float32
		for i, col := range columns {
			width := float32(144)
			configured := col.Width != nil && *col.Width > 0
			if configured {
				width = max(88, float32(*col.Width))
			}
			if i == 0 {
				width = max(width, 220)
			}
			if col.ID == editColID {
				left = gridWidth - float32(padding+(len(columns)-1-i)*gap)
				right = left + width
			}
			gridWidth += width
			cells[i] = []style.Attr{style.Width(width), style.NoShrink(true), style.Align(style.Center), style.Overflow(style.Clip)}
			if i == 0 {
				cells[i] = append(cells[i], style.Grow(1))
			}
		}
		myui.Column().Style(style.Grow(1), style.Width(func() style.Length { return style.Px(max(gridWidth, size.Get().Width-2)) }), style.MinWidth(gridWidth), style.NoShrink(true), style.MinHeight(0)).
			Children(func() {
				// Warm #F6F4EE table header
				myui.Row().
					Style(
						style.Height(32),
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
								design.Ellipsis(col.Name, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.FontWeight(design.FontWeightMedium))
								if col.Kind == protocol.BaseColumnKindCheckbox {
									design.Icon("ticked", 14, p.Muted).Tooltip(string(col.Kind))
								} else if baseKindMark(col.Kind) != "" {
									myui.Text(baseKindMark(col.Kind)).Tooltip(string(col.Kind)).Style(style.FontSize(11), style.TextColor(p.Muted), style.NoShrink(true))
								}
							})
						}
					})

				// Give the virtual list a bounded viewport. A second vertical scroller
				// would measure it at full content height and mount every record.
				virtual := len(rows) > 24
				st.mu.Lock()
				reveal := st.baseRevealRow
				st.baseRevealRow = ""
				st.mu.Unlock()
				if reveal != "" {
					for i, row := range rows {
						if row.ID != reveal {
							continue
						}
						key := "notes:base:table:"
						if virtual {
							key = "notes:base:list:"
						}
						v, h := s.ScrollState(key+noteID), s.ScrollState("notes:base:columns:"+noteID)
						myui.Current().Post(func() {
							st.mu.Lock()
							current := st.SelectedNoteID.Peek() == noteID && st.BaseViewKind == protocol.BaseViewKindTable && (st.BaseEditRowID == reveal || st.BaseSelectedID.Peek() == reveal)
							st.mu.Unlock()
							if !current {
								return
							}
							sz := size.Peek()
							y := float32(i * baseRowHeight)
							v.ScrollTo(0, revealInterval(v.Y(), sz.Height-32, y, y+baseRowHeight))
							if right > left {
								h.ScrollTo(revealInterval(h.X(), sz.Width, left-6, right+6), 0)
							}
						})
						break
					}
				}

				body := myui.Column().Style(style.Grow(1), style.MinHeight(0))
				if !virtual {
					body.TrackScroll(s.ScrollState("notes:base:table:" + noteID)).Style(style.Overflow(style.Scroll))
				}
				body.Children(func() {
					if len(rows) == 0 {
						myui.Box().Style(style.Padding(24), style.Align(style.Center)).Children(func() {
							renderBaseEmpty(p, b)
						})
						return
					}
					renderBaseRow := func(cur protocol.BaseRow) {
						rowBg, hover := p.Page, p.Hover
						if cur.ID == selID {
							rowBg, hover = p.Selected, p.Selected
						}
						myui.Row().
							Label("base-row-"+cur.ID).
							Style(
								style.Width(style.Percent(100)),
								style.Height(baseRowHeight), style.NoShrink(true),
								style.PaddingX(padding),
								style.Gap(gap),
								style.Align(style.Center),
								style.Background(rowBg),
								style.BorderWidth(0, 0, 1, 0),
								style.BorderColor(p.Line), style.Hover(style.Background(hover)),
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
										if isEditing {
											renderBaseInput(p, s, st, noteID, b, cur, i)
											return
										}
										if (!isAcceptance || colCur.ID == note.AccColResult) && (colCur.Kind == protocol.BaseColumnKindSelect || colCur.Kind == protocol.BaseColumnKindIssueRef) {
											renderBaseChoice(p, s, st, noteID, cur, colCur, txt)
											return
										}
										if colCur.Kind == protocol.BaseColumnKindFormula {
											design.Ellipsis(txt, design.RoleBody, p, style.TextColor(p.Muted), style.FontFeatures("tnum"))
											return
										}

										align := style.Start
										if colCur.Kind == protocol.BaseColumnKindNumber || colCur.Kind == protocol.BaseColumnKindRating {
											align = style.End
										}

										locked := isAcceptance && colCur.ID != note.AccColResult
										cursor := style.CursorPointer
										if locked {
											cursor = style.CursorDefault
										}
										myui.ButtonBase().
											Label("base-cell-"+cur.ID+"-"+colCur.ID).KeepFocus().Tooltip(txt).
											Style(
												style.Direction(style.Horizontal),
												style.Width(style.Percent(100)),
												style.Height(30),
												style.Align(style.Center),
												style.Justify(align), style.FocusVisible(style.Background(p.Selected)), style.Cursor(cursor),
											).
											OnClick(func() {
												if selected != nil {
													selected.Set(cur.ID)
												}
												if locked {
													return
												}
												if st.finishBaseEdit(s, noteID) {
													if colCur.Kind == protocol.BaseColumnKindCheckbox {
														st.updateBaseCellRPC(s, noteID, cur.ID, colCur.ID, colCur.Kind, strconv.FormatBool(!cur.Cells[colCur.ID].Bool))
														return
													}
													st.beginBaseEdit(s, cur, colCur)
												}
											}).
											Children(func() {
												switch {
												case colCur.Kind == protocol.BaseColumnKindSelect && txt != "":
													design.Tag(baseStatusDisplay(txt), baseSelectTone(txt), p)
												case colCur.Kind == protocol.BaseColumnKindCheckbox:
													design.TaskMark(p, cur.Cells[colCur.ID].Bool)
												case colCur.Kind == protocol.BaseColumnKindDate:
													design.Ellipsis(txt, design.RoleBody, p, style.TextColor(p.Muted), style.FontFeatures("tnum"))
												default:
													if i == 0 && txt == "" {
														txt = locales.NotesNewRecord()
													}
													weight := 400
													if i == 0 {
														weight = 500
													}
													design.Ellipsis(txt, design.RoleBody, p, style.TextColor(p.Ink), style.FontWeight(weight), style.FontFeatures("tnum"), style.MinWidth(0))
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
						).RowHeight(baseRowHeight).RowStyle(baseListRowStyle).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0))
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
			inp.Style(style.Width(style.Percent(100)), style.Height(28), style.PaddingX(8), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(13), style.Focused(style.BorderColor(p.Focus)), style.TextColor(p.Ink))
			inp.Label("base-new-col-name")
			inp.AutoFocus(myui.FocusOptions{})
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
					{"checkbox", locales.NotesTodo(), protocol.BaseColumnKindCheckbox},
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
			myui.DynamicOn(func() protocol.BaseColumnKind {
				_ = st.docRev.Get()
				st.mu.Lock()
				defer st.mu.Unlock()
				return st.BaseNewColKind
			}, func(kind protocol.BaseColumnKind) {
				if kind == protocol.BaseColumnKindSelect {
					in := design.BareInput(st.BaseOptions, p)
					in.Placeholder(locales.NotesOptions())
					in.Label("base-options")
					in.Style(style.Height(28), style.Width(style.Fill), style.PaddingX(8), style.Radius(design.DefaultRadii.MD), style.BorderWidth(1), style.BorderColor(p.Line), style.Focused(style.BorderColor(p.Focus)), style.TextColor(p.Ink))
				}
				myui.Dynamic(func() {
					name := strings.TrimSpace(st.BaseNewColName.Get())
					msg := baseColumnProblem(st.computeBaseViewSnapshot(s, noteID, true).columns, name)
					if kind == protocol.BaseColumnKindSelect && strings.Trim(st.BaseOptions.Get(), " ，,") == "" {
						msg = locales.NotesOptions()
					}
					if msg != "" && name != "" {
						design.Text(msg, design.RoleCaption, p, style.TextColor(p.WarnInk))
					}
					design.ActionButton(locales.NotesAddColumn(), design.ButtonPrimary, p).Label("base-add-col-confirm").Disabled(msg != "").OnClick(func() {
						if st.addBaseColumnRPC(s, noteID, name, kind) != "" {
							scroll := s.ScrollState("notes:base:columns:" + noteID)
							myui.Current().Post(func() { scroll.ScrollTo(scroll.MaxX(), 0) })
						}
					})
				})
			})
		})
}
func renderBaseEmpty(p design.Palette, b baseViewSnapshot) {
	msg := locales.NotesNoBaseRows()
	if b.filtered {
		msg = locales.NotesNoMatch()
	}
	design.Text(msg, design.RoleMuted, p, style.TextColor(p.Muted))
}
func baseKindMark(k protocol.BaseColumnKind) string {
	switch k {

	case protocol.BaseColumnKindIssueRef:
		return "#"
	case protocol.BaseColumnKindDate:
		return "YMD"
	case protocol.BaseColumnKindNumber:
		return "123"
	case protocol.BaseColumnKindSelect:
		return locales.NotesSelect()
	case protocol.BaseColumnKindFormula:
		return "ƒ"
	}
	return ""
}

// Keep an already visible cell stationary, even after sorting or filtering.
func revealInterval(offset, viewport, start, end float32) float32 {
	if viewport <= 0 {
		return offset
	}
	if start < offset || end-start > viewport {
		return max(0, start)
	}
	return max(offset, end-viewport)
}
