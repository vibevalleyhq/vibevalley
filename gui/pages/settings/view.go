package settings

import (
	"maps"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

func settingsGutter() style.Attr {
	window := myui.Current().Size()
	return style.PaddingX(func() float32 {
		if window.Get().Width < 800 {
			return 16
		}
		return 32
	})
}

// Render mounts the Settings page with the 5-domain × 2-level indented sidebar and breadcrumb pane.
func (pg *Page) Render(s *shell.Shell) {
	myui.Watch(func() string { return pg.ux.settingsSearch.Get() }, func(query, prev string) {
		if prev != query {
			pg.ux.searchIdx.Set(0)
		}
	})
	myui.Watch(func() string {
		trackSignals(s)
		tab, _, _ := pg.snapshotSettingsTab(s)
		return tab
	}, func(tab, _ string) {
		pg.ensureTabDataLoaded(s, tab)
	})
	pg.mountStampWatchers(s)

	p := s.Env.Palette
	myui.Row().
		Label("settings-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				trackSignals(s)
				tab, _, _ := pg.snapshotSettingsTab(s)
				pg.renderSettingsSidebar(s, p, tab)
			})
			myui.Column().
				Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
				Children(func() {
					myui.Dynamic(func() {
						trackSignals(s)
						tab, leafTitle, _ := pg.snapshotSettingsTab(s)
						zh := isZhLocale(s)
						domainTitle := settingsDomainTitleForTab(tab, zh)
						flash := pg.extra.autosaveMsg.Get()

						myui.Row().
							DragWindow().
							Style(
								style.Height(44),
								settingsGutter(),
								style.Align(style.Center),
								style.Justify(style.Start),
								style.Background(p.Page),
								style.BorderWidth(0, 0, 1, 0),
								style.BorderColor(p.Line),
								style.NoShrink(true),
							).
							Children(func() {
								myui.Row().
									Style(style.Width(style.Percent(100)), style.MaxWidth(float32(design.PageWidthProse)), style.Align(style.Center), style.Justify(style.SpaceBetween)).
									Children(func() {
										myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
											if domainTitle != "" && domainTitle != leafTitle {
												design.Text(domainTitle, design.RoleMuted, p, style.SingleLine(true))
												design.Text("/", design.RoleCaption, p, style.TextColor(p.Faint))
											}
											design.Text(leafTitle, design.RoleHeading, p, style.SingleLine(true))
										})
										if flash != "" {
											design.TagWithIcon("check", flash, design.TagToneOk, p).Label("settings-autosave-pill")
										}
									})
							})
					})
					myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
						myui.DynamicOn(func() string {
							trackSignals(s)
							tab, _, _ := pg.snapshotSettingsTab(s)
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
		})
}

func (pg *Page) mountStampWatchers(s *shell.Shell) {
	if s == nil || s.Store == nil || s.Store.Stamps == nil {
		return
	}
	settingsStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Settings })
	myui.Watch(settingsStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			pg.extra.settingsLoaded = false
			pg.outbox.loaded = false
			pg.ensureSettingsStatusLoaded(s)
		}
	})
	providersStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Providers })
	myui.Watch(providersStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			pg.ux.providerLoaded = false
			pg.ensureProviderStatusLoaded(s)
		}
	})
	skillsStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Skills })
	myui.Watch(skillsStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			pg.extra.skillsLoaded = false
			if tab, _, _ := pg.snapshotSettingsTab(s); tab == "skills" {
				pg.ensureSkillsLoaded(s)
			}
		}
	})
	agentsStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Agents })
	myui.Watch(agentsStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			pg.extra.islandAgentsLoaded = false
			if tab, _, _ := pg.snapshotSettingsTab(s); tab == "island" || tab == "island-agents" || tab == "skills" {
				pg.ensureAgentsLoaded(s)
			}
		}
	})
}

func (pg *Page) ensureTabDataLoaded(s *shell.Shell, tab string) {
	switch tab {
	case "providers", "models":
		pg.ensureProviderStatusLoaded(s)
		pg.ensureSettingsStatusLoaded(s)
	case "voice":
		pg.ensureSettingsStatusLoaded(s)
		pg.ensureProviderStatusLoaded(s)
		pg.ensureVoiceCatalogLoaded(s)
	case "memory", "updates", "storage", "connectors":
		pg.ensureSettingsStatusLoaded(s)
	case "github":
		pg.ensureSettingsStatusLoaded(s)
		pg.ensureGitHubLoaded(s)
	case "skills":
		pg.ensureSkillsLoaded(s)
	case "mcp":
		pg.scheduleMcpSettingsLoad(s)
	case "remote":
		pg.RefreshRemoteStatus(s)
	case "island", "island-agents":
		pg.ensureAgentsLoaded(s)
		pg.ensureSettingsStatusLoaded(s)
	default:
		pg.ensureSettingsStatusLoaded(s)
	}
}

func (pg *Page) flashAutosave(s *shell.Shell, msg string) {
	if msg == "" {
		msg = tr(isZhLocale(s), "Applied", "已生效")
	}
	pg.extra.autosaveMsg.Set(msg)
	if s != nil {
		s.Bump()
	}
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
	if tab == "models" {
		ex := pg.extra
		first := true
		myui.Watch(func() bool {
			return ex.providerWebSearchOn.Get()
		}, func(_, _ bool) {
			if first {
				first = false
				return
			}
			pg.saveModels(s, func() { pg.flashAutosave(s, "") })
		})
	}
	if tab == "island" {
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
			pg.flashAutosave(s, "")
		})
	}
}

func (pg *Page) isDirtyCapableTab(tab string) bool {
	switch tab {
	case "general", "profile", "providers", "models", "voice", "memory", "github":
		return true
	default:
		return false
	}
}

func (pg *Page) isTabDirty(tab string) bool {
	return pg.isTabDirtyMode(tab, false)
}

func (pg *Page) isTabDirtyReactive(tab string) bool {
	return pg.isTabDirtyMode(tab, true)
}

func (pg *Page) isTabDirtyMode(tab string, reactive bool) bool {
	switch tab {
	case "general", "profile":
		return pg.isProfileDirty(reactive)
	case "providers":
		return pg.isProvidersDirty(reactive)
	case "models":
		return pg.isModelsDirty(reactive)
	case "voice":
		return pg.isVoiceDirty(reactive)
	case "memory":
		return pg.isMemoryDirty(reactive)
	case "github":
		return pg.isGitHubDirty(reactive)
	default:
		return false
	}
}

// requestSelectTab auto-saves lightweight text edits (Profile / Voice) silently and switches
// immediately without blocking the user with a modal confirmation dialog.
func (pg *Page) requestSelectTab(s *shell.Shell, targetID string) {
	if targetID == "" {
		return
	}
	if targetID == "profile" {
		targetID = "general"
	}
	activeTab, _, _ := pg.snapshotSettingsTab(s)
	if targetID == activeTab {
		return
	}
	if pg.isTabDirty(activeTab) {
		switch activeTab {
		case "general", "profile":
			pg.saveProfile(s, nil)
		case "voice":
			pg.saveVoice(s, nil)
		}
	}
	pg.commitTabSwitch(s, targetID)
}

func (pg *Page) commitTabSwitch(s *shell.Shell, targetID string) {
	pg.Tab = targetID
	pg.extra.autosaveMsg.Set("")
	if s != nil {
		s.SubRoute = "/" + targetID
		s.Bump()
	}
}

func resolveSettingsSubRoute(subRoute string) string {
	switch {
	case strings.HasPrefix(subRoute, "/profile"), strings.HasPrefix(subRoute, "/general"):
		return "general"
	case strings.HasPrefix(subRoute, "/appearance"):
		return "appearance"
	case strings.HasPrefix(subRoute, "/island-agents"):
		return "island-agents"
	case strings.HasPrefix(subRoute, "/island"):
		return "island"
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
	case strings.HasPrefix(subRoute, "/storage"):
		return "storage"
	case strings.HasPrefix(subRoute, "/updates"), strings.HasPrefix(subRoute, "/about"):
		return "updates"
	default:
		return ""
	}
}

func settingsDomainTitleForTab(tab string, zh bool) string {
	for _, g := range NavGroupsForLocale(zh) {
		for _, it := range g.Items {
			if it.ID == tab {
				return g.Title
			}
		}
	}
	return tr(zh, "Preferences", "偏好外观")
}

func settingsTabTitleLocale(tab string, zh bool) string {
	for _, g := range NavGroupsForLocale(zh) {
		for _, it := range g.Items {
			if it.ID == tab {
				return it.Text
			}
		}
	}
	return tr(zh, "General", "通用偏好")
}

func settingsTabTitle(tab string) string {
	return settingsTabTitleLocale(tab, true)
}

func settingsTabDesc(tab string, zh bool) string {
	switch tab {
	case "appearance":
		return tr(zh, "Choose a theme, adjust this window’s scale and preview code fonts.", "选择主题、调整当前窗口的缩放比例并预览代码字体。")
	case "island":
		return tr(zh, "macOS notch Dynamic Island trigger policy, compact style, and screen-share privacy.", "macOS 顶部刘海常驻行为、收起态样式与录屏隐私脱敏。")
	case "island-agents":
		return tr(zh, "Customize per-teammate pin, alert-only, ring color, and mute overrides on the notch.", "单独定制每位队友在灵动岛上的置顶、告警或隐藏策略。")
	case "providers":
		return tr(zh, "Click any provider row to expand API key & endpoint settings; switches apply immediately.", "点击服务商行展开配置密钥与端点；启用开关即改即生效。")
	case "models":
		return tr(zh, "Pick core default models in one click; expand advanced routing only when overriding sub-scenes.", "一键指定核心默认模型，其余细分场景自动继承；高阶分流按需展开。")
	case "voice":
		return tr(zh, "Voice call readiness, realtime speech engine, persona, and greeting.", "统一管理语音通话引擎、MOSS 连通性与通话人设问候。")
	case "memory":
		return tr(zh, "Connect long-term memory services (Nowledge Mem & EverOS) for automatic recall.", "接入跨会话长期记忆源（Nowledge Mem 与 EverOS），自动召回与沉淀经验。")
	case "skills":
		return tr(zh, "Browse installed and built-in skills or edit custom Markdown skills.", "浏览内置与已安装技能目录，或按需编辑自定义 Markdown 技能。")
	case "mcp":
		return tr(zh, "Sync VibeValley tools into local coding hosts and manage custom MCP servers.", "将工作台工具桥一键同步至外部编码宿主，并管理第三方 MCP 服务。")
	case "github":
		return tr(zh, "Reuse local GitHub CLI authentication or configure a personal access token.", "同步本机 GitHub CLI 登录态，用于拉取仓库状态、评审与合并 PR。")
	case "connectors":
		return tr(zh, "Bridge WeChat, Feishu, and QQ bots to receive blocked-task alerts and reply remotely.", "通过微信、飞书与 QQ 接收任务阻塞提醒并远程回复指令。")
	case "remote":
		return tr(zh, "Pair iOS mobile clients over LAN or Tailscale (loopback 127.0.0.1 by default).", "开启局域网或 Tailscale 加密配对以连接移动端（默认仅监听 127.0.0.1）。")
	case "updates":
		return tr(zh, "Manage desktop release channels, software updates, and the `vibevalley` terminal CLI.", "管理桌面端自动更新通道与终端 `vibevalley` 命令行工具。")
	case "storage":
		return tr(zh, "All workspace state lives in a single local SQLite WAL store; API keys stay local.", "所有工作台状态保存在本机单一 SQLite 库中，可一键在访达中打开目录。")
	default:
		return tr(zh, "Your collaborative identity, interface language, and default launch view.", "展示在协作与灵动岛中的个人身份，以及界面语言与冷启动默认落点。")
	}
}

func (pg *Page) snapshotSettingsTab(s *shell.Shell) (string, string, string) {
	tab := pg.Tab
	if s != nil {
		if routed := resolveSettingsSubRoute(s.SubRoute); routed != "" {
			tab = routed
		}
	}
	if tab == "" || tab == "profile" {
		tab = "general"
	}

	zh := isZhLocale(s)
	pageTitle := settingsTabTitleLocale(tab, zh)
	pageDesc := settingsTabDesc(tab, zh)
	return tab, pageTitle, pageDesc
}

func (pg *Page) renderSettingsPageBody(s *shell.Shell, p design.Palette) {
	tab, _, pageDesc := pg.snapshotSettingsTab(s)

	myui.Column().
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.PaddingTop(20), style.PaddingBottom(36), settingsGutter(), style.Background(p.Page)).
		Children(func() {
			myui.Column().
				Style(style.Width(style.Percent(100)), style.MaxWidth(float32(design.PageWidthProse)), style.Gap(20)).
				Children(func() {
					design.Text(pageDesc, design.RoleBody, p, style.TextColor(p.Muted))
					pg.renderSettingsHighlightBanner(s, p, tab)
					switch tab {
					case "appearance":
						pg.renderAppearanceSettingsPanel(s, p)
					case "island":
						pg.renderIslandSettingsPanel(s, p)
					case "island-agents":
						pg.renderIslandAgentsSettingsPanel(s, p)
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
						pg.renderRemotePairingPanel(s, p)
					case "updates":
						pg.renderUpdatesPanel(s, p)
					case "storage":
						pg.renderStoragePanel(s, p)
					default:
						pg.renderGeneralSettingsPanel(s, p)
					}
				})
		})
}

func (pg *Page) readyProviderCountBadge() string {
	n := 0
	for _, item := range pg.extra.providers {
		if pmProviderActive(item) {
			n++
		}
	}
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func (pg *Page) renderSettingsSidebar(s *shell.Shell, p design.Palette, activeTab string) {
	ux := pg.ux
	zh := isZhLocale(s)
	groups := NavGroupsForLocale(zh)
	if badge := pg.readyProviderCountBadge(); badge != "" {
		for gi := range groups {
			for ii := range groups[gi].Items {
				if groups[gi].Items[ii].ID == "providers" {
					groups[gi].Items[ii].Badge = badge
				}
			}
		}
	}

	collapsed := make(map[string]bool, len(pg.extra.collapsedDomains))
	maps.Copy(collapsed, pg.extra.collapsedDomains)

	Sidebar(p, SidebarProps{
		ActiveTab:        activeTab,
		Groups:           groups,
		CollapsedDomains: collapsed,
		ScrollState:      s.ScrollState("settings:sidebar"),
		OnToggleDomain: func(domainID string) {
			pg.extra.collapsedDomains[domainID] = !pg.extra.collapsedDomains[domainID]
			if s != nil {
				s.Bump()
			}
		},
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
		design.Text(left, design.RoleMuted, p)
		if right != "" {
			design.Text(right, design.RoleCaption, p)
		}
	})
}

func settingsSectionTitle(p design.Palette, title, hint string) {
	myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
		design.Text(title, design.RoleBody, p)
		if hint != "" {
			design.Text(hint, design.RoleMuted, p)
		}
	})
}
