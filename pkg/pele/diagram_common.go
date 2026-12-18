package pele

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

const defaultDirectionBreakpoint = 640.0

// FitWidth draws a chart whose plot can be any width so the whole diagram fits max_width.
func FitWidth(options *RenderOptions, natural, least float64, draw func(plot float64, fitted bool) Rendered) Rendered {
	result := draw(natural, false)
	if options == nil || options.MaxWidth == nil {
		return result
	}
	available := *options.MaxWidth
	if math.IsNaN(available) || available <= 0 || result.Width <= available {
		return result
	}
	floor := math.Min(least, natural)
	plot := natural
	result = draw(plot, true)
	for range 3 {
		if result.Width <= available || plot <= floor {
			break
		}
		plot = math.Max(floor, plot-(result.Width-available))
		result = draw(plot, true)
	}
	return result
}

func TitleRoom(options *RenderOptions) float64 {
	if options != nil && options.MaxWidth != nil && *options.MaxWidth > 0 {
		pad := 8.0
		if options.Padding != nil {
			pad = *options.Padding
		}
		return math.Max(80.0, *options.MaxWidth-2.0*pad)
	}
	return 4000.0
}

func CapWidth(options *RenderOptions, natural, least, around float64) float64 {
	if options != nil && options.MaxWidth != nil && *options.MaxWidth > 0 {
		return math.Max(math.Min(least, natural), math.Min(natural, *options.MaxWidth-around))
	}
	return natural
}

func TurnToFit(options *RenderOptions, draw func(turnDown bool) Rendered) Rendered {
	across := draw(false)
	if options == nil || options.MaxWidth == nil {
		return across
	}
	available := *options.MaxWidth
	if (options.AutoDirection != nil && !*options.AutoDirection) || math.IsNaN(available) || available <= 0 || across.Width <= available {
		return across
	}
	bp := defaultDirectionBreakpoint
	if options.DirectionBreakpoint != nil && *options.DirectionBreakpoint > 0 {
		bp = *options.DirectionBreakpoint
	}
	if available >= bp {
		return across
	}
	down := draw(true)
	if down.Width < across.Width {
		return down
	}
	return across
}

func RunsAcross(dir string) bool {
	return dir == "LR" || dir == "RL"
}

func Tighten(options *RenderOptions, draw func(tight bool) Rendered) Rendered {
	loose := draw(false)
	if options == nil || options.MaxWidth == nil {
		return loose
	}
	available := *options.MaxWidth
	if math.IsNaN(available) || available <= 0 || loose.Width <= available {
		return loose
	}
	tight := draw(true)
	if tight.Width < loose.Width {
		return tight
	}
	return loose
}

type Fitted struct {
	Text  string
	Size  float64
	Width float64
}

func FitText(text string, maxW, size, minSize float64, measurer TextMeasurer, style TextStyle) (Fitted, bool) {
	if text == "" || maxW <= 0 {
		return Fitted{}, false
	}
	if measurer == nil {
		measurer = DefaultMeasurer
	}
	w := measurer.Width(text, size, style)
	if w <= maxW {
		return Fitted{Text: text, Size: size, Width: w}, true
	}
	fitted := math.Max(minSize, math.Floor((size*maxW)/w))
	for fitted >= minSize {
		w = measurer.Width(text, fitted, style)
		if w <= maxW {
			return Fitted{Text: text, Size: fitted, Width: w}, true
		}
		fitted -= 1.0
	}
	chars := []rune(text)
	lo := 0
	hi := max(len(chars)-1, 0)
	for lo < hi {
		mid := (lo + hi + 1) >> 1
		cand := strings.TrimRightFunc(string(chars[:mid]), unicode.IsSpace) + "…"
		if measurer.Width(cand, minSize, style) <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo == 0 {
		return Fitted{}, false
	}
	cut := strings.TrimRightFunc(string(chars[:lo]), unicode.IsSpace) + "…"
	w = measurer.Width(cut, minSize, style)
	if w <= maxW {
		return Fitted{Text: cut, Size: minSize, Width: w}, true
	}
	return Fitted{}, false
}

func isBrTagAt(s string, at int) (int, bool) {
	rest := s[at:]
	if len(rest) < 4 || !strings.EqualFold(rest[:3], "<br") {
		return 0, false
	}
	i := 3
	for i < len(rest) && (rest[i] == ' ' || rest[i] == '\t' || rest[i] == '\n' || rest[i] == '\r') {
		i++
	}
	if i < len(rest) && rest[i] == '/' {
		i++
	}
	if i < len(rest) && rest[i] == '>' {
		return at + i + 1, true
	}
	return 0, false
}

func PlainLabel(raw string, measurer TextMeasurer, size, maxW float64, base TextStyle) Label {
	if raw == "" {
		return EmptyLabel()
	}
	text := raw
	if strings.ContainsRune(raw, '<') || strings.Contains(raw, ":fa-") {
		var b strings.Builder
		b.Grow(len(raw) + 16)
		for i := 0; i < len(raw); {
			if raw[i] == '<' {
				if end, ok := isBrTagAt(raw, i); ok {
					b.WriteString(raw[i:end])
					i = end
					continue
				}
				b.WriteString("&lt;")
				i++
			} else if strings.HasPrefix(raw[i:], ":fa-") {
				b.WriteString("&colon;fa-")
				i += 4
			} else {
				r, sz := utf8.DecodeRuneInString(raw[i:])
				b.WriteRune(r)
				i += sz
			}
		}
		text = b.String()
	}
	return LayoutLabel(text, false, measurer, size, maxW, base, nil, nil)
}

func FitLabel(raw string, measurer TextMeasurer, size, maxW float64, base TextStyle) Label {
	label := PlainLabel(raw, measurer, size, maxW, base)
	if raw == "" || label.Width <= maxW {
		return label
	}
	if measurer == nil {
		measurer = DefaultMeasurer
	}
	var out strings.Builder
	out.Grow(len(raw) + 16)
	width := 0.0
	for i := 0; i < len(raw); {
		var unitEnd int
		if end, ok := isBrTagAt(raw, i); ok {
			unitEnd = end
		} else if end, ok := encodedPlaceholderEnd(raw, i); ok {
			unitEnd = end
		} else if end, ok := htmlEntityEnd(raw, i); ok {
			unitEnd = end
		} else {
			_, sz := utf8.DecodeRuneInString(raw[i:])
			unitEnd = i + sz
		}
		unit := raw[i:unitEnd]
		if strings.TrimSpace(unit) == "" || (len(unit) > 2 && strings.HasPrefix(unit, "<")) {
			width = 0.0
		} else {
			sample := unit
			if len(unit) > 2 && utf8.RuneCountInString(unit) > 1 {
				sample = "x"
			}
			w := measurer.Width(sample, size, base)
			if width > 0 && width+w > maxW {
				out.WriteByte('\n')
				width = 0.0
			}
			width += w
		}
		out.WriteString(unit)
		i = unitEnd
	}
	return PlainLabel(out.String(), measurer, size, maxW, base)
}

func encodedPlaceholderEnd(s string, at int) (int, bool) {
	rest, ok := strings.CutPrefix(s[at:], entityOpen)
	if !ok {
		return 0, false
	}
	rest = strings.TrimPrefix(rest, entityDegree)
	wordLen := 0
	for wordLen < len(rest) && IsWord(rune(rest[wordLen])) {
		wordLen++
	}
	if wordLen == 0 {
		return 0, false
	}
	after := rest[wordLen:]
	if strings.HasPrefix(after, entityClose) {
		consumed := len(s[at:]) - len(after) + len(entityClose)
		return at + consumed, true
	}
	return 0, false
}

func htmlEntityEnd(s string, at int) (int, bool) {
	rest, ok := strings.CutPrefix(s[at:], "&")
	if !ok {
		return 0, false
	}
	rest = strings.TrimPrefix(rest, "#")
	wordLen := 0
	for wordLen < len(rest) && IsWord(rune(rest[wordLen])) {
		wordLen++
	}
	if wordLen == 0 {
		return 0, false
	}
	if wordLen < len(rest) && rest[wordLen] == ';' {
		consumed := len(s[at:]) - len(rest) + wordLen + 1
		return at + consumed, true
	}
	return 0, false
}

func WordAt(src string, at int, word string) bool {
	if at+len(word) > len(src) {
		return false
	}
	for k := 0; k < len(word); k++ {
		c := src[at+k]
		w := word[k]
		if c != w && !(w >= 'a' && w <= 'z' && c == w-32) {
			return false
		}
	}
	return true
}

func pairTildes(text string) string {
	count := strings.Count(text, "~")
	if count <= 1 {
		return text
	}
	lead := count%2 == 1 && strings.HasPrefix(text, "~")
	chars := []rune(text)
	var at []int
	start := 0
	if lead {
		start = 1
	}
	for i := start; i < len(chars); i++ {
		if chars[i] == '~' {
			at = append(at, i)
		}
	}
	lo, hi := 0, len(at)-1
	for lo < hi {
		chars[at[lo]] = '<'
		chars[at[hi]] = '>'
		lo++
		hi--
	}
	return string(chars)
}

func ParseGenericTypes(input string) string {
	if !strings.ContainsRune(input, '~') {
		return input
	}
	var sets []string
	start := 0
	for i := 0; i < len(input); i++ {
		if input[i] == ',' {
			sets = append(sets, input[start:i], ",")
			start = i + 1
		}
	}
	sets = append(sets, input[start:])
	var output []string
	for i := 0; i < len(sets); {
		if sets[i] == "," && i > 0 && i+1 < len(sets) && strings.Count(sets[i-1], "~") == 1 && strings.Count(sets[i+1], "~") == 1 {
			combined := sets[i-1] + "," + sets[i+1]
			output = output[:len(output)-1]
			output = append(output, pairTildes(combined))
			i += 2
			continue
		}
		output = append(output, pairTildes(sets[i]))
		i++
	}
	return strings.Join(output, "")
}

func IconSVG(name string, x, y, side float64, icons IconResolver) string {
	inner := ""
	if icons != nil {
		inner = icons(name)
	}
	return fmt.Sprintf(`<svg class="pele-icon" data-icon="%s" %s viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">%s</svg>`,
		EscText(name), RectBox(x, y, side, side), inner)
}

// --- Shared lexer helpers (ported from diagram/common/lex.rs) ---

func collapseSingleSpace(text string) string {
	trimmed := strings.TrimSpace(text)
	var out strings.Builder
	out.Grow(len(trimmed))
	inSpace := false
	for _, ch := range trimmed {
		if ch == ' ' || ch == '\t' {
			if !inSpace {
				out.WriteByte(' ')
				inSpace = true
			}
		} else {
			inSpace = false
			out.WriteRune(ch)
		}
	}
	return out.String()
}

func TitleValue(text string) string {
	if _, after, ok := strings.Cut(text, "title"); ok {
		return collapseSingleSpace(after)
	}
	return ""
}

func AccTitleValue(text string) string {
	if _, after, ok := strings.Cut(text, "accTitle"); ok {
		rest := after
		if _, after, ok := strings.Cut(rest, ":"); ok {
			return collapseSingleSpace(after)
		}
	}
	return ""
}

func AccDescrValue(text string) string {
	_, after, ok := strings.Cut(text, "accDescr")
	if !ok {
		return ""
	}
	rest := after
	p := 0
	for p < len(rest) && (rest[p] == ' ' || rest[p] == '\t') {
		p++
	}
	if p < len(rest) && rest[p] == ':' {
		return collapseSingleSpace(rest[p+1:])
	}
	if open := strings.IndexByte(rest, '{'); open >= 0 {
		if closeRel := strings.IndexByte(rest[open+1:], '}'); closeRel >= 0 {
			inner := rest[open+1 : open+1+closeRel]
			var lines []string
			for _, line := range strings.FieldsFunc(inner, func(r rune) bool { return r == '\n' || r == '\r' }) {
				trimmed := strings.TrimSpace(line)
				if trimmed != "" {
					lines = append(lines, collapseSingleSpace(trimmed))
				}
			}
			return strings.Join(lines, "\n")
		}
	}
	return ""
}

func StringValue(text string) string {
	if len(text) < 2 {
		return ""
	}
	inner := text[1 : len(text)-1]
	if !strings.ContainsRune(inner, '\\') {
		return inner
	}
	var out strings.Builder
	out.Grow(len(inner))
	for i := 0; i < len(inner); {
		if inner[i] == '\\' && i+1 < len(inner) {
			i++
			r, sz := utf8.DecodeRuneInString(inner[i:])
			switch r {
			case 'b':
				out.WriteByte('\b')
			case 'f':
				out.WriteByte('\f')
			case 'n':
				out.WriteByte('\n')
			case 'r':
				out.WriteByte('\r')
			case 't':
				out.WriteByte('\t')
			case 'v':
				out.WriteByte('\v')
			case '0':
				out.WriteByte(0)
			default:
				out.WriteRune(r)
			}
			i += sz
		} else {
			r, sz := utf8.DecodeRuneInString(inner[i:])
			out.WriteRune(r)
			i += sz
		}
	}
	return out.String()
}

func ScanKeyword(src string, at int, word string) (int, bool) {
	if !strings.HasPrefix(src[at:], word) {
		return 0, false
	}
	end := at + len(word)
	rest := src[end:]
	if rest == "" || strings.HasPrefix(rest, "%%") || isFirstRuneSpace(rest) {
		return end, true
	}
	return 0, false
}

func ScanWhitespace(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	return p, p > at
}

func ScanNewline(src string, at int) (int, bool) {
	if at+1 < len(src) && src[at] == '\r' && src[at+1] == '\n' {
		return at + 2, true
	}
	if at < len(src) && src[at] == '\n' {
		return at + 1, true
	}
	return 0, false
}

func ScanSingleLineComment(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if p+1 < len(src) && src[p] == '%' && src[p+1] == '%' {
		p += 2
		for p < len(src) && src[p] != '\n' && src[p] != '\r' {
			p++
		}
		return p, true
	}
	return 0, false
}

func ScanString(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	quote := src[at]
	if quote != '"' && quote != '\'' {
		return 0, false
	}
	p := at + 1
	for p < len(src) {
		b := src[p]
		if b == quote {
			return p + 1, true
		}
		if b == '\\' {
			if p+1 >= len(src) || src[p+1] == '\n' || src[p+1] == '\r' {
				return 0, false
			}
			_, sz := utf8.DecodeRuneInString(src[p+1:])
			p += 1 + sz
		} else {
			p++
		}
	}
	return 0, false
}

func SkipSpaces(src string, p int) int {
	n := len(src)
	for p < n {
		b := src[p]
		if b < 128 {
			if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == 0x0b || b == 0x0c {
				p++
			} else {
				break
			}
		} else {
			r, sz := utf8.DecodeRuneInString(src[p:])
			if IsSpace(r) {
				p += sz
			} else {
				break
			}
		}
	}
	return p
}

func SkipHSpaces(src string, p int) int {
	n := len(src)
	for p < n {
		b := src[p]
		if b < 128 {
			if b == ' ' || b == '\t' || b == 0x0b || b == 0x0c {
				p++
			} else {
				break
			}
		} else {
			r, sz := utf8.DecodeRuneInString(src[p:])
			if IsSpace(r) && r != '\n' && r != '\r' {
				p += sz
			} else {
				break
			}
		}
	}
	return p
}

func FindLineEnd(src string, p int) int {
	n := len(src)
	for p < n {
		b := src[p]
		if b == '\n' || b == '\r' {
			break
		}
		if b >= 128 {
			r, sz := utf8.DecodeRuneInString(src[p:])
			if r == '\u2028' || r == '\u2029' {
				break
			}
			p += sz
			continue
		}
		p++
	}
	return p
}

func TrimAccTitle(text string) string {
	return strings.TrimLeftFunc(text, IsSpace)
}

func CollapseNewlineWS(text string) string {
	if !strings.ContainsRune(text, '\n') {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); {
		r, sz := utf8.DecodeRuneInString(text[i:])
		out.WriteRune(r)
		i += sz
		if r == '\n' {
			for i < len(text) {
				nr, nsz := utf8.DecodeRuneInString(text[i:])
				if IsSpace(nr) {
					i += nsz
				} else {
					break
				}
			}
		}
	}
	return out.String()
}

func ReplaceNLSpaces(s string) string {
	if !strings.ContainsRune(s, '\n') {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '\n' {
			out.WriteString("<br/>")
			i = SkipSpaces(s, i+1)
		} else {
			r, sz := utf8.DecodeRuneInString(s[i:])
			out.WriteRune(r)
			i += sz
		}
	}
	return out.String()
}

func registerDiag_requirement() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramRequirement,
		Section: "requirement",
		ParseFn: parseRequirementModel,
	})
}

type reqNode struct {
	name      string
	kind      string // requirement|functionalRequirement|...|element
	isElement bool
	fields    map[string]string
	classes   []string
	styles    []string
}

type reqEdge struct {
	id, from, to, rel string
}

type reqModel struct {
	title     string
	accTitle  string
	accDescr  string
	nodes     []*reqNode
	byName    map[string]*reqNode
	edges     []reqEdge
	classDefs map[string][]string
}

func (m *reqModel) DiagramType() DiagramType { return DiagramRequirement }

func (m *reqModel) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(m.nodes))
	for _, n := range m.nodes {
		nodes[n.name] = ModelNodeMeta{ID: n.name, Label: n.name}
	}
	edges := make([]ModelEdgeMeta, 0, len(m.edges))
	for _, e := range m.edges {
		edges = append(edges, ModelEdgeMeta{ID: e.id, FromID: e.from, ToID: e.to, Label: e.rel})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *reqModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return drawRequirement(m, ctx), nil
}

func (m *reqModel) ensureNode(name string) *reqNode {
	if n, ok := m.byName[name]; ok {
		return n
	}
	n := &reqNode{name: name, kind: "requirement", fields: map[string]string{}}
	m.byName[name] = n
	m.nodes = append(m.nodes, n)
	return n
}

func parseRequirementModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &reqModel{title: ctx.Title, byName: map[string]*reqNode{}, classDefs: map[string][]string{}}
	started := false
	var cur *reqNode

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "requirementdiagram") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramRequirement, src, 0, "Expected requirementDiagram header", false, ctx.Origin)
		}
		if cur != nil {
			if line == "}" {
				cur = nil
				continue
			}
			if k, v, ok := strings.Cut(line, ":"); ok {
				cur.fields[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"`)
			}
			continue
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
		switch kw {
		case "title":
			m.title = strings.TrimSpace(line[len(fields[0]):])
			continue
		case "classdef":
			if len(fields) >= 3 {
				name := fields[1]
				rest := strings.TrimSpace(line[strings.Index(line, name)+len(name):])
				m.classDefs[name] = append(m.classDefs[name], strings.Split(rest, ",")...)
			}
			continue
		case "class":
			if len(fields) >= 3 {
				cls := fields[len(fields)-1]
				ids := strings.TrimSuffix(strings.TrimSpace(line[len(fields[0]):]), cls)
				for id := range strings.SplitSeq(ids, ",") {
					if n, ok := m.byName[strings.TrimSpace(id)]; ok {
						n.classes = append(n.classes, cls)
					}
				}
			}
			continue
		case "style":
			if len(fields) >= 3 {
				id := fields[1]
				rest := strings.TrimSpace(line[strings.Index(line, id)+len(id):])
				if n, ok := m.byName[id]; ok {
					n.styles = append(n.styles, strings.Split(rest, ",")...)
				}
			}
			continue
		}

		// Block declaration: `<kind> <name> {`
		if before, ok := strings.CutSuffix(line, "{"); ok {
			head := strings.TrimSpace(before)
			parts := strings.Fields(head)
			if len(parts) >= 2 {
				kind := parts[0]
				name := strings.Trim(strings.Join(parts[1:], " "), `"`)
				n := m.ensureNode(name)
				n.kind = kind
				n.isElement = strings.EqualFold(kind, "element")
				cur = n
				continue
			}
		}

		// Relationships: `a - rel -> b` or `a <- rel - b`
		if lhs, rhs, ok := strings.Cut(line, "->"); ok {
			if from, rel, hasDash := strings.Cut(lhs, "-"); hasDash {
				fromID := strings.Trim(strings.TrimSpace(from), `"`)
				toID := strings.Trim(strings.TrimSpace(rhs), `"`)
				relName := strings.TrimSpace(rel)
				m.ensureNode(fromID)
				m.ensureNode(toID)
				m.edges = append(m.edges, reqEdge{
					id:   fmt.Sprintf("L-%s-%s-%d", fromID, toID, len(m.edges)),
					from: fromID, to: toID, rel: relName,
				})
				continue
			}
		}
		if lhs, rhs, ok := strings.Cut(line, "<-"); ok {
			if rel, to, hasDash := strings.Cut(rhs, "-"); hasDash {
				fromID := strings.Trim(strings.TrimSpace(to), `"`)
				toID := strings.Trim(strings.TrimSpace(lhs), `"`)
				relName := strings.TrimSpace(rel)
				m.ensureNode(fromID)
				m.ensureNode(toID)
				m.edges = append(m.edges, reqEdge{
					id:   fmt.Sprintf("L-%s-%s-%d", fromID, toID, len(m.edges)),
					from: fromID, to: toID, rel: relName,
				})
				continue
			}
		}
	}

	if !started {
		return nil, SyntaxError(DiagramRequirement, src, 0, "Expected requirementDiagram header", false, ctx.Origin)
	}
	return m, nil
}

func reqLines(n *reqNode) []string {
	var out []string
	if n.isElement {
		if v := n.fields["type"]; v != "" {
			out = append(out, "Type: "+v)
		}
		if v := n.fields["docref"]; v != "" {
			out = append(out, "Doc Ref: "+v)
		}
		return out
	}
	for _, kv := range [][2]string{{"id", "ID"}, {"text", "Text"}, {"risk", "Risk"}, {"verifymethod", "Verification"}} {
		if v := n.fields[kv[0]]; v != "" {
			out = append(out, kv[1]+": "+v)
		}
	}
	return out
}

func drawRequirement(m *reqModel, ctx *RenderContext) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 15.0)
	small := math.Round(size * 0.8)
	tiny := math.Round(size * 0.75)

	index := make(map[string]int, len(m.nodes))
	cnodes := make([]layout.CNode, len(m.nodes))
	bodyLines := make([][]string, len(m.nodes))

	for i, n := range m.nodes {
		index[n.name] = i
		lines := reqLines(n)
		bodyLines[i] = lines
		w := math.Max(180.0, ctx.Measurer.Width(n.name, size, TextStyleBold)+28.0)
		w = math.Max(w, ctx.Measurer.Width("«"+n.kind+"»", tiny, TextStyleNone)+28.0)
		for _, l := range lines {
			w = math.Max(w, math.Min(260.0, ctx.Measurer.Width(l, small, TextStyleNone)+24.0))
		}
		h := 44.0 + float64(len(lines))*18.0 + 12.0
		cnodes[i] = layout.NewCNode(w, h, -1)
	}

	cedges := make([]layout.CEdge, 0, len(m.edges))
	edgeLabels := make([]Label, 0, len(m.edges))
	for _, e := range m.edges {
		src, dst := index[e.from], index[e.to]
		lbl := LayoutLabel("«"+e.rel+"»", false, ctx.Measurer, small, 160.0, TextStyleNone, nil, nil)
		edgeLabels = append(edgeLabels, lbl)
		cedges = append(cedges, layout.NewCEdge(src, dst, 1, lbl.Width+10, lbl.Height+4))
	}

	res := layout.CompoundLayout(cnodes, cedges, layout.DirTB, layout.LayeredOptions{
		NodeSep: 44.0, EdgeSep: 18.0, RankSep: 64.0, PortSep: 20.0,
	})
	framed := FrameCompoundLayout(cnodes, cedges, res, m.title, size, 4000.0, ctx)

	var nodesOut, edgesOut, labelsOut strings.Builder
	surface, border, muted, lineCol := ctx.Theme.Surface(), ctx.Theme.Border(), ctx.Theme.Muted(), ctx.Theme.Line()

	for i, n := range m.nodes {
		c := &cnodes[i]
		var rawStyles []string
		for _, cl := range n.classes {
			rawStyles = append(rawStyles, m.classDefs[cl]...)
		}
		rawStyles = append(rawStyles, n.styles...)
		st := ResolveStyle(rawStyles)
		color := InkFill(st.Shape, st.Text, ctx.Theme, "")
		x, y := -c.W/2, -c.H/2
		headH := 42.0
		var body strings.Builder
		body.WriteString(fmt.Sprintf(`<rect %s rx="4" fill="%s" stroke="%s"%s/>`, RectBox(x, y, c.W, c.H), surface, border, st.Shape))
		body.WriteString(fmt.Sprintf(`<text x="0" y="%s" font-size="%s" text-anchor="middle" fill="%s">«%s»</text>`, Num(y+15), Num(tiny), muted, EscText(n.kind)))
		body.WriteString(fmt.Sprintf(`<text class="pele-label" x="0" y="%s" font-size="%s" font-weight="%s" text-anchor="middle"%s>%s</text>`, Num(y+33), Num(size), ctx.Theme.BoldWeight(), color, EscText(n.name)))
		if len(bodyLines[i]) > 0 {
			body.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>`, Num(x), Num(y+headH), Num(x+c.W), Num(y+headH), border))
			for li, l := range bodyLines[i] {
				body.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s"%s>%s</text>`, Num(x+10), Num(y+headH+15+float64(li)*18), Num(small), color, EscText(l)))
			}
		}
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-requirement" data-id="%s" %s>%s</g>`, EscText(n.name), TranslateAttr(c.X, c.Y), body.String()))
	}

	for i := range cedges {
		ce, e, lbl := &cedges[i], m.edges[i], &edgeLabels[i]
		if len(ce.Route) < 6 {
			continue
		}
		path := RoutePath(ce.Route, "", 0, MarkerTrim("arrow_point"), nil, nil)
		marks := Marker("arrow_point", path.EX, path.EY, path.EDX, path.EDY, lineCol, "none")
		dash := ` stroke-dasharray="5 4"`
		if strings.EqualFold(e.rel, "contains") {
			dash = ""
		}
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge pele-req-edge" data-id="%s"><path d="%s"%s/>%s</g>`, EscText(e.id), path.D, dash, marks))
		labelsOut.WriteString(EdgeLabelSVG(e.id, lbl, ce.LabelX, ce.LabelY, "", ctx.Theme, ctx.Icons))
	}

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))
	AppendEdgeLayers(&content, "", edgesOut.String(), "", labelsOut.String(), &small, ctx.Theme)
	content.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))

	return ctx.Finish("requirement", framed.Width, framed.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, content.String(), nil)
}

func spOptFloat(p *float64, fallback float64) float64 {
	if p != nil && *p > 0 {
		return *p
	}
	return fallback
}

func registerDiag_info() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramInfo,
		Section: "info",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseInfoModel(src, ctx)
		},
	})
}

type infoModel struct {
	title, accTitle, accDescr string
}

func (m *infoModel) DiagramType() DiagramType { return DiagramInfo }

func parseInfoModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &infoModel{title: ctx.Title}
	started := false
	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "info") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramInfo, src, 0, "Expected info header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				m.accTitle = v
			}
		} else if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
				m.accDescr = v
			}
		} else if strings.HasPrefix(strings.ToLower(line), "title ") {
			m.title = strings.Trim(strings.TrimSpace(line[len("title "):]), `"`)
		}
	}
	if !started {
		return nil, SyntaxError(DiagramInfo, src, 0, "Expected info header", false, ctx.Origin)
	}
	return m, nil
}

func (m *infoModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 14.0)
	pad := spOptFloat(ctx.Options.Padding, 16.0)
	const version = "Pele v0.1.0"
	tw := max(140.0, ctx.Measurer.Width(version, size, TextStyleBold)+36.0)
	boxH := 48.0
	body := fmt.Sprintf(`<g class="pele-info-card"><rect x="%s" y="%s" width="%s" height="%s" rx="8" fill="%s" stroke="%s" stroke-width="1.5"/>`+
		`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text></g>`,
		Num(pad), Num(pad), Num(tw), Num(boxH), ctx.Theme.Surface(), ctx.Theme.Border(),
		Num(pad+tw/2.0), Num(pad+boxH/2.0), Num(size), ctx.Theme.Fg(), version)
	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, tw+pad*2, boxH+pad*2, body, ctx.Theme)
	return ctx.Finish("info", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
