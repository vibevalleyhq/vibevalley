package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func registerDiag_architecture() {
	RegisterBuiltin(DiagramSpec{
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

func (m *archModel) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(m.nodes))
	for _, n := range m.nodes {
		if n.kind == "group" {
			continue
		}
		nodes[n.id] = ModelNodeMeta{ID: n.id, Label: n.label}
	}
	edges := make([]ModelEdgeMeta, 0, len(m.edges))
	for _, e := range m.edges {
		edges = append(edges, ModelEdgeMeta{ID: e.id, FromID: e.from, ToID: e.to})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *archModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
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

func parseArchitectureModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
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
			return nil, SyntaxError(DiagramArchitecture, src, 0, "Expected architecture header", false, ctx.Origin)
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
		if kw == "title" {
			m.title = strings.TrimSpace(line[len(fields[0]):])
			continue
		}
		if kw == "group" || kw == "service" || kw == "junction" {
			n, ok := archParseDecl(strings.TrimSpace(line[len(fields[0]):]), kw)
			if !ok {
				return nil, SyntaxError(DiagramArchitecture, src, 0, "Invalid "+kw+" declaration", false, ctx.Origin)
			}
			if _, dup := m.byID[n.id]; dup {
				return nil, NewPeleError(fmt.Sprintf("duplicate architecture node ID %q", n.id), ErrorSemantic).WithDiagramType(DiagramArchitecture)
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
				return nil, NewPeleError(fmt.Sprintf("architecture edge references unknown node %q", fromID), ErrorSemantic).WithDiagramType(DiagramArchitecture)
			}
			if _, exists := m.byID[toID]; !exists {
				return nil, NewPeleError(fmt.Sprintf("architecture edge references unknown node %q", toID), ErrorSemantic).WithDiagramType(DiagramArchitecture)
			}
			m.edges = append(m.edges, archEdge{
				id:   fmt.Sprintf("L-%s-%s-%d", fromID, toID, len(m.edges)),
				from: fromID, to: toID, fromSide: fromSide, toSide: toSide,
				arrowStart: arrowStart, arrowEnd: arrowEnd, fromGroupEdge: fg, toGroupEdge: tg,
			})
		}
	}

	if !started {
		return nil, SyntaxError(DiagramArchitecture, src, 0, "Expected architecture header", false, ctx.Origin)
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

func drawArchitecture(m *archModel, ctx *RenderContext) Rendered {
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
	titleLbl := TitleLabel(m.title, ctx.Measurer, size+2, TitleRoom(ctx.Options))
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
		fmt.Fprintf(&groupsOut, `<g class="pele-cluster pele-arch-group" data-id="%s"><rect %s rx="8" fill="%s" fill-opacity="0.45" stroke="%s" stroke-dasharray="5 3"/><text x="%s" y="%s" font-size="%s" font-weight="%s" fill="%s">%s</text></g>`,
			EscText(g.id), RectBox(gx0, gy0, gx1-gx0, gy1-gy0), surfaceAlt, border,
			Num(gx0+10), Num(gy0+18), Num(size*0.9), ctx.Theme.HeadingWeight(), ctx.Theme.Fg(), EscText(g.label))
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
		d := fmt.Sprintf("M%s,%sL%s,%s", Num(sx), Num(sy), Num(ex), Num(ey))
		if math.Abs(sx-ex) > 1 && math.Abs(sy-ey) > 1 {
			mx := (sx + ex) / 2
			d = fmt.Sprintf("M%s,%sL%s,%sL%s,%sL%s,%s", Num(sx), Num(sy), Num(mx), Num(sy), Num(mx), Num(ey), Num(ex), Num(ey))
		}
		dist := math.Hypot(ex-sx, ey-sy)
		if dist < 1 {
			dist = 1
		}
		ux, uy := (ex-sx)/dist, (ey-sy)/dist
		marks := ""
		if e.arrowStart {
			marks += Marker("arrow_point", sx, sy, -ux, -uy, lineCol, "none")
		}
		if e.arrowEnd {
			marks += Marker("arrow_point", ex, ey, ux, uy, lineCol, "none")
		}
		fmt.Fprintf(&edgesOut, `<g class="pele-edge pele-arch-edge" data-id="%s"><path d="%s" fill="none" stroke="%s" stroke-width="1.4"/>%s</g>`,
			EscText(e.id), d, lineCol, marks)
	}

	for _, n := range leafNodes {
		cx, cy := centerOf(n.id)
		if n.kind == "junction" {
			fmt.Fprintf(&nodesOut, `<g class="pele-node pele-arch-junction" data-id="%s" %s><circle r="5" fill="%s"/></g>`,
				EscText(n.id), TranslateAttr(cx, cy), border)
			continue
		}
		body := fmt.Sprintf(`<rect %s rx="8" fill="%s" stroke="%s" stroke-width="1.4"/>%s<text class="pele-label" x="0" y="%s" font-size="%s" text-anchor="middle" fill="%s">%s</text>`,
			RectBox(-nodeW/2, -nodeH/2, nodeW, nodeH), surface, border,
			archIconSVG(n.icon, accent),
			Num(nodeH/2+16), Num(size), ctx.Theme.Fg(), EscText(n.label))
		fmt.Fprintf(&nodesOut, `<g class="pele-node pele-arch-service" data-id="%s" %s>%s</g>`,
			EscText(n.id), TranslateAttr(cx, cy), body)
	}

	var content strings.Builder
	if titleLbl.Height > 0 {
		content.WriteString(TitleSVG(&titleLbl, totalW/2, pad+titleLbl.Height/2, ctx.Theme, ctx.Icons))
	}
	PushGroup(&content, "pele-clusters", groupsOut.String())
	PushGroup(&content, "pele-edges", edgesOut.String())
	PushGroup(&content, "pele-nodes", nodesOut.String())

	return ctx.Finish("architecture", totalW, totalH, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, content.String(), nil)
}

func registerDiag_c4() {
	RegisterBuiltin(DiagramSpec{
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

func (m *c4Model) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(m.elems))
	for _, el := range m.elems {
		if el.isBoundary {
			continue
		}
		nodes[el.id] = ModelNodeMeta{ID: el.id, Label: el.label}
	}
	edges := make([]ModelEdgeMeta, 0, len(m.rels))
	for _, r := range m.rels {
		edges = append(edges, ModelEdgeMeta{ID: r.id, FromID: r.from, ToID: r.to, Label: r.label})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *c4Model) Render(ctx *RenderContext) (Rendered, *PeleError) {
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

func parseC4Model(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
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
			return nil, SyntaxError(DiagramC4, src, 0, "Expected C4 header", false, ctx.Origin)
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
				return nil, NewPeleError(fmt.Sprintf("C4 relationship references unknown source %q", from), ErrorSemantic).WithDiagramType(DiagramC4)
			}
			if _, ok2 := m.byID[to]; !ok2 {
				return nil, NewPeleError(fmt.Sprintf("C4 relationship references unknown target %q", to), ErrorSemantic).WithDiagramType(DiagramC4)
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
		return nil, SyntaxError(DiagramC4, src, 0, "Expected C4 header", false, ctx.Origin)
	}
	return m, nil
}

func drawC4(m *c4Model, ctx *RenderContext) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 15.0)
	small := math.Round(size * 0.8)
	tiny := math.Round(size * 0.72)

	index := make(map[string]int, len(m.elems))
	cnodes := make([]layout.CNode, len(m.elems))
	for i, el := range m.elems {
		index[el.id] = i
		if el.isBoundary {
			w := math.Max(140.0, ctx.Measurer.Width(el.label, small, TextStyleBold)+36.0)
			cnodes[i] = GroupCNode(nil, 24.0, 36.0, 20.0, w)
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
	edgeLabels := make([]Label, 0, len(m.rels))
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
		lbl := LayoutLabel(txt, false, ctx.Measurer, small, 180.0, TextStyleNone, nil, nil)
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
	framed := FrameCompoundLayout(cnodes, cedges, res, m.title, size, 4000.0, ctx)

	var clusters, nodesOut, edgesOut, labelsOut strings.Builder
	surface, surfaceAlt, border, accent, muted, lineCol := ctx.Theme.Surface(), ctx.Theme.SurfaceAlt(), ctx.Theme.Border(), ctx.Theme.Accent(), ctx.Theme.Muted(), ctx.Theme.Line()

	for i, el := range m.elems {
		c := &cnodes[i]
		idAttr := EscText(el.id)
		if el.isBoundary {
			x, y := c.X-c.W/2, c.Y-c.H/2
			titleText := el.label
			if el.tech != "" {
				titleText += " [" + el.tech + "]"
			}
			fmt.Fprintf(&clusters, `<g class="pele-cluster pele-c4-boundary" data-id="%s"><rect %s rx="6" fill="%s" fill-opacity="0.45" stroke="%s" stroke-dasharray="5 3"/><text x="%s" y="%s" font-size="%s" font-weight="%s" fill="%s">%s</text></g>`,
				idAttr, RectBox(x, y, c.W, c.H), surfaceAlt, border,
				Num(x+12), Num(y+20), Num(small), ctx.Theme.HeadingWeight(), ctx.Theme.Fg(), EscText(titleText))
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
				Num(-rx), Num(-c.H/2+ry), Num(rx), Num(ry), Num(rx), Num(-c.H/2+ry), Num(c.H/2-ry), Num(rx), Num(ry), Num(-rx), Num(c.H/2-ry), fill, stroke,
				Num(-c.H/2+ry), Num(rx), Num(ry), fill, stroke)
		} else {
			shape = fmt.Sprintf(`<rect %s rx="6" fill="%s" stroke="%s" stroke-width="1.4"/>`, RectBox(-c.W/2, -c.H/2, c.W, c.H), fill, stroke)
		}
		yOff := -c.H/2 + 22.0
		if el.isPerson {
			shape += fmt.Sprintf(`<circle cx="0" cy="%s" r="9" fill="%s" stroke="%s" stroke-width="1.3"/>`, Num(-c.H/2+15), surfaceAlt, stroke)
			yOff = -c.H/2 + 38.0
		}
		lbl := LayoutLabel(el.label, false, ctx.Measurer, size, c.W-16, TextStyleBold, nil, nil)
		text := LabelSVG(&lbl, 0, yOff, fmt.Sprintf(` class="pele-label" font-weight="%s"`, ctx.Theme.BoldWeight()), ctx.Theme, ctx.Icons)
		subY := yOff + lbl.Height/2 + 12.0
		if el.tech != "" {
			text += fmt.Sprintf(`<text x="0" y="%s" font-size="%s" text-anchor="middle" fill="%s">[%s]</text>`, Num(subY), Num(tiny), muted, EscText(el.tech))
			subY += 14.0
		}
		if el.descr != "" {
			dLbl := LayoutLabel(el.descr, false, ctx.Measurer, tiny, c.W-18, TextStyleNone, nil, nil)
			text += LabelSVG(&dLbl, 0, subY+dLbl.Height/2-4, fmt.Sprintf(` font-size="%s" fill="%s"`, Num(tiny), muted), ctx.Theme, ctx.Icons)
		}
		fmt.Fprintf(&nodesOut, `<g class="pele-node pele-c4-node" data-id="%s" %s>%s%s</g>`, idAttr, TranslateAttr(c.X, c.Y), shape, text)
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
		path := RoutePath(ce.Route, "", MarkerTrim(stType), MarkerTrim("arrow_point"), nil, nil)
		marks := Marker(stType, path.SX, path.SY, path.SDX, path.SDY, lineCol, "none") +
			Marker("arrow_point", path.EX, path.EY, path.EDX, path.EDY, lineCol, "none")
		fmt.Fprintf(&edgesOut, `<g class="pele-edge pele-c4-rel" data-id="%s"><path d="%s" stroke-dasharray="4 3"/>%s</g>`, EscText(r.id), path.D, marks)
		if lbl.Width > 0 {
			labelsOut.WriteString(EdgeLabelSVG(r.id, lbl, ce.LabelX, ce.LabelY, "", ctx.Theme, ctx.Icons))
		}
	}

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))
	PushGroup(&content, "pele-clusters", clusters.String())
	AppendEdgeLayers(&content, "", edgesOut.String(), "", labelsOut.String(), &small, ctx.Theme)
	fmt.Fprintf(&content, `<g class="pele-nodes">%s</g>`, nodesOut.String())

	return ctx.Finish("c4", framed.Width, framed.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, content.String(), nil)
}

func registerDiag_block() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramBlock,
		Section: "block",
		ParseFn: parseBlockModel,
	})
}

type blkItem struct {
	id       string
	label    string
	shape    string // rect|round|circle|db|diamond|space|group
	span     int
	columns  int
	children []*blkItem
	styles   []string
	classes  []string
}

type blkEdge struct {
	id, from, to, label string
	dashed              bool
	startArrow          bool
	endArrow            bool
}

type blkModel struct {
	title     string
	accTitle  string
	accDescr  string
	columns   int
	root      []*blkItem
	byID      map[string]*blkItem
	edges     []blkEdge
	classDefs map[string][]string
}

func (m *blkModel) DiagramType() DiagramType { return DiagramBlock }

func (m *blkModel) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(m.byID))
	for id, it := range m.byID {
		if it.shape == "space" || it.shape == "group" {
			continue
		}
		nodes[id] = ModelNodeMeta{ID: id, Label: it.label}
	}
	edges := make([]ModelEdgeMeta, 0, len(m.edges))
	for _, e := range m.edges {
		edges = append(edges, ModelEdgeMeta{ID: e.id, FromID: e.from, ToID: e.to, Label: e.label})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *blkModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return drawBlock(m, ctx), nil
}

func blkParseNodeToken(tok string) (*blkItem, bool) {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return nil, false
	}
	span := 1
	// Trailing :N width span (outside brackets/quotes)
	if idx := blkLastTopColon(tok); idx > 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(tok[idx+1:])); err == nil && n > 0 {
			span = n
			tok = strings.TrimSpace(tok[:idx])
		}
	}
	if strings.EqualFold(tok, "space") {
		return &blkItem{shape: "space", span: span}, true
	}

	delims := [][3]string{
		{"((", "))", "circle"},
		{"[(", ")]", "db"},
		{"([", "])", "round"},
		{"[[", "]]", "rect"},
		{"[", "]", "rect"},
		{"(", ")", "round"},
		{"{", "}", "diamond"},
	}
	for _, d := range delims {
		openIdx := strings.Index(tok, d[0])
		if openIdx > 0 && strings.HasSuffix(tok, d[1]) {
			id := strings.TrimSpace(tok[:openIdx])
			inner := tok[openIdx+len(d[0]) : len(tok)-len(d[1])]
			lbl := strings.Trim(strings.TrimSpace(inner), `"`)
			if lbl == "" {
				lbl = id
			}
			return &blkItem{id: id, label: lbl, shape: d[2], span: span}, id != ""
		}
	}
	if strings.ContainsAny(tok, " \t") {
		return nil, false
	}
	return &blkItem{id: tok, label: tok, shape: "rect", span: span}, true
}

func blkLastTopColon(s string) int {
	depth, inQ := 0, false
	last := -1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			inQ = !inQ
		case '[', '(', '{':
			if !inQ {
				depth++
			}
		case ']', ')', '}':
			if !inQ && depth > 0 {
				depth--
			}
		case ':':
			if !inQ && depth == 0 {
				last = i
			}
		}
	}
	return last
}

func blkSplitTokens(line string) []string {
	var out []string
	var cur strings.Builder
	depth, inQ := 0, false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '"' {
			inQ = !inQ
			cur.WriteByte(ch)
			continue
		}
		if !inQ {
			switch ch {
			case '[', '(', '{':
				depth++
			case ']', ')', '}':
				if depth > 0 {
					depth--
				}
			case ' ', '\t':
				if depth == 0 {
					if cur.Len() > 0 {
						out = append(out, cur.String())
						cur.Reset()
					}
					continue
				}
			}
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

type blkParser struct {
	m     *blkModel
	stack []*blkItem
}

func (p *blkParser) appendItem(it *blkItem) {
	if len(p.stack) == 0 {
		p.m.root = append(p.m.root, it)
	} else {
		top := p.stack[len(p.stack)-1]
		top.children = append(top.children, it)
	}
	if it.id != "" {
		p.m.byID[it.id] = it
	}
}

func (p *blkParser) handleStyleStmt(kw string, line string, fields []string) bool {
	switch kw {
	case "style":
		if len(fields) >= 3 {
			id := fields[1]
			rest := strings.TrimSpace(line[strings.Index(line, id)+len(id):])
			if it, ok := p.m.byID[id]; ok {
				it.styles = append(it.styles, strings.Split(rest, ",")...)
			}
		}
		return true
	case "classdef":
		if len(fields) >= 3 {
			name := fields[1]
			rest := strings.TrimSpace(line[strings.Index(line, name)+len(name):])
			p.m.classDefs[name] = append(p.m.classDefs[name], strings.Split(rest, ",")...)
		}
		return true
	case "class":
		if len(fields) >= 3 {
			cls := fields[len(fields)-1]
			ids := strings.TrimSuffix(strings.TrimSpace(line[len(fields[0]):]), cls)
			for id := range strings.SplitSeq(ids, ",") {
				if it, ok := p.m.byID[strings.TrimSpace(id)]; ok {
					it.classes = append(it.classes, cls)
				}
			}
		}
		return true
	}
	return false
}

func blockGroupSpec(tok string) (id string, span int) {
	id = ""
	span = 1
	parts := strings.Split(tok, ":")
	if len(parts) >= 2 && parts[1] != "" {
		if n, err := strconv.Atoi(parts[1]); err == nil && n > 0 {
			span = n
		} else {
			id = parts[1]
		}
	}
	if len(parts) >= 3 {
		if n, err := strconv.Atoi(parts[2]); err == nil && n > 0 {
			span = n
		}
	}
	return id, span
}

func (p *blkParser) handleLine(line string) *PeleError {
	m := p.m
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
	switch kw {
	case "title":
		m.title = strings.TrimSpace(line[len(fields[0]):])
		return nil
	case "columns":
		if len(fields) >= 2 {
			n, err := strconv.Atoi(fields[1])
			if err != nil || n <= 0 {
				return NewPeleError(fmt.Sprintf("invalid block columns %q", fields[1]), ErrorSemantic).WithDiagramType(DiagramBlock)
			}
			if len(p.stack) == 0 {
				m.columns = n
			} else {
				p.stack[len(p.stack)-1].columns = n
			}
		}
		return nil
	case "end":
		if len(p.stack) > 0 {
			p.stack = p.stack[:len(p.stack)-1]
		}
		return nil
	}
	if p.handleStyleStmt(kw, line, fields) {
		return nil
	}
	if kw == "block" || strings.HasPrefix(kw, "block:") {
		id, span := blockGroupSpec(fields[0])
		if id == "" {
			id = fmt.Sprintf("block-%d", len(m.byID))
		}
		grp := &blkItem{id: id, label: id, shape: "group", span: span}
		p.appendItem(grp)
		p.stack = append(p.stack, grp)
		return nil
	}
	if e, ok := blkTryParseEdge(m, line); ok {
		m.edges = append(m.edges, e)
		return nil
	}
	for _, tok := range blkSplitTokens(line) {
		if it, ok := blkParseNodeToken(tok); ok {
			p.appendItem(it)
		}
	}
	return nil
}

func parseBlockModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &blkModel{
		title:     ctx.Title,
		byID:      map[string]*blkItem{},
		classDefs: map[string][]string{},
	}
	p := &blkParser{m: m}
	started := false

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "block-beta") || low == "block" {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramBlock, src, 0, "Expected block header", false, ctx.Origin)
		}
		if err := p.handleLine(line); err != nil {
			return nil, err
		}
	}
	if !started {
		return nil, SyntaxError(DiagramBlock, src, 0, "Expected block header", false, ctx.Origin)
	}
	return m, nil
}

func blkTryParseEdge(m *blkModel, line string) (blkEdge, bool) {
	arrows := []struct {
		tok        string
		dashed     bool
		start, end bool
	}{
		{"<-->", false, true, true},
		{"-.->", true, false, true},
		{"-->", false, false, true},
		{"==>", false, false, true},
		{"<--", false, true, false},
		{"---", false, false, false},
	}
	for _, a := range arrows {
		lhs, rhs, ok := strings.Cut(line, a.tok)
		if !ok {
			continue
		}
		from := strings.TrimSpace(lhs)
		to := strings.TrimSpace(rhs)
		label := ""
		if strings.HasPrefix(to, "|") {
			if end := strings.Index(to[1:], "|"); end >= 0 {
				label = strings.TrimSpace(to[1 : 1+end])
				to = strings.TrimSpace(to[2+end:])
			}
		}
		if from == "" || to == "" {
			continue
		}
		if _, exists := m.byID[from]; !exists {
			continue
		}
		if _, exists := m.byID[to]; !exists {
			continue
		}
		return blkEdge{
			id:   fmt.Sprintf("L-%s-%s-%d", from, to, len(m.edges)),
			from: from, to: to, label: label,
			dashed: a.dashed, startArrow: a.start, endArrow: a.end,
		}, true
	}
	return blkEdge{}, false
}

type blkRect struct{ x, y, w, h float64 }

func blkLayoutItems(items []*blkItem, cols int, ox, oy, cellW, cellH, gap float64, boxes map[*blkItem]blkRect) (float64, float64) {
	if cols <= 0 {
		cols = max(len(items), 1)
	}
	col, row := 0, 0
	maxColUsed := 1
	rowY := oy
	var rowItems []*blkItem

	flushRow := func() {
		if len(rowItems) == 0 {
			return
		}
		// Compute max height in this row
		rowH := cellH
		curCol := 0
		for _, it := range rowItems {
			sp := min(max(it.span, 1), cols)
			if it.shape == "group" {
				subCols := it.columns
				if subCols <= 0 {
					subCols = max(len(it.children), 1)
				}
				innerW := float64(sp)*cellW + float64(sp-1)*gap - 24.0
				subCellW := math.Max(70.0, (innerW-float64(subCols-1)*gap)/float64(subCols))
				_, subH := blkLayoutItems(it.children, subCols, ox+float64(curCol)*(cellW+gap)+12.0, rowY+12.0, subCellW, cellH, gap, boxes)
				rowH = math.Max(rowH, subH+24.0)
			}
			curCol += sp
		}
		curCol = 0
		for _, it := range rowItems {
			sp := min(max(it.span, 1), cols)
			x := ox + float64(curCol)*(cellW+gap)
			w := float64(sp)*cellW + float64(sp-1)*gap
			boxes[it] = blkRect{x: x, y: rowY, w: w, h: rowH}
			curCol += sp
		}
		maxColUsed = max(maxColUsed, curCol)
		rowY += rowH + gap
		row++
		rowItems = nil
	}

	for _, it := range items {
		sp := min(max(it.span, 1), cols)
		if col+sp > cols && col > 0 {
			flushRow()
			col = 0
		}
		rowItems = append(rowItems, it)
		col += sp
		if col >= cols {
			flushRow()
			col = 0
		}
	}
	flushRow()

	usedW := float64(maxColUsed)*cellW + float64(maxColUsed-1)*gap
	usedH := math.Max(cellH, rowY-oy-gap)
	return usedW, usedH
}

func drawBlock(m *blkModel, ctx *RenderContext) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	pad := spOptFloat(ctx.Options.Padding, 16.0)
	cellW, cellH, gap := 132.0, 48.0, 18.0
	for _, it := range m.byID {
		if it.shape != "group" && it.shape != "space" {
			cellW = math.Max(cellW, ctx.Measurer.Width(it.label, size, TextStyleNone)+32.0)
		}
	}

	titleLbl := TitleLabel(m.title, ctx.Measurer, size, TitleRoom(ctx.Options))
	topY := pad
	if titleLbl.Height > 0 {
		topY += titleLbl.Height + 12.0
	}

	boxes := map[*blkItem]blkRect{}
	cols := m.columns
	if cols <= 0 {
		cols = max(len(m.root), 1)
	}
	usedW, usedH := blkLayoutItems(m.root, cols, pad, topY, cellW, cellH, gap, boxes)
	totalW := math.Ceil(math.Max(usedW+2*pad, titleLbl.Width+2*pad))
	totalH := math.Ceil(topY + usedH + pad)

	var groupsOut, nodesOut, edgesOut strings.Builder
	surface, surfaceAlt, border, lineCol := ctx.Theme.Surface(), ctx.Theme.SurfaceAlt(), ctx.Theme.Border(), ctx.Theme.Line()

	var emitItem func(it *blkItem)
	emitItem = func(it *blkItem) {
		r, ok := boxes[it]
		if !ok || it.shape == "space" {
			return
		}
		var rawStyles []string
		for _, c := range it.classes {
			rawStyles = append(rawStyles, m.classDefs[c]...)
		}
		rawStyles = append(rawStyles, it.styles...)
		st := ResolveStyle(rawStyles)
		color := InkFill(st.Shape, st.Text, ctx.Theme, "")
		cx, cy := r.x+r.w/2, r.y+r.h/2

		if it.shape == "group" {
			fmt.Fprintf(&groupsOut, `<g class="pele-cluster pele-block-group" data-id="%s"><rect %s rx="6" fill="%s" stroke="%s" stroke-dasharray="4 3"%s/></g>`,
				EscText(it.id), RectBox(r.x, r.y, r.w, r.h), surfaceAlt, border, st.Shape)
			for _, ch := range it.children {
				emitItem(ch)
			}
			return
		}

		shapeAttr := fmt.Sprintf(` fill="%s" stroke="%s"`, surface, border) + st.Shape
		var shapeSVG string
		switch it.shape {
		case "circle":
			shapeSVG = fmt.Sprintf(`<ellipse cx="0" cy="0" rx="%s" ry="%s"%s/>`, Num(r.w/2), Num(r.h/2), shapeAttr)
		case "db":
			rx, ry := r.w/2, math.Min(10.0, r.h*0.22)
			shapeSVG = fmt.Sprintf(`<path d="M%s,%sA%s,%s 0 0,0 %s,%sV%sA%s,%s 0 0,0 %s,%sZ" %s/><ellipse cx="0" cy="%s" rx="%s" ry="%s"%s/>`,
				Num(-rx), Num(-r.h/2+ry), Num(rx), Num(ry), Num(rx), Num(-r.h/2+ry), Num(r.h/2-ry), Num(rx), Num(ry), Num(-rx), Num(r.h/2-ry), shapeAttr,
				Num(-r.h/2+ry), Num(rx), Num(ry), shapeAttr)
		case "diamond":
			shapeSVG = fmt.Sprintf(`<polygon points="0,%s %s,0 0,%s %s,0"%s/>`, Num(-r.h/2), Num(r.w/2), Num(r.h/2), Num(-r.w/2), shapeAttr)
		case "round":
			shapeSVG = fmt.Sprintf(`<rect %s rx="%s"%s/>`, RectBox(-r.w/2, -r.h/2, r.w, r.h), Num(r.h/2), shapeAttr)
		default:
			shapeSVG = fmt.Sprintf(`<rect %s rx="4"%s/>`, RectBox(-r.w/2, -r.h/2, r.w, r.h), shapeAttr)
		}
		lbl := LayoutLabel(it.label, false, ctx.Measurer, size, r.w-12, TextStyleNone, nil, nil)
		fmt.Fprintf(&nodesOut, `<g class="pele-node pele-block" data-id="%s" %s>%s%s</g>`,
			EscText(it.id), TranslateAttr(cx, cy), shapeSVG,
			LabelSVG(&lbl, 0, 0, ` class="pele-label"`+color+st.Text, ctx.Theme, ctx.Icons))
	}
	for _, it := range m.root {
		emitItem(it)
	}

	for _, e := range m.edges {
		a, ok1 := boxes[m.byID[e.from]]
		b, ok2 := boxes[m.byID[e.to]]
		if !ok1 || !ok2 {
			continue
		}
		ax, ay := a.x+a.w/2, a.y+a.h/2
		bx, by := b.x+b.w/2, b.y+b.h/2
		dx, dy := bx-ax, by-ay
		sx, sy, ex, ey := ax, ay, bx, by
		if math.Abs(dx) >= math.Abs(dy) {
			if dx >= 0 {
				sx, ex = a.x+a.w, b.x
			} else {
				sx, ex = a.x, b.x+b.w
			}
		} else {
			if dy >= 0 {
				sy, ey = a.y+a.h, b.y
			} else {
				sy, ey = a.y, b.y+b.h
			}
		}
		dist := math.Hypot(ex-sx, ey-sy)
		if dist < 1 {
			dist = 1
		}
		ux, uy := (ex-sx)/dist, (ey-sy)/dist
		dash := ""
		if e.dashed {
			dash = ` stroke-dasharray="5 4"`
		}
		marks := ""
		if e.startArrow {
			marks += Marker("arrow_point", sx, sy, -ux, -uy, lineCol, "none")
		}
		if e.endArrow {
			marks += Marker("arrow_point", ex, ey, ux, uy, lineCol, "none")
		}
		fmt.Fprintf(&edgesOut, `<g class="pele-edge" data-id="%s"><path d="M%s,%sL%s,%s" fill="none" stroke="%s"%s/>%s</g>`,
			EscText(e.id), Num(sx), Num(sy), Num(ex), Num(ey), lineCol, dash, marks)
	}

	var content strings.Builder
	if titleLbl.Height > 0 {
		content.WriteString(TitleSVG(&titleLbl, totalW/2, pad+titleLbl.Height/2, ctx.Theme, ctx.Icons))
	}
	PushGroup(&content, "pele-clusters", groupsOut.String())
	PushGroup(&content, "pele-edges", edgesOut.String())
	PushGroup(&content, "pele-nodes", nodesOut.String())

	return ctx.Finish("block", totalW, totalH, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, content.String(), nil)
}
