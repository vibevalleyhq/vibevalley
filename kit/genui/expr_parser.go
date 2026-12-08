package genui

import (
	"fmt"
	"strings"
)

// ParseExpr parses a GenUI expression with default evaluation limits.
func ParseExpr(source string) (*Expr, *GenUiError) {
	return ParseExprWithLimits(source, DefaultEvalLimits())
}

// ParseExprWithLimits parses a GenUI expression bounded by limits.
func ParseExprWithLimits(source string, limits EvalLimits) (*Expr, *GenUiError) {
	trimmed := stripLeadingFormulaEq(source)
	return parseExprNested(trimmed, 0, limits)
}

// ParseTemplate parses a `${...}` template string with default evaluation limits.
func ParseTemplate(source string) (*Template, *GenUiError) {
	return ParseTemplateWithLimits(source, DefaultEvalLimits())
}

// ParseTemplateWithLimits parses a `${...}` template string bounded by limits.
func ParseTemplateWithLimits(source string, limits EvalLimits) (*Template, *GenUiError) {
	rawParts, err := scanRawTemplate(source, false, limits.MaxDepth)
	if err != nil {
		return nil, err
	}
	parts, err := compileTemplateParts(rawParts, 0, limits)
	if err != nil {
		return nil, err
	}
	return &Template{Parts: parts}, nil
}

func stripLeadingFormulaEq(source string) string {
	trimmed := strings.TrimSpace(source)
	if rest, ok := strings.CutPrefix(trimmed, "="); ok && !strings.HasPrefix(rest, "=") {
		return rest
	}
	return trimmed
}

func compileTemplateParts(rawParts []rawTemplatePart, depth int, limits EvalLimits) ([]TemplatePart, *GenUiError) {
	compiled := make([]TemplatePart, 0, len(rawParts))
	for _, part := range rawParts {
		if !part.isExpr {
			compiled = append(compiled, TemplatePart{Literal: part.literal})
			continue
		}
		expr, err := parseExprNested(part.source, depth+1, limits)
		if err != nil {
			if err.Code == ErrCodeExprParse {
				return nil, &GenUiError{Code: ErrCodeExprParse, Pos: part.pos + err.Pos, Message: err.Message}
			}
			return nil, err
		}
		compiled = append(compiled, TemplatePart{IsExpr: true, Expr: expr})
	}
	return compiled, nil
}

func parseExprNested(source string, depth int, limits EvalLimits) (*Expr, *GenUiError) {
	if depth > limits.MaxDepth {
		return nil, &GenUiError{Code: ErrCodeDepthLimitExceeded, Limit: limits.MaxDepth}
	}
	tokens, err := tokenize(source, limits.MaxDepth)
	if err != nil {
		return nil, err
	}
	p := exprParser{
		tokens: tokens,
		cursor: 0,
		depth:  depth,
		limits: limits,
	}
	expr, err := p.parseTernary()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokEOF {
		return nil, &GenUiError{
			Code:    ErrCodeExprParse,
			Pos:     p.peek().pos,
			Message: "unexpected trailing token in expression",
		}
	}
	return expr, nil
}

type exprParser struct {
	tokens []token
	cursor int
	depth  int
	limits EvalLimits
}

func (p *exprParser) enterDepth() *GenUiError {
	p.depth++
	if p.depth > p.limits.MaxDepth {
		return &GenUiError{Code: ErrCodeDepthLimitExceeded, Limit: p.limits.MaxDepth}
	}
	return nil
}

func (p *exprParser) leaveDepth() {
	if p.depth > 0 {
		p.depth--
	}
}

func (p *exprParser) peek() token {
	idx := min(p.cursor, len(p.tokens)-1)
	return p.tokens[idx]
}

func (p *exprParser) peekAt(offset int) token {
	idx := min(p.cursor+offset, len(p.tokens)-1)
	return p.tokens[idx]
}

func (p *exprParser) advance() token {
	tok := p.peek()
	if p.cursor+1 < len(p.tokens) {
		p.cursor++
	}
	return tok
}

func (p *exprParser) expect(expected tokenKind, label string) *GenUiError {
	if p.peek().kind == expected {
		p.advance()
		return nil
	}
	return &GenUiError{
		Code:    ErrCodeExprParse,
		Pos:     p.peek().pos,
		Message: "expected " + label,
	}
}

func (p *exprParser) parseTernary() (*Expr, *GenUiError) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.leaveDepth()

	cond, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.peek().kind == tokQuestion {
		p.advance()
		thenBranch, err := p.parseTernary()
		if err != nil {
			return nil, err
		}
		if err := p.expect(tokColon, "`:` in ternary expression"); err != nil {
			return nil, err
		}
		elseBranch, err := p.parseTernary()
		if err != nil {
			return nil, err
		}
		return &Expr{
			Kind:       ExprTernary,
			Cond:       cond,
			ThenBranch: thenBranch,
			ElseBranch: elseBranch,
		}, nil
	}
	return cond, nil
}

func (p *exprParser) parseOr() (*Expr, *GenUiError) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOrOr {
		p.advance()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = &Expr{Kind: ExprBinary, BinaryOp: BinaryOr, Left: left, Right: right}
	}
	return left, nil
}

func (p *exprParser) parseAnd() (*Expr, *GenUiError) {
	left, err := p.parseEquality()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokAndAnd {
		p.advance()
		right, err := p.parseEquality()
		if err != nil {
			return nil, err
		}
		left = &Expr{Kind: ExprBinary, BinaryOp: BinaryAnd, Left: left, Right: right}
	}
	return left, nil
}

func (p *exprParser) parseEquality() (*Expr, *GenUiError) {
	left, err := p.parseComparison()
	if err != nil {
		return nil, err
	}
	for {
		var op BinaryOp
		switch p.peek().kind {
		case tokEqEq:
			op = BinaryEq
		case tokBangEq:
			op = BinaryNe
		default:
			return left, nil
		}
		p.advance()
		right, err := p.parseComparison()
		if err != nil {
			return nil, err
		}
		left = &Expr{Kind: ExprBinary, BinaryOp: op, Left: left, Right: right}
	}
}

func (p *exprParser) parseComparison() (*Expr, *GenUiError) {
	left, err := p.parseAdditive()
	if err != nil {
		return nil, err
	}
	for {
		var op BinaryOp
		switch p.peek().kind {
		case tokLt:
			op = BinaryLt
		case tokLtEq:
			op = BinaryLe
		case tokGt:
			op = BinaryGt
		case tokGtEq:
			op = BinaryGe
		default:
			return left, nil
		}
		p.advance()
		right, err := p.parseAdditive()
		if err != nil {
			return nil, err
		}
		left = &Expr{Kind: ExprBinary, BinaryOp: op, Left: left, Right: right}
	}
}

func (p *exprParser) parseAdditive() (*Expr, *GenUiError) {
	left, err := p.parseMultiplicative()
	if err != nil {
		return nil, err
	}
	for {
		var op BinaryOp
		switch p.peek().kind {
		case tokPlus:
			op = BinaryAdd
		case tokMinus:
			op = BinarySub
		default:
			return left, nil
		}
		p.advance()
		right, err := p.parseMultiplicative()
		if err != nil {
			return nil, err
		}
		left = &Expr{Kind: ExprBinary, BinaryOp: op, Left: left, Right: right}
	}
}

func (p *exprParser) parseMultiplicative() (*Expr, *GenUiError) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		var op BinaryOp
		switch p.peek().kind {
		case tokStar:
			op = BinaryMul
		case tokSlash:
			op = BinaryDiv
		case tokPercent:
			op = BinaryMod
		default:
			return left, nil
		}
		p.advance()
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = &Expr{Kind: ExprBinary, BinaryOp: op, Left: left, Right: right}
	}
}

func (p *exprParser) parseUnary() (*Expr, *GenUiError) {
	var op UnaryOp
	var hasOp bool
	switch p.peek().kind {
	case tokMinus:
		op, hasOp = UnaryNeg, true
	case tokBang:
		op, hasOp = UnaryNot, true
	case tokPlus:
		op, hasOp = UnaryPos, true
	}
	if hasOp {
		if err := p.enterDepth(); err != nil {
			return nil, err
		}
		p.advance()
		operand, err := p.parseUnary()
		p.leaveDepth()
		if err != nil {
			return nil, err
		}
		return &Expr{Kind: ExprUnary, UnaryOp: op, Left: operand}, nil
	}
	return p.parsePower()
}

func (p *exprParser) parsePower() (*Expr, *GenUiError) {
	base, err := p.parsePostfix()
	if err != nil {
		return nil, err
	}
	if p.peek().kind == tokCaret {
		if err := p.enterDepth(); err != nil {
			return nil, err
		}
		p.advance()
		exp, err := p.parseUnary()
		p.leaveDepth()
		if err != nil {
			return nil, err
		}
		return &Expr{Kind: ExprBinary, BinaryOp: BinaryPow, Left: base, Right: exp}, nil
	}
	return base, nil
}

func (p *exprParser) parsePostfix() (*Expr, *GenUiError) {
	expr, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for {
		if p.peek().kind == tokDot {
			p.advance()
			tok := p.advance()
			if tok.kind != tokIdent {
				return nil, &GenUiError{Code: ErrCodeExprParse, Pos: tok.pos, Message: "expected field name after `.`"}
			}
			expr = &Expr{Kind: ExprField, Target: expr, Name: tok.str}
		} else if p.peek().kind == tokLBracket {
			p.advance()
			index, err := p.parseTernary()
			if err != nil {
				return nil, err
			}
			if err := p.expect(tokRBracket, "`]` after index expression"); err != nil {
				return nil, err
			}
			expr = &Expr{Kind: ExprIndex, Target: expr, Index: index}
		} else {
			break
		}
	}
	return expr, nil
}

func (p *exprParser) parsePrimary() (*Expr, *GenUiError) {
	tok := p.advance()
	switch tok.kind {
	case tokNull:
		return &Expr{Kind: ExprLiteral, Literal: NullValue()}, nil
	case tokTrue:
		return &Expr{Kind: ExprLiteral, Literal: BoolValue(true)}, nil
	case tokFalse:
		return &Expr{Kind: ExprLiteral, Literal: BoolValue(false)}, nil
	case tokNumber:
		return &Expr{Kind: ExprLiteral, Literal: MustNumberValue(tok.num)}, nil
	case tokText:
		return &Expr{Kind: ExprLiteral, Literal: TextValue(tok.str)}, nil
	case tokTemplate:
		parts, err := compileTemplateParts(tok.template, p.depth, p.limits)
		if err != nil {
			return nil, err
		}
		return &Expr{Kind: ExprTemplate, Parts: parts}, nil
	case tokStateVar:
		return &Expr{Kind: ExprVar, Name: tok.str}, nil
	case tokIdent:
		if p.peek().kind == tokLParen {
			p.advance()
			return p.parseCall(tok.str)
		}
		return &Expr{Kind: ExprVar, Name: tok.str}, nil
	case tokLParen:
		expr, err := p.parseTernary()
		if err != nil {
			return nil, err
		}
		if err := p.expect(tokRParen, "`)`"); err != nil {
			return nil, err
		}
		return expr, nil
	case tokLBracket:
		var items []*Expr
		for p.peek().kind != tokRBracket && p.peek().kind != tokEOF {
			item, err := p.parseTernary()
			if err != nil {
				return nil, err
			}
			items = append(items, item)
			if len(items) > p.limits.MaxCollectionLen {
				return nil, &GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: p.limits.MaxCollectionLen}
			}
			if p.peek().kind == tokComma {
				p.advance()
			} else {
				break
			}
		}
		if err := p.expect(tokRBracket, "`]`"); err != nil {
			return nil, err
		}
		return &Expr{Kind: ExprList, Items: items}, nil
	case tokLBrace:
		var entries []RecordExprEntry
		for p.peek().kind != tokRBrace && p.peek().kind != tokEOF {
			keyTok := p.advance()
			if keyTok.kind != tokIdent && keyTok.kind != tokText {
				return nil, &GenUiError{Code: ErrCodeExprParse, Pos: keyTok.pos, Message: "expected record field key"}
			}
			if err := p.expect(tokColon, "`:` after record key"); err != nil {
				return nil, err
			}
			val, err := p.parseTernary()
			if err != nil {
				return nil, err
			}
			entries = append(entries, RecordExprEntry{Key: keyTok.str, Value: val})
			if len(entries) > p.limits.MaxCollectionLen {
				return nil, &GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: p.limits.MaxCollectionLen}
			}
			if p.peek().kind == tokComma {
				p.advance()
			} else {
				break
			}
		}
		if err := p.expect(tokRBrace, "`}`"); err != nil {
			return nil, err
		}
		return &Expr{Kind: ExprRecord, RecordEntries: entries}, nil
	default:
		return nil, &GenUiError{Code: ErrCodeExprParse, Pos: tok.pos, Message: "expected expression"}
	}
}

type higherOrderKind uint8

const (
	hoMap higherOrderKind = iota
	hoFilter
	hoSortBy
	hoAny
	hoAll
)

func (h higherOrderKind) name() string {
	switch h {
	case hoMap:
		return "map"
	case hoFilter:
		return "filter"
	case hoSortBy:
		return "sort_by"
	case hoAny:
		return "any"
	case hoAll:
		return "all"
	default:
		return ""
	}
}

func (p *exprParser) parseCall(name string) (*Expr, *GenUiError) {
	switch name {
	case "map":
		return p.parseHigherOrder(hoMap)
	case "filter":
		return p.parseHigherOrder(hoFilter)
	case "sort_by":
		return p.parseHigherOrder(hoSortBy)
	case "any":
		return p.parseHigherOrder(hoAny)
	case "all":
		return p.parseHigherOrder(hoAll)
	default:
		fn, ok := builtinFromName(name)
		if !ok {
			return nil, &GenUiError{Code: ErrCodeUnknownFunction, Name: name}
		}
		var args []*Expr
		for p.peek().kind != tokRParen && p.peek().kind != tokEOF {
			arg, err := p.parseTernary()
			if err != nil {
				return nil, err
			}
			args = append(args, arg)
			if p.peek().kind == tokComma {
				p.advance()
			} else {
				break
			}
		}
		if err := p.expect(tokRParen, "`)` after function arguments"); err != nil {
			return nil, err
		}
		return &Expr{Kind: ExprCall, Func: fn, Args: args}, nil
	}
}

func (p *exprParser) parseHigherOrder(kind higherOrderKind) (*Expr, *GenUiError) {
	fnName := kind.name()
	if p.peek().kind == tokRParen {
		return nil, &GenUiError{Code: ErrCodeArityMismatch, Function: fnName, Expected: "2..=4", ActualN: 0}
	}
	list, err := p.parseTernary()
	if err != nil {
		return nil, err
	}
	if err := p.expect(tokComma, "`,` after list argument"); err != nil {
		return nil, err
	}

	var param, indexParam string
	var hasIndexParam bool
	var body *Expr
	var descending bool

	if lp, lidx, lHasIdx, ok := p.tryParseLambdaHeader(); ok {
		param, indexParam, hasIndexParam = lp, lidx, lHasIdx
		body, err = p.parseTernary()
		if err != nil {
			return nil, err
		}
		if kind == hoSortBy && p.peek().kind == tokComma {
			p.advance()
			descending, err = p.parseSortOrder()
			if err != nil {
				return nil, err
			}
		}
	} else {
		var rest []*Expr
		for p.peek().kind != tokRParen && p.peek().kind != tokEOF {
			item, err := p.parseTernary()
			if err != nil {
				return nil, err
			}
			rest = append(rest, item)
			if p.peek().kind == tokComma {
				p.advance()
			} else {
				break
			}
		}
		if kind == hoSortBy && len(rest) >= 3 {
			last := rest[len(rest)-1]
			if last.Kind == ExprLiteral && last.Literal.Kind == ValueText && (last.Literal.Text == "asc" || last.Literal.Text == "desc") {
				descending = last.Literal.Text == "desc"
				rest = rest[:len(rest)-1]
			}
		}
		switch len(rest) {
		case 1:
			param, indexParam, hasIndexParam = "item", "index", true
			body = rest[0]
		case 2:
			if rest[0].Kind != ExprVar {
				return nil, &GenUiError{
					Code:    ErrCodeExprParse,
					Pos:     p.peek().pos,
					Message: fmt.Sprintf("`%s` expects a parameter identifier as its second argument", fnName),
				}
			}
			param = rest[0].Name
			body = rest[1]
		case 3:
			if rest[0].Kind != ExprVar || rest[1].Kind != ExprVar {
				return nil, &GenUiError{
					Code:    ErrCodeExprParse,
					Pos:     p.peek().pos,
					Message: fmt.Sprintf("`%s` expects identifier parameter names before body", fnName),
				}
			}
			param = rest[0].Name
			indexParam = rest[1].Name
			hasIndexParam = true
			body = rest[2]
		default:
			return nil, &GenUiError{
				Code:     ErrCodeArityMismatch,
				Function: fnName,
				Expected: "2..=4",
				ActualN:  len(rest) + 1,
			}
		}
	}

	if p.peek().kind == tokComma {
		p.advance()
	}
	if err := p.expect(tokRParen, "`)` after higher-order call"); err != nil {
		return nil, err
	}

	var exprKind ExprKind
	switch kind {
	case hoMap:
		exprKind = ExprMap
	case hoFilter:
		exprKind = ExprFilter
	case hoSortBy:
		exprKind = ExprSortBy
	case hoAny:
		exprKind = ExprAny
	case hoAll:
		exprKind = ExprAll
	}
	return &Expr{
		Kind:          exprKind,
		List:          list,
		Param:         param,
		IndexParam:    indexParam,
		HasIndexParam: hasIndexParam,
		Body:          body,
		Descending:    descending,
	}, nil
}

func (p *exprParser) tryParseLambdaHeader() (string, string, bool, bool) {
	if p.peek().kind == tokIdent && p.peekAt(1).kind == tokFatArrow {
		param := p.peek().str
		p.advance()
		p.advance()
		return param, "", false, true
	}
	if p.peek().kind == tokLParen && p.peekAt(1).kind == tokIdent {
		if p.peekAt(2).kind == tokRParen && p.peekAt(3).kind == tokFatArrow {
			param := p.peekAt(1).str
			for range 4 {
				p.advance()
			}
			return param, "", false, true
		}
		if p.peekAt(2).kind == tokComma && p.peekAt(3).kind == tokIdent && p.peekAt(4).kind == tokRParen && p.peekAt(5).kind == tokFatArrow {
			param := p.peekAt(1).str
			idxParam := p.peekAt(3).str
			for range 6 {
				p.advance()
			}
			return param, idxParam, true, true
		}
	}
	return "", "", false, false
}

func (p *exprParser) parseSortOrder() (bool, *GenUiError) {
	tok := p.advance()
	if tok.kind == tokText {
		if tok.str == "asc" {
			return false, nil
		}
		if tok.str == "desc" {
			return true, nil
		}
	}
	return false, &GenUiError{
		Code:    ErrCodeExprParse,
		Pos:     tok.pos,
		Message: "sort_by direction must be `'asc'` or `'desc'`",
	}
}
