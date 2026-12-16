package blockeditor

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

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
					style.Gap(10),
				).
				Children(func() {
					for i := range cols {
						renderColumnBlock(p, ctx, cols[i], depth+1)
					}
				})
			if !ctx.ReadOnly && ctx.OnUpdateBlock != nil && len(cols) < 4 {
				myui.Row().Style(style.Gap(6), style.Opacity(0), style.GroupHover(style.Opacity(1))).Children(func() {
					design.ActionButton("+ "+locales.NotesAddColumn(), design.ButtonGhost, p).
						Label("columns-add-"+blk.ID).
						Style(style.Height(22), style.PaddingX(8)).
						OnClick(func() {
							ctx.OnUpdateBlock(note.InsertColumnAt(&cur, len(cols)))
						})
				})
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
								style.PaddingX(10),
								style.PaddingY(7),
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
										Style(style.Width(style.Percent(100)), style.FontSize(12.5))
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
											design.Text(hText, design.RoleHeading, p, style.FontSize(12.5))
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
											style.PaddingX(10),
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
													Style(style.Width(style.Percent(100)), style.FontSize(12.5))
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

			// Table controls footer (quiet in read state, revealed on block hover)
			if !ctx.ReadOnly {
				myui.Row().
					Style(
						style.Width(style.Percent(100)),
						style.PaddingX(8),
						style.PaddingY(4),
						style.Gap(6),
						style.Background(p.Side.Alpha(0.6)),
						style.Opacity(0),
						style.GroupHover(style.Opacity(1)),
					).
					Children(func() {
						design.ActionButton("+ "+locales.NotesRow(), design.ButtonGhost, p).
							Label("table-add-row-"+blk.ID).
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() { mutateTable("addRow", int32(len(tbl.Rows)), 0, nil) })
						design.ActionButton("+ "+locales.NotesCol(), design.ButtonGhost, p).
							Label("table-add-col-"+blk.ID).
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() { mutateTable("addCol", int32(colCount), 0, nil) })
						if len(tbl.Rows) > 1 {
							design.ActionButton(locales.NotesDeleteLastRow(), design.ButtonGhost, p).
								Label("table-del-row-"+blk.ID).
								Style(style.Height(22), style.PaddingX(6)).
								OnClick(func() { mutateTable("deleteRow", int32(len(tbl.Rows)-1), 0, nil) })
						}
						if colCount > 1 {
							design.ActionButton(locales.NotesDeleteLastCol(), design.ButtonGhost, p).
								Label("table-del-col-"+blk.ID).
								Style(style.Height(22), style.PaddingX(6)).
								OnClick(func() { mutateTable("deleteCol", int32(colCount-1), 0, nil) })
						}
					})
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
							style.FontSize(12.5),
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
