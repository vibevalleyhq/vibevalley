//go:build darwin && !ios

package motion

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

const (
	gpuFmtDepth32Float  uintptr = 252
	gpuCmpLess          uintptr = 1
	gpuCmpAlways        uintptr = 7
	gpuResStorageShared uintptr = 0
	gpuIndexTypeUInt32  uintptr = 1
)

func (g *dollyGPUHost) UploadBuffer(data []float32) (int, error) {
	if g == nil || len(data) == 0 {
		return 0, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.buffers == nil {
		g.buffers = make(map[int]objc.ID)
	}
	selNewBuf := objc.RegisterName("newBufferWithBytes:length:options:")
	buf := objc.Send[objc.ID](g.device, selNewBuf, unsafe.Pointer(&data[0]), uintptr(len(data)*4), gpuResStorageShared)
	if buf == 0 {
		return 0, fmt.Errorf("motion gpu: failed to allocate %d-float buffer", len(data))
	}
	id := g.nextID
	g.nextID++
	g.buffers[id] = buf
	return id, nil
}

func (g *dollyGPUHost) UploadUint32Buffer(data []uint32) (int, error) {
	if g == nil || len(data) == 0 {
		return 0, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.buffers == nil {
		g.buffers = make(map[int]objc.ID)
	}
	selNewBuf := objc.RegisterName("newBufferWithBytes:length:options:")
	buf := objc.Send[objc.ID](g.device, selNewBuf, unsafe.Pointer(&data[0]), uintptr(len(data)*4), gpuResStorageShared)
	if buf == 0 {
		return 0, fmt.Errorf("motion gpu: failed to allocate %d-uint32 buffer", len(data))
	}
	id := g.nextID
	g.nextID++
	g.buffers[id] = buf
	return id, nil
}

func buildDollyMSLPrelude(source string) string {
	var prelude strings.Builder
	prelude.WriteString(`#include <metal_stdlib>
using namespace metal;
constexpr sampler linearClamp(filter::linear, address::clamp_to_edge);
constexpr sampler nearestClamp(filter::nearest, address::clamp_to_edge);
constexpr sampler linearRepeat(filter::linear, address::repeat);
constexpr sampler nearestRepeat(filter::nearest, address::repeat);
constexpr sampler linearClampRepeat(filter::linear, s_address::clamp_to_edge, t_address::repeat);
constexpr sampler linearRepeatClamp(filter::linear, s_address::repeat, t_address::clamp_to_edge);
constexpr sampler linearMipClamp(filter::linear, mip_filter::linear, address::clamp_to_edge);
constexpr sampler linearMipRepeat(filter::linear, mip_filter::linear, address::repeat);
constexpr sampler linearMipClampRepeat(filter::linear, mip_filter::linear, s_address::clamp_to_edge, t_address::repeat);
constexpr sampler linearMipRepeatClamp(filter::linear, mip_filter::linear, s_address::repeat, t_address::clamp_to_edge);
struct PassIn { float2 uv; float2 pixel; float2 position; float2 size; float2 texel; float scale; };
struct ShadeOut { float4 c0 [[color(0)]]; float4 c1 [[color(1)]]; };
typedef PassIn ShaderIn;
`)
	prelude.WriteString("static inline float _vvHash12(float2 p) { float3 p3 = fract(float3(p.xyx) * 0.1031f); p3 += dot(p3, p3.yzx + 33.33f); return fract((p3.x + p3.y) * p3.z); }\n")
	if !strings.Contains(source, "float3 srgbToLinear(") {
		prelude.WriteString("static inline float3 srgbToLinear(float3 c) { return select(pow((c + 0.055f) / 1.055f, 2.4f), c / 12.92f, c <= 0.04045f); }\n")
	}
	if !strings.Contains(source, "float3 linearToSrgb(") {
		prelude.WriteString("static inline float3 linearToSrgb(float3 c) { c = max(c, float3(0.0f)); return select(1.055f * pow(c, 1.0f / 2.4f) - 0.055f, 12.92f * c, c <= 0.0031308f); }\n")
	}
	if !strings.Contains(source, "float hash12(") {
		prelude.WriteString("static inline float hash12(float2 p) { return _vvHash12(p); }\n")
	}
	if !strings.Contains(source, "float2 hash22(") {
		prelude.WriteString("static inline float2 hash22(float2 p) { float3 p3 = fract(float3(p.xyx) * float3(0.1031f, 0.1030f, 0.0973f)); p3 += dot(p3, p3.yzx + 33.33f); return fract((p3.xx + p3.yz) * p3.zy); }\n")
	}
	if !strings.Contains(source, "float valueNoise2(") {
		prelude.WriteString("static inline float valueNoise2(float2 p) { float2 i = floor(p); float2 f = fract(p); f = f * f * (3.0f - 2.0f * f); float a = _vvHash12(i); float b = _vvHash12(i + float2(1.0f, 0.0f)); float c = _vvHash12(i + float2(0.0f, 1.0f)); float d = _vvHash12(i + float2(1.0f, 1.0f)); return mix(mix(a, b, f.x), mix(c, d, f.x), f.y); }\n")
	}
	if !strings.Contains(source, "float fbm2(") {
		prelude.WriteString("static inline float fbm2(float2 p, int octaves = 4, float lacunarity = 2.0f, float gain = 0.5f) { float val = 0.0f, amp = 0.5f; for (int i = 0; i < octaves; i++) { val += amp * valueNoise2(p); p *= lacunarity; amp *= gain; } return val; }\n")
	}
	return prelude.String()
}

func (g *dollyGPUHost) CompileMesh(source, uniformsJSON, inputsJSON string) (int, error) {
	var rawFields []dollyGPUUniformField
	if uniformsJSON != "" {
		_ = json.Unmarshal([]byte(uniformsJSON), &rawFields)
	}
	var inputNames []string
	if inputsJSON != "" {
		_ = json.Unmarshal([]byte(inputsJSON), &inputNames)
	}
	fields, uSize, uStruct := layoutUniformFields(rawFields)

	fullMSL := buildDollyMSLPrelude(source) + uStruct + source

	g.mu.Lock()
	defer g.mu.Unlock()
	var nsErr objc.ID
	lib := objc.Send[objc.ID](g.device, g.selNewLibWithSrc, g.nsString(fullMSL), objc.ID(0), &nsErr)
	if lib == 0 {
		return 0, fmt.Errorf("mesh shader does not compile: %s", g.nsErrString(nsErr))
	}
	vfn := objc.Send[objc.ID](lib, g.selNewFnWithName, g.nsString("meshVertex"))
	ffn := objc.Send[objc.ID](lib, g.selNewFnWithName, g.nsString("meshFragment"))
	if vfn == 0 || ffn == 0 {
		objc.Send[struct{}](lib, g.selRelease)
		return 0, fmt.Errorf("mesh shader missing meshVertex/meshFragment")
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

func (g *dollyGPUHost) ensureDepthTexture(tgt *dollyGPUTarget) objc.ID {
	if tgt.depthTex != 0 {
		return tgt.depthTex
	}
	desc := objc.Send[objc.ID](objc.ID(g.clsTexDesc), g.selTex2DDesc, gpuFmtDepth32Float, uintptr(tgt.w), uintptr(tgt.h), false)
	objc.Send[struct{}](desc, g.selSetUsage, gpuUsageRenderTgt)
	objc.Send[struct{}](desc, g.selSetStorageMode, uintptr(2)) // MTLStorageModePrivate
	tgt.depthTex = objc.Send[objc.ID](g.device, g.selNewTexWithDesc, desc)
	return tgt.depthTex
}

func (g *dollyGPUHost) getDepthState(write bool) objc.ID {
	idx := 0
	if write {
		idx = 1
	}
	if g.depthStates[idx] != 0 {
		return g.depthStates[idx]
	}
	cls := objc.GetClass("MTLDepthStencilDescriptor")
	d := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), g.selAlloc), g.selInit)
	objc.Send[struct{}](d, objc.RegisterName("setDepthCompareFunction:"), gpuCmpLess)
	objc.Send[struct{}](d, objc.RegisterName("setDepthWriteEnabled:"), write)
	st := objc.Send[objc.ID](g.device, objc.RegisterName("newDepthStencilStateWithDescriptor:"), d)
	objc.Send[struct{}](d, g.selRelease)
	g.depthStates[idx] = st
	return st
}

func (g *dollyGPUHost) DrawMesh(meshID, targetID, vBufID, vertexCount, idxBufID, indexCount, iBufID, instanceCount int, uniformsJSON, inputIDsJSON, blend string, depthWrite bool) error {
	if (vertexCount <= 0 && indexCount <= 0) || instanceCount <= 0 {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	ps, ok := g.passes[meshID]
	if !ok {
		return fmt.Errorf("motion gpu: unknown mesh %d", meshID)
	}
	tgt, ok := g.targets[targetID]
	if !ok {
		return fmt.Errorf("motion gpu: unknown target %d", targetID)
	}
	depthTex := g.ensureDepthTexture(tgt)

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
	pipeKey := uint64(tgt.pf)<<8 | blendCode | (1 << 24) // bit 24 = depth-attached mesh pipeline
	pipe, ok := ps.pipelines[pipeKey]
	if !ok {
		desc := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(g.clsRenderPipeDesc), g.selAlloc), g.selInit)
		objc.Send[struct{}](desc, g.selSetVertexFn, ps.vfn)
		objc.Send[struct{}](desc, g.selSetFragFn, ps.ffn)
		att := objc.Send[objc.ID](objc.Send[objc.ID](desc, g.selColorAttachments), g.selObjAtIdx, uintptr(0))
		objc.Send[struct{}](att, g.selSetPixelFormat, tgt.pf)
		objc.Send[struct{}](desc, objc.RegisterName("setDepthAttachmentPixelFormat:"), gpuFmtDepth32Float)
		if blendCode > 0 {
			objc.Send[struct{}](att, g.selSetBlendEnabled, true)
			objc.Send[struct{}](att, g.selSetRGBBlendOp, gpuBlendOpAdd)
			objc.Send[struct{}](att, g.selSetAlphaBlendOp, gpuBlendOpAdd)
			if blendCode == 2 {
				objc.Send[struct{}](att, g.selSetSrcRGBFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstRGBFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetSrcAlphaFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstAlphaFactor, gpuBlendOne)
			} else {
				objc.Send[struct{}](att, g.selSetSrcRGBFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstRGBFactor, gpuBlendOneMinusSA)
				objc.Send[struct{}](att, g.selSetSrcAlphaFactor, gpuBlendOne)
				objc.Send[struct{}](att, g.selSetDstAlphaFactor, gpuBlendOneMinusSA)
			}
		}
		var nsErr objc.ID
		pipe = objc.Send[objc.ID](g.device, g.selNewRenderPipe, desc, &nsErr)
		objc.Send[struct{}](desc, g.selRelease)
		if pipe == 0 {
			return fmt.Errorf("motion gpu: mesh pipeline failed: %s", g.nsErrString(nsErr))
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
	objc.Send[struct{}](att, g.selSetLoadAction, gpuLoadLoad)
	objc.Send[struct{}](att, g.selSetStoreAction, gpuStoreStore)

	da := objc.Send[objc.ID](rp, objc.RegisterName("depthAttachment"))
	objc.Send[struct{}](da, g.selSetTexture, depthTex)
	if tgt.depthDirty {
		objc.Send[struct{}](da, g.selSetLoadAction, gpuLoadClear)
		objc.Send[struct{}](da, objc.RegisterName("setClearDepth:"), float64(1.0))
		tgt.depthDirty = false
	} else {
		objc.Send[struct{}](da, g.selSetLoadAction, gpuLoadLoad)
	}
	objc.Send[struct{}](da, g.selSetStoreAction, gpuStoreStore)

	enc := objc.Send[objc.ID](cb, g.selRenderCmdEncoder, rp)
	if enc != 0 {
		objc.Send[struct{}](enc, g.selSetRenderPipe, pipe)
		objc.Send[struct{}](enc, objc.RegisterName("setDepthStencilState:"), g.getDepthState(depthWrite))
		objc.Send[struct{}](enc, objc.RegisterName("setVertexBytes:length:atIndex:"), unsafe.Pointer(&uBuf[0]), uintptr(len(uBuf)), uintptr(0))
		objc.Send[struct{}](enc, g.selSetFragBytes, unsafe.Pointer(&uBuf[0]), uintptr(len(uBuf)), uintptr(0))
		if vBuf, ok := g.buffers[vBufID]; ok && vBuf != 0 {
			objc.Send[struct{}](enc, objc.RegisterName("setVertexBuffer:offset:atIndex:"), vBuf, uintptr(0), uintptr(1))
		}
		if iBuf, ok := g.buffers[iBufID]; ok && iBuf != 0 {
			objc.Send[struct{}](enc, objc.RegisterName("setVertexBuffer:offset:atIndex:"), iBuf, uintptr(0), uintptr(2))
		}
		for i, tid := range inIDs {
			if srcTgt, ok := g.targets[tid]; ok && srcTgt.tex != 0 {
				objc.Send[struct{}](enc, g.selSetFragTexture, srcTgt.tex, uintptr(i))
			}
		}
		if idxBufID > 0 && indexCount > 0 {
			if idxBuf, ok := g.buffers[idxBufID]; ok && idxBuf != 0 {
				objc.Send[struct{}](enc, objc.RegisterName("drawIndexedPrimitives:indexCount:indexType:indexBuffer:indexBufferOffset:instanceCount:"),
					gpuPrimTriangle, uintptr(indexCount), gpuIndexTypeUInt32, idxBuf, uintptr(0), uintptr(instanceCount))
			}
		} else {
			objc.Send[struct{}](enc, objc.RegisterName("drawPrimitives:vertexStart:vertexCount:instanceCount:"),
				gpuPrimTriangle, uintptr(0), uintptr(vertexCount), uintptr(instanceCount))
		}
		objc.Send[struct{}](enc, g.selEndEncoding)
	}
	objc.Send[struct{}](cb, g.selCommit)
	objc.Send[struct{}](cb, g.selWaitCompleted)
	delete(g.bitmaps, targetID)
	return nil
}

func (g *dollyGPUHost) UploadRGBA(targetID int, img *image.RGBA, decodeSRGB bool) error {
	if g == nil || img == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	tgt, ok := g.targets[targetID]
	if !ok || tgt.tex == 0 {
		return nil
	}
	w, h := tgt.w, tgt.h
	ib := img.Bounds()
	if ib.Dx() != w || ib.Dy() != h {
		return nil
	}
	region := gpuMTLRegion{Origin: gpuMTLOrigin{}, Size: gpuMTLSize{Width: uintptr(w), Height: uintptr(h), Depth: 1}}
	srgbDec := func(u uint8) float32 {
		v := float64(u) / 255.0
		if !decodeSRGB {
			return float32(v)
		}
		if v <= 0.04045 {
			return float32(v / 12.92)
		}
		return float32(math.Pow((v+0.055)/1.055, 2.4))
	}
	switch tgt.pf {
	case gpuFmtRGBA8Unorm:
		objc.Send[struct{}](tgt.tex, g.selReplaceRegion, region, uintptr(0), unsafe.Pointer(&img.Pix[0]), uintptr(img.Stride))
	case gpuFmtRGBA32Float:
		buf := make([]float32, w*h*4)
		for y := range h {
			row := y * img.Stride
			for x := range w {
				so := row + x*4
				do := (y*w + x) * 4
				buf[do] = srgbDec(img.Pix[so])
				buf[do+1] = srgbDec(img.Pix[so+1])
				buf[do+2] = srgbDec(img.Pix[so+2])
				buf[do+3] = float32(img.Pix[so+3]) / 255.0
			}
		}
		objc.Send[struct{}](tgt.tex, g.selReplaceRegion, region, uintptr(0), unsafe.Pointer(&buf[0]), uintptr(w*16))
	default: // RGBA16Float
		buf := make([]uint16, w*h*4)
		for y := range h {
			row := y * img.Stride
			for x := range w {
				so := row + x*4
				do := (y*w + x) * 4
				buf[do] = float32ToHalf(srgbDec(img.Pix[so]))
				buf[do+1] = float32ToHalf(srgbDec(img.Pix[so+1]))
				buf[do+2] = float32ToHalf(srgbDec(img.Pix[so+2]))
				buf[do+3] = float32ToHalf(float32(img.Pix[so+3]) / 255.0)
			}
		}
		objc.Send[struct{}](tgt.tex, g.selReplaceRegion, region, uintptr(0), unsafe.Pointer(&buf[0]), uintptr(w*8))
	}
	delete(g.bitmaps, targetID)
	return nil
}

func (g *dollyGPUHost) UploadFloats(targetID int, data []float32) error {
	if g == nil || len(data) == 0 {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	tgt, ok := g.targets[targetID]
	if !ok || tgt.tex == 0 {
		return nil
	}
	w, h := tgt.w, tgt.h
	need := w * h * 4
	buf := make([]float32, need)
	if len(data) == w*h {
		for i := range w * h {
			v := data[i]
			buf[i*4], buf[i*4+1], buf[i*4+2], buf[i*4+3] = v, v, v, 1
		}
	} else {
		copy(buf, data)
	}
	region := gpuMTLRegion{Origin: gpuMTLOrigin{}, Size: gpuMTLSize{Width: uintptr(w), Height: uintptr(h), Depth: 1}}
	switch tgt.pf {
	case gpuFmtRGBA32Float:
		objc.Send[struct{}](tgt.tex, g.selReplaceRegion, region, uintptr(0), unsafe.Pointer(&buf[0]), uintptr(w*16))
	case gpuFmtRGBA16Float:
		hb := make([]uint16, need)
		for i, v := range buf {
			hb[i] = float32ToHalf(v)
		}
		objc.Send[struct{}](tgt.tex, g.selReplaceRegion, region, uintptr(0), unsafe.Pointer(&hb[0]), uintptr(w*8))
	default:
		ub := make([]byte, need)
		for i, v := range buf {
			ub[i] = uint8(math.Round(clamp01(float64(v)) * 255))
		}
		objc.Send[struct{}](tgt.tex, g.selReplaceRegion, region, uintptr(0), unsafe.Pointer(&ub[0]), uintptr(w*4))
	}
	delete(g.bitmaps, targetID)
	return nil
}

func float32ToHalf(f float32) uint16 {
	bits := math.Float32bits(f)
	sign := uint16((bits >> 16) & 0x8000)
	exp := int((bits>>23)&0xFF) - 127 + 15
	mant := (bits >> 13) & 0x03FF
	if exp <= 0 {
		return sign
	}
	if exp >= 31 {
		return sign | 0x7C00
	}
	return sign | uint16(exp<<10) | uint16(mant)
}

func halfToFloat64(h uint16) float64 {
	s := (h >> 15) & 1
	e := int((h >> 10) & 0x1F)
	m := int(h & 0x3FF)
	var v float64
	switch e {
	case 0:
		v = math.Ldexp(float64(m), -24)
	case 31:
		v = 1.0
	default:
		v = math.Ldexp(float64(m+1024), e-25)
	}
	if s == 1 {
		return -v
	}
	return v
}
