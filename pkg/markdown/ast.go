package markdown

import "strings"

// String returns the canonical name of the block kind.
func (k BlockKind) String() string {
	switch k {
	case BlockParagraph:
		return "paragraph"
	case BlockHeading:
		return "heading"
	case BlockCodeBlock:
		return "codeBlock"
	case BlockBlockquote:
		return "blockquote"
	case BlockList:
		return "list"
	case BlockTable:
		return "table"
	case BlockThematicBreak:
		return "thematicBreak"
	case BlockHTML:
		return "html"
	case BlockMath:
		return "math"
	case BlockDetails:
		return "details"
	case BlockColumns:
		return "columns"
	default:
		return "unknown"
	}
}

// String returns the CSS/GFM alignment name.
func (a TableAlign) String() string {
	switch a {
	case AlignLeft:
		return "left"
	case AlignCenter:
		return "center"
	case AlignRight:
		return "right"
	default:
		return "none"
	}
}

// String returns the canonical name of the inline kind.
func (k InlineKind) String() string {
	switch k {
	case InlineText:
		return "text"
	case InlineCode:
		return "code"
	case InlineStrong:
		return "strong"
	case InlineEmphasis:
		return "emphasis"
	case InlineStrikethrough:
		return "strikethrough"
	case InlineLink:
		return "link"
	case InlineImage:
		return "image"
	case InlineSoftBreak:
		return "softBreak"
	case InlineHardBreak:
		return "hardBreak"
	case InlineRawHTML:
		return "rawHtml"
	case InlineMath:
		return "math"
	case InlineRefNode:
		return "ref"
	default:
		return "unknown"
	}
}

func (in Inline) writePlainText(b *strings.Builder) {
	switch in.Kind {
	case InlineText, InlineCode, InlineMath, InlineRawHTML:
		b.WriteString(in.Text)
	case InlineSoftBreak:
		b.WriteByte(' ')
	case InlineHardBreak:
		b.WriteByte('\n')
	case InlineImage:
		if in.Alt != "" {
			b.WriteString(in.Alt)
		} else {
			for _, ch := range in.Children {
				ch.writePlainText(b)
			}
		}
	case InlineRefNode:
		if in.Ref != nil {
			b.WriteString(in.Ref.Label)
		}
	default:
		for _, ch := range in.Children {
			ch.writePlainText(b)
		}
	}
}

// InlinesPlainText extracts the concatenated plain text of a slice of Inline nodes.
func inlinesPlainTextImpl(inlines []Inline) string {
	var b strings.Builder
	for _, in := range inlines {
		in.writePlainText(&b)
	}
	return b.String()
}
