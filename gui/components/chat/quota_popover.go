package chat

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// QuotaWindowItem represents one rate-limit / quota window (e.g. 5h or 7d) for a runtime.
type QuotaWindowItem struct {
	Label    string
	UsedPct  int // 0..100
	LeftPct  int // 0..100
	ResetsAt string
}

// RuntimeQuotaSummary holds the active session runtime's live account quota / balance summary.
type RuntimeQuotaSummary struct {
	RuntimeID     string
	RuntimeLabel  string
	Status        string // "ok" | "balance" | "login_required" | "unavailable" | ""
	Plan          string
	BalanceText   string
	PrimaryWindow string
	PrimaryLeft   int // 0..100 remaining percentage, or -1 if unknown
	Windows       []QuotaWindowItem
	Reason        string
	Refreshing    bool
}

// QuotaTriggerText returns the compact label rendered beside the quota icon in the composer footer.
func QuotaTriggerText(q RuntimeQuotaSummary, zh bool, compact bool) string {
	if q.PrimaryLeft >= 0 {
		return fmt.Sprintf("%d%%", q.PrimaryLeft)
	}
	if b := strings.TrimSpace(q.BalanceText); b != "" {
		return b
	}
	if compact {
		return ""
	}
	return design.PickLocale(zh, "额度", "Quota")
}

// QuotaToneColor returns the semantic accent color for a remaining quota percentage.
func QuotaToneColor(q RuntimeQuotaSummary, p design.Palette) style.Color {
	if q.Status == "login_required" {
		return p.Wheat
	}
	if q.PrimaryLeft >= 0 {
		if q.PrimaryLeft <= 15 {
			return p.Berry
		}
		if q.PrimaryLeft <= 35 {
			return p.Wheat
		}
		return p.OkInk
	}
	return p.Muted
}

// TelemetryPopoverContent renders the context-window breakdown inside a floating design.Popover.
func TelemetryPopoverContent(p design.Palette, tel TelemetrySummary, lastTurnMs int64, zh bool, canCompact bool, onCompact func()) {
	fillCol := p.Accent
	if tel.ContextPct >= 90 {
		fillCol = p.Berry
	} else if tel.ContextPct >= 75 {
		fillCol = p.Wheat
	}
	myui.Column().
		Label("chat-telemetry-drawer").
		Style(style.Width(308), style.Padding(4, 6, 4, 6), style.Gap(8)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Text(locales.ChatContextWindow(), design.RoleMuted, p)
				myui.Textf("%d%% · %s / %s", tel.ContextPct, design.FormatCompactTokens(tel.ContextUsed), design.FormatCompactTokens(tel.ContextWindow)).
					Style(design.FontMono(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
			})
			myui.Box().Style(style.Width(style.Percent(100)), style.Height(4), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).Children(func() {
				pct := max(2, min(100, tel.ContextPct))
				myui.Box().Style(style.Width(style.Percent(float32(pct))), style.Height(4), style.Radius(2), style.Background(fillCol))
			})
			myui.Row().Style(style.Wrap(true), style.Gap(12), style.Align(style.Center)).Children(func() {
				renderTelemetryMetric(p, locales.ChatInput(), design.FormatCompactTokens(tel.UncachedInput))
				renderTelemetryMetric(p, locales.ChatCached(), design.FormatCompactTokens(tel.CachedRead))
				if tel.CacheHitPct > 0 {
					renderTelemetryMetric(p, design.PickLocale(zh, "缓存命中", "Cache hit"), fmt.Sprintf("%d%%", tel.CacheHitPct))
				}
				renderTelemetryMetric(p, locales.ChatOutput(), design.FormatCompactTokens(tel.Output))
				if tel.Reasoning > 0 {
					renderTelemetryMetric(p, locales.ChatReasoning(), design.FormatCompactTokens(tel.Reasoning))
				}
				if tel.TotalCostMicro > 0 {
					renderTelemetryMetric(p, locales.ChatCost(), FormatUSD(tel.TotalCostMicro))
				}
				if tel.LastCostMicro > 0 && tel.LastCostMicro != tel.TotalCostMicro {
					renderTelemetryMetric(p, design.PickLocale(zh, "本轮", "Last"), FormatUSD(tel.LastCostMicro))
				}
				if d := FormatDuration(lastTurnMs); d != "" {
					renderTelemetryMetric(p, locales.ChatTurn(), d)
				}
			})
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line), style.Padding(6, 0, 0, 0)).Children(func() {
				myui.Textf("%d %s", tel.Turns, locales.ChatTurns()).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint))
				cBtn := design.ActionButtonWithIcon("collapse", locales.ChatCompactCompact(), design.ButtonSecondary, p).
					Label("chat-telemetry-compact").
					Style(style.Height(24), style.PaddingX(8))
				if !canCompact || onCompact == nil {
					cBtn.AccessDisabled(true).Style(style.Cursor(style.CursorDefault), style.TextColor(p.Faint))
				} else {
					cBtn.OnClick(onCompact)
				}
			})
		})
}

// QuotaPopover renders the active runtime's live quota/balance card inside a floating design.Popover.
func QuotaPopover(p design.Palette, q RuntimeQuotaSummary, zh bool, onRefresh func()) {
	rtLabel := strings.TrimSpace(q.RuntimeLabel)
	if rtLabel == "" {
		rtLabel = strings.TrimSpace(q.RuntimeID)
	}
	if rtLabel == "" {
		rtLabel = design.PickLocale(zh, "当前引擎", "Active Runtime")
	}

	myui.Column().
		Label("chat-quota-popover-card").
		Style(style.Width(308), style.Padding(4, 6, 4, 6), style.Gap(8)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6), style.MinWidth(0), style.Grow(1)).Children(func() {
					if q.RuntimeID != "" {
						design.EngineLogo(q.RuntimeID, 15, p)
					} else {
						design.Icon("bolt", 13, p.Muted)
					}
					design.Ellipsis(rtLabel, design.RoleBody, p, style.FontWeight(design.FontWeightMedium), style.MinWidth(0))
					if plan := strings.TrimSpace(q.Plan); plan != "" {
						design.Tag(plan, design.TagToneNeutral, p)
					}
				})
				if onRefresh != nil {
					refBtn := design.IconButton("refresh", design.PickLocale(zh, "刷新额度", "Refresh quota"), q.Refreshing, p).
						Label("chat-quota-refresh")
					if q.Refreshing {
						refBtn.Disabled(true)
					}
					refBtn.OnClick(onRefresh)
				}
			})

			switch {
			case len(q.Windows) > 0:
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
					for _, w := range q.Windows {
						left := max(0, min(100, w.LeftPct))
						barCol := p.Leaf
						if left <= 15 {
							barCol = p.Berry
						} else if left <= 35 {
							barCol = p.Wheat
						}
						myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
								design.Text(w.Label, design.RoleCaption, p, style.TextColor(p.Muted))
								myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
									if w.ResetsAt != "" {
										design.Text(w.ResetsAt, design.RoleCaption, p, style.TextColor(p.Faint))
									}
									myui.Textf(design.PickLocale(zh, "剩余 %d%%", "%d%% left"), left).
										Style(design.FontMono(), style.FontSize(11), style.TextColor(barCol), style.SingleLine(true))
								})
							})
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(4), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).Children(func() {
								myui.Box().Style(style.Width(style.Percent(float32(max(2, left)))), style.Height(4), style.Radius(2), style.Background(barCol))
							})
						})
					}
				})
			case strings.TrimSpace(q.BalanceText) != "":
				myui.Row().
					Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Padding(6, 8, 6, 8), style.Radius(8), style.Background(p.Side)).
					Children(func() {
						design.Text(design.PickLocale(zh, "账户余额", "Account Balance"), design.RoleMuted, p)
						myui.Text(q.BalanceText).Style(design.FontMono(), style.FontSize(12.5), style.FontWeight(design.FontWeightSemibold), style.TextColor(p.Ink))
					})
			case q.Status == "login_required":
				myui.Row().
					Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6), style.Padding(6, 8, 6, 8), style.Radius(8), style.Background(p.Side)).
					Children(func() {
						design.Icon("key", 12.5, p.WarnInk)
						design.Text(design.PickLocale(zh, "请先登录该 Runtime 账号以查看实时额度。", "Sign in to this runtime to inspect live quota."), design.RoleCaption, p, style.TextColor(p.WarnInk), style.Grow(1), style.MinWidth(0), style.Wrap(true))
					})
			default:
				msg := strings.TrimSpace(q.Reason)
				if msg == "" {
					msg = design.PickLocale(zh, "暂未获取到额度数据，可点击右上角刷新重新探测。", "No live quota data yet. Click Refresh to probe.")
				}
				design.Text(msg, design.RoleCaption, p, style.TextColor(p.Muted), style.Wrap(true))
			}

			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line), style.Padding(6, 0, 0, 0)).
				Children(func() {
					statusTxt := design.PickLocale(zh, "实时额度", "Live Quota")
					if q.Refreshing {
						statusTxt = design.PickLocale(zh, "后台探测中…", "Refreshing in background…")
					}
					design.Text(statusTxt, design.RoleCaption, p, style.TextColor(p.Faint))
					if q.RuntimeID != "" {
						myui.Text(q.RuntimeID).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint))
					}
				})
		})
}
