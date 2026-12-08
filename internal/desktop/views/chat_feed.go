package views

import (
	"fmt"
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
	ActiveChildConvID string
	ChildSteps        []protocol.SessionChildStep
	FollowTail        bool
	Working           bool
}

// ChatFeed renders the turn-grouped Agent conversation feed matching apps/mac/ui/workspace/chat/ChatFeed.tsx
// and ActivityWidgets.tsx: calm borderless assistant Markdown, left-ruled ThinkingBlock, folded ActivityGroup,
// concise Chinese-verb ToolCallCard, Batch Permission Bar, PlanCard, and PromptCards.
func ChatFeed(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatFeedOptions) {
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

	myui.Column().
		Label("chat-feed").
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Overflow(style.Clip)).
		Children(func() {
			components.ScrollContainer(p, func() {
				myui.Column().
					Style(style.Padding(16, 20, 20, 20), style.Gap(12), style.Width(style.Percent(100))).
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
			}).Style(style.Grow(1), style.MinHeight(0))
		})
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
					if dur := FormatChatDuration(group.DurationMs); dur != "" {
						myui.Text(dur).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(10.5),
							style.TextColor(p.Faint),
							style.NoWrap(true),
						)
					}
				})

			if open {
				myui.Column().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(2, 0, 2, 10),
						style.Gap(4),
						style.BorderWidth(0, 0, 0, 2),
						style.BorderColor(p.Line),
					).
					Children(func() {
						for idx, step := range group.Steps {
							ev := step
							var stepDur int64
							if idx+1 < len(group.Steps) && group.Steps[idx+1].Time >= ev.Time {
								stepDur = group.Steps[idx+1].Time - ev.Time
							}
							if ev.Type == protocol.SessionEventTypeAssistantThinking {
								renderThinkingBlock(p, s, ev, stepDur, true)
							} else {
								ActivityWidgets(p, s, st, opts.SessionID, opts.Repo, ev, opts.ExpandedKeys, opts.DeniedToolSeqs[ev.Seq], stepDur, true)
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
		renderThinkingBlock(p, s, ev, turnDurationMs, false)

	case protocol.SessionEventTypeToolCall:
		ActivityWidgets(p, s, st, opts.SessionID, opts.Repo, ev, opts.ExpandedKeys, opts.DeniedToolSeqs[ev.Seq], 0, false)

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
					if len(parts) > 0 {
						myui.Row().Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
							for _, part := range parts {
								renderInlinePartChip(p, part, nil)
							}
						})
					}
					myui.Text(ev.Text).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(14),
						style.TextColor(p.Ink),
					)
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
				Width:       640,
				Highlight:   widgets.ShikiHighlight,
				OnCodeCopy: func(code string) {
					platform.ClipboardWrite(code)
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
						if dur := FormatChatDuration(turnDurationMs); dur != "" {
							myui.Text(dur).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
						}
						if ts != "" {
							myui.Text(ts).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
						}
					})
			}
		})
}

// renderThinkingBlock renders the left-ruled ThinkingBlock matching ActivityWidgets.tsx:100-127
// (NO gray box, NO "63 chars", left border-l-2, idea icon, "思考", duration pill, copy button, muted text).
func renderThinkingBlock(p components.Palette, s *shell.Shell, ev protocol.SessionEvent, durationMs int64, embedded bool) {
	body := strings.TrimSpace(ev.Text)
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Gap(4),
	}
	if embedded {
		attrs = append(attrs, style.Padding(2, 4, 2, 8))
	} else {
		attrs = append(attrs, style.Padding(2, 0, 2, 10), style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Line))
	}

	myui.Column().
		Label(fmt.Sprintf("chat-thinking-%d", ev.Seq)).
		Style(attrs...).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				components.Icon("idea", 12, p.Muted)
				myui.Text(locales.ChatThinking()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.Muted),
					style.NoWrap(true),
				)
				myui.Box().Style(style.Grow(1))
				if dur := FormatChatDuration(durationMs); dur != "" {
					myui.Text(dur).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(10.5),
						style.TextColor(p.Faint),
						style.NoWrap(true),
					)
				}
				if body != "" {
					components.CompactIconButton("copy", locales.ChatCopyThinking(), components.CompactToneDefault, p).
						Label(fmt.Sprintf("chat-thinking-copy-%d", ev.Seq)).
						OnClick(func() { platform.ClipboardWrite(body) })
				}
			})
			if body != "" {
				myui.Text(body).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			}
		})
}

// ActivityWidgets renders a calm 1:1 ToolCallCard matching apps/mac/ui/workspace/chat/ActivityWidgets.tsx:241-350
// (short Chinese verb `读`/`改`/`写`/`搜`/`网`, monospace headline, +added/-removed, open-file/open-diff icons,
// NO English `[Bash]`/`[Edit]` badge boxes and NO green `[完成]` pill on every row).
func ActivityWidgets(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	repo *projectRepoEntry,
	ev protocol.SessionEvent,
	expandedKeys map[string]bool,
	denied bool,
	durationMs int64,
	embedded bool,
) {
	pv := BuildToolPreview(ev)
	key := fmt.Sprintf("tool:%d", ev.Seq)
	open, hasManual := expandedKeys[key]
	if !hasManual {
		open = pv.Failed && !denied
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
	case ToolPreviewMCP:
		iconName = "plug"
	case ToolPreviewSubagent:
		iconName = "agents"
	}

	zh := s != nil && s.Locale == protocol.LocaleZh
	verb := ToolOperationVerb(ev, pv, zh)
	headline := pv.Title
	if pv.Kind == ToolPreviewBash && pv.Command != "" {
		headline = "$ " + projectsTruncateRunes(pv.Command, 64)
	}
	running := ev.Ok == nil
	iconCol := p.Faint
	if denied {
		iconCol = p.WarnInk
	} else if running {
		iconCol = p.Water
	}

	outerAttrs := []style.Attr{style.Width(style.Percent(100)), style.Overflow(style.Clip)}
	if !embedded {
		outerAttrs = append(outerAttrs, style.Radius(8), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line))
	}

	myui.Column().
		Label(fmt.Sprintf("chat-tool-%d", ev.Seq)).
		Style(outerAttrs...).
		Children(func() {
			rowPad := style.Padding(4, 8, 4, 8)
			minH := style.MinHeight(32)
			if embedded {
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
								st.loadChildTranscriptRPC(s, sessionID, *ev.ThreadId)
							}
						}).
						Children(func() {
							if !embedded {
								components.Icon(chev, 10, p.Faint)
							}
							iconSize := float32(14)
							if embedded {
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
							headCol := p.Muted
							if pv.Failed {
								headCol = p.Faint
							}
							myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
								myui.Text(projectsTruncateRunes(headline, 60)).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(12),
									style.TextColor(headCol),
									style.NoWrap(true),
								)
							})

							// Quiet right-side metrics: +added -removed, exit code, duration, failed/denied indicator ONLY
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
								if pv.Kind == ToolPreviewEdit && (pv.Added > 0 || pv.Removed > 0) {
									if pv.Added > 0 {
										myui.Textf("+%d", pv.Added).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.OkInk))
									}
									if pv.Removed > 0 {
										myui.Textf("−%d", pv.Removed).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Berry))
									}
								}
								if dur := FormatChatDuration(durationMs); dur != "" {
									myui.Text(dur).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
								}
								if running {
									myui.Text(locales.ChatRunning()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Water))
								} else if denied {
									components.Icon("lock", 11.5, p.WarnInk)
									myui.Text(locales.ChatDenied()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.WarnInk))
								} else if pv.Failed {
									components.Icon("warn", 11.5, p.Faint)
								}
							})
						})

					// Adjacent open-file / open-diff / subagent transcript action icons
					if pv.FilePath != "" && repo != nil {
						fp := pv.FilePath
						components.CompactIconButton("file", locales.ChatOpenFile(), components.CompactToneDefault, p).
							Label(fmt.Sprintf("chat-tool-open-file-%d", ev.Seq)).
							OnClick(func() {
								st.openFileInPrimarySource(s, repo, fp)
							})
						if pv.Kind == ToolPreviewEdit {
							components.CompactIconButton("diff", locales.ChatOpenDiff(), components.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-tool-open-diff-%d", ev.Seq)).
								OnClick(func() {
									st.mu.Lock()
									repo.Layout.EnsureSession(repo.Path)
									repo.Layout.OpenCompanion(workspace.NewDiffPane(workspace.DiffSpec{Type: workspace.DiffUncommitted}, fp, repo.Name))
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
								st.loadChildTranscriptRPC(s, sessionID, tid)
							})
					}
				})

			if open {
				ToolPreviews(p, s, ev, pv)
			}
		})
}

// ToolPreviews renders the expanded body of an ActivityWidgets tool call (Bash command/output,
// Edit unified DiffView, Search/MCP/Read summary, and failure output).
func ToolPreviews(p components.Palette, s *shell.Shell, ev protocol.SessionEvent, pv ToolPreviewData) {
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
				if pv.Command != "" {
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language: "bash",
						Code:     "$ " + pv.Command,
						OnCopy: func(code string) {
							platform.ClipboardWrite(code)
						},
					})
				}
				if pv.Output != "" {
					myui.Box().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(8),
							style.Radius(6),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(projectsTruncateRunes(pv.Output, 600)).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.TextColor(p.Muted),
							)
						})
				}

			case ToolPreviewEdit:
				if pv.OldText != "" || pv.NewText != "" {
					hasRich = true
					widgets.DiffView(p, widgets.DiffViewOptions{
						Title: pv.FilePath,
						Mode:  widgets.DiffUnified,
						Lines: widgets.ComputeLineDiff(pv.OldText, pv.NewText),
					})
				}

			case ToolPreviewSearch:
				hasRich = true
				if pv.Subtitle != "" {
					myui.Text(locales.ChatPattern()+pv.Subtitle).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11.5),
						style.TextColor(p.Ink),
					)
				}
				if pv.Output != "" {
					myui.Text(projectsTruncateRunes(pv.Output, 400)).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11),
						style.TextColor(p.Muted),
					)
				}

			case ToolPreviewMCP:
				hasRich = true
				if pv.Subtitle != "" {
					myui.Text("MCP: "+pv.Subtitle).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11),
						style.TextColor(p.Muted),
					)
				}
				if ev.Input != nil && *ev.Input != "" {
					myui.Text(projectsTruncateRunes(*ev.Input, 300)).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11),
						style.TextColor(p.Ink),
					)
				}
			}

			if (!hasRich || ShouldRenderPreviewFailureOutput(pv.Failed, hasRich, pv.Output)) && pv.Output != "" {
				bg := p.Side
				fg := p.Muted
				if pv.Failed {
					bg = p.BadSoft
					fg = p.Berry
				}
				myui.Box().
					Style(style.Width(style.Percent(100)), style.Padding(8), style.Radius(6), style.Background(bg)).
					Children(func() {
						myui.Text(projectsTruncateRunes(pv.Output, 500)).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(fg),
						)
					})
			}
		})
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
