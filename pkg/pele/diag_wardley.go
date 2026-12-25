package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func registerDiag_wardley() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramWardley,
		Section: "wardley-beta",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
			return parseWardleyModel(src, ctx)
		},
	})
}

type wardleyStage struct {
	name string
	pos  float64
}

type wardleyNode struct {
	name     string
	anchor   bool
	vis, evo float64
	strategy string // build | buy | outsource | market
	inertia  bool
	ldx, ldy float64
}

type wardleyLink struct {
	from, to, style, label string
}

type wardleyPipeline struct {
	parent   string
	children []*wardleyNode
}

type wardleyEvolve struct {
	name      string
	targetEvo float64
}

type wardleyNote struct {
	text     string
	vis, evo float64
}

type wardleyAnnotation struct {
	num      string
	vis, evo float64
	text     string
}

type wardleyForce struct {
	name     string
	accel    bool
	vis, evo float64
}

type wardleyModel struct {
	title, accTitle, accDescr string
	width, height             float64
	showGrid                  bool
	stages                    []wardleyStage
	nodes                     []*wardleyNode
	byName                    map[string]*wardleyNode
	links                     []wardleyLink
	pipelines                 []*wardleyPipeline
	evolves                   []wardleyEvolve
	notes                     []wardleyNote
	annBoxSet                 bool
	annBoxVis, annBoxEvo      float64
	annotations               []wardleyAnnotation
	forces                    []wardleyForce
}

func (m *wardleyModel) DiagramType() DiagramType { return DiagramWardley }

func wardleyParseBracketFloats(s string) ([]float64, string, bool) {
	lb := strings.Index(s, "[")
	if lb < 0 {
		return nil, s, false
	}
	rb := strings.Index(s[lb:], "]")
	if rb < 0 {
		return nil, s, false
	}
	inner := s[lb+1 : lb+rb]
	var vals []float64
	for p := range strings.SplitSeq(inner, ",") {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return nil, s, false
		}
		vals = append(vals, v)
	}
	rem := strings.TrimSpace(s[:lb] + " " + s[lb+rb+1:])
	return vals, rem, true
}

func wardleyCheckCoord(vis, evo float64) *Error {
	if vis < 0 || vis > 1 || evo < 0 || evo > 1 {
		return newError(fmt.Sprintf("Wardley coordinate [%v, %v] out of [0, 1] range", vis, evo), ErrorSemantic).WithDiagramType(DiagramWardley)
	}
	return nil
}

func parseWardleyModel(src string, ctx *parseContext) (diagramModel, *Error) {
	m := &wardleyModel{
		title:  ctx.Title,
		width:  760,
		height: 520,
		byName: map[string]*wardleyNode{},
		stages: []wardleyStage{
			{"Genesis", 0.25},
			{"Custom-Built", 0.50},
			{"Product", 0.75},
			{"Commodity", 1.00},
		},
	}
	for _, secName := range []string{"wardley-beta", "wardley"} {
		if sec := ctx.Config.Section(secName); sec != nil {
			if v, ok := sec.Get("showGrid"); ok {
				if b, ok := v.AsBool(); ok {
					m.showGrid = b
				}
			}
		}
	}

	started := false
	var curPipe *wardleyPipeline

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") || strings.HasPrefix(line, "//") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "wardley") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramWardley, src, 0, "Expected wardley header", false, ctx.Origin)
		}
		if curPipe != nil {
			if line == "}" {
				curPipe = nil
				continue
			}
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "component ") {
				rest := strings.TrimSpace(line[len("component "):])
				coords, rem, ok := wardleyParseBracketFloats(rest)
				if ok && len(coords) >= 1 {
					evo := coords[0]
					if err := wardleyCheckCoord(0.5, evo); err != nil {
						return nil, err
					}
					parent := m.byName[curPipe.parent]
					child := &wardleyNode{name: strings.Trim(rem, `"`), vis: parent.vis, evo: evo}
					curPipe.children = append(curPipe.children, child)
					m.byName[child.name] = child
				}
			}
			continue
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
			continue
		case "size":
			if vals, _, ok := wardleyParseBracketFloats(rest); ok && len(vals) >= 2 && vals[0] > 0 && vals[1] > 0 {
				m.width, m.height = vals[0], vals[1]
			}
			continue
		case "evolution":
			var stages []wardleyStage
			parts := strings.Split(rest, "->")
			for i, p := range parts {
				p = strings.TrimSpace(p)
				pos := float64(i+1) / float64(len(parts))
				name := p
				if n, at, ok := strings.Cut(p, "@"); ok {
					name = strings.TrimSpace(n)
					if v, err := strconv.ParseFloat(strings.TrimSpace(at), 64); err == nil {
						pos = v
					}
				}
				stages = append(stages, wardleyStage{name: name, pos: pos})
			}
			if len(stages) > 0 {
				m.stages = stages
			}
			continue
		case "anchor", "component":
			// Optional `label [dx, dy]` suffix
			ldx, ldy := 0.0, 0.0
			if idx := strings.Index(strings.ToLower(rest), " label "); idx >= 0 {
				if lv, _, ok := wardleyParseBracketFloats(rest[idx+7:]); ok && len(lv) >= 2 {
					ldx, ldy = lv[0], lv[1]
				}
				rest = strings.TrimSpace(rest[:idx])
			}
			coords, rem, ok := wardleyParseBracketFloats(rest)
			if !ok || len(coords) < 2 {
				return nil, newError("component missing coordinates", ErrorSemantic).WithDiagramType(DiagramWardley)
			}
			if err := wardleyCheckCoord(coords[0], coords[1]); err != nil {
				return nil, err
			}
			strategy := ""
			for _, st := range []string{"build", "buy", "outsource", "market"} {
				tok := "(" + st + ")"
				if strings.Contains(strings.ToLower(rem), tok) {
					strategy = st
					i := strings.Index(strings.ToLower(rem), tok)
					rem = strings.TrimSpace(rem[:i] + " " + rem[i+len(tok):])
				}
			}
			inertia := false
			if before, ok := strings.CutSuffix(strings.ToLower(rem), " inertia"); ok {
				inertia = true
				rem = strings.TrimSpace(rem[:len(before)])
			}
			n := &wardleyNode{
				name:     strings.Trim(strings.TrimSpace(rem), `"`),
				anchor:   kw == "anchor",
				vis:      coords[0],
				evo:      coords[1],
				strategy: strategy,
				inertia:  inertia,
				ldx:      ldx,
				ldy:      ldy,
			}
			m.nodes = append(m.nodes, n)
			m.byName[n.name] = n
			continue
		case "pipeline":
			name := strings.TrimSpace(strings.TrimSuffix(rest, "{"))
			if _, ok := m.byName[name]; !ok {
				return nil, newError("pipeline parent not found: "+name, ErrorSemantic).WithDiagramType(DiagramWardley)
			}
			pipe := &wardleyPipeline{parent: name}
			m.pipelines = append(m.pipelines, pipe)
			if strings.HasSuffix(rest, "{") {
				curPipe = pipe
			}
			continue
		case "evolve":
			// `evolve Name targetEvo`
			if len(fields) >= 3 {
				if target, err := strconv.ParseFloat(fields[len(fields)-1], 64); err == nil {
					if err := wardleyCheckCoord(0.5, target); err != nil {
						return nil, err
					}
					name := strings.TrimSpace(strings.TrimSuffix(rest, fields[len(fields)-1]))
					m.evolves = append(m.evolves, wardleyEvolve{name: strings.Trim(name, `"`), targetEvo: target})
				}
			}
			continue
		case "note":
			if coords, rem, ok := wardleyParseBracketFloats(rest); ok && len(coords) >= 2 {
				if err := wardleyCheckCoord(coords[0], coords[1]); err != nil {
					return nil, err
				}
				m.notes = append(m.notes, wardleyNote{text: strings.Trim(rem, `"`), vis: coords[0], evo: coords[1]})
			}
			continue
		case "annotations":
			if coords, _, ok := wardleyParseBracketFloats(rest); ok && len(coords) >= 2 {
				m.annBoxSet, m.annBoxVis, m.annBoxEvo = true, coords[0], coords[1]
			}
			continue
		case "annotation":
			// `annotation 1, [0.43, 0.35] "Standardizing kettles"`
			if numStr, after, ok := strings.Cut(rest, ","); ok {
				if coords, rem, ok := wardleyParseBracketFloats(after); ok && len(coords) >= 2 {
					m.annotations = append(m.annotations, wardleyAnnotation{
						num:  strings.TrimSpace(numStr),
						vis:  coords[0],
						evo:  coords[1],
						text: strings.Trim(strings.TrimSpace(rem), `"`),
					})
				}
			}
			continue
		case "accelerator", "deaccelerator":
			if coords, rem, ok := wardleyParseBracketFloats(rest); ok && len(coords) >= 2 {
				if err := wardleyCheckCoord(coords[0], coords[1]); err != nil {
					return nil, err
				}
				m.forces = append(m.forces, wardleyForce{
					name:  strings.Trim(rem, `"`),
					accel: kw == "accelerator",
					vis:   coords[0],
					evo:   coords[1],
				})
			}
			continue
		}

		// Links: `A -> B`, `A +> B ; "label"`, `A -.-> B`
		linkPart, label := line, ""
		if before, after, ok := strings.Cut(line, ";"); ok {
			linkPart = strings.TrimSpace(before)
			label = strings.Trim(strings.TrimSpace(after), `"`)
		}
		for _, op := range []string{"-.->", "+<>", "+>", "+<", "->"} {
			if from, to, ok := strings.Cut(linkPart, op); ok {
				m.links = append(m.links, wardleyLink{
					from:  strings.Trim(strings.TrimSpace(from), `"`),
					to:    strings.Trim(strings.TrimSpace(to), `"`),
					style: op,
					label: label,
				})
				break
			}
		}
	}
	if !started {
		return nil, syntaxError(DiagramWardley, src, 0, "Expected wardley header", false, ctx.Origin)
	}
	return m, nil
}

func (m *wardleyModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	axisLeft, axisBottom := 46.0, 38.0
	plotX := pad + axisLeft
	plotY := pad
	plotW := m.width - axisLeft - pad*2
	plotH := m.height - axisBottom - pad*2
	if plotW < 240 {
		plotW = 240
	}
	if plotH < 180 {
		plotH = 180
	}
	px := func(evo float64) float64 { return plotX + evo*plotW }
	py := func(vis float64) float64 { return plotY + (1.0-vis)*plotH }

	var out strings.Builder
	// Optional background grid
	if m.showGrid {
		out.WriteString(fmt.Sprintf(`<g class="pele-wardley-grid" stroke="%s" stroke-opacity="0.22" stroke-width="1">`, ctx.Theme.Border()))
		for i := 1; i < 10; i++ {
			f := float64(i) / 10.0
			out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s"/>`, intNum(px(f)), intNum(plotY), intNum(px(f)), intNum(plotY+plotH)))
			out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s"/>`, intNum(plotX), intNum(py(f)), intNum(plotX+plotW), intNum(py(f))))
		}
		out.WriteString(`</g>`)
	}

	// Evolution stage dividers + labels
	prevPos := 0.0
	for i, st := range m.stages {
		if i > 0 {
			sx := px(prevPos)
			out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="4 4" stroke-width="1"/>`,
				intNum(sx), intNum(plotY), intNum(sx), intNum(plotY+plotH), ctx.Theme.Border()))
		}
		midX := px((prevPos + st.pos) / 2.0)
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
			intNum(midX), intNum(plotY+plotH+18), intNum(small), ctx.Theme.Muted(), escText(st.name)))
		prevPos = st.pos
	}

	// Axes (Value Chain Y, Evolution X)
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"/>`,
		intNum(plotX), intNum(plotY+plotH), intNum(plotX), intNum(plotY), ctx.Theme.Line()))
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"/>`,
		intNum(plotX), intNum(plotY+plotH), intNum(plotX+plotW), intNum(plotY+plotH), ctx.Theme.Line()))
	out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s" transform="rotate(-90 %s %s)">Value Chain (Visibility)</text>`,
		intNum(pad+14), intNum(plotY+plotH/2.0), intNum(small), ctx.Theme.Muted(), intNum(pad+14), intNum(plotY+plotH/2.0)))

	// Pipelines
	for _, pipe := range m.pipelines {
		parent, ok := m.byName[pipe.parent]
		if !ok || len(pipe.children) == 0 {
			continue
		}
		minEvo, maxEvo := math.Inf(1), math.Inf(-1)
		for _, ch := range pipe.children {
			minEvo = min(minEvo, ch.evo)
			maxEvo = max(maxEvo, ch.evo)
		}
		x1, x2 := px(minEvo)-10, px(maxEvo)+10
		y := py(parent.vis)
		out.WriteString(fmt.Sprintf(`<g class="pele-wardley-pipeline"><rect x="%s" y="%s" width="%s" height="22" rx="4" fill="%s" fill-opacity="0.16" stroke="%s" stroke-width="1.4"/>`,
			intNum(x1), intNum(y-11), intNum(max(24.0, x2-x1)), ctx.Theme.Accent(), ctx.Theme.Border()))
		for _, ch := range pipe.children {
			cx := px(ch.evo)
			out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="4.5" fill="%s" stroke="%s" stroke-width="1.4"/>`, intNum(cx), intNum(y), ctx.Theme.Bg(), ctx.Theme.Fg()))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`, intNum(cx), intNum(y+22), intNum(small*0.88), ctx.Theme.Fg(), escText(ch.name)))
		}
		out.WriteString(`</g>`)
	}

	// Links
	for _, l := range m.links {
		a, ok1 := m.byName[l.from]
		b, ok2 := m.byName[l.to]
		if !ok1 || !ok2 {
			continue
		}
		x1, y1, x2, y2 := px(a.evo), py(a.vis), px(b.evo), py(b.vis)
		dash := ""
		stroke := ctx.Theme.Line()
		if l.style == "-.->" {
			dash = ` stroke-dasharray="5 3"`
		} else if strings.HasPrefix(l.style, "+") {
			stroke = ctx.Theme.Accent()
		}
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"%s/>`,
			intNum(x1), intNum(y1), intNum(x2), intNum(y2), stroke, dash))
		if l.label != "" {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
				intNum((x1+x2)/2.0), intNum((y1+y2)/2.0-5), intNum(small*0.86), ctx.Theme.Muted(), escText(l.label)))
		}
	}

	// Evolutions
	for _, ev := range m.evolves {
		n, ok := m.byName[ev.name]
		if !ok {
			continue
		}
		x1, y1, x2 := px(n.evo), py(n.vis), px(ev.targetEvo)
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6" stroke-dasharray="5 3"/>%s`,
			intNum(x1), intNum(y1), intNum(x2), intNum(y1), ctx.Theme.Accent(), marker("arrow", x2, y1, x2-x1, 0, ctx.Theme.Accent(), ctx.Theme.Bg())))
		out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="5" fill="%s" stroke="%s" stroke-width="1.6"/>`,
			intNum(x2), intNum(y1), ctx.Theme.Bg(), ctx.Theme.Accent()))
	}

	// Components & anchors
	for _, n := range m.nodes {
		x, y := px(n.evo), py(n.vis)
		if n.strategy != "" {
			out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="11" fill="%s" fill-opacity="0.18" stroke="%s" stroke-width="1.2"/>`,
				intNum(x), intNum(y), ctx.Theme.Accent(), ctx.Theme.Accent()))
		}
		if n.inertia {
			out.WriteString(fmt.Sprintf(`<rect class="pele-wardley-inertia" x="%s" y="%s" width="4" height="16" fill="%s"/>`,
				intNum(x+9), intNum(y-8), ctx.Theme.Fg()))
		}
		if n.anchor {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="700" fill="%s">%s</text>`,
				intNum(x), intNum(y-6), intNum(size), ctx.Theme.Fg(), escText(n.name)))
		} else {
			out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="5.5" fill="%s" stroke="%s" stroke-width="1.8"/>`,
				intNum(x), intNum(y), ctx.Theme.Bg(), ctx.Theme.Fg()))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
				intNum(x+10+n.ldx), intNum(y+4+n.ldy), intNum(small), ctx.Theme.Fg(), escText(n.name)))
		}
	}

	// Accelerators / Deaccelerators
	for _, f := range m.forces {
		x, y := px(f.evo), py(f.vis)
		dir := 1.0
		if !f.accel {
			dir = -1.0
		}
		out.WriteString(fmt.Sprintf(`<g class="pele-wardley-force"><path d="M %s %s L %s %s" stroke="%s" stroke-width="2"/>%s`,
			intNum(x-12*dir), intNum(y), intNum(x+12*dir), intNum(y), ctx.Theme.Accent(), marker("arrow", x+12*dir, y, dir, 0, ctx.Theme.Accent(), ctx.Theme.Bg())))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text></g>`,
			intNum(x), intNum(y-8), intNum(small*0.86), ctx.Theme.Fg(), escText(f.name)))
	}

	// Notes
	for _, nt := range m.notes {
		out.WriteString(fmt.Sprintf(`<text class="pele-wardley-note" x="%s" y="%s" font-size="%s" font-style="italic" fill="%s">%s</text>`,
			intNum(px(nt.evo)), intNum(py(nt.vis)), intNum(small), ctx.Theme.Muted(), escText(nt.text)))
	}

	// Annotations & legend box
	if len(m.annotations) > 0 {
		for _, a := range m.annotations {
			ax, ay := px(a.evo), py(a.vis)
			out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="9" fill="%s" stroke="%s" stroke-width="1.2"/>`, intNum(ax), intNum(ay), ctx.Theme.Surface(), ctx.Theme.Accent()))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text>`,
				intNum(ax), intNum(ay), intNum(small*0.82), ctx.Theme.Accent(), escText(a.num)))
		}
		bx, by := plotX+14, plotY+plotH-float64(len(m.annotations))*18-24
		if m.annBoxSet {
			bx, by = px(m.annBoxEvo), py(m.annBoxVis)-float64(len(m.annotations))*18-16
		}
		out.WriteString(fmt.Sprintf(`<g class="pele-wardley-annotations"><rect x="%s" y="%s" width="220" height="%s" rx="5" fill="%s" fill-opacity="0.92" stroke="%s"/>`,
			intNum(bx), intNum(by), intNum(float64(len(m.annotations))*18+14), ctx.Theme.Surface(), ctx.Theme.Border()))
		for i, a := range m.annotations {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">%s. %s</text>`,
				intNum(bx+8), intNum(by+16+float64(i)*18), intNum(small*0.86), ctx.Theme.Fg(), escText(a.num), escText(a.text)))
		}
		out.WriteString(`</g>`)
	}

	titled := withTitle(m.title, ctx.Measurer, size*1.2, pad, plotX+plotW+pad, plotY+plotH+axisBottom+pad, out.String(), ctx.Theme)
	return ctx.Finish("wardley", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
