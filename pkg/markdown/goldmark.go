package markdown

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark"
	gast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// ParserOption configures a Parser.
type ParserOption func(*parserConfig)

type parserConfig struct {
	detectDisplayMath bool
}

// WithDisplayMath controls whether standalone `$$ ... $$` blocks are lifted into BlockMath nodes.
// Enabled by default.
func WithDisplayMath(enabled bool) ParserOption {
	return func(c *parserConfig) {
		c.detectDisplayMath = enabled
	}
}

// Parser bridges goldmark's CommonMark + GFM parser (tables, strikethrough, task lists, autolinks)
// into VibeValley's strongly-typed Document / Block / Inline AST.
//
// A Parser is safe for concurrent use across goroutines.
type Parser struct {
	md  goldmark.Markdown
	cfg parserConfig
}

var defaultParser = NewParser()

// NewParser creates a new GFM Parser.
func NewParser(opts ...ParserOption) *Parser {
	cfg := parserConfig{
		detectDisplayMath: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	var parserOpts []parser.Option
	parserOpts = append(parserOpts, parser.WithInlineParsers(
		util.Prioritized(mathInlineParser{}, 100),
	))
	if cfg.detectDisplayMath {
		parserOpts = append(parserOpts, parser.WithBlockParsers(
			util.Prioritized(mathBlockParser{}, 100),
		))
	}
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parserOpts...),
	)
	return &Parser{md: md, cfg: cfg}
}

// Parse parses GFM Markdown source using the default concurrency-safe Parser.
func Parse(src string) *Document {
	return defaultParser.Parse(src)
}

// ParseBlocks parses GFM Markdown source into a slice of typed Block nodes using the default Parser.
func ParseBlocks(src string) []Block {
	return defaultParser.ParseBlocks(src)
}

// ParseBytes parses GFM Markdown bytes using the default concurrency-safe Parser.
func ParseBytes(src []byte) *Document {
	return defaultParser.ParseBytes(src)
}

// Parse parses GFM Markdown source into a typed Document AST.
func (p *Parser) Parse(src string) *Document {
	return p.ParseBytes([]byte(src))
}

// ParseBlocks parses GFM Markdown source into a slice of typed Block nodes.
func (p *Parser) ParseBlocks(src string) []Block {
	return p.ParseBytes([]byte(src)).Blocks
}

// ParseBytes parses GFM Markdown bytes into a typed Document AST.
func (p *Parser) ParseBytes(src []byte) *Document {
	if len(src) == 0 {
		return &Document{}
	}
	return &Document{
		Blocks: p.parseBlocksWithContainers(src, 0),
	}
}

func (p *Parser) parseGoldmarkChunk(src []byte) []Block {
	if len(bytes.TrimSpace(src)) == 0 {
		return nil
	}
	prepped := escapePipesInTableCodeSpans(src)
	reader := text.NewReader(prepped)
	root := p.md.Parser().Parse(reader)
	return p.convertBlocks(root, prepped)
}

func (p *Parser) convertBlocks(parent gast.Node, src []byte) []Block {
	var blocks []Block
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		if b, ok := p.convertBlock(child, src); ok {
			blocks = append(blocks, b)
		}
	}
	return blocks
}

func (p *Parser) convertBlock(node gast.Node, src []byte) (Block, bool) {
	switch n := node.(type) {
	case *gast.Heading:
		return Block{
			Kind:    BlockHeading,
			Level:   n.Level,
			Inlines: p.convertInlines(n, src, false),
		}, true

	case *gast.Paragraph:
		if p.cfg.detectDisplayMath {
			if expr, ok := extractDisplayMathBlock(n, src); ok {
				return Block{
					Kind: BlockMath,
					Math: expr,
				}, true
			}
		}
		inlines := p.convertInlines(n, src, false)
		return Block{
			Kind:    BlockParagraph,
			Inlines: inlines,
		}, true

	case *gast.TextBlock:
		return Block{
			Kind:    BlockParagraph,
			Inlines: p.convertInlines(n, src, false),
		}, true

	case *mathBlockNode:
		expr := n.Expr
		if !n.singleLine {
			raw := strings.Join(n.lines, "")
			if n.extraPrefix != "" {
				if raw != "" {
					raw = n.extraPrefix + "\n" + raw
				} else {
					raw = n.extraPrefix
				}
			}
			if n.extraSuffix != "" {
				if raw != "" && !strings.HasSuffix(raw, "\n") {
					raw += "\n"
				}
				raw += n.extraSuffix
			}
			expr = strings.TrimSpace(raw)
		}
		return Block{
			Kind: BlockMath,
			Math: expr,
		}, true

	case *gast.FencedCodeBlock:
		info := ""
		if n.Info != nil {
			info = strings.TrimSpace(string(n.Info.Segment.Value(src)))
		}
		lang, meta := splitFenceInfo(info)
		lines := n.Lines()
		unclosed := lines.Len() > 0 && lines.At(lines.Len()-1).Stop >= len(src)
		return Block{
			Unclosed: unclosed,
			Kind:     BlockCodeBlock,
			Fenced:   true,
			Language: lang,
			Meta:     meta,
			Info:     info,
			Code:     readLinesContent(n, src),
		}, true

	case *gast.CodeBlock:
		return Block{
			Kind:   BlockCodeBlock,
			Fenced: false,
			Code:   readLinesContent(n, src),
		}, true

	case *gast.Blockquote:
		return Block{
			Kind:     BlockBlockquote,
			Children: p.convertBlocks(n, src),
		}, true

	case *gast.List:
		items := make([]ListItem, 0, n.ChildCount())
		for li := n.FirstChild(); li != nil; li = li.NextSibling() {
			if itemNode, ok := li.(*gast.ListItem); ok {
				items = append(items, p.convertListItem(itemNode, src))
			}
		}
		return Block{
			Kind:    BlockList,
			Ordered: n.IsOrdered(),
			Start:   n.Start,
			Tight:   n.IsTight,
			Items:   items,
		}, true

	case *extast.Table:
		return p.convertTable(n, src), true

	case *gast.ThematicBreak:
		return Block{Kind: BlockThematicBreak}, true

	case *gast.HTMLBlock:
		var buf bytes.Buffer
		lines := n.Lines()
		for i := 0; i < lines.Len(); i++ {
			seg := lines.At(i)
			buf.Write(seg.Value(src))
		}
		if n.HasClosure() {
			buf.Write(n.ClosureLine.Value(src))
		}
		return Block{
			Kind: BlockHTML,
			Raw:  buf.String(),
		}, true

	default:
		return Block{}, false
	}
}

func (p *Parser) convertListItem(item *gast.ListItem, src []byte) ListItem {
	li := ListItem{}
	if first := item.FirstChild(); first != nil {
		if cb, ok := first.FirstChild().(*extast.TaskCheckBox); ok {
			li.Task = true
			li.Checked = cb.IsChecked
		}
	}
	li.Blocks = p.convertBlocks(item, src)
	// Trim a single leading space right after a GFM task checkbox (`- [x] text`).
	if li.Task && len(li.Blocks) > 0 && len(li.Blocks[0].Inlines) > 0 && li.Blocks[0].Inlines[0].Kind == InlineText {
		li.Blocks[0].Inlines[0].Text = strings.TrimPrefix(li.Blocks[0].Inlines[0].Text, " ")
		if li.Blocks[0].Inlines[0].Text == "" {
			li.Blocks[0].Inlines = li.Blocks[0].Inlines[1:]
		}
	}
	return li
}

func (p *Parser) convertTable(t *extast.Table, src []byte) Block {
	aligns := make([]TableAlign, len(t.Alignments))
	for i, a := range t.Alignments {
		aligns[i] = mapTableAlign(a)
	}
	blk := Block{
		Kind:       BlockTable,
		Alignments: aligns,
	}
	for row := t.FirstChild(); row != nil; row = row.NextSibling() {
		switch r := row.(type) {
		case *extast.TableHeader:
			blk.Header = p.convertTableRowCells(r, aligns, src)
		case *extast.TableRow:
			blk.Rows = append(blk.Rows, p.convertTableRowCells(r, aligns, src))
		}
	}
	return blk
}

func (p *Parser) convertTableRowCells(row gast.Node, defaultAligns []TableAlign, src []byte) []TableCell {
	cells := make([]TableCell, 0, row.ChildCount())
	col := 0
	for c := row.FirstChild(); c != nil; c = c.NextSibling() {
		cellNode, ok := c.(*extast.TableCell)
		if !ok {
			continue
		}
		align := mapTableAlign(cellNode.Alignment)
		if align == AlignNone && col < len(defaultAligns) {
			align = defaultAligns[col]
		}
		cells = append(cells, TableCell{
			Align:   align,
			Inlines: p.convertInlines(cellNode, src, true),
		})
		col++
	}
	return cells
}

func mapTableAlign(a extast.Alignment) TableAlign {
	switch a {
	case extast.AlignLeft:
		return AlignLeft
	case extast.AlignCenter:
		return AlignCenter
	case extast.AlignRight:
		return AlignRight
	default:
		return AlignNone
	}
}

func (p *Parser) convertInlines(parent gast.Node, src []byte, inTableCell bool) []Inline {
	var out []Inline
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		p.appendInline(&out, child, src, inTableCell)
	}
	return out
}

func (p *Parser) appendInline(out *[]Inline, node gast.Node, src []byte, inTableCell bool) {
	switch n := node.(type) {
	case *gast.Text:
		val := string(n.Segment.Value(src))
		if val != "" {
			appendMergedText(out, val)
		}
		if n.HardLineBreak() {
			*out = append(*out, Inline{Kind: InlineHardBreak})
		} else if n.SoftLineBreak() {
			*out = append(*out, Inline{Kind: InlineSoftBreak})
		}

	case *gast.String:
		if len(n.Value) > 0 {
			appendMergedText(out, string(n.Value))
		}

	case *gast.CodeSpan:
		var buf strings.Builder
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if t, ok := c.(*gast.Text); ok {
				buf.Write(t.Segment.Value(src))
			} else if s, ok := c.(*gast.String); ok {
				buf.Write(s.Value)
			}
		}
		code := buf.String()
		if inTableCell {
			code = strings.ReplaceAll(code, `\|`, "|")
		}
		*out = append(*out, Inline{Kind: InlineCode, Text: code})

	case *mathInlineNode:
		*out = append(*out, Inline{
			Kind:    InlineMath,
			Text:    n.Expr,
			Display: n.Display,
		})

	case *gast.Emphasis:
		kind := InlineEmphasis
		if n.Level == 2 {
			kind = InlineStrong
		}
		*out = append(*out, Inline{
			Kind:     kind,
			Children: p.convertInlines(n, src, inTableCell),
		})

	case *extast.Strikethrough:
		*out = append(*out, Inline{
			Kind:     InlineStrikethrough,
			Children: p.convertInlines(n, src, inTableCell),
		})

	case *gast.Link:
		*out = append(*out, Inline{
			Kind:     InlineLink,
			URL:      string(n.Destination),
			Title:    string(n.Title),
			Children: p.convertInlines(n, src, inTableCell),
		})

	case *gast.AutoLink:
		urlStr := string(n.URL(src))
		labelStr := string(n.Label(src))
		*out = append(*out, Inline{
			Kind:     InlineLink,
			URL:      urlStr,
			AutoLink: true,
			Children: []Inline{{Kind: InlineText, Text: labelStr}},
		})

	case *gast.Image:
		children := p.convertInlines(n, src, inTableCell)
		*out = append(*out, Inline{
			Kind:     InlineImage,
			URL:      string(n.Destination),
			Title:    string(n.Title),
			Alt:      InlinesPlainText(children),
			Children: children,
		})

	case *gast.RawHTML:
		var buf bytes.Buffer
		for i := 0; i < n.Segments.Len(); i++ {
			seg := n.Segments.At(i)
			buf.Write(seg.Value(src))
		}
		raw := buf.String()
		if inTableCell && isHTMLBreakTag(raw) {
			*out = append(*out, Inline{Kind: InlineHardBreak})
			return
		}
		*out = append(*out, Inline{Kind: InlineRawHTML, Text: raw})

	case *extast.TaskCheckBox:
		// Consumed by convertListItem; do not emit duplicate inline text.
	}
}

func isHTMLBreakTag(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	return s == "<br>" || s == "<br/>" || s == "<br />"
}

func appendMergedText(out *[]Inline, s string) {
	if n := len(*out); n > 0 && (*out)[n-1].Kind == InlineText {
		(*out)[n-1].Text += s
		return
	}
	*out = append(*out, Inline{Kind: InlineText, Text: s})
}

func readLinesContent(n gast.Node, src []byte) string {
	lines := n.Lines()
	var buf bytes.Buffer
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		buf.Write(seg.Value(src))
	}
	return buf.String()
}

func splitFenceInfo(info string) (lang string, meta string) {
	if info == "" {
		return "", ""
	}
	idx := strings.IndexAny(info, " \t")
	if idx < 0 {
		return strings.ToLower(info), ""
	}
	return strings.ToLower(info[:idx]), strings.TrimSpace(info[idx+1:])
}

func extractDisplayMathBlock(p *gast.Paragraph, src []byte) (string, bool) {
	lines := p.Lines()
	if lines.Len() == 0 {
		return "", false
	}
	var buf bytes.Buffer
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		buf.Write(seg.Value(src))
	}
	raw := strings.TrimSpace(buf.String())
	if len(raw) < 4 || !strings.HasPrefix(raw, "$$") || !strings.HasSuffix(raw, "$$") {
		return "", false
	}
	inner := raw[2 : len(raw)-2]
	if strings.Contains(inner, "$$") {
		return "", false
	}
	return strings.TrimSpace(inner), true
}

// --- Custom Goldmark Math Parsers ---

var (
	kindMathInline = gast.NewNodeKind("VVMathInline")
	kindMathBlock  = gast.NewNodeKind("VVMathBlock")
)

type mathInlineNode struct {
	gast.BaseInline
	Expr    string
	Display bool
}

func (n *mathInlineNode) Dump(source []byte, level int) {
	gast.DumpHelper(n, source, level, map[string]string{"Expr": n.Expr}, nil)
}

func (n *mathInlineNode) Kind() gast.NodeKind { return kindMathInline }

type mathInlineParser struct{}

func (mathInlineParser) Trigger() []byte { return []byte{'$'} }

func (mathInlineParser) Parse(_ gast.Node, block text.Reader, _ parser.Context) gast.Node {
	line, _ := block.PeekLine()
	if len(line) == 0 || line[0] != '$' {
		return nil
	}
	expr, display, endIdx, ok := tryParseInlineMath(string(line), 0)
	if !ok {
		return nil
	}
	block.Advance(endIdx)
	return &mathInlineNode{Expr: expr, Display: display}
}

type mathBlockNode struct {
	gast.BaseBlock
	Expr        string
	lines       []string
	singleLine  bool
	extraPrefix string
	extraSuffix string
}

func (n *mathBlockNode) Dump(source []byte, level int) {
	gast.DumpHelper(n, source, level, map[string]string{"Expr": n.Expr}, nil)
}

func (n *mathBlockNode) Kind() gast.NodeKind { return kindMathBlock }

func (n *mathBlockNode) IsRaw() bool { return true }

type mathBlockParser struct{}

func (mathBlockParser) Trigger() []byte { return []byte{'$'} }

func (mathBlockParser) Open(_ gast.Node, reader text.Reader, _ parser.Context) (gast.Node, parser.State) {
	line, seg := reader.PeekLine()
	trimmed := strings.TrimSpace(string(line))
	if !strings.HasPrefix(trimmed, "$$") {
		return nil, parser.NoChildren
	}
	// Ensure leading indentation is at most 3 spaces (standard CommonMark block rule).
	indent := 0
	for indent < len(line) && line[indent] == ' ' {
		indent++
	}
	if indent > 3 {
		return nil, parser.NoChildren
	}
	rest := trimmed[2:]
	if strings.HasSuffix(rest, "$$") && len(rest) >= 2 {
		inner := rest[:len(rest)-2]
		if !strings.Contains(inner, "$$") {
			advanceLineBeforeNewline(reader, line, seg)
			return &mathBlockNode{
				Expr:       strings.TrimSpace(inner),
				singleLine: true,
			}, parser.NoChildren
		}
	}
	// Multi-line $$ block: open line is `$$` (optionally with trailing text).
	advanceLineBeforeNewline(reader, line, seg)
	return &mathBlockNode{
		extraPrefix: strings.TrimSpace(rest),
	}, parser.NoChildren
}

func (mathBlockParser) Continue(node gast.Node, reader text.Reader, _ parser.Context) parser.State {
	n := node.(*mathBlockNode)
	if n.singleLine {
		return parser.Close
	}
	line, seg := reader.PeekLine()
	trimmed := strings.TrimSpace(string(line))
	if trimmed == "$$" {
		advanceLineBeforeNewline(reader, line, seg)
		return parser.Close
	}
	if strings.HasSuffix(trimmed, "$$") && !strings.Contains(trimmed[:len(trimmed)-2], "$$") {
		n.extraSuffix = strings.TrimSpace(trimmed[:len(trimmed)-2])
		advanceLineBeforeNewline(reader, line, seg)
		return parser.Close
	}
	n.lines = append(n.lines, string(line))
	advanceLineBeforeNewline(reader, line, seg)
	return parser.Continue | parser.NoChildren
}

func advanceLineBeforeNewline(reader text.Reader, line []byte, seg text.Segment) {
	n := seg.Len()
	if len(line) > 0 && line[len(line)-1] == '\n' {
		n--
	}
	if n > 0 {
		reader.Advance(n)
	}
}

func (mathBlockParser) Close(_ gast.Node, _ text.Reader, _ parser.Context) {}

func (mathBlockParser) CanInterruptParagraph() bool { return true }

func (mathBlockParser) CanAcceptIndentedLine() bool { return true }
