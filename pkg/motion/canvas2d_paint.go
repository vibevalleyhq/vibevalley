package motion

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/pkg/motion/world3d"
)

// paintDrawCmds renders an immediate-mode vv:motion command stream
// directly onto a mygo GPU ui.Painter. Coordinates in cmds are top-left logical units
// [0..stageW, 0..stageH]; this function translates from the centered ReactiveNode space.
func (p *Project) paintDrawCmds(painter *ui.Painter, cmds []DrawCmd, scale float32, stageW, stageH float32, parentAlpha float64) {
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

func (p *Project) prewarmMotionText(painter *ui.Painter, cmds []DrawCmd, scale float32, curM ui.Matrix) {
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

func motionGroupMatrix(g *GroupSpec, scale float32) (ui.Matrix, bool) {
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

func (p *Project) execDrawCmdList(painter *ui.Painter, cmds []DrawCmd, scale float32, alpha float64, curM ui.Matrix) {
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

func (p *Project) paintCanvasGroup(painter *ui.Painter, cmd *DrawCmd, scale float32, parentAlpha float64, curM ui.Matrix) {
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

func (p *Project) paintMotionFill(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) {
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

func (p *Project) paintMotionStroke(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) {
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

func (p *Project) paintCanvasText(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) {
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
				if shCol, sok := ParseColorCached(cmd.Shadow.Color); sok {
					if shCT, ok2 := coreTextRenderLine(cmd.Text, fam, float64(scaledFS), fw, italic, cmd.LetterSpacing*float64(scale), shCol, true, RGBAf{}, 0); ok2 && shCT != nil {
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
			if sc, ok := ParseColorCached(cmd.Shadow.Color); ok {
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

func (p *Project) paintCanvasImage(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) {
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

func (p *Project) paintCanvasDiscs(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) {
	for _, d := range cmd.Discs {
		if d.R <= 0 {
			continue
		}
		col, ok := ParseColorCached(d.Color)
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

func (p *Project) paintCanvasRibbon(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) {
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

func (p *Project) resolveMotionPath(spec *PathSpec, scale float32) (path *ui.Path, isLogical bool) {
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

func paintMotionRectShadow(painter *ui.Painter, r ui.Rect, rad float32, sh *ReactiveShadow, scale float32, alpha float64) {
	if sh == nil || sh.Color == "" {
		return
	}
	paintReactiveShadows(painter, r, rad, []ReactiveShadow{*sh}, scale, alpha)
}

func paintMotionRectWithPaint(painter *ui.Painter, r ui.Rect, rad float32, pt *PaintSpec, scale float32, alpha float64) {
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

func buildGradStops(in []VectorGradStop, alpha float64) []ui.GradientStop {
	stops := make([]ui.GradientStop, 0, len(in))
	for _, st := range in {
		c, _ := ParseColorCached(st.Color)
		stops = append(stops, ui.GradientStop{At: float32(clamp01(st.Offset)), Color: c.StyleColor(alpha)})
	}
	return stops
}

func motionPaintSolidColor(pt *PaintSpec) (RGBAf, bool) {
	if pt == nil {
		return RGBAf{}, false
	}
	if pt.Color != "" {
		return ParseColorCached(pt.Color)
	}
	if len(pt.Stops) > 0 {
		return ParseColorCached(pt.Stops[0].Color)
	}
	return RGBAf{}, false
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

// DrawCmd is one strongly-typed immediate-mode 2D drawing operation emitted by
// vv:motion's Draw recorder and painted directly onto mygo GPU ui.Painter.
type DrawCmd struct {
	Op string `json:"op"` // "clear" | "fill" | "stroke" | "text" | "image" | "group" | "lines" | "discs" | "ribbon"

	// Geometry
	Path *PathSpec `json:"path,omitempty"`

	// Paint & Look
	Paint  *PaintSpec      `json:"paint,omitempty"`
	Alpha  float64         `json:"alpha,omitempty"`
	Blend  string          `json:"blend,omitempty"`
	Blur   float64         `json:"blur,omitempty"`
	Shadow *ReactiveShadow `json:"shadow,omitempty"`
	Rule   string          `json:"rule,omitempty"` // "nonzero" | "evenodd"

	// Stroke parameters
	LineWidth  float64   `json:"lineWidth,omitempty"`
	LineCap    string    `json:"lineCap,omitempty"`
	LineJoin   string    `json:"lineJoin,omitempty"`
	Miter      float64   `json:"miter,omitempty"`
	Dash       []float64 `json:"dash,omitempty"`
	DashOffset float64   `json:"dashOffset,omitempty"`

	// Text parameters
	Text          string     `json:"text,omitempty"`
	X             float64    `json:"x,omitempty"`
	Y             float64    `json:"y,omitempty"`
	Font          string     `json:"font,omitempty"`
	Align         string     `json:"align,omitempty"`
	Baseline      string     `json:"baseline,omitempty"`
	MaxWidth      float64    `json:"maxWidth,omitempty"`
	LetterSpacing float64    `json:"letterSpacing,omitempty"`
	StrokePaint   *PaintSpec `json:"strokePaint,omitempty"`
	StrokeWidth   float64    `json:"strokeWidth,omitempty"`

	// Image / Layer parameters
	ImgSrc string  `json:"imgSrc,omitempty"`
	SX     float64 `json:"sx,omitempty"`
	SY     float64 `json:"sy,omitempty"`
	SW     float64 `json:"sw,omitempty"`
	SH     float64 `json:"sh,omitempty"`
	DX     float64 `json:"dx,omitempty"`
	DY     float64 `json:"dy,omitempty"`
	DW     float64 `json:"dw,omitempty"`
	DH     float64 `json:"dh,omitempty"`
	Smooth *bool   `json:"smooth,omitempty"`

	// Group / Layer replay parameters
	LayerKey string     `json:"layerKey,omitempty"`
	Group    *GroupSpec `json:"group,omitempty"`
	Children []DrawCmd  `json:"children,omitempty"`

	// Batch / Ribbon parameters
	Lines        []LineSeg    `json:"lines,omitempty"`
	Discs        []DiscItem   `json:"discs,omitempty"`
	RibbonPts    [][2]float64 `json:"ribbonPts,omitempty"`
	RibbonWidths []float64    `json:"ribbonWidths,omitempty"`
	RibbonCap    string       `json:"ribbonCap,omitempty"`

	// Phase 2: Live Metal GPU target, 3D scene rasterizer, and on-demand video
	GPUTargetID int                `json:"gpuTargetId,omitempty"`
	Scene3D     *world3d.SceneSpec `json:"scene3d,omitempty"`
	VideoTime   float64            `json:"videoTime,omitempty"`
}

// PathSpec encodes either a fast-path primitive (box/roundRect/circle/ellipse) or an SVG path string.
type PathSpec struct {
	D         string      `json:"d,omitempty"`
	Box       *[4]float64 `json:"box,omitempty"`       // [x, y, w, h]
	RoundRect *[5]float64 `json:"roundRect,omitempty"` // [x, y, w, h, r]
	Circle    *[3]float64 `json:"circle,omitempty"`    // [cx, cy, r]
	Ellipse   *[4]float64 `json:"ellipse,omitempty"`   // [cx, cy, rx, ry]
}

// PaintSpec encodes a solid CSS color, linear gradient, or radial gradient.
type PaintSpec struct {
	Kind  string           `json:"kind"` // "color" | "linear" | "radial"
	Color string           `json:"color,omitempty"`
	X0    float64          `json:"x0,omitempty"`
	Y0    float64          `json:"y0,omitempty"`
	X1    float64          `json:"x1,omitempty"`
	Y1    float64          `json:"y1,omitempty"`
	R0    float64          `json:"r0,omitempty"`
	R1    float64          `json:"r1,omitempty"`
	Stops []VectorGradStop `json:"stops,omitempty"`
}

// GroupSpec encodes a d.group(opts, body) transform, alpha, and clip scope.
type GroupSpec struct {
	X         float64     `json:"x,omitempty"`
	Y         float64     `json:"y,omitempty"`
	OriginX   float64     `json:"ox,omitempty"`
	OriginY   float64     `json:"oy,omitempty"`
	HasOrigin bool        `json:"hasOrigin,omitempty"`
	Rotate    float64     `json:"rotate,omitempty"` // radians
	ScaleX    float64     `json:"sx,omitempty"`
	ScaleY    float64     `json:"sy,omitempty"`
	HasScale  bool        `json:"hasScale,omitempty"`
	Matrix    *[6]float64 `json:"matrix,omitempty"` // [a, b, c, d, e, f]
	Reset     bool        `json:"reset,omitempty"`
	Alpha     float64     `json:"alpha,omitempty"`
	HasAlpha  bool        `json:"hasAlpha,omitempty"`
	Blend     string      `json:"blend,omitempty"`
	Blur      float64     `json:"blur,omitempty"`
	Clip      *PathSpec   `json:"clip,omitempty"`
}

// LineSeg is one segment inside a LineBatch draw.
type LineSeg struct {
	X0    float64 `json:"x0"`
	Y0    float64 `json:"y0"`
	X1    float64 `json:"x1"`
	Y1    float64 `json:"y1"`
	Width float64 `json:"w"`
	Color string  `json:"c"`
}

// DiscItem is one disc inside a DiscBatch draw.
type DiscItem struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	R     float64 `json:"r"`
	Soft  float64 `json:"s,omitempty"`
	Color string  `json:"c"`
}

// Translation does not change the coverage of a local stroke. Reuse a
// full-size surface for recurring complex curves, sharing the layer budget.
type curveStroke struct {
	path              *ui.Path
	color             style.Color
	width, scale, dpi float32
}

func (p *Project) repeatedCurve(key curveStroke) bool {
	p.shaderMu.Lock()
	defer p.shaderMu.Unlock()
	if p.closed.Load() {
		return false
	}
	if slices.Contains(p.recentCurves[:], key) {
		return true
	}
	copy(p.recentCurves[1:], p.recentCurves[:])
	p.recentCurves[0] = key
	return false
}

func (p *Project) paintRepeatedCurve(g *ui.Painter, cmd *DrawCmd, scale float32, alpha float64, m ui.Matrix) bool {
	if cmd.Path == nil || len(cmd.Path.D) < 2048 || len(cmd.Path.D) > 256<<10 || !strings.ContainsAny(cmd.Path.D, "QqCc") || strings.ContainsAny(cmd.Path.D, "Aa") ||
		cmd.Paint == nil || cmd.Paint.Kind != "color" || cmd.Shadow != nil || len(cmd.Dash) > 0 || cmd.LineWidth <= 0 || cmd.LineCap != "" || cmd.LineJoin != "" || cmd.Blur != 0 || cmd.Blend != "" ||
		m.A != 1 || m.D != 1 || m.B != 0 || m.C != 0 {
		return false
	}
	col, ok := motionPaintSolidColor(cmd.Paint)
	if !ok {
		return false
	}
	path := p.loadCachedPath(cmd.Path.D)
	if path == nil {
		return false
	}
	dpi := g.Scale()
	z := scale * dpi
	b := path.Bounds()
	// Include the default miter limit, fringe pixels and fractional movement.
	pad := float64(z)*cmd.LineWidth*2 + 2
	x := math.Floor(float64(b.X*z) - pad)
	y := math.Floor(float64(b.Y*z) - pad)
	w := int(math.Ceil(float64((b.X+b.W)*z)+pad) - x)
	h := int(math.Ceil(float64((b.Y+b.H)*z)+pad) - y)
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 || w*h*4 > 96<<20 {
		return false
	}
	key := layerCanvasKey{w: w, h: h, stroke: curveStroke{path, col.StyleColor(alpha), float32(cmd.LineWidth), scale, dpi}}
	cv := p.cachedLayerCanvas(key)
	if cv == nil {
		if !p.repeatedCurve(key.stroke) {
			return false
		}
		local := *path
		if dpi != 1 {
			// A Canvas has scale 1. Preserve the screen's rasterization grid
			// before applying the stage transform. Arc flags are not lengths.
			d := curveCoordinate.ReplaceAllStringFunc(cmd.Path.D, func(n string) string {
				x, _ := strconv.ParseFloat(n, 64)
				return " " + strconv.FormatFloat(x*float64(dpi), 'g', -1, 64) + " "
			})
			scaled, err := ui.ParsePath(d)
			if err != nil {
				return false
			}
			local = *scaled
		}
		local.Cap(ui.ButtCap).Join(ui.MiterJoin).Dash(0)
		cv = ui.NewCanvas(w, h)
		cv.Draw(g, func(cp *ui.Painter) {
			cp.Transform(ui.Scaling(scale, scale).Then(ui.Translation(-float32(x), -float32(y))), func() {
				cp.StrokePath(&local, key.stroke.width*dpi, key.stroke.color)
			})
		})
		p.retainLayerCanvas(key, cv)
	}
	g.ImageRegion(cv.Bitmap(), ui.Rect{}, ui.Rect{X: float32(x) / dpi, Y: float32(y) / dpi, W: float32(w) / dpi, H: float32(h) / dpi})
	return true
}

var curveCoordinate = regexp.MustCompile(`[+-]?(?:[0-9]+(?:[.][0-9]*)?|[.][0-9]+)(?:[eE][+-]?[0-9]+)?`)

// Recorders rasterize StrokePolyline into a mask even for a single segment.
// A batch of diagonal hatches can exhaust the atlas with mostly empty masks.
// Record the same round-ended rectangle that mygo uses in a GPU window.
func paintMotionSegment(p *ui.Painter, a, b [2]float32, width float32, color style.Color) {
	if p.Accelerated() {
		p.StrokePolyline([][2]float32{a, b}, width, color)
		return
	}
	dx, dy := b[0]-a[0], b[1]-a[1]
	length := float32(math.Hypot(float64(dx), float64(dy)))
	if color.A == 0 || !(width > 0 && width <= math.MaxFloat32 && length <= math.MaxFloat32) {
		return
	}
	if length == 0 {
		p.StrokePolyline([][2]float32{a, b}, width, color)
		return
	}

	// Fill snaps each edge to whole device pixels before the transform.
	// Use an integral local radius and scale uniformly to the exact width.
	// Only the far endpoint rounds, by at most 1/2048 of a device pixel.
	dpi := p.Scale()
	r := float32(math.Ceil(float64(width*dpi)*512)) / dpi
	s := width / (2 * r)
	x, y := dx/length*s, dy/length*s
	p.Transform(ui.Matrix{A: x, B: y, C: -y, D: x, X: a[0], Y: a[1]}, func() {
		p.Fill(ui.Rect{X: -r, Y: -r, W: length/s + 2*r, H: 2 * r}, color, r)
	})
}

// A translucent polyline must cover its joins once. Draw the union of its
// round segments in one pass instead of rasterizing a stage-sized mask.
var roundLineShader = sync.OnceValues(func() (*shader.Shader, error) {
	return shader.Compile(`package main
var Points [9]vec2
var Color vec4
var Radius float

func Fragment(dst vec4, pos vec2) vec4 {
	dist2 := 1e20
	for i:=0; i<8;i++ {
		p := pos - Points[i]
		v := Points[i+1] - Points[i]
		t := clamp(dot(p,v) / max(dot(v,v),1e-10), 0, 1)
		q := p-t*v
		dist2 = min(dist2,dot(q,q))
	}
	a:=Color.a*clamp(0.5+(Radius-sqrt(dist2))*pixelScale(),0,1)
	return vec4(Color.rgb*a,a)
}
`)
})

func paintRoundLine(p *ui.Painter, pts [][2]float32, width float32, col style.Color) bool {
	if len(pts) < 3 || len(pts) > 9 || col.A == 255 || col.A == 0 {
		return false
	}
	x0, y0 := pts[0][0], pts[0][1]
	x1, y1 := x0, y0
	for _, pt := range pts[1:] {
		x0, y0 = min(x0, pt[0]), min(y0, pt[1])
		x1, y1 = max(x1, pt[0]), max(y1, pt[1])
	}
	dpi := p.Scale()
	// A NaN between disjoint subpaths also fails this test.
	if !(min(x1-x0, y1-y0)*dpi >= 128) {
		return false
	}
	sh, err := roundLineShader()
	if err != nil {
		return false
	}
	pad := width/2 + 1/dpi
	x0 = float32(math.Floor(float64((x0-pad)*dpi))) / dpi
	y0 = float32(math.Floor(float64((y0-pad)*dpi))) / dpi
	var data [18]float32
	for i := range 9 {
		v := pts[min(i, len(pts)-1)]
		data[2*i], data[2*i+1] = v[0]-x0, v[1]-y0
	}
	c, _ := p.EffectColor(col)
	v := sh.NewValues()
	v.Floats(sh.Uniform("Points"), data[:]...)
	v.Floats(sh.Uniform("Color"), c[:]...)
	v.Float(sh.Uniform("Radius"), width/2)
	sh.Draw(p, ui.Rect{X: x0, Y: y0, W: x1 + pad - x0, H: y1 + pad - y0}, shader.Options{Values: v})
	return true
}

func (p *Project) paintCanvasLines(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) {
	for _, seg := range cmd.Lines {
		if seg.Width <= 0 {
			continue
		}
		col, ok := ParseColorCached(seg.Color)
		if !ok {
			continue
		}
		paintMotionSegment(painter,
			[2]float32{float32(seg.X0) * scale, float32(seg.Y0) * scale},
			[2]float32{float32(seg.X1) * scale, float32(seg.Y1) * scale},
			max(float32(0.5), float32(seg.Width)*scale),
			col.StyleColor(alpha),
		)
	}
}

// Short, closed convex paths can be drawn as an intersection of half-planes.
// No mask atlas entries are needed as the path changes shape between frames.
const polygonEdgesSource = `package main

var Edges [64]vec3
var Count int

func distanceToEdge(p vec3) float {
	d := dot(Edges[0], p)
	for i := 1; i < 64; i++ {
		if i >= Count {break}
		d = max(d, dot(Edges[i], p))
	}
	return d
}
`

const polygonSource = polygonEdgesSource + `
var Color vec4
var HalfWidth float
var Layer vec3

func Fragment(dst vec4, pos vec2) vec4 {
	p := vec3(pos+Layer.xy, 1)
	d := distanceToEdge(p)
	if HalfWidth > 0 {
		d = abs(d) - HalfWidth
	}
	coverage := clamp(0.5 - d*pixelScale(), 0, 1)
	if Layer.z > 0 {
		return image0Sample(pos / rectSize() * image0Size()) * (Layer.z * coverage)
	}
	a := Color.a * coverage
	return vec4(Color.rgb * a, a)
}
`

var polygonShader = sync.OnceValues(func() (*shader.Shader, error) {
	return shader.Compile(polygonSource)
})

func paintConvexPolygon(p *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) bool {
	if cmd.Paint.Kind != "color" || cmd.Shadow != nil {
		return false
	}
	hw := float32(0)
	if cmd.Op == "stroke" {
		if len(cmd.Dash) > 0 || cmd.LineJoin != "" && cmd.LineJoin != "miter" || cmd.Miter != 0 {
			return false
		}
		hw = float32(cmd.LineWidth) * scale * 0.5
	}
	var edges polygonPlanes
	rect, ok := polygonEdges(cmd.Path.D, scale, hw, p.Scale(), &edges)
	if !ok {
		return false
	}
	c, ok := motionPaintSolidColor(cmd.Paint)
	if !ok {
		return false
	}
	sh, err := polygonShader()
	if err != nil {
		return false
	}
	color, _ := p.EffectColor(c.StyleColor(alpha))
	vals := sh.NewValues()
	edges.bind(sh, vals)
	vals.Floats(sh.Uniform("Color"), color[:]...)
	vals.Float(sh.Uniform("HalfWidth"), hw)
	sh.Draw(p, rect, shader.Options{Values: vals})
	return true
}

// Sample a single retained layer in the same pass as its mask. Grouping
// multiple children here would change the opacity where their edges overlap.
func (p *Project) paintPolygonLayer(g *ui.Painter, path string, cmd *DrawCmd, scale float32, alpha float64, curM ui.Matrix) bool {
	if cmd.Op != "cachedLayer" || cmd.Blur > 0 || isSpecialBlend(cmd.Blend) {
		return false
	}
	var edges polygonPlanes
	density := g.Scale()
	rect, ok := polygonEdges(path, scale, 0, density, &edges)
	if !ok {
		return false
	}
	sh, err := polygonShader()
	if err != nil {
		return false
	}
	if cmd.Alpha > 0 && cmd.Alpha < 1 {
		alpha *= cmd.Alpha
	}
	if alpha <= 0.002 {
		return true
	}
	bm, dst := p.cachedLayerImage(g, cmd, scale, curM)
	if bm == nil {
		return true
	}
	snap := func(x float32) float32 { return float32(math.Floor(float64(x*density+0.5))) / density }
	vals := sh.NewValues()
	edges.bind(sh, vals)
	vals.Vec3(sh.Uniform("Layer"), snap(dst.X)-rect.X, snap(dst.Y)-rect.Y, float32(clamp01(alpha)))
	sh.Draw(g, dst, shader.Options{Values: vals, Images: [4]*ui.Bitmap{bm}})
	return true
}

type polygonPlanes struct {
	data  [64 * 3]float32
	count int
}

func (e *polygonPlanes) bind(sh *shader.Shader, vals *shader.Values) {
	vals.Int(sh.Uniform("Count"), int32(e.count))
	vals.Floats(sh.Uniform("Edges"), e.data[:e.count*3]...)
}

func polygonEdges(d string, scale, hw, density float32, out *polygonPlanes) (ui.Rect, bool) {
	edges := &out.data
	if len(d) < 8 || len(d) > 4096 || d[0] != 'M' || d[len(d)-1] != 'Z' || strings.Count(d, "M") != 1 || strings.Count(d, "Z") != 1 {
		return ui.Rect{}, false
	}
	pts, _, ok := parseMLPolylinePoints(d, scale)
	if !ok || len(pts) < 4 || len(pts) > len(edges)/3+1 {
		return ui.Rect{}, false
	}
	pts = pts[:len(pts)-1]
	x0, y0 := pts[0][0], pts[0][1]
	x1, y1 := x0, y0
	var area float32
	for i, a := range pts {
		b := pts[(i+1)%len(pts)]
		area += a[0]*b[1] - b[0]*a[1]
		x0, y0 = min(x0, a[0]), min(y0, a[1])
		x1, y1 = max(x1, a[0]), max(y1, a[1])
	}
	if area == 0 || math.IsInf(float64(area), 0) || math.IsNaN(float64(area)) ||
		min(x1-x0, y1-y0)*density < 32 {
		return ui.Rect{}, false
	}
	// Match Shader.Draw's pixel-snapped origin, including fractional positions.
	padding := 4*hw + 1/density
	x0 = float32(math.Floor(float64((x0-padding)*density))) / density
	y0 = float32(math.Floor(float64((y0-padding)*density))) / density
	for i, a := range pts {
		b := pts[(i+1)%len(pts)]
		nx, ny := b[1]-a[1], a[0]-b[0]
		length := float32(math.Hypot(float64(nx), float64(ny)))
		if length == 0 {
			return ui.Rect{}, false
		}
		if area < 0 {
			length = -length
		}
		nx, ny = nx/length, ny/length
		// A turn test alone also accepts self-intersecting stars.
		for _, v := range pts {
			if (v[0]-a[0])*nx+(v[1]-a[1])*ny > 1e-4 {
				return ui.Rect{}, false
			}
		}
		edges[i*3], edges[i*3+1], edges[i*3+2] = nx, ny, (x0-a[0])*nx+(y0-a[1])*ny
	}
	if hw > 0 {
		// Below this angle a 4x miter bevels. Keep MyGo's stroke in that case.
		for i := range pts {
			j := (i + 1) % len(pts)
			if edges[i*3]*edges[j*3]+edges[i*3+1]*edges[j*3+1] < -0.875 {
				return ui.Rect{}, false
			}
		}
	}
	out.count = len(pts)
	return ui.Rect{X: x0, Y: y0, W: x1 + padding - x0, H: y1 + padding - y0}, true
}

// Rasterize consecutive miter strokes and a two-stop gradient over the
// same contour together. Coverage of each stroke still blends in order.
const outlinedSource = polygonEdgesSource + `
var From vec4
var To vec4
var Ramp vec3
var Outer vec4
var Inner vec4
var Widths vec2

func over(color vec4, d float, background vec4) vec4 {
	a := color.a*clamp(0.5-d*pixelScale(),0,1)
	return vec4(color.rgb*a,a)+background*(1-a)
}

func Fragment(dst vec4, pos vec2) vec4 {
	p:=vec3(pos,1)
	d:=distanceToEdge(p)
	fill:=mix(From,To,clamp(dot(Ramp,p),0,1))
	result:=over(fill,d,vec4(0))
	result=over(Outer,abs(d)-Widths.x,result)
	return over(Inner,abs(d)-Widths.y,result)
}
`

var outlinedShader = sync.OnceValues(func() (*shader.Shader, error) { return shader.Compile(outlinedSource) })

func paintOutlinedPolygon(g *ui.Painter, cmds []DrawCmd, scale float32, alpha, fillAlpha float64) int {
	first := &cmds[0]
	pt := first.Paint
	if first.Blur != 0 || first.Blend != "" || pt == nil || pt.Kind != "linear" || len(pt.Stops) != 2 || pt.Stops[0].Offset != 0 || pt.Stops[1].Offset != 1 || first.Shadow != nil {
		return 0
	}
	s := buildGradStops(pt.Stops, fillAlpha)
	if s[0].Color.A != s[1].Color.A {
		return 0
	}
	var inks [2][4]float32
	var widths [2]float32
	n := 0
	for ; n < 2 && n+1 < len(cmds); n++ {
		x := &cmds[n+1]
		if x.Op != "stroke" || x.Path == nil || x.Path.D != first.Path.D || x.Paint == nil || x.Paint.Kind != "color" || x.Shadow != nil || x.Blend != "" || x.Blur != 0 ||
			len(x.Dash) > 0 || x.LineWidth <= 0 || x.LineJoin != "" && x.LineJoin != "miter" || x.Miter != 0 {
			break
		}
		a := alpha
		if x.Alpha > 0 && x.Alpha < 1 {
			a *= x.Alpha
		}
		c, ok := motionPaintSolidColor(x.Paint)
		if !ok || a <= 0.002 {
			break
		}
		inks[n], _ = g.EffectColor(c.StyleColor(a))
		widths[n] = float32(x.LineWidth) * scale / 2
	}
	if n == 0 {
		return 0
	}
	var edges polygonPlanes
	r, ok := polygonEdges(first.Path.D, scale, max(widths[0], widths[1]), g.Scale(), &edges)
	if !ok {
		return 0
	}
	b, ok := pathSpecBounds(first.Path)
	if !ok {
		return 0
	}
	dx, dy := pt.X1-pt.X0, pt.Y1-pt.Y0
	span := (b[2]-b[0])*math.Abs(dx) + (b[3]-b[1])*math.Abs(dy)
	if span == 0 {
		return 0
	}
	u, v := float32(dx/span)/scale, float32(dy/span)/scale
	start := float32(0.5) + (r.X-float32(b[0]+b[2])*scale/2)*u + (r.Y-float32(b[1]+b[3])*scale/2)*v
	sh, err := outlinedShader()
	if err != nil {
		return 0
	}
	vals := sh.NewValues()
	from, _ := g.EffectColor(s[0].Color)
	to, _ := g.EffectColor(s[1].Color)
	edges.bind(sh, vals)
	vals.Floats(sh.Uniform("From"), from[:]...)
	vals.Floats(sh.Uniform("To"), to[:]...)
	vals.Floats(sh.Uniform("Outer"), inks[0][:]...)
	vals.Floats(sh.Uniform("Inner"), inks[1][:]...)
	vals.Floats(sh.Uniform("Widths"), widths[:]...)
	vals.Vec3(sh.Uniform("Ramp"), u, v, start)
	sh.Draw(g, r, shader.Options{Values: vals})
	return n
}
