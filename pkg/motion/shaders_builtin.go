package motion

import (
	"fmt"
	"math"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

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
				idx := ((y + cycles) % stepsY + stepsY) % stepsY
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
