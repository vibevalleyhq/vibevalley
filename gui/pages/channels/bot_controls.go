package channels

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

// SendChannelBotCommand posts a zero-token channel slash command (e.g. /mode, /approve, /deny, /stop, /reset)
// without disturbing the user's current composer draft.
func (pg *Page) SendChannelBotCommand(s *state.App, channelID, cmd string) error {
	trimmed := strings.TrimSpace(cmd)
	if s == nil || s.Bridge == nil || strings.TrimSpace(channelID) == "" || trimmed == "" {
		return nil
	}
	sk := xid.Prefixed("ui-cmd")
	req := protocol.SayRequest{
		Id:      strings.TrimSpace(channelID),
		Text:    trimmed,
		SendKey: &sk,
	}
	var callErr error
	s.CallOpVoid("channels-bot-cmd-"+channelID, 10*time.Second, protocol.OpChannelMessageSend, req, func(err error) {
		callErr = err
		if err != nil {
			pg.setChannelNotice(s, err, "")
		}
	})
	return callErr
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
	for _, sv := range filterSessionsForChannel(sessions, activeCh.Id) {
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
func (pg *Page) renderChannelLiveActivityBar(s *state.App, p design.Palette, channelID string, sessions []protocol.SessionView) {
	presences := ActiveChannelPresences(sessions)
	if len(presences) == 0 {
		return
	}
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
								design.ActionButton(locales.ChannelsAllow(), design.ButtonPrimary, p).
									Label("channel-live-approve").
									Style(style.Height(22), style.PaddingX(8)).
									OnClick(func() { _ = pg.SendChannelBotCommand(s, channelID, "/approve") })
								design.ActionButton(locales.ChatDeny(), design.ButtonDanger, p).
									Label("channel-live-deny").
									Style(style.Height(22), style.PaddingX(8)).
									OnClick(func() { _ = pg.SendChannelBotCommand(s, channelID, "/deny") })
							}
							if cur.SessionID != "" {
								design.ActionButtonWithIcon("clock", locales.ChannelsTrace(), design.ButtonGhost, p).
									Label("channel-live-trace").
									Style(style.Height(22), style.PaddingX(6)).
									OnClick(func() {
										if s != nil {
											s.OpenSession(cur.SessionID)
										}
									})
								if cur.Active {
									design.ActionButtonWithIcon("stop", locales.ChannelsStop(), design.ButtonGhost, p).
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

func (pg *Page) renderChannelPermActionRow(s *state.App, p design.Palette, msg MessageView) {
	ex := pg.getExtra()
	ux := getChannelUX(ex)
	localAction := ""
	if ux.resolvedPermMsgs != nil {
		localAction = ux.resolvedPermMsgs[msg.ID]
	}

	if msg.PermResolved || localAction != "" {
		lbl := locales.ChannelsApprovalResolved()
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
		u := getChannelUX(ex)
		if u.resolvedPermMsgs == nil {
			u.resolvedPermMsgs = make(map[protocol.MessageId]string)
		}
		u.resolvedPermMsgs[msg.ID] = label
		u.optimisticRev++
		ex.timelineCacheValid = false
		bumpChannelUI(s, ex)
	}

	myui.Row().
		Label("channel-perm-actions-"+string(msg.ID)).
		Style(style.Wrap(true), style.Gap(6), style.PaddingTop(4), style.Align(style.Center)).
		Children(func() {
			design.ActionButtonWithIcon("check", locales.ChannelsApprove(), design.ButtonPrimary, p).
				Label("channel-perm-approve-"+string(msg.ID)).
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() {
					markResolved(locales.ChannelsApprovedOnce())
					_ = pg.SendChannelBotCommand(s, msg.ChannelID, "/approve")
				})
			design.ActionButton(locales.ChannelsAlwaysAllow(), design.ButtonSecondary, p).
				Label("channel-perm-always-"+string(msg.ID)).
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() {
					markResolved(locales.ChannelsAlwaysAllowed())
					_ = pg.SendChannelBotCommand(s, msg.ChannelID, "/approve always")
				})
			design.ActionButtonWithIcon("close", locales.ChatDeny(), design.ButtonDanger, p).
				Label("channel-perm-deny-"+string(msg.ID)).
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() {
					markResolved(locales.ChatDenied())
					_ = pg.SendChannelBotCommand(s, msg.ChannelID, "/deny")
				})
		})
}

func (pg *Page) applyPendingTimelineAnchor(
	ex *channelComposerExtra,
	list *myui.ListElement[chanTimelineRow, string],
	rows []chanTimelineRow,
) {
	if list == nil || len(rows) == 0 {
		return
	}
	ux := getChannelUX(ex)
	if ux.pendingAnchorKey == "" {
		return
	}
	firstMsgIdx := 0
	if rows[0].kind == chanRowLoadEarlier {
		firstMsgIdx = 1
	}
	anchorIdx := -1
	for i, row := range rows {
		if row.key == ux.pendingAnchorKey {
			anchorIdx = i
			break
		}
	}
	if anchorIdx > firstMsgIdx && (ux.pendingAnchorChannel == "" || rows[0].activeID == ux.pendingAnchorChannel) {
		ux.pendingAnchorKey = ""
		ux.pendingAnchorChannel = ""
		list.ScrollTo(anchorIdx, style.Start)
	}
}

// BindChannelRepo updates a channel's linked repository.
func (pg *Page) BindChannelRepo(s *state.App, channelID string, repo *string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelUpdate, protocol.ChannelUpdateInput{Id: channelID, Repo: repo})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

// BindChannelMachine updates a channel's target execution machine.
func (pg *Page) BindChannelMachine(s *state.App, channelID, machineID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	id := strings.TrimSpace(machineID)
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelUpdate, protocol.ChannelUpdateInput{Id: channelID, MachineId: &id})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

func (pg *Page) bindingMeta(ex *channelComposerExtra) bindingMetaAsyncResult {
	if ex == nil || ex.bindingAsync == nil {
		return bindingMetaAsyncResult{}
	}
	return ex.bindingAsync.Peek()
}

func (pg *Page) availableChannelAgents(ex *channelComposerExtra) []protocol.Agent {
	cached := pg.bindingMeta(ex).agents
	out := make([]protocol.Agent, 0, len(cached))
	for _, ag := range cached {
		if !ag.Enabled || strings.EqualFold(ag.Id, "orchestrator") {
			continue
		}
		out = append(out, ag)
	}
	return out
}

func (pg *Page) availableChannelRepos(ex *channelComposerExtra) []protocol.RepoSummary {
	return append([]protocol.RepoSummary(nil), pg.bindingMeta(ex).repos...)
}

func (pg *Page) resolveBoundAgentDisplay(ex *channelComposerExtra, agentID string) string {
	for _, ag := range pg.availableChannelAgents(ex) {
		if strings.EqualFold(ag.Id, agentID) {
			if strings.TrimSpace(ag.Name) != "" {
				return ag.Name
			}
			return ag.Id
		}
	}
	return agentID
}

func replyPolicyShortLabel(pol protocol.ChannelReplyPolicy) string {
	switch pol {
	case protocol.ChannelReplyPolicyAuto:
		return "auto"
	case protocol.ChannelReplyPolicyMute:
		return "mute"
	default:
		return "@mention"
	}
}

func (pg *Page) renderChannelBotsChip(
	s *state.App,
	p design.Palette,
	ex *channelComposerExtra,
	activeCh *protocol.Channel,
	activeID string,
) {
	if activeCh == nil || activeCh.Type == protocol.ChannelTypeThread || activeID == "" {
		return
	}
	popSig := getChannelUX(ex).bindPopoverSig
	members := channelAgentMemberIDs(activeCh)
	var sessions []protocol.SessionView
	if ss := sessionsSliceGet(s); ss != nil {
		sessions = ss.Sessions
	}
	permMode, isWorking, isWaiting := resolveChannelLivePermMode(activeCh, sessions)

	trigger := myui.ButtonBase().
		Label("channel-bind-agent-trigger").
		Style(
			style.Direction(style.Horizontal), style.Height(28), style.PaddingX(8), style.Gap(5),
			style.NoShrink(true), style.Align(style.Center), style.Radius(design.DefaultRadii.MD),
			style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
			style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer),
		).
		OnClick(func() { popSig.Set(!popSig.Peek()) }).
		Children(func() {
			if len(members) == 0 {
				design.Icon("add", 12, p.Muted)
				design.Text("Bots", design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
				return
			}
			label := pg.resolveBoundAgentDisplay(ex, members[0])
			if len(members) > 1 {
				label = fmt.Sprintf("%s +%d", label, len(members)-1)
			}
			design.AgentAvatar(label, "bot", 18, p)
			design.Ellipsis(label, design.RoleMuted, p, style.TextColor(p.Ink), style.MaxWidth(120), style.FontWeight(design.FontWeightMedium))
			myui.Box().Style(style.Radius(4), style.Background(p.Hover), style.PaddingX(5), style.PaddingY(1), style.NoShrink(true)).Children(func() {
				design.Text(channelPermModeShortLabel(permMode), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
			})
			if activeCh.MachineId != nil {
				if mid := strings.TrimSpace(*activeCh.MachineId); mid != "" && mid != protocol.LocalMachineId {
					myui.Box().Label("channel-active-machine-pill").Style(style.Radius(4), style.Background(p.Selected), style.PaddingX(5), style.PaddingY(1), style.NoShrink(true)).Children(func() {
						design.Ellipsis(mid, design.RoleCaption, p, style.TextColor(p.Accent), style.MaxWidth(72))
					})
				}
			}
			if isWaiting {
				myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(p.Wheat), style.NoShrink(true))
			} else if isWorking {
				myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(p.Leaf), style.NoShrink(true))
			}
		})

	place := myui.Placement{Side: myui.SideBottom, Align: style.End}
	design.Popover(trigger, popSig, design.PopoverOptions{Width: 320, Placement: &place}, func() {
		pg.renderChannelBotsMenu(s, p, ex, activeCh, activeID, popSig)
	}, p)
}

func (pg *Page) renderChannelBotsMenu(
	s *state.App,
	p design.Palette,
	ex *channelComposerExtra,
	activeCh *protocol.Channel,
	activeID string,
	popSig *myui.Signal[bool],
) {
	agents := pg.availableChannelAgents(ex)
	repos := pg.availableChannelRepos(ex)
	curMembers := channelAgentMemberIDs(activeCh)
	curMemberSet := make(map[string]bool, len(curMembers))
	for _, id := range curMembers {
		curMemberSet[strings.ToLower(id)] = true
	}
	curRepo := ""
	if activeCh != nil && activeCh.Repo != nil {
		curRepo = strings.TrimSpace(*activeCh.Repo)
	}

	myui.Column().Label("channel-bots-menu").Style(style.Width(style.Percent(100)), style.Padding(6), style.Gap(6)).Children(func() {
		design.Text(locales.ChannelsChannelAgents(), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
		for _, ag := range agents {
			cur := ag
			pid := protocol.ParticipantAgent(cur.Id).String()
			selected := curMemberSet[strings.ToLower(cur.Id)]
			curPol := protocol.ChannelReplyPolicyMention
			if activeCh != nil && activeCh.BotPolicies != nil {
				if pol, ok := activeCh.BotPolicies[cur.Id]; ok && pol != "" {
					curPol = pol
				}
			}
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
				bg := style.Transparent
				if selected {
					bg = p.Selected
				}
				myui.ButtonBase().
					Label("channel-bind-agent-"+cur.Id).
					Style(
						style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(28),
						style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Justify(style.Start), style.Radius(design.DefaultRadii.SM),
						style.Background(bg), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if selected {
							_ = pg.RemoveChannelMember(s, activeID, pid)
						} else {
							_ = pg.AddChannelMemberWithPolicy(s, activeID, pid, protocol.ChannelReplyPolicyMention)
						}
					}).
					Children(func() {
						name := strings.TrimSpace(cur.Name)
						if name == "" {
							name = cur.Id
						}
						design.AgentAvatar(name, "bot", 16, p)
						design.Ellipsis(name, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
						if selected {
							design.Icon("check", 12, p.Accent)
						}
					})
				if selected {
					myui.Row().Style(style.Width(style.Percent(100)), style.PaddingLeft(24), style.Gap(4)).Children(func() {
						for _, pol := range []protocol.ChannelReplyPolicy{
							protocol.ChannelReplyPolicyAuto,
							protocol.ChannelReplyPolicyMention,
							protocol.ChannelReplyPolicyMute,
						} {
							pv := pol
							active := curPol == pv
							pbg, pfg, pbd := p.Page, p.Muted, p.Line
							if active {
								pbg, pfg, pbd = p.Selected, p.Accent, p.Accent
							}
							myui.ButtonBase().
								Label("channel-bot-policy-"+cur.Id+"-"+string(pv)).
								Style(
									style.Height(20), style.PaddingX(6), style.Align(style.Center), style.Justify(style.Center),
									style.Radius(design.DefaultRadii.SM), style.Background(pbg), style.BorderWidth(1), style.BorderColor(pbd),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() { _ = pg.AddChannelMemberWithPolicy(s, activeID, pid, pv) }).
								Children(func() {
									design.Text(replyPolicyShortLabel(pv), design.RoleCaption, p, style.TextColor(pfg), style.SingleLine(true))
								})
						}
					})
				}
			})
		}

		if len(curMembers) > 0 {
			pg.renderChannelBotControlsSection(s, p, activeCh, activeID, curMembers[0], popSig)
			pg.renderChannelMachineSection(s, p, activeCh, activeID, popSig)
		}
		if len(repos) > 0 {
			pg.renderChannelRepoSection(s, p, activeID, curRepo, repos)
		}
	})
}

func (pg *Page) renderChannelBotControlsSection(s *state.App, p design.Palette, activeCh *protocol.Channel, activeID, firstBot string, popSig *myui.Signal[bool]) {
	var sessions []protocol.SessionView
	if ss := sessionsSlicePeek(s); ss != nil {
		sessions = ss.Sessions
	}
	curMode, isWorking, _ := resolveChannelLivePermMode(activeCh, sessions)
	curModeShort := channelPermModeShortLabel(curMode)
	myui.Column().Style(style.Width(style.Percent(100)), style.PaddingTop(6), style.Gap(6), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
		design.Text(locales.ChannelsBotControls(), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
			for _, m := range []string{"plan", "edits", "ask", "bypass"} {
				modeVal := m
				bg, fg, border := p.Page, p.Muted, p.Line
				if curModeShort == modeVal {
					bg, fg, border = p.Selected, p.Accent, p.Accent
				}
				myui.ButtonBase().
					Label("channel-bot-mode-"+modeVal).
					Style(
						style.Grow(1), style.Height(24), style.Align(style.Center), style.Justify(style.Center),
						style.Radius(design.DefaultRadii.SM), style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
						style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						_ = pg.SendChannelBotCommand(s, activeID, "/mode "+modeVal)
						if popSig != nil {
							popSig.Set(false)
						}
					}).
					Children(func() { design.Text(modeVal, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true)) })
			}
		})
		myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(4)).Children(func() {
			design.ActionButton(locales.BoardLookStatus(), design.ButtonSecondary, p).Label("channel-bot-cmd-status").Style(style.Height(24), style.PaddingX(8)).OnClick(func() {
				_ = pg.SendChannelBotCommand(s, activeID, "/status")
				if popSig != nil {
					popSig.Set(false)
				}
			})
			design.ActionButton(locales.BoardLookReset(), design.ButtonSecondary, p).Label("channel-bot-cmd-reset").Style(style.Height(24), style.PaddingX(8)).OnClick(func() {
				_ = pg.SendChannelBotCommand(s, activeID, "/reset")
				if popSig != nil {
					popSig.Set(false)
				}
			})
			if isWorking {
				design.ActionButton(locales.ChannelsStop(), design.ButtonDanger, p).Label("channel-bot-cmd-stop").Style(style.Height(24), style.PaddingX(8)).OnClick(func() {
					_ = pg.SendChannelBotCommand(s, activeID, "/stop")
					if popSig != nil {
						popSig.Set(false)
					}
				})
			}
			design.ActionButtonWithIcon("settings", locales.ChannelsConfigure(), design.ButtonGhost, p).Label("channel-configure-agent").Style(style.Height(24), style.PaddingX(8)).OnClick(func() {
				if popSig != nil {
					popSig.Set(false)
				}
				if s != nil {
					s.OpenTarget(state.RouteAgents, firstBot)
				}
			})
		})
	})
}

func (pg *Page) renderChannelRepoSection(s *state.App, p design.Palette, activeID, curRepo string, repos []protocol.RepoSummary) {
	myui.Column().Style(style.Width(style.Percent(100)), style.PaddingTop(6), style.Gap(4), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
		design.Text(locales.ChannelsLinkedRepo(), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
		noneBg := style.Transparent
		if curRepo == "" {
			noneBg = p.Selected
		}
		myui.ButtonBase().Label("channel-bind-repo-none").Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(26), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Background(noneBg), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).OnClick(func() {
			empty := ""
			_ = pg.BindChannelRepo(s, activeID, &empty)
		}).Children(func() {
			design.Ellipsis(locales.ChannelsNoRepo(), design.RoleCaption, p, style.Grow(1), style.MinWidth(0))
			if curRepo == "" {
				design.Icon("check", 11, p.Accent)
			}
		})
		for _, rp := range repos {
			rName := rp.Name
			rBg := style.Transparent
			if rName == curRepo {
				rBg = p.Selected
			}
			myui.ButtonBase().Label("channel-bind-repo-"+rName).Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(26), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Background(rBg), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).OnClick(func() {
				rc := rName
				_ = pg.BindChannelRepo(s, activeID, &rc)
			}).Children(func() {
				design.Icon("folder", 12, p.Muted)
				design.Ellipsis(rName, design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
				if rName == curRepo {
					design.Icon("check", 11, p.Accent)
				}
			})
		}
	})
}

func (pg *Page) renderChannelMachineSection(s *state.App, p design.Palette, activeCh *protocol.Channel, activeID string, popSig *myui.Signal[bool]) {
	curMachine := protocol.LocalMachineId
	if activeCh != nil && activeCh.MachineId != nil && strings.TrimSpace(*activeCh.MachineId) != "" {
		curMachine = strings.TrimSpace(*activeCh.MachineId)
	}
	var machines []protocol.Machine
	if ss := sessionsSlicePeek(s); ss != nil {
		machines = ss.Machines
	}
	hasLocal := false
	for _, m := range machines {
		if m.Id == protocol.LocalMachineId {
			hasLocal = true
			break
		}
	}
	if !hasLocal {
		machines = append([]protocol.Machine{{Id: protocol.LocalMachineId, Name: locales.RuntimesLocal(), Online: true}}, machines...)
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.PaddingTop(6), style.Gap(4), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
		design.Text(locales.ChatExecutionMachine(), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
		for _, m := range machines {
			item := m
			bg := style.Transparent
			if item.Id == curMachine {
				bg = p.Selected
			}
			label := strings.TrimSpace(item.Name)
			if label == "" {
				label = item.Id
			}
			if item.Id == protocol.LocalMachineId {
				label = locales.ChannelsLocalLocal()
			}
			dot := p.Leaf
			if !item.Online && item.Id != protocol.LocalMachineId {
				dot = p.Faint
			}
			myui.ButtonBase().Label("channel-bind-machine-"+item.Id).Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(26), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Background(bg), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).OnClick(func() {
				_ = pg.BindChannelMachine(s, activeID, item.Id)
				if popSig != nil {
					popSig.Set(false)
				}
			}).Children(func() {
				myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
				design.Ellipsis(label, design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
				if item.Id == curMachine {
					design.Icon("check", 11, p.Accent)
				}
			})
		}
	})
}
