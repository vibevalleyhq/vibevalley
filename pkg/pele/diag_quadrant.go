package pele

import (
	"fmt"
	"strconv"
	"strings"
)

func registerDiag_quadrant() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramQuadrantChart,
		Section: "quadrantChart",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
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

func parseQuadrantModel(src string, ctx *parseContext) (diagramModel, *Error) {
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
			return nil, syntaxError(DiagramQuadrantChart, src, 0, "Expected quadrantChart header", false, ctx.Origin)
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
			if pt, ok := parseQuadrantPoint(line); ok {
				m.points = append(m.points, pt)
			}
		}
	}
	if !started {
		return nil, syntaxError(DiagramQuadrantChart, src, 0, "Expected quadrantChart header", false, ctx.Origin)
	}
	return m, nil
}

// parseQuadrantPoint parses a point line like `Alpha: [0.25, 0.85]`.
func parseQuadrantPoint(line string) (quadrantPoint, bool) {
	namePart, rhs, ok := strings.Cut(line, ":")
	if !ok {
		return quadrantPoint{}, false
	}
	lb := strings.Index(rhs, "[")
	if lb < 0 {
		return quadrantPoint{}, false
	}
	rb := strings.Index(rhs[lb:], "]")
	if rb <= 0 {
		return quadrantPoint{}, false
	}
	parts := strings.Split(rhs[lb+1:lb+rb], ",")
	if len(parts) < 2 {
		return quadrantPoint{}, false
	}
	x, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	y, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err1 != nil || err2 != nil {
		return quadrantPoint{}, false
	}
	name := namePart
	if before, _, hasCls := strings.Cut(name, ":::"); hasCls {
		name = before
	}
	return quadrantPoint{
		label: strings.Trim(strings.TrimSpace(name), `"`),
		x:     min(1.0, max(0.0, x)),
		y:     min(1.0, max(0.0, y)),
	}, true
}

func (m *quadrantModel) Render(ctx *renderContext) (intRendered, *Error) {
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
			intNum(b.x), intNum(b.y), intNum(halfW), intNum(halfH), fill, ctx.Theme.Border()))
		if b.label != "" {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s">%s</text>`,
				intNum(b.x+halfW/2.0), intNum(b.y+20), intNum(small), ctx.Theme.Muted(), escText(b.label)))
		}
	}

	// Outer border + crosshairs
	out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" fill="none" stroke="%s" stroke-width="1.5"/>`,
		intNum(plotX), intNum(plotY), intNum(plotW), intNum(plotH), ctx.Theme.Line()))

	// Axis labels
	if m.xLeft != "" {
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s">%s</text>`,
			intNum(plotX+halfW/2.0), intNum(plotY+plotH+20), intNum(small), ctx.Theme.Fg(), escText(m.xLeft)))
	}
	if m.xRight != "" {
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s">%s</text>`,
			intNum(plotX+halfW*1.5), intNum(plotY+plotH+20), intNum(small), ctx.Theme.Fg(), escText(m.xRight)))
	}
	if m.yTop != "" {
		tx, ty := pad+14.0, plotY+halfH/2.0
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s" transform="rotate(-90 %s %s)">%s</text>`,
			intNum(tx), intNum(ty), intNum(small), ctx.Theme.Fg(), intNum(tx), intNum(ty), escText(m.yTop)))
	}
	if m.yBottom != "" {
		tx, ty := pad+14.0, plotY+halfH*1.5
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s" transform="rotate(-90 %s %s)">%s</text>`,
			intNum(tx), intNum(ty), intNum(small), ctx.Theme.Fg(), intNum(tx), intNum(ty), escText(m.yBottom)))
	}

	// Plotted points
	for i, pt := range m.points {
		px := plotX + pt.x*plotW
		py := plotY + (1.0-pt.y)*plotH
		col := ctx.Theme.SeriesColor(i, ctx.Palette)
		out.WriteString(fmt.Sprintf(`<g class="pele-quadrant-point"><circle cx="%s" cy="%s" r="6" fill="%s" stroke="%s" stroke-width="1.5"/>`,
			intNum(px), intNum(py), col, ctx.Theme.Bg()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text></g>`,
			intNum(px), intNum(py+18), intNum(small), ctx.Theme.Fg(), escText(pt.label)))
	}

	totalW := plotX + plotW + pad
	totalH := plotY + plotH + bottomMargin + pad
	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("quadrantChart", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
