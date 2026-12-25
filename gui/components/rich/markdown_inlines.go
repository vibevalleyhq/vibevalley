package rich

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/markdown"
)

type inlineStyle struct {
	fontSize      float32
	lineHeight    float32
	letterSpacing float32
	weight        int
	italic        bool
	strike        bool
	code          bool
	isDoc         bool
	color         style.Color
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
		rc := richInlineCtx{
			p:          p,
			props:      props,
			dir:        dir,
			seenIssues: seenIssues,
			width:      width,
		}
		rc.walk(inlines, baseStyle)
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

type richInlineCtx struct {
	p          design.Palette
	props      VvMarkdownProps
	dir        *IssueDirectory
	seenIssues map[uint32]bool
	width      float32
	prevRune   rune
}

func (rc *richInlineCtx) walk(nodes []markdown.Inline, st inlineStyle) {
	for _, n := range nodes {
		rc.emitNode(n, st)
	}
}

func (rc *richInlineCtx) emitNode(n markdown.Inline, st inlineStyle) {
	switch n.Kind {
	case markdown.InlineText:
		rc.emitTextTokens(n.Text, st)
	case markdown.InlineRawHTML:
		rawTag := strings.ToLower(strings.TrimSpace(n.Text))
		if rawTag == "<br>" || rawTag == "<br/>" || rawTag == "<br />" {
			emitInlineText("\n", st, rc.p, 0)
			rc.prevRune = 0
		} else if n.Text != "" {
			emitAutospacedText(n.Text, st, rc.p, &rc.prevRune)
		}
	case markdown.InlineCode:
		if rc.props.OnLinkPress != nil {
			if parsed, ok := ResolveInlineCodeLocalFile(n.Text, rc.props.BaseDir); ok {
				RenderFileLink(rc.p, parsed, n.Text, func(u string) {
					rc.props.OnLinkPress(VvLinkPressEvent{URL: u})
				})
				rc.prevRune = 0
				return
			}
		}
		cst := st
		cst.code = true
		emitAutospacedText(n.Text, cst, rc.p, &rc.prevRune)
	case markdown.InlineMath:
		cst := st
		cst.code = true
		emitAutospacedText(n.Text, cst, rc.p, &rc.prevRune)
	case markdown.InlineStrong:
		nst := st
		nst.weight = 600
		if st.weight >= 600 {
			nst.weight = 700
		}
		rc.walk(n.Children, nst)
	case markdown.InlineEmphasis:
		nst := st
		nst.italic = true
		rc.walk(n.Children, nst)
	case markdown.InlineStrikethrough:
		nst := st
		nst.strike = true
		nst.color = rc.p.Muted
		rc.walk(n.Children, nst)
	case markdown.InlineLink:
		rc.emitLinkNode(n, st)
	case markdown.InlineImage:
		renderMarkdownImageInline(rc.p, n.Alt, n.URL, rc.props.BaseDir, rc.props.OnAttachmentPress, rc.props.OnImageCopy, rc.props.OnImageShare, rc.props.OnLinkPress, rc.width)
		rc.prevRune = 0
	case markdown.InlineRefNode:
		if n.Ref != nil {
			if n.Ref.Kind == markdown.RefNote {
				renderNoteCardPill(rc.p, n.Ref.ID, n.Ref.Label, rc.props.OnNotePress, rc.props.OnLinkPress)
			} else {
				renderStandardLink(rc.p, n.Ref.Label, n.Ref.ID, st, rc.props.OnLinkPress)
			}
		}
		rc.prevRune = 0
	case markdown.InlineSoftBreak:
		if rc.props.PreserveLineBreaks {
			emitInlineText("\n", st, rc.p, 0)
			rc.prevRune = 0
			return
		}
		emitInlineText(" ", st, rc.p, 0)
		rc.prevRune = ' '
	case markdown.InlineHardBreak:
		emitInlineText("\n", st, rc.p, 0)
		rc.prevRune = 0
	}
}

func (rc *richInlineCtx) emitLinkNode(n markdown.Inline, st inlineStyle) {
	label := markdown.InlinesPlainText(n.Children)
	if label == "" {
		label = n.URL
	}
	if parsed, ok := ParseMarkdownLocalFileURL(n.URL); ok {
		RenderFileLink(rc.p, parsed, label, func(u string) {
			if rc.props.OnLinkPress != nil {
				rc.props.OnLinkPress(VvLinkPressEvent{URL: u})
			}
		})
	} else {
		renderStandardLink(rc.p, label, n.URL, st, rc.props.OnLinkPress)
	}
	rc.prevRune = 0
}

func (rc *richInlineCtx) emitTextTokens(text string, st inlineStyle) {
	for _, tok := range ScanInlineEntities(text, rc.props.Mentions) {
		switch tok.Kind {
		case InlineEntityText:
			if tok.Text != "" {
				emitAutospacedText(tok.Text, st, rc.p, &rc.prevRune)
			}
		case InlineEntityIssue:
			compact := rc.seenIssues[tok.IssueNumber]
			rc.seenIssues[tok.IssueNumber] = true
			RenderIssueChip(rc.p, tok.IssueNumber, compact, rc.dir, func(num uint32) {
				if rc.props.OnIssuePress != nil {
					rc.props.OnIssuePress(VvIssuePressEvent{Number: num})
				}
			})
			rc.prevRune = 0
		case InlineEntityMention:
			renderMentionPill(rc.p, tok.MentionName, rc.props.OnMentionPress)
			rc.prevRune = 0
		case InlineEntityNote:
			renderNoteCardPill(rc.p, tok.NoteID, tok.NoteLabel, rc.props.OnNotePress, rc.props.OnLinkPress)
			rc.prevRune = 0
		case InlineEntityFileLink:
			if tok.FileURL != nil {
				RenderFileLink(rc.p, *tok.FileURL, "", func(u string) {
					if rc.props.OnLinkPress != nil {
						rc.props.OnLinkPress(VvLinkPressEvent{URL: u})
					}
				})
			}
			rc.prevRune = 0
		}
	}
}

func renderMentionPill(p design.Palette, name string, onPress func(VvMentionPressEvent)) {
	display := "@" + name
	el := myui.ButtonBase().Style(
		style.PaddingX(4),
		style.PaddingY(1),
		style.Radius(4),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	).Label(display)
	if onPress != nil {
		n := name
		el = el.OnClick(func() {
			onPress(VvMentionPressEvent{Name: n})
		})
	}
	el.Children(func() {
		design.Text(display, design.RoleBody, p,
			style.FontSize(design.DefaultTypography.SizeSM.Size),
			style.FontWeight(design.FontWeightMedium),
			style.TextColor(p.Accent),
			style.NoWrap(true),
		)
	})
}

func renderNoteCardPill(
	p design.Palette,
	noteID, label string,
	onNotePress func(VvNotePressEvent),
	onLinkPress func(VvLinkPressEvent),
) {
	urlStr := "/notes/" + noteID
	el := myui.ButtonBase().Style(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.PaddingX(6),
		style.PaddingY(1),
		style.MarginX(2),
		style.Radius(4),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	).Label(label).Tooltip(urlStr).OnClick(func() {
		if onNotePress != nil {
			onNotePress(VvNotePressEvent{ID: noteID, Label: label, URL: urlStr})
		}
		if onLinkPress != nil {
			onLinkPress(VvLinkPressEvent{URL: urlStr})
		}
	})
	el.Children(func() {
		design.Icon("note", 11, p.Muted)
		design.Text(label, design.RoleCaption, p, style.TextColor(p.Ink), style.NoWrap(true))
	})
}

func renderStandardLink(
	p design.Palette,
	label, href string,
	st inlineStyle,
	onLinkPress func(VvLinkPressEvent),
) {
	attrs := []style.Attr{
		style.FontSize(st.fontSize),
		style.FontWeight(st.weight),
		style.TextColor(p.Link),
		style.Underline(true),
		style.DecorationColor(p.Link.Alpha(0.45)),
		style.Hover(style.Background(p.Hover)),
	}
	if onLinkPress != nil {
		attrs = append(attrs, style.Cursor(style.CursorPointer))
	}
	if st.italic {
		attrs = append(attrs, style.Italic(true))
	}
	if st.strike {
		attrs = append(attrs, style.Strikethrough(true))
	}
	if st.lineHeight > 0 {
		attrs = append(attrs, style.FixedLineHeight(st.lineHeight))
	}
	el := design.Text(label, design.RoleBody, p, attrs...).Label(label).Tooltip(href)
	if onLinkPress != nil {
		u := href
		el.OnClick(func() {
			onLinkPress(VvLinkPressEvent{URL: u})
		})
	}
}
