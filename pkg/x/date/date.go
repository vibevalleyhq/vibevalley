// Package date is the single place that turns epoch-millisecond timestamps into display text
// across VibeValley. It is a pure Ring-0 package: no GUI, state, or app locale dependencies.
// Callers pass an explicit locale tag ("zh-Hans", "zh", "en") and, whenever "today", "yesterday",
// or relative age matters, an explicit now timestamp.
package date

import (
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
)

// LocaleZh and LocaleEn are the canonical locale tags used by VibeValley.
const (
	LocaleZh = "zh-Hans"
	LocaleEn = "en"
)

// Locale returns the canonical locale tag for a Chinese/English flag.
func Locale(zh bool) string {
	if zh {
		return LocaleZh
	}
	return LocaleEn
}

func localeTag(locale string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "zh") {
		return LocaleZh
	}
	return LocaleEn
}

func isZh(locale string) bool {
	return localeTag(locale) == LocaleZh
}

func localTime(ms int64, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.Local
	}
	return time.UnixMilli(ms).In(loc)
}

// FormatClock returns the localized wall-clock time for a timestamp: 24-hour `15:04` in
// Chinese and 12-hour `3:04 PM` in English. Non-positive timestamps return "".
func FormatClock(ms int64, locale string) string {
	return FormatClockIn(ms, locale, nil)
}

// FormatClockIn formats the wall-clock time in loc (local when nil).
func FormatClockIn(ms int64, locale string, loc *time.Location) string {
	if ms <= 0 {
		return ""
	}
	return i18n.FormatDate(localeTag(locale), localTime(ms, loc), i18n.DateOptions{Skeleton: "jm"})
}

// FormatDate returns the local calendar date in ISO order (`2026-01-02`).
func FormatDate(ms int64) string {
	return FormatDateIn(ms, nil)
}

// FormatDateIn returns the calendar date in ISO order for loc (local when nil).
func FormatDateIn(ms int64, loc *time.Location) string {
	if ms <= 0 {
		return ""
	}
	return localTime(ms, loc).Format("2006-01-02")
}

// FormatDateTime returns the local date and clock (`2026-01-02 15:04`).
func FormatDateTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return localTime(ms, nil).Format("2006-01-02 15:04")
}

// FormatDateTimeSeconds returns the local date and clock with seconds (`2026-01-02 15:04:05`).
func FormatDateTimeSeconds(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return localTime(ms, nil).Format("2006-01-02 15:04:05")
}

// FormatMonthDay returns the localized month and day (`12月10日` / `Dec 10`).
func FormatMonthDay(ms int64, locale string) string {
	return FormatMonthDayIn(ms, locale, nil)
}

// FormatMonthDayIn formats the localized month and day in loc (local when nil).
func FormatMonthDayIn(ms int64, locale string, loc *time.Location) string {
	if ms <= 0 {
		return ""
	}
	return i18n.FormatDate(localeTag(locale), localTime(ms, loc), i18n.DateOptions{Skeleton: "MMMd"})
}

// FormatFullDate returns the localized calendar date including the year (`2026年12月10日` /
// `Dec 10, 2026`).
func FormatFullDate(ms int64, locale string) string {
	return FormatFullDateIn(ms, locale, nil)
}

// FormatFullDateIn formats the localized calendar date including the year in loc (local when nil).
func FormatFullDateIn(ms int64, locale string, loc *time.Location) string {
	if ms <= 0 {
		return ""
	}
	return i18n.FormatDate(localeTag(locale), localTime(ms, loc), i18n.DateOptions{Skeleton: "yMMMd"})
}
