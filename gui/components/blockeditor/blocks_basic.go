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

type tableBlockRenderer struct {
	p              design.Palette
	ctx            *DocContext
	blk            protocol.DocBlock
	tbl            *protocol.BlockTable
	cur            protocol.DocBlock
	colCount       int
	colWidths      []int32
	sortSig        *myui.Signal[TableSortState]
	editingCellSig *myui.Signal[string]
	cellDraftSig   *myui.Signal[string]
}

type tableColMetrics struct {
	width       float32
	grow        float32
	justify     style.Alignment
	rightBorder float32
	isNumeric   bool
}

func newTableBlockRenderer(p design.Palette, ctx *DocContext, blk protocol.DocBlock) *tableBlockRenderer {
	tbl := blk.Kind.Table
	colCount := max(1, len(tbl.Headers))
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
	return &tableBlockRenderer{
		p:              p,
		ctx:            ctx,
		blk:            blk,
		tbl:            tbl,
		cur:            blk,
		colCount:       colCount,
		colWidths:      note.ComputeTableColumnWidths(colCount, explicitWidths, 680, 84, 240, weights),
		sortSig:        myui.NewSignal(TableSortState{Column: -1, Descending: false}),
		editingCellSig: myui.NewSignal(""), // "h:<col>" or "r:<row>:<col>"
		cellDraftSig:   myui.NewSignal(""),
	}
}

func (tr *tableBlockRenderer) mutate(op string, a, b int32, text *string) {
	if tr.ctx.OnTableMutate != nil {
		tr.ctx.OnTableMutate(tr.blk.ID, op, a, b, text)
		return
	}
	if tr.ctx.OnUpdateBlock != nil {
		tr.ctx.OnUpdateBlock(note.MutateTableBlock(&tr.cur, op, a, b, text))
	}
}

func (tr *tableBlockRenderer) colMetrics(ci int) tableColMetrics {
	w := float32(120)
	if ci < len(tr.colWidths) && tr.colWidths[ci] > 0 {
		w = float32(tr.colWidths[ci])
	}
	colGrow := float32(1)
	if w > 0 {
		colGrow = w / 100
	}
	var alignPtr *protocol.ColumnAlign
	if tr.tbl.Alignments != nil && ci < len(*tr.tbl.Alignments) {
		a := (*tr.tbl.Alignments)[ci]
		alignPtr = &a
	}
	isNumeric := note.IsNumericTableColumn(tr.tbl.Rows, ci)
	effAlign := note.EffectiveTableAlignment(alignPtr, isNumeric)
	rightBorder := float32(1)
	if ci == tr.colCount-1 {
		rightBorder = 0
	}
	return tableColMetrics{
		width:       w,
		grow:        colGrow,
		justify:     tableJustify(effAlign),
		rightBorder: rightBorder,
		isNumeric:   isNumeric,
	}
}

func (tr *tableBlockRenderer) renderInlineInput(cellKey, label string, onCommit func(val string)) {
	commit := func() {
		if tr.editingCellSig.Peek() != cellKey {
			return
		}
		val := tr.cellDraftSig.Peek()
		tr.editingCellSig.Set("")
		onCommit(val)
	}
	inp := design.BareInput(tr.cellDraftSig, tr.p)
	inp.OnSubmit(commit)
	inp.AutoFocus().
		OnFocusLeave(commit).
		OnKey(func(ev myui.KeyEvent) bool {
			if ev.Key == myui.KeyEscape {
				tr.editingCellSig.Set("")
				return true
			}
			return false
		})
	inp.Label(label).Style(style.Width(style.Percent(100)), style.FontSize(13))
}

func (tr *tableBlockRenderer) renderHeaderRow() {
	myui.Row().
		Style(
			style.Width(style.Percent(100)),
			style.Background(tr.p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(tr.p.Line),
		).
		Children(func() {
			for ci := range tr.colCount {
				tr.renderHeaderCell(ci)
			}
		})
}

func (tr *tableBlockRenderer) renderHeaderCell(ci int) {
	hText := ""
	if ci < len(tr.tbl.Headers) {
		hText = tr.tbl.Headers[ci]
	}
	m := tr.colMetrics(ci)
	cellKey := fmt.Sprintf("h:%d", ci)

	myui.Row().
		Label(fmt.Sprintf("table-hdr-%s-%d", tr.blk.ID, ci)).
		Style(
			style.Width(m.width),
			style.Grow(m.grow),
			style.MinWidth(72),
			style.PaddingX(8),
			style.PaddingY(6),
			style.Align(style.Center),
			style.Justify(m.justify),
			style.Gap(4),
			style.BorderWidth(0, m.rightBorder, 0, 0),
			style.BorderColor(tr.p.Line),
		).
		Children(func() {
			myui.Show(func() bool { return tr.editingCellSig.Get() == cellKey && !tr.ctx.ReadOnly }, func() {
				tr.renderInlineInput(cellKey, fmt.Sprintf("table-hdr-input-%s-%d", tr.blk.ID, ci), func(val string) {
					tr.mutate("setHeader", int32(ci), 0, &val)
				})
			}, func() {
				if !tr.ctx.ReadOnly {
					design.CompactIconButton("edit", locales.CommonEdit(), design.CompactToneDefault, tr.p).
						Label(fmt.Sprintf("table-rename-%s-%d", tr.blk.ID, ci)).
						OnClick(func() {
							tr.cellDraftSig.Set(hText)
							tr.editingCellSig.Set(cellKey)
						})
				}
				myui.ButtonBase().Label(fmt.Sprintf("table-sort-%s-%d", tr.blk.ID, ci)).
					Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(4), style.Cursor(style.CursorPointer)).
					OnClick(func() {
						tr.sortSig.Set(NextTableSortState(tr.sortSig.Peek(), ci))
					}).
					Children(func() {
						design.Text(hText, design.RoleHeading, tr.p, style.FontSize(13))
						myui.Dynamic(func() {
							st := tr.sortSig.Get()
							if st.Column != ci {
								return
							}
							iconName := "moveUp"
							if st.Descending {
								iconName = "moveDown"
							}
							design.Icon(iconName, 10, tr.p.Accent)
						})
					})
			})
		})
}

func (tr *tableBlockRenderer) renderBodyRows() {
	myui.DynamicOn(tr.sortSig.Get, func(st TableSortState) {
		var sortCol *int
		if st.Column >= 0 {
			sc := st.Column
			sortCol = &sc
		}
		order := note.ResolveTableRowOrder(tr.tbl.Rows, tr.colCount, sortCol, st.Descending)
		myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
			for rowVisIdx, origRowU32 := range order {
				ri := int(origRowU32)
				if ri < 0 || ri >= len(tr.tbl.Rows) {
					continue
				}
				tr.renderBodyRow(rowVisIdx, ri, rowVisIdx == len(order)-1)
			}
		})
	})
}

func (tr *tableBlockRenderer) renderBodyRow(rowVisIdx, ri int, isLast bool) {
	row := tr.tbl.Rows[ri]
	rowBg := style.Transparent
	if rowVisIdx%2 == 1 {
		rowBg = tr.p.Side.Alpha(0.45)
	}
	bottomBorder := float32(1)
	if isLast && tr.ctx.ReadOnly {
		bottomBorder = 0
	}
	myui.Row().
		Label(fmt.Sprintf("table-row-%s-%d", tr.blk.ID, ri)).
		Style(
			style.Width(style.Percent(100)),
			style.Background(rowBg),
			style.BorderWidth(0, 0, bottomBorder, 0),
			style.BorderColor(tr.p.Line),
		).
		Children(func() {
			for ci := range tr.colCount {
				cellText := ""
				if ci < len(row) {
					cellText = row[ci]
				}
				tr.renderBodyCell(ri, ci, cellText)
			}
		})
}

func (tr *tableBlockRenderer) renderBodyCell(ri, ci int, cellText string) {
	m := tr.colMetrics(ci)
	cellKey := fmt.Sprintf("r:%d:%d", ri, ci)

	myui.Row().
		Label(fmt.Sprintf("table-cell-%s-%d-%d", tr.blk.ID, ri, ci)).
		Style(
			style.Width(m.width),
			style.Grow(m.grow),
			style.MinWidth(72),
			style.PaddingX(8),
			style.PaddingY(6),
			style.Align(style.Center),
			style.Justify(m.justify),
			style.BorderWidth(0, m.rightBorder, 0, 0),
			style.BorderColor(tr.p.Line),
		).
		Children(func() {
			myui.Show(func() bool { return tr.editingCellSig.Get() == cellKey && !tr.ctx.ReadOnly }, func() {
				tr.renderInlineInput(cellKey, fmt.Sprintf("table-cell-input-%s-%d-%d", tr.blk.ID, ri, ci), func(val string) {
					tr.mutate("setCell", int32(ri), int32(ci), &val)
				})
			}, func() {
				btn := myui.ButtonBase().Style(style.Width(style.Percent(100)), style.Justify(m.justify))
				if !tr.ctx.ReadOnly {
					btn = btn.Style(style.Cursor(style.CursorText)).OnClick(func() {
						tr.cellDraftSig.Set(cellText)
						tr.editingCellSig.Set(cellKey)
					})
				}
				btn.Children(func() {
					if strings.TrimSpace(cellText) == "" {
						design.Text(" ", design.RoleBody, tr.p, style.FontSize(13))
						return
					}
					if m.isNumeric {
						design.Text(cellText, design.RoleBody, tr.p, style.FontSize(13), style.FontFeatures("tnum"))
						return
					}
					RenderInlineRichText(tr.p, tr.ctx, cellText, InlineTextStyle{
						FontSize:   13,
						LineHeight: 1.5,
						FontWeight: design.FontWeightRegular,
						TextColor:  tr.p.Ink,
					})
				})
			})
		})
}

func (tr *tableBlockRenderer) attachMenuActions() {
	if tr.ctx.ReadOnly {
		return
	}
	tr.ctx.actions = func(closeMenu func()) {
		design.ActionButtonWithIcon("add", locales.NotesRow(), design.ButtonGhost, tr.p).
			Label("table-add-row-"+tr.blk.ID).
			Style(style.Height(24), style.PaddingX(6)).
			OnClick(func() { closeMenu(); tr.mutate("addRow", int32(len(tr.tbl.Rows)), 0, nil) })
		design.ActionButtonWithIcon("add", locales.NotesCol(), design.ButtonGhost, tr.p).
			Label("table-add-col-"+tr.blk.ID).
			Style(style.Height(24), style.PaddingX(6)).
			OnClick(func() { closeMenu(); tr.mutate("addCol", int32(tr.colCount), 0, nil) })
		if len(tr.tbl.Rows) > 1 {
			design.ActionButton(locales.NotesDeleteLastRow(), design.ButtonGhost, tr.p).
				Label("table-del-row-"+tr.blk.ID).
				Style(style.Height(24), style.PaddingX(6)).
				OnClick(func() { closeMenu(); tr.mutate("deleteRow", int32(len(tr.tbl.Rows)-1), 0, nil) })
		}
		if tr.colCount > 1 {
			design.ActionButton(locales.NotesDeleteLastCol(), design.ButtonGhost, tr.p).
				Label("table-del-col-"+tr.blk.ID).
				Style(style.Height(24), style.PaddingX(6)).
				OnClick(func() { closeMenu(); tr.mutate("deleteCol", int32(tr.colCount-1), 0, nil) })
		}
	}
}

func renderTableBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	if blk.Kind.Table == nil {
		return
	}
	tr := newTableBlockRenderer(p, ctx, blk)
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
			tr.renderHeaderRow()
			tr.renderBodyRows()
			tr.attachMenuActions()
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
