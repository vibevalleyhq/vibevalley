package channels

import (
	"context"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) applyPendingTimelineAnchor(
	ex *channelComposerExtra,
	list *myui.ListElement[chanTimelineRow, string],
	rows []chanTimelineRow,
) {
	if list == nil || len(rows) == 0 {
		return
	}
	ux := getChannelUX(ex)
	anchorKey := ux.pendingAnchorKey
	anchorCh := ux.pendingAnchorChannel
	if anchorKey == "" {
		return
	}
	firstMsgIdx := 0
	if rows[0].kind == chanRowLoadEarlier {
		firstMsgIdx = 1
	}
	anchorIdx := -1
	for i, row := range rows {
		if row.key == anchorKey {
			anchorIdx = i
			break
		}
	}
	if anchorIdx > firstMsgIdx && (anchorCh == "" || rows[0].activeID == anchorCh) {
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
	req := protocol.ChannelUpdateInput{
		Id:   channelID,
		Repo: repo,
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelUpdate, req)
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

// BindChannelMachine updates a channel's target execution machine.
func (pg *Page) BindChannelMachine(s *state.App, channelID, machineID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	id := strings.TrimSpace(machineID)
	req := protocol.ChannelUpdateInput{
		Id:        channelID,
		MachineId: &id,
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelUpdate, req)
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

	hasOrch := false
	out := make([]protocol.Agent, 0, len(cached)+1)
	for _, ag := range cached {
		if !ag.Enabled {
			continue
		}
		if ag.Id == "orchestrator" {
			hasOrch = true
		}
		out = append(out, ag)
	}
	if !hasOrch {
		out = append([]protocol.Agent{{
			Id:      "orchestrator",
			Name:    locales.ChannelsOrchestrator(),
			Role:    protocol.AgentRoleOrchestrator,
			Enabled: true,
		}}, out...)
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

func (pg *Page) renderChannelResidentAgentChip(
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

	boundID := ""
	if members := channelAgentMemberIDs(activeCh); len(members) > 0 {
		boundID = members[0]
	}
	var sessions []protocol.SessionView
	if ss := sessionsSliceGet(s); ss != nil {
		sessions = ss.Sessions
	}
	permMode, isWorking, isWaiting := resolveChannelLivePermMode(activeCh, sessions)

	trigger := myui.ButtonBase().
		Label("channel-bind-agent-trigger").
		Style(
			style.Direction(style.Horizontal),
			style.Height(28),
			style.PaddingX(8),
			style.Gap(5),
			style.NoShrink(true),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			popSig.Set(!popSig.Peek())
		}).
		Children(func() {
			if boundID == "" {
				design.Icon("add", 12, p.Muted)
				design.Text(locales.ChannelsBindAgent(), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
				return
			}
			label := pg.resolveBoundAgentDisplay(ex, boundID)
			design.AgentAvatar(label, "orchestrator", 18, p)
			design.Ellipsis(label, design.RoleMuted, p, style.TextColor(p.Ink), style.MaxWidth(104), style.FontWeight(design.FontWeightMedium))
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
	design.Popover(trigger, popSig, design.PopoverOptions{Width: 288, Placement: &place}, func() {
		pg.renderChannelResidentBindingMenu(s, p, ex, activeCh, activeID, popSig)
	}, p)
}

func (pg *Page) renderChannelResidentBindingMenu(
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
	curAgent := ""
	if len(curMembers) > 0 {
		curAgent = curMembers[0]
	}
	curMemberSet := make(map[string]bool, len(curMembers))
	for _, id := range curMembers {
		curMemberSet[strings.ToLower(id)] = true
	}
	curRepo := ""
	if activeCh != nil && activeCh.Repo != nil {
		curRepo = strings.TrimSpace(*activeCh.Repo)
	}

	myui.Column().
		Label("channel-resident-binding-menu").
		Style(style.Width(style.Percent(100)), style.Padding(6), style.Gap(6)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Text(locales.ChannelsResidentAgent(), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
				if curAgent != "" {
					design.ActionButton(locales.ChannelsUnbindAgent(), design.ButtonGhost, p).
						Label("channel-unbind-agent").
						OnClick(func() {
							for _, mid := range curMembers {
								_ = pg.RemoveChannelMember(s, activeID, protocol.ParticipantAgent(mid).String())
							}
							if popSig != nil {
								popSig.Set(false)
							}
						})
				}
			})

			for _, ag := range agents {
				cur := ag
				selected := curMemberSet[strings.ToLower(cur.Id)]
				bg := style.Transparent
				if selected {
					bg = p.Selected
				}
				myui.ButtonBase().
					Label("channel-bind-agent-"+cur.Id).
					Style(
						style.Direction(style.Horizontal),
						style.Width(style.Percent(100)),
						style.Height(28),
						style.PaddingX(8),
						style.Gap(6),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.SM),
						style.Background(bg),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						pid := protocol.ParticipantAgent(cur.Id).String()
						if selected {
							_ = pg.RemoveChannelMember(s, activeID, pid)
						} else {
							_ = pg.AddChannelMember(s, activeID, pid)
						}
						if popSig != nil {
							popSig.Set(false)
						}
					}).
					Children(func() {
						name := cur.Name
						if strings.TrimSpace(name) == "" {
							name = cur.Id
						}
						design.AgentAvatar(name, string(cur.Role), 16, p)
						design.Ellipsis(name, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
						if selected {
							design.Icon("check", 12, p.Accent)
						}
					})
			}

			if curAgent != "" {
				zh := isChannelZh(s)
				var sessions []protocol.SessionView
				if ss := sessionsSlicePeek(s); ss != nil {
					sessions = ss.Sessions
				}
				curMode, isWorking, _ := resolveChannelLivePermMode(activeCh, sessions)
				curModeShort := channelPermModeShortLabel(curMode)
				myui.Column().Style(style.Width(style.Percent(100)), style.PaddingTop(6), style.Gap(6), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
					design.Text(design.PickLocale(zh, "Bot 权限与控制", "Bot Controls"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
					myui.Row().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
						for _, m := range []string{"plan", "edits", "ask", "bypass"} {
							modeVal := m
							sel := curModeShort == modeVal
							bg := p.Page
							fg := p.Muted
							border := p.Line
							if sel {
								bg = p.Selected
								fg = p.Accent
								border = p.Accent
							}
							myui.ButtonBase().
								Label("channel-bot-mode-"+modeVal).
								Style(
									style.Grow(1),
									style.Height(24),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.Radius(design.DefaultRadii.SM),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Hover(style.Background(p.Hover)),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									_ = pg.SendChannelBotCommand(s, activeID, "/mode "+modeVal)
									if popSig != nil {
										popSig.Set(false)
									}
								}).
								Children(func() {
									design.Text(modeVal, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
								})
						}
					})
					myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(4)).Children(func() {
						design.ActionButton(design.PickLocale(zh, "状态", "Status"), design.ButtonSecondary, p).
							Label("channel-bot-cmd-status").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								_ = pg.SendChannelBotCommand(s, activeID, "/status")
								if popSig != nil {
									popSig.Set(false)
								}
							})
						design.ActionButton(design.PickLocale(zh, "重置", "Reset"), design.ButtonSecondary, p).
							Label("channel-bot-cmd-reset").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								_ = pg.SendChannelBotCommand(s, activeID, "/reset")
								if popSig != nil {
									popSig.Set(false)
								}
							})
						if isWorking {
							design.ActionButton(design.PickLocale(zh, "停止", "Stop"), design.ButtonDanger, p).
								Label("channel-bot-cmd-stop").
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									_ = pg.SendChannelBotCommand(s, activeID, "/stop")
									if popSig != nil {
										popSig.Set(false)
									}
								})
						}
						design.ActionButtonWithIcon("settings", design.PickLocale(zh, "配置 Agent", "Configure"), design.ButtonGhost, p).
							Label("channel-configure-agent").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								if popSig != nil {
									popSig.Set(false)
								}
								if s != nil {
									s.OpenTarget(state.RouteAgents, curAgent)
								}
							})
					})
				})
			}

			if curAgent != "" {
				pg.renderChannelMachineSection(s, p, activeCh, activeID, popSig)
			}

			if len(repos) > 0 {
				myui.Column().Style(style.Width(style.Percent(100)), style.PaddingTop(6), style.Gap(4), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
					design.Text(locales.ChannelsLinkedRepo(), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
					noneSelected := curRepo == ""
					noneBg := style.Transparent
					if noneSelected {
						noneBg = p.Selected
					}
					myui.ButtonBase().
						Label("channel-bind-repo-none").
						Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(26), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Background(noneBg), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() {
							empty := ""
							_ = pg.BindChannelRepo(s, activeID, &empty)
						}).
						Children(func() {
							design.Ellipsis(locales.ChannelsNoRepo(), design.RoleCaption, p, style.Grow(1), style.MinWidth(0))
							if noneSelected {
								design.Icon("check", 11, p.Accent)
							}
						})
					for _, rp := range repos {
						rName := rp.Name
						sel := rName == curRepo
						rBg := style.Transparent
						if sel {
							rBg = p.Selected
						}
						myui.ButtonBase().
							Label("channel-bind-repo-"+rName).
							Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(26), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Background(rBg), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								rc := rName
								_ = pg.BindChannelRepo(s, activeID, &rc)
							}).
							Children(func() {
								design.Icon("folder", 12, p.Muted)
								design.Ellipsis(rName, design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
								if sel {
									design.Icon("check", 11, p.Accent)
								}
							})
					}
				})
			}
		})
}

func (pg *Page) renderChannelMachineSection(
	s *state.App,
	p design.Palette,
	activeCh *protocol.Channel,
	activeID string,
	popSig *myui.Signal[bool],
) {
	zh := isChannelZh(s)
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
		machines = append([]protocol.Machine{{
			Id:     protocol.LocalMachineId,
			Name:   design.PickLocale(zh, "本机", "Local"),
			Online: true,
		}}, machines...)
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.PaddingTop(6), style.Gap(4), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
		design.Text(design.PickLocale(zh, "执行机器", "Execution Machine"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
		for _, m := range machines {
			item := m
			sel := item.Id == curMachine
			bg := style.Transparent
			if sel {
				bg = p.Selected
			}
			label := strings.TrimSpace(item.Name)
			if label == "" {
				label = item.Id
			}
			if item.Id == protocol.LocalMachineId {
				label = design.PickLocale(zh, "本机 (local)", "Local (local)")
			}
			dot := p.Leaf
			if !item.Online && item.Id != protocol.LocalMachineId {
				dot = p.Faint
			}
			myui.ButtonBase().
				Label("channel-bind-machine-"+item.Id).
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Height(26),
					style.PaddingX(8),
					style.Gap(6),
					style.Align(style.Center),
					style.Radius(design.DefaultRadii.SM),
					style.Background(bg),
					style.Hover(style.Background(p.Hover)),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					_ = pg.BindChannelMachine(s, activeID, item.Id)
					if popSig != nil {
						popSig.Set(false)
					}
				}).
				Children(func() {
					myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
					design.Ellipsis(label, design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
					if sel {
						design.Icon("check", 11, p.Accent)
					}
				})
		}
	})
}
