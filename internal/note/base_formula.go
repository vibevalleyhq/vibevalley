package note

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type formulaValKind uint8

const (
	formulaValEmpty formulaValKind = iota
	formulaValNumber
	formulaValBool
	formulaValText
	formulaValList
)

type formulaVal struct {
	kind   formulaValKind
	number float64
	boolV  bool
	text   string
	list   []string
}

func formulaValFromCell(cell *protocol.BaseCellValue) formulaVal {
	if cell == nil {
		return formulaVal{kind: formulaValEmpty}
	}
	switch cell.Tag {
	case protocol.BaseCellValueTagBool:
		return formulaVal{kind: formulaValBool, boolV: cell.Bool}
	case protocol.BaseCellValueTagNumber, protocol.BaseCellValueTagProgress:
		n, _ := CellAsNumber(*cell)
		return formulaVal{kind: formulaValNumber, number: n}
	case protocol.BaseCellValueTagStrings:
		return formulaVal{kind: formulaValList, list: append([]string(nil), cell.Strings...)}
	case protocol.BaseCellValueTagCompare:
		labels := make([]string, len(cell.Shots))
		for i, p := range cell.Shots {
			labels[i] = p.Label
		}
		return formulaVal{kind: formulaValList, list: labels}
	default:
		return formulaVal{kind: formulaValText, text: CellAsText(*cell)}
	}
}

func (v formulaVal) asNumber() (float64, error) {
	switch v.kind {
	case formulaValNumber:
		return v.number, nil
	case formulaValBool:
		if v.boolV {
			return 1.0, nil
		}
		return 0.0, nil
	case formulaValEmpty:
		return 0.0, nil
	case formulaValText:
		t := strings.TrimSpace(v.text)
		if t == "" {
			return 0.0, nil
		}
		n, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return 0, invalidInputErr(fmt.Sprintf("non-numeric text: %s", v.text), nil)
		}
		return n, nil
	case formulaValList:
		return 0, invalidInputErr("list value is not numeric", nil)
	default:
		return 0.0, nil
	}
}

func (v formulaVal) asBool() bool {
	switch v.kind {
	case formulaValBool:
		return v.boolV
	case formulaValNumber:
		return v.number != 0.0 && !math.IsNaN(v.number)
	case formulaValText:
		return strings.TrimSpace(v.text) != ""
	case formulaValList:
		return len(v.list) > 0
	default:
		return false
	}
}

func (v formulaVal) intoText() string {
	switch v.kind {
	case formulaValText:
		return v.text
	case formulaValNumber:
		return formatJsNumber(v.number)
	case formulaValBool:
		if v.boolV {
			return "true"
		}
		return "false"
	case formulaValList:
		return strings.Join(v.list, ", ")
	default:
		return ""
	}
}

func (v formulaVal) countUnits() int {
	switch v.kind {
	case formulaValEmpty:
		return 0
	case formulaValList:
		return len(v.list)
	case formulaValText:
		if strings.TrimSpace(v.text) != "" {
			return 1
		}
		return 0
	case formulaValNumber, formulaValBool:
		return 1
	default:
		return 0
	}
}

func formulaValToCell(v formulaVal) protocol.BaseCellValue {
	switch v.kind {
	case formulaValNumber:
		if isFinite(v.number) {
			return protocol.BaseCellValue{
				Tag:    protocol.BaseCellValueTagNumber,
				Number: protocol.JsNumber(v.number),
			}
		}
		return TextCell("—")
	case formulaValBool:
		return protocol.BaseCellValue{
			Tag:  protocol.BaseCellValueTagBool,
			Bool: v.boolV,
		}
	case formulaValText:
		return TextCell(v.text)
	case formulaValList:
		return protocol.BaseCellValue{
			Tag:     protocol.BaseCellValueTagStrings,
			Strings: protocol.NonNilSlice(v.list),
		}
	default:
		return TextCell("")
	}
}

type formulaTokenKind uint8

const (
	fTokNum formulaTokenKind = iota
	fTokStr
	fTokBool
	fTokRef
	fTokIdent
	fTokPlus
	fTokMinus
	fTokStar
	fTokSlash
	fTokBang
	fTokEq
	fTokNeq
	fTokLt
	fTokLe
	fTokGt
	fTokGe
	fTokAnd
	fTokOr
	fTokLParen
	fTokRParen
	fTokComma
)

type formulaToken struct {
	kind  formulaTokenKind
	num   float64
	str   string
	boolV bool
}

func (t formulaToken) String() string {
	switch t.kind {
	case fTokNum:
		return fmt.Sprintf("Num(%v)", t.num)
	case fTokStr:
		return fmt.Sprintf("Str(%q)", t.str)
	case fTokBool:
		return fmt.Sprintf("Bool(%v)", t.boolV)
	case fTokRef:
		return fmt.Sprintf("Ref(%q)", t.str)
	case fTokIdent:
		return fmt.Sprintf("Ident(%q)", t.str)
	case fTokPlus:
		return "Plus"
	case fTokMinus:
		return "Minus"
	case fTokStar:
		return "Star"
	case fTokSlash:
		return "Slash"
	case fTokBang:
		return "Bang"
	case fTokEq:
		return "Eq"
	case fTokNeq:
		return "Neq"
	case fTokLt:
		return "Lt"
	case fTokLe:
		return "Le"
	case fTokGt:
		return "Gt"
	case fTokGe:
		return "Ge"
	case fTokAnd:
		return "And"
	case fTokOr:
		return "Or"
	case fTokLParen:
		return "LParen"
	case fTokRParen:
		return "RParen"
	case fTokComma:
		return "Comma"
	default:
		return "Unknown"
	}
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func tokenizeFormula(input string) ([]formulaToken, error) {
	n := len(input)
	i := 0
	var out []formulaToken
	for i < n {
		b := input[i]
		if isASCIIWhitespace(b) {
			i++
			continue
		}
		if b == '{' {
			start := i + 1
			relEnd := strings.IndexByte(input[start:], '}')
			if relEnd < 0 {
				return nil, invalidInputErr("unclosed '{' reference", nil)
			}
			name := strings.TrimSpace(input[start : start+relEnd])
			if name == "" {
				return nil, invalidInputErr("empty '{}' reference", nil)
			}
			out = append(out, formulaToken{kind: fTokRef, str: name})
			i = start + relEnd + 1
			continue
		}
		if b == '"' || b == '\'' {
			quote := rune(b)
			j := i + 1
			var sb strings.Builder
			closed := false
			for j < n {
				r, size := utf8.DecodeRuneInString(input[j:])
				j += size
				if r == '\\' {
					if j >= n {
						return nil, invalidInputErr("unterminated escape in string", nil)
					}
					esc, escSize := utf8.DecodeRuneInString(input[j:])
					j += escSize
					switch esc {
					case 'n':
						sb.WriteByte('\n')
					case 't':
						sb.WriteByte('\t')
					case 'r':
						sb.WriteByte('\r')
					default:
						sb.WriteRune(esc)
					}
				} else if r == quote {
					closed = true
					break
				} else {
					sb.WriteRune(r)
				}
			}
			if !closed {
				return nil, invalidInputErr("unterminated string literal", nil)
			}
			out = append(out, formulaToken{kind: fTokStr, str: sb.String()})
			i = j
			continue
		}
		if isASCIIDigit(b) || (b == '.' && i+1 < n && isASCIIDigit(input[i+1])) {
			start := i
			seenDot := false
			for i < n {
				if isASCIIDigit(input[i]) {
					i++
				} else if input[i] == '.' && !seenDot {
					seenDot = true
					i++
				} else {
					break
				}
			}
			num, err := strconv.ParseFloat(input[start:i], 64)
			if err != nil {
				return nil, invalidInputErr("invalid number", err)
			}
			out = append(out, formulaToken{kind: fTokNum, num: num})
			continue
		}
		if isASCIIAlpha(b) || b == '_' {
			start := i
			for i < n && (isASCIIAlnum(input[i]) || input[i] == '_') {
				i++
			}
			ident := input[start:i]
			if strings.EqualFold(ident, "true") {
				out = append(out, formulaToken{kind: fTokBool, boolV: true})
			} else if strings.EqualFold(ident, "false") {
				out = append(out, formulaToken{kind: fTokBool, boolV: false})
			} else {
				out = append(out, formulaToken{kind: fTokIdent, str: ident})
			}
			continue
		}
		if i+2 <= n {
			var twoKind formulaTokenKind
			matched := true
			switch input[i : i+2] {
			case "==":
				twoKind = fTokEq
			case "!=", "<>":
				twoKind = fTokNeq
			case "<=":
				twoKind = fTokLe
			case ">=":
				twoKind = fTokGe
			case "&&":
				twoKind = fTokAnd
			case "||":
				twoKind = fTokOr
			default:
				matched = false
			}
			if matched {
				out = append(out, formulaToken{kind: twoKind})
				i += 2
				continue
			}
		}
		var oneKind formulaTokenKind
		switch b {
		case '+':
			oneKind = fTokPlus
		case '-':
			oneKind = fTokMinus
		case '*':
			oneKind = fTokStar
		case '/':
			oneKind = fTokSlash
		case '!':
			oneKind = fTokBang
		case '=':
			oneKind = fTokEq
		case '<':
			oneKind = fTokLt
		case '>':
			oneKind = fTokGt
		case '(':
			oneKind = fTokLParen
		case ')':
			oneKind = fTokRParen
		case ',':
			oneKind = fTokComma
		default:
			return nil, invalidInputErr(fmt.Sprintf("unexpected character '%c'", b), nil)
		}
		out = append(out, formulaToken{kind: oneKind})
		i++
	}
	return out, nil
}

type formulaBinOp uint8

const (
	fBinOr formulaBinOp = iota
	fBinAnd
	fBinEq
	fBinNeq
	fBinLt
	fBinLe
	fBinGt
	fBinGe
	fBinAdd
	fBinSub
	fBinMul
	fBinDiv
)

type formulaExprKind uint8

const (
	fExprNum formulaExprKind = iota
	fExprStr
	fExprBool
	fExprRef
	fExprNeg
	fExprNot
	fExprBin
	fExprCall
)

type formulaExpr struct {
	kind  formulaExprKind
	num   float64
	str   string
	boolV bool
	op    formulaBinOp
	lhs   *formulaExpr
	rhs   *formulaExpr
	args  []*formulaExpr
}

type formulaParser struct {
	tokens []formulaToken
	pos    int
	depth  int
}

func (p *formulaParser) peek() (formulaToken, bool) {
	if p.pos >= len(p.tokens) {
		return formulaToken{}, false
	}
	return p.tokens[p.pos], true
}

func (p *formulaParser) next() (formulaToken, bool) {
	if p.pos >= len(p.tokens) {
		return formulaToken{}, false
	}
	tok := p.tokens[p.pos]
	p.pos++
	return tok, true
}

func (p *formulaParser) enter() error {
	p.depth++
	if p.depth > 64 {
		return invalidInputErr("formula nesting too deep", nil)
	}
	return nil
}

func (p *formulaParser) leave() {
	if p.depth > 0 {
		p.depth--
	}
}

func (p *formulaParser) parseExpr() (*formulaExpr, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave()
	return p.parseOr()
}

func (p *formulaParser) parseBinLeft(
	sub func() (*formulaExpr, error),
	mapOp func(formulaToken) (formulaBinOp, bool),
) (*formulaExpr, error) {
	lhs, err := sub()
	if err != nil {
		return nil, err
	}
	for {
		tok, ok := p.peek()
		if !ok {
			break
		}
		op, matched := mapOp(tok)
		if !matched {
			break
		}
		p.next()
		rhs, err := sub()
		if err != nil {
			return nil, err
		}
		lhs = &formulaExpr{kind: fExprBin, op: op, lhs: lhs, rhs: rhs}
	}
	return lhs, nil
}

func (p *formulaParser) parseOr() (*formulaExpr, error) {
	return p.parseBinLeft(p.parseAnd, func(t formulaToken) (formulaBinOp, bool) {
		if t.kind == fTokOr {
			return fBinOr, true
		}
		return 0, false
	})
}

func (p *formulaParser) parseAnd() (*formulaExpr, error) {
	return p.parseBinLeft(p.parseCmp, func(t formulaToken) (formulaBinOp, bool) {
		if t.kind == fTokAnd {
			return fBinAnd, true
		}
		return 0, false
	})
}

func (p *formulaParser) parseCmp() (*formulaExpr, error) {
	return p.parseBinLeft(p.parseAdd, func(t formulaToken) (formulaBinOp, bool) {
		switch t.kind {
		case fTokEq:
			return fBinEq, true
		case fTokNeq:
			return fBinNeq, true
		case fTokLt:
			return fBinLt, true
		case fTokLe:
			return fBinLe, true
		case fTokGt:
			return fBinGt, true
		case fTokGe:
			return fBinGe, true
		default:
			return 0, false
		}
	})
}

func (p *formulaParser) parseAdd() (*formulaExpr, error) {
	return p.parseBinLeft(p.parseMul, func(t formulaToken) (formulaBinOp, bool) {
		switch t.kind {
		case fTokPlus:
			return fBinAdd, true
		case fTokMinus:
			return fBinSub, true
		default:
			return 0, false
		}
	})
}

func (p *formulaParser) parseMul() (*formulaExpr, error) {
	return p.parseBinLeft(p.parseUnary, func(t formulaToken) (formulaBinOp, bool) {
		switch t.kind {
		case fTokStar:
			return fBinMul, true
		case fTokSlash:
			return fBinDiv, true
		default:
			return 0, false
		}
	})
}

func (p *formulaParser) parseUnary() (*formulaExpr, error) {
	tok, ok := p.peek()
	if ok {
		switch tok.kind {
		case fTokMinus:
			p.next()
			inner, err := p.parseUnary()
			if err != nil {
				return nil, err
			}
			return &formulaExpr{kind: fExprNeg, lhs: inner}, nil
		case fTokPlus:
			p.next()
			return p.parseUnary()
		case fTokBang:
			p.next()
			inner, err := p.parseUnary()
			if err != nil {
				return nil, err
			}
			return &formulaExpr{kind: fExprNot, lhs: inner}, nil
		}
	}
	return p.parsePrimary()
}

func (p *formulaParser) parsePrimary() (*formulaExpr, error) {
	tok, ok := p.next()
	if !ok {
		return nil, invalidInputErr("unexpected end of formula", nil)
	}
	switch tok.kind {
	case fTokNum:
		return &formulaExpr{kind: fExprNum, num: tok.num}, nil
	case fTokStr:
		return &formulaExpr{kind: fExprStr, str: tok.str}, nil
	case fTokBool:
		return &formulaExpr{kind: fExprBool, boolV: tok.boolV}, nil
	case fTokRef:
		return &formulaExpr{kind: fExprRef, str: tok.str}, nil
	case fTokIdent:
		nextTok, hasNext := p.peek()
		if !hasNext || nextTok.kind != fTokLParen {
			return nil, invalidInputErr(fmt.Sprintf("unexpected identifier '%s'", tok.str), nil)
		}
		p.next()
		var args []*formulaExpr
		if peekTok, hasPeek := p.peek(); !hasPeek || peekTok.kind != fTokRParen {
			for {
				arg, err := p.parseExpr()
				if err != nil {
					return nil, err
				}
				args = append(args, arg)
				if commaTok, hasComma := p.peek(); hasComma && commaTok.kind == fTokComma {
					p.next()
				} else {
					break
				}
			}
		}
		closeTok, hasClose := p.next()
		if !hasClose || closeTok.kind != fTokRParen {
			return nil, invalidInputErr("expected ')' after function arguments", nil)
		}
		return &formulaExpr{kind: fExprCall, str: tok.str, args: args}, nil
	case fTokLParen:
		inner, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		closeTok, hasClose := p.next()
		if !hasClose || closeTok.kind != fTokRParen {
			return nil, invalidInputErr("expected ')'", nil)
		}
		return inner, nil
	default:
		return nil, invalidInputErr(fmt.Sprintf("unexpected token %s", tok.String()), nil)
	}
}

func compileFormula(formula string) (*formulaExpr, error) {
	trimmed := strings.TrimSpace(formula)
	if trimmed == "" {
		return nil, nil
	}
	tokens, err := tokenizeFormula(trimmed)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, nil
	}
	p := formulaParser{tokens: tokens}
	expr, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if p.pos != len(tokens) {
		return nil, invalidInputErr("unexpected trailing tokens", nil)
	}
	return expr, nil
}

type columnLookup struct {
	byID        map[string]string
	byName      map[string]string
	byLowerName map[string]string
}

func newColumnLookup(columns []protocol.BaseColumn) columnLookup {
	byID := make(map[string]string, len(columns))
	byName := make(map[string]string, len(columns))
	byLowerName := make(map[string]string, len(columns))
	for _, col := range columns {
		byID[col.ID] = col.ID
		if _, exists := byName[col.Name]; !exists {
			byName[col.Name] = col.ID
		}
		lower := asciiLower(col.Name)
		if _, exists := byLowerName[lower]; !exists {
			byLowerName[lower] = col.ID
		}
	}
	return columnLookup{
		byID:        byID,
		byName:      byName,
		byLowerName: byLowerName,
	}
}

func (l *columnLookup) resolveCell(key string, row *protocol.BaseRow) formulaVal {
	if row == nil || row.Cells == nil {
		return formulaVal{kind: formulaValEmpty}
	}
	colID, ok := l.byID[key]
	if !ok {
		colID, ok = l.byName[key]
	}
	if !ok {
		colID, ok = l.byLowerName[asciiLower(key)]
	}
	if ok {
		if cell, exists := row.Cells[colID]; exists {
			return formulaValFromCell(&cell)
		}
	}
	if cell, exists := row.Cells[key]; exists {
		return formulaValFromCell(&cell)
	}
	return formulaVal{kind: formulaValEmpty}
}

type compiledFormulaEntry struct {
	colID string
	expr  *formulaExpr
	err   error
}

type compiledSheetFormulas struct {
	entries []compiledFormulaEntry
}

func compileSheetFormulas(columns []protocol.BaseColumn) compiledSheetFormulas {
	var entries []compiledFormulaEntry
	for _, col := range columns {
		if col.Kind != protocol.BaseColumnKindFormula {
			continue
		}
		if col.Formula == nil {
			entries = append(entries, compiledFormulaEntry{colID: col.ID})
			continue
		}
		expr, err := compileFormula(*col.Formula)
		entries = append(entries, compiledFormulaEntry{
			colID: col.ID,
			expr:  expr,
			err:   err,
		})
	}
	return compiledSheetFormulas{entries: entries}
}

func compareFormulaValues(lhs, rhs formulaVal) int {
	if lhs.kind == formulaValEmpty && rhs.kind == formulaValEmpty {
		return 0
	}
	if lhs.kind == formulaValNumber || rhs.kind == formulaValNumber {
		na, errA := lhs.asNumber()
		nb, errB := rhs.asNumber()
		if errA == nil && errB == nil {
			return compareFloat(na, nb)
		}
		return strings.Compare(lhs.intoText(), rhs.intoText())
	}
	if lhs.kind == formulaValBool && rhs.kind == formulaValBool {
		if lhs.boolV == rhs.boolV {
			return 0
		}
		if !lhs.boolV && rhs.boolV {
			return -1
		}
		return 1
	}
	return strings.Compare(lhs.intoText(), rhs.intoText())
}

func evalExprIndexed(expr *formulaExpr, lookup *columnLookup, row *protocol.BaseRow) (formulaVal, error) {
	switch expr.kind {
	case fExprNum:
		return formulaVal{kind: formulaValNumber, number: expr.num}, nil
	case fExprStr:
		return formulaVal{kind: formulaValText, text: expr.str}, nil
	case fExprBool:
		return formulaVal{kind: formulaValBool, boolV: expr.boolV}, nil
	case fExprRef:
		return lookup.resolveCell(expr.str, row), nil
	case fExprNeg:
		v, err := evalExprIndexed(expr.lhs, lookup, row)
		if err != nil {
			return formulaVal{}, err
		}
		n, err := v.asNumber()
		if err != nil {
			return formulaVal{}, err
		}
		return formulaVal{kind: formulaValNumber, number: -n}, nil
	case fExprNot:
		v, err := evalExprIndexed(expr.lhs, lookup, row)
		if err != nil {
			return formulaVal{}, err
		}
		return formulaVal{kind: formulaValBool, boolV: !v.asBool()}, nil
	case fExprBin:
		switch expr.op {
		case fBinOr:
			l, err := evalExprIndexed(expr.lhs, lookup, row)
			if err != nil {
				return formulaVal{}, err
			}
			if l.asBool() {
				return formulaVal{kind: formulaValBool, boolV: true}, nil
			}
			r, err := evalExprIndexed(expr.rhs, lookup, row)
			if err != nil {
				return formulaVal{}, err
			}
			return formulaVal{kind: formulaValBool, boolV: r.asBool()}, nil
		case fBinAnd:
			l, err := evalExprIndexed(expr.lhs, lookup, row)
			if err != nil {
				return formulaVal{}, err
			}
			if !l.asBool() {
				return formulaVal{kind: formulaValBool, boolV: false}, nil
			}
			r, err := evalExprIndexed(expr.rhs, lookup, row)
			if err != nil {
				return formulaVal{}, err
			}
			return formulaVal{kind: formulaValBool, boolV: r.asBool()}, nil
		case fBinAdd, fBinSub, fBinMul, fBinDiv:
			lv, err := evalExprIndexed(expr.lhs, lookup, row)
			if err != nil {
				return formulaVal{}, err
			}
			a, err := lv.asNumber()
			if err != nil {
				return formulaVal{}, err
			}
			rv, err := evalExprIndexed(expr.rhs, lookup, row)
			if err != nil {
				return formulaVal{}, err
			}
			b, err := rv.asNumber()
			if err != nil {
				return formulaVal{}, err
			}
			var res float64
			switch expr.op {
			case fBinAdd:
				res = a + b
			case fBinSub:
				res = a - b
			case fBinMul:
				res = a * b
			case fBinDiv:
				if b == 0.0 {
					return formulaVal{}, invalidInputErr("division by zero", nil)
				}
				res = a / b
			}
			if !isFinite(res) {
				return formulaVal{}, invalidInputErr("non-finite arithmetic result", nil)
			}
			return formulaVal{kind: formulaValNumber, number: res}, nil
		case fBinEq, fBinNeq, fBinLt, fBinLe, fBinGt, fBinGe:
			l, err := evalExprIndexed(expr.lhs, lookup, row)
			if err != nil {
				return formulaVal{}, err
			}
			r, err := evalExprIndexed(expr.rhs, lookup, row)
			if err != nil {
				return formulaVal{}, err
			}
			ord := compareFormulaValues(l, r)
			var matched bool
			switch expr.op {
			case fBinEq:
				matched = ord == 0
			case fBinNeq:
				matched = ord != 0
			case fBinLt:
				matched = ord < 0
			case fBinLe:
				matched = ord <= 0
			case fBinGt:
				matched = ord > 0
			case fBinGe:
				matched = ord >= 0
			}
			return formulaVal{kind: formulaValBool, boolV: matched}, nil
		}
	case fExprCall:
		switch asciiLower(expr.str) {
		case "concat":
			var sb strings.Builder
			for _, arg := range expr.args {
				v, err := evalExprIndexed(arg, lookup, row)
				if err != nil {
					return formulaVal{}, err
				}
				sb.WriteString(v.intoText())
			}
			return formulaVal{kind: formulaValText, text: sb.String()}, nil
		case "count":
			total := 0
			for _, arg := range expr.args {
				v, err := evalExprIndexed(arg, lookup, row)
				if err != nil {
					return formulaVal{}, err
				}
				total += v.countUnits()
			}
			return formulaVal{kind: formulaValNumber, number: float64(total)}, nil
		case "if":
			if len(expr.args) != 3 {
				return formulaVal{}, invalidInputErr("if(cond, a, b) requires 3 arguments", nil)
			}
			cond, err := evalExprIndexed(expr.args[0], lookup, row)
			if err != nil {
				return formulaVal{}, err
			}
			if cond.asBool() {
				return evalExprIndexed(expr.args[1], lookup, row)
			}
			return evalExprIndexed(expr.args[2], lookup, row)
		default:
			return formulaVal{}, invalidInputErr(fmt.Sprintf("unknown function '%s'", expr.str), nil)
		}
	}
	return formulaVal{kind: formulaValEmpty}, nil
}

func cloneBaseRow(row protocol.BaseRow) protocol.BaseRow {
	out := row
	out.Cells = make(map[string]protocol.BaseCellValue, len(row.Cells))
	for k, v := range row.Cells {
		out.Cells[k] = cloneBaseCellValue(v)
	}
	if row.AnnotationRef != nil {
		cp := *row.AnnotationRef
		if row.AnnotationRef.Number != nil {
			num := *row.AnnotationRef.Number
			cp.Number = &num
		}
		out.AnnotationRef = &cp
	}
	return out
}

func cloneBaseCellValue(v protocol.BaseCellValue) protocol.BaseCellValue {
	out := v
	if v.Strings != nil {
		out.Strings = append([]string(nil), v.Strings...)
	}
	if v.Progress != nil {
		cp := *v.Progress
		if v.Progress.Total != nil {
			t := *v.Progress.Total
			cp.Total = &t
		}
		out.Progress = &cp
	}
	if v.DateRange != nil {
		cp := *v.DateRange
		if v.DateRange.End != nil {
			e := *v.DateRange.End
			cp.End = &e
		}
		out.DateRange = &cp
	}
	if v.AgentRun != nil {
		cp := *v.AgentRun
		if v.AgentRun.Summary != nil {
			s := *v.AgentRun.Summary
			cp.Summary = &s
		}
		if v.AgentRun.SessionId != nil {
			s := *v.AgentRun.SessionId
			cp.SessionId = &s
		}
		if v.AgentRun.SpawnedIssueId != nil {
			s := *v.AgentRun.SpawnedIssueId
			cp.SpawnedIssueId = &s
		}
		out.AgentRun = &cp
	}
	if v.Shots != nil {
		out.Shots = make([]protocol.ComparePair, len(v.Shots))
		for i, shot := range v.Shots {
			cp := shot
			if shot.Before != nil {
				b := *shot.Before
				cp.Before = &b
			}
			if shot.Annotations != nil {
				cp.Annotations = append([]protocol.MediaAnnotation(nil), shot.Annotations...)
			}
			out.Shots[i] = cp
		}
	}
	return out
}

func evaluateRowFormulasCompiled(compiled *compiledSheetFormulas, lookup *columnLookup, row protocol.BaseRow) protocol.BaseRow {
	out := cloneBaseRow(row)
	if len(compiled.entries) == 0 {
		return out
	}
	for _, entry := range compiled.entries {
		var val protocol.BaseCellValue
		if entry.err != nil {
			val = TextCell("—")
		} else if entry.expr == nil {
			val = TextCell("")
		} else {
			res, err := evalExprIndexed(entry.expr, lookup, &out)
			if err != nil {
				val = TextCell("—")
			} else {
				val = formulaValToCell(res)
			}
		}
		out.Cells[entry.colID] = val
	}
	return out
}

// EvaluateRowFormulas evaluates all BaseColumnKindFormula columns in columns against row
// without panicking, populating computed cells on a cloned BaseRow.
func EvaluateRowFormulas(columns []protocol.BaseColumn, row protocol.BaseRow) protocol.BaseRow {
	lookup := newColumnLookup(columns)
	compiled := compileSheetFormulas(columns)
	return evaluateRowFormulasCompiled(&compiled, &lookup, row)
}

// EvaluateFormula evaluates a single deterministic Base formula expression against columns and row.
// Returns a clean fallback string BaseCellValue (text) on syntax or runtime errors.
func EvaluateFormula(formula string, columns []protocol.BaseColumn, row *protocol.BaseRow) protocol.BaseCellValue {
	trimmed := strings.TrimSpace(formula)
	if trimmed == "" {
		return TextCell("")
	}
	lookup := newColumnLookup(columns)
	expr, err := compileFormula(trimmed)
	if err != nil {
		return TextCell("—")
	}
	if expr == nil {
		return TextCell("")
	}
	res, err := evalExprIndexed(expr, &lookup, row)
	if err != nil {
		return TextCell("—")
	}
	return formulaValToCell(res)
}
