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
		var prevRune rune
		var walk func(nodes []markdown.Inline, st inlineStyle)
		walk = func(nodes []markdown.Inline, st inlineStyle) {
			for _, n := range nodes {
				switch n.Kind {
				case markdown.InlineText:
					tokens := ScanInlineEntities(n.Text, props.Mentions)
					for _, tok := range tokens {
						switch tok.Kind {
						case InlineEntityText:
							if tok.Text != "" {
								emitAutospacedText(tok.Text, st, p, &prevRune)
							}
						case InlineEntityIssue:
							compact := seenIssues[tok.IssueNumber]
							seenIssues[tok.IssueNumber] = true
							RenderIssueChip(p, tok.IssueNumber, compact, dir, func(num uint32) {
								if props.OnIssuePress != nil {
									props.OnIssuePress(VvIssuePressEvent{Number: num})
								}
							})
							prevRune = 0
						case InlineEntityMention:
							renderMentionPill(p, tok.MentionName, props.OnMentionPress)
							prevRune = 0
						case InlineEntityNote:
							renderNoteCardPill(p, tok.NoteID, tok.NoteLabel, props.OnNotePress, props.OnLinkPress)
							prevRune = 0
						case InlineEntityFileLink:
							if tok.FileURL != nil {
								RenderFileLink(p, *tok.FileURL, "", func(u string) {
									if props.OnLinkPress != nil {
										props.OnLinkPress(VvLinkPressEvent{URL: u})
									}
								})
							}
							prevRune = 0
						}
					}

				case markdown.InlineRawHTML:
					rawTag := strings.ToLower(strings.TrimSpace(n.Text))
					if rawTag == "<br>" || rawTag == "<br/>" || rawTag == "<br />" {
						emitInlineText("\n", st, p, 0)
						prevRune = 0
					} else if n.Text != "" {
						emitAutospacedText(n.Text, st, p, &prevRune)
					}

				case markdown.InlineCode:
					if props.OnLinkPress != nil {
						if parsed, ok := ResolveInlineCodeLocalFile(n.Text, props.BaseDir); ok {
							RenderFileLink(p, parsed, n.Text, func(u string) {
								props.OnLinkPress(VvLinkPressEvent{URL: u})
							})
							prevRune = 0
							continue
						}
					}
					cst := st
					cst.code = true
					emitAutospacedText(n.Text, cst, p, &prevRune)

				case markdown.InlineMath:
					cst := st
					cst.code = true
					emitAutospacedText(n.Text, cst, p, &prevRune)

				case markdown.InlineStrong:
					nst := st
					if nst.weight < 600 {
						nst.weight = 600
					} else {
						nst.weight = 700
					}
					walk(n.Children, nst)

				case markdown.InlineEmphasis:
					nst := st
					nst.italic = true
					walk(n.Children, nst)

				case markdown.InlineStrikethrough:
					nst := st
					nst.strike = true
					nst.color = p.Muted
					walk(n.Children, nst)

				case markdown.InlineLink:
					label := markdown.InlinesPlainText(n.Children)
					if label == "" {
						label = n.URL
					}
					if parsed, ok := ParseMarkdownLocalFileURL(n.URL); ok {
						RenderFileLink(p, parsed, label, func(u string) {
							if props.OnLinkPress != nil {
								props.OnLinkPress(VvLinkPressEvent{URL: u})
							}
						})
					} else {
						renderStandardLink(p, label, n.URL, st, props.OnLinkPress)
					}
					prevRune = 0

				case markdown.InlineImage:
					renderMarkdownImageInline(p, n.Alt, n.URL, props.BaseDir, props.OnAttachmentPress, props.OnImageCopy, props.OnImageShare, props.OnLinkPress, width)
					prevRune = 0

				case markdown.InlineRefNode:
					if n.Ref != nil {
						if n.Ref.Kind == markdown.RefNote {
							renderNoteCardPill(p, n.Ref.ID, n.Ref.Label, props.OnNotePress, props.OnLinkPress)
						} else {
							renderStandardLink(p, n.Ref.Label, n.Ref.ID, st, props.OnLinkPress)
						}
					}
					prevRune = 0

				case markdown.InlineSoftBreak:
					if props.PreserveLineBreaks {
						emitInlineText("\n", st, p, 0)
						prevRune = 0
						continue
					}
					emitInlineText(" ", st, p, 0)
					prevRune = ' '

				case markdown.InlineHardBreak:
					emitInlineText("\n", st, p, 0)
					prevRune = 0
				}
			}
		}

		walk(inlines, baseStyle)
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
		design.Icon("notes", 11, p.Muted)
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
