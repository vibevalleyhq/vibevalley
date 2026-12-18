package rich

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/markdown"
)

type richInlineContext struct {
	palette    design.Palette
	props      VvMarkdownProps
	dir        *IssueDirectory
	seenIssues map[uint32]bool
	width      float32
	prevRune   rune
}

// renderRichInlines renders a slice of pkg/markdown.Inline nodes inside mygo/ui RichText so
// styled words, clickable `#N` issue chips, `@mention` pills, `[[note:...]]` cards,
// `file://` links, and standard links wrap naturally together on one baseline.
func renderRichInlines(
	p design.Palette,
	inlines []markdown.Inline,
	fontSize float32,
	lineHeight float32,
	weight int,
	color style.Color,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	width float32,
) {
	renderRichInlinesAligned(p, inlines, fontSize, lineHeight, weight, color, style.Start, props, dir, seenIssues, width)
}

func renderRichInlinesAligned(
	p design.Palette,
	inlines []markdown.Inline,
	fontSize float32,
	lineHeight float32,
	weight int,
	color style.Color,
	textAlign style.Alignment,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	width float32,
) {
	if len(inlines) == 0 {
		return
	}
	baseStyle := inlineStyle{
		fontSize:   fontSize,
		lineHeight: lineHeight,
		weight:     weight,
		isDoc:      props.Size.IsDoc(),
		color:      color,
	}
	if weight < 600 {
		baseStyle.letterSpacing = props.Size.BodyLetterSpacingPt()
	}

	myui.RichText(func() {
		ctx := &richInlineContext{
			palette:    p,
			props:      props,
			dir:        dir,
			seenIssues: seenIssues,
			width:      width,
		}
		walkRichInlines(ctx, inlines, baseStyle)
	}).Style(
		style.Width(style.Percent(100)),
		style.TextAlign(textAlign),
		design.FontSans(),
		style.FontSize(fontSize),
		style.FixedLineHeight(lineHeight),
		style.FontWeight(weight),
		style.TextColor(color),
	)
}

func walkRichInlines(ctx *richInlineContext, nodes []markdown.Inline, st inlineStyle) {
	for _, n := range nodes {
		renderRichInlineNode(ctx, n, st)
	}
}

func renderRichInlineNode(ctx *richInlineContext, n markdown.Inline, st inlineStyle) {
	switch n.Kind {
	case markdown.InlineText:
		renderRichInlineTextEntities(ctx, n.Text, st)
	case markdown.InlineRawHTML:
		renderRichInlineRawHTML(ctx, n.Text, st)
	case markdown.InlineCode:
		renderRichInlineCode(ctx, n.Text, st)
	case markdown.InlineMath:
		cst := st
		cst.code = true
		emitAutospacedText(n.Text, cst, ctx.palette, &ctx.prevRune)
	case markdown.InlineStrong:
		nst := st
		if nst.weight < 600 {
			nst.weight = 600
		} else {
			nst.weight = 700
		}
		walkRichInlines(ctx, n.Children, nst)
	case markdown.InlineEmphasis:
		nst := st
		nst.italic = true
		walkRichInlines(ctx, n.Children, nst)
	case markdown.InlineStrikethrough:
		nst := st
		nst.strike = true
		nst.color = ctx.palette.Muted
		walkRichInlines(ctx, n.Children, nst)
	case markdown.InlineLink:
		renderRichInlineLink(ctx, n, st)
	case markdown.InlineImage:
		renderMarkdownImageInline(ctx.palette, n.Alt, n.URL, ctx.props.BaseDir, ctx.props.OnAttachmentPress, ctx.props.OnImageCopy, ctx.props.OnImageShare, ctx.props.OnLinkPress, ctx.width)
		ctx.prevRune = 0
	case markdown.InlineRefNode:
		renderRichInlineRef(ctx, n.Ref, st)
	case markdown.InlineSoftBreak:
		renderRichInlineSoftBreak(ctx, st)
	case markdown.InlineHardBreak:
		emitInlineText("\n", st, ctx.palette, 0)
		ctx.prevRune = 0
	}
}

func renderRichInlineTextEntities(ctx *richInlineContext, text string, st inlineStyle) {
	for _, tok := range ScanInlineEntities(text, ctx.props.Mentions) {
		renderRichInlineEntityToken(ctx, tok, st)
	}
}

func renderRichInlineEntityToken(ctx *richInlineContext, tok InlineEntityToken, st inlineStyle) {
	switch tok.Kind {
	case InlineEntityText:
		if tok.Text != "" {
			emitAutospacedText(tok.Text, st, ctx.palette, &ctx.prevRune)
		}
	case InlineEntityIssue:
		compact := ctx.seenIssues[tok.IssueNumber]
		ctx.seenIssues[tok.IssueNumber] = true
		RenderIssueChip(ctx.palette, tok.IssueNumber, compact, ctx.dir, func(num uint32) {
			if ctx.props.OnIssuePress != nil {
				ctx.props.OnIssuePress(VvIssuePressEvent{Number: num})
			}
		})
		ctx.prevRune = 0
	case InlineEntityMention:
		renderMentionPill(ctx.palette, tok.MentionName, ctx.props.OnMentionPress)
		ctx.prevRune = 0
	case InlineEntityNote:
		renderNoteCardPill(ctx.palette, tok.NoteID, tok.NoteLabel, ctx.props.OnNotePress, ctx.props.OnLinkPress)
		ctx.prevRune = 0
	case InlineEntityFileLink:
		if tok.FileURL != nil {
			RenderFileLink(ctx.palette, *tok.FileURL, "", func(u string) {
				if ctx.props.OnLinkPress != nil {
					ctx.props.OnLinkPress(VvLinkPressEvent{URL: u})
				}
			})
		}
		ctx.prevRune = 0
	}
}

func renderRichInlineRawHTML(ctx *richInlineContext, raw string, st inlineStyle) {
	rawTag := strings.ToLower(strings.TrimSpace(raw))
	if rawTag == "<br>" || rawTag == "<br/>" || rawTag == "<br />" {
		emitInlineText("\n", st, ctx.palette, 0)
		ctx.prevRune = 0
		return
	}
	if raw != "" {
		emitAutospacedText(raw, st, ctx.palette, &ctx.prevRune)
	}
}

func renderRichInlineCode(ctx *richInlineContext, code string, st inlineStyle) {
	if ctx.props.OnLinkPress != nil {
		if parsed, ok := ResolveInlineCodeLocalFile(code, ctx.props.BaseDir); ok {
			RenderFileLink(ctx.palette, parsed, code, func(u string) {
				ctx.props.OnLinkPress(VvLinkPressEvent{URL: u})
			})
			ctx.prevRune = 0
			return
		}
	}
	cst := st
	cst.code = true
	emitAutospacedText(code, cst, ctx.palette, &ctx.prevRune)
}

func renderRichInlineLink(ctx *richInlineContext, n markdown.Inline, st inlineStyle) {
	label := markdown.InlinesPlainText(n.Children)
	if label == "" {
		label = n.URL
	}
	if parsed, ok := ParseMarkdownLocalFileURL(n.URL); ok {
		RenderFileLink(ctx.palette, parsed, label, func(u string) {
			if ctx.props.OnLinkPress != nil {
				ctx.props.OnLinkPress(VvLinkPressEvent{URL: u})
			}
		})
	} else {
		renderStandardLink(ctx.palette, label, n.URL, st, ctx.props.OnLinkPress)
	}
	ctx.prevRune = 0
}

func renderRichInlineRef(ctx *richInlineContext, ref *markdown.InlineRef, st inlineStyle) {
	if ref != nil {
		if ref.Kind == markdown.RefNote {
			renderNoteCardPill(ctx.palette, ref.ID, ref.Label, ctx.props.OnNotePress, ctx.props.OnLinkPress)
		} else {
			renderStandardLink(ctx.palette, ref.Label, ref.ID, st, ctx.props.OnLinkPress)
		}
	}
	ctx.prevRune = 0
}

func renderRichInlineSoftBreak(ctx *richInlineContext, st inlineStyle) {
	if ctx.props.PreserveLineBreaks {
		emitInlineText("\n", st, ctx.palette, 0)
		ctx.prevRune = 0
		return
	}
	emitInlineText(" ", st, ctx.palette, 0)
	ctx.prevRune = ' '
}
