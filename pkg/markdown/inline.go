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
			parseLineInto(line, &out)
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

func countByteRun(s string, start int, target byte) int {
	n := 0
	for start+n < len(s) && s[start+n] == target {
		n++
	}
	return n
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

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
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
