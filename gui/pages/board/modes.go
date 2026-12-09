package board

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/biz/board"
	"vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderBoardList(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	issueByID map[protocol.IssueId]protocol.Issue,
	selectedID protocol.IssueId,
) {
	issues, _ = pg.effectiveBoardSnap(s, board)
	grouped := make(map[protocol.IssueStatus][]protocol.Issue, len(boardColumns))
	for _, iss := range issues {
		st := normalizeBoardStatus(iss.Status)
		grouped[st] = append(grouped[st], iss)
	}

	myui.Column().Style(style.Gap(14), style.Width(style.Percent(100))).Children(func() {
		if len(issues) == 0 {
			components.EmptyCard(
				locales.BoardNoMatchingIssues(),
				locales.BoardAdjustSearchOrFilters(),
				locales.BoardNewIssue(),
				"C",
				func() { pg.triggerNewIssue(s) },
				p,
			)
			return
		}
		for _, col := range boardColumns {
			colIssues := grouped[col.Status]
			if len(colIssues) == 0 {
				continue
			}
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6), style.PaddingX(4)).Children(func() {
					bizboard.StatusMark(string(col.Status), 14, p)
					myui.Text(boardColumnTitle(s, col)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
					ui.CountPill(len(colIssues), p)
				})
				myui.Column().Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Card),
					style.BorderWidth(1),
					style.BorderColor(p.ShellBorder),
					style.Overflow(style.Clip),
				).Children(func() {
					renderIssueRow := func(iss protocol.Issue) {
						issID := iss.Id
						bg := style.Transparent
						if issID == selectedID || pg.isBoardIssueFocused(issID) {
							bg = p.Selected
						}
						dt := issueCompactDate(iss, board)
						myui.ButtonBase().
							Label("list-row-"+issID).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(40),
								style.PaddingX(12),
								style.Gap(10),
								style.Align(style.Center),
								style.Background(bg),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								pg.SelectIssue(s, issID)
							}).
							Children(func() {
								components.PriorityBars(string(iss.Priority), p)
								myui.Textf("#%d", iss.Number).Style(
									style.Width(36),
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(11),
									style.TextColor(p.Faint),
									style.SingleLine(true),
								)
								myui.Text(iss.Title).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if iss.Repo != nil && *iss.Repo != "" {
									ui.SoftChip(*iss.Repo, p.TagNeutralBg, p.TagNeutralBorder, p.Muted, "", p.Muted)
								}
								if iss.Acceptance != nil && iss.Acceptance.Total > 0 {
									components.ProgressRing(int(iss.Acceptance.Passed+iss.Acceptance.NotApplicable), int(iss.Acceptance.Total), p)
								}
								if dt != "" {
									myui.Text(dt).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(11),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
								if iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
									components.AgentAvatar(*iss.AssignedAgent, "worker", 20, p)
								}
							})
					}
					if len(colIssues) > 20 {
						listH := min(float32(len(colIssues))*40, 480)
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(listH)).Children(func() {
							widgets.VirtualList(p, widgets.VirtualListOptions[protocol.Issue, protocol.IssueId]{
								Items:     colIssues,
								Key:       func(it protocol.Issue) protocol.IssueId { return it.Id },
								RowHeight: 40,
								RenderRow: func(it protocol.Issue, _ myui.ListRow) {
									renderIssueRow(it)
								},
							})
						})
					} else {
						for i, iss := range colIssues {
							if i > 0 {
								components.Divider(p)
							}
							renderIssueRow(iss)
						}
					}
				})
			})
		}
		_ = issueByID
	})
}

func (pg *Page) renderBoardSchedule(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
) {
	issues, byID := pg.effectiveBoardSnap(s, board)
	sched := board.BoardSummary.Schedule

	const dayMs int64 = 86_400_000
	nowMs := time.Now().UnixMilli()
	winStart := nowMs - 3*dayMs
	winEnd := nowMs + 11*dayMs
	for _, iss := range issues {
		if iss.StartAt != nil && int64(*iss.StartAt) < winStart {
			winStart = int64(*iss.StartAt) - dayMs
		}
		if iss.DueAt != nil && int64(*iss.DueAt) > winEnd {
			winEnd = int64(*iss.DueAt) + dayMs
		}
	}
	if winEnd-winStart < 14*dayMs {
		winEnd = winStart + 14*dayMs
	}
	midMs := winStart + (winEnd-winStart)/2

	myui.Column().
		Label("board-schedule").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("calendar", 15, p.Accent)
				myui.Text(locales.BoardScheduleTimeline()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				components.PillBadge(fmt.Sprintf("%d %s", len(sched.Scheduled), locales.BoardScheduled()), p)
				components.PillBadge(fmt.Sprintf("%d %s", len(sched.UnscheduledIds), locales.BoardUnscheduled2()), p)
			})

			// Date scale header
			myui.Row().Style(style.Width(style.Percent(100)), style.PaddingX(12), style.Align(style.Center), style.Gap(12)).Children(func() {
				myui.Box().Style(style.Width(240 + 80))
				myui.Row().Style(style.Grow(1), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(formatShortDay(winStart)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
					myui.Text(formatShortDay(midMs)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
					myui.Text(locales.BoardToday()+formatShortDay(nowMs)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Accent))
					myui.Text(formatShortDay(winEnd)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
				})
				myui.Box().Style(style.Width(170))
			})

			myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
				if len(sched.Scheduled) > 0 {
					for _, entry := range sched.Scheduled {
						iss, ok := byID[entry.IssueId]
						if !ok {
							continue
						}
						pg.renderScheduleRow(s, p, iss, &entry.Span, iss.Id == selectedID || pg.isBoardIssueFocused(iss.Id), winStart, winEnd)
					}
				} else {
					for _, iss := range issues {
						var span *protocol.IssueScheduleSpan
						if bi, ok := board.BoardSummary.ByIssue[iss.Id]; ok {
							span = bi.Schedule
						}
						pg.renderScheduleRow(s, p, iss, span, iss.Id == selectedID || pg.isBoardIssueFocused(iss.Id), winStart, winEnd)
					}
				}
				if len(issues) == 0 {
					components.EmptyCard(
						locales.BoardNoScheduledIssues(),
						locales.BoardAddStartOrDue(),
						"", "", nil, p,
					)
				}
			})
		})
}

func (pg *Page) renderScheduleRow(
	s *shell.Shell,
	p components.Palette,
	iss protocol.Issue,
	span *protocol.IssueScheduleSpan,
	selected bool,
	winStart int64,
	winEnd int64,
) {
	const dayMs int64 = 86_400_000
	issID := iss.Id
	bg := p.Card
	border := p.ShellBorder
	if selected {
		bg = p.Selected
		border = p.Accent
	}
	dateText := locales.BoardUnscheduled()
	barColor := p.Accent
	itemStart := iss.CreatedAt
	if itemStart <= 0 {
		itemStart = winStart + 3*dayMs
	}
	itemEnd := itemStart + 2*dayMs
	if span != nil {
		itemStart = span.StartMs
		itemEnd = span.EndMs
		dateText = fmt.Sprintf("%s → %s (%dd)", formatShortDay(span.StartMs), formatShortDay(span.EndMs), span.DurationDays)
		if span.Overdue {
			barColor = p.Berry
		} else if iss.Status == protocol.IssueStatusInProgress {
			barColor = p.Water
		}
	} else if iss.StartAt != nil || iss.DueAt != nil {
		startStr := "—"
		dueStr := "—"
		if iss.StartAt != nil {
			itemStart = int64(*iss.StartAt)
			startStr = formatShortDay(itemStart)
		}
		if iss.DueAt != nil {
			itemEnd = int64(*iss.DueAt)
			dueStr = formatShortDay(itemEnd)
		} else {
			itemEnd = itemStart + 2*dayMs
		}
		dateText = startStr + " → " + dueStr
	}
	totalSpan := float32(max(dayMs, winEnd-winStart))
	leftPct := float32(itemStart-winStart) / totalSpan * 100.0
	if leftPct < 0 {
		leftPct = 0
	}
	if leftPct > 92 {
		leftPct = 92
	}
	widthPct := float32(max(dayMs, itemEnd-itemStart)) / totalSpan * 100.0
	if widthPct < 6 {
		widthPct = 6
	}
	if leftPct+widthPct > 100 {
		widthPct = 100 - leftPct
	}
	issCopy := iss

	myui.ButtonBase().
		Label("schedule-row-"+iss.Id).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Padding(10, 12, 10, 12),
			style.Gap(12),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.LG),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Hover(style.BorderColor(p.LineStrong)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			pg.SelectIssue(s, issID)
		}).
		Children(func() {
			bizboard.StatusMark(string(normalizeBoardStatus(iss.Status)), 14, p)
			myui.Textf("#%d %s", iss.Number, iss.Title).Style(
				style.Width(240),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			components.Tag(issueStatusLabel(s, iss.Status), statusTone(iss.Status), p)
			myui.Row().Style(style.Grow(1), style.Height(10), style.Radius(components.DefaultRadii.MD), style.Background(p.Well), style.Align(style.Center)).Children(func() {
				if leftPct > 0 {
					myui.Box().Style(style.Width(style.Percent(leftPct)), style.Height(10))
				}
				myui.Box().Style(style.Width(style.Percent(widthPct)), style.Height(8), style.Radius(components.DefaultRadii.SM), style.Background(barColor))
			})
			myui.Text(dateText).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11),
				style.TextColor(p.Muted),
				style.SingleLine(true),
			)
			myui.Row().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
				components.ActionButton("-1d", components.ButtonGhost, p).OnClick(func() {
					pg.shiftIssueScheduleDays(s, issCopy, -1)
				})
				components.ActionButton("+1d", components.ButtonGhost, p).OnClick(func() {
					pg.shiftIssueScheduleDays(s, issCopy, 1)
				})
			})
		})
}

func (pg *Page) renderBoardCalendar(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
) {
	issues, _ = pg.effectiveBoardSnap(s, board)
	byDay := make(map[string][]protocol.Issue)
	var dayKeys []string
	var unscheduled []protocol.Issue
	for _, iss := range issues {
		d := issueCompactDate(iss, board)
		if d == "" {
			unscheduled = append(unscheduled, iss)
			continue
		}
		if _, ok := byDay[d]; !ok {
			dayKeys = append(dayKeys, d)
		}
		byDay[d] = append(byDay[d], iss)
	}
	slices.Sort(dayKeys)

	myui.Column().
		Label("board-calendar").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("calendar", 15, p.Accent)
				myui.Text(locales.BoardIssueCalendar()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				components.PillBadge(fmt.Sprintf("%d %s", len(dayKeys), locales.BoardScheduledDays()), p)
			})

			myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
				if len(dayKeys) == 0 && len(unscheduled) == 0 {
					components.EmptyCard(locales.BoardCalendarIsEmpty(), "", "", "", nil, p)
					return
				}
				for _, dk := range dayKeys {
					dayIssues := byDay[dk]
					myui.Column().Style(
						style.Width(style.Percent(100)),
						style.Padding(12),
						style.Gap(8),
						style.Radius(components.DefaultRadii.LG),
						style.Background(p.Well),
					).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							components.Icon("calendar", 12.5, p.Accent)
							myui.Text(dk).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							ui.CountPill(len(dayIssues), p)
						})
						for _, iss := range dayIssues {
							issID := iss.Id
							border := p.ShellBorder
							if issID == selectedID || pg.isBoardIssueFocused(issID) {
								border = p.Accent
							}
							myui.ButtonBase().Label("cal-item-"+issID).Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Padding(8, 10, 8, 10),
								style.Gap(8),
								style.Align(style.Center),
								style.Radius(components.DefaultRadii.LG),
								style.Background(p.Card),
								style.BorderWidth(1),
								style.BorderColor(border),
								style.Cursor(style.CursorPointer),
							).OnClick(func() {
								pg.SelectIssue(s, issID)
							}).Children(func() {
								bizboard.StatusMark(string(normalizeBoardStatus(iss.Status)), 13, p)
								myui.Textf("#%d %s", iss.Number, iss.Title).Style(
									style.Grow(1),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
									components.AgentAvatar(*iss.AssignedAgent, "worker", 18, p)
								}
							})
						}
					})
				}
				if len(unscheduled) > 0 {
					myui.Textf("%s (%d)", locales.BoardUnscheduledIssues(), len(unscheduled)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Muted),
					)
				}
			})
		})
}
