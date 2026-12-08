package views

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/rich"
	"vibevalley.dev/vibevalley/internal/workspace"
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
	ResolvedRequests  map[string]bool
	ExpandedKeys      map[string]bool
	DeniedToolSeqs    map[int64]bool
	TurnDurations     map[int64]int64
	StepDurations     map[int64]int64
	ActiveChildConvID string
	ChildSteps        []protocol.SessionChildStep
	FollowTail        bool
	Working           bool
	HasTaskHud        bool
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
			if s != nil && s.Rev != nil {
				_ = s.Rev.Get()
			}
			if st.rev != nil {
				_ = st.rev.Get()
			}
			opts := st.snapshotChatFeedOptions(s)

			// Partition pending permissions & interactions for the feed footer (matching ChatFeed.tsx:440-539)
			var pendingPerms []protocol.SessionPermissionRequest
			var pendingInteractions []protocol.SessionInteractionRequest
			permFallback := make(map[string]string)
			for _, ev := range opts.Events {
				if ev.Type == protocol.SessionEventTypePermissionRequest && ev.Permission != nil && !opts.ResolvedRequests[ev.Permission.RequestId] {
					pendingPerms = append(pendingPerms, *ev.Permission)
					permFallback[ev.Permission.RequestId] = ev.Text
				}
				if ev.Type == protocol.SessionEventTypeInteractionRequest && ev.Interaction != nil && !opts.ResolvedRequests[ev.Interaction.RequestId] {
					pendingInteractions = append(pendingInteractions, *ev.Interaction)
				}
			}

			entries := BuildChatFeedEntries(opts.Events)
			hasVisibleContent := len(opts.Events) > 0 || len(pendingPerms) > 0 || len(pendingInteractions) > 0

			// Compute a compact tail signature so we only force-scroll to bottom when
			// the session switches or new/streaming message content actually arrives.
			tailSig := chatFeedTailSignature(opts.SessionID, opts.Events, len(pendingPerms)+len(pendingInteractions), opts.Working)
			st.mu.Lock()
			sessionChanged := opts.SessionID != st.lastFeedScrollSession
			contentChanged := tailSig != st.lastFeedScrollSig
			if sessionChanged {
				st.lastFeedScrollSession = opts.SessionID
				st.ChatFollowTail = true
			}
			if contentChanged {
				st.lastFeedScrollSig = tailSig
			}
			followTail := st.ChatFollowTail
			st.mu.Unlock()

			if hasVisibleContent && (sessionChanged || (contentChanged && followTail)) {
				// Read scroll position untracked so scrolling never rebuilds the message list.
				userAway := myui.Untrack(func() bool {
					maxY := st.ChatScroll.MaxY()
					curY := st.ChatScroll.Y()
					return !sessionChanged && maxY > awayThresholdPx && (maxY-curY) > awayThresholdPx
				})
				if !userAway {
					st.ChatScroll.ScrollTo(0, math.MaxFloat32)
				}
			}

			padRight := float32(20)
			if opts.HasTaskHud {
				// Keep a clear right gutter so the floating Task Radar pill never overlaps
				// right-aligned user message bubbles or action buttons.
				padRight = 72
			}
			myui.Column().
				Style(
					style.Padding(16, padRight, 20, 20),
					style.Gap(12),
					style.Width(style.Percent(100)),
				).
				Children(func() {
					if !hasVisibleContent {
						renderChatFeedEmptyState(p, s, st, opts.Repo, opts.ActiveRuntime)
						return
					}

					var lastTurnDuration int64
					for idx, entry := range entries {
						isTrailing := idx == len(entries)-1
						if entry.Group != nil {
							renderActivityGroup(p, s, st, opts, *entry.Group, isTrailing)
							continue
						}
						ev := *entry.Step
						if d, ok := opts.TurnDurations[ev.Seq]; ok && d > 0 {
							lastTurnDuration = d
						}
						renderChatFeedStep(p, s, st, opts, ev, lastTurnDuration, isTrailing)
					}

					if opts.ActiveChildConvID != "" && len(opts.ChildSteps) > 0 {
						renderSubagentTranscriptCard(p, s, st, opts.ActiveChildConvID, opts.ChildSteps)
					}

					// Live working/streaming indicator when agent turn is in progress (ChatFeed.tsx:457-473)
					if opts.Working && len(opts.Events) > 0 {
						myui.Row().
							Label("chat-working-indicator").
							Style(style.Align(style.Center), style.Gap(6), style.Padding(4, 6, 4, 6)).
							Children(func() {
								components.StatusDot(6, p.Water)
								myui.Text(locales.ChatThinkingStreamingResponse()).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(500),
									style.TextColor(p.Muted),
								)
							})
					}

					// Feed Footer: Batch Permission Bar + PlanCard + PermissionCard + InteractionCard
					if len(pendingPerms) > 0 || len(pendingInteractions) > 0 {
						renderChatFeedPromptFooter(p, s, st, opts.SessionID, pendingPerms, pendingInteractions, permFallback)
					}
				})
		})
	})
	sv.TrackScroll(st.ChatScroll).Style(
		style.Width(style.Percent(100)),
		style.Height(style.Percent(100)),
		style.Grow(1),
		style.MinHeight(0),
		style.Justify(func() style.Alignment {
			if s != nil && s.Rev != nil {
				_ = s.Rev.Get()
			}
			if st.rev != nil {
				_ = st.rev.Get()
			}
			if st.hasVisibleFeedContent() {
				return style.End
			}
			return style.Center
		}),
	)

			// Floating bottom-right "Jump to latest" pill shown whenever user scrolls up past 48px.
			myui.Dynamic(func() {
				maxY := st.ChatScroll.MaxY()
				curY := st.ChatScroll.Y()
				if maxY <= awayThresholdPx || (maxY-curY) <= awayThresholdPx {
					return
				}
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
									style.NoWrap(true),
								)
								components.Icon("moveDown", 11, p.Muted)
							})
					})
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

func renderChatFeedEmptyState(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry, activeRuntime string) {
	rtLabel := activeRuntime
	if rtLabel == "" {
		rtLabel = "Claude"
	}
	examples := []string{
		locales.ChatSummarizeThisRepositoryS(),
		locales.ChatReviewUncommittedGitChanges(),
		locales.ChatRunTheTestSuite(),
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
								style.NoWrap(true),
							)
						})
				})

			// 3 clickable starter example prompt buttons
			myui.Row().
				Label("chat-empty-examples").
				Style(style.Wrap(true), style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.Padding(4, 0, 0, 0)).
				Children(func() {
					for idx, ex := range examples {
						prompt := ex
						components.ActionButton(prompt, components.ButtonSecondary, p).
							Label(fmt.Sprintf("chat-empty-example-%d", idx)).
							Style(style.Height(26), style.PaddingX(10)).
							OnClick(func() {
								st.ChatDraft.Set(prompt)
								st.bump(s)
							})
					}
				})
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
				style.NoWrap(true),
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
		open = hasFailed || (trailing && opts.Working)
	}
	chev := "expand"
	if open {
		chev = "choose"
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	summary := group.SummaryLabel(zh)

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
						style.NoWrap(true),
					)
					if dur := FormatChatDurationLocale(group.DurationMs, zh); dur != "" {
						myui.Text(dur).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Faint),
							style.NoWrap(true),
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
	turnDurationMs int64,
	trailing bool,
) {
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage:
		renderChatUserBubble(p, s, st, opts.Repo, ev)

	case protocol.SessionEventTypeAssistantMessage:
		renderChatAssistantMessage(p, s, st, opts.Repo, ev, turnDurationMs, trailing && opts.Working)

	case protocol.SessionEventTypeAssistantThinking:
		renderThinkingBlock(p, s, st, opts, ev, opts.StepDurations[ev.Seq], false, trailing)

	case protocol.SessionEventTypeToolCall:
		ActivityWidgets(p, s, st, opts, ev, opts.StepDurations[ev.Seq], false)

	case protocol.SessionEventTypeContextCompacted:
		renderCompactedMarker(p, s, ev.Text)

	case protocol.SessionEventTypeMemoryRecalled:
		renderMemoryRecalledRow(p, s, ev.Text)

	case protocol.SessionEventTypeRunError:
		renderChatErrorBanner(p, ev)

	case protocol.SessionEventTypeHookNotice:
		renderMemoryRecalledRow(p, s, firstNonEmpty(ev.Text, locales.ChatHookNotice()))

	case protocol.SessionEventTypeLlmRetry:
		renderMemoryRecalledRow(p, s, firstNonEmpty(ev.Text, locales.ChatLlmRetry()))

	case protocol.SessionEventTypeRunEnd:
		if ev.IsFailure() {
			renderChatErrorBanner(p, ev)
		}
	}
}

func renderChatUserBubble(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry, ev protocol.SessionEvent) {
	parts := ExtractDraftParts(ev.Text)
	ts := formatChatEventClock(ev.Time)
	myui.Column().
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
									myui.Box().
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
													components.CompactIconButton("copy", locales.ChatCopy(), components.CompactToneDefault, p).
														Label(fmt.Sprintf("chat-user-att-copy-%d-%d", ev.Seq, aIdx)).
														OnClick(func() {
															_ = platform.ClipboardWriteImage(rawBytes)
														})
												})
										})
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
												style.NoWrap(true),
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
					if strings.TrimSpace(ev.Text) != "" {
						myui.Text(ev.Text).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(14),
							style.TextColor(p.Ink),
						)
					}
				})

			// Subtle MessageActionBar below user bubble: copy, retry, edit, timestamp
			myui.Row().
				Label(fmt.Sprintf("chat-msg-actions-%d", ev.Seq)).
				Style(style.Align(style.Center), style.Gap(4), style.PaddingX(4)).
				Children(func() {
					if ts != "" {
						myui.Text(ts).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
					}
					components.CompactIconButton("copy", locales.ChatCopy(), components.CompactToneDefault, p).
						Label(fmt.Sprintf("chat-copy-%d", ev.Seq)).
						OnClick(func() { platform.ClipboardWrite(ev.Text) })
					components.CompactIconButton("retry", locales.ChatRetry(), components.CompactToneDefault, p).
						Label(fmt.Sprintf("chat-retry-%d", ev.Seq)).
						OnClick(func() { st.sendSessionPromptRPC(s, repo, ev.Text) })
					components.CompactIconButton("edit", locales.CommonEdit(), components.CompactToneDefault, p).
						Label(fmt.Sprintf("chat-edit-%d", ev.Seq)).
						OnClick(func() {
							st.ChatDraft.Set(ev.Text)
							st.bump(s)
						})
				})
		})
}

// renderChatAssistantMessage renders borderless Markdown directly on p.Page (NO bordered card box, NO "助手" header)
// matching apps/mac/ui/workspace/chat/ChatFeed.tsx:629-658.
func renderChatAssistantMessage(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	ev protocol.SessionEvent,
	turnDurationMs int64,
	streaming bool,
) {
	ts := formatChatEventClock(ev.Time)
	myui.Column().
		Label(fmt.Sprintf("chat-assistant-msg-%d", ev.Seq)).
		Style(style.Width(style.Percent(100)), style.Padding(2, 4, 2, 4), style.Gap(4)).
		Children(func() {
			baseDir := ""
			if repo != nil {
				baseDir = repo.Path
			}
			rich.VvMarkdown(p, rich.VvMarkdownProps{
				Source:      ev.Text,
				Size:        rich.MarkdownSizeBase,
				BaseDir:     baseDir,
				Mentions:    true,
				Streaming:   streaming,
				AllowGenUI:  true,
				AllowWidget: true,
				Selectable:  true,
				Width:       640,
				Highlight:   widgets.ShikiHighlight,
				OnCodeCopy: func(code string) {
					platform.ClipboardWrite(code)
				},
				OnImageCopy: func(raw []byte) {
					_ = platform.ClipboardWriteImage(raw)
				},
				OnLinkPress: func(linkEv rich.VvLinkPressEvent) {
					if parsed, ok := rich.ParseFileURL(linkEv.URL); ok && repo != nil {
						rel := parsed.Path
						if repo.Path != "" {
							if r, err := filepath.Rel(repo.Path, parsed.Path); err == nil && !strings.HasPrefix(r, "..") {
								rel = r
							}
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

			if !streaming {
				zh := s != nil && s.Locale == protocol.LocaleZh
				myui.Row().
					Label(fmt.Sprintf("chat-msg-actions-%d", ev.Seq)).
					Style(style.Align(style.Center), style.Gap(4), style.Padding(2, 0, 0, 0)).
					Children(func() {
						components.CompactIconButton("copy", locales.ChatCopy(), components.CompactToneDefault, p).
							Label(fmt.Sprintf("chat-copy-%d", ev.Seq)).
							OnClick(func() { platform.ClipboardWrite(ev.Text) })
						components.CompactIconButton("reply", locales.ChatForwardToGeneral(), components.CompactToneDefault, p).
							Label(fmt.Sprintf("chat-forward-%d", ev.Seq)).
							OnClick(func() { st.forwardAssistantMessageRPC(s, ev.Text) })
						components.CompactIconButton("retry", locales.ChatRetry(), components.CompactToneDefault, p).
							Label(fmt.Sprintf("chat-retry-%d", ev.Seq)).
							OnClick(func() { st.sendSessionPromptRPC(s, repo, ev.Text) })
						if dur := FormatChatDurationLocale(turnDurationMs, zh); dur != "" {
							myui.Text(dur).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint))
						}
						if ts != "" {
							myui.Text(ts).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
						}
					})
			}
		})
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
		open = streaming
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
		dur := FormatChatDurationLocale(durationMs, zh)
		if zh {
			if dur != "" {
				heading = fmt.Sprintf("已深度思考（用时 %s）", dur)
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
							components.StatusDot(6, p.Water)
						} else {
							components.Icon("idea", 12, p.Muted)
						}
						myui.Text(heading).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
						components.Icon(chev, 10, p.Faint)
					})
				myui.Box().Style(style.Grow(1))
				if open && body != "" {
					components.CompactIconButton("copy", locales.ChatCopyThinking(), components.CompactToneDefault, p).
						Label(fmt.Sprintf("chat-thinking-copy-%d", ev.Seq)).
						OnClick(func() { platform.ClipboardWrite(body) })
				}
			})
			if open && body != "" {
				myui.Box().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(4, 6, 4, 12),
						style.MarginLeft(6),
						style.BorderWidth(0, 0, 0, 2),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Text(body).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FixedLineHeight(19.5),
							style.TextColor(p.Muted),
						).Selectable()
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
	verb := ToolOperationVerb(ev, pv, zh)
	headline := pv.Title
	if pv.Kind == ToolPreviewBash && pv.Description == "" && pv.Command != "" {
		headline = "$ " + projectsTruncateRunes(pv.Command, 64)
	}
	running := ev.Ok == nil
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
									style.NoWrap(true),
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
								myui.Text(projectsTruncateRunes(headline, 64)).Style(
									style.Font(headFont),
									style.FontSize(12),
									style.TextColor(headCol),
									style.NoWrap(true),
								)
							})

							// Parameter-aware right-side visual chips (compact, calm, high-signal)
							myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
								renderToolHeaderChips(p, pv, zh)
								// Only show step duration on noticeably slow tool calls (>=2s) to avoid visual clutter.
								if durationMs >= 2000 {
									if dur := FormatChatDuration(durationMs); dur != "" {
										myui.Text(dur).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint), style.NoWrap(true))
									}
								}
								if running {
									myui.Text(locales.ChatRunning()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Water), style.NoWrap(true))
								} else if denied {
									components.Icon("lock", 11.5, p.WarnInk)
									myui.Text(locales.ChatDenied()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.WarnInk), style.NoWrap(true))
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
				style.NoWrap(true),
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
			myui.Textf("+%d", pv.Added).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.OkInk), style.NoWrap(true))
		}
		if pv.Removed > 0 {
			myui.Textf("−%d", pv.Removed).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Berry), style.NoWrap(true))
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
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:  "bash",
						Code:      "$ " + pv.Command,
						FoldLines: 8,
						OnCopy: func(code string) {
							platform.ClipboardWrite(code)
						},
					})
				}
				if pv.Output != "" {
					bg, fg := p.Side, p.Muted
					if pv.Failed {
						bg, fg = p.BadSoft, p.Berry
					}
					myui.Box().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(8, 10, 8, 10),
							style.Radius(6),
							style.Background(bg),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(projectsTruncateRunes(strings.TrimRight(pv.Output, "\n"), 1200)).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11.5),
								style.FixedLineHeight(17),
								style.TextColor(fg),
							).Selectable()
						})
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
						Title: pv.FilePath,
						Mode:  widgets.DiffUnified,
						Lines: pv.DiffLines,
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
												style.NoWrap(true),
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
																style.NoWrap(true),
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
											style.NoWrap(true),
										)
										myui.Text(item.Domain).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoWrap(true),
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

			if (!hasRich || ShouldRenderPreviewFailureOutput(pv.Failed, hasRich, pv.Output) || (pv.Kind == ToolPreviewMCP || pv.Kind == ToolPreviewOther)) && pv.Output != "" {
				bg := p.Side
				fg := p.Muted
				if pv.Failed {
					bg = p.BadSoft
					fg = p.Berry
				}
				myui.Box().
					Style(style.Width(style.Percent(100)), style.Padding(8, 10, 8, 10), style.Radius(6), style.Background(bg)).
					Children(func() {
						myui.Text(projectsTruncateRunes(strings.TrimRight(pv.Output, "\n"), 700)).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.FixedLineHeight(16.5),
							style.TextColor(fg),
						).Selectable()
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
				style.NoWrap(true),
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
					components.StatusDot(7, p.Water)
					textCol = p.Ink
					weight = 500
				case "failed", "error":
					components.Icon("warn", 12, p.Berry)
					textCol = p.Berry
				default:
					components.StatusDot(6, p.LineStrong)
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
							myui.Text(item.Key+":").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint), style.NoWrap(true))
							myui.Text(projectsTruncateRunes(item.Value, 48)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Ink), style.Underline(true), style.NoWrap(true))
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
							myui.Text(item.Key+":").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint), style.NoWrap(true))
							myui.Text(projectsTruncateRunes(item.Value, 48)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Ink), style.NoWrap(true))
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

func renderChatFeedPromptFooter(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	pendingPerms []protocol.SessionPermissionRequest,
	pendingInteractions []protocol.SessionInteractionRequest,
	permFallback map[string]string,
) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
		if len(pendingPerms) > 1 {
			safe, _ := PartitionBatchPermissions(pendingPerms)
			myui.Row().
				Label("chat-permission-batch").
				Style(
					style.Width(style.Percent(100)),
					style.Padding(8, 12, 8, 12),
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
						myui.Textf("%s (%d)", locales.ChatPendingPermissions(), len(pendingPerms)).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
					})
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						if len(safe) > 0 {
							components.ActionButton(fmt.Sprintf("%s (%d)", locales.ChatAllowSafe(), len(safe)), components.ButtonPrimary, p).
								Label("chat-permission-allow-safe").
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									for _, perm := range safe {
										st.respondPermissionRPC(s, sessionID, perm.RequestId, protocol.SessionPermissionDecisionAllowOnce)
									}
								})
						}
						components.ActionButton(locales.ChatDenyAll(), components.ButtonGhost, p).
							Label("chat-permission-deny-all").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								for _, perm := range pendingPerms {
									st.respondPermissionRPC(s, sessionID, perm.RequestId, protocol.SessionPermissionDecisionDeny)
								}
							})
					})
				})
		}

		for _, perm := range pendingPerms {
			req := perm
			if req.Plan != nil && strings.TrimSpace(*req.Plan) != "" {
				PlanCard(p, s, st, sessionID, req, *req.Plan)
			} else {
				PromptCards(p, s, st, sessionID, &req, nil, permFallback[req.RequestId])
			}
		}

		for _, inter := range pendingInteractions {
			req := inter
			PromptCards(p, s, st, sessionID, nil, &req, "")
		}
	})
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
				Style(style.Width(style.Percent(100)), style.Padding(4, 4, 4, 4)).
				Children(func() {
					rich.VvMarkdown(p, rich.VvMarkdownProps{
						Source:      planMarkdown,
						Size:        rich.MarkdownSizeSm,
						Mentions:    true,
						AllowGenUI:  true,
						AllowWidget: true,
						Selectable:  true,
						Width:       580,
						Highlight:   widgets.ShikiHighlight,
						OnCodeCopy: func(code string) {
							platform.ClipboardWrite(code)
						},
					})
				})

			myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
				components.TextField(st.PlanRevisionInput, locales.ChatAskForRevisions(), p).
					Label("chat-plan-words-" + req.RequestId).
					Style(style.Grow(1))
				components.ActionButton(locales.ChatKeepPlanning(), components.ButtonSecondary, p).
					Label("chat-plan-keep-" + req.RequestId).
					OnClick(func() {
						st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionDeny)
						words := strings.TrimSpace(st.PlanRevisionInput.Get())
						st.PlanRevisionInput.Set("")
						if words != "" {
							st.mu.Lock()
							repo := st.activeRepoLocked()
							st.mu.Unlock()
							st.sendSessionPromptRPC(s, repo, words)
						}
					})
				components.ActionButton(locales.ChatApprovePlan(), components.ButtonPrimary, p).
					Label("chat-plan-approve-" + req.RequestId).
					OnClick(func() {
						st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionAllowOnce)
					})
			})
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
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				components.TagWithIcon("lock", riskLabel, riskTone, p)
				myui.Text(FormatPermissionScope(req.Tool, req.Summary, inputStr)).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
			})
			detail := firstNonEmpty(inputStr, fallbackText)
			if detail != "" {
				myui.Box().
					Style(style.Width(style.Percent(100)), style.Padding(8), style.Radius(6), style.Background(p.Side)).
					Children(func() {
						myui.Text(projectsTruncateRunes(detail, 320)).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Muted),
						)
					})
			}
			myui.Row().Style(style.Gap(6)).Children(func() {
				components.ActionButton(locales.ChatAllowOnce(), components.ButtonPrimary, p).
					Label("chat-perm-allow-once-" + req.RequestId).
					OnClick(func() {
						st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionAllowOnce)
					})
				components.ActionButton(locales.ChatAllowAlways(), components.ButtonSecondary, p).
					Label("chat-perm-allow-always-" + req.RequestId).
					OnClick(func() {
						st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionAllowAlways)
					})
				components.ActionButton(locales.ChatDeny(), components.ButtonDanger, p).
					Label("chat-perm-deny-" + req.RequestId).
					OnClick(func() {
						st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionDeny)
					})
			})
		})
}

func renderInteractionPromptCard(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	req protocol.SessionInteractionRequest,
) {
	st.mu.Lock()
	picked := make(map[string]bool)
	for id, ok := range st.InteractionChoices[req.RequestId] {
		if ok {
			picked[id] = true
		}
	}
	if len(picked) == 0 && !req.MultiSelect && len(req.Options) > 0 {
		picked[req.Options[0].Id] = true
	}
	st.mu.Unlock()

	header := locales.ChatQuestion()
	if req.Header != nil && *req.Header != "" {
		header = *req.Header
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
								st.toggleInteractionOption(s, req.RequestId, o.Id, req.MultiSelect)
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
							})
					}
				})
			}

			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				if req.AllowCustom || len(req.Options) == 0 {
					components.TextField(st.InteractionReplyInput, locales.ChatCustomAnswer(), p).
						Label("chat-interaction-input-" + req.RequestId).
						Style(style.Grow(1))
				} else {
					myui.Box().Style(style.Grow(1))
				}
				components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
					Label("chat-interaction-cancel-" + req.RequestId).
					OnClick(func() {
						st.respondInteractionRPC(s, sessionID, req.RequestId, "", true)
					})
				components.ActionButton(locales.ChatSubmit(), components.ButtonPrimary, p).
					Label("chat-interaction-submit-" + req.RequestId).
					OnClick(func() {
						st.submitInteractionResponse(s, sessionID, req, picked)
					})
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
					style.NoWrap(true),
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
						st.mu.Unlock()
						st.bump(s)
					})
			})

			for _, step := range steps {
				renderSwarmChildStepRow(p, step)
			}
		})
}

func renderChatErrorBanner(p components.Palette, ev protocol.SessionEvent) {
	kind := ClassifyChatError(ev.Text)
	badge := string(kind)
	if retrySecs, ok := ParseRetryAfterSeconds(ev.Text); ok {
		badge = fmt.Sprintf("%s · %ds", badge, retrySecs)
	}
	myui.Row().
		Label(fmt.Sprintf("chat-error-%d", ev.Seq)).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(8, 12, 8, 12),
			style.Gap(8),
			style.Align(style.Center),
			style.Radius(8),
			style.Background(p.BadSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Berry),
		).
		Children(func() {
			components.Tag(badge, components.TagToneBad, p)
			myui.Text(ev.Summary()).Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.TextColor(p.Berry),
			)
		})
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
				style.NoWrap(true),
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
