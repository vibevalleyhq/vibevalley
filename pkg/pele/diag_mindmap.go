package pele

import (
	"fmt"
	"strings"
)

func registerDiag_mindmap() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramMindmap,
		Section: "mindmap",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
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

func parseMindmapModel(src string, ctx *parseContext) (diagramModel, *Error) {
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
			return nil, syntaxError(DiagramMindmap, src, 0, "Expected mindmap header", false, ctx.Origin)
		}
		if strings.HasPrefix(tr, "accTitle") {
			if v := accTitleValue(tr); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(tr, "accDescr") {
			if v := accDescrValue(tr); v != "" {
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
		return nil, syntaxError(DiagramMindmap, src, 0, "Expected mindmap header", false, ctx.Origin)
	}
	return m, nil
}

func (m *mindmapModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 13.5)
	pad := spOptFloat(ctx.Options.Padding, 22.0)

	if m.root == nil {
		return ctx.Finish("mindmap", 200, 100, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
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
				intNum(sx), intNum(n.y), intNum(mx), intNum(n.y), intNum(mx), intNum(ch.y), intNum(ex), intNum(ch.y), col))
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
				intNum(n.x), intNum(n.y), intNum(n.w/2.0), col, op, col))
		case "rect":
			nodesOut.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="2" fill="%s" fill-opacity="%s" stroke="%s" stroke-width="1.6"/>`,
				intNum(n.x-n.w/2), intNum(n.y-n.h/2), intNum(n.w), intNum(n.h), col, op, col))
		default:
			nodesOut.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="12" fill="%s" fill-opacity="%s" stroke="%s" stroke-width="1.6"/>`,
				intNum(n.x-n.w/2), intNum(n.y-n.h/2), intNum(n.w), intNum(n.h), col, op, col))
		}
		weight := ""
		if depth <= 1 {
			weight = ` font-weight="700"`
		}
		nodesOut.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s"%s fill="%s">%s</text></g>`,
			intNum(n.x), intNum(n.y), intNum(size), weight, ctx.Theme.Fg(), escText(n.label)))
	}
	draw(m.root, 0)

	totalW := (maxX - minX) + pad*2
	totalH := (maxY - minY) + pad*2
	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, edgesOut.String()+nodesOut.String(), ctx.Theme)
	return ctx.Finish("mindmap", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
