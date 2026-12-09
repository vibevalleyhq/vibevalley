package settings

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizsettings "vibevalley.dev/vibevalley/gui/components/biz/settings"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the Settings page with sidebar and active section pane.
func (pg *Page) Render(s *shell.Shell) {
	p := s.Env.Palette
	myui.Row().
		Label("settings-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				trackSignals(s)
				tab, _, _, _, _, _ := pg.snapshotSettingsTab(s)
				pg.renderSettingsSidebar(s, p, tab)
			})
			myui.Column().
				Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
				Children(func() {
					myui.Dynamic(func() {
						trackSignals(s)
						_, pageTitle, _, _, _, _ := pg.snapshotSettingsTab(s)
						myui.Row().
							DragWindow().
							Style(
								style.Height(44),
								style.PaddingX(32),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Background(p.Page),
								style.BorderWidth(0, 0, 1, 0),
								style.BorderColor(p.Line),
								style.NoShrink(true),
							).
							Children(func() {
								myui.Row().Style(style.Width(style.Percent(100)), style.MaxWidth(720), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
									myui.Text(pageTitle).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(600),
										style.TextColor(p.Ink),
										style.SingleLine(true),
									)
								})
							})
					})
					myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
						myui.DynamicOn(func() string {
							trackSignals(s)
							tab, _, _, _, _, _ := pg.snapshotSettingsTab(s)
							return tab
						}, func(tab string) {
							s.PersistentScroll(p, "settings:"+tab, func() {
								trackSignals(s)
								pg.renderSettingsPageBody(s, p)
							})
						})
					})
				})
		})
}

func (pg *Page) snapshotSettingsTab(s *shell.Shell) (string, string, string, []ProviderConfig, string, bool) {
	pg.mu.RLock()
	tab := pg.Tab
	switch {
	case strings.HasPrefix(s.SubRoute, "/general"):
		tab = "general"
	case strings.HasPrefix(s.SubRoute, "/appearance"):
		tab = "appearance"
	case strings.HasPrefix(s.SubRoute, "/remote"):
		tab = "remote"
	case strings.HasPrefix(s.SubRoute, "/providers"):
		tab = "providers"
	case strings.HasPrefix(s.SubRoute, "/mcp"):
		tab = "mcp"
	case strings.HasPrefix(s.SubRoute, "/github"):
		tab = "github"
	case strings.HasPrefix(s.SubRoute, "/connectors"):
		tab = "connectors"
	case strings.HasPrefix(s.SubRoute, "/updates"):
		tab = "updates"
	}
	if tab == "" {
		tab = "general"
	}
	providers := append([]ProviderConfig(nil), pg.ProviderConfigs...)
	selProvID := pg.SelectedProviderID
	tailscale := pg.TailscaleEnabled
	pg.mu.RUnlock()

	pageTitle := locales.SettingsGeneral()
	pageDesc := locales.SettingsLanguageStartupPageAnd()
	switch tab {
	case "appearance":
		pageTitle = locales.SettingsAppearance()
		pageDesc = locales.SettingsPapertrailsWarmLightDark()
	case "providers":
		pageTitle = locales.SettingsProviders()
		pageDesc = locales.SettingsConfigureApiKeysAcross()
	case "mcp":
		pageTitle = locales.SettingsMcp()
		pageDesc = locales.SettingsManageClaudeCodexCursor()
	case "github":
		pageTitle = "GitHub"
		pageDesc = locales.SettingsRefreshLocalGhAuthentication()
	case "connectors":
		pageTitle = locales.SettingsChatChannels()
		pageDesc = locales.SettingsExternalChatConnectors()
	case "remote":
		pageTitle = locales.SettingsRemoteAccess()
		pageDesc = locales.SettingsPairLanTailscaleClients()
	case "updates":
		pageTitle = locales.SettingsDataAbout()
		pageDesc = locales.SettingsSelfUpdaterStatusLocal()
	}
	return tab, pageTitle, pageDesc, providers, selProvID, tailscale
}

func (pg *Page) renderSettingsPageBody(s *shell.Shell, p components.Palette) {
	tab, _, pageDesc, providers, selProvID, tailscale := pg.snapshotSettingsTab(s)
	pg.mu.RLock()
	pairCode := pg.PairingCode
	pg.mu.RUnlock()

	components.PageBody(components.PageWidthProse, p, func() {
		myui.Column().
			Style(style.Width(style.Percent(100)), style.Gap(24)).
			Children(func() {
				myui.Text(pageDesc).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(400),
					style.TextColor(p.Muted),
				)
				pg.renderSettingsHighlightBanner(s, p, tab)
				switch tab {
				case "appearance":
					pg.renderAppearanceSettingsPanel(s, p)
				case "providers":
					pg.renderProvidersPanel(s, p, providers, selProvID)
				case "mcp":
					pg.renderMcpSettingsPanel(s, p)
				case "github":
					pg.renderGitHubSettingsPanel(s, p)
				case "connectors":
					pg.renderConnectorsSettingsPanel(s, p)
				case "remote":
					pg.renderRemotePairingPanel(s, p, tailscale, pairCode)
				case "updates":
					pg.renderUpdatesPanel(s, p)
				default:
					pg.renderGeneralSettingsPanel(s, p)
				}
			})
	})
}

func (pg *Page) renderSettingsSidebar(s *shell.Shell, p components.Palette, activeTab string) {
	ux := pg.ux
	bizsettings.Sidebar(p, bizsettings.SidebarProps{
		ActiveTab: activeTab,
		Groups:    bizsettings.DefaultNavGroups(),
		RenderSearchBox: func() {
			pg.renderSettingsSearchBox(s, p)
		},
		RenderSearchResults: func() bool {
			return pg.renderSettingsSearchResults(s, p, ux.settingsSearch.Get())
		},
		OnSelectTab: func(id string) {
			pg.mu.Lock()
			pg.Tab = id
			pg.mu.Unlock()
			s.SubRoute = "/" + id
			s.Bump()
		},
		OnOpenShortcuts: func() {
			if s != nil {
				s.OpenShortcutsModal()
			}
		},
	})
}

func settingsCard(p components.Palette, fn func()) {
	// SettingsGroup card: rounded-xl (12), border-line, bg-elevated, rows handle px-4 py-3
	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Radius(components.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(fn)
}

func settingsCardRow(p components.Palette, last bool, fn func()) {
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(52),
		style.Padding(12, 16, 12, 16),
		style.Gap(16),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
	}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	myui.Row().Style(attrs...).Children(fn)
}

func settingsGroupHeader(p components.Palette, left, right string) {
	// TSX SettingsGroup: heading 12px 600 text-muted, note 11px 400 text-faint
	myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
		myui.Text(left).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
			style.FontWeight(500),
			style.TextColor(p.Muted),
		)
		if right != "" {
			myui.Text(right).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(400),
				style.TextColor(p.Faint),
			)
		}
	})
}

func settingsSectionTitle(p components.Palette, title, hint string) {
	// TSX SettingRow: label 13px 500 text-ink, hint 12px 400 text-muted
	myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
		myui.Text(title).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(13),
			style.FontWeight(500),
			style.TextColor(p.Ink),
		)
		if hint != "" {
			myui.Text(hint).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(400),
				style.TextColor(p.Muted),
			)
		}
	})
}

func (pg *Page) renderAppearanceSettingsPanel(s *shell.Shell, p components.Palette) {
	bizsettings.AppearancePanel(p, bizsettings.AppearancePanelProps{
		ThemeChoice: s.ThemeChoice,
		OnSelectTheme: func(id string) {
			s.SetTheme(id)
		},
	})
}

func (pg *Page) renderGeneralSettingsPanel(s *shell.Shell, p components.Palette) {
	ex := pg.extra
	pg.extraMu.Lock()
	startup := ex.startupLanding
	triggerMode := ex.islandTriggerMode
	compactStyle := ex.islandCompactStyle
	pg.extraMu.Unlock()

	activeLang := "zh"
	if s.Locale == protocol.LocaleEn {
		activeLang = "en"
	}

	bizsettings.GeneralPanel(p, bizsettings.GeneralPanelProps{
		Locale:             activeLang,
		StartupLanding:     startup,
		IslandEnabled:      ex.islandEnabled,
		IslandTriggerMode:  triggerMode,
		IslandCompactStyle: compactStyle,
		IslandHidePaths:    ex.islandHidePaths,
		OnSelectLocale: func(id string) {
			if id == "en" {
				s.SetLocale(protocol.LocaleEn)
			} else {
				s.SetLocale(protocol.LocaleZh)
			}
		},
		OnSelectStartup: func(id string) {
			pg.extraMu.Lock()
			ex.startupLanding = id
			pg.extraMu.Unlock()
			s.Bump()
		},
		OnSelectTriggerMode: func(id string) {
			pg.extraMu.Lock()
			ex.islandTriggerMode = id
			pg.extraMu.Unlock()
			s.Bump()
		},
		OnSelectCompactStyle: func(id string) {
			pg.extraMu.Lock()
			ex.islandCompactStyle = id
			pg.extraMu.Unlock()
			s.Bump()
		},
		RenderAgentPolicies: func() {
			myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
				myui.Box().Style(style.Padding(12, 16, 10, 16)).Children(func() {
					settingsSectionTitle(p, locales.SettingsAgentDisplayPolicies(), locales.SettingsConfigurePerAgentIsland())
				})
				myui.Row().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(6, 16, 6, 16),
						style.Background(p.Side),
						style.BorderWidth(1, 0, 1, 0),
						style.BorderColor(p.Line),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
					).
					Children(func() {
						myui.Text(locales.SettingsAgent()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(p.Faint))
						myui.Row().Style(style.Gap(28), style.Align(style.Center)).Children(func() {
							myui.Text(locales.SettingsVisibility()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(p.Faint))
							myui.Text(locales.SettingsRing()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(p.Faint))
							myui.Text(locales.SettingsBadge()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(p.Faint))
						})
					})
				agentPolicies := []struct {
					name string
					role string
					code string
				}{
					{"全能主助手", "orchestrator", "O-01"},
					{"Claude Code", "claude", "W-01"},
					{"Codex", "codex", "W-02"},
				}
				for i, ap := range agentPolicies {
					curAP := ap
					pg.extraMu.Lock()
					vis := ex.agentPolicyVisibility[curAP.code]
					if vis == "" {
						vis = "standard"
					}
					badgeSig := ex.agentPolicyBadge[curAP.code]
					pg.extraMu.Unlock()
					rowAttrs := []style.Attr{
						style.Width(style.Percent(100)),
						style.Padding(10, 16, 10, 16),
						style.Gap(10),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
					}
					if i < len(agentPolicies)-1 {
						rowAttrs = append(rowAttrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
					}
					myui.Row().Style(rowAttrs...).Children(func() {
						myui.Row().Style(style.Gap(8), style.MinWidth(0), style.Align(style.Center)).Children(func() {
							components.AgentAvatar(curAP.name, curAP.role, 24, p)
							components.EllipsisText(curAP.name,
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							components.PillBadge(curAP.code, p)
						})
						myui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
							components.SegmentedControl([]components.SegmentedOption{
								{ID: "pin", Label: locales.SettingsPin()},
								{ID: "standard", Label: locales.SettingsStandard()},
								{ID: "alerts", Label: locales.SettingsAlerts()},
								{ID: "mute", Label: locales.SettingsHide()},
							}, vis, func(next string) {
								pg.extraMu.Lock()
								ex.agentPolicyVisibility[curAP.code] = next
								pg.extraMu.Unlock()
								s.Bump()
							}, p)
							myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								components.StatusDot(10, p.Accent)
								components.StatusDot(10, p.Leaf)
								components.StatusDot(10, p.Wheat)
								components.StatusDot(10, p.Berry)
								components.StatusDot(10, p.Water)
							})
							if badgeSig != nil {
								components.Switch(badgeSig, curAP.name, p)
							}
						})
					})
				}
			})
		},
	})
}
