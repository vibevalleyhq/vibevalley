package motion

import (
	"context"
	"errors"
	"fmt"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/pkg/core"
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
		return moejs.Undefined(), errors.New("motion: missing __vvEvalFrame on reactive runtime")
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

func (p *Project) loadCachedBitmap(src string, pixelated bool) *ui.Bitmap {
	key := src
	if pixelated {
		key = "pix:" + src
	}
	p.assetMu.Lock()
	if p.bitmaps == nil {
		p.bitmaps = make(map[string]*ui.Bitmap)
	}
	if bm, ok := p.bitmaps[key]; ok {
		p.assetMu.Unlock()
		return bm
	}
	base, hasBase := p.bitmaps[src]
	p.assetMu.Unlock()

	if !hasBase {
		data, err := readAssetOrDataURI(p.Dir, src)
		if err != nil {
			return nil
		}
		var decoded *ui.Bitmap
		if strings.HasSuffix(strings.ToLower(src), ".svg") {
			if svgDoc, sErr := ui.ParseSVG(data); sErr == nil && svgDoc != nil {
				sw, sh := svgDoc.Size()
				iw, ih := max(64, int(math.Round(float64(sw)))), max(64, int(math.Round(float64(sh))))
				decoded = ui.NewBitmap(svgDoc.Image(iw, ih, nil))
			}
		} else {
			decoded, err = ui.DecodeBitmap(data)
			if err != nil {
				return nil
			}
		}
		if decoded == nil {
			return nil
		}
		p.assetMu.Lock()
		if p.closed.Load() || p.bitmaps == nil {
			p.assetMu.Unlock()
			return decoded
		}
		if existing, ok := p.bitmaps[src]; ok {
			base = existing
		} else {
			p.bitmaps[src] = decoded
			base = decoded
		}
		p.assetMu.Unlock()
	}
	if pixelated {
		p.assetMu.Lock()
		defer p.assetMu.Unlock()
		if p.bitmaps == nil {
			return base.Pixelated()
		}
		if existing, ok := p.bitmaps[key]; ok {
			return existing
		}
		pix := base.Pixelated()
		p.bitmaps[key] = pix
		return pix
	}
	return base
}

func (p *Project) loadCachedPath(d string) *ui.Path {
	p.assetMu.Lock()
	defer p.assetMu.Unlock()
	if p.svgPaths == nil {
		p.svgPaths = make(map[string]*ui.Path)
	}
	if path, ok := p.svgPaths[d]; ok {
		return path
	}
	parsed, err := ui.ParsePath(d)
	if err != nil {
		return nil
	}
	if len(p.svgPaths) >= 4096 {
		clear(p.svgPaths)
	}
	p.svgPaths[d] = parsed
	return parsed
}

func (p *Project) paintReactive(painter *ui.Painter, viewport ui.Rect, tSecs float64) {
	frame, err := p.evalReactiveFrame(tSecs, false)
	if err != nil || frame == nil {
		return
	}
	p.paintReactiveFrame(painter, viewport, frame, tSecs)
}

func (p *Project) paintReactiveFrame(painter *ui.Painter, viewport ui.Rect, frame *ReactiveFrame, tSecs float64) {
	p.paintReactiveFrameMode(painter, viewport, frame, tSecs, false)
}

func (p *Project) paintReactiveFrameMode(painter *ui.Painter, viewport ui.Rect, frame *ReactiveFrame, tSecs float64, live bool) {
	if frame == nil {
		return
	}
	p.paintMu.Lock()
	defer p.paintMu.Unlock()
	prevLive := p.livePaintMode
	p.livePaintMode = live
	defer func() { p.livePaintMode = prevLive }()

	p.resetFXCanvasArena()

	sw := float32(nonZero(frame.Width, float64(max(1, p.Stage.Width))))
	sh := float32(nonZero(frame.Height, float64(max(1, p.Stage.Height))))
	scale := min(viewport.W/sw, viewport.H/sh)
	if scale <= 0 {
		scale = 1
	}
	if live {
		p.flushPredecodedVideoBitmaps()
	} else {
		p.predecodeReactiveVideos(frame)
	}
	stageRect := ui.Rect{
		X: viewport.X + (viewport.W-sw*scale)*0.5,
		Y: viewport.Y + (viewport.H-sh*scale)*0.5,
		W: sw * scale,
		H: sh * scale,
	}
	bgCol, hasBG := ParseColor(p.Stage.Background)
	if !hasBG {
		bgCol = RGBAf{0.02, 0.016, 0.016, 1}
	}
	painter.Fill(viewport, bgCol.StyleColor(1), 0)

	painter.Clip(stageRect, 0, func() {
		centerX := stageRect.X + stageRect.W*0.5
		centerY := stageRect.Y + stageRect.H*0.5
		painter.Transform(ui.Translation(centerX, centerY), func() {
			for _, layer := range frame.Layers {
				if layer.Root != nil {
					p.paintReactiveNode(painter, layer.Root, scale, 1.0, 1.0)
				}
			}
		})
	})

	p.outlineMu.Lock()
	p.lastOutlineT = tSecs
	p.lastOutline = frame.Outline
	p.outlineMu.Unlock()
}

func (p *Project) paintReactiveNode(painter *ui.Painter, n *ReactiveNode, scale float32, parentAlpha, parentSat float64) {
	if n == nil {
		return
	}
	alpha := clamp01(parentAlpha * n.Opacity)
	if alpha <= 0.002 {
		return
	}
	sat := clamp01(parentSat * nonZero(n.Saturate, 1))
	sx := float32(n.ScaleX)
	sy := float32(n.ScaleY)
	if math.Abs(float64(sx)) < 1e-4 || math.Abs(float64(sy)) < 1e-4 {
		return
	}

	m := ui.Identity
	if sx != 1 || sy != 1 {
		m = m.Then(ui.Scaling(sx, sy))
	}
	if n.Rotation != 0 {
		m = m.Then(ui.Rotation(float32(n.Rotation)))
	}
	if n.X != 0 || n.Y != 0 {
		m = m.Then(ui.Translation(float32(n.X)*scale, float32(n.Y)*scale))
	}

	painter.Transform(m, func() {
		w := float32(n.W) * scale
		h := float32(n.H) * scale
		r := ui.Rect{X: -w * 0.5, Y: -h * 0.5, W: w, H: h}
		rad := float32(n.Radii[0]) * scale
		has25D := math.Abs(n.RotateX) > 1e-3 || math.Abs(n.RotateY) > 1e-3
		if len(n.Effects) > 0 && !has25D {
			p.paintNodeFrostedGlass(painter, r, rad, scale, n.Effects, alpha)
		}
		if nodeNeedsGPUCompositor(n) {
			p.paintReactiveNodeGPU(painter, n, scale, alpha, sat)
			return
		}
		p.paintReactiveNodeContent(painter, n, scale, alpha, sat)
	})
}

func (p *Project) paintReactiveNodeContent(painter *ui.Painter, n *ReactiveNode, scale float32, alpha, sat float64) {
	w := float32(n.W) * scale
	h := float32(n.H) * scale
	r := ui.Rect{X: -w * 0.5, Y: -h * 0.5, W: w, H: h}
	radii := [4]float32{
		float32(n.Radii[0]) * scale,
		float32(n.Radii[1]) * scale,
		float32(n.Radii[2]) * scale,
		float32(n.Radii[3]) * scale,
	}
	rad := radii[0]

	fillCol, hasFill := ParseColorCached(n.Fill)
	strokeCol, hasStroke := ParseColorCached(n.Stroke)
	sw := float32(n.LineWidth) * scale

	drawSelf := func() {
		switch n.Kind {
		case "rect", "layout", "node":
			if n.CompOp == "destination-out" {
				return
			}
			if n.PaperFlip != nil && w > 2 && h > 2 {
				outline, fold := buildPaperPath(r, scale, *n.PaperFlip, rad)
				if hasFill {
					painter.FillPath(outline, styleColorSat(fillCol, alpha, sat))
				}
				painter.StrokePath(fold, 6*scale, style.RGBA(10, 15, 14, float32(alpha*0.85)))
				return
			}
			drawRectStroke := func() {
				if !hasStroke || sw <= 0 || w <= 0 || h <= 0 {
					return
				}
				if len(n.LineDash) >= 2 {
					paintDashedRoundedRectGPU(painter, r, radii, sw, n.LineDash, n.DashOffset, scale, styleColorSat(strokeCol, alpha, sat))
				} else {
					painter.Border(r, styleColorSat(strokeCol, alpha, sat), sw, rad)
				}
			}
			drawRectFill := func() {
				if w <= 0 || h <= 0 {
					return
				}
				paintReactiveShadows(painter, r, rad, n.Shadows, scale, alpha)
				if n.LinearGrad != nil {
					paintReactiveLinearGrad(painter, r, rad, n.LinearGrad, alpha)
					return
				}
				if n.RadialGrad != nil {
					paintReactiveRadialGrad(painter, r, rad, n.RadialGrad, alpha)
					return
				}
				if !hasFill {
					return
				}
				if radii[0] == radii[1] && radii[1] == radii[2] && radii[2] == radii[3] {
					painter.Fill(r, styleColorSat(fillCol, alpha, sat), rad)
				} else {
					painter.FillRadii(r, radii, styleColorSat(fillCol, alpha, sat))
				}
			}
			if n.StrokeFirst {
				drawRectStroke()
				drawRectFill()
			} else {
				drawRectFill()
				drawRectStroke()
			}
		case "circle":
			cRad := min(w, h) * 0.5
			if cRad > 0 {
				paintReactiveShadows(painter, r, cRad, n.Shadows, scale, alpha)
				if n.RadialGrad != nil {
					paintReactiveRadialGrad(painter, r, cRad, n.RadialGrad, alpha)
				} else if hasFill {
					painter.Fill(r, styleColorSat(fillCol, alpha, sat), cRad)
				}
				if hasStroke && sw > 0 {
					painter.Border(r, styleColorSat(strokeCol, alpha, sat), sw, cRad)
				}
			}
		case "polygon":
			if w > 0 && h > 0 {
				poly := buildRoundedPolygonPath(r, n.Sides, rad)
				if hasFill {
					painter.FillPath(poly, styleColorSat(fillCol, alpha, sat))
				}
				if hasStroke && sw > 0 {
					painter.StrokePath(poly, sw, styleColorSat(strokeCol, alpha, sat))
				}
			}
		case "grid":
			paintReactiveGrid(painter, r, n, scale, alpha)
		case "line":
			paintReactivePolyline(painter, n, scale, alpha)
		case "cubicBezier":
			paintReactiveBezier(painter, n, scale, alpha)
		case "path":
			if n.D != "" {
				if path := p.loadCachedPath(n.D); path != nil {
					if n.End <= n.Start {
						return
					}
					if n.Start > 0 || n.End < 1 {
						// Trim mutates the path. Keep the cached geometry shared and untrimmed.
						local := *path
						path = local.Trim(float32(n.Start), float32(n.End))
					}
					painter.Transform(ui.Scaling(scale, scale), func() {
						drawStroke := func() {
							if hasStroke && n.LineWidth > 0 {
								painter.StrokePath(path, float32(n.LineWidth), styleColorSat(strokeCol, alpha, sat))
							}
						}
						drawFill := func() {
							if hasFill {
								painter.FillPath(path, styleColorSat(fillCol, alpha, sat))
							}
						}
						if n.StrokeFirst {
							drawStroke()
							drawFill()
						} else {
							drawFill()
							drawStroke()
						}
					})
				}
			}
		case "txt":
			p.paintReactiveText(painter, r, n, scale, alpha, sat)
		case "img":
			if n.Src != "" {
				if bm := p.loadCachedBitmap(n.Src, !n.Smoothing); bm != nil {
					bw, bh := bm.Size()
					dw, dh := w, h
					if dw <= 0 && dh <= 0 {
						dw = float32(bw) * scale
						dh = float32(bh) * scale
					} else if dw <= 0 && bh > 0 {
						dw = dh * float32(bw) / float32(bh)
					} else if dh <= 0 && bw > 0 {
						dh = dw * float32(bh) / float32(bw)
					}
					dst := ui.Rect{X: -dw * 0.5, Y: -dh * 0.5, W: dw, H: dh}
					paintReactiveShadows(painter, dst, rad, n.Shadows, scale, alpha)
					fit := ui.Contain
					if strings.EqualFold(n.Fit, "cover") {
						fit = ui.Cover
					}
					drawImg := func() {
						if fit == ui.Cover {
							painter.Image(bm, dst, ui.Cover)
						} else {
							painter.ImageRegion(bm, ui.Rect{W: float32(bw), H: float32(bh)}, dst)
						}
					}
					if rad > 0.5 {
						painter.Clip(dst, min(rad, min(dw, dh)*0.5), drawImg)
					} else {
						drawImg()
					}
				}
			}
		case "atlas":
			p.paintReactiveAtlas(painter, r, n.Atlas, scale, alpha, sat, rad)
		case "codeFrags":
			p.paintReactiveCodeFrags(painter, n.CodeFrags, scale, alpha)
		case "shader":
			p.paintReactiveShader(painter, r, n.ShaderKind, n.ShaderData, rad)
		case "canvas":
			paintVectorDrawOps(painter, 0, 0, scale, n.DrawOps, alpha)
		case "canvas2d":
			if rad > 0.5 && w > 0 && h > 0 {
				painter.Clip(r, min(rad, min(w, h)*0.5), func() {
					p.paintDrawCmds(painter, n.DrawCmds, scale, float32(n.W), float32(n.H), alpha)
				})
			} else {
				p.paintDrawCmds(painter, n.DrawCmds, scale, float32(n.W), float32(n.H), alpha)
			}
		}
	}

	drawSelf()

	if len(n.Children) == 0 {
		return
	}
	drawKids := func() {
		for _, ch := range n.Children {
			p.paintReactiveNode(painter, ch, scale, alpha, sat)
		}
	}
	if n.PaperFlip != nil && w > 2 && h > 2 {
		outline, _ := buildPaperPath(r, scale, *n.PaperFlip, rad)
		painter.ClipPath(outline, drawKids)
	} else if n.Clip && n.Kind == "line" && len(n.Points) >= 3 {
		painter.ClipPath(buildPolylineClipPath(n, scale), drawKids)
	} else if n.Clip && (n.Kind == "rect" || n.Kind == "layout" || n.Kind == "node") {
		if w > 0 && h > 0 {
			painter.Clip(r, rad, drawKids)
		}
	} else {
		drawKids()
	}
}

func (p *Project) paintReactiveText(painter *ui.Painter, r ui.Rect, n *ReactiveNode, scale float32, alpha, sat float64) {
	if n.Text == "" {
		return
	}
	col, ok := ParseColorCached(n.Fill)
	if !ok {
		col = RGBAf{1, 1, 1, 0.85}
	}
	if n.CompOp == "destination-out" {
		col = RGBAf{0.02, 0.02, 0.02, 1}
	}
	fs := max(float32(6), float32(nonZero(n.FontSize, 28))*scale)
	fw := n.FontWeight
	if fw < 100 || fw > 900 {
		fw = 700
	}
	if paintReactiveTextCoreText(painter, r, n, col, fs, fw, scale, alpha, sat) {
		return
	}
	maxW := max(float32(32), r.W)
	if r.W <= 0 || n.TextWrap == "pre" {
		maxW = 4096 * scale
	}
	lay := p.shapeTextCached(painter, n.Text, n.FontFamily, fs, fw, maxW)
	tx := r.X
	switch strings.ToLower(n.TextAlign) {
	case "center":
		tx = r.X + (r.W-lay.width)*0.5
	case "right":
		tx = r.X + r.W - lay.width
	}
	ty := r.Y + max(float32(0), (r.H-lay.height)*0.5)
	lay.draw(painter, tx, ty, styleColorSat(col, alpha, sat))
}

func (p *Project) paintReactiveAtlas(painter *ui.Painter, r ui.Rect, a *ReactiveAtlas, scale float32, alpha, sat float64, rad float32) {
	if a == nil || a.Src == "" || a.GridX <= 0 || a.GridY <= 0 {
		return
	}
	if fc, ok := ParseColor(a.Fill); ok && fc.A > 0.002 {
		painter.Fill(r, styleColorSat(fc, alpha, sat), rad)
	}
	bm := p.loadCachedBitmap(a.Src, true)
	if bm == nil {
		return
	}
	bw, bh := bm.Size()
	cellW := float32(bw) / float32(a.GridX)
	cellH := float32(bh) / float32(a.GridY)
	cell := max(0, a.Index)
	col := cell % a.GridX
	row := cell / a.GridX
	srcR := ui.Rect{X: float32(col) * cellW, Y: float32(row) * cellH, W: cellW, H: cellH}
	painter.Clip(r, rad, func() {
		painter.ImageRegion(bm, srcR, r, ui.ImageOptions{
			Tint: style.RGBA(255, 255, 255, float32(clamp01(alpha))),
		})
	})
}

func (p *Project) paintReactiveCodeFrags(painter *ui.Painter, cf *ReactiveCodeFrags, scale float32, alpha float64) {
	if cf == nil || len(cf.Fragments) == 0 {
		return
	}
	fs := max(float32(6), float32(nonZero(cf.FontSize, 24))*scale)
	fw := cf.FontWeight
	if fw < 100 || fw > 900 {
		fw = 500
	}
	fam := cf.FontFamily
	if fam == "" {
		fam = "JetBrains Mono"
	}
	ox := float32(cf.OriginX) * scale
	oy := float32(cf.OriginY) * scale
	maxW := 3840 * scale
	for _, f := range cf.Fragments {
		fa := clamp01(alpha * f.Alpha)
		if fa <= 0.004 || f.Text == "" {
			continue
		}
		col, ok := ParseColorCached(f.Fill)
		if !ok {
			col = RGBAf{0.86, 0.85, 0.80, 1}
		}
		lay := p.shapeTextCached(painter, f.Text, fam, fs, fw, maxW)
		lay.draw(painter, ox+float32(f.X)*scale, oy+float32(f.Y)*scale, col.StyleColor(fa))
	}
}

// PrefetchFrame warms upcoming images and video streams on an isolated runtime.
// The preview thread skips a tick if the primary runtime is evaluating a frame.
func (p *Project) PrefetchFrame(tSecs float64) {
	if p == nil || p.closed.Load() || tSecs < 0 || !p.prefetchBusy.CompareAndSwap(0, 1) {
		return
	}
	// The busy flag owns the schedule until the background pass completes.
	linked := p.schedulePrefetch(time.Now().UnixNano())
	if linked == nil {
		p.prefetchBusy.Store(0)
		return
	}
	tg := core.NewTaskGroup(context.Background())
	tg.Go("motion-prefetch-frame", func(ctx context.Context) {
		defer p.prefetchBusy.Store(0)
		p.prefetchMu.Lock()
		defer p.prefetchMu.Unlock()
		if p.closed.Load() {
			return
		}
		if p.prefetchRT == nil {
			rt, err := p.spawnEvalWorker(ctx, linked)
			if err != nil {
				return
			}
			p.prefetchRT = rt
		}
		times, count := prefetchTimes(tSecs, p.Stage.Duration, p.prefetchIdle)
		success := true
		for i, target := range times[:count] {
			if p.closed.Load() {
				return
			}
			fr, err := evalReactiveFrameOnRuntime(ctx, p.prefetchRT, target, false)
			if err != nil || fr == nil {
				success = false
				continue
			}
			// Layer keys belong to this VM. Walk inline children for assets without
			// storing unused definitions in the primary renderer's bounded cache.
			lead := -1.0
			if i == 0 {
				lead = max(0.0, target-tSecs)
			}
			p.prewarmFrameAssetsWithLead(fr, lead)
		}
		p.prefetchIdle = success && !p.hasPrefetchMedia()
	})
}

func (p *Project) hasPrefetchMedia() bool {
	p.assetMu.Lock()
	defer p.assetMu.Unlock()
	// Both caches are created lazily on the first media request, even on a miss.
	return p.bitmaps != nil || p.videoCache != nil
}

func (p *Project) schedulePrefetch(nowNano int64) *moejs.Module {
	elapsed := time.Duration(nowNano - p.lastPrefetchAt)
	if elapsed < 45*time.Millisecond {
		return nil
	}
	// Keep probing procedural scenes for dynamically introduced media. A first
	// request on the primary renderer also restores full lookahead immediately.
	if p.prefetchIdle && p.hasPrefetchMedia() {
		p.prefetchIdle = false
	}
	if p.prefetchIdle && elapsed < 150*time.Millisecond {
		return nil
	}
	if !p.evalMu.TryLock() {
		return nil
	}
	defer p.evalMu.Unlock()
	linked := p.parallelModuleLocked()
	if linked != nil {
		p.lastPrefetchAt = nowNano
	}
	return linked
}

// The first target also warms video. Keep it when offsets collapse at the end.
func prefetchTimes(t, duration float64, idle bool) ([3]float64, int) {
	times := [3]float64{t + 0.25, t + 0.02, t + 0.65}
	if duration > 0 {
		for i := range times {
			times[i] = min(times[i], duration)
		}
	}
	if idle || times[0] == times[1] {
		return times, 1
	}
	if times[0] == times[2] {
		return times, 2
	}
	return times, len(times)
}

func (p *Project) prewarmFrameAssets(frame *ReactiveFrame) {
	p.prewarmFrameAssetsWithLead(frame, 0)
}

func (p *Project) prewarmFrameAssetsWithLead(frame *ReactiveFrame, leadSecs float64) {
	if p == nil || frame == nil || p.closed.Load() {
		return
	}
	for i := range frame.Layers {
		p.prewarmNodeAssets(frame.Layers[i].Root, leadSecs)
	}
}

func (p *Project) prewarmNodeAssets(n *ReactiveNode, leadSecs float64) {
	if n == nil || p.closed.Load() {
		return
	}
	if n.Src != "" && n.Kind != "video" {
		_ = p.loadCachedBitmap(n.Src, !n.Smoothing && n.Kind == "img")
	}
	if len(n.DrawCmds) > 0 {
		p.prewarmCmdAssets(n.DrawCmds, leadSecs)
	}
	for i := range n.Children {
		p.prewarmNodeAssets(n.Children[i], leadSecs)
	}
}

func (p *Project) prewarmCmdAssets(cmds []DrawCmd, leadSecs float64) {
	for i := range cmds {
		if p.closed.Load() {
			return
		}
		c := &cmds[i]
		if c.Op == "image" && c.ImgSrc != "" {
			pixelated := c.Smooth != nil && !*c.Smooth
			_ = p.loadCachedBitmap(c.ImgSrc, pixelated)
		} else if c.Op == "video" && c.ImgSrc != "" && leadSecs >= 0 {
			p.prewarmVideoCmd(c, leadSecs)
		}
		if len(c.Children) > 0 {
			p.prewarmCmdAssets(c.Children, leadSecs)
		}
	}
}

// Hold evalMu while checking the primary VM's lazy GPU host and taking a
// snapshot of the linked module. Close clears the module under the same lock.
func (p *Project) parallelModuleLocked() *moejs.Module {
	if p.closed.Load() || p.linkedMod == nil {
		return nil
	}
	p.assetMu.Lock()
	defer p.assetMu.Unlock()
	if p.gpuBox != nil && p.gpuBox.host != nil {
		return nil
	}
	return p.linkedMod
}

func (p *Project) parallelModule() *moejs.Module {
	if p == nil {
		return nil
	}
	p.evalMu.Lock()
	defer p.evalMu.Unlock()
	return p.parallelModuleLocked()
}

func (p *Project) canParallelizeExport() bool {
	return p.parallelModule() != nil
}

func (p *Project) spawnEvalWorker(ctx context.Context, linked *moejs.Module) (*moejs.Runtime, error) {
	rt := moejs.NewRuntime(moejs.Options{
		MemoryLimit:        defaultRuntimeMemLim,
		DisableDynamicCode: true,
		TimeZone:           time.UTC,
	})
	installReactiveHostGlobals(rt, p.Dir, nil)
	err := rt.RunContext(ctx, func(rt *moejs.Runtime) error {
		return rt.Load(linked)
	})
	if err != nil {
		return nil, err
	}
	return rt, nil
}

type parallelFramePipeline struct {
	tg      *core.TaskGroup
	window  chan struct{}
	results []chan *ReactiveFrame
}

func (p *Project) startParallelExportPipeline(parentCtx context.Context, startSecs, fps float64, totalFrames int) *parallelFramePipeline {
	if totalFrames < 4 || !p.canParallelizeExport() {
		return nil
	}
	// Warm frame 0 on primary runtime first to confirm no lazy GPU pass target was allocated.
	if _, err := p.evalReactiveFrame(startSecs, false); err != nil {
		return nil
	}
	linked := p.parallelModule()
	if linked == nil {
		return nil
	}

	workers := min(max(2, runtime.NumCPU()), 6, totalFrames)
	tg := core.NewTaskGroup(parentCtx)

	runtimes := make([]*moejs.Runtime, 0, workers)
	for range workers {
		rt, err := p.spawnEvalWorker(tg.Context(), linked)
		if err != nil {
			tg.Shutdown(50 * time.Millisecond)
			return nil
		}
		runtimes = append(runtimes, rt)
	}

	results := make([]chan *ReactiveFrame, totalFrames)
	for i := range results {
		results[i] = make(chan *ReactiveFrame, 1)
	}

	// Bounded sliding window semaphore prevents unbounded RAM usage on long 60fps exports.
	window := make(chan struct{}, workers*3)
	jobs := make(chan int, workers*2)

	pipe := &parallelFramePipeline{
		tg:      tg,
		window:  window,
		results: results,
	}

	tg.Go("motion-export-feeder", func(ctx context.Context) {
		defer close(jobs)
		for idx := range totalFrames {
			select {
			case <-ctx.Done():
				return
			case window <- struct{}{}:
			}
			select {
			case <-ctx.Done():
				return
			case jobs <- idx:
			}
		}
	})

	for wi, workerRT := range runtimes {
		rt := workerRT
		tg.Go(fmt.Sprintf("motion-export-worker-%d", wi), func(ctx context.Context) {
			for idx := range jobs {
				if ctx.Err() != nil {
					close(results[idx])
					continue
				}
				tNow := startSecs + float64(idx)/fps
				fr, _ := evalReactiveFrameOnRuntime(ctx, rt, tNow, false)
				p.captureFrameLayerDefs(fr)
				p.prewarmFrameAssets(fr)
				results[idx] <- fr
				close(results[idx])
			}
		})
	}
	return pipe
}

func (pf *parallelFramePipeline) take(frameIdx int) *ReactiveFrame {
	if pf == nil || frameIdx < 0 || frameIdx >= len(pf.results) {
		return nil
	}
	fr, ok := <-pf.results[frameIdx]
	if ok || fr != nil {
		select {
		case <-pf.window:
		default:
		}
	}
	return fr
}

func (pf *parallelFramePipeline) close() {
	if pf == nil || pf.tg == nil {
		return
	}
	pf.tg.Shutdown(2 * time.Second)
}
