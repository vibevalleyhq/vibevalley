package channels

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/rich"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderChannelMessageRow(s *shell.Shell, p components.Palette, msg MessageView) {
	author := msg.Author
	if author == "" {
		author = locales.ChannelsMember()
	}
	timeText := ""
	if msg.At > 0 {
		timeText = formatChannelClock(s, msg.At)
	}
	ex := pg.getExtra()
	pg.extraMu.Lock()
	selected := msg.ID != "" && ex.activeMsgID == msg.ID
	editing := msg.ID != "" && ex.editingMsgID == msg.ID
	menuOpen := msg.ID != "" && (ex.quickReactMsgID == msg.ID || ex.moreMenuMsgID == msg.ID || ex.confirmDeleteMsgID == msg.ID)
	pg.extraMu.Unlock()

	rowBg := style.Transparent
	if selected {
		rowBg = p.Hover
	}

	rowEl := myui.Box().
		Label("channel-msg-row-"+string(msg.ID)).
		Style(
			style.Position(style.Relative),
			style.Width(style.Percent(100)),
			style.Padding(6, 8, 6, 8),
			style.Radius(components.DefaultRadii.MD),
			style.Background(rowBg),
			style.Hover(style.Background(p.Hover)),
		).
		OnHover(func(in bool) {
			if msg.ID == "" {
				return
			}
			pg.extraMu.Lock()
			pinnedOpen := ex.activeMsgID == msg.ID || ex.quickReactMsgID == msg.ID || ex.moreMenuMsgID == msg.ID || ex.confirmDeleteMsgID == msg.ID
			wasHovered := ex.hoveredMsgID == msg.ID
			if in {
				ex.hoveredMsgID = msg.ID
			} else if wasHovered {
				ex.hoveredMsgID = ""
			}
			nowHovered := ex.hoveredMsgID == msg.ID
			pg.extraMu.Unlock()
			if !pinnedOpen && wasHovered != nowHovered && ex.hoverRev != nil {
				ex.hoverRev.Set(ex.hoverRev.Get() + 1)
			}
		}).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Gap(12), style.Align(style.Start)).
				Children(func() {
					components.AgentAvatar(author, msg.Role, 36, p)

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
								myui.Text(author).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13),
									style.FontWeight(600),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if timeText != "" {
									myui.Text(timeText).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(400),
										style.TextColor(p.Muted),
										style.SingleLine(true),
									)
								}
								if msg.Pinned {
									myui.Text(locales.ChannelsPinned()).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.FontWeight(400),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
								if msg.Edited {
									edLbl := "(edited)"
									if s != nil && s.Locale == protocol.LocaleZh {
										edLbl = "(已编辑)"
									}
									myui.Text(edLbl).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.FontWeight(400),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
								if msg.ReplyTo != nil && *msg.ReplyTo > 0 {
									myui.Row().Style(style.Align(style.Center), style.Gap(3), style.NoShrink(true)).Children(func() {
										components.Icon("reply", 11, p.Faint)
										myui.Textf("#%d", *msg.ReplyTo).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.SingleLine(true),
										)
									})
								}
								if msg.Optimistic {
									components.Tag(locales.ChannelsSending(), components.TagToneWait, p)
								}
							})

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

						// Reactions & automated 👀 handed receipts matching MessageParts.tsx:363-435
						if len(msg.Reactions) > 0 {
							part := PartitionChannelReactions(msg.Reactions)
							if len(part.HandedBy) > 0 {
								myui.Row().Label("message-handed-status").Style(style.Gap(4), style.Align(style.Center), style.PaddingTop(2)).Children(func() {
									components.Icon("check", 11, p.Faint)
									myui.Textf("%s %s", strings.Join(part.HandedBy, "、"), locales.ChannelsReceived()).Style(
										style.Font(components.DefaultTypography.Sans),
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
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(12),
													style.FontWeight(400),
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

			// Floating Hover Message Action Pill anchored top-right (scoped Dynamic on hoverRev so hovering never rebuilds composer/sidebar)
			if msg.ID != "" {
				myui.Dynamic(func() {
					if ex.hoverRev != nil {
						_ = ex.hoverRev.Get()
					}
					pg.extraMu.Lock()
					hovered := ex.hoveredMsgID == msg.ID
					pg.extraMu.Unlock()
					if hovered || selected || menuOpen {
						pg.RenderFloatingMessageToolbar(s, p, msg)
					}
				})
			}
		})
	pg.attachChannelMessageShare(rowEl, s, msg)
}

func (pg *Page) renderChannelNoteCard(s *shell.Shell, p components.Palette, note *protocol.NoteCard) {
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
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			s.Navigate("/notes/" + nid)
		}).
		Children(func() {
			myui.Box().Style(
				style.Width(36),
				style.Height(36),
				style.NoShrink(true),
				style.Radius(components.DefaultRadii.MD),
				style.Background(p.Side),
				style.Align(style.Center),
				style.Justify(style.Center),
			).Children(func() {
				components.Icon("notes", 18, p.Muted)
			})
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Text(title).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					myui.Box().Style(
						style.NoShrink(true),
						style.Radius(components.DefaultRadii.XS),
						style.Background(p.Hover),
						style.PaddingX(6),
						style.PaddingY(1),
					).Children(func() {
						myui.Text(typeLabel).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					})
				})
				myui.Textf("%s %d %s", locales.ChannelsV(), ver, locales.ChannelsLabel()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(400),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
			})
			components.Icon("next", 12, p.Faint)
		})
}

func (pg *Page) renderChannelRichBody(s *shell.Shell, p components.Palette, cacheKey, text string) {
	rich.VvMarkdown(p, rich.VvMarkdownProps{
		Source:       text,
		Size:         rich.MarkdownSizeBase,
		Mentions:     true,
		AllowGenUI:   true,
		AllowWidget:  true,
		Selectable:   true,
		Width:        720,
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
			text := extractSelectedText(el)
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
