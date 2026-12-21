package motion

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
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
