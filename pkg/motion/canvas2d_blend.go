package motion

import (
	"image"
	"math"
	"strings"

	"github.com/egoist/mygo/plugins/render"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func isSpecialBlend(b string) bool {
	switch strings.ToLower(strings.TrimSpace(b)) {
	case "multiply", "screen", "lighter", "add", "overlay", "hard-light", "lighten", "darken", "source-in", "destination-out":
		return true
	}
	return false
}

func cmdNeedsPrecomp(c *DrawCmd) bool {
	if isSpecialBlend(c.Blend) || c.Blur > 0.5 {
		return true
	}
	if c.Group != nil && (isSpecialBlend(c.Group.Blend) || c.Group.Blur > 0.5) {
		return true
	}
	for i := range c.Children {
		if cmdNeedsPrecomp(&c.Children[i]) {
			return true
		}
	}
	return false
}

func cmdsNeedPrecomp(cmds []DrawCmd) bool {
	for i := range cmds {
		if cmdNeedsPrecomp(&cmds[i]) {
			return true
		}
	}
	return false
}

func (p *Project) precompositeReactiveFrame(frame *ReactiveFrame, outW, outH int) {
	if p == nil || frame == nil || outW <= 0 || outH <= 0 || paintingActive.Load() != 0 {
		return
	}
	stageW := max(1, frame.Width)
	stageH := max(1, frame.Height)
	scale := float32(outW) / float32(stageW)
	var walk func(n *ReactiveNode)
	walk = func(n *ReactiveNode) {
		if n == nil {
			return
		}
		if nodeNeedsFXPrecomp(n) {
			p.precompositeNodeFX(n, outW, outH, scale)
			return
		}
		if n.Kind == "canvas2d" && len(n.DrawCmds) > 0 && cmdsNeedPrecomp(n.DrawCmds) {
			dst := image.NewRGBA(image.Rect(0, 0, outW, outH))
			p.compositeCmdSlice(dst, n.DrawCmds, outW, outH, scale, ui.Identity, 1.0)
			n.DrawCmds = []DrawCmd{{
				Op:            "precomp",
				PrecompBitmap: ui.NewBitmap(dst),
				DW:            float64(stageW),
				DH:            float64(stageH),
			}}
			return
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	for i := range frame.Layers {
		walk(frame.Layers[i].Root)
	}
}

func (p *Project) renderBatchRGBA(cmds []DrawCmd, w, h int, scale float32, curM ui.Matrix, alpha float64) *image.RGBA {
	if len(cmds) == 0 {
		return nil
	}
	tmp := &Project{Dir: p.Dir, gpuBox: p.gpuBox, videoCache: p.videoCache}
	comp := render.Composition{
		Width:       w,
		Height:      h,
		FPS:         60,
		Frames:      1,
		Transparent: true,
		View: func(_ render.Frame) {
			ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Draw(func(painter *ui.Painter, _ ui.Rect) {
				if curM == ui.Identity {
					tmp.execDrawCmdList(painter, cmds, scale, alpha, ui.Identity)
				} else {
					painter.Transform(curM, func() {
						tmp.execDrawCmdList(painter, cmds, scale, alpha, curM)
					})
				}
			})
		},
	}
	img, err := render.Still(comp, 0, render.Options{})
	if err != nil {
		return nil
	}
	return img
}

func (p *Project) compositeCmdSlice(dst *image.RGBA, cmds []DrawCmd, w, h int, scale float32, curM ui.Matrix, alpha float64) {
	var batch []DrawCmd
	flush := func() {
		if len(batch) == 0 {
			return
		}
		if src := p.renderBatchRGBA(batch, w, h, scale, curM, alpha); src != nil {
			blendRGBA(dst, src, "source-over")
		}
		batch = batch[:0]
	}

	for i := range cmds {
		c := cmds[i]
		if !cmdNeedsPrecomp(&c) {
			batch = append(batch, c)
			continue
		}
		flush()

		// Determine this command's own blend & blur
		blend := strings.ToLower(strings.TrimSpace(c.Blend))
		blurR := c.Blur
		if c.Group != nil {
			if c.Group.Blend != "" {
				blend = strings.ToLower(strings.TrimSpace(c.Group.Blend))
			}
			if c.Group.Blur > blurR {
				blurR = c.Group.Blur
			}
		}

		// Case 1: Group with nested special blends/blurs (not itself blended/blurred, or also blended/blurred)
		if c.Op == "group" && c.Group != nil && len(c.Children) > 0 && !isSpecialBlend(blend) && blurR <= 0.5 && c.Group.Clip == nil {
			g := c.Group
			nextAlpha := alpha
			if g.HasAlpha {
				nextAlpha *= clamp01(g.Alpha)
			}
			if nextAlpha <= 0.002 {
				continue
			}
			m, ok := motionGroupMatrix(g, scale)
			if !ok {
				continue
			}
			nextM := m.Then(curM)
			if g.Reset {
				nextM = m
			}
			p.compositeCmdSlice(dst, c.Children, w, h, scale, nextM, nextAlpha)
			continue
		}

		// Case 2: Command/group has its own special blend or blur -> render into offscreen RGBA, blur, blend onto dst.
		clean := c
		clean.Blend = ""
		clean.Blur = 0
		if clean.Group != nil {
			gCopy := *clean.Group
			gCopy.Blend = ""
			gCopy.Blur = 0
			clean.Group = &gCopy
		}
		var src *image.RGBA
		if clean.Op == "group" && clean.Group != nil && cmdsNeedPrecomp(clean.Children) && clean.Group.Clip == nil {
			src = image.NewRGBA(image.Rect(0, 0, w, h))
			m, ok := motionGroupMatrix(clean.Group, scale)
			if ok {
				nextM := m.Then(curM)
				if clean.Group.Reset {
					nextM = m
				}
				na := alpha
				if clean.Group.HasAlpha {
					na *= clamp01(clean.Group.Alpha)
				}
				p.compositeCmdSlice(src, clean.Children, w, h, scale, nextM, na)
			}
		} else {
			src = p.renderBatchRGBA([]DrawCmd{clean}, w, h, scale, curM, alpha)
		}
		if src == nil {
			continue
		}
		if blurR > 0.5 {
			rPx := int(math.Round(blurR * float64(scale)))
			if rPx > 0 {
				boxBlurRGBA(src, rPx)
			}
		}
		if blend == "" {
			blend = "source-over"
		}
		blendRGBA(dst, src, blend)
	}
	flush()
}

func blendChannel(mode string, db, sb float64) float64 {
	switch mode {
	case "multiply":
		return db * sb
	case "screen":
		return db + sb - db*sb
	case "overlay":
		if db <= 0.5 {
			return 2 * db * sb
		}
		return 1 - 2*(1-db)*(1-sb)
	case "hard-light":
		if sb <= 0.5 {
			return 2 * db * sb
		}
		return 1 - 2*(1-db)*(1-sb)
	case "lighten":
		if sb > db {
			return sb
		}
		return db
	case "darken":
		if sb < db {
			return sb
		}
		return db
	default:
		return sb
	}
}

func blendRGBA(dst, src *image.RGBA, mode string) {
	n := min(len(dst.Pix), len(src.Pix))
	for i := 0; i < n; i += 4 {
		sa := float64(src.Pix[i+3]) / 255.0
		if sa <= 0 && mode != "source-in" {
			continue
		}
		sr := float64(src.Pix[i]) / 255.0
		sg := float64(src.Pix[i+1]) / 255.0
		sb := float64(src.Pix[i+2]) / 255.0
		dr := float64(dst.Pix[i]) / 255.0
		dg := float64(dst.Pix[i+1]) / 255.0
		db := float64(dst.Pix[i+2]) / 255.0
		da := float64(dst.Pix[i+3]) / 255.0

		var outR, outG, outB, outA float64
		switch mode {
		case "source-over", "normal":
			inv := 1.0 - sa
			outR, outG, outB, outA = sr+dr*inv, sg+dg*inv, sb+db*inv, sa+da*inv
		case "lighter", "add":
			outR, outG, outB, outA = min(1, sr+dr), min(1, sg+dg), min(1, sb+db), min(1, sa+da)
		case "source-in":
			outR, outG, outB, outA = sr*da, sg*da, sb*da, sa*da
		case "destination-out":
			inv := 1.0 - sa
			outR, outG, outB, outA = dr*inv, dg*inv, db*inv, da*inv
		default:
			// Separable W3C blend modes on premultiplied RGBA
			scR, scG, scB := 0.0, 0.0, 0.0
			if sa > 1e-6 {
				scR, scG, scB = min(1, sr/sa), min(1, sg/sa), min(1, sb/sa)
			}
			dcR, dcG, dcB := 0.0, 0.0, 0.0
			if da > 1e-6 {
				dcR, dcG, dcB = min(1, dr/da), min(1, dg/da), min(1, db/da)
			}
			bR := blendChannel(mode, dcR, scR)
			bG := blendChannel(mode, dcG, scG)
			bB := blendChannel(mode, dcB, scB)
			// Premultiplied W3C formula: Co = (1-da)*Cs_pm + (1-sa)*Cd_pm + sa*da*B(Cd, Cs)
			sada := sa * da
			outR = (1-da)*sr + (1-sa)*dr + sada*bR
			outG = (1-da)*sg + (1-sa)*dg + sada*bG
			outB = (1-da)*sb + (1-sa)*db + sada*bB
			outA = sa + da*(1-sa)
		}
		dst.Pix[i] = uint8(math.Round(clamp01(outR) * 255))
		dst.Pix[i+1] = uint8(math.Round(clamp01(outG) * 255))
		dst.Pix[i+2] = uint8(math.Round(clamp01(outB) * 255))
		dst.Pix[i+3] = uint8(math.Round(clamp01(outA) * 255))
	}
}

func boxBlurRGBA(img *image.RGBA, radius int) {
	if radius <= 0 {
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 1 || h <= 1 {
		return
	}
	r := min(radius, max(w, h)/2)
	tmp := make([]byte, len(img.Pix))
	// 3-pass box blur approximates Gaussian blur closely in O(W*H).
	for range 3 {
		pr := max(1, int(math.Round(float64(r)*0.55)))
		// Horizontal pass -> tmp
		div := 2*pr + 1
		for y := range h {
			row := y * img.Stride
			var sr, sg, sb, sa int
			for k := -pr; k <= pr; k++ {
				x := min(w-1, max(0, k))
				o := row + x*4
				sr += int(img.Pix[o])
				sg += int(img.Pix[o+1])
				sb += int(img.Pix[o+2])
				sa += int(img.Pix[o+3])
			}
			for x := range w {
				o := row + x*4
				tmp[o] = uint8(sr / div)
				tmp[o+1] = uint8(sg / div)
				tmp[o+2] = uint8(sb / div)
				tmp[o+3] = uint8(sa / div)
				addX := min(w-1, x+pr+1)
				subX := max(0, x-pr)
				ao, so := row+addX*4, row+subX*4
				sr += int(img.Pix[ao]) - int(img.Pix[so])
				sg += int(img.Pix[ao+1]) - int(img.Pix[so+1])
				sb += int(img.Pix[ao+2]) - int(img.Pix[so+2])
				sa += int(img.Pix[ao+3]) - int(img.Pix[so+3])
			}
		}
		// Vertical pass -> img.Pix
		for x := range w {
			var sr, sg, sb, sa int
			for k := -pr; k <= pr; k++ {
				y := min(h-1, max(0, k))
				o := y*img.Stride + x*4
				sr += int(tmp[o])
				sg += int(tmp[o+1])
				sb += int(tmp[o+2])
				sa += int(tmp[o+3])
			}
			for y := range h {
				o := y*img.Stride + x*4
				img.Pix[o] = uint8(sr / div)
				img.Pix[o+1] = uint8(sg / div)
				img.Pix[o+2] = uint8(sb / div)
				img.Pix[o+3] = uint8(sa / div)
				addY := min(h-1, y+pr+1)
				subY := max(0, y-pr)
				ao, so := addY*img.Stride+x*4, subY*img.Stride+x*4
				sr += int(tmp[ao]) - int(tmp[so])
				sg += int(tmp[ao+1]) - int(tmp[so+1])
				sb += int(tmp[ao+2]) - int(tmp[so+2])
				sa += int(tmp[ao+3]) - int(tmp[so+3])
			}
		}
	}
}
