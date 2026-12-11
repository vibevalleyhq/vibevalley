package motion

import (
	"math"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
