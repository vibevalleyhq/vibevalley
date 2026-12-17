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
	"vibevalley.dev/vibevalley/locales"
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
		_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelMessageSend.Op(), req)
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

// renderChannelUnaddressedHintBar renders an actionable one-click teammate dispatch strip when a user
// sends an un-@mentioned message in a 0-agent or multi-agent group channel, eliminating silent black holes.
func (pg *Page) renderChannelUnaddressedHintBar(
	s *shell.Shell,
	p design.Palette,
	ex *channelComposerExtra,
	tl TimelineSnapshot,
	chanSessions []protocol.SessionView,
) {
	if tl.ActiveCh == nil || tl.ActiveCh.Type != protocol.ChannelTypeChannel || len(tl.ChanMsgs) == 0 {
		return
	}
	for _, sv := range chanSessions {
		if sv.Phase.Tag == protocol.PhaseKindWorking {
			return
		}
	}
	allAgents := pg.availableChannelAgents(ex)
	inRoom := tl.ChannelAgents
	if len(inRoom) == 1 {
		return
	}
	lastMsg := tl.ChanMsgs[len(tl.ChanMsgs)-1]
	if lastMsg.Actor.Kind != protocol.ActorKindUser {
		return
	}
	trimmed := strings.TrimSpace(lastMsg.Text)
	if trimmed == "" || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "!") || strings.Contains(trimmed, "@") {
		return
	}
	if len(PartitionChannelReactions(lastMsg.Reactions).HandedBy) > 0 {
		return
	}

	pg.extraMu.Lock()
	dismissedID := getChannelUXLocked(ex).dismissedMentionHintMsgID
	pg.extraMu.Unlock()
	if dismissedID != "" && dismissedID == lastMsg.Id {
		return
	}

	zh := isChannelZh(s)
	candidates := inRoom
	promptLbl := design.PickLocale(zh, "群内有多位队友，点选一位即可接话：", "Multiple teammates in channel — pick one to reply:")
	if len(candidates) == 0 {
		candidates = allAgents
		promptLbl = design.PickLocale(zh, "当前频道暂无 AI 队友，点选即可拉入并回复：", "No AI teammate in channel yet — pick one to invite & reply:")
	}

	dismiss := func() {
		pg.extraMu.Lock()
		getChannelUXLocked(ex).dismissedMentionHintMsgID = lastMsg.Id
		pg.extraMu.Unlock()
		pg.bump(s)
	}

	myui.Row().
		Label("channel-mention-guide-bar").
		Style(
			style.Width(style.Percent(100)),
			style.MinWidth(0),
			style.MarginBottom(6),
			style.Padding(6, 8, 6, 10),
			style.Gap(6),
			style.Wrap(true),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
				design.Icon("mention", 13, p.Accent)
				if len(candidates) == 0 {
					design.Text(design.PickLocale(zh, "尚未启用任何 AI 队友，无法自动回复", "No enabled AI teammates in workspace yet"), design.RoleCaption, p, style.TextColor(p.Muted))
					design.ActionButton(design.PickLocale(zh, "前往队友页", "Open Teammates"), design.ButtonSecondary, p).
						Label("channel-guide-open-agents").
						Style(style.Height(22), style.PaddingX(8)).
						OnClick(func() {
							dismiss()
							if s != nil {
								s.Navigate(string(shell.RouteAgents))
							}
						})
					return
				}
				design.Text(promptLbl, design.RoleCaption, p, style.TextColor(p.Muted))
				limit := min(len(candidates), 4)
				for i := range limit {
					ag := candidates[i]
					handle := strings.TrimSpace(ag.Code)
					if handle == "" {
						handle = ag.Id
					}
					lbl := strings.TrimSpace(ag.Name)
					if lbl == "" {
						lbl = handle
					}
					myui.ButtonBase().
						Label("channel-quick-mention-"+ag.Id).
						Style(
							style.Direction(style.Horizontal),
							style.Height(22),
							style.PaddingX(8),
							style.Gap(4),
							style.Align(style.Center),
							style.Radius(11),
							style.Background(p.Accent.Alpha(0.12)),
							style.BorderWidth(1),
							style.BorderColor(p.Accent.Alpha(0.35)),
							style.Hover(style.Background(p.Accent.Alpha(0.2))),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							dismiss()
							pg.SetChannelReplyingMessage(s, &lastMsg)
							pg.SendChannelMessage(s, tl.ActiveID, "@"+handle+" "+trimmed, "")
						}).
						Children(func() {
							design.Text("@"+lbl, design.RoleCaption, p, style.TextColor(p.Accent), style.FontWeight(design.FontWeightMedium), style.SingleLine(true))
						})
				}
			})
			myui.ButtonBase().
				Label("channel-dismiss-mention-guide").
				Tooltip(locales.CommonClose()).
				Style(
					style.Width(20),
					style.Height(20),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(4),
					style.Hover(style.Background(p.Hover)),
					style.Cursor(style.CursorPointer),
				).
				OnClick(dismiss).
				Children(func() {
					design.Icon("close", 11, p.Muted)
				})
		})
}
