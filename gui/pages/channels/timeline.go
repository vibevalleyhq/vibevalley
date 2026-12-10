package channels

import (
	"fmt"
	"maps"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) snapshotChannelView(s *shell.Shell) channelViewSnapshot {
	var collab *protocol.CollabSlice
	if s != nil && s.Bridge != nil {
		collab = s.Bridge.Collab()
	}
	if collab == nil {
		collab = &protocol.CollabSlice{}
	}
	var channels []protocol.Channel
	var mentions []protocol.UserMention
	if collab.Chat != nil {
		channels = collab.Chat.Channels
		mentions = collab.Chat.UserMentions
	}

	mentionCountByChannel := make(map[string]int, len(mentions))
	for _, m := range mentions {
		mentionCountByChannel[m.Channel]++
	}

	pg.mu.RLock()
	activeID := pg.SelectedChannelID
	chFilter := pg.ChannelFilter
	chTab := pg.ChannelTab
	pg.mu.RUnlock()
	if chFilter == "" {
		chFilter = "all"
	}
	if chTab == "" {
		chTab = "chat"
	}

	if activeID == "" && len(channels) > 0 {
		for _, ch := range channels {
			if ch.Default {
				activeID = ch.Id
				break
			}
		}
		if activeID == "" {
			activeID = channels[0].Id
		}
		pg.mu.Lock()
		pg.SelectedChannelID = activeID
		pg.mu.Unlock()
	}

	var activeCh *protocol.Channel
	for i := range channels {
		if channels[i].Id == activeID {
			activeCh = &channels[i]
			break
		}
	}

	var sessions []protocol.SessionView
	if s != nil && s.Bridge != nil {
		if ss := s.Bridge.Sessions(); ss != nil {
			sessions = ss.Sessions
		}
	}

	return channelViewSnapshot{
		Collab:                collab,
		Channels:              channels,
		Mentions:              mentions,
		MentionCountByChannel: mentionCountByChannel,
		ActiveID:              activeID,
		ActiveCh:              activeCh,
		ChFilter:              chFilter,
		ChTab:                 chTab,
		Sessions:              sessions,
	}
}

func (pg *Page) snapshotChannelTimeline(s *shell.Shell) TimelineSnapshot {
	var collabSeq int64
	if s != nil && s.Bridge != nil {
		if col := s.Bridge.Collab(); col != nil {
			collabSeq = col.Seq
		}
	}
	pg.mu.RLock()
	selID := pg.SelectedChannelID
	chTab := pg.ChannelTab
	localLen := len(pg.LocalMessages[selID])
	pg.mu.RUnlock()

	hasConfiguredProvider := pg.hasConfiguredAIProvider(s)

	ex := pg.getExtra()
	pg.extraMu.Lock()
	ux := getChannelUXLocked(ex)
	optRev := ux.optimisticRev
	pendingNote := ex.pendingNoteCardID
	pendingAttach := ex.pendingAttachment
	pendingAttachImg := ex.pendingAttachImg
	storedLen := len(ex.channelMessages[selID])
	fetchedSel := ex.channelMessagesFetched[selID]
	loadingSel := ex.channelMessagesLoading[selID]
	cacheKey := fmt.Sprintf("%d|%s|%s|%d|%d|%d|%t|%t|%t|%s|%s|%t", collabSeq, selID, chTab, localLen, storedLen, optRev, hasConfiguredProvider, fetchedSel, loadingSel, pendingNote, pendingAttach, pendingAttachImg != nil)
	if ex.timelineCacheValid && ex.timelineCacheKey == cacheKey {
		cached := ex.timelineCacheSnap
		pg.extraMu.Unlock()
		return cached
	}
	pg.extraMu.Unlock()

	snap := pg.snapshotChannelView(s)
	activeID := snap.ActiveID
	activeCh := snap.ActiveCh

	pg.ensureChannelMessagesLoaded(s, activeID, activeCh, collabSeq)

	pg.mu.RLock()
	localMsgs := append([]LocalChatMessage(nil), pg.LocalMessages[activeID]...)
	pg.mu.RUnlock()

	pg.extraMu.Lock()
	serverMsgs := append([]protocol.ChatMessage(nil), ex.channelMessages[activeID]...)
	fetchedNow := ex.channelMessagesFetched[activeID]
	loadingNow := ex.channelMessagesLoading[activeID]
	uxNow := getChannelUXLocked(ex)
	optRevNow := uxNow.optimisticRev
	var overlays map[protocol.MessageId]channelMsgOptimistic
	if len(uxNow.optimisticMsgs) > 0 {
		overlays = maps.Clone(uxNow.optimisticMsgs)
	}
	pg.extraMu.Unlock()

	displayName := "general"
	desc := ""
	var repoName string
	if activeCh != nil {
		displayName = channelDisplayName(*activeCh)
		desc = activeCh.Description
		if activeCh.Repo != nil && *activeCh.Repo != "" {
			repoName = *activeCh.Repo
		}
	} else if activeID != "" {
		displayName = activeID
	}
	aboutLine := desc
	if repoName != "" {
		repoHint := locales.ChannelsDefaultRepo() + repoName
		if aboutLine != "" {
			aboutLine += " · " + repoHint
		} else {
			aboutLine = repoHint
		}
	}

	// Collect messages for this channel from persisted channel.message.list + UserMentions (deduped & ordered).
	var mentionMsgs []protocol.ChatMessage
	for _, m := range snap.Mentions {
		if m.Channel == activeID {
			mentionMsgs = append(mentionMsgs, m.Message)
		}
	}
	chanMsgs := applyChannelMsgOptimisticOverlay(mergeChannelMessages(mentionMsgs, serverMsgs), overlays)

	unavailable := !hasConfiguredProvider && activeCh != nil && activeCh.Orchestrator != nil && *activeCh.Orchestrator != ""

	res := TimelineSnapshot{
		Collab:                snap.Collab,
		ActiveID:              activeID,
		ActiveCh:              activeCh,
		ChTab:                 snap.ChTab,
		DisplayName:           displayName,
		Desc:                  desc,
		RepoName:              repoName,
		AboutLine:             aboutLine,
		HasConfiguredProvider: hasConfiguredProvider,
		Unavailable:           unavailable,
		MessagesFetched:       fetchedNow,
		MessagesLoading:       loadingNow,
		PendingNote:           pendingNote,
		PendingAttach:         pendingAttach,
		PendingAttachImg:      pendingAttachImg,
		ChanMsgs:              chanMsgs,
		LocalMsgs:             localMsgs,
	}
	resolvedKey := fmt.Sprintf("%d|%s|%s|%d|%d|%d|%t|%t|%t|%s|%s|%t", collabSeq, activeID, chTab, len(localMsgs), len(serverMsgs), optRevNow, hasConfiguredProvider, fetchedNow, loadingNow, pendingNote, pendingAttach, pendingAttachImg != nil)
	pg.extraMu.Lock()
	ex.timelineSortCount++
	ex.timelineCacheKey = resolvedKey
	ex.timelineCacheSnap = res
	ex.timelineCacheValid = true
	pg.extraMu.Unlock()
	return res
}

func (pg *Page) renderChannelTimelinePane(s *shell.Shell, p design.Palette) {
	ex := pg.getExtra()
	if ex.scrollState == nil {
		ex.scrollState = myui.NewScrollState()
	}
	const awayThresholdPx float32 = 48

	myui.Column().
		Label("channel-timeline-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Background(p.Page)).
		Children(func() {
			// Single clean 44px channel top header + inline management drawers react to s.Rev.
			myui.Dynamic(func() {
				s.TrackRev()
				tl := pg.snapshotChannelTimeline(s)
				pg.renderChannelHeaderBar(s, p, ex, tl)
			})

			myui.DynamicOn(func() string {
				s.TrackRev()
				return pg.Tab()
			}, func(chTab string) {
				if chTab == "issues" || chTab == "crons" {
					myui.Dynamic(func() {
						s.TrackRev()
						tl := pg.snapshotChannelTimeline(s)
						if chTab == "issues" {
							pg.renderChannelIssuesTab(s, p, tl.RepoName)
						} else {
							pg.renderChannelCronsTab(s, p, tl.DisplayName)
						}
					})
					return
				}

				// Main timeline + optional right ChannelPanels drawer (Thread / Pins / Search / Info — hidden at rest).
				myui.Row().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
					myui.Column().Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0)).Children(func() {
						// Virtualized timeline myui.List centered to max-w-3xl (768px) with FollowEnd and scroll anchor compensation.
						myui.Box().Style(style.Position(style.Relative), style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
							pg.extraMu.Lock()
							panelOpenSig := getChannelUXLocked(ex).rightPanelOpenSig
							pg.extraMu.Unlock()

							rowsMemo := myui.NewMemoFunc(func() []chanTimelineRow {
								trackChannelTimeline(s, ex.timelineRev)
								tl := pg.snapshotChannelTimeline(s)
								activeCh := tl.ActiveCh
								activeID := tl.ActiveID
								repoName := tl.RepoName
								chanMsgs := tl.ChanMsgs
								localMsgs := tl.LocalMsgs
								hasMsgs := len(chanMsgs) > 0 || (activeCh != nil && activeCh.Last != nil) || len(localMsgs) > 0

								pg.extraMu.Lock()
								visibleLimit := ex.channelVisibleLimit[activeID]
								if visibleLimit <= 0 {
									visibleLimit = defaultChannelVisibleLimit
								}
								hasServerHistory := len(ex.channelMessages[activeID]) > 0
								if activeID != ex.lastScrollChannel {
									ex.lastScrollChannel = activeID
									clearChannelScrollAnchorLocked(ex)
									ux := getChannelUXLocked(ex)
									ux.pendingAnchorKey = ""
									ux.pendingAnchorChannel = ""
								}
								pg.extraMu.Unlock()

								startIdx := max(0, len(chanMsgs)-visibleLimit)
								hasEarlierLocal := startIdx > 0
								hasEarlierServer := startIdx == 0 && hasServerHistory && len(chanMsgs) > 0 && chanMsgs[0].Number > 1

								rows := make([]chanTimelineRow, 0, len(chanMsgs)-startIdx+len(localMsgs)+2)
								if hasEarlierLocal || hasEarlierServer {
									oldestNum := int64(0)
									if len(chanMsgs) > 0 {
										oldestNum = chanMsgs[0].Number
									}
									rows = append(rows, chanTimelineRow{
										key:              "load-earlier:" + activeID,
										kind:             chanRowLoadEarlier,
										activeID:         activeID,
										hasEarlierServer: hasEarlierServer,
										oldestNum:        oldestNum,
									})
								}
								for i := startIdx; i < len(chanMsgs); i++ {
									msg := chanMsgs[i]
									key := "msg:" + string(msg.Id)
									if msg.Id == "" {
										key = fmt.Sprintf("msg-idx:%s:%d", activeID, i)
									}
									mv := MessageView{
										ID:        msg.Id,
										Number:    msg.Number,
										ChannelID: activeID,
										Repo:      repoName,
										Author:    msg.Name,
										Role:      messageRoleHint(msg),
										Text:      msg.Text,
										At:        msg.At,
										Pinned:    msg.Pinned != nil && *msg.Pinned > 0,
										Edited:    msg.Edited != nil && *msg.Edited > 0,
										ReplyTo:   msg.ReplyTo,
										Reactions: msg.Reactions,
										Note:      msg.Note,
									}
									rows = append(rows, chanTimelineRow{
										key:      key,
										kind:     chanRowMessage,
										activeID: activeID,
										msg:      &mv,
									})
								}
								if len(chanMsgs) == 0 && activeCh != nil && activeCh.Last != nil {
									last := activeCh.Last
									mv := MessageView{
										Author: last.Name,
										Role:   messageRoleHint(protocol.ChatMessage{Name: last.Name}),
										Text:   last.Text,
										At:     last.At,
									}
									rows = append(rows, chanTimelineRow{
										key:      "last:" + activeID,
										kind:     chanRowMessage,
										activeID: activeID,
										msg:      &mv,
									})
								}
								for i, lm := range localMsgs {
									var nc *protocol.NoteCard
									if lm.NoteCardID != "" {
										nc = &protocol.NoteCard{
											ID:       lm.NoteCardID,
											Title:    lm.NoteCardID,
											NoteType: protocol.NoteTypeDoc,
											Version:  1,
										}
									}
									key := "local:" + lm.ID
									if lm.ID == "" {
										key = fmt.Sprintf("local-idx:%s:%d", activeID, i)
									}
									mv := MessageView{
										Author:     lm.Author,
										Role:       "owner",
										Text:       lm.Body,
										Note:       nc,
										Optimistic: lm.Optimistic,
									}
									rows = append(rows, chanTimelineRow{
										key:      key,
										kind:     chanRowMessage,
										activeID: activeID,
										msg:      &mv,
									})
								}
								if !hasMsgs {
									if activeCh != nil && (!tl.MessagesFetched || tl.MessagesLoading) {
										rows = append(rows, chanTimelineRow{key: "loading:" + activeID, kind: chanRowLoading, activeID: activeID})
									} else {
										rows = append(rows, chanTimelineRow{key: "empty:" + activeID, kind: chanRowEmpty, activeID: activeID})
									}
								}
								return rows
							}, nil)

							var list *myui.ListElement[chanTimelineRow, string]
							list = myui.List(rowsMemo, func(r chanTimelineRow) string {
								return r.key
							}, func(r chanTimelineRow, _ myui.ListRow) {
								myui.Column().
									Style(
										style.Width(style.Percent(100)),
										style.Align(style.Center),
										style.PaddingY(10),
										style.PaddingX(func() float32 {
											if panelOpenSig != nil && panelOpenSig.Get() {
												return 4
											}
											return 16
										}),
									).
									Children(func() {
										myui.Column().
											Style(style.Width(style.Percent(100)), style.MaxWidth(768)).
											Children(func() {
												switch r.kind {
												case chanRowLoadEarlier:
													myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center)).Children(func() {
														design.ActionButtonWithIcon("moveUp", locales.ChatLoadEarlierMessages(), design.ButtonSecondary, p).
															Label("channel-load-earlier").
															Style(style.Height(26), style.PaddingX(10)).
															OnClick(func() {
																curRows := rowsMemo.Peek()
																anchorKey := ""
																for _, cr := range curRows {
																	if cr.kind == chanRowMessage {
																		anchorKey = cr.key
																		break
																	}
																}
																pg.extraMu.Lock()
																ux := getChannelUXLocked(ex)
																ux.pendingAnchorKey = anchorKey
																ux.pendingAnchorChannel = r.activeID
																if ex.channelVisibleLimit == nil {
																	ex.channelVisibleLimit = make(map[string]int)
																}
																cur := ex.channelVisibleLimit[r.activeID]
																if cur <= 0 {
																	cur = defaultChannelVisibleLimit
																}
																ex.channelVisibleLimit[r.activeID] = cur + defaultChannelVisibleLimit
																pg.extraMu.Unlock()
																if list != nil {
																	list.HoldPlace()
																}
																if r.hasEarlierServer && r.oldestNum > 1 {
																	pg.loadEarlierChannelMessages(s, r.activeID, r.oldestNum)
																}
																bumpIntSignal(ex.timelineRev)
																pg.applyPendingTimelineAnchor(ex, list, rowsMemo.Peek())
															})
													})
												case chanRowMessage:
													if r.msg != nil {
														pg.renderChannelMessageRow(s, p, *r.msg)
													}
												case chanRowLoading:
													renderChannelTimelineSkeleton(p)
												case chanRowEmpty:
													design.EmptyCard(
														locales.ChannelsNoMessagesYet2(),
														locales.ChannelsSaySomethingOrMention(),
														"", "", nil, p,
													)
												}
											})
									})
							}).
								Label("channel-messages").
								RowHeight(120).
								FollowEnd().
								Overscan(12).
								Keep(func() []int {
									rows := rowsMemo.Get()
									if len(rows) > 0 && rows[0].kind == chanRowLoadEarlier {
										return []int{0}
									}
									return nil
								}).
								Style(
									style.Width(style.Percent(100)),
									style.Height(style.Percent(100)),
									style.Grow(1),
									style.MinHeight(0),
								)
							list.Element.TrackScroll(ex.scrollState)

							myui.Effect(func() {
								pg.applyPendingTimelineAnchor(ex, list, rowsMemo.Get())
							})

							// Floating bottom-right jump-to-latest pill when scrolled up (zero rebuilds per scroll pixel).
							myui.Show(func() bool {
								maxY := ex.scrollState.MaxY()
								curY := ex.scrollState.Y()
								return maxY > awayThresholdPx && (maxY-curY) > awayThresholdPx
							}, func() {
								lbl := "Jump to latest"
								if s != nil && s.Locale == protocol.LocaleZh {
									lbl = "回到底部"
								}
								myui.Box().
									Style(
										style.Position(style.Absolute),
										style.Right(16),
										style.Bottom(12),
										style.ZIndex(15),
									).
									Children(func() {
										myui.ButtonBase().
											Label("channel-jump-latest").
											Style(
												style.Direction(style.Horizontal),
												style.Height(28),
												style.PaddingX(10),
												style.Gap(5),
												style.Align(style.Center),
												style.Radius(99),
												style.Background(p.Elevated),
												style.BorderWidth(1),
												style.BorderColor(p.LineStrong),
												style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
												style.Cursor(style.CursorPointer),
												style.Hover(style.Background(p.Hover)),
											).
											OnClick(func() {
												pg.extraMu.Lock()
												clearChannelScrollAnchorLocked(ex)
												ux := getChannelUXLocked(ex)
												ux.pendingAnchorKey = ""
												ux.pendingAnchorChannel = ""
												pg.extraMu.Unlock()
												list.ScrollToEnd()
											}).
											Children(func() {
												design.Text(lbl, design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
												design.Icon("moveDown", 11, p.Muted)
											})
									})
							})
						})

						pg.renderChannelComposer(s, p, ex)
					})
					myui.Dynamic(func() {
						s.TrackRev()
						tl := pg.snapshotChannelTimeline(s)
						pg.RenderChannelPanels(s, p, tl.ActiveCh, tl.ActiveID, tl.ChanMsgs)
					})
				})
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

func (pg *Page) renderChannelHeaderBar(s *shell.Shell, p design.Palette, ex *channelComposerExtra, tl TimelineSnapshot) {
	activeCh := tl.ActiveCh
	activeID := tl.ActiveID
	chTab := tl.ChTab
	displayName := tl.DisplayName
	aboutLine := tl.AboutLine
	chanMsgs := tl.ChanMsgs

	design.Toolbar(p, func() {
		if activeCh != nil && activeCh.Type == protocol.ChannelTypeDirect {
			design.AgentAvatar(displayName, "orchestrator", 22, p)
		} else {
			myui.Box().Style(
				style.Width(22),
				style.Height(22),
				style.NoShrink(true),
				style.Radius(design.DefaultRadii.MD),
				style.Background(p.Wheat.Alpha(0.16)),
				style.Align(style.Center),
				style.Justify(style.Center),
			).Children(func() {
				design.Text("#", design.RoleMuted, p, style.TextColor(p.WarnInk), style.SingleLine(true))
			})
		}
		design.Text(displayName, design.RoleHeading, p, style.SingleLine(true))
		if aboutLine != "" {
			design.Ellipsis(aboutLine, design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
		}
	}, func() {
		// Mode pills: 频道 / 工单 / 定时任务
		for _, tb := range []struct {
			id    string
			icon  string
			label string
		}{
			{"chat", "chat", locales.ChannelsChat()},
			{"issues", "issues", locales.ChannelsIssues()},
			{"crons", "clock", locales.ChannelsCrons()},
		} {
			tabID := tb.id
			active := chTab == tabID
			attrs := []style.Attr{
				style.Direction(style.Horizontal),
				style.Height(26),
				style.PaddingX(9),
				style.Gap(5),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Radius(design.DefaultRadii.MD),
				style.Cursor(style.CursorPointer),
			}
			fg := p.Muted
			if active {
				fg = p.Ink
				attrs = append(attrs,
					style.Background(p.Selected),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				)
			} else {
				attrs = append(attrs, style.Hover(style.Background(p.Hover)))
			}
			myui.ButtonBase().Label("channel-tab-" + tabID).Style(attrs...).OnClick(func() {
				pg.mu.Lock()
				pg.ChannelTab = tabID
				pg.mu.Unlock()
				s.Bump()
			}).Children(func() {
				design.Icon(tb.icon, 12.5, fg)
				design.Text(tb.label, design.RoleMuted, p, style.TextColor(fg), style.SingleLine(true))
			})
		}

		design.IconButton("record", locales.ChannelsVoiceMode(), s.Voice.Snapshot().Active, p).OnClick(func() {
			if s.Voice.Snapshot().Active {
				s.Voice.StopCall()
			} else {
				s.Voice.StartCall("voice-" + activeID)
			}
			s.Bump()
		})
		design.IconButton("search", locales.ChannelsSearchChannel(), false, p).Label("channel-search-toggle").OnClick(func() {
			pg.OpenChannelPanel(s, ChannelPanelSearch, nil)
		})
		design.IconButton("more", locales.ChannelsChannelOptions(), false, p).Label("channel-options-toggle").OnClick(func() {
			pg.extraMu.Lock()
			if activeCh != nil {
				ex.editChName.Set(channelDisplayName(*activeCh))
				ex.editChDesc.Set(activeCh.Description)
			}
			pg.extraMu.Unlock()
			pg.OpenChannelPanel(s, ChannelPanelInfo, nil)
		})
	})
	pg.renderChannelConnectorBacklogBanner(s, p, tl.Collab)

	pg.extraMu.Lock()
	searchOpen := ex.searchOpen
	optionsOpen := ex.optionsOpen
	pinsOpen := ex.pinsOpen
	searchHits := append([]protocol.ChatMessage(nil), ex.searchResults...)
	pinnedList := append([]protocol.ChatMessage(nil), ex.pinnedMessages...)
	previewDelInfo := ex.previewDeleteInfo
	statusNotice := ex.statusNotice
	pg.extraMu.Unlock()

	if searchOpen {
		myui.Row().Label("channel-search-bar").Style(
			style.Width(style.Percent(100)),
			style.Padding(8, 16, 8, 16),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).Children(func() {
			sIn := myui.TextInput(ex.searchQuery)
			sIn.Placeholder(locales.ChannelsSearchMessagesInChannel())
			sIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
			design.ActionButton(locales.ChannelsSearch(), design.ButtonSecondary, p).Label("channel-search-submit").OnClick(func() {
				_ = pg.SearchChannelMessages(s, activeID, ex.searchQuery.Get())
			})
			if len(searchHits) > 0 {
				myui.Textf("%d %s", len(searchHits), locales.ChannelsHits()).Style(
					style.Font(design.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
			}
		})
	}

	if optionsOpen {
		archived := activeCh != nil && activeCh.Archived != nil
		myui.Column().Label("channel-options-drawer").Style(
			style.Width(style.Percent(100)),
			style.Padding(10, 16, 10, 16),
			style.Gap(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				nIn := myui.TextInput(ex.editChName)
				nIn.Placeholder(locales.ChannelsChannelName())
				nIn.Style(style.Width(180), style.Height(28), style.FontSize(12))
				dIn := myui.TextInput(ex.editChDesc)
				dIn.Placeholder(locales.ChannelsDescription())
				dIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
				design.ActionButton(locales.CommonSave(), design.ButtonPrimary, p).Label("channel-update-save").OnClick(func() {
					_ = pg.UpdateChannel(s, activeID, ex.editChName.Get(), ex.editChDesc.Get())
				})
			})
			myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
				design.ActionButton(locales.ChannelsMarkRead(), design.ButtonSecondary, p).Label("channel-mark-read").OnClick(func() {
					var lastNum int64
					if len(chanMsgs) > 0 {
						lastNum = chanMsgs[len(chanMsgs)-1].Number
					}
					_ = pg.MarkChannelRead(s, activeID, lastNum)
				})
				design.ActionButton(locales.ChannelsMarkUnread(), design.ButtonSecondary, p).Label("channel-mark-unread").OnClick(func() {
					var firstNum int64 = 1
					if len(chanMsgs) > 0 {
						firstNum = chanMsgs[0].Number
					}
					_ = pg.MarkChannelUnread(s, activeID, firstNum)
				})
				design.ActionButton(locales.ChannelsMentionsOnly(), design.ButtonSecondary, p).Label("channel-notify-mentions").OnClick(func() {
					_ = pg.SetChannelNotify(s, activeID, protocol.NotifyMentions)
				})
				design.ActionButton(locales.ChannelsPins(), design.ButtonSecondary, p).Label("channel-pins-load").OnClick(func() {
					pg.extraMu.Lock()
					ex.pinsOpen = !ex.pinsOpen
					pg.extraMu.Unlock()
					_ = pg.LoadChannelPins(s, activeID)
				})
				design.ActionButton(locales.ChannelsDirectDm(), design.ButtonSecondary, p).Label("channel-direct-create").OnClick(func() {
					_ = pg.OpenDirectChannel(s, "orchestrator")
				})
				design.ActionButton(locales.ChannelsStopSession(), design.ButtonSecondary, p).Label("channel-session-stop").OnClick(func() {
					sessID := ""
					if sess := s.Bridge.Sessions(); sess != nil {
						chSessions := FilterSessionsForChannel(sess.Sessions, activeID)
						for _, sv := range chSessions {
							if sv.Phase.Tag == protocol.PhaseKindWorking {
								sessID = string(sv.Id)
								break
							}
						}
						if sessID == "" && len(chSessions) > 0 {
							sessID = string(chSessions[0].Id)
						}
					}
					if sessID == "" {
						return
					}
					_ = pg.StopChannelSession(s, sessID)
				})
				archLbl := locales.ChannelsArchive()
				if archived {
					archLbl = locales.ChannelsUnarchive()
				}
				design.ActionButton(archLbl, design.ButtonGhost, p).Label("channel-archive-toggle").OnClick(func() {
					_ = pg.SetChannelArchived(s, activeID, !archived)
				})
				design.ActionButton(locales.ChannelsPreviewDelete(), design.ButtonGhost, p).Label("channel-delete-preview").OnClick(func() {
					_ = pg.PreviewDeleteChannel(s, activeID)
				})
				if previewDelInfo != "" {
					design.ActionButton(locales.ChannelsConfirmDelete(), design.ButtonDanger, p).Label("channel-delete-confirm").OnClick(func() {
						_ = pg.DeleteChannel(s, activeID)
					})
				}
			})
			if pinsOpen {
				myui.Textf("%s: %d", locales.ChannelsPinnedMessages2(), len(pinnedList)).Style(
					style.Font(design.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
			}
			if previewDelInfo != "" {
				design.Text(previewDelInfo, design.RoleMuted, p, style.TextColor(p.Berry))
			}
			if statusNotice != "" {
				design.Text(statusNotice, design.RoleMuted, p, style.TextColor(p.Accent))
			}
		})
	}
}
