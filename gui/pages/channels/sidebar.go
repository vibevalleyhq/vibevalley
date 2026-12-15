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
						pg.track(s)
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
						next := !ex.createOpenSig.Peek()
						if next {
							pg.ensureChannelBindingMetaLoaded(s, ex)
						}
						ex.createOpenSig.Set(next)
					})
				})
			})

			myui.Show(ex.createOpenSig.Get, func() {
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
					selectedMembers := func() []string {
						pg.track(s)
						pg.extraMu.Lock()
						defer pg.extraMu.Unlock()
						return slices.Clone(getChannelUXLocked(ex).createMembers)
					}
					myui.Dynamic(func() {
						if len(selectedMembers()) > 1 && strings.TrimSpace(ex.createName.Get()) == "" {
							design.Text(locales.ChannelsNameGroupHint(), design.RoleCaption, p, style.TextColor(p.WarnInk)).Label("channel-group-name-hint")
						}
					})
					dIn := design.TextField(ex.createDesc, locales.ChannelsDescriptionOptional(), p)
					dIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
					myui.Dynamic(func() {
						pg.track(s)
						agents := pg.availableChannelAgents(ex)
						if len(agents) == 0 {
							return
						}
						pg.extraMu.Lock()
						selectedMembers := append([]string(nil), getChannelUXLocked(ex).createMembers...)
						pg.extraMu.Unlock()
						myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
							design.Text(uxSwitchLabel(s, "邀请成员（选 1 位且不填频道名则直接私聊）", "Agents (pick 1 with no name for DM)"), design.RoleCaption, p, style.TextColor(p.Muted))
							myui.Row().Style(style.Width(style.Percent(100)), style.Gap(4), style.Wrap(true)).Children(func() {
								for _, ag := range agents {
									agCopy := ag
									picked := slices.Contains(selectedMembers, agCopy.Id)
									bg, fg, bd := p.Page, p.Muted, p.Line
									if picked {
										bg, fg, bd = p.Accent.Alpha(0.14), p.Accent, p.Accent
									}
									lbl := strings.TrimSpace(agCopy.Name)
									if lbl == "" {
										lbl = agCopy.Id
									}
									myui.ButtonBase().
										Label("channel-create-member-"+agCopy.Id).
										Style(
											style.Direction(style.Horizontal), style.Height(24), style.PaddingX(8),
											style.Gap(4), style.Align(style.Center), style.Radius(design.DefaultRadii.SM),
											style.Background(bg), style.BorderWidth(1), style.BorderColor(bd),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											pg.extraMu.Lock()
											u := getChannelUXLocked(ex)
											if idx := slices.Index(u.createMembers, agCopy.Id); idx >= 0 {
												u.createMembers = slices.Delete(u.createMembers, idx, idx+1)
											} else {
												u.createMembers = append(u.createMembers, agCopy.Id)
											}
											pg.extraMu.Unlock()
											bumpChannelUI(s, ex)
										}).
										Children(func() {
											myui.Text(lbl).Style(design.FontSans(), style.FontSize(11), style.TextColor(fg), style.SingleLine(true))
										})
								}
							})
						})
					})
					create := func() {
						pg.extraMu.Lock()
						members := append([]string(nil), getChannelUXLocked(ex).createMembers...)
						pg.extraMu.Unlock()
						_ = pg.CreateChannelWithMembers(s, ex.createName.Peek(), ex.createDesc.Peek(), "", members)
					}
					nIn.OnSubmit(create)
					dIn.OnSubmit(create)
					myui.Row().Style(style.Gap(6)).Children(func() {
						myui.Dynamic(func() {
							members := selectedMembers()
							unnamed := strings.TrimSpace(ex.createName.Get()) == ""
							title := locales.ChannelsCreate()
							if unnamed && len(members) == 1 {
								name := members[0]
								for _, ag := range pg.availableChannelAgents(ex) {
									if ag.Id == name {
										name = cmp.Or(strings.TrimSpace(ag.Name), name)
										break
									}
								}
								title = fmt.Sprintf(locales.ChannelsChatPrivatelyWith(), name)
							}
							design.ActionButton(title, design.ButtonPrimary, p).Label("channel-create-submit").Disabled(unnamed && len(members) != 1).OnClick(create)
						})
						design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).OnClick(func() {
							ex.createOpenSig.Set(false)
							pg.extraMu.Lock()
							getChannelUXLocked(ex).createMembers = nil
							pg.extraMu.Unlock()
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
					pg.track(s)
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
						pg.bump(s)
					}, p)
				})
			})

			// Scrollable unified channels list sorted by most recent activity
			sidebarScroll := design.ScrollContainer(p, func() {
				myui.Dynamic(func() {
					pg.track(s)
					pg.ensureChannelBindingMetaLoaded(s, ex)
					snap := pg.snapshotChannelView(s)
					channels := snap.Channels
					summary := snap.Collab.ChannelSummary
					mentionsByChannel := snap.MentionCountByChannel
					activeID := snap.ActiveID
					chFilter := snap.ChFilter
					agents := pg.availableChannelAgents(ex)

					query := ""
					if pg.ChannelSearch != nil {
						query = strings.TrimSpace(strings.ToLower(pg.ChannelSearch.Get()))
					}

					var visible []protocol.Channel
					var archived []protocol.Channel
					hasDirectOrch := false
					for _, ch := range channels {
						dispName := channelDisplayNameWithAgents(ch, agents)
						if isOrphanRawUUIDDirect(ch, dispName, activeID) {
							continue
						}
						if isOrchestratorDirectChannel(ch) {
							hasDirectOrch = true
						}
						if chFilter == "channel" && ch.Type == protocol.ChannelTypeDirect {
							continue
						}
						if chFilter == "direct" && ch.Type != protocol.ChannelTypeDirect {
							continue
						}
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
					sortByRecency := func(a, b protocol.Channel) int {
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
					slices.SortFunc(visible, sortByRecency)
					slices.SortFunc(archived, sortByRecency)

					showOrchestrator := !hasDirectOrch && chFilter != "channel" && (query == "" || strings.Contains(strings.ToLower(locales.ChannelsOrchestrator()), query) || pinyin.Match(locales.ChannelsOrchestrator(), query))

					myui.Column().Style(style.Padding(0, 8, 12, 8), style.Gap(1), style.Width(style.Percent(100))).Children(func() {
						if len(visible) == 0 && len(archived) == 0 && !showOrchestrator {
							design.Text(locales.ChannelsNoMatchingChannels(), design.RoleMuted, p, style.TextColor(p.Faint), style.Padding(10))
						}
						if len(visible) > 24 {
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
						} else {
							for _, ch := range visible {
								pg.renderChannelListItem(s, p, ch, agents, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
							}
						}

						// Always surface the resident Orchestrator row when not explicitly in channel list.
						if showOrchestrator {
							if len(visible) > 0 {
								myui.Box().Style(style.Height(1), style.Margin(8, 10), style.Background(p.Line))
							}
							pg.renderOrchestratorSidebarRow(s, p, activeID == "orchestrator")
						}

						if len(archived) > 0 {
							myui.Box().Style(style.Height(8))
							design.Text(locales.ChannelsArchived(), design.RoleCaption, p, style.PaddingX(8), style.PaddingY(4))
							for _, ch := range archived {
								pg.renderChannelListItem(s, p, ch, agents, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
							}
						}
					})
				})
			})
			sidebarScroll.TrackScroll(s.ScrollState("channels:sidebar"))
		})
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
			pg.OpenDirectChannel(s, "orchestrator")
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
