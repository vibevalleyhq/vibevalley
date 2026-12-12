//go:build darwin && !ios

package world3d

import (
	"encoding/binary"
	"hash/fnv"
	"math"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

func (e *s3dMetalEngine) ensureTargets(w, h int) *s3dTargetSet {
	if e.targets != nil && e.targets.w == w && e.targets.h == h {
		return e.targets
	}
	if e.targets != nil {
		t := e.targets
		for _, id := range []objc.ID{t.msaa, t.depth, t.read, t.output, t.written, t.bright} {
			if id != 0 {
				objc.Send[struct{}](id, e.selRelease)
			}
		}
		for i := range 5 {
			if t.bloomH[i] != 0 {
				objc.Send[struct{}](t.bloomH[i], e.selRelease)
			}
			if t.bloomV[i] != 0 {
				objc.Send[struct{}](t.bloomV[i], e.selRelease)
			}
		}
	}
	t := &s3dTargetSet{
		w:      w,
		h:      h,
		msaa:   e.makeTex(s3dPFRGBA16Float, w, h, 4, false, s3dUsageRenderTgt, s3dStorageMemoryless),
		depth:  e.makeTex(s3dPFDepth32Float, w, h, 4, false, s3dUsageRenderTgt, s3dStorageMemoryless),
		read:   e.makeTex(s3dPFRGBA16Float, w, h, 1, false, s3dUsageRenderTgt|s3dUsageShaderRead, s3dStoragePrivate),
		output: e.makeTex(s3dPFRGBA8Unorm, w, h, 1, false, s3dUsageRenderTgt|s3dUsageShaderRead, s3dStorageShared),
	}
	e.targets = t
	return t
}

func s3dHashGeo(g *GeoSpec) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(g.Kind))
	var b [8]byte
	for _, v := range g.Params {
		binary.LittleEndian.PutUint64(b[:], math.Float64bits(v))
		_, _ = h.Write(b[:])
	}
	for _, v := range g.Offset {
		binary.LittleEndian.PutUint64(b[:], math.Float64bits(v))
		_, _ = h.Write(b[:])
	}
	binary.LittleEndian.PutUint64(b[:], uint64(len(g.Points)))
	_, _ = h.Write(b[:])
	for _, v := range g.Points {
		binary.LittleEndian.PutUint64(b[:], math.Float64bits(v))
		_, _ = h.Write(b[:])
	}
	return h.Sum64()
}

func s3dHashKey(prefix, k string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(prefix))
	_, _ = h.Write([]byte(k))
	return h.Sum64()
}

func (e *s3dMetalEngine) ensureMesh(d *DrawSpec) (*s3dGPUMesh, bool) {
	switch d.Kind {
	case "sprite":
		return e.spriteMesh, false
	case "sky":
		return e.skyMesh, false
	case "dust":
		if d.Dust == nil {
			return nil, false
		}
		if d.Dust.Key != "" {
			if cached, ok := e.meshes[s3dHashKey("dust:", d.Dust.Key)]; ok {
				return cached, false
			}
		}
		if len(d.Dust.Seeds) == 0 {
			return nil, false
		}
		n := len(d.Dust.Seeds)
		pos := make([]float32, n*3)
		for i := 0; i < min(len(d.Dust.Positions), n*3); i++ {
			pos[i] = float32(d.Dust.Positions[i])
		}
		uv := make([]float32, n*2)
		for i := range n {
			uv[i*2] = float32(d.Dust.Seeds[i])
		}
		g := s3dGeoData{pos: pos, norm: make([]float32, n*3), uv: uv}
		g.computeCenter()
		m := e.uploadMesh(g)
		if d.Dust.Key != "" {
			e.meshes[s3dHashKey("dust:", d.Dust.Key)] = m
			return m, false
		}
		return m, true
	default:
		if d.Geo == nil {
			return nil, false
		}
		key := uint64(0)
		if d.Geo.Key != "" {
			key = s3dHashKey("geo:", d.Geo.Key)
		} else {
			key = s3dHashGeo(d.Geo)
		}
		if cached, ok := e.meshes[key]; ok {
			return cached, false
		}
		m := e.uploadMesh(s3dBuildGeo(d.Geo))
		e.meshes[key] = m
		return m, false
	}
}

func (e *s3dMetalEngine) quadPass(cb, target objc.ID, pf uintptr, prog uint8, inputs []objc.ID, blend uint8, load bool, fbytes unsafe.Pointer, flen uintptr) error {
	pipe, err := e.pipeline(prog, pf, 1, false, blend)
	if err != nil {
		return err
	}
	rp := objc.Send[objc.ID](objc.ID(e.clsRenderPass), e.selRenderPassDesc)
	att0 := objc.Send[objc.ID](objc.Send[objc.ID](rp, e.selColorAtts), e.selObjAtIdx, uintptr(0))
	objc.Send[struct{}](att0, e.selSetTexture, target)
	if load {
		objc.Send[struct{}](att0, e.selSetLoadAction, s3dLoadLoad)
	} else {
		objc.Send[struct{}](att0, e.selSetLoadAction, s3dLoadDontCare)
	}
	objc.Send[struct{}](att0, e.selSetStoreAction, s3dStoreStore)
	enc := objc.Send[objc.ID](cb, e.selRenderEnc, rp)
	if enc == 0 {
		return nil
	}
	objc.Send[struct{}](enc, e.selSetRenderPipe, pipe)
	for i, t := range inputs {
		objc.Send[struct{}](enc, e.selSetFragTex, t, uintptr(i))
	}
	objc.Send[struct{}](enc, e.selSetFragSmp, e.linearClamp, uintptr(0))
	if fbytes != nil && flen > 0 {
		objc.Send[struct{}](enc, e.selSetFragBytes, fbytes, flen, uintptr(0))
	}
	objc.Send[struct{}](enc, e.selDrawPrim, s3dPrimTriangle, uintptr(0), uintptr(3))
	objc.Send[struct{}](enc, e.selEndEncoding)
	return nil
}
