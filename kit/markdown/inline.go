package markdown

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// InlineMarkKind identifies a styling or link mark applied to an InlineSpan.
// Enum order defines canonical mark nesting from outermost to innermost:
// Link -> Bold -> Strike -> Italic -> Code.
type InlineMarkKind uint8

const (
	MarkLink InlineMarkKind = iota
	MarkBold
	MarkStrike
	MarkItalic
	MarkCode
)

// String returns the camelCase wire name of the mark kind.
func (k InlineMarkKind) String() string {
	switch k {
	case MarkLink:
		return "link"
	case MarkBold:
		return "bold"
	case MarkStrike:
		return "strike"
	case MarkItalic:
		return "italic"
	case MarkCode:
		return "code"
	default:
		return "unknown"
	}
}

// InlineMark is a single formatting or link annotation on an InlineSpan.
type InlineMark struct {
	Kind InlineMarkKind
	Href string
}

// LinkMark constructs a Link InlineMark targeting href.
func LinkMark(href string) InlineMark { return InlineMark{Kind: MarkLink, Href: href} }

// BoldMark returns the Bold InlineMark.
func BoldMark() InlineMark { return InlineMark{Kind: MarkBold} }

// StrikeMark returns the Strike InlineMark.
func StrikeMark() InlineMark { return InlineMark{Kind: MarkStrike} }

// ItalicMark returns the Italic InlineMark.
func ItalicMark() InlineMark { return InlineMark{Kind: MarkItalic} }

// CodeMark returns the Code InlineMark.
func CodeMark() InlineMark { return InlineMark{Kind: MarkCode} }

type inlineMarkWire struct {
	Type string `json:"type"`
	Href string `json:"href,omitempty"`
}

// MarshalJSON encodes InlineMark using Rust serde's tagged camelCase schema.
func (m InlineMark) MarshalJSON() ([]byte, error) {
	w := inlineMarkWire{Type: m.Kind.String()}
	if m.Kind == MarkLink {
		w.Href = m.Href
	}
	return json.Marshal(w)
}

// UnmarshalJSON decodes InlineMark from Rust serde's tagged camelCase schema.
func (m *InlineMark) UnmarshalJSON(data []byte) error {
	var w inlineMarkWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	switch w.Type {
	case "link":
		*m = InlineMark{Kind: MarkLink, Href: w.Href}
	case "bold":
		*m = InlineMark{Kind: MarkBold}
	case "strike":
		*m = InlineMark{Kind: MarkStrike}
	case "italic":
		*m = InlineMark{Kind: MarkItalic}
	case "code":
		*m = InlineMark{Kind: MarkCode}
	default:
		return fmt.Errorf("markdown: unknown inline mark type %q", w.Type)
	}
	return nil
}

// InlineRefKind identifies the entity referenced by an inline wikilink or #123 issue mention.
type InlineRefKind uint8

const (
	RefNote InlineRefKind = iota
	RefIssue
	RefIssueNumber
	RefChannel
	RefProject
)

// String returns the camelCase wire name of the ref kind.
func (k InlineRefKind) String() string {
	switch k {
	case RefNote:
		return "note"
	case RefIssue:
		return "issue"
	case RefIssueNumber:
		return "issueNumber"
	case RefChannel:
		return "channel"
	case RefProject:
		return "project"
	default:
		return "unknown"
	}
}

// MarshalJSON encodes InlineRefKind as a camelCase string.
func (k InlineRefKind) MarshalJSON() ([]byte, error) {
	return json.Marshal(k.String())
}

// UnmarshalJSON decodes InlineRefKind from a camelCase string.
func (k *InlineRefKind) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch s {
	case "note":
		*k = RefNote
	case "issue":
		*k = RefIssue
	case "issueNumber":
		*k = RefIssueNumber
	case "channel":
		*k = RefChannel
	case "project":
		*k = RefProject
	default:
		return fmt.Errorf("markdown: unknown inline ref kind %q", s)
	}
	return nil
}

// InlineRef is the structured payload for a wikilink ([[note:...]], ![[issue:...]], [[#42]],
// [[channel:...]], [[project:...]]) or standalone #123 issue token.
type InlineRef struct {
	Kind  InlineRefKind `json:"kind"`
	ID    string        `json:"id"`
	Label string        `json:"label"`
	Embed bool          `json:"embed,omitempty"`
	Raw   string        `json:"raw"`
}

// ToMarkdown formats the canonical Markdown representation of this reference.
func (r InlineRef) ToMarkdown() string {
	if r.Raw != "" {
		return r.Raw
	}
	if r.Kind == RefIssueNumber {
		return "#" + strings.TrimLeft(r.ID, "#")
	}
	prefix := ""
	if r.Embed {
		prefix = "!"
	}
	var kindStr string
	switch r.Kind {
	case RefNote:
		kindStr = "note"
	case RefIssue:
		kindStr = "issue"
	case RefChannel:
		kindStr = "channel"
	case RefProject:
		kindStr = "project"
	default:
		kindStr = "note"
	}
	defaultLabel := r.ID
	if r.Kind == RefIssue {
		defaultLabel = "#" + r.ID
	}
	label := strings.TrimSpace(r.Label)
	if label != "" && label != defaultLabel {
		return fmt.Sprintf("%s[[%s:%s|%s]]", prefix, kindStr, r.ID, label)
	}
	return fmt.Sprintf("%s[[%s:%s]]", prefix, kindStr, r.ID)
}

// InlineSpanKind identifies the variant of an InlineSpan.
type InlineSpanKind uint8

const (
	SpanText InlineSpanKind = iota
	SpanRef
	SpanHardBreak
	SpanMath
	SpanImage
)

// String returns the camelCase wire name of the span kind.
func (k InlineSpanKind) String() string {
	switch k {
	case SpanText:
		return "text"
	case SpanRef:
		return "ref"
	case SpanHardBreak:
		return "hardBreak"
	case SpanMath:
		return "math"
	case SpanImage:
		return "image"
	default:
		return "unknown"
	}
}

// InlineSpan is one atomic span produced by ParseInlineSpans.
type InlineSpan struct {
	Kind    InlineSpanKind
	Text    string
	Marks   []InlineMark
	Target  *InlineRef
	Display bool   // Used by SpanMath (true for $$...$$).
	URL     string // Used by SpanImage.
	Alt     string // Used by SpanImage.
}

type inlineSpanWire struct {
	Kind    string       `json:"kind"`
	Text    string       `json:"text,omitempty"`
	Marks   []InlineMark `json:"marks,omitempty"`
	Ref     *InlineRef   `json:"ref,omitempty"`
	Display bool         `json:"display,omitempty"`
	URL     string       `json:"url,omitempty"`
	Alt     string       `json:"alt,omitempty"`
}

// MarshalJSON encodes InlineSpan using Rust serde's tagged camelCase schema.
func (s InlineSpan) MarshalJSON() ([]byte, error) {
	w := inlineSpanWire{Kind: s.Kind.String()}
	switch s.Kind {
	case SpanText:
		w.Text = s.Text
		w.Marks = s.Marks
	case SpanRef:
		w.Ref = s.Target
		w.Marks = s.Marks
	case SpanHardBreak:
	case SpanMath:
		w.Text = s.Text
		w.Display = s.Display
		w.Marks = s.Marks
	case SpanImage:
		w.Alt = s.Alt
		w.URL = s.URL
		w.Marks = s.Marks
	}
	return json.Marshal(w)
}

// UnmarshalJSON decodes InlineSpan from Rust serde's tagged camelCase schema.
func (s *InlineSpan) UnmarshalJSON(data []byte) error {
	var w inlineSpanWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	switch w.Kind {
	case "text":
		*s = InlineSpan{Kind: SpanText, Text: w.Text, Marks: w.Marks}
	case "ref":
		*s = InlineSpan{Kind: SpanRef, Target: w.Ref, Marks: w.Marks}
	case "hardBreak":
		*s = InlineSpan{Kind: SpanHardBreak}
	case "math":
		*s = InlineSpan{Kind: SpanMath, Text: w.Text, Display: w.Display, Marks: w.Marks}
	case "image":
		*s = InlineSpan{Kind: SpanImage, Alt: w.Alt, URL: w.URL, Marks: w.Marks}
	default:
		return fmt.Errorf("markdown: unknown inline span kind %q", w.Kind)
	}
	return nil
}

// ParseInlineSpans parses inline Markdown into flat, structured InlineSpan runs.
//
// Handles nested and unclosed */**/*** emphasis, ~~ strikethrough, single- and multi-backtick
// inline code, $...$ / $$...$$ inline math, ![alt](url) inline images, Markdown [label](url) links
// (including formatted labels and balanced URL parentheses), wikilinks ([[note:...]],
// ![[issue:...]], [[#42]], [[channel:...]], [[project:...]]), standalone #123 issue references,
// backslash escapes, and \n hard breaks.
func ParseInlineSpans(input string) []InlineSpan {
	if input == "" {
		return nil
	}
	src := input
	if strings.IndexByte(input, '\r') >= 0 {
		src = strings.ReplaceAll(strings.ReplaceAll(input, "\r\n", "\n"), "\r", "\n")
	}

	var out []InlineSpan
	lines := strings.Split(src, "\n")
	for idx, line := range lines {
		if idx > 0 {
			out = append(out, InlineSpan{Kind: SpanHardBreak})
		}
		if line != "" {
			parseLineInto(line, true, true, &out)
		}
	}
	return out
}

// SpansPlainText extracts the rendered plain-text string from structured spans.
func SpansPlainText(spans []InlineSpan) string {
	var out strings.Builder
	for _, span := range spans {
		switch span.Kind {
		case SpanText, SpanMath:
			out.WriteString(span.Text)
		case SpanRef:
			if span.Target != nil {
				out.WriteString(span.Target.Label)
			}
		case SpanImage:
			out.WriteString(span.Alt)
		case SpanHardBreak:
			out.WriteByte('\n')
		}
	}
	return out.String()
}

// SpansToMarkdown serializes structured spans back to canonical inline Markdown.
func SpansToMarkdown(spans []InlineSpan) string {
	if len(spans) == 0 {
		return ""
	}
	var out strings.Builder
	var openMarks []InlineMark

	for _, span := range spans {
		switch span.Kind {
		case SpanHardBreak:
			closeMarksTo(&out, &openMarks, 0)
			out.WriteByte('\n')
		case SpanRef:
			if span.Target == nil {
				continue
			}
			targetMarks := canonicalMarks(span.Marks)
			applyMarks(&out, &openMarks, targetMarks)
			out.WriteString(span.Target.ToMarkdown())
		case SpanMath:
			targetMarks := canonicalMarks(span.Marks)
			applyMarks(&out, &openMarks, targetMarks)
			if span.Display {
				out.WriteString("$$")
				out.WriteString(span.Text)
				out.WriteString("$$")
			} else {
				out.WriteByte('$')
				out.WriteString(span.Text)
				out.WriteByte('$')
			}
		case SpanImage:
			targetMarks := canonicalMarks(span.Marks)
			applyMarks(&out, &openMarks, targetMarks)
			out.WriteString("![")
			out.WriteString(span.Alt)
			out.WriteString("](")
			out.WriteString(span.URL)
			out.WriteByte(')')
		case SpanText:
			if span.Text == "" {
				continue
			}
			targetMarks := canonicalMarks(span.Marks)
			hasCode := false
			for _, m := range targetMarks {
				if m.Kind == MarkCode {
					hasCode = true
					break
				}
			}
			if hasCode {
				var nonCode []InlineMark
				for _, m := range targetMarks {
					if m.Kind != MarkCode {
						nonCode = append(nonCode, m)
					}
				}
				applyMarks(&out, &openMarks, nonCode)
				writeCodeSpan(&out, span.Text)
			} else {
				applyMarks(&out, &openMarks, targetMarks)
				out.WriteString(span.Text)
			}
		}
	}

	closeMarksTo(&out, &openMarks, 0)
	return out.String()
}

func isValidHashIssueBoundary(before string, allowAtStart bool) bool {
	trimmed := strings.TrimRight(before, "*~")
	if trimmed == "" {
		return allowAtStart
	}
	prev, _ := utf8.DecodeLastRuneInString(trimmed)
	if prev == '/' {
		return endsWithHashDigitsSlash(trimmed)
	}
	return unicode.IsSpace(prev) || isHashBoundaryPunct(prev)
}

func isHashBoundaryPunct(r rune) bool {
	switch r {
	case '(', '[', ',', ':', ';',
		'，', '。', '、', '；', '：', '！', '？', '（', '【', '「', '『', '《':
		return true
	default:
		return false
	}
}

func isInlinePunctuation(r rune) bool {
	if r < 128 && isASCIIPunctuation(byte(r)) {
		return true
	}
	switch r {
	case '，', '。', '、', '；', '：', '！', '？',
		'（', '）', '【', '】', '「', '」', '『', '』',
		'《', '》', '〈', '〉', '—', '…', '·',
		'“', '”', '‘', '’', '～', '￥':
		return true
	default:
		return false
	}
}

func isASCIIPunctuation(b byte) bool {
	return (b >= '!' && b <= '/') ||
		(b >= ':' && b <= '@') ||
		(b >= '[' && b <= '`') ||
		(b >= '{' && b <= '~')
}

func isEscapablePunct(b byte) bool {
	switch b {
	case '\\', '*', '_', '`', '~', '[', ']', '(', ')', '#', '!', '$':
		return true
	default:
		return false
	}
}

func endsWithHashDigitsSlash(s string) bool {
	beforeSlash, ok := strings.CutSuffix(s, "/")
	if !ok {
		return false
	}
	trimmedDigits := strings.TrimRightFunc(beforeSlash, func(r rune) bool {
		return r >= '0' && r <= '9'
	})
	return len(trimmedDigits) < len(beforeSlash) && strings.HasSuffix(trimmedDigits, "#")
}

type delimChar uint8

const (
	delimStar delimChar = iota
	delimTilde
)

func (d delimChar) asByte() byte {
	if d == delimStar {
		return '*'
	}
	return '~'
}

type neighborClass uint8

const (
	neighborWhitespace neighborClass = iota
	neighborPunctuation
	neighborWord
)

func neighborClassFromRune(r rune, ok bool) neighborClass {
	if !ok || unicode.IsSpace(r) {
		return neighborWhitespace
	}
	if isInlinePunctuation(r) {
		return neighborPunctuation
	}
	return neighborWord
}

type inlineNodeKind uint8

const (
	nodeText inlineNodeKind = iota
	nodeCode
	nodeMath
	nodeImage
	nodeRef
	nodeMarked
	nodeDelim
)

type delimToken struct {
	kind      delimChar
	origLen   int
	remaining int
	canOpen   bool
	canClose  bool
}

type inlineNode struct {
	kind     inlineNodeKind
	text     string
	display  bool
	url      string
	alt      string
	ref      InlineRef
	mark     InlineMark
	children []inlineNode
	delim    delimToken
}

type delimIndex struct {
	nodeIdx   int
	startByte int
	endByte   int
}

func parseLineInto(line string, allowLinksAndRefs bool, isLineStart bool, out *[]InlineSpan) {
	nodes := tokenizeLine(line, allowLinksAndRefs, isLineStart)
	resolved := resolveDelimiters(nodes)
	var marks []InlineMark
	flattenNodes(resolved, &marks, out)
}

func tokenizeLine(line string, allowLinksAndRefs bool, isLineStart bool) []inlineNode {
	var nodes []inlineNode
	var delimIndices []delimIndex
	i := 0

	for i < len(line) {
		rest := line[i:]

		// 1. Backslash escape of Markdown punctuation.
		if line[i] == '\\' && i+1 < len(line) && isEscapablePunct(line[i+1]) {
			pushTextNode(&nodes, line[i+1:i+2])
			i += 2
			continue
		}

		// 2. Inline code span (`...` or ``...``).
		if line[i] == '`' {
			tickLen := countByteRun(line, i, '`')
			if content, endIdx, ok := findClosingCodeSpan(line, i, tickLen); ok {
				nodes = append(nodes, inlineNode{kind: nodeCode, text: content})
				i = endIdx
			} else {
				pushTextNode(&nodes, line[i:i+tickLen])
				i += tickLen
			}
			continue
		}

		// 3. Inline math (`$...$` or `$$...$$`).
		if line[i] == '$' {
			if expr, display, endIdx, ok := tryParseInlineMath(line, i); ok {
				nodes = append(nodes, inlineNode{kind: nodeMath, text: expr, display: display})
				i = endIdx
				continue
			}
		}

		// 4. Wikilink / embed (`[[...]]` or `![[...]]`).
		if allowLinksAndRefs && (strings.HasPrefix(rest, "![[") || strings.HasPrefix(rest, "[[")) {
			embed := strings.HasPrefix(rest, "![[")
			openLen := 2
			if embed {
				openLen = 3
			}
			if parsedRef, hasRef, consumed, ok := tryParseWikilink(rest, embed, openLen); ok {
				if hasRef {
					nodes = append(nodes, inlineNode{kind: nodeRef, ref: parsedRef})
				} else {
					pushTextNode(&nodes, rest[:consumed])
				}
				i += consumed
				continue
			}
		}

		// 5. Markdown inline image (`![alt](href)`), never colliding with `![[...]]`.
		if allowLinksAndRefs && line[i] == '!' && strings.HasPrefix(rest, "![") && !strings.HasPrefix(rest, "![[") {
			if alt, href, consumed, ok := tryParseMarkdownImage(rest); ok {
				nodes = append(nodes, inlineNode{kind: nodeImage, alt: alt, url: href})
				i += consumed
				continue
			}
		}

		// 6. Markdown link (`[label](href)`), never colliding with `[[...]]`.
		if allowLinksAndRefs &&
			line[i] == '[' &&
			!strings.HasPrefix(rest, "[[") &&
			(i == 0 || line[i-1] != '[') {
			if label, href, consumed, ok := tryParseMarkdownLink(rest); ok {
				childNodes := resolveDelimiters(tokenizeLine(label, false, false))
				nodes = append(nodes, inlineNode{
					kind:     nodeMarked,
					mark:     LinkMark(href),
					children: childNodes,
				})
				i += consumed
				continue
			}
		}

		// 7. Standalone `#<digits>` issue reference.
		if allowLinksAndRefs &&
			line[i] == '#' &&
			isValidHashIssueBoundary(line[:i], isLineStart) {
			if digits, consumed, ok := tryParseHashIssue(rest); ok {
				raw := "#" + digits
				nodes = append(nodes, inlineNode{
					kind: nodeRef,
					ref: InlineRef{
						Kind:  RefIssueNumber,
						ID:    digits,
						Label: raw,
						Embed: false,
						Raw:   raw,
					},
				})
				i += consumed
				continue
			}
		}

		// 8. Emphasis (`*+`) and strikethrough (`~~`) delimiter runs.
		if line[i] == '*' {
			runLen := countByteRun(line, i, '*')
			nodeIdx := len(nodes)
			nodes = append(nodes, inlineNode{
				kind: nodeDelim,
				delim: delimToken{
					kind:      delimStar,
					origLen:   runLen,
					remaining: runLen,
				},
			})
			delimIndices = append(delimIndices, delimIndex{nodeIdx: nodeIdx, startByte: i, endByte: i + runLen})
			i += runLen
			continue
		}

		if line[i] == '~' {
			runLen := countByteRun(line, i, '~')
			if runLen == 2 {
				nodeIdx := len(nodes)
				nodes = append(nodes, inlineNode{
					kind: nodeDelim,
					delim: delimToken{
						kind:      delimTilde,
						origLen:   2,
						remaining: 2,
					},
				})
				delimIndices = append(delimIndices, delimIndex{nodeIdx: nodeIdx, startByte: i, endByte: i + 2})
			} else {
				pushTextNode(&nodes, line[i:i+runLen])
			}
			i += runLen
			continue
		}

		// Plain UTF-8 character.
		_, chLen := utf8.DecodeRuneInString(rest)
		if chLen <= 0 {
			chLen = 1
		}
		pushTextNode(&nodes, line[i:i+chLen])
		i += chLen
	}

	// Classify left/right flanking using both raw neighbors and adjacent atomic inline nodes.
	for _, di := range delimIndices {
		prevClass := neighborBefore(nodes, di.nodeIdx, line, di.startByte)
		nextClass := neighborAfter(nodes, di.nodeIdx, line, di.endByte)
		leftFlanking := nextClass != neighborWhitespace &&
			(nextClass != neighborPunctuation || prevClass == neighborWhitespace || prevClass == neighborPunctuation)
		rightFlanking := prevClass != neighborWhitespace &&
			(prevClass != neighborPunctuation || nextClass == neighborWhitespace || nextClass == neighborPunctuation)
		if di.nodeIdx < len(nodes) && nodes[di.nodeIdx].kind == nodeDelim {
			nodes[di.nodeIdx].delim.canOpen = leftFlanking
			nodes[di.nodeIdx].delim.canClose = rightFlanking
		}
	}

	return nodes
}

func neighborBefore(nodes []inlineNode, nodeIdx int, line string, startByte int) neighborClass {
	if nodeIdx > 0 {
		switch nodes[nodeIdx-1].kind {
		case nodeCode, nodeMath, nodeImage, nodeRef, nodeMarked:
			return neighborWord
		}
	}
	if startByte == 0 {
		return neighborWhitespace
	}
	r, _ := utf8.DecodeLastRuneInString(line[:startByte])
	return neighborClassFromRune(r, true)
}

func neighborAfter(nodes []inlineNode, nodeIdx int, line string, endByte int) neighborClass {
	if nodeIdx+1 < len(nodes) {
		switch nodes[nodeIdx+1].kind {
		case nodeCode, nodeMath, nodeImage, nodeRef, nodeMarked:
			return neighborWord
		}
	}
	if endByte >= len(line) {
		return neighborWhitespace
	}
	r, _ := utf8.DecodeRuneInString(line[endByte:])
	return neighborClassFromRune(r, true)
}

func pushTextNode(nodes *[]inlineNode, text string) {
	if text == "" {
		return
	}
	if n := len(*nodes); n > 0 && (*nodes)[n-1].kind == nodeText {
		(*nodes)[n-1].text += text
		return
	}
	*nodes = append(*nodes, inlineNode{kind: nodeText, text: text})
}

func countByteRun(s string, start int, target byte) int {
	n := 0
	for start+n < len(s) && s[start+n] == target {
		n++
	}
	return n
}

func findClosingCodeSpan(line string, openStart int, tickLen int) (string, int, bool) {
	contentStart := openStart + tickLen
	j := contentStart
	for j < len(line) {
		if line[j] == '`' {
			run := countByteRun(line, j, '`')
			if run == tickLen {
				rawInner := line[contentStart:j]
				if rawInner == "" {
					return "", 0, false
				}
				content := rawInner
				if len(rawInner) >= 2 && rawInner[0] == ' ' && rawInner[len(rawInner)-1] == ' ' && hasNonSpace(rawInner) {
					content = rawInner[1 : len(rawInner)-1]
				}
				return content, j + tickLen, true
			}
			j += run
			continue
		}
		j++
	}
	return "", 0, false
}

func hasNonSpace(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' {
			return true
		}
	}
	return false
}

// tryParseInlineMath parses $expr$ or $$expr$$ while avoiding false positives on currency ($5 and $10).
func tryParseInlineMath(line string, start int) (expr string, display bool, endIdx int, ok bool) {
	run := countByteRun(line, start, '$')
	if run > 2 {
		return "", false, 0, false
	}
	display = run == 2
	contentStart := start + run
	if contentStart >= len(line) {
		return "", false, 0, false
	}
	if !display {
		// Opening single '$' must not be followed by whitespace.
		r, _ := utf8.DecodeRuneInString(line[contentStart:])
		if unicode.IsSpace(r) {
			return "", false, 0, false
		}
	}
	j := contentStart
	for j < len(line) {
		if line[j] == '\\' && j+1 < len(line) {
			j += 2
			continue
		}
		if line[j] == '$' {
			closeRun := countByteRun(line, j, '$')
			if closeRun == run {
				inner := line[contentStart:j]
				if inner == "" {
					return "", false, 0, false
				}
				if !display {
					prev, _ := utf8.DecodeLastRuneInString(inner)
					if unicode.IsSpace(prev) {
						j += closeRun
						continue
					}
					// Avoid currency like "$5 and $10": closing '$' must not be followed by a digit.
					after := j + closeRun
					if after < len(line) && line[after] >= '0' && line[after] <= '9' {
						return "", false, 0, false
					}
				}
				return inner, display, j + closeRun, true
			}
			j += closeRun
			continue
		}
		j++
	}
	return "", false, 0, false
}

func tryParseWikilink(rest string, embed bool, openLen int) (ref InlineRef, hasRef bool, consumed int, ok bool) {
	afterOpen := rest[openLen:]
	closeRel := strings.Index(afterOpen, "]]")
	if closeRel < 0 {
		return InlineRef{}, false, 0, false
	}
	inner := afterOpen[:closeRel]
	if inner == "" || strings.Contains(inner, "[[") || strings.IndexByte(inner, '\n') >= 0 {
		return InlineRef{}, false, 0, false
	}
	consumed = openLen + closeRel + 2
	raw := rest[:consumed]
	targetRaw, alias := strings.TrimSpace(inner), ""
	if left, right, found := strings.Cut(inner, "|"); found {
		targetRaw = strings.TrimSpace(left)
		alias = strings.TrimSpace(right)
	}

	if id, matched := strings.CutPrefix(targetRaw, "note:"); matched {
		id = strings.TrimSpace(id)
		if id != "" {
			label := alias
			if label == "" {
				label = id
			}
			return InlineRef{Kind: RefNote, ID: id, Label: label, Embed: embed, Raw: raw}, true, consumed, true
		}
	} else if id, matched := strings.CutPrefix(targetRaw, "issue:"); matched {
		id = strings.TrimLeft(strings.TrimSpace(id), "#")
		if id != "" {
			label := alias
			if label == "" {
				label = "#" + id
			}
			return InlineRef{Kind: RefIssue, ID: id, Label: label, Embed: embed, Raw: raw}, true, consumed, true
		}
	} else if digits, matched := strings.CutPrefix(targetRaw, "#"); matched && digits != "" && allASCIIDigits(digits) {
		label := alias
		if label == "" {
			label = "#" + digits
		}
		return InlineRef{Kind: RefIssueNumber, ID: digits, Label: label, Embed: embed, Raw: raw}, true, consumed, true
	} else if id, matched := strings.CutPrefix(targetRaw, "channel:"); matched {
		id = strings.TrimSpace(id)
		if id != "" {
			label := alias
			if label == "" {
				label = id
			}
			return InlineRef{Kind: RefChannel, ID: id, Label: label, Embed: embed, Raw: raw}, true, consumed, true
		}
	} else if id, matched := strings.CutPrefix(targetRaw, "project:"); matched {
		id = strings.TrimSpace(id)
		if id != "" {
			label := alias
			if label == "" {
				label = id
			}
			return InlineRef{Kind: RefProject, ID: id, Label: label, Embed: embed, Raw: raw}, true, consumed, true
		}
	}

	return InlineRef{}, false, consumed, true
}

func allASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func tryParseMarkdownImage(rest string) (alt string, href string, consumed int, ok bool) {
	if len(rest) < 5 || rest[0] != '!' || rest[1] != '[' {
		return "", "", 0, false
	}
	// Find matching `]` for alt (alt may be empty for images).
	i := 2
	bracketDepth := 0
	altEnd := -1
	for i < len(rest) {
		if rest[i] == '\\' && i+1 < len(rest) && isEscapablePunct(rest[i+1]) {
			i += 2
			continue
		}
		if rest[i] == '[' {
			bracketDepth++
		} else if rest[i] == ']' {
			if bracketDepth == 0 {
				altEnd = i
				break
			}
			bracketDepth--
		}
		i++
	}
	if altEnd < 0 || altEnd+1 >= len(rest) || rest[altEnd+1] != '(' {
		return "", "", 0, false
	}

	hrefStart := altEnd + 2
	j := hrefStart
	parenDepth := 0
	hrefEnd := -1
	for j < len(rest) {
		b := rest[j]
		if isASCIIWhitespace(b) {
			return "", "", 0, false
		}
		if b == '(' {
			parenDepth++
		} else if b == ')' {
			if parenDepth == 0 {
				hrefEnd = j
				break
			}
			parenDepth--
		}
		j++
	}
	if hrefEnd < 0 {
		return "", "", 0, false
	}
	href = rest[hrefStart:hrefEnd]
	if href == "" {
		return "", "", 0, false
	}
	return rest[2:altEnd], href, hrefEnd + 1, true
}

func tryParseMarkdownLink(rest string) (label string, href string, consumed int, ok bool) {
	if len(rest) == 0 || rest[0] != '[' {
		return "", "", 0, false
	}

	i := 1
	bracketDepth := 0
	labelEnd := -1
	for i < len(rest) {
		if rest[i] == '\\' && i+1 < len(rest) && isEscapablePunct(rest[i+1]) {
			i += 2
			continue
		}
		if rest[i] == '`' {
			ticks := countByteRun(rest, i, '`')
			if _, codeEnd, found := findClosingCodeSpan(rest, i, ticks); found {
				i = codeEnd
				continue
			}
			i += ticks
			continue
		}
		if rest[i] == '[' {
			bracketDepth++
		} else if rest[i] == ']' {
			if bracketDepth == 0 {
				labelEnd = i
				break
			}
			bracketDepth--
		}
		i++
	}
	if labelEnd < 0 {
		return "", "", 0, false
	}
	label = rest[1:labelEnd]
	if label == "" || labelEnd+1 >= len(rest) || rest[labelEnd+1] != '(' {
		return "", "", 0, false
	}

	hrefStart := labelEnd + 2
	j := hrefStart
	parenDepth := 0
	hrefEnd := -1
	for j < len(rest) {
		b := rest[j]
		if isASCIIWhitespace(b) {
			return "", "", 0, false
		}
		if b == '(' {
			parenDepth++
		} else if b == ')' {
			if parenDepth == 0 {
				hrefEnd = j
				break
			}
			parenDepth--
		}
		j++
	}
	if hrefEnd < 0 {
		return "", "", 0, false
	}
	href = rest[hrefStart:hrefEnd]
	if href == "" {
		return "", "", 0, false
	}
	return label, href, hrefEnd + 1, true
}

func tryParseHashIssue(rest string) (digits string, consumed int, ok bool) {
	if len(rest) == 0 || rest[0] != '#' {
		return "", 0, false
	}
	j := 1
	for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
		j++
	}
	if j == 1 {
		return "", 0, false
	}
	if j < len(rest) && (isASCIIAlnum(rest[j]) || rest[j] == '_') {
		return "", 0, false
	}
	return rest[1:j], j, true
}

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// resolveDelimiters resolves matching `*` and `~~` delimiter runs using a CommonMark-style stack,
// converting unmatched delimiters back into literal text without splitting mid-token.
func resolveDelimiters(nodes []inlineNode) []inlineNode {
	closerIdx := 0
	for closerIdx < len(nodes) {
		if nodes[closerIdx].kind != nodeDelim || !nodes[closerIdx].delim.canClose || nodes[closerIdx].delim.remaining == 0 {
			closerIdx++
			continue
		}
		closer := nodes[closerIdx].delim

		matchedOpener := -1
		for openerIdx := closerIdx - 1; openerIdx >= 0; openerIdx-- {
			if nodes[openerIdx].kind != nodeDelim {
				continue
			}
			opener := nodes[openerIdx].delim
			if opener.kind != closer.kind || !opener.canOpen || opener.remaining == 0 {
				continue
			}
			// CommonMark §6.2 Rule 9/10 (multiple-of-3 rule for intraword open+close runs).
			if closer.kind == delimStar &&
				(opener.canClose || closer.canOpen) &&
				(opener.origLen+closer.origLen)%3 == 0 &&
				(opener.origLen%3 != 0 || closer.origLen%3 != 0) {
				continue
			}
			if closer.kind == delimTilde && (opener.remaining < 2 || closer.remaining < 2) {
				continue
			}
			matchedOpener = openerIdx
			break
		}

		if matchedOpener < 0 {
			closerIdx++
			continue
		}

		useCount := 1
		if closer.kind == delimTilde {
			useCount = 2
		} else if nodes[matchedOpener].delim.remaining >= 2 && closer.remaining >= 2 {
			useCount = 2
		}

		var mark InlineMark
		switch {
		case closer.kind == delimTilde:
			mark = StrikeMark()
		case useCount == 2:
			mark = BoldMark()
		default:
			mark = ItalicMark()
		}

		nodes[matchedOpener].delim.remaining -= useCount
		nodes[closerIdx].delim.remaining -= useCount

		innerRaw := nodes[matchedOpener+1 : closerIdx]
		innerNodes := make([]inlineNode, 0, len(innerRaw))
		for _, n := range innerRaw {
			if mat, ok := materializeDelimAsText(n); ok {
				innerNodes = append(innerNodes, mat)
			}
		}

		wrapped := inlineNode{kind: nodeMarked, mark: mark, children: innerNodes}

		// Replace nodes[matchedOpener+1 : closerIdx] with wrapped.
		after := append([]inlineNode{wrapped}, nodes[closerIdx:]...)
		nodes = append(nodes[:matchedOpener+1], after...)

		newCloserIdx := matchedOpener + 2
		if nodes[newCloserIdx].kind == nodeDelim && nodes[newCloserIdx].delim.remaining == 0 {
			nodes = append(nodes[:newCloserIdx], nodes[newCloserIdx+1:]...)
		}

		if nodes[matchedOpener].kind == nodeDelim && nodes[matchedOpener].delim.remaining == 0 {
			nodes = append(nodes[:matchedOpener], nodes[matchedOpener+1:]...)
			closerIdx = newCloserIdx - 1
		} else {
			closerIdx = newCloserIdx
		}
	}

	out := make([]inlineNode, 0, len(nodes))
	for _, n := range nodes {
		if mat, ok := materializeDelimAsText(n); ok {
			out = append(out, mat)
		}
	}
	return out
}

func materializeDelimAsText(n inlineNode) (inlineNode, bool) {
	if n.kind != nodeDelim {
		return n, true
	}
	if n.delim.remaining == 0 {
		return inlineNode{}, false
	}
	return inlineNode{
		kind: nodeText,
		text: strings.Repeat(string(n.delim.kind.asByte()), n.delim.remaining),
	}, true
}

func flattenNodes(nodes []inlineNode, activeMarks *[]InlineMark, out *[]InlineSpan) {
	for _, n := range nodes {
		switch n.kind {
		case nodeText:
			if n.text != "" {
				pushTextSpan(out, n.text, canonicalMarks(*activeMarks))
			}
		case nodeCode:
			if n.text != "" {
				*activeMarks = append(*activeMarks, CodeMark())
				marks := canonicalMarks(*activeMarks)
				*activeMarks = (*activeMarks)[:len(*activeMarks)-1]
				pushTextSpan(out, n.text, marks)
			}
		case nodeMath:
			*out = append(*out, InlineSpan{
				Kind:    SpanMath,
				Text:    n.text,
				Display: n.display,
				Marks:   canonicalMarks(*activeMarks),
			})
		case nodeImage:
			*out = append(*out, InlineSpan{
				Kind:  SpanImage,
				Alt:   n.alt,
				URL:   n.url,
				Marks: canonicalMarks(*activeMarks),
			})
		case nodeRef:
			refCopy := n.ref
			*out = append(*out, InlineSpan{
				Kind:   SpanRef,
				Target: &refCopy,
				Marks:  canonicalMarks(*activeMarks),
			})
		case nodeMarked:
			*activeMarks = append(*activeMarks, n.mark)
			flattenNodes(n.children, activeMarks, out)
			*activeMarks = (*activeMarks)[:len(*activeMarks)-1]
		case nodeDelim:
			if n.delim.remaining > 0 {
				lit := strings.Repeat(string(n.delim.kind.asByte()), n.delim.remaining)
				pushTextSpan(out, lit, canonicalMarks(*activeMarks))
			}
		}
	}
}

func pushTextSpan(out *[]InlineSpan, text string, marks []InlineMark) {
	if text == "" {
		return
	}
	if n := len(*out); n > 0 && (*out)[n-1].Kind == SpanText && slices.Equal((*out)[n-1].Marks, marks) {
		(*out)[n-1].Text += text
		return
	}
	*out = append(*out, InlineSpan{Kind: SpanText, Text: text, Marks: marks})
}

func canonicalMarks(marks []InlineMark) []InlineMark {
	if len(marks) == 0 {
		return nil
	}
	out := make([]InlineMark, len(marks))
	copy(out, marks)
	slices.SortFunc(out, func(a, b InlineMark) int {
		if a.Kind != b.Kind {
			if a.Kind < b.Kind {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Href, b.Href)
	})
	out = slices.Compact(out)
	return out
}

func openDelimiter(m InlineMark) string {
	switch m.Kind {
	case MarkLink:
		return "["
	case MarkBold:
		return "**"
	case MarkStrike:
		return "~~"
	case MarkItalic:
		return "*"
	case MarkCode:
		return "`"
	default:
		return ""
	}
}

func closeDelimiter(out *strings.Builder, m InlineMark) {
	switch m.Kind {
	case MarkLink:
		out.WriteString("](")
		out.WriteString(m.Href)
		out.WriteByte(')')
	case MarkBold:
		out.WriteString("**")
	case MarkStrike:
		out.WriteString("~~")
	case MarkItalic:
		out.WriteByte('*')
	case MarkCode:
		out.WriteByte('`')
	}
}

func closeMarksTo(out *strings.Builder, openMarks *[]InlineMark, keep int) {
	for len(*openMarks) > keep {
		top := (*openMarks)[len(*openMarks)-1]
		*openMarks = (*openMarks)[:len(*openMarks)-1]
		closeDelimiter(out, top)
	}
}

func applyMarks(out *strings.Builder, openMarks *[]InlineMark, target []InlineMark) {
	prefix := 0
	for prefix < len(*openMarks) && prefix < len(target) && (*openMarks)[prefix] == target[prefix] {
		prefix++
	}
	closeMarksTo(out, openMarks, prefix)
	for _, m := range target[prefix:] {
		out.WriteString(openDelimiter(m))
		*openMarks = append(*openMarks, m)
	}
}

func writeCodeSpan(out *strings.Builder, code string) {
	maxRun := 0
	cur := 0
	for i := 0; i < len(code); i++ {
		if code[i] == '`' {
			cur++
			if cur > maxRun {
				maxRun = cur
			}
		} else {
			cur = 0
		}
	}
	fenceLen := maxRun + 1
	needsPad := strings.HasPrefix(code, "`") ||
		strings.HasSuffix(code, "`") ||
		(fenceLen > 1 && strings.HasPrefix(code, " ") && strings.HasSuffix(code, " "))
	for range fenceLen {
		out.WriteByte('`')
	}
	if needsPad {
		out.WriteByte(' ')
	}
	out.WriteString(code)
	if needsPad {
		out.WriteByte(' ')
	}
	for range fenceLen {
		out.WriteByte('`')
	}
}
