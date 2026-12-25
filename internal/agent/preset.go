package agent

import (
	"fmt"
	"maps"
	"math"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

const orchestratorRuntimeID = "vivian"

// PresetSupport holds localized prose and capability overrides from presets.json.
type presetSupport struct {
	Steer           bool                              `json:"steer"`
	Refused         map[protocol.SessionOption]string `json:"refused"`
	Capabilities    []protocol.RuntimeCapability      `json:"capabilities"`
	InProcess       bool                              `json:"inProcess"`
	InSessionConfig bool                              `json:"inSessionConfig"`
}

// RuntimePresets is the decoded form of assets/presets[.en].json.
type runtimePresets struct {
	DefaultSettings protocol.RuntimeSettings `json:"defaultSettings"`
	FallbackPreset  protocol.RuntimePreset   `json:"fallbackPreset"`
	RuntimePresets  []protocol.RuntimePreset `json:"runtimePresets"`
	RuntimeSupport  map[string]presetSupport `json:"runtimeSupport"`
	RuntimeIDs      []string                 `json:"runtimeIds"`
}

var (
	presetsOnceZH sync.Once
	presetsZH     runtimePresets
	presetsOnceEN sync.Once
	presetsEN     runtimePresets
)

// LoadRuntimePresets returns the localized runtime presets for locale ("en" or "zh").
func loadRuntimePresets(locale string) *runtimePresets {
	if strings.EqualFold(locale, "en") {
		presetsOnceEN.Do(func() {
			p, err := assets.ReadServerJSON[runtimePresets]("agent/presets.en.json")
			if err != nil {
				panic("profile: invalid presets.en.json: " + err.Error())
			}
			presetsEN = p
		})
		return &presetsEN
	}
	presetsOnceZH.Do(func() {
		p, err := assets.ReadServerJSON[runtimePresets]("agent/presets.json")
		if err != nil {
			panic("profile: invalid presets.json: " + err.Error())
		}
		presetsZH = p
	})
	return &presetsZH
}

// RuntimeLabel returns the localized display label for a runtime id.
func runtimeLabel(runtimeID, locale string) string {
	for _, p := range loadRuntimePresets(locale).RuntimePresets {
		if p.Id == runtimeID {
			return p.Label
		}
	}
	return runtimeID
}

// PresetOf returns the preset metadata for runtimeID, falling back to FallbackPreset.
func presetOf(runtimeID, locale string) protocol.RuntimePreset {
	p := loadRuntimePresets(locale)
	for _, item := range p.RuntimePresets {
		if item.Id == runtimeID {
			return item
		}
	}
	fb := p.FallbackPreset
	fb.Id = runtimeID
	fb.Label = runtimeID
	return fb
}

func sessionOptionOf(opt oarcore.RefusableOption) (protocol.SessionOption, bool) {
	switch opt {
	case oarcore.OptSystemPrompt:
		return protocol.SessionOptionSystemPrompt, true
	case oarcore.OptAppendSystemPrompt:
		return protocol.SessionOptionAppendSystemPrompt, true
	case oarcore.OptEffort:
		return protocol.SessionOptionEffort, true
	case oarcore.OptDisallowedTools:
		return protocol.SessionOptionDisallowedTools, true
	default:
		return "", false
	}
}

// SupportOf returns runtime capability and refused-option metadata prior to probing.
func supportOf(runtimeID, locale string) protocol.RuntimeSupport {
	presets := loadRuntimePresets(locale)
	preset, hasPreset := presets.RuntimeSupport[runtimeID]

	if spec, ok := oarcore.LookupRuntimeSpec(runtimeID); ok {
		refused := make(map[protocol.SessionOption]string)
		for _, opt := range oarcore.RuntimeRefusedOptions(runtimeID) {
			key, mapped := sessionOptionOf(opt)
			if !mapped {
				continue
			}
			reason := ""
			if hasPreset {
				reason = preset.Refused[key]
			}
			if reason == "" {
				reason = fmt.Sprintf("%s does not support %s", spec.DisplayName, string(key))
			}
			refused[key] = reason
		}
		var caps []protocol.RuntimeCapability
		if hasPreset {
			caps = append(caps, preset.Capabilities...)
		}
		if oarcore.RuntimeTakesManualCompaction(spec.ID) {
			caps = append(caps, protocol.RuntimeCapabilityCompact)
		}
		if spec.ID == orchestratorRuntimeID {
			caps = append(caps, protocol.RuntimeCapabilityCodeMode)
		}
		return protocol.RuntimeSupport{
			Steer:           spec.Capabilities.Steer,
			Refused:         refused,
			Capabilities:    caps,
			InProcess:       spec.InProcess,
			InSessionConfig: spec.Capabilities.ConfigOptions,
		}
	}
	if hasPreset {
		refused := make(map[protocol.SessionOption]string, len(preset.Refused))
		maps.Copy(refused, preset.Refused)
		caps := append([]protocol.RuntimeCapability(nil), preset.Capabilities...)
		return protocol.RuntimeSupport{
			Steer:           preset.Steer,
			Refused:         refused,
			Capabilities:    caps,
			InProcess:       preset.InProcess,
			InSessionConfig: preset.InSessionConfig,
		}
	}
	return protocol.RuntimeSupport{
		Refused:      make(map[protocol.SessionOption]string),
		Capabilities: []protocol.RuntimeCapability{},
	}
}

// Yuan formats CNY spend into concise prose.
func yuan(cny float64) string {
	if cny > 0 && cny < 0.01 {
		return "不到 ¥0.01"
	}
	return fmt.Sprintf("¥%.2f", cny)
}

type windowGroup struct {
	name    string
	windows []protocol.UsageWindow
}

func groupWindows(windows []protocol.UsageWindow) []windowGroup {
	var groups []windowGroup
	for _, w := range windows {
		name := ""
		if prefix, _, ok := strings.Cut(w.Label, " · "); ok {
			name = strings.TrimSpace(prefix)
		}
		idx := -1
		for i := range groups {
			if groups[i].name == name {
				idx = i
				break
			}
		}
		if idx >= 0 {
			groups[idx].windows = append(groups[idx].windows, w)
		} else {
			groups = append(groups, windowGroup{name: name, windows: []protocol.UsageWindow{w}})
		}
	}
	return groups
}

func exhaustedWindow(g *windowGroup) *protocol.UsageWindow {
	for i := range g.windows {
		if float64(g.windows[i].UsedPercent) >= 100.0 {
			return &g.windows[i]
		}
	}
	return nil
}

// MoneyStop returns the reason a runtime cannot take work due to quota/balance/daily budget,
// or "" when allowed.
func moneyStop(info *protocol.RuntimeInfo, locale string) string {
	if info == nil {
		return ""
	}
	if reason := usageStopReason(info, locale); reason != "" {
		return reason
	}
	var budget, spent float64
	if info.Settings.DailyBudget != nil {
		budget = float64(*info.Settings.DailyBudget)
	}
	if info.SpentToday != nil {
		spent = float64(*info.SpentToday)
	}
	if budget > 0 && spent >= budget {
		return fmt.Sprintf("今日花费已达上限（已花 %s / 上限 %s）", yuan(spent), yuan(budget))
	}
	return ""
}

func usageStopReason(info *protocol.RuntimeInfo, locale string) string {
	if info.Usage == nil {
		return ""
	}
	switch info.Usage.Status {
	case protocol.AccountUsageStatusOk:
		return exhaustedWindowReason(info, locale)
	case protocol.AccountUsageStatusBalance:
		b := info.Usage.Balance
		if b == nil || len(b.Balances) == 0 {
			return ""
		}
		allZero := true
		for _, item := range b.Balances {
			if float64(item.Amount) > 0 {
				allZero = false
				break
			}
		}
		if !b.Available || allZero {
			return fmt.Sprintf("%s 余额不足", b.Provider)
		}
	}
	return ""
}

func exhaustedWindowReason(info *protocol.RuntimeInfo, locale string) string {
	if info.Usage.Ok == nil || len(info.Usage.Ok.Windows) == 0 {
		return ""
	}
	groups := groupWindows(info.Usage.Ok.Windows)
	var exhausted []*protocol.UsageWindow
	for i := range groups {
		if w := exhaustedWindow(&groups[i]); w != nil {
			exhausted = append(exhausted, w)
		}
	}
	if len(groups) == 0 || len(exhausted) != len(groups) {
		return ""
	}
	earliest := exhausted[0]
	earliestAt := resetTimeOrMax(earliest)
	for _, w := range exhausted[1:] {
		if at := resetTimeOrMax(w); at < earliestAt {
			earliest, earliestAt = w, at
		}
	}
	resets := ""
	if earliest.ResetsAt != nil && *earliest.ResetsAt != 0 {
		t := time.UnixMilli(*earliest.ResetsAt).Local()
		resets = fmt.Sprintf("（%d月%d日 %02d:%02d 重置）", int(t.Month()), t.Day(), t.Hour(), t.Minute())
	}
	return fmt.Sprintf("%s 的 %s 额度已用完%s", runtimeLabel(info.Id, locale), earliest.Label, resets)
}

func resetTimeOrMax(w *protocol.UsageWindow) int64 {
	if w.ResetsAt != nil && *w.ResetsAt != 0 {
		return *w.ResetsAt
	}
	return math.MaxInt64
}

// QuotaLeft returns the best remaining quota percentage across independent window groups.
func quotaLeft(usage *protocol.AccountUsage) (float64, bool) {
	if usage == nil || usage.Status != protocol.AccountUsageStatusOk || usage.Ok == nil || len(usage.Ok.Windows) == 0 {
		return 0, false
	}
	groups := groupWindows(usage.Ok.Windows)
	best := -1.0
	for _, g := range groups {
		minLeft := math.Inf(1)
		for _, w := range g.windows {
			left := 100.0 - float64(w.UsedPercent)
			if left < minLeft {
				minLeft = left
			}
		}
		if minLeft < 0 {
			minLeft = 0
		}
		if minLeft > best {
			best = minLeft
		}
	}
	if best < 0 {
		return 0, false
	}
	return best, true
}

// QuotaOf constructs the wire RuntimeQuota summary from usage.
func quotaOf(usage *protocol.AccountUsage) *protocol.RuntimeQuota {
	if usage == nil {
		return nil
	}
	left, hasLeft := quotaLeft(usage)
	var leftPtr *protocol.JsNumber
	if hasLeft {
		v := protocol.JsNumber(left)
		leftPtr = &v
	}
	text := quotaText(usage)
	return &protocol.RuntimeQuota{Left: leftPtr, Text: text}
}

// QuotaText summarizes AccountUsage into a human-readable string.
func quotaText(usage *protocol.AccountUsage) string {
	if usage == nil {
		return "暂无额度信息"
	}
	switch usage.Status {
	case protocol.AccountUsageStatusLoginRequired:
		return "未登录"
	case protocol.AccountUsageStatusUnavailable:
		if usage.Unavailable != nil && usage.Unavailable.Reason != "" {
			return "无法读取额度：" + usage.Unavailable.Reason
		}
		return "无法读取额度"
	case protocol.AccountUsageStatusBalance:
		if usage.Balance == nil || len(usage.Balance.Balances) == 0 {
			return "余额未知"
		}
		parts := make([]string, len(usage.Balance.Balances))
		for i, b := range usage.Balance.Balances {
			sign := b.Currency + " "
			switch b.Currency {
			case "CNY":
				sign = "¥"
			case "USD":
				sign = "$"
			}
			parts[i] = fmt.Sprintf("%s%.2f", sign, float64(b.Amount))
		}
		return fmt.Sprintf("%s 余额 %s", usage.Balance.Provider, strings.Join(parts, " / "))
	case protocol.AccountUsageStatusOk:
		if left, ok := quotaLeft(usage); ok {
			return fmt.Sprintf("剩余约 %.0f%%", left)
		}
		return "可用"
	default:
		return "暂无额度信息"
	}
}
