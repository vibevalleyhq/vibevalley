// Package pairing implements VibeValley Mobile's workstation pairing and connection management screen.
package pairing

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/mobile/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	uimobile "vibevalley.dev/vibevalley/kit/ui/mobile"
	"vibevalley.dev/vibevalley/locales"
)

// Render draws the workstation pairing & status screen inside the mobile content pane or bottom sheet.
func Render(s *shell.Shell) {
	p := s.Store.Env.Palette

	components.ScrollContainer(p, func() {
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
						uimobile.Card("mobile-connected-card", p, func() {
							myui.Text(locales.MobileConnectedTo()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(500),
								style.TextColor(p.Leaf),
							)
							hostLabel := srvName
							if hostLabel == "" {
								hostLabel = remURL
							}
							myui.Text(hostLabel).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(16),
								style.FontWeight(600),
								style.TextColor(p.Ink),
							)
							if remURL != "" {
								myui.Text(remURL).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(12),
									style.TextColor(p.Muted),
								)
							}
							myui.Text(fmt.Sprintf("Seq · Board %d · Inbox %d", boardSeq, inboxSeq)).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11.5),
								style.TextColor(p.Muted),
							)
							myui.Row().Style(style.Gap(8), style.PaddingTop(4)).Children(func() {
								components.ActionButton(locales.MobileReconnectAction(), components.ButtonSecondary, p).
									Label("mobile-reconnect-btn").
									OnClick(func() {
										tok := strings.TrimSpace(s.DirectToken.Peek())
										url := strings.TrimSpace(s.PairServerURL.Peek())
										if url != "" && tok != "" {
											s.ConnectWithTokenAsync(url, tok, s.ServerName.Peek())
										}
									})
								components.ActionButton(locales.MobileDisconnectAction(), components.ButtonSecondary, p).
									Label("mobile-disconnect-btn").
									OnClick(func() {
										s.Disconnect()
									})
							})
						})
					}
				})

				uimobile.Card("mobile-pair-form-card", p, func() {
					myui.Text(locales.MobilePairTitle()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(17),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
					myui.Text(locales.MobilePairSubtitle()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.TextColor(p.Muted),
					)

					fieldLabel(locales.MobilePairServerUrl(), p)
					components.TextField(s.PairServerURL, "http://127.0.0.1:7533", p).
						Keyboard(myui.KeyboardURL).
						Capitalize(myui.CapitalizeNone).
						Autocorrect(false).
						Label("mobile-pair-url-input")

					fieldLabel(locales.MobilePairCode(), p)
					components.TextField(s.PairCode, "AB23CD", p).
						Capitalize(myui.CapitalizeCharacters).
						Autocorrect(false).
						Label("mobile-pair-code-input")

					fieldLabel(locales.MobilePairDeviceName(), p)
					components.TextField(s.PairDeviceName, "iPhone Duo", p).
						Label("mobile-pair-device-input")

					myui.Dynamic(func() {
						notice := s.PairingNotice.Get()
						if notice != "" {
							myui.Text(notice).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Berry),
							)
						}
					})

					myui.Dynamic(func() {
						busy := s.PairingBusy.Get()
						btn := components.ActionButton(locales.MobilePairAction(), components.ButtonPrimary, p).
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

				uimobile.Card("mobile-direct-token-card", p, func() {
					fieldLabel(locales.MobileDirectTokenLabel(), p)
					components.TextField(s.DirectToken, "vv_dev_...", p).
						Capitalize(myui.CapitalizeNone).
						Autocorrect(false).
						Label("mobile-direct-token-input")

					components.ActionButton(locales.MobileDirectConnectAction(), components.ButtonSecondary, p).
						Label("mobile-direct-connect-submit").
						OnClick(func() {
							url := strings.TrimSpace(s.PairServerURL.Peek())
							tok := strings.TrimSpace(s.DirectToken.Peek())
							if url != "" && tok != "" {
								s.ConnectWithTokenAsync(url, tok, "")
							}
						})
				})

				uimobile.Card("mobile-preferences-card", p, func() {
					myui.Dynamic(func() {
						isDark := s.Store.Dark.Get()
						loc := s.Store.Locale.Get()
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							themeLabel := "Dark"
							if isDark {
								themeLabel = "Light"
							}
							components.ActionButton(themeLabel, components.ButtonSecondary, p).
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
							components.ActionButton(langLabel, components.ButtonSecondary, p).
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

func fieldLabel(text string, p components.Palette) {
	myui.Text(text).Style(
		style.Font(components.DefaultTypography.Sans),
		style.FontSize(12),
		style.FontWeight(500),
		style.TextColor(p.Muted),
	)
}
