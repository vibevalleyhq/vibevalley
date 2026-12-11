//go:build darwin && !ios

package motion

import (
	"encoding/binary"
	"hash/fnv"
	"image"
	"math"
	"sort"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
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

func s3dHashGeo(g *DollyGeo3DSpec) uint64 {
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

func (e *s3dMetalEngine) ensureMesh(d *DollyDraw3DSpec) (*s3dGPUMesh, bool) {
	switch d.Kind {
	case "sprite":
		return e.spriteMesh, false
	case "sky":
		return e.skyMesh, false
	case "dust":
		if d.Dust == nil || len(d.Dust.Seeds) == 0 {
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
		return e.uploadMesh(g), true
	default:
		if d.Geo == nil {
			return nil, false
		}
		key := s3dHashGeo(d.Geo)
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

type s3dPreparedDraw struct {
	drawIdx   int
	mesh      *s3dGPUMesh
	instTr    objc.ID
	instCol   objc.ID
	instCount int
	hasInstC  bool
	z         float64
	side      int // 0 front, 1 back, 2 double
	matID     int
	order     float64
	id        int
}

func s3dSideCode(s string) int {
	switch s {
	case "back":
		return 1
	case "double":
		return 2
	default:
		return 0
	}
}

func renderDollyScene3DMetal(spec *DollyScene3DSpec, outW, outH int) *ui.Bitmap {
	if spec == nil {
		return nil
	}
	eng, err := getS3DMetalEngine()
	if err != nil || eng == nil {
		return nil
	}
	w, h := outW, outH
	if w <= 0 || h <= 0 {
		w, h = spec.Width, spec.Height
	}
	if w <= 0 || h <= 0 {
		w, h = 960, 540
	}

	eng.mu.Lock()
	defer eng.mu.Unlock()

	// Evict caches safely between frames (never mid-frame while Metal buffers are live).
	if len(eng.meshes) > 2048 {
		for k, m := range eng.meshes {
			eng.releaseMesh(m)
			delete(eng.meshes, k)
		}
	}
	if len(eng.textures) > 512 {
		for k, v := range eng.textures {
			if v.linear != 0 {
				objc.Send[struct{}](v.linear, eng.selRelease)
			}
			if v.srgb != 0 {
				objc.Send[struct{}](v.srgb, eng.selRelease)
			}
			delete(eng.textures, k)
		}
	}

	// Upload any textures referenced in this frame.
	texMap := make(map[int]*s3dGPUTex, len(spec.Textures))
	for i := range spec.Textures {
		if gt := eng.ensureTexture(&spec.Textures[i]); gt != nil {
			texMap[spec.Textures[i].ID] = gt
		}
	}
	resolveSRGB := func(id int) (objc.ID, bool) {
		if id > 0 {
			if gt, ok := texMap[id]; ok && gt != nil && gt.srgb != 0 {
				return gt.srgb, true
			}
		}
		return eng.blankTex, false
	}
	resolveLin := func(id int) (objc.ID, bool) {
		if id > 0 {
			if gt, ok := texMap[id]; ok && gt != nil && gt.linear != 0 {
				return gt.linear, true
			}
		}
		return eng.blankTex, false
	}

	// Build camera view & projection matrices.
	camWorld := s3dMat4(spec.CamWorld)
	if !spec.HasCamWorld {
		camWorld = s3dMat4Identity()
		camWorld[12], camWorld[13], camWorld[14] = spec.CamPos[0], spec.CamPos[1], spec.CamPos[2]
	}
	camView := s3dMat4Invert(camWorld)
	fov := spec.CamFOV
	if fov <= 0 {
		fov = 50
	}
	near := spec.CamNear
	if near <= 0 {
		near = 0.1
	}
	far := spec.CamFar
	if far <= near {
		far = 2000
	}
	aspect := float64(w) / float64(max(1, h))
	projGL := s3dPerspective(fov, aspect, near, far)
	projM := s3dProjMetal(projGL)
	projScreen := s3dMat4Mul(projGL, camView)

	// Collect meshes and transient buffers to release at end of frame.
	var tempMeshes []*s3dGPUMesh
	var tempBufs []objc.ID
	defer func() {
		for _, m := range tempMeshes {
			eng.releaseMesh(m)
		}
		for _, b := range tempBufs {
			if b != 0 {
				objc.Send[struct{}](b, eng.selRelease)
			}
		}
	}()

	var opaque, transparent []s3dPreparedDraw
	for i := range spec.Draws {
		d := &spec.Draws[i]
		m, isTemp := eng.ensureMesh(d)
		if m == nil {
			continue
		}
		if isTemp {
			tempMeshes = append(tempMeshes, m)
		}
		var instTr, instCol objc.ID
		var instCount int
		var hasInstC bool
		if d.Instances != nil && d.Instances.Count > 0 && len(d.Instances.Matrices) >= d.Instances.Count*16 {
			instCount = d.Instances.Count
			mats := make([]float32, instCount*16)
			for k := range mats {
				mats[k] = float32(d.Instances.Matrices[k])
			}
			instTr = eng.newBuf(unsafe.Pointer(&mats[0]), len(mats)*4)
			tempBufs = append(tempBufs, instTr)
			if len(d.Instances.Colors) >= instCount*4 {
				cols := make([]float32, instCount*4)
				for k := range cols {
					cols[k] = float32(d.Instances.Colors[k])
				}
				instCol = eng.newBuf(unsafe.Pointer(&cols[0]), len(cols)*4)
				tempBufs = append(tempBufs, instCol)
				hasInstC = true
			} else {
				instCol = instTr
			}
		}
		at := m.center
		if d.Kind == "sprite" || d.Kind == "sky" {
			at = [3]float64{0, 0, 0}
		}
		world := s3dMat4(d.World)
		wat := s3dMat4Apply4(world, [4]float64{at[0], at[1], at[2], 1})
		p := s3dMat4Apply4(projScreen, wat)
		side := 0
		isTrans := false
		matID := 0
		if d.Mat != nil {
			side = s3dSideCode(d.Mat.Side)
			isTrans = d.Mat.Transparent || d.Mat.Kind == "shadow" || d.Mat.ShadowCatcher
			matID = d.Mat.ID
		}
		if d.Kind == "sky" {
			side = 1
		}
		if d.Kind == "dust" {
			isTrans = true
		}
		item := s3dPreparedDraw{
			drawIdx: i, mesh: m, instTr: instTr, instCol: instCol, instCount: instCount, hasInstC: hasInstC,
			z: p[2], side: side, matID: matID, order: d.RenderOrder, id: d.ID,
		}
		if isTrans {
			transparent = append(transparent, item)
		} else {
			opaque = append(opaque, item)
		}
	}

	sort.SliceStable(opaque, func(i, j int) bool {
		a, b := opaque[i], opaque[j]
		if a.order != b.order {
			return a.order < b.order
		}
		if a.matID != b.matID {
			return a.matID < b.matID
		}
		if a.z != b.z {
			return a.z < b.z
		}
		return a.id < b.id
	})
	sort.SliceStable(transparent, func(i, j int) bool {
		a, b := transparent[i], transparent[j]
		if a.order != b.order {
			return a.order < b.order
		}
		if a.z != b.z {
			return a.z > b.z
		}
		return a.id < b.id
	})

	// Shadow light check.
	shadowActive := false
	shadowIdx := -1
	shadowMat := s3dMat4F32(s3dMat4Identity())
	var shadowBias, shadowStep float32
	for i := range spec.Lights {
		lt := &spec.Lights[i]
		if lt.Kind == "directional" && lt.CastShadow {
			shadowActive = true
			shadowIdx = i
			shadowMat = s3dDirLightMatrix(lt)
			shadowBias = float32(lt.ShadowBias)
			shadowStep = float32(lt.ShadowRadius / 2048.0)
			break
		}
	}

	// Environment PMREM.
	var envTex objc.ID = eng.blankTex
	hasEnv := float32(0)
	envInt := float32(spec.EnvIntensity)
	if spec.HasEnv {
		envTex = eng.getEnvironment(spec.EnvPreset, spec.EnvBlur)
		hasEnv = 1
	}

	// Lights uniform array.
	lightsU := make([]s3dLightU, max(1, len(spec.Lights)))
	for i, lt := range spec.Lights {
		inten := lt.Intensity
		cr, cg, cb := lt.ColorRGB[0]*inten, lt.ColorRGB[1]*inten, lt.ColorRGB[2]*inten
		gr, gg, gb := lt.GroundRGB[0]*inten, lt.GroundRGB[1]*inten, lt.GroundRGB[2]*inten
		var kindF float32
		var v [3]float64
		switch lt.Kind {
		case "hemisphere":
			kindF = 0
			tx := camView[0]*lt.Pos[0] + camView[4]*lt.Pos[1] + camView[8]*lt.Pos[2]
			ty := camView[1]*lt.Pos[0] + camView[5]*lt.Pos[1] + camView[9]*lt.Pos[2]
			tz := camView[2]*lt.Pos[0] + camView[6]*lt.Pos[1] + camView[10]*lt.Pos[2]
			vn := vec3f{tx, ty, tz}.norm()
			v = [3]float64{vn.x, vn.y, vn.z}
		case "point":
			kindF = 2
			vp := s3dMat4Apply4(camView, [4]float64{lt.Pos[0], lt.Pos[1], lt.Pos[2], 1})
			v = [3]float64{vp[0], vp[1], vp[2]}
		default:
			kindF = 1
			tx := camView[0]*lt.Pos[0] + camView[4]*lt.Pos[1] + camView[8]*lt.Pos[2]
			ty := camView[1]*lt.Pos[0] + camView[5]*lt.Pos[1] + camView[9]*lt.Pos[2]
			tz := camView[2]*lt.Pos[0] + camView[6]*lt.Pos[1] + camView[10]*lt.Pos[2]
			vn := vec3f{tx, ty, tz}.norm()
			v = [3]float64{vn.x, vn.y, vn.z}
		}
		lightsU[i] = s3dLightU{
			Color:  [4]float32{float32(cr), float32(cg), float32(cb), kindF},
			Vec:    [4]float32{float32(v[0]), float32(v[1]), float32(v[2]), 0},
			Params: [4]float32{float32(lt.Distance), float32(lt.Decay), 0, 0},
			Ground: [4]float32{float32(gr), float32(gg), float32(gb), 0},
		}
	}

	frameU := s3dFrameU{
		View:         s3dMat4F32(camView),
		Proj:         s3dMat4F32(projM),
		Lights:       [4]float32{float32(len(spec.Lights)), float32(shadowIdx), 0, 0},
		Env:          [4]float32{hasEnv, envInt, 0, 0},
		Time:         [4]float32{float32(spec.Time), 0, 0, 0},
		ShadowMatrix: shadowMat,
	}
	if shadowActive {
		frameU.ShadowParams = [4]float32{1, shadowBias, shadowStep, 0}
	}

	tgts := eng.ensureTargets(w, h)
	cb := objc.Send[objc.ID](eng.queue, eng.selCmdBuffer)

	// 1. Optional shadow map pass.
	var shadowTex objc.ID = eng.blankDepth
	if shadowActive {
		if eng.shadowMap == 0 {
			eng.shadowMap = eng.makeTex(s3dPFDepth32Float, 2048, 2048, 1, false, s3dUsageRenderTgt|s3dUsageShaderRead, s3dStoragePrivate)
		}
		shadowTex = eng.shadowMap
		sp := objc.Send[objc.ID](objc.ID(eng.clsRenderPass), eng.selRenderPassDesc)
		da := objc.Send[objc.ID](sp, eng.selDepthAtt)
		objc.Send[struct{}](da, eng.selSetTexture, shadowTex)
		objc.Send[struct{}](da, eng.selSetLoadAction, s3dLoadClear)
		objc.Send[struct{}](da, eng.selSetClearDepth, float64(1))
		objc.Send[struct{}](da, eng.selSetStoreAction, s3dStoreStore)
		if senc := objc.Send[objc.ID](cb, eng.selRenderEnc, sp); senc != 0 {
			objc.Send[struct{}](senc, eng.selSetDepthState, eng.depthStates[3])
			objc.Send[struct{}](senc, eng.selSetCullMode, s3dCullNone)
			regP, _ := eng.pipeline(9, s3dPFInvalid, 1, true, 0)
			instP, _ := eng.pipeline(10, s3dPFInvalid, 1, true, 0)
			for _, it := range append(opaque, transparent...) {
				d := &spec.Draws[it.drawIdx]
				if d.Kind != "mesh" || !d.CastShadow || (d.Mat != nil && (d.Mat.Kind == "shadow" || d.Mat.ShadowCatcher)) {
					continue
				}
				su := s3dShadowDrawU{LightViewProj: shadowMat, Model: s3dMat4F32(s3dMat4(d.World))}
				objc.Send[struct{}](senc, eng.selSetVertBytes, unsafe.Pointer(&su), unsafe.Sizeof(su), uintptr(1))
				objc.Send[struct{}](senc, eng.selSetVertBuf, it.mesh.posBuf, uintptr(0), uintptr(10))
				objc.Send[struct{}](senc, eng.selSetVertBuf, it.mesh.normBuf, uintptr(0), uintptr(11))
				objc.Send[struct{}](senc, eng.selSetVertBuf, it.mesh.uvBuf, uintptr(0), uintptr(12))
				if it.instCount > 0 {
					objc.Send[struct{}](senc, eng.selSetRenderPipe, instP)
					objc.Send[struct{}](senc, eng.selSetVertBuf, it.instTr, uintptr(0), uintptr(13))
					if it.mesh.hasIndex {
						objc.Send[struct{}](senc, eng.selDrawIdxInst, s3dPrimTriangle, uintptr(it.mesh.elemCnt), s3dIndexUInt32, it.mesh.idxBuf, uintptr(0), uintptr(it.instCount))
					} else {
						objc.Send[struct{}](senc, eng.selDrawPrimInst, s3dPrimTriangle, uintptr(0), uintptr(it.mesh.elemCnt), uintptr(it.instCount))
					}
				} else {
					objc.Send[struct{}](senc, eng.selSetRenderPipe, regP)
					if it.mesh.hasIndex {
						objc.Send[struct{}](senc, eng.selDrawIdx, s3dPrimTriangle, uintptr(it.mesh.elemCnt), s3dIndexUInt32, it.mesh.idxBuf, uintptr(0))
					} else {
						objc.Send[struct{}](senc, eng.selDrawPrim, s3dPrimTriangle, uintptr(0), uintptr(it.mesh.elemCnt))
					}
				}
			}
			objc.Send[struct{}](senc, eng.selEndEncoding)
		}
	}

	// 2. Main 4x MSAA scene pass.
	mp := objc.Send[objc.ID](objc.ID(eng.clsRenderPass), eng.selRenderPassDesc)
	att0 := objc.Send[objc.ID](objc.Send[objc.ID](mp, eng.selColorAtts), eng.selObjAtIdx, uintptr(0))
	objc.Send[struct{}](att0, eng.selSetTexture, tgts.msaa)
	objc.Send[struct{}](att0, eng.selSetResolveTex, tgts.read)
	objc.Send[struct{}](att0, eng.selSetLoadAction, s3dLoadClear)
	clearA := 1.0
	if spec.Transparent {
		clearA = 0.0
	}
	objc.Send[struct{}](att0, eng.selSetClearColor, s3dMTLClearColor{0, 0, 0, clearA})
	objc.Send[struct{}](att0, eng.selSetStoreAction, s3dStoreResolve)
	mda := objc.Send[objc.ID](mp, eng.selDepthAtt)
	objc.Send[struct{}](mda, eng.selSetTexture, tgts.depth)
	objc.Send[struct{}](mda, eng.selSetLoadAction, s3dLoadClear)
	objc.Send[struct{}](mda, eng.selSetClearDepth, float64(1))
	objc.Send[struct{}](mda, eng.selSetStoreAction, s3dStoreDontCare)

	if enc := objc.Send[objc.ID](cb, eng.selRenderEnc, mp); enc != 0 {
		objc.Send[struct{}](enc, eng.selSetVertBytes, unsafe.Pointer(&frameU), unsafe.Sizeof(frameU), uintptr(1))
		objc.Send[struct{}](enc, eng.selSetFragBytes, unsafe.Pointer(&frameU), unsafe.Sizeof(frameU), uintptr(1))
		objc.Send[struct{}](enc, eng.selSetFragBytes, unsafe.Pointer(&lightsU[0]), uintptr(len(lightsU))*unsafe.Sizeof(lightsU[0]), uintptr(4))
		objc.Send[struct{}](enc, eng.selSetFragTex, envTex, uintptr(0))
		objc.Send[struct{}](enc, eng.selSetFragTex, shadowTex, uintptr(6))
		objc.Send[struct{}](enc, eng.selSetFragSmp, eng.linearClamp, uintptr(0))
		objc.Send[struct{}](enc, eng.selSetFragSmp, eng.trilinear, uintptr(1))
		objc.Send[struct{}](enc, eng.selSetFragSmp, eng.shadowSampler, uintptr(2))

		var lastPipe, lastDepth objc.ID
		emit := func(it s3dPreparedDraw, side int) {
			d := &spec.Draws[it.drawIdx]
			world := s3dMat4(d.World)
			mv := s3dMat4Mul(camView, world)
			var prog, blend uint8
			dTest, dWrite := true, true
			var mapTex, normTex, roughTex, metalTex, emisTex objc.ID = eng.blankTex, eng.blankTex, eng.blankTex, eng.blankTex, eng.blankTex
			var hasMap, hasNorm, hasRough, hasMetal, hasEmisMap bool
			if d.Kind == "sky" {
				prog, blend, dWrite = 7, 0, false
			} else if d.Kind == "dust" {
				prog, blend, dWrite = 8, 2, false
			} else {
				mat := d.Mat
				if mat == nil {
					return
				}
				dTest, dWrite = mat.DepthTest, mat.DepthWrite
				isShadow := mat.Kind == "shadow" || mat.ShadowCatcher
				if isShadow {
					blend, dWrite = 1, false
				} else if mat.Blending == "additive" {
					blend = 2
				} else if mat.Transparent {
					blend = 1
				}
				mapTex, hasMap = resolveSRGB(mat.MapID)
				normTex, hasNorm = resolveLin(mat.NormalMapID)
				roughTex, hasRough = resolveLin(mat.RoughnessMapID)
				metalTex, hasMetal = resolveLin(mat.MetalnessMapID)
				emisTex, hasEmisMap = resolveSRGB(mat.EmissiveMapID)
				if d.Kind == "sprite" {
					prog = 6
				} else if it.instCount > 0 {
					if mat.Kind == "physical" {
						prog = 4
					} else {
						prog = 5
					}
				} else if isShadow {
					prog = 3
				} else if mat.Kind == "physical" {
					emx, emy, emz := mat.EmissiveRGB[0]*mat.EmissiveIntensity, mat.EmissiveRGB[1]*mat.EmissiveIntensity, mat.EmissiveRGB[2]*mat.EmissiveIntensity
					if hasMap || hasNorm || hasRough || hasMetal || hasEmisMap || emx != 0 || emy != 0 || emz != 0 || (shadowActive && d.ReceiveShadow) {
						prog = 1
					} else {
						prog = 0
					}
				} else {
					prog = 2
				}
			}
			pso, perr := eng.pipeline(prog, s3dPFRGBA16Float, 4, true, blend)
			if perr != nil {
				return
			}
			if pso != lastPipe {
				objc.Send[struct{}](enc, eng.selSetRenderPipe, pso)
				lastPipe = pso
			}
			dsIdx := 0
			if dTest {
				dsIdx |= 1
			}
			if dWrite {
				dsIdx |= 2
			}
			if dso := eng.depthStates[dsIdx]; dso != lastDepth {
				objc.Send[struct{}](enc, eng.selSetDepthState, dso)
				lastDepth = dso
			}
			cm := s3dCullBack
			if side == 2 || d.Kind == "sprite" || d.Kind == "dust" {
				cm = s3dCullNone
			}
			objc.Send[struct{}](enc, eng.selSetCullMode, cm)
			flip := side == 1
			if d.Kind == "mesh" && s3dMat4Det(world) < 0 {
				flip = !flip
			}
			wf := s3dWindCCW
			if flip {
				wf = s3dWindCW
			}
			objc.Send[struct{}](enc, eng.selSetFrontWinding, wf)

			var fl [4]float32
			if side == 1 {
				fl[0] = 1
			}
			if side == 2 {
				fl[1] = 1
			}
			if d.ReceiveShadow {
				fl[2] = 1
			}
			if it.hasInstC {
				fl[3] = 1
			}
			du := s3dDrawU{Model: s3dMat4F32(world), ModelView: s3dMat4F32(mv), NormalMatrix: s3dNormalMatrix(mv), Flags: fl}
			objc.Send[struct{}](enc, eng.selSetVertBytes, unsafe.Pointer(&du), unsafe.Sizeof(du), uintptr(2))
			objc.Send[struct{}](enc, eng.selSetFragBytes, unsafe.Pointer(&du), unsafe.Sizeof(du), uintptr(2))

			switch d.Kind {
			case "sky":
				s := d.Sky
				su := s3dSkyU{
					Top:       [4]float32{float32(s.TopRGB[0]), float32(s.TopRGB[1]), float32(s.TopRGB[2]), 0},
					Mid:       [4]float32{float32(s.MidRGB[0]), float32(s.MidRGB[1]), float32(s.MidRGB[2]), 0},
					Bottom:    [4]float32{float32(s.BotRGB[0]), float32(s.BotRGB[1]), float32(s.BotRGB[2]), 0},
					GlowDir:   [4]float32{float32(s.GlowDir[0]), float32(s.GlowDir[1]), float32(s.GlowDir[2]), 0},
					GlowColor: [4]float32{float32(s.GlowRGB[0]), float32(s.GlowRGB[1]), float32(s.GlowRGB[2]), 0},
					Params:    [4]float32{float32(s.Glow), float32(s.Stars), 0, 0},
				}
				objc.Send[struct{}](enc, eng.selSetFragBytes, unsafe.Pointer(&su), unsafe.Sizeof(su), uintptr(3))
			case "dust":
				pr := d.Dust.PixelRatio
				if longE := max(w, h); longE < 1920 {
					pr *= float64(longE) / 1920.0
				}
				du2 := s3dDustU{
					Color:  [4]float32{float32(d.Dust.ColorRGB[0]), float32(d.Dust.ColorRGB[1]), float32(d.Dust.ColorRGB[2]), float32(d.Dust.Alpha)},
					Params: [4]float32{float32(pr), 0, 0, 0},
				}
				objc.Send[struct{}](enc, eng.selSetVertBytes, unsafe.Pointer(&du2), unsafe.Sizeof(du2), uintptr(3))
				objc.Send[struct{}](enc, eng.selSetFragBytes, unsafe.Pointer(&du2), unsafe.Sizeof(du2), uintptr(3))
			default:
				m := d.Mat
				b2f := func(v bool) float32 {
					if v {
						return 1
					}
					return 0
				}
				em := [3]float32{float32(m.EmissiveRGB[0] * m.EmissiveIntensity), float32(m.EmissiveRGB[1] * m.EmissiveIntensity), float32(m.EmissiveRGB[2] * m.EmissiveIntensity)}
				mu := s3dMaterialU{
					Color:    [4]float32{float32(m.ColorRGB[0]), float32(m.ColorRGB[1]), float32(m.ColorRGB[2]), float32(m.Opacity)},
					PBR:      [4]float32{float32(m.Roughness), float32(m.Metalness), float32(m.Clearcoat), float32(m.ClearcoatRoughness)},
					Sheen:    [4]float32{float32(m.SheenRGB[0] * m.Sheen), float32(m.SheenRGB[1] * m.Sheen), float32(m.SheenRGB[2] * m.Sheen), float32(m.SheenRoughness)},
					Extra:    [4]float32{float32(m.Anisotropy), float32(m.AlphaTest), b2f(hasMap), b2f(blend == 0 && !m.Transparent)},
					Features: [4]float32{b2f(m.Clearcoat > 0), b2f(m.Sheen > 0), b2f(m.Anisotropy > 0), 0},
					Emissive: [4]float32{em[0], em[1], em[2], b2f(em[0] != 0 || em[1] != 0 || em[2] != 0)},
					Maps:     [4]float32{b2f(hasNorm), b2f(hasRough), b2f(hasMetal), b2f(hasEmisMap)},
				}
				objc.Send[struct{}](enc, eng.selSetFragBytes, unsafe.Pointer(&mu), unsafe.Sizeof(mu), uintptr(3))
				objc.Send[struct{}](enc, eng.selSetFragTex, mapTex, uintptr(1))
				objc.Send[struct{}](enc, eng.selSetFragTex, normTex, uintptr(2))
				objc.Send[struct{}](enc, eng.selSetFragTex, roughTex, uintptr(3))
				objc.Send[struct{}](enc, eng.selSetFragTex, metalTex, uintptr(4))
				objc.Send[struct{}](enc, eng.selSetFragTex, emisTex, uintptr(5))
			}

			objc.Send[struct{}](enc, eng.selSetVertBuf, it.mesh.posBuf, uintptr(0), uintptr(10))
			objc.Send[struct{}](enc, eng.selSetVertBuf, it.mesh.normBuf, uintptr(0), uintptr(11))
			objc.Send[struct{}](enc, eng.selSetVertBuf, it.mesh.uvBuf, uintptr(0), uintptr(12))
			prim := s3dPrimTriangle
			if d.Kind == "dust" {
				prim = s3dPrimPoint
			}
			if it.instCount > 0 {
				objc.Send[struct{}](enc, eng.selSetVertBuf, it.instTr, uintptr(0), uintptr(13))
				objc.Send[struct{}](enc, eng.selSetVertBuf, it.instCol, uintptr(0), uintptr(14))
				if it.mesh.hasIndex {
					objc.Send[struct{}](enc, eng.selDrawIdxInst, prim, uintptr(it.mesh.elemCnt), s3dIndexUInt32, it.mesh.idxBuf, uintptr(0), uintptr(it.instCount))
				} else {
					objc.Send[struct{}](enc, eng.selDrawPrimInst, prim, uintptr(0), uintptr(it.mesh.elemCnt), uintptr(it.instCount))
				}
			} else if it.mesh.hasIndex {
				objc.Send[struct{}](enc, eng.selDrawIdx, prim, uintptr(it.mesh.elemCnt), s3dIndexUInt32, it.mesh.idxBuf, uintptr(0))
			} else {
				objc.Send[struct{}](enc, eng.selDrawPrim, prim, uintptr(0), uintptr(it.mesh.elemCnt))
			}
		}

		for _, it := range opaque {
			emit(it, it.side)
		}
		for _, it := range transparent {
			if it.side == 2 && spec.Draws[it.drawIdx].Kind == "mesh" {
				emit(it, 1)
				emit(it, 0)
			} else {
				emit(it, it.side)
			}
		}
		objc.Send[struct{}](enc, eng.selEndEncoding)
	}

	// 3. Optional UnrealBloomPass.
	if spec.Bloom.Strength > 0 {
		radii := [5]int{3, 5, 7, 9, 11}
		rx := max(1, int(math.Round(float64(w)/2.0)))
		ry := max(1, int(math.Round(float64(h)/2.0)))
		if tgts.bright == 0 {
			tgts.bright = eng.makeTex(s3dPFRGBA16Float, rx, ry, 1, false, s3dUsageRenderTgt|s3dUsageShaderRead, s3dStoragePrivate)
			mx, my := rx, ry
			for i := range 5 {
				tgts.bloomH[i] = eng.makeTex(s3dPFRGBA16Float, mx, my, 1, false, s3dUsageRenderTgt|s3dUsageShaderRead, s3dStoragePrivate)
				tgts.bloomV[i] = eng.makeTex(s3dPFRGBA16Float, mx, my, 1, false, s3dUsageRenderTgt|s3dUsageShaderRead, s3dStoragePrivate)
				mx = max(1, int(math.Round(float64(mx)/2.0)))
				my = max(1, int(math.Round(float64(my)/2.0)))
			}
		}
		hp := [4]float32{float32(spec.Bloom.Threshold), 0.01, 0, 0}
		_ = eng.quadPass(cb, tgts.bright, s3dPFRGBA16Float, 11, []objc.ID{tgts.read}, 0, false, unsafe.Pointer(&hp[0]), 16)
		inp := tgts.bright
		mx, my := rx, ry
		for i, rad := range radii {
			var wt [12]float32
			rf := float64(rad)
			for k := range rad {
				x := float64(k)
				wt[k] = float32(0.39894 * math.Exp(-0.5*x*x/(rf*rf)) / rf)
			}
			invW, invH := float32(1.0/float64(mx)), float32(1.0/float64(my))
			if longE := max(w, h); longE < 1920 {
				sc := float32(float64(longE) / 1920.0)
				invW *= sc
				invH *= sc
			}
			hb := s3dBloomBlurU{
				DirSize: [4]float32{1, 0, invW, invH}, Radius: [4]float32{float32(rad), 0, 0, 0},
				C0: [4]float32{wt[0], wt[1], wt[2], wt[3]}, C1: [4]float32{wt[4], wt[5], wt[6], wt[7]}, C2: [4]float32{wt[8], wt[9], wt[10], wt[11]},
			}
			vb := hb
			vb.DirSize = [4]float32{0, 1, invW, invH}
			_ = eng.quadPass(cb, tgts.bloomH[i], s3dPFRGBA16Float, 12, []objc.ID{inp}, 0, false, unsafe.Pointer(&hb), unsafe.Sizeof(hb))
			_ = eng.quadPass(cb, tgts.bloomV[i], s3dPFRGBA16Float, 12, []objc.ID{tgts.bloomH[i]}, 0, false, unsafe.Pointer(&vb), unsafe.Sizeof(vb))
			inp = tgts.bloomV[i]
			mx = max(1, int(math.Round(float64(mx)/2.0)))
			my = max(1, int(math.Round(float64(my)/2.0)))
		}
		cu := [4]float32{float32(spec.Bloom.Strength), float32(spec.Bloom.Radius), 0, 0}
		_ = eng.quadPass(cb, tgts.bloomH[0], s3dPFRGBA16Float, 13, tgts.bloomV[:], 0, false, unsafe.Pointer(&cu[0]), 16)
		_ = eng.quadPass(cb, tgts.read, s3dPFRGBA16Float, 14, []objc.ID{tgts.bloomH[0]}, 2, true, nil, 0)
	}

	// 4. Output + Grade pass.
	tone := float32(0)
	if spec.NeutralTone {
		tone = 1
	}
	exposure := float32(spec.Exposure)
	if exposure == 0 {
		exposure = 1
	}
	tint := spec.Grade.Tint
	if tint[0] == 0 && tint[1] == 0 && tint[2] == 0 {
		tint = [3]float64{1, 1, 1}
	}
	og := s3dOutputGradeU{
		Output: [4]float32{tone, exposure, 0, 0},
		A:      [4]float32{float32(spec.Grade.Aberration), float32(spec.Grade.Vignette), float32(spec.Grade.Grain), float32(spec.Grade.Fade)},
		Tint:   [4]float32{float32(tint[0]), float32(tint[1]), float32(tint[2]), 0},
		Fade:   [4]float32{float32(spec.Grade.FadeColor[0]), float32(spec.Grade.FadeColor[1]), float32(spec.Grade.FadeColor[2]), 0},
		B:      [4]float32{float32(aspect), float32(spec.Time), 0, 0},
	}
	if spec.Grade.Aberration == 0 {
		prog := uint8(19)
		if spec.Transparent {
			prog = 20
		}
		_ = eng.quadPass(cb, tgts.output, s3dPFRGBA8Unorm, prog, []objc.ID{tgts.read}, 0, false, unsafe.Pointer(&og), unsafe.Sizeof(og))
	} else {
		if tgts.written == 0 {
			tgts.written = eng.makeTex(s3dPFRGBA16Float, w, h, 1, false, s3dUsageRenderTgt|s3dUsageShaderRead, s3dStoragePrivate)
		}
		outP, grP := uint8(15), uint8(17)
		if spec.Transparent {
			outP, grP = 16, 18
		}
		_ = eng.quadPass(cb, tgts.written, s3dPFRGBA16Float, outP, []objc.ID{tgts.read}, 0, false, unsafe.Pointer(&og.Output[0]), 16)
		_ = eng.quadPass(cb, tgts.output, s3dPFRGBA8Unorm, grP, []objc.ID{tgts.written}, 0, false, unsafe.Pointer(&og.A[0]), 64)
	}

	objc.Send[struct{}](cb, eng.selCommit)
	objc.Send[struct{}](cb, eng.selWaitCompleted)

	// Readback BGRA8 -> RGBA8 image.RGBA.
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	objc.Send[struct{}](tgts.output, eng.selGetBytes, unsafe.Pointer(&img.Pix[0]), uintptr(w*4), s3dMTLRegion{Size: s3dMTLSize{uintptr(w), uintptr(h), 1}}, uintptr(0))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
	}
	return ui.NewBitmap(img)
}
