package widgets

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// MarkdownBlockKind identifies a rendered Markdown block node.
type MarkdownBlockKind uint8

const (
	MDParagraph MarkdownBlockKind = iota
	MDHeading
	MDCodeBlock
	MDBlockQuote
	MDList
	MDTable
	MDThematicBreak
)

// MarkdownInlineKind identifies an inline run inside a Markdown block.
type MarkdownInlineKind uint8

const (
	MDText MarkdownInlineKind = iota
	MDStrong
	MDEmphasis
	MDCode
	MDStrikethrough
	MDLink
	MDSoftBreak
	MDHardBreak
)

// MarkdownInline is one styled inline segment.
type MarkdownInline struct {
	Kind MarkdownInlineKind
	Text string
	URL  string
}

// MarkdownListItem represents one bullet, ordered, or task list item.
type MarkdownListItem struct {
	Ordered bool
	Index   int
	Checked *bool
	Inlines []MarkdownInline
}

// MarkdownTable represents a GFM table block.
type MarkdownTable struct {
	Headers    [][]MarkdownInline
	Alignments []style.Alignment
	Rows       [][][]MarkdownInline
}

// MarkdownBlock is one structural block rendered by MarkdownView.
type MarkdownBlock struct {
	ID       string
	Revision uint64
	Kind     MarkdownBlockKind
	Level    int
	Language string
	Code     string
	Inlines  []MarkdownInline
	Children []MarkdownBlock
	Items    []MarkdownListItem
	Table    *MarkdownTable
}

// MarkdownDocument holds parsed stable blocks and optional streaming tail blocks.
type MarkdownDocument struct {
	StableBlocks []MarkdownBlock
	TailBlocks   []MarkdownBlock
}

// MarkdownParser parses raw Markdown text (and streaming flag) into a MarkdownDocument.
type MarkdownParser func(source string, streaming bool) MarkdownDocument

// MarkdownViewOptions configures the rich GPU MarkdownView widget.
type MarkdownViewOptions struct {
	Source    string
	Streaming bool
	Document  *MarkdownDocument
	Parser    MarkdownParser
	Highlight LineHighlighter
	Cache     *components.LayoutCache
	Width     float32
	OnLink    func(url string)
	OnCopy    func(code string)
}

// MarkdownView renders a rich GFM Markdown document on mygo/ui with retained LayoutCache
// for finalized blocks and incremental rendering for the active streaming tail.
func MarkdownView(p components.Palette, opts MarkdownViewOptions) myui.Element {
	var doc MarkdownDocument
	if opts.Document != nil {
		doc = *opts.Document
	} else if opts.Parser != nil {
		doc = opts.Parser(opts.Source, opts.Streaming)
	} else {
		doc = ParseMarkdown(opts.Source, opts.Streaming)
	}

	width := opts.Width
	if width <= 0 {
		width = 640
	}

	return myui.Column().Style(style.Gap(10), style.Width(width)).Children(func() {
		for i := range doc.StableBlocks {
			renderMarkdownBlock(p, doc.StableBlocks[i], width, opts)
		}
		for i := range doc.TailBlocks {
			renderMarkdownBlock(p, doc.TailBlocks[i], width, opts)
		}
	})
}

func renderMarkdownBlock(p components.Palette, b MarkdownBlock, width float32, opts MarkdownViewOptions) {
	switch b.Kind {
	case MDHeading:
		scale := headingScale(b.Level)
		weight := 600
		if b.Level <= 1 {
			weight = 700
		}
		font := components.TextFont{
			Family:     components.DefaultTypography.Sans,
			Size:       scale.Size,
			Weight:     weight,
			LineHeight: scale.LineHeight,
		}
		renderRetainedInlines(p, b.ID, b.Revision, b.Inlines, font, width, opts.Cache)

	case MDParagraph:
		font := components.TextFont{
			Family:     components.DefaultTypography.Sans,
			Size:       components.DefaultTypography.SizeBase.Size,
			Weight:     400,
			LineHeight: components.DefaultTypography.SizeBase.LineHeight,
		}
		renderRetainedInlines(p, b.ID, b.Revision, b.Inlines, font, width, opts.Cache)

	case MDCodeBlock:
		CodeBlock(p, CodeBlockOptions{
			Language:        b.Language,
			Code:            b.Code,
			Highlight:       opts.Highlight,
			ShowLineNumbers: true,
			OnCopy:          opts.OnCopy,
		})

	case MDBlockQuote:
		myui.Row().Style(style.Gap(10)).Children(func() {
			myui.Box().Style(style.Width(3), style.Background(p.Accent), style.Radius(1.5))
			myui.Column().Style(style.Grow(1), style.Gap(6)).Children(func() {
				innerW := max(float32(120), width-16)
				for i := range b.Children {
					renderMarkdownBlock(p, b.Children[i], innerW, opts)
				}
				if len(b.Children) == 0 && len(b.Inlines) > 0 {
					font := components.TextFont{
						Family:     components.DefaultTypography.Sans,
						Size:       components.DefaultTypography.SizeBase.Size,
						Italic:     true,
						LineHeight: components.DefaultTypography.SizeBase.LineHeight,
					}
					renderRetainedInlines(p, b.ID, b.Revision, b.Inlines, font, innerW, opts.Cache)
				}
			})
		})

	case MDList:
		myui.Column().Style(style.Gap(4), style.PaddingLeft(8)).Children(func() {
			font := components.TextFont{
				Family:     components.DefaultTypography.Sans,
				Size:       components.DefaultTypography.SizeBase.Size,
				LineHeight: components.DefaultTypography.SizeBase.LineHeight,
			}
			for i, item := range b.Items {
				it := item
				myui.Row().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
					marker := "•"
					markerColor := p.Muted
					if it.Checked != nil {
						if *it.Checked {
							marker = "☑"
							markerColor = p.Accent
						} else {
							marker = "☐"
						}
					} else if it.Ordered {
						marker = itoa(uint64(max(1, it.Index))) + "."
					}
					myui.Text(marker).Style(
						style.Width(20),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(components.DefaultTypography.SizeBase.Size),
						style.TextColor(markerColor),
						style.NoWrap(true),
					)
					renderRetainedInlines(p, b.ID+":li:"+itoa(uint64(i)), b.Revision, it.Inlines, font, max(float32(100), width-36), opts.Cache)
				})
			}
		})

	case MDTable:
		if b.Table == nil {
			return
		}
		myui.Column().Style(
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(components.DefaultRadii.MD),
			style.Overflow(style.Clip),
		).Children(func() {
			myui.Row().Style(style.Background(p.Side), style.PaddingX(8), style.PaddingY(6), style.Gap(8)).Children(func() {
				for _, hcell := range b.Table.Headers {
					myui.Text(inlinesPlainText(hcell)).Style(
						style.Grow(1),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(components.DefaultTypography.SizeSM.Size),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
				}
			})
			for _, r := range b.Table.Rows {
				components.Divider(p)
				myui.Row().Style(style.PaddingX(8), style.PaddingY(6), style.Gap(8)).Children(func() {
					for _, cell := range r {
						myui.Text(inlinesPlainText(cell)).Style(
							style.Grow(1),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(components.DefaultTypography.SizeSM.Size),
							style.TextColor(p.Ink),
						)
					}
				})
			}
		})

	case MDThematicBreak:
		myui.Box().Style(style.Height(1), style.MarginY(4), style.Width(style.Percent(100)), style.Background(p.LineStrong))
	}
}

func renderRetainedInlines(p components.Palette, nodeID string, rev uint64, inlines []MarkdownInline, font components.TextFont, width float32, cache *components.LayoutCache) {
	spans := inlinesToSpans(inlines, font, p)
	if len(spans) == 0 {
		return
	}
	if cache != nil && nodeID != "" {
		digestSrc := inlinesPlainText(inlines)
		shaped := cache.ShapeRichText(nodeID, rev, digestSrc, spans, font, width, p.Epoch)
		h := max(shaped.Height, font.Size*1.2)
		myui.Box().Style(style.Width(width), style.Height(h)).Draw(func(painter *myui.Painter, r myui.Rect) {
			shaped.Draw(painter, r.X, r.Y, p.Ink)
		})
		return
	}
	myui.RichText(func() {
		myui.Spans(spans)
	}).Selectable()
}

func inlinesToSpans(inlines []MarkdownInline, baseFont components.TextFont, p components.Palette) []myui.Span {
	spans := make([]myui.Span, 0, len(inlines))
	for _, in := range inlines {
		text := in.Text
		attrs := []style.Attr{
			style.Font(baseFont.Family),
			style.FontSize(baseFont.Size),
			style.TextColor(p.Ink),
		}
		if baseFont.Weight > 0 {
			attrs = append(attrs, style.FontWeight(baseFont.Weight))
		}
		if baseFont.Italic {
			attrs = append(attrs, style.Italic(true))
		}
		switch in.Kind {
		case MDStrong:
			attrs = append(attrs, style.FontWeight(600))
		case MDEmphasis:
			attrs = append(attrs, style.Italic(true))
		case MDCode:
			attrs = append(attrs,
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(max(11, baseFont.Size-1)),
				style.TextColor(p.Accent),
				style.Background(p.InlineCode),
				style.Radius(3),
				style.PaddingX(4),
			)
		case MDStrikethrough:
			attrs = append(attrs, style.Strikethrough(true), style.TextColor(p.Muted))
		case MDLink:
			attrs = append(attrs, style.TextColor(p.Link), style.Underline(true))
		case MDSoftBreak:
			text = " "
		case MDHardBreak:
			text = "\n"
		}
		spans = append(spans, myui.Span{
			Text:  text,
			Style: style.Of(attrs...),
		})
	}
	return spans
}

func inlinesPlainText(inlines []MarkdownInline) string {
	var b strings.Builder
	for _, in := range inlines {
		if in.Kind == MDSoftBreak {
			b.WriteByte(' ')
		} else if in.Kind == MDHardBreak {
			b.WriteByte('\n')
		} else {
			b.WriteString(in.Text)
		}
	}
	return b.String()
}

func headingScale(level int) components.TextScale {
	switch level {
	case 1:
		return components.DefaultTypography.Size2XL
	case 2:
		return components.DefaultTypography.SizeXL
	case 3:
		return components.DefaultTypography.SizeLG
	default:
		return components.DefaultTypography.SizeBase
	}
}
