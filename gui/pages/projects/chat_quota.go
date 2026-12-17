package projects

import (
	"fmt"
	"math"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func buildRuntimeQuotaSummary(s *shell.Shell, opts ChatComposerOptions, zh bool) chat.RuntimeQuotaSummary {
	rtID := strings.TrimSpace(opts.ActiveRuntime)
	summary := chat.RuntimeQuotaSummary{
		RuntimeID:    rtID,
		RuntimeLabel: RuntimeDisplayName(opts.Runtimes, rtID),
		PrimaryLeft:  -1,
	}
	if s != nil && s.Store != nil && s.Store.Catalog != nil && rtID != "" {
		summary.Refreshing = s.Store.Catalog.IsRuntimeRefreshing(rtID)
	}

	var matched *protocol.RuntimeInfo
	if s != nil && s.Store != nil && s.Store.Catalog != nil && rtID != "" {
		if rt, ok := s.Store.Catalog.RuntimeByID(rtID); ok {
			matched = &rt
		}
	}
	if matched == nil {
		for i := range opts.Runtimes {
			if sameRuntimeID(opts.Runtimes[i].Id, rtID) {
				cp := opts.Runtimes[i]
				matched = &cp
				break
			}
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
						resets = formatQuotaResetTime(*w.ResetsAt, zh)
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
			lbl := "Quota"
			if zh {
				lbl = "配额"
			}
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

func formatQuotaResetTime(unixSec int64, zh bool) string {
	if unixSec > 1e12 {
		unixSec /= 1000
	}
	t := time.Unix(unixSec, 0)
	rem := time.Until(t)
	if rem <= 0 {
		if zh {
			return "即将重置"
		}
		return "resets soon"
	}
	if rem < time.Hour {
		mins := max(1, int(rem.Minutes()))
		if zh {
			return fmt.Sprintf("%d 分钟后重置", mins)
		}
		return fmt.Sprintf("resets in %dm", mins)
	}
	if rem < 48*time.Hour {
		hrs := int(rem.Hours())
		mins := int(rem.Minutes()) % 60
		if zh {
			if mins > 0 {
				return fmt.Sprintf("%d小时%d分后重置", hrs, mins)
			}
			return fmt.Sprintf("%d小时后重置", hrs)
		}
		if mins > 0 {
			return fmt.Sprintf("resets in %dh %dm", hrs, mins)
		}
		return fmt.Sprintf("resets in %dh", hrs)
	}
	days := int(rem.Hours() / 24)
	if zh {
		return fmt.Sprintf("%d天后重置", days)
	}
	return fmt.Sprintf("resets in %dd", days)
}

func syncAllComposerPopoverLayers(s *shell.Shell, pg *Page) {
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
