package channels

import (
	"fmt"
	"maps"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blocks"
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
			// Keep the timeline and composer mounted while the channel header updates.
			myui.Dynamic(func() {
				pg.track(s)
				tl := pg.snapshotChannelTimeline(s)
				pg.renderChannelHeaderBar(s, p, ex, tl)
			})

			myui.DynamicOn(func() string {
				pg.track(s)
				return pg.Tab()
			}, func(chTab string) {
				if chTab == "issues" || chTab == "crons" {
					myui.Dynamic(func() {
						pg.track(s)
						tl := pg.snapshotChannelTimeline(s)
						if chTab == "issues" {
							pg.renderChannelIssuesTab(s, p, tl.RepoName)
						} else {
							pg.renderChannelCronsTab(s, p, tl.ActiveID)
						}
					})
					return
				}

				// Main timeline + optional right ChannelPanels drawer (Thread / Pins / Search / Info — hidden at rest).
				myui.Row().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
					myui.Column().Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0)).Children(func() {
						// Virtualized timeline myui.List centered to the composer width with FollowEnd and scroll anchor compensation.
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
								hasMsgs := len(chanMsgs) > 0 || len(localMsgs) > 0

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
								quotes := replyPreviews(chanMsgs)
								now := time.Now()
								var previousAt int64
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
										Role:      blocks.ChatAuthorRole(msg),
										Text:      msg.Text,
										At:        msg.At,
										Pinned:    msg.Pinned != nil && *msg.Pinned > 0,
										Edited:    msg.Edited != nil && *msg.Edited > 0,
										ReplyTo:   msg.ReplyTo,
										Reactions: msg.Reactions,
										Note:      msg.Note,
									}
									if msg.ReplyTo != nil {
										mv.ReplyPreview = quotes[*msg.ReplyTo]
									}
									firstUnread := activeCh != nil && activeCh.Read != nil && *activeCh.Read > 0 &&
										msg.Number > *activeCh.Read && (i == 0 || chanMsgs[i-1].Number <= *activeCh.Read)
									rows = append(rows, chanTimelineRow{
										day:         dayHeading(now, msg.At, previousAt),
										firstUnread: firstUnread,
										key:         key,
										kind:        chanRowMessage,
										activeID:    activeID,
										msg:         &mv,
									})
									previousAt = msg.At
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
							}, func(r chanTimelineRow, row myui.ListRow) {
								myui.Column().
									Style(
										style.Width(style.Percent(100)),
										style.MinWidth(0),
										style.PaddingBottom(3),
										style.PaddingTop(func() float32 {
											// The list clips its first toolbar unless a divider already leaves room.
											if r.msg != nil && r.msg.ID != "" && !r.firstUnread && r.day == "" && row.Index() == 0 {
												return 3 + messageToolbarOverhang
											}
											return 3
										}),
										style.PaddingX(func() float32 {
											if panelOpenSig != nil && panelOpenSig.Get() {
												return 12
											}
											return 20
										}),
									).
									Children(func() {
										myui.Column().
											Style(style.Width(style.Percent(100)), style.MinWidth(0)).
											Children(func() {
												switch r.kind {
												case chanRowLoadEarlier:
													myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center)).Children(func() {
														design.ActionButtonWithIcon("moveUp", locales.ChatLoadEarlierMessages(), design.ButtonGhost, p).
															Label("channel-load-earlier").
															Style(style.Height(24), style.PaddingX(10)).
															OnClick(func() {
																pg.expandEarlierChannelTimeline(s, ex, list, rowsMemo, r)
															})
													})
												case chanRowMessage:
													if r.firstUnread {
														renderMessageDivider(locales.InboxUnread(), true, p)
													} else if r.day != "" {
														renderMessageDivider(r.day, false, p)
													}
													if r.msg != nil {
														pg.renderChannelMessageRow(s, p, *r.msg)
													}
												case chanRowLoading:
													renderChannelTimelineSkeleton(p)
												case chanRowEmpty:
													renderChannelWelcome(p)
												}
											})
									})
							}).
								Label("channel-messages").
								EstimatedRowHeight(76).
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

							myui.Effect(func() {
								y := ex.scrollState.Y()
								maxY := ex.scrollState.MaxY()
								if maxY <= 0 || y > 120 || (maxY-y) <= 16 {
									return
								}
								curRows := rowsMemo.Peek()
								if len(curRows) == 0 || curRows[0].kind != chanRowLoadEarlier {
									return
								}
								r := curRows[0]
								pg.extraMu.Lock()
								ux := getChannelUXLocked(ex)
								busy := ux.pendingAnchorKey != "" || (r.hasEarlierServer && ex.channelMessagesLoading[r.activeID])
								pg.extraMu.Unlock()
								if busy {
									return
								}
								pg.expandEarlierChannelTimeline(s, ex, list, rowsMemo, r)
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
						pg.track(s)
						tl := pg.snapshotChannelTimeline(s)
						pg.RenderChannelPanels(s, p, tl.ActiveCh, tl.ActiveID, tl.ChanMsgs)
					})
				})
			})
		})
}
