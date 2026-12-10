// Package pairing implements VibeValley Mobile's workstation pairing and connection management screen.
package pairing

import (
	"fmt"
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
					boardSeq := s.Store.BoardSeq.Get()
					inboxSeq := s.Store.InboxSeq.Get()

					if conn == bridge.ConnReady {
						shell.Card("mobile-connected-card", p, func() {
							design.Text(locales.MobileConnectedTo(), design.RoleMuted, p, style.TextColor(p.Leaf))
							hostLabel := srvName
							if hostLabel == "" {
								hostLabel = remURL
							}
							design.Text(hostLabel, design.RoleTitle, p)
							if remURL != "" {
								design.Text(remURL, design.RoleCode, p, style.TextColor(p.Muted))
							}
							design.Text(fmt.Sprintf("Seq · Board %d · Inbox %d", boardSeq, inboxSeq), design.RoleCode, p, style.TextColor(p.Muted))
							myui.Row().Style(style.Gap(8), style.PaddingTop(4)).Children(func() {
								design.ActionButton(locales.MobileReconnectAction(), design.ButtonSecondary, p).
									Label("mobile-reconnect-btn").
									OnClick(func() {
										tok := strings.TrimSpace(s.DirectToken.Peek())
										url := strings.TrimSpace(s.PairServerURL.Peek())
										if url != "" && tok != "" {
											s.ConnectWithTokenAsync(url, tok, s.ServerName.Peek())
										}
									})
								design.ActionButton(locales.MobileDisconnectAction(), design.ButtonSecondary, p).
									Label("mobile-disconnect-btn").
									OnClick(func() {
										s.Disconnect()
									})
							})
						})
					}
				})

				shell.Card("mobile-pair-form-card", p, func() {
					design.Text(locales.MobilePairTitle(), design.RoleTitle, p)
					design.Text(locales.MobilePairSubtitle(), design.RoleBody, p, style.TextColor(p.Muted))

					fieldLabel(locales.MobilePairServerUrl(), p)
					design.TextField(s.PairServerURL, "http://127.0.0.1:7533", p).
						Keyboard(myui.KeyboardURL).
						Capitalize(myui.CapitalizeNone).
						Autocorrect(false).
						Label("mobile-pair-url-input")

					fieldLabel(locales.MobilePairCode(), p)
					design.TextField(s.PairCode, "AB23CD", p).
						Capitalize(myui.CapitalizeCharacters).
						Autocorrect(false).
						Label("mobile-pair-code-input")

					fieldLabel(locales.MobilePairDeviceName(), p)
					design.TextField(s.PairDeviceName, "iPhone Duo", p).
						Label("mobile-pair-device-input")

					myui.Dynamic(func() {
						notice := s.PairingNotice.Get()
						if notice != "" {
							design.Text(notice, design.RoleMuted, p, style.TextColor(p.Berry))
						}
					})

					myui.Dynamic(func() {
						busy := s.PairingBusy.Get()
						btn := design.ActionButton(locales.MobilePairAction(), design.ButtonPrimary, p).
							Label("mobile-pair-submit").
							Disabled(busy)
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
					design.TextField(s.DirectToken, "vv_dev_...", p).
						Capitalize(myui.CapitalizeNone).
						Autocorrect(false).
						Label("mobile-direct-token-input")

					design.ActionButton(locales.MobileDirectConnectAction(), design.ButtonSecondary, p).
						Label("mobile-direct-connect-submit").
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
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							themeLabel := "Dark"
							if isDark {
								themeLabel = "Light"
							}
							design.ActionButton(themeLabel, design.ButtonSecondary, p).
								Label("mobile-toggle-theme").
								OnClick(func() {
									s.Store.SetDark(!s.Store.Dark.Peek())
								})
							langLabel := "English"
							nextLoc := protocol.LocaleEn
							if loc == protocol.LocaleEn {
								langLabel = "中文"
								nextLoc = protocol.LocaleZh
							}
							design.ActionButton(langLabel, design.ButtonSecondary, p).
								Label("mobile-toggle-locale").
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
