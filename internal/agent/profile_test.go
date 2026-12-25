package agent

import (
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestPresetsSupportQuotaAndMoneyStop(t *testing.T) {
	for _, locale := range []string{"zh", "en"} {
		presets := loadRuntimePresets(locale)
		if len(presets.RuntimePresets) == 0 {
			t.Fatalf("LoadRuntimePresets(%q) returned empty presets", locale)
		}
		claudePreset := presetOf("claude", locale)
		if claudePreset.Id != "claude" || claudePreset.Label == "" {
			t.Fatalf("PresetOf(claude, %q) = %+v", locale, claudePreset)
		}
		fallback := presetOf("unknown-runtime", locale)
		if fallback.Id != "unknown-runtime" || fallback.Label != "unknown-runtime" {
			t.Fatalf("PresetOf(unknown-runtime, %q) = %+v", locale, fallback)
		}
		sup := supportOf("claude", locale)
		if sup.Refused == nil {
			t.Fatalf("SupportOf(claude, %q) nil Refused", locale)
		}
	}

	usage := protocol.NewAccountUsageOk(protocol.AccountUsageOk{
		Windows: []protocol.UsageWindow{
			{Label: "5h", UsedPercent: 25},
		},
	})
	quota := quotaOf(&usage)
	if quota == nil || quota.Left == nil || float64(*quota.Left) != 75.0 {
		t.Fatalf("expected 75%% quota left, got %+v", quota)
	}

	budget := protocol.JsNumber(10.0)
	spent := protocol.JsNumber(12.0)
	info := protocol.RuntimeInfo{
		Id:         "claude",
		Usage:      &usage,
		Settings:   protocol.RuntimeSettings{Enabled: true, DailyBudget: &budget},
		SpentToday: &spent,
	}
	if stop := moneyStop(&info, "zh"); stop == "" {
		t.Fatal("expected MoneyStop when daily spend >= budget")
	}
}
