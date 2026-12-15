package pele

import (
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
