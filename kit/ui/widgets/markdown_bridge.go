package widgets

import (
	"strings"

	"github.com/egoist/mygo/style"
	"vibevalley.dev/vibevalley/kit/markdown"
)

// ParseMarkdown parses GFM Markdown via kit/markdown's O(n) streaming boundary scanner
// and goldmark GFM AST bridge into a MarkdownDocument for GPU rendering.
func ParseMarkdown(source string, streaming bool) MarkdownDocument {
	if !streaming {
		doc := markdown.Parse(source)
		return MarkdownDocument{
			StableBlocks: convertMarkdownBlocks(doc.Blocks, "s"),
		}
	}
	stableSrc, tailSrc, _ := markdown.SplitStable(source)
	var out MarkdownDocument
	if stableSrc != "" {
		out.StableBlocks = convertMarkdownBlocks(markdown.Parse(stableSrc).Blocks, "s")
	}
	if tailSrc != "" {
		out.TailBlocks = convertMarkdownBlocks(markdown.Parse(tailSrc).Blocks, "t")
	}
	return out
}

func convertMarkdownBlocks(blocks []markdown.Block, prefix string) []MarkdownBlock {
	out := make([]MarkdownBlock, 0, len(blocks))
	for i, b := range blocks {
		id := prefix + "-" + itoa(uint64(i))
		switch b.Kind {
		case markdown.BlockHeading:
			out = append(out, MarkdownBlock{
				ID:      id,
				Kind:    MDHeading,
				Level:   b.Level,
				Inlines: flattenMarkdownInlines(b.Inlines),
			})
		case markdown.BlockParagraph:
			out = append(out, MarkdownBlock{
				ID:      id,
				Kind:    MDParagraph,
				Inlines: flattenMarkdownInlines(b.Inlines),
			})
		case markdown.BlockCodeBlock:
			out = append(out, MarkdownBlock{
				ID:       id,
				Kind:     MDCodeBlock,
				Language: b.Language,
				Code:     strings.TrimSuffix(b.Code, "\n"),
			})
		case markdown.BlockBlockquote:
			out = append(out, MarkdownBlock{
				ID:       id,
				Kind:     MDBlockQuote,
				Children: convertMarkdownBlocks(b.Children, id+"-q"),
			})
		case markdown.BlockList:
			items := make([]MarkdownListItem, 0, len(b.Items))
			startIdx := b.Start
			if startIdx <= 0 {
				startIdx = 1
			}
			for j, it := range b.Items {
				var checked *bool
				if it.Task {
					v := it.Checked
					checked = &v
				}
				var inlines []MarkdownInline
				for _, childBlk := range it.Blocks {
					if len(inlines) > 0 {
						inlines = append(inlines, MarkdownInline{Kind: MDSoftBreak})
					}
					inlines = append(inlines, flattenMarkdownInlines(childBlk.Inlines)...)
				}
				items = append(items, MarkdownListItem{
					Ordered: b.Ordered,
					Index:   startIdx + j,
					Checked: checked,
					Inlines: inlines,
				})
			}
			out = append(out, MarkdownBlock{
				ID:    id,
				Kind:  MDList,
				Items: items,
			})
		case markdown.BlockTable:
			tbl := &MarkdownTable{
				Alignments: make([]style.Alignment, len(b.Alignments)),
				Headers:    make([][]MarkdownInline, len(b.Header)),
				Rows:       make([][][]MarkdownInline, len(b.Rows)),
			}
			for j, a := range b.Alignments {
				switch a {
				case markdown.AlignCenter:
					tbl.Alignments[j] = style.Center
				case markdown.AlignRight:
					tbl.Alignments[j] = style.End
				default:
					tbl.Alignments[j] = style.Start
				}
			}
			for j, hc := range b.Header {
				tbl.Headers[j] = flattenMarkdownInlines(hc.Inlines)
			}
			for rIdx, row := range b.Rows {
				cells := make([][]MarkdownInline, len(row))
				for cIdx, cell := range row {
					cells[cIdx] = flattenMarkdownInlines(cell.Inlines)
				}
				tbl.Rows[rIdx] = cells
			}
			out = append(out, MarkdownBlock{
				ID:    id,
				Kind:  MDTable,
				Table: tbl,
			})
		case markdown.BlockThematicBreak:
			out = append(out, MarkdownBlock{
				ID:   id,
				Kind: MDThematicBreak,
			})
		case markdown.BlockMath:
			out = append(out, MarkdownBlock{
				ID:       id,
				Kind:     MDCodeBlock,
				Language: "math",
				Code:     b.Math,
			})
		case markdown.BlockHTML:
			out = append(out, MarkdownBlock{
				ID:       id,
				Kind:     MDCodeBlock,
				Language: "html",
				Code:     strings.TrimSuffix(b.Raw, "\n"),
			})
		}
	}
	return out
}

func flattenMarkdownInlines(inlines []markdown.Inline) []MarkdownInline {
	out := make([]MarkdownInline, 0, len(inlines))
	var walk func(nodes []markdown.Inline, inherited MarkdownInlineKind, url string)
	walk = func(nodes []markdown.Inline, inherited MarkdownInlineKind, url string) {
		for _, n := range nodes {
			switch n.Kind {
			case markdown.InlineText, markdown.InlineRawHTML:
				out = append(out, MarkdownInline{Kind: inherited, Text: n.Text, URL: url})
			case markdown.InlineCode, markdown.InlineMath:
				out = append(out, MarkdownInline{Kind: MDCode, Text: n.Text, URL: url})
			case markdown.InlineStrong:
				walk(n.Children, MDStrong, url)
			case markdown.InlineEmphasis:
				walk(n.Children, MDEmphasis, url)
			case markdown.InlineStrikethrough:
				walk(n.Children, MDStrikethrough, url)
			case markdown.InlineLink:
				walk(n.Children, MDLink, n.URL)
			case markdown.InlineImage:
				alt := n.Alt
				if alt == "" {
					alt = n.URL
				}
				out = append(out, MarkdownInline{Kind: MDLink, Text: alt, URL: n.URL})
			case markdown.InlineSoftBreak:
				out = append(out, MarkdownInline{Kind: MDSoftBreak})
			case markdown.InlineHardBreak:
				out = append(out, MarkdownInline{Kind: MDHardBreak})
			case markdown.InlineRefNode:
				if n.Ref != nil {
					out = append(out, MarkdownInline{Kind: MDLink, Text: n.Ref.Label, URL: n.Ref.ID})
				}
			}
		}
	}
	walk(inlines, MDText, "")
	return out
}
