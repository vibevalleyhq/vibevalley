package motion

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/pkg/shiki"
)

var (
	vvScene2DModOnce sync.Once
	vvScene2DMod     *moejs.Module
	vvScene2DModErr  error
)

func getVVScene2DModule() (*moejs.Module, error) {
	vvScene2DModOnce.Do(func() {
		vvScene2DMod, vvScene2DModErr = moejs.CompileTS("vv:motion/2d", vvScene2DCoreTS+"\n"+vvScene2DNodesTS+"\n"+vvScene2DLayoutTS)
	})
	return vvScene2DMod, vvScene2DModErr
}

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
	DollyCmds   []DollyDrawCmd      `json:"dollyCmds"`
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

type shikiTokenOut struct {
	Content string `json:"content"`
	Color   string `json:"color,omitempty"`
}

var (
	shikiHostMu    sync.RWMutex
	shikiHostCache = make(map[string]string)
)

type gpuHostBox struct {
	host *dollyGPUHost
}

func (b *gpuHostBox) ensure() (*dollyGPUHost, error) {
	if b.host != nil {
		return b.host, nil
	}
	h, err := newDollyGPUHost()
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

	shikiFn := rt.Function("__vvShikiTokens", 2, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) < 2 {
			return rt.ParseJSONString("[]")
		}
		code := args[0].String()
		lang := strings.TrimSpace(args[1].String())
		if lang == "" {
			lang = "plaintext"
		}
		cacheKey := lang + "\x00" + code
		shikiHostMu.RLock()
		cached, ok := shikiHostCache[cacheKey]
		shikiHostMu.RUnlock()
		if ok {
			return rt.ParseJSONString(cached)
		}

		hc, _ := shiki.DefaultHighlighter().Highlight(code, lang, shiki.ThemeVitesseDark)
		var out [][]shikiTokenOut
		if hc == nil {
			for ln := range strings.SplitSeq(code, "\n") {
				if ln == "" {
					out = append(out, []shikiTokenOut{})
				} else {
					out = append(out, []shikiTokenOut{{Content: ln}})
				}
			}
		} else {
			out = make([][]shikiTokenOut, len(hc.Lines))
			for i, ln := range hc.Lines {
				row := make([]shikiTokenOut, 0, len(ln.Tokens))
				for _, tok := range ln.Tokens {
					col := ""
					if tok.HasColor {
						col = fmt.Sprintf("#%02x%02x%02x", tok.Color.R, tok.Color.G, tok.Color.B)
					}
					row = append(row, shikiTokenOut{Content: tok.Text, Color: col})
				}
				out[i] = row
			}
		}
		b, err := json.Marshal(out)
		if err != nil {
			return rt.ParseJSONString("[]")
		}
		s := string(b)
		shikiHostMu.Lock()
		if len(shikiHostCache) > 4000 {
			shikiHostCache = make(map[string]string)
		}
		shikiHostCache[cacheKey] = s
		shikiHostMu.Unlock()
		return rt.ParseJSONString(s)
	})
	_ = rt.SetGlobal("__vvShikiTokens", shikiFn)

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
		data, err := os.ReadFile(full)
		if err != nil || len(data) == 0 {
			return moejs.Bool(false), nil
		}
		if family == "" {
			family = strings.TrimSuffix(filepath.Base(full), filepath.Ext(full))
		}
		registerCoreTextFontFile(full)
		if ui.RegisterFont(data, family) == nil {
			markFontFamilyRegistered(family)
		}
		return moejs.Bool(true), nil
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

	// Preload authored stage size & fps from project.meta (or *.meta) if present.
	if metaW, metaH, metaFPS := readProjectMetaStage(absDir); metaW > 0 && metaH > 0 {
		_ = rt.SetGlobal("__vvStageW", moejs.Number(float64(metaW)))
		_ = rt.SetGlobal("__vvStageH", moejs.Number(float64(metaH)))
		if metaFPS > 0 {
			_ = rt.SetGlobal("__vvStageFPS", moejs.Number(metaFPS))
		}
	}

	valFloat := func(v engine.Value) float64 {
		f, _ := strconv.ParseFloat(strings.TrimSpace(v.String()), 64)
		return f
	}

	// Phase 2: Live Metal GPU host functions & video probe.
	_ = rt.SetGlobal("__vvGPUCreateTarget", rt.Function("__vvGPUCreateTarget", 5, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || len(args) < 2 {
			return moejs.Number(0), nil
		}
		h, err := gpuBox.ensure()
		if err != nil {
			return moejs.Number(0), nil
		}
		w := int(valFloat(args[0]))
		ht := int(valFloat(args[1]))
		format := "half"
		if len(args) >= 3 && !args[2].IsUndefined() {
			format = args[2].String()
		}
		lw, lh := w, ht
		if len(args) >= 5 && !args[3].IsUndefined() && !args[4].IsUndefined() {
			if v := int(valFloat(args[3])); v > 0 {
				lw = v
			}
			if v := int(valFloat(args[4])); v > 0 {
				lh = v
			}
		}
		id, err := h.CreateTargetLogical(w, ht, format, lw, lh)
		if err != nil {
			return moejs.Number(0), nil
		}
		return moejs.Number(float64(id)), nil
	}))

	_ = rt.SetGlobal("__vvGPUClearTarget", rt.Function("__vvGPUClearTarget", 5, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || gpuBox.host == nil || len(args) < 5 {
			return engine.Undefined(), nil
		}
		_ = gpuBox.host.ClearTarget(int(valFloat(args[0])), valFloat(args[1]), valFloat(args[2]), valFloat(args[3]), valFloat(args[4]))
		return engine.Undefined(), nil
	}))

	_ = rt.SetGlobal("__vvGPUCompilePass", rt.Function("__vvGPUCompilePass", 3, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || len(args) < 1 {
			return moejs.String("ERR:missing shader source"), nil
		}
		h, err := gpuBox.ensure()
		if err != nil {
			return moejs.String("ERR:" + err.Error()), nil
		}
		src := args[0].String()
		uJSON, inJSON := "", ""
		if len(args) >= 2 && !args[1].IsUndefined() {
			uJSON = args[1].String()
		}
		if len(args) >= 3 && !args[2].IsUndefined() {
			inJSON = args[2].String()
		}
		id, err := h.CompilePass(src, uJSON, inJSON)
		if err != nil {
			return moejs.String("ERR:" + err.Error()), nil
		}
		return moejs.Number(float64(id)), nil
	}))

	_ = rt.SetGlobal("__vvGPUCompileBuiltin", rt.Function("__vvGPUCompileBuiltin", 2, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || len(args) < 2 {
			return rt.ParseJSONString("[0,0]")
		}
		h, err := gpuBox.ensure()
		if err != nil {
			return rt.ParseJSONString("[0,0]")
		}
		pid, nid, err := h.CompileBuiltinShader(args[0].String(), args[1].String())
		if err != nil {
			return rt.ParseJSONString("[0,0]")
		}
		return rt.ParseJSONString(fmt.Sprintf("[%d,%d]", pid, nid))
	}))

	_ = rt.SetGlobal("__vvGPURenderPass", rt.Function("__vvGPURenderPass", 5, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || gpuBox.host == nil || len(args) < 2 {
			return engine.Undefined(), nil
		}
		uJSON, inJSON, blend := "", "", "replace"
		if len(args) >= 3 && !args[2].IsUndefined() {
			uJSON = args[2].String()
		}
		if len(args) >= 4 && !args[3].IsUndefined() {
			inJSON = args[3].String()
		}
		if len(args) >= 5 && !args[4].IsUndefined() {
			blend = args[4].String()
		}
		_ = gpuBox.host.RenderPass(int(valFloat(args[0])), int(valFloat(args[1])), uJSON, inJSON, blend)
		return engine.Undefined(), nil
	}))

	_ = rt.SetGlobal("__vvGPULoadLayer", rt.Function("__vvGPULoadLayer", 6, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || gpuBox.host == nil || len(args) < 4 {
			return engine.Undefined(), nil
		}
		targetID := int(valFloat(args[0]))
		w := int(valFloat(args[1]))
		ht := int(valFloat(args[2]))
		cmdsJSON := args[3].String()
		decodeSRGB := true
		if len(args) >= 5 && args[4].String() == "false" {
			decodeSRGB = false
		}
		unpremult := len(args) >= 6 && args[5].String() == "true"
		var cmds []DollyDrawCmd
		if json.Unmarshal([]byte(cmdsJSON), &cmds) == nil && w > 0 && ht > 0 {
			if img, err := rasterizeDollyLayer(absDir, w, ht, cmds); err == nil && img != nil {
				if unpremult {
					for i := 0; i < len(img.Pix); i += 4 {
						a := img.Pix[i+3]
						if a > 0 && a < 255 {
							ai := int(a)
							img.Pix[i] = uint8(min(255, (int(img.Pix[i])*255+ai/2)/ai))
							img.Pix[i+1] = uint8(min(255, (int(img.Pix[i+1])*255+ai/2)/ai))
							img.Pix[i+2] = uint8(min(255, (int(img.Pix[i+2])*255+ai/2)/ai))
						}
					}
				}
				_ = gpuBox.host.UploadRGBA(targetID, img, decodeSRGB)
			}
		}
		return engine.Undefined(), nil
	}))

	_ = rt.SetGlobal("__vvGPUUploadFloats", rt.Function("__vvGPUUploadFloats", 2, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || gpuBox.host == nil || len(args) < 2 {
			return engine.Undefined(), nil
		}
		targetID := int(valFloat(args[0]))
		var nums []float32
		if json.Unmarshal([]byte(args[1].String()), &nums) == nil && len(nums) > 0 {
			_ = gpuBox.host.UploadFloats(targetID, nums)
		}
		return engine.Undefined(), nil
	}))

	_ = rt.SetGlobal("__vvGPUCompileMesh", rt.Function("__vvGPUCompileMesh", 3, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || len(args) < 1 {
			return moejs.Number(0), nil
		}
		h, err := gpuBox.ensure()
		if err != nil {
			return moejs.String("ERR:" + err.Error()), nil
		}
		src := args[0].String()
		uJSON, inJSON := "[]", "[]"
		if len(args) >= 2 && !args[1].IsUndefined() {
			uJSON = args[1].String()
		}
		if len(args) >= 3 && !args[2].IsUndefined() {
			inJSON = args[2].String()
		}
		id, err := h.CompileMesh(src, uJSON, inJSON)
		if err != nil {
			return moejs.String("ERR:" + err.Error()), nil
		}
		return moejs.Number(float64(id)), nil
	}))

	_ = rt.SetGlobal("__vvGPUUploadBuffer", rt.Function("__vvGPUUploadBuffer", 1, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || len(args) < 1 {
			return moejs.Number(0), nil
		}
		h, err := gpuBox.ensure()
		if err != nil {
			return moejs.Number(0), nil
		}
		raw := args[0].String()
		var nums []float32
		if strings.HasPrefix(raw, "B64:") {
			b, decErr := base64.StdEncoding.DecodeString(raw[4:])
			if decErr != nil || len(b) < 4 {
				return moejs.Number(0), nil
			}
			nums = make([]float32, len(b)/4)
			for i := range nums {
				nums[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
			}
		} else if json.Unmarshal([]byte(raw), &nums) != nil || len(nums) == 0 {
			return moejs.Number(0), nil
		}
		id, err := h.UploadBuffer(nums)
		if err != nil {
			return moejs.Number(0), nil
		}
		return moejs.Number(float64(id)), nil
	}))

	_ = rt.SetGlobal("__vvGPUUploadUint32Buffer", rt.Function("__vvGPUUploadUint32Buffer", 1, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || len(args) < 1 {
			return moejs.Number(0), nil
		}
		h, err := gpuBox.ensure()
		if err != nil {
			return moejs.Number(0), nil
		}
		raw := args[0].String()
		var nums []uint32
		if strings.HasPrefix(raw, "B64:") {
			b, decErr := base64.StdEncoding.DecodeString(raw[4:])
			if decErr != nil || len(b) < 4 {
				return moejs.Number(0), nil
			}
			nums = make([]uint32, len(b)/4)
			for i := range nums {
				nums[i] = binary.LittleEndian.Uint32(b[i*4:])
			}
		} else if json.Unmarshal([]byte(raw), &nums) != nil || len(nums) == 0 {
			return moejs.Number(0), nil
		}
		id, err := h.UploadUint32Buffer(nums)
		if err != nil {
			return moejs.Number(0), nil
		}
		return moejs.Number(float64(id)), nil
	}))

	_ = rt.SetGlobal("__vvGPUDrawMesh", rt.Function("__vvGPUDrawMesh", 12, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || gpuBox.host == nil || len(args) < 8 {
			return engine.Undefined(), nil
		}
		uJSON, inJSON, blend := "[]", "[]", "replace"
		depthWrite := true
		if len(args) >= 9 && !args[8].IsUndefined() {
			uJSON = args[8].String()
		}
		if len(args) >= 10 && !args[9].IsUndefined() {
			inJSON = args[9].String()
		}
		if len(args) >= 11 && !args[10].IsUndefined() {
			blend = args[10].String()
		}
		if len(args) >= 12 && args[11].String() == "false" {
			depthWrite = false
		}
		_ = gpuBox.host.DrawMesh(
			int(valFloat(args[0])), int(valFloat(args[1])),
			int(valFloat(args[2])), int(valFloat(args[3])),
			int(valFloat(args[4])), int(valFloat(args[5])),
			int(valFloat(args[6])), int(valFloat(args[7])),
			uJSON, inJSON, blend, depthWrite,
		)
		return engine.Undefined(), nil
	}))

	_ = rt.SetGlobal("__vvRasterLayerPixels", rt.Function("__vvRasterLayerPixels", 3, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) < 3 {
			return rt.ParseJSONString("[]")
		}
		w := int(valFloat(args[0]))
		ht := int(valFloat(args[1]))
		var cmds []DollyDrawCmd
		if json.Unmarshal([]byte(args[2].String()), &cmds) != nil || w <= 0 || ht <= 0 {
			return rt.ParseJSONString("[]")
		}
		img, err := rasterizeDollyLayer(absDir, w, ht, cmds)
		if err != nil || img == nil {
			return rt.ParseJSONString("[]")
		}
		out := make([]int, len(img.Pix))
		for i, b := range img.Pix {
			out[i] = int(b)
		}
		jb, err := json.Marshal(out)
		if err != nil {
			return rt.ParseJSONString("[]")
		}
		return rt.ParseJSONString(string(jb))
	}))

	_ = rt.SetGlobal("__vvVideoProbe", rt.Function("__vvVideoProbe", 1, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) == 0 || absDir == "" {
			return rt.ParseJSONString("[1920,1080,10,30]")
		}
		rel := strings.TrimSpace(args[0].String())
		full := resolveAssetPath(absDir, rel)
		vc := newVideoDecoderCache()
		m := vc.probe(full)
		return rt.ParseJSONString(fmt.Sprintf("[%d,%d,%.4f,%.4f]", m.Width, m.Height, m.Duration, m.FPS))
	}))
}

func (p *Project) evalReactiveFrame(tSecs float64, wantOutlineOpt ...bool) (*ReactiveFrame, error) {
	if p == nil || p.reactiveRT == nil {
		return nil, nil
	}
	wantOutline := len(wantOutlineOpt) > 0 && wantOutlineOpt[0]
	p.evalMu.Lock()
	defer p.evalMu.Unlock()

	for i := range p.reactiveCache {
		ent := &p.reactiveCache[i]
		if ent.frame != nil && math.Abs(ent.t-tSecs) < 1e-5 && (!wantOutline || ent.wantOutline) {
			return ent.frame, nil
		}
	}

	var jsonBytes []byte
	err := p.reactiveRT.RunContext(context.Background(), func(rt *moejs.Runtime) error {
		globalObj := engine.ObjectValue(rt.Realm().Global)
		evalFn, err := rt.Get(globalObj, "__vvEvalFrame")
		if err != nil || evalFn.IsUndefined() || evalFn.IsNull() {
			return fmt.Errorf("motion: missing __vvEvalFrame on reactive runtime")
		}
		argT, err := rt.FromGo(tSecs)
		if err != nil {
			return err
		}
		argOut, err := rt.FromGo(wantOutline)
		if err != nil {
			return err
		}
		res, err := rt.CallFunction(evalFn, engine.Undefined(), argT, argOut)
		if err != nil {
			return err
		}
		out, err := rt.AppendJSON(nil, res)
		if err != nil {
			return err
		}
		jsonBytes = out
		return nil
	})
	if err != nil {
		return nil, err
	}

	var frame ReactiveFrame
	if err := json.Unmarshal(jsonBytes, &frame); err != nil {
		return nil, fmt.Errorf("motion: decode reactive frame: %w", err)
	}
	for i := range frame.Layers {
		applyReactiveNodeDefaults(frame.Layers[i].Root)
	}
	p.reactiveCache[p.reactiveCacheIdx] = reactiveFrameEntry{
		t:           tSecs,
		wantOutline: wantOutline,
		frame:       &frame,
	}
	p.reactiveCacheIdx = (p.reactiveCacheIdx + 1) % len(p.reactiveCache)
	return &frame, nil
}
