package motion

import (
	"encoding/json"
	"image"
	"math"
	"strings"

	"github.com/egoist/mygo/plugins/render"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// BoxEffectSpec is a strongly-typed composable modifier attached to a <Box effect={[...]}>.
type BoxEffectSpec struct {
	Kind      string          `json:"kind"` // "paper" | "grain" | "blur" | "bloom" | "vignette" | "shader"
	Amount    float64         `json:"amount,omitempty"`
	Radius    float64         `json:"radius,omitempty"`
	Threshold float64         `json:"threshold,omitempty"`
	Preset    string          `json:"preset,omitempty"`
	MSL       string          `json:"msl,omitempty"`
	Uniforms  json.RawMessage `json:"uniforms,omitempty"`
}

func nodeNeedsFXPrecomp(n *ReactiveNode) bool {
	if n == nil || n.PrecompBitmap != nil {
		return false
	}
	return len(n.Effects) > 0 || n.Mask != nil
}

func (p *Project) precompositeNodeFX(n *ReactiveNode, outW, outH int, scale float32) {
	if !nodeNeedsFXPrecomp(n) || outW <= 0 || outH <= 0 {
		return
	}
	// Render node subtree in isolation onto a transparent stage-sized RGBA canvas.
	snap := *n
	snap.Effects = nil
	snap.Mask = nil
	snap.PrecompBitmap = nil

	dst := p.renderReactiveNodeRGBA(&snap, outW, outH, scale)
	if dst == nil {
		return
	}

	for _, fx := range n.Effects {
		switch strings.ToLower(strings.TrimSpace(fx.Kind)) {
		case "blur":
			r := int(math.Round(fx.Radius * float64(scale)))
			if r > 0 {
				boxBlurRGBA(dst, r)
			}
		case "bloom":
			strength := fx.Amount
			if strength <= 0 {
				strength = 0.45
			}
			thresh := fx.Threshold
			if thresh <= 0 {
				thresh = 0.65
			}
			rad := max(4, int(math.Round(12*float64(scale))))
			applyBloomRGBA(dst, strength, thresh, rad)
		case "paper":
			applyPaperRGBA(dst, fx.Preset, fx.Amount)
		case "grain":
			amt := fx.Amount
			if amt <= 0 {
				amt = 0.05
			}
			applyGrainRGBA(dst, amt)
		case "vignette":
			amt := fx.Amount
			if amt <= 0 {
				amt = 0.35
			}
			applyVignetteRGBA(dst, amt)
		}
	}

	if n.Mask != nil {
		maskSnap := *n.Mask
		maskSnap.X += n.X
		maskSnap.Y += n.Y
		maskImg := p.renderReactiveNodeRGBA(&maskSnap, outW, outH, scale)
		if maskImg != nil {
			applyMaskRGBA(dst, maskImg, strings.EqualFold(n.MaskMode, "luma"))
		}
	}

	n.PrecompBitmap = ui.NewBitmap(dst)
	n.Children = nil
}

func (p *Project) renderReactiveNodeRGBA(n *ReactiveNode, w, h int, scale float32) *image.RGBA {
	if n == nil || w <= 0 || h <= 0 {
		return nil
	}
	tmp := &Project{Dir: p.Dir, gpuBox: p.gpuBox, videoCache: p.videoCache}
	comp := render.Composition{
		Width:       w,
		Height:      h,
		FPS:         60,
		Frames:      1,
		Transparent: true,
		View: func(_ render.Frame) {
			ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Draw(func(painter *ui.Painter, _ ui.Rect) {
				painter.Transform(ui.Translation(float32(w)*0.5, float32(h)*0.5), func() {
					tmp.paintReactiveNode(painter, n, scale, 1.0, 1.0)
				})
			})
		},
	}
	img, err := render.Still(comp, 0, render.Options{})
	if err != nil {
		return nil
	}
	return img
}

func paintPrecompNode(painter *ui.Painter, n *ReactiveNode, scale float32, alpha float64) {
	bm := n.PrecompBitmap
	if bm == nil {
		return
	}
	bw, bh := bm.Size()
	if bw <= 0 || bh <= 0 {
		return
	}
	dst := ui.Rect{X: -float32(bw) * 0.5, Y: -float32(bh) * 0.5, W: float32(bw), H: float32(bh)}
	painter.ImageRegion(bm, ui.Rect{W: float32(bw), H: float32(bh)}, dst, ui.ImageOptions{
		Tint: mygostyle.RGBA(255, 255, 255, float32(clamp01(alpha))),
	})
}

func applyBloomRGBA(dst *image.RGBA, strength, threshold float64, radius int) {
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	bright := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i+3 < len(dst.Pix); i += 4 {
		r := float64(dst.Pix[i]) / 255
		g := float64(dst.Pix[i+1]) / 255
		bl := float64(dst.Pix[i+2]) / 255
		lum := 0.2126*r + 0.7152*g + 0.0722*bl
		if lum > threshold {
			f := (lum - threshold) / max(1e-4, 1-threshold)
			bright.Pix[i] = byte(clamp01(r*f) * 255)
			bright.Pix[i+1] = byte(clamp01(g*f) * 255)
			bright.Pix[i+2] = byte(clamp01(bl*f) * 255)
			bright.Pix[i+3] = dst.Pix[i+3]
		}
	}
	boxBlurRGBA(bright, radius)
	for i := 0; i+3 < len(dst.Pix); i += 4 {
		dst.Pix[i] = byte(min(255, int(float64(dst.Pix[i])+float64(bright.Pix[i])*strength)))
		dst.Pix[i+1] = byte(min(255, int(float64(dst.Pix[i+1])+float64(bright.Pix[i+1])*strength)))
		dst.Pix[i+2] = byte(min(255, int(float64(dst.Pix[i+2])+float64(bright.Pix[i+2])*strength)))
	}
}

func applyPaperRGBA(dst *image.RGBA, preset string, amount float64) {
	amt := amount
	if amt <= 0 {
		amt = 0.08
	}
	tr, tg, tb := 1.0, 0.985, 0.955 // warm default
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "cool", "cold":
		tr, tg, tb = 0.96, 0.98, 1.0
	case "kraft":
		tr, tg, tb = 0.98, 0.92, 0.82
	}
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	for y := range h {
		for x := range w {
			o := y*dst.Stride + x*4
			a := dst.Pix[o+3]
			if a == 0 {
				continue
			}
			n := fxHash2D(x, y) - 0.5
			grain := 1.0 + n*amt*2.0
			dst.Pix[o] = byte(clamp01(float64(dst.Pix[o])/255*tr*grain) * 255)
			dst.Pix[o+1] = byte(clamp01(float64(dst.Pix[o+1])/255*tg*grain) * 255)
			dst.Pix[o+2] = byte(clamp01(float64(dst.Pix[o+2])/255*tb*grain) * 255)
		}
	}
}

func applyGrainRGBA(dst *image.RGBA, amount float64) {
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	for y := range h {
		for x := range w {
			o := y*dst.Stride + x*4
			if dst.Pix[o+3] == 0 {
				continue
			}
			d := (fxHash2D(x*3+17, y*5+31) - 0.5) * amount * 255.0
			dst.Pix[o] = byte(max(0, min(255, int(float64(dst.Pix[o])+d))))
			dst.Pix[o+1] = byte(max(0, min(255, int(float64(dst.Pix[o+1])+d))))
			dst.Pix[o+2] = byte(max(0, min(255, int(float64(dst.Pix[o+2])+d))))
		}
	}
}

func applyVignetteRGBA(dst *image.RGBA, amount float64) {
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	cx, cy := float64(w)*0.5, float64(h)*0.5
	maxR := math.Hypot(cx, cy)
	if maxR <= 0 {
		return
	}
	for y := range h {
		dy := float64(y) - cy
		for x := range w {
			o := y*dst.Stride + x*4
			if dst.Pix[o+3] == 0 {
				continue
			}
			r := math.Hypot(float64(x)-cx, dy) / maxR
			f := clamp01(1.0 - amount*r*r)
			dst.Pix[o] = byte(float64(dst.Pix[o]) * f)
			dst.Pix[o+1] = byte(float64(dst.Pix[o+1]) * f)
			dst.Pix[o+2] = byte(float64(dst.Pix[o+2]) * f)
		}
	}
}

func applyMaskRGBA(dst, mask *image.RGBA, useLuma bool) {
	n := min(len(dst.Pix), len(mask.Pix))
	for i := 0; i+3 < n; i += 4 {
		var m float64
		if useLuma {
			m = (0.2126*float64(mask.Pix[i]) + 0.7152*float64(mask.Pix[i+1]) + 0.0722*float64(mask.Pix[i+2])) / 255.0
			m *= float64(mask.Pix[i+3]) / 255.0
		} else {
			m = float64(mask.Pix[i+3]) / 255.0
		}
		dst.Pix[i] = byte(float64(dst.Pix[i]) * m)
		dst.Pix[i+1] = byte(float64(dst.Pix[i+1]) * m)
		dst.Pix[i+2] = byte(float64(dst.Pix[i+2]) * m)
		dst.Pix[i+3] = byte(float64(dst.Pix[i+3]) * m)
	}
}

func fxHash2D(x, y int) float64 {
	u := uint32(x)*374761393 + uint32(y)*668265263
	u = (u ^ (u >> 13)) * 1274126177
	u ^= u >> 16
	return float64(u&0xFFFF) / 65535.0
}
