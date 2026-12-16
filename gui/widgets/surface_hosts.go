package widgets

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/gui/design"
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
