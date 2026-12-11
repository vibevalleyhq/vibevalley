package settings

import (
	"sort"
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
	sort.SliceStable(visible, func(i, j int) bool {
		pi := policies[visible[i].ID].Visibility == "pinned"
		pj := policies[visible[j].ID].Visibility == "pinned"
		return pi && !pj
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
		design.SegmentedControl(opts, vis, func(id string) {
			if props.OnVis != nil {
				props.OnVis(a.ID, id)
			}
		}, p)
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
		design.ToggleSwitch(props.Policy.ShowRuntimeBadge, locales.SettingsBadge(), func() {
			if props.OnBadge != nil {
				props.OnBadge(a.ID, !props.Policy.ShowRuntimeBadge)
			}
		}, p).Label("settings-island-agent-badge-" + a.ID)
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

// IslandPanel renders the standalone Dynamic Island settings panel with live preview and per-agent policies.
func IslandPanel(p design.Palette, props IslandPanelProps) {
	triggerMode := props.IslandTriggerMode
	if triggerMode == "" {
		triggerMode = "active"
	}
	compactStyle := props.IslandCompactStyle
	if compactStyle == "" {
		compactStyle = "full"
	}

	myui.Column().
		Label("settings-island").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, locales.SettingsDynamicIsland(), locales.SettingsThisDeviceOnly(), func() {
				Row(p, locales.SettingsNotchDynamicIsland(), locales.SettingsDisplayActiveAndWaiting(), false, func() {
					if props.IslandEnabled != nil {
						design.Switch(props.IslandEnabled, locales.SettingsNotchDynamicIsland(), p).
							Label("settings-island-enabled")
					}
				})
				Row(p, locales.SettingsTriggerMode(), "", false, func() {
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "always", TestLabel: "settings-island-trigger-always", Label: locales.SettingsAlways()},
						{ID: "active", TestLabel: "settings-island-trigger-active", Label: locales.SettingsActiveOrWaiting()},
						{ID: "alerts", TestLabel: "settings-island-trigger-alerts", Label: locales.SettingsAlertsOnly()},
					}, triggerMode, func(id string) {
						if props.OnSelectTriggerMode != nil {
							props.OnSelectTriggerMode(id)
						}
					}, p)
				})
				Row(p, locales.SettingsCompactStyle(), "", false, func() {
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "full", TestLabel: "settings-island-style-full", Label: locales.SettingsAvatarsLiveAction()},
						{ID: "compact", TestLabel: "settings-island-style-compact", Label: locales.SettingsCompactBadges()},
						{ID: "minimal", TestLabel: "settings-island-style-minimal", Label: locales.SettingsMinimalStrip()},
					}, compactStyle, func(id string) {
						if props.OnSelectCompactStyle != nil {
							props.OnSelectCompactStyle(id)
						}
					}, p)
				})
				Row(p, locales.SettingsHideSensitivePaths(), locales.SettingsShowOnlyActivityCategories(), false, func() {
					if props.IslandHidePaths != nil {
						design.Switch(props.IslandHidePaths, locales.SettingsHideSensitivePaths(), p).
							Label("settings-island-hide-paths")
					}
				})
				Row(p, locales.SettingsCompactPreview(), "", len(props.Agents) == 0 && props.RenderAgentPolicies == nil, func() {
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
				})
				AgentPolicyTable(p, props)
				if props.RenderAgentPolicies != nil {
					props.RenderAgentPolicies()
				}
			})
		})
}
