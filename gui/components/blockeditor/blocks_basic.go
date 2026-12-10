package blockeditor

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

func renderProseBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	text := ""
	if blk.Kind.Prose != nil {
		text = blk.Kind.Prose.Text
	}
	myui.Box().
		Label("block-prose-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.PaddingY(2)).
		Children(func() {
			RenderEditableOrRichText(p, ctx, blk, text, defaultInlineStyle(p))
		})
}

func renderHeadingBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	level := uint8(2)
	text := ""
	if blk.Kind.Heading != nil {
		if blk.Kind.Heading.Level >= 1 && blk.Kind.Heading.Level <= 6 {
			level = blk.Kind.Heading.Level
		}
		text = blk.Kind.Heading.Text
	}
	size := float32(19)
	weight := design.FontWeightSemibold
	padTop := float32(10)
	switch level {
	case 1:
		size = 24
		padTop = 14
	case 2:
		size = 19
		padTop = 12
	case 3:
		size = 16
		weight = design.FontWeightSemibold
		padTop = 8
	default:
		size = 14.5
		weight = design.FontWeightMedium
		padTop = 6
	}
	myui.Box().
		Label("block-heading-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.PaddingTop(padTop), style.PaddingBottom(2)).
		Children(func() {
			RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
				FontSize:    size,
				FontWeight:  weight,
				TextColor:   p.Ink,
				Placeholder: locales.NotesHeading(),
			})
		})
}

func renderBulletedBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int) {
	text := ""
	if blk.Kind.Bulleted != nil {
		text = blk.Kind.Bulleted.Text
	}
	bullets := []string{"•", "◦", "-"}
	marker := bullets[depth%len(bullets)]
	myui.Row().
		Label("block-bulleted-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(8), style.PaddingY(1)).
		Children(func() {
			myui.Text(marker).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(14),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Muted),
				style.Width(16),
				style.NoShrink(true),
			)
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
					FontSize:    14,
					FontWeight:  design.FontWeightRegular,
					TextColor:   p.Ink,
					Placeholder: locales.NotesBulletedItemPlaceholder(),
				})
			})
		})
}

func renderNumberedBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int, ordinal uint32) {
	text := ""
	if blk.Kind.Numbered != nil {
		text = blk.Kind.Numbered.Text
	}
	marker := formatNumberedOrdinal(depth, ordinal)
	myui.Row().
		Label("block-numbered-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(8), style.PaddingY(1)).
		Children(func() {
			myui.Text(marker).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(13.5),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Muted),
				style.MinWidth(20),
				style.NoShrink(true),
			)
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
					FontSize:    14,
					FontWeight:  design.FontWeightRegular,
					TextColor:   p.Ink,
					Placeholder: locales.NotesNumberedItemPlaceholder(),
				})
			})
		})
}

func renderTodoBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	checked := false
	text := ""
	if blk.Kind.Todo != nil {
		checked = blk.Kind.Todo.Checked
		text = blk.Kind.Todo.Text
	}
	cur := blk
	myui.Row().
		Label("block-todo-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(8), style.PaddingY(2)).
		Children(func() {
			boxBg := p.Page
			boxBorder := p.Line
			if checked {
				boxBg = p.Accent
				boxBorder = p.Accent
			}
			chk := myui.ButtonBase().
				Label("todo-check-"+blk.ID).
				Style(
					style.Width(18),
					style.Height(18),
					style.MarginTop(2),
					style.Radius(4),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Background(boxBg),
					style.BorderWidth(1),
					style.BorderColor(boxBorder),
					style.NoShrink(true),
					style.Cursor(style.CursorPointer),
				)
			if !ctx.ReadOnly {
				chk = chk.OnClick(func() {
					if ctx.OnUpdateBlock == nil {
						return
					}
					next := cur
					next.Kind.Todo = &protocol.BlockTodo{Checked: !checked, Text: text}
					ctx.OnUpdateBlock(next)
				})
			}
			chk.Children(func() {
				if checked {
					design.Icon("check", design.IconSizeXS, p.OnAccent)
				}
			})

			textColor := p.Ink
			if checked {
				textColor = p.Muted
			}
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
					FontSize:      14,
					FontWeight:    design.FontWeightRegular,
					TextColor:     textColor,
					Strikethrough: checked,
					Placeholder:   locales.NotesTodo(),
				})
			})
		})
}

func calloutToneStyle(p design.Palette, tone protocol.CalloutTone) (icon string, accent, bg style.Color) {
	switch tone {
	case protocol.CalloutToneTip, protocol.CalloutTone("ok"):
		return "OK", p.OkInk, p.OkSoft
	case protocol.CalloutToneDanger, protocol.CalloutTone("bad"):
		return "!", p.Berry, p.BadSoft
	case protocol.CalloutToneWarn, protocol.CalloutTone("wait"):
		return "W", p.WarnInk, p.WarnSoft
	case protocol.CalloutToneNote:
		return "N", p.Muted, p.Side
	default: // info
		return "i", p.InfoInk, p.InfoSoft
	}
}

func renderCalloutBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	tone := protocol.CalloutToneInfo
	title := ""
	text := ""
	if blk.Kind.Callout != nil {
		if blk.Kind.Callout.Tone != "" {
			tone = blk.Kind.Callout.Tone
		}
		if blk.Kind.Callout.Title != nil {
			title = *blk.Kind.Callout.Title
		}
		text = blk.Kind.Callout.Text
	}
	icon, accent, bg := calloutToneStyle(p, tone)
	cur := blk

	myui.Column().
		Label("block-callout-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(6),
			style.Radius(8),
			style.Background(bg),
			style.BorderWidth(1, 1, 1, 3),
			style.BorderColor(accent),
		).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						myui.Box().Style(
							style.Width(18),
							style.Height(18),
							style.Radius(999),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Background(accent),
						).Children(func() {
							myui.Text(icon).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(10),
								style.FontWeight(design.FontWeightMedium),
								style.TextColor(p.OnAccent),
							)
						})
						if title != "" {
							myui.Text(title).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(design.FontWeightMedium),
								style.TextColor(p.Ink),
							)
						}
					})

					if !ctx.ReadOnly && ctx.OnUpdateBlock != nil {
						myui.Row().Style(style.Gap(4)).Children(func() {
							tones := []struct {
								id   string
								lbl  string
								tone protocol.CalloutTone
							}{
								{"info", "Info", protocol.CalloutToneInfo},
								{"ok", "OK", protocol.CalloutToneTip},
								{"wait", "Wait", protocol.CalloutToneWarn},
								{"bad", "Bad", protocol.CalloutToneDanger},
							}
							for _, t := range tones {
								ct := t
								btnKind := design.ButtonGhost
								if tone == ct.tone {
									btnKind = design.ButtonSecondary
								}
								design.ActionButton(ct.lbl, btnKind, p).
									Label("callout-tone-"+blk.ID+"-"+ct.id).
									Style(style.Height(20), style.PaddingX(6)).
									OnClick(func() {
										next := cur
										next.Kind.Callout = &protocol.BlockCallout{
											Tone:  ct.tone,
											Title: cur.Kind.Callout.Title,
											Text:  text,
										}
										ctx.OnUpdateBlock(next)
									})
							}
						})
					}
				})

			RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
				FontSize:    13.5,
				FontWeight:  400,
				TextColor:   p.Ink,
				Placeholder: locales.NotesEditCallout(),
			})
		})
}

func renderQuoteBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	text := ""
	attr := ""
	if blk.Kind.Quote != nil {
		text = blk.Kind.Quote.Text
		if blk.Kind.Quote.Attribution != nil {
			attr = strings.TrimSpace(*blk.Kind.Quote.Attribution)
		}
	}
	myui.Column().
		Label("block-quote-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.PaddingLeft(12),
			style.PaddingY(6),
			style.Gap(4),
			style.BorderWidth(0, 0, 0, 3),
			style.BorderColor(p.Accent),
		).
		Children(func() {
			RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
				FontSize:    14,
				FontWeight:  400,
				TextColor:   p.Ink,
				Italic:      true,
				Placeholder: locales.NotesQuote(),
			})
			if attr != "" {
				myui.Text("— "+attr).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			}
		})
}

func renderCodeBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	lang := "text"
	code := ""
	if blk.Kind.Code != nil {
		if blk.Kind.Code.Language != nil && strings.TrimSpace(*blk.Kind.Code.Language) != "" {
			lang = strings.TrimSpace(*blk.Kind.Code.Language)
		}
		code = blk.Kind.Code.Code
	}
	editing := myui.NewSignal(false)
	codeDraft := myui.NewSignal(code)
	cur := blk

	myui.Column().
		Label("block-code-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.Gap(4)).
		Children(func() {
			if !ctx.ReadOnly {
				myui.Row().
					Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).
					Children(func() {
						myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
							langs := []string{"go", "ts", "python", "json", "bash", "sql", "markdown"}
							for _, l := range langs {
								cl := l
								bk := design.ButtonGhost
								if strings.EqualFold(lang, cl) {
									bk = design.ButtonSecondary
								}
								design.ActionButton(cl, bk, p).
									Label("code-lang-"+blk.ID+"-"+cl).
									Style(style.Height(20), style.PaddingX(6)).
									OnClick(func() {
										if ctx.OnUpdateBlock == nil {
											return
										}
										next := cur
										chosen := cl
										next.Kind.Code = &protocol.BlockCode{Language: &chosen, Code: codeDraft.Peek()}
										ctx.OnUpdateBlock(next)
									})
							}
						})
						design.ActionButton(locales.CommonEdit(), design.ButtonSecondary, p).
							Label("code-edit-"+blk.ID).
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(func() {
								wasEditing := editing.Peek()
								editing.Set(!wasEditing)
								if wasEditing && ctx.OnUpdateBlock != nil {
									next := cur
									chosen := lang
									next.Kind.Code = &protocol.BlockCode{Language: &chosen, Code: codeDraft.Peek()}
									ctx.OnUpdateBlock(next)
								}
							})
					})
			}

			myui.Show(editing, func() {
				inp := myui.TextAreaBase(codeDraft)
				inp.Label("code-textarea-" + blk.ID)
				inp.Lines(3, 16)
				inp.Placeholder(locales.NotesCodePlaceholder())
				inp.Style(
					style.Width(style.Percent(100)),
					style.Font(design.DefaultTypography.Mono),
					style.FontSize(12),
					style.TextColor(p.CodeInk),
					style.Background(p.Side),
					style.Padding(8),
					style.Radius(6),
					style.BorderWidth(1),
					style.BorderColor(p.Accent),
				)
			}, func() {
				widgets.CodeBlock(p, widgets.CodeBlockOptions{
					Language:        lang,
					Code:            code,
					ShowLineNumbers: true,
					OnCopy: func(c string) {
						if ctx.OnCopyText != nil {
							ctx.OnCopyText(c)
						}
					},
				})
			})
		})
}

func renderDividerBlock(p design.Palette, blk protocol.DocBlock) {
	myui.Box().
		Label("block-divider-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.PaddingY(8),
		).
		Children(func() {
			myui.Box().Style(
				style.Width(style.Percent(100)),
				style.Height(1),
				style.Background(p.Line),
			)
		})
}

func renderToggleBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int) {
	title := ""
	if blk.Kind.Toggle != nil {
		title = blk.Kind.Toggle.Title
	}
	initialCollapsed := blk.Collapsed != nil && *blk.Collapsed
	collapsedSig := myui.NewSignal(initialCollapsed)
	cur := blk

	myui.Column().
		Label("block-toggle-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.Gap(4)).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).
				Children(func() {
					myui.ButtonBase().
						Label("toggle-chevron-"+blk.ID).
						Style(
							style.Width(20),
							style.Height(20),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(4),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							nextCollapsed := !collapsedSig.Peek()
							collapsedSig.Set(nextCollapsed)
							if !ctx.ReadOnly && ctx.OnUpdateBlock != nil {
								next := cur
								next.Collapsed = &nextCollapsed
								ctx.OnUpdateBlock(next)
							}
						}).
						Children(func() {
							myui.Show(collapsedSig, func() {
								design.Icon("chevronRight", design.IconSizeXS, p.Muted)
							}, func() {
								design.Icon("chevronDown", design.IconSizeXS, p.Muted)
							})
						})

					myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						RenderEditableOrRichText(p, ctx, blk, title, InlineTextStyle{
							FontSize:    14,
							FontWeight:  600,
							TextColor:   p.Ink,
							Placeholder: locales.NotesToggle(),
						})
					})
				})

			myui.Show(func() bool { return !collapsedSig.Get() }, func() {
				if blk.Children == nil || len(*blk.Children) == 0 {
					myui.Text(locales.NotesCollapsedContent()).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Faint),
						style.PaddingLeft(24),
					)
					return
				}
				myui.Box().
					Label("toggle-children-"+blk.ID).
					Style(
						style.Width(style.Percent(100)),
						style.PaddingLeft(24),
						style.BorderWidth(0, 0, 0, 1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						RenderBlockList(p, ctx, *blk.Children, depth+1, "")
					})
			})
		})
}
