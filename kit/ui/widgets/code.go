package widgets

import (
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
	OnCopy          func(code string)
}

// CodeBlock renders a syntax-highlighted code block with header, language badge, copy button, and line gutter.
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
	langLabel := opts.Language
	if langLabel == "" {
		langLabel = "text"
	}

	return myui.Column().Style(
		style.Background(p.CodeBg),
		style.BorderWidth(1),
		style.BorderColor(p.ShellBorder),
		style.Radius(components.DefaultRadii.LG),
		style.Overflow(style.Clip),
	).Children(func() {
		myui.Row().Style(
			style.Height(30),
			style.PaddingX(12),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.CodeBg),
		).Children(func() {
			myui.Text(langLabel).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11.5),
				style.FontWeight(500),
				style.TextColor(p.Faint),
				style.NoWrap(true),
			)
			components.IconButton("copy", "Copy code", false, p).OnClick(func() {
				if opts.OnCopy != nil {
					opts.OnCopy(opts.Code)
				}
			})
		})
		myui.Column().Style(style.Padding(0, 12, 12, 12), style.Gap(2)).Children(func() {
			for _, line := range lines {
				l := line
				myui.Row().Style(style.Gap(10), style.Align(style.Start)).Children(func() {
					if opts.ShowLineNumbers {
						myui.Text(itoa(uint64(l.Number))).Style(
							style.Width(32),
							style.TextAlign(style.End),
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(components.DefaultTypography.SizeXS.Size),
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
							style.FontSize(components.DefaultTypography.SizeXS.Size),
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
								style.FontSize(components.DefaultTypography.SizeXS.Size),
								style.TextColor(p.CodeInk),
							),
						})
					}
					myui.RichText(func() {
						myui.Spans(spans)
					}).PreserveSpaces().Selectable()
				})
			}
		})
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
