package motion

import (
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (p *Project) loadCachedBitmap(src string, pixelated bool) *ui.Bitmap {
	key := src
	if pixelated {
		key = "pix:" + src
	}
	p.assetMu.Lock()
	if p.bitmaps == nil {
		p.bitmaps = make(map[string]*ui.Bitmap)
	}
	if bm, ok := p.bitmaps[key]; ok {
		p.assetMu.Unlock()
		return bm
	}
	base, hasBase := p.bitmaps[src]
	p.assetMu.Unlock()

	if !hasBase {
		data, err := readAssetOrDataURI(p.Dir, src)
		if err != nil {
			return nil
		}
		var decoded *ui.Bitmap
		if strings.HasSuffix(strings.ToLower(src), ".svg") {
			if svgDoc, sErr := ui.ParseSVG(data); sErr == nil && svgDoc != nil {
				sw, sh := svgDoc.Size()
				iw, ih := max(64, int(math.Round(float64(sw)))), max(64, int(math.Round(float64(sh))))
				decoded = ui.NewBitmap(svgDoc.Image(iw, ih, nil))
			}
		} else {
			decoded, err = ui.DecodeBitmap(data)
			if err != nil {
				return nil
			}
		}
		if decoded == nil {
			return nil
		}
		p.assetMu.Lock()
		if p.closed.Load() || p.bitmaps == nil {
			p.assetMu.Unlock()
			return decoded
		}
		if existing, ok := p.bitmaps[src]; ok {
			base = existing
		} else {
			p.bitmaps[src] = decoded
			base = decoded
		}
		p.assetMu.Unlock()
	}
	if pixelated {
		p.assetMu.Lock()
		defer p.assetMu.Unlock()
		if p.bitmaps == nil {
			return base.Pixelated()
		}
		if existing, ok := p.bitmaps[key]; ok {
			return existing
		}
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
	if len(p.svgPaths) >= 4096 {
		clear(p.svgPaths)
	}
	p.svgPaths[d] = parsed
	return parsed
}

func (p *Project) paintReactive(painter *ui.Painter, viewport ui.Rect, tSecs float64) {
	frame, err := p.evalReactiveFrame(tSecs, false)
	if err != nil || frame == nil {
		return
	}
	p.paintReactiveFrame(painter, viewport, frame, tSecs)
}

func (p *Project) paintReactiveFrame(painter *ui.Painter, viewport ui.Rect, frame *ReactiveFrame, tSecs float64) {
	p.paintReactiveFrameMode(painter, viewport, frame, tSecs, false)
}

func (p *Project) paintReactiveFrameMode(painter *ui.Painter, viewport ui.Rect, frame *ReactiveFrame, tSecs float64, live bool) {
	if frame == nil {
		return
	}
	p.paintMu.Lock()
	defer p.paintMu.Unlock()
	prevLive := p.livePaintMode
	p.livePaintMode = live
	defer func() { p.livePaintMode = prevLive }()

	p.resetFXCanvasArena()

	sw := float32(nonZero(frame.Width, float64(max(1, p.Stage.Width))))
	sh := float32(nonZero(frame.Height, float64(max(1, p.Stage.Height))))
	scale := min(viewport.W/sw, viewport.H/sh)
	if scale <= 0 {
		scale = 1
	}
	if live {
		p.flushPredecodedVideoBitmaps()
	} else {
		p.predecodeReactiveVideos(frame)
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
		rad := float32(n.Radii[0]) * scale
		has25D := math.Abs(n.RotateX) > 1e-3 || math.Abs(n.RotateY) > 1e-3
		if len(n.Effects) > 0 && !has25D {
			p.paintNodeFrostedGlass(painter, r, rad, scale, n.Effects, alpha)
		}
		if nodeNeedsGPUCompositor(n) {
			p.paintReactiveNodeGPU(painter, n, scale, alpha, sat)
			return
		}
		p.paintReactiveNodeContent(painter, n, scale, alpha, sat)
	})
}

func (p *Project) paintReactiveNodeContent(painter *ui.Painter, n *ReactiveNode, scale float32, alpha, sat float64) {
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
				if w <= 0 || h <= 0 {
					return
				}
				paintReactiveShadows(painter, r, rad, n.Shadows, scale, alpha)
				if n.LinearGrad != nil {
					paintReactiveLinearGrad(painter, r, rad, n.LinearGrad, alpha)
					return
				}
				if n.RadialGrad != nil {
					paintReactiveRadialGrad(painter, r, rad, n.RadialGrad, alpha)
					return
				}
				if !hasFill {
					return
				}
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
					if n.End <= n.Start {
						return
					}
					if n.Start > 0 || n.End < 1 {
						// Trim mutates the path. Keep the cached geometry shared and untrimmed.
						local := *path
						path = local.Trim(float32(n.Start), float32(n.End))
					}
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
			p.paintReactiveShader(painter, r, n.ShaderKind, n.ShaderData, rad)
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
