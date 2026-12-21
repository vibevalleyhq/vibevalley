package channels

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderChannelMessageRow(s *shell.Shell, p design.Palette, msg MessageView) {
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
		Size:               rich.MarkdownSizeBase,
		Mentions:           true,
		AllowInteractiveUI: true,
		Selectable:         true,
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
