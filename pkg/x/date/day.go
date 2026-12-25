package date

import (
	"time"
	"unicode"

	"github.com/egoist/mygo/i18n"
)

// SameLocalDay reports whether two epoch-ms timestamps fall on the same local calendar day.
func SameLocalDay(aMs, bMs int64) bool {
	return SameLocalDayIn(aMs, bMs, nil)
}

// SameLocalDayIn reports whether two epoch-ms timestamps fall on the same calendar day in loc.
func SameLocalDayIn(aMs, bMs int64, loc *time.Location) bool {
	a, b := localTime(aMs, loc), localTime(bMs, loc)
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// dayWord returns the localized "Today"/"Yesterday" word, capitalized for English labels so it
// works both as a standalone day heading and as a message-clock prefix.
func dayWord(locale string, offsetDays int) string {
	tag := localeTag(locale)
	word := i18n.FormatRelativeTime(tag, float64(offsetDays), i18n.RelativeDay, i18n.RelativeTimeOptions{Auto: true})
	if tag == LocaleEn {
		runes := []rune(word)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
		}
		return string(runes)
	}
	return word
}

// FormatDayHeading returns the localized day-divider label: Today / Yesterday / month-day / full
// date. A non-positive nowMs disables relative day words and falls back to a full date.
func FormatDayHeading(ms, nowMs int64, locale string) string {
	return FormatDayHeadingIn(ms, nowMs, locale, nil)
}

// FormatDayHeadingIn formats the day-divider label for loc (local when nil).
func FormatDayHeadingIn(ms, nowMs int64, locale string, loc *time.Location) string {
	if ms <= 0 {
		return ""
	}
	if nowMs <= 0 {
		return FormatFullDateIn(ms, locale, loc)
	}
	switch {
	case SameLocalDayIn(ms, nowMs, loc):
		return dayWord(locale, 0)
	case sameDayOffsetIn(ms, nowMs, -1, loc):
		return dayWord(locale, -1)
	case localTime(ms, loc).Year() == localTime(nowMs, loc).Year():
		return FormatMonthDayIn(ms, locale, loc)
	default:
		return FormatFullDateIn(ms, locale, loc)
	}
}

func sameDayOffsetIn(ms, nowMs int64, offsetDays int, loc *time.Location) bool {
	if loc == nil {
		loc = time.Local
	}
	now := time.UnixMilli(nowMs).In(loc)
	target := time.UnixMilli(ms).In(loc)
	want := now.AddDate(0, 0, offsetDays)
	return target.Year() == want.Year() && target.YearDay() == want.YearDay()
}

// FormatMessageClock returns a chat-style message timestamp: today shows only the clock,
// yesterday is prefixed with the localized Yesterday word, and older messages include a
// localized calendar date. A non-positive nowMs falls back to the bare clock.
func FormatMessageClock(ms, nowMs int64, locale string) string {
	if ms <= 0 {
		return ""
	}
	clock := FormatClock(ms, locale)
	if nowMs <= 0 {
		return clock
	}
	switch {
	case SameLocalDay(ms, nowMs):
		return clock
	case sameDayOffsetIn(ms, nowMs, -1, nil):
		return dayWord(locale, -1) + " " + clock
	case localTime(ms, nil).Year() == localTime(nowMs, nil).Year():
		return FormatMonthDay(ms, locale) + " " + clock
	default:
		return FormatFullDate(ms, locale) + " " + clock
	}
}

// MonthYearLabel returns the localized month and year heading (`2026年1月` / `January 2026`).
func MonthYearLabel(year int, month time.Month, locale string) string {
	return i18n.FormatDate(localeTag(locale), time.Date(year, month, 1, 0, 0, 0, 0, time.Local), i18n.DateOptions{Skeleton: "yMMMM"})
}
