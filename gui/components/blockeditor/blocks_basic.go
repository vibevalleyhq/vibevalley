package blockeditor

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func renderProseBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	text := ""
	if blk.Kind.Prose != nil {
		text = blk.Kind.Prose.Text
	}
	myui.Box().
		Label("block-prose-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.PaddingY(1)).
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
	size := [...]float32{28, 22, 18, 16, 15, 14}[level-1]
	lh := float32(1.35)
	weight := design.FontWeightSemibold
	fg := p.Ink
	if level >= 4 {
		lh = 1.5
	}
	if level == 6 {
		fg = p.Muted
	}
	myui.Box().
		Label("block-heading-" + blk.ID).
		Style(style.Width(style.Percent(100))).
		Children(func() {
			RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
				FontSize:   size,
				LineHeight: lh,

				FontWeight:  weight,
				TextColor:   fg,
				Placeholder: locales.NotesHeading(),
			})
		})
}

// ListMarkerWidths reserves a common gutter for adjacent tasks, bullets and
// numbers. Budget ten points per tabular digit plus the punctuation.
func ListMarkerWidths(blocks []protocol.DocBlock, ordinals []uint32, depth int) []float32 {
	widths := make([]float32, len(blocks))
	for i := 0; i < len(blocks); {
		if !isListBlockKind(blocks[i].Kind.Type) {
			i++
			continue
		}
		start, width := i, float32(24)
		for i < len(blocks) && isListBlockKind(blocks[i].Kind.Type) {
			if ordinals[i] > 0 {
				width = max(width, markerWidth(formatNumberedOrdinal(depth, ordinals[i])))
			}
			i++
		}
		for j := start; j < i; j++ {
			widths[j] = width
		}
	}
	return widths
}

func markerWidth(marker string) float32 {
	return max(24, float32(len(marker)-1)*10+6)
}

func renderBulletedBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int) {
	text := ""
	if blk.Kind.Bulleted != nil {
		text = blk.Kind.Bulleted.Text
	}
	myui.Row().
		Label("block-bulleted-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(4), style.PaddingY(0)).
		Children(func() {
			myui.Box().
				Style(style.Width(max(24, ctx.markerWidth)), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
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
					FontSize:    15,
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
	markerW := max(ctx.markerWidth, markerWidth(marker))
	myui.Row().
		Label("block-numbered-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(4), style.PaddingY(0)).
		Children(func() {
			myui.Text(marker).Style(
				design.FontSans(),
				style.FontSize(15),
				style.LineHeight(inlineBodyLineHeight),
				style.FontWeight(design.FontWeightRegular),
				style.FontFeatures("tnum"),
				style.TextColor(p.Muted),
				style.Width(markerW),
				style.TextAlign(style.Center),
				style.NoShrink(true),
			)
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
					FontSize:    15,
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
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(4), style.PaddingY(0)).
		Children(func() {
			chk := myui.ButtonBase().Label("todo-check-"+blk.ID).Checked(checked).
				Style(style.Width(max(24, ctx.markerWidth)), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Radius(design.DefaultRadii.MD))
			if ctx.ReadOnly || ctx.OnUpdateBlock == nil {
				chk.Disabled(true)
			} else {
				chk.Style(style.Hover(style.Background(p.Hover)), style.Pressed(style.Background(p.Selected)), style.FocusVisible(style.Background(p.Selected)), style.Cursor(style.CursorPointer))
			}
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
			chk.Children(func() { design.TaskMark(p, checked) })
			textColor := p.Ink
			if checked {
				textColor = p.Muted
			}
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
					FontSize:      15,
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
			style.Padding(8, 12),
			style.Gap(6),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.BorderWidth(0, 0, 0, 2),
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
						ctx.actions = func(closeMenu func()) {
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
									Style(style.Height(24), style.PaddingX(6)).
									OnClick(func() {
										next := cur
										closeMenu()
										next.Kind.Callout = &protocol.BlockCallout{
											Tone:  ct.tone,
											Title: cur.Kind.Callout.Title,
											Text:  text,
										}
										ctx.OnUpdateBlock(next)
									})
							}
						}
					}
				})

			RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
				FontSize:    15,
				LineHeight:  inlineBodyLineHeight,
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
			style.Padding(4, 12),
			style.Gap(4),
			style.Radius(design.DefaultRadii.SM),

			style.BorderWidth(0, 0, 0, 2),
			style.BorderColor(p.LineStrong),
		).
		Children(func() {
			RenderEditableOrRichText(p, ctx, blk, text, InlineTextStyle{
				FontSize:    15,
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
				ctx.actions = func(closeMenu func()) {
					langs := []string{"go", "ts", "python", "json", "bash", "sql", "markdown"}
					for _, l := range langs {
						cl := l
						bk := design.ButtonGhost
						if strings.EqualFold(lang, cl) {
							bk = design.ButtonSecondary
						}
						design.ActionButton(cl, bk, p).
							Label("code-lang-"+blk.ID+"-"+cl).KeepFocus().
							Style(style.Height(24), style.PaddingX(6)).
							OnClick(func() {
								if ctx.OnUpdateBlock == nil {
									return
								}
								next := cur
								chosen := cl
								closeMenu()
								next.Kind.Code = &protocol.BlockCode{Language: &chosen, Code: codeDraft.Peek()}
								ctx.OnUpdateBlock(next)
							})
					}
					myui.Dynamic(func() {
						label := locales.CommonEdit()
						if editing.Get() {
							label = locales.NotesFinish()
						}
						design.ActionButton(label, design.ButtonSecondary, p).
							Label("code-edit-"+blk.ID).KeepFocus().
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								closeMenu()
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
				}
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
					Language: lang,
					Code:     code,
					StateKey: ctx.NoteID + "/code/" + blk.ID, ShowLineNumbers: true,
					ViewportHeight: float32(min(420, 32+18*strings.Count(code, "\n"))),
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
							FontSize:    15,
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

func renderColumnsBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int) {
	var cols []protocol.DocBlock
	if blk.Children != nil {
		cols = *blk.Children
	}
	cur := blk
	myui.Column().
		Label("block-columns-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.Gap(6)).
		Children(func() {
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Align(style.Start),
					style.Gap(12),
				).
				Children(func() {
					for i := range cols {
						renderColumnBlock(p, ctx, cols[i], depth+1)
					}
				})
			if !ctx.ReadOnly && ctx.OnUpdateBlock != nil && len(cols) < 4 {
				ctx.actions = func(closeMenu func()) {
					design.ActionButtonWithIcon("add", locales.NotesAddColumn(), design.ButtonGhost, p).
						Label("columns-add-"+blk.ID).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							closeMenu()
							ctx.OnUpdateBlock(note.InsertColumnAt(&cur, len(cols)))
						})
				}
			}
		})
}

func renderColumnBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int) {
	grow := float32(1)
	if blk.Kind.Column != nil && blk.Kind.Column.WidthRatio != nil && float64(*blk.Kind.Column.WidthRatio) > 0 {
		grow = float32(*blk.Kind.Column.WidthRatio)
	}
	isDropInto := ctx != nil && ctx.DropTargetID == blk.ID && ctx.DropTargetEdge == DropEdgeInto
	isEmpty := blk.Children == nil || len(*blk.Children) == 0
	borderCol := style.Transparent
	if isDropInto {
		borderCol = p.Accent
	} else if isEmpty {
		borderCol = p.Line
	}
	myui.Column().
		Label("block-column-"+blk.ID).
		Style(
			style.Grow(grow),
			style.MinWidth(0),
			style.Padding(6, 8),
			style.Radius(6),
			style.BorderWidth(1),
			style.BorderColor(borderCol),
			style.GroupHover(style.BorderColor(p.Line)),
			style.Gap(4),
		).
		Children(func() {
			if blk.Children != nil && len(*blk.Children) > 0 {
				RenderBlockList(p, ctx, *blk.Children, depth, "")
			} else {
				myui.Text(locales.NotesCol()).Style(
					design.FontSans(),
					style.FontSize(12),
					style.TextColor(p.Faint),
				)
			}
		})
}

func renderTableBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	if blk.Kind.Table == nil {
		return
	}
	tbl := blk.Kind.Table
	colCount := len(tbl.Headers)
	if colCount == 0 {
		colCount = 1
	}

	sortSig := myui.NewSignal(TableSortState{Column: -1, Descending: false})
	editingCellSig := myui.NewSignal("") // "h:<col>" or "r:<row>:<col>"
	cellDraftSig := myui.NewSignal("")
	cur := blk

	var explicitWidths []float64
	if tbl.ColumnWidths != nil {
		explicitWidths = make([]float64, len(*tbl.ColumnWidths))
		for i, w := range *tbl.ColumnWidths {
			explicitWidths[i] = float64(w)
		}
	}
	rawWeights := note.TableContentWeights(tbl.Headers, tbl.Rows)
	weights := make([]float64, len(rawWeights))
	for i, rw := range rawWeights {
		weights[i] = float64(rw)
	}
	colWidths := note.ComputeTableColumnWidths(colCount, explicitWidths, 680, 84, 240, weights)

	mutateTable := func(op string, a, b int32, text *string) {
		if ctx.OnTableMutate != nil {
			ctx.OnTableMutate(blk.ID, op, a, b, text)
			return
		}
		if ctx.OnUpdateBlock != nil {
			ctx.OnUpdateBlock(note.MutateTableBlock(&cur, op, a, b, text))
		}
	}

	myui.Column().
		Label("block-table-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(8),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Header row with sort buttons
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					for c := 0; c < colCount; c++ {
						ci := c
						hText := ""
						if ci < len(tbl.Headers) {
							hText = tbl.Headers[ci]
						}
						w := float32(120)
						if ci < len(colWidths) && colWidths[ci] > 0 {
							w = float32(colWidths[ci])
						}
						var alignPtr *protocol.ColumnAlign
						if tbl.Alignments != nil && ci < len(*tbl.Alignments) {
							a := (*tbl.Alignments)[ci]
							alignPtr = &a
						}
						effAlign := note.EffectiveTableAlignment(alignPtr, note.IsNumericTableColumn(tbl.Rows, ci))
						justify := tableJustify(effAlign)
						cellKey := fmt.Sprintf("h:%d", ci)

						rightBorder := float32(1)
						if ci == colCount-1 {
							rightBorder = 0
						}
						colGrow := float32(1)
						if w > 0 {
							colGrow = w / 100
						}
						myui.Row().
							Label(fmt.Sprintf("table-hdr-%s-%d", blk.ID, ci)).
							Style(
								style.Width(w),
								style.Grow(colGrow),
								style.MinWidth(72),
								style.PaddingX(8),
								style.PaddingY(6),
								style.Align(style.Center),
								style.Justify(justify),
								style.Gap(4),
								style.BorderWidth(0, rightBorder, 0, 0),
								style.BorderColor(p.Line),
							).
							Children(func() {
								myui.Show(func() bool { return editingCellSig.Get() == cellKey && !ctx.ReadOnly }, func() {
									commitHdr := func() {
										if editingCellSig.Peek() != cellKey {
											return
										}
										val := cellDraftSig.Peek()
										editingCellSig.Set("")
										mutateTable("setHeader", int32(ci), 0, &val)
									}
									inp := design.BareInput(cellDraftSig, p)
									inp.OnSubmit(commitHdr)
									inp.AutoFocus().
										OnFocusLeave(commitHdr).
										OnKey(func(ev myui.KeyEvent) bool {
											if ev.Key == myui.KeyEscape {
												editingCellSig.Set("")
												return true
											}
											return false
										})
									inp.Label(fmt.Sprintf("table-hdr-input-%s-%d", blk.ID, ci)).
										Style(style.Width(style.Percent(100)), style.FontSize(13))
								}, func() {
									if !ctx.ReadOnly {
										design.CompactIconButton("edit", locales.CommonEdit(), design.CompactToneDefault, p).Label(fmt.Sprintf("table-rename-%s-%d", blk.ID, ci)).OnClick(func() {
											cellDraftSig.Set(hText)
											editingCellSig.Set(cellKey)
										})
									}
									myui.ButtonBase().Label(fmt.Sprintf("table-sort-%s-%d", blk.ID, ci)).
										Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(4), style.Cursor(style.CursorPointer)).
										OnClick(func() {
											sortSig.Set(NextTableSortState(sortSig.Peek(), ci))
										}).
										Children(func() {
											design.Text(hText, design.RoleHeading, p, style.FontSize(13))
											myui.Dynamic(func() {
												st := sortSig.Get()
												if st.Column == ci {
													iconName := "moveUp"
													if st.Descending {
														iconName = "moveDown"
													}
													design.Icon(iconName, 10, p.Accent)
												}
											})
										})
								})
							})
					}
				})

			// Body rows in resolved sort order
			myui.DynamicOn(sortSig.Get, func(st TableSortState) {
				var sortCol *int
				if st.Column >= 0 {
					sc := st.Column
					sortCol = &sc
				}
				order := note.ResolveTableRowOrder(tbl.Rows, colCount, sortCol, st.Descending)
				myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
					for rowVisIdx, origRowU32 := range order {
						r := int(origRowU32)
						if r < 0 || r >= len(tbl.Rows) {
							continue
						}
						row := tbl.Rows[r]
						rowBg := style.Transparent
						if rowVisIdx%2 == 1 {
							rowBg = p.Side.Alpha(0.45)
						}
						bottomBorder := float32(1)
						if rowVisIdx == len(order)-1 && ctx.ReadOnly {
							bottomBorder = 0
						}
						myui.Row().
							Label(fmt.Sprintf("table-row-%s-%d", blk.ID, r)).
							Style(
								style.Width(style.Percent(100)),
								style.Background(rowBg),
								style.BorderWidth(0, 0, bottomBorder, 0),
								style.BorderColor(p.Line),
							).
							Children(func() {
								for c := 0; c < colCount; c++ {
									ci := c
									ri := r
									cellText := ""
									if ci < len(row) {
										cellText = row[ci]
									}
									w := float32(120)
									if ci < len(colWidths) && colWidths[ci] > 0 {
										w = float32(colWidths[ci])
									}
									colGrow := float32(1)
									if w > 0 {
										colGrow = w / 100
									}
									var alignPtr *protocol.ColumnAlign
									if tbl.Alignments != nil && ci < len(*tbl.Alignments) {
										a := (*tbl.Alignments)[ci]
										alignPtr = &a
									}
									isNumCol := note.IsNumericTableColumn(tbl.Rows, ci)
									effAlign := note.EffectiveTableAlignment(alignPtr, isNumCol)
									justify := tableJustify(effAlign)
									rightBorder := float32(1)
									if ci == colCount-1 {
										rightBorder = 0
									}
									cellKey := fmt.Sprintf("r:%d:%d", ri, ci)
									myui.Row().
										Label(fmt.Sprintf("table-cell-%s-%d-%d", blk.ID, ri, ci)).
										Style(
											style.Width(w),
											style.Grow(colGrow),
											style.MinWidth(72),
											style.PaddingX(8),
											style.PaddingY(6),
											style.Align(style.Center),
											style.Justify(justify),
											style.BorderWidth(0, rightBorder, 0, 0),
											style.BorderColor(p.Line),
										).
										Children(func() {
											myui.Show(func() bool { return editingCellSig.Get() == cellKey && !ctx.ReadOnly }, func() {
												commitCell := func() {
													if editingCellSig.Peek() != cellKey {
														return
													}
													val := cellDraftSig.Peek()
													editingCellSig.Set("")
													mutateTable("setCell", int32(ri), int32(ci), &val)
												}
												inp := design.BareInput(cellDraftSig, p)
												inp.OnSubmit(commitCell)
												inp.AutoFocus().
													OnFocusLeave(commitCell).
													OnKey(func(ev myui.KeyEvent) bool {
														if ev.Key == myui.KeyEscape {
															editingCellSig.Set("")
															return true
														}
														return false
													})
												inp.Label(fmt.Sprintf("table-cell-input-%s-%d-%d", blk.ID, ri, ci)).
													Style(style.Width(style.Percent(100)), style.FontSize(13))
											}, func() {
												btn := myui.ButtonBase().Style(style.Width(style.Percent(100)), style.Justify(justify))
												if !ctx.ReadOnly {
													btn = btn.Style(style.Cursor(style.CursorText)).OnClick(func() {
														cellDraftSig.Set(cellText)
														editingCellSig.Set(cellKey)
													})
												}
												btn.Children(func() {
													if strings.TrimSpace(cellText) == "" {
														design.Text(" ", design.RoleBody, p, style.FontSize(13))
														return
													}
													if isNumCol {
														design.Text(cellText, design.RoleBody, p, style.FontSize(13), style.FontFeatures("tnum"))
														return
													}
													RenderInlineRichText(p, ctx, cellText, InlineTextStyle{
														FontSize:   13,
														LineHeight: 1.5,
														FontWeight: design.FontWeightRegular,
														TextColor:  p.Ink,
													})
												})
											})
										})
								}
							})
					}
				})
			})

			if !ctx.ReadOnly {
				ctx.actions = func(closeMenu func()) {
					design.ActionButtonWithIcon("add", locales.NotesRow(), design.ButtonGhost, p).
						Label("table-add-row-"+blk.ID).
						Style(style.Height(24), style.PaddingX(6)).
						OnClick(func() { closeMenu(); mutateTable("addRow", int32(len(tbl.Rows)), 0, nil) })
					design.ActionButtonWithIcon("add", locales.NotesCol(), design.ButtonGhost, p).
						Label("table-add-col-"+blk.ID).
						Style(style.Height(24), style.PaddingX(6)).
						OnClick(func() { closeMenu(); mutateTable("addCol", int32(colCount), 0, nil) })
					if len(tbl.Rows) > 1 {
						design.ActionButton(locales.NotesDeleteLastRow(), design.ButtonGhost, p).
							Label("table-del-row-"+blk.ID).
							Style(style.Height(24), style.PaddingX(6)).
							OnClick(func() { closeMenu(); mutateTable("deleteRow", int32(len(tbl.Rows)-1), 0, nil) })
					}
					if colCount > 1 {
						design.ActionButton(locales.NotesDeleteLastCol(), design.ButtonGhost, p).
							Label("table-del-col-"+blk.ID).
							Style(style.Height(24), style.PaddingX(6)).
							OnClick(func() { closeMenu(); mutateTable("deleteCol", int32(colCount-1), 0, nil) })
					}
				}
			}
		})
}

func tableJustify(a protocol.ColumnAlign) style.Alignment {
	switch a {
	case protocol.ColumnAlignCenter:
		return style.Center
	case protocol.ColumnAlignRight:
		return style.End
	default:
		return style.Start
	}
}

func renderBookmarkBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	urlStr := ""
	title := ""
	desc := ""
	if blk.Kind.Bookmark != nil {
		urlStr = strings.TrimSpace(blk.Kind.Bookmark.Url)
		if blk.Kind.Bookmark.Title != nil {
			title = strings.TrimSpace(*blk.Kind.Bookmark.Title)
		}
		if blk.Kind.Bookmark.Description != nil {
			desc = strings.TrimSpace(*blk.Kind.Bookmark.Description)
		}
	}
	if title == "" {
		title = urlStr
	}
	if title == "" {
		title = locales.NotesLink()
	}

	myui.ButtonBase().
		Label("block-bookmark-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Direction(style.Vertical),
			style.Padding(10),
			style.Gap(4),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			if ctx != nil && ctx.OnOpenURL != nil && urlStr != "" {
				ctx.OnOpenURL(urlStr)
			}
		}).
		Children(func() {
			myui.Text(title).Style(
				design.FontSans(),
				style.FontSize(13.5),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Ink),
			)
			if desc != "" {
				myui.Text(desc).Style(
					design.FontSans(),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			}
			if urlStr != "" {
				myui.Text(urlStr).Style(
					design.FontMono(),
					style.FontSize(11),
					style.TextColor(p.Accent),
				)
			}
		})
}

func renderTocBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	maxLevel := uint8(3)
	if blk.Kind.Toc != nil && blk.Kind.Toc.MaxLevel != nil && *blk.Kind.Toc.MaxLevel > 0 {
		maxLevel = *blk.Kind.Toc.MaxLevel
	}
	var entries []note.TocEntry
	if ctx != nil {
		entries = note.ExtractTocEntries(ctx.Blocks, maxLevel)
	}
	myui.Column().
		Label("block-toc-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(4),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Text("Table of Contents").Style(
				design.FontSans(),
				style.FontSize(11.5),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Muted),
			)
			if len(entries) == 0 {
				myui.Text("No headings yet").Style(
					design.FontSans(),
					style.FontSize(12),
					style.TextColor(p.Faint),
				)
				return
			}
			for _, e := range entries {
				cur := e
				indent := float32(max(0, int(cur.Level)-1)) * 14
				myui.ButtonBase().
					Label("toc-jump-"+cur.BlockID).
					Style(
						style.PaddingLeft(indent),
						style.PaddingY(2),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if ctx != nil && ctx.OnNavigateBlock != nil {
							ctx.OnNavigateBlock(cur.BlockID)
						}
					}).
					Children(func() {
						myui.Text(cur.Text).Style(
							design.FontSans(),
							style.FontSize(13),
							style.TextColor(p.Accent),
						)
					})
			}
		})
}

func renderPageBreakBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	title := ""
	notes := ""
	if blk.Kind.PageBreak != nil {
		if blk.Kind.PageBreak.Title != nil {
			title = strings.TrimSpace(*blk.Kind.PageBreak.Title)
		}
		if blk.Kind.PageBreak.SpeakerNotes != nil {
			notes = strings.TrimSpace(*blk.Kind.PageBreak.SpeakerNotes)
		}
	}
	slideNum := uint32(0)
	if ctx != nil {
		for _, se := range note.ComputeSlideIndices(ctx.Blocks) {
			if se.BlockID == blk.ID {
				slideNum = se.SlideIndex
				break
			}
		}
	}
	label := "Slide Break"
	if slideNum > 0 {
		label = fmt.Sprintf("Slide %d", slideNum)
	}
	if title != "" {
		label = label + " · " + title
	}

	myui.Column().
		Label("block-pageBreak-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.PaddingY(8),
			style.Gap(4),
		).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).
				Children(func() {
					myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
					design.Tag(label, design.TagToneInfo, p)
					myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
				})
			if notes != "" {
				myui.Text(notes).Style(
					design.FontSans(),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
				)
			}
		})
}
