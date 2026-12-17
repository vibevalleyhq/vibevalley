package rich

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/genui"
	"vibevalley.dev/vibevalley/gui/components/widget"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/pkg/markdown"
)

func renderStreamDocBlock(
	p design.Palette,
	sblk StreamDocBlock,
	openFence *markdown.TrailingOpenFence,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
	ctx mdRenderCtx,
) {
	if sblk.CustomKind == CustomLiveFence {
		body := sblk.Block.Code
		lang := sblk.LiveLang
		if openFence != nil {
			body = openFence.Body
			lang = openFence.Language
		}
		renderFencedCustomOrCode(p, lang, body, true, props, width, ctx)
		return
	}

	if sblk.CustomKind != CustomNone {
		renderFencedCustomOrCode(p, sblk.Block.Language, sblk.Block.Code, false, props, width, ctx)
		return
	}

	blk := sblk.Block
	switch blk.Kind {
	case markdown.BlockHeading:
		level := max(1, min(6, blk.Level))
		pt := props.Size.HeadingPt(level)
		lh := props.Size.HeadingLineHeightPt(level)
		mt, mb, pb := props.Size.HeadingMarginsPt(level)
		if ctx.isFirstBlock {
			mt = 0
		}
		weight := 600
		if level == 1 {
			weight = 700
		}
		fg := p.Ink
		if level == 6 {
			fg = p.Muted
		}
		attrs := []style.Attr{
			style.Width(style.Percent(100)),
			style.MarginTop(mt),
			style.MarginBottom(mb),
		}
		if pb > 0 {
			attrs = append(attrs, style.PaddingBottom(pb))
		}
		if props.Size.IsDoc() && (level == 1 || level == 2) {
			attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
		}
		myui.Column().Style(attrs...).Children(func() {
			renderRichInlines(p, blk.Inlines, pt, lh, weight, fg, props, dir, seenIssues, width)
		})

	case markdown.BlockParagraph:
		my := props.Size.ParagraphMyPt()
		if ctx.inListItem && !props.Size.IsDoc() {
			my = 0
		}
		fg := ctx.textColor
		if fg.A == 0 {
			fg = p.Ink
		}
		if my > 0 {
			myui.Box().Style(style.Width(style.Percent(100)), style.MarginY(my)).Children(func() {
				renderRichInlines(p, blk.Inlines, props.Size.BodyPt(), props.Size.LineHeightPt(), 400, fg, props, dir, seenIssues, width)
			})
		} else {
			renderRichInlines(p, blk.Inlines, props.Size.BodyPt(), props.Size.LineHeightPt(), 400, fg, props, dir, seenIssues, width)
		}

	case markdown.BlockCodeBlock:
		foldLines := 16
		if props.DisableCodeFold {
			foldLines = 0
		}
		myui.Box().Style(style.Width(style.Percent(100)), style.MarginY(4)).Children(func() {
			renderRichCodeBlock(p, ctx.streamEngine, ctx.blockIdx, blk.Language, blk.Code, ctx.frozen, false, foldLines, props)
		})

	case markdown.BlockBlockquote:
		renderBlockquoteOrAlert(p, blk, props, dir, seenIssues, taskCounter, width)
	case markdown.BlockList:
		renderListBlock(p, blk, props, dir, seenIssues, taskCounter, width)
	case markdown.BlockTable:
		renderTableBlock(p, blk, props, dir, seenIssues, width)

	case markdown.BlockThematicBreak:
		my := float32(8.0)
		if props.Size.IsDoc() {
			my = 16.0
		}
		myui.Box().Style(
			style.Height(1),
			style.MarginY(my),
			style.Width(style.Percent(100)),
			style.Background(p.Line),
		)

	case markdown.BlockMath:
		myui.Box().Style(
			style.Width(style.Percent(100)),
			style.MarginY(4),
			style.PaddingX(12),
			style.PaddingY(8),
			style.Radius(6),
			style.Background(p.CodeBg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			design.Text(blk.Math, design.RoleCode, p,
				style.FontSize(props.Size.BodyPt()-1),
				style.FixedLineHeight(props.Size.LineHeightPt()-2),
				style.TextColor(p.Ink),
			)
		})

	case markdown.BlockDetails:
		renderDetailsBlock(p, blk, props, dir, seenIssues, taskCounter, width)

	case markdown.BlockColumns:
		renderColumnsBlock(p, blk, props, dir, seenIssues, taskCounter, width)

	case markdown.BlockHTML:
		if strings.TrimSpace(blk.Raw) != "" {
			design.Text(strings.TrimSpace(blk.Raw), design.RoleCode, p,
				style.FontSize(props.Size.BodyPt()-1.5),
				style.TextColor(p.Muted),
			)
		}
	}
}

func renderDetailsBlock(
	p design.Palette,
	blk markdown.Block,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
) {
	openSig := myui.NewSignal(blk.Open)
	summary := strings.TrimSpace(blk.Summary)
	if summary == "" {
		summary = "Details"
	}
	innerW := max(float32(120), width-24)
	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.MarginY(4),
		style.Padding(8),
		style.Gap(6),
		style.Radius(design.DefaultRadii.MD),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.ButtonBase().Style(
			style.Direction(style.Horizontal),
			style.Align(style.Center),
			style.Gap(6),
			style.Cursor(style.CursorPointer),
		).Label(summary).OnClick(func() {
			openSig.Set(!openSig.Get())
		}).Children(func() {
			myui.Dynamic(func() {
				icon := "chevronRight"
				if openSig.Get() {
					icon = "chevronDown"
				}
				design.Icon(icon, 12, p.Muted)
			})
			design.Text(summary, design.RoleHeading, p)
		})
		myui.Dynamic(func() {
			if !openSig.Get() {
				return
			}
			myui.Column().Style(style.Width(style.Percent(100)), style.PaddingLeft(12), style.Gap(4)).Children(func() {
				for idx, ch := range blk.Children {
					renderStreamDocBlock(p, StreamDocBlock{Block: ch}, nil, props, dir, seenIssues, taskCounter, innerW, mdRenderCtx{
						textColor:    p.Ink,
						isFirstBlock: idx == 0,
					})
				}
			})
		})
	})
}

func renderColumnsBlock(
	p design.Palette,
	blk markdown.Block,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
) {
	if len(blk.Columns) == 0 {
		return
	}
	gap := float32(12)
	colW := max(float32(100), (width-gap*float32(len(blk.Columns)-1))/float32(len(blk.Columns)))
	myui.Row().Style(style.Width(style.Percent(100)), style.Gap(gap), style.Align(style.Start)).Children(func() {
		for _, col := range blk.Columns {
			grow := float32(1)
			if col.Width > 0 {
				grow = float32(col.Width)
			}
			c := col
			myui.Column().Style(style.Grow(grow), style.MinWidth(0), style.Gap(4)).Children(func() {
				for idx, ch := range c.Children {
					renderStreamDocBlock(p, StreamDocBlock{Block: ch}, nil, props, dir, seenIssues, taskCounter, colW, mdRenderCtx{
						textColor:    p.Ink,
						isFirstBlock: idx == 0,
					})
				}
			})
		}
	})
}

func renderStreamingBlockPlaceholder(p design.Palette, label string) {
	myui.Row().Style(
		style.Width(style.Percent(100)),
		style.MarginY(4),
		style.Padding(8, 12, 8, 12),
		style.Gap(8),
		style.Align(style.Center),
		style.Radius(8),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		design.StatusDot(6, p.Water)
		design.Text(label, design.RoleMuted, p)
	})
}

func renderFencedCustomOrCode(
	p design.Palette,
	lang, code string,
	streaming bool,
	props VvMarkdownProps,
	width float32,
	ctx mdRenderCtx,
) {
	foldLines := 16
	if streaming || props.DisableCodeFold {
		foldLines = 0
	}
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "kpi":
		raw := code
		if streaming {
			if repaired, ok := markdown.RepairPartialJSON(code); ok {
				raw = repaired
			} else {
				renderStreamingBlockPlaceholder(p, "Streaming KPI…")
				return
			}
		}
		renderKpiBlock(p, raw)
	case "callout":
		raw := code
		if streaming {
			if repaired, ok := markdown.RepairPartialJSON(code); ok {
				raw = repaired
			} else {
				renderStreamingBlockPlaceholder(p, "Streaming callout…")
				return
			}
		}
		renderCalloutBlock(p, raw)
	case "chart":
		widgets.ChartCard(p, code, "", width)
	case "mermaid":
		widgets.DiagramCard(p, code, width, props.OnDiagramPress)
	case "canvas":
		widgets.CanvasCard(p, code, width)
	case "genui":
		if props.AllowGenUI {
			genui.Render(p, genui.Props{
				Spec:           code,
				Streaming:      streaming,
				Width:          width,
				OnAction:       props.OnGenUIAction,
				RenderMarkdown: renderLeafMarkdown,
			})
			return
		}
		renderRichCodeBlock(p, ctx.streamEngine, ctx.blockIdx, "genui", code, ctx.frozen, streaming, foldLines, props)
	case "widget":
		if props.AllowWidget && !streaming {
			wProps := decodeFencedWidget(code, width, props)
			widget.Render(p, wProps)
			return
		}
		if streaming && props.AllowWidget {
			renderStreamingBlockPlaceholder(p, "Building interactive widget…")
			return
		}
		renderRichCodeBlock(p, ctx.streamEngine, ctx.blockIdx, "widget", code, ctx.frozen, streaming, foldLines, props)
	default:
		renderRichCodeBlock(p, ctx.streamEngine, ctx.blockIdx, lang, code, ctx.frozen, streaming, foldLines, props)
	}
}

func decodeFencedWidget(raw string, width float32, mdProps VvMarkdownProps) widget.Props {
	out := widget.Props{
		WidgetID:       "md_widget",
		Source:         raw,
		Width:          width,
		OnStateChange:  mdProps.OnWidgetStateChange,
		OnAction:       mdProps.OnWidgetAction,
		RenderMarkdown: renderLeafMarkdown,
	}
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") {
		return out
	}
	var env struct {
		Title    string                     `json:"title"`
		Source   string                     `json:"source"`
		Props    json.RawMessage            `json:"props"`
		State    map[string]json.RawMessage `json:"state"`
		TaskMode bool                       `json:"taskMode"`
	}
	if err := json.Unmarshal([]byte(trimmed), &env); err == nil && strings.TrimSpace(env.Source) != "" {
		out.Title = env.Title
		out.Source = env.Source
		out.PropsJSON = string(env.Props)
		out.InitialState = env.State
		out.TaskMode = env.TaskMode
	}
	return out
}

func renderKpiBlock(p design.Palette, raw string) {
	items, ok := markdown.ParseKpiFence(raw)
	if !ok {
		design.Text(strings.TrimSpace(raw), design.RoleBody, p)
		return
	}
	myui.Row().Style(style.Gap(8), style.Wrap(true), style.MarginY(4)).Children(func() {
		for _, item := range items {
			design.MetricCard(design.MetricCardOptions{
				Label: item.Label,
				Value: item.Value,
				Delta: strings.TrimSpace(item.Delta),
			}, p)
		}
	})
}

func renderCalloutBlock(p design.Palette, raw string) {
	callout, ok := markdown.ParseCalloutFence(raw)
	if !ok {
		design.Text(strings.TrimSpace(raw), design.RoleBody, p)
		return
	}
	design.CalloutBox(mapRichCalloutTone(callout.Tone), callout.Title, p, func() {
		if body := callout.EffectiveText(); strings.TrimSpace(body) != "" {
			design.Text(body, design.RoleBody, p, style.FixedLineHeight(20))
		}
	})
}

func mapRichCalloutTone(tone string) design.CalloutTone {
	switch strings.ToLower(strings.TrimSpace(tone)) {
	case "tip":
		return design.CalloutTip
	case "ok", "success", "positive":
		return design.CalloutSuccess
	case "warn", "warning":
		return design.CalloutWarning
	case "danger", "bad", "error", "caution":
		return design.CalloutDanger
	default:
		return design.CalloutInfo
	}
}

func alertIconName(kind markdown.AlertKind) string {
	switch kind {
	case markdown.AlertTip:
		return "idea"
	case markdown.AlertImportant:
		return "bolt"
	case markdown.AlertWarning, markdown.AlertCaution:
		return "warn"
	default:
		return "info"
	}
}

func renderBlockquoteOrAlert(
	p design.Palette,
	blk markdown.Block,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
) {
	isDoc := props.Size.IsDoc()
	if alertKind, restChildren, ok := markdown.ExtractAlert(blk.Children); ok {
		tone := mapRichCalloutTone(string(alertKind))
		_, _, titleFG := design.CalloutColors(tone, p)
		innerW := max(float32(120), width-28)
		design.CalloutBox(tone, "", p, func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
				design.Icon(alertIconName(alertKind), 12, titleFG)
				design.Text(strings.ToUpper(string(alertKind)), design.RoleCaption, p,
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(titleFG),
				)
			})
			for idx, ch := range restChildren {
				renderStreamDocBlock(p, StreamDocBlock{Block: ch}, nil, props, dir, seenIssues, taskCounter, innerW, mdRenderCtx{
					textColor:    p.Ink,
					isFirstBlock: idx == 0,
				})
			}
		})
		return
	}

	innerW := max(float32(120), width-20)
	barColor := p.LineStrong
	borderL := float32(2.5)
	my, pl, pr, py, rad := float32(4), float32(12), float32(4), float32(2), float32(4)
	bg := style.Transparent
	if isDoc {
		borderL = 3
		my, pl, pr, py, rad = 8, 14, 12, 6, 6
		bg = p.Side
	}
	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.MarginY(my),
		style.Padding(py, pr, py, pl),
		style.Gap(4),
		style.Radius(0, rad, rad, 0),
		style.Background(bg),
		style.BorderWidth(0, 0, 0, borderL),
		style.BorderColor(barColor),
	).Children(func() {
		for idx, ch := range blk.Children {
			renderStreamDocBlock(p, StreamDocBlock{Block: ch}, nil, props, dir, seenIssues, taskCounter, innerW, mdRenderCtx{
				textColor:    p.Muted,
				inBlockquote: true,
				isFirstBlock: idx == 0,
			})
		}
	})
}

func renderListBlock(
	p design.Palette,
	blk markdown.Block,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
) {
	startIdx := blk.Start
	if startIdx <= 0 {
		startIdx = 1
	}
	isDoc := props.Size.IsDoc()
	innerW := max(float32(100), width-36)
	listMy, listPl, itemGap := float32(4.0), float32(0.0), float32(3.0)
	if isDoc {
		listMy, listPl, itemGap = 6.0, 6.0, 5.0
	}

	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.MarginY(listMy),
		style.PaddingLeft(listPl),
		style.Gap(itemGap),
	).Children(func() {
		for idx, item := range blk.Items {
			it := item
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.MarginY(props.Size.ListItemMyPt()),
				style.Gap(6),
				style.Align(style.Start),
			).Children(func() {
				if it.Task {
					taskIdx := *taskCounter
					*taskCounter++
					checked := it.Checked
					boxBg := p.Page
					boxBorder := p.LineStrong
					if checked {
						boxBg = p.OkSoft
						boxBorder = p.Accent.Alpha(0.45)
					}
					btnAttrs := []style.Attr{
						style.Width(16),
						style.Height(16),
						style.MarginTop(max(0, (props.Size.LineHeightPt()-16)/2)),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(4),
						style.Background(boxBg),
						style.BorderWidth(1),
						style.BorderColor(boxBorder),
					}
					if props.OnTaskPress != nil {
						btnAttrs = append(btnAttrs, style.Cursor(style.CursorPointer), style.Hover(style.BorderColor(p.Accent)))
					}
					btn := myui.ButtonBase().Style(btnAttrs...).Label(fmt.Sprintf("task-%d", taskIdx))
					if props.OnTaskPress != nil {
						btn = btn.OnClick(func() {
							props.OnTaskPress(VvTaskPressEvent{
								Index:   taskIdx,
								Checked: !checked,
							})
						})
					}
					btn.Children(func() {
						if checked {
							design.IconWithOptions("check", design.IconOptions{Size: 11, Color: p.OkInk, Still: true})
						}
					})
				} else {
					marker := "•"
					markerW := float32(16)
					align := style.Center
					if blk.Ordered {
						num := startIdx + idx
						marker = fmt.Sprintf("%d.", num)
						switch {
						case num >= 100:
							markerW = 32
						case num >= 10:
							markerW = 26
						default:
							markerW = 22
						}
						align = style.End
					}
					design.Text(marker, design.RoleMuted, p,
						style.Width(markerW),
						style.NoShrink(true),
						style.TextAlign(align),
						style.FontSize(props.Size.BodyPt()),
						style.FixedLineHeight(props.Size.LineHeightPt()),
						style.NoWrap(true),
					)
				}

				itemColor := p.Ink
				if it.Task && it.Checked {
					itemColor = p.Muted
				}
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					for bIdx, childBlk := range it.Blocks {
						renderStreamDocBlock(p, StreamDocBlock{Block: childBlk}, nil, props, dir, seenIssues, taskCounter, innerW, mdRenderCtx{
							textColor:    itemColor,
							inListItem:   true,
							isFirstBlock: bIdx == 0,
						})
					}
				})
			})
		}
	})
}

func renderTableBlock(
	p design.Palette,
	blk markdown.Block,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	width float32,
) {
	isDoc := props.Size.IsDoc()
	cellSize, headSize, cellLH := float32(13.0), float32(12.5), float32(19.5)
	cellPX, cellPY, rad, tableMy := float32(10.0), float32(6.0), float32(6.0), float32(7.0)
	if isDoc {
		cellSize, headSize, cellLH = 13.5, 13.0, 21.0
		cellPX, cellPY, rad, tableMy = 14.0, 9.0, 8.0, 10.0
	}
	colCount := len(blk.Header)
	for _, row := range blk.Rows {
		if len(row) > colCount {
			colCount = len(row)
		}
	}
	colCount = max(1, colCount)
	wideTable := colCount >= 5
	cellW := max(float32(90), (width-24)/float32(colCount))
	if wideTable {
		cellW = max(cellW, 120)
	}

	renderTableInner := func() {
		tableAttrs := []style.Attr{style.Width(style.Percent(100))}
		if wideTable {
			tableAttrs = []style.Attr{style.MinWidth(cellW * float32(colCount))}
		}
		myui.Column().Style(tableAttrs...).Children(func() {
			if len(blk.Header) > 0 {
				myui.Row().Style(
					style.Width(style.Percent(100)),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).Children(func() {
					for i := 0; i < colCount; i++ {
						align := markdownTableAlign(blk.Alignments, i)
						cellAttrs := []style.Attr{
							style.Grow(1),
							style.MinWidth(0),
							style.PaddingX(cellPX),
							style.PaddingY(cellPY),
							style.Align(align),
						}
						if i+1 < colCount {
							cellAttrs = append(cellAttrs, style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line))
						}
						myui.Column().Style(cellAttrs...).Children(func() {
							if i < len(blk.Header) {
								renderRichInlinesAligned(p, blk.Header[i].Inlines, headSize, cellLH, 600, p.Ink, align, props, dir, seenIssues, cellW)
							}
						})
					}
				})
			}
			for rIdx, row := range blk.Rows {
				rowAttrs := []style.Attr{style.Width(style.Percent(100))}
				if rIdx%2 == 1 {
					rowAttrs = append(rowAttrs, style.Background(p.Side.Alpha(0.45)))
				}
				if rIdx+1 < len(blk.Rows) {
					rowAttrs = append(rowAttrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
				}
				myui.Row().Style(rowAttrs...).Children(func() {
					for i := 0; i < colCount; i++ {
						align := markdownTableAlign(blk.Alignments, i)
						cellAttrs := []style.Attr{
							style.Grow(1),
							style.MinWidth(0),
							style.PaddingX(cellPX),
							style.PaddingY(cellPY),
							style.Align(align),
						}
						if i+1 < colCount {
							cellAttrs = append(cellAttrs, style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line))
						}
						myui.Column().Style(cellAttrs...).Children(func() {
							if i < len(row) {
								renderRichInlinesAligned(p, row[i].Inlines, cellSize, cellLH, 400, p.Ink, align, props, dir, seenIssues, cellW)
							}
						})
					}
				})
			}
		})
	}

	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.MarginY(tableMy),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(rad),
		style.Overflow(style.Clip),
	).Children(func() {
		if wideTable {
			myui.ScrollView().Style(style.Width(style.Percent(100)), style.Overflow(style.Scroll)).Children(renderTableInner)
		} else {
			renderTableInner()
		}
	})
}

func markdownTableAlign(aligns []markdown.TableAlign, idx int) style.Alignment {
	if idx < 0 || idx >= len(aligns) {
		return style.Start
	}
	switch aligns[idx] {
	case markdown.AlignCenter:
		return style.Center
	case markdown.AlignRight:
		return style.End
	default:
		return style.Start
	}
}
