package genui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/vm"
)

// ParseExpr parses and compiles a GenUI expression with DefaultEvalLimits.
func ParseExpr(source string) (*Expr, *GenUiError) {
	return ParseExprWithLimits(source, DefaultEvalLimits())
}

// ParseExprWithLimits parses and compiles a GenUI expression under limits.
func ParseExprWithLimits(source string, limits EvalLimits) (*Expr, *GenUiError) {
	trimmed := strings.TrimSpace(source)
	if strings.HasPrefix(trimmed, "=") && !strings.HasPrefix(trimmed, "==") {
		trimmed = strings.TrimSpace(trimmed[1:])
	}
	if trimmed == "" {
		return nil, &GenUiError{Code: ErrCodeExprParse, Message: "empty expression"}
	}
	c := &exprCompiler{limits: limits}
	prog, keys, gerr := c.compileSub(trimmed, nil, 0)
	if gerr != nil {
		return nil, gerr
	}
	return &Expr{
		prog:     prog,
		subProgs: c.subProgs,
		freeKeys: sortedMapKeys(keys),
	}, nil
}

// ParseTemplate parses a raw `${...}` template with DefaultEvalLimits.
func ParseTemplate(source string) (*Template, *GenUiError) {
	return ParseTemplateWithLimits(source, DefaultEvalLimits())
}

// ParseTemplateWithLimits parses a raw `${...}` template under limits.
func ParseTemplateWithLimits(source string, limits EvalLimits) (*Template, *GenUiError) {
	parts, err := scanRawTemplate(source, limits)
	if err != nil {
		return nil, err
	}
	return &Template{Parts: parts}, nil
}

func scanRawTemplate(source string, limits EvalLimits) ([]TemplatePart, *GenUiError) {
	var parts []TemplatePart
	var lit strings.Builder
	i := 0
	n := len(source)
	for i < n {
		if source[i] == '\\' && i+2 < n && source[i+1] == '$' && source[i+2] == '{' {
			lit.WriteString("${")
			i += 3
			continue
		}
		if source[i] == '$' && i+1 < n && source[i+1] == '{' {
			if lit.Len() > 0 {
				parts = append(parts, TemplatePart{Text: lit.String()})
				lit.Reset()
			}
			end, err := findMatchingBrace(source, i+2)
			if err != nil {
				return nil, err
			}
			inner := strings.TrimSpace(source[i+2 : end])
			if inner == "" {
				return nil, &GenUiError{Code: ErrCodeExprParse, Pos: i, Message: "empty ${...} interpolation"}
			}
			ex, err := ParseExprWithLimits(inner, limits)
			if err != nil {
				return nil, err
			}
			parts = append(parts, TemplatePart{IsExpr: true, Expr: ex})
			i = end + 1
			continue
		}
		lit.WriteByte(source[i])
		i++
	}
	if lit.Len() > 0 {
		parts = append(parts, TemplatePart{Text: lit.String()})
	}
	return parts, nil
}

func findMatchingBrace(s string, start int) (int, *GenUiError) {
	depth := 1
	i := start
	n := len(s)
	for i < n {
		ch := s[i]
		if ch == '\'' || ch == '"' {
			quote := ch
			i++
			for i < n {
				c := s[i]
				i++
				if c == '\\' && i < n {
					i++
					continue
				}
				if c == quote {
					break
				}
			}
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				return i, nil
			}
		}
		i++
	}
	return 0, &GenUiError{Code: ErrCodeExprParse, Pos: start, Message: "unterminated ${...} interpolation"}
}

type exprCompiler struct {
	limits   EvalLimits
	subProgs []subProgram
}

func (c *exprCompiler) compileSub(source string, bound []string, depth int) (*vm.Program, map[string]struct{}, *GenUiError) {
	if depth > c.limits.MaxDepth {
		return nil, nil, &GenUiError{Code: ErrCodeDepthLimitExceeded, Limit: c.limits.MaxDepth}
	}
	extraKeys := make(map[string]struct{})
	norm, gerr := c.preprocess(source, bound, depth, extraKeys)
	if gerr != nil {
		return nil, nil, gerr
	}
	patcher := &genuiPatcher{
		limits: c.limits,
		bound:  bound,
		keys:   extraKeys,
	}
	prog, err := expr.Compile(
		norm,
		expr.Env(&genuiEvalEnv{}),
		expr.DisableAllBuiltins(),
		expr.Patch(patcher),
	)
	if patcher.gerr != nil {
		return nil, nil, patcher.gerr
	}
	if err != nil {
		return nil, nil, &GenUiError{Code: ErrCodeExprParse, Message: err.Error()}
	}
	return prog, extraKeys, nil
}

var exprReservedWords = map[string]bool{
	"if": true, "else": true, "in": true, "not": true, "and": true, "or": true,
	"contains": true, "matches": true, "startsWith": true, "endsWith": true,
	"let": true, "nil": true,
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

func skipWS(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
		i++
	}
	return i
}

func (c *exprCompiler) preprocess(src string, bound []string, depth int, extraKeys map[string]struct{}) (string, *GenUiError) {
	var out strings.Builder
	out.Grow(len(src) + 32)
	n := len(src)
	i := 0
	nest := depth
	var prevNonSpace byte

	for i < n {
		ch := src[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			out.WriteByte(ch)
			i++
			continue
		}

		// Single-quoted plain string literal.
		if ch == '\'' {
			end, err := scanQuotedEnd(src, i)
			if err != nil {
				return "", err
			}
			out.WriteString(src[i : end+1])
			prevNonSpace = '\''
			i = end + 1
			continue
		}

		// Double-quoted string literal (may contain ${...} interpolation).
		if ch == '"' {
			rewritten, nextIdx, err := c.preprocessDoubleQuote(src, i, bound, nest, extraKeys)
			if err != nil {
				return "", err
			}
			out.WriteString(rewritten)
			prevNonSpace = '"'
			i = nextIdx
			continue
		}

		// Track nesting depth for (), [], {}.
		if ch == '(' || ch == '[' || ch == '{' {
			nest++
			if nest > c.limits.MaxDepth {
				return "", &GenUiError{Code: ErrCodeDepthLimitExceeded, Limit: c.limits.MaxDepth}
			}
			out.WriteByte(ch)
			prevNonSpace = ch
			i++
			continue
		}
		if ch == ')' || ch == ']' || ch == '}' {
			nest--
			out.WriteByte(ch)
			prevNonSpace = ch
			i++
			continue
		}

		// `$var` state reference -> `var`.
		if ch == '$' {
			if i+1 >= n || !isIdentStart(src[i+1]) {
				return "", &GenUiError{Code: ErrCodeExprParse, Pos: i, Message: "expected identifier after '$'"}
			}
			start := i + 1
			j := start + 1
			for j < n && isIdentPart(src[j]) {
				j++
			}
			ident := src[start:j]
			if exprReservedWords[ident] || ident == "null" || ident == "true" || ident == "false" {
				out.WriteString("__var_")
			}
			out.WriteString(ident)
			prevNonSpace = ident[len(ident)-1]
			i = j
			continue
		}

		// Identifiers, function calls, higher-order calls, record keys, `null`.
		if isIdentStart(ch) {
			start := i
			j := i + 1
			for j < n && isIdentPart(src[j]) {
				j++
			}
			ident := src[start:j]
			afterWS := skipWS(src, j)

			// Field access `.ident` -> keep untouched (property name after dot).
			if prevNonSpace == '.' {
				out.WriteString(ident)
				prevNonSpace = ident[len(ident)-1]
				i = j
				continue
			}

			// Unquoted record literal key `{a: 1}` or `, a: 1`: quote key if followed by ':' (not inside ternary).
			if afterWS < n && src[afterWS] == ':' && (prevNonSpace == '{' || prevNonSpace == ',') {
				out.WriteString(strconv.Quote(ident))
				prevNonSpace = '"'
				i = j
				continue
			}

			// Function call `ident(...)`.
			if afterWS < n && src[afterWS] == '(' {
				switch ident {
				case "map", "filter", "sort_by", "any", "all":
					rewritten, nextIdx, err := c.preprocessHigherOrder(ident, src, afterWS, bound, nest, extraKeys)
					if err != nil {
						return "", err
					}
					out.WriteString(rewritten)
					prevNonSpace = ')'
					i = nextIdx
					continue
				case "coalesce":
					rewritten, nextIdx, err := c.preprocessCoalesce(src, afterWS, bound, nest, extraKeys)
					if err != nil {
						return "", err
					}
					out.WriteString(rewritten)
					prevNonSpace = ')'
					i = nextIdx
					continue
				default:
					out.WriteString("__fn_")
					out.WriteString(ident)
					prevNonSpace = ident[len(ident)-1]
					i = j
					continue
				}
			}

			switch ident {
			case "null":
				out.WriteString("nil")
			case "true", "false":
				out.WriteString(ident)
			default:
				if exprReservedWords[ident] {
					out.WriteString("__var_")
				}
				out.WriteString(ident)
			}
			prevNonSpace = ident[len(ident)-1]
			i = j
			continue
		}

		out.WriteByte(ch)
		prevNonSpace = ch
		i++
	}
	return out.String(), nil
}

func scanQuotedEnd(src string, start int) (int, *GenUiError) {
	quote := src[start]
	i := start + 1
	for i < len(src) {
		c := src[i]
		if c == '\\' && i+1 < len(src) {
			i += 2
			continue
		}
		if c == quote {
			return i, nil
		}
		i++
	}
	return 0, &GenUiError{Code: ErrCodeExprParse, Pos: start, Message: "unterminated string literal"}
}

func (c *exprCompiler) preprocessDoubleQuote(src string, start int, bound []string, depth int, extraKeys map[string]struct{}) (string, int, *GenUiError) {
	end, err := scanQuotedEnd(src, start)
	if err != nil {
		return "", 0, err
	}
	inner := src[start+1 : end]
	// Fast path: no unescaped "${" inside double quotes.
	if !strings.Contains(inner, "${") {
		return strconv.Quote(unescapeGenUIString(inner)), end + 1, nil
	}
	var args []string
	var lit strings.Builder
	i := 0
	for i < len(inner) {
		if inner[i] == '\\' && i+1 < len(inner) {
			next := inner[i+1]
			switch next {
			case 'n':
				lit.WriteByte('\n')
			case 't':
				lit.WriteByte('\t')
			case 'r':
				lit.WriteByte('\r')
			default:
				lit.WriteByte(next)
			}
			i += 2
			continue
		}
		if inner[i] == '$' && i+1 < len(inner) && inner[i+1] == '{' {
			if lit.Len() > 0 {
				args = append(args, strconv.Quote(lit.String()))
				lit.Reset()
			}
			closeIdx, gerr := findMatchingBrace(inner, i+2)
			if gerr != nil {
				return "", 0, gerr
			}
			exprText := strings.TrimSpace(inner[i+2 : closeIdx])
			if exprText == "" {
				return "", 0, &GenUiError{Code: ErrCodeExprParse, Pos: start + 1 + i, Message: "empty ${...} interpolation"}
			}
			normInner, gerr := c.preprocess(exprText, bound, depth+1, extraKeys)
			if gerr != nil {
				return "", 0, gerr
			}
			args = append(args, "("+normInner+")")
			i = closeIdx + 1
			continue
		}
		lit.WriteByte(inner[i])
		i++
	}
	if lit.Len() > 0 {
		args = append(args, strconv.Quote(lit.String()))
	}
	if len(args) == 0 {
		return `""`, end + 1, nil
	}
	return "__fn___tpl(" + strings.Join(args, ", ") + ")", end + 1, nil
}

func unescapeGenUIString(raw string) string {
	if !strings.ContainsRune(raw, '\\') {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			i++
			switch raw[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			default:
				b.WriteByte(raw[i])
			}
			continue
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

func splitCallArgs(src string, openParen int) ([]string, int, *GenUiError) {
	var args []string
	depth := 1
	argStart := openParen + 1
	i := openParen + 1
	n := len(src)
	for i < n {
		ch := src[i]
		if ch == '\'' || ch == '"' {
			end, err := scanQuotedEnd(src, i)
			if err != nil {
				return nil, 0, err
			}
			i = end + 1
			continue
		}
		switch ch {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
			if depth == 0 {
				seg := strings.TrimSpace(src[argStart:i])
				if seg != "" || len(args) > 0 {
					if seg != "" {
						args = append(args, seg)
					}
				}
				return args, i + 1, nil
			}
		case ',':
			if depth == 1 {
				args = append(args, strings.TrimSpace(src[argStart:i]))
				argStart = i + 1
			}
		}
		i++
	}
	return nil, 0, &GenUiError{Code: ErrCodeExprParse, Pos: openParen, Message: "unterminated call arguments"}
}

func (c *exprCompiler) preprocessCoalesce(src string, openParen int, bound []string, depth int, extraKeys map[string]struct{}) (string, int, *GenUiError) {
	args, nextIdx, err := splitCallArgs(src, openParen)
	if err != nil {
		return "", 0, err
	}
	if len(args) < 1 {
		return "", 0, &GenUiError{Code: ErrCodeArityMismatch, Function: "coalesce", Expected: ">=1", ActualN: 0}
	}
	ids := make([]string, len(args))
	for i, argSrc := range args {
		prog, subKeys, gerr := c.compileSub(argSrc, bound, depth+1)
		if gerr != nil {
			return "", 0, gerr
		}
		for k := range subKeys {
			extraKeys[k] = struct{}{}
		}
		id := len(c.subProgs)
		c.subProgs = append(c.subProgs, subProgram{prog: prog})
		ids[i] = strconv.Itoa(id)
	}
	return "__fn___coalesce(" + strings.Join(ids, ", ") + ")", nextIdx, nil
}

func (c *exprCompiler) preprocessHigherOrder(fnName, src string, openParen int, bound []string, depth int, extraKeys map[string]struct{}) (string, int, *GenUiError) {
	args, nextIdx, err := splitCallArgs(src, openParen)
	if err != nil {
		return "", 0, err
	}
	desc := false
	if fnName == "sort_by" && len(args) >= 3 {
		last := strings.TrimSpace(args[len(args)-1])
		if last == "'desc'" || last == `"desc"` {
			desc = true
			args = args[:len(args)-1]
		} else if last == "'asc'" || last == `"asc"` {
			args = args[:len(args)-1]
		}
	}
	if len(args) < 2 || len(args) > 4 {
		return "", 0, &GenUiError{Code: ErrCodeArityMismatch, Function: fnName, Expected: "2..4", ActualN: len(args)}
	}
	listNorm, gerr := c.preprocess(args[0], bound, depth+1, extraKeys)
	if gerr != nil {
		return "", 0, gerr
	}

	var param, indexParam, bodySrc string
	var hasIndex bool
	switch len(args) {
	case 2:
		if p, idx, hIdx, body, ok := splitArrowLambda(args[1]); ok {
			param, indexParam, hasIndex, bodySrc = p, idx, hIdx, body
		} else {
			param, indexParam, hasIndex, bodySrc = "item", "index", true, args[1]
		}
	case 3:
		param = strings.TrimSpace(args[1])
		bodySrc = args[2]
	case 4:
		param = strings.TrimSpace(args[1])
		indexParam = strings.TrimSpace(args[2])
		hasIndex = true
		bodySrc = args[3]
	}

	subBound := append(append([]string(nil), bound...), param)
	if hasIndex {
		subBound = append(subBound, indexParam)
	}
	prog, subKeys, gerr := c.compileSub(bodySrc, subBound, depth+1)
	if gerr != nil {
		return "", 0, gerr
	}
	for k := range subKeys {
		if k != param && (!hasIndex || k != indexParam) {
			extraKeys[k] = struct{}{}
		}
	}
	subID := len(c.subProgs)
	c.subProgs = append(c.subProgs, subProgram{
		param:         param,
		indexParam:    indexParam,
		hasIndexParam: hasIndex,
		prog:          prog,
	})
	if fnName == "sort_by" {
		return fmt.Sprintf("__fn___ho_sort_by((%s), %d, %t)", listNorm, subID, desc), nextIdx, nil
	}
	return fmt.Sprintf("__fn___ho_%s((%s), %d)", fnName, listNorm, subID), nextIdx, nil
}

func splitArrowLambda(raw string) (param, indexParam string, hasIndex bool, body string, ok bool) {
	// Find top-level "=>" outside quotes/parens.
	depth := 0
	for i := 0; i+1 < len(raw); i++ {
		ch := raw[i]
		if ch == '\'' || ch == '"' {
			end, err := scanQuotedEnd(raw, i)
			if err != nil {
				return "", "", false, "", false
			}
			i = end
			continue
		}
		if ch == '(' || ch == '[' || ch == '{' {
			depth++
		} else if ch == ')' || ch == ']' || ch == '}' {
			depth--
		} else if depth == 0 && ch == '=' && raw[i+1] == '>' {
			lhs := strings.TrimSpace(raw[:i])
			rhs := strings.TrimSpace(raw[i+2:])
			if strings.HasPrefix(lhs, "(") && strings.HasSuffix(lhs, ")") {
				inner := strings.TrimSpace(lhs[1 : len(lhs)-1])
				parts := strings.Split(inner, ",")
				if len(parts) == 1 && isValidIdent(strings.TrimSpace(parts[0])) {
					return strings.TrimSpace(parts[0]), "", false, rhs, true
				}
				if len(parts) == 2 && isValidIdent(strings.TrimSpace(parts[0])) && isValidIdent(strings.TrimSpace(parts[1])) {
					return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), true, rhs, true
				}
				return "", "", false, "", false
			}
			if isValidIdent(lhs) {
				return lhs, "", false, rhs, true
			}
			return "", "", false, "", false
		}
	}
	return "", "", false, "", false
}

func isValidIdent(s string) bool {
	if s == "" || !isIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isIdentPart(s[i]) {
			return false
		}
	}
	return true
}
