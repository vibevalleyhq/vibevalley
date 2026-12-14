package motion

import (
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/MoeForge/moejs"
	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/mp3"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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
	audioPeaks    []float32
	audioDuration float64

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
