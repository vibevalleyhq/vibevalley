package board

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/biz/board"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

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
		case bizboard.PulseActive:
			if st == protocol.IssueStatusTodo || st == protocol.IssueStatusInProgress || st == protocol.IssueStatusInReview {
				out = append(out, iss)
			}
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
		case bizboard.PulseTriage:
			if st == protocol.IssueStatusBacklog {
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
			rk := uxText(s, "未指定仓库", "No Repo")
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
			ak := uxText(s, "未分配", "Unassigned")
			if iss.Owner != nil && strings.TrimSpace(iss.Owner.Id) != "" {
				ak = strings.TrimSpace(iss.Owner.Id)
			} else if iss.AssignedAgent != nil && strings.TrimSpace(*iss.AssignedAgent) != "" {
				ak = strings.TrimSpace(*iss.AssignedAgent)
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

func (pg *Page) renderBoardPulseBar(s *shell.Shell, p components.Palette, ex *boardExtraState) {
	myui.Dynamic(func() {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.chromeRev.Get()
		var allIssues []protocol.Issue
		if s.Bridge != nil {
			if b := s.Bridge.Board(); b != nil {
				allIssues = pg.effectiveBoardIssues(b)
			}
		}
		pg.extraMu.Lock()
		activePulse := ensureBoardExtLocked(ex).pulseFilter
		pg.extraMu.Unlock()
		counts := computePulseCounts(allIssues, time.Now().UnixMilli())
		bizboard.PulseBar(p, bizboard.PulseBarProps{
			Active:            activePulse,
			Counts:            counts,
			ShowSuggestTriage: counts.Triage > 0,
			OnSelect: func(next bizboard.PulseFilter) {
				pg.SetPulseFilter(s, next)
			},
			OnSuggestTriage: func() {
				_ = pg.SuggestBoardTriage(s, "")
			},
		})
	})
}

func (pg *Page) renderBoardDisplayMenuBar(s *shell.Shell, p components.Palette, ex *boardExtraState) {
	myui.Dynamic(func() {
		_ = ex.chromeRev.Get()
		pg.extraMu.Lock()
		ext := ensureBoardExtLocked(ex)
		open := ext.displayMenuOpen
		cfg := ext.displayConfig
		pg.extraMu.Unlock()
		if !open {
			return
		}
		myui.Row().Label("board-display-menu-bar").Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.PaddingY(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).Children(func() {
			bizboard.DisplayMenu(p, bizboard.DisplayMenuProps{
				Config: cfg,
				OnChange: func(next bizboard.DisplayConfig) {
					pg.SetDisplayConfig(s, next)
				},
			})
		})
	})
}

func (pg *Page) renderBoardCalendarGrid(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
) {
	issues, _ = pg.effectiveBoardSnap(s, board)
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	year := ext.calendarYear
	month := ext.calendarMonth
	cfg := ext.displayConfig
	pulse := ext.pulseFilter
	pg.extraMu.Unlock()

	nowMs := time.Now().UnixMilli()
	if year == 0 || month == 0 {
		now := time.Now().UTC()
		year = now.Year()
		month = now.Month()
	}
	issues = applyDisplayFilters(issues, cfg, pulse, nowMs)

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
		TodayMs:    nowMs,
		Issues:     calIssues,
		SelectedID: string(selectedID),
		OnPrevMonth: func() {
			pg.shiftCalendarMonth(s, -1)
		},
		OnToday: func() {
			now := time.Now().UTC()
			pg.extraMu.Lock()
			e := ensureBoardExtLocked(ex)
			e.calendarYear = now.Year()
			e.calendarMonth = now.Month()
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
		now := time.Now().UTC()
		e.calendarYear = now.Year()
		e.calendarMonth = now.Month()
	}
	t := time.Date(e.calendarYear, e.calendarMonth, 1, 0, 0, 0, 0, time.UTC).AddDate(0, delta, 0)
	e.calendarYear = t.Year()
	e.calendarMonth = t.Month()
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

func (pg *Page) renderBoardGuardModals(s *shell.Shell, p components.Palette, ex *boardExtraState) {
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
					style.Width(420), style.Padding(16), style.Radius(components.DefaultRadii.XL),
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
						confirmLabel = uxText(s, "确认", "Confirm")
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
