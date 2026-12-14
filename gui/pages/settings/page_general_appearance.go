package settings

import (
	"maps"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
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
			s.Bump()
		},
		UIScale: uiScale,
		OnSelectUIScale: func(percent int) {
			myui.Current().SetZoom(float32(percent) / 100)
			s.Bump()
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
			s.Bump()
		},
		TerminalFontSize: termSize,
		OnSelectTerminalFontSize: func(pt int) {
			pg.extraMu.Lock()
			ex.terminalFontSize = pt
			pg.extraMu.Unlock()
			s.Bump()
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

	shell.CallRPCAsync(s, "settings-agent-list", 5*time.Second, protocol.EndpointAgentList, nil, func(agents []protocol.Agent, err error) {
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
		s.Bump()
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
	st := s.Island.UpdateSettings(&patch)
	if !st.IslandEnabled {
		s.IslandMode = island.IslandHidden
	} else if s.IslandMode == island.IslandHidden {
		s.IslandMode = island.IslandCompact
	}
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
	pg.ensureSettingsStatusLoaded(s)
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
						s.RunRPCAsync("setting-locale", 5*time.Second, protocol.EndpointSettingUpdate.Op(), protocol.SettingsUpdate{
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
	pg.ensureAgentsLoaded(s)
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
