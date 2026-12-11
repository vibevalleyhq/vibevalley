//go:build darwin && !ios

package motion_test

import (
	"fmt"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

func (st *frameExecState) execDrawDiscs(r *mirReader) error {
	e := st.e
	texID, err := r.u32()
	if err != nil {
		return err
	}
	var p discParamsStruct
	if p.InvAX, err = r.f32(); err != nil {
		return err
	}
	if p.InvAY, err = r.f32(); err != nil {
		return err
	}
	if p.InvCX, err = r.f32(); err != nil {
		return err
	}
	if p.InvCY, err = r.f32(); err != nil {
		return err
	}
	if p.Scale, err = r.f32(); err != nil {
		return err
	}
	if p.Width, err = r.u32(); err != nil {
		return err
	}
	if p.Height, err = r.u32(); err != nil {
		return err
	}
	if p.Op, err = r.i32(); err != nil {
		return err
	}
	if p.Clipped, err = r.u32(); err != nil {
		return err
	}
	if p.Conformal, err = r.u32(); err != nil {
		return err
	}
	used, err := r.u32()
	if err != nil {
		return err
	}
	tOff, tLen, err := r.blobRef()
	if err != nil {
		return err
	}
	mOff, mLen, err := r.blobRef()
	if err != nil {
		return err
	}
	iOff, iLen, err := r.blobRef()
	if err != nil {
		return err
	}
	dOff, dLen, err := r.blobRef()
	if err != nil {
		return err
	}
	tb, tbOff, err := st.blobSlice(tOff, tLen)
	if err != nil {
		return err
	}
	mb, mbOff, err := st.blobSlice(mOff, mLen)
	if err != nil {
		return err
	}
	ib, ibOff, err := st.blobSlice(iOff, iLen)
	if err != nil {
		return err
	}
	db, dbOff, err := st.blobSlice(dOff, dLen)
	if err != nil {
		return err
	}
	atlas := st.s.clipAtlas
	if atlas == 0 {
		atlas = e.blankMask
	}
	enc := st.compute()
	objc.Send[struct{}](enc, e.sel.setComputePipelineState, e.drawDiscsP)
	objc.Send[struct{}](enc, e.sel.setTextureAtIndex, st.resolveTex(texID), uintptr(0))
	objc.Send[struct{}](enc, e.sel.setTextureAtIndex, atlas, uintptr(1))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, tb, tbOff, uintptr(0))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, mb, mbOff, uintptr(1))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, ib, ibOff, uintptr(2))
	objc.Send[struct{}](enc, e.sel.setBufferOffsetAtIndex, db, dbOff, uintptr(3))
	objc.Send[struct{}](enc, e.sel.setBytesLengthAtIndex, unsafe.Pointer(&p), unsafe.Sizeof(p), uintptr(4))
	objc.Send[struct{}](enc, e.sel.dispatchThreadgroups, mtlSize{uintptr(used), 1, 1}, mtlSize{16, 16, 1})
	return nil
}

func (st *frameExecState) execMPSBlur(r *mirReader) error {
	e := st.e
	srcID, err := r.u32()
	if err != nil {
		return err
	}
	dstID, err := r.u32()
	if err != nil {
		return err
	}
	sigma, err := r.f32()
	if err != nil {
		return err
	}
	hasReg, err := r.u8()
	if err != nil {
		return err
	}
	rx, err := r.i32()
	if err != nil {
		return err
	}
	ry, err := r.i32()
	if err != nil {
		return err
	}
	rw, err := r.i32()
	if err != nil {
		return err
	}
	rh, err := r.i32()
	if err != nil {
		return err
	}
	dstTex := st.resolveTex(dstID)
	if hasReg != 0 && dstTex != 0 {
		// MPSImageGaussianBlur with clipRect only writes inside [rx..rx+rw, ry..ry+rh];
		// clear dstTex first so ping-pong blur targets never bleed stale pixels outside clipRect.
		dw, dh, _ := st.texSize(dstID)
		if dw > 0 && dh > 0 {
			enc := st.compute()
			objc.Send[struct{}](enc, e.sel.setComputePipelineState, e.clearPipe)
			objc.Send[struct{}](enc, e.sel.setTextureAtIndex, dstTex, uintptr(0))
			objc.Send[struct{}](enc, e.sel.dispatchThreadgroups,
				mtlSize{uintptr((dw + 15) / 16), uintptr((dh + 15) / 16), 1},
				mtlSize{16, 16, 1})
		}
	}
	st.endCompute()
	k := st.s.blurKernel(sigma)
	if hasReg != 0 {
		objc.Send[struct{}](k, e.sel.mpsSetClipRect, mtlRegion{
			Origin: mtlOrigin{uintptr(rx), uintptr(ry), 0},
			Size:   mtlSize{uintptr(rw), uintptr(rh), 1},
		})
		objc.Send[struct{}](k, e.sel.mpsSetOffset, mpsOffset{X: int64(rx), Y: int64(ry), Z: 0})
	} else {
		maxU := ^uintptr(0)
		objc.Send[struct{}](k, e.sel.mpsSetClipRect, mtlRegion{
			Origin: mtlOrigin{0, 0, 0},
			Size:   mtlSize{maxU, maxU, maxU},
		})
		objc.Send[struct{}](k, e.sel.mpsSetOffset, mpsOffset{0, 0, 0})
	}
	objc.Send[struct{}](k, e.sel.mpsEncodeToCmdBuf, st.cb, st.resolveTex(srcID), dstTex)
	return nil
}

func (st *frameExecState) execWarp(r *mirReader) error {
	e := st.e
	dstID, err := r.u32()
	if err != nil {
		return err
	}
	srcID, err := r.u32()
	if err != nil {
		return err
	}
	var m [9]float32
	for i := range 9 {
		if m[i], err = r.f32(); err != nil {
			return err
		}
	}
	srcW, err := r.f32()
	if err != nil {
		return err
	}
	srcH, err := r.f32()
	if err != nil {
		return err
	}
	p := warpParamsStruct{
		C0X: m[0], C0Y: m[3], C0Z: m[6],
		C1X: m[1], C1Y: m[4], C1Z: m[7],
		C2X: m[2], C2Y: m[5], C2Z: m[8],
		SrcW: srcW, SrcH: srcH,
	}
	dst := st.resolveTex(dstID)
	w, h, _ := st.texSize(dstID)
	enc := st.compute()
	objc.Send[struct{}](enc, e.sel.setComputePipelineState, e.warpPipe)
	objc.Send[struct{}](enc, e.sel.setTextureAtIndex, dst, uintptr(0))
	objc.Send[struct{}](enc, e.sel.setTextureAtIndex, st.resolveTex(srcID), uintptr(1))
	objc.Send[struct{}](enc, e.sel.setSamplerStateAtIndex, e.smpLinZero, uintptr(0))
	objc.Send[struct{}](enc, e.sel.setBytesLengthAtIndex, unsafe.Pointer(&p), uintptr(64), uintptr(0))
	objc.Send[struct{}](enc, e.sel.dispatchThreadgroups,
		mtlSize{uintptr((w + 15) / 16), uintptr((h + 15) / 16), 1},
		mtlSize{16, 16, 1})
	return nil
}

func (st *frameExecState) execColorFilter(r *mirReader) error {
	e := st.e
	texID, err := r.u32()
	if err != nil {
		return err
	}
	off, ln, err := r.blobRef()
	if err != nil {
		return err
	}
	raw, err := st.s.stream.Blob(off, ln)
	if err != nil {
		return err
	}
	count := uint32(len(raw) / 80)
	if count == 0 {
		return nil
	}
	tex := st.resolveTex(texID)
	w, h, _ := st.texSize(texID)
	enc := st.compute()
	objc.Send[struct{}](enc, e.sel.setComputePipelineState, e.colorPipe)
	objc.Send[struct{}](enc, e.sel.setTextureAtIndex, tex, uintptr(0))
	objc.Send[struct{}](enc, e.sel.setBytesLengthAtIndex, unsafe.Pointer(&raw[0]), uintptr(len(raw)), uintptr(0))
	objc.Send[struct{}](enc, e.sel.setBytesLengthAtIndex, unsafe.Pointer(&count), uintptr(4), uintptr(1))
	objc.Send[struct{}](enc, e.sel.dispatchThreadgroups,
		mtlSize{uintptr((w + 15) / 16), uintptr((h + 15) / 16), 1},
		mtlSize{16, 16, 1})
	return nil
}

func (st *frameExecState) execApplyMask(r *mirReader) error {
	e := st.e
	dstID, err := r.u32()
	if err != nil {
		return err
	}
	maskID, err := r.u32()
	if err != nil {
		return err
	}
	var p applyMaskParamsStruct
	if p.InvAX, err = r.f32(); err != nil {
		return err
	}
	if p.InvAY, err = r.f32(); err != nil {
		return err
	}
	if p.InvCX, err = r.f32(); err != nil {
		return err
	}
	if p.InvCY, err = r.f32(); err != nil {
		return err
	}
	if p.InvTX, err = r.f32(); err != nil {
		return err
	}
	if p.InvTY, err = r.f32(); err != nil {
		return err
	}
	if p.MaskW, err = r.f32(); err != nil {
		return err
	}
	if p.MaskH, err = r.f32(); err != nil {
		return err
	}
	if p.Mode, err = r.u32(); err != nil {
		return err
	}
	dst := st.resolveTex(dstID)
	w, h, _ := st.texSize(dstID)
	enc := st.compute()
	objc.Send[struct{}](enc, e.sel.setComputePipelineState, e.applyMaskP)
	objc.Send[struct{}](enc, e.sel.setTextureAtIndex, dst, uintptr(0))
	objc.Send[struct{}](enc, e.sel.setTextureAtIndex, st.resolveTex(maskID), uintptr(1))
	objc.Send[struct{}](enc, e.sel.setSamplerStateAtIndex, e.smpLinear, uintptr(0))
	objc.Send[struct{}](enc, e.sel.setBytesLengthAtIndex, unsafe.Pointer(&p), unsafe.Sizeof(p), uintptr(0))
	objc.Send[struct{}](enc, e.sel.dispatchThreadgroups,
		mtlSize{uintptr((w + 15) / 16), uintptr((h + 15) / 16), 1},
		mtlSize{16, 16, 1})
	return nil
}

func (st *frameExecState) execRenderPass(r *mirReader) error {
	e := st.e
	shaderID, err := r.u32()
	if err != nil {
		return err
	}
	targetID, err := r.u32()
	if err != nil {
		return err
	}
	loadAction, err := r.u8()
	if err != nil {
		return err
	}
	var clr [4]float64
	for i := range 4 {
		if clr[i], err = r.f64(); err != nil {
			return err
		}
	}
	sizeW, err := r.f32()
	if err != nil {
		return err
	}
	sizeH, err := r.f32()
	if err != nil {
		return err
	}
	samplerFlags, err := r.u8()
	if err != nil {
		return err
	}
	uOff, uLen, err := r.blobRef()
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
	var storageBufs [8]slabSlice
	var numBufs uint8
	if samplerFlags&0x80 != 0 {
		if numBufs, err = r.u8(); err != nil {
			return err
		}
		for i := range int(numBufs) {
			bOff, bLen, err := r.blobRef()
			if err != nil {
				return err
			}
			buf, bo, err := st.blobSlice(bOff, bLen)
			if err != nil {
				return err
			}
			if i < len(storageBufs) {
				storageBufs[i] = slabSlice{buf: buf, off: bo}
			}
		}
	}

	st.endCompute()
	target := st.resolveTex(targetID)
	rp := objc.Send[objc.ID](e.clsRenderPass, e.sel.renderPassDescriptor)
	atts := objc.Send[objc.ID](rp, e.sel.colorAttachments)
	att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](att0, e.sel.setTexture, target)
	objc.Send[struct{}](att0, e.sel.setStoreAction, mtlStoreActionStore)
	switch loadAction {
	case 0:
		objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionDontCare)
	case 2:
		objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionClear)
		objc.Send[struct{}](att0, e.sel.setClearColor, mtlClearColor{clr[0], clr[1], clr[2], clr[3]})
	default:
		objc.Send[struct{}](att0, e.sel.setLoadAction, mtlLoadActionLoad)
	}

	enc := objc.Send[objc.ID](st.cb, e.sel.renderCommandEncoder, rp)
	if enc == 0 {
		return fmt.Errorf("Metal renderCommandEncoder returned nil")
	}
	if shaderID != 0 {
		pipe, ok := st.s.renderPipes[shaderID]
		if !ok || pipe == 0 {
			objc.Send[struct{}](enc, e.sel.endEncoding)
			return fmt.Errorf("unknown MIR1 shaderID %d", shaderID)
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
		twi, thi, _ := st.texSize(targetID)
		info := [4]float32{sizeW, sizeH, float32(twi), float32(thi)}
		objc.Send[struct{}](enc, e.sel.setFragmentBytesAtIndex, unsafe.Pointer(&info[0]), uintptr(16), uintptr(1))
		for i := range min(int(numBufs), len(storageBufs)) {
			objc.Send[struct{}](enc, e.sel.setFragmentBufferAtIndex, storageBufs[i].buf, storageBufs[i].off, uintptr(2+i))
		}
		for i, id := range inputIDs {
			objc.Send[struct{}](enc, e.sel.setFragmentTextureAtIndex, st.resolveTex(id), uintptr(i))
		}
		if samplerFlags&0x7F == 1 {
			objc.Send[struct{}](enc, e.sel.setFragmentSamplerAtIndex, e.smpLinear, uintptr(0))
		}
		objc.Send[struct{}](enc, e.sel.drawPrimitives, mtlPrimitiveTypeTriangle, uintptr(0), uintptr(3))
	}
	objc.Send[struct{}](enc, e.sel.endEncoding)
	return nil
}
