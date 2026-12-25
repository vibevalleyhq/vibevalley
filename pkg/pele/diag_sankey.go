package pele

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

func registerDiag_sankey() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramSankey,
		Section: "sankey",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
			return parseSankeyModel(src, ctx)
		},
	})
}

type sankeyLink struct {
	src, dst string
	value    float64
}

type sankeyModel struct {
	title, accTitle, accDescr string
	nodes                     []string
	nodeIdx                   map[string]int
	links                     []sankeyLink
}

func (m *sankeyModel) DiagramType() DiagramType { return DiagramSankey }

func (m *sankeyModel) HitGraph() extractedModelGraph {
	nodes := make(map[string]modelNodeMeta, len(m.nodes))
	for _, name := range m.nodes {
		nodes[name] = modelNodeMeta{ID: name, Label: name}
	}
	edges := make([]modelEdgeMeta, 0, len(m.links))
	for _, l := range m.links {
		edges = append(edges, modelEdgeMeta{
			ID:     l.src + "->" + l.dst,
			FromID: l.src,
			ToID:   l.dst,
			Label:  intNum(l.value),
		})
	}
	return extractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *sankeyModel) ensureNode(name string) int {
	if idx, ok := m.nodeIdx[name]; ok {
		return idx
	}
	idx := len(m.nodes)
	m.nodes = append(m.nodes, name)
	m.nodeIdx[name] = idx
	return idx
}

func parseSankeyModel(src string, ctx *parseContext) (diagramModel, *Error) {
	m := &sankeyModel{
		title:   ctx.Title,
		nodeIdx: map[string]int{},
	}

	var csvLines []string
	started := false
	for rawLine := range strings.SplitSeq(src, "\n") {
		tr := strings.TrimSpace(rawLine)
		if tr == "" || strings.HasPrefix(tr, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(tr), "sankey") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramSankey, src, 0, "Expected sankey header", false, ctx.Origin)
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
		csvLines = append(csvLines, rawLine)
	}
	if !started {
		return nil, syntaxError(DiagramSankey, src, 0, "Expected sankey header", false, ctx.Origin)
	}

	r := csv.NewReader(strings.NewReader(strings.Join(csvLines, "\n")))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, syntaxError(DiagramSankey, src, 0, "Invalid CSV row: "+err.Error(), false, ctx.Origin)
		}
		if len(rec) < 3 {
			continue
		}
		sName := strings.TrimSpace(rec[0])
		tName := strings.TrimSpace(rec[1])
		val, perr := strconv.ParseFloat(strings.TrimSpace(rec[2]), 64)
		if perr != nil || val <= 0 || sName == "" || tName == "" {
			continue
		}
		m.ensureNode(sName)
		m.ensureNode(tName)
		m.links = append(m.links, sankeyLink{src: sName, dst: tName, value: val})
	}

	// Cycle check via Kahn's topological sort
	n := len(m.nodes)
	inDeg := make([]int, n)
	adj := make([][]int, n)
	for _, l := range m.links {
		u, v := m.nodeIdx[l.src], m.nodeIdx[l.dst]
		if u == v {
			return nil, newError("self-loop cycle in sankey diagram: "+l.src, ErrorSemantic).WithDiagramType(DiagramSankey)
		}
		adj[u] = append(adj[u], v)
		inDeg[v]++
	}
	var queue []int
	for i := range n {
		if inDeg[i] == 0 {
			queue = append(queue, i)
		}
	}
	visited := 0
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		visited++
		for _, v := range adj[u] {
			inDeg[v]--
			if inDeg[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	if visited != n {
		return nil, newError("cycle detected in sankey diagram", ErrorSemantic).WithDiagramType(DiagramSankey)
	}
	return m, nil
}

func (m *sankeyModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	n := len(m.nodes)
	if n == 0 {
		return ctx.Finish("sankey", 200, 100, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
	}

	// Compute node layers (longest path from sources) and flows
	layer := make([]int, n)
	inFlow := make([]float64, n)
	outFlow := make([]float64, n)
	for _, l := range m.links {
		u, v := m.nodeIdx[l.src], m.nodeIdx[l.dst]
		outFlow[u] += l.value
		inFlow[v] += l.value
	}
	for range n {
		changed := false
		for _, l := range m.links {
			u, v := m.nodeIdx[l.src], m.nodeIdx[l.dst]
			if layer[v] < layer[u]+1 {
				layer[v] = layer[u] + 1
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	maxLayer := 0
	for _, ly := range layer {
		maxLayer = max(maxLayer, ly)
	}

	cols := make([][]int, maxLayer+1)
	for i := range n {
		cols[layer[i]] = append(cols[layer[i]], i)
	}

	const nodeW = 14.0
	const nodeGap = 14.0
	plotW := max(420.0, float64(maxLayer+1)*180.0)
	plotH := 320.0

	// Scale factor ky so thickest column fits cleanly in plotH
	ky := math.Inf(1)
	for _, col := range cols {
		var sum float64
		for _, idx := range col {
			sum += max(inFlow[idx], outFlow[idx])
		}
		if sum > 0 {
			avail := plotH - float64(max(0, len(col)-1))*nodeGap
			ky = min(ky, max(20.0, avail)/sum)
		}
	}
	if math.IsInf(ky, 1) || ky <= 0 {
		ky = 1.0
	}

	type nodeBox struct {
		x, y, w, h float64
		outY, inY  float64
	}
	boxes := make([]nodeBox, n)
	colStep := 0.0
	if maxLayer > 0 {
		colStep = (plotW - nodeW) / float64(maxLayer)
	}
	for cIdx, col := range cols {
		var colH float64
		for i, idx := range col {
			h := max(8.0, max(inFlow[idx], outFlow[idx])*ky)
			if i > 0 {
				colH += nodeGap
			}
			colH += h
		}
		y := pad + (plotH-colH)/2.0
		x := pad + float64(cIdx)*colStep
		for _, idx := range col {
			h := max(8.0, max(inFlow[idx], outFlow[idx])*ky)
			boxes[idx] = nodeBox{x: x, y: y, w: nodeW, h: h, outY: y, inY: y}
			y += h + nodeGap
		}
	}

	var linksOut, nodesOut, labelsOut strings.Builder
	for _, l := range m.links {
		u, v := m.nodeIdx[l.src], m.nodeIdx[l.dst]
		lh := max(2.0, l.value*ky)
		sy0, sy1 := boxes[u].outY, boxes[u].outY+lh
		ty0, ty1 := boxes[v].inY, boxes[v].inY+lh
		boxes[u].outY += lh
		boxes[v].inY += lh

		sx := boxes[u].x + boxes[u].w
		tx := boxes[v].x
		mx := (sx + tx) / 2.0
		col := ctx.Theme.SeriesColor(u, ctx.Palette)
		d := fmt.Sprintf("M%s,%s C%s,%s %s,%s %s,%s L%s,%s C%s,%s %s,%s %s,%s Z",
			intNum(sx), intNum(sy0), intNum(mx), intNum(sy0), intNum(mx), intNum(ty0), intNum(tx), intNum(ty0),
			intNum(tx), intNum(ty1), intNum(mx), intNum(ty1), intNum(mx), intNum(sy1), intNum(sx), intNum(sy1))
		linksOut.WriteString(fmt.Sprintf(`<g class="pele-edge pele-sankey-link" data-id="%s-&gt;%s"><path d="%s" fill="%s"/></g>`,
			escText(l.src), escText(l.dst), d, col))
	}

	for i, name := range m.nodes {
		b := boxes[i]
		col := ctx.Theme.SeriesColor(i, ctx.Palette)
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-sankey-node" data-id="%s"><rect x="%s" y="%s" width="%s" height="%s" rx="2" fill="%s" stroke="%s" stroke-width="1"/></g>`,
			escText(name), intNum(b.x), intNum(b.y), intNum(b.w), intNum(b.h), col, ctx.Theme.Border()))

		val := max(inFlow[i], outFlow[i])
		lblText := fmt.Sprintf("%s (%s)", name, intNum(val))
		lx := b.x + b.w + 6.0
		anchor := "start"
		if layer[i] == maxLayer && maxLayer > 0 {
			lx = b.x - 6.0
			anchor = "end"
		}
		labelsOut.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="%s" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
			intNum(lx), intNum(b.y+b.h/2.0), anchor, intNum(small), ctx.Theme.Fg(), escText(lblText)))
	}

	var content strings.Builder
	content.WriteString(fmt.Sprintf(`<g class="pele-sankey-links" fill-opacity="0.38">%s</g>`, linksOut.String()))
	content.WriteString(fmt.Sprintf(`<g class="pele-sankey-nodes">%s</g>`, nodesOut.String()))
	content.WriteString(fmt.Sprintf(`<g class="pele-sankey-labels">%s</g>`, labelsOut.String()))

	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, plotW+pad*2, plotH+pad*2, content.String(), ctx.Theme)
	return ctx.Finish("sankey", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
