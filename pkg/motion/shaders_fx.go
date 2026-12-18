package motion

import (
	"fmt"
	"math"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// 9-tap hardware-bilinear separable Gaussian pass (5 texture fetches = 9 effective taps).
const gpuBlurPassKage = `package main

var Step vec2

func Fragment(dst vec4, pos vec2) vec4 {
	rs := max(rectSize(), vec2(1.0))
	sz := image0Size()
	p := (pos / rs) * sz
	o1 := Step * 1.3846153846
	o2 := Step * 3.2307692308
	c := image0Sample(p) * 0.2270270270
	c += (image0Sample(p+o1) + image0Sample(p-o1)) * 0.3162162162
	c += (image0Sample(p+o2) + image0Sample(p-o2)) * 0.0702702703
	return c
}
`

// Soft-knee bright-pass extractor for GPU bloom.
const gpuBloomExtractKage = `package main

var Threshold float

func Fragment(dst vec4, pos vec2) vec4 {
	rs := max(rectSize(), vec2(1.0))
	c := image0Sample((pos / rs) * image0Size())
	if c.a <= 0.001 {
		return vec4(0.0)
	}
	rgb := c.rgb / max(c.a, 0.001)
	lum := dot(rgb, vec3(0.2126, 0.7152, 0.0722))
	knee := max(0.08, Threshold*0.35)
	soft := clamp(lum-Threshold+knee, 0.0, 2.0*knee)
	soft = (soft * soft) / (4.0 * knee)
	contrib := max(soft, lum-Threshold) / max(lum, 0.0001)
	return vec4(c.rgb*clamp(contrib, 0.0, 1.5), c.a*clamp(contrib, 0.0, 1.0))
}
`

// Combines base image0 + blurred bloom image1 additively in premultiplied space.
const gpuBloomCombineKage = `package main

var Strength float

func Fragment(dst vec4, pos vec2) vec4 {
	rs := max(rectSize(), vec2(1.0))
	uv := pos / rs
	base := image0Sample(uv * image0Size())
	glow := image1Sample(uv * image1Size())
	outRGB := clamp(base.rgb+glow.rgb*Strength, vec3(0.0), vec3(1.0))
	outA := clamp(base.a+glow.a*Strength*0.45*(1.0-base.a), 0.0, 1.0)
	return vec4(min(outRGB, vec3(max(outA, 0.001))), outA)
}
`

// Fused single-pass GPU surface grade: paper stock tint/fiber, film grain, optical vignette, and directional sheen.
const gpuSurfaceGradeKage = `package main

var PaperTint vec3
var PaperAmt float
var GrainAmt float
var VignetteAmt float
var SheenAmt float
var SheenDir vec2

func hash12(p vec2) float {
	p3 := fract(vec3(p.xyx) * 0.1031)
	p3 += dot(p3, p3.yzx+33.33)
	return fract((p3.x + p3.y) * p3.z)
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := max(rectSize(), vec2(1.0))
	uv := pos / rs
	c := image0Sample(uv * image0Size())
	if c.a <= 0.0005 {
		return vec4(0.0)
	}
	rgb := c.rgb / c.a
	if PaperAmt > 0.0001 {
		fiber := (hash12(floor(dst.xy)) - 0.5) * PaperAmt * 2.0
		rgb = clamp(rgb*PaperTint*(1.0+fiber), vec3(0.0), vec3(1.0))
	}
	if GrainAmt > 0.0001 {
		g := (hash12(dst.xy*1.37+vec2(17.0, 31.0)) - 0.5) * GrainAmt
		rgb = clamp(rgb+vec3(g), vec3(0.0), vec3(1.0))
	}
	if SheenAmt > 0.0001 {
		centered := uv - vec2(0.5)
		band := 1.0 - smoothstep(0.0, 0.42, abs(dot(centered, SheenDir)))
		rim := smoothstep(0.28, 0.5, max(abs(centered.x), abs(centered.y)))
		rgb = clamp(rgb+vec3(SheenAmt*(band*0.65+rim*0.45)), vec3(0.0), vec3(1.0))
	}
	if VignetteAmt > 0.0001 {
		d := length((uv - vec2(0.5)) * vec2(1.41421356))
		v := clamp(1.0-VignetteAmt*d*d, 0.0, 1.0)
		rgb *= v
	}
	return vec4(rgb*c.a, c.a)
}
`

// GPU mask (alpha or luma) without backdrop read (fast direct premultiplied output).
const gpuMaskOnlyKage = `package main

var MaskMode float
var Opacity float

func Fragment(dst vec4, pos vec2) vec4 {
	rs := max(rectSize(), vec2(1.0))
	uv := pos / rs
	src := image0Sample(uv * image0Size()) * Opacity
	if MaskMode > 0.5 {
		mk := image1Sample(uv * image1Size())
		m := mk.a
		if MaskMode > 1.5 {
			lum := 0.0
			if mk.a > 0.0005 {
				lum = dot(mk.rgb/mk.a, vec3(0.2126, 0.7152, 0.0722))
			}
			m = lum * mk.a
		}
		src *= clamp(m, 0.0, 1.0)
	}
	return src
}
`

// GPU W3C blend-mode compositor reading live backdropSample(pos) + optional mask.
const gpuBlendCompositeKage = `package main

var BlendMode float
var MaskMode float
var Opacity float

func blendChan(mode float, db float, sb float) float {
	if mode < 1.5 { // 1: screen
		return db + sb - db*sb
	}
	if mode < 2.5 { // 2: multiply
		return db * sb
	}
	if mode < 3.5 { // 3: overlay
		if db <= 0.5 {
			return 2.0 * db * sb
		}
		return 1.0 - 2.0*(1.0-db)*(1.0-sb)
	}
	if mode < 4.5 { // 4: hard-light
		if sb <= 0.5 {
			return 2.0 * db * sb
		}
		return 1.0 - 2.0*(1.0-db)*(1.0-sb)
	}
	if mode < 5.5 { // 5: lighten
		return max(db, sb)
	}
	return min(db, sb) // 6: darken
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := max(rectSize(), vec2(1.0))
	uv := pos / rs
	src := image0Sample(uv * image0Size()) * Opacity
	if MaskMode > 0.5 {
		mk := image1Sample(uv * image1Size())
		m := mk.a
		if MaskMode > 1.5 {
			lum := 0.0
			if mk.a > 0.0005 {
				lum = dot(mk.rgb/mk.a, vec3(0.2126, 0.7152, 0.0722))
			}
			m = lum * mk.a
		}
		src *= clamp(m, 0.0, 1.0)
	}
	bg := backdropSample(pos)
	sa := clamp(src.a, 0.0, 1.0)
	da := clamp(bg.a, 0.0, 1.0)
	if sa <= 0.0005 && BlendMode < 7.5 {
		return vec4(0.0)
	}

	var des vec4
	if BlendMode > 6.5 && BlendMode < 7.5 {
		// 7: lighter / add
		des = vec4(clamp(src.rgb+bg.rgb, vec3(0.0), vec3(1.0)), clamp(sa+da, 0.0, 1.0))
	} else if BlendMode > 7.5 && BlendMode < 8.5 {
		// 8: source-in
		des = vec4(src.rgb*da, sa*da)
	} else if BlendMode > 8.5 {
		// 9: destination-out
		des = bg * (1.0 - sa)
	} else {
		sc := vec3(0.0)
		if sa > 0.0005 {
			sc = clamp(src.rgb/sa, vec3(0.0), vec3(1.0))
		}
		dc := vec3(0.0)
		if da > 0.0005 {
			dc = clamp(bg.rgb/da, vec3(0.0), vec3(1.0))
		}
		b := vec3(
			blendChan(BlendMode, dc.r, sc.r),
			blendChan(BlendMode, dc.g, sc.g),
			blendChan(BlendMode, dc.b, sc.b),
		)
		sada := sa * da
		des = vec4(
			clamp((1.0-da)*src.rgb+(1.0-sa)*bg.rgb+sada*b, vec3(0.0), vec3(1.0)),
			clamp(sa+da*(1.0-sa), 0.0, 1.0),
		)
	}
	if da >= 0.998 {
		return vec4(des.rgb, 1.0)
	}
	outRGB := clamp(des.rgb-bg.rgb*(1.0-des.a), vec3(0.0), vec3(1.0))
	return vec4(outRGB, des.a)
}
`

// Live Apple/visionOS optical frosted glass shader over blurred backdropSample(pos).
const gpuFrostedGlassKage = `package main

var Tint vec4
var Sheen float

func Fragment(dst vec4, pos vec2) vec4 {
	rs := max(rectSize(), vec2(1.0))
	uv := pos / rs
	bg := backdropSample(pos)
	base := bg.rgb
	if bg.a > 0.001 {
		base = bg.rgb / bg.a
	}
	glass := mix(base, Tint.rgb, clamp(Tint.a, 0.0, 1.0))
	if Sheen > 0.001 {
		diag := clamp(1.0-(uv.x*0.55+uv.y*0.85), 0.0, 1.0)
		spec := diag * diag * Sheen
		edge := smoothstep(0.42, 0.5, max(abs(uv.x-0.5), abs(uv.y-0.5))) * Sheen * 0.55
		glass = clamp(glass+vec3(spec+edge), vec3(0.0), vec3(1.0))
	}
	return vec4(glass, 1.0)
}
`

// Analytical 2.5D ray-plane homography shader for rotateX / rotateY / perspective tilted UI planes
// with integrated 3D perspective-warped frosted glass backdrop refraction.
const gpuPerspective25DKage = `package main

var Col0 vec3
var Col1 vec3
var Normal vec3
var Focal float
var PlaneSize vec2
var CardSize vec2
var CardRadius float
var HasGlass float
var GlassTint vec4
var GlassSheen float
var Opacity float
var LightGain float

func sdRoundBox(p vec2, b vec2, r float) float {
	q := abs(p) - b + vec2(r)
	return min(max(q.x, q.y), 0.0) + length(max(q, vec2(0.0))) - r
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := max(rectSize(), vec2(1.0))
	q := pos - rs*0.5
	denom := Normal.x*q.x + Normal.y*q.y + Normal.z*Focal
	if abs(denom) < 0.001 {
		return vec4(0.0)
	}
	t := (Normal.z * Focal) / denom
	if t <= 0.05 {
		return vec4(0.0)
	}
	p3 := vec3(t*q.x, t*q.y, (t-1.0)*Focal)
	uvPlane := vec2(dot(p3, Col0), dot(p3, Col1))
	half := PlaneSize * 0.5
	edgeDist := max(abs(uvPlane.x)-half.x, abs(uvPlane.y)-half.y)
	if edgeDist > 1.25 {
		return vec4(0.0)
	}
	aa := 1.0 - smoothstep(-0.75, 0.75, edgeDist)
	uv := (uvPlane + half) / max(PlaneSize, vec2(1.0))
	tex := image0Sample(uv * image0Size())
	shade := clamp(LightGain+(0.5-uv.y)*0.08*(1.0-Normal.z), 0.78, 1.24)

	var outCol vec4
	if tex.a > 0.0005 {
		rgb := clamp((tex.rgb/tex.a)*shade, vec3(0.0), vec3(1.0))
		outCol = vec4(rgb*tex.a, tex.a)
	}

	if HasGlass > 0.5 {
		cardHalf := max(CardSize*0.5, vec2(1.0))
		rad := min(CardRadius, min(cardHalf.x, cardHalf.y))
		sd := sdRoundBox(uvPlane, cardHalf, rad)
		cov := (1.0 - smoothstep(-0.75, 0.75, sd)) * Opacity
		if cov > 0.001 {
			bg := backdropSample(pos)
			base := bg.rgb
			if bg.a > 0.001 {
				base = bg.rgb / bg.a
			}
			cuv := (uvPlane + cardHalf) / max(CardSize, vec2(1.0))
			glass := mix(base, GlassTint.rgb, clamp(GlassTint.a, 0.0, 1.0))
			if GlassSheen > 0.001 {
				tiltShift := Normal.x*0.35 - Normal.y*0.35
				diag := clamp(1.0-(cuv.x*0.55+cuv.y*0.85)+tiltShift, 0.0, 1.0)
				rim := (1.0 - smoothstep(0.0, 3.0, abs(sd))) * GlassSheen * 0.65
				glass = clamp(glass+vec3(diag*diag*GlassSheen+rim), vec3(0.0), vec3(1.0))
			}
			glass = clamp(glass*shade, vec3(0.0), vec3(1.0))
			fg := outCol * Opacity
			rem := max(0.0, cov*(1.0-fg.a))
			return vec4(fg.rgb+glass*rem, clamp(fg.a+rem, 0.0, 1.0))
		}
	}

	if outCol.a <= 0.0005 {
		return vec4(0.0)
	}
	return outCol * (aa * Opacity)
}
`

type fxShaderSuite struct {
	blur         *shader.Shader
	bloomExtract *shader.Shader
	bloomCombine *shader.Shader
	grade        *shader.Shader
	maskOnly     *shader.Shader
	blendComp    *shader.Shader
	glass        *shader.Shader
	persp25D     *shader.Shader
	softRect     *shader.Shader
	directBlend  *shader.Shader
}

// Zero-FBO analytical SDF W3C blend-mode shader for solid Box/RoundRect/Circle/Ellipse fills
// and 2-point stroked capsule/box segments reading backdropSample(pos) directly.
const gpuDirectBlendShapeKage = `package main

var Color vec4
var Geom vec4
var SegAB vec4
var Params vec2

func blendChan(mode float, db float, sb float) float {
	if mode < 1.5 {
		return db + sb - db*sb
	}
	if mode < 2.5 {
		return db * sb
	}
	if mode < 3.5 {
		if db <= 0.5 {
			return 2.0 * db * sb
		}
		return 1.0 - 2.0*(1.0-db)*(1.0-sb)
	}
	if mode < 4.5 {
		if sb <= 0.5 {
			return 2.0 * db * sb
		}
		return 1.0 - 2.0*(1.0-db)*(1.0-sb)
	}
	if mode < 5.5 {
		return max(db, sb)
	}
	return min(db, sb)
}

func Fragment(dst vec4, pos vec2) vec4 {
	kind := Params.x
	blendMode := Params.y
	var dist float
	if kind < 0.5 {
		center := rectSize() * 0.5
		q := abs(pos-center) - Geom.xy + vec2(Geom.z)
		dist = min(max(q.x, q.y), 0.0) + length(max(q, vec2(0.0))) - Geom.z
	} else if kind < 1.5 {
		center := rectSize() * 0.5
		r := max(Geom.xy, vec2(0.5))
		u := (pos - center) / r
		grad := length(u / r)
		dist = (length(u) - 1.0) / max(grad, 0.0001)
	} else {
		a := SegAB.xy
		b := SegAB.zw
		ba := b - a
		pa := pos - a
		len2 := dot(ba, ba)
		if Geom.y < 0.5 || len2 < 0.0001 {
			h := clamp(dot(pa, ba)/max(len2, 0.0001), 0.0, 1.0)
			dist = length(pa-ba*h) - Geom.x
		} else {
			l := sqrt(len2)
			dir := ba / l
			nrm := vec2(-dir.y, dir.x)
			mid := (a + b) * 0.5
			rel := pos - mid
			halfL := l * 0.5
			if Geom.y > 1.5 {
				halfL += Geom.x
			}
			q := vec2(abs(dot(rel, dir))-halfL, abs(dot(rel, nrm))-Geom.x)
			dist = min(max(q.x, q.y), 0.0) + length(max(q, vec2(0.0)))
		}
	}
	cov := clamp(0.5-dist, 0.0, 1.0)
	sa := clamp(Color.a*cov, 0.0, 1.0)
	if sa <= 0.001 && blendMode < 7.5 {
		return vec4(0.0)
	}
	src := vec4(Color.rgb*sa, sa)
	bg := backdropSample(pos)
	da := clamp(bg.a, 0.0, 1.0)
	var des vec4
	if blendMode > 6.5 && blendMode < 7.5 {
		des = vec4(clamp(src.rgb+bg.rgb, vec3(0.0), vec3(1.0)), clamp(sa+da, 0.0, 1.0))
	} else if blendMode > 7.5 && blendMode < 8.5 {
		des = vec4(src.rgb*da, sa*da)
	} else if blendMode > 8.5 {
		des = bg * (1.0 - sa)
	} else {
		sc := clamp(Color.rgb, vec3(0.0), vec3(1.0))
		dc := vec3(0.0)
		if da > 0.0005 {
			dc = clamp(bg.rgb/da, vec3(0.0), vec3(1.0))
		}
		b := vec3(
			blendChan(blendMode, dc.r, sc.r),
			blendChan(blendMode, dc.g, sc.g),
			blendChan(blendMode, dc.b, sc.b),
		)
		sada := sa * da
		des = vec4(
			clamp((1.0-da)*src.rgb+(1.0-sa)*bg.rgb+sada*b, vec3(0.0), vec3(1.0)),
			clamp(sa+da*(1.0-sa), 0.0, 1.0),
		)
	}
	if da >= 0.998 {
		return vec4(des.rgb, 1.0)
	}
	outRGB := clamp(des.rgb-bg.rgb*(1.0-des.a), vec3(0.0), vec3(1.0))
	return vec4(outRGB, des.a)
}
`

// Analytical closed-form 2D Gaussian-blurred rounded rectangle / circle (Evan Wallace erf integral).
const gpuSoftRectKage = `package main

var Color vec4
var HalfSize vec2
var Params vec2

func erfApprox(x float) float {
	s := sign(x)
	a := abs(x)
	t := 1.0 + (0.278393+(0.230389+0.078108*(a*a))*a)*a
	t = t * t
	return s - s/(t*t)
}

func boxIntegralX(x, y, sigma, corner float, half vec2) float {
	d := max(0.0, abs(y)-half.y+corner)
	delta := max(0.0, corner*corner-d*d)
	curvedHalfW := half.x - corner + sqrt(delta)
	inv := 0.70710678 / max(sigma, 0.001)
	return 0.5 * (erfApprox((curvedHalfW-x)*inv) + erfApprox((curvedHalfW+x)*inv))
}

func Fragment(dst vec4, pos vec2) vec4 {
	center := rectSize() * 0.5
	p := pos - center
	sigma := max(Params.y, 0.25)
	corner := min(Params.x, min(HalfSize.x, HalfSize.y))
	low := p.y - HalfSize.y
	high := p.y + HalfSize.y
	start := clamp(-3.0*sigma, low, high)
	end := clamp(3.0*sigma, low, high)
	step := (end - start) * 0.25
	if step <= 0.0001 {
		return vec4(0.0)
	}
	y := start + step*0.5
	acc := 0.0
	for i := 0; i < 4; i++ {
		acc += boxIntegralX(p.x, p.y-y, sigma, corner, HalfSize) * exp(-(y*y)/(2.0*sigma*sigma)) * step
		y += step
	}
	mask := clamp(acc/(2.50662827*sigma), 0.0, 1.0)
	a := Color.a * mask
	return vec4(Color.rgb*a, a)
}
`

var (
	fxShadersOnce sync.Once
	fxShaders     *fxShaderSuite
	fxShadersErr  error
)

func getFXShaders() (*fxShaderSuite, error) {
	fxShadersOnce.Do(func() {
		compile := func(name, src string) (*shader.Shader, error) {
			sh, err := shader.Compile(src)
			if err != nil {
				return nil, fmt.Errorf("motion: compile %s: %w", name, err)
			}
			return sh, nil
		}
		var s fxShaderSuite
		var err error
		if s.blur, err = compile("gpuBlurPassKage", gpuBlurPassKage); err != nil {
			fxShadersErr = err
			return
		}
		if s.bloomExtract, err = compile("gpuBloomExtractKage", gpuBloomExtractKage); err != nil {
			fxShadersErr = err
			return
		}
		if s.bloomCombine, err = compile("gpuBloomCombineKage", gpuBloomCombineKage); err != nil {
			fxShadersErr = err
			return
		}
		if s.grade, err = compile("gpuSurfaceGradeKage", gpuSurfaceGradeKage); err != nil {
			fxShadersErr = err
			return
		}
		if s.maskOnly, err = compile("gpuMaskOnlyKage", gpuMaskOnlyKage); err != nil {
			fxShadersErr = err
			return
		}
		if s.blendComp, err = compile("gpuBlendCompositeKage", gpuBlendCompositeKage); err != nil {
			fxShadersErr = err
			return
		}
		if s.glass, err = compile("gpuFrostedGlassKage", gpuFrostedGlassKage); err != nil {
			fxShadersErr = err
			return
		}
		if s.persp25D, err = compile("gpuPerspective25DKage", gpuPerspective25DKage); err != nil {
			fxShadersErr = err
			return
		}
		if s.softRect, err = compile("gpuSoftRectKage", gpuSoftRectKage); err != nil {
			fxShadersErr = err
			return
		}
		if s.directBlend, err = compile("gpuDirectBlendShapeKage", gpuDirectBlendShapeKage); err != nil {
			fxShadersErr = err
			return
		}
		fxShaders = &s
	})
	return fxShaders, fxShadersErr
}

const backgroundSDFKage = `package main

var CodeMat0 vec3
var CodeMat1 vec3
var CodeMat2 vec3
var DataMat0 vec3
var DataMat1 vec3
var DataMat2 vec3
var CodeFill vec4
var CodeStroke vec4
var CodeBg vec4
var DataFill vec4
var DataStroke vec4
var DataBg vec4
var Background vec4
var BackgroundSd float
var CodeRadius float
var DataRadius float
var Order float
var Morph float
var Shape float
var Blur float
var HasBinary float
var StageSize vec2

func sdCircle(p vec2, r float) float {
	return length(p) - r
}

func sdTriangle(p vec2, r float) float {
	k := sqrt(3.0)
	p.x = abs(p.x) - r
	p.y = p.y + r/k
	if p.x+k*p.y > 0.0 {
		p = vec2(p.x-k*p.y, -k*p.x-p.y) / 2.0
	}
	p.x -= clamp(p.x, -2.0*r, 0.0)
	return -length(p) * sign(p.y)
}

func sdShape(p vec2, morph float) float {
	circle := sdCircle(p, 270.0)
	triangle := sdTriangle(p, 200.0) - 80.0
	return mix(circle, triangle, morph)
}

func mixSdfBlur(from vec4, to vec4, edge float, blur float) vec4 {
	b := max(0.001, blur)
	return mix(from, to, smoothstep(-b, b, edge))
}

func mixSdf(from vec4, to vec4, edge float) vec4 {
	return mixSdfBlur(from, to, edge, 0.5)
}

func rand2(co vec2) float {
	return fract(sin(dot(co, vec2(12.9898, 78.233))) * 43758.5453)
}

func mulMat3(c0 vec3, c1 vec3, c2 vec3, v vec3) vec2 {
	return vec2(
		c0.x*v.x+c1.x*v.y+c2.x*v.z,
		c0.y*v.x+c1.y*v.y+c2.y*v.z,
	)
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := max(rectSize(), vec2(1.0))
	uv := pos / rs
	screenPos := vec3(uv*StageSize, 1.0)
	screenUV := vec2(uv.x, 1.0-uv.y)

	dataPt := -mulMat3(DataMat0, DataMat1, DataMat2, screenPos)
	codePt := -mulMat3(CodeMat0, CodeMat1, CodeMat2, screenPos)
	dataSd := sdShape(dataPt, max(0.0, Shape))
	codeSd := sdShape(codePt, 1.0-max(0.0, -Shape))

	if Order == 0.0 {
		mixSd := mix(dataSd, codeSd, 0.5) - mix(200.0, 0.0, Morph)
		dataSd = mix(dataSd, mixSd, Morph)
		codeSd = mix(codeSd, mixSd, Morph)

		codeStrokeSd := codeSd - CodeRadius
		dataStrokeSd := dataSd - DataRadius
		shapeSd := codeSd - dataSd
		shapeStrokeSd := codeStrokeSd - dataStrokeSd

		shapeFillColor := mixSdfBlur(CodeFill, DataFill, shapeSd, Blur)
		shapeStrokeColor := mixSdfBlur(CodeStroke, DataStroke, shapeStrokeSd, Blur)
		shapeStrokeSd = codeStrokeSd - dataStrokeSd + (rand2(screenUV)-0.5)*Blur*0.05
		shapeBgColor := mixSdfBlur(CodeBg, DataBg, shapeStrokeSd, Blur)

		outColor := mixSdf(shapeFillColor, shapeStrokeColor, min(codeSd, dataSd))
		outColor = mixSdf(outColor, shapeBgColor, min(codeStrokeSd, dataStrokeSd))
		outColor = mixSdf(Background, outColor, BackgroundSd-min(codeStrokeSd, dataStrokeSd))

		if HasBinary > 0.5 {
			imgSz := image0Size()
			text := image0Sample(uv * imgSz)
			text = mixSdf(text, vec4(0.0), min(codeSd, dataSd))
			outColor = vec4(outColor.rgb*(1.0-text.a)+shapeFillColor.rgb*0.6*text.a, outColor.a)
		}
		return vec4(outColor.rgb*outColor.a, outColor.a)
	}

	dataColor := mixSdf(DataFill, DataStroke, dataSd)
	codeColor := mixSdf(CodeFill, CodeStroke, codeSd)
	dataSd -= DataRadius
	dataColor = mixSdf(dataColor, DataBg, dataSd)
	codeSd -= CodeRadius
	codeColor = mixSdf(codeColor, CodeBg, codeSd)
	if Order > 0.0 {
		codeSd = max(0.0, codeSd)
	}
	if Order < 0.0 {
		dataSd = max(0.0, dataSd)
	}
	shapeColor := mixSdf(codeColor, dataColor, codeSd-dataSd)
	shapeSd := min(dataSd, codeSd)
	outColor := mixSdf(Background, shapeColor, BackgroundSd-shapeSd)
	return vec4(outColor.rgb*outColor.a, outColor.a)
}
`

const shaderGraphKage = `package main

var Index float
var Time float

func mod4(x vec4, y float) vec4 { return x - y*floor(x/y) }
func mod3(x vec3, y float) vec3 { return x - y*floor(x/y) }
func permute(x vec4) vec4 { return mod4(((x*34.0)+1.0)*x, 289.0) }
func taylorInvSqrt(r vec4) vec4 { return 1.79284291400159 - 0.85373472095314*r }

func snoise(v vec3) float {
	C := vec2(1.0/6.0, 1.0/3.0)
	D := vec4(0.0, 0.5, 1.0, 2.0)

	i := floor(v + dot(v, C.yyy))
	x0 := v - i + dot(i, C.xxx)

	g := step(x0.yzx, x0.xyz)
	l := 1.0 - g
	i1 := min(g.xyz, l.zxy)
	i2 := max(g.xyz, l.zxy)

	x1 := x0 - i1 + C.xxx
	x2 := x0 - i2 + 2.0*C.xxx
	x3 := x0 - 1.0 + 3.0*C.xxx

	i = mod3(i, 289.0)
	p := permute(permute(permute(i.z+vec4(0.0, i1.z, i2.z, 1.0))+i.y+vec4(0.0, i1.y, i2.y, 1.0)) + i.x + vec4(0.0, i1.x, i2.x, 1.0))

	n_ := 1.0 / 7.0
	ns := n_*D.wyz - D.xzx

	j := p - 49.0*floor(p*ns.z*ns.z)
	x_ := floor(j * ns.z)
	y_ := floor(j - 7.0*x_)

	x := x_*ns.x + ns.yyyy
	y := y_*ns.x + ns.yyyy
	h := 1.0 - abs(x) - abs(y)

	b0 := vec4(x.xy, y.xy)
	b1 := vec4(x.zw, y.zw)
	s0 := floor(b0)*2.0 + 1.0
	s1 := floor(b1)*2.0 + 1.0
	sh := -step(h, vec4(0.0))

	a0 := b0.xzyw + s0.xzyw*sh.xxyy
	a1 := b1.xzyw + s1.xzyw*sh.zzww

	p0 := vec3(a0.xy, h.x)
	p1 := vec3(a0.zw, h.y)
	p2 := vec3(a1.xy, h.z)
	p3 := vec3(a1.zw, h.w)

	norm := taylorInvSqrt(vec4(dot(p0, p0), dot(p1, p1), dot(p2, p2), dot(p3, p3)))
	p0 *= norm.x
	p1 *= norm.y
	p2 *= norm.z
	p3 *= norm.w

	m := max(0.6-vec4(dot(x0, x0), dot(x1, x1), dot(x2, x2), dot(x3, x3)), 0.0)
	m = m * m
	return 42.0 * dot(m*m, vec4(dot(p0, x0), dot(p1, x1), dot(p2, x2), dot(p3, x3)))
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := max(rectSize(), vec2(1.0))
	uv := pos / rs
	flippedUV := vec2(uv.x, 1.0-uv.y)
	if Index < 1.0 {
		return vec4(flippedUV.x, flippedUV.y, 0.0, 1.0)
	}
	centered := flippedUV - vec2(0.5)
	if Index < 2.0 {
		return vec4(clamp(centered.x, 0.0, 1.0), clamp(centered.y, 0.0, 1.0), 0.0, 1.0)
	}
	centered *= 2.0
	if Index < 3.0 {
		return vec4(clamp(centered.x, 0.0, 1.0), clamp(centered.y, 0.0, 1.0), 0.0, 1.0)
	}
	l := length(centered)
	if Index < 4.0 {
		v := clamp(l, 0.0, 1.0)
		return vec4(v, v, v, 1.0)
	}
	l = 1.0 - l
	if Index < 5.0 {
		v := clamp(l, 0.0, 1.0)
		return vec4(v, v, v, 1.0)
	}
	l *= 3.0
	if Index < 6.0 {
		v := clamp(l, 0.0, 1.0)
		return vec4(v, v, v, 1.0)
	}
	noise := snoise(vec3(flippedUV*8.0, Time))*0.5 + 0.5
	if Index < 7.0 {
		v := clamp(noise, 0.0, 1.0)
		return vec4(v, v, v, 1.0)
	}
	strength := l - noise
	v := clamp(strength, 0.0, 1.0)
	return vec4(v, v, v, 1.0)
}
`

var (
	builtinShadersOnce sync.Once
	bgSDFShader        *shader.Shader
	shaderGraphShader  *shader.Shader
	builtinShadersErr  error
)

func getBuiltinShaders() (*shader.Shader, *shader.Shader, error) {
	builtinShadersOnce.Do(func() {
		var err error
		bgSDFShader, err = shader.Compile(backgroundSDFKage)
		if err != nil {
			builtinShadersErr = fmt.Errorf("motion: compile backgroundSDFKage: %w", err)
			return
		}
		shaderGraphShader, err = shader.Compile(shaderGraphKage)
		if err != nil {
			builtinShadersErr = fmt.Errorf("motion: compile shaderGraphKage: %w", err)
			return
		}
		if _, err = getFXShaders(); err != nil {
			builtinShadersErr = err
		}
	})
	return bgSDFShader, shaderGraphShader, builtinShadersErr
}

func (p *Project) paintReactiveShader(painter *ui.Painter, r ui.Rect, kind string, sd *ReactiveShaderData, rad float32) {
	if sd == nil || r.W <= 1 || r.H <= 1 {
		return
	}
	bgSh, sgSh, err := getBuiltinShaders()
	if err != nil {
		return
	}
	switch kind {
	case "backgroundSDF":
		vals := bgSh.NewValues()
		if len(sd.CodeMatrix) >= 9 {
			vals.Vec3(bgSh.Uniform("CodeMat0"), float32(sd.CodeMatrix[0]), float32(sd.CodeMatrix[1]), float32(sd.CodeMatrix[2]))
			vals.Vec3(bgSh.Uniform("CodeMat1"), float32(sd.CodeMatrix[3]), float32(sd.CodeMatrix[4]), float32(sd.CodeMatrix[5]))
			vals.Vec3(bgSh.Uniform("CodeMat2"), float32(sd.CodeMatrix[6]), float32(sd.CodeMatrix[7]), float32(sd.CodeMatrix[8]))
		}
		if len(sd.DataMatrix) >= 9 {
			vals.Vec3(bgSh.Uniform("DataMat0"), float32(sd.DataMatrix[0]), float32(sd.DataMatrix[1]), float32(sd.DataMatrix[2]))
			vals.Vec3(bgSh.Uniform("DataMat1"), float32(sd.DataMatrix[3]), float32(sd.DataMatrix[4]), float32(sd.DataMatrix[5]))
			vals.Vec3(bgSh.Uniform("DataMat2"), float32(sd.DataMatrix[6]), float32(sd.DataMatrix[7]), float32(sd.DataMatrix[8]))
		}
		vals.Vec4(bgSh.Uniform("CodeFill"), float32(sd.CodeFill[0]), float32(sd.CodeFill[1]), float32(sd.CodeFill[2]), float32(sd.CodeFill[3]))
		vals.Vec4(bgSh.Uniform("CodeStroke"), float32(sd.CodeStroke[0]), float32(sd.CodeStroke[1]), float32(sd.CodeStroke[2]), float32(sd.CodeStroke[3]))
		vals.Vec4(bgSh.Uniform("CodeBg"), float32(sd.CodeBg[0]), float32(sd.CodeBg[1]), float32(sd.CodeBg[2]), float32(sd.CodeBg[3]))
		vals.Vec4(bgSh.Uniform("DataFill"), float32(sd.DataFill[0]), float32(sd.DataFill[1]), float32(sd.DataFill[2]), float32(sd.DataFill[3]))
		vals.Vec4(bgSh.Uniform("DataStroke"), float32(sd.DataStroke[0]), float32(sd.DataStroke[1]), float32(sd.DataStroke[2]), float32(sd.DataStroke[3]))
		vals.Vec4(bgSh.Uniform("DataBg"), float32(sd.DataBg[0]), float32(sd.DataBg[1]), float32(sd.DataBg[2]), float32(sd.DataBg[3]))
		vals.Vec4(bgSh.Uniform("Background"), float32(sd.Background[0]), float32(sd.Background[1]), float32(sd.Background[2]), float32(sd.Background[3]))
		vals.Float(bgSh.Uniform("BackgroundSd"), float32(sd.BackgroundSd))
		vals.Float(bgSh.Uniform("CodeRadius"), float32(sd.CodeRadius))
		vals.Float(bgSh.Uniform("DataRadius"), float32(sd.DataRadius))
		vals.Float(bgSh.Uniform("Order"), float32(sd.Order))
		vals.Float(bgSh.Uniform("Morph"), float32(sd.Morph))
		vals.Float(bgSh.Uniform("Shape"), float32(sd.Shape))
		vals.Float(bgSh.Uniform("Blur"), float32(sd.Blur))
		vals.Vec2(bgSh.Uniform("StageSize"), float32(max(1, p.Stage.Width)), float32(max(1, p.Stage.Height)))

		var imgs [4]*ui.Bitmap
		if sd.HasBinary && sd.BinaryReveal > 0.002 {
			vals.Float(bgSh.Uniform("HasBinary"), 1)
			cv := p.renderBinaryCanvas(painter, sd.BinaryReveal, sd.BinaryProg)
			if cv != nil {
				imgs[0] = cv.Bitmap()
			}
		} else {
			vals.Float(bgSh.Uniform("HasBinary"), 0)
		}
		bgSh.Draw(painter, r, shader.Options{Values: vals, Images: imgs, Radius: rad})
	case "shaderGraph":
		vals := sgSh.NewValues()
		vals.Float(sgSh.Uniform("Index"), float32(sd.Index))
		vals.Float(sgSh.Uniform("Time"), float32(sd.Time))
		sgSh.Draw(painter, r, shader.Options{Values: vals, Radius: rad})
	}
}

func (p *Project) renderBinaryCanvas(painter *ui.Painter, reveal, prog float64) *ui.Canvas {
	cv := p.getShaderCanvas("binary-sdf", 960, 540)
	if cv == nil {
		return nil
	}
	p.shaderMu.Lock()
	unchanged := p.hasBinaryCache && math.Abs(p.lastBinaryReveal-reveal) < 1e-4 && math.Abs(p.lastBinaryProg-prog) < 1e-4
	p.shaderMu.Unlock()
	if unchanged {
		return cv
	}
	cv.Draw(painter, func(cp *ui.Painter) {
		const cw, ch = 25.0, 40.0
		stepsX := int(math.Ceil(960.0 / cw))
		stepsY := int(math.Ceil(540.0 / ch))
		attr := style.Of(style.Font("JetBrains Mono"), style.FontSize(36), style.FontWeight(700))
		lay0 := cp.ShapeText("0", attr, 60)
		lay1 := cp.ShapeText("1", attr, 60)
		cycles := int(math.Floor(prog))
		frac := prog - math.Floor(prog)

		state := uint32(1)
		nextFloat := func() float64 {
			state += 0x6d2b79f5
			t := (state ^ (state >> 15)) * (1 | state)
			t = (t + (t^(t>>7))*(61|t)) ^ t
			return float64(t^(t>>14)) / 4294967296.0
		}
		for x := -1; x <= stepsX; x++ {
			colBits := make([]bool, stepsY)
			for k := range stepsY {
				colBits[k] = nextFloat() > 0.5
			}
			for y := -1; y <= stepsY; y++ {
				dist := math.Hypot(float64(x)-float64(stepsX)/2.0, float64(y+1)-float64(stepsY)/2.0) / float64(stepsX)
				a := clamp01((reveal - dist + 0.05) / 0.1)
				if a <= 0.01 {
					continue
				}
				idx := ((y+cycles)%stepsY + stepsY) % stepsY
				lay := lay0
				if colBits[idx] {
					lay = lay1
				}
				cp.Text(lay, float32(float64(x)*cw), float32(ch*(float64(y+1)-frac)), style.RGBA(255, 0, 0, float32(a)))
			}
		}
	})
	p.shaderMu.Lock()
	p.hasBinaryCache = true
	p.lastBinaryReveal = reveal
	p.lastBinaryProg = prog
	p.shaderMu.Unlock()
	return cv
}
