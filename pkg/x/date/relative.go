package date

import (
	"fmt"
	"time"
)

// RelativeTimeOptions configures FormatRelativeTime across localized, compact, and
// seconds-granular callers.
type RelativeTimeOptions struct {
	// Locale selects the language ("zh-Hans" / "zh" / "en"). Empty defaults to English.
	Locale string
	// Compact drops the English "ago" suffix ("now", "5m", "3h", "2d").
	Compact bool
	// IncludeSeconds formats ages in [5s, 60s) as "%ds ago" (or "%d秒前") instead of "just now".
	IncludeSeconds bool
	// MaxDays, when > 0, switches ages >= MaxDays to a calendar date fallback.
	MaxDays int
	// FallbackDateLayout overrides the localized calendar date used when MaxDays is exceeded.
	FallbackDateLayout string
}

// FormatRelativeTime is the canonical relative-time formatter across VibeValley.
func FormatRelativeTime(tsMs, nowMs int64, opts RelativeTimeOptions) string {
	if tsMs <= 0 {
		return ""
	}
	diffMs := max(int64(0), nowMs-tsMs)
	secs := diffMs / 1000
	if opts.IncludeSeconds {
		if secs < 5 {
			if opts.Compact {
				return pick(opts.Locale, "刚刚", "now")
			}
			return pick(opts.Locale, "刚刚", "just now")
		}
		if secs < 60 {
			if opts.Compact {
				return pick(opts.Locale, fmt.Sprintf("%d秒前", secs), fmt.Sprintf("%ds", secs))
			}
			return pick(opts.Locale, fmt.Sprintf("%d秒前", secs), fmt.Sprintf("%ds ago", secs))
		}
	} else if diffMs < 60_000 {
		if opts.Compact {
			return pick(opts.Locale, "刚刚", "now")
		}
		return pick(opts.Locale, "刚刚", "just now")
	}

	mins := diffMs / 60_000
	if mins < 60 {
		if opts.Compact {
			return pick(opts.Locale, fmt.Sprintf("%d分钟前", mins), fmt.Sprintf("%dm", mins))
		}
		return pick(opts.Locale, fmt.Sprintf("%d 分钟前", mins), fmt.Sprintf("%dm ago", mins))
	}
	hours := mins / 60
	if hours < 24 {
		if opts.Compact {
			return pick(opts.Locale, fmt.Sprintf("%d小时前", hours), fmt.Sprintf("%dh", hours))
		}
		return pick(opts.Locale, fmt.Sprintf("%d 小时前", hours), fmt.Sprintf("%dh ago", hours))
	}
	days := hours / 24
	if opts.MaxDays > 0 && int(days) >= opts.MaxDays {
		if opts.FallbackDateLayout != "" {
			return time.UnixMilli(tsMs).Format(opts.FallbackDateLayout)
		}
		if nowMs > 0 && localTime(tsMs, nil).Year() != localTime(nowMs, nil).Year() {
			return FormatFullDate(tsMs, opts.Locale)
		}
		return FormatMonthDay(tsMs, opts.Locale)
	}
	if opts.Compact {
		return pick(opts.Locale, fmt.Sprintf("%d天前", days), fmt.Sprintf("%dd", days))
	}
	return pick(opts.Locale, fmt.Sprintf("%d 天前", days), fmt.Sprintf("%dd ago", days))
}

// RelativeAgo renders a localized, compact age for timestamps in milliseconds.
func RelativeAgo(tsMs, nowMs int64, locale string) string {
	if tsMs <= 0 {
		return ""
	}
	diff := nowMs - tsMs
	if diff < 60_000 {
		return pick(locale, "刚刚", "just now")
	}
	mins := diff / 60_000
	if mins < 60 {
		return pick(locale, fmt.Sprintf("%d 分钟前", mins), fmt.Sprintf("%dm ago", mins))
	}
	hours := mins / 60
	if hours < 24 {
		return pick(locale, fmt.Sprintf("%d 小时前", hours), fmt.Sprintf("%dh ago", hours))
	}
	days := hours / 24
	return pick(locale, fmt.Sprintf("%d 天前", days), fmt.Sprintf("%dd ago", days))
}

func pick(locale string, zhVal, enVal string) string {
	if isZh(locale) {
		return zhVal
	}
	return enVal
}
