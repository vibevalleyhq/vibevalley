package mobile

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// renderPairing draws the workstation pairing & status screen inside /pairing or the pairing sheet.
func (a *App) renderPairing(p design.Palette) {
	design.ScrollContainer(p, func() {
		myui.Column().
			Label("mobile-pairing-screen").
			Style(
				style.Width(style.Fill),
				style.Padding(16),
				style.Gap(14),
			).
			Children(func() {
				myui.Dynamic(func() {
					conn := a.Store.ConnStatus.Get()
					srvName := a.ServerName.Get()
					remURL := a.Bridge.RemoteURL()

					if conn == bridge.ConnFailed && srvName != "" {
						ActionButton(locales.MobileReconnectAction(), design.ButtonSecondary, p).Disabled(a.PairingBusy).OnClick(a.Reconnect)
					}
					if conn == bridge.ConnReady {
						Card("mobile-connected-card", p, func() {
							design.Text(locales.MobileConnectedTo(), design.RoleMuted, p, style.TextColor(p.OkInk))
							hostLabel := srvName
							if hostLabel == "" {
								hostLabel = remURL
							}
							design.Text(hostLabel, design.RoleTitle, p)
							if remURL != "" {
								design.Text(remURL, design.RoleCode, p, style.TextColor(p.Muted))
							}

							myui.Row().Style(style.Gap(8), style.Wrap(true), style.PaddingTop(4)).Children(func() {
								ActionButton(locales.MobileReconnectAction(), design.ButtonSecondary, p).
									Key("mobile-reconnect-btn").Disabled(a.PairingBusy).
									OnClick(a.Reconnect)
								ActionButton(locales.MobileDisconnectAction(), design.ButtonSecondary, p).
									Key("mobile-disconnect-btn").Disabled(a.PairingBusy).
									OnClick(func() {
										a.Disconnect()
									})
							})
						})
					}
				})

				Card("mobile-pair-form-card", p, func() {
					design.Text(locales.MobilePairTitle(), design.RoleTitle, p)
					design.Text(locales.MobilePairInstructions(), design.RoleBody, p, style.TextColor(p.Muted))

					fieldLabel(locales.MobilePairServerUrl(), p)
					TextField(a.PairServerURL, locales.MobilePairAddressHint(), p).
						Keyboard(myui.KeyboardURL).
						Capitalize(myui.CapitalizeNone).
						Autocorrect(false).
						Key("mobile-pair-url-input").Label(locales.MobilePairServerUrl())

					fieldLabel(locales.MobilePairCode(), p)
					TextField(a.PairCode, "AB23CD", p).
						Capitalize(myui.CapitalizeCharacters).
						Autocorrect(false).
						Key("mobile-pair-code-input").Label(locales.MobilePairCode())

					fieldLabel(locales.MobilePairDeviceName(), p)
					TextField(a.PairDeviceName, "iPhone Duo", p).
						Key("mobile-pair-device-input").Label(locales.MobilePairDeviceName())

					myui.Dynamic(func() {
						notice := a.PairingNotice.Get()
						if notice != "" {
							design.Text(notice, design.RoleMuted, p, style.TextColor(p.Berry))
						}
					})

					myui.Dynamic(func() {
						busy := a.PairingBusy.Get()
						btn := ActionButton(locales.MobilePairAction(), design.ButtonPrimary, p).
							Key("mobile-pair-submit").
							Disabled(func() bool {
								return busy || strings.TrimSpace(a.PairServerURL.Get()) == "" || len(strings.TrimSpace(a.PairCode.Get())) != 6
							})
						btn.OnClick(func() {
							a.RedeemPairCodeAsync(
								a.PairServerURL.Peek(),
								a.PairCode.Peek(),
								a.PairDeviceName.Peek(),
							)
						})
					})
				})

				Card("mobile-direct-token-card", p, func() {
					fieldLabel(locales.MobileDirectTokenLabel(), p)
					TextField(a.DirectToken, "vv_dev_...", p).Password(true).
						Capitalize(myui.CapitalizeNone).
						Autocorrect(false).
						Key("mobile-direct-token-input").Label(locales.MobileDirectTokenLabel())

					ActionButton(locales.MobileDirectConnectAction(), design.ButtonSecondary, p).
						Key("mobile-direct-connect-submit").Disabled(func() bool {
						return a.PairingBusy.Get() || strings.TrimSpace(a.DirectToken.Get()) == "" || strings.TrimSpace(a.PairServerURL.Get()) == ""
					}).
						OnClick(func() {
							urlStr := strings.TrimSpace(a.PairServerURL.Peek())
							tok := strings.TrimSpace(a.DirectToken.Peek())
							if urlStr != "" && tok != "" {
								a.ConnectWithTokenAsync(urlStr, tok, "")
							}
						})
				})

				Card("mobile-preferences-card", p, func() {
					myui.Dynamic(func() {
						isDark := a.Store.Dark.Get()
						loc := a.Store.Locale.Get()
						myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
							themeLabel := locales.MobileDarkMode()
							if isDark {
								themeLabel = locales.MobileLightMode()
							}
							ActionButton(themeLabel, design.ButtonSecondary, p).
								Key("mobile-toggle-theme").
								OnClick(func() {
									a.ToggleTheme()
								})
							nextLoc := protocol.LocaleEn
							if loc != protocol.LocaleEn {
								nextLoc = protocol.LocaleZh
							}
							nextTag := "zh-Hans"
							if nextLoc == protocol.LocaleEn {
								nextTag = "en"
							}
							langLabel := locales.In(nextTag).MobileLanguageName()
							ActionButton(langLabel, design.ButtonSecondary, p).
								Key("mobile-toggle-locale").
								OnClick(func() {
									a.SetLocale(nextLoc)
								})
						})
					})
				})
			})
	})
}

func fieldLabel(text string, p design.Palette) {
	design.Text(text, design.RoleMuted, p)
}
