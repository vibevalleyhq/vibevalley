package channels

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blocks"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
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

	ex := pg.channelState()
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

	allAgents := pg.availableChannelAgents(ex)
	channelAgents := activeChannelAgents(activeCh, allAgents)
	displayName := "general"
	desc := ""
	var repoName string
	if activeCh != nil {
		displayName = channelDisplayNameWithAgents(*activeCh, allAgents)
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

	needsVivianProvider := false
	for _, ag := range channelAgents {
		if strings.EqualFold(strings.TrimSpace(ag.Runtime), "vivian") {
			needsVivianProvider = true
			break
		}
	}
	unavailable := !hasConfiguredProvider && needsVivianProvider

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
		ChannelAgents:         channelAgents,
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
	ex := pg.channelState()
	if ex.scrollState == nil {
		ex.scrollState = myui.NewScrollState()
	}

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
									sendKey := ""
									if msg.SendKey != nil {
										sendKey = *msg.SendKey
									}
									permResolved := false
									if strings.HasPrefix(sendKey, "ch-perm:") {
										for j := i + 1; j < len(chanMsgs); j++ {
											if chanMsgs[j].SendKey != nil {
												sk := *chanMsgs[j].SendKey
												if strings.HasPrefix(sk, "ch-cmd:") || strings.HasPrefix(sk, "ch-agent-reply:") {
													permResolved = true
													break
												}
											}
										}
									}
									mv := MessageView{
										ID:           msg.Id,
										Number:       msg.Number,
										ChannelID:    activeID,
										Repo:         repoName,
										Author:       msg.Name,
										Role:         blocks.ChatAuthorRole(msg),
										Text:         msg.Text,
										At:           msg.At,
										Pinned:       msg.Pinned != nil && *msg.Pinned > 0,
										Edited:       msg.Edited != nil && *msg.Edited > 0,
										ReplyTo:      msg.ReplyTo,
										Reactions:    msg.Reactions,
										Attachments:  msg.Attachments,
										SendKey:      sendKey,
										PermResolved: permResolved,
										Note:         msg.Note,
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
									if activeCh != nil && !tl.MessagesFetched {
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
													renderChannelWelcome(p, pg.snapshotChannelTimeline(s))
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

							// Subtle floating bottom-right jump-to-latest button (only after meaningful upward scroll).
							chat.JumpToLatestButton(p, "channel-jump-latest", func() bool {
								if !list.Valid() || list.AtEnd() {
									return false
								}
								return chat.ShouldShowJumpToLatest(ex.scrollState.MaxY(), ex.scrollState.Y())
							}, s != nil && s.Locale == protocol.LocaleZh, func() {
								pg.extraMu.Lock()
								clearChannelScrollAnchorLocked(ex)
								ux := getChannelUXLocked(ex)
								ux.pendingAnchorKey = ""
								ux.pendingAnchorChannel = ""
								pg.extraMu.Unlock()
								list.ScrollToEnd()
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

func (pg *Page) renderChannelMessageRow(s *shell.Shell, p design.Palette, msg MessageView) {
	author := msg.Author
	if author == "" {
		author = locales.ChannelsMember()
	}
	timeText := ""
	if msg.At > 0 {
		timeText = formatChannelClock(s, msg.At)
	}
	ex := pg.channelState()
	pg.extraMu.Lock()
	selected := msg.ID != "" && ex.activeMsgID == msg.ID
	editing := msg.ID != "" && ex.editingMsgID == msg.ID
	pg.extraMu.Unlock()

	rowBg := style.Transparent
	if selected {
		rowBg = p.Hover
	}

	rowEl := myui.Box().
		Label("channel-msg-row-"+string(msg.ID)).
		Group().
		Style(
			style.Position(style.Relative),
			style.Width(style.Percent(100)),
			style.Padding(6, 8, 6, 8),
			style.Radius(design.DefaultRadii.MD),
			style.Background(rowBg),
			style.Hover(style.Background(p.Hover)),
		).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Gap(12), style.Align(style.Start)).
				Children(func() {
					design.AgentAvatar(author, msg.Role, 36, p)

					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
						// Header row: Author (13px 600) + Time (12px 400 muted) + Pinned + Optimistic (click header to toggle floating message toolbar)
						myui.ButtonBase().
							Label("channel-msg-header-"+string(msg.ID)).
							Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center), style.Justify(style.Start), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								if msg.ID == "" {
									return
								}
								pg.extraMu.Lock()
								if ex.activeMsgID == msg.ID {
									ex.activeMsgID = ""
									ex.quickReactMsgID = ""
									ex.moreMenuMsgID = ""
									ex.confirmDeleteMsgID = ""
								} else {
									ex.activeMsgID = msg.ID
									ex.editMsgDraft.Set(msg.Text)
								}
								pg.extraMu.Unlock()
								bumpChannelUI(s, ex)
							}).
							Children(func() {
								design.Ellipsis(author, design.RoleHeading, p, style.MinWidth(0), style.FontSize(13.5))
								if timeText != "" {
									design.Text(timeText, design.RoleCaption, p, style.NoShrink(true), style.SingleLine(true))
								}
								if msg.Pinned {
									myui.Row().Style(style.Gap(4), style.NoShrink(true), style.Align(style.Center)).Children(func() {
										design.Icon("pin", 12, p.WarnInk)
										design.Text(locales.ChannelsPinned(), design.RoleCaption, p, style.TextColor(p.WarnInk), style.SingleLine(true))
									})
								}
								if msg.Edited {
									edLbl := "(edited)"
									if s != nil && s.Locale == protocol.LocaleZh {
										edLbl = "(已编辑)"
									}
									design.Text(edLbl, design.RoleCaption, p, style.SingleLine(true))
								}
								if msg.ReplyPreview == "" && msg.ReplyTo != nil && *msg.ReplyTo > 0 {
									myui.Row().Style(style.Align(style.Center), style.Gap(3), style.NoShrink(true)).Children(func() {
										design.Icon("reply", 11, p.Faint)
										myui.Textf("#%d", *msg.ReplyTo).Style(
											design.FontMono(),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.SingleLine(true),
										)
									})
								}
								if msg.Optimistic {
									design.Tag(locales.ChannelsSending(), design.TagToneWait, p)
								}
							})

						if msg.ReplyPreview != "" {
							myui.Row().Label("channel-quote-"+string(msg.ID)).Style(style.Width(style.Percent(100)), style.MinWidth(0),
								style.Padding(2, 8), style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.LineStrong), style.Align(style.Center), style.Gap(6)).Children(func() {
								design.Icon("reply", 12, p.Faint)
								design.Ellipsis(msg.ReplyPreview, design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
							})
						}

						// Inline EditBox when editing, else rich message body
						if editing {
							pg.RenderChannelEditBox(s, p, msg)
						} else if strings.TrimSpace(msg.Text) != "" {
							pg.renderChannelRichBody(s, p, "chan-msg:"+string(msg.ID), msg.Text)
						}

						// Crisp Papertrails NoteCard embed matching chat-channel-light.png
						if msg.Note != nil && msg.Note.ID != "" {
							pg.renderChannelNoteCard(s, p, msg.Note)
						}

						// Attached file/image chips
						if len(msg.Attachments) > 0 {
							myui.Row().Label("channel-msg-attachments-"+string(msg.ID)).Style(style.Wrap(true), style.Gap(6), style.PaddingTop(2)).Children(func() {
								for _, att := range msg.Attachments {
									lbl := strings.TrimSpace(att.Name)
									if lbl == "" {
										lbl = att.Id
									}
									design.TagWithIcon("attach", lbl, design.TagToneNeutral, p)
								}
							})
						}

						// Inline one-click approval buttons for channel Bot permission notices
						if strings.HasPrefix(msg.SendKey, "ch-perm:") {
							pg.renderChannelPermActionRow(s, p, msg)
						}

						// Reactions & automated 👀 handed receipts matching MessageParts.tsx:363-435
						if len(msg.Reactions) > 0 {
							part := PartitionChannelReactions(msg.Reactions)
							if len(part.HandedBy) > 0 {
								myui.Row().Label("message-handed-status").Style(style.Gap(4), style.Align(style.Center), style.PaddingTop(2)).Children(func() {
									design.Icon("check", 11, p.Faint)
									myui.Textf("%s %s", strings.Join(part.HandedBy, "、"), locales.ChannelsReceived()).Style(
										design.FontSans(),
										style.FontSize(11),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								})
							}
							if len(part.Emojis) > 0 {
								myui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center), style.PaddingTop(2)).Children(func() {
									for _, rx := range part.Emojis {
										curRx := rx
										count := len(curRx.By)
										if count == 0 {
											count = 1
										}
										mine := slices.Contains(curRx.By, "user")
										pillBg := p.Page
										pillBorder := p.Line
										if mine {
											pillBg = p.Selected
											pillBorder = p.Accent
										}
										myui.ButtonBase().
											Label("channel-reaction-"+string(msg.ID)+"-"+curRx.Emoji).
											Style(
												style.Direction(style.Horizontal),
												style.NoShrink(true),
												style.PaddingX(8),
												style.PaddingY(2),
												style.Gap(4),
												style.Align(style.Center),
												style.Radius(999),
												style.Background(pillBg),
												style.BorderWidth(1),
												style.BorderColor(pillBorder),
												style.Cursor(style.CursorPointer),
												style.Hover(style.Background(p.Hover)),
											).
											OnClick(func() {
												nextOn := ChannelReactionNextOn(msg.Reactions, curRx.Emoji, "user")
												_ = pg.ToggleMessageReaction(s, msg.ID, curRx.Emoji, nextOn)
											}).
											Children(func() {
												myui.Textf("%s %d", curRx.Emoji, count).Style(
													design.FontSans(),
													style.FontSize(12),
													style.FontWeight(design.FontWeightRegular),
													style.TextColor(p.Ink),
													style.SingleLine(true),
												)
											})
									}
								})
							}
						}
					})
				})

			// Floating Hover Message Action Pill anchored top-right (Group/GroupHover zero-binding reveal)
			if msg.ID != "" {
				pg.RenderFloatingMessageToolbar(s, p, msg)
			}
		})
	pg.attachChannelMessageShare(rowEl, s, msg)
}

func (pg *Page) renderChannelNoteCard(s *shell.Shell, p design.Palette, note *protocol.NoteCard) {
	nid := note.ID
	title := note.Title
	if title == "" {
		title = nid
	}
	ver := note.Version
	if ver <= 0 {
		ver = 1
	}
	typeLabel := locales.ChannelsDoc()
	switch note.NoteType {
	case protocol.NoteTypeBase:
		typeLabel = "Base"
	case protocol.NoteTypeCanvas:
		typeLabel = locales.ChannelsWhiteboard()
	case protocol.NoteTypeMedia:
		typeLabel = locales.ChannelsMedia()
	}

	// TSX NoteCard.tsx:79-93: max-w-md (448), rounded-lg (8), px-3 py-2.5 gap-3, border-line bg-page
	myui.ButtonBase().
		Label("NoteCard "+nid).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.MaxWidth(448),
			style.Padding(10, 12, 10, 12),
			style.Gap(12),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			s.OpenTarget(shell.RouteNotes, nid)
		}).
		Children(func() {
			myui.Box().Style(
				style.Width(36),
				style.Height(36),
				style.NoShrink(true),
				style.Radius(design.DefaultRadii.MD),
				style.Background(p.Side),
				style.Align(style.Center),
				style.Justify(style.Center),
			).Children(func() {
				design.Icon("notes", 18, p.Muted)
			})
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Text(title, design.RoleHeading, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					myui.Box().Style(
						style.NoShrink(true),
						style.Radius(design.DefaultRadii.XS),
						style.Background(p.Hover),
						style.PaddingX(6),
						style.PaddingY(1),
					).Children(func() {
						design.Text(typeLabel, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
					})
				})
				myui.Textf("%s %d %s", locales.ChannelsV(), ver, locales.ChannelsLabel()).Style(
					design.FontSans(),
					style.FontSize(12),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
			})
			design.Icon("next", 12, p.Faint)
		})
}

func (pg *Page) renderChannelRichBody(s *shell.Shell, p design.Palette, cacheKey, text string) {
	rich.VvMarkdown(p, rich.VvMarkdownProps{
		Source:       text,
		Size:         rich.MarkdownSizeBase,
		Mentions:     true,
		AllowGenUI:   true,
		AllowWidget:  true,
		Selectable:   true,
		StreamEngine: rich.CachedStreamEngine(cacheKey, true, true),
		Highlight:    widgets.ShikiHighlight,
		OnCodeCopy: func(code string) {
			platform.ClipboardWrite(code)
		},
		OnImageCopy: func(raw []byte) {
			_ = platform.ClipboardWriteImage(raw)
		},
		OnImageShare: func(raw []byte, alt string) {
			if pg.OnOpenImageShare != nil {
				pg.OnOpenImageShare(s, raw, alt, "Channels", "")
			}
		},
		OnLinkPress: func(linkEv rich.VvLinkPressEvent) {
			if pg.OnOpenMarkdownLink != nil {
				pg.OnOpenMarkdownLink(s, linkEv.URL)
			}
		},
		OnIssuePress: func(ev rich.VvIssuePressEvent) {
			if s != nil {
				s.OpenIssueNumber(ev.Number)
			}
		},
		OnNotePress: func(ev rich.VvNotePressEvent) {
			if s != nil {
				s.OpenTarget(shell.RouteNotes, ev.ID)
			}
		},
	})
}

func (pg *Page) attachChannelMessageShare(el myui.Element, s *shell.Shell, msg MessageView) {
	if s == nil {
		return
	}
	el.ContextMenu(func(m *myui.Menu) {
		m.EditItems()
		m.Separator()
		lbl := "生成 VibeValley 分享卡片…"
		if s.Locale == protocol.LocaleEn {
			lbl = "Create VibeValley Share Card…"
		}
		m.Item(lbl).OnClick(func() {
			text := shell.ExtractSelectedText(el)
			if text == "" {
				text = strings.TrimSpace(msg.Text)
			}
			ts := ""
			if msg.At > 0 {
				ts = time.UnixMilli(msg.At).Format("2006.01.02 15:04")
			}
			src := "#" + msg.ChannelID
			if msg.ChannelID == "" {
				src = "Channels"
			}
			if pg.OnOpenShareCard != nil {
				pg.OnOpenShareCard(s, text, src, msg.Author, ts)
			}
		})
	})
}

var (
	channelInlineRefRe     = regexp.MustCompile(`(#[0-9]+|@[a-zA-Z0-9_\-\p{Han}]+)`)
	shikiCodeSpanBaseStyle = style.Of(
		design.FontMono(),
		style.FontSize(12.5),
	)
)

// RenderMessageInlineTokens renders inline code pills, clickable #N IssueChips, and @agent mention pills.
func (pg *Page) RenderMessageInlineTokens(s *shell.Shell, p design.Palette, line string) {
	if strings.Contains(line, "`") || !channelInlineRefRe.MatchString(line) {
		pg.renderChannelRichBody(s, p, "", line)
		return
	}

	// Highlight clickable #N IssueChips and @agent mention pills while keeping resting typography crisp.
	matches := channelInlineRefRe.FindAllStringIndex(line, -1)
	if len(matches) == 0 {
		pg.renderChannelRichBody(s, p, "", line)
		return
	}
	var board *protocol.BoardSlice
	if s != nil && s.Bridge != nil {
		board = s.Bridge.Board()
	}
	myui.Row().Style(style.Align(style.Center), style.Wrap(true), style.Gap(3)).Children(func() {
		cursor := 0
		for _, loc := range matches {
			if loc[0] > cursor {
				seg := strings.TrimSpace(line[cursor:loc[0]])
				if seg != "" {
					design.Text(seg, design.RoleBody, p, style.LineHeight(1.57)).Selectable()
				}
			}
			tok := line[loc[0]:loc[1]]
			if rawNum, ok := strings.CutPrefix(tok, "#"); ok {
				num, _ := strconv.ParseInt(rawNum, 10, 64)
				var matchedID protocol.IssueId
				if board != nil {
					for _, iss := range board.Issues {
						if iss.Number == num {
							matchedID = iss.Id
							break
						}
					}
				}
				issueTarget := matchedID
				myui.ButtonBase().
					Label("channel-issue-chip-"+tok).
					Style(
						style.Direction(style.Horizontal),
						style.PaddingX(5),
						style.PaddingY(1),
						style.Align(style.Center),
						style.Radius(4),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if s != nil {
							s.OpenTarget(shell.RouteBoard, issueTarget)
						}
					}).
					Children(func() {
						design.Text(tok, design.RoleCode, p, style.TextColor(p.Accent), style.SingleLine(true))
					})
			} else {
				myui.Box().
					Style(
						style.PaddingX(5),
						style.PaddingY(1),
						style.Radius(4),
						style.Background(p.InfoSoft),
					).
					Children(func() {
						design.Text(tok, design.RoleBody, p, style.TextColor(p.InfoInk), style.SingleLine(true))
					})
			}
			cursor = loc[1]
		}
		if cursor < len(line) {
			tail := strings.TrimSpace(line[cursor:])
			if tail != "" {
				design.Text(tail, design.RoleBody, p, style.LineHeight(1.57)).Selectable()
			}
		}
	})
}

// RenderShikiCodeCard renders a kit/shiki syntax-highlighted fenced code block with wrap toggle and copy button.
func (pg *Page) RenderShikiCodeCard(s *shell.Shell, p design.Palette, blockKey, lang, code string) {
	wrapSig := pg.codeWrapSignal(blockKey)

	codeLines := strings.Split(code, "\n")
	langLabel := lang
	if langLabel == "" {
		langLabel = "text"
	}
	shikiLines := widgets.ShikiHighlight(langLabel, code, p.Dark)

	myui.Column().
		Label("channel-shiki-code-"+blockKey).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.CodeBg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Dynamic(func() {
				wrapped := wrapSig.Get()
				myui.Row().Style(
					style.Width(style.Percent(100)),
					style.Height(30),
					style.PaddingX(12),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).Children(func() {
					myui.Textf("%s · %d %s", langLabel, len(codeLines), locales.ChannelsLines()).Style(
						design.FontMono(),
						style.FontSize(11),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						wrapLbl := locales.ChannelsWrap()
						if wrapped {
							wrapLbl = locales.ChannelsWrapped()
						}
						myui.ButtonBase().Label("code-wrap-" + blockKey).Style(style.Cursor(style.CursorPointer)).OnClick(func() {
							wrapSig.Set(!wrapSig.Peek())
						}).Children(func() {
							design.Text(wrapLbl, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
						})
						myui.ButtonBase().Label("code-copy-" + blockKey).Style(style.Cursor(style.CursorPointer)).OnClick(func() {
							platform.ClipboardWrite(code)
							if s != nil && s.Toasts != nil {
								s.Toasts.Push(time.Now(), locales.ChannelsCopiedCode(), fmt.Sprintf("%s (%d 行)", langLabel, len(codeLines)), design.TagToneOk, 1800*time.Millisecond)
							}
							if s != nil {
								s.BumpChrome()
							}
						}).Children(func() {
							design.Icon("copy", 12, p.Muted)
						})
					})
				})
				myui.Column().Style(style.Width(style.Percent(100)), style.Padding(10, 12, 10, 12), style.Gap(3)).Children(func() {
					if len(shikiLines) > 0 {
						for _, sl := range shikiLines {
							spans := make([]myui.Span, 0, len(sl.Tokens))
							for _, tok := range sl.Tokens {
								attrs := []style.Attr{shikiCodeSpanBaseStyle, style.TextColor(tok.Color)}
								spans = append(spans, myui.Span{
									Text:  tok.Text,
									Style: style.Of(attrs...),
								})
							}
							if len(spans) == 0 {
								myui.Box().Style(style.Height(14))
							} else {
								myui.RichText(func() { myui.Spans(spans) })
							}
						}
					} else {
						for _, cl := range codeLines {
							design.Text(cl, design.RoleCode, p, style.LineHeight(1.55))
						}
					}
				})
			})
		})
}

// RenderChannelEditBox renders the inline message editor matching MessageParts.tsx:708-782.
func (pg *Page) RenderChannelEditBox(s *shell.Shell, p design.Palette, msg MessageView) {
	ex := pg.channelState()
	myui.Column().
		Label("channel-msg-edit-box-"+string(msg.ID)).
		Style(style.Width(style.Percent(100)), style.Gap(6), style.PaddingTop(2)).
		Children(func() {
			saveEdit := func() {
				_ = pg.UpdateChannelMessage(s, msg.ID, ex.editMsgDraft.Get())
				pg.extraMu.Lock()
				ex.editingMsgID = ""
				pg.extraMu.Unlock()
				bumpChannelUI(s, ex)
			}
			cancelEdit := func() {
				pg.extraMu.Lock()
				ex.editingMsgID = ""
				pg.extraMu.Unlock()
				bumpChannelUI(s, ex)
			}
			myui.Box().Style(
				style.Width(style.Percent(100)),
				style.Padding(6, 10, 6, 10),
				style.Radius(design.DefaultRadii.MD),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Focus),
			).Children(func() {
				eIn := design.HeadlessInput(ex.editMsgDraft)
				eIn.OnSubmit(saveEdit)
				eIn.OnKey(func(ev myui.KeyEvent) bool {
					if ev.Key == myui.KeyEscape {
						cancelEdit()
						return true
					}
					return false
				})
				eIn.Style(
					style.Width(style.Percent(100)),
					style.Height(26),
					style.Padding(0),
					style.Background(style.Transparent),
					style.BorderWidth(0),
					design.FontSans(),
					style.FontSize(13.5),
					style.TextColor(p.Ink),
				)
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				design.Text(locales.ChannelsEnterToSaveEsc(), design.RoleMuted, p, style.SingleLine(true))
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Label("msg-edit-cancel-" + string(msg.ID)).OnClick(cancelEdit)
					design.ActionButton(locales.CommonSave(), design.ButtonPrimary, p).Label("msg-edit-save-" + string(msg.ID)).OnClick(saveEdit)
				})
			})
		})
}

func floatingToolbarIconBtn(label, tooltip, icon string, iconSize float32, color, hoverColor style.Color, onClick func()) {
	myui.ButtonBase().
		Label(label).
		Tooltip(tooltip).
		Style(
			style.Width(28),
			style.Height(28),
			style.NoShrink(true),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(5),
			style.Hover(style.Background(hoverColor)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(onClick).
		Children(func() {
			design.Icon(icon, iconSize, color)
		})
}

const messageToolbarOverhang = 12

// RenderFloatingMessageToolbar renders the progressive-disclosure hover pill (#019):
// 4 primary icons (React, Thread, Share Card, More) with Pin/Edit/Quote/Promote/Delete tucked in More (#061/#099).
func (pg *Page) RenderFloatingMessageToolbar(s *shell.Shell, p design.Palette, msg MessageView) {
	ex := pg.channelState()
	pg.extraMu.Lock()
	selected := ex.activeMsgID == msg.ID
	quickReactOpen := ex.quickReactMsgID == msg.ID
	moreOpen := ex.moreMenuMsgID == msg.ID
	confirmDelOpen := ex.confirmDeleteMsgID == msg.ID
	pg.extraMu.Unlock()
	pinnedOpen := selected || quickReactOpen || moreOpen || confirmDelOpen

	zh := isChannelZh(s)
	shareTip, toChatLabel := "分享卡片", "转到项目对话"
	if !zh {
		shareTip, toChatLabel = "Share card", "Continue in Projects"
	}
	pinLabel := locales.ChannelsPinMessage()
	if msg.Pinned {
		pinLabel = locales.ChannelsUnpin()
	}

	toolbarAttrs := []style.Attr{
		style.Position(style.Absolute),
		style.Top(-messageToolbarOverhang),
		style.Right(8),
		style.ZIndex(20),
		style.Align(style.End),
		style.Gap(4),
	}
	if !pinnedOpen {
		toolbarAttrs = append(toolbarAttrs,
			style.Opacity(0),
			style.GroupHover(style.Opacity(1)),
		)
	}

	myui.Column().Label("channel-msg-actions-" + string(msg.ID)).Style(toolbarAttrs...).Children(func() {
		myui.Row().Label("message-tools-"+string(msg.ID)).Style(
			style.Align(style.Center), style.Gap(2), style.Padding(2), style.Radius(8),
			style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
		).Children(func() {
			if quickReactOpen {
				myui.Row().Style(style.Align(style.Center), style.Gap(2), style.PaddingRight(4), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line)).Children(func() {
					for i, em := range QuickReactions[:6] {
						glyph := em
						myui.ButtonBase().Label(fmt.Sprintf("quick-react-%s-%d", msg.ID, i)).Tooltip(glyph).Style(
							style.Width(26), style.Height(26), style.Align(style.Center), style.Justify(style.Center),
							style.Radius(5), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer),
						).OnClick(func() {
							on := ChannelReactionNextOn(msg.Reactions, glyph, "user")
							_ = pg.ToggleMessageReaction(s, msg.ID, glyph, on)
							pg.extraMu.Lock()
							ex.quickReactMsgID = ""
							pg.extraMu.Unlock()
							bumpChannelUI(s, ex)
						}).Children(func() {
							myui.Text(glyph).Style(style.FontSize(13.5))
						})
					}
					floatingToolbarIconBtn("quick-react-more-"+string(msg.ID), locales.ChannelsMoreEmojis(), "add", 13, p.Muted, p.Hover, func() {
						pg.extraMu.Lock()
						ex.quickReactMsgID = ""
						pg.extraMu.Unlock()
						pg.OpenEmojiPicker(s, msg.ID)
					})
				})
			}

			reactCol := p.Ink
			if quickReactOpen {
				reactCol = p.Accent
			}
			floatingToolbarIconBtn("msg-react-"+string(msg.ID), locales.ChannelsReact(), "react", 15, reactCol, p.Hover, func() {
				pg.extraMu.Lock()
				if ex.quickReactMsgID == msg.ID {
					ex.quickReactMsgID = ""
				} else {
					ex.quickReactMsgID = msg.ID
					ex.moreMenuMsgID = ""
				}
				pg.extraMu.Unlock()
				bumpChannelUI(s, ex)
			})
			floatingToolbarIconBtn("msg-thread-"+string(msg.ID), locales.ChannelsReplyInThread(), "thread", 15, p.Ink, p.Hover, func() {

				root := protocol.ChatMessage{Id: msg.ID, Channel: msg.ChannelID, Name: msg.Author, Text: msg.Text, At: msg.At}
				pg.OpenChannelPanel(s, ChannelPanelThread, &root)
			})
			floatingToolbarIconBtn("msg-share-"+string(msg.ID), shareTip, "share", 14, p.Ink, p.Hover, func() {
				pg.openChannelMessageShareCard(s, msg)
			})
			moreCol := p.Ink
			if moreOpen {
				moreCol = p.Accent
			}
			floatingToolbarIconBtn("msg-more-"+string(msg.ID), locales.CommonMoreActions(), "more", 15, moreCol, p.Hover, func() {
				pg.extraMu.Lock()
				if ex.moreMenuMsgID == msg.ID {
					ex.moreMenuMsgID = ""
				} else {
					ex.moreMenuMsgID = msg.ID
					ex.quickReactMsgID = ""
				}
				pg.extraMu.Unlock()
				bumpChannelUI(s, ex)
			})
		})

		if moreOpen {
			type moreItem struct {
				label, icon, text string
				danger            bool
				fn                func()
			}
			items := []moreItem{
				{"msg-reply-" + string(msg.ID), "reply", locales.ChannelsQuoteReply(), false, func() {
					pg.SetChannelReplyingMessage(s, &protocol.ChatMessage{Id: msg.ID, Number: msg.Number, Channel: msg.ChannelID, Name: msg.Author, Text: msg.Text, At: msg.At})
				}},
				{"msg-pin-" + string(msg.ID), "pin", pinLabel, false, func() { _ = pg.SetMessagePinned(s, msg.ID, !msg.Pinned) }},
				{"msg-edit-" + string(msg.ID), "edit", locales.ChannelsEditMessage(), false, func() {
					pg.extraMu.Lock()
					ex.editingMsgID = msg.ID
					ex.editMsgDraft.Set(msg.Text)
					ex.moreMenuMsgID = ""
					ex.quickReactMsgID = ""
					pg.extraMu.Unlock()
					bumpChannelUI(s, ex)
				}},
				{"msg-to-issue-" + string(msg.ID), "issues", locales.ChannelsPromoteToIssue(), false, func() { pg.openPromoteChannelMessageIssue(s, msg) }},
				{"msg-to-chat-" + string(msg.ID), "chat", toChatLabel, false, func() { pg.continueChannelMessageInProjects(s, msg) }},
				{"msg-speak-" + string(msg.ID), "record", locales.ChannelsReadAloud(), false, func() { _ = pg.SpeakChannelMessage(s, string(msg.ID), msg.Text) }},
				{"msg-memory-" + string(msg.ID), "memory", locales.ChannelsSaveToMemory(), false, func() { _ = pg.SaveMessageMemory(s, msg.Author, msg.Text, msg.Repo) }},
				{"msg-copy-" + string(msg.ID), "copy", locales.ChannelsCopyText(), false, func() { platform.ClipboardWrite(msg.Text) }},
				{"msg-unread-" + string(msg.ID), "show", locales.ChannelsMarkUnreadHere(), false, func() {
					_ = pg.MarkChannelUnread(s, msg.ChannelID, max(msg.Number, 1))
				}},
				{"msg-delete-" + string(msg.ID), "delete", locales.ChannelsDeleteMessage(), true, func() { pg.softDeleteChannelMessage(s, msg) }},
			}
			myui.Column().Label("msg-more-menu-"+string(msg.ID)).Style(
				style.Width(188), style.Padding(4), style.Gap(1), style.Radius(8),
				style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line),
				style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float}),
			).Children(func() {
				for _, it := range items {
					cur := it
					if cur.danger {
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.MarginY(3), style.Background(p.Line))
					}
					fg, ic, hoverBg := p.Ink, p.Muted, p.Hover
					if cur.danger {
						fg, ic, hoverBg = p.Berry, p.Berry, p.BadSoft
					}
					myui.ButtonBase().Label(cur.label).Style(
						style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(28),
						style.PaddingX(8), style.Gap(8), style.Align(style.Center), style.Radius(5),
						style.Hover(style.Background(hoverBg)), style.Cursor(style.CursorPointer),
					).OnClick(func() {
						pg.extraMu.Lock()
						ex.moreMenuMsgID = ""
						pg.extraMu.Unlock()
						cur.fn()
						bumpChannelUI(s, ex)
					}).Children(func() {
						design.Icon(cur.icon, 13.5, ic)
						design.Text(cur.text, design.RoleMuted, p, style.TextColor(fg), style.SingleLine(true))
					})
				}
			})
		}
	})
}
