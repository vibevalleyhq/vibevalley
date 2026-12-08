package pixel

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"sync"
	"sync/atomic"
	"time"
	"weak"
)

// FrameStats holds per-frame timing and cache telemetry returned by PixelRenderer.
type FrameStats struct {
	RenderMS         float32
	StaticCached     bool
	SkippedRedundant bool
	Width            uint32
	Height           uint32
}

type staticCacheKey struct {
	tod TimeOfDay
	fp  uint64
}

type frameCacheKey struct {
	fp     uint64
	width  uint32
	height uint32
}

// PixelRenderer is the stateful Pixelcore renderer producing crisp nearest-neighbor
// BGRA8/RGBA8 frames and PNG snapshots.
type PixelRenderer struct {
	hasStaticKey           bool
	cachedStaticKey        staticCacheKey
	staticGBuf             *GBuffer
	frameGBuf              *GBuffer
	cachedLUT              [4]*PaletteLut
	moodConfigs            [4]MoodConfig
	lightScratch           *LightScratch
	lights                 []PointLight
	artRGB                 []byte
	hasLastFrame           bool
	lastFrameKey           frameCacheKey
	skippedRedundantFrames uint64
}

// NewPixelRenderer constructs a fresh PixelRenderer with pre-initialized mood configs.
func NewPixelRenderer() *PixelRenderer {
	return &PixelRenderer{
		staticGBuf: NewGBuffer(ArtW, ArtH),
		frameGBuf:  NewGBuffer(ArtW, ArtH),
		moodConfigs: [4]MoodConfig{
			MoodForTime(TimeDawn),
			MoodForTime(TimeNoon),
			MoodForTime(TimeDusk),
			MoodForTime(TimeNight),
		},
		lightScratch: NewLightScratch(),
		lights:       make([]PointLight, 0, 24),
		artRGB:       make([]byte, ArtW*ArtH*3),
	}
}

// SkippedRedundantFrames returns the count of frames short-circuited by identical fingerprint.
func (r *PixelRenderer) SkippedRedundantFrames() uint64 {
	return r.skippedRedundantFrames
}

// EstimatedTargetBytes returns estimated RAM held by cached pixel buffers and LUTs.
func (r *PixelRenderer) EstimatedTargetBytes() int {
	const singleGBufBytes = ArtW * ArtH * (4 + 4 + 4 + 4 + 1 + 1 + 1 + 1)
	total := 0
	if r.staticGBuf != nil {
		total += singleGBufBytes
	}
	if r.frameGBuf != nil {
		total += singleGBufBytes
	}
	for _, l := range r.cachedLUT {
		if l != nil {
			total += 32 * 32 * 32 * 3
		}
	}
	total += len(r.artRGB)
	return total
}

// ReleaseTransientTargets releases transient render buffers and drops cached static/frame keys
// when the diorama pane hibernates. Buffers are lazily re-allocated on the next render.
func (r *PixelRenderer) ReleaseTransientTargets() int {
	freed := r.EstimatedTargetBytes()
	r.staticGBuf = nil
	r.frameGBuf = nil
	r.cachedLUT = [4]*PaletteLut{}
	r.lightScratch = nil
	r.lights = nil
	r.artRGB = nil
	r.hasStaticKey = false
	r.hasLastFrame = false
	return freed
}

var (
	sharedMoodLUTs       [4]atomic.Pointer[PaletteLut]
	sharedMoodLUTStarted [4]atomic.Bool
)

// ensureLUT returns the mood index and the cached PaletteLut if ready, or triggers an
// asynchronous background build so the UI thread never blocks on BuildPaletteLut.
func (r *PixelRenderer) ensureLUT(tod TimeOfDay) (int, *PaletteLut) {
	idx := tod.Index()
	if lut := r.cachedLUT[idx]; lut != nil {
		return idx, lut
	}
	if lut := sharedMoodLUTs[idx].Load(); lut != nil {
		r.cachedLUT[idx] = lut
		return idx, lut
	}
	if sharedMoodLUTStarted[idx].CompareAndSwap(false, true) {
		mood := r.moodConfigs[idx]
		go func() { //ward:allow bare-go finite one-shot palette LUT precompute (at most 4 moods per process)
			built := mood.BuildPaletteLut(tod)
			sharedMoodLUTs[idx].Store(built)
		}()
	}
	return idx, nil
}

func (r *PixelRenderer) shadeArt(world *DioramaWorld) (staticCached bool) {
	if r.staticGBuf == nil {
		r.staticGBuf = NewGBuffer(ArtW, ArtH)
	}
	if r.frameGBuf == nil {
		r.frameGBuf = NewGBuffer(ArtW, ArtH)
	}
	if r.lightScratch == nil {
		r.lightScratch = NewLightScratch()
	}
	if len(r.artRGB) != ArtW*ArtH*3 {
		r.artRGB = make([]byte, ArtW*ArtH*3)
	}
	sKey := staticCacheKey{tod: world.TimeOfDay, fp: world.StaticLayoutFingerprint()}
	moodIdx, lut := r.ensureLUT(world.TimeOfDay)
	if r.hasStaticKey && r.cachedStaticKey == sKey {
		staticCached = true
	} else {
		BakeStaticCourtyard(r.staticGBuf, world, &r.moodConfigs[moodIdx])
		r.cachedStaticKey = sKey
		r.hasStaticKey = true
	}
	r.frameGBuf.CopyFrom(r.staticGBuf)
	r.lights = PaintDynamicLayer(r.frameGBuf, world, &r.moodConfigs[moodIdx], r.lights)
	r.artRGB = r.lightScratch.ShadeFrame(r.frameGBuf, &r.moodConfigs[moodIdx], lut, r.lights, r.artRGB)
	return staticCached
}

// RenderBGRA renders world at 480x270 internal pixel resolution, then upscales with crisp
// nearest-neighbor sampling into a BGRA8 byte slice of length width*height*4.
func (r *PixelRenderer) RenderBGRA(world *DioramaWorld, width, height uint32, outBGRA []byte) ([]byte, FrameStats, error) {
	if width == 0 || height == 0 {
		return outBGRA, FrameStats{}, &DioramaError{Kind: ErrInvalidViewport, Width: width, Height: height}
	}
	t0 := time.Now()
	fp := world.FrameFingerprint()
	needed := int(width) * int(height) * 4
	fKey := frameCacheKey{fp: fp, width: width, height: height}
	if r.hasLastFrame && r.lastFrameKey == fKey && len(outBGRA) == needed {
		r.skippedRedundantFrames++
		return outBGRA, FrameStats{
			RenderMS:         0.0,
			StaticCached:     true,
			SkippedRedundant: true,
			Width:            width,
			Height:           height,
		}, nil
	}

	staticCached := r.shadeArt(world)
	outBGRA = upscaleNearest(r.artRGB, ArtW, ArtH, int(width), int(height), world.CamPanX, world.CamPanY, world.CamZoom, true, outBGRA)
	r.lastFrameKey = fKey
	r.hasLastFrame = true
	return outBGRA, FrameStats{
		RenderMS:         float32(time.Since(t0).Seconds() * 1000.0),
		StaticCached:     staticCached,
		SkippedRedundant: false,
		Width:            width,
		Height:           height,
	}, nil
}

// RenderRGBA renders world directly into an *image.RGBA (size width x height).
func (r *PixelRenderer) RenderRGBA(world *DioramaWorld, width, height uint32, dst *image.RGBA) (*image.RGBA, FrameStats, error) {
	if width == 0 || height == 0 {
		return dst, FrameStats{}, &DioramaError{Kind: ErrInvalidViewport, Width: width, Height: height}
	}
	t0 := time.Now()
	fp := world.FrameFingerprint()
	fKey := frameCacheKey{fp: fp, width: width, height: height}
	if dst == nil || dst.Bounds().Dx() != int(width) || dst.Bounds().Dy() != int(height) {
		dst = image.NewRGBA(image.Rect(0, 0, int(width), int(height)))
	} else if r.hasLastFrame && r.lastFrameKey == fKey {
		r.skippedRedundantFrames++
		return dst, FrameStats{
			RenderMS:         0.0,
			StaticCached:     true,
			SkippedRedundant: true,
			Width:            width,
			Height:           height,
		}, nil
	}

	staticCached := r.shadeArt(world)
	upscaleNearest(r.artRGB, ArtW, ArtH, int(width), int(height), world.CamPanX, world.CamPanY, world.CamZoom, false, dst.Pix)
	r.lastFrameKey = fKey
	r.hasLastFrame = true
	return dst, FrameStats{
		RenderMS:         float32(time.Since(t0).Seconds() * 1000.0),
		StaticCached:     staticCached,
		SkippedRedundant: false,
		Width:            width,
		Height:           height,
	}, nil
}

// RenderArtRGBA renders the raw 480x270 art canvas into an *image.RGBA (ideal for GPU texture upload).
func (r *PixelRenderer) RenderArtRGBA(world *DioramaWorld, dst *image.RGBA) (*image.RGBA, bool) {
	if dst == nil || dst.Bounds().Dx() != ArtW || dst.Bounds().Dy() != ArtH {
		dst = image.NewRGBA(image.Rect(0, 0, ArtW, ArtH))
	}
	fp := world.FrameFingerprint()
	fKey := frameCacheKey{fp: fp, width: ArtW, height: ArtH}
	if r.hasLastFrame && r.lastFrameKey == fKey {
		r.skippedRedundantFrames++
		return dst, true
	}
	r.shadeArt(world)
	for i := range ArtLen {
		si := i * 3
		di := i * 4
		dst.Pix[di] = r.artRGB[si]
		dst.Pix[di+1] = r.artRGB[si+1]
		dst.Pix[di+2] = r.artRGB[si+2]
		dst.Pix[di+3] = 255
	}
	r.lastFrameKey = fKey
	r.hasLastFrame = true
	return dst, false
}

// RenderArtRGB returns a copy of the raw 480x270 RGB8 art frame.
func (r *PixelRenderer) RenderArtRGB(world *DioramaWorld) []byte {
	r.shadeArt(world)
	out := make([]byte, len(r.artRGB))
	copy(out, r.artRGB)
	return out
}

// RenderPNG encodes the rendered courtyard frame as PNG bytes.
func (r *PixelRenderer) RenderPNG(world *DioramaWorld, width, height uint32) ([]byte, error) {
	img, _, err := r.RenderRGBA(world, width, height, nil)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderOpeningBGRA renders a procedural pixel-art launch splash backdrop in BGRA8.
func RenderOpeningBGRA(tod TimeOfDay, width, height uint32) ([]byte, error) {
	world := NewDemoWorld()
	world.SetTimeOfDay(tod, true)
	world.SimTime = 2.4
	renderer := NewPixelRenderer()
	out, _, err := renderer.RenderBGRA(world, width, height, nil)
	return out, err
}

// RenderOpeningRGBA renders a procedural pixel-art launch splash backdrop into *image.RGBA.
func RenderOpeningRGBA(tod TimeOfDay, width, height uint32) (*image.RGBA, error) {
	world := NewDemoWorld()
	world.SetTimeOfDay(tod, true)
	world.SimTime = 2.4
	renderer := NewPixelRenderer()
	img, _, err := renderer.RenderRGBA(world, width, height, nil)
	return img, err
}

// OpeningPhase represents the launch splash boot phase (matching apps/mac opening.rs).
type OpeningPhase uint8

const (
	OpeningStarting OpeningPhase = iota
	OpeningReady
	OpeningFailed
)

// Words returns the localized status phrase for an opening phase.
func (p OpeningPhase) Words() string {
	switch p {
	case OpeningReady:
		return "到了"
	case OpeningFailed:
		return "农庄没能开起来"
	default:
		return "正在叫醒像素农庄…"
	}
}

// SceneOfHour maps a 0..23 local hour to the canonical opening scene variant name.
func SceneOfHour(hour int) string {
	switch {
	case hour >= 5 && hour <= 9:
		return "morning"
	case hour >= 10 && hour <= 16:
		return "day"
	case hour >= 17 && hour <= 19:
		return "dusk"
	default:
		return "night"
	}
}

// TimeOfDayForVariant maps an opening scene variant name to TimeOfDay.
func TimeOfDayForVariant(which string) TimeOfDay {
	switch which {
	case "morning":
		return TimeDawn
	case "day":
		return TimeNoon
	case "dusk":
		return TimeDusk
	default:
		return TimeNight
	}
}

// OpeningArt wraps a rendered opening splash frame for shared weak-referenced caching.
type OpeningArt struct {
	Variant string
	Image   *image.RGBA
}

// OpeningArtCache shares opening art while open and lets GC reclaim buffers once closed.
type OpeningArtCache struct {
	mu      sync.Mutex
	entries map[string]weak.Pointer[OpeningArt]
}

// NewOpeningArtCache creates a weak-referenced cache for procedural opening splash backdrops.
func NewOpeningArtCache() *OpeningArtCache {
	return &OpeningArtCache{entries: make(map[string]weak.Pointer[OpeningArt])}
}

// Load returns a cached OpeningArt for variant ("morning"/"day"/"dusk"/"night") or renders 960x540 art.
func (c *OpeningArtCache) Load(variant string) (*OpeningArt, error) {
	c.mu.Lock()
	if wp, ok := c.entries[variant]; ok {
		if art := wp.Value(); art != nil {
			c.mu.Unlock()
			return art, nil
		}
		delete(c.entries, variant)
	}
	c.mu.Unlock()

	img, err := RenderOpeningRGBA(TimeOfDayForVariant(variant), 960, 540)
	if err != nil {
		return nil, err
	}
	art := &OpeningArt{Variant: variant, Image: img}

	c.mu.Lock()
	if wp, ok := c.entries[variant]; ok {
		if existing := wp.Value(); existing != nil {
			c.mu.Unlock()
			return existing, nil
		}
	}
	c.entries[variant] = weak.Make(art)
	c.mu.Unlock()
	return art, nil
}

// Prune removes dead weak entries from the cache.
func (c *OpeningArtCache) Prune() {
	c.mu.Lock()
	for k, wp := range c.entries {
		if wp.Value() == nil {
			delete(c.entries, k)
		}
	}
	c.mu.Unlock()
}

// ViewportNormToArt maps normalized viewport coordinates (nx, ny) in [0, 1] to art-pixel (ax, ay).
func ViewportNormToArt(nx, ny, viewW, viewH, panX, panY, zoom float32) (float32, float32) {
	vw := max(viewW, float32(1.0))
	vh := max(viewH, float32(1.0))
	artW := float32(ArtW)
	artH := float32(ArtH)
	coverScale := max(vw/artW, vh/artH) * clampF32(zoom, 0.75, 2.5)
	px := nx * vw
	py := ny * vh
	ax := (px-vw*0.5)/coverScale + artW*0.5 - panX
	ay := (py-vh*0.5)/coverScale + artH*0.5 - panY
	return ax, ay
}

// ArtToViewportNorm is the inverse of ViewportNormToArt.
func ArtToViewportNorm(ax, ay, viewW, viewH, panX, panY, zoom float32) (float32, float32) {
	vw := max(viewW, float32(1.0))
	vh := max(viewH, float32(1.0))
	artW := float32(ArtW)
	artH := float32(ArtH)
	coverScale := max(vw/artW, vh/artH) * clampF32(zoom, 0.75, 2.5)
	px := (ax+panX-artW*0.5)*coverScale + vw*0.5
	py := (ay+panY-artH*0.5)*coverScale + vh*0.5
	return px / vw, py / vh
}

func upscaleNearest(artRGB []byte, artW, artH, dstW, dstH int, panX, panY, zoom float32, bgra bool, out []byte) []byte {
	needed := dstW * dstH * 4
	if cap(out) < needed {
		out = make([]byte, needed)
	} else {
		out = out[:needed]
	}
	vw := float32(dstW)
	vh := float32(dstH)
	aw := float32(artW)
	ah := float32(artH)
	coverScale := max(vw/aw, vh/ah) * clampF32(zoom, 0.75, 2.5)
	invScale := 1.0 / coverScale
	cx := aw*0.5 - panX
	cy := ah*0.5 - panY

	xMap := make([]int, dstW)
	for dx := range dstW {
		sx := int(math.Floor(float64((float32(dx)+0.5-vw*0.5)*invScale + cx)))
		sx = clampInt(sx, 0, artW-1)
		xMap[dx] = sx * 3
	}

	for dy := range dstH {
		sy := int(math.Floor(float64((float32(dy)+0.5-vh*0.5)*invScale + cy)))
		sy = clampInt(sy, 0, artH-1)
		srcRow := sy * artW * 3
		dstRow := dy * dstW * 4
		if bgra {
			for dx, sxOff := range xMap {
				si := srcRow + sxOff
				di := dstRow + dx*4
				out[di] = artRGB[si+2]
				out[di+1] = artRGB[si+1]
				out[di+2] = artRGB[si]
				out[di+3] = 255
			}
		} else {
			for dx, sxOff := range xMap {
				si := srcRow + sxOff
				di := dstRow + dx*4
				out[di] = artRGB[si]
				out[di+1] = artRGB[si+1]
				out[di+2] = artRGB[si+2]
				out[di+3] = 255
			}
		}
	}
	return out
}
