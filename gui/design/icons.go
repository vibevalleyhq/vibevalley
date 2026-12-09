package design

import (
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// IconSize represents one of VibeValley's 7 canonical icon sizes in DIPs.
type IconSize = float32

const (
	// IconViewBox is the canonical coordinate space (24x24) of all 114 workbench icons.
	IconViewBox float32 = 24.0
	// DefaultIconSize is the default icon edge length in DIPs.
	DefaultIconSize IconSize = 16.0

	IconSize2XS IconSize = 10
	IconSizeXS  IconSize = 12
	IconSizeSM  IconSize = 14
	IconSizeMD  IconSize = 16
	IconSizeLG  IconSize = 20
	IconSizeXL  IconSize = 24
	IconSize2XL IconSize = 48

	// minIconScreenStroke is the minimum rendered screen stroke width in DIPs so small
	// stroked icons (10-16px) never collapse into sub-pixel hairlines.
	minIconScreenStroke float32 = 1.25
)

// effectiveIconStroke returns the viewBox-space stroke width that guarantees at least
// minIconScreenStroke DIPs on screen at the given viewBox-to-screen scale factor.
func effectiveIconStroke(baseStroke, scale float32) float32 {
	if baseStroke <= 0 || scale <= 0 {
		return baseStroke
	}
	if baseStroke*scale < minIconScreenStroke {
		return minIconScreenStroke / scale
	}
	return baseStroke
}

// IconLineCap selects how stroked icon subpaths end.
type IconLineCap uint8

const (
	LineCapButt IconLineCap = iota
	LineCapRound
	LineCapSquare
)

// IconLineJoin selects how stroked icon subpaths turn corners.
type IconLineJoin uint8

const (
	LineJoinMiter IconLineJoin = iota
	LineJoinRound
	LineJoinBevel
)

// IconShape defines one vector subpath inside a 24x24 workbench icon glyph.
type IconShape struct {
	D       string
	Fill    bool
	Stroke  float32
	Cap     IconLineCap
	Join    IconLineJoin
	EvenOdd bool
	Opacity float32 // 0 means 1.0 (full opacity)
}

func filledIcon(d string) IconShape {
	return IconShape{D: d, Fill: true, Cap: LineCapButt, Join: LineJoinMiter}
}

func filledEvenOddIcon(d string) IconShape {
	return IconShape{D: d, Fill: true, Cap: LineCapButt, Join: LineJoinMiter, EvenOdd: true}
}

func strokedRoundIcon(d string, width float32) IconShape {
	return IconShape{D: d, Fill: false, Stroke: width, Cap: LineCapRound, Join: LineJoinRound}
}

// CompiledIcon holds lazily parsed *myui.Path objects for one registered icon.
type CompiledIcon struct {
	Name   string
	Shapes []CompiledIconShape
}

// CompiledIconShape pairs a parsed *myui.Path with its paint metadata.
type CompiledIconShape struct {
	Path    *myui.Path
	Fill    bool
	Stroke  float32
	Opacity float32
}

type iconSlot struct {
	once     sync.Once
	compiled CompiledIcon
	err      error
}

var (
	iconIndexOnce sync.Once
	iconIndexMap  map[string]int
	iconSlots     []iconSlot
)

func initIconRegistry() {
	iconIndexOnce.Do(func() {
		iconIndexMap = make(map[string]int, len(iconNames))
		iconSlots = make([]iconSlot, len(iconNames))
		for i, name := range iconNames {
			iconIndexMap[name] = i
		}
	})
}

// IconCount returns the total number of registered workbench icons (114).
func IconCount() int {
	return len(iconNames)
}

// AllIconNames returns a copy of all 114 registered workbench icon names.
func AllIconNames() []string {
	out := make([]string, len(iconNames))
	copy(out, iconNames)
	return out
}

// HasIcon reports whether name is a registered icon.
func HasIcon(name string) bool {
	initIconRegistry()
	_, ok := iconIndexMap[name]
	return ok
}

// LookupIcon returns the raw shapes for a registered icon name.
func LookupIcon(name string) ([]IconShape, bool) {
	initIconRegistry()
	idx, ok := iconIndexMap[name]
	if !ok {
		return nil, false
	}
	return iconShapes[idx], true
}

// CompileIcon returns the lazily parsed *myui.Path vector representation for name.
func CompileIcon(name string) (*CompiledIcon, error) {
	initIconRegistry()
	idx, ok := iconIndexMap[name]
	if !ok {
		return nil, nil
	}
	slot := &iconSlots[idx]
	slot.once.Do(func() {
		raw := iconShapes[idx]
		compiled := make([]CompiledIconShape, 0, len(raw))
		for _, sh := range raw {
			p, err := myui.ParsePath(sh.D)
			if err != nil {
				slot.err = err
				return
			}
			if sh.EvenOdd {
				p.FillRule(myui.EvenOdd)
			} else {
				p.FillRule(myui.NonZero)
			}
			switch sh.Cap {
			case LineCapRound:
				p.Cap(myui.RoundCap)
			case LineCapSquare:
				p.Cap(myui.SquareCap)
			default:
				p.Cap(myui.ButtCap)
			}
			switch sh.Join {
			case LineJoinRound:
				p.Join(myui.RoundJoin)
			case LineJoinBevel:
				p.Join(myui.BevelJoin)
			default:
				p.Join(myui.MiterJoin)
			}
			compiled = append(compiled, CompiledIconShape{
				Path:    p,
				Fill:    sh.Fill,
				Stroke:  sh.Stroke,
				Opacity: sh.Opacity,
			})
		}
		slot.compiled = CompiledIcon{Name: name, Shapes: compiled}
	})
	if slot.err != nil {
		return nil, slot.err
	}
	return &slot.compiled, nil
}

// DrawIcon draws a registered 24x24 workbench icon directly onto a mygo/ui Painter inside rect r.
func DrawIcon(p *myui.Painter, name string, r myui.Rect, color style.Color) bool {
	compiled, err := CompileIcon(name)
	if err != nil || compiled == nil || r.W <= 0 || r.H <= 0 {
		return false
	}
	scaleX := r.W / IconViewBox
	scaleY := r.H / IconViewBox
	scale := scaleX
	if scaleY < scale {
		scale = scaleY
	}
	offsetX := r.X + (r.W-IconViewBox*scale)*0.5
	offsetY := r.Y + (r.H-IconViewBox*scale)*0.5

	xf := myui.Scaling(scale, scale).Then(myui.Translation(offsetX, offsetY))
	p.Transform(xf, func() {
		for _, sh := range compiled.Shapes {
			c := color
			if sh.Opacity > 0 && sh.Opacity < 1 {
				c = c.Alpha(sh.Opacity)
			}
			if sh.Fill {
				p.FillPath(sh.Path, c)
			}
			if sh.Stroke > 0 {
				p.StrokePath(sh.Path, effectiveIconStroke(sh.Stroke, scale), c)
			}
		}
	})
	return true
}

// Icon renders a registered workbench vector icon as a GPU-painted mygo/ui Element.
func Icon(name string, size float32, color style.Color) myui.Element {
	if size <= 0 {
		size = DefaultIconSize
	}
	return myui.Box().BaseStyle(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(p *myui.Painter, r myui.Rect) {
		DrawIcon(p, name, r, color)
	})
}

// IconReactive renders a retained GPU-painted icon whose glyph name and/or color react to signals
// via myui.Effect + el.Repaint() without tearing down or recreating any DOM element.
func IconReactive(nameFn func() string, size float32, colorFn func() style.Color) myui.Element {
	if size <= 0 {
		size = DefaultIconSize
	}
	var curName string
	var curColor style.Color
	el := myui.Box().BaseStyle(style.Width(size), style.Height(size), style.NoShrink(true))
	el.Draw(func(p *myui.Painter, r myui.Rect) {
		if curName != "" {
			DrawIcon(p, curName, r, curColor)
		}
	})
	myui.Effect(func() {
		if nameFn != nil {
			curName = nameFn()
		}
		if colorFn != nil {
			curColor = colorFn()
		}
		el.Repaint()
	})
	return el
}
