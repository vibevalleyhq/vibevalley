package channels

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/pinyin"

	"vibevalley.dev/vibevalley/locales"
)

const channelRowHeight = 60

var channelListRowStyle = style.Of(
	style.Radius(6),
	style.Width(style.Percent(100)),
)

func (pg *Page) renderChannelSidebar(s *shell.Shell, p design.Palette) {
	ex := pg.channelState()
	window := myui.Current().Size()

	myui.Column().
		Label("channel-sidebar").
		Style(
			style.Width(func() float32 {
				return min(308, max(232, window.Get().Width*0.23))
			}),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			renderChannelSidebarHeader(pg, s, p, ex)
			myui.Show(ex.createOpenSig.Get, func() {
				renderChannelCreateForm(pg, s, p, ex)
			})
			renderChannelSidebarControls(pg, s, p)
			sidebarScroll := design.ScrollContainer(p, func() {
				myui.Dynamic(func() {
					renderChannelSidebarList(pg, s, p, ex)
				})
			})
			sidebarScroll.TrackScroll(s.ScrollState("channels:sidebar"))
		})
}

func renderChannelSidebarHeader(pg *Page, s *shell.Shell, p design.Palette, ex *channelUIState) {
	myui.Row().DragWindow().Style(
		style.Height(56),
		style.Width(style.Percent(100)),
		style.NoShrink(true),
		style.PaddingX(16),
		style.Gap(6),
		style.Align(style.Center),
	).Children(func() {
		design.Text(locales.ChannelsChannels(), design.RoleHeading, p, style.FontSize(16), style.SingleLine(true))
		myui.Row().Style(style.Align(style.Center), style.Grow(1), style.Gap(5)).Children(func() {
			myui.Dynamic(func() {
				pg.track(s)
				snap := pg.snapshotChannelView(s)
				if unreadTotal := sumChannelUnread(snap.Collab.ChannelSummary.UnreadTotal, snap.Channels); unreadTotal > 0 {
					design.CountPill(strconv.Itoa(int(unreadTotal)), false, p)
				}
			})
			myui.Box().Style(style.Grow(1))
			design.IconButton("clock", locales.ChannelsRunsSessions(), false, p).OnClick(func() {
				s.Navigate(string(shell.RouteSessions))
			})
			design.IconButton("add", locales.ChannelsNewChannel(), false, p).Label("channel-new-toggle").OnClick(func() {
				next := !ex.createOpenSig.Peek()
				if next {
					pg.ensureChannelBindingMetaLoaded(s, ex)
				}
				ex.createOpenSig.Set(next)
			})
		})
	})
}

func sumChannelUnread(summaryUnread int64, channels []protocol.Channel) int64 {
	if summaryUnread != 0 {
		return summaryUnread
	}
	var total int64
	for _, ch := range channels {
		if ch.Unread != nil {
			total += *ch.Unread
		}
	}
	return total
}

func renderChannelCreateForm(pg *Page, s *shell.Shell, p design.Palette, ex *channelUIState) {
	selectedMembers := func() []string {
		pg.track(s)
		pg.extraMu.Lock()
		defer pg.extraMu.Unlock()
		return slices.Clone(getChannelUXLocked(ex).createMembers)
	}
	create := func() {
		pg.extraMu.Lock()
		members := slices.Clone(getChannelUXLocked(ex).createMembers)
		pg.extraMu.Unlock()
		_ = pg.CreateChannelWithMembers(s, ex.createName.Peek(), ex.createDesc.Peek(), "", members)
	}

	myui.Column().Label("channel-create-form").Style(
		style.Padding(0, 14, 12, 14), style.MarginBottom(12),
		style.Gap(8),
		style.BorderWidth(0, 0, 1, 0),
		style.BorderColor(p.Line),
		style.NoShrink(true),
	).Children(func() {
		design.Text(locales.ChannelsNewChannel(), design.RoleHeading, p)
		nIn := design.TextField(ex.createName, locales.ChannelsChannelName3(), p)
		nIn.Label("channel-create-name")
		nIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
		myui.Dynamic(func() {
			if len(selectedMembers()) > 1 && strings.TrimSpace(ex.createName.Get()) == "" {
				design.Text(locales.ChannelsNameGroupHint(), design.RoleCaption, p, style.TextColor(p.WarnInk)).Label("channel-group-name-hint")
			}
		})
		dIn := design.TextField(ex.createDesc, locales.ChannelsDescriptionOptional(), p)
		dIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
		myui.Dynamic(func() {
			renderChannelCreateMembersPicker(pg, s, p, ex)
		})
		nIn.OnSubmit(create)
		dIn.OnSubmit(create)
		renderChannelCreateActions(pg, p, ex, selectedMembers, create)
	})
}

func renderChannelCreateMembersPicker(pg *Page, s *shell.Shell, p design.Palette, ex *channelUIState) {
	pg.track(s)
	agents := pg.availableChannelAgents(ex)
	if len(agents) == 0 {
		return
	}
	pg.extraMu.Lock()
	selectedMembers := slices.Clone(getChannelUXLocked(ex).createMembers)
	pg.extraMu.Unlock()

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		design.Text(uxSwitchLabel(s, "邀请成员（选 1 位且不填频道名则直接私聊）", "Agents (pick 1 with no name for DM)"), design.RoleCaption, p, style.TextColor(p.Muted))
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(4), style.Wrap(true)).Children(func() {
			for _, ag := range agents {
				renderChannelCreateMemberChip(pg, s, p, ex, ag, slices.Contains(selectedMembers, ag.Id))
			}
		})
	})
}

func renderChannelCreateMemberChip(pg *Page, s *shell.Shell, p design.Palette, ex *channelUIState, ag protocol.Agent, picked bool) {
	bg, fg, bd := p.Page, p.Muted, p.Line
	if picked {
		bg, fg, bd = p.Accent.Alpha(0.14), p.Accent, p.Accent
	}
	lbl := cmp.Or(strings.TrimSpace(ag.Name), ag.Id)
	myui.ButtonBase().
		Label("channel-create-member-"+ag.Id).
		Style(
			style.Direction(style.Horizontal), style.Height(24), style.PaddingX(8),
			style.Gap(4), style.Align(style.Center), style.Radius(design.DefaultRadii.SM),
			style.Background(bg), style.BorderWidth(1), style.BorderColor(bd),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			toggleChannelCreateMember(pg, s, ex, ag.Id)
		}).
		Children(func() {
			myui.Text(lbl).Style(design.FontSans(), style.FontSize(11), style.TextColor(fg), style.SingleLine(true))
		})
}

func toggleChannelCreateMember(pg *Page, s *shell.Shell, ex *channelUIState, agentID string) {
	pg.extraMu.Lock()
	u := getChannelUXLocked(ex)
	if idx := slices.Index(u.createMembers, agentID); idx >= 0 {
		u.createMembers = slices.Delete(u.createMembers, idx, idx+1)
	} else {
		u.createMembers = append(u.createMembers, agentID)
	}
	pg.extraMu.Unlock()
	bumpChannelUI(s, ex)
}

func renderChannelCreateActions(pg *Page, p design.Palette, ex *channelUIState, selectedMembers func() []string, create func()) {
	myui.Row().Style(style.Gap(6)).Children(func() {
		myui.Dynamic(func() {
			members := selectedMembers()
			unnamed := strings.TrimSpace(ex.createName.Get()) == ""
			title := channelCreateSubmitTitle(pg.availableChannelAgents(ex), members, unnamed)
			design.ActionButton(title, design.ButtonPrimary, p).Label("channel-create-submit").Disabled(unnamed && len(members) != 1).OnClick(create)
		})
		design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).OnClick(func() {
			ex.createOpenSig.Set(false)
			pg.extraMu.Lock()
			getChannelUXLocked(ex).createMembers = nil
			pg.extraMu.Unlock()
		})
	})
}

func channelCreateSubmitTitle(agents []protocol.Agent, members []string, unnamed bool) string {
	if !unnamed || len(members) != 1 {
		return locales.ChannelsCreate()
	}
	name := members[0]
	for _, ag := range agents {
		if ag.Id == name {
			name = cmp.Or(strings.TrimSpace(ag.Name), name)
			break
		}
	}
	return fmt.Sprintf(locales.ChannelsChatPrivatelyWith(), name)
}

func renderChannelSidebarControls(pg *Page, s *shell.Shell, p design.Palette) {
	myui.Column().Style(style.Padding(0, 14, 10, 14), style.Gap(8), style.NoShrink(true)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
			design.SearchField(pg.ChannelSearch, locales.ChannelsJumpTo(), p).Style(style.Grow(1), style.MinWidth(0))
			myui.ButtonBase().Label("Search messages").Tooltip(locales.ChannelsQuickSwitcherJ()).
				Style(style.Height(30), style.PaddingX(6), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
				OnClick(func() { pg.OpenQuickSwitcher(s, true) }).Children(func() {
				design.KeyCap(shell.FormatShortcut("Cmd+J"), p)
			})
		})
		myui.Dynamic(func() {
			pg.track(s)
			pg.mu.Lock()
			chFilter := cmp.Or(pg.ChannelFilter, "all")
			pg.mu.Unlock()
			design.SegmentedControlBlock([]design.SegmentedOption{
				{ID: "all", Label: locales.CommonAll()},
				{ID: "channel", Label: locales.ChannelsChannels()},
				{ID: "direct", Label: locales.ChannelsDirect()},
			}, chFilter, func(next string) {
				pg.mu.Lock()
				pg.ChannelFilter = next
				pg.mu.Unlock()
				pg.markViewDirty(s)
			}, p)
		})
	})
}

func renderChannelSidebarList(pg *Page, s *shell.Shell, p design.Palette, ex *channelUIState) {
	pg.track(s)
	snap := pg.snapshotChannelView(s)
	agents := pg.availableChannelAgents(ex)

	query := ""
	if pg.ChannelSearch != nil {
		query = strings.TrimSpace(strings.ToLower(pg.ChannelSearch.Get()))
	}

	visible, archived := filterAndSortSidebarChannels(snap.Channels, agents, snap.ActiveID, snap.ChFilter, query)
	summary := snap.Collab.ChannelSummary
	mentionsByChannel := snap.MentionCountByChannel
	activeID := snap.ActiveID

	myui.Column().Style(style.Padding(0, 8, 12, 8), style.Gap(1), style.Width(style.Percent(100))).Children(func() {
		if len(visible) == 0 && len(archived) == 0 {
			design.Text(locales.ChannelsNoMatchingChannels(), design.RoleMuted, p, style.TextColor(p.Faint), style.Padding(10))
		}
		renderVisibleSidebarChannels(pg, s, p, visible, agents, summary, mentionsByChannel, activeID)
		if len(archived) > 0 {
			myui.Box().Style(style.Height(8))
			design.Text(locales.ChannelsArchived(), design.RoleCaption, p, style.PaddingX(8), style.PaddingY(4))
			for _, ch := range archived {
				pg.renderChannelListItem(s, p, ch, agents, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
			}
		}
	})
}

func renderVisibleSidebarChannels(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	visible []protocol.Channel,
	agents []protocol.Agent,
	summary protocol.ChannelSummary,
	mentionsByChannel map[string]int,
	activeID string,
) {
	if len(visible) <= 24 {
		for _, ch := range visible {
			pg.renderChannelListItem(s, p, ch, agents, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
		}
		return
	}
	listH := min(float32(len(visible))*channelRowHeight, 480)
	myui.Box().Style(style.Width(style.Percent(100)), style.Height(listH)).Children(func() {
		chanList := myui.List(
			visible,
			func(it protocol.Channel) string { return it.Id },
			func(it protocol.Channel, _ myui.ListRow) {
				pg.renderChannelListItem(s, p, it, agents, summary, mentionsByChannel[it.Id], it.Id == activeID)
			},
		).RowHeight(channelRowHeight).RowStyle(channelListRowStyle).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0))
		chanList.Element.TrackScroll(s.ScrollState("channels:sidebar:list"))
	})
}

func filterAndSortSidebarChannels(
	channels []protocol.Channel,
	agents []protocol.Agent,
	activeID, chFilter, query string,
) (visible, archived []protocol.Channel) {
	for _, ch := range channels {
		if !channelMatchesSidebarFilter(ch, agents, activeID, chFilter, query) {
			continue
		}
		if ch.Archived != nil {
			archived = append(archived, ch)
		} else {
			visible = append(visible, ch)
		}
	}
	slices.SortFunc(visible, compareChannelRecency)
	slices.SortFunc(archived, compareChannelRecency)
	return visible, archived
}

func channelMatchesSidebarFilter(ch protocol.Channel, agents []protocol.Agent, activeID, chFilter, query string) bool {
	dispName := channelDisplayNameWithAgents(ch, agents)
	if isOrphanRawUUIDDirect(ch, dispName, activeID) {
		return false
	}
	if chFilter == "channel" && ch.Type == protocol.ChannelTypeDirect {
		return false
	}
	if chFilter == "direct" && ch.Type != protocol.ChannelTypeDirect {
		return false
	}
	if query == "" {
		return true
	}
	return strings.Contains(strings.ToLower(dispName), query) ||
		strings.Contains(strings.ToLower(ch.Description), query) ||
		pinyin.Match(dispName, query)
}

func compareChannelRecency(a, b protocol.Channel) int {
	if c := cmp.Compare(channelSortTime(b), channelSortTime(a)); c != 0 {
		return c
	}
	if a.Default != b.Default {
		if a.Default {
			return -1
		}
		return 1
	}
	return cmp.Compare(a.Id, b.Id)
}

func (pg *Page) renderChannelListItem(
	s *shell.Shell,
	p design.Palette,
	ch protocol.Channel,
	agents []protocol.Agent,
	summary protocol.ChannelSummary,
	mentionCount int,
	selected bool,
) {
	chID := ch.Id
	display := channelDisplayNameWithAgents(ch, agents)
	var unread int64
	if u, ok := summary.UnreadUnder[ch.Id]; ok {
		unread = u
	} else if ch.Unread != nil {
		unread = *ch.Unread
	} else if !selected && mentionCount > 0 && len(summary.UnreadUnder) == 0 {
		unread = int64(mentionCount)
	}
	if selected {
		unread = 0
	}

	preview := locales.ChannelsNoMessagesYet()
	timeLabel := ""
	if ch.Last != nil {
		if ch.Last.Name != "" && ch.Last.Text != "" {
			preview = ch.Last.Name + ": " + ch.Last.Text
		} else if ch.Last.Text != "" {
			preview = ch.Last.Text
		}
		if ch.Last.At > 0 {
			timeLabel = channelPreviewTime(ch.Last.At)
		}
	}

	bg := style.Transparent
	nameWeight := style.Weight(design.FontWeightRegular)
	if selected {
		bg = p.Selected
	}
	if selected || unread > 0 {
		nameWeight = style.Weight(design.FontWeightMedium)
	}

	rowHG := design.NewHoverGroup()
	rowHG.Attach(myui.ButtonBase().
		Label("channel-item-"+ch.Id).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(channelRowHeight), style.NoShrink(true),
			style.Padding(8, 10, 8, 6),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			pg.switchSelectedChannel(s, chID)
		})).
		Children(func() {
			if ch.Type == protocol.ChannelTypeDirect {
				design.AgentAvatar(display, "worker", 32, p)
			} else if mentionCount > 0 && !selected {
				myui.Box().Style(style.Width(32), style.Height(32), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					rowHG.Icon("mention", 16, p.Accent)
				})
			} else {
				channelMarkWithHover(32, selected, p, rowHG)
			}

			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
					design.Ellipsis(display, design.RoleBody, p,
						style.Grow(1),
						style.MinWidth(0),
						style.FontWeight(nameWeight), style.FontSize(13.5),
					)
					if timeLabel != "" {
						design.Text(timeLabel, design.RoleCaption, p, style.NoShrink(true), style.SingleLine(true))
					}
				})
				myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6), style.Overflow(style.Clip)).Children(func() {
					design.Ellipsis(strings.Join(strings.Fields(preview), " "), design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
					if unread > 0 {
						greenUnreadPill(int(unread), p)
					}
				})
			})
		})
}
