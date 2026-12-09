package settings

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) callConnectorRPC(s *shell.Shell, connectorID, op string, req any, okMsg string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	ex := pg.extra
	if !platform.IsAppRunning() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, err := s.Bridge.Call(ctx, op, req)
		pg.setSettingsNotice(s, err, okMsg)
		return err
	}

	pg.extraMu.Lock()
	if ex.busyConnector == nil {
		ex.busyConnector = make(map[string]bool)
	}
	ex.busyConnector[connectorID] = true
	pg.extraMu.Unlock()
	s.Bump()

	pg.ensureTasks().Go("settings-connector-"+connectorID, func(_ context.Context) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, err := s.Bridge.Call(ctx, op, req)
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() {
				pg.extraMu.Lock()
				delete(ex.busyConnector, connectorID)
				pg.extraMu.Unlock()
				pg.setSettingsNotice(s, err, okMsg)
			})
			return
		}
		pg.extraMu.Lock()
		delete(ex.busyConnector, connectorID)
		if err != nil {
			ex.statusNotice = "操作失败: " + err.Error()
		} else {
			ex.statusNotice = okMsg
		}
		pg.extraMu.Unlock()
		s.WakeFromBackground()
	})
	return nil
}

// ConnectorLogin dispatches connector.login for a chat connector (e.g. weixin/feishu/qq).
func (pg *Page) ConnectorLogin(s *shell.Shell, connectorID, appID, secret string) error {
	return pg.ConnectorLoginWithForce(s, connectorID, appID, secret, false)
}

// ConnectorLoginWithForce dispatches connector.login with an optional force-refresh flag.
func (pg *Page) ConnectorLoginWithForce(s *shell.Shell, connectorID, appID, secret string, force bool) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	req := protocol.ConnectorLoginInput{Id: connectorID}
	if force {
		f := true
		req.Force = &f
	}
	if a := strings.TrimSpace(appID); a != "" {
		req.AppId = &a
	}
	if sec := strings.TrimSpace(secret); sec != "" {
		req.Secret = &sec
	}
	return pg.callConnectorRPC(s, connectorID, protocol.EndpointConnectorLogin.Op(), req, "已发起连接器登录 "+connectorID)
}

// ConnectorVerify dispatches connector.verify with a verification code.
func (pg *Page) ConnectorVerify(s *shell.Shell, connectorID, code string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	return pg.callConnectorRPC(s, connectorID, protocol.EndpointConnectorVerify.Op(), protocol.ConnectorVerifyInput{
		Id:   connectorID,
		Code: strings.TrimSpace(code),
	}, "连接器校验完成 "+connectorID)
}

// ConnectorLogout dispatches connector.logout for a chat connector.
func (pg *Page) ConnectorLogout(s *shell.Shell, connectorID string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	return pg.callConnectorRPC(s, connectorID, protocol.EndpointConnectorLogout.Op(), protocol.ConnectorLogoutInput{
		Id: connectorID,
	}, "已登出连接器 "+connectorID)
}

// ConnectorSetChannel dispatches connector.channel.set to bind a connector to a VibeValley channel.
func (pg *Page) ConnectorSetChannel(s *shell.Shell, connectorID, channelID string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	ch := strings.TrimSpace(channelID)
	return pg.callConnectorRPC(s, connectorID, protocol.EndpointConnectorChannelSet.Op(), protocol.ConnectorChannelSetInput{
		Id:      connectorID,
		Channel: ch,
	}, "已绑定频道 #"+ch)
}

// RefreshGitHubStatus dispatches github.refresh to sync GitHub CLI/token state.
func (pg *Page) RefreshGitHubStatus(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointGithubRefresh.Op(), nil)
	ex := pg.extra
	pg.extraMu.Lock()
	if err != nil {
		ex.githubSummary = "刷新失败: " + err.Error()
		ex.statusNotice = ex.githubSummary
	} else {
		ex.githubSummary = "GitHub 状态已同步 (" + fmt.Sprintf("%dB", len(raw.Payload)) + ")"
		ex.statusNotice = ex.githubSummary
	}
	pg.extraMu.Unlock()
	s.Bump()
	return err
}

// RefreshRemoteStatus dispatches remote.status to inspect LAN/Tailscale pairing daemon state.

func connectorStateTag(st protocol.ConnectorState) (string, components.TagTone) {
	switch st {
	case protocol.ConnectorStateConnected:
		return locales.SettingsConnectorStateConnected(), components.TagToneOk
	case protocol.ConnectorStatePaused:
		return locales.SettingsConnectorStatePaused(), components.TagToneBad
	case protocol.ConnectorStateWaiting:
		return locales.SettingsConnectorStateWaiting(), components.TagToneWait
	case protocol.ConnectorStateScanned:
		return locales.SettingsConnectorStateScanned(), components.TagToneWait
	case protocol.ConnectorStateVerify:
		return locales.SettingsConnectorStateVerify(), components.TagToneWait
	case protocol.ConnectorStatePairing:
		return locales.SettingsConnectorStatePairing(), components.TagToneWait
	default:
		return locales.SettingsConnectorStateOff(), components.TagToneNeutral
	}
}

func (pg *Page) renderConnectorsSettingsPanel(s *shell.Shell, p components.Palette) {
	ex := pg.extra
	pg.extraMu.Lock()
	notice := ex.statusNotice
	pg.extraMu.Unlock()

	statusByID := make(map[protocol.ConnectorID]protocol.ConnectorStatus, len(protocol.AllConnectorIDs))
	if s != nil && s.Bridge != nil {
		if collab := s.Bridge.Collab(); collab != nil {
			for _, cs := range collab.Connectors {
				statusByID[cs.Id] = cs
			}
		}
	}

	wxStatus := statusByID[protocol.ConnectorIDWeixin]
	if wxStatus.Id == "" {
		wxStatus = protocol.ConnectorStatus{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStateOff}
	}
	wxID := string(protocol.ConnectorIDWeixin)
	wxBusy := pg.isConnectorBusy(wxID)
	wxTagLabel, wxTagTone := connectorStateTag(wxStatus.State)

	myui.Column().Label("settings-connectors").Style(style.Gap(14)).Children(func() {
		// Dedicated WeChat (weixin) iLink QR card
		settingsCard(p, func() {
			myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(locales.SettingsWechat()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
					components.Tag(wxTagLabel, wxTagTone, p)
				})

				if wxStatus.Error != "" {
					myui.Text(wxStatus.Error).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Berry),
					)
				}

				switch wxStatus.State {
				case protocol.ConnectorStateWaiting, protocol.ConnectorStateScanned, protocol.ConnectorStateVerify:
					qrBmp := pg.cachedQRBitmap(wxStatus.Qr)
					myui.Row().Style(style.Width(style.Percent(100)), style.Gap(16), style.Align(style.Start)).Children(func() {
						myui.Box().
							Style(
								style.Width(196),
								style.Height(196),
								style.Padding(10),
								style.Radius(components.DefaultRadii.LG),
								style.Background(style.RGB(255, 255, 255)),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.NoShrink(true),
							).
							Children(func() {
								if qrBmp != nil {
									myui.Image(func() myui.ImageSource { return qrBmp }).
										Fit(myui.Contain).
										Style(style.Width(176), style.Height(176)).
										Label("connector-qr-weixin")
								} else {
									myui.Text(locales.SettingsWeixinGettingQr()).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.TextColor(style.RGB(0x2F, 0x2C, 0x28)),
									)
								}
							})

						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(10)).Children(func() {
							prompt := locales.SettingsWeixinScanPrompt()
							switch wxStatus.State {
							case protocol.ConnectorStateScanned:
								prompt = locales.SettingsWeixinScannedPrompt()
							case protocol.ConnectorStateVerify:
								prompt = locales.SettingsWeixinVerifyPrompt()
							}
							myui.Text(prompt).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Ink),
							)

							if wxStatus.State == protocol.ConnectorStateVerify {
								myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									codeIn := myui.TextInput(ex.connectorVerifyCode)
									codeIn.Placeholder(locales.SettingsCode())
									codeIn.Style(style.Width(120), style.Height(28), style.FontSize(12))
									components.ActionButton(locales.SettingsVerify(), components.ButtonPrimary, p).
										Label("connector-verify-weixin").
										Disabled(wxBusy).
										OnClick(func() {
											_ = pg.ConnectorVerify(s, wxID, ex.connectorVerifyCode.Get())
										})
								})
							}

							myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
								if wxStatus.Qr != "" {
									qrText := wxStatus.Qr
									components.ActionButton(locales.SettingsWeixinCopyLink(), components.ButtonSecondary, p).
										Label("connector-copy-qr-weixin").
										OnClick(func() {
											platform.ClipboardWrite(qrText)
											pg.setSettingsNotice(s, nil, locales.SettingsWeixinCopyLink())
										})
								}
								components.ActionButtonWithIcon("refresh", locales.SettingsWeixinRefreshQr(), components.ButtonSecondary, p).
									Label("connector-refresh-weixin").
									Disabled(wxBusy).
									OnClick(func() {
										_ = pg.ConnectorLoginWithForce(s, wxID, "", "", true)
									})
								components.ActionButton(locales.SettingsWeixinCancel(), components.ButtonGhost, p).
									Label("connector-logout-weixin").
									Disabled(wxBusy).
									OnClick(func() {
										_ = pg.ConnectorLogout(s, wxID)
									})
							})
						})
					})

				case protocol.ConnectorStateConnected, protocol.ConnectorStatePaused:
					userText := "-"
					if wxStatus.User != nil && *wxStatus.User != "" {
						userText = *wxStatus.User
					}
					chName := "general"
					if wxStatus.Channel != nil && *wxStatus.Channel != "" {
						chName = *wxStatus.Channel
					}
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(12),
							style.Gap(6),
							style.Radius(components.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(locales.SettingsWeixinAccount()+": "+userText).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.TextColor(p.Ink),
							)
							myui.Text(locales.SettingsWeixinBoundChannel()+": #"+chName).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.TextColor(p.Muted),
							)
							pg.renderConnectorPendingRow(s, p, wxID, wxStatus.Pending, wxBusy)
							pg.renderConnectorPendingReason(s, p, wxStatus)
						})

					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						chIn := myui.TextInput(ex.connectorChannelID)
						chIn.Placeholder("general")
						chIn.Style(style.Width(140), style.Height(28), style.FontSize(12))
						components.ActionButton(locales.SettingsBindChannel(), components.ButtonSecondary, p).
							Label("connector-channel-weixin").
							Disabled(wxBusy).
							OnClick(func() {
								_ = pg.ConnectorSetChannel(s, wxID, ex.connectorChannelID.Get())
							})
						if wxStatus.State == protocol.ConnectorStatePaused {
							components.ActionButton(locales.SettingsWeixinReconnect(), components.ButtonPrimary, p).
								Label("connector-login-weixin").
								Disabled(wxBusy).
								OnClick(func() {
									_ = pg.ConnectorLoginWithForce(s, wxID, "", "", true)
								})
						}
						components.ActionButton(locales.SettingsLogout(), components.ButtonGhost, p).
							Label("connector-logout-weixin").
							Disabled(wxBusy).
							OnClick(func() {
								_ = pg.ConnectorLogout(s, wxID)
							})
					})

				default:
					myui.Text(locales.SettingsWeixinIntro()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Muted),
					)
					if pg.effectiveConnectorPending(s, wxID, wxStatus.Pending) > 0 || pg.hasLocalClearOverride(s, wxID) {
						pg.renderConnectorPendingRow(s, p, wxID, wxStatus.Pending, wxBusy)
						pg.renderConnectorPendingReason(s, p, wxStatus)
					}
					myui.Row().Style(style.Gap(8)).Children(func() {
						components.ActionButton(locales.SettingsWeixinScanLogin(), components.ButtonPrimary, p).
							Label("connector-login-weixin").
							Disabled(wxBusy).
							OnClick(func() {
								_ = pg.ConnectorLogin(s, wxID, "", "")
							})
					})
				}
			})
		})

		// Feishu & QQ bot connector card (progressive disclosure by lifecycle stage)
		pg.renderExternalConnectorsCard(s, p, ex, statusByID, notice)

		pg.renderConnectorOutboxPolicyCard(s, p, statusByID)
	})
}

func (pg *Page) renderGitHubSettingsPanel(s *shell.Shell, p components.Palette) {
	ex := pg.extra
	pg.extraMu.Lock()
	ghSummary := ex.githubSummary
	pg.extraMu.Unlock()
	myui.Column().Label("settings-github-panel").Style(style.Gap(14)).Children(func() {
		settingsCard(p, func() {
			myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
				settingsSectionTitle(p, "GitHub CLI & PR Sync", locales.SettingsRefreshLocalGhAuthentication())
				components.ActionButtonWithIcon("refresh", locales.SettingsRefreshGithub(), components.ButtonSecondary, p).Label("settings-github-refresh").OnClick(func() {
					_ = pg.RefreshGitHubStatus(s)
				})
				if ghSummary != "" {
					myui.Text(ghSummary).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Accent))
				}
			})
		})
	})
}
