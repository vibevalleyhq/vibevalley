package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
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

func (pg *Page) UpdateProviderConfig(s *shell.Shell, prov ProviderConfig, apiKey string) error {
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
	var retErr error
	s.RunRPCAsync("provider-update-"+prov.ID, 10*time.Second, protocol.EndpointProviderUpdate.Op(), protocol.ProviderUpdate{
		Revision:    1,
		Connections: []protocol.ProviderConnectionUpdate{conn},
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		pg.mu.Lock()
		pg.SelectedProviderID = prov.ID
		for idx := range pg.ProviderConfigs {
			if pg.ProviderConfigs[idx].ID == prov.ID {
				pg.ProviderConfigs[idx].Configured = err == nil
				if err != nil {
					pg.ProviderConfigs[idx].StatusText = locales.BoardUpdateFailed() + err.Error()
				} else {
					pg.ProviderConfigs[idx].StatusText = prov.Family
				}
			}
		}
		pg.mu.Unlock()
		if err != nil {
			s.NotifyError(prov.Name, err)
		} else {
			pg.markProviderSourceSettings(prov.ID)
		}
		s.Bump()
	})
	return retErr
}

// VerifyProviderConfig dispatches provider.verify for a provider connection.
func (pg *Page) VerifyProviderConfig(s *shell.Shell, prov ProviderConfig) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	var retErr error
	s.RunRPCAsync("provider-verify-"+prov.ID, 15*time.Second, protocol.EndpointProviderVerify.Op(), protocol.ProviderVerifyRequest{
		Connection: prov.ID,
		Revision:   1,
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		pg.mu.Lock()
		pg.SelectedProviderID = prov.ID
		for idx := range pg.ProviderConfigs {
			if pg.ProviderConfigs[idx].ID == prov.ID {
				pg.ProviderConfigs[idx].Configured = true
				if err != nil {
					pg.ProviderConfigs[idx].StatusText = locales.ChannelsError() + ": " + err.Error()
				} else {
					pg.ProviderConfigs[idx].StatusText = locales.CommonReady()
				}
			}
		}
		pg.mu.Unlock()
		if err != nil {
			s.NotifyError(prov.Name, err)
		} else {
			pg.markProviderSourceSettings(prov.ID)
		}
		s.Bump()
	})
	return retErr
}

func (pg *Page) renderProvidersPanel(s *shell.Shell, p components.Palette, providers []ProviderConfig, selID string) {
	pg.ensureProviderSourcesLoaded(s)
	myui.Column().
		Label("settings-providers").
		Style(style.Gap(14)).
		Children(func() {
			pg.RenderNoProviderOnboardingBanner(s, p)
			// Warm readiness notice matching settings-providers-light.png
			myui.Column().
				Style(
					style.PaddingX(14),
					style.PaddingY(11),
					style.Gap(6),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
						components.Icon("warn", 13.5, p.WarnInk)
						myui.Text(locales.SettingsOrchestratorDeepseekApiKey()).Style(
							style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
					})
				})

			settingsGroupHeader(p, locales.SettingsModelProviders(), fmt.Sprintf("%d %s", len(providers), locales.SettingsVendors()))

			ex := pg.extra
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				keyIn := myui.TextInput(ex.providerKeyInput)
				keyIn.Placeholder(locales.SettingsEnterApiKeyThen())
				keyIn.Style(style.Grow(1), style.Height(30), style.FontSize(12))
			})

			myui.Column().
				Style(
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					for i := range providers {
						prov := providers[i]
						isSel := prov.ID == selID
						rowBg := p.Page
						if isSel {
							rowBg = p.Side
						}
						myui.Row().
							Label("provider-"+prov.ID).
							Style(
								style.PaddingX(14),
								style.PaddingY(11),
								style.Background(rowBg),
								style.BorderWidth(0, 0, 1, 0),
								style.BorderColor(p.Line.Alpha(0.7)),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
							).
							Children(func() {
								myui.Column().Style(style.Gap(2)).Children(func() {
									myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
										if iconImg := providerBrandIcon(prov.ID); iconImg != nil {
											imgSrc := iconImg
											myui.Image(func() myui.ImageSource { return imgSrc }).
												Fit(myui.Contain).
												Label("provider-icon-"+prov.ID).
												Style(style.Width(18), style.Height(18), style.Radius(4), style.NoShrink(true))
										}
										myui.Text(prov.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
										components.Tag(prov.Family, providerFamilyTone(prov.Family), p)
										if prov.Configured {
											components.Tag(locales.SettingsConnected(), components.TagToneOk, p)
										}
										srcLbl, srcTone := pg.providerSourceBadge(s, prov)
										components.Tag(srcLbl, srcTone, p).Label("provider-source-" + prov.ID)
									})
									myui.Textf("%s · %s", prov.Model, prov.BaseURL).Style(
										style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
									if prov.StatusText != "" {
										myui.Text(prov.StatusText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Accent))
									}
								})
								myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									components.ActionButton(locales.CommonSave(), components.ButtonSecondary, p).Label("provider-save-" + prov.ID).OnClick(func() {
										_ = pg.UpdateProviderConfig(s, prov, ex.providerKeyInput.Get())
									})
									btnIcon := "plug"
									btnText := locales.SettingsConnect()
									if prov.Configured {
										btnIcon = "check"
										btnText = locales.SettingsVerify()
									}
									components.ActionButtonWithIcon(btnIcon, btnText, components.ButtonSecondary, p).Label("provider-verify-" + prov.ID).OnClick(func() {
										_ = pg.VerifyProviderConfig(s, prov)
									})
								})
							})
					}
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

// --- #005 Provider Config Source Badge & #082 No-Provider Onboarding ---

var providerEnvVars = map[string]string{
	"deepseek": "DEEPSEEK_API_KEY", "minimax": "MINIMAX_API_KEY", "moonshot": "MOONSHOT_API_KEY",
	"openrouter": "OPENROUTER_API_KEY", "qwen": "DASHSCOPE_API_KEY", "zhipu": "ZHIPU_API_KEY",
	"volcengine": "ARK_API_KEY", "openai": "OPENAI_API_KEY", "anthropic": "ANTHROPIC_API_KEY",
	"gemini": "GEMINI_API_KEY", "xai": "XAI_API_KEY",
}

func (pg *Page) ensureProviderSourcesLoaded(s *shell.Shell) {
	if s == nil || s.Bridge == nil || !platform.IsAppRunning() {
		return
	}
	ux := pg.ux
	pg.uxMu.Lock()
	if ux.providerLoaded || ux.providerLoading {
		pg.uxMu.Unlock()
		return
	}
	ux.providerLoading = true
	pg.uxMu.Unlock()

	s.RunRPCAsync("provider-source-load", 5*time.Second, protocol.EndpointProviderGet.Op(), nil, func(reply bridge.CallReply, err error) {
		pg.uxMu.Lock()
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
		pg.uxMu.Unlock()
		s.Bump()
	})
}

func (pg *Page) markProviderSourceSettings(providerID string) {
	ux := pg.ux
	pg.uxMu.Lock()
	ux.providerSources[providerID] = "settings"
	ux.providerChatReady = true
	pg.uxMu.Unlock()
}

// providerSourceBadge resolves the active config origin for a provider card (#005).
func (pg *Page) providerSourceBadge(s *shell.Shell, prov ProviderConfig) (string, components.TagTone) {
	zh := isZhLocale(s)
	ux := pg.ux
	pg.uxMu.Lock()
	src := ux.providerSources[prov.ID]
	pg.uxMu.Unlock()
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
func (pg *Page) HasConfiguredAIProvider(s *shell.Shell) bool {
	if pg == nil {
		return false
	}
	ux := pg.ux
	pg.uxMu.Lock()
	loaded, chatReady, hasSrc := ux.providerLoaded, ux.providerChatReady, len(ux.providerSources) > 0
	pg.uxMu.Unlock()
	if loaded {
		return chatReady || hasSrc
	}
	pg.mu.RLock()
	defer pg.mu.RUnlock()
	for _, prov := range pg.ProviderConfigs {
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
func (pg *Page) RenderNoProviderOnboardingBanner(s *shell.Shell, p components.Palette) {
	if pg == nil || s == nil || pg.HasConfiguredAIProvider(s) {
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
					pg.mu.Lock()
					pg.Tab = "providers"
					pg.mu.Unlock()
					s.Navigate("/settings/providers")
				})
				components.ActionButtonWithIcon("terminal", zhOr(zh, "启用本地 CLI", "Enable Local CLI"), components.ButtonSecondary, p).Label("onboarding-go-runtimes").OnClick(func() { s.Navigate("/runtimes") })
			})
		})
}
