package paint

import (
	"fmt"
	"math"
	"strings"
	"vibevalley.dev/vibevalley/pkg/canvas"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func paintShapeSketchUI(p *ui.Painter, id canvas.ElementID, rect canvas.Rect2, shape canvas.ShapeKind, r float32, fill canvas.WbFill, border style.Color, strokeStyle canvas.StrokeStyle, alpha float32) {
	rng := RoughRngFromID(string(id))
	isLightCard := shape == canvas.ShapeSticky || shape == canvas.ShapeCard
	opts := DefaultRoughOptions()
	if isLightCard {
		opts = LightRoughOptions()
	}

	hachurePoly := shapeHachurePolygon(rect, shape, float64(r))
	hachureLines := RoughHachureFill(hachurePoly, opts, &rng)
	if len(hachureLines) > 0 {
		ha := float32(0.17)
		if isLightCard || fill == canvas.FillDefault || fill == canvas.FillSide || fill == "" {
			ha = 0.09
		}
		hp := &ui.Path{}
		hp.Cap(ui.RoundCap)
		traceRoughSegmentsPath(hp, hachureLines)
		p.StrokePath(hp, 1.0, scaleAlpha(border, ha*alpha))
	}

	lw := float32(1.35)
	if isLightCard {
		lw = 1.25
	}
	op := &ui.Path{}
	op.Cap(ui.RoundCap).Join(ui.RoundJoin)
	applyStrokeDash(op, strokeStyle, 6.0, 4.0, 2.0)

	switch shape {
	case canvas.ShapeRect:
		if r <= 2.5 {
			traceRoughSegmentsPath(op, RoughRect(rect, opts, &rng))
		} else {
			traceRoughSegmentsPath(op, RoughRoundedRect(rect, float64(r), opts, &rng))
		}
	case canvas.ShapeDiamond:
		traceRoughSegmentsPath(op, RoughDiamond(rect, opts, &rng))
	case canvas.ShapeTriangle:
		traceRoughSegmentsPath(op, RoughTriangle(rect, opts, &rng))
	case canvas.ShapeEllipse:
		c := rect.Center()
		traceRoughChainsPath(op, RoughEllipse(c.X, c.Y, rect.W*0.5, rect.H*0.5, opts, &rng))
	case canvas.ShapeCylinder:
		rx := rect.W * 0.5
		ry := clampF64(rect.H*0.16, 8.0, 18.0)
		cx := rect.Center().X
		topCY := rect.Y + ry
		botCY := rect.Bottom() - ry
		traceRoughChainsPath(op, RoughEllipse(cx, topCY, rx, ry, opts, &rng))
		traceRoughChainsPath(op, RoughEllipse(cx, botCY, rx, ry, opts, &rng))
		traceRoughSegmentsPath(op, DoubleLine(canvas.Point2{X: rect.X, Y: topCY}, canvas.Point2{X: rect.X, Y: botCY}, opts, &rng))
		traceRoughSegmentsPath(op, DoubleLine(canvas.Point2{X: rect.Right(), Y: topCY}, canvas.Point2{X: rect.Right(), Y: botCY}, opts, &rng))
	default:
		traceRoughSegmentsPath(op, RoughRoundedRect(rect, float64(r), opts, &rng))
	}
	p.StrokePath(op, lw, border)
}

func shapeHachurePolygon(rect canvas.Rect2, shape canvas.ShapeKind, r float64) []canvas.Point2 {
	inset := rect.Expand(-3.0)
	if inset.W <= 4.0 || inset.H <= 4.0 {
		return nil
	}
	switch shape {
	case canvas.ShapeEllipse:
		c := inset.Center()
		return EllipsePolygon(c.X, c.Y, inset.W*0.5, inset.H*0.5, 24)
	case canvas.ShapeDiamond:
		c := inset.Center()
		return []canvas.Point2{
			{X: c.X, Y: inset.Y},
			{X: inset.Right(), Y: c.Y},
			{X: c.X, Y: inset.Bottom()},
			{X: inset.X, Y: c.Y},
		}
	case canvas.ShapeTriangle:
		c := inset.Center()
		return []canvas.Point2{
			{X: c.X, Y: inset.Y},
			{X: inset.Right(), Y: inset.Bottom()},
			{X: inset.X, Y: inset.Bottom()},
		}
	default:
		return RoundedRectPolygon(inset, math.Max(r-2.0, 0.0))
	}
}

func paintArrowUI(
	p *ui.Painter,
	id canvas.ElementID,
	geom *canvas.ArrowGeometry,
	style canvas.StrokeStyle,
	startHead, endHead canvas.ArrowHead,
	color style.Color,
	width float32,
	label *string,
	pal *WhiteboardPalette,
	revealT float32,
	sketchMode bool,
) {
	rt := clampF32(revealT, 0, 1)
	if rt <= 0.001 {
		return
	}
	headScale := clampF64(float64(width)/1.75, 0.85, 1.45)
	startAlpha := float32(1.0)
	endAlpha := float32(1.0)
	if rt < 0.999 {
		startAlpha = clampF32(rt/0.2, 0, 1)
		endAlpha = clampF32((rt-0.82)/0.18, 0, 1)
	}
	lw := width
	if lw < 1.2 {
		lw = 1.2
	}

	if sketchMode {
		rng := RoughRngFromID(string(id))
		opts := DefaultRoughOptions()
		rough := RoughArrow(geom, startHead, endHead, headScale, rt, opts, &rng)
		if len(rough.ShaftPasses) > 0 {
			sp := &ui.Path{}
			sp.Cap(ui.RoundCap).Join(ui.RoundJoin)
			applyStrokeDash(sp, style, 7.0, 5.0, 2.0)
			traceRoughChainsPath(sp, rough.ShaftPasses)
			p.StrokePath(sp, lw, color)
		}
		headW := width * 0.95
		if headW < 1.3 {
			headW = 1.3
		}
		if startAlpha > 0.01 && (len(rough.StartHeadStrokes) > 0 || len(rough.StartHeadLoops) > 0) {
			hp := &ui.Path{}
			hp.Cap(ui.RoundCap).Join(ui.RoundJoin)
			traceRoughSegmentsPath(hp, rough.StartHeadStrokes)
			traceRoughChainsPath(hp, rough.StartHeadLoops)
			p.StrokePath(hp, headW, scaleAlpha(color, startAlpha))
		}
		if endAlpha > 0.01 && (len(rough.EndHeadStrokes) > 0 || len(rough.EndHeadLoops) > 0) {
			hp := &ui.Path{}
			hp.Cap(ui.RoundCap).Join(ui.RoundJoin)
			traceRoughSegmentsPath(hp, rough.EndHeadStrokes)
			traceRoughChainsPath(hp, rough.EndHeadLoops)
			p.StrokePath(hp, headW, scaleAlpha(color, endAlpha))
		}
	} else {
		shape := geom.Shape
		if rt < 0.999 {
			shape = canvas.TrimRouteShape(geom.Shape, float64(rt))
		}
		sp := buildRoutePath(shape)
		sp.Cap(ui.RoundCap).Join(ui.RoundJoin)
		applyStrokeDash(sp, style, 7.0, 5.0, 2.0)
		p.StrokePath(sp, lw, color)

		if startAlpha > 0.01 {
			if head, ok := canvas.ArrowheadGeometry(geom.Start, geom.StartDir.Neg(), startHead, headScale); ok {
				paintHeadShapeUI(p, head, scaleAlpha(color, startAlpha))
			}
		}
		if endAlpha > 0.01 {
			if head, ok := canvas.ArrowheadGeometry(geom.End, geom.EndDir, endHead, headScale); ok {
				paintHeadShapeUI(p, head, scaleAlpha(color, endAlpha))
			}
		}
	}

	labelAlpha := float32(1.0)
	if rt < 0.999 {
		labelAlpha = clampF32((rt-0.5)/0.35, 0, 1)
	}
	if labelAlpha > 0.01 && label != nil && strings.TrimSpace(*label) != "" {
		text := *label
		labelW := canvas.MeasureTextSpan(text, 11.5, true) + 16.0
		lbRect := canvas.Rect2{X: geom.LabelPos.X - labelW*0.5, Y: geom.LabelPos.Y - 11.0, W: labelW, H: 22.0}
		p.Fill(uiRect(lbRect), scaleAlpha(pal.ArrowLabelBg, labelAlpha), 6.0)
		if sketchMode {
			rng := RoughRngFromID(string(id) + ":label")
			outline := RoughRoundedRect(lbRect, 6.0, LightRoughOptions(), &rng)
			op := &ui.Path{}
			op.Cap(ui.RoundCap)
			traceRoughSegmentsPath(op, outline)
			p.StrokePath(op, 1.0, scaleAlpha(pal.Line, labelAlpha))
		} else {
			p.Border(uiRect(lbRect), scaleAlpha(pal.Line, labelAlpha), 1.0, 6.0)
		}
		drawTextAligned(p, text, float32(geom.LabelPos.X), float32(geom.LabelPos.Y), 11.0, 600, scaleAlpha(pal.Ink, labelAlpha), canvas.TextAlignCenter, "middle")
	}
}

func buildRoutePath(shape canvas.RouteShape) *ui.Path {
	path := &ui.Path{}
	if !shape.IsCubic {
		if len(shape.Polyline) > 0 {
			path.MoveTo(float32(shape.Polyline[0].X), float32(shape.Polyline[0].Y))
			for _, pt := range shape.Polyline[1:] {
				path.LineTo(float32(pt.X), float32(pt.Y))
			}
		}
		return path
	}
	if len(shape.Cubics) > 0 {
		path.MoveTo(float32(shape.Cubics[0].P0.X), float32(shape.Cubics[0].P0.Y))
		for _, seg := range shape.Cubics {
			path.CubeTo(
				float32(seg.C1.X), float32(seg.C1.Y),
				float32(seg.C2.X), float32(seg.C2.Y),
				float32(seg.P3.X), float32(seg.P3.Y),
			)
		}
	}
	return path
}

func paintHeadShapeUI(p *ui.Painter, shape canvas.HeadShape, color style.Color) {
	path := &ui.Path{}
	switch shape.Kind {
	case canvas.HeadTriangle:
		a, b, c := shape.Triangle[0], shape.Triangle[1], shape.Triangle[2]
		path.MoveTo(float32(a.X), float32(a.Y)).LineTo(float32(b.X), float32(b.Y)).LineTo(float32(c.X), float32(c.Y)).Close()
	case canvas.HeadDiamond:
		a, b, c, d := shape.Diamond[0], shape.Diamond[1], shape.Diamond[2], shape.Diamond[3]
		path.MoveTo(float32(a.X), float32(a.Y)).LineTo(float32(b.X), float32(b.Y)).LineTo(float32(c.X), float32(c.Y)).LineTo(float32(d.X), float32(d.Y)).Close()
	case canvas.HeadCircle:
		path.Circle(float32(shape.Center.X), float32(shape.Center.Y), float32(shape.Radius))
	}
	p.FillPath(path, color)
}

func paintTimelineUI(p *ui.Painter, rect canvas.Rect2, points []canvas.Point2, milestones []canvas.TimelineMilestone, pal *WhiteboardPalette, alpha float32, hideText bool, hideMilestone *int, fastShadows bool) {
	ribbonPts := points
	if len(ribbonPts) < 2 {
		ribbonPts = []canvas.Point2{
			{X: rect.X, Y: rect.Center().Y + 10.0},
			{X: rect.Center().X, Y: rect.Center().Y - 4.0},
			{X: rect.Right(), Y: rect.Center().Y - 16.0},
		}
	}
	segs := canvas.CatmullRomCubics(ribbonPts, 0.55)
	ribbonPath := buildRoutePath(canvas.RouteShape{IsCubic: true, Cubics: segs})
	ribbonPath.Cap(ui.RoundCap).Join(ui.RoundJoin)

	p.StrokePath(ribbonPath, 16.0, scaleAlpha(pal.TimelineHalo, alpha))
	grad := ui.LinearGradient{
		Angle: 90,
		Stops: []ui.GradientStop{
			{Color: scaleAlpha(pal.TimelineStart, alpha), At: 0.0},
			{Color: scaleAlpha(pal.TimelineMid, alpha), At: 0.55},
			{Color: scaleAlpha(pal.TimelineEnd, alpha), At: 1.0},
		},
	}
	p.StrokePathGradient(ribbonPath, 11.5, grad)

	total := max(len(milestones), 1)
	for idx, m := range milestones {
		hideThis := hideText
		if hideMilestone != nil {
			hideThis = *hideMilestone == idx
		}
		var pt canvas.Point2
		if m.Pos != nil {
			pt = *m.Pos
		} else {
			t := float64(idx+1) / float64(total+1)
			if m.T != nil {
				t = *m.T
			}
			pt = canvas.SamplePolyline(ribbonPts, t)
		}
		if m.Kind == canvas.MilestoneMinor {
			cp := &ui.Path{}
			cp.Circle(float32(pt.X), float32(pt.Y), 10.5)
			p.FillPath(cp, scaleAlpha(pal.MinorNodeBg, alpha))
			p.StrokePath(cp, 1.6, scaleAlpha(pal.MinorNodeBorder, alpha))
			if !hideThis && m.Label != "" {
				drawTextAligned(p, m.Label, float32(pt.X), float32(pt.Y), 10.5, 600, scaleAlpha(pal.Muted, alpha), canvas.TextAlignCenter, "middle")
			}
		} else {
			pw := math.Max(canvas.MeasureTextSpan(m.Label, 12.0, true)+22.0, 52.0)
			const ph = 26.0
			pill := ui.Rect{X: float32(pt.X - pw*0.5), Y: float32(pt.Y - ph*0.5), W: float32(pw), H: ph}
			fillCol := pal.PillBg
			if m.Tone != nil {
				if c, ok := ParseHexColor(*m.Tone); ok {
					fillCol = c
				}
			}
			drawRoundRectShadowed(p, pill, 13.0, scaleAlpha(fillCol, alpha), pal, fastShadows, 6.0, 2.0)
			if !hideThis && m.Label != "" {
				drawTextAligned(p, m.Label, float32(pt.X), float32(pt.Y), 12.0, 600, scaleAlpha(pal.PillInk, alpha), canvas.TextAlignCenter, "middle")
			}
		}
		if !hideThis && m.Caption != nil && strings.TrimSpace(*m.Caption) != "" {
			drawTextAligned(p, *m.Caption, float32(pt.X), float32(pt.Y+18.0), 12.0, 600, scaleAlpha(pal.Ink, alpha), canvas.TextAlignCenter, "top")
		}
	}
}

func paintTextUI(p *ui.Painter, rect canvas.Rect2, variant canvas.TextVariant, label string, highlight *string, align canvas.TextAlign, fontSize *float32, fill *canvas.WbFill, color *string, pal *WhiteboardPalette, alpha float32, hideText bool) {
	if fill != nil {
		tone := pal.Tone(*fill)
		ur := uiRect(rect)
		p.Fill(ur, scaleAlpha(tone.Fill, alpha), 8.0)
		p.Border(ur, scaleAlpha(tone.Border, alpha), 1.0, 8.0)
	}
	ink := pal.Ink
	if variant == canvas.TextSubtitle {
		ink = pal.Muted
	}
	if color != nil {
		if c, ok := ParseHexColor(*color); ok {
			ink = c
		}
	}
	ink = scaleAlpha(ink, alpha)

	switch variant {
	case canvas.TextTitle:
		if hideText {
			return
		}
		fs := f32Or(fontSize, 30.0)
		x := float32(rect.X)
		switch align {
		case canvas.TextAlignCenter:
			x = float32(rect.Center().X)
		case canvas.TextAlignRight:
			x = float32(rect.Right())
		}
		drawTextAligned(p, label, x, float32(rect.Y+4.0), fs, 600, ink, align, "top")
	case canvas.TextSubtitle:
		if hideText {
			return
		}
		fs := f32Or(fontSize, 13.5)
		if highlight != nil {
			if span, ok := canvas.LocateHighlightSpan(label, *highlight, float64(fs), rect.W, align); ok {
				pillX := float32(rect.X + span.BoxOffsetX)
				p.Fill(ui.Rect{X: pillX, Y: float32(rect.Y), W: float32(span.BoxWidth), H: 21.0}, scaleAlpha(pal.HighlightBg, alpha), 4.0)
				beforeX := float32(rect.X)
				if align != canvas.TextAlignLeft {
					beforeX = float32(rect.X + span.BoxOffsetX + 5.0 - canvas.MeasureTextSpan(span.Before, float64(fs), false))
				}
				ty := float32(rect.Y + 3.0)
				if span.Before != "" {
					drawTextAligned(p, span.Before, beforeX, ty, fs, 400, ink, canvas.TextAlignLeft, "top")
				}
				drawTextAligned(p, span.Highlighted, pillX+5.0, ty, fs, 500, scaleAlpha(pal.HighlightInk, alpha), canvas.TextAlignLeft, "top")
				if span.After != "" {
					drawTextAligned(p, span.After, pillX+float32(span.BoxWidth)-5.0, ty, fs, 400, ink, canvas.TextAlignLeft, "top")
				}
				return
			}
		}
		drawTextAligned(p, label, float32(rect.X), float32(rect.Y+3.0), fs, 400, ink, canvas.TextAlignLeft, "top")
	case canvas.TextCallout:
		ix := float32(rect.X + 12.0)
		iy := float32(rect.Y + 15.0)
		tri := &ui.Path{}
		tri.MoveTo(ix, iy-9.0).LineTo(ix+9.0, iy+7.0).LineTo(ix-9.0, iy+7.0).Close()
		p.FillPath(tri, scaleAlpha(rgbHex(0xffe380), alpha))
		p.StrokePath(tri, 1.5, scaleAlpha(pal.Ink, alpha))
		drawTextAligned(p, "!", ix, iy+1.5, 10.0, 700, scaleAlpha(rgbHex(0x1c1917), alpha), canvas.TextAlignCenter, "middle")
		if !hideText {
			lines := canvas.WrapText(label, math.Max(rect.W-34.0, 60.0), 12.0, false, 3)
			for i, line := range lines {
				drawTextAligned(p, line, float32(rect.X+28.0), float32(rect.Y+6.0+float64(i)*16.0), 12.0, 500, scaleAlpha(pal.Ink, alpha), canvas.TextAlignLeft, "top")
			}
		}
	default:
		if hideText {
			return
		}
		fs := f32Or(fontSize, 13.0)
		lines := canvas.WrapText(label, math.Max(rect.W-16.0, 48.0), float64(fs), false, 6)
		tx := float32(rect.X + 8.0)
		switch align {
		case canvas.TextAlignCenter:
			tx = float32(rect.Center().X)
		case canvas.TextAlignRight:
			tx = float32(rect.Right() - 8.0)
		}
		for i, line := range lines {
			drawTextAligned(p, line, tx, float32(rect.Y+6.0+float64(i)*(float64(fs)+5.0)), fs, 400, ink, align, "top")
		}
	}
}

func paintTableUI(p *ui.Painter, rect canvas.Rect2, headers []string, rows [][]string, fill canvas.WbFill, pal *WhiteboardPalette, alpha float32, fastShadows bool) {
	tone := pal.Tone(fill)
	layout := canvas.LayoutTable(rect, headers, rows)
	ur := uiRect(rect)
	drawRoundRectShadowed(p, ur, 8.0, scaleAlpha(tone.Fill, alpha), pal, fastShadows, 8.0, 2.0)

	if layout.HeaderHeight > 0 {
		hb := ui.Rect{X: float32(rect.X), Y: float32(rect.Y), W: float32(rect.W), H: float32(layout.HeaderHeight)}
		p.Fill(hb, scaleAlpha(pal.TableHeaderBg, alpha), 8.0)
	}
	p.Border(ur, scaleAlpha(tone.Border, alpha), 1.2, 8.0)

	lineCol := scaleAlpha(pal.Line, alpha)
	for c := 1; c < layout.ColCount; c++ {
		cx := float32(rect.X + float64(c)*layout.ColWidth)
		p.Line(cx, float32(rect.Y), cx, float32(rect.Bottom()), 1.0, lineCol)
	}
	if layout.HeaderHeight > 0 {
		hy := float32(rect.Y + layout.HeaderHeight)
		p.Line(float32(rect.X), hy, float32(rect.Right()), hy, 1.1, scaleAlpha(tone.Border, alpha))
	}
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		ry := float32(rect.Y + layout.HeaderHeight + float64(rIdx)*layout.RowHeight)
		if ry < float32(rect.Bottom()) {
			p.Line(float32(rect.X), ry, float32(rect.Right()), ry, 1.0, lineCol)
		}
	}

	if layout.HeaderHeight > 0 {
		for c := 0; c < len(headers) && c < layout.ColCount; c++ {
			drawTextAligned(p, headers[c], float32(rect.X+float64(c)*layout.ColWidth+10.0), float32(rect.Y+layout.HeaderHeight*0.5), 12.0, 600, scaleAlpha(pal.Ink, alpha), canvas.TextAlignLeft, "middle")
		}
	}
	for rIdx, row := range rows {
		cy := rect.Y + layout.HeaderHeight + (float64(rIdx)+0.5)*layout.RowHeight
		if cy > rect.Bottom()-4.0 {
			break
		}
		for c := 0; c < len(row) && c < layout.ColCount; c++ {
			drawTextAligned(p, row[c], float32(rect.X+float64(c)*layout.ColWidth+10.0), float32(cy), 11.5, 400, scaleAlpha(pal.Muted, alpha), canvas.TextAlignLeft, "middle")
		}
	}
}

func paintImageCardUI(p *ui.Painter, rect canvas.Rect2, alt *string, uri string, pal *WhiteboardPalette, alpha float32) {
	ur := uiRect(rect)
	p.Fill(ur, scaleAlpha(pal.ToneSide.Fill, alpha), 10.0)
	p.Border(ur, scaleAlpha(pal.ToneSide.Border, alpha), 1.25, 10.0)

	cx := float32(rect.Center().X)
	cy := float32(rect.Center().Y - 6.0)
	mtn := &ui.Path{}
	mtn.MoveTo(cx-22, cy+14).LineTo(cx-7, cy-6).LineTo(cx+6, cy+8).LineTo(cx+14, cy-1).LineTo(cx+24, cy+14).Close()
	p.FillPath(mtn, scaleAlpha(pal.Faint, alpha))

	caption := uri
	if alt != nil && *alt != "" {
		caption = *alt
	}
	if caption != "" {
		drawTextAligned(p, caption, float32(rect.Center().X), float32(rect.Bottom()-8.0), 11.0, 500, scaleAlpha(pal.Muted, alpha), canvas.TextAlignCenter, "bottom")
	}
}

func paintHTMLCardUI(p *ui.Painter, rect canvas.Rect2, title *string, pal *WhiteboardPalette, alpha float32) {
	ur := uiRect(rect)
	p.Fill(ur, scaleAlpha(pal.ToneDefault.Fill, alpha), 10.0)
	p.Border(ur, scaleAlpha(pal.ToneDefault.Border, alpha), 1.25, 10.0)
	bar := ui.Rect{X: float32(rect.X), Y: float32(rect.Y), W: float32(rect.W), H: 26.0}
	p.Fill(bar, scaleAlpha(pal.ContainerHeaderBg, alpha), 10.0)
	t := "Embed"
	if title != nil {
		t = *title
	}
	drawTextAligned(p, t, float32(rect.X+10.0), float32(rect.Y+13.0), 11.0, 600, scaleAlpha(pal.Ink, alpha), canvas.TextAlignLeft, "middle")
}

func paintEmbeddedSVGUI(p *ui.Painter, x, y, w, h float64, svgSrc string) {
	svg := CachedSVGDrawing(svgSrc)
	if svg == nil {
		return
	}
	p.Image(svg, ui.Rect{X: float32(x), Y: float32(y), W: float32(w), H: float32(h)}, ui.Contain)
}

func paintInkStrokeUI(p *ui.Painter, points []canvas.StrokePoint, stroke string, strokeWidth float32, mode canvas.InkMode, pal *WhiteboardPalette, alpha float32) {
	if len(points) == 0 {
		return
	}
	first, last := points[0], points[len(points)-1]
	key := fmt.Sprintf("ink:%d:%s:%.2f:%.1f,%.1f->%.1f,%.1f", len(points), mode, strokeWidth, first.X, first.Y, last.X, last.Y)
	path := cachedWBPath(key, func() *ui.Path {
		contour := canvas.BuildInkOutline(points, strokeWidth, mode)
		if len(contour) == 0 {
			return nil
		}
		out := &ui.Path{}
		out.MoveTo(float32(contour[0].X), float32(contour[0].Y))
		for _, pt := range contour[1:] {
			out.LineTo(float32(pt.X), float32(pt.Y))
		}
		out.Close()
		return out
	})
	if path == nil {
		return
	}
	col := pal.Ink
	if c, ok := ParseHexColor(stroke); ok {
		col = c
	}
	modeAlpha := float32(0.95)
	if mode == canvas.InkHighlighter {
		modeAlpha = 0.34
	}
	p.FillPath(path, scaleAlpha(col, modeAlpha*alpha))
}
