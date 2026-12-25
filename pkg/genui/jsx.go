package genui

import (
	"strconv"
	"strings"
	"unicode"
)

type tsxTranspiler struct {
	src     string
	n       int
	pos     int
	usedJSX bool
}

func (t *tsxTranspiler) scanCode(braceDepth int, stopAtBrace bool) string {
	var sb strings.Builder
	sb.Grow(min(t.n-t.pos+32, 4096))
	expectExpr := true
	prevIdent := ""

	for t.pos < t.n {
		ch := t.src[t.pos]
		if t.consumeComment(&sb) || t.consumeStringOrRegex(&sb, ch, &expectExpr, &prevIdent) {
			continue
		}
		if ch == '{' {
			braceDepth++
			sb.WriteByte(ch)
			t.pos++
			expectExpr, prevIdent = true, ""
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
			expectExpr, prevIdent = false, ""
			continue
		}
		if ch == '<' && expectExpr && t.looksLikeJSX(prevIdent) {
			t.usedJSX = true
			sb.WriteString(t.parseJSXElement())
			expectExpr, prevIdent = false, ""
			continue
		}
		t.consumePlainTSToken(&sb, ch, &expectExpr, &prevIdent)
	}
	return sb.String()
}

func (t *tsxTranspiler) consumeStringOrRegex(sb *strings.Builder, ch byte, expectExpr *bool, prevIdent *string) bool {
	if ch == '\'' || ch == '"' {
		sb.WriteString(t.scanString(ch))
		*expectExpr, *prevIdent = false, ""
		return true
	}
	if ch == '`' {
		sb.WriteString(t.scanTemplate())
		*expectExpr, *prevIdent = false, ""
		return true
	}
	if ch == '/' && *expectExpr {
		sb.WriteString(t.scanRegex())
		*expectExpr, *prevIdent = false, ""
		return true
	}
	return false
}

func (t *tsxTranspiler) consumePlainTSToken(sb *strings.Builder, ch byte, expectExpr *bool, prevIdent *string) {
	if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
		sb.WriteByte(ch)
		t.pos++
		return
	}
	if isJSXIdentStart(ch) {
		word := t.scanIdent()
		sb.WriteString(word)
		*prevIdent = word
		*expectExpr = isJSXExprPrefixKeyword(word)
		return
	}
	if ch >= '0' && ch <= '9' {
		sb.WriteString(t.scanNumber())
		*expectExpr, *prevIdent = false, ""
		return
	}
	if ch == '=' && t.pos+1 < t.n && t.src[t.pos+1] == '>' {
		sb.WriteString("=>")
		t.pos += 2
		*expectExpr, *prevIdent = true, ""
		return
	}
	sb.WriteByte(ch)
	t.pos++
	*prevIdent = ""
	*expectExpr = isJSXExprAfterPunct(ch)
}

func (t *tsxTranspiler) consumeComment(sb *strings.Builder) bool {
	if t.pos+1 >= t.n || t.src[t.pos] != '/' {
		return false
	}
	next := t.src[t.pos+1]
	if next == '/' {
		start := t.pos
		t.pos += 2
		for t.pos < t.n && t.src[t.pos] != '\n' {
			t.pos++
		}
		sb.WriteString(t.src[start:t.pos])
		return true
	}
	if next == '*' {
		start := t.pos
		t.pos += 2
		for t.pos+1 < t.n && !(t.src[t.pos] == '*' && t.src[t.pos+1] == '/') {
			t.pos++
		}
		if t.pos+1 < t.n {
			t.pos += 2
		}
		sb.WriteString(t.src[start:t.pos])
		return true
	}
	return false
}

func (t *tsxTranspiler) scanIdent() string {
	start := t.pos
	t.pos++
	for t.pos < t.n && isJSXIdentPart(t.src[t.pos]) {
		t.pos++
	}
	return t.src[start:t.pos]
}

func (t *tsxTranspiler) scanNumber() string {
	start := t.pos
	t.pos++
	for t.pos < t.n && (isJSXIdentPart(t.src[t.pos]) || t.src[t.pos] == '.') {
		t.pos++
	}
	return t.src[start:t.pos]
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
	t.pos++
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
			for t.pos < t.n && isJSXIdentPart(t.src[t.pos]) {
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
	t.pos++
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

func (t *tsxTranspiler) looksLikeJSX(prevIdent string) bool {
	return looksLikeTSXTagAt(t.src, t.pos, prevIdent)
}

func looksLikeTSXTagAt(src string, pos int, prevIdent string) bool {
	if isTSXTypeKeyword(prevIdent) || pos+1 >= len(src) {
		return false
	}
	next := src[pos+1]
	if next == '>' {
		return true
	}
	if !isJSXIdentStart(next) {
		return false
	}
	i := scanTSXTagNameEnd(src, pos+1)
	if i >= len(src) || isTSGenericHeaderAt(src, i) {
		return false
	}
	c := src[i]
	if c == '>' {
		return !isTSGenericArrowAfterGT(src, i+1)
	}
	return c == '/' || c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func isTSXTypeKeyword(word string) bool {
	switch word {
	case "type", "interface", "extends", "implements", "as":
		return true
	default:
		return false
	}
}

func scanTSXTagNameEnd(src string, start int) int {
	i := start
	for i < len(src) && (isJSXIdentPart(src[i]) || src[i] == '.' || src[i] == '-') {
		i++
	}
	return i
}

func isTSGenericHeaderAt(src string, i int) bool {
	j := i
	for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	if j < len(src) && src[j] == ',' {
		return true
	}
	return strings.HasPrefix(src[j:], "extends") && (j+7 >= len(src) || !isJSXIdentPart(src[j+7]))
}

func isTSGenericArrowAfterGT(src string, start int) bool {
	after := start
	for after < len(src) && (src[after] == ' ' || src[after] == '\t') {
		after++
	}
	return after < len(src) && src[after] == '(' && !strings.Contains(src[after:min(len(src), after+200)], "</")
}

func (t *tsxTranspiler) parseJSXElement() string {
	t.pos++ // skip '<'
	if t.pos < t.n && t.src[t.pos] == '>' {
		t.pos++
		children := t.parseJSXChildren()
		return formatJSXCall("__Fragment", "null", children)
	}
	tagStart := t.pos
	for t.pos < t.n && (isJSXIdentPart(t.src[t.pos]) || t.src[t.pos] == '.' || t.src[t.pos] == '-') {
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
		children = t.parseJSXChildren()
	}
	return formatJSXCall(tagExpr, propsExpr, children)
}

func formatJSXCall(tagExpr, propsExpr string, children []string) string {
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

type jsxPropSeg struct {
	isSpread bool
	text     string
}

func (t *tsxTranspiler) parseJSXProps() (string, bool) {
	var segs []jsxPropSeg
	var curKV []string
	flushKV := func() {
		if len(curKV) > 0 {
			segs = append(segs, jsxPropSeg{text: "{" + strings.Join(curKV, ", ") + "}"})
			curKV = nil
		}
	}
	var nlBuf strings.Builder
	selfClosing := false

	for t.pos < t.n {
		t.skipPropWhitespace(&nlBuf)
		if t.pos >= t.n {
			break
		}
		if t.skipPropComment(&nlBuf) {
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
		if t.src[t.pos] == '{' {
			nl := nlBuf.String()
			nlBuf.Reset()
			t.pos++
			expr := strings.TrimSpace(t.scanCode(0, true))
			if t.pos < t.n && t.src[t.pos] == '}' {
				t.pos++
			}
			expr = strings.TrimPrefix(expr, "...")
			flushKV()
			segs = append(segs, jsxPropSeg{isSpread: true, text: nl + "(" + expr + ")"})
			continue
		}
		nl := nlBuf.String()
		nlBuf.Reset()
		if kv, ok := t.parseSingleProp(nl); ok {
			curKV = append(curKV, kv)
		}
	}
	flushKV()
	return assembleJSXProps(segs, nlBuf.String()), selfClosing
}

func (t *tsxTranspiler) skipPropWhitespace(nlBuf *strings.Builder) {
	for t.pos < t.n {
		c := t.src[t.pos]
		if c == ' ' || c == '\t' || c == '\r' {
			t.pos++
		} else if c == '\n' {
			nlBuf.WriteByte('\n')
			t.pos++
		} else {
			break
		}
	}
}

func (t *tsxTranspiler) skipPropComment(nlBuf *strings.Builder) bool {
	if t.pos+1 >= t.n || t.src[t.pos] != '/' {
		return false
	}
	if t.src[t.pos+1] == '/' {
		t.pos += 2
		for t.pos < t.n && t.src[t.pos] != '\n' {
			t.pos++
		}
		return true
	}
	if t.src[t.pos+1] == '*' {
		t.pos += 2
		for t.pos+1 < t.n && !(t.src[t.pos] == '*' && t.src[t.pos+1] == '/') {
			if t.src[t.pos] == '\n' {
				nlBuf.WriteByte('\n')
			}
			t.pos++
		}
		if t.pos+1 < t.n {
			t.pos += 2
		}
		return true
	}
	return false
}

func (t *tsxTranspiler) parseSingleProp(nl string) (string, bool) {
	nameStart := t.pos
	for t.pos < t.n && (isJSXIdentPart(t.src[t.pos]) || t.src[t.pos] == '-' || t.src[t.pos] == ':') {
		t.pos++
	}
	attrName := t.src[nameStart:t.pos]
	if attrName == "" {
		t.pos++
		return "", false
	}
	keyExpr := attrName
	if strings.ContainsAny(attrName, "-:") {
		keyExpr = strconv.Quote(attrName)
	}
	for t.pos < t.n && (t.src[t.pos] == ' ' || t.src[t.pos] == '\t') {
		t.pos++
	}
	if t.pos >= t.n || t.src[t.pos] != '=' {
		return nl + keyExpr + ": true", true
	}
	t.pos++ // skip '='
	for t.pos < t.n && (t.src[t.pos] == ' ' || t.src[t.pos] == '\t') {
		t.pos++
	}
	if t.pos >= t.n {
		return nl + keyExpr + ": true", true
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
	return nl + keyExpr + ": " + valExpr, true
}

func assembleJSXProps(segs []jsxPropSeg, nlTail string) string {
	switch len(segs) {
	case 0:
		return "null" + nlTail
	case 1:
		if segs[0].isSpread {
			return "{ ..." + segs[0].text + " }" + nlTail
		}
		return segs[0].text + nlTail
	default:
		parts := make([]string, 0, len(segs))
		for _, s := range segs {
			if s.isSpread {
				parts = append(parts, "..."+s.text)
			} else {
				inner := strings.TrimSpace(s.text)
				inner = strings.TrimPrefix(inner, "{")
				inner = strings.TrimSuffix(inner, "}")
				parts = append(parts, inner)
			}
		}
		return "{ " + strings.Join(parts, ", ") + " }" + nlTail
	}
}

func (t *tsxTranspiler) parseJSXChildren() []string {
	var children []string
	var pendingNL strings.Builder

	for t.pos < t.n {
		if t.src[t.pos] == '<' && t.pos+1 < t.n && t.src[t.pos+1] == '/' {
			t.consumeClosingTag(&pendingNL)
			if pendingNL.Len() > 0 && len(children) > 0 {
				children[len(children)-1] += pendingNL.String()
			}
			return children
		}
		if t.src[t.pos] == '<' {
			el := pendingNL.String() + t.parseJSXElement()
			pendingNL.Reset()
			children = append(children, el)
			continue
		}
		if t.src[t.pos] == '{' {
			t.pos++
			expr := t.scanCode(0, true)
			if t.pos < t.n && t.src[t.pos] == '}' {
				t.pos++
			}
			trimmed := strings.TrimSpace(expr)
			if trimmed == "" || isJSXCommentOnly(trimmed) {
				pendingNL.WriteString(strings.Repeat("\n", strings.Count(expr, "\n")))
				continue
			}
			children = append(children, pendingNL.String()+"("+expr+")")
			pendingNL.Reset()
			continue
		}
		raw := t.scanRawJSXText()
		nlCount := strings.Count(raw, "\n")
		cleaned := cleanJSXChildText(raw)
		if cleaned == "" {
			pendingNL.WriteString(strings.Repeat("\n", nlCount))
			continue
		}
		children = append(children, pendingNL.String()+strconv.Quote(cleaned)+strings.Repeat("\n", nlCount))
		pendingNL.Reset()
	}
	return children
}

func (t *tsxTranspiler) consumeClosingTag(pendingNL *strings.Builder) {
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
}

func (t *tsxTranspiler) scanRawJSXText() string {
	start := t.pos
	for t.pos < t.n && t.src[t.pos] != '<' && t.src[t.pos] != '{' {
		t.pos++
	}
	return t.src[start:t.pos]
}

func cleanJSXChildText(raw string) string {
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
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

func isJSXCommentOnly(s string) bool {
	return strings.HasPrefix(s, "/*") && strings.HasSuffix(s, "*/") && strings.Index(s, "*/") == len(s)-2
}

func isJSXIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
}

func isJSXIdentPart(c byte) bool {
	return isJSXIdentStart(c) || (c >= '0' && c <= '9')
}

func isJSXExprPrefixKeyword(w string) bool {
	switch w {
	case "return", "yield", "await", "throw", "case", "default", "typeof", "void", "delete", "in", "instanceof", "of", "else", "do", "new", "export":
		return true
	default:
		return false
	}
}

func isJSXExprAfterPunct(ch byte) bool {
	switch ch {
	case '(', '[', ',', ':', ';', '?', '=', '!', '&', '|', '+', '-', '*', '%', '^', '~', '<', '>':
		return true
	default:
		return false
	}
}
