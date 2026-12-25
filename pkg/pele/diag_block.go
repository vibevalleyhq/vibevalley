package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func registerDiag_block() {
	registerBuiltin(funcDiagramSpec{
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

func (m *blkModel) HitGraph() extractedModelGraph {
	nodes := make(map[string]modelNodeMeta, len(m.byID))
	for id, it := range m.byID {
		if it.shape == "space" || it.shape == "group" {
			continue
		}
		nodes[id] = modelNodeMeta{ID: id, Label: it.label}
	}
	edges := make([]modelEdgeMeta, 0, len(m.edges))
	for _, e := range m.edges {
		edges = append(edges, modelEdgeMeta{ID: e.id, FromID: e.from, ToID: e.to, Label: e.label})
	}
	return extractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *blkModel) Render(ctx *renderContext) (intRendered, *Error) {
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

func parseBlockModel(src string, ctx *parseContext) (diagramModel, *Error) {
	m := &blkModel{
		title:     ctx.Title,
		byID:      map[string]*blkItem{},
		classDefs: map[string][]string{},
	}
	var stack []*blkItem
	started := false

	appendItem := func(it *blkItem) {
		if len(stack) == 0 {
			m.root = append(m.root, it)
		} else {
			top := stack[len(stack)-1]
			top.children = append(top.children, it)
		}
		if it.id != "" {
			m.byID[it.id] = it
		}
	}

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
			return nil, syntaxError(DiagramBlock, src, 0, "Expected block header", false, ctx.Origin)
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
		if kw == "columns" && len(fields) >= 2 {
			n, err := strconv.Atoi(fields[1])
			if err != nil || n <= 0 {
				return nil, newError(fmt.Sprintf("invalid block columns %q", fields[1]), ErrorSemantic).WithDiagramType(DiagramBlock)
			}
			if len(stack) == 0 {
				m.columns = n
			} else {
				stack[len(stack)-1].columns = n
			}
			continue
		}
		if kw == "end" {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if kw == "style" && len(fields) >= 3 {
			id := fields[1]
			rest := strings.TrimSpace(line[strings.Index(line, id)+len(id):])
			if it, ok := m.byID[id]; ok {
				it.styles = append(it.styles, strings.Split(rest, ",")...)
			}
			continue
		}
		if kw == "classdef" && len(fields) >= 3 {
			name := fields[1]
			rest := strings.TrimSpace(line[strings.Index(line, name)+len(name):])
			m.classDefs[name] = append(m.classDefs[name], strings.Split(rest, ",")...)
			continue
		}
		if kw == "class" && len(fields) >= 3 {
			cls := fields[len(fields)-1]
			ids := strings.TrimSuffix(strings.TrimSpace(line[len(fields[0]):]), cls)
			for id := range strings.SplitSeq(ids, ",") {
				if it, ok := m.byID[strings.TrimSpace(id)]; ok {
					it.classes = append(it.classes, cls)
				}
			}
			continue
		}
		if kw == "block" || strings.HasPrefix(kw, "block:") {
			id := fmt.Sprintf("block-%d", len(m.byID))
			span := 1
			parts := strings.Split(fields[0], ":")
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
			grp := &blkItem{id: id, label: id, shape: "group", span: span}
			appendItem(grp)
			stack = append(stack, grp)
			continue
		}

		// Edge line?
		if e, ok := blkTryParseEdge(m, line); ok {
			m.edges = append(m.edges, e)
			continue
		}

		// One or more node tokens on this line
		for _, tok := range blkSplitTokens(line) {
			if it, ok := blkParseNodeToken(tok); ok {
				appendItem(it)
			}
		}
	}

	if !started {
		return nil, syntaxError(DiagramBlock, src, 0, "Expected block header", false, ctx.Origin)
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

func drawBlock(m *blkModel, ctx *renderContext) intRendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	pad := spOptFloat(ctx.Options.Padding, 16.0)
	cellW, cellH, gap := 132.0, 48.0, 18.0
	for _, it := range m.byID {
		if it.shape != "group" && it.shape != "space" {
			cellW = math.Max(cellW, ctx.Measurer.Width(it.label, size, TextStyleNone)+32.0)
		}
	}

	titleLbl := titleLabel(m.title, ctx.Measurer, size, titleRoom(ctx.Options))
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
		st := resolveStyle(rawStyles)
		color := inkFill(st.Shape, st.Text, ctx.Theme, "")
		cx, cy := r.x+r.w/2, r.y+r.h/2

		if it.shape == "group" {
			groupsOut.WriteString(fmt.Sprintf(`<g class="pele-cluster pele-block-group" data-id="%s"><rect %s rx="6" fill="%s" stroke="%s" stroke-dasharray="4 3"%s/></g>`,
				escText(it.id), rectBox(r.x, r.y, r.w, r.h), surfaceAlt, border, st.Shape))
			for _, ch := range it.children {
				emitItem(ch)
			}
			return
		}

		shapeAttr := fmt.Sprintf(` fill="%s" stroke="%s"`, surface, border) + st.Shape
		var shapeSVG string
		switch it.shape {
		case "circle":
			shapeSVG = fmt.Sprintf(`<ellipse cx="0" cy="0" rx="%s" ry="%s"%s/>`, intNum(r.w/2), intNum(r.h/2), shapeAttr)
		case "db":
			rx, ry := r.w/2, math.Min(10.0, r.h*0.22)
			shapeSVG = fmt.Sprintf(`<path d="M%s,%sA%s,%s 0 0,0 %s,%sV%sA%s,%s 0 0,0 %s,%sZ" %s/><ellipse cx="0" cy="%s" rx="%s" ry="%s"%s/>`,
				intNum(-rx), intNum(-r.h/2+ry), intNum(rx), intNum(ry), intNum(rx), intNum(-r.h/2+ry), intNum(r.h/2-ry), intNum(rx), intNum(ry), intNum(-rx), intNum(r.h/2-ry), shapeAttr,
				intNum(-r.h/2+ry), intNum(rx), intNum(ry), shapeAttr)
		case "diamond":
			shapeSVG = fmt.Sprintf(`<polygon points="0,%s %s,0 0,%s %s,0"%s/>`, intNum(-r.h/2), intNum(r.w/2), intNum(r.h/2), intNum(-r.w/2), shapeAttr)
		case "round":
			shapeSVG = fmt.Sprintf(`<rect %s rx="%s"%s/>`, rectBox(-r.w/2, -r.h/2, r.w, r.h), intNum(r.h/2), shapeAttr)
		default:
			shapeSVG = fmt.Sprintf(`<rect %s rx="4"%s/>`, rectBox(-r.w/2, -r.h/2, r.w, r.h), shapeAttr)
		}
		lbl := layoutLabel(it.label, false, ctx.Measurer, size, r.w-12, TextStyleNone, nil, nil)
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-block" data-id="%s" %s>%s%s</g>`,
			escText(it.id), translateAttr(cx, cy), shapeSVG,
			labelSVG(&lbl, 0, 0, ` class="pele-label"`+color+st.Text, ctx.Theme, ctx.Icons),
		))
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
			marks += marker("arrow_point", sx, sy, -ux, -uy, lineCol, "none")
		}
		if e.endArrow {
			marks += marker("arrow_point", ex, ey, ux, uy, lineCol, "none")
		}
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge" data-id="%s"><path d="M%s,%sL%s,%s" fill="none" stroke="%s"%s/>%s</g>`,
			escText(e.id), intNum(sx), intNum(sy), intNum(ex), intNum(ey), lineCol, dash, marks))
	}

	var content strings.Builder
	if titleLbl.Height > 0 {
		content.WriteString(titleSVG(&titleLbl, totalW/2, pad+titleLbl.Height/2, ctx.Theme, ctx.Icons))
	}
	pushGroup(&content, "pele-clusters", groupsOut.String())
	pushGroup(&content, "pele-edges", edgesOut.String())
	pushGroup(&content, "pele-nodes", nodesOut.String())

	return ctx.Finish("block", totalW, totalH, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, content.String(), nil)
}
