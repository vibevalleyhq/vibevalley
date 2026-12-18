package pele

import (
	"fmt"
	"strconv"
	"strings"
)

func registerDiag_mindmap() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramMindmap,
		Section: "mindmap",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseMindmapModel(src, ctx)
		},
	})
}

type mmNode struct {
	label    string
	shape    string // circle | rounded | rect | hex | plain
	children []*mmNode
	w, h     float64
	subH     float64
	x, y     float64
	branch   int
}

type mindmapModel struct {
	title, accTitle, accDescr string
	root                      *mmNode
}

func (m *mindmapModel) DiagramType() DiagramType { return DiagramMindmap }

func mmParseLabelShape(raw string) (label, shape string) {
	s := strings.TrimSpace(raw)
	pairs := [][3]string{
		{"((", "))", "circle"},
		{"{{", "}}", "hex"},
		{"(", ")", "rounded"},
		{"[", "]", "rect"},
		{")", "(", "rounded"},
	}
	for _, p := range pairs {
		if idx := strings.Index(s, p[0]); idx >= 0 {
			if end := strings.LastIndex(s, p[1]); end > idx+len(p[0])-1 {
				inner := strings.TrimSpace(s[idx+len(p[0]) : end])
				return strings.Trim(inner, `"`), p[2]
			}
		}
	}
	return strings.Trim(s, `"`), "plain"
}

func parseMindmapModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &mindmapModel{title: ctx.Title}
	started := false
	type stackEntry struct {
		indent int
		node   *mmNode
	}
	var stack []stackEntry

	for rawLine := range strings.SplitSeq(src, "\n") {
		tr := strings.TrimSpace(rawLine)
		if tr == "" || strings.HasPrefix(tr, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(tr), "mindmap") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramMindmap, src, 0, "Expected mindmap header", false, ctx.Origin)
		}
		if strings.HasPrefix(tr, "accTitle") {
			if v := AccTitleValue(tr); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(tr, "accDescr") {
			if v := AccDescrValue(tr); v != "" {
				m.accDescr = v
			}
			continue
		}
		if strings.HasPrefix(tr, "::icon(") || strings.HasPrefix(tr, ":::") {
			continue
		}

		indent := 0
		for _, r := range rawLine {
			if r == ' ' {
				indent++
			} else if r == '\t' {
				indent += 4
			} else {
				break
			}
		}
		lbl, shp := mmParseLabelShape(tr)
		node := &mmNode{label: lbl, shape: shp}

		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			if m.root == nil {
				m.root = node
			} else {
				m.root.children = append(m.root.children, node)
			}
		} else {
			parent := stack[len(stack)-1].node
			parent.children = append(parent.children, node)
		}
		stack = append(stack, stackEntry{indent: indent, node: node})
	}
	if !started {
		return nil, SyntaxError(DiagramMindmap, src, 0, "Expected mindmap header", false, ctx.Origin)
	}
	return m, nil
}

func (m *mindmapModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.5)
	pad := spOptFloat(ctx.Options.Padding, 22.0)

	if m.root == nil {
		return ctx.Finish("mindmap", 200, 100, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
	}

	const hGap = 44.0
	const vGap = 14.0

	var measure func(n *mmNode, depth, branch int)
	measure = func(n *mmNode, depth, branch int) {
		n.branch = branch
		fs := size
		if depth == 0 {
			fs = size * 1.15
		}
		tw := ctx.Measurer.Width(n.label, fs, TextStyleBold)
		n.w = max(72.0, tw+28.0)
		n.h = max(32.0, fs*2.1)
		if n.shape == "circle" {
			d := max(n.w, 64.0)
			n.w, n.h = d, d
		}
		if len(n.children) == 0 {
			n.subH = n.h
			return
		}
		sum := 0.0
		for i, ch := range n.children {
			b := branch
			if depth == 0 {
				b = i
			}
			measure(ch, depth+1, b)
			if i > 0 {
				sum += vGap
			}
			sum += ch.subH
		}
		n.subH = max(n.h, sum)
	}
	measure(m.root, 0, 0)

	// Split root's direct children evenly between right and left sides
	var rightKids, leftKids []*mmNode
	for i, ch := range m.root.children {
		if i%2 == 0 {
			rightKids = append(rightKids, ch)
		} else {
			leftKids = append(leftKids, ch)
		}
	}

	subTreeH := func(list []*mmNode) float64 {
		sum := 0.0
		for i, ch := range list {
			if i > 0 {
				sum += vGap
			}
			sum += ch.subH
		}
		return sum
	}
	var placeSub func(list []*mmNode, parentX, centerY float64, dir float64)
	placeSub = func(list []*mmNode, parentX, centerY float64, dir float64) {
		tot := subTreeH(list)
		y := centerY - tot/2.0
		for _, ch := range list {
			ch.y = y + ch.subH/2.0
			ch.x = parentX + dir*(hGap+ch.w/2.0)
			if len(ch.children) > 0 {
				placeSub(ch.children, ch.x+dir*(ch.w/2.0), ch.y, dir)
			}
			y += ch.subH + vGap
		}
	}

	m.root.x, m.root.y = 0, 0
	placeSub(rightKids, m.root.w/2.0, 0, 1.0)
	placeSub(leftKids, -m.root.w/2.0, 0, -1.0)

	// Normalize bounds
	minX, minY, maxX, maxY := -m.root.w/2, -m.root.h/2, m.root.w/2, m.root.h/2
	var bounds func(n *mmNode)
	bounds = func(n *mmNode) {
		minX = min(minX, n.x-n.w/2)
		maxX = max(maxX, n.x+n.w/2)
		minY = min(minY, n.y-n.h/2)
		maxY = max(maxY, n.y+n.h/2)
		for _, ch := range n.children {
			bounds(ch)
		}
	}
	bounds(m.root)

	dx, dy := pad-minX, pad-minY
	var shift func(n *mmNode)
	shift = func(n *mmNode) {
		n.x += dx
		n.y += dy
		for _, ch := range n.children {
			shift(ch)
		}
	}
	shift(m.root)

	var edgesOut, nodesOut strings.Builder
	var draw func(n *mmNode, depth int)
	draw = func(n *mmNode, depth int) {
		for _, ch := range n.children {
			col := ctx.Theme.SeriesColor(ch.branch, ctx.Palette)
			sx, ex := n.x, ch.x
			if ch.x > n.x {
				sx += n.w / 2.0
				ex -= ch.w / 2.0
			} else {
				sx -= n.w / 2.0
				ex += ch.w / 2.0
			}
			mx := (sx + ex) / 2.0
			edgesOut.WriteString(fmt.Sprintf(`<path d="M %s %s C %s %s, %s %s, %s %s" fill="none" stroke="%s" stroke-width="2"/>`,
				Num(sx), Num(n.y), Num(mx), Num(n.y), Num(mx), Num(ch.y), Num(ex), Num(ch.y), col))
			draw(ch, depth+1)
		}

		col := ctx.Theme.Accent()
		if depth > 0 {
			col = ctx.Theme.SeriesColor(n.branch, ctx.Palette)
		}
		op := "0.22"
		if depth == 0 {
			op = "0.32"
		}
		nodesOut.WriteString(`<g class="pele-mindmap-node">`)
		switch n.shape {
		case "circle":
			nodesOut.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="%s" fill="%s" fill-opacity="%s" stroke="%s" stroke-width="2"/>`,
				Num(n.x), Num(n.y), Num(n.w/2.0), col, op, col))
		case "rect":
			nodesOut.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="2" fill="%s" fill-opacity="%s" stroke="%s" stroke-width="1.6"/>`,
				Num(n.x-n.w/2), Num(n.y-n.h/2), Num(n.w), Num(n.h), col, op, col))
		default:
			nodesOut.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="12" fill="%s" fill-opacity="%s" stroke="%s" stroke-width="1.6"/>`,
				Num(n.x-n.w/2), Num(n.y-n.h/2), Num(n.w), Num(n.h), col, op, col))
		}
		weight := ""
		if depth <= 1 {
			weight = ` font-weight="700"`
		}
		nodesOut.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s"%s fill="%s">%s</text></g>`,
			Num(n.x), Num(n.y), Num(size), weight, ctx.Theme.Fg(), EscText(n.label)))
	}
	draw(m.root, 0)

	totalW := (maxX - minX) + pad*2
	totalH := (maxY - minY) + pad*2
	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, edgesOut.String()+nodesOut.String(), ctx.Theme)
	return ctx.Finish("mindmap", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_treeview() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramTreeView,
		Section: "treeView",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseTreeViewModel(src, ctx)
		},
	})
}

type tvNode struct {
	name      string
	isFolder  bool
	icon      string
	comment   string
	classes   []string
	depth     int
	children  []*tvNode
	parentIdx int
}

type treeViewModel struct {
	title, accTitle, accDescr string
	roots                     []*tvNode
	showIcons                 bool
}

func (m *treeViewModel) DiagramType() DiagramType { return DiagramTreeView }

func tvParseLine(raw string) (depth int, boxMode bool, rest string) {
	// Detect Unicode box-drawing connectors (`├──`, `└──`, `│`)
	if strings.ContainsAny(raw, "├└│─") {
		boxMode = true
		// Measure prefix columns up to connector end
		cols := 0
		runes := []rune(raw)
		i := 0
		for i < len(runes) {
			r := runes[i]
			switch r {
			case ' ', '\t', '│', '├', '└', '─', '|':
				if r == '\t' {
					cols += 4
				} else {
					cols++
				}
				i++
			default:
				goto doneBox
			}
		}
	doneBox:
		depth = max(1, (cols+1)/4)
		return depth, true, strings.TrimSpace(string(runes[i:]))
	}
	// Indentation mode
	spaces := 0
	for _, r := range raw {
		if r == ' ' {
			spaces++
		} else if r == '\t' {
			spaces += 4
		} else {
			break
		}
	}
	return spaces, false, strings.TrimSpace(raw)
}

func parseTreeViewModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &treeViewModel{
		title:     ctx.Title,
		showIcons: true,
	}
	if sec := ctx.Config.Section("treeView"); sec != nil {
		if v, ok := sec.Get("showIcons"); ok {
			if b, ok := v.AsBool(); ok {
				m.showIcons = b
			}
		}
	}

	type stackEntry struct {
		indent int
		node   *tvNode
	}
	var stack []stackEntry
	started := false

	for rawLine := range strings.SplitSeq(src, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "%%") {
			continue
		}
		if !started {
			low := strings.ToLower(trimmed)
			if strings.HasPrefix(low, "treeview") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramTreeView, src, 0, "Expected treeView header", false, ctx.Origin)
		}
		if strings.HasPrefix(trimmed, "accTitle") {
			if v := AccTitleValue(trimmed); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(trimmed, "accDescr") {
			if v := AccDescrValue(trimmed); v != "" {
				m.accDescr = v
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "title ") {
			m.title = strings.Trim(strings.TrimSpace(trimmed[len("title "):]), `"`)
			continue
		}

		indent, boxMode, body := tvParseLine(rawLine)
		if body == "" {
			continue
		}

		node := &tvNode{parentIdx: -1}
		// Extract inline `## comment`
		if before, after, ok := strings.Cut(body, "##"); ok {
			body = strings.TrimSpace(before)
			node.comment = strings.TrimSpace(after)
		}
		// Extract `::: className`
		if before, after, ok := strings.Cut(body, ":::"); ok {
			body = strings.TrimSpace(before)
			for cls := range strings.FieldsSeq(after) {
				node.classes = append(node.classes, cls)
			}
		}
		// Extract `icon(name)`
		if idx := strings.Index(body, "icon("); idx >= 0 {
			if end := strings.Index(body[idx:], ")"); end > 5 {
				node.icon = strings.TrimSpace(body[idx+5 : idx+end])
				body = strings.TrimSpace(body[:idx] + body[idx+end+1:])
			}
		}
		node.name = strings.Trim(strings.TrimSpace(body), `"`)
		if strings.HasSuffix(node.name, "/") {
			node.isFolder = true
		}

		// Attach to parent using indentation / box depth stack
		key := indent
		if boxMode {
			key = indent * 100
		}
		for len(stack) > 0 && stack[len(stack)-1].indent >= key {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			node.depth = 0
			m.roots = append(m.roots, node)
		} else {
			parent := stack[len(stack)-1].node
			parent.isFolder = true
			node.depth = parent.depth + 1
			parent.children = append(parent.children, node)
		}
		stack = append(stack, stackEntry{indent: key, node: node})
	}
	if !started {
		return nil, SyntaxError(DiagramTreeView, src, 0, "Expected treeView header", false, ctx.Origin)
	}
	return m, nil
}

func (m *treeViewModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.5)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 16.0)
	indentStep := 22.0
	rowH := size*1.75 + 6.0

	type flatRow struct {
		node   *tvNode
		row    int
		parent int
		x, y   float64
		nameW  float64
		commW  float64
	}
	var rows []flatRow
	var walk func(n *tvNode, parentRow int)
	walk = func(n *tvNode, parentRow int) {
		idx := len(rows)
		rows = append(rows, flatRow{node: n, row: idx, parent: parentRow})
		for _, ch := range n.children {
			walk(ch, idx)
		}
	}
	for _, r := range m.roots {
		walk(r, -1)
	}

	iconW := 0.0
	if m.showIcons {
		iconW = 18.0
	}

	maxX := 220.0
	for i := range rows {
		r := &rows[i]
		r.x = pad + float64(r.node.depth)*indentStep
		r.y = pad + float64(i)*rowH + rowH/2.0
		r.nameW = ctx.Measurer.Width(r.node.name, size, TextStyleNone)
		right := r.x + iconW + r.nameW + 16.0
		if r.node.comment != "" {
			r.commW = ctx.Measurer.Width(r.node.comment, small, TextStyleNone)
			right += 20.0 + r.commW
		}
		if right > maxX {
			maxX = right
		}
	}

	totalW := maxX + pad
	totalH := pad*2 + float64(max(1, len(rows)))*rowH

	var out strings.Builder
	// Connector lines (L-shaped elbows from parent to each child)
	out.WriteString(fmt.Sprintf(`<g class="pele-tree-lines" fill="none" stroke="%s" stroke-width="1.2">`, ctx.Theme.Border()))
	for i := range rows {
		r := &rows[i]
		if r.parent < 0 {
			continue
		}
		p := &rows[r.parent]
		vx := p.x + 6.0
		out.WriteString(fmt.Sprintf(`<path d="M %s %s V %s H %s"/>`,
			Num(vx), Num(p.y+rowH*0.35), Num(r.y), Num(r.x-4.0)))
	}
	out.WriteString(`</g>`)

	// Nodes
	out.WriteString(`<g class="pele-tree-nodes">`)
	for i := range rows {
		r := &rows[i]
		highlighted := false
		var clsAttr strings.Builder
		clsAttr.WriteString("pele-tree-node")
		for _, c := range r.node.classes {
			clsAttr.WriteString(" pele-tree-" + EscText(c))
			if strings.EqualFold(c, "highlight") {
				highlighted = true
			}
		}
		out.WriteString(fmt.Sprintf(`<g class="%s">`, clsAttr.String()))
		if highlighted {
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="4" fill="%s" fill-opacity="0.16" stroke="%s" stroke-width="1"/>`,
				Num(r.x-4), Num(r.y-rowH*0.42), Num(iconW+r.nameW+12), Num(rowH*0.84), ctx.Theme.Accent(), ctx.Theme.Accent()))
		}
		tx := r.x
		if m.showIcons {
			if r.node.isFolder && r.node.icon != "file" {
				out.WriteString(fmt.Sprintf(`<path d="M %s %s h 5 l 2 2 h 5 v 7 h -12 z" fill="%s" fill-opacity="0.35" stroke="%s" stroke-width="1.1"/>`,
					Num(tx), Num(r.y-5), ctx.Theme.Accent(), ctx.Theme.Accent()))
			} else {
				out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="9" height="11" rx="1.5" fill="%s" stroke="%s" stroke-width="1.1"/>`,
					Num(tx+1), Num(r.y-5.5), ctx.Theme.Surface(), ctx.Theme.Muted()))
			}
			tx += iconW
		}
		weight := ""
		if r.node.isFolder {
			weight = ` font-weight="600"`
		}
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s"%s fill="%s" dominant-baseline="central">%s</text>`,
			Num(tx), Num(r.y), Num(size), weight, ctx.Theme.Fg(), EscText(r.node.name)))
		if r.node.comment != "" {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s" dominant-baseline="central">%s</text>`,
				Num(tx+r.nameW+16), Num(r.y), Num(small), ctx.Theme.Muted(), EscText(r.node.comment)))
		}
		out.WriteString(`</g>`)
	}
	out.WriteString(`</g>`)

	titled := WithTitle(m.title, ctx.Measurer, size*1.1, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("treeView", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_treemap() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramTreemap,
		Section: "treemap",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseTreemapModel(src, ctx)
		},
	})
}

type tmNode struct {
	name     string
	value    float64
	children []*tmNode
}

func (n *tmNode) total() float64 {
	if len(n.children) == 0 {
		if n.value > 0 {
			return n.value
		}
		return 1.0
	}
	sum := 0.0
	for _, ch := range n.children {
		sum += ch.total()
	}
	return sum
}

type treemapModel struct {
	title, accTitle, accDescr string
	roots                     []*tmNode
}

func (m *treemapModel) DiagramType() DiagramType { return DiagramTreemap }

func parseTreemapModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &treemapModel{title: ctx.Title}
	started := false
	type entry struct {
		indent int
		node   *tmNode
	}
	var stack []entry

	for rawLine := range strings.SplitSeq(src, "\n") {
		tr := strings.TrimSpace(rawLine)
		if tr == "" || strings.HasPrefix(tr, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(tr), "treemap") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramTreemap, src, 0, "Expected treemap header", false, ctx.Origin)
		}
		if strings.HasPrefix(tr, "accTitle") {
			if v := AccTitleValue(tr); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(tr, "accDescr") {
			if v := AccDescrValue(tr); v != "" {
				m.accDescr = v
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(tr), "title ") {
			m.title = strings.Trim(strings.TrimSpace(tr[len("title "):]), `"`)
			continue
		}
		if strings.HasPrefix(strings.ToLower(tr), "classdef ") {
			continue
		}

		// Strip inline `:::class`
		if before, _, hasCls := strings.Cut(tr, ":::"); hasCls {
			tr = strings.TrimSpace(before)
		}
		indent := 0
		for _, r := range rawLine {
			if r == ' ' {
				indent++
			} else if r == '\t' {
				indent += 4
			} else {
				break
			}
		}

		name := tr
		val := 0.0
		if l, r, ok := strings.Cut(tr, ":"); ok {
			if v, err := strconv.ParseFloat(strings.TrimSpace(r), 64); err == nil {
				name, val = strings.TrimSpace(l), v
			}
		}
		node := &tmNode{name: strings.Trim(name, `"'`), value: val}

		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			m.roots = append(m.roots, node)
		} else {
			parent := stack[len(stack)-1].node
			parent.children = append(parent.children, node)
		}
		stack = append(stack, entry{indent: indent, node: node})
	}
	if !started {
		return nil, SyntaxError(DiagramTreemap, src, 0, "Expected treemap header", false, ctx.Origin)
	}
	return m, nil
}

func (m *treemapModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 16.0)

	plotW, plotH := 560.0, 340.0
	var out strings.Builder

	// Recursive slice-and-dice layout alternating along longer dimension
	var drawList func(nodes []*tmNode, x, y, w, h float64, depth, colorSeed int)
	drawList = func(nodes []*tmNode, x, y, w, h float64, depth, colorSeed int) {
		if len(nodes) == 0 || w <= 2 || h <= 2 {
			return
		}
		total := 0.0
		for _, n := range nodes {
			total += n.total()
		}
		if total <= 0 {
			return
		}
		horiz := w >= h
		pos := 0.0
		for i, n := range nodes {
			frac := n.total() / total
			cIdx := colorSeed
			if depth == 0 {
				cIdx = i
			}
			col := ctx.Theme.SeriesColor(cIdx, ctx.Palette)
			var nx, ny, nw, nh float64
			if horiz {
				nx, ny, nw, nh = x+pos, y, w*frac, h
				pos += nw
			} else {
				nx, ny, nw, nh = x, y+pos, w, h*frac
				pos += nh
			}
			const inset = 2.0
			rx, ry, rw, rh := nx+inset, ny+inset, max(1.0, nw-inset*2), max(1.0, nh-inset*2)

			if len(n.children) > 0 {
				const hdrH = 22.0
				out.WriteString(fmt.Sprintf(`<g class="pele-treemap-section"><rect x="%s" y="%s" width="%s" height="%s" rx="4" fill="%s" fill-opacity="0.16" stroke="%s" stroke-width="1.2"/>`,
					Num(rx), Num(ry), Num(rw), Num(rh), col, ctx.Theme.Border()))
				if rw > 28 && rh > 18 {
					out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="700" fill="%s">%s</text>`,
						Num(rx+6), Num(ry+15), Num(small), ctx.Theme.Fg(), EscText(n.name)))
				}
				if rh > hdrH+6 {
					drawList(n.children, rx+2, ry+hdrH, rw-4, rh-hdrH-2, depth+1, cIdx)
				}
				out.WriteString(`</g>`)
			} else {
				out.WriteString(fmt.Sprintf(`<g class="pele-treemap-leaf"><rect x="%s" y="%s" width="%s" height="%s" rx="3" fill="%s" fill-opacity="0.34" stroke="%s" stroke-width="1"/>`,
					Num(rx), Num(ry), Num(rw), Num(rh), col, ctx.Theme.Border()))
				if rw > 24 && rh > 20 {
					out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%s</text>`,
						Num(rx+rw/2.0), Num(ry+rh/2.0-6), Num(small), ctx.Theme.Fg(), EscText(n.name)))
					if n.value > 0 && rh > 34 {
						out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
							Num(rx+rw/2.0), Num(ry+rh/2.0+10), Num(small*0.88), ctx.Theme.Muted(), Num(n.value)))
					}
				}
				out.WriteString(`</g>`)
			}
		}
	}

	drawList(m.roots, pad, pad, plotW, plotH, 0, 0)

	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, plotW+pad*2, plotH+pad*2, out.String(), ctx.Theme)
	return ctx.Finish("treemap", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_ishikawa() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramIshikawa,
		Section: "ishikawa",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseIshikawaModel(src, ctx)
		},
	})
}

type ishiNode struct {
	label    string
	children []*ishiNode
}

type ishikawaModel struct {
	title, accTitle, accDescr string
	root                      *ishiNode
}

func (m *ishikawaModel) DiagramType() DiagramType { return DiagramIshikawa }

func parseIshikawaModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &ishikawaModel{title: ctx.Title}
	started := false
	type stackEntry struct {
		indent int
		node   *ishiNode
	}
	var stack []stackEntry

	for rawLine := range strings.SplitSeq(src, "\n") {
		tr := strings.TrimSpace(rawLine)
		if tr == "" || strings.HasPrefix(tr, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(tr), "ishikawa") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramIshikawa, src, 0, "Expected ishikawa header", false, ctx.Origin)
		}
		if strings.HasPrefix(tr, "accTitle") {
			if v := AccTitleValue(tr); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(tr, "accDescr") {
			if v := AccDescrValue(tr); v != "" {
				m.accDescr = v
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(tr), "title ") {
			m.title = strings.Trim(strings.TrimSpace(tr[len("title "):]), `"`)
			continue
		}

		indent := 0
		for _, r := range rawLine {
			if r == ' ' {
				indent++
			} else if r == '\t' {
				indent += 4
			} else {
				break
			}
		}
		node := &ishiNode{label: strings.Trim(tr, `"'`)}
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			if m.root == nil {
				m.root = node
			} else {
				m.root.children = append(m.root.children, node)
			}
		} else {
			parent := stack[len(stack)-1].node
			parent.children = append(parent.children, node)
		}
		stack = append(stack, stackEntry{indent: indent, node: node})
	}
	if !started {
		return nil, SyntaxError(DiagramIshikawa, src, 0, "Expected ishikawa header", false, ctx.Origin)
	}
	return m, nil
}

func (m *ishikawaModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	if m.root == nil {
		return ctx.Finish("ishikawa", 200, 100, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
	}

	cats := m.root.children
	nCols := max(1, (len(cats)+1)/2)

	// Flatten leaves per category to size bone heights cleanly
	var countLines func(n *ishiNode) int
	countLines = func(n *ishiNode) int {
		tot := 1
		for _, ch := range n.children {
			tot += countLines(ch)
		}
		return tot
	}
	maxRibs := 2
	for _, c := range cats {
		sum := 0
		for _, ch := range c.children {
			sum += countLines(ch)
		}
		maxRibs = max(maxRibs, sum)
	}

	colW := 185.0
	boneH := max(110.0, float64(maxRibs)*24.0+36.0)
	headW := max(110.0, ctx.Measurer.Width(m.root.label, size, TextStyleBold)+28.0)
	spineStart := pad + 24.0
	spineEnd := spineStart + float64(nCols)*colW + 44.0
	spineY := pad + boneH + 28.0

	var out strings.Builder
	// Main horizontal spine + arrowhead into effect head
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="2.5"/>%s`,
		Num(spineStart), Num(spineY), Num(spineEnd), Num(spineY), ctx.Theme.Line(),
		Marker("arrow", spineEnd, spineY, 1, 0, ctx.Theme.Line(), ctx.Theme.Bg())))

	// Effect (head) box
	out.WriteString(fmt.Sprintf(`<g class="pele-ishikawa-head"><rect x="%s" y="%s" width="%s" height="44" rx="8" fill="%s" fill-opacity="0.22" stroke="%s" stroke-width="2"/>`,
		Num(spineEnd+4), Num(spineY-22), Num(headW), ctx.Theme.Accent(), ctx.Theme.Accent()))
	out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text></g>`,
		Num(spineEnd+4+headW/2.0), Num(spineY), Num(size), ctx.Theme.Fg(), EscText(m.root.label)))

	// Category diagonal bones alternating top / bottom
	for i, cat := range cats {
		col := ctx.Theme.SeriesColor(i, ctx.Palette)
		top := i%2 == 0
		colIdx := i / 2
		joinX := spineStart + float64(colIdx+1)*colW
		slant := 46.0
		dir := -1.0
		if !top {
			dir = 1.0
		}
		tipX := joinX - slant
		tipY := spineY + dir*boneH

		out.WriteString(fmt.Sprintf(`<g class="pele-ishikawa-bone"><line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="2"/>`,
			Num(tipX), Num(tipY), Num(joinX), Num(spineY), col))

		// Category label pill at tip
		cw := max(72.0, ctx.Measurer.Width(cat.label, size, TextStyleBold)+20.0)
		boxY := tipY - 26.0
		if !top {
			boxY = tipY + 2.0
		}
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="24" rx="5" fill="%s" fill-opacity="0.22" stroke="%s" stroke-width="1.3"/>`,
			Num(tipX-cw/2.0), Num(boxY), Num(cw), col, col))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text>`,
			Num(tipX), Num(boxY+12), Num(small), ctx.Theme.Fg(), EscText(cat.label)))

		// Flatten sub-causes along the diagonal bone
		type flatCause struct {
			label string
			depth int
		}
		var flat []flatCause
		var collect func(n *ishiNode, d int)
		collect = func(n *ishiNode, d int) {
			flat = append(flat, flatCause{label: n.label, depth: d})
			for _, ch := range n.children {
				collect(ch, d+1)
			}
		}
		for _, ch := range cat.children {
			collect(ch, 0)
		}
		for ri, fc := range flat {
			t := float64(ri+1) / float64(len(flat)+1)
			bx := tipX + (joinX-tipX)*t
			by := tipY + (spineY-tipY)*t
			ribLen := 16.0 + float64(fc.depth)*10.0
			out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.2"/>`,
				Num(bx-ribLen), Num(by), Num(bx), Num(by), ctx.Theme.Border()))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="end" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
				Num(bx-ribLen-5), Num(by), Num(small*0.92), ctx.Theme.Fg(), EscText(fc.label)))
		}
		out.WriteString(`</g>`)
	}

	totalW := spineEnd + headW + pad*2
	totalH := spineY + boneH + 34.0 + pad
	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("ishikawa", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
