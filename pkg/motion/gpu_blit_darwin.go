//go:build darwin && !ios

package motion

import (
	"fmt"
	"image"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
)

type gpuStagingTex struct {
	w, h int
	tex  objc.ID
}

const gpuInternalBlitMSL = `#include <metal_stdlib>
using namespace metal;

struct _VVQuadOut {
  float4 pos [[position]];
  float2 uv;
};

struct _VVUploadU {
  uint flags;
  uint3 _pad;
};

vertex _VVQuadOut _vvBlitVertex(uint vid [[vertex_id]]) {
  float2 p = float2((vid << 1) & 2, vid & 2);
  _VVQuadOut o;
  o.pos = float4(p.x * 2.0f - 1.0f, 1.0f - p.y * 2.0f, 0.0f, 1.0f);
  o.uv = p;
  return o;
}

constexpr sampler _vvLinearClamp(filter::linear, address::clamp_to_edge);

fragment float4 _vvUploadFragment(_VVQuadOut q [[stage_in]], constant _VVUploadU& u [[buffer(0)]], texture2d<float> src [[texture(0)]]) {
  float4 c;
  if ((u.flags & 4u) != 0u) {
    c = src.sample(_vvLinearClamp, q.uv);
  } else {
    c = src.read(uint2(q.pos.xy));
  }
  uint4 b = uint4(round(clamp(c, 0.0f, 1.0f) * 255.0f));
  if ((u.flags & 1u) != 0u && b.a > 0u && b.a < 255u) {
    b.rgb = min(uint3(255u), (b.rgb * 255u + (b.a >> 1u)) / b.a);
  }
  float3 rgb = float3(b.rgb) / 255.0f;
  if ((u.flags & 2u) != 0u) {
    rgb = select(pow((rgb + 0.055f) / 1.055f, 2.4f), rgb / 12.92f, rgb <= 0.04045f);
  }
  return float4(rgb, float(b.a) / 255.0f);
}

fragment float4 _vvReadbackFragment(_VVQuadOut q [[stage_in]], constant _VVUploadU& u [[buffer(0)]], texture2d<float> src [[texture(0)]]) {
  float4 c;
  if ((u.flags & 1u) != 0u) {
    c = clamp(src.sample(_vvLinearClamp, q.uv), 0.0f, 1.0f);
  } else {
    c = clamp(src.read(uint2(q.pos.xy)), 0.0f, 1.0f);
  }
  uint4 b = uint4(round(c * 255.0f));
  if (b.a < 255u && (b.r > b.a || b.g > b.a || b.b > b.a)) {
    b.rgb = (b.rgb * b.a + 127u) / 255u;
  }
  return float4(b) / 255.0f;
}
`

func (g *motionGPUHost) ensureCmdBufferLocked() objc.ID {
	if g.pendingCB == 0 {
		cb := objc.Send[objc.ID](g.queue, g.selCmdBuffer)
		if cb != 0 {
			objc.Send[objc.ID](cb, objc.RegisterName("retain"))
		}
		g.pendingCB = cb
	}
	return g.pendingCB
}

func (g *motionGPUHost) flushCmdBufferLocked() {
	if g.pendingCB != 0 {
		cb := g.pendingCB
		g.pendingCB = 0
		objc.Send[struct{}](cb, g.selCommit)
		objc.Send[struct{}](cb, g.selWaitCompleted)
		objc.Send[struct{}](cb, g.selRelease)
	}
	if len(g.inFlightStaging) > 0 {
		for _, st := range g.inFlightStaging {
			if st.tex == 0 {
				continue
			}
			if len(g.freeStaging) < 8 {
				g.freeStaging = append(g.freeStaging, st)
			} else {
				objc.Send[struct{}](st.tex, g.selRelease)
			}
		}
		g.inFlightStaging = g.inFlightStaging[:0]
	}
}

func (g *motionGPUHost) releaseBlitResourcesLocked() {
	for _, st := range g.freeStaging {
		if st.tex != 0 {
			objc.Send[struct{}](st.tex, g.selRelease)
		}
	}
	g.freeStaging = nil
	for _, p := range g.uploadPipes {
		if p != 0 {
			objc.Send[struct{}](p, g.selRelease)
		}
	}
	g.uploadPipes = nil
	if g.readbackPipe != 0 {
		objc.Send[struct{}](g.readbackPipe, g.selRelease)
		g.readbackPipe = 0
	}
	for _, id := range []objc.ID{g.blitVFn, g.uploadFFn, g.readbackFFn, g.blitLib} {
		if id != 0 {
			objc.Send[struct{}](id, g.selRelease)
		}
	}
	g.blitVFn, g.uploadFFn, g.readbackFFn, g.blitLib = 0, 0, 0, 0
}

func (g *motionGPUHost) ensureBlitLibLocked() error {
	if g.blitLib != 0 {
		return nil
	}
	var nsErr objc.ID
	lib := objc.Send[objc.ID](g.device, g.selNewLibWithSrc, g.nsString(gpuInternalBlitMSL), objc.ID(0), &nsErr)
	if lib == 0 {
		return fmt.Errorf("motion gpu: compile internal blit: %s", g.nsErrString(nsErr))
	}
	g.blitLib = lib
	g.blitVFn = objc.Send[objc.ID](lib, g.selNewFnWithName, g.nsString("_vvBlitVertex"))
	g.uploadFFn = objc.Send[objc.ID](lib, g.selNewFnWithName, g.nsString("_vvUploadFragment"))
	g.readbackFFn = objc.Send[objc.ID](lib, g.selNewFnWithName, g.nsString("_vvReadbackFragment"))
	if g.uploadPipes == nil {
		g.uploadPipes = make(map[uintptr]objc.ID, 3)
	}
	return nil
}

func (g *motionGPUHost) uploadPipeLocked(pf uintptr) (objc.ID, error) {
	if err := g.ensureBlitLibLocked(); err != nil {
		return 0, err
	}
	if p, ok := g.uploadPipes[pf]; ok && p != 0 {
		return p, nil
	}
	desc := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(g.clsRenderPipeDesc), g.selAlloc), g.selInit)
	objc.Send[struct{}](desc, g.selSetVertexFn, g.blitVFn)
	objc.Send[struct{}](desc, g.selSetFragFn, g.uploadFFn)
	att := objc.Send[objc.ID](objc.Send[objc.ID](desc, g.selColorAttachments), g.selObjAtIdx, uintptr(0))
	objc.Send[struct{}](att, g.selSetPixelFormat, pf)
	var nsErr objc.ID
	p := objc.Send[objc.ID](g.device, g.selNewRenderPipe, desc, &nsErr)
	objc.Send[struct{}](desc, g.selRelease)
	if p == 0 {
		return 0, fmt.Errorf("motion gpu: upload pipeline: %s", g.nsErrString(nsErr))
	}
	g.uploadPipes[pf] = p
	return p, nil
}

func (g *motionGPUHost) readbackPipeLocked() (objc.ID, error) {
	if err := g.ensureBlitLibLocked(); err != nil {
		return 0, err
	}
	if g.readbackPipe != 0 {
		return g.readbackPipe, nil
	}
	desc := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(g.clsRenderPipeDesc), g.selAlloc), g.selInit)
	objc.Send[struct{}](desc, g.selSetVertexFn, g.blitVFn)
	objc.Send[struct{}](desc, g.selSetFragFn, g.readbackFFn)
	att := objc.Send[objc.ID](objc.Send[objc.ID](desc, g.selColorAttachments), g.selObjAtIdx, uintptr(0))
	objc.Send[struct{}](att, g.selSetPixelFormat, gpuFmtRGBA8Unorm)
	var nsErr objc.ID
	p := objc.Send[objc.ID](g.device, g.selNewRenderPipe, desc, &nsErr)
	objc.Send[struct{}](desc, g.selRelease)
	if p == 0 {
		return 0, fmt.Errorf("motion gpu: readback pipeline: %s", g.nsErrString(nsErr))
	}
	g.readbackPipe = p
	return p, nil
}

func (g *motionGPUHost) acquireStagingLocked(w, h int) objc.ID {
	for i := len(g.freeStaging) - 1; i >= 0; i-- {
		st := g.freeStaging[i]
		if st.w == w && st.h == h && st.tex != 0 {
			g.freeStaging = append(g.freeStaging[:i], g.freeStaging[i+1:]...)
			g.inFlightStaging = append(g.inFlightStaging, st)
			return st.tex
		}
	}
	desc := objc.Send[objc.ID](objc.ID(g.clsTexDesc), g.selTex2DDesc, gpuFmtRGBA8Unorm, uintptr(w), uintptr(h), false)
	objc.Send[struct{}](desc, g.selSetUsage, gpuUsageShaderRead)
	objc.Send[struct{}](desc, g.selSetStorageMode, gpuStorageShared)
	tex := objc.Send[objc.ID](g.device, g.selNewTexWithDesc, desc)
	if tex != 0 {
		g.inFlightStaging = append(g.inFlightStaging, gpuStagingTex{w: w, h: h, tex: tex})
	}
	return tex
}

func (g *motionGPUHost) UploadRGBA(targetID int, img *image.RGBA, decodeSRGB, unpremult bool) error {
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
	sw, sh := ib.Dx(), ib.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	sameSize := sw == w && sh == h
	region := gpuMTLRegion{Origin: gpuMTLOrigin{}, Size: gpuMTLSize{Width: uintptr(sw), Height: uintptr(sh), Depth: 1}}
	if sameSize && tgt.pf == gpuFmtRGBA8Unorm && !unpremult {
		g.flushCmdBufferLocked()
		objc.Send[struct{}](tgt.tex, g.selReplaceRegion, region, uintptr(0), unsafe.Pointer(&img.Pix[0]), uintptr(img.Stride))
		tgt.dirty = true
		return nil
	}
	pipe, err := g.uploadPipeLocked(tgt.pf)
	if err != nil {
		return err
	}
	stTex := g.acquireStagingLocked(sw, sh)
	if stTex == 0 {
		return fmt.Errorf("motion gpu: failed to allocate %dx%d staging texture", sw, sh)
	}
	objc.Send[struct{}](stTex, g.selReplaceRegion, region, uintptr(0), unsafe.Pointer(&img.Pix[0]), uintptr(img.Stride))
	var flags uint32
	if unpremult {
		flags |= 1
	}
	if decodeSRGB && tgt.pf != gpuFmtRGBA8Unorm {
		flags |= 2
	}
	if !sameSize {
		flags |= 4
	}
	uBuf := [4]uint32{flags, 0, 0, 0}
	cb := g.ensureCmdBufferLocked()
	rp := objc.Send[objc.ID](objc.ID(g.clsRenderPassDesc), g.selRenderPassDesc)
	att := objc.Send[objc.ID](objc.Send[objc.ID](rp, g.selColorAttachments), g.selObjAtIdx, uintptr(0))
	objc.Send[struct{}](att, g.selSetTexture, tgt.tex)
	objc.Send[struct{}](att, g.selSetLoadAction, gpuLoadClear)
	objc.Send[struct{}](att, g.selSetStoreAction, gpuStoreStore)
	if enc := objc.Send[objc.ID](cb, g.selRenderCmdEncoder, rp); enc != 0 {
		objc.Send[struct{}](enc, g.selSetRenderPipe, pipe)
		objc.Send[struct{}](enc, g.selSetFragBytes, unsafe.Pointer(&uBuf[0]), uintptr(16), uintptr(0))
		objc.Send[struct{}](enc, g.selSetFragTexture, stTex, uintptr(0))
		objc.Send[struct{}](enc, g.selDrawPrimitives, gpuPrimTriangle, uintptr(0), uintptr(3))
		objc.Send[struct{}](enc, g.selEndEncoding)
	}
	tgt.dirty = true
	return nil
}

func (g *motionGPUHost) ReadbackBitmap(targetID int) *ui.Bitmap {
	return g.ReadbackBitmapScaled(targetID, 0, 0)
}

func (g *motionGPUHost) ReadbackBitmapScaled(targetID, maxW, maxH int) *ui.Bitmap {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	tgt, ok := g.targets[targetID]
	if !ok || tgt.tex == 0 || tgt.w <= 0 || tgt.h <= 0 {
		return nil
	}
	rw, rh := tgt.w, tgt.h
	if maxW > 0 && maxH > 0 && (maxW < rw || maxH < rh) {
		rw = max(2, min(rw, maxW))
		rh = max(2, min(rh, maxH))
	}
	if !tgt.dirty && tgt.bm != nil && tgt.rgbaBuf != nil && tgt.rgbaBuf.Bounds().Dx() == rw && tgt.rgbaBuf.Bounds().Dy() == rh {
		return tgt.bm
	}
	needBlit := tgt.pf != gpuFmtRGBA8Unorm || rw != tgt.w || rh != tgt.h
	readTex := tgt.tex
	if needBlit {
		if tgt.readbackTex != 0 && (tgt.rgbaBuf == nil || tgt.rgbaBuf.Bounds().Dx() != rw || tgt.rgbaBuf.Bounds().Dy() != rh) {
			objc.Send[struct{}](tgt.readbackTex, g.selRelease)
			tgt.readbackTex = 0
		}
		if tgt.readbackTex == 0 {
			desc := objc.Send[objc.ID](objc.ID(g.clsTexDesc), g.selTex2DDesc, gpuFmtRGBA8Unorm, uintptr(rw), uintptr(rh), false)
			objc.Send[struct{}](desc, g.selSetUsage, gpuUsageRenderTgt)
			objc.Send[struct{}](desc, g.selSetStorageMode, gpuStorageShared)
			tgt.readbackTex = objc.Send[objc.ID](g.device, g.selNewTexWithDesc, desc)
		}
		if pipe, err := g.readbackPipeLocked(); err == nil && tgt.readbackTex != 0 {
			var flags uint32
			if rw != tgt.w || rh != tgt.h {
				flags = 1
			}
			uBuf := [4]uint32{flags, 0, 0, 0}
			cb := g.ensureCmdBufferLocked()
			rp := objc.Send[objc.ID](objc.ID(g.clsRenderPassDesc), g.selRenderPassDesc)
			att := objc.Send[objc.ID](objc.Send[objc.ID](rp, g.selColorAttachments), g.selObjAtIdx, uintptr(0))
			objc.Send[struct{}](att, g.selSetTexture, tgt.readbackTex)
			objc.Send[struct{}](att, g.selSetLoadAction, gpuLoadClear)
			objc.Send[struct{}](att, g.selSetStoreAction, gpuStoreStore)
			if enc := objc.Send[objc.ID](cb, g.selRenderCmdEncoder, rp); enc != 0 {
				objc.Send[struct{}](enc, g.selSetRenderPipe, pipe)
				objc.Send[struct{}](enc, g.selSetFragBytes, unsafe.Pointer(&uBuf[0]), uintptr(16), uintptr(0))
				objc.Send[struct{}](enc, g.selSetFragTexture, tgt.tex, uintptr(0))
				objc.Send[struct{}](enc, g.selDrawPrimitives, gpuPrimTriangle, uintptr(0), uintptr(3))
				objc.Send[struct{}](enc, g.selEndEncoding)
			}
			readTex = tgt.readbackTex
		}
	}
	g.flushCmdBufferLocked()

	if tgt.rgbaBuf == nil || tgt.rgbaBuf.Bounds().Dx() != rw || tgt.rgbaBuf.Bounds().Dy() != rh {
		tgt.rgbaBuf = image.NewRGBA(image.Rect(0, 0, rw, rh))
		tgt.bm = nil
	}
	region := gpuMTLRegion{Origin: gpuMTLOrigin{}, Size: gpuMTLSize{Width: uintptr(rw), Height: uintptr(rh), Depth: 1}}
	objc.Send[struct{}](readTex, g.selGetBytes, unsafe.Pointer(&tgt.rgbaBuf.Pix[0]), uintptr(rw*4), region, uintptr(0))

	if !needBlit && tgt.pf == gpuFmtRGBA8Unorm {
		premultiplyRGBAIfNeeded(tgt.rgbaBuf.Pix)
	}
	if tgt.bm == nil {
		tgt.bm = ui.NewBitmap(tgt.rgbaBuf)
	} else {
		tgt.bm.Update(tgt.rgbaBuf)
	}
	tgt.dirty = false
	return tgt.bm
}

func premultiplyRGBAIfNeeded(pix []byte) {
	if len(pix) < 4 {
		return
	}
	allOpaque := true
	n64 := len(pix) / 8
	if n64 > 0 {
		words := unsafe.Slice((*uint64)(unsafe.Pointer(&pix[0])), n64)
		for _, w := range words {
			if (w & 0xFF000000FF000000) != 0xFF000000FF000000 {
				allOpaque = false
				break
			}
		}
	}
	for i := n64 * 8; allOpaque && i+3 < len(pix); i += 4 {
		if pix[i+3] != 0xFF {
			allOpaque = false
		}
	}
	if allOpaque {
		return
	}
	for i := 0; i+3 < len(pix); i += 4 {
		a := pix[i+3]
		if a < 255 && (pix[i] > a || pix[i+1] > a || pix[i+2] > a) {
			ai := int(a)
			pix[i] = uint8((int(pix[i])*ai + 127) / 255)
			pix[i+1] = uint8((int(pix[i+1])*ai + 127) / 255)
			pix[i+2] = uint8((int(pix[i+2])*ai + 127) / 255)
		}
	}
}
