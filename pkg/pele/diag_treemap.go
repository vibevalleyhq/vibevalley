package pele

import (
	"fmt"
	"strconv"
	"strings"
)

func registerDiag_treemap() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramTreemap,
		Section: "treemap",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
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

func parseTreemapModel(src string, ctx *parseContext) (diagramModel, *Error) {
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
			return nil, syntaxError(DiagramTreemap, src, 0, "Expected treemap header", false, ctx.Origin)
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
		return nil, syntaxError(DiagramTreemap, src, 0, "Expected treemap header", false, ctx.Origin)
	}
	return m, nil
}

func (m *treemapModel) Render(ctx *renderContext) (intRendered, *Error) {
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
					intNum(rx), intNum(ry), intNum(rw), intNum(rh), col, ctx.Theme.Border()))
				if rw > 28 && rh > 18 {
					out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="700" fill="%s">%s</text>`,
						intNum(rx+6), intNum(ry+15), intNum(small), ctx.Theme.Fg(), escText(n.name)))
				}
				if rh > hdrH+6 {
					drawList(n.children, rx+2, ry+hdrH, rw-4, rh-hdrH-2, depth+1, cIdx)
				}
				out.WriteString(`</g>`)
			} else {
				out.WriteString(fmt.Sprintf(`<g class="pele-treemap-leaf"><rect x="%s" y="%s" width="%s" height="%s" rx="3" fill="%s" fill-opacity="0.34" stroke="%s" stroke-width="1"/>`,
					intNum(rx), intNum(ry), intNum(rw), intNum(rh), col, ctx.Theme.Border()))
				if rw > 24 && rh > 20 {
					out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%s</text>`,
						intNum(rx+rw/2.0), intNum(ry+rh/2.0-6), intNum(small), ctx.Theme.Fg(), escText(n.name)))
					if n.value > 0 && rh > 34 {
						out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
							intNum(rx+rw/2.0), intNum(ry+rh/2.0+10), intNum(small*0.88), ctx.Theme.Muted(), intNum(n.value)))
					}
				}
				out.WriteString(`</g>`)
			}
		}
	}

	drawList(m.roots, pad, pad, plotW, plotH, 0, 0)

	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, plotW+pad*2, plotH+pad*2, out.String(), ctx.Theme)
	return ctx.Finish("treemap", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
