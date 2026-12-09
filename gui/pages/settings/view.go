package settings

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the Settings page with sidebar, active section pane, and unsaved-switch guard.
func (pg *Page) Render(s *shell.Shell) {
	p := s.Env.Palette
	myui.Row().
		Label("settings-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			type sidebarKey struct {
				tab string
				zh  bool
			}
			myui.DynamicOn(func() sidebarKey {
				trackSignals(s)
				tab, _, _, _, _, _ := pg.snapshotSettingsTab(s)
				return sidebarKey{tab: tab, zh: isZhLocale(s)}
			}, func(k sidebarKey) {
				pg.renderSettingsSidebar(s, p, k.tab)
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
										style.Font(design.DefaultTypography.Sans),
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
							pg.mountTabWatchers(s, tab)
							s.PersistentScroll(p, "settings:"+tab, func() {
								trackSignals(s)
								pg.renderSettingsPageBody(s, p)
							})
						})
					})
				})
			myui.Dynamic(func() {
				trackSignals(s)
				pg.renderUnsavedSwitchDialog(s, p)
			})
		})
}

func (pg *Page) mountTabWatchers(s *shell.Shell, tab string) {
	if pg.isDirtyCapableTab(tab) {
		first := true
		myui.Watch(func() bool {
			return pg.isTabDirtyReactive(tab)
		}, func(dirty, prev bool) {
			if first {
				first = false
				return
			}
			if dirty != prev && s != nil {
				s.Bump()
			}
		})
	}
	if tab == "general" {
		ex := pg.extra
		first := true
		type islandBoolState struct{ enabled, hidePaths bool }
		myui.Watch(func() islandBoolState {
			return islandBoolState{
				enabled:   ex.islandEnabled.Get(),
				hidePaths: ex.islandHidePaths.Get(),
			}
		}, func(cur, _ islandBoolState) {
			if first {
				first = false
				return
			}
			pg.pushIslandPatch(s, hostproto.HostIslandPayload{
				Enabled:       &cur.enabled,
				RedactDetails: &cur.hidePaths,
			})
		})
	}
}

func (pg *Page) isDirtyCapableTab(tab string) bool {
	switch tab {
	case "profile", "providers", "models", "voice", "memory", "github":
		return true
	default:
		return false
	}
}

func (pg *Page) isTabDirty(tab string) bool {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return pg.isTabDirtyLocked(tab, false)
}

func (pg *Page) isTabDirtyReactive(tab string) bool {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return pg.isTabDirtyLocked(tab, true)
}

func (pg *Page) isTabDirtyLocked(tab string, reactive bool) bool {
	switch tab {
	case "profile":
		return pg.isProfileDirtyLocked(reactive)
	case "providers":
		return pg.isProvidersDirtyLocked(reactive)
	case "models":
		return pg.isModelsDirtyLocked(reactive)
	case "voice":
		return pg.isVoiceDirtyLocked(reactive)
	case "memory":
		return pg.isMemoryDirtyLocked(reactive)
	case "github":
		return pg.isGitHubDirtyLocked(reactive)
	default:
		return false
	}
}

func (pg *Page) requestSelectTab(s *shell.Shell, targetID string) {
	if targetID == "" {
		return
	}
	activeTab, _, _, _, _, _ := pg.snapshotSettingsTab(s)
	if targetID == activeTab {
		return
	}
	if pg.isTabDirty(activeTab) {
		pg.extraMu.Lock()
		pg.extra.unsavedTarget = targetID
		pg.extra.unsavedTargetLabel = settingsTabTitle(targetID)
		openSig := pg.extra.unsavedOpen
		pg.extraMu.Unlock()
		openSig.Set(true)
		if s != nil {
			s.Bump()
		}
		return
	}
	pg.commitTabSwitch(s, targetID)
}

func (pg *Page) commitTabSwitch(s *shell.Shell, targetID string) {
	pg.mu.Lock()
	pg.Tab = targetID
	pg.mu.Unlock()
	if s != nil {
		s.SubRoute = "/" + targetID
		s.Bump()
	}
}

func (pg *Page) discardTabDrafts(s *shell.Shell, tab string) {
	switch tab {
	case "profile":
		pg.undoProfile(s)
	case "providers":
		pg.undoProviders(s)
	case "models":
		pg.undoModels(s)
	case "voice":
		pg.undoVoice(s)
	case "memory":
		pg.undoMemory(s)
	case "github":
		pg.undoGitHub(s)
	}
}

func (pg *Page) saveTabAndSwitch(s *shell.Shell, tab, targetID string) {
	done := func() { pg.commitTabSwitch(s, targetID) }
	switch tab {
	case "profile":
		pg.saveProfile(s, done)
	case "providers":
		pg.saveProviders(s, done)
	case "models":
		pg.saveModels(s, done)
	case "voice":
		pg.saveVoice(s, done)
	case "memory":
		pg.saveMemory(s, done)
	case "github":
		pg.saveGitHub(s, done)
	default:
		done()
	}
}

func (pg *Page) renderUnsavedSwitchDialog(s *shell.Shell, p design.Palette) {
	activeTab, _, _, _, _, _ := pg.snapshotSettingsTab(s)
	pg.extraMu.Lock()
	target := pg.extra.unsavedTarget
	targetLabel := pg.extra.unsavedTargetLabel
	openSig := pg.extra.unsavedOpen
	pg.extraMu.Unlock()

	UnsavedSwitchDialog(p, UnsavedSwitchDialogProps{
		Zh:          isZhLocale(s),
		Open:        openSig,
		TargetLabel: targetLabel,
		OnStay: func() {
			pg.extraMu.Lock()
			pg.extra.unsavedTarget = ""
			pg.extra.unsavedTargetLabel = ""
			pg.extraMu.Unlock()
			if s != nil {
				s.Bump()
			}
		},
		OnDiscard: func() {
			pg.discardTabDrafts(s, activeTab)
			pg.commitTabSwitch(s, target)
		},
		OnSave: func() {
			pg.saveTabAndSwitch(s, activeTab, target)
		},
	})
}

func resolveSettingsSubRoute(subRoute string) string {
	switch {
	case strings.HasPrefix(subRoute, "/profile"):
		return "profile"
	case strings.HasPrefix(subRoute, "/general"):
		return "general"
	case strings.HasPrefix(subRoute, "/appearance"):
		return "appearance"
	case strings.HasPrefix(subRoute, "/providers"):
		return "providers"
	case strings.HasPrefix(subRoute, "/models"):
		return "models"
	case strings.HasPrefix(subRoute, "/voice"):
		return "voice"
	case strings.HasPrefix(subRoute, "/memory"):
		return "memory"
	case strings.HasPrefix(subRoute, "/skills"):
		return "skills"
	case strings.HasPrefix(subRoute, "/mcp"):
		return "mcp"
	case strings.HasPrefix(subRoute, "/github"):
		return "github"
	case strings.HasPrefix(subRoute, "/connectors"), strings.HasPrefix(subRoute, "/chat"):
		return "connectors"
	case strings.HasPrefix(subRoute, "/remote"):
		return "remote"
	case strings.HasPrefix(subRoute, "/updates"), strings.HasPrefix(subRoute, "/about"):
		return "updates"
	default:
		return ""
	}
}

func settingsTabTitle(tab string) string {
	switch tab {
	case "profile":
		return locales.SettingsProfile()
	case "appearance":
		return locales.SettingsAppearance()
	case "providers":
		return locales.SettingsProviders()
	case "models":
		return locales.SettingsModels()
	case "voice":
		return locales.SettingsVoice()
	case "memory":
		return locales.SettingsMemory()
	case "skills":
		return locales.SettingsSkills()
	case "mcp":
		return locales.SettingsMcp()
	case "github":
		return "GitHub"
	case "connectors":
		return locales.SettingsChatChannels()
	case "remote":
		return locales.SettingsRemoteAccess()
	case "updates":
		return locales.SettingsDataAbout()
	default:
		return locales.SettingsGeneral()
	}
}

func settingsTabDesc(tab string, zh bool) string {
	switch tab {
	case "profile":
		return tr(zh, "Your display name, tagline, and avatar shown across chats and the Dynamic Island.", "显示在聊天、评论与灵动岛中的名称、签名与头像。")
	case "appearance":
		return locales.SettingsPapertrailsWarmLightDark()
	case "providers":
		return locales.SettingsConfigureApiKeysAcross()
	case "models":
		return tr(zh, "Assign primary models, ordered fallbacks, and deep web search across all 10 scenes.", "为 10 个业务场景配置主模型、有序回退链路与联网搜索引擎。")
	case "voice":
		return tr(zh, "Configure voice call readiness, MOSS connectivity, persona, and greeting.", "配置语音通话就绪状态、MOSS 连通性检查、语音人设与开场问候。")
	case "memory":
		return tr(zh, "Connect long-term memory services (Nowledge Mem & EverOS) for recall and sync.", "接入长期记忆来源（Nowledge Mem 与 EverOS）用于记忆召回与同步。")
	case "skills":
		return tr(zh, "Browse installed and built-in skills or author custom Markdown skills.", "浏览已安装与内置技能，或编写自定义 Markdown 技能。")
	case "mcp":
		return locales.SettingsManageClaudeCodexCursor()
	case "github":
		return locales.SettingsRefreshLocalGhAuthentication()
	case "connectors":
		return locales.SettingsExternalChatConnectors()
	case "remote":
		return locales.SettingsPairLanTailscaleClients()
	case "updates":
		return locales.SettingsSelfUpdaterStatusLocal()
	default:
		return locales.SettingsLanguageStartupPageAnd()
	}
}

func (pg *Page) snapshotSettingsTab(s *shell.Shell) (string, string, string, []ProviderConfig, string, bool) {
	pg.mu.RLock()
	tab := pg.Tab
	if s != nil {
		if routed := resolveSettingsSubRoute(s.SubRoute); routed != "" {
			tab = routed
		}
	}
	if tab == "" {
		tab = "general"
	}
	providers := append([]ProviderConfig(nil), pg.ProviderConfigs...)
	selProvID := pg.SelectedProviderID
	tailscale := pg.TailscaleEnabled
	pg.mu.RUnlock()

	pageTitle := settingsTabTitle(tab)
	pageDesc := settingsTabDesc(tab, isZhLocale(s))
	return tab, pageTitle, pageDesc, providers, selProvID, tailscale
}

func (pg *Page) renderSettingsPageBody(s *shell.Shell, p design.Palette) {
	tab, _, pageDesc, _, _, tailscale := pg.snapshotSettingsTab(s)
	pg.mu.RLock()
	pairCode := pg.PairingCode
	pg.mu.RUnlock()

	design.PageBody(design.PageWidthProse, p, func() {
		myui.Column().
			Style(style.Width(style.Percent(100)), style.Gap(24)).
			Children(func() {
				myui.Text(pageDesc).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(400),
					style.TextColor(p.Muted),
				)
				pg.renderSettingsHighlightBanner(s, p, tab)
				switch tab {
				case "profile":
					pg.renderProfilePanel(s, p)
				case "appearance":
					pg.renderAppearanceSettingsPanel(s, p)
				case "providers":
					pg.renderProvidersPanel(s, p)
				case "models":
					pg.renderModelsPanel(s, p)
				case "voice":
					pg.renderVoicePanel(s, p)
				case "memory":
					pg.renderMemoryPanel(s, p)
				case "skills":
					pg.renderSkillsPanel(s, p)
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

func (pg *Page) renderSettingsSidebar(s *shell.Shell, p design.Palette, activeTab string) {
	ux := pg.ux
	Sidebar(p, SidebarProps{
		ActiveTab: activeTab,
		Groups:    DefaultNavGroups(),
		RenderSearchBox: func() {
			pg.renderSettingsSearchBox(s, p)
		},
		RenderSearchResults: func() bool {
			return pg.renderSettingsSearchResults(s, p, ux.settingsSearch.Get())
		},
		OnSelectTab: func(id string) {
			pg.requestSelectTab(s, id)
		},
		OnOpenShortcuts: func() {
			if s != nil {
				s.OpenShortcutsModal()
			}
		},
	})
}

func settingsCard(p design.Palette, fn func()) {
	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(fn)
}

func settingsCardRow(p design.Palette, last bool, fn func()) {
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

func settingsGroupHeader(p design.Palette, left, right string) {
	myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
		myui.Text(left).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(12),
			style.FontWeight(500),
			style.TextColor(p.Muted),
		)
		if right != "" {
			myui.Text(right).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(400),
				style.TextColor(p.Faint),
			)
		}
	})
}

func settingsSectionTitle(p design.Palette, title, hint string) {
	myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
		myui.Text(title).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(13),
			style.FontWeight(500),
			style.TextColor(p.Ink),
		)
		if hint != "" {
			myui.Text(hint).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(400),
				style.TextColor(p.Muted),
			)
		}
	})
}
