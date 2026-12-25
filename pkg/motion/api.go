package motion

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/MoeForge/moejs"
	"github.com/egoist/mygo/plugins/render"
	"github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/pkg/cache"
)

// StageSpec defines the canonical logical canvas (1080p-family logical coordinates)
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

// SFXEvent describes one procedural sound-design cue scheduled on a timeline via tl.sfx(...).
type SFXEvent struct {
	Kind   string  `json:"kind"`            // "click" | "doubleClick" | "key" | "whoosh" | "pop" | "tick" | "chime" | "shutter" | "thud"
	AtSecs float64 `json:"atSecs"`          // global project timestamp in seconds
	Gain   float64 `json:"gain,omitempty"`  // linear amplitude multiplier (default 1.0)
	Pitch  float64 `json:"pitch,omitempty"` // frequency ratio (default 1.0)
	Pan    float64 `json:"pan,omitempty"`   // stereo pan [-1..+1] (default 0.0)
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

// Project is a loaded, validated, ready-to-render TSX/TS motion project.
// Compiled metadata fields are read-only after OpenProject/CompileProjectSource;
// all runtime GPU/JS caches are private and synchronized internally.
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
	layerDefs        map[string][]drawCmd
	layerDefOrder    []string
	hasBinaryCache   bool
	lastBinaryReveal float64
	lastBinaryProg   float64
	outlineMu        sync.Mutex
	lastOutlineT     float64
	lastOutline      []OutlineItem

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

// FindEntryFile locates project.tsx or project.ts inside dir.
func FindEntryFile(dir string) string {
	return findEntryFile(dir)
}

// OpenProject compiles and evaluates a direct TSX/TS motion project directory via moejs.
func OpenProject(dir string) (*Project, error) {
	return openProjectContext(context.Background(), dir)
}

// CompileProjectSource compiles a standalone in-memory TSX/TS source string.
func CompileProjectSource(ctx context.Context, baseDir, entryName, source string) (*Project, error) {
	return compileProjectSource(ctx, baseDir, entryName, source)
}
