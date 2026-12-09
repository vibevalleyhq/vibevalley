package channels

import (
	"fmt"
	"maps"
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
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

func (pg *Page) renderChannelTimelinePane(s *shell.Shell, p components.Palette) {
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
						// Persistent ScrollView centered to max-w-3xl (768px) with bottom anchoring and auto-follow.
						myui.Box().Style(style.Position(style.Relative), style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
							sv := components.ScrollContainer(p, func() {
								myui.Dynamic(func() {
									trackChannelTimeline(s, ex.timelineRev)
									tl := pg.snapshotChannelTimeline(s)
									activeCh := tl.ActiveCh
									activeID := tl.ActiveID
									repoName := tl.RepoName
									chanMsgs := tl.ChanMsgs
									localMsgs := tl.LocalMsgs
									hasMsgs := len(chanMsgs) > 0 || (activeCh != nil && activeCh.Last != nil) || len(localMsgs) > 0

									lastTextLen := 0
									if len(localMsgs) > 0 {
										lastTextLen = len(localMsgs[len(localMsgs)-1].Body)
									} else if len(chanMsgs) > 0 {
										lastTextLen = len(chanMsgs[len(chanMsgs)-1].Text)
									}
									sig := fmt.Sprintf("%s|%d|%d|%d", activeID, len(chanMsgs), len(localMsgs), lastTextLen)
									pg.extraMu.Lock()
									chChanged := activeID != ex.lastScrollChannel
									sigChanged := sig != ex.lastScrollSig
									anchorActive := getChannelUXLocked(ex).scrollAnchorActive
									if chChanged {
										ex.lastScrollChannel = activeID
										clearChannelScrollAnchorLocked(ex)
										anchorActive = false
									}
									if sigChanged {
										ex.lastScrollSig = sig
									}
									panelOpenSig := getChannelUXLocked(ex).rightPanelOpenSig
									pg.extraMu.Unlock()

									if hasMsgs && (chChanged || sigChanged) && !anchorActive {
										// Read scroll position untracked so scrolling never rebuilds the message list.
										userAway := myui.Untrack(func() bool {
											if !chChanged && ex.scrollState.Scrolling() {
												return true
											}
											maxY := ex.scrollState.MaxY()
											curY := ex.scrollState.Y()
											return !chChanged && maxY > 16 && (maxY-curY) > 16
										})
										if !userAway {
											ex.scrollState.ScrollTo(0, math.MaxFloat32)
										}
									}

									myui.Column().
										Style(
											style.Width(style.Percent(100)),
											style.Align(style.Center),
											style.PaddingTop(24),
											style.PaddingBottom(20),
											style.PaddingX(func() float32 {
												if panelOpenSig != nil && panelOpenSig.Get() {
													return 4
												}
												return 16
											}),
										).
										Children(func() {
											myui.Column().
												Label("channel-messages").
												Style(style.Width(style.Percent(100)), style.MaxWidth(768), style.Gap(20)).
												Children(func() {
													startIdx := pg.renderChannelLoadEarlierControl(s, p, ex, activeID, chanMsgs)
													for i := startIdx; i < len(chanMsgs); i++ {
														msg := chanMsgs[i]
														pg.renderChannelMessageRow(s, p, MessageView{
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
														})
													}
													if len(chanMsgs) == 0 && activeCh != nil && activeCh.Last != nil {
														last := activeCh.Last
														pg.renderChannelMessageRow(s, p, MessageView{
															Author: last.Name,
															Role:   messageRoleHint(protocol.ChatMessage{Name: last.Name}),
															Text:   last.Text,
															At:     last.At,
														})
													}
													for _, lm := range localMsgs {
														var nc *protocol.NoteCard
														if lm.NoteCardID != "" {
															nc = &protocol.NoteCard{
																ID:       lm.NoteCardID,
																Title:    lm.NoteCardID,
																NoteType: protocol.NoteTypeDoc,
																Version:  1,
															}
														}
														pg.renderChannelMessageRow(s, p, MessageView{
															Author:     lm.Author,
															Role:       "owner",
															Text:       lm.Body,
															Note:       nc,
															Optimistic: lm.Optimistic,
														})
													}
													if !hasMsgs {
														if activeCh != nil && (!tl.MessagesFetched || tl.MessagesLoading) {
															renderChannelTimelineSkeleton(p)
														} else {
															components.EmptyCard(
																locales.ChannelsNoMessagesYet2(),
																locales.ChannelsSaySomethingOrMention(),
																"", "", nil, p,
															)
														}
													}
												})
										})
								})
							})
							sv.TrackScroll(ex.scrollState).Style(
								style.Width(style.Percent(100)),
								style.Height(style.Percent(100)),
								style.Grow(1),
								style.MinHeight(0),
							)
							pg.attachChannelScrollAnchorEffect(ex)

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
												pg.extraMu.Unlock()
												ex.scrollState.ScrollTo(0, math.MaxFloat32)
											}).
											Children(func() {
												myui.Text(lbl).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(11.5),
													style.FontWeight(500),
													style.TextColor(p.Ink),
													style.SingleLine(true),
												)
												components.Icon("moveDown", 11, p.Muted)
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

func (pg *Page) renderChannelHeaderBar(s *shell.Shell, p components.Palette, ex *channelComposerExtra, tl TimelineSnapshot) {
	activeCh := tl.ActiveCh
	activeID := tl.ActiveID
	chTab := tl.ChTab
	displayName := tl.DisplayName
	aboutLine := tl.AboutLine
	chanMsgs := tl.ChanMsgs

	components.Toolbar(p, func() {
		if activeCh != nil && activeCh.Type == protocol.ChannelTypeDirect {
			components.AgentAvatar(displayName, "orchestrator", 22, p)
		} else {
			myui.Box().Style(
				style.Width(22),
				style.Height(22),
				style.NoShrink(true),
				style.Radius(components.DefaultRadii.MD),
				style.Background(p.Wheat.Alpha(0.16)),
				style.Align(style.Center),
				style.Justify(style.Center),
			).Children(func() {
				myui.Text("#").Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.WarnInk),
					style.SingleLine(true),
				)
			})
		}
		myui.Text(displayName).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(13),
			style.FontWeight(600),
			style.TextColor(p.Ink),
			style.SingleLine(true),
		)
		if aboutLine != "" {
			components.EllipsisText(aboutLine,
				style.Grow(1),
				style.MinWidth(0),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(400),
				style.TextColor(p.Muted),
			)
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
				style.Radius(components.DefaultRadii.MD),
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
				components.Icon(tb.icon, 12.5, fg)
				myui.Text(tb.label).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(fg),
					style.SingleLine(true),
				)
			})
		}

		components.IconButton("record", locales.ChannelsVoiceMode(), s.Voice.Snapshot().Active, p).OnClick(func() {
			if s.Voice.Snapshot().Active {
				s.Voice.StopCall()
			} else {
				s.Voice.StartCall("voice-" + activeID)
			}
			s.Bump()
		})
		components.IconButton("search", locales.ChannelsSearchChannel(), false, p).Label("channel-search-toggle").OnClick(func() {
			pg.OpenChannelPanel(s, ChannelPanelSearch, nil)
		})
		components.IconButton("more", locales.ChannelsChannelOptions(), false, p).Label("channel-options-toggle").OnClick(func() {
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
			components.ActionButton(locales.ChannelsSearch(), components.ButtonSecondary, p).Label("channel-search-submit").OnClick(func() {
				_ = pg.SearchChannelMessages(s, activeID, ex.searchQuery.Get())
			})
			if len(searchHits) > 0 {
				myui.Textf("%d %s", len(searchHits), locales.ChannelsHits()).Style(
					style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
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
				components.ActionButton(locales.CommonSave(), components.ButtonPrimary, p).Label("channel-update-save").OnClick(func() {
					_ = pg.UpdateChannel(s, activeID, ex.editChName.Get(), ex.editChDesc.Get())
				})
			})
			myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
				components.ActionButton(locales.ChannelsMarkRead(), components.ButtonSecondary, p).Label("channel-mark-read").OnClick(func() {
					var lastNum int64
					if len(chanMsgs) > 0 {
						lastNum = chanMsgs[len(chanMsgs)-1].Number
					}
					_ = pg.MarkChannelRead(s, activeID, lastNum)
				})
				components.ActionButton(locales.ChannelsMarkUnread(), components.ButtonSecondary, p).Label("channel-mark-unread").OnClick(func() {
					var firstNum int64 = 1
					if len(chanMsgs) > 0 {
						firstNum = chanMsgs[0].Number
					}
					_ = pg.MarkChannelUnread(s, activeID, firstNum)
				})
				components.ActionButton(locales.ChannelsMentionsOnly(), components.ButtonSecondary, p).Label("channel-notify-mentions").OnClick(func() {
					_ = pg.SetChannelNotify(s, activeID, protocol.NotifyMentions)
				})
				components.ActionButton(locales.ChannelsPins(), components.ButtonSecondary, p).Label("channel-pins-load").OnClick(func() {
					pg.extraMu.Lock()
					ex.pinsOpen = !ex.pinsOpen
					pg.extraMu.Unlock()
					_ = pg.LoadChannelPins(s, activeID)
				})
				components.ActionButton(locales.ChannelsDirectDm(), components.ButtonSecondary, p).Label("channel-direct-create").OnClick(func() {
					_ = pg.OpenDirectChannel(s, "orchestrator")
				})
				components.ActionButton(locales.ChannelsStopSession(), components.ButtonSecondary, p).Label("channel-session-stop").OnClick(func() {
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
				components.ActionButton(archLbl, components.ButtonGhost, p).Label("channel-archive-toggle").OnClick(func() {
					_ = pg.SetChannelArchived(s, activeID, !archived)
				})
				components.ActionButton(locales.ChannelsPreviewDelete(), components.ButtonGhost, p).Label("channel-delete-preview").OnClick(func() {
					_ = pg.PreviewDeleteChannel(s, activeID)
				})
				if previewDelInfo != "" {
					components.ActionButton(locales.ChannelsConfirmDelete(), components.ButtonDanger, p).Label("channel-delete-confirm").OnClick(func() {
						_ = pg.DeleteChannel(s, activeID)
					})
				}
			})
			if pinsOpen {
				myui.Textf("%s: %d", locales.ChannelsPinnedMessages2(), len(pinnedList)).Style(
					style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
			}
			if previewDelInfo != "" {
				myui.Text(previewDelInfo).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Berry))
			}
			if statusNotice != "" {
				myui.Text(statusNotice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Accent))
			}
		})
	}
}
