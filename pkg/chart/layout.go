package chart

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf16"
)

const (
	padX          = 4.0
	padTop        = 18.0
	padBottom     = 18.0
	titleFont     = 14.0
	subtitleFont  = 11.5
	axisTitleFont = 11.5
	tickFont      = 10.5
	legendFont    = 11.0
	dataLabelFont = 10.0
)

// Rect is an axis-aligned rectangle in chart pixel coordinates.
type Rect struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
}

func (r Rect) Right() float64   { return r.X + r.Width }
func (r Rect) Bottom() float64  { return r.Y + r.Height }
func (r Rect) CenterX() float64 { return r.X + r.Width*0.5 }
func (r Rect) CenterY() float64 { return r.Y + r.Height*0.5 }

type drawCtx struct {
	width    float64
	height   float64
	tokens   *paintTokens
	measurer TextMeasurer
}

type legendSwatch uint8

const (
	swatchSquare legendSwatch = iota
	swatchLine
	swatchCircle
)

type legendItem struct {
	label  string
	color  string
	swatch legendSwatch
	dashed bool
}

type resolvedLegend uint8

const (
	resolvedLegendTop resolvedLegend = iota
	resolvedLegendBottom
	resolvedLegendRight
	resolvedLegendNone
)

func resolveLegendPosition(requested LegendPosition, itemCount int, defaultAuto resolvedLegend) resolvedLegend {
	if itemCount == 0 {
		return resolvedLegendNone
	}
	switch requested.effective() {
	case LegendTop:
		return resolvedLegendTop
	case LegendBottom:
		return resolvedLegendBottom
	case LegendRight:
		return resolvedLegendRight
	case LegendNone:
		return resolvedLegendNone
	default:
		return defaultAuto
	}
}

type placedLegendItem struct {
	label  string
	color  string
	swatch legendSwatch
	dashed bool
	width  float64
}

type legendRow struct {
	items []placedLegendItem
	width float64
}

type chromeLayout struct {
	titleLines    []string
	subtitleLines []string
	titleTop      float64
	subtitleTop   float64
	legendPos     resolvedLegend
	legendRows    []legendRow
	legendRect    *Rect
	content       Rect
}

func computeChromeLayout(spec *ChartSpec, ctx drawCtx, legendItems []legendItem, defaultLegend resolvedLegend) chromeLayout {
	usableW := math.Max(ctx.width-padX*2.0, 80.0)
	var titleLines, subtitleLines []string
	if spec.Title != nil {
		titleLines = WrapText(*spec.Title, usableW, titleFont, true, ctx.measurer)
	}
	if spec.Subtitle != nil {
		subtitleLines = WrapText(*spec.Subtitle, usableW, subtitleFont, false, ctx.measurer)
	}

	titleLH := titleFont * 1.32
	subLH := subtitleFont * 1.32

	cursorY := padTop
	titleTop := cursorY
	if len(titleLines) > 0 {
		cursorY += float64(len(titleLines)) * titleLH
	}
	subtitleTop := cursorY
	if len(titleLines) > 0 {
		subtitleTop += 2.0
	}
	if len(subtitleLines) > 0 {
		cursorY = subtitleTop + float64(len(subtitleLines))*subLH
	}
	if len(titleLines) > 0 || len(subtitleLines) > 0 {
		cursorY += 10.0
	}

	legendPos := resolveLegendPosition(spec.Legend, len(legendItems), defaultLegend)
	contentY := cursorY
	contentW := usableW
	contentBottom := ctx.height - padBottom

	var legendRows []legendRow
	var legendRect *Rect
	rowH := legendFont * 1.55

	switch legendPos {
	case resolvedLegendNone:
	case resolvedLegendTop:
		legendRows = packHorizontalLegend(legendItems, usableW, ctx.measurer)
		lh := float64(len(legendRows)) * rowH
		r := Rect{X: padX, Y: contentY, Width: usableW, Height: lh}
		legendRect = &r
		contentY += lh + 10.0
	case resolvedLegendBottom:
		legendRows = packHorizontalLegend(legendItems, usableW, ctx.measurer)
		lh := float64(len(legendRows)) * rowH
		ly := math.Max(contentBottom-lh, contentY+40.0)
		r := Rect{X: padX, Y: ly, Width: usableW, Height: lh}
		legendRect = &r
		contentBottom = ly - 10.0
	case resolvedLegendRight:
		maxLegendW := clampFloat(usableW*0.30, 84.0, 190.0)
		longest := 0.0
		for _, item := range legendItems {
			trunc := TruncateText(item.label, maxLegendW-22.0, legendFont, false, ctx.measurer)
			w := 18.0 + ctx.measurer.Measure(trunc, legendFont, false).Width
			if w > longest {
				longest = w
			}
			legendRows = append(legendRows, legendRow{
				items: []placedLegendItem{{
					label:  trunc,
					color:  item.color,
					swatch: item.swatch,
					dashed: item.dashed,
					width:  w,
				}},
				width: w,
			})
		}
		colW := math.Min(longest, maxLegendW)
		gap := 14.0
		contentW = math.Max(usableW-colW-gap, 120.0)
		totalH := float64(len(legendRows)) * rowH
		availH := math.Max(contentBottom-contentY, rowH)
		startY := contentY + math.Max(availH-totalH, 0.0)*0.25
		r := Rect{X: padX + contentW + gap, Y: startY, Width: colW, Height: totalH}
		legendRect = &r
	}

	if contentBottom < contentY+32.0 {
		contentBottom = contentY + 32.0
	}

	return chromeLayout{
		titleLines:    titleLines,
		subtitleLines: subtitleLines,
		titleTop:      titleTop,
		subtitleTop:   subtitleTop,
		legendPos:     legendPos,
		legendRows:    legendRows,
		legendRect:    legendRect,
		content: Rect{
			X:      padX,
			Y:      contentY,
			Width:  contentW,
			Height: math.Max(contentBottom-contentY, 32.0),
		},
	}
}

func (c *chromeLayout) drawHeader(sink drawSink, tokens *paintTokens) {
	if len(c.titleLines) == 0 && len(c.subtitleLines) == 0 {
		return
	}
	sink.openGroup("header")
	titleLH := titleFont * 1.32
	for i, line := range c.titleLines {
		sink.text(padX, c.titleTop+float64(i)*titleLH+titleFont*0.85, line, newTextStyle(tokens.text, titleFont).withBold(true))
	}
	subLH := subtitleFont * 1.32
	for i, line := range c.subtitleLines {
		sink.text(padX, c.subtitleTop+float64(i)*subLH+subtitleFont*0.85, line, newTextStyle(tokens.textMuted, subtitleFont))
	}
	sink.closeGroup()
}

func (c *chromeLayout) drawLegend(sink drawSink, tokens *paintTokens) {
	if c.legendRect == nil || len(c.legendRows) == 0 {
		return
	}
	rect := *c.legendRect
	rowH := legendFont * 1.55
	itemGap := 16.0

	sink.openGroup("legend")
	switch c.legendPos {
	case resolvedLegendTop, resolvedLegendBottom:
		for rIdx, row := range c.legendRows {
			cy := rect.Y + float64(rIdx)*rowH + rowH*0.5
			x := rect.X
			if c.legendPos == resolvedLegendBottom {
				x = rect.X + math.Max(rect.Width-row.width, 0.0)*0.5
			}
			for _, item := range row.items {
				drawLegendItem(sink, x, cy, item, tokens)
				x += item.width + itemGap
			}
		}
	case resolvedLegendRight:
		for rIdx, row := range c.legendRows {
			cy := rect.Y + float64(rIdx)*rowH + rowH*0.5
			if len(row.items) > 0 {
				drawLegendItem(sink, rect.X, cy, row.items[0], tokens)
			}
		}
	case resolvedLegendNone:
	}
	sink.closeGroup()
}

func drawLegendItem(sink drawSink, x, cy float64, item placedLegendItem, tokens *paintTokens) {
	switch item.swatch {
	case swatchSquare:
		sink.rect(x, cy-4.5, 9.0, 9.0, 2.0, true, paintFill(item.color))
	case swatchCircle:
		sink.circle(x+4.5, cy, 4.2, paintFill(item.color))
	case swatchLine:
		dash := ""
		if item.dashed {
			dash = "4,2"
		}
		sink.line(x, cy, x+12.0, cy, paintStroke(item.color, 2.2).withDash(dash))
		sink.circle(x+6.0, cy, 2.4, paintFill(item.color))
	}
	textX := x + 14.0
	if item.swatch == swatchLine {
		textX = x + 17.0
	}
	sink.text(textX, cy, item.label, newTextStyle(tokens.textMuted, legendFont).withBaseline(baselineCentral))
}

func packHorizontalLegend(items []legendItem, maxWidth float64, measurer TextMeasurer) []legendRow {
	const itemGap = 16.0
	maxItemText := math.Max(maxWidth-24.0, 40.0)
	var rows []legendRow
	var curItems []placedLegendItem
	curW := 0.0

	for _, item := range items {
		swatchW := 14.0
		if item.swatch == swatchLine {
			swatchW = 17.0
		}
		label := TruncateText(item.label, maxItemText, legendFont, false, measurer)
		itemW := swatchW + measurer.Measure(label, legendFont, false).Width

		nextW := itemW
		if len(curItems) > 0 {
			nextW = curW + itemGap + itemW
		}

		if len(curItems) > 0 && nextW > maxWidth {
			rows = append(rows, legendRow{items: curItems, width: curW})
			curItems = nil
			curW = itemW
		} else {
			curW = nextW
		}

		curItems = append(curItems, placedLegendItem{
			label:  label,
			color:  item.color,
			swatch: item.swatch,
			dashed: item.dashed,
			width:  itemW,
		})
	}

	if len(curItems) > 0 {
		rows = append(rows, legendRow{items: curItems, width: curW})
	}
	return rows
}

// CategoryXPlan is the label layout plan for a horizontal category X axis (rotation + stride thinning).
type CategoryXPlan struct {
	RotationDeg *float64
	Stride      int
	LabelHeight float64
	MaxLabelPx  float64
}

// ComputeCategoryXPlan computes category X axis rotation and stride thinning.
func ComputeCategoryXPlan(categories []string, plotWidth float64, measurer TextMeasurer) CategoryXPlan {
	if measurer == nil {
		measurer = DefaultTextMeasurer{}
	}
	count := max(len(categories), 1)
	slot := math.Max(plotWidth/float64(count), 1.0)
	const maxLabelPx = 132.0

	maxW := 0.0
	for _, c := range categories {
		w := math.Min(measurer.Measure(c, tickFont, false).Width, maxLabelPx)
		if w > maxW {
			maxW = w
		}
	}

	if maxW+6.0 <= slot {
		return CategoryXPlan{
			RotationDeg: nil,
			Stride:      1,
			LabelHeight: tickFont * 1.45,
			MaxLabelPx:  maxLabelPx,
		}
	}

	angleDeg := -38.0
	angleRad := 38.0 * math.Pi / 180.0
	minRotatedPitch := tickFont * 1.55 / math.Max(math.Sin(angleRad), 0.5)
	stride := 1
	if slot < minRotatedPitch {
		stride = max(int(math.Ceil(minRotatedPitch/slot)), 1)
	}
	projH := clampFloat(maxW*math.Sin(angleRad)+tickFont*math.Cos(angleRad), 24.0, 96.0)

	return CategoryXPlan{
		RotationDeg: &angleDeg,
		Stride:      stride,
		LabelHeight: projH,
		MaxLabelPx:  maxLabelPx,
	}
}

type cartesianAxes struct {
	xAxis       *AxisSpec
	yAxis       *AxisSpec
	y2Axis      *AxisSpec
	yScale      *NumericScale
	y2Scale     *NumericScale
	xCategories []string
	hasXCat     bool
	xScale      *NumericScale
}

func computeCartesianPlot(content Rect, axes *cartesianAxes, measurer TextMeasurer) (Rect, *CategoryXPlan) {
	maxYTickW := 20.0
	for _, s := range axes.yScale.TickLabels {
		w := measurer.Measure(s, tickFont, false).Width
		if w > maxYTickW {
			maxYTickW = w
		}
	}
	if maxYTickW > 110.0 {
		maxYTickW = 110.0
	}

	yTitleW := 0.0
	if axes.yAxis.Label != nil && *axes.yAxis.Label != "" {
		yTitleW = axisTitleFont * 1.65
	}
	leftMargin := maxYTickW + 10.0 + yTitleW

	rightMargin := 12.0
	if axes.y2Scale != nil {
		maxY2W := 20.0
		for _, s := range axes.y2Scale.TickLabels {
			w := measurer.Measure(s, tickFont, false).Width
			if w > maxY2W {
				maxY2W = w
			}
		}
		if maxY2W > 110.0 {
			maxY2W = 110.0
		}
		y2TitleW := 0.0
		if axes.y2Axis != nil && axes.y2Axis.Label != nil && *axes.y2Axis.Label != "" {
			y2TitleW = axisTitleFont * 1.65
		}
		rightMargin = maxY2W + 10.0 + y2TitleW
	}

	plotW := math.Max(content.Width-leftMargin-rightMargin, 60.0)
	var xPlan *CategoryXPlan
	if axes.hasXCat {
		p := ComputeCategoryXPlan(axes.xCategories, plotW, measurer)
		xPlan = &p
	}

	var xTickH float64
	switch {
	case xPlan != nil:
		xTickH = xPlan.LabelHeight + 6.0
	case axes.xScale != nil:
		xTickH = tickFont*1.45 + 6.0
	default:
		xTickH = 12.0
	}

	xTitleH := 0.0
	if axes.xAxis.Label != nil && *axes.xAxis.Label != "" {
		xTitleH = axisTitleFont * 1.65
	}

	const topPad = 8.0
	bottomMargin := xTickH + xTitleH
	plotH := math.Max(content.Height-topPad-bottomMargin, 48.0)

	plot := Rect{
		X:      content.X + leftMargin,
		Y:      content.Y + topPad,
		Width:  plotW,
		Height: plotH,
	}
	return plot, xPlan
}

func computeHorizontalPlot(content Rect, xAxis, yAxis *AxisSpec, categories []string, measurer TextMeasurer) (Rect, float64) {
	maxCatCap := clampFloat(content.Width*0.34, 64.0, 170.0)
	maxCatW := 24.0
	for _, c := range categories {
		w := measurer.Measure(c, tickFont, false).Width
		if w > maxCatW {
			maxCatW = w
		}
	}
	if maxCatW > maxCatCap {
		maxCatW = maxCatCap
	}

	yTitleW := 0.0
	if yAxis.Label != nil && *yAxis.Label != "" {
		yTitleW = axisTitleFont * 1.65
	}
	leftMargin := maxCatW + 10.0 + yTitleW
	rightMargin := 24.0

	xTickH := tickFont*1.45 + 6.0
	xTitleH := 0.0
	if xAxis.Label != nil && *xAxis.Label != "" {
		xTitleH = axisTitleFont * 1.65
	}

	const topPad = 6.0
	plot := Rect{
		X:      content.X + leftMargin,
		Y:      content.Y + topPad,
		Width:  math.Max(content.Width-leftMargin-rightMargin, 60.0),
		Height: math.Max(content.Height-topPad-xTickH-xTitleH, 48.0),
	}
	return plot, maxCatCap
}

func drawYGridlines(sink drawSink, plot Rect, yScale *NumericScale, yAxis *AxisSpec, tokens *paintTokens) {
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

func drawXGridlines(sink drawSink, plot Rect, xScale *NumericScale, xAxis *AxisSpec, defaultOn bool, tokens *paintTokens) {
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

func drawLeftYAxis(sink drawSink, plot Rect, contentLeft float64, yScale *NumericScale, yAxis *AxisSpec, tokens *paintTokens) {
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

func drawRightYAxis(sink drawSink, plot Rect, contentRight float64, y2Scale *NumericScale, y2Axis *AxisSpec, tokens *paintTokens) {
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

func drawCategoryXAxis(sink drawSink, plot Rect, categories []string, plan *CategoryXPlan, xAxis *AxisSpec, centerInSlot bool, ctx drawCtx) {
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

		label := TruncateText(cat, plan.MaxLabelPx, tickFont, false, ctx.measurer)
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

func drawNumericXAxis(sink drawSink, plot Rect, xScale *NumericScale, xAxis *AxisSpec, ctx drawCtx) {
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
		label := TruncateText(cat, maxLabelPx, tickFont, false, ctx.measurer)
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
	numericScale *NumericScale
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
	yLeft  *NumericScale
	yRight *NumericScale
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

// TextMetrics is the measured bounding box of a single line of text in CSS/SVG pixels.
type TextMetrics struct {
	Width  float64
	Height float64
}

// TextMeasurer is a pluggable text measurement hook so callers (e.g. mygo/ui Painter)
// can supply exact shaped font metrics while keeping a deterministic pure-Go default.
type TextMeasurer interface {
	Measure(text string, fontSize float64, bold bool) TextMetrics
}

// DefaultTextMeasurer is a deterministic pure-Go ASCII + CJK text measurer.
type DefaultTextMeasurer struct{}

// Measure estimates text width and height for ASCII and CJK strings.
func (DefaultTextMeasurer) Measure(text string, fontSize float64, bold bool) TextMetrics {
	units := 0.0
	for _, r := range text {
		units += charEmWidth(r)
	}
	weightFactor := 1.0
	if bold {
		weightFactor = 1.05
	}
	return TextMetrics{
		Width:  units * fontSize * weightFactor,
		Height: fontSize * 1.25,
	}
}

// IsWideChar returns whether a rune occupies a full-width CJK/wide cell.
func IsWideChar(r rune) bool {
	cp := uint32(r)
	return (cp >= 0x1100 && cp <= 0x115F) ||
		(cp >= 0x2329 && cp <= 0x232A) ||
		(cp >= 0x2E80 && cp <= 0x303E) ||
		(cp >= 0x3040 && cp <= 0x33FF) ||
		(cp >= 0x3400 && cp <= 0x4DBF) ||
		(cp >= 0x4E00 && cp <= 0xA4CF) ||
		(cp >= 0xA960 && cp <= 0xA97F) ||
		(cp >= 0xAC00 && cp <= 0xD7A3) ||
		(cp >= 0xF900 && cp <= 0xFAFF) ||
		(cp >= 0xFE10 && cp <= 0xFE19) ||
		(cp >= 0xFE30 && cp <= 0xFE6F) ||
		(cp >= 0xFF00 && cp <= 0xFF60) ||
		(cp >= 0xFFE0 && cp <= 0xFFE6) ||
		(cp >= 0x1F300 && cp <= 0x1FAFF) ||
		(cp >= 0x20000 && cp <= 0x3FFFD)
}

const (
	inlineNarrowChars = " iljtfrI.,:;'|!()[]`"
	inlineBroadChars  = "mwMW@%"
)

func inlineCharWidthXHeight(r rune) float64 {
	if IsWideChar(r) {
		return 2.0
	}
	if strings.ContainsRune(inlineNarrowChars, r) {
		return 0.55
	}
	if strings.ContainsRune(inlineBroadChars, r) {
		return 1.5
	}
	if r >= 'A' && r <= 'Z' {
		return 1.25
	}
	return 1.0
}

// BoundaryAtX returns the UTF-16 code-unit boundary in line nearest to x points
// from its start, given a font's xHeight.
func BoundaryAtX(line string, x, xHeight float64) uint32 {
	if !isFinite(x) || !isFinite(xHeight) || x <= 0.0 || xHeight <= 0.0 {
		return 0
	}
	walked := 0.0
	var index uint32
	for _, r := range line {
		width := inlineCharWidthXHeight(r) * xHeight
		if walked+width/2.0 >= x {
			return index
		}
		walked += width
		u16Len := uint32(utf16.RuneLen(r))
		if u16Len == 0 {
			u16Len = 1
		}
		if math.MaxUint32-index < u16Len {
			index = math.MaxUint32
		} else {
			index += u16Len
		}
	}
	return index
}

func charEmWidth(r rune) float64 {
	if unicode.IsControl(r) {
		return 0.0
	}
	if IsWideChar(r) {
		cp := uint32(r)
		if cp >= 0x1F300 && cp <= 0x1FAFF {
			return 1.15
		}
		return 1.02
	}
	switch r {
	case ' ', 'i', 'l', 'I', '|', '!', '.', ',', ':', ';', '\'', '`':
		return 0.28
	case 'f', 'j', 'r', 't', '(', ')', '[', ']', '{', '}', '/', '\\', '-':
		return 0.36
	case 'm', 'w', 'M', 'W', '@', '%', '&', 'Q', 'G', 'O':
		return 0.80
	default:
		switch {
		case r >= '0' && r <= '9':
			return 0.58
		case r >= 'A' && r <= 'Z':
			return 0.68
		case r >= 'a' && r <= 'z':
			return 0.54
		default:
			return 0.58
		}
	}
}

func isKinsokuNoLineStart(r rune) bool {
	switch r {
	case '，', '。', '、', '！', '？', '：', '；', '）', '】', '》', '」', '』',
		',', '.', '!', '?', ':', ';', ')', ']', '}':
		return true
	default:
		return false
	}
}

// WrapText wraps text to fit maxWidth, breaking on spaces for Latin text and
// per-character (with kinsoku punctuation rules) for CJK text.
func WrapText(text string, maxWidth, fontSize float64, bold bool, measurer TextMeasurer) []string {
	if measurer == nil {
		measurer = DefaultTextMeasurer{}
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	if maxWidth <= fontSize || measurer.Measure(trimmed, fontSize, bold).Width <= maxWidth {
		return []string{trimmed}
	}

	var lines []string
	for rawLine := range strings.SplitSeq(trimmed, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		wrapParagraph(line, maxWidth, fontSize, bold, measurer, &lines)
	}
	return lines
}

func wrapParagraph(text string, maxWidth, fontSize float64, bold bool, measurer TextMeasurer, out *[]string) {
	var tokens []string
	var current strings.Builder
	for _, r := range text {
		if unicode.IsSpace(r) {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
			tokens = append(tokens, " ")
		} else if IsWideChar(r) {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
			if isKinsokuNoLineStart(r) && len(tokens) > 0 && tokens[len(tokens)-1] != " " {
				tokens[len(tokens)-1] += string(r)
			} else {
				tokens = append(tokens, string(r))
			}
		} else {
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}

	line := ""
	for _, token := range tokens {
		if token == " " {
			if line != "" && !strings.HasSuffix(line, " ") {
				line += " "
			}
			continue
		}

		candidate := token
		if line != "" {
			candidate = line + token
		}

		if measurer.Measure(candidate, fontSize, bold).Width <= maxWidth {
			line = candidate
			continue
		}

		trimmedLine := strings.TrimRightFunc(line, unicode.IsSpace)
		if trimmedLine != "" {
			*out = append(*out, trimmedLine)
			line = ""
		}

		// Single token wider than maxWidth: hard-wrap by rune.
		if measurer.Measure(token, fontSize, bold).Width > maxWidth {
			chunk := ""
			for _, r := range token {
				next := chunk + string(r)
				if chunk != "" && measurer.Measure(next, fontSize, bold).Width > maxWidth {
					*out = append(*out, chunk)
					chunk = string(r)
				} else {
					chunk = next
				}
			}
			line = chunk
		} else {
			line = token
		}
	}

	finalLine := strings.TrimSpace(line)
	if finalLine != "" {
		*out = append(*out, finalLine)
	}
}

// TruncateText truncates text with an ellipsis (`…`) so it fits within maxWidth.
func TruncateText(text string, maxWidth, fontSize float64, bold bool, measurer TextMeasurer) string {
	if measurer == nil {
		measurer = DefaultTextMeasurer{}
	}
	if measurer.Measure(text, fontSize, bold).Width <= maxWidth {
		return text
	}
	const ellipsis = "…"
	ellipsisW := measurer.Measure(ellipsis, fontSize, bold).Width
	if maxWidth <= ellipsisW {
		return ellipsis
	}
	kept := ""
	for _, r := range text {
		next := kept + string(r)
		if measurer.Measure(next, fontSize, bold).Width+ellipsisW > maxWidth {
			break
		}
		kept = next
	}
	return strings.TrimRightFunc(kept, unicode.IsSpace) + ellipsis
}

// buildCurvePath builds an open SVG path (`M...`) through pts using the requested interpolation.
// For Smooth, applies Fritsch-Carlson monotone cubic Hermite interpolation so the curve
// preserves monotonicity and never overshoots extrema.
func buildCurvePath(pts [][2]float64, interp Interpolation) string {
	if len(pts) < 2 {
		return ""
	}
	var d strings.Builder
	d.Grow(len(pts) * 24)
	fmt.Fprintf(&d, "M%s %s", fmtNum(pts[0][0]), fmtNum(pts[0][1]))
	appendCurveSegments(&d, pts, interp)
	return d.String()
}

// appendCurveSegments appends path segments starting from pts[0] (already positioned) through pts[1:].
func appendCurveSegments(d *strings.Builder, pts [][2]float64, interp Interpolation) {
	if len(pts) < 2 {
		return
	}
	switch interp.effective() {
	case InterpLinear:
		for _, pt := range pts[1:] {
			fmt.Fprintf(d, "L%s %s", fmtNum(pt[0]), fmtNum(pt[1]))
		}
	case InterpStep:
		for i := 0; i < len(pts)-1; i++ {
			y0 := pts[i][1]
			x1, y1 := pts[i+1][0], pts[i+1][1]
			fmt.Fprintf(d, "L%s %sL%s %s", fmtNum(x1), fmtNum(y0), fmtNum(x1), fmtNum(y1))
		}
	case InterpStepBefore:
		for i := 0; i < len(pts)-1; i++ {
			x0 := pts[i][0]
			x1, y1 := pts[i+1][0], pts[i+1][1]
			fmt.Fprintf(d, "L%s %sL%s %s", fmtNum(x0), fmtNum(y1), fmtNum(x1), fmtNum(y1))
		}
	case InterpStepMiddle:
		for i := 0; i < len(pts)-1; i++ {
			x0, y0 := pts[i][0], pts[i][1]
			x1, y1 := pts[i+1][0], pts[i+1][1]
			xm := (x0 + x1) * 0.5
			fmt.Fprintf(d, "L%s %sL%s %sL%s %s", fmtNum(xm), fmtNum(y0), fmtNum(xm), fmtNum(y1), fmtNum(x1), fmtNum(y1))
		}
	case InterpSmooth:
		if len(pts) == 2 {
			fmt.Fprintf(d, "L%s %s", fmtNum(pts[1][0]), fmtNum(pts[1][1]))
			return
		}
		n := len(pts)
		dx := make([]float64, n-1)
		dy := make([]float64, n-1)
		slope := make([]float64, n-1)

		for i := 0; i < n-1; i++ {
			dx[i] = pts[i+1][0] - pts[i][0]
			dy[i] = pts[i+1][1] - pts[i][1]
			if math.Abs(dx[i]) < 1e-9 {
				slope[i] = 0.0
			} else {
				slope[i] = dy[i] / dx[i]
			}
		}

		m := make([]float64, n)
		m[0] = slope[0]
		m[n-1] = slope[n-2]
		for i := 1; i < n-1; i++ {
			if slope[i-1]*slope[i] <= 0.0 {
				m[i] = 0.0
			} else {
				m[i] = (slope[i-1] + slope[i]) * 0.5
			}
		}

		// Fritsch-Carlson overshoot clamping.
		for i := 0; i < n-1; i++ {
			if math.Abs(slope[i]) < 1e-12 {
				m[i] = 0.0
				m[i+1] = 0.0
			} else {
				alpha := m[i] / slope[i]
				beta := m[i+1] / slope[i]
				sq := alpha*alpha + beta*beta
				if sq > 9.0 {
					tau := 3.0 / math.Sqrt(sq)
					m[i] = tau * alpha * slope[i]
					m[i+1] = tau * beta * slope[i]
				}
			}
		}

		for i := 0; i < n-1; i++ {
			h := dx[i]
			x0, y0 := pts[i][0], pts[i][1]
			x1, y1 := pts[i+1][0], pts[i+1][1]
			cp1x := x0 + h/3.0
			cp1y := y0 + m[i]*h/3.0
			cp2x := x1 - h/3.0
			cp2y := y1 - m[i+1]*h/3.0
			fmt.Fprintf(d, "C%s %s %s %s %s %s",
				fmtNum(cp1x), fmtNum(cp1y),
				fmtNum(cp2x), fmtNum(cp2y),
				fmtNum(x1), fmtNum(y1),
			)
		}
	}
}

// buildAreaBandPath builds a closed SVG area path between top (left-to-right) and bottom (left-to-right),
// tracing bottom in reverse so stacked bands lock without gaps.
func buildAreaBandPath(top, bottom [][2]float64, interp Interpolation) string {
	if len(top) < 2 || len(top) != len(bottom) {
		return ""
	}
	var d strings.Builder
	d.Grow(len(top) * 48)
	d.WriteString(buildCurvePath(top, interp))
	lastBot := bottom[len(bottom)-1]
	fmt.Fprintf(&d, "L%s %s", fmtNum(lastBot[0]), fmtNum(lastBot[1]))

	revBottom := make([][2]float64, len(bottom))
	for i := range bottom {
		revBottom[i] = bottom[len(bottom)-1-i]
	}
	revInterp := interp.effective()
	switch revInterp {
	case InterpStep:
		revInterp = InterpStepBefore
	case InterpStepBefore:
		revInterp = InterpStep
	}
	appendCurveSegments(&d, revBottom, revInterp)
	d.WriteByte('Z')
	return d.String()
}
