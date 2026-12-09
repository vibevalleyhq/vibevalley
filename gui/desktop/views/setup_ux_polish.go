package views

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

type setupUXState struct {
	settingsSearch         *myui.Signal[string]
	highlightSection       string
	highlightTitle         string
	providerLoaded         bool
	providerLoading        bool
	providerChatReady      bool
	providerSources        map[string]string // "settings" | "env" | ""
	updateNotesHighlighted bool
}

var (
	setupUXMu   sync.Mutex
	setupUXByWB = make(map[*Workbench]*setupUXState)
)

func getSetupUX(w *Workbench) *setupUXState {
	setupUXMu.Lock()
	defer setupUXMu.Unlock()
	if st, ok := setupUXByWB[w]; ok {
		return st
	}
	st := newSetupUXState()
	if w != nil {
		setupUXByWB[w] = st
	}
	return st
}

func newSetupUXState() *setupUXState {
	return &setupUXState{
		settingsSearch: myui.NewSignal(""), providerSources: make(map[string]string),
	}
}

func isZhLocale(s *shell.Shell) bool { return s == nil || s.Locale != protocol.LocaleEn }

func zhOr(zh bool, zhVal, enVal string) string {
	if zh {
		return zhVal
	}
	return enVal
}

// --- #005 Provider Config Source Badge & #082 No-Provider Onboarding ---

var providerEnvVars = map[string]string{
	"deepseek": "DEEPSEEK_API_KEY", "minimax": "MINIMAX_API_KEY", "moonshot": "MOONSHOT_API_KEY",
	"openrouter": "OPENROUTER_API_KEY", "qwen": "DASHSCOPE_API_KEY", "zhipu": "ZHIPU_API_KEY",
	"volcengine": "ARK_API_KEY", "openai": "OPENAI_API_KEY", "anthropic": "ANTHROPIC_API_KEY",
	"gemini": "GEMINI_API_KEY", "xai": "XAI_API_KEY",
}

func (w *Workbench) ensureProviderSourcesLoaded(s *shell.Shell) {
	if s == nil || s.Bridge == nil || !platform.IsAppRunning() {
		return
	}
	ux := getSetupUX(w)
	setupUXMu.Lock()
	if ux.providerLoaded || ux.providerLoading {
		setupUXMu.Unlock()
		return
	}
	ux.providerLoading = true
	setupUXMu.Unlock()

	w.RunRPCAsync(s, "provider-source-load", 5*time.Second, protocol.EndpointProviderGet.Op(), nil, func(reply bridge.CallReply, err error) {
		setupUXMu.Lock()
		ux.providerLoading, ux.providerLoaded = false, true
		if err == nil && len(reply.Payload) > 0 {
			var ps protocol.ProviderStatus
			if json.Unmarshal(reply.Payload, &ps) == nil {
				ux.providerChatReady = ps.Chat.Ready
				for _, conn := range ps.Connections {
					if conn.Key.Source == nil {
						continue
					}
					if *conn.Key.Source == protocol.KeySourceSettings {
						ux.providerSources[conn.Id] = "settings"
					} else if *conn.Key.Source == protocol.KeySourceConfig {
						ux.providerSources[conn.Id] = "env"
					}
				}
			}
		}
		setupUXMu.Unlock()
		s.Bump()
	})
}

func (w *Workbench) markProviderSourceSettings(providerID string) {
	ux := getSetupUX(w)
	setupUXMu.Lock()
	ux.providerSources[providerID] = "settings"
	ux.providerChatReady = true
	setupUXMu.Unlock()
}

// providerSourceBadge resolves the active config origin for a provider card (#005).
func (w *Workbench) providerSourceBadge(s *shell.Shell, prov ProviderConfig) (string, components.TagTone) {
	zh := isZhLocale(s)
	ux := getSetupUX(w)
	setupUXMu.Lock()
	src := ux.providerSources[prov.ID]
	setupUXMu.Unlock()
	if src == "" {
		if envKey := providerEnvVars[prov.ID]; envKey != "" && strings.TrimSpace(os.Getenv(envKey)) != "" {
			src = "env"
		} else if prov.Configured {
			src = "settings"
		}
	}
	switch src {
	case "settings":
		return zhOr(zh, "来自 settings.json", "From settings.json"), components.TagToneInfo
	case "env":
		return zhOr(zh, "来自环境变量", "From env var"), components.TagToneWait
	default:
		return zhOr(zh, "未配置", "Unconfigured"), components.TagToneNeutral
	}
}

// HasConfiguredAIProvider reports whether at least one AI provider key is configured (#082).
func (w *Workbench) HasConfiguredAIProvider(s *shell.Shell) bool {
	if w == nil {
		return false
	}
	ux := getSetupUX(w)
	setupUXMu.Lock()
	loaded, chatReady, hasSrc := ux.providerLoaded, ux.providerChatReady, len(ux.providerSources) > 0
	setupUXMu.Unlock()
	if loaded {
		return chatReady || hasSrc
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	for _, prov := range w.ProviderConfigs {
		if prov.Configured {
			return true
		}
		if envKey := providerEnvVars[prov.ID]; envKey != "" && strings.TrimSpace(os.Getenv(envKey)) != "" {
			return true
		}
	}
	return false
}

// RenderNoProviderOnboardingBanner renders a 1-step setup card when no AI provider is configured (#082).
func (w *Workbench) RenderNoProviderOnboardingBanner(s *shell.Shell, p components.Palette) {
	if w == nil || s == nil || w.HasConfiguredAIProvider(s) {
		return
	}
	zh := isZhLocale(s)
	myui.Column().Label("no-provider-onboarding-banner").
		Style(style.Width(style.Percent(100)), style.Padding(14, 16, 14, 16), style.Gap(10),
			style.Radius(components.DefaultRadii.LG), style.Background(p.WarnSoft), style.BorderWidth(1), style.BorderColor(p.Wheat)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("key", 14, p.WarnInk)
				myui.Text(zhOr(zh, "尚未配置 AI 模型供应商", "No AI Provider Configured Yet")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
			})
			myui.Text(zhOr(zh, "一步完成配置：填入 API Key，或启用本机已安装的 CLI 运行时（Claude Code / Codex 等）即可开始对话。", "Add an API key or enable a local CLI runtime (Claude Code / Codex) to start chatting immediately.")).
				Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
			myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
				components.ActionButtonWithIcon("key", zhOr(zh, "配置 API Key", "Configure API Key"), components.ButtonPrimary, p).Label("onboarding-go-providers").OnClick(func() {
					w.mu.Lock()
					w.SettingsTab = "providers"
					w.mu.Unlock()
					s.Navigate("/settings/providers")
				})
				components.ActionButtonWithIcon("terminal", zhOr(zh, "启用本地 CLI", "Enable Local CLI"), components.ButtonSecondary, p).Label("onboarding-go-runtimes").OnClick(func() { s.Navigate("/runtimes") })
			})
		})
}

// --- #048 Settings Fuzzy Search & Highlight ---

type settingsSearchEntry struct {
	ID, Tab, TitleZh, TitleEn, TabZh, TabEn, Keywords, Action string
}

var settingsSearchIndex = []settingsSearchEntry{
	{ID: "language", Tab: "general", TitleZh: "界面语言", TitleEn: "Interface Language", TabZh: "通用", TabEn: "General", Keywords: "language locale zh en 语言 中文 english"},
	{ID: "startup", Tab: "general", TitleZh: "启动默认页面", TitleEn: "Open on Launch", TabZh: "通用", TabEn: "General", Keywords: "startup launch workbench farm 启动 农场 工作台"},
	{ID: "island", Tab: "general", TitleZh: "刘海灵动岛与队友策略", TitleEn: "Dynamic Island & Policies", TabZh: "通用", TabEn: "General", Keywords: "island notch 灵动岛 刘海 队友展示"},
	{ID: "theme", Tab: "appearance", TitleZh: "外观与深浅色主题", TitleEn: "Theme & Appearance", TabZh: "外观", TabEn: "Appearance", Keywords: "theme dark light system appearance 主题 外观 深色 浅色"},
	{ID: "providers", Tab: "providers", TitleZh: "模型供应商与 API Key", TitleEn: "Model Providers & API Keys", TabZh: "模型供应商", TabEn: "Providers", Keywords: "provider api key deepseek openai anthropic claude gemini kimi qwen 供应商 模型 密钥"},
	{ID: "mcp", Tab: "mcp", TitleZh: "MCP 宿主与第三方服务器", TitleEn: "MCP Hosts & Custom Servers", TabZh: "MCP", TabEn: "MCP", Keywords: "mcp server stdio http claude codex cursor antigravity 服务器 宿主"},
	{ID: "github", Tab: "github", TitleZh: "GitHub CLI 与 PR 同步", TitleEn: "GitHub CLI & PR Sync", TabZh: "GitHub", TabEn: "GitHub", Keywords: "github gh pr token 仓库 同步"},
	{ID: "weixin", Tab: "connectors", TitleZh: "微信扫码连接器", TitleEn: "WeChat QR Connector", TabZh: "聊天渠道", TabEn: "Connectors", Keywords: "wechat weixin qr 微信 扫码 连接器 渠道"},
	{ID: "feishu-qq", Tab: "connectors", TitleZh: "飞书 / QQ 外部连接器", TitleEn: "Feishu & QQ Connectors", TabZh: "聊天渠道", TabEn: "Connectors", Keywords: "feishu qq bot appid secret 飞书 连接器 机器人"},
	{ID: "outbox", Tab: "connectors", TitleZh: "未投递渠道消息清理", TitleEn: "Undelivered Queue Cleanup", TabZh: "聊天渠道", TabEn: "Connectors", Keywords: "outbox pending clear drop cleanup 未投递 清理 待发 队列 积压"},
	{ID: "remote", Tab: "remote", TitleZh: "远程访问与 Tailscale 配对", TitleEn: "Remote Access & Tailscale", TabZh: "远程访问", TabEn: "Remote", Keywords: "remote lan tailscale pair token device 远程 配对 局域网 设备"},
	{ID: "updates", Tab: "updates", TitleZh: "软件更新与发布通道", TitleEn: "Updates & Release Channel", TabZh: "数据与关于", TabEn: "Updates", Keywords: "update alpha stable feed changelog version 更新 版本 通道 变更 日志"},
	{ID: "shortcuts", Tab: "general", TitleZh: "全局与页面快捷键", TitleEn: "Keyboard Shortcuts", TabZh: "快捷键", TabEn: "Shortcuts", Keywords: "shortcut keybind hotkey 快捷键 按键 键位", Action: "shortcuts"},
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

func (w *Workbench) activateSettingsSearchEntry(s *shell.Shell, entry settingsSearchEntry) {
	ux := getSetupUX(w)
	setupUXMu.Lock()
	ux.highlightSection, ux.highlightTitle = entry.ID, zhOr(isZhLocale(s), entry.TitleZh, entry.TitleEn)
	setupUXMu.Unlock()
	if entry.Action == "shortcuts" {
		if s != nil {
			s.OpenShortcutsModal()
		}
		return
	}
	w.mu.Lock()
	w.SettingsTab = entry.Tab
	w.mu.Unlock()
	if s != nil {
		s.SubRoute = "/" + entry.Tab
		s.Bump()
	}
}

func (w *Workbench) renderSettingsSearchBox(s *shell.Shell, p components.Palette) {
	ux := getSetupUX(w)
	myui.Row().
		Style(style.Width(style.Percent(100)), style.Height(28), style.PaddingX(8), style.Gap(6),
			style.Align(style.Center), style.Radius(components.DefaultRadii.MD),
			style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() {
			components.Icon("search", 13.5, p.Faint)
			inp := myui.TextInput(ux.settingsSearch)
			inp.Label("settings-search-input")
			inp.Placeholder(locales.SettingsSearchSettings())
			inp.Style(style.Grow(1), style.MinWidth(0), style.Height(24), style.Font(components.DefaultTypography.Sans),
				style.FontSize(12), style.TextColor(p.Ink), style.Background(style.Transparent), style.BorderWidth(0))
			inp.OnSubmit(func() {
				if matches := matchSettingsSearch(ux.settingsSearch.Peek()); len(matches) > 0 {
					w.activateSettingsSearchEntry(s, matches[0])
				}
			})
			myui.Show(func() bool { return strings.TrimSpace(ux.settingsSearch.Get()) != "" }, func() {
				myui.ButtonBase().Label("settings-search-clear").Style(style.Cursor(style.CursorPointer), style.NoShrink(true)).
					OnClick(func() {
						ux.settingsSearch.Set("")
						setupUXMu.Lock()
						ux.highlightSection, ux.highlightTitle = "", ""
						setupUXMu.Unlock()
						s.Bump()
					}).Children(func() { components.Icon("close", 11, p.Faint) })
			})
		})
}

func (w *Workbench) renderSettingsSearchResults(s *shell.Shell, p components.Palette, rawQuery string) bool {
	q := strings.TrimSpace(rawQuery)
	if q == "" {
		return false
	}
	matches, zh := matchSettingsSearch(q), isZhLocale(s)
	myui.Column().Label("settings-search-results").Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		if len(matches) == 0 {
			myui.Text(zhOr(zh, "未找到匹配设置项", "No matching settings")).
				Style(style.Padding(10), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
			return
		}
		for _, m := range matches {
			entry := m
			myui.ButtonBase().Label("settings-search-result-"+entry.ID).
				Style(style.Direction(style.Vertical), style.Width(style.Percent(100)), style.Padding(7, 10, 7, 10),
					style.Gap(2), style.Radius(components.DefaultRadii.MD), style.Background(p.Page),
					style.BorderWidth(1), style.BorderColor(p.Line), style.Hover(style.Background(p.Hover)),
					style.Cursor(style.CursorPointer)).
				OnClick(func() { w.activateSettingsSearchEntry(s, entry) }).
				Children(func() {
					myui.Text(zhOr(zh, entry.TitleZh, entry.TitleEn)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
					myui.Text(zhOr(zh, entry.TabZh, entry.TabEn)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Muted), style.SingleLine(true))
				})
		}
	})
	return true
}

func (w *Workbench) renderSettingsHighlightBanner(s *shell.Shell, p components.Palette, activeTab string) {
	ux := getSetupUX(w)
	setupUXMu.Lock()
	sec, title := ux.highlightSection, ux.highlightTitle
	setupUXMu.Unlock()
	if sec == "" {
		return
	}
	if !slices.ContainsFunc(settingsSearchIndex, func(item settingsSearchEntry) bool { return item.ID == sec && item.Tab == activeTab }) {
		return
	}
	msg := fmt.Sprintf(zhOr(isZhLocale(s), "已定位到设置项：%s", "Located setting: %s"), title)
	myui.Row().Label("settings-search-highlight-"+sec).
		Style(style.Width(style.Percent(100)), style.Padding(8, 12, 8, 12), style.Gap(8),
			style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(components.DefaultRadii.MD),
			style.Background(p.Selected), style.BorderWidth(1), style.BorderColor(p.Accent)).
		Children(func() {
			myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
				components.Icon("search", 13, p.Accent)
				myui.Text(msg).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
			})
			components.IconButton("close", locales.CommonCancel(), false, p).OnClick(func() {
				setupUXMu.Lock()
				ux.highlightSection, ux.highlightTitle = "", ""
				setupUXMu.Unlock()
				s.Bump()
			})
		})
}

// --- #069 MCP Server Undo-Over-Confirmation ---

func (w *Workbench) snapshotHostMcpServer(host protocol.McpHostId, name string) (protocol.McpServerEntry, bool) {
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	defer settingsExtraMu.Unlock()
	for _, srv := range ex.mcpServers[host] {
		if srv.Name == name {
			cp := srv
			cp.Args = slices.Clone(srv.Args)
			cp.Env = maps.Clone(srv.Env)
			cp.Headers = maps.Clone(srv.Headers)
			return cp, true
		}
	}
	return protocol.McpServerEntry{}, false
}

func (w *Workbench) notifyMcpServerRemovedUndo(s *shell.Shell, host protocol.McpHostId, removed protocol.McpServerEntry) {
	if s == nil || removed.Name == "" {
		return
	}
	zh := isZhLocale(s)
	s.NotifyUndo(
		fmt.Sprintf(zhOr(zh, "已移除 MCP 服务器 %s", "Removed MCP server %s"), removed.Name),
		zhOr(zh, "点击撤销可立即恢复该条 Server 的命令与参数配置。", "Click Undo to restore command and arguments immediately."),
		zhOr(zh, "撤销", "Undo"),
		8*time.Second,
		func() { _ = w.restoreHostMcpServer(s, host, removed) },
	)
}

func (w *Workbench) restoreHostMcpServer(s *shell.Shell, host protocol.McpHostId, entry protocol.McpServerEntry) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	in := protocol.McpServerSaveInput{
		Host: host, Name: entry.Name, Transport: entry.Transport, Command: entry.Command,
		Args: slices.Clone(entry.Args), Env: maps.Clone(entry.Env), Url: entry.Url,
		Headers: maps.Clone(entry.Headers), Enabled: entry.Enabled,
	}
	if in.Transport == "" {
		in.Transport = protocol.McpServerTransportKindStdio
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerSave.Op(), in)
	if err == nil {
		ex := getSettingsExtra(w)
		settingsExtraMu.Lock()
		var res protocol.McpServerListResult
		if len(raw.Payload) > 0 && json.Unmarshal(raw.Payload, &res) == nil && len(res.Servers) > 0 {
			ex.mcpServers[host] = res.Servers
		} else {
			ex.mcpServers[host] = append(ex.mcpServers[host], entry)
		}
		settingsExtraMu.Unlock()
	}
	w.setSettingsNotice(s, err, zhOr(isZhLocale(s), "已恢复 MCP 服务器 ", "Restored MCP server ")+entry.Name)
	return err
}
