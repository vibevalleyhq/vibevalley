package motion

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// BoxEffectSpec is a strongly-typed composable GPU modifier attached to a <Box effect={[...]}>.
type BoxEffectSpec struct {
	Kind      string          `json:"kind"` // "paper" | "grain" | "blur" | "bloom" | "vignette" | "glass" | "sheen" | "shader"
	Amount    float64         `json:"amount,omitempty"`
	Radius    float64         `json:"radius,omitempty"`
	Threshold float64         `json:"threshold,omitempty"`
	Angle     float64         `json:"angle,omitempty"`
	Color     string          `json:"color,omitempty"`
	Preset    string          `json:"preset,omitempty"`
	MSL       string          `json:"msl,omitempty"`
	Uniforms  json.RawMessage `json:"uniforms,omitempty"`
}

func blendModeCode(mode string) int {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "screen":
		return 1
	case "multiply":
		return 2
	case "overlay":
		return 3
	case "hard-light":
		return 4
	case "lighten":
		return 5
	case "darken":
		return 6
	case "lighter", "add":
		return 7
	case "source-in":
		return 8
	case "destination-out":
		return 9
	default:
		return 0
	}
}

func isSpecialBlend(mode string) bool {
	return blendModeCode(mode) > 0
}

func nodeNeedsGPUCompositor(n *ReactiveNode) bool {
	if n == nil {
		return false
	}
	if n.Mask != nil || isSpecialBlend(n.CompOp) {
		return true
	}
	if math.Abs(n.RotateX) > 1e-3 || math.Abs(n.RotateY) > 1e-3 {
		return true
	}
	for i := range n.Effects {
		k := strings.ToLower(strings.TrimSpace(n.Effects[i].Kind))
		if k != "" && k != "glass" {
			return true
		}
	}
	return false
}

func (p *Project) paintNodeFrostedGlass(painter *ui.Painter, r ui.Rect, rad, scale float32, effects []BoxEffectSpec, alpha float64) {
	if r.W <= 1 || r.H <= 1 || len(effects) == 0 {
		return
	}
	sh, err := getFXShaders()
	if err != nil || sh == nil {
		return
	}
	for i := range effects {
		fx := &effects[i]
		if !strings.EqualFold(strings.TrimSpace(fx.Kind), "glass") {
			continue
		}
		blurDIP := float32(nonZero(fx.Radius, 22)) * scale
		tint := RGBAf{0.08, 0.11, 0.18, 0.48}
		if c, ok := ParseColorCached(fx.Color); ok {
			tint = c
		}
		sheen := float32(fx.Amount)
		if sheen <= 0 {
			sheen = 0.20
		}
		vals := sh.glass.NewValues()
		vals.Vec4(sh.glass.Uniform("Tint"), float32(tint.R), float32(tint.G), float32(tint.B), float32(clamp01(tint.A*alpha)))
		vals.Float(sh.glass.Uniform("Sheen"), sheen*float32(alpha))
		sh.glass.Draw(painter, r, shader.Options{
			Values:       vals,
			Radius:       rad,
			BackdropBlur: max(0, blurDIP),
		})
	}
}

// gpuBlurCanvas runs multi-pass separable hardware-bilinear Gaussian blur on src in pixel space.
func (p *Project) gpuBlurCanvas(painter *ui.Painter, src *ui.Canvas, radiusPx float32) *ui.Canvas {
	if src == nil || radiusPx <= 0.35 {
		return src
	}
	sh, err := getFXShaders()
	if err != nil || sh == nil {
		return src
	}
	w, h := src.Size()
	box := ui.Rect{W: float32(w), H: float32(h)}

	// Split large blur radii across 2-3 cascade iterations so the 9-tap kernel never undersamples.
	passes := 1
	if radiusPx > 10 {
		passes = 2
	}
	if radiusPx > 28 {
		passes = 3
	}
	cur := src
	stepScale := radiusPx / float32(passes) / 2.2
	for pass := range passes {
		s := stepScale * (1.0 + 0.35*float32(pass))
		tmpH := p.allocFXCanvas(w, h)
		inH := cur.Bitmap()
		tmpH.Draw(painter, func(cp *ui.Painter) {
			vals := sh.blur.NewValues()
			vals.Vec2(sh.blur.Uniform("Step"), s, 0)
			sh.blur.Draw(cp, box, shader.Options{
				Values: vals,
				Images: [4]*ui.Bitmap{inH},
			})
		})
		outV := p.allocFXCanvas(w, h)
		inV := tmpH.Bitmap()
		outV.Draw(painter, func(cp *ui.Painter) {
			vals := sh.blur.NewValues()
			vals.Vec2(sh.blur.Uniform("Step"), 0, s)
			sh.blur.Draw(cp, box, shader.Options{
				Values: vals,
				Images: [4]*ui.Bitmap{inV},
			})
		})
		cur = outV
	}
	return cur
}

func (p *Project) gpuBloomCanvas(painter *ui.Painter, src *ui.Canvas, strength, threshold float32, radiusPx float32) *ui.Canvas {
	sh, err := getFXShaders()
	if err != nil || sh == nil || src == nil || strength <= 0.001 {
		return src
	}
	w, h := src.Size()
	box := ui.Rect{W: float32(w), H: float32(h)}
	// Downsample bright-pass 2x for wider, cleaner optical bloom at 1/4 fill cost.
	bw, bh := max(4, w/2), max(4, h/2)
	bBox := ui.Rect{W: float32(bw), H: float32(bh)}
	bright := p.allocFXCanvas(bw, bh)
	srcBM := src.Bitmap()
	bright.Draw(painter, func(cp *ui.Painter) {
		vals := sh.bloomExtract.NewValues()
		vals.Float(sh.bloomExtract.Uniform("Threshold"), threshold)
		sh.bloomExtract.Draw(cp, bBox, shader.Options{
			Values: vals,
			Images: [4]*ui.Bitmap{srcBM},
		})
	})
	blurred := p.gpuBlurCanvas(painter, bright, max(3, radiusPx*0.5))
	combined := p.allocFXCanvas(w, h)
	glowBM := blurred.Bitmap()
	combined.Draw(painter, func(cp *ui.Painter) {
		vals := sh.bloomCombine.NewValues()
		vals.Float(sh.bloomCombine.Uniform("Strength"), strength)
		sh.bloomCombine.Draw(cp, box, shader.Options{
			Values: vals,
			Images: [4]*ui.Bitmap{srcBM, glowBM},
		})
	})
	return combined
}

// paintReactiveNodeGPU renders a node requiring offscreen FX, Mask, Blend, or 2.5D perspective
// 100% on the GPU via pooled ui.Canvas targets and Kage fragment shaders (live preview + export).
func (p *Project) paintReactiveNodeGPU(painter *ui.Painter, n *ReactiveNode, scale float32, alpha, sat float64) {
	sh, err := getFXShaders()
	if err != nil || sh == nil {
		return
	}
	hiDPI := max(float32(1), painter.Scale())
	stageW := float32(max(1, p.Stage.Width)) * scale
	stageH := float32(max(1, p.Stage.Height)) * scale

	baseW := float32(n.W) * scale
	baseH := float32(n.H) * scale
	if baseW <= 2 || baseH <= 2 {
		baseW = stageW
		baseH = stageH
	}

	// Compute padding margin in DIPs so blur/bloom halos & shadows never clip at the canvas border.
	var padDIP float32 = 4
	for i := range n.Shadows {
		shBlur := (float32(math.Abs(n.Shadows[i].OX)+math.Abs(n.Shadows[i].OY)) + float32(n.Shadows[i].Blur)*1.6) * scale
		if shBlur+4 > padDIP {
			padDIP = shBlur + 4
		}
	}
	for i := range n.Effects {
		fx := &n.Effects[i]
		switch strings.ToLower(strings.TrimSpace(fx.Kind)) {
		case "blur":
			r := float32(fx.Radius)*scale*2.2 + 6
			if r > padDIP {
				padDIP = r
			}
		case "bloom":
			r := 28*scale + 8
			if r > padDIP {
				padDIP = r
			}
		}
	}
	padDIP = min(padDIP, max(stageW, stageH)*0.35)

	dipW := min(stageW*1.5, baseW+padDIP*2)
	dipH := min(stageH*1.5, baseH+padDIP*2)
	pixW := max(8, int(math.Ceil(float64(dipW*hiDPI))))
	pixH := max(8, int(math.Ceil(float64(dipH*hiDPI))))
	pixScale := scale * hiDPI

	cur := p.allocFXCanvas(pixW, pixH)
	cur.Draw(painter, func(cp *ui.Painter) {
		cp.Transform(ui.Translation(float32(pixW)*0.5, float32(pixH)*0.5), func() {
			p.paintReactiveNodeContent(cp, n, pixScale, 1.0, sat)
		})
	})

	// Fuse consecutive paper/grain/vignette/sheen modifiers into a single grade pass.
	var (
		hasGrade   bool
		paperTint  = [3]float32{1, 1, 1}
		paperAmt   float32
		grainAmt   float32
		vigAmt     float32
		sheenAmt   float32
		sheenAngle float64 = 35
	)
	flushGrade := func() {
		if !hasGrade {
			return
		}
		hasGrade = false
		w, h := cur.Size()
		dst := p.allocFXCanvas(w, h)
		inBM := cur.Bitmap()
		ang := sheenAngle * math.Pi / 180.0
		dst.Draw(painter, func(cp *ui.Painter) {
			vals := sh.grade.NewValues()
			vals.Vec3(sh.grade.Uniform("PaperTint"), paperTint[0], paperTint[1], paperTint[2])
			vals.Float(sh.grade.Uniform("PaperAmt"), paperAmt)
			vals.Float(sh.grade.Uniform("GrainAmt"), grainAmt)
			vals.Float(sh.grade.Uniform("VignetteAmt"), vigAmt)
			vals.Float(sh.grade.Uniform("SheenAmt"), sheenAmt)
			vals.Vec2(sh.grade.Uniform("SheenDir"), float32(math.Cos(ang)), float32(math.Sin(ang)))
			sh.grade.Draw(cp, ui.Rect{W: float32(w), H: float32(h)}, shader.Options{
				Values: vals,
				Images: [4]*ui.Bitmap{inBM},
			})
		})
		cur = dst
		paperTint = [3]float32{1, 1, 1}
		paperAmt, grainAmt, vigAmt, sheenAmt = 0, 0, 0, 0
	}

	for i := range n.Effects {
		fx := &n.Effects[i]
		switch strings.ToLower(strings.TrimSpace(fx.Kind)) {
		case "blur":
			flushGrade()
			rPx := float32(fx.Radius) * pixScale
			if rPx > 0.35 {
				cur = p.gpuBlurCanvas(painter, cur, rPx)
			}
		case "bloom":
			flushGrade()
			strength := float32(fx.Amount)
			if strength <= 0 {
				strength = 0.45
			}
			thresh := float32(fx.Threshold)
			if thresh <= 0 {
				thresh = 0.62
			}
			radPx := float32(nonZero(fx.Radius, 16)) * pixScale
			cur = p.gpuBloomCanvas(painter, cur, strength, thresh, radPx)
		case "paper":
			hasGrade = true
			amt := float32(fx.Amount)
			if amt <= 0 {
				amt = 0.08
			}
			paperAmt = amt
			switch strings.ToLower(strings.TrimSpace(fx.Preset)) {
			case "cool", "cold":
				paperTint = [3]float32{0.96, 0.98, 1.0}
			case "kraft":
				paperTint = [3]float32{0.98, 0.92, 0.82}
			default:
				paperTint = [3]float32{1.0, 0.985, 0.955}
			}
		case "grain":
			hasGrade = true
			amt := float32(fx.Amount)
			if amt <= 0 {
				amt = 0.05
			}
			grainAmt = amt
		case "vignette":
			hasGrade = true
			amt := float32(fx.Amount)
			if amt <= 0 {
				amt = 0.35
			}
			vigAmt = amt
		case "sheen":
			hasGrade = true
			amt := float32(fx.Amount)
			if amt <= 0 {
				amt = 0.18
			}
			sheenAmt = amt
			if fx.Angle != 0 {
				sheenAngle = fx.Angle
			}
		}
	}
	flushGrade()

	// Optional GPU mask pass into cur (or directly fused into final draw when no 2.5D tilt).
	var maskBM *ui.Bitmap
	var maskMode float32
	if n.Mask != nil {
		maskCV := p.allocFXCanvas(pixW, pixH)
		maskCV.Draw(painter, func(cp *ui.Painter) {
			cp.Transform(ui.Translation(float32(pixW)*0.5, float32(pixH)*0.5), func() {
				p.paintReactiveNode(cp, n.Mask, pixScale, 1.0, 1.0)
			})
		})
		maskBM = maskCV.Bitmap()
		maskMode = 1
		if strings.EqualFold(n.MaskMode, "luma") {
			maskMode = 2
		}
	}

	has25D := math.Abs(n.RotateX) > 1e-3 || math.Abs(n.RotateY) > 1e-3
	bCode := blendModeCode(n.CompOp)

	// If both mask and 2.5D tilt are active, bake mask into cur on GPU first.
	if has25D && maskBM != nil {
		masked := p.allocFXCanvas(pixW, pixH)
		inBM := cur.Bitmap()
		masked.Draw(painter, func(cp *ui.Painter) {
			vals := sh.maskOnly.NewValues()
			vals.Float(sh.maskOnly.Uniform("MaskMode"), maskMode)
			vals.Float(sh.maskOnly.Uniform("Opacity"), 1)
			sh.maskOnly.Draw(cp, ui.Rect{W: float32(pixW), H: float32(pixH)}, shader.Options{
				Values: vals,
				Images: [4]*ui.Bitmap{inBM, maskBM},
			})
		})
		cur = masked
		maskBM = nil
		maskMode = 0
	}

	if has25D {
		rx := n.RotateX * math.Pi / 180.0
		ry := n.RotateY * math.Pi / 180.0
		cosX, sinX := math.Cos(rx), math.Sin(rx)
		cosY, sinY := math.Cos(ry), math.Sin(ry)
		c0 := [3]float32{float32(cosY), 0, float32(-sinY)}
		c1 := [3]float32{float32(sinX * sinY), float32(cosX), float32(sinX * cosY)}
		nm := [3]float32{float32(cosX * sinY), float32(-sinX), float32(cosX * cosY)}
		focal := float32(nonZero(n.Perspective, 1100)) * scale
		// Expand screen destination quad so foreshortened near corners never clip.
		projExpand := float32(1.38)
		dstW, dstH := dipW*projExpand, dipH*projExpand
		dstRect := ui.Rect{X: -dstW * 0.5, Y: -dstH * 0.5, W: dstW, H: dstH}
		lightGain := float32(1.0 + 0.08*(-sinX+sinY*0.6))

		var hasGlass float32
		var glassBlur float32
		var glassSheen float32
		glassTint := RGBAf{0.08, 0.11, 0.18, 0.48}
		for i := range n.Effects {
			if strings.EqualFold(strings.TrimSpace(n.Effects[i].Kind), "glass") {
				hasGlass = 1
				glassBlur = float32(nonZero(n.Effects[i].Radius, 22)) * scale
				glassSheen = float32(nonZero(n.Effects[i].Amount, 0.20))
				if c, ok := ParseColorCached(n.Effects[i].Color); ok {
					glassTint = c
				}
			}
		}
		cardRad := float32(n.Radii[0]) * scale

		if bCode > 0 {
			pw := max(8, int(math.Ceil(float64(dstW*hiDPI))))
			ph := max(8, int(math.Ceil(float64(dstH*hiDPI))))
			warped := p.allocFXCanvas(pw, ph)
			inBM := cur.Bitmap()
			warped.Draw(painter, func(cp *ui.Painter) {
				vals := sh.persp25D.NewValues()
				vals.Vec3(sh.persp25D.Uniform("Col0"), c0[0], c0[1], c0[2])
				vals.Vec3(sh.persp25D.Uniform("Col1"), c1[0], c1[1], c1[2])
				vals.Vec3(sh.persp25D.Uniform("Normal"), nm[0], nm[1], nm[2])
				vals.Float(sh.persp25D.Uniform("Focal"), focal*hiDPI)
				vals.Vec2(sh.persp25D.Uniform("PlaneSize"), float32(pixW), float32(pixH))
				vals.Vec2(sh.persp25D.Uniform("CardSize"), baseW*hiDPI, baseH*hiDPI)
				vals.Float(sh.persp25D.Uniform("CardRadius"), cardRad*hiDPI)
				vals.Float(sh.persp25D.Uniform("HasGlass"), 0)
				vals.Float(sh.persp25D.Uniform("Opacity"), 1)
				vals.Float(sh.persp25D.Uniform("LightGain"), lightGain)
				sh.persp25D.Draw(cp, ui.Rect{W: float32(pw), H: float32(ph)}, shader.Options{
					Values: vals,
					Images: [4]*ui.Bitmap{inBM},
				})
			})
			p.gpuCompositeBitmap(painter, dstRect, warped.Bitmap(), nil, 0, bCode, float32(alpha))
			return
		}

		vals := sh.persp25D.NewValues()
		vals.Vec3(sh.persp25D.Uniform("Col0"), c0[0], c0[1], c0[2])
		vals.Vec3(sh.persp25D.Uniform("Col1"), c1[0], c1[1], c1[2])
		vals.Vec3(sh.persp25D.Uniform("Normal"), nm[0], nm[1], nm[2])
		vals.Float(sh.persp25D.Uniform("Focal"), focal)
		vals.Vec2(sh.persp25D.Uniform("PlaneSize"), dipW, dipH)
		vals.Vec2(sh.persp25D.Uniform("CardSize"), baseW, baseH)
		vals.Float(sh.persp25D.Uniform("CardRadius"), cardRad)
		vals.Float(sh.persp25D.Uniform("HasGlass"), hasGlass)
		vals.Vec4(sh.persp25D.Uniform("GlassTint"), float32(glassTint.R), float32(glassTint.G), float32(glassTint.B), float32(glassTint.A))
		vals.Float(sh.persp25D.Uniform("GlassSheen"), glassSheen)
		vals.Float(sh.persp25D.Uniform("Opacity"), float32(alpha))
		vals.Float(sh.persp25D.Uniform("LightGain"), lightGain)
		sh.persp25D.Draw(painter, dstRect, shader.Options{
			Values:       vals,
			Images:       [4]*ui.Bitmap{cur.Bitmap()},
			BackdropBlur: glassBlur,
		})
		return
	}

	dstRect := ui.Rect{X: -dipW * 0.5, Y: -dipH * 0.5, W: dipW, H: dipH}
	p.gpuCompositeBitmap(painter, dstRect, cur.Bitmap(), maskBM, maskMode, bCode, float32(alpha))
}

func (p *Project) gpuCompositeBitmap(painter *ui.Painter, dstRect ui.Rect, contentBM, maskBM *ui.Bitmap, maskMode float32, blendCode int, opacity float32) {
	if contentBM == nil || opacity <= 0.002 || dstRect.W <= 0 || dstRect.H <= 0 {
		return
	}
	sh, err := getFXShaders()
	if err != nil || sh == nil {
		return
	}
	if blendCode > 0 {
		vals := sh.blendComp.NewValues()
		vals.Float(sh.blendComp.Uniform("BlendMode"), float32(blendCode))
		vals.Float(sh.blendComp.Uniform("MaskMode"), maskMode)
		vals.Float(sh.blendComp.Uniform("Opacity"), opacity)
		sh.blendComp.Draw(painter, dstRect, shader.Options{
			Values: vals,
			Images: [4]*ui.Bitmap{contentBM, maskBM},
		})
		return
	}
	if maskBM != nil && maskMode > 0.5 {
		vals := sh.maskOnly.NewValues()
		vals.Float(sh.maskOnly.Uniform("MaskMode"), maskMode)
		vals.Float(sh.maskOnly.Uniform("Opacity"), opacity)
		sh.maskOnly.Draw(painter, dstRect, shader.Options{
			Values: vals,
			Images: [4]*ui.Bitmap{contentBM, maskBM},
		})
		return
	}
	bw, bh := contentBM.Size()
	painter.ImageRegion(contentBM, ui.Rect{W: float32(bw), H: float32(bh)}, dstRect, ui.ImageOptions{
		Tint: style.RGBA(255, 255, 255, opacity),
	})
}

// paintDrawCmdGPU renders a Canvas2D command or group with Blur or W3C Blend Mode directly on the GPU.
func (p *Project) paintDrawCmdGPU(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64, curM ui.Matrix) {
	blend := cmd.Blend
	blurR := cmd.Blur
	if cmd.Group != nil {
		if cmd.Group.Blend != "" {
			blend = cmd.Group.Blend
		}
		if cmd.Group.Blur > blurR {
			blurR = cmd.Group.Blur
		}
	}

	// Zero-FBO analytical Gaussian shader fast-path for blurred solid Box / RoundRect / Circle / Ellipse fills.
	if blurR > 0.35 && !isSpecialBlend(blend) && cmd.Op == "fill" && cmd.Shadow == nil && paintAnalyticalSoftFill(painter, cmd, scale, alpha, blurR) {
		return
	}
	// Zero-FBO direct backdropSample SDF blend shader for unblurred solid shapes & 2-point segments.
	if blurR <= 0.35 && isSpecialBlend(blend) && cmd.Shadow == nil && paintAnalyticalDirectBlend(painter, cmd, scale, alpha, blendModeCode(blend)) {
		return
	}

	hiDPI := max(float32(1), painter.Scale())
	stageDIPW := float32(max(1, p.Stage.Width)) * scale
	stageDIPH := float32(max(1, p.Stage.Height)) * scale

	cropRect := ui.Rect{W: stageDIPW, H: stageDIPH}
	if lb, ok := drawCmdLocalBounds(cmd); ok {
		padLog := blurR*3.2 + cmd.LineWidth*0.6 + 6
		x0 := float32(lb[0]-padLog) * scale
		y0 := float32(lb[1]-padLog) * scale
		x1 := float32(lb[2]+padLog) * scale
		y1 := float32(lb[3]+padLog) * scale
		corners := [4][2]float32{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
		minX, minY := float32(1e9), float32(1e9)
		maxX, maxY := float32(-1e9), float32(-1e9)
		for _, c := range corners {
			tx := curM.A*c[0] + curM.C*c[1] + curM.X
			ty := curM.B*c[0] + curM.D*c[1] + curM.Y
			minX, maxX = min(minX, tx), max(maxX, tx)
			minY, maxY = min(minY, ty), max(maxY, ty)
		}
		cx0 := max(0, float32(math.Floor(float64(minX))))
		cy0 := max(0, float32(math.Floor(float64(minY))))
		cx1 := min(stageDIPW, float32(math.Ceil(float64(maxX))))
		cy1 := min(stageDIPH, float32(math.Ceil(float64(maxY))))
		if cx1 <= cx0+0.5 || cy1 <= cy0+0.5 {
			return
		}
		cropRect = ui.Rect{X: cx0, Y: cy0, W: cx1 - cx0, H: cy1 - cy0}
	}

	mScale := float32(math.Max(math.Hypot(float64(curM.A), float64(curM.B)), math.Hypot(float64(curM.C), float64(curM.D))))
	if mScale <= 0 {
		mScale = 1
	}
	blurPxFull := float32(blurR) * scale * mScale * hiDPI
	fboScale := hiDPI
	// Large Gaussian blurs are band-limited far below 0.5x Nyquist; rendering & blurring at 0.5x FBO
	// scale cuts pixel fill 4x and halves blur cascade passes with hardware bilinear upsampling.
	if blurPxFull >= 8.0 {
		fboScale = hiDPI * 0.5
	}

	pixW := max(8, int(math.Ceil(float64(cropRect.W*fboScale))))
	pixH := max(8, int(math.Ceil(float64(cropRect.H*fboScale))))

	clean := *cmd
	clean.Blend = ""
	clean.Blur = 0
	if clean.Group != nil {
		gc := *clean.Group
		gc.Blend = ""
		gc.Blur = 0
		clean.Group = &gc
	}

	scaledM := curM
	if fboScale != 1 {
		scaledM = ui.Scaling(1/fboScale, 1/fboScale).Then(curM).Then(ui.Scaling(fboScale, fboScale))
	}
	if cropRect.X != 0 || cropRect.Y != 0 {
		scaledM = scaledM.Then(ui.Translation(-cropRect.X*fboScale, -cropRect.Y*fboScale))
	}

	cv := p.allocFXCanvas(pixW, pixH)
	cv.Draw(painter, func(cp *ui.Painter) {
		if scaledM == ui.Identity {
			p.execDrawCmdList(cp, []DrawCmd{clean}, scale*fboScale, alpha, ui.Identity)
		} else {
			cp.Transform(scaledM, func() {
				p.execDrawCmdList(cp, []DrawCmd{clean}, scale*fboScale, alpha, scaledM)
			})
		}
	})
	if blurR > 0.35 {
		cv = p.gpuBlurCanvas(painter, cv, float32(blurR)*scale*mScale*fboScale)
	}
	bCode := blendModeCode(blend)
	drawOut := func() {
		p.gpuCompositeBitmap(painter, cropRect, cv.Bitmap(), nil, 0, bCode, 1.0)
	}
	if curM != ui.Identity {
		if inv, ok := invertMatrix2D(curM); ok {
			painter.Transform(inv, drawOut)
			return
		}
	}
	drawOut()
}

func paintAnalyticalSoftFill(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha, blurR float64) bool {
	if cmd.Path == nil || cmd.Paint == nil || cmd.Paint.Kind != "color" {
		return false
	}
	col, ok := motionPaintSolidColor(cmd.Paint)
	if !ok {
		return false
	}
	effA := alpha
	if cmd.Alpha > 0 && cmd.Alpha < 1 {
		effA *= cmd.Alpha
	}
	finalA := clamp01(col.A * effA)
	if finalA <= 0.002 {
		return true
	}
	var rx, ry, rw, rh, rad float32
	switch {
	case cmd.Path.Box != nil:
		b := *cmd.Path.Box
		rx, ry, rw, rh = float32(b[0])*scale, float32(b[1])*scale, float32(b[2])*scale, float32(b[3])*scale
	case cmd.Path.RoundRect != nil:
		b := *cmd.Path.RoundRect
		rx, ry, rw, rh, rad = float32(b[0])*scale, float32(b[1])*scale, float32(b[2])*scale, float32(b[3])*scale, float32(b[4])*scale
	case cmd.Path.Circle != nil:
		c := *cmd.Path.Circle
		cr := float32(c[2]) * scale
		rx, ry, rw, rh, rad = float32(c[0])*scale-cr, float32(c[1])*scale-cr, cr*2, cr*2, cr
	case cmd.Path.Ellipse != nil:
		e := *cmd.Path.Ellipse
		erx, ery := float32(e[2])*scale, float32(e[3])*scale
		if erx <= 0 || ery <= 0 {
			return true
		}
		sh, err := getFXShaders()
		if err != nil || sh == nil || sh.softRect == nil {
			return false
		}
		ecx, ecy := float32(e[0])*scale, float32(e[1])*scale
		sigma := max(float32(0.35), float32(blurR)*scale*0.65)
		pad := sigma*3.2 + 2
		painter.Transform(ui.Translation(-ecx, -ecy).Then(ui.Scaling(1, ery/erx)).Then(ui.Translation(ecx, ecy)), func() {
			dst := ui.Rect{X: ecx - erx - pad, Y: ecy - erx - pad, W: (erx + pad) * 2, H: (erx + pad) * 2}
			vals := sh.softRect.NewValues()
			vals.Vec4(sh.softRect.Uniform("Color"), float32(col.R), float32(col.G), float32(col.B), float32(finalA))
			vals.Vec2(sh.softRect.Uniform("HalfSize"), erx, erx)
			vals.Vec2(sh.softRect.Uniform("Params"), erx, sigma)
			sh.softRect.Draw(painter, dst, shader.Options{Values: vals})
		})
		return true
	default:
		return false
	}
	if rw <= 0 || rh <= 0 {
		return true
	}
	sh, err := getFXShaders()
	if err != nil || sh == nil || sh.softRect == nil {
		return false
	}
	sigma := max(float32(0.35), float32(blurR)*scale*0.65)
	pad := sigma*3.2 + 2
	dst := ui.Rect{X: rx - pad, Y: ry - pad, W: rw + pad*2, H: rh + pad*2}
	vals := sh.softRect.NewValues()
	vals.Vec4(sh.softRect.Uniform("Color"), float32(col.R), float32(col.G), float32(col.B), float32(finalA))
	vals.Vec2(sh.softRect.Uniform("HalfSize"), rw*0.5, rh*0.5)
	vals.Vec2(sh.softRect.Uniform("Params"), min(rad, min(rw, rh)*0.5), sigma)
	sh.softRect.Draw(painter, dst, shader.Options{Values: vals})
	return true
}

func paintAnalyticalDirectBlend(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64, bCode int) bool {
	if bCode <= 0 || bCode == 8 || bCode == 9 || cmd.Path == nil || cmd.Paint == nil || cmd.Paint.Kind != "color" {
		return false
	}
	col, ok := motionPaintSolidColor(cmd.Paint)
	if !ok {
		return false
	}
	effA := alpha
	if cmd.Alpha > 0 && cmd.Alpha < 1 {
		effA *= cmd.Alpha
	}
	finalA := clamp01(col.A * effA)
	if finalA <= 0.002 {
		return true
	}
	sh, err := getFXShaders()
	if err != nil || sh == nil || sh.directBlend == nil {
		return false
	}
	const aaPad float32 = 2.0
	switch cmd.Op {
	case "fill":
		var dst ui.Rect
		var kind float32
		var geom [4]float32
		switch {
		case cmd.Path.Box != nil:
			b := *cmd.Path.Box
			w, h := float32(b[2])*scale, float32(b[3])*scale
			if w <= 0 || h <= 0 {
				return true
			}
			dst = ui.Rect{X: float32(b[0])*scale - aaPad, Y: float32(b[1])*scale - aaPad, W: w + aaPad*2, H: h + aaPad*2}
			geom = [4]float32{w * 0.5, h * 0.5, 0, 0}
		case cmd.Path.RoundRect != nil:
			b := *cmd.Path.RoundRect
			w, h := float32(b[2])*scale, float32(b[3])*scale
			if w <= 0 || h <= 0 {
				return true
			}
			rad := min(float32(b[4])*scale, min(w, h)*0.5)
			dst = ui.Rect{X: float32(b[0])*scale - aaPad, Y: float32(b[1])*scale - aaPad, W: w + aaPad*2, H: h + aaPad*2}
			geom = [4]float32{w * 0.5, h * 0.5, rad, 0}
		case cmd.Path.Circle != nil:
			c := *cmd.Path.Circle
			r := float32(c[2]) * scale
			if r <= 0 {
				return true
			}
			dst = ui.Rect{X: float32(c[0])*scale - r - aaPad, Y: float32(c[1])*scale - r - aaPad, W: (r + aaPad) * 2, H: (r + aaPad) * 2}
			geom = [4]float32{r, r, r, 0}
		case cmd.Path.Ellipse != nil:
			e := *cmd.Path.Ellipse
			rx, ry := float32(e[2])*scale, float32(e[3])*scale
			if rx <= 0 || ry <= 0 {
				return true
			}
			kind = 1.0
			dst = ui.Rect{X: float32(e[0])*scale - rx - aaPad, Y: float32(e[1])*scale - ry - aaPad, W: (rx + aaPad) * 2, H: (ry + aaPad) * 2}
			geom = [4]float32{rx, ry, 0, 0}
		default:
			return false
		}
		vals := sh.directBlend.NewValues()
		vals.Vec4(sh.directBlend.Uniform("Color"), float32(col.R), float32(col.G), float32(col.B), float32(finalA))
		vals.Vec4(sh.directBlend.Uniform("Geom"), geom[0], geom[1], geom[2], geom[3])
		vals.Vec2(sh.directBlend.Uniform("Params"), kind, float32(bCode))
		sh.directBlend.Draw(painter, dst, shader.Options{Values: vals})
		return true

	case "stroke":
		if cmd.LineWidth <= 0 || len(cmd.Dash) >= 2 || cmd.Path.D == "" {
			return false
		}
		pts, _, pok := parseMLPolylinePoints(cmd.Path.D, scale)
		if !pok || len(pts) != 2 {
			return false
		}
		hw := float32(cmd.LineWidth) * scale * 0.5
		capKind := float32(1.0) // butt
		switch strings.ToLower(cmd.LineCap) {
		case "round":
			capKind = 0.0
		case "square":
			capKind = 2.0
		}
		pad := hw + aaPad
		x0, y0 := min(pts[0][0], pts[1][0])-pad, min(pts[0][1], pts[1][1])-pad
		x1, y1 := max(pts[0][0], pts[1][0])+pad, max(pts[0][1], pts[1][1])+pad
		dst := ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
		vals := sh.directBlend.NewValues()
		vals.Vec4(sh.directBlend.Uniform("Color"), float32(col.R), float32(col.G), float32(col.B), float32(finalA))
		vals.Vec4(sh.directBlend.Uniform("Geom"), hw, capKind, 0, 0)
		vals.Vec4(sh.directBlend.Uniform("SegAB"), pts[0][0]-x0, pts[0][1]-y0, pts[1][0]-x0, pts[1][1]-y0)
		vals.Vec2(sh.directBlend.Uniform("Params"), 2.0, float32(bCode))
		sh.directBlend.Draw(painter, dst, shader.Options{Values: vals})
		return true
	}
	return false
}
