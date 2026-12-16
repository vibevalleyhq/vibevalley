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
	size := float32(19.5)
	lh := float32(1.30)
	ls := float32(-0.1)
	weight := design.FontWeightSemibold
	fg := p.Ink
	padTop := float32(4)
	padBottom := float32(3)
	showRule := false
	switch level {
	case 1:
		size = 25
		lh = 1.26
		ls = -0.2
		padTop = 6
		padBottom = 6
		showRule = ctx == nil || !ctx.Compact
	case 2:
		size = 19.5
		lh = 1.30
		ls = -0.1
		padTop = 4
		padBottom = 5
		showRule = ctx == nil || !ctx.Compact
	case 3:
		size = 16
		lh = 1.36
		ls = 0
		weight = design.FontWeightMedium
		padTop = 3
		padBottom = 2
	case 4:
		size = 14.5
		lh = 1.45
		ls = 0
		weight = design.FontWeightMedium
		padTop = 2
		padBottom = 1
	case 5:
		size = 13.5
		lh = 1.50
		ls = 0
		weight = design.FontWeightMedium
		padTop = 2
		padBottom = 1
	default:
		size = 13
		lh = 1.50
		ls = 0
		weight = design.FontWeightMedium
		fg = p.Muted
		padTop = 2
		padBottom = 1
	}
	boxAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.PaddingTop(padTop),
		style.PaddingBottom(padBottom),
	}
	if showRule {
		boxAttrs = append(boxAttrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	myui.Box().
		Label("block-heading-" + blk.ID).
		Style(boxAttrs...).
		Children(func() {
			RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
				FontSize:      size,
				LineHeight:    lh,
				LetterSpacing: ls,
				FontWeight:    weight,
				TextColor:     fg,
				Placeholder:   locales.NotesHeading(),
			})
		})
}

func renderBulletedBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int) {
	text := ""
	if blk.Kind.Bulleted != nil {
		text = blk.Kind.Bulleted.Text
	}
	myui.Row().
		Label("block-bulleted-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(8), style.PaddingY(1)).
		Children(func() {
			myui.Box().
				Style(style.Width(18), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
				Children(func() {
					switch depth % 3 {
					case 0:
						myui.Box().Style(style.Width(5), style.Height(5), style.Radius(2.5), style.Background(p.Muted))
					case 1:
						myui.Box().Style(style.Width(5), style.Height(5), style.Radius(2.5), style.BorderWidth(1.2), style.BorderColor(p.Muted))
					default:
						myui.Box().Style(style.Width(4.5), style.Height(4.5), style.Radius(1), style.Background(p.Muted))
					}
				})
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
					FontSize:    14.5,
					LineHeight:  inlineBodyLineHeight,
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
	markerW := float32(22)
	if len(marker) >= 3 {
		markerW = 28
	}
	myui.Row().
		Label("block-numbered-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(8), style.PaddingY(1)).
		Children(func() {
			myui.Text(marker).Style(
				design.FontSans(),
				style.FontSize(14),
				style.LineHeight(inlineBodyLineHeight),
				style.FontWeight(design.FontWeightRegular),
				style.FontFeatures("tnum"),
				style.TextColor(p.Muted),
				style.Width(markerW),
				style.TextAlign(style.End),
				style.NoShrink(true),
			)
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
					FontSize:    14.5,
					LineHeight:  inlineBodyLineHeight,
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
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(8), style.PaddingY(1)).
		Children(func() {
			boxBg := p.Page
			boxBorder := p.LineStrong
			if checked {
				boxBg = p.Accent
				boxBorder = p.Accent
			}
			chk := myui.ButtonBase().
				Label("todo-check-"+blk.ID).
				Style(
					style.Width(17),
					style.Height(17),
					style.MarginTop(4),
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
					FontSize:      14.5,
					LineHeight:    inlineBodyLineHeight,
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
		return "check", p.OkInk, p.OkSoft
	case protocol.CalloutToneDanger, protocol.CalloutTone("bad"):
		return "warn", p.Berry, p.BadSoft
	case protocol.CalloutToneWarn, protocol.CalloutTone("wait"):
		return "warn", p.WarnInk, p.WarnSoft
	case protocol.CalloutToneNote:
		return "notes", p.Muted, p.Side
	default: // info
		return "info", p.Bark, p.Side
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
			style.Padding(12, 14),
			style.Gap(6),
			style.Radius(8),
			style.Background(bg),
			style.BorderWidth(0, 0, 0, 3),
			style.BorderColor(accent),
		).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						design.Icon(icon, 15, accent)
						if title != "" {
							design.Text(title, design.RoleHeading, p, style.TextColor(p.Ink))
						}
					})

					if !ctx.ReadOnly && ctx.OnUpdateBlock != nil {
						myui.Row().
							Style(style.Gap(3), style.Opacity(0), style.GroupHover(style.Opacity(1))).
							Children(func() {
								tones := []struct {
									id   string
									lbl  string
									tone protocol.CalloutTone
								}{
									{"info", "Info", protocol.CalloutToneInfo},
									{"ok", "Tip", protocol.CalloutToneTip},
									{"wait", "Warn", protocol.CalloutToneWarn},
									{"bad", "Alert", protocol.CalloutToneDanger},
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
				FontSize:    14,
				LineHeight:  1.65,
				FontWeight:  design.FontWeightRegular,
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
			style.Padding(8, 12, 8, 14),
			style.Gap(5),
			style.Radius(design.DefaultRadii.SM),
			style.Background(p.Side.Alpha(0.55)),
			style.BorderWidth(0, 0, 0, 3),
			style.BorderColor(p.LineStrong),
		).
		Children(func() {
			RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
				FontSize:    14.5,
				LineHeight:  inlineBodyLineHeight,
				FontWeight:  design.FontWeightRegular,
				TextColor:   p.Muted,
				Placeholder: locales.NotesQuote(),
			})
			if attr != "" {
				design.Text("— "+attr, design.RoleMuted, p, style.TextColor(p.Faint))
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
	editing := myui.NewSignal(ctx.isEditing(blk.ID))
	codeDraft := myui.NewSignal(code)
	if ctx.isEditing(blk.ID) && ctx.EditDraft != nil {
		codeDraft = ctx.EditDraft
	}
	cur := blk

	myui.Column().
		Label("block-code-"+blk.ID).
		Style(style.Position(style.Relative), style.Width(style.Percent(100)), style.Gap(4)).
		Children(func() {
			if !ctx.ReadOnly {
				myui.Row().
					Style(
						style.Width(style.Percent(100)),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Gap(6),
						style.Dynamic(func() style.Attr {
							if editing.Get() {
								return style.Opacity(1)
							}
							return style.Opacity(0)
						}),
						style.GroupHover(style.Opacity(1)),
					).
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
									Label("code-lang-"+blk.ID+"-"+cl).KeepFocus().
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
						myui.Dynamic(func() {
							label := locales.CommonEdit()
							if editing.Get() {
								label = locales.NotesFinish()
							}
							design.ActionButton(label, design.ButtonSecondary, p).
								Label("code-edit-"+blk.ID).KeepFocus().
								Style(style.Height(22), style.PaddingX(8)).
								OnClick(func() {
									wasEditing := editing.Peek()
									if !wasEditing && ctx.OnStartEdit != nil {
										ctx.OnStartEdit(blk.ID, code)
										return
									}
									editing.Set(!wasEditing)
									if wasEditing && ctx.OnCommitEdit != nil {
										ctx.OnCommitEdit(blk.ID, codeDraft.Peek())
										return
									}
									if wasEditing && ctx.OnUpdateBlock != nil {
										next := cur
										chosen := lang
										next.Kind.Code = &protocol.BlockCode{Language: &chosen, Code: codeDraft.Peek()}
										ctx.OnUpdateBlock(next)
									}
								})
						})
					})
			}

			myui.Show(editing, func() {
				inp := design.HeadlessTextArea(codeDraft)
				inp.AutoFocus(myui.FocusOptions{})
				inp.Label("code-textarea-" + blk.ID)
				if ctx.isEditing(blk.ID) && ctx.OnDraftChange != nil {
					inp.OnChange(func() { ctx.OnDraftChange(blk.ID, codeDraft.Peek()) })
					inp.OnFocus(func(in bool) {
						if !in && editing.Peek() && ctx.OnBlurEdit != nil {
							ctx.OnBlurEdit(blk.ID, codeDraft.Peek())
						}
					})
				}
				inp.Lines(3, 16)
				inp.Placeholder(locales.NotesCodePlaceholder())
				inp.Style(
					style.Width(style.Percent(100)),
					design.FontMono(),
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
							FontSize:    14.5,
							LineHeight:  inlineBodyLineHeight,
							FontWeight:  design.FontWeightMedium,
							TextColor:   p.Ink,
							Placeholder: locales.NotesToggle(),
						})
					})
				})

			myui.Show(func() bool { return !collapsedSig.Get() }, func() {
				if blk.Children == nil || len(*blk.Children) == 0 {
					myui.Text(locales.NotesCollapsedContent()).Style(
						design.FontSans(),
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
