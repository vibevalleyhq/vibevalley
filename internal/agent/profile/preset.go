package profile

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

const (
	DefaultOrchestratorID = "orchestrator"
	OrchestratorRuntimeID = "vibevalley"
)

// PresetSupport holds localized prose and capability overrides from presets.json.
type PresetSupport struct {
	Steer           bool                              `json:"steer"`
	Refused         map[protocol.SessionOption]string `json:"refused"`
	Capabilities    []protocol.RuntimeCapability      `json:"capabilities"`
	InProcess       bool                              `json:"inProcess"`
	InSessionConfig bool                              `json:"inSessionConfig"`
}

// RuntimePresets is the decoded form of assets/presets[.en].json.
type RuntimePresets struct {
	DefaultSettings protocol.RuntimeSettings `json:"defaultSettings"`
	FallbackPreset  protocol.RuntimePreset   `json:"fallbackPreset"`
	RuntimePresets  []protocol.RuntimePreset `json:"runtimePresets"`
	RuntimeSupport  map[string]PresetSupport `json:"runtimeSupport"`
	RuntimeIDs      []string                 `json:"runtimeIds"`
}

var (
	presetsOnceZH sync.Once
	presetsZH     RuntimePresets
	presetsOnceEN sync.Once
	presetsEN     RuntimePresets
)

// LoadRuntimePresets returns the localized runtime presets for locale ("en" or "zh").
func LoadRuntimePresets(locale string) *RuntimePresets {
	if strings.EqualFold(locale, "en") {
		presetsOnceEN.Do(func() {
			raw, err := ReadEmbeddedAsset("presets.en.json")
			if err != nil {
				panic("profile: missing presets.en.json: " + err.Error())
			}
			if err := json.Unmarshal(raw, &presetsEN); err != nil {
				panic("profile: invalid presets.en.json: " + err.Error())
			}
		})
		return &presetsEN
	}
	presetsOnceZH.Do(func() {
		raw, err := ReadEmbeddedAsset("presets.json")
		if err != nil {
			panic("profile: missing presets.json: " + err.Error())
		}
		if err := json.Unmarshal(raw, &presetsZH); err != nil {
			panic("profile: invalid presets.json: " + err.Error())
		}
	})
	return &presetsZH
}

// DefaultSettings returns a fresh copy of the default RuntimeSettings.
func DefaultSettings() protocol.RuntimeSettings {
	base := LoadRuntimePresets("zh").DefaultSettings
	base.Env = make(map[string]string)
	return base
}

// RuntimeIDs returns every known runtime id in display order.
func RuntimeIDs() []string {
	ids := make([]string, 0, 12)
	ids = append(ids, LoadRuntimePresets("zh").RuntimeIDs...)
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		seen[id] = struct{}{}
	}
	for _, spec := range oarcore.BuiltinRuntimeSpecs {
		if _, ok := seen[spec.ID]; !ok {
			ids = append(ids, spec.ID)
			seen[spec.ID] = struct{}{}
		}
	}
	return ids
}

// RuntimeLabel returns the localized display label for a runtime id.
func RuntimeLabel(runtimeID, locale string) string {
	for _, p := range LoadRuntimePresets(locale).RuntimePresets {
		if p.Id == runtimeID {
			return p.Label
		}
	}
	return runtimeID
}

// PresetOf returns the preset metadata for runtimeID, falling back to FallbackPreset.
func PresetOf(runtimeID, locale string) protocol.RuntimePreset {
	p := LoadRuntimePresets(locale)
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
func SupportOf(runtimeID, locale string) protocol.RuntimeSupport {
	presets := LoadRuntimePresets(locale)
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
		if spec.ID == OrchestratorRuntimeID {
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
		for k, v := range preset.Refused {
			refused[k] = v
		}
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
func Yuan(cny float64) string {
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
func MoneyStop(info *protocol.RuntimeInfo, locale string) string {
	if info == nil {
		return ""
	}
	if info.Usage != nil {
		switch info.Usage.Status {
		case protocol.AccountUsageStatusOk:
			if info.Usage.Ok != nil && len(info.Usage.Ok.Windows) > 0 {
				groups := groupWindows(info.Usage.Ok.Windows)
				var exhausted []*protocol.UsageWindow
				for i := range groups {
					if w := exhaustedWindow(&groups[i]); w != nil {
						exhausted = append(exhausted, w)
					}
				}
				if len(groups) > 0 && len(exhausted) == len(groups) {
					earliest := exhausted[0]
					earliestAt := int64(math.MaxInt64)
					if earliest.ResetsAt != nil && *earliest.ResetsAt != 0 {
						earliestAt = *earliest.ResetsAt
					}
					for _, w := range exhausted[1:] {
						at := int64(math.MaxInt64)
						if w.ResetsAt != nil && *w.ResetsAt != 0 {
							at = *w.ResetsAt
						}
						if at < earliestAt {
							earliest = w
							earliestAt = at
						}
					}
					resets := ""
					if earliest.ResetsAt != nil && *earliest.ResetsAt != 0 {
						t := time.UnixMilli(*earliest.ResetsAt).Local()
						resets = fmt.Sprintf("（%d月%d日 %02d:%02d 重置）", int(t.Month()), t.Day(), t.Hour(), t.Minute())
					}
					return fmt.Sprintf("%s 的 %s 额度已用完%s", RuntimeLabel(info.Id, locale), earliest.Label, resets)
				}
			}
		case protocol.AccountUsageStatusBalance:
			if b := info.Usage.Balance; b != nil && len(b.Balances) > 0 {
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
		}
	}
	var budget, spent float64
	if info.Settings.DailyBudget != nil {
		budget = float64(*info.Settings.DailyBudget)
	}
	if info.SpentToday != nil {
		spent = float64(*info.SpentToday)
	}
	if budget > 0 && spent >= budget {
		return fmt.Sprintf("今日花费已达上限（已花 %s / 上限 %s）", Yuan(spent), Yuan(budget))
	}
	return ""
}

// QuotaLeft returns the best remaining quota percentage across independent window groups.
func QuotaLeft(usage *protocol.AccountUsage) (float64, bool) {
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
func QuotaOf(usage *protocol.AccountUsage) *protocol.RuntimeQuota {
	if usage == nil {
		return nil
	}
	left, hasLeft := QuotaLeft(usage)
	var leftPtr *protocol.JsNumber
	if hasLeft {
		v := protocol.JsNumber(left)
		leftPtr = &v
	}
	text := QuotaText(usage)
	return &protocol.RuntimeQuota{Left: leftPtr, Text: text}
}

// QuotaText summarizes AccountUsage into a human-readable string.
func QuotaText(usage *protocol.AccountUsage) string {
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
		if left, ok := QuotaLeft(usage); ok {
			return fmt.Sprintf("剩余约 %.0f%%", left)
		}
		return "可用"
	default:
		return "暂无额度信息"
	}
}

// Candidate pairs an Agent profile with its probed RuntimeInfo and blocking problems.
type Candidate struct {
	Agent    protocol.Agent
	Info     *protocol.RuntimeInfo
	Blocking []protocol.AgentProblem
}

func (c Candidate) Usable() bool {
	return c.Agent.Enabled && c.Agent.Mode == protocol.AgentExecutionModeManaged && len(c.Blocking) == 0
}

// ChooseAgent implements VibeValley's documented profile selection order:
// 1. Explicitly named profile (by id, code, or name)
// 2. First usable profile on explicitly named runtime
// 3. UI-selected profile
// 4. Managed worker whose tags match the most terms in issueText
func ChooseAgent(candidates []Candidate, explicitAgent, explicitRuntime, selectedProfile, issueText string) *Candidate {
	findByKey := func(key string) *Candidate {
		k := strings.TrimSpace(key)
		if k == "" {
			return nil
		}
		for i := range candidates {
			a := candidates[i].Agent
			if a.Id == k || strings.EqualFold(a.Code, k) || a.Name == k {
				return &candidates[i]
			}
		}
		return nil
	}
	if explicitAgent != "" {
		if c := findByKey(explicitAgent); c != nil {
			return c
		}
	}
	if rt := strings.TrimSpace(explicitRuntime); rt != "" {
		bare := strings.TrimPrefix(rt, "acp:")
		for i := range candidates {
			if candidates[i].Usable() && strings.TrimPrefix(candidates[i].Agent.Runtime, "acp:") == bare {
				return &candidates[i]
			}
		}
	}
	if selectedProfile != "" {
		if c := findByKey(selectedProfile); c != nil && c.Usable() {
			return c
		}
	}

	lowerText := strings.ToLower(issueText)
	type scored struct {
		idx   int
		hits  int
		quota float64
	}
	var usable []scored
	for i := range candidates {
		if !candidates[i].Usable() || candidates[i].Agent.Role != protocol.AgentRoleWorker {
			continue
		}
		hits := 0
		for _, tag := range candidates[i].Agent.Tags {
			t := strings.ToLower(strings.TrimSpace(tag))
			if t != "" && strings.Contains(lowerText, t) {
				hits++
			}
		}
		q := 50.0
		if candidates[i].Info != nil {
			if left, ok := QuotaLeft(candidates[i].Info.Usage); ok {
				q = left
			}
		}
		usable = append(usable, scored{idx: i, hits: hits, quota: q})
	}
	if len(usable) == 0 {
		return nil
	}
	sort.SliceStable(usable, func(i, j int) bool {
		if usable[i].hits != usable[j].hits {
			return usable[i].hits > usable[j].hits
		}
		return usable[i].quota > usable[j].quota
	})
	return &candidates[usable[0].idx]
}

// AgentProblems inspects an Agent against its RuntimeInfo and returns blocking/warning problems.
func AgentProblems(agent *protocol.Agent, info *protocol.RuntimeInfo, locale string) []protocol.AgentProblem {
	var out []protocol.AgentProblem
	if !agent.Enabled {
		out = append(out, protocol.AgentProblem{
			Field: "enabled",
			Level: protocol.AgentProblemLevelError,
			Text:  fmt.Sprintf("档案「%s」已停用", agent.Name),
		})
	}
	if agent.Mode == protocol.AgentExecutionModeExternal {
		return out
	}
	if info == nil {
		out = append(out, protocol.AgentProblem{
			Field: "runtime",
			Level: protocol.AgentProblemLevelError,
			Text:  fmt.Sprintf("运行环境「%s」不可用", agent.Runtime),
		})
		return out
	}
	if !info.Settings.Enabled {
		out = append(out, protocol.AgentProblem{
			Field: "runtime",
			Level: protocol.AgentProblemLevelError,
			Text:  fmt.Sprintf("运行环境「%s」已停用", RuntimeLabel(info.Id, locale)),
		})
	}
	switch info.Installation.Status {
	case protocol.InstallationStatusNotFound:
		out = append(out, protocol.AgentProblem{
			Field: "runtime",
			Level: protocol.AgentProblemLevelError,
			Text:  fmt.Sprintf("未安装 %s", RuntimeLabel(info.Id, locale)),
		})
	case protocol.InstallationStatusUnsupported:
		reason := "不可用"
		if info.Installation.Unsupported != nil && info.Installation.Unsupported.Reason != "" {
			reason = info.Installation.Unsupported.Reason
		}
		out = append(out, protocol.AgentProblem{
			Field: "runtime",
			Level: protocol.AgentProblemLevelError,
			Text:  reason,
		})
	}
	if stop := MoneyStop(info, locale); stop != "" {
		out = append(out, protocol.AgentProblem{
			Field: "runtime",
			Level: protocol.AgentProblemLevelError,
			Text:  stop,
		})
	}
	return out
}
