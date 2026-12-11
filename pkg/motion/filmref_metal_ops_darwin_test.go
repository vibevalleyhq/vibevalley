//go:build darwin && !ios

package motion_test

import (
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

type mirReader struct {
	b   []byte
	pos int
}

func (r *mirReader) rem() int { return len(r.b) - r.pos }

func (r *mirReader) u8() (uint8, error) {
	if r.pos+1 > len(r.b) {
		return 0, fmt.Errorf("mir1 unexpected EOF reading u8")
	}
	v := r.b[r.pos]
	r.pos++
	return v, nil
}

func (r *mirReader) u16() (uint16, error) {
	if r.pos+2 > len(r.b) {
		return 0, fmt.Errorf("mir1 unexpected EOF reading u16")
	}
	v := binary.LittleEndian.Uint16(r.b[r.pos : r.pos+2])
	r.pos += 2
	return v, nil
}

func (r *mirReader) u32() (uint32, error) {
	if r.pos+4 > len(r.b) {
		return 0, fmt.Errorf("mir1 unexpected EOF reading u32")
	}
	v := binary.LittleEndian.Uint32(r.b[r.pos : r.pos+4])
	r.pos += 4
	return v, nil
}

func (r *mirReader) i32() (int32, error) {
	v, err := r.u32()
	return int32(v), err
}

func (r *mirReader) u64() (uint64, error) {
	if r.pos+8 > len(r.b) {
		return 0, fmt.Errorf("mir1 unexpected EOF reading u64")
	}
	v := binary.LittleEndian.Uint64(r.b[r.pos : r.pos+8])
	r.pos += 8
	return v, nil
}

func (r *mirReader) f32() (float32, error) {
	v, err := r.u32()
	return math.Float32frombits(v), err
}

func (r *mirReader) f64() (float64, error) {
	v, err := r.u64()
	return math.Float64frombits(v), err
}

func (r *mirReader) blobRef() (uint64, uint32, error) {
	off, err := r.u64()
	if err != nil {
		return 0, 0, err
	}
	ln, err := r.u32()
	return off, ln, err
}

type fineInfoStruct struct {
	Width  uint32
	Height uint32
	Flags  uint32
	Pad    uint32
	ClearR float32
	ClearG float32
	ClearB float32
	ClearA float32
}

type discParamsStruct struct {
	InvAX     float32
	InvAY     float32
	InvCX     float32
	InvCY     float32
	Scale     float32
	Width     uint32
	Height    uint32
	Op        int32
	Clipped   uint32
	Conformal uint32
	Pad0      uint32
	Pad1      uint32
}

type warpParamsStruct struct {
	// simd_float3x3 has 3 columns of float3 (each 16-byte aligned = 48 bytes total), then float2 srcSize (8 bytes).
	C0X, C0Y, C0Z, Pad0 float32
	C1X, C1Y, C1Z, Pad1 float32
	C2X, C2Y, C2Z, Pad2 float32
	SrcW, SrcH          float32
	Pad3, Pad4          float32
}

type applyMaskParamsStruct struct {
	InvAX, InvAY   float32
	InvCX, InvCY   float32
	InvTX, InvTY   float32
	MaskW, MaskH   float32
	Mode           uint32
	Pad0           uint32
}

type frameExecState struct {
	s           *MetalSession
	e           *metalEngine
	cb          objc.ID
	cenc        objc.ID
	textures    map[uint32]objc.ID
	texDims     map[uint32]texDim
	depths      map[uint32]objc.ID
	depthKeys   map[uint32]texPoolKey
	linearViews map[uint32]objc.ID
	pooled      []pooledTexRef
	ownedViews  []objc.ID
	mainTexID   uint32
}

func (st *frameExecState) endCompute() {
	if st.cenc != 0 {
		objc.Send[struct{}](st.cenc, st.e.sel.endEncoding)
		st.cenc = 0
	}
}

func (st *frameExecState) compute() objc.ID {
	if st.cenc != 0 {
		return st.cenc
	}
	st.cenc = objc.Send[objc.ID](st.cb, st.e.sel.computeCommandEncoder)
	return st.cenc
}

func (st *frameExecState) resolveTex(id uint32) objc.ID {
	if id == 0 {
		return st.e.blankTex
	}
	if t, ok := st.textures[id]; ok && t != 0 {
		return t
	}
	if t, ok := st.s.staticImages[id]; ok && t != 0 {
		return t
	}
	if id < 0x8000_0000 {
		if t := st.s.ensureStaticImageLocked(id); t != 0 {
			return t
		}
	}
	return st.e.blankTex
}

func (st *frameExecState) recycle() {
	rel := st.e.sel.release
	for _, v := range st.ownedViews {
		objc.Send[struct{}](v, rel)
	}
	st.ownedViews = st.ownedViews[:0]
	for _, ref := range st.pooled {
		st.s.releaseTex(ref.key, ref.id)
	}
	st.pooled = st.pooled[:0]
	for id, t := range st.textures {
		if d, ok := st.texDims[id]; ok {
			st.s.releaseTex(d.key, t)
		}
	}
	for id, dt := range st.depths {
		if k, ok := st.depthKeys[id]; ok {
			st.s.releaseTex(k, dt)
		}
	}
	clear(st.textures)
	clear(st.texDims)
	clear(st.depths)
	clear(st.depthKeys)
	clear(st.linearViews)
	st.cb = 0
	st.cenc = 0
	st.mainTexID = 0
}

func (s *MetalSession) blurKernel(sigma float32) objc.ID {
	if k, ok := s.blurKernels[sigma]; ok && k != 0 {
		return k
	}
	cls := objc.GetClass("MPSImageGaussianBlur")
	k := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), s.eng.sel.alloc), s.eng.sel.mpsBlurInit, s.eng.device, sigma)
	objc.Send[struct{}](k, s.eng.sel.mpsSetEdgeMode, mpsImageEdgeModeZero)
	s.blurKernels[sigma] = k
	return k
}

// encodeFrameLocked encodes frameIdx onto a fresh Metal command buffer and returns (cb, outTex, w, h).
// Caller must hold s.mu and an active autorelease pool on a locked OS thread.
func (s *MetalSession) encodeFrameLocked(frameIdx int) (objc.ID, objc.ID, int, int, error) {
	cmds, _, err := s.stream.FrameCommands(frameIdx)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	e := s.eng
	cb := objc.Send[objc.ID](e.queue, e.sel.commandBuffer)
	if cb == 0 {
		return 0, 0, 0, 0, fmt.Errorf("Metal commandBuffer returned nil")
	}

	st := s.scratch
	s.frameEpoch++
	st.cb = cb
	st.cenc = 0
	st.mainTexID = 0
	defer st.recycle()

	r := mirReader{b: cmds}
	for r.rem() > 0 {
		op, err := r.u8()
		if err != nil {
			st.endCompute()
			return 0, 0, 0, 0, err
		}
		if err := st.execOp(op, &r); err != nil {
			st.endCompute()
			return 0, 0, 0, 0, err
		}
	}
	st.endCompute()

	outTex := st.resolveTex(st.mainTexID)
	w, h, _ := st.texSize(st.mainTexID)
	if w <= 0 || h <= 0 {
		w, h = s.stream.Width, s.stream.Height
	}
	return cb, outTex, w, h, nil
}

// RenderFrameBGRA executes frameIdx's Motion IR GPU command stream on Apple Metal
// and returns tightly packed premultiplied BGRA8 bytes (width * height * 4).
func (s *MetalSession) RenderFrameBGRA(frameIdx int) ([]byte, int, int, error) {
	if s == nil || s.stream == nil || s.eng == nil {
		return nil, 0, 0, &DollyError{Kind: "ir_gpu", Message: "metal session not initialized"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pool := objcAutoreleasePoolPush()
	defer objcAutoreleasePoolPop(pool)

	cb, outTex, w, h, err := s.encodeFrameLocked(frameIdx)
	if err != nil {
		return nil, 0, 0, err
	}
	cbEpoch := s.frameEpoch
	e := s.eng
	totalBytes := w * h * 4
	if s.readBuf == 0 || s.readBufLen < totalBytes {
		if s.readBuf != 0 {
			objc.Send[struct{}](s.readBuf, e.sel.release)
		}
		allocSize := max(totalBytes, 1<<20)
		s.readBuf = objc.Send[objc.ID](e.device, e.sel.newBufferWithLength, uintptr(allocSize), mtlResourceStorageModeShared)
		s.readBufLen = allocSize
	}

	be := objc.Send[objc.ID](cb, e.sel.blitCommandEncoder)
	objc.Send[struct{}](be, e.sel.copyFromTexToBuf,
		outTex, uintptr(0), uintptr(0),
		mtlOrigin{0, 0, 0}, mtlSize{uintptr(w), uintptr(h), 1},
		s.readBuf, uintptr(0), uintptr(w*4), uintptr(totalBytes))
	objc.Send[struct{}](be, e.sel.endEncoding)

	objc.Send[struct{}](cb, e.sel.commit)
	objc.Send[struct{}](cb, e.sel.waitUntilCompleted)
	s.publishCompletedEpoch(cbEpoch)

	if status := objc.Send[uintptr](cb, e.sel.status); status == 5 { // MTLCommandBufferStatusError
		cbErr := objc.Send[objc.ID](cb, e.sel.error)
		return nil, 0, 0, fmt.Errorf("Metal command buffer error: %s", e.nsErrorString(cbErr))
	}

	ptr := objc.Send[unsafe.Pointer](s.readBuf, e.sel.contents)
	if ptr == nil {
		return nil, 0, 0, fmt.Errorf("Metal readback buffer contents is nil")
	}
	out := make([]byte, totalBytes)
	copy(out, unsafe.Slice((*byte)(ptr), totalBytes))
	return out, w, h, nil
}

func (st *frameExecState) execOp(op uint8, r *mirReader) error {
	e := st.e
	switch op {
	case IRGPUOpEnsureTexture:
		texID, err := r.u32()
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
		pfCode, err := r.u8()
		if err != nil {
			return err
		}
		mipFlag, err := r.u8()
		if err != nil {
			return err
		}
		if _, exists := st.textures[texID]; exists {
			return nil
		}
		pf := mtlPixelFormatRGBA8Unorm
		usage := mtlTextureUsageShaderRead | mtlTextureUsageShaderWrite | mtlTextureUsageRenderTarget
		switch pfCode {
		case IRGPUPixelRGBA16Float:
			pf = mtlPixelFormatRGBA16Float
		case IRGPUPixelRGBA32Float:
			pf = mtlPixelFormatRGBA32Float
		case IRGPUPixelRGBA8UnormSRGB:
			pf = mtlPixelFormatRGBA8UnormSRGB
			usage = mtlTextureUsageShaderRead | mtlTextureUsageRenderTarget | mtlTextureUsagePixelFormatView
		}
		k := texPoolKey{w: w, h: h, pf: pf, mip: mipFlag&1 != 0, samples: 1, usage: usage, storage: mtlStorageModePrivate}
		tex, reused := st.s.acquireTex(k)
		st.textures[texID] = tex
		st.texDims[texID] = texDim{w: int(w), h: int(h), mips: k.mip && (w > 1 || h > 1), key: k}
		if reused && tex != 0 && (usage&mtlTextureUsageShaderWrite) != 0 {
			// Zero-clear recycled pooled dynamic textures at first acquisition in the frame so prior-frame
			// pixels never bleed outside dirty 16x16 tiles or sub-region blur rects.
			enc := st.compute()
			objc.Send[struct{}](enc, e.sel.setComputePipelineState, e.clearPipe)
			objc.Send[struct{}](enc, e.sel.setTextureAtIndex, tex, uintptr(0))
			objc.Send[struct{}](enc, e.sel.dispatchThreadgroups,
				mtlSize{uintptr((int(w) + 15) / 16), uintptr((int(h) + 15) / 16), 1},
				mtlSize{16, 16, 1})
		}
		if mipFlag&2 != 0 {
			dk := texPoolKey{w: w, h: h, pf: mtlPixelFormatDepth32Float, mip: false, samples: 1, usage: mtlTextureUsageRenderTarget, storage: mtlStorageModePrivate}
			dt, _ := st.s.acquireTex(dk)
			st.depths[texID] = dt
			st.depthKeys[texID] = dk
		}
		return nil

	case IRGPUOpReleaseTexture:
		texID, err := r.u32()
		if err != nil {
			return err
		}
		if t, ok := st.textures[texID]; ok {
			if d, ok := st.texDims[texID]; ok {
				st.s.releaseTex(d.key, t)
			}
			delete(st.textures, texID)
			delete(st.texDims, texID)
		}
		if dt, ok := st.depths[texID]; ok {
			if dk, ok := st.depthKeys[texID]; ok {
				st.s.releaseTex(dk, dt)
			}
			delete(st.depths, texID)
			delete(st.depthKeys, texID)
		}
		return nil

	case IRGPUOpClearTex:
		texID, err := r.u32()
		if err != nil {
			return err
		}
		tex := st.resolveTex(texID)
		w, h, _ := st.texSize(texID)
		enc := st.compute()
		objc.Send[struct{}](enc, e.sel.setComputePipelineState, e.clearPipe)
		objc.Send[struct{}](enc, e.sel.setTextureAtIndex, tex, uintptr(0))
		objc.Send[struct{}](enc, e.sel.dispatchThreadgroups,
			mtlSize{uintptr((w + 15) / 16), uintptr((h + 15) / 16), 1},
			mtlSize{16, 16, 1})
		return nil

	case IRGPUOpFillTex:
		texID, err := r.u32()
		if err != nil {
			return err
		}
		var col [4]float32
		for i := range 4 {
			if col[i], err = r.f32(); err != nil {
				return err
			}
		}
		tex := st.resolveTex(texID)
		w := int(objc.Send[uintptr](tex, e.sel.width))
		h := int(objc.Send[uintptr](tex, e.sel.height))
		enc := st.compute()
		objc.Send[struct{}](enc, e.sel.setComputePipelineState, e.fillTexPipe)
		objc.Send[struct{}](enc, e.sel.setTextureAtIndex, tex, uintptr(0))
		objc.Send[struct{}](enc, e.sel.setBytesLengthAtIndex, unsafe.Pointer(&col[0]), uintptr(16), uintptr(0))
		objc.Send[struct{}](enc, e.sel.dispatchThreadgroups,
			mtlSize{uintptr((w + 15) / 16), uintptr((h + 15) / 16), 1},
			mtlSize{16, 16, 1})
		return nil

	case IRGPUOpEncodeMasks:
		return st.execEncodeMasks(r)

	case IRGPUOpDispatchFine:
		return st.execDispatchFine(r)

	case IRGPUOpDrawDiscs:
		return st.execDrawDiscs(r)

	case IRGPUOpMPSBlur:
		return st.execMPSBlur(r)

	case IRGPUOpWarp:
		return st.execWarp(r)

	case IRGPUOpColorFilter:
		return st.execColorFilter(r)

	case IRGPUOpApplyMask:
		return st.execApplyMask(r)

	case IRGPUOpBlitCopy:
		srcID, err := r.u32()
		if err != nil {
			return err
		}
		dstID, err := r.u32()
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
		st.endCompute()
		be := objc.Send[objc.ID](st.cb, e.sel.blitCommandEncoder)
		objc.Send[struct{}](be, e.sel.copyFromTexToTex,
			st.resolveTex(srcID), uintptr(0), uintptr(0), mtlOrigin{0, 0, 0}, mtlSize{uintptr(w), uintptr(h), 1},
			st.resolveTex(dstID), uintptr(0), uintptr(0), mtlOrigin{0, 0, 0})
		objc.Send[struct{}](be, e.sel.endEncoding)
		return nil

	case IRGPUOpGenerateMips:
		texID, err := r.u32()
		if err != nil {
			return err
		}
		tex := st.resolveTex(texID)
		if objc.Send[uintptr](tex, e.sel.mipmapLevelCount) > 1 {
			st.endCompute()
			be := objc.Send[objc.ID](st.cb, e.sel.blitCommandEncoder)
			objc.Send[struct{}](be, e.sel.generateMipmapsForTexture, tex)
			objc.Send[struct{}](be, e.sel.endEncoding)
		}
		return nil

	case IRGPUOpRenderPass:
		return st.execRenderPass(r)

	case IRGPUOpSetMainOutput:
		texID, err := r.u32()
		if err != nil {
			return err
		}
		st.mainTexID = texID
		return nil

	case IRGPUOpClearDepth:
		return st.execClearDepth(r)

	case IRGPUOpRenderPassMRT:
		return st.execRenderPassMRT(r)

	case IRGPUOpDrawMesh:
		return st.execDrawMesh(r)

	case IRGPUOpDrawLines:
		return st.execDrawLines(r)

	case IRGPUOpAdaptiveAccum:
		return st.execAdaptiveAccum(r)

	case IRGPUOpScene3D:
		return st.execScene3D(r)

	case IRGPUOpCanvasToTexture3D:
		return st.execCanvasToTexture3D(r)

	case IRGPUOpVideoYCbCr:
		return st.execVideoYCbCr(r)

	default:
		return fmt.Errorf("unknown MIR1 opcode %d", op)
	}
}

func (st *frameExecState) execEncodeMasks(r *mirReader) error {
	e := st.e
	atlasW, err := r.u16()
	if err != nil {
		return err
	}
	atlasH, err := r.u16()
	if err != nil {
		return err
	}
	_, err = r.u8() // growCopy flag
	if err != nil {
		return err
	}
	cmdsOff, cmdsLen, err := r.blobRef()
	if err != nil {
		return err
	}
	piecesOff, piecesLen, err := r.blobRef()
	if err != nil {
		return err
	}
	crossOff, crossLen, err := r.blobRef()
	if err != nil {
		return err
	}
	drawsOff, drawsLen, err := r.blobRef()
	if err != nil {
		return err
	}
	jobsOff, jobsLen, err := r.blobRef()
	if err != nil {
		return err
	}
	numStarts, err := r.u16()
	if err != nil {
		return err
	}
	starts := make([]uint32, numStarts)
	for i := range starts {
		if starts[i], err = r.u32(); err != nil {
			return err
		}
	}

	if st.s.clipAtlas == 0 || int(atlasH) > st.s.clipAtlasH {
		newTex := e.makeTexture(int(atlasW), int(atlasH), mtlPixelFormatR8Unorm, false,
			mtlTextureUsageShaderRead|mtlTextureUsageShaderWrite, mtlStorageModePrivate)
		if st.s.clipAtlas != 0 {
			st.endCompute()
			be := objc.Send[objc.ID](st.cb, e.sel.blitCommandEncoder)
			objc.Send[struct{}](be, e.sel.copyFromTexToTex,
				st.s.clipAtlas, uintptr(0), uintptr(0), mtlOrigin{0, 0, 0}, mtlSize{uintptr(atlasW), uintptr(st.s.clipAtlasH), 1},
				newTex, uintptr(0), uintptr(0), mtlOrigin{0, 0, 0})
			objc.Send[struct{}](be, e.sel.endEncoding)
			objc.Send[struct{}](st.s.clipAtlas, e.sel.release)
		}
		st.s.clipAtlas = newTex
		st.s.clipAtlasH = int(atlasH)
	}

	sb, sbOff, err := st.blobSlice(cmdsOff, cmdsLen)
	if err != nil {
		return err
	}
	pb, pbOff, err := st.blobSlice(piecesOff, piecesLen)
	if err != nil {
		return err
	}
	xb, xbOff, err := st.blobSlice(crossOff, crossLen)
	if err != nil {
		return err
	}
	db, dbOff, err := st.blobSlice(drawsOff, drawsLen)
	if err != nil {
		return err
	}
	jb, jbOff, err := st.blobSlice(jobsOff, jobsLen)
	if err != nil {
		return err
	}

	enc := st.compute()
	objc.Send[struct{}](enc, e.sel.setComputePipelineState, e.maskPipe)
	objc.Send[struct{}](enc, e.sel.setTextureAtIndex, st.s.clipAtlas, uintptr(0))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, sb, sbOff, uintptr(1))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, pb, pbOff, uintptr(2))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, xb, xbOff, uintptr(3))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, db, dbOff, uintptr(4))
	for g := 0; g+1 < len(starts); g++ {
		if starts[g+1] <= starts[g] {
			continue
		}
		n := starts[g+1] - starts[g]
		objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, jb, jbOff+uintptr(starts[g])*32, uintptr(0))
		objc.Send[struct{}](enc, e.sel.dispatchThreadgroups, mtlSize{uintptr(n), 1, 1}, mtlSize{16, 16, 1})
	}
	return nil
}

func (st *frameExecState) execDispatchFine(r *mirReader) error {
	e := st.e
	texID, err := r.u32()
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
	features, err := r.u8()
	if err != nil {
		return err
	}
	flags, err := r.u8()
	if err != nil {
		return err
	}
	var clearCol [4]float32
	for i := range 4 {
		if clearCol[i], err = r.f32(); err != nil {
			return err
		}
	}
	used, err := r.u32()
	if err != nil {
		return err
	}
	var imgIDs [16]uint32
	for i := range 16 {
		if imgIDs[i], err = r.u32(); err != nil {
			return err
		}
	}
	tilesOff, tilesLen, err := r.blobRef()
	if err != nil {
		return err
	}
	cmdsOff, cmdsLen, err := r.blobRef()
	if err != nil {
		return err
	}
	piecesOff, piecesLen, err := r.blobRef()
	if err != nil {
		return err
	}
	crossOff, crossLen, err := r.blobRef()
	if err != nil {
		return err
	}
	drawsOff, drawsLen, err := r.blobRef()
	if err != nil {
		return err
	}
	rampsOff, rampsLen, err := r.blobRef()
	if err != nil {
		return err
	}

	pipe, err := e.finePipeline(int(features))
	if err != nil {
		return err
	}
	tb, tbOff, err := st.blobSlice(tilesOff, tilesLen)
	if err != nil {
		return err
	}
	sb, sbOff, err := st.blobSlice(cmdsOff, cmdsLen)
	if err != nil {
		return err
	}
	pb, pbOff, err := st.blobSlice(piecesOff, piecesLen)
	if err != nil {
		return err
	}
	xb, xbOff, err := st.blobSlice(crossOff, crossLen)
	if err != nil {
		return err
	}
	db, dbOff, err := st.blobSlice(drawsOff, drawsLen)
	if err != nil {
		return err
	}
	rb, rbOff, err := st.blobSlice(rampsOff, rampsLen)
	if err != nil {
		return err
	}

	enc := st.compute()
	objc.Send[struct{}](enc, e.sel.setComputePipelineState, pipe)
	objc.Send[struct{}](enc, e.sel.setTextureAtIndex, st.resolveTex(texID), uintptr(0))
	for i := range 16 {
		objc.Send[struct{}](enc, e.sel.setTextureAtIndex, st.resolveTex(imgIDs[i]), uintptr(2+i))
	}
	atlas := st.s.clipAtlas
	if atlas == 0 {
		atlas = e.blankMask
	}
	objc.Send[struct{}](enc, e.sel.setTextureAtIndex, atlas, uintptr(18))
	objc.Send[struct{}](enc, e.sel.setSamplerStateAtIndex, e.smpLinear, uintptr(0))
	objc.Send[struct{}](enc, e.sel.setSamplerStateAtIndex, e.smpNearest, uintptr(1))
	objc.Send[struct{}](enc, e.sel.setSamplerStateAtIndex, e.smpMip, uintptr(2))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, tb, tbOff, uintptr(0))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, sb, sbOff, uintptr(1))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, pb, pbOff, uintptr(2))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, xb, xbOff, uintptr(3))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, db, dbOff, uintptr(4))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, rb, rbOff, uintptr(5))
	info := fineInfoStruct{
		Width: uint32(w), Height: uint32(h), Flags: uint32(flags),
		ClearR: clearCol[0], ClearG: clearCol[1], ClearB: clearCol[2], ClearA: clearCol[3],
	}
	objc.Send[struct{}](enc, e.sel.setBytesLengthAtIndex, unsafe.Pointer(&info), unsafe.Sizeof(info), uintptr(6))
	objc.Send[struct{}](enc, e.sel.dispatchThreadgroups, mtlSize{uintptr(used), 1, 1}, mtlSize{16, 16, 1})
	return nil
}
