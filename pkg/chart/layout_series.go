package chart

import "math"

func drawYGridlines(sink drawSink, plot Rect, yScale *intNumericScale, yAxis *AxisSpec, tokens *paintTokens) {
	if yAxis.Gridlines != nil && !*yAxis.Gridlines {
		return
	}
	sink.openGroup("grid")
	for _, tick := range yScale.Ticks {
		py := yScale.Map(tick, plot.Bottom(), plot.Y)
		if py < plot.Y-1.0 || py > plot.Bottom()+1.0 {
			continue
		}
		sink.line(plot.X, py, plot.Right(), py, paintStroke(tokens.grid, 1.0))
	}
	sink.closeGroup()
}

func drawXGridlines(sink drawSink, plot Rect, xScale *intNumericScale, xAxis *AxisSpec, defaultOn bool, tokens *paintTokens) {
	enabled := defaultOn
	if xAxis.Gridlines != nil {
		enabled = *xAxis.Gridlines
	}
	if !enabled {
		return
	}
	sink.openGroup("grid-x")
	for _, tick := range xScale.Ticks {
		px := xScale.Map(tick, plot.X, plot.Right())
		if px < plot.X-1.0 || px > plot.Right()+1.0 {
			continue
		}
		sink.line(px, plot.Y, px, plot.Bottom(), paintStroke(tokens.grid, 1.0))
	}
	sink.closeGroup()
}

func drawLeftYAxis(sink drawSink, plot Rect, contentLeft float64, yScale *intNumericScale, yAxis *AxisSpec, tokens *paintTokens) {
	sink.openGroup("y-axis")
	sink.line(plot.X, plot.Y, plot.X, plot.Bottom(), paintStroke(tokens.axis, 1.0))
	for i, tick := range yScale.Ticks {
		if i >= len(yScale.TickLabels) {
			break
		}
		py := yScale.Map(tick, plot.Bottom(), plot.Y)
		if py < plot.Y-1.0 || py > plot.Bottom()+1.0 {
			continue
		}
		sink.line(plot.X-4.0, py, plot.X, py, paintStroke(tokens.axis, 1.0))
		sink.text(
			plot.X-7.0,
			py,
			yScale.TickLabels[i],
			newTextStyle(tokens.textFaint, tickFont).withAnchor(textAnchorEnd).withBaseline(baselineCentral),
		)
	}
	if yAxis.Label != nil && *yAxis.Label != "" {
		sink.text(
			contentLeft+axisTitleFont*0.65,
			plot.CenterY(),
			*yAxis.Label,
			newTextStyle(tokens.textMuted, axisTitleFont).withAnchor(textAnchorMiddle).withBaseline(baselineCentral).withRotate(-90.0),
		)
	}
	sink.closeGroup()
}

func drawRightYAxis(sink drawSink, plot Rect, contentRight float64, y2Scale *intNumericScale, y2Axis *AxisSpec, tokens *paintTokens) {
	sink.openGroup("y2-axis")
	sink.line(plot.Right(), plot.Y, plot.Right(), plot.Bottom(), paintStroke(tokens.axis, 1.0))
	for i, tick := range y2Scale.Ticks {
		if i >= len(y2Scale.TickLabels) {
			break
		}
		py := y2Scale.Map(tick, plot.Bottom(), plot.Y)
		if py < plot.Y-1.0 || py > plot.Bottom()+1.0 {
			continue
		}
		sink.line(plot.Right(), py, plot.Right()+4.0, py, paintStroke(tokens.axis, 1.0))
		sink.text(
			plot.Right()+7.0,
			py,
			y2Scale.TickLabels[i],
			newTextStyle(tokens.textFaint, tickFont).withBaseline(baselineCentral),
		)
	}
	if y2Axis.Label != nil && *y2Axis.Label != "" {
		sink.text(
			contentRight-axisTitleFont*0.65,
			plot.CenterY(),
			*y2Axis.Label,
			newTextStyle(tokens.textMuted, axisTitleFont).withAnchor(textAnchorMiddle).withBaseline(baselineCentral).withRotate(90.0),
		)
	}
	sink.closeGroup()
}

func drawCategoryXAxis(sink drawSink, plot Rect, categories []string, plan *categoryXPlan, xAxis *AxisSpec, centerInSlot bool, ctx drawCtx) {
	sink.openGroup("x-axis")
	sink.line(plot.X, plot.Bottom(), plot.Right(), plot.Bottom(), paintStroke(ctx.tokens.axis, 1.0))

	count := len(categories)
	lastIdx := max(count-1, 0)
	for idx, cat := range categories {
		if idx%plan.Stride != 0 && idx != lastIdx {
			continue
		}
		if plan.Stride > 1 && idx == lastIdx && idx%plan.Stride != 0 && (idx%plan.Stride)*2 < plan.Stride {
			continue
		}

		px := categoryXCenter(plot, idx, count, centerInSlot)
		sink.line(px, plot.Bottom(), px, plot.Bottom()+4.0, paintStroke(ctx.tokens.axis, 1.0))

		label := truncateText(cat, plan.MaxLabelPx, tickFont, false, ctx.measurer)
		if plan.RotationDeg != nil {
			sink.text(
				px+2.0,
				plot.Bottom()+10.0,
				label,
				newTextStyle(ctx.tokens.textFaint, tickFont).withAnchor(textAnchorEnd).withBaseline(baselineHanging).withRotate(*plan.RotationDeg),
			)
		} else {
			sink.text(
				px,
				plot.Bottom()+7.0,
				label,
				newTextStyle(ctx.tokens.textFaint, tickFont).withAnchor(textAnchorMiddle).withBaseline(baselineHanging),
			)
		}
	}

	if xAxis.Label != nil && *xAxis.Label != "" {
		sink.text(
			plot.CenterX(),
			plot.Bottom()+plan.LabelHeight+16.0,
			*xAxis.Label,
			newTextStyle(ctx.tokens.textMuted, axisTitleFont).withAnchor(textAnchorMiddle),
		)
	}
	sink.closeGroup()
}

func drawNumericXAxis(sink drawSink, plot Rect, xScale *intNumericScale, xAxis *AxisSpec, ctx drawCtx) {
	sink.openGroup("x-axis")
	sink.line(plot.X, plot.Bottom(), plot.Right(), plot.Bottom(), paintStroke(ctx.tokens.axis, 1.0))

	lastRight := math.Inf(-1)
	for i, tick := range xScale.Ticks {
		if i >= len(xScale.TickLabels) {
			break
		}
		label := xScale.TickLabels[i]
		px := xScale.Map(tick, plot.X, plot.Right())
		if px < plot.X-1.0 || px > plot.Right()+1.0 {
			continue
		}
		sink.line(px, plot.Bottom(), px, plot.Bottom()+4.0, paintStroke(ctx.tokens.axis, 1.0))
		w := ctx.measurer.Measure(label, tickFont, false).Width
		left := px - w*0.5
		if left >= lastRight+6.0 {
			sink.text(
				px,
				plot.Bottom()+7.0,
				label,
				newTextStyle(ctx.tokens.textFaint, tickFont).withAnchor(textAnchorMiddle).withBaseline(baselineHanging),
			)
			lastRight = px + w*0.5
		}
	}

	if xAxis.Label != nil && *xAxis.Label != "" {
		sink.text(
			plot.CenterX(),
			plot.Bottom()+tickFont*1.45+18.0,
			*xAxis.Label,
			newTextStyle(ctx.tokens.textMuted, axisTitleFont).withAnchor(textAnchorMiddle),
		)
	}
	sink.closeGroup()
}

func drawCategoryYAxis(sink drawSink, plot Rect, contentLeft float64, categories []string, maxLabelPx float64, yAxis *AxisSpec, ctx drawCtx) {
	sink.openGroup("y-axis")
	sink.line(plot.X, plot.Y, plot.X, plot.Bottom(), paintStroke(ctx.tokens.axis, 1.0))

	count := max(len(categories), 1)
	slotH := plot.Height / float64(count)
	for idx, cat := range categories {
		cy := plot.Y + (float64(idx)+0.5)*slotH
		sink.line(plot.X-4.0, cy, plot.X, cy, paintStroke(ctx.tokens.axis, 1.0))
		label := truncateText(cat, maxLabelPx, tickFont, false, ctx.measurer)
		sink.text(
			plot.X-7.0,
			cy,
			label,
			newTextStyle(ctx.tokens.textFaint, tickFont).withAnchor(textAnchorEnd).withBaseline(baselineCentral),
		)
	}

	if yAxis.Label != nil && *yAxis.Label != "" {
		sink.text(
			contentLeft+axisTitleFont*0.65,
			plot.CenterY(),
			*yAxis.Label,
			newTextStyle(ctx.tokens.textMuted, axisTitleFont).withAnchor(textAnchorMiddle).withBaseline(baselineCentral).withRotate(-90.0),
		)
	}
	sink.closeGroup()
}

func categoryXCenter(plot Rect, idx, count int, centerInSlot bool) float64 {
	if count <= 1 {
		return plot.CenterX()
	}
	if centerInSlot {
		slot := plot.Width / float64(count)
		return plot.X + (float64(idx)+0.5)*slot
	}
	pad := (plot.Width / float64(count)) * 0.35
	inner := math.Max(plot.Width-pad*2.0, 1.0)
	return plot.X + pad + inner*(float64(idx)/float64(count-1))
}

type xAxisMapping struct {
	categories   []string
	centerInSlot bool
	numericScale *intNumericScale
}

func (m xAxisMapping) resolve(xref XRef, plot Rect) (float64, bool) {
	if m.numericScale != nil {
		if xref.IsNumber {
			return m.numericScale.Map(xref.Number, plot.X, plot.Right()), true
		}
		return 0, false
	}
	if !xref.IsNumber {
		for idx, c := range m.categories {
			if c == xref.Category {
				return categoryXCenter(plot, idx, len(m.categories), m.centerInSlot), true
			}
		}
		return 0, false
	}
	if xref.Number < 0.0 || xref.Number >= float64(len(m.categories)) {
		return 0, false
	}
	idx := int(math.Round(xref.Number))
	if idx >= len(m.categories) {
		idx = len(m.categories) - 1
	}
	if idx < 0 {
		idx = 0
	}
	return categoryXCenter(plot, idx, len(m.categories), m.centerInSlot), true
}

type annotationScales struct {
	xMap   xAxisMapping
	yLeft  *intNumericScale
	yRight *intNumericScale
}

func drawAnnotationsBack(sink drawSink, plot Rect, annotations []Annotation, scales *annotationScales, tokens *paintTokens) {
	hasBands := false
	for i := range annotations {
		if annotations[i].Type == AnnotationHorizontalBand || annotations[i].Type == AnnotationVerticalBand {
			hasBands = true
			break
		}
	}
	if !hasBands {
		return
	}

	sink.openGroup("annotations-back")
	for i := range annotations {
		ann := &annotations[i]
		switch ann.Type {
		case AnnotationHorizontalBand:
			scale := scales.yLeft
			if ann.Axis.effectiveOr(ValueAxisLeft) == ValueAxisRight && scales.yRight != nil {
				scale = scales.yRight
			}
			y1 := scale.Map(ann.From, plot.Bottom(), plot.Y)
			y2 := scale.Map(ann.To, plot.Bottom(), plot.Y)
			top := clampFloat(math.Min(y1, y2), plot.Y, plot.Bottom())
			bot := clampFloat(math.Max(y1, y2), plot.Y, plot.Bottom())
			h := bot - top
			if h > 0.5 {
				fill := resolveAnnColor(ann.Color, tokens)
				op := 0.12
				if ann.Opacity != nil {
					op = *ann.Opacity
				}
				sink.rect(plot.X, top, plot.Width, h, 0, false, paintFill(fill).withFillOpacity(op))
				if ann.Label != nil && *ann.Label != "" {
					sink.text(plot.Right()-6.0, top+12.0, *ann.Label, newTextStyle(fill, dataLabelFont).withAnchor(textAnchorEnd))
				}
			}
		case AnnotationVerticalBand:
			x1, ok1 := scales.xMap.resolve(ann.XFrom, plot)
			x2, ok2 := scales.xMap.resolve(ann.XTo, plot)
			if ok1 && ok2 {
				left := clampFloat(math.Min(x1, x2), plot.X, plot.Right())
				right := clampFloat(math.Max(x1, x2), plot.X, plot.Right())
				w := right - left
				if w > 0.5 {
					fill := resolveAnnColor(ann.Color, tokens)
					op := 0.12
					if ann.Opacity != nil {
						op = *ann.Opacity
					}
					sink.rect(left, plot.Y, w, plot.Height, 0, false, paintFill(fill).withFillOpacity(op))
					if ann.Label != nil && *ann.Label != "" {
						sink.text((left+right)*0.5, plot.Y+12.0, *ann.Label, newTextStyle(fill, dataLabelFont).withAnchor(textAnchorMiddle))
					}
				}
			}
		}
	}
	sink.closeGroup()
}

func drawAnnotationsFront(sink drawSink, plot Rect, annotations []Annotation, scales *annotationScales, ctx drawCtx) {
	hasLines := false
	for i := range annotations {
		if annotations[i].Type == AnnotationHorizontalLine || annotations[i].Type == AnnotationVerticalLine {
			hasLines = true
			break
		}
	}
	if !hasLines {
		return
	}

	sink.openGroup("annotations-front")
	for i := range annotations {
		ann := &annotations[i]
		switch ann.Type {
		case AnnotationHorizontalLine:
			scale := scales.yLeft
			if ann.Axis.effectiveOr(ValueAxisLeft) == ValueAxisRight && scales.yRight != nil {
				scale = scales.yRight
			}
			py := scale.Map(ann.Value, plot.Bottom(), plot.Y)
			if py >= plot.Y-1.0 && py <= plot.Bottom()+1.0 {
				stroke := resolveAnnColor(ann.Color, ctx.tokens)
				dash := ""
				if ann.isDashed() {
					dash = "5,4"
				}
				sink.line(plot.X, py, plot.Right(), py, paintStroke(stroke, 1.4).withDash(dash))
				if ann.Label != nil && *ann.Label != "" {
					tw := ctx.measurer.Measure(*ann.Label, dataLabelFont, false).Width
					pillW := tw + 10.0
					const pillH = 16.0
					px := math.Max(plot.Right()-pillW-4.0, plot.X+2.0)
					ly := py + 3.0
					if py-pillH-3.0 >= plot.Y {
						ly = py - pillH - 3.0
					}
					sink.rect(px, ly, pillW, pillH, 3.0, true, paintFill(ctx.tokens.background).withFillOpacity(0.92).withStroke(stroke, 0.8))
					sink.text(
						px+pillW*0.5,
						ly+pillH*0.5,
						*ann.Label,
						newTextStyle(stroke, dataLabelFont).withAnchor(textAnchorMiddle).withBaseline(baselineCentral),
					)
				}
			}
		case AnnotationVerticalLine:
			px, ok := scales.xMap.resolve(ann.XValue, plot)
			if ok && px >= plot.X-1.0 && px <= plot.Right()+1.0 {
				stroke := resolveAnnColor(ann.Color, ctx.tokens)
				dash := ""
				if ann.isDashed() {
					dash = "5,4"
				}
				sink.line(px, plot.Y, px, plot.Bottom(), paintStroke(stroke, 1.4).withDash(dash))
				if ann.Label != nil && *ann.Label != "" {
					tw := ctx.measurer.Measure(*ann.Label, dataLabelFont, false).Width
					pillW := tw + 10.0
					const pillH = 16.0
					bx := clampFloat(px-pillW*0.5, plot.X+2.0, math.Max(plot.Right()-pillW-2.0, plot.X+2.0))
					by := plot.Y + 4.0
					sink.rect(bx, by, pillW, pillH, 3.0, true, paintFill(ctx.tokens.background).withFillOpacity(0.92).withStroke(stroke, 0.8))
					sink.text(
						bx+pillW*0.5,
						by+pillH*0.5,
						*ann.Label,
						newTextStyle(stroke, dataLabelFont).withAnchor(textAnchorMiddle).withBaseline(baselineCentral),
					)
				}
			}
		}
	}
	sink.closeGroup()
}

func resolveAnnColor(explicit *string, tokens *paintTokens) string {
	if explicit != nil {
		return canonicalOr(*explicit)
	}
	return tokens.annotation
}
