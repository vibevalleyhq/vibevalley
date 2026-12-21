package design

import (
	"fmt"
	"time"

	"vibevalley.dev/vibevalley/locales"
)

// RelativeTimeOptions configures FormatRelativeTime across localized, compact, and seconds-granular callers.
type RelativeTimeOptions struct {
	// Zh selects Chinese strings ("刚刚", "5分钟前", "M/D") instead of English.
	Zh bool
	// Compact drops the English "ago" suffix ("now", "5m", "3h", "2d").
	Compact bool
	// IncludeSeconds formats ages in [5s, 60s) as "%ds ago" (or "%d秒前") instead of "just now".
	IncludeSeconds bool
	// MaxDays, when > 0, switches ages >= MaxDays to a calendar date fallback.
	MaxDays int
	// FallbackDateLayout overrides the Go time.Format layout used when MaxDays is exceeded.
	// Defaults to "M/D" when Zh is true and "Jan 2" otherwise.
	FallbackDateLayout string
}

// FormatRelativeTime is the canonical relative-time formatter across VibeValley GUI packages.
func FormatRelativeTime(tsMs, nowMs int64, opts RelativeTimeOptions) string {
	if tsMs <= 0 {
		return ""
	}
	diffMs := max(int64(0), nowMs-tsMs)
	secs := diffMs / 1000
	if opts.IncludeSeconds {
		if secs < 5 {
			if opts.Compact {
				return PickLocale(opts.Zh, "刚刚", "now")
			}
			return PickLocale(opts.Zh, "刚刚", "just now")
		}
		if secs < 60 {
			if opts.Compact {
				return PickLocale(opts.Zh, fmt.Sprintf("%d秒前", secs), fmt.Sprintf("%ds", secs))
			}
			return PickLocale(opts.Zh, fmt.Sprintf("%d秒前", secs), fmt.Sprintf("%ds ago", secs))
		}
	} else if diffMs < 60_000 {
		if opts.Compact {
			return PickLocale(opts.Zh, "刚刚", "now")
		}
		return PickLocale(opts.Zh, "刚刚", "just now")
	}

	mins := diffMs / 60_000
	if mins < 60 {
		if opts.Compact {
			return PickLocale(opts.Zh, fmt.Sprintf("%d分钟前", mins), fmt.Sprintf("%dm", mins))
		}
		return PickLocale(opts.Zh, fmt.Sprintf("%d 分钟前", mins), fmt.Sprintf("%dm ago", mins))
	}
	hours := mins / 60
	if hours < 24 {
		if opts.Compact {
			return PickLocale(opts.Zh, fmt.Sprintf("%d小时前", hours), fmt.Sprintf("%dh", hours))
		}
		return PickLocale(opts.Zh, fmt.Sprintf("%d 小时前", hours), fmt.Sprintf("%dh ago", hours))
	}
	days := hours / 24
	if opts.MaxDays > 0 && int(days) >= opts.MaxDays {
		t := time.UnixMilli(tsMs)
		if opts.FallbackDateLayout != "" {
			return t.Format(opts.FallbackDateLayout)
		}
		if opts.Zh {
			return fmt.Sprintf("%d/%d", int(t.Month()), t.Day())
		}
		return t.Format("Jan 2")
	}
	if opts.Compact {
		return PickLocale(opts.Zh, fmt.Sprintf("%d天前", days), fmt.Sprintf("%dd", days))
	}
	return PickLocale(opts.Zh, fmt.Sprintf("%d 天前", days), fmt.Sprintf("%dd ago", days))
}

// RelativeAgo renders a localized, compact age for timestamps in milliseconds using active app locales.
func RelativeAgo(tsMs, nowMs int64) string {
	if tsMs <= 0 {
		return ""
	}
	diff := nowMs - tsMs
	if diff < 60_000 {
		return locales.DashboardJustNow()
	}
	mins := diff / 60_000
	if mins < 60 {
		return locales.DashboardDmAgo(int(mins))
	}
	hours := mins / 60
	if hours < 24 {
		return locales.DashboardDhAgo(int(hours))
	}
	days := hours / 24
	return locales.DashboardDdAgo(int(days))
}
