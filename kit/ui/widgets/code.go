package widgets

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// CodeToken is one syntax-highlighted run inside a code line.
type CodeToken struct {
	Text      string
	Color     style.Color
	Bold      bool
	Italic    bool
	Underline bool
}

// CodeLine is one highlighted line of source code.
type CodeLine struct {
	Number int
	Tokens []CodeToken
}

// LineHighlighter turns raw source code into highlighted CodeLines for a language and theme.
type LineHighlighter func(lang, code string, dark bool) []CodeLine

// PlainCodeLines produces unhighlighted CodeLines as a fallback when no syntax highlighter is supplied.
func PlainCodeLines(code string, fg style.Color) []CodeLine {
	raw := strings.Split(code, "\n")
	lines := make([]CodeLine, len(raw))
	for i, text := range raw {
		lines[i] = CodeLine{
			Number: i + 1,
			Tokens: []CodeToken{{Text: text, Color: fg}},
		}
	}
	return lines
}

// CodeBlockOptions configures the CodeBlock widget.
type CodeBlockOptions struct {
	Language        string
	Code            string
	Lines           []CodeLine
	Highlight       LineHighlighter
	ShowLineNumbers bool
	StartLine       int
	FoldLines       int
	Wrap            bool
	OnCopy          func(code string)
}

// CodeBlock renders a syntax-highlighted code block calibrated to VibeValley's original
// VvCodeBlock: hairline header with `lang · N lines`, wrap toggle, copy button with feedback,
// 12pt/18pt mono body, optional starting line offset, and collapsible fold for long blocks.
func CodeBlock(p components.Palette, opts CodeBlockOptions) myui.Element {
	lines := opts.Lines
	if lines == nil {
		if opts.Highlight != nil {
			lines = opts.Highlight(opts.Language, opts.Code, p.Dark)
		} else if opts.Language != "" {
			lines = ShikiHighlight(opts.Language, opts.Code, p.Dark)
		} else {
			lines = PlainCodeLines(opts.Code, p.CodeInk)
		}
	}
	startLine := max(1, opts.StartLine)
	totalLines := len(lines)
	langLabel := strings.TrimSpace(opts.Language)
	headerText := fmt.Sprintf("%d lines", totalLines)
	if totalLines == 1 {
		headerText = "1 line"
	}
	if langLabel != "" {
		headerText = langLabel + " · " + headerText
	}

	canFold := opts.FoldLines > 0 && totalLines > opts.FoldLines
	folded := myui.NewSignal(canFold)
	wrapped := myui.NewSignal(opts.Wrap)
	copied := myui.NewSignal(false)

	return myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Background(p.CodeBg),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(components.DefaultRadii.LG),
		style.Overflow(style.Clip),
	).Children(func() {
		// Calibrated header bar with bottom hairline border (`lang · N lines`, Wrap toggle, Copy)
		myui.Row().Style(
			style.Width(style.Percent(100)),
			style.Padding(5, 8, 4, 10),
			style.Gap(6),
			style.Align(style.Center),
			style.Background(p.CodeBg),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Text(headerText).Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11),
				style.FontWeight(400),
				style.TextColor(p.Muted),
				style.NoWrap(true),
			)
			myui.ButtonBase().
				Label("code-wrap").
				Style(
					style.Padding(2, 6, 2, 6),
					style.Radius(4),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					wrapped.Update(func(v bool) bool { return !v })
				}).
				Children(func() {
					myui.Text(func() string {
						if wrapped.Get() {
							return "Unwrap"
						}
						return "Wrap"
					}).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(func() style.Color {
							if wrapped.Get() {
								return p.Ink
							}
							return p.Muted
						}),
						style.NoWrap(true),
					)
				})
			myui.ButtonBase().
				Label("Copy code").
				Tooltip("Copy code").
				Style(
					style.Width(22),
					style.Height(20),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(4),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					copied.Set(true)
					if opts.OnCopy != nil {
						opts.OnCopy(opts.Code)
					}
				}).
				Children(func() {
					myui.Dynamic(func() {
						if copied.Get() {
							components.Icon("check", 12, p.OkInk)
						} else {
							components.Icon("copy", 12, p.Muted)
						}
					})
				})
		})

		myui.Dynamic(func() {
			isFolded := canFold && folded.Get()
			isWrapped := wrapped.Get()
			visible := lines
			if isFolded && len(visible) > opts.FoldLines {
				visible = visible[:opts.FoldLines]
			}
			renderLines := func() {
				myui.Column().Style(
					style.Width(style.Percent(100)),
					style.Padding(8, 10, 8, 10),
					style.Gap(0),
				).Children(func() {
					for idx, line := range visible {
						l := line
						lineNum := l.Number
						if startLine > 1 {
							lineNum = startLine + idx
						}
						myui.Row().Style(style.Gap(10), style.Align(style.Start), style.Width(style.Percent(100))).Children(func() {
							if opts.ShowLineNumbers {
								myui.Text(itoa(uint64(lineNum))).Style(
									style.Width(32),
									style.NoShrink(true),
									style.TextAlign(style.End),
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(11.5),
									style.FixedLineHeight(18),
									style.TextColor(p.Faint),
									style.NoWrap(true),
								)
							}
							spans := make([]myui.Span, 0, len(l.Tokens))
							for _, tok := range l.Tokens {
								fg := tok.Color
								if fg.A == 0 {
									fg = p.CodeInk
								}
								attrs := []style.Attr{
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(12),
									style.FixedLineHeight(18),
									style.TextColor(fg),
								}
								if tok.Bold {
									attrs = append(attrs, style.FontWeight(600))
								}
								if tok.Italic {
									attrs = append(attrs, style.Italic(true))
								}
								if tok.Underline {
									attrs = append(attrs, style.Underline(true))
								}
								spans = append(spans, myui.Span{
									Text:  tok.Text,
									Style: style.Of(attrs...),
								})
							}
							if len(spans) == 0 {
								spans = append(spans, myui.Span{
									Text: " ",
									Style: style.Of(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(12),
										style.FixedLineHeight(18),
										style.TextColor(p.CodeInk),
									),
								})
							}
							rtAttrs := []style.Attr{
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.FixedLineHeight(18),
							}
							if !isWrapped {
								rtAttrs = append(rtAttrs, style.NoWrap(true))
							}
							myui.RichText(func() {
								myui.Spans(spans)
							}).Style(rtAttrs...).PreserveSpaces().Selectable()
						})
					}
				})
			}
			if isWrapped {
				renderLines()
			} else {
				myui.ScrollView().Style(
					style.Width(style.Percent(100)),
					style.Overflow(style.Scroll),
				).Children(renderLines)
			}
		})

		if canFold {
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Padding(4, 8, 6, 8),
				style.BorderWidth(1, 0, 0, 0),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.ButtonBase().
					Label("code-more").
					Style(
						style.Padding(2, 6, 2, 6),
						style.Radius(4),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						folded.Update(func(v bool) bool { return !v })
					}).
					Children(func() {
						myui.Text(func() string {
							if folded.Get() {
								return fmt.Sprintf("Show more (+%d lines)", totalLines-opts.FoldLines)
							}
							return "Show less"
						}).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
					})
			})
		}
	})
}

// DiffLineKind classifies a single line in a DiffView.
type DiffLineKind uint8

const (
	DiffContext DiffLineKind = iota
	DiffAdded
	DiffRemoved
	DiffHunkHeader
)

// DiffLine represents one row in a unified or split diff.
type DiffLine struct {
	Kind    DiffLineKind
	OldLine int
	NewLine int
	Text    string
}

// DiffMode selects unified or split side-by-side rendering.
type DiffMode uint8

const (
	DiffUnified DiffMode = iota
	DiffSplit
)

// DiffViewOptions configures the DiffView widget.
type DiffViewOptions struct {
	Title string
	Mode  DiffMode
	Lines []DiffLine
}

// ComputeLineDiff computes a clean deterministic line diff (LCS-based) between oldText and newText.
func ComputeLineDiff(oldText, newText string) []DiffLine {
	a := splitLinesKeepNonEmpty(oldText)
	b := splitLinesKeepNonEmpty(newText)
	m, n := len(a), len(b)

	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	out := make([]DiffLine, 0, m+n)
	i, j := 0, 0
	for i < m && j < n {
		if a[i] == b[j] {
			out = append(out, DiffLine{Kind: DiffContext, OldLine: i + 1, NewLine: j + 1, Text: a[i]})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			out = append(out, DiffLine{Kind: DiffRemoved, OldLine: i + 1, Text: a[i]})
			i++
		} else {
			out = append(out, DiffLine{Kind: DiffAdded, NewLine: j + 1, Text: b[j]})
			j++
		}
	}
	for i < m {
		out = append(out, DiffLine{Kind: DiffRemoved, OldLine: i + 1, Text: a[i]})
		i++
	}
	for j < n {
		out = append(out, DiffLine{Kind: DiffAdded, NewLine: j + 1, Text: b[j]})
		j++
	}
	return out
}

func splitLinesKeepNonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// DiffView renders a GPU-accelerated unified or split code diff widget.
func DiffView(p components.Palette, opts DiffViewOptions) myui.Element {
	return myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(components.DefaultRadii.MD),
		style.Overflow(style.Clip),
	).Children(func() {
		if opts.Title != "" {
			myui.Row().Style(
				style.Height(28),
				style.PaddingX(10),
				style.Gap(6),
				style.Align(style.Center),
				style.Background(p.Side),
			).Children(func() {
				components.Icon("diff", 14, p.Muted)
				myui.Text(opts.Title).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(components.DefaultTypography.SizeXS.Size),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
			})
			components.Divider(p)
		}
		for _, line := range opts.Lines {
			l := line
			rowBg := style.Transparent
			prefix := " "
			prefixColor := p.Faint
			switch l.Kind {
			case DiffAdded:
				rowBg = p.AddedBg
				prefix = "+"
				prefixColor = p.OkInk
			case DiffRemoved:
				rowBg = p.RemovedBg
				prefix = "-"
				prefixColor = p.Berry
			case DiffHunkHeader:
				rowBg = p.Side
				prefix = "@"
				prefixColor = p.Water
			}
			myui.Row().Style(
				style.PaddingX(8),
				style.PaddingY(2),
				style.Gap(8),
				style.Align(style.Center),
				style.Background(rowBg),
			).Children(func() {
				oldStr, newStr := "", ""
				if l.OldLine > 0 {
					oldStr = itoa(uint64(l.OldLine))
				}
				if l.NewLine > 0 {
					newStr = itoa(uint64(l.NewLine))
				}
				myui.Text(oldStr).Style(
					style.Width(28),
					style.TextAlign(style.End),
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(components.DefaultTypography.Size2XS.Size),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
				myui.Text(newStr).Style(
					style.Width(28),
					style.TextAlign(style.End),
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(components.DefaultTypography.Size2XS.Size),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
				myui.Text(prefix).Style(
					style.Width(12),
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(components.DefaultTypography.SizeXS.Size),
					style.TextColor(prefixColor),
					style.NoWrap(true),
				)
				myui.Text(l.Text).Style(
					style.Grow(1),
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(components.DefaultTypography.SizeXS.Size),
					style.TextColor(p.Ink),
				).PreserveSpaces().Selectable()
			})
		}
	})
}
