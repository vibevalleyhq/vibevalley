package motion

import (
	"strconv"
	"strings"
	"unicode"
)

// TranspileTSX rewrites JSX/TSX element syntax inside src into __jsx(...) calls
// while preserving exact newline counts (1:1 line-number parity with the input).
// Non-JSX TypeScript syntax (type annotations, generics, interfaces, arrow functions,
// comments, strings, template literals, and regexes) is preserved verbatim for moejs.CompileTS.
func TranspileTSX(src string) (out string, usedJSX bool) {
	t := &tsxTranspiler{src: src, n: len(src)}
	body := t.scanCode(0, false)
	if !t.usedJSX {
		return src, false
	}
	if !strings.Contains(body, "__jsx") {
		return body, false
	}
	// Prepend virtual runtime helper import on line 1 without adding any newline.
	const preamble = `import { __jsx, __Fragment } from "vv:motion"; `
	if strings.Contains(src, `"vv:motion"`) && strings.Contains(src, "__jsx") {
		return body, true
	}
	return preamble + body, true
}

type tsxTranspiler struct {
	src     string
	n       int
	pos     int
	usedJSX bool
}

// scanCode scans JS/TS code until EOF, or until a matching '}' when stopAtBrace is true.
func (t *tsxTranspiler) scanCode(braceDepth int, stopAtBrace bool) string {
	var sb strings.Builder
	sb.Grow(min(t.n-t.pos+32, 4096))

	// expectExpr tracks whether a `<` at the current position can start a JSX element
	// rather than a comparison operator or TypeScript generic argument list.
	expectExpr := true
	prevIdent := ""

	for t.pos < t.n {
		ch := t.src[t.pos]

		// Line comment
		if ch == '/' && t.pos+1 < t.n && t.src[t.pos+1] == '/' {
			start := t.pos
			t.pos += 2
			for t.pos < t.n && t.src[t.pos] != '\n' {
				t.pos++
			}
			sb.WriteString(t.src[start:t.pos])
			continue
		}
		// Block comment
		if ch == '/' && t.pos+1 < t.n && t.src[t.pos+1] == '*' {
			start := t.pos
			t.pos += 2
			for t.pos+1 < t.n && !(t.src[t.pos] == '*' && t.src[t.pos+1] == '/') {
				t.pos++
			}
			if t.pos+1 < t.n {
				t.pos += 2
			}
			sb.WriteString(t.src[start:t.pos])
			continue
		}
		// Single or double quoted string
		if ch == '\'' || ch == '"' {
			sb.WriteString(t.scanString(ch))
			expectExpr = false
			prevIdent = ""
			continue
		}
		// Template literal (recursively transpile ${ ... } expressions!)
		if ch == '`' {
			sb.WriteString(t.scanTemplate())
			expectExpr = false
			prevIdent = ""
			continue
		}
		// Regex literal when in expression position
		if ch == '/' && expectExpr {
			sb.WriteString(t.scanRegex())
			expectExpr = false
			prevIdent = ""
			continue
		}

		// Brace tracking for JSX {expr} holes
		if ch == '{' {
			braceDepth++
			sb.WriteByte(ch)
			t.pos++
			expectExpr = true
			prevIdent = ""
			continue
		}
		if ch == '}' {
			if stopAtBrace && braceDepth == 0 {
				return sb.String()
			}
			if braceDepth > 0 {
				braceDepth--
			}
			sb.WriteByte(ch)
			t.pos++
			expectExpr = false
			prevIdent = ""
			continue
		}

		// Potential JSX element or fragment
		if ch == '<' && expectExpr && t.looksLikeJSX(prevIdent) {
			t.usedJSX = true
			sb.WriteString(t.parseJSXElement())
			expectExpr = false
			prevIdent = ""
			continue
		}

		// Whitespace: keep expectExpr unchanged
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			sb.WriteByte(ch)
			t.pos++
			continue
		}

		// Identifiers / keywords
		if isIdentStart(ch) {
			start := t.pos
			t.pos++
			for t.pos < t.n && isIdentPart(t.src[t.pos]) {
				t.pos++
			}
			word := t.src[start:t.pos]
			sb.WriteString(word)
			prevIdent = word
			expectExpr = isExprPrefixKeyword(word)
			continue
		}

		// Numbers
		if ch >= '0' && ch <= '9' {
			start := t.pos
			t.pos++
			for t.pos < t.n && (isIdentPart(t.src[t.pos]) || t.src[t.pos] == '.') {
				t.pos++
			}
			sb.WriteString(t.src[start:t.pos])
			expectExpr = false
			prevIdent = ""
			continue
		}

		// Two-char arrow `=>`
		if ch == '=' && t.pos+1 < t.n && t.src[t.pos+1] == '>' {
			sb.WriteString("=>")
			t.pos += 2
			expectExpr = true
			prevIdent = ""
			continue
		}

		// Punctuators
		sb.WriteByte(ch)
		t.pos++
		prevIdent = ""
		switch ch {
		case ')', ']':
			expectExpr = false
		case '(', '[', ',', ':', ';', '?', '=', '!', '&', '|', '+', '-', '*', '%', '^', '~', '<', '>':
			expectExpr = true
		case '.':
			expectExpr = false
		default:
			expectExpr = false
		}
	}
	return sb.String()
}

func (t *tsxTranspiler) scanString(quote byte) string {
	start := t.pos
	t.pos++
	for t.pos < t.n {
		c := t.src[t.pos]
		if c == '\\' && t.pos+1 < t.n {
			t.pos += 2
			continue
		}
		t.pos++
		if c == quote {
			break
		}
	}
	return t.src[start:t.pos]
}

func (t *tsxTranspiler) scanRegex() string {
	start := t.pos
	t.pos++ // skip opening '/'
	inClass := false
	for t.pos < t.n {
		c := t.src[t.pos]
		if c == '\\' && t.pos+1 < t.n {
			t.pos += 2
			continue
		}
		if c == '[' {
			inClass = true
		} else if c == ']' {
			inClass = false
		} else if c == '/' && !inClass {
			t.pos++
			for t.pos < t.n && isIdentPart(t.src[t.pos]) {
				t.pos++
			}
			break
		} else if c == '\n' {
			break
		}
		t.pos++
	}
	return t.src[start:t.pos]
}

func (t *tsxTranspiler) scanTemplate() string {
	var sb strings.Builder
	sb.WriteByte('`')
	t.pos++ // skip '`'
	for t.pos < t.n {
		c := t.src[t.pos]
		if c == '\\' && t.pos+1 < t.n {
			sb.WriteString(t.src[t.pos : t.pos+2])
			t.pos += 2
			continue
		}
		if c == '`' {
			sb.WriteByte('`')
			t.pos++
			break
		}
		if c == '$' && t.pos+1 < t.n && t.src[t.pos+1] == '{' {
			sb.WriteString("${")
			t.pos += 2
			sb.WriteString(t.scanCode(0, true))
			if t.pos < t.n && t.src[t.pos] == '}' {
				sb.WriteByte('}')
				t.pos++
			}
			continue
		}
		sb.WriteByte(c)
		t.pos++
	}
	return sb.String()
}

// looksLikeJSX checks whether `<` at t.pos starts a JSX element/fragment rather than a TS generic.
func (t *tsxTranspiler) looksLikeJSX(prevIdent string) bool {
	if prevIdent == "type" || prevIdent == "interface" || prevIdent == "extends" || prevIdent == "implements" || prevIdent == "as" {
		return false
	}
	if t.pos+1 >= t.n {
		return false
	}
	next := t.src[t.pos+1]
	// Fragment `<>`
	if next == '>' {
		return true
	}
	if !isIdentStart(next) {
		return false
	}
	// Scan tag name (`Foo` or `Foo.Bar`)
	i := t.pos + 1
	for i < t.n && (isIdentPart(t.src[i]) || t.src[i] == '.' || t.src[i] == '-') {
		i++
	}
	if i >= t.n {
		return false
	}
	// Reject TS generic arrow `<T,>(...)` or `<T extends ...>`
	j := i
	for j < t.n && (t.src[j] == ' ' || t.src[j] == '\t') {
		j++
	}
	if j < t.n && t.src[j] == ',' {
		return false
	}
	if strings.HasPrefix(t.src[j:], "extends") && (j+7 >= t.n || !isIdentPart(t.src[j+7])) {
		return false
	}
	// After tag name must come whitespace, `/`, or `>`.
	c := t.src[i]
	if c == '>' {
		// Disambiguate `<T>(x) =>` vs `<Rect>...</Rect>`: if immediately followed by `(` without closing tag, it's TS generic.
		after := i + 1
		for after < t.n && (t.src[after] == ' ' || t.src[after] == '\t') {
			after++
		}
		if after < t.n && t.src[after] == '(' && !strings.Contains(t.src[after:min(t.n, after+200)], "</") {
			return false
		}
		return true
	}
	return c == '/' || c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func (t *tsxTranspiler) parseJSXElement() string {
	// Skip '<'
	t.pos++
	// Fragment `<>...</>`
	if t.pos < t.n && t.src[t.pos] == '>' {
		t.pos++
		children := t.parseJSXChildren("")
		var sb strings.Builder
		sb.WriteString("__jsx(__Fragment, null")
		for _, ch := range children {
			sb.WriteString(", ")
			sb.WriteString(ch)
		}
		sb.WriteByte(')')
		return sb.String()
	}

	tagStart := t.pos
	for t.pos < t.n && (isIdentPart(t.src[t.pos]) || t.src[t.pos] == '.' || t.src[t.pos] == '-') {
		t.pos++
	}
	tagName := t.src[tagStart:t.pos]

	tagExpr := tagName
	if len(tagName) > 0 && unicode.IsLower(rune(tagName[0])) && !strings.Contains(tagName, ".") {
		tagExpr = strconv.Quote(tagName)
	}

	propsExpr, selfClosing := t.parseJSXProps()
	var children []string
	if !selfClosing {
		children = t.parseJSXChildren(tagName)
	}

	var sb strings.Builder
	sb.WriteString("__jsx(")
	sb.WriteString(tagExpr)
	sb.WriteString(", ")
	sb.WriteString(propsExpr)
	for _, ch := range children {
		sb.WriteString(", ")
		sb.WriteString(ch)
	}
	sb.WriteByte(')')
	return sb.String()
}

func (t *tsxTranspiler) parseJSXProps() (propsExpr string, selfClosing bool) {
	type propSeg struct {
		isSpread bool
		text     string
	}
	var segs []propSeg
	var curKV []string
	flushKV := func() {
		if len(curKV) > 0 {
			segs = append(segs, propSeg{text: "{" + strings.Join(curKV, ", ") + "}"})
			curKV = nil
		}
	}

	var trailingNewlines strings.Builder
	for t.pos < t.n {
		// Preserve newlines inside opening tags to keep 1:1 line numbering!
		for t.pos < t.n {
			c := t.src[t.pos]
			if c == ' ' || c == '\t' || c == '\r' {
				t.pos++
			} else if c == '\n' {
				trailingNewlines.WriteByte('\n')
				t.pos++
			} else {
				break
			}
		}
		if t.pos >= t.n {
			break
		}
		if t.src[t.pos] == '/' && t.pos+1 < t.n && t.src[t.pos+1] == '/' {
			t.pos += 2
			for t.pos < t.n && t.src[t.pos] != '\n' {
				t.pos++
			}
			continue
		}
		if t.src[t.pos] == '/' && t.pos+1 < t.n && t.src[t.pos+1] == '*' {
			t.pos += 2
			for t.pos+1 < t.n && !(t.src[t.pos] == '*' && t.src[t.pos+1] == '/') {
				if t.src[t.pos] == '\n' {
					trailingNewlines.WriteByte('\n')
				}
				t.pos++
			}
			if t.pos+1 < t.n {
				t.pos += 2
			}
			continue
		}
		if t.src[t.pos] == '/' && t.pos+1 < t.n && t.src[t.pos+1] == '>' {
			t.pos += 2
			selfClosing = true
			break
		}
		if t.src[t.pos] == '>' {
			t.pos++
			break
		}
		// Spread attribute `{...expr}`
		if t.src[t.pos] == '{' {
			nl := trailingNewlines.String()
			trailingNewlines.Reset()
			t.pos++
			expr := strings.TrimSpace(t.scanCode(0, true))
			if t.pos < t.n && t.src[t.pos] == '}' {
				t.pos++
			}
			expr = strings.TrimPrefix(expr, "...")
			flushKV()
			segs = append(segs, propSeg{isSpread: true, text: nl + "(" + expr + ")"})
			continue
		}
		// Attribute name
		nl := trailingNewlines.String()
		trailingNewlines.Reset()
		nameStart := t.pos
		for t.pos < t.n && (isIdentPart(t.src[t.pos]) || t.src[t.pos] == '-' || t.src[t.pos] == ':') {
			t.pos++
		}
		attrName := t.src[nameStart:t.pos]
		if attrName == "" {
			t.pos++
			continue
		}
		keyExpr := attrName
		if strings.ContainsAny(attrName, "-:") {
			keyExpr = strconv.Quote(attrName)
		}
		// Skip horizontal whitespace before '='
		for t.pos < t.n && (t.src[t.pos] == ' ' || t.src[t.pos] == '\t') {
			t.pos++
		}
		if t.pos >= t.n || t.src[t.pos] != '=' {
			curKV = append(curKV, nl+keyExpr+": true")
			continue
		}
		t.pos++ // skip '='
		for t.pos < t.n && (t.src[t.pos] == ' ' || t.src[t.pos] == '\t') {
			t.pos++
		}
		if t.pos >= t.n {
			break
		}
		var valExpr string
		switch t.src[t.pos] {
		case '"', '\'':
			valExpr = t.scanString(t.src[t.pos])
		case '{':
			t.pos++
			valExpr = t.scanCode(0, true)
			if t.pos < t.n && t.src[t.pos] == '}' {
				t.pos++
			}
		default:
			valExpr = "true"
		}
		curKV = append(curKV, nl+keyExpr+": "+valExpr)
	}
	flushKV()

	nlTail := trailingNewlines.String()
	switch len(segs) {
	case 0:
		return "null" + nlTail, selfClosing
	case 1:
		if segs[0].isSpread {
			return "Object.assign({}, " + segs[0].text + ")" + nlTail, selfClosing
		}
		return segs[0].text + nlTail, selfClosing
	default:
		parts := make([]string, 0, len(segs)+1)
		parts = append(parts, "{}")
		for _, s := range segs {
			parts = append(parts, s.text)
		}
		return "Object.assign(" + strings.Join(parts, ", ") + ")" + nlTail, selfClosing
	}
}

func (t *tsxTranspiler) parseJSXChildren(closingTag string) []string {
	var children []string
	var pendingNL strings.Builder

	for t.pos < t.n {
		// Closing tag `</Tag>` or `</>`
		if t.src[t.pos] == '<' && t.pos+1 < t.n && t.src[t.pos+1] == '/' {
			t.pos += 2
			for t.pos < t.n && t.src[t.pos] != '>' {
				if t.src[t.pos] == '\n' {
					pendingNL.WriteByte('\n')
				}
				t.pos++
			}
			if t.pos < t.n && t.src[t.pos] == '>' {
				t.pos++
			}
			if pendingNL.Len() > 0 && len(children) > 0 {
				children[len(children)-1] += pendingNL.String()
			}
			return children
		}
		// Nested JSX element
		if t.src[t.pos] == '<' {
			el := pendingNL.String() + t.parseJSXElement()
			pendingNL.Reset()
			children = append(children, el)
			continue
		}
		// Expression container `{expr}`
		if t.src[t.pos] == '{' {
			t.pos++
			expr := t.scanCode(0, true)
			if t.pos < t.n && t.src[t.pos] == '}' {
				t.pos++
			}
			trimmed := strings.TrimSpace(expr)
			if trimmed == "" || isCommentOnly(trimmed) {
				// Keep newlines from empty/comment-only `{/* comment */}` blocks!
				for i := range len(expr) {
					if expr[i] == '\n' {
						pendingNL.WriteByte('\n')
					}
				}
				continue
			}
			children = append(children, pendingNL.String()+"("+expr+")")
			pendingNL.Reset()
			continue
		}
		// Raw JSX text until next '<' or '{'
		textStart := t.pos
		for t.pos < t.n && t.src[t.pos] != '<' && t.src[t.pos] != '{' {
			t.pos++
		}
		raw := t.src[textStart:t.pos]
		nlCount := strings.Count(raw, "\n")
		cleaned := cleanJSXText(raw)
		if cleaned == "" {
			for range nlCount {
				pendingNL.WriteByte('\n')
			}
			continue
		}
		children = append(children, pendingNL.String()+strconv.Quote(cleaned)+strings.Repeat("\n", nlCount))
		pendingNL.Reset()
	}
	return children
}

func cleanJSXText(raw string) string {
	lines := strings.Split(raw, "\n")
	var out []string
	for i, line := range lines {
		l := line
		if i > 0 {
			l = strings.TrimLeft(l, " \t\r")
		}
		if i < len(lines)-1 {
			l = strings.TrimRight(l, " \t\r")
		}
		if l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, " ")
}

func isCommentOnly(s string) bool {
	return strings.HasPrefix(s, "/*") && strings.HasSuffix(s, "*/") && strings.Index(s, "*/") == len(s)-2
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

func isExprPrefixKeyword(w string) bool {
	switch w {
	case "return", "yield", "await", "throw", "case", "default", "typeof", "void", "delete", "in", "instanceof", "of", "else", "do", "new", "export":
		return true
	default:
		return false
	}
}
