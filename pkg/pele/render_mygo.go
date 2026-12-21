package pele

import (
	"math"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	pelePathMu    sync.RWMutex
	pelePathCache = make(map[string]*ui.Path, 256)
)

func cachedPeleUIPath(d string) (*ui.Path, bool) {
	pelePathMu.RLock()
	if p, ok := pelePathCache[d]; ok {
		pelePathMu.RUnlock()
		return p, p != nil
	}
	pelePathMu.RUnlock()

	parsed, err := ui.ParsePath(d)
	if err != nil {
		return nil, false
	}
	pelePathMu.Lock()
	if len(pelePathCache) >= 1024 {
		clear(pelePathCache)
	}
	pelePathCache[d] = parsed
	pelePathMu.Unlock()
	return parsed, true
}

// PaintOptions controls direct GPU rendering of a Pele diagram onto a mygo/ui *ui.Painter.
type PaintOptions struct {
	Scale          float64 // 0 => auto-fit to bounds
	OffsetX        float64
	OffsetY        float64
	HoverNodeID    string
	SelectedNodeID string
	HighlightColor string
	DimOpacity     float32
}

// MyGoPainterTarget implements RenderTarget by issuing native GPU draw calls to *ui.Painter.
type MyGoPainterTarget struct {
	painter *ui.Painter
	originX float64
	originY float64
	scale   float64
	txStack [][2]float64
	curTX   float64
	curTY   float64
}

func NewMyGoPainterTarget(p *ui.Painter, originX, originY, scale float64) *MyGoPainterTarget {
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1.0
	}
	return &MyGoPainterTarget{
		painter: p,
		originX: originX,
		originY: originY,
		scale:   scale,
	}
}

func (t *MyGoPainterTarget) sx(x float64) float32 {
	return float32(t.originX + (x+t.curTX)*t.scale)
}

func (t *MyGoPainterTarget) sy(y float64) float32 {
	return float32(t.originY + (y+t.curTY)*t.scale)
}

func (t *MyGoPainterTarget) sd(v float64) float32 {
	return float32(v * t.scale)
}

func (t *MyGoPainterTarget) Begin(width, height float64, bg string) {
	if t.painter == nil {
		return
	}
	if c, ok := parseMyGoColor(bg, 1.0); ok && c.A > 0 {
		t.painter.Fill(ui.Rect{
			X: float32(t.originX),
			Y: float32(t.originY),
			W: t.sd(width),
			H: t.sd(height),
		}, c, 0)
	}
}

func (t *MyGoPainterTarget) DrawRect(x, y, w, h, rx, _ float64, ds DrawStyle) {
	if t.painter == nil || w <= 0 || h <= 0 {
		return
	}
	r := ui.Rect{X: t.sx(x), Y: t.sy(y), W: t.sd(w), H: t.sd(h)}
	rad := t.sd(rx)
	if fc, ok := parseMyGoColor(ds.Fill, ds.Opacity*ds.FillOpacity); ok && fc.A > 0 {
		t.painter.Fill(r, fc, rad)
	}
	if sc, ok := parseMyGoColor(ds.Stroke, ds.Opacity*ds.StrokeOpacity); ok && sc.A > 0 {
		sw := t.sd(math.Max(ds.StrokeWidth, 1.0))
		if len(ds.DashArray) > 0 {
			t.painter.StrokeDashed(r, sc, rad, sw)
		} else {
			t.painter.Border(r, sc, sw, rad)
		}
	}
}

func (t *MyGoPainterTarget) DrawCircle(cx, cy, r float64, ds DrawStyle) {
	if t.painter == nil || r <= 0 {
		return
	}
	var p ui.Path
	p.Circle(t.sx(cx), t.sy(cy), t.sd(r))
	t.paintPath(&p, ds)
}

func (t *MyGoPainterTarget) DrawEllipse(cx, cy, rx, ry float64, ds DrawStyle) {
	if t.painter == nil || rx <= 0 || ry <= 0 {
		return
	}
	var p ui.Path
	const steps = 32
	for i := 0; i <= steps; i++ {
		ang := (2.0 * math.Pi * float64(i)) / steps
		px := t.sx(cx + rx*math.Cos(ang))
		py := t.sy(cy + ry*math.Sin(ang))
		if i == 0 {
			p.MoveTo(px, py)
		} else {
			p.LineTo(px, py)
		}
	}
	p.Close()
	t.paintPath(&p, ds)
}

func (t *MyGoPainterTarget) DrawLine(x1, y1, x2, y2 float64, ds DrawStyle) {
	if t.painter == nil {
		return
	}
	sc, ok := parseMyGoColor(ds.Stroke, ds.Opacity*ds.StrokeOpacity)
	if !ok || sc.A == 0 {
		return
	}
	sw := t.sd(math.Max(ds.StrokeWidth, 1.0))
	if len(ds.DashArray) > 0 {
		var p ui.Path
		p.MoveTo(t.sx(x1), t.sy(y1))
		p.LineTo(t.sx(x2), t.sy(y2))
		dashes := make([]float32, len(ds.DashArray))
		for i, v := range ds.DashArray {
			dashes[i] = t.sd(v)
		}
		p.Dash(0, dashes...)
		t.painter.StrokePath(&p, sw, sc)
		return
	}
	if math.Abs(x1-x2) < 0.01 || math.Abs(y1-y2) < 0.01 {
		t.painter.Line(t.sx(x1), t.sy(y1), t.sx(x2), t.sy(y2), sw, sc)
		return
	}
	var seg [2][2]float32
	seg[0] = [2]float32{t.sx(x1), t.sy(y1)}
	seg[1] = [2]float32{t.sx(x2), t.sy(y2)}
	t.painter.StrokePolyline(seg[:], sw, sc)
}

func (t *MyGoPainterTarget) DrawPolygon(points [][2]float64, closed bool, ds DrawStyle) {
	if t.painter == nil || len(points) < 2 {
		return
	}
	var p ui.Path
	for i, pt := range points {
		if i == 0 {
			p.MoveTo(t.sx(pt[0]), t.sy(pt[1]))
		} else {
			p.LineTo(t.sx(pt[0]), t.sy(pt[1]))
		}
	}
	if closed {
		p.Close()
	}
	t.paintPath(&p, ds)
}

func (t *MyGoPainterTarget) DrawPath(d string, ds DrawStyle) {
	if t.painter == nil || d == "" {
		return
	}
	parsed, ok := cachedPeleUIPath(d)
	if !ok {
		return
	}
	if t.curTX == 0 && t.curTY == 0 && math.Abs(t.scale-1.0) < 1e-6 && t.originX == 0 && t.originY == 0 {
		t.paintPath(parsed, ds)
		return
	}
	ox := float32(t.originX + t.curTX*t.scale)
	oy := float32(t.originY + t.curTY*t.scale)
	sc := float32(t.scale)
	mat := ui.Matrix{A: sc, D: sc, X: ox, Y: oy}
	t.painter.Transform(mat, func() {
		t.paintPathRaw(parsed, ds)
	})
}

func (t *MyGoPainterTarget) paintPath(p *ui.Path, ds DrawStyle) {
	if fc, ok := parseMyGoColor(ds.Fill, ds.Opacity*ds.FillOpacity); ok && fc.A > 0 {
		t.painter.FillPath(p, fc)
	}
	if sc, ok := parseMyGoColor(ds.Stroke, ds.Opacity*ds.StrokeOpacity); ok && sc.A > 0 {
		if len(ds.DashArray) > 0 {
			dashes := make([]float32, len(ds.DashArray))
			for i, v := range ds.DashArray {
				dashes[i] = t.sd(v)
			}
			p.Dash(0, dashes...)
		}
		t.painter.StrokePath(p, t.sd(math.Max(ds.StrokeWidth, 1.0)), sc)
	}
}

func (t *MyGoPainterTarget) paintPathRaw(p *ui.Path, ds DrawStyle) {
	if fc, ok := parseMyGoColor(ds.Fill, ds.Opacity*ds.FillOpacity); ok && fc.A > 0 {
		t.painter.FillPath(p, fc)
	}
	if sc, ok := parseMyGoColor(ds.Stroke, ds.Opacity*ds.StrokeOpacity); ok && sc.A > 0 {
		if len(ds.DashArray) > 0 {
			dashes := make([]float32, len(ds.DashArray))
			for i, v := range ds.DashArray {
				dashes[i] = float32(v)
			}
			p.Dash(0, dashes...)
		}
		t.painter.StrokePath(p, float32(math.Max(ds.StrokeWidth, 1.0)), sc)
	}
}

func (t *MyGoPainterTarget) DrawText(x, y float64, text string, ds DrawStyle) {
	if t.painter == nil || text == "" {
		return
	}
	c, ok := parseMyGoColor(ds.Fill, ds.Opacity*ds.FillOpacity)
	if !ok || c.A == 0 {
		return
	}
	fontSize := ds.FontSize
	if fontSize <= 0 {
		fontSize = 14.0
	}
	ts := TextStyleNone
	if ds.FontWeight == "bold" || ds.FontWeight == "600" || ds.FontWeight == "700" {
		ts |= TextStyleBold
	}
	if ds.FontStyle == "italic" {
		ts |= TextStyleItalic
	}
	drawX := x
	if ds.TextAnchor == "middle" {
		w := DefaultMeasurer.Width(text, fontSize, ts)
		drawX = x - w/2.0
	} else if ds.TextAnchor == "end" {
		w := DefaultMeasurer.Width(text, fontSize, ts)
		drawX = x - w
	}
	// SVG text y is baseline; ui.Painter.Text y is top-left.
	drawY := y - fontSize*0.82
	attr := style.FontSize(t.sd(fontSize))
	if ts.Contains(TextStyleBold) {
		attr = style.Of(attr, style.FontWeight(style.Bold))
	}
	shaped := t.painter.ShapeText(text, attr, 0)
	t.painter.Text(shaped, t.sx(drawX), t.sy(drawY), c)
}

func (t *MyGoPainterTarget) PushGroup(tx, ty float64, _, _ string, _ DrawStyle) {
	t.txStack = append(t.txStack, [2]float64{t.curTX, t.curTY})
	t.curTX += tx
	t.curTY += ty
}

func (t *MyGoPainterTarget) PopGroup() {
	if len(t.txStack) > 0 {
		prev := t.txStack[len(t.txStack)-1]
		t.txStack = t.txStack[:len(t.txStack)-1]
		t.curTX, t.curTY = prev[0], prev[1]
	}
}

// PaintScene renders a retained Scene directly onto a mygo/ui Painter within bounds.
func PaintScene(p *ui.Painter, scene *Scene, bounds ui.Rect, opts PaintOptions) {
	if p == nil || scene == nil {
		return
	}
	scale := opts.Scale
	if scale <= 0 {
		if scene.Width > 0 && scene.Height > 0 && bounds.W > 0 && bounds.H > 0 {
			scale = math.Min(float64(bounds.W)/scene.Width, float64(bounds.H)/scene.Height)
		} else {
			scale = 1.0
		}
	}
	ox := float64(bounds.X) + opts.OffsetX
	oy := float64(bounds.Y) + opts.OffsetY
	target := NewMyGoPainterTarget(p, ox, oy, scale)
	scene.Replay(target)
}

// Paint renders the diagram directly onto a mygo/ui GPU *ui.Painter, including optional hover/selection overlays.
func (r *RenderResult) Paint(p *ui.Painter, bounds ui.Rect, opts PaintOptions) {
	if r == nil || p == nil {
		return
	}
	scene := r.Scene()
	scale := opts.Scale
	if scale <= 0 {
		if r.Width > 0 && r.Height > 0 && bounds.W > 0 && bounds.H > 0 {
			scale = math.Min(float64(bounds.W)/r.Width, float64(bounds.H)/r.Height)
		} else {
			scale = 1.0
		}
	}
	PaintScene(p, scene, bounds, PaintOptions{
		Scale:   scale,
		OffsetX: opts.OffsetX,
		OffsetY: opts.OffsetY,
	})

	activeID := opts.SelectedNodeID
	if activeID == "" {
		activeID = opts.HoverNodeID
	}
	if activeID == "" {
		return
	}
	hlColorStr := opts.HighlightColor
	if hlColorStr == "" {
		if r.Theme != nil {
			hlColorStr = r.Theme.Accent()
		} else {
			hlColorStr = "#5b7bd5"
		}
	}
	hlColor, ok := parseMyGoColor(hlColorStr, 1.0)
	if !ok {
		hlColor = style.Hex("#5b7bd5")
	}
	ox := float64(bounds.X) + opts.OffsetX
	oy := float64(bounds.Y) + opts.OffsetY
	for _, node := range r.HitMap.Nodes {
		if node.ID == activeID {
			nr := ui.Rect{
				X: float32(ox + node.X*r.Width*scale),
				Y: float32(oy + node.Y*r.Height*scale),
				W: float32(node.W * r.Width * scale),
				H: float32(node.H * r.Height * scale),
			}
			p.Border(nr, hlColor, 2, 4)
		}
	}
	conn := r.HitMap.TransitiveConnected(activeID)
	for _, ei := range append(conn.UpstreamEdges, conn.DownstreamEdges...) {
		if ei < 0 || ei >= len(r.HitMap.Edges) {
			continue
		}
		edge := r.HitMap.Edges[ei]
		if len(edge.Points) < 2 {
			continue
		}
		pts := make([][2]float32, len(edge.Points))
		for i, pt := range edge.Points {
			pts[i] = [2]float32{
				float32(ox + pt[0]*r.Width*scale),
				float32(oy + pt[1]*r.Height*scale),
			}
		}
		p.StrokePolyline(pts, float32(math.Max(2.0, 2.0*scale)), hlColor.Alpha(0.85))
	}
}

func parseMyGoColor(raw string, opacity float64) (style.Color, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || s == "none" || s == "transparent" {
		return style.Color{}, false
	}
	if opacity <= 0 {
		return style.Color{}, false
	}
	if opacity > 1 {
		opacity = 1
	}
	if r, g, b, ok := ParseHexRGB(s); ok {
		return style.RGBA(r, g, b, float32(opacity)), true
	}
	switch s {
	case "white":
		return style.RGBA(255, 255, 255, float32(opacity)), true
	case "black":
		return style.RGBA(0, 0, 0, float32(opacity)), true
	case "red":
		return style.RGBA(255, 0, 0, float32(opacity)), true
	case "green":
		return style.RGBA(0, 128, 0, float32(opacity)), true
	case "blue":
		return style.RGBA(0, 0, 255, float32(opacity)), true
	case "gray", "grey":
		return style.RGBA(128, 128, 128, float32(opacity)), true
	case "yellow":
		return style.RGBA(255, 255, 0, float32(opacity)), true
	case "orange":
		return style.RGBA(255, 165, 0, float32(opacity)), true
	case "purple":
		return style.RGBA(128, 0, 128, float32(opacity)), true
	case "cyan", "aqua":
		return style.RGBA(0, 255, 255, float32(opacity)), true
	case "pink":
		return style.RGBA(255, 192, 203, float32(opacity)), true
	}
	if strings.HasPrefix(s, "rgb(") || strings.HasPrefix(s, "rgba(") {
		open := strings.IndexByte(s, '(')
		closeIdx := strings.LastIndexByte(s, ')')
		if open >= 0 && closeIdx > open {
			args, ok := parseCSSFuncArgs(s[open+1:closeIdx], false)
			if ok && len(args) >= 3 {
				r := cssAmount(args[0], 255.0)
				g := cssAmount(args[1], 255.0)
				b := cssAmount(args[2], 255.0)
				a := 1.0
				if len(args) == 4 {
					a = cssAmount(args[3], 1.0)
				}
				if !math.IsNaN(r + g + b + a) {
					return style.RGBA(uint8(math.Round(r*255)), uint8(math.Round(g*255)), uint8(math.Round(b*255)), float32(a*opacity)), true
				}
			}
		}
	}
	return style.RGBA(31, 31, 31, float32(opacity)), true
}
