package motion

import (
	"fmt"
	"math"
	"strings"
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
	if Index < 8.0 {
		v := clamp(strength, 0.0, 1.0)
		return vec4(v, v, v, 1.0)
	}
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
		}
	})
	return bgSDFShader, shaderGraphShader, builtinShadersErr
}

func (p *Project) loadCachedBitmap(src string, pixelated bool) *ui.Bitmap {
	key := src
	if pixelated {
		key = "pix:" + src
	}
	p.assetMu.Lock()
	defer p.assetMu.Unlock()
	if p.bitmaps == nil {
		p.bitmaps = make(map[string]*ui.Bitmap)
	}
	if bm, ok := p.bitmaps[key]; ok {
		return bm
	}
	rawKey := src
	base, ok := p.bitmaps[rawKey]
	if !ok {
		data, err := readAssetOrDataURI(p.Dir, src)
		if err != nil {
			return nil
		}
		var bm *ui.Bitmap
		if strings.HasSuffix(strings.ToLower(src), ".svg") {
			if svgDoc, sErr := ui.ParseSVG(data); sErr == nil && svgDoc != nil {
				sw, sh := svgDoc.Size()
				iw, ih := max(64, int(math.Round(float64(sw)))), max(64, int(math.Round(float64(sh))))
				bm = ui.NewBitmap(svgDoc.Image(iw, ih, nil))
			}
		} else {
			bm, err = ui.DecodeBitmap(data)
			if err != nil {
				return nil
			}
		}
		if bm == nil {
			return nil
		}
		p.bitmaps[rawKey] = bm
		base = bm
	}
	if pixelated {
		pix := base.Pixelated()
		p.bitmaps[key] = pix
		return pix
	}
	return base
}

func (p *Project) loadCachedPath(d string) *ui.Path {
	p.assetMu.Lock()
	defer p.assetMu.Unlock()
	if p.svgPaths == nil {
		p.svgPaths = make(map[string]*ui.Path)
	}
	if path, ok := p.svgPaths[d]; ok {
		return path
	}
	parsed, err := ui.ParsePath(d)
	if err != nil {
		return nil
	}
	p.svgPaths[d] = parsed
	return parsed
}

func (p *Project) paintReactive(painter *ui.Painter, viewport ui.Rect, tSecs float64) {
	paintingActive.Add(1)
	defer paintingActive.Add(-1)
	frame, err := p.evalReactiveFrame(tSecs, false)
	if err != nil || frame == nil {
		return
	}
	sw := float32(nonZero(frame.Width, float64(max(1, p.Stage.Width))))
	sh := float32(nonZero(frame.Height, float64(max(1, p.Stage.Height))))
	scale := min(viewport.W/sw, viewport.H/sh)
	if scale <= 0 {
		scale = 1
	}
	stageRect := ui.Rect{
		X: viewport.X + (viewport.W-sw*scale)*0.5,
		Y: viewport.Y + (viewport.H-sh*scale)*0.5,
		W: sw * scale,
		H: sh * scale,
	}
	bgCol, hasBG := ParseColor(p.Stage.Background)
	if !hasBG {
		bgCol = RGBAf{0.02, 0.016, 0.016, 1}
	}
	painter.Fill(viewport, bgCol.StyleColor(1), 0)

	painter.Clip(stageRect, 0, func() {
		centerX := stageRect.X + stageRect.W*0.5
		centerY := stageRect.Y + stageRect.H*0.5
		painter.Transform(ui.Translation(centerX, centerY), func() {
			for _, layer := range frame.Layers {
				if layer.Root != nil {
					p.paintReactiveNode(painter, layer.Root, scale, 1.0, 1.0)
				}
			}
		})
	})

	p.outlineMu.Lock()
	p.lastOutlineT = tSecs
	p.lastOutline = frame.Outline
	p.outlineMu.Unlock()
}

func (p *Project) paintReactiveNode(painter *ui.Painter, n *ReactiveNode, scale float32, parentAlpha, parentSat float64) {
	if n == nil {
		return
	}
	alpha := clamp01(parentAlpha * n.Opacity)
	if alpha <= 0.002 {
		return
	}
	if n.PrecompBitmap != nil {
		paintPrecompNode(painter, n, scale, alpha)
		return
	}
	sat := clamp01(parentSat * nonZero(n.Saturate, 1))
	sx := float32(n.ScaleX)
	sy := float32(n.ScaleY)
	if math.Abs(float64(sx)) < 1e-4 || math.Abs(float64(sy)) < 1e-4 {
		return
	}

	m := ui.Identity
	if sx != 1 || sy != 1 {
		m = m.Then(ui.Scaling(sx, sy))
	}
	if n.Rotation != 0 {
		m = m.Then(ui.Rotation(float32(n.Rotation)))
	}
	if n.X != 0 || n.Y != 0 {
		m = m.Then(ui.Translation(float32(n.X)*scale, float32(n.Y)*scale))
	}

	painter.Transform(m, func() {
		w := float32(n.W) * scale
		h := float32(n.H) * scale
		r := ui.Rect{X: -w * 0.5, Y: -h * 0.5, W: w, H: h}
		radii := [4]float32{
			float32(n.Radii[0]) * scale,
			float32(n.Radii[1]) * scale,
			float32(n.Radii[2]) * scale,
			float32(n.Radii[3]) * scale,
		}
		rad := radii[0]

		fillCol, hasFill := ParseColorCached(n.Fill)
		strokeCol, hasStroke := ParseColorCached(n.Stroke)
		sw := float32(n.LineWidth) * scale

		drawSelf := func() {
			switch n.Kind {
			case "rect", "layout", "node":
				if n.CompOp == "destination-out" {
					return
				}
				if n.PaperFlip != nil && w > 2 && h > 2 {
					outline, fold := buildPaperPath(r, scale, *n.PaperFlip, rad)
					if hasFill {
						painter.FillPath(outline, styleColorSat(fillCol, alpha, sat))
					}
					painter.StrokePath(fold, 6*scale, style.RGBA(10, 15, 14, float32(alpha*0.85)))
					return
				}
				drawRectStroke := func() {
					if !hasStroke || sw <= 0 || w <= 0 || h <= 0 {
						return
					}
					if len(n.LineDash) >= 2 {
						paintDashedRoundedRectGPU(painter, r, radii, sw, n.LineDash, n.DashOffset, scale, styleColorSat(strokeCol, alpha, sat))
					} else {
						painter.Border(r, styleColorSat(strokeCol, alpha, sat), sw, rad)
					}
				}
				drawRectFill := func() {
					if w <= 0 || h <= 0 { return }
					paintReactiveShadows(painter, r, rad, n.Shadows, scale, alpha)
					if n.LinearGrad != nil { paintReactiveLinearGrad(painter, r, rad, n.LinearGrad, alpha); return }
					if n.RadialGrad != nil { paintReactiveRadialGrad(painter, r, rad, n.RadialGrad, alpha); return }
					if !hasFill { return }
					if radii[0] == radii[1] && radii[1] == radii[2] && radii[2] == radii[3] {
						painter.Fill(r, styleColorSat(fillCol, alpha, sat), rad)
					} else {
						painter.FillRadii(r, radii, styleColorSat(fillCol, alpha, sat))
					}
				}
				if n.StrokeFirst {
					drawRectStroke()
					drawRectFill()
				} else {
					drawRectFill()
					drawRectStroke()
				}
			case "circle":
				cRad := min(w, h) * 0.5
				if cRad > 0 {
					paintReactiveShadows(painter, r, cRad, n.Shadows, scale, alpha)
					if n.RadialGrad != nil {
						paintReactiveRadialGrad(painter, r, cRad, n.RadialGrad, alpha)
					} else if hasFill {
						painter.Fill(r, styleColorSat(fillCol, alpha, sat), cRad)
					}
					if hasStroke && sw > 0 {
						painter.Border(r, styleColorSat(strokeCol, alpha, sat), sw, cRad)
					}
				}
			case "polygon":
				if w > 0 && h > 0 {
					poly := buildRoundedPolygonPath(r, n.Sides, rad)
					if hasFill {
						painter.FillPath(poly, styleColorSat(fillCol, alpha, sat))
					}
					if hasStroke && sw > 0 {
						painter.StrokePath(poly, sw, styleColorSat(strokeCol, alpha, sat))
					}
				}
			case "grid":
				paintReactiveGrid(painter, r, n, scale, alpha)
			case "line":
				paintReactivePolyline(painter, n, scale, alpha)
			case "cubicBezier":
				paintReactiveBezier(painter, n, scale, alpha)
			case "path":
				if n.D != "" {
					if path := p.loadCachedPath(n.D); path != nil {
						painter.Transform(ui.Scaling(scale, scale), func() {
							drawStroke := func() {
								if hasStroke && n.LineWidth > 0 {
									painter.StrokePath(path, float32(n.LineWidth), styleColorSat(strokeCol, alpha, sat))
								}
							}
							drawFill := func() {
								if hasFill {
									painter.FillPath(path, styleColorSat(fillCol, alpha, sat))
								}
							}
							if n.StrokeFirst {
								drawStroke()
								drawFill()
							} else {
								drawFill()
								drawStroke()
							}
						})
					}
				}
			case "txt":
				p.paintReactiveText(painter, r, n, scale, alpha, sat)
			case "img":
				if n.Src != "" {
					if bm := p.loadCachedBitmap(n.Src, !n.Smoothing); bm != nil {
						bw, bh := bm.Size()
						dw, dh := w, h
						if dw <= 0 && dh <= 0 {
							dw = float32(bw) * scale
							dh = float32(bh) * scale
						} else if dw <= 0 && bh > 0 {
							dw = dh * float32(bw) / float32(bh)
						} else if dh <= 0 && bw > 0 {
							dh = dw * float32(bh) / float32(bw)
						}
						dst := ui.Rect{X: -dw * 0.5, Y: -dh * 0.5, W: dw, H: dh}
						paintReactiveShadows(painter, dst, rad, n.Shadows, scale, alpha)
						fit := ui.Contain
						if strings.EqualFold(n.Fit, "cover") {
							fit = ui.Cover
						}
						drawImg := func() {
							if fit == ui.Cover {
								painter.Image(bm, dst, ui.Cover)
							} else {
								painter.ImageRegion(bm, ui.Rect{W: float32(bw), H: float32(bh)}, dst)
							}
						}
						if rad > 0.5 {
							painter.Clip(dst, min(rad, min(dw, dh)*0.5), drawImg)
						} else {
							drawImg()
						}
					}
				}
			case "atlas":
				p.paintReactiveAtlas(painter, r, n.Atlas, scale, alpha, sat, rad)
			case "codeFrags":
				p.paintReactiveCodeFrags(painter, n.CodeFrags, scale, alpha)
			case "shader":
				p.paintReactiveShader(painter, r, n.ShaderKind, n.ShaderData, scale, rad)
			case "canvas":
				paintVectorDrawOps(painter, 0, 0, scale, n.DrawOps, alpha)
			case "canvas2d":
				if rad > 0.5 && w > 0 && h > 0 {
					painter.Clip(r, min(rad, min(w, h)*0.5), func() {
						p.paintDrawCmds(painter, n.DrawCmds, scale, float32(n.W), float32(n.H), alpha)
					})
				} else {
					p.paintDrawCmds(painter, n.DrawCmds, scale, float32(n.W), float32(n.H), alpha)
				}
			}
		}

		drawSelf()

		if len(n.Children) == 0 {
			return
		}
		drawKids := func() {
			for _, ch := range n.Children {
				p.paintReactiveNode(painter, ch, scale, alpha, sat)
			}
		}
		if n.PaperFlip != nil && w > 2 && h > 2 {
			outline, _ := buildPaperPath(r, scale, *n.PaperFlip, rad)
			painter.ClipPath(outline, drawKids)
		} else if n.Clip && n.Kind == "line" && len(n.Points) >= 3 {
			painter.ClipPath(buildPolylineClipPath(n, scale), drawKids)
		} else if n.Clip && (n.Kind == "rect" || n.Kind == "layout" || n.Kind == "node") {
			if w > 0 && h > 0 {
				painter.Clip(r, rad, drawKids)
			}
		} else {
			drawKids()
		}
	})
}

func (p *Project) paintReactiveText(painter *ui.Painter, r ui.Rect, n *ReactiveNode, scale float32, alpha, sat float64) {
	if n.Text == "" {
		return
	}
	col, ok := ParseColorCached(n.Fill)
	if !ok {
		col = RGBAf{1, 1, 1, 0.85}
	}
	if n.CompOp == "destination-out" {
		col = RGBAf{0.02, 0.02, 0.02, 1}
	}
	fs := max(float32(6), float32(nonZero(n.FontSize, 28))*scale)
	fw := n.FontWeight
	if fw < 100 || fw > 900 {
		fw = 700
	}
	if paintReactiveTextCoreText(painter, r, n, col, fs, fw, scale, alpha, sat) {
		return
	}
	maxW := max(float32(32), r.W)
	if r.W <= 0 || n.TextWrap == "pre" {
		maxW = 4096 * scale
	}
	lay := p.shapeTextCached(painter, n.Text, n.FontFamily, fs, fw, maxW)
	tx := r.X
	switch strings.ToLower(n.TextAlign) {
	case "center":
		tx = r.X + (r.W-lay.width)*0.5
	case "right":
		tx = r.X + r.W - lay.width
	}
	ty := r.Y + max(float32(0), (r.H-lay.height)*0.5)
	lay.draw(painter, tx, ty, styleColorSat(col, alpha, sat))
}

func (p *Project) paintReactiveAtlas(painter *ui.Painter, r ui.Rect, a *ReactiveAtlas, scale float32, alpha, sat float64, rad float32) {
	if a == nil || a.Src == "" || a.GridX <= 0 || a.GridY <= 0 {
		return
	}
	if fc, ok := ParseColor(a.Fill); ok && fc.A > 0.002 {
		painter.Fill(r, styleColorSat(fc, alpha, sat), rad)
	}
	bm := p.loadCachedBitmap(a.Src, true)
	if bm == nil {
		return
	}
	bw, bh := bm.Size()
	cellW := float32(bw) / float32(a.GridX)
	cellH := float32(bh) / float32(a.GridY)
	cell := max(0, a.Index)
	col := cell % a.GridX
	row := cell / a.GridX
	srcR := ui.Rect{X: float32(col) * cellW, Y: float32(row) * cellH, W: cellW, H: cellH}
	painter.Clip(r, rad, func() {
		painter.ImageRegion(bm, srcR, r, ui.ImageOptions{
			Tint: style.RGBA(255, 255, 255, float32(clamp01(alpha))),
		})
	})
}

func (p *Project) paintReactiveCodeFrags(painter *ui.Painter, cf *ReactiveCodeFrags, scale float32, alpha float64) {
	if cf == nil || len(cf.Fragments) == 0 {
		return
	}
	fs := max(float32(6), float32(nonZero(cf.FontSize, 24))*scale)
	fw := cf.FontWeight
	if fw < 100 || fw > 900 {
		fw = 500
	}
	fam := cf.FontFamily
	if fam == "" {
		fam = "JetBrains Mono"
	}
	ox := float32(cf.OriginX) * scale
	oy := float32(cf.OriginY) * scale
	maxW := 3840 * scale
	for _, f := range cf.Fragments {
		fa := clamp01(alpha * f.Alpha)
		if fa <= 0.004 || f.Text == "" {
			continue
		}
		col, ok := ParseColorCached(f.Fill)
		if !ok {
			col = RGBAf{0.86, 0.85, 0.80, 1}
		}
		lay := p.shapeTextCached(painter, f.Text, fam, fs, fw, maxW)
		lay.draw(painter, ox+float32(f.X)*scale, oy+float32(f.Y)*scale, col.StyleColor(fa))
	}
}

func (p *Project) paintReactiveShader(painter *ui.Painter, r ui.Rect, kind string, sd *ReactiveShaderData, scale, rad float32) {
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
