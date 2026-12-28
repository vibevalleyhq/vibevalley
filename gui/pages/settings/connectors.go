package settings

import (
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type botInputs struct {
	appID, secret, code, channel *myui.Signal[string]
}

func newBotInputs() botInputs {
	return botInputs{appID: myui.NewSignal(""), secret: myui.NewSignal(""), code: myui.NewSignal(""), channel: myui.NewSignal("general")}
}

func (pg *Page) setConnectorNotice(s *state.App, err error, okMsg string) {
	pg.extra.connectorNotice = okMsg
	if err != nil {
		pg.extra.connectorNotice = locales.SettingsConnectorRequestFailedTryAgain()
	}
	pg.bump(s)
}

func (pg *Page) runConnectorOp[Req any](
	s *state.App,
	connectorID string,
	op protocol.Descriptor[Req, protocol.ConnectorStatus],
	req Req,
	okMsg string,
) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	ex := pg.extra
	if ex.busyConnector == nil {
		ex.busyConnector = make(map[string]bool)
	}
	if s.IsLiveUI() {
		ex.busyConnector[connectorID] = true
		pg.bump(s)
	}
	var retErr error
	s.CallOp("settings-connector-"+connectorID, 15*time.Second, op, req, func(_ protocol.ConnectorStatus, err error) {
		delete(ex.busyConnector, connectorID)
		retErr = err
		pg.setConnectorNotice(s, err, okMsg)
	})
	return retErr
}

// ConnectorLogin dispatches connector.login for a chat connector (weixin).
func (pg *Page) ConnectorLogin(s *state.App, connectorID, appID, secret string) error {
	return pg.ConnectorLoginWithForce(s, connectorID, appID, secret, false)
}

// ConnectorLoginWithForce dispatches connector.login with an optional force-refresh flag.
func (pg *Page) ConnectorLoginWithForce(s *state.App, connectorID, appID, secret string, force bool) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	cid := protocol.ConnectorID(connectorID)
	if _, bot := pg.extra.bots[cid]; bot && (strings.TrimSpace(appID) == "" || strings.TrimSpace(secret) == "") {
		return errors.New("incomplete bot credentials")
	}
	req := protocol.ConnectorLoginInput{Id: cid}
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
	return pg.runConnectorOp(s, connectorID, protocol.OpConnectorLogin, req, locales.SettingsConnectorLoginStarted(connectorID))
}

// ConnectorVerify dispatches connector.verify with a verification code.
func (pg *Page) ConnectorVerify(s *state.App, connectorID, code string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	return pg.runConnectorOp(s, connectorID, protocol.OpConnectorVerify, protocol.ConnectorVerifyInput{
		Id:   protocol.ConnectorID(connectorID),
		Code: strings.TrimSpace(code),
	}, locales.SettingsConnectorVerifyDone(connectorID))
}

// ConnectorLogout dispatches connector.logout for a chat connector.
func (pg *Page) ConnectorLogout(s *state.App, connectorID string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	return pg.runConnectorOp(s, connectorID, protocol.OpConnectorLogout, protocol.ConnectorLogoutInput{
		Id: protocol.ConnectorID(connectorID),
	}, locales.SettingsConnectorLoggedOut(connectorID))
}

// ConnectorSetChannel dispatches connector.channel.set to bind a connector to a VibeValley channel.
func (pg *Page) ConnectorSetChannel(s *state.App, connectorID, channelID string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	ch := strings.TrimSpace(channelID)
	return pg.runConnectorOp(s, connectorID, protocol.OpConnectorChannelSet, protocol.ConnectorChannelSetInput{
		Id:      protocol.ConnectorID(connectorID),
		Channel: ch,
	}, locales.SettingsConnectorChannelBound(ch))
}

func connectorStateTag(st protocol.ConnectorState) (string, design.TagTone) {
	switch st {
	case protocol.ConnectorStateConnected:
		return locales.SettingsConnectorStateConnected(), design.TagToneOk
	case protocol.ConnectorStatePaused:
		return locales.SettingsConnectorStatePaused(), design.TagToneBad
	case protocol.ConnectorStateWaiting:
		return locales.SettingsConnectorStateWaiting(), design.TagToneWait
	case protocol.ConnectorStateScanned:
		return locales.SettingsConnectorStateScanned(), design.TagToneWait
	case protocol.ConnectorStateVerify:
		return locales.SettingsConnectorStateVerify(), design.TagToneWait
	case protocol.ConnectorStatePairing:
		return locales.SettingsConnectorStatePairing(), design.TagToneWait
	default:
		return locales.SettingsConnectorStateOff(), design.TagToneNeutral
	}
}

func (pg *Page) renderConnectorsSettingsPanel(s *state.App, p design.Palette) {
	ex := pg.extra
	notice := ex.connectorNotice

	statusByID := make(map[protocol.ConnectorID]protocol.ConnectorStatus, len(protocol.AllConnectorIDs))
	if s != nil && s.Store != nil && s.Store.Collab != nil {
		for _, cs := range s.Store.Collab.Get().Connectors {
			statusByID[cs.Id] = cs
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
					design.Text(locales.SettingsWechat(), design.RoleHeading, p)
					design.Tag(wxTagLabel, wxTagTone, p)
				})

				if wxStatus.Error != "" {
					design.Text(wxStatus.Error, design.RoleMuted, p, style.TextColor(p.Berry))
				}

				switch wxStatus.State {
				case protocol.ConnectorStateWaiting, protocol.ConnectorStateScanned, protocol.ConnectorStateVerify:
					pg.renderWeixinQRState(s, p, wxID, wxStatus, wxBusy)
				case protocol.ConnectorStateConnected, protocol.ConnectorStatePaused:
					pg.renderWeixinConnectedState(s, p, wxID, wxStatus, wxBusy)
				default:
					design.Text(locales.SettingsWeixinIntro(), design.RoleMuted, p)
					if pg.effectiveConnectorPending(s, wxID, wxStatus.Pending) > 0 || pg.hasLocalClearOverride(s, wxID) {
						pg.renderConnectorPendingRow(s, p, wxID, wxStatus.Pending, wxBusy)
						pg.renderConnectorPendingReason(s, p, wxStatus)
					}
					myui.Row().Style(style.Gap(8)).Children(func() {
						design.ActionButton(locales.SettingsWeixinScanLogin(), design.ButtonPrimary, p).
							Label("connector-login-weixin").
							Disabled(wxBusy).
							OnClick(func() {
								_ = pg.ConnectorLogin(s, wxID, "", "")
							})
					})
				}
			})
		})

		pg.renderExternalConnectorsCard(s, p, ex, statusByID, notice)
		pg.renderConnectorOutboxPolicyCard(s, p, statusByID)
	})
}

func (pg *Page) renderWeixinQRState(s *state.App, p design.Palette, wxID string, wxStatus protocol.ConnectorStatus, wxBusy bool) {
	ex := pg.extra
	qrBmp := pg.cachedQRBitmap(wxStatus.Qr)
	myui.Row().Style(style.Width(style.Percent(100)), style.Gap(16), style.Align(style.Start)).Children(func() {
		myui.Box().
			Style(
				style.Width(196),
				style.Height(196),
				style.Padding(10),
				style.Radius(design.DefaultRadii.LG),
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
					design.Text(locales.SettingsWeixinGettingQr(), design.RoleMuted, p, style.TextColor(style.RGB(0x2F, 0x2C, 0x28)))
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
			design.Text(prompt, design.RoleMuted, p, style.TextColor(p.Ink))

			if wxStatus.State == protocol.ConnectorStateVerify {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					codeIn := design.BareInput(ex.connectorVerifyCode, p)
					codeIn.Placeholder(locales.SettingsCode())
					codeIn.Style(style.Width(120), style.Height(28), style.FontSize(12))
					design.ActionButton(locales.SettingsVerify(), design.ButtonPrimary, p).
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
					design.ActionButton(locales.SettingsWeixinCopyLink(), design.ButtonSecondary, p).
						Label("connector-copy-qr-weixin").
						OnClick(func() {
							platform.ClipboardWrite(qrText)
							pg.setConnectorNotice(s, nil, locales.SettingsWeixinCopyLink())
						})
				}
				design.ActionButtonWithIcon("refresh", locales.SettingsWeixinRefreshQr(), design.ButtonSecondary, p).
					Label("connector-refresh-weixin").
					Disabled(wxBusy).
					OnClick(func() {
						_ = pg.ConnectorLoginWithForce(s, wxID, "", "", true)
					})
				design.ActionButton(locales.SettingsWeixinCancel(), design.ButtonGhost, p).
					Label("connector-logout-weixin").
					Disabled(wxBusy).
					OnClick(func() {
						_ = pg.ConnectorLogout(s, wxID)
					})
			})
		})
	})
}

func (pg *Page) renderWeixinConnectedState(s *state.App, p design.Palette, wxID string, wxStatus protocol.ConnectorStatus, wxBusy bool) {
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
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Text(locales.SettingsWeixinAccount()+": "+userText, design.RoleCode, p)
			design.Text(locales.SettingsWeixinBoundChannel()+": #"+chName, design.RoleCode, p, style.TextColor(p.Muted))
			pg.renderConnectorPendingRow(s, p, wxID, wxStatus.Pending, wxBusy)
			pg.renderConnectorPendingReason(s, p, wxStatus)
		})

	myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
		pg.renderWeixinChannelBinder(s, p, wxID, wxStatus, wxBusy)
		if wxStatus.State == protocol.ConnectorStatePaused {
			design.ActionButton(locales.SettingsWeixinReconnect(), design.ButtonPrimary, p).
				Label("connector-login-weixin").
				Disabled(wxBusy).
				OnClick(func() {
					_ = pg.ConnectorLoginWithForce(s, wxID, "", "", true)
				})
		}
		design.ActionButton(locales.SettingsLogout(), design.ButtonGhost, p).
			Label("connector-logout-weixin").
			Disabled(wxBusy).
			OnClick(func() {
				_ = pg.ConnectorLogout(s, wxID)
			})
	})
}

func (pg *Page) renderWeixinChannelBinder(s *state.App, p design.Palette, wxID string, wxStatus protocol.ConnectorStatus, wxBusy bool) {
	ex := pg.extra
	var opts []design.SelectOption
	if s != nil && s.Store != nil && s.Store.Collab != nil && s.Store.Collab.Get().Chat != nil {
		for _, ch := range s.Store.Collab.Get().Chat.Channels {
			if ch.Type != protocol.ChannelTypeChannel {
				continue
			}
			lbl := ch.Title
			if lbl == "" {
				lbl = ch.Id
			}
			opts = append(opts, design.SelectOption{Value: ch.Id, Label: "#" + lbl})
		}
	}
	if len(opts) > 0 {
		curVal := strings.TrimSpace(ex.connectorChannelID.Peek())
		if curVal == "" && wxStatus.Channel != nil {
			curVal = *wxStatus.Channel
		}
		if curVal == "" {
			curVal = opts[0].Value
		}
		selectedSig := myui.NewSignal(curVal)
		openSig := myui.NewSignal(false)
		design.Select(selectedSig, openSig, opts, "general", p).Label("connector-channel-select-weixin").Style(style.Width(180))
		design.ActionButton(locales.SettingsBindChannel(), design.ButtonSecondary, p).
			Label("connector-channel-weixin").
			Disabled(wxBusy).
			OnClick(func() {
				chosen := selectedSig.Peek()
				ex.connectorChannelID.Set(chosen)
				_ = pg.ConnectorSetChannel(s, wxID, chosen)
			})
		return
	}
	chIn := design.BareInput(ex.connectorChannelID, p)
	chIn.Placeholder("general")
	chIn.Style(style.Width(140), style.Height(28), style.FontSize(12))
	design.ActionButton(locales.SettingsBindChannel(), design.ButtonSecondary, p).
		Label("connector-channel-weixin").
		Disabled(wxBusy).
		OnClick(func() {
			_ = pg.ConnectorSetChannel(s, wxID, ex.connectorChannelID.Peek())
		})
}
