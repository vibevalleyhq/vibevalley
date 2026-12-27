package settings

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/locales"
)

// --- #048 Settings Fuzzy Search & Highlight ---

type settingsSearchEntry struct {
	ID, Tab, Keywords, Action string
	title                     func(locales.Messages) string
	tabText                   func(locales.Messages) string
}

var settingsSearchIndex = []settingsSearchEntry{
	{ID: "profile", Tab: "general", Keywords: "profile name tagline avatar portrait monogram 个人 资料 头像 名字 签名", title: func(m locales.Messages) string { return m.SettingsSearchProfileAvatar() }, tabText: func(m locales.Messages) string { return m.SettingsSearchPreferencesGeneral() }},
	{ID: "language", Tab: "general", Keywords: "language locale zh en 语言 中文 english", title: func(m locales.Messages) string { return m.SettingsLanguage() }, tabText: func(m locales.Messages) string { return m.SettingsSearchPreferencesGeneral() }},
	{ID: "startup", Tab: "general", Keywords: "startup launch workbench farm 启动 农场 工作台", title: func(m locales.Messages) string { return m.SettingsSearchDefaultView() }, tabText: func(m locales.Messages) string { return m.SettingsSearchPreferencesGeneral() }},
	{ID: "theme", Tab: "appearance", Keywords: "theme dark light system appearance motion scale font mono terminal 主题 外观 深色 浅色 动效 缩放 字体 终端", title: func(m locales.Messages) string { return m.SettingsSearchAppearanceFonts() }, tabText: func(m locales.Messages) string { return m.SettingsSearchPreferencesAppearance() }},
	{ID: "providers", Tab: "providers", Keywords: "provider api key deepseek openai anthropic claude gemini kimi qwen moss 供应商 服务商 模型 密钥", title: func(m locales.Messages) string { return m.SettingsSearchProvidersKeys() }, tabText: func(m locales.Messages) string { return m.SettingsSearchModelsProviders() }},
	{ID: "models", Tab: "models", Keywords: "models scene binding fallback orchestrator polish vision image web search tavily exa brave 场景 模型 路由 回退 联网 搜索", title: func(m locales.Messages) string { return m.SettingsSearchModelRouting() }, tabText: func(m locales.Messages) string { return m.SettingsSearchModelsRouting() }},
	{ID: "voice", Tab: "voice", Keywords: "voice call moss persona greeting speech transcription tts asr 语音 通话 人设 问候 朗读 转写", title: func(m locales.Messages) string { return m.SettingsSearchRealtimeVoice() }, tabText: func(m locales.Messages) string { return m.SettingsSearchModelsVoice() }},
	{ID: "island", Tab: "island", Keywords: "island notch 灵动岛 刘海 脱敏 录屏", title: func(m locales.Messages) string { return m.SettingsNavNotchStyle() }, tabText: func(m locales.Messages) string { return m.SettingsSearchDynamicIslandNotch() }},
	{ID: "island-agents", Tab: "island-agents", Keywords: "island agent pin mute 队友 置顶 静音 策略", title: func(m locales.Messages) string { return m.SettingsNavTeammates() }, tabText: func(m locales.Messages) string { return m.SettingsSearchDynamicIslandTeammates() }},
	{ID: "mcp", Tab: "mcp", Keywords: "mcp server stdio http claude codex cursor antigravity 服务器 宿主", title: func(m locales.Messages) string { return m.SettingsSearchMcpServers() }, tabText: func(m locales.Messages) string { return m.SettingsSearchIntegrationsMCP() }},
	{ID: "github", Tab: "github", Keywords: "github gh pr token pat 仓库 同步 令牌", title: func(m locales.Messages) string { return "GitHub" }, tabText: func(m locales.Messages) string { return m.SettingsSearchIntegrationsGitHub() }},
	{ID: "memory", Tab: "memory", Keywords: "memory nowledge everos mcp recall knowledge 记忆 知识库 长期记忆", title: func(m locales.Messages) string { return m.SettingsSearchLongTermMemory() }, tabText: func(m locales.Messages) string { return m.SettingsSearchIntegrationsMemory() }},
	{ID: "skills", Tab: "skills", Keywords: "skills catalog custom builtin installed markdown 技能 目录 自定义 内置", title: func(m locales.Messages) string { return m.SettingsSearchSkillsCatalog() }, tabText: func(m locales.Messages) string { return m.SettingsSearchIntegrationsSkills() }},
	{ID: "remote", Tab: "remote", Keywords: "remote lan tailscale pair token device 远程 配对 局域网 设备", title: func(m locales.Messages) string { return m.SettingsSearchRemotePairing() }, tabText: func(m locales.Messages) string { return m.SettingsSearchIntegrationsRemote() }},
	{ID: "weixin", Tab: "connectors", Keywords: "wechat weixin qr 微信 扫码 连接器 渠道", title: func(m locales.Messages) string { return m.SettingsSearchWechatConnector() }, tabText: func(m locales.Messages) string { return m.SettingsSearchIntegrationsChannels() }},
	{ID: "feishu-qq", Tab: "connectors", Keywords: "feishu qq bot appid secret 飞书 连接器 机器人", title: func(m locales.Messages) string { return m.SettingsSearchFeishuQQ() }, tabText: func(m locales.Messages) string { return m.SettingsSearchIntegrationsChannels() }},
	{ID: "outbox", Tab: "connectors", Keywords: "outbox pending clear drop cleanup 未投递 清理 待发 队列 积压", title: func(m locales.Messages) string { return m.SettingsSearchOutboxCleanup() }, tabText: func(m locales.Messages) string { return m.SettingsSearchIntegrationsChannels() }},
	{ID: "updates", Tab: "updates", Keywords: "update alpha stable feed changelog version cli 更新 版本 通道 变更 日志 命令行", title: func(m locales.Messages) string { return m.SettingsSearchUpdatesCLI() }, tabText: func(m locales.Messages) string { return m.SettingsSearchSystemUpdates() }},
	{ID: "storage", Tab: "storage", Keywords: "storage home path sqlite movies 存储 目录 数据 视频", title: func(m locales.Messages) string { return m.SettingsSearchLocalStorage() }, tabText: func(m locales.Messages) string { return m.SettingsSearchSystemStorage() }},
	{ID: "shortcuts", Tab: "general", Keywords: "shortcut keybind hotkey 快捷键 按键 键位", title: func(m locales.Messages) string { return m.SettingsShortcuts() }, tabText: func(m locales.Messages) string { return m.SettingsShortcuts() }, Action: "shortcuts"},
}

func searchHaystack(e settingsSearchEntry) string {
	parts := []string{e.Keywords, e.title(locales.In("en")), e.title(locales.In("zh-Hans")), e.tabText(locales.In("en")), e.tabText(locales.In("zh-Hans"))}
	return strings.Join(parts, " ")
}

func matchSettingsSearch(query string) []settingsSearchEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	tokens := strings.Fields(q)
	var out []settingsSearchEntry
	for _, item := range settingsSearchIndex {
		hay := strings.ToLower(searchHaystack(item))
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

func (pg *Page) activateSettingsSearchEntry(s *state.App, entry settingsSearchEntry) {
	ux := pg.ux
	ux.highlightSection, ux.highlightTitle = entry.ID, entry.title(locales.In(i18n.Locale()))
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

func (pg *Page) moveSearchSelection(_ *state.App, delta int) bool {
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

func (pg *Page) activateSelectedSearch(s *state.App) bool {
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

func (pg *Page) renderSettingsSearchBox(s *state.App, p design.Palette) {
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
						ux.highlightSection, ux.highlightTitle = "", ""
						pg.bump(s)
					}).Children(func() { design.Icon("close", 11, p.Faint) })
			})
		})
}

func (pg *Page) renderSettingsSearchResults(s *state.App, p design.Palette, rawQuery string) bool {
	q := strings.TrimSpace(rawQuery)
	if q == "" {
		return false
	}
	matches := matchSettingsSearch(q)
	selIdx := pg.ux.searchIdx.Get()
	if selIdx < 0 || selIdx >= len(matches) {
		selIdx = 0
	}
	myui.Column().Label("settings-search-results").Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		if len(matches) == 0 {
			design.Text(locales.SettingsNoMatchingSettings(), design.RoleMuted, p, style.Padding(10))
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
					design.Text(entry.title(locales.In(i18n.Locale())), design.RoleBody, p, style.SingleLine(true))
					design.Text(entry.tabText(locales.In(i18n.Locale())), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
				})
		}
	})
	return true
}

func (pg *Page) renderSettingsHighlightBanner(s *state.App, p design.Palette, activeTab string) {
	ux := pg.ux
	sec, title := ux.highlightSection, ux.highlightTitle
	if sec == "" {
		return
	}
	if !slices.ContainsFunc(settingsSearchIndex, func(item settingsSearchEntry) bool { return item.ID == sec && item.Tab == activeTab }) {
		return
	}
	msg := fmt.Sprintf(locales.SettingsLocatedSettingS(), title)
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
				ux.highlightSection, ux.highlightTitle = "", ""
				pg.bump(s)
			})
		})
}
