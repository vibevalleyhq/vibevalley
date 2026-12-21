package channels

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// SendChannelBotCommand posts a zero-token channel slash command (e.g. /mode, /approve, /deny, /stop, /reset)
// without disturbing the user's current composer draft.
func (pg *Page) SendChannelBotCommand(s *shell.Shell, channelID, cmd string) error {
	trimmed := strings.TrimSpace(cmd)
	if s == nil || s.Bridge == nil || strings.TrimSpace(channelID) == "" || trimmed == "" {
		return nil
	}
	sk := kitcore.PrefixedID("ui-cmd")
	req := protocol.SayRequest{
		Id:      strings.TrimSpace(channelID),
		Text:    trimmed,
		SendKey: &sk,
	}
	if !platform.IsAppRunning() {
		_, err := s.Bridge.CallRaw(context.Background(), protocol.EndpointChannelMessageSend.Op(), req)
		if err != nil {
			pg.setChannelNotice(s, err, "")
		}
		return err
	}
	s.RunRPCAsync("channel-bot-cmd-"+channelID, 10*time.Second, protocol.EndpointChannelMessageSend.Op(), req, func(_ bridge.CallReply, err error) {
		if err != nil {
			pg.setChannelNotice(s, err, "")
		}
	})
	return nil
}

func formatElapsedShort(sinceMS int64) string {
	if sinceMS <= 0 {
		return ""
	}
	secs := max(int64(time.Since(time.UnixMilli(sinceMS)).Seconds()), 0)
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	return fmt.Sprintf("%dm%02ds", secs/60, secs%60)
}

func channelPermModeShortLabel(mode protocol.SessionPermissionMode) string {
	switch mode {
	case protocol.SessionPermissionModePlan:
		return "plan"
	case protocol.SessionPermissionModeAcceptEdits:
		return "edits"
	case protocol.SessionPermissionModeAsk:
		return "ask"
	case protocol.SessionPermissionModeBypass:
		return "bypass"
	default:
		return "edits"
	}
}

func resolveChannelLivePermMode(activeCh *protocol.Channel, sessions []protocol.SessionView) (protocol.SessionPermissionMode, bool, bool) {
	if activeCh == nil {
		return protocol.SessionPermissionModePlan, false, false
	}
	var boundMode protocol.SessionPermissionMode
	isWorking := false
	isWaiting := false
	for _, sv := range FilterSessionsForChannel(sessions, activeCh.Id) {
		if sv.Policy.PermissionMode != "" {
			boundMode = sv.Policy.PermissionMode
		}
		if sv.Phase.Tag == protocol.PhaseKindWorking {
			isWorking = true
			if sv.Phase.Working != nil && sv.Phase.Working.Doing.Action == protocol.SessionActionWait {
				isWaiting = true
			}
		}
	}
	if boundMode == "" {
		if activeCh.Repo != nil && strings.TrimSpace(*activeCh.Repo) != "" {
			boundMode = protocol.SessionPermissionModeAcceptEdits
		} else {
			boundMode = protocol.SessionPermissionModePlan
		}
	}
	return boundMode, isWorking, isWaiting
}

// renderChannelLiveActivityBar renders the upgraded Raft-style live OAR activity strip above the composer.
func (pg *Page) renderChannelLiveActivityBar(s *shell.Shell, p design.Palette, channelID string, sessions []protocol.SessionView) {
	presences := ActiveChannelPresences(sessions)
	if len(presences) == 0 {
		return
	}
	zh := isChannelZh(s)
	myui.Column().
		Label("channel-presence-strip").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.PaddingBottom(6), style.Gap(4)).
		Children(func() {
			for _, pr := range presences {
				cur := pr
				dot := p.Leaf
				rowBg := p.Side
				borderCol := p.Line
				if cur.WaitingPerm || !cur.Active {
					dot = p.Wheat
					rowBg = p.WarnSoft
					borderCol = p.Wheat.Alpha(0.45)
				}
				elapsed := formatElapsedShort(cur.Since)
				myui.Row().
					Label("channel-activity-"+cur.SessionID).
					Style(
						style.Width(style.Percent(100)),
						style.MinWidth(0),
						style.Padding(5, 10, 5, 10),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Radius(design.DefaultRadii.MD),
						style.Background(rowBg),
						style.BorderWidth(1),
						style.BorderColor(borderCol),
					).
					Children(func() {
						myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(7), style.Align(style.Center)).Children(func() {
							design.StatusDot(7, dot)
							design.Text(cur.Name, design.RoleCaption, p, style.TextColor(p.Ink), style.FontWeight(design.FontWeightMedium), style.NoShrink(true), style.SingleLine(true))
							design.Ellipsis(cur.Status, design.RoleCaption, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0))
							if elapsed != "" {
								design.Text(elapsed, design.RoleCaption, p, style.TextColor(p.Faint), style.NoShrink(true), style.SingleLine(true))
							}
						})
						myui.Row().Style(style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
							if cur.WaitingPerm && channelID != "" {
								design.ActionButton(design.PickLocale(zh, "允许", "Allow"), design.ButtonPrimary, p).
									Label("channel-live-approve").
									Style(style.Height(22), style.PaddingX(8)).
									OnClick(func() { _ = pg.SendChannelBotCommand(s, channelID, "/approve") })
								design.ActionButton(design.PickLocale(zh, "拒绝", "Deny"), design.ButtonDanger, p).
									Label("channel-live-deny").
									Style(style.Height(22), style.PaddingX(8)).
									OnClick(func() { _ = pg.SendChannelBotCommand(s, channelID, "/deny") })
							}
							if cur.SessionID != "" {
								design.ActionButtonWithIcon("clock", design.PickLocale(zh, "轨迹", "Trace"), design.ButtonGhost, p).
									Label("channel-live-trace").
									Style(style.Height(22), style.PaddingX(6)).
									OnClick(func() {
										if s != nil {
											s.OpenTarget(shell.RouteSessions, cur.SessionID)
										}
									})
								if cur.Active {
									design.ActionButtonWithIcon("stop", design.PickLocale(zh, "停止", "Stop"), design.ButtonGhost, p).
										Label("channel-live-stop").
										Style(style.Height(22), style.PaddingX(6)).
										OnClick(func() { _ = pg.StopChannelSession(s, cur.SessionID) })
								}
							}
						})
					})
			}
		})
}

func (pg *Page) renderChannelPermActionRow(s *shell.Shell, p design.Palette, msg MessageView) {
	zh := isChannelZh(s)
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	localAction := ""
	if ux.resolvedPermMsgs != nil {
		localAction = ux.resolvedPermMsgs[msg.ID]
	}
	pg.extraMu.Unlock()

	if msg.PermResolved || localAction != "" {
		lbl := design.PickLocale(zh, "审批已处理", "Approval resolved")
		if localAction != "" {
			lbl = localAction
		}
		myui.Row().Label("channel-perm-resolved-"+string(msg.ID)).Style(style.PaddingTop(4), style.Align(style.Center), style.Gap(5)).Children(func() {
			design.Icon("check", 12, p.OkInk)
			design.Text(lbl, design.RoleCaption, p, style.TextColor(p.OkInk), style.SingleLine(true))
		})
		return
	}

	markResolved := func(label string) {
		pg.extraMu.Lock()
		u := getChannelUXLocked(ex)
		if u.resolvedPermMsgs == nil {
			u.resolvedPermMsgs = make(map[protocol.MessageId]string)
		}
		u.resolvedPermMsgs[msg.ID] = label
		u.optimisticRev++
		ex.timelineCacheValid = false
		pg.extraMu.Unlock()
		bumpChannelUI(s, ex)
	}

	myui.Row().
		Label("channel-perm-actions-"+string(msg.ID)).
		Style(style.Wrap(true), style.Gap(6), style.PaddingTop(4), style.Align(style.Center)).
		Children(func() {
			design.ActionButtonWithIcon("check", design.PickLocale(zh, "允许本次", "Approve"), design.ButtonPrimary, p).
				Label("channel-perm-approve-"+string(msg.ID)).
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() {
					markResolved(design.PickLocale(zh, "已允许本次", "Approved once"))
					_ = pg.SendChannelBotCommand(s, msg.ChannelID, "/approve")
				})
			design.ActionButton(design.PickLocale(zh, "始终允许", "Always Allow"), design.ButtonSecondary, p).
				Label("channel-perm-always-"+string(msg.ID)).
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() {
					markResolved(design.PickLocale(zh, "已始终允许", "Always allowed"))
					_ = pg.SendChannelBotCommand(s, msg.ChannelID, "/approve always")
				})
			design.ActionButtonWithIcon("close", design.PickLocale(zh, "拒绝", "Deny"), design.ButtonDanger, p).
				Label("channel-perm-deny-"+string(msg.ID)).
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() {
					markResolved(design.PickLocale(zh, "已拒绝", "Denied"))
					_ = pg.SendChannelBotCommand(s, msg.ChannelID, "/deny")
				})
		})
}
