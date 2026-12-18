package chat

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// WelcomePromptsProps configures the empty conversation landing stage with readiness chips and starter cards.
type WelcomePromptsProps struct {
	RepoName     string
	Branch       string
	RuntimeLabel string
	RuntimeReady bool
	NoRepository bool
	StarterCards []StarterCard
	OnPickCard   func(prompt string)
	RenderExtra  func()
}

// WelcomePrompts renders the empty conversation landing stage with workspace/branch/model
// readiness chips and starter cards that wrap to fit the conversation pane.
func WelcomePrompts(p design.Palette, props WelcomePromptsProps) {
	myui.Column().
		Label("chat-empty").
		BaseStyle(welcomeRootStyle).
		Children(func() {
			myui.Box().
				BaseStyle(welcomeHeroBadge, style.Background(p.Side), style.BorderColor(p.Line)).
				Children(func() {
					design.Icon("chat", 20, p.Accent)
				})
			myui.Column().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
				design.Text(locales.ChatStartANewConversation(), design.RoleHeading, p)
				subtitle := locales.ChatAskTheWorkspaceAssistant()
				if props.NoRepository {
					subtitle = locales.ProjectsStartWithoutRepo()
				}
				design.Text(subtitle, design.RoleMuted, p)
			})
			myui.Row().
				Label("chat-empty-context").
				BaseStyle(welcomeContextRow).
				Children(func() {
					if props.RepoName != "" {
						renderContextChip(p, "folder", props.RepoName, true)
					}
					if props.Branch != "" {
						renderContextChip(p, "branch", props.Branch, true)
					}
					if !props.RuntimeReady {
						if props.RuntimeLabel != "" {
							renderContextChip(p, "terminal", props.RuntimeLabel, false)
						}
						return
					}
					myui.Row().
						BaseStyle(welcomeChipBase, style.Background(p.Side), style.BorderColor(p.Line)).
						Children(func() {
							design.StatusDot(6, p.Leaf)
							myui.Textf("%s · %s", props.RuntimeLabel, locales.CommonReady()).Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
						})
				})
			if len(props.StarterCards) > 0 {
				myui.Row().
					Label("chat-empty-examples").
					BaseStyle(welcomeGrid).
					Children(func() {
						for i, card := range props.StarterCards {
							renderStarterPromptCard(p, i, card, props.OnPickCard)
						}
					})
			}
			if props.RenderExtra != nil {
				props.RenderExtra()
			}
		})
}

// LoadingSkeleton renders a 3-bubble loading skeleton while initial session events load.
func LoadingSkeleton(p design.Palette, zh bool) {
	loadingLabel := design.PickLocale(zh, "正在加载对话记录…", "Loading conversation…")
	bar := func(wPct, h float32, col style.Color) {
		myui.Box().Style(style.Width(style.Percent(wPct)), style.Height(h), style.Radius(4), style.Background(col))
	}
	myui.Column().
		Label("chat-loading").
		Style(style.Width(style.Percent(100)), style.Padding(20, 4, 24, 4), style.Gap(16)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
				myui.Column().
					Label("chat-skeleton-bubble-1").
					Style(style.Width(style.Percent(44)), style.Padding(12), style.Gap(7), style.Radius(12), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
					Children(func() { bar(88, 10, p.Hover); bar(62, 10, p.Hover) })
			})
			myui.Column().
				Label("chat-skeleton-bubble-2").
				Style(style.Width(style.Percent(78)), style.Padding(12), style.Gap(8), style.Radius(12), style.Background(p.Side.Alpha(0.55)), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() { bar(32, 10, p.Hover); bar(96, 10, p.Hover); bar(84, 10, p.Hover); bar(52, 10, p.Hover) })
			myui.Column().
				Label("chat-skeleton-bubble-3").
				Style(style.Width(style.Percent(58)), style.Padding(12), style.Gap(8), style.Radius(12), style.Background(p.Side.Alpha(0.45)), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() { bar(90, 10, p.Hover); bar(68, 10, p.Hover) })
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center)).Children(func() {
				design.Text(loadingLabel, design.RoleMuted, p, style.TextColor(p.Faint))
			})
		})
}

// MessageBubbleProps configures a right-aligned user prompt bubble.
type MessageBubbleProps struct {
	Seq               int64
	TimeMs            int64
	Text              string
	Attachments       []AttachmentView
	Expanded          bool
	Copied            bool
	Zh                bool
	OnToggleFold      func()
	OnCopyText        func()
	OnCopyAttachment  func(idx int, att AttachmentView)
	OnOpenAttachment  func(idx int, att AttachmentView)
	OnBindAttachImage func(el myui.Element, att AttachmentView)
	OnOpenFile        func(path string)
	OnRetry           func()
	OnEdit            func()
}

// MessageBubble renders a refined user prompt bubble with crisp 1px p.Line border, inline chips,
// attachment thumbnails, and zero-shift hover action chrome.
func MessageBubble(p design.Palette, props MessageBubbleProps) myui.Element {
	parts := ExtractDraftParts(props.Text)
	ts := FormatEventClock(props.TimeMs)
	lines := strings.Split(props.Text, "\n")
	isLong := len(lines) > 8 || len([]rune(props.Text)) > 560
	shownText := props.Text
	if isLong && !props.Expanded {
		if len(lines) > 6 {
			shownText = strings.Join(lines[:6], "\n") + " …"
		} else {
			shownText = TruncateRunes(props.Text, 420)
		}
	}
	shownText, _, _ = PrepareSafeDisplayText(shownText, 0, true)

	actionsStyle := msgActionsChromeQuiet
	if props.Copied {
		actionsStyle = msgActionsChromeVisible
	}

	return myui.Column().
		Group().
		Label(fmt.Sprintf("chat-user-msg-%d", props.Seq)).
		Style(style.Width(style.Percent(100)), style.Align(style.End), style.Gap(4)).
		Children(func() {
			myui.Column().
				Style(style.MaxWidth(style.Percent(100)), style.MinWidth(0)).
				Children(func() {
					myui.Column().
						Style(style.MaxWidth(580), style.MinWidth(0), style.Padding(9, 14, 9, 14), style.Gap(5), style.Radius(12), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Hover(style.BorderColor(p.LineStrong))).
						Children(func() {
							renderMessageAttachments(p, props)
							renderMessageInlineParts(p, parts, props.OnOpenFile)
							if strings.TrimSpace(shownText) != "" {
								design.Text(shownText, design.RoleBody, p, style.LineHeight(1.68), style.LetterSpacing(0.25)).Selectable()
							}
							if isLong && props.OnToggleFold != nil {
								foldLbl := design.PickLocale(props.Zh, fmt.Sprintf("展开全文（共 %d 行）", len(lines)), fmt.Sprintf("Show more (%d lines)", len(lines)))
								if props.Expanded {
									foldLbl = design.PickLocale(props.Zh, "收起", "Show less")
								}
								myui.ButtonBase().
									Label(fmt.Sprintf("chat-user-fold-%d", props.Seq)).
									Style(style.Padding(2, 4, 0, 0), style.Cursor(style.CursorPointer), style.Align(style.Start)).
									OnClick(props.OnToggleFold).
									Children(func() {
										design.Text(foldLbl, design.RoleCaption, p, style.TextColor(p.Accent))
									})
							}
						})
				})

			myui.Row().
				Label(fmt.Sprintf("chat-msg-actions-%d", props.Seq)).
				Style(style.Height(22), style.Align(style.Center), style.Gap(4), style.PaddingX(4)).
				Children(func() {
					if ts != "" {
						myui.Text(ts).Style(design.FontMono(), style.FontSize(10), style.TextColor(p.Faint))
					}
					myui.Row().BaseStyle(actionsStyle).Children(func() {
						copyIcon, copyTone := "copy", design.CompactToneDefault
						if props.Copied {
							copyIcon, copyTone = "check", design.CompactToneAccent
						}
						if props.OnCopyText != nil {
							design.CompactIconButton(copyIcon, locales.ChatCopy(), copyTone, p).
								Label(fmt.Sprintf("chat-copy-%d", props.Seq)).
								OnClick(props.OnCopyText)
						}
						if props.OnRetry != nil {
							design.CompactIconButton("retry", locales.ChatRetry(), design.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-retry-%d", props.Seq)).
								OnClick(props.OnRetry)
						}
						if props.OnEdit != nil {
							design.CompactIconButton("edit", locales.CommonEdit(), design.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-edit-%d", props.Seq)).
								OnClick(props.OnEdit)
						}
					})
				})
		})
}

// StreamingReplyProps configures a borderless streaming assistant Markdown reply.
// Full content is rendered directly without 40-line cutoff or "Show all (xxx lines)" folding.
type StreamingReplyProps struct {
	Seq            int64
	TimeMs         int64
	Text           string
	TurnDurationMs int64
	Streaming      bool
	Copied         bool
	HasWorkspace   bool
	CanRetry       bool
	Zh             bool
	ShareLabel     string
	RenderMarkdown func(source string, streaming bool)
	OnCopy         func()
	OnForward      func()
	OnShare        func()
	OnRetry        func()
	OnRunShellCode func(code string)
	OnCompareDiff  func()
	OnOpenFile     func(path string)
}

// StreamingReply renders borderless Markdown directly on p.Page with code-block action pills
// and calm hover-revealed metadata/actions.
func StreamingReply(p design.Palette, props StreamingReplyProps) myui.Element {
	ts := FormatEventClock(props.TimeMs)
	actionsStyle := msgActionsChromeQuiet
	if props.Copied {
		actionsStyle = msgActionsChromeVisible
	}

	return myui.Column().
		Group().
		Label(fmt.Sprintf("chat-assistant-msg-%d", props.Seq)).
		Style(style.Width(style.Percent(100)), style.Padding(2, 4, 2, 4), style.Gap(4)).
		Children(func() {
			if props.RenderMarkdown != nil {
				props.RenderMarkdown(props.Text, props.Streaming)
			} else {
				renderSource, _, _ := PrepareSafeDisplayText(props.Text, 0, true)
				design.Text(renderSource, design.RoleBody, p, style.LineHeight(1.55)).Selectable()
			}
			if !props.Streaming {
				renderCodeBlockActions(p, props)
				copyIcon, copyTone := "copy", design.CompactToneDefault
				if props.Copied {
					copyIcon, copyTone = "check", design.CompactToneAccent
				}
				myui.Row().
					Label(fmt.Sprintf("chat-msg-actions-%d", props.Seq)).
					BaseStyle(actionsStyle).
					Style(style.Height(24), style.Padding(2, 0, 0, 0)).
					Children(func() {
						if props.OnCopy != nil {
							design.CompactIconButton(copyIcon, locales.ChatCopy(), copyTone, p).
								Label(fmt.Sprintf("chat-copy-%d", props.Seq)).
								OnClick(props.OnCopy)
						}
						if props.OnForward != nil {
							design.CompactIconButton("forward", locales.ChatForwardToGeneral(), design.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-forward-%d", props.Seq)).
								OnClick(props.OnForward)
						}
						if props.OnShare != nil {
							shareLbl := props.ShareLabel
							if shareLbl == "" {
								shareLbl = design.PickLocale(props.Zh, "分享卡片", "Share")
							}
							design.CompactIconButton("share", shareLbl, design.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-share-%d", props.Seq)).
								OnClick(props.OnShare)
						}
						if props.CanRetry && props.OnRetry != nil {
							design.CompactIconButton("retry", locales.ChatRetry(), design.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-retry-%d", props.Seq)).
								OnClick(props.OnRetry)
						}
						if dur := FormatDurationLocale(props.TurnDurationMs, props.Zh); dur != "" {
							design.Text(dur, design.RoleCaption, p)
						}
						if ts != "" {
							myui.Text(ts).Style(design.FontMono(), style.FontSize(10), style.TextColor(p.Faint))
						}
					})
			}
		})
}

// ThinkingBlockProps configures a single-line collapsible reasoning row.
// Never auto-expands while streaming and never snaps shut when finished.
type ThinkingBlockProps struct {
	Seq        int64
	Text       string
	DurationMs int64
	Streaming  bool
	Open       bool
	Copied     bool
	Zh         bool
	Spine      TreeSpineProps
	OnToggle   func()
	OnCopy     func(body string)
}

// ThinkingBlock renders a calm single-line reasoning toggle with optional left-ruled body when opened.
func ThinkingBlock(p design.Palette, props ThinkingBlockProps) {
	body := strings.TrimSpace(props.Text)
	var heading string
	if props.Streaming {
		heading = design.PickLocale(props.Zh, "正在深度思考...", "Thinking...")
	} else {
		dur := FormatThinkingDuration(props.DurationMs, props.Zh)
		if dur != "" {
			heading = design.PickLocale(props.Zh, fmt.Sprintf("已深度思考（%s）", dur), "Thought for "+dur)
		} else {
			heading = design.PickLocale(props.Zh, "已深度思考", "Thought")
		}
	}

	if props.Spine.Enabled {
		renderSpineThinkingBlock(p, props, heading, body)
		return
	}

	myui.Column().
		Label(fmt.Sprintf("chat-thinking-%d", props.Seq)).
		Style(style.Width(style.Percent(100)), style.Gap(4)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Padding(0, 6, 0, 4), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-thinking-toggle-%d", props.Seq)).
					Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(6), style.Padding(2, 6, 2, 4), style.Radius(5), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
					OnClick(func() {
						if props.OnToggle != nil {
							props.OnToggle()
						}
					}).
					Children(func() {
						iconCol := p.Muted
						if props.Streaming {
							iconCol = p.Water
						}
						design.Icon("idea", 12, iconCol)
						design.Text(heading, design.RoleMuted, p, style.SingleLine(true), style.Translate(0, -1))
					})
				myui.Box().Style(style.Grow(1))
				if props.Open && body != "" && props.OnCopy != nil {
					thinkIcon, thinkTone := "copy", design.CompactToneDefault
					if props.Copied {
						thinkIcon, thinkTone = "check", design.CompactToneAccent
					}
					design.CompactIconButton(thinkIcon, locales.ChatCopyThinking(), thinkTone, p).
						Label(fmt.Sprintf("chat-thinking-copy-%d", props.Seq)).
						OnClick(func() { props.OnCopy(body) })
				}
			})
			if props.Open && body != "" {
				myui.Column().
					Style(style.Width(style.Percent(100)), style.Padding(4, 6, 4, 12), style.Gap(4), style.MarginLeft(6), style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Line)).
					Children(func() {
						design.Text(body, design.RoleBody, p, style.TextColor(p.Muted), style.FixedLineHeight(19.5)).Selectable()
					})
			}
		})
}

// OptimisticUserBubbles renders in-flight or failed optimistic user bubbles at the tail of the feed.
func OptimisticUserBubbles(p design.Palette, msgs []OptimisticMessage, zh bool, onRetry, onDismiss func(OptimisticMessage)) {
	for _, msg := range msgs {
		m := msg
		borderCol, bgCol := p.Line, p.Side
		if m.Unconfirmed {
			borderCol, bgCol = p.WarnInk, p.WarnSoft
		} else if m.Failed {
			borderCol, bgCol = p.Berry, p.BadSoft
		}
		myui.Column().
			Label("chat-optimistic-msg-"+m.LocalID).
			Style(style.Width(style.Percent(100)), style.Align(style.End), style.Gap(4)).
			Children(func() {
				myui.Column().
					Style(style.MaxWidth(style.Percent(100)), style.MinWidth(0)).
					Children(func() {
						myui.Column().
							Style(style.MaxWidth(580), style.MinWidth(0), style.Padding(9, 14, 9, 14), style.Gap(5), style.Radius(12), style.Background(bgCol), style.BorderWidth(1), style.BorderColor(borderCol)).
							Children(func() {
								if strings.TrimSpace(m.Text) != "" {
									design.Text(m.Text, design.RoleBody, p, style.LineHeight(1.68), style.LetterSpacing(0.25))
								}
								myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
									if m.Unconfirmed {
										design.Text(design.PickLocale(zh, "结果待确认", "Delivery unconfirmed"), design.RoleCaption, p, style.TextColor(p.WarnInk))
										design.ActionButtonWithIcon("refresh", design.PickLocale(zh, "检查状态", "Check status"), design.ButtonSecondary, p).OnClick(func() {
											if onRetry != nil {
												onRetry(m)
											}
										})
									} else if m.Failed {
										design.Icon("warn", 11, p.Berry)
										errLabel := design.PickLocale(zh, "发送失败", "Send failed")
										if m.ErrMsg != "" {
											errLabel += " · " + TruncateRunes(m.ErrMsg, 40)
										}
										design.Text(errLabel, design.RoleCaption, p, style.TextColor(p.Berry))
										if onRetry != nil {
											design.ActionButtonWithIcon("retry", design.PickLocale(zh, "重发", "Retry"), design.ButtonSecondary, p).
												Label("chat-optimistic-retry-"+m.LocalID).
												Style(style.Height(22), style.PaddingX(8)).
												OnClick(func() { onRetry(m) })
										}
										if onDismiss != nil {
											design.CompactIconButton("close", locales.CommonDismiss(), design.CompactToneDefault, p).
												Label("chat-optimistic-dismiss-" + m.LocalID).
												OnClick(func() { onDismiss(m) })
										}
									} else {
										design.Icon("clock", 11, p.Faint)
										design.Text(design.PickLocale(zh, "发送中…", "Sending…"), design.RoleCaption, p)
									}
								})
							})
					})
			})
	}
}

// NoticeRow renders a quiet single-line memory/hook/retry notice in the feed.
func NoticeRow(p design.Palette, detail string) {
	label := locales.ChatMemoryRecalled()
	if strings.TrimSpace(detail) != "" {
		label = label + " · " + TruncateRunes(strings.TrimSpace(detail), 72)
	}
	myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Padding(2, 4, 2, 4)).Children(func() {
		design.Icon("memory", 12, p.Faint)
		design.Text(label, design.RoleMuted, p, style.TextColor(p.Faint))
	})
}

// PermissionResolvedRow renders a quiet resolved permission line in the feed.
func PermissionResolvedRow(p design.Palette, seq int64, approved bool, detail string, zh bool) {
	icon, col, status := "ticked", p.OkInk, design.PickLocale(zh, "已批准", "Approved")
	if !approved {
		icon, col, status = "cross", p.WarnInk, design.PickLocale(zh, "已拒绝", "Denied")
	}
	label := status
	if detail != "" {
		label = status + " · " + detail
	}
	myui.Row().Label(fmt.Sprintf("chat-perm-resolved-%d", seq)).Style(style.Align(style.Center), style.Gap(6), style.Padding(2, 4, 2, 4)).Children(func() {
		design.Icon(icon, 11.5, col)
		design.Text(label, design.RoleMuted, p, style.TextColor(p.Faint))
	})
}

// InteractionResolvedRow renders a quiet resolved question line in the feed.
func InteractionResolvedRow(p design.Palette, seq int64, accepted bool, choice string, zh bool) {
	icon, col, label := "ticked", p.OkInk, design.PickLocale(zh, "已回答", "Answered")
	if !accepted {
		icon, col, label = "cross", p.Faint, design.PickLocale(zh, "已取消提问", "Dismissed question")
	} else if choice != "" {
		label = design.PickLocale(zh, "已回答：", "Answered: ") + TruncateRunes(choice, 72)
	}
	myui.Row().Label(fmt.Sprintf("chat-interaction-resolved-%d", seq)).Style(style.Align(style.Center), style.Gap(6), style.Padding(2, 4, 2, 4)).Children(func() {
		design.Icon(icon, 11.5, col)
		design.Text(label, design.RoleMuted, p, style.TextColor(p.Faint))
	})
}

// ChildStepRow renders one step row inside a subagent or swarm member transcript.
func ChildStepRow(p design.Palette, step ChildStep) {
	myui.Column().
		Label(fmt.Sprintf("swarm-transcript-step-%d", step.StepIndex)).
		Style(style.Width(style.Percent(100)), style.Padding(7, 9, 7, 9), style.Gap(4), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Textf("#%d", step.StepIndex).Style(design.FontMono(), style.FontSize(10), style.TextColor(p.Faint))
					design.Text(step.Kind, design.RoleCaption, p, style.TextColor(p.Muted))
				})
				if step.HasTokens {
					myui.Textf("%s -> %s", design.FormatCompactTokens(step.InputTokens), design.FormatCompactTokens(step.OutputTokens)).Style(design.FontMono(), style.FontSize(10), style.TextColor(p.Faint))
				}
			})
			if step.Content != "" {
				design.Text(step.Content, design.RoleMuted, p, style.TextColor(p.Ink))
			}
			if step.Error != "" {
				design.Text(step.Error, design.RoleCode, p, style.TextColor(p.Berry))
			}
		})
}

// FollowUpListProps configures post-reply follow-up suggestion pills/cards.
type FollowUpListProps struct {
	Items    []NextStepSuggestion
	OnSelect func(NextStepSuggestion)
	Zh       bool
}

// FollowUpList renders contextual follow-up suggestion pills with intent icons and refined hover borders.
func FollowUpList(p design.Palette, props FollowUpListProps) {
	if len(props.Items) == 0 {
		return
	}
	myui.Row().
		Label("chat-next-steps").
		BaseStyle(followUpRowStyle).
		Children(func() {
			for idx, chip := range props.Items {
				c := chip
				icon := c.Icon
				if icon == "" {
					icon = "send"
				}
				btn := myui.ButtonBase().
					Label(fmt.Sprintf("chat-next-step-%d", idx)).
					BaseStyle(
						followUpPillBase,
						style.Background(p.Side),
						style.BorderColor(p.Line),
						style.Hover(style.BorderColor(p.LineStrong), style.Background(p.Hover)),
						style.FocusVisible(style.BorderColor(p.Focus)),
					).
					OnClick(func() {
						if props.OnSelect != nil {
							props.OnSelect(c)
						}
					})
				if c.Prompt != "" && c.Prompt != c.Label {
					btn.Tooltip(TruncateRunes(c.Prompt, 120))
				}
				btn.Children(func() {
					design.Icon(icon, 12, p.Accent)
					design.Text(c.Label, design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
				})
			}
		})
}

// InlinePartChip renders a `/skill`, `@file` (including `@folder/`), `#issue`, or `[[note]]` chip.
func InlinePartChip(p design.Palette, part DraftInlinePart, onRemove func()) {
	icon, bg, fg := "file", p.Side, p.Ink
	switch part.Kind {
	case "skill":
		icon, bg, fg = SkillIconFor(part.Label), p.Selected, p.Accent
	case "issue":
		icon, bg, fg = "issues", p.WarnSoft, p.WarnInk
	case "note":
		icon, bg, fg = "notes", p.OkSoft, p.OkInk
	case "file":
		if part.IsImage {
			icon = "media"
		}
	}
	chip := myui.Row().
		Style(style.Height(24), style.Padding(0, 6, 0, 8), style.Gap(5), style.Align(style.Center), style.Radius(6), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Line))
	if part.Path != "" {
		chip.Tooltip(part.Path)
	}
	chip.Children(func() {
		if part.Kind == "file" && !part.IsImage {
			design.FileIcon(strings.TrimRight(part.Label, "/"), part.IsDir, false, 12.5, p)
		} else {
			design.Icon(icon, 12, fg)
		}
		myui.Text(part.Label).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(fg), style.SingleLine(true))
		if onRemove != nil {
			myui.ButtonBase().
				Label("chat-remove-part-"+part.Key).
				Style(style.Cursor(style.CursorPointer), style.Padding(2), style.Radius(3), style.Hover(style.Background(p.Hover))).
				OnClick(onRemove).
				Children(func() { design.Icon("close", 10, p.Muted) })
		}
	})
}

// thinkingPoems is a curated set of brief, contemplative Tang/Song poetic lines
// shown quietly beside the live elapsed timer while the agent is thinking.
var thinkingPoems = [...]string{
	"问渠那得清如许，为有源头活水来",
	"山重水复疑无路，柳暗花明又一村",
	"不畏浮云遮望眼，自缘身在最高层",
	"纸上得来终觉浅，绝知此事要躬行",
	"行到水穷处，坐看云起时",
	"博观而约取，厚积而薄发",
	"操千曲而后晓声，观千剑而后识器",
	"欲穷千里目，更上一层楼",
	"千淘万漉虽辛苦，吹尽狂沙始到金",
	"长风破浪会有时，直挂云帆济沧海",
	"横看成岭侧成峰，远近高低各不同",
	"竹杖芒鞋轻胜马，一蓑烟雨任平生",
	"旧书不厌百回读，熟读深思子自知",
	"看似寻常最奇崛，成如容易却艰辛",
	"沉舟侧畔千帆过，病树前头万木春",
	"莫听穿林打叶声，何妨吟啸且徐行",
	"会当凌绝顶，一览众山小",
	"大鹏一日同风起，扶摇直上九万里",
	"删繁就简三秋树，领异标新二月花",
	"半亩方塘一鉴开，天光云影共徘徊",
	"云淡风轻近午天，傍花随柳过前川",
	"众里寻他千百度，蓦然回首，那人却在灯火阑珊处",
}

const thinkingPoemRotateSecs = 12

// ThinkingPoemFor picks a deterministic Tang/Song line for a thinking turn,
// rotating gently every 12 seconds on longer runs.
func ThinkingPoemFor(seedMs, elapsedSec int64) string {
	n := int64(len(thinkingPoems))
	if n == 0 {
		return ""
	}
	base := seedMs / 1000
	if base < 0 {
		base = -base
	}
	step := max(int64(0), elapsedSec) / thinkingPoemRotateSecs
	idx := (base + step) % n
	return thinkingPoems[idx]
}

// WorkingIndicator renders the active thinking line at the bottom of the feed:
// GPU sparkle sprite + rotating Tang/Song poetic line + live elapsed seconds (`Ns`).
func WorkingIndicator(p design.Palette, startedAtMs int64) {
	if startedAtMs <= 0 {
		startedAtMs = time.Now().UnixMilli()
	}

	myui.Row().
		Label("chat-working-indicator").
		Style(
			style.Width(style.Percent(100)),
			style.Align(style.Center),
			style.Gap(7),
			style.Padding(5, 6, 5, 4),
		).
		Children(func() {
			agentThinkingGlyph(ThinkingStars, true, p)
			myui.Box().
				Label("chat-working-live-meta").
				Style(style.Grow(1), style.MinWidth(80), style.Height(18), style.Overflow(style.Clip)).
				Draw(func(pt *myui.Painter, r myui.Rect) {
					elapsedMs := max(int64(0), time.Now().UnixMilli()-startedAtMs)
					elapsedSec := elapsedMs / 1000
					clockStr := FormatDuration(elapsedMs)
					poem := ThinkingPoemFor(startedAtMs, elapsedSec)

					clockStyle := style.Of(append(design.TextAttrs(design.RoleCode, p), style.FontSize(11), style.FontFeatures("tnum"))...)
					clockLayout := pt.ShapeText(clockStr, clockStyle, 0)
					clockW := float32(0)
					if clockStr != "" {
						clockW = clockLayout.Width + 10
					}

					clockX := r.X
					if poem != "" {
						poemStyle := style.Of(append(design.TextAttrs(design.RoleCaption, p), style.FontSize(12))...)
						poemLayout := pt.ShapeText(poem, poemStyle, 0)
						py := r.Y + (r.H-poemLayout.Height)*0.5
						maxPoemW := r.W - clockW
						if maxPoemW > 20 {
							drawW := min(poemLayout.Width, maxPoemW)
							pt.Clip(myui.Rect{X: r.X, Y: r.Y, W: drawW, H: r.H}, 0, func() {
								pt.Text(poemLayout, r.X, py, p.Muted)
							})
							clockX = r.X + drawW + 8
						}
					}
					if clockStr != "" {
						cy := r.Y + (r.H-clockLayout.Height)*0.5
						pt.Text(clockLayout, clockX, cy, p.Faint)
					}

					if !design.MotionDisabled() {
						pt.RepaintAfter(time.Second)
					}
				})
		})
}
