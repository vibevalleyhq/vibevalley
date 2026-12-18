package pele

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

func registerDiag_xychart() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramXyChart,
		Section: "xyChart",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseXYChartModel(src, ctx)
		},
	})
}

type xySeries struct {
	kind   string // bar | line
	label  string
	values []float64
}

type xyChartModel struct {
	title, accTitle, accDescr string
	horizontal                bool
	xTitle, yTitle            string
	xCats                     []string
	xHasRange                 bool
	xMin, xMax                float64
	yHasRange                 bool
	yMin, yMax                float64
	series                    []xySeries
}

func (m *xyChartModel) DiagramType() DiagramType { return DiagramXyChart }

func xyParseBracketList(s string) ([]string, bool) {
	lb := strings.Index(s, "[")
	rb := strings.LastIndex(s, "]")
	if lb < 0 || rb <= lb {
		return nil, false
	}
	var out []string
	for part := range strings.SplitSeq(s[lb+1:rb], ",") {
		p := strings.Trim(strings.TrimSpace(part), `"'`)
		if p != "" {
			out = append(out, p)
		}
	}
	return out, true
}

func xyParseRange(s string) (minV, maxV float64, ok bool) {
	l, r, found := strings.Cut(s, "-->")
	if !found {
		return 0, 0, false
	}
	lf := strings.Fields(l)
	rf := strings.Fields(r)
	if len(lf) == 0 || len(rf) == 0 {
		return 0, 0, false
	}
	a, err1 := strconv.ParseFloat(lf[len(lf)-1], 64)
	b, err2 := strconv.ParseFloat(rf[0], 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return a, b, true
}

func xyLeadingQuoted(s string) (title, rest string) {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' {
		if end := strings.Index(s[1:], `"`); end >= 0 {
			return s[1 : 1+end], strings.TrimSpace(s[2+end:])
		}
	}
	return "", s
}

func parseXYChartModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &xyChartModel{title: ctx.Title}
	started := false

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "xychart") {
				started = true
				if strings.Contains(low, "horizontal") {
					m.horizontal = true
				}
				continue
			}
			return nil, SyntaxError(DiagramXyChart, src, 0, "Expected xychart header", false, ctx.Origin)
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

		fields := strings.Fields(line)
		kw := strings.ToLower(fields[0])
		rest := strings.TrimSpace(line[len(fields[0]):])

		switch kw {
		case "title":
			m.title = strings.Trim(rest, `"`)
		case "x-axis":
			t, r := xyLeadingQuoted(rest)
			m.xTitle = t
			if cats, ok := xyParseBracketList(r); ok {
				m.xCats = cats
			} else if lo, hi, ok := xyParseRange(r); ok {
				m.xHasRange, m.xMin, m.xMax = true, lo, hi
			}
		case "y-axis":
			t, r := xyLeadingQuoted(rest)
			m.yTitle = t
			if lo, hi, ok := xyParseRange(r); ok {
				m.yHasRange, m.yMin, m.yMax = true, lo, hi
			}
		case "bar", "line":
			lbl, r := xyLeadingQuoted(rest)
			rawVals, ok := xyParseBracketList(r)
			if !ok {
				continue
			}
			var vals []float64
			for _, rv := range rawVals {
				if v, err := strconv.ParseFloat(rv, 64); err == nil {
					vals = append(vals, v)
				}
			}
			m.series = append(m.series, xySeries{kind: kw, label: lbl, values: vals})
		}
	}
	if !started {
		return nil, SyntaxError(DiagramXyChart, src, 0, "Expected xychart header", false, ctx.Origin)
	}
	return m, nil
}

func (m *xyChartModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.84
	pad := spOptFloat(ctx.Options.Padding, 18.0)

	nPts := len(m.xCats)
	for _, s := range m.series {
		nPts = max(nPts, len(s.values))
	}
	nPts = max(1, nPts)

	// Y range
	yMin, yMax := 0.0, 10.0
	if m.yHasRange && m.yMax > m.yMin {
		yMin, yMax = m.yMin, m.yMax
	} else {
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, s := range m.series {
			for _, v := range s.values {
				lo = min(lo, v)
				hi = max(hi, v)
			}
		}
		if !math.IsInf(lo, 1) {
			yMin = min(0.0, lo)
			yMax = max(hi*1.1, yMin+1.0)
		}
	}

	leftMargin := 56.0
	if m.yTitle != "" {
		leftMargin = 72.0
	}
	bottomMargin := 42.0
	if m.xTitle != "" {
		bottomMargin = 58.0
	}
	plotW := max(360.0, float64(nPts)*64.0)
	plotH := 260.0
	plotX, plotY := pad+leftMargin, pad+8.0

	yToSVG := func(v float64) float64 {
		t := (v - yMin) / max(1e-9, yMax-yMin)
		return plotY + (1.0-t)*plotH
	}
	xSlotCenter := func(i int) float64 {
		return plotX + (float64(i)+0.5)*plotW/float64(nPts)
	}

	var out strings.Builder
	// Gridlines & Y ticks
	const ticks = 5
	for i := 0; i <= ticks; i++ {
		f := float64(i) / float64(ticks)
		val := yMin + f*(yMax-yMin)
		gy := yToSVG(val)
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-opacity="0.25" stroke-width="1"/>`,
			Num(plotX), Num(gy), Num(plotX+plotW), Num(gy), ctx.Theme.Border()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="end" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
			Num(plotX-8), Num(gy), Num(small), ctx.Theme.Muted(), Num(math.Round(val*100)/100)))
	}

	// Axes
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"/>`,
		Num(plotX), Num(plotY), Num(plotX), Num(plotY+plotH), ctx.Theme.Line()))
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"/>`,
		Num(plotX), Num(plotY+plotH), Num(plotX+plotW), Num(plotY+plotH), ctx.Theme.Line()))

	if m.yTitle != "" {
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s" transform="rotate(-90 %s %s)">%s</text>`,
			Num(pad+14), Num(plotY+plotH/2.0), Num(small), ctx.Theme.Fg(), Num(pad+14), Num(plotY+plotH/2.0), EscText(m.yTitle)))
	}
	if m.xTitle != "" {
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s">%s</text>`,
			Num(plotX+plotW/2.0), Num(plotY+plotH+bottomMargin-8), Num(small), ctx.Theme.Fg(), EscText(m.xTitle)))
	}

	// X labels
	for i := range nPts {
		lbl := strconv.Itoa(i + 1)
		if i < len(m.xCats) {
			lbl = m.xCats[i]
		} else if m.xHasRange && nPts > 1 {
			v := m.xMin + float64(i)/float64(nPts-1)*(m.xMax-m.xMin)
			lbl = Num(math.Round(v*100) / 100)
		}
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
			Num(xSlotCenter(i)), Num(plotY+plotH+18), Num(small), ctx.Theme.Muted(), EscText(lbl)))
	}

	// Count bar series for grouped bar layout
	barCount := 0
	for _, s := range m.series {
		if s.kind == "bar" {
			barCount++
		}
	}
	slotW := plotW / float64(nPts)
	barGroupW := slotW * 0.68
	barIdx := 0

	// Bars first, then lines on top
	for si, s := range m.series {
		if s.kind != "bar" {
			continue
		}
		col := ctx.Theme.SeriesColor(si, ctx.Palette)
		bw := barGroupW / float64(max(1, barCount))
		baseY := yToSVG(max(yMin, 0.0))
		out.WriteString(`<g class="pele-xy-bar">`)
		for i, v := range s.values {
			vy := yToSVG(v)
			bx := xSlotCenter(i) - barGroupW/2.0 + float64(barIdx)*bw
			top := min(vy, baseY)
			h := max(1.0, math.Abs(baseY-vy))
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="2" fill="%s" fill-opacity="0.78"/>`,
				Num(bx+1), Num(top), Num(max(2.0, bw-2)), Num(h), col))
		}
		out.WriteString(`</g>`)
		barIdx++
	}

	for si, s := range m.series {
		if s.kind != "line" || len(s.values) == 0 {
			continue
		}
		col := ctx.Theme.SeriesColor(si, ctx.Palette)
		var path strings.Builder
		for i, v := range s.values {
			cmd := "L"
			if i == 0 {
				cmd = "M"
			}
			path.WriteString(fmt.Sprintf("%s %s %s ", cmd, Num(xSlotCenter(i)), Num(yToSVG(v))))
		}
		out.WriteString(fmt.Sprintf(`<g class="pele-xy-line"><path d="%s" fill="none" stroke="%s" stroke-width="2.4"/>`,
			strings.TrimSpace(path.String()), col))
		for i, v := range s.values {
			out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="3.5" fill="%s" stroke="%s" stroke-width="1.5"/>`,
				Num(xSlotCenter(i)), Num(yToSVG(v)), col, ctx.Theme.Bg()))
		}
		out.WriteString(`</g>`)
	}

	totalW := plotX + plotW + pad
	totalH := plotY + plotH + bottomMargin + pad
	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("xychart", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_pie() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramPie,
		Section: "pie",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parsePieModel(src, ctx)
		},
	})
}

type pieSlice struct {
	label string
	value float64
}

type pieModel struct {
	title, accTitle, accDescr string
	showData                  bool
	slices                    []pieSlice
}

func (m *pieModel) DiagramType() DiagramType { return DiagramPie }

func parsePieModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &pieModel{title: ctx.Title}
	started := false

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "pie") {
				started = true
				if strings.Contains(low, "showdata") {
					m.showData = true
				}
				if idx := strings.Index(low, "title "); idx >= 0 {
					m.title = strings.Trim(strings.TrimSpace(line[idx+6:]), `"`)
				}
				continue
			}
			return nil, SyntaxError(DiagramPie, src, 0, "Expected pie header", false, ctx.Origin)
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
		if strings.HasPrefix(strings.ToLower(line), "title ") {
			m.title = strings.Trim(strings.TrimSpace(line[len("title "):]), `"`)
			continue
		}
		if strings.EqualFold(line, "showdata") {
			m.showData = true
			continue
		}
		if l, r, ok := strings.Cut(line, ":"); ok {
			if v, err := strconv.ParseFloat(strings.TrimSpace(r), 64); err == nil && v > 0 {
				m.slices = append(m.slices, pieSlice{
					label: strings.Trim(strings.TrimSpace(l), `"'`),
					value: v,
				})
			}
		}
	}
	if !started {
		return nil, SyntaxError(DiagramPie, src, 0, "Expected pie header", false, ctx.Origin)
	}
	return m, nil
}

func (m *pieModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.5)
	small := size * 0.86
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	total := 0.0
	for _, s := range m.slices {
		total += s.value
	}
	if total <= 0 {
		return ctx.Finish("pie", 220, 120, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
	}

	const radius = 128.0
	cx, cy := pad+radius+8.0, pad+radius+8.0
	legendX := cx + radius + 36.0
	legendW := 140.0

	var out strings.Builder
	ang := -math.Pi / 2.0
	for i, s := range m.slices {
		frac := s.value / total
		sweep := frac * 2.0 * math.Pi
		col := ctx.Theme.SeriesColor(i, ctx.Palette)

		if len(m.slices) == 1 || sweep >= 2.0*math.Pi-1e-6 {
			out.WriteString(fmt.Sprintf(`<circle class="pele-pie-slice" cx="%s" cy="%s" r="%s" fill="%s" stroke="%s" stroke-width="1.5"/>`,
				Num(cx), Num(cy), Num(radius), col, ctx.Theme.Bg()))
		} else {
			x1, y1 := cx+radius*math.Cos(ang), cy+radius*math.Sin(ang)
			x2, y2 := cx+radius*math.Cos(ang+sweep), cy+radius*math.Sin(ang+sweep)
			large := 0
			if sweep > math.Pi {
				large = 1
			}
			d := fmt.Sprintf("M %s %s L %s %s A %s %s 0 %d 1 %s %s Z",
				Num(cx), Num(cy), Num(x1), Num(y1), Num(radius), Num(radius), large, Num(x2), Num(y2))
			out.WriteString(fmt.Sprintf(`<path class="pele-pie-slice" d="%s" fill="%s" stroke="%s" stroke-width="1.5"/>`, d, col, ctx.Theme.Bg()))
		}

		// Percentage label inside wedge if large enough
		if frac >= 0.06 {
			mid := ang + sweep/2.0
			lx, ly := cx+radius*0.64*math.Cos(mid), cy+radius*0.64*math.Sin(mid)
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%d%%</text>`,
				Num(lx), Num(ly), Num(small), ctx.Theme.Fg(), int(math.Round(frac*100))))
		}

		// Legend row
		ly := pad + 26.0 + float64(i)*24.0
		legText := s.label
		if m.showData {
			legText = fmt.Sprintf("%s [%s]", s.label, Num(s.value))
		}
		legendW = max(legendW, ctx.Measurer.Width(legText, small, TextStyleNone)+28.0)
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="14" height="14" rx="3" fill="%s"/>`, Num(legendX), Num(ly-7), col))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
			Num(legendX+22), Num(ly), Num(small), ctx.Theme.Fg(), EscText(legText)))
		ang += sweep
	}

	totalW := legendX + legendW + pad
	totalH := max(cy+radius+8.0+pad, pad*2+float64(len(m.slices))*24.0+24.0)
	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("pie", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_quadrant() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramQuadrantChart,
		Section: "quadrantChart",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseQuadrantModel(src, ctx)
		},
	})
}

type quadrantPoint struct {
	label string
	x, y  float64
}

type quadrantModel struct {
	title, accTitle, accDescr string
	xLeft, xRight             string
	yBottom, yTop             string
	quads                     [4]string // 0=Q1(TR), 1=Q2(TL), 2=Q3(BL), 3=Q4(BR)
	points                    []quadrantPoint
}

func (m *quadrantModel) DiagramType() DiagramType { return DiagramQuadrantChart }

func parseQuadrantModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &quadrantModel{title: ctx.Title}
	started := false

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "quadrantchart") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramQuadrantChart, src, 0, "Expected quadrantChart header", false, ctx.Origin)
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

		fields := strings.Fields(line)
		kw := strings.ToLower(fields[0])
		rest := strings.TrimSpace(line[len(fields[0]):])

		switch kw {
		case "title":
			m.title = strings.Trim(rest, `"`)
		case "x-axis":
			if l, r, ok := strings.Cut(rest, "-->"); ok {
				m.xLeft, m.xRight = strings.TrimSpace(l), strings.TrimSpace(r)
			} else {
				m.xLeft = rest
			}
		case "y-axis":
			if l, r, ok := strings.Cut(rest, "-->"); ok {
				m.yBottom, m.yTop = strings.TrimSpace(l), strings.TrimSpace(r)
			} else {
				m.yBottom = rest
			}
		case "quadrant-1":
			m.quads[0] = rest
		case "quadrant-2":
			m.quads[1] = rest
		case "quadrant-3":
			m.quads[2] = rest
		case "quadrant-4":
			m.quads[3] = rest
		case "classdef":
			continue
		default:
			// Point: `Alpha: [0.25, 0.85]`
			if namePart, rhs, ok := strings.Cut(line, ":"); ok {
				if lb := strings.Index(rhs, "["); lb >= 0 {
					if rb := strings.Index(rhs[lb:], "]"); rb > 0 {
						parts := strings.Split(rhs[lb+1:lb+rb], ",")
						if len(parts) >= 2 {
							x, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
							y, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
							if err1 == nil && err2 == nil {
								name := namePart
								if before, _, hasCls := strings.Cut(name, ":::"); hasCls {
									name = before
								}
								m.points = append(m.points, quadrantPoint{
									label: strings.Trim(strings.TrimSpace(name), `"`),
									x:     min(1.0, max(0.0, x)),
									y:     min(1.0, max(0.0, y)),
								})
							}
						}
					}
				}
			}
		}
	}
	if !started {
		return nil, SyntaxError(DiagramQuadrantChart, src, 0, "Expected quadrantChart header", false, ctx.Origin)
	}
	return m, nil
}

func (m *quadrantModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 18.0)

	leftMargin, bottomMargin := 44.0, 34.0
	plotW, plotH := 420.0, 360.0
	plotX, plotY := pad+leftMargin, pad+8.0
	halfW, halfH := plotW/2.0, plotH/2.0

	var out strings.Builder
	// 4 quadrant fills: Q2(TL), Q1(TR), Q3(BL), Q4(BR)
	type qBox struct {
		idx    int
		x, y   float64
		label  string
		palIdx int
	}
	boxes := []qBox{
		{1, plotX, plotY, m.quads[1], 1},
		{0, plotX + halfW, plotY, m.quads[0], 0},
		{2, plotX, plotY + halfH, m.quads[2], 2},
		{3, plotX + halfW, plotY + halfH, m.quads[3], 3},
	}
	for _, b := range boxes {
		fill := ctx.Theme.SeriesColor(b.palIdx, ctx.Palette)
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" fill="%s" fill-opacity="0.14" stroke="%s" stroke-width="1"/>`,
			Num(b.x), Num(b.y), Num(halfW), Num(halfH), fill, ctx.Theme.Border()))
		if b.label != "" {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s">%s</text>`,
				Num(b.x+halfW/2.0), Num(b.y+20), Num(small), ctx.Theme.Muted(), EscText(b.label)))
		}
	}

	// Outer border + crosshairs
	out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" fill="none" stroke="%s" stroke-width="1.5"/>`,
		Num(plotX), Num(plotY), Num(plotW), Num(plotH), ctx.Theme.Line()))

	// Axis labels
	if m.xLeft != "" {
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s">%s</text>`,
			Num(plotX+halfW/2.0), Num(plotY+plotH+20), Num(small), ctx.Theme.Fg(), EscText(m.xLeft)))
	}
	if m.xRight != "" {
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s">%s</text>`,
			Num(plotX+halfW*1.5), Num(plotY+plotH+20), Num(small), ctx.Theme.Fg(), EscText(m.xRight)))
	}
	if m.yTop != "" {
		tx, ty := pad+14.0, plotY+halfH/2.0
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s" transform="rotate(-90 %s %s)">%s</text>`,
			Num(tx), Num(ty), Num(small), ctx.Theme.Fg(), Num(tx), Num(ty), EscText(m.yTop)))
	}
	if m.yBottom != "" {
		tx, ty := pad+14.0, plotY+halfH*1.5
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s" transform="rotate(-90 %s %s)">%s</text>`,
			Num(tx), Num(ty), Num(small), ctx.Theme.Fg(), Num(tx), Num(ty), EscText(m.yBottom)))
	}

	// Plotted points
	for i, pt := range m.points {
		px := plotX + pt.x*plotW
		py := plotY + (1.0-pt.y)*plotH
		col := ctx.Theme.SeriesColor(i, ctx.Palette)
		out.WriteString(fmt.Sprintf(`<g class="pele-quadrant-point"><circle cx="%s" cy="%s" r="6" fill="%s" stroke="%s" stroke-width="1.5"/>`,
			Num(px), Num(py), col, ctx.Theme.Bg()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text></g>`,
			Num(px), Num(py+18), Num(small), ctx.Theme.Fg(), EscText(pt.label)))
	}

	totalW := plotX + plotW + pad
	totalH := plotY + plotH + bottomMargin + pad
	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("quadrantChart", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_radar() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramRadar,
		Section: "radar",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseRadarModel(src, ctx)
		},
	})
}

type radarAxis struct {
	id    string
	label string
}

type radarCurve struct {
	id     string
	label  string
	values []float64
}

type radarModel struct {
	title, accTitle, accDescr string
	axes                      []radarAxis
	curves                    []radarCurve
	hasMin, hasMax            bool
	minVal, maxVal            float64
	ticks                     int
	graticule                 string // polygon | circle
	showLegend                bool
}

func (m *radarModel) DiagramType() DiagramType { return DiagramRadar }

func radarParseIDLabel(tok string) (id, label string) {
	tok = strings.TrimSpace(tok)
	if lb := strings.Index(tok, "["); lb >= 0 {
		if rb := strings.LastIndex(tok, "]"); rb > lb {
			id = strings.TrimSpace(tok[:lb])
			label = strings.Trim(strings.TrimSpace(tok[lb+1:rb]), `"'`)
			return id, label
		}
	}
	id = strings.Trim(tok, `"'`)
	return id, id
}

func parseRadarModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &radarModel{
		title:      ctx.Title,
		ticks:      5,
		graticule:  "polygon",
		showLegend: true,
	}
	started := false

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "radar") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramRadar, src, 0, "Expected radar header", false, ctx.Origin)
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

		fields := strings.Fields(line)
		kw := strings.ToLower(fields[0])
		rest := strings.TrimSpace(line[len(fields[0]):])

		switch kw {
		case "title":
			m.title = strings.Trim(rest, `"`)
		case "axis":
			for part := range strings.SplitSeq(rest, ",") {
				id, lbl := radarParseIDLabel(part)
				if id != "" {
					m.axes = append(m.axes, radarAxis{id: id, label: lbl})
				}
			}
		case "curve":
			// `c1["Go"]{90, 95, 88, 92, 85}` (or multiple comma-separated curves on one line)
			if lb := strings.Index(rest, "{"); lb >= 0 {
				if rb := strings.LastIndex(rest, "}"); rb > lb {
					id, lbl := radarParseIDLabel(rest[:lb])
					var vals []float64
					for p := range strings.SplitSeq(rest[lb+1:rb], ",") {
						if _, after, hasCol := strings.Cut(p, ":"); hasCol {
							p = after
						}
						if v, err := strconv.ParseFloat(strings.TrimSpace(p), 64); err == nil {
							vals = append(vals, v)
						}
					}
					m.curves = append(m.curves, radarCurve{id: id, label: lbl, values: vals})
				}
			}
		case "max":
			if v, err := strconv.ParseFloat(rest, 64); err == nil {
				m.hasMax, m.maxVal = true, v
			}
		case "min":
			if v, err := strconv.ParseFloat(rest, 64); err == nil {
				m.hasMin, m.minVal = true, v
			}
		case "ticks":
			if v, err := strconv.Atoi(rest); err == nil && v > 0 {
				m.ticks = v
			}
		case "graticule":
			m.graticule = strings.ToLower(rest)
		case "showlegend":
			m.showLegend = strings.EqualFold(rest, "true")
		}
	}
	if !started {
		return nil, SyntaxError(DiagramRadar, src, 0, "Expected radar header", false, ctx.Origin)
	}
	return m, nil
}

func (m *radarModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	nAxes := len(m.axes)
	if nAxes < 3 {
		return ctx.Finish("radar", 200, 120, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
	}

	minV, maxV := 0.0, 100.0
	if m.hasMin {
		minV = m.minVal
	}
	if m.hasMax {
		maxV = m.maxVal
	} else {
		hi := 1.0
		for _, c := range m.curves {
			for _, v := range c.values {
				hi = max(hi, v)
			}
		}
		maxV = hi
	}
	if maxV <= minV {
		maxV = minV + 1.0
	}

	const radius = 140.0
	cx, cy := pad+radius+84.0, pad+radius+36.0
	angleOf := func(i int) float64 { return -math.Pi/2.0 + 2.0*math.Pi*float64(i)/float64(nAxes) }

	var out strings.Builder
	// Concentric graticule rings
	for t := 1; t <= m.ticks; t++ {
		r := radius * float64(t) / float64(m.ticks)
		if m.graticule == "circle" {
			out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="%s" fill="none" stroke="%s" stroke-opacity="0.35" stroke-width="1"/>`,
				Num(cx), Num(cy), Num(r), ctx.Theme.Border()))
		} else {
			var pts strings.Builder
			for i := range nAxes {
				a := angleOf(i)
				pts.WriteString(fmt.Sprintf("%s,%s ", Num(cx+r*math.Cos(a)), Num(cy+r*math.Sin(a))))
			}
			out.WriteString(fmt.Sprintf(`<polygon points="%s" fill="none" stroke="%s" stroke-opacity="0.35" stroke-width="1"/>`,
				strings.TrimSpace(pts.String()), ctx.Theme.Border()))
		}
	}

	// Spokes & axis labels
	for i, ax := range m.axes {
		a := angleOf(i)
		ex, ey := cx+radius*math.Cos(a), cy+radius*math.Sin(a)
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-opacity="0.45" stroke-width="1"/>`,
			Num(cx), Num(cy), Num(ex), Num(ey), ctx.Theme.Border()))
		lx, ly := cx+(radius+22)*math.Cos(a), cy+(radius+20)*math.Sin(a)
		anchor := "middle"
		if math.Cos(a) > 0.25 {
			anchor = "start"
		} else if math.Cos(a) < -0.25 {
			anchor = "end"
		}
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="%s" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%s</text>`,
			Num(lx), Num(ly), anchor, Num(small), ctx.Theme.Fg(), EscText(ax.label)))
	}

	// Curves
	for ci, c := range m.curves {
		col := ctx.Theme.SeriesColor(ci, ctx.Palette)
		var pts strings.Builder
		var dots strings.Builder
		for i := range nAxes {
			v := minV
			if i < len(c.values) {
				v = c.values[i]
			}
			f := min(1.0, max(0.0, (v-minV)/(maxV-minV)))
			a := angleOf(i)
			px, py := cx+radius*f*math.Cos(a), cy+radius*f*math.Sin(a)
			pts.WriteString(fmt.Sprintf("%s,%s ", Num(px), Num(py)))
			dots.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="3.5" fill="%s" stroke="%s" stroke-width="1.2"/>`,
				Num(px), Num(py), col, ctx.Theme.Bg()))
		}
		out.WriteString(fmt.Sprintf(`<g class="pele-radar-curve" data-id="%s"><polygon points="%s" fill="%s" fill-opacity="0.24" stroke="%s" stroke-width="2"/>%s</g>`,
			EscText(c.id), strings.TrimSpace(pts.String()), col, col, dots.String()))
	}

	// Optional legend below chart
	legendH := 0.0
	if m.showLegend && len(m.curves) > 0 {
		legendH = 28.0
		ly := cy + radius + 44.0
		lx := pad + 24.0
		for ci, c := range m.curves {
			col := ctx.Theme.SeriesColor(ci, ctx.Palette)
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="12" height="12" rx="2" fill="%s"/>`, Num(lx), Num(ly-6), col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
				Num(lx+18), Num(ly), Num(small), ctx.Theme.Fg(), EscText(c.label)))
			lx += 28.0 + ctx.Measurer.Width(c.label, small, TextStyleNone) + 16.0
		}
	}

	totalW := cx + radius + 84.0 + pad
	totalH := cy + radius + 36.0 + legendH + pad
	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("radar", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_sankey() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramSankey,
		Section: "sankey",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseSankeyModel(src, ctx)
		},
	})
}

type sankeyLink struct {
	src, dst string
	value    float64
}

type sankeyModel struct {
	title, accTitle, accDescr string
	nodes                     []string
	nodeIdx                   map[string]int
	links                     []sankeyLink
}

func (m *sankeyModel) DiagramType() DiagramType { return DiagramSankey }

func (m *sankeyModel) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(m.nodes))
	for _, name := range m.nodes {
		nodes[name] = ModelNodeMeta{ID: name, Label: name}
	}
	edges := make([]ModelEdgeMeta, 0, len(m.links))
	for _, l := range m.links {
		edges = append(edges, ModelEdgeMeta{
			ID:     l.src + "->" + l.dst,
			FromID: l.src,
			ToID:   l.dst,
			Label:  Num(l.value),
		})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *sankeyModel) ensureNode(name string) int {
	if idx, ok := m.nodeIdx[name]; ok {
		return idx
	}
	idx := len(m.nodes)
	m.nodes = append(m.nodes, name)
	m.nodeIdx[name] = idx
	return idx
}

func parseSankeyModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &sankeyModel{
		title:   ctx.Title,
		nodeIdx: map[string]int{},
	}

	var csvLines []string
	started := false
	for rawLine := range strings.SplitSeq(src, "\n") {
		tr := strings.TrimSpace(rawLine)
		if tr == "" || strings.HasPrefix(tr, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(tr), "sankey") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramSankey, src, 0, "Expected sankey header", false, ctx.Origin)
		}
		if strings.HasPrefix(tr, "accTitle") {
			if v := AccTitleValue(tr); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(tr, "accDescr") {
			if v := AccDescrValue(tr); v != "" {
				m.accDescr = v
			}
			continue
		}
		csvLines = append(csvLines, rawLine)
	}
	if !started {
		return nil, SyntaxError(DiagramSankey, src, 0, "Expected sankey header", false, ctx.Origin)
	}

	r := csv.NewReader(strings.NewReader(strings.Join(csvLines, "\n")))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, SyntaxError(DiagramSankey, src, 0, "Invalid CSV row: "+err.Error(), false, ctx.Origin)
		}
		if len(rec) < 3 {
			continue
		}
		sName := strings.TrimSpace(rec[0])
		tName := strings.TrimSpace(rec[1])
		val, perr := strconv.ParseFloat(strings.TrimSpace(rec[2]), 64)
		if perr != nil || val <= 0 || sName == "" || tName == "" {
			continue
		}
		m.ensureNode(sName)
		m.ensureNode(tName)
		m.links = append(m.links, sankeyLink{src: sName, dst: tName, value: val})
	}

	// Cycle check via Kahn's topological sort
	n := len(m.nodes)
	inDeg := make([]int, n)
	adj := make([][]int, n)
	for _, l := range m.links {
		u, v := m.nodeIdx[l.src], m.nodeIdx[l.dst]
		if u == v {
			return nil, NewPeleError("self-loop cycle in sankey diagram: "+l.src, ErrorSemantic).WithDiagramType(DiagramSankey)
		}
		adj[u] = append(adj[u], v)
		inDeg[v]++
	}
	var queue []int
	for i := range n {
		if inDeg[i] == 0 {
			queue = append(queue, i)
		}
	}
	visited := 0
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		visited++
		for _, v := range adj[u] {
			inDeg[v]--
			if inDeg[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	if visited != n {
		return nil, NewPeleError("cycle detected in sankey diagram", ErrorSemantic).WithDiagramType(DiagramSankey)
	}
	return m, nil
}

func (m *sankeyModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	n := len(m.nodes)
	if n == 0 {
		return ctx.Finish("sankey", 200, 100, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
	}

	// Compute node layers (longest path from sources) and flows
	layer := make([]int, n)
	inFlow := make([]float64, n)
	outFlow := make([]float64, n)
	for _, l := range m.links {
		u, v := m.nodeIdx[l.src], m.nodeIdx[l.dst]
		outFlow[u] += l.value
		inFlow[v] += l.value
	}
	for range n {
		changed := false
		for _, l := range m.links {
			u, v := m.nodeIdx[l.src], m.nodeIdx[l.dst]
			if layer[v] < layer[u]+1 {
				layer[v] = layer[u] + 1
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	maxLayer := 0
	for _, ly := range layer {
		maxLayer = max(maxLayer, ly)
	}

	cols := make([][]int, maxLayer+1)
	for i := range n {
		cols[layer[i]] = append(cols[layer[i]], i)
	}

	const nodeW = 14.0
	const nodeGap = 14.0
	plotW := max(420.0, float64(maxLayer+1)*180.0)
	plotH := 320.0

	// Scale factor ky so thickest column fits cleanly in plotH
	ky := math.Inf(1)
	for _, col := range cols {
		var sum float64
		for _, idx := range col {
			sum += max(inFlow[idx], outFlow[idx])
		}
		if sum > 0 {
			avail := plotH - float64(max(0, len(col)-1))*nodeGap
			ky = min(ky, max(20.0, avail)/sum)
		}
	}
	if math.IsInf(ky, 1) || ky <= 0 {
		ky = 1.0
	}

	type nodeBox struct {
		x, y, w, h float64
		outY, inY  float64
	}
	boxes := make([]nodeBox, n)
	colStep := 0.0
	if maxLayer > 0 {
		colStep = (plotW - nodeW) / float64(maxLayer)
	}
	for cIdx, col := range cols {
		var colH float64
		for i, idx := range col {
			h := max(8.0, max(inFlow[idx], outFlow[idx])*ky)
			if i > 0 {
				colH += nodeGap
			}
			colH += h
		}
		y := pad + (plotH-colH)/2.0
		x := pad + float64(cIdx)*colStep
		for _, idx := range col {
			h := max(8.0, max(inFlow[idx], outFlow[idx])*ky)
			boxes[idx] = nodeBox{x: x, y: y, w: nodeW, h: h, outY: y, inY: y}
			y += h + nodeGap
		}
	}

	var linksOut, nodesOut, labelsOut strings.Builder
	for _, l := range m.links {
		u, v := m.nodeIdx[l.src], m.nodeIdx[l.dst]
		lh := max(2.0, l.value*ky)
		sy0, sy1 := boxes[u].outY, boxes[u].outY+lh
		ty0, ty1 := boxes[v].inY, boxes[v].inY+lh
		boxes[u].outY += lh
		boxes[v].inY += lh

		sx := boxes[u].x + boxes[u].w
		tx := boxes[v].x
		mx := (sx + tx) / 2.0
		col := ctx.Theme.SeriesColor(u, ctx.Palette)
		d := fmt.Sprintf("M%s,%s C%s,%s %s,%s %s,%s L%s,%s C%s,%s %s,%s %s,%s Z",
			Num(sx), Num(sy0), Num(mx), Num(sy0), Num(mx), Num(ty0), Num(tx), Num(ty0),
			Num(tx), Num(ty1), Num(mx), Num(ty1), Num(mx), Num(sy1), Num(sx), Num(sy1))
		linksOut.WriteString(fmt.Sprintf(`<g class="pele-edge pele-sankey-link" data-id="%s-&gt;%s"><path d="%s" fill="%s"/></g>`,
			EscText(l.src), EscText(l.dst), d, col))
	}

	for i, name := range m.nodes {
		b := boxes[i]
		col := ctx.Theme.SeriesColor(i, ctx.Palette)
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-sankey-node" data-id="%s"><rect x="%s" y="%s" width="%s" height="%s" rx="2" fill="%s" stroke="%s" stroke-width="1"/></g>`,
			EscText(name), Num(b.x), Num(b.y), Num(b.w), Num(b.h), col, ctx.Theme.Border()))

		val := max(inFlow[i], outFlow[i])
		lblText := fmt.Sprintf("%s (%s)", name, Num(val))
		lx := b.x + b.w + 6.0
		anchor := "start"
		if layer[i] == maxLayer && maxLayer > 0 {
			lx = b.x - 6.0
			anchor = "end"
		}
		labelsOut.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="%s" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
			Num(lx), Num(b.y+b.h/2.0), anchor, Num(small), ctx.Theme.Fg(), EscText(lblText)))
	}

	var content strings.Builder
	content.WriteString(fmt.Sprintf(`<g class="pele-sankey-links" fill-opacity="0.38">%s</g>`, linksOut.String()))
	content.WriteString(fmt.Sprintf(`<g class="pele-sankey-nodes">%s</g>`, nodesOut.String()))
	content.WriteString(fmt.Sprintf(`<g class="pele-sankey-labels">%s</g>`, labelsOut.String()))

	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, plotW+pad*2, plotH+pad*2, content.String(), ctx.Theme)
	return ctx.Finish("sankey", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
