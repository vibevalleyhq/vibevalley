package motion

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/pkg/motion/world3d"
)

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
