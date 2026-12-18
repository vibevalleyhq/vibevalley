package widgets

import (
	"fmt"
	"hash/maphash"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/canvas"
	"vibevalley.dev/vibevalley/pkg/chart"
	"vibevalley.dev/vibevalley/pkg/pele"
)

// HostKind identifies which visualization/graphics engine is hosted in a HostSurface.
type HostKind uint8

const (
	HostWhiteboard HostKind = iota
	HostChart
	HostMotion
	HostPixel
)

// CameraState holds interactive 2D pan/zoom viewport coordinates in DIPs.
type CameraState struct {
	PanX     float32
	PanY     float32
	Zoom     float32
	MinZoom  float32
	MaxZoom  float32
	dragging bool
	lastX    float32
	lastY    float32
}

// DefaultCameraState returns an identity camera (zoom=1, bounds 0.1..8.0).
func DefaultCameraState() CameraState {
	return CameraState{
		Zoom:    1.0,
		MinZoom: 0.1,
		MaxZoom: 8.0,
	}
}

// ClampZoom enforces [MinZoom, MaxZoom] with sensible defaults.
func (cam *CameraState) ClampZoom() {
	minZ := cam.MinZoom
	if minZ <= 0 {
		minZ = 0.1
	}
	maxZ := cam.MaxZoom
	if maxZ <= minZ {
		maxZ = 8.0
	}
	if cam.Zoom <= 0 {
		cam.Zoom = 1.0
	}
	if cam.Zoom < minZ {
		cam.Zoom = minZ
	}
	if cam.Zoom > maxZ {
		cam.Zoom = maxZ
	}
}

// ScreenToWorld maps element-local DIPs into world coordinates under the current camera.
func (cam CameraState) ScreenToWorld(x, y float32) (float32, float32) {
	z := cam.Zoom
	if z <= 0 {
		z = 1.0
	}
	return (x - cam.PanX) / z, (y - cam.PanY) / z
}

// WorldToScreen maps world coordinates into element-local DIPs.
func (cam CameraState) WorldToScreen(wx, wy float32) (float32, float32) {
	z := cam.Zoom
	if z <= 0 {
		z = 1.0
	}
	return wx*z + cam.PanX, wy*z + cam.PanY
}

// ZoomAt adjusts zoom by factor while keeping the world point under (screenX, screenY) stationary.
func (cam *CameraState) ZoomAt(screenX, screenY, factor float32) {
	if factor <= 0 {
		return
	}
	wx, wy := cam.ScreenToWorld(screenX, screenY)
	cam.Zoom *= factor
	cam.ClampZoom()
	cam.PanX = screenX - wx*cam.Zoom
	cam.PanY = screenY - wy*cam.Zoom
}

// Reset restores identity pan and zoom.
func (cam *CameraState) Reset() {
	cam.PanX = 0
	cam.PanY = 0
	cam.Zoom = 1.0
}

// PainterDrawFunc draws a hosted engine directly onto a mygo/ui Painter inside viewport r.
type PainterDrawFunc func(p *myui.Painter, viewport myui.Rect, camera CameraState)

// CanvasHostOptions configures a direct GPU Painter host surface (Whiteboard, Chart, Motion).
type CanvasHostOptions struct {
	Label          string
	Kind           HostKind
	Camera         *CameraState
	EnablePanZoom  bool
	OnCameraChange func()
	Animate        bool
	TargetFPS      float32
	Background     style.Color
	Draw           PainterDrawFunc
	OnPointer      func(ev myui.PointerEvent, worldX, worldY float32)
	OverlayHUD     func()
}

// CanvasHost renders an interactive GPU surface hosting whiteboard, chart, or motion engines.
func CanvasHost(p design.Palette, opts CanvasHostOptions) myui.Element {
	cam := opts.Camera
	if cam == nil {
		def := DefaultCameraState()
		cam = &def
	}
	cam.ClampZoom()
	bg := opts.Background
	if bg.A == 0 {
		bg = p.Page
	}
	label := opts.Label
	if label == "" {
		label = hostKindLabel(opts.Kind)
	}

	return myui.Box().
		Label(label).
		Focusable().
		Style(
			style.Grow(1),
			style.Overflow(style.Clip),
			style.Background(bg),
		).
		OnScroll(func(ev myui.ScrollEvent) bool {
			if !opts.EnablePanZoom && opts.OnCameraChange == nil {
				return false
			}
			if opts.OnCameraChange != nil {
				defer opts.OnCameraChange()
			}
			if ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0 {
				factor := float32(1.0) - ev.DY*0.005
				if factor < 0.5 {
					factor = 0.5
				} else if factor > 2.0 {
					factor = 2.0
				}
				cam.ZoomAt(ev.X, ev.Y, factor)
				return true
			}
			cam.PanX -= ev.DX
			cam.PanY -= ev.DY
			return true
		}).
		OnPointer(func(ev myui.PointerEvent) {
			wx, wy := cam.ScreenToWorld(ev.X, ev.Y)
			if opts.OnPointer != nil {
				opts.OnPointer(ev, wx, wy)
			}
			if !opts.EnablePanZoom {
				return
			}
			switch ev.Kind {
			case myui.PointerPress:
				if ev.Button == 1 || ev.Button == 2 {
					cam.dragging = true
					cam.lastX, cam.lastY = ev.X, ev.Y
				}
			case myui.PointerMove:
				if cam.dragging {
					cam.PanX += ev.X - cam.lastX
					cam.PanY += ev.Y - cam.lastY
					cam.lastX, cam.lastY = ev.X, ev.Y
				}
			case myui.PointerRelease, myui.PointerCancel:
				cam.dragging = false
			}
		}).
		Draw(func(painter *myui.Painter, r myui.Rect) {
			painter.Fill(r, bg, 0)
			if opts.Draw != nil {
				painter.Clip(r, 0, func() {
					opts.Draw(painter, r, *cam)
				})
			}
			if opts.Animate && !design.MotionDisabled() {
				if opts.TargetFPS > 0 {
					painter.AnimationFrameRate(opts.TargetFPS)
				} else {
					painter.AnimationFrame()
				}
			}
		}).
		Children(func() {
			if opts.OverlayHUD != nil {
				opts.OverlayHUD()
			}
		})
}

// WhiteboardHost mounts an infinite whiteboard renderer with pan/zoom enabled by default.
func WhiteboardHost(p design.Palette, cam *CameraState, draw PainterDrawFunc, hud func()) myui.Element {
	return CanvasHost(p, CanvasHostOptions{
		Label:         "whiteboard-host",
		Kind:          HostWhiteboard,
		Camera:        cam,
		EnablePanZoom: true,
		Draw:          draw,
		OverlayHUD:    hud,
	})
}

// ChartHost mounts an interactive chart renderer directly on mygo/ui Painter.
func ChartHost(p design.Palette, draw PainterDrawFunc, onPointer func(ev myui.PointerEvent, wx, wy float32)) myui.Element {
	return CanvasHost(p, CanvasHostOptions{
		Label:     "chart-host",
		Kind:      HostChart,
		Draw:      draw,
		OnPointer: onPointer,
	})
}

// MotionHost mounts a Motion motion stage renderer respecting VIBEVALLEY_NO_ANIMATION=1.
func MotionHost(p design.Palette, animate bool, draw PainterDrawFunc) myui.Element {
	return MotionHostFPS(p, animate, 0, draw)
}

// MotionHostFPS mounts a Motion motion stage renderer locked to targetFPS (e.g. 60Hz on ProMotion).
func MotionHostFPS(p design.Palette, animate bool, targetFPS float32, draw PainterDrawFunc) myui.Element {
	return CanvasHost(p, CanvasHostOptions{
		Label:     "motion-host",
		Kind:      HostMotion,
		Animate:   animate,
		TargetFPS: targetFPS,
		Draw:      draw,
	})
}

// PixelHostState holds an offscreen mygo/ui Canvas for crisp pixel-art rendering + optional post-shader.
type PixelHostState struct {
	Canvas *myui.Canvas
	Dirty  bool
}

// NewPixelHostState creates an offscreen pixel surface at logical pixel dimensions (w, h).
func NewPixelHostState(w, h int) *PixelHostState {
	if w <= 0 {
		w = 320
	}
	if h <= 0 {
		h = 180
	}
	return &PixelHostState{
		Canvas: myui.NewCanvas(w, h),
		Dirty:  true,
	}
}

// PixelHostOptions configures the Pixelcore pixel-art + shader host surface.
type PixelHostOptions struct {
	State           *PixelHostState
	Animate         bool
	TargetFPS       float32
	RenderOffscreen func(cp *myui.Painter)
	Shader          *shader.Shader
	ShaderOptions   func(p *myui.Painter, canvasBmp *myui.Bitmap) shader.Options
}

// PixelHost renders a crisp pixelated offscreen ui.Canvas with optional cross-platform ui/shader
// lighting/water/bloom post-processing and zero idle CPU when animations are paused or disabled.
func PixelHost(p design.Palette, opts PixelHostOptions) myui.Element {
	st := opts.State
	if st == nil {
		st = NewPixelHostState(320, 180)
	}
	return myui.Box().
		Label("pixel-host").
		Style(style.Grow(1), style.Overflow(style.Clip), style.Background(p.Page)).
		Draw(func(painter *myui.Painter, r myui.Rect) {
			if st.Canvas != nil && opts.RenderOffscreen != nil && (st.Dirty || (opts.Animate && !design.MotionDisabled())) {
				st.Canvas.Draw(painter, opts.RenderOffscreen)
				st.Dirty = false
			}
			bmp := st.Canvas.Bitmap().Pixelated()
			if opts.Shader != nil {
				var shOpts shader.Options
				if opts.ShaderOptions != nil {
					shOpts = opts.ShaderOptions(painter, bmp)
				} else {
					shOpts = shader.Options{Images: [4]*myui.Bitmap{bmp}}
				}
				opts.Shader.Draw(painter, r, shOpts)
			} else {
				painter.Image(bmp, r, myui.Contain)
			}
			if opts.Animate && !design.MotionDisabled() {
				if opts.TargetFPS > 0 {
					painter.AnimationFrameRate(opts.TargetFPS)
				} else {
					painter.AnimationFrame()
				}
			}
		})
}

func hostKindLabel(k HostKind) string {
	switch k {
	case HostWhiteboard:
		return "whiteboard-host"
	case HostChart:
		return "chart-host"
	case HostMotion:
		return "motion-host"
	case HostPixel:
		return "pixel-host"
	default:
		return "canvas-host"
	}
}

// PapertrailsMarkdownOptions returns MyGo's official markdown.View options styled
// with VibeValley's Papertrails typography and semantic palette tokens.
func PapertrailsMarkdownOptions(p design.Palette) *mymd.Options {
	return &mymd.Options{
		Theme: &mymd.Theme{
			FontSize:            13.5,
			Font:                design.DefaultTypography.Sans,
			CodeFont:            design.DefaultTypography.Mono,
			LineHeight:          1.55,
			CodeLineHeight:      1.4,
			Text:                p.Ink,
			Muted:               p.Muted,
			Link:                p.Accent,
			Strong:              p.Ink,
			Code:                p.Ink,
			CodeBackground:      p.CodeBg,
			CodeBlockBackground: p.CodeBg,
			CodeBlockBorder:     p.Line,
			QuoteBar:            p.LineStrong,
			QuoteText:           p.Muted,
			Rule:                p.Line,
			TableBorder:         p.Line,
			TableHeader:         p.Side,
			Checkbox:            p.Accent,
		},
	}
}

// ViewerMode selects how ViewerSurface displays its content.
type ViewerMode uint8

const (
	ViewerSource ViewerMode = iota
	ViewerDiff
	ViewerMarkdown
)

// ViewerSurfaceState holds reactive view-mode and search filter signals for ViewerSurface.
type ViewerSurfaceState struct {
	Mode        *myui.Signal[ViewerMode]
	SearchQuery *myui.Signal[string]
	ShowSearch  *myui.Signal[bool]
	Scroll      *myui.ScrollState
}

// NewViewerSurfaceState initializes reactive signals for ViewerSurface.
func NewViewerSurfaceState(initial ViewerMode) *ViewerSurfaceState {
	return &ViewerSurfaceState{
		Mode:        myui.NewSignal(initial),
		SearchQuery: myui.NewSignal(""),
		ShowSearch:  myui.NewSignal(false),
		Scroll:      myui.NewScrollState(),
	}
}

// ViewerSurfaceOptions configures the File / Diff / Markdown viewer surface.
type ViewerSurfaceOptions struct {
	FilePath    string
	Language    string
	Content     string
	OldContent  string
	DiffLines   []DiffLine
	Highlight   LineHighlighter
	LayoutCache *design.LayoutCache
	Width       float32
	OnCopy      func(text string)
	OnClose     func()
}

// ViewerSurface renders a unified File / Diff / Markdown viewer pane with header toolbar,
// reactive mode toggles, search bar, and scrollable GPU body.
func ViewerSurface(p design.Palette, state *ViewerSurfaceState, opts ViewerSurfaceOptions) myui.Element {
	if state == nil {
		state = NewViewerSurfaceState(ViewerSource)
	}
	width := opts.Width
	if width <= 0 {
		width = 680
	}

	return myui.Column().
		Label("viewer-surface").
		Style(
			style.Grow(1),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(design.DefaultRadii.MD),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Header chrome
			myui.Row().Style(
				style.Height(36),
				style.PaddingX(10),
				style.Gap(8),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Background(p.Side),
			).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					design.FileIcon(opts.FilePath, false, false, 14, p)
					title := opts.FilePath
					if title == "" {
						title = "Untitled"
					}
					myui.Text(title).Style(
						style.Font(design.DefaultTypography.Mono),
						style.FontSize(design.DefaultTypography.SizeXS.Size),
						style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					if opts.Language != "" {
						design.Tag(opts.Language, design.TagToneNeutral, p)
					}
				})
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					design.IconToggleButton("file", 13, "Source view", false, p).OnClick(func() {
						state.Mode.Set(ViewerSource)
					})
					if opts.OldContent != "" || len(opts.DiffLines) > 0 {
						design.IconToggleButton("diff", 13, "Diff view", false, p).OnClick(func() {
							state.Mode.Set(ViewerDiff)
						})
					}
					if opts.Language == "markdown" || opts.Language == "md" || state.Mode.Peek() == ViewerMarkdown {
						design.IconToggleButton("notes", 13, "Markdown preview", false, p).OnClick(func() {
							state.Mode.Set(ViewerMarkdown)
						})
					}
					design.IconButton("search", "Find in file", false, p).OnClick(func() {
						state.ShowSearch.Set(!state.ShowSearch.Get())
					})
					if opts.OnCopy != nil {
						design.IconButton("copy", "Copy content", false, p).OnClick(func() {
							opts.OnCopy(opts.Content)
						})
					}
					if opts.OnClose != nil {
						design.IconButton("close", "Close viewer", false, p).OnClick(opts.OnClose)
					}
				})
			})
			design.Divider(p)

			myui.Show(state.ShowSearch, func() {
				myui.Box().Style(style.PaddingX(10), style.PaddingY(6), style.Background(p.Side)).Children(func() {
					design.SearchField(state.SearchQuery, "Filter / find...", p)
				})
				design.Divider(p)
			})

			sv := design.ScrollContainer(p, func() {
				myui.Box().Style(style.Padding(12)).Children(func() {
					myui.Dynamic(func() {
						switch state.Mode.Get() {
						case ViewerDiff:
							lines := opts.DiffLines
							if lines == nil {
								lines = ComputeLineDiff(opts.OldContent, opts.Content)
							}
							DiffView(p, DiffViewOptions{Lines: lines, ContextLines: 3})
						case ViewerMarkdown:
							mymd.View(opts.Content, PapertrailsMarkdownOptions(p)).Style(
								style.Width(style.Percent(100)),
								style.MaxWidth(max(float32(200), width-24)),
							)
						default:
							CodeBlock(p, CodeBlockOptions{
								Language:        opts.Language,
								Code:            opts.Content,
								Highlight:       opts.Highlight,
								ShowLineNumbers: true,
								OnCopy:          opts.OnCopy,
							})
						}
					})
				})
			})
			if state.Scroll != nil {
				sv.TrackScroll(state.Scroll)
			}
			sv.Style(style.Grow(1))
		})
}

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

// SVGCard renders an inline SVG markup string inside a bordered card, falling back to fallbackLabel on parse error.
func SVGCard(p design.Palette, svgMarkup string, width, height float32, fallbackLabel string) myui.Element {
	w := max(width, 60)
	h := max(height, 40)
	if parsed, err := myui.ParseSVG([]byte(svgMarkup)); err == nil && parsed != nil {
		return myui.Box().Style(
			style.Radius(design.DefaultRadii.MD),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Background(p.Page),
			style.Padding(4),
		).Children(func() {
			myui.Image(parsed).Style(style.Width(w), style.Height(h))
		})
	}
	return myui.Box().Style(
		style.PaddingX(10),
		style.PaddingY(8),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Background(p.Side),
	).Children(func() {
		design.Text(fallbackLabel, design.RoleMuted, p)
	})
}

// ChartCard renders a pkg/chart JSON specification into a bordered SVG card with optional title.
func ChartCard(p design.Palette, specJSON, title string, width float32) myui.Element {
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
		SVGCard(p, rendered.SVG, w, h, "Chart")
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
	return SVGCard(p, svg, width, 240, "Canvas")
}

// FormatCleanNumber formats a float64 without trailing fractional zeroes.
func FormatCleanNumber(n float64) string {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return "0"
	}
	if n == math.Trunc(n) && math.Abs(n) < 1e15 {
		return strconv.FormatInt(int64(n), 10)
	}
	s := strconv.FormatFloat(n, 'f', 4, 64)
	s = strings.TrimRight(s, "0")
	return strings.TrimRight(s, ".")
}

// DataTableOptions configures a VibeValley-styled virtualized data table.
type DataTableOptions[T any, K comparable] struct {
	Items       []T
	Key         func(T) K
	Columns     []myui.TableColumn
	Selected    *myui.Signal[K]
	ScrollState *myui.ScrollState
	EmptyText   string
	RenderCell  func(item T, col int)
}

// DataTable renders a virtualized resizable/sortable table built on mygo/ui's Table.
func DataTable[T any, K comparable](p design.Palette, opts DataTableOptions[T, K]) myui.Element {
	if len(opts.Items) == 0 {
		msg := opts.EmptyText
		if msg == "" {
			msg = "No rows"
		}
		return myui.Column().Style(
			style.Grow(1),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(design.DefaultRadii.MD),
			style.Padding(24),
			style.Align(style.Center),
			style.Justify(style.Center),
		).Children(func() {
			design.Text(msg, design.RoleMuted, p, style.TextColor(p.Faint))
		})
	}
	el := myui.Table(opts.Items, opts.Key, opts.Columns, func(item T, col int) {
		if opts.RenderCell != nil {
			opts.RenderCell(item, col)
		}
	})
	if opts.Selected != nil {
		el.Select(opts.Selected)
	}
	if opts.ScrollState != nil {
		el.Element.TrackScroll(opts.ScrollState)
	}
	return el.Style(
		style.Grow(1),
		style.MinHeight(0),
		style.MinWidth(0),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(design.DefaultRadii.MD),
	).Element
}

// TreeItemNode represents one node in a virtualized/collapsible tree view.
type TreeItemNode struct {
	ID       string
	Label    string
	Icon     string
	Badge    string
	Children []TreeItemNode
}

// TreeView renders a virtualized collapsible keyboard-navigable tree styled with VibeValley's palette.
func TreeView(p design.Palette, roots []TreeItemNode, selected *myui.Signal[string], onSelect func(id string)) myui.Element {
	el := myui.Tree(
		roots,
		func(n TreeItemNode) string { return n.ID },
		func(n TreeItemNode) []TreeItemNode { return n.Children },
		func(n TreeItemNode, r myui.TreeRow) {
			row := myui.Row().Label(n.Label).Style(style.Gap(6), style.MinWidth(0), style.Align(style.Center)).Children(func() {
				if n.Icon != "" {
					design.Icon(n.Icon, 14, p.Muted)
				}
				design.Text(n.Label, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				if n.Badge != "" {
					design.Tag(n.Badge, design.TagToneNeutral, p)
				}
			})
			id := n.ID
			row.OnClick(func() {
				if r.HasChildren() {
					r.Toggle()
				}
				if onSelect != nil {
					if selected != nil {
						selected.Set(id)
					}
					onSelect(id)
				}
			})
		},
	)
	if selected != nil {
		el.Select(selected)
	}
	return el.Style(
		style.Grow(1),
		style.MinHeight(0),
		style.MinWidth(0),
		style.Background(p.Side),
		style.Padding(4),
		style.Radius(design.DefaultRadii.MD),
	).Element
}

// FileUploadItem describes one attached file in FileUpload.
type FileUploadItem struct {
	Name      string
	SizeLabel string
}

// FileUploadOptions configures a FileUpload dropzone card and file list.
type FileUploadOptions struct {
	Title       string
	Hint        string
	ButtonLabel string
	Files       []FileUploadItem
	OnPick      func()
	OnRemove    func(int)
}

// FileUpload renders a dropzone upload card with a pick trigger and attached file list.
func FileUpload(opts FileUploadOptions, p design.Palette) myui.Element {
	title := opts.Title
	if title == "" {
		title = "Drop files here"
	}
	btnLabel := opts.ButtonLabel
	if btnLabel == "" {
		btnLabel = "Choose files"
	}
	return myui.Column().Label("file-upload").Style(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Gap(8),
	).Children(func() {
		myui.Column().Style(
			style.Width(style.Percent(100)),
			style.Padding(16),
			style.Gap(6),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
		).Children(func() {
			design.Icon("upload", design.IconSizeLG, p.Muted)
			myui.Text(title).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeSM.Size),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			if opts.Hint != "" {
				myui.Text(opts.Hint).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(design.DefaultTypography.SizeXS.Size),
					style.TextColor(p.Muted),
					style.TextAlign(style.Center),
				)
			}
			pickBtn := design.Button(btnLabel, design.ButtonOptions{
				Tone:        design.ButtonSecondary,
				Size:        design.ControlSizeSM,
				LeadingIcon: "attach",
			}, p).Label("file-upload-pick")
			if opts.OnPick != nil {
				pickBtn.OnClick(opts.OnPick)
			}
		})

		if len(opts.Files) > 0 {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
				for idx, f := range opts.Files {
					i := idx
					file := f
					myui.Row().Style(
						style.Width(style.Percent(100)),
						style.Padding(6, 10),
						style.Gap(8),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.MD),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).Children(func() {
						design.Icon("file", design.IconSizeSM, p.Muted)
						myui.Text(file.Name).Style(
							style.Grow(1),
							style.MinWidth(0),
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(design.DefaultTypography.SizeXS.Size),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						if file.SizeLabel != "" {
							myui.Text(file.SizeLabel).Style(
								style.NoShrink(true),
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(design.DefaultTypography.Size2XS.Size),
								style.FontFeatures("tnum"),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						}
						if opts.OnRemove != nil {
							design.CloseButton("Remove file", p).Label(fmt.Sprintf("file-upload-remove-%d", i)).OnClick(func() {
								opts.OnRemove(i)
							})
						}
					})
				}
			})
		}
	})
}
