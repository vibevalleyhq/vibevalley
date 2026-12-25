package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func registerDiag_pie() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramPie,
		Section: "pie",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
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

func parsePieModel(src string, ctx *parseContext) (diagramModel, *Error) {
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
			return nil, syntaxError(DiagramPie, src, 0, "Expected pie header", false, ctx.Origin)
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
		return nil, syntaxError(DiagramPie, src, 0, "Expected pie header", false, ctx.Origin)
	}
	return m, nil
}

func (m *pieModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 13.5)
	small := size * 0.86
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	total := 0.0
	for _, s := range m.slices {
		total += s.value
	}
	if total <= 0 {
		return ctx.Finish("pie", 220, 120, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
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
				intNum(cx), intNum(cy), intNum(radius), col, ctx.Theme.Bg()))
		} else {
			x1, y1 := cx+radius*math.Cos(ang), cy+radius*math.Sin(ang)
			x2, y2 := cx+radius*math.Cos(ang+sweep), cy+radius*math.Sin(ang+sweep)
			large := 0
			if sweep > math.Pi {
				large = 1
			}
			d := fmt.Sprintf("M %s %s L %s %s A %s %s 0 %d 1 %s %s Z",
				intNum(cx), intNum(cy), intNum(x1), intNum(y1), intNum(radius), intNum(radius), large, intNum(x2), intNum(y2))
			out.WriteString(fmt.Sprintf(`<path class="pele-pie-slice" d="%s" fill="%s" stroke="%s" stroke-width="1.5"/>`, d, col, ctx.Theme.Bg()))
		}

		// Percentage label inside wedge if large enough
		if frac >= 0.06 {
			mid := ang + sweep/2.0
			lx, ly := cx+radius*0.64*math.Cos(mid), cy+radius*0.64*math.Sin(mid)
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%d%%</text>`,
				intNum(lx), intNum(ly), intNum(small), ctx.Theme.Fg(), int(math.Round(frac*100))))
		}

		// Legend row
		ly := pad + 26.0 + float64(i)*24.0
		legText := s.label
		if m.showData {
			legText = fmt.Sprintf("%s [%s]", s.label, intNum(s.value))
		}
		legendW = max(legendW, ctx.Measurer.Width(legText, small, TextStyleNone)+28.0)
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="14" height="14" rx="3" fill="%s"/>`, intNum(legendX), intNum(ly-7), col))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
			intNum(legendX+22), intNum(ly), intNum(small), ctx.Theme.Fg(), escText(legText)))
		ang += sweep
	}

	totalW := legendX + legendW + pad
	totalH := max(cy+radius+8.0+pad, pad*2+float64(len(m.slices))*24.0+24.0)
	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("pie", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
