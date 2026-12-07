package core

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"vibevalley.dev/vibevalley/internal/protocol"
)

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
		return T("server.cron.problem.noName")
	case CronErrEmptyText:
		return T("server.cron.problem.noText")
	case CronErrInvalidTimezone:
		return T("server.cron.problem.zone", PStr("tz", e.Value))
	case CronErrInThePast:
		return T("server.cron.problem.past")
	case CronErrIntervalTooShort:
		return T("server.cron.problem.every", PInt("min", cronMinEveryMinutes))
	case CronErrInvalidTime:
		return T("server.cron.problem.time", PStr("time", e.Value))
	case CronErrInvalidWeekdays:
		return T("server.cron.problem.days")
	case CronErrWrongFieldCount:
		return T("server.cron.expr.fiveFields")
	case CronErrInvalidField:
		return T(
			"server.cron.expr.badField",
			PStr("name", T("server.cron.expr.fields."+e.FieldKey)),
			PStr("field", e.Value),
		)
	case CronErrNeverFires:
		return T("server.cron.expr.never", PStr("expr", e.Value))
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
	for _, item := range strings.Split(field, ",") {
		span := item
		hasStep := false
		var step int64 = 1
		if at := strings.IndexByte(item, '/'); at >= 0 {
			n, ok := cronAtoi(item[at+1:])
			if !ok || n < 1 {
				return nil, bad()
			}
			span = item[:at]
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
	return T(fmt.Sprintf("server.cron.weekdays.%d", d))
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
		return T("server.cron.when.once", PStr("clock", cronClock(when.Once.At, tz)))
	case protocol.CronWhenKindEvery:
		if when.Every == nil {
			return ""
		}
		if when.Every.Minutes%60 == 0 {
			return T("server.cron.when.hours", PInt("n", when.Every.Minutes/60))
		}
		return T("server.cron.when.minutes", PInt("n", when.Every.Minutes))
	case protocol.CronWhenKindDaily:
		if when.Daily == nil {
			return ""
		}
		return T("server.cron.when.daily", PStr("time", when.Daily.Time))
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
		return T("server.cron.when.weekly", PStr("days", I18nList(words)), PStr("time", when.Weekly.Time))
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
		return T("server.cron.when.cron", PStr("expr", expr))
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
			return T("server.cron.when.daily", PStr("time", clockStr))
		case "1-5":
			return T("server.cron.when.weekdays", PStr("time", clockStr))
		case "0,6", "6,0", "6,7", "6-7":
			return T("server.cron.when.weekend", PStr("time", clockStr))
		}
		seen := make(map[int64]struct{})
		days := make([]int64, 0)
		for _, d := range strings.Split(f4, ",") {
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
		return T("server.cron.when.weekly", PStr("days", I18nList(words)), PStr("time", clockStr))
	}
	if clockStr != "" && f3 == "*" && f4 == "*" {
		d, ok := cronAtoi(f2)
		if !ok {
			return plain()
		}
		return T("server.cron.when.monthly", PInt("day", d), PStr("time", clockStr))
	}
	if miOK && f1 == "*" && f2 == "*" && f3 == "*" && f4 == "*" {
		return T("server.cron.when.hourly", PInt("minute", mi))
	}
	return plain()
}

func nextTextWith(c protocol.Cron, fallbackNowMs int64) string {
	if next, ok := nextRunWith(c, fallbackNowMs); ok {
		return cronClock(next, c.Tz)
	}
	key := "server.cron.next.off"
	if c.Enabled {
		key = "server.cron.next.never"
	} else if c.Pending {
		key = "server.cron.next.pending"
	} else if c.When.Kind == protocol.CronWhenKindOnce && c.LastRun != nil {
		key = "server.cron.next.done"
	}
	return T(key)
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
	return T(
		"server.cron.due",
		PStr("name", c.Name),
		PBool("missed", missed),
		PStr("text", c.Text),
	)
}
