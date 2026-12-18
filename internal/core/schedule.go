package core

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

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

const (
	cronMinEveryMinutes int64 = 1
	cronDayMs           int64 = int64(protocol.DayMs)
	// Long enough for a 29th of February, even across a century that skips one.
	cronSearchDays = 366 * 9
	// A run later than this after it was due was missed (the server was off).
	cronMissedAfterMs int64 = 5 * 60_000
)

// Zone is a fixed offset from UTC, or a named IANA time zone.
type Zone struct {
	isOffset bool
	offsetMs int64
	loc      *time.Location
}

// ZoneUTC is a fixed zero-offset UTC zone.
var ZoneUTC = Zone{isOffset: true, offsetMs: 0}

var (
	cronTimeRe   = regexp.MustCompile(`^([01]?\d|2[0-3]):([0-5]\d)$`)
	cronOffsetRe = regexp.MustCompile(`^(?:GMT)?([+-])([01]\d|2[0-3])(?::?([0-5]\d))?$`)
)

// GivenZone parses an IANA zone name or fixed offset (`+08:00`, `+0800`, `+08`, `GMT+08:00`).
func GivenZone(tz string) (Zone, bool) {
	if c := cronOffsetRe.FindStringSubmatch(tz); c != nil {
		sign := int64(1)
		if c[1] == "-" {
			sign = -1
		}
		hours, err := strconv.ParseInt(c[2], 10, 64)
		if err != nil {
			return Zone{}, false
		}
		var minutes int64
		if c[3] != "" {
			minutes, err = strconv.ParseInt(c[3], 10, 64)
			if err != nil {
				return Zone{}, false
			}
		}
		return Zone{
			isOffset: true,
			offsetMs: sign * (hours*60 + minutes) * 60_000,
		}, true
	}
	if tz == "" || tz == "Local" || strings.HasPrefix(tz, "+") || strings.HasPrefix(tz, "-") {
		return Zone{}, false
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return Zone{}, false
	}
	return Zone{loc: loc}, true
}

func localZone() Zone {
	return Zone{loc: time.Local}
}

// offsetAt returns how far the zone's wall clock is ahead of UTC at instant at (ms).
func offsetAt(at int64, z Zone) int64 {
	if z.isOffset {
		return z.offsetMs
	}
	if z.loc == nil {
		return 0
	}
	_, sec := time.UnixMilli(at).In(z.loc).Zone()
	return int64(sec) * 1000
}

// utcMs encodes a wall time as UTC milliseconds.
func utcMs(year int, month time.Month, day, hour, minute int) int64 {
	return time.Date(year, month, day, hour, minute, 0, 0, time.UTC).UnixMilli()
}

// wallOf returns the wall clock at instant at as UTC fields.
func wallOf(at int64, z Zone) time.Time {
	return time.UnixMilli(at + offsetAt(at, z)).UTC()
}

// instantOf returns the instant a wall time names: in a fold the earlier; in a gap as if
// the clock had not moved yet.
func instantOf(wall int64, z Zone) int64 {
	if z.isOffset {
		return wall - z.offsetMs
	}
	before := offsetAt(wall-cronDayMs, z)
	after := offsetAt(wall+cronDayMs, z)
	c1 := wall - before
	c2 := wall - after
	found := false
	var best int64
	for _, cand := range [2]int64{c1, c2} {
		if cand+offsetAt(cand, z) == wall {
			if !found || cand < best {
				best = cand
				found = true
			}
		}
	}
	if found {
		return best
	}
	return c1
}

// cronSpec holds parsed 5-field cron sets. Empty sets mean any; and means both day fields must match.
type cronSpec struct {
	minutes  map[int64]struct{}
	hours    map[int64]struct{}
	days     map[int64]struct{}
	months   map[int64]struct{}
	weekdays map[int64]struct{}
	and      bool
}

func dayDue(spec cronSpec, day time.Time) bool {
	month := int64(day.Month())
	if len(spec.months) > 0 {
		if _, ok := spec.months[month]; !ok {
			return false
		}
	}
	dom := int64(day.Day())
	dow := int64(day.Weekday()) // Sunday == 0
	daysEmpty := len(spec.days) == 0
	wkEmpty := len(spec.weekdays) == 0
	if daysEmpty && wkEmpty {
		return true
	}
	_, domOK := spec.days[dom]
	_, dowOK := spec.weekdays[dow]
	if spec.and {
		return (daysEmpty || domOK) && (wkEmpty || dowOK)
	}
	if wkEmpty {
		return domOK
	}
	if daysEmpty {
		return dowOK
	}
	return domOK || dowOK
}

func ascendingSet(set map[int64]struct{}, lo, hi int64) []int64 {
	if len(set) == 0 {
		out := make([]int64, 0, hi-lo+1)
		for v := lo; v <= hi; v++ {
			out = append(out, v)
		}
		return out
	}
	out := make([]int64, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

func nextOf(spec cronSpec, z Zone, from int64) (int64, bool) {
	w := wallOf(from, z)
	startDate := time.Date(w.Year(), w.Month(), w.Day(), 0, 0, 0, 0, time.UTC)
	hours := ascendingSet(spec.hours, 0, 23)
	minutes := ascendingSet(spec.minutes, 0, 59)
	// From a day early: a fold can put the day before's wall time after from.
	for i := -1; i < cronSearchDays; i++ {
		day := startDate.AddDate(0, 0, i)
		if !dayDue(spec, day) {
			continue
		}
		for _, h := range hours {
			for _, mi := range minutes {
				at := instantOf(utcMs(day.Year(), day.Month(), day.Day(), int(h), int(mi)), z)
				if at > from {
					return at, true
				}
			}
		}
	}
	return 0, false
}

func dailyNext(from int64, atStr string, days []int64, tz string) (int64, bool) {
	c := cronTimeRe.FindStringSubmatch(atStr)
	if c == nil {
		return 0, false
	}
	z, ok := GivenZone(tz)
	if !ok {
		return 0, false
	}
	// Cron reads only 0 to 7 (7 is Sunday again).
	weekdays := make(map[int64]struct{}, len(days))
	for _, d := range days {
		if d < 0 || d > 7 {
			return 0, false
		}
		weekdays[d%7] = struct{}{}
	}
	hour, err := strconv.ParseInt(c[1], 10, 64)
	if err != nil {
		return 0, false
	}
	minute, err := strconv.ParseInt(c[2], 10, 64)
	if err != nil {
		return 0, false
	}
	spec := cronSpec{
		minutes:  map[int64]struct{}{minute: {}},
		hours:    map[int64]struct{}{hour: {}},
		days:     map[int64]struct{}{},
		months:   map[int64]struct{}{},
		weekdays: weekdays,
		and:      false,
	}
	return nextOf(spec, z, from)
}

func nextRunWith(c protocol.Cron, fallbackNowMs int64) (int64, bool) {
	if !c.Enabled {
		return 0, false
	}
	from := c.Created
	if c.LastRun != nil {
		from = *c.LastRun
	} else if from == 0 && fallbackNowMs != 0 {
		from = fallbackNowMs
	}
	switch c.When.Kind {
	case protocol.CronWhenKindOnce:
		if c.When.Once == nil || c.LastRun != nil {
			return 0, false
		}
		return c.When.Once.At, true
	case protocol.CronWhenKindEvery:
		if c.When.Every == nil {
			return 0, false
		}
		return from + c.When.Every.Minutes*60_000, true
	case protocol.CronWhenKindDaily:
		if c.When.Daily == nil {
			return 0, false
		}
		return dailyNext(from, c.When.Daily.Time, nil, c.Tz)
	case protocol.CronWhenKindWeekly:
		if c.When.Weekly == nil {
			return 0, false
		}
		return dailyNext(from, c.When.Weekly.Time, c.When.Weekly.Days, c.Tz)
	case protocol.CronWhenKindCron:
		if c.When.Cron == nil {
			return 0, false
		}
		spec, err := parseCron(c.When.Cron.Expr)
		if err != nil {
			return 0, false
		}
		z, ok := GivenZone(c.Tz)
		if !ok {
			return 0, false
		}
		return nextOf(spec, z, from)
	default:
		return 0, false
	}
}

// NextRun returns the next due timestamp (ms) for cron c based on lastRun or created.
func NextRun(c protocol.Cron) (int64, bool) {
	return nextRunWith(c, 0)
}

// CronNextAt returns the next due timestamp (ms) for cron, using nowMs if neither lastRun nor created is set.
func CronNextAt(cron protocol.Cron, nowMs int64) (int64, bool) {
	return nextRunWith(cron, nowMs)
}

type cronFieldBounds struct {
	lo  int64
	hi  int64
	key string
}

var cronFieldDefs = [5]cronFieldBounds{
	{0, 59, "0"},
	{0, 23, "1"},
	{1, 31, "2"},
	{1, 12, "3"},
	{0, 7, "4"},
}

// CronValidationErrorKind discriminates CronValidationError values.
type CronValidationErrorKind int

const (
	CronErrEmptyName CronValidationErrorKind = iota + 1
	CronErrEmptyText
	CronErrInvalidTimezone
	CronErrInThePast
	CronErrIntervalTooShort
	CronErrInvalidTime
	CronErrInvalidWeekdays
	CronErrWrongFieldCount
	CronErrInvalidField
	CronErrNeverFires
)

// CronValidationError is a typed validation failure for a CronRequest or cron expression.
type CronValidationError struct {
	Kind     CronValidationErrorKind
	FieldKey string
	Value    string
}

func (e *CronValidationError) Error() string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case CronErrEmptyName:
		return coreMsgs().ServerCronProblemNoName()
	case CronErrEmptyText:
		return coreMsgs().ServerCronProblemNoText()
	case CronErrInvalidTimezone:
		return coreMsgs().ServerCronProblemZone(e.Value)
	case CronErrInThePast:
		return coreMsgs().ServerCronProblemPast()
	case CronErrIntervalTooShort:
		return coreMsgs().ServerCronProblemEvery(int(cronMinEveryMinutes))
	case CronErrInvalidTime:
		return coreMsgs().ServerCronProblemTime(e.Value)
	case CronErrInvalidWeekdays:
		return coreMsgs().ServerCronProblemDays()
	case CronErrWrongFieldCount:
		return coreMsgs().ServerCronExprFiveFields()
	case CronErrInvalidField:
		return coreMsgs().ServerCronExprBadField(cronExprFieldText(e.FieldKey), e.Value)
	case CronErrNeverFires:
		return coreMsgs().ServerCronExprNever(e.Value)
	default:
		return ""
	}
}

func cronAtoi(s string) (int64, bool) {
	digits := s
	if strings.HasPrefix(digits, "+") || strings.HasPrefix(digits, "-") {
		digits = digits[1:]
	}
	if len(digits) == 0 {
		return 0, false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parseCronField(field string, bounds cronFieldBounds) (map[int64]struct{}, *CronValidationError) {
	bad := func() *CronValidationError {
		return &CronValidationError{
			Kind:     CronErrInvalidField,
			FieldKey: bounds.key,
			Value:    field,
		}
	}
	bits := make(map[int64]struct{})
	for item := range strings.SplitSeq(field, ",") {
		span := item
		hasStep := false
		var step int64 = 1
		if before, after, ok := strings.Cut(item, "/"); ok {
			n, ok := cronAtoi(after)
			if !ok || n < 1 {
				return nil, bad()
			}
			span = before
			step = n
			hasStep = true
		}
		from, to := bounds.lo, bounds.hi
		if span != "*" {
			if dash := strings.IndexByte(span, '-'); dash >= 0 {
				var ok bool
				from, ok = cronAtoi(span[:dash])
				if !ok {
					return nil, bad()
				}
				to, ok = cronAtoi(span[dash+1:])
				if !ok {
					return nil, bad()
				}
			} else {
				var ok bool
				from, ok = cronAtoi(span)
				if !ok {
					return nil, bad()
				}
				if hasStep {
					to = bounds.hi
				} else {
					to = from
				}
			}
		}
		if from < bounds.lo || to > bounds.hi || from > to {
			return nil, bad()
		}
		for v := from; v <= to; v += step {
			bits[v] = struct{}{}
		}
	}
	return bits, nil
}

func parseCron(expr string) (cronSpec, *CronValidationError) {
	f := strings.Fields(expr)
	if len(f) != 5 {
		return cronSpec{}, &CronValidationError{Kind: CronErrWrongFieldCount}
	}
	minutes, err := parseCronField(f[0], cronFieldDefs[0])
	if err != nil {
		return cronSpec{}, err
	}
	hours, err := parseCronField(f[1], cronFieldDefs[1])
	if err != nil {
		return cronSpec{}, err
	}
	days, err := parseCronField(f[2], cronFieldDefs[2])
	if err != nil {
		return cronSpec{}, err
	}
	months, err := parseCronField(f[3], cronFieldDefs[3])
	if err != nil {
		return cronSpec{}, err
	}
	weekdays, err := parseCronField(f[4], cronFieldDefs[4])
	if err != nil {
		return cronSpec{}, err
	}
	if _, has7 := weekdays[7]; has7 {
		delete(weekdays, 7)
		weekdays[0] = struct{}{}
	}
	return cronSpec{
		minutes:  minutes,
		hours:    hours,
		days:     days,
		months:   months,
		weekdays: weekdays,
		and:      strings.HasPrefix(f[2], "*") || strings.HasPrefix(f[4], "*"),
	}, nil
}

func cronWeekdayWord(d int64) string {
	return cronWeekdayText(int(d))
}

// cronClock formats `M/D HH:MM` in the cron's zone (UTC when the zone is invalid/empty).
func cronClock(at int64, tz string) string {
	z, ok := GivenZone(tz)
	if !ok {
		z = ZoneUTC
	}
	w := wallOf(at, z)
	return fmt.Sprintf("%d/%d %02d:%02d", int(w.Month()), w.Day(), w.Hour(), w.Minute())
}

// WhenText renders a CronWhen schedule into localized human text in time zone tz.
func WhenText(when protocol.CronWhen, tz string) string {
	switch when.Kind {
	case protocol.CronWhenKindOnce:
		if when.Once == nil {
			return ""
		}
		return coreMsgs().ServerCronWhenOnce(cronClock(when.Once.At, tz))
	case protocol.CronWhenKindEvery:
		if when.Every == nil {
			return ""
		}
		if when.Every.Minutes%60 == 0 {
			return coreMsgs().ServerCronWhenHours(int(when.Every.Minutes / 60))
		}
		return coreMsgs().ServerCronWhenMinutes(int(when.Every.Minutes))
	case protocol.CronWhenKindDaily:
		if when.Daily == nil {
			return ""
		}
		return coreMsgs().ServerCronWhenDaily(when.Daily.Time)
	case protocol.CronWhenKindWeekly:
		if when.Weekly == nil {
			return ""
		}
		seen := make(map[int64]struct{}, len(when.Weekly.Days))
		sorted := make([]int64, 0, len(when.Weekly.Days))
		for _, d := range when.Weekly.Days {
			if _, ok := seen[d]; !ok {
				seen[d] = struct{}{}
				sorted = append(sorted, d)
			}
		}
		slices.Sort(sorted)
		words := make([]string, 0, len(sorted))
		for _, d := range sorted {
			if d >= 0 && d < 7 {
				words = append(words, cronWeekdayWord(d))
			} else {
				words = append(words, strconv.FormatInt(d, 10))
			}
		}
		return coreMsgs().ServerCronWhenWeekly(I18nList(words), when.Weekly.Time)
	case protocol.CronWhenKindCron:
		if when.Cron == nil {
			return ""
		}
		return cronExprText(when.Cron.Expr)
	default:
		return ""
	}
}

// CronWhenText renders a CronWhen schedule into localized human text (UTC fallback for Once).
func CronWhenText(when protocol.CronWhen) string {
	return WhenText(when, "")
}

// CronWhenTextIn renders a CronWhen schedule into localized human text in time zone tz.
func CronWhenTextIn(when protocol.CronWhen, tz string) string {
	return WhenText(when, tz)
}

func cronExprText(expr string) string {
	plain := func() string {
		return coreMsgs().ServerCronWhenCron(expr)
	}
	if _, err := parseCron(expr); err != nil {
		return plain()
	}
	f := strings.Fields(expr)
	f0, f1, f2, f3, f4 := f[0], f[1], f[2], f[3], f[4]
	mi, miOK := cronAtoi(f0)
	h, hOK := cronAtoi(f1)
	clockStr := ""
	if miOK && hOK {
		clockStr = fmt.Sprintf("%02d:%02d", h, mi)
	}
	if clockStr != "" && f2 == "*" && f3 == "*" {
		switch f4 {
		case "*":
			return coreMsgs().ServerCronWhenDaily(clockStr)
		case "1-5":
			return coreMsgs().ServerCronWhenWeekdays(clockStr)
		case "0,6", "6,0", "6,7", "6-7":
			return coreMsgs().ServerCronWhenWeekend(clockStr)
		}
		seen := make(map[int64]struct{})
		days := make([]int64, 0)
		for d := range strings.SplitSeq(f4, ",") {
			n, ok := cronAtoi(d)
			if !ok {
				return plain()
			}
			norm := n % 7
			if _, exists := seen[norm]; !exists {
				seen[norm] = struct{}{}
				days = append(days, norm)
			}
		}
		slices.Sort(days)
		words := make([]string, 0, len(days))
		for _, d := range days {
			words = append(words, cronWeekdayWord(d))
		}
		return coreMsgs().ServerCronWhenWeekly(I18nList(words), clockStr)
	}
	if clockStr != "" && f3 == "*" && f4 == "*" {
		d, ok := cronAtoi(f2)
		if !ok {
			return plain()
		}
		return coreMsgs().ServerCronWhenMonthly(int(d), clockStr)
	}
	if miOK && f1 == "*" && f2 == "*" && f3 == "*" && f4 == "*" {
		return coreMsgs().ServerCronWhenHourly(int(mi))
	}
	return plain()
}

func nextTextWith(c protocol.Cron, fallbackNowMs int64) string {
	if next, ok := nextRunWith(c, fallbackNowMs); ok {
		return cronClock(next, c.Tz)
	}
	if c.Enabled {
		return coreMsgs().ServerCronNextNever()
	} else if c.Pending {
		return coreMsgs().ServerCronNextPending()
	} else if c.When.Kind == protocol.CronWhenKindOnce && c.LastRun != nil {
		return coreMsgs().ServerCronNextDone()
	}
	return coreMsgs().ServerCronNextOff()
}

// NextText returns the localized next-run text for cron c.
func NextText(c protocol.Cron) string {
	return nextTextWith(c, 0)
}

// CronNextText returns the localized next-run text for cron.
func CronNextText(cron protocol.Cron, nowMs int64) string {
	return nextTextWith(cron, nowMs)
}

// DueCrons returns each cron due at or before now, each once however many runs it missed.
func DueCrons(all []protocol.Cron, now int64) []protocol.Cron {
	var out []protocol.Cron
	for _, c := range all {
		if n, ok := NextRun(c); ok && n <= now {
			out = append(out, c)
		}
	}
	return out
}

// IsCronMissed reports whether cron's next due time is older than cronMissedAfterMs before now.
func IsCronMissed(c protocol.Cron, now int64) bool {
	next, ok := NextRun(c)
	if !ok {
		return false
	}
	return now-next > cronMissedAfterMs
}

// AfterCronRun returns the updated cron after running at now (a one-off disables itself).
func AfterCronRun(c protocol.Cron, now int64) protocol.Cron {
	out := c
	n := now
	out.LastRun = &n
	if c.When.Kind == protocol.CronWhenKindOnce {
		out.Enabled = false
	}
	return out
}
