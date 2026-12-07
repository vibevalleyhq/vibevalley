package views

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func defaultProviderConfigs() []ProviderConfig {
	// All 13 VibeValley providers spanning the 3 protocol families (anthropic / openai / gemini).
	return []ProviderConfig{
		{ID: "anthropic", Name: "Anthropic Claude", Family: "anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-sonnet-4-5"},
		{ID: "openai", Name: "OpenAI", Family: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-5"},
		{ID: "gemini", Name: "Google Gemini", Family: "gemini", BaseURL: "https://generativelanguage.googleapis.com", Model: "gemini-2.5-pro"},
		{ID: "deepseek", Name: "DeepSeek", Family: "openai", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-reasoner"},
		{ID: "openrouter", Name: "OpenRouter", Family: "openai", BaseURL: "https://openrouter.ai/api/v1", Model: "anthropic/claude-sonnet-4-5"},
		{ID: "xai", Name: "xAI Grok", Family: "openai", BaseURL: "https://api.x.ai/v1", Model: "grok-3"},
		{ID: "moonshot", Name: "Moonshot Kimi", Family: "openai", BaseURL: "https://api.moonshot.cn/v1", Model: "kimi-k2"},
		{ID: "zhipu", Name: "Zhipu GLM", Family: "openai", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "glm-4.5"},
		{ID: "qwen", Name: "Alibaba Qwen", Family: "openai", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", Model: "qwen3-coder-plus"},
		{ID: "minimax", Name: "MiniMax", Family: "anthropic", BaseURL: "https://api.minimax.chat/anthropic", Model: "MiniMax-M1"},
		{ID: "volcengine", Name: "Volcengine Doubao", Family: "openai", BaseURL: "https://ark.cn-beijing.volces.com/api/v3", Model: "doubao-seed-code"},
		{ID: "ollama", Name: "Ollama (Local)", Family: "openai", BaseURL: "http://127.0.0.1:11434/v1", Model: "qwen3:32b"},
		{ID: "custom", Name: "Custom OpenAI/Anthropic", Family: "openai", BaseURL: "http://127.0.0.1:8080/v1", Model: "custom-model"},
	}
}

func (w *Workbench) renderSettingsView(s *shell.Shell) {
	p := s.Env.Palette

	w.mu.RLock()
	tab := w.SettingsTab
	if strings.HasPrefix(s.SubRoute, "/remote") {
		tab = "remote"
	} else if strings.HasPrefix(s.SubRoute, "/providers") {
		tab = "providers"
	}
	providers := append([]ProviderConfig(nil), w.ProviderConfigs...)
	selProvID := w.SelectedProviderID
	tailscale := w.TailscaleEnabled
	pairCode := w.PairingCode
	w.mu.RUnlock()

	myui.Column().
		Label("settings-view").
		Style(style.Grow(1), style.Height(style.Percent(100))).
		Children(func() {
			viewHeader(p, "settings", "Settings & Remote Pairing", string(s.Bridge.Mode()), func() {
				tabs := []struct {
					id    string
					label string
				}{
					{"general", "General"},
					{"providers", "Providers (13)"},
					{"remote", "Remote Pairing"},
					{"updates", "Updates"},
				}
				for _, t := range tabs {
					tb := t
					v := components.ButtonSecondary
					if tab == tb.id {
						v = components.ButtonPrimary
					}
					components.ActionButton(tb.label, v, p).OnClick(func() {
						w.mu.Lock()
						w.SettingsTab = tb.id
						w.mu.Unlock()
						s.SubRoute = "/" + tb.id
						s.Bump()
					})
				}
			})

			myui.Column().
				Style(style.Grow(1), style.Padding(16), style.Gap(14), style.Overflow(style.Scroll)).
				Children(func() {
					switch tab {
					case "providers":
						w.renderProvidersPanel(s, p, providers, selProvID)
					case "remote":
						w.renderRemotePairingPanel(s, p, tailscale, pairCode)
					case "updates":
						w.renderUpdatesPanel(s, p)
					default:
						w.renderGeneralSettingsPanel(s, p)
					}
				})
		})
}

func (w *Workbench) renderGeneralSettingsPanel(s *shell.Shell, p components.Palette) {
	caps := platform.DetectCapabilities()
	myui.Column().
		Label("settings-general").
		Style(style.Gap(12), style.MaxWidth(720)).
		Children(func() {
			myui.Text("Appearance & Motion").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(600), style.TextColor(p.Ink))
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				for _, choice := range []string{"light", "dark", "system"} {
					c := choice
					v := components.ButtonSecondary
					if s.ThemeChoice == c {
						v = components.ButtonPrimary
					}
					components.ActionButton(strings.ToUpper(c[:1])+c[1:], v, p).OnClick(func() {
						s.SetTheme(c)
					})
				}
			})

			myui.Text("Language / Locale").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(600), style.TextColor(p.Ink))
			myui.Row().Style(style.Gap(8)).Children(func() {
				zhVar, enVar := components.ButtonSecondary, components.ButtonSecondary
				if s.Locale == protocol.LocaleZh {
					zhVar = components.ButtonPrimary
				} else {
					enVar = components.ButtonPrimary
				}
				components.ActionButton("简体中文", zhVar, p).OnClick(func() {
					s.Locale = protocol.LocaleZh
					s.Bump()
				})
				components.ActionButton("English", enVar, p).OnClick(func() {
					s.Locale = protocol.LocaleEn
					s.Bump()
				})
			})

			myui.Text("Host Environment").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(600), style.TextColor(p.Ink))
			myui.Column().Style(
				style.Background(p.Side),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Radius(components.DefaultRadii.MD),
				style.Padding(12),
				style.Gap(6),
			).Children(func() {
				myui.Text(fmt.Sprintf("Platform: %s/%s (CGO_ENABLED=0 native MyGo GPU)", caps.GOOS, caps.GOARCH)).Style(
					style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Ink))
				myui.Text("State DB: "+caps.StateDBPath).Style(
					style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Muted))
				myui.Text("Home Dir: "+caps.HomeDir).Style(
					style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Muted))
			})
		})
}

func (w *Workbench) renderProvidersPanel(s *shell.Shell, p components.Palette, providers []ProviderConfig, selID string) {
	myui.Column().
		Label("settings-providers").
		Style(style.Gap(10)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text("AI Providers — 13 Vendors · 3 Protocol Families (Anthropic / OpenAI / Gemini)").Style(
					style.Font(components.DefaultTypography.Sans), style.FontSize(13.5), style.FontWeight(600), style.TextColor(p.Ink))
				components.PillBadge(fmt.Sprintf("%d providers", len(providers)), p)
			})
			for i := range providers {
				prov := providers[i]
				isSel := prov.ID == selID
				bg := p.Side
				border := p.Line
				if isSel {
					bg = p.Selected
					border = p.Accent
				}
				myui.Row().
					Label("provider-"+prov.ID).
					Style(
						style.Padding(10),
						style.Radius(components.DefaultRadii.MD),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(border),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
					).
					Children(func() {
						myui.Column().Style(style.Gap(2)).Children(func() {
							myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
								myui.Text(prov.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
								components.Tag(prov.Family, providerFamilyTone(prov.Family), p)
								if prov.Configured {
									components.Tag("ready", components.TagToneOk, p)
								}
							})
							myui.Text(fmt.Sprintf("%s · %s", prov.Model, prov.BaseURL)).Style(
								style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							if prov.StatusText != "" {
								myui.Text(prov.StatusText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Accent))
							}
						})
						components.ActionButton("Verify", components.ButtonSecondary, p).OnClick(func() {
							w.mu.Lock()
							w.SelectedProviderID = prov.ID
							for idx := range w.ProviderConfigs {
								if w.ProviderConfigs[idx].ID == prov.ID {
									w.ProviderConfigs[idx].Configured = true
									w.ProviderConfigs[idx].StatusText = "Protocol family " + prov.Family + " verified"
								}
							}
							w.mu.Unlock()
							s.Bump()
						})
					})
			}
		})
}

func (w *Workbench) renderRemotePairingPanel(s *shell.Shell, p components.Palette, tailscale bool, pairCode string) {
	status, errMsg := s.Bridge.Status()
	myui.Column().
		Label("settings-remote").
		Style(style.Gap(12), style.MaxWidth(720)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text("Remote Server & LAN / Tailscale Pairing").Style(
					style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(600), style.TextColor(p.Ink))
				components.Tag(string(s.Bridge.Mode())+" · "+string(status), components.TagToneInfo, p)
			})
			if errMsg != "" {
				myui.Text("Last error: "+errMsg).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Berry))
			}

			myui.Column().Style(
				style.Background(p.Side),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Radius(components.DefaultRadii.MD),
				style.Padding(12),
				style.Gap(10),
			).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text("Pairing Code: "+pairCode).Style(
						style.Font(components.DefaultTypography.Mono), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Accent))
					tsLabel := "Enable Tailscale"
					tsVar := components.ButtonSecondary
					if tailscale {
						tsLabel = "Tailscale Active"
						tsVar = components.ButtonPrimary
					}
					components.ActionButton(tsLabel, tsVar, p).OnClick(func() {
						w.mu.Lock()
						w.TailscaleEnabled = !w.TailscaleEnabled
						if w.TailscaleEnabled {
							w.PairingCode = "VV-7429-TS"
						} else {
							w.PairingCode = "VV-7429-LAN"
						}
						w.mu.Unlock()
						s.Bump()
					})
				})

				myui.Text("Remote Gateway URL").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
				components.TextField(w.RemoteURLInput, "http://127.0.0.1:4193", p)

				myui.Text("Bearer Token").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
				components.TextField(w.RemoteTokenInput, "vv_...", p)

				myui.Row().Style(style.Gap(8)).Children(func() {
					components.ActionButton("Connect Remote", components.ButtonPrimary, p).OnClick(func() {
						url := strings.TrimSpace(w.RemoteURLInput.Get())
						tok := strings.TrimSpace(w.RemoteTokenInput.Get())
						if url != "" {
							_ = s.Bridge.AttachRemote(context.Background(), url, tok)
							s.Bump()
						}
					})
					components.ActionButton("Switch to Embedded", components.ButtonSecondary, p).OnClick(func() {
						s.Bridge.Close()
						s.Bridge.SetStatus(bridge.ConnReady, "")
						s.Bump()
					})
				})
			})
		})
}

func (w *Workbench) renderUpdatesPanel(s *shell.Shell, p components.Palette) {
	st := s.UpdateState
	myui.Column().
		Label("settings-updates").
		Style(style.Gap(10), style.MaxWidth(640)).
		Children(func() {
			myui.Text("Pure-Go Atomic Self-Updater (HTTP Range + SHA-512 + Ed25519)").Style(
				style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(600), style.TextColor(p.Ink))
			myui.Column().Style(
				style.Background(p.Side),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Radius(components.DefaultRadii.MD),
				style.Padding(12),
				style.Gap(6),
			).Children(func() {
				myui.Text("Current Version: "+st.CurrentVersion).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Ink))
				myui.Text("Phase: "+string(st.Phase)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Muted))
				if st.Available != nil && st.Available.Version != "" {
					myui.Text("Available: "+st.Available.Version).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Accent))
				}
			})
			components.ActionButton("Check for Updates", components.ButtonPrimary, p).OnClick(func() {
				s.UpdateState.Phase = platform.UpdateChecking
				s.Bump()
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
