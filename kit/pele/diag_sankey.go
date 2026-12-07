package pele

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramSankey,
		Section: "sankey",
		ParseFn: parseSankeyModel,
	})
}

type SankeyNode struct {
	ID    string
	Index int
}

type SankeyLink struct {
	Source int
	Target int
	Value  float64
}

type SankeyModel struct {
	Nodes    []SankeyNode
	Links    []SankeyLink
	Title    string
	AccTitle string
	AccDescr string
	lookup   map[string]int
}

func (m *SankeyModel) DiagramType() DiagramType { return DiagramSankey }

func (m *SankeyModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderSankey(m, ctx)
}

func (m *SankeyModel) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(m.Nodes))
	for _, n := range m.Nodes {
		nodes[n.ID] = ModelNodeMeta{ID: n.ID, Label: n.ID}
	}
	edges := make([]ModelEdgeMeta, 0, len(m.Links))
	for _, l := range m.Links {
		fromID := m.Nodes[l.Source].ID
		toID := m.Nodes[l.Target].ID
		edges = append(edges, ModelEdgeMeta{
			ID:     fromID + "->" + toID,
			FromID: fromID,
			ToID:   toID,
			Label:  sankeyJSNumber(sankeyRounded(l.Value)),
		})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *SankeyModel) findOrCreateNode(id string) int {
	if m.lookup == nil {
		m.lookup = make(map[string]int)
	}
	if idx, ok := m.lookup[id]; ok {
		return idx
	}
	idx := len(m.Nodes)
	m.lookup[id] = idx
	m.Nodes = append(m.Nodes, SankeyNode{ID: id, Index: idx})
	return idx
}

func (m *SankeyModel) addLink(src, dst int, val float64) {
	m.Links = append(m.Links, SankeyLink{Source: src, Target: dst, Value: val})
}

// --- Sankey lexer & parser ---

type sankeyTok uint8

const (
	skEnd sankeyTok = iota
	skStuck
	skSankey
	skNewline
	skComma
	skDquote
	skNonEscapedText
	skEscapedText
	skEof
)

func sankeyTokName(t sankeyTok) string {
	switch t {
	case skEnd:
		return "$end"
	case skStuck:
		return "STUCK"
	case skSankey:
		return "SANKEY"
	case skNewline:
		return "NEWLINE"
	case skComma:
		return "COMMA"
	case skDquote:
		return "DQUOTE"
	case skNonEscapedText:
		return "NON_ESCAPED_TEXT"
	case skEscapedText:
		return "ESCAPED_TEXT"
	case skEof:
		return "EOF"
	default:
		return "UNKNOWN"
	}
}

type sankeyLexState uint8

const (
	skStateInitial sankeyLexState = iota
	skStateCsv
	skStateEscaped
)

func sankeyIsTextData(c rune) bool {
	return (c >= 32 && c <= 126 && c != 34 && c != 44) ||
		(c >= 0xa0 && c <= 0xd7ff) ||
		(c >= 0xe000 && c <= 0xfffd) ||
		(c >= 0x10000 && c <= 0x10ffff)
}

type sankeyTokens struct {
	types  []sankeyTok
	texts  []string
	starts []int
}

func tokenizeSankey(src string) sankeyTokens {
	n := len(src)
	var out sankeyTokens
	var stack []sankeyLexState
	state := skStateInitial
	p := 0

	emit := func(tok sankeyTok, s, e int) {
		out.types = append(out.types, tok)
		out.texts = append(out.texts, src[s:e])
		out.starts = append(out.starts, s)
		p = e
	}

	keyword := func(at int, word string) bool {
		if !WordAt(src, at, word) {
			return false
		}
		if at+len(word) < n && IsWord(rune(src[at+len(word)])) {
			return false
		}
		return true
	}

	for p < n {
		c := src[p]
		start := p
		q := p

		if state == skStateEscaped {
			if c == '"' && (p+1 >= n || src[p+1] != '"') {
				if len(stack) > 0 {
					state = stack[len(stack)-1]
					stack = stack[:len(stack)-1]
				}
				emit(skDquote, p, p+1)
				continue
			}
			for q < n {
				r, sz := utf8.DecodeRuneInString(src[q:])
				if sankeyIsTextData(r) || r == ',' || r == '\r' || r == '\n' {
					q += sz
				} else if r == '"' && q+1 < n && src[q+1] == '"' {
					q += 2
				} else {
					break
				}
			}
			emit(skEscapedText, p, q)
		} else {
			if state == skStateInitial && (c|32) == 's' {
				kwLen := 0
				if keyword(p, "sankey-beta") {
					kwLen = 11
				} else if keyword(p, "sankey") {
					kwLen = 6
				}
				if kwLen > 0 {
					stack = append(stack, state)
					state = skStateCsv
					emit(skSankey, p, p+kwLen)
					continue
				}
			}
			if c == '\n' || (c == '\r' && p+1 < n && src[p+1] == '\n') {
				e := p + 1
				if c == '\r' {
					e = p + 2
				}
				emit(skNewline, p, e)
				continue
			}
			if c == ',' {
				emit(skComma, p, p+1)
				continue
			}
			if c == '"' {
				stack = append(stack, state)
				state = skStateEscaped
				emit(skDquote, p, p+1)
				continue
			}
			for q < n {
				r, sz := utf8.DecodeRuneInString(src[q:])
				if !sankeyIsTextData(r) {
					break
				}
				q += sz
			}
			emit(skNonEscapedText, p, q)
		}

		if q == start {
			out.types = append(out.types, skStuck)
			out.texts = append(out.texts, "")
			out.starts = append(out.starts, p)
			return out
		}
	}

	if state == skStateEscaped {
		out.types = append(out.types, skEscapedText)
	} else {
		out.types = append(out.types, skEof)
	}
	out.texts = append(out.texts, "")
	out.starts = append(out.starts, n)
	out.types = append(out.types, skEnd)
	out.texts = append(out.texts, "")
	out.starts = append(out.starts, n)
	return out
}

func sankeyIsBlank(c rune) bool {
	if c == '\n' || c == '\r' {
		return false
	}
	if c < 128 {
		return c == ' ' || c == '\t' || c == 0x0b || c == 0x0c
	}
	return c == 0xa0 || c == 0x1680 || (c >= 0x2000 && c <= 0x200a) || c == 0x2028 || c == 0x2029 || c == 0x202f || c == 0x205f || c == 0x3000 || c == 0xfeff
}

func sankeyIsInvalidXML(c rune) bool {
	return c <= 0x08 || c == 0x0b || c == 0x0c || (c >= 0x0e && c <= 0x1f) || c == 0xfffe || c == 0xffff
}

func sankeyTrimRows(text string, edits *[]Edit) string {
	end := len(text)
	for end > 0 {
		r, sz := utf8.DecodeLastRuneInString(text[:end])
		if sankeyIsBlank(r) {
			end -= sz
		} else {
			break
		}
	}
	var out strings.Builder
	out.Grow(end)
	kept := 0
	quoted := false
	i := 0
	for i < end {
		r, sz := utf8.DecodeRuneInString(text[i:end])
		if quoted {
			if r == '"' {
				if i+1 < end && text[i+1] == '"' {
					i++
				} else {
					quoted = false
				}
			}
			i += sz
		} else if r == '"' {
			quoted = true
			i++
		} else if sankeyIsBlank(r) {
			j := i + sz
			for j < end {
				nr, nsz := utf8.DecodeRuneInString(text[j:end])
				if sankeyIsBlank(nr) {
					j += nsz
				} else {
					break
				}
			}
			var prevByte, nextByte byte
			if i > 0 {
				prevByte = text[i-1]
			}
			if j < len(text) {
				nextByte = text[j]
			}
			if i == 0 || nextByte == '\n' || nextByte == '\r' || ((prevByte == '\n' || prevByte == '\r') && nextByte != ',') {
				out.WriteString(text[kept:i])
				*edits = append(*edits, Edit{From: i, To: j, Length: 0})
				kept = j
			}
			i = j
		} else {
			i += sz
		}
	}
	if end < len(text) {
		*edits = append(*edits, Edit{From: end, To: len(text), Length: 0})
	}
	out.WriteString(text[kept:end])
	return out.String()
}

func prepareSankeyText(text string, steps *[][]Edit) string {
	var rowEdits []Edit
	rows := sankeyTrimRows(text, &rowEdits)

	var collapsed strings.Builder
	collapsed.Grow(len(rows))
	var lbEdits []Edit
	for i := 0; i < len(rows); {
		if rows[i] == '\n' || rows[i] == '\r' {
			start := i
			i++
			for i < len(rows) && (rows[i] == '\n' || rows[i] == '\r') {
				i++
			}
			collapsed.WriteByte('\n')
			lbEdits = append(lbEdits, Edit{From: start, To: i, Length: 1})
		} else {
			r, sz := utf8.DecodeRuneInString(rows[i:])
			collapsed.WriteRune(r)
			i += sz
		}
	}

	colStr := collapsed.String()
	trimmedStart := strings.TrimLeftFunc(colStr, IsSpace)
	lead := len(colStr) - len(trimmedStart)
	trimmed := strings.TrimRightFunc(trimmedStart, IsSpace)

	if steps != nil {
		*steps = append(*steps, rowEdits, lbEdits, []Edit{
			{From: 0, To: lead, Length: 0},
			{From: lead + len(trimmed), To: len(colStr), Length: 0},
		})
	}
	return trimmed
}

func sankeyJSParseFloat(raw string) float64 {
	s := strings.TrimLeftFunc(raw, IsSpace)
	n := len(s)
	p := 0
	if p < n && (s[p] == '+' || s[p] == '-') {
		p++
	}
	hasDigits := false
	for p < n && s[p] >= '0' && s[p] <= '9' {
		hasDigits = true
		p++
	}
	if p < n && s[p] == '.' {
		p++
		for p < n && s[p] >= '0' && s[p] <= '9' {
			hasDigits = true
			p++
		}
	}
	if !hasDigits {
		return math.NaN()
	}
	beforeExp := p
	if p < n && (s[p] == 'e' || s[p] == 'E') {
		p++
		if p < n && (s[p] == '+' || s[p] == '-') {
			p++
		}
		expStart := p
		for p < n && s[p] >= '0' && s[p] <= '9' {
			p++
		}
		if p == expStart {
			p = beforeExp
		}
	}
	v, err := strconv.ParseFloat(s[:p], 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

func parseSankeyModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	model := &SankeyModel{Title: ctx.Title}
	prepared := prepareSankeyText(src, nil)
	tokens := tokenizeSankey(prepared)
	i := 0

	syntaxErr := func(at int, detail string) *PeleError {
		var steps [][]Edit
		if src != prepared {
			prepareSankeyText(src, &steps)
		}
		var offset int
		if at > 0 && at >= len(prepared) {
			if len(prepared) > 0 {
				_, lastSz := utf8.DecodeLastRuneInString(prepared)
				offset = InputOffset(steps, len(prepared)-lastSz) + lastSz
			}
		} else {
			offset = InputOffset(steps, at)
		}
		return SyntaxError(DiagramSankey, src, offset, detail, false, ctx.Origin)
	}

	fail := func(idx int, expected string) *PeleError {
		t := tokens.types[idx]
		got := sankeyTokName(t)
		if t == skStuck && idx > 0 {
			got = sankeyTokName(tokens.types[idx-1])
		}
		return syntaxErr(tokens.starts[idx], fmt.Sprintf("Expecting %s, got '%s'", expected, got))
	}

	expect := func(expected sankeyTok, also string) *PeleError {
		if tokens.types[i] != expected {
			return fail(i, fmt.Sprintf("'%s'%s", sankeyTokName(expected), also))
		}
		i++
		return nil
	}

	field := func() (string, *PeleError) {
		if tokens.types[i] == skNonEscapedText {
			s := tokens.texts[i]
			i++
			return s, nil
		}
		if tokens.types[i] != skDquote {
			return "", fail(i, "'DQUOTE', 'NON_ESCAPED_TEXT'")
		}
		i++
		if tokens.types[i] != skEscapedText {
			return "", fail(i, "'ESCAPED_TEXT'")
		}
		s := tokens.texts[i]
		i++
		if err := expect(skDquote, ""); err != nil {
			return "", err
		}
		return s, nil
	}

	name := func() (string, *PeleError) {
		start := tokens.starts[i]
		f, err := field()
		if err != nil {
			return "", err
		}
		text := strings.ReplaceAll(strings.TrimFunc(f, IsSpace), `""`, `"`)
		for _, ch := range DecodeEntities(text) {
			if sankeyIsInvalidXML(ch) {
				return "", syntaxErr(start, "Invalid XML character in node name")
			}
		}
		return text, nil
	}

	if err := expect(skSankey, ""); err != nil {
		return nil, err
	}
	if err := expect(skNewline, ""); err != nil {
		return nil, err
	}
	for {
		from, err := name()
		if err != nil {
			return nil, err
		}
		if err := expect(skComma, ", 'NEWLINE', 'EOF'"); err != nil {
			return nil, err
		}
		to, err := name()
		if err != nil {
			return nil, err
		}
		if err := expect(skComma, ", 'NEWLINE', 'EOF'"); err != nil {
			return nil, err
		}
		start := tokens.starts[i]
		f, err := field()
		if err != nil {
			return nil, err
		}
		val := sankeyJSParseFloat(f)
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return nil, syntaxErr(start, "Expecting a number")
		}
		srcIdx := model.findOrCreateNode(from)
		dstIdx := model.findOrCreateNode(to)
		model.addLink(srcIdx, dstIdx, val)
		if tokens.types[i] != skNewline {
			break
		}
		i++
	}
	if tokens.types[i] == skEof {
		i++
	}
	if tokens.types[i] != skEnd {
		return nil, fail(i, "'NEWLINE', 'EOF'")
	}
	return model, nil
}

// --- Sankey layout ---

type sankeyAlign uint8

const (
	sankeyAlignJustify sankeyAlign = iota
	sankeyAlignLeft
	sankeyAlignRight
	sankeyAlignCenter
)

type sankeyLayoutOpts struct {
	width       float64
	height      float64
	nodeWidth   float64
	nodePadding float64
	labelHeight float64
	alignment   sankeyAlign
}

type sankeyPlacedNode struct {
	layer  int
	value  float64
	x      float64
	y      float64
	height float64
}

type sankeyPlacedLink struct {
	source    int
	target    int
	value     float64
	thickness float64
	sourceY   float64
	targetY   float64
}

type sankeyLayout struct {
	nodes []sankeyPlacedNode
	links []sankeyPlacedLink
}

func layoutSankey(model *SankeyModel, opts sankeyLayoutOpts) (sankeyLayout, *PeleError) {
	n := len(model.Nodes)
	links := make([]sankeyPlacedLink, len(model.Links))
	for k, l := range model.Links {
		v := 0.0
		if !math.IsNaN(l.Value) && !math.IsInf(l.Value, 0) && l.Value > 0 {
			v = l.Value
		}
		links[k] = sankeyPlacedLink{source: l.Source, target: l.Target, value: v}
	}

	outgoing := make([][]int, n)
	incoming := make([][]int, n)
	for k, l := range links {
		outgoing[l.source] = append(outgoing[l.source], k)
		incoming[l.target] = append(incoming[l.target], k)
	}

	depth := make([]int, n)
	pending := make([]int, n)
	var order []int
	for i := 0; i < n; i++ {
		pending[i] = len(incoming[i])
		if pending[i] == 0 {
			order = append(order, i)
		}
	}
	for q := 0; q < len(order); q++ {
		i := order[q]
		for _, k := range outgoing[i] {
			t := links[k].target
			if depth[t] < depth[i]+1 {
				depth[t] = depth[i] + 1
			}
			pending[t]--
			if pending[t] == 0 {
				order = append(order, t)
			}
		}
	}

	if len(order) < n {
		stuck := 0
		for i, deg := range pending {
			if deg > 0 {
				stuck = i
				break
			}
		}
		seen := make([]bool, n)
		for !seen[stuck] {
			seen[stuck] = true
			for _, k := range incoming[stuck] {
				if pending[links[k].source] > 0 {
					stuck = links[k].source
					break
				}
			}
		}
		return sankeyLayout{}, NewPeleError(
			fmt.Sprintf(`Sankey diagrams cannot have circular links, and "%s" is part of one.`, model.Nodes[stuck].ID),
			ErrorSemantic,
		).WithDiagramType(DiagramSankey)
	}

	layers := 1
	for _, d := range depth {
		if d+1 > layers {
			layers = d + 1
		}
	}
	reach := make([]int, n)
	for idx := len(order) - 1; idx >= 0; idx-- {
		i := order[idx]
		for _, k := range outgoing[i] {
			r := reach[links[k].target] + 1
			if reach[i] < r {
				reach[i] = r
			}
		}
	}

	largest := 0.0
	for _, l := range links {
		if l.value > largest {
			largest = l.value
		}
	}
	unit := 0.0
	if largest > 0 {
		unit = 1.0 / largest
	}

	nodes := make([]sankeyPlacedNode, n)
	flow := make([]float64, n)
	columns := make([][]int, layers)
	step := 0.0
	if layers > 1 {
		step = (opts.width - opts.nodeWidth) / float64(layers-1)
	}

	for i := 0; i < n; i++ {
		var layer int
		switch opts.alignment {
		case sankeyAlignLeft:
			layer = depth[i]
		case sankeyAlignRight:
			layer = layers - 1 - reach[i]
		case sankeyAlignCenter:
			if len(incoming[i]) == 0 && len(outgoing[i]) > 0 {
				best := layers
				for _, k := range outgoing[i] {
					cand := max(depth[links[k].target]-1, 0)
					if cand < best {
						best = cand
					}
				}
				layer = best
			} else {
				layer = depth[i]
			}
		default:
			if len(outgoing[i]) > 0 {
				layer = depth[i]
			} else {
				layer = layers - 1
			}
		}
		into, out, valIn, valOut := 0.0, 0.0, 0.0, 0.0
		for _, k := range incoming[i] {
			into += links[k].value * unit
			valIn += links[k].value
		}
		for _, k := range outgoing[i] {
			out += links[k].value * unit
			valOut += links[k].value
		}
		flow[i] = math.Max(into, out)
		nodes[i] = sankeyPlacedNode{
			layer: layer,
			value: math.Max(valIn, valOut),
			x:     float64(layer) * step,
		}
		columns[layer] = append(columns[layer], i)
	}

	tallest := 1
	for _, col := range columns {
		if len(col) > tallest {
			tallest = len(col)
		}
	}
	gap := opts.nodePadding
	if tallest > 1 {
		gap = math.Min(opts.nodePadding, opts.height/float64(tallest-1))
	}
	scale := math.Inf(1)
	for _, col := range columns {
		sum := 0.0
		for _, i := range col {
			sum += flow[i]
		}
		if sum > 0 {
			room := opts.height - float64(max(len(col)-1, 0))*gap
			if room/sum < scale {
				scale = room / sum
			}
		}
	}
	if math.IsInf(scale, 0) || math.IsNaN(scale) || scale < 0 {
		scale = 0
	}

	claim := math.Max(opts.labelHeight-gap, 0)
	fits := func(s, cl float64) bool {
		for _, col := range columns {
			extent := float64(max(len(col)-1, 0)) * gap
			for _, i := range col {
				extent += math.Max(flow[i]*s, cl)
			}
			if extent > opts.height+1e-6 {
				return false
			}
		}
		return true
	}
	if claim > 0 && !fits(scale, claim) {
		if fits(0, claim) {
			low := 0.0
			for iter := 0; iter < 40; iter++ {
				mid := (low + scale) / 2.0
				if fits(mid, claim) {
					low = mid
				} else {
					scale = mid
				}
			}
			scale = low
		} else {
			claim = 0
		}
	}

	margin := make([]float64, n)
	for k := range links {
		links[k].thickness = links[k].value * unit * scale
	}
	for _, col := range columns {
		y := 0.0
		for _, i := range col {
			nodes[i].height = flow[i] * scale
			margin[i] = math.Max(claim-nodes[i].height, 0) / 2.0
			nodes[i].y = y + margin[i]
			y += nodes[i].height + 2.0*margin[i] + gap
		}
		spare := (opts.height - y + gap) / float64(len(col)+1)
		for k, i := range col {
			nodes[i].y += spare * float64(k+1)
		}
	}

	sourceOffset := make([]float64, len(links))
	targetOffset := make([]float64, len(links))

	stackOut := func(i int) {
		sort.SliceStable(outgoing[i], func(a, b int) bool {
			la, lb := outgoing[i][a], outgoing[i][b]
			ca := nodes[links[la].target].y + nodes[links[la].target].height/2.0
			cb := nodes[links[lb].target].y + nodes[links[lb].target].height/2.0
			if ca != cb {
				return ca < cb
			}
			return la < lb
		})
		y := 0.0
		for _, k := range outgoing[i] {
			sourceOffset[k] = y + links[k].thickness/2.0
			y += links[k].thickness
		}
	}
	stackIn := func(i int) {
		sort.SliceStable(incoming[i], func(a, b int) bool {
			la, lb := incoming[i][a], incoming[i][b]
			ca := nodes[links[la].source].y + nodes[links[la].source].height/2.0
			cb := nodes[links[lb].source].y + nodes[links[lb].source].height/2.0
			if ca != cb {
				return ca < cb
			}
			return la < lb
		})
		y := 0.0
		for _, k := range incoming[i] {
			targetOffset[k] = y + links[k].thickness/2.0
			y += links[k].thickness
		}
	}

	for i := 0; i < n; i++ {
		stackOut(i)
		stackIn(i)
	}

	resolveColumn := func(col []int) {
		sort.SliceStable(col, func(a, b int) bool {
			ia, ib := col[a], col[b]
			ca := nodes[ia].y + nodes[ia].height/2.0
			cb := nodes[ib].y + nodes[ib].height/2.0
			if ca != cb {
				return ca < cb
			}
			return ia < ib
		})
		y := 0.0
		for _, i := range col {
			if nodes[i].y-margin[i] < y {
				nodes[i].y = y + margin[i]
			}
			y = nodes[i].y + nodes[i].height + margin[i] + gap
		}
		y = opts.height
		for idx := len(col) - 1; idx >= 0; idx-- {
			i := col[idx]
			if nodes[i].y+nodes[i].height+margin[i] > y {
				nodes[i].y = y - nodes[i].height - margin[i]
			}
			y = nodes[i].y - margin[i] - gap
		}
	}

	for pass := 0; pass < 6; pass++ {
		pull := math.Pow(0.99, float64(pass))
		for l := layers - 2; l >= 0; l-- {
			for _, i := range columns[l] {
				if len(outgoing[i]) == 0 {
					continue
				}
				stackOut(i)
				weighted, weight, plain := 0.0, 0.0, 0.0
				for _, k := range outgoing[i] {
					t := links[k].target
					level := nodes[t].y + targetOffset[k] - sourceOffset[k]
					weighted += level * links[k].thickness
					weight += links[k].thickness
					plain += (nodes[t].y + nodes[t].height/2.0) - nodes[i].height/2.0
				}
				wanted := plain / float64(len(outgoing[i]))
				if weight > 0 {
					wanted = weighted / weight
				}
				nodes[i].y += (wanted - nodes[i].y) * pull
			}
			resolveColumn(columns[l])
		}
		for i := 0; i < n; i++ {
			stackOut(i)
			stackIn(i)
		}
		for l := 1; l < layers; l++ {
			for _, i := range columns[l] {
				if len(incoming[i]) == 0 {
					continue
				}
				stackIn(i)
				weighted, weight, plain := 0.0, 0.0, 0.0
				for _, k := range incoming[i] {
					s := links[k].source
					level := nodes[s].y + sourceOffset[k] - targetOffset[k]
					weighted += level * links[k].thickness
					weight += links[k].thickness
					plain += (nodes[s].y + nodes[s].height/2.0) - nodes[i].height/2.0
				}
				wanted := plain / float64(len(incoming[i]))
				if weight > 0 {
					wanted = weighted / weight
				}
				nodes[i].y += (wanted - nodes[i].y) * pull
			}
			resolveColumn(columns[l])
		}
		for i := 0; i < n; i++ {
			stackOut(i)
			stackIn(i)
		}
	}

	for k := range links {
		links[k].sourceY = nodes[links[k].source].y + sourceOffset[k]
		links[k].targetY = nodes[links[k].target].y + targetOffset[k]
	}

	return sankeyLayout{nodes: nodes, links: links}, nil
}

// --- Sankey renderer ---

const (
	sankeyLabelGap  = 6.0
	sankeyValueGap  = 15.0
	sankeyLabelRoom = 1.8
	sankeyCareful   = 300
)

func sankeyJSNumber(v float64) string {
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 1) {
		return "Infinity"
	}
	if math.IsInf(v, -1) {
		return "-Infinity"
	}
	if v == 0 {
		return "0"
	}
	abs := math.Abs(v)
	if abs < 1e-6 || abs >= 1e21 {
		return strconv.FormatFloat(v, 'e', -1, 64)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func sankeyRounded(v float64) float64 {
	if math.Abs(v) < 1e15 {
		v = math.Round(v*100.0) / 100.0
	}
	if v == 0 {
		return 0
	}
	return v
}

func sankeyContentID(text string) string {
	var a uint32 = 0x811c9dc5
	var b uint32 = 5381
	for _, r := range text {
		for _, u := range utf16.Encode([]rune{r}) {
			c := uint32(u)
			a = (a ^ c) * 0x01000193
			b = b*33 + c
		}
	}
	return strconv.FormatUint(uint64(a), 36) + strconv.FormatUint(uint64(b), 36)
}

func sankeyNumOpt(conf *YamlMap, key string, fallback, minVal, maxVal float64) float64 {
	if conf == nil {
		return fallback
	}
	if v, ok := conf.Get(key); ok {
		if f, ok := v.AsFloat(); ok && !math.IsNaN(f) && !math.IsInf(f, 0) && f >= minVal {
			return math.Min(f, maxVal)
		}
	}
	return fallback
}

func sankeyTextOpt(conf *YamlMap, key string) string {
	if conf == nil {
		return ""
	}
	v, ok := conf.Get(key)
	if !ok {
		return ""
	}
	switch v.Kind {
	case YamlString:
		return v.Str
	case YamlNumber:
		if !math.IsNaN(v.Number) && !math.IsInf(v.Number, 0) {
			return sankeyJSNumber(v.Number)
		}
	}
	return ""
}

func sankeyIsSafeIDPrefix(p string) bool {
	if p == "" {
		return false
	}
	for i := 0; i < len(p); i++ {
		b := p[i]
		if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-') {
			return false
		}
	}
	return true
}

func renderSankey(model *SankeyModel, ctx *RenderContext) (Rendered, *PeleError) {
	conf := ctx.Config.Section("sankey")
	natural := sankeyNumOpt(conf, "width", 600.0, 1.0, 10000.0)
	res, err := drawSankey(model, conf, ctx, natural, natural)
	if err != nil {
		return Rendered{}, err
	}
	if ctx.Options == nil || ctx.Options.MaxWidth == nil {
		return res, nil
	}
	avail := *ctx.Options.MaxWidth
	if math.IsNaN(avail) || avail <= 0 || res.Width <= avail {
		return res, nil
	}
	floor := math.Min(160.0, natural)
	plot := natural
	res, err = drawSankey(model, conf, ctx, plot, natural)
	if err != nil {
		return Rendered{}, err
	}
	for round := 0; round < 3; round++ {
		if res.Width <= avail || plot <= floor {
			break
		}
		plot = math.Max(floor, plot-(res.Width-avail))
		res, err = drawSankey(model, conf, ctx, plot, natural)
		if err != nil {
			return Rendered{}, err
		}
	}
	return res, nil
}

type sankeyNodeLabel struct {
	value string
	width float64
	after bool
	left  float64
	y     float64
}

func drawSankey(model *SankeyModel, conf *YamlMap, ctx *RenderContext, chartWidth, natural float64) (Rendered, *PeleError) {
	size := 16.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	least := math.Round(size * 0.625)
	small := math.Max(least, math.Round(size*0.875*math.Min(chartWidth/natural, 1.0)))
	pad := 8.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}

	chartHeight := sankeyNumOpt(conf, "height", 400.0, 1.0, 10000.0)
	nodeWidth := math.Min(sankeyNumOpt(conf, "nodeWidth", 10.0, 1.0, 200.0), chartWidth)
	showValues := true
	if conf != nil {
		if v, ok := conf.Get("showValues"); ok {
			if b, ok := v.AsBool(); ok && !b {
				showValues = false
			}
		}
	}
	prefix := DecodeEntities(sankeyTextOpt(conf, "prefix"))
	suffix := DecodeEntities(sankeyTextOpt(conf, "suffix"))
	outlined := false
	alignment := sankeyAlignJustify
	linkColor := "gradient"
	if conf != nil {
		if v, ok := conf.Get("labelStyle"); ok {
			if s, ok := v.AsStr(); ok && s == "outlined" {
				outlined = true
			}
		}
		if v, ok := conf.Get("nodeAlignment"); ok {
			if s, ok := v.AsStr(); ok {
				switch s {
				case "left":
					alignment = sankeyAlignLeft
				case "right":
					alignment = sankeyAlignRight
				case "center":
					alignment = sankeyAlignCenter
				}
			}
		}
		if v, ok := conf.Get("linkColor"); ok {
			if s, ok := v.AsStr(); ok && s != "" {
				linkColor = s
			}
		}
	}
	nodePadding := sankeyNumOpt(conf, "nodePadding", 12.0, 0.0, 200.0)
	if showValues {
		nodePadding += sankeyValueGap
	}

	lay := func(labelSize float64) (sankeyLayout, *PeleError) {
		return layoutSankey(model, sankeyLayoutOpts{
			width:       chartWidth,
			height:      chartHeight,
			nodeWidth:   nodeWidth,
			nodePadding: nodePadding,
			labelHeight: labelSize * 1.15,
			alignment:   alignment,
		})
	}
	sl, err := lay(small)
	if err != nil {
		return Rendered{}, err
	}
	rows := make(map[int]int)
	fullest := 1
	for _, node := range sl.nodes {
		rows[node.layer]++
		if rows[node.layer] > fullest {
			fullest = rows[node.layer]
		}
	}
	crowded := math.Max(least, math.Round(chartHeight/float64(fullest)/sankeyLabelRoom))
	if crowded < small {
		small = crowded
		sl, err = lay(small)
		if err != nil {
			return Rendered{}, err
		}
	}
	nodes := sl.nodes
	links := sl.links
	lineHeight := small * 1.5

	custom := make(map[string]string)
	if conf != nil {
		if v, ok := conf.Get("nodeColors"); ok {
			if nc, ok := v.AsMap(); ok {
				for _, e := range nc.Entries {
					if s, ok := e.Value.AsStr(); ok {
						st := ResolveStyle([]string{"fill:" + s}).Shape
						if st != "" {
							custom[e.Key] = st
						}
					}
				}
			}
		}
	}
	nodeStyle := func(i int) string { return custom[model.Nodes[i].ID] }
	nodeColor := func(i int) string {
		st := nodeStyle(i)
		if strings.HasPrefix(st, ` style="fill:`) && strings.HasSuffix(st, `;"`) {
			return st[len(` style="fill:`) : len(st)-2]
		}
		return ctx.Theme.SeriesColor(i, ctx.Palette)
	}

	central := 0
	most := 0.0
	for _, node := range nodes {
		if node.value > most {
			most = node.value
			central = node.layer
		}
	}

	minX, maxX := 0.0, chartWidth
	minY, maxY := 0.0, chartHeight
	labels := make([]sankeyNodeLabel, len(nodes))
	for i, node := range nodes {
		name := DecodeEntities(model.Nodes[i].ID)
		valStr := ""
		if showValues {
			valStr = prefix + sankeyJSNumber(sankeyRounded(node.value)) + suffix
		}
		combined := name
		if valStr != "" {
			combined = name + " " + valStr
		}
		w := ctx.Measurer.Width(combined, small, TextStyleNone)
		after := node.x < chartWidth/2.0
		if outlined {
			after = node.layer >= central
		}
		x := node.x - sankeyLabelGap
		left := x - w
		if after {
			x = node.x + nodeWidth + sankeyLabelGap
			left = x
		}
		y := node.y + node.height/2.0
		minX = math.Min(minX, left)
		if after {
			maxX = math.Max(maxX, x+w)
		} else {
			maxX = math.Max(maxX, x)
		}
		minY = math.Min(minY, y-small*0.75)
		maxY = math.Max(maxY, y+small*0.75)
		labels[i] = sankeyNodeLabel{value: valStr, width: w, after: after, left: left, y: y}
	}

	bands := make(map[int64][]int)
	if len(nodes) <= sankeyCareful {
		for idx, l := range labels {
			band := int64(math.Floor(l.y / lineHeight))
			for key := band - 2; key <= band+2; key++ {
				bands[key] = append(bands[key], idx)
			}
		}
	}

	title := LayoutLabel(model.Title, false, ctx.Measurer, size, TitleRoom(ctx.Options), TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	inner := math.Max(maxX-minX, title.Width)
	ox := pad - minX + (inner-(maxX-minX))/2.0
	oy := pad + titleHeight - minY
	width := math.Ceil(inner + 2.0*pad)
	height := math.Ceil(maxY - minY + titleHeight + 2.0*pad)

	var labelsOut, nodesOut strings.Builder
	for i, node := range nodes {
		id := model.Nodes[i].ID
		name := DecodeEntities(id)
		h := math.Max(node.height, 1.0)
		// Emit shifted coordinates directly in <g class="pele-node pele-sankey-node"> for accurate HitMap extraction.
		nodesOut.WriteString(fmt.Sprintf(
			`<g class="pele-node pele-sankey-node" data-id="%s"><rect %s rx="%s" fill="%s"%s/></g>`,
			EscText(id),
			RectBox(node.x+ox, node.y+oy, nodeWidth, h),
			Num(math.Min(2.0, h/2.0)),
			ctx.Theme.SeriesColor(i, ctx.Palette),
			nodeStyle(i),
		))

		overlapsLabel := func(selfIdx int, left, y float64) bool {
			band := int64(math.Floor(y / lineHeight))
			nearby := bands[band]
			selfW := labels[selfIdx].width
			for _, otherIdx := range nearby {
				if otherIdx == selfIdx {
					continue
				}
				other := labels[otherIdx]
				if math.Abs(other.y-y) < lineHeight && left < other.left+other.width+sankeyLabelGap && left+selfW > other.left-sankeyLabelGap {
					return true
				}
			}
			return false
		}

		if len(nodes) <= sankeyCareful && overlapsLabel(i, labels[i].left, labels[i].y) {
			baseAfter := labels[i].after
			baseY := labels[i].y
			selfW := labels[i].width
		place:
			for _, dy := range [3]float64{0, -lineHeight, lineHeight} {
				for _, after := range [2]bool{baseAfter, !baseAfter} {
					left := node.x - sankeyLabelGap - selfW
					if after {
						left = node.x + nodeWidth + sankeyLabelGap
					}
					y := baseY + dy
					if overlapsLabel(i, left, y) || left < minX || left+selfW > maxX || y-small*0.75 < minY || y+small*0.75 > maxY {
						continue
					}
					hitsBar := false
					for j, bar := range nodes {
						if j != i && left < bar.x+nodeWidth+sankeyLabelGap && left+selfW > bar.x-sankeyLabelGap &&
							y-small*0.75 < bar.y+bar.height && y+small*0.75 > bar.y {
							hitsBar = true
							break
						}
					}
					if hitsBar {
						continue
					}
					own := math.Max(0, math.Max(node.y-y, y-node.y-node.height))
					nearerOther := false
					for j, bar := range nodes {
						if j != i && bar.x == node.x && math.Max(0, math.Max(bar.y-y, y-bar.y-bar.height)) <= own {
							nearerOther = true
							break
						}
					}
					if nearerOther {
						continue
					}
					labels[i].left = left
					labels[i].y = y
					labels[i].after = after
					break place
				}
			}
		}

		after := labels[i].after
		y := labels[i].y
		valStr := labels[i].value
		x := node.x - sankeyLabelGap
		anchor := "end"
		if after {
			x = node.x + nodeWidth + sankeyLabelGap
			anchor = "start"
		}
		pos := fmt.Sprintf(` x="%s" y="%s" text-anchor="%s"`, Num(x+ox), Num(y+oy+small*0.35), anchor)
		escName := Esc(name)
		text := escName
		if valStr != "" {
			text = fmt.Sprintf(`%s <tspan class="pele-sankey-value" fill="%s">%s</tspan>`, escName, ctx.Theme.Muted(), Esc(valStr))
		}
		labelsOut.WriteString(fmt.Sprintf(`<g class="pele-label" data-id="%s">`, EscText(id)))
		if outlined {
			suf := ""
			if valStr != "" {
				suf = " " + Esc(valStr)
			}
			labelsOut.WriteString(fmt.Sprintf(`<text%s fill="none" stroke="%s" stroke-width="3" stroke-linejoin="round">%s%s</text>`,
				pos, ctx.Theme.Bg(), escName, suf))
		}
		labelsOut.WriteString(fmt.Sprintf(`<text%s>%s</text></g>`, pos, text))
	}

	fixed := ""
	if linkColor != "gradient" && linkColor != "source" && linkColor != "target" {
		fixed = ResolveStyle([]string{"fill:" + linkColor}).Shape
	}
	idPrefix := ""
	if ctx.Options != nil {
		idPrefix = ctx.Options.IDPrefix
	}
	gradient := linkColor == "gradient" && sankeyIsSafeIDPrefix(idPrefix)
	var gradOrder []string
	gradients := make(map[string]string)
	var linksOut strings.Builder

	for _, link := range links {
		end := link.source
		if linkColor == "target" {
			end = link.target
		}
		half := math.Max(link.thickness, 1.0) / 2.0
		x0 := nodes[link.source].x + nodeWidth + ox
		x1 := nodes[link.target].x + ox
		sy := link.sourceY + oy
		ty := link.targetY + oy
		var paint string
		if gradient {
			srcColor := nodeColor(link.source)
			tgtColor := nodeColor(link.target)
			stops := fmt.Sprintf(`x1="%s" x2="%s"><stop offset="0" stop-color="%s"/><stop offset="1" stop-color="%s"/>`,
				Num(x0), Num(x1), srcColor, tgtColor)
			id := fmt.Sprintf("%s-sankey-%s", idPrefix, sankeyContentID(stops))
			if _, ok := gradients[id]; !ok {
				gradOrder = append(gradOrder, id)
				gradients[id] = fmt.Sprintf(`<linearGradient id="%s" gradientUnits="userSpaceOnUse" %s</linearGradient>`, id, stops)
			}
			paint = fmt.Sprintf(`fill="url(#%s) %s"`, id, srcColor)
		} else {
			style := nodeStyle(end)
			if fixed != "" {
				style = fixed
			}
			paint = fmt.Sprintf(`fill="%s"%s`, ctx.Theme.SeriesColor(end, ctx.Palette), style)
		}
		mid := Num((x0 + x1) / 2.0)
		from := EscText(model.Nodes[link.source].ID)
		to := EscText(model.Nodes[link.target].ID)
		linksOut.WriteString(fmt.Sprintf(
			`<g class="pele-edge pele-sankey-link" data-id="%s-&gt;%s"><path d="M%s,%sC%s,%s %s,%s %s,%sL%s,%sC%s,%s %s,%s %s,%sZ" %s><title>%s → %s: %s%s%s</title></path></g>`,
			from, to,
			Num(x0), Num(sy-half),
			mid, Num(sy-half), mid, Num(ty-half), Num(x1), Num(ty-half),
			Num(x1), Num(ty+half),
			mid, Num(ty+half), mid, Num(sy+half), Num(x0), Num(sy+half),
			paint,
			from, to, Esc(prefix), sankeyJSNumber(sankeyRounded(link.value)), Esc(suffix),
		))
	}

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	if len(gradOrder) > 0 {
		content.WriteString("<defs>")
		for _, id := range gradOrder {
			content.WriteString(gradients[id])
		}
		content.WriteString("</defs>")
	}
	content.WriteString(fmt.Sprintf(`<g class="pele-sankey-links" fill-opacity="0.4">%s</g>`, linksOut.String()))
	content.WriteString(fmt.Sprintf(`<g class="pele-sankey-nodes">%s</g>`, nodesOut.String()))
	content.WriteString(fmt.Sprintf(`<g class="pele-labels" font-size="%s">%s</g>`, Num(small), labelsOut.String()))

	return ctx.FinishPlain("sankey", width, height, size, Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr}, content.String()), nil
}
