package board

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
)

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
	if iss.AssignedAgent != nil && strings.TrimSpace(*iss.AssignedAgent) != "" {
		return strings.TrimSpace(*iss.AssignedAgent), "agent"
	}
	return "", ""
}
