package channels

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

var channelInlineRefRe = regexp.MustCompile(`(#[0-9]+|@[a-zA-Z0-9_\-\p{Han}]+)`)

// RenderMessageInlineTokens renders inline code pills, clickable #N IssueChips, and @agent mention pills.
func (pg *Page) RenderMessageInlineTokens(s *shell.Shell, p components.Palette, line string) {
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
					myui.Text(seg).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(14),
						style.LineHeight(1.57),
						style.TextColor(p.Ink),
					).Selectable()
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
						if issueTarget != "" && pg.OnSelectIssue != nil {
							pg.OnSelectIssue(issueTarget)
						}
						if s != nil {
							s.Navigate(string(shell.RouteBoard))
						}
					}).
					Children(func() {
						myui.Text(tok).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Accent),
							style.SingleLine(true),
						)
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
						myui.Text(tok).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(500),
							style.TextColor(p.InfoInk),
							style.SingleLine(true),
						)
					})
			}
			cursor = loc[1]
		}
		if cursor < len(line) {
			tail := strings.TrimSpace(line[cursor:])
			if tail != "" {
				myui.Text(tail).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(14),
					style.LineHeight(1.57),
					style.TextColor(p.Ink),
				).Selectable()
			}
		}
	})
}

// RenderShikiCodeCard renders a kit/shiki syntax-highlighted fenced code block with wrap toggle and copy button.
func (pg *Page) RenderShikiCodeCard(s *shell.Shell, p components.Palette, blockKey, lang, code string) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	wrapped := ex.codeWrapMap[blockKey]
	pg.extraMu.Unlock()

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
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.CodeBg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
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
					style.Font(components.DefaultTypography.Mono),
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
						pg.extraMu.Lock()
						ex.codeWrapMap[blockKey] = !ex.codeWrapMap[blockKey]
						pg.extraMu.Unlock()
						s.Bump()
					}).Children(func() {
						myui.Text(wrapLbl).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					})
					myui.ButtonBase().Label("code-copy-" + blockKey).Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						platform.ClipboardWrite(code)
						if s != nil && s.Toasts != nil {
							s.Toasts.Push(time.Now(), locales.ChannelsCopiedCode(), fmt.Sprintf("%s (%d 行)", langLabel, len(codeLines)), components.TagToneOk, 1800*time.Millisecond)
						}
						if s != nil {
							s.Bump()
						}
					}).Children(func() {
						components.Icon("copy", 12, p.Muted)
					})
				})
			})
			myui.Column().Style(style.Width(style.Percent(100)), style.Padding(10, 12, 10, 12), style.Gap(3)).Children(func() {
				if len(shikiLines) > 0 {
					for _, sl := range shikiLines {
						spans := make([]myui.Span, 0, len(sl.Tokens))
						for _, tok := range sl.Tokens {
							spans = append(spans, myui.Span{
								Text: tok.Text,
								Style: style.Of(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(12.5),
									style.TextColor(tok.Color),
								),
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
						myui.Text(cl).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(12.5),
							style.LineHeight(1.55),
							style.TextColor(p.Ink),
						)
					}
				}
			})
		})
}

// RenderChannelEditBox renders the inline message editor matching MessageParts.tsx:708-782.
func (pg *Page) RenderChannelEditBox(s *shell.Shell, p components.Palette, msg MessageView) {
	ex := pg.getExtra()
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
				style.Radius(components.DefaultRadii.MD),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Focus),
			).Children(func() {
				eIn := myui.TextInputBase(ex.editMsgDraft)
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
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13.5),
					style.TextColor(p.Ink),
				)
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Text(locales.ChannelsEnterToSaveEsc()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).Label("msg-edit-cancel-" + string(msg.ID)).OnClick(cancelEdit)
					components.ActionButton(locales.CommonSave(), components.ButtonPrimary, p).Label("msg-edit-save-" + string(msg.ID)).OnClick(saveEdit)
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
			components.Icon(icon, iconSize, color)
		})
}

// RenderFloatingMessageToolbar renders the progressive-disclosure hover pill (#019):
// 4 primary icons (React, Thread, Share Card, More) with Pin/Edit/Quote/Promote/Delete tucked in More (#061/#099).
func (pg *Page) RenderFloatingMessageToolbar(s *shell.Shell, p components.Palette, msg MessageView) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	quickReactOpen := ex.quickReactMsgID == msg.ID
	moreOpen := ex.moreMenuMsgID == msg.ID
	pg.extraMu.Unlock()

	zh := isChannelZh(s)
	shareTip, toChatLabel := "分享卡片", "转到项目对话"
	if !zh {
		shareTip, toChatLabel = "Share card", "Continue in Projects"
	}
	pinLabel := locales.ChannelsPinMessage()
	if msg.Pinned {
		pinLabel = locales.ChannelsUnpin()
	}

	myui.Column().Label("channel-msg-actions-"+string(msg.ID)).Style(
		style.Position(style.Absolute), style.Top(-12), style.Right(8), style.ZIndex(20), style.Align(style.End), style.Gap(4),
	).Children(func() {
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
				_ = pg.CreateMessageThread(s, msg.ID)
				root := protocol.ChatMessage{Id: msg.ID, Channel: msg.ChannelID, Name: msg.Author, Text: msg.Text, At: msg.At}
				pg.OpenChannelPanel(s, ChannelPanelThread, &root)
			})
			floatingToolbarIconBtn("msg-share-"+string(msg.ID), shareTip, "upload", 14, p.Ink, p.Hover, func() {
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
						components.Icon(cur.icon, 13.5, ic)
						myui.Text(cur.text).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(fg), style.SingleLine(true))
					})
				}
			})
		}
	})
}
