package pele

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

func registerDiag_wardley() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramWardley,
		Section: "wardley-beta",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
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

func wardleyCheckCoord(vis, evo float64) *PeleError {
	if vis < 0 || vis > 1 || evo < 0 || evo > 1 {
		return NewPeleError(fmt.Sprintf("Wardley coordinate [%v, %v] out of [0, 1] range", vis, evo), ErrorSemantic).WithDiagramType(DiagramWardley)
	}
	return nil
}

type wardleyParser struct {
	m       *wardleyModel
	curPipe *wardleyPipeline
}

func (p *wardleyParser) handlePipelineBody(line string) *PeleError {
	if line == "}" {
		p.curPipe = nil
		return nil
	}
	if !strings.HasPrefix(strings.ToLower(line), "component ") {
		return nil
	}
	rest := strings.TrimSpace(line[len("component "):])
	coords, rem, ok := wardleyParseBracketFloats(rest)
	if !ok || len(coords) < 1 {
		return nil
	}
	evo := coords[0]
	if err := wardleyCheckCoord(0.5, evo); err != nil {
		return err
	}
	parent := p.m.byName[p.curPipe.parent]
	child := &wardleyNode{name: strings.Trim(rem, `"`), vis: parent.vis, evo: evo}
	p.curPipe.children = append(p.curPipe.children, child)
	p.m.byName[child.name] = child
	return nil
}

func wardleyParseStages(rest string) []wardleyStage {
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
	return stages
}

func wardleyParseComponentNode(kw, rest string) (*wardleyNode, *PeleError) {
	ldx, ldy := 0.0, 0.0
	if idx := strings.Index(strings.ToLower(rest), " label "); idx >= 0 {
		if lv, _, ok := wardleyParseBracketFloats(rest[idx+7:]); ok && len(lv) >= 2 {
			ldx, ldy = lv[0], lv[1]
		}
		rest = strings.TrimSpace(rest[:idx])
	}
	coords, rem, ok := wardleyParseBracketFloats(rest)
	if !ok || len(coords) < 2 {
		return nil, NewPeleError("component missing coordinates", ErrorSemantic).WithDiagramType(DiagramWardley)
	}
	if err := wardleyCheckCoord(coords[0], coords[1]); err != nil {
		return nil, err
	}
	strategy := ""
	for _, st := range []string{"build", "buy", "outsource", "market"} {
		tok := "(" + st + ")"
		if i := strings.Index(strings.ToLower(rem), tok); i >= 0 {
			strategy = st
			rem = strings.TrimSpace(rem[:i] + " " + rem[i+len(tok):])
		}
	}
	inertia := false
	if before, ok := strings.CutSuffix(strings.ToLower(rem), " inertia"); ok {
		inertia = true
		rem = strings.TrimSpace(rem[:len(before)])
	}
	return &wardleyNode{
		name:     strings.Trim(strings.TrimSpace(rem), `"`),
		anchor:   kw == "anchor",
		vis:      coords[0],
		evo:      coords[1],
		strategy: strategy,
		inertia:  inertia,
		ldx:      ldx,
		ldy:      ldy,
	}, nil
}

func (p *wardleyParser) handleComponentKeyword(kw, rest string) *PeleError {
	n, err := wardleyParseComponentNode(kw, rest)
	if err != nil {
		return err
	}
	p.m.nodes = append(p.m.nodes, n)
	p.m.byName[n.name] = n
	return nil
}

func (p *wardleyParser) handlePipelineKeyword(rest string) *PeleError {
	name := strings.TrimSpace(strings.TrimSuffix(rest, "{"))
	if _, ok := p.m.byName[name]; !ok {
		return NewPeleError("pipeline parent not found: "+name, ErrorSemantic).WithDiagramType(DiagramWardley)
	}
	pipe := &wardleyPipeline{parent: name}
	p.m.pipelines = append(p.m.pipelines, pipe)
	if strings.HasSuffix(rest, "{") {
		p.curPipe = pipe
	}
	return nil
}

func (p *wardleyParser) handleEvolveKeyword(rest string, fields []string) *PeleError {
	if len(fields) < 3 {
		return nil
	}
	last := fields[len(fields)-1]
	target, err := strconv.ParseFloat(last, 64)
	if err != nil {
		return nil
	}
	if cerr := wardleyCheckCoord(0.5, target); cerr != nil {
		return cerr
	}
	name := strings.TrimSpace(strings.TrimSuffix(rest, last))
	p.m.evolves = append(p.m.evolves, wardleyEvolve{name: strings.Trim(name, `"`), targetEvo: target})
	return nil
}

func (p *wardleyParser) handleKeyword(kw, rest string, fields []string) (bool, *PeleError) {
	m := p.m
	switch kw {
	case "title":
		m.title = strings.Trim(rest, `"`)
	case "size":
		if vals, _, ok := wardleyParseBracketFloats(rest); ok && len(vals) >= 2 && vals[0] > 0 && vals[1] > 0 {
			m.width, m.height = vals[0], vals[1]
		}
	case "evolution":
		if stages := wardleyParseStages(rest); len(stages) > 0 {
			m.stages = stages
		}
	case "anchor", "component":
		return true, p.handleComponentKeyword(kw, rest)
	case "pipeline":
		return true, p.handlePipelineKeyword(rest)
	case "evolve":
		return true, p.handleEvolveKeyword(rest, fields)
	case "note":
		if coords, rem, ok := wardleyParseBracketFloats(rest); ok && len(coords) >= 2 {
			if err := wardleyCheckCoord(coords[0], coords[1]); err != nil {
				return true, err
			}
			m.notes = append(m.notes, wardleyNote{text: strings.Trim(rem, `"`), vis: coords[0], evo: coords[1]})
		}
	case "annotations":
		if coords, _, ok := wardleyParseBracketFloats(rest); ok && len(coords) >= 2 {
			m.annBoxSet, m.annBoxVis, m.annBoxEvo = true, coords[0], coords[1]
		}
	case "annotation":
		if numStr, after, ok := strings.Cut(rest, ","); ok {
			if coords, rem, ok := wardleyParseBracketFloats(after); ok && len(coords) >= 2 {
				m.annotations = append(m.annotations, wardleyAnnotation{
					num: strings.TrimSpace(numStr), vis: coords[0], evo: coords[1],
					text: strings.Trim(strings.TrimSpace(rem), `"`),
				})
			}
		}
	case "accelerator", "deaccelerator":
		if coords, rem, ok := wardleyParseBracketFloats(rest); ok && len(coords) >= 2 {
			if err := wardleyCheckCoord(coords[0], coords[1]); err != nil {
				return true, err
			}
			m.forces = append(m.forces, wardleyForce{name: strings.Trim(rem, `"`), accel: kw == "accelerator", vis: coords[0], evo: coords[1]})
		}
	default:
		return false, nil
	}
	return true, nil
}

func (p *wardleyParser) handleLink(line string) {
	linkPart, label := line, ""
	if before, after, ok := strings.Cut(line, ";"); ok {
		linkPart = strings.TrimSpace(before)
		label = strings.Trim(strings.TrimSpace(after), `"`)
	}
	for _, op := range []string{"-.->", "+<>", "+>", "+<", "->"} {
		if from, to, ok := strings.Cut(linkPart, op); ok {
			p.m.links = append(p.m.links, wardleyLink{
				from: strings.Trim(strings.TrimSpace(from), `"`), to: strings.Trim(strings.TrimSpace(to), `"`),
				style: op, label: label,
			})
			return
		}
	}
}

func (p *wardleyParser) handleLine(line string) *PeleError {
	m := p.m
	if p.curPipe != nil {
		return p.handlePipelineBody(line)
	}
	if strings.HasPrefix(line, "accTitle") {
		if v := AccTitleValue(line); v != "" {
			m.accTitle = v
		}
		return nil
	}
	if strings.HasPrefix(line, "accDescr") {
		if v := AccDescrValue(line); v != "" {
			m.accDescr = v
		}
		return nil
	}
	fields := strings.Fields(line)
	kw := strings.ToLower(fields[0])
	rest := strings.TrimSpace(line[len(fields[0]):])
	handled, err := p.handleKeyword(kw, rest, fields)
	if err != nil || handled {
		return err
	}
	p.handleLink(line)
	return nil
}

func parseWardleyModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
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

	p := &wardleyParser{m: m}
	started := false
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
			return nil, SyntaxError(DiagramWardley, src, 0, "Expected wardley header", false, ctx.Origin)
		}
		if err := p.handleLine(line); err != nil {
			return nil, err
		}
	}
	if !started {
		return nil, SyntaxError(DiagramWardley, src, 0, "Expected wardley header", false, ctx.Origin)
	}
	return m, nil
}

func (m *wardleyModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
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
		fmt.Fprintf(&out, `<g class="pele-wardley-grid" stroke="%s" stroke-opacity="0.22" stroke-width="1">`, ctx.Theme.Border())
		for i := 1; i < 10; i++ {
			f := float64(i) / 10.0
			fmt.Fprintf(&out, `<line x1="%s" y1="%s" x2="%s" y2="%s"/>`, Num(px(f)), Num(plotY), Num(px(f)), Num(plotY+plotH))
			fmt.Fprintf(&out, `<line x1="%s" y1="%s" x2="%s" y2="%s"/>`, Num(plotX), Num(py(f)), Num(plotX+plotW), Num(py(f)))
		}
		out.WriteString(`</g>`)
	}

	// Evolution stage dividers + labels
	prevPos := 0.0
	for i, st := range m.stages {
		if i > 0 {
			sx := px(prevPos)
			fmt.Fprintf(&out, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="4 4" stroke-width="1"/>`,
				Num(sx), Num(plotY), Num(sx), Num(plotY+plotH), ctx.Theme.Border())
		}
		midX := px((prevPos + st.pos) / 2.0)
		fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
			Num(midX), Num(plotY+plotH+18), Num(small), ctx.Theme.Muted(), EscText(st.name))
		prevPos = st.pos
	}

	// Axes (Value Chain Y, Evolution X)
	fmt.Fprintf(&out, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"/>`,
		Num(plotX), Num(plotY+plotH), Num(plotX), Num(plotY), ctx.Theme.Line())
	fmt.Fprintf(&out, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"/>`,
		Num(plotX), Num(plotY+plotH), Num(plotX+plotW), Num(plotY+plotH), ctx.Theme.Line())
	fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s" transform="rotate(-90 %s %s)">Value Chain (Visibility)</text>`,
		Num(pad+14), Num(plotY+plotH/2.0), Num(small), ctx.Theme.Muted(), Num(pad+14), Num(plotY+plotH/2.0))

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
		fmt.Fprintf(&out, `<g class="pele-wardley-pipeline"><rect x="%s" y="%s" width="%s" height="22" rx="4" fill="%s" fill-opacity="0.16" stroke="%s" stroke-width="1.4"/>`,
			Num(x1), Num(y-11), Num(max(24.0, x2-x1)), ctx.Theme.Accent(), ctx.Theme.Border())
		for _, ch := range pipe.children {
			cx := px(ch.evo)
			fmt.Fprintf(&out, `<circle cx="%s" cy="%s" r="4.5" fill="%s" stroke="%s" stroke-width="1.4"/>`, Num(cx), Num(y), ctx.Theme.Bg(), ctx.Theme.Fg())
			fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`, Num(cx), Num(y+22), Num(small*0.88), ctx.Theme.Fg(), EscText(ch.name))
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
		fmt.Fprintf(&out, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"%s/>`,
			Num(x1), Num(y1), Num(x2), Num(y2), stroke, dash)
		if l.label != "" {
			fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
				Num((x1+x2)/2.0), Num((y1+y2)/2.0-5), Num(small*0.86), ctx.Theme.Muted(), EscText(l.label))
		}
	}

	// Evolutions
	for _, ev := range m.evolves {
		n, ok := m.byName[ev.name]
		if !ok {
			continue
		}
		x1, y1, x2 := px(n.evo), py(n.vis), px(ev.targetEvo)
		fmt.Fprintf(&out, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6" stroke-dasharray="5 3"/>%s`,
			Num(x1), Num(y1), Num(x2), Num(y1), ctx.Theme.Accent(), Marker("arrow", x2, y1, x2-x1, 0, ctx.Theme.Accent(), ctx.Theme.Bg()))
		fmt.Fprintf(&out, `<circle cx="%s" cy="%s" r="5" fill="%s" stroke="%s" stroke-width="1.6"/>`,
			Num(x2), Num(y1), ctx.Theme.Bg(), ctx.Theme.Accent())
	}

	// Components & anchors
	for _, n := range m.nodes {
		x, y := px(n.evo), py(n.vis)
		if n.strategy != "" {
			fmt.Fprintf(&out, `<circle cx="%s" cy="%s" r="11" fill="%s" fill-opacity="0.18" stroke="%s" stroke-width="1.2"/>`,
				Num(x), Num(y), ctx.Theme.Accent(), ctx.Theme.Accent())
		}
		if n.inertia {
			fmt.Fprintf(&out, `<rect class="pele-wardley-inertia" x="%s" y="%s" width="4" height="16" fill="%s"/>`,
				Num(x+9), Num(y-8), ctx.Theme.Fg())
		}
		if n.anchor {
			fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="700" fill="%s">%s</text>`,
				Num(x), Num(y-6), Num(size), ctx.Theme.Fg(), EscText(n.name))
		} else {
			fmt.Fprintf(&out, `<circle cx="%s" cy="%s" r="5.5" fill="%s" stroke="%s" stroke-width="1.8"/>`,
				Num(x), Num(y), ctx.Theme.Bg(), ctx.Theme.Fg())
			fmt.Fprintf(&out, `<text x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
				Num(x+10+n.ldx), Num(y+4+n.ldy), Num(small), ctx.Theme.Fg(), EscText(n.name))
		}
	}

	// Accelerators / Deaccelerators
	for _, f := range m.forces {
		x, y := px(f.evo), py(f.vis)
		dir := 1.0
		if !f.accel {
			dir = -1.0
		}
		fmt.Fprintf(&out, `<g class="pele-wardley-force"><path d="M %s %s L %s %s" stroke="%s" stroke-width="2"/>%s`,
			Num(x-12*dir), Num(y), Num(x+12*dir), Num(y), ctx.Theme.Accent(), Marker("arrow", x+12*dir, y, dir, 0, ctx.Theme.Accent(), ctx.Theme.Bg()))
		fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text></g>`,
			Num(x), Num(y-8), Num(small*0.86), ctx.Theme.Fg(), EscText(f.name))
	}

	// Notes
	for _, nt := range m.notes {
		fmt.Fprintf(&out, `<text class="pele-wardley-note" x="%s" y="%s" font-size="%s" font-style="italic" fill="%s">%s</text>`,
			Num(px(nt.evo)), Num(py(nt.vis)), Num(small), ctx.Theme.Muted(), EscText(nt.text))
	}

	// Annotations & legend box
	if len(m.annotations) > 0 {
		for _, a := range m.annotations {
			ax, ay := px(a.evo), py(a.vis)
			fmt.Fprintf(&out, `<circle cx="%s" cy="%s" r="9" fill="%s" stroke="%s" stroke-width="1.2"/>`, Num(ax), Num(ay), ctx.Theme.Surface(), ctx.Theme.Accent())
			fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text>`,
				Num(ax), Num(ay), Num(small*0.82), ctx.Theme.Accent(), EscText(a.num))
		}
		bx, by := plotX+14, plotY+plotH-float64(len(m.annotations))*18-24
		if m.annBoxSet {
			bx, by = px(m.annBoxEvo), py(m.annBoxVis)-float64(len(m.annotations))*18-16
		}
		fmt.Fprintf(&out, `<g class="pele-wardley-annotations"><rect x="%s" y="%s" width="220" height="%s" rx="5" fill="%s" fill-opacity="0.92" stroke="%s"/>`,
			Num(bx), Num(by), Num(float64(len(m.annotations))*18+14), ctx.Theme.Surface(), ctx.Theme.Border())
		for i, a := range m.annotations {
			fmt.Fprintf(&out, `<text x="%s" y="%s" font-size="%s" fill="%s">%s. %s</text>`,
				Num(bx+8), Num(by+16+float64(i)*18), Num(small*0.86), ctx.Theme.Fg(), EscText(a.num), EscText(a.text))
		}
		out.WriteString(`</g>`)
	}

	titled := WithTitle(m.title, ctx.Measurer, size*1.2, pad, plotX+plotW+pad, plotY+plotH+axisBottom+pad, out.String(), ctx.Theme)
	return ctx.Finish("wardley", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_venn() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramVenn,
		Section: "venn",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseVennModel(src, ctx)
		},
	})
}

type vennSet struct {
	id    string
	label string
	size  float64
	texts []string
}

type vennUnion struct {
	ids   []string
	label string
	size  float64
	texts []string
}

type vennModel struct {
	title, accTitle, accDescr string
	sets                      []*vennSet
	setIdx                    map[string]int
	unions                    []*vennUnion
	styles                    map[string]map[string]string
}

func (m *vennModel) DiagramType() DiagramType { return DiagramVenn }

func vennKey(ids []string) string {
	cp := slices.Clone(ids)
	slices.Sort(cp)
	return strings.Join(cp, ",")
}

func vennParseBracketLabel(s string) (head, label string, size float64) {
	// Handles: `A["Frontend"]: 20`, `A,B["Fullstack"]: 6`, `A: 10`, `A`
	size = 10.0
	if before, after, ok := strings.Cut(s, ":"); ok {
		if v, err := strconv.ParseFloat(strings.TrimSpace(after), 64); err == nil && v > 0 {
			size = v
		}
		s = strings.TrimSpace(before)
	}
	if idx := strings.Index(s, "["); idx >= 0 {
		if end := strings.LastIndex(s, "]"); end > idx {
			label = strings.Trim(strings.TrimSpace(s[idx+1:end]), `"`)
			s = strings.TrimSpace(s[:idx])
		}
	}
	return strings.TrimSpace(s), label, size
}

func vennSplitStyleProps(s string) map[string]string {
	props := map[string]string{}
	depth := 0
	start := 0
	flush := func(seg string) {
		if k, v, ok := strings.Cut(strings.TrimSpace(seg), ":"); ok {
			props[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				flush(s[start:i])
				start = i + 1
			}
		}
	}
	flush(s[start:])
	return props
}

func parseVennModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &vennModel{
		title:  ctx.Title,
		setIdx: map[string]int{},
		styles: map[string]map[string]string{},
	}
	started := false
	var curTexts *[]string

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "venn") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramVenn, src, 0, "Expected venn header", false, ctx.Origin)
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
		case "set":
			id, lbl, sz := vennParseBracketLabel(rest)
			if id == "" {
				continue
			}
			if lbl == "" {
				lbl = id
			}
			if idx, ok := m.setIdx[id]; ok {
				s := m.sets[idx]
				s.label, s.size = lbl, sz
				curTexts = &s.texts
			} else {
				s := &vennSet{id: id, label: lbl, size: sz}
				m.setIdx[id] = len(m.sets)
				m.sets = append(m.sets, s)
				curTexts = &s.texts
			}
		case "union":
			idsPart, lbl, sz := vennParseBracketLabel(rest)
			var ids []string
			for part := range strings.SplitSeq(idsPart, ",") {
				if id := strings.TrimSpace(part); id != "" {
					ids = append(ids, id)
				}
			}
			if len(ids) < 2 {
				return nil, NewPeleError("union requires multiple identifiers", ErrorSemantic).WithDiagramType(DiagramVenn)
			}
			var unknown []string
			for _, id := range ids {
				if _, ok := m.setIdx[id]; !ok {
					unknown = append(unknown, id)
				}
			}
			if len(unknown) > 0 {
				return nil, NewPeleError("unknown set identifier: "+strings.Join(unknown, ", "), ErrorSemantic).WithDiagramType(DiagramVenn)
			}
			u := &vennUnion{ids: ids, label: lbl, size: sz}
			m.unions = append(m.unions, u)
			curTexts = &u.texts
		case "text":
			if curTexts == nil {
				return nil, NewPeleError("text requires set", ErrorSemantic).WithDiagramType(DiagramVenn)
			}
			id, lbl, _ := vennParseBracketLabel(rest)
			if lbl == "" {
				lbl = strings.Trim(id, `"`)
			}
			if lbl != "" {
				*curTexts = append(*curTexts, lbl)
			}
		case "style":
			if len(fields) >= 3 {
				target := fields[1]
				propStr := strings.TrimSpace(rest[len(target):])
				var ids []string
				for part := range strings.SplitSeq(target, ",") {
					if id := strings.TrimSpace(part); id != "" {
						ids = append(ids, id)
					}
				}
				key := vennKey(ids)
				if m.styles[key] == nil {
					m.styles[key] = map[string]string{}
				}
				maps.Copy(m.styles[key], vennSplitStyleProps(propStr))
			}
		}
	}
	if !started {
		return nil, SyntaxError(DiagramVenn, src, 0, "Expected venn header", false, ctx.Origin)
	}
	return m, nil
}

func (m *vennModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 14.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	n := len(m.sets)
	if n == 0 {
		return ctx.Finish("venn", 200, 100, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
	}

	maxSz := 1.0
	for _, s := range m.sets {
		if s.size > maxSz {
			maxSz = s.size
		}
	}

	type circle struct {
		x, y, r float64
		lx, ly  float64
	}
	circles := make([]circle, n)
	baseR := 115.0
	cx, cy := 260.0, pad+165.0

	switch n {
	case 1:
		circles[0] = circle{x: cx, y: cy, r: baseR, lx: cx, ly: cy}
	case 2:
		r0 := baseR * math.Sqrt(m.sets[0].size/maxSz)
		r1 := baseR * math.Sqrt(m.sets[1].size/maxSz)
		sep := (r0 + r1) * 0.58
		circles[0] = circle{x: cx - sep/2, y: cy, r: r0, lx: cx - sep/2 - r0*0.32, ly: cy}
		circles[1] = circle{x: cx + sep/2, y: cy, r: r1, lx: cx + sep/2 + r1*0.32, ly: cy}
	default:
		ringR := baseR * 0.62
		cy += 24.0
		for i, s := range m.sets {
			ang := -math.Pi/2.0 + 2.0*math.Pi*float64(i)/float64(n)
			r := baseR * math.Sqrt(max(0.35, s.size/maxSz))
			x := cx + ringR*math.Cos(ang)
			y := cy + ringR*math.Sin(ang)
			circles[i] = circle{
				x: x, y: y, r: r,
				lx: x + r*0.38*math.Cos(ang),
				ly: y + r*0.38*math.Sin(ang),
			}
		}
	}

	// Bounding box normalization
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, c := range circles {
		minX = min(minX, c.x-c.r)
		minY = min(minY, c.y-c.r)
		maxX = max(maxX, c.x+c.r)
		maxY = max(maxY, c.y+c.r)
	}
	dx := pad - minX
	dy := pad - minY
	for i := range circles {
		circles[i].x += dx
		circles[i].y += dy
		circles[i].lx += dx
		circles[i].ly += dy
	}
	totalW := (maxX - minX) + pad*2
	totalH := (maxY - minY) + pad*2

	var out strings.Builder
	// Draw circles
	for i, s := range m.sets {
		c := circles[i]
		fill := ctx.Theme.SeriesColor(i, ctx.Palette)
		opacity := "0.32"
		stroke := fill
		if st := m.styles[vennKey([]string{s.id})]; st != nil {
			if f := st["fill"]; f != "" {
				fill = f
			}
			if op := st["fill-opacity"]; op != "" {
				opacity = op
			}
			if sk := st["stroke"]; sk != "" {
				stroke = sk
			}
		}
		fmt.Fprintf(&out, `<circle class="pele-venn-set" data-id="%s" cx="%s" cy="%s" r="%s" fill="%s" fill-opacity="%s" stroke="%s" stroke-width="2"/>`,
			EscText(s.id), Num(c.x), Num(c.y), Num(c.r), EscText(fill), EscText(opacity), EscText(stroke))
	}

	// Set labels + nested texts
	for i, s := range m.sets {
		c := circles[i]
		y0 := c.ly - float64(len(s.texts))*8.0
		fmt.Fprintf(&out, `<text class="pele-venn-label" x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="700" fill="%s">%s</text>`,
			Num(c.lx), Num(y0), Num(size), ctx.Theme.Fg(), EscText(s.label))
		for j, txt := range s.texts {
			fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
				Num(c.lx), Num(y0+float64(j+1)*16.0), Num(small), ctx.Theme.Muted(), EscText(txt))
		}
	}

	// Union labels positioned at centroid of member circles
	for _, u := range m.unions {
		var ux, uy float64
		for _, id := range u.ids {
			c := circles[m.setIdx[id]]
			ux += c.x
			uy += c.y
		}
		ux /= float64(len(u.ids))
		uy /= float64(len(u.ids))
		fill := ctx.Theme.Fg()
		if st := m.styles[vennKey(u.ids)]; st != nil {
			if f := st["color"]; f != "" {
				fill = f
			}
		}
		if u.label != "" {
			fmt.Fprintf(&out, `<text class="pele-venn-union" x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s">%s</text>`,
				Num(ux), Num(uy), Num(small), EscText(fill), EscText(u.label))
		}
		for j, txt := range u.texts {
			fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
				Num(ux), Num(uy+float64(j+1)*15.0), Num(small*0.9), ctx.Theme.Muted(), EscText(txt))
		}
	}

	titled := WithTitle(m.title, ctx.Measurer, size*1.1, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("venn", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_cynefin() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramCynefin,
		Section: "cynefin",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseCynefinModel(src, ctx)
		},
	})
}

type cynefinTransition struct {
	from, to, label string
}

type cynefinModel struct {
	title, accTitle, accDescr string
	items                     map[string][]string
	transitions               []cynefinTransition
}

func (m *cynefinModel) DiagramType() DiagramType { return DiagramCynefin }

func cynefinCanonicalDomain(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "complex":
		return "complex"
	case "complicated":
		return "complicated"
	case "chaotic":
		return "chaotic"
	case "clear", "obvious", "simple":
		return "clear"
	case "confusion", "disorder", "aporia", "confused":
		return "confusion"
	}
	return ""
}

func parseCynefinModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &cynefinModel{
		title: ctx.Title,
		items: map[string][]string{},
	}
	started := false
	curDomain := ""

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "cynefin") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramCynefin, src, 0, "Expected cynefin header", false, ctx.Origin)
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
		if rest, ok := strings.CutPrefix(strings.ToLower(line), "title "); ok {
			_ = rest
			m.title = strings.Trim(strings.TrimSpace(line[len("title "):]), `"`)
			continue
		}
		// Transition: `from --> to [: "label"]`
		if before, after, ok := strings.Cut(line, "-->"); ok {
			from := cynefinCanonicalDomain(before)
			toPart, label := after, ""
			if t, l, hasCol := strings.Cut(after, ":"); hasCol {
				toPart, label = t, strings.Trim(strings.TrimSpace(l), `"`)
			}
			to := cynefinCanonicalDomain(toPart)
			if from != "" && to != "" {
				m.transitions = append(m.transitions, cynefinTransition{from: from, to: to, label: label})
				curDomain = ""
				continue
			}
		}
		// Domain header
		if dom := cynefinCanonicalDomain(line); dom != "" {
			curDomain = dom
			continue
		}
		// Item under current domain
		if curDomain != "" {
			item := strings.Trim(strings.TrimSpace(line), `"`)
			if item != "" {
				m.items[curDomain] = append(m.items[curDomain], item)
			}
		}
	}
	if !started {
		return nil, SyntaxError(DiagramCynefin, src, 0, "Expected cynefin header", false, ctx.Origin)
	}
	return m, nil
}

func (m *cynefinModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 14.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 16.0)

	// 2x2 grid + center confusion polygon
	quadW, quadH := 290.0, 210.0
	if ctx.Options.MaxWidth != nil && *ctx.Options.MaxWidth > 200 {
		quadW = max(140.0, (*ctx.Options.MaxWidth-pad*2)/2.0)
	}
	gridX, gridY := pad, pad
	gridW, gridH := quadW*2.0, quadH*2.0
	cx, cy := gridX+quadW, gridY+quadH

	type quadDef struct {
		key, label, sub string
		x, y            float64
		palIdx          int
	}
	quads := []quadDef{
		{"complex", "Complex", "Probe – Sense – Respond", gridX, gridY, 0},
		{"complicated", "Complicated", "Sense – Analyze – Respond", cx, gridY, 1},
		{"chaotic", "Chaotic", "Act – Sense – Respond", gridX, cy, 2},
		{"clear", "Clear", "Sense – Categorize – Respond", cx, cy, 3},
	}

	centers := map[string][2]float64{
		"complex":     {gridX + quadW*0.42, gridY + quadH*0.42},
		"complicated": {cx + quadW*0.58, gridY + quadH*0.42},
		"chaotic":     {gridX + quadW*0.42, cy + quadH*0.58},
		"clear":       {cx + quadW*0.58, cy + quadH*0.58},
		"confusion":   {cx, cy},
	}

	var out strings.Builder
	// Quadrants
	for _, q := range quads {
		fill := ctx.Theme.SeriesColor(q.palIdx, ctx.Palette)
		fmt.Fprintf(&out, `<g class="pele-cynefin-domain pele-cynefin-%s">`, q.key)
		fmt.Fprintf(&out, `<rect x="%s" y="%s" width="%s" height="%s" fill="%s" fill-opacity="0.18" stroke="%s" stroke-width="1.5"/>`,
			Num(q.x), Num(q.y), Num(quadW), Num(quadH), fill, ctx.Theme.Border())

		// Header positioned away from center confusion box
		hx := q.x + 16.0
		if q.key == "complicated" || q.key == "clear" {
			hx = q.x + 24.0
		}
		hy := q.y + 24.0
		fmt.Fprintf(&out, `<text x="%s" y="%s" font-size="%s" font-weight="700" fill="%s">%s</text>`,
			Num(hx), Num(hy), Num(size*1.05), ctx.Theme.Fg(), EscText(q.label))
		fmt.Fprintf(&out, `<text x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
			Num(hx), Num(hy+16.0), Num(small*0.9), ctx.Theme.Muted(), EscText(q.sub))

		items := m.items[q.key]
		maxVis := 5
		iy := hy + 38.0
		for i, it := range items {
			if i >= maxVis {
				rem := len(items) - maxVis
				fmt.Fprintf(&out, `<text x="%s" y="%s" font-size="%s" font-style="italic" fill="%s">+%d more</text>`,
					Num(hx+6), Num(iy), Num(small), ctx.Theme.Muted(), rem)
				break
			}
			lbl := LayoutLabel("• "+it, false, ctx.Measurer, small, quadW-42, TextStyleNone, nil, nil)
			out.WriteString(LabelSVG(&lbl, hx+lbl.Width/2.0, iy, fmt.Sprintf(` font-size="%s" fill="%s"`, Num(small), ctx.Theme.Fg()), ctx.Theme, ctx.Icons))
			iy += lbl.Height + 6.0
		}
		out.WriteString(`</g>`)
	}

	// Cliff curve separating Clear and Chaotic along the bottom center boundary
	cliffPath := fmt.Sprintf("M %s %s C %s %s, %s %s, %s %s",
		Num(cx), Num(cy+54),
		Num(cx+26), Num(cy+quadH*0.55),
		Num(cx-14), Num(cy+quadH*0.78),
		Num(cx+18), Num(gridY+gridH))
	fmt.Fprintf(&out, `<path class="pele-cynefin-cliff" d="%s" fill="none" stroke="%s" stroke-width="2.5" stroke-dasharray="6 3"/>`,
		cliffPath, ctx.Theme.Accent())

	// Central Confusion / Disorder card
	confW, confH := min(156.0, quadW*0.62), 108.0
	confX, confY := cx-confW/2.0, cy-confH/2.0
	out.WriteString(`<g class="pele-cynefin-domain pele-cynefin-confusion">`)
	fmt.Fprintf(&out, `<rect x="%s" y="%s" width="%s" height="%s" rx="8" fill="%s" stroke="%s" stroke-width="1.5"/>`,
		Num(confX), Num(confY), Num(confW), Num(confH), ctx.Theme.Surface(), ctx.Theme.Border())
	fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="700" fill="%s">Confusion</text>`,
		Num(cx), Num(confY+18), Num(small*1.05), ctx.Theme.Fg())

	confItems := m.items["confusion"]
	const confMax = 3
	ciy := confY + 36.0
	for i, it := range confItems {
		if i >= confMax {
			rem := len(confItems) - confMax
			fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" font-size="%s" font-style="italic" fill="%s">+%d more</text>`,
				Num(cx), Num(ciy), Num(small*0.88), ctx.Theme.Muted(), rem)
			break
		}
		fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
			Num(cx), Num(ciy), Num(small*0.88), ctx.Theme.Fg(), EscText(it))
		ciy += 16.0
	}
	out.WriteString(`</g>`)

	// Transitions between domains
	for _, tr := range m.transitions {
		p1, ok1 := centers[tr.from]
		p2, ok2 := centers[tr.to]
		if !ok1 || !ok2 {
			continue
		}
		dx, dy := p2[0]-p1[0], p2[1]-p1[1]
		dist := math.Hypot(dx, dy)
		if dist < 1 {
			continue
		}
		ux, uy := dx/dist, dy/dist
		sx, sy := p1[0]+ux*36, p1[1]+uy*36
		ex, ey := p2[0]-ux*36, p2[1]-uy*36
		mx, my := (sx+ex)/2.0-uy*22, (sy+ey)/2.0+ux*22
		pathD := fmt.Sprintf("M %s %s Q %s %s %s %s", Num(sx), Num(sy), Num(mx), Num(my), Num(ex), Num(ey))
		fmt.Fprintf(&out, `<g class="pele-cynefin-transition"><path d="%s" fill="none" stroke="%s" stroke-width="1.8"/>%s`,
			pathD, ctx.Theme.Line(), Marker("arrow", ex, ey, ex-mx, ey-my, ctx.Theme.Line(), ctx.Theme.Bg()))
		if tr.label != "" {
			lx, ly := (sx+2*mx+ex)/4.0, (sy+2*my+ey)/4.0
			lbl := LayoutLabel(tr.label, false, ctx.Measurer, small*0.9, 140, TextStyleNone, nil, nil)
			fmt.Fprintf(&out, `<rect x="%s" y="%s" width="%s" height="%s" rx="4" fill="%s" fill-opacity="0.92" stroke="%s" stroke-width="1"/>`,
				Num(lx-lbl.Width/2-5), Num(ly-lbl.Height/2-3), Num(lbl.Width+10), Num(lbl.Height+6), ctx.Theme.Bg(), ctx.Theme.Border())
			out.WriteString(LabelSVG(&lbl, lx, ly, fmt.Sprintf(` font-size="%s" fill="%s"`, Num(small*0.9), ctx.Theme.Fg()), ctx.Theme, ctx.Icons))
		}
		out.WriteString(`</g>`)
	}

	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, gridW+pad*2, gridH+pad*2, out.String(), ctx.Theme)
	return ctx.Finish("cynefin", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_packet() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramPacket,
		Section: "packet",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parsePacketModel(src, ctx)
		},
	})
}

type packetField struct {
	start, end int
	label      string
}

type packetModel struct {
	title, accTitle, accDescr string
	bitsPerRow                int
	descending                bool
	fields                    []packetField
}

func (m *packetModel) DiagramType() DiagramType { return DiagramPacket }

func parsePacketModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &packetModel{
		title:      ctx.Title,
		bitsPerRow: 32,
	}
	if sec := ctx.Config.Section("packet"); sec != nil {
		if v, ok := sec.Get("bitsPerRow"); ok {
			if f, ok := v.AsFloat(); ok && f >= 4 {
				m.bitsPerRow = int(f)
			}
		}
		if v, ok := sec.Get("bitOrder"); ok {
			if s, ok := v.AsStr(); ok && strings.EqualFold(strings.TrimSpace(s), "descending") {
				m.descending = true
			}
		}
	}

	started := false
	nextBit := 0
	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "packet") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramPacket, src, 0, "Expected packet header", false, ctx.Origin)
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

		spec, lblRaw, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		spec = strings.TrimSpace(spec)
		label := strings.Trim(strings.TrimSpace(lblRaw), `"'`)

		var start, end int
		if after, isRel := strings.CutPrefix(spec, "+"); isRel {
			n, err := strconv.Atoi(strings.TrimSpace(after))
			if err != nil || n <= 0 {
				return nil, NewPeleError("packet field bit count must be positive", ErrorSemantic).WithDiagramType(DiagramPacket)
			}
			start = nextBit
			end = nextBit + n - 1
		} else if loStr, hiStr, hasDash := strings.Cut(spec, "-"); hasDash {
			lo, err1 := strconv.Atoi(strings.TrimSpace(loStr))
			hi, err2 := strconv.Atoi(strings.TrimSpace(hiStr))
			if err1 != nil || err2 != nil {
				return nil, SyntaxError(DiagramPacket, src, 0, "Invalid bit range: "+spec, false, ctx.Origin)
			}
			if hi < lo {
				return nil, NewPeleError("packet bit range end before start: "+spec, ErrorSemantic).WithDiagramType(DiagramPacket)
			}
			if lo != nextBit {
				return nil, NewPeleError(fmt.Sprintf("packet bit range %d-%d is not contiguous with expected bit %d", lo, hi, nextBit), ErrorSemantic).WithDiagramType(DiagramPacket)
			}
			start, end = lo, hi
		} else {
			b, err := strconv.Atoi(spec)
			if err != nil {
				continue
			}
			if b != nextBit {
				return nil, NewPeleError(fmt.Sprintf("packet bit %d is not contiguous with expected bit %d", b, nextBit), ErrorSemantic).WithDiagramType(DiagramPacket)
			}
			start, end = b, b
		}
		m.fields = append(m.fields, packetField{start: start, end: end, label: label})
		nextBit = end + 1
	}
	if !started {
		return nil, SyntaxError(DiagramPacket, src, 0, "Expected packet header", false, ctx.Origin)
	}
	return m, nil
}

func (m *packetModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.82
	pad := spOptFloat(ctx.Options.Padding, 16.0)

	bpr := max(4, m.bitsPerRow)
	bitW := 20.0
	if ctx.Options.MaxWidth != nil && *ctx.Options.MaxWidth > 120 {
		bitW = min(bitW, max(8.0, (*ctx.Options.MaxWidth-pad*2)/float64(bpr)))
	}
	rowW := float64(bpr) * bitW
	rowH := 42.0
	rowGap := 22.0

	maxRow := 0
	for _, f := range m.fields {
		maxRow = max(maxRow, f.end/bpr)
	}
	nRows := maxRow + 1

	var out strings.Builder
	for fi, f := range m.fields {
		col := ctx.Theme.SeriesColor(fi, ctx.Palette)
		cur := f.start
		for cur <= f.end {
			row := cur / bpr
			rowEnd := (row+1)*bpr - 1
			segEnd := min(f.end, rowEnd)
			colStart := cur % bpr
			colSpan := segEnd - cur + 1

			var x float64
			if m.descending {
				x = pad + float64(bpr-colStart-colSpan)*bitW
			} else {
				x = pad + float64(colStart)*bitW
			}
			w := float64(colSpan) * bitW
			y := pad + 16.0 + float64(row)*(rowH+rowGap)

			fmt.Fprintf(&out, `<g class="pele-packet-field"><rect x="%s" y="%s" width="%s" height="%s" rx="2" fill="%s" fill-opacity="0.18" stroke="%s" stroke-width="1.2"/>`,
				Num(x), Num(y), Num(w), Num(rowH), col, ctx.Theme.Border())
			fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
				Num(x+w/2.0), Num(y+rowH/2.0), Num(small), ctx.Theme.Fg(), EscText(f.label))
			// Bit index annotations above corners
			fmt.Fprintf(&out, `<text x="%s" y="%s" font-size="%s" fill="%s">%d</text>`,
				Num(x+2), Num(y-4), Num(small*0.78), ctx.Theme.Muted(), cur)
			if segEnd > cur {
				fmt.Fprintf(&out, `<text x="%s" y="%s" text-anchor="end" font-size="%s" fill="%s">%d</text>`,
					Num(x+w-2), Num(y-4), Num(small*0.78), ctx.Theme.Muted(), segEnd)
			}
			out.WriteString(`</g>`)
			cur = segEnd + 1
		}
	}

	totalW := rowW + pad*2
	totalH := pad*2 + 16.0 + float64(nRows)*rowH + float64(max(0, nRows-1))*rowGap
	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("packet", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
