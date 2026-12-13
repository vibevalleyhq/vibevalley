package motion

import (
	"context"
	"fmt"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
)

var nextMotionVMID atomic.Int64

// ReactiveFrame is the single-frame 1080p scene snapshot emitted by __vvEvalFrame(tSecs).
type ReactiveFrame struct {
	TSecs   float64         `json:"tSecs"`
	Width   float64         `json:"width"`
	Height  float64         `json:"height"`
	Layers  []ReactiveLayer `json:"layers"`
	Outline []OutlineItem   `json:"outline"`
}

// ReactiveLayer is one active scene's root node tree at scene-local timestamp LocalT.
type ReactiveLayer struct {
	SceneID string        `json:"sceneId"`
	LocalT  float64       `json:"localT"`
	Root    *ReactiveNode `json:"root"`
}

// ReactiveNode is one layout-resolved 1080p node for direct 4K mygo painting.
type ReactiveNode struct {
	ID          string              `json:"id"`
	Kind        string              `json:"kind"`
	X           float64             `json:"x"`
	Y           float64             `json:"y"`
	W           float64             `json:"w"`
	H           float64             `json:"h"`
	Opacity     float64             `json:"opacity"`
	ScaleX      float64             `json:"scaleX"`
	ScaleY      float64             `json:"scaleY"`
	Rotation    float64             `json:"rotation"`
	RotateX     float64             `json:"rotateX,omitempty"`
	RotateY     float64             `json:"rotateY,omitempty"`
	Perspective float64             `json:"perspective,omitempty"`
	Fill        string              `json:"fill"`
	RadialGrad  *ReactiveRadialGrad `json:"radialGrad"`
	LinearGrad  *ReactiveLinearGrad `json:"linearGrad"`
	Stroke      string              `json:"stroke"`
	Shadows     []ReactiveShadow    `json:"shadows"`
	LineWidth   float64             `json:"lineWidth"`
	StrokeFirst bool                `json:"strokeFirst"`
	Radii       [4]float64          `json:"radii"`
	Clip        bool                `json:"clip"`
	CompOp      string              `json:"compOp"`
	Saturate    float64             `json:"saturate"`
	LineDash    []float64           `json:"lineDash"`
	DashOffset  float64             `json:"dashOffset"`
	PaperFlip   *bool               `json:"paperFlip"`
	Sides       int                 `json:"sides"`
	Spacing     float64             `json:"spacing"`
	Points      [][2]float64        `json:"points"`
	Bezier      []float64           `json:"bezier"`
	Start       float64             `json:"start"`
	End         float64             `json:"end"`
	StartOffset float64             `json:"startOffset"`
	EndOffset   float64             `json:"endOffset"`
	StartArrow  bool                `json:"startArrow"`
	EndArrow    bool                `json:"endArrow"`
	Closed      bool                `json:"closed"`
	LineCap     string              `json:"lineCap"`
	LineJoin    string              `json:"lineJoin"`
	D           string              `json:"d"`
	Text        string              `json:"text"`
	FontSize    float64             `json:"fontSize"`
	FontWeight  int                 `json:"fontWeight"`
	FontFamily  string              `json:"fontFamily"`
	LineHeight  float64             `json:"lineHeight"`
	TextAlign   string              `json:"textAlign"`
	TextWrap    string              `json:"textWrap"`
	Src         string              `json:"src"`
	Fit         string              `json:"fit"`
	Smoothing   bool                `json:"smoothing"`
	ShaderKind  string              `json:"shaderKind"`
	ShaderData  *ReactiveShaderData `json:"shaderData"`
	Atlas       *ReactiveAtlas      `json:"atlas"`
	CodeFrags   *ReactiveCodeFrags  `json:"codeFrags"`
	DrawOps     *ReactiveDrawOps    `json:"drawOps"`
	DrawCmds    []DrawCmd           `json:"drawCmds"`
	Effects     []BoxEffectSpec     `json:"effects,omitempty"`
	Mask        *ReactiveNode       `json:"mask,omitempty"`
	MaskMode    string              `json:"maskMode,omitempty"`
	Children    []*ReactiveNode     `json:"children"`
}

// ReactiveRadialGrad describes a GPU radial gradient fill on a reactive node.
type ReactiveRadialGrad struct {
	CX    float64          `json:"cx"`
	CY    float64          `json:"cy"`
	RX    float64          `json:"rx"`
	Stops []VectorGradStop `json:"stops"`
}

// ReactiveShadow describes one GPU drop shadow on a reactive node.
type ReactiveShadow struct {
	Color string  `json:"color"`
	Blur  float64 `json:"blur"`
	OX    float64 `json:"ox"`
	OY    float64 `json:"oy"`
}

// ReactiveShaderData carries strongly-typed uniforms for built-in Kage GPU shaders.
type ReactiveShaderData struct {
	// Background SDF shader uniforms
	CodeMatrix   []float64  `json:"codeMatrix"`
	DataMatrix   []float64  `json:"dataMatrix"`
	CodeFill     [4]float64 `json:"codeFill"`
	CodeStroke   [4]float64 `json:"codeStroke"`
	CodeBg       [4]float64 `json:"codeBg"`
	DataFill     [4]float64 `json:"dataFill"`
	DataStroke   [4]float64 `json:"dataStroke"`
	DataBg       [4]float64 `json:"dataBg"`
	Background   [4]float64 `json:"background"`
	BackgroundSd float64    `json:"backgroundSd"`
	CodeRadius   float64    `json:"codeRadius"`
	DataRadius   float64    `json:"dataRadius"`
	Order        float64    `json:"order"`
	Morph        float64    `json:"morph"`
	Shape        float64    `json:"shape"`
	Blur         float64    `json:"blur"`
	BinaryReveal float64    `json:"binaryReveal"`
	BinaryProg   float64    `json:"binaryProg"`
	HasBinary    bool       `json:"hasBinary"`

	// ShaderGraph 3D Simplex Noise preview uniforms
	Index float64 `json:"index"`
	Time  float64 `json:"time"`
}

// ReactiveAtlas specifies one sprite-sheet cell draw (e.g. jeff.png 8x10).
type ReactiveAtlas struct {
	Src   string `json:"src"`
	GridX int    `json:"gridX"`
	GridY int    `json:"gridY"`
	Index int    `json:"index"`
	Fill  string `json:"fill"`
}

// ReactiveCodeFrags holds pre-laid-out Motion-Canvas CodeCursor token fragments.
type ReactiveCodeFrags struct {
	FontFamily string             `json:"fontFamily"`
	FontSize   float64            `json:"fontSize"`
	FontWeight int                `json:"fontWeight"`
	OriginX    float64            `json:"originX"`
	OriginY    float64            `json:"originY"`
	Fragments  []ReactiveCodeFrag `json:"fragments"`
}

// ReactiveCodeFrag is one positioned, syntax-highlighted token run.
type ReactiveCodeFrag struct {
	Text  string  `json:"text"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Fill  string  `json:"fill"`
	Alpha float64 `json:"alpha"`
}

// ReactiveDrawOps holds procedural 2D vector commands emitted by Canvas.drawFn (Tetrahedron / Three).
type ReactiveDrawOps struct {
	GradRects []VectorGradRect `json:"gradRects"`
	Polys     []VectorPoly     `json:"polys"`
	GradPolys []VectorGradPoly `json:"gradPolys"`
	Lines     []VectorLine     `json:"lines"`
	Circles   []VectorCircle   `json:"circles"`
}

// VectorGradRect is an axis-aligned vertical linear-gradient quad (GPU-direct, zero path mask).
type VectorGradRect struct {
	X     float64          `json:"x"`
	Y     float64          `json:"y"`
	W     float64          `json:"w"`
	H     float64          `json:"h"`
	Stops []VectorGradStop `json:"stops"`
}

// VectorPoly is a solid-filled polygon.
type VectorPoly struct {
	Points [][2]float64 `json:"pts"`
	Fill   string       `json:"fill"`
	Blur   float64      `json:"blur"`
}

// VectorGradStop is one linear-gradient stop.
type VectorGradStop struct {
	Offset float64 `json:"o"`
	Color  string  `json:"c"`
}

// VectorGradPoly is a linear-gradient-filled polygon (used by Three lit faces).
type VectorGradPoly struct {
	Points [][2]float64     `json:"pts"`
	X0     float64          `json:"x0"`
	Y0     float64          `json:"y0"`
	X1     float64          `json:"x1"`
	Y1     float64          `json:"y1"`
	Stops  []VectorGradStop `json:"stops"`
}

// VectorLine is a 2D line segment with optional dash or vertical fade gradient.
type VectorLine struct {
	X0         float64   `json:"x0"`
	Y0         float64   `json:"y0"`
	X1         float64   `json:"x1"`
	Y1         float64   `json:"y1"`
	Color      string    `json:"color"`
	FadeFrom   string    `json:"fadeFrom"`
	FadeY0     float64   `json:"fadeY0"`
	FadeY1     float64   `json:"fadeY1"`
	Width      float64   `json:"width"`
	Dash       []float64 `json:"dash"`
	DashOffset float64   `json:"dashOffset"`
}

// VectorCircle is a filled 2D circle.
type VectorCircle struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	R     float64 `json:"r"`
	Color string  `json:"color"`
}

type gpuHostBox struct {
	host *motionGPUHost
}

func (b *gpuHostBox) ensure() (*motionGPUHost, error) {
	if b.host != nil {
		return b.host, nil
	}
	h, err := newMotionGPUHost()
	if err != nil {
		return nil, err
	}
	b.host = h
	return h, nil
}

func installReactiveHostGlobals(rt *moejs.Runtime, absDir string, gpuBox *gpuHostBox) {
	readAssetFn := rt.Function("__vvReadAssetText", 1, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) == 0 || absDir == "" {
			return moejs.String(""), nil
		}
		rel := strings.TrimSpace(args[0].String())
		if rel == "" {
			return moejs.String(""), nil
		}
		full := filepath.Clean(filepath.Join(absDir, filepath.FromSlash(rel)))
		rootPrefix := absDir + string(filepath.Separator)
		if full != absDir && !strings.HasPrefix(full, rootPrefix) {
			return moejs.String(""), fmt.Errorf("motion: asset %q escapes project root", rel)
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return moejs.String(""), nil
		}
		return moejs.String(string(data)), nil
	})
	_ = rt.SetGlobal("__vvReadAssetText", readAssetFn)

	imageSizeFn := rt.Function("__vvImageSize", 1, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) == 0 {
			return rt.ParseJSONString("[0,0]")
		}
		rel := strings.TrimSpace(args[0].String())
		w, h := imageConfigFromAsset(absDir, rel)
		return rt.ParseJSONString(fmt.Sprintf("[%d,%d]", w, h))
	})
	_ = rt.SetGlobal("__vvImageSize", imageSizeFn)

	_ = rt.SetGlobal("__vvVMID", moejs.Number(float64(nextMotionVMID.Add(1))))
	installDesignHostGlobals(rt)

	fileExistsFn := rt.Function("__vvFileExists", 1, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) == 0 || absDir == "" {
			return moejs.Bool(false), nil
		}
		rel := strings.TrimSpace(args[0].String())
		if rel == "" {
			return moejs.Bool(false), nil
		}
		full := filepath.Clean(filepath.Join(absDir, filepath.FromSlash(rel)))
		rootPrefix := absDir + string(filepath.Separator)
		if full != absDir && !strings.HasPrefix(full, rootPrefix) {
			return moejs.Bool(false), nil
		}
		info, err := os.Stat(full)
		return moejs.Bool(err == nil && !info.IsDir()), nil
	})
	_ = rt.SetGlobal("__vvFileExists", fileExistsFn)

	registerFontFn := rt.Function("__vvRegisterFont", 2, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) < 2 || absDir == "" {
			return moejs.Bool(false), nil
		}
		family := strings.TrimSpace(args[0].String())
		rel := strings.TrimSpace(args[1].String())
		if rel == "" {
			return moejs.Bool(false), nil
		}
		full := filepath.Clean(filepath.Join(absDir, filepath.FromSlash(rel)))
		rootPrefix := absDir + string(filepath.Separator)
		if full != absDir && !strings.HasPrefix(full, rootPrefix) {
			return moejs.Bool(false), nil
		}
		return moejs.Bool(registerProjectFontFile(full, family)), nil
	})
	_ = rt.SetGlobal("__vvRegisterFont", registerFontFn)

	_ = rt.SetGlobal("__vvMeasureText", rt.Function("__vvMeasureText", 3, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) < 2 {
			return moejs.Number(-1), nil
		}
		tracking := 0.0
		if len(args) >= 3 && !args[2].IsUndefined() {
			tracking, _ = strconv.ParseFloat(strings.TrimSpace(args[2].String()), 64)
		}
		if w, ok := coreTextMeasure(args[0].String(), args[1].String(), tracking); ok {
			return moejs.Number(w), nil
		}
		return moejs.Number(-1), nil
	}))

	// Preload authored stage size, fps, and poster time from project.meta (or *.meta) if present.
	if metaW, metaH, metaFPS, metaPoster := readProjectMetaStage(absDir); metaW > 0 && metaH > 0 {
		_ = rt.SetGlobal("__vvStageW", moejs.Number(float64(metaW)))
		_ = rt.SetGlobal("__vvStageH", moejs.Number(float64(metaH)))
		if metaFPS > 0 {
			_ = rt.SetGlobal("__vvStageFPS", moejs.Number(metaFPS))
		}
		if metaPoster > 0 {
			_ = rt.SetGlobal("__vvStagePoster", moejs.Number(metaPoster))
		}
	}

	installMotionGPUBridge(rt, absDir, gpuBox)
}

func evalReactiveFrameOnRuntime(ctx context.Context, rt *moejs.Runtime, tSecs float64, wantOutline bool) (*ReactiveFrame, error) {
	if rt == nil {
		return nil, nil
	}
	var frame *ReactiveFrame
	err := rt.RunContext(ctx, func(rt *moejs.Runtime) error {
		res, err := callReactiveFrame(rt, tSecs, wantOutline)
		if err != nil {
			return err
		}
		frame, err = decodeReactiveFrame(rt, res)
		return err
	})
	if err != nil {
		return nil, err
	}
	return frame, nil
}

func callReactiveFrame(rt *moejs.Runtime, tSecs float64, wantOutline bool) (moejs.Value, error) {
	globalObj := engine.ObjectValue(rt.Realm().Global)
	evalFn, err := rt.Get(globalObj, "__vvEvalFrame")
	if err != nil || evalFn.IsUndefined() || evalFn.IsNull() {
		return moejs.Undefined(), fmt.Errorf("motion: missing __vvEvalFrame on reactive runtime")
	}
	return rt.CallFunction(evalFn, moejs.Undefined(), moejs.Number(tSecs), moejs.Bool(wantOutline))
}

func decodeReactiveFrame(rt *moejs.Runtime, res moejs.Value) (*ReactiveFrame, error) {
	// moejs decodes plain frame trees directly and preserves JSON semantics for
	// values that need a conversion hook, including custom toJSON methods.
	var frame ReactiveFrame
	if err := rt.Unmarshal(res, &frame); err != nil {
		return nil, fmt.Errorf("motion: decode reactive frame: %w", err)
	}
	for i := range frame.Layers {
		applyReactiveNodeDefaults(frame.Layers[i].Root)
	}
	return &frame, nil
}

func (p *Project) lookupCachedFrame(tSecs, tol float64, wantOutline bool) *ReactiveFrame {
	if p == nil {
		return nil
	}
	p.frameCacheMu.Lock()
	defer p.frameCacheMu.Unlock()
	var best *ReactiveFrame
	bestDiff := tol
	for i := range p.reactiveCache {
		ent := &p.reactiveCache[i]
		if ent.frame == nil || (wantOutline && !ent.wantOutline) {
			continue
		}
		if d := math.Abs(ent.t - tSecs); d <= bestDiff {
			bestDiff = d
			best = ent.frame
		}
	}
	return best
}

func (p *Project) storeCachedFrame(tSecs float64, wantOutline bool, frame *ReactiveFrame) {
	if p == nil || frame == nil || p.closed.Load() {
		return
	}
	p.frameCacheMu.Lock()
	p.reactiveCache[p.reactiveCacheIdx] = reactiveFrameEntry{
		t:           tSecs,
		wantOutline: wantOutline,
		frame:       frame,
	}
	p.reactiveCacheIdx = (p.reactiveCacheIdx + 1) % len(p.reactiveCache)
	p.frameCacheMu.Unlock()
}

func (p *Project) evalReactiveFrame(tSecs float64, wantOutlineOpt ...bool) (*ReactiveFrame, error) {
	if p == nil || p.closed.Load() {
		return nil, nil
	}
	wantOutline := len(wantOutlineOpt) > 0 && wantOutlineOpt[0]
	if cached := p.lookupCachedFrame(tSecs, 1e-5, wantOutline); cached != nil {
		return cached, nil
	}

	p.evalMu.Lock()
	defer p.evalMu.Unlock()
	if p.closed.Load() || p.reactiveRT == nil {
		return nil, nil
	}
	if cached := p.lookupCachedFrame(tSecs, 1e-5, wantOutline); cached != nil {
		return cached, nil
	}

	frame, err := evalReactiveFrameOnRuntime(context.Background(), p.reactiveRT, tSecs, wantOutline)
	if err != nil || frame == nil {
		return nil, err
	}
	p.captureFrameLayerDefs(frame)
	p.storeCachedFrame(tSecs, wantOutline, frame)
	return frame, nil
}
