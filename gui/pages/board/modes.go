package board

import (
	"maps"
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
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ps := ensureBoardParityLocked(ex)
	cfg := ext.displayConfig
	pulse := ext.pulseFilter
	look := ps.look
	showOlder := make(map[protocol.IssueStatus]bool, len(ps.showOlderClosed))
	maps.Copy(showOlder, ps.showOlderClosed)
	pg.extraMu.Unlock()

	issues = applyDisplayFilters(issues, cfg, pulse, time.Now().UnixMilli())
	issues = applyBoardLookFiltersAndOrder(issues, look)

	groupKey := cfg.GroupBy
	if look.GroupBy == "none" && look.Grouping != "" && groupKey == "status" {
		switch look.Grouping {
		case "repo":
			groupKey = "repo"
		case "agent":
			groupKey = "assignee"
		case "none":
			groupKey = "none"
		}
	}
	var groups []boardIssueGroup
	if groupKey == "none" {
		groups = []boardIssueGroup{{Key: "all", Title: locales.CommonAll(), Issues: issues}}
	} else {
		groups = groupBoardIssues(s, issues, groupKey)
	}

	rowH := float32(40)
	if look.Density == "compact" {
		rowH = 32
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
		for _, grp := range groups {
			colIssues := grp.Issues
			if len(colIssues) == 0 {
				continue
			}
			hiddenOlder := 0
			totalInGroup := len(colIssues)
			if grp.Status != "" && isClosedIssueStatus(grp.Status) && len(colIssues) > olderClosedVisibleLimit && !showOlder[grp.Status] {
				hiddenOlder = len(colIssues) - olderClosedVisibleLimit
				colIssues = colIssues[:olderClosedVisibleLimit]
			}
			grpStatus := grp.Status
			myui.Column().Label("list-group-"+grp.Key).Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6), style.PaddingX(4)).Children(func() {
					if grp.Status != "" {
						bizboard.StatusMark(string(grp.Status), 14, p)
					}
					myui.Text(grp.Title).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
					ui.CountPill(totalInGroup, p)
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
								style.Height(rowH),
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
								if look.Fields.Shown("priority") {
									components.PriorityBars(string(iss.Priority), p)
								}
								if look.Fields.Shown("number") {
									myui.Textf("#%d", iss.Number).Style(
										style.Width(36),
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(11),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
								myui.Text(iss.Title).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if look.Fields.Shown("repo") && iss.Repo != nil && *iss.Repo != "" {
									ui.SoftChip(*iss.Repo, p.TagNeutralBg, p.TagNeutralBorder, p.Muted, "", p.Muted)
								}
								if look.Fields.Shown("progress") && iss.Acceptance != nil && iss.Acceptance.Total > 0 {
									components.ProgressRing(int(iss.Acceptance.Passed+iss.Acceptance.NotApplicable), int(iss.Acceptance.Total), p)
								}
								if look.Fields.Shown("dates") && dt != "" {
									myui.Text(dt).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(11),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
								if look.Fields.Shown("agent") && iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
									components.AgentAvatar(*iss.AssignedAgent, "worker", 20, p)
								}
							})
					}
					if len(colIssues) > 20 {
						listH := min(float32(len(colIssues))*rowH, 480)
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(listH)).Children(func() {
							widgets.VirtualList(p, widgets.VirtualListOptions[protocol.Issue, protocol.IssueId]{
								Items:     colIssues,
								Key:       func(it protocol.Issue) protocol.IssueId { return it.Id },
								RowHeight: rowH,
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
				if grpStatus != "" && isClosedIssueStatus(grpStatus) && (hiddenOlder > 0 || (showOlder[grpStatus] && totalInGroup > olderClosedVisibleLimit)) {
					bizboard.OlderLink(p, bizboard.OlderLinkProps{
						Hidden: hiddenOlder,
						OnClick: func() {
							pg.extraMu.Lock()
							pSt := ensureBoardParityLocked(ex)
							pSt.showOlderClosed[grpStatus] = !pSt.showOlderClosed[grpStatus]
							pg.extraMu.Unlock()
							ex.bumpChrome(s)
						},
					})
				}
			})
		}
		_ = issueByID
	})
}

func (pg *Page) renderBoardSchedule(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	_ []protocol.Issue,
	selectedID protocol.IssueId,
) {
	pg.renderBoardTimelineGantt(s, p, board, selectedID)
}

func (pg *Page) renderBoardCalendar(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
) {
	pg.renderBoardCalendarGrid(s, p, pg.ensureExtra(), board, issues, selectedID)
}
