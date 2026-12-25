package pele

import (
	"fmt"
	"strings"
)

func registerDiag_kanban() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramKanban,
		Section: "kanban",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
			return parseKanbanModel(src, ctx)
		},
	})
}

type kanbanCard struct {
	id       string
	label    string
	assigned string
	ticket   string
	priority string
}

type kanbanCol struct {
	id    string
	title string
	cards []*kanbanCard
}

type kanbanModel struct {
	title, accTitle, accDescr string
	ticketBaseURL             string
	cols                      []*kanbanCol
}

func (m *kanbanModel) DiagramType() DiagramType { return DiagramKanban }

func kanbanIndent(raw string) int {
	n := 0
	for _, r := range raw {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func kanbanParseNode(line string) (id, label string, meta map[string]string) {
	meta = map[string]string{}
	if idx := strings.Index(line, "@{"); idx >= 0 {
		if end := strings.LastIndex(line, "}"); end > idx {
			inner := line[idx+2 : end]
			for pair := range strings.SplitSeq(inner, ",") {
				if k, v, ok := strings.Cut(pair, ":"); ok {
					meta[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"'`)
				}
			}
			line = strings.TrimSpace(line[:idx])
		}
	}
	if lb := strings.Index(line, "["); lb >= 0 {
		if rb := strings.LastIndex(line, "]"); rb > lb {
			id = strings.TrimSpace(line[:lb])
			label = strings.Trim(strings.TrimSpace(line[lb+1:rb]), `"'`)
			return id, label, meta
		}
	}
	id = strings.Trim(strings.TrimSpace(line), `"'`)
	return id, id, meta
}

func parseKanbanModel(src string, ctx *parseContext) (diagramModel, *Error) {
	m := &kanbanModel{title: ctx.Title}
	if sec := ctx.Config.Section("kanban"); sec != nil {
		if v, ok := sec.Get("ticketBaseUrl"); ok {
			if s, ok := v.AsStr(); ok {
				m.ticketBaseURL = s
			}
		}
	}

	started := false
	colIndent := -1
	var curCol *kanbanCol

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "kanban") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramKanban, src, 0, "Expected kanban header", false, ctx.Origin)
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

		ind := kanbanIndent(rawLine)
		id, label, meta := kanbanParseNode(line)
		if colIndent < 0 || ind <= colIndent {
			colIndent = ind
			curCol = &kanbanCol{id: id, title: label}
			m.cols = append(m.cols, curCol)
		} else if curCol != nil {
			curCol.cards = append(curCol.cards, &kanbanCard{
				id:       id,
				label:    label,
				assigned: meta["assigned"],
				ticket:   meta["ticket"],
				priority: meta["priority"],
			})
		}
	}
	if !started {
		return nil, syntaxError(DiagramKanban, src, 0, "Expected kanban header", false, ctx.Origin)
	}
	return m, nil
}

func kanbanPriorityColor(ctx *renderContext, prio string) string {
	switch strings.ToLower(strings.TrimSpace(prio)) {
	case "very high", "high":
		return ctx.Theme.Critical()
	case "low", "very low":
		return ctx.Theme.Muted()
	default:
		return ctx.Theme.Accent()
	}
}

func (m *kanbanModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.82
	pad := spOptFloat(ctx.Options.Padding, 16.0)

	const colW = 210.0
	const colGap = 16.0
	const cardPad = 10.0
	const colHeaderH = 34.0

	maxColH := 100.0
	colHeights := make([]float64, len(m.cols))
	for i, col := range m.cols {
		h := colHeaderH + 10.0
		for _, card := range col.cards {
			ch := 42.0
			if card.assigned != "" || card.ticket != "" || card.priority != "" {
				ch += 18.0
			}
			h += ch + 10.0
		}
		colHeights[i] = max(84.0, h)
		maxColH = max(maxColH, colHeights[i])
	}

	nCols := max(1, len(m.cols))
	totalW := pad*2 + float64(nCols)*colW + float64(nCols-1)*colGap
	totalH := pad*2 + maxColH

	var out strings.Builder
	var links []LinkInfo

	for i, col := range m.cols {
		cx := pad + float64(i)*(colW+colGap)
		cy := pad
		accent := ctx.Theme.SeriesColor(i, ctx.Palette)
		out.WriteString(fmt.Sprintf(`<g class="pele-kanban-col" data-id="%s">`, escText(col.id)))
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="8" fill="%s" stroke="%s" stroke-width="1.2"/>`,
			intNum(cx), intNum(cy), intNum(colW), intNum(maxColH), ctx.Theme.Surface(), ctx.Theme.Border()))
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="4" rx="2" fill="%s"/>`,
			intNum(cx), intNum(cy), intNum(colW), accent))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="700" fill="%s">%s</text>`,
			intNum(cx+12), intNum(cy+22), intNum(size), ctx.Theme.Fg(), escText(col.title)))

		cardY := cy + colHeaderH + 6.0
		for _, card := range col.cards {
			hasMeta := card.assigned != "" || card.ticket != "" || card.priority != ""
			cardH := 42.0
			if hasMeta {
				cardH += 18.0
			}
			cardX := cx + cardPad
			cardW := colW - cardPad*2

			out.WriteString(fmt.Sprintf(`<g class="pele-kanban-card" data-id="%s">`, escText(card.id)))
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" stroke="%s" stroke-width="1"/>`,
				intNum(cardX), intNum(cardY), intNum(cardW), intNum(cardH), ctx.Theme.Bg(), ctx.Theme.Border()))
			if card.priority != "" {
				out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="3.5" height="%s" rx="1.5" fill="%s"/>`,
					intNum(cardX), intNum(cardY+4), intNum(cardH-8), kanbanPriorityColor(ctx, card.priority)))
			}
			lbl := layoutLabel(card.label, false, ctx.Measurer, size*0.92, cardW-18, TextStyleNone, nil, nil)
			out.WriteString(labelSVG(&lbl, cardX+10+lbl.Width/2.0, cardY+19, fmt.Sprintf(` font-size="%s" fill="%s"`, intNum(size*0.92), ctx.Theme.Fg()), ctx.Theme, ctx.Icons))

			if hasMeta {
				my := cardY + cardH - 10.0
				mx := cardX + 10.0
				if card.ticket != "" {
					if m.ticketBaseURL != "" {
						href := sanitizeURL(strings.ReplaceAll(m.ticketBaseURL, "#TICKET#", card.ticket))
						links = append(links, LinkInfo{ID: card.id, Href: href})
						out.WriteString(fmt.Sprintf(`<a href="%s"><text x="%s" y="%s" font-size="%s" font-weight="600" fill="%s">%s</text></a>`,
							escText(href), intNum(mx), intNum(my), intNum(small*0.9), ctx.Theme.Accent(), escText(card.ticket)))
					} else {
						out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="600" fill="%s">%s</text>`,
							intNum(mx), intNum(my), intNum(small*0.9), ctx.Theme.Accent(), escText(card.ticket)))
					}
					mx += ctx.Measurer.Width(card.ticket, small*0.9, TextStyleNone) + 10.0
				}
				if card.assigned != "" {
					out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
						intNum(mx), intNum(my), intNum(small*0.88), ctx.Theme.Muted(), escText(card.assigned)))
				}
			}
			out.WriteString(`</g>`)
			cardY += cardH + 10.0
		}
		out.WriteString(`</g>`)
	}

	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("kanban", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, links), nil
}
