package channels

import (
	"fmt"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderChannelHeaderBar(s *shell.Shell, p design.Palette, ex *channelComposerExtra, tl TimelineSnapshot) {
	ch, id := tl.ActiveCh, tl.ActiveID
	panel := pg.RightPanel()
	design.Toolbar(p, func() {
		if ch != nil && ch.Type == protocol.ChannelTypeDirect {
			design.AgentAvatar(tl.DisplayName, "worker", 34, p)
		} else {
			channelMark(34, true, p)
		}
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			design.Ellipsis(tl.DisplayName, design.RoleHeading, p, style.FontSize(15), style.Width(style.Percent(100)))
			if tl.AboutLine != "" {
				design.Ellipsis(tl.AboutLine, design.RoleMuted, p, style.Width(style.Percent(100)))
			}
		})
	}, func() {
		pg.renderChannelResidentAgentChip(s, p, ex, ch, id)
		design.IconButton("record", locales.ChannelsVoiceMode(), s.Voice.Snapshot().Active, p).OnClick(func() {
			if s.Voice.Snapshot().Active {
				s.Voice.StopCall()
			} else {
				s.Voice.StartCall("voice-" + id)
			}
			pg.bump(s)
			s.BumpChrome()
		})
		design.IconButton("more", locales.ChannelsChannelOptions(), panel == ChannelPanelInfo, p).Label("channel-options-toggle").OnClick(func() {
			if ch != nil {
				ex.editChName.Set(channelDisplayName(*ch))
				ex.editChDesc.Set(ch.Description)
			}
			pg.OpenChannelPanel(s, ChannelPanelInfo, nil)
		})
	}).Style(style.Height(56), style.BorderWidth(0))

	myui.Row().Style(style.Width(style.Percent(100)), style.NoShrink(true),
		style.PaddingX(16), style.Gap(6), style.Align(style.Center),
		style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
		items := []design.TabItem{
			{ID: "chat", Icon: "chat", Label: locales.ChannelsChat(), TestLabel: "channel-tab-chat"},
			{ID: "issues", Icon: "issues", Label: locales.ChannelsIssues(), TestLabel: "channel-tab-issues"},
			{ID: "crons", Icon: "clock", Label: locales.ChannelsCrons(), TestLabel: "channel-tab-crons"},
		}
		current := 0
		for i, item := range items {
			if item.ID == tl.ChTab {
				current = i
			}
		}
		selected := myui.NewSignal(current)
		myui.Watch(selected.Get, func(next, _ int) {
			if next != current {
				pg.SetTab(items[next].ID)
				if panel != ChannelPanelNone {
					pg.OpenChannelPanel(s, ChannelPanelNone, nil)
				} else {
					pg.bump(s)
				}
			}
		})
		design.Tabs(selected, items, design.TabVariantUnderline, p).Style(style.BorderWidth(0))
		myui.Box().Style(style.Grow(1))
		if tl.ChTab == "chat" {
			if ch != nil && ch.Unread != nil && *ch.Unread > 0 && ch.LastNumber != nil {
				design.IconButton("check", locales.ChannelsMarkRead(), false, p).Label("channel-mark-read").OnClick(func() {
					_ = pg.MarkChannelRead(s, id, *ch.LastNumber)
				})
			}
			design.IconButton("pin", locales.ChannelsPinnedMessages(), panel == ChannelPanelPins, p).Label("channel-pins-toggle").OnClick(func() {
				pg.OpenChannelPanel(s, ChannelPanelPins, nil)
				if panel != ChannelPanelPins {
					_ = pg.LoadChannelPins(s, id)
				}
			})
			design.IconButton("search", locales.ChannelsSearchChannel(), panel == ChannelPanelSearch, p).Label("channel-search-toggle").OnClick(func() {
				pg.OpenChannelPanel(s, ChannelPanelSearch, nil)
			})
		}
	})
	pg.renderChannelConnectorBacklogBanner(s, p, tl.Collab)
}

func renderChannelWelcome(p design.Palette, tl TimelineSnapshot) {
	hg := design.NewHoverGroup()
	hg.Attach(myui.Column().Style(style.Width(style.Percent(100)), style.Padding(64, 20), style.Align(style.Center), style.Gap(10))).Children(func() {
		if tl.ActiveCh != nil && tl.ActiveCh.Type == protocol.ChannelTypeDirect {
			design.AgentAvatar(tl.DisplayName, "worker", 44, p)
			design.Text(fmt.Sprintf(locales.ChannelsChatPrivatelyWith(), tl.DisplayName), design.RoleHeading, p)
			design.Text(locales.ChannelsNoMessagesYet2(), design.RoleMuted, p)
			return
		}
		hg.LayeredIcon("hash", 44, design.LayeredIconOptions{
			Color:    p.Muted,
			Variant:  design.LayeredSoft,
			NoShadow: true,
		})
		design.Text(locales.ChannelsNoMessagesYet2(), design.RoleHeading, p, style.FontSize(16))
		design.Text(locales.ChannelsSaySomethingOrMention(), design.RoleMuted, p)
	})
}
