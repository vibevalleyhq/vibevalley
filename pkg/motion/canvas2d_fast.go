package motion

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/pkg/cache"
)

// The same layer can alternate between a thumbnail, a preview and a 4K export.
// Budget the RGBA8 surface area across all sizes, enough for eight UHD layers.
const (
	maxLayerCanvases    = 48
	maxLayerCanvasBytes = 256 << 20
)

type layerCanvasKey struct {
	stroke curveStroke
	id     string
	w, h   int
}

func (p *Project) cachedLayerCanvas(key layerCanvasKey) *ui.Canvas {
	p.shaderMu.Lock()
	defer p.shaderMu.Unlock()
	if p.layerCanvases == nil {
		return nil
	}
	cv, _ := p.layerCanvases.Get(key)
	return cv
}

func (p *Project) retainLayerCanvas(key layerCanvasKey, cv *ui.Canvas) {
	p.shaderMu.Lock()
	defer p.shaderMu.Unlock()
	if p.closed.Load() {
		return
	}
	if p.layerCanvases == nil {
		p.layerCanvases = cache.NewByteWeightedLRU[layerCanvasKey, *ui.Canvas](maxLayerCanvases, maxLayerCanvasBytes)
	}
	p.layerCanvases.Insert(key, cv, key.w*key.h*4)
}

func (p *Project) captureFrameLayerDefs(frame *ReactiveFrame) {
	if p == nil || frame == nil {
		return
	}
	for i := range frame.Layers {
		p.captureNodeLayerDefs(frame.Layers[i].Root)
	}
}

func (p *Project) captureNodeLayerDefs(n *ReactiveNode) {
	if n == nil {
		return
	}
	if len(n.DrawCmds) > 0 {
		p.captureCmdListLayerDefs(n.DrawCmds)
	}
	for i := range n.Children {
		p.captureNodeLayerDefs(n.Children[i])
	}
}

func (p *Project) captureCmdListLayerDefs(cmds []DrawCmd) {
	for i := range cmds {
		cmd := &cmds[i]
		if cmd.Op == "cachedLayer" && cmd.LayerKey != "" && len(cmd.Children) > 0 {
			p.captureCmdListLayerDefs(cmd.Children)
			defs := cmd.Children
			cmd.Children = nil
			p.storeLayerDef(cmd.LayerKey, defs)
			continue
		}
		if len(cmd.Children) > 0 {
			p.captureCmdListLayerDefs(cmd.Children)
		}
	}
}

func (p *Project) storeLayerDef(key string, defs []DrawCmd) {
	p.layerDefMu.Lock()
	defer p.layerDefMu.Unlock()
	if p.closed.Load() {
		return
	}
	if p.layerDefs == nil {
		p.layerDefs = make(map[string][]DrawCmd, 32)
	}
	if _, exists := p.layerDefs[key]; !exists {
		if len(p.layerDefOrder) >= 192 {
			evict := p.layerDefOrder[0]
			p.layerDefOrder = append([]string(nil), p.layerDefOrder[1:]...)
			delete(p.layerDefs, evict)
		}
		p.layerDefOrder = append(p.layerDefOrder, key)
	}
	p.layerDefs[key] = defs
}

func (p *Project) lookupLayerDef(key string) []DrawCmd {
	p.layerDefMu.RLock()
	defs := p.layerDefs[key]
	p.layerDefMu.RUnlock()
	return defs
}

func (p *Project) cachedLayerImage(painter *ui.Painter, cmd *DrawCmd, scale float32, curM ui.Matrix) (*ui.Bitmap, ui.Rect) {
	if cmd.LayerKey == "" || p.closed.Load() {
		return nil, ui.Rect{}
	}
	if len(cmd.Children) > 0 {
		p.storeLayerDef(cmd.LayerKey, cmd.Children)
	}
	lw := max(1.0, cmd.SW)
	lh := max(1.0, cmd.SH)
	dw := cmd.DW
	dh := cmd.DH
	if dw <= 0 {
		dw = lw
	}
	if dh <= 0 {
		dh = lh
	}

	hiDPI := max(float32(1), painter.Scale())
	mScale := float32(math.Max(
		math.Hypot(float64(curM.A), float64(curM.B)),
		math.Hypot(float64(curM.C), float64(curM.D)),
	))
	if mScale < 1 {
		mScale = 1
	}
	qZoom := float32(math.Round(float64(mScale)*2.0)) * 0.5
	if qZoom < 1 {
		qZoom = 1
	}
	maxScale := float32(4096.0 / max(lw, lh))
	bakeScale := min(scale*hiDPI*qZoom, maxScale)
	pixW := max(2, int(math.Round(lw*float64(bakeScale))))
	pixH := max(2, int(math.Round(lh*float64(bakeScale))))

	key := layerCanvasKey{id: cmd.LayerKey, w: pixW, h: pixH}
	cv := p.cachedLayerCanvas(key)
	if cv == nil {
		defs := cmd.Children
		if len(defs) == 0 {
			defs = p.lookupLayerDef(cmd.LayerKey)
		}
		if len(defs) == 0 {
			return nil, ui.Rect{}
		}

		// Drawing can visit nested layers. Keep the lock free and publish only
		// after Draw has finished recording the canvas and its dependencies.
		cv = ui.NewCanvas(pixW, pixH)
		sx := float32(float64(pixW) / lw)
		sy := float32(float64(pixH) / lh)
		cv.Draw(painter, func(cp *ui.Painter) {
			if !coreTextAvailable() {
				p.prewarmMotionText(cp, defs, sx, ui.Identity)
			}
			if math.Abs(float64(sx-sy)) < 1e-4 {
				p.execDrawCmdList(cp, defs, sx, 1.0, ui.Identity)
			} else {
				cp.Transform(ui.Scaling(1, sy/sx), func() {
					p.execDrawCmdList(cp, defs, sx, 1.0, ui.Identity)
				})
			}
		})
		p.retainLayerCanvas(key, cv)
	}

	bm := cv.Bitmap()
	if bm == nil {
		return nil, ui.Rect{}
	}
	dst := ui.Rect{
		X: float32(cmd.DX) * scale,
		Y: float32(cmd.DY) * scale,
		W: float32(dw) * scale,
		H: float32(dh) * scale,
	}
	return bm, dst
}

func (p *Project) paintCachedLayer(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64, curM ui.Matrix) {
	bm, dst := p.cachedLayerImage(painter, cmd, scale, curM)
	if bm == nil {
		return
	}
	painter.ImageRegion(bm, ui.Rect{}, dst, ui.ImageOptions{
		Tint: style.RGBA(255, 255, 255, float32(clamp01(alpha))),
	})
}

// tryStrokeMotionPolyline renders pure straight-segment M/L/Z SVG paths directly on the GPU
// via Painter.StrokePolyline without consuming MaskAtlas space or falling back to CPU masks.
func tryStrokeMotionPolyline(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64, col RGBAf) bool {
	if cmd.Path == nil || cmd.Path.D == "" || len(cmd.Dash) >= 2 || cmd.Shadow != nil {
		return false
	}
	sw := float32(cmd.LineWidth) * scale
	capOK := strings.EqualFold(cmd.LineCap, "round") || (sw <= 3.0 && cmd.LineCap == "")
	joinOK := cmd.LineJoin == "" || strings.EqualFold(cmd.LineJoin, "round")
	if !capOK || !joinOK {
		return false
	}
	pts, allPairs, ok := parseMLPolylinePoints(cmd.Path.D, scale)
	if !ok || len(pts) < 2 {
		return false
	}
	sc := col.StyleColor(alpha)
	// Translucent hatch marks are independent strokes. Keep connected
	// polylines together so joins retain their original coverage.
	if allPairs && len(pts) > 2 && col.A*alpha < 0.999 {
		for i := 0; i+1 < len(pts); i += 3 {
			paintMotionSegment(painter, pts[i], pts[i+1], sw, sc)
		}
		return true
	}
	if !paintRoundLine(painter, pts, sw, sc) {
		painter.StrokePolyline(pts, sw, sc)
	}
	return true
}

func parseMLPolylinePoints(d string, scale float32) ([][2]float32, bool, bool) {
	n := len(d)
	if n < 4 {
		return nil, false, false
	}
	for i := range n {
		ch := d[i]
		if ch >= '0' && ch <= '9' {
			continue
		}
		switch ch {
		case 'M', 'L', 'Z', ' ', ',', '.', '-', '+', 'e', 'E', '\t', '\n':
		default:
			return nil, false, false
		}
	}

	nan := float32(math.NaN())
	pts := make([][2]float32, 0, min(512, n/8+2))
	var startPt [2]float32
	hasStart := false
	allPairs := true
	subLen := 0
	i := 0
	var verb byte

	skipSep := func() {
		for i < n && (d[i] == ' ' || d[i] == ',' || d[i] == '\t' || d[i] == '\n') {
			i++
		}
	}
	readFloat := func() (float32, bool) {
		skipSep()
		if i >= n {
			return 0, false
		}
		s := i
		if d[i] == '-' || d[i] == '+' {
			i++
		}
		hasDigit := false
		for i < n && d[i] >= '0' && d[i] <= '9' {
			i++
			hasDigit = true
		}
		if i < n && d[i] == '.' {
			i++
			for i < n && d[i] >= '0' && d[i] <= '9' {
				i++
				hasDigit = true
			}
		}
		if !hasDigit {
			return 0, false
		}
		if i < n && (d[i] == 'e' || d[i] == 'E') {
			i++
			if i < n && (d[i] == '-' || d[i] == '+') {
				i++
			}
			expDigits := false
			for i < n && d[i] >= '0' && d[i] <= '9' {
				i++
				expDigits = true
			}
			if !expDigits {
				return 0, false
			}
		}
		v, err := strconv.ParseFloat(d[s:i], 64)
		if err != nil {
			return 0, false
		}
		return float32(v) * scale, true
	}

	for {
		skipSep()
		if i >= n {
			break
		}
		switch d[i] {
		case 'M', 'L':
			verb = d[i]
			i++
		case 'Z':
			i++
			if hasStart {
				pts = append(pts, startPt)
				subLen++
			}
			continue
		}
		if verb != 'M' && verb != 'L' {
			return nil, false, false
		}
		x, ok1 := readFloat()
		y, ok2 := readFloat()
		if !ok1 || !ok2 {
			return nil, false, false
		}
		pt := [2]float32{x, y}
		if verb == 'M' {
			if len(pts) > 0 {
				if subLen != 2 {
					allPairs = false
				}
				pts = append(pts, [2]float32{nan, nan})
			}
			startPt = pt
			hasStart = true
			subLen = 1
			pts = append(pts, pt)
			verb = 'L'
		} else {
			pts = append(pts, pt)
			subLen++
		}
	}
	if subLen != 2 {
		allPairs = false
	}
	return pts, allPairs, len(pts) >= 2
}

func drawCmdLocalBounds(cmd *DrawCmd) ([4]float64, bool) {
	if cmd == nil {
		return [4]float64{}, false
	}
	switch cmd.Op {
	case "fill", "stroke":
		b, ok := pathSpecBounds(cmd.Path)
		if !ok {
			return b, false
		}
		lw := cmd.LineWidth * 0.6
		if cmd.Shadow != nil {
			lw += math.Abs(cmd.Shadow.OX) + math.Abs(cmd.Shadow.OY) + cmd.Shadow.Blur*2
		}
		return [4]float64{b[0] - lw, b[1] - lw, b[2] + lw, b[3] + lw}, true
	case "image", "cachedLayer", "gpuTarget", "scene3d", "video":
		w, h := cmd.DW, cmd.DH
		if w <= 0 {
			w = cmd.SW
		}
		if h <= 0 {
			h = cmd.SH
		}
		if w > 0 && h > 0 {
			return [4]float64{cmd.DX, cmd.DY, cmd.DX + w, cmd.DY + h}, true
		}
	case "lines":
		if len(cmd.Lines) == 0 {
			return [4]float64{}, false
		}
		x0, y0, x1, y1 := 1e9, 1e9, -1e9, -1e9
		for _, s := range cmd.Lines {
			r := s.Width*0.6 + 1
			x0 = min(x0, min(s.X0, s.X1)-r)
			y0 = min(y0, min(s.Y0, s.Y1)-r)
			x1 = max(x1, max(s.X0, s.X1)+r)
			y1 = max(y1, max(s.Y0, s.Y1)+r)
		}
		return [4]float64{x0, y0, x1, y1}, x1 > x0
	case "discs":
		if len(cmd.Discs) == 0 {
			return [4]float64{}, false
		}
		x0, y0, x1, y1 := 1e9, 1e9, -1e9, -1e9
		for _, d := range cmd.Discs {
			x0, y0 = min(x0, d.X-d.R), min(y0, d.Y-d.R)
			x1, y1 = max(x1, d.X+d.R), max(y1, d.Y+d.R)
		}
		return [4]float64{x0, y0, x1, y1}, x1 > x0
	case "group":
		if cmd.Group != nil && cmd.Group.Reset {
			return [4]float64{}, false
		}
		if cmd.Group != nil && cmd.Group.Clip != nil {
			if cb, ok := pathSpecBounds(cmd.Group.Clip); ok {
				return transformBoundsByGroup(cb, cmd.Group)
			}
		}
		x0, y0, x1, y1 := 1e9, 1e9, -1e9, -1e9
		for i := range cmd.Children {
			cb, ok := drawCmdLocalBounds(&cmd.Children[i])
			if !ok {
				return [4]float64{}, false
			}
			x0, y0 = min(x0, cb[0]), min(y0, cb[1])
			x1, y1 = max(x1, cb[2]), max(y1, cb[3])
		}
		if x1 <= x0 {
			return [4]float64{}, false
		}
		return transformBoundsByGroup([4]float64{x0, y0, x1, y1}, cmd.Group)
	}
	return [4]float64{}, false
}

func transformBoundsByGroup(b [4]float64, g *GroupSpec) ([4]float64, bool) {
	if g == nil {
		return b, true
	}
	m, ok := motionGroupMatrix(g, 1.0)
	if !ok {
		return [4]float64{}, false
	}
	cs := [4][2]float32{{float32(b[0]), float32(b[1])}, {float32(b[2]), float32(b[1])}, {float32(b[2]), float32(b[3])}, {float32(b[0]), float32(b[3])}}
	x0, y0, x1, y1 := 1e9, 1e9, -1e9, -1e9
	for _, c := range cs {
		tx := float64(m.A*c[0] + m.C*c[1] + m.X)
		ty := float64(m.B*c[0] + m.D*c[1] + m.Y)
		x0, y0 = min(x0, tx), min(y0, ty)
		x1, y1 = max(x1, tx), max(y1, ty)
	}
	return [4]float64{x0, y0, x1, y1}, true
}

func pathSpecBounds(sp *PathSpec) ([4]float64, bool) {
	if sp == nil {
		return [4]float64{}, false
	}
	if sp.Box != nil {
		b := *sp.Box
		return [4]float64{min(b[0], b[0]+b[2]), min(b[1], b[1]+b[3]), max(b[0], b[0]+b[2]), max(b[1], b[1]+b[3])}, true
	}
	if sp.RoundRect != nil {
		b := *sp.RoundRect
		return [4]float64{min(b[0], b[0]+b[2]), min(b[1], b[1]+b[3]), max(b[0], b[0]+b[2]), max(b[1], b[1]+b[3])}, true
	}
	if sp.Circle != nil {
		c := *sp.Circle
		return [4]float64{c[0] - c[2], c[1] - c[2], c[0] + c[2], c[1] + c[2]}, true
	}
	if sp.Ellipse != nil {
		e := *sp.Ellipse
		return [4]float64{e[0] - e[2], e[1] - e[3], e[0] + e[2], e[1] + e[3]}, true
	}
	if sp.D != "" {
		return svgCoordEnvelope(sp.D)
	}
	return [4]float64{}, false
}

func svgCoordEnvelope(d string) ([4]float64, bool) {
	n := len(d)
	x0, y0, x1, y1 := 1e9, 1e9, -1e9, -1e9
	count := 0
	isX := true
	i := 0
	for i < n {
		ch := d[i]
		if ch == ' ' || ch == ',' || ch == '\t' || ch == '\n' || ch == 'Z' {
			i++
			continue
		}
		if ch == 'M' || ch == 'L' || ch == 'Q' || ch == 'C' {
			isX = true
			i++
			continue
		}
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
			return [4]float64{}, false
		}
		s := i
		if d[i] == '-' || d[i] == '+' {
			i++
		}
		dig := false
		for i < n && d[i] >= '0' && d[i] <= '9' {
			i++
			dig = true
		}
		if i < n && d[i] == '.' {
			i++
			for i < n && d[i] >= '0' && d[i] <= '9' {
				i++
				dig = true
			}
		}
		if !dig {
			return [4]float64{}, false
		}
		if i < n && (d[i] == 'e' || d[i] == 'E') {
			i++
			if i < n && (d[i] == '-' || d[i] == '+') {
				i++
			}
			for i < n && d[i] >= '0' && d[i] <= '9' {
				i++
			}
		}
		v, err := strconv.ParseFloat(d[s:i], 64)
		if err != nil {
			return [4]float64{}, false
		}
		if isX {
			x0, x1 = min(x0, v), max(x1, v)
		} else {
			y0, y1 = min(y0, v), max(y1, v)
			count++
		}
		isX = !isX
	}
	if count == 0 {
		return [4]float64{}, false
	}
	return [4]float64{x0, y0, x1, y1}, true
}
