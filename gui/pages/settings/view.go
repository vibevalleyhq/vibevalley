package settings

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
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
						pg.extraMu.Lock()
						flash := pg.extra.autosaveMsg
						pg.extraMu.Unlock()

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
	pg.extraMu.Lock()
	if msg == "" {
		msg = tr(isZhLocale(s), "Applied", "已生效")
	}
	pg.extra.autosaveMsg = msg
	pg.extraMu.Unlock()
	if s != nil {
		s.MarkDirty()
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
				s.MarkDirty()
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
	case "general", "profile":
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
	pg.mu.Lock()
	pg.Tab = targetID
	pg.mu.Unlock()
	pg.extraMu.Lock()
	pg.extra.autosaveMsg = ""
	pg.extraMu.Unlock()
	if s != nil {
		s.SubRoute = "/" + targetID
		s.MarkDirty()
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
	pg.mu.RLock()
	tab := pg.Tab
	if s != nil {
		if routed := resolveSettingsSubRoute(s.SubRoute); routed != "" {
			tab = routed
		}
	}
	if tab == "" || tab == "profile" {
		tab = "general"
	}
	pg.mu.RUnlock()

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
	pg.extraMu.Lock()
	conns := pg.extra.providerConns
	n := 0
	for _, c := range conns {
		if pmConnActive(c) {
			n++
		}
	}
	pg.extraMu.Unlock()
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

	pg.extraMu.Lock()
	collapsed := make(map[string]bool, len(pg.extra.collapsedDomains))
	maps.Copy(collapsed, pg.extra.collapsedDomains)
	pg.extraMu.Unlock()

	Sidebar(p, SidebarProps{
		ActiveTab:        activeTab,
		Groups:           groups,
		CollapsedDomains: collapsed,
		ScrollState:      s.ScrollState("settings:sidebar"),
		OnToggleDomain: func(domainID string) {
			pg.extraMu.Lock()
			pg.extra.collapsedDomains[domainID] = !pg.extra.collapsedDomains[domainID]
			pg.extraMu.Unlock()
			if s != nil {
				s.MarkDirty()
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

// --- #048 Settings Fuzzy Search & Highlight ---

type settingsSearchEntry struct {
	ID, Tab, TitleZh, TitleEn, TabZh, TabEn, Keywords, Action string
}

var settingsSearchIndex = []settingsSearchEntry{
	{ID: "profile", Tab: "general", TitleZh: "个人资料", TitleEn: "Profile & Avatar", TabZh: "偏好外观 / 通用偏好", TabEn: "Preferences / General", Keywords: "profile name tagline avatar portrait monogram 个人 资料 头像 名字 签名"},
	{ID: "language", Tab: "general", TitleZh: "界面语言", TitleEn: "Language", TabZh: "偏好外观 / 通用偏好", TabEn: "Preferences / General", Keywords: "language locale zh en 语言 中文 english"},
	{ID: "startup", Tab: "general", TitleZh: "默认启动", TitleEn: "Default View", TabZh: "偏好外观 / 通用偏好", TabEn: "Preferences / General", Keywords: "startup launch workbench farm 启动 农场 工作台"},
	{ID: "theme", Tab: "appearance", TitleZh: "外观排版", TitleEn: "Appearance & Fonts", TabZh: "偏好外观 / 外观排版", TabEn: "Preferences / Appearance", Keywords: "theme dark light system appearance motion scale font mono terminal 主题 外观 深色 浅色 动效 缩放 字体 终端"},
	{ID: "providers", Tab: "providers", TitleZh: "服务商", TitleEn: "Providers & Keys", TabZh: "模型语音 / 服务商", TabEn: "Models / Providers", Keywords: "provider api key deepseek openai anthropic claude gemini kimi qwen moss 供应商 服务商 模型 密钥"},
	{ID: "models", Tab: "models", TitleZh: "模型路由", TitleEn: "Model Routing", TabZh: "模型语音 / 模型路由", TabEn: "Models / Routing", Keywords: "models scene binding fallback orchestrator polish vision image web search tavily exa brave 场景 模型 路由 回退 联网 搜索"},
	{ID: "voice", Tab: "voice", TitleZh: "实时语音", TitleEn: "Realtime Voice", TabZh: "模型语音 / 实时语音", TabEn: "Models / Voice", Keywords: "voice call moss persona greeting speech transcription tts asr 语音 通话 人设 问候 朗读 转写"},
	{ID: "island", Tab: "island", TitleZh: "刘海样式", TitleEn: "Notch Style", TabZh: "灵动岛 / 刘海样式", TabEn: "Dynamic Island / Notch", Keywords: "island notch 灵动岛 刘海 脱敏 录屏"},
	{ID: "island-agents", Tab: "island-agents", TitleZh: "队友策略", TitleEn: "Teammates", TabZh: "灵动岛 / 队友策略", TabEn: "Dynamic Island / Teammates", Keywords: "island agent pin mute 队友 置顶 静音 策略"},
	{ID: "mcp", Tab: "mcp", TitleZh: "MCP 服务", TitleEn: "MCP Servers", TabZh: "连接扩展 / MCP 服务", TabEn: "Integrations / MCP", Keywords: "mcp server stdio http claude codex cursor antigravity 服务器 宿主"},
	{ID: "github", Tab: "github", TitleZh: "GitHub", TitleEn: "GitHub", TabZh: "连接扩展 / GitHub", TabEn: "Integrations / GitHub", Keywords: "github gh pr token pat 仓库 同步 令牌"},
	{ID: "memory", Tab: "memory", TitleZh: "长期记忆", TitleEn: "Long-term Memory", TabZh: "连接扩展 / 长期记忆", TabEn: "Integrations / Memory", Keywords: "memory nowledge everos mcp recall knowledge 记忆 知识库 长期记忆"},
	{ID: "skills", Tab: "skills", TitleZh: "技能目录", TitleEn: "Skills Catalog", TabZh: "连接扩展 / 技能目录", TabEn: "Integrations / Skills", Keywords: "skills catalog custom builtin installed markdown 技能 目录 自定义 内置"},
	{ID: "remote", Tab: "remote", TitleZh: "远程配对", TitleEn: "Remote Pairing", TabZh: "连接扩展 / 远程配对", TabEn: "Integrations / Remote", Keywords: "remote lan tailscale pair token device 远程 配对 局域网 设备"},
	{ID: "weixin", Tab: "connectors", TitleZh: "微信连接器", TitleEn: "WeChat Connector", TabZh: "连接扩展 / 消息渠道", TabEn: "Integrations / Channels", Keywords: "wechat weixin qr 微信 扫码 连接器 渠道"},
	{ID: "feishu-qq", Tab: "connectors", TitleZh: "飞书与 QQ", TitleEn: "Feishu & QQ", TabZh: "连接扩展 / 消息渠道", TabEn: "Integrations / Channels", Keywords: "feishu qq bot appid secret 飞书 连接器 机器人"},
	{ID: "outbox", Tab: "connectors", TitleZh: "积压清理", TitleEn: "Outbox Cleanup", TabZh: "连接扩展 / 消息渠道", TabEn: "Integrations / Channels", Keywords: "outbox pending clear drop cleanup 未投递 清理 待发 队列 积压"},
	{ID: "updates", Tab: "updates", TitleZh: "版本更新", TitleEn: "Updates & CLI", TabZh: "系统关于 / 版本更新", TabEn: "System / Updates", Keywords: "update alpha stable feed changelog version cli 更新 版本 通道 变更 日志 命令行"},
	{ID: "storage", Tab: "storage", TitleZh: "本地存储", TitleEn: "Local Storage", TabZh: "系统关于 / 本地存储", TabEn: "System / Storage", Keywords: "storage home path sqlite movies 存储 目录 数据 视频"},
	{ID: "shortcuts", Tab: "general", TitleZh: "快捷键", TitleEn: "Shortcuts", TabZh: "快捷键", TabEn: "Shortcuts", Keywords: "shortcut keybind hotkey 快捷键 按键 键位", Action: "shortcuts"},
}

func matchSettingsSearch(query string) []settingsSearchEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	tokens := strings.Fields(q)
	var out []settingsSearchEntry
	for _, item := range settingsSearchIndex {
		hay := strings.ToLower(item.TitleZh + " " + item.TitleEn + " " + item.TabZh + " " + item.TabEn + " " + item.Keywords)
		matched := true
		for _, tok := range tokens {
			if !strings.Contains(hay, tok) && !fuzzySubseqMatch(hay, tok) {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, item)
		}
	}
	return out
}

func fuzzySubseqMatch(hay, needle string) bool {
	nr := []rune(needle)
	if len(nr) < 2 {
		return false
	}
	idx := 0
	for _, r := range hay {
		if r == nr[idx] {
			idx++
			if idx == len(nr) {
				return true
			}
		}
	}
	return false
}

func (pg *Page) activateSettingsSearchEntry(s *shell.Shell, entry settingsSearchEntry) {
	ux := pg.ux
	pg.uxMu.Lock()
	ux.highlightSection, ux.highlightTitle = entry.ID, design.PickLocale(isZhLocale(s), entry.TitleZh, entry.TitleEn)
	pg.uxMu.Unlock()
	for i, match := range matchSettingsSearch(ux.settingsSearch.Peek()) {
		if match.ID == entry.ID {
			ux.searchIdx.Set(i)
			break
		}
	}
	if entry.Action == "shortcuts" {
		if s != nil {
			s.OpenShortcutsModal()
		}
		return
	}
	pg.requestSelectTab(s, entry.Tab)
}

func (pg *Page) moveSearchSelection(_ *shell.Shell, delta int) bool {
	ux := pg.ux
	matches := matchSettingsSearch(ux.settingsSearch.Peek())
	if len(matches) == 0 {
		return false
	}
	idx := ux.searchIdx.Peek() + delta
	if idx < 0 {
		idx = len(matches) - 1
	} else if idx >= len(matches) {
		idx = 0
	}
	ux.searchIdx.Set(idx)
	return true
}

func (pg *Page) activateSelectedSearch(s *shell.Shell) bool {
	ux := pg.ux
	matches := matchSettingsSearch(ux.settingsSearch.Peek())
	if len(matches) == 0 {
		return false
	}
	idx := ux.searchIdx.Peek()
	if idx < 0 || idx >= len(matches) {
		idx = 0
	}
	pg.activateSettingsSearchEntry(s, matches[idx])
	return true
}

func (pg *Page) renderSettingsSearchBox(s *shell.Shell, p design.Palette) {
	ux := pg.ux
	myui.Row().
		Style(style.Width(style.Percent(100)), style.Height(28), style.PaddingX(8), style.Gap(6),
			style.Align(style.Center), style.Radius(design.DefaultRadii.MD),
			style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() {
			design.Icon("search", 13.5, p.Faint)
			inp := design.BareInput(ux.settingsSearch, p)
			inp.Label("settings-search-input")
			inp.Placeholder(locales.SettingsSearchSettings())
			inp.Style(style.Grow(1), style.MinWidth(0), style.Height(24), design.FontSans(),
				style.FontSize(12), style.TextColor(p.Ink), style.Background(style.Transparent), style.BorderWidth(0))
			inp.OnTextKey(func(k myui.TextKey) bool {
				switch k.Key {
				case myui.KeyDown:
					return pg.moveSearchSelection(s, 1)
				case myui.KeyUp:
					return pg.moveSearchSelection(s, -1)
				case myui.KeyEnter:
					return pg.activateSelectedSearch(s)
				}
				return false
			})
			inp.OnSubmit(func() {
				pg.activateSelectedSearch(s)
			})
			myui.Show(func() bool { return strings.TrimSpace(ux.settingsSearch.Get()) != "" }, func() {
				myui.ButtonBase().Label("settings-search-clear").Style(style.Cursor(style.CursorPointer), style.NoShrink(true)).
					OnClick(func() {
						ux.settingsSearch.Set("")
						ux.searchIdx.Set(0)
						pg.uxMu.Lock()
						ux.highlightSection, ux.highlightTitle = "", ""
						pg.uxMu.Unlock()
						s.MarkDirty()
					}).Children(func() { design.Icon("close", 11, p.Faint) })
			})
		})
}

func (pg *Page) renderSettingsSearchResults(s *shell.Shell, p design.Palette, rawQuery string) bool {
	q := strings.TrimSpace(rawQuery)
	if q == "" {
		return false
	}
	matches, zh := matchSettingsSearch(q), isZhLocale(s)
	selIdx := pg.ux.searchIdx.Get()
	if selIdx < 0 || selIdx >= len(matches) {
		selIdx = 0
	}
	myui.Column().Label("settings-search-results").Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		if len(matches) == 0 {
			design.Text(design.PickLocale(zh, "未找到匹配设置项", "No matching settings"), design.RoleMuted, p, style.Padding(10))
			return
		}
		for i, m := range matches {
			entry := m
			bg, border := p.Page, p.Line
			if i == selIdx {
				bg, border = p.Selected, p.Accent
			}
			myui.ButtonBase().Label("settings-search-result-"+entry.ID).
				Style(style.Direction(style.Vertical), style.Width(style.Percent(100)), style.Padding(7, 10, 7, 10),
					style.Gap(2), style.Radius(design.DefaultRadii.MD), style.Background(bg),
					style.BorderWidth(1), style.BorderColor(border), style.Hover(style.Background(p.Hover)),
					style.Cursor(style.CursorPointer)).
				OnClick(func() { pg.activateSettingsSearchEntry(s, entry) }).
				Children(func() {
					design.Text(design.PickLocale(zh, entry.TitleZh, entry.TitleEn), design.RoleBody, p, style.SingleLine(true))
					design.Text(design.PickLocale(zh, entry.TabZh, entry.TabEn), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
				})
		}
	})
	return true
}

func (pg *Page) renderSettingsHighlightBanner(s *shell.Shell, p design.Palette, activeTab string) {
	ux := pg.ux
	pg.uxMu.Lock()
	sec, title := ux.highlightSection, ux.highlightTitle
	pg.uxMu.Unlock()
	if sec == "" {
		return
	}
	if !slices.ContainsFunc(settingsSearchIndex, func(item settingsSearchEntry) bool { return item.ID == sec && item.Tab == activeTab }) {
		return
	}
	msg := fmt.Sprintf(design.PickLocale(isZhLocale(s), "已定位到设置项：%s", "Located setting: %s"), title)
	myui.Row().Label("settings-search-highlight-"+sec).
		Style(style.Width(style.Percent(100)), style.Padding(8, 12, 8, 12), style.Gap(8),
			style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(design.DefaultRadii.MD),
			style.Background(p.Selected), style.BorderWidth(1), style.BorderColor(p.Accent)).
		Children(func() {
			myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
				design.Icon("search", 13, p.Accent)
				design.Text(msg, design.RoleMuted, p, style.TextColor(p.Ink))
			})
			design.IconButton("close", locales.CommonCancel(), false, p).OnClick(func() {
				pg.uxMu.Lock()
				ux.highlightSection, ux.highlightTitle = "", ""
				pg.uxMu.Unlock()
				s.MarkDirty()
			})
		})
}

// ProviderConfig holds desktop UI state for one of VibeValley's 13 supported AI providers.
type ProviderConfig struct {
	ID         string
	Name       string
	Family     string // "anthropic" | "openai" | "gemini"
	BaseURL    string
	Model      string
	Configured bool
	StatusText string
}

type settingsExtraState struct {
	providerKeyInput    *myui.Signal[string]
	bots                map[protocol.ConnectorID]botInputs
	connectorVerifyCode *myui.Signal[string]
	connectorChannelID  *myui.Signal[string]
	connectorNotice     string
	mcpNotice           string
	tasks               *kitcore.TaskGroup
	busyConnector       map[string]bool
	qrCacheText         string
	qrCacheBmp          *myui.Bitmap

	mcpAsync           state.AsyncStatus
	mcpList            *protocol.McpListResult
	mcpSelectedHost    protocol.McpHostId
	mcpRepoPath        *myui.Signal[string]
	mcpServers         map[protocol.McpHostId][]protocol.McpServerEntry
	mcpConfigPath      map[protocol.McpHostId]string
	mcpSnippetHost     protocol.McpHostId
	mcpFormOpen        bool
	mcpServerName      *myui.Signal[string]
	mcpServerTransport protocol.McpServerTransportKind
	mcpServerCommand   *myui.Signal[string]
	mcpServerArgs      *myui.Signal[string]
	mcpServerURL       *myui.Signal[string]

	startupLanding        string
	islandEnabled         *myui.Signal[bool]
	islandTriggerMode     string
	islandCompactStyle    string
	islandHidePaths       *myui.Signal[bool]
	islandSynced          bool
	islandAgents          []IslandAgent
	islandAgentsLoaded    bool
	islandAgentsLoading   bool
	islandAgentPolicies   map[string]IslandAgentPolicy
	agentPolicyVisibility map[string]string
	agentPolicyBadge      map[string]*myui.Signal[bool]

	// Unsaved switch dialog state.
	unsavedOpen        *myui.Signal[bool]
	unsavedTarget      string
	unsavedTargetLabel string

	// Appearance (device-local preferences).
	motionChoice string // "on" | "off" | "system"

	monoFont             string
	terminalFontSize     int
	installedFonts       []string
	installedFontsLoaded bool
	fontPickerOpen       *myui.Signal[bool]
	fontQuery            *myui.Signal[string]
	previewFont          *myui.Signal[string]
	appearanceErr        string

	// Shared SettingsStatus (setting.get).
	settingsLoaded  bool
	settingsLoading bool
	settingsStatus  *protocol.SettingsStatus

	// Profile drafts & state.
	profileDisplayName      *myui.Signal[string]
	profileTagline          *myui.Signal[string]
	profileAvatarPreset     string
	profileAvatarAttachID   string
	profileAvatarPNG        []byte
	profileSavedDisplayName string
	profileSavedTagline     string
	profileSavedPreset      string
	profileSavedAttachID    string
	profileBusy             bool
	profileUploading        bool
	profileErr              string
	profileNotice           string

	// Voice drafts & state.
	voicePersona          *myui.Signal[string]
	voiceGreeting         *myui.Signal[string]
	voiceActionModel      *myui.Signal[string]
	voiceSavedPersona     string
	voiceSavedGreeting    string
	voiceSavedActionModel string
	voiceBusy             bool
	voiceErr              string
	voiceNotice           string
	voiceCallBusy         bool
	voiceMoss             MossVerifyState
	voiceCatalog          []string
	voiceCatalogLoaded    bool
	voiceCatalogLoading   bool

	// Memory drafts & state (fields/flags live in strFields/boolFlags).
	memorySaved  map[protocol.MemorySourceKind]*protocol.MemorySource
	memoryBusy   bool
	memoryErr    string
	memoryNotice string

	// GitHub state.
	ghLoaded        bool
	ghLoading       bool
	ghRefreshing    bool
	ghStatus        *protocol.GitHubStatus
	ghTokenDraft    *myui.Signal[string]
	ghTokenRemoving *myui.Signal[bool]
	ghBusy          bool
	ghErr           string
	ghNotice        string

	// Full ProviderStatus & Models Policy state.
	providerStatus             *protocol.ProviderStatus
	providerRevision           int64
	providerConns              []protocol.ProviderConnection
	providerBindings           map[protocol.ProviderScene]protocol.ProviderBinding
	providerPolicies           []protocol.ProviderScenePolicy
	providerWebSearchOn        *myui.Signal[bool]
	providerSearchEngine       protocol.WebSearchEngine
	providerSearchKeyDraft     *myui.Signal[string]
	providerSearchKeyRemoving  bool
	providerSearchBaseURLDraft *myui.Signal[string]
	providerAddOpen            *myui.Signal[bool]
	providerRemovingKeys       map[string]bool
	providerVerifyingID        string
	providerChoosing           bool
	providerFocusID            string
	providerReturnPicker       string
	providerReturnID           string
	providerFailedID           string
	modelsUndoScene            protocol.ProviderScene
	modelsUndoBinding          protocol.ProviderBinding
	providerDirtySig           *myui.Signal[bool]
	modelsDirtySig             *myui.Signal[bool]
	providerBusy               bool
	providerErr                string
	providerNotice             string
	modelsBusy                 bool
	modelsErr                  string
	modelsNotice               string
	providerDraftsSeeded       bool

	// Skills catalog state.
	skillsLoaded     bool
	skillsLoading    bool
	skills           []SkillItem
	skillsAgents     []protocol.Agent
	skillsFilter     string
	skillsSearch     *myui.Signal[string]
	skillsSelectedID string
	skillsCreating   bool
	skillsBusy       bool
	skillsErr        string
	skillsNotice     string
	skillsDisabled   map[string]bool

	// Data & About CLI shim state.
	cliState   CommandLineState
	cliChecked bool

	// Accordion & 2-level tree UI state (owned by Page, never allocated during render).
	profileAvatarOpen  *myui.Signal[bool]
	expandedProviderID *myui.Signal[string]
	expandedMemoryKind *myui.Signal[string]
	modelsAdvancedOpen *myui.Signal[bool]
	collapsedDomains   map[string]bool
	autosaveMsg        string

	// Stable signal pools keyed by field/flag name (owned by Page).
	strFields map[string]*myui.Signal[string]
	boolFlags map[string]*myui.Signal[bool]
}

type connectorPendingOverride struct {
	pending     int64
	atCollabSeq int64
}

type connectorOutboxUIState struct {
	loaded           bool
	loading          bool
	saving           bool
	cfg              protocol.ConnectorOutboxSettings
	pendingOverrides map[string]connectorPendingOverride
}

type setupUXState struct {
	settingsSearch         *myui.Signal[string]
	searchIdx              *myui.Signal[int]
	highlightSection       string
	highlightTitle         string
	providerLoaded         bool
	providerLoading        bool
	providerChatReady      bool
	providerSources        map[string]string // "settings" | "env" | ""
	updateNotesHighlighted bool
}

// Page owns all desktop Settings UI state, sub-panel caches, and async RPC tasks.
type Page struct {
	mu                 sync.RWMutex
	Tab                string // one of the 13 settings section IDs
	RemoteURLInput     *myui.Signal[string]
	RemoteTokenInput   *myui.Signal[string]
	remote             remoteAccess
	ProviderConfigs    []ProviderConfig
	SelectedProviderID string

	extraMu  sync.Mutex
	extra    *settingsExtraState
	outboxMu sync.Mutex
	outbox   *connectorOutboxUIState
	uxMu     sync.Mutex
	ux       *setupUXState
}

var settingsLogoOnce sync.Once

// New constructs a Settings page initialized with defaults and 13 provider templates.
func New() *Page {
	settingsLogoOnce.Do(func() {
		design.SetProviderLogoResolver(assets.ProviderIconPNG)
		design.SetEngineLogoResolver(assets.EngineLogoPNG)
	})
	provs := DefaultProviderConfigs()
	selID := ""
	if len(provs) > 0 {
		selID = provs[0].ID
	}
	return &Page{
		Tab:              "general",
		RemoteURLInput:   myui.NewSignal("http://127.0.0.1:4193"),
		RemoteTokenInput: myui.NewSignal(""),

		ProviderConfigs:    provs,
		SelectedProviderID: selID,
		extra: &settingsExtraState{
			providerKeyInput: myui.NewSignal(""),
			bots: map[protocol.ConnectorID]botInputs{
				protocol.ConnectorIDFeishu: newBotInputs(),
				protocol.ConnectorIDQq:     newBotInputs(),
			},
			connectorVerifyCode: myui.NewSignal(""),
			connectorChannelID:  myui.NewSignal("general"),

			busyConnector:      make(map[string]bool),
			mcpSelectedHost:    protocol.McpHostIdClaude,
			mcpRepoPath:        myui.NewSignal(""),
			mcpServers:         make(map[protocol.McpHostId][]protocol.McpServerEntry),
			mcpConfigPath:      make(map[protocol.McpHostId]string),
			mcpServerName:      myui.NewSignal(""),
			mcpServerTransport: protocol.McpServerTransportKindStdio,
			mcpServerCommand:   myui.NewSignal(""),
			mcpServerArgs:      myui.NewSignal(""),
			mcpServerURL:       myui.NewSignal(""),
			startupLanding:     "workbench",
			islandEnabled:      myui.NewSignal(true),
			islandTriggerMode:  "active",
			islandCompactStyle: "full",
			islandHidePaths:    myui.NewSignal(false),
			islandAgents:       defaultIslandAgents(),
			islandAgentPolicies: map[string]IslandAgentPolicy{
				"O-01": {Visibility: "normal", RingTone: "auto", ShowRuntimeBadge: true},
				"W-01": {Visibility: "normal", RingTone: "auto", ShowRuntimeBadge: true},
				"W-02": {Visibility: "normal", RingTone: "auto", ShowRuntimeBadge: true},
			},
			agentPolicyVisibility: map[string]string{
				"O-01": "standard",
				"W-01": "standard",
				"W-02": "standard",
			},
			agentPolicyBadge: map[string]*myui.Signal[bool]{
				"O-01": myui.NewSignal(true),
				"W-01": myui.NewSignal(true),
				"W-02": myui.NewSignal(true),
			},
			unsavedOpen:  myui.NewSignal(false),
			motionChoice: "system",

			terminalFontSize:           13,
			fontPickerOpen:             myui.NewSignal(false),
			fontQuery:                  myui.NewSignal(""),
			previewFont:                myui.NewSignal(""),
			profileDisplayName:         myui.NewSignal(""),
			profileTagline:             myui.NewSignal(""),
			profileAvatarPreset:        "user",
			profileSavedPreset:         "user",
			voicePersona:               myui.NewSignal(""),
			voiceGreeting:              myui.NewSignal(""),
			voiceActionModel:           myui.NewSignal(""),
			memorySaved:                make(map[protocol.MemorySourceKind]*protocol.MemorySource),
			ghTokenDraft:               myui.NewSignal(""),
			ghTokenRemoving:            myui.NewSignal(false),
			providerRevision:           1,
			providerBindings:           make(map[protocol.ProviderScene]protocol.ProviderBinding),
			providerWebSearchOn:        myui.NewSignal(false),
			providerSearchEngine:       protocol.WebSearchEngineAuto,
			providerSearchKeyDraft:     myui.NewSignal(""),
			providerSearchBaseURLDraft: myui.NewSignal(""),
			providerAddOpen:            myui.NewSignal(false),
			providerRemovingKeys:       make(map[string]bool),
			providerDirtySig:           myui.NewSignal(false),
			modelsDirtySig:             myui.NewSignal(false),
			skillsFilter:               string(SkillSourceInstalled),
			skillsSearch:               myui.NewSignal(""),
			skillsDisabled:             make(map[string]bool),
			profileAvatarOpen:          myui.NewSignal(false),
			expandedProviderID:         myui.NewSignal(""),
			expandedMemoryKind:         myui.NewSignal(""),
			modelsAdvancedOpen:         myui.NewSignal(false),
			collapsedDomains:           make(map[string]bool),
			strFields:                  initStrFields(provs),
			boolFlags:                  initBoolFlags(provs),
		},
		outbox: &connectorOutboxUIState{
			cfg: protocol.ConnectorOutboxSettings{
				AutoDropExcess: false,
				MaxPending:     50,
				MaxAgeHours:    24,
			},
			pendingOverrides: make(map[string]connectorPendingOverride),
		},
		ux: &setupUXState{
			settingsSearch:  myui.NewSignal(""),
			searchIdx:       myui.NewSignal(0),
			providerSources: make(map[string]string),
		},
	}
}

// Close shuts down background RPC tasks owned by the Settings page.
func (pg *Page) Close() {
	if pg == nil {
		return
	}
	pg.extraMu.Lock()
	tg := pg.extra.tasks
	pg.extra.tasks = nil
	pg.extraMu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

func (ex *settingsExtraState) ensureTasksLocked() *kitcore.TaskGroup {
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return ex.tasks
}

func (pg *Page) ensureTasks() *kitcore.TaskGroup {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return pg.extra.ensureTasksLocked()
}

func (pg *Page) isConnectorBusy(id string) bool {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return pg.extra.busyConnector[id]
}

func trackSignals(s *shell.Shell) {
	s.TrackSlices(protocol.SliceMaskOps)
	if s != nil && s.ConnSig != nil {
		_ = s.ConnSig.Get()
	}
}

func isZhLocale(s *shell.Shell) bool { return s == nil || s.Locale != protocol.LocaleEn }

func (pg *Page) cachedQRBitmap(text string) *myui.Bitmap {
	if text == "" {
		return nil
	}
	pg.extraMu.Lock()
	if pg.extra.qrCacheText == text && pg.extra.qrCacheBmp != nil {
		bmp := pg.extra.qrCacheBmp
		pg.extraMu.Unlock()
		return bmp
	}
	pg.extraMu.Unlock()

	bmp, err := design.EncodeQRBitmap(text, 2, 6)
	if err != nil {
		return nil
	}
	pg.extraMu.Lock()
	pg.extra.qrCacheText = text
	pg.extra.qrCacheBmp = bmp
	pg.extraMu.Unlock()
	return bmp
}

func providerAdapterForID(id string) protocol.ProviderConnectionAdapter {
	switch id {
	case "deepseek":
		return protocol.ProviderConnectionAdapterDeepSeek
	case "minimax":
		return protocol.ProviderConnectionAdapterMiniMax
	case "moonshot":
		return protocol.ProviderConnectionAdapterKimi
	case "openrouter":
		return protocol.ProviderConnectionAdapterOpenRouter
	case "qwen":
		return protocol.ProviderConnectionAdapterQwen
	case "zhipu":
		return protocol.ProviderConnectionAdapterZhipu
	case "volcengine":
		return protocol.ProviderConnectionAdapterDoubao
	case "openai":
		return protocol.ProviderConnectionAdapterOpenAi
	case "anthropic":
		return protocol.ProviderConnectionAdapterAnthropic
	case "gemini":
		return protocol.ProviderConnectionAdapterGemini
	case "xai":
		return protocol.ProviderConnectionAdapterGrok
	default:
		return protocol.ProviderConnectionAdapterCustomOpenAi
	}
}

var (
	providerIconMu    sync.Mutex
	providerIconCache = make(map[string]myui.ImageSource)
)

func providerBrandIcon(providerID string) myui.ImageSource {
	providerIconMu.Lock()
	if img, ok := providerIconCache[providerID]; ok {
		providerIconMu.Unlock()
		return img
	}
	providerIconMu.Unlock()

	raw, ok := assets.ProviderIconPNG(providerID)
	if !ok || len(raw) == 0 {
		return nil
	}
	img, err := myui.DecodeImage(raw)
	if err != nil {
		return nil
	}
	providerIconMu.Lock()
	providerIconCache[providerID] = img
	providerIconMu.Unlock()
	return img
}

// UpdateProviderConfig dispatches provider.update with API key/base URL for a provider connection.

func (pg *Page) setMcpNotice(s *shell.Shell, err error, okMsg string) {
	ex := pg.extra
	pg.extraMu.Lock()
	if err != nil {
		ex.mcpNotice = "操作失败: " + err.Error()
	} else {
		ex.mcpNotice = okMsg
	}
	pg.extraMu.Unlock()
	if s != nil {
		s.MarkDirty()
	}
}

func DefaultProviderConfigs() []ProviderConfig {
	// All 13 VibeValley providers spanning the 3 protocol families (anthropic / openai / gemini).
	return []ProviderConfig{
		{ID: "deepseek", Name: "DeepSeek", Family: "openai", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-reasoner"},
		{ID: "minimax", Name: "MiniMax", Family: "anthropic", BaseURL: "https://api.minimax.chat/anthropic", Model: "MiniMax-M1"},
		{ID: "moonshot", Name: "Kimi (Moonshot)", Family: "openai", BaseURL: "https://api.moonshot.cn/v1", Model: "kimi-k2"},
		{ID: "openrouter", Name: "OpenRouter", Family: "openai", BaseURL: "https://openrouter.ai/api/v1", Model: "anthropic/claude-sonnet-4-5"},
		{ID: "qwen", Name: "Qwen (阿里云百炼)", Family: "openai", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", Model: "qwen3-coder-plus"},
		{ID: "zhipu", Name: "Zhipu GLM", Family: "openai", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "glm-4.5"},
		{ID: "volcengine", Name: "Doubao (火山方舟)", Family: "openai", BaseURL: "https://ark.cn-beijing.volces.com/api/v3", Model: "doubao-seed-code"},
		{ID: "openai", Name: "OpenAI", Family: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-5"},
		{ID: "anthropic", Name: "Anthropic Claude", Family: "anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-sonnet-4-5"},
		{ID: "gemini", Name: "Google Gemini", Family: "gemini", BaseURL: "https://generativelanguage.googleapis.com", Model: "gemini-2.5-pro"},
		{ID: "xai", Name: "xAI Grok", Family: "openai", BaseURL: "https://api.x.ai/v1", Model: "grok-3"},
		{ID: "ollama", Name: "Ollama (本机)", Family: "openai", BaseURL: "http://127.0.0.1:11434/v1", Model: "qwen3:32b"},
		{ID: "custom", Name: "Custom OpenAI/Anthropic", Family: "openai", BaseURL: "http://127.0.0.1:8080/v1", Model: "custom-model"},
	}
}

func defaultIslandAgents() []IslandAgent {
	return []IslandAgent{
		{ID: "O-01", Name: "全能主助手", Code: "O-01", Role: "orchestrator"},
		{ID: "W-01", Name: "Claude Code", Code: "W-01", Role: "backend"},
		{ID: "W-02", Name: "Codex", Code: "W-02", Role: "fullstack"},
	}
}

func initStrFields(provs []ProviderConfig) map[string]*myui.Signal[string] {
	m := make(map[string]*myui.Signal[string], 64)
	for _, k := range protocol.AllMemorySourceKinds {
		m[MemorySourceKey(k, "url")] = myui.NewSignal("")
		m[MemorySourceKey(k, "user")] = myui.NewSignal("")
		m[MemorySourceKey(k, "key")] = myui.NewSignal("")
	}
	for _, s := range protocol.AllProviderScenes {
		m[string(s)+":bind"] = myui.NewSignal("")
		m[string(s)+":fallback"] = myui.NewSignal("")
	}
	for _, f := range []string{"skill:name", "skill:desc", "skill:body"} {
		m[f] = myui.NewSignal("")
	}
	for _, prov := range provs {
		m["prov:key:"+prov.ID] = myui.NewSignal("")
		m["prov:url:"+prov.ID] = myui.NewSignal(prov.BaseURL)
		m["prov:name:"+prov.ID] = myui.NewSignal(prov.Name)
	}
	return m
}

func initBoolFlags(provs []ProviderConfig) map[string]*myui.Signal[bool] {
	m := make(map[string]*myui.Signal[bool], 48)
	for _, k := range protocol.AllMemorySourceKinds {
		m[MemorySourceKey(k, "enabled")] = myui.NewSignal(false)
		m[MemorySourceKey(k, "read")] = myui.NewSignal(true)
		m[MemorySourceKey(k, "write")] = myui.NewSignal(true)
		m[MemorySourceKey(k, "everything")] = myui.NewSignal(false)
		m[MemorySourceKey(k, "open")] = myui.NewSignal(false)
		m[MemorySourceKey(k, "removeKey")] = myui.NewSignal(false)
	}
	for _, s := range protocol.AllProviderScenes {
		m[string(s)+":bind"] = myui.NewSignal(false)
		m[string(s)+":fallback"] = myui.NewSignal(false)
	}
	for _, prov := range provs {
		m["prov:en:"+prov.ID] = myui.NewSignal(prov.Configured)
	}
	return m
}

func (pg *Page) fieldSig(key string) *myui.Signal[string] {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	if pg.extra.strFields == nil {
		pg.extra.strFields = make(map[string]*myui.Signal[string])
	}
	sig, ok := pg.extra.strFields[key]
	if !ok {
		sig = myui.NewSignal("")
		pg.extra.strFields[key] = sig
	}
	return sig
}

func (pg *Page) flagSig(key string) *myui.Signal[bool] {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	if pg.extra.boolFlags == nil {
		pg.extra.boolFlags = make(map[string]*myui.Signal[bool])
	}
	sig, ok := pg.extra.boolFlags[key]
	if !ok {
		sig = myui.NewSignal(false)
		pg.extra.boolFlags[key] = sig
	}
	return sig
}

func flushWrites(writes []func()) {
	for _, fn := range writes {
		if fn != nil {
			fn()
		}
	}
}

func (pg *Page) ensureConnDraftSignalsLocked(c protocol.ProviderConnection) []func() {
	if pg.extra.strFields == nil {
		pg.extra.strFields = make(map[string]*myui.Signal[string])
	}
	if pg.extra.boolFlags == nil {
		pg.extra.boolFlags = make(map[string]*myui.Signal[bool])
	}
	if _, ok := pg.extra.strFields["prov:key:"+c.Id]; !ok {
		pg.extra.strFields["prov:key:"+c.Id] = myui.NewSignal("")
	}
	var writes []func()
	baseURL := ""
	if c.BaseUrl != nil {
		baseURL = *c.BaseUrl
	}
	if sig, ok := pg.extra.strFields["prov:url:"+c.Id]; !ok {
		pg.extra.strFields["prov:url:"+c.Id] = myui.NewSignal(baseURL)
	} else if !pg.extra.providerDirtySig.Peek() && sig.Peek() != baseURL {
		s, v := sig, baseURL
		writes = append(writes, func() { s.Set(v) })
	}
	if sig, ok := pg.extra.strFields["prov:name:"+c.Id]; !ok {
		pg.extra.strFields["prov:name:"+c.Id] = myui.NewSignal(c.Name)
	} else if !pg.extra.providerDirtySig.Peek() && sig.Peek() != c.Name {
		s, v := sig, c.Name
		writes = append(writes, func() { s.Set(v) })
	}
	if sig, ok := pg.extra.boolFlags["prov:en:"+c.Id]; !ok {
		pg.extra.boolFlags["prov:en:"+c.Id] = myui.NewSignal(c.Enabled)
	} else if !pg.extra.providerDirtySig.Peek() && sig.Peek() != c.Enabled {
		s, v := sig, c.Enabled
		writes = append(writes, func() { s.Set(v) })
	}
	return writes
}
