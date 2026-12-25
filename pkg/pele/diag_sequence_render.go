package pele

import (
	"fmt"
	"math"
	"strings"
)

// --- Sequence Renderer ---

func (db *seqDb) Render(ctx *renderContext) (intRendered, *Error) {
	size := 14.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	pad := 16.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	actorMargin := clampPositiveOpt(ctx.Config.Sequence.ActorMargin, 50.0)
	actorWDefault := clampPositiveOpt(ctx.Config.Sequence.Width, 120.0)
	actorH := clampPositiveOpt(ctx.Config.Sequence.Height, 44.0)
	msgMargin := clampPositiveOpt(ctx.Config.Sequence.MessageMargin, 38.0)
	mirrorActors := true
	if ctx.Config.Sequence.MirrorActors != nil {
		mirrorActors = *ctx.Config.Sequence.MirrorActors
	}
	showSeqNums := ctx.Config.Sequence.ShowSequenceNumbers || db.Autonumber
	msgMeasurer := ctx.Measurer
	if ctx.Options != nil && ctx.Options.HasMonospace(MonoMessages) {
		msgMeasurer = monoMeasurer{Inner: ctx.Measurer}
	}

	if len(db.Actors) == 0 {
		w := 200.0
		h := 80.0
		return ctx.FinishPlain("sequence", w, h, size, accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, ""), nil
	}

	// Measure actor widths.
	nActors := len(db.Actors)
	actorIdx := make(map[string]int, nActors)
	actorLabels := make([]intLabel, nActors)
	actorWidths := make([]float64, nActors)
	for i, a := range db.Actors {
		actorIdx[a.ID] = i
		lbl := layoutLabel(a.Description, false, ctx.Measurer, size, 240.0, TextStyleNone, ctx.Icons, ctx.Math)
		actorLabels[i] = lbl
		w := math.Max(actorWDefault, lbl.Width+28.0)
		if a.ActorType == "actor" {
			w = math.Max(w, 60.0)
		}
		actorWidths[i] = w
	}

	// Compute actor X centers, respecting minimum message widths between adjacent actors.
	gaps := make([]float64, nActors)
	for i := 1; i < nActors; i++ {
		gaps[i] = actorWidths[i-1]/2.0 + actorMargin + actorWidths[i]/2.0
	}
	for _, item := range db.Items {
		if item.Kind == seqItemMessage && item.From != item.To {
			fi, ok1 := actorIdx[item.From]
			ti, ok2 := actorIdx[item.To]
			if ok1 && ok2 {
				lo, hi := fi, ti
				if lo > hi {
					lo, hi = hi, lo
				}
				lbl := layoutLabel(item.Text, false, msgMeasurer, size, 320.0, TextStyleNone, ctx.Icons, ctx.Math)
				need := lbl.Width + 44.0
				span := 0.0
				for k := lo + 1; k <= hi; k++ {
					span += gaps[k]
				}
				if need > span {
					extra := (need - span) / float64(hi-lo)
					for k := lo + 1; k <= hi; k++ {
						gaps[k] += extra
					}
				}
			}
		}
	}

	actorX := make([]float64, nActors)
	curX := pad + actorWidths[0]/2.0 + 20.0
	actorX[0] = curX
	for i := 1; i < nActors; i++ {
		curX += gaps[i]
		actorX[i] = curX
	}
	rightMost := actorX[nActors-1] + actorWidths[nActors-1]/2.0 + 30.0

	titleLbl := titleLabel(db.Title, ctx.Measurer, size+2.0, 4000.0)
	y := pad
	if titleLbl.Height > 0 {
		y += titleLbl.Height + 16.0
	}
	boxHeaderRoom := 0.0
	if len(db.Boxes) > 0 {
		boxHeaderRoom = 26.0
		y += boxHeaderRoom
	}

	topActorY := y
	y += actorH + 20.0

	// Walk items to lay out Y coordinates, activations, blocks, messages, notes.
	type activeBar struct {
		actor  int
		depth  int
		startY float64
		endY   float64
	}
	type blockBox struct {
		kind     string
		label    string
		color    string
		startY   float64
		endY     float64
		dividers []struct {
			y     float64
			label string
		}
		depth int
	}

	var activeStacks = make([][]activeBar, nActors)
	var finishedBars []activeBar
	var blockStack []*blockBox
	var finishedBlocks []*blockBox

	var msgSVG, noteSVG strings.Builder
	seqNum := 1
	seqStep := 1
	numberingOn := showSeqNums

	for _, item := range db.Items {
		switch item.Kind {
		case seqItemAutonumber:
			numberingOn = item.NumVisible
			if item.NumStart > 0 {
				seqNum = item.NumStart
			}
			if item.NumStep > 0 {
				seqStep = item.NumStep
			}
		case seqItemActivate:
			if ai, ok := actorIdx[item.From]; ok {
				activeStacks[ai] = append(activeStacks[ai], activeBar{actor: ai, depth: len(activeStacks[ai]), startY: y})
			}
		case seqItemDeactivate:
			if ai, ok := actorIdx[item.From]; ok && len(activeStacks[ai]) > 0 {
				bar := activeStacks[ai][len(activeStacks[ai])-1]
				activeStacks[ai] = activeStacks[ai][:len(activeStacks[ai])-1]
				bar.endY = y
				finishedBars = append(finishedBars, bar)
			}
		case seqItemBlockStart:
			b := &blockBox{kind: item.BlockKind, label: item.Text, color: item.BlockColor, startY: y, depth: len(blockStack)}
			blockStack = append(blockStack, b)
			y += 28.0
		case seqItemBlockBranch:
			if len(blockStack) > 0 {
				top := blockStack[len(blockStack)-1]
				top.dividers = append(top.dividers, struct {
					y     float64
					label string
				}{y: y, label: item.Text})
				y += 26.0
			}
		case seqItemBlockEnd:
			if len(blockStack) > 0 {
				top := blockStack[len(blockStack)-1]
				blockStack = blockStack[:len(blockStack)-1]
				top.endY = y + 8.0
				finishedBlocks = append(finishedBlocks, top)
				y += 18.0
			}
		case seqItemNote:
			lbl := layoutLabel(item.Text, false, ctx.Measurer, size-1.0, 220.0, TextStyleNone, ctx.Icons, ctx.Math)
			nw := math.Max(lbl.Width+20.0, 60.0)
			nh := math.Max(lbl.Height+14.0, 28.0)
			fi := actorIdx[item.From]
			ti := actorIdx[item.To]
			var nx float64
			switch item.Placement {
			case seqNoteLeft:
				nx = actorX[fi] - nw - 14.0
			case seqNoteRight:
				nx = actorX[fi] + 14.0
			case seqNoteOver:
				loX := math.Min(actorX[fi], actorX[ti])
				hiX := math.Max(actorX[fi], actorX[ti])
				if fi != ti {
					nw = math.Max(nw, (hiX-loX)+60.0)
				}
				nx = (loX+hiX)/2.0 - nw/2.0
			}
			if nx+nw+pad > rightMost {
				rightMost = nx + nw + pad
			}
			noteSVG.WriteString(fmt.Sprintf(
				`<g class="pele-note"><rect %s rx="3" fill="%s" stroke="%s"/>%s</g>`,
				rectBox(nx, y, nw, nh), ctx.Theme.SurfaceAlt(), ctx.Theme.Border(),
				labelSVG(&lbl, nx+nw/2.0, y+nh/2.0, "", ctx.Theme, ctx.Icons),
			))
			y += nh + 14.0
		case seqItemMessage:
			fi := actorIdx[item.From]
			ti := actorIdx[item.To]
			displayText := item.Text
			if numberingOn {
				displayText = fmt.Sprintf("%d. %s", seqNum, item.Text)
				seqNum += seqStep
			}
			lbl := layoutLabel(displayText, false, msgMeasurer, size, 320.0, TextStyleNone, ctx.Icons, ctx.Math)
			x1 := actorX[fi]
			x2 := actorX[ti]
			dashed := item.Arrow == seqDottedArrow || item.Arrow == seqDottedLine || item.Arrow == seqDottedCross || item.Arrow == seqDottedOpen || item.Arrow == seqBidirDotted
			dashAttr := ""
			if dashed {
				dashAttr = ` stroke-dasharray="4 3"`
			}
			if fi == ti {
				// Self message loop
				loopW := 42.0
				loopH := 28.0
				lblY := y + lbl.Height/2.0
				y += math.Max(lbl.Height+6.0, 18.0)
				d := fmt.Sprintf("M%s,%sH%sV%sH%s", intNum(x1), intNum(y), intNum(x1+loopW), intNum(y+loopH), intNum(x1))
				arrowEnd := seqEndMarker(item.Arrow)
				mk := marker(arrowEnd, x1, y+loopH, -1, 0, ctx.Theme.Line(), ctx.Theme.Bg())
				msgSVG.WriteString(fmt.Sprintf(`<g class="pele-edge" data-id="%s"><path d="%s" fill="none" stroke="%s"%s/>%s%s</g>`,
					escText(item.ID), d, ctx.Theme.Line(), dashAttr, mk,
					labelSVG(&lbl, x1+loopW/2.0, lblY, "", ctx.Theme, ctx.Icons)))
				if x1+loopW+lbl.Width/2.0+pad > rightMost {
					rightMost = x1 + loopW + lbl.Width/2.0 + pad
				}
				y += loopH + 16.0
			} else {
				lblY := y + lbl.Height/2.0
				lineY := y + math.Max(lbl.Height+8.0, 18.0)
				dx := 1.0
				if x2 < x1 {
					dx = -1.0
				}
				d := fmt.Sprintf("M%s,%sL%s,%s", intNum(x1), intNum(lineY), intNum(x2), intNum(lineY))
				endMk := marker(seqEndMarker(item.Arrow), x2, lineY, dx, 0, ctx.Theme.Line(), ctx.Theme.Bg())
				startMk := ""
				if item.Arrow == seqBidirSolid || item.Arrow == seqBidirDotted {
					startMk = marker("arrow_point", x1, lineY, -dx, 0, ctx.Theme.Line(), ctx.Theme.Bg())
				}
				msgSVG.WriteString(fmt.Sprintf(`<g class="pele-edge" data-id="%s"><path d="%s" fill="none" stroke="%s"%s/>%s%s%s</g>`,
					escText(item.ID), d, ctx.Theme.Line(), dashAttr, startMk, endMk,
					labelSVG(&lbl, (x1+x2)/2.0, lblY, "", ctx.Theme, ctx.Icons)))
				y = lineY + msgMargin*0.55
			}
			if item.Activate {
				activeStacks[ti] = append(activeStacks[ti], activeBar{actor: ti, depth: len(activeStacks[ti]), startY: y - 12.0})
			}
			if item.Deactivate && len(activeStacks[fi]) > 0 {
				bar := activeStacks[fi][len(activeStacks[fi])-1]
				activeStacks[fi] = activeStacks[fi][:len(activeStacks[fi])-1]
				bar.endY = y - 12.0
				finishedBars = append(finishedBars, bar)
			}
		}
	}

	// Close any unclosed activation bars or blocks.
	for ai := range nActors {
		for _, bar := range activeStacks[ai] {
			bar.endY = y
			finishedBars = append(finishedBars, bar)
		}
	}
	for len(blockStack) > 0 {
		top := blockStack[len(blockStack)-1]
		blockStack = blockStack[:len(blockStack)-1]
		top.endY = y
		finishedBlocks = append(finishedBlocks, top)
	}

	lifelineBottom := y + 12.0
	bottomY := lifelineBottom
	if mirrorActors {
		bottomY += actorH
	}
	totalW := math.Ceil(rightMost + pad)
	totalH := math.Ceil(bottomY + pad)

	var content strings.Builder
	if titleLbl.Height > 0 {
		content.WriteString(titleSVG(&titleLbl, totalW/2.0, pad+titleLbl.Height/2.0, ctx.Theme, ctx.Icons))
	}

	// Boxes behind lifelines
	for _, box := range db.Boxes {
		if len(box.Actors) == 0 {
			continue
		}
		minX, maxX := math.Inf(1), math.Inf(-1)
		for _, id := range box.Actors {
			if i, ok := actorIdx[id]; ok {
				minX = math.Min(minX, actorX[i]-actorWidths[i]/2.0-8.0)
				maxX = math.Max(maxX, actorX[i]+actorWidths[i]/2.0+8.0)
			}
		}
		fill := ctx.Theme.SurfaceAlt()
		if box.Color != "" && !strings.EqualFold(box.Color, "transparent") {
			fill = intEsc(box.Color)
		}
		content.WriteString(fmt.Sprintf(`<g class="pele-seq-box"><rect %s rx="4" fill="%s" fill-opacity="0.35" stroke="%s"/>`,
			rectBox(minX, topActorY-boxHeaderRoom, maxX-minX, bottomY-topActorY+boxHeaderRoom+6.0), fill, ctx.Theme.Border()))
		if box.Label != "" {
			bl := layoutLabel(box.Label, false, ctx.Measurer, size-1.0, maxX-minX-12.0, TextStyleBold, ctx.Icons, ctx.Math)
			content.WriteString(labelSVG(&bl, (minX+maxX)/2.0, topActorY-boxHeaderRoom/2.0, "", ctx.Theme, ctx.Icons))
		}
		content.WriteString("</g>")
	}

	// Lifelines
	for i := range db.Actors {
		content.WriteString(fmt.Sprintf(`<line class="pele-lifeline" x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="4 4"/>`,
			intNum(actorX[i]), intNum(topActorY+actorH), intNum(actorX[i]), intNum(lifelineBottom), ctx.Theme.Border()))
	}

	// Blocks (loop, alt, opt, par, rect)
	for _, b := range finishedBlocks {
		inset := float64(b.depth) * 8.0
		bx := pad + inset
		bw := totalW - 2.0*pad - 2.0*inset
		if b.kind == "rect" {
			fill := ctx.Theme.SurfaceAlt()
			if b.color != "" {
				fill = intEsc(b.color)
			}
			content.WriteString(fmt.Sprintf(`<rect class="pele-seq-rect" %s fill="%s" fill-opacity="0.25"/>`,
				rectBox(bx, b.startY, bw, b.endY-b.startY), fill))
		} else {
			content.WriteString(fmt.Sprintf(`<g class="pele-seq-block"><rect %s rx="3" fill="none" stroke="%s"/>`,
				rectBox(bx, b.startY, bw, b.endY-b.startY), ctx.Theme.Border()))
			tagW := math.Max(46.0, ctx.Measurer.Width(b.kind, size-2.0, TextStyleBold)+16.0)
			content.WriteString(fmt.Sprintf(`<rect %s fill="%s" stroke="%s"/>`, rectBox(bx, b.startY, tagW, 20.0), ctx.Theme.SurfaceAlt(), ctx.Theme.Border()))
			kl := layoutLabel(b.kind, false, ctx.Measurer, size-2.0, tagW, TextStyleBold, nil, nil)
			content.WriteString(labelSVG(&kl, bx+tagW/2.0, b.startY+10.0, "", ctx.Theme, nil))
			if b.label != "" {
				bl := layoutLabel("["+b.label+"]", false, ctx.Measurer, size-2.0, bw-tagW-20.0, TextStyleNone, ctx.Icons, ctx.Math)
				content.WriteString(labelSVG(&bl, bx+tagW+bl.Width/2.0+10.0, b.startY+10.0, fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted()), ctx.Theme, ctx.Icons))
			}
			for _, div := range b.dividers {
				content.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="4 3"/>`,
					intNum(bx), intNum(div.y), intNum(bx+bw), intNum(div.y), ctx.Theme.Border()))
				if div.label != "" {
					dl := layoutLabel("["+div.label+"]", false, ctx.Measurer, size-2.0, bw-20.0, TextStyleNone, ctx.Icons, ctx.Math)
					content.WriteString(labelSVG(&dl, bx+dl.Width/2.0+10.0, div.y+12.0, fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted()), ctx.Theme, ctx.Icons))
				}
			}
			content.WriteString("</g>")
		}
	}

	// Activation bars
	for _, bar := range finishedBars {
		bx := actorX[bar.actor] - 5.0 + float64(bar.depth)*4.0
		bh := math.Max(bar.endY-bar.startY, 12.0)
		content.WriteString(fmt.Sprintf(`<rect class="pele-activation" %s fill="%s" stroke="%s"/>`,
			rectBox(bx, bar.startY, 10.0, bh), ctx.Theme.SurfaceAlt(), ctx.Theme.Border()))
	}

	// Messages & Notes
	content.WriteString(msgSVG.String())
	content.WriteString(noteSVG.String())

	// Top (and optional mirrored bottom) Actor boxes
	drawActor := func(i int, ay float64, top bool) {
		a := db.Actors[i]
		w := actorWidths[i]
		cx := actorX[i]
		cls := "pele-actor"
		if top {
			cls = "pele-node pele-actor"
		}
		content.WriteString(fmt.Sprintf(`<g class="%s" data-id="%s" %s>`, cls, escText(a.ID), translateAttr(cx, ay+actorH/2.0)))
		if a.ActorType == "actor" {
			content.WriteString(fmt.Sprintf(`<rect %s fill="none" stroke="none"/>`, rectBox(-w/2.0, -actorH/2.0, w, actorH)))
			content.WriteString(fmt.Sprintf(`<circle cx="0" cy="%s" r="7" fill="%s" stroke="%s"/>`, intNum(-actorH/2.0+9.0), ctx.Theme.Surface(), ctx.Theme.Border()))
			content.WriteString(fmt.Sprintf(`<path d="M0,%sV%sM-10,%sH10M0,%sL-8,%sM0,%sL8,%s" fill="none" stroke="%s"/>`,
				intNum(-actorH/2.0+16.0), intNum(-actorH/2.0+27.0), intNum(-actorH/2.0+20.0),
				intNum(-actorH/2.0+27.0), intNum(-actorH/2.0+35.0), intNum(-actorH/2.0+27.0), intNum(-actorH/2.0+35.0), ctx.Theme.Border()))
			content.WriteString(labelSVG(&actorLabels[i], 0, actorH/2.0-4.0, "", ctx.Theme, ctx.Icons))
		} else {
			content.WriteString(fmt.Sprintf(`<rect %s%s fill="%s" stroke="%s"/>`,
				rectBox(-w/2.0, -actorH/2.0, w, actorH), ctx.Theme.RoundedStandalone(), ctx.Theme.Surface(), ctx.Theme.Border()))
			content.WriteString(labelSVG(&actorLabels[i], 0, 0, "", ctx.Theme, ctx.Icons))
		}
		content.WriteString("</g>")
	}
	for i := range db.Actors {
		drawActor(i, topActorY, true)
		if mirrorActors {
			drawActor(i, lifelineBottom, false)
		}
	}

	return ctx.FinishPlain("sequence", totalW, totalH, size, accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, content.String()), nil
}

func seqEndMarker(style seqArrowStyle) string {
	switch style {
	case seqSolidCross, seqDottedCross:
		return "arrow_cross"
	case seqSolidLine, seqDottedLine:
		return ""
	default:
		return "arrow_point"
	}
}
