package motion

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"hash/fnv"
	"image"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/pkg/cache"
	"vibevalley.dev/vibevalley/pkg/motion/world3d"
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

type layerImgCacheEntry struct {
	key uint64
	w   int
	h   int
	img *image.RGBA
}

var (
	layerImgCacheMu  sync.Mutex
	layerImgCache    [24]layerImgCacheEntry
	layerImgCacheIdx int
)

func hashLayerRasterKey(absDir string, w, h int, cmdsJSON string) uint64 {
	hf := fnv.New64a()
	_, _ = hf.Write([]byte(absDir))
	var b [8]byte
	b[0], b[1], b[2], b[3] = byte(w), byte(w>>8), byte(w>>16), byte(w>>24)
	b[4], b[5], b[6], b[7] = byte(h), byte(h>>8), byte(h>>16), byte(h>>24)
	_, _ = hf.Write(b[:])
	_, _ = hf.Write([]byte(cmdsJSON))
	return hf.Sum64()
}

func rasterizeLayerJSON(absDir string, w, h int, cmdsJSON string) (*image.RGBA, error) {
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	key := hashLayerRasterKey(absDir, w, h, cmdsJSON)
	layerImgCacheMu.Lock()
	for i := range layerImgCache {
		ent := &layerImgCache[i]
		if ent.img != nil && ent.key == key && ent.w == w && ent.h == h {
			img := ent.img
			layerImgCacheMu.Unlock()
			return img, nil
		}
	}
	layerImgCacheMu.Unlock()

	var cmds []DrawCmd
	if err := json.Unmarshal([]byte(cmdsJSON), &cmds); err != nil {
		return nil, err
	}
	img, err := rasterizeLayer(absDir, w, h, cmds)
	if err == nil && img != nil {
		layerImgCacheMu.Lock()
		layerImgCache[layerImgCacheIdx] = layerImgCacheEntry{key: key, w: w, h: h, img: img}
		layerImgCacheIdx = (layerImgCacheIdx + 1) % len(layerImgCache)
		layerImgCacheMu.Unlock()
	}
	return img, err
}

// rasterizeLayer renders an offscreen vv:motion Layer command list to an RGBA image.
// On macOS it renders via lock-free CoreGraphics + CoreText (safe inside and outside UI paint);
// on other platforms it falls back to the pure-Go software rasterizer.
func rasterizeLayer(absDir string, w, h int, cmds []DrawCmd) (*image.RGBA, error) {
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	if img, ok := cgRasterizeLayer(absDir, w, h, cmds); ok && img != nil {
		return img, nil
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	cpuExecDrawCmds(img, cmds, 0, 0, 1, 1, 1)
	return img, nil
}

func cpuExecDrawCmds(img *image.RGBA, cmds []DrawCmd, ox, oy, sx, sy, alpha float64) {
	for i := range cmds {
		c := &cmds[i]
		a := alpha
		if c.Alpha > 0 && c.Alpha < 1 {
			a *= c.Alpha
		}
		if a <= 0.002 {
			continue
		}
		switch c.Op {
		case "group":
			g := c.Group
			nx, ny, nsx, nsy, na := ox, oy, sx, sy, alpha
			if g != nil {
				nx += g.X * sx
				ny += g.Y * sy
				if g.HasScale {
					nsx *= g.ScaleX
					nsy *= g.ScaleY
				}
				if g.HasAlpha {
					na *= clamp01(g.Alpha)
				}
			}
			cpuExecDrawCmds(img, c.Children, nx, ny, nsx, nsy, na)
		case "fill":
			cpuFillMotionCmd(img, c, ox, oy, sx, sy, a)
		case "stroke":
			cpuStrokeMotionCmd(img, c, ox, oy, sx, sy, a)
		}
	}
}

func cpuBlendPixel(img *image.RGBA, x, y int, c RGBAf, a float64) {
	b := img.Bounds()
	if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
		return
	}
	sa := clamp01(c.A * a)
	if sa <= 0.002 {
		return
	}
	o := (y-b.Min.Y)*img.Stride + (x-b.Min.X)*4
	sr := clamp01(c.R) * sa
	sg := clamp01(c.G) * sa
	sb := clamp01(c.B) * sa
	dr := float64(img.Pix[o]) / 255.0
	dg := float64(img.Pix[o+1]) / 255.0
	db := float64(img.Pix[o+2]) / 255.0
	da := float64(img.Pix[o+3]) / 255.0
	inv := 1.0 - sa
	img.Pix[o] = uint8(math.Round(clamp01(sr+dr*inv) * 255))
	img.Pix[o+1] = uint8(math.Round(clamp01(sg+dg*inv) * 255))
	img.Pix[o+2] = uint8(math.Round(clamp01(sb+db*inv) * 255))
	img.Pix[o+3] = uint8(math.Round(clamp01(sa+da*inv) * 255))
}

func cpuEvalPaint(pt *PaintSpec, lx, ly float64) (RGBAf, bool) {
	if pt == nil {
		return RGBAf{}, false
	}
	if pt.Kind == "linear" && len(pt.Stops) >= 2 {
		dx, dy := pt.X1-pt.X0, pt.Y1-pt.Y0
		den := dx*dx + dy*dy
		u := 0.0
		if den > 1e-6 {
			u = clamp01(((lx-pt.X0)*dx + (ly-pt.Y0)*dy) / den)
		}
		return cpuSampleStops(pt.Stops, u), true
	}
	if pt.Kind == "radial" && len(pt.Stops) >= 2 {
		r := max(1e-4, pt.R1)
		u := clamp01(math.Hypot(lx-pt.X1, ly-pt.Y1) / r)
		return cpuSampleStops(pt.Stops, u), true
	}
	return motionPaintSolidColor(pt)
}

func cpuSampleStops(stops []VectorGradStop, u float64) RGBAf {
	if len(stops) == 0 {
		return RGBAf{}
	}
	if u <= stops[0].Offset {
		c, _ := ParseColorCached(stops[0].Color)
		return c
	}
	for i := 1; i < len(stops); i++ {
		if u <= stops[i].Offset {
			c0, _ := ParseColorCached(stops[i-1].Color)
			c1, _ := ParseColorCached(stops[i].Color)
			span := max(1e-6, stops[i].Offset-stops[i-1].Offset)
			return lerpColor(c0, c1, (u-stops[i-1].Offset)/span)
		}
	}
	c, _ := ParseColorCached(stops[len(stops)-1].Color)
	return c
}

func cpuFillMotionCmd(img *image.RGBA, c *DrawCmd, ox, oy, sx, sy, a float64) {
	if c.Path == nil || c.Paint == nil {
		return
	}
	b := img.Bounds()
	if c.Path.Box != nil || c.Path.RoundRect != nil {
		var rx, ry, rw, rh, rad float64
		if c.Path.Box != nil {
			rx, ry, rw, rh = c.Path.Box[0], c.Path.Box[1], c.Path.Box[2], c.Path.Box[3]
		} else {
			rx, ry, rw, rh, rad = c.Path.RoundRect[0], c.Path.RoundRect[1], c.Path.RoundRect[2], c.Path.RoundRect[3], c.Path.RoundRect[4]
		}
		x0 := max(b.Min.X, int(math.Floor(ox+rx*sx)))
		y0 := max(b.Min.Y, int(math.Floor(oy+ry*sy)))
		x1 := min(b.Max.X, int(math.Ceil(ox+(rx+rw)*sx)))
		y1 := min(b.Max.Y, int(math.Ceil(oy+(ry+rh)*sy)))
		rad = min(rad, min(rw, rh)*0.5)
		for py := y0; py < y1; py++ {
			ly := (float64(py) + 0.5 - oy) / max(1e-6, sy)
			for px := x0; px < x1; px++ {
				lx := (float64(px) + 0.5 - ox) / max(1e-6, sx)
				if rad > 0.5 {
					dx := max(0, max(rx+rad-lx, lx-(rx+rw-rad)))
					dy := max(0, max(ry+rad-ly, ly-(ry+rh-rad)))
					if dx*dx+dy*dy > rad*rad {
						continue
					}
				}
				if col, ok := cpuEvalPaint(c.Paint, lx, ly); ok {
					cpuBlendPixel(img, px, py, col, a)
				}
			}
		}
		return
	}
	if c.Path.Circle != nil {
		cx, cy, r := c.Path.Circle[0], c.Path.Circle[1], c.Path.Circle[2]
		x0 := max(b.Min.X, int(math.Floor(ox+(cx-r)*sx)))
		y0 := max(b.Min.Y, int(math.Floor(oy+(cy-r)*sy)))
		x1 := min(b.Max.X, int(math.Ceil(ox+(cx+r)*sx)))
		y1 := min(b.Max.Y, int(math.Ceil(oy+(cy+r)*sy)))
		for py := y0; py < y1; py++ {
			ly := (float64(py) + 0.5 - oy) / max(1e-6, sy)
			for px := x0; px < x1; px++ {
				lx := (float64(px) + 0.5 - ox) / max(1e-6, sx)
				if (lx-cx)*(lx-cx)+(ly-cy)*(ly-cy) <= r*r {
					if col, ok := cpuEvalPaint(c.Paint, lx, ly); ok {
						cpuBlendPixel(img, px, py, col, a)
					}
				}
			}
		}
	}
}

func cpuStrokeMotionCmd(img *image.RGBA, c *DrawCmd, ox, oy, sx, sy, a float64) {
	if c.Path == nil || c.Paint == nil || c.Path.Box == nil {
		return
	}
	col, ok := motionPaintSolidColor(c.Paint)
	if !ok {
		return
	}
	bx, by, bw, bh := c.Path.Box[0], c.Path.Box[1], c.Path.Box[2], c.Path.Box[3]
	lw := max(1.0, c.LineWidth)
	x0, y0 := int(math.Floor(ox+bx*sx)), int(math.Floor(oy+by*sy))
	x1, y1 := int(math.Ceil(ox+(bx+bw)*sx)), int(math.Ceil(oy+(by+bh)*sy))
	t := max(1, int(math.Round(lw*sx)))
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			if px < x0+t || px >= x1-t || py < y0+t || py >= y1-t {
				cpuBlendPixel(img, px, py, col, a)
			}
		}
	}
}

// Paint renders the project at timestamp tSecs directly into viewport using mygo's GPU Painter.
func (p *Project) Paint(painter *ui.Painter, viewport ui.Rect, tSecs float64) {
	if p == nil || painter == nil || viewport.W <= 0 || viewport.H <= 0 {
		return
	}
	if p.reactiveRT != nil {
		p.paintReactive(painter, viewport, tSecs)
	}
}

// OutlineAt returns layout-resolved node bounds in logical coordinates for Studio Inspector.
func (p *Project) OutlineAt(tSecs float64) []OutlineItem {
	if p == nil {
		return nil
	}
	p.outlineMu.Lock()
	if len(p.lastOutline) > 0 && math.Abs(p.lastOutlineT-tSecs) < 0.05 {
		cp := make([]OutlineItem, len(p.lastOutline))
		copy(cp, p.lastOutline)
		p.outlineMu.Unlock()
		return cp
	}
	p.outlineMu.Unlock()
	if p.reactiveRT != nil {
		if frame, err := p.evalReactiveFrame(tSecs, true); err == nil && frame != nil {
			return frame.Outline
		}
	}
	return nil
}

func setShaderFloatSafe(sh *shader.Shader, vals *shader.Values, name string, v float32) {
	defer func() { _ = recover() }()
	vals.Float(sh.Uniform(name), v)
}

func setShaderVec2Safe(sh *shader.Shader, vals *shader.Values, name string, x, y float32) {
	defer func() { _ = recover() }()
	vals.Vec2(sh.Uniform(name), x, y)
}

func drawArrowHead(painter *ui.Painter, from, to [2]float32, headLen, strokeW float32, col style.Color) {
	ang := math.Atan2(float64(to[1]-from[1]), float64(to[0]-from[0]))
	const spread = 0.48
	p := &ui.Path{}
	p.MoveTo(to[0]-headLen*float32(math.Cos(ang-spread)), to[1]-headLen*float32(math.Sin(ang-spread)))
	p.LineTo(to[0], to[1])
	p.LineTo(to[0]-headLen*float32(math.Cos(ang+spread)), to[1]-headLen*float32(math.Sin(ang+spread)))
	painter.StrokePath(p, strokeW, col)
}

func nonZero(v, fallback float64) float64 {
	if v == 0 {
		return fallback
	}
	return v
}

// ReactiveLinearGrad encodes a CSS-style linear gradient for scene2d Rect/Circle fills.
type ReactiveLinearGrad struct {
	Angle float64          `json:"angle"`
	Stops []VectorGradStop `json:"stops"`
}

func paintReactiveLinearGrad(painter *ui.Painter, r ui.Rect, rad float32, lg *ReactiveLinearGrad, alpha float64) {
	if lg == nil || len(lg.Stops) < 2 || r.W <= 0 || r.H <= 0 {
		return
	}
	stops := make([]ui.GradientStop, 0, len(lg.Stops))
	for _, st := range lg.Stops {
		c, _ := ParseColorCached(st.Color)
		stops = append(stops, ui.GradientStop{At: float32(clamp01(st.Offset)), Color: c.StyleColor(alpha)})
	}
	painter.FillGradient(r, ui.LinearGradient{Angle: float32(lg.Angle), Stops: stops}, rad)
}

func readAssetOrDataURI(dir, src string) ([]byte, error) {
	if strings.HasPrefix(src, "data:") {
		if rawMeta, payload, ok := strings.Cut(src, ","); ok {
			meta := strings.ToLower(rawMeta)
			if strings.Contains(meta, ";base64") {
				return base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
			}
			return []byte(payload), nil
		}
	}
	return os.ReadFile(resolveAssetPath(dir, src))
}

func imageConfigFromAsset(dir, src string) (int, int) {
	data, err := readAssetOrDataURI(dir, src)
	if err != nil || len(data) == 0 {
		return 0, 0
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func paintReactiveTextCoreText(painter *ui.Painter, r ui.Rect, n *ReactiveNode, col RGBAf, fs float32, fw int, scale float32, alpha, sat float64) bool {
	if strings.Contains(n.Text, "\n") || (n.TextWrap != "" && n.TextWrap != "pre" && n.TextWrap != "false" && r.W > 0) {
		return false
	}
	effCol := col
	if sat < 0.999 {
		lum := 0.2126*col.R + 0.7152*col.G + 0.0722*col.B
		effCol.R = lum + (col.R-lum)*sat
		effCol.G = lum + (col.G-lum)*sat
		effCol.B = lum + (col.B-lum)*sat
	}
	ct, ok := coreTextRenderLine(n.Text, n.FontFamily, float64(fs), fw, false, 0, effCol, true, RGBAf{}, 0)
	if !ok || ct == nil || ct.bm == nil {
		return false
	}
	tx := r.X
	switch strings.ToLower(n.TextAlign) {
	case "center":
		tx = r.X + (r.W-ct.width)*0.5
	case "right":
		tx = r.X + r.W - ct.width
	}
	lineH := ct.ascent + ct.desc
	by := r.Y + max(float32(0), (r.H-lineH)*0.5) + ct.ascent
	dst := ui.Rect{X: tx - ct.pad, Y: by - ct.baseFromTop, W: float32(ct.pixW) / ct.hiDPI, H: float32(ct.pixH) / ct.hiDPI}
	painter.ImageRegion(ct.bm, ui.Rect{W: float32(ct.pixW), H: float32(ct.pixH)}, dst, ui.ImageOptions{
		Tint: style.RGBA(255, 255, 255, float32(clamp01(alpha))),
	})
	return true
}

func (p *Project) paintGPUTarget(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) {
	if p == nil || p.gpuBox == nil || p.gpuBox.host == nil || cmd.GPUTargetID <= 0 {
		return
	}
	hiDPI := max(float32(1), painter.Scale())
	reqW := int(math.Ceil(float64(float32(cmd.DW) * scale * hiDPI)))
	reqH := int(math.Ceil(float64(float32(cmd.DH) * scale * hiDPI)))
	bm := p.gpuBox.host.ReadbackBitmapScaled(cmd.GPUTargetID, reqW, reqH)
	if bm == nil {
		return
	}
	bw, bh := bm.Size()
	dw := float32(cmd.DW) * scale
	dh := float32(cmd.DH) * scale
	if dw <= 0 {
		dw = float32(bw) * scale
	}
	if dh <= 0 {
		dh = float32(bh) * scale
	}
	dst := ui.Rect{X: float32(cmd.DX) * scale, Y: float32(cmd.DY) * scale, W: dw, H: dh}
	painter.ImageRegion(bm, ui.Rect{W: float32(bw), H: float32(bh)}, dst, ui.ImageOptions{
		Tint: style.RGBA(255, 255, 255, float32(clamp01(alpha))),
	})
}

func (p *Project) paintScene3D(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) {
	if cmd.Scene3D == nil {
		return
	}
	reqW := int(math.Round(cmd.DW * float64(scale)))
	reqH := int(math.Round(cmd.DH * float64(scale)))
	bm := world3d.Render(cmd.Scene3D, reqW, reqH, func(w, h int, rawCmds json.RawMessage) (*image.RGBA, error) {
		var cmds []DrawCmd
		if err := json.Unmarshal(rawCmds, &cmds); err != nil {
			return nil, err
		}
		return rasterizeLayer(p.Dir, w, h, cmds)
	})
	if bm == nil {
		return
	}
	bw, bh := bm.Size()
	dw := float32(cmd.DW) * scale
	dh := float32(cmd.DH) * scale
	if dw <= 0 {
		dw = float32(cmd.Scene3D.Width) * scale
	}
	if dh <= 0 {
		dh = float32(cmd.Scene3D.Height) * scale
	}
	dst := ui.Rect{X: float32(cmd.DX) * scale, Y: float32(cmd.DY) * scale, W: dw, H: dh}
	painter.ImageRegion(bm, ui.Rect{W: float32(bw), H: float32(bh)}, dst, ui.ImageOptions{
		Tint: style.RGBA(255, 255, 255, float32(clamp01(alpha))),
	})
}

func (p *Project) paintVideoFrame(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) {
	if cmd.ImgSrc == "" {
		return
	}
	p.assetMu.Lock()
	if p.videoCache == nil {
		p.videoCache = newVideoDecoderCache()
	}
	vc := p.videoCache
	p.assetMu.Unlock()

	full := resolveAssetPath(p.Dir, cmd.ImgSrc)
	meta := vc.probe(full)
	reqW, reqH := canonicalVideoReqSize(meta, cmd.DW, cmd.DH)
	var bm *ui.Bitmap
	if p.livePaintMode {
		bm = vc.decodeFrameLive(full, cmd.VideoTime, reqW, reqH)
	} else {
		bm = vc.decodeFrame(full, cmd.VideoTime, reqW, reqH)
	}
	if bm == nil {
		return
	}
	bw, bh := bm.Size()
	dw := float32(cmd.DW) * scale
	dh := float32(cmd.DH) * scale
	if dw <= 0 {
		dw = float32(bw) * scale
	}
	if dh <= 0 {
		dh = float32(bh) * scale
	}
	dst := ui.Rect{X: float32(cmd.DX) * scale, Y: float32(cmd.DY) * scale, W: dw, H: dh}
	painter.ImageRegion(bm, ui.Rect{W: float32(bw), H: float32(bh)}, dst, ui.ImageOptions{
		Tint: style.RGBA(255, 255, 255, float32(clamp01(alpha))),
	})
}

func invertMatrix2D(m ui.Matrix) (ui.Matrix, bool) {
	det := float64(m.A)*float64(m.D) - float64(m.B)*float64(m.C)
	if math.Abs(det) < 1e-8 {
		return ui.Identity, false
	}
	inv := 1.0 / det
	a := float64(m.D) * inv
	b := -float64(m.B) * inv
	c := -float64(m.C) * inv
	d := float64(m.A) * inv
	x := -(a*float64(m.X) + c*float64(m.Y))
	y := -(b*float64(m.X) + d*float64(m.Y))
	return ui.Matrix{
		A: float32(a), B: float32(b),
		C: float32(c), D: float32(d),
		X: float32(x), Y: float32(y),
	}, true
}

func readProjectMetaStage(absDir string) (w, h int, fps, poster float64) {
	if absDir == "" {
		return 0, 0, 0, 0
	}
	candidates := []string{filepath.Join(absDir, "project.meta")}
	if entries, err := os.ReadDir(absDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".meta") && e.Name() != "project.meta" {
				candidates = append(candidates, filepath.Join(absDir, e.Name()))
			}
		}
	}
	var meta struct {
		Shared struct {
			Size [2]int `json:"size"`
		} `json:"shared"`
		Preview struct {
			FPS    float64 `json:"fps"`
			Poster float64 `json:"poster"`
		} `json:"preview"`
		Rendering struct {
			FPS float64 `json:"fps"`
		} `json:"rendering"`
	}
	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if err := json.Unmarshal(data, &meta); err != nil {
			continue
		}
		if meta.Shared.Size[0] > 0 && meta.Shared.Size[1] > 0 {
			f := meta.Rendering.FPS
			if f <= 0 {
				f = meta.Preview.FPS
			}
			return meta.Shared.Size[0], meta.Shared.Size[1], f, meta.Preview.Poster
		}
	}
	return 0, 0, 0, 0
}

func applyReactiveNodeDefaults(n *ReactiveNode) {
	if n == nil {
		return
	}
	if n.Opacity == 0 {
		n.Opacity = 1
	}
	if n.ScaleX == 0 {
		n.ScaleX = 1
	}
	if n.ScaleY == 0 {
		n.ScaleY = 1
	}
	if n.Saturate == 0 {
		n.Saturate = 1
	}
	if n.Mask != nil {
		applyReactiveNodeDefaults(n.Mask)
	}
	for _, ch := range n.Children {
		applyReactiveNodeDefaults(ch)
	}
}

type colorCacheEntry struct {
	c  RGBAf
	ok bool
}

var (
	colorCacheMu sync.RWMutex
	colorCache   = make(map[string]colorCacheEntry, 256)
)

// ParseColorCached parses a CSS color string with a bounded fast-path cache.
func ParseColorCached(s string) (RGBAf, bool) {
	if s == "" {
		return RGBAf{}, false
	}
	colorCacheMu.RLock()
	ent, hit := colorCache[s]
	colorCacheMu.RUnlock()
	if hit {
		return ent.c, ent.ok
	}
	c, ok := ParseColor(s)
	colorCacheMu.Lock()
	if len(colorCache) >= 4096 {
		clear(colorCache)
	}
	colorCache[s] = colorCacheEntry{c: c, ok: ok}
	colorCacheMu.Unlock()
	return c, ok
}

type textCacheKey struct {
	fam   string
	sizeQ int32
	fw    int16
	maxWQ int32
	text  string
}

type cachedTextLayout struct {
	draw   func(p *ui.Painter, x, y float32, c style.Color)
	width  float32
	height float32
}

func hasCJKRunes(s string) bool {
	for _, r := range s {
		if r >= 0x2E80 && r <= 0x9FFF || r >= 0xF900 && r <= 0xFAFF {
			return true
		}
	}
	return false
}

func (p *Project) shapeTextCached(painter *ui.Painter, s, fam string, fs float32, fw int, maxW float32) *cachedTextLayout {
	registerMotionBuiltinFonts()
	if hasCJKRunes(s) {
		isLatinOnly := fam == "" || fam == "Inter" || fam == "Figtree" || fam == "Sora" ||
			fam == "JetBrains Mono" || fam == "Georgia" || fam == "Caveat" || fam == "Comic Neue" ||
			fam == "sans-serif" || fam == "serif"
		if isLatinOnly || (fam == "LXGW WenKai" && !isFontFamilyRegistered("LXGW WenKai")) {
			fam = "PingFang SC"
			if fw > 600 {
				fw = 600
			}
		}
	}
	key := textCacheKey{
		fam:   fam,
		sizeQ: int32(math.Round(float64(fs) * 20)),
		fw:    int16(fw),
		maxWQ: int32(math.Round(float64(maxW))),
		text:  s,
	}
	p.assetMu.Lock()
	if p.textLayouts != nil {
		if lay, ok := p.textLayouts[key]; ok {
			p.assetMu.Unlock()
			return lay
		}
	}
	p.assetMu.Unlock()

	attrs := []style.Attr{style.FontSize(fs), style.FontWeight(fw)}
	if fam != "" {
		attrs = append(attrs, style.Font(fam))
	}
	raw := painter.ShapeText(s, style.Of(attrs...), maxW)
	entry := &cachedTextLayout{
		draw: func(pt *ui.Painter, x, y float32, c style.Color) {
			pt.Text(raw, x, y, c)
		},
		width:  raw.Width,
		height: raw.Height,
	}

	p.assetMu.Lock()
	if p.textLayouts == nil {
		p.textLayouts = make(map[textCacheKey]*cachedTextLayout, 512)
	} else if len(p.textLayouts) >= 8192 {
		clear(p.textLayouts)
	}
	p.textLayouts[key] = entry
	p.assetMu.Unlock()
	return entry
}

func paintReactiveShadows(painter *ui.Painter, r ui.Rect, rad float32, shadows []ReactiveShadow, scale float32, alpha float64) {
	if len(shadows) == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	for _, sh := range shadows {
		col, ok := ParseColorCached(sh.Color)
		if !ok || col.A*alpha <= 0.002 {
			continue
		}
		painter.Shadow(r, rad, float32(sh.OX)*scale, float32(sh.OY)*scale, float32(sh.Blur)*scale, 0, col.StyleColor(alpha))
	}
}

func paintReactiveRadialGrad(painter *ui.Painter, r ui.Rect, rad float32, rg *ReactiveRadialGrad, alpha float64) {
	if rg == nil || len(rg.Stops) < 2 || r.W <= 0 || r.H <= 0 {
		return
	}
	stops := make([]ui.GradientStop, 0, len(rg.Stops))
	for _, st := range rg.Stops {
		c, ok := ParseColorCached(st.Color)
		if !ok {
			c = RGBAf{0, 0, 0, 0}
		}
		stops = append(stops, ui.GradientStop{At: float32(clamp01(st.Offset)), Color: c.StyleColor(alpha)})
	}
	radPx := float32(rg.RX) * max(r.W, r.H)
	painter.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: float32(rg.CX), Y: float32(rg.CY)},
		Radius: radPx,
		Stops:  stops,
	}, rad)
}
