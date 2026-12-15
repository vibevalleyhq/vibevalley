package settings

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type remoteAccess struct {
	status      protocol.RemoteStatus
	pair        protocol.RemotePairCode
	busy        bool
	notice      string
	failed      bool
	retryToggle bool
}

// Serialize refresh, pairing and revoke so a late reply cannot overwrite a newer choice.
func (pg *Page) beginRemote(s *shell.Shell) bool {
	if s == nil || s.Bridge == nil {
		return false
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()
	if pg.remote.busy {
		return false
	}
	pg.remote.busy = true
	pg.remote.retryToggle = false
	pg.remote.notice = ""
	return true
}

func (pg *Page) finishRemote(s *shell.Shell, err error, update func(*remoteAccess), msg string) {
	pg.mu.Lock()
	r := &pg.remote
	r.busy = false
	r.failed = err != nil
	if err != nil {
		r.notice = tr(isZhLocale(s), "Request failed. Check the connection and retry.", "操作未确认，请检查连接后重试。")
	} else {
		update(r)
		r.notice = msg
	}
	pg.mu.Unlock()
	s.Bump()
}

func (pg *Page) requestRemoteStatus(s *shell.Shell, op protocol.EndpointId, req any) {
	if !pg.beginRemote(s) {
		return
	}
	shell.CallRPCAsync(s, "remote-status", 10*time.Second, op, req, func(status *protocol.RemoteStatus, err error) {
		if status == nil || (op == protocol.EndpointRemoteEnable && !status.Enabled) || (op == protocol.EndpointRemoteDisable && status.Enabled) {
			err = errors.New("remote state unconfirmed")
		}
		if err != nil && (op == protocol.EndpointRemoteEnable || op == protocol.EndpointRemoteDisable) {
			pg.mu.Lock()
			pg.remote.retryToggle = true
			pg.mu.Unlock()
		}
		pg.finishRemote(s, err, func(r *remoteAccess) {
			r.status = *status
			if !status.Enabled {
				r.pair = protocol.RemotePairCode{}
			}
		}, "")
	})
}

func (pg *Page) RefreshRemoteStatus(s *shell.Shell) {
	pg.requestRemoteStatus(s, protocol.EndpointRemoteStatus, nil)
}

func (pg *Page) EnableRemotePairing(s *shell.Shell, allowLAN bool) {
	pg.requestRemoteStatus(s, protocol.EndpointRemoteEnable, protocol.RemoteEnableRequest{AllowLan: &allowLAN})
}

func (pg *Page) DisableRemotePairing(s *shell.Shell) {
	pg.requestRemoteStatus(s, protocol.EndpointRemoteDisable, nil)
}

func (pg *Page) CreateRemotePairCode(s *shell.Shell) {
	if !pg.beginRemote(s) {
		return
	}
	shell.CallRPCAsync(s, "remote-pair", 10*time.Second, protocol.EndpointRemotePairCreate, nil, func(code protocol.RemotePairCode, err error) {
		if strings.TrimSpace(code.Code) == "" || code.ExpiresAt <= time.Now().UnixMilli() {
			err = errors.New("invalid pairing code")
		}
		pg.finishRemote(s, err, func(r *remoteAccess) { r.pair = code }, "")
	})
}

func (pg *Page) RevokeRemoteDevice(s *shell.Shell, deviceID string) {
	if strings.TrimSpace(deviceID) == "" || !pg.beginRemote(s) {
		return
	}
	s.RunRPCAsync("remote-revoke", 10*time.Second, protocol.EndpointRemoteDeviceRevoke.Op(), protocol.RemoteDeviceRevokeRequest{Id: deviceID}, func(_ bridge.CallReply, err error) {
		pg.finishRemote(s, err, func(r *remoteAccess) {
			r.status.Devices = slices.DeleteFunc(r.status.Devices, func(device protocol.RemoteDeviceSummary) bool { return device.Id == deviceID })
		}, tr(isZhLocale(s), "Device revoked.", "已吊销设备。"))
	})
}

func remoteTokenField(p design.Palette, zh bool, token *myui.Signal[string]) {
	show := myui.NewSignal(false)
	myui.Row().Style(style.Align(style.Center), style.Gap(8)).OnFocusLeave(func() { show.Set(false) }).Children(func() {
		in := design.TextField(token, "vv_...", p).Password(func() bool { return !show.Get() })
		in.Label("remote-token").Style(style.MinWidth(0), style.Grow(1), style.Basis(0))
		myui.Dynamic(func() {
			label := tr(zh, "Show", "查看")
			if show.Get() {
				label = tr(zh, "Hide", "隐藏")
			}
			design.ActionButton(label, design.ButtonSecondary, p).Label("remote-reveal").OnClick(func() {
				show.Set(!show.Peek())
				in.Focus()
			})
		})
	})
}

func (pg *Page) renderRemoteAccess(s *shell.Shell, p design.Palette) {
	pg.mu.RLock()
	r := pg.remote
	pg.mu.RUnlock()
	zh := isZhLocale(s)
	now := time.Now()
	myui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.Wrap(true)).Children(func() {
		btn := tr(zh, "Enable remote access", "启用远程访问")
		if r.status.Enabled {
			btn = tr(zh, "Disable remote access", "关闭远程访问")
		}
		if r.retryToggle {
			if r.status.Enabled {
				btn = tr(zh, "Retry disabling access", "重试关闭远程访问")
			} else {
				btn = tr(zh, "Retry enabling access", "重试启用远程访问")
			}
		}
		design.ActionButton(btn, design.ButtonSecondary, p).Label("remote-toggle").Disabled(r.busy).OnClick(func() {
			if r.status.Enabled {
				pg.DisableRemotePairing(s)
			} else {
				pg.EnableRemotePairing(s, true)
			}
		})
		design.ActionButton(locales.SettingsRefreshStatus(), design.ButtonGhost, p).Label("remote-refresh-status").Disabled(r.busy).OnClick(func() { pg.RefreshRemoteStatus(s) })
		if r.busy {
			design.Spinner(14, p.Muted)
		}
	})
	if r.status.Enabled && r.status.Url != nil {
		design.Text(*r.status.Url, design.RoleCode, p)
	}
	myui.Row().Style(style.Padding(12), style.Gap(12), style.Radius(design.DefaultRadii.LG), style.Background(p.Side), style.Wrap(true), style.Align(style.Center)).Children(func() {
		code := tr(zh, "Not generated yet", "尚未生成")
		if r.pair.Code != "" && r.pair.ExpiresAt > now.UnixMilli() {
			exp := time.UnixMilli(r.pair.ExpiresAt)
			code = r.pair.Code + tr(zh, " · Expires ", " · 有效期至 ") + exp.Format("01-02 15:04:05")
			myui.OnCleanup(myui.Current().After(exp.Sub(now), func() {
				pg.mu.Lock()
				if pg.remote.pair.Code == r.pair.Code && pg.remote.pair.ExpiresAt == r.pair.ExpiresAt {
					pg.remote.pair = protocol.RemotePairCode{}
				}
				pg.mu.Unlock()
				s.Bump()
			}))
		}
		design.Text(locales.SettingsPairingCode()+code, design.RoleCode, p, style.Grow(1), style.MinWidth(0))
		design.ActionButton(locales.SettingsNewPairCode(), design.ButtonSecondary, p).Label("remote-create-pair").Disabled(r.busy || !r.status.Enabled).OnClick(func() { pg.CreateRemotePairCode(s) })
	})
	for _, dev := range r.status.Devices {
		if dev.Id == "" || dev.RevokedAt != nil || (dev.ExpiresAt != nil && *dev.ExpiresAt <= now.UnixMilli()) {
			continue
		}
		myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			design.Text(dev.Name+" · "+dev.Id, design.RoleBody, p, style.Grow(1), style.MinWidth(0))
			design.ActionButton(locales.SettingsRevokeDevice(), design.ButtonGhost, p).Label("remote-revoke-" + dev.Id).Disabled(r.busy).OnClick(func() { pg.RevokeRemoteDevice(s, dev.Id) })
		})
	}
	if r.notice != "" {
		color := p.Accent
		if r.failed {
			color = p.Berry
		}
		design.Text(r.notice, design.RoleCaption, p, style.TextColor(color))
	}
}

func (pg *Page) renderRemotePairingPanel(s *shell.Shell, p design.Palette) {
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
						design.Tag(string(s.Bridge.Mode())+" · "+string(status), design.TagToneInfo, p)
					})

					if errMsg != "" {
						design.Text(locales.SettingsLastError()+errMsg, design.RoleMuted, p, style.TextColor(p.Berry))
					}

					pg.renderRemoteAccess(s, p)
					myui.Column().Style(style.Gap(5)).Children(func() {
						design.Text(locales.SettingsRemoteGatewayUrl(), design.RoleMuted, p)
						design.TextField(pg.RemoteURLInput, "http://127.0.0.1:4193", p).Label("remote-url")
					})

					myui.Column().Style(style.Gap(5)).Children(func() {
						design.Text(locales.SettingsBearerToken(), design.RoleMuted, p)
						remoteTokenField(p, isZhLocale(s), pg.RemoteTokenInput)
					})

					myui.Row().Style(style.Gap(8)).Children(func() {
						design.ActionButton(locales.SettingsConnectRemote(), design.ButtonPrimary, p).Label("Connect Remote").OnClick(func() {
							url := strings.TrimSpace(pg.RemoteURLInput.Get())
							tok := strings.TrimSpace(pg.RemoteTokenInput.Get())
							if url != "" {
								if err := s.Bridge.AttachRemote(context.Background(), url, tok); err != nil {
									s.NotifyError(locales.SettingsConnectRemote(), err)
								}
								s.Bump()
							}
						})
						design.ActionButton(locales.SettingsSwitchToEmbedded(), design.ButtonSecondary, p).OnClick(func() {
							s.Bridge.Close()
							s.Bridge.SetStatus(bridge.ConnReady, "")
							s.Bump()
						})
					})
				})
			})
		})
}

func (pg *Page) renderUpdatesPanel(s *shell.Shell, p design.Palette) {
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
							style.Radius(design.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							design.Text(locales.SettingsCurrentVersion()+st.CurrentVersion, design.RoleCode, p)
							design.Text(locales.SettingsPhase()+string(st.Phase), design.RoleCode, p, style.TextColor(p.Muted))
							design.Text(locales.SettingsUpdateFeed()+feedLabel, design.RoleCode, p, style.TextColor(p.Muted))
							myui.Textf("Platform: %s/%s (CGO_ENABLED=0)", caps.GOOS, caps.GOARCH).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
							design.Text("Home Dir: "+caps.HomeDir, design.RoleCode, p, style.TextColor(p.Muted))
							if st.BundlePath != "" {
								design.Text("Bundle: "+st.BundlePath, design.RoleCode, p, style.TextColor(p.Muted))
							}
							if st.NextVersion != "" {
								design.Text(locales.SettingsAvailable()+st.NextVersion, design.RoleCode, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Accent))
							}
						})

					switch st.Phase {
					case updater.UpdateChecking:
						design.Text(locales.SettingsUpdateChecking(), design.RoleMuted, p)

					case updater.UpdateDownloading:
						myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
							myui.Textf("%s %d%% (%s / %s)",
								locales.SettingsUpdateDownloading(),
								st.Percent,
								design.FormatHumanBytes(st.DownloadedBytes),
								design.FormatHumanBytes(st.TotalBytes),
							).Style(design.FontMono(), style.FontSize(12), style.TextColor(p.Ink))
							myui.Box().
								Style(
									style.Width(style.Percent(100)),
									style.Height(6),
									style.Radius(design.DefaultRadii.SM),
									style.Background(p.Side),
								).
								Children(func() {
									myui.Box().Style(
										style.Width(style.Percent(float32(st.Percent))),
										style.Height(6),
										style.Radius(design.DefaultRadii.SM),
										style.Background(p.Accent),
									)
								})
						})

					case updater.UpdateVerifying:
						design.Text(locales.SettingsUpdateVerifying(), design.RoleMuted, p)

					case updater.UpdateInstalling:
						design.Text(locales.SettingsUpdateInstalling(), design.RoleMuted, p, style.TextColor(p.Accent))

					case updater.UpdateReady:
						design.Text(locales.SettingsUpdateReadyHint(), design.RoleMuted, p, style.TextColor(p.Accent))
						if len(st.Notes) > 0 {
							myui.Column().
								Style(
									style.Padding(10),
									style.Gap(4),
									style.Radius(design.DefaultRadii.LG),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
								).
								Children(func() {
									design.Text(locales.SettingsUpdateNotes(), design.RoleHeading, p)
									limit := min(len(st.Notes), 8)
									for i := range limit {
										myui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
											myui.Box().Style(style.PaddingTop(3), style.NoShrink(true)).Children(func() {
												design.Icon("check", 11, p.Muted)
											})
											design.Text(st.Notes[i], design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
										})
									}
								})
						}

					case updater.UpdateManual:
						detail := locales.SettingsUpdateManualHint()
						if st.ManualReason != "" {
							detail = fmt.Sprintf("%s (%s)", detail, st.ManualReason)
						}
						design.Text(detail, design.RoleMuted, p, style.TextColor(p.WarnInk))

					case updater.UpdateError:
						errMsg := st.ErrorMessage
						if errMsg == "" {
							errMsg = "update check failed"
						}
						design.Text(errMsg, design.RoleCode, p, style.TextColor(p.Berry))

					case updater.UpdateIdle:
						if st.CheckedAt > 0 {
							design.Text(locales.SettingsUpdateUpToDate(), design.RoleMuted, p)
						}
					}

					pg.renderUpdateChangelogHighlight(s, p, st)

					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						if st.Phase == updater.UpdateReady {
							design.ActionButtonWithIcon("refresh", locales.SettingsUpdateRestartInstall(), design.ButtonPrimary, p).Label("Restart to Update").OnClick(func() {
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
							design.ActionButtonWithIcon("refresh", locales.SettingsCheckForUpdates(), design.ButtonPrimary, p).Label("Check for Updates").OnClick(func() {
								s.CheckForUpdates()
								s.Bump()
							})
						}
						pg.renderUpdateChangelogButton(s, p, st)
					})
				})
			})
			pg.renderVersionCLIExtras(s, p)
		})
}

func detectReleaseChannel(st updater.UpdateSnapshot, zh bool) (string, design.TagTone, string, design.TagTone) {
	isAlpha := strings.Contains(strings.ToLower(st.CurrentVersion), "alpha") || strings.Contains(strings.ToLower(st.BundlePath), "alpha")
	chLbl, chTone := design.PickLocale(zh, "Stable 正式通道", "Stable Channel"), design.TagToneOk
	if isAlpha {
		chLbl, chTone = design.PickLocale(zh, "Alpha 预览通道", "Alpha Channel"), design.TagToneWait
	}
	switch {
	case strings.HasPrefix(st.FeedURL, "file://"):
		return chLbl, chTone, design.PickLocale(zh, "本地 Feed (file://)", "Local Feed"), design.TagToneInfo
	case strings.HasPrefix(st.FeedURL, "http://") || strings.HasPrefix(st.FeedURL, "https://"):
		return chLbl, chTone, design.PickLocale(zh, "远程 Feed 已就绪", "Remote Feed Active"), design.TagToneOk
	default:
		return chLbl, chTone, design.PickLocale(zh, "本地 Feed 未配置", "Feed Unconfigured"), design.TagToneNeutral
	}
}

func (pg *Page) renderUpdateEnvBadges(s *shell.Shell, p design.Palette, st updater.UpdateSnapshot) {
	chLbl, chTone, feedLbl, feedTone := detectReleaseChannel(st, isZhLocale(s))
	ver := st.CurrentVersion
	if ver == "" {
		ver = "dev"
	}
	myui.Row().Label("settings-update-env-badges").
		Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).
		Children(func() {
			design.Tag(chLbl, chTone, p)
			design.Tag("v"+ver, design.TagToneNeutral, p)
			design.Tag(feedLbl, feedTone, p)
		})
}

func (pg *Page) renderUpdateChangelogButton(s *shell.Shell, p design.Palette, _ updater.UpdateSnapshot) {
	ux := pg.ux
	pg.uxMu.Lock()
	open := ux.updateNotesHighlighted
	pg.uxMu.Unlock()
	lbl := design.PickLocale(isZhLocale(s), "查看变更", "View Changes")
	if open {
		lbl = design.PickLocale(isZhLocale(s), "收起变更", "Hide Changes")
	}
	design.ActionButtonWithIcon("info", lbl, design.ButtonSecondary, p).Label("settings-update-view-notes").OnClick(func() {
		pg.uxMu.Lock()
		ux.updateNotesHighlighted = !ux.updateNotesHighlighted
		pg.uxMu.Unlock()
		s.Bump()
	})
}

func (pg *Page) renderUpdateChangelogHighlight(s *shell.Shell, p design.Palette, st updater.UpdateSnapshot) {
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
			design.PickLocale(zh, "已启用当前通道环境识别与本地 Feed 状态校验", "Environment-aware release channel and local feed status detection"),
			design.PickLocale(zh, "支持原生 SHA-512 校验与断点续传原子热更新", "SHA-512 verified atomic self-update with range resume"),
		}
	}
	myui.Column().Label("settings-update-notes-highlighted").
		Style(style.Width(style.Percent(100)), style.Padding(12), style.Gap(6), style.Radius(design.DefaultRadii.LG),
			style.Background(p.Selected), style.BorderWidth(1, 1, 1, 3), style.BorderColor(p.Accent)).
		Children(func() {
			design.Text(design.PickLocale(zh, "本次修复与变更要点", "Highlighted Fix Notes"), design.RoleHeading, p)
			for _, note := range notes {
				myui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
					myui.Box().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() { design.Icon("check", 11.5, p.Accent) })
					design.Text(note, design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0))
				})
			}
		})
}
