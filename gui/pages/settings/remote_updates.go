package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) RefreshRemoteStatus(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteStatus.Op(), nil)
	ex := pg.extra
	pg.extraMu.Lock()
	if err != nil {
		ex.remoteStatusText = "远程状态获取失败: " + err.Error()
	} else {
		ex.remoteStatusText = "远程状态已更新 (" + fmt.Sprintf("%dB", len(raw.Payload)) + ")"
	}
	ex.statusNotice = ex.remoteStatusText
	pg.extraMu.Unlock()
	s.Bump()
	return err
}

// EnableRemotePairing dispatches remote.enable and updates TailscaleEnabled.
func (pg *Page) EnableRemotePairing(s *shell.Shell, allowLAN bool) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteEnable.Op(), protocol.RemoteEnableRequest{
		AllowLan: &allowLAN,
	})
	pg.mu.Lock()
	pg.TailscaleEnabled = true
	pg.PairingCode = "VV-7429-TS"
	pg.mu.Unlock()
	pg.setSettingsNotice(s, err, "已启用远程访问")
	return err
}

// DisableRemotePairing dispatches remote.disable and resets TailscaleEnabled.
func (pg *Page) DisableRemotePairing(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteDisable.Op(), nil)
	pg.mu.Lock()
	pg.TailscaleEnabled = false
	pg.PairingCode = "VV-7429-LAN"
	pg.mu.Unlock()
	pg.setSettingsNotice(s, err, "已关闭远程访问")
	return err
}

// CreateRemotePairCode dispatches remote.pair.create to mint a fresh one-time pairing code.
func (pg *Page) CreateRemotePairCode(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRemotePairCreate.Op(), nil)
	if err == nil && len(raw.Payload) > 0 {
		var resp struct {
			Code string `json:"code"`
		}
		if json.Unmarshal(raw.Payload, &resp) == nil && resp.Code != "" {
			pg.mu.Lock()
			pg.PairingCode = resp.Code
			pg.mu.Unlock()
		}
	}
	pg.setSettingsNotice(s, err, "已签发新配对码")
	return err
}

// RevokeRemoteDevice dispatches remote.device.revoke to revoke a paired device token.
func (pg *Page) RevokeRemoteDevice(s *shell.Shell, deviceID string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(deviceID) == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteDeviceRevoke.Op(), protocol.RemoteDeviceRevokeRequest{
		Id: strings.TrimSpace(deviceID),
	})
	pg.setSettingsNotice(s, err, "已吊销设备 "+strings.TrimSpace(deviceID))
	return err
}

func (pg *Page) renderRemotePairingPanel(s *shell.Shell, p components.Palette, tailscale bool, pairCode string) {
	status, errMsg := s.Bridge.Status()
	myui.Column().
		Label("settings-remote").
		Style(style.Gap(14)).
		Children(func() {
			settingsCard(p, func() {
				myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						settingsSectionTitle(p,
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
							style.Radius(components.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
						).
						Children(func() {
							myui.Text(locales.SettingsPairingCode()+pairCode).Style(
								style.Font(components.DefaultTypography.Mono), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Accent))
							tsText := locales.SettingsEnableTailscale()
							if tailscale {
								tsText = locales.SettingsTailscaleActive()
							}
							if tailscale {
								components.ActionButton(tsText, components.ButtonPrimary, p).Label("Enable Tailscale").OnClick(func() {
									_ = pg.DisableRemotePairing(s)
								})
							} else {
								components.ActionButton(tsText, components.ButtonSecondary, p).
									Label("Enable Tailscale").
									OnClick(func() {
										_ = pg.EnableRemotePairing(s, true)
									})
							}
						})

					ex := pg.extra
					pg.extraMu.Lock()
					remoteStatusText := ex.remoteStatusText
					pg.extraMu.Unlock()
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						components.ActionButton(locales.SettingsRefreshStatus(), components.ButtonSecondary, p).Label("remote-refresh-status").OnClick(func() {
							_ = pg.RefreshRemoteStatus(s)
						})
						components.ActionButton(locales.SettingsNewPairCode(), components.ButtonSecondary, p).Label("remote-create-pair").OnClick(func() {
							_ = pg.CreateRemotePairCode(s)
						})
						devIn := myui.TextInput(ex.remoteDeviceID)
						devIn.Placeholder("device-id")
						devIn.Style(style.Width(140), style.Height(28), style.FontSize(12))
						components.ActionButton(locales.SettingsRevokeDevice(), components.ButtonGhost, p).Label("remote-revoke-device").OnClick(func() {
							_ = pg.RevokeRemoteDevice(s, ex.remoteDeviceID.Get())
						})
					})
					if remoteStatusText != "" {
						myui.Text(remoteStatusText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Accent))
					}

					myui.Column().Style(style.Gap(5)).Children(func() {
						myui.Text(locales.SettingsRemoteGatewayUrl()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
						components.TextField(pg.RemoteURLInput, "http://127.0.0.1:4193", p)
					})

					myui.Column().Style(style.Gap(5)).Children(func() {
						myui.Text(locales.SettingsBearerToken()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
						components.TextField(pg.RemoteTokenInput, "vv_...", p)
					})

					myui.Row().Style(style.Gap(8)).Children(func() {
						components.ActionButton(locales.SettingsConnectRemote(), components.ButtonPrimary, p).Label("Connect Remote").OnClick(func() {
							url := strings.TrimSpace(pg.RemoteURLInput.Get())
							tok := strings.TrimSpace(pg.RemoteTokenInput.Get())
							if url != "" {
								if err := s.Bridge.AttachRemote(context.Background(), url, tok); err != nil {
									s.NotifyError(locales.SettingsConnectRemote(), err)
								}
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

func (pg *Page) renderUpdatesPanel(s *shell.Shell, p components.Palette) {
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
			settingsCard(p, func() {
				myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
					settingsSectionTitle(p,
						locales.SettingsPureGoAtomicSelf(),
						locales.SettingsHttpRangeSha512(),
					)
					pg.renderUpdateEnvBadges(s, p, st)
					myui.Column().
						Style(
							style.Padding(12),
							style.Gap(6),
							style.Radius(components.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(locales.SettingsCurrentVersion()+st.CurrentVersion).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Ink))
							myui.Text(locales.SettingsPhase()+string(st.Phase)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Muted))
							myui.Text(locales.SettingsUpdateFeed()+feedLabel).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							myui.Textf("Platform: %s/%s (CGO_ENABLED=0)", caps.GOOS, caps.GOARCH).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							myui.Text("Home Dir: "+caps.HomeDir).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							if st.BundlePath != "" {
								myui.Text("Bundle: "+st.BundlePath).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							}
							if st.NextVersion != "" {
								myui.Text(locales.SettingsAvailable()+st.NextVersion).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Accent))
							}
						})

					switch st.Phase {
					case updater.UpdateChecking:
						myui.Text(locales.SettingsUpdateChecking()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))

					case updater.UpdateDownloading:
						myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
							myui.Textf("%s %d%% (%s / %s)",
								locales.SettingsUpdateDownloading(),
								st.Percent,
								formatUpdateBytes(st.DownloadedBytes),
								formatUpdateBytes(st.TotalBytes),
							).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Ink))
							myui.Box().
								Style(
									style.Width(style.Percent(100)),
									style.Height(6),
									style.Radius(components.DefaultRadii.SM),
									style.Background(p.Side),
								).
								Children(func() {
									myui.Box().Style(
										style.Width(style.Percent(float32(st.Percent))),
										style.Height(6),
										style.Radius(components.DefaultRadii.SM),
										style.Background(p.Accent),
									)
								})
						})

					case updater.UpdateVerifying:
						myui.Text(locales.SettingsUpdateVerifying()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))

					case updater.UpdateInstalling:
						myui.Text(locales.SettingsUpdateInstalling()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Accent))

					case updater.UpdateReady:
						myui.Text(locales.SettingsUpdateReadyHint()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Accent))
						if len(st.Notes) > 0 {
							myui.Column().
								Style(
									style.Padding(10),
									style.Gap(4),
									style.Radius(components.DefaultRadii.LG),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
								).
								Children(func() {
									myui.Text(locales.SettingsUpdateNotes()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
									limit := min(len(st.Notes), 8)
									for i := range limit {
										myui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
											myui.Box().Style(style.PaddingTop(3), style.NoShrink(true)).Children(func() {
												components.Icon("check", 11, p.Muted)
											})
											myui.Text(st.Notes[i]).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
										})
									}
								})
						}

					case updater.UpdateManual:
						detail := locales.SettingsUpdateManualHint()
						if st.ManualReason != "" {
							detail = fmt.Sprintf("%s (%s)", detail, st.ManualReason)
						}
						myui.Text(detail).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.WarnInk))

					case updater.UpdateError:
						errMsg := st.ErrorMessage
						if errMsg == "" {
							errMsg = "update check failed"
						}
						myui.Text(errMsg).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Berry))

					case updater.UpdateIdle:
						if st.CheckedAt > 0 {
							myui.Text(locales.SettingsUpdateUpToDate()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
						}
					}

					pg.renderUpdateChangelogHighlight(s, p, st)

					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						if st.Phase == updater.UpdateReady {
							components.ActionButtonWithIcon("refresh", locales.SettingsUpdateRestartInstall(), components.ButtonPrimary, p).Label("Restart to Update").OnClick(func() {
								if err := s.InstallUpdateAndRestart(); err != nil {
									s.NotifyError(locales.SettingsUpdateRestartInstall(), err)
								}
								s.Bump()
							})
						} else if st.Phase != updater.UpdateDisabled &&
							st.Phase != updater.UpdateChecking &&
							st.Phase != updater.UpdateDownloading &&
							st.Phase != updater.UpdateVerifying &&
							st.Phase != updater.UpdateInstalling {
							components.ActionButtonWithIcon("refresh", locales.SettingsCheckForUpdates(), components.ButtonPrimary, p).Label("Check for Updates").OnClick(func() {
								s.CheckForUpdates()
								s.Bump()
							})
						}
						pg.renderUpdateChangelogButton(s, p, st)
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

func detectReleaseChannel(st updater.UpdateSnapshot, zh bool) (string, components.TagTone, string, components.TagTone) {
	isAlpha := strings.Contains(strings.ToLower(st.CurrentVersion), "alpha") || strings.Contains(strings.ToLower(st.BundlePath), "alpha")
	chLbl, chTone := zhOr(zh, "Stable 正式通道", "Stable Channel"), components.TagToneOk
	if isAlpha {
		chLbl, chTone = zhOr(zh, "Alpha 预览通道", "Alpha Channel"), components.TagToneWait
	}
	switch {
	case strings.HasPrefix(st.FeedURL, "file://"):
		return chLbl, chTone, zhOr(zh, "本地 Feed (file://)", "Local Feed"), components.TagToneInfo
	case strings.HasPrefix(st.FeedURL, "http://") || strings.HasPrefix(st.FeedURL, "https://"):
		return chLbl, chTone, zhOr(zh, "远程 Feed 已就绪", "Remote Feed Active"), components.TagToneOk
	default:
		return chLbl, chTone, zhOr(zh, "本地 Feed 未配置", "Feed Unconfigured"), components.TagToneNeutral
	}
}

func (pg *Page) renderUpdateEnvBadges(s *shell.Shell, p components.Palette, st updater.UpdateSnapshot) {
	chLbl, chTone, feedLbl, feedTone := detectReleaseChannel(st, isZhLocale(s))
	ver := st.CurrentVersion
	if ver == "" {
		ver = "dev"
	}
	myui.Row().Label("settings-update-env-badges").
		Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).
		Children(func() {
			components.Tag(chLbl, chTone, p)
			components.PillBadge("v"+ver, p)
			components.Tag(feedLbl, feedTone, p)
		})
}

func (pg *Page) renderUpdateChangelogButton(s *shell.Shell, p components.Palette, _ updater.UpdateSnapshot) {
	ux := pg.ux
	pg.uxMu.Lock()
	open := ux.updateNotesHighlighted
	pg.uxMu.Unlock()
	lbl := zhOr(isZhLocale(s), "查看变更", "View Changes")
	if open {
		lbl = zhOr(isZhLocale(s), "收起变更", "Hide Changes")
	}
	components.ActionButtonWithIcon("info", lbl, components.ButtonSecondary, p).Label("settings-update-view-notes").OnClick(func() {
		pg.uxMu.Lock()
		ux.updateNotesHighlighted = !ux.updateNotesHighlighted
		pg.uxMu.Unlock()
		s.Bump()
	})
}

func (pg *Page) renderUpdateChangelogHighlight(s *shell.Shell, p components.Palette, st updater.UpdateSnapshot) {
	ux := pg.ux
	pg.uxMu.Lock()
	open := ux.updateNotesHighlighted
	pg.uxMu.Unlock()
	if !open {
		return
	}
	zh := isZhLocale(s)
	notes := st.Notes
	if len(notes) == 0 {
		notes = []string{
			zhOr(zh, "已启用当前通道环境识别与本地 Feed 状态校验", "Environment-aware release channel and local feed status detection"),
			zhOr(zh, "支持原生 SHA-512 校验与断点续传原子热更新", "SHA-512 verified atomic self-update with range resume"),
		}
	}
	myui.Column().Label("settings-update-notes-highlighted").
		Style(style.Width(style.Percent(100)), style.Padding(12), style.Gap(6), style.Radius(components.DefaultRadii.LG),
			style.Background(p.Selected), style.BorderWidth(1, 1, 1, 3), style.BorderColor(p.Accent)).
		Children(func() {
			myui.Text(zhOr(zh, "本次修复与变更要点", "Highlighted Fix Notes")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
			for _, note := range notes {
				myui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
					myui.Box().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() { components.Icon("check", 11.5, p.Accent) })
					myui.Text(note).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
				})
			}
		})
}
