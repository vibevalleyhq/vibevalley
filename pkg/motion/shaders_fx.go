package motion

import (
	"fmt"
	"sync"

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
