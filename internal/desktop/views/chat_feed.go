package views

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/rich"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/workspace"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// ChatFeedOptions configures the 1:1 ChatFeed & ActivityWidgets renderer.
type ChatFeedOptions struct {
	SessionID         string
	Repo              *projectRepoEntry
	ActiveRuntime     string
	Events            []protocol.SessionEvent
	EventsLoaded      bool
	ResolvedRequests  map[string]bool
	ExpandedKeys      map[string]bool
	CopiedKeys        map[string]bool
	DeniedToolSeqs    map[int64]bool
	TurnDurations     map[int64]int64
	StepDurations     map[int64]int64
	ActiveChildConvID string
	ChildSteps        []protocol.SessionChildStep
	FollowTail        bool
	Working           bool
	HasTaskHud        bool
	VerboseProcess    bool
	HasMore           bool
}

// ChatFeed renders the turn-grouped Agent conversation feed matching apps/mac/ui/workspace/chat/ChatFeed.tsx
// and ActivityWidgets.tsx: calm borderless assistant Markdown, left-ruled ThinkingBlock, folded ActivityGroup,
// concise Chinese-verb ToolCallCard, Batch Permission Bar, PlanCard, and PromptCards.
//
// Keeps a single persistent ScrollView bound to st.ChatScroll so new and streaming messages
// smoothly follow the bottom (never snapping back to top), short conversations anchor above the
// composer, and scrolling up reveals a floating "Jump to latest" pill.
func ChatFeed(p components.Palette, s *shell.Shell, st *projectsViewState) {
	if st.ChatScroll == nil {
		st.ChatScroll = myui.NewScrollState()
	}
	const awayThresholdPx float32 = 48
	myui.Watch(st.ChatScroll.MaxY, func(newMaxY, _ float32) {
		if targetY, ok := consumePrependScrollAnchor(st, newMaxY); ok {
			st.ChatScroll.ScrollTo(0, targetY)
		}
	})

	myui.Box().
		Label("chat-feed").
		Style(
			style.Position(style.Relative),
			style.Grow(1),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Overflow(style.Clip),
		).
		Children(func() {
			sv := components.ScrollContainer(p, func() {
				myui.Dynamic(func() {
					if s != nil {
						trackSeqSig(s.SessionsSeq)
					}
					if st.rev != nil {
						_ = st.rev.Get()
					}
					opts := st.snapshotChatFeedOptions(s)

					entries := st.cachedChatFeedEntries(opts)
					optMsgs := optimisticMessagesSnapshot(st, opts.SessionID)
					hasVisibleContent := len(entries) > 0 || len(optMsgs) > 0 || opts.Working

					// Compute a compact tail signature so we only force-scroll to bottom when
					// the session switches or new/streaming message content actually arrives.
					tailSig := chatFeedTailSignature(opts.SessionID, opts.Events, len(optMsgs), opts.Working)
					st.mu.Lock()
					prevSess := st.lastFeedScrollSession
					sessionChanged := opts.SessionID != prevSess
					contentChanged := tailSig != st.lastFeedScrollSig
					if sessionChanged {
						st.lastFeedScrollSession = opts.SessionID
					}
					if contentChanged {
						st.lastFeedScrollSig = tailSig
					}
					followTail := st.ChatFollowTail
					st.mu.Unlock()

					if sessionChanged {
						restored, targetY, nextFollow := applySessionScrollTransition(st, prevSess, opts.SessionID)
						st.mu.Lock()
						st.ChatFollowTail = nextFollow
						st.mu.Unlock()
						if hasVisibleContent {
							if restored {
								st.ChatScroll.ScrollTo(0, targetY)
							} else {
								st.ChatScroll.ScrollTo(0, math.MaxFloat32)
							}
						}
					} else if hasVisibleContent && contentChanged && followTail {
						// Read scroll position untracked so scrolling never rebuilds the message list.
						userAwayOrScrolling := myui.Untrack(func() bool {
							if st.ChatScroll.Scrolling() {
								return true
							}
							maxY := st.ChatScroll.MaxY()
							curY := st.ChatScroll.Y()
							return maxY > 16 && (maxY-curY) > 16
						})
						if userAwayOrScrolling {
							st.mu.Lock()
							st.ChatFollowTail = false
							st.mu.Unlock()
						} else {
							st.ChatScroll.ScrollTo(0, math.MaxFloat32)
						}
					}

					padRight := float32(20)
					if opts.HasTaskHud {
						// Keep a clear right gutter so the floating Task Radar pill never overlaps
						// right-aligned user message bubbles or action buttons.
						padRight = 72
					}
					feedCol := myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.Align(style.Center),
						).
						Children(func() {
							myui.Column().
								Style(
									style.Padding(16, padRight, 20, 20),
									style.Gap(12),
									style.Width(style.Percent(100)),
									style.MaxWidth(840),
								).
								Children(func() {
									if !hasVisibleContent {
										if opts.SessionID != "" && !opts.EventsLoaded {
											renderChatLoadingSkeleton(p, s)
											return
										}
										renderChatFeedEmptyState(p, s, st, opts.Repo, opts.ActiveRuntime)
										return
									}

									if opts.HasMore {
										myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center)).Children(func() {
											components.ActionButtonWithIcon("moveUp", locales.ChatLoadEarlierMessages(), components.ButtonSecondary, p).
												Label("chat-load-earlier").
												Style(style.Height(26), style.PaddingX(10)).
												OnClick(func() {
													armPrependScrollAnchor(st, opts.SessionID)
													st.loadEarlierSessionEventsRPC(s, opts.SessionID)
												})
										})
									}

									var lastTurnDuration int64
									var lastUserEv *protocol.SessionEvent
									for idx, entry := range entries {
										isTrailing := idx == len(entries)-1
										if entry.Group != nil {
											renderActivityGroup(p, s, st, opts, *entry.Group, isTrailing)
											continue
										}
										ev := *entry.Step
										if ev.Type == protocol.SessionEventTypeUserMessage {
											cp := ev
											lastUserEv = &cp
										}
										if d, ok := opts.TurnDurations[ev.Seq]; ok && d > 0 {
											lastTurnDuration = d
										}
										renderChatFeedStep(p, s, st, opts, ev, lastUserEv, lastTurnDuration, isTrailing)
										if isTrailing && !opts.Working && ev.Type == protocol.SessionEventTypeAssistantMessage {
											renderNextStepSuggestions(p, s, st, opts, entries, ev)
										}
									}
									renderOptimisticUserBubbles(p, s, st, opts)

									if opts.ActiveChildConvID != "" && len(opts.ChildSteps) > 0 {
										renderSubagentTranscriptCard(p, s, st, opts.ActiveChildConvID, opts.ChildSteps)
									}

									// Live working/streaming indicator with active tool/thinking summary & elapsed time
									if opts.Working && len(opts.Events) > 0 {
										zh := s != nil && s.Locale == protocol.LocaleZh
										workSummary := SummarizeActiveWork(opts.Events, zh, time.Now().UnixMilli())
										if workSummary == "" {
											workSummary = locales.ChatThinkingStreamingResponse()
										}
										myui.Row().
											Label("chat-working-indicator").
											Style(style.Align(style.Center), style.Gap(6), style.Padding(4, 6, 4, 6)).
											Children(func() {
												components.Icon("partly", 12, p.Water)
												myui.Text(workSummary).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(12),
													style.FontWeight(500),
													style.TextColor(p.Muted),
												)
											})
									}
								})
						})
					recordFeedContentElement(st, feedCol)
				})
			})
			sv.TrackScroll(st.ChatScroll).Style(
				style.Width(style.Percent(100)),
				style.Height(style.Percent(100)),
				style.Grow(1),
				style.MinHeight(0),
			)

			// Right-edge minimalist TurnNavigator (DeepSeek Harness style) for multi-turn conversations.
			myui.Dynamic(func() {
				if st.rev != nil {
					_ = st.rev.Get()
				}
				opts := st.snapshotChatFeedOptions(s)
				entries := st.cachedChatFeedEntries(opts)
				turns := ExtractChatTurns(entries)
				if len(turns) < 2 {
					return
				}
				totalEntries := max(1, len(entries))
				topOffset := float32(16)
				if opts.HasTaskHud {
					topOffset = 58
				}
				myui.Column().
					Label("chat-turn-navigator").
					Style(
						style.Position(style.Absolute),
						style.Right(10),
						style.Top(topOffset),
						style.ZIndex(12),
						style.Gap(4),
						style.Padding(5, 4, 5, 4),
						style.Radius(8),
						style.Background(p.Elevated.Alpha(0.88)),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						shown := turns
						if len(shown) > 12 {
							shown = shown[len(shown)-12:]
						}
						for _, turn := range shown {
							t := turn
							ratio := float32(t.EntryIndex) / float32(totalEntries)
							myui.ButtonBase().
								Label(fmt.Sprintf("chat-turn-nav-%d", t.Index)).
								Tooltip(fmt.Sprintf("#%d · %s", t.Index, t.Preview)).
								Style(
									style.Width(20),
									style.Height(14),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.Radius(4),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									targetY := resolveTurnTargetY(st, opts.SessionID, t.Seq, ratio)
									st.mu.Lock()
									st.ChatFollowTail = false
									st.mu.Unlock()
									st.ChatScroll.ScrollTo(0, targetY)
									st.bump(s)
								}).
								Children(func() {
									myui.Box().Style(
										style.Width(10),
										style.Height(2.5),
										style.Radius(1.5),
										style.Background(p.Muted),
									)
								})
						}
					})
			})

			// Floating bottom-right "Jump to latest" pill shown whenever user scrolls up past 48px.
			// Uses myui.Show so the pill only mounts/unmounts on boolean transitions (zero rebuilds per scroll pixel).
			myui.Show(func() bool {
				maxY := st.ChatScroll.MaxY()
				curY := st.ChatScroll.Y()
				return maxY > awayThresholdPx && (maxY-curY) > awayThresholdPx
			}, func() {
				zh := s != nil && s.Locale == protocol.LocaleZh
				lbl := "Jump to latest"
				if zh {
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
							Label("chat-jump-latest").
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
								st.jumpChatFeedToLatest()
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
			myui.Dynamic(func() {
				if st.rev != nil {
					_ = st.rev.Get()
				}
				renderChatSelectionToolbar(p, s, st)
			})
		})
}

func chatFeedTailSignature(sessionID string, events []protocol.SessionEvent, pendingCount int, working bool) string {
	n := len(events)
	var lastSeq int64
	var lastLen int
	if n > 0 {
		last := events[n-1]
		lastSeq = last.Seq
		lastLen = len(last.Text)
	}
	return fmt.Sprintf("%s|%d|%d|%d|%d|%t", sessionID, n, lastSeq, lastLen, pendingCount, working)
}

func (st *projectsViewState) cachedChatFeedEntries(opts ChatFeedOptions) []ChatFeedEntry {
	sig := opts.SessionID + "|" + sessionEventsSignature(opts.Events)
	st.mu.Lock()
	if st.cachedFeedSig == sig && st.cachedFeedEntries != nil {
		out := st.cachedFeedEntries
		st.mu.Unlock()
		return out
	}
	st.mu.Unlock()

	entries := BuildChatFeedEntries(opts.Events)
	st.mu.Lock()
	st.cachedFeedSig = sig
	st.cachedFeedEntries = entries
	st.mu.Unlock()
	return entries
}

func renderChatFeedEmptyState(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry, activeRuntime string) {
	rtLabel := activeRuntime
	if rtLabel == "" {
		rtLabel = "Claude"
	}

	myui.Column().
		Label("chat-empty").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(48, 24, 48, 24),
			style.Gap(12),
			style.Align(style.Center),
			style.Justify(style.Center),
		).
		Children(func() {
			components.Icon("chat", 24, p.Faint)

			myui.Column().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
				myui.Text(locales.ChatStartANewConversation()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(14),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				myui.Text(locales.ChatAskTheWorkspaceAssistant()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			})

			// Context chips: repo, branch, runtime status
			myui.Row().
				Label("chat-empty-context").
				Style(style.Wrap(true), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).
				Children(func() {
					if repo != nil && repo.Name != "" {
						renderEmptyContextChip(p, "folder", repo.Name, true)
					}
					if repo != nil && repo.Branch != "" {
						renderEmptyContextChip(p, "branch", repo.Branch, true)
					}
					myui.Row().
						Style(
							style.Padding(3, 8, 3, 8),
							style.Gap(6),
							style.Align(style.Center),
							style.Radius(6),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							components.StatusDot(6, p.Leaf)
							myui.Textf("%s · %s", rtLabel, locales.CommonReady()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.TextColor(p.Muted),
								style.SingleLine(true),
							)
						})
				})

			// 3 context-aware starter intent cards (#108)
			renderContextStarterCards(p, s, st, repo)
			if st.workbench != nil {
				st.workbench.RenderNoProviderOnboardingBanner(s, p)
			}
		})
}

func renderEmptyContextChip(p components.Palette, icon, text string, mono bool) {
	fam := components.DefaultTypography.Sans
	if mono {
		fam = components.DefaultTypography.Mono
	}
	myui.Row().
		Style(
			style.Padding(3, 8, 3, 8),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.Icon(icon, 11, p.Muted)
			myui.Text(text).Style(
				style.Font(fam),
				style.FontSize(11),
				style.TextColor(p.Muted),
				style.SingleLine(true),
			)
		})
}

func renderActivityGroup(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	opts ChatFeedOptions,
	group ChatActivityGroup,
	trailing bool,
) {
	// Default expanded when user explicitly toggled OR when a step inside failed; compact folded header otherwise.
	hasFailed := false
	for _, ev := range group.Steps {
		if ev.Ok != nil && !*ev.Ok {
			hasFailed = true
			break
		}
	}
	open, hasManual := opts.ExpandedKeys[group.Key]
	if !hasManual {
		open = hasFailed || opts.VerboseProcess || (trailing && opts.Working)
	}
	chev := "expand"
	if open {
		chev = "choose"
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	summary := BuildActivityGroupSemanticSummary(group, zh)

	myui.Column().
		Label("chat-activity-group-"+group.Key).
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(4)).
		Children(func() {
			myui.ButtonBase().
				Label("chat-activity-toggle-"+group.Key).
				Style(
					style.Direction(style.Horizontal),
					style.Align(style.Center),
					style.Justify(style.Start),
					style.Gap(6),
					style.Padding(4, 8, 4, 4),
					style.Radius(6),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					st.toggleChatExpandedKey(s, group.Key)
				}).
				Children(func() {
					components.Icon(chev, 10, p.Faint)
					myui.Text(summary).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
					if dur := FormatChatDurationLocale(group.DurationMs, zh); dur != "" {
						myui.Text(dur).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Faint),
							style.SingleLine(true),
						)
					}
				})

			if open {
				myui.Column().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(2, 0, 2, 12),
						style.Gap(5),
						style.BorderWidth(0, 0, 0, 2),
						style.BorderColor(p.Line),
					).
					Children(func() {
						for idx, step := range group.Steps {
							ev := step
							stepDur := opts.StepDurations[ev.Seq]
							if stepDur == 0 && idx+1 < len(group.Steps) && group.Steps[idx+1].Time >= ev.Time {
								stepDur = group.Steps[idx+1].Time - ev.Time
							}
							if ev.Type == protocol.SessionEventTypeAssistantThinking {
								renderThinkingBlock(p, s, st, opts, ev, stepDur, true, trailing && idx == len(group.Steps)-1)
							} else {
								ActivityWidgets(p, s, st, opts, ev, stepDur, true)
							}
						}
					})
			}
		})
}

func renderChatFeedStep(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	lastUserEv *protocol.SessionEvent,
	turnDurationMs int64,
	trailing bool,
) {
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage:
		renderChatUserBubble(p, s, st, opts, ev)

	case protocol.SessionEventTypeAssistantMessage:
		renderChatAssistantMessage(p, s, st, opts, ev, lastUserEv, turnDurationMs, trailing && opts.Working)

	case protocol.SessionEventTypeAssistantThinking:
		renderThinkingBlock(p, s, st, opts, ev, opts.StepDurations[ev.Seq], false, trailing)

	case protocol.SessionEventTypeToolCall:
		ActivityWidgets(p, s, st, opts, ev, opts.StepDurations[ev.Seq], false)

	case protocol.SessionEventTypeContextCompacted:
		renderCompactedMarker(p, s, ev.Text)

	case protocol.SessionEventTypeMemoryRecalled:
		renderMemoryRecalledRow(p, s, ev.Text)

	case protocol.SessionEventTypeRunError:
		renderChatErrorBanner(p, s, st, opts.Repo, opts.SessionID, ev, lastUserEv)

	case protocol.SessionEventTypeHookNotice:
		renderMemoryRecalledRow(p, s, firstNonEmpty(ev.Text, locales.ChatHookNotice()))

	case protocol.SessionEventTypeLlmRetry:
		renderMemoryRecalledRow(p, s, firstNonEmpty(ev.Text, locales.ChatLlmRetry()))

	case protocol.SessionEventTypePermissionResolved:
		renderPermissionResolvedRow(p, s, ev)

	case protocol.SessionEventTypeInteractionResolved:
		renderInteractionResolvedRow(p, s, ev)

	case protocol.SessionEventTypeRunEnd:
		if ev.IsFailure() {
			renderChatErrorBanner(p, s, st, opts.Repo, opts.SessionID, ev, lastUserEv)
		}
	}
}

func renderChatUserBubble(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatFeedOptions, ev protocol.SessionEvent) {
	repo := opts.Repo
	parts := ExtractDraftParts(ev.Text)
	ts := formatChatEventClock(ev.Time)
	zh := s != nil && s.Locale == protocol.LocaleZh
	foldKey := fmt.Sprintf("user-fold:%d", ev.Seq)
	lines := strings.Split(ev.Text, "\n")
	isLong := len(lines) > 8 || len([]rune(ev.Text)) > 560
	expanded := opts.ExpandedKeys[foldKey]
	shownText := ev.Text
	if isLong && !expanded {
		if len(lines) > 6 {
			shownText = strings.Join(lines[:6], "\n") + " …"
		} else {
			shownText = projectsTruncateRunes(ev.Text, 420)
		}
	}
	shownText, _, _ = PrepareSafeDisplayText(shownText, 0, true)
	copyKey := fmt.Sprintf("msg-copy:%d", ev.Seq)
	copied := opts.CopiedKeys[copyKey]

	userRow := myui.Column().
		Label(fmt.Sprintf("chat-user-msg-%d", ev.Seq)).
		Style(style.Width(style.Percent(100)), style.Align(style.End), style.Gap(4)).
		Children(func() {
			myui.Column().
				Style(
					style.MaxWidth(580),
					style.Padding(8, 12, 8, 12),
					style.Gap(5),
					style.Radius(12),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					if ev.Attachments != nil && len(*ev.Attachments) > 0 {
						myui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
							for aIdx, attID := range *ev.Attachments {
								id := attID
								if cached := st.cachedAttachmentImage(id); cached != nil && cached.Source != nil {
									imgSrc := cached.Source
									rawBytes := cached.Raw
									attCopyKey := fmt.Sprintf("att-copy:%d:%d", ev.Seq, aIdx)
									attIcon := "copy"
									if opts.CopiedKeys[attCopyKey] {
										attIcon = "check"
									}
									attBox := myui.Box().
										Label(fmt.Sprintf("chat-user-att-img-%d-%d", ev.Seq, aIdx)).
										Tooltip(cached.Name).
										Style(
											style.Position(style.Relative),
											style.MinWidth(72),
											style.MinHeight(56),
											style.MaxWidth(220),
											style.MaxHeight(160),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(8),
											style.Background(p.Page),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
											style.Overflow(style.Clip),
										).
										Children(func() {
											myui.Image(func() myui.ImageSource { return imgSrc }).
												Fit(myui.Contain).
												Style(style.MinWidth(72), style.MinHeight(56), style.MaxWidth(220), style.MaxHeight(160))
											myui.Box().
												Style(style.Position(style.Absolute), style.Top(4), style.Right(4), style.ZIndex(5)).
												Children(func() {
													components.CompactIconButton(attIcon, locales.ChatCopy(), components.CompactToneDefault, p).
														Label(fmt.Sprintf("chat-user-att-copy-%d-%d", ev.Seq, aIdx)).
														OnClick(func() {
															_ = platform.ClipboardWriteImage(rawBytes)
															st.flashCopied(s, attCopyKey)
														})
												})
										})
									attachImageWatermarkShareMenu(attBox, s, rawBytes, cached.Name, repoNameOf(opts.Repo), RuntimeDisplayName(nil, opts.ActiveRuntime))
								} else {
									myui.Row().
										Style(
											style.Height(24),
											style.Padding(0, 8, 0, 8),
											style.Gap(5),
											style.Align(style.Center),
											style.Radius(6),
											style.Background(p.Page),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
										).
										Children(func() {
											components.Icon("media", 12, p.Muted)
											myui.Text(projectsTruncateRunes(id, 18)).Style(
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(10.5),
												style.TextColor(p.Muted),
												style.SingleLine(true),
											)
										})
								}
							}
						})
					}
					if len(parts) > 0 {
						myui.Row().Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
							for _, part := range parts {
								renderInlinePartChip(p, part, nil)
							}
						})
					}
					if strings.TrimSpace(shownText) != "" {
						myui.Text(shownText).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(14),
							style.LineHeight(1.5),
							style.TextColor(p.Ink),
						).Selectable()
					}
					if isLong {
						foldLbl := fmt.Sprintf("Show more (%d lines)", len(lines))
						if zh {
							foldLbl = fmt.Sprintf("展开全文（共 %d 行）", len(lines))
						}
						if expanded {
							foldLbl = "Show less"
							if zh {
								foldLbl = "收起"
							}
						}
						myui.ButtonBase().
							Label(fmt.Sprintf("chat-user-fold-%d", ev.Seq)).
							Style(style.Padding(2, 4, 0, 0), style.Cursor(style.CursorPointer), style.Align(style.Start)).
							OnClick(func() {
								st.toggleChatExpandedKey(s, foldKey)
							}).
							Children(func() {
								myui.Text(foldLbl).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.FontWeight(500),
									style.TextColor(p.Accent),
								)
							})
					}
				})

			// Subtle MessageActionBar below user bubble: copy (with ✓ feedback), retry (preserving attachments), edit, timestamp
			myui.Row().
				Label(fmt.Sprintf("chat-msg-actions-%d", ev.Seq)).
				Style(style.Align(style.Center), style.Gap(3), style.PaddingX(4)).
				Children(func() {
					if ts != "" {
						myui.Text(ts).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
					}
					copyIcon := "copy"
					copyTone := components.CompactToneDefault
					if copied {
						copyIcon = "check"
						copyTone = components.CompactToneAccent
					}
					components.CompactIconButton(copyIcon, locales.ChatCopy(), copyTone, p).
						Label(fmt.Sprintf("chat-copy-%d", ev.Seq)).
						OnClick(func() {
							platform.ClipboardWrite(ev.Text)
							st.flashCopied(s, copyKey)
						})
					components.CompactIconButton("retry", locales.ChatRetry(), components.CompactToneDefault, p).
						Label(fmt.Sprintf("chat-retry-%d", ev.Seq)).
						OnClick(func() {
							var atts []string
							if ev.Attachments != nil {
								atts = append(atts, (*ev.Attachments)...)
							}
							st.sendSessionPromptToSessionRPC(s, repo, opts.SessionID, ev.Text, atts, false)
						})
					components.CompactIconButton("edit", locales.CommonEdit(), components.CompactToneDefault, p).
						Label(fmt.Sprintf("chat-edit-%d", ev.Seq)).
						OnClick(func() {
							st.mu.Lock()
							st.EditingSeq = ev.Seq
							st.EditingPreview = projectsTruncateRunes(strings.ReplaceAll(strings.TrimSpace(ev.Text), "\n", " "), 56)
							st.mu.Unlock()
							st.ChatDraft.Set(ev.Text)
							st.bump(s)
						})
				})
		})
	recordTurnElement(st, opts.SessionID, ev.Seq, userRow)
	attachChatSelectionCapture(userRow, s, st, opts, ev)
	attachChatMessageShare(userRow, s, st, opts, ev)
}

// renderChatAssistantMessage renders borderless Markdown directly on p.Page (NO bordered card box, NO "助手" header)
// matching apps/mac/ui/workspace/chat/ChatFeed.tsx:629-658.
func renderChatAssistantMessage(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	lastUserEv *protocol.SessionEvent,
	turnDurationMs int64,
	streaming bool,
) {
	repo := opts.Repo
	ts := formatChatEventClock(ev.Time)
	copyKey := fmt.Sprintf("msg-copy:%d", ev.Seq)
	copied := opts.CopiedKeys[copyKey]
	zh := s != nil && s.Locale == protocol.LocaleZh
	assistantFoldKey := fmt.Sprintf("assistant-fold:%d", ev.Seq)
	assistantExpanded := opts.ExpandedKeys[assistantFoldKey]
	renderSource := ev.Text
	assistantTotalLines, assistantFolded := 0, false
	if !streaming && !strings.Contains(ev.Text, "```") {
		renderSource, assistantTotalLines, assistantFolded = PrepareSafeDisplayText(ev.Text, 40, assistantExpanded)
	}
	msgEl := myui.Column().
		Label(fmt.Sprintf("chat-assistant-msg-%d", ev.Seq)).
		Style(style.Width(style.Percent(100)), style.Padding(2, 4, 2, 4), style.Gap(4)).
		Children(func() {
			baseDir := ""
			if repo != nil {
				baseDir = repo.Path
			}
			rich.VvMarkdown(p, rich.VvMarkdownProps{
				Source:       renderSource,
				Size:         rich.MarkdownSizeBase,
				BaseDir:      baseDir,
				Mentions:     true,
				Streaming:    streaming,
				AllowGenUI:   true,
				AllowWidget:  true,
				Selectable:   true,
				Width:        760,
				StreamEngine: rich.CachedStreamEngine(fmt.Sprintf("chat:%s:%d", opts.SessionID, ev.Seq), true, true),
				Highlight:    widgets.ShikiHighlight,
				OnCodeCopy: func(code string) {
					platform.ClipboardWrite(code)
				},
				OnImageCopy: func(raw []byte) { _ = platform.ClipboardWriteImage(raw) },
				OnImageShare: func(raw []byte, alt string) {
					openMarkdownImageShare(s, raw, alt, repoNameOf(repo), RuntimeDisplayName(nil, opts.ActiveRuntime))
				},
				OnLinkPress: func(linkEv rich.VvLinkPressEvent) {
					if parsed, ok := rich.ParseFileURL(linkEv.URL); ok && repo != nil {
						rel := parsed.Path
						if repo.Path != "" {
							if r, err := filepath.Rel(repo.Path, parsed.Path); err == nil && !strings.HasPrefix(r, "..") {
								rel = r
							}
						}
						if parsed.LineStart != nil && *parsed.LineStart > 0 {
							rel = fmt.Sprintf("%s:%d", rel, *parsed.LineStart)
						}
						st.openFileInPrimarySource(s, repo, rel)
						return
					}
					if strings.HasPrefix(linkEv.URL, "http://") || strings.HasPrefix(linkEv.URL, "https://") {
						if c := myui.Current(); c != nil {
							c.OpenURL(linkEv.URL)
						}
					}
				},
				OnIssuePress: func(_ rich.VvIssuePressEvent) {
					if s != nil {
						s.Navigate(string(shell.RouteBoard))
					}
				},
				OnNotePress: func(_ rich.VvNotePressEvent) {
					if s != nil {
						s.Navigate(string(shell.RouteNotes))
					}
				},
			})

			if !streaming && (assistantFolded || (assistantExpanded && assistantTotalLines > 40)) {
				foldLbl := chatPickLoc(zh, fmt.Sprintf("展开全文（共 %d 行）", assistantTotalLines), fmt.Sprintf("Show all (%d lines)", assistantTotalLines))
				if assistantExpanded {
					foldLbl = chatPickLoc(zh, "收起长文", "Show less")
				}
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-assistant-fold-%d", ev.Seq)).
					Style(style.Padding(2, 4, 0, 0), style.Cursor(style.CursorPointer), style.Align(style.Start)).
					OnClick(func() { st.toggleChatExpandedKey(s, assistantFoldKey) }).
					Children(func() {
						myui.Text(foldLbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Accent))
					})
			}
			if !streaming {
				renderAssistantCodeBlockActions(p, s, st, opts, ev)
				copyIcon := "copy"
				copyTone := components.CompactToneDefault
				if copied {
					copyIcon = "check"
					copyTone = components.CompactToneAccent
				}
				myui.Row().
					Label(fmt.Sprintf("chat-msg-actions-%d", ev.Seq)).
					Style(style.Align(style.Center), style.Gap(3), style.Padding(2, 0, 0, 0)).
					Children(func() {
						components.CompactIconButton(copyIcon, locales.ChatCopy(), copyTone, p).
							Label(fmt.Sprintf("chat-copy-%d", ev.Seq)).
							OnClick(func() {
								platform.ClipboardWrite(ev.Text)
								st.flashCopied(s, copyKey)
							})
						components.CompactIconButton("reply", locales.ChatForwardToGeneral(), components.CompactToneDefault, p).
							Label(fmt.Sprintf("chat-forward-%d", ev.Seq)).
							OnClick(func() { st.forwardAssistantMessageRPC(s, ev.Text) })
						components.CompactIconButton("upload", shareMenuLabel(s), components.CompactToneDefault, p).
							Label(fmt.Sprintf("chat-share-%d", ev.Seq)).
							OnClick(func() { openShareCardStudio(s, buildChatMessageShareConfig(opts, ev, "", nil, "")) })
						if lastUserEv != nil {
							retryEv := *lastUserEv
							components.CompactIconButton("retry", locales.ChatRetry(), components.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-retry-%d", ev.Seq)).
								OnClick(func() {
									var atts []string
									if retryEv.Attachments != nil {
										atts = append(atts, (*retryEv.Attachments)...)
									}
									st.sendSessionPromptToSessionRPC(s, repo, opts.SessionID, retryEv.Text, atts, false)
								})
						}
						if dur := FormatChatDurationLocale(turnDurationMs, zh); dur != "" {
							myui.Text(dur).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint))
						}
						if ts != "" {
							myui.Text(ts).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
						}
					})
			}
		})
	attachChatSelectionCapture(msgEl, s, st, opts, ev)
	attachChatMessageShare(msgEl, s, st, opts, ev)
}

// renderThinkingBlock renders a DeepSeek-style collapsible reasoning narrative:
// live-expanded while streaming ("正在深度思考..."), settled into a calm one-line toggle
// ("已深度思考（用时 12 秒）" / "已深度思考" when under 1s) with left vertical rule when expanded.
func renderThinkingBlock(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	durationMs int64,
	embedded bool,
	trailing bool,
) {
	body := strings.TrimSpace(ev.Text)
	zh := s != nil && s.Locale == protocol.LocaleZh
	streaming := trailing && opts.Working
	key := fmt.Sprintf("think:%d", ev.Seq)
	open, hasManual := opts.ExpandedKeys[key]
	if !hasManual {
		open = streaming || opts.VerboseProcess
	}
	chev := "expand"
	if open {
		chev = "choose"
	}

	var heading string
	switch {
	case streaming:
		if zh {
			heading = "正在深度思考..."
		} else {
			heading = "Thinking..."
		}
	default:
		dur := FormatThinkingDuration(durationMs, zh)
		if zh {
			if dur != "" {
				heading = fmt.Sprintf("已深度思考（%s）", dur)
			} else {
				heading = "已深度思考"
			}
		} else {
			if dur != "" {
				heading = fmt.Sprintf("Thought for %s", dur)
			} else {
				heading = "Thought"
			}
		}
	}

	outerAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Gap(4),
	}
	if embedded {
		outerAttrs = append(outerAttrs, style.Padding(2, 4, 2, 4))
	}

	myui.Column().
		Label(fmt.Sprintf("chat-thinking-%d", ev.Seq)).
		Style(outerAttrs...).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-thinking-toggle-%d", ev.Seq)).
					Style(
						style.Direction(style.Horizontal),
						style.Align(style.Center),
						style.Gap(6),
						style.Padding(4, 10, 4, 8),
						style.Radius(8),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						st.toggleChatExpandedKey(s, key)
					}).
					Children(func() {
						if streaming {
							components.Icon("idea", 12, p.Water)
						} else {
							components.Icon("idea", 12, p.Muted)
						}
						myui.Text(heading).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
						components.Icon(chev, 10, p.Faint)
					})
				myui.Box().Style(style.Grow(1))
				if open && body != "" {
					thinkCopyKey := fmt.Sprintf("think-copy:%d", ev.Seq)
					thinkIcon := "copy"
					thinkTone := components.CompactToneDefault
					if opts.CopiedKeys[thinkCopyKey] {
						thinkIcon = "check"
						thinkTone = components.CompactToneAccent
					}
					components.CompactIconButton(thinkIcon, locales.ChatCopyThinking(), thinkTone, p).
						Label(fmt.Sprintf("chat-thinking-copy-%d", ev.Seq)).
						OnClick(func() {
							platform.ClipboardWrite(body)
							st.flashCopied(s, thinkCopyKey)
						})
				}
			})
			if open && body != "" {
				displayThink := body
				thinkClipped := false
				if streaming && !hasManual {
					displayThink, thinkClipped = TailThinkingLines(body, 4)
				}
				myui.Column().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(4, 6, 4, 12),
						style.Gap(4),
						style.MarginLeft(6),
						style.BorderWidth(0, 0, 0, 2),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Text(displayThink).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FixedLineHeight(19.5),
							style.TextColor(p.Muted),
						).Selectable()
						if thinkClipped {
							myui.Text(chatPickLoc(zh, "仅展示最近 4 行 · 点击标题展开完整思考", "Showing last 4 lines · click header to expand")).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.TextColor(p.Faint),
							)
						}
					})
			}
		})
}

// ActivityWidgets renders a DeepSeek-inspired parameter-aware ToolCallCard:
// concise verb + headline + parameter pills (line range, directory, web count, diff stats, progress)
// with rich interactive previews when expanded.
func ActivityWidgets(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	durationMs int64,
	embedded bool,
) {
	pv := BuildToolPreview(ev)
	denied := opts.DeniedToolSeqs[ev.Seq]
	key := fmt.Sprintf("tool:%d", ev.Seq)
	open, hasManual := opts.ExpandedKeys[key]
	if !hasManual {
		open = (pv.Failed && !denied) || (!embedded && pv.Kind == ToolPreviewTodo)
	}
	chev := "expand"
	if open {
		chev = "choose"
	}

	iconName := "bolt"
	switch pv.Kind {
	case ToolPreviewBash:
		iconName = "terminal"
	case ToolPreviewRead:
		iconName = "file"
	case ToolPreviewEdit:
		iconName = "edit"
	case ToolPreviewSearch:
		iconName = "search"
	case ToolPreviewWeb:
		iconName = "web"
	case ToolPreviewTodo:
		iconName = "check"
	case ToolPreviewMCP:
		iconName = "plug"
	case ToolPreviewSubagent:
		iconName = "agents"
	}

	zh := s != nil && s.Locale == protocol.LocaleZh
	verb, headline := FormatToolNaturalSummary(ev, pv, zh)
	running := ev.Ok == nil && opts.Working
	iconCol := p.Faint
	if denied {
		iconCol = p.WarnInk
	} else if pv.Failed {
		iconCol = p.Berry
	} else if running {
		iconCol = p.Water
	}

	outerAttrs := []style.Attr{style.Width(style.Percent(100)), style.Overflow(style.Clip)}
	if !embedded {
		outerAttrs = append(outerAttrs, style.Radius(8), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line))
	} else if open {
		outerAttrs = append(outerAttrs, style.Radius(8), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line))
	}

	myui.Column().
		Label(fmt.Sprintf("chat-tool-%d", ev.Seq)).
		Style(outerAttrs...).
		Children(func() {
			rowPad := style.Padding(4, 8, 4, 8)
			minH := style.MinHeight(32)
			if embedded && !open {
				rowPad = style.Padding(2, 6, 2, 2)
				minH = style.MinHeight(24)
			}
			myui.Row().
				Style(minH, rowPad, style.Gap(4), style.Align(style.Center), style.Width(style.Percent(100))).
				Children(func() {
					myui.ButtonBase().
						Label(fmt.Sprintf("chat-tool-toggle-%d", ev.Seq)).
						Style(
							style.Direction(style.Horizontal),
							style.Grow(1),
							style.MinWidth(0),
							style.Padding(2, 4, 2, 4),
							style.Gap(6),
							style.Align(style.Center),
							style.Radius(4),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.toggleChatExpandedKey(s, key)
							if pv.Kind == ToolPreviewSubagent && ev.ThreadId != nil && *ev.ThreadId != "" {
								st.loadChildTranscriptRPC(s, opts.SessionID, *ev.ThreadId)
							}
						}).
						Children(func() {
							if !embedded || open {
								components.Icon(chev, 10, p.Faint)
							}
							iconSize := float32(13.5)
							if embedded && !open {
								iconSize = 12
							}
							components.Icon(iconName, iconSize, iconCol)
							if verb != "" {
								verbCol := p.Ink
								if pv.Failed {
									verbCol = p.Muted
								}
								myui.Text(verb).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(500),
									style.TextColor(verbCol),
									style.SingleLine(true),
								)
							}
							headFont := components.DefaultTypography.Mono
							if pv.Kind == ToolPreviewWeb || pv.Kind == ToolPreviewTodo || pv.Kind == ToolPreviewSubagent || (pv.Kind == ToolPreviewBash && pv.Description != "") {
								headFont = components.DefaultTypography.Sans
							}
							headCol := p.Muted
							if pv.Failed {
								headCol = p.Faint
							}
							myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
								displayHeadline := projectsTruncateRunes(headline, 64)
								if pv.Kind == ToolPreviewRead || pv.Kind == ToolPreviewEdit {
									displayHeadline = MiddleTruncatePath(headline, 64)
								}
								myui.Text(displayHeadline).Style(
									style.Font(headFont),
									style.FontSize(12),
									style.TextColor(headCol),
									style.SingleLine(true),
								)
							})

							// Parameter-aware right-side visual chips (compact, calm, high-signal)
							myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
								renderToolHeaderChips(p, pv, zh)
								// Only show step duration on noticeably slow tool calls (>=2s) to avoid visual clutter.
								if durationMs >= 2000 {
									if dur := FormatChatDurationLocale(durationMs, zh); dur != "" {
										myui.Text(dur).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
									}
								}
								if running {
									myui.Text(locales.ChatRunning()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Water), style.SingleLine(true))
								} else if denied {
									components.Icon("lock", 11.5, p.WarnInk)
									myui.Text(locales.ChatDenied()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.WarnInk), style.SingleLine(true))
								} else if pv.Failed {
									components.Icon("warn", 11.5, p.Berry)
								}
							})
						})

					// Adjacent open-file / open-diff / subagent transcript action icons
					if pv.FilePath != "" && opts.Repo != nil {
						fp := pv.FilePath
						components.CompactIconButton("file", locales.ChatOpenFile(), components.CompactToneDefault, p).
							Label(fmt.Sprintf("chat-tool-open-file-%d", ev.Seq)).
							OnClick(func() {
								st.openFileInPrimarySource(s, opts.Repo, fp)
							})
						if pv.Kind == ToolPreviewEdit {
							components.CompactIconButton("diff", locales.ChatOpenDiff(), components.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-tool-open-diff-%d", ev.Seq)).
								OnClick(func() {
									st.mu.Lock()
									opts.Repo.Layout.EnsureSession(opts.Repo.Path)
									opts.Repo.Layout.OpenCompanion(workspace.NewDiffPane(workspace.DiffSpec{Type: workspace.DiffUncommitted}, fp, opts.Repo.Name))
									st.SelectedDiffPath = fp
									st.mu.Unlock()
									st.bump(s)
								})
						}
					}
					if pv.Kind == ToolPreviewSubagent && ev.ThreadId != nil && *ev.ThreadId != "" {
						tid := *ev.ThreadId
						components.CompactIconButton("log", locales.ChatSubagentTranscript(), components.CompactToneDefault, p).
							Label(fmt.Sprintf("chat-subagent-open-%d", ev.Seq)).
							OnClick(func() {
								st.loadChildTranscriptRPC(s, opts.SessionID, tid)
							})
					}
				})

			if open {
				ToolPreviews(p, s, st, opts, ev, pv)
			}

			// Nested child tool calls (ToolCallTree) indented under their parent tool call.
			if childCalls := BuildToolCallChildren(opts.Events)[ev.Seq]; len(childCalls) > 0 {
				myui.Column().
					Label(fmt.Sprintf("chat-tool-children-%d", ev.Seq)).
					Style(
						style.Width(style.Percent(100)),
						style.Padding(2, 6, 4, 16),
						style.Gap(4),
						style.BorderWidth(0, 0, 0, 2),
						style.BorderColor(p.Line),
					).
					Children(func() {
						for _, childEv := range childCalls {
							ActivityWidgets(p, s, st, opts, childEv, opts.StepDurations[childEv.Seq], true)
						}
					})
			}
		})
}

func renderToolMetaChip(p components.Palette, text string, mono bool, fg, bg style.Color) {
	fam := components.DefaultTypography.Sans
	if mono {
		fam = components.DefaultTypography.Mono
	}
	myui.Box().
		Style(
			style.Padding(1, 6, 1, 6),
			style.Radius(4),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Text(text).Style(
				style.Font(fam),
				style.FontSize(10.5),
				style.TextColor(fg),
				style.SingleLine(true),
			)
		})
}

func renderToolHeaderChips(p components.Palette, pv ToolPreviewData, zh bool) {
	switch pv.Kind {
	case ToolPreviewRead:
		if pv.LineRange != "" {
			renderToolMetaChip(p, pv.LineRange, true, p.Muted, p.Page)
		} else if pv.OutputLines > 0 {
			lbl := fmt.Sprintf("%d lines", pv.OutputLines)
			if zh {
				lbl = fmt.Sprintf("%d 行", pv.OutputLines)
			}
			renderToolMetaChip(p, lbl, false, p.Faint, p.Page)
		}
	case ToolPreviewEdit:
		if pv.Added > 0 {
			myui.Textf("+%d", pv.Added).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.OkInk), style.SingleLine(true))
		}
		if pv.Removed > 0 {
			myui.Textf("−%d", pv.Removed).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Berry), style.SingleLine(true))
		}
		if pv.Added == 0 && pv.Removed == 0 && pv.StreamingBytes > 0 {
			if sz := FormatByteSize(pv.StreamingBytes); sz != "" {
				renderToolMetaChip(p, sz, true, p.Water, p.Page)
			}
		}
	case ToolPreviewSearch:
		if pv.SearchDir != "" {
			renderToolMetaChip(p, projectsTruncateRunes(filepath.Base(pv.SearchDir), 18), true, p.Muted, p.Page)
		}
		if pv.SearchMatchCount > 0 {
			lbl := fmt.Sprintf("%d hits · %d files", pv.SearchMatchCount, len(pv.SearchGroups))
			if zh {
				lbl = fmt.Sprintf("%d 处 · %d 文件", pv.SearchMatchCount, len(pv.SearchGroups))
			}
			renderToolMetaChip(p, lbl, false, p.Muted, p.Page)
		}
	case ToolPreviewWeb:
		if len(pv.WebSources) > 0 {
			lbl := fmt.Sprintf("%d pages", len(pv.WebSources))
			if zh {
				lbl = fmt.Sprintf("已阅读 %d 个网页", len(pv.WebSources))
			}
			renderToolMetaChip(p, lbl, false, p.Water, p.Page)
		} else if pv.WebDomain != "" {
			renderToolMetaChip(p, pv.WebDomain, true, p.Muted, p.Page)
		}
	case ToolPreviewBash:
		if pv.ExitCode != nil && *pv.ExitCode != 0 {
			renderToolMetaChip(p, fmt.Sprintf("exit %d", *pv.ExitCode), true, p.Berry, p.BadSoft)
		}
	case ToolPreviewTodo:
		if pv.TodoTotal > 0 {
			renderToolMetaChip(p, fmt.Sprintf("%d/%d", pv.TodoDone, pv.TodoTotal), true, p.OkInk, p.OkSoft)
		}
	case ToolPreviewSubagent:
		if pv.SubagentModel != "" {
			renderToolMetaChip(p, pv.SubagentModel, true, p.Muted, p.Page)
		}
	}
}

// ToolPreviews renders the parameter-aware expanded body of an ActivityWidgets tool call:
// syntax-highlighted Read preview, multi-hunk DiffView / Write preview, grouped clickable Search matches,
// DeepSeek-style Web source cards, Bash cwd/exit/output, inline Todo checklist, nested Subagent timeline,
// and structured Key-Value parameter cards for MCP & generic tools.
func ToolPreviews(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	pv ToolPreviewData,
) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	myui.Column().
		Label(fmt.Sprintf("chat-tool-preview-%d", ev.Seq)).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(8, 12, 10, 12),
			style.Gap(8),
			style.Background(p.Page),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			hasRich := false
			switch pv.Kind {
			case ToolPreviewBash:
				hasRich = true
				if pv.Cwd != "" || pv.ExitCode != nil {
					myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6)).Children(func() {
						if pv.Cwd != "" {
							renderToolMetaChip(p, "cwd: "+pv.Cwd, true, p.Muted, p.Side)
						}
						if pv.ExitCode != nil {
							fg, bg := p.OkInk, p.OkSoft
							if *pv.ExitCode != 0 {
								fg, bg = p.Berry, p.BadSoft
							}
							renderToolMetaChip(p, fmt.Sprintf("exit %d", *pv.ExitCode), true, fg, bg)
						}
					})
				}
				if pv.Command != "" {
					rawCmd := pv.Command
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:  "bash",
						Code:      rawCmd,
						FoldLines: 8,
						OnCopy: func(_ string) {
							platform.ClipboardWrite(rawCmd)
						},
					})
				}
				if pv.Output != "" {
					renderExpandableToolOutput(p, s, st, opts, ev.Seq, pv.Output, pv.Failed, 1200, zh)
				}

			case ToolPreviewRead:
				if pv.Output != "" && !pv.Failed {
					hasRich = true
					code, startLn := CleanReadOutput(pv.Output, pv.StartLine)
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:        pv.Language,
						Code:            code,
						Highlight:       widgets.ShikiHighlight,
						ShowLineNumbers: true,
						StartLine:       startLn,
						FoldLines:       14,
						OnCopy: func(c string) {
							platform.ClipboardWrite(c)
						},
					})
				}

			case ToolPreviewEdit:
				if len(pv.DiffLines) > 0 {
					hasRich = true
					widgets.DiffView(p, widgets.DiffViewOptions{
						Title:        pv.FilePath,
						Mode:         widgets.DiffUnified,
						Lines:        pv.DiffLines,
						ContextLines: 3,
						OnCopy: func(diffText string) {
							platform.ClipboardWrite(diffText)
						},
					})
				} else if pv.IsWrite && pv.WriteContent != "" {
					hasRich = true
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:        pv.Language,
						Code:            strings.TrimSuffix(pv.WriteContent, "\n"),
						Highlight:       widgets.ShikiHighlight,
						ShowLineNumbers: true,
						FoldLines:       14,
						OnCopy: func(c string) {
							platform.ClipboardWrite(c)
						},
					})
				}

			case ToolPreviewSearch:
				hasRich = true
				myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6)).Children(func() {
					if pv.Subtitle != "" {
						renderToolMetaChip(p, locales.ChatPattern()+pv.Subtitle, true, p.Ink, p.Side)
					}
					if pv.SearchDir != "" {
						renderToolMetaChip(p, "dir: "+pv.SearchDir, true, p.Muted, p.Side)
					}
					if pv.SearchGlob != "" {
						renderToolMetaChip(p, "glob: "+pv.SearchGlob, true, p.Muted, p.Side)
					}
				})
				if len(pv.SearchGroups) > 0 {
					myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
						for _, grp := range pv.SearchGroups {
							g := grp
							myui.Column().
								Style(
									style.Width(style.Percent(100)),
									style.Radius(6),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.Overflow(style.Clip),
								).
								Children(func() {
									myui.ButtonBase().
										Style(
											style.Direction(style.Horizontal),
											style.Width(style.Percent(100)),
											style.Align(style.Center),
											style.Gap(6),
											style.Padding(5, 8, 5, 8),
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(p.Hover)),
										).
										OnClick(func() {
											if opts.Repo != nil {
												st.openFileInPrimarySource(s, opts.Repo, g.FilePath)
											}
										}).
										Children(func() {
											components.Icon("file", 12, p.Muted)
											myui.Text(g.FilePath).Style(
												style.Grow(1),
												style.MinWidth(0),
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11.5),
												style.FontWeight(500),
												style.TextColor(p.Ink),
												style.SingleLine(true),
											)
											if len(g.Matches) > 0 {
												myui.Textf("%d", len(g.Matches)).Style(
													style.Font(components.DefaultTypography.Mono),
													style.FontSize(10.5),
													style.TextColor(p.Faint),
												)
											}
										})
									if len(g.Matches) > 0 {
										myui.Column().
											Style(
												style.Width(style.Percent(100)),
												style.Padding(4, 8, 6, 8),
												style.Gap(3),
												style.Background(p.Page),
												style.BorderWidth(1, 0, 0, 0),
												style.BorderColor(p.Line),
											).
											Children(func() {
												for _, m := range g.Matches {
													myui.Row().Style(style.Gap(8), style.Align(style.Start), style.Width(style.Percent(100))).Children(func() {
														if m.Line > 0 {
															myui.Textf("L%d", m.Line).Style(
																style.Width(36),
																style.NoShrink(true),
																style.Font(components.DefaultTypography.Mono),
																style.FontSize(10.5),
																style.TextColor(p.Faint),
																style.SingleLine(true),
															)
														}
														myui.Text(projectsTruncateRunes(m.Text, 120)).Style(
															style.Grow(1),
															style.MinWidth(0),
															style.Font(components.DefaultTypography.Mono),
															style.FontSize(11),
															style.TextColor(p.Muted),
														)
													})
												}
											})
									}
								})
						}
						shownHits := 0
						for _, grp := range pv.SearchGroups {
							shownHits += max(1, len(grp.Matches))
						}
						if pv.SearchMatchCount > shownHits {
							moreLbl := fmt.Sprintf("+%d more matches", pv.SearchMatchCount-shownHits)
							if zh {
								moreLbl = fmt.Sprintf("另有 %d 处匹配未展开", pv.SearchMatchCount-shownHits)
							}
							myui.Text(moreLbl).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.TextColor(p.Faint),
							)
						}
					})
				} else if pv.Output != "" {
					myui.Text(projectsTruncateRunes(pv.Output, 600)).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11),
						style.TextColor(p.Muted),
					)
				}

			case ToolPreviewWeb:
				hasRich = true
				if len(pv.WebSources) > 0 {
					myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
						for idx, src := range pv.WebSources {
							item := src
							myui.ButtonBase().
								Style(
									style.Direction(style.Vertical),
									style.Width(style.Percent(100)),
									style.Padding(7, 10, 7, 10),
									style.Gap(3),
									style.Radius(7),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									if c := myui.Current(); c != nil && item.URL != "" {
										c.OpenURL(item.URL)
									}
								}).
								Children(func() {
									myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
										renderToolMetaChip(p, fmt.Sprintf("%d", idx+1), true, p.Muted, p.Page)
										myui.Text(item.Title).Style(
											style.Grow(1),
											style.MinWidth(0),
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(500),
											style.TextColor(p.Ink),
											style.SingleLine(true),
										)
										myui.Text(item.Domain).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.SingleLine(true),
										)
									})
									if item.Snippet != "" {
										myui.Text(item.Snippet).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(11.5),
											style.FixedLineHeight(17),
											style.TextColor(p.Muted),
										)
									}
								})
						}
						shownHits := 0
						for _, grp := range pv.SearchGroups {
							shownHits += max(1, len(grp.Matches))
						}
						if pv.SearchMatchCount > shownHits {
							moreLbl := fmt.Sprintf("+%d more matches", pv.SearchMatchCount-shownHits)
							if zh {
								moreLbl = fmt.Sprintf("另有 %d 处匹配未展开", pv.SearchMatchCount-shownHits)
							}
							myui.Text(moreLbl).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.TextColor(p.Faint),
							)
						}
					})
				} else if pv.Output != "" {
					myui.Text(projectsTruncateRunes(pv.Output, 600)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FixedLineHeight(18),
						style.TextColor(p.Muted),
					).Selectable()
				}

			case ToolPreviewTodo:
				hasRich = true
				renderInlineTodoPreview(p, pv, zh)

			case ToolPreviewSubagent:
				hasRich = true
				if pv.SubagentRole != "" || pv.SubagentModel != "" {
					myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6)).Children(func() {
						if pv.SubagentRole != "" {
							renderToolMetaChip(p, pv.SubagentRole, false, p.Ink, p.Side)
						}
						if pv.SubagentModel != "" {
							renderToolMetaChip(p, pv.SubagentModel, true, p.Muted, p.Side)
						}
					})
				}
				if pv.SubagentPrompt != "" {
					myui.Box().
						Style(style.Width(style.Percent(100)), style.Padding(6, 10, 6, 10), style.Radius(6), style.Background(p.Side)).
						Children(func() {
							myui.Text(projectsTruncateRunes(pv.SubagentPrompt, 280)).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.FixedLineHeight(17),
								style.TextColor(p.Muted),
							)
						})
				}
				if ev.ThreadId != nil && *ev.ThreadId != "" && opts.ActiveChildConvID == *ev.ThreadId && len(opts.ChildSteps) > 0 {
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(4, 0, 2, 10),
							style.Gap(4),
							style.BorderWidth(0, 0, 0, 2),
							style.BorderColor(p.Line),
						).
						Children(func() {
							for _, child := range opts.ChildSteps {
								renderSwarmChildStepRow(p, child)
							}
						})
				}

			case ToolPreviewMCP, ToolPreviewOther:
				if pv.Subtitle != "" || len(pv.Params) > 0 {
					hasRich = true
					if pv.Subtitle != "" {
						renderToolMetaChip(p, "MCP · "+pv.Subtitle, true, p.Muted, p.Side)
					}
					renderStructuredToolParams(p, s, st, opts.Repo, pv.Params)
				}
			}

			// Avoid duplicate failure output when Bash already rendered pv.Output above.
			if pv.Kind != ToolPreviewBash && (!hasRich || ShouldRenderPreviewFailureOutput(pv.Failed, hasRich, pv.Output) || (pv.Kind == ToolPreviewMCP || pv.Kind == ToolPreviewOther)) && pv.Output != "" {
				renderExpandableToolOutput(p, s, st, opts, ev.Seq, pv.Output, pv.Failed, 700, zh)
			}
		})
}

func renderExpandableToolOutput(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	opts ChatFeedOptions,
	seq int64,
	rawOutput string,
	failed bool,
	previewLimit int,
	zh bool,
) {
	cleaned := strings.TrimRight(StripANSI(rawOutput), "\n")
	if cleaned == "" {
		return
	}
	bg, fg := p.Side, p.Muted
	if failed {
		bg, fg = p.BadSoft, p.Berry
	}
	expandKey := fmt.Sprintf("tool-out:%d", seq)
	copyKey := fmt.Sprintf("tool-out-copy:%d", seq)
	expanded := opts.ExpandedKeys[expandKey]
	copied := opts.CopiedKeys[copyKey]
	isLong := len([]rune(cleaned)) > previewLimit
	shown := cleaned
	if isLong && !expanded {
		shown = projectsTruncateRunes(cleaned, previewLimit)
	}
	boxStyle := []style.Attr{
		style.Width(style.Percent(100)),
		style.Padding(8, 10, 8, 10),
		style.Gap(6),
		style.Radius(6),
		style.Background(bg),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	}
	if expanded {
		boxStyle = append(boxStyle, style.MaxHeight(320), style.Overflow(style.Scroll))
	}
	myui.Column().
		Style(boxStyle...).
		Children(func() {
			renderOutputFileLocationChips(p, s, st, opts, seq, cleaned)
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(6)).Children(func() {
				myui.Text(shown).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11.5),
					style.FixedLineHeight(17),
					style.TextColor(fg),
				).Selectable()
				copyIcon := "copy"
				copyTone := components.CompactToneDefault
				if copied {
					copyIcon = "check"
					copyTone = components.CompactToneAccent
				}
				components.CompactIconButton(copyIcon, locales.ChatCopy(), copyTone, p).
					Label(fmt.Sprintf("chat-tool-out-copy-%d", seq)).
					OnClick(func() {
						platform.ClipboardWrite(cleaned)
						st.flashCopied(s, copyKey)
					})
			})
			if isLong {
				lbl := "Show full output"
				if zh {
					lbl = "展开全部输出"
				}
				if expanded {
					lbl = "Show less"
					if zh {
						lbl = "收起"
					}
				}
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-tool-out-expand-%d", seq)).
					Style(style.Padding(2, 4, 0, 0), style.Cursor(style.CursorPointer), style.Align(style.Start)).
					OnClick(func() {
						st.toggleChatExpandedKey(s, expandKey)
					}).
					Children(func() {
						myui.Text(lbl).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Accent),
						)
					})
			}
		})
}

func renderInlineTodoPreview(p components.Palette, pv ToolPreviewData, zh bool) {
	if pv.TodoTotal > 0 {
		pct := float32(pv.TodoDone) * 100 / float32(pv.TodoTotal)
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
			myui.Box().
				Style(style.Grow(1), style.Height(4), style.Radius(2), style.Background(p.Side), style.Overflow(style.Clip)).
				Children(func() {
					myui.Box().Style(style.Width(style.Percent(pct)), style.Height(4), style.Radius(2), style.Background(p.Accent))
				})
			lbl := fmt.Sprintf("%d/%d done", pv.TodoDone, pv.TodoTotal)
			if zh {
				lbl = fmt.Sprintf("已完成 %d/%d", pv.TodoDone, pv.TodoTotal)
			}
			myui.Text(lbl).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11),
				style.TextColor(p.Muted),
				style.SingleLine(true),
			)
		})
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		for _, item := range pv.TodoItems {
			st := strings.ToLower(strings.TrimSpace(item.Status))
			textCol := p.Muted
			weight := 400
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(7)).Children(func() {
				switch st {
				case "done", "completed":
					components.Icon("ticked", 12, p.OkInk)
					textCol = p.Muted
				case "in_progress", "working", "running":
					components.Icon("partly", 12, p.Water)
					textCol = p.Ink
					weight = 500
				case "failed", "error":
					components.Icon("warn", 12, p.Berry)
					textCol = p.Berry
				default:
					components.Icon("wait", 12, p.Faint)
				}
				myui.Text(item.Title).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(weight),
					style.TextColor(textCol),
				)
			})
		}
	})
}

func renderStructuredToolParams(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	params []ToolParamKV,
) {
	if len(params) == 0 {
		return
	}
	var shortParams, longParams []ToolParamKV
	for _, kv := range params {
		if kv.Long {
			longParams = append(longParams, kv)
		} else {
			shortParams = append(shortParams, kv)
		}
	}
	if len(shortParams) > 0 {
		myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6)).Children(func() {
			for _, kv := range shortParams {
				item := kv
				if (item.IsPath && repo != nil) || item.IsURL {
					myui.ButtonBase().
						Style(
							style.Direction(style.Horizontal),
							style.Align(style.Center),
							style.Gap(4),
							style.Padding(2, 7, 2, 7),
							style.Radius(5),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							if item.IsURL {
								if c := myui.Current(); c != nil {
									c.OpenURL(item.Value)
								}
							} else if item.IsPath && repo != nil {
								st.openFileInPrimarySource(s, repo, item.Value)
							}
						}).
						Children(func() {
							myui.Text(item.Key+":").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
							myui.Text(projectsTruncateRunes(item.Value, 48)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Ink), style.Underline(true), style.SingleLine(true))
						})
				} else {
					myui.Row().
						Style(
							style.Align(style.Center),
							style.Gap(4),
							style.Padding(2, 7, 2, 7),
							style.Radius(5),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(item.Key+":").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
							myui.Text(projectsTruncateRunes(item.Value, 48)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Ink), style.SingleLine(true))
						})
				}
			}
		})
	}
	for _, kv := range longParams {
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
			myui.Text(kv.Key).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(10.5),
				style.FontWeight(500),
				style.TextColor(p.Faint),
			)
			myui.Box().
				Style(style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Radius(6), style.Background(p.Side)).
				Children(func() {
					myui.Text(projectsTruncateRunes(kv.Value, 420)).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11),
						style.FixedLineHeight(16.5),
						style.TextColor(p.Ink),
					).Selectable()
				})
		})
	}
}

func renderPermissionResolvedRow(p components.Palette, s *shell.Shell, ev protocol.SessionEvent) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	approved := ev.Ok == nil || *ev.Ok
	if strings.EqualFold(strings.TrimSpace(ev.Text), string(protocol.SessionPermissionDecisionDeny)) {
		approved = false
	}
	icon := "ticked"
	col := p.OkInk
	status := "Approved"
	if zh {
		status = "已批准"
	}
	if !approved {
		icon = "cross"
		col = p.WarnInk
		status = "Denied"
		if zh {
			status = "已拒绝"
		}
	}
	detail := ""
	if ev.Permission != nil {
		if ev.Permission.Tool != "" && ev.Permission.Summary != "" {
			detail = ev.Permission.Tool + " · " + projectsTruncateRunes(ev.Permission.Summary, 48)
		} else if ev.Permission.Tool != "" {
			detail = ev.Permission.Tool
		} else if ev.Permission.Summary != "" {
			detail = projectsTruncateRunes(ev.Permission.Summary, 48)
		}
	}
	if ev.Output != nil && strings.TrimSpace(*ev.Output) != "" {
		note := projectsTruncateRunes(strings.TrimSpace(*ev.Output), 64)
		if detail != "" {
			detail += " — " + note
		} else {
			detail = note
		}
	}
	label := status
	if detail != "" {
		label = status + " · " + detail
	}
	myui.Row().
		Label(fmt.Sprintf("chat-perm-resolved-%d", ev.Seq)).
		Style(style.Align(style.Center), style.Gap(6), style.Padding(2, 4, 2, 4)).
		Children(func() {
			components.Icon(icon, 11.5, col)
			myui.Text(label).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.TextColor(p.Faint),
			)
		})
}

func renderInteractionResolvedRow(p components.Palette, s *shell.Shell, ev protocol.SessionEvent) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	accepted := ev.Ok == nil || *ev.Ok
	choice := ""
	if ev.InteractionResolution != nil {
		accepted = ev.InteractionResolution.Accepted
		if ev.InteractionResolution.Choice != nil {
			choice = strings.TrimSpace(*ev.InteractionResolution.Choice)
		}
	}
	icon := "ticked"
	col := p.OkInk
	label := "Answered"
	if zh {
		label = "已回答"
	}
	if !accepted {
		icon = "cross"
		col = p.Faint
		label = "Dismissed question"
		if zh {
			label = "已取消提问"
		}
	} else if choice != "" {
		if zh {
			label = "已回答：" + projectsTruncateRunes(choice, 72)
		} else {
			label = "Answered: " + projectsTruncateRunes(choice, 72)
		}
	}
	myui.Row().
		Label(fmt.Sprintf("chat-interaction-resolved-%d", ev.Seq)).
		Style(style.Align(style.Center), style.Gap(6), style.Padding(2, 4, 2, 4)).
		Children(func() {
			components.Icon(icon, 11.5, col)
			myui.Text(label).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.TextColor(p.Faint),
			)
		})
}

// ChatPromptDock renders pending Plan, Permission, and Ask-User Interaction cards
// docked directly above ChatComposer (DeepSeek Harness ui-user-questions / ui-approval style)
// with a 1/N pager, async batch permission controls, and keyboard shortcuts (1-9 / Enter / Esc / ←→).
func ChatPromptDock(p components.Palette, s *shell.Shell, st *projectsViewState) {
	myui.Dynamic(func() {
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
		if st.rev != nil {
			_ = st.rev.Get()
		}
		opts := st.snapshotChatFeedOptions(s)
		prompts, nonPlanPerms := CollectPendingPrompts(opts.Events, opts.ResolvedRequests)
		if len(prompts) == 0 {
			myui.Column().
				Style(style.NoShrink(true), style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(2, 12, 2, 12)).
				Children(func() {
					myui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(800), style.Gap(4)).Children(func() {
						renderOptimisticPermStrip(p, s, st, opts)
					})
				})
			return
		}
		st.mu.Lock()
		idx := max(0, st.ActivePromptIndex)
		if idx >= len(prompts) {
			idx = len(prompts) - 1
			st.ActivePromptIndex = idx
		}
		st.mu.Unlock()

		active := prompts[idx]
		zh := s != nil && s.Locale == protocol.LocaleZh

		myui.Column().
			Label("chat-prompt-dock").
			Style(
				style.NoShrink(true),
				style.Width(style.Percent(100)),
				style.Align(style.Center),
				style.Padding(6, 12, 2, 12),
				style.Background(p.Page),
			).
			Children(func() {
				myui.Column().
					Style(
						style.Width(style.Percent(100)),
						style.MaxWidth(800),
						style.Gap(6),
					).
					Children(func() {
						renderOptimisticPermStrip(p, s, st, opts)
						if len(prompts) > 1 || len(nonPlanPerms) > 1 {
							safe, _ := PartitionBatchPermissions(nonPlanPerms)
							myui.Row().
								Label("chat-permission-batch").
								Style(
									style.Width(style.Percent(100)),
									style.Padding(6, 10, 6, 10),
									style.Gap(8),
									style.Align(style.Center),
									style.Justify(style.SpaceBetween),
									style.Radius(8),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
								).
								Children(func() {
									myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
										components.Icon("lock", 12, p.WarnInk)
										if len(prompts) > 1 {
											pagerLabel := fmt.Sprintf("Pending %d / %d", idx+1, len(prompts))
											if zh {
												pagerLabel = fmt.Sprintf("待处理 %d / %d", idx+1, len(prompts))
											}
											myui.Text(pagerLabel).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(11.5),
												style.FontWeight(500),
												style.TextColor(p.Ink),
												style.SingleLine(true),
											)
											components.CompactIconButton("previous", "Previous", components.CompactToneDefault, p).
												Label("chat-prompt-prev").
												OnClick(func() {
													st.mu.Lock()
													st.ActivePromptIndex = (idx - 1 + len(prompts)) % len(prompts)
													st.mu.Unlock()
													st.bump(s)
												})
											components.CompactIconButton("next", "Next", components.CompactToneDefault, p).
												Label("chat-prompt-next").
												OnClick(func() {
													st.mu.Lock()
													st.ActivePromptIndex = (idx + 1) % len(prompts)
													st.mu.Unlock()
													st.bump(s)
												})
										} else {
											myui.Textf("%s (%d)", locales.ChatPendingPermissions(), len(nonPlanPerms)).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.FontWeight(500),
												style.TextColor(p.Ink),
											)
										}
									})
									if len(nonPlanPerms) > 1 {
										myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
											if len(safe) > 0 {
												components.ActionButton(fmt.Sprintf("%s (%d)", locales.ChatAllowSafe(), len(safe)), components.ButtonPrimary, p).
													Label("chat-permission-allow-safe").
													Style(style.Height(24), style.PaddingX(8)).
													OnClick(func() {
														st.respondPermissionBatchAsync(s, opts.SessionID, safe, protocol.SessionPermissionDecisionAllowOnce)
													})
											}
											components.ActionButton(locales.ChatDenyAll(), components.ButtonGhost, p).
												Label("chat-permission-deny-all").
												Style(style.Height(24), style.PaddingX(8)).
												OnClick(func() {
													st.respondPermissionBatchAsync(s, opts.SessionID, nonPlanPerms, protocol.SessionPermissionDecisionDeny)
												})
										})
									}
								})
						}

						// Active prompt card wrapped in a keyboard-accessible container (1-9, Enter, Esc, ←/→).
						myui.Box().
							Label("chat-prompt-active-host").
							Focusable().
							Style(style.Width(style.Percent(100))).
							OnKey(func(ev myui.KeyEvent) bool {
								if ev.Mods&(myui.Cmd|myui.Ctrl|myui.Alt) != 0 {
									return false
								}
								if len(prompts) > 1 {
									if ev.Key == myui.KeyLeft {
										st.mu.Lock()
										st.ActivePromptIndex = (idx - 1 + len(prompts)) % len(prompts)
										st.mu.Unlock()
										st.bump(s)
										return true
									}
									if ev.Key == myui.KeyRight {
										st.mu.Lock()
										st.ActivePromptIndex = (idx + 1) % len(prompts)
										st.mu.Unlock()
										st.bump(s)
										return true
									}
								}
								if active.Interaction != nil {
									req := *active.Interaction
									if optIdx, ok := keyDigitIndex(ev.Key); ok && optIdx < len(req.Options) {
										st.toggleInteractionOption(s, req.RequestId, req.Options[optIdx].Id, req.MultiSelect, req.AllowCustom)
										return true
									}
									if ev.Key == myui.KeyEnter {
										st.mu.Lock()
										picked := copyBoolMap(st.InteractionChoices[req.RequestId])
										st.mu.Unlock()
										if len(picked) == 0 && !req.MultiSelect && len(req.Options) > 0 {
											picked[req.Options[0].Id] = true
										}
										return st.submitInteractionResponse(s, opts.SessionID, req, picked)
									}
									if ev.Key == myui.KeyEscape {
										return st.respondInteractionRPC(s, opts.SessionID, req.RequestId, "", true)
									}
									return false
								}
								if active.Permission != nil {
									req := *active.Permission
									if ev.Key == myui.KeyEnter || (!active.IsPlan() && ev.Key == myui.KeyY) {
										return st.respondPermissionOptimistic(s, opts.SessionID, req, protocol.SessionPermissionDecisionAllowOnce, "")
									}
									if !active.IsPlan() && ev.Key == myui.KeyA {
										return st.respondPermissionOptimistic(s, opts.SessionID, req, protocol.SessionPermissionDecisionAllowAlways, "")
									}
									if ev.Key == myui.KeyEscape || (!active.IsPlan() && ev.Key == myui.KeyN) {
										reason := ""
										if active.IsPlan() {
											reason = strings.TrimSpace(st.promptInputSignal("plan", req.RequestId).Peek())
										} else {
											reason = strings.TrimSpace(st.promptInputSignal("perm_deny", req.RequestId).Peek())
										}
										return st.respondPermissionOptimistic(s, opts.SessionID, req, protocol.SessionPermissionDecisionDeny, reason)
									}
								}
								return false
							}).
							Children(func() {
								if active.IsPlan() {
									PlanCard(p, s, st, opts.SessionID, *active.Permission, *active.Permission.Plan)
								} else if active.Permission != nil {
									registerPermissionShortcuts(s, st, opts.SessionID, *active.Permission)
									PromptCards(p, s, st, opts.SessionID, active.Permission, nil, active.FallbackText)
								} else if active.Interaction != nil {
									PromptCards(p, s, st, opts.SessionID, nil, active.Interaction, "")
								}
							})
					})
			})
	})
}

func keyDigitIndex(k myui.Key) (int, bool) {
	switch k {
	case myui.Key1:
		return 0, true
	case myui.Key2:
		return 1, true
	case myui.Key3:
		return 2, true
	case myui.Key4:
		return 3, true
	case myui.Key5:
		return 4, true
	case myui.Key6:
		return 5, true
	case myui.Key7:
		return 6, true
	case myui.Key8:
		return 7, true
	case myui.Key9:
		return 8, true
	default:
		return -1, false
	}
}

func copyBoolMap(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	for k, v := range src {
		if v {
			out[k] = true
		}
	}
	return out
}

// PlanCard renders an interactive plan-mode proposal card matching apps/mac/ui/workspace/chat/PlanCard.tsx.
func PlanCard(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	req protocol.SessionPermissionRequest,
	planMarkdown string,
) {
	planSig := st.promptInputSignal("plan", req.RequestId)
	st.mu.Lock()
	errText := st.PromptErrors[req.RequestId]
	st.mu.Unlock()
	zh := s != nil && s.Locale == protocol.LocaleZh

	keepPlanning := func() {
		words := strings.TrimSpace(planSig.Get())
		if st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionDeny, words) {
			planSig.Set("")
		}
	}

	myui.Column().
		Label("chat-plan-"+req.RequestId).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12),
			style.Gap(10),
			style.Radius(10),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Wheat),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				components.TagWithIcon("log", locales.ChatProposedPlan(), components.TagToneWait, p)
				myui.Text(req.Summary).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			})

			myui.Box().
				Label("chat-plan-body-"+req.RequestId).
				Style(style.Width(style.Percent(100)), style.MaxHeight(260), style.Overflow(style.Scroll), style.Padding(4, 4, 4, 4)).
				Children(func() {
					rich.VvMarkdown(p, rich.VvMarkdownProps{
						Source:       planMarkdown,
						Size:         rich.MarkdownSizeSm,
						Mentions:     true,
						AllowGenUI:   true,
						AllowWidget:  true,
						Selectable:   true,
						Width:        720,
						StreamEngine: rich.CachedStreamEngine("chat-plan:"+req.RequestId, true, true),
						Highlight:    widgets.ShikiHighlight,
						OnCodeCopy: func(code string) {
							platform.ClipboardWrite(code)
						},
					})
				})

			if errText != "" {
				renderPromptInlineError(p, errText)
			}

			myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
				inp := components.TextField(planSig, locales.ChatAskForRevisions(), p)
				inp.Label("chat-plan-words-" + req.RequestId).Style(style.Grow(1))
				inp.OnSubmit(keepPlanning)
				components.ActionButton(locales.ChatKeepPlanning(), components.ButtonSecondary, p).
					Label("chat-plan-keep-" + req.RequestId).
					OnClick(keepPlanning)
				components.ActionButton(locales.ChatApprovePlan(), components.ButtonPrimary, p).
					Label("chat-plan-approve-" + req.RequestId).
					OnClick(func() {
						st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionAllowOnce, "")
					})
			})
			hint := "Enter Approve · Esc Keep planning"
			if zh {
				hint = "Enter 批准方案 · Esc 继续修改"
			}
			myui.Text(hint).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint))
		})
}

// PromptCards renders interactive Permission Approval (`session.respondPermission`)
// and Ask-User Interaction (`session.respondInteraction`) cards matching PromptCards.tsx.
func PromptCards(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	perm *protocol.SessionPermissionRequest,
	interaction *protocol.SessionInteractionRequest,
	fallbackText string,
) {
	if perm != nil {
		renderPermissionPromptCard(p, s, st, sessionID, *perm, fallbackText)
	}
	if interaction != nil {
		renderInteractionPromptCard(p, s, st, sessionID, *interaction)
	}
}

func renderPromptInlineError(p components.Palette, msg string) {
	myui.Row().
		Style(
			style.Width(style.Percent(100)),
			style.Padding(6, 8, 6, 8),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(p.BadSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Berry),
		).
		Children(func() {
			components.Icon("warn", 12, p.Berry)
			myui.Text(projectsTruncateRunes(msg, 180)).Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.TextColor(p.Berry),
			)
		})
}

func renderPermissionPromptCard(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	req protocol.SessionPermissionRequest,
	fallbackText string,
) {
	inputStr := ""
	if req.Input != nil {
		inputStr = *req.Input
	}
	risk := ClassifyPermissionRisk(req.Tool, req.Summary, inputStr)
	borderCol := p.Wheat
	riskTone := components.TagToneWait
	riskLabel := locales.ChatPermission()
	if risk == "high" {
		borderCol = p.Berry
		riskTone = components.TagToneBad
		riskLabel = locales.ChatHighRisk()
	}

	zh := s != nil && s.Locale == protocol.LocaleZh
	detail := firstNonEmpty(inputStr, fallbackText)
	expandKey := "perm-detail:" + req.RequestId
	copyKey := "perm-copy:" + req.RequestId
	denySig := st.promptInputSignal("perm_deny", req.RequestId)

	st.mu.Lock()
	detailExpanded := st.ChatExpandedKeys[expandKey]
	copied := st.CopiedKeys[copyKey]
	errText := st.PromptErrors[req.RequestId]
	st.mu.Unlock()

	isLongDetail := len([]rune(detail)) > 320 || strings.Count(detail, "\n") >= 6
	shownDetail := detail
	if isLongDetail && !detailExpanded {
		shownDetail = projectsTruncateRunes(detail, 320)
	}

	myui.Column().
		Label("chat-permission-"+req.RequestId).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12),
			style.Gap(8),
			style.Radius(10),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(borderCol),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
				components.TagWithIcon("lock", riskLabel, riskTone, p)
				myui.Text(FormatPermissionScope(req.Tool, req.Summary, inputStr)).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				if detail != "" {
					copyIcon := "copy"
					if copied {
						copyIcon = "check"
					}
					components.CompactIconButton(copyIcon, locales.ChatCopy(), components.CompactToneDefault, p).
						Label("chat-perm-copy-" + req.RequestId).
						OnClick(func() {
							platform.ClipboardWrite(detail)
							st.flashCopied(s, copyKey)
						})
				}
			})
			if detail != "" {
				boxStyle := []style.Attr{
					style.Width(style.Percent(100)),
					style.Padding(8),
					style.Radius(6),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				}
				if detailExpanded {
					boxStyle = append(boxStyle, style.MaxHeight(220), style.Overflow(style.Scroll))
				}
				myui.Column().
					Style(boxStyle...).
					Children(func() {
						myui.Text(shownDetail).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.FixedLineHeight(16.5),
							style.TextColor(p.Ink),
						).Selectable()
						if isLongDetail {
							toggleLbl := "Show full command"
							if zh {
								toggleLbl = "展开完整命令"
							}
							if detailExpanded {
								toggleLbl = "Collapse"
								if zh {
									toggleLbl = "收起"
								}
							}
							myui.ButtonBase().
								Label("chat-perm-expand-"+req.RequestId).
								Style(
									style.Padding(3, 6, 2, 0),
									style.Cursor(style.CursorPointer),
									style.Align(style.Start),
								).
								OnClick(func() {
									st.toggleChatExpandedKey(s, expandKey)
								}).
								Children(func() {
									myui.Text(toggleLbl).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.FontWeight(500),
										style.TextColor(p.Accent),
									)
								})
						}
					})
			}

			if errText != "" {
				renderPromptInlineError(p, errText)
			}

			denyPlaceholder := "Optional reason if denying..."
			if zh {
				denyPlaceholder = "拒绝时可附原因（可选）..."
			}
			denyWithReason := func() {
				reason := strings.TrimSpace(denySig.Get())
				if st.respondPermissionOptimistic(s, sessionID, req, protocol.SessionPermissionDecisionDeny, reason) {
					denySig.Set("")
				}
			}

			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				components.ActionButton(locales.ChatAllowOnce(), components.ButtonPrimary, p).
					Label("chat-perm-allow-once-" + req.RequestId).
					OnClick(func() {
						st.respondPermissionOptimistic(s, sessionID, req, protocol.SessionPermissionDecisionAllowOnce, "")
					})
				renderKeycapPill(p, "Y")
				components.ActionButton(locales.ChatAllowAlways(), components.ButtonSecondary, p).
					Label("chat-perm-allow-always-" + req.RequestId).
					OnClick(func() {
						st.respondPermissionOptimistic(s, sessionID, req, protocol.SessionPermissionDecisionAllowAlways, "")
					})
				renderKeycapPill(p, "A")
				components.ActionButton(locales.ChatDeny(), components.ButtonDanger, p).
					Label("chat-perm-deny-" + req.RequestId).
					OnClick(denyWithReason)
				renderKeycapPill(p, "N")
				denyInp := components.TextField(denySig, denyPlaceholder, p)
				denyInp.Label("chat-perm-deny-reason-"+req.RequestId).Style(style.Grow(1), style.MinWidth(100))
				denyInp.OnSubmit(denyWithReason)
			})
			myui.Text(chatPickLoc(zh, "Y 本次允许 · A 总是允许 · N/Esc 拒绝", "Y Allow once · A Allow always · N/Esc Deny")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint))
		})
}

func renderInteractionPromptCard(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	req protocol.SessionInteractionRequest,
) {
	replySig := st.promptInputSignal("interaction", req.RequestId)
	st.mu.Lock()
	picked := copyBoolMap(st.InteractionChoices[req.RequestId])
	if len(picked) == 0 && !req.MultiSelect && len(req.Options) > 0 && st.InteractionChoices[req.RequestId] == nil {
		picked[req.Options[0].Id] = true
	}
	errText := st.PromptErrors[req.RequestId]
	st.mu.Unlock()

	zh := s != nil && s.Locale == protocol.LocaleZh
	header := locales.ChatQuestion()
	if req.Header != nil && *req.Header != "" {
		header = *req.Header
	}

	submitCurrent := func() {
		st.submitInteractionResponse(s, sessionID, req, picked)
	}

	myui.Column().
		Label("chat-interaction-"+req.RequestId).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12),
			style.Gap(8),
			style.Radius(10),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Water),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				components.TagWithIcon("chat", header, components.TagToneInfo, p)
				if req.MultiSelect {
					myui.Text(locales.ChatMultiSelect()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Faint),
					)
				}
			})

			myui.Text(req.Question).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13.5),
				style.FontWeight(600),
				style.TextColor(p.Ink),
			)

			if len(req.Options) > 0 {
				myui.Column().Style(style.Gap(5), style.Width(style.Percent(100))).Children(func() {
					for idx, opt := range req.Options {
						o := opt
						chosen := picked[o.Id]
						bg := p.Page
						border := p.Line
						icon := "choose"
						iconCol := p.Muted
						if chosen {
							bg = p.OkSoft
							border = p.Accent
							icon = "ticked"
							iconCol = p.Accent
						}
						myui.ButtonBase().
							Label("chat-interaction-option-"+o.Id).
							Style(
								style.Direction(style.Vertical),
								style.Width(style.Percent(100)),
								style.Padding(7, 10, 7, 10),
								style.Gap(3),
								style.Radius(7),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(border),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								st.toggleInteractionOption(s, req.RequestId, o.Id, req.MultiSelect, req.AllowCustom)
							}).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
									components.Icon(icon, 12, iconCol)
									myui.Text(o.Label).Style(
										style.Grow(1),
										style.MinWidth(0),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12.5),
										style.FontWeight(500),
										style.TextColor(p.Ink),
									)
									if idx < 9 {
										myui.Textf("%d", idx+1).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10),
											style.TextColor(p.Faint),
										)
									}
								})
								if o.Description != nil && *o.Description != "" {
									myui.Text(*o.Description).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11.5),
										style.TextColor(p.Muted),
									)
								}
								if o.Warning != nil && strings.TrimSpace(*o.Warning) != "" {
									myui.Row().
										Style(
											style.Align(style.Center),
											style.Gap(5),
											style.Padding(3, 6, 3, 6),
											style.Radius(5),
											style.Background(p.WarnSoft),
										).
										Children(func() {
											components.Icon("warn", 11, p.WarnInk)
											myui.Text(strings.TrimSpace(*o.Warning)).Style(
												style.Grow(1),
												style.MinWidth(0),
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(11),
												style.TextColor(p.WarnInk),
											)
										})
								}
							})
					}
				})
			}

			if errText != "" {
				renderPromptInlineError(p, errText)
			}

			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				if req.AllowCustom || len(req.Options) == 0 {
					inp := components.TextField(replySig, locales.ChatCustomAnswer(), p)
					inp.Label("chat-interaction-input-" + req.RequestId).Style(style.Grow(1))
					inp.OnSubmit(submitCurrent)
				} else {
					myui.Box().Style(style.Grow(1))
				}
				components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
					Label("chat-interaction-cancel-" + req.RequestId).
					OnClick(func() {
						st.respondInteractionRPC(s, sessionID, req.RequestId, "", true)
					})
				myui.Dynamic(func() {
					customText := strings.TrimSpace(replySig.Get())
					canSubmit := len(picked) > 0 || customText != ""
					btn := components.ActionButton(locales.ChatSubmit(), components.ButtonPrimary, p).
						Label("chat-interaction-submit-" + req.RequestId)
					if !canSubmit {
						btn.AccessDisabled(true).Style(
							style.Background(p.Hover),
							style.BorderColor(p.Line),
							style.TextColor(p.Faint),
							style.Cursor(style.CursorDefault),
						)
					} else {
						btn.OnClick(submitCurrent)
					}
				})
			})
			myui.Dynamic(func() {
				customText := strings.TrimSpace(replySig.Get())
				var caption string
				switch {
				case customText != "" && len(picked) > 0:
					if zh {
						caption = "将提交自定义回答（点击选项可切回选项）"
					} else {
						caption = "Will submit custom answer (click an option to switch back)"
					}
				case len(req.Options) > 0:
					if zh {
						caption = "1-9 快速选择 · Enter 提交 · Esc 取消"
					} else {
						caption = "1-9 Select · Enter Submit · Esc Cancel"
					}
				default:
					if zh {
						caption = "Enter 提交 · Esc 取消"
					} else {
						caption = "Enter Submit · Esc Cancel"
					}
				}
				myui.Text(caption).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint))
			})
		})
}

func renderCompactedMarker(p components.Palette, s *shell.Shell, detail string) {
	label := locales.ChatContextCompactedAuto()
	if strings.TrimSpace(detail) != "" {
		label = locales.ChatContextCompacted() + projectsTruncateRunes(strings.TrimSpace(detail), 48)
	}
	myui.Row().
		Label("chat-compacted-marker").
		Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8), style.Padding(4, 0, 4, 0)).
		Children(func() {
			myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
			myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
				components.Icon("collapse", 11, p.Faint)
				myui.Text(label).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
			})
			myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
		})
}

func renderMemoryRecalledRow(p components.Palette, s *shell.Shell, detail string) {
	label := locales.ChatMemoryRecalled()
	if strings.TrimSpace(detail) != "" {
		label = label + " · " + projectsTruncateRunes(strings.TrimSpace(detail), 72)
	}
	myui.Row().
		Style(style.Align(style.Center), style.Gap(6), style.Padding(2, 4, 2, 4)).
		Children(func() {
			components.Icon("memory", 12, p.Faint)
			myui.Text(label).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.TextColor(p.Faint),
			)
		})
}

func renderSubagentTranscriptCard(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	convID string,
	steps []protocol.SessionChildStep,
) {
	myui.Column().
		Label("chat-subagent-transcript").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12),
			style.Gap(8),
			style.Radius(10),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					components.Icon("agents", 13, p.Accent)
					myui.Text(locales.ChatSubagentTranscript2()+convID).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11.5),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
				})
				components.CompactIconButton("close", locales.CommonClose(), components.CompactToneDefault, p).
					Label("chat-subagent-close").
					OnClick(func() {
						st.mu.Lock()
						st.ActiveChildConvID = ""
						if activeKey := st.ActiveSessionUIKey; activeKey != "" {
							if ui := st.SessionUI[activeKey]; ui != nil {
								ui.ActiveChildConvID = ""
							}
						}
						st.mu.Unlock()
						st.bump(s)
					})
			})

			for _, step := range steps {
				renderSwarmChildStepRow(p, step)
			}
		})
}

func renderChatErrorBanner(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry, sessionID string, ev protocol.SessionEvent, lastUserEv *protocol.SessionEvent) {
	renderEnhancedChatErrorBanner(p, s, st, repo, sessionID, ev, lastUserEv)
}

func renderInlinePartChip(p components.Palette, part DraftInlinePart, onRemove func()) {
	icon := "file"
	bg := p.Side
	fg := p.Ink
	switch part.Kind {
	case "skill":
		icon = SkillIconFor(part.Label)
		bg = p.Selected
		fg = p.Accent
	case "issue":
		icon = "issues"
		bg = p.WarnSoft
		fg = p.WarnInk
	case "note":
		icon = "notes"
		bg = p.OkSoft
		fg = p.OkInk
	case "file":
		if part.IsImage {
			icon = "media"
		}
	}
	myui.Row().
		Style(
			style.Height(24),
			style.Padding(0, 6, 0, 8),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.Icon(icon, 12, fg)
			myui.Text(part.Label).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(10.5),
				style.TextColor(fg),
				style.SingleLine(true),
			)
			if onRemove != nil {
				myui.ButtonBase().
					Label("chat-remove-part-"+part.Key).
					Style(style.Cursor(style.CursorPointer), style.Padding(2), style.Radius(3), style.Hover(style.Background(p.Hover))).
					OnClick(onRemove).
					Children(func() {
						components.Icon("close", 10, p.Muted)
					})
			}
		})
}

func formatChatEventClock(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).Format("15:04")
}
