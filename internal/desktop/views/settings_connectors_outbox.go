package views

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

type connectorPendingOverride struct {
	pending     int64
	atCollabSeq int64
}

type connectorOutboxUIState struct {
	loaded           bool
	loading          bool
	saving           bool
	cfg              protocol.ConnectorOutboxSettings
	pendingOverrides map[string]connectorPendingOverride
}

var (
	connectorOutboxMu   sync.Mutex
	connectorOutboxByWB = make(map[*Workbench]*connectorOutboxUIState)
)

func getConnectorOutboxUIState(w *Workbench) *connectorOutboxUIState {
	connectorOutboxMu.Lock()
	defer connectorOutboxMu.Unlock()
	if st, ok := connectorOutboxByWB[w]; ok {
		return st
	}
	st := &connectorOutboxUIState{
		cfg: protocol.ConnectorOutboxSettings{
			AutoDropExcess: false,
			MaxPending:     50,
			MaxAgeHours:    24,
		},
		pendingOverrides: make(map[string]connectorPendingOverride),
	}
	if w != nil {
		connectorOutboxByWB[w] = st
	}
	return st
}

// ConnectorClearOutbox drops pending undelivered messages for one connector (or "all").
func (w *Workbench) ConnectorClearOutbox(s *shell.Shell, connectorID string, keepLatest int64) (protocol.ConnectorOutboxClearResult, error) {
	if s == nil || s.Bridge == nil {
		return protocol.ConnectorOutboxClearResult{}, nil
	}
	req := protocol.ConnectorOutboxClearInput{Id: connectorID}
	if keepLatest > 0 {
		v := keepLatest
		req.KeepLatest = &v
	}
	var out protocol.ConnectorOutboxClearResult
	var retErr error
	zh := s.Locale != protocol.LocaleEn
	w.RunRPCAsync(s, "connector-clear-outbox-"+connectorID, 5*time.Second, protocol.EndpointConnectorOutboxClear.Op(), req, func(reply bridge.CallReply, err error) {
		if err != nil {
			retErr = err
			w.setSettingsNotice(s, err, "")
			return
		}
		if len(reply.Payload) > 0 {
			_ = json.Unmarshal(reply.Payload, &out)
		}
		w.recordClearedOutboxPending(s, connectorID, out.Pending)
		okMsg := fmt.Sprintf("Cleared %d undelivered message(s)", out.Dropped)
		if zh {
			okMsg = fmt.Sprintf("已清理 %d 条未投递消息", out.Dropped)
		}
		w.setSettingsNotice(s, nil, okMsg)
	})
	return out, retErr
}

// LoadConnectorOutboxSettings hydrates ConnectorOutboxSettings from setting.get once.
func (w *Workbench) LoadConnectorOutboxSettings(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	st := getConnectorOutboxUIState(w)
	connectorOutboxMu.Lock()
	if st.loaded || st.loading {
		connectorOutboxMu.Unlock()
		return
	}
	st.loading = true
	connectorOutboxMu.Unlock()

	w.RunRPCAsync(s, "connector-outbox-settings-load", 5*time.Second, protocol.EndpointSettingGet.Op(), nil, func(reply bridge.CallReply, err error) {
		connectorOutboxMu.Lock()
		st.loading = false
		st.loaded = true
		if err == nil && len(reply.Payload) > 0 {
			var status protocol.SettingsStatus
			if json.Unmarshal(reply.Payload, &status) == nil {
				if status.ConnectorOutbox.MaxPending > 0 {
					st.cfg = status.ConnectorOutbox
				}
			}
		}
		connectorOutboxMu.Unlock()
		s.Bump()
	})
}

// UpdateConnectorOutboxSettings persists ConnectorOutboxSettings via setting.update.
func (w *Workbench) UpdateConnectorOutboxSettings(s *shell.Shell, cfg protocol.ConnectorOutboxSettings) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	st := getConnectorOutboxUIState(w)
	connectorOutboxMu.Lock()
	st.saving = true
	st.cfg = cfg
	st.loaded = true
	connectorOutboxMu.Unlock()
	s.Bump()

	zh := s.Locale != protocol.LocaleEn
	var retErr error
	cp := cfg
	w.RunRPCAsync(s, "connector-outbox-settings-save", 5*time.Second, protocol.EndpointSettingUpdate.Op(), protocol.SettingsUpdate{
		ConnectorOutbox: &cp,
	}, func(reply bridge.CallReply, err error) {
		connectorOutboxMu.Lock()
		st.saving = false
		if err == nil && len(reply.Payload) > 0 {
			var status protocol.SettingsStatus
			if json.Unmarshal(reply.Payload, &status) == nil && status.ConnectorOutbox.MaxPending > 0 {
				st.cfg = status.ConnectorOutbox
			}
		}
		connectorOutboxMu.Unlock()
		retErr = err
		okMsg := "Updated undelivered queue cleanup policy"
		if zh {
			if cfg.AutoDropExcess {
				okMsg = fmt.Sprintf("已开启自动清理（最多保留 %d 条待发消息）", cfg.MaxPending)
			} else {
				okMsg = "已关闭自动清理未投递消息"
			}
		}
		w.setSettingsNotice(s, err, okMsg)
	})
	return retErr
}

func (w *Workbench) recordClearedOutboxPending(s *shell.Shell, connectorID string, remaining int64) {
	var curSeq int64
	if s != nil && s.Bridge != nil {
		if collab := s.Bridge.Collab(); collab != nil {
			curSeq = collab.Seq
		}
	}
	st := getConnectorOutboxUIState(w)
	connectorOutboxMu.Lock()
	if st.pendingOverrides == nil {
		st.pendingOverrides = make(map[string]connectorPendingOverride)
	}
	ov := connectorPendingOverride{pending: max(0, remaining), atCollabSeq: curSeq}
	if connectorID == "all" {
		for _, cid := range protocol.AllConnectorIDs {
			st.pendingOverrides[string(cid)] = ov
		}
	} else {
		st.pendingOverrides[connectorID] = ov
	}
	connectorOutboxMu.Unlock()
}

func (w *Workbench) effectiveConnectorPending(s *shell.Shell, connectorID string, slicePending int64) int64 {
	var curSeq int64
	if s != nil && s.Bridge != nil {
		if collab := s.Bridge.Collab(); collab != nil {
			curSeq = collab.Seq
		}
	}
	st := getConnectorOutboxUIState(w)
	connectorOutboxMu.Lock()
	ov, ok := st.pendingOverrides[connectorID]
	if ok && curSeq > ov.atCollabSeq {
		delete(st.pendingOverrides, connectorID)
		ok = false
	}
	connectorOutboxMu.Unlock()
	if ok {
		return ov.pending
	}
	return slicePending
}

func (w *Workbench) hasLocalClearOverride(s *shell.Shell, connectorID string) bool {
	var curSeq int64
	if s != nil && s.Bridge != nil {
		if collab := s.Bridge.Collab(); collab != nil {
			curSeq = collab.Seq
		}
	}
	st := getConnectorOutboxUIState(w)
	connectorOutboxMu.Lock()
	ov, ok := st.pendingOverrides[connectorID]
	connectorOutboxMu.Unlock()
	return ok && curSeq <= ov.atCollabSeq
}

func connectorPendingReasonText(zh bool, cs protocol.ConnectorStatus) string {
	switch cs.State {
	case protocol.ConnectorStatePaused:
		if cs.Id == protocol.ConnectorIDWeixin {
			if zh {
				return "微信会话已过期暂停，新消息正进入待发队列，请重新扫码连接或清理队列"
			}
			return "WeChat session expired and paused; new messages are queuing in the outbox."
		}
		if zh {
			return "该渠道连接已暂停，新消息正进入待发队列，请重新连接或清理队列"
		}
		return "Connector is paused; new messages are queuing in the outbox."
	case protocol.ConnectorStateOff:
		if zh {
			return "当前渠道未连接，离线期间产生的消息正滞留在待发队列"
		}
		return "Connector is offline; undelivered messages are waiting in the outbox."
	default:
		return ""
	}
}

func (w *Workbench) renderConnectorPendingReason(s *shell.Shell, p components.Palette, cs protocol.ConnectorStatus) {
	effPending := w.effectiveConnectorPending(s, string(cs.Id), cs.Pending)
	if effPending <= 0 {
		return
	}
	zh := s == nil || s.Locale != protocol.LocaleEn
	reason := connectorPendingReasonText(zh, cs)
	if reason == "" {
		return
	}
	myui.Row().
		Label("connector-pending-reason-"+string(cs.Id)).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(6, 10, 6, 10),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(p.WarnSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Wheat),
		).
		Children(func() {
			components.Icon("warn", 12, p.WarnInk)
			myui.Text(reason).Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.TextColor(p.WarnInk),
			)
		})
}

func (w *Workbench) renderConnectorPendingRow(s *shell.Shell, p components.Palette, connectorID string, pending int64, busy bool) {
	zh := s == nil || s.Locale != protocol.LocaleEn
	effPending := w.effectiveConnectorPending(s, connectorID, pending)
	wasCleared := w.hasLocalClearOverride(s, connectorID)
	clearLabel := "Clear Queue"
	if zh {
		clearLabel = "清理待发队列"
	}
	myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
		myui.Textf("%s: %d", locales.SettingsWeixinPending(), effPending).
			Label("connector-pending-count-"+connectorID).
			Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(12),
				style.TextColor(p.Muted),
			)
		if effPending > 0 || wasCleared {
			components.ActionButtonWithIcon("delete", clearLabel, components.ButtonSecondary, p).
				Label("connector-clear-outbox-"+connectorID).
				Disabled(busy || effPending == 0).
				Style(style.Height(24), style.PaddingX(8)).
				OnClick(func() {
					_, _ = w.ConnectorClearOutbox(s, connectorID, 0)
				})
		}
	})
}

func (w *Workbench) renderConnectorPendingBadge(s *shell.Shell, p components.Palette, connectorID string, pending int64, busy bool) {
	effPending := w.effectiveConnectorPending(s, connectorID, pending)
	if effPending <= 0 {
		return
	}
	zh := s == nil || s.Locale != protocol.LocaleEn
	clearLabel := fmt.Sprintf("Clear (%d)", effPending)
	if zh {
		clearLabel = fmt.Sprintf("清理待发 (%d)", effPending)
	}
	components.ActionButtonWithIcon("delete", clearLabel, components.ButtonSecondary, p).
		Label("connector-clear-outbox-"+connectorID).
		Disabled(busy).
		Style(style.Height(24), style.PaddingX(8)).
		OnClick(func() {
			_, _ = w.ConnectorClearOutbox(s, connectorID, 0)
		})
}

func (w *Workbench) renderConnectorOutboxPolicyCard(s *shell.Shell, p components.Palette, statusByID map[protocol.ConnectorID]protocol.ConnectorStatus) {
	w.LoadConnectorOutboxSettings(s)
	st := getConnectorOutboxUIState(w)
	connectorOutboxMu.Lock()
	cfg := st.cfg
	saving := st.saving
	connectorOutboxMu.Unlock()

	var totalPending int64
	for _, cs := range statusByID {
		totalPending += w.effectiveConnectorPending(s, string(cs.Id), cs.Pending)
	}
	zh := s == nil || s.Locale != protocol.LocaleEn
	title := "Undelivered Queue Cleanup"
	desc := "Automatically drop excess or expired undelivered connector messages, or clear the backlog now."
	toggleTitle := "Auto-clean excess undelivered messages"
	toggleDesc := "When enabled, oldest pending messages beyond the cap or age window are automatically dropped."
	capLabel := "Max pending kept"
	ageLabel := "Drop older than"
	clearAllLabel := fmt.Sprintf("Clear All Undelivered (%d)", totalPending)
	if zh {
		title = "未投递渠道消息清理"
		desc = "当外部渠道离线或暂停导致待发消息积压时，可开启自动清理开关或一键清空积压队列。"
		toggleTitle = "自动清理过多未投递的渠道消息"
		toggleDesc = "开启后自动丢弃超出上限或超时的积压待发消息，并立即清理当前超额队列。"
		capLabel = "最多保留待发条数"
		ageLabel = "超时自动丢弃"
		clearAllLabel = fmt.Sprintf("立即清理全部未投递消息 (%d 条)", totalPending)
	}

	settingsCard(p, func() {
		myui.Column().Label("settings-connector-outbox-card").Style(style.Padding(16), style.Gap(12)).Children(func() {
			settingsSectionTitle(p, title, desc)

			// Main auto-cleanup toggle row
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Gap(12),
					style.Padding(10, 12, 10, 12),
					style.Radius(components.DefaultRadii.MD),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						myui.Text(toggleTitle).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
						myui.Text(toggleDesc).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.TextColor(p.Muted),
						)
					})
					toggleLabel := "OFF"
					toggleTone := components.ButtonSecondary
					if cfg.AutoDropExcess {
						toggleLabel = "ON"
						toggleTone = components.ButtonPrimary
					}
					if zh {
						if cfg.AutoDropExcess {
							toggleLabel = "已开启"
						} else {
							toggleLabel = "已关闭"
						}
					}
					components.ActionButton(toggleLabel, toggleTone, p).
						Label("connector-outbox-auto-drop-toggle").
						Disabled(saving).
						Style(style.Height(28), style.PaddingX(12)).
						OnClick(func() {
							next := cfg
							next.AutoDropExcess = !cfg.AutoDropExcess
							_ = w.UpdateConnectorOutboxSettings(s, next)
						})
				})

			// Preset cap & age controls
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Center), style.Gap(14)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Text(capLabel).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
					for _, capVal := range []int64{20, 50, 100} {
						v := capVal
						tone := components.ButtonGhost
						if cfg.MaxPending == v {
							tone = components.ButtonSecondary
						}
						components.ActionButton(fmt.Sprintf("%d", v), tone, p).
							Label(fmt.Sprintf("connector-outbox-cap-%d", v)).
							Disabled(saving).
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								next := cfg
								next.MaxPending = v
								_ = w.UpdateConnectorOutboxSettings(s, next)
							})
					}
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Text(ageLabel).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
					ageOpts := []struct {
						hours int64
						label string
					}{
						{6, "6h"},
						{24, "24h"},
						{72, "72h"},
						{0, func() string {
							if zh {
								return "不限"
							}
							return "Off"
						}()},
					}
					for _, opt := range ageOpts {
						o := opt
						tone := components.ButtonGhost
						if cfg.MaxAgeHours == o.hours {
							tone = components.ButtonSecondary
						}
						components.ActionButton(o.label, tone, p).
							Label(fmt.Sprintf("connector-outbox-age-%d", o.hours)).
							Disabled(saving).
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								next := cfg
								next.MaxAgeHours = o.hours
								_ = w.UpdateConnectorOutboxSettings(s, next)
							})
					}
				})
			})

			// One-click clear all pending button
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				components.ActionButtonWithIcon("delete", clearAllLabel, components.ButtonSecondary, p).
					Label("connector-clear-outbox-all").
					Disabled(saving || totalPending == 0).
					OnClick(func() {
						_, _ = w.ConnectorClearOutbox(s, "all", 0)
					})
			})
		})
	})
}

// renderExternalConnectorsCard renders Feishu & QQ bot controls with progressive disclosure (#015).
func (w *Workbench) renderExternalConnectorsCard(
	s *shell.Shell,
	p components.Palette,
	ex *settingsExtraState,
	statusByID map[protocol.ConnectorID]protocol.ConnectorStatus,
	notice string,
) {
	otherConnectors := []struct {
		id   protocol.ConnectorID
		name string
	}{
		{protocol.ConnectorIDFeishu, locales.SettingsFeishuBot()},
		{protocol.ConnectorIDQq, "QQ"},
	}
	zh := isZhLocale(s)
	settingsCard(p, func() {
		myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
			settingsSectionTitle(p, locales.SettingsExternalChatConnectors(), locales.SettingsLoginVerifyCodeBind())
			for i, cn := range otherConnectors {
				cur := cn
				cid := string(cur.id)
				busy := ex.isConnectorBusy(cid)
				st := statusByID[cur.id]
				if st.Id == "" {
					st = protocol.ConnectorStatus{Id: cur.id, State: protocol.ConnectorStateOff}
				}
				tagLabel, tagTone := connectorStateTag(st.State)
				effPending := w.effectiveConnectorPending(s, cid, st.Pending)

				if i > 0 {
					components.Divider(p)
				}
				myui.Column().Label("connector-card-"+cid).Style(style.Width(style.Percent(100)), style.Gap(8), style.PaddingY(4)).Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							myui.Text(cur.name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
							components.Tag(tagLabel, tagTone, p)
						})
						if effPending > 0 {
							w.renderConnectorPendingBadge(s, p, cid, st.Pending, busy)
						}
					})
					if st.Error != "" {
						myui.Text(st.Error).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Berry))
					}
					w.renderConnectorPendingReason(s, p, st)

					switch st.State {
					case protocol.ConnectorStateWaiting, protocol.ConnectorStateScanned, protocol.ConnectorStateVerify, protocol.ConnectorStatePairing:
						myui.Row().Label("connector-stage-verify-"+cid).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							codeIn := myui.TextInput(ex.connectorVerifyCode)
							codeIn.Label("connector-code-" + cid)
							codeIn.Placeholder(locales.SettingsCode())
							codeIn.Style(style.Width(140), style.Height(28), style.FontSize(12))
							components.ActionButton(locales.SettingsVerify(), components.ButtonPrimary, p).
								Label("connector-verify-" + cid).Disabled(busy).
								OnClick(func() { _ = w.ConnectorVerify(s, cid, ex.connectorVerifyCode.Get()) })
							components.ActionButton(locales.SettingsLogout(), components.ButtonGhost, p).
								Label("connector-logout-" + cid).Disabled(busy).
								OnClick(func() { _ = w.ConnectorLogout(s, cid) })
						})
					case protocol.ConnectorStateConnected:
						bound := "general"
						if st.Channel != nil && *st.Channel != "" {
							bound = *st.Channel
						}
						hint := fmt.Sprintf("Credentials saved · Bound channel #%s", bound)
						if zh {
							hint = fmt.Sprintf("凭证已安全收起 · 当前绑定频道 #%s", bound)
						}
						myui.Text(hint).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
						myui.Row().Label("connector-stage-connected-"+cid).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							chIn := myui.TextInput(ex.connectorChannelID)
							chIn.Label("connector-channel-input-" + cid)
							chIn.Placeholder("general")
							chIn.Style(style.Width(140), style.Height(28), style.FontSize(12))
							components.ActionButton(locales.SettingsBindChannel(), components.ButtonSecondary, p).
								Label("connector-channel-" + cid).Disabled(busy).
								OnClick(func() { _ = w.ConnectorSetChannel(s, cid, ex.connectorChannelID.Get()) })
							components.ActionButton(locales.SettingsLogout(), components.ButtonGhost, p).
								Label("connector-logout-" + cid).Disabled(busy).
								OnClick(func() { _ = w.ConnectorLogout(s, cid) })
						})
					default:
						myui.Row().Label("connector-stage-login-"+cid).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							appIn := myui.TextInput(ex.connectorAppID)
							appIn.Label("connector-appid-" + cid)
							appIn.Placeholder("App ID")
							appIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
							secIn := myui.TextInput(ex.connectorSecret)
							secIn.Label("connector-secret-" + cid)
							secIn.Placeholder("Secret")
							secIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
							components.ActionButton(locales.SettingsLogin(), components.ButtonSecondary, p).
								Label("connector-login-" + cid).Disabled(busy).
								OnClick(func() { _ = w.ConnectorLogin(s, cid, ex.connectorAppID.Get(), ex.connectorSecret.Get()) })
						})
					}
				})
			}
			if notice != "" {
				myui.Text(notice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Accent))
			}
		})
	})
}
