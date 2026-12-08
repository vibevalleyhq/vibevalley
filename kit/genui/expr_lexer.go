package genui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

type rawTemplatePart struct {
	isExpr  bool
	literal string
	source  string
	pos     int
}

type tokenKind uint8

const (
	tokNull tokenKind = iota
	tokTrue
	tokFalse
	tokNumber
	tokText
	tokTemplate
	tokIdent
	tokStateVar
	tokPlus
	tokMinus
	tokStar
	tokSlash
	tokPercent
	tokCaret
	tokBang
	tokEqEq
	tokBangEq
	tokLt
	tokLtEq
	tokGt
	tokGtEq
	tokAndAnd
	tokOrOr
	tokQuestion
	tokColon
	tokFatArrow
	tokDot
	tokComma
	tokLParen
	tokRParen
	tokLBracket
	tokRBracket
	tokLBrace
	tokRBrace
	tokEOF
)

type token struct {
	kind     tokenKind
	pos      int
	num      float64
	str      string
	template []rawTemplatePart
}

func scanRawTemplate(input string, stopAtDoubleQuote bool, maxDepth int) ([]rawTemplatePart, *GenUiError) {
	i := 0
	var parts []rawTemplatePart
	var literal strings.Builder

	for i < len(input) {
		b := input[i]
		if stopAtDoubleQuote && b == '"' {
			break
		}
		if !stopAtDoubleQuote && b == '\\' && i+2 < len(input) && input[i+1] == '$' && input[i+2] == '{' {
			literal.WriteString("${")
			i += 3
			continue
		}
		if stopAtDoubleQuote && b == '\\' && i+1 < len(input) {
			switch input[i+1] {
			case '$':
				literal.WriteByte('$')
				i += 2
				continue
			case 'n':
				literal.WriteByte('\n')
				i += 2
				continue
			case 't':
				literal.WriteByte('\t')
				i += 2
				continue
			case 'r':
				literal.WriteByte('\r')
				i += 2
				continue
			case '"':
				literal.WriteByte('"')
				i += 2
				continue
			case '\\':
				literal.WriteByte('\\')
				i += 2
				continue
			}
		}
		if b == '$' && i+1 < len(input) && input[i+1] == '{' {
			if literal.Len() > 0 {
				parts = append(parts, rawTemplatePart{literal: literal.String()})
				literal.Reset()
			}
			exprStart := i + 2
			exprEnd, err := findMatchingBrace(input, exprStart, 0, maxDepth)
			if err != nil {
				return nil, err
			}
			exprSrc := input[exprStart:exprEnd]
			if strings.TrimSpace(exprSrc) == "" {
				return nil, &GenUiError{Code: ErrCodeExprParse, Pos: i, Message: "empty template interpolation"}
			}
			parts = append(parts, rawTemplatePart{isExpr: true, source: exprSrc, pos: exprStart})
			i = exprEnd + 1
			continue
		}
		r, size := utf8.DecodeRuneInString(input[i:])
		literal.WriteRune(r)
		i += size
	}

	if literal.Len() > 0 || len(parts) == 0 {
		parts = append(parts, rawTemplatePart{literal: literal.String()})
	}
	return parts, nil
}

func findMatchingBrace(input string, start, depth, maxDepth int) (int, *GenUiError) {
	if depth > maxDepth {
		return 0, &GenUiError{Code: ErrCodeDepthLimitExceeded, Limit: maxDepth}
	}
	i := start
	braceDepth := 1
	inSingle := false
	inDouble := false

	for i < len(input) {
		b := input[i]
		if inSingle {
			if b == '\\' && i+1 < len(input) {
				i += 2
				continue
			}
			if b == '\'' {
				inSingle = false
			}
			i++
			continue
		}
		if inDouble {
			if b == '\\' && i+1 < len(input) {
				i += 2
				continue
			}
			if b == '"' {
				inDouble = false
			} else if b == '$' && i+1 < len(input) && input[i+1] == '{' {
				innerEnd, err := findMatchingBrace(input, i+2, depth+1, maxDepth)
				if err != nil {
					return 0, err
				}
				i = innerEnd + 1
				continue
			}
			i++
			continue
		}
		switch b {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '{':
			braceDepth++
		case '}':
			braceDepth--
			if braceDepth == 0 {
				return i, nil
			}
		}
		i++
	}

	pos := max(start-2, 0)
	return 0, &GenUiError{
		Code:    ErrCodeExprParse,
		Pos:     pos,
		Message: "unterminated template interpolation `${...}`",
	}
}

func tokenize(input string, maxDepth int) ([]token, *GenUiError) {
	var tokens []token
	i := 0

	for i < len(input) {
		b := input[i]
		if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v' {
			i++
			continue
		}
		start := i
		switch b {
		case '+':
			tokens = append(tokens, token{kind: tokPlus, pos: start})
			i++
		case '-':
			tokens = append(tokens, token{kind: tokMinus, pos: start})
			i++
		case '*':
			tokens = append(tokens, token{kind: tokStar, pos: start})
			i++
		case '/':
			tokens = append(tokens, token{kind: tokSlash, pos: start})
			i++
		case '%':
			tokens = append(tokens, token{kind: tokPercent, pos: start})
			i++
		case '^':
			tokens = append(tokens, token{kind: tokCaret, pos: start})
			i++
		case '?':
			tokens = append(tokens, token{kind: tokQuestion, pos: start})
			i++
		case ':':
			tokens = append(tokens, token{kind: tokColon, pos: start})
			i++
		case '.':
			tokens = append(tokens, token{kind: tokDot, pos: start})
			i++
		case ',':
			tokens = append(tokens, token{kind: tokComma, pos: start})
			i++
		case '(':
			tokens = append(tokens, token{kind: tokLParen, pos: start})
			i++
		case ')':
			tokens = append(tokens, token{kind: tokRParen, pos: start})
			i++
		case '[':
			tokens = append(tokens, token{kind: tokLBracket, pos: start})
			i++
		case ']':
			tokens = append(tokens, token{kind: tokRBracket, pos: start})
			i++
		case '{':
			tokens = append(tokens, token{kind: tokLBrace, pos: start})
			i++
		case '}':
			tokens = append(tokens, token{kind: tokRBrace, pos: start})
			i++
		case '=':
			if i+1 < len(input) && input[i+1] == '=' {
				tokens = append(tokens, token{kind: tokEqEq, pos: start})
				i += 2
			} else if i+1 < len(input) && input[i+1] == '>' {
				tokens = append(tokens, token{kind: tokFatArrow, pos: start})
				i += 2
			} else {
				return nil, &GenUiError{
					Code:    ErrCodeExprParse,
					Pos:     start,
					Message: "unexpected `=` (use `==` for equality or `=>` for lambda)",
				}
			}
		case '!':
			if i+1 < len(input) && input[i+1] == '=' {
				tokens = append(tokens, token{kind: tokBangEq, pos: start})
				i += 2
			} else {
				tokens = append(tokens, token{kind: tokBang, pos: start})
				i++
			}
		case '<':
			if i+1 < len(input) && input[i+1] == '=' {
				tokens = append(tokens, token{kind: tokLtEq, pos: start})
				i += 2
			} else {
				tokens = append(tokens, token{kind: tokLt, pos: start})
				i++
			}
		case '>':
			if i+1 < len(input) && input[i+1] == '=' {
				tokens = append(tokens, token{kind: tokGtEq, pos: start})
				i += 2
			} else {
				tokens = append(tokens, token{kind: tokGt, pos: start})
				i++
			}
		case '&':
			if i+1 < len(input) && input[i+1] == '&' {
				tokens = append(tokens, token{kind: tokAndAnd, pos: start})
				i += 2
			} else {
				return nil, &GenUiError{
					Code:    ErrCodeExprParse,
					Pos:     start,
					Message: "unexpected `&` (use `&&` for logical AND)",
				}
			}
		case '|':
			if i+1 < len(input) && input[i+1] == '|' {
				tokens = append(tokens, token{kind: tokOrOr, pos: start})
				i += 2
			} else {
				return nil, &GenUiError{
					Code:    ErrCodeExprParse,
					Pos:     start,
					Message: "unexpected `|` (use `||` for logical OR)",
				}
			}
		case '\'':
			s, nextI, err := lexSingleQuoted(input, start)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, token{kind: tokText, pos: start, str: s})
			i = nextI
		case '"':
			tok, nextI, err := lexDoubleQuoted(input, start, maxDepth)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, tok)
			i = nextI
		case '$':
			i++
			identStart := i
			for i < len(input) && isIdentContinue(input[i]) {
				i++
			}
			if i == identStart {
				return nil, &GenUiError{Code: ErrCodeExprParse, Pos: start, Message: "expected variable name after `$`"}
			}
			tokens = append(tokens, token{kind: tokStateVar, pos: start, str: input[identStart:i]})
		default:
			if b >= '0' && b <= '9' {
				num, nextI, err := lexNumber(input, start)
				if err != nil {
					return nil, err
				}
				tokens = append(tokens, token{kind: tokNumber, pos: start, num: num})
				i = nextI
			} else if isIdentStart(b) {
				for i < len(input) && isIdentContinue(input[i]) {
					i++
				}
				word := input[start:i]
				switch word {
				case "null":
					tokens = append(tokens, token{kind: tokNull, pos: start})
				case "true":
					tokens = append(tokens, token{kind: tokTrue, pos: start})
				case "false":
					tokens = append(tokens, token{kind: tokFalse, pos: start})
				default:
					tokens = append(tokens, token{kind: tokIdent, pos: start, str: word})
				}
			} else {
				r, _ := utf8.DecodeRuneInString(input[start:])
				return nil, &GenUiError{
					Code:    ErrCodeExprParse,
					Pos:     start,
					Message: fmt.Sprintf("unexpected character `%c`", r),
				}
			}
		}
	}

	tokens = append(tokens, token{kind: tokEOF, pos: len(input)})
	return tokens, nil
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentContinue(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

func lexNumber(input string, start int) (float64, int, *GenUiError) {
	i := start
	for i < len(input) && input[i] >= '0' && input[i] <= '9' {
		i++
	}
	if i+1 < len(input) && input[i] == '.' && input[i+1] >= '0' && input[i+1] <= '9' {
		i++
		for i < len(input) && input[i] >= '0' && input[i] <= '9' {
			i++
		}
	}
	if i < len(input) && (input[i] == 'e' || input[i] == 'E') {
		expPos := i
		i++
		if i < len(input) && (input[i] == '+' || input[i] == '-') {
			i++
		}
		digitsStart := i
		for i < len(input) && input[i] >= '0' && input[i] <= '9' {
			i++
		}
		if i == digitsStart {
			return 0, 0, &GenUiError{Code: ErrCodeExprParse, Pos: expPos, Message: "invalid exponent in number literal"}
		}
	}
	slice := input[start:i]
	parsed, err := strconv.ParseFloat(slice, 64)
	if err != nil {
		if numErr, ok := err.(*strconv.NumError); ok && numErr.Err == strconv.ErrRange && math.IsInf(parsed, 0) {
			return 0, 0, &GenUiError{Code: ErrCodeNonFiniteResult, Context: fmt.Sprintf("number literal `%s`", slice)}
		}
		return 0, 0, &GenUiError{Code: ErrCodeExprParse, Pos: start, Message: fmt.Sprintf("invalid number literal `%s`", slice)}
	}
	if math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, 0, &GenUiError{Code: ErrCodeNonFiniteResult, Context: fmt.Sprintf("number literal `%s`", slice)}
	}
	return normalizeZero(parsed), i, nil
}

func lexSingleQuoted(input string, start int) (string, int, *GenUiError) {
	i := start + 1
	var out strings.Builder
	for i < len(input) {
		b := input[i]
		if b == '\'' {
			return out.String(), i + 1, nil
		}
		if b == '\\' {
			if i+1 >= len(input) {
				return "", 0, &GenUiError{Code: ErrCodeExprParse, Pos: start, Message: "unterminated escape in string literal"}
			}
			switch input[i+1] {
			case '\'':
				out.WriteByte('\'')
			case '"':
				out.WriteByte('"')
			case '\\':
				out.WriteByte('\\')
			case 'n':
				out.WriteByte('\n')
			case 't':
				out.WriteByte('\t')
			case 'r':
				out.WriteByte('\r')
			case '$':
				out.WriteByte('$')
			default:
				out.WriteByte(input[i+1])
			}
			i += 2
			continue
		}
		r, size := utf8.DecodeRuneInString(input[i:])
		out.WriteRune(r)
		i += size
	}
	return "", 0, &GenUiError{Code: ErrCodeExprParse, Pos: start, Message: "unterminated single-quoted string literal"}
}

func lexDoubleQuoted(input string, start, maxDepth int) (token, int, *GenUiError) {
	i := start + 1
	var parts []rawTemplatePart
	var literal strings.Builder
	hasExpr := false

	for i < len(input) {
		b := input[i]
		if b == '"' {
			if !hasExpr {
				return token{kind: tokText, pos: start, str: literal.String()}, i + 1, nil
			}
			if literal.Len() > 0 {
				parts = append(parts, rawTemplatePart{literal: literal.String()})
			}
			return token{kind: tokTemplate, pos: start, template: parts}, i + 1, nil
		}
		if b == '\\' {
			if i+1 >= len(input) {
				return token{}, 0, &GenUiError{Code: ErrCodeExprParse, Pos: start, Message: "unterminated escape in string literal"}
			}
			switch input[i+1] {
			case '"':
				literal.WriteByte('"')
			case '\'':
				literal.WriteByte('\'')
			case '\\':
				literal.WriteByte('\\')
			case 'n':
				literal.WriteByte('\n')
			case 't':
				literal.WriteByte('\t')
			case 'r':
				literal.WriteByte('\r')
			case '$':
				literal.WriteByte('$')
			default:
				literal.WriteByte(input[i+1])
			}
			i += 2
			continue
		}
		if b == '$' && i+1 < len(input) && input[i+1] == '{' {
			hasExpr = true
			if literal.Len() > 0 {
				parts = append(parts, rawTemplatePart{literal: literal.String()})
				literal.Reset()
			}
			exprStart := i + 2
			exprEnd, err := findMatchingBrace(input, exprStart, 0, maxDepth)
			if err != nil {
				return token{}, 0, err
			}
			exprSrc := input[exprStart:exprEnd]
			if strings.TrimSpace(exprSrc) == "" {
				return token{}, 0, &GenUiError{Code: ErrCodeExprParse, Pos: i, Message: "empty template interpolation"}
			}
			parts = append(parts, rawTemplatePart{isExpr: true, source: exprSrc, pos: exprStart})
			i = exprEnd + 1
			continue
		}
		r, size := utf8.DecodeRuneInString(input[i:])
		literal.WriteRune(r)
		i += size
	}

	return token{}, 0, &GenUiError{Code: ErrCodeExprParse, Pos: start, Message: "unterminated double-quoted string literal"}
}
