package pele

import (
	"fmt"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func registerDiag_requirement() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramRequirement,
		Section: "requirement",
		ParseFn: parseRequirementModel,
	})
}

type reqNode struct {
	name      string
	kind      string // requirement|functionalRequirement|...|element
	isElement bool
	fields    map[string]string
	classes   []string
	styles    []string
}

type reqEdge struct {
	id, from, to, rel string
}

type reqModel struct {
	title     string
	accTitle  string
	accDescr  string
	nodes     []*reqNode
	byName    map[string]*reqNode
	edges     []reqEdge
	classDefs map[string][]string
}

func (m *reqModel) DiagramType() DiagramType { return DiagramRequirement }

func (m *reqModel) HitGraph() extractedModelGraph {
	nodes := make(map[string]modelNodeMeta, len(m.nodes))
	for _, n := range m.nodes {
		nodes[n.name] = modelNodeMeta{ID: n.name, Label: n.name}
	}
	edges := make([]modelEdgeMeta, 0, len(m.edges))
	for _, e := range m.edges {
		edges = append(edges, modelEdgeMeta{ID: e.id, FromID: e.from, ToID: e.to, Label: e.rel})
	}
	return extractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *reqModel) Render(ctx *renderContext) (intRendered, *Error) {
	return drawRequirement(m, ctx), nil
}

func (m *reqModel) ensureNode(name string) *reqNode {
	if n, ok := m.byName[name]; ok {
		return n
	}
	n := &reqNode{name: name, kind: "requirement", fields: map[string]string{}}
	m.byName[name] = n
	m.nodes = append(m.nodes, n)
	return n
}

func parseRequirementModel(src string, ctx *parseContext) (diagramModel, *Error) {
	m := &reqModel{title: ctx.Title, byName: map[string]*reqNode{}, classDefs: map[string][]string{}}
	started := false
	var cur *reqNode

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "requirementdiagram") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramRequirement, src, 0, "Expected requirementDiagram header", false, ctx.Origin)
		}
		if cur != nil {
			if line == "}" {
				cur = nil
				continue
			}
			if k, v, ok := strings.Cut(line, ":"); ok {
				cur.fields[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"`)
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
		switch kw {
		case "title":
			m.title = strings.TrimSpace(line[len(fields[0]):])
			continue
		case "classdef":
			if len(fields) >= 3 {
				name := fields[1]
				rest := strings.TrimSpace(line[strings.Index(line, name)+len(name):])
				m.classDefs[name] = append(m.classDefs[name], strings.Split(rest, ",")...)
			}
			continue
		case "class":
			if len(fields) >= 3 {
				cls := fields[len(fields)-1]
				ids := strings.TrimSuffix(strings.TrimSpace(line[len(fields[0]):]), cls)
				for id := range strings.SplitSeq(ids, ",") {
					if n, ok := m.byName[strings.TrimSpace(id)]; ok {
						n.classes = append(n.classes, cls)
					}
				}
			}
			continue
		case "style":
			if len(fields) >= 3 {
				id := fields[1]
				rest := strings.TrimSpace(line[strings.Index(line, id)+len(id):])
				if n, ok := m.byName[id]; ok {
					n.styles = append(n.styles, strings.Split(rest, ",")...)
				}
			}
			continue
		}

		// Block declaration: `<kind> <name> {`
		if before, ok := strings.CutSuffix(line, "{"); ok {
			head := strings.TrimSpace(before)
			parts := strings.Fields(head)
			if len(parts) >= 2 {
				kind := parts[0]
				name := strings.Trim(strings.Join(parts[1:], " "), `"`)
				n := m.ensureNode(name)
				n.kind = kind
				n.isElement = strings.EqualFold(kind, "element")
				cur = n
				continue
			}
		}

		// Relationships: `a - rel -> b` or `a <- rel - b`
		if lhs, rhs, ok := strings.Cut(line, "->"); ok {
			if from, rel, hasDash := strings.Cut(lhs, "-"); hasDash {
				fromID := strings.Trim(strings.TrimSpace(from), `"`)
				toID := strings.Trim(strings.TrimSpace(rhs), `"`)
				relName := strings.TrimSpace(rel)
				m.ensureNode(fromID)
				m.ensureNode(toID)
				m.edges = append(m.edges, reqEdge{
					id:   fmt.Sprintf("L-%s-%s-%d", fromID, toID, len(m.edges)),
					from: fromID, to: toID, rel: relName,
				})
				continue
			}
		}
		if lhs, rhs, ok := strings.Cut(line, "<-"); ok {
			if rel, to, hasDash := strings.Cut(rhs, "-"); hasDash {
				fromID := strings.Trim(strings.TrimSpace(to), `"`)
				toID := strings.Trim(strings.TrimSpace(lhs), `"`)
				relName := strings.TrimSpace(rel)
				m.ensureNode(fromID)
				m.ensureNode(toID)
				m.edges = append(m.edges, reqEdge{
					id:   fmt.Sprintf("L-%s-%s-%d", fromID, toID, len(m.edges)),
					from: fromID, to: toID, rel: relName,
				})
				continue
			}
		}
	}

	if !started {
		return nil, syntaxError(DiagramRequirement, src, 0, "Expected requirementDiagram header", false, ctx.Origin)
	}
	return m, nil
}

func reqLines(n *reqNode) []string {
	var out []string
	if n.isElement {
		if v := n.fields["type"]; v != "" {
			out = append(out, "Type: "+v)
		}
		if v := n.fields["docref"]; v != "" {
			out = append(out, "Doc Ref: "+v)
		}
		return out
	}
	for _, kv := range [][2]string{{"id", "ID"}, {"text", "Text"}, {"risk", "Risk"}, {"verifymethod", "Verification"}} {
		if v := n.fields[kv[0]]; v != "" {
			out = append(out, kv[1]+": "+v)
		}
	}
	return out
}

func drawRequirement(m *reqModel, ctx *renderContext) intRendered {
	size := spOptFloat(ctx.Options.FontSize, 15.0)
	small := math.Round(size * 0.8)
	tiny := math.Round(size * 0.75)

	index := make(map[string]int, len(m.nodes))
	cnodes := make([]layout.CNode, len(m.nodes))
	bodyLines := make([][]string, len(m.nodes))

	for i, n := range m.nodes {
		index[n.name] = i
		lines := reqLines(n)
		bodyLines[i] = lines
		w := math.Max(180.0, ctx.Measurer.Width(n.name, size, TextStyleBold)+28.0)
		w = math.Max(w, ctx.Measurer.Width("«"+n.kind+"»", tiny, TextStyleNone)+28.0)
		for _, l := range lines {
			w = math.Max(w, math.Min(260.0, ctx.Measurer.Width(l, small, TextStyleNone)+24.0))
		}
		h := 44.0 + float64(len(lines))*18.0 + 12.0
		cnodes[i] = layout.NewCNode(w, h, -1)
	}

	cedges := make([]layout.CEdge, 0, len(m.edges))
	edgeLabels := make([]intLabel, 0, len(m.edges))
	for _, e := range m.edges {
		src, dst := index[e.from], index[e.to]
		lbl := layoutLabel("«"+e.rel+"»", false, ctx.Measurer, small, 160.0, TextStyleNone, nil, nil)
		edgeLabels = append(edgeLabels, lbl)
		cedges = append(cedges, layout.NewCEdge(src, dst, 1, lbl.Width+10, lbl.Height+4))
	}

	res := layout.CompoundLayout(cnodes, cedges, layout.DirTB, layout.LayeredOptions{
		NodeSep: 44.0, EdgeSep: 18.0, RankSep: 64.0, PortSep: 20.0,
	})
	framed := frameCompoundLayout(cnodes, cedges, res, m.title, size, 4000.0, ctx)

	var nodesOut, edgesOut, labelsOut strings.Builder
	surface, border, muted, lineCol := ctx.Theme.Surface(), ctx.Theme.Border(), ctx.Theme.Muted(), ctx.Theme.Line()

	for i, n := range m.nodes {
		c := &cnodes[i]
		var rawStyles []string
		for _, cl := range n.classes {
			rawStyles = append(rawStyles, m.classDefs[cl]...)
		}
		rawStyles = append(rawStyles, n.styles...)
		st := resolveStyle(rawStyles)
		color := inkFill(st.Shape, st.Text, ctx.Theme, "")
		x, y := -c.W/2, -c.H/2
		headH := 42.0
		var body strings.Builder
		body.WriteString(fmt.Sprintf(`<rect %s rx="4" fill="%s" stroke="%s"%s/>`, rectBox(x, y, c.W, c.H), surface, border, st.Shape))
		body.WriteString(fmt.Sprintf(`<text x="0" y="%s" font-size="%s" text-anchor="middle" fill="%s">«%s»</text>`, intNum(y+15), intNum(tiny), muted, escText(n.kind)))
		body.WriteString(fmt.Sprintf(`<text class="pele-label" x="0" y="%s" font-size="%s" font-weight="%s" text-anchor="middle"%s>%s</text>`, intNum(y+33), intNum(size), ctx.Theme.BoldWeight(), color, escText(n.name)))
		if len(bodyLines[i]) > 0 {
			body.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>`, intNum(x), intNum(y+headH), intNum(x+c.W), intNum(y+headH), border))
			for li, l := range bodyLines[i] {
				body.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s"%s>%s</text>`, intNum(x+10), intNum(y+headH+15+float64(li)*18), intNum(small), color, escText(l)))
			}
		}
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-requirement" data-id="%s" %s>%s</g>`, escText(n.name), translateAttr(c.X, c.Y), body.String()))
	}

	for i := range cedges {
		ce, e, lbl := &cedges[i], m.edges[i], &edgeLabels[i]
		if len(ce.Route) < 6 {
			continue
		}
		path := routePath(ce.Route, "", 0, markerTrim("arrow_point"), nil, nil)
		marks := marker("arrow_point", path.EX, path.EY, path.EDX, path.EDY, lineCol, "none")
		dash := ` stroke-dasharray="5 4"`
		if strings.EqualFold(e.rel, "contains") {
			dash = ""
		}
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge pele-req-edge" data-id="%s"><path d="%s"%s/>%s</g>`, escText(e.id), path.D, dash, marks))
		labelsOut.WriteString(edgeLabelSVG(e.id, lbl, ce.LabelX, ce.LabelY, "", ctx.Theme, ctx.Icons))
	}

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))
	appendEdgeLayers(&content, "", edgesOut.String(), "", labelsOut.String(), &small, ctx.Theme)
	content.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))

	return ctx.Finish("requirement", framed.Width, framed.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, content.String(), nil)
}
