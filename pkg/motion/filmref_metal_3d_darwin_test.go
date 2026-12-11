//go:build darwin && !ios

package motion_test

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

type metal3DState struct {
	mu            sync.Mutex
	lib           objc.ID
	vertexDesc    objc.ID
	shadowSampler objc.ID
	trilinear     objc.ID
	blankDepth    objc.ID
	depthStates   [4]objc.ID // idx = (test?1:0) | (write?2:0)
	pipelines     map[uint64]objc.ID
}

type s3dProgramInfo struct {
	vertex      string
	fragment    string
	usesVtxDesc bool
}

var s3dPrograms = [22]s3dProgramInfo{
	0:  {"meshVertex", "physicalFragment", true},
	1:  {"meshPBRVertex", "physicalPBRFragment", true},
	2:  {"meshVertex", "basicFragment", true},
	3:  {"meshPBRVertex", "shadowCatcherFragment", true},
	4:  {"instancedMeshVertex", "instancedPhysicalFragment", true},
	5:  {"instancedMeshVertex", "instancedBasicFragment", true},
	6:  {"spriteVertex", "basicFragment", true},
	7:  {"skyVertex", "skyFragment", true},
	8:  {"dustVertex", "dustFragment", true},
	9:  {"shadowVertex", "", true},
	10: {"instancedShadowVertex", "", true},
	11: {"quadVertex", "highPassFragment", false},
	12: {"quadVertex", "blurFragment", false},
	13: {"quadVertex", "compositeFragment", false},
	14: {"quadVertex", "copyFragment", false},
	15: {"quadVertex", "outputFragment", false},
	16: {"quadVertex", "outputTransparentFragment", false},
	17: {"quadVertex", "gradeFragment", false},
	18: {"quadVertex", "gradeTransparentFragment", false},
	19: {"quadVertex", "outputGradeFragment", false},
	20: {"quadVertex", "outputGradeTransparentFragment", false},
	21: {"quadVertex", "canvasToTexture3DFragment", false},
}

func (e *metalEngine) ensureScene3D() (*metal3DState, error) {
	e.s3dMu.Lock()
	defer e.s3dMu.Unlock()
	if e.s3d != nil {
		return e.s3d, nil
	}
	lib, err := e.compileLibrary(scene3DMetalSource, false)
	if err != nil {
		return nil, fmt.Errorf("compile Scene3D.metal: %w", err)
	}
	// Vertex descriptor: attr 0 float3 buf 10 stride 12, attr 1 float3 buf 11 stride 12, attr 2 float2 buf 12 stride 8.
	vdCls := objc.GetClass("MTLVertexDescriptor")
	vd := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(vdCls), e.sel.alloc), e.sel.init)
	attrs := objc.Send[objc.ID](vd, e.sel.attributes)
	lays := objc.Send[objc.ID](vd, e.sel.layouts)
	specs := [3]struct {
		idx    uintptr
		fmt    uintptr
		stride uintptr
	}{
		{0, mtlVertexFormatFloat3, 12},
		{1, mtlVertexFormatFloat3, 12},
		{2, mtlVertexFormatFloat2, 8},
	}
	for _, sp := range specs {
		a := objc.Send[objc.ID](attrs, e.sel.objectAtIndexedSubscript, sp.idx)
		objc.Send[struct{}](a, e.sel.setFormat, sp.fmt)
		objc.Send[struct{}](a, e.sel.setBufferIndex, 10+sp.idx)
		objc.Send[struct{}](a, e.sel.setOffset, uintptr(0))
		l := objc.Send[objc.ID](lays, e.sel.objectAtIndexedSubscript, 10+sp.idx)
		objc.Send[struct{}](l, e.sel.setStride, sp.stride)
	}

	// Shadow comparison sampler.
	sdCls := objc.GetClass("MTLSamplerDescriptor")
	sd := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(sdCls), e.sel.alloc), e.sel.init)
	objc.Send[struct{}](sd, e.sel.setMinFilter, mtlSamplerFilterLinear)
	objc.Send[struct{}](sd, e.sel.setMagFilter, mtlSamplerFilterLinear)
	objc.Send[struct{}](sd, e.sel.setSAddressMode, mtlSamplerAddrClampToEdge)
	objc.Send[struct{}](sd, e.sel.setTAddressMode, mtlSamplerAddrClampToEdge)
	objc.Send[struct{}](sd, e.sel.setCompareFunction, mtlCompareFunctionLessEqual)
	shadowSmp := objc.Send[objc.ID](e.device, e.sel.newSamplerState, sd)
	objc.Send[struct{}](sd, e.sel.release)

	trilinear := e.makeSampler(mtlSamplerFilterLinear, mtlSamplerMipLinear, mtlSamplerAddrClampToEdge, 1)
	blankDepth := e.makeTexture(1, 1, mtlPixelFormatDepth32Float, false, mtlTextureUsageRenderTarget|mtlTextureUsageShaderRead, mtlStorageModePrivate)

	makeDepth := func(test, write bool) objc.ID {
		dCls := objc.GetClass("MTLDepthStencilDescriptor")
		d := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(dCls), e.sel.alloc), e.sel.init)
		defer objc.Send[struct{}](d, e.sel.release)
		cmp := mtlCompareFunctionAlways
		if test {
			cmp = mtlCompareFunctionLessEqual
		}
		objc.Send[struct{}](d, e.sel.setDepthCompareFunction, cmp)
		objc.Send[struct{}](d, e.sel.setDepthWriteEnabled, write)
		return objc.Send[objc.ID](e.device, e.sel.newDepthStencilState, d)
	}

	s3d := &metal3DState{
		lib:           lib,
		vertexDesc:    vd,
		shadowSampler: shadowSmp,
		trilinear:     trilinear,
		blankDepth:    blankDepth,
		depthStates: [4]objc.ID{
			0: makeDepth(false, false),
			1: makeDepth(true, false),
			2: makeDepth(false, true),
			3: makeDepth(true, true),
		},
		pipelines: make(map[uint64]objc.ID, 32),
	}
	e.s3d = s3d
	return s3d, nil
}

func (s3d *metal3DState) pipeline(e *metalEngine, prog uint8, pf uintptr, samples int, depth bool, blend uint8) (objc.ID, error) {
	if int(prog) >= len(s3dPrograms) {
		return 0, fmt.Errorf("invalid Scene3D program %d", prog)
	}
	var depthBit uint64
	if depth {
		depthBit = 1
	}
	key := uint64(prog) | (uint64(blend) << 8) | (depthBit << 10) | (uint64(samples&0x1F) << 11) | (uint64(pf) << 16)
	s3d.mu.Lock()
	if p, ok := s3d.pipelines[key]; ok {
		s3d.mu.Unlock()
		return p, nil
	}
	s3d.mu.Unlock()

	info := s3dPrograms[prog]
	vfn := objc.Send[objc.ID](s3d.lib, e.sel.newFunctionWithName, e.nsString(info.vertex))
	if vfn == 0 {
		return 0, fmt.Errorf("Scene3D missing vertex %s", info.vertex)
	}
	defer objc.Send[struct{}](vfn, e.sel.release)

	var ffn objc.ID
	if info.fragment != "" {
		ffn = objc.Send[objc.ID](s3d.lib, e.sel.newFunctionWithName, e.nsString(info.fragment))
		if ffn == 0 {
			return 0, fmt.Errorf("Scene3D missing fragment %s", info.fragment)
		}
		defer objc.Send[struct{}](ffn, e.sel.release)
	}

	cls := objc.GetClass("MTLRenderPipelineDescriptor")
	desc := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), e.sel.alloc), e.sel.init)
	defer objc.Send[struct{}](desc, e.sel.release)

	objc.Send[struct{}](desc, e.sel.setVertexFunction, vfn)
	if ffn != 0 {
		objc.Send[struct{}](desc, e.sel.setFragmentFunction, ffn)
	}
	if info.usesVtxDesc {
		objc.Send[struct{}](desc, e.sel.setVertexDescriptor, s3d.vertexDesc)
	}
	objc.Send[struct{}](desc, e.sel.setRasterSampleCount, uintptr(samples))
	atts := objc.Send[objc.ID](desc, e.sel.colorAttachments)
	att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](att0, e.sel.setPixelFormat, pf)
	if depth {
		objc.Send[struct{}](desc, e.sel.setDepthAttachmentPixelFormat, mtlPixelFormatDepth32Float)
	}
	if pf != mtlPixelFormatInvalid {
		switch blend {
		case 1: // normal
			objc.Send[struct{}](att0, e.sel.setBlendingEnabled, true)
			objc.Send[struct{}](att0, e.sel.setSourceRGBBlendFactor, mtlBlendFactorSourceAlpha)
			objc.Send[struct{}](att0, e.sel.setDestRGBBlendFactor, mtlBlendFactorOneMinusSourceAlpha)
			objc.Send[struct{}](att0, e.sel.setSourceAlphaBlendFactor, mtlBlendFactorOne)
			objc.Send[struct{}](att0, e.sel.setDestAlphaBlendFactor, mtlBlendFactorOneMinusSourceAlpha)
		case 2: // additive
			objc.Send[struct{}](att0, e.sel.setBlendingEnabled, true)
			objc.Send[struct{}](att0, e.sel.setSourceRGBBlendFactor, mtlBlendFactorSourceAlpha)
			objc.Send[struct{}](att0, e.sel.setDestRGBBlendFactor, mtlBlendFactorOne)
			objc.Send[struct{}](att0, e.sel.setSourceAlphaBlendFactor, mtlBlendFactorSourceAlpha)
			objc.Send[struct{}](att0, e.sel.setDestAlphaBlendFactor, mtlBlendFactorOne)
		}
	}

	var nsErr objc.ID
	p := objc.Send[objc.ID](e.device, e.sel.newRenderPipelineState, desc, &nsErr)
	if p == 0 {
		return 0, fmt.Errorf("Scene3D pipeline %d failed: %s", prog, e.nsErrorString(nsErr))
	}
	s3d.mu.Lock()
	if existing, ok := s3d.pipelines[key]; ok {
		s3d.mu.Unlock()
		objc.Send[struct{}](p, e.sel.release)
		return existing, nil
	}
	s3d.pipelines[key] = p
	s3d.mu.Unlock()
	return p, nil
}

func (e *metalEngine) makeTexture3D(pf uintptr, w, h, samples int, usage, storage uintptr) objc.ID {
	desc := objc.Send[objc.ID](e.clsTexDesc, e.sel.tex2DDescriptor, pf, uintptr(max(1, w)), uintptr(max(1, h)), false)
	objc.Send[struct{}](desc, e.sel.setUsage, usage)
	objc.Send[struct{}](desc, e.sel.setStorageMode, storage)
	if samples > 1 {
		objc.Send[struct{}](desc, e.sel.setTextureType, mtlTextureType2DMultisample)
		objc.Send[struct{}](desc, e.sel.setSampleCount, uintptr(samples))
	}
	return objc.Send[objc.ID](e.device, e.sel.newTextureWithDescriptor, desc)
}

func (st *frameExecState) resolveLinearTex(id uint32) objc.ID {
	if id == 0 {
		return st.e.blankTex
	}
	if t, ok := st.linearViews[id]; ok && t != 0 {
		return t
	}
	if t, ok := st.s.staticLinear[id]; ok && t != 0 {
		return t
	}
	if id > 0 && id < 0x8000_0000 {
		_ = st.s.ensureStaticImageLocked(id)
	}
	if base, ok := st.s.staticImages[id]; ok && base != 0 {
		v := objc.Send[objc.ID](base, st.e.sel.newTextureView, mtlPixelFormatRGBA8Unorm)
		if v != 0 {
			st.s.staticLinear[id] = v
			return v
		}
		return base
	}
	if base, ok := st.textures[id]; ok && base != 0 {
		v := objc.Send[objc.ID](base, st.e.sel.newTextureView, mtlPixelFormatRGBA8Unorm)
		if v != 0 {
			st.linearViews[id] = v
			st.ownedViews = append(st.ownedViews, v)
			return v
		}
		return base
	}
	return st.e.blankTex
}

func (st *frameExecState) execCanvasToTexture3D(r *mirReader) error {
	e := st.e
	s3d, err := e.ensureScene3D()
	if err != nil {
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
	st.endCompute()
	src := st.resolveTex(srcID)
	dst := st.resolveTex(dstID)
	level0 := objc.Send[objc.ID](dst, e.sel.newTextureViewLevels,
		mtlPixelFormatRGBA8Unorm, mtlTextureType2D, nsRange{0, 1}, nsRange{0, 1})
	if level0 == 0 {
		return fmt.Errorf("canvasToTexture3D: newTextureView failed")
	}
	defer objc.Send[struct{}](level0, e.sel.release)

	pipe, err := s3d.pipeline(e, 21, mtlPixelFormatRGBA8Unorm, 1, false, 0)
	if err != nil {
		return err
	}
	rp := objc.Send[objc.ID](e.clsRenderPass, e.sel.renderPassDescriptor)
	atts := objc.Send[objc.ID](rp, e.sel.colorAttachments)
	att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](att0, e.sel.setTexture, level0)
	objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionDontCare)
	objc.Send[struct{}](att0, e.sel.setStoreAction, mtlStoreActionStore)
	if enc := objc.Send[objc.ID](st.cb, e.sel.renderCommandEncoder, rp); enc != 0 {
		objc.Send[struct{}](enc, e.sel.setRenderPipelineState, pipe)
		objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, src, uintptr(0))
		objc.Send[struct{}](enc, e.sel.drawPrimitives, mtlPrimitiveTypeTriangle, uintptr(0), uintptr(3))
		objc.Send[struct{}](enc, e.sel.endEncoding)
	}
	if objc.Send[uintptr](dst, e.sel.mipmapLevelCount) > 1 {
		be := objc.Send[objc.ID](st.cb, e.sel.blitCommandEncoder)
		objc.Send[struct{}](be, e.sel.generateMipmapsForTexture, dst)
		objc.Send[struct{}](be, e.sel.endEncoding)
	}
	return nil
}

func (st *frameExecState) s3dQuad(s3d *metal3DState, target objc.ID, pf uintptr, prog uint8, inputs []objc.ID, blend uint8, load bool, fragBytes []byte) error {
	e := st.e
	pipe, err := s3d.pipeline(e, prog, pf, 1, false, blend)
	if err != nil {
		return err
	}
	rp := objc.Send[objc.ID](e.clsRenderPass, e.sel.renderPassDescriptor)
	atts := objc.Send[objc.ID](rp, e.sel.colorAttachments)
	att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](att0, e.sel.setTexture, target)
	if load {
		objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionLoad)
	} else {
		objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionDontCare)
	}
	objc.Send[struct{}](att0, e.sel.setStoreAction, mtlStoreActionStore)
	enc := objc.Send[objc.ID](st.cb, e.sel.renderCommandEncoder, rp)
	if enc == 0 {
		return nil
	}
	objc.Send[struct{}](enc, e.sel.setRenderPipelineState, pipe)
	for i, tex := range inputs {
		objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, tex, uintptr(i))
	}
	objc.Send[struct{}](enc, e.sel.setFragmentSamplerAtIndex, e.smpLinear, uintptr(0))
	if len(fragBytes) > 0 {
		objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&fragBytes[0]), uintptr(len(fragBytes)), uintptr(0))
	}
	objc.Send[struct{}](enc, e.sel.drawPrimitives, mtlPrimitiveTypeTriangle, uintptr(0), uintptr(3))
	objc.Send[struct{}](enc, e.sel.endEncoding)
	return nil
}

func (st *frameExecState) execScene3D(r *mirReader) error {
	e := st.e
	s3d, err := e.ensureScene3D()
	if err != nil {
		return err
	}
	targetID, err := r.u32()
	if err != nil {
		return err
	}
	w, err := r.u16()
	if err != nil {
		return err
	}
	h, err := r.u16()
	if err != nil {
		return err
	}
	flags, err := r.u8()
	if err != nil {
		return err
	}
	transparent := flags&1 != 0
	shadowActive := flags&2 != 0
	bloomActive := flags&4 != 0
	hasAberration := flags&8 != 0

	envID, err := r.u32()
	if err != nil {
		return err
	}
	frameUOff, frameULen, err := r.blobRef()
	if err != nil {
		return err
	}
	lightsOff, lightsLen, err := r.blobRef()
	if err != nil {
		return err
	}
	ogOff, ogLen, err := r.blobRef()
	if err != nil {
		return err
	}

	type bloomMipRec struct {
		w, h           uint16
		hOff, vOff     uint64
		hLen, vLen     uint32
	}
	var bloomHP [4]float32
	var bloomComp [4]float32
	var bloomMips [5]bloomMipRec
	if bloomActive {
		for i := range 4 {
			if bloomHP[i], err = r.f32(); err != nil {
				return err
			}
		}
		for i := range 4 {
			if bloomComp[i], err = r.f32(); err != nil {
				return err
			}
		}
		for i := range 5 {
			if bloomMips[i].w, err = r.u16(); err != nil {
				return err
			}
			if bloomMips[i].h, err = r.u16(); err != nil {
				return err
			}
			if bloomMips[i].hOff, bloomMips[i].hLen, err = r.blobRef(); err != nil {
				return err
			}
			if bloomMips[i].vOff, bloomMips[i].vLen, err = r.blobRef(); err != nil {
				return err
			}
		}
	}

	acquirePooled3D := func(pf uintptr, tw, th, samples int, usage, storage uintptr) objc.ID {
		k := texPoolKey{w: uint16(max(1, tw)), h: uint16(max(1, th)), pf: pf, samples: uint8(samples), usage: usage, storage: storage}
		id, _ := st.s.acquireTex(k)
		st.pooled = append(st.pooled, pooledTexRef{key: k, id: id})
		return id
	}

	st.endCompute()
	var shadowTex objc.ID
	if shadowActive {
		shadowTex = acquirePooled3D(mtlPixelFormatDepth32Float, 2048, 2048, 1, mtlTextureUsageRenderTarget|mtlTextureUsageShaderRead, mtlStorageModePrivate)
		sCount, err := r.u32()
		if err != nil {
			return err
		}
		spass := objc.Send[objc.ID](e.clsRenderPass, e.sel.renderPassDescriptor)
		da := objc.Send[objc.ID](spass, e.sel.depthAttachment)
		objc.Send[struct{}](da, e.sel.setTexture, shadowTex)
		objc.Send[struct{}](da, e.sel.setLoadAction, mtlLoadActionClear)
		objc.Send[struct{}](da, e.sel.setClearDepth, float64(1.0))
		objc.Send[struct{}](da, e.sel.setStoreAction, mtlStoreActionStore)
		senc := objc.Send[objc.ID](st.cb, e.sel.renderCommandEncoder, spass)
		if senc != 0 {
			objc.Send[struct{}](senc, e.sel.setDepthStencilState, s3d.depthStates[3])
			objc.Send[struct{}](senc, e.sel.setCullMode, mtlCullModeNone)
			regPipe, err := s3d.pipeline(e, 9, mtlPixelFormatInvalid, 1, true, 0)
			if err != nil {
				objc.Send[struct{}](senc, e.sel.endEncoding)
				return err
			}
			instPipe, err := s3d.pipeline(e, 10, mtlPixelFormatInvalid, 1, true, 0)
			if err != nil {
				objc.Send[struct{}](senc, e.sel.endEncoding)
				return err
			}
			for range sCount {
				instFlag, err := r.u8()
				if err != nil {
					objc.Send[struct{}](senc, e.sel.endEncoding)
					return err
				}
				uOff, uLen, err := r.blobRef()
				if err != nil {
					objc.Send[struct{}](senc, e.sel.endEncoding)
					return err
				}
				elemCount, err := r.u32()
				if err != nil {
					objc.Send[struct{}](senc, e.sel.endEncoding)
					return err
				}
				instCount, err := r.u32()
				if err != nil {
					objc.Send[struct{}](senc, e.sel.endEncoding)
					return err
				}
				posOff, posLen, err := r.blobRef()
				if err != nil {
					objc.Send[struct{}](senc, e.sel.endEncoding)
					return err
				}
				normOff, normLen, err := r.blobRef()
				if err != nil {
					objc.Send[struct{}](senc, e.sel.endEncoding)
					return err
				}
				uvOff, uvLen, err := r.blobRef()
				if err != nil {
					objc.Send[struct{}](senc, e.sel.endEncoding)
					return err
				}
				idxOff, idxLen, err := r.blobRef()
				if err != nil {
					objc.Send[struct{}](senc, e.sel.endEncoding)
					return err
				}
				trOff, trLen, err := r.blobRef()
				if err != nil {
					objc.Send[struct{}](senc, e.sel.endEncoding)
					return err
				}
				uRaw, err := st.s.stream.Blob(uOff, uLen)
				if err != nil {
					objc.Send[struct{}](senc, e.sel.endEncoding)
					return err
				}
				posB, posBO, _ := st.blobSlice(posOff, posLen)
				normB, normBO, _ := st.blobSlice(normOff, normLen)
				uvB, uvBO, _ := st.blobSlice(uvOff, uvLen)
				objc.Send[struct{}](senc, e.sel.setVertexBytesAtIndex, unsafe.Pointer(&uRaw[0]), uintptr(len(uRaw)), uintptr(1))
				objc.Send[struct{}](senc, e.sel.setVertexBufferAtIndex, posB, posBO, uintptr(10))
				objc.Send[struct{}](senc, e.sel.setVertexBufferAtIndex, normB, normBO, uintptr(11))
				objc.Send[struct{}](senc, e.sel.setVertexBufferAtIndex, uvB, uvBO, uintptr(12))
				if instFlag != 0 {
					trB, trBO, _ := st.blobSlice(trOff, trLen)
					objc.Send[struct{}](senc, e.sel.setRenderPipelineState, instPipe)
					objc.Send[struct{}](senc, e.sel.setVertexBufferAtIndex, trB, trBO, uintptr(13))
					if idxLen > 0 {
						idxB, idxBO, _ := st.blobSlice(idxOff, idxLen)
						objc.Send[struct{}](senc, e.sel.drawIndexedPrimitivesInstanced,
							mtlPrimitiveTypeTriangle, uintptr(elemCount), mtlIndexTypeUInt32, idxB, idxBO, uintptr(instCount))
					} else {
						objc.Send[struct{}](senc, e.sel.drawPrimitivesInstanced,
							mtlPrimitiveTypeTriangle, uintptr(0), uintptr(elemCount), uintptr(instCount))
					}
				} else {
					objc.Send[struct{}](senc, e.sel.setRenderPipelineState, regPipe)
					if idxLen > 0 {
						idxB, idxBO, _ := st.blobSlice(idxOff, idxLen)
						objc.Send[struct{}](senc, e.sel.drawIndexedPrimitives,
							mtlPrimitiveTypeTriangle, uintptr(elemCount), mtlIndexTypeUInt32, idxB, idxBO)
					} else {
						objc.Send[struct{}](senc, e.sel.drawPrimitives, mtlPrimitiveTypeTriangle, uintptr(0), uintptr(elemCount))
					}
				}
			}
			objc.Send[struct{}](senc, e.sel.endEncoding)
		}
	}

	// Main 4x MSAA scene pass resolving to `read` (rgba16Float).
	iw, ih := int(w), int(h)
	msaa := acquirePooled3D(mtlPixelFormatRGBA16Float, iw, ih, 4, mtlTextureUsageRenderTarget, mtlStorageModeMemoryless)
	depth := acquirePooled3D(mtlPixelFormatDepth32Float, iw, ih, 4, mtlTextureUsageRenderTarget, mtlStorageModeMemoryless)
	read := acquirePooled3D(mtlPixelFormatRGBA16Float, iw, ih, 1, mtlTextureUsageRenderTarget|mtlTextureUsageShaderRead, mtlStorageModePrivate)

	mpass := objc.Send[objc.ID](e.clsRenderPass, e.sel.renderPassDescriptor)
	matts := objc.Send[objc.ID](mpass, e.sel.colorAttachments)
	matt0 := objc.Send[objc.ID](matts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](matt0, e.sel.setTexture, msaa)
	objc.Send[struct{}](matt0, e.sel.setResolveTexture, read)
	objc.Send[struct{}](matt0, e.sel.setLoadAction, mtlLoadActionClear)
	clearA := 1.0
	if transparent {
		clearA = 0.0
	}
	objc.Send[struct{}](matt0, e.sel.setClearColor, mtlClearColor{0, 0, 0, clearA})
	objc.Send[struct{}](matt0, e.sel.setStoreAction, mtlStoreActionMultisampleResolve)
	mda := objc.Send[objc.ID](mpass, e.sel.depthAttachment)
	objc.Send[struct{}](mda, e.sel.setTexture, depth)
	objc.Send[struct{}](mda, e.sel.setLoadAction, mtlLoadActionClear)
	objc.Send[struct{}](mda, e.sel.setClearDepth, float64(1.0))
	objc.Send[struct{}](mda, e.sel.setStoreAction, mtlStoreActionDontCare)

	drawCount, err := r.u32()
	if err != nil {
		return err
	}
	frameURaw, err := st.s.stream.Blob(frameUOff, frameULen)
	if err != nil {
		return err
	}
	lightsRaw, err := st.s.stream.Blob(lightsOff, lightsLen)
	if err != nil {
		return err
	}

	if enc := objc.Send[objc.ID](st.cb, e.sel.renderCommandEncoder, mpass); enc != 0 {
		if len(frameURaw) > 0 {
			objc.Send[struct{}](enc, e.sel.setVertexBytesAtIndex, unsafe.Pointer(&frameURaw[0]), uintptr(len(frameURaw)), uintptr(1))
			objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&frameURaw[0]), uintptr(len(frameURaw)), uintptr(1))
		}
		if len(lightsRaw) > 0 {
			objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&lightsRaw[0]), uintptr(len(lightsRaw)), uintptr(4))
		}
		objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveTex(envID), uintptr(0))
		shBind := shadowTex
		if shBind == 0 {
			shBind = s3d.blankDepth
		}
		objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, shBind, uintptr(6))
		objc.Send[struct{}](enc, e.sel.setFragmentSamplerAtIndex, e.smpLinear, uintptr(0))
		objc.Send[struct{}](enc, e.sel.setFragmentSamplerAtIndex, s3d.trilinear, uintptr(1))
		objc.Send[struct{}](enc, e.sel.setFragmentSamplerAtIndex, s3d.shadowSampler, uintptr(2))

		var lastPipe, lastDepth objc.ID
		for range drawCount {
			drawKind, err := r.u8()
			if err != nil {
				objc.Send[struct{}](enc, e.sel.endEncoding)
				return err
			}
			prog, _ := r.u8()
			blend, _ := r.u8()
			dTest, _ := r.u8()
			dWrite, _ := r.u8()
			cull, _ := r.u8()
			front, _ := r.u8()
			prim, _ := r.u8()
			elemCount, _ := r.u32()
			instCount, _ := r.u32()
			drawUOff, drawULen, _ := r.blobRef()
			payOff, payLen, _ := r.blobRef()
			posOff, posLen, _ := r.blobRef()
			normOff, normLen, _ := r.blobRef()
			uvOff, uvLen, _ := r.blobRef()
			idxOff, idxLen, _ := r.blobRef()
			trOff, trLen, _ := r.blobRef()
			colOff, colLen, _ := r.blobRef()
			var mapID, normID, roughID, metalID, emisID uint32
			if drawKind != 2 && drawKind != 3 {
				mapID, _ = r.u32()
				normID, _ = r.u32()
				roughID, _ = r.u32()
				metalID, _ = r.u32()
				emisID, _ = r.u32()
			}

			pso, err := s3d.pipeline(e, prog, mtlPixelFormatRGBA16Float, 4, true, blend)
			if err != nil {
				objc.Send[struct{}](enc, e.sel.endEncoding)
				return err
			}
			if pso != lastPipe {
				objc.Send[struct{}](enc, e.sel.setRenderPipelineState, pso)
				lastPipe = pso
			}
			dsIdx := 0
			if dTest != 0 {
				dsIdx |= 1
			}
			if dWrite != 0 {
				dsIdx |= 2
			}
			dso := s3d.depthStates[dsIdx]
			if dso != lastDepth {
				objc.Send[struct{}](enc, e.sel.setDepthStencilState, dso)
				lastDepth = dso
			}
			cm := mtlCullModeBack
			if cull == 0 {
				cm = mtlCullModeNone
			}
			objc.Send[struct{}](enc, e.sel.setCullMode, cm)
			wf := mtlWindingCounterClockwise
			if front == 0 {
				wf = mtlWindingClockwise
			}
			objc.Send[struct{}](enc, e.sel.setFrontFacingWinding, wf)

			drawURaw, _ := st.s.stream.Blob(drawUOff, drawULen)
			if len(drawURaw) > 0 {
				objc.Send[struct{}](enc, e.sel.setVertexBytesAtIndex, unsafe.Pointer(&drawURaw[0]), uintptr(len(drawURaw)), uintptr(2))
				objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&drawURaw[0]), uintptr(len(drawURaw)), uintptr(2))
			}
			payRaw, _ := st.s.stream.Blob(payOff, payLen)
			switch drawKind {
			case 2: // sky
				if len(payRaw) > 0 {
					objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&payRaw[0]), uintptr(len(payRaw)), uintptr(3))
				}
			case 3: // dust
				if len(payRaw) > 0 {
					objc.Send[struct{}](enc, e.sel.setVertexBytesAtIndex, unsafe.Pointer(&payRaw[0]), uintptr(len(payRaw)), uintptr(3))
					objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&payRaw[0]), uintptr(len(payRaw)), uintptr(3))
				}
			default:
				if len(payRaw) > 0 {
					objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&payRaw[0]), uintptr(len(payRaw)), uintptr(3))
				}
				objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveTex(mapID), uintptr(1))
				objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveLinearTex(normID), uintptr(2))
				objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveLinearTex(roughID), uintptr(3))
				objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveLinearTex(metalID), uintptr(4))
				objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveTex(emisID), uintptr(5))
			}

			posB, posBO, _ := st.blobSlice(posOff, posLen)
			normB, normBO, _ := st.blobSlice(normOff, normLen)
			uvB, uvBO, _ := st.blobSlice(uvOff, uvLen)
			objc.Send[struct{}](enc, e.sel.setVertexBufferAtIndex, posB, posBO, uintptr(10))
			objc.Send[struct{}](enc, e.sel.setVertexBufferAtIndex, normB, normBO, uintptr(11))
			objc.Send[struct{}](enc, e.sel.setVertexBufferAtIndex, uvB, uvBO, uintptr(12))

			primType := mtlPrimitiveTypeTriangle
			if prim == 1 {
				primType = mtlPrimitiveTypePoint
			}
			if instCount > 0 && trLen > 0 {
				trB, trBO, _ := st.blobSlice(trOff, trLen)
				colB, colBO := trB, trBO
				if colLen > 0 {
					colB, colBO, _ = st.blobSlice(colOff, colLen)
				}
				objc.Send[struct{}](enc, e.sel.setVertexBufferAtIndex, trB, trBO, uintptr(13))
				objc.Send[struct{}](enc, e.sel.setVertexBufferAtIndex, colB, colBO, uintptr(14))
				if idxLen > 0 {
					idxB, idxBO, _ := st.blobSlice(idxOff, idxLen)
					objc.Send[struct{}](enc, e.sel.drawIndexedPrimitivesInstanced,
						primType, uintptr(elemCount), mtlIndexTypeUInt32, idxB, idxBO, uintptr(instCount))
				} else {
					objc.Send[struct{}](enc, e.sel.drawPrimitivesInstanced,
						primType, uintptr(0), uintptr(elemCount), uintptr(instCount))
				}
			} else if idxLen > 0 {
				idxB, idxBO, _ := st.blobSlice(idxOff, idxLen)
				objc.Send[struct{}](enc, e.sel.drawIndexedPrimitives,
					primType, uintptr(elemCount), mtlIndexTypeUInt32, idxB, idxBO)
			} else {
				objc.Send[struct{}](enc, e.sel.drawPrimitives, primType, uintptr(0), uintptr(elemCount))
			}
		}
		objc.Send[struct{}](enc, e.sel.endEncoding)
	}

	// Optional UnrealBloomPass.
	if bloomActive {
		bright := acquirePooled3D(mtlPixelFormatRGBA16Float, int(bloomMips[0].w), int(bloomMips[0].h), 1, mtlTextureUsageRenderTarget|mtlTextureUsageShaderRead, mtlStorageModePrivate)
		var hs, vs [5]objc.ID
		for i := range 5 {
			hs[i] = acquirePooled3D(mtlPixelFormatRGBA16Float, int(bloomMips[i].w), int(bloomMips[i].h), 1, mtlTextureUsageRenderTarget|mtlTextureUsageShaderRead, mtlStorageModePrivate)
			vs[i] = acquirePooled3D(mtlPixelFormatRGBA16Float, int(bloomMips[i].w), int(bloomMips[i].h), 1, mtlTextureUsageRenderTarget|mtlTextureUsageShaderRead, mtlStorageModePrivate)
		}
		hpBytes := unsafe.Slice((*byte)(unsafe.Pointer(&bloomHP[0])), 16)
		if err := st.s3dQuad(s3d, bright, mtlPixelFormatRGBA16Float, 11, []objc.ID{read}, 0, false, hpBytes); err != nil {
			return err
		}
		inp := bright
		for i := range 5 {
			hRaw, _ := st.s.stream.Blob(bloomMips[i].hOff, bloomMips[i].hLen)
			if err := st.s3dQuad(s3d, hs[i], mtlPixelFormatRGBA16Float, 12, []objc.ID{inp}, 0, false, hRaw); err != nil {
				return err
			}
			vRaw, _ := st.s.stream.Blob(bloomMips[i].vOff, bloomMips[i].vLen)
			if err := st.s3dQuad(s3d, vs[i], mtlPixelFormatRGBA16Float, 12, []objc.ID{hs[i]}, 0, false, vRaw); err != nil {
				return err
			}
			inp = vs[i]
		}
		compBytes := unsafe.Slice((*byte)(unsafe.Pointer(&bloomComp[0])), 16)
		if err := st.s3dQuad(s3d, hs[0], mtlPixelFormatRGBA16Float, 13, vs[:], 0, false, compBytes); err != nil {
			return err
		}
		if err := st.s3dQuad(s3d, read, mtlPixelFormatRGBA16Float, 14, []objc.ID{hs[0]}, 2, true, nil); err != nil {
			return err
		}
	}

	// Output + Grade pass into targetTex (rgba8Unorm BGRA-ordered).
	ogRaw, err := st.s.stream.Blob(ogOff, ogLen)
	if err != nil {
		return err
	}
	target := st.resolveTex(targetID)
	if !hasAberration {
		prog := uint8(19) // outputGrade
		if transparent {
			prog = 20 // outputGradeTransparent
		}
		return st.s3dQuad(s3d, target, mtlPixelFormatRGBA8Unorm, prog, []objc.ID{read}, 0, false, ogRaw)
	}
	inter := acquirePooled3D(mtlPixelFormatRGBA16Float, iw, ih, 1, mtlTextureUsageRenderTarget|mtlTextureUsageShaderRead, mtlStorageModePrivate)
	outProg := uint8(15) // output
	gradeProg := uint8(17) // grade
	if transparent {
		outProg = 16
		gradeProg = 18
	}
	if err := st.s3dQuad(s3d, inter, mtlPixelFormatRGBA16Float, outProg, []objc.ID{read}, 0, false, ogRaw[:16]); err != nil {
		return err
	}
	return st.s3dQuad(s3d, target, mtlPixelFormatRGBA8Unorm, gradeProg, []objc.ID{inter}, 0, false, ogRaw[16:80])
}
