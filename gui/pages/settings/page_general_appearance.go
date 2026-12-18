package settings

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) ensureInstalledFontsLoaded() []string {
	pg.extraMu.Lock()
	if pg.extra.installedFontsLoaded {
		out := append([]string(nil), pg.extra.installedFonts...)
		pg.extraMu.Unlock()
		return out
	}
	pg.extraMu.Unlock()

	families := myui.FontFamilies()
	var mono []string
	for _, f := range families {
		if f.Monospaced && f.Name != "" {
			mono = append(mono, f.Name)
		}
	}
	pg.extraMu.Lock()
	pg.extra.installedFonts = mono
	pg.extra.installedFontsLoaded = true
	pg.extraMu.Unlock()
	return mono
}

func (pg *Page) renderAppearanceSettingsPanel(s *shell.Shell, p design.Palette) {
	fonts := pg.ensureInstalledFontsLoaded()
	pg.extraMu.Lock()
	ex := pg.extra
	motion := ex.motionChoice
	uiScale := int(myui.Untrack(myui.Current().Zoom)*100 + 0.5)
	monoFont := ex.monoFont
	termSize := ex.terminalFontSize
	errMsg := ex.appearanceErr
	pg.extraMu.Unlock()

	AppearancePanel(p, AppearancePanelProps{
		Zh:          isZhLocale(s),
		ThemeChoice: s.ThemeChoice,
		OnSelectTheme: func(id string) {
			s.SetTheme(id)
		},
		MotionChoice: motion,
		OnSelectMotion: func(id string) {
			pg.extraMu.Lock()
			ex.motionChoice = id
			pg.extraMu.Unlock()
			if id == "system" {
				design.ResetMotionOverride()
			} else {
				design.SetMotionDisabled(id == "off")
			}
			s.MarkDirty()
		},
		UIScale: uiScale,
		OnSelectUIScale: func(percent int) {
			myui.Current().SetZoom(float32(percent) / 100)
			s.MarkDirty()
		},
		MonoFont:       monoFont,
		InstalledFonts: fonts,
		FontPickerOpen: ex.fontPickerOpen,
		FontQuery:      ex.fontQuery,
		PreviewFont:    ex.previewFont,
		FontListScroll: s.ScrollState("settings:fontpicker"),
		OnSelectMonoFont: func(family string) {
			pg.extraMu.Lock()
			ex.monoFont = family
			pg.extraMu.Unlock()
			s.MarkDirty()
		},
		TerminalFontSize: termSize,
		OnSelectTerminalFontSize: func(pt int) {
			pg.extraMu.Lock()
			ex.terminalFontSize = pt
			pg.extraMu.Unlock()
			s.MarkDirty()
		},
		Error: errMsg,
	})
}

func (pg *Page) ensureAgentsLoaded(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.extraMu.Lock()
	if pg.extra.islandAgentsLoaded || pg.extra.islandAgentsLoading {
		pg.extraMu.Unlock()
		return
	}
	pg.extra.islandAgentsLoading = true
	pg.extraMu.Unlock()

	shell.RequestServer(s, "settings-agent-list", 5*time.Second, protocol.EndpointAgentList, nil, func(agents []protocol.Agent, err error) {
		pg.extraMu.Lock()
		pg.extra.islandAgentsLoading = false
		pg.extra.islandAgentsLoaded = true
		if err == nil {
			pg.extra.skillsAgents = agents
			pg.attachSkillUsersLocked()
			if len(agents) > 0 {
				next := make([]IslandAgent, 0, len(agents))
				for _, a := range agents {
					code := a.Code
					if code == "" {
						code = a.Id
					}
					next = append(next, IslandAgent{
						ID:   a.Id,
						Name: a.Name,
						Code: code,
						Role: string(a.Role),
					})
				}
				pg.extra.islandAgents = next
			}
		}
		pg.extraMu.Unlock()
		s.MarkDirty()
	})
}

func (pg *Page) syncFromIslandLocked(s *shell.Shell) []func() {
	ex := pg.extra
	if ex.islandSynced || s == nil || s.Island == nil {
		return nil
	}
	ex.islandSynced = true
	cur := s.Island.Settings()
	en, redact := cur.IslandEnabled, cur.IslandRedactDetails
	switch cur.IslandTriggerMode {
	case hostproto.HostIslandTriggerModeAlways:
		ex.islandTriggerMode = "always"
	case hostproto.HostIslandTriggerModeAlertsOnly:
		ex.islandTriggerMode = "alerts"
	default:
		ex.islandTriggerMode = "active"
	}
	switch cur.IslandCompactStyle {
	case hostproto.HostIslandCompactStyleCountDots:
		ex.islandCompactStyle = "compact"
	case hostproto.HostIslandCompactStyleMinimalBar:
		ex.islandCompactStyle = "minimal"
	default:
		ex.islandCompactStyle = "full"
	}
	for id, pol := range cur.IslandAgentPolicies {
		p := IslandAgentPolicy{Visibility: "normal", RingTone: "auto", ShowRuntimeBadge: true}
		if pol.Visibility != nil {
			p.Visibility = string(*pol.Visibility)
		}
		if pol.RingTone != nil {
			p.RingTone = *pol.RingTone
		}
		if pol.ShowRuntimeBadge != nil {
			p.ShowRuntimeBadge = *pol.ShowRuntimeBadge
		}
		ex.islandAgentPolicies[id] = p
	}
	return []func(){
		func() {
			ex.islandEnabled.Set(en)
			ex.islandHidePaths.Set(redact)
		},
	}
}

func (pg *Page) pushIslandPatch(s *shell.Shell, patch hostproto.HostIslandPayload) {
	if s == nil || s.Island == nil {
		return
	}
	s.Island.UpdateSettings(&patch)
	s.SyncIsland()
}

func (pg *Page) pushIslandAgentPolicies(s *shell.Shell) {
	if s == nil || s.Island == nil {
		return
	}
	pg.extraMu.Lock()
	out := make(map[string]hostproto.HostIslandAgentPolicy, len(pg.extra.islandAgentPolicies))
	for id, pol := range pg.extra.islandAgentPolicies {
		vis := hostproto.HostIslandAgentVisibility(pol.Visibility)
		if vis == "" {
			vis = hostproto.HostIslandAgentVisibilityNormal
		}
		tone := pol.RingTone
		badge := pol.ShowRuntimeBadge
		out[id] = hostproto.HostIslandAgentPolicy{
			Visibility:       &vis,
			RingTone:         &tone,
			ShowRuntimeBadge: &badge,
		}
	}
	pg.extraMu.Unlock()
	pg.pushIslandPatch(s, hostproto.HostIslandPayload{AgentPolicies: &out})
}

func (pg *Page) renderGeneralSettingsPanel(s *shell.Shell, p design.Palette) {
	ex := pg.extra
	pg.extraMu.Lock()
	startup := ex.startupLanding
	pg.extraMu.Unlock()

	activeLang := "zh"
	if s.Locale == protocol.LocaleEn {
		activeLang = "en"
	}

	myui.Column().
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			pg.renderCompactProfileGroup(s, p)
			GeneralPanel(p, GeneralPanelProps{
				Zh:             isZhLocale(s),
				Locale:         activeLang,
				StartupLanding: startup,
				OnSelectLocale: func(id string) {
					loc := protocol.LocaleZh
					if id == "en" {
						loc = protocol.LocaleEn
					}
					s.SetLocale(loc)
					if s.Bridge != nil {
						s.RunServerAction("setting-locale", 5*time.Second, protocol.EndpointSettingUpdate.Op(), protocol.SettingsUpdate{
							Locale: &loc,
						}, nil)
					}
					pg.flashAutosave(s, "")
				},
				OnSelectStartup: func(id string) {
					pg.extraMu.Lock()
					ex.startupLanding = id
					pg.extraMu.Unlock()
					pg.flashAutosave(s, "")
				},
			})
		})
}

func (pg *Page) buildIslandPanelProps(s *shell.Shell, omitAgents bool) IslandPanelProps {
	ex := pg.extra
	pg.extraMu.Lock()
	writes := pg.syncFromIslandLocked(s)
	triggerMode := ex.islandTriggerMode
	compactStyle := ex.islandCompactStyle
	agents := append([]IslandAgent(nil), ex.islandAgents...)
	policies := make(map[string]IslandAgentPolicy, len(ex.islandAgentPolicies))
	maps.Copy(policies, ex.islandAgentPolicies)
	pg.extraMu.Unlock()
	flushWrites(writes)

	return IslandPanelProps{
		Zh:                 isZhLocale(s),
		IslandEnabled:      ex.islandEnabled,
		IslandTriggerMode:  triggerMode,
		IslandCompactStyle: compactStyle,
		IslandHidePaths:    ex.islandHidePaths,
		OmitAgentTable:     omitAgents,
		Agents:             agents,
		AgentPolicies:      policies,
		OnSelectTriggerMode: func(id string) {
			pg.extraMu.Lock()
			ex.islandTriggerMode = id
			pg.extraMu.Unlock()
			mode := hostproto.HostIslandTriggerModeActiveOrWaiting
			switch id {
			case "always":
				mode = hostproto.HostIslandTriggerModeAlways
			case "alerts":
				mode = hostproto.HostIslandTriggerModeAlertsOnly
			}
			pg.pushIslandPatch(s, hostproto.HostIslandPayload{TriggerMode: &mode})
			pg.flashAutosave(s, "")
		},
		OnSelectCompactStyle: func(id string) {
			pg.extraMu.Lock()
			ex.islandCompactStyle = id
			pg.extraMu.Unlock()
			st := hostproto.HostIslandCompactStyleAvatarsAndAction
			switch id {
			case "compact":
				st = hostproto.HostIslandCompactStyleCountDots
			case "minimal":
				st = hostproto.HostIslandCompactStyleMinimalBar
			}
			pg.pushIslandPatch(s, hostproto.HostIslandPayload{CompactStyle: &st})
			pg.flashAutosave(s, "")
		},
		OnAgentVis: func(agentID, vis string) {
			pg.extraMu.Lock()
			pol := ex.islandAgentPolicies[agentID]
			pol.Visibility = vis
			ex.islandAgentPolicies[agentID] = pol
			pg.extraMu.Unlock()
			pg.pushIslandAgentPolicies(s)
			pg.flashAutosave(s, "")
		},
		OnAgentRingTone: func(agentID, tone string) {
			pg.extraMu.Lock()
			pol := ex.islandAgentPolicies[agentID]
			pol.RingTone = tone
			ex.islandAgentPolicies[agentID] = pol
			pg.extraMu.Unlock()
			pg.pushIslandAgentPolicies(s)
			pg.flashAutosave(s, "")
		},
		OnAgentBadge: func(agentID string, show bool) {
			pg.extraMu.Lock()
			pol := ex.islandAgentPolicies[agentID]
			pol.ShowRuntimeBadge = show
			ex.islandAgentPolicies[agentID] = pol
			pg.extraMu.Unlock()
			pg.pushIslandAgentPolicies(s)
			pg.flashAutosave(s, "")
		},
	}
}

func (pg *Page) renderIslandSettingsPanel(s *shell.Shell, p design.Palette) {
	IslandPanel(p, pg.buildIslandPanelProps(s, true))
}

func (pg *Page) renderIslandAgentsSettingsPanel(s *shell.Shell, p design.Palette) {
	IslandAgentsPanel(p, pg.buildIslandPanelProps(s, false))
}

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
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "active", TestLabel: "settings-island-trigger-active", Label: tr(props.Zh, "Active", "活跃时")},
						{ID: "alerts", TestLabel: "settings-island-trigger-alerts", Label: tr(props.Zh, "Alerts", "仅告警")},
						{ID: "always", TestLabel: "settings-island-trigger-always", Label: tr(props.Zh, "Always", "常驻")},
					}, triggerMode, func(id string) {
						if props.OnSelectTriggerMode != nil {
							props.OnSelectTriggerMode(id)
						}
					}, p)
				})
				Row(p, tr(props.Zh, "Style", "收起样式"), "", false, func() {
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "full", TestLabel: "settings-island-style-full", Label: tr(props.Zh, "Avatars", "头像动作")},
						{ID: "compact", TestLabel: "settings-island-style-compact", Label: tr(props.Zh, "Dots", "计数点")},
						{ID: "minimal", TestLabel: "settings-island-style-minimal", Label: tr(props.Zh, "Minimal", "极简条")},
					}, compactStyle, func(id string) {
						if props.OnSelectCompactStyle != nil {
							props.OnSelectCompactStyle(id)
						}
					}, p)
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

type remoteAccess struct {
	status      protocol.RemoteStatus
	pair        protocol.RemotePairCode
	busy        bool
	notice      string
	failed      bool
	retryToggle bool
}

// Serialize refresh, pairing and revoke so a late reply cannot overwrite a newer choice.
func (pg *Page) beginRemote(s *shell.Shell) bool {
	if s == nil || s.Bridge == nil {
		return false
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()
	if pg.remote.busy {
		return false
	}
	pg.remote.busy = true
	pg.remote.retryToggle = false
	pg.remote.notice = ""
	return true
}

func (pg *Page) finishRemote(s *shell.Shell, err error, update func(*remoteAccess), msg string) {
	pg.mu.Lock()
	r := &pg.remote
	r.busy = false
	r.failed = err != nil
	if err != nil {
		r.notice = tr(isZhLocale(s), "Request failed. Check the connection and retry.", "操作未确认，请检查连接后重试。")
	} else {
		update(r)
		r.notice = msg
	}
	pg.mu.Unlock()
	s.MarkDirty()
}

func (pg *Page) requestRemoteStatus(s *shell.Shell, op protocol.EndpointId, req any) {
	if !pg.beginRemote(s) {
		return
	}
	shell.RequestServer(s, "remote-status", 10*time.Second, op, req, func(status *protocol.RemoteStatus, err error) {
		if status == nil || (op == protocol.EndpointRemoteEnable && !status.Enabled) || (op == protocol.EndpointRemoteDisable && status.Enabled) {
			err = errors.New("remote state unconfirmed")
		}
		if err != nil && (op == protocol.EndpointRemoteEnable || op == protocol.EndpointRemoteDisable) {
			pg.mu.Lock()
			pg.remote.retryToggle = true
			pg.mu.Unlock()
		}
		pg.finishRemote(s, err, func(r *remoteAccess) {
			r.status = *status
			if !status.Enabled {
				r.pair = protocol.RemotePairCode{}
			}
		}, "")
	})
}

func (pg *Page) RefreshRemoteStatus(s *shell.Shell) {
	pg.requestRemoteStatus(s, protocol.EndpointRemoteStatus, nil)
}

func (pg *Page) EnableRemotePairing(s *shell.Shell, allowLAN bool) {
	pg.requestRemoteStatus(s, protocol.EndpointRemoteEnable, protocol.RemoteEnableRequest{AllowLan: &allowLAN})
}

func (pg *Page) DisableRemotePairing(s *shell.Shell) {
	pg.requestRemoteStatus(s, protocol.EndpointRemoteDisable, nil)
}

func (pg *Page) CreateRemotePairCode(s *shell.Shell) {
	if !pg.beginRemote(s) {
		return
	}
	shell.RequestServer(s, "remote-pair", 10*time.Second, protocol.EndpointRemotePairCreate, nil, func(code protocol.RemotePairCode, err error) {
		if strings.TrimSpace(code.Code) == "" || code.ExpiresAt <= time.Now().UnixMilli() {
			err = errors.New("invalid pairing code")
		}
		pg.finishRemote(s, err, func(r *remoteAccess) { r.pair = code }, "")
	})
}

func (pg *Page) RevokeRemoteDevice(s *shell.Shell, deviceID string) {
	if strings.TrimSpace(deviceID) == "" || !pg.beginRemote(s) {
		return
	}
	s.RunServerAction("remote-revoke", 10*time.Second, protocol.EndpointRemoteDeviceRevoke.Op(), protocol.RemoteDeviceRevokeRequest{Id: deviceID}, func(_ bridge.CallReply, err error) {
		pg.finishRemote(s, err, func(r *remoteAccess) {
			r.status.Devices = slices.DeleteFunc(r.status.Devices, func(device protocol.RemoteDeviceSummary) bool { return device.Id == deviceID })
		}, tr(isZhLocale(s), "Device revoked.", "已吊销设备。"))
	})
}

func remoteTokenField(p design.Palette, zh bool, token *myui.Signal[string]) {
	show := myui.NewSignal(false)
	myui.Row().Style(style.Align(style.Center), style.Gap(8)).OnFocusLeave(func() { show.Set(false) }).Children(func() {
		in := design.TextField(token, "vv_...", p).Password(func() bool { return !show.Get() })
		in.Label("remote-token").Style(style.MinWidth(0), style.Grow(1), style.Basis(0))
		myui.Dynamic(func() {
			label := tr(zh, "Show", "查看")
			if show.Get() {
				label = tr(zh, "Hide", "隐藏")
			}
			design.ActionButton(label, design.ButtonSecondary, p).Label("remote-reveal").OnClick(func() {
				show.Set(!show.Peek())
				in.Focus()
			})
		})
	})
}

func (pg *Page) renderRemoteAccess(s *shell.Shell, p design.Palette) {
	pg.mu.RLock()
	r := pg.remote
	pg.mu.RUnlock()
	zh := isZhLocale(s)
	now := time.Now()
	myui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.Wrap(true)).Children(func() {
		btn := tr(zh, "Enable remote access", "启用远程访问")
		if r.status.Enabled {
			btn = tr(zh, "Disable remote access", "关闭远程访问")
		}
		if r.retryToggle {
			if r.status.Enabled {
				btn = tr(zh, "Retry disabling access", "重试关闭远程访问")
			} else {
				btn = tr(zh, "Retry enabling access", "重试启用远程访问")
			}
		}
		design.ActionButton(btn, design.ButtonSecondary, p).Label("remote-toggle").Disabled(r.busy).OnClick(func() {
			if r.status.Enabled {
				pg.DisableRemotePairing(s)
			} else {
				pg.EnableRemotePairing(s, true)
			}
		})
		design.ActionButton(locales.SettingsRefreshStatus(), design.ButtonGhost, p).Label("remote-refresh-status").Disabled(r.busy).OnClick(func() { pg.RefreshRemoteStatus(s) })
		if r.busy {
			design.Spinner(14, p.Muted)
		}
	})
	if r.status.Enabled && r.status.Url != nil {
		design.Text(*r.status.Url, design.RoleCode, p)
	}
	myui.Row().Style(style.Padding(12), style.Gap(12), style.Radius(design.DefaultRadii.LG), style.Background(p.Side), style.Wrap(true), style.Align(style.Center)).Children(func() {
		code := tr(zh, "Not generated yet", "尚未生成")
		if r.pair.Code != "" && r.pair.ExpiresAt > now.UnixMilli() {
			exp := time.UnixMilli(r.pair.ExpiresAt)
			code = r.pair.Code + tr(zh, " · Expires ", " · 有效期至 ") + exp.Format("01-02 15:04:05")
			myui.OnCleanup(myui.Current().After(exp.Sub(now), func() {
				pg.mu.Lock()
				if pg.remote.pair.Code == r.pair.Code && pg.remote.pair.ExpiresAt == r.pair.ExpiresAt {
					pg.remote.pair = protocol.RemotePairCode{}
				}
				pg.mu.Unlock()
				s.MarkDirty()
			}))
		}
		design.Text(locales.SettingsPairingCode()+code, design.RoleCode, p, style.Grow(1), style.MinWidth(0))
		design.ActionButton(locales.SettingsNewPairCode(), design.ButtonSecondary, p).Label("remote-create-pair").Disabled(r.busy || !r.status.Enabled).OnClick(func() { pg.CreateRemotePairCode(s) })
	})
	for _, dev := range r.status.Devices {
		if dev.Id == "" || dev.RevokedAt != nil || (dev.ExpiresAt != nil && *dev.ExpiresAt <= now.UnixMilli()) {
			continue
		}
		myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			design.Text(dev.Name+" · "+dev.Id, design.RoleBody, p, style.Grow(1), style.MinWidth(0))
			design.ActionButton(locales.SettingsRevokeDevice(), design.ButtonGhost, p).Label("remote-revoke-" + dev.Id).Disabled(r.busy).OnClick(func() { pg.RevokeRemoteDevice(s, dev.Id) })
		})
	}
	if r.notice != "" {
		color := p.Accent
		if r.failed {
			color = p.Berry
		}
		design.Text(r.notice, design.RoleCaption, p, style.TextColor(color))
	}
}

func (pg *Page) renderRemotePairingPanel(s *shell.Shell, p design.Palette) {
	status, errMsg := s.Bridge.Status()
	myui.Column().
		Label("settings-remote").
		Style(style.Gap(14)).
		Children(func() {
			settingsCard(p, func() {
				myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						settingsSectionTitle(p,
							locales.SettingsRemoteServerLanTailscale(),
							locales.SettingsLoopbackByDefaultPair(),
						)
						design.Tag(string(s.Bridge.Mode())+" · "+string(status), design.TagToneInfo, p)
					})

					if errMsg != "" {
						design.Text(locales.SettingsLastError()+errMsg, design.RoleMuted, p, style.TextColor(p.Berry))
					}

					pg.renderRemoteAccess(s, p)
					myui.Column().Style(style.Gap(5)).Children(func() {
						design.Text(locales.SettingsRemoteGatewayUrl(), design.RoleMuted, p)
						design.TextField(pg.RemoteURLInput, "http://127.0.0.1:4193", p).Label("remote-url")
					})

					myui.Column().Style(style.Gap(5)).Children(func() {
						design.Text(locales.SettingsBearerToken(), design.RoleMuted, p)
						remoteTokenField(p, isZhLocale(s), pg.RemoteTokenInput)
					})

					myui.Row().Style(style.Gap(8)).Children(func() {
						design.ActionButton(locales.SettingsConnectRemote(), design.ButtonPrimary, p).Label("Connect Remote").OnClick(func() {
							url := strings.TrimSpace(pg.RemoteURLInput.Get())
							tok := strings.TrimSpace(pg.RemoteTokenInput.Get())
							if url != "" {
								if err := s.Bridge.AttachRemote(context.Background(), url, tok); err != nil {
									s.NotifyError(locales.SettingsConnectRemote(), err)
								}
								s.MarkDirty()
							}
						})
						design.ActionButton(locales.SettingsSwitchToEmbedded(), design.ButtonSecondary, p).OnClick(func() {
							s.Bridge.Close()
							s.Bridge.SetStatus(bridge.ConnReady, "")
							s.MarkDirty()
						})
					})
				})
			})
		})
}

func (pg *Page) renderUpdatesPanel(s *shell.Shell, p design.Palette) {
	st := s.UpdateSnapshot()
	caps := platform.DetectCapabilities()
	feedLabel := st.FeedURL
	if feedLabel == "" {
		feedLabel = locales.SettingsUpdateFeedUnconfigured()
	}

	myui.Column().
		Label("settings-updates").
		Style(style.Gap(14)).
		Children(func() {
			settingsCard(p, func() {
				myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
					settingsSectionTitle(p,
						locales.SettingsPureGoAtomicSelf(),
						locales.SettingsHttpRangeSha512(),
					)
					pg.renderUpdateEnvBadges(s, p, st)
					myui.Column().
						Style(
							style.Padding(12),
							style.Gap(6),
							style.Radius(design.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							design.Text(locales.SettingsCurrentVersion()+st.CurrentVersion, design.RoleCode, p)
							design.Text(locales.SettingsPhase()+string(st.Phase), design.RoleCode, p, style.TextColor(p.Muted))
							design.Text(locales.SettingsUpdateFeed()+feedLabel, design.RoleCode, p, style.TextColor(p.Muted))
							myui.Textf("Platform: %s/%s (CGO_ENABLED=0)", caps.GOOS, caps.GOARCH).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
							design.Text("Home Dir: "+caps.HomeDir, design.RoleCode, p, style.TextColor(p.Muted))
							if st.BundlePath != "" {
								design.Text("Bundle: "+st.BundlePath, design.RoleCode, p, style.TextColor(p.Muted))
							}
							if st.NextVersion != "" {
								design.Text(locales.SettingsAvailable()+st.NextVersion, design.RoleCode, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Accent))
							}
						})

					switch st.Phase {
					case updater.UpdateChecking:
						design.Text(locales.SettingsUpdateChecking(), design.RoleMuted, p)

					case updater.UpdateDownloading:
						myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
							myui.Textf("%s %d%% (%s / %s)",
								locales.SettingsUpdateDownloading(),
								st.Percent,
								design.FormatHumanBytes(st.DownloadedBytes),
								design.FormatHumanBytes(st.TotalBytes),
							).Style(design.FontMono(), style.FontSize(12), style.TextColor(p.Ink))
							myui.Box().
								Style(
									style.Width(style.Percent(100)),
									style.Height(6),
									style.Radius(design.DefaultRadii.SM),
									style.Background(p.Side),
								).
								Children(func() {
									myui.Box().Style(
										style.Width(style.Percent(float32(st.Percent))),
										style.Height(6),
										style.Radius(design.DefaultRadii.SM),
										style.Background(p.Accent),
									)
								})
						})

					case updater.UpdateVerifying:
						design.Text(locales.SettingsUpdateVerifying(), design.RoleMuted, p)

					case updater.UpdateInstalling:
						design.Text(locales.SettingsUpdateInstalling(), design.RoleMuted, p, style.TextColor(p.Accent))

					case updater.UpdateReady:
						design.Text(locales.SettingsUpdateReadyHint(), design.RoleMuted, p, style.TextColor(p.Accent))
						if len(st.Notes) > 0 {
							myui.Column().
								Style(
									style.Padding(10),
									style.Gap(4),
									style.Radius(design.DefaultRadii.LG),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
								).
								Children(func() {
									design.Text(locales.SettingsUpdateNotes(), design.RoleHeading, p)
									limit := min(len(st.Notes), 8)
									for i := range limit {
										myui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
											myui.Box().Style(style.PaddingTop(3), style.NoShrink(true)).Children(func() {
												design.Icon("check", 11, p.Muted)
											})
											design.Text(st.Notes[i], design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
										})
									}
								})
						}

					case updater.UpdateManual:
						detail := locales.SettingsUpdateManualHint()
						if st.ManualReason != "" {
							detail = fmt.Sprintf("%s (%s)", detail, st.ManualReason)
						}
						design.Text(detail, design.RoleMuted, p, style.TextColor(p.WarnInk))

					case updater.UpdateError:
						errMsg := st.ErrorMessage
						if errMsg == "" {
							errMsg = "update check failed"
						}
						design.Text(errMsg, design.RoleCode, p, style.TextColor(p.Berry))

					case updater.UpdateIdle:
						if st.CheckedAt > 0 {
							design.Text(locales.SettingsUpdateUpToDate(), design.RoleMuted, p)
						}
					}

					pg.renderUpdateChangelogHighlight(s, p, st)

					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						if st.Phase == updater.UpdateReady {
							design.ActionButtonWithIcon("refresh", locales.SettingsUpdateRestartInstall(), design.ButtonPrimary, p).Label("Restart to Update").OnClick(func() {
								if err := s.InstallUpdateAndRestart(); err != nil {
									s.NotifyError(locales.SettingsUpdateRestartInstall(), err)
								}
								s.MarkDirty()
							})
						} else if st.Phase != updater.UpdateDisabled &&
							st.Phase != updater.UpdateChecking &&
							st.Phase != updater.UpdateDownloading &&
							st.Phase != updater.UpdateVerifying &&
							st.Phase != updater.UpdateInstalling {
							design.ActionButtonWithIcon("refresh", locales.SettingsCheckForUpdates(), design.ButtonPrimary, p).Label("Check for Updates").OnClick(func() {
								s.CheckForUpdates()
								s.MarkDirty()
							})
						}
						pg.renderUpdateChangelogButton(s, p, st)
					})
				})
			})
			pg.renderVersionCLIExtras(s, p)
		})
}

func detectReleaseChannel(st updater.UpdateSnapshot, zh bool) (string, design.TagTone, string, design.TagTone) {
	isAlpha := strings.Contains(strings.ToLower(st.CurrentVersion), "alpha") || strings.Contains(strings.ToLower(st.BundlePath), "alpha")
	chLbl, chTone := design.PickLocale(zh, "Stable 正式通道", "Stable Channel"), design.TagToneOk
	if isAlpha {
		chLbl, chTone = design.PickLocale(zh, "Alpha 预览通道", "Alpha Channel"), design.TagToneWait
	}
	switch {
	case strings.HasPrefix(st.FeedURL, "file://"):
		return chLbl, chTone, design.PickLocale(zh, "本地 Feed (file://)", "Local Feed"), design.TagToneInfo
	case strings.HasPrefix(st.FeedURL, "http://") || strings.HasPrefix(st.FeedURL, "https://"):
		return chLbl, chTone, design.PickLocale(zh, "远程 Feed 已就绪", "Remote Feed Active"), design.TagToneOk
	default:
		return chLbl, chTone, design.PickLocale(zh, "本地 Feed 未配置", "Feed Unconfigured"), design.TagToneNeutral
	}
}

func (pg *Page) renderUpdateEnvBadges(s *shell.Shell, p design.Palette, st updater.UpdateSnapshot) {
	chLbl, chTone, feedLbl, feedTone := detectReleaseChannel(st, isZhLocale(s))
	ver := st.CurrentVersion
	if ver == "" {
		ver = "dev"
	}
	myui.Row().Label("settings-update-env-badges").
		Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).
		Children(func() {
			design.Tag(chLbl, chTone, p)
			design.Tag("v"+ver, design.TagToneNeutral, p)
			design.Tag(feedLbl, feedTone, p)
		})
}

func (pg *Page) renderUpdateChangelogButton(s *shell.Shell, p design.Palette, _ updater.UpdateSnapshot) {
	ux := pg.ux
	pg.uxMu.Lock()
	open := ux.updateNotesHighlighted
	pg.uxMu.Unlock()
	lbl := design.PickLocale(isZhLocale(s), "查看变更", "View Changes")
	if open {
		lbl = design.PickLocale(isZhLocale(s), "收起变更", "Hide Changes")
	}
	design.ActionButtonWithIcon("info", lbl, design.ButtonSecondary, p).Label("settings-update-view-notes").OnClick(func() {
		pg.uxMu.Lock()
		ux.updateNotesHighlighted = !ux.updateNotesHighlighted
		pg.uxMu.Unlock()
		s.MarkDirty()
	})
}

func (pg *Page) renderUpdateChangelogHighlight(s *shell.Shell, p design.Palette, st updater.UpdateSnapshot) {
	ux := pg.ux
	pg.uxMu.Lock()
	open := ux.updateNotesHighlighted
	pg.uxMu.Unlock()
	if !open {
		return
	}
	zh := isZhLocale(s)
	notes := st.Notes
	if len(notes) == 0 {
		notes = []string{
			design.PickLocale(zh, "已启用当前通道环境识别与本地 Feed 状态校验", "Environment-aware release channel and local feed status detection"),
			design.PickLocale(zh, "支持原生 SHA-512 校验与断点续传原子热更新", "SHA-512 verified atomic self-update with range resume"),
		}
	}
	myui.Column().Label("settings-update-notes-highlighted").
		Style(style.Width(style.Percent(100)), style.Padding(12), style.Gap(6), style.Radius(design.DefaultRadii.LG),
			style.Background(p.Selected), style.BorderWidth(1, 1, 1, 3), style.BorderColor(p.Accent)).
		Children(func() {
			design.Text(design.PickLocale(zh, "本次修复与变更要点", "Highlighted Fix Notes"), design.RoleHeading, p)
			for _, note := range notes {
				myui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
					myui.Box().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() { design.Icon("check", 11.5, p.Accent) })
					design.Text(note, design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0))
				})
			}
		})
}
