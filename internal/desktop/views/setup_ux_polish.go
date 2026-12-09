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
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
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
	envExpandedByRuntime   map[string]bool
	envRevealByRuntime     map[string]bool
	installingAgentIDs     map[string]bool
	installingTemplates    map[string]bool
	highlightedAgentID     string
}

var (
	setupUXMu   sync.Mutex
	setupUXByWB = make(map[*Workbench]*setupUXState)
	agentsUXByS = make(map[*agentsViewState]*setupUXState)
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

func getAgentsUX(st *agentsViewState) *setupUXState {
	setupUXMu.Lock()
	defer setupUXMu.Unlock()
	if ux, ok := agentsUXByS[st]; ok {
		return ux
	}
	ux := newSetupUXState()
	if st != nil {
		agentsUXByS[st] = ux
	}
	return ux
}

func newSetupUXState() *setupUXState {
	return &setupUXState{
		settingsSearch: myui.NewSignal(""), providerSources: make(map[string]string),
		envExpandedByRuntime: make(map[string]bool), envRevealByRuntime: make(map[string]bool),
		installingAgentIDs: make(map[string]bool), installingTemplates: make(map[string]bool),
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

// --- #021 Runtime Env Var Masking / Collapsible Editor & #068 Undo Toast ---

func renderRuntimeEnvSection(w *Workbench, s *shell.Shell, p components.Palette, st *runtimesViewState, rt protocol.RuntimeInfo) {
	ux := getSetupUX(w)
	setupUXMu.Lock()
	expanded, reveal := ux.envExpandedByRuntime[rt.Id], ux.envRevealByRuntime[rt.Id]
	setupUXMu.Unlock()
	zh, hasEnv := isZhLocale(s), len(rt.Settings.Env) > 0
	showEditor := expanded || !hasEnv

	keys := make([]string, 0, len(rt.Settings.Env))
	for k := range rt.Settings.Env {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	myui.Column().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 14, 16), style.Gap(10)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(10)).Children(func() {
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Text(locales.RuntimesEnvironmentVariables()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
				myui.Text(locales.RuntimesAppliedToEverySession()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
			})
			if hasEnv {
				myui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					if showEditor {
						revIcon, revLbl := "show", zhOr(zh, "显示明文", "Reveal Values")
						if reveal {
							revIcon, revLbl = "hide", zhOr(zh, "隐藏明文", "Mask Values")
						}
						components.ActionButtonWithIcon(revIcon, revLbl, components.ButtonGhost, p).Label("runtime-env-reveal-"+rt.Id).Style(style.Height(26), style.PaddingX(8)).OnClick(func() {
							setupUXMu.Lock()
							ux.envRevealByRuntime[rt.Id] = !ux.envRevealByRuntime[rt.Id]
							setupUXMu.Unlock()
							s.Bump()
						})
						components.ActionButtonWithIcon("collapse", zhOr(zh, "收起", "Collapse"), components.ButtonSecondary, p).Label("runtime-env-collapse-"+rt.Id).Style(style.Height(26), style.PaddingX(8)).OnClick(func() {
							setupUXMu.Lock()
							ux.envExpandedByRuntime[rt.Id], ux.envRevealByRuntime[rt.Id] = false, false
							setupUXMu.Unlock()
							s.Bump()
						})
					} else {
						components.ActionButtonWithIcon("expand", zhOr(zh, "展开并管理环境变量", "Expand & Manage Env Vars"), components.ButtonSecondary, p).Label("runtime-env-expand-"+rt.Id).Style(style.Height(26), style.PaddingX(10)).OnClick(func() {
							setupUXMu.Lock()
							ux.envExpandedByRuntime[rt.Id] = true
							setupUXMu.Unlock()
							s.Bump()
						})
					}
				})
			}
		})

		if hasEnv {
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				for _, k := range keys {
					envKey, envVal := k, rt.Settings.Env[k]
					displayVal := maskEnvValue(envVal)
					if showEditor && reveal {
						displayVal = envVal
					}
					myui.Row().Label("runtime-env-chip-"+envKey).
						Style(style.Height(24), style.PaddingX(8), style.Gap(6), style.Align(style.Center),
							style.Radius(components.DefaultRadii.SM), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
						Children(func() {
							myui.Text(envKey+"="+displayVal).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Ink), style.SingleLine(true))
							if showEditor {
								myui.ButtonBase().Label("Remove Env " + envKey).Style(style.Cursor(style.CursorPointer)).OnClick(func() {
									next := rt.Settings
									nextEnv := maps.Clone(rt.Settings.Env)
									delete(nextEnv, envKey)
									next.Env = nextEnv
									saveRuntimeSettings(s, st, rt.Id, next)
									if s != nil {
										s.NotifyUndo(
											fmt.Sprintf(zhOr(zh, "已移除 %s", "Removed %s"), envKey),
											zhOr(zh, "6 秒内可一键撤销放回该环境变量。", "Click Undo within 6s to put it back."),
											zhOr(zh, "撤销", "Undo"), 6*time.Second,
											func() { restoreRuntimeEnvVar(s, st, rt.Id, envKey, envVal) },
										)
										s.Bump()
									}
								}).Children(func() { components.Icon("close", 10, p.Faint) })
							}
						})
				}
			})
		}

		if showEditor {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				kInp := components.TextField(st.envKeyInput, locales.RuntimesName(), p)
				kInp.Style(style.Width(168), style.Height(30), style.Font(components.DefaultTypography.Mono), style.FontSize(12))
				vInp := components.TextField(st.envValInput, locales.RuntimesValue(), p)
				vInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30), style.Font(components.DefaultTypography.Mono), style.FontSize(12))
				myui.ButtonBase().Label("Add Env Var").
					Style(style.Height(30), style.PaddingX(12), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
					OnClick(func() {
						k := strings.TrimSpace(st.envKeyInput.Get())
						if k == "" {
							return
						}
						next := rt.Settings
						nextEnv := map[string]string{}
						maps.Copy(nextEnv, rt.Settings.Env)
						nextEnv[k] = strings.TrimSpace(st.envValInput.Get())
						next.Env = nextEnv
						saveRuntimeSettings(s, st, rt.Id, next)
						setupUXMu.Lock()
						ux.envExpandedByRuntime[rt.Id] = true
						setupUXMu.Unlock()
						st.envKeyInput.Set("")
						st.envValInput.Set("")
						s.Bump()
					}).Children(func() {
					myui.Text(locales.RuntimesAdd()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(p.Ink), style.SingleLine(true))
				})
			})
		}
	})
}

// --- #011 Natural-Language Teammate Capability Labels ---

type agentCapTag struct {
	Label string
	Tone  components.TagTone
}

var toolsetCapLabels = map[protocol.Toolset][2]string{
	protocol.ToolsetIssue:  {"管理工单", "Manages issues"},
	protocol.ToolsetNote:   {"读写笔记", "Edits notes"},
	protocol.ToolsetMedia:  {"多媒体创作", "Media creation"},
	protocol.ToolsetCron:   {"定时巡检", "Scheduled runs"},
	protocol.ToolsetMemory: {"长期记忆", "Long-term memory"},
}

func agentCapabilityLabels(zh bool, ag protocol.Agent) []agentCapTag {
	var out []agentCapTag
	add := func(zhLbl, enLbl string, tone components.TagTone) {
		lbl := zhOr(zh, zhLbl, enLbl)
		for _, existing := range out {
			if existing.Label == lbl {
				return
			}
		}
		out = append(out, agentCapTag{Label: lbl, Tone: tone})
	}
	hay := strings.ToLower(ag.Name + " " + ag.Duty + " " + strings.Join(ag.Tags, " "))
	readOnly := strings.Contains(hay, "read-only") || strings.Contains(hay, "readonly") ||
		strings.Contains(hay, "只读") || strings.Contains(hay, "审查") || strings.Contains(hay, "review")
	for _, d := range ag.DisallowedTools {
		dl := strings.ToLower(d)
		if strings.Contains(dl, "write") || strings.Contains(dl, "edit") || strings.Contains(dl, "bash") || strings.Contains(dl, "shell") {
			readOnly = true
			break
		}
	}
	if ag.Role == protocol.AgentRoleOrchestrator {
		add("任务规划与派发", "Plans & delegates", components.TagToneWait)
	} else if readOnly {
		add("仅只读审查", "Read-only review", components.TagToneInfo)
	} else {
		add("可改代码", "Can edit code", components.TagToneOk)
	}
	if strings.Contains(hay, "web") || strings.Contains(hay, "research") || strings.Contains(hay, "scout") ||
		strings.Contains(hay, "search") || strings.Contains(hay, "调研") || strings.Contains(hay, "联网") || strings.Contains(hay, "检索") {
		add("可联网检索", "Web research", components.TagToneInfo)
	}
	for _, ts := range ag.Toolsets {
		if pair, ok := toolsetCapLabels[ts]; ok {
			add(pair[0], pair[1], components.TagToneNeutral)
		}
		if len(out) >= 3 {
			break
		}
	}
	if len(out) > 3 {
		return out[:3]
	}
	return out
}

func renderAgentCapabilityPills(s *shell.Shell, p components.Palette, ag protocol.Agent) {
	caps := agentCapabilityLabels(isZhLocale(s), ag)
	if len(caps) == 0 {
		return
	}
	myui.Row().Label("agent-caps-"+ag.Id).Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
		for _, c := range caps {
			components.Tag(c.Label, c.Tone, p)
		}
	})
}

// --- #058 Optimistic Template Adoption & #067 Delete Agent 8s Undo ---

func agentRowUXState(st *agentsViewState, agentID string) (installing, highlighted bool) {
	ux := getAgentsUX(st)
	setupUXMu.Lock()
	installing, highlighted = ux.installingAgentIDs[agentID], ux.highlightedAgentID == agentID
	setupUXMu.Unlock()
	return installing, highlighted
}

func renderAgentStatusTag(s *shell.Shell, p components.Palette, st *agentsViewState, agentID string) {
	installing, highlighted := agentRowUXState(st, agentID)
	zh := isZhLocale(s)
	if installing {
		components.TagWithIcon("wait", zhOr(zh, "安装中…", "Installing..."), components.TagToneWait, p).Label("agent-installing-" + agentID)
		return
	}
	if highlighted {
		components.Tag(zhOr(zh, "刚添加", "Ready"), components.TagToneOk, p).Label("agent-highlighted-" + agentID)
	}
}

func adoptAgentTemplateOptimistic(s *shell.Shell, st *agentsViewState, tpl protocol.AgentTemplate, runtimeID string) {
	agentsStateMu.Lock()
	n := len(st.agents) + 1
	code := fmt.Sprintf("W-%02d", n)
	if tpl.Role == protocol.AgentRoleOrchestrator {
		code = fmt.Sprintf("O-%02d", n)
	}
	tempID := fmt.Sprintf("installing-%s-%d", tpl.Id, n)
	placeholder := protocol.Agent{
		Id: tempID, Code: code, Name: tpl.Name, Role: tpl.Role, Mode: protocol.AgentExecutionModeManaged,
		Duty: tpl.Duty, Enabled: true, Runtime: runtimeID, Tags: slices.Clone(tpl.Tags), Look: tpl.Look,
	}
	st.agents = append(st.agents, placeholder)
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := st.tasks
	agentsStateMu.Unlock()

	ux := getAgentsUX(st)
	setupUXMu.Lock()
	ux.installingAgentIDs[tempID], ux.installingTemplates[tpl.Id], ux.highlightedAgentID = true, true, tempID
	setupUXMu.Unlock()

	req := protocol.AgentTemplateInstallInput{Id: tpl.Id}
	if tpl.Role != protocol.AgentRoleOrchestrator && runtimeID != "" {
		rtCopy := runtimeID
		req.Runtime = &rtCopy
	}
	complete := func() {
		final := placeholder
		final.Id = fmt.Sprintf("%s-%d", tpl.Id, n)
		if s != nil && s.Bridge != nil {
			if reply, err := s.Bridge.Call(context.Background(), "agent.template.install", req); err == nil && len(reply.Payload) > 0 {
				var got protocol.Agent
				if json.Unmarshal(reply.Payload, &got) == nil && got.Id != "" {
					final = got
				}
			}
		}
		agentsStateMu.Lock()
		replaced := false
		for i := range st.agents {
			if st.agents[i].Id == tempID {
				st.agents[i], replaced = final, true
				break
			}
		}
		if !replaced {
			st.agents = append(st.agents, final)
		}
		st.adoptedCount++
		agentsStateMu.Unlock()
		setupUXMu.Lock()
		delete(ux.installingAgentIDs, tempID)
		delete(ux.installingTemplates, tpl.Id)
		ux.highlightedAgentID = final.Id
		setupUXMu.Unlock()
	}
	if !platform.IsAppRunning() {
		complete()
		return
	}
	if s != nil {
		s.Bump()
	}
	tg.Go("agent-template-adopt-"+tpl.Id, func(_ context.Context) {
		complete()
		if s != nil {
			s.WakeFromBackground()
		}
	})
}

func notifyAgentDeletedUndo(s *shell.Shell, st *agentsViewState, agentName string, cachedJSON []byte) {
	if s == nil || len(cachedJSON) == 0 {
		return
	}
	zh, payload := isZhLocale(s), append([]byte(nil), cachedJSON...)
	s.NotifyUndo(
		fmt.Sprintf(zhOr(zh, "已移除队友 %s", "Removed teammate %s"), agentName),
		zhOr(zh, "8 秒内点击撤销可一键按原 JSON 配置重建。", "Click Undo within 8s to rebuild this teammate from cached JSON."),
		zhOr(zh, "撤销", "Undo"), 8*time.Second,
		func() { restoreDeletedAgentFromJSON(s, st, payload) },
	)
}

func restoreDeletedAgentFromJSON(s *shell.Shell, st *agentsViewState, cachedJSON []byte) {
	var ag protocol.Agent
	if err := json.Unmarshal(cachedJSON, &ag); err != nil || ag.Id == "" {
		return
	}
	if s != nil && s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), protocol.EndpointAgentCreate.Op(), ag); err == nil && len(reply.Payload) > 0 {
			var got protocol.Agent
			if json.Unmarshal(reply.Payload, &got) == nil && got.Id != "" {
				ag = got
			}
		}
	}
	agentsStateMu.Lock()
	exists := false
	for i := range st.agents {
		if st.agents[i].Id == ag.Id {
			st.agents[i], exists = ag, true
			break
		}
	}
	if !exists {
		st.agents = append(st.agents, ag)
	}
	agentsStateMu.Unlock()
	ux := getAgentsUX(st)
	setupUXMu.Lock()
	ux.highlightedAgentID = ag.Id
	setupUXMu.Unlock()
	if s != nil {
		s.Bump()
	}
}
