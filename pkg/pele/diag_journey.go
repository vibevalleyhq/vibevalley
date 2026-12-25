package pele

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func registerDiag_journey() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramJourney,
		Section: "journey",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
			return parseJourneyModel(src, ctx)
		},
	})
}

type journeyTask struct {
	name   string
	score  int
	actors []string
}

type journeySection struct {
	name  string
	tasks []journeyTask
}

type journeyModel struct {
	title, accTitle, accDescr string
	sections                  []*journeySection
	actors                    []string
}

func (m *journeyModel) DiagramType() DiagramType { return DiagramJourney }

func parseJourneyModel(src string, ctx *parseContext) (diagramModel, *Error) {
	m := &journeyModel{title: ctx.Title}
	started := false
	var curSec *journeySection

	ensureSec := func() *journeySection {
		if curSec == nil {
			curSec = &journeySection{}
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
			if strings.HasPrefix(strings.ToLower(line), "journey") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramJourney, src, 0, "Expected journey header", false, ctx.Origin)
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
			curSec = &journeySection{name: strings.TrimSpace(line[len("section "):])}
			m.sections = append(m.sections, curSec)
			continue
		}
		// Task: `Install CLI: 5: Dev, CI`
		if task, ok := parseJourneyTask(m, line); ok {
			ensureSec().tasks = append(curSec.tasks, task)
		}
	}
	if !started {
		return nil, syntaxError(DiagramJourney, src, 0, "Expected journey header", false, ctx.Origin)
	}
	return m, nil
}

func parseJourneyTask(m *journeyModel, line string) (journeyTask, bool) {
	parts := strings.Split(line, ":")
	if len(parts) < 2 {
		return journeyTask{}, false
	}
	score, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil {
		score = 3
	}
	score = min(5, max(1, score))
	var actors []string
	if len(parts) >= 3 {
		for a := range strings.SplitSeq(parts[2], ",") {
			name := strings.TrimSpace(a)
			if name == "" {
				continue
			}
			actors = append(actors, name)
			if !slices.Contains(m.actors, name) {
				m.actors = append(m.actors, name)
			}
		}
	}
	return journeyTask{name: strings.TrimSpace(parts[0]), score: score, actors: actors}, true
}

func (m *journeyModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 18.0)

	const taskW = 148.0
	const taskGap = 16.0
	const secGap = 22.0
	const secH = 34.0
	const taskH = 44.0
	const trackH = 140.0

	legendW := 0.0
	if len(m.actors) > 0 {
		legendW = 112.0
	}
	startX := pad + legendW
	taskY := pad + secH + 14.0
	trackTop := taskY + taskH + 22.0
	trackBot := trackTop + trackH
	midY := (trackTop + trackBot) / 2.0

	actorColor := func(name string) string {
		idx := max(0, slices.Index(m.actors, name))
		return ctx.Theme.SeriesColor(idx, ctx.Palette)
	}

	var out strings.Builder
	// Actor legend on the left
	for i, a := range m.actors {
		ly := pad + 20.0 + float64(i)*22.0
		out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="6" fill="%s"/>`, intNum(pad+8), intNum(ly), actorColor(a)))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
			intNum(pad+20), intNum(ly), intNum(small), ctx.Theme.Fg(), escText(a)))
	}

	curX := startX
	type scorePt struct {
		x, y  float64
		score int
	}
	var pts []scorePt

	for si, sec := range m.sections {
		col := ctx.Theme.SeriesColor(si, ctx.Palette)
		nTasks := max(1, len(sec.tasks))
		secW := float64(nTasks)*taskW + float64(nTasks-1)*taskGap

		if sec.name != "" {
			out.WriteString(fmt.Sprintf(`<g class="pele-journey-section"><rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" fill-opacity="0.22" stroke="%s" stroke-width="1.3"/>`,
				intNum(curX), intNum(pad), intNum(secW), intNum(secH), col, col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text></g>`,
				intNum(curX+secW/2.0), intNum(pad+secH/2.0), intNum(size), ctx.Theme.Fg(), escText(sec.name)))
		}

		for ti, tk := range sec.tasks {
			tx := curX + float64(ti)*(taskW+taskGap)
			cx := tx + taskW/2.0
			sy := trackBot - float64(tk.score-1)/4.0*trackH
			pts = append(pts, scorePt{x: cx, y: sy, score: tk.score})

			out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="3 3" stroke-width="1.1"/>`,
				intNum(cx), intNum(taskY+taskH), intNum(cx), intNum(trackBot), ctx.Theme.Border()))
			out.WriteString(fmt.Sprintf(`<g class="pele-journey-task"><rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" stroke="%s" stroke-width="1.2"/>`,
				intNum(tx), intNum(taskY), intNum(taskW), intNum(taskH), ctx.Theme.Surface(), ctx.Theme.Border()))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
				intNum(cx), intNum(taskY+taskH/2.0), intNum(small), ctx.Theme.Fg(), escText(tk.name)))

			for ai, a := range tk.actors {
				out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="5" fill="%s" stroke="%s" stroke-width="1.2"/>`,
					intNum(tx+12+float64(ai)*12), intNum(taskY), actorColor(a), ctx.Theme.Bg()))
			}
			out.WriteString(`</g>`)
		}
		curX += secW + secGap
	}

	totalW := max(260.0, curX-secGap+pad)
	// Horizontal midline across score track
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"/>`,
		intNum(startX), intNum(midY), intNum(totalW-pad), intNum(midY), ctx.Theme.Line()))

	// Score polyline + mood circles
	if len(pts) > 1 {
		var path strings.Builder
		for i, p := range pts {
			cmd := "L"
			if i == 0 {
				cmd = "M"
			}
			path.WriteString(fmt.Sprintf("%s %s %s ", cmd, intNum(p.x), intNum(p.y)))
		}
		out.WriteString(fmt.Sprintf(`<path d="%s" fill="none" stroke="%s" stroke-width="2"/>`, strings.TrimSpace(path.String()), ctx.Theme.Accent()))
	}
	for _, p := range pts {
		out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="10" fill="%s" stroke="%s" stroke-width="1.6"/>`,
			intNum(p.x), intNum(p.y), ctx.Theme.Surface(), ctx.Theme.Accent()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%d</text>`,
			intNum(p.x), intNum(p.y), intNum(small*0.85), ctx.Theme.Fg(), p.score))
	}

	totalH := trackBot + 24.0 + pad
	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("journey", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
