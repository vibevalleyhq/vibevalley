// Package pairing implements VibeValley Mobile's workstation pairing and connection management screen.
package pairing

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

// Render draws the workstation pairing & status screen inside the mobile content pane or bottom sheet.
func Render(s *shell.Shell) {
	p := s.Store.Env.Palette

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
					conn := s.Store.ConnStatus.Get()
					srvName := s.ServerName.Get()
					remURL := s.Store.Bridge.RemoteURL()

					if conn == bridge.ConnFailed && srvName != "" {
						shell.ActionButton(locales.MobileReconnectAction(), design.ButtonSecondary, p).Disabled(s.PairingBusy).OnClick(s.Reconnect)
					}
					if conn == bridge.ConnReady {
						shell.Card("mobile-connected-card", p, func() {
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
								shell.ActionButton(locales.MobileReconnectAction(), design.ButtonSecondary, p).
									Key("mobile-reconnect-btn").Disabled(s.PairingBusy).
									OnClick(s.Reconnect)
								shell.ActionButton(locales.MobileDisconnectAction(), design.ButtonSecondary, p).
									Key("mobile-disconnect-btn").Disabled(s.PairingBusy).
									OnClick(func() {
										s.Disconnect()
									})
							})
						})
					}
				})

				shell.Card("mobile-pair-form-card", p, func() {
					design.Text(locales.MobilePairTitle(), design.RoleTitle, p)
					design.Text(locales.MobilePairInstructions(), design.RoleBody, p, style.TextColor(p.Muted))

					fieldLabel(locales.MobilePairServerUrl(), p)
					shell.TextField(s.PairServerURL, locales.MobilePairAddressHint(), p).
						Keyboard(myui.KeyboardURL).
						Capitalize(myui.CapitalizeNone).
						Autocorrect(false).
						Key("mobile-pair-url-input").Label(locales.MobilePairServerUrl())

					fieldLabel(locales.MobilePairCode(), p)
					shell.TextField(s.PairCode, "AB23CD", p).
						Capitalize(myui.CapitalizeCharacters).
						Autocorrect(false).
						Key("mobile-pair-code-input").Label(locales.MobilePairCode())

					fieldLabel(locales.MobilePairDeviceName(), p)
					shell.TextField(s.PairDeviceName, "iPhone Duo", p).
						Key("mobile-pair-device-input").Label(locales.MobilePairDeviceName())

					myui.Dynamic(func() {
						notice := s.PairingNotice.Get()
						if notice != "" {
							design.Text(notice, design.RoleMuted, p, style.TextColor(p.Berry))
						}
					})

					myui.Dynamic(func() {
						busy := s.PairingBusy.Get()
						btn := shell.ActionButton(locales.MobilePairAction(), design.ButtonPrimary, p).
							Key("mobile-pair-submit").
							Disabled(func() bool {
								return busy || strings.TrimSpace(s.PairServerURL.Get()) == "" || len(strings.TrimSpace(s.PairCode.Get())) != 6
							})
						btn.OnClick(func() {
							s.RedeemPairCodeAsync(
								s.PairServerURL.Peek(),
								s.PairCode.Peek(),
								s.PairDeviceName.Peek(),
							)
						})
					})
				})

				shell.Card("mobile-direct-token-card", p, func() {
					fieldLabel(locales.MobileDirectTokenLabel(), p)
					shell.TextField(s.DirectToken, "vv_dev_...", p).Password(true).
						Capitalize(myui.CapitalizeNone).
						Autocorrect(false).
						Key("mobile-direct-token-input").Label(locales.MobileDirectTokenLabel())

					shell.ActionButton(locales.MobileDirectConnectAction(), design.ButtonSecondary, p).
						Key("mobile-direct-connect-submit").Disabled(func() bool {
						return s.PairingBusy.Get() || strings.TrimSpace(s.DirectToken.Get()) == "" || strings.TrimSpace(s.PairServerURL.Get()) == ""
					}).
						OnClick(func() {
							url := strings.TrimSpace(s.PairServerURL.Peek())
							tok := strings.TrimSpace(s.DirectToken.Peek())
							if url != "" && tok != "" {
								s.ConnectWithTokenAsync(url, tok, "")
							}
						})
				})

				shell.Card("mobile-preferences-card", p, func() {
					myui.Dynamic(func() {
						isDark := s.Store.Dark.Get()
						loc := s.Store.Locale.Get()
						myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
							themeLabel := locales.MobileDarkMode()
							if isDark {
								themeLabel = locales.MobileLightMode()
							}
							shell.ActionButton(themeLabel, design.ButtonSecondary, p).
								Key("mobile-toggle-theme").
								OnClick(func() {
									s.Store.SetDark(!s.Store.Dark.Peek())
								})
							langLabel := "English"
							nextLoc := protocol.LocaleEn
							if loc == protocol.LocaleEn {
								langLabel = "中文"
								nextLoc = protocol.LocaleZh
							}
							shell.ActionButton(langLabel, design.ButtonSecondary, p).
								Key("mobile-toggle-locale").
								OnClick(func() {
									s.Store.SetLocale(nextLoc)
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
