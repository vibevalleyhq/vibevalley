package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func registerDiag_xychart() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramXyChart,
		Section: "xyChart",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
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

func parseXYChartModel(src string, ctx *parseContext) (diagramModel, *Error) {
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
			return nil, syntaxError(DiagramXyChart, src, 0, "Expected xychart header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := accTitleValue(line); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := accDescrValue(line); v != "" {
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
		return nil, syntaxError(DiagramXyChart, src, 0, "Expected xychart header", false, ctx.Origin)
	}
	return m, nil
}

func (m *xyChartModel) Render(ctx *renderContext) (intRendered, *Error) {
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
			intNum(plotX), intNum(gy), intNum(plotX+plotW), intNum(gy), ctx.Theme.Border()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="end" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
			intNum(plotX-8), intNum(gy), intNum(small), ctx.Theme.Muted(), intNum(math.Round(val*100)/100)))
	}

	// Axes
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"/>`,
		intNum(plotX), intNum(plotY), intNum(plotX), intNum(plotY+plotH), ctx.Theme.Line()))
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"/>`,
		intNum(plotX), intNum(plotY+plotH), intNum(plotX+plotW), intNum(plotY+plotH), ctx.Theme.Line()))

	if m.yTitle != "" {
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s" transform="rotate(-90 %s %s)">%s</text>`,
			intNum(pad+14), intNum(plotY+plotH/2.0), intNum(small), ctx.Theme.Fg(), intNum(pad+14), intNum(plotY+plotH/2.0), escText(m.yTitle)))
	}
	if m.xTitle != "" {
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s">%s</text>`,
			intNum(plotX+plotW/2.0), intNum(plotY+plotH+bottomMargin-8), intNum(small), ctx.Theme.Fg(), escText(m.xTitle)))
	}

	// X labels
	for i := range nPts {
		lbl := strconv.Itoa(i + 1)
		if i < len(m.xCats) {
			lbl = m.xCats[i]
		} else if m.xHasRange && nPts > 1 {
			v := m.xMin + float64(i)/float64(nPts-1)*(m.xMax-m.xMin)
			lbl = intNum(math.Round(v*100) / 100)
		}
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
			intNum(xSlotCenter(i)), intNum(plotY+plotH+18), intNum(small), ctx.Theme.Muted(), escText(lbl)))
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
				intNum(bx+1), intNum(top), intNum(max(2.0, bw-2)), intNum(h), col))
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
			path.WriteString(fmt.Sprintf("%s %s %s ", cmd, intNum(xSlotCenter(i)), intNum(yToSVG(v))))
		}
		out.WriteString(fmt.Sprintf(`<g class="pele-xy-line"><path d="%s" fill="none" stroke="%s" stroke-width="2.4"/>`,
			strings.TrimSpace(path.String()), col))
		for i, v := range s.values {
			out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="3.5" fill="%s" stroke="%s" stroke-width="1.5"/>`,
				intNum(xSlotCenter(i)), intNum(yToSVG(v)), col, ctx.Theme.Bg()))
		}
		out.WriteString(`</g>`)
	}

	totalW := plotX + plotW + pad
	totalH := plotY + plotH + bottomMargin + pad
	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("xychart", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
