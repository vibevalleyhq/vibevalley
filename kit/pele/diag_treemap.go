package pele

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

func registerDiag_treemap() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramTreemap,
		Section: "treemap",
		ParseFn: parseTreemapModel,
	})
}

type TreemapNode struct {
	Name              string
	IsSection         bool
	Children          []TreemapNode
	HasValue          bool
	Value             float64
	ClassSelector     string
	CSSCompiledStyles []string
}

type TreemapModel struct {
	Title    string
	AccTitle string
	AccDescr string
	Roots    []TreemapNode
	Classes  map[string][]string
}

func (m *TreemapModel) DiagramType() DiagramType { return DiagramTreemap }

func (m *TreemapModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderTreemap(m, ctx), nil
}

// --- Treemap Parser ---

type tmTokKind uint8

const (
	tmTokEOF tmTokKind = iota
	tmTokAccDescr
	tmTokAccTitle
	tmTokTitle
	tmTokKeyword
	tmTokClassDef
	tmTokStyleSeparator
	tmTokSeparator
	tmTokComma
	tmTokIndentation
	tmTokID
	tmTokNumber
	tmTokString
)

func tmTokName(k tmTokKind) string {
	switch k {
	case tmTokAccDescr:
		return "ACC_DESCR"
	case tmTokAccTitle:
		return "ACC_TITLE"
	case tmTokTitle:
		return "TITLE"
	case tmTokKeyword:
		return "TREEMAP_KEYWORD"
	case tmTokClassDef:
		return "CLASS_DEF"
	case tmTokStyleSeparator:
		return "STYLE_SEPARATOR"
	case tmTokSeparator:
		return "SEPARATOR"
	case tmTokComma:
		return "COMMA"
	case tmTokIndentation:
		return "INDENTATION"
	case tmTokID:
		return "ID2"
	case tmTokNumber:
		return "NUMBER2"
	case tmTokString:
		return "STRING2"
	default:
		return "EOF"
	}
}

type tmToken struct {
	kind  tmTokKind
	start int
	end   int
}

func tmScanTitleBeforeWord(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if !strings.HasPrefix(src[p:], "title") {
		return 0, false
	}
	p += 5
	if p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
		for p < len(src) && src[p] != '\n' && src[p] != '\r' {
			if src[p] == '%' && p+1 < len(src) && src[p+1] == '%' {
				break
			}
			p++
		}
		return p, true
	}
	if p < len(src) && IsWord(rune(src[p])) {
		return 0, false
	}
	return p, true
}

func tmScanClassDef(src string, at int) (int, bool) {
	if !strings.HasPrefix(src[at:], "classDef") {
		return 0, false
	}
	p := at + 8
	wsStart := p
	for p < len(src) {
		r, sz := utf8.DecodeRuneInString(src[p:])
		if !IsSpace(r) {
			break
		}
		p += sz
	}
	if p == wsStart || p >= len(src) {
		return 0, false
	}
	first := src[p]
	if !(IsLetter(rune(first)) || first == '_') {
		return 0, false
	}
	nameStart := p
	p++
	for p < len(src) && IsWord(rune(src[p])) {
		p++
	}
	if p-nameStart < 2 {
		return 0, false
	}
	afterName := p
	ws2 := p
	for ws2 < len(src) {
		r, sz := utf8.DecodeRuneInString(src[ws2:])
		if !IsSpace(r) {
			break
		}
		ws2 += sz
	}
	if ws2 > afterName {
		s := ws2
		for s < len(src) && src[s] != ';' && src[s] != '\r' && src[s] != '\n' {
			s++
		}
		p = s
	}
	if p < len(src) && src[p] == ';' {
		p++
	}
	return p, true
}

func tmParseClassDefText(text string) (string, string) {
	p := 8
	for p < len(text) {
		r, sz := utf8.DecodeRuneInString(text[p:])
		if !IsSpace(r) {
			break
		}
		p += sz
	}
	nameStart := p
	for p < len(text) && IsWord(rune(text[p])) {
		p++
	}
	className := text[nameStart:p]
	rest := strings.TrimSuffix(text[p:], ";")
	ws := 0
	for ws < len(rest) {
		r, sz := utf8.DecodeRuneInString(rest[ws:])
		if !IsSpace(r) {
			break
		}
		ws += sz
	}
	styleText := ""
	if ws > 0 && ws < len(rest) {
		styleText = rest[ws:]
	}
	return className, styleText
}

func tmScanPlainString(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	quote := src[at]
	if quote != '"' && quote != '\'' {
		return 0, false
	}
	rel := strings.IndexByte(src[at+1:], quote)
	if rel < 0 {
		return 0, false
	}
	return at + 1 + rel + 1, true
}

func tmScanID(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	first := src[at]
	if !(IsLetter(rune(first)) || first == '_') {
		return 0, false
	}
	p := at + 1
	for p < len(src) && IsWord(rune(src[p])) {
		p++
	}
	return p, true
}

func tmScanNumber(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (IsDigit(rune(src[p])) || src[p] == '_' || src[p] == '.' || src[p] == ',') {
		p++
	}
	return p, p > at
}

func tmJSParseFloat(raw string) float64 {
	cleaned := strings.ReplaceAll(raw, ",", "")
	s := strings.TrimLeftFunc(cleaned, IsSpace)
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := false
	for i < len(s) && IsDigit(rune(s[i])) {
		digits = true
		i++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && IsDigit(rune(s[i])) {
			digits = true
			i++
		}
	}
	if !digits {
		return math.NaN()
	}
	v, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

func tokenizeTreemap(src string, origin *SourceMap) ([]tmToken, *PeleError) {
	var tokens []tmToken
	unclosedDescr := false
	n := len(src)
	p := 0
	for p < n {
		b := src[p]
		if b == '\t' || b == ' ' || b == 'a' {
			if end, ok := chartScanAccDescr(src, p, &unclosedDescr); ok {
				tokens = append(tokens, tmToken{tmTokAccDescr, p, end})
				p = end
				continue
			}
			if end, ok := chartScanAccTitle(src, p); ok {
				tokens = append(tokens, tmToken{tmTokAccTitle, p, end})
				p = end
				continue
			}
		}
		if b == '\t' || b == ' ' || b == 't' {
			if end, ok := tmScanTitleBeforeWord(src, p); ok {
				tokens = append(tokens, tmToken{tmTokTitle, p, end})
				p = end
				continue
			}
		}
		if b == 't' {
			if strings.HasPrefix(src[p:], "treemap-beta") {
				tokens = append(tokens, tmToken{tmTokKeyword, p, p + 12})
				p += 12
				continue
			}
			if strings.HasPrefix(src[p:], "treemap") {
				tokens = append(tokens, tmToken{tmTokKeyword, p, p + 7})
				p += 7
				continue
			}
		}
		if b == 'c' {
			if end, ok := tmScanClassDef(src, p); ok {
				tokens = append(tokens, tmToken{tmTokClassDef, p, end})
				p = end
				continue
			}
		}
		if b == ':' {
			if strings.HasPrefix(src[p:], ":::") {
				tokens = append(tokens, tmToken{tmTokStyleSeparator, p, p + 3})
				p += 3
			} else {
				tokens = append(tokens, tmToken{tmTokSeparator, p, p + 1})
				p++
			}
			continue
		}
		if b == ',' {
			tokens = append(tokens, tmToken{tmTokComma, p, p + 1})
			p++
			continue
		}
		if b == ' ' || b == '\t' {
			if end, ok := ScanWhitespace(src, p); ok {
				tokens = append(tokens, tmToken{tmTokIndentation, p, end})
				p = end
				continue
			}
		}
		if b == '%' && p+1 < n && src[p+1] == '%' {
			p += 2
			for p < n && src[p] != '\n' {
				p++
			}
			continue
		}
		if b == '\r' || b == '\n' {
			if end, ok := ScanNewline(src, p); ok {
				p = end
				continue
			}
		}
		if IsLetter(rune(b)) || b == '_' {
			if end, ok := tmScanID(src, p); ok {
				tokens = append(tokens, tmToken{tmTokID, p, end})
				p = end
				continue
			}
		}
		if IsDigit(rune(b)) || b == '_' || b == '.' || b == ',' {
			if end, ok := tmScanNumber(src, p); ok {
				tokens = append(tokens, tmToken{tmTokNumber, p, end})
				p = end
				continue
			}
		}
		if b == '"' || b == '\'' {
			if end, ok := tmScanPlainString(src, p); ok {
				tokens = append(tokens, tmToken{tmTokString, p, end})
				p = end
				continue
			}
		}
		return nil, SyntaxError(DiagramTreemap, src, p, "", true, origin)
	}
	tokens = append(tokens, tmToken{tmTokEOF, n, n})
	return tokens, nil
}

type tmParsedRow struct {
	isClassDef    bool
	indent        int
	className     string
	styleText     string
	name          string
	isLeaf        bool
	value         float64
	classSelector string
}

func tmBuildHierarchy(rows []tmParsedRow, classes map[string][]string) []TreemapNode {
	type stackEntry struct {
		level int
		node  TreemapNode
	}
	var roots []TreemapNode
	var stack []stackEntry

	popOne := func() {
		finished := stack[len(stack)-1].node
		stack = stack[:len(stack)-1]
		if len(stack) > 0 {
			stack[len(stack)-1].node.Children = append(stack[len(stack)-1].node.Children, finished)
		} else {
			roots = append(roots, finished)
		}
	}

	for _, r := range rows {
		if r.isClassDef {
			continue
		}
		var styles []string
		if r.classSelector != "" {
			if s, ok := classes[r.classSelector]; ok && len(s) > 0 {
				styles = append([]string(nil), s...)
			}
		}
		node := TreemapNode{
			Name:              r.name,
			IsSection:         !r.isLeaf,
			HasValue:          r.isLeaf,
			Value:             r.value,
			ClassSelector:     r.classSelector,
			CSSCompiledStyles: styles,
		}
		for len(stack) > 0 && stack[len(stack)-1].level >= r.indent {
			popOne()
		}
		if r.isLeaf {
			if len(stack) > 0 {
				stack[len(stack)-1].node.Children = append(stack[len(stack)-1].node.Children, node)
			} else {
				roots = append(roots, node)
			}
		} else {
			stack = append(stack, stackEntry{level: r.indent, node: node})
		}
	}
	for len(stack) > 0 {
		popOne()
	}
	return roots
}

func parseTreemapModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	tokens, err := tokenizeTreemap(src, ctx.Origin)
	if err != nil {
		return nil, err
	}
	i := 0
	kind := func() tmTokKind { return tokens[i].kind }
	textAt := func(idx int) string { return src[tokens[idx].start:tokens[idx].end] }
	take := func() string {
		s := textAt(i)
		i++
		return s
	}
	accept := func(k tmTokKind) bool {
		if kind() != k {
			return false
		}
		i++
		return true
	}
	fail := func(expected string) *PeleError {
		found := "end of input"
		if kind() != tmTokEOF {
			found = "`" + textAt(i) + "`"
		}
		at := tokens[i].start
		if kind() == tmTokEOF {
			k := i
			for k > 0 && strings.TrimSpace(textAt(k-1)) == "" {
				k--
			}
			if k > 0 {
				at = tokens[k-1].end
			}
		}
		return SyntaxError(DiagramTreemap, src, at, fmt.Sprintf("Expecting %s but found %s.", expected, found), false, ctx.Origin)
	}
	expect := func(k tmTokKind) (string, *PeleError) {
		if kind() != k {
			return "", fail(fmt.Sprintf("token of type '%s'", tmTokName(k)))
		}
		return take(), nil
	}

	if _, err := expect(tmTokKeyword); err != nil {
		return nil, err
	}

	var astTitle, astAccTitle, astAccDescr string
	var rows []tmParsedRow
	classes := make(map[string][]string)

	for kind() != tmTokEOF {
		k := kind()
		switch k {
		case tmTokAccDescr:
			astAccDescr = AccDescrValue(take())
		case tmTokAccTitle:
			astAccTitle = AccTitleValue(take())
		case tmTokTitle:
			astTitle = TitleValue(take())
		case tmTokIndentation, tmTokString, tmTokClassDef:
			indent := 0
			if k == tmTokIndentation {
				indent = len(take())
			}
			if kind() == tmTokClassDef {
				cn, st := tmParseClassDefText(take())
				rows = append(rows, tmParsedRow{isClassDef: true, indent: indent, className: cn, styleText: st})
				normalized := strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(st, `\,`, "§§§"), ",", ";"), "§§§", ",")
				for decl := range strings.SplitSeq(normalized, ";") {
					classes[cn] = append(classes[cn], decl)
				}
				continue
			}
			rawStr, err := expect(tmTokString)
			if err != nil {
				return nil, err
			}
			name := rawStr[1 : len(rawStr)-1]
			after := i
			if tokens[i].kind == tmTokIndentation {
				after = i + 1
			}
			if tokens[after].kind == tmTokSeparator || tokens[after].kind == tmTokComma {
				i = after + 1
				accept(tmTokIndentation)
				numStr, err := expect(tmTokNumber)
				if err != nil {
					return nil, err
				}
				val := tmJSParseFloat(numStr)
				sel := ""
				if accept(tmTokStyleSeparator) {
					sel, err = expect(tmTokID)
					if err != nil {
						return nil, err
					}
				}
				rows = append(rows, tmParsedRow{indent: indent, name: name, isLeaf: true, value: val, classSelector: sel})
			} else {
				sel := ""
				if accept(tmTokStyleSeparator) {
					sel, err = expect(tmTokID)
					if err != nil {
						return nil, err
					}
				}
				rows = append(rows, tmParsedRow{indent: indent, name: name, isLeaf: false, classSelector: sel})
			}
		default:
			return nil, fail("a node, a class definition, or a title")
		}
	}

	resolvedTitle := astTitle
	if resolvedTitle == "" {
		resolvedTitle = ctx.Title
	}
	accTitle := ""
	if astAccTitle != "" {
		accTitle = TrimAccTitle(astAccTitle)
	}
	accDescr := ""
	if astAccDescr != "" {
		accDescr = CollapseNewlineWS(astAccDescr)
	}

	return &TreemapModel{
		Title:    resolvedTitle,
		AccTitle: accTitle,
		AccDescr: accDescr,
		Roots:    tmBuildHierarchy(rows, classes),
		Classes:  classes,
	}, nil
}

// --- Treemap Value Formatter ---

type tmValueFormatter struct {
	plus      bool
	dollar    bool
	comma     bool
	hasPrec   bool
	precision int
	trim      bool
	kind      byte
}

func tmParseValueFormatter(raw string) tmValueFormatter {
	spec := raw
	if spec == "$0,0" {
		spec = "$,"
	}
	chars := []rune(spec)
	i := 0
	isAlign := func(r rune) bool { return r == '<' || r == '>' || r == '=' || r == '^' }
	if i+1 < len(chars) && isAlign(chars[i+1]) {
		i += 2
	} else if i < len(chars) && isAlign(chars[i]) {
		i++
	}
	plus := false
	if i < len(chars) && (chars[i] == '-' || chars[i] == '+' || chars[i] == '(' || chars[i] == ' ') {
		plus = chars[i] == '+'
		i++
	}
	dollar := false
	if i < len(chars) && chars[i] == '$' {
		dollar = true
		i++
	}
	for i < len(chars) && IsDigit(chars[i]) {
		i++
	}
	comma := false
	if i < len(chars) && chars[i] == ',' {
		comma = true
		i++
	}
	hasPrec := false
	prec := 0
	if i < len(chars) && chars[i] == '.' {
		i++
		start := i
		for i < len(chars) && IsDigit(chars[i]) {
			i++
		}
		if i == start {
			return tmValueFormatter{comma: true}
		}
		v, err := strconv.Atoi(string(chars[start:i]))
		if err != nil || v > 20 {
			v = 20
		}
		hasPrec = true
		prec = v
	}
	trim := false
	if i < len(chars) && chars[i] == '~' {
		trim = true
		i++
	}
	var kind byte
	if i < len(chars) && (IsLetter(chars[i]) || chars[i] == '%') {
		kind = byte(chars[i])
		i++
	}
	if i != len(chars) {
		return tmValueFormatter{comma: true}
	}
	return tmValueFormatter{
		plus:      plus,
		dollar:    dollar,
		comma:     comma,
		hasPrec:   hasPrec,
		precision: prec,
		trim:      trim,
		kind:      kind,
	}
}

func tmGroupDigits(digits string) string {
	var out strings.Builder
	out.Grow(len(digits) + len(digits)/3)
	n := len(digits)
	for i := range n {
		if i > 0 && (n-i)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteByte(digits[i])
	}
	return out.String()
}

func tmFormatExpJS(val float64, prec int) string {
	raw := strconv.FormatFloat(val, 'e', prec, 64)
	if mant, exp, ok := strings.Cut(raw, "e"); ok {
		sign := "+"
		if strings.HasPrefix(exp, "-") {
			sign = "-"
			exp = exp[1:]
		} else if strings.HasPrefix(exp, "+") {
			exp = exp[1:]
		}
		exp = strings.TrimLeft(exp, "0")
		if exp == "" {
			exp = "0"
		}
		return mant + "e" + sign + exp
	}
	return raw
}

func tmFormatDefaultJS(abs float64, hasPrec bool, precision int) string {
	if math.IsNaN(abs) {
		return "NaN"
	}
	if math.IsInf(abs, 0) {
		return "Infinity"
	}
	if abs == 0 {
		return "0"
	}
	p := 12
	if hasPrec {
		p = precision
	}
	if p < 1 {
		p = 1
	}
	rounded, err := strconv.ParseFloat(strconv.FormatFloat(abs, 'e', p-1, 64), 64)
	if err != nil {
		rounded = abs
	}
	if rounded == 0 {
		return "0"
	}
	if rounded < 1e-6 || rounded >= 1e21 {
		raw := strconv.FormatFloat(rounded, 'e', -1, 64)
		if mant, exp, ok := strings.Cut(raw, "e"); ok {
			sign := "+"
			if strings.HasPrefix(exp, "-") {
				sign = "-"
				exp = exp[1:]
			} else if strings.HasPrefix(exp, "+") {
				exp = exp[1:]
			}
			exp = strings.TrimLeft(exp, "0")
			if exp == "" {
				exp = "0"
			}
			return mant + "e" + sign + exp
		}
		return raw
	}
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

func (f tmValueFormatter) format(value float64) string {
	abs := math.Abs(value)
	suffix := ""
	var body string
	switch f.kind {
	case 'f':
		p := 6
		if f.hasPrec {
			p = f.precision
		}
		body = strconv.FormatFloat(abs, 'f', p, 64)
	case '%':
		suffix = "%"
		p := 6
		if f.hasPrec {
			p = f.precision
		}
		body = strconv.FormatFloat(abs*100.0, 'f', p, 64)
	case 'd':
		body = strconv.FormatFloat(math.Round(abs), 'f', 0, 64)
	case 'e':
		p := 6
		if f.hasPrec {
			p = f.precision
		}
		body = tmFormatExpJS(abs, p)
	default:
		body = tmFormatDefaultJS(abs, f.hasPrec, f.precision)
	}

	if f.trim && strings.ContainsRune(body, '.') && !strings.ContainsRune(body, 'e') {
		body = strings.TrimRight(body, "0")
		body = strings.TrimSuffix(body, ".")
	}
	if f.comma && !strings.ContainsRune(body, 'e') {
		if dot := strings.IndexByte(body, '.'); dot >= 0 {
			body = tmGroupDigits(body[:dot]) + body[dot:]
		} else {
			body = tmGroupDigits(body)
		}
	}
	sign := ""
	if value < 0 {
		sign = "-"
	} else if f.plus {
		sign = "+"
	}
	prefix := ""
	if f.dollar {
		prefix = "$"
	}
	return sign + prefix + body + suffix
}

// --- Treemap Squarified Layout ---

type tmBoxNode struct {
	node     *TreemapNode
	parent   int // -1 for root
	series   int
	value    float64
	children []int
	headed   bool
	header   float64
	x, y     float64
	w, h     float64
}

type tmInsets struct {
	gap    float64
	header float64
	short  float64
	side   float64
}

func tmClamp(v, lo, hi float64) float64 {
	if v >= lo {
		return math.Min(v, hi)
	}
	return lo
}

func tmSquarify(boxes []tmBoxNode, indices []int, total float64, rx, ry, rw, rh, gap float64) {
	rest := total
	from := 0
	for from < len(indices) {
		scale := (rw * rh) / rest
		side := math.Min(rw, rh)
		sum := boxes[indices[from]].value * scale
		largest := sum
		worst := math.Max((side*side*largest)/(sum*sum), (sum*sum)/(side*side*largest))
		to := from + 1
		for to < len(indices) {
			smallest := boxes[indices[to]].value * scale
			next := sum + smallest
			ratio := math.Max((side*side*largest)/(next*next), (next*next)/(side*side*smallest))
			if ratio > worst {
				break
			}
			worst = ratio
			sum = next
			to++
		}
		thickness := sum / side
		offset := 0.0
		for k, idx := range indices[from:to] {
			val := boxes[idx].value
			length := (val * scale) / thickness
			if from+k == to-1 {
				length = side - offset
			}
			var bx, by, bw, bh float64
			if rw >= rh {
				bx, by, bw, bh = rx, ry+offset, thickness, length
			} else {
				bx, by, bw, bh = rx+offset, ry, length, thickness
			}
			gx := 0.0
			if math.Round(bx+bw-gap/2.0) > math.Round(bx+gap/2.0) {
				gx = gap / 2.0
			}
			gy := 0.0
			if math.Round(by+bh-gap/2.0) > math.Round(by+gap/2.0) {
				gy = gap / 2.0
			}
			b := &boxes[idx]
			b.x = math.Round(bx + gx)
			b.y = math.Round(by + gy)
			b.w = math.Round(bx+bw-gx) - b.x
			b.h = math.Round(by+bh-gy) - b.y
			offset += length
			rest -= val
		}
		if rw >= rh {
			rx += thickness
			rw -= thickness
		} else {
			ry += thickness
			rh -= thickness
		}
		from = to
	}
}

func layoutTreemap(roots []TreemapNode, width, height float64, insets tmInsets) ([]tmBoxNode, []int) {
	makeBox := func(node *TreemapNode, parent, series int) tmBoxNode {
		val := 0.0
		if !node.IsSection && node.HasValue && !math.IsNaN(node.Value) && !math.IsInf(node.Value, 0) && node.Value > 0 {
			val = node.Value
		}
		return tmBoxNode{
			node:   node,
			parent: parent,
			series: series,
			value:  val,
		}
	}

	var boxes []tmBoxNode
	top := make([]int, 0, len(roots))
	for idx := range roots {
		id := len(boxes)
		boxes = append(boxes, makeBox(&roots[idx], -1, idx))
		top = append(top, id)
	}

	for i := 0; i < len(boxes); i++ {
		series := boxes[i].series
		childrenNodes := boxes[i].node.Children
		if len(childrenNodes) == 0 {
			continue
		}
		childIDs := make([]int, 0, len(childrenNodes))
		for ci := range childrenNodes {
			cid := len(boxes)
			boxes = append(boxes, makeBox(&childrenNodes[ci], i, series))
			childIDs = append(childIDs, cid)
		}
		boxes[i].children = childIDs
	}

	for _, boxe := range slices.Backward(boxes) {
		if p := boxe.parent; p >= 0 {
			boxes[p].value += boxe.value
		}
	}

	var placed []int
	place := func(children []int, x, y, w, h float64) {
		var shown []int
		total := 0.0
		for _, id := range children {
			if boxes[id].value > 0 {
				shown = append(shown, id)
				total += boxes[id].value
			}
		}
		sort.SliceStable(shown, func(a, b int) bool {
			return boxes[shown[a]].value > boxes[shown[b]].value
		})
		if len(shown) == 0 || math.IsNaN(total) || math.IsInf(total, 0) {
			return
		}
		w = math.Max(w, 0.0)
		h = math.Max(h, 0.0)
		if w > 0 && h > 0 {
			tmSquarify(boxes, shown, total, x-insets.gap/2.0, y-insets.gap/2.0, w+insets.gap, h+insets.gap, insets.gap)
		}
		for _, id := range shown {
			b := &boxes[id]
			x0 := tmClamp(b.x, x, x+w)
			y0 := tmClamp(b.y, y, y+h)
			b.w = tmClamp(b.x+b.w, x0, x+w) - x0
			b.h = tmClamp(b.y+b.h, y0, y+h) - y0
			b.x = x0
			b.y = y0
			placed = append(placed, id)
		}
	}

	place(top, 0.0, 0.0, width, height)
	for cursor := 0; cursor < len(placed); cursor++ {
		id := placed[cursor]
		if len(boxes[id].children) == 0 {
			continue
		}
		bx, by, bw, bh := boxes[id].x, boxes[id].y, boxes[id].w, boxes[id].h
		topInset := insets.short
		if bh-insets.header-insets.side >= 12.0 {
			topInset = insets.header
		}
		headed := bw > math.Max(24.0, 2.0*insets.side) && bh-topInset-insets.side >= 8.0
		boxes[id].headed = headed
		if headed {
			boxes[id].header = topInset
		}
		kids := boxes[id].children
		if headed {
			place(kids, bx+insets.side, by+topInset, bw-2.0*insets.side, bh-topInset-insets.side)
		} else {
			place(kids, bx, by, bw, bh)
		}
	}
	return boxes, placed
}

// --- Treemap Rendering ---

const (
	tmHeader      = 28.0
	tmShortHeader = 18.0
	tmSide        = 6.0
	tmLine        = 1.25
)

func tmTitlePart(raw string) string {
	return strings.TrimSpace(Esc(strings.TrimSpace(DecodeEntities(raw))))
}

func tmLeafCount(roots []TreemapNode) int {
	count := 0
	var stack []*TreemapNode
	for i := range roots {
		stack = append(stack, &roots[i])
	}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node.IsSection {
			for i := range node.Children {
				stack = append(stack, &node.Children[i])
			}
		} else if node.HasValue && !math.IsNaN(node.Value) && !math.IsInf(node.Value, 0) && node.Value > 0 {
			count++
		}
	}
	return count
}

func tmCorners(attrs string, b *tmBoxNode, theme *SvgTheme) string {
	capR := math.Min(b.w, b.h) / 4.0
	if theme.IsResolved() {
		if strings.Contains(attrs, " rx=") || strings.Contains(attrs, "rx:") {
			return attrs
		}
		r := math.Max(0.0, math.Min(theme.Palette().Radius, capR))
		return fmt.Sprintf(`%s rx="%s"`, attrs, Num(r))
	}
	if capR < 4.0 {
		return strings.ReplaceAll(theme.Rounded(attrs), "rx:var(--_r)", fmt.Sprintf("rx:min(var(--_r),%spx)", Num(capR)))
	}
	return theme.Rounded(attrs)
}

func tmOption(cfg *DiagramConfig, key string, fallback, minVal, maxVal float64) float64 {
	if cfg == nil {
		return fallback
	}
	sec := cfg.Section("treemap")
	if sec == nil {
		return fallback
	}
	if v, ok := getMapFloat(sec, key); ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= minVal {
		return math.Min(v, maxVal)
	}
	return fallback
}

func renderTreemap(model *TreemapModel, ctx *RenderContext) Rendered {
	size := 16.0
	var optPad *float64
	if ctx.Options != nil {
		if ctx.Options.FontSize != nil {
			size = *ctx.Options.FontSize
		}
		optPad = ctx.Options.Padding
	}
	small := math.Round(size * 0.875)
	tiny := math.Round(size * 0.75)
	least := math.Round(size * 0.5625)

	var sec *YamlMap
	if ctx.Config != nil {
		sec = ctx.Config.Section("treemap")
	}
	pad := tmOption(ctx.Config, "diagramPadding", 8.0, 0.0, 2000.0)
	if optPad != nil {
		pad = *optPad
	}

	width := math.Round(CapWidth(ctx.Options, tmOption(ctx.Config, "nodeWidth", 64.0, 1.0, 400.0)*10.0, 200.0, 2.0*pad))
	height := math.Round(tmOption(ctx.Config, "nodeHeight", 40.0, 1.0, 400.0) * 10.0)
	showValues := true
	if sec != nil {
		if v, ok := getMapBool(sec, "showValues"); ok && !v {
			showValues = false
		}
	}
	valFmtSpec := ","
	if sec != nil {
		if s, ok := getMapStr(sec, "valueFormat"); ok {
			valFmtSpec = s
		}
	}
	formatter := tmParseValueFormatter(valFmtSpec)
	leavesN := float64(tmLeafCount(model.Roots))
	if leavesN < 1 {
		leavesN = 1
	}
	crowd := math.Max(0.0, math.Min(1.0, math.Log10((width*height)/leavesN/800.0)))
	boxes, placed := layoutTreemap(model.Roots, width, height, tmInsets{
		gap:    tmOption(ctx.Config, "padding", math.Round(2.0+2.0*crowd), 0.0, 200.0),
		header: tmHeader,
		short:  tmShortHeader,
		side:   math.Round(3.0 + 3.0*crowd),
	})

	title := LayoutLabel(model.Title, false, ctx.Measurer, size, TitleRoom(ctx.Options), TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 8.0
	}
	left := pad + math.Max((title.Width-width)/2.0, 0.0)
	top := pad + titleHeight

	var sectionsSVG, leavesSVG strings.Builder

	for _, boxID := range placed {
		b := &boxes[boxID]
		node := b.node
		style := ResolveStyle(node.CSSCompiledStyles)
		color := ctx.Theme.SeriesColor(b.series, ctx.Palette)
		x := left + b.x
		y := top + b.y
		name := strings.TrimSpace(DecodeEntities(node.Name))
		value := ""
		if showValues {
			value = formatter.format(b.value)
		}
		groupID := fmt.Sprintf(`data-id="%s">`, EscText(node.Name))

		own := tmTitlePart(node.Name)
		var pathParts []string
		if own != "" {
			pathParts = append(pathParts, own)
		}
		for pid := b.parent; pid >= 0; pid = boxes[pid].parent {
			p := &boxes[pid]
			if p.headed {
				break
			}
			secName := tmTitlePart(p.node.Name)
			if secName != "" {
				pathParts = append([]string{secName}, pathParts...)
			}
		}
		full := strings.Join(pathParts, " › ")
		tooltip := func(drawn string, hasDrawn bool) string {
			if full == "" || (hasDrawn && drawn == name && full == own) {
				return ""
			}
			return fmt.Sprintf("<title>%s</title>", full)
		}

		rectPrefix := fmt.Sprintf(`<rect %s fill="%s"`, RectBox(x, y, b.w, b.h), color)
		textStyle := style.TextStyle()
		var ink string
		if SetsFill(style.Shape) {
			ink = InkFill(style.Shape, style.Text, ctx.Theme, "")
		} else {
			ink = ctx.Palette.SeriesInkFill(b.series, ctx.Theme)
		}
		extraCls := ClassNames(node.ClassSelector)

		if node.IsSection {
			var text strings.Builder
			drawn := ""
			hasDrawn := false
			if b.headed {
				isShort := b.header < tmHeader
				labelSize := small
				if isShort {
					labelSize = tiny
				}
				if style.FontSize != nil {
					labelSize = *style.FontSize
				}
				valueSize := tiny
				if style.FontSize != nil {
					valueSize = *style.FontSize
				}
				room := b.w - 2.0*tmSide - 4.0
				valueWidth := 0.0
				if value != "" {
					valueWidth = ctx.Measurer.Width(value, valueSize, textStyle)
				}
				withValue := !isShort && valueWidth > 0 && room-valueWidth-12.0 >= 3.0*labelSize
				baseline := y + b.header/2.0 + 1.0
				if labelSize*tmLine < b.header {
					avail := room
					if withValue {
						avail = room - valueWidth - 12.0
					}
					if lbl, ok := FitText(name, avail, labelSize, labelSize, ctx.Measurer, textStyle|TextStyleBold); ok {
						fsAttr := ""
						if isShort {
							fsAttr = fmt.Sprintf(` font-size="%s"`, Num(labelSize))
						}
						text.WriteString(fmt.Sprintf(`<text %s font-weight="%s"%s%s%s>%s</text>`,
							XYAttrs(x+tmSide+2.0, baseline+labelSize*0.35),
							ctx.Theme.HeadingWeight(), fsAttr, ink, style.Text, Esc(lbl.Text)))
						drawn = lbl.Text
						hasDrawn = true
					}
				}
				if withValue && valueSize*tmLine <= tmHeader {
					valFill := ink
					if valFill == "" {
						valFill = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
					}
					text.WriteString(fmt.Sprintf(`<text class="pele-value" %s font-size="%s" text-anchor="end"%s%s>%s</text>`,
						XYAttrs(x+b.w-tmSide-2.0, baseline+valueSize*0.35),
						Num(tiny), valFill, style.Text, Esc(value)))
				}
			}
			tint := ` fill-opacity="0.12"`
			if SetsFill(style.Shape) {
				tint = ""
			}
			var shape string
			if b.headed {
				rawAttrs := fmt.Sprintf(`%s stroke="%s"%s`, tint, color, style.Shape)
				shape = fmt.Sprintf("%s%s/>", rectPrefix, tmCorners(rawAttrs, b, ctx.Theme))
			} else {
				shape = fmt.Sprintf(`<rect %s fill="none"/>`, RectBox(x, y, b.w, b.h))
			}
			sectionsSVG.WriteString(fmt.Sprintf(`<g class="pele-node pele-section%s" %s%s%s%s</g>`,
				extraCls, groupID, tooltip(drawn, hasDrawn), shape, text.String()))
			continue
		}

		room := b.w - 8.0
		smallest := least
		if style.FontSize != nil {
			smallest = *style.FontSize
		}
		var tallest float64
		if style.FontSize == nil {
			tallest = math.Min(size, math.Floor((b.h-4.0)/tmLine))
		} else if *style.FontSize*tmLine <= b.h-4.0 {
			tallest = *style.FontSize
		}
		var text string
		drawn := ""
		hasDrawn := false
		if tallest >= smallest {
			if lbl, ok := FitText(name, room, tallest, smallest, ctx.Measurer, textStyle); ok {
				drawn = lbl.Text
				hasDrawn = true
				cxStr := Num(x + b.w/2.0)
				cy := y + b.h/2.0
				valueSize := math.Max(least, math.Round(lbl.Size*0.8))
				if style.FontSize != nil {
					valueSize = *style.FontSize
				}
				linesH := (lbl.Size + valueSize) * tmLine
				if value != "" && linesH <= b.h-4.0 && ctx.Measurer.Width(value, valueSize, textStyle) <= room {
					first := cy - linesH/2.0 + (lbl.Size*tmLine)/2.0
					second := cy + linesH/2.0 - (valueSize*tmLine)/2.0
					text = fmt.Sprintf(
						`<text x="%s" y="%s" font-size="%s"%s%s>%s</text><text class="pele-value" x="%s" y="%s" font-size="%s"%s%s>%s</text>`,
						cxStr, Num(first+lbl.Size*0.35), Num(lbl.Size), ink, style.Text, Esc(lbl.Text),
						cxStr, Num(second+valueSize*0.35), Num(valueSize), ink, style.Text, Esc(value),
					)
				} else {
					text = fmt.Sprintf(`<text x="%s" y="%s" font-size="%s"%s%s>%s</text>`,
						cxStr, Num(cy+lbl.Size*0.35), Num(lbl.Size), ink, style.Text, Esc(lbl.Text))
				}
			}
		}
		leavesSVG.WriteString(fmt.Sprintf(`<g class="pele-node pele-leaf%s" %s%s%s%s/>%s</g>`,
			extraCls, groupID, tooltip(drawn, hasDrawn), rectPrefix, tmCorners(style.Shape, b, ctx.Theme), text))
	}

	totalWidth := math.Ceil(math.Max(width, title.Width) + 2.0*pad)
	totalHeight := math.Ceil(height + titleHeight + 2.0*pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	if sectionsSVG.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-sections" font-size="%s">%s</g>`, Num(small), sectionsSVG.String()))
	}
	if leavesSVG.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-leaves" text-anchor="middle" fill="%s">%s</g>`, ctx.Theme.Bg(), leavesSVG.String()))
	}

	return ctx.FinishPlain(
		"treemap",
		totalWidth, totalHeight, size,
		Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr},
		content.String(),
	)
}
