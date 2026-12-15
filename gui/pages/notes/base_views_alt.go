package notes

import (
	"sort"
	"strings"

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
						style.Width(230), style.NoShrink(true), style.MinHeight(0),
						style.Padding(12), style.Gap(8),
						style.Background(p.Side), style.Radius(design.DefaultRadii.XL),
					).
					Children(func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center), style.NoShrink(true), style.Gap(6)).Children(func() {
							design.Tag(baseStatusDisplay(bucket), baseSelectTone(bucket), p).Style(style.NoShrink(false))
							design.Tag(formatCount(len(items)), design.TagToneNeutral, p)
						})
						design.ScrollContainer(p, func() {
							for _, row := range items {
								renderBaseBoardCard(p, columns, row, baseCardTitle(row, titleCol), func() {
									if groupCol != nil {
										curVal := note.CellAsText(row.Cells[groupCol.ID])
										nextVal := nextBaseSelectOption(*groupCol, curVal)
										st.updateBaseCellRPC(s, noteID, row.ID, groupCol.ID, groupCol.Kind, nextVal)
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
	return row.ID
}

func renderBaseBoardCard(p design.Palette, columns []protocol.BaseColumn, row protocol.BaseRow, title string, onClick func()) {
	myui.Column().
		Label("base-board-card-"+row.ID).
		Style(
			style.NoShrink(true),
			style.Padding(11),
			style.Gap(5),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(design.DefaultRadii.LG),
			style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
			style.Cursor(style.CursorPointer),
		).
		OnClick(onClick).
		Children(func() {
			design.Text(title, design.RoleMuted, p, style.TextColor(p.Ink))
			for _, col := range columns {
				if col.Kind == protocol.BaseColumnKindFormula || col.Kind == protocol.BaseColumnKindDate {
					if txt := note.CellAsText(row.Cells[col.ID]); txt != "" {
						design.Text(col.Name+": "+txt, design.RoleCode, p, style.TextColor(p.Muted))
					}
				}
			}
		})
}

func renderBaseGalleryView(p design.Palette, s *shell.Shell, columns []protocol.BaseColumn, rows []protocol.BaseRow) {
	titleCol := firstTitleColumn(columns)
	design.ScrollContainer(p, func() {
		myui.Row().Label("base-gallery-view").Style(style.Gap(12), style.Wrap(true), style.Align(style.Stretch)).Children(func() {
			for _, row := range rows {
				title := baseCardTitle(row, titleCol)
				myui.Column().
					Label("base-gallery-card-"+row.ID).
					Style(
						style.Width(256),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Radius(design.DefaultRadii.LG),
						style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
						style.Overflow(style.Clip),
					).
					Children(func() {
						myui.Box().Style(style.Height(22), style.Background(p.Side))
						myui.Column().Style(style.Padding(12), style.Gap(6)).Children(func() {
							design.Text(title, design.RoleHeading, p)
							for _, col := range columns {
								if titleCol != nil && col.ID == titleCol.ID {
									continue
								}
								txt := note.CellAsText(row.Cells[col.ID])
								if txt == "" {
									continue
								}
								renderBaseGalleryField(p, col, txt)
							}
						})
					})
			}
		})
	}).TrackScroll(s.ScrollState("notes:base:gallery")).Style(style.Grow(1), style.MinHeight(0))
}

func renderBaseGalleryField(p design.Palette, col protocol.BaseColumn, value string) {
	align := style.Start
	if col.Kind == protocol.BaseColumnKindSelect {
		align = style.Center
	}
	myui.Row().Style(style.Gap(6), style.Align(align)).Children(func() {
		myui.Text(col.Name).Tooltip(col.Name).Style(
			style.FontSize(11), style.TextColor(p.Faint), style.SingleLine(true),
			style.MinWidth(44), style.MaxWidth(76), style.NoShrink(true),
		)
		if col.Kind == protocol.BaseColumnKindSelect {
			design.Tag(baseStatusDisplay(value), baseSelectTone(value), p).Style(style.NoShrink(false))
			return
		}
		myui.Text(value).Style(style.FontSize(11), style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0))
	})
}

func renderBaseCalendarView(p design.Palette, s *shell.Shell, st *Page, noteID string, columns []protocol.BaseColumn, rows []protocol.BaseRow, isAcceptance bool) {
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

	design.ScrollContainer(p, func() {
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
						style.Radius(design.DefaultRadii.XL),
					).
					Children(func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							design.Text(d, design.RoleCode, p)
							design.Tag(formatCount(len(items)), design.TagToneNeutral, p)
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
									style.Radius(design.DefaultRadii.LG),
									style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
								).
								Children(func() {
									myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
										design.StatusDot(6, p.Accent)
										design.Text(title, design.RoleMuted, p, style.TextColor(p.Ink))
									})
									if !isAcceptance && dateCol != nil {
										dcID := dateCol.ID
										myui.Row().Style(style.Gap(4), style.Justify(style.End)).Children(func() {
											design.ActionButton("-1天", design.ButtonGhost, p).
												Label("base-shift-prev-" + curRow.ID).
												OnClick(func() { st.shiftBaseRowDateRPC(s, noteID, curRow.ID, dcID, -1) })
											design.ActionButton("+1天", design.ButtonGhost, p).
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
