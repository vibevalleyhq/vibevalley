package projects

import (
	"fmt"
	"math"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func buildRuntimeQuotaSummary(s *state.App, opts chatComposerOptions) chat.RuntimeQuotaSummary {
	rtID := strings.TrimSpace(opts.ActiveRuntime)
	summary := chat.RuntimeQuotaSummary{
		RuntimeID:    rtID,
		RuntimeLabel: runtimeDisplayName(opts.Runtimes, rtID),
		PrimaryLeft:  -1,
		Refreshing:   opts.RuntimeRefreshing,
	}

	var matched *protocol.RuntimeInfo
	for i := range opts.Runtimes {
		if sameRuntimeID(opts.Runtimes[i].Id, rtID) {
			cp := opts.Runtimes[i]
			matched = &cp
			break
		}
	}
	if matched == nil {
		return summary
	}
	if lbl := strings.TrimSpace(matched.Preset.Label); lbl != "" {
		summary.RuntimeLabel = lbl
	}

	if matched.Usage != nil {
		summary.Status = string(matched.Usage.Status)
		switch matched.Usage.Status {
		case protocol.AccountUsageStatusOk:
			if matched.Usage.Ok != nil {
				if matched.Usage.Ok.Subscription != nil {
					summary.Plan = strings.TrimSpace(*matched.Usage.Ok.Subscription)
				}
				for _, w := range matched.Usage.Ok.Windows {
					used := max(0, min(100, int(math.Round(float64(w.UsedPercent.Get())))))
					left := 100 - used
					resets := ""
					if w.ResetsAt != nil && *w.ResetsAt > 0 {
						resets = formatQuotaResetTime(*w.ResetsAt)
					}
					summary.Windows = append(summary.Windows, chat.QuotaWindowItem{
						Label:    w.Label,
						UsedPct:  used,
						LeftPct:  left,
						ResetsAt: resets,
					})
					if summary.PrimaryLeft < 0 || left < summary.PrimaryLeft {
						summary.PrimaryWindow = w.Label
						summary.PrimaryLeft = left
					}
				}
			}
		case protocol.AccountUsageStatusBalance:
			if matched.Usage.Balance != nil {
				var parts []string
				for _, b := range matched.Usage.Balance.Balances {
					parts = append(parts, formatQuotaBalance(b.Currency, float64(b.Amount.Get())))
				}
				summary.BalanceText = strings.Join(parts, " · ")
				if summary.Plan == "" {
					summary.Plan = strings.TrimSpace(matched.Usage.Balance.Provider)
				}
			}
		case protocol.AccountUsageStatusUnavailable:
			if matched.Usage.Unavailable != nil {
				summary.Reason = strings.TrimSpace(matched.Usage.Unavailable.Reason)
			}
		}
	}

	if summary.PrimaryLeft < 0 && matched.Quota != nil && matched.Quota.Left != nil {
		left := max(0, min(100, int(math.Round(float64(matched.Quota.Left.Get())))))
		summary.PrimaryLeft = left
		if len(summary.Windows) == 0 {
			lbl := locales.SettingsQuota()
			summary.Windows = append(summary.Windows, chat.QuotaWindowItem{
				Label:   lbl,
				UsedPct: 100 - left,
				LeftPct: left,
			})
		}
	}
	return summary
}

func formatQuotaBalance(currency string, amount float64) string {
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "USD", "$":
		return fmt.Sprintf("$%.2f", amount)
	case "CNY", "RMB", "¥":
		return fmt.Sprintf("¥%.2f", amount)
	case "":
		return fmt.Sprintf("%.2f", amount)
	default:
		return fmt.Sprintf("%.2f %s", amount, strings.ToUpper(strings.TrimSpace(currency)))
	}
}

func formatQuotaResetTime(unixSec int64) string {
	if unixSec > 1e12 {
		unixSec /= 1000
	}
	t := time.Unix(unixSec, 0)
	rem := time.Until(t)
	if rem <= 0 {
		return locales.NotesResetsSoon()
	}
	if rem < time.Hour {
		return locales.ChatQuotaResetsInMinutes(max(1, int(rem.Minutes())))
	}
	if rem < 48*time.Hour {
		hrs := int(rem.Hours())
		mins := int(rem.Minutes()) % 60
		if mins > 0 {
			return locales.ChatQuotaResetsInHoursMins(hrs, mins)
		}
		return locales.ChatQuotaResetsInHours(hrs)
	}
	return locales.ChatQuotaResetsInDays(int(rem.Hours() / 24))
}

func syncAllComposerPopoverLayers(s *state.App, pg *Page) {
	bind := func(id string, sig *myui.Signal[bool]) {
		open := sig != nil && sig.Peek()
		syncComposerPopoverLayer(s, id, open, func() {
			if sig != nil && sig.Peek() {
				sig.Set(false)
				pg.bumpDomains(s, DomainComposer)
			}
		})
	}
	bind("chat-model-popover", pg.ModelMenuSig)
	bind("chat-machine-popover", pg.MachineMenuSig)
	bind("chat-permission-popover", pg.ModeMenuSig)
	bind("chat-telemetry-popover", pg.TelemetryOpenSig)
	bind("chat-quota-popover", pg.QuotaOpenSig)
}
