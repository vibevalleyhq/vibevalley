//go:build darwin && !ios

package motion_test

import (
	"fmt"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

const adaptiveAccumMetalSource = `#include <metal_stdlib>
using namespace metal;

struct AdaptiveQuad { float4 position [[position]]; };
vertex AdaptiveQuad adaptiveQuadVertex(uint vid [[vertex_id]]) {
  float2 p = float2((vid << 1) & 2, vid & 2);
  AdaptiveQuad q;
  q.position = float4(p.x * 2.0 - 1.0, 1.0 - p.y * 2.0, 0.0, 1.0);
  return q;
}

static inline float4 cleanSample(texture2d<float> src, uint2 px) {
  float4 c = src.read(px);
  bool ok = abs(c.r) <= 6e4 && abs(c.g) <= 6e4 && abs(c.b) <= 6e4 && abs(c.a) <= 6e4
    && isfinite(c.r) && isfinite(c.g) && isfinite(c.b) && isfinite(c.a);
  return ok ? c : float4(0.0);
}

fragment float4 adaptiveCopyClean(AdaptiveQuad q [[stage_in]], texture2d<float> src [[texture(0)]]) {
  return cleanSample(src, uint2(q.position.xy));
}

fragment float4 adaptiveAddInPlace(
  AdaptiveQuad q [[stage_in]], float4 acc [[color(0)]], texture2d<float> src [[texture(0)]]
) {
  return acc + cleanSample(src, uint2(q.position.xy));
}
`

func pixelFormatFromName(name string) uintptr {
	switch name {
	case "half":
		return mtlPixelFormatRGBA16Float
	case "float":
		return mtlPixelFormatRGBA32Float
	case "srgb":
		return mtlPixelFormatRGBA8UnormSRGB
	default:
		return mtlPixelFormatRGBA8Unorm
	}
}

func staticImageFormatSpec(format uint8) (pf uintptr, bpp int, usage uintptr) {
	switch format {
	case IRGPUPixelRGBA16Float:
		return mtlPixelFormatRGBA16Float, 8, mtlTextureUsageShaderRead
	case IRGPUPixelRGBA32Float:
		return mtlPixelFormatRGBA32Float, 16, mtlTextureUsageShaderRead
	case IRGPUPixelRGBA8UnormSRGB:
		return mtlPixelFormatRGBA8UnormSRGB, 4, mtlTextureUsageShaderRead | mtlTextureUsagePixelFormatView
	case IRGPUPixelR8Unorm:
		return mtlPixelFormatR8Unorm, 1, mtlTextureUsageShaderRead
	case IRGPUPixelRG8Unorm:
		return mtlPixelFormatRG8Unorm, 2, mtlTextureUsageShaderRead
	default:
		return mtlPixelFormatRGBA8Unorm, 4, mtlTextureUsageShaderRead
	}
}

func (e *metalEngine) ensureAdaptiveAndDepth() error {
	e.gpuMu.Lock()
	defer e.gpuMu.Unlock()
	if e.adaptiveCopyP != 0 {
		return nil
	}
	lib, err := e.compileLibrary(adaptiveAccumMetalSource, false)
	if err != nil {
		return fmt.Errorf("compile adaptiveAccum MSL: %w", err)
	}
	defer objc.Send[struct{}](lib, e.sel.release)

	makePipe := func(vName, fName string) (objc.ID, error) {
		vfn := objc.Send[objc.ID](lib, e.sel.newFunctionWithName, e.nsString(vName))
		if vfn == 0 {
			return 0, fmt.Errorf("adaptive MSL missing %s", vName)
		}
		defer objc.Send[struct{}](vfn, e.sel.release)
		ffn := objc.Send[objc.ID](lib, e.sel.newFunctionWithName, e.nsString(fName))
		if ffn == 0 {
			return 0, fmt.Errorf("adaptive MSL missing %s", fName)
		}
		defer objc.Send[struct{}](ffn, e.sel.release)
		cls := objc.GetClass("MTLRenderPipelineDescriptor")
		desc := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), e.sel.alloc), e.sel.init)
		defer objc.Send[struct{}](desc, e.sel.release)
		objc.Send[struct{}](desc, e.sel.setVertexFunction, vfn)
		objc.Send[struct{}](desc, e.sel.setFragmentFunction, ffn)
		atts := objc.Send[objc.ID](desc, e.sel.colorAttachments)
		att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
		objc.Send[struct{}](att0, e.sel.setPixelFormat, mtlPixelFormatRGBA32Float)
		var nsErr objc.ID
		pipe := objc.Send[objc.ID](e.device, e.sel.newRenderPipelineState, desc, &nsErr)
		if pipe == 0 {
			return 0, fmt.Errorf("adaptive pipeline %s failed: %s", fName, e.nsErrorString(nsErr))
		}
		return pipe, nil
	}

	cp, err := makePipe("adaptiveQuadVertex", "adaptiveCopyClean")
	if err != nil {
		return err
	}
	ap, err := makePipe("adaptiveQuadVertex", "adaptiveAddInPlace")
	if err != nil {
		objc.Send[struct{}](cp, e.sel.release)
		return err
	}
	e.adaptiveCopyP = cp
	e.adaptiveAddP = ap

	makeDepth := func(cmp uintptr, write bool) objc.ID {
		cls := objc.GetClass("MTLDepthStencilDescriptor")
		d := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), e.sel.alloc), e.sel.init)
		defer objc.Send[struct{}](d, e.sel.release)
		objc.Send[struct{}](d, e.sel.setDepthCompareFunction, cmp)
		objc.Send[struct{}](d, e.sel.setDepthWriteEnabled, write)
		return objc.Send[objc.ID](e.device, e.sel.newDepthStencilState, d)
	}
	e.meshDepthOff = makeDepth(mtlCompareFunctionLess, false)
	e.meshDepthOn = makeDepth(mtlCompareFunctionLess, true)
	return nil
}

func (st *frameExecState) execClearDepth(r *mirReader) error {
	e := st.e
	targetID, err := r.u32()
	if err != nil {
		return err
	}
	depthTex, ok := st.depths[targetID]
	if !ok || depthTex == 0 {
		return nil
	}
	st.endCompute()
	rp := objc.Send[objc.ID](e.clsRenderPass, e.sel.renderPassDescriptor)
	da := objc.Send[objc.ID](rp, e.sel.depthAttachment)
	objc.Send[struct{}](da, e.sel.setTexture, depthTex)
	objc.Send[struct{}](da, e.sel.setLoadAction, mtlLoadActionClear)
	objc.Send[struct{}](da, e.sel.setStoreAction, mtlStoreActionStore)
	objc.Send[struct{}](da, e.sel.setClearDepth, float64(1.0))
	enc := objc.Send[objc.ID](st.cb, e.sel.renderCommandEncoder, rp)
	if enc != 0 {
		objc.Send[struct{}](enc, e.sel.endEncoding)
	}
	return nil
}

func (st *frameExecState) execRenderPassMRT(r *mirReader) error {
	e := st.e
	shaderID, err := r.u32()
	if err != nil {
		return err
	}
	targetAID, err := r.u32()
	if err != nil {
		return err
	}
	targetBID, err := r.u32()
	if err != nil {
		return err
	}
	sizeW, err := r.f32()
	if err != nil {
		return err
	}
	sizeH, err := r.f32()
	if err != nil {
		return err
	}
	uOff, uLen, err := r.blobRef()
	if err != nil {
		return err
	}
	numBufs, err := r.u8()
	if err != nil {
		return err
	}
	bufs := make([]slabSlice, numBufs)
	for i := range bufs {
		bOff, bLen, err := r.blobRef()
		if err != nil {
			return err
		}
		buf, bo, err := st.blobSlice(bOff, bLen)
		if err != nil {
			return err
		}
		bufs[i] = slabSlice{buf: buf, off: bo}
	}
	numInputs, err := r.u8()
	if err != nil {
		return err
	}
	inputIDs := make([]uint32, numInputs)
	for i := range inputIDs {
		if inputIDs[i], err = r.u32(); err != nil {
			return err
		}
	}

	pipe, ok := st.s.renderPipes[shaderID]
	if !ok || pipe == 0 {
		return fmt.Errorf("unknown MIR1 MRT shaderID %d", shaderID)
	}
	st.endCompute()
	ta := st.resolveTex(targetAID)
	tb := st.resolveTex(targetBID)
	rp := objc.Send[objc.ID](e.clsRenderPass, e.sel.renderPassDescriptor)
	atts := objc.Send[objc.ID](rp, e.sel.colorAttachments)
	att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](att0, e.sel.setTexture, ta)
	objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionLoad)
	objc.Send[struct{}](att0, e.sel.setStoreAction, mtlStoreActionStore)
	att1 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(1))
	objc.Send[struct{}](att1, e.sel.setTexture, tb)
	objc.Send[struct{}](att1, e.sel.setLoadAction, mtlLoadActionLoad)
	objc.Send[struct{}](att1, e.sel.setStoreAction, mtlStoreActionStore)

	enc := objc.Send[objc.ID](st.cb, e.sel.renderCommandEncoder, rp)
	if enc == 0 {
		return fmt.Errorf("Metal MRT renderCommandEncoder returned nil")
	}
	objc.Send[struct{}](enc, e.sel.setRenderPipelineState, pipe)
	if uLen > 0 {
		raw, err := st.s.stream.Blob(uOff, uLen)
		if err != nil {
			objc.Send[struct{}](enc, e.sel.endEncoding)
			return err
		}
		objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&raw[0]), uintptr(len(raw)), uintptr(0))
	} else {
		var zero [4]float32
		objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&zero[0]), uintptr(16), uintptr(0))
	}
	twi, thi, _ := st.texSize(targetAID)
	info := [4]float32{sizeW, sizeH, float32(twi), float32(thi)}
	objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&info[0]), uintptr(16), uintptr(1))
	for i, bs := range bufs {
		objc.Send[struct{}](enc, e.sel.setFragmentBufferAtIndex, bs.buf, bs.off, uintptr(2+i))
	}
	for i, id := range inputIDs {
		objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveTex(id), uintptr(i))
	}
	objc.Send[struct{}](enc, e.sel.drawPrimitives, mtlPrimitiveTypeTriangle, uintptr(0), uintptr(3))
	objc.Send[struct{}](enc, e.sel.endEncoding)
	return nil
}

func (st *frameExecState) execDrawMesh(r *mirReader) error {
	e := st.e
	if err := e.ensureAdaptiveAndDepth(); err != nil {
		return err
	}
	shaderID, err := r.u32()
	if err != nil {
		return err
	}
	targetID, err := r.u32()
	if err != nil {
		return err
	}
	depthWrite, err := r.u8()
	if err != nil {
		return err
	}
	depthBias, err := r.f32()
	if err != nil {
		return err
	}
	slopeScale, err := r.f32()
	if err != nil {
		return err
	}
	vertexCount, err := r.u32()
	if err != nil {
		return err
	}
	indexCount, err := r.u32()
	if err != nil {
		return err
	}
	instanceCount, err := r.u32()
	if err != nil {
		return err
	}
	uOff, uLen, err := r.blobRef()
	if err != nil {
		return err
	}
	vOff, vLen, err := r.blobRef()
	if err != nil {
		return err
	}
	iOff, iLen, err := r.blobRef()
	if err != nil {
		return err
	}
	nOff, nLen, err := r.blobRef()
	if err != nil {
		return err
	}
	numInputs, err := r.u8()
	if err != nil {
		return err
	}
	inputIDs := make([]uint32, numInputs)
	for i := range inputIDs {
		if inputIDs[i], err = r.u32(); err != nil {
			return err
		}
	}

	pipe, ok := st.s.renderPipes[shaderID]
	if !ok || pipe == 0 {
		return fmt.Errorf("unknown MIR1 mesh shaderID %d", shaderID)
	}
	vbuf, vbufOff, err := st.blobSlice(vOff, vLen)
	if err != nil {
		return err
	}
	var ibuf objc.ID
	var ibufOff uintptr
	if iLen > 0 && indexCount > 0 {
		if ibuf, ibufOff, err = st.blobSlice(iOff, iLen); err != nil {
			return err
		}
	}
	var nbuf objc.ID
	var nbufOff uintptr
	if nLen > 0 {
		if nbuf, nbufOff, err = st.blobSlice(nOff, nLen); err != nil {
			return err
		}
	}

	st.endCompute()
	target := st.resolveTex(targetID)
	depthTex := st.depths[targetID]
	rp := objc.Send[objc.ID](e.clsRenderPass, e.sel.renderPassDescriptor)
	atts := objc.Send[objc.ID](rp, e.sel.colorAttachments)
	att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](att0, e.sel.setTexture, target)
	objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionLoad)
	objc.Send[struct{}](att0, e.sel.setStoreAction, mtlStoreActionStore)
	if depthTex != 0 {
		da := objc.Send[objc.ID](rp, e.sel.depthAttachment)
		objc.Send[struct{}](da, e.sel.setTexture, depthTex)
		objc.Send[struct{}](da, e.sel.setLoadAction, mtlLoadActionLoad)
		objc.Send[struct{}](da, e.sel.setStoreAction, mtlStoreActionStore)
	}

	enc := objc.Send[objc.ID](st.cb, e.sel.renderCommandEncoder, rp)
	if enc == 0 {
		return fmt.Errorf("Metal mesh renderCommandEncoder returned nil")
	}
	objc.Send[struct{}](enc, e.sel.setRenderPipelineState, pipe)
	objc.Send[struct{}](enc, e.sel.setDepthBias, depthBias, slopeScale, float32(0))
	if depthTex != 0 {
		if depthWrite != 0 {
			objc.Send[struct{}](enc, e.sel.setDepthStencilState, e.meshDepthOn)
		} else {
			objc.Send[struct{}](enc, e.sel.setDepthStencilState, e.meshDepthOff)
		}
	}
	if uLen > 0 {
		raw, err := st.s.stream.Blob(uOff, uLen)
		if err != nil {
			objc.Send[struct{}](enc, e.sel.endEncoding)
			return err
		}
		objc.Send[struct{}](enc, e.sel.setVertexBytesAtIndex, unsafe.Pointer(&raw[0]), uintptr(len(raw)), uintptr(0))
		objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&raw[0]), uintptr(len(raw)), uintptr(0))
	} else {
		var zero [4]float32
		objc.Send[struct{}](enc, e.sel.setVertexBytesAtIndex, unsafe.Pointer(&zero[0]), uintptr(16), uintptr(0))
		objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&zero[0]), uintptr(16), uintptr(0))
	}
	objc.Send[struct{}](enc, e.sel.setVertexBufferAtIndex, vbuf, vbufOff, uintptr(1))
	if nbuf != 0 {
		objc.Send[struct{}](enc, e.sel.setVertexBufferAtIndex, nbuf, nbufOff, uintptr(2))
	}
	for i, id := range inputIDs {
		objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveTex(id), uintptr(i))
	}
	n := max(uint32(1), instanceCount)
	if ibuf != 0 && indexCount > 0 {
		objc.Send[struct{}](enc, e.sel.drawIndexedPrimitivesInstanced,
			mtlPrimitiveTypeTriangle, uintptr(indexCount), mtlIndexTypeUInt32, ibuf, ibufOff, uintptr(n))
	} else {
		objc.Send[struct{}](enc, e.sel.drawPrimitivesInstanced,
			mtlPrimitiveTypeTriangle, uintptr(0), uintptr(vertexCount), uintptr(n))
	}
	objc.Send[struct{}](enc, e.sel.endEncoding)
	return nil
}

func (st *frameExecState) execDrawLines(r *mirReader) error {
	e := st.e
	shaderID, err := r.u32()
	if err != nil {
		return err
	}
	targetID, err := r.u32()
	if err != nil {
		return err
	}
	count, err := r.u32()
	if err != nil {
		return err
	}
	size0, err := r.f32()
	if err != nil {
		return err
	}
	size1, err := r.f32()
	if err != nil {
		return err
	}
	scale, err := r.f32()
	if err != nil {
		return err
	}
	alpha, err := r.f32()
	if err != nil {
		return err
	}
	segOff, segLen, err := r.blobRef()
	if err != nil {
		return err
	}
	if count == 0 {
		return nil
	}
	pipe, ok := st.s.renderPipes[shaderID]
	if !ok || pipe == 0 {
		return fmt.Errorf("unknown MIR1 lines shaderID %d", shaderID)
	}
	segBuf, segBufOff, err := st.blobSlice(segOff, segLen)
	if err != nil {
		return err
	}

	st.endCompute()
	target := st.resolveTex(targetID)
	rp := objc.Send[objc.ID](e.clsRenderPass, e.sel.renderPassDescriptor)
	atts := objc.Send[objc.ID](rp, e.sel.colorAttachments)
	att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](att0, e.sel.setTexture, target)
	objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionLoad)
	objc.Send[struct{}](att0, e.sel.setStoreAction, mtlStoreActionStore)

	enc := objc.Send[objc.ID](st.cb, e.sel.renderCommandEncoder, rp)
	if enc == 0 {
		return fmt.Errorf("Metal lines renderCommandEncoder returned nil")
	}
	objc.Send[struct{}](enc, e.sel.setRenderPipelineState, pipe)
	objc.Send[struct{}](enc, e.sel.setVertexBufferAtIndex, segBuf, segBufOff, uintptr(0))
	info := [4]float32{size0, size1, scale, alpha}
	objc.Send[struct{}](enc, e.sel.setVertexBytesAtIndex, unsafe.Pointer(&info[0]), uintptr(16), uintptr(1))
	objc.Send[struct{}](enc, e.sel.drawPrimitivesInstanced, mtlPrimitiveTypeTriangle, uintptr(0), uintptr(6), uintptr(count))
	objc.Send[struct{}](enc, e.sel.endEncoding)
	return nil
}

func (st *frameExecState) execAdaptiveAccum(r *mirReader) error {
	e := st.e
	if err := e.ensureAdaptiveAndDepth(); err != nil {
		return err
	}
	srcID, err := r.u32()
	if err != nil {
		return err
	}
	dstID, err := r.u32()
	if err != nil {
		return err
	}
	overwrite, err := r.u8()
	if err != nil {
		return err
	}
	st.endCompute()
	rp := objc.Send[objc.ID](e.clsRenderPass, e.sel.renderPassDescriptor)
	atts := objc.Send[objc.ID](rp, e.sel.colorAttachments)
	att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](att0, e.sel.setTexture, st.resolveTex(dstID))
	if overwrite != 0 {
		objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionDontCare)
	} else {
		objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionLoad)
	}
	objc.Send[struct{}](att0, e.sel.setStoreAction, mtlStoreActionStore)

	enc := objc.Send[objc.ID](st.cb, e.sel.renderCommandEncoder, rp)
	if enc == 0 {
		return fmt.Errorf("Metal adaptiveAccum renderCommandEncoder returned nil")
	}
	if overwrite != 0 {
		objc.Send[struct{}](enc, e.sel.setRenderPipelineState, e.adaptiveCopyP)
	} else {
		objc.Send[struct{}](enc, e.sel.setRenderPipelineState, e.adaptiveAddP)
	}
	objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveTex(srcID), uintptr(0))
	objc.Send[struct{}](enc, e.sel.drawPrimitives, mtlPrimitiveTypeTriangle, uintptr(0), uintptr(3))
	objc.Send[struct{}](enc, e.sel.endEncoding)
	return nil
}

const videoYCbCrMetalSource = `#include <metal_stdlib>
using namespace metal;
struct VideoQuad { float4 position [[position]]; float2 uv; };
struct VideoUniforms { float4 source; float4 place; float4 r; float4 g; float4 b; float2 taps; float2 planes; };
vertex VideoQuad videoVertex(uint vid [[vertex_id]]) {
  float2 p = float2((vid << 1) & 2, vid & 2);
  VideoQuad q;
  q.position = float4(p.x * 2.0 - 1.0, 1.0 - p.y * 2.0, 0.0, 1.0);
  q.uv = p;
  return q;
}
fragment float4 videoFragment(VideoQuad q [[stage_in]], constant VideoUniforms& u [[buffer(0)]],
                              texture2d<float> luma [[texture(0)]], texture2d<float> chroma [[texture(1)]],
                              sampler s [[sampler(0)]]) {
  if (q.position.x < u.place.x || q.position.y < u.place.y ||
      q.position.x >= u.place.x + u.place.z || q.position.y >= u.place.y + u.place.w) {
    discard_fragment();
  }
  float2 foot = u.source.zw / u.place.zw;
  float2 corner = u.source.xy + (q.position.xy - u.place.xy - 0.5) * foot;
  float2 cell = foot / u.taps;
  float3 yuv = 0.0;
  for (int j = 0; j < int(u.taps.y); j++) {
    for (int i = 0; i < int(u.taps.x); i++) {
      float2 p = (corner + (float2(i, j) + 0.5) * cell) / u.planes;
      yuv += float3(luma.sample(s, p).r, chroma.sample(s, p).rg);
    }
  }
  yuv /= u.taps.x * u.taps.y;
  float3 rgb = float3(dot(u.r.xyz, yuv) + u.r.w, dot(u.g.xyz, yuv) + u.g.w, dot(u.b.xyz, yuv) + u.b.w);
  return float4(saturate(rgb), 1.0).bgra;
}
`

func (e *metalEngine) ensureVideoPipeline() error {
	e.gpuMu.Lock()
	defer e.gpuMu.Unlock()
	if e.videoPipe != 0 {
		return nil
	}
	lib, err := e.compileLibrary(videoYCbCrMetalSource, false)
	if err != nil {
		return fmt.Errorf("compile videoYCbCr MSL: %w", err)
	}
	defer objc.Send[struct{}](lib, e.sel.release)
	vfn := objc.Send[objc.ID](lib, e.sel.newFunctionWithName, e.nsString("videoVertex"))
	if vfn == 0 {
		return fmt.Errorf("videoYCbCr MSL missing videoVertex")
	}
	defer objc.Send[struct{}](vfn, e.sel.release)
	ffn := objc.Send[objc.ID](lib, e.sel.newFunctionWithName, e.nsString("videoFragment"))
	if ffn == 0 {
		return fmt.Errorf("videoYCbCr MSL missing videoFragment")
	}
	defer objc.Send[struct{}](ffn, e.sel.release)
	cls := objc.GetClass("MTLRenderPipelineDescriptor")
	desc := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), e.sel.alloc), e.sel.init)
	defer objc.Send[struct{}](desc, e.sel.release)
	objc.Send[struct{}](desc, e.sel.setVertexFunction, vfn)
	objc.Send[struct{}](desc, e.sel.setFragmentFunction, ffn)
	atts := objc.Send[objc.ID](desc, e.sel.colorAttachments)
	att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](att0, e.sel.setPixelFormat, mtlPixelFormatRGBA8Unorm)
	var nsErr objc.ID
	pipe := objc.Send[objc.ID](e.device, e.sel.newRenderPipelineState, desc, &nsErr)
	if pipe == 0 {
		return fmt.Errorf("videoYCbCr pipeline failed: %s", e.nsErrorString(nsErr))
	}
	e.videoPipe = pipe
	return nil
}

func (st *frameExecState) execVideoYCbCr(r *mirReader) error {
	e := st.e
	if err := e.ensureVideoPipeline(); err != nil {
		return err
	}
	targetID, err := r.u32()
	if err != nil {
		return err
	}
	lumaID, err := r.u32()
	if err != nil {
		return err
	}
	chromaID, err := r.u32()
	if err != nil {
		return err
	}
	clearFlag, err := r.u8()
	if err != nil {
		return err
	}
	uOff, uLen, err := r.blobRef()
	if err != nil {
		return err
	}
	uRaw, err := st.s.stream.Blob(uOff, uLen)
	if err != nil {
		return err
	}
	st.endCompute()
	rp := objc.Send[objc.ID](e.clsRenderPass, e.sel.renderPassDescriptor)
	atts := objc.Send[objc.ID](rp, e.sel.colorAttachments)
	att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](att0, e.sel.setTexture, st.resolveTex(targetID))
	if clearFlag != 0 {
		objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionClear)
		objc.Send[struct{}](att0, e.sel.setClearColor, mtlClearColor{0, 0, 0, 0})
	} else {
		objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionLoad)
	}
	objc.Send[struct{}](att0, e.sel.setStoreAction, mtlStoreActionStore)
	enc := objc.Send[objc.ID](st.cb, e.sel.renderCommandEncoder, rp)
	if enc == 0 {
		return fmt.Errorf("Metal videoYCbCr renderCommandEncoder returned nil")
	}
	objc.Send[struct{}](enc, e.sel.setRenderPipelineState, e.videoPipe)
	if len(uRaw) > 0 {
		objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&uRaw[0]), uintptr(len(uRaw)), uintptr(0))
	}
	objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveTex(lumaID), uintptr(0))
	objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveTex(chromaID), uintptr(1))
	objc.Send[struct{}](enc, e.sel.setFragmentSamplerAtIndex, e.smpLinear, uintptr(0))
	objc.Send[struct{}](enc, e.sel.drawPrimitives, mtlPrimitiveTypeTriangle, uintptr(0), uintptr(3))
	objc.Send[struct{}](enc, e.sel.endEncoding)
	return nil
}
