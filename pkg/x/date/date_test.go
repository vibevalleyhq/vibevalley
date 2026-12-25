package date_test

import (
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/x/date"
)

func TestTimeFormattersAreLocaleAwareAndDayAware(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.Local)
	nowMs := now.UnixMilli()
	at := func(y int, m time.Month, d, h, min int) int64 {
		return time.Date(y, m, d, h, min, 0, 0, time.Local).UnixMilli()
	}

	if got := date.FormatClock(at(2026, 12, 21, 15, 4), date.LocaleZh); got != "15:04" {
		t.Fatalf("zh clock: got %q", got)
	}
	if got := date.FormatClock(at(2026, 12, 21, 15, 4), date.LocaleEn); got != "3:04 PM" {
		t.Fatalf("en clock: got %q", got)
	}
	if got := date.FormatClock(0, date.LocaleZh); got != "" {
		t.Fatalf("zero clock: got %q", got)
	}

	if got := date.FormatDateTime(at(2026, 1, 2, 15, 4)); got != "2026-01-02 15:04" {
		t.Fatalf("datetime: got %q", got)
	}
	if got := date.FormatDateTimeSeconds(at(2026, 1, 2, 15, 4)); got != "2026-01-02 15:04:00" {
		t.Fatalf("datetime seconds: got %q", got)
	}
	if got := date.FormatDate(at(2026, 1, 2, 15, 4)); got != "2026-01-02" {
		t.Fatalf("date: got %q", got)
	}

	if got := date.FormatDayHeading(at(2026, 12, 21, 1, 0), nowMs, date.LocaleZh); got != "今天" {
		t.Fatalf("today heading: got %q", got)
	}
	if got := date.FormatDayHeading(at(2026, 12, 20, 15, 4), nowMs, date.LocaleZh); got != "昨天" {
		t.Fatalf("yesterday heading: got %q", got)
	}
	if got := date.FormatDayHeading(at(2026, 12, 10, 15, 4), nowMs, date.LocaleZh); got != "12月10日" {
		t.Fatalf("same-year heading: got %q", got)
	}
	if got := date.FormatDayHeading(at(2025, 12, 10, 15, 4), nowMs, date.LocaleEn); got != "Dec 10, 2025" {
		t.Fatalf("older-year heading: got %q", got)
	}

	if got := date.FormatMessageClock(at(2026, 12, 21, 15, 4), nowMs, date.LocaleZh); got != "15:04" {
		t.Fatalf("today zh: got %q", got)
	}
	if got := date.FormatMessageClock(at(2026, 12, 20, 15, 4), nowMs, date.LocaleZh); got != "昨天 15:04" {
		t.Fatalf("yesterday zh: got %q", got)
	}
	if got := date.FormatMessageClock(at(2026, 12, 20, 15, 4), nowMs, date.LocaleEn); got != "Yesterday 3:04 PM" {
		t.Fatalf("yesterday en: got %q", got)
	}
	if got := date.FormatMessageClock(at(2026, 12, 10, 15, 4), nowMs, date.LocaleZh); got != "12月10日 15:04" {
		t.Fatalf("same year message clock: got %q", got)
	}
	if got := date.FormatMessageClock(at(2025, 12, 10, 15, 4), nowMs, date.LocaleEn); got != "Dec 10, 2025 3:04 PM" {
		t.Fatalf("older year message clock: got %q", got)
	}
	if got := date.FormatMessageClock(0, nowMs, date.LocaleZh); got != "" {
		t.Fatalf("zero message clock: got %q", got)
	}
}

func TestRelativeTimeAndBoardLocationFormatting(t *testing.T) {
	now := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	nowMs := now.UnixMilli()
	at := func(d int) int64 { return now.Add(-time.Duration(d) * time.Hour).UnixMilli() }

	if got := date.FormatRelativeTime(at(2), nowMs, date.RelativeTimeOptions{Locale: date.LocaleZh}); got != "2 小时前" {
		t.Fatalf("zh relative: got %q", got)
	}
	if got := date.FormatRelativeTime(at(2), nowMs, date.RelativeTimeOptions{Compact: true}); got != "2h" {
		t.Fatalf("compact relative: got %q", got)
	}
	if got := date.RelativeAgo(at(2), nowMs, date.LocaleZh); got != "2 小时前" {
		t.Fatalf("zh ago: got %q", got)
	}
	if got := date.RelativeAgo(at(2), nowMs, date.LocaleEn); got != "2h ago" {
		t.Fatalf("en ago: got %q", got)
	}
	if got := date.FormatRelativeTime(now.AddDate(0, 0, -8).UnixMilli(), nowMs, date.RelativeTimeOptions{MaxDays: 7}); got != "Feb 22" {
		t.Fatalf("max-days same-year fallback: got %q", got)
	}
	if got := date.FormatRelativeTime(time.Date(2025, 12, 10, 15, 4, 0, 0, time.UTC).UnixMilli(), nowMs, date.RelativeTimeOptions{MaxDays: 7}); got != "Dec 10, 2025" {
		t.Fatalf("max-days older-year fallback: got %q", got)
	}

	loc := time.FixedZone("UTC+8", 8*3600)
	if got := date.FormatClockIn(nowMs, date.LocaleZh, loc); got != "18:00" {
		t.Fatalf("location clock: got %q", got)
	}
	if got := date.FormatDateIn(nowMs, loc); got != "2026-03-02" {
		t.Fatalf("location date: got %q", got)
	}
	if got := date.FormatDayHeadingIn(nowMs, nowMs, date.LocaleEn, loc); got != "Today" {
		t.Fatalf("location heading: got %q", got)
	}
	if got := date.MonthYearLabel(2026, time.January, date.LocaleZh); got != "2026年1月" {
		t.Fatalf("zh month year: got %q", got)
	}
	if got := date.MonthYearLabel(2026, time.January, date.LocaleEn); got != "January 2026" {
		t.Fatalf("en month year: got %q", got)
	}
}
