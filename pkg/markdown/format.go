package markdown

import "strings"

// InlinesToMarkdown serializes a slice of Inline AST nodes back into Markdown syntax.
func inlinesToMarkdownImpl(inlines []Inline) string {
	var b strings.Builder
	writeInlinesMarkdown(&b, inlines)
	return b.String()
}

// TableCellToMarkdown serializes a table cell's inlines into GFM pipe-table cell syntax,
// turning line breaks into `<br>` and escaping unescaped `|` as `\|`.
func tableCellToMarkdown(inlines []Inline) string {
	raw := InlinesToMarkdown(inlines)
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\n", "<br>")
	return escapeTableCellPipes(raw)
}

func writeInlinesMarkdown(b *strings.Builder, inlines []Inline) {
	for _, in := range inlines {
		switch in.Kind {
		case InlineText:
			b.WriteString(in.Text)
		case InlineCode:
			writeCodeSpan(b, in.Text)
		case InlineStrong:
			b.WriteString("**")
			writeInlinesMarkdown(b, in.Children)
			b.WriteString("**")
		case InlineEmphasis:
			b.WriteByte('*')
			writeInlinesMarkdown(b, in.Children)
			b.WriteByte('*')
		case InlineStrikethrough:
			b.WriteString("~~")
			writeInlinesMarkdown(b, in.Children)
			b.WriteString("~~")
		case InlineLink:
			if in.AutoLink {
				label := InlinesPlainText(in.Children)
				if label != "" {
					b.WriteString(label)
				} else {
					b.WriteString(in.URL)
				}
				continue
			}
			b.WriteByte('[')
			writeInlinesMarkdown(b, in.Children)
			b.WriteString("](")
			b.WriteString(in.URL)
			if in.Title != "" {
				b.WriteString(` "`)
				b.WriteString(strings.ReplaceAll(in.Title, `"`, `\"`))
				b.WriteByte('"')
			}
			b.WriteByte(')')
		case InlineImage:
			b.WriteString("![")
			if len(in.Children) > 0 {
				writeInlinesMarkdown(b, in.Children)
			} else {
				b.WriteString(in.Alt)
			}
			b.WriteString("](")
			b.WriteString(in.URL)
			if in.Title != "" {
				b.WriteString(` "`)
				b.WriteString(strings.ReplaceAll(in.Title, `"`, `\"`))
				b.WriteByte('"')
			}
			b.WriteByte(')')
		case InlineSoftBreak:
			b.WriteByte('\n')
		case InlineHardBreak:
			b.WriteByte('\n')
		case InlineRawHTML:
			b.WriteString(in.Text)
		case InlineMath:
			if in.Display {
				b.WriteString("$$")
				b.WriteString(in.Text)
				b.WriteString("$$")
			} else {
				b.WriteByte('$')
				b.WriteString(in.Text)
				b.WriteByte('$')
			}
		case InlineRefNode:
			if in.Ref != nil {
				b.WriteString(in.Ref.ToMarkdown())
			}
		}
	}
}

func escapeTableCellPipes(s string) string {
	if !strings.ContainsRune(s, '|') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i := 0; i < len(s); i++ {
		if s[i] == '|' && !isPrecededByOddBackslashes(s, i) {
			b.WriteString(`\|`)
		} else {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
