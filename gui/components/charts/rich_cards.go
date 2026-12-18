package charts

import (
	"fmt"
	"hash/maphash"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/pkg/canvas"
	"vibevalley.dev/vibevalley/pkg/chart"
	"vibevalley.dev/vibevalley/pkg/pele"
)

type diagramCacheKey struct {
	h1    uint64
	h2    uint64
	n     int
	dark  bool
	width int
}

var (
	diagramSeedA = maphash.MakeSeed()
	diagramSeedB = maphash.MakeSeed()
	diagramMu    sync.RWMutex
	diagramCache = make(map[diagramCacheKey]*pele.RenderResult, 64)
)

func cachedPeleRender(source string, dark bool, width float32) (*pele.RenderResult, *pele.PeleError) {
	maxW := int(max(width, 160))
	key := diagramCacheKey{
		h1:    maphash.String(diagramSeedA, source),
		h2:    maphash.String(diagramSeedB, source),
		n:     len(source),
		dark:  dark,
		width: maxW,
	}
	diagramMu.RLock()
	if res, ok := diagramCache[key]; ok {
		diagramMu.RUnlock()
		return res, nil
	}
	diagramMu.RUnlock()

	mode := pele.ThemeModeLight()
	if dark {
		mode = pele.ThemeModeDark()
	}
	maxWF := float64(maxW)
	res, perr := pele.Render(source, pele.RenderOptions{
		ThemeMode: mode,
		MaxWidth:  &maxWF,
	})
	if perr != nil || res == nil || res.SVG == "" {
		return res, perr
	}
	diagramMu.Lock()
	if len(diagramCache) >= 128 {
		clear(diagramCache)
	}
	diagramCache[key] = res
	diagramMu.Unlock()
	return res, nil
}

// RenderChartJSONCard renders a pkg/chart JSON specification into a bordered SVG card with optional title.
func RenderChartJSONCard(p design.Palette, specJSON, title string, width float32) myui.Element {
	opts := chart.LightRenderOptions()
	if p.Dark {
		opts = chart.DarkRenderOptions()
	}
	rendered, err := chart.RenderJSON(specJSON, &opts)
	if err != nil || rendered == nil || rendered.SVG == "" {
		msg := "Chart render error"
		if err != nil {
			msg = err.Error()
		}
		return myui.Column().Style(style.Gap(4)).Children(func() {
			design.Text(msg, design.RoleMuted, p, style.TextColor(p.Berry))
		})
	}
	w := float32(rendered.Width)
	h := float32(rendered.Height)
	if w <= 0 {
		w = width
	}
	if h <= 0 {
		h = 220
	}
	if w > width && width > 60 {
		scale := width / w
		w = width
		h *= scale
	}
	return myui.Column().Style(style.Gap(4)).Children(func() {
		if title != "" {
			design.Text(title, design.RoleHeading, p)
		}
		widgets.SVGCard(p, rendered.SVG, w, h, "Chart")
	})
}

// DiagramCard renders a Mermaid diagram via pkg/pele with LRU caching and direct GPU painting.
func DiagramCard(p design.Palette, source string, width float32, onPress func(source string)) myui.Element {
	res, perr := cachedPeleRender(source, p.Dark, width)
	if perr != nil || res == nil || res.SVG == "" {
		msg := "Diagram render error"
		if perr != nil {
			msg = perr.Message
		}
		return design.Text(msg, design.RoleMuted, p, style.TextColor(p.Berry))
	}
	w := float32(res.Width)
	h := float32(res.Height)
	if w <= 0 {
		w = width
	}
	if h <= 0 {
		h = 180
	}
	if w > width && width > 60 {
		scale := width / w
		w = width
		h *= scale
	}
	attrs := []style.Attr{
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Background(p.Page),
		style.Padding(6),
	}
	if onPress != nil {
		attrs = append(attrs, style.Cursor(style.CursorPointer))
	}
	box := myui.Box().Style(attrs...)
	if onPress != nil {
		src := source
		box = box.OnClick(func() {
			onPress(src)
		})
	}
	return box.Children(func() {
		// Pre-warm cached Scene once and paint directly onto GPU Painter without SVG XML round-tripping.
		_ = res.Scene()
		myui.Box().
			Style(style.Width(style.Px(w)), style.Height(style.Px(h))).
			Draw(func(painter *myui.Painter, bounds myui.Rect) {
				res.Paint(painter, bounds, pele.PaintOptions{})
			})
	})
}

// CanvasCard renders a JSON Canvas / unified board specification into an SVGCard.
func CanvasCard(p design.Palette, boardJSON string, width float32) myui.Element {
	doc, err := canvas.ParseAnyBoardJSON([]byte(boardJSON))
	if err != nil {
		return design.Text(fmt.Sprintf("Canvas error: %v", err), design.RoleMuted, p, style.TextColor(p.Berry))
	}
	svg := canvas.ExportSVG(&doc, p.Dark)
	return widgets.SVGCard(p, svg, width, 240, "Canvas")
}
