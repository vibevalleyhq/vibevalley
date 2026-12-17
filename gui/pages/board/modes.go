package board

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type boardListRowKind uint8

const (
	boardListRowEmpty boardListRowKind = iota
	boardListRowGroupHeader
	boardListRowIssue
	boardListRowOlderLink
)

type boardListRow struct {
	key        string
	kind       boardListRowKind
	groupKey   string
	groupTitle string
	status     protocol.IssueStatus
	totalCount int
	issue      *protocol.Issue
	board      *protocol.BoardSlice
	look       bizboard.BoardLook
	rowH       float32
	selected   bool
	isFirst    bool
	isLast     bool
	hidden     int
	totalHint  string
	canToggle  bool
	sig        boardListRowSig
}

type boardListRowSig struct {
	key        string
	kind       boardListRowKind
	groupTitle string
	status     protocol.IssueStatus
	totalCount int
	rowH       float32
	selected   bool
	isFirst    bool
	isLast     bool
	hidden     int
	totalHint  string
	canToggle  bool
	issueSig   boardLaneRowSig
}

func boardListRowEqual(a, b boardListRow) bool {
	return a.sig == b.sig
}

func (pg *Page) buildBoardListRows(s *shell.Shell, ex *boardExtraState) []boardListRow {
	snap := pg.snapshotBoardRender(s, ex)
	issues, issueByID := pg.effectiveBoardSnap(s, snap.board)
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ps := ensureBoardParityLocked(ex)
	cfg := ext.displayConfig
	pulse := ext.pulseFilter
	look := ps.look
	showOlder := make(map[protocol.IssueStatus]bool, len(ps.showOlderClosed))
	maps.Copy(showOlder, ps.showOlderClosed)
	pg.extraMu.Unlock()

	unfiltered := pg.isBoardUnfiltered(cfg, pulse, look)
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

	if len(issues) == 0 {
		k := "empty"
		return []boardListRow{{
			key:  k,
			kind: boardListRowEmpty,
			sig:  boardListRowSig{key: k, kind: boardListRowEmpty},
		}}
	}

	rows := make([]boardListRow, 0, len(issues)+len(groups)*2)
	for _, grp := range groups {
		colIssues := grp.Issues
		inGroup := len(colIssues)
		if inGroup == 0 {
			continue
		}
		displayTotal := inGroup
		if grp.Status != "" {
			displayTotal = laneDisplayTotal(snap.board, grp.Status, inGroup, unfiltered)
		}
		hiddenOlder := 0
		if grp.Status != "" && isClosedIssueStatus(grp.Status) && inGroup > olderClosedVisibleLimit && !showOlder[grp.Status] {
			hiddenOlder = inGroup - olderClosedVisibleLimit
			colIssues = colIssues[:olderClosedVisibleLimit]
		}

		hdrKey := "group:" + grp.Key
		rows = append(rows, boardListRow{
			key:        hdrKey,
			kind:       boardListRowGroupHeader,
			groupKey:   grp.Key,
			groupTitle: grp.Title,
			status:     grp.Status,
			totalCount: displayTotal,
			sig: boardListRowSig{
				key:        hdrKey,
				kind:       boardListRowGroupHeader,
				groupTitle: grp.Title,
				status:     grp.Status,
				totalCount: displayTotal,
			},
		})

		for i := range colIssues {
			issCopy := colIssues[i]
			k := "issue:" + grp.Key + ":" + string(issCopy.Id)
			sel := issCopy.Id == snap.selectedID || pg.isBoardIssueFocused(issCopy.Id)
			isFirst := i == 0
			isLast := i == len(colIssues)-1
			issSig := buildIssueRowSig(issCopy, snap.board, issueByID, look)
			rows = append(rows, boardListRow{
				key:      k,
				kind:     boardListRowIssue,
				issue:    &issCopy,
				board:    snap.board,
				look:     look,
				rowH:     rowH,
				selected: sel,
				isFirst:  isFirst,
				isLast:   isLast,
				sig: boardListRowSig{
					key:      k,
					kind:     boardListRowIssue,
					rowH:     rowH,
					selected: sel,
					isFirst:  isFirst,
					isLast:   isLast,
					issueSig: issSig,
				},
			})
		}

		totalHint := ""
		if grp.Status != "" && isClosedIssueStatus(grp.Status) {
			totalHint = closedTotalHint(s, inGroup, displayTotal)
		}
		canToggleOlder := grp.Status != "" && isClosedIssueStatus(grp.Status) && (hiddenOlder > 0 || (showOlder[grp.Status] && inGroup > olderClosedVisibleLimit))
		if canToggleOlder || totalHint != "" {
			okKey := "older:" + grp.Key
			rows = append(rows, boardListRow{
				key:       okKey,
				kind:      boardListRowOlderLink,
				status:    grp.Status,
				hidden:    hiddenOlder,
				totalHint: totalHint,
				canToggle: canToggleOlder,
				sig: boardListRowSig{
					key:       okKey,
					kind:      boardListRowOlderLink,
					status:    grp.Status,
					hidden:    hiddenOlder,
					totalHint: totalHint,
					canToggle: canToggleOlder,
				},
			})
		}
	}
	return rows
}

func (pg *Page) renderBoardListPersistent(s *shell.Shell, p design.Palette, ex *boardExtraState) {
	rowsMemo := myui.NewMemoFunc(func() []boardListRow {
		return pg.buildBoardListRows(s, ex)
	}, func(a, b []boardListRow) bool {
		return slices.EqualFunc(a, b, boardListRowEqual)
	})

	listEl := myui.List(rowsMemo, func(r boardListRow) string {
		return r.key
	}, func(r boardListRow, _ myui.ListRow) {
		switch r.kind {
		case boardListRowEmpty:
			design.EmptyCard(
				locales.BoardNoMatchingIssues(),
				locales.BoardAdjustSearchOrFilters(),
				"", "", nil,
				p,
			)
		case boardListRowGroupHeader:
			myui.Row().
				Label("list-group-"+r.groupKey).
				Style(
					style.Width(style.Percent(100)),
					style.Align(style.Center),
					style.Gap(6),
					style.Padding(12, 4, 6, 4),
				).
				Children(func() {
					if r.status != "" {
						bizboard.StatusMark(string(r.status), 14, p)
					}
					myui.Text(r.groupTitle).Style(
						design.FontSans(),
						style.FontSize(12),
						style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Ink),
					)
					design.CountPill(strconv.Itoa(r.totalCount), false, p)
				})
		case boardListRowIssue:
			if r.issue == nil {
				return
			}
			iss := *r.issue
			issID := iss.Id
			bg := p.Card
			if r.selected {
				bg = p.Selected
			}
			dt := issueCompactDate(iss, r.board)
			myui.Box().Style(style.Width(style.Percent(100)), style.PaddingBottom(3)).Children(func() {
				myui.ButtonBase().
					Label("list-row-"+issID).
					Style(
						style.Direction(style.Horizontal),
						style.Width(style.Percent(100)),
						style.Height(r.rowH),
						style.PaddingX(12),
						style.Gap(10),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.MD),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(p.ShellBorder),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						pg.SelectIssue(s, issID)
					}).
					Children(func() {
						if r.look.Fields.Shown("priority") {
							design.PriorityBars(string(iss.Priority), p)
						}
						if r.look.Fields.Shown("number") {
							myui.Textf("#%d", iss.Number).Style(
								style.Width(36),
								design.FontMono(),
								style.FontSize(11),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						}
						myui.Text(iss.Title).Style(
							style.Grow(1),
							style.MinWidth(0),
							design.FontSans(),
							style.FontSize(13),
							style.FontWeight(design.FontWeightRegular),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						if r.look.Fields.Shown("repo") && iss.Repo != nil && *iss.Repo != "" {
							design.Tag(*iss.Repo, design.TagToneNeutral, p)
						}
						if r.look.Fields.Shown("progress") && iss.Acceptance != nil && iss.Acceptance.Total > 0 {
							design.ProgressRing(int(iss.Acceptance.Passed+iss.Acceptance.NotApplicable), int(iss.Acceptance.Total), p)
						}
						if r.look.Fields.Shown("dates") && dt != "" {
							myui.Text(dt).Style(
								design.FontMono(),
								style.FontSize(11),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						}
						if r.look.Fields.Shown("agent") && iss.Owner != nil && iss.Owner.Id != "" {
							role := "worker"
							if iss.Owner.Kind == protocol.ActorRefKindUser {
								role = "user"
							}
							design.AgentAvatar(iss.Owner.Id, role, 20, p)
						}
					})
			})
		case boardListRowOlderLink:
			grpStatus := r.status
			var onClick func()
			if r.canToggle {
				onClick = func() {
					pg.extraMu.Lock()
					pSt := ensureBoardParityLocked(ex)
					pSt.showOlderClosed[grpStatus] = !pSt.showOlderClosed[grpStatus]
					pg.extraMu.Unlock()
					ex.bumpChrome(s)
				}
			}
			myui.Box().Style(style.Width(style.Percent(100)), style.PaddingY(6)).Children(func() {
				bizboard.OlderLink(p, bizboard.OlderLinkProps{
					Hidden:    r.hidden,
					TotalHint: r.totalHint,
					OnClick:   onClick,
				})
			})
		}
	}).
		EstimatedRowHeight(40).
		Overscan(6).
		Style(
			style.Grow(1),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
		)
	listEl.Element.TrackScroll(s.ScrollState("board:list"))
}

func (pg *Page) renderBoardSchedule(
	s *shell.Shell,
	p design.Palette,
	board *protocol.BoardSlice,
	_ []protocol.Issue,
	selectedID protocol.IssueId,
) {
	pg.renderBoardTimelineGantt(s, p, board, selectedID)
}

func (pg *Page) renderBoardCalendar(
	s *shell.Shell,
	p design.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
) {
	pg.renderBoardCalendarGrid(s, p, pg.ensureExtra(), board, issues, selectedID)
}

func computePulseCounts(issues []protocol.Issue, nowMs int64) bizboard.PulseCounts {
	var c bizboard.PulseCounts
	c.All = len(issues)
	for _, iss := range issues {
		st := normalizeBoardStatus(iss.Status)
		if st == protocol.IssueStatusTodo || st == protocol.IssueStatusInProgress || st == protocol.IssueStatusInReview {
			c.Active++
		}
		if len(iss.BlockedBy) > 0 || iss.Stage.State == protocol.IssueStageKindStuck {
			c.Blocked++
		}
		if st == protocol.IssueStatusInReview {
			c.InReview++
		}
		if iss.DueAt != nil && int64(*iss.DueAt) > 0 && int64(*iss.DueAt) < nowMs && !isClosedIssueStatus(st) {
			c.Overdue++
		}
		if st == protocol.IssueStatusBacklog {
			c.Triage++
		}
	}
	return c
}

func filterIssuesByPulse(issues []protocol.Issue, pulse bizboard.PulseFilter, nowMs int64) []protocol.Issue {
	if pulse == "" || pulse == bizboard.PulseAll {
		return issues
	}
	out := make([]protocol.Issue, 0, len(issues))
	for _, iss := range issues {
		st := normalizeBoardStatus(iss.Status)
		switch pulse {
		case bizboard.PulseBlocked:
			if len(iss.BlockedBy) > 0 || iss.Stage.State == protocol.IssueStageKindStuck {
				out = append(out, iss)
			}
		case bizboard.PulseInReview:
			if st == protocol.IssueStatusInReview {
				out = append(out, iss)
			}
		case bizboard.PulseOverdue:
			if iss.DueAt != nil && int64(*iss.DueAt) > 0 && int64(*iss.DueAt) < nowMs && !isClosedIssueStatus(st) {
				out = append(out, iss)
			}
		default:
			out = append(out, iss)
		}
	}
	return out
}

func applyDisplayFilters(issues []protocol.Issue, cfg bizboard.DisplayConfig, pulse bizboard.PulseFilter, nowMs int64) []protocol.Issue {
	filtered := filterIssuesByPulse(issues, pulse, nowMs)
	if cfg.Hierarchy != "root" && cfg.ShowClosed {
		return filtered
	}
	out := make([]protocol.Issue, 0, len(filtered))
	for _, iss := range filtered {
		if cfg.Hierarchy == "root" && iss.Parent != nil && *iss.Parent != "" {
			continue
		}
		if !cfg.ShowClosed && isClosedIssueStatus(iss.Status) {
			continue
		}
		out = append(out, iss)
	}
	return out
}

type boardIssueGroup struct {
	Key    string
	Title  string
	Status protocol.IssueStatus
	Issues []protocol.Issue
}

func groupBoardIssues(s *shell.Shell, issues []protocol.Issue, groupBy string) []boardIssueGroup {
	switch groupBy {
	case "priority":
		order := []protocol.Priority{protocol.PriorityUrgent, protocol.PriorityHigh, protocol.PriorityMedium, protocol.PriorityLow}
		byKey := make(map[protocol.Priority][]protocol.Issue, len(order))
		for _, iss := range issues {
			pr := iss.Priority
			if pr == "" {
				pr = protocol.PriorityMedium
			}
			byKey[pr] = append(byKey[pr], iss)
		}
		groups := make([]boardIssueGroup, 0, len(order))
		for _, pr := range order {
			groups = append(groups, boardIssueGroup{
				Key:    string(pr),
				Title:  strings.ToUpper(string(pr)),
				Issues: byKey[pr],
			})
		}
		return groups
	case "repo":
		byKey := make(map[string][]protocol.Issue)
		var keys []string
		for _, iss := range issues {
			rk := s.Text("未指定仓库", "No Repo")
			if iss.Repo != nil && strings.TrimSpace(*iss.Repo) != "" {
				rk = strings.TrimSpace(*iss.Repo)
			}
			if _, ok := byKey[rk]; !ok {
				keys = append(keys, rk)
			}
			byKey[rk] = append(byKey[rk], iss)
		}
		slices.Sort(keys)
		groups := make([]boardIssueGroup, 0, len(keys))
		for _, k := range keys {
			groups = append(groups, boardIssueGroup{Key: k, Title: k, Issues: byKey[k]})
		}
		return groups
	case "assignee":
		byKey := make(map[string][]protocol.Issue)
		var keys []string
		for _, iss := range issues {
			ak := s.Text("未分配", "Unassigned")
			if iss.Owner != nil && strings.TrimSpace(iss.Owner.Id) != "" {
				ak = strings.TrimSpace(iss.Owner.Id)
			}
			if _, ok := byKey[ak]; !ok {
				keys = append(keys, ak)
			}
			byKey[ak] = append(byKey[ak], iss)
		}
		slices.Sort(keys)
		groups := make([]boardIssueGroup, 0, len(keys))
		for _, k := range keys {
			groups = append(groups, boardIssueGroup{Key: k, Title: k, Issues: byKey[k]})
		}
		return groups
	default:
		bySt := make(map[protocol.IssueStatus][]protocol.Issue, len(boardColumns))
		for _, iss := range issues {
			st := normalizeBoardStatus(iss.Status)
			bySt[st] = append(bySt[st], iss)
		}
		groups := make([]boardIssueGroup, 0, len(boardColumns))
		for _, col := range boardColumns {
			groups = append(groups, boardIssueGroup{
				Key:    string(col.Status),
				Title:  boardColumnTitle(s, col),
				Status: col.Status,
				Issues: bySt[col.Status],
			})
		}
		return groups
	}
}

func (pg *Page) renderBoardCalendarGrid(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
) {
	issues, _ = pg.effectiveBoardSnap(s, board)
	now := myui.Current().Now()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	if ext.calendarYear == 0 || ext.calendarMonth == 0 {
		ext.calendarYear, ext.calendarMonth = now.Year(), now.Month()
	}
	year := ext.calendarYear
	month := ext.calendarMonth
	cfg := ext.displayConfig
	pulse := ext.pulseFilter
	pg.extraMu.Unlock()

	issues = applyDisplayFilters(issues, cfg, pulse, now.UnixMilli())

	calIssues := make([]bizboard.CalendarIssue, 0, len(issues))
	for _, iss := range issues {
		var startPtr, duePtr *int64
		if iss.StartAt != nil && int64(*iss.StartAt) > 0 {
			v := int64(*iss.StartAt)
			startPtr = &v
		}
		if iss.DueAt != nil && int64(*iss.DueAt) > 0 {
			v := int64(*iss.DueAt)
			duePtr = &v
		}
		if startPtr == nil && duePtr == nil && board != nil {
			if summary, ok := board.BoardSummary.ByIssue[iss.Id]; ok && summary.Schedule != nil {
				if summary.Schedule.StartMs > 0 {
					v := summary.Schedule.StartMs
					startPtr = &v
				}
				if summary.Schedule.EndMs > 0 {
					v := summary.Schedule.EndMs
					duePtr = &v
				}
			}
		}
		calIssues = append(calIssues, bizboard.CalendarIssue{
			ID:       string(iss.Id),
			Number:   iss.Number,
			Title:    iss.Title,
			Status:   string(normalizeBoardStatus(iss.Status)),
			Priority: string(iss.Priority),
			StartMs:  startPtr,
			DueMs:    duePtr,
		})
	}

	bizboard.IssueCalendarGrid(p, bizboard.IssueCalendarGridProps{
		Year:       year,
		Month:      month,
		TodayMs:    bizboard.CalendarDayMs(now),
		Issues:     calIssues,
		SelectedID: string(selectedID),
		OnPrevMonth: func() {
			pg.shiftCalendarMonth(s, -1)
		},
		OnToday: func() {
			today := myui.Current().Now()
			pg.extraMu.Lock()
			e := ensureBoardExtLocked(ex)
			e.calendarYear, e.calendarMonth = today.Year(), today.Month()
			pg.extraMu.Unlock()
			ex.bumpChrome(s)
		},
		OnNextMonth: func() {
			pg.shiftCalendarMonth(s, 1)
		},
		OnOpenIssue: func(id string) {
			pg.SelectIssue(s, protocol.IssueId(id))
		},
	})
}

func (pg *Page) shiftCalendarMonth(s *shell.Shell, delta int) {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	e := ensureBoardExtLocked(ex)
	if e.calendarYear == 0 || e.calendarMonth == 0 {
		now := time.Now()
		e.calendarYear = now.Year()
		e.calendarMonth = now.Month()
	}
	t := time.Date(e.calendarYear, e.calendarMonth, 1, 0, 0, 0, 0, time.UTC).AddDate(0, delta, 0)
	e.calendarYear = t.Year()
	e.calendarMonth = t.Month()
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

func (pg *Page) renderBoardGuardModals(s *shell.Shell, p design.Palette, ex *boardExtraState) {
	myui.Dynamic(func() {
		_ = ex.chromeRev.Get()
		pg.extraMu.Lock()
		ext := ensureBoardExtLocked(ex)
		reopen := ext.reopen
		impact := ext.impactPreview
		pg.extraMu.Unlock()

		if reopen.Open {
			myui.Box().Label("board-reopen-dialog").Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.ZIndex(620), style.Align(style.Center), style.Justify(style.Center), style.Background(p.Scrim),
			).Children(func() {
				myui.Box().Style(
					style.Width(420), style.Padding(16), style.Radius(design.DefaultRadii.XL),
					style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
				).Children(func() {
					bizboard.ReopenDialogBody(p, bizboard.ReopenDialogBodyProps{
						IssueTitle: reopen.IssueTitle,
						OnConfirm: func(reason string) {
							pg.ConfirmReopenIssue(s, reason)
						},
						OnCancel: func() {
							pg.extraMu.Lock()
							ensureBoardExtLocked(ex).reopen = boardReopenState{}
							pg.extraMu.Unlock()
							ex.bumpChrome(s)
						},
					})
				})
			})
		}

		if impact.Open {
			myui.Box().Label("board-impact-preview-dialog").Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.ZIndex(630), style.Align(style.Center), style.Justify(style.Center), style.Background(p.Scrim),
			).Children(func() {
				myui.Box().Style(style.Width(420)).Children(func() {
					confirmLabel := impact.ConfirmLabel
					if confirmLabel == "" {
						confirmLabel = s.Text("确认", "Confirm")
					}
					bizboard.ImpactPreviewCard(p, bizboard.ImpactPreviewCardProps{
						Title:        impact.Title,
						Preview:      impact.Preview,
						Danger:       impact.Danger,
						ConfirmLabel: confirmLabel,
						OnConfirm: func() {
							fn := impact.OnConfirm
							pg.extraMu.Lock()
							ensureBoardExtLocked(ex).impactPreview = boardImpactPreviewState{}
							pg.extraMu.Unlock()
							ex.bumpChrome(s)
							if fn != nil {
								fn()
							}
						},
						OnCancel: func() {
							pg.extraMu.Lock()
							ensureBoardExtLocked(ex).impactPreview = boardImpactPreviewState{}
							pg.extraMu.Unlock()
							ex.bumpChrome(s)
						},
					})
				})
			})
		}
	})
}

func (pg *Page) renderBoardTimelineGantt(
	s *shell.Shell,
	p design.Palette,
	board *protocol.BoardSlice,
	selectedID protocol.IssueId,
) {
	ex := pg.ensureExtra()
	issues, byID := pg.effectiveBoardSnap(s, board)
	now := myui.Current().Now()
	todayMs := bizboard.CalendarDayMs(now)

	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ps := ensureBoardParityLocked(ex)
	cfg := ext.displayConfig
	pulse := ext.pulseFilter
	look := ps.look
	scale := ps.timelineScale
	showUnsched := ps.timelineShowUnscheduled
	scroll := ps.timelineScroll
	collapsed := make(map[string]bool, len(ps.timelineCollapsed))
	for k, v := range ps.timelineCollapsed {
		if v {
			collapsed[k] = true
		}
	}
	pg.extraMu.Unlock()

	issues = applyDisplayFilters(issues, cfg, pulse, now.UnixMilli())
	issues = applyBoardLookFiltersAndOrder(issues, look)
	rows, unscheduled := buildTimelineRowsAndUnscheduled(board, issues, byID, todayMs)

	myui.Column().
		Label("board-timeline-gantt").
		Style(style.Width(style.Percent(100)), style.Grow(1), style.MinHeight(0)).
		Children(func() {
			bizboard.IssueTimelineView(p, bizboard.TimelineProps{
				Rows:            rows,
				Unscheduled:     unscheduled,
				TodayMs:         todayMs,
				Scale:           scale,
				ShowUnscheduled: showUnsched,
				Collapsed:       collapsed,
				Compact:         look.Density == "compact",
				SelectedID:      string(selectedID),
				Scroll:          scroll,
				VerticalScroll:  s.ScrollState("board:timeline:y"),
				DrawerScroll:    s.ScrollState("board:timeline:drawer"),
				OnOpen: func(id string) {
					pg.SelectIssue(s, protocol.IssueId(id))
				},
				OnReschedule: func(id string, startMs, endMs *int64) {
					_ = pg.UpdateIssueDates(s, protocol.IssueId(id), startMs, endMs, startMs != nil, endMs != nil)
				},
				OnToggleCollapse: func(id string) {
					pg.ToggleTimelineCollapse(s, id)
				},
				OnScheduleToday: func(id string, startMs, dueMs int64) {
					st, du := startMs, dueMs
					_ = pg.UpdateIssueDates(s, protocol.IssueId(id), &st, &du, true, true)
				},
				OnChangeScale: func(next bizboard.TimelineScale) {
					pg.SetTimelineScale(s, next)
				},
				OnChangeFilter: func(show bool) {
					pg.SetTimelineShowUnscheduled(s, show)
				},
			})
		})
}

func buildTimelineRowsAndUnscheduled(
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	byID map[protocol.IssueId]protocol.Issue,
	todayMs int64,
) ([]bizboard.TimelineRow, []bizboard.TimelineUnscheduledItem) {
	inSet := make(map[protocol.IssueId]protocol.Issue, len(issues))
	children := make(map[protocol.IssueId][]protocol.Issue)
	for _, iss := range issues {
		inSet[iss.Id] = iss
	}
	var roots []protocol.Issue
	for _, iss := range issues {
		if iss.Parent != nil && *iss.Parent != "" {
			if _, ok := inSet[*iss.Parent]; ok {
				children[*iss.Parent] = append(children[*iss.Parent], iss)
				continue
			}
		}
		roots = append(roots, iss)
	}

	spanByID := make(map[protocol.IssueId]*bizboard.TimelineSpan, len(issues))
	for _, iss := range issues {
		spanByID[iss.Id] = resolveIssueTimelineSpan(board, iss, todayMs)
	}
	// Roll up child spans into parents that have no explicit span.
	for _, iss := range issues {
		if spanByID[iss.Id] != nil || len(children[iss.Id]) == 0 {
			continue
		}
		var minS, maxE int64
		for _, ch := range children[iss.Id] {
			sp := spanByID[ch.Id]
			if sp == nil {
				continue
			}
			if minS == 0 || sp.StartMs < minS {
				minS = sp.StartMs
			}
			if sp.EndMs > maxE {
				maxE = sp.EndMs
			}
		}
		if minS > 0 && maxE >= minS {
			dur := max(int64(1), int64(bizboard.TimelineDaysFrom(minS, maxE))+1)
			spanByID[iss.Id] = &bizboard.TimelineSpan{
				StartMs:      minS,
				EndMs:        maxE,
				DurationDays: dur,
				RolledUp:     true,
				Overdue:      maxE < todayMs && !isClosedIssueStatus(iss.Status),
			}
		}
	}

	var rows []bizboard.TimelineRow
	var unscheduled []bizboard.TimelineUnscheduledItem
	var walk func(iss protocol.Issue, depth int)
	walk = func(iss protocol.Issue, depth int) {
		sp := spanByID[iss.Id]
		kids := children[iss.Id]
		if sp != nil {
			ownerName, ownerKind := timelineOwnerOf(iss)
			blockers := make([]bizboard.TimelineBlocker, 0, len(iss.BlockedBy))
			for _, bid := range iss.BlockedBy {
				tb := bizboard.TimelineBlocker{ID: string(bid), Title: string(bid), Active: true}
				if bIss, ok := byID[bid]; ok {
					tb.Number = bIss.Number
					tb.Title = bIss.Title
					tb.Active = !isClosedIssueStatus(bIss.Status)
				}
				blockers = append(blockers, tb)
			}
			rows = append(rows, bizboard.TimelineRow{
				ID:         string(iss.Id),
				Number:     iss.Number,
				Title:      iss.Title,
				Status:     string(normalizeBoardStatus(iss.Status)),
				Priority:   string(iss.Priority),
				OwnerName:  ownerName,
				OwnerKind:  ownerKind,
				Span:       *sp,
				Depth:      depth,
				IsParent:   len(kids) > 0,
				ChildCount: len(kids),
				BlockedBy:  blockers,
			})
		} else {
			unscheduled = append(unscheduled, bizboard.TimelineUnscheduledItem{
				ID:     string(iss.Id),
				Number: iss.Number,
				Title:  iss.Title,
				Status: string(normalizeBoardStatus(iss.Status)),
			})
		}
		for _, ch := range kids {
			walk(ch, depth+1)
		}
	}
	for _, r := range roots {
		walk(r, 0)
	}
	return rows, unscheduled
}

func resolveIssueTimelineSpan(board *protocol.BoardSlice, iss protocol.Issue, todayMs int64) *bizboard.TimelineSpan {
	if board != nil {
		if bi, ok := board.BoardSummary.ByIssue[iss.Id]; ok && bi.Schedule != nil && bi.Schedule.StartMs > 0 {
			sc := bi.Schedule
			return &bizboard.TimelineSpan{
				StartMs:          core.UtcDayStart(sc.StartMs),
				EndMs:            core.UtcDayStart(sc.EndMs),
				DurationDays:     max(int64(1), sc.DurationDays),
				HasExplicitStart: sc.HasExplicitStart,
				HasExplicitDue:   sc.HasExplicitDue,
				RolledUp:         sc.RolledUp,
				Overdue:          sc.Overdue,
			}
		}
	}
	hasStart := iss.StartAt != nil && int64(*iss.StartAt) > 0
	hasDue := iss.DueAt != nil && int64(*iss.DueAt) > 0
	if !hasStart && !hasDue {
		return nil
	}
	var startMs, endMs int64
	if hasStart {
		startMs = core.UtcDayStart(int64(*iss.StartAt))
	}
	if hasDue {
		endMs = core.UtcDayStart(int64(*iss.DueAt))
	}
	if !hasStart {
		startMs = endMs
	}
	if !hasDue {
		endMs = startMs + 2*int64(protocol.DayMs)
	}
	if endMs < startMs {
		endMs = startMs
	}
	dur := max(int64(1), int64(bizboard.TimelineDaysFrom(startMs, endMs))+1)
	return &bizboard.TimelineSpan{
		StartMs:          startMs,
		EndMs:            endMs,
		DurationDays:     dur,
		HasExplicitStart: hasStart,
		HasExplicitDue:   hasDue,
		Overdue:          endMs < todayMs && !isClosedIssueStatus(iss.Status),
	}
}

func timelineOwnerOf(iss protocol.Issue) (string, string) {
	if iss.Owner != nil && strings.TrimSpace(iss.Owner.Id) != "" {
		return strings.TrimSpace(iss.Owner.Id), string(iss.Owner.Kind)
	}
	return "", ""
}
