package views

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type settingsExtraState struct {
	providerKeyInput    *myui.Signal[string]
	connectorAppID      *myui.Signal[string]
	connectorSecret     *myui.Signal[string]
	connectorVerifyCode *myui.Signal[string]
	connectorChannelID  *myui.Signal[string]
	remoteDeviceID      *myui.Signal[string]
	statusNotice        string
	githubSummary       string
	remoteStatusText    string
}

var (
	settingsExtraMu sync.Mutex
	settingsExtras  = make(map[*Workbench]*settingsExtraState)
)

func getSettingsExtra(w *Workbench) *settingsExtraState {
	settingsExtraMu.Lock()
	defer settingsExtraMu.Unlock()
	if ex, ok := settingsExtras[w]; ok {
		return ex
	}
	ex := &settingsExtraState{
		providerKeyInput:    myui.NewSignal(""),
		connectorAppID:      myui.NewSignal(""),
		connectorSecret:     myui.NewSignal(""),
		connectorVerifyCode: myui.NewSignal(""),
		connectorChannelID:  myui.NewSignal("general"),
		remoteDeviceID:      myui.NewSignal("dev-mobile-1"),
	}
	settingsExtras[w] = ex
	return ex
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

// UpdateProviderConfig dispatches provider.update with API key/base URL for a provider connection.
func (w *Workbench) UpdateProviderConfig(s *shell.Shell, prov ProviderConfig, apiKey string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	conn := protocol.ProviderConnectionUpdate{
		Id:      prov.ID,
		Name:    prov.Name,
		Adapter: providerAdapterForID(prov.ID),
		Enabled: true,
		BaseUrl: protocol.SetString(prov.BaseURL),
	}
	if k := strings.TrimSpace(apiKey); k != "" {
		conn.Key = protocol.SetString(k)
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointProviderUpdate.Op(), protocol.ProviderUpdate{
		Revision:    1,
		Connections: []protocol.ProviderConnectionUpdate{conn},
	})
	w.mu.Lock()
	w.SelectedProviderID = prov.ID
	for idx := range w.ProviderConfigs {
		if w.ProviderConfigs[idx].ID == prov.ID {
			w.ProviderConfigs[idx].Configured = true
			if err != nil {
				w.ProviderConfigs[idx].StatusText = "保存失败: " + err.Error()
			} else {
				w.ProviderConfigs[idx].StatusText = "已保存模型商配置 (" + prov.Family + ")"
			}
		}
	}
	w.mu.Unlock()
	s.Bump()
	return err
}

// VerifyProviderConfig dispatches provider.verify for a provider connection.
func (w *Workbench) VerifyProviderConfig(s *shell.Shell, prov ProviderConfig) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointProviderVerify.Op(), protocol.ProviderVerifyRequest{
		Connection: prov.ID,
		Revision:   1,
	})
	w.mu.Lock()
	w.SelectedProviderID = prov.ID
	for idx := range w.ProviderConfigs {
		if w.ProviderConfigs[idx].ID == prov.ID {
			w.ProviderConfigs[idx].Configured = true
			if err != nil {
				w.ProviderConfigs[idx].StatusText = "验证失败: " + err.Error()
			} else {
				w.ProviderConfigs[idx].StatusText = "协议族 " + prov.Family + " 验证通过"
			}
		}
	}
	w.mu.Unlock()
	s.Bump()
	return err
}

// ConnectorLogin dispatches connector.login for a chat connector (e.g. wechat/feishu/slack).
func (w *Workbench) ConnectorLogin(s *shell.Shell, connectorID, appID, secret string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	req := protocol.ConnectorLoginInput{Id: connectorID}
	if a := strings.TrimSpace(appID); a != "" {
		req.AppId = &a
	}
	if sec := strings.TrimSpace(secret); sec != "" {
		req.Secret = &sec
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointConnectorLogin.Op(), req)
	w.setSettingsNotice(s, err, "已发起连接器登录 "+connectorID)
	return err
}

// ConnectorVerify dispatches connector.verify with a verification code.
func (w *Workbench) ConnectorVerify(s *shell.Shell, connectorID, code string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointConnectorVerify.Op(), protocol.ConnectorVerifyInput{
		Id:   connectorID,
		Code: strings.TrimSpace(code),
	})
	w.setSettingsNotice(s, err, "连接器校验完成 "+connectorID)
	return err
}

// ConnectorLogout dispatches connector.logout for a chat connector.
func (w *Workbench) ConnectorLogout(s *shell.Shell, connectorID string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointConnectorLogout.Op(), protocol.ConnectorLogoutInput{Id: connectorID})
	w.setSettingsNotice(s, err, "已登出连接器 "+connectorID)
	return err
}

// ConnectorSetChannel dispatches connector.channel.set to bind a connector to a VibeValley channel.
func (w *Workbench) ConnectorSetChannel(s *shell.Shell, connectorID, channelID string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointConnectorChannelSet.Op(), protocol.ConnectorChannelSetInput{
		Id:      connectorID,
		Channel: strings.TrimSpace(channelID),
	})
	w.setSettingsNotice(s, err, "已绑定频道 #"+strings.TrimSpace(channelID))
	return err
}

// RefreshGitHubStatus dispatches github.refresh to sync GitHub CLI/token state.
func (w *Workbench) RefreshGitHubStatus(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointGithubRefresh.Op(), nil)
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	if err != nil {
		ex.githubSummary = "刷新失败: " + err.Error()
		ex.statusNotice = ex.githubSummary
	} else {
		ex.githubSummary = "GitHub 状态已同步 (" + fmt.Sprintf("%dB", len(raw.Payload)) + ")"
		ex.statusNotice = ex.githubSummary
	}
	settingsExtraMu.Unlock()
	s.Bump()
	return err
}

// RefreshRemoteStatus dispatches remote.status to inspect LAN/Tailscale pairing daemon state.
func (w *Workbench) RefreshRemoteStatus(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteStatus.Op(), nil)
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	if err != nil {
		ex.remoteStatusText = "远程状态获取失败: " + err.Error()
	} else {
		ex.remoteStatusText = "远程状态已更新 (" + fmt.Sprintf("%dB", len(raw.Payload)) + ")"
	}
	ex.statusNotice = ex.remoteStatusText
	settingsExtraMu.Unlock()
	s.Bump()
	return err
}

// EnableRemotePairing dispatches remote.enable and updates TailscaleEnabled.
func (w *Workbench) EnableRemotePairing(s *shell.Shell, allowLAN bool) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteEnable.Op(), protocol.RemoteEnableRequest{
		AllowLan: &allowLAN,
	})
	w.mu.Lock()
	w.TailscaleEnabled = true
	w.PairingCode = "VV-7429-TS"
	w.mu.Unlock()
	w.setSettingsNotice(s, err, "已启用远程访问")
	return err
}

// DisableRemotePairing dispatches remote.disable and resets TailscaleEnabled.
func (w *Workbench) DisableRemotePairing(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteDisable.Op(), nil)
	w.mu.Lock()
	w.TailscaleEnabled = false
	w.PairingCode = "VV-7429-LAN"
	w.mu.Unlock()
	w.setSettingsNotice(s, err, "已关闭远程访问")
	return err
}

// CreateRemotePairCode dispatches remote.pair.create to mint a fresh one-time pairing code.
func (w *Workbench) CreateRemotePairCode(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRemotePairCreate.Op(), nil)
	if err == nil && len(raw.Payload) > 0 {
		var resp struct {
			Code string `json:"code"`
		}
		if json.Unmarshal(raw.Payload, &resp) == nil && resp.Code != "" {
			w.mu.Lock()
			w.PairingCode = resp.Code
			w.mu.Unlock()
		}
	}
	w.setSettingsNotice(s, err, "已签发新配对码")
	return err
}

// RevokeRemoteDevice dispatches remote.device.revoke to revoke a paired device token.
func (w *Workbench) RevokeRemoteDevice(s *shell.Shell, deviceID string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(deviceID) == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteDeviceRevoke.Op(), protocol.RemoteDeviceRevokeRequest{
		Id: strings.TrimSpace(deviceID),
	})
	w.setSettingsNotice(s, err, "已吊销设备 "+strings.TrimSpace(deviceID))
	return err
}

// UninstallMcpHost dispatches runtime.mcp.uninstall for an external editor/CLI host.
func (w *Workbench) UninstallMcpHost(s *shell.Shell, host protocol.McpHostId) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	cleanup := true
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpUninstall.Op(), protocol.McpUninstallInput{
		Host:                host,
		CleanupLegacyGlobal: &cleanup,
	})
	w.setSettingsNotice(s, err, "已卸载 MCP 宿主 "+string(host))
	return err
}

func (w *Workbench) setSettingsNotice(s *shell.Shell, err error, okMsg string) {
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	if err != nil {
		ex.statusNotice = "操作失败: " + err.Error()
	} else {
		ex.statusNotice = okMsg
	}
	settingsExtraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

func defaultProviderConfigs() []ProviderConfig {
	// All 13 VibeValley providers spanning the 3 protocol families (anthropic / openai / gemini).
	return []ProviderConfig{
		{ID: "deepseek", Name: "DeepSeek", Family: "openai", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-reasoner"},
		{ID: "minimax", Name: "MiniMax", Family: "anthropic", BaseURL: "https://api.minimax.chat/anthropic", Model: "MiniMax-M1"},
		{ID: "moonshot", Name: "Kimi (Moonshot)", Family: "openai", BaseURL: "https://api.moonshot.cn/v1", Model: "kimi-k2"},
		{ID: "openrouter", Name: "OpenRouter", Family: "openai", BaseURL: "https://openrouter.ai/api/v1", Model: "anthropic/claude-sonnet-4-5"},
		{ID: "qwen", Name: "Qwen (阿里云百炼)", Family: "openai", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", Model: "qwen3-coder-plus"},
		{ID: "zhipu", Name: "Zhipu GLM", Family: "openai", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "glm-4.5"},
		{ID: "volcengine", Name: "Doubao (火山方舟)", Family: "openai", BaseURL: "https://ark.cn-beijing.volces.com/api/v3", Model: "doubao-seed-code"},
		{ID: "openai", Name: "OpenAI", Family: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-5", Configured: true},
		{ID: "anthropic", Name: "Anthropic Claude", Family: "anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-sonnet-4-5", Configured: true},
		{ID: "gemini", Name: "Google Gemini", Family: "gemini", BaseURL: "https://generativelanguage.googleapis.com", Model: "gemini-2.5-pro"},
		{ID: "xai", Name: "xAI Grok", Family: "openai", BaseURL: "https://api.x.ai/v1", Model: "grok-3"},
		{ID: "ollama", Name: "Ollama (本机)", Family: "openai", BaseURL: "http://127.0.0.1:11434/v1", Model: "qwen3:32b"},
		{ID: "custom", Name: "Custom OpenAI/Anthropic", Family: "openai", BaseURL: "http://127.0.0.1:8080/v1", Model: "custom-model"},
	}
}

func (w *Workbench) renderSettingsView(s *shell.Shell) {
	p := s.Env.Palette
	c := nfColors(p)

	w.mu.RLock()
	tab := w.SettingsTab
	if strings.HasPrefix(s.SubRoute, "/remote") {
		tab = "remote"
	} else if strings.HasPrefix(s.SubRoute, "/providers") {
		tab = "providers"
	} else if strings.HasPrefix(s.SubRoute, "/updates") {
		tab = "updates"
	}
	providers := append([]ProviderConfig(nil), w.ProviderConfigs...)
	selProvID := w.SelectedProviderID
	tailscale := w.TailscaleEnabled
	pairCode := w.PairingCode
	w.mu.RUnlock()

	pageTitle := locales.SettingsGeneral()
	pageDesc := locales.SettingsLanguageStartupPageAnd()
	switch tab {
	case "appearance":
		pageTitle = locales.SettingsAppearance()
		pageDesc = locales.SettingsPapertrailsWarmLightDark()
	case "providers":
		pageTitle = locales.SettingsProviders()
		pageDesc = locales.SettingsConfigureApiKeysAcross()
	case "remote":
		pageTitle = locales.SettingsRemoteAccess()
		pageDesc = locales.SettingsPairLanTailscaleClients()
	case "updates":
		pageTitle = locales.SettingsDataAbout()
		pageDesc = locales.SettingsSelfUpdaterStatusLocal()
	}

	// 2-column Papertrails Settings layout matching /tmp/vv-vdp-baseline/settings-general-light.png
	myui.Row().
		Label("settings-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(c.canvasBg)).
		Children(func() {
			// Left 224px warm grouped navigation sidebar (TSX SettingsPage.tsx:508)
			w.renderSettingsSidebar(s, p, c, tab)

			// Right clean paper page with 44px PageHeader + centered 720px cards
			myui.Column().
				Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(c.canvasBg)).
				Children(func() {
					// Single clean 44px PageHeader with windowDrag (TSX layout.tsx:49)
					myui.Row().
						DragWindow().
						Style(
							style.Height(44),
							style.PaddingX(32),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Background(c.canvasBg),
							style.BorderWidth(0, 0, 1, 0),
							style.BorderColor(c.border),
							style.NoShrink(true),
						).
						Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.MaxWidth(720), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
								myui.Text(pageTitle).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13),
									style.FontWeight(600),
									style.TextColor(c.ink),
								)
							})
						})

					myui.Column().
						Style(
							style.Grow(1),
							style.Padding(24, 32, 40, 32),
							style.Align(style.Center),
							style.Overflow(style.Scroll),
						).
						Children(func() {
							myui.Column().
								Style(style.Width(style.Percent(100)), style.MaxWidth(720), style.Gap(24)).
								Children(func() {
									myui.Text(pageDesc).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(400),
										style.TextColor(c.muted),
									)
									switch tab {
									case "appearance":
										w.renderAppearanceSettingsPanel(s, p, c)
									case "providers":
										w.renderProvidersPanel(s, p, c, providers, selProvID)
									case "mcp":
										w.renderMcpSettingsPanel(s, p, c)
									case "github":
										w.renderGitHubSettingsPanel(s, p, c)
									case "connectors":
										w.renderConnectorsSettingsPanel(s, p, c)
									case "remote":
										w.renderRemotePairingPanel(s, p, c, tailscale, pairCode)
									case "updates":
										w.renderUpdatesPanel(s, p, c)
									default:
										w.renderGeneralSettingsPanel(s, p, c)
									}
								})
						})
				})
		})
}

func (w *Workbench) renderSettingsSidebar(s *shell.Shell, p components.Palette, c nfPalette, activeTab string) {
	type navEntry struct {
		tab   string
		label string // test/accessibility label
		icon  string
		text  string
	}
	type navGroup struct {
		title string
		items []navEntry
	}
	// Exact 13 sections matching apps/mac/ui/features/setting/SettingsPage.tsx & settings-general-light.png.
	groups := []navGroup{
		{
			title: "",
			items: []navEntry{
				{tab: "general", label: "settings-profile", icon: "agents", text: locales.SettingsProfile()},
			},
		},
		{
			title: locales.SettingsPreferences(),
			items: []navEntry{
				{tab: "general", label: "General", icon: "settings", text: locales.SettingsGeneral()},
				{tab: "appearance", label: "settings-appearance", icon: "appearance", text: locales.SettingsAppearance()},
			},
		},
		{
			title: locales.CommonModels(),
			items: []navEntry{
				{tab: "providers", label: "Providers (13)", icon: "key", text: locales.SettingsProviders()},
				{tab: "providers", label: "settings-models", icon: "bolt", text: locales.SettingsModels()},
				{tab: "general", label: "settings-voice", icon: "call", text: locales.SettingsVoice()},
			},
		},
		{
			title: locales.SettingsCapabilities(),
			items: []navEntry{
				{tab: "general", label: "settings-memory", icon: "memory", text: locales.SettingsMemory()},
				{tab: "general", label: "settings-skills", icon: "skill", text: locales.SettingsSkills()},
			},
		},
		{
			title: locales.SettingsConnect2(),
			items: []navEntry{
				{tab: "mcp", label: "settings-mcp", icon: "plug", text: locales.SettingsMcp()},
				{tab: "github", label: "settings-github", icon: "branch", text: "GitHub"},
				{tab: "connectors", label: "settings-chat", icon: "chat", text: locales.SettingsChatChannels()},
				{tab: "remote", label: "Remote Pairing", icon: "devices", text: locales.SettingsRemoteAccess()},
			},
		},
		{
			title: "",
			items: []navEntry{
				{tab: "updates", label: "Updates", icon: "info", text: locales.SettingsDataAbout()},
			},
		},
	}

	myui.Column().
		Label("settings-sidebar").
		Style(
			style.Width(224),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(c.sidebarBg),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(c.border),
		).
		Children(func() {
			// Top 44px search header matching SettingsPage.tsx:526 (h-11 border-b border-line px-2.5)
			myui.Row().
				DragWindow().
				Style(
					style.Height(44),
					style.PaddingX(10),
					style.Align(style.Center),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(c.border),
					style.NoShrink(true),
				).
				Children(func() {
					myui.Row().
						Style(
							style.Width(style.Percent(100)),
							style.Height(28),
							style.PaddingX(8),
							style.Gap(6),
							style.Align(style.Center),
							style.Radius(components.DefaultRadii.MD),
							style.Background(c.canvasBg),
							style.BorderWidth(1),
							style.BorderColor(c.border),
						).
						Children(func() {
							components.Icon("search", 13.5, c.faint)
							myui.Text(locales.SettingsSearchSettings()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(400),
								style.TextColor(c.faint),
								style.NoWrap(true),
							)
						})
				})

			// Grouped nav list
			myui.Column().
				Style(style.Grow(1), style.Overflow(style.Scroll), style.Padding(8, 8, 8, 8), style.Gap(10)).
				Children(func() {
					for _, g := range groups {
						myui.Column().Style(style.Gap(2)).Children(func() {
							if g.title != "" {
								myui.Box().Style(style.PaddingX(10), style.PaddingTop(4), style.PaddingBottom(2)).Children(func() {
									myui.Text(g.title).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.FontWeight(500),
										style.TextColor(c.faint),
									)
								})
							}
							for _, it := range g.items {
								cur := it
								isActive := (cur.label == "General" && activeTab == "general") ||
									(cur.label == "settings-appearance" && activeTab == "appearance") ||
									(cur.label == "Providers (13)" && activeTab == "providers") ||
									(cur.label == "Remote Pairing" && activeTab == "remote") ||
									(cur.label == "Updates" && activeTab == "updates")
								bg := style.Transparent
								fg := c.muted
								if isActive {
									bg = c.activeRow
									fg = c.ink
								}
								myui.ButtonBase().
									Label(cur.label).
									Style(
										style.Direction(style.Horizontal),
										style.Width(style.Percent(100)),
										style.Height(32),
										style.PaddingX(10),
										style.Gap(10),
										style.Align(style.Center),
										style.Justify(style.Start),
										style.Radius(components.DefaultRadii.MD),
										style.Background(bg),
										style.Hover(style.Background(c.hoverRow)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										w.mu.Lock()
										w.SettingsTab = cur.tab
										w.mu.Unlock()
										s.SubRoute = "/" + cur.tab
										s.Bump()
									}).
									Children(func() {
										if isActive {
											myui.Box().Style(style.Width(2), style.Height(14), style.Radius(999), style.Background(c.accent), style.NoShrink(true))
										}
										components.Icon(cur.icon, 14, fg)
										myui.Text(cur.text).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(500),
											style.TextColor(fg),
											style.NoWrap(true),
										)
									})
							}
						})
					}
				})

			// Bottom pinned 快捷键 row
			myui.Row().
				Style(
					style.Height(40),
					style.PaddingX(14),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(c.border),
					style.NoShrink(true),
				).
				Children(func() {
					myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
						components.Icon("info", 13.5, c.muted)
						myui.Text(locales.SettingsShortcuts()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(c.muted),
						)
					})
					components.KeyCap("?", p)
				})
		})
}

func settingsCard(c nfPalette, fn func()) {
	// TSX SettingsGroup card: rounded-xl (12), border-line, bg-elevated, rows handle px-4 py-3
	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Radius(components.DefaultRadii.XL),
			style.Background(c.canvasBg),
			style.BorderWidth(1),
			style.BorderColor(c.border),
			style.Overflow(style.Clip),
		).
		Children(fn)
}

func settingsCardRow(c nfPalette, last bool, fn func()) {
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(52),
		style.Padding(12, 16, 12, 16),
		style.Gap(16),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
	}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(c.border))
	}
	myui.Row().Style(attrs...).Children(fn)
}

func settingsGroupHeader(c nfPalette, left, right string) {
	// TSX SettingsGroup: heading 12px 600 text-muted, note 11px 400 text-faint
	myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
		myui.Text(left).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
			style.FontWeight(500),
			style.TextColor(c.muted),
		)
		if right != "" {
			myui.Text(right).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(400),
				style.TextColor(c.faint),
			)
		}
	})
}

func settingsSectionTitle(c nfPalette, title, hint string) {
	// TSX SettingRow: label 13px 500 text-ink, hint 12px 400 text-muted
	myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
		myui.Text(title).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(13),
			style.FontWeight(500),
			style.TextColor(c.ink),
		)
		if hint != "" {
			myui.Text(hint).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(400),
				style.TextColor(c.muted),
			)
		}
	})
}

func settingsTogglePill(c nfPalette, on bool) {
	// TSX layout.tsx:479-480: track 28x16, p-0.5 (2), thumb 10x10
	bg := c.faint.Alpha(0.55)
	border := c.borderStrong
	justify := style.Start
	if on {
		bg = c.accent
		border = c.accent
		justify = style.End
	}
	myui.Row().
		Style(
			style.Width(28),
			style.Height(16),
			style.Padding(2),
			style.Align(style.Center),
			style.Justify(justify),
			style.Radius(99),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Box().Style(
				style.Width(10),
				style.Height(10),
				style.Radius(99),
				style.Background(style.RGB(0xFF, 0xFA, 0xF0)),
			)
		})
}

func (w *Workbench) renderAppearanceSettingsPanel(s *shell.Shell, _ components.Palette, c nfPalette) {
	myui.Column().
		Label("settings-appearance-panel").
		Style(style.Gap(20)).
		Children(func() {
			myui.Column().Style(style.Gap(8)).Children(func() {
				settingsGroupHeader(c, locales.SettingsAppearance(), locales.SettingsThisDeviceOnly())
				settingsCard(c, func() {
					settingsCardRow(c, true, func() {
						settingsSectionTitle(c, locales.SettingsTheme(), locales.SettingsSwitchBetweenPapertrailsWarm())
						nfSegmentedControl(c, s.ThemeChoice, []nfSegOption{
							{ID: "light", Label: "Light", Text: locales.SettingsLight()},
							{ID: "dark", Label: "Dark", Text: locales.SettingsDark()},
							{ID: "system", Label: "System", Text: locales.SettingsSystem()},
						}, func(id string) {
							s.SetTheme(id)
						})
					})
				})
			})
		})
}

func (w *Workbench) renderGeneralSettingsPanel(s *shell.Shell, p components.Palette, c nfPalette) {
	myui.Column().
		Label("settings-general").
		Style(style.Gap(20)).
		Children(func() {
			// 语言 (matches settings-general-light.png 1:1)
			myui.Column().Style(style.Gap(8)).Children(func() {
				settingsGroupHeader(c, locales.SettingsLanguage(), locales.SettingsWorkspaceWide())
				settingsCard(c, func() {
					settingsCardRow(c, true, func() {
						settingsSectionTitle(c, locales.SettingsInterfaceLanguage(), locales.SettingsAppliedAcrossUiOrchestrator())
						activeLang := "zh"
						if s.Locale == protocol.LocaleEn {
							activeLang = "en"
						}
						nfSegmentedControl(c, activeLang, []nfSegOption{
							{ID: "zh", Label: "简体中文", Text: "中文"},
							{ID: "en", Label: "English", Text: "English"},
						}, func(id string) {
							if id == "en" {
								s.SetLocale(protocol.LocaleEn)
							} else {
								s.SetLocale(protocol.LocaleZh)
							}
						})
					})
				})
			})

			// 启动 (matches settings-general-light.png 1:1)
			myui.Column().Style(style.Gap(8)).Children(func() {
				settingsGroupHeader(c, locales.SettingsStartup(), locales.SettingsThisDeviceOnly())
				settingsCard(c, func() {
					settingsCardRow(c, true, func() {
						settingsSectionTitle(c, locales.SettingsOpenOnLaunch(), locales.SettingsWhereToLandWhen())
						nfSegmentedControl(c, "workbench", []nfSegOption{
							{ID: "workbench", Text: locales.SettingsWorkbench()},
							{ID: "farm", Text: locales.SettingsFarm()},
						}, nil)
					})
				})
			})

			// 灵动岛 (matches settings-general-light.png 1:1)
			myui.Column().Style(style.Gap(8)).Children(func() {
				settingsGroupHeader(c, locales.SettingsDynamicIsland(), locales.SettingsThisDeviceOnly())
				settingsCard(c, func() {
					settingsCardRow(c, false, func() {
						settingsSectionTitle(c, locales.SettingsNotchDynamicIsland(), locales.SettingsDisplayActiveAndWaiting())
						settingsTogglePill(c, true)
					})
					settingsCardRow(c, false, func() {
						settingsSectionTitle(c, locales.SettingsTriggerMode(), "")
						nfSegmentedControl(c, "active", []nfSegOption{
							{ID: "always", Text: locales.SettingsAlways()},
							{ID: "active", Text: locales.SettingsActiveOrWaiting()},
							{ID: "alerts", Text: locales.SettingsAlertsOnly()},
						}, nil)
					})
					settingsCardRow(c, false, func() {
						settingsSectionTitle(c, locales.SettingsCompactStyle(), "")
						nfSegmentedControl(c, "full", []nfSegOption{
							{ID: "full", Text: locales.SettingsAvatarsLiveAction()},
							{ID: "compact", Text: locales.SettingsCompactBadges()},
							{ID: "minimal", Text: locales.SettingsMinimalStrip()},
						}, nil)
					})
					settingsCardRow(c, false, func() {
						settingsSectionTitle(c, locales.SettingsHideSensitivePaths(), locales.SettingsShowOnlyActivityCategories())
						settingsTogglePill(c, false)
					})
					settingsCardRow(c, false, func() {
						settingsSectionTitle(c, locales.SettingsCompactPreview(), "")
						// Live miniature obsidian Dynamic Island preview bar matching settings-general-light.png
						myui.Row().
							Style(
								style.Height(26),
								style.PaddingX(10),
								style.Gap(24),
								style.Align(style.Center),
								style.Radius(8),
								style.Background(style.RGB(0x11, 0x10, 0x0E)),
							).
							Children(func() {
								myui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
									components.AgentAvatar("沈括", "backend", 18, p)
									components.AgentAvatar("林徽", "frontend", 18, p)
								})
								myui.Text("改文件 · island.rs").Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(11),
									style.FontWeight(400),
									style.TextColor(style.RGB(0xEE, 0xDC, 0xB2)),
									style.NoWrap(true),
								)
							})
					})
					// 队友展示策略 section inside the same card
					myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
						myui.Box().Style(style.Padding(12, 16, 10, 16)).Children(func() {
							settingsSectionTitle(c, locales.SettingsAgentDisplayPolicies(), locales.SettingsConfigurePerAgentIsland())
						})
						// Subtle table column header
						myui.Row().
							Style(
								style.Width(style.Percent(100)),
								style.Padding(6, 16, 6, 16),
								style.Background(c.sidebarBg),
								style.BorderWidth(1, 0, 1, 0),
								style.BorderColor(c.border),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
							).
							Children(func() {
								myui.Text(locales.SettingsAgent()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(c.faint))
								myui.Row().Style(style.Gap(28), style.Align(style.Center)).Children(func() {
									myui.Text(locales.SettingsVisibility()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(c.faint))
									myui.Text(locales.SettingsRing()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(c.faint))
									myui.Text(locales.SettingsBadge()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(c.faint))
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
							rowAttrs := []style.Attr{
								style.Width(style.Percent(100)),
								style.Padding(10, 16, 10, 16),
								style.Gap(10),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
							}
							if i < len(agentPolicies)-1 {
								rowAttrs = append(rowAttrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(c.border))
							}
							myui.Row().Style(rowAttrs...).Children(func() {
								myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									components.AgentAvatar(ap.name, ap.role, 24, p)
									myui.Text(ap.name).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(500),
										style.TextColor(c.ink),
										style.NoWrap(true),
									)
									components.PillBadge(ap.code, p)
								})
								myui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
									nfSegmentedControl(c, "standard", []nfSegOption{
										{ID: "pin", Text: locales.SettingsPin()},
										{ID: "standard", Text: locales.SettingsStandard()},
										{ID: "alerts", Text: locales.SettingsAlerts()},
										{ID: "mute", Text: locales.SettingsHide()},
									}, nil)
									myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
										components.StatusDot(10, p.Accent)
										components.StatusDot(10, p.Leaf)
										components.StatusDot(10, p.Wheat)
										components.StatusDot(10, p.Berry)
										components.StatusDot(10, p.Water)
									})
									settingsTogglePill(c, true)
								})
							})
						}
					})
				})
			})
		})
}

func (w *Workbench) renderProvidersPanel(s *shell.Shell, p components.Palette, c nfPalette, providers []ProviderConfig, selID string) {
	myui.Column().
		Label("settings-providers").
		Style(style.Gap(14)).
		Children(func() {
			// Warm readiness notice matching settings-providers-light.png
			myui.Column().
				Style(
					style.PaddingX(14),
					style.PaddingY(11),
					style.Gap(6),
					style.Radius(9),
					style.Background(c.tocBg),
					style.BorderWidth(1),
					style.BorderColor(c.border),
				).
				Children(func() {
					myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
						components.Icon("warn", 13.5, c.calloutInk)
						myui.Text(locales.SettingsOrchestratorDeepseekApiKey()).Style(
							style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(c.ink))
					})
				})

			settingsGroupHeader(c, locales.SettingsModelProviders(), fmt.Sprintf("%d %s", len(providers), locales.SettingsVendors()))

			ex := getSettingsExtra(w)
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				keyIn := myui.TextInput(ex.providerKeyInput)
				keyIn.Placeholder(locales.SettingsEnterApiKeyThen())
				keyIn.Style(style.Grow(1), style.Height(30), style.FontSize(12))
			})

			myui.Column().
				Style(
					style.Radius(10),
					style.Background(c.canvasBg),
					style.BorderWidth(1),
					style.BorderColor(c.border),
					style.Overflow(style.Clip),
				).
				Children(func() {
					for i := range providers {
						prov := providers[i]
						isSel := prov.ID == selID
						rowBg := c.canvasBg
						if isSel {
							rowBg = c.tocBg
						}
						myui.Row().
							Label("provider-"+prov.ID).
							Style(
								style.PaddingX(14),
								style.PaddingY(11),
								style.Background(rowBg),
								style.BorderWidth(0, 0, 1, 0),
								style.BorderColor(c.border.Alpha(0.7)),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
							).
							Children(func() {
								myui.Column().Style(style.Gap(2)).Children(func() {
									myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
										myui.Text(prov.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(c.ink))
										components.Tag(prov.Family, providerFamilyTone(prov.Family), p)
										if prov.Configured {
											components.Tag(locales.SettingsConnected(), components.TagToneOk, p)
										}
									})
									myui.Textf("%s · %s", prov.Model, prov.BaseURL).Style(
										style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(c.muted))
									if prov.StatusText != "" {
										myui.Text(prov.StatusText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(c.accent))
									}
								})
								myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									components.ActionButton(locales.CommonSave(), components.ButtonSecondary, p).Label("provider-save-" + prov.ID).OnClick(func() {
										_ = w.UpdateProviderConfig(s, prov, ex.providerKeyInput.Get())
									})
									btnText := locales.SettingsConnect()
									if prov.Configured {
										btnText = locales.SettingsVerify()
									}
									components.ActionButton(btnText, components.ButtonSecondary, p).Label("provider-verify-" + prov.ID).OnClick(func() {
										_ = w.VerifyProviderConfig(s, prov)
									})
								})
							})
					}
				})
		})
}

func (w *Workbench) renderRemotePairingPanel(s *shell.Shell, p components.Palette, c nfPalette, tailscale bool, pairCode string) {
	status, errMsg := s.Bridge.Status()
	myui.Column().
		Label("settings-remote").
		Style(style.Gap(14)).
		Children(func() {
			settingsCard(c, func() {
				myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						settingsSectionTitle(c,
							locales.SettingsRemoteServerLanTailscale(),
							locales.SettingsLoopbackByDefaultPair(),
						)
						components.Tag(string(s.Bridge.Mode())+" · "+string(status), components.TagToneInfo, p)
					})

					if errMsg != "" {
						myui.Text(locales.SettingsLastError()+errMsg).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Berry))
					}

					myui.Row().
						Style(
							style.Padding(12),
							style.Radius(8),
							style.Background(c.tocBg),
							style.BorderWidth(1),
							style.BorderColor(c.border),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
						).
						Children(func() {
							myui.Text(locales.SettingsPairingCode()+pairCode).Style(
								style.Font(components.DefaultTypography.Mono), style.FontSize(13), style.FontWeight(500), style.TextColor(c.accent))
							tsText := locales.SettingsEnableTailscale()
							if tailscale {
								tsText = locales.SettingsTailscaleActive()
							}
							if tailscale {
								nfOliveButton(c, tsText, "Enable Tailscale", "", func() {
									_ = w.DisableRemotePairing(s)
								})
							} else {
								components.ActionButton(tsText, components.ButtonSecondary, p).
									Label("Enable Tailscale").
									OnClick(func() {
										_ = w.EnableRemotePairing(s, true)
									})
							}
						})

					ex := getSettingsExtra(w)
					settingsExtraMu.Lock()
					remoteStatusText := ex.remoteStatusText
					settingsExtraMu.Unlock()
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						components.ActionButton(locales.SettingsRefreshStatus(), components.ButtonSecondary, p).Label("remote-refresh-status").OnClick(func() {
							_ = w.RefreshRemoteStatus(s)
						})
						components.ActionButton(locales.SettingsNewPairCode(), components.ButtonSecondary, p).Label("remote-create-pair").OnClick(func() {
							_ = w.CreateRemotePairCode(s)
						})
						devIn := myui.TextInput(ex.remoteDeviceID)
						devIn.Placeholder("device-id")
						devIn.Style(style.Width(140), style.Height(28), style.FontSize(12))
						components.ActionButton(locales.SettingsRevokeDevice(), components.ButtonGhost, p).Label("remote-revoke-device").OnClick(func() {
							_ = w.RevokeRemoteDevice(s, ex.remoteDeviceID.Get())
						})
					})
					if remoteStatusText != "" {
						myui.Text(remoteStatusText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(c.accent))
					}

					myui.Column().Style(style.Gap(5)).Children(func() {
						myui.Text(locales.SettingsRemoteGatewayUrl()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(c.muted))
						components.TextField(w.RemoteURLInput, "http://127.0.0.1:4193", p)
					})

					myui.Column().Style(style.Gap(5)).Children(func() {
						myui.Text(locales.SettingsBearerToken()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(c.muted))
						components.TextField(w.RemoteTokenInput, "vv_...", p)
					})

					myui.Row().Style(style.Gap(8)).Children(func() {
						nfOliveButton(c, locales.SettingsConnectRemote(), "Connect Remote", "", func() {
							url := strings.TrimSpace(w.RemoteURLInput.Get())
							tok := strings.TrimSpace(w.RemoteTokenInput.Get())
							if url != "" {
								_ = s.Bridge.AttachRemote(context.Background(), url, tok)
								s.Bump()
							}
						})
						components.ActionButton(locales.SettingsSwitchToEmbedded(), components.ButtonSecondary, p).OnClick(func() {
							s.Bridge.Close()
							s.Bridge.SetStatus(bridge.ConnReady, "")
							s.Bump()
						})
					})
				})
			})
		})
}

func (w *Workbench) renderUpdatesPanel(s *shell.Shell, p components.Palette, c nfPalette) {
	st := s.UpdateSnapshot()
	caps := platform.DetectCapabilities()
	feedLabel := st.FeedURL
	if feedLabel == "" {
		feedLabel = locales.SettingsUpdateFeedUnconfigured()
	}

	myui.Column().
		Label("settings-updates").
		Style(style.Gap(14)).
		Children(func() {
			settingsCard(c, func() {
				myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
					settingsSectionTitle(c,
						locales.SettingsPureGoAtomicSelf(),
						locales.SettingsHttpRangeSha512(),
					)
					myui.Column().
						Style(
							style.Padding(12),
							style.Gap(6),
							style.Radius(8),
							style.Background(c.tocBg),
							style.BorderWidth(1),
							style.BorderColor(c.border),
						).
						Children(func() {
							myui.Text(locales.SettingsCurrentVersion()+st.CurrentVersion).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(c.ink))
							myui.Text(locales.SettingsPhase()+string(st.Phase)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(c.muted))
							myui.Text(locales.SettingsUpdateFeed()+feedLabel).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(c.muted))
							myui.Textf("Platform: %s/%s (CGO_ENABLED=0)", caps.GOOS, caps.GOARCH).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(c.muted))
							myui.Text("Home Dir: "+caps.HomeDir).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(c.muted))
							if st.BundlePath != "" {
								myui.Text("Bundle: "+st.BundlePath).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(c.muted))
							}
							if st.NextVersion != "" {
								myui.Text(locales.SettingsAvailable()+st.NextVersion).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.FontWeight(600), style.TextColor(c.accent))
							}
						})

					switch st.Phase {
					case platform.UpdateChecking:
						myui.Text(locales.SettingsUpdateChecking()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(c.muted))

					case platform.UpdateDownloading:
						myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
							myui.Textf("%s %d%% (%s / %s)",
								locales.SettingsUpdateDownloading(),
								st.Percent,
								formatUpdateBytes(st.DownloadedBytes),
								formatUpdateBytes(st.TotalBytes),
							).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(c.ink))
							myui.Box().
								Style(
									style.Width(style.Percent(100)),
									style.Height(6),
									style.Radius(3),
									style.Background(c.trackBg),
								).
								Children(func() {
									myui.Box().Style(
										style.Width(style.Percent(float32(st.Percent))),
										style.Height(6),
										style.Radius(3),
										style.Background(c.accent),
									)
								})
						})

					case platform.UpdateVerifying:
						myui.Text(locales.SettingsUpdateVerifying()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(c.muted))

					case platform.UpdateInstalling:
						myui.Text(locales.SettingsUpdateInstalling()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(c.accent))

					case platform.UpdateReady:
						myui.Text(locales.SettingsUpdateReadyHint()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(c.accent))
						if len(st.Notes) > 0 {
							myui.Column().
								Style(
									style.Padding(10),
									style.Gap(4),
									style.Radius(8),
									style.Background(c.wellBg),
									style.BorderWidth(1),
									style.BorderColor(c.border),
								).
								Children(func() {
									myui.Text(locales.SettingsUpdateNotes()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(c.ink))
									limit := min(len(st.Notes), 8)
									for i := range limit {
										myui.Text("• "+st.Notes[i]).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(c.muted))
									}
								})
						}

					case platform.UpdateManual:
						detail := locales.SettingsUpdateManualHint()
						if st.ManualReason != "" {
							detail = fmt.Sprintf("%s (%s)", detail, st.ManualReason)
						}
						myui.Text(detail).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(c.calloutInk))

					case platform.UpdateError:
						errMsg := st.ErrorMessage
						if errMsg == "" {
							errMsg = "update check failed"
						}
						myui.Text(errMsg).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Berry))

					case platform.UpdateIdle:
						if st.CheckedAt > 0 {
							myui.Text(locales.SettingsUpdateUpToDate()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(c.muted))
						}
					}

					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						if st.Phase == platform.UpdateReady {
							nfOliveButton(c, locales.SettingsUpdateRestartInstall(), "Restart to Update", "refresh", func() {
								_ = s.InstallUpdateAndRestart()
								s.Bump()
							})
						} else if st.Phase != platform.UpdateDisabled &&
							st.Phase != platform.UpdateChecking &&
							st.Phase != platform.UpdateDownloading &&
							st.Phase != platform.UpdateVerifying &&
							st.Phase != platform.UpdateInstalling {
							nfOliveButton(c, locales.SettingsCheckForUpdates(), "Check for Updates", "refresh", func() {
								s.CheckForUpdates()
								s.Bump()
							})
						}
					})
				})
			})
		})
}

func formatUpdateBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", max(0, n))
	}
}

func (w *Workbench) renderConnectorsSettingsPanel(s *shell.Shell, p components.Palette, c nfPalette) {
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	notice := ex.statusNotice
	settingsExtraMu.Unlock()
	connectors := []struct {
		id   string
		name string
	}{
		{"feishu", locales.SettingsFeishuBot()},
		{"wechat", locales.SettingsWechat()},
		{"slack", "Slack"},
	}
	myui.Column().Label("settings-connectors").Style(style.Gap(14)).Children(func() {
		settingsCard(c, func() {
			myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
				settingsSectionTitle(c, locales.SettingsExternalChatConnectors(), locales.SettingsLoginVerifyCodeBind())
				myui.Row().Style(style.Gap(8)).Children(func() {
					appIn := myui.TextInput(ex.connectorAppID)
					appIn.Placeholder("App ID")
					appIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
					secIn := myui.TextInput(ex.connectorSecret)
					secIn.Placeholder("Secret")
					secIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
					codeIn := myui.TextInput(ex.connectorVerifyCode)
					codeIn.Placeholder(locales.SettingsCode())
					codeIn.Style(style.Width(96), style.Height(28), style.FontSize(12))
					chIn := myui.TextInput(ex.connectorChannelID)
					chIn.Placeholder("general")
					chIn.Style(style.Width(110), style.Height(28), style.FontSize(12))
				})
				for _, cn := range connectors {
					cur := cn
					myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.PaddingY(6)).Children(func() {
						myui.Text(cur.name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(c.ink))
						myui.Row().Style(style.Gap(6)).Children(func() {
							components.ActionButton(locales.SettingsLogin(), components.ButtonSecondary, p).Label("connector-login-" + cur.id).OnClick(func() {
								_ = w.ConnectorLogin(s, cur.id, ex.connectorAppID.Get(), ex.connectorSecret.Get())
							})
							components.ActionButton(locales.SettingsVerify(), components.ButtonSecondary, p).Label("connector-verify-" + cur.id).OnClick(func() {
								_ = w.ConnectorVerify(s, cur.id, ex.connectorVerifyCode.Get())
							})
							components.ActionButton(locales.SettingsBindChannel(), components.ButtonSecondary, p).Label("connector-channel-" + cur.id).OnClick(func() {
								_ = w.ConnectorSetChannel(s, cur.id, ex.connectorChannelID.Get())
							})
							components.ActionButton(locales.SettingsLogout(), components.ButtonGhost, p).Label("connector-logout-" + cur.id).OnClick(func() {
								_ = w.ConnectorLogout(s, cur.id)
							})
						})
					})
				}
				if notice != "" {
					myui.Text(notice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(c.accent))
				}
			})
		})
	})
}

func (w *Workbench) renderGitHubSettingsPanel(s *shell.Shell, p components.Palette, c nfPalette) {
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	ghSummary := ex.githubSummary
	settingsExtraMu.Unlock()
	myui.Column().Label("settings-github-panel").Style(style.Gap(14)).Children(func() {
		settingsCard(c, func() {
			myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
				settingsSectionTitle(c, "GitHub CLI & PR Sync", locales.SettingsRefreshLocalGhAuthentication())
				components.ActionButtonWithIcon("refresh", locales.SettingsRefreshGithub(), components.ButtonSecondary, p).Label("settings-github-refresh").OnClick(func() {
					_ = w.RefreshGitHubStatus(s)
				})
				if ghSummary != "" {
					myui.Text(ghSummary).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(c.accent))
				}
			})
		})
	})
}

func (w *Workbench) renderMcpSettingsPanel(s *shell.Shell, p components.Palette, c nfPalette) {
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	notice := ex.statusNotice
	settingsExtraMu.Unlock()
	myui.Column().Label("settings-mcp-panel").Style(style.Gap(14)).Children(func() {
		settingsCard(c, func() {
			myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
				settingsSectionTitle(c, locales.SettingsExternalEditorMcpHosts(), locales.SettingsManageClaudeCodexCursor())
				for _, hostID := range protocol.AllMcpHostIds {
					h := hostID
					myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.PaddingY(4)).Children(func() {
						myui.Text(string(h)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12.5), style.TextColor(c.ink))
						components.ActionButton(locales.SettingsUninstallMcp(), components.ButtonGhost, p).Label("settings-mcp-uninstall-" + string(h)).OnClick(func() {
							_ = w.UninstallMcpHost(s, h)
						})
					})
				}
				if notice != "" {
					myui.Text(notice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(c.accent))
				}
			})
		})
	})
}

func providerFamilyTone(family string) components.TagTone {
	switch family {
	case "anthropic":
		return components.TagToneWait
	case "gemini":
		return components.TagToneInfo
	default:
		return components.TagToneOk
	}
}
