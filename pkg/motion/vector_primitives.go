package motion

import (
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func buildRoundedRectPath(r ui.Rect, radii [4]float32) *ui.Path {
	maxR := min(r.W, r.H) * 0.5
	tl := min(maxR, max(float32(0), radii[0]))
	tr := min(maxR, max(float32(0), radii[1]))
	br := min(maxR, max(float32(0), radii[2]))
	bl := min(maxR, max(float32(0), radii[3]))
	x0, y0, x1, y1 := r.X, r.Y, r.X+r.W, r.Y+r.H

	p := &ui.Path{}
	p.MoveTo(x0+tl, y0)
	p.LineTo(x1-tr, y0)
	if tr > 0 {
		p.QuadTo(x1, y0, x1, y0+tr)
	}
	p.LineTo(x1, y1-br)
	if br > 0 {
		p.QuadTo(x1, y1, x1-br, y1)
	}
	p.LineTo(x0+bl, y1)
	if bl > 0 {
		p.QuadTo(x0, y1, x0, y1-bl)
	}
	p.LineTo(x0, y0+tl)
	if tl > 0 {
		p.QuadTo(x0, y0, x0+tl, y0)
	}
	p.Close()
	return p
}

// buildPaperPath builds a rounded rectangle with a 40px dog-ear corner cut out on the top-left (or top-right if flip).
func buildPaperPath(r ui.Rect, scale float32, flip bool, radius float32) (outline *ui.Path, fold *ui.Path) {
	ear := min(40*scale, min(r.W, r.H)*0.45)
	cr := min(radius, min(r.W, r.H)*0.25)
	x0, y0, x1, y1 := r.X, r.Y, r.X+r.W, r.Y+r.H

	outline = &ui.Path{}
	fold = &ui.Path{}
	if !flip {
		outline.MoveTo(x0+ear, y0)
		outline.LineTo(x1-cr, y0)
		if cr > 0 {
			outline.QuadTo(x1, y0, x1, y0+cr)
		}
		outline.LineTo(x1, y1-cr)
		if cr > 0 {
			outline.QuadTo(x1, y1, x1-cr, y1)
		}
		outline.LineTo(x0+cr, y1)
		if cr > 0 {
			outline.QuadTo(x0, y1, x0, y1-cr)
		}
		outline.LineTo(x0, y0+ear)
		outline.Close()

		fold.MoveTo(x0, y0+ear)
		fold.LineTo(x0+ear-cr, y0+ear)
		if cr > 0 {
			fold.QuadTo(x0+ear, y0+ear, x0+ear, y0+ear-cr)
		}
		fold.LineTo(x0+ear, y0)
	} else {
		outline.MoveTo(x0+cr, y0)
		outline.LineTo(x1-ear, y0)
		outline.LineTo(x1, y0+ear)
		outline.LineTo(x1, y1-cr)
		if cr > 0 {
			outline.QuadTo(x1, y1, x1-cr, y1)
		}
		outline.LineTo(x0+cr, y1)
		if cr > 0 {
			outline.QuadTo(x0, y1, x0, y1-cr)
		}
		outline.LineTo(x0, y0+cr)
		if cr > 0 {
			outline.QuadTo(x0, y0, x0+cr, y0)
		}
		outline.Close()

		fold.MoveTo(x1, y0+ear)
		fold.LineTo(x1-ear+cr, y0+ear)
		if cr > 0 {
			fold.QuadTo(x1-ear, y0+ear, x1-ear, y0+ear-cr)
		}
		fold.LineTo(x1-ear, y0)
	}
	return outline, fold
}

// buildRoundedPolygonPath builds a regular N-gon centered in r with optional corner fillet radius.
func buildRoundedPolygonPath(r ui.Rect, sides int, cornerRadius float32) *ui.Path {
	if sides < 3 {
		sides = 3
	}
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	rad := min(r.W, r.H) * 0.5
	verts := make([][2]float32, sides)
	for i := range sides {
		ang := -math.Pi/2 + 2*math.Pi*float64(i)/float64(sides)
		verts[i] = [2]float32{cx + rad*float32(math.Cos(ang)), cy + rad*float32(math.Sin(ang))}
	}
	return buildFilletPolylinePath(verts, cornerRadius, true)
}

func buildFilletPolylinePath(pts [][2]float32, cornerRadius float32, closed bool) *ui.Path {
	p := &ui.Path{}
	n := len(pts)
	if n < 2 {
		return p
	}
	if cornerRadius <= 0.5 || n < 3 {
		p.MoveTo(pts[0][0], pts[0][1])
		for i := 1; i < n; i++ {
			p.LineTo(pts[i][0], pts[i][1])
		}
		if closed {
			p.Close()
		}
		return p
	}

	startIdx := 0
	endIdx := n
	if !closed {
		p.MoveTo(pts[0][0], pts[0][1])
		startIdx = 1
		endIdx = n - 1
	}
	for i := startIdx; i < endIdx; i++ {
		prev := pts[(i-1+n)%n]
		cur := pts[i]
		next := pts[(i+1)%n]
		d1 := float32(math.Hypot(float64(cur[0]-prev[0]), float64(cur[1]-prev[1])))
		d2 := float32(math.Hypot(float64(next[0]-cur[0]), float64(next[1]-cur[1])))
		if d1 < 1e-3 || d2 < 1e-3 {
			continue
		}
		cut := min(cornerRadius, min(d1, d2)*0.45)
		ax := cur[0] - (cur[0]-prev[0])*(cut/d1)
		ay := cur[1] - (cur[1]-prev[1])*(cut/d1)
		bx := cur[0] + (next[0]-cur[0])*(cut/d2)
		by := cur[1] + (next[1]-cur[1])*(cut/d2)
		if closed && i == 0 {
			p.MoveTo(ax, ay)
		} else {
			p.LineTo(ax, ay)
		}
		p.QuadTo(cur[0], cur[1], bx, by)
	}
	if closed {
		p.Close()
	} else {
		p.LineTo(pts[n-1][0], pts[n-1][1])
	}
	return p
}

func shortenPolyline(pts [][2]float32, startOff, endOff float32) [][2]float32 {
	if len(pts) < 2 || (startOff <= 0 && endOff <= 0) {
		return pts
	}
	out := make([][2]float32, len(pts))
	copy(out, pts)
	if startOff > 0 {
		dx := out[1][0] - out[0][0]
		dy := out[1][1] - out[0][1]
		d := float32(math.Hypot(float64(dx), float64(dy)))
		if d > startOff+1 {
			out[0][0] += dx * (startOff / d)
			out[0][1] += dy * (startOff / d)
		}
	}
	if endOff > 0 {
		n := len(out)
		dx := out[n-1][0] - out[n-2][0]
		dy := out[n-1][1] - out[n-2][1]
		d := float32(math.Hypot(float64(dx), float64(dy)))
		if d > endOff+1 {
			out[n-1][0] -= dx * (endOff / d)
			out[n-1][1] -= dy * (endOff / d)
		}
	}
	return out
}

func buildPolylineClipPath(n *ReactiveNode, scale float32) *ui.Path {
	pts := make([][2]float32, len(n.Points))
	for i, pt := range n.Points {
		pts[i] = [2]float32{float32(pt[0]) * scale, float32(pt[1]) * scale}
	}
	return buildFilletPolylinePath(pts, float32(n.Radii[0])*scale, true)
}

func paintReactivePolyline(painter *ui.Painter, n *ReactiveNode, scale float32, alpha float64) {
	if len(n.Points) < 2 {
		return
	}
	pts := make([][2]float32, len(n.Points))
	for i, pt := range n.Points {
		pts[i] = [2]float32{float32(pt[0]) * scale, float32(pt[1]) * scale}
	}
	if !n.Closed && (n.StartOffset > 0 || n.EndOffset > 0) {
		pts = shortenPolyline(pts, float32(n.StartOffset)*scale, float32(n.EndOffset)*scale)
	}
	path := buildFilletPolylinePath(pts, float32(n.Radii[0])*scale, n.Closed)
	applyCapJoin(path, n.LineCap, n.LineJoin)

	if n.Start > 0.001 || n.End < 0.999 {
		if n.End <= n.Start+0.001 {
			return
		}
		path.Trim(float32(clamp01(n.Start)), float32(clamp01(n.End)))
	}
	if len(n.LineDash) >= 2 {
		dashes := make([]float32, len(n.LineDash))
		for i, d := range n.LineDash {
			dashes[i] = float32(d) * scale
		}
		path.Dash(float32(n.DashOffset)*scale, dashes...)
	}

	fillCol, hasFill := ParseColor(n.Fill)
	strokeCol, hasStroke := ParseColor(n.Stroke)
	sw := float32(n.LineWidth) * scale

	drawStroke := func() {
		if !hasStroke || sw <= 0 {
			return
		}
		sc := strokeCol.StyleColor(alpha)
		painter.StrokePath(path, sw, sc)
		if !n.Closed && n.EndArrow && n.End > 0.05 && n.End > n.Start+0.01 {
			p0, p1 := trimmedPolyEndTangent(pts, n.End)
			drawArrowHead(painter, p0, p1, sw*2.8, sw, sc)
		}
		if !n.Closed && n.StartArrow && n.End > 0.05 && n.Start < 0.95 {
			drawArrowHead(painter, pts[1], pts[0], sw*2.8, sw, sc)
		}
	}
	drawFill := func() {
		if hasFill {
			painter.FillPath(path, fillCol.StyleColor(alpha))
		}
	}
	if n.StrokeFirst {
		drawStroke()
		drawFill()
	} else {
		drawFill()
		drawStroke()
	}
}

func trimmedPolyEndTangent(pts [][2]float32, endU float64) (from, to [2]float32) {
	n := len(pts)
	if endU >= 0.999 || n < 2 {
		return pts[n-2], pts[n-1]
	}
	total := float32(0)
	lens := make([]float32, n-1)
	for i := range n - 1 {
		lens[i] = float32(math.Hypot(float64(pts[i+1][0]-pts[i][0]), float64(pts[i+1][1]-pts[i][1])))
		total += lens[i]
	}
	target := total * float32(clamp01(endU))
	acc := float32(0)
	for i, l := range lens {
		if acc+l >= target || i == len(lens)-1 {
			u := float32(1)
			if l > 1e-4 {
				u = float32(clamp01(float64((target - acc) / l)))
			}
			return pts[i], [2]float32{
				pts[i][0] + (pts[i+1][0]-pts[i][0])*u,
				pts[i][1] + (pts[i+1][1]-pts[i][1])*u,
			}
		}
		acc += l
	}
	return pts[n-2], pts[n-1]
}

func paintReactiveBezier(painter *ui.Painter, n *ReactiveNode, scale float32, alpha float64) {
	if len(n.Bezier) < 8 || n.End <= n.Start+0.001 {
		return
	}
	strokeCol, hasStroke := ParseColor(n.Stroke)
	sw := float32(n.LineWidth) * scale
	if !hasStroke || sw <= 0 {
		return
	}
	p := &ui.Path{}
	p.MoveTo(float32(n.Bezier[0])*scale, float32(n.Bezier[1])*scale)
	p.CubeTo(
		float32(n.Bezier[2])*scale, float32(n.Bezier[3])*scale,
		float32(n.Bezier[4])*scale, float32(n.Bezier[5])*scale,
		float32(n.Bezier[6])*scale, float32(n.Bezier[7])*scale,
	)
	if n.Start > 0.001 || n.End < 0.999 {
		p.Trim(float32(clamp01(n.Start)), float32(clamp01(n.End)))
	}
	painter.StrokePath(p, sw, strokeCol.StyleColor(alpha))
}

func paintReactiveGrid(painter *ui.Painter, r ui.Rect, n *ReactiveNode, scale float32, alpha float64) {
	strokeCol, hasStroke := ParseColor(n.Stroke)
	sw := float32(n.LineWidth) * scale
	sp := float32(nonZero(n.Spacing, 80)) * scale
	if !hasStroke || sw <= 0 || sp < 2 {
		return
	}
	col := strokeCol.StyleColor(alpha)
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	if len(n.LineDash) < 2 {
		for x := cx; x <= r.X+r.W+sp; x += sp {
			painter.Line(x, r.Y, x, r.Y+r.H, sw, col)
		}
		for x := cx - sp; x >= r.X-sp; x -= sp {
			painter.Line(x, r.Y, x, r.Y+r.H, sw, col)
		}
		for y := cy; y <= r.Y+r.H+sp; y += sp {
			painter.Line(r.X, y, r.X+r.W, y, sw, col)
		}
		for y := cy - sp; y >= r.Y-sp; y -= sp {
			painter.Line(r.X, y, r.X+r.W, y, sw, col)
		}
		return
	}
	p := &ui.Path{}
	for x := cx; x <= r.X+r.W+sp; x += sp {
		p.MoveTo(x, r.Y)
		p.LineTo(x, r.Y+r.H)
	}
	for x := cx - sp; x >= r.X-sp; x -= sp {
		p.MoveTo(x, r.Y)
		p.LineTo(x, r.Y+r.H)
	}
	for y := cy; y <= r.Y+r.H+sp; y += sp {
		p.MoveTo(r.X, y)
		p.LineTo(r.X+r.W, y)
	}
	for y := cy - sp; y >= r.Y-sp; y -= sp {
		p.MoveTo(r.X, y)
		p.LineTo(r.X+r.W, y)
	}
	dashes := make([]float32, len(n.LineDash))
	for i, d := range n.LineDash {
		dashes[i] = float32(d) * scale
	}
	p.Dash(float32(n.DashOffset)*scale, dashes...)
	painter.StrokePath(p, sw, col)
}

func paintVectorDrawOps(painter *ui.Painter, originX, originY, scale float32, ops *ReactiveDrawOps, alpha float64) {
	if ops == nil {
		return
	}
	for _, gr := range ops.GradRects {
		if gr.W <= 0 || gr.H <= 0 || len(gr.Stops) < 2 {
			continue
		}
		stops := make([]ui.GradientStop, 0, len(gr.Stops))
		for _, st := range gr.Stops {
			c, _ := ParseColorCached(st.Color)
			stops = append(stops, ui.GradientStop{At: float32(clamp01(st.Offset)), Color: c.StyleColor(alpha)})
		}
		rect := ui.Rect{
			X: originX + float32(gr.X)*scale,
			Y: originY + float32(gr.Y)*scale,
			W: float32(gr.W) * scale,
			H: float32(gr.H) * scale,
		}
		painter.FillGradient(rect, ui.LinearGradient{Angle: 180, Stops: stops}, 0)
	}
	for _, poly := range ops.Polys {
		if len(poly.Points) < 3 {
			continue
		}
		col, ok := ParseColor(poly.Fill)
		if !ok {
			continue
		}
		p := &ui.Path{}
		for i, pt := range poly.Points {
			px := originX + float32(pt[0])*scale
			py := originY + float32(pt[1])*scale
			if i == 0 {
				p.MoveTo(px, py)
			} else {
				p.LineTo(px, py)
			}
		}
		p.Close()
		painter.FillPath(p, col.StyleColor(alpha))
	}
	for _, gp := range ops.GradPolys {
		if len(gp.Points) < 3 || len(gp.Stops) < 2 {
			continue
		}
		p := &ui.Path{}
		for i, pt := range gp.Points {
			px := originX + float32(pt[0])*scale
			py := originY + float32(pt[1])*scale
			if i == 0 {
				p.MoveTo(px, py)
			} else {
				p.LineTo(px, py)
			}
		}
		p.Close()
		stops := make([]ui.GradientStop, 0, len(gp.Stops))
		for _, st := range gp.Stops {
			c, _ := ParseColor(st.Color)
			stops = append(stops, ui.GradientStop{At: float32(clamp01(st.Offset)), Color: c.StyleColor(alpha)})
		}
		dx := gp.X1 - gp.X0
		dy := gp.Y1 - gp.Y0
		angle := float32(math.Atan2(dx, -dy) * 180 / math.Pi)
		painter.FillPathGradient(p, ui.LinearGradient{Angle: angle, Stops: stops})
	}
	for _, ln := range ops.Lines {
		col, ok := ParseColor(ln.Color)
		if !ok || ln.Width <= 0 {
			continue
		}
		x0 := originX + float32(ln.X0)*scale
		y0 := originY + float32(ln.Y0)*scale
		x1 := originX + float32(ln.X1)*scale
		y1 := originY + float32(ln.Y1)*scale
		lw := float32(ln.Width) * scale
		if len(ln.Dash) < 2 {
			if ln.FadeFrom != "" {
				// Split perspective floor grid line into 2 GPU-direct StrokePolyline segments
				// (0 mask atlas) approximating the top-to-bottom fade without full-stage StrokePathGradient masks.
				fromCol, _ := ParseColorCached(ln.FadeFrom)
				mx, my := (x0+x1)*0.5, (y0+y1)*0.5
				topAlpha := clamp01((float64(y0) - float64(originY+float32(ln.FadeY0)*scale)) / max(1, float64(ln.FadeY1-ln.FadeY0)*float64(scale)))
				midAlpha := clamp01((float64(my) - float64(originY+float32(ln.FadeY0)*scale)) / max(1, float64(ln.FadeY1-ln.FadeY0)*float64(scale)))
				botAlpha := clamp01((float64(y1) - float64(originY+float32(ln.FadeY0)*scale)) / max(1, float64(ln.FadeY1-ln.FadeY0)*float64(scale)))
				c0 := lerpColor(fromCol, col, (topAlpha+midAlpha)*0.5)
				c1 := lerpColor(fromCol, col, (midAlpha+botAlpha)*0.5)
				if c0.A*alpha > 0.004 {
					painter.StrokePolyline([][2]float32{{x0, y0}, {mx, my}}, lw, c0.StyleColor(alpha))
				}
				if c1.A*alpha > 0.004 {
					painter.StrokePolyline([][2]float32{{mx, my}, {x1, y1}}, lw, c1.StyleColor(alpha))
				}
			} else {
				painter.StrokePolyline([][2]float32{{x0, y0}, {x1, y1}}, lw, col.StyleColor(alpha))
			}
			continue
		}
		p := &ui.Path{}
		p.MoveTo(x0, y0)
		p.LineTo(x1, y1)
		p.Cap(ui.RoundCap)
		if len(ln.Dash) >= 2 {
			dashes := make([]float32, len(ln.Dash))
			for i, d := range ln.Dash {
				dashes[i] = float32(d) * scale
			}
			p.Dash(float32(ln.DashOffset)*scale, dashes...)
		}
		if ln.FadeFrom != "" {
			fromCol, _ := ParseColor(ln.FadeFrom)
			painter.StrokePathGradient(p, lw, ui.LinearGradient{
				From:  fromCol.StyleColor(alpha),
				To:    col.StyleColor(alpha),
				Angle: 180,
			})
		} else {
			painter.StrokePath(p, lw, col.StyleColor(alpha))
		}
	}
	for _, ci := range ops.Circles {
		col, ok := ParseColor(ci.Color)
		if !ok || ci.R <= 0 {
			continue
		}
		rad := float32(ci.R) * scale
		cx := originX + float32(ci.X)*scale
		cy := originY + float32(ci.Y)*scale
		painter.Fill(ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, col.StyleColor(alpha), rad)
	}
}

func applyCapJoin(p *ui.Path, capStr, joinStr string) {
	switch strings.ToLower(capStr) {
	case "round":
		p.Cap(ui.RoundCap)
	case "square":
		p.Cap(ui.SquareCap)
	default:
		p.Cap(ui.ButtCap)
	}
	switch strings.ToLower(joinStr) {
	case "round":
		p.Join(ui.RoundJoin)
	case "bevel":
		p.Join(ui.BevelJoin)
	default:
		p.Join(ui.MiterJoin)
	}
}

func desaturateColor(c RGBAf, sat float64) RGBAf {
	if sat >= 0.999 {
		return c
	}
	s := clamp01(sat)
	lum := 0.2126*c.R + 0.7152*c.G + 0.0722*c.B
	return RGBAf{
		R: lum + (c.R-lum)*s,
		G: lum + (c.G-lum)*s,
		B: lum + (c.B-lum)*s,
		A: c.A,
	}
}

func styleColorSat(c RGBAf, alpha, sat float64) style.Color {
	return desaturateColor(c, sat).StyleColor(alpha)
}

// paintDashedRoundedRectGPU renders a dashed rounded rectangle perimeter using GPU-direct
// StrokePolyline segments (zero path mask atlas usage even at 4K 3840x2160).
func paintDashedRoundedRectGPU(painter *ui.Painter, r ui.Rect, radii [4]float32, sw float32, dashes []float64, dashOffset float64, scale float32, col style.Color) {
	if r.W <= 0 || r.H <= 0 || sw <= 0 || len(dashes) < 2 {
		return
	}
	half := min(r.W, r.H) * 0.5
	tl := min(max(float32(0), radii[0]), half)
	tr := min(max(float32(0), radii[1]), half)
	br := min(max(float32(0), radii[2]), half)
	bl := min(max(float32(0), radii[3]), half)

	pts := make([][2]float32, 0, 36)
	addArc := func(cx, cy, rad, a0, a1 float32) {
		if rad < 0.5 {
			pts = append(pts, [2]float32{cx, cy})
			return
		}
		const segs = 5
		for i := range segs + 1 {
			a := a0 + (a1-a0)*float32(i)/float32(segs)
			pts = append(pts, [2]float32{cx + float32(math.Cos(float64(a)))*rad, cy + float32(math.Sin(float64(a)))*rad})
		}
	}
	addArc(r.X+r.W-tr, r.Y+tr, tr, -math.Pi/2, 0)
	addArc(r.X+r.W-br, r.Y+r.H-br, br, 0, math.Pi/2)
	addArc(r.X+bl, r.Y+r.H-bl, bl, math.Pi/2, math.Pi)
	addArc(r.X+tl, r.Y+tl, tl, math.Pi, math.Pi*1.5)
	if len(pts) < 2 {
		return
	}
	pts = append(pts, pts[0])

	pattern := make([]float32, 0, len(dashes)*2)
	var patLen float32
	for _, d := range dashes {
		v := max(float32(0.5), float32(d)*scale)
		pattern = append(pattern, v)
		patLen += v
	}
	if len(pattern)%2 == 1 {
		for _, d := range dashes {
			v := max(float32(0.5), float32(d)*scale)
			pattern = append(pattern, v)
			patLen += v
		}
	}
	if patLen <= 0 {
		return
	}

	off := float32(math.Mod(dashOffset*float64(scale), float64(patLen)))
	if off < 0 {
		off += patLen
	}
	patIdx := 0
	rem := pattern[0]
	for off > 0 {
		if off < rem {
			rem -= off
			break
		}
		off -= rem
		patIdx = (patIdx + 1) % len(pattern)
		rem = pattern[patIdx]
	}

	var curSeg [][2]float32
	flush := func() {
		if len(curSeg) >= 2 {
			painter.StrokePolyline(curSeg, sw, col)
		}
		curSeg = curSeg[:0]
	}
	for i := 0; i < len(pts)-1; i++ {
		ax, ay := pts[i][0], pts[i][1]
		bx, by := pts[i+1][0], pts[i+1][1]
		dx, dy := bx-ax, by-ay
		segLen := float32(math.Hypot(float64(dx), float64(dy)))
		if segLen < 1e-3 {
			continue
		}
		pos := float32(0)
		for pos < segLen {
			step := min(rem, segLen-pos)
			t0 := pos / segLen
			t1 := (pos + step) / segLen
			p0 := [2]float32{ax + dx*t0, ay + dy*t0}
			p1 := [2]float32{ax + dx*t1, ay + dy*t1}
			if patIdx%2 == 0 {
				if len(curSeg) == 0 {
					curSeg = append(curSeg, p0)
				}
				curSeg = append(curSeg, p1)
			}
			pos += step
			rem -= step
			if rem <= 1e-3 {
				if patIdx%2 == 0 {
					flush()
				}
				patIdx = (patIdx + 1) % len(pattern)
				rem = pattern[patIdx]
			}
		}
	}
	flush()
}
