package settings

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) RequestClearOutbox(s *state.App, connectorID string) {
	s.RequestClearOutbox(connectorID, func(result protocol.ConnectorOutboxClearResult) {
		pg.recordClearedOutboxPending(s, connectorID, result.Pending)
		pg.bump(s)
	})
}

// UpdateConnectorOutboxSettings persists ConnectorOutboxSettings via setting.update.
func (pg *Page) UpdateConnectorOutboxSettings(s *state.App, cfg protocol.ConnectorOutboxSettings) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	st := pg.outbox
	st.saving = true
	st.cfg = cfg
	pg.bump(s)

	var retErr error
	cp := cfg
	s.CallOp("settings-connector-outbox-settings-save", 5*time.Second, protocol.OpSettingUpdate, protocol.SettingsUpdate{
		ConnectorOutbox: &cp,
	}, func(status protocol.SettingsStatus, err error) {
		st.saving = false
		if err == nil && status.ConnectorOutbox.MaxPending > 0 {
			st.cfg = status.ConnectorOutbox
		}
		retErr = err
		okMsg := locales.OutboxSavedAutoCleanOff()
		if cfg.AutoDropExcess {
			okMsg = locales.OutboxSavedAutoClean(int(cfg.MaxPending))
		}
		pg.setConnectorNotice(s, err, okMsg)
	})
	return retErr
}

func (pg *Page) recordClearedOutboxPending(s *state.App, connectorID string, remaining int64) {
	var curSeq int64
	if s != nil && s.Store != nil && s.Store.Collab != nil {
		curSeq = s.Store.Collab.Peek().Seq
	}
	st := pg.outbox
	if st.pendingOverrides == nil {
		st.pendingOverrides = make(map[string]connectorPendingOverride)
	}
	ov := connectorPendingOverride{pending: max(0, remaining), atCollabRev: curSeq}
	if connectorID == "all" {
		for _, cid := range protocol.AllConnectorIDs {
			st.pendingOverrides[string(cid)] = ov
		}
	} else {
		st.pendingOverrides[connectorID] = ov
	}
}

func (pg *Page) effectiveConnectorPending(s *state.App, connectorID string, slicePending int64) int64 {
	var curSeq int64
	if s != nil && s.Store != nil && s.Store.Collab != nil {
		curSeq = s.Store.Collab.Peek().Seq
	}
	st := pg.outbox
	ov, ok := st.pendingOverrides[connectorID]
	if ok && curSeq > ov.atCollabRev {
		delete(st.pendingOverrides, connectorID)
		ok = false
	}
	if ok {
		return ov.pending
	}
	return slicePending
}

func (pg *Page) hasLocalClearOverride(s *state.App, connectorID string) bool {
	var curSeq int64
	if s != nil && s.Store != nil && s.Store.Collab != nil {
		curSeq = s.Store.Collab.Peek().Seq
	}
	ov, ok := pg.outbox.pendingOverrides[connectorID]
	return ok && curSeq <= ov.atCollabRev
}

func connectorPendingReasonText(cs protocol.ConnectorStatus) string {
	switch cs.State {
	case protocol.ConnectorStatePaused:
		if cs.Id == protocol.ConnectorIDWeixin {
			return locales.NotesWechatSessionExpiredAndPaused()
		}
		return locales.NotesConnectorIsPausedNewMessages()
	case protocol.ConnectorStateOff:
		return locales.NotesConnectorIsOfflineUndeliveredMessages()
	default:
		return ""
	}
}

func (pg *Page) renderConnectorPendingReason(s *state.App, p design.Palette, cs protocol.ConnectorStatus) {
	effPending := pg.effectiveConnectorPending(s, string(cs.Id), cs.Pending)
	if effPending <= 0 {
		return
	}
	reason := connectorPendingReasonText(cs)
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
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.WarnSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Wheat),
		).
		Children(func() {
			design.Icon("warn", 12, p.WarnInk)
			design.Text(reason, design.RoleMuted, p, style.TextColor(p.WarnInk), style.Grow(1), style.MinWidth(0))
		})
}

func (pg *Page) renderConnectorPendingRow(s *state.App, p design.Palette, connectorID string, pending int64, busy bool) {
	effPending := pg.effectiveConnectorPending(s, connectorID, pending)
	wasCleared := pg.hasLocalClearOverride(s, connectorID)
	clearLabel := locales.SettingsClearQueue()
	myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
		myui.Textf("%s: %d", locales.SettingsWeixinPending(), effPending).
			Label("connector-pending-count-"+connectorID).
			Style(
				design.FontMono(),
				style.FontSize(12),
				style.TextColor(p.Muted),
			)
		if effPending > 0 || wasCleared {
			design.ActionButtonWithIcon("delete", clearLabel, design.ButtonSecondary, p).
				Label("connector-clear-outbox-"+connectorID).
				Disabled(busy || effPending == 0).
				Style(style.Height(24), style.PaddingX(8)).
				OnClick(func() {
					pg.RequestClearOutbox(s, connectorID)
				})
		}
	})
}

func (pg *Page) renderConnectorPendingBadge(s *state.App, p design.Palette, connectorID string, pending int64, busy bool) {
	effPending := pg.effectiveConnectorPending(s, connectorID, pending)
	if effPending <= 0 {
		return
	}
	clearLabel := locales.OutboxClearCount(int(effPending))
	design.ActionButtonWithIcon("delete", clearLabel, design.ButtonSecondary, p).
		Label("connector-clear-outbox-"+connectorID).
		Disabled(busy).
		Style(style.Height(24), style.PaddingX(8)).
		OnClick(func() {
			pg.RequestClearOutbox(s, connectorID)
		})
}

func (pg *Page) renderConnectorOutboxPolicyCard(s *state.App, p design.Palette, statusByID map[protocol.ConnectorID]protocol.ConnectorStatus) {
	cfg := pg.outbox.cfg
	saving := pg.outbox.saving

	var totalPending int64
	for _, cs := range statusByID {
		totalPending += pg.effectiveConnectorPending(s, string(cs.Id), cs.Pending)
	}
	title := locales.OutboxPageTitle()
	desc := locales.OutboxPageDesc()
	toggleTitle := locales.OutboxToggleTitle()
	toggleDesc := locales.OutboxToggleDesc()
	capLabel := locales.OutboxCapLabel()
	ageLabel := locales.OutboxAgeLabel()
	clearAllLabel := locales.OutboxClearAll(int(totalPending))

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
					style.Radius(design.DefaultRadii.MD),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						design.Text(toggleTitle, design.RoleHeading, p)
						design.Text(toggleDesc, design.RoleMuted, p)
					})
					toggleLabel := locales.OutboxToggleOff()
					toggleTone := design.ButtonSecondary
					if cfg.AutoDropExcess {
						toggleLabel = locales.OutboxToggleOn()
						toggleTone = design.ButtonPrimary
					}
					design.ActionButton(toggleLabel, toggleTone, p).
						Label("connector-outbox-auto-drop-toggle").
						Disabled(saving).
						Style(style.Height(28), style.PaddingX(12)).
						OnClick(func() {
							next := cfg
							next.AutoDropExcess = !cfg.AutoDropExcess
							_ = pg.UpdateConnectorOutboxSettings(s, next)
						})
				})

			// Preset cap & age controls
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Center), style.Gap(14)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Text(capLabel, design.RoleMuted, p)
					for _, capVal := range []int64{20, 50, 100} {
						v := capVal
						tone := design.ButtonGhost
						if cfg.MaxPending == v {
							tone = design.ButtonSecondary
						}
						design.ActionButton(fmt.Sprintf("%d", v), tone, p).
							Label(fmt.Sprintf("connector-outbox-cap-%d", v)).
							Disabled(saving).
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								next := cfg
								next.MaxPending = v
								_ = pg.UpdateConnectorOutboxSettings(s, next)
							})
					}
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Text(ageLabel, design.RoleMuted, p)
					ageOpts := []struct {
						hours int64
						label string
					}{
						{6, "6h"},
						{24, "24h"},
						{72, "72h"},
						{0, func() string {
							return locales.NotesOff()
						}()},
					}
					for _, opt := range ageOpts {
						o := opt
						tone := design.ButtonGhost
						if cfg.MaxAgeHours == o.hours {
							tone = design.ButtonSecondary
						}
						design.ActionButton(o.label, tone, p).
							Label(fmt.Sprintf("connector-outbox-age-%d", o.hours)).
							Disabled(saving).
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								next := cfg
								next.MaxAgeHours = o.hours
								_ = pg.UpdateConnectorOutboxSettings(s, next)
							})
					}
				})
			})

			// One-click clear all pending button
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.ActionButtonWithIcon("delete", clearAllLabel, design.ButtonSecondary, p).
					Label("connector-clear-outbox-all").
					Disabled(saving || totalPending == 0).
					OnClick(func() {
						pg.RequestClearOutbox(s, "all")
					})
			})
		})
	})
}

// renderExternalConnectorsCard is intentionally empty after retiring the unimplemented Feishu/QQ stubs.
func (pg *Page) renderExternalConnectorsCard(
	_ *state.App,
	_ design.Palette,
	_ *settingsExtraState,
	_ map[protocol.ConnectorID]protocol.ConnectorStatus,
	_ string,
) {
}
