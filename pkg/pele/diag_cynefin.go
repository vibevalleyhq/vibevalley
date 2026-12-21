package pele

import (
	"fmt"
	"math"
	"strings"
)

func registerDiag_cynefin() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramCynefin,
		Section: "cynefin",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseCynefinModel(src, ctx)
		},
	})
}

type cynefinTransition struct {
	from, to, label string
}

type cynefinModel struct {
	title, accTitle, accDescr string
	items                     map[string][]string
	transitions               []cynefinTransition
}

func (m *cynefinModel) DiagramType() DiagramType { return DiagramCynefin }

func cynefinCanonicalDomain(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "complex":
		return "complex"
	case "complicated":
		return "complicated"
	case "chaotic":
		return "chaotic"
	case "clear", "obvious", "simple":
		return "clear"
	case "confusion", "disorder", "aporia", "confused":
		return "confusion"
	}
	return ""
}

func parseCynefinModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &cynefinModel{
		title: ctx.Title,
		items: map[string][]string{},
	}
	started := false
	curDomain := ""

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "cynefin") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramCynefin, src, 0, "Expected cynefin header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
				m.accDescr = v
			}
			continue
		}
		if rest, ok := strings.CutPrefix(strings.ToLower(line), "title "); ok {
			_ = rest
			m.title = strings.Trim(strings.TrimSpace(line[len("title "):]), `"`)
			continue
		}
		// Transition: `from --> to [: "label"]`
		if before, after, ok := strings.Cut(line, "-->"); ok {
			from := cynefinCanonicalDomain(before)
			toPart, label := after, ""
			if t, l, hasCol := strings.Cut(after, ":"); hasCol {
				toPart, label = t, strings.Trim(strings.TrimSpace(l), `"`)
			}
			to := cynefinCanonicalDomain(toPart)
			if from != "" && to != "" {
				m.transitions = append(m.transitions, cynefinTransition{from: from, to: to, label: label})
				curDomain = ""
				continue
			}
		}
		// Domain header
		if dom := cynefinCanonicalDomain(line); dom != "" {
			curDomain = dom
			continue
		}
		// Item under current domain
		if curDomain != "" {
			item := strings.Trim(strings.TrimSpace(line), `"`)
			if item != "" {
				m.items[curDomain] = append(m.items[curDomain], item)
			}
		}
	}
	if !started {
		return nil, SyntaxError(DiagramCynefin, src, 0, "Expected cynefin header", false, ctx.Origin)
	}
	return m, nil
}

func (m *cynefinModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 14.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 16.0)

	// 2x2 grid + center confusion polygon
	quadW, quadH := 290.0, 210.0
	if ctx.Options.MaxWidth != nil && *ctx.Options.MaxWidth > 200 {
		quadW = max(140.0, (*ctx.Options.MaxWidth-pad*2)/2.0)
	}
	gridX, gridY := pad, pad
	gridW, gridH := quadW*2.0, quadH*2.0
	cx, cy := gridX+quadW, gridY+quadH

	type quadDef struct {
		key, label, sub string
		x, y            float64
		palIdx          int
	}
	quads := []quadDef{
		{"complex", "Complex", "Probe – Sense – Respond", gridX, gridY, 0},
		{"complicated", "Complicated", "Sense – Analyze – Respond", cx, gridY, 1},
		{"chaotic", "Chaotic", "Act – Sense – Respond", gridX, cy, 2},
		{"clear", "Clear", "Sense – Categorize – Respond", cx, cy, 3},
	}

	centers := map[string][2]float64{
		"complex":     {gridX + quadW*0.42, gridY + quadH*0.42},
		"complicated": {cx + quadW*0.58, gridY + quadH*0.42},
		"chaotic":     {gridX + quadW*0.42, cy + quadH*0.58},
		"clear":       {cx + quadW*0.58, cy + quadH*0.58},
		"confusion":   {cx, cy},
	}

	var out strings.Builder
	// Quadrants
	for _, q := range quads {
		fill := ctx.Theme.SeriesColor(q.palIdx, ctx.Palette)
		out.WriteString(fmt.Sprintf(`<g class="pele-cynefin-domain pele-cynefin-%s">`, q.key))
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" fill="%s" fill-opacity="0.18" stroke="%s" stroke-width="1.5"/>`,
			Num(q.x), Num(q.y), Num(quadW), Num(quadH), fill, ctx.Theme.Border()))

		// Header positioned away from center confusion box
		hx := q.x + 16.0
		if q.key == "complicated" || q.key == "clear" {
			hx = q.x + 24.0
		}
		hy := q.y + 24.0
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="700" fill="%s">%s</text>`,
			Num(hx), Num(hy), Num(size*1.05), ctx.Theme.Fg(), EscText(q.label)))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
			Num(hx), Num(hy+16.0), Num(small*0.9), ctx.Theme.Muted(), EscText(q.sub)))

		items := m.items[q.key]
		maxVis := 5
		iy := hy + 38.0
		for i, it := range items {
			if i >= maxVis {
				rem := len(items) - maxVis
				out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-style="italic" fill="%s">+%d more</text>`,
					Num(hx+6), Num(iy), Num(small), ctx.Theme.Muted(), rem))
				break
			}
			lbl := LayoutLabel("• "+it, false, ctx.Measurer, small, quadW-42, TextStyleNone, nil, nil)
			out.WriteString(LabelSVG(&lbl, hx+lbl.Width/2.0, iy, fmt.Sprintf(` font-size="%s" fill="%s"`, Num(small), ctx.Theme.Fg()), ctx.Theme, ctx.Icons))
			iy += lbl.Height + 6.0
		}
		out.WriteString(`</g>`)
	}

	// Cliff curve separating Clear and Chaotic along the bottom center boundary
	cliffPath := fmt.Sprintf("M %s %s C %s %s, %s %s, %s %s",
		Num(cx), Num(cy+54),
		Num(cx+26), Num(cy+quadH*0.55),
		Num(cx-14), Num(cy+quadH*0.78),
		Num(cx+18), Num(gridY+gridH))
	out.WriteString(fmt.Sprintf(`<path class="pele-cynefin-cliff" d="%s" fill="none" stroke="%s" stroke-width="2.5" stroke-dasharray="6 3"/>`,
		cliffPath, ctx.Theme.Accent()))

	// Central Confusion / Disorder card
	confW, confH := min(156.0, quadW*0.62), 108.0
	confX, confY := cx-confW/2.0, cy-confH/2.0
	out.WriteString(`<g class="pele-cynefin-domain pele-cynefin-confusion">`)
	out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="8" fill="%s" stroke="%s" stroke-width="1.5"/>`,
		Num(confX), Num(confY), Num(confW), Num(confH), ctx.Theme.Surface(), ctx.Theme.Border()))
	out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="700" fill="%s">Confusion</text>`,
		Num(cx), Num(confY+18), Num(small*1.05), ctx.Theme.Fg()))

	confItems := m.items["confusion"]
	const confMax = 3
	ciy := confY + 36.0
	for i, it := range confItems {
		if i >= confMax {
			rem := len(confItems) - confMax
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-style="italic" fill="%s">+%d more</text>`,
				Num(cx), Num(ciy), Num(small*0.88), ctx.Theme.Muted(), rem))
			break
		}
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
			Num(cx), Num(ciy), Num(small*0.88), ctx.Theme.Fg(), EscText(it)))
		ciy += 16.0
	}
	out.WriteString(`</g>`)

	// Transitions between domains
	for _, tr := range m.transitions {
		p1, ok1 := centers[tr.from]
		p2, ok2 := centers[tr.to]
		if !ok1 || !ok2 {
			continue
		}
		dx, dy := p2[0]-p1[0], p2[1]-p1[1]
		dist := math.Hypot(dx, dy)
		if dist < 1 {
			continue
		}
		ux, uy := dx/dist, dy/dist
		sx, sy := p1[0]+ux*36, p1[1]+uy*36
		ex, ey := p2[0]-ux*36, p2[1]-uy*36
		mx, my := (sx+ex)/2.0-uy*22, (sy+ey)/2.0+ux*22
		pathD := fmt.Sprintf("M %s %s Q %s %s %s %s", Num(sx), Num(sy), Num(mx), Num(my), Num(ex), Num(ey))
		out.WriteString(fmt.Sprintf(`<g class="pele-cynefin-transition"><path d="%s" fill="none" stroke="%s" stroke-width="1.8"/>%s`,
			pathD, ctx.Theme.Line(), Marker("arrow", ex, ey, ex-mx, ey-my, ctx.Theme.Line(), ctx.Theme.Bg())))
		if tr.label != "" {
			lx, ly := (sx+2*mx+ex)/4.0, (sy+2*my+ey)/4.0
			lbl := LayoutLabel(tr.label, false, ctx.Measurer, small*0.9, 140, TextStyleNone, nil, nil)
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="4" fill="%s" fill-opacity="0.92" stroke="%s" stroke-width="1"/>`,
				Num(lx-lbl.Width/2-5), Num(ly-lbl.Height/2-3), Num(lbl.Width+10), Num(lbl.Height+6), ctx.Theme.Bg(), ctx.Theme.Border()))
			out.WriteString(LabelSVG(&lbl, lx, ly, fmt.Sprintf(` font-size="%s" fill="%s"`, Num(small*0.9), ctx.Theme.Fg()), ctx.Theme, ctx.Icons))
		}
		out.WriteString(`</g>`)
	}

	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, gridW+pad*2, gridH+pad*2, out.String(), ctx.Theme)
	return ctx.Finish("cynefin", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
