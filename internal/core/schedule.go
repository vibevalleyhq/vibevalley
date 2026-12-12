package core

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// UtcDayStart normalizes any Unix millisecond timestamp to UTC midnight (00:00:00.000Z).
func UtcDayStart(ms int64) int64 {
	const dayMs = int64(protocol.DayMs)
	rem := ms % dayMs
	if rem < 0 {
		rem += dayMs
	}
	return ms - rem
}

// AddUtcDays shifts a UTC day-start timestamp by days.
func AddUtcDays(dayMs, days int64) int64 {
	return dayMs + days*int64(protocol.DayMs)
}

// UtcDayDiff returns the signed integer day distance from startMs to endMs on UTC day boundaries.
func UtcDayDiff(startMs, endMs int64) int64 {
	return (UtcDayStart(endMs) - UtcDayStart(startMs)) / int64(protocol.DayMs)
}

func positiveJsTimestamp(value *protocol.JsNumber) (int64, bool) {
	if value == nil {
		return 0, false
	}
	f := value.Get()
	if math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0, false
	}
	return int64(math.Floor(f)), true
}

func positiveI64Timestamp(value *int64) (int64, bool) {
	if value == nil || *value <= 0 {
		return 0, false
	}
	return *value, true
}

func schedulePriorityWeight(p protocol.Priority) uint8 {
	switch p {
	case protocol.PriorityUrgent:
		return 0
	case protocol.PriorityHigh:
		return 1
	case protocol.PriorityMedium:
		return 2
	case protocol.PriorityLow:
		return 3
	default:
		return 4
	}
}

type rawScheduleBounds struct {
	hasStart         bool
	startMs          int64
	hasEnd           bool
	endMs            int64
	hasExplicitStart bool
	hasExplicitDue   bool
	rolledUp         bool
}

func resolveScheduleBounds(
	issue *protocol.Issue,
	childrenByParent map[string][]*protocol.Issue,
	resolved map[string]rawScheduleBounds,
	visiting map[string]struct{},
) rawScheduleBounds {
	if cached, ok := resolved[issue.Id]; ok {
		return cached
	}
	if _, cycle := visiting[issue.Id]; cycle {
		return rawScheduleBounds{}
	}
	visiting[issue.Id] = struct{}{}

	explicitStart, hasExplicitStart := positiveJsTimestamp(issue.StartAt)
	explicitDue, hasExplicitDue := positiveJsTimestamp(issue.DueAt)
	hasStart := hasExplicitStart
	var startMs int64
	if hasStart {
		startMs = UtcDayStart(explicitStart)
	}
	hasEnd := hasExplicitDue
	var endMs int64
	if hasEnd {
		endMs = UtcDayStart(explicitDue)
	}
	rolledUp := false

	if children := childrenByParent[issue.Id]; len(children) > 0 && (!hasStart || !hasEnd) {
		var hasMinStart bool
		var minChildStart int64
		var hasMaxDue bool
		var maxChildDue int64
		for _, child := range children {
			cb := resolveScheduleBounds(child, childrenByParent, resolved, visiting)
			cHasStart := cb.hasStart || cb.hasEnd
			var cStart int64
			if cb.hasStart {
				cStart = cb.startMs
			} else if cb.hasEnd {
				cStart = cb.endMs
			}
			cHasEnd := cb.hasEnd || cb.hasStart
			var cEnd int64
			if cb.hasEnd {
				cEnd = cb.endMs
			} else if cb.hasStart {
				cEnd = cb.startMs
			}
			if cHasStart && (!hasMinStart || cStart < minChildStart) {
				minChildStart = cStart
				hasMinStart = true
			}
			if cHasEnd && (!hasMaxDue || cEnd > maxChildDue) {
				maxChildDue = cEnd
				hasMaxDue = true
			}
		}
		if !hasStart && hasMinStart {
			startMs = minChildStart
			hasStart = true
			rolledUp = true
		}
		if !hasEnd && hasMaxDue {
			endMs = maxChildDue
			hasEnd = true
			rolledUp = true
		}
	}

	delete(visiting, issue.Id)
	out := rawScheduleBounds{
		hasStart:         hasStart,
		startMs:          startMs,
		hasEnd:           hasEnd,
		endMs:            endMs,
		hasExplicitStart: hasExplicitStart,
		hasExplicitDue:   hasExplicitDue,
		rolledUp:         rolledUp,
	}
	resolved[issue.Id] = out
	return out
}

// ComputeIssueSpans computes normalized schedule bounds for every issue, rolling up
// child start/due bounds onto parents missing explicit dates.
func ComputeIssueSpans(issues []protocol.Issue, nowMs int64) map[string]protocol.IssueScheduleSpan {
	childrenByParent := make(map[string][]*protocol.Issue)
	for i := range issues {
		iss := &issues[i]
		if iss.Parent != nil {
			childrenByParent[*iss.Parent] = append(childrenByParent[*iss.Parent], iss)
		}
	}

	todayDayMs := UtcDayStart(nowMs)
	resolved := make(map[string]rawScheduleBounds, len(issues))
	visiting := make(map[string]struct{})
	for i := range issues {
		resolveScheduleBounds(&issues[i], childrenByParent, resolved, visiting)
	}

	spans := make(map[string]protocol.IssueScheduleSpan)
	for i := range issues {
		iss := &issues[i]
		b, ok := resolved[iss.Id]
		if !ok || (!b.hasStart && !b.hasEnd) {
			continue
		}

		var startMs, endMs int64
		switch {
		case b.hasStart && b.hasEnd:
			startMs = b.startMs
			endMs = max(b.endMs, b.startMs)
		case b.hasStart:
			startMs = b.startMs
			endMs = b.startMs
			if closed, ok := positiveI64Timestamp(iss.ClosedAt); ok {
				if cd := UtcDayStart(closed); cd >= startMs {
					endMs = cd
				}
			}
		default:
			startMs = b.endMs
			endMs = b.endMs
		}

		durationDays := max(UtcDayDiff(startMs, endMs)+1, 1)
		hasDueBasis := b.hasEnd || b.hasExplicitDue
		dueBasis := endMs
		if b.hasEnd {
			dueBasis = b.endMs
		}
		overdue := !iss.Status.IsClosed() && hasDueBasis && dueBasis < todayDayMs

		spans[iss.Id] = protocol.IssueScheduleSpan{
			StartMs:          startMs,
			EndMs:            endMs,
			DurationDays:     durationDays,
			HasExplicitStart: b.hasExplicitStart,
			HasExplicitDue:   b.hasExplicitDue,
			RolledUp:         b.rolledUp,
			Overdue:          overdue,
		}
	}
	return spans
}

func compareScheduledIssues(a, b *protocol.Issue, spans map[string]protocol.IssueScheduleSpan) int {
	sa := spans[a.Id]
	sb := spans[b.Id]
	if c := cmp.Compare(sa.StartMs, sb.StartMs); c != 0 {
		return c
	}
	if c := cmp.Compare(sa.EndMs, sb.EndMs); c != 0 {
		return c
	}
	if c := cmp.Compare(schedulePriorityWeight(a.Priority), schedulePriorityWeight(b.Priority)); c != 0 {
		return c
	}
	return cmp.Compare(a.Number, b.Number)
}

func emitScheduleHierarchical(
	issue *protocol.Issue,
	depth int64,
	spans map[string]protocol.IssueScheduleSpan,
	childrenMap map[string][]*protocol.Issue,
	totalChildCounts map[string]int,
	emitted map[string]struct{},
	ordered *[]protocol.BoardScheduleEntry,
) {
	if _, seen := emitted[issue.Id]; seen {
		return
	}
	emitted[issue.Id] = struct{}{}
	span, ok := spans[issue.Id]
	if !ok {
		return
	}
	children := childrenMap[issue.Id]
	totalChildren := max(len(children), totalChildCounts[issue.Id])
	*ordered = append(*ordered, protocol.BoardScheduleEntry{
		IssueId:    issue.Id,
		Span:       span,
		Depth:      depth,
		IsParent:   totalChildren > 0,
		ChildCount: int64(totalChildren),
	})
	nextDepth := min(depth+1, 3)
	for _, child := range children {
		emitScheduleHierarchical(child, nextDepth, spans, childrenMap, totalChildCounts, emitted, ordered)
	}
}

// ComputeBoardScheduleWithSpans computes hierarchically sorted scheduled entries,
// unscheduled issue IDs, and per-issue schedule spans for a board slice.
func ComputeBoardScheduleWithSpans(issues []protocol.Issue, nowMs int64) (protocol.BoardSchedule, map[string]protocol.IssueScheduleSpan) {
	todayDayMs := UtcDayStart(nowMs)
	spans := ComputeIssueSpans(issues, nowMs)

	totalChildCounts := make(map[string]int)
	for i := range issues {
		if issues[i].Parent != nil {
			totalChildCounts[*issues[i].Parent]++
		}
	}

	var withSpan []*protocol.Issue
	var unscheduled []*protocol.Issue
	presentIDs := make(map[string]struct{}, len(spans))
	for i := range issues {
		iss := &issues[i]
		if _, ok := spans[iss.Id]; ok {
			withSpan = append(withSpan, iss)
			presentIDs[iss.Id] = struct{}{}
		} else {
			unscheduled = append(unscheduled, iss)
		}
	}

	childrenMap := make(map[string][]*protocol.Issue)
	var roots []*protocol.Issue
	for _, iss := range withSpan {
		if iss.Parent != nil && *iss.Parent != iss.Id {
			if _, ok := presentIDs[*iss.Parent]; ok {
				childrenMap[*iss.Parent] = append(childrenMap[*iss.Parent], iss)
				continue
			}
		}
		roots = append(roots, iss)
	}

	sortFn := func(a, b *protocol.Issue) int {
		return compareScheduledIssues(a, b, spans)
	}
	slices.SortFunc(roots, sortFn)
	for _, list := range childrenMap {
		slices.SortFunc(list, sortFn)
	}

	scheduled := make([]protocol.BoardScheduleEntry, 0, len(withSpan))
	emitted := make(map[string]struct{}, len(withSpan))
	for _, root := range roots {
		emitScheduleHierarchical(root, 0, spans, childrenMap, totalChildCounts, emitted, &scheduled)
	}
	// Safety net for disconnected parent-cycle fragments.
	for _, iss := range withSpan {
		if _, seen := emitted[iss.Id]; !seen {
			emitScheduleHierarchical(iss, 0, spans, childrenMap, totalChildCounts, emitted, &scheduled)
		}
	}

	slices.SortFunc(unscheduled, func(a, b *protocol.Issue) int {
		if c := cmp.Compare(schedulePriorityWeight(a.Priority), schedulePriorityWeight(b.Priority)); c != 0 {
			return c
		}
		return cmp.Compare(a.Number, b.Number)
	})
	unscheduledIDs := make([]protocol.IssueId, 0, len(unscheduled))
	for _, iss := range unscheduled {
		unscheduledIDs = append(unscheduledIDs, iss.Id)
	}

	return protocol.BoardSchedule{
		TodayDayMs:     todayDayMs,
		Scheduled:      scheduled,
		UnscheduledIds: unscheduledIDs,
	}, spans
}

// ComputeBoardSchedule computes the BoardSchedule for a board slice at todayDayMs.
func ComputeBoardSchedule(issues []protocol.Issue, todayDayMs int64) protocol.BoardSchedule {
	schedule, _ := ComputeBoardScheduleWithSpans(issues, todayDayMs)
	return schedule
}

// NeedsCronOk reports whether a cron waits for user confirmation.
// forUser is true when requested on the user's own word this turn.
func NeedsCronOk(req protocol.CronRequest, forUser bool) bool {
	if forUser {
		return false
	}
	if req.When.Kind != protocol.CronWhenKindOnce {
		return true
	}
	return req.Agent != nil && strings.TrimSpace(*req.Agent) != ""
}

// ValidateCron validates req at timestamp now and returns a typed *CronValidationError on failure.
func ValidateCron(req protocol.CronRequest, now int64) *CronValidationError {
	if strings.TrimSpace(req.Name) == "" {
		return &CronValidationError{Kind: CronErrEmptyName}
	}
	if strings.TrimSpace(req.Text) == "" {
		return &CronValidationError{Kind: CronErrEmptyText}
	}
	if req.Tz != nil {
		if _, ok := GivenZone(*req.Tz); !ok {
			return &CronValidationError{Kind: CronErrInvalidTimezone, Value: *req.Tz}
		}
	}
	switch req.When.Kind {
	case protocol.CronWhenKindOnce:
		if req.When.Once == nil || req.When.Once.At <= now {
			return &CronValidationError{Kind: CronErrInThePast}
		}
		return nil
	case protocol.CronWhenKindEvery:
		if req.When.Every == nil || req.When.Every.Minutes < cronMinEveryMinutes {
			return &CronValidationError{Kind: CronErrIntervalTooShort}
		}
		return nil
	case protocol.CronWhenKindDaily:
		if req.When.Daily == nil || !cronTimeRe.MatchString(req.When.Daily.Time) {
			val := ""
			if req.When.Daily != nil {
				val = req.When.Daily.Time
			}
			return &CronValidationError{Kind: CronErrInvalidTime, Value: val}
		}
		return nil
	case protocol.CronWhenKindWeekly:
		if req.When.Weekly == nil || !cronTimeRe.MatchString(req.When.Weekly.Time) {
			val := ""
			if req.When.Weekly != nil {
				val = req.When.Weekly.Time
			}
			return &CronValidationError{Kind: CronErrInvalidTime, Value: val}
		}
		if len(req.When.Weekly.Days) == 0 {
			return &CronValidationError{Kind: CronErrInvalidWeekdays}
		}
		for _, d := range req.When.Weekly.Days {
			if d < 0 || d > 6 {
				return &CronValidationError{Kind: CronErrInvalidWeekdays}
			}
		}
		return nil
	case protocol.CronWhenKindCron:
		expr := ""
		if req.When.Cron != nil {
			expr = req.When.Cron.Expr
		}
		spec, err := parseCron(expr)
		if err != nil {
			return err
		}
		z := localZone()
		if req.Tz != nil {
			if parsed, ok := GivenZone(*req.Tz); ok {
				z = parsed
			}
		}
		if _, ok := nextOf(spec, z, now); !ok {
			return &CronValidationError{Kind: CronErrNeverFires, Value: expr}
		}
		return nil
	default:
		return &CronValidationError{Kind: CronErrWrongFieldCount}
	}
}

// CronProblem returns the localized validation error message, or "" when req is valid.
func CronProblem(req protocol.CronRequest, now int64) string {
	if err := ValidateCron(req, now); err != nil {
		return err.Error()
	}
	return ""
}

// CronDueText renders the localized message posted when cron c fires.
func CronDueText(c protocol.Cron, missed bool) string {
	return coreMsgs().ServerCronDue(i18nBool(missed), c.Name, c.Text)
}
