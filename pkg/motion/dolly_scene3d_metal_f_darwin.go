//go:build darwin && !ios

package motion

import (
	"math"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

// --- PMREM Environment Baker (exact match to Three.js r180 RoomEnvironment / Dolly presets) ---

type s3dEnvDraw struct {
	world s3dMat4
	color [3]float32
	back  bool
	basic bool
}

func s3dEnvBoxMat(p [3]float64, ry float64, s [3]float64) s3dMat4 {
	c, sn := math.Cos(ry), math.Sin(ry)
	return s3dMat4{
		c * s[0], 0, -sn * s[0], 0,
		0, s[1], 0, 0,
		sn * s[2], 0, c * s[2], 0,
		p[0], p[1], p[2], 1,
	}
}

func s3dEnvPresetScene(preset int) ([]s3dEnvDraw, []DollyLight3D) {
	var draws []s3dEnvDraw
	switch preset {
	case 1: // studio
		draws = append(draws, s3dEnvDraw{s3dEnvBoxMat([3]float64{0, 0, 0}, 0, [3]float64{32, 26, 32}), [3]float32{0.12, 0.12, 0.14}, true, false})
		panels := []struct {
			c    [3]float32
			p, s [3]float64
		}{
			{[3]float32{48, 49, 52}, [3]float64{0, 12.5, 0}, [3]float64{14, 0.15, 7}},
			{[3]float32{22, 23, 25}, [3]float64{0, 9, 13}, [3]float64{10, 4, 0.15}},
			{[3]float32{16, 26, 48}, [3]float64{14.5, 4, 2}, [3]float64{0.15, 9, 8}},
			{[3]float32{44, 30, 16}, [3]float64{-14.5, 4, -2}, [3]float64{0.15, 9, 8}},
		}
		for _, pn := range panels {
			draws = append(draws, s3dEnvDraw{s3dEnvBoxMat(pn.p, 0, pn.s), pn.c, false, true})
		}
		return draws, []DollyLight3D{{Kind: "point", Pos: [3]float64{0, 11, 2}, ColorRGB: [3]float64{320, 325, 340}, Intensity: 1, Distance: 34, Decay: 2}}
	case 2: // obsidian
		draws = append(draws, s3dEnvDraw{s3dEnvBoxMat([3]float64{0, 0, 0}, 0, [3]float64{32, 26, 32}), [3]float32{0.015, 0.015, 0.022}, true, false})
		panels := []struct {
			c    [3]float32
			p, s [3]float64
		}{
			{[3]float32{24, 26, 36}, [3]float64{0, 12.5, -1}, [3]float64{10, 0.12, 2.2}},
			{[3]float32{26, 12, 54}, [3]float64{-14.5, 5, 3}, [3]float64{0.15, 10, 7}},
			{[3]float32{10, 26, 46}, [3]float64{14.5, 4, -3}, [3]float64{0.15, 8, 7}},
			{[3]float32{14, 8, 30}, [3]float64{0, 9, -14.5}, [3]float64{12, 2.5, 0.15}},
		}
		for _, pn := range panels {
			draws = append(draws, s3dEnvDraw{s3dEnvBoxMat(pn.p, 0, pn.s), pn.c, false, true})
		}
		return draws, []DollyLight3D{{Kind: "point", Pos: [3]float64{0, 10, 0}, ColorRGB: [3]float64{60, 58, 85}, Intensity: 1, Distance: 32, Decay: 2}}
	case 3: // sunset
		draws = append(draws, s3dEnvDraw{s3dEnvBoxMat([3]float64{0, 0, 0}, 0, [3]float64{34, 28, 34}), [3]float32{0.14, 0.11, 0.16}, true, false})
		panels := []struct {
			c    [3]float32
			p, s [3]float64
		}{
			{[3]float32{95, 46, 12}, [3]float64{14.5, 4.5, 6}, [3]float64{0.15, 5.5, 6.5}},
			{[3]float32{36, 17, 6}, [3]float64{10, 1.5, 13.5}, [3]float64{14, 4, 0.15}},
			{[3]float32{10, 16, 36}, [3]float64{0, 13.5, 0}, [3]float64{22, 0.15, 22}},
			{[3]float32{10, 15, 34}, [3]float64{-14.5, 7, -5}, [3]float64{0.15, 10, 12}},
		}
		for _, pn := range panels {
			draws = append(draws, s3dEnvDraw{s3dEnvBoxMat(pn.p, 0, pn.s), pn.c, false, true})
		}
		return draws, []DollyLight3D{{Kind: "point", Pos: [3]float64{8, 8, 5}, ColorRGB: [3]float64{520, 290, 110}, Intensity: 1, Distance: 38, Decay: 2}}
	default: // room
		draws = append(draws, s3dEnvDraw{s3dEnvBoxMat([3]float64{-0.757, 13.219, 0.717}, 0, [3]float64{31.713, 28.305, 28.591}), [3]float32{1, 1, 1}, true, false})
		boxes := []struct {
			p  [3]float64
			ry float64
			s  [3]float64
		}{
			{[3]float64{-10.906, 2.009, 1.846}, -0.195, [3]float64{2.328, 7.905, 4.651}},
			{[3]float64{-5.607, -0.754, -0.758}, 0.994, [3]float64{1.970, 1.534, 3.955}},
			{[3]float64{6.167, 0.857, 7.803}, 0.561, [3]float64{3.927, 6.285, 3.687}},
			{[3]float64{-2.017, 0.018, 6.124}, 0.333, [3]float64{2.002, 4.566, 2.064}},
			{[3]float64{2.291, -0.756, -2.621}, -0.286, [3]float64{1.546, 1.552, 1.496}},
			{[3]float64{-2.193, -0.369, -5.547}, 0.516, [3]float64{3.875, 3.487, 2.986}},
		}
		for _, b := range boxes {
			draws = append(draws, s3dEnvDraw{s3dEnvBoxMat(b.p, b.ry, b.s), [3]float32{1, 1, 1}, false, false})
		}
		panels := []struct {
			v    float32
			p, s [3]float64
		}{
			{50, [3]float64{-16.116, 14.37, 8.208}, [3]float64{0.1, 2.428, 2.739}},
			{50, [3]float64{-16.109, 18.021, -8.207}, [3]float64{0.1, 2.425, 2.751}},
			{17, [3]float64{14.904, 12.198, -1.832}, [3]float64{0.15, 4.265, 6.331}},
			{43, [3]float64{-0.462, 8.89, 14.520}, [3]float64{4.38, 5.441, 0.088}},
			{20, [3]float64{3.235, 11.486, -12.541}, [3]float64{2.5, 2.0, 0.1}},
			{100, [3]float64{0, 20, 0}, [3]float64{1, 0.1, 1}},
		}
		for _, pn := range panels {
			draws = append(draws, s3dEnvDraw{s3dEnvBoxMat(pn.p, 0, pn.s), [3]float32{pn.v, pn.v, pn.v}, false, true})
		}
		return draws, []DollyLight3D{{Kind: "point", Pos: [3]float64{0.418, 16.199, 0.300}, ColorRGB: [3]float64{900, 900, 900}, Intensity: 1, Distance: 28, Decay: 2}}
	}
}

func (e *s3dMetalEngine) getEnvironment(preset int, sigma float64) objc.ID {
	key := s3dEnvKey{preset: preset, sigma: math.Float64bits(sigma)}
	if tex, ok := e.envs[key]; ok {
		return tex
	}
	const cubeSize, lodMax, lodMin = 256, 8, 4
	const atlasW, atlasH = 768, 1024
	clearP, err1 := e.computePipe("clearAtlas")
	faceP, err2 := e.computePipe("pmremFace")
	blurP, err3 := e.computePipe("pmremBlur")
	physP, err4 := e.pipeline(0, s3dPFRGBA16Float, 1, true, 0)
	basicP, err5 := e.pipeline(2, s3dPFRGBA16Float, 1, true, 0)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil {
		return e.blankTex
	}
	a := e.makeTex(s3dPFRGBA16Float, atlasW, atlasH, 1, false, s3dUsageShaderRead|s3dUsageShaderWrite, s3dStoragePrivate)
	b := e.makeTex(s3dPFRGBA16Float, atlasW, atlasH, 1, false, s3dUsageShaderRead|s3dUsageShaderWrite, s3dStoragePrivate)
	defer objc.Send[struct{}](b, e.selRelease)
	face := e.makeTex(s3dPFRGBA16Float, cubeSize, cubeSize, 1, false, s3dUsageRenderTgt|s3dUsageShaderRead, s3dStoragePrivate)
	defer objc.Send[struct{}](face, e.selRelease)
	depth := e.makeTex(s3dPFDepth32Float, cubeSize, cubeSize, 1, false, s3dUsageRenderTgt, s3dStoragePrivate)
	defer objc.Send[struct{}](depth, e.selRelease)
	boxMesh := e.uploadMesh(s3dBox(1, 1, 1))
	defer e.releaseMesh(boxMesh)

	dispatch := func(cb, pipe objc.ID, texs []objc.ID, w, h int, bytes unsafe.Pointer, blen int, useSmp bool) {
		ce := objc.Send[objc.ID](cb, e.selComputeEnc)
		if ce == 0 {
			return
		}
		objc.Send[struct{}](ce, e.selSetComputePipe, pipe)
		for i, t := range texs {
			objc.Send[struct{}](ce, e.selSetCompTex, t, uintptr(i))
		}
		if bytes != nil && blen > 0 {
			objc.Send[struct{}](ce, e.selSetCompBytes, bytes, uintptr(blen), uintptr(0))
		}
		if useSmp {
			objc.Send[struct{}](ce, e.selSetCompSmp, e.linearClamp, uintptr(0))
		}
		objc.Send[struct{}](ce, e.selDispatchTG, s3dMTLSize{uintptr((w + 15) / 16), uintptr((h + 15) / 16), 1}, s3dMTLSize{16, 16, 1})
		objc.Send[struct{}](ce, e.selEndEncoding)
	}
	runSync := func(fn func(cb objc.ID)) {
		cb := objc.Send[objc.ID](e.queue, e.selCmdBuffer)
		fn(cb)
		objc.Send[struct{}](cb, e.selCommit)
		objc.Send[struct{}](cb, e.selWaitCompleted)
	}
	runSync(func(cb objc.ID) {
		dispatch(cb, clearP, []objc.ID{a}, atlasW, atlasH, nil, 0, false)
		dispatch(cb, clearP, []objc.ID{b}, atlasW, atlasH, nil, 0, false)
	})

	envDraws, envLights := s3dEnvPresetScene(preset)
	projGL := s3dPerspective(90, 1, 0.1, 100)
	projM := s3dMat4F32(s3dProjMetal(projGL))
	bases := [6][3][3]float64{
		{{0, 0, 1}, {0, 1, 0}, {1, 0, 0}},
		{{-1, 0, 0}, {0, 0, -1}, {0, 1, 0}},
		{{-1, 0, 0}, {0, 1, 0}, {0, 0, 1}},
		{{0, 0, -1}, {0, 1, 0}, {-1, 0, 0}},
		{{-1, 0, 0}, {0, 0, 1}, {0, -1, 0}},
		{{1, 0, 0}, {0, 1, 0}, {0, 0, -1}},
	}
	for f := range 6 {
		r, u, fwd := bases[f][0], bases[f][1], bases[f][2]
		world := s3dMat4{r[0], r[1], r[2], 0, u[0], u[1], u[2], 0, -fwd[0], -fwd[1], -fwd[2], 0, 0, 0, 0, 1}
		view := s3dMat4Invert(world)
		fu := s3dFrameU{
			View: s3dMat4F32(view), Proj: projM,
			Lights: [4]float32{float32(len(envLights)), -1, 0, 0},
			ShadowMatrix: s3dMat4F32(s3dMat4Identity()),
		}
		lbuf := make([]s3dLightU, max(1, len(envLights)))
		for i, lt := range envLights {
			vp := s3dMat4Apply4(view, [4]float64{lt.Pos[0], lt.Pos[1], lt.Pos[2], 1})
			lbuf[i] = s3dLightU{
				Color:  [4]float32{float32(lt.ColorRGB[0]), float32(lt.ColorRGB[1]), float32(lt.ColorRGB[2]), 2},
				Vec:    [4]float32{float32(vp[0]), float32(vp[1]), float32(vp[2]), 0},
				Params: [4]float32{float32(lt.Distance), float32(lt.Decay), 0, 0},
			}
		}
		runSync(func(cb objc.ID) {
			rp := objc.Send[objc.ID](objc.ID(e.clsRenderPass), e.selRenderPassDesc)
			att0 := objc.Send[objc.ID](objc.Send[objc.ID](rp, e.selColorAtts), e.selObjAtIdx, uintptr(0))
			objc.Send[struct{}](att0, e.selSetTexture, face)
			objc.Send[struct{}](att0, e.selSetLoadAction, s3dLoadClear)
			objc.Send[struct{}](att0, e.selSetClearColor, s3dMTLClearColor{0, 0, 0, 1})
			objc.Send[struct{}](att0, e.selSetStoreAction, s3dStoreStore)
			da := objc.Send[objc.ID](rp, e.selDepthAtt)
			objc.Send[struct{}](da, e.selSetTexture, depth)
			objc.Send[struct{}](da, e.selSetLoadAction, s3dLoadClear)
			objc.Send[struct{}](da, e.selSetClearDepth, float64(1))
			objc.Send[struct{}](da, e.selSetStoreAction, s3dStoreDontCare)
			if enc := objc.Send[objc.ID](cb, e.selRenderEnc, rp); enc != 0 {
				objc.Send[struct{}](enc, e.selSetVertBytes, unsafe.Pointer(&fu), unsafe.Sizeof(fu), uintptr(1))
				objc.Send[struct{}](enc, e.selSetFragBytes, unsafe.Pointer(&fu), unsafe.Sizeof(fu), uintptr(1))
				objc.Send[struct{}](enc, e.selSetFragBytes, unsafe.Pointer(&lbuf[0]), uintptr(len(lbuf))*unsafe.Sizeof(lbuf[0]), uintptr(4))
				objc.Send[struct{}](enc, e.selSetFragTex, e.blankTex, uintptr(0))
				objc.Send[struct{}](enc, e.selSetFragTex, e.blankTex, uintptr(1))
				objc.Send[struct{}](enc, e.selSetFragSmp, e.linearClamp, uintptr(0))
				objc.Send[struct{}](enc, e.selSetFragSmp, e.trilinear, uintptr(1))
				objc.Send[struct{}](enc, e.selSetDepthState, e.depthStates[3])
				objc.Send[struct{}](enc, e.selSetCullMode, s3dCullBack)
				objc.Send[struct{}](enc, e.selSetVertBuf, boxMesh.posBuf, uintptr(0), uintptr(10))
				objc.Send[struct{}](enc, e.selSetVertBuf, boxMesh.normBuf, uintptr(0), uintptr(11))
				objc.Send[struct{}](enc, e.selSetVertBuf, boxMesh.uvBuf, uintptr(0), uintptr(12))
				for _, dr := range envDraws {
					if dr.basic {
						objc.Send[struct{}](enc, e.selSetRenderPipe, basicP)
					} else {
						objc.Send[struct{}](enc, e.selSetRenderPipe, physP)
					}
					wf := s3dWindCCW
					flip := float32(0)
					if dr.back {
						wf = s3dWindCW
						flip = 1
					}
					objc.Send[struct{}](enc, e.selSetFrontWinding, wf)
					mv := s3dMat4Mul(view, dr.world)
					du := s3dDrawU{Model: s3dMat4F32(dr.world), ModelView: s3dMat4F32(mv), NormalMatrix: s3dNormalMatrix(mv), Flags: [4]float32{flip, 0, 0, 0}}
					mu := s3dMaterialU{Color: [4]float32{dr.color[0], dr.color[1], dr.color[2], 1}, PBR: [4]float32{1, 0, 0, 0}, Extra: [4]float32{0, 0, 0, 1}}
					objc.Send[struct{}](enc, e.selSetVertBytes, unsafe.Pointer(&du), unsafe.Sizeof(du), uintptr(2))
					objc.Send[struct{}](enc, e.selSetFragBytes, unsafe.Pointer(&du), unsafe.Sizeof(du), uintptr(2))
					objc.Send[struct{}](enc, e.selSetFragBytes, unsafe.Pointer(&mu), unsafe.Sizeof(mu), uintptr(3))
					objc.Send[struct{}](enc, e.selDrawIdx, s3dPrimTriangle, uintptr(boxMesh.elemCnt), s3dIndexUInt32, boxMesh.idxBuf, uintptr(0))
				}
				objc.Send[struct{}](enc, e.selEndEncoding)
			}
			place := [2]uint32{uint32((f % 3) * cubeSize), 0}
			if f > 2 {
				place[1] = cubeSize
			}
			dispatch(cb, faceP, []objc.ID{face, a}, cubeSize, cubeSize, unsafe.Pointer(&place[0]), 8, false)
		})
	}

	extraSigmas := []float64{0.125, 0.215, 0.35, 0.446, 0.526, 0.582}
	total := lodMax - lodMin + 1 + len(extraSigmas)
	sizes := make([]int, total)
	sigmas := make([]float64, total)
	lod := lodMax
	for i := range total {
		sz := 1 << lod
		sizes[i] = sz
		s := 1.0 / float64(sz)
		if i > lodMax-lodMin {
			s = extraSigmas[i-lodMax+lodMin-1]
		} else if i == 0 {
			s = 0
		}
		sigmas[i] = s
		if lod > lodMin {
			lod--
		}
	}
	pole := [3]float64{0, 1, 0}
	halfBlur := func(src, dst objc.ID, lodIn, lodOut int, sig float64, lat bool) {
		pixels := float64(sizes[lodIn] - 1)
		radPerPx := math.Pi / (2 * pixels)
		sigPx := sig / radPerPx
		samples := min(1+int(math.Floor(3*sigPx)), 20)
		var weights [20]float64
		sum := 0.0
		for i := range 20 {
			x := float64(i) / sigPx
			w := math.Exp(-x * x / 2)
			weights[i] = w
			if i == 0 {
				sum += w
			} else if i < samples {
				sum += 2 * w
			}
		}
		outSz := sizes[lodOut]
		xOff := 0
		if lodOut > lodMax-lodMin {
			xOff = 3 * outSz * (lodOut - lodMax + lodMin)
		}
		yOff := 4 * (cubeSize - outSz)
		var u [32]float32
		u[0], u[1], u[2] = float32(xOff), float32(yOff), float32(outSz)
		u[4] = float32(samples)
		if lat {
			u[5] = 1
		}
		u[6] = float32(radPerPx)
		u[7] = float32(lodMax - lodIn)
		u[8], u[9], u[10] = float32(pole[0]), float32(pole[1]), float32(pole[2])
		for i := range 20 {
			u[12+i] = float32(weights[i] / sum)
		}
		runSync(func(cb objc.ID) {
			dispatch(cb, blurP, []objc.ID{src, dst}, 3*outSz, 2*outSz, unsafe.Pointer(&u[0]), 128, true)
		})
	}
	if sigma > 0 {
		halfBlur(a, b, 0, 0, sigma, true)
		halfBlur(b, a, 0, 0, sigma, false)
	}
	phi := (1 + math.Sqrt(5)) / 2
	invPhi := 1 / phi
	axes := [][3]float64{
		{-phi, invPhi, 0}, {phi, invPhi, 0}, {-invPhi, 0, phi}, {invPhi, 0, phi},
		{0, phi, -invPhi}, {0, phi, invPhi}, {-1, 1, -1}, {1, 1, -1}, {-1, 1, 1}, {1, 1, 1},
	}
	for i := 1; i < total; i++ {
		s := math.Sqrt(sigmas[i]*sigmas[i] - sigmas[i-1]*sigmas[i-1])
		pole = axes[(total-i-1)%len(axes)]
		halfBlur(a, b, i-1, i, s, true)
		halfBlur(b, a, i, i, s, false)
	}
	e.envs[key] = a
	return a
}
