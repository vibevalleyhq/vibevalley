package settings

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/locales"
)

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
						s.Bump()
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
				s.Bump()
			})
		})
}
