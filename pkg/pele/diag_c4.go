package pele

import (
	"fmt"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func registerDiag_c4() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramC4,
		Section: "c4",
		ParseFn: parseC4Model,
	})
}

type c4Elem struct {
	id, macro, label, tech, descr, parentID string
	isBoundary                              bool
	isExt                                   bool
	isPerson                                bool
	isDB                                    bool
	isQueue                                 bool
}

type c4Rel struct {
	id, from, to, label, tech string
	bi                        bool
}

type c4Model struct {
	kind     string
	title    string
	accTitle string
	accDescr string
	elems    []*c4Elem
	byID     map[string]*c4Elem
	rels     []c4Rel
}

func (m *c4Model) DiagramType() DiagramType { return DiagramC4 }

func (m *c4Model) HitGraph() extractedModelGraph {
	nodes := make(map[string]modelNodeMeta, len(m.elems))
	for _, el := range m.elems {
		if el.isBoundary {
			continue
		}
		nodes[el.id] = modelNodeMeta{ID: el.id, Label: el.label}
	}
	edges := make([]modelEdgeMeta, 0, len(m.rels))
	for _, r := range m.rels {
		edges = append(edges, modelEdgeMeta{ID: r.id, FromID: r.from, ToID: r.to, Label: r.label})
	}
	return extractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *c4Model) Render(ctx *renderContext) (intRendered, *Error) {
	return drawC4(m, ctx), nil
}

func c4ParseCall(line string) (macro string, args []string, opensBlock bool, ok bool) {
	line = strings.TrimSpace(line)
	if strings.HasSuffix(line, "{") {
		opensBlock = true
		line = strings.TrimSpace(strings.TrimSuffix(line, "{"))
	}
	lpar := strings.IndexByte(line, '(')
	rpar := strings.LastIndexByte(line, ')')
	if lpar <= 0 || rpar <= lpar {
		return "", nil, false, false
	}
	macro = strings.TrimSpace(line[:lpar])
	inner := line[lpar+1 : rpar]
	var cur strings.Builder
	inQ := false
	esc := false
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if esc {
			cur.WriteByte(ch)
			esc = false
			continue
		}
		if ch == '\\' && inQ {
			esc = true
			continue
		}
		if ch == '"' {
			inQ = !inQ
			continue
		}
		if ch == ',' && !inQ {
			args = append(args, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 || len(args) > 0 {
		args = append(args, strings.TrimSpace(cur.String()))
	}
	// Strip named parameter prefixes like $descr="..."
	for i, a := range args {
		if strings.HasPrefix(a, "$") {
			if _, val, hasEq := strings.Cut(a, "="); hasEq {
				args[i] = strings.Trim(strings.TrimSpace(val), `"`)
			}
		}
	}
	return macro, args, opensBlock, true
}

func c4Arg(args []string, idx int) string {
	if idx < len(args) {
		return args[idx]
	}
	return ""
}

func parseC4Model(src string, ctx *parseContext) (diagramModel, *Error) {
	m := &c4Model{
		kind:  "C4Context",
		title: ctx.Title,
		byID:  map[string]*c4Elem{},
	}
	var stack []string
	started := false

	curParent := func() string {
		if len(stack) == 0 {
			return ""
		}
		return stack[len(stack)-1]
	}

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "c4") {
				m.kind = strings.Fields(line)[0]
				started = true
				continue
			}
			return nil, syntaxError(DiagramC4, src, 0, "Expected C4 header", false, ctx.Origin)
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
		if line == "}" {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "title ") {
			m.title = strings.TrimSpace(line[6:])
			continue
		}

		macro, args, opens, ok := c4ParseCall(line)
		if !ok {
			continue
		}
		low := strings.ToLower(macro)
		switch {
		case strings.HasPrefix(low, "update"):
			continue
		case strings.Contains(low, "boundary") || strings.HasPrefix(low, "deployment_node") || low == "node" || low == "node_l" || low == "node_r":
			id := c4Arg(args, 0)
			if id == "" {
				continue
			}
			el := &c4Elem{
				id: id, macro: macro, label: c4Arg(args, 1), tech: c4Arg(args, 2), descr: c4Arg(args, 3),
				parentID: curParent(), isBoundary: true,
			}
			if el.label == "" {
				el.label = id
			}
			m.elems = append(m.elems, el)
			m.byID[id] = el
			if opens {
				stack = append(stack, id)
			}
		case low == "rel" || low == "birel" || strings.HasPrefix(low, "rel_") || low == "relindex" || strings.HasPrefix(low, "birel_"):
			offset := 0
			if low == "relindex" {
				offset = 1
			}
			from, to := c4Arg(args, offset), c4Arg(args, offset+1)
			label, tech := c4Arg(args, offset+2), c4Arg(args, offset+3)
			if low == "rel_back" {
				from, to = to, from
			}
			if _, ok1 := m.byID[from]; !ok1 {
				return nil, newError(fmt.Sprintf("C4 relationship references unknown source %q", from), ErrorSemantic).WithDiagramType(DiagramC4)
			}
			if _, ok2 := m.byID[to]; !ok2 {
				return nil, newError(fmt.Sprintf("C4 relationship references unknown target %q", to), ErrorSemantic).WithDiagramType(DiagramC4)
			}
			m.rels = append(m.rels, c4Rel{
				id:   fmt.Sprintf("L-%s-%s-%d", from, to, len(m.rels)),
				from: from, to: to, label: label, tech: tech,
				bi: strings.HasPrefix(low, "birel"),
			})
		default:
			id := c4Arg(args, 0)
			if id == "" {
				continue
			}
			lbl := c4Arg(args, 1)
			if lbl == "" {
				lbl = id
			}
			var tech, descr string
			if strings.HasPrefix(low, "person") || strings.HasPrefix(low, "system") {
				descr = c4Arg(args, 2)
			} else {
				tech = c4Arg(args, 2)
				descr = c4Arg(args, 3)
			}
			el := &c4Elem{
				id: id, macro: macro, label: lbl, tech: tech, descr: descr, parentID: curParent(),
				isExt:    strings.HasSuffix(low, "_ext"),
				isPerson: strings.HasPrefix(low, "person"),
				isDB:     strings.Contains(low, "db"),
				isQueue:  strings.Contains(low, "queue"),
			}
			m.elems = append(m.elems, el)
			m.byID[id] = el
		}
	}

	if !started {
		return nil, syntaxError(DiagramC4, src, 0, "Expected C4 header", false, ctx.Origin)
	}
	return m, nil
}

func drawC4(m *c4Model, ctx *renderContext) intRendered {
	size := spOptFloat(ctx.Options.FontSize, 15.0)
	small := math.Round(size * 0.8)
	tiny := math.Round(size * 0.72)

	index := make(map[string]int, len(m.elems))
	cnodes := make([]layout.CNode, len(m.elems))
	for i, el := range m.elems {
		index[el.id] = i
		if el.isBoundary {
			w := math.Max(140.0, ctx.Measurer.Width(el.label, small, TextStyleBold)+36.0)
			cnodes[i] = groupCNode(nil, 24.0, 36.0, 20.0, w)
		} else {
			w := math.Max(165.0, ctx.Measurer.Width(el.label, size, TextStyleBold)+32.0)
			if el.descr != "" {
				w = math.Max(w, math.Min(230.0, ctx.Measurer.Width(el.descr, tiny, TextStyleNone)+28.0))
			}
			h := 72.0
			if el.isPerson {
				h = 92.0
			}
			if el.descr != "" {
				h += 24.0
			}
			cnodes[i] = layout.NewCNode(w, h, -1)
		}
	}
	for i, el := range m.elems {
		if el.parentID != "" {
			if pIdx, ok := index[el.parentID]; ok && pIdx != i {
				cnodes[i].Parent = int32(pIdx)
			}
		}
	}

	cedges := make([]layout.CEdge, 0, len(m.rels))
	edgeLabels := make([]intLabel, 0, len(m.rels))
	drawn := make([]c4Rel, 0, len(m.rels))
	for _, r := range m.rels {
		src, ok1 := index[r.from]
		dst, ok2 := index[r.to]
		if !ok1 || !ok2 {
			continue
		}
		txt := r.label
		if r.tech != "" {
			txt += "\n[" + r.tech + "]"
		}
		lbl := layoutLabel(txt, false, ctx.Measurer, small, 180.0, TextStyleNone, nil, nil)
		lw, lh := 0.0, 0.0
		if lbl.Width > 0 {
			lw, lh = lbl.Width+10, lbl.Height+4
		}
		drawn = append(drawn, r)
		edgeLabels = append(edgeLabels, lbl)
		cedges = append(cedges, layout.NewCEdge(src, dst, 1, lw, lh))
	}

	res := layout.CompoundLayout(cnodes, cedges, layout.DirTB, layout.LayeredOptions{
		NodeSep: 42.0, EdgeSep: 18.0, RankSep: 64.0, PortSep: 20.0,
	})
	framed := frameCompoundLayout(cnodes, cedges, res, m.title, size, 4000.0, ctx)

	var clusters, nodesOut, edgesOut, labelsOut strings.Builder
	surface, surfaceAlt, border, accent, muted, lineCol := ctx.Theme.Surface(), ctx.Theme.SurfaceAlt(), ctx.Theme.Border(), ctx.Theme.Accent(), ctx.Theme.Muted(), ctx.Theme.Line()

	for i, el := range m.elems {
		c := &cnodes[i]
		idAttr := escText(el.id)
		if el.isBoundary {
			x, y := c.X-c.W/2, c.Y-c.H/2
			titleText := el.label
			if el.tech != "" {
				titleText += " [" + el.tech + "]"
			}
			clusters.WriteString(fmt.Sprintf(`<g class="pele-cluster pele-c4-boundary" data-id="%s"><rect %s rx="6" fill="%s" fill-opacity="0.45" stroke="%s" stroke-dasharray="5 3"/><text x="%s" y="%s" font-size="%s" font-weight="%s" fill="%s">%s</text></g>`,
				idAttr, rectBox(x, y, c.W, c.H), surfaceAlt, border,
				intNum(x+12), intNum(y+20), intNum(small), ctx.Theme.HeadingWeight(), ctx.Theme.Fg(), escText(titleText)))
			continue
		}

		fill := surface
		stroke := accent
		if el.isExt {
			fill = surfaceAlt
			stroke = muted
		}
		var shape string
		if el.isDB {
			rx, ry := c.W/2, 10.0
			shape = fmt.Sprintf(`<path d="M%s,%sA%s,%s 0 0,0 %s,%sV%sA%s,%s 0 0,0 %s,%sZ" fill="%s" stroke="%s" stroke-width="1.4"/><ellipse cx="0" cy="%s" rx="%s" ry="%s" fill="%s" stroke="%s" stroke-width="1.4"/>`,
				intNum(-rx), intNum(-c.H/2+ry), intNum(rx), intNum(ry), intNum(rx), intNum(-c.H/2+ry), intNum(c.H/2-ry), intNum(rx), intNum(ry), intNum(-rx), intNum(c.H/2-ry), fill, stroke,
				intNum(-c.H/2+ry), intNum(rx), intNum(ry), fill, stroke)
		} else {
			shape = fmt.Sprintf(`<rect %s rx="6" fill="%s" stroke="%s" stroke-width="1.4"/>`, rectBox(-c.W/2, -c.H/2, c.W, c.H), fill, stroke)
		}
		yOff := -c.H/2 + 22.0
		if el.isPerson {
			shape += fmt.Sprintf(`<circle cx="0" cy="%s" r="9" fill="%s" stroke="%s" stroke-width="1.3"/>`, intNum(-c.H/2+15), surfaceAlt, stroke)
			yOff = -c.H/2 + 38.0
		}
		lbl := layoutLabel(el.label, false, ctx.Measurer, size, c.W-16, TextStyleBold, nil, nil)
		text := labelSVG(&lbl, 0, yOff, fmt.Sprintf(` class="pele-label" font-weight="%s"`, ctx.Theme.BoldWeight()), ctx.Theme, ctx.Icons)
		subY := yOff + lbl.Height/2 + 12.0
		if el.tech != "" {
			text += fmt.Sprintf(`<text x="0" y="%s" font-size="%s" text-anchor="middle" fill="%s">[%s]</text>`, intNum(subY), intNum(tiny), muted, escText(el.tech))
			subY += 14.0
		}
		if el.descr != "" {
			dLbl := layoutLabel(el.descr, false, ctx.Measurer, tiny, c.W-18, TextStyleNone, nil, nil)
			text += labelSVG(&dLbl, 0, subY+dLbl.Height/2-4, fmt.Sprintf(` font-size="%s" fill="%s"`, intNum(tiny), muted), ctx.Theme, ctx.Icons)
		}
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-c4-node" data-id="%s" %s>%s%s</g>`, idAttr, translateAttr(c.X, c.Y), shape, text))
	}

	for i := range cedges {
		ce, r, lbl := &cedges[i], drawn[i], &edgeLabels[i]
		if len(ce.Route) < 6 {
			continue
		}
		stType := "none"
		if r.bi {
			stType = "arrow_point"
		}
		path := routePath(ce.Route, "", markerTrim(stType), markerTrim("arrow_point"), nil, nil)
		marks := marker(stType, path.SX, path.SY, path.SDX, path.SDY, lineCol, "none") +
			marker("arrow_point", path.EX, path.EY, path.EDX, path.EDY, lineCol, "none")
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge pele-c4-rel" data-id="%s"><path d="%s" stroke-dasharray="4 3"/>%s</g>`, escText(r.id), path.D, marks))
		if lbl.Width > 0 {
			labelsOut.WriteString(edgeLabelSVG(r.id, lbl, ce.LabelX, ce.LabelY, "", ctx.Theme, ctx.Icons))
		}
	}

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))
	pushGroup(&content, "pele-clusters", clusters.String())
	appendEdgeLayers(&content, "", edgesOut.String(), "", labelsOut.String(), &small, ctx.Theme)
	content.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))

	return ctx.Finish("c4", framed.Width, framed.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, content.String(), nil)
}
