package settings

import (
	"maps"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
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

func (pg *Page) renderAppearanceSettingsPanel(s *shell.Shell, p design.Palette) {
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

func (pg *Page) ensureAgentsLoaded(s *shell.Shell) {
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

func (pg *Page) syncFromIsland(s *shell.Shell) {
	ex := pg.extra
	if ex.islandSynced || s == nil || s.Island == nil {
		return
	}
	ex.islandSynced = true
	cur := s.Island.Settings()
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
	ex.islandEnabled.Set(cur.IslandEnabled)
	ex.islandHidePaths.Set(cur.IslandRedactDetails)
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
	pg.pushIslandPatch(s, hostproto.HostIslandPayload{AgentPolicies: &out})
}

func (pg *Page) renderGeneralSettingsPanel(s *shell.Shell, p design.Palette) {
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

func (pg *Page) buildIslandPanelProps(s *shell.Shell, omitAgents bool) IslandPanelProps {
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
			ex.islandCompactStyle = id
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

func (pg *Page) renderIslandSettingsPanel(s *shell.Shell, p design.Palette) {
	IslandPanel(p, pg.buildIslandPanelProps(s, true))
}

func (pg *Page) renderIslandAgentsSettingsPanel(s *shell.Shell, p design.Palette) {
	IslandAgentsPanel(p, pg.buildIslandPanelProps(s, false))
}
