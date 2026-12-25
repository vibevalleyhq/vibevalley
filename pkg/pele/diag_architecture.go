package pele

import (
	"fmt"
	"math"
	"strings"
)

func registerDiag_architecture() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramArchitecture,
		Section: "architecture",
		ParseFn: parseArchitectureModel,
	})
}

type archNode struct {
	id, kind, icon, label, parent string // kind: group|service|junction
}

type archEdge struct {
	id, from, to  string
	fromSide      byte // L|R|T|B
	toSide        byte // L|R|T|B
	arrowStart    bool
	arrowEnd      bool
	fromGroupEdge bool
	toGroupEdge   bool
}

type archModel struct {
	title    string
	accTitle string
	accDescr string
	nodes    []*archNode
	byID     map[string]*archNode
	edges    []archEdge
}

func (m *archModel) DiagramType() DiagramType { return DiagramArchitecture }

func (m *archModel) HitGraph() extractedModelGraph {
	nodes := make(map[string]modelNodeMeta, len(m.nodes))
	for _, n := range m.nodes {
		if n.kind == "group" {
			continue
		}
		nodes[n.id] = modelNodeMeta{ID: n.id, Label: n.label}
	}
	edges := make([]modelEdgeMeta, 0, len(m.edges))
	for _, e := range m.edges {
		edges = append(edges, modelEdgeMeta{ID: e.id, FromID: e.from, ToID: e.to})
	}
	return extractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *archModel) Render(ctx *renderContext) (intRendered, *Error) {
	return drawArchitecture(m, ctx), nil
}

func archParseDecl(rest, kind string) (*archNode, bool) {
	// Formats: `id(icon)[label] in parent` | `id[label] in parent` | `id in parent`
	parent := ""
	if idx := strings.LastIndex(rest, " in "); idx > 0 {
		parent = strings.TrimSpace(rest[idx+4:])
		rest = strings.TrimSpace(rest[:idx])
	}
	label := ""
	if lb := strings.IndexByte(rest, '['); lb >= 0 {
		if rb := strings.LastIndexByte(rest, ']'); rb > lb {
			label = strings.TrimSpace(rest[lb+1 : rb])
			rest = strings.TrimSpace(rest[:lb])
		}
	}
	icon := ""
	if lp := strings.IndexByte(rest, '('); lp >= 0 {
		if rp := strings.LastIndexByte(rest, ')'); rp > lp {
			icon = strings.TrimSpace(rest[lp+1 : rp])
			rest = strings.TrimSpace(rest[:lp])
		}
	}
	id := strings.TrimSpace(rest)
	if id == "" {
		return nil, false
	}
	if label == "" {
		label = id
	}
	return &archNode{id: id, kind: kind, icon: icon, label: label, parent: parent}, true
}

func archParseSide(s string) (id string, side byte, groupEdge bool, ok bool) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "{group}") {
		groupEdge = true
		s = strings.TrimSpace(strings.TrimSuffix(s, "{group}"))
	}
	if strings.HasPrefix(s, "{group}") {
		groupEdge = true
		s = strings.TrimSpace(strings.TrimPrefix(s, "{group}"))
	}
	a, b, has := strings.Cut(s, ":")
	if !has {
		return s, 'R', groupEdge, s != ""
	}
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if len(b) == 1 && strings.ContainsAny(b, "LRTBlrtb") {
		return a, strings.ToUpper(b)[0], groupEdge, a != ""
	}
	if len(a) == 1 && strings.ContainsAny(a, "LRTBlrtb") {
		return b, strings.ToUpper(a)[0], groupEdge, b != ""
	}
	return "", 0, false, false
}

func parseArchitectureModel(src string, ctx *parseContext) (diagramModel, *Error) {
	m := &archModel{title: ctx.Title, byID: map[string]*archNode{}}
	started := false

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "architecture") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramArchitecture, src, 0, "Expected architecture header", false, ctx.Origin)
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
		if kw == "title" {
			m.title = strings.TrimSpace(line[len(fields[0]):])
			continue
		}
		if kw == "group" || kw == "service" || kw == "junction" {
			n, ok := archParseDecl(strings.TrimSpace(line[len(fields[0]):]), kw)
			if !ok {
				return nil, syntaxError(DiagramArchitecture, src, 0, "Invalid "+kw+" declaration", false, ctx.Origin)
			}
			if _, dup := m.byID[n.id]; dup {
				return nil, newError(fmt.Sprintf("duplicate architecture node ID %q", n.id), ErrorSemantic).WithDiagramType(DiagramArchitecture)
			}
			m.byID[n.id] = n
			m.nodes = append(m.nodes, n)
			continue
		}

		if lhs, rhs, ok := strings.Cut(line, "--"); ok {
			arrowStart := strings.HasSuffix(strings.TrimSpace(lhs), "<")
			arrowEnd := strings.HasPrefix(strings.TrimSpace(rhs), ">")
			lhs = strings.TrimSuffix(strings.TrimSpace(lhs), "<")
			rhs = strings.TrimPrefix(strings.TrimSpace(rhs), ">")
			fromID, fromSide, fg, ok1 := archParseSide(lhs)
			toID, toSide, tg, ok2 := archParseSide(rhs)
			if !ok1 || !ok2 {
				continue
			}
			if _, exists := m.byID[fromID]; !exists {
				return nil, newError(fmt.Sprintf("architecture edge references unknown node %q", fromID), ErrorSemantic).WithDiagramType(DiagramArchitecture)
			}
			if _, exists := m.byID[toID]; !exists {
				return nil, newError(fmt.Sprintf("architecture edge references unknown node %q", toID), ErrorSemantic).WithDiagramType(DiagramArchitecture)
			}
			m.edges = append(m.edges, archEdge{
				id:   fmt.Sprintf("L-%s-%s-%d", fromID, toID, len(m.edges)),
				from: fromID, to: toID, fromSide: fromSide, toSide: toSide,
				arrowStart: arrowStart, arrowEnd: arrowEnd, fromGroupEdge: fg, toGroupEdge: tg,
			})
		}
	}

	if !started {
		return nil, syntaxError(DiagramArchitecture, src, 0, "Expected architecture header", false, ctx.Origin)
	}
	return m, nil
}

func archSideDelta(side byte) (int, int) {
	switch side {
	case 'L':
		return -1, 0
	case 'R':
		return 1, 0
	case 'T':
		return 0, -1
	case 'B':
		return 0, 1
	}
	return 1, 0
}

func archIconSVG(icon string, color string) string {
	switch strings.ToLower(icon) {
	case "database":
		return fmt.Sprintf(`<ellipse cx="0" cy="-9" rx="12" ry="4" fill="none" stroke="%s" stroke-width="1.4"/><path d="M-12,-9V9A12,4 0 0,0 12,9V-9" fill="none" stroke="%s" stroke-width="1.4"/>`, color, color)
	case "cloud":
		return fmt.Sprintf(`<path d="M-11,6H11A6,6 0 0,0 11,-4A8,8 0 0,0 -4,-7A6,6 0 0,0 -11,6Z" fill="none" stroke="%s" stroke-width="1.4"/>`, color)
	case "disk":
		return fmt.Sprintf(`<rect x="-12" y="-9" width="24" height="18" rx="3" fill="none" stroke="%s" stroke-width="1.4"/><circle cx="7" cy="4" r="1.8" fill="%s"/>`, color, color)
	case "internet":
		return fmt.Sprintf(`<circle cx="0" cy="0" r="11" fill="none" stroke="%s" stroke-width="1.4"/><ellipse cx="0" cy="0" rx="5" ry="11" fill="none" stroke="%s" stroke-width="1.1"/><line x1="-11" y1="0" x2="11" y2="0" stroke="%s" stroke-width="1.1"/>`, color, color, color)
	default: // server
		return fmt.Sprintf(`<rect x="-12" y="-10" width="24" height="20" rx="2" fill="none" stroke="%s" stroke-width="1.4"/><line x1="-12" y1="0" x2="12" y2="0" stroke="%s" stroke-width="1.2"/><circle cx="-7" cy="-5" r="1.5" fill="%s"/><circle cx="-7" cy="5" r="1.5" fill="%s"/>`, color, color, color, color)
	}
}

func drawArchitecture(m *archModel, ctx *renderContext) intRendered {
	size := spOptFloat(ctx.Options.FontSize, 14.0)
	pad := spOptFloat(ctx.Options.Padding, 24.0)

	// Place non-group nodes on an integer grid using directional edge hints.
	type cell struct{ gx, gy int }
	pos := map[string]cell{}
	occ := map[cell]bool{}
	var leafNodes []*archNode
	for _, n := range m.nodes {
		if n.kind != "group" {
			leafNodes = append(leafNodes, n)
		}
	}

	placeNear := func(want cell) cell {
		if !occ[want] {
			occ[want] = true
			return want
		}
		for dist := 1; dist < 50; dist++ {
			for _, d := range [][2]int{{dist, 0}, {0, dist}, {-dist, 0}, {0, -dist}, {dist, dist}} {
				c := cell{want.gx + d[0], want.gy + d[1]}
				if !occ[c] {
					occ[c] = true
					return c
				}
			}
		}
		return want
	}

	type adj struct {
		peer   string
		dx, dy int
	}
	graph := map[string][]adj{}
	for _, e := range m.edges {
		dx, dy := archSideDelta(e.fromSide)
		graph[e.from] = append(graph[e.from], adj{e.to, dx, dy})
		rdx, rdy := archSideDelta(e.toSide)
		graph[e.to] = append(graph[e.to], adj{e.from, rdx, rdy})
	}

	nextCompX := 0
	for _, n := range leafNodes {
		if _, placed := pos[n.id]; placed {
			continue
		}
		start := placeNear(cell{nextCompX, 0})
		pos[n.id] = start
		queue := []string{n.id}
		for len(queue) > 0 {
			u := queue[0]
			queue = queue[1:]
			up := pos[u]
			for _, nb := range graph[u] {
				if _, seen := pos[nb.peer]; seen {
					continue
				}
				if pn := m.byID[nb.peer]; pn == nil || pn.kind == "group" {
					continue
				}
				pos[nb.peer] = placeNear(cell{up.gx + nb.dx, up.gy + nb.dy})
				queue = append(queue, nb.peer)
			}
		}
		nextCompX += 2
	}

	minX, maxX, minY, maxY := 0, 0, 0, 0
	first := true
	for _, p := range pos {
		if first {
			minX, maxX, minY, maxY, first = p.gx, p.gx, p.gy, p.gy, false
		} else {
			minX, maxX = min(minX, p.gx), max(maxX, p.gx)
			minY, maxY = min(minY, p.gy), max(maxY, p.gy)
		}
	}

	stepX, stepY := 148.0, 128.0
	nodeW, nodeH := 64.0, 52.0
	titleLbl := titleLabel(m.title, ctx.Measurer, size+2, titleRoom(ctx.Options))
	topOff := pad + 28.0
	if titleLbl.Height > 0 {
		topOff += titleLbl.Height + 12.0
	}
	leftOff := pad + 48.0

	centerOf := func(id string) (float64, float64) {
		p := pos[id]
		return leftOff + float64(p.gx-minX)*stepX + nodeW/2, topOff + float64(p.gy-minY)*stepY + nodeH/2
	}

	totalW := math.Ceil(leftOff + float64(maxX-minX)*stepX + nodeW + pad + 48.0)
	totalH := math.Ceil(topOff + float64(maxY-minY)*stepY + nodeH + 36.0 + pad)

	var groupsOut, nodesOut, edgesOut strings.Builder
	surface, surfaceAlt, border, accent, lineCol := ctx.Theme.Surface(), ctx.Theme.SurfaceAlt(), ctx.Theme.Border(), ctx.Theme.Accent(), ctx.Theme.Line()

	// Draw groups around their member bounds
	for _, g := range m.nodes {
		if g.kind != "group" {
			continue
		}
		gx0, gy0, gx1, gy1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, n := range leafNodes {
			if n.parent == g.id {
				cx, cy := centerOf(n.id)
				gx0, gy0 = math.Min(gx0, cx-nodeW/2-24), math.Min(gy0, cy-nodeH/2-28)
				gx1, gy1 = math.Max(gx1, cx+nodeW/2+24), math.Max(gy1, cy+nodeH/2+32)
			}
		}
		if math.IsInf(gx0, 1) {
			continue
		}
		groupsOut.WriteString(fmt.Sprintf(`<g class="pele-cluster pele-arch-group" data-id="%s"><rect %s rx="8" fill="%s" fill-opacity="0.45" stroke="%s" stroke-dasharray="5 3"/><text x="%s" y="%s" font-size="%s" font-weight="%s" fill="%s">%s</text></g>`,
			escText(g.id), rectBox(gx0, gy0, gx1-gx0, gy1-gy0), surfaceAlt, border,
			intNum(gx0+10), intNum(gy0+18), intNum(size*0.9), ctx.Theme.HeadingWeight(), ctx.Theme.Fg(), escText(g.label)))
	}

	portOf := func(id string, side byte) (float64, float64) {
		cx, cy := centerOf(id)
		if n := m.byID[id]; n != nil && n.kind == "junction" {
			return cx, cy
		}
		switch side {
		case 'L':
			return cx - nodeW/2, cy
		case 'R':
			return cx + nodeW/2, cy
		case 'T':
			return cx, cy - nodeH/2
		case 'B':
			return cx, cy + nodeH/2
		}
		return cx, cy
	}

	for _, e := range m.edges {
		sx, sy := portOf(e.from, e.fromSide)
		ex, ey := portOf(e.to, e.toSide)
		d := fmt.Sprintf("M%s,%sL%s,%s", intNum(sx), intNum(sy), intNum(ex), intNum(ey))
		if math.Abs(sx-ex) > 1 && math.Abs(sy-ey) > 1 {
			mx := (sx + ex) / 2
			d = fmt.Sprintf("M%s,%sL%s,%sL%s,%sL%s,%s", intNum(sx), intNum(sy), intNum(mx), intNum(sy), intNum(mx), intNum(ey), intNum(ex), intNum(ey))
		}
		dist := math.Hypot(ex-sx, ey-sy)
		if dist < 1 {
			dist = 1
		}
		ux, uy := (ex-sx)/dist, (ey-sy)/dist
		marks := ""
		if e.arrowStart {
			marks += marker("arrow_point", sx, sy, -ux, -uy, lineCol, "none")
		}
		if e.arrowEnd {
			marks += marker("arrow_point", ex, ey, ux, uy, lineCol, "none")
		}
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge pele-arch-edge" data-id="%s"><path d="%s" fill="none" stroke="%s" stroke-width="1.4"/>%s</g>`,
			escText(e.id), d, lineCol, marks))
	}

	for _, n := range leafNodes {
		cx, cy := centerOf(n.id)
		if n.kind == "junction" {
			nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-arch-junction" data-id="%s" %s><circle r="5" fill="%s"/></g>`,
				escText(n.id), translateAttr(cx, cy), border))
			continue
		}
		body := fmt.Sprintf(`<rect %s rx="8" fill="%s" stroke="%s" stroke-width="1.4"/>%s<text class="pele-label" x="0" y="%s" font-size="%s" text-anchor="middle" fill="%s">%s</text>`,
			rectBox(-nodeW/2, -nodeH/2, nodeW, nodeH), surface, border,
			archIconSVG(n.icon, accent),
			intNum(nodeH/2+16), intNum(size), ctx.Theme.Fg(), escText(n.label))
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-arch-service" data-id="%s" %s>%s</g>`,
			escText(n.id), translateAttr(cx, cy), body))
	}

	var content strings.Builder
	if titleLbl.Height > 0 {
		content.WriteString(titleSVG(&titleLbl, totalW/2, pad+titleLbl.Height/2, ctx.Theme, ctx.Icons))
	}
	pushGroup(&content, "pele-clusters", groupsOut.String())
	pushGroup(&content, "pele-edges", edgesOut.String())
	pushGroup(&content, "pele-nodes", nodesOut.String())

	return ctx.Finish("architecture", totalW, totalH, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, content.String(), nil)
}
