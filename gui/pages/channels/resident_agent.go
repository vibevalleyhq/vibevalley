package channels

import (
	"context"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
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
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	anchorKey := ux.pendingAnchorKey
	anchorCh := ux.pendingAnchorChannel
	if anchorKey == "" {
		pg.extraMu.Unlock()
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
		pg.extraMu.Unlock()
		list.ScrollTo(anchorIdx, style.Start)
		return
	}
	pg.extraMu.Unlock()
}

// BindChannelAgentAndRepo updates a channel's bound resident agent and/or linked repository.
func (pg *Page) BindChannelAgentAndRepo(s *shell.Shell, channelID string, agentID, repo *string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	req := protocol.ChannelUpdateInput{
		Id:           channelID,
		Orchestrator: agentID,
		Repo:         repo,
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelUpdate.Op(), req)
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

func (pg *Page) ensureChannelBindingMetaLoaded(s *shell.Shell, ex *channelComposerExtra) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	if ux.bindingMetaLoaded {
		pg.extraMu.Unlock()
		return
	}
	ux.bindingMetaLoaded = true
	tg := ux.tasks
	pg.extraMu.Unlock()

	fetch := func(ctx context.Context) {
		var agents []protocol.Agent
		var repos []protocol.RepoSummary
		if s.Store != nil && s.Store.Catalog != nil {
			agents, _ = s.Store.Catalog.LoadAgents(ctx)
			repos, _ = s.Store.Catalog.LoadRepos(ctx)
		} else {
			agents, _ = shell.CallRPC[[]protocol.Agent](ctx, s, protocol.EndpointAgentList, nil)
			repos, _ = shell.CallRPC[[]protocol.RepoSummary](ctx, s, protocol.EndpointRepoList, nil)
		}
		pg.extraMu.Lock()
		u := getChannelUXLocked(ex)
		u.cachedAgents = agents
		u.cachedRepos = repos
		pg.extraMu.Unlock()
		if platform.IsAppRunning() && s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { pg.bump(s) })
		}
	}
	if platform.IsAppRunning() && tg != nil {
		tg.Go("channels.binding-meta", fetch)
	} else {
		fetch(context.Background())
	}
}

func (pg *Page) availableChannelAgents(ex *channelComposerExtra) []protocol.Agent {
	pg.extraMu.Lock()
	cached := append([]protocol.Agent(nil), getChannelUXLocked(ex).cachedAgents...)
	pg.extraMu.Unlock()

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
	s *shell.Shell,
	p design.Palette,
	ex *channelComposerExtra,
	activeCh *protocol.Channel,
	activeID string,
) {
	if activeCh == nil || activeCh.Type == protocol.ChannelTypeThread || activeID == "" {
		return
	}
	pg.extraMu.Lock()
	popSig := getChannelUXLocked(ex).bindPopoverSig
	pg.extraMu.Unlock()

	boundID := ""
	if activeCh.Orchestrator != nil {
		boundID = strings.TrimSpace(*activeCh.Orchestrator)
	}
	var sessions []protocol.SessionView
	if s != nil && s.Bridge != nil {
		if ss := s.Bridge.Sessions(); ss != nil {
			sessions = ss.Sessions
		}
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
			pg.ensureChannelBindingMetaLoaded(s, ex)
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
	s *shell.Shell,
	p design.Palette,
	ex *channelComposerExtra,
	activeCh *protocol.Channel,
	activeID string,
	popSig *myui.Signal[bool],
) {
	pg.ensureChannelBindingMetaLoaded(s, ex)
	agents := pg.availableChannelAgents(ex)
	pg.extraMu.Lock()
	repos := append([]protocol.RepoSummary(nil), getChannelUXLocked(ex).cachedRepos...)
	pg.extraMu.Unlock()

	curAgent := ""
	curRepo := ""
	if activeCh != nil {
		if activeCh.Orchestrator != nil {
			curAgent = strings.TrimSpace(*activeCh.Orchestrator)
		}
		if activeCh.Repo != nil {
			curRepo = strings.TrimSpace(*activeCh.Repo)
		}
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
							empty := ""
							_ = pg.BindChannelAgentAndRepo(s, activeID, &empty, nil)
							if popSig != nil {
								popSig.Set(false)
							}
						})
				}
			})

			for _, ag := range agents {
				cur := ag
				selected := strings.EqualFold(cur.Id, curAgent)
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
						idCopy := cur.Id
						_ = pg.BindChannelAgentAndRepo(s, activeID, &idCopy, nil)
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
				if s != nil && s.Bridge != nil {
					if ss := s.Bridge.Sessions(); ss != nil {
						sessions = ss.Sessions
					}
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
									s.OpenTarget(shell.RouteAgents, curAgent)
								}
							})
					})
				})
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
							_ = pg.BindChannelAgentAndRepo(s, activeID, nil, &empty)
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
								_ = pg.BindChannelAgentAndRepo(s, activeID, nil, &rc)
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
