package notes

import (
	"cmp"
	"fmt"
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
		slices.SortStableFunc(evaluatedRows, func(ra, rb protocol.BaseRow) int {
			a := note.CellAsText(ra.Cells[sortColID])
			b := note.CellAsText(rb.Cells[sortColID])
			if a == "" || b == "" {
				if a == b {
					return 0
				}
				if a != "" {
					return -1
				}
				return 1
			}
			if fa, ea := strconv.ParseFloat(a, 64); ea == nil {
				if fb, eb := strconv.ParseFloat(b, 64); eb == nil {
					if sortDesc {
						return cmp.Compare(fb, fa)
					}
					return cmp.Compare(fa, fb)
				}
			}
			if sortDesc {
				return cmp.Compare(b, a)
			}
			return cmp.Compare(a, b)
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
							st.markViewDirty(s)
						}, p)

						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							if !b.isAcceptance {
								design.ActionButtonWithIcon("add", locales.NotesRow(), design.ButtonPrimary, p).Label("base-add-row").OnClick(func() {
									id := st.addBaseRow(s, noteID)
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
							count := strconv.Itoa(len(b.rows))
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

const (
	baseGridPadding = 12
	baseGridGap     = 12
)

type baseGridLayout struct {
	gridWidth float32
	cells     [][]style.Attr
	editLeft  float32
	editRight float32
}

func computeBaseGridLayout(columns []protocol.BaseColumn, editColID string) baseGridLayout {
	layout := baseGridLayout{
		gridWidth: float32(2*baseGridPadding + max(0, len(columns)-1)*baseGridGap),
		cells:     make([][]style.Attr, len(columns)),
	}
	for i, col := range columns {
		width := float32(144)
		if col.Width != nil && *col.Width > 0 {
			width = max(88, float32(*col.Width))
		}
		if i == 0 {
			width = max(width, 220)
		}
		if col.ID == editColID {
			layout.editLeft = layout.gridWidth - float32(baseGridPadding+(len(columns)-1-i)*baseGridGap)
			layout.editRight = layout.editLeft + width
		}
		layout.gridWidth += width
		layout.cells[i] = []style.Attr{style.Width(width), style.NoShrink(true), style.Align(style.Center), style.Overflow(style.Clip)}
		if i == 0 {
			layout.cells[i] = append(layout.cells[i], style.Grow(1))
		}
	}
	return layout
}

func renderBaseTableHeader(p design.Palette, columns []protocol.BaseColumn, layout baseGridLayout) {
	myui.Row().
		Style(
			style.Height(32),
			style.PaddingX(baseGridPadding),
			style.Gap(baseGridGap),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			for i, col := range columns {
				myui.Row().Label("base-header-" + col.ID).Style(layout.cells[i]...).Children(func() {
					design.Ellipsis(col.Name, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.FontWeight(design.FontWeightMedium))
					if ic := baseKindIcon(col.Kind); ic != "" {
						design.Icon(ic, 13, p.Muted).Tooltip(string(col.Kind))
					}
				})
			}
		})
}

func scheduleBaseRevealScroll(s *shell.Shell, st *Page, noteID string, rows []protocol.BaseRow, virtual bool, layout baseGridLayout, size myui.Reader[myui.Size]) {
	st.mu.Lock()
	reveal := st.baseRevealRow
	st.baseRevealRow = ""
	st.mu.Unlock()
	if reveal == "" {
		return
	}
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
			if layout.editRight > layout.editLeft {
				h.ScrollTo(revealInterval(h.X(), sz.Width, layout.editLeft-6, layout.editRight+6), 0)
			}
		})
		return
	}
}

func renderBaseTableCell(p design.Palette, s *shell.Shell, st *Page, noteID string, b baseViewSnapshot, cur protocol.BaseRow, colIdx int, col protocol.BaseColumn, cellStyle []style.Attr, selected *myui.Signal[string]) {
	txt := note.CellAsText(cur.Cells[col.ID])
	isEditing := b.editRowID == cur.ID && b.editColID == col.ID

	myui.Row().Style(cellStyle...).Children(func() {
		if isEditing {
			renderBaseInput(p, s, st, noteID, b, cur, colIdx)
			return
		}
		if (!b.isAcceptance || col.ID == note.AccColResult) && (col.Kind == protocol.BaseColumnKindSelect || col.Kind == protocol.BaseColumnKindIssueRef) {
			renderBaseChoice(p, s, st, noteID, cur, col, txt)
			return
		}
		if col.Kind == protocol.BaseColumnKindFormula {
			design.Ellipsis(txt, design.RoleBody, p, style.TextColor(p.Muted), style.FontFeatures("tnum"))
			return
		}

		align := style.Start
		if col.Kind == protocol.BaseColumnKindNumber || col.Kind == protocol.BaseColumnKindRating {
			align = style.End
		}
		locked := b.isAcceptance && col.ID != note.AccColResult
		cursor := style.CursorPointer
		if locked {
			cursor = style.CursorDefault
		}

		myui.ButtonBase().
			Label("base-cell-"+cur.ID+"-"+col.ID).KeepFocus().Tooltip(txt).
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
				if locked || !st.finishBaseEdit(s, noteID) {
					return
				}
				if col.Kind == protocol.BaseColumnKindCheckbox {
					st.updateBaseCell(s, noteID, cur.ID, col.ID, col.Kind, strconv.FormatBool(!cur.Cells[col.ID].Bool))
					return
				}
				st.beginBaseEdit(s, cur, col)
			}).
			Children(func() {
				renderBaseTableCellContent(p, cur, colIdx, col, txt)
			})
	})
}

func renderBaseTableCellContent(p design.Palette, cur protocol.BaseRow, colIdx int, col protocol.BaseColumn, txt string) {
	switch {
	case col.Kind == protocol.BaseColumnKindSelect && txt != "":
		design.Tag(baseStatusDisplay(txt), baseSelectTone(txt), p)
	case col.Kind == protocol.BaseColumnKindCheckbox:
		design.TaskMark(p, cur.Cells[col.ID].Bool)
	case col.Kind == protocol.BaseColumnKindDate:
		design.Ellipsis(txt, design.RoleBody, p, style.TextColor(p.Muted), style.FontFeatures("tnum"))
	default:
		if colIdx == 0 && txt == "" {
			txt = locales.NotesNewRecord()
		}
		weight := 400
		if colIdx == 0 {
			weight = 500
		}
		design.Ellipsis(txt, design.RoleBody, p, style.TextColor(p.Ink), style.FontWeight(weight), style.FontFeatures("tnum"), style.MinWidth(0))
	}
}

func renderBaseTableRow(p design.Palette, s *shell.Shell, st *Page, noteID string, b baseViewSnapshot, layout baseGridLayout, cur protocol.BaseRow, selID string, selected *myui.Signal[string]) {
	rowBg, hover := p.Page, p.Hover
	if cur.ID == selID {
		rowBg, hover = p.Selected, p.Selected
	}
	myui.Row().
		Label("base-row-"+cur.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Height(baseRowHeight), style.NoShrink(true),
			style.PaddingX(baseGridPadding),
			style.Gap(baseGridGap),
			style.Align(style.Center),
			style.Background(rowBg),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line), style.Hover(style.Background(hover)),
		).
		OnClick(func() {
			if selected != nil {
				selected.Set(cur.ID)
			}
			st.markViewDirty(s)
		}).
		Children(func() {
			for i, col := range b.columns {
				renderBaseTableCell(p, s, st, noteID, b, cur, i, col, layout.cells[i], selected)
			}
		})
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
		selID := ""
		if selected != nil {
			selID = selected.Peek()
		}
		layout := computeBaseGridLayout(b.columns, b.editColID)

		myui.Column().Style(style.Grow(1), style.Width(func() style.Length { return style.Px(max(layout.gridWidth, size.Get().Width-2)) }), style.MinWidth(layout.gridWidth), style.NoShrink(true), style.MinHeight(0)).
			Children(func() {
				renderBaseTableHeader(p, b.columns, layout)

				// Give the virtual list a bounded viewport. A second vertical scroller
				// would measure it at full content height and mount every record.
				virtual := len(b.rows) > 24
				scheduleBaseRevealScroll(s, st, noteID, b.rows, virtual, layout, size)

				body := myui.Column().Style(style.Grow(1), style.MinHeight(0))
				if !virtual {
					body.TrackScroll(s.ScrollState("notes:base:table:" + noteID)).Style(style.Overflow(style.Scroll))
				}
				body.Children(func() {
					if len(b.rows) == 0 {
						myui.Box().Style(style.Padding(24), style.Align(style.Center)).Children(func() {
							renderBaseEmpty(p, b)
						})
						return
					}
					if virtual {
						baseList := myui.List(
							b.rows,
							func(r protocol.BaseRow) string { return r.ID },
							func(r protocol.BaseRow, _ myui.ListRow) {
								renderBaseTableRow(p, s, st, noteID, b, layout, r, selID, selected)
							},
						).RowHeight(baseRowHeight).RowStyle(baseListRowStyle).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0))
						baseList.TrackScroll(s.ScrollState("notes:base:list:" + noteID))
						return
					}
					for _, row := range b.rows {
						renderBaseTableRow(p, s, st, noteID, b, layout, row, selID, selected)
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
								st.markViewDirty(s)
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
						if st.addBaseColumn(s, noteID, name, kind) != "" {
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
func baseKindIcon(k protocol.BaseColumnKind) string {
	switch k {
	case protocol.BaseColumnKindCheckbox:
		return "ticked"
	case protocol.BaseColumnKindIssueRef:
		return "hash"
	case protocol.BaseColumnKindDate:
		return "calendar"
	case protocol.BaseColumnKindNumber:
		return "number"
	case protocol.BaseColumnKindSelect:
		return "tag"
	case protocol.BaseColumnKindFormula:
		return "formula"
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

func renderBaseBoardView(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	noteID string,
	columns []protocol.BaseColumn,
	rows []protocol.BaseRow,
) {
	locked := false
	groupID := ""
	if st != nil {
		st.mu.Lock()
		groupID = st.BaseGroupByCol
		doc := st.activeBaseDocLocked(noteID)
		locked = doc == nil || note.IsAcceptanceTable(doc)
		st.mu.Unlock()
	}
	groupCol := groupingColumn(columns, groupID)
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
		bucket := locales.NotesNoGroup()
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

	boardKey := "notes:base:board:" + noteID
	myui.Row().
		Label("base-board-view").
		TrackScroll(s.ScrollState(boardKey)).
		Style(
			style.Grow(1), style.MinHeight(0), style.MinWidth(0),
			style.Overflow(style.ScrollX), style.Align(style.Stretch), style.Gap(12),
		).
		Children(func() {
			for _, bucket := range order {
				items := grouped[bucket]
				myui.Column().
					Label("base-board-col-"+strings.ToLower(bucket)).
					Style(
						style.Width(248), style.NoShrink(true), style.MinHeight(0),
						style.Padding(8), style.Gap(8),
						style.Background(p.Side), style.Radius(design.DefaultRadii.LG),
					).
					Children(func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center), style.NoShrink(true), style.Gap(6)).Children(func() {
							label := bucket
							if groupCol != nil {
								label = baseDisplay(*groupCol, bucket)
							}
							design.Tag(label, baseSelectTone(bucket), p).Style(style.NoShrink(false))
							if st != nil && groupCol != nil && groupCol.Kind == protocol.BaseColumnKindSelect && bucket != locales.NotesNoGroup() && titleCol != nil {
								if !locked {
									design.IconButton("add", locales.NotesRow()+" · "+label, false, p).Label("base-add-to-" + bucket).OnClick(func() {
										id := st.addBaseRowWithCells(s, noteID, map[string]protocol.BaseCellValue{groupCol.ID: note.TextCell(bucket)})
										if id != "" {
											st.beginBaseEdit(s, protocol.BaseRow{ID: id}, *titleCol)
										}
									})
								}
							}
							design.Tag(formatCount(len(items)), design.TagToneNeutral, p)
						})
						design.ScrollContainer(p, func() {
							for _, row := range items {
								renderBaseBoardCard(p, columns, row, baseCardTitle(row, titleCol), func() {
									if titleCol != nil && st != nil {
										st.openBaseCard(s, row)
									}
								})
							}
						}).Style(style.Gap(8)).TrackScroll(s.ScrollState(boardKey + ":" + bucket))
					})
			}
		})
}

func baseCardTitle(row protocol.BaseRow, titleCol *protocol.BaseColumn) string {
	if titleCol != nil {
		if title := note.CellAsText(row.Cells[titleCol.ID]); title != "" {
			return title
		}
	}
	return locales.NotesNewRecord()
}

func renderBaseBoardCard(p design.Palette, columns []protocol.BaseColumn, row protocol.BaseRow, title string, onClick func()) {
	myui.Column().
		Label("base-board-card-"+row.ID).
		Style(
			style.NoShrink(true),
			style.Padding(10),
			style.Gap(4),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(design.DefaultRadii.LG),

			style.Cursor(style.CursorPointer), style.Hover(style.BorderColor(p.LineStrong)),
		).
		OnClick(onClick).
		Children(func() {
			design.Text(title, design.RoleBody, p, style.TextColor(p.Ink), style.MinWidth(0), style.MaxLines(2)).TooltipTruncated()
			for _, col := range columns {
				if col.Kind == protocol.BaseColumnKindFormula || col.Kind == protocol.BaseColumnKindDate {
					if txt := note.CellAsText(row.Cells[col.ID]); txt != "" {
						design.Ellipsis(col.Name+" · "+txt, design.RoleMuted, p, style.FontFeatures("tnum"))
					}
				}
			}
		})
}

func renderBaseGalleryView(p design.Palette, s *shell.Shell, st *Page, noteID string, columns []protocol.BaseColumn, rows []protocol.BaseRow) {
	titleCol := firstTitleColumn(columns)
	design.ScrollContainer(p, func() {
		myui.Row().Label("base-gallery-view").Style(style.Gap(12), style.Wrap(true), style.Align(style.Stretch)).Children(func() {
			for _, row := range rows {
				title := baseCardTitle(row, titleCol)
				myui.Column().
					Label("base-gallery-card-"+row.ID).OnClick(func() {
					if titleCol != nil && st != nil {
						st.openBaseCard(s, row)
					}
				}).
					Style(
						style.Width(252), style.MaxWidth(style.Percent(100)), style.Cursor(style.CursorPointer), style.Hover(style.BorderColor(p.LineStrong)),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Radius(design.DefaultRadii.LG),

						style.Overflow(style.Clip),
					).
					Children(func() {

						myui.Column().Style(style.Padding(12), style.Gap(6)).Children(func() {
							myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
								design.Icon("notes", 14, p.Muted)
								design.Text(title, design.RoleHeading, p, style.Grow(1), style.MinWidth(0), style.MaxLines(2)).TooltipTruncated()
							})
							shown := 0
							for _, col := range columns {
								if shown >= 4 {
									break
								}
								if titleCol != nil && col.ID == titleCol.ID {
									continue
								}
								txt := note.CellAsText(row.Cells[col.ID])
								if txt == "" {
									continue
								}
								shown++
								renderBaseGalleryField(p, col, txt)
							}
						})
					})
			}
		})
	}).TrackScroll(s.ScrollState("notes:base:gallery:"+noteID)).Style(style.Grow(1), style.MinHeight(0))
}

func renderBaseGalleryField(p design.Palette, col protocol.BaseColumn, value string) {
	align := style.Start
	if col.Kind == protocol.BaseColumnKindSelect {
		align = style.Center
	}
	myui.Row().Style(style.Gap(6), style.Align(align)).Children(func() {
		myui.Text(col.Name).Tooltip(col.Name).Style(
			style.FontSize(12), style.TextColor(p.Muted), style.SingleLine(true),
			style.Width(72), style.NoShrink(true),
		)
		if col.Kind == protocol.BaseColumnKindSelect {
			design.Tag(baseDisplay(col, value), baseSelectTone(value), p).Style(style.NoShrink(false))
			return
		}
		if col.Kind == protocol.BaseColumnKindCheckbox {
			design.TaskMark(p, value == "true")
			return
		}
		myui.Text(value).Style(style.FontSize(12), style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0), style.MaxLines(2), style.FontFeatures("tnum")).TooltipTruncated()
	})
}

func renderBaseCalendarView(p design.Palette, s *shell.Shell, st *Page, noteID string, columns []protocol.BaseColumn, rows []protocol.BaseRow, isAcceptance bool) {
	dateCol := firstColumnOfKind(columns, protocol.BaseColumnKindDate)
	titleCol := firstTitleColumn(columns)
	dates, byDate := groupBaseRowsByDate(rows, dateCol)

	if dateCol == nil && !isAcceptance {
		design.ActionButton(locales.NotesNeedsDate(), design.ButtonSecondary, p).OnClick(func() {
			st.mu.Lock()
			st.BaseNewColKind = protocol.BaseColumnKindDate
			st.mu.Unlock()
			st.baseAddColSig.Set(true)
		})
	}

	design.ScrollContainer(p, func() {
		myui.Row().Label("base-calendar-view").Style(style.Gap(12), style.Align(style.Start), style.Wrap(true)).Children(func() {
			for _, d := range dates {
				renderBaseCalendarDayColumn(p, s, st, noteID, d, byDate[d], dateCol, titleCol, isAcceptance)
			}
		})
	}).TrackScroll(s.ScrollState("notes:base:calendar:"+noteID)).Style(style.Grow(1), style.MinHeight(0))
}

func groupBaseRowsByDate(rows []protocol.BaseRow, dateCol *protocol.BaseColumn) ([]string, map[string][]protocol.BaseRow) {
	byDate := make(map[string][]protocol.BaseRow)
	var dates []string
	for _, r := range rows {
		d := resolveBaseRowDateBucket(r, dateCol)
		if _, exists := byDate[d]; !exists {
			dates = append(dates, d)
		}
		byDate[d] = append(byDate[d], r)
	}
	slices.Sort(dates)
	return dates, byDate
}

func resolveBaseRowDateBucket(r protocol.BaseRow, dateCol *protocol.BaseColumn) string {
	if dateCol == nil {
		return locales.NotesUnscheduled()
	}
	txt := strings.TrimSpace(note.CellAsText(r.Cells[dateCol.ID]))
	if txt == "" {
		return locales.NotesUnscheduled()
	}
	if _, err := time.Parse(time.DateOnly, txt); err != nil {
		return locales.NotesFixDate()
	}
	return txt
}

func formatBaseCalendarDayLabel(s *shell.Shell, d string) string {
	day, err := time.Parse(time.DateOnly, d)
	if err != nil {
		return d
	}
	label := d + " · " + day.Format("Mon")
	if !notesIsEn(s) {
		label = d + " · 周" + string([]rune("日一二三四五六")[day.Weekday()])
	}
	if time.Now().Format(time.DateOnly) == d {
		label += " · " + locales.NotesTodayLabel()
	}
	return label
}

func renderBaseCalendarDayColumn(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	noteID, d string,
	items []protocol.BaseRow,
	dateCol, titleCol *protocol.BaseColumn,
	isAcceptance bool,
) {
	myui.Column().
		Label("base-calendar-day-"+d).
		Style(
			style.Width(252), style.MaxWidth(style.Percent(100)), style.Padding(8),
			style.Gap(8),
			style.Background(p.Side),
			style.Radius(design.DefaultRadii.LG),
		).
		Children(func() {
			myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				design.Ellipsis(formatBaseCalendarDayLabel(s, d), design.RoleBody, p, style.MinWidth(0), style.FontFeatures("tnum"))
				design.Tag(formatCount(len(items)), design.TagToneNeutral, p)
			})
			for _, row := range items {
				renderBaseCalendarRowCard(p, s, st, noteID, d, row, dateCol, titleCol, isAcceptance)
			}
		})
}

func renderBaseCalendarRowCard(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	noteID, d string,
	curRow protocol.BaseRow,
	dateCol, titleCol *protocol.BaseColumn,
	isAcceptance bool,
) {
	title := baseCardTitle(curRow, titleCol)
	myui.Column().
		Style(
			style.Padding(8),
			style.Gap(6),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(design.DefaultRadii.LG),
		).
		Children(func() {
			myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				design.Text(title, design.RoleBody, p, style.TextColor(p.Ink), style.MinWidth(0), style.Grow(1), style.MaxLines(2)).TooltipTruncated()
				if !isAcceptance && dateCol != nil {
					renderBaseCalendarDateMenu(p, s, st, noteID, d, curRow, *dateCol)
				}
			})
		})
}

func renderBaseCalendarDateMenu(p design.Palette, s *shell.Shell, st *Page, noteID, d string, curRow protocol.BaseRow, dateCol protocol.BaseColumn) {
	menu := design.Menu(nil, p)
	menu.Trigger.Label("base-date-menu-"+curRow.ID).Tooltip(locales.NotesSetDate()).Style(style.Width(24), style.Height(24), style.Radius(design.DefaultRadii.SM), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Hover(style.Background(p.Hover))).Children(func() { design.Icon("calendar", 14, p.Muted) })
	menu.Popup(design.MenuWidthCompact, func() {
		menu.Item("calendar", locales.NotesSetDate(), "", false, func() { st.beginBaseEdit(s, curRow, dateCol) })
		day, err := time.Parse(time.DateOnly, d)
		if err != nil {
			return
		}
		for _, delta := range []int{-1, 1} {
			icon, name := "previous", "prev"
			if delta == 1 {
				icon, name = "next", "next"
			}
			menu.Item(icon, day.AddDate(0, 0, delta).Format(time.DateOnly), "", false, func() {
				st.shiftBaseRowDate(s, noteID, curRow.ID, dateCol.ID, delta)
			}).Label("base-shift-" + name + "-" + curRow.ID)
		}
	})
}

func (st *Page) openBaseCard(s *shell.Shell, row protocol.BaseRow) {
	st.mu.Lock()
	st.BaseViewKind = protocol.BaseViewKindTable
	st.baseRevealRow = row.ID
	st.mu.Unlock()
	st.BaseSelectedID.Set(row.ID)
	st.markViewDirty(s)
}
