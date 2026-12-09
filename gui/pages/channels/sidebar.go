package channels

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderChannelSidebar(s *shell.Shell, p design.Palette) {
	ex := pg.getExtra()

	myui.Column().
		Label("channel-sidebar").
		Style(
			style.Width(288),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Sidebar 44px header (TSX ChannelSidebar.tsx:182: h-11 px-3.5 windowDrag)
			myui.Row().DragWindow().Style(
				style.Height(44),
				style.Width(style.Percent(100)),
				style.NoShrink(true),
				style.PaddingX(14),
				style.Gap(6),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Text(locales.ChannelsChannels()).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
					myui.Dynamic(func() {
						s.TrackRev()
						snap := pg.snapshotChannelView(s)
						unreadTotal := snap.Collab.ChannelSummary.UnreadTotal
						if unreadTotal == 0 {
							for _, ch := range snap.Channels {
								if ch.Unread != nil {
									unreadTotal += *ch.Unread
								}
							}
						}
						if unreadTotal > 0 {
							greenUnreadPill(int(unreadTotal), p)
						}
					})
					design.IconButton("clock", locales.ChannelsRunsSessions(), false, p).OnClick(func() {
						s.Navigate(string(shell.RouteSessions))
					})
					design.IconButton("add", locales.ChannelsNewChannel(), false, p).Label("channel-new-toggle").OnClick(func() {
						pg.extraMu.Lock()
						ex.createOpen = !ex.createOpen
						pg.extraMu.Unlock()
						s.Bump()
					})
				})
			})

			myui.Show(func() bool {
				s.TrackRev()
				pg.extraMu.Lock()
				v := ex.createOpen
				pg.extraMu.Unlock()
				return v
			}, func() {
				myui.Column().Label("channel-create-form").Style(
					style.Padding(8, 12, 8, 12),
					style.Gap(6),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).Children(func() {
					nIn := myui.TextInput(ex.createName)
					nIn.Placeholder(locales.ChannelsChannelName3())
					nIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
					dIn := myui.TextInput(ex.createDesc)
					dIn.Placeholder(locales.ChannelsDescriptionOptional())
					dIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
					myui.Row().Style(style.Gap(6)).Children(func() {
						design.ActionButton(locales.ChannelsCreate(), design.ButtonPrimary, p).Label("channel-create-submit").OnClick(func() {
							_ = pg.CreateChannel(s, ex.createName.Get(), ex.createDesc.Get(), "")
						})
						design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).OnClick(func() {
							pg.extraMu.Lock()
							ex.createOpen = false
							pg.extraMu.Unlock()
							s.Bump()
						})
					})
				})
			})

			// Jump-to search input + Segmented tabs (TSX ChannelSidebar.tsx:252-287)
			myui.Column().Style(style.Padding(10, 12, 8, 12), style.Gap(8), style.NoShrink(true)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
					myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						design.SearchFieldWithHint(pg.ChannelSearch, locales.ChannelsJumpTo(), shell.FormatShortcut("Cmd+J"), p)
					})
					myui.ButtonBase().Label("Search messages").Style(
						style.Width(28),
						style.Height(28),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(design.DefaultRadii.MD),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).OnClick(func() {
						pg.OpenQuickSwitcher(s, true)
					}).Children(func() {
						design.Icon("search", 14, p.Muted)
					})
				})

				myui.Dynamic(func() {
					s.TrackRev()
					pg.mu.Lock()
					chFilter := pg.ChannelFilter
					pg.mu.Unlock()
					if chFilter == "" {
						chFilter = "all"
					}
					design.SegmentedControlBlock([]design.SegmentedOption{
						{ID: "all", Label: locales.CommonAll()},
						{ID: "channel", Label: locales.ChannelsChannels()},
						{ID: "direct", Label: locales.ChannelsDirect()},
					}, chFilter, func(next string) {
						pg.mu.Lock()
						pg.ChannelFilter = next
						pg.mu.Unlock()
						s.Bump()
					}, p)
				})
			})

			// Scrollable channel & local teammates list
			design.ScrollContainer(p, func() {
				myui.Dynamic(func() {
					s.TrackRev()
					snap := pg.snapshotChannelView(s)
					channels := snap.Channels
					summary := snap.Collab.ChannelSummary
					mentionsByChannel := snap.MentionCountByChannel
					activeID := snap.ActiveID
					chFilter := snap.ChFilter

					query := ""
					if pg.ChannelSearch != nil {
						query = strings.TrimSpace(strings.ToLower(pg.ChannelSearch.Get()))
					}

					var visible []protocol.Channel
					var archived []protocol.Channel
					hasDirectOrch := false
					for _, ch := range channels {
						if ch.Archived != nil {
							archived = append(archived, ch)
							continue
						}
						if ch.Type == protocol.ChannelTypeDirect {
							hasDirectOrch = true
						}
						if chFilter == "channel" && ch.Type == protocol.ChannelTypeDirect {
							continue
						}
						if chFilter == "direct" && ch.Type != protocol.ChannelTypeDirect {
							continue
						}
						dispName := channelDisplayName(ch)
						name := strings.ToLower(dispName)
						if query != "" && !strings.Contains(name, query) && !strings.Contains(strings.ToLower(ch.Description), query) && !rich.MatchPinyin(dispName, query) {
							continue
						}
						visible = append(visible, ch)
					}

					pg.extraMu.Lock()
					teammatesOpen := ex.teammatesOpen
					pg.extraMu.Unlock()

					var sessions []protocol.SessionView
					if s.Bridge != nil && s.Bridge.Sessions() != nil {
						sessions = s.Bridge.Sessions().Sessions
					}

					myui.Column().Style(style.Padding(2, 8, 12, 8), style.Gap(2), style.Width(style.Percent(100))).Children(func() {
						if len(visible) == 0 {
							myui.Text(locales.ChannelsNoMatchingChannels()).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Faint),
								style.Padding(10),
							)
						}
						if len(visible) > 24 {
							listH := min(float32(len(visible))*36, 480)
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(listH)).Children(func() {
								widgets.VirtualList(p, widgets.VirtualListOptions[protocol.Channel, string]{
									Items:     visible,
									Key:       func(it protocol.Channel) string { return it.Id },
									RowHeight: 36,
									RenderRow: func(it protocol.Channel, _ myui.ListRow) {
										pg.renderChannelListItem(s, p, it, summary, mentionsByChannel[it.Id], it.Id == activeID)
									},
								})
							})
						} else {
							for _, ch := range visible {
								pg.renderChannelListItem(s, p, ch, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
							}
						}

						// Always surface the resident Orchestrator row when not explicitly in channel list.
						if !hasDirectOrch && chFilter != "channel" {
							pg.renderOrchestratorSidebarRow(s, p, activeID == "orchestrator")
						}

						// Local Teammates section ("本地队友") matching live VDP chat-channel-light.png.
						if len(sessions) > 0 && chFilter != "channel" {
							myui.Box().Style(style.Height(8))
							myui.ButtonBase().Label("toggle-local-teammates").Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(26),
								style.PaddingX(8),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Radius(design.DefaultRadii.SM),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).OnClick(func() {
								pg.extraMu.Lock()
								ex.teammatesOpen = !ex.teammatesOpen
								pg.extraMu.Unlock()
								bumpChannelUI(s, ex)
							}).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
									chev := "choose"
									if !teammatesOpen {
										chev = "next"
									}
									design.Icon(chev, 10, p.Faint)
									myui.Text(locales.ChannelsLocalTeammates()).Style(
										style.Font(design.DefaultTypography.Sans),
										style.FontSize(11.5),
										style.FontWeight(500),
										style.TextColor(p.Muted),
									)
								})
								design.CountBadge(len(sessions), p)
							})

							if teammatesOpen {
								for _, sess := range sessions {
									sessCopy := sess
									pg.renderTeammateRow(s, p, sessCopy)
								}
							}
						}

						if len(archived) > 0 {
							myui.Box().Style(style.Height(8))
							myui.Text(locales.ChannelsArchived()).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.FontWeight(500),
								style.TextColor(p.Faint),
								style.PaddingX(8),
								style.PaddingY(4),
							)
							for _, ch := range archived {
								pg.renderChannelListItem(s, p, ch, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
							}
						}
					})
				})
			})
		})
}

func (pg *Page) renderChannelListItem(
	s *shell.Shell,
	p design.Palette,
	ch protocol.Channel,
	summary protocol.ChannelSummary,
	mentionCount int,
	selected bool,
) {
	chID := ch.Id
	display := channelDisplayName(ch)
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
			timeLabel = formatHHMM(ch.Last.At)
		}
	}

	bg := style.Transparent
	nameWeight := style.Weight(500)
	if selected {
		bg = p.Selected
	} else if unread > 0 {
		nameWeight = style.Weight(600)
	}

	myui.ButtonBase().
		Label("channel-item-"+ch.Id).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Padding(7, 8, 7, 6),
			style.Gap(10),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			pg.switchSelectedChannel(s, chID)
		}).
		Children(func() {
			// Active 2x14px olive left accent bar (TSX ActiveBar)
			barCol := style.Transparent
			if selected {
				barCol = p.Accent
			}
			myui.Box().Style(style.Width(2), style.Height(14), style.NoShrink(true), style.Radius(999), style.Background(barCol))

			if ch.Type == protocol.ChannelTypeDirect {
				design.AgentAvatar(display, "orchestrator", 36, p)
			} else {
				channelAvatarTile(ch.Id, display, 36, p)
			}

			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
					design.EllipsisText(display,
						style.Grow(1),
						style.MinWidth(0),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(nameWeight),
						style.TextColor(p.Ink),
					)
					if timeLabel != "" {
						myui.Text(timeLabel).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.SingleLine(true),
						)
					}
				})
				myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6), style.Overflow(style.Clip)).Children(func() {
					design.EllipsisText(preview,
						style.Grow(1),
						style.MinWidth(0),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(400),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
					if unread > 0 {
						greenUnreadPill(int(unread), p)
					}
				})
			})
		})
}

func (pg *Page) renderOrchestratorSidebarRow(s *shell.Shell, p design.Palette, selected bool) {
	bg := style.Transparent
	if selected {
		bg = p.Selected
	}
	myui.ButtonBase().
		Label("channel-item-orchestrator").
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(50),
			style.Padding(6, 8, 6, 10),
			style.Gap(10),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.LG),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			pg.switchSelectedChannel(s, "orchestrator")
		}).
		Children(func() {
			design.AgentAvatar(locales.ChannelsOrchestrator(), "orchestrator", 32, p)
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Text(locales.ChannelsOrchestrator()).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				if pg.hasConfiguredAIProvider(s) {
					myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
						design.StatusDot(6, p.Leaf)
						myui.Text(locales.ChannelsListening()).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					})
				} else {
					myui.Text(locales.ChannelsUnavailable()).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Faint),
						style.SingleLine(true),
					)
				}
			})
		})
}

func (pg *Page) renderTeammateRow(s *shell.Shell, p design.Palette, sess protocol.SessionView) {
	name := sess.Name
	if name == "" {
		name = string(sess.Id)
	}
	sub := sess.Runtime
	if sub == "" {
		sub = "agent"
	}
	statusText := locales.ChannelsReady()
	dotCol := p.Leaf
	if sess.Phase.Tag == protocol.PhaseKindWorking {
		statusText = locales.CommonWorking()
		dotCol = p.Water
	} else if sess.Phase.Tag == protocol.PhaseKindFailed {
		statusText = locales.ChannelsError()
		dotCol = p.Berry
	}
	sessID := string(sess.Id)

	myui.ButtonBase().
		Label("teammate-"+sessID).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(42),
			style.Padding(4, 8, 4, 10),
			style.Gap(9),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			if pg.OnSelectSession != nil {
				pg.OnSelectSession(sessID)
			}
			s.Navigate(string(shell.RouteSessions))
		}).
		Children(func() {
			design.AgentAvatar(name, sub, 28, p)
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				myui.Text(name).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
					design.StatusDot(5, dotCol)
					myui.Text(sub+" · "+statusText).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
				})
			})
		})
}
