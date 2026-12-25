package pele

import (
	"fmt"
	"strings"
)

func registerDiag_treeview() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramTreeView,
		Section: "treeView",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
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

func parseTreeViewModel(src string, ctx *parseContext) (diagramModel, *Error) {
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
			return nil, syntaxError(DiagramTreeView, src, 0, "Expected treeView header", false, ctx.Origin)
		}
		if strings.HasPrefix(trimmed, "accTitle") {
			if v := accTitleValue(trimmed); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(trimmed, "accDescr") {
			if v := accDescrValue(trimmed); v != "" {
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
		return nil, syntaxError(DiagramTreeView, src, 0, "Expected treeView header", false, ctx.Origin)
	}
	return m, nil
}

func (m *treeViewModel) Render(ctx *renderContext) (intRendered, *Error) {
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
			intNum(vx), intNum(p.y+rowH*0.35), intNum(r.y), intNum(r.x-4.0)))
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
			clsAttr.WriteString(" pele-tree-" + escText(c))
			if strings.EqualFold(c, "highlight") {
				highlighted = true
			}
		}
		out.WriteString(fmt.Sprintf(`<g class="%s">`, clsAttr.String()))
		if highlighted {
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="4" fill="%s" fill-opacity="0.16" stroke="%s" stroke-width="1"/>`,
				intNum(r.x-4), intNum(r.y-rowH*0.42), intNum(iconW+r.nameW+12), intNum(rowH*0.84), ctx.Theme.Accent(), ctx.Theme.Accent()))
		}
		tx := r.x
		if m.showIcons {
			if r.node.isFolder && r.node.icon != "file" {
				out.WriteString(fmt.Sprintf(`<path d="M %s %s h 5 l 2 2 h 5 v 7 h -12 z" fill="%s" fill-opacity="0.35" stroke="%s" stroke-width="1.1"/>`,
					intNum(tx), intNum(r.y-5), ctx.Theme.Accent(), ctx.Theme.Accent()))
			} else {
				out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="9" height="11" rx="1.5" fill="%s" stroke="%s" stroke-width="1.1"/>`,
					intNum(tx+1), intNum(r.y-5.5), ctx.Theme.Surface(), ctx.Theme.Muted()))
			}
			tx += iconW
		}
		weight := ""
		if r.node.isFolder {
			weight = ` font-weight="600"`
		}
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s"%s fill="%s" dominant-baseline="central">%s</text>`,
			intNum(tx), intNum(r.y), intNum(size), weight, ctx.Theme.Fg(), escText(r.node.name)))
		if r.node.comment != "" {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s" dominant-baseline="central">%s</text>`,
				intNum(tx+r.nameW+16), intNum(r.y), intNum(small), ctx.Theme.Muted(), escText(r.node.comment)))
		}
		out.WriteString(`</g>`)
	}
	out.WriteString(`</g>`)

	titled := withTitle(m.title, ctx.Measurer, size*1.1, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("treeView", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
