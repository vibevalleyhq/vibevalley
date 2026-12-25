package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func registerDiag_radar() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramRadar,
		Section: "radar",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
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

func parseRadarModel(src string, ctx *parseContext) (diagramModel, *Error) {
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
			return nil, syntaxError(DiagramRadar, src, 0, "Expected radar header", false, ctx.Origin)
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
		case "axis":
			for part := range strings.SplitSeq(rest, ",") {
				id, lbl := radarParseIDLabel(part)
				if id != "" {
					m.axes = append(m.axes, radarAxis{id: id, label: lbl})
				}
			}
		case "curve":
			// `c1["Go"]{90, 95, 88, 92, 85}`
			if curve, ok := parseRadarCurve(rest); ok {
				m.curves = append(m.curves, curve)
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
		return nil, syntaxError(DiagramRadar, src, 0, "Expected radar header", false, ctx.Origin)
	}
	return m, nil
}

func parseRadarCurve(rest string) (radarCurve, bool) {
	lb := strings.Index(rest, "{")
	if lb < 0 {
		return radarCurve{}, false
	}
	rb := strings.LastIndex(rest, "}")
	if rb <= lb {
		return radarCurve{}, false
	}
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
	return radarCurve{id: id, label: lbl, values: vals}, true
}

func (m *radarModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	nAxes := len(m.axes)
	if nAxes < 3 {
		return ctx.Finish("radar", 200, 120, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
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
				intNum(cx), intNum(cy), intNum(r), ctx.Theme.Border()))
		} else {
			var pts strings.Builder
			for i := range nAxes {
				a := angleOf(i)
				pts.WriteString(fmt.Sprintf("%s,%s ", intNum(cx+r*math.Cos(a)), intNum(cy+r*math.Sin(a))))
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
			intNum(cx), intNum(cy), intNum(ex), intNum(ey), ctx.Theme.Border()))
		lx, ly := cx+(radius+22)*math.Cos(a), cy+(radius+20)*math.Sin(a)
		anchor := "middle"
		if math.Cos(a) > 0.25 {
			anchor = "start"
		} else if math.Cos(a) < -0.25 {
			anchor = "end"
		}
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="%s" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%s</text>`,
			intNum(lx), intNum(ly), anchor, intNum(small), ctx.Theme.Fg(), escText(ax.label)))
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
			pts.WriteString(fmt.Sprintf("%s,%s ", intNum(px), intNum(py)))
			dots.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="3.5" fill="%s" stroke="%s" stroke-width="1.2"/>`,
				intNum(px), intNum(py), col, ctx.Theme.Bg()))
		}
		out.WriteString(fmt.Sprintf(`<g class="pele-radar-curve" data-id="%s"><polygon points="%s" fill="%s" fill-opacity="0.24" stroke="%s" stroke-width="2"/>%s</g>`,
			escText(c.id), strings.TrimSpace(pts.String()), col, col, dots.String()))
	}

	// Optional legend below chart
	legendH := 0.0
	if m.showLegend && len(m.curves) > 0 {
		legendH = 28.0
		ly := cy + radius + 44.0
		lx := pad + 24.0
		for ci, c := range m.curves {
			col := ctx.Theme.SeriesColor(ci, ctx.Palette)
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="12" height="12" rx="2" fill="%s"/>`, intNum(lx), intNum(ly-6), col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
				intNum(lx+18), intNum(ly), intNum(small), ctx.Theme.Fg(), escText(c.label)))
			lx += 28.0 + ctx.Measurer.Width(c.label, small, TextStyleNone) + 16.0
		}
	}

	totalW := cx + radius + 84.0 + pad
	totalH := cy + radius + 36.0 + legendH + pad
	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("radar", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
