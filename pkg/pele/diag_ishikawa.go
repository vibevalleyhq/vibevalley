package pele

import (
	"fmt"
	"strings"
)

func registerDiag_ishikawa() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramIshikawa,
		Section: "ishikawa",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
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

func parseIshikawaModel(src string, ctx *parseContext) (diagramModel, *Error) {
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
			return nil, syntaxError(DiagramIshikawa, src, 0, "Expected ishikawa header", false, ctx.Origin)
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
		return nil, syntaxError(DiagramIshikawa, src, 0, "Expected ishikawa header", false, ctx.Origin)
	}
	return m, nil
}

func (m *ishikawaModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	if m.root == nil {
		return ctx.Finish("ishikawa", 200, 100, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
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
		intNum(spineStart), intNum(spineY), intNum(spineEnd), intNum(spineY), ctx.Theme.Line(),
		marker("arrow", spineEnd, spineY, 1, 0, ctx.Theme.Line(), ctx.Theme.Bg())))

	// Effect (head) box
	out.WriteString(fmt.Sprintf(`<g class="pele-ishikawa-head"><rect x="%s" y="%s" width="%s" height="44" rx="8" fill="%s" fill-opacity="0.22" stroke="%s" stroke-width="2"/>`,
		intNum(spineEnd+4), intNum(spineY-22), intNum(headW), ctx.Theme.Accent(), ctx.Theme.Accent()))
	out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text></g>`,
		intNum(spineEnd+4+headW/2.0), intNum(spineY), intNum(size), ctx.Theme.Fg(), escText(m.root.label)))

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
			intNum(tipX), intNum(tipY), intNum(joinX), intNum(spineY), col))

		// Category label pill at tip
		cw := max(72.0, ctx.Measurer.Width(cat.label, size, TextStyleBold)+20.0)
		boxY := tipY - 26.0
		if !top {
			boxY = tipY + 2.0
		}
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="24" rx="5" fill="%s" fill-opacity="0.22" stroke="%s" stroke-width="1.3"/>`,
			intNum(tipX-cw/2.0), intNum(boxY), intNum(cw), col, col))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text>`,
			intNum(tipX), intNum(boxY+12), intNum(small), ctx.Theme.Fg(), escText(cat.label)))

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
				intNum(bx-ribLen), intNum(by), intNum(bx), intNum(by), ctx.Theme.Border()))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="end" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
				intNum(bx-ribLen-5), intNum(by), intNum(small*0.92), ctx.Theme.Fg(), escText(fc.label)))
		}
		out.WriteString(`</g>`)
	}

	totalW := spineEnd + headW + pad*2
	totalH := spineY + boneH + 34.0 + pad
	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("ishikawa", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
