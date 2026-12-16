package notes

import (
	"sort"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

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

	byDate := make(map[string][]protocol.BaseRow)
	var dates []string
	for _, r := range rows {
		d := locales.NotesUnscheduled()
		if dateCol != nil {
			if txt := strings.TrimSpace(note.CellAsText(r.Cells[dateCol.ID])); txt != "" {
				if _, err := time.Parse(time.DateOnly, txt); err != nil {
					d = locales.NotesFixDate()
				} else {
					d = txt
				}
			}
		}
		if _, exists := byDate[d]; !exists {
			dates = append(dates, d)
		}
		byDate[d] = append(byDate[d], r)
	}
	sort.Strings(dates)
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
				items := byDate[d]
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
							label := d
							if day, err := time.Parse(time.DateOnly, d); err == nil {
								label += " · " + day.Format("Mon")
								if notesIsEn(s) == false {
									label = d + " · 周" + string([]rune("日一二三四五六")[day.Weekday()])
								}
								if time.Now().Format(time.DateOnly) == d {
									label += " · " + locales.NotesTodayLabel()
								}
							}
							design.Ellipsis(label, design.RoleBody, p, style.MinWidth(0), style.FontFeatures("tnum"))
							design.Tag(formatCount(len(items)), design.TagToneNeutral, p)
						})
						for _, row := range items {
							curRow := row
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
											dcID := dateCol.ID
											menu := design.Menu(nil, p)
											menu.Trigger.Label("base-date-menu-"+curRow.ID).Tooltip(locales.NotesSetDate()).Style(style.Width(24), style.Height(24), style.Radius(design.DefaultRadii.SM), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Hover(style.Background(p.Hover))).Children(func() { design.Icon("calendar", 14, p.Muted) })
											menu.Popup(180, func() {
												menu.Item("calendar", locales.NotesSetDate(), "", false, func() { st.beginBaseEdit(s, curRow, *dateCol) })
												day, err := time.Parse(time.DateOnly, d)
												if err != nil {
													return
												}
												for _, delta := range []int{-1, 1} {
													icon, name := "previous", "prev"
													if delta == 1 {
														icon, name = "next", "next"
													}
													menu.Item(icon, day.AddDate(0, 0, delta).Format(time.DateOnly), "", false, func() { st.shiftBaseRowDateRPC(s, noteID, curRow.ID, dcID, delta) }).Label("base-shift-" + name + "-" + curRow.ID)
												}
											})
										}
									})
								})
						}
					})
			}
		})
	}).TrackScroll(s.ScrollState("notes:base:calendar:"+noteID)).Style(style.Grow(1), style.MinHeight(0))
}

func (st *Page) openBaseCard(s *shell.Shell, row protocol.BaseRow) {
	st.mu.Lock()
	st.BaseViewKind = protocol.BaseViewKindTable
	st.baseRevealRow = row.ID
	st.mu.Unlock()
	st.BaseSelectedID.Set(row.ID)
	st.bump(s)
}
