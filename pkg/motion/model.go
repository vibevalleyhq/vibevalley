package motion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/mp3"
	"github.com/egoist/mygo/plugins/render"
	"github.com/egoist/mygo/style"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	vvaudio "vibevalley.dev/vibevalley/pkg/audio"
	"vibevalley.dev/vibevalley/pkg/cache"
)

// StageSpec defines the canonical logical canvas (always 1080p-family logical coordinates)
// and frame rate of a motion project.
type StageSpec struct {
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	FPS        float64 `json:"fps"`
	Duration   float64 `json:"duration"`
	Background string  `json:"background"`
}

// FontAsset declares a custom font file loaded into mygo for the project.
type FontAsset struct {
	Family string `json:"family"`
	Src    string `json:"src"`
	Weight int    `json:"weight"`
}

// AudioClip declares an audio track aligned on the project timeline.
type AudioClip struct {
	ID       string  `json:"id"`
	Label    string  `json:"label"`
	Src      string  `json:"src"`
	FullPath string  `json:"-"`
	Start    float64 `json:"start"`
	Duration float64 `json:"duration"`
	GainDB   float64 `json:"gainDb"`
}

// CueMarker is a named timeline anchor defined via tl.cue(...) or tl.until(...).
type CueMarker struct {
	Name   string  `json:"name"`
	AtSecs float64 `json:"atSecs"`
}

// TransitionSpec describes how a scene enters over the previous scene.
type TransitionSpec struct {
	Kind     string  `json:"kind"` // "none" | "fade" | "slideLeft" | "slideUp" | "wipe"
	Duration float64 `json:"duration"`
}

// OutlineItem is one layout-resolved node row for Studio Inspector and Stage hit-testing.
type OutlineItem struct {
	ID        string
	Kind      string
	Depth     int
	X, Y      float64
	W, H      float64
	Opacity   float64
	Rotation  float64
	FillHex   string
	Summary   string
	SourceLoc string
}

// Scene is one compiled time segment in a Project.
type Scene struct {
	ID         string
	Name       string
	Start      float64
	Duration   float64
	Background string
	Transition TransitionSpec
	Cues       []CueMarker
}

type reactiveFrameEntry struct {
	t           float64
	wantOutline bool
	frame       *ReactiveFrame
}

// Project is a loaded, validated, ready-to-render TSX/TS motion project.
type Project struct {
	Dir        string
	EntryFile  string
	Title      string
	Blurb      string
	PosterTime float64
	Stage      StageSpec
	Fonts      []FontAsset
	Audio      []AudioClip
	SFX        []SFXEvent
	Scenes     []*Scene
	Files      []string // relative source & asset paths

	synthOnce      sync.Once
	synthAudioPath string
	peaksOnce      sync.Once
	audioPeaks     []float32
	audioDuration  float64

	shaderMu         sync.Mutex
	paintMu          sync.Mutex
	livePaintMode    bool
	shaderCanvas     map[string]*ui.Canvas
	fxCanvases       []*ui.Canvas
	fxCanvasCursor   int
	recentCurves     [8]curveStroke
	layerCanvases    *cache.ByteWeightedLRU[layerCanvasKey, *ui.Canvas]
	layerDefMu       sync.RWMutex
	layerDefs        map[string][]DrawCmd
	layerDefOrder    []string
	hasBinaryCache   bool
	lastBinaryReveal float64
	lastBinaryProg   float64
	outlineMu        sync.Mutex
	lastOutlineT     float64
	lastOutline      []OutlineItem

	// Retained moejs runtime and linked module for reactive motion projects ("vv:motion").
	linkedMod        *moejs.Module
	reactiveRT       *moejs.Runtime
	prefetchMu       sync.Mutex
	prefetchRT       *moejs.Runtime
	lastPrefetchAt   int64
	prefetchIdle     bool
	evalMu           sync.Mutex
	frameCacheMu     sync.Mutex
	reactiveCache    [32]reactiveFrameEntry
	reactiveCacheIdx int
	playbackMu       sync.Mutex
	playback         *playbackPump
	prefetchBusy     atomic.Int32
	closed           atomic.Bool
	assetMu          sync.Mutex
	bitmaps          map[string]*ui.Bitmap
	svgPaths         map[string]*ui.Path
	textLayouts      map[textCacheKey]*cachedTextLayout
	gpuBox           *gpuHostBox
	videoCache       *videoDecoderCache
}

// Close releases cached GPU resources held by the project.
func (p *Project) Close() {
	if p == nil {
		return
	}
	p.closed.Store(true)
	p.closePlaybackPump()
	p.shaderMu.Lock()
	p.shaderCanvas = nil
	p.fxCanvases = nil
	p.fxCanvasCursor = 0
	clear(p.recentCurves[:])
	p.layerCanvases = nil
	p.hasBinaryCache = false
	p.shaderMu.Unlock()
	p.layerDefMu.Lock()
	p.layerDefs = nil
	p.layerDefOrder = nil
	p.layerDefMu.Unlock()
	p.evalMu.Lock()
	p.linkedMod = nil
	p.reactiveRT = nil
	p.evalMu.Unlock()
	p.frameCacheMu.Lock()
	p.reactiveCache = [32]reactiveFrameEntry{}
	p.frameCacheMu.Unlock()
	p.prefetchMu.Lock()
	p.prefetchRT = nil
	p.prefetchMu.Unlock()
	p.assetMu.Lock()
	p.bitmaps = nil
	p.svgPaths = nil
	p.textLayouts = nil
	if p.gpuBox != nil && p.gpuBox.host != nil {
		p.gpuBox.host.Close()
		p.gpuBox.host = nil
	}
	p.gpuBox = nil
	if p.videoCache != nil {
		p.videoCache.Close()
		p.videoCache = nil
	}
	if p.synthAudioPath != "" {
		_ = os.Remove(p.synthAudioPath)
		p.synthAudioPath = ""
	}
	p.assetMu.Unlock()
}

// PrimaryAudioClip returns the resolved path, start offset, and duration of the primary (or procedural SFX-mixed) audio track.
func (p *Project) PrimaryAudioClip() (path string, startSecs, durSecs float64) {
	if p == nil {
		return "", 0, 0
	}
	if len(p.SFX) > 0 {
		p.synthOnce.Do(func() {
			if mixedPath, err := synthesizeProjectSFXMix(p.Stage.Duration, p.Audio, p.SFX); err == nil && mixedPath != "" {
				p.assetMu.Lock()
				if p.closed.Load() {
					p.assetMu.Unlock()
					_ = os.Remove(mixedPath)
					return
				}
				p.synthAudioPath = mixedPath
				p.assetMu.Unlock()
			}
		})
		p.assetMu.Lock()
		mixed := p.synthAudioPath
		p.assetMu.Unlock()
		if mixed != "" {
			return mixed, 0, max(0.0, p.Stage.Duration)
		}
	}
	if len(p.Audio) == 0 {
		return "", 0, 0
	}
	c := p.Audio[0]
	if c.FullPath == "" {
		return "", 0, 0
	}
	return c.FullPath, max(0.0, c.Start), max(0.0, c.Duration)
}

// EnsureAudioPeaks lazily decodes normalized waveform peaks [0, 1] for the primary audio track.
func (p *Project) EnsureAudioPeaks() []float32 {
	if p == nil {
		return nil
	}
	p.peaksOnce.Do(func() {
		audioPath, _, _ := p.PrimaryAudioClip()
		if audioPath == "" {
			return
		}
		f, err := os.Open(audioPath)
		if err != nil {
			return
		}
		defer f.Close()
		dec, _, err := audio.NewDecoder(f)
		if err != nil || dec.SampleRate() <= 0 {
			return
		}
		totalFrames := dec.Len()
		fpp := 2048
		if totalFrames > 0 {
			p.audioDuration = float64(totalFrames) / float64(dec.SampleRate())
			fpp = max(256, int(totalFrames/240))
		}
		peaks, frames, err := audio.ReadPeaks(dec, fpp)
		if err != nil || len(peaks) == 0 {
			return
		}
		if p.audioDuration <= 0 && frames > 0 {
			p.audioDuration = float64(frames) / float64(dec.SampleRate())
		}
		out := make([]float32, len(peaks))
		for i, pk := range peaks {
			v := max(pk.Max, -pk.Min)
			if v > 1 {
				v = 1
			}
			out[i] = v
		}
		p.audioPeaks = out
	})
	return p.audioPeaks
}

func (p *Project) getShaderCanvas(key string, w, h int) *ui.Canvas {
	w = max(1, w)
	h = max(1, h)
	p.shaderMu.Lock()
	defer p.shaderMu.Unlock()
	if p.shaderCanvas == nil {
		p.shaderCanvas = make(map[string]*ui.Canvas)
	}
	if cv, ok := p.shaderCanvas[key]; ok {
		cw, ch := cv.Size()
		if cw == w && ch == h {
			return cv
		}
	}
	cv := ui.NewCanvas(w, h)
	p.shaderCanvas[key] = cv
	return cv
}

func (p *Project) resetFXCanvasArena() {
	p.shaderMu.Lock()
	p.fxCanvasCursor = 0
	p.shaderMu.Unlock()
}

// allocFXCanvas returns a distinct GPU offscreen *ui.Canvas for the current paint frame,
// reusing pooled render targets across frames so multi-pass ping-pong shaders allocate zero textures in steady state.
func (p *Project) allocFXCanvas(w, h int) *ui.Canvas {
	w = max(4, min(4096, w))
	h = max(4, min(4096, h))
	p.shaderMu.Lock()
	defer p.shaderMu.Unlock()
	idx := p.fxCanvasCursor
	p.fxCanvasCursor++
	for j := idx; j < len(p.fxCanvases); j++ {
		if cv := p.fxCanvases[j]; cv != nil {
			cw, ch := cv.Size()
			if cw == w && ch == h {
				p.fxCanvases[idx], p.fxCanvases[j] = p.fxCanvases[j], p.fxCanvases[idx]
				return cv
			}
		}
	}
	cv := ui.NewCanvas(w, h)
	if idx < len(p.fxCanvases) {
		// Keep existing canvas in pool if pool isn't full yet instead of dropping it on size mismatch.
		if len(p.fxCanvases) < 192 && p.fxCanvases[idx] != nil {
			p.fxCanvases = append(p.fxCanvases, p.fxCanvases[idx])
		}
		p.fxCanvases[idx] = cv
		return cv
	}
	p.fxCanvases = append(p.fxCanvases, cv)
	return cv
}

// CanonicalCanvas resolves canvas preset names ("1080p", "1080p-vertical", "9:16", "4:5")
// or custom dimensions into canonical 1080p logical dimensions.
func CanonicalCanvas(preset string, w, h int) (int, int) {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "1080p-vertical", "9:16", "vertical", "portrait":
		return 1080, 1920
	case "4:5", "square-tall":
		return 1080, 1350
	case "1:1", "square":
		return 1080, 1080
	case "1080p", "16:9", "landscape":
		return 1920, 1080
	}
	if w > 0 && h > 0 {
		return w, h
	}
	return 1920, 1080
}

// RGBAf represents a normalized [0, 1] RGBA color for smooth interpolation.
type RGBAf struct {
	R, G, B, A float64
}

func (c RGBAf) StyleColor(alphaMul float64) style.Color {
	a := clamp01(c.A * alphaMul)
	return style.RGBA(
		uint8(math.Round(clamp01(c.R)*255)),
		uint8(math.Round(clamp01(c.G)*255)),
		uint8(math.Round(clamp01(c.B)*255)),
		float32(a),
	)
}

func (c RGBAf) NRGBA() color.NRGBA {
	return color.NRGBA{
		R: uint8(math.Round(clamp01(c.R) * 255)),
		G: uint8(math.Round(clamp01(c.G) * 255)),
		B: uint8(math.Round(clamp01(c.B) * 255)),
		A: uint8(math.Round(clamp01(c.A) * 255)),
	}
}

func (c RGBAf) Hex() string {
	return fmt.Sprintf("#%02x%02x%02x",
		uint8(math.Round(clamp01(c.R)*255)),
		uint8(math.Round(clamp01(c.G)*255)),
		uint8(math.Round(clamp01(c.B)*255)),
	)
}

var cssNamedColors = map[string]string{
	"white":   "#ffffff",
	"black":   "#000000",
	"red":     "#ff0000",
	"green":   "#008000",
	"blue":    "#0000ff",
	"yellow":  "#ffff00",
	"cyan":    "#00ffff",
	"magenta": "#ff00ff",
	"gray":    "#808080",
	"grey":    "#808080",
	"orange":  "#ffa500",
	"purple":  "#800080",
	"pink":    "#ffc0cb",
}

// ParseColor parses #rgb, #rgba, #rrggbb, #rrggbbaa, rgb(...), rgba(...), hsl(...), named colors, or "transparent".
func ParseColor(s string) (RGBAf, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" || s == "none" || s == "transparent" {
		return RGBAf{}, false
	}
	if named, ok := cssNamedColors[s]; ok {
		s = named
	}
	if strings.HasPrefix(s, "#") {
		h := s[1:]
		switch len(h) {
		case 3:
			r, e1 := strconv.ParseUint(h[0:1]+h[0:1], 16, 8)
			g, e2 := strconv.ParseUint(h[1:2]+h[1:2], 16, 8)
			b, e3 := strconv.ParseUint(h[2:3]+h[2:3], 16, 8)
			if e1 == nil && e2 == nil && e3 == nil {
				return RGBAf{float64(r) / 255, float64(g) / 255, float64(b) / 255, 1}, true
			}
		case 4:
			r, e1 := strconv.ParseUint(h[0:1]+h[0:1], 16, 8)
			g, e2 := strconv.ParseUint(h[1:2]+h[1:2], 16, 8)
			b, e3 := strconv.ParseUint(h[2:3]+h[2:3], 16, 8)
			a, e4 := strconv.ParseUint(h[3:4]+h[3:4], 16, 8)
			if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
				return RGBAf{float64(r) / 255, float64(g) / 255, float64(b) / 255, float64(a) / 255}, true
			}
		case 6:
			v, err := strconv.ParseUint(h, 16, 32)
			if err == nil {
				return RGBAf{float64((v>>16)&0xff) / 255, float64((v>>8)&0xff) / 255, float64(v&0xff) / 255, 1}, true
			}
		case 8:
			v, err := strconv.ParseUint(h, 16, 32)
			if err == nil {
				return RGBAf{float64((v>>24)&0xff) / 255, float64((v>>16)&0xff) / 255, float64((v>>8)&0xff) / 255, float64(v&0xff) / 255}, true
			}
		}
		return RGBAf{}, false
	}
	if strings.HasPrefix(s, "rgba(") || strings.HasPrefix(s, "rgb(") {
		inner := s[strings.IndexByte(s, '(')+1:]
		inner = strings.TrimSuffix(strings.TrimSpace(inner), ")")
		parts := strings.Split(inner, ",")
		if len(parts) >= 3 {
			r, _ := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			g, _ := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			b, _ := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
			a := 1.0
			if len(parts) >= 4 {
				a, _ = strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
			}
			return RGBAf{clamp01(r / 255), clamp01(g / 255), clamp01(b / 255), clamp01(a)}, true
		}
	}
	return RGBAf{}, false
}

func lerpColor(a, b RGBAf, u float64) RGBAf {
	return RGBAf{
		R: a.R + (b.R-a.R)*u,
		G: a.G + (b.G-a.G)*u,
		B: a.B + (b.B-a.B)*u,
		A: a.A + (b.A-a.A)*u,
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func resolveAssetPath(projectDir, src string) string {
	src = strings.TrimSpace(src)
	if src == "" {
		return ""
	}
	if filepath.IsAbs(src) {
		return filepath.Clean(src)
	}
	if projectDir == "" {
		return filepath.Clean(src)
	}
	return filepath.Clean(filepath.Join(projectDir, filepath.FromSlash(src)))
}

// ExportOptions configures direct hardware MP4/MOV video export via mygo/plugins/render.
type ExportOptions struct {
	Width      int
	Height     int
	FPS        float64
	StartSecs  float64
	Duration   float64
	Codec      render.Codec
	OnProgress func(frame, total int)
}

// ExportReceipt summarizes a completed direct TSX -> MP4 export.
type ExportReceipt struct {
	Path         string
	Bytes        int64
	SHA256       string
	Width        int
	Height       int
	FPS          float64
	Frames       int
	DurationSecs float64
	HasAudio     bool
}

// RenderStill renders a single frame of proj at tSecs into an RGBA image via mygo/plugins/render.
func (p *Project) RenderStill(tSecs float64, width, height int) (*image.RGBA, error) {
	if p == nil {
		return nil, errors.New("motion: nil project")
	}
	if width <= 0 {
		width = p.Stage.Width
	}
	if height <= 0 {
		height = p.Stage.Height
	}
	// Pre-evaluate reactive JS frame outside mygo/ui's render lock so Target.load(layer)
	// and Layer.pixels() can safely use full-fidelity GPU render.Still without deadlocking.
	if p.reactiveRT != nil {
		_, _ = p.evalReactiveFrame(tSecs, false)
	}
	fps := nonZero(p.Stage.FPS, 60)
	comp := render.Composition{
		Width:  max(16, width),
		Height: max(16, height),
		FPS:    fps,
		Frames: 1,
		View: func(_ render.Frame) {
			ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Draw(func(painter *ui.Painter, r ui.Rect) {
				p.Paint(painter, r, tSecs)
			})
		},
	}
	return render.Still(comp, 0, render.Options{})
}

// RenderThumb renders an aspect-preserving thumbnail fitting within maxW x maxH.
func (p *Project) RenderThumb(tSecs float64, maxW, maxH int) (*image.RGBA, error) {
	if p == nil {
		return nil, errors.New("motion: nil project")
	}
	sw := float64(max(1, p.Stage.Width))
	sh := float64(max(1, p.Stage.Height))
	s := min(float64(max(16, maxW))/sw, float64(max(16, maxH))/sh)
	if s > 1 {
		s = 1
	}
	return p.RenderStill(tSecs, max(16, int(math.Round(sw*s))), max(16, int(math.Round(sh*s))))
}

// ExportVideo encodes proj directly to MP4/MOV via mygo/plugins/render hardware video encoding
// with muxed project audio tracks (zero external motion/ffmpeg binaries).
func (p *Project) ExportVideo(ctx context.Context, outPath string, opts ExportOptions) (*ExportReceipt, error) {
	if p == nil {
		return nil, errors.New("motion: nil project")
	}
	if outPath == "" {
		return nil, errors.New("motion: empty outPath")
	}
	w := opts.Width
	if w <= 0 {
		w = p.Stage.Width
	}
	h := opts.Height
	if h <= 0 {
		h = p.Stage.Height
	}
	w = max(64, w) &^ 1
	h = max(64, h) &^ 1
	fps := nonZero(opts.FPS, nonZero(p.Stage.FPS, 60))
	startSecs := max(0.0, opts.StartSecs)
	dur := opts.Duration
	if dur <= 0 {
		dur = max(0.5, p.Stage.Duration-startSecs)
	}
	totalFrames := max(1, int(math.Round(dur*fps)))

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, fmt.Errorf("motion export mkdir: %w", err)
	}

	var primarySound *render.Sound
	var audioOffset time.Duration
	if audioPath, clipStart, _ := p.PrimaryAudioClip(); audioPath != "" {
		if snd, err := render.OpenSound(audioPath); err == nil {
			primarySound = snd
			audioOffset = time.Duration(max(0.0, startSecs-clipStart) * float64(time.Second))
		}
	}

	pipe := p.startParallelExportPipeline(ctx, startSecs, fps, totalFrames)
	defer pipe.close()

	comp := render.Composition{
		Width:  w,
		Height: h,
		FPS:    fps,
		Frames: totalFrames,
		View: func(f render.Frame) {
			if primarySound != nil {
				f.Audio(primarySound, render.AudioOptions{
					Volume: 1.0,
					Start:  audioOffset,
				})
			}
			ui.Dynamic(func() {
				idx := f.Index()
				tNow := startSecs + float64(idx)/fps
				preFrame := pipe.take(idx)
				ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Draw(func(painter *ui.Painter, r ui.Rect) {
					if preFrame != nil {
						p.paintReactiveFrame(painter, r, preFrame, tNow)
						return
					}
					p.Paint(painter, r, tNow)
				})
			})
		},
	}

	ro := render.Options{Codec: opts.Codec}
	if opts.OnProgress != nil {
		ro.Progress = func(pr render.Progress) {
			opts.OnProgress(pr.Frame, pr.Frames)
		}
	}
	if err := render.Video(ctx, comp, outPath, ro); err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			ro.Encoder = render.FFmpeg
			if ffErr := render.Video(ctx, comp, outPath, ro); ffErr == nil {
				err = nil
			}
		}
		if err != nil {
			return nil, fmt.Errorf("motion render.Video: %w", err)
		}
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	return &ExportReceipt{
		Path:         outPath,
		Bytes:        int64(len(data)),
		SHA256:       hex.EncodeToString(sum[:]),
		Width:        w,
		Height:       h,
		FPS:          fps,
		Frames:       totalFrames,
		DurationSecs: float64(totalFrames) / fps,
		HasAudio:     primarySound != nil,
	}, nil
}

const sfxMixSampleRate = 48000

// SFXEvent describes one procedural sound-design cue scheduled on a timeline via tl.sfx(...).
type SFXEvent struct {
	Kind   string  `json:"kind"`            // "click" | "doubleClick" | "key" | "whoosh" | "pop" | "tick" | "chime" | "shutter" | "thud"
	AtSecs float64 `json:"atSecs"`          // global project timestamp in seconds
	Gain   float64 `json:"gain,omitempty"`  // linear amplitude multiplier (default 1.0)
	Pitch  float64 `json:"pitch,omitempty"` // frequency ratio (default 1.0)
	Pan    float64 `json:"pan,omitempty"`   // stereo pan [-1..+1] (default 0.0)
}

type sfxPRNG struct {
	state uint32
}

func newSFXPRNG(seed uint32) sfxPRNG {
	if seed == 0 {
		seed = 0x9E3779B9
	}
	return sfxPRNG{state: seed}
}

func (r *sfxPRNG) nextBipolar() float64 {
	x := r.state
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	r.state = x
	return (float64(x&0xFFFFFF)/float64(0x800000) - 1.0)
}

func panGains(pan float64) (float32, float32) {
	p := max(-1.0, min(1.0, pan))
	angle := (p + 1.0) * (math.Pi * 0.25)
	return float32(math.Cos(angle)), float32(math.Sin(angle))
}

func softLimitSample(x float32) float32 {
	// Transparent up to ±0.65, smooth hyperbolic saturation ceiling at ±0.96 (-0.35 dBFS).
	ax := math.Abs(float64(x))
	if ax <= 0.65 {
		return x
	}
	excess := (ax - 0.65) / 0.31
	sat := 0.65 + 0.31*math.Tanh(excess)
	if x < 0 {
		return float32(-sat)
	}
	return float32(sat)
}

func synthOneImpulse(left, right []float32, startIdx int, gain, pitch, pan float64, kind string, seed uint32) {
	sr := float64(sfxMixSampleRate)
	if pitch <= 0.1 {
		pitch = 1.0
	}
	if gain <= 0 {
		gain = 1.0
	}
	lg, rg := panGains(pan)
	rng := newSFXPRNG(seed)

	addMono := func(offset int, sample float64) {
		idx := startIdx + offset
		if idx < 0 || idx >= len(left) {
			return
		}
		v := float32(sample * gain)
		left[idx] += v * lg
		right[idx] += v * rg
	}
	addStereo := func(offset int, sL, sR float64) {
		idx := startIdx + offset
		if idx < 0 || idx >= len(left) {
			return
		}
		left[idx] += float32(sL*gain) * lg
		right[idx] += float32(sR*gain) * rg
	}

	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "click":
		// Crisp Force-Touch micro-switch: dual damped high modes + 2ms low tactile thump.
		n := int(0.028 * sr)
		for i := range n {
			t := float64(i) / sr
			body := math.Sin(2*math.Pi*260*pitch*t) * math.Exp(-t*220) * 0.42
			snap1 := math.Sin(2*math.Pi*2350*pitch*t) * math.Exp(-t*420) * 0.48
			snap2 := math.Sin(2*math.Pi*5400*pitch*t) * math.Exp(-t*760) * 0.24
			transient := rng.nextBipolar() * math.Exp(-t*1100) * 0.22
			addMono(i, (body+snap1+snap2+transient)*0.55)
		}
	case "doubleclick", "double-click":
		synthOneImpulse(left, right, startIdx, gain*0.92, pitch, pan, "click", seed)
		synthOneImpulse(left, right, startIdx+int(0.062*sr), gain*1.0, pitch*1.08, pan, "click", seed+17)
	case "key":
		// Custom tactile mechanical key switch: top clack + housing resonance + subtle pitch variance.
		n := int(0.042 * sr)
		lp := 0.0
		for i := range n {
			t := float64(i) / sr
			thock := math.Sin(2*math.Pi*380*pitch*t) * math.Exp(-t*145) * 0.45
			clack := math.Sin(2*math.Pi*2950*pitch*t) * math.Exp(-t*380) * 0.34
			rawN := rng.nextBipolar()
			lp += 0.32 * (rawN - lp)
			air := lp * math.Exp(-t*520) * 0.30
			addMono(i, (thock+clack+air)*0.48)
		}
	case "tick":
		// Precision watch-escapement micro-impulse for tickers & scrub markers.
		n := int(0.012 * sr)
		for i := range n {
			t := float64(i) / sr
			s := (math.Sin(2*math.Pi*4100*pitch*t)*0.65 + rng.nextBipolar()*0.35) * math.Exp(-t*920)
			addMono(i, s*0.36)
		}
	case "pop":
		// Playful upward pitch-swept harmonic droplet (360 Hz -> 940 Hz).
		n := int(0.068 * sr)
		phase := 0.0
		for i := range n {
			t := float64(i) / sr
			u := min(1.0, t/0.048)
			freq := (340.0 + 620.0*math.Pow(u, 0.65)) * pitch
			phase += 2 * math.Pi * freq / sr
			atk := min(1.0, t/0.003)
			env := atk * math.Exp(-t*58)
			s := (math.Sin(phase)*0.78 + math.Sin(phase*2.0)*0.22) * env
			addMono(i, s*0.50)
		}
	case "whoosh":
		// State-variable bandpass-swept stereo air transition with spatial movement.
		dur := 0.28 / math.Sqrt(pitch)
		n := int(dur * sr)
		var lowL, bandL, lowR, bandR float64
		for i := range n {
			t := float64(i) / sr
			u := t / dur
			env := math.Sin(math.Pi*u) * math.Exp(-u*1.35)
			cutoff := (280.0 + 1850.0*math.Sin(math.Pi*math.Pow(u, 0.75))) * pitch
			f := min(0.75, 2.0*math.Sin(math.Pi*cutoff/sr))
			q := 0.55

			inL := rng.nextBipolar()
			lowL += f * bandL
			highL := inL - lowL - q*bandL
			bandL += f * highL

			inR := rng.nextBipolar()
			lowR += f * bandR
			highR := inR - lowR - q*bandR
			bandR += f * highR

			sweepPan := 0.35 + 0.30*u
			addStereo(i, bandL*env*(1.15-sweepPan)*0.34, bandR*env*(0.55+sweepPan)*0.34)
		}
	case "chime":
		// Warm FM glass bell triad (A5 + E6 + B6 shimmer).
		n := int(0.72 * sr)
		freqs := [3]float64{880.0 * pitch, 1318.51 * pitch, 1975.53 * pitch}
		amps := [3]float64{0.46, 0.30, 0.16}
		decays := [3]float64{4.8, 6.4, 8.8}
		for i := range n {
			t := float64(i) / sr
			atk := min(1.0, t/0.004)
			var sL, sR float64
			for k := range 3 {
				mod := math.Sin(2*math.Pi*freqs[k]*2.41*t) * math.Exp(-t*22.0) * 0.45
				sig := math.Sin(2*math.Pi*freqs[k]*t+mod) * amps[k] * math.Exp(-t*decays[k])
				if k == 1 {
					sL += sig * 0.85
					sR += sig * 1.15
				} else {
					sL += sig * 1.08
					sR += sig * 0.92
				}
			}
			addStereo(i, sL*atk*0.42, sR*atk*0.42)
		}
	case "shutter":
		// Dual-blade mechanical camera aperture snap.
		synthOneImpulse(left, right, startIdx, gain*0.85, pitch*1.15, pan-0.1, "click", seed)
		synthOneImpulse(left, right, startIdx+int(0.019*sr), gain*0.95, pitch*0.92, pan+0.1, "key", seed+31)
	case "thud":
		// Cinema low-end card landing (145 Hz -> 48 Hz pitch drop).
		n := int(0.18 * sr)
		phase := 0.0
		for i := range n {
			t := float64(i) / sr
			freq := (46.0 + 105.0*math.Exp(-t*38.0)) * pitch
			phase += 2 * math.Pi * freq / sr
			atk := min(1.0, t/0.0025)
			env := atk * math.Exp(-t*18.5)
			punch := rng.nextBipolar() * math.Exp(-t*360.0) * 0.18
			addMono(i, (math.Tanh(math.Sin(phase)*1.35)*env+punch)*0.56)
		}
	default:
		synthOneImpulse(left, right, startIdx, gain, pitch, pan, "click", seed)
	}
}

func mixExistingWAVClip(left, right []float32, clip AudioClip) bool {
	if clip.FullPath == "" || !strings.EqualFold(clip.FullPath[max(0, len(clip.FullPath)-4):], ".wav") {
		return false
	}
	raw, err := os.ReadFile(clip.FullPath)
	if err != nil {
		return false
	}
	dec, err := vvaudio.DecodeWavF32(raw)
	if err != nil || dec == nil || dec.Channels == 0 || dec.SampleRate == 0 || len(dec.Samples) == 0 {
		return false
	}
	ch := int(dec.Channels)
	srcFrames := len(dec.Samples) / ch
	if srcFrames <= 0 {
		return false
	}
	gain := 1.0
	if clip.GainDB != 0 {
		gain = math.Pow(10.0, clip.GainDB/20.0)
	}
	startFrame := max(0, int(math.Round(max(0, clip.Start)*float64(sfxMixSampleRate))))
	ratio := float64(dec.SampleRate) / float64(sfxMixSampleRate)
	maxOut := len(left) - startFrame
	if clip.Duration > 0 {
		maxOut = min(maxOut, int(math.Round(clip.Duration*float64(sfxMixSampleRate))))
	}
	for i := range max(0, maxOut) {
		srcPos := float64(i) * ratio
		i0 := int(srcPos)
		if i0 >= srcFrames {
			break
		}
		i1 := min(srcFrames-1, i0+1)
		frac := float32(srcPos - float64(i0))
		l0 := dec.Samples[i0*ch]
		l1 := dec.Samples[i1*ch]
		r0, r1 := l0, l1
		if ch >= 2 {
			r0 = dec.Samples[i0*ch+1]
			r1 = dec.Samples[i1*ch+1]
		}
		sL := (l0 + (l1-l0)*frac) * float32(gain)
		sR := (r0 + (r1-r0)*frac) * float32(gain)
		left[startFrame+i] += sL
		right[startFrame+i] += sR
	}
	return true
}

// synthesizeProjectSFXMix renders procedural SFX cues (plus any WAV clips) into a single
// 48 kHz 16-bit stereo WAV file for unified Studio live playback, timeline waveform peaks, and MP4 export.
func synthesizeProjectSFXMix(durationSecs float64, baseClips []AudioClip, events []SFXEvent) (string, error) {
	if len(events) == 0 {
		return "", nil
	}
	dur := max(0.5, durationSecs)
	for _, ev := range events {
		if ev.AtSecs+0.8 > dur {
			dur = ev.AtSecs + 0.8
		}
	}
	totalFrames := max(256, int(math.Ceil(dur*float64(sfxMixSampleRate))))
	left := make([]float32, totalFrames)
	right := make([]float32, totalFrames)

	for _, clip := range baseClips {
		mixExistingWAVClip(left, right, clip)
	}
	for i, ev := range events {
		startIdx := int(math.Round(max(0, ev.AtSecs) * float64(sfxMixSampleRate)))
		seed := uint32(i*2654435761) ^ uint32(startIdx+1337)
		synthOneImpulse(left, right, startIdx, ev.Gain, ev.Pitch, ev.Pan, ev.Kind, seed)
	}
	for i := range totalFrames {
		left[i] = softLimitSample(left[i])
		right[i] = softLimitSample(right[i])
	}

	tmpFile, err := os.CreateTemp("", "vv-motion-sfx-*.wav")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	if err := vvaudio.WriteWavI16(tmpPath, left, right, sfxMixSampleRate); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return tmpPath, nil
}
