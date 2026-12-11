//go:build darwin && !ios

package motion

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
)

const (
	gpuFmtRGBA8Unorm   uintptr = 70
	gpuFmtRGBA16Float  uintptr = 115
	gpuFmtRGBA32Float  uintptr = 125
	gpuUsageShaderRead uintptr = 1
	gpuUsageRenderTgt  uintptr = 4
	gpuStorageShared   uintptr = 0
	gpuLoadClear       uintptr = 2
	gpuLoadLoad        uintptr = 1
	gpuStoreStore      uintptr = 1
	gpuPrimTriangle    uintptr = 3
	gpuBlendOne        uintptr = 1
	gpuBlendOneMinusSA uintptr = 5
	gpuBlendDstColor   uintptr = 6
	gpuBlendOneMinusSC uintptr = 3
	gpuBlendOpAdd      uintptr = 0
	gpuBlendOpMax      uintptr = 4
)

type gpuMTLOrigin struct{ X, Y, Z uintptr }
type gpuMTLSize struct{ Width, Height, Depth uintptr }
type gpuMTLRegion struct {
	Origin gpuMTLOrigin
	Size   gpuMTLSize
}
type gpuMTLClearColor struct{ R, G, B, A float64 }

type dollyGPUUniformField struct {
	Name     string `json:"name"`
	Type     string `json:"type"` // "float" | "vec2" | "vec3" | "vec4" | "int" | "mat4" | "vec4[N]"
	Offset   int
	Size     int
	ElemType string
	Count    int
}

type dollyGPUTarget struct {
	id         int
	w, h       int
	lw, lh     int
	format     string
	pf         uintptr
	tex        objc.ID
	depthTex   objc.ID
	depthDirty bool
}

type dollyGPUPass struct {
	id         int
	lib        objc.ID
	vfn        objc.ID
	ffn        objc.ID
	uniforms   []dollyGPUUniformField
	uniformSz  int
	inputNames []string
	pipelines  map[uint64]objc.ID
}

// dollyGPUHost manages live Metal targets and user-authored MSL fragment passes
// for @dolly/graphics/gpu, draw.shader, and grainGradient on macOS (CGO_ENABLED=0).
type dollyGPUHost struct {
	mu      sync.Mutex
	device  objc.ID
	queue   objc.ID
	nextID  int
	targets       map[int]*dollyGPUTarget
	passes        map[int]*dollyGPUPass
	bitmaps       map[int]*ui.Bitmap
	buffers       map[int]objc.ID
	depthStates   [2]objc.ID
	noiseTargetID int

	selAlloc              objc.SEL
	selInit               objc.SEL
	selRelease            objc.SEL
	selStringUTF8         objc.SEL
	selUTF8String         objc.SEL
	selLocalizedDesc      objc.SEL
	selNewCmdQueue        objc.SEL
	selNewLibWithSrc      objc.SEL
	selNewFnWithName      objc.SEL
	selNewRenderPipe      objc.SEL
	selSetVertexFn        objc.SEL
	selSetFragFn          objc.SEL
	selColorAttachments   objc.SEL
	selObjAtIdx           objc.SEL
	selSetPixelFormat     objc.SEL
	selSetBlendEnabled    objc.SEL
	selSetRGBBlendOp      objc.SEL
	selSetAlphaBlendOp    objc.SEL
	selSetSrcRGBFactor    objc.SEL
	selSetDstRGBFactor    objc.SEL
	selSetSrcAlphaFactor  objc.SEL
	selSetDstAlphaFactor  objc.SEL
	selTex2DDesc          objc.SEL
	selSetUsage           objc.SEL
	selSetStorageMode     objc.SEL
	selNewTexWithDesc     objc.SEL
	selReplaceRegion      objc.SEL
	selGetBytes           objc.SEL
	selCmdBuffer          objc.SEL
	selRenderPassDesc     objc.SEL
	selSetTexture         objc.SEL
	selSetLoadAction      objc.SEL
	selSetStoreAction     objc.SEL
	selSetClearColor      objc.SEL
	selRenderCmdEncoder   objc.SEL
	selSetRenderPipe      objc.SEL
	selSetFragBytes       objc.SEL
	selSetFragTexture     objc.SEL
	selDrawPrimitives     objc.SEL
	selEndEncoding        objc.SEL
	selCommit             objc.SEL
	selWaitCompleted      objc.SEL
	clsNSString           objc.Class
	clsTexDesc            objc.Class
	clsRenderPassDesc     objc.Class
	clsRenderPipeDesc     objc.Class
}

var (
	motionMTLOnce     sync.Once
	motionMTLCreateFn func() objc.ID
	motionMTLErr      error
)

func initMotionMetalFramework() error {
	motionMTLOnce.Do(func() {
		h, err := purego.Dlopen("/System/Library/Frameworks/Metal.framework/Metal", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			motionMTLErr = err
			return
		}
		purego.RegisterLibFunc(&motionMTLCreateFn, h, "MTLCreateSystemDefaultDevice")
	})
	return motionMTLErr
}

func newDollyGPUHost() (*dollyGPUHost, error) {
	if err := initMotionMetalFramework(); err != nil {
		return nil, err
	}
	dev := motionMTLCreateFn()
	if dev == 0 {
		return nil, fmt.Errorf("motion gpu: MTLCreateSystemDefaultDevice returned nil")
	}
	selNewQ := objc.RegisterName("newCommandQueue")
	q := objc.Send[objc.ID](dev, selNewQ)
	if q == 0 {
		objc.Send[struct{}](dev, objc.RegisterName("release"))
		return nil, fmt.Errorf("motion gpu: newCommandQueue returned nil")
	}
	return &dollyGPUHost{
		device:               dev,
		queue:                q,
		nextID:               1,
		targets:              make(map[int]*dollyGPUTarget),
		passes:               make(map[int]*dollyGPUPass),
		bitmaps:              make(map[int]*ui.Bitmap),
		buffers:              make(map[int]objc.ID),
		selAlloc:             objc.RegisterName("alloc"),
		selInit:              objc.RegisterName("init"),
		selRelease:           objc.RegisterName("release"),
		selStringUTF8:        objc.RegisterName("stringWithUTF8String:"),
		selUTF8String:        objc.RegisterName("UTF8String"),
		selLocalizedDesc:     objc.RegisterName("localizedDescription"),
		selNewCmdQueue:       selNewQ,
		selNewLibWithSrc:     objc.RegisterName("newLibraryWithSource:options:error:"),
		selNewFnWithName:     objc.RegisterName("newFunctionWithName:"),
		selNewRenderPipe:     objc.RegisterName("newRenderPipelineStateWithDescriptor:error:"),
		selSetVertexFn:       objc.RegisterName("setVertexFunction:"),
		selSetFragFn:         objc.RegisterName("setFragmentFunction:"),
		selColorAttachments:  objc.RegisterName("colorAttachments"),
		selObjAtIdx:          objc.RegisterName("objectAtIndexedSubscript:"),
		selSetPixelFormat:    objc.RegisterName("setPixelFormat:"),
		selSetBlendEnabled:   objc.RegisterName("setBlendingEnabled:"),
		selSetRGBBlendOp:     objc.RegisterName("setRgbBlendOperation:"),
		selSetAlphaBlendOp:   objc.RegisterName("setAlphaBlendOperation:"),
		selSetSrcRGBFactor:   objc.RegisterName("setSourceRGBBlendFactor:"),
		selSetDstRGBFactor:   objc.RegisterName("setDestinationRGBBlendFactor:"),
		selSetSrcAlphaFactor: objc.RegisterName("setSourceAlphaBlendFactor:"),
		selSetDstAlphaFactor: objc.RegisterName("setDestinationAlphaBlendFactor:"),
		selTex2DDesc:         objc.RegisterName("texture2DDescriptorWithPixelFormat:width:height:mipmapped:"),
		selSetUsage:          objc.RegisterName("setUsage:"),
		selSetStorageMode:    objc.RegisterName("setStorageMode:"),
		selNewTexWithDesc:    objc.RegisterName("newTextureWithDescriptor:"),
		selReplaceRegion:     objc.RegisterName("replaceRegion:mipmapLevel:withBytes:bytesPerRow:"),
		selGetBytes:          objc.RegisterName("getBytes:bytesPerRow:fromRegion:mipmapLevel:"),
		selCmdBuffer:         objc.RegisterName("commandBuffer"),
		selRenderPassDesc:    objc.RegisterName("renderPassDescriptor"),
		selSetTexture:        objc.RegisterName("setTexture:"),
		selSetLoadAction:     objc.RegisterName("setLoadAction:"),
		selSetStoreAction:    objc.RegisterName("setStoreAction:"),
		selSetClearColor:     objc.RegisterName("setClearColor:"),
		selRenderCmdEncoder:  objc.RegisterName("renderCommandEncoderWithDescriptor:"),
		selSetRenderPipe:     objc.RegisterName("setRenderPipelineState:"),
		selSetFragBytes:      objc.RegisterName("setFragmentBytes:length:atIndex:"),
		selSetFragTexture:    objc.RegisterName("setFragmentTexture:atIndex:"),
		selDrawPrimitives:    objc.RegisterName("drawPrimitives:vertexStart:vertexCount:"),
		selEndEncoding:       objc.RegisterName("endEncoding"),
		selCommit:            objc.RegisterName("commit"),
		selWaitCompleted:     objc.RegisterName("waitUntilCompleted"),
		clsNSString:          objc.GetClass("NSString"),
		clsTexDesc:           objc.GetClass("MTLTextureDescriptor"),
		clsRenderPassDesc:    objc.GetClass("MTLRenderPassDescriptor"),
		clsRenderPipeDesc:    objc.GetClass("MTLRenderPipelineDescriptor"),
	}, nil
}

func (g *dollyGPUHost) Close() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, tgt := range g.targets {
		if tgt.tex != 0 {
			objc.Send[struct{}](tgt.tex, g.selRelease)
		}
		if tgt.depthTex != 0 {
			objc.Send[struct{}](tgt.depthTex, g.selRelease)
		}
	}
	for _, buf := range g.buffers {
		if buf != 0 {
			objc.Send[struct{}](buf, g.selRelease)
		}
	}
	for _, ds := range g.depthStates {
		if ds != 0 {
			objc.Send[struct{}](ds, g.selRelease)
		}
	}
	for _, ps := range g.passes {
		for _, p := range ps.pipelines {
			objc.Send[struct{}](p, g.selRelease)
		}
		if ps.vfn != 0 {
			objc.Send[struct{}](ps.vfn, g.selRelease)
		}
		if ps.ffn != 0 {
			objc.Send[struct{}](ps.ffn, g.selRelease)
		}
		if ps.lib != 0 {
			objc.Send[struct{}](ps.lib, g.selRelease)
		}
	}
	if g.queue != 0 {
		objc.Send[struct{}](g.queue, g.selRelease)
	}
	if g.device != 0 {
		objc.Send[struct{}](g.device, g.selRelease)
	}
	g.targets = nil
	g.passes = nil
	g.bitmaps = nil
}

func (g *dollyGPUHost) nsString(s string) objc.ID {
	b := append([]byte(s), 0)
	return objc.Send[objc.ID](objc.ID(g.clsNSString), g.selStringUTF8, &b[0])
}

func (g *dollyGPUHost) nsErrString(nsErr objc.ID) string {
	if nsErr == 0 {
		return "unknown Metal error"
	}
	desc := objc.Send[objc.ID](nsErr, g.selLocalizedDesc)
	if desc == 0 {
		return "unknown Metal error"
	}
	cstr := objc.Send[*byte](desc, g.selUTF8String)
	if cstr == nil {
		return "unknown Metal error"
	}
	var out []byte
	for p := unsafe.Pointer(cstr); ; p = unsafe.Add(p, 1) {
		ch := *(*byte)(p)
		if ch == 0 {
			break
		}
		out = append(out, ch)
	}
	return string(out)
}

func (g *dollyGPUHost) CreateTarget(w, h int, format string) (int, error) {
	return g.CreateTargetLogical(w, h, format, w, h)
}

func (g *dollyGPUHost) CreateTargetLogical(w, h int, format string, lw, lh int) (int, error) {
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	if lw <= 0 {
		lw = w
	}
	if lh <= 0 {
		lh = h
	}
	pf := gpuFmtRGBA16Float
	switch format {
	case "display", "unorm":
		pf = gpuFmtRGBA8Unorm
	case "float":
		pf = gpuFmtRGBA32Float
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	desc := objc.Send[objc.ID](objc.ID(g.clsTexDesc), g.selTex2DDesc, pf, uintptr(w), uintptr(h), false)
	objc.Send[struct{}](desc, g.selSetUsage, gpuUsageShaderRead|gpuUsageRenderTgt)
	objc.Send[struct{}](desc, g.selSetStorageMode, gpuStorageShared)
	tex := objc.Send[objc.ID](g.device, g.selNewTexWithDesc, desc)
	if tex == 0 {
		return 0, fmt.Errorf("motion gpu: failed to allocate %dx%d texture", w, h)
	}
	id := g.nextID
	g.nextID++
	g.targets[id] = &dollyGPUTarget{id: id, w: w, h: h, lw: lw, lh: lh, format: format, pf: pf, tex: tex, depthDirty: true}
	return id, nil
}

func (g *dollyGPUHost) ClearTarget(targetID int, r, gr, b, a float64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	tgt, ok := g.targets[targetID]
	if !ok {
		return nil
	}
	cb := objc.Send[objc.ID](g.queue, g.selCmdBuffer)
	rp := objc.Send[objc.ID](objc.ID(g.clsRenderPassDesc), g.selRenderPassDesc)
	att := objc.Send[objc.ID](objc.Send[objc.ID](rp, g.selColorAttachments), g.selObjAtIdx, uintptr(0))
	objc.Send[struct{}](att, g.selSetTexture, tgt.tex)
	objc.Send[struct{}](att, g.selSetLoadAction, gpuLoadClear)
	objc.Send[struct{}](att, g.selSetStoreAction, gpuStoreStore)
	objc.Send[struct{}](att, g.selSetClearColor, gpuMTLClearColor{R: r, G: gr, B: b, A: a})
	enc := objc.Send[objc.ID](cb, g.selRenderCmdEncoder, rp)
	if enc != 0 {
		objc.Send[struct{}](enc, g.selEndEncoding)
	}
	objc.Send[struct{}](cb, g.selCommit)
	objc.Send[struct{}](cb, g.selWaitCompleted)
	tgt.depthDirty = true
	delete(g.bitmaps, targetID)
	return nil
}

func layoutUniformFields(fields []dollyGPUUniformField) ([]dollyGPUUniformField, int, string) {
	var sb strings.Builder
	sb.WriteString("struct Uniforms {\n")
	if len(fields) == 0 {
		sb.WriteString("  float _pad;\n};\n")
		return nil, 16, sb.String()
	}
	off := 0
	out := make([]dollyGPUUniformField, len(fields))
	for i, f := range fields {
		baseType := f.Type
		count := 1
		if lb := strings.IndexByte(baseType, '['); lb >= 0 {
			if rb := strings.IndexByte(baseType, ']'); rb > lb {
				if n, err := strconv.Atoi(strings.TrimSpace(baseType[lb+1 : rb])); err == nil && n > 0 {
					count = n
				}
				baseType = strings.TrimSpace(baseType[:lb])
			}
		}
		align, elemSz, mslType := 4, 4, "float"
		switch baseType {
		case "vec2", "float2":
			align, elemSz, mslType = 8, 8, "float2"
		case "vec3", "float3":
			align, elemSz, mslType = 16, 16, "float3"
		case "vec4", "float4":
			align, elemSz, mslType = 16, 16, "float4"
		case "int":
			align, elemSz, mslType = 4, 4, "int"
		case "uint":
			align, elemSz, mslType = 4, 4, "uint"
		case "mat4", "float4x4":
			align, elemSz, mslType = 16, 64, "float4x4"
		}
		if rem := off % align; rem != 0 {
			off += align - rem
		}
		f.Offset = off
		f.ElemType = baseType
		f.Count = count
		f.Size = elemSz * count
		out[i] = f
		off += f.Size
		if count > 1 {
			sb.WriteString(fmt.Sprintf("  %s %s[%d];\n", mslType, f.Name, count))
		} else {
			sb.WriteString("  " + mslType + " " + f.Name + ";\n")
		}
	}
	if off < 16 {
		off = 16
	}
	sb.WriteString("};\n")
	return out, off, sb.String()
}

func (g *dollyGPUHost) CompilePass(source, uniformsJSON, inputsJSON string) (int, error) {
	var rawFields []dollyGPUUniformField
	if uniformsJSON != "" {
		_ = json.Unmarshal([]byte(uniformsJSON), &rawFields)
	}
	var inputNames []string
	if inputsJSON != "" {
		_ = json.Unmarshal([]byte(inputsJSON), &inputNames)
	}
	fields, uSize, uStruct := layoutUniformFields(rawFields)

	var argList, callArgs strings.Builder
	for i, name := range inputNames {
		argList.WriteString(fmt.Sprintf(", texture2d<float> %s [[texture(%d)]]", name, i))
		callArgs.WriteString(", " + name)
	}

	retExpr := "return shade(pin, u" + callArgs.String() + ");"
	if strings.Contains(source, "ShadeOut shade(") || strings.Contains(source, "ShadeOut\nshade(") {
		retExpr = "return shade(pin, u" + callArgs.String() + ").c0;"
	}
	fullMSL := buildDollyMSLPrelude(source) + uStruct + source + `
struct _QuadOut { float4 pos [[position]]; float2 uv; };
vertex _QuadOut _vvPassVertex(uint vid [[vertex_id]]) {
  float2 p = float2((vid << 1) & 2, vid & 2);
  _QuadOut o;
  o.pos = float4(p.x * 2.0 - 1.0, 1.0 - p.y * 2.0, 0.0, 1.0);
  o.uv = p;
  return o;
}
fragment float4 _vvPassFragment(_QuadOut q [[stage_in]], constant Uniforms& u [[buffer(0)]], constant float4& _vvInfo [[buffer(1)]]` + argList.String() + `) {
  PassIn pin;
  pin.uv = q.uv;
  pin.pixel = q.pos.xy;
  pin.size = max(_vvInfo.xy, float2(1.0f));
  pin.texel = 1.0f / pin.size;
  float2 logSz = max(_vvInfo.zw, float2(1.0f));
  pin.scale = pin.size.x / logSz.x;
  pin.position = q.pos.xy / max(pin.scale, 1e-4f);
  ` + retExpr + `
}
`
	g.mu.Lock()
	defer g.mu.Unlock()
	var nsErr objc.ID
	lib := objc.Send[objc.ID](g.device, g.selNewLibWithSrc, g.nsString(fullMSL), objc.ID(0), &nsErr)
	if lib == 0 {
		return 0, fmt.Errorf("shader does not compile: %s", g.nsErrString(nsErr))
	}
	vfn := objc.Send[objc.ID](lib, g.selNewFnWithName, g.nsString("_vvPassVertex"))
	ffn := objc.Send[objc.ID](lib, g.selNewFnWithName, g.nsString("_vvPassFragment"))
	if vfn == 0 || ffn == 0 {
		objc.Send[struct{}](lib, g.selRelease)
		return 0, fmt.Errorf("shader does not compile: missing entry function")
	}
	id := g.nextID
	g.nextID++
	g.passes[id] = &dollyGPUPass{
		id:         id,
		lib:        lib,
		vfn:        vfn,
		ffn:        ffn,
		uniforms:   fields,
		uniformSz:  uSize,
		inputNames: inputNames,
		pipelines:  make(map[uint64]objc.ID),
	}
	return id, nil
}

func (g *dollyGPUHost) RenderPass(passID, targetID int, uniformsJSON, inputIDsJSON, blend string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	ps, ok := g.passes[passID]
	if !ok {
		return fmt.Errorf("motion gpu: unknown pass %d", passID)
	}
	tgt, ok := g.targets[targetID]
	if !ok {
		return fmt.Errorf("motion gpu: unknown target %d", targetID)
	}
	blendCode := uint64(0)
	switch blend {
	case "normal":
		blendCode = 1
	case "add":
		blendCode = 2
	case "screen":
		blendCode = 3
	case "multiply":
		blendCode = 4
	case "max":
		blendCode = 5
	}
	pipeKey := uint64(tgt.pf)<<8 | blendCode
	pipe, ok := ps.pipelines[pipeKey]
	if !ok {
		desc := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(g.clsRenderPipeDesc), g.selAlloc), g.selInit)
		objc.Send[struct{}](desc, g.selSetVertexFn, ps.vfn)
		objc.Send[struct{}](desc, g.selSetFragFn, ps.ffn)
		att := objc.Send[objc.ID](objc.Send[objc.ID](desc, g.selColorAttachments), g.selObjAtIdx, uintptr(0))
		objc.Send[struct{}](att, g.selSetPixelFormat, tgt.pf)
		if blendCode > 0 {
			objc.Send[struct{}](att, g.selSetBlendEnabled, true)
			switch blendCode {
			case 1: // normal (premultiplied)
				objc.Send[struct{}](att, g.selSetRGBBlendOp, gpuBlendOpAdd)
				objc.Send[struct{}](att, g.selSetAlphaBlendOp, gpuBlendOpAdd)
				objc.Send[struct{}](att, g.selSetSrcRGBFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstRGBFactor, gpuBlendOneMinusSA)
				objc.Send[struct{}](att, g.selSetSrcAlphaFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstAlphaFactor, gpuBlendOneMinusSA)
			case 2: // add
				objc.Send[struct{}](att, g.selSetRGBBlendOp, gpuBlendOpAdd)
				objc.Send[struct{}](att, g.selSetAlphaBlendOp, gpuBlendOpAdd)
				objc.Send[struct{}](att, g.selSetSrcRGBFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstRGBFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetSrcAlphaFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstAlphaFactor, gpuBlendOne)
			case 3: // screen
				objc.Send[struct{}](att, g.selSetRGBBlendOp, gpuBlendOpAdd)
				objc.Send[struct{}](att, g.selSetAlphaBlendOp, gpuBlendOpAdd)
				objc.Send[struct{}](att, g.selSetSrcRGBFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstRGBFactor, gpuBlendOneMinusSC)
				objc.Send[struct{}](att, g.selSetSrcAlphaFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstAlphaFactor, gpuBlendOneMinusSA)
			case 4: // multiply
				objc.Send[struct{}](att, g.selSetRGBBlendOp, gpuBlendOpAdd)
				objc.Send[struct{}](att, g.selSetAlphaBlendOp, gpuBlendOpAdd)
				objc.Send[struct{}](att, g.selSetSrcRGBFactor, gpuBlendDstColor)
				objc.Send[struct{}](att, g.selSetDstRGBFactor, gpuBlendOneMinusSA)
				objc.Send[struct{}](att, g.selSetSrcAlphaFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstAlphaFactor, gpuBlendOneMinusSA)
			case 5: // max
				objc.Send[struct{}](att, g.selSetRGBBlendOp, gpuBlendOpMax)
				objc.Send[struct{}](att, g.selSetAlphaBlendOp, gpuBlendOpMax)
				objc.Send[struct{}](att, g.selSetSrcRGBFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstRGBFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetSrcAlphaFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstAlphaFactor, gpuBlendOne)
			}
		}
		var nsErr objc.ID
		pipe = objc.Send[objc.ID](g.device, g.selNewRenderPipe, desc, &nsErr)
		objc.Send[struct{}](desc, g.selRelease)
		if pipe == 0 {
			return fmt.Errorf("motion gpu: pipeline build failed: %s", g.nsErrString(nsErr))
		}
		ps.pipelines[pipeKey] = pipe
	}

	uBuf := make([]byte, ps.uniformSz)
	if uniformsJSON != "" && len(ps.uniforms) > 0 {
		var vals []struct {
			Name string    `json:"name"`
			Nums []float64 `json:"nums"`
		}
		if json.Unmarshal([]byte(uniformsJSON), &vals) == nil {
			byName := make(map[string][]float64, len(vals))
			for _, v := range vals {
				byName[v.Name] = v.Nums
			}
			for _, f := range ps.uniforms {
				nums := byName[f.Name]
				if f.ElemType == "int" || f.ElemType == "uint" {
					for k := 0; k < f.Count && k < len(nums); k++ {
						binary.LittleEndian.PutUint32(uBuf[f.Offset+k*4:], uint32(int32(nums[k])))
					}
				} else if f.ElemType == "vec3" || f.ElemType == "float3" {
					for k := 0; k < f.Count; k++ {
						for c := 0; c < 3 && k*3+c < len(nums); c++ {
							binary.LittleEndian.PutUint32(uBuf[f.Offset+k*16+c*4:], math.Float32bits(float32(nums[k*3+c])))
						}
					}
				} else {
					nFloats := f.Size / 4
					for k := 0; k < nFloats && k < len(nums); k++ {
						binary.LittleEndian.PutUint32(uBuf[f.Offset+k*4:], math.Float32bits(float32(nums[k])))
					}
				}
			}
		}
	}

	var inIDs []int
	if inputIDsJSON != "" {
		_ = json.Unmarshal([]byte(inputIDsJSON), &inIDs)
	}

	cb := objc.Send[objc.ID](g.queue, g.selCmdBuffer)
	rp := objc.Send[objc.ID](objc.ID(g.clsRenderPassDesc), g.selRenderPassDesc)
	att := objc.Send[objc.ID](objc.Send[objc.ID](rp, g.selColorAttachments), g.selObjAtIdx, uintptr(0))
	objc.Send[struct{}](att, g.selSetTexture, tgt.tex)
	if blendCode > 0 {
		objc.Send[struct{}](att, g.selSetLoadAction, gpuLoadLoad)
	} else {
		objc.Send[struct{}](att, g.selSetLoadAction, gpuLoadClear)
	}
	objc.Send[struct{}](att, g.selSetStoreAction, gpuStoreStore)
	enc := objc.Send[objc.ID](cb, g.selRenderCmdEncoder, rp)
	if enc != 0 {
		sizeBuf := [4]float32{float32(tgt.w), float32(tgt.h), float32(tgt.lw), float32(tgt.lh)}
		objc.Send[struct{}](enc, g.selSetRenderPipe, pipe)
		objc.Send[struct{}](enc, g.selSetFragBytes, unsafe.Pointer(&uBuf[0]), uintptr(len(uBuf)), uintptr(0))
		objc.Send[struct{}](enc, g.selSetFragBytes, unsafe.Pointer(&sizeBuf[0]), uintptr(16), uintptr(1))
		for i, tid := range inIDs {
			if srcTgt, ok := g.targets[tid]; ok && srcTgt.tex != 0 {
				objc.Send[struct{}](enc, g.selSetFragTexture, srcTgt.tex, uintptr(i))
			}
		}
		objc.Send[struct{}](enc, g.selDrawPrimitives, gpuPrimTriangle, uintptr(0), uintptr(3))
		objc.Send[struct{}](enc, g.selEndEncoding)
	}
	objc.Send[struct{}](cb, g.selCommit)
	objc.Send[struct{}](cb, g.selWaitCompleted)
	delete(g.bitmaps, targetID)
	return nil
}

func (g *dollyGPUHost) ReadbackBitmap(targetID int) *ui.Bitmap {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if bm, ok := g.bitmaps[targetID]; ok {
		return bm
	}
	tgt, ok := g.targets[targetID]
	if !ok || tgt.tex == 0 || tgt.w <= 0 || tgt.h <= 0 {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, tgt.w, tgt.h))
	region := gpuMTLRegion{Origin: gpuMTLOrigin{}, Size: gpuMTLSize{Width: uintptr(tgt.w), Height: uintptr(tgt.h), Depth: 1}}
	if tgt.pf == gpuFmtRGBA8Unorm {
		objc.Send[struct{}](tgt.tex, g.selGetBytes, unsafe.Pointer(&img.Pix[0]), uintptr(tgt.w*4), region, uintptr(0))
	} else if tgt.pf == gpuFmtRGBA32Float {
		buf := make([]float32, tgt.w*tgt.h*4)
		objc.Send[struct{}](tgt.tex, g.selGetBytes, unsafe.Pointer(&buf[0]), uintptr(tgt.w*16), region, uintptr(0))
		for i := range tgt.w * tgt.h {
			for c := range 4 {
				img.Pix[i*4+c] = uint8(math.Round(clamp01(float64(buf[i*4+c])) * 255))
			}
		}
	} else {
		buf := make([]uint16, tgt.w*tgt.h*4)
		objc.Send[struct{}](tgt.tex, g.selGetBytes, unsafe.Pointer(&buf[0]), uintptr(tgt.w*8), region, uintptr(0))
		for i := range tgt.w * tgt.h {
			for c := range 4 {
				img.Pix[i*4+c] = uint8(math.Round(clamp01(halfToFloat64(buf[i*4+c])) * 255))
			}
		}
	}
	for i := 0; i < len(img.Pix); i += 4 {
		a := img.Pix[i+3]
		if a < 255 && (img.Pix[i] > a || img.Pix[i+1] > a || img.Pix[i+2] > a) {
			ai := int(a)
			img.Pix[i] = uint8((int(img.Pix[i])*ai + 127) / 255)
			img.Pix[i+1] = uint8((int(img.Pix[i+1])*ai + 127) / 255)
			img.Pix[i+2] = uint8((int(img.Pix[i+2])*ai + 127) / 255)
		}
	}
	bm := ui.NewBitmap(img)
	g.bitmaps[targetID] = bm
	return bm
}
