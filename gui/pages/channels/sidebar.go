package channels

import (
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
	ex := pg.getExtra()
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
							design.CountPill(strconv.Itoa(int(unreadTotal)), false, p)
						}
					})
					myui.Box().Style(style.Grow(1))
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
					style.Padding(0, 14, 12, 14), style.MarginBottom(12),
					style.Gap(8),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).Children(func() {
					design.Text(locales.ChannelsNewChannel(), design.RoleHeading, p)
					nIn := design.TextField(ex.createName, locales.ChannelsChannelName3(), p)
					nIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
					dIn := design.TextField(ex.createDesc, locales.ChannelsDescriptionOptional(), p)
					dIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
					create := func() {
						_ = pg.CreateChannel(s, ex.createName.Peek(), ex.createDesc.Peek(), "")
					}
					nIn.OnSubmit(create)
					dIn.OnSubmit(create)
					myui.Row().Style(style.Gap(6)).Children(func() {
						design.ActionButton(locales.ChannelsCreate(), design.ButtonPrimary, p).Label("channel-create-submit").
							Disabled(func() bool { return strings.TrimSpace(ex.createName.Get()) == "" }).OnClick(create)
						design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).OnClick(func() {
							pg.extraMu.Lock()
							ex.createOpen = false
							pg.extraMu.Unlock()
							s.Bump()
						})
					})
				})
			})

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
						if query != "" && !strings.Contains(name, query) && !strings.Contains(strings.ToLower(ch.Description), query) && !pinyin.Match(dispName, query) {
							continue
						}
						if ch.Archived != nil {
							archived = append(archived, ch)
						} else {
							visible = append(visible, ch)
						}
					}

					showOrchestrator := !hasDirectOrch && chFilter != "channel" && (query == "" || strings.Contains(strings.ToLower(locales.ChannelsOrchestrator()), query) || pinyin.Match(locales.ChannelsOrchestrator(), query))
					pg.extraMu.Lock()
					teammatesOpen := ex.teammatesOpen
					pg.extraMu.Unlock()

					var sessions []protocol.SessionView
					if s.Bridge != nil && s.Bridge.Sessions() != nil {
						sessions = s.Bridge.Sessions().Sessions
					}

					myui.Column().Style(style.Padding(0, 8, 12, 8), style.Gap(1), style.Width(style.Percent(100))).Children(func() {
						if len(visible) == 0 && len(archived) == 0 && !showOrchestrator {
							design.Text(locales.ChannelsNoMatchingChannels(), design.RoleMuted, p, style.TextColor(p.Faint), style.Padding(10))
						}
						if len(visible) > 24 {
							listH := min(float32(len(visible))*channelRowHeight, 480)
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(listH)).Children(func() {
								myui.List(
									visible,
									func(it protocol.Channel) string { return it.Id },
									func(it protocol.Channel, _ myui.ListRow) {
										pg.renderChannelListItem(s, p, it, summary, mentionsByChannel[it.Id], it.Id == activeID)
									},
								).RowHeight(channelRowHeight).RowStyle(channelListRowStyle).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0))
							})
						} else {
							for _, ch := range visible {
								pg.renderChannelListItem(s, p, ch, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
							}
						}

						// Always surface the resident Orchestrator row when not explicitly in channel list.
						if showOrchestrator {
							if len(visible) > 0 {
								myui.Box().Style(style.Height(1), style.Margin(8, 10), style.Background(p.Line))
							}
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
									design.Text(locales.ChannelsLocalTeammates(), design.RoleMuted, p)
								})
								design.CountPill(strconv.Itoa(len(sessions)), false, p)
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
							design.Text(locales.ChannelsArchived(), design.RoleCaption, p, style.PaddingX(8), style.PaddingY(4))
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
			timeLabel = channelPreviewTime(ch.Last.At)
		}
	}

	bg := style.Transparent
	nameWeight := style.Weight(design.FontWeightRegular)
	if selected {
		bg = p.Accent.Alpha(0.11)
	}
	if selected || unread > 0 {
		nameWeight = style.Weight(design.FontWeightMedium)
	}

	myui.ButtonBase().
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
		}).
		Children(func() {
			if ch.Type == protocol.ChannelTypeDirect {
				design.AgentAvatar(display, "orchestrator", 32, p)
			} else if mentionCount > 0 && !selected {
				myui.Box().Style(style.Width(32), style.NoShrink(true), style.Align(style.Center)).Children(func() {
					design.Text("@", design.RoleTitle, p, style.TextColor(p.Accent))
				})
			} else {
				channelMark(32, selected, p)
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
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				design.Text(locales.ChannelsOrchestrator(), design.RoleBody, p, style.SingleLine(true))
				if pg.hasConfiguredAIProvider(s) {
					myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
						design.StatusDot(6, p.Leaf)
						design.Text(locales.ChannelsListening(), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
					})
				} else {
					design.Text(locales.ChannelsUnavailable(), design.RoleCaption, p, style.SingleLine(true))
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
			s.OpenTarget(shell.RouteSessions, sessID)
		}).
		Children(func() {
			design.AgentAvatar(name, sub, 28, p)
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				design.Text(name, design.RoleBody, p, style.SingleLine(true))
				myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
					design.StatusDot(5, dotCol)
					design.Text(sub+" · "+statusText, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
				})
			})
		})
}
