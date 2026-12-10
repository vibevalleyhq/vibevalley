package chat

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// EmptyStateProps configures the empty conversation landing card.
type EmptyStateProps struct {
	RepoName     string
	Branch       string
	RuntimeLabel string
	StarterCards []StarterCard
	OnPickCard   func(prompt string)
	RenderExtra  func()
}

// EmptyState renders the empty conversation welcome screen with workspace context chips and starter cards.
func EmptyState(p design.Palette, props EmptyStateProps) {
	rtLabel := props.RuntimeLabel
	if rtLabel == "" {
		rtLabel = "Claude"
	}
	myui.Column().
		Label("chat-empty").
		Style(style.Width(style.Percent(100)), style.Padding(48, 24, 48, 24), style.Gap(12), style.Align(style.Center), style.Justify(style.Center)).
		Children(func() {
			design.Icon("chat", 24, p.Faint)
			myui.Column().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
				myui.Text(locales.ChatStartANewConversation()).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(600), style.TextColor(p.Ink))
				myui.Text(locales.ChatAskTheWorkspaceAssistant()).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
			})
			myui.Row().
				Label("chat-empty-context").
				Style(style.Wrap(true), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).
				Children(func() {
					if props.RepoName != "" {
						renderContextChip(p, "folder", props.RepoName, true)
					}
					if props.Branch != "" {
						renderContextChip(p, "branch", props.Branch, true)
					}
					myui.Row().
						Style(style.Padding(3, 8, 3, 8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
						Children(func() {
							design.StatusDot(6, p.Leaf)
							myui.Textf("%s · %s", rtLabel, locales.CommonReady()).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
						})
				})
			if len(props.StarterCards) > 0 {
				myui.Row().
					Label("chat-empty-examples").
					Style(style.Wrap(true), style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.Padding(4, 0, 0, 0)).
					Children(func() {
						for idx, card := range props.StarterCards {
							c := card
							design.ActionButtonWithIcon(c.Icon, c.Title, design.ButtonSecondary, p).
								Label(fmt.Sprintf("chat-empty-example-%d", idx)).
								Style(style.Height(28), style.PaddingX(10)).
								OnClick(func() {
									if props.OnPickCard != nil {
										props.OnPickCard(c.Prompt)
									}
								})
						}
					})
			}
			if props.RenderExtra != nil {
				props.RenderExtra()
			}
		})
}

func renderContextChip(p design.Palette, icon, text string, mono bool) {
	fam := design.DefaultTypography.Sans
	if mono {
		fam = design.DefaultTypography.Mono
	}
	myui.Row().
		Style(style.Padding(3, 8, 3, 8), style.Gap(5), style.Align(style.Center), style.Radius(6), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() {
			design.Icon(icon, 11, p.Muted)
			myui.Text(text).Style(style.Font(fam), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
		})
}

// LoadingSkeleton renders a 3-bubble loading skeleton while initial session events load.
func LoadingSkeleton(p design.Palette, zh bool) {
	loadingLabel := pickLoc(zh, "正在加载对话记录…", "Loading conversation…")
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
				myui.Text(loadingLabel).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Faint))
			})
		})
}

// UserBubbleProps configures a right-aligned user prompt bubble.
type UserBubbleProps struct {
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
	OnBindAttachImage func(el myui.Element, att AttachmentView)
	OnRetry           func()
	OnEdit            func()
}

// UserBubble renders a user prompt bubble and returns its root element for turn-anchor/selection binding.
func UserBubble(p design.Palette, props UserBubbleProps) myui.Element {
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

	return myui.Column().
		Label(fmt.Sprintf("chat-user-msg-%d", props.Seq)).
		Style(style.Width(style.Percent(100)), style.Align(style.End), style.Gap(4)).
		Children(func() {
			myui.Column().
				Style(style.MaxWidth(style.Percent(100)), style.MinWidth(0)).
				Children(func() {
					myui.Column().
						Style(style.MaxWidth(580), style.MinWidth(0), style.Padding(9, 14, 9, 14), style.Gap(5), style.Radius(12), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
						Children(func() {
							if len(props.Attachments) > 0 {
								myui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
									for aIdx, att := range props.Attachments {
										idx, cur := aIdx, att
										if cur.Image != nil {
											imgSrc := cur.Image
											attIcon := "copy"
											if cur.Copied {
												attIcon = "check"
											}
											attBox := myui.Box().
												Label(fmt.Sprintf("chat-user-att-img-%d-%d", props.Seq, idx)).
												Tooltip(cur.Name).
												Style(style.Position(style.Relative), style.MinWidth(72), style.MinHeight(56), style.MaxWidth(220), style.MaxHeight(160), style.Align(style.Center), style.Justify(style.Center), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Clip)).
												Children(func() {
													myui.Image(func() myui.ImageSource { return imgSrc }).Fit(myui.Contain).
														Style(style.MinWidth(72), style.MinHeight(56), style.MaxWidth(220), style.MaxHeight(160))
													myui.Box().Style(style.Position(style.Absolute), style.Top(4), style.Right(4), style.ZIndex(5)).Children(func() {
														design.CompactIconButton(attIcon, locales.ChatCopy(), design.CompactToneDefault, p).
															Label(fmt.Sprintf("chat-user-att-copy-%d-%d", props.Seq, idx)).
															OnClick(func() {
																if props.OnCopyAttachment != nil {
																	props.OnCopyAttachment(idx, cur)
																}
															})
													})
												})
											if props.OnBindAttachImage != nil {
												props.OnBindAttachImage(attBox, cur)
											}
										} else {
											myui.Row().
												Style(style.Height(24), style.Padding(0, 8, 0, 8), style.Gap(5), style.Align(style.Center), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
												Children(func() {
													design.Icon("media", 12, p.Muted)
													myui.Text(TruncateRunes(cur.ID, 18)).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Muted), style.SingleLine(true))
												})
										}
									}
								})
							}
							if len(parts) > 0 {
								myui.Row().Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
									for _, part := range parts {
										InlinePartChip(p, part, nil)
									}
								})
							}
							if strings.TrimSpace(shownText) != "" {
								myui.Text(shownText).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(14), style.LineHeight(1.68), style.LetterSpacing(0.25), style.TextColor(p.Ink)).Selectable()
							}
							if isLong && props.OnToggleFold != nil {
								foldLbl := pickLoc(props.Zh, fmt.Sprintf("展开全文（共 %d 行）", len(lines)), fmt.Sprintf("Show more (%d lines)", len(lines)))
								if props.Expanded {
									foldLbl = pickLoc(props.Zh, "收起", "Show less")
								}
								myui.ButtonBase().
									Label(fmt.Sprintf("chat-user-fold-%d", props.Seq)).
									Style(style.Padding(2, 4, 0, 0), style.Cursor(style.CursorPointer), style.Align(style.Start)).
									OnClick(props.OnToggleFold).
									Children(func() {
										myui.Text(foldLbl).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Accent))
									})
							}
						})
				})

			myui.Row().
				Label(fmt.Sprintf("chat-msg-actions-%d", props.Seq)).
				Style(style.Align(style.Center), style.Gap(3), style.PaddingX(4)).
				Children(func() {
					if ts != "" {
						myui.Text(ts).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
					}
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
}

// AssistantMessageProps configures a borderless assistant Markdown message.
// Full content is rendered directly without 40-line cutoff or "Show all (xxx lines)" folding.
type AssistantMessageProps struct {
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

// AssistantMessage renders borderless Markdown directly on p.Page with code actions and footer bar.
func AssistantMessage(p design.Palette, props AssistantMessageProps) myui.Element {
	ts := FormatEventClock(props.TimeMs)

	return myui.Column().
		Label(fmt.Sprintf("chat-assistant-msg-%d", props.Seq)).
		Style(style.Width(style.Percent(100)), style.Padding(2, 4, 2, 4), style.Gap(4)).
		Children(func() {
			if props.RenderMarkdown != nil {
				props.RenderMarkdown(props.Text, props.Streaming)
			} else {
				renderSource, _, _ := PrepareSafeDisplayText(props.Text, 0, true)
				myui.Text(renderSource).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(14), style.LineHeight(1.55), style.TextColor(p.Ink)).Selectable()
			}
			if !props.Streaming {
				renderCodeBlockActions(p, props)
				copyIcon, copyTone := "copy", design.CompactToneDefault
				if props.Copied {
					copyIcon, copyTone = "check", design.CompactToneAccent
				}
				myui.Row().
					Label(fmt.Sprintf("chat-msg-actions-%d", props.Seq)).
					Style(style.Align(style.Center), style.Gap(3), style.Padding(2, 0, 0, 0)).
					Children(func() {
						if props.OnCopy != nil {
							design.CompactIconButton(copyIcon, locales.ChatCopy(), copyTone, p).
								Label(fmt.Sprintf("chat-copy-%d", props.Seq)).
								OnClick(props.OnCopy)
						}
						if props.OnForward != nil {
							design.CompactIconButton("reply", locales.ChatForwardToGeneral(), design.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-forward-%d", props.Seq)).
								OnClick(props.OnForward)
						}
						if props.OnShare != nil {
							shareLbl := props.ShareLabel
							if shareLbl == "" {
								shareLbl = pickLoc(props.Zh, "分享卡片", "Share")
							}
							design.CompactIconButton("upload", shareLbl, design.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-share-%d", props.Seq)).
								OnClick(props.OnShare)
						}
						if props.CanRetry && props.OnRetry != nil {
							design.CompactIconButton("retry", locales.ChatRetry(), design.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-retry-%d", props.Seq)).
								OnClick(props.OnRetry)
						}
						if dur := FormatDurationLocale(props.TurnDurationMs, props.Zh); dur != "" {
							myui.Text(dur).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint))
						}
						if ts != "" {
							myui.Text(ts).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
						}
					})
			}
		})
}

func renderCodeBlockActions(p design.Palette, props AssistantMessageProps) {
	if !props.HasWorkspace {
		return
	}
	blocks := ExtractCodeBlocks(props.Text)
	if len(blocks) == 0 {
		return
	}
	myui.Row().
		Label(fmt.Sprintf("chat-code-actions-%d", props.Seq)).
		Style(style.Wrap(true), style.Align(style.Center), style.Gap(6), style.Padding(2, 0, 2, 0)).
		Children(func() {
			for _, blk := range blocks {
				b := blk
				isShell := b.Lang == "bash" || b.Lang == "sh" || b.Lang == "zsh" || b.Lang == "shell"
				isDiff := b.Lang == "diff" || b.Lang == "patch"
				if isShell && props.OnRunShellCode != nil {
					design.ActionButtonWithIcon("terminal", pickLoc(props.Zh, "在终端运行", "Run in Terminal"), design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-run-%d-%d", props.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() { props.OnRunShellCode(b.Code) })
				}
				if isDiff && props.OnCompareDiff != nil {
					design.ActionButtonWithIcon("diff", pickLoc(props.Zh, "应用 / 对比变更", "Compare / Diff"), design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-diff-%d-%d", props.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(props.OnCompareDiff)
				}
				if b.FilePathHint != "" && props.OnOpenFile != nil {
					fp := b.FilePathHint
					design.ActionButtonWithIcon("file", pickLoc(props.Zh, "打开 ", "Open ")+filepath.Base(fp), design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-open-%d-%d", props.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() { props.OnOpenFile(fp) })
				}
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
	OnToggle   func()
	OnCopy     func(body string)
}

// ThinkingBlock renders a calm single-line reasoning toggle with optional left-ruled body when opened.
func ThinkingBlock(p design.Palette, props ThinkingBlockProps) {
	body := strings.TrimSpace(props.Text)
	var heading string
	if props.Streaming {
		heading = pickLoc(props.Zh, "正在深度思考...", "Thinking...")
	} else {
		dur := FormatThinkingDuration(props.DurationMs, props.Zh)
		if dur != "" {
			heading = pickLoc(props.Zh, fmt.Sprintf("已深度思考（%s）", dur), fmt.Sprintf("Thought for %s", dur))
		} else {
			heading = pickLoc(props.Zh, "已深度思考", "Thought")
		}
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
						myui.Text(heading).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Muted), style.SingleLine(true))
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
						myui.Text(body).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(12.5), style.FixedLineHeight(19.5), style.TextColor(p.Muted)).Selectable()
					})
			}
		})
}

// OptimisticUserBubbles renders in-flight or failed optimistic user bubbles at the tail of the feed.
func OptimisticUserBubbles(p design.Palette, msgs []OptimisticMessage, zh bool, onRetry, onDismiss func(OptimisticMessage)) {
	for _, msg := range msgs {
		m := msg
		borderCol, bgCol := p.Line, p.Side
		if m.Failed {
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
									myui.Text(m.Text).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(14), style.LineHeight(1.68), style.LetterSpacing(0.25), style.TextColor(p.Ink))
								}
								myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
									if m.Failed {
										design.Icon("warn", 11, p.Berry)
										errLabel := pickLoc(zh, "发送失败", "Send failed")
										if m.ErrMsg != "" {
											errLabel += " · " + TruncateRunes(m.ErrMsg, 40)
										}
										myui.Text(errLabel).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Berry))
										if onRetry != nil {
											design.ActionButtonWithIcon("retry", pickLoc(zh, "重发", "Retry"), design.ButtonSecondary, p).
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
										myui.Text(pickLoc(zh, "发送中…", "Sending…")).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
									}
								})
							})
					})
			})
	}
}

// ErrorBannerProps configures a runtime error banner with rate-limit/quota guidance and retry action.
type ErrorBannerProps struct {
	Seq            int64
	Kind           ErrorKind
	Badge          string
	Summary        string
	ConnectionInfo string
	ShowSettings   bool
	SettingsLabel  string
	CanRetry       bool
	RetryLabel     string
	Zh             bool
	OnOpenSettings func()
	OnRetry        func()
}

// ErrorBanner renders an inline run-error card in the conversation timeline.
func ErrorBanner(p design.Palette, props ErrorBannerProps) {
	myui.Column().
		Label(fmt.Sprintf("chat-error-%d", props.Seq)).
		Style(style.Width(style.Percent(100)), style.Padding(9, 12, 9, 12), style.Gap(6), style.Radius(8), style.Background(p.BadSoft), style.BorderWidth(1), style.BorderColor(p.Berry)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
				design.Tag(props.Badge, design.TagToneBad, p)
				myui.Text(props.Summary).Style(style.Grow(1), style.MinWidth(0), style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Berry))
				if props.ShowSettings && props.OnOpenSettings != nil {
					design.ActionButtonWithIcon("settings", props.SettingsLabel, design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-error-fix-%d", props.Seq)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(props.OnOpenSettings)
				}
				if props.CanRetry && props.OnRetry != nil {
					design.ActionButtonWithIcon("retry", props.RetryLabel, design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-error-retry-%d", props.Seq)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(props.OnRetry)
				}
			})
			var guidance string
			switch props.Kind {
			case ErrorRateLimit:
				guidance = pickLoc(props.Zh, "请求触发频率限制（429），等待倒计时结束或点击按钮立即重试。", "Rate limited (429). Wait for countdown or retry now.")
			case ErrorQuota:
				guidance = pickLoc(props.Zh, "当前模型额度不足或配额已用尽，请前往 Settings 检查 Provider 账单或切换模型。", "Quota or billing limit reached. Open Provider Settings to check key or switch model.")
			case ErrorNetwork:
				guidance = pickLoc(props.Zh, "网络连接中断或超时，请确认网络与代理正常后点击重试。", "Network connection interrupted or timed out. Check network/proxy and retry.")
			}
			if guidance != "" {
				myui.Text(guidance).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
			}
			if props.ConnectionInfo != "" {
				myui.Text(props.ConnectionInfo).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
			}
		})
}

// CompactedMarker renders the horizontal context-compaction divider in the feed.
func CompactedMarker(p design.Palette, detail string) {
	label := locales.ChatContextCompactedAuto()
	if strings.TrimSpace(detail) != "" {
		label = locales.ChatContextCompacted() + TruncateRunes(strings.TrimSpace(detail), 48)
	}
	myui.Row().
		Label("chat-compacted-marker").
		Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8), style.Padding(4, 0, 4, 0)).
		Children(func() {
			myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
			myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
				design.Icon("collapse", 11, p.Faint)
				myui.Text(label).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint), style.SingleLine(true))
			})
			myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
		})
}

// NoticeRow renders a quiet single-line memory/hook/retry notice in the feed.
func NoticeRow(p design.Palette, detail string) {
	label := locales.ChatMemoryRecalled()
	if strings.TrimSpace(detail) != "" {
		label = label + " · " + TruncateRunes(strings.TrimSpace(detail), 72)
	}
	myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Padding(2, 4, 2, 4)).Children(func() {
		design.Icon("memory", 12, p.Faint)
		myui.Text(label).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Faint))
	})
}

// PermissionResolvedRow renders a quiet resolved permission line in the feed.
func PermissionResolvedRow(p design.Palette, seq int64, approved bool, detail string, zh bool) {
	icon, col, status := "ticked", p.OkInk, pickLoc(zh, "已批准", "Approved")
	if !approved {
		icon, col, status = "cross", p.WarnInk, pickLoc(zh, "已拒绝", "Denied")
	}
	label := status
	if detail != "" {
		label = status + " · " + detail
	}
	myui.Row().Label(fmt.Sprintf("chat-perm-resolved-%d", seq)).Style(style.Align(style.Center), style.Gap(6), style.Padding(2, 4, 2, 4)).Children(func() {
		design.Icon(icon, 11.5, col)
		myui.Text(label).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Faint))
	})
}

// InteractionResolvedRow renders a quiet resolved question line in the feed.
func InteractionResolvedRow(p design.Palette, seq int64, accepted bool, choice string, zh bool) {
	icon, col, label := "ticked", p.OkInk, pickLoc(zh, "已回答", "Answered")
	if !accepted {
		icon, col, label = "cross", p.Faint, pickLoc(zh, "已取消提问", "Dismissed question")
	} else if choice != "" {
		label = pickLoc(zh, "已回答：", "Answered: ") + TruncateRunes(choice, 72)
	}
	myui.Row().Label(fmt.Sprintf("chat-interaction-resolved-%d", seq)).Style(style.Align(style.Center), style.Gap(6), style.Padding(2, 4, 2, 4)).Children(func() {
		design.Icon(icon, 11.5, col)
		myui.Text(label).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Faint))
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
					myui.Textf("#%d", step.StepIndex).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
					myui.Text(step.Kind).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
				})
				if step.HasTokens {
					myui.Textf("%s -> %s", FormatTokens(step.InputTokens), FormatTokens(step.OutputTokens)).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
				}
			})
			if step.Content != "" {
				myui.Text(step.Content).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Ink))
			}
			if step.Error != "" {
				myui.Text(step.Error).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Berry))
			}
		})
}

// SubagentTranscriptCard renders an inline child-conversation transcript viewer card.
func SubagentTranscriptCard(p design.Palette, convID string, steps []ChildStep, onClose func()) {
	myui.Column().
		Label("chat-subagent-transcript").
		Style(style.Width(style.Percent(100)), style.Padding(12), style.Gap(8), style.Radius(10), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Icon("agents", 13, p.Accent)
					myui.Text(locales.ChatSubagentTranscript2()+convID).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Ink))
				})
				if onClose != nil {
					design.CompactIconButton("close", locales.CommonClose(), design.CompactToneDefault, p).
						Label("chat-subagent-close").
						OnClick(onClose)
				}
			})
			for _, step := range steps {
				ChildStepRow(p, step)
			}
		})
}

// NextStepPills renders contextual follow-up action pills after a settled assistant turn.
func NextStepPills(p design.Palette, chips []NextStepSuggestion, onSelect func(NextStepSuggestion)) {
	if len(chips) == 0 {
		return
	}
	myui.Row().
		Label("chat-next-steps").
		Style(style.Wrap(true), style.Align(style.Center), style.Gap(6), style.Padding(4, 0, 2, 0)).
		Children(func() {
			for idx, chip := range chips {
				c := chip
				design.ActionButtonWithIcon(c.Icon, c.Label, design.ButtonSecondary, p).
					Label(fmt.Sprintf("chat-next-step-%d", idx)).
					Style(style.Height(26), style.PaddingX(10)).
					OnClick(func() {
						if onSelect != nil {
							onSelect(c)
						}
					})
			}
		})
}

// WorkingIndicator renders the active working/streaming summary line at the bottom of the feed.
func WorkingIndicator(p design.Palette, summary string) {
	if summary == "" {
		summary = locales.ChatThinkingStreamingResponse()
	}
	myui.Row().
		Label("chat-working-indicator").
		Style(style.Align(style.Center), style.Gap(6), style.Padding(4, 6, 4, 6)).
		Children(func() {
			design.Icon("partly", 12, p.Water)
			myui.Text(summary).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Muted))
		})
}

// InlinePartChip renders a `/skill`, `@file`, `#issue`, or `[[note]]` chip.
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
	myui.Row().
		Style(style.Height(24), style.Padding(0, 6, 0, 8), style.Gap(5), style.Align(style.Center), style.Radius(6), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() {
			design.Icon(icon, 12, fg)
			myui.Text(part.Label).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(fg), style.SingleLine(true))
			if onRemove != nil {
				myui.ButtonBase().
					Label("chat-remove-part-"+part.Key).
					Style(style.Cursor(style.CursorPointer), style.Padding(2), style.Radius(3), style.Hover(style.Background(p.Hover))).
					OnClick(onRemove).
					Children(func() { design.Icon("close", 10, p.Muted) })
			}
		})
}
