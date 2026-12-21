package design

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design/internal/kubai"
)

// IconSize represents one of VibeValley's 7 canonical icon sizes in DIPs.
type IconSize = float32

const (
	// IconViewBox is the canonical coordinate space (24x24) of all workbench icons.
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

	// minIconScreenStroke is the minimum rendered screen stroke width in DIPs for custom vector shapes.
	minIconScreenStroke float32 = 1.25
)

func effectiveIconStroke(baseStroke, scale, minimum float32) float32 {
	if baseStroke <= 0 || scale <= 0 {
		return baseStroke
	}
	if baseStroke*scale < minimum {
		return minimum / scale
	}
	return baseStroke
}

// IconLineCap selects how stroked custom file-icon subpaths end.
type IconLineCap uint8

const (
	LineCapButt IconLineCap = iota
	LineCapRound
	LineCapSquare
)

// IconLineJoin selects how stroked custom file-icon subpaths turn corners.
type IconLineJoin uint8

const (
	LineJoinMiter IconLineJoin = iota
	LineJoinRound
	LineJoinBevel
)

// IconShape defines one vector subpath inside a custom 24x24 file-icon glyph.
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

func strokedRoundIcon(d string, width float32) IconShape {
	return IconShape{D: d, Fill: false, Stroke: width, Cap: LineCapRound, Join: LineJoinRound}
}

// CompiledIcon holds lazily parsed *myui.Path objects for one custom file icon.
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

// IconVariant selects how a Kubai Line icon is painted.
type IconVariant = kubai.Variant

const (
	IconOutline   IconVariant = kubai.Outline
	IconLineDuo   IconVariant = kubai.LineDuo
	IconFill      IconVariant = kubai.Fill
	IconSolidTint IconVariant = kubai.SolidTint
)

// IconOptions configures rendering and hover motion for a Kubai Line icon.
type IconOptions struct {
	Size        float32
	Color       style.Color
	Light       style.Color
	FillColor   style.Color
	Variant     IconVariant
	StrokeWidth float64 // 0 uses optical stroke weight for Size
	Still       bool
	HoverGroup  *HoverGroup
}

// LayeredVariant selects the surface finish of a Kubai Layered 3D icon.
type LayeredVariant = kubai.LayeredVariant

const (
	LayeredColor LayeredVariant = kubai.LayeredColor
	LayeredSoft  LayeredVariant = kubai.LayeredSoft
)

// LayeredIconOptions configures rendering and hover motion for a Kubai Layered 3D icon.
type LayeredIconOptions struct {
	Color         style.Color
	Variant       LayeredVariant
	BadgeColor    style.Color
	SemanticBadge bool
	Still         bool
	Active        bool
	NoShadow      bool
	AmbientPeriod time.Duration
	HoverGroup    *HoverGroup
}

// HoverGroup couples an interactive parent element (button, nav rail slot, card)
// with one or more child icons so hovering anywhere on the parent triggers their
// Kubai hover micro-animation without signals, effects, or tree rebuilds.
type HoverGroup struct {
	hovered bool
	icons   []myui.Element
}

// NewHoverGroup creates an unattached HoverGroup.
func NewHoverGroup() *HoverGroup {
	return &HoverGroup{}
}

// Attach installs an OnHover handler on parent that drives repaint of all child
// icons registered with this group.
func (g *HoverGroup) Attach(parent myui.Element) myui.Element {
	if g == nil {
		return parent
	}
	return parent.OnHover(func(in bool) {
		if g.hovered == in {
			return
		}
		g.hovered = in
		for _, ic := range g.icons {
			if ic.Valid() {
				ic.Repaint()
			}
		}
	})
}

// Hovered reports whether the attached parent element is currently hovered.
func (g *HoverGroup) Hovered() bool {
	return g != nil && g.hovered
}

func (g *HoverGroup) register(el myui.Element) {
	if g != nil {
		g.icons = append(g.icons, el)
	}
}

// Icon renders a Kubai Line icon whose hover micro-animation activates whenever
// either the icon itself or the HoverGroup's parent is hovered.
func (g *HoverGroup) Icon(name string, size float32, color style.Color) myui.Element {
	return IconWithOptions(name, IconOptions{
		Size:       size,
		Color:      color,
		HoverGroup: g,
	})
}

// IconReactive renders a reactive Kubai Line icon coupled to this HoverGroup.
func (g *HoverGroup) IconReactive(nameFn func() string, size float32, colorFn func() style.Color) myui.Element {
	return iconReactiveWithHover(nameFn, size, colorFn, g)
}

// LayeredIcon renders a Kubai Layered 3D icon coupled to this HoverGroup.
func (g *HoverGroup) LayeredIcon(name string, size float32, opts LayeredIconOptions) myui.Element {
	opts.HoverGroup = g
	return LayeredIcon(name, size, opts)
}

// --- Registries & caches ---

var (
	iconRegistryOnce sync.Once
	lineIconIndex    map[string]*kubai.Icon
	layeredFamilies  map[string]*kubai.LayeredFamily

	restSVGMu    sync.Mutex
	restSVGCache = make(map[restSVGKey]*myui.SVG, 256)
)

const maxRestSVGCache = 1024

type restSVGKey struct {
	kubaiID     string
	variant     kubai.Variant
	strokeMilli int
	ink         uint32
	light       uint32
	fill        uint32
}

func colorKey(c style.Color) uint32 {
	return uint32(c.R)<<24 | uint32(c.G)<<16 | uint32(c.B)<<8 | uint32(c.A)
}

func initIconRegistry() {
	iconRegistryOnce.Do(func() {
		lineIconIndex = make(map[string]*kubai.Icon, len(kubaiLineBlobs))
		for id := range kubaiLineBlobs {
			lineIconIndex[id] = &kubai.Icon{}
		}
		layeredFamilies = make(map[string]*kubai.LayeredFamily, len(layeredFamilyBlobs))
		for famKey := range layeredFamilyBlobs {
			layeredFamilies[famKey] = &kubai.LayeredFamily{}
		}
	})
}

// opticalLineStroke returns a crisp Kubai Line stroke width optically tuned for icon size.
func opticalLineStroke(size float32) float64 {
	switch {
	case size <= 12:
		return 2.05
	case size <= 14:
		return 1.95
	case size <= 16:
		return 1.85
	case size <= 20:
		return 1.75
	default:
		return 1.65
	}
}

func resolveLineIcon(name string) (string, *kubai.Icon) {
	initIconRegistry()
	kubaiID, ok := iconKubaiLineID[name]
	if !ok {
		return "", nil
	}
	blob, ok := kubaiLineBlobs[kubaiID]
	if !ok {
		return "", nil
	}
	ic := lineIconIndex[kubaiID]
	return kubaiID, kubai.Load(ic, kubaiID, blob)
}

func resolveLayeredIcon(name string) *kubai.LayeredIcon {
	initIconRegistry()
	ref, ok := layeredIconRefs[name]
	if !ok {
		return nil
	}
	blob, ok := layeredFamilyBlobs[ref.familyKey]
	if !ok {
		return nil
	}
	fam := layeredFamilies[ref.familyKey]
	return fam.Icon(blob, ref.kubaiName)
}

func cachedRestLineSVG(kubaiID string, ic *kubai.Icon, variant kubai.Variant, strokeW float64, color, light, fill style.Color) *myui.SVG {
	key := restSVGKey{
		kubaiID:     kubaiID,
		variant:     variant,
		strokeMilli: int(math.Round(strokeW * 1000)),
		ink:         colorKey(color),
		light:       colorKey(light),
		fill:        colorKey(fill),
	}
	restSVGMu.Lock()
	if cached := restSVGCache[key]; cached != nil {
		restSVGMu.Unlock()
		return cached
	}
	restSVGMu.Unlock()

	paint := kubai.PaintFromColor(color, light, fill, style.Color{}, false, ic)
	svg := myui.MustParseSVG(ic.RestSVG(variant, strokeW, paint))

	restSVGMu.Lock()
	if len(restSVGCache) >= maxRestSVGCache {
		clear(restSVGCache)
	}
	restSVGCache[key] = svg
	restSVGMu.Unlock()
	return svg
}

// --- Catalog queries ---

// IconCount returns the total number of registered workbench icons (147).
func IconCount() int {
	return len(iconNames)
}

// AllIconNames returns a copy of all registered workbench icon names.
func AllIconNames() []string {
	out := make([]string, len(iconNames))
	copy(out, iconNames)
	return out
}

// HasIcon reports whether name is a registered workbench icon.
func HasIcon(name string) bool {
	_, ok := iconKubaiLineID[name]
	return ok
}

// AllLayeredIconNames returns a copy of all registered Kubai Layered 3D icon names.
func AllLayeredIconNames() []string {
	out := make([]string, len(layeredIconNames))
	copy(out, layeredIconNames)
	return out
}

// HasLayeredIcon reports whether name has a curated Kubai Layered 3D icon.
func HasLayeredIcon(name string) bool {
	_, ok := layeredIconRefs[name]
	return ok
}

// --- Direct Painter & Element APIs ---

// DrawIcon draws a registered 24x24 Kubai Line icon (rest pose) directly onto a mygo/ui Painter inside rect r.
func DrawIcon(p *myui.Painter, name string, r myui.Rect, color style.Color) bool {
	if r.W <= 0 || r.H <= 0 {
		return false
	}
	kubaiID, ic := resolveLineIcon(name)
	if ic == nil {
		return false
	}
	strokeW := opticalLineStroke(min(r.W, r.H))
	svg := cachedRestLineSVG(kubaiID, ic, kubai.Outline, strokeW, color, style.Color{}, style.Color{})
	p.Image(svg, r, myui.Contain)
	return true
}

// Icon renders a registered Kubai Line workbench icon as a GPU-painted mygo/ui Element
// with automatic semantic hover micro-animation (respecting ReduceMotion and zero idle cost).
func Icon(name string, size float32, color style.Color) myui.Element {
	return IconWithOptions(name, IconOptions{
		Size:  size,
		Color: color,
	})
}

// IconWithOptions renders a registered Kubai Line icon with configurable variant, stroke width,
// static override, or parent HoverGroup linkage.
func IconWithOptions(name string, opts IconOptions) myui.Element {
	size := opts.Size
	if size <= 0 {
		size = DefaultIconSize
	}
	strokeW := opts.StrokeWidth
	if strokeW <= 0 {
		strokeW = opticalLineStroke(size)
	}
	kubaiID, ic := resolveLineIcon(name)
	var player kubai.Player
	var paint kubai.Paint
	if ic != nil {
		paint = kubai.PaintFromColor(opts.Color, opts.Light, opts.FillColor, style.Color{}, false, ic)
	}

	el := myui.Box().BaseStyle(style.Width(size), style.Height(size), style.NoShrink(true))
	opts.HoverGroup.register(el)
	el.Draw(func(p *myui.Painter, r myui.Rect) {
		if ic == nil || r.W <= 0 || r.H <= 0 {
			return
		}
		hovered := false
		if !opts.Still {
			hovered = p.Hovered()
		}
		if !hovered && opts.HoverGroup != nil {
			hovered = opts.HoverGroup.Hovered()
		}
		reduce := p.ReduceMotion() || MotionDisabled()
		if !hovered && !player.Running() {
			player.Set(ic, opts.Variant, strokeW, false, reduce, p.Now())
			svg := cachedRestLineSVG(kubaiID, ic, opts.Variant, strokeW, opts.Color, opts.Light, opts.FillColor)
			p.Image(svg, r, myui.Contain)
			return
		}
		now := p.Now()
		player.Set(ic, opts.Variant, strokeW, hovered, reduce, now)
		if !player.Running() {
			svg := cachedRestLineSVG(kubaiID, ic, opts.Variant, strokeW, opts.Color, opts.Light, opts.FillColor)
			p.Image(svg, r, myui.Contain)
			return
		}
		raw, more := player.Frame(now, paint)
		if more {
			p.AnimationFrame()
		}
		p.Image(myui.MustParseSVG(raw), r, myui.Contain)
	})
	return el
}

// IconReactive renders a retained GPU-painted Kubai Line icon whose glyph name and/or color
// react to signals via myui.Effect + el.Repaint() while retaining hover micro-animation.
func IconReactive(nameFn func() string, size float32, colorFn func() style.Color) myui.Element {
	return iconReactiveWithHover(nameFn, size, colorFn, nil)
}

func iconReactiveWithHover(nameFn func() string, size float32, colorFn func() style.Color, hg *HoverGroup) myui.Element {
	if size <= 0 {
		size = DefaultIconSize
	}
	strokeW := opticalLineStroke(size)
	var curName string
	var curKubaiID string
	var curIcon *kubai.Icon
	var curColor style.Color
	var curPaint kubai.Paint
	var player kubai.Player

	el := myui.Box().BaseStyle(style.Width(size), style.Height(size), style.NoShrink(true))
	hg.register(el)
	el.Draw(func(p *myui.Painter, r myui.Rect) {
		if curIcon == nil || r.W <= 0 || r.H <= 0 {
			return
		}
		hovered := p.Hovered()
		if !hovered && hg != nil {
			hovered = hg.Hovered()
		}
		reduce := p.ReduceMotion() || MotionDisabled()
		if !hovered && !player.Running() {
			player.Set(curIcon, kubai.Outline, strokeW, false, reduce, p.Now())
			svg := cachedRestLineSVG(curKubaiID, curIcon, kubai.Outline, strokeW, curColor, style.Color{}, style.Color{})
			p.Image(svg, r, myui.Contain)
			return
		}
		now := p.Now()
		player.Set(curIcon, kubai.Outline, strokeW, hovered, reduce, now)
		if !player.Running() {
			svg := cachedRestLineSVG(curKubaiID, curIcon, kubai.Outline, strokeW, curColor, style.Color{}, style.Color{})
			p.Image(svg, r, myui.Contain)
			return
		}
		raw, more := player.Frame(now, curPaint)
		if more {
			p.AnimationFrame()
		}
		p.Image(myui.MustParseSVG(raw), r, myui.Contain)
	})
	myui.Effect(func() {
		if nameFn != nil {
			nextName := nameFn()
			if nextName != curName {
				curName = nextName
				curKubaiID, curIcon = resolveLineIcon(curName)
				player = kubai.Player{}
			}
		}
		if colorFn != nil {
			curColor = colorFn()
		}
		if curIcon != nil {
			curPaint = kubai.PaintFromColor(curColor, style.Color{}, style.Color{}, style.Color{}, false, curIcon)
		}
		el.Repaint()
	})
	return el
}

// LayeredIcon renders a curated Kubai Layered 3D icon with soft drop shadow and
// smooth 460ms hover motion. Falls back to Icon if name is not in the layered catalog.
func LayeredIcon(name string, size float32, opts LayeredIconOptions) myui.Element {
	if size <= 0 {
		size = IconSizeXL
	}
	ic := resolveLayeredIcon(name)
	if ic == nil {
		col := opts.Color
		if col == (style.Color{}) {
			col = kubai.LayeredDefaultColor
		}
		return IconWithOptions(name, IconOptions{
			Size:       size,
			Color:      col,
			Still:      opts.Still,
			HoverGroup: opts.HoverGroup,
		})
	}
	el := myui.Box().BaseStyle(style.Width(size), style.Height(size), style.NoShrink(true))
	opts.HoverGroup.register(el)
	var hoveredFn func() bool
	if opts.HoverGroup != nil {
		hoveredFn = opts.HoverGroup.Hovered
	}
	el.Draw(ic.DrawFunc(kubai.LayeredOptions{
		Size:          size,
		Color:         opts.Color,
		Variant:       opts.Variant,
		BadgeColor:    opts.BadgeColor,
		SemanticBadge: opts.SemanticBadge,
		Still:         opts.Still,
		Active:        opts.Active,
		NoShadow:      opts.NoShadow,
		AmbientPeriod: opts.AmbientPeriod,
		HoveredFn:     hoveredFn,
		ReduceFn:      MotionDisabled,
	}))
	return el
}

