package design

import "vibevalley.dev/vibevalley/locales"

// RelativeAgo renders a localized, compact age for timestamps in milliseconds.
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
