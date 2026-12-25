package pele

import (
	"fmt"
	"strings"
)

func registerDiag_timeline() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramTimeline,
		Section: "timeline",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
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

func parseTimelineModel(src string, ctx *parseContext) (diagramModel, *Error) {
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
			return nil, syntaxError(DiagramTimeline, src, 0, "Expected timeline header", false, ctx.Origin)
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
		return nil, syntaxError(DiagramTimeline, src, 0, "Expected timeline header", false, ctx.Origin)
	}
	return m, nil
}

func (m *timelineModel) Render(ctx *renderContext) (intRendered, *Error) {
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
				intNum(curX), intNum(pad), intNum(secW), intNum(secH), col, col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text></g>`,
				intNum(curX+secW/2.0), intNum(pad+secH/2.0), intNum(size), ctx.Theme.Fg(), escText(sec.name)))
		}

		for pi, per := range sec.periods {
			px := curX + float64(pi)*(colW+colGap)
			out.WriteString(fmt.Sprintf(`<g class="pele-timeline-period"><rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" stroke="%s" stroke-width="1.3"/>`,
				intNum(px), intNum(perY), intNum(colW), intNum(perH), ctx.Theme.Surface(), col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%s</text></g>`,
				intNum(px+colW/2.0), intNum(perY+perH/2.0), intNum(small), ctx.Theme.Fg(), escText(per.label)))

			if len(per.events) > 0 {
				stemEnd := evStartY + float64(len(per.events)-1)*(evH+evGap) + evH/2.0
				out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="3 3" stroke-width="1.2"/>`,
					intNum(px+colW/2.0), intNum(axisY), intNum(px+colW/2.0), intNum(stemEnd), ctx.Theme.Border()))
			}
			for ei, ev := range per.events {
				ey := evStartY + float64(ei)*(evH+evGap)
				out.WriteString(fmt.Sprintf(`<g class="pele-timeline-event"><rect x="%s" y="%s" width="%s" height="%s" rx="5" fill="%s" fill-opacity="0.14" stroke="%s" stroke-width="1"/>`,
					intNum(px+6), intNum(ey), intNum(colW-12), intNum(evH), col, ctx.Theme.Border()))
				out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" fill="%s">%s</text></g>`,
					intNum(px+colW/2.0), intNum(ey+evH/2.0), intNum(small*0.92), ctx.Theme.Fg(), escText(ev)))
			}
		}
		curX += secW + secGap
	}

	totalW := max(240.0, curX-secGap+pad)
	// Horizontal timeline bar with arrowhead
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="2"/>%s`,
		intNum(pad), intNum(axisY), intNum(totalW-pad), intNum(axisY), ctx.Theme.Line(),
		marker("arrow", totalW-pad, axisY, 1, 0, ctx.Theme.Line(), ctx.Theme.Bg())))

	totalH := evStartY + float64(max(1, maxEv))*(evH+evGap) + pad
	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("timeline", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
