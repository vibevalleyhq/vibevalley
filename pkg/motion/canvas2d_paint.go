package motion

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// paintDrawCmds renders an immediate-mode vv:motion command stream
// directly onto a mygo GPU ui.Painter. Coordinates in cmds are top-left logical units
// [0..stageW, 0..stageH]; this function translates from the centered ReactiveNode space.
func (p *Project) paintDrawCmds(painter *ui.Painter, cmds []drawCmd, scale float32, stageW, stageH float32, parentAlpha float64) {
	if len(cmds) == 0 || parentAlpha <= 0.002 {
		return
	}
	painter.Transform(ui.Translation(-stageW*0.5*scale, -stageH*0.5*scale), func() {
		if !coreTextAvailable() {
			p.prewarmMotionText(painter, cmds, scale, ui.Identity)
		}
		p.execDrawCmdList(painter, cmds, scale, parentAlpha, ui.Identity)
	})
}

func (p *Project) prewarmMotionText(painter *ui.Painter, cmds []drawCmd, scale float32, curM ui.Matrix) {
	for i := range cmds {
		cmd := &cmds[i]
		switch cmd.Op {
		case "text":
			if cmd.Text != "" {
				p.paintCanvasText(painter, cmd, scale, 0.005)
			}
		case "group":
			if len(cmd.Children) == 0 {
				continue
			}
			m, ok := motionGroupMatrix(cmd.Group, scale)
			if !ok {
				continue
			}
			applyM, nextM := m, m.Then(curM)
			if cmd.Group != nil && cmd.Group.Reset && curM != ui.Identity {
				if inv, iok := invertMatrix2D(curM); iok {
					applyM = m.Then(inv)
					nextM = m
				}
			}
			if applyM == ui.Identity {
				p.prewarmMotionText(painter, cmd.Children, scale, nextM)
			} else {
				painter.Transform(applyM, func() {
					p.prewarmMotionText(painter, cmd.Children, scale, nextM)
				})
			}
		}
	}
}

func motionGroupMatrix(g *groupSpec, scale float32) (ui.Matrix, bool) {
	if g == nil {
		return ui.Identity, true
	}
	m := ui.Identity
	if g.HasOrigin && (g.OriginX != 0 || g.OriginY != 0) {
		m = m.Then(ui.Translation(float32(-g.OriginX)*scale, float32(-g.OriginY)*scale))
	}
	if g.Matrix != nil {
		mt := *g.Matrix
		m = m.Then(ui.Matrix{
			A: float32(mt[0]), B: float32(mt[1]),
			C: float32(mt[2]), D: float32(mt[3]),
			X: float32(mt[4]) * scale, Y: float32(mt[5]) * scale,
		})
	}
	if g.HasScale && (g.ScaleX != 1 || g.ScaleY != 1) {
		if math.Abs(g.ScaleX) < 1e-5 || math.Abs(g.ScaleY) < 1e-5 {
			return ui.Identity, false
		}
		m = m.Then(ui.Scaling(float32(g.ScaleX), float32(g.ScaleY)))
	}
	if g.Rotate != 0 {
		m = m.Then(ui.Rotation(float32(g.Rotate * 180.0 / math.Pi)))
	}
	if g.HasOrigin && (g.OriginX != 0 || g.OriginY != 0) {
		m = m.Then(ui.Translation(float32(g.OriginX)*scale, float32(g.OriginY)*scale))
	}
	if g.X != 0 || g.Y != 0 {
		m = m.Then(ui.Translation(float32(g.X)*scale, float32(g.Y)*scale))
	}
	return m, true
}

func (p *Project) execDrawCmdList(painter *ui.Painter, cmds []drawCmd, scale float32, alpha float64, curM ui.Matrix) {
	for i := 0; i < len(cmds); i++ {
		cmd := &cmds[i]
		cmdAlpha := alpha
		if cmd.Alpha > 0 && cmd.Alpha < 1 {
			cmdAlpha *= cmd.Alpha
		}
		if cmdAlpha <= 0.002 {
			continue
		}
		if cmd.Blur > 0.35 || isSpecialBlend(cmd.Blend) ||
			(cmd.Group != nil && (cmd.Group.Blur > 0.35 || isSpecialBlend(cmd.Group.Blend))) {
			p.paintDrawCmdGPU(painter, cmd, scale, alpha, curM)
			continue
		}
		switch cmd.Op {
		case "clear":
			// No-op on opaque stage; individual scenes fill their own backdrop.
		case "fill":
			if len(cmds) > i+1 && cmd.Path != nil && cmd.Path.D != "" && cmds[i+1].Op == "stroke" {
				if count := paintOutlinedPolygon(painter, cmds[i:], scale, alpha, cmdAlpha); count > 0 {
					i += count
					continue
				}
			}
			p.paintMotionFill(painter, cmd, scale, cmdAlpha)
		case "stroke":
			if !p.paintRepeatedCurve(painter, cmd, scale, cmdAlpha, curM) {
				p.paintMotionStroke(painter, cmd, scale, cmdAlpha)
			}
		case "text":
			p.paintCanvasText(painter, cmd, scale, cmdAlpha)
		case "image":
			p.paintCanvasImage(painter, cmd, scale, cmdAlpha)
		case "group":
			p.paintCanvasGroup(painter, cmd, scale, alpha, curM)
		case "cachedLayer":
			p.paintCachedLayer(painter, cmd, scale, cmdAlpha, curM)
		case "lines":
			p.paintCanvasLines(painter, cmd, scale, cmdAlpha)
		case "discs":
			p.paintCanvasDiscs(painter, cmd, scale, cmdAlpha)
		case "ribbon":
			p.paintCanvasRibbon(painter, cmd, scale, cmdAlpha)
		case "gpuTarget":
			p.paintGPUTarget(painter, cmd, scale, cmdAlpha)
		case "scene3d":
			p.paintScene3D(painter, cmd, scale, cmdAlpha)
		case "video":
			p.paintVideoFrame(painter, cmd, scale, cmdAlpha)
		}
	}
}

func (p *Project) paintCanvasGroup(painter *ui.Painter, cmd *drawCmd, scale float32, parentAlpha float64, curM ui.Matrix) {
	g := cmd.Group
	if g == nil {
		p.execDrawCmdList(painter, cmd.Children, scale, parentAlpha, curM)
		return
	}
	nextAlpha := parentAlpha
	if g.HasAlpha {
		nextAlpha *= clamp01(g.Alpha)
	}
	if nextAlpha <= 0.002 {
		return
	}

	m, ok := motionGroupMatrix(g, scale)
	if !ok {
		return
	}
	applyM, nextM := m, m.Then(curM)
	if g.Reset && curM != ui.Identity {
		if inv, iok := invertMatrix2D(curM); iok {
			applyM = m.Then(inv)
			nextM = m
		}
	}

	runBody := func() {
		if g.Clip != nil {
			if g.Clip.Box != nil {
				b := *g.Clip.Box
				r := ui.Rect{X: float32(b[0]) * scale, Y: float32(b[1]) * scale, W: float32(b[2]) * scale, H: float32(b[3]) * scale}
				painter.Clip(r, 0, func() { p.execDrawCmdList(painter, cmd.Children, scale, nextAlpha, nextM) })
				return
			}
			if g.Clip.RoundRect != nil {
				b := *g.Clip.RoundRect
				r := ui.Rect{X: float32(b[0]) * scale, Y: float32(b[1]) * scale, W: float32(b[2]) * scale, H: float32(b[3]) * scale}
				painter.Clip(r, float32(b[4])*scale, func() { p.execDrawCmdList(painter, cmd.Children, scale, nextAlpha, nextM) })
				return
			}
			if g.Clip.Circle != nil {
				c := *g.Clip.Circle
				rad := float32(c[2]) * scale
				r := ui.Rect{X: float32(c[0])*scale - rad, Y: float32(c[1])*scale - rad, W: rad * 2, H: rad * 2}
				painter.Clip(r, rad, func() { p.execDrawCmdList(painter, cmd.Children, scale, nextAlpha, nextM) })
				return
			}
			if g.Clip.D != "" && len(cmd.Children) == 1 && p.paintPolygonLayer(painter, g.Clip.D, &cmd.Children[0], scale, nextAlpha, nextM) {
				return
			}
			if cp, isLogical := p.resolveMotionPath(g.Clip, scale); cp != nil {
				if isLogical {
					painter.Transform(ui.Scaling(scale, scale), func() {
						painter.ClipPath(cp, func() {
							painter.Transform(ui.Scaling(1/scale, 1/scale), func() {
								p.execDrawCmdList(painter, cmd.Children, scale, nextAlpha, nextM)
							})
						})
					})
				} else {
					painter.ClipPath(cp, func() { p.execDrawCmdList(painter, cmd.Children, scale, nextAlpha, nextM) })
				}
				return
			}
		}
		p.execDrawCmdList(painter, cmd.Children, scale, nextAlpha, nextM)
	}

	if applyM == ui.Identity {
		runBody()
	} else {
		painter.Transform(applyM, runBody)
	}
}

func (p *Project) paintMotionFill(painter *ui.Painter, cmd *drawCmd, scale float32, alpha float64) {
	if cmd.Path == nil || cmd.Paint == nil {
		return
	}
	// Fast-path GPU rects / rounded rects / circles when solid or gradient
	if cmd.Path.Box != nil {
		b := *cmd.Path.Box
		r := ui.Rect{X: float32(b[0]) * scale, Y: float32(b[1]) * scale, W: float32(b[2]) * scale, H: float32(b[3]) * scale}
		if r.W <= 0 || r.H <= 0 {
			return
		}
		paintMotionRectShadow(painter, r, 0, cmd.Shadow, scale, alpha)
		paintMotionRectWithPaint(painter, r, 0, cmd.Paint, scale, alpha)
		return
	}
	if cmd.Path.RoundRect != nil {
		b := *cmd.Path.RoundRect
		r := ui.Rect{X: float32(b[0]) * scale, Y: float32(b[1]) * scale, W: float32(b[2]) * scale, H: float32(b[3]) * scale}
		if r.W <= 0 || r.H <= 0 {
			return
		}
		rad := min(float32(b[4])*scale, min(r.W, r.H)*0.5)
		paintMotionRectShadow(painter, r, rad, cmd.Shadow, scale, alpha)
		paintMotionRectWithPaint(painter, r, rad, cmd.Paint, scale, alpha)
		return
	}
	if cmd.Path.Circle != nil {
		c := *cmd.Path.Circle
		rad := float32(c[2]) * scale
		if rad <= 0 {
			return
		}
		if cmd.Blur > 1 {
			if col, ok := motionPaintSolidColor(cmd.Paint); ok {
				ex := rad + float32(cmd.Blur)*scale*1.5
				r := ui.Rect{X: float32(c[0])*scale - ex, Y: float32(c[1])*scale - ex, W: ex * 2, H: ex * 2}
				painter.FillRadialGradient(r, ui.RadialGradient{
					Center: ui.Point{X: 0.5, Y: 0.5}, Radius: ex,
					Stops: []ui.GradientStop{
						{At: 0, Color: col.StyleColor(alpha * 0.85)},
						{At: 0.45, Color: col.StyleColor(alpha * 0.45)},
						{At: 1, Color: col.StyleColor(0)},
					},
				}, ex)
				return
			}
		}
		r := ui.Rect{X: float32(c[0])*scale - rad, Y: float32(c[1])*scale - rad, W: rad * 2, H: rad * 2}
		paintMotionRectShadow(painter, r, rad, cmd.Shadow, scale, alpha)
		paintMotionRectWithPaint(painter, r, rad, cmd.Paint, scale, alpha)
		return
	}
	if cmd.Path.Ellipse != nil && cmd.Blur > 1 {
		e := *cmd.Path.Ellipse
		rx, ry := float32(e[2])*scale, float32(e[3])*scale
		if rx > 0 && ry > 0 {
			if col, ok := motionPaintSolidColor(cmd.Paint); ok {
				ex := rx + float32(cmd.Blur)*scale*1.5
				ey := ry + float32(cmd.Blur)*scale*1.5
				r := ui.Rect{X: float32(e[0])*scale - ex, Y: float32(e[1])*scale - ey, W: ex * 2, H: ey * 2}
				painter.FillRadialGradient(r, ui.RadialGradient{
					Center: ui.Point{X: 0.5, Y: 0.5}, Radius: max(ex, ey),
					Stops: []ui.GradientStop{
						{At: 0, Color: col.StyleColor(alpha * 0.85)},
						{At: 0.45, Color: col.StyleColor(alpha * 0.45)},
						{At: 1, Color: col.StyleColor(0)},
					},
				}, min(ex, ey))
				return
			}
		}
	}

	if cmd.Path.D != "" && paintConvexPolygon(painter, cmd, scale, alpha) {
		return
	}
	path, isLogical := p.resolveMotionPath(cmd.Path, scale)
	if path == nil {
		return
	}
	if cmd.Rule == "evenodd" {
		path.FillRule(ui.EvenOdd)
	}
	drawPath := func() {
		if cmd.Paint.Kind == "linear" && len(cmd.Paint.Stops) >= 2 {
			stops := buildGradStops(cmd.Paint.Stops, alpha)
			dx := cmd.Paint.X1 - cmd.Paint.X0
			dy := cmd.Paint.Y1 - cmd.Paint.Y0
			angle := float32(math.Atan2(dx, -dy) * 180.0 / math.Pi)
			painter.FillPathGradient(path, ui.LinearGradient{Angle: angle, Stops: stops})
			return
		}
		col, ok := motionPaintSolidColor(cmd.Paint)
		if !ok {
			return
		}
		painter.FillPath(path, col.StyleColor(alpha))
	}
	if isLogical {
		painter.Transform(ui.Scaling(scale, scale), drawPath)
	} else {
		drawPath()
	}
}

func (p *Project) paintMotionStroke(painter *ui.Painter, cmd *drawCmd, scale float32, alpha float64) {
	if cmd.Path == nil || cmd.Paint == nil || cmd.LineWidth <= 0 {
		return
	}
	sw := float32(cmd.LineWidth) * scale
	col, hasCol := motionPaintSolidColor(cmd.Paint)

	// Fast-path solid non-dashed rect/roundRect/circle borders
	if len(cmd.Dash) < 2 && cmd.Paint.Kind == "color" && hasCol {
		if cmd.Path.Box != nil {
			b := *cmd.Path.Box
			r := ui.Rect{X: float32(b[0]) * scale, Y: float32(b[1]) * scale, W: float32(b[2]) * scale, H: float32(b[3]) * scale}
			if r.W > 0 && r.H > 0 {
				painter.Border(r, col.StyleColor(alpha), sw, 0)
			}
			return
		}
		if cmd.Path.RoundRect != nil {
			b := *cmd.Path.RoundRect
			r := ui.Rect{X: float32(b[0]) * scale, Y: float32(b[1]) * scale, W: float32(b[2]) * scale, H: float32(b[3]) * scale}
			if r.W > 0 && r.H > 0 {
				rad := min(float32(b[4])*scale, min(r.W, r.H)*0.5)
				painter.Border(r, col.StyleColor(alpha), sw, rad)
			}
			return
		}
		if cmd.Path.Circle != nil {
			c := *cmd.Path.Circle
			rad := float32(c[2]) * scale
			if rad > 0 {
				r := ui.Rect{X: float32(c[0])*scale - rad, Y: float32(c[1])*scale - rad, W: rad * 2, H: rad * 2}
				painter.Border(r, col.StyleColor(alpha), sw, rad)
			}
			return
		}
		if tryStrokeMotionPolyline(painter, cmd, scale, alpha, col) {
			return
		}
	}

	if cmd.Path.D != "" && paintConvexPolygon(painter, cmd, scale, alpha) {
		return
	}
	path, isLogical := p.resolveMotionPath(cmd.Path, scale)
	if path == nil {
		return
	}
	applyCapJoin(path, cmd.LineCap, cmd.LineJoin)
	strokeScale := scale
	if isLogical {
		strokeScale = 1
	}
	effW := float32(cmd.LineWidth) * strokeScale
	if len(cmd.Dash) >= 2 {
		dashes := make([]float32, len(cmd.Dash))
		for i, d := range cmd.Dash {
			dashes[i] = max(float32(0.5), float32(d)*strokeScale)
		}
		path.Dash(float32(cmd.DashOffset)*strokeScale, dashes...)
	} else {
		path.Dash(0)
	}
	drawStroke := func() {
		if cmd.Paint.Kind == "linear" && len(cmd.Paint.Stops) >= 2 {
			stops := buildGradStops(cmd.Paint.Stops, alpha)
			dx := cmd.Paint.X1 - cmd.Paint.X0
			dy := cmd.Paint.Y1 - cmd.Paint.Y0
			angle := float32(math.Atan2(dx, -dy) * 180.0 / math.Pi)
			painter.StrokePathGradient(path, effW, ui.LinearGradient{Angle: angle, Stops: stops})
			return
		}
		if hasCol {
			painter.StrokePath(path, effW, col.StyleColor(alpha))
		}
	}
	if isLogical {
		painter.Transform(ui.Scaling(scale, scale), drawStroke)
	} else {
		drawStroke()
	}
}

func (p *Project) paintCanvasText(painter *ui.Painter, cmd *drawCmd, scale float32, alpha float64) {
	if cmd.Text == "" {
		return
	}
	fam, fs, fw, italic := parseCSSFont(cmd.Font)
	scaledFS := max(float32(5), float32(fs)*scale)

	// Fast path on macOS: exact CoreText shaping/kerning/baseline matching Motion's LineLayout.swift.
	fillCol, hasFill := motionPaintSolidColor(cmd.Paint)
	strokeCol, hasStroke := motionPaintSolidColor(cmd.StrokePaint)
	strokeW := 0.0
	if hasStroke && cmd.StrokeWidth > 0 {
		strokeW = cmd.StrokeWidth * float64(scale)
	}
	if ct, ok := coreTextRenderLine(cmd.Text, fam, float64(scaledFS), fw, italic, cmd.LetterSpacing*float64(scale), fillCol, hasFill, strokeCol, strokeW); ok && ct != nil && ct.bm != nil {
		bx := float32(cmd.X) * scale
		switch strings.ToLower(cmd.Align) {
		case "center":
			bx -= ct.width * 0.5
		case "right", "end":
			bx -= ct.width
		}
		by := float32(cmd.Y) * scale
		switch strings.ToLower(cmd.Baseline) {
		case "top":
			by += ct.ascent
		case "hanging":
			by += ct.ascent * 0.8
		case "middle":
			by += (ct.ascent - ct.desc) * 0.5
		case "bottom", "ideographic":
			by -= ct.desc
		}
		src := ui.Rect{W: float32(ct.pixW), H: float32(ct.pixH)}
		dst := ui.Rect{X: bx - ct.pad, Y: by - ct.baseFromTop, W: float32(ct.pixW) / ct.hiDPI, H: float32(ct.pixH) / ct.hiDPI}
		drawCT := func() {
			if cmd.Shadow != nil {
				if shCol, sok := parseColorCached(cmd.Shadow.Color); sok {
					if shCT, ok2 := coreTextRenderLine(cmd.Text, fam, float64(scaledFS), fw, italic, cmd.LetterSpacing*float64(scale), shCol, true, rgbAf{}, 0); ok2 && shCT != nil {
						sd := dst
						sd.X += float32(cmd.Shadow.OX) * scale
						sd.Y += float32(cmd.Shadow.OY) * scale
						painter.ImageRegion(shCT.bm, ui.Rect{W: float32(shCT.pixW), H: float32(shCT.pixH)}, sd, ui.ImageOptions{
							Tint: style.RGBA(255, 255, 255, float32(clamp01(alpha*0.85))),
						})
					}
				}
			}
			painter.ImageRegion(ct.bm, src, dst, ui.ImageOptions{
				Tint: style.RGBA(255, 255, 255, float32(clamp01(alpha))),
			})
		}
		if cmd.MaxWidth > 0 && ct.width > float32(cmd.MaxWidth)*scale && ct.width > 1 {
			squash := (float32(cmd.MaxWidth) * scale) / ct.width
			cx := float32(cmd.X) * scale
			painter.Transform(ui.Translation(-cx, 0).Then(ui.Scaling(squash, 1)).Then(ui.Translation(cx, 0)), drawCT)
			return
		}
		drawCT()
		return
	}

	maxW := float32(4096) * scale
	if cmd.MaxWidth > 0 {
		maxW = max(float32(8), float32(cmd.MaxWidth)*scale)
	}
	lay := p.shapeTextCached(painter, cmd.Text, fam, scaledFS, fw, maxW)

	tx := float32(cmd.X) * scale
	switch strings.ToLower(cmd.Align) {
	case "center":
		tx -= lay.width * 0.5
	case "right", "end":
		tx -= lay.width
	}

	ty := float32(cmd.Y) * scale
	switch strings.ToLower(cmd.Baseline) {
	case "top", "hanging":
		// ty is top of text box
	case "middle":
		ty -= lay.height * 0.5
	case "bottom", "ideographic":
		ty -= lay.height
	default:
		// alphabetic baseline: ascent is ~0.80 of line height
		ty -= lay.height * 0.80
	}

	drawRun := func() {
		if cmd.Shadow != nil {
			if sc, ok := parseColorCached(cmd.Shadow.Color); ok {
				lay.draw(painter, tx+float32(cmd.Shadow.OX)*scale, ty+float32(cmd.Shadow.OY)*scale, sc.StyleColor(alpha*0.85))
			}
		}
		if cmd.StrokePaint != nil && cmd.StrokeWidth > 0 {
			if sc, ok := motionPaintSolidColor(cmd.StrokePaint); ok {
				off := max(float32(0.5), float32(cmd.StrokeWidth)*scale*0.35)
				scCol := sc.StyleColor(alpha)
				lay.draw(painter, tx-off, ty, scCol)
				lay.draw(painter, tx+off, ty, scCol)
				lay.draw(painter, tx, ty-off, scCol)
				lay.draw(painter, tx, ty+off, scCol)
			}
		}
		if cmd.Paint != nil {
			if fc, ok := motionPaintSolidColor(cmd.Paint); ok {
				lay.draw(painter, tx, ty, fc.StyleColor(alpha))
			}
		}
	}

	if cmd.MaxWidth > 0 && lay.width > float32(cmd.MaxWidth)*scale && lay.width > 1 {
		squash := (float32(cmd.MaxWidth) * scale) / lay.width
		cx := float32(cmd.X) * scale
		m := ui.Translation(-cx, 0).Then(ui.Scaling(squash, 1)).Then(ui.Translation(cx, 0))
		painter.Transform(m, drawRun)
		return
	}
	drawRun()
}

func (p *Project) paintCanvasImage(painter *ui.Painter, cmd *drawCmd, scale float32, alpha float64) {
	if cmd.ImgSrc == "" {
		return
	}
	pixelated := cmd.Smooth != nil && !*cmd.Smooth
	bm := p.loadCachedBitmap(cmd.ImgSrc, pixelated)
	if bm == nil {
		return
	}
	bw, bh := bm.Size()
	sx, sy, sw, sh := float32(cmd.SX), float32(cmd.SY), float32(cmd.SW), float32(cmd.SH)
	if sw <= 0 {
		sw = float32(bw)
	}
	if sh <= 0 {
		sh = float32(bh)
	}
	dw := float32(cmd.DW) * scale
	dh := float32(cmd.DH) * scale
	if dw <= 0 {
		dw = sw * scale
	}
	if dh <= 0 {
		dh = sh * scale
	}
	dst := ui.Rect{X: float32(cmd.DX) * scale, Y: float32(cmd.DY) * scale, W: dw, H: dh}
	src := ui.Rect{X: sx, Y: sy, W: sw, H: sh}
	painter.ImageRegion(bm, src, dst, ui.ImageOptions{
		Tint: style.RGBA(255, 255, 255, float32(clamp01(alpha))),
	})
}

func (p *Project) paintCanvasDiscs(painter *ui.Painter, cmd *drawCmd, scale float32, alpha float64) {
	for _, d := range cmd.Discs {
		if d.R <= 0 {
			continue
		}
		col, ok := parseColorCached(d.Color)
		if !ok {
			continue
		}
		rad := float32(d.R) * scale
		cx := float32(d.X) * scale
		cy := float32(d.Y) * scale
		if d.Soft > 0.05 {
			r := ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}
			painter.FillRadialGradient(r, ui.RadialGradient{
				Center: ui.Point{X: 0.5, Y: 0.5}, Radius: rad,
				Stops: []ui.GradientStop{
					{At: 0, Color: col.StyleColor(alpha)},
					{At: float32(clamp01(1 - d.Soft)), Color: col.StyleColor(alpha * 0.7)},
					{At: 1, Color: col.StyleColor(0)},
				},
			}, rad)
		} else {
			r := ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}
			painter.Fill(r, col.StyleColor(alpha), rad)
		}
	}
}

func (p *Project) paintCanvasRibbon(painter *ui.Painter, cmd *drawCmd, scale float32, alpha float64) {
	n := len(cmd.RibbonPts)
	if n < 2 || cmd.Paint == nil {
		return
	}
	col, ok := motionPaintSolidColor(cmd.Paint)
	if !ok {
		return
	}
	for i := 0; i < n-1; i++ {
		w0 := 2.0
		if i < len(cmd.RibbonWidths) {
			w0 = cmd.RibbonWidths[i]
		}
		w1 := w0
		if i+1 < len(cmd.RibbonWidths) {
			w1 = cmd.RibbonWidths[i+1]
		}
		w := float32((w0+w1)*0.5) * scale
		if w <= 0.1 {
			continue
		}
		painter.StrokePolyline(
			[][2]float32{
				{float32(cmd.RibbonPts[i][0]) * scale, float32(cmd.RibbonPts[i][1]) * scale},
				{float32(cmd.RibbonPts[i+1][0]) * scale, float32(cmd.RibbonPts[i+1][1]) * scale},
			},
			w, col.StyleColor(alpha),
		)
	}
}

func (p *Project) resolveMotionPath(spec *pathSpec, scale float32) (path *ui.Path, isLogical bool) {
	if spec == nil {
		return nil, false
	}
	if spec.Box != nil {
		b := *spec.Box
		out := &ui.Path{}
		x, y, w, h := float32(b[0])*scale, float32(b[1])*scale, float32(b[2])*scale, float32(b[3])*scale
		out.MoveTo(x, y)
		out.LineTo(x+w, y)
		out.LineTo(x+w, y+h)
		out.LineTo(x, y+h)
		out.Close()
		return out, false
	}
	if spec.RoundRect != nil {
		b := *spec.RoundRect
		r := ui.Rect{X: float32(b[0]) * scale, Y: float32(b[1]) * scale, W: float32(b[2]) * scale, H: float32(b[3]) * scale}
		rad := float32(b[4]) * scale
		return buildRoundedRectPath(r, [4]float32{rad, rad, rad, rad}), false
	}
	if spec.Circle != nil {
		c := *spec.Circle
		cx, cy, rad := float32(c[0])*scale, float32(c[1])*scale, float32(c[2])*scale
		return buildEllipsePath(cx, cy, rad, rad), false
	}
	if spec.Ellipse != nil {
		e := *spec.Ellipse
		return buildEllipsePath(float32(e[0])*scale, float32(e[1])*scale, float32(e[2])*scale, float32(e[3])*scale), false
	}
	if spec.D == "" {
		return nil, false
	}
	parsed := p.loadCachedPath(spec.D)
	if parsed == nil {
		return nil, false
	}
	return parsed, true
}

func buildEllipsePath(cx, cy, rx, ry float32) *ui.Path {
	const k = 0.552284749831
	p := &ui.Path{}
	p.MoveTo(cx+rx, cy)
	p.CubeTo(cx+rx, cy+ry*k, cx+rx*k, cy+ry, cx, cy+ry)
	p.CubeTo(cx-rx*k, cy+ry, cx-rx, cy+ry*k, cx-rx, cy)
	p.CubeTo(cx-rx, cy-ry*k, cx-rx*k, cy-ry, cx, cy-ry)
	p.CubeTo(cx+rx*k, cy-ry, cx+rx, cy-ry*k, cx+rx, cy)
	p.Close()
	return p
}

func paintMotionRectShadow(painter *ui.Painter, r ui.Rect, rad float32, sh *reactiveShadow, scale float32, alpha float64) {
	if sh == nil || sh.Color == "" {
		return
	}
	paintReactiveShadows(painter, r, rad, []reactiveShadow{*sh}, scale, alpha)
}

func paintMotionRectWithPaint(painter *ui.Painter, r ui.Rect, rad float32, pt *paintSpec, scale float32, alpha float64) {
	if pt == nil {
		return
	}
	switch pt.Kind {
	case "linear":
		if len(pt.Stops) >= 2 {
			stops := buildGradStops(pt.Stops, alpha)
			dx := pt.X1 - pt.X0
			dy := pt.Y1 - pt.Y0
			angle := float32(math.Atan2(dx, -dy) * 180.0 / math.Pi)
			painter.FillGradient(r, ui.LinearGradient{Angle: angle, Stops: stops}, rad)
			return
		}
	case "radial":
		if len(pt.Stops) >= 2 {
			stops := buildGradStops(pt.Stops, alpha)
			cx := float32(0.5)
			cy := float32(0.5)
			rr := float32(pt.R1) * scale
			if r.W > 1 {
				cx = (float32(pt.X1)*scale - r.X) / r.W
			}
			if r.H > 1 {
				cy = (float32(pt.Y1)*scale - r.Y) / r.H
			}
			painter.FillRadialGradient(r, ui.RadialGradient{
				Center: ui.Point{X: cx, Y: cy}, Radius: rr, Stops: stops,
			}, rad)
			return
		}
	}
	if col, ok := motionPaintSolidColor(pt); ok {
		painter.Fill(r, col.StyleColor(alpha), rad)
	}
}

func buildGradStops(in []vectorGradStop, alpha float64) []ui.GradientStop {
	stops := make([]ui.GradientStop, 0, len(in))
	for _, st := range in {
		c, _ := parseColorCached(st.Color)
		stops = append(stops, ui.GradientStop{At: float32(clamp01(st.Offset)), Color: c.StyleColor(alpha)})
	}
	return stops
}

func motionPaintSolidColor(pt *paintSpec) (rgbAf, bool) {
	if pt == nil {
		return rgbAf{}, false
	}
	if pt.Color != "" {
		return parseColorCached(pt.Color)
	}
	if len(pt.Stops) > 0 {
		return parseColorCached(pt.Stops[0].Color)
	}
	return rgbAf{}, false
}

// parseCSSFont extracts family, pixel size, and font weight from CSS font shorthands
// such as `600 48px "Inter", sans-serif` or `bold 24px/1.4 JetBrains Mono`.
func parseCSSFont(css string) (family string, size float64, weight int, italic bool) {
	family = "Inter"
	size = 24
	weight = 400
	s := strings.TrimSpace(css)
	if s == "" {
		return
	}
	// Locate the `<num>px` token.
	tokens := strings.Fields(s)
	sizeIdx := -1
	for i, tok := range tokens {
		low := strings.ToLower(tok)
		if low == "bold" {
			weight = 700
			continue
		}
		if low == "italic" || low == "oblique" {
			italic = true
			continue
		}
		if low == "normal" {
			continue
		}
		if w, err := strconv.Atoi(tok); err == nil && w >= 100 && w <= 900 && sizeIdx < 0 {
			weight = w
			continue
		}
		if pxIdx := strings.Index(low, "px"); pxIdx > 0 {
			if sz, err := strconv.ParseFloat(low[:pxIdx], 64); err == nil && sz > 0 {
				size = sz
				sizeIdx = i
				break
			}
		}
	}
	if sizeIdx >= 0 && sizeIdx+1 < len(tokens) {
		rest := strings.Join(tokens[sizeIdx+1:], " ")
		firstFam, _, _ := strings.Cut(rest, ",")
		firstFam = strings.Trim(strings.TrimSpace(firstFam), `"'`)
		if firstFam != "" {
			family = firstFam
		}
	}
	return
}
