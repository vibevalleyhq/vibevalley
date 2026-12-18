package motion

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/shiki"
)

var (
	gpuDecodedImgMu    sync.Mutex
	gpuDecodedImgCache = make(map[string]*image.RGBA, 64)
)

func loadCachedRGBAImage(absDir, relSrc string) *image.RGBA {
	full := resolveAssetPath(absDir, relSrc)
	gpuDecodedImgMu.Lock()
	if img, ok := gpuDecodedImgCache[full]; ok {
		gpuDecodedImgMu.Unlock()
		return img
	}
	gpuDecodedImgMu.Unlock()

	data, err := readAssetOrDataURI(absDir, relSrc)
	if err != nil || len(data) == 0 {
		return nil
	}
	srcImg, _, err := image.Decode(strings.NewReader(string(data)))
	if err != nil || srcImg == nil {
		return nil
	}
	b := srcImg.Bounds()
	var rgba *image.RGBA
	if r, ok := srcImg.(*image.RGBA); ok && b.Min.X == 0 && b.Min.Y == 0 {
		rgba = r
	} else {
		rgba = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), srcImg, b.Min, draw.Src)
	}
	gpuDecodedImgMu.Lock()
	if len(gpuDecodedImgCache) >= 128 {
		clear(gpuDecodedImgCache)
	}
	gpuDecodedImgCache[full] = rgba
	gpuDecodedImgMu.Unlock()
	return rgba
}

func installMotionGPUBridge(rt *moejs.Runtime, absDir string, gpuBox *gpuHostBox) {
	valFloat := func(v engine.Value) float64 {
		f, _ := strconv.ParseFloat(strings.TrimSpace(v.String()), 64)
		return f
	}

	extractFloat32Arg := func(v engine.Value) []float32 {
		if v.IsObject() {
			if elems, ok := v.AsObject().TypedArrayElements(); ok {
				switch s := elems.(type) {
				case []float32:
					return s
				case []float64:
					out := make([]float32, len(s))
					for i, x := range s {
						out[i] = float32(x)
					}
					return out
				case []uint8:
					if len(s) >= 4 {
						out := make([]float32, len(s)/4)
						for i := range out {
							out[i] = math.Float32frombits(binary.LittleEndian.Uint32(s[i*4:]))
						}
						return out
					}
				}
			}
		}
		raw := v.String()
		if strings.HasPrefix(raw, "B64:") {
			b, decErr := base64.StdEncoding.DecodeString(raw[4:])
			if decErr != nil || len(b) < 4 {
				return nil
			}
			nums := make([]float32, len(b)/4)
			for i := range nums {
				nums[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
			}
			return nums
		}
		var nums []float32
		if json.Unmarshal([]byte(raw), &nums) == nil {
			return nums
		}
		return nil
	}

	extractUint32Arg := func(v engine.Value) []uint32 {
		if v.IsObject() {
			if elems, ok := v.AsObject().TypedArrayElements(); ok {
				switch s := elems.(type) {
				case []uint32:
					return s
				case []int32:
					out := make([]uint32, len(s))
					for i, x := range s {
						out[i] = uint32(x)
					}
					return out
				case []uint16:
					out := make([]uint32, len(s))
					for i, x := range s {
						out[i] = uint32(x)
					}
					return out
				case []uint8:
					if len(s) >= 4 {
						out := make([]uint32, len(s)/4)
						for i := range out {
							out[i] = binary.LittleEndian.Uint32(s[i*4:])
						}
						return out
					}
				}
			}
		}
		raw := v.String()
		if strings.HasPrefix(raw, "B64:") {
			b, decErr := base64.StdEncoding.DecodeString(raw[4:])
			if decErr != nil || len(b) < 4 {
				return nil
			}
			nums := make([]uint32, len(b)/4)
			for i := range nums {
				nums[i] = binary.LittleEndian.Uint32(b[i*4:])
			}
			return nums
		}
		var nums []uint32
		if json.Unmarshal([]byte(raw), &nums) == nil {
			return nums
		}
		return nil
	}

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

	_ = rt.SetGlobal("__vvGPULoadImage", rt.Function("__vvGPULoadImage", 3, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || gpuBox.host == nil || len(args) < 2 {
			return engine.Undefined(), nil
		}
		targetID := int(valFloat(args[0]))
		imgSrc := strings.TrimSpace(args[1].String())
		decodeSRGB := true
		if len(args) >= 3 && args[2].String() == "false" {
			decodeSRGB = false
		}
		if img := loadCachedRGBAImage(absDir, imgSrc); img != nil {
			_ = gpuBox.host.UploadRGBA(targetID, img, decodeSRGB, false)
		}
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
		if w > 0 && ht > 0 {
			if img, err := rasterizeLayerJSON(absDir, w, ht, cmdsJSON); err == nil && img != nil {
				_ = gpuBox.host.UploadRGBA(targetID, img, decodeSRGB, unpremult)
			}
		}
		return engine.Undefined(), nil
	}))

	_ = rt.SetGlobal("__vvGPUUploadFloats", rt.Function("__vvGPUUploadFloats", 2, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || gpuBox.host == nil || len(args) < 2 {
			return engine.Undefined(), nil
		}
		targetID := int(valFloat(args[0]))
		if nums := extractFloat32Arg(args[1]); len(nums) > 0 {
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
		nums := extractFloat32Arg(args[0])
		if len(nums) == 0 {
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
		nums := extractUint32Arg(args[0])
		if len(nums) == 0 {
			return moejs.Number(0), nil
		}
		id, err := h.UploadUint32Buffer(nums)
		if err != nil {
			return moejs.Number(0), nil
		}
		return moejs.Number(float64(id)), nil
	}))

	_ = rt.SetGlobal("__vvGPUWriteBuffer", rt.Function("__vvGPUWriteBuffer", 2, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || len(args) < 2 {
			return moejs.Number(0), nil
		}
		h, err := gpuBox.ensure()
		if err != nil {
			return moejs.Number(0), nil
		}
		nums := extractFloat32Arg(args[1])
		if len(nums) == 0 {
			return moejs.Number(0), nil
		}
		id, err := h.WriteBuffer(int(valFloat(args[0])), nums)
		if err != nil {
			return moejs.Number(0), nil
		}
		return moejs.Number(float64(id)), nil
	}))

	_ = rt.SetGlobal("__vvGPUWriteUint32Buffer", rt.Function("__vvGPUWriteUint32Buffer", 2, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if gpuBox == nil || len(args) < 2 {
			return moejs.Number(0), nil
		}
		h, err := gpuBox.ensure()
		if err != nil {
			return moejs.Number(0), nil
		}
		nums := extractUint32Arg(args[1])
		if len(nums) == 0 {
			return moejs.Number(0), nil
		}
		id, err := h.WriteUint32Buffer(int(valFloat(args[0])), nums)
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

	_ = rt.SetGlobal("__vvRasterLayerBase64", rt.Function("__vvRasterLayerBase64", 3, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) < 3 {
			return moejs.String(""), nil
		}
		w := int(valFloat(args[0]))
		ht := int(valFloat(args[1]))
		if w <= 0 || ht <= 0 {
			return moejs.String(""), nil
		}
		img, err := rasterizeLayerJSON(absDir, w, ht, args[2].String())
		if err != nil || img == nil {
			return moejs.String(""), nil
		}
		return moejs.String(base64.StdEncoding.EncodeToString(img.Pix)), nil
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

type shikiTokenOut struct {
	Content string `json:"content"`
	Color   string `json:"color,omitempty"`
}

// TextRunMetric is one kerning-preserved word or character box inside a laid-out block.
type TextRunMetric struct {
	Text  string  `json:"text"`
	X     float64 `json:"x"`     // left edge relative to line start [0..LineW]
	Y     float64 `json:"y"`     // top edge relative to block top [0..Height]
	W     float64 `json:"w"`     // advance width of this run
	H     float64 `json:"h"`     // line height
	LineW float64 `json:"lineW"` // total width of this run's line
	Line  int     `json:"line"`  // 0-based line index
	Index int     `json:"index"` // 0-based visible run index
}

// TextRunLayout is the measured block returned by __vvLayoutTextRuns.
type TextRunLayout struct {
	Width     float64         `json:"width"`
	Height    float64         `json:"height"`
	LineCount int             `json:"lineCount"`
	Runs      []TextRunMetric `json:"runs"`
}

var (
	shikiHostMu    sync.RWMutex
	shikiHostCache = make(map[string]string, 256)

	textRunMu    sync.RWMutex
	textRunCache = make(map[string]string, 256)
)

func resolveShikiThemeName(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "dark", "vitesse-dark":
		return shiki.ThemeVitesseDark
	case "light", "warm-light", "vitesse-light":
		return shiki.ThemeWarmLight
	case "warm-dark":
		return "vibevalley-warm-dark"
	default:
		return strings.TrimSpace(raw)
	}
}

func measureAdvanceFallback(text, fontSpec string, tracking float64) float64 {
	if text == "" {
		return 0
	}
	if w, ok := coreTextMeasure(text, fontSpec, tracking); ok && w >= 0 {
		return w
	}
	_, sz, _, _ := parseCSSFont(fontSpec)
	if sz <= 0 {
		sz = 28
	}
	lower := strings.ToLower(fontSpec)
	isMono := strings.Contains(lower, "mono") || strings.Contains(lower, "code") || strings.Contains(lower, "consolas")
	var sum float64
	runes := []rune(text)
	for i, r := range runes {
		switch {
		case isMono:
			if r >= 0x2E80 {
				sum += sz * 1.0
			} else {
				sum += sz * 0.60
			}
		case r == ' ':
			sum += sz * 0.27
		case r >= 0x2E80:
			sum += sz * 1.0
		case strings.ContainsRune("ilI1.,:;'|!jft", r):
			sum += sz * 0.31
		case strings.ContainsRune("mwMW@%", r):
			sum += sz * 0.84
		case unicode.IsUpper(r):
			sum += sz * 0.66
		default:
			sum += sz * 0.54
		}
		if i+1 < len(runes) {
			sum += tracking
		}
	}
	return sum
}

type textUnitSpan struct {
	start int
	end   int
	space bool
}

func splitIntoUnits(line string, charMode bool) []textUnitSpan {
	var out []textUnitSpan
	if line == "" {
		return out
	}
	if charMode {
		for idx, r := range line {
			end := idx + len(string(r))
			out = append(out, textUnitSpan{start: idx, end: end, space: unicode.IsSpace(r)})
		}
		return out
	}
	// Word mode: keep contiguous non-space words and contiguous whitespace tokens.
	curStart := 0
	curSpace := false
	for idx, r := range line {
		sp := unicode.IsSpace(r)
		if idx == 0 {
			curSpace = sp
			continue
		}
		if sp != curSpace {
			out = append(out, textUnitSpan{start: curStart, end: idx, space: curSpace})
			curStart = idx
			curSpace = sp
		}
	}
	out = append(out, textUnitSpan{start: curStart, end: len(line), space: curSpace})
	return out
}

func wrapParagraphLines(para, fontSpec string, maxWidth, tracking float64) []string {
	if maxWidth <= 0 || para == "" {
		return []string{para}
	}
	words := strings.Fields(para)
	if len(words) <= 1 {
		return []string{para}
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		cand := cur + " " + w
		if measureAdvanceFallback(cand, fontSpec, tracking) <= maxWidth {
			cur = cand
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	lines = append(lines, cur)
	return lines
}

func computeTextRunLayout(text, fontSpec, mode string, maxWidth, lineHeight, tracking float64) TextRunLayout {
	registerMotionBuiltinFonts()
	_, sz, _, _ := parseCSSFont(fontSpec)
	if sz <= 0 {
		sz = 36
	}
	if lineHeight <= 0 {
		lineHeight = math.Round(sz * 1.28)
	}
	charMode := strings.EqualFold(strings.TrimSpace(mode), "char") || strings.EqualFold(strings.TrimSpace(mode), "chars")

	var wrapped []string
	for para := range strings.SplitSeq(text, "\n") {
		wrapped = append(wrapped, wrapParagraphLines(para, fontSpec, maxWidth, tracking)...)
	}
	if len(wrapped) == 0 {
		wrapped = []string{""}
	}

	var runs []TextRunMetric
	var maxLineW float64
	runIdx := 0

	for lineNo, ln := range wrapped {
		lineW := measureAdvanceFallback(ln, fontSpec, tracking)
		if lineW > maxLineW {
			maxLineW = lineW
		}
		spans := splitIntoUnits(ln, charMode)
		prevAdv := 0.0
		for _, sp := range spans {
			endAdv := measureAdvanceFallback(ln[:sp.end], fontSpec, tracking)
			w := max(0, endAdv-prevAdv)
			if !sp.space {
				runs = append(runs, TextRunMetric{
					Text:  ln[sp.start:sp.end],
					X:     prevAdv,
					Y:     float64(lineNo) * lineHeight,
					W:     w,
					H:     lineHeight,
					LineW: lineW,
					Line:  lineNo,
					Index: runIdx,
				})
				runIdx++
			}
			prevAdv = endAdv
		}
	}

	return TextRunLayout{
		Width:     maxLineW,
		Height:    float64(len(wrapped)) * lineHeight,
		LineCount: len(wrapped),
		Runs:      runs,
	}
}

func installDesignHostGlobals(rt *moejs.Runtime) {
	shikiFn := rt.Function("__vvShikiTokens", 3, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) < 1 {
			return rt.ParseJSONString("[]")
		}
		code := args[0].String()
		lang := "ts"
		if len(args) >= 2 && !args[1].IsUndefined() {
			if s := strings.TrimSpace(args[1].String()); s != "" {
				lang = s
			}
		}
		rawTheme := ""
		if len(args) >= 3 && !args[2].IsUndefined() {
			rawTheme = args[2].String()
		}
		theme := resolveShikiThemeName(rawTheme)
		cacheKey := theme + "\x00" + lang + "\x00" + code

		shikiHostMu.RLock()
		cached, ok := shikiHostCache[cacheKey]
		shikiHostMu.RUnlock()
		if ok {
			return rt.ParseJSONString(cached)
		}

		hc, _ := shiki.DefaultHighlighter().Highlight(code, lang, theme)
		if hc == nil && theme != shiki.ThemeVitesseDark {
			hc, _ = shiki.DefaultHighlighter().Highlight(code, lang, shiki.ThemeVitesseDark)
		}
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
			clear(shikiHostCache)
		}
		shikiHostCache[cacheKey] = s
		shikiHostMu.Unlock()
		return rt.ParseJSONString(s)
	})
	_ = rt.SetGlobal("__vvShikiTokens", shikiFn)

	layoutRunsFn := rt.Function("__vvLayoutTextRuns", 6, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) < 2 {
			return rt.ParseJSONString(`{"width":0,"height":0,"lineCount":0,"runs":[]}`)
		}
		text := args[0].String()
		fontSpec := args[1].String()
		mode := "word"
		if len(args) >= 3 && !args[2].IsUndefined() {
			mode = args[2].String()
		}
		parseOpt := func(idx int) float64 {
			if len(args) <= idx || args[idx].IsUndefined() {
				return 0
			}
			v, _ := strconv.ParseFloat(strings.TrimSpace(args[idx].String()), 64)
			return v
		}
		maxW := parseOpt(3)
		lh := parseOpt(4)
		tracking := parseOpt(5)

		key := fmt.Sprintf("%s\x00%s\x00%.1f\x00%.1f\x00%.2f\x00%s", fontSpec, mode, maxW, lh, tracking, text)
		textRunMu.RLock()
		cached, hit := textRunCache[key]
		textRunMu.RUnlock()
		if hit {
			return rt.ParseJSONString(cached)
		}

		res := computeTextRunLayout(text, fontSpec, mode, maxW, lh, tracking)
		b, err := json.Marshal(res)
		if err != nil {
			return rt.ParseJSONString(`{"width":0,"height":0,"lineCount":0,"runs":[]}`)
		}
		s := string(b)
		textRunMu.Lock()
		if len(textRunCache) >= 4096 {
			clear(textRunCache)
		}
		textRunCache[key] = s
		textRunMu.Unlock()
		return rt.ParseJSONString(s)
	})
	_ = rt.SetGlobal("__vvLayoutTextRuns", layoutRunsFn)
}

var (
	motionBuiltinFontsOnce sync.Once
	fontRegisterMu         sync.Mutex
	registeredFontFiles    = make(map[string]bool, 16)
	registeredFontFams     sync.Map // map[string]bool (lowercased family name)
)

func registerProjectFontFile(fullPath, family string) bool {
	if fullPath == "" {
		return false
	}
	cleanPath := filepath.Clean(fullPath)
	if family == "" {
		family = strings.TrimSuffix(filepath.Base(cleanPath), filepath.Ext(cleanPath))
	}
	cacheKey := cleanPath + "\x00" + strings.ToLower(strings.TrimSpace(family))

	fontRegisterMu.Lock()
	if registeredFontFiles[cacheKey] {
		fontRegisterMu.Unlock()
		return true
	}
	fontRegisterMu.Unlock()

	data, err := os.ReadFile(cleanPath)
	if err != nil || len(data) == 0 {
		return false
	}

	fontRegisterMu.Lock()
	defer fontRegisterMu.Unlock()
	if registeredFontFiles[cacheKey] {
		return true
	}
	registerCoreTextFontFile(cleanPath)
	if ui.RegisterFont(data, family) == nil {
		markFontFamilyRegistered(family)
	}
	registeredFontFiles[cacheKey] = true
	return true
}

func markFontFamilyRegistered(family string) {
	if key := strings.ToLower(strings.TrimSpace(family)); key != "" {
		registeredFontFams.Store(key, true)
	}
}

func isFontFamilyRegistered(family string) bool {
	key := strings.ToLower(strings.TrimSpace(family))
	if key == "" {
		return false
	}
	v, ok := registeredFontFams.Load(key)
	return ok && v.(bool)
}

func motionFontsDir() string {
	if dir := strings.TrimSpace(os.Getenv("VIBEVALLEY_MOTION_FONTS")); dir != "" {
		return dir
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cand := filepath.Join(home, "Movies", "VibeValley", "_fonts")
		if info, serr := os.Stat(cand); serr == nil && info.IsDir() {
			return cand
		}
	}
	if root := strings.TrimSpace(os.Getenv("VIBEVALLEY_MOTION_ROOT")); root != "" {
		return filepath.Join(root, "Sources", "MotionGraphics", "Resources", "Fonts")
	}
	return ""
}

func init() {
	// Register shipped fonts synchronously during single-threaded package initialization
	// when a font directory is present, preventing background motion thumbnail goroutines
	// from mutating MyGo's typeface registry and process CoreText tables concurrently with UI shaping.
	if motionFontsDir() != "" {
		registerMotionBuiltinFonts()
	}
}

// registerMotionBuiltinFonts loads Motion's 8 shipped .ttf fonts into mygo once so
// LXGW WenKai, Inter, Figtree, JetBrains Mono, Caveat, and Comic Neue match Motion's exact metrics.
func registerMotionBuiltinFonts() {
	if motionFontsDir() == "" {
		return
	}
	motionBuiltinFontsOnce.Do(func() {
		dir := motionFontsDir()
		fonts := []struct {
			file   string
			family string
		}{
			{"LXGWWenKai-Medium.ttf", "LXGW WenKai"},
			{"Inter.ttf", "Inter"},
			{"Figtree.ttf", "Figtree"},
			{"JetBrainsMono-Regular.ttf", "JetBrains Mono"},
			{"JetBrainsMono-Medium.ttf", "JetBrains Mono"},
			{"Caveat-Variable.ttf", "Caveat"},
			{"ComicNeue-Regular.ttf", "Comic Neue"},
			{"ComicNeue-Bold.ttf", "Comic Neue"},
		}
		for _, f := range fonts {
			registerProjectFontFile(filepath.Join(dir, f.file), f.family)
		}
	})
}

const (
	liveEvalWaitBudget      = 2 * time.Millisecond
	liveFirstFrameWaitLimit = 35 * time.Millisecond
)

type playbackEvalReq struct {
	wantT   float64
	nextT   float64
	onReady func()
}

type playbackPump struct {
	mu         sync.Mutex
	pending    playbackEvalReq
	hasPending bool
	shownT     float64
	shownFrame *ReactiveFrame
	readyT     float64
	readyFrame *ReactiveFrame
	wakeCh     chan struct{}
	doneCh     chan struct{}
	stopCh     chan struct{}
	stoppedCh  chan struct{}
	closeOnce  sync.Once
	tg         *core.TaskGroup
}

func (p *Project) ensurePlaybackPump() *playbackPump {
	p.playbackMu.Lock()
	defer p.playbackMu.Unlock()
	// Close stops the pump under playbackMu before clearing the runtime.
	if p.closed.Load() || p.reactiveRT == nil {
		return nil
	}
	if p.playback != nil {
		return p.playback
	}
	pump := &playbackPump{
		wakeCh:    make(chan struct{}, 1),
		doneCh:    make(chan struct{}),
		stopCh:    make(chan struct{}),
		stoppedCh: make(chan struct{}),
		tg:        core.NewTaskGroup(context.Background()),
	}
	p.playback = pump
	pump.tg.Go("motion-playback-pump", func(_ context.Context) {
		p.runPlaybackPump(pump)
	})
	return pump
}

func (p *Project) closePlaybackPump() {
	p.playbackMu.Lock()
	pump := p.playback
	p.playback = nil
	p.playbackMu.Unlock()
	if pump == nil {
		return
	}
	pump.closeOnce.Do(func() {
		close(pump.stopCh)
		<-pump.stoppedCh
		if pump.tg != nil {
			_ = pump.tg.Shutdown(time.Second)
		}
	})
}

func (p *Project) runPlaybackPump(pump *playbackPump) {
	defer close(pump.stoppedCh)
	fps := max(1.0, nonZero(p.Stage.FPS, 60))
	halfFrame := 0.45 / fps

	evalOne := func(targetT float64, notify func()) bool {
		if p.closed.Load() || targetT < 0 {
			return false
		}
		fr := p.lookupCachedFrame(targetT, halfFrame, false)
		if fr == nil {
			var err error
			fr, err = p.evalReactiveFrame(targetT, false)
			if err != nil || fr == nil {
				return false
			}
		}
		p.prewarmFrameAssetsWithLead(fr, 0)
		p.predecodeReactiveVideoRGBAs(fr)

		pump.mu.Lock()
		pump.readyT = targetT
		pump.readyFrame = fr
		oldDone := pump.doneCh
		pump.doneCh = make(chan struct{})
		pump.mu.Unlock()
		close(oldDone)
		if notify != nil {
			notify()
		}
		return true
	}

	for {
		select {
		case <-pump.stopCh:
			return
		case <-pump.wakeCh:
		}
		for {
			if p.closed.Load() {
				return
			}
			pump.mu.Lock()
			if !pump.hasPending {
				pump.mu.Unlock()
				break
			}
			req := pump.pending
			pump.hasPending = false
			pump.mu.Unlock()

			ready := evalOne(req.wantT, req.onReady)

			pump.mu.Lock()
			superseded := pump.hasPending
			pump.mu.Unlock()
			if !superseded && req.nextT >= 0 && math.Abs(req.nextT-req.wantT) > halfFrame {
				// Probe farther ahead for upcoming assets only during forward
				// playback. Scrubs and still previews request a single frame.
				if ready && req.nextT > req.wantT {
					p.PrefetchFrame(req.wantT)
				}
				evalOne(req.nextT, nil)
			}
		}
	}
}

func quantizePlaybackTime(tSecs, fps, dur float64) float64 {
	if tSecs <= 0 || math.IsNaN(tSecs) {
		return 0
	}
	if dur > 0 && tSecs > dur {
		tSecs = dur
	}
	return math.Floor(tSecs*fps+1e-6) / fps
}

// PaintPlayback renders live Studio playback or scrubbing without blocking the UI thread
// on heavy JS frame evaluation or cold video seeks. Pre-evaluated lookahead frames hit the
// frame cache in O(1); frames exceeding liveEvalWaitBudget finish asynchronously on the
// background worker while the main thread stays responsive to input events.
func (p *Project) PaintPlayback(painter *ui.Painter, viewport ui.Rect, tSecs, nextTSecs float64, onAsyncReady func()) {
	if p == nil || painter == nil || viewport.W <= 0 || viewport.H <= 0 || p.closed.Load() {
		return
	}
	fps := max(1.0, nonZero(p.Stage.FPS, 60))
	dur := p.Stage.Duration
	qNow := quantizePlaybackTime(tSecs, fps, dur)
	qNext := quantizePlaybackTime(nextTSecs, fps, dur)
	tol := 0.55 / fps

	pump := p.ensurePlaybackPump()
	if pump == nil {
		return
	}

	if cached := p.lookupCachedFrame(qNow, tol, false); cached != nil {
		pump.mu.Lock()
		pump.shownT = qNow
		pump.shownFrame = cached
		if qNext >= 0 && math.Abs(qNext-qNow) > 0.45/fps && p.lookupCachedFrame(qNext, tol, false) == nil {
			pump.pending = playbackEvalReq{wantT: qNext, nextT: quantizePlaybackTime(qNext+1.0/fps, fps, dur)}
			pump.hasPending = true
			select {
			case pump.wakeCh <- struct{}{}:
			default:
			}
		}
		pump.mu.Unlock()
		p.paintReactiveFrameMode(painter, viewport, cached, qNow, true)
		return
	}

	pump.mu.Lock()
	pump.pending = playbackEvalReq{
		wantT:   qNow,
		nextT:   qNext,
		onReady: onAsyncReady,
	}
	pump.hasPending = true
	waitCh := pump.doneCh
	hasShown := pump.shownFrame != nil
	pump.mu.Unlock()

	select {
	case pump.wakeCh <- struct{}{}:
	default:
	}

	budget := liveEvalWaitBudget
	if !hasShown {
		budget = liveFirstFrameWaitLimit
	}
	timer := time.NewTimer(budget)
	select {
	case <-waitCh:
		timer.Stop()
	case <-timer.C:
	case <-pump.stopCh:
		timer.Stop()
		return
	}

	chosen := p.lookupCachedFrame(qNow, tol, false)
	chosenT := qNow
	pump.mu.Lock()
	if chosen != nil {
		pump.shownT = qNow
		pump.shownFrame = chosen
	} else if pump.readyFrame != nil && (pump.shownFrame == nil ||
		(pump.readyFrame != pump.shownFrame &&
			(pump.readyT >= pump.shownT-tol || qNow < pump.shownT-0.05 || math.Abs(pump.readyT-qNow) <= math.Abs(pump.shownT-qNow)))) {
		chosen = pump.readyFrame
		chosenT = pump.readyT
		pump.shownT = chosenT
		pump.shownFrame = chosen
	} else {
		chosen = pump.shownFrame
		chosenT = pump.shownT
	}
	pump.mu.Unlock()

	if chosen != nil {
		p.paintReactiveFrameMode(painter, viewport, chosen, chosenT, true)
	}
}
