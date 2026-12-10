package markdown

import (
	"strings"
	"unicode"
	"unicode/utf8"

	gast "github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var defaultInlineSpanParser = newInlineSpanParser()

func newInlineSpanParser() parser.Parser {
	return parser.NewParser(
		parser.WithBlockParsers(
			util.Prioritized(singleLineBlockParser{}, 100),
		),
		parser.WithInlineParsers(
			util.Prioritized(parser.NewCodeSpanParser(), 100),
			util.Prioritized(mathInlineParser{}, 150),
			util.Prioritized(wikilinkInlineParser{}, 180),
			util.Prioritized(parser.NewLinkParser(), 200),
			util.Prioritized(hashIssueInlineParser{}, 250),
			util.Prioritized(doubleTildeStrikeParser{}, 450),
			util.Prioritized(parser.NewEmphasisParser(), 500),
		),
	)
}

func parseLineInto(line string, out *[]InlineSpan) {
	src := []byte(line)
	root := defaultInlineSpanParser.Parse(text.NewReader(src))
	var activeMarks []InlineMark
	for blk := root.FirstChild(); blk != nil; blk = blk.NextSibling() {
		flattenGoldmarkInlines(blk, src, &activeMarks, out)
	}
}

func flattenGoldmarkInlines(parent gast.Node, src []byte, activeMarks *[]InlineMark, out *[]InlineSpan) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		switch n := child.(type) {
		case *gast.Text:
			seg := n.Segment.Value(src)
			if len(seg) > 0 {
				if !n.IsRaw() {
					seg = util.UnescapePunctuations(seg)
				}
				pushTextSpan(out, string(seg), canonicalMarks(*activeMarks))
			}

		case *gast.String:
			if len(n.Value) > 0 {
				pushTextSpan(out, string(n.Value), canonicalMarks(*activeMarks))
			}

		case *gast.CodeSpan:
			code := goldmarkNodePlainText(n, src)
			if code != "" {
				*activeMarks = append(*activeMarks, CodeMark())
				marks := canonicalMarks(*activeMarks)
				*activeMarks = (*activeMarks)[:len(*activeMarks)-1]
				pushTextSpan(out, code, marks)
			}

		case *mathInlineNode:
			*out = append(*out, InlineSpan{
				Kind:    SpanMath,
				Text:    n.Expr,
				Display: n.Display,
				Marks:   canonicalMarks(*activeMarks),
			})

		case *inlineRefNode:
			refCopy := n.Ref
			*out = append(*out, InlineSpan{
				Kind:   SpanRef,
				Target: &refCopy,
				Marks:  canonicalMarks(*activeMarks),
			})

		case *gast.Image:
			*out = append(*out, InlineSpan{
				Kind:  SpanImage,
				Alt:   goldmarkNodePlainText(n, src),
				URL:   string(n.Destination),
				Marks: canonicalMarks(*activeMarks),
			})

		case *gast.Link:
			*activeMarks = append(*activeMarks, LinkMark(string(n.Destination)))
			flattenGoldmarkInlines(n, src, activeMarks, out)
			*activeMarks = (*activeMarks)[:len(*activeMarks)-1]

		case *gast.Emphasis:
			mark := ItalicMark()
			if n.Level == 2 {
				mark = BoldMark()
			}
			*activeMarks = append(*activeMarks, mark)
			flattenGoldmarkInlines(n, src, activeMarks, out)
			*activeMarks = (*activeMarks)[:len(*activeMarks)-1]

		case *extast.Strikethrough:
			*activeMarks = append(*activeMarks, StrikeMark())
			flattenGoldmarkInlines(n, src, activeMarks, out)
			*activeMarks = (*activeMarks)[:len(*activeMarks)-1]

		default:
			if n.HasChildren() {
				flattenGoldmarkInlines(n, src, activeMarks, out)
			}
		}
	}
}

func goldmarkNodePlainText(parent gast.Node, src []byte) string {
	var buf strings.Builder
	var walk func(gast.Node)
	walk = func(node gast.Node) {
		for c := node.FirstChild(); c != nil; c = c.NextSibling() {
			switch t := c.(type) {
			case *gast.Text:
				seg := t.Segment.Value(src)
				if !t.IsRaw() {
					seg = util.UnescapePunctuations(seg)
				}
				buf.Write(seg)
			case *gast.String:
				buf.Write(t.Value)
			case *mathInlineNode:
				buf.WriteString(t.Expr)
			case *inlineRefNode:
				buf.WriteString(t.Ref.Label)
			default:
				if t.HasChildren() {
					walk(t)
				}
			}
		}
	}
	walk(parent)
	return buf.String()
}

// singleLineBlockParser wraps a single line verbatim into a TextBlock so Goldmark runs
// inline parsing without interpreting block-level syntax or stripping surrounding whitespace.
type singleLineBlockParser struct{}

func (singleLineBlockParser) Trigger() []byte { return nil }

func (singleLineBlockParser) Open(_ gast.Node, reader text.Reader, _ parser.Context) (gast.Node, parser.State) {
	line, seg := reader.PeekLine()
	if len(line) == 0 {
		return nil, parser.NoChildren
	}
	blk := gast.NewTextBlock()
	blk.Lines().Append(seg)
	reader.Advance(seg.Len())
	return blk, parser.NoChildren
}

func (singleLineBlockParser) Continue(_ gast.Node, _ text.Reader, _ parser.Context) parser.State {
	return parser.Close
}

func (singleLineBlockParser) Close(_ gast.Node, _ text.Reader, _ parser.Context) {}

func (singleLineBlockParser) CanInterruptParagraph() bool { return false }

func (singleLineBlockParser) CanAcceptIndentedLine() bool { return true }

// --- Double-tilde only strikethrough (`~~...~~`) ---

type doubleTildeDelimiterProcessor struct{}

func (doubleTildeDelimiterProcessor) IsDelimiter(b byte) bool { return b == '~' }

func (doubleTildeDelimiterProcessor) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char && opener.OriginalLength == 2 && closer.OriginalLength == 2
}

func (doubleTildeDelimiterProcessor) OnMatch(_ int) gast.Node {
	return extast.NewStrikethrough()
}

type doubleTildeStrikeParser struct{}

func (doubleTildeStrikeParser) Trigger() []byte { return []byte{'~'} }

func (doubleTildeStrikeParser) Parse(_ gast.Node, block text.Reader, pc parser.Context) gast.Node {
	before := block.PrecendingCharacter()
	line, segment := block.PeekLine()
	node := parser.ScanDelimiter(line, before, 2, doubleTildeDelimiterProcessor{})
	if node == nil || node.OriginalLength != 2 {
		return nil
	}
	node.Segment = segment.WithStop(segment.Start + node.OriginalLength)
	block.Advance(node.OriginalLength)
	pc.PushDelimiter(node)
	return node
}

// --- Wikilinks (`[[...]]`, `![[...]]`) and `#123` issue references ---

var kindInlineRef = gast.NewNodeKind("VVInlineRef")

type inlineRefNode struct {
	gast.BaseInline
	Ref InlineRef
}

func (n *inlineRefNode) Dump(source []byte, level int) {
	gast.DumpHelper(n, source, level, map[string]string{"Raw": n.Ref.Raw}, nil)
}

func (n *inlineRefNode) Kind() gast.NodeKind { return kindInlineRef }

type wikilinkInlineParser struct{}

func (wikilinkInlineParser) Trigger() []byte { return []byte{'[', '!'} }

func (wikilinkInlineParser) Parse(_ gast.Node, block text.Reader, pc parser.Context) gast.Node {
	if pc.IsInLinkLabel() {
		return nil
	}
	line, seg := block.PeekLine()
	rest := string(line)
	var embed bool
	var openLen int
	switch {
	case strings.HasPrefix(rest, "![["):
		embed = true
		openLen = 3
	case strings.HasPrefix(rest, "[["):
		openLen = 2
	default:
		return nil
	}
	parsedRef, hasRef, consumed, ok := tryParseWikilink(rest, embed, openLen)
	if !ok {
		return nil
	}
	block.Advance(consumed)
	if !hasRef {
		return gast.NewTextSegment(text.NewSegment(seg.Start, seg.Start+consumed))
	}
	return &inlineRefNode{Ref: parsedRef}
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
		if id = strings.TrimSpace(id); id != "" {
			return InlineRef{Kind: RefNote, ID: id, Label: firstNonEmpty(alias, id), Embed: embed, Raw: raw}, true, consumed, true
		}
	} else if id, matched := strings.CutPrefix(targetRaw, "issue:"); matched {
		if id = strings.TrimLeft(strings.TrimSpace(id), "#"); id != "" {
			return InlineRef{Kind: RefIssue, ID: id, Label: firstNonEmpty(alias, "#"+id), Embed: embed, Raw: raw}, true, consumed, true
		}
	} else if digits, matched := strings.CutPrefix(targetRaw, "#"); matched && digits != "" && allASCIIDigits(digits) {
		return InlineRef{Kind: RefIssueNumber, ID: digits, Label: firstNonEmpty(alias, "#"+digits), Embed: embed, Raw: raw}, true, consumed, true
	} else if id, matched := strings.CutPrefix(targetRaw, "channel:"); matched {
		if id = strings.TrimSpace(id); id != "" {
			return InlineRef{Kind: RefChannel, ID: id, Label: firstNonEmpty(alias, id), Embed: embed, Raw: raw}, true, consumed, true
		}
	} else if id, matched := strings.CutPrefix(targetRaw, "project:"); matched {
		if id = strings.TrimSpace(id); id != "" {
			return InlineRef{Kind: RefProject, ID: id, Label: firstNonEmpty(alias, id), Embed: embed, Raw: raw}, true, consumed, true
		}
	}

	return InlineRef{}, false, consumed, true
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func allASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

type hashIssueInlineParser struct{}

func (hashIssueInlineParser) Trigger() []byte { return []byte{'#'} }

func (hashIssueInlineParser) Parse(_ gast.Node, block text.Reader, pc parser.Context) gast.Node {
	if pc.IsInLinkLabel() {
		return nil
	}
	line, seg := block.PeekLine()
	if len(line) == 0 || line[0] != '#' {
		return nil
	}
	before := string(block.Source()[:seg.Start])
	if !isValidHashIssueBoundary(before, true) {
		return nil
	}
	digits, consumed, ok := tryParseHashIssue(string(line))
	if !ok {
		return nil
	}
	block.Advance(consumed)
	raw := "#" + digits
	return &inlineRefNode{
		Ref: InlineRef{
			Kind:  RefIssueNumber,
			ID:    digits,
			Label: raw,
			Raw:   raw,
		},
	}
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
