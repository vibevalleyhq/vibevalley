package settings

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// RingTones lists the selectable Dynamic Island avatar ring colors in swatch order.
var RingTones = []string{"auto", "leaf", "wheat", "berry", "water"}

// AgentVisibilities lists the per-agent island visibility choices.
var AgentVisibilities = []string{"pinned", "normal", "alertsOnly", "muted"}

var islandInk = style.RGB(0x11, 0x10, 0x0E)
var islandCream = style.RGB(0xEE, 0xDC, 0xB2)

func ringColor(p design.Palette, tone string) style.Color {
	switch tone {
	case "leaf":
		return p.Leaf
	case "wheat":
		return p.Wheat
	case "berry":
		return p.Berry
	case "water":
		return p.Water
	default:
		return p.Muted
	}
}

func ringToneLabel(zh bool, tone string) string {
	switch tone {
	case "leaf":
		return tr(zh, "Leaf", "叶绿")
	case "wheat":
		return tr(zh, "Wheat", "麦黄")
	case "berry":
		return tr(zh, "Berry", "莓红")
	case "water":
		return tr(zh, "Water", "水蓝")
	default:
		return tr(zh, "Auto", "自动")
	}
}

func visibilityLabel(vis string) string {
	switch vis {
	case "pinned":
		return locales.SettingsPin()
	case "alertsOnly":
		return locales.SettingsAlerts()
	case "muted":
		return locales.SettingsHide()
	default:
		return locales.SettingsStandard()
	}
}

// IslandPreviewStripProps configures the live notch preview.
type IslandPreviewStripProps struct {
	Zh        bool
	Enabled   bool
	Style     string // "full" | "compact" | "minimal"
	HidePaths bool
	Agents    []IslandAgent
	Policies  map[string]IslandAgentPolicy
}

// previewAgents returns up to two non-muted agents, pinned first (stable by input order).
func previewAgents(agents []IslandAgent, policies map[string]IslandAgentPolicy) []IslandAgent {
	var visible []IslandAgent
	for _, a := range agents {
		if policies[a.ID].Visibility != "muted" {
			visible = append(visible, a)
		}
	}
	slices.SortStableFunc(visible, func(a, b IslandAgent) int {
		pa := policies[a.ID].Visibility == "pinned"
		pb := policies[b.ID].Visibility == "pinned"
		if pa == pb {
			return 0
		}
		if pa {
			return -1
		}
		return 1
	})
	if len(visible) > 2 {
		visible = visible[:2]
	}
	return visible
}

// IslandPreviewStrip renders `settings-island-preview`: the dark notch pill in the chosen
// compact style, honoring per-agent ring tone, pin/mute order, hide-paths and enabled dimming.
func IslandPreviewStrip(p design.Palette, props IslandPreviewStripProps) {
	agents := previewAgents(props.Agents, props.Policies)
	action := tr(props.Zh, "Editing file", "编辑文件")
	if !props.HidePaths {
		action += " · island.go"
	}
	opacity := float32(1)
	if !props.Enabled {
		opacity = 0.45
	}
	count := max(1, len(agents))
	myui.Row().
		Label("settings-island-preview").
		Style(
			style.NoShrink(true),
			style.Justify(style.Center),
			style.PaddingY(4),
			style.Opacity(opacity),
		).
		Children(func() {
			gap := float32(24)
			switch props.Style {
			case "compact":
				gap = 12
			case "minimal":
				gap = 8
			}
			myui.Row().
				Style(
					style.Height(28),
					style.PaddingX(12),
					style.Gap(gap),
					style.Align(style.Center),
					style.Radius(design.DefaultRadii.LG),
					style.Background(islandInk),
				).
				Children(func() {
					switch props.Style {
					case "compact":
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							design.StatusDot(6, p.Leaf)
							design.StatusDot(6, p.Wheat)
							mono(p, strconv.Itoa(count)+" "+tr(props.Zh, "working", "工作中"), 10, islandCream)
						})
						mono(p, "1 "+tr(props.Zh, "asking", "待回复"), 10, p.Wheat)
					case "minimal":
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							myui.Box().Style(style.Width(16), style.Height(4), style.Radius(design.DefaultRadii.Full), style.Background(p.Leaf))
							mono(p, strconv.Itoa(count), 10, islandCream)
						})
						design.StatusDot(6, p.Wheat)
					default:
						myui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
							for _, a := range agents {
								ag := a
								myui.Row().
									Style(
										style.Padding(1),
										style.Radius(design.DefaultRadii.Full),
										style.BorderWidth(2),
										style.BorderColor(ringColor(p, props.Policies[ag.ID].RingTone)),
									).
									Children(func() { design.AgentAvatar(ag.Name, ag.Role, 14, p) })
							}
							if len(agents) == 0 {
								myui.Box().Style(style.Width(16), style.Height(16), style.Radius(design.DefaultRadii.Full), style.BorderWidth(2), style.BorderColor(p.Leaf))
							}
						})
						design.Ellipsis(action, design.RoleCode, p, style.TextColor(islandCream), style.MinWidth(0))
					}
				})
		})
}

// AgentPolicyRowProps configures one row of the per-agent island policy table.
type AgentPolicyRowProps struct {
	Zh         bool
	Agent      IslandAgent
	Policy     IslandAgentPolicy
	Last       bool
	OnVis      func(agentID, visibility string)
	OnRingTone func(agentID, tone string)
	OnBadge    func(agentID string, show bool)
}

// AgentPolicyRow renders `settings-island-agent-<id>`: avatar + name + code, a visibility
// segmented control (`settings-island-agent-vis-<id>-<vis>`), five clickable color ring
// swatches (`settings-island-agent-ring-<id>-<tone>`) and a runtime badge toggle
// (`settings-island-agent-badge-<id>`).
func AgentPolicyRow(p design.Palette, props AgentPolicyRowProps) {
	a := props.Agent
	vis := props.Policy.Visibility
	if vis == "" {
		vis = "normal"
	}
	ring := props.Policy.RingTone
	if ring == "" {
		ring = "auto"
	}
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Padding(10, 16, 10, 16),
		style.Gap(12),
		style.Align(style.Center),
		style.Wrap(true),
	}
	if !props.Last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	myui.Row().Label("settings-island-agent-" + a.ID).Style(attrs...).Children(func() {
		myui.Row().Style(style.Grow(1), style.MinWidth(128), style.Gap(8), style.Align(style.Center)).Children(func() {
			design.AgentAvatar(a.Name, a.Role, 24, p)
			design.Ellipsis(a.Name, design.RoleBody, p, style.MinWidth(0))
			if a.Code != "" {
				design.Tag(a.Code, design.TagToneNeutral, p)
			}
		})
		opts := make([]design.SegmentedOption, 0, len(AgentVisibilities))
		for _, v := range AgentVisibilities {
			opts = append(opts, design.SegmentedOption{
				ID:        v,
				TestLabel: "settings-island-agent-vis-" + a.ID + "-" + v,
				Label:     visibilityLabel(v),
			})
		}
		visSel := myui.NewSignal(max(0, slices.IndexFunc(opts, func(o design.SegmentedOption) bool { return o.ID == vis })))
		design.Segmented(visSel, opts, false, p).OnChange(func() {
			if props.OnVis != nil {
				props.OnVis(a.ID, opts[visSel.Peek()].ID)
			}
		})
		myui.Row().Style(style.Width(112), style.Gap(6), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			for _, t := range RingTones {
				tone := t
				selected := tone == ring
				bw := float32(1)
				bc := p.Line
				if selected {
					bw, bc = 2, p.Ink
				}
				myui.ButtonBase().
					Label("settings-island-agent-ring-"+a.ID+"-"+tone).
					Tooltip(ringToneLabel(props.Zh, tone)).
					Style(
						style.Width(16),
						style.Height(16),
						style.Radius(design.DefaultRadii.Full),
						style.Background(ringColor(p, tone)),
						style.BorderWidth(bw),
						style.BorderColor(bc),
						style.Cursor(style.CursorPointer),
						style.Hover(style.BorderColor(p.Faint)),
						style.FocusVisible(style.BorderColor(p.Focus)),
					).
					OnClick(func() {
						if props.OnRingTone != nil {
							props.OnRingTone(a.ID, tone)
						}
					})
			}
		})
		badgeSig := myui.NewSignal(props.Policy.ShowRuntimeBadge)
		design.Switch(badgeSig, locales.SettingsBadge(), p).
			Label("settings-island-agent-badge-" + a.ID).
			OnChange(func() {
				if props.OnBadge != nil {
					props.OnBadge(a.ID, badgeSig.Peek())
				}
			})
	})
}

// AgentPolicyTable renders `settings-island-agents`: heading, column header and one
// AgentPolicyRow per agent. It renders nothing when there are no agents.
func AgentPolicyTable(p design.Palette, props IslandPanelProps) {
	if len(props.Agents) == 0 {
		return
	}
	myui.Column().
		Label("settings-island-agents").
		Style(style.Width(style.Percent(100)), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).
		Children(func() {
			FormBlock(p, locales.SettingsAgentDisplayPolicies(), locales.SettingsConfigurePerAgentIsland(), false, nil)
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.PaddingX(16),
					style.PaddingY(6),
					style.Gap(12),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					caption(p, locales.SettingsAgent(), 11, design.FontWeightRegular, p.Muted)
					myui.Row().Style(style.Gap(24)).Children(func() {
						caption(p, locales.SettingsVisibility(), 11, design.FontWeightRegular, p.Muted)
						caption(p, locales.SettingsRing(), 11, design.FontWeightRegular, p.Muted)
						caption(p, locales.SettingsBadge(), 11, design.FontWeightRegular, p.Muted)
					})
				})
			for i, a := range props.Agents {
				AgentPolicyRow(p, AgentPolicyRowProps{
					Zh:         props.Zh,
					Agent:      a,
					Policy:     props.AgentPolicies[a.ID],
					Last:       i == len(props.Agents)-1,
					OnVis:      props.OnAgentVis,
					OnRingTone: props.OnAgentRingTone,
					OnBadge:    props.OnAgentBadge,
				})
			}
		})
}

// IslandAgentsPanel renders the dedicated `灵动岛 / 队友策略` sub-pane.
func IslandAgentsPanel(p design.Palette, props IslandPanelProps) {
	myui.Column().
		Label("settings-island-agents-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, tr(props.Zh, "Teammate Priority", "队友优先级"), tr(props.Zh, "Pinned first on notch", "置顶优先居左"), func() {
				if len(props.Agents) == 0 {
					Row(p, tr(props.Zh, "No teammates", "暂无队友"), "", true, nil)
					return
				}
				for i, a := range props.Agents {
					AgentPolicyRow(p, AgentPolicyRowProps{
						Zh:         props.Zh,
						Agent:      a,
						Policy:     props.AgentPolicies[a.ID],
						Last:       i == len(props.Agents)-1,
						OnVis:      props.OnAgentVis,
						OnRingTone: props.OnAgentRingTone,
						OnBadge:    props.OnAgentBadge,
					})
				}
			})
		})
}

// IslandPanel renders the Dynamic Island settings panel with live notch stage and concise <=5-char labels.
func IslandPanel(p design.Palette, props IslandPanelProps) {
	triggerMode := props.IslandTriggerMode
	if triggerMode == "" {
		triggerMode = "active"
	}
	compactStyle := props.IslandCompactStyle
	if compactStyle == "" {
		compactStyle = "full"
	}
	showTable := !props.OmitAgentTable && len(props.Agents) > 0

	myui.Column().
		Label("settings-island").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, tr(props.Zh, "Dynamic Island", "刘海样式"), tr(props.Zh, "This device only", "仅当前设备"), func() {
				// Top live notch stage (matches approved v3 UX prototype).
				myui.Column().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(16, 16, 12, 16),
						style.Gap(6),
						style.Align(style.Center),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Dynamic(func() {
							IslandPreviewStrip(p, IslandPreviewStripProps{
								Zh:        props.Zh,
								Enabled:   props.IslandEnabled == nil || props.IslandEnabled.Get(),
								Style:     compactStyle,
								HidePaths: props.IslandHidePaths != nil && props.IslandHidePaths.Get(),
								Agents:    props.Agents,
								Policies:  props.AgentPolicies,
							})
						})
						caption(p, tr(props.Zh, "Live compact notch preview", "收起态实时预览"), 11.5, 400, p.Faint)
					})

				Row(p, tr(props.Zh, "Enable Island", "启用灵动岛"), locales.SettingsDisplayActiveAndWaiting(), false, func() {
					if props.IslandEnabled != nil {
						design.Switch(props.IslandEnabled, tr(props.Zh, "Enable Island", "启用灵动岛"), p).
							Label("settings-island-enabled")
					}
				})
				Row(p, tr(props.Zh, "Trigger", "出现时机"), tr(props.Zh, "Auto-hide when idle to reduce distraction", "空闲时自动收起，减少视觉打扰"), false, func() {
					triggerOpts := []design.SegmentedOption{
						{ID: "active", TestLabel: "settings-island-trigger-active", Label: tr(props.Zh, "Active", "活跃时")},
						{ID: "alerts", TestLabel: "settings-island-trigger-alerts", Label: tr(props.Zh, "Alerts", "仅告警")},
						{ID: "always", TestLabel: "settings-island-trigger-always", Label: tr(props.Zh, "Always", "常驻")},
					}
					triggerSel := myui.NewSignal(max(0, slices.IndexFunc(triggerOpts, func(o design.SegmentedOption) bool { return o.ID == triggerMode })))
					design.Segmented(triggerSel, triggerOpts, false, p).OnChange(func() {
						if props.OnSelectTriggerMode != nil {
							props.OnSelectTriggerMode(triggerOpts[triggerSel.Peek()].ID)
						}
					})
				})
				Row(p, tr(props.Zh, "Style", "收起样式"), "", false, func() {
					styleOpts := []design.SegmentedOption{
						{ID: "full", TestLabel: "settings-island-style-full", Label: tr(props.Zh, "Avatars", "头像动作")},
						{ID: "compact", TestLabel: "settings-island-style-compact", Label: tr(props.Zh, "Dots", "计数点")},
						{ID: "minimal", TestLabel: "settings-island-style-minimal", Label: tr(props.Zh, "Minimal", "极简条")},
					}
					styleSel := myui.NewSignal(max(0, slices.IndexFunc(styleOpts, func(o design.SegmentedOption) bool { return o.ID == compactStyle })))
					design.Segmented(styleSel, styleOpts, false, p).OnChange(func() {
						if props.OnSelectCompactStyle != nil {
							props.OnSelectCompactStyle(styleOpts[styleSel.Peek()].ID)
						}
					})
				})
				Row(p, tr(props.Zh, "Screen Privacy", "录屏脱敏"), locales.SettingsShowOnlyActivityCategories(), !showTable && props.RenderAgentPolicies == nil, func() {
					if props.IslandHidePaths != nil {
						design.Switch(props.IslandHidePaths, tr(props.Zh, "Screen Privacy", "录屏脱敏"), p).
							Label("settings-island-hide-paths")
					}
				})
				if showTable {
					AgentPolicyTable(p, props)
				}
				if props.RenderAgentPolicies != nil {
					props.RenderAgentPolicies()
				}
			})
		})
}
