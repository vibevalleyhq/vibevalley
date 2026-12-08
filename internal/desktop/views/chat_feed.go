package views

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

// ChatFeedOptions configures the turn-grouped streaming Agent ChatFeed renderer.
type ChatFeedOptions struct {
	SessionID         string
	Repo              *projectRepoEntry
	Events            []protocol.SessionEvent
	ResolvedRequests  map[string]bool
	ExpandedKeys      map[string]bool
	DeniedToolSeqs    map[int64]bool
	TurnDurations     map[int64]int64
	ActiveChildConvID string
	ChildSteps        []protocol.SessionChildStep
	FollowTail        bool
}

// ChatFeed renders the turn-grouped Agent conversation feed (user bubbles, streaming Markdown
// assistant messages, collapsible thinking accordions, rich ActivityWidgets / ToolPreviews,
// PlanCard, PromptCards, subagent child transcripts, and jump-to-bottom control).
func ChatFeed(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatFeedOptions) {
	myui.Column().
		Label("chat-feed").
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Overflow(style.Clip)).
		Children(func() {
			components.ScrollContainer(p, func() {
				myui.Column().
					Style(style.Padding(16, 20, 16, 20), style.Gap(10), style.Width(style.Percent(100))).
					Children(func() {
						if len(opts.Events) == 0 {
							renderChatFeedEmptyState(p, s, opts.Repo)
							return
						}

						var lastTurnDuration int64
						for _, ev := range opts.Events {
							e := ev
							if d, ok := opts.TurnDurations[e.Seq]; ok && d > 0 {
								lastTurnDuration = d
							}
							renderChatFeedItem(p, s, st, opts, e, lastTurnDuration)
						}

						if opts.ActiveChildConvID != "" && len(opts.ChildSteps) > 0 {
							renderSubagentTranscriptCard(p, s, st, opts.ActiveChildConvID, opts.ChildSteps)
						}
					})
			}).Style(style.Grow(1), style.MinHeight(0))

			// Jump-to-bottom / follow-tail pill when conversation has events
			if len(opts.Events) > 0 {
				myui.Row().
					Style(
						style.NoShrink(true),
						style.Padding(4, 16, 4, 16),
						style.Justify(style.End),
						style.Align(style.Center),
						style.Gap(8),
						style.Background(p.Page),
					).
					Children(func() {
						label := s.L("回到底部", "Jump to bottom")
						if opts.FollowTail {
							label = s.L("自动跟随最新消息", "Following latest")
						}
						components.ActionButtonWithIcon("chevronDown", label, components.ButtonGhost, p).
							Label("chat-jump-bottom").
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(func() {
								st.mu.Lock()
								st.ChatFollowTail = !st.ChatFollowTail
								st.mu.Unlock()
								st.bump(s)
							})
					})
			}
		})
}

func renderChatFeedEmptyState(p components.Palette, s *shell.Shell, repo *projectRepoEntry) {
	title := s.L("工作区会话", "Workspace Session")
	if repo != nil {
		title = fmt.Sprintf("%s · %s", repo.Name, repo.Branch)
	}
	myui.Column().
		Label("chat-feed-empty").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(24),
			style.Gap(8),
			style.Align(style.Center),
			style.Radius(10),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.Icon("chat", 20, p.Muted)
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13.5),
				style.FontWeight(500),
				style.TextColor(p.Ink),
			)
			myui.Text(s.L("当前会话尚无执行记录。在下方输入指令、输入 / 使用命令、@ 引用文件、# 引用工单或笔记，或切换「终端」运行真实 Shell。", "No session events yet. Send a prompt below, type / for commands, @ for files, # for issues/notes, or switch to Terminal.")).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(400),
				style.TextColor(p.Muted),
			)
		})
}

func renderChatFeedItem(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	turnDurationMs int64,
) {
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage:
		renderChatUserBubble(p, ev)

	case protocol.SessionEventTypeAssistantMessage:
		renderChatAssistantBubble(p, s, ev, turnDurationMs)

	case protocol.SessionEventTypeAssistantThinking:
		renderChatThinkingAccordion(p, s, st, ev, opts.ExpandedKeys)

	case protocol.SessionEventTypeToolCall:
		ActivityWidgets(p, s, st, opts.SessionID, ev, opts.ExpandedKeys, opts.DeniedToolSeqs[ev.Seq])

	case protocol.SessionEventTypePermissionRequest:
		if ev.Permission == nil || opts.ResolvedRequests[ev.Permission.RequestId] {
			return
		}
		if ev.Permission.Plan != nil && strings.TrimSpace(*ev.Permission.Plan) != "" {
			PlanCard(p, s, st, opts.SessionID, *ev.Permission, *ev.Permission.Plan)
		} else {
			PromptCards(p, s, st, opts.SessionID, ev.Permission, nil, ev.Text)
		}

	case protocol.SessionEventTypeInteractionRequest:
		if ev.Interaction == nil || opts.ResolvedRequests[ev.Interaction.RequestId] {
			return
		}
		PromptCards(p, s, st, opts.SessionID, nil, ev.Interaction, ev.Text)

	case protocol.SessionEventTypeRunError:
		renderChatErrorBanner(p, s, ev)

	case protocol.SessionEventTypeContextCompacted:
		renderChatNoticePill(p, "collapse", s.L("上下文已压缩", "Context compacted"), ev.Text)

	case protocol.SessionEventTypeMemoryRecalled:
		renderChatNoticePill(p, "notes", s.L("已召回记忆", "Memory recalled"), ev.Text)

	case protocol.SessionEventTypeHookNotice:
		renderChatNoticePill(p, "info", s.L("Hook 通知", "Hook notice"), ev.Text)

	case protocol.SessionEventTypeLlmRetry:
		renderChatNoticePill(p, "retry", s.L("模型重试", "LLM retry"), ev.Text)

	case protocol.SessionEventTypeRunStart, protocol.SessionEventTypeRunEnd, protocol.SessionEventTypeLlmUsage,
		protocol.SessionEventTypePermissionResolved, protocol.SessionEventTypeInteractionResolved, protocol.SessionEventTypeToolResult:
		// Compact status markers only if informative; usage is aggregated in TelemetryPopover.
		if ev.Type == protocol.SessionEventTypeRunEnd && ev.IsFailure() {
			renderChatErrorBanner(p, s, ev)
		}
	}
}

func renderChatUserBubble(p components.Palette, ev protocol.SessionEvent) {
	parts := ExtractDraftParts(ev.Text)
	ts := formatChatEventClock(ev.Time)
	myui.Row().
		Label(fmt.Sprintf("chat-user-msg-%d", ev.Seq)).
		Style(style.Width(style.Percent(100)), style.Justify(style.End)).
		Children(func() {
			myui.Column().
				Style(
					style.MaxWidth(580),
					style.Padding(10, 14, 10, 14),
					style.Gap(6),
					style.Radius(10),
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
						style.FontSize(13),
						style.TextColor(p.Ink),
					)
					if ts != "" {
						myui.Row().Style(style.Justify(style.End)).Children(func() {
							myui.Text(ts).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(10),
								style.TextColor(p.Faint),
							)
						})
					}
				})
		})
}

func renderChatAssistantBubble(p components.Palette, s *shell.Shell, ev protocol.SessionEvent, turnDurationMs int64) {
	myui.Column().
		Label(fmt.Sprintf("chat-assistant-msg-%d", ev.Seq)).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 14, 12, 14),
			style.Gap(8),
			style.Radius(10),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					components.Icon("agents", 13, p.Accent)
					myui.Text(s.L("助手", "Assistant")).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11.5),
						style.FontWeight(500),
						style.TextColor(p.Muted),
					)
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					if dur := FormatChatDuration(turnDurationMs); dur != "" {
						myui.Text(dur).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(10),
							style.TextColor(p.Faint),
						)
					}
					if ts := formatChatEventClock(ev.Time); ts != "" {
						myui.Text(ts).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(10),
							style.TextColor(p.Faint),
						)
					}
				})
			})

			widgets.MarkdownView(p, widgets.MarkdownViewOptions{
				Source:    ev.Text,
				Highlight: widgets.ShikiHighlight,
				Width:     620,
				OnCopy: func(code string) {
					platform.ClipboardWrite(code)
				},
			})
		})
}

func renderChatThinkingAccordion(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	ev protocol.SessionEvent,
	expandedKeys map[string]bool,
) {
	key := fmt.Sprintf("think:%d", ev.Seq)
	open := expandedKeys[key]
	chev := "chevronRight"
	if open {
		chev = "chevronDown"
	}
	myui.Column().
		Label(fmt.Sprintf("chat-thinking-%d", ev.Seq)).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.ButtonBase().
				Label(fmt.Sprintf("chat-thinking-toggle-%d", ev.Seq)).
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Padding(7, 10, 7, 10),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					st.toggleChatExpandedKey(s, key)
				}).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						components.Icon(chev, 11.5, p.Faint)
						components.Icon("info", 12, p.Muted)
						myui.Text(s.L("思考过程", "Thinking")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.FontWeight(500),
							style.TextColor(p.Muted),
						)
					})
					myui.Text(fmt.Sprintf("%d chars", len([]rune(ev.Text)))).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(10),
						style.TextColor(p.Faint),
					)
				})

			if open {
				myui.Box().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(8, 12, 10, 12),
						style.BorderWidth(1, 0, 0, 0),
						style.BorderColor(p.Line),
						style.Background(p.Page),
					).
					Children(func() {
						myui.Text(ev.Text).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
					})
			}
		})
}

// ActivityWidgets renders rich collapsible tool call activity cards for Bash, Read, Edit/Diff,
// Search, Web, MCP, and clickable Subagent child transcripts.
func ActivityWidgets(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	ev protocol.SessionEvent,
	expandedKeys map[string]bool,
	denied bool,
) {
	pv := BuildToolPreview(ev)
	key := fmt.Sprintf("tool:%d", ev.Seq)
	open := expandedKeys[key]
	chev := "chevronRight"
	if open {
		chev = "chevronDown"
	}

	iconName := "terminal"
	badgeLabel := pv.ToolName
	switch pv.Kind {
	case ToolPreviewBash:
		iconName = "terminal"
		badgeLabel = "Bash"
	case ToolPreviewRead:
		iconName = "file"
		badgeLabel = "Read"
	case ToolPreviewEdit:
		iconName = "diff"
		badgeLabel = "Edit"
	case ToolPreviewSearch:
		iconName = "search"
		badgeLabel = "Search"
	case ToolPreviewWeb:
		iconName = "web"
		badgeLabel = "Web"
	case ToolPreviewMCP:
		iconName = "plug"
		badgeLabel = "MCP"
	case ToolPreviewSubagent:
		iconName = "agents"
		badgeLabel = "Subagent"
	}

	statusText := s.L("完成", "ok")
	statusTone := components.TagToneOk
	if denied {
		statusText = s.L("已拒绝", "denied")
		statusTone = components.TagToneWait
	} else if pv.Failed {
		statusText = s.L("失败", "error")
		statusTone = components.TagToneBad
	} else if ev.Ok == nil {
		statusText = s.L("运行中", "running")
		statusTone = components.TagToneInfo
	}

	myui.Column().
		Label(fmt.Sprintf("chat-tool-card-%d", ev.Seq)).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.ButtonBase().
				Label(fmt.Sprintf("chat-tool-toggle-%d", ev.Seq)).
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Padding(7, 10, 7, 10),
					style.Gap(7),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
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
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(6), style.Overflow(style.Clip)).Children(func() {
						components.Icon(chev, 11, p.Faint)
						components.Icon(iconName, 12.5, p.Accent)
						components.PillBadge(badgeLabel, p)
						myui.Text(projectsTruncateRunes(pv.Title, 56)).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11.5),
							style.FontWeight(500),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
						if pv.Kind == ToolPreviewEdit && (pv.Added > 0 || pv.Removed > 0) {
							myui.Text(fmt.Sprintf("+%d -%d", pv.Added, pv.Removed)).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(10.5),
								style.TextColor(p.OkInk),
								style.NoWrap(true),
							)
						}
					})
					myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
						if pv.Kind == ToolPreviewSubagent && ev.ThreadId != nil && *ev.ThreadId != "" {
							components.ActionButton(s.L("子代理记录", "Transcript"), components.ButtonGhost, p).
								Label(fmt.Sprintf("chat-subagent-open-%d", ev.Seq)).
								Style(style.Height(20), style.PaddingX(6)).
								OnClick(func() {
									st.loadChildTranscriptRPC(s, sessionID, *ev.ThreadId)
								})
						}
						components.Tag(statusText, statusTone, p)
					})
				})

			if open {
				ToolPreviews(p, s, ev, pv)
			}
		})
}

// ToolPreviews renders the expanded body of an ActivityWidgets tool call (Bash command/output,
// Edit unified DiffView, Read/Search/MCP summary, or Subagent prompt).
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
					myui.Text(s.L("匹配表达式: ", "Pattern: ")+pv.Subtitle).Style(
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
					myui.Text("MCP Server: "+pv.Subtitle).Style(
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

// PlanCard renders an interactive plan-mode proposal card with Markdown preview, revision notes
// input, Keep Planning action, and Approve Plan action wired to `session.respondPermission`.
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
				components.Tag(s.L("执行方案", "Proposed Plan"), components.TagToneWait, p)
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
				Style(
					style.Width(style.Percent(100)),
					style.Padding(10),
					style.Radius(8),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					widgets.MarkdownView(p, widgets.MarkdownViewOptions{
						Source:    planMarkdown,
						Highlight: widgets.ShikiHighlight,
						Width:     580,
					})
				})

			myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
				components.TextField(st.PlanRevisionInput, s.L("输入修改意见并继续规划...", "Ask for revisions..."), p).
					Label("chat-plan-words-"+req.RequestId).
					Style(style.Grow(1))
				components.ActionButton(s.L("继续规划", "Keep Planning"), components.ButtonSecondary, p).
					Label("chat-plan-keep-"+req.RequestId).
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
				components.ActionButton(s.L("批准执行", "Approve Plan"), components.ButtonPrimary, p).
					Label("chat-plan-approve-"+req.RequestId).
					OnClick(func() {
						st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionAllowOnce)
					})
			})
		})
}

// PromptCards renders interactive Permission Approval cards (`session.respondPermission`)
// and Ask-User Interaction cards (`session.respondInteraction`).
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
	bgCol := p.WarnSoft
	riskTone := components.TagToneWait
	riskLabel := s.L("权限确认", "Permission")
	if risk == "high" {
		borderCol = p.Berry
		bgCol = p.BadSoft
		riskTone = components.TagToneBad
		riskLabel = s.L("高风险权限", "High Risk")
	}

	myui.Column().
		Label("chat-permission-"+req.RequestId).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12),
			style.Gap(8),
			style.Radius(10),
			style.Background(bgCol),
			style.BorderWidth(1),
			style.BorderColor(borderCol),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				components.Tag(riskLabel, riskTone, p)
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
					Style(style.Width(style.Percent(100)), style.Padding(8), style.Radius(6), style.Background(p.Page)).
					Children(func() {
						myui.Text(projectsTruncateRunes(detail, 320)).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Muted),
						)
					})
			}
			myui.Row().Style(style.Gap(6)).Children(func() {
				components.ActionButton(s.L("允许一次", "Allow Once"), components.ButtonPrimary, p).
					Label("chat-perm-allow-once-"+req.RequestId).
					OnClick(func() {
						st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionAllowOnce)
					})
				components.ActionButton(s.L("始终允许", "Allow Always"), components.ButtonSecondary, p).
					Label("chat-perm-allow-always-"+req.RequestId).
					OnClick(func() {
						st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionAllowAlways)
					})
				components.ActionButton(s.L("拒绝", "Deny"), components.ButtonDanger, p).
					Label("chat-perm-deny-"+req.RequestId).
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

	header := s.L("等待确认", "Question")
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
			style.BorderColor(p.Accent),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				components.Tag(header, components.TagToneInfo, p)
				if req.MultiSelect {
					myui.Text(s.L("可多选", "Multi-select")).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Faint),
					)
				}
			})

			myui.Text(req.Question).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(500),
				style.TextColor(p.Ink),
			)

			if len(req.Options) > 0 {
				myui.Column().Style(style.Gap(5), style.Width(style.Percent(100))).Children(func() {
					for _, opt := range req.Options {
						o := opt
						chosen := picked[o.Id]
						bg := p.Page
						border := p.Line
						icon := "circle"
						iconCol := p.Muted
						if chosen {
							bg = p.OkSoft
							border = p.Accent
							icon = "check"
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
								myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
									components.Icon(icon, 12, iconCol)
									myui.Text(o.Label).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12.5),
										style.FontWeight(500),
										style.TextColor(p.Ink),
									)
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
					components.TextField(st.InteractionReplyInput, s.L("输入自定义回复...", "Custom answer..."), p).
						Label("chat-interaction-input-"+req.RequestId).
						Style(style.Grow(1))
				} else {
					myui.Box().Style(style.Grow(1))
				}
				components.ActionButton(s.L("取消", "Cancel"), components.ButtonGhost, p).
					Label("chat-interaction-cancel-"+req.RequestId).
					OnClick(func() {
						st.respondInteractionRPC(s, sessionID, req.RequestId, "", true)
					})
				components.ActionButton(s.L("提交", "Submit"), components.ButtonPrimary, p).
					Label("chat-interaction-submit-"+req.RequestId).
					OnClick(func() {
						st.submitInteractionResponse(s, sessionID, req, picked)
					})
			})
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
					myui.Text(s.L("子代理执行记录: ", "Subagent Transcript: ")+convID).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11.5),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
				})
				components.CompactIconButton("close", s.L("关闭", "Close"), components.CompactToneDefault, p).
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

func renderChatErrorBanner(p components.Palette, s *shell.Shell, ev protocol.SessionEvent) {
	kind := ClassifyChatError(ev.Text)
	badge := string(kind)
	if retrySecs, ok := ParseRetryAfterSeconds(ev.Text); ok {
		badge = fmt.Sprintf("%s · %ds", badge, retrySecs)
	}
	myui.Row().
		Label(fmt.Sprintf("chat-error-%d", ev.Seq)).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10, 12, 10, 12),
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

func renderChatNoticePill(p components.Palette, icon, title, detail string) {
	myui.Row().
		Style(
			style.Width(style.Percent(100)),
			style.Padding(6, 10, 6, 10),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.Icon(icon, 12, p.Muted)
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.FontWeight(500),
				style.TextColor(p.Muted),
				style.NoWrap(true),
			)
			if strings.TrimSpace(detail) != "" {
				myui.Text(projectsTruncateRunes(detail, 80)).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
			}
		})
}

func renderInlinePartChip(p components.Palette, part DraftInlinePart, onRemove func()) {
	icon := "file"
	bg := p.Side
	fg := p.Ink
	switch part.Kind {
	case "skill":
		icon = SkillIconFor(part.Label)
		bg = p.OkSoft
		fg = p.OkInk
	case "issue":
		icon = "board"
		bg = p.WarnSoft
		fg = p.WarnInk
	case "note":
		icon = "notes"
		bg = p.Selected
	case "file":
		if part.IsImage {
			icon = "media"
		}
	}
	myui.Row().
		Style(
			style.Padding(2, 7, 2, 7),
			style.Gap(4),
			style.Align(style.Center),
			style.Radius(5),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.Icon(icon, 11, fg)
			myui.Text(part.Label).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(10.5),
				style.TextColor(fg),
				style.NoWrap(true),
			)
			if onRemove != nil {
				myui.ButtonBase().
					Label("chat-remove-part-"+part.Key).
					Style(style.Cursor(style.CursorPointer), style.Padding(1)).
					OnClick(onRemove).
					Children(func() {
						components.Icon("close", 9.5, p.Faint)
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
