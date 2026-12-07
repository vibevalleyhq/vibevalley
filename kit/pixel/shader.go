package pixel

import (
	"image"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// PixelStageShaderSrc is a cross-platform Go-syntax fragment shader compiled by
// mygo/ui/shader into Metal (macOS), Direct3D 11 (Windows), OpenGL (Linux), and CPU fallback.
// It performs aspect-cover crisp nearest-neighbor pixel sampling of the 480x270 Pixelcore
// canvas texture with pan/zoom, subtle mood warmth, and soft edge vignette.
const PixelStageShaderSrc = `package main

var Time float
var PanX float
var PanY float
var Zoom float
var Warmth float
var Vignette float

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	vw := max(rs.x, 1.0)
	vh := max(rs.y, 1.0)
	sz := image0Size()
	aw := max(sz.x, 1.0)
	ah := max(sz.y, 1.0)

	z := clamp(Zoom, 0.75, 2.5)
	coverScale := max(vw/aw, vh/ah) * z
	ax := (pos.x - vw*0.5)/coverScale + aw*0.5 - PanX
	ay := (pos.y - vh*0.5)/coverScale + ah*0.5 - PanY

	// Crisp nearest-neighbor art pixel lookup.
	px := clamp(floor(ax), 0.0, aw-1.0)
	py := clamp(floor(ay), 0.0, ah-1.0)
	c := image0At(vec2(px+0.5, py+0.5))

	// Subtle atmospheric warmth lift (dawn/dusk/night lantern ambiance).
	c.r = min(1.0, c.r*(1.0 + Warmth*0.06))
	c.g = min(1.0, c.g*(1.0 + Warmth*0.02))

	// Gentle vignette framing the floating island.
	uv := pos / vec2(vw, vh) - vec2(0.5, 0.5)
	vig := 1.0 - dot(uv, uv)*Vignette*0.35
	c.rgb *= clamp(vig, 0.72, 1.0)
	return vec4(c.rgb, 1.0)
}
`

// GrainGradientShaderSrc is a cross-platform Go-syntax mygo/ui/shader port of
// Grain.metal + Sizing.metal (replacing the macOS-only MSL shader for animated
// multi-stop grainy backdrops across Metal/D3D11/OpenGL/CPU).
const GrainGradientShaderSrc = `package main

var Time float
var Shape float
var Softness float
var Intensity float
var NoiseAmt float
var ColorBack vec4
var Color0 vec4
var Color1 vec4
var Color2 vec4
var Color3 vec4

func hash21(p vec2) float {
	p = fract(p*vec2(0.3183099, 0.3678794)) + 0.1
	p += dot(p, p+19.19)
	return fract(p.x * p.y)
}

func vnoise(st vec2) float {
	i := floor(st)
	f := fract(st)
	a := hash21(i)
	b := hash21(i + vec2(1.0, 0.0))
	c := hash21(i + vec2(0.0, 1.0))
	d := hash21(i + vec2(1.0, 1.0))
	u := f * f * (3.0 - 2.0*f)
	return mix(mix(a, b, u.x), mix(c, d, u.x), u.y)
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	uv := pos/max(rs, vec2(1.0, 1.0)) - vec2(0.5, 0.5)
	t := 0.1 * (Time + 7.0)
	s := 0.0

	if Shape < 1.5 {
		// Sine wave
		wave := cos(uv.x*2.5-4.0*t) * sin(uv.x*6.0+2.0*t) * (0.75 + 0.25*cos(6.0*t))
		s = 1.0 - smoothstep(-0.6, 0.6, uv.y*2.0+wave*0.35)
	} else if Shape < 2.5 {
		// Ripple
		dist := length(uv * 2.4)
		s = sin(pow(dist, 1.2)*5.0-3.0*t)*0.5 + 0.5
	} else if Shape < 3.5 {
		// Blob
		bt := t * 2.0
		f1 := vec2(0.28*sin(bt), 0.24*cos(0.6*bt+4.0))
		f2 := vec2(0.24*sin(-bt), 0.26*sin(1.6*bt))
		s = 0.5*pow(1.0-clamp(length(uv+f1), 0.0, 1.0), 4.0) +
			0.5*pow(1.0-clamp(length(uv+f2), 0.0, 1.0), 4.0)
		s = smoothstep(0.05, 0.85, s)
	} else {
		// Sphere
		p := uv * 2.2
		d := 1.0 - dot(p, p)
		nz := sqrt(max(d, 0.0))
		n := vec3(p.x, p.y, nz)
		lp := normalize(vec3(cos(1.5*t), 0.8, sin(1.25*t)))
		s = (0.5 + 0.5*dot(lp, n)) * step(0.0, d)
	}

	grain := vnoise(pos*0.35) - 0.5
	s = clamp(s+Intensity*0.4*grain+NoiseAmt*0.25*(hash21(pos)-0.5), 0.0, 1.0)

	soft := max(Softness, 0.02)
	m := s * 3.0
	g := Color0
	g = mix(g, Color1, smoothstep(0.5-0.5*soft, 0.5+0.5*soft, clamp(m, 0.0, 1.0)))
	g = mix(g, Color2, smoothstep(0.5-0.5*soft, 0.5+0.5*soft, clamp(m-1.0, 0.0, 1.0)))
	g = mix(g, Color3, smoothstep(0.5-0.5*soft, 0.5+0.5*soft, clamp(m-2.0, 0.0, 1.0)))

	outRGB := g.rgb*g.a + ColorBack.rgb*ColorBack.a*(1.0-g.a)
	outA := g.a + ColorBack.a*(1.0-g.a)
	return clamp(vec4(outRGB, outA), 0.0, 1.0)
}
`

// PaperTextureShaderSrc is a cross-platform Go-syntax mygo/ui/shader port of
// Paper.metal + Sizing.metal (tactile cardstock grain, fibers, folds, and directional lighting).
const PaperTextureShaderSrc = `package main

var Seed float
var Roughness float
var Fiber float
var Folds float
var Contrast float
var Angle float
var ColorFront vec4
var ColorBack vec4

func hash21(p vec2) float {
	p = fract(p*vec2(0.3183099, 0.3678794)) + 0.1
	p += dot(p, p+19.19)
	return fract(p.x * p.y)
}

func vnoise(st vec2) float {
	i := floor(st)
	f := fract(st)
	a := hash21(i)
	b := hash21(i + vec2(1.0, 0.0))
	c := hash21(i + vec2(0.0, 1.0))
	d := hash21(i + vec2(1.0, 1.0))
	u := f * f * (3.0 - 2.0*f)
	return mix(mix(a, b, u.x), mix(c, d, u.x), u.y)
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	uv := pos / max(rs, vec2(1.0, 1.0))
	rad := Angle * 3.14159265 / 180.0
	ldir := vec2(sin(rad), -cos(rad))

	p := pos * 0.25 + vec2(Seed*13.7, Seed*7.3)
	n0 := vnoise(p)
	n1 := vnoise(p*2.1 + vec2(3.1, 7.7))
	n2 := vnoise(p*4.3 + vec2(11.3, 2.9))
	rough := (n0*0.5 + n1*0.32 + n2*0.18 - 0.5) * Roughness

	// Anisotropic paper fiber streaks.
	fib := (vnoise(vec2(p.x*3.6, p.y*0.65)) - 0.5) * Fiber

	// Soft diagonal paper fold relief.
	foldCoord := dot(uv-vec2(0.5, 0.5), ldir) * 3.0
	foldCrease := abs(fract(foldCoord+0.5) - 0.5)
	foldShade := (smoothstep(0.0, 0.28, foldCrease) - 0.5) * Folds * 0.45

	shade := clamp(0.5 + (rough+fib+foldShade)*(0.7+Contrast), 0.0, 1.0)
	col := mix(ColorBack, ColorFront, shade)
	return vec4(col.rgb*col.a, col.a)
}
`

// CompiledShaders holds lazily compiled cross-platform mygo/ui/shader instances.
type CompiledShaders struct {
	PixelStage    *shader.Shader
	GrainGradient *shader.Shader
	PaperTexture  *shader.Shader

	uTime     shader.Uniform
	uPanX     shader.Uniform
	uPanY     shader.Uniform
	uZoom     shader.Uniform
	uWarmth   shader.Uniform
	uVignette shader.Uniform
}

var (
	shadersOnce     sync.Once
	shadersInstance *CompiledShaders
	shadersErr      error
)

// Shaders returns the singleton compiled cross-platform shaders for kit/pixel.
func Shaders() (*CompiledShaders, error) {
	shadersOnce.Do(func() {
		ps, err := shader.Compile(PixelStageShaderSrc)
		if err != nil {
			shadersErr = err
			return
		}
		gg, err := shader.Compile(GrainGradientShaderSrc)
		if err != nil {
			shadersErr = err
			return
		}
		pt, err := shader.Compile(PaperTextureShaderSrc)
		if err != nil {
			shadersErr = err
			return
		}
		shadersInstance = &CompiledShaders{
			PixelStage:    ps,
			GrainGradient: gg,
			PaperTexture:  pt,
			uTime:         ps.Uniform("Time"),
			uPanX:         ps.Uniform("PanX"),
			uPanY:         ps.Uniform("PanY"),
			uZoom:         ps.Uniform("Zoom"),
			uWarmth:       ps.Uniform("Warmth"),
			uVignette:     ps.Uniform("Vignette"),
		}
	})
	return shadersInstance, shadersErr
}

// CanvasSurface binds PixelRenderer to mygo/ui GPU rendering via a crisp pixelated
// offscreen bitmap, an optional ui.Canvas host, and the cross-platform PixelStage shader.
type CanvasSurface struct {
	Renderer *PixelRenderer
	Canvas   *ui.Canvas
	artRGBA  *image.RGBA
	bitmap   *ui.Bitmap
	values   *shader.Values
}

// NewCanvasSurface allocates a reusable Pixelcore GPU canvas surface.
func NewCanvasSurface() *CanvasSurface {
	return &CanvasSurface{
		Renderer: NewPixelRenderer(),
		Canvas:   ui.NewCanvas(ArtW, ArtH),
		artRGBA:  image.NewRGBA(image.Rect(0, 0, ArtW, ArtH)),
	}
}

// SyncTexture renders the 480x270 art frame (skipping identical frames) and uploads it
// to the pixelated *ui.Bitmap texture.
func (cs *CanvasSurface) SyncTexture(world *DioramaWorld) (*ui.Bitmap, bool) {
	var skipped bool
	cs.artRGBA, skipped = cs.Renderer.RenderArtRGBA(world, cs.artRGBA)
	if cs.bitmap == nil {
		cs.bitmap = ui.NewBitmap(cs.artRGBA).Pixelated()
	} else if !skipped {
		cs.bitmap.Update(cs.artRGBA)
	}
	return cs.bitmap, skipped
}

// Draw renders the Pixelcore courtyard into bounds on painter p using the compiled
// cross-platform mygo/ui/shader (falling back to crisp pixelated bitmap draw on error).
func (cs *CanvasSurface) Draw(p *ui.Painter, bounds ui.Rect, world *DioramaWorld) {
	if p == nil || world == nil || bounds.W <= 0 || bounds.H <= 0 {
		return
	}
	bmp, _ := cs.SyncTexture(world)
	if bmp == nil {
		return
	}

	sh, err := Shaders()
	if err != nil || sh == nil || sh.PixelStage == nil {
		p.Image(bmp, bounds, ui.Cover)
		return
	}
	if cs.values == nil {
		cs.values = sh.PixelStage.NewValues()
	}
	warmth := float32(0.0)
	switch world.TimeOfDay {
	case TimeDawn:
		warmth = 0.5
	case TimeDusk:
		warmth = 0.85
	case TimeNight:
		warmth = 0.35
	}
	cs.values.Float(sh.uTime, world.SimTime)
	cs.values.Float(sh.uPanX, world.CamPanX)
	cs.values.Float(sh.uPanY, world.CamPanY)
	cs.values.Float(sh.uZoom, world.CamZoom)
	cs.values.Float(sh.uWarmth, warmth)
	cs.values.Float(sh.uVignette, 0.30)

	sh.PixelStage.Draw(p, bounds, shader.Options{
		Values: cs.values,
		Images: [4]*ui.Bitmap{bmp},
	})
}

// Release frees GPU/CPU pixel buffers when the farm diorama pane hibernates.
func (cs *CanvasSurface) Release() int {
	if cs.bitmap != nil {
		cs.bitmap.ReleasePixels()
	}
	if cs.Renderer != nil {
		return cs.Renderer.ReleaseTransientTargets()
	}
	return 0
}
