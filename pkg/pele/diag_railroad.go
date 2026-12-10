package pele

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type RailroadNodeKind uint8

const (
	RailroadTerminal RailroadNodeKind = iota
	RailroadNonTerminal
	RailroadSpecial
	RailroadSequence
	RailroadChoice
	RailroadOptional
	RailroadRepetition
)

type RailroadNode struct {
	Kind     RailroadNodeKind
	Text     string
	Children []RailroadNode
	Element  *RailroadNode
	Min      float64
	Max      float64 // +Inf when unbounded
}

type RailroadRule struct {
	Name       string
	Definition RailroadNode
}

type RailroadNotation uint8

const (
	RailroadNotationIR RailroadNotation = iota
	RailroadNotationEbnf
	RailroadNotationAbnf
	RailroadNotationPeg
)

func (n RailroadNotation) String() string {
	switch n {
	case RailroadNotationIR:
		return "railroad"
	case RailroadNotationEbnf:
		return "ebnf"
	case RailroadNotationAbnf:
		return "abnf"
	case RailroadNotationPeg:
		return "peg"
	default:
		return "railroad"
	}
}

type RailroadModel struct {
	Notation RailroadNotation
	Title    string
	AccTitle string
	AccDescr string
	Rules    []RailroadRule
}

func (m *RailroadModel) DiagramType() DiagramType { return DiagramRailroad }

// --- Node constructors ---

func rrTerminal(val string) RailroadNode { return RailroadNode{Kind: RailroadTerminal, Text: val} }
func rrNonTerminal(name string) RailroadNode {
	return RailroadNode{Kind: RailroadNonTerminal, Text: name}
}
func rrSpecial(text string) RailroadNode { return RailroadNode{Kind: RailroadSpecial, Text: text} }

func rrOptional(el RailroadNode) RailroadNode {
	cp := el
	return RailroadNode{Kind: RailroadOptional, Element: &cp}
}

func rrRepetition(el RailroadNode, minVal, maxVal float64) RailroadNode {
	cp := el
	return RailroadNode{Kind: RailroadRepetition, Element: &cp, Min: minVal, Max: maxVal}
}

func rrSequence(elems []RailroadNode) RailroadNode {
	if len(elems) == 1 {
		return elems[0]
	}
	return RailroadNode{Kind: RailroadSequence, Children: elems}
}

func rrChoice(alts []RailroadNode) RailroadNode {
	if len(alts) == 1 {
		return alts[0]
	}
	return RailroadNode{Kind: RailroadChoice, Children: alts}
}

// --- Shared railroad lexer & grammar helpers ---

type rrParsedGrammar struct {
	title    string
	accTitle string
	accDescr string
	rules    []RailroadRule
}

func rrScanAccTitle(src string, at int) (int, bool) {
	if !strings.HasPrefix(src[at:], "accTitle") {
		return 0, false
	}
	p := at + 8
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if p >= len(src) || src[p] != ':' {
		return 0, false
	}
	p++
	for p < len(src) && src[p] != '\n' && src[p] != '\r' {
		if src[p] == '%' && p+1 < len(src) && src[p+1] == '%' {
			break
		}
		p++
	}
	return p, true
}

func rrScanAccDescr(src string, at int, unclosedAt *int) (int, bool) {
	if !strings.HasPrefix(src[at:], "accDescr") {
		return 0, false
	}
	n := len(src)
	p := at + 8
	for p < n && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if p < n && src[p] == ':' {
		p++
		for p < n && src[p] != '\n' && src[p] != '\r' {
			if src[p] == '%' && p+1 < n && src[p+1] == '%' {
				break
			}
			p++
		}
		return p, true
	}
	p = SkipSpaces(src, p)
	if p >= n || src[p] != '{' || p >= *unclosedAt {
		return 0, false
	}
	if rel := strings.IndexByte(src[p+1:], '}'); rel >= 0 {
		return p + 1 + rel + 1, true
	}
	*unclosedAt = p
	return 0, false
}

func rrScanTitle(src string, at int, allowUnderscore bool) (int, bool) {
	if !strings.HasPrefix(src[at:], "title") {
		return 0, false
	}
	p := at + 5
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
	if p < len(src) {
		b := src[p]
		cont := false
		if allowUnderscore {
			cont = IsWord(rune(b)) || b == '-'
		} else {
			cont = spIsASCIIAlnum(b) || b == '-'
		}
		if cont {
			return 0, false
		}
	}
	return p, true
}

func rrScanID(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	first := src[at]
	if !spIsASCIIAlpha(first) && first != '_' {
		return 0, false
	}
	p := at + 1
	for p < len(src) && (IsWord(rune(src[p])) || src[p] == '-') {
		p++
	}
	return p, true
}

func rrScanWS(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (src[p] == '\t' || src[p] == ' ' || src[p] == '\r' || src[p] == '\n') {
		p++
	}
	return p, p > at
}

func rrScanBlockComment(src string, at int, dead *bool) (int, bool) {
	if *dead || !strings.HasPrefix(src[at:], "/*") {
		return 0, false
	}
	if rel := strings.Index(src[at+2:], "*/"); rel >= 0 {
		return at + 2 + rel + 2, true
	}
	*dead = true
	return 0, false
}

func rrScanHidden(src string, at int, deadYAML, deadDir *bool) (int, bool) {
	b := src[at]
	if b == '\t' || b == ' ' || b == '\r' || b == '\n' {
		if end, ok := rrScanWS(src, at); ok {
			return end, true
		}
	}
	if b == '-' {
		if end, ok := spScanYAMLBlock(src, at, deadYAML); ok {
			return end, true
		}
	}
	if b == '\t' || b == ' ' || b == '%' {
		if end, ok := spScanDirective(src, at, deadDir); ok {
			return end, true
		}
		if end, ok := ScanSingleLineComment(src, at); ok {
			return end, true
		}
	}
	return 0, false
}

func rrUnescape(text string) string {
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
		if inner[i] == '\\' {
			if i+1 < len(inner) {
				r, sz := utf8.DecodeRuneInString(inner[i+1:])
				switch r {
				case 'n':
					out.WriteByte('\n')
				case 'r':
					out.WriteByte('\r')
				case 't':
					out.WriteByte('\t')
				default:
					out.WriteRune(r)
				}
				i += 1 + sz
			} else {
				out.WriteByte('\\')
				i++
			}
		} else {
			r, sz := utf8.DecodeRuneInString(inner[i:])
			out.WriteRune(r)
			i += sz
		}
	}
	return out.String()
}

func rrUnquoteTitle(raw string, unescapeQuotes bool) string {
	if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') && raw[len(raw)-1] == raw[0] {
		if unescapeQuotes {
			return rrUnescape(raw)
		}
		return raw[1 : len(raw)-1]
	}
	return raw
}

type rrLexState struct {
	unclosedDescr int
	deadYAML      bool
	deadDir       bool
	deadBlock     bool
}

func newRrLexState() rrLexState {
	return rrLexState{unclosedDescr: math.MaxInt}
}

func rrScanKeywordCI(src string, at int, word string) (int, bool) {
	if len(src)-at < len(word) || !strings.EqualFold(src[at:at+len(word)], word) {
		return 0, false
	}
	end := at + len(word)
	rest := src[end:]
	if rest == "" || strings.HasPrefix(rest, "%%") || isFirstRuneSpace(rest) {
		return end, true
	}
	return 0, false
}

func rrTryKeyword[K comparable](tb *spTokenBuilder[K], src string, p *int, kw string, kwTok, idTok K, scanID func(string, int) (int, bool)) bool {
	at := *p
	kwEnd, ok := rrScanKeywordCI(src, at, kw)
	if !ok {
		return false
	}
	idEnd, _ := scanID(src, at)
	if idEnd > kwEnd {
		tb.push(idTok, at, idEnd)
		*p = idEnd
	} else {
		tb.push(kwTok, at, kwEnd)
		*p = kwEnd
	}
	return true
}

func (st *rrLexState) tryMeta(src string, p *int, allowUnderscore bool, pushTitle, pushAccTitle, pushAccDescr func(s, e int)) bool {
	b := src[*p]
	if b == 't' {
		if end, ok := rrScanTitle(src, *p, allowUnderscore); ok {
			pushTitle(*p, end)
			*p = end
			return true
		}
	}
	if b == 'a' {
		if end, ok := rrScanAccTitle(src, *p); ok {
			pushAccTitle(*p, end)
			*p = end
			return true
		}
		if end, ok := rrScanAccDescr(src, *p, &st.unclosedDescr); ok {
			pushAccDescr(*p, end)
			*p = end
			return true
		}
	}
	return false
}

func (st *rrLexState) tryHidden(src string, p *int, allowBlock bool) bool {
	if end, ok := rrScanHidden(src, *p, &st.deadYAML, &st.deadDir); ok {
		*p = end
		return true
	}
	if allowBlock && src[*p] == '/' {
		if end, ok := rrScanBlockComment(src, *p, &st.deadBlock); ok {
			*p = end
			return true
		}
	}
	return false
}

func rrTryIDOrString[K comparable](tb *spTokenBuilder[K], src string, p *int, idTok, strTok K) bool {
	b := src[*p]
	if spIsASCIIAlpha(b) || b == '_' {
		if end, ok := rrScanID(src, *p); tb.tryPush(idTok, end, ok, p) {
			return true
		}
	}
	if b == '"' || b == '\'' {
		if end, ok := ScanString(src, *p); tb.tryPush(strTok, end, ok, p) {
			return true
		}
	}
	return false
}

type rrAltFrame[M any] struct {
	alternatives []RailroadNode
	elements     []RailroadNode
	meta         M
}

func (f *rrAltFrame[M]) flushSequence() {
	seq := rrSequence(f.elements)
	f.elements = nil
	f.alternatives = append(f.alternatives, seq)
}

func (f *rrAltFrame[M]) finishChoice() RailroadNode {
	f.flushSequence()
	return rrChoice(f.alternatives)
}

type rrGrammarToks[K comparable] struct {
	keyword       K
	title         K
	accTitle      K
	accDescr      K
	name          K
	semicolon     K
	unescapeTitle bool
}

func rrParseGrammar[K comparable](
	tokens spTokenStream[K],
	origin *SourceMap,
	tokName func(K) string,
	toks rrGrammarToks[K],
	expectSep func(*spTokenReader[K]) *PeleError,
	parseDef func(*spTokenReader[K]) (RailroadNode, *PeleError),
) (rrParsedGrammar, *PeleError) {
	r := spNewTokenReader(tokens, DiagramRailroad, origin, tokName)
	var out rrParsedGrammar
	if _, err := r.expect(toks.keyword); err != nil {
		return rrParsedGrammar{}, err
	}
	for {
		k, ok := r.kind()
		if !ok {
			break
		}
		if k == toks.title {
			raw := TitleValue(r.take())
			out.title = rrUnquoteTitle(raw, toks.unescapeTitle)
		} else if k == toks.accTitle {
			out.accTitle = AccTitleValue(r.take())
		} else if k == toks.accDescr {
			out.accDescr = AccDescrValue(r.take())
		} else {
			break
		}
	}
	for {
		if _, ok := r.kind(); !ok {
			break
		}
		name, err := r.expect(toks.name)
		if err != nil {
			return rrParsedGrammar{}, err
		}
		if err := expectSep(r); err != nil {
			return rrParsedGrammar{}, err
		}
		def, err := parseDef(r)
		if err != nil {
			return rrParsedGrammar{}, err
		}
		if _, err := r.expect(toks.semicolon); err != nil {
			return rrParsedGrammar{}, err
		}
		out.rules = append(out.rules, RailroadRule{Name: name, Definition: def})
	}
	return out, nil
}

// --- 1. Default IR grammar (railroad-beta / railroad) ---

type rrIrTok uint8

const (
	rrIrKeyword rrIrTok = iota
	rrIrNonterminal
	rrIrZeroOrMore
	rrIrOneOrMore
	rrIrSequence
	rrIrOptional
	rrIrTerminal
	rrIrSpecial
	rrIrChoice
	rrIrEquals
	rrIrSemicolon
	rrIrOpen
	rrIrComma
	rrIrClose
	rrIrTitle
	rrIrAccTitle
	rrIrAccDescr
	rrIrId
	rrIrString
)

func rrIrTokName(k rrIrTok) string {
	switch k {
	case rrIrKeyword:
		return "railroad-beta"
	case rrIrNonterminal:
		return "nonterminal"
	case rrIrZeroOrMore:
		return "zeroOrMore"
	case rrIrOneOrMore:
		return "oneOrMore"
	case rrIrSequence:
		return "sequence"
	case rrIrOptional:
		return "optional"
	case rrIrTerminal:
		return "terminal"
	case rrIrSpecial:
		return "special"
	case rrIrChoice:
		return "choice"
	case rrIrEquals:
		return "="
	case rrIrSemicolon:
		return ";"
	case rrIrOpen:
		return "("
	case rrIrComma:
		return ","
	case rrIrClose:
		return ")"
	case rrIrTitle:
		return "TITLE"
	case rrIrAccTitle:
		return "ACC_TITLE"
	case rrIrAccDescr:
		return "ACC_DESCR"
	case rrIrId:
		return "RR_ID"
	case rrIrString:
		return "RR_STRING"
	default:
		return ""
	}
}

var rrIrKeywords = [8]struct {
	word string
	tok  rrIrTok
}{
	{"nonterminal", rrIrNonterminal},
	{"zeroOrMore", rrIrZeroOrMore},
	{"oneOrMore", rrIrOneOrMore},
	{"sequence", rrIrSequence},
	{"optional", rrIrOptional},
	{"terminal", rrIrTerminal},
	{"special", rrIrSpecial},
	{"choice", rrIrChoice},
}

func rrTokenizeIR(src string, origin *SourceMap) (spTokenStream[rrIrTok], *PeleError) {
	tb := spNewTokenBuilder[rrIrTok](src)
	st := newRrLexState()
	n := len(src)
	p := 0
	seenKw := false

	for p < n {
		b := src[p]
		if b == 'r' || b == 'R' {
			if rrTryKeyword(tb, src, &p, "railroad-beta", rrIrKeyword, rrIrId, rrScanID) {
				seenKw = true
				continue
			}
			if !seenKw && rrTryKeyword(tb, src, &p, "railroad", rrIrKeyword, rrIrId, rrScanID) {
				seenKw = true
				continue
			}
		}
		matchedKW := false
		for _, kw := range rrIrKeywords {
			if b == kw.word[0] && strings.HasPrefix(src[p:], kw.word) {
				wEnd := p + len(kw.word)
				idEnd, _ := rrScanID(src, p)
				if idEnd > wEnd {
					tb.push(rrIrId, p, idEnd)
					p = idEnd
				} else {
					tb.push(kw.tok, p, wEnd)
					p = wEnd
				}
				matchedKW = true
				break
			}
		}
		if matchedKW {
			continue
		}
		switch b {
		case '=':
			tb.push(rrIrEquals, p, p+1)
			p++
			continue
		case ';':
			tb.push(rrIrSemicolon, p, p+1)
			p++
			continue
		case '(':
			tb.push(rrIrOpen, p, p+1)
			p++
			continue
		case ',':
			tb.push(rrIrComma, p, p+1)
			p++
			continue
		case ')':
			tb.push(rrIrClose, p, p+1)
			p++
			continue
		}
		if st.tryMeta(src, &p, true,
			func(s, e int) { tb.push(rrIrTitle, s, e) },
			func(s, e int) { tb.push(rrIrAccTitle, s, e) },
			func(s, e int) { tb.push(rrIrAccDescr, s, e) },
		) {
			continue
		}
		if rrTryIDOrString(tb, src, &p, rrIrId, rrIrString) || st.tryHidden(src, &p, true) {
			continue
		}
		return spTokenStream[rrIrTok]{}, SyntaxError(DiagramRailroad, src, p, "", true, origin)
	}
	return tb.finish(), nil
}

func rrIrArg(r *spTokenReader[rrIrTok]) (string, *PeleError) {
	r.i++
	if _, err := r.expect(rrIrOpen); err != nil {
		return "", err
	}
	raw, err := r.expect(rrIrString)
	if err != nil {
		return "", err
	}
	if _, err := r.expect(rrIrClose); err != nil {
		return "", err
	}
	return rrUnescape(raw), nil
}

type rrIrFrameKind uint8

const (
	rrIrFrameSeq rrIrFrameKind = iota
	rrIrFrameChoice
	rrIrFrameOpt
	rrIrFrameOneOrMore
	rrIrFrameZeroOrMore
)

type rrIrFrame struct {
	kind  rrIrFrameKind
	elems []RailroadNode
}

func rrIrExpr(r *spTokenReader[rrIrTok]) (RailroadNode, *PeleError) {
	var open []rrIrFrame
	for {
		k, ok := r.kind()
		if !ok {
			return RailroadNode{}, r.fail("an expression")
		}
		var value RailroadNode
		switch k {
		case rrIrTerminal:
			arg, err := rrIrArg(r)
			if err != nil {
				return RailroadNode{}, err
			}
			value = rrTerminal(arg)
		case rrIrNonterminal:
			arg, err := rrIrArg(r)
			if err != nil {
				return RailroadNode{}, err
			}
			value = rrNonTerminal(arg)
		case rrIrSpecial:
			arg, err := rrIrArg(r)
			if err != nil {
				return RailroadNode{}, err
			}
			value = rrSpecial(arg)
		case rrIrSequence:
			r.i++
			if _, err := r.expect(rrIrOpen); err != nil {
				return RailroadNode{}, err
			}
			open = append(open, rrIrFrame{kind: rrIrFrameSeq})
			continue
		case rrIrChoice:
			r.i++
			if _, err := r.expect(rrIrOpen); err != nil {
				return RailroadNode{}, err
			}
			open = append(open, rrIrFrame{kind: rrIrFrameChoice})
			continue
		case rrIrOptional:
			r.i++
			if _, err := r.expect(rrIrOpen); err != nil {
				return RailroadNode{}, err
			}
			open = append(open, rrIrFrame{kind: rrIrFrameOpt})
			continue
		case rrIrOneOrMore:
			r.i++
			if _, err := r.expect(rrIrOpen); err != nil {
				return RailroadNode{}, err
			}
			open = append(open, rrIrFrame{kind: rrIrFrameOneOrMore})
			continue
		case rrIrZeroOrMore:
			r.i++
			if _, err := r.expect(rrIrOpen); err != nil {
				return RailroadNode{}, err
			}
			open = append(open, rrIrFrame{kind: rrIrFrameZeroOrMore})
			continue
		default:
			return RailroadNode{}, r.fail("an expression")
		}

		for {
			if len(open) == 0 {
				return value, nil
			}
			top := &open[len(open)-1]
			switch top.kind {
			case rrIrFrameSeq, rrIrFrameChoice:
				top.elems = append(top.elems, value)
				if r.accept(rrIrComma) {
					goto nextExpr
				}
				if _, err := r.expect(rrIrClose); err != nil {
					return RailroadNode{}, err
				}
				finished := *top
				open = open[:len(open)-1]
				if finished.kind == rrIrFrameSeq {
					value = rrSequence(finished.elems)
				} else {
					value = rrChoice(finished.elems)
				}
			case rrIrFrameOpt, rrIrFrameOneOrMore, rrIrFrameZeroOrMore:
				if _, err := r.expect(rrIrClose); err != nil {
					return RailroadNode{}, err
				}
				finished := *top
				open = open[:len(open)-1]
				switch finished.kind {
				case rrIrFrameOpt:
					value = rrOptional(value)
				case rrIrFrameOneOrMore:
					value = rrRepetition(value, 1.0, math.Inf(1))
				case rrIrFrameZeroOrMore:
					value = rrRepetition(value, 0.0, math.Inf(1))
				}
			}
		}
	nextExpr:
	}
}

func rrParseIR(src string, origin *SourceMap) (rrParsedGrammar, *PeleError) {
	tokens, err := rrTokenizeIR(src, origin)
	if err != nil {
		return rrParsedGrammar{}, err
	}
	return rrParseGrammar(
		tokens, origin, rrIrTokName,
		rrGrammarToks[rrIrTok]{
			keyword: rrIrKeyword, title: rrIrTitle, accTitle: rrIrAccTitle,
			accDescr: rrIrAccDescr, name: rrIrId, semicolon: rrIrSemicolon, unescapeTitle: true,
		},
		func(r *spTokenReader[rrIrTok]) *PeleError {
			_, err := r.expect(rrIrEquals)
			return err
		},
		rrIrExpr,
	)
}

// --- 2. EBNF grammar (railroad-ebnf-beta) ---

type rrEbnfTok uint8

const (
	rrEbnfKeyword rrEbnfTok = iota
	rrEbnfDefines
	rrEbnfEquals
	rrEbnfSemicolon
	rrEbnfBar
	rrEbnfComma
	rrEbnfGroup
	rrEbnfGroupEnd
	rrEbnfOption
	rrEbnfOptionEnd
	rrEbnfRepeat
	rrEbnfRepeatEnd
	rrEbnfQuestion
	rrEbnfStar
	rrEbnfPlus
	rrEbnfMinus
	rrEbnfTitle
	rrEbnfAccTitle
	rrEbnfAccDescr
	rrEbnfId
	rrEbnfString
	rrEbnfSpecial
)

func rrEbnfTokName(k rrEbnfTok) string {
	switch k {
	case rrEbnfKeyword:
		return "railroad-ebnf-beta"
	case rrEbnfDefines:
		return "::="
	case rrEbnfEquals:
		return "="
	case rrEbnfSemicolon:
		return ";"
	case rrEbnfBar:
		return "|"
	case rrEbnfComma:
		return ","
	case rrEbnfGroup:
		return "("
	case rrEbnfGroupEnd:
		return ")"
	case rrEbnfOption:
		return "["
	case rrEbnfOptionEnd:
		return "]"
	case rrEbnfRepeat:
		return "{"
	case rrEbnfRepeatEnd:
		return "}"
	case rrEbnfQuestion:
		return "?"
	case rrEbnfStar:
		return "*"
	case rrEbnfPlus:
		return "+"
	case rrEbnfMinus:
		return "-"
	case rrEbnfTitle:
		return "TITLE"
	case rrEbnfAccTitle:
		return "ACC_TITLE"
	case rrEbnfAccDescr:
		return "ACC_DESCR"
	case rrEbnfId:
		return "EBNF_ID"
	case rrEbnfString:
		return "EBNF_STRING"
	case rrEbnfSpecial:
		return "EBNF_SPECIAL_SEQUENCE"
	default:
		return ""
	}
}

func rrEbnfScanSpecial(src string, at int) (int, bool) {
	if at >= len(src) || src[at] != '?' {
		return 0, false
	}
	solid := false
	i := at + 1
	for i < len(src) {
		ch, sz := utf8.DecodeRuneInString(src[i:])
		if ch == '?' {
			return i + 1, solid
		}
		if ch == ';' {
			return 0, false
		}
		if !IsSpace(ch) {
			solid = true
		}
		i += sz
	}
	return 0, false
}

func rrEbnfScanISOComment(src string, at int, dead *bool) (int, bool) {
	if *dead || !strings.HasPrefix(src[at:], "(*") {
		return 0, false
	}
	if rel := strings.Index(src[at+2:], "*)"); rel >= 0 {
		return at + 2 + rel + 2, true
	}
	*dead = true
	return 0, false
}

func rrTokenizeEbnf(src string, origin *SourceMap) (spTokenStream[rrEbnfTok], *PeleError) {
	tb := spNewTokenBuilder[rrEbnfTok](src)
	st := newRrLexState()
	deadISO := false
	n := len(src)
	p := 0

	for p < n {
		b := src[p]
		if (b == 'r' || b == 'R') && rrTryKeyword(tb, src, &p, "railroad-ebnf-beta", rrEbnfKeyword, rrEbnfId, rrScanID) {
			continue
		}
		if b == ':' && strings.HasPrefix(src[p:], "::=") {
			tb.push(rrEbnfDefines, p, p+3)
			p += 3
			continue
		}
		if b == '(' {
			if end, ok := rrEbnfScanISOComment(src, p, &deadISO); ok && end > p+1 {
				p = end
				continue
			}
			tb.push(rrEbnfGroup, p, p+1)
			p++
			continue
		}
		if b == '?' {
			if end, ok := rrEbnfScanSpecial(src, p); ok && end > p+1 {
				tb.push(rrEbnfSpecial, p, end)
				p = end
				continue
			}
			tb.push(rrEbnfQuestion, p, p+1)
			p++
			continue
		}
		if b == '-' {
			if end, ok := spScanYAMLBlock(src, p, &st.deadYAML); ok && end > p+1 {
				p = end
				continue
			}
			tb.push(rrEbnfMinus, p, p+1)
			p++
			continue
		}
		singleOk := true
		var singleTok rrEbnfTok
		switch b {
		case '=':
			singleTok = rrEbnfEquals
		case ';':
			singleTok = rrEbnfSemicolon
		case '|':
			singleTok = rrEbnfBar
		case ',':
			singleTok = rrEbnfComma
		case ')':
			singleTok = rrEbnfGroupEnd
		case '[':
			singleTok = rrEbnfOption
		case ']':
			singleTok = rrEbnfOptionEnd
		case '{':
			singleTok = rrEbnfRepeat
		case '}':
			singleTok = rrEbnfRepeatEnd
		case '*':
			singleTok = rrEbnfStar
		case '+':
			singleTok = rrEbnfPlus
		default:
			singleOk = false
		}
		if singleOk {
			tb.push(singleTok, p, p+1)
			p++
			continue
		}
		if st.tryMeta(src, &p, true,
			func(s, e int) { tb.push(rrEbnfTitle, s, e) },
			func(s, e int) { tb.push(rrEbnfAccTitle, s, e) },
			func(s, e int) { tb.push(rrEbnfAccDescr, s, e) },
		) {
			continue
		}
		if rrTryIDOrString(tb, src, &p, rrEbnfId, rrEbnfString) || st.tryHidden(src, &p, true) {
			continue
		}
		return spTokenStream[rrEbnfTok]{}, SyntaxError(DiagramRailroad, src, p, "", true, origin)
	}
	return tb.finish(), nil
}

type rrEbnfBracket uint8

const (
	rrEbnfBrNone rrEbnfBracket = iota
	rrEbnfBrGroup
	rrEbnfBrOpt
	rrEbnfBrRep
)

type rrEbnfMeta struct {
	term     *RailroadNode
	bracket  rrEbnfBracket
	closeTok rrEbnfTok
	except   bool
}

func rrEbnfFlushTerm(f *rrAltFrame[rrEbnfMeta]) {
	if f.meta.term != nil {
		f.elements = append(f.elements, *f.meta.term)
		f.meta.term = nil
	}
}

func rrEbnfFinishFrame(f *rrAltFrame[rrEbnfMeta]) RailroadNode {
	rrEbnfFlushTerm(f)
	br := f.meta.bracket
	inner := f.finishChoice()
	switch br {
	case rrEbnfBrOpt:
		return rrOptional(inner)
	case rrEbnfBrRep:
		return rrRepetition(inner, 0.0, math.Inf(1))
	default:
		return inner
	}
}

func rrEbnfDef(r *spTokenReader[rrEbnfTok]) (RailroadNode, *PeleError) {
	var stack []rrAltFrame[rrEbnfMeta]
	top := rrAltFrame[rrEbnfMeta]{}
	except := false

	for {
		k, ok := r.kind()
		if !ok {
			return RailroadNode{}, r.fail("a terminal, a name, or an opening bracket")
		}
		var primary RailroadNode
		switch k {
		case rrEbnfString:
			primary = rrTerminal(rrUnescape(r.take()))
		case rrEbnfId:
			primary = rrNonTerminal(r.take())
		case rrEbnfSpecial:
			raw := r.take()
			primary = rrSpecial(strings.TrimSpace(raw[1 : len(raw)-1]))
		case rrEbnfGroup:
			r.i++
			stack = append(stack, top)
			top = rrAltFrame[rrEbnfMeta]{meta: rrEbnfMeta{bracket: rrEbnfBrGroup, closeTok: rrEbnfGroupEnd, except: except}}
			except = false
			continue
		case rrEbnfOption:
			r.i++
			stack = append(stack, top)
			top = rrAltFrame[rrEbnfMeta]{meta: rrEbnfMeta{bracket: rrEbnfBrOpt, closeTok: rrEbnfOptionEnd, except: except}}
			except = false
			continue
		case rrEbnfRepeat:
			r.i++
			stack = append(stack, top)
			top = rrAltFrame[rrEbnfMeta]{meta: rrEbnfMeta{bracket: rrEbnfBrRep, closeTok: rrEbnfRepeatEnd, except: except}}
			except = false
			continue
		default:
			return RailroadNode{}, r.fail("a terminal, a name, or an opening bracket")
		}

		for {
			if except {
				if top.meta.term == nil {
					return RailroadNode{}, r.fail("a term before '-'")
				}
				prev := *top.meta.term
				comb := RailroadNode{Kind: RailroadSequence, Children: []RailroadNode{prev, rrTerminal("-"), primary}}
				top.meta.term = &comb
				except = false
			} else {
				rrEbnfFlushTerm(&top)
				cp := primary
				top.meta.term = &cp
			}

			for {
				sk, sok := r.kind()
				if !sok {
					break
				}
				switch sk {
				case rrEbnfQuestion:
					r.i++
					if top.meta.term != nil {
						t := rrOptional(*top.meta.term)
						top.meta.term = &t
					}
				case rrEbnfStar:
					r.i++
					if top.meta.term != nil {
						t := rrRepetition(*top.meta.term, 0.0, math.Inf(1))
						top.meta.term = &t
					}
				case rrEbnfPlus:
					r.i++
					if top.meta.term != nil {
						t := rrRepetition(*top.meta.term, 1.0, math.Inf(1))
						top.meta.term = &t
					}
				default:
					goto doneSuffix
				}
			}
		doneSuffix:
			if top.meta.bracket != rrEbnfBrNone && r.hasKind(top.meta.closeTok) {
				r.i++
				wasExcept := top.meta.except
				primary = rrEbnfFinishFrame(&top)
				except = wasExcept
				top = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				continue
			}

			nk, nok := r.kind()
			if nok {
				switch nk {
				case rrEbnfMinus:
					r.i++
					except = true
					goto nextPrimary
				case rrEbnfComma:
					r.i++
					goto nextPrimary
				case rrEbnfBar:
					r.i++
					rrEbnfFlushTerm(&top)
					top.flushSequence()
					goto nextPrimary
				case rrEbnfString, rrEbnfId, rrEbnfSpecial, rrEbnfGroup, rrEbnfOption, rrEbnfRepeat:
					goto nextPrimary
				}
			}
			if len(stack) == 0 {
				return rrEbnfFinishFrame(&top), nil
			}
			if top.meta.bracket != rrEbnfBrNone {
				return RailroadNode{}, r.fail(fmt.Sprintf("token of type '%s'", rrEbnfTokName(top.meta.closeTok)))
			}
			return RailroadNode{}, r.fail("closing bracket")
		}
	nextPrimary:
	}
}

func rrParseEbnf(src string, origin *SourceMap) (rrParsedGrammar, *PeleError) {
	tokens, err := rrTokenizeEbnf(src, origin)
	if err != nil {
		return rrParsedGrammar{}, err
	}
	return rrParseGrammar(
		tokens, origin, rrEbnfTokName,
		rrGrammarToks[rrEbnfTok]{
			keyword: rrEbnfKeyword, title: rrEbnfTitle, accTitle: rrEbnfAccTitle,
			accDescr: rrEbnfAccDescr, name: rrEbnfId, semicolon: rrEbnfSemicolon, unescapeTitle: true,
		},
		func(r *spTokenReader[rrEbnfTok]) *PeleError {
			if !r.accept(rrEbnfEquals) {
				_, err := r.expect(rrEbnfDefines)
				return err
			}
			return nil
		},
		rrEbnfDef,
	)
}

// --- 3. ABNF grammar (railroad-abnf-beta) ---

type rrAbnfTok uint8

const (
	rrAbnfKeyword rrAbnfTok = iota
	rrAbnfEquals
	rrAbnfSemicolon
	rrAbnfSlash
	rrAbnfGroup
	rrAbnfGroupEnd
	rrAbnfOption
	rrAbnfOptionEnd
	rrAbnfTitle
	rrAbnfAccTitle
	rrAbnfAccDescr
	rrAbnfName
	rrAbnfString
	rrAbnfNumber
	rrAbnfRepeat
	rrAbnfExact
)

func rrAbnfTokName(k rrAbnfTok) string {
	switch k {
	case rrAbnfKeyword:
		return "railroad-abnf-beta"
	case rrAbnfEquals:
		return "="
	case rrAbnfSemicolon:
		return ";"
	case rrAbnfSlash:
		return "/"
	case rrAbnfGroup:
		return "("
	case rrAbnfGroupEnd:
		return ")"
	case rrAbnfOption:
		return "["
	case rrAbnfOptionEnd:
		return "]"
	case rrAbnfTitle:
		return "TITLE"
	case rrAbnfAccTitle:
		return "ACC_TITLE"
	case rrAbnfAccDescr:
		return "ACC_DESCR"
	case rrAbnfName:
		return "ABNF_RULENAME"
	case rrAbnfString:
		return "ABNF_STRING"
	case rrAbnfNumber:
		return "ABNF_NUMVAL"
	case rrAbnfRepeat:
		return "ABNF_REPEAT"
	case rrAbnfExact:
		return "ABNF_EXACT_REPEAT"
	default:
		return ""
	}
}

func rrAbnfScanName(src string, at int) (int, bool) {
	if at >= len(src) || !spIsASCIIAlpha(src[at]) {
		return 0, false
	}
	p := at + 1
	for p < len(src) && (spIsASCIIAlnum(src[p]) || src[p] == '-') {
		p++
	}
	return p, true
}

func rrAbnfScanString(src string, at int) (int, bool) {
	if at >= len(src) || src[at] != '"' {
		return 0, false
	}
	rel := strings.IndexByte(src[at+1:], '"')
	if rel < 0 {
		return 0, false
	}
	return at + 1 + rel + 1, true
}

func rrAbnfScanNumval(src string, at int) (int, bool) {
	if at+1 >= len(src) || src[at] != '%' {
		return 0, false
	}
	switch src[at+1] {
	case 'x', 'X', 'd', 'D', 'b', 'B':
	default:
		return 0, false
	}
	p := at + 2
	firstStart := p
	for p < len(src) && IsHex(rune(src[p])) {
		p++
	}
	if p == firstStart {
		return 0, false
	}
	for p < len(src) && (src[p] == '-' || src[p] == '.') {
		q := p + 1
		for q < len(src) && IsHex(rune(src[q])) {
			q++
		}
		if q == p+1 {
			break
		}
		p = q
	}
	return p, true
}

func rrAbnfScanComment(src string, at int) (int, bool) {
	if at >= len(src) || src[at] != ';' {
		return 0, false
	}
	p := at + 1
	for p < len(src) && src[p] != '\n' && src[p] != '\r' {
		p++
	}
	return p, true
}

func rrTokenizeAbnf(src string, origin *SourceMap) (spTokenStream[rrAbnfTok], *PeleError) {
	tb := spNewTokenBuilder[rrAbnfTok](src)
	st := newRrLexState()
	n := len(src)
	p := 0

	for p < n {
		b := src[p]
		if (b == 'r' || b == 'R') && rrTryKeyword(tb, src, &p, "railroad-abnf-beta", rrAbnfKeyword, rrAbnfName, rrAbnfScanName) {
			continue
		}
		if b == ';' {
			if end, ok := rrAbnfScanComment(src, p); ok && end > p+1 {
				p = end
				continue
			}
			tb.push(rrAbnfSemicolon, p, p+1)
			p++
			continue
		}
		singleOk := true
		var singleTok rrAbnfTok
		switch b {
		case '=':
			singleTok = rrAbnfEquals
		case '/':
			singleTok = rrAbnfSlash
		case '(':
			singleTok = rrAbnfGroup
		case ')':
			singleTok = rrAbnfGroupEnd
		case '[':
			singleTok = rrAbnfOption
		case ']':
			singleTok = rrAbnfOptionEnd
		default:
			singleOk = false
		}
		if singleOk {
			tb.push(singleTok, p, p+1)
			p++
			continue
		}
		if st.tryMeta(src, &p, false,
			func(s, e int) { tb.push(rrAbnfTitle, s, e) },
			func(s, e int) { tb.push(rrAbnfAccTitle, s, e) },
			func(s, e int) { tb.push(rrAbnfAccDescr, s, e) },
		) {
			continue
		}
		if spIsASCIIAlpha(b) {
			if end, ok := rrAbnfScanName(src, p); tb.tryPush(rrAbnfName, end, ok, &p) {
				continue
			}
		}
		if b == '"' {
			if end, ok := rrAbnfScanString(src, p); tb.tryPush(rrAbnfString, end, ok, &p) {
				continue
			}
		}
		if b == '%' {
			if end, ok := rrAbnfScanNumval(src, p); tb.tryPush(rrAbnfNumber, end, ok, &p) {
				continue
			}
		}
		if IsDigit(rune(b)) || b == '*' {
			q := p
			for q < n && IsDigit(rune(src[q])) {
				q++
			}
			if q < n && src[q] == '*' {
				q++
				for q < n && IsDigit(rune(src[q])) {
					q++
				}
				tb.push(rrAbnfRepeat, p, q)
				p = q
				continue
			}
			if q > p {
				tb.push(rrAbnfExact, p, q)
				p = q
				continue
			}
		}
		if st.tryHidden(src, &p, false) {
			continue
		}
		return spTokenStream[rrAbnfTok]{}, SyntaxError(DiagramRailroad, src, p, "", true, origin)
	}
	return tb.finish(), nil
}

func rrAbnfApplyRepeat(node RailroadNode, rep string) RailroadNode {
	if rep == "" {
		return node
	}
	var minVal, maxVal float64
	if star := strings.IndexByte(rep, '*'); star < 0 {
		v, err := strconv.ParseFloat(rep, 64)
		if err != nil {
			v = math.Inf(1)
		}
		minVal, maxVal = v, v
	} else {
		if star > 0 {
			v, err := strconv.ParseFloat(rep[:star], 64)
			if err != nil {
				v = math.Inf(1)
			}
			minVal = v
		}
		if star+1 < len(rep) {
			v, err := strconv.ParseFloat(rep[star+1:], 64)
			if err != nil {
				v = math.Inf(1)
			}
			maxVal = v
		} else {
			maxVal = math.Inf(1)
		}
	}
	if minVal == 0.0 && maxVal == 1.0 {
		return rrOptional(node)
	}
	return rrRepetition(node, minVal, maxVal)
}

type rrAbnfMeta struct {
	hasBracket bool
	isOpt      bool
	closeTok   rrAbnfTok
	repeat     string
}

func rrAbnfFinishFrame(f *rrAltFrame[rrAbnfMeta]) RailroadNode {
	inner := f.finishChoice()
	if f.meta.hasBracket && f.meta.isOpt {
		return rrOptional(inner)
	}
	return inner
}

func rrAbnfAlternation(r *spTokenReader[rrAbnfTok]) (RailroadNode, *PeleError) {
	var stack []rrAltFrame[rrAbnfMeta]
	top := rrAltFrame[rrAbnfMeta]{}

	for {
		repeat := ""
		if r.hasKind(rrAbnfRepeat) || r.hasKind(rrAbnfExact) {
			repeat = r.take()
		}
		k, ok := r.kind()
		if !ok {
			return RailroadNode{}, r.fail("a string, a number, a name, or an opening bracket")
		}
		var primary RailroadNode
		switch k {
		case rrAbnfString:
			s := r.take()
			primary = rrTerminal(s[1 : len(s)-1])
		case rrAbnfNumber:
			primary = rrTerminal(r.take())
		case rrAbnfName:
			primary = rrNonTerminal(r.take())
		case rrAbnfGroup:
			r.i++
			stack = append(stack, top)
			top = rrAltFrame[rrAbnfMeta]{meta: rrAbnfMeta{hasBracket: true, isOpt: false, closeTok: rrAbnfGroupEnd, repeat: repeat}}
			continue
		case rrAbnfOption:
			r.i++
			stack = append(stack, top)
			top = rrAltFrame[rrAbnfMeta]{meta: rrAbnfMeta{hasBracket: true, isOpt: true, closeTok: rrAbnfOptionEnd, repeat: repeat}}
			continue
		default:
			return RailroadNode{}, r.fail("a string, a number, a name, or an opening bracket")
		}

		for {
			top.elements = append(top.elements, rrAbnfApplyRepeat(primary, repeat))
			if top.meta.hasBracket && r.hasKind(top.meta.closeTok) {
				r.i++
				repeat = top.meta.repeat
				primary = rrAbnfFinishFrame(&top)
				top = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				continue
			}
			nk, nok := r.kind()
			if nok {
				switch nk {
				case rrAbnfSlash:
					r.i++
					top.flushSequence()
					goto nextAbnf
				case rrAbnfString, rrAbnfNumber, rrAbnfName, rrAbnfGroup, rrAbnfOption, rrAbnfRepeat, rrAbnfExact:
					goto nextAbnf
				}
			}
			if len(stack) == 0 {
				return rrAbnfFinishFrame(&top), nil
			}
			return RailroadNode{}, r.fail(fmt.Sprintf("token of type '%s'", rrAbnfTokName(top.meta.closeTok)))
		}
	nextAbnf:
	}
}

func rrParseAbnf(src string, origin *SourceMap) (rrParsedGrammar, *PeleError) {
	tokens, err := rrTokenizeAbnf(src, origin)
	if err != nil {
		return rrParsedGrammar{}, err
	}
	return rrParseGrammar(
		tokens, origin, rrAbnfTokName,
		rrGrammarToks[rrAbnfTok]{
			keyword: rrAbnfKeyword, title: rrAbnfTitle, accTitle: rrAbnfAccTitle,
			accDescr: rrAbnfAccDescr, name: rrAbnfName, semicolon: rrAbnfSemicolon, unescapeTitle: false,
		},
		func(r *spTokenReader[rrAbnfTok]) *PeleError {
			_, err := r.expect(rrAbnfEquals)
			return err
		},
		rrAbnfAlternation,
	)
}

// --- 4. PEG grammar (railroad-peg-beta) ---

type rrPegTok uint8

const (
	rrPegKeyword rrPegTok = iota
	rrPegArrow
	rrPegSemicolon
	rrPegSlash
	rrPegAnd
	rrPegNot
	rrPegQuestion
	rrPegStar
	rrPegPlus
	rrPegGroup
	rrPegGroupEnd
	rrPegDot
	rrPegTitle
	rrPegAccTitle
	rrPegAccDescr
	rrPegId
	rrPegString
)

func rrPegTokName(k rrPegTok) string {
	switch k {
	case rrPegKeyword:
		return "railroad-peg-beta"
	case rrPegArrow:
		return "<-"
	case rrPegSemicolon:
		return ";"
	case rrPegSlash:
		return "/"
	case rrPegAnd:
		return "&"
	case rrPegNot:
		return "!"
	case rrPegQuestion:
		return "?"
	case rrPegStar:
		return "*"
	case rrPegPlus:
		return "+"
	case rrPegGroup:
		return "("
	case rrPegGroupEnd:
		return ")"
	case rrPegDot:
		return "."
	case rrPegTitle:
		return "TITLE"
	case rrPegAccTitle:
		return "ACC_TITLE"
	case rrPegAccDescr:
		return "ACC_DESCR"
	case rrPegId:
		return "PEG_ID"
	case rrPegString:
		return "PEG_STRING"
	default:
		return ""
	}
}

func rrTokenizePeg(src string, origin *SourceMap) (spTokenStream[rrPegTok], *PeleError) {
	tb := spNewTokenBuilder[rrPegTok](src)
	st := newRrLexState()
	n := len(src)
	p := 0

	for p < n {
		b := src[p]
		if (b == 'r' || b == 'R') && rrTryKeyword(tb, src, &p, "railroad-peg-beta", rrPegKeyword, rrPegId, rrScanID) {
			continue
		}
		if b == '<' && p+1 < n && src[p+1] == '-' {
			tb.push(rrPegArrow, p, p+2)
			p += 2
			continue
		}
		singleOk := true
		var singleTok rrPegTok
		switch b {
		case ';':
			singleTok = rrPegSemicolon
		case '/':
			singleTok = rrPegSlash
		case '&':
			singleTok = rrPegAnd
		case '!':
			singleTok = rrPegNot
		case '?':
			singleTok = rrPegQuestion
		case '*':
			singleTok = rrPegStar
		case '+':
			singleTok = rrPegPlus
		case '(':
			singleTok = rrPegGroup
		case ')':
			singleTok = rrPegGroupEnd
		case '.':
			singleTok = rrPegDot
		default:
			singleOk = false
		}
		if singleOk {
			tb.push(singleTok, p, p+1)
			p++
			continue
		}
		if st.tryMeta(src, &p, true,
			func(s, e int) { tb.push(rrPegTitle, s, e) },
			func(s, e int) { tb.push(rrPegAccTitle, s, e) },
			func(s, e int) { tb.push(rrPegAccDescr, s, e) },
		) {
			continue
		}
		if rrTryIDOrString(tb, src, &p, rrPegId, rrPegString) || st.tryHidden(src, &p, false) {
			continue
		}
		if b == '#' {
			p++
			for p < n && src[p] != '\n' && src[p] != '\r' {
				p++
			}
			continue
		}
		return spTokenStream[rrPegTok]{}, SyntaxError(DiagramRailroad, src, p, "", true, origin)
	}
	return tb.finish(), nil
}

func rrPegPredLabel(node *RailroadNode) string {
	switch node.Kind {
	case RailroadTerminal:
		return `"` + node.Text + `"`
	case RailroadNonTerminal, RailroadSpecial:
		return node.Text
	default:
		return "(...)"
	}
}

func rrPegDef(r *spTokenReader[rrPegTok]) (RailroadNode, *PeleError) {
	var stack []rrAltFrame[string]
	top := rrAltFrame[string]{}

	for {
		op := ""
		if r.hasKind(rrPegAnd) || r.hasKind(rrPegNot) {
			op = r.take()
		}
		k, ok := r.kind()
		if !ok {
			return RailroadNode{}, r.fail("a literal, a name, a dot, or an opening parenthesis")
		}
		var primary RailroadNode
		switch k {
		case rrPegString:
			primary = rrTerminal(rrUnescape(r.take()))
		case rrPegId:
			primary = rrNonTerminal(r.take())
		case rrPegDot:
			primary = rrSpecial(r.take())
		case rrPegGroup:
			r.i++
			stack = append(stack, top)
			top = rrAltFrame[string]{meta: op}
			continue
		default:
			return RailroadNode{}, r.fail("a literal, a name, a dot, or an opening parenthesis")
		}

		for {
			suffixed := primary
			if sk, sok := r.kind(); sok {
				switch sk {
				case rrPegQuestion:
					r.i++
					suffixed = rrOptional(primary)
				case rrPegStar:
					r.i++
					suffixed = rrRepetition(primary, 0.0, math.Inf(1))
				case rrPegPlus:
					r.i++
					suffixed = rrRepetition(primary, 1.0, math.Inf(1))
				}
			}
			prefixed := suffixed
			if op != "" {
				prefixed = rrSpecial(op + rrPegPredLabel(&suffixed))
			}
			top.elements = append(top.elements, prefixed)

			if r.hasKind(rrPegGroupEnd) && len(stack) > 0 {
				r.i++
				op = top.meta
				primary = top.finishChoice()
				top = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				continue
			}
			nk, nok := r.kind()
			if nok {
				switch nk {
				case rrPegSlash:
					r.i++
					top.flushSequence()
					goto nextPeg
				case rrPegAnd, rrPegNot, rrPegString, rrPegId, rrPegDot, rrPegGroup:
					goto nextPeg
				}
			}
			if len(stack) == 0 {
				return top.finishChoice(), nil
			}
			return RailroadNode{}, r.fail("token of type ')'")
		}
	nextPeg:
	}
}

func rrParsePeg(src string, origin *SourceMap) (rrParsedGrammar, *PeleError) {
	tokens, err := rrTokenizePeg(src, origin)
	if err != nil {
		return rrParsedGrammar{}, err
	}
	return rrParseGrammar(
		tokens, origin, rrPegTokName,
		rrGrammarToks[rrPegTok]{
			keyword: rrPegKeyword, title: rrPegTitle, accTitle: rrPegAccTitle,
			accDescr: rrPegAccDescr, name: rrPegId, semicolon: rrPegSemicolon, unescapeTitle: true,
		},
		func(r *spTokenReader[rrPegTok]) *PeleError {
			_, err := r.expect(rrPegArrow)
			return err
		},
		rrPegDef,
	)
}

// --- Dispatch ---

func rrNotationOf(source string) (RailroadNotation, bool) {
	s := strings.TrimLeftFunc(source, IsSpace)
	if len(s) >= 13 && strings.EqualFold(s[:9], "railroad-") {
		rest := s[9:]
		if len(rest) >= 4 && strings.EqualFold(rest[:4], "beta") {
			return RailroadNotationIR, true
		}
		if len(rest) >= 9 && strings.EqualFold(rest[:9], "ebnf-beta") {
			return RailroadNotationEbnf, true
		}
		if len(rest) >= 9 && strings.EqualFold(rest[:9], "abnf-beta") {
			return RailroadNotationAbnf, true
		}
		if len(rest) >= 8 && strings.EqualFold(rest[:8], "peg-beta") {
			return RailroadNotationPeg, true
		}
	}
	if startsWithWordCI(s, "railroad") && (len(s) == 8 || s[8] != '-') {
		return RailroadNotationIR, true
	}
	return 0, false
}

func parseRailroad(source, title string, origin *SourceMap) (*RailroadModel, *PeleError) {
	notation, ok := rrNotationOf(source)
	if !ok {
		return nil, NewPeleError("No railroad diagram keyword found.", ErrorSyntax).WithDiagramType(DiagramRailroad)
	}
	var parsed rrParsedGrammar
	var err *PeleError
	switch notation {
	case RailroadNotationIR:
		parsed, err = rrParseIR(source, origin)
	case RailroadNotationEbnf:
		parsed, err = rrParseEbnf(source, origin)
	case RailroadNotationAbnf:
		parsed, err = rrParseAbnf(source, origin)
	case RailroadNotationPeg:
		parsed, err = rrParsePeg(source, origin)
	}
	if err != nil {
		return nil, err
	}
	resolvedTitle := parsed.title
	if resolvedTitle == "" {
		resolvedTitle = title
	}
	return &RailroadModel{
		Notation: notation,
		Title:    resolvedTitle,
		AccTitle: spTrimAccTitle(parsed.accTitle),
		AccDescr: spTrimAccDescr(parsed.accDescr),
		Rules:    parsed.rules,
	}, nil
}

// --- Layout & Renderer ---

type rrBoxKind uint8

const (
	rrBoxTerminal rrBoxKind = iota
	rrBoxNonTerminal
	rrBoxSpecial
	rrBoxSequence
	rrBoxChoice
	rrBoxBypass
	rrBoxLoop
	rrBoxFolded
)

type rrLayoutBox struct {
	kind  rrBoxKind
	width float64
	up    float64
	down  float64
	kids  []int
	text  string
	id    string
	reach float64
}

type rrMetrics struct {
	measurer TextMeasurer
	size     float64
	padding  float64
	height   float64
	gap      float64
	sep      float64
	arc      float64
}

const (
	rrLead      = 12.0
	rrHeadGap   = 6.0
	rrRuleGap   = 18.0
	rrCountSize = 12.0
	rrArrow     = 7.0
)

func rrOption(cfg *DiagramConfig, key string, fallback, maxVal float64) float64 {
	sec := cfg.Section("railroad")
	if sec == nil {
		return fallback
	}
	if v, ok := getMapFloat(sec, key); ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0.0 {
		return math.Min(v, maxVal)
	}
	return fallback
}

func rrShown(text string) string {
	decoded := text
	if strings.Contains(text, entityClose) {
		decoded = DecodeEntities(strings.ReplaceAll(text, "&", "&amp;"))
	}
	if !strings.ContainsAny(decoded, "\n\r\t") {
		return decoded
	}
	var out strings.Builder
	out.Grow(len(decoded) + 4)
	for _, ch := range decoded {
		switch ch {
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			out.WriteRune(ch)
		}
	}
	return out.String()
}

func rrEven(v float64) float64 {
	return math.Ceil(v/2.0) * 2.0
}

func rrFormatCountNum(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "∞"
	}
	if math.Trunc(v) == v && math.Abs(v) < 1e15 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func rrCountLabel(minVal, maxVal float64) string {
	if math.IsInf(maxVal, 0) && minVal <= 1.0 {
		return ""
	}
	if minVal == maxVal {
		return rrFormatCountNum(minVal) + "×"
	}
	if math.IsInf(maxVal, 0) {
		return "≥" + rrFormatCountNum(minVal) + "×"
	}
	if minVal == 0.0 {
		return "≤" + rrFormatCountNum(maxVal) + "×"
	}
	return rrFormatCountNum(minVal) + "–" + rrFormatCountNum(maxVal) + "×"
}

func rrBelow(offset float64, above, branch *rrLayoutBox, m *rrMetrics) float64 {
	return math.Max(offset+above.down+m.sep+branch.up, 2.0*m.arc)
}

func rrPushLeaf(arena *[]rrLayoutBox, kind rrBoxKind, text, id string, style TextStyle, m *rrMetrics) int {
	half := m.height / 2.0
	w := math.Max(rrEven(m.measurer.Width(text, m.size, style)+2.0*m.padding), m.height)
	idx := len(*arena)
	*arena = append(*arena, rrLayoutBox{
		kind: kind, width: w, up: half, down: half, text: text, id: id,
	})
	return idx
}

func rrPushBypass(arena *[]rrLayoutBox, kidID int, m *rrMetrics) int {
	kid := (*arena)[kidID]
	reach := math.Max(kid.up+m.sep, 2.0*m.arc)
	idx := len(*arena)
	*arena = append(*arena, rrLayoutBox{
		kind: rrBoxBypass, width: kid.width + 4.0*m.arc, up: reach, down: kid.down, kids: []int{kidID}, reach: reach,
	})
	return idx
}

func rrChildBudget(node *RailroadNode, room float64, m *rrMetrics) float64 {
	if math.IsInf(room, 0) || math.IsNaN(room) {
		return math.Inf(1)
	}
	around := 0.0
	switch node.Kind {
	case RailroadChoice, RailroadOptional:
		around = 4.0 * m.arc
	case RailroadRepetition:
		if node.Min == 0.0 {
			around = 6.0 * m.arc
		} else {
			around = 2.0 * m.arc
		}
	case RailroadSequence:
		around = 6.0 * m.arc
	}
	return math.Max(40.0, room-around)
}

func rrMeasure(root *RailroadNode, m *rrMetrics, initialRoom float64) ([]rrLayoutBox, int) {
	type frame struct {
		node      *RailroadNode
		room      float64
		nextChild int
		kids      []int
	}
	var arena []rrLayoutBox
	stack := []frame{{node: root, room: initialRoom}}

	for {
		top := &stack[len(stack)-1]
		var children []*RailroadNode
		switch top.node.Kind {
		case RailroadSequence, RailroadChoice:
			children = make([]*RailroadNode, len(top.node.Children))
			for i := range top.node.Children {
				children[i] = &top.node.Children[i]
			}
		case RailroadOptional, RailroadRepetition:
			if top.node.Element != nil {
				children = []*RailroadNode{top.node.Element}
			}
		}
		if top.nextChild < len(children) {
			child := children[top.nextChild]
			nextRoom := rrChildBudget(top.node, top.room, m)
			top.nextChild++
			stack = append(stack, frame{node: child, room: nextRoom})
			continue
		}
		done := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		var boxID int
		switch done.node.Kind {
		case RailroadTerminal:
			text := rrShown(done.node.Text)
			display := text
			if text != "" && strings.Trim(text, " ") == "" {
				display = strings.Repeat("␣", len(text))
			}
			boxID = rrPushLeaf(&arena, rrBoxTerminal, display, "", TextStyleMono, m)
		case RailroadNonTerminal:
			boxID = rrPushLeaf(&arena, rrBoxNonTerminal, rrShown(done.node.Text), done.node.Text, TextStyleNone, m)
		case RailroadSpecial:
			boxID = rrPushLeaf(&arena, rrBoxSpecial, fmt.Sprintf("? %s ?", rrShown(done.node.Text)), "", TextStyleItalic, m)
		case RailroadSequence:
			kids := done.kids
			width := 0.0
			if len(kids) > 1 {
				width = float64(len(kids)-1) * m.gap
			}
			up, down := 0.0, 0.0
			for _, k := range kids {
				width += arena[k].width
				up = math.Max(up, arena[k].up)
				down = math.Max(down, arena[k].down)
			}
			if width <= done.room || len(kids) < 2 {
				boxID = len(arena)
				arena = append(arena, rrLayoutBox{kind: rrBoxSequence, width: width, up: up, down: down, kids: kids})
			} else {
				rowLimit := math.Max(40.0, done.room-6.0*m.arc)
				type rowEntry struct {
					kids []int
					w    float64
				}
				var rows []rowEntry
				var row []int
				rowW := 0.0
				for _, k := range kids {
					kw := arena[k].width
					if len(row) > 0 && rowW+m.gap+kw > rowLimit {
						rows = append(rows, rowEntry{kids: row, w: rowW})
						row = nil
						rowW = 0.0
					}
					if len(row) > 0 {
						rowW += m.gap
					}
					rowW += kw
					row = append(row, k)
				}
				if len(row) > 0 {
					rows = append(rows, rowEntry{kids: row, w: rowW})
				}
				if len(rows) < 2 {
					boxID = len(arena)
					arena = append(arena, rrLayoutBox{kind: rrBoxSequence, width: width, up: up, down: down, kids: kids})
				} else {
					rowIDs := make([]int, len(rows))
					for i, re := range rows {
						rUp, rDown := 0.0, 0.0
						for _, k := range re.kids {
							rUp = math.Max(rUp, arena[k].up)
							rDown = math.Max(rDown, arena[k].down)
						}
						rid := len(arena)
						arena = append(arena, rrLayoutBox{kind: rrBoxSequence, width: re.w, up: rUp, down: rDown, kids: re.kids})
						rowIDs[i] = rid
					}
					foldedW := 0.0
					offset := 0.0
					rowGap := math.Max(m.sep, 2.0*m.arc)
					for i, rid := range rowIDs {
						foldedW = math.Max(foldedW, arena[rid].width)
						if i > 0 {
							offset += arena[rowIDs[i-1]].down + rowGap + arena[rid].up
						}
					}
					fUp := arena[rowIDs[0]].up
					fDown := offset + arena[rowIDs[len(rowIDs)-1]].down
					boxID = len(arena)
					arena = append(arena, rrLayoutBox{
						kind: rrBoxFolded, width: foldedW + 6.0*m.arc, up: fUp, down: fDown, kids: rowIDs,
					})
				}
			}
		case RailroadChoice:
			kids := done.kids
			inner := 0.0
			offset := 0.0
			for i, k := range kids {
				inner = math.Max(inner, arena[k].width)
				if i > 0 {
					offset = rrBelow(offset, &arena[kids[i-1]], &arena[k], m)
				}
			}
			cUp, cDown := 0.0, 0.0
			if len(kids) > 0 {
				cUp = arena[kids[0]].up
				cDown = offset + arena[kids[len(kids)-1]].down
			}
			boxID = len(arena)
			arena = append(arena, rrLayoutBox{kind: rrBoxChoice, width: inner + 4.0*m.arc, up: cUp, down: cDown, kids: kids})
		case RailroadOptional:
			boxID = rrPushBypass(&arena, done.kids[0], m)
		case RailroadRepetition:
			kidID := done.kids[0]
			if done.node.Min == 1.0 && done.node.Max == 1.0 {
				boxID = kidID
			} else {
				text := rrCountLabel(done.node.Min, done.node.Max)
				kid := arena[kidID]
				reach := math.Max(kid.down+m.sep, 2.0*m.arc)
				labelW := 0.0
				loopDown := reach + rrArrow/2.0 + 1.0
				if text != "" {
					labelW = rrEven(m.measurer.Width(text, rrCountSize, TextStyleNone))
					loopDown = reach + rrCountSize + 6.0
				}
				loopID := len(arena)
				arena = append(arena, rrLayoutBox{
					kind:  rrBoxLoop,
					width: math.Max(kid.width, labelW) + 2.0*m.arc,
					up:    kid.up,
					down:  loopDown,
					kids:  []int{kidID},
					text:  text,
					reach: reach,
				})
				if done.node.Min == 0.0 {
					boxID = rrPushBypass(&arena, loopID, m)
				} else {
					boxID = loopID
				}
			}
		}

		if len(stack) > 0 {
			stack[len(stack)-1].kids = append(stack[len(stack)-1].kids, boxID)
		} else {
			return arena, boxID
		}
	}
}

func (m *RailroadModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return Tighten(ctx.Options, func(tight bool) Rendered {
		return m.draw(ctx, tight)
	}), nil
}

func (m *RailroadModel) draw(ctx *RenderContext, tight bool) Rendered {
	base := spOptFloat(ctx.Options.FontSize, 16.0)
	fontSize := rrOption(ctx.Config, "fontSize", 0.0, 200.0)
	size := math.Round(base * 0.875)
	headSize := base
	if fontSize > 0 {
		size = fontSize
		headSize = fontSize
	}
	var padCfg *float64
	if sec := ctx.Config.Section("railroad"); sec != nil {
		if v, ok := getMapFloat(sec, "padding"); ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
			clamped := math.Min(v, 200.0)
			padCfg = &clamped
		}
	}
	lineHeight := math.Round(size * 1.5)
	boxPad := 12.0
	extraH := 9.0
	if padCfg != nil {
		boxPad = *padCfg
		extraH = 2.0 * *padCfg
	}
	gapLimit := math.Inf(1)
	arcLimit := math.Inf(1)
	if tight {
		gapLimit = 12.0
		arcLimit = 6.0
	}
	met := rrMetrics{
		measurer: ctx.Measurer,
		size:     size,
		padding:  boxPad,
		height:   rrEven(lineHeight + extraH),
		gap:      math.Min(rrOption(ctx.Config, "horizontalSeparation", 16.0, 500.0), gapLimit),
		sep:      rrOption(ctx.Config, "verticalSeparation", 10.0, 500.0),
		arc:      math.Min(rrOption(ctx.Config, "arcRadius", 10.0, 200.0), arcLimit),
	}
	showMarkers := true
	if sec := ctx.Config.Section("railroad"); sec != nil {
		if b, ok := getMapBool(sec, "showMarkers"); ok && !b {
			showMarkers = false
		}
	}
	radius := 0.0
	if showMarkers {
		radius = rrOption(ctx.Config, "markerRadius", 4.0, 50.0)
	}
	strokeWidth := rrOption(ctx.Config, "strokeWidth", 0.0, 20.0)
	strokeAttr := ""
	if strokeWidth > 0 {
		strokeAttr = fmt.Sprintf(` stroke-width="%s"`, Num(strokeWidth))
	}
	pad := spOptFloat(ctx.Options.Padding, 8.0)
	arc := met.arc

	aStr := Num(arc)
	turn := func(sweep int, dx, dy string) string {
		return fmt.Sprintf("a%s,%s 0 0 %d %s%s,%s%s", aStr, aStr, sweep, dx, aStr, dy, aStr)
	}
	eastToSouth := turn(1, "", "")
	southToEast := turn(0, "", "")
	eastToNorth := turn(0, "", "-")
	northToEast := turn(1, "", "-")
	loopDown := turn(0, "-", "")
	loopUp := turn(0, "-", "-")

	titleMaxW := 4000.0
	if tight {
		titleMaxW = TitleRoom(ctx.Options)
	}
	title := LayoutLabel(m.Title, false, ctx.Measurer, base, titleMaxW, TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 16.0
	}
	headHeight := math.Round(headSize * 1.5)
	textShift := size * 0.35
	boxTop := met.height / 2.0

	rounded := ctx.Theme.RoundedStandalone()
	fontMono := ctx.Theme.FontMono()
	surface := ctx.Theme.Surface()
	bg := ctx.Theme.Bg()
	border := ctx.Theme.Border()
	lineColor := ctx.Theme.Line()
	muted := ctx.Theme.Muted()
	headingW := ctx.Theme.HeadingWeight()

	var rulesSVG strings.Builder
	width := title.Width
	top := pad + titleHeight
	bottom := pad + title.Height

	room := math.Inf(1)
	if tight {
		room = math.Max(80.0, spOptFloat(ctx.Options.MaxWidth, 320.0)-2.0*pad-4.0*radius-2.0*rrLead-1.0)
	}

	for ri := range m.Rules {
		rule := &m.Rules[ri]
		arena, rootID := rrMeasure(&rule.Definition, &met, room)
		rootBox := arena[rootID]
		name := rrShown(rule.Name)
		baseline := top + headHeight + rrHeadGap + rootBox.up
		start := pad + 2.0*radius
		left := start + rrLead
		end := left + rootBox.width + rrLead

		var track, arrows, nodesSVG strings.Builder
		addLine := func(x1, y, x2 float64) {
			if x2 > x1 {
				track.WriteString(fmt.Sprintf("M%s,%sH%s", Num(x1), Num(y), Num(x2)))
			}
		}

		addLine(start, baseline, left)
		addLine(left+rootBox.width, baseline, end)

		type workItem struct {
			boxID int
			x, y  float64
		}
		work := []workItem{{rootID, left, baseline}}
		for len(work) > 0 {
			cur := work[len(work)-1]
			work = work[:len(work)-1]
			b := arena[cur.boxID]
			x, y := cur.x, cur.y
			right := x + b.width
			switch b.kind {
			case rrBoxSequence:
				kx := right
				for i, kidID := range slices.Backward(b.kids) {

					kx -= arena[kidID].width
					work = append(work, workItem{kidID, kx, y})
					if i > 0 {
						addLine(kx-met.gap, y, kx)
					}
					kx -= met.gap
				}
			case rrBoxFolded:
				startX := x + 2.0*arc
				from := len(work)
				offset := 0.0
				rowGap := math.Max(met.sep, 2.0*arc)
				addLine(x, y, startX)
				for i, kidID := range b.kids {
					kid := arena[kidID]
					ky := y + offset
					work = append(work, workItem{kidID, startX, ky})
					if i+1 < len(b.kids) {
						next := arena[b.kids[i+1]]
						nextOffset := offset + kid.down + rowGap + next.up
						mid := y + offset + kid.down + rowGap/2.0
						track.WriteString(fmt.Sprintf("M%s,%sH%sV%sH%sV%sH%s",
							Num(startX+kid.width), Num(ky), Num(right-2.0*arc),
							Num(mid), Num(x+arc), Num(y+nextOffset), Num(startX)))
						arrows.WriteString(fmt.Sprintf("M%s,%sl%s,%sl%s,%sz",
							Num(startX-rrArrow), Num(y+nextOffset-rrArrow/2.0),
							Num(rrArrow), Num(rrArrow/2.0), Num(-rrArrow), Num(rrArrow/2.0)))
						offset = nextOffset
					} else {
						track.WriteString(fmt.Sprintf("M%s,%sH%sV%sH%s",
							Num(startX+kid.width), Num(ky), Num(right-arc), Num(y), Num(right)))
					}
				}
				for l, r := from, len(work)-1; l < r; l, r = l+1, r-1 {
					work[l], work[r] = work[r], work[l]
				}
			case rrBoxChoice:
				inner := b.width - 4.0*arc
				railIn := x + arc
				railOut := right - arc
				from := len(work)
				offset := 0.0
				for i, kidID := range b.kids {
					kid := arena[kidID]
					if i > 0 {
						offset = rrBelow(offset, &arena[b.kids[i-1]], &kid, &met)
					}
					ky := y + offset
					kx := x + 2.0*arc + (inner-kid.width)/2.0
					last := i == len(b.kids)-1
					if i == 0 {
						addLine(x, y, kx)
						addLine(kx+kid.width, y, right)
					} else {
						if last {
							track.WriteString(fmt.Sprintf("M%s,%s%sV%s", Num(x), Num(y), eastToSouth, Num(ky-arc)))
						} else {
							track.WriteString(fmt.Sprintf("M%s,%s", Num(railIn), Num(ky-arc)))
						}
						track.WriteString(southToEast)
						if kx > railIn+arc {
							track.WriteString(fmt.Sprintf("H%s", Num(kx)))
						}
						track.WriteString(fmt.Sprintf("M%s,%s", Num(kx+kid.width), Num(ky)))
						if kx > railIn+arc {
							track.WriteString(fmt.Sprintf("H%s", Num(railOut-arc)))
						}
						track.WriteString(eastToNorth)
						if last {
							track.WriteString(fmt.Sprintf("V%s%s", Num(y+arc), northToEast))
						}
					}
					work = append(work, workItem{kidID, kx, ky})
				}
				for l, r := from, len(work)-1; l < r; l, r = l+1, r-1 {
					work[l], work[r] = work[r], work[l]
				}
			case rrBoxBypass:
				kidID := b.kids[0]
				kid := arena[kidID]
				kx := x + 2.0*arc
				addLine(x, y, kx)
				addLine(kx+kid.width, y, right)
				track.WriteString(fmt.Sprintf("M%s,%s%sV%s%sH%s%sV%s%s",
					Num(x), Num(y), eastToNorth, Num(y-b.reach+arc), northToEast,
					Num(right-2.0*arc), eastToSouth, Num(y-arc), southToEast))
				work = append(work, workItem{kidID, kx, y})
			case rrBoxLoop:
				kidID := b.kids[0]
				kid := arena[kidID]
				kx := x + (b.width-kid.width)/2.0
				loopY := y + b.reach
				middle := x + b.width/2.0
				addLine(x, y, kx)
				addLine(kx+kid.width, y, right)
				track.WriteString(fmt.Sprintf("M%s,%s%sV%s%sH%s%sV%s%s",
					Num(x+arc), Num(y), loopDown, Num(loopY-arc), southToEast,
					Num(right-arc), eastToNorth, Num(y+arc), loopUp))
				arrows.WriteString(fmt.Sprintf("M%s,%sl%s,%sv%sz",
					Num(middle-rrArrow/2.0), Num(loopY), Num(rrArrow), Num(-rrArrow/2.0), Num(rrArrow)))
				if b.text != "" {
					nodesSVG.WriteString(fmt.Sprintf(
						`<text class="pele-edge-label pele-count" %s font-size="%s" fill="%s">%s</text>`,
						XYAttrs(middle, loopY+rrCountSize+3.0), Num(rrCountSize), muted, Esc(b.text),
					))
				}
				work = append(work, workItem{kidID, kx, y})
			case rrBoxTerminal, rrBoxNonTerminal, rrBoxSpecial:
				space := ""
				if strings.HasPrefix(b.text, " ") || strings.HasSuffix(b.text, " ") || strings.Contains(b.text, "  ") {
					space = ` xml:space="preserve"`
				}
				shape := fmt.Sprintf(`<rect %s`, RectBox(x, y-boxTop, b.width, met.height))
				lbl := fmt.Sprintf(`<text x="%s" y="%s"%s`, Num(x+b.width/2.0), Num(y+textShift), space)
				switch b.kind {
				case rrBoxTerminal:
					nodesSVG.WriteString(fmt.Sprintf(
						`<g class="pele-node pele-terminal">%s rx="%s" fill="%s" stroke="%s"%s/>%s font-family="%s">%s</text></g>`,
						shape, Num(boxTop), surface, border, strokeAttr, lbl, fontMono, Esc(b.text),
					))
				case rrBoxNonTerminal:
					nodesSVG.WriteString(fmt.Sprintf(
						`<g class="pele-node pele-nonterminal" data-id="%s">%s fill="%s" stroke="%s"%s%s/>%s>%s</text></g>`,
						EscText(b.id), shape, bg, border, strokeAttr, rounded, lbl, Esc(b.text),
					))
				case rrBoxSpecial:
					inner := b.text[2 : len(b.text)-2]
					nodesSVG.WriteString(fmt.Sprintf(
						`<g class="pele-node pele-special">%s fill="%s" stroke="%s" stroke-dasharray="4 3"%s%s/>%s font-style="italic"><tspan fill="%s">? </tspan>%s<tspan fill="%s"> ?</tspan></text></g>`,
						shape, bg, border, strokeAttr, rounded, lbl, muted, Esc(inner), muted,
					))
				}
			}
		}

		markers := ""
		if radius > 0 {
			markers = fmt.Sprintf(
				`<circle class="pele-marker pele-start" %s fill="%s"/><circle class="pele-marker pele-end" cx="%s" cy="%s" r="%s" fill="%s"/>`,
				CircleBox(pad+radius, baseline, radius), lineColor, Num(end+radius), Num(baseline), Num(radius), lineColor,
			)
		}
		arrowsEl := ""
		if arrows.Len() > 0 {
			arrowsEl = fmt.Sprintf(`<path class="pele-marker" d="%s" fill="%s"/>`, arrows.String(), lineColor)
		}
		rulesSVG.WriteString(fmt.Sprintf(
			`<g class="pele-rule" data-id="%s"><text class="pele-rule-name" %s font-size="%s" font-weight="%s" text-anchor="start">%s</text><path class="pele-edge pele-track" d="%s" fill="none" stroke="%s"%s/>%s%s%s</g>`,
			EscText(rule.Name), XYAttrs(pad, top+headHeight/2.0+headSize*0.35), Num(headSize), headingW, Esc(name),
			track.String(), lineColor, strokeAttr, arrowsEl, markers, nodesSVG.String(),
		))
		width = math.Max(width, math.Max(end+2.0*radius-pad, ctx.Measurer.Width(name, headSize, TextStyleBold)))
		bottom = baseline + rootBox.down
		top = bottom + met.sep + rrRuleGap
	}

	totalWidth := math.Ceil(width + 2.0*pad)
	totalHeight := math.Ceil(bottom + pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	if rulesSVG.Len() > 0 {
		content.WriteString(fmt.Sprintf(
			`<g class="pele-rules" transform="translate(0.5,0.5)" font-size="%s" text-anchor="middle">%s</g>`,
			Num(size), rulesSVG.String(),
		))
	}
	return ctx.FinishPlain("railroad", totalWidth, totalHeight, base, Accessible{
		AccTitle: m.AccTitle,
		AccDescr: m.AccDescr,
	}, content.String())
}

func registerDiag_railroad() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramRailroad,
		Section: "railroad",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseRailroad(src, ctx.Title, ctx.Origin)
		},
	})
}
