package settings

import (
	"maps"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func (pg *Page) ensureInstalledFontsLoaded() []string {
	if pg.extra.installedFontsLoaded {
		return append([]string(nil), pg.extra.installedFonts...)
	}
	families := myui.FontFamilies()
	var mono []string
	for _, f := range families {
		if f.Monospaced && f.Name != "" {
			mono = append(mono, f.Name)
		}
	}
	pg.extra.installedFonts = mono
	pg.extra.installedFontsLoaded = true
	return mono
}

func (pg *Page) renderAppearanceSettingsPanel(s *state.App, p design.Palette) {
	fonts := pg.ensureInstalledFontsLoaded()
	ex := pg.extra
	uiScale := int(myui.Untrack(myui.Current().Zoom)*100 + 0.5)

	AppearancePanel(p, AppearancePanelProps{
		Zh:          isZhLocale(s),
		ThemeChoice: s.ThemeChoice,
		OnSelectTheme: func(id string) {
			s.SetTheme(id)
		},
		MotionChoice: ex.motionChoice,
		OnSelectMotion: func(id string) {
			ex.motionChoice = id
			if id == "system" {
				design.ResetMotionOverride()
			} else {
				design.SetMotionDisabled(id == "off")
			}
			s.Bump()
		},
		UIScale: uiScale,
		OnSelectUIScale: func(percent int) {
			myui.Current().SetZoom(float32(percent) / 100)
			s.Bump()
		},
		MonoFont:       ex.monoFont,
		InstalledFonts: fonts,
		FontPickerOpen: ex.fontPickerOpen,
		FontQuery:      ex.fontQuery,
		PreviewFont:    ex.previewFont,
		FontListScroll: s.ScrollState("settings:fontpicker"),
		OnSelectMonoFont: func(family string) {
			ex.monoFont = family
			s.Bump()
		},
		TerminalFontSize: ex.terminalFontSize,
		OnSelectTerminalFontSize: func(pt int) {
			ex.terminalFontSize = pt
			s.Bump()
		},
		Error: ex.appearanceErr,
	})
}

func (pg *Page) ensureAgentsLoaded(s *state.App) {
	if s == nil || s.Bridge == nil {
		return
	}
	if pg.extra.islandAgentsLoaded || pg.extra.islandAgentsLoading {
		return
	}
	pg.extra.islandAgentsLoading = true

	pg.callRPC(s, "agent-list", 5*time.Second, protocol.OpAgentList, protocol.NoInput{}, func(agents []protocol.Agent, err error) {
		pg.extra.islandAgentsLoading = false
		pg.extra.islandAgentsLoaded = true
		if err == nil {
			pg.extra.skillsAgents = agents
			pg.attachSkillUsers()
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
		s.Bump()
	})
}

func (pg *Page) syncFromIsland(s *state.App) {
	ex := pg.extra
	if ex.islandSynced || s == nil || !s.HasIsland() {
		return
	}
	ex.islandSynced = true
	cur := s.IslandSettings()
	switch cur.TriggerMode {
	case "always":
		ex.islandTriggerMode = "always"
	case "alertsOnly":
		ex.islandTriggerMode = "alerts"
	default:
		ex.islandTriggerMode = "active"
	}
	switch cur.CompactStyle {
	case "countDots":
		ex.islandCompactStyle = "compact"
	case "minimalBar":
		ex.islandCompactStyle = "minimal"
	default:
		ex.islandCompactStyle = "full"
	}
	for id, pol := range cur.AgentPolicies {
		p := IslandAgentPolicy{
			Visibility:       pol.Visibility,
			RingTone:         pol.RingTone,
			ShowRuntimeBadge: pol.ShowRuntimeBadge,
		}
		if p.Visibility == "" {
			p.Visibility = "normal"
		}
		if p.RingTone == "" {
			p.RingTone = "auto"
		}
		ex.islandAgentPolicies[id] = p
	}
	ex.islandEnabled.Set(cur.Enabled)
	ex.islandHidePaths.Set(cur.RedactDetails)
}

func (pg *Page) pushIslandPatch(s *state.App, patch state.IslandSettingsPatch) {
	if s == nil || !s.HasIsland() {
		return
	}
	s.UpdateIslandSettings(patch)
	s.SyncIsland()
}

func (pg *Page) pushIslandAgentPolicies(s *state.App) {
	if s == nil || !s.HasIsland() {
		return
	}
	out := make(map[string]state.IslandAgentPolicy, len(pg.extra.islandAgentPolicies))
	for id, pol := range pg.extra.islandAgentPolicies {
		vis := pol.Visibility
		if vis == "" {
			vis = "normal"
		}
		out[id] = state.IslandAgentPolicy{
			Visibility:       vis,
			RingTone:         pol.RingTone,
			ShowRuntimeBadge: pol.ShowRuntimeBadge,
		}
	}
	pg.pushIslandPatch(s, state.IslandSettingsPatch{AgentPolicies: &out})
}

func (pg *Page) renderGeneralSettingsPanel(s *state.App, p design.Palette) {
	ex := pg.extra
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
				StartupLanding: ex.startupLanding,
				OnSelectLocale: func(id string) {
					loc := protocol.LocaleZh
					if id == "en" {
						loc = protocol.LocaleEn
					}
					s.SetLocale(loc)
					pg.callRPC(s, "setting-locale", 5*time.Second, protocol.OpSettingUpdate, protocol.SettingsUpdate{
						Locale: &loc,
					}, nil)
					pg.flashAutosave(s, "")
				},
				OnSelectStartup: func(id string) {
					ex.startupLanding = id
					pg.flashAutosave(s, "")
				},
			})
		})
}

func (pg *Page) buildIslandPanelProps(s *state.App, omitAgents bool) IslandPanelProps {
	ex := pg.extra
	pg.syncFromIsland(s)
	agents := append([]IslandAgent(nil), ex.islandAgents...)
	policies := make(map[string]IslandAgentPolicy, len(ex.islandAgentPolicies))
	maps.Copy(policies, ex.islandAgentPolicies)

	return IslandPanelProps{
		Zh:                 isZhLocale(s),
		IslandEnabled:      ex.islandEnabled,
		IslandTriggerMode:  ex.islandTriggerMode,
		IslandCompactStyle: ex.islandCompactStyle,
		IslandHidePaths:    ex.islandHidePaths,
		OmitAgentTable:     omitAgents,
		Agents:             agents,
		AgentPolicies:      policies,
		OnSelectTriggerMode: func(id string) {
			ex.islandTriggerMode = id
			mode := "activeOrWaiting"
			switch id {
			case "always":
				mode = "always"
			case "alerts":
				mode = "alertsOnly"
			}
			pg.pushIslandPatch(s, state.IslandSettingsPatch{TriggerMode: &mode})
			pg.flashAutosave(s, "")
		},
		OnSelectCompactStyle: func(id string) {
			ex.islandCompactStyle = id
			st := "avatarsAndAction"
			switch id {
			case "compact":
				st = "countDots"
			case "minimal":
				st = "minimalBar"
			}
			pg.pushIslandPatch(s, state.IslandSettingsPatch{CompactStyle: &st})
			pg.flashAutosave(s, "")
		},
		OnAgentVis: func(agentID, vis string) {
			pol := ex.islandAgentPolicies[agentID]
			pol.Visibility = vis
			ex.islandAgentPolicies[agentID] = pol
			pg.pushIslandAgentPolicies(s)
			pg.flashAutosave(s, "")
		},
		OnAgentRingTone: func(agentID, tone string) {
			pol := ex.islandAgentPolicies[agentID]
			pol.RingTone = tone
			ex.islandAgentPolicies[agentID] = pol
			pg.pushIslandAgentPolicies(s)
			pg.flashAutosave(s, "")
		},
		OnAgentBadge: func(agentID string, show bool) {
			pol := ex.islandAgentPolicies[agentID]
			pol.ShowRuntimeBadge = show
			ex.islandAgentPolicies[agentID] = pol
			pg.pushIslandAgentPolicies(s)
			pg.flashAutosave(s, "")
		},
	}
}

func (pg *Page) renderIslandSettingsPanel(s *state.App, p design.Palette) {
	IslandPanel(p, pg.buildIslandPanelProps(s, true))
}

func (pg *Page) renderIslandAgentsSettingsPanel(s *state.App, p design.Palette) {
	IslandAgentsPanel(p, pg.buildIslandPanelProps(s, false))
}
