package pele

import (
	"fmt"
	"strings"
)

func registerDiag_timeline() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramTimeline,
		Section: "timeline",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseTimelineModel(src, ctx)
		},
	})
}

type tlPeriod struct {
	label  string
	events []string
}

type tlSection struct {
	name    string
	periods []*tlPeriod
}

type timelineModel struct {
	title, accTitle, accDescr string
	sections                  []*tlSection
}

func (m *timelineModel) DiagramType() DiagramType { return DiagramTimeline }

func parseTimelineModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &timelineModel{title: ctx.Title}
	started := false
	var curSec *tlSection
	var curPer *tlPeriod

	ensureSec := func() *tlSection {
		if curSec == nil {
			curSec = &tlSection{}
			m.sections = append(m.sections, curSec)
		}
		return curSec
	}

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "timeline") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramTimeline, src, 0, "Expected timeline header", false, ctx.Origin)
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
		low := strings.ToLower(line)
		if strings.HasPrefix(low, "title ") {
			m.title = strings.Trim(strings.TrimSpace(line[len("title "):]), `"`)
			continue
		}
		if strings.HasPrefix(low, "section ") {
			curSec = &tlSection{name: strings.TrimSpace(line[len("section "):])}
			m.sections = append(m.sections, curSec)
			curPer = nil
			continue
		}
		if rest, ok := strings.CutPrefix(line, ":"); ok {
			if curPer != nil {
				for part := range strings.SplitSeq(rest, ":") {
					if ev := strings.TrimSpace(part); ev != "" {
						curPer.events = append(curPer.events, ev)
					}
				}
			}
			continue
		}
		parts := strings.Split(line, ":")
		per := &tlPeriod{label: strings.TrimSpace(parts[0])}
		for _, p := range parts[1:] {
			if ev := strings.TrimSpace(p); ev != "" {
				per.events = append(per.events, ev)
			}
		}
		ensureSec().periods = append(curSec.periods, per)
		curPer = per
	}
	if !started {
		return nil, SyntaxError(DiagramTimeline, src, 0, "Expected timeline header", false, ctx.Origin)
	}
	return m, nil
}

func (m *timelineModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.86
	pad := spOptFloat(ctx.Options.Padding, 18.0)

	const colW = 152.0
	const colGap = 16.0
	const secGap = 24.0
	const secH = 34.0
	const perH = 36.0
	const evH = 34.0
	const evGap = 10.0

	hasSecHeader := false
	maxEv := 0
	for _, s := range m.sections {
		if s.name != "" {
			hasSecHeader = true
		}
		for _, p := range s.periods {
			maxEv = max(maxEv, len(p.events))
		}
	}

	perY := pad
	if hasSecHeader {
		perY += secH + 14.0
	}
	axisY := perY + perH + 14.0
	evStartY := axisY + 18.0

	var out strings.Builder
	curX := pad
	for si, sec := range m.sections {
		col := ctx.Theme.SeriesColor(si, ctx.Palette)
		nPer := max(1, len(sec.periods))
		secW := float64(nPer)*colW + float64(nPer-1)*colGap

		if sec.name != "" {
			out.WriteString(fmt.Sprintf(`<g class="pele-timeline-section"><rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" fill-opacity="0.22" stroke="%s" stroke-width="1.3"/>`,
				Num(curX), Num(pad), Num(secW), Num(secH), col, col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text></g>`,
				Num(curX+secW/2.0), Num(pad+secH/2.0), Num(size), ctx.Theme.Fg(), EscText(sec.name)))
		}

		for pi, per := range sec.periods {
			px := curX + float64(pi)*(colW+colGap)
			out.WriteString(fmt.Sprintf(`<g class="pele-timeline-period"><rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" stroke="%s" stroke-width="1.3"/>`,
				Num(px), Num(perY), Num(colW), Num(perH), ctx.Theme.Surface(), col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%s</text></g>`,
				Num(px+colW/2.0), Num(perY+perH/2.0), Num(small), ctx.Theme.Fg(), EscText(per.label)))

			if len(per.events) > 0 {
				stemEnd := evStartY + float64(len(per.events)-1)*(evH+evGap) + evH/2.0
				out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="3 3" stroke-width="1.2"/>`,
					Num(px+colW/2.0), Num(axisY), Num(px+colW/2.0), Num(stemEnd), ctx.Theme.Border()))
			}
			for ei, ev := range per.events {
				ey := evStartY + float64(ei)*(evH+evGap)
				out.WriteString(fmt.Sprintf(`<g class="pele-timeline-event"><rect x="%s" y="%s" width="%s" height="%s" rx="5" fill="%s" fill-opacity="0.14" stroke="%s" stroke-width="1"/>`,
					Num(px+6), Num(ey), Num(colW-12), Num(evH), col, ctx.Theme.Border()))
				out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" fill="%s">%s</text></g>`,
					Num(px+colW/2.0), Num(ey+evH/2.0), Num(small*0.92), ctx.Theme.Fg(), EscText(ev)))
			}
		}
		curX += secW + secGap
	}

	totalW := max(240.0, curX-secGap+pad)
	// Horizontal timeline bar with arrowhead
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="2"/>%s`,
		Num(pad), Num(axisY), Num(totalW-pad), Num(axisY), ctx.Theme.Line(),
		Marker("arrow", totalW-pad, axisY, 1, 0, ctx.Theme.Line(), ctx.Theme.Bg())))

	totalH := evStartY + float64(max(1, maxEv))*(evH+evGap) + pad
	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("timeline", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
