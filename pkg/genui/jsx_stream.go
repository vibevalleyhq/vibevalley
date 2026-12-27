package genui

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/MoeForge/moejs"
)

type streamFrameKind uint8

const (
	frameJSParen   streamFrameKind = iota + 1 // '(' -> ')'
	frameJSBracket                            // '[' -> ']'
	frameJSBrace                              // '{' -> '}'
	frameJSXExpr                              // JSX '{' -> '}'
	frameJSXTag                               // '<Tag>' -> '</Tag>'
)

type streamFrame struct {
	kind streamFrameKind
	tag  string
}

type streamCheckpoint struct {
	offset int
	stack  []streamFrame
}

func compileLinkedTSXModule(src string) (*moejs.Module, error) {
	if badSpec := findDisallowedImport(src); badSpec != "" {
		return nil, &securityImportError{spec: badSpec}
	}
	body, usedJSX := TranspileTSX(src)
	preamble := ""
	if usedJSX && !strings.Contains(src, "__jsx") {
		preamble = `import { __jsx, __Fragment } from "vv:ui"; `
	}

	// 1. Canonical modern TSX ES module (`export default function ...` or `export function App()`).
	entryMod, err := moejs.CompileTS("ui.tsx", preamble+body)
	if err == nil && moduleHasRenderExport(entryMod) {
		return linkUIModule(entryMod)
	}

	// 2. Concise MDX-style body (`import ...; const ...; return <Card>...</Card>;` or bare `<Card/>`).
	if wrapped, ok := wrapConciseTSXBody(preamble, body); ok {
		if wMod, wErr := moejs.CompileTS("ui.tsx", wrapped); wErr == nil {
			return linkUIModule(wMod)
		}
	}

	if err != nil {
		return nil, err
	}
	return nil, &outputFaultError{msg: "ui module must export default a TSX component function or return a JSX element"}
}

func moduleHasRenderExport(mod *moejs.Module) bool {
	if mod == nil {
		return false
	}
	for _, name := range mod.Exports() {
		switch name {
		case "default", "App", "View", "Widget", "render":
			return true
		}
	}
	return false
}

func wrapConciseTSXBody(preamble, body string) (string, bool) {
	imports, rest := splitLeadingImports(body)
	trimmed := strings.TrimSpace(rest)
	if trimmed == "" {
		return "", false
	}
	header := preamble
	if imports != "" {
		header += imports + "\n"
	}
	if strings.HasPrefix(trimmed, "__jsx(") {
		return header + "export default function __AutoUI() { return (\n" + rest + "\n); }\n", true
	}
	return header + "export default function __AutoUI() {\n" + rest + "\n}\n", true
}

func splitLeadingImports(body string) (string, string) {
	lines := strings.Split(body, "\n")
	idx := 0
	var impLines []string
	for idx < len(lines) {
		trimmed := strings.TrimSpace(lines[idx])
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			idx++
			continue
		}
		if strings.HasPrefix(trimmed, "import ") {
			impLines = append(impLines, lines[idx])
			idx++
			continue
		}
		break
	}
	if len(impLines) == 0 {
		return "", body
	}
	return strings.Join(impLines, "\n"), strings.Join(lines[idx:], "\n")
}

func findDisallowedImport(src string) string {
	for line := range strings.SplitSeq(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "import ") && !strings.HasPrefix(trimmed, "import\"") && !strings.HasPrefix(trimmed, "import'") {
			continue
		}
		var specPart string
		if _, afterFrom, hasFrom := strings.Cut(trimmed, " from "); hasFrom {
			specPart = strings.TrimSpace(afterFrom)
		} else {
			specPart = strings.TrimSpace(strings.TrimPrefix(trimmed, "import"))
		}
		if len(specPart) >= 2 && (specPart[0] == '"' || specPart[0] == '\'') {
			q := specPart[0]
			if end := strings.IndexByte(specPart[1:], q); end >= 0 {
				spec := specPart[1 : 1+end]
				if spec != "vv:ui" {
					return spec
				}
			}
		}
	}
	return ""
}

func healStreamingTSXImpl(src string) (*moejs.Module, bool) {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return nil, false
	}
	mod, err := compileLinkedTSXModule(trimmed)
	if err == nil {
		return mod, true
	}
	if _, isSec := errors.AsType[*securityImportError](err); isSec {
		return nil, false
	}

	checkpoints := collectJSXCheckpoints(src)
	if len(checkpoints) == 0 {
		return nil, false
	}

	const maxRollbackCandidates = 28
	tried := 0
	for _, cp := range slices.Backward(checkpoints) {
		if tried >= maxRollbackCandidates {
			break
		}
		tried++
		healed := src[:cp.offset] + buildClosingSuffix(cp.stack)
		if healedMod, hErr := compileLinkedTSXModule(healed); hErr == nil {
			return healedMod, true
		}
	}
	return nil, false
}

func buildClosingSuffix(stack []streamFrame) string {
	if len(stack) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, f := range slices.Backward(stack) {
		switch f.kind {
		case frameJSParen:
			sb.WriteByte(')')
		case frameJSBracket:
			sb.WriteByte(']')
		case frameJSBrace, frameJSXExpr:
			sb.WriteByte('}')
		case frameJSXTag:
			if f.tag == "" {
				sb.WriteString("</>")
			} else {
				sb.WriteString("</")
				sb.WriteString(f.tag)
				sb.WriteByte('>')
			}
		}
	}
	return sb.String()
}

type streamScanner struct {
	src         string
	n           int
	pos         int
	stack       []streamFrame
	checkpoints []streamCheckpoint
	seenJSX     bool
}

func collectJSXCheckpoints(src string) []streamCheckpoint {
	sc := &streamScanner{
		src:   src,
		n:     len(src),
		stack: make([]streamFrame, 0, 16),
	}
	sc.scanTS(false)
	return sc.checkpoints
}

func (s *streamScanner) recordCheckpoint() {
	if !s.seenJSX {
		return
	}
	s.checkpoints = append(s.checkpoints, streamCheckpoint{
		offset: s.pos,
		stack:  slices.Clone(s.stack),
	})
}

func (s *streamScanner) topIsJSXTag() bool {
	return len(s.stack) > 0 && s.stack[len(s.stack)-1].kind == frameJSXTag
}

func (s *streamScanner) popMatching(want streamFrameKind) {
	if len(s.stack) > 0 && s.stack[len(s.stack)-1].kind == want {
		s.stack = s.stack[:len(s.stack)-1]
	}
}

func (s *streamScanner) scanTS(stopAtJSXExprClose bool) {
	expectExpr := true
	prevIdent := ""

	for s.pos < s.n {
		ch := s.src[s.pos]
		if s.skipComment() {
			continue
		}
		if ch == '\'' || ch == '"' {
			if !s.skipQuoted(ch) {
				return
			}
			expectExpr, prevIdent = false, ""
			continue
		}
		if ch == '`' {
			if !s.skipTemplate() {
				return
			}
			expectExpr, prevIdent = false, ""
			continue
		}
		if ch == '/' && expectExpr {
			s.skipRegex()
			expectExpr, prevIdent = false, ""
			continue
		}
		if ch == '<' && expectExpr && looksLikeTSXTagAt(s.src, s.pos, prevIdent) {
			if !s.scanJSXElement() {
				return
			}
			expectExpr, prevIdent = false, ""
			continue
		}
		if stopAtJSXExprClose && ch == '}' && len(s.stack) > 0 && s.stack[len(s.stack)-1].kind == frameJSXExpr {
			s.stack = s.stack[:len(s.stack)-1]
			s.pos++
			return
		}
		s.advanceTSToken(ch, &expectExpr, &prevIdent)
	}
}

func (s *streamScanner) advanceTSToken(ch byte, expectExpr *bool, prevIdent *string) {
	switch ch {
	case '(':
		s.stack = append(s.stack, streamFrame{kind: frameJSParen})
		s.pos++
		*expectExpr, *prevIdent = true, ""
	case ')':
		s.popMatching(frameJSParen)
		s.pos++
		*expectExpr, *prevIdent = false, ""
	case '[':
		s.stack = append(s.stack, streamFrame{kind: frameJSBracket})
		s.pos++
		*expectExpr, *prevIdent = true, ""
	case ']':
		s.popMatching(frameJSBracket)
		s.pos++
		*expectExpr, *prevIdent = false, ""
	case '{':
		s.stack = append(s.stack, streamFrame{kind: frameJSBrace})
		s.pos++
		*expectExpr, *prevIdent = true, ""
	case '}':
		s.popMatching(frameJSBrace)
		s.pos++
		*expectExpr, *prevIdent = false, ""
	case ' ', '\t', '\r', '\n':
		s.pos++
	default:
		s.advanceIdentOrPunct(ch, expectExpr, prevIdent)
	}
}

func (s *streamScanner) advanceIdentOrPunct(ch byte, expectExpr *bool, prevIdent *string) {
	if isJSXIdentStart(ch) {
		start := s.pos
		s.pos++
		for s.pos < s.n && isJSXIdentPart(s.src[s.pos]) {
			s.pos++
		}
		word := s.src[start:s.pos]
		*prevIdent = word
		*expectExpr = isJSXExprPrefixKeyword(word)
		return
	}
	if ch >= '0' && ch <= '9' {
		s.pos++
		for s.pos < s.n && (isJSXIdentPart(s.src[s.pos]) || s.src[s.pos] == '.') {
			s.pos++
		}
		*expectExpr, *prevIdent = false, ""
		return
	}
	if ch == '=' && s.pos+1 < s.n && s.src[s.pos+1] == '>' {
		s.pos += 2
		*expectExpr, *prevIdent = true, ""
		return
	}
	s.pos++
	*prevIdent = ""
	*expectExpr = isJSXExprAfterPunct(ch)
}

func (s *streamScanner) scanJSXElement() bool {
	s.pos++ // skip '<'
	if s.pos >= s.n {
		return false
	}
	if s.src[s.pos] == '>' {
		s.pos++
		s.seenJSX = true
		s.stack = append(s.stack, streamFrame{kind: frameJSXTag, tag: ""})
		s.recordCheckpoint()
		return s.scanJSXChildren()
	}
	tagStart := s.pos
	for s.pos < s.n && (isJSXIdentPart(s.src[s.pos]) || s.src[s.pos] == '.' || s.src[s.pos] == '-') {
		s.pos++
	}
	tagName := s.src[tagStart:s.pos]
	selfClosing, complete := s.scanJSXOpenProps()
	if !complete {
		return false
	}
	s.seenJSX = true
	if selfClosing {
		s.recordCheckpoint()
		return true
	}
	s.stack = append(s.stack, streamFrame{kind: frameJSXTag, tag: tagName})
	s.recordCheckpoint()
	return s.scanJSXChildren()
}

func (s *streamScanner) scanJSXOpenProps() (selfClosing bool, complete bool) {
	for s.pos < s.n {
		for s.pos < s.n && (s.src[s.pos] == ' ' || s.src[s.pos] == '\t' || s.src[s.pos] == '\r' || s.src[s.pos] == '\n') {
			s.pos++
		}
		if s.pos >= s.n {
			return false, false
		}
		if s.skipComment() {
			continue
		}
		if s.src[s.pos] == '/' && s.pos+1 < s.n && s.src[s.pos+1] == '>' {
			s.pos += 2
			return true, true
		}
		if s.src[s.pos] == '>' {
			s.pos++
			return false, true
		}
		if s.src[s.pos] == '{' {
			s.pos++
			depth := len(s.stack)
			s.stack = append(s.stack, streamFrame{kind: frameJSXExpr})
			s.scanTS(true)
			if len(s.stack) != depth {
				return false, false
			}
			continue
		}
		if !s.scanSingleJSXProp() {
			return false, false
		}
	}
	return false, false
}

func (s *streamScanner) scanSingleJSXProp() bool {
	start := s.pos
	for s.pos < s.n && (isJSXIdentPart(s.src[s.pos]) || s.src[s.pos] == '-' || s.src[s.pos] == ':') {
		s.pos++
	}
	if s.pos == start {
		return false
	}
	for s.pos < s.n && (s.src[s.pos] == ' ' || s.src[s.pos] == '\t') {
		s.pos++
	}
	if s.pos >= s.n {
		return false
	}
	if s.src[s.pos] != '=' {
		return true
	}
	s.pos++ // skip '='
	for s.pos < s.n && (s.src[s.pos] == ' ' || s.src[s.pos] == '\t') {
		s.pos++
	}
	if s.pos >= s.n {
		return false
	}
	switch s.src[s.pos] {
	case '"', '\'':
		return s.skipQuoted(s.src[s.pos])
	case '{':
		s.pos++
		depth := len(s.stack)
		s.stack = append(s.stack, streamFrame{kind: frameJSXExpr})
		s.scanTS(true)
		return len(s.stack) == depth
	default:
		return false
	}
}

func (s *streamScanner) scanJSXChildren() bool {
	for s.pos < s.n {
		if s.src[s.pos] == '<' {
			if s.pos+1 >= s.n {
				return false
			}
			if s.src[s.pos+1] == '/' {
				s.pos += 2
				for s.pos < s.n && s.src[s.pos] != '>' {
					s.pos++
				}
				if s.pos >= s.n {
					return false
				}
				s.pos++
				if s.topIsJSXTag() {
					s.stack = s.stack[:len(s.stack)-1]
				}
				s.recordCheckpoint()
				return true
			}
			if !s.scanJSXElement() {
				return false
			}
			continue
		}
		if s.src[s.pos] == '{' {
			s.pos++
			depth := len(s.stack)
			s.stack = append(s.stack, streamFrame{kind: frameJSXExpr})
			s.scanTS(true)
			if len(s.stack) != depth {
				return false
			}
			s.recordCheckpoint()
			continue
		}
		start := s.pos
		for s.pos < s.n && s.src[s.pos] != '<' && s.src[s.pos] != '{' {
			s.pos++
		}
		if strings.TrimSpace(s.src[start:s.pos]) != "" {
			s.recordCheckpoint()
		}
	}
	return false
}

func (s *streamScanner) skipComment() bool {
	if s.pos+1 >= s.n || s.src[s.pos] != '/' {
		return false
	}
	if s.src[s.pos+1] == '/' {
		s.pos += 2
		for s.pos < s.n && s.src[s.pos] != '\n' {
			s.pos++
		}
		return true
	}
	if s.src[s.pos+1] == '*' {
		s.pos += 2
		for s.pos+1 < s.n && !(s.src[s.pos] == '*' && s.src[s.pos+1] == '/') {
			s.pos++
		}
		if s.pos+1 >= s.n {
			s.pos = s.n
			return true
		}
		s.pos += 2
		return true
	}
	return false
}

func (s *streamScanner) skipQuoted(quote byte) bool {
	s.pos++
	for s.pos < s.n {
		c := s.src[s.pos]
		if c == '\\' {
			if s.pos+1 >= s.n {
				s.pos = s.n
				return false
			}
			s.pos += 2
			continue
		}
		s.pos++
		if c == quote {
			return true
		}
	}
	return false
}

func (s *streamScanner) skipTemplate() bool {
	s.pos++
	for s.pos < s.n {
		c := s.src[s.pos]
		if c == '\\' {
			if s.pos+1 >= s.n {
				s.pos = s.n
				return false
			}
			s.pos += 2
			continue
		}
		if c == '`' {
			s.pos++
			return true
		}
		if c == '$' && s.pos+1 < s.n && s.src[s.pos+1] == '{' {
			s.pos += 2
			depth := len(s.stack)
			s.stack = append(s.stack, streamFrame{kind: frameJSXExpr})
			s.scanTS(true)
			if len(s.stack) != depth {
				return false
			}
			continue
		}
		s.pos++
	}
	return false
}

func (s *streamScanner) skipRegex() {
	s.pos++
	inClass := false
	for s.pos < s.n {
		c := s.src[s.pos]
		if c == '\\' && s.pos+1 < s.n {
			s.pos += 2
			continue
		}
		if c == '[' {
			inClass = true
		} else if c == ']' {
			inClass = false
		} else if c == '/' && !inClass {
			s.pos++
			for s.pos < s.n && isJSXIdentPart(s.src[s.pos]) {
				s.pos++
			}
			return
		} else if c == '\n' {
			return
		}
		s.pos++
	}
}

func inspectStreamingShellImpl(src string) StreamingShellHint {
	var h StreamingShellHint
	scanShellIdentifierHints(src, &h)
	importsSettled := strings.Contains(src, `"vv:ui"`) || strings.Contains(src, `'vv:ui'`) ||
		strings.Contains(src, "export ") || strings.Contains(src, "<Card")
	if !importsSettled && !h.HasControls && !h.HasMetrics && !h.HasChart && !h.HasTable {
		h.HasMetrics = true
		h.MetricCols = 3
		h.HasChart = true
	}
	if h.HasMetrics && h.MetricCols <= 0 {
		h.MetricCols = parseGridColumnsHint(src, 3)
	}
	h.Title, h.Subtitle = extractCardHeaderHint(src)
	return h
}

func scanShellIdentifierHints(src string, h *StreamingShellHint) {
	i, n := 0, len(src)
	for i < n {
		if !isJSXIdentStart(src[i]) {
			i++
			continue
		}
		start := i
		i++
		for i < n && isJSXIdentPart(src[i]) {
			i++
		}
		switch src[start:i] {
		case "Metric", "Grid":
			h.HasMetrics = true
		case "Chart", "Canvas2D", "Diagram":
			h.HasChart = true
		case "Segmented", "Slider", "Select", "Switch":
			h.HasControls = true
		case "Table":
			h.HasTable = true
		}
	}
}

func parseGridColumnsHint(src string, fallback int) int {
	_, rest, ok := strings.Cut(src, "columns={")
	if !ok {
		return fallback
	}
	rest = strings.TrimLeft(rest, " \t")
	if len(rest) > 0 && rest[0] >= '1' && rest[0] <= '4' {
		return int(rest[0] - '0')
	}
	return fallback
}

func extractCardHeaderHint(src string) (title, subtitle string) {
	idx := findJSXOpenTag(src, "Card")
	if idx < 0 {
		return "", ""
	}
	tagSlice := sliceJSXOpenTagHead(src[idx:])
	return extractPartialStringProp(tagSlice, "title"), extractPartialStringProp(tagSlice, "subtitle")
}

func findJSXOpenTag(src, tag string) int {
	needle := "<" + tag
	offset := 0
	for {
		pos := strings.Index(src[offset:], needle)
		if pos < 0 {
			return -1
		}
		abs := offset + pos
		after := abs + len(needle)
		if after >= len(src) || src[after] == ' ' || src[after] == '\t' || src[after] == '\r' || src[after] == '\n' || src[after] == '>' || src[after] == '/' {
			return after
		}
		offset = after
	}
}

func sliceJSXOpenTagHead(afterTag string) string {
	braceDepth := 0
	var quote byte
	for i := 0; i < len(afterTag); i++ {
		c := afterTag[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(afterTag) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '{':
			braceDepth++
		case '}':
			if braceDepth > 0 {
				braceDepth--
			}
		case '>':
			if braceDepth == 0 {
				return afterTag[:i]
			}
		}
	}
	return afterTag
}

func extractPartialStringProp(tagHead, prop string) string {
	offset := 0
	for offset < len(tagHead) {
		pos := strings.Index(tagHead[offset:], prop)
		if pos < 0 {
			return ""
		}
		abs := offset + pos
		if abs > 0 && isJSXIdentPart(tagHead[abs-1]) {
			offset = abs + len(prop)
			continue
		}
		i := abs + len(prop)
		for i < len(tagHead) && (tagHead[i] == ' ' || tagHead[i] == '\t') {
			i++
		}
		if i >= len(tagHead) || tagHead[i] != '=' {
			offset = i
			continue
		}
		i++
		for i < len(tagHead) && (tagHead[i] == ' ' || tagHead[i] == '\t') {
			i++
		}
		if i >= len(tagHead) || (tagHead[i] != '"' && tagHead[i] != '\'') {
			offset = i
			continue
		}
		return readPartialQuotedValue(tagHead[i+1:], tagHead[i])
	}
	return ""
}

func readPartialQuotedValue(s string, quote byte) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == quote {
			break
		}
		if c == '\\' {
			if i+1 >= len(s) {
				break
			}
			i++
			b.WriteByte(s[i])
			continue
		}
		b.WriteByte(c)
	}
	out := b.String()
	for len(out) > 0 && !utf8.ValidString(out) {
		out = out[:len(out)-1]
	}
	return out
}
