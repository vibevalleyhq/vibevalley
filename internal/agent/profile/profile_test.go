package profile

import (
	"slices"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/oar"
)

func TestPresetsSupportQuotaAndMoneyStop(t *testing.T) {
	for _, locale := range []string{"zh", "en"} {
		presets := LoadRuntimePresets(locale)
		if len(presets.RuntimePresets) == 0 {
			t.Fatalf("LoadRuntimePresets(%q) returned empty presets", locale)
		}
		claudePreset := PresetOf("claude", locale)
		if claudePreset.Id != "claude" || claudePreset.Label == "" {
			t.Fatalf("PresetOf(claude, %q) = %+v", locale, claudePreset)
		}
		fallback := PresetOf("unknown-runtime", locale)
		if fallback.Id != "unknown-runtime" || fallback.Label != "unknown-runtime" {
			t.Fatalf("PresetOf(unknown-runtime, %q) = %+v", locale, fallback)
		}
		sup := SupportOf("claude", locale)
		if sup.Refused == nil {
			t.Fatalf("SupportOf(claude, %q) nil Refused", locale)
		}
	}

	usage := protocol.NewAccountUsageOk(protocol.AccountUsageOk{
		Windows: []protocol.UsageWindow{
			{Label: "5h", UsedPercent: 25},
		},
	})
	quota := QuotaOf(&usage)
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
	if stop := MoneyStop(&info, "zh"); stop == "" {
		t.Fatal("expected MoneyStop when daily spend >= budget")
	}
}

func TestRuntimePresetsSSOTParityWithOAR(t *testing.T) {
	zh := LoadRuntimePresets("zh")
	en := LoadRuntimePresets("en")
	if !slices.Equal(zh.RuntimeIDs, en.RuntimeIDs) {
		t.Fatalf("presets.json and presets.en.json runtimeIds drift:\n  zh=%v\n  en=%v", zh.RuntimeIDs, en.RuntimeIDs)
	}
	for _, tc := range []struct {
		locale string
		p      *RuntimePresets
	}{
		{"zh", zh},
		{"en", en},
	} {
		presetIDs := make(map[string]bool, len(tc.p.RuntimePresets))
		for _, item := range tc.p.RuntimePresets {
			presetIDs[item.Id] = true
		}
		for _, id := range tc.p.RuntimeIDs {
			if !presetIDs[id] {
				t.Errorf("[%s] runtimeId %q missing from runtimePresets", tc.locale, id)
			}
			if _, ok := tc.p.RuntimeSupport[id]; !ok {
				t.Errorf("[%s] runtimeId %q missing from runtimeSupport", tc.locale, id)
			}
		}
		for _, desc := range oar.AllRuntimeDescriptors() {
			if desc.ID == "scripted" {
				continue
			}
			if !slices.Contains(tc.p.RuntimeIDs, desc.ID) {
				t.Errorf("[%s] oar runtime descriptor %q missing from runtimeIds", tc.locale, desc.ID)
			}
		}
		kimi := PresetOf("kimi", tc.locale)
		if strings.Contains(strings.ToLower(kimi.Blurb), "acp") {
			t.Errorf("[%s] kimi preset blurb still mentions ACP: %q", tc.locale, kimi.Blurb)
		}
	}
}
