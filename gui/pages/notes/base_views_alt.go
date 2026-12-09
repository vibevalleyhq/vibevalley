package notes

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func renderBaseBoardView(
	p components.Palette,
	s *shell.Shell,
	st *Page,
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
	}).TrackScroll(s.ScrollState("notes:base:gallery")).Style(style.Grow(1), style.MinHeight(0))
}

func renderBaseCalendarView(p components.Palette, s *shell.Shell, st *Page, noteID string, columns []protocol.BaseColumn, rows []protocol.BaseRow, isAcceptance bool) {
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
	}).TrackScroll(s.ScrollState("notes:base:calendar")).Style(style.Grow(1), style.MinHeight(0))
}
