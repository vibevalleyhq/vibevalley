package channels

import (
	"context"
	"fmt"
	"slices"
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
	ex *channelUIState,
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

// BindChannelRepo updates a channel's linked repository.
func (pg *Page) BindChannelRepo(s *shell.Shell, channelID string, repo *string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	req := protocol.ChannelUpdateInput{
		Id:   channelID,
		Repo: repo,
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelUpdate.Op(), req)
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

// BindChannelMachine updates a channel's target execution machine.
func (pg *Page) BindChannelMachine(s *shell.Shell, channelID, machineID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	id := strings.TrimSpace(machineID)
	req := protocol.ChannelUpdateInput{
		Id:        channelID,
		MachineId: &id,
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelUpdate.Op(), req)
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

func (pg *Page) ensureChannelBindingMetaLoaded(s *shell.Shell, ex *channelUIState) {
	pg.loadChannelBindingMeta(s, ex, false)
}

func (pg *Page) loadChannelBindingMeta(s *shell.Shell, ex *channelUIState, forceRefresh bool) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	if ux.bindingMetaLoaded && !forceRefresh {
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
			if forceRefresh {
				agents, _ = s.Store.Catalog.RefreshAgents(ctx)
			} else {
				agents, _ = s.Store.Catalog.LoadAgents(ctx)
			}
			repos, _ = s.Store.Catalog.LoadRepos(ctx)
		} else {
			agents, _ = shell.CallServer[[]protocol.Agent](ctx, s, protocol.EndpointAgentList, nil)
			repos, _ = shell.CallServer[[]protocol.RepoSummary](ctx, s, protocol.EndpointRepoList, nil)
		}
		pg.extraMu.Lock()
		u := getChannelUXLocked(ex)
		u.cachedAgents = agents
		u.cachedRepos = repos
		ex.timelineCacheValid = false
		pg.extraMu.Unlock()
		if platform.IsAppRunning() && s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { pg.markViewDirty(s) })
		}
	}
	if platform.IsAppRunning() && tg != nil {
		tg.Go("channels.binding-meta", fetch)
	} else {
		fetch(context.Background())
	}
}

func (pg *Page) ensureChannelMemberProfilesFresh(s *shell.Shell, ex *channelUIState, activeCh *protocol.Channel) {
	if activeCh == nil || activeCh.Members == nil {
		return
	}
	pg.extraMu.Lock()
	u := getChannelUXLocked(ex)
	loaded := u.bindingMetaLoaded
	known := make(map[string]bool, len(u.cachedAgents))
	for _, ag := range u.cachedAgents {
		known[strings.ToLower(strings.TrimSpace(ag.Id))] = true
	}
	pg.extraMu.Unlock()
	if !loaded {
		pg.loadChannelBindingMeta(s, ex, false)
		return
	}
	for _, raw := range *activeCh.Members {
		if after, ok := strings.CutPrefix(strings.TrimSpace(raw), "agent:"); ok {
			id := strings.ToLower(strings.TrimSpace(after))
			if id != "" && id != "orchestrator" && !known[id] {
				pg.extraMu.Lock()
				u2 := getChannelUXLocked(ex)
				if u2.refreshedAgentIDs == nil {
					u2.refreshedAgentIDs = make(map[string]bool)
				}
				alreadyTried := u2.refreshedAgentIDs[id]
				u2.refreshedAgentIDs[id] = true
				pg.extraMu.Unlock()
				if !alreadyTried {
					pg.loadChannelBindingMeta(s, ex, true)
					return
				}
			}
		}
	}
}

func (pg *Page) availableChannelAgents(ex *channelUIState) []protocol.Agent {
	pg.extraMu.Lock()
	cached := append([]protocol.Agent(nil), getChannelUXLocked(ex).cachedAgents...)
	pg.extraMu.Unlock()

	out := make([]protocol.Agent, 0, len(cached))
	for _, ag := range cached {
		if !ag.Enabled || strings.EqualFold(strings.TrimSpace(ag.Id), "orchestrator") {
			continue
		}
		out = append(out, ag)
	}
	return out
}

// activeChannelAgents resolves the active AI teammates participating in activeCh.
func activeChannelAgents(activeCh *protocol.Channel, agents []protocol.Agent) []protocol.Agent {
	if activeCh == nil {
		return nil
	}
	byID := make(map[string]protocol.Agent, len(agents))
	for _, ag := range agents {
		if !ag.Enabled || strings.EqualFold(ag.Id, "orchestrator") {
			continue
		}
		byID[strings.ToLower(strings.TrimSpace(ag.Id))] = ag
	}

	if activeCh.Type == protocol.ChannelTypeDirect {
		peerID := ""
		if activeCh.Peer != nil {
			raw := strings.TrimSpace(*activeCh.Peer)
			if after, ok := strings.CutPrefix(raw, "agent:"); ok {
				peerID = strings.TrimSpace(after)
			} else if !strings.HasPrefix(raw, "user:") {
				peerID = raw
			}
		}
		if peerID == "" {
			if rest, ok := strings.CutPrefix(activeCh.Id, "dm_u_"); ok {
				if _, agID, ok := strings.Cut(rest, "__a_"); ok {
					peerID = strings.TrimSpace(agID)
				}
			} else if agID, ok := strings.CutPrefix(activeCh.Id, "dm_"); ok {
				peerID = strings.TrimSpace(agID)
			}
		}
		if peerID == "" || strings.EqualFold(peerID, "orchestrator") {
			return nil
		}
		if ag, ok := byID[strings.ToLower(peerID)]; ok {
			return []protocol.Agent{ag}
		}
		return []protocol.Agent{{Id: peerID, Code: peerID, Name: peerID, Role: protocol.AgentRoleWorker, Enabled: true}}
	}

	if activeCh.Members == nil || len(*activeCh.Members) == 0 {
		return nil
	}
	var out []protocol.Agent
	seen := make(map[string]bool)
	for _, raw := range *activeCh.Members {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "user:") || trimmed == "system" {
			continue
		}
		agID := strings.TrimSpace(strings.TrimPrefix(trimmed, "agent:"))
		if agID == "" || strings.EqualFold(agID, "orchestrator") {
			continue
		}
		low := strings.ToLower(agID)
		if seen[low] {
			continue
		}
		seen[low] = true
		if ag, ok := byID[low]; ok {
			out = append(out, ag)
		} else {
			out = append(out, protocol.Agent{Id: agID, Code: agID, Name: agID, Role: protocol.AgentRoleWorker, Enabled: true})
		}
	}
	return out
}

func (pg *Page) renderChannelResidentAgentChip(
	s *shell.Shell,
	p design.Palette,
	ex *channelUIState,
	activeCh *protocol.Channel,
	activeID string,
) {
	if activeCh == nil || activeCh.Type == protocol.ChannelTypeThread || activeID == "" {
		return
	}
	zh := isChannelZh(s)
	pg.extraMu.Lock()
	popSig := getChannelUXLocked(ex).bindPopoverSig
	pg.extraMu.Unlock()

	allAgents := pg.availableChannelAgents(ex)
	inRoom := activeChannelAgents(activeCh, allAgents)

	var sessions []protocol.SessionView
	if s != nil && s.Bridge != nil {
		if ss := s.Bridge.Sessions(); ss != nil {
			sessions = ss.Sessions
		}
	}
	permMode, isWorking, isWaiting := resolveChannelLivePermMode(activeCh, sessions)

	trigger := myui.ButtonBase().
		Label("channel-members-trigger").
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
			if activeCh.Type == protocol.ChannelTypeChannel {
				switch len(inRoom) {
				case 0:
					design.Icon("add", 12, p.Muted)
					design.Text(design.PickLocale(zh, "添加队友", "Add Teammates"), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
				case 1:
					label := strings.TrimSpace(inRoom[0].Name)
					if label == "" {
						label = inRoom[0].Id
					}
					design.AgentAvatar(label, string(inRoom[0].Role), 18, p)
					design.Ellipsis(label, design.RoleMuted, p, style.TextColor(p.Ink), style.MaxWidth(104), style.FontWeight(design.FontWeightMedium))
				default:
					shown := min(len(inRoom), 3)
					for i := range shown {
						nm := strings.TrimSpace(inRoom[i].Name)
						if nm == "" {
							nm = inRoom[i].Id
						}
						design.AgentAvatar(nm, string(inRoom[i].Role), 17, p)
					}
					cntLbl := fmt.Sprintf("%d %s", len(inRoom), design.PickLocale(zh, "位队友", "teammates"))
					design.Text(cntLbl, design.RoleCaption, p, style.TextColor(p.Ink), style.FontWeight(design.FontWeightMedium), style.SingleLine(true))
				}
			}

			if len(inRoom) > 0 || activeCh.Type == protocol.ChannelTypeDirect {
				myui.Box().Style(style.Radius(4), style.Background(p.Hover), style.PaddingX(5), style.PaddingY(1), style.NoShrink(true)).Children(func() {
					design.Text(channelPermModeShortLabel(permMode), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
				})
			}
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
	design.Popover(trigger, popSig, design.PopoverOptions{Width: 296, Placement: &place}, func() {
		pg.renderChannelResidentBindingMenu(s, p, ex, activeCh, activeID, popSig)
	}, p)
}

func (pg *Page) renderChannelResidentBindingMenu(
	s *shell.Shell,
	p design.Palette,
	ex *channelUIState,
	activeCh *protocol.Channel,
	activeID string,
	popSig *myui.Signal[bool],
) {
	zh := isChannelZh(s)
	pg.ensureChannelBindingMetaLoaded(s, ex)
	agents := pg.availableChannelAgents(ex)
	inRoom := activeChannelAgents(activeCh, agents)
	pg.extraMu.Lock()
	repos := slices.Clone(getChannelUXLocked(ex).cachedRepos)
	pg.extraMu.Unlock()

	curRepo, curMembers := channelBindingRepoAndMembers(activeCh)

	myui.Column().
		Label("channel-members-env-menu").
		Style(style.Width(style.Percent(100)), style.Padding(6), style.Gap(6)).
		Children(func() {
			if activeCh == nil || activeCh.Type == protocol.ChannelTypeChannel {
				renderChannelTeammatesSection(pg, s, p, activeID, agents, curMembers, popSig, zh)
			}
			if len(inRoom) > 0 || (activeCh != nil && activeCh.Type == protocol.ChannelTypeDirect) {
				renderChannelSessionControlsSection(pg, s, p, activeCh, activeID, inRoom, popSig, zh)
			}
			pg.renderChannelMachineSection(s, p, activeCh, activeID, popSig)
			if len(repos) > 0 {
				renderChannelReposSection(pg, s, p, activeID, curRepo, repos)
			}
		})
}

func channelBindingRepoAndMembers(activeCh *protocol.Channel) (string, []string) {
	if activeCh == nil {
		return "", nil
	}
	curRepo := ""
	if activeCh.Repo != nil {
		curRepo = strings.TrimSpace(*activeCh.Repo)
	}
	var curMembers []string
	if activeCh.Members != nil {
		curMembers = *activeCh.Members
	}
	return curRepo, curMembers
}

func renderChannelTeammatesSection(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	activeID string,
	agents []protocol.Agent,
	curMembers []string,
	popSig *myui.Signal[bool],
	zh bool,
) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
		design.Text(design.PickLocale(zh, "频道 AI 队友", "Channel Teammates"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
		design.Text(design.PickLocale(zh, "1 位在群自动接话 · 多位在群按 @ 点名", "1 teammate auto-replies · 2+ reply on @mention"), design.RoleCaption, p, style.TextColor(p.Faint))
	})

	if len(agents) == 0 {
		renderChannelNoTeammatesRow(s, p, popSig, zh)
		return
	}
	for _, ag := range agents {
		pid := protocol.ParticipantAgent(ag.Id).String()
		inChannel := slices.Contains(curMembers, pid) || slices.Contains(curMembers, ag.Id)
		renderChannelTeammateRow(pg, s, p, activeID, ag, pid, inChannel)
	}
}

func renderChannelNoTeammatesRow(s *shell.Shell, p design.Palette, popSig *myui.Signal[bool], zh bool) {
	myui.Row().Style(style.Width(style.Percent(100)), style.PaddingY(4), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
		design.Text(design.PickLocale(zh, "暂无已启用的队友", "No enabled teammates"), design.RoleCaption, p, style.TextColor(p.Muted))
		design.ActionButton(design.PickLocale(zh, "管理队友", "Manage"), design.ButtonSecondary, p).
			Label("channel-manage-agents-empty").
			Style(style.Height(24), style.PaddingX(8)).
			OnClick(func() {
				closeChannelPopover(popSig)
				if s != nil {
					s.Navigate(string(shell.RouteAgents))
				}
			})
	})
}

func renderChannelTeammateRow(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	activeID string,
	cur protocol.Agent,
	pid string,
	inChannel bool,
) {
	bg := style.Transparent
	if inChannel {
		bg = p.Selected
	}
	myui.ButtonBase().
		Label("channel-member-toggle-"+cur.Id).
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
			if inChannel {
				_ = pg.RemoveChannelMember(s, activeID, pid)
			} else {
				_ = pg.AddChannelMember(s, activeID, pid)
			}
		}).
		Children(func() {
			name := strings.TrimSpace(cur.Name)
			if name == "" {
				name = cur.Id
			}
			design.AgentAvatar(name, string(cur.Role), 16, p)
			design.Ellipsis(name, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
			if cur.Runtime != "" {
				design.Text(cur.Runtime, design.RoleCaption, p, style.TextColor(p.Faint), style.NoShrink(true))
			}
			if inChannel {
				design.Icon("check", 12, p.Accent)
			}
		})
}

func renderChannelSessionControlsSection(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	activeCh *protocol.Channel,
	activeID string,
	inRoom []protocol.Agent,
	popSig *myui.Signal[bool],
	zh bool,
) {
	var sessions []protocol.SessionView
	if s != nil && s.Bridge != nil {
		if ss := s.Bridge.Sessions(); ss != nil {
			sessions = ss.Sessions
		}
	}
	curMode, isWorking, _ := resolveChannelLivePermMode(activeCh, sessions)
	curModeShort := channelPermModeShortLabel(curMode)
	topBorder := float32(0)
	if activeCh == nil || activeCh.Type == protocol.ChannelTypeChannel {
		topBorder = 1
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.PaddingTop(6), style.Gap(6), style.BorderWidth(topBorder, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
		design.Text(design.PickLocale(zh, "会话权限与控制", "Session Controls"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
			for _, m := range []string{"plan", "edits", "ask", "bypass"} {
				renderChannelModeButton(pg, s, p, activeID, m, curModeShort == m, popSig)
			}
		})
		renderChannelBotCommandRow(pg, s, p, activeID, inRoom, isWorking, popSig, zh)
	})
}

func renderChannelModeButton(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	activeID, modeVal string,
	sel bool,
	popSig *myui.Signal[bool],
) {
	bg, fg, border := p.Page, p.Muted, p.Line
	if sel {
		bg, fg, border = p.Selected, p.Accent, p.Accent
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
			closeChannelPopover(popSig)
		}).
		Children(func() {
			design.Text(modeVal, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
		})
}

func renderChannelBotCommandRow(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	activeID string,
	inRoom []protocol.Agent,
	isWorking bool,
	popSig *myui.Signal[bool],
	zh bool,
) {
	sendCmd := func(cmd string) {
		_ = pg.SendChannelBotCommand(s, activeID, cmd)
		closeChannelPopover(popSig)
	}
	myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(4)).Children(func() {
		design.ActionButton(design.PickLocale(zh, "状态", "Status"), design.ButtonSecondary, p).
			Label("channel-bot-cmd-status").
			Style(style.Height(24), style.PaddingX(8)).
			OnClick(func() { sendCmd("/status") })
		design.ActionButton(design.PickLocale(zh, "重置", "Reset"), design.ButtonSecondary, p).
			Label("channel-bot-cmd-reset").
			Style(style.Height(24), style.PaddingX(8)).
			OnClick(func() { sendCmd("/reset") })
		if isWorking {
			design.ActionButton(design.PickLocale(zh, "停止", "Stop"), design.ButtonDanger, p).
				Label("channel-bot-cmd-stop").
				Style(style.Height(24), style.PaddingX(8)).
				OnClick(func() { sendCmd("/stop") })
		}
		design.ActionButtonWithIcon("settings", design.PickLocale(zh, "配置队友", "Configure"), design.ButtonGhost, p).
			Label("channel-configure-agent").
			Style(style.Height(24), style.PaddingX(8)).
			OnClick(func() {
				openChannelAgentSettings(s, inRoom, popSig)
			})
	})
}

func openChannelAgentSettings(s *shell.Shell, inRoom []protocol.Agent, popSig *myui.Signal[bool]) {
	closeChannelPopover(popSig)
	if s == nil {
		return
	}
	if len(inRoom) == 1 {
		s.OpenTarget(shell.RouteAgents, inRoom[0].Id)
	} else {
		s.Navigate(string(shell.RouteAgents))
	}
}

func closeChannelPopover(popSig *myui.Signal[bool]) {
	if popSig != nil {
		popSig.Set(false)
	}
}

func renderChannelReposSection(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	activeID, curRepo string,
	repos []protocol.RepoSummary,
) {
	myui.Column().Style(style.Width(style.Percent(100)), style.PaddingTop(6), style.Gap(4), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
		design.Text(locales.ChannelsLinkedRepo(), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
		renderChannelRepoOptionRow(pg, s, p, activeID, "channel-bind-repo-none", locales.ChannelsNoRepo(), "", curRepo == "", false)
		for _, rp := range repos {
			renderChannelRepoOptionRow(pg, s, p, activeID, "channel-bind-repo-"+rp.Name, rp.Name, rp.Name, rp.Name == curRepo, true)
		}
	})
}

func renderChannelRepoOptionRow(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	activeID, label, title, repoVal string,
	selected, withFolder bool,
) {
	bg := style.Transparent
	if selected {
		bg = p.Selected
	}
	myui.ButtonBase().
		Label(label).
		Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(26), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Background(bg), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
		OnClick(func() {
			val := repoVal
			_ = pg.BindChannelRepo(s, activeID, &val)
		}).
		Children(func() {
			if withFolder {
				design.Icon("folder", 12, p.Muted)
				design.Ellipsis(title, design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
			} else {
				design.Ellipsis(title, design.RoleCaption, p, style.Grow(1), style.MinWidth(0))
			}
			if selected {
				design.Icon("check", 11, p.Accent)
			}
		})
}

func (pg *Page) renderChannelMachineSection(
	s *shell.Shell,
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
	if s != nil && s.Bridge != nil {
		if ss := s.Bridge.Sessions(); ss != nil {
			machines = ss.Machines
		}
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
