//go:build darwin && !ios

package motion

import (
	"image"
	"image/draw"
	"math"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"vibevalley.dev/vibevalley/pkg/nativeabi"
)

type cgPoint struct {
	x, y float64
}

type cgRasterAPI struct {
	once sync.Once
	ok   bool
	lib  *nativeabi.Library

	saveGState     func(ctx uintptr)
	restoreGState  func(ctx uintptr)
	translateCTM   func(ctx uintptr, tx, ty float64)
	scaleCTM       func(ctx uintptr, sx, sy float64)
	rotateCTM      func(ctx uintptr, angle float64)
	concatCTM      func(ctx uintptr, t cgAffineTransform)
	setTextMatrix  func(ctx uintptr, t cgAffineTransform)
	setAlpha       func(ctx uintptr, alpha float64)
	setLineCap     func(ctx uintptr, cap int32)
	setLineDash    func(ctx uintptr, phase float64, lengths *float64, count uintptr)
	beginPath      func(ctx uintptr)
	moveTo         func(ctx uintptr, x, y float64)
	lineTo         func(ctx uintptr, x, y float64)
	quadTo         func(ctx uintptr, cpx, cpy, x, y float64)
	curveTo        func(ctx uintptr, cp1x, cp1y, cp2x, cp2y, x, y float64)
	closePath      func(ctx uintptr)
	fillPath       func(ctx uintptr)
	eoFillPath     func(ctx uintptr)
	strokePath     func(ctx uintptr)
	clip           func(ctx uintptr)
	gradCreate     func(space uintptr, comps *float64, locs *float64, count uintptr) uintptr
	gradRelease    func(grad uintptr)
	drawLinearGrad func(ctx, grad uintptr, start, end cgPoint, opts uint32)
	drawRadialGrad func(ctx, grad uintptr, startCenter cgPoint, startRadius float64, endCenter cgPoint, endRadius float64, opts uint32)
}

var cgAPI cgRasterAPI

func (a *cgRasterAPI) init() bool {
	a.once.Do(func() {
		if !ctHost.init() {
			return
		}
		cg, err := nativeabi.Open("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
		if err != nil {
			return
		}
		cg.Bind(&a.saveGState, "CGContextSaveGState")
		cg.Bind(&a.restoreGState, "CGContextRestoreGState")
		cg.Bind(&a.translateCTM, "CGContextTranslateCTM")
		cg.Bind(&a.scaleCTM, "CGContextScaleCTM")
		cg.Bind(&a.rotateCTM, "CGContextRotateCTM")
		cg.Bind(&a.concatCTM, "CGContextConcatCTM")
		cg.Bind(&a.setTextMatrix, "CGContextSetTextMatrix")
		cg.Bind(&a.setAlpha, "CGContextSetAlpha")
		cg.Bind(&a.setLineCap, "CGContextSetLineCap")
		cg.Bind(&a.setLineDash, "CGContextSetLineDash")
		cg.Bind(&a.beginPath, "CGContextBeginPath")
		cg.Bind(&a.moveTo, "CGContextMoveToPoint")
		cg.Bind(&a.lineTo, "CGContextAddLineToPoint")
		cg.Bind(&a.quadTo, "CGContextAddQuadCurveToPoint")
		cg.Bind(&a.curveTo, "CGContextAddCurveToPoint")
		cg.Bind(&a.closePath, "CGContextClosePath")
		cg.Bind(&a.fillPath, "CGContextFillPath")
		cg.Bind(&a.eoFillPath, "CGContextEOFillPath")
		cg.Bind(&a.strokePath, "CGContextStrokePath")
		cg.Bind(&a.clip, "CGContextClip")
		cg.Bind(&a.gradCreate, "CGGradientCreateWithColorComponents")
		cg.Bind(&a.gradRelease, "CGGradientRelease")
		cg.Bind(&a.drawLinearGrad, "CGContextDrawLinearGradient")
		cg.Bind(&a.drawRadialGrad, "CGContextDrawRadialGradient")
		a.lib = cg
		a.ok = cg.OK()
	})
	return a.ok
}

func cgRasterizeLayer(absDir string, w, h int, cmds []DrawCmd) (*image.RGBA, bool) {
	if w <= 0 || h <= 0 || !cgAPI.init() {
		return nil, false
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	ctx := ctHost.cgBitmapCtxCreate(unsafe.Pointer(&img.Pix[0]), uintptr(w), uintptr(h), 8, uintptr(img.Stride), ctHost.cgColorSpace, cgAlphaPremultLast)
	if ctx == 0 {
		return nil, false
	}
	defer ctHost.cgCtxRelease(ctx)

	ctHost.cgCtxSetShouldAA(ctx, true)
	ctHost.cgCtxSetShouldSmooth(ctx, false)
	// Flip CoreGraphics bottom-left origin to Canvas2D top-left origin [0..w, 0..h].
	cgAPI.translateCTM(ctx, 0, float64(h))
	cgAPI.scaleCTM(ctx, 1, -1)
	cgAPI.setTextMatrix(ctx, cgAffineTransform{a: 1, d: -1})

	cgExecCmds(ctx, absDir, img, cmds, 1.0)
	return img, true
}

func cgExecCmds(ctx uintptr, absDir string, dstImg *image.RGBA, cmds []DrawCmd, parentAlpha float64) {
	for i := range cmds {
		c := &cmds[i]
		a := parentAlpha
		if c.Alpha > 0 && c.Alpha < 1 {
			a *= c.Alpha
		}
		if a <= 0.002 {
			continue
		}
		switch c.Op {
		case "clear":
			clear(dstImg.Pix)
		case "group":
			cgExecGroup(ctx, absDir, dstImg, c, parentAlpha)
		case "fill":
			cgExecFill(ctx, c, a)
		case "stroke":
			cgExecStroke(ctx, c, a)
		case "text":
			cgExecText(ctx, c, a)
		case "lines":
			cgExecLines(ctx, c, a)
		case "discs":
			cgExecDiscs(ctx, c, a)
		case "ribbon":
			cgExecRibbon(ctx, c, a)
		case "image":
			cgExecImage(absDir, dstImg, c, a)
		}
	}
}

func cgExecGroup(ctx uintptr, absDir string, dstImg *image.RGBA, c *DrawCmd, parentAlpha float64) {
	g := c.Group
	if g == nil {
		cgExecCmds(ctx, absDir, dstImg, c.Children, parentAlpha)
		return
	}
	na := parentAlpha
	if g.HasAlpha {
		na *= clamp01(g.Alpha)
	}
	if na <= 0.002 {
		return
	}
	if g.HasScale && (math.Abs(g.ScaleX) < 1e-5 || math.Abs(g.ScaleY) < 1e-5) {
		return
	}
	cgAPI.saveGState(ctx)
	defer cgAPI.restoreGState(ctx)

	if g.X != 0 || g.Y != 0 {
		cgAPI.translateCTM(ctx, g.X, g.Y)
	}
	if g.HasOrigin && (g.OriginX != 0 || g.OriginY != 0) {
		cgAPI.translateCTM(ctx, g.OriginX, g.OriginY)
	}
	if g.Rotate != 0 {
		cgAPI.rotateCTM(ctx, g.Rotate)
	}
	if g.HasScale && (g.ScaleX != 1 || g.ScaleY != 1) {
		cgAPI.scaleCTM(ctx, g.ScaleX, g.ScaleY)
	}
	if g.Matrix != nil {
		mt := *g.Matrix
		cgAPI.concatCTM(ctx, cgAffineTransform{a: mt[0], b: mt[1], c: mt[2], d: mt[3], tx: mt[4], ty: mt[5]})
	}
	if g.HasOrigin && (g.OriginX != 0 || g.OriginY != 0) {
		cgAPI.translateCTM(ctx, -g.OriginX, -g.OriginY)
	}
	if g.Clip != nil {
		cgAPI.beginPath(ctx)
		if cgBuildPath(ctx, g.Clip) {
			cgAPI.clip(ctx)
		}
	}
	cgExecCmds(ctx, absDir, dstImg, c.Children, na)
}

func cgBuildGradient(pt *PaintSpec, alpha float64) uintptr {
	n := len(pt.Stops)
	if n < 2 {
		return 0
	}
	comps := make([]float64, n*4)
	locs := make([]float64, n)
	for i, st := range pt.Stops {
		col, _ := ParseColorCached(st.Color)
		comps[i*4] = col.R
		comps[i*4+1] = col.G
		comps[i*4+2] = col.B
		comps[i*4+3] = clamp01(col.A * alpha)
		locs[i] = clamp01(st.Offset)
	}
	return cgAPI.gradCreate(ctHost.cgColorSpace, &comps[0], &locs[0], uintptr(n))
}

func cgExecFill(ctx uintptr, c *DrawCmd, alpha float64) {
	if c.Path == nil || c.Paint == nil {
		return
	}
	if (c.Paint.Kind == "linear" || c.Paint.Kind == "radial") && len(c.Paint.Stops) >= 2 {
		grad := cgBuildGradient(c.Paint, alpha)
		if grad != 0 {
			defer cgAPI.gradRelease(grad)
			cgAPI.saveGState(ctx)
			cgAPI.beginPath(ctx)
			if cgBuildPath(ctx, c.Path) {
				cgAPI.clip(ctx)
				const extendBoth uint32 = 3
				if c.Paint.Kind == "linear" {
					cgAPI.drawLinearGrad(ctx, grad, cgPoint{c.Paint.X0, c.Paint.Y0}, cgPoint{c.Paint.X1, c.Paint.Y1}, extendBoth)
				} else {
					cgAPI.drawRadialGrad(ctx, grad, cgPoint{c.Paint.X0, c.Paint.Y0}, max(0, c.Paint.R0), cgPoint{c.Paint.X1, c.Paint.Y1}, max(1e-4, c.Paint.R1), extendBoth)
				}
			}
			cgAPI.restoreGState(ctx)
			return
		}
	}
	col, ok := motionPaintSolidColor(c.Paint)
	if !ok {
		return
	}
	cgAPI.beginPath(ctx)
	if !cgBuildPath(ctx, c.Path) {
		return
	}
	ctHost.cgCtxSetRGBFillColor(ctx, col.R, col.G, col.B, clamp01(col.A*alpha))
	if c.Rule == "evenodd" {
		cgAPI.eoFillPath(ctx)
	} else {
		cgAPI.fillPath(ctx)
	}
}

func cgExecStroke(ctx uintptr, c *DrawCmd, alpha float64) {
	if c.Path == nil || c.Paint == nil || c.LineWidth <= 0 {
		return
	}
	col, ok := motionPaintSolidColor(c.Paint)
	if !ok {
		return
	}
	cgAPI.saveGState(ctx)
	defer cgAPI.restoreGState(ctx)

	ctHost.cgCtxSetLineWidth(ctx, c.LineWidth)
	switch strings.ToLower(c.LineCap) {
	case "round":
		cgAPI.setLineCap(ctx, 1)
	case "square":
		cgAPI.setLineCap(ctx, 2)
	default:
		cgAPI.setLineCap(ctx, 0)
	}
	switch strings.ToLower(c.LineJoin) {
	case "round":
		ctHost.cgCtxSetLineJoin(ctx, 1)
	case "bevel":
		ctHost.cgCtxSetLineJoin(ctx, 2)
	default:
		ctHost.cgCtxSetLineJoin(ctx, 0)
	}
	if len(c.Dash) >= 2 {
		cgAPI.setLineDash(ctx, c.DashOffset, &c.Dash[0], uintptr(len(c.Dash)))
	}
	ctHost.cgCtxSetRGBStrokeColor(ctx, col.R, col.G, col.B, clamp01(col.A*alpha))
	cgAPI.beginPath(ctx)
	if cgBuildPath(ctx, c.Path) {
		cgAPI.strokePath(ctx)
	}
}

func cgExecText(ctx uintptr, c *DrawCmd, alpha float64) {
	if c.Text == "" {
		return
	}
	fam, fs, fw, italic := parseCSSFont(c.Font)
	font := ctHost.getFont(fam, max(4, fs), fw, italic)
	if font == 0 {
		return
	}
	line := ctHost.makeLine(font, c.Text, c.LetterSpacing)
	if line == 0 {
		return
	}
	defer ctHost.cfRelease(line)

	var asc, desc, lead float64
	adv := ctHost.ctLineGetTypoBounds(line, &asc, &desc, &lead)
	if asc <= 0 {
		asc = ctHost.ctFontGetAscent(font)
	}
	if desc <= 0 {
		desc = ctHost.ctFontGetDescent(font)
	}

	tx := c.X
	switch strings.ToLower(c.Align) {
	case "center":
		tx -= adv * 0.5
	case "right", "end":
		tx -= adv
	}
	ty := c.Y
	switch strings.ToLower(c.Baseline) {
	case "top":
		ty += asc
	case "hanging":
		ty += asc * 0.8
	case "middle":
		ty += (asc - desc) * 0.5
	case "bottom", "ideographic":
		ty -= desc
	}

	cgAPI.saveGState(ctx)
	defer cgAPI.restoreGState(ctx)
	if c.MaxWidth > 0 && adv > c.MaxWidth && adv > 1 {
		squash := c.MaxWidth / adv
		cgAPI.translateCTM(ctx, c.X, 0)
		cgAPI.scaleCTM(ctx, squash, 1)
		cgAPI.translateCTM(ctx, -c.X, 0)
	}
	cgAPI.setTextMatrix(ctx, cgAffineTransform{a: 1, d: -1})

	if sc, hasStroke := motionPaintSolidColor(c.StrokePaint); hasStroke && c.StrokeWidth > 0 {
		ctHost.cgCtxSetTextDrawingMode(ctx, cgTextStroke)
		ctHost.cgCtxSetLineWidth(ctx, c.StrokeWidth)
		ctHost.cgCtxSetLineJoin(ctx, cgLineJoinRound)
		ctHost.cgCtxSetRGBStrokeColor(ctx, sc.R, sc.G, sc.B, clamp01(sc.A*alpha))
		ctHost.cgCtxSetTextPosition(ctx, tx, ty)
		ctHost.ctLineDraw(line, ctx)
	}
	if fc, hasFill := motionPaintSolidColor(c.Paint); hasFill {
		ctHost.cgCtxSetTextDrawingMode(ctx, cgTextFill)
		ctHost.cgCtxSetRGBFillColor(ctx, fc.R, fc.G, fc.B, clamp01(fc.A*alpha))
		ctHost.cgCtxSetTextPosition(ctx, tx, ty)
		ctHost.ctLineDraw(line, ctx)
	}
}

func cgExecLines(ctx uintptr, c *DrawCmd, alpha float64) {
	cgAPI.saveGState(ctx)
	defer cgAPI.restoreGState(ctx)
	cgAPI.setLineCap(ctx, 1)
	for _, s := range c.Lines {
		if s.Width <= 0 {
			continue
		}
		col, ok := ParseColorCached(s.Color)
		if !ok {
			continue
		}
		ctHost.cgCtxSetLineWidth(ctx, s.Width)
		ctHost.cgCtxSetRGBStrokeColor(ctx, col.R, col.G, col.B, clamp01(col.A*alpha))
		cgAPI.beginPath(ctx)
		cgAPI.moveTo(ctx, s.X0, s.Y0)
		cgAPI.lineTo(ctx, s.X1, s.Y1)
		cgAPI.strokePath(ctx)
	}
}

func cgExecDiscs(ctx uintptr, c *DrawCmd, alpha float64) {
	for _, d := range c.Discs {
		if d.R <= 0 {
			continue
		}
		col, ok := ParseColorCached(d.Color)
		if !ok {
			continue
		}
		ctHost.cgCtxSetRGBFillColor(ctx, col.R, col.G, col.B, clamp01(col.A*alpha))
		cgAPI.beginPath(ctx)
		cgAddEllipse(ctx, d.X, d.Y, d.R, d.R)
		cgAPI.fillPath(ctx)
	}
}

func cgExecRibbon(ctx uintptr, c *DrawCmd, alpha float64) {
	n := len(c.RibbonPts)
	if n < 2 || c.Paint == nil {
		return
	}
	col, ok := motionPaintSolidColor(c.Paint)
	if !ok {
		return
	}
	cgAPI.saveGState(ctx)
	defer cgAPI.restoreGState(ctx)
	cgAPI.setLineCap(ctx, 1)
	ctHost.cgCtxSetRGBStrokeColor(ctx, col.R, col.G, col.B, clamp01(col.A*alpha))
	for i := range n - 1 {
		w0 := 2.0
		if i < len(c.RibbonWidths) {
			w0 = c.RibbonWidths[i]
		}
		w1 := w0
		if i+1 < len(c.RibbonWidths) {
			w1 = c.RibbonWidths[i+1]
		}
		ctHost.cgCtxSetLineWidth(ctx, max(0.2, (w0+w1)*0.5))
		cgAPI.beginPath(ctx)
		cgAPI.moveTo(ctx, c.RibbonPts[i][0], c.RibbonPts[i][1])
		cgAPI.lineTo(ctx, c.RibbonPts[i+1][0], c.RibbonPts[i+1][1])
		cgAPI.strokePath(ctx)
	}
}

func cgExecImage(absDir string, dstImg *image.RGBA, c *DrawCmd, alpha float64) {
	if c.ImgSrc == "" || alpha <= 0.002 {
		return
	}
	data, err := readAssetOrDataURI(absDir, c.ImgSrc)
	if err != nil {
		return
	}
	srcImg, _, err := image.Decode(strings.NewReader(string(data)))
	if err != nil || srcImg == nil {
		return
	}
	sb := srcImg.Bounds()
	dw := int(math.Round(c.DW))
	dh := int(math.Round(c.DH))
	if dw <= 0 {
		dw = sb.Dx()
	}
	if dh <= 0 {
		dh = sb.Dy()
	}
	dx := int(math.Round(c.DX))
	dy := int(math.Round(c.DY))
	if dw == sb.Dx() && dh == sb.Dy() && alpha >= 0.998 {
		draw.Draw(dstImg, image.Rect(dx, dy, dx+dw, dy+dh), srcImg, sb.Min, draw.Over)
		return
	}
	for py := range dh {
		sy := sb.Min.Y + (py*sb.Dy())/max(1, dh)
		for px := range dw {
			sx := sb.Min.X + (px*sb.Dx())/max(1, dw)
			r, g, b, a := srcImg.At(sx, sy).RGBA()
			if a == 0 {
				continue
			}
			af := float64(a) / 65535.0
			cpuBlendPixel(dstImg, dx+px, dy+py, RGBAf{
				R: float64(r) / float64(a),
				G: float64(g) / float64(a),
				B: float64(b) / float64(a),
				A: af,
			}, alpha)
		}
	}
}

func cgAddEllipse(ctx uintptr, cx, cy, rx, ry float64) {
	const k = 0.552284749831
	cgAPI.moveTo(ctx, cx+rx, cy)
	cgAPI.curveTo(ctx, cx+rx, cy+ry*k, cx+rx*k, cy+ry, cx, cy+ry)
	cgAPI.curveTo(ctx, cx-rx*k, cy+ry, cx-rx, cy+ry*k, cx-rx, cy)
	cgAPI.curveTo(ctx, cx-rx, cy-ry*k, cx-rx*k, cy-ry, cx, cy-ry)
	cgAPI.curveTo(ctx, cx+rx*k, cy-ry, cx+rx, cy-ry*k, cx+rx, cy)
	cgAPI.closePath(ctx)
}

func cgBuildPath(ctx uintptr, sp *PathSpec) bool {
	if sp == nil {
		return false
	}
	if sp.Box != nil {
		x, y, w, h := sp.Box[0], sp.Box[1], sp.Box[2], sp.Box[3]
		cgAPI.moveTo(ctx, x, y)
		cgAPI.lineTo(ctx, x+w, y)
		cgAPI.lineTo(ctx, x+w, y+h)
		cgAPI.lineTo(ctx, x, y+h)
		cgAPI.closePath(ctx)
		return true
	}
	if sp.RoundRect != nil {
		x, y, w, h := sp.RoundRect[0], sp.RoundRect[1], sp.RoundRect[2], sp.RoundRect[3]
		r := min(max(0, sp.RoundRect[4]), min(math.Abs(w), math.Abs(h))*0.5)
		if r <= 1e-3 {
			cgAPI.moveTo(ctx, x, y)
			cgAPI.lineTo(ctx, x+w, y)
			cgAPI.lineTo(ctx, x+w, y+h)
			cgAPI.lineTo(ctx, x, y+h)
			cgAPI.closePath(ctx)
			return true
		}
		const k = 0.552284749831
		rk := r * k
		cgAPI.moveTo(ctx, x+r, y)
		cgAPI.lineTo(ctx, x+w-r, y)
		cgAPI.curveTo(ctx, x+w-r+rk, y, x+w, y+r-rk, x+w, y+r)
		cgAPI.lineTo(ctx, x+w, y+h-r)
		cgAPI.curveTo(ctx, x+w, y+h-r+rk, x+w-r+rk, y+h, x+w-r, y+h)
		cgAPI.lineTo(ctx, x+r, y+h)
		cgAPI.curveTo(ctx, x+r-rk, y+h, x, y+h-r+rk, x, y+h-r)
		cgAPI.lineTo(ctx, x, y+r)
		cgAPI.curveTo(ctx, x, y+r-rk, x+r-rk, y, x+r, y)
		cgAPI.closePath(ctx)
		return true
	}
	if sp.Circle != nil {
		cgAddEllipse(ctx, sp.Circle[0], sp.Circle[1], sp.Circle[2], sp.Circle[2])
		return true
	}
	if sp.Ellipse != nil {
		cgAddEllipse(ctx, sp.Ellipse[0], sp.Ellipse[1], sp.Ellipse[2], sp.Ellipse[3])
		return true
	}
	if sp.D != "" {
		return cgParseSVGPath(ctx, sp.D)
	}
	return false
}

type svgPathParser struct {
	ctx            uintptr
	d              string
	i              int
	verb           byte
	cx, cy, sx, sy float64
	hasAny         bool
}

func (p *svgPathParser) skip() {
	for p.i < len(p.d) {
		switch p.d[p.i] {
		case ' ', ',', '\t', '\n':
			p.i++
		default:
			return
		}
	}
}

func (p *svgPathParser) readNum() (float64, bool) {
	p.skip()
	if p.i >= len(p.d) {
		return 0, false
	}
	s := p.i
	if p.d[p.i] == '-' || p.d[p.i] == '+' {
		p.i++
	}
	dig := false
	for p.i < len(p.d) && p.d[p.i] >= '0' && p.d[p.i] <= '9' {
		p.i++
		dig = true
	}
	if p.i < len(p.d) && p.d[p.i] == '.' {
		p.i++
		for p.i < len(p.d) && p.d[p.i] >= '0' && p.d[p.i] <= '9' {
			p.i++
			dig = true
		}
	}
	if !dig {
		return 0, false
	}
	if p.i < len(p.d) && (p.d[p.i] == 'e' || p.d[p.i] == 'E') {
		p.i++
		if p.i < len(p.d) && (p.d[p.i] == '-' || p.d[p.i] == '+') {
			p.i++
		}
		for p.i < len(p.d) && p.d[p.i] >= '0' && p.d[p.i] <= '9' {
			p.i++
		}
	}
	v, err := strconv.ParseFloat(p.d[s:p.i], 64)
	return v, err == nil
}

func (p *svgPathParser) readPair() (x, y float64, ok bool) {
	x, ok1 := p.readNum()
	y, ok2 := p.readNum()
	return x, y, ok1 && ok2
}

func (p *svgPathParser) rel() bool {
	return p.verb >= 'a' && p.verb <= 'z'
}

func (p *svgPathParser) stepM() bool {
	x, y, ok := p.readPair()
	if !ok {
		return false
	}
	if p.rel() {
		x += p.cx
		y += p.cy
	}
	cgAPI.moveTo(p.ctx, x, y)
	p.cx, p.cy, p.sx, p.sy = x, y, x, y
	p.hasAny = true
	if p.verb == 'M' {
		p.verb = 'L'
	} else {
		p.verb = 'l'
	}
	return true
}

func (p *svgPathParser) stepL() bool {
	x, y, ok := p.readPair()
	if !ok {
		return false
	}
	if p.rel() {
		x += p.cx
		y += p.cy
	}
	cgAPI.lineTo(p.ctx, x, y)
	p.cx, p.cy = x, y
	p.hasAny = true
	return true
}

func (p *svgPathParser) stepH() bool {
	x, ok := p.readNum()
	if !ok {
		return false
	}
	if p.rel() {
		x += p.cx
	}
	cgAPI.lineTo(p.ctx, x, p.cy)
	p.cx = x
	p.hasAny = true
	return true
}

func (p *svgPathParser) stepV() bool {
	y, ok := p.readNum()
	if !ok {
		return false
	}
	if p.rel() {
		y += p.cy
	}
	cgAPI.lineTo(p.ctx, p.cx, y)
	p.cy = y
	p.hasAny = true
	return true
}

func (p *svgPathParser) stepQ() bool {
	x1, y1, ok1 := p.readPair()
	x, y, ok2 := p.readPair()
	if !ok1 || !ok2 {
		return false
	}
	if p.rel() {
		x1 += p.cx
		y1 += p.cy
		x += p.cx
		y += p.cy
	}
	cgAPI.quadTo(p.ctx, x1, y1, x, y)
	p.cx, p.cy = x, y
	p.hasAny = true
	return true
}

func (p *svgPathParser) stepC() bool {
	x1, y1, ok1 := p.readPair()
	x2, y2, ok2 := p.readPair()
	x, y, ok3 := p.readPair()
	if !ok1 || !ok2 || !ok3 {
		return false
	}
	if p.rel() {
		x1 += p.cx
		y1 += p.cy
		x2 += p.cx
		y2 += p.cy
		x += p.cx
		y += p.cy
	}
	cgAPI.curveTo(p.ctx, x1, y1, x2, y2, x, y)
	p.cx, p.cy = x, y
	p.hasAny = true
	return true
}

func (p *svgPathParser) step() bool {
	p.skip()
	if p.i >= len(p.d) {
		return false
	}
	ch := p.d[p.i]
	if (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') {
		p.verb = ch
		p.i++
		if p.verb == 'Z' || p.verb == 'z' {
			cgAPI.closePath(p.ctx)
			p.cx, p.cy = p.sx, p.sy
			return true
		}
	}
	switch p.verb {
	case 'M', 'm':
		return p.stepM()
	case 'L', 'l':
		return p.stepL()
	case 'H', 'h':
		return p.stepH()
	case 'V', 'v':
		return p.stepV()
	case 'Q', 'q':
		return p.stepQ()
	case 'C', 'c':
		return p.stepC()
	}
	return false
}

func cgParseSVGPath(ctx uintptr, d string) bool {
	p := &svgPathParser{ctx: ctx, d: d}
	for p.step() {
	}
	return p.hasAny
}
