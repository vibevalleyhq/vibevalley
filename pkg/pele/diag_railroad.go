package pele

import (
	"fmt"
	"strconv"
	"strings"
)

func registerDiag_railroad() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramRailroad,
		Section: "railroad",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseRailroadModel(src, ctx)
		},
	})
}

type rrKind uint8

const (
	rrTerm rrKind = iota
	rrNonTerm
	rrSpecial
	rrSeq
	rrChoice
	rrOpt
	rrZeroMore
	rrOneMore
	rrRepeat
	rrSkip
)

type rrNode struct {
	kind  rrKind
	text  string
	badge string
	items []*rrNode
}

type rrRule struct {
	name string
	root *rrNode
}

type railroadModel struct {
	title, accTitle, accDescr string
	rules                     []rrRule
}

func (m *railroadModel) DiagramType() DiagramType { return DiagramRailroad }

// Lightweight recursive-descent scanner shared by IR, EBNF, ABNF, and PEG notations.
type rrScanner struct {
	s   string
	pos int
}

func (sc *rrScanner) skipWS() {
	for sc.pos < len(sc.s) {
		switch sc.s[sc.pos] {
		case ' ', '\t', '\r', '\n':
			sc.pos++
		default:
			return
		}
	}
}

func (sc *rrScanner) eof() bool {
	sc.skipWS()
	return sc.pos >= len(sc.s)
}

func (sc *rrScanner) peek() byte {
	sc.skipWS()
	if sc.pos >= len(sc.s) {
		return 0
	}
	return sc.s[sc.pos]
}

func (sc *rrScanner) match(lit string) bool {
	sc.skipWS()
	if strings.HasPrefix(sc.s[sc.pos:], lit) {
		sc.pos += len(lit)
		return true
	}
	return false
}

func (sc *rrScanner) readQuoted(q byte) string {
	sc.pos++ // skip opening quote
	var b strings.Builder
	for sc.pos < len(sc.s) {
		ch := sc.s[sc.pos]
		sc.pos++
		if ch == '\\' && sc.pos < len(sc.s) {
			b.WriteByte(sc.s[sc.pos])
			sc.pos++
			continue
		}
		if ch == q {
			break
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func (sc *rrScanner) readIdent() string {
	sc.skipWS()
	start := sc.pos
	for sc.pos < len(sc.s) {
		c := sc.s[sc.pos]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			sc.pos++
		} else {
			break
		}
	}
	return sc.s[start:sc.pos]
}

func rrStripComments(src, notation string) string {
	// Strip EBNF (* ... *) block comments first
	if notation == "ebnf" {
		for {
			s := strings.Index(src, "(*")
			if s < 0 {
				break
			}
			e := strings.Index(src[s+2:], "*)")
			if e < 0 {
				src = src[:s]
				break
			}
			src = src[:s] + src[s+2+e+2:]
		}
	}
	var out strings.Builder
	for line := range strings.SplitSeq(src, "\n") {
		tr := strings.TrimSpace(line)
		if strings.HasPrefix(tr, "%%") ||
			(notation == "abnf" && strings.HasPrefix(tr, ";")) ||
			(notation == "peg" && strings.HasPrefix(tr, "#")) {
			continue
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.String()
}

// --- Notation 1: Functional IR (`sequence(...)`, `choice(...)`, `terminal("...")`, ...) ---

func rrParseIR(sc *rrScanner) *rrNode {
	sc.skipWS()
	if sc.eof() {
		return &rrNode{kind: rrSkip}
	}
	if ch := sc.peek(); ch == '"' || ch == '\'' {
		return &rrNode{kind: rrTerm, text: sc.readQuoted(ch)}
	}
	name := sc.readIdent()
	if !sc.match("(") {
		if name == "" {
			return &rrNode{kind: rrSkip}
		}
		return &rrNode{kind: rrNonTerm, text: name}
	}
	var args []*rrNode
	if sc.peek() != ')' {
		for {
			args = append(args, rrParseIR(sc))
			if !sc.match(",") {
				break
			}
		}
	}
	sc.match(")")
	firstText := func() string {
		if len(args) > 0 {
			return args[0].text
		}
		return ""
	}
	switch strings.ToLower(name) {
	case "terminal", "t":
		return &rrNode{kind: rrTerm, text: firstText()}
	case "nonterminal", "nt":
		return &rrNode{kind: rrNonTerm, text: firstText()}
	case "special", "comment":
		return &rrNode{kind: rrSpecial, text: firstText()}
	case "skip", "empty":
		return &rrNode{kind: rrSkip}
	case "sequence", "seq":
		return &rrNode{kind: rrSeq, items: args}
	case "choice", "alt":
		return &rrNode{kind: rrChoice, items: args}
	case "optional", "opt":
		return &rrNode{kind: rrOpt, items: args}
	case "zeroormore", "star":
		return &rrNode{kind: rrZeroMore, items: args}
	case "oneormore", "plus":
		return &rrNode{kind: rrOneMore, items: args}
	case "repeat":
		return &rrNode{kind: rrRepeat, items: args}
	default:
		return &rrNode{kind: rrSeq, items: args}
	}
}

// --- Notation 2: EBNF (`|`, `,`, `[...]`, `{...}`, `(...)`, `? ... ?`, `a - b`) ---

func rrParseEBNFChoice(sc *rrScanner) *rrNode {
	items := []*rrNode{rrParseEBNFSeq(sc)}
	for sc.match("|") || sc.match("/") {
		items = append(items, rrParseEBNFSeq(sc))
	}
	if len(items) == 1 {
		return items[0]
	}
	return &rrNode{kind: rrChoice, items: items}
}

func rrParseEBNFSeq(sc *rrScanner) *rrNode {
	var items []*rrNode
	for !sc.eof() {
		ch := sc.peek()
		if ch == '|' || ch == '/' || ch == ')' || ch == ']' || ch == '}' || ch == ';' {
			break
		}
		atom := rrParseEBNFAtom(sc)
		if atom == nil {
			break
		}
		// Exception operator `a - b`
		if sc.match("-") {
			exc := rrParseEBNFAtom(sc)
			if exc != nil {
				atom = &rrNode{kind: rrSeq, items: []*rrNode{atom, {kind: rrSpecial, text: "− " + exc.text}}}
			}
		}
		items = append(items, atom)
		sc.match(",")
	}
	if len(items) == 0 {
		return &rrNode{kind: rrSkip}
	}
	if len(items) == 1 {
		return items[0]
	}
	return &rrNode{kind: rrSeq, items: items}
}

func rrParseEBNFAtom(sc *rrScanner) *rrNode {
	switch ch := sc.peek(); ch {
	case '"', '\'':
		return &rrNode{kind: rrTerm, text: sc.readQuoted(ch)}
	case '?':
		sc.pos++
		start := sc.pos
		for sc.pos < len(sc.s) && sc.s[sc.pos] != '?' {
			sc.pos++
		}
		txt := strings.TrimSpace(sc.s[start:sc.pos])
		if sc.pos < len(sc.s) {
			sc.pos++
		}
		return &rrNode{kind: rrSpecial, text: txt}
	case '(':
		sc.pos++
		inner := rrParseEBNFChoice(sc)
		sc.match(")")
		return inner
	case '[':
		sc.pos++
		inner := rrParseEBNFChoice(sc)
		sc.match("]")
		return &rrNode{kind: rrOpt, items: []*rrNode{inner}}
	case '{':
		sc.pos++
		inner := rrParseEBNFChoice(sc)
		sc.match("}")
		return &rrNode{kind: rrZeroMore, items: []*rrNode{inner}}
	default:
		id := sc.readIdent()
		if id == "" {
			if sc.pos < len(sc.s) {
				sc.pos++
			}
			return nil
		}
		return &rrNode{kind: rrNonTerm, text: id}
	}
}

// --- Notation 3: ABNF (`/` choice, whitespace seq, `n*m` / `n` repetition badges, `%x30-39`) ---

func rrParseABNFChoice(sc *rrScanner) *rrNode {
	items := []*rrNode{rrParseABNFSeq(sc)}
	for sc.match("/") {
		items = append(items, rrParseABNFSeq(sc))
	}
	if len(items) == 1 {
		return items[0]
	}
	return &rrNode{kind: rrChoice, items: items}
}

func rrParseABNFSeq(sc *rrScanner) *rrNode {
	var items []*rrNode
	for !sc.eof() {
		ch := sc.peek()
		if ch == '/' || ch == ')' || ch == ']' || ch == ';' {
			break
		}
		item := rrParseABNFRep(sc)
		if item == nil {
			break
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return &rrNode{kind: rrSkip}
	}
	if len(items) == 1 {
		return items[0]
	}
	return &rrNode{kind: rrSeq, items: items}
}

func rrReadDigits(sc *rrScanner) string {
	start := sc.pos
	for sc.pos < len(sc.s) && sc.s[sc.pos] >= '0' && sc.s[sc.pos] <= '9' {
		sc.pos++
	}
	return sc.s[start:sc.pos]
}

func rrParseABNFRep(sc *rrScanner) *rrNode {
	sc.skipWS()
	minStr := rrReadDigits(sc)
	hasStar := false
	maxStr := ""
	if sc.pos < len(sc.s) && sc.s[sc.pos] == '*' {
		hasStar = true
		sc.pos++
		maxStr = rrReadDigits(sc)
	}
	atom := rrParseABNFAtom(sc)
	if atom == nil {
		return nil
	}
	if !hasStar && minStr == "" {
		return atom
	}
	if !hasStar {
		return &rrNode{kind: rrRepeat, badge: minStr + "×", items: []*rrNode{atom}}
	}
	minN, _ := strconv.Atoi(minStr)
	switch {
	case minStr == "" && maxStr == "":
		return &rrNode{kind: rrZeroMore, items: []*rrNode{atom}}
	case minN == 1 && maxStr == "":
		return &rrNode{kind: rrOneMore, items: []*rrNode{atom}}
	case minStr != "" && maxStr != "":
		return &rrNode{kind: rrRepeat, badge: minStr + "–" + maxStr + "×", items: []*rrNode{atom}}
	case minStr != "":
		return &rrNode{kind: rrRepeat, badge: minStr + "+×", items: []*rrNode{atom}}
	default:
		return &rrNode{kind: rrRepeat, badge: "0–" + maxStr + "×", items: []*rrNode{atom}}
	}
}

func rrParseABNFAtom(sc *rrScanner) *rrNode {
	switch ch := sc.peek(); ch {
	case '"':
		return &rrNode{kind: rrTerm, text: sc.readQuoted('"')}
	case '%':
		start := sc.pos
		for sc.pos < len(sc.s) && !strings.ContainsRune(" \t\r\n/()[];", rune(sc.s[sc.pos])) {
			sc.pos++
		}
		return &rrNode{kind: rrSpecial, text: sc.s[start:sc.pos]}
	case '(':
		sc.pos++
		inner := rrParseABNFChoice(sc)
		sc.match(")")
		return inner
	case '[':
		sc.pos++
		inner := rrParseABNFChoice(sc)
		sc.match("]")
		return &rrNode{kind: rrOpt, items: []*rrNode{inner}}
	default:
		id := sc.readIdent()
		if id == "" {
			if sc.pos < len(sc.s) {
				sc.pos++
			}
			return nil
		}
		return &rrNode{kind: rrNonTerm, text: id}
	}
}

// --- Notation 4: PEG (`/` choice, whitespace seq, `!` / `&` predicates, `?`/`*`/`+` suffixes, `.`) ---

func rrParsePEGChoice(sc *rrScanner) *rrNode {
	items := []*rrNode{rrParsePEGSeq(sc)}
	for sc.match("/") {
		items = append(items, rrParsePEGSeq(sc))
	}
	if len(items) == 1 {
		return items[0]
	}
	return &rrNode{kind: rrChoice, items: items}
}

func rrParsePEGSeq(sc *rrScanner) *rrNode {
	var items []*rrNode
	for !sc.eof() {
		ch := sc.peek()
		if ch == '/' || ch == ')' || ch == ';' {
			break
		}
		item := rrParsePEGItem(sc)
		if item == nil {
			break
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return &rrNode{kind: rrSkip}
	}
	if len(items) == 1 {
		return items[0]
	}
	return &rrNode{kind: rrSeq, items: items}
}

func rrParsePEGItem(sc *rrScanner) *rrNode {
	prefix := byte(0)
	if ch := sc.peek(); ch == '!' || ch == '&' {
		prefix = ch
		sc.pos++
	}
	var atom *rrNode
	switch ch := sc.peek(); ch {
	case '"', '\'':
		atom = &rrNode{kind: rrTerm, text: sc.readQuoted(ch)}
	case '.':
		sc.pos++
		atom = &rrNode{kind: rrSpecial, text: "any char"}
	case '[':
		sc.pos++
		start := sc.pos
		for sc.pos < len(sc.s) && sc.s[sc.pos] != ']' {
			sc.pos++
		}
		cls := "[" + sc.s[start:sc.pos] + "]"
		if sc.pos < len(sc.s) {
			sc.pos++
		}
		atom = &rrNode{kind: rrSpecial, text: cls}
	case '(':
		sc.pos++
		atom = rrParsePEGChoice(sc)
		sc.match(")")
	default:
		id := sc.readIdent()
		if id == "" {
			if sc.pos < len(sc.s) {
				sc.pos++
			}
			return nil
		}
		atom = &rrNode{kind: rrNonTerm, text: id}
	}
	if prefix != 0 {
		atom = &rrNode{kind: rrSpecial, text: string(prefix) + atom.text}
	}
	// Suffix quantifiers
	for sc.pos < len(sc.s) {
		switch sc.s[sc.pos] {
		case '?':
			sc.pos++
			atom = &rrNode{kind: rrOpt, items: []*rrNode{atom}}
		case '*':
			sc.pos++
			atom = &rrNode{kind: rrZeroMore, items: []*rrNode{atom}}
		case '+':
			sc.pos++
			atom = &rrNode{kind: rrOneMore, items: []*rrNode{atom}}
		default:
			return atom
		}
	}
	return atom
}

func parseRailroadModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &railroadModel{title: ctx.Title}
	notation := "ir"
	started := false
	var ruleLines []string

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			low := strings.ToLower(line)
			switch {
			case strings.HasPrefix(low, "railroad-ebnf"):
				notation, started = "ebnf", true
			case strings.HasPrefix(low, "railroad-abnf"):
				notation, started = "abnf", true
			case strings.HasPrefix(low, "railroad-peg"):
				notation, started = "peg", true
			case strings.HasPrefix(low, "railroad"):
				notation, started = "ir", true
			default:
				return nil, NewPeleError("No railroad diagram keyword found.", ErrorSyntax).WithDiagramType(DiagramRailroad)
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
		if strings.HasPrefix(strings.ToLower(line), "title ") {
			m.title = strings.Trim(strings.TrimSpace(line[len("title "):]), `"`)
			continue
		}
		ruleLines = append(ruleLines, rawLine)
	}
	if !started {
		return nil, NewPeleError("No railroad diagram keyword found.", ErrorSyntax).WithDiagramType(DiagramRailroad)
	}

	cleaned := rrStripComments(strings.Join(ruleLines, "\n"), notation)
	for raw := range strings.SplitSeq(cleaned, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		line = strings.TrimSuffix(line, ";")
		var name, rhs string
		for _, op := range []string{"::=", "<-", "=/", "="} {
			if l, r, ok := strings.Cut(line, op); ok {
				name, rhs = strings.TrimSpace(l), strings.TrimSpace(r)
				break
			}
		}
		if name == "" || rhs == "" {
			continue
		}
		sc := &rrScanner{s: rhs}
		var root *rrNode
		switch notation {
		case "ebnf":
			root = rrParseEBNFChoice(sc)
		case "abnf":
			root = rrParseABNFChoice(sc)
		case "peg":
			root = rrParsePEGChoice(sc)
		default:
			root = rrParseIR(sc)
		}
		m.rules = append(m.rules, rrRule{name: name, root: root})
	}
	return m, nil
}

// --- Railroad Track Layout & SVG Renderer ---

type rrLayout struct {
	w, up, down float64
	node        *rrNode
	children    []*rrLayout
}

func rrMeasure(n *rrNode, ctx *RenderContext, size float64) *rrLayout {
	if n == nil {
		return &rrLayout{w: 20, up: 10, down: 10, node: &rrNode{kind: rrSkip}}
	}
	const boxH = 26.0
	const gap = 14.0
	const padX = 12.0

	switch n.kind {
	case rrTerm, rrNonTerm, rrSpecial:
		tw := ctx.Measurer.Width(n.text, size, TextStyleNone)
		return &rrLayout{w: max(32.0, tw+padX*2), up: boxH / 2, down: boxH / 2, node: n}
	case rrSkip:
		return &rrLayout{w: 20, up: 10, down: 10, node: n}
	case rrSeq:
		l := &rrLayout{node: n, up: 12, down: 12}
		for i, ch := range n.items {
			cl := rrMeasure(ch, ctx, size)
			l.children = append(l.children, cl)
			if i > 0 {
				l.w += gap
			}
			l.w += cl.w
			l.up = max(l.up, cl.up)
			l.down = max(l.down, cl.down)
		}
		return l
	case rrChoice:
		l := &rrLayout{node: n}
		maxW := 24.0
		totalDown := 0.0
		for i, ch := range n.items {
			cl := rrMeasure(ch, ctx, size)
			l.children = append(l.children, cl)
			maxW = max(maxW, cl.w)
			if i == 0 {
				l.up = cl.up
				totalDown = cl.down
			} else {
				totalDown += 12.0 + cl.up + cl.down
			}
		}
		l.w = maxW + 44.0
		l.down = max(12.0, totalDown)
		return l
	case rrOpt:
		ch := rrMeasure(n.items[0], ctx, size)
		return &rrLayout{w: ch.w + 40.0, up: ch.up + 18.0, down: ch.down, node: n, children: []*rrLayout{ch}}
	case rrZeroMore:
		ch := rrMeasure(n.items[0], ctx, size)
		return &rrLayout{w: ch.w + 44.0, up: ch.up + 18.0, down: ch.down + 18.0, node: n, children: []*rrLayout{ch}}
	case rrOneMore, rrRepeat:
		ch := rrMeasure(n.items[0], ctx, size)
		extraDown := 20.0
		if n.badge != "" {
			extraDown = 26.0
		}
		return &rrLayout{w: ch.w + 40.0, up: ch.up, down: ch.down + extraDown, node: n, children: []*rrLayout{ch}}
	default:
		return &rrLayout{w: 24, up: 12, down: 12, node: n}
	}
}

func rrDraw(out *strings.Builder, l *rrLayout, x, y float64, ctx *RenderContext, size float64) {
	lineCol := ctx.Theme.Line()
	const gap = 14.0
	const r = 8.0

	switch l.node.kind {
	case rrSkip:
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`,
			Num(x), Num(y), Num(x+l.w), Num(y), lineCol))
	case rrTerm, rrNonTerm, rrSpecial:
		h := l.up + l.down
		rx := "3"
		fill := ctx.Theme.Surface()
		dash := ""
		weight := ""
		switch l.node.kind {
		case rrTerm:
			rx = Num(h / 2.0)
			fill = ctx.Theme.SeriesColor(0, ctx.Palette)
			weight = ` font-weight="600"`
		case rrSpecial:
			dash = ` stroke-dasharray="4 3"`
			fill = ctx.Theme.Bg()
		}
		op := "1"
		if l.node.kind == rrTerm {
			op = "0.24"
		}
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="%s" fill="%s" fill-opacity="%s" stroke="%s" stroke-width="1.4"%s/>`,
			Num(x), Num(y-l.up), Num(l.w), Num(h), rx, fill, op, ctx.Theme.Border(), dash))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s"%s fill="%s">%s</text>`,
			Num(x+l.w/2.0), Num(y), Num(size), weight, ctx.Theme.Fg(), EscText(l.node.text)))
	case rrSeq:
		cx := x
		for i, ch := range l.children {
			if i > 0 {
				out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`,
					Num(cx), Num(y), Num(cx+gap), Num(y), lineCol))
				cx += gap
			}
			rrDraw(out, ch, cx, y, ctx, size)
			cx += ch.w
		}
	case rrChoice:
		innerX := x + 22.0
		innerW := l.w - 44.0
		cy := y
		for i, ch := range l.children {
			if i == 0 {
				out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`,
					Num(x), Num(y), Num(innerX), Num(y), lineCol))
				rrDraw(out, ch, innerX, y, ctx, size)
				out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`,
					Num(innerX+ch.w), Num(y), Num(x+l.w), Num(y), lineCol))
				cy = y + ch.down
			} else {
				by := cy + 12.0 + ch.up
				out.WriteString(fmt.Sprintf(`<path d="M %s %s Q %s %s %s %s L %s %s Q %s %s %s %s" fill="none" stroke="%s" stroke-width="1.6"/>`,
					Num(x+4), Num(y), Num(x+12), Num(y), Num(x+12), Num(y+r), Num(x+12), Num(by-r), Num(x+12), Num(by), Num(innerX), Num(by), lineCol))
				rrDraw(out, ch, innerX, by, ctx, size)
				out.WriteString(fmt.Sprintf(`<path d="M %s %s H %s Q %s %s %s %s L %s %s Q %s %s %s %s" fill="none" stroke="%s" stroke-width="1.6"/>`,
					Num(innerX+ch.w), Num(by), Num(innerX+innerW), Num(x+l.w-12), Num(by), Num(x+l.w-12), Num(by-r), Num(x+l.w-12), Num(y+r), Num(x+l.w-12), Num(y), Num(x+l.w-4), Num(y), lineCol))
				cy = by + ch.down
			}
		}
	case rrOpt:
		ch := l.children[0]
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, Num(x), Num(y), Num(x+20), Num(y), lineCol))
		rrDraw(out, ch, x+20, y, ctx, size)
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, Num(x+20+ch.w), Num(y), Num(x+l.w), Num(y), lineCol))
		by := y - ch.up - 12.0
		out.WriteString(fmt.Sprintf(`<path d="M %s %s C %s %s, %s %s, %s %s H %s C %s %s, %s %s, %s %s" fill="none" stroke="%s" stroke-width="1.5"/>`,
			Num(x+4), Num(y), Num(x+12), Num(y), Num(x+12), Num(by), Num(x+20), Num(by), Num(x+20+ch.w), Num(x+l.w-12), Num(by), Num(x+l.w-12), Num(y), Num(x+l.w-4), Num(y), lineCol))
	case rrZeroMore, rrOneMore, rrRepeat:
		ch := l.children[0]
		padL := (l.w - ch.w) / 2.0
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, Num(x), Num(y), Num(x+padL), Num(y), lineCol))
		rrDraw(out, ch, x+padL, y, ctx, size)
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, Num(x+padL+ch.w), Num(y), Num(x+l.w), Num(y), lineCol))
		if l.node.kind == rrZeroMore {
			topY := y - ch.up - 12.0
			out.WriteString(fmt.Sprintf(`<path d="M %s %s C %s %s, %s %s, %s %s H %s C %s %s, %s %s, %s %s" fill="none" stroke="%s" stroke-width="1.5"/>`,
				Num(x+4), Num(y), Num(x+12), Num(y), Num(x+12), Num(topY), Num(x+padL), Num(topY), Num(x+padL+ch.w), Num(x+l.w-12), Num(topY), Num(x+l.w-12), Num(y), Num(x+l.w-4), Num(y), lineCol))
		}
		botY := y + ch.down + 12.0
		out.WriteString(fmt.Sprintf(`<path d="M %s %s C %s %s, %s %s, %s %s H %s C %s %s, %s %s, %s %s" fill="none" stroke="%s" stroke-width="1.5"/>`,
			Num(x+padL+ch.w+8), Num(y), Num(x+l.w-8), Num(y), Num(x+l.w-8), Num(botY), Num(x+padL+ch.w), Num(botY), Num(x+padL), Num(x+8), Num(botY), Num(x+8), Num(y), Num(x+padL-8), Num(y), lineCol))
		if l.node.badge != "" {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
				Num(x+l.w/2.0), Num(botY+12), Num(size*0.8), ctx.Theme.Muted(), EscText(l.node.badge)))
		}
	}
}

func (m *railroadModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	pad := spOptFloat(ctx.Options.Padding, 16.0)

	layouts := make([]*rrLayout, len(m.rules))
	maxW := 160.0
	y := pad
	ruleYs := make([]float64, len(m.rules))
	for i, rule := range m.rules {
		l := rrMeasure(rule.root, ctx, size)
		layouts[i] = l
		ruleYs[i] = y
		maxW = max(maxW, l.w+56.0)
		y += 22.0 + l.up + l.down + 20.0
	}

	totalW := maxW + pad*2
	totalH := max(y+pad, pad*2+40.0)

	var out strings.Builder
	for i, rule := range m.rules {
		l := layouts[i]
		ry := ruleYs[i]
		out.WriteString(fmt.Sprintf(`<g class="pele-rr-rule"><text x="%s" y="%s" font-size="%s" font-weight="700" fill="%s">%s</text>`,
			Num(pad), Num(ry+14), Num(size*1.02), ctx.Theme.Fg(), EscText(rule.name)))
		trackY := ry + 22.0 + l.up
		sx := pad + 10.0
		ex := sx + 16.0 + l.w + 16.0
		out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="4" fill="%s"/>`, Num(sx), Num(trackY), ctx.Theme.Line()))
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, Num(sx+4), Num(trackY), Num(sx+16), Num(trackY), ctx.Theme.Line()))
		rrDraw(&out, l, sx+16, trackY, ctx, size)
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, Num(sx+16+l.w), Num(trackY), Num(ex-4), Num(trackY), ctx.Theme.Line()))
		out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="4" fill="%s" stroke="%s" stroke-width="1.6"/>`, Num(ex), Num(trackY), ctx.Theme.Bg(), ctx.Theme.Line()))
		out.WriteString(`</g>`)
	}

	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("railroad", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
