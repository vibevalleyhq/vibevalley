package widgets

import (
	"fmt"
	"hash/maphash"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/cache"
	"vibevalley.dev/vibevalley/gui/design"
)

const (
	diffLineCacheMaxEntry = 64
	diffLineCacheMaxBytes = 16 << 20
	defaultCodeViewportH  = 640
	codeBlockEstRowH      = 18
	diffViewEstRowH       = 21.5
	codeViewportOverscan  = 8
)

type diffCacheKey struct {
	oldH1  uint64
	oldH2  uint64
	newH1  uint64
	newH2  uint64
	oldLen int
	newLen int
}

var (
	codeHashSeedA = maphash.MakeSeed()
	codeHashSeedB = maphash.MakeSeed()
	diffLineCache = cache.NewSyncByteWeightedLRU[diffCacheKey, []DiffLine](diffLineCacheMaxEntry, diffLineCacheMaxBytes)
	codeSpanBase  = style.Of(
		style.Font(design.DefaultTypography.Mono),
		style.FontSize(12),
		style.FixedLineHeight(18),
	)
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
	StateKey        string
	Lines           []CodeLine
	Highlight       LineHighlighter
	ShowLineNumbers bool
	StartLine       int
	FoldLines       int
	Wrap            bool
	ScrollY         float32
	ViewportHeight  float32
	OnCopy          func(code string)
}

// CodeBlock renders a syntax-highlighted code block calibrated to VibeValley's original
// VvCodeBlock: hairline header with `lang · N lines`, wrap toggle, copy button with feedback,
// 12pt/18pt mono body, optional starting line offset, and collapsible fold for long blocks.
func CodeBlock(p design.Palette, opts CodeBlockOptions) myui.Element {
	lines := opts.Lines
	if lines == nil {
		if opts.Highlight != nil {
			lines = opts.Highlight(opts.Language, opts.Code, p.Dark)
		} else if opts.Language != "" {
			lines = ShikiHighlight(opts.Language, opts.Code, p.Dark)
		}
		if len(lines) == 0 && opts.Code != "" {
			lines = PlainCodeLines(opts.Code, p.CodeInk)
		}
	}
	startLine := max(1, opts.StartLine)
	totalLines := len(lines)
	maxLineNum := startLine + max(0, totalLines-1)
	gutterW := float32(32)
	switch {
	case maxLineNum >= 10000:
		gutterW = 46
	case maxLineNum >= 1000:
		gutterW = 40
	}
	langLabel := strings.TrimSpace(opts.Language)
	headerText := fmt.Sprintf("%d lines", totalLines)
	if totalLines == 1 {
		headerText = "1 line"
	}
	if langLabel != "" {
		headerText = langLabel + " · " + headerText
	}

	canFold := opts.FoldLines > 0 && totalLines > opts.FoldLines
	folded, wrapped, codeScroll := persistentCodeBlockState(opts, canFold)
	copied := myui.NewSignal(false)

	return myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Background(p.CodeBg),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(design.DefaultRadii.LG),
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
				style.Font(design.DefaultTypography.Mono),
				style.FontSize(11),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Muted),
				style.SingleLine(true),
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
						style.Font(design.DefaultTypography.Sans),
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
					design.IconReactive(func() string {
						if copied.Get() {
							return "check"
						}
						return "copy"
					}, 12, func() style.Color {
						if copied.Get() {
							return p.OkInk
						}
						return p.Muted
					})
				})
		})

		type codeScrollMode struct {
			folded  bool
			wrapped bool
		}
		myui.DynamicOn(func() codeScrollMode {
			return codeScrollMode{
				folded:  canFold && folded.Get(),
				wrapped: wrapped.Get(),
			}
		}, func(mode codeScrollMode) {
			isFolded := mode.folded
			isWrapped := mode.wrapped
			visible := lines
			if isFolded && len(visible) > opts.FoldLines {
				visible = visible[:opts.FoldLines]
			}
			renderLinesRange := func(scrollY, viewportH float32, windowing bool) {
				win := ViewportWindow{Start: 0, End: len(visible)}
				if windowing {
					win = ComputeViewportWindow(len(visible), scrollY, viewportH, codeBlockEstRowH, codeViewportOverscan, false)
				}
				myui.Column().Style(
					style.Width(style.Percent(100)),
					style.Padding(8, 10, 8, 10),
					style.Gap(0),
				).Children(func() {
					RenderViewportSpacer(win.TopSpacerPx)
					for idx := win.Start; idx < win.End; idx++ {
						l := visible[idx]
						lineNum := l.Number
						if startLine > 1 {
							lineNum = startLine + idx
						}
						myui.Row().Style(style.Gap(10), style.Align(style.Start), style.Width(style.Percent(100))).Children(func() {
							if opts.ShowLineNumbers {
								myui.Text(itoa(uint64(lineNum))).Style(
									style.Width(gutterW),
									style.NoShrink(true),
									style.TextAlign(style.End),
									style.Font(design.DefaultTypography.Mono),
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
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(12),
									style.FixedLineHeight(18),
									style.TextColor(fg),
								}
								if tok.Bold {
									attrs = append(attrs, style.FontWeight(design.FontWeightSemibold))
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
								emptyAttrs := []style.Attr{codeSpanBase, style.TextColor(p.CodeInk)}
								spans = append(spans, myui.Span{
									Text:  " ",
									Style: style.Of(emptyAttrs...),
								})
							}
							rtAttrs := []style.Attr{
								style.Grow(1),
								style.MinWidth(0),
								style.Font(design.DefaultTypography.Mono),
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
					RenderViewportSpacer(win.BottomSpacerPx)
				})
			}

			useInternalScroll := opts.ScrollY == 0 && opts.ViewportHeight == 0 && len(visible) > 53
			if useInternalScroll {
				sv := myui.ScrollView().Style(
					style.Width(style.Percent(100)),
					style.MaxHeight(defaultCodeViewportH),
					style.Overflow(style.Scroll),
				).Children(func() {
					myui.Dynamic(func() {
						bucket := int(codeScroll.Y() / (codeBlockEstRowH * 4))
						effScrollY := float32(bucket) * codeBlockEstRowH * 4
						renderLinesRange(effScrollY, defaultCodeViewportH, true)
					})
				})
				sv.TrackScroll(codeScroll)
			} else {
				viewportH := opts.ViewportHeight
				if viewportH <= 0 {
					viewportH = defaultCodeViewportH
				}
				windowing := opts.ScrollY > 0 || opts.ViewportHeight > 0
				if isWrapped {
					renderLinesRange(opts.ScrollY, viewportH, windowing)
				} else {
					myui.ScrollView().Style(
						style.Width(style.Percent(100)),
						style.Overflow(style.Scroll),
					).Children(func() {
						renderLinesRange(opts.ScrollY, viewportH, windowing)
					})
				}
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
							style.Font(design.DefaultTypography.Sans),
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
	Title          string
	Mode           DiffMode
	Lines          []DiffLine
	ContextLines   int // >0 collapses long unchanged runs to ±ContextLines around edits
	ScrollY        float32
	ViewportHeight float32
	OnCopy         func(text string)
}

func estimateDiffLinesBytes(lines []DiffLine) int {
	total := len(lines)*40 + 64
	for _, l := range lines {
		total += len(l.Text)
	}
	return total
}

// DiffView renders a GPU-accelerated unified or split side-by-side code diff widget.
func DiffView(p design.Palette, opts DiffViewOptions) myui.Element {
	lines := opts.Lines
	if opts.ContextLines > 0 {
		lines = CollapseDiffContext(lines, opts.ContextLines)
	}
	added, removed, maxNum := 0, 0, 0
	for _, l := range opts.Lines {
		if l.Kind == DiffAdded {
			added++
		} else if l.Kind == DiffRemoved {
			removed++
		}
		if l.OldLine > maxNum {
			maxNum = l.OldLine
		}
		if l.NewLine > maxNum {
			maxNum = l.NewLine
		}
	}
	gutterW := float32(28)
	if maxNum >= 1000 {
		gutterW = 38
	}
	return myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(design.DefaultRadii.MD),
		style.Overflow(style.Clip),
	).Children(func() {
		if opts.Title != "" || added > 0 || removed > 0 {
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Height(28),
				style.PaddingX(10),
				style.Gap(6),
				style.Align(style.Center),
				style.Background(p.Side),
			).Children(func() {
				design.Icon("diff", 14, p.Muted)
				myui.Text(opts.Title).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(design.DefaultTypography.Mono),
					style.FontSize(design.DefaultTypography.SizeXS.Size),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				if added > 0 {
					myui.Textf("+%d", added).Style(
						style.Font(design.DefaultTypography.Mono),
						style.FontSize(11),
						style.TextColor(p.OkInk),
						style.NoWrap(true),
					)
				}
				if removed > 0 {
					myui.Textf("−%d", removed).Style(
						style.Font(design.DefaultTypography.Mono),
						style.FontSize(11),
						style.TextColor(p.Berry),
						style.NoWrap(true),
					)
				}
				if opts.OnCopy != nil {
					design.CompactIconButton("copy", "Copy diff", design.CompactToneDefault, p).
						OnClick(func() {
							var b strings.Builder
							for _, dl := range opts.Lines {
								switch dl.Kind {
								case DiffAdded:
									b.WriteString("+ " + dl.Text + "\n")
								case DiffRemoved:
									b.WriteString("- " + dl.Text + "\n")
								case DiffHunkHeader:
									b.WriteString("@@ " + dl.Text + " @@\n")
								default:
									b.WriteString("  " + dl.Text + "\n")
								}
							}
							opts.OnCopy(b.String())
						})
				}
			})
			design.Divider(p)
		}

		viewportH := opts.ViewportHeight
		if viewportH <= 0 {
			viewportH = defaultCodeViewportH
		}
		if opts.Mode == DiffSplit {
			renderSplitDiffRows(p, lines, gutterW, opts.ScrollY, viewportH)
			return
		}

		win := ComputeViewportWindow(len(lines), opts.ScrollY, viewportH, diffViewEstRowH, codeViewportOverscan, false)
		RenderViewportSpacer(win.TopSpacerPx)
		for _, line := range lines[win.Start:win.End] {
			l := line
			if l.Kind == DiffHunkHeader {
				myui.Row().Style(
					style.Width(style.Percent(100)),
					style.Padding(3, 10, 3, 10),
					style.Gap(6),
					style.Align(style.Center),
					style.Background(p.Side),
				).Children(func() {
					myui.Text(l.Text).Style(
						style.Font(design.DefaultTypography.Mono),
						style.FontSize(10.5),
						style.TextColor(p.Water),
						style.NoWrap(true),
					)
				})
				continue
			}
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
			}
			txt := l.Text
			if txt == "" {
				txt = " "
			}
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.PaddingX(8),
				style.PaddingY(2),
				style.Gap(8),
				style.Align(style.Start),
				style.Background(rowBg),
			).Children(func() {
				numStr := ""
				numColor := p.Faint
				switch {
				case l.Kind == DiffRemoved && l.OldLine > 0:
					numStr = itoa(uint64(l.OldLine))
					numColor = p.Berry.Alpha(0.75)
				case l.NewLine > 0:
					numStr = itoa(uint64(l.NewLine))
					if l.Kind == DiffAdded {
						numColor = p.OkInk.Alpha(0.8)
					}
				case l.OldLine > 0:
					numStr = itoa(uint64(l.OldLine))
				}
				myui.Text(numStr).Style(
					style.Width(gutterW),
					style.NoShrink(true),
					style.TextAlign(style.End),
					style.Font(design.DefaultTypography.Mono),
					style.FontSize(design.DefaultTypography.Size2XS.Size),
					style.FixedLineHeight(17.5),
					style.TextColor(numColor),
					style.NoWrap(true),
				)
				myui.Text(prefix).Style(
					style.Width(12),
					style.NoShrink(true),
					style.Font(design.DefaultTypography.Mono),
					style.FontSize(design.DefaultTypography.SizeXS.Size),
					style.FixedLineHeight(17.5),
					style.TextColor(prefixColor),
					style.NoWrap(true),
				)
				myui.Text(txt).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(design.DefaultTypography.Mono),
					style.FontSize(design.DefaultTypography.SizeXS.Size),
					style.FixedLineHeight(17.5),
					style.TextColor(p.Ink),
				).PreserveSpaces().Selectable()
			})
		}
		RenderViewportSpacer(win.BottomSpacerPx)
	})
}

func renderSplitDiffRows(p design.Palette, lines []DiffLine, gutterW, scrollY, viewportH float32) {
	type splitPair struct {
		hunk  string
		left  *DiffLine
		right *DiffLine
	}
	var pairs []splitPair
	for i := 0; i < len(lines); {
		l := lines[i]
		if l.Kind == DiffHunkHeader {
			pairs = append(pairs, splitPair{hunk: l.Text})
			i++
			continue
		}
		if l.Kind == DiffContext {
			cp := l
			pairs = append(pairs, splitPair{left: &cp, right: &cp})
			i++
			continue
		}
		var rems, adds []DiffLine
		for i < len(lines) && (lines[i].Kind == DiffRemoved || lines[i].Kind == DiffAdded) {
			if lines[i].Kind == DiffRemoved {
				rems = append(rems, lines[i])
			} else {
				adds = append(adds, lines[i])
			}
			i++
		}
		n := max(len(rems), len(adds))
		for k := range n {
			var lp, rp *DiffLine
			if k < len(rems) {
				cp := rems[k]
				lp = &cp
			}
			if k < len(adds) {
				cp := adds[k]
				rp = &cp
			}
			pairs = append(pairs, splitPair{left: lp, right: rp})
		}
	}

	renderHalf := func(dl *DiffLine, isRight bool) {
		bg := style.Transparent
		numStr, txt := "", " "
		if dl != nil {
			if dl.Kind == DiffRemoved {
				bg = p.RemovedBg
			} else if dl.Kind == DiffAdded {
				bg = p.AddedBg
			}
			if isRight && dl.NewLine > 0 {
				numStr = itoa(uint64(dl.NewLine))
			} else if !isRight && dl.OldLine > 0 {
				numStr = itoa(uint64(dl.OldLine))
			}
			if dl.Text != "" {
				txt = dl.Text
			}
		} else {
			bg = p.Side.Alpha(0.5)
		}
		myui.Row().Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Padding(2, 6, 2, 6),
			style.Gap(6),
			style.Align(style.Start),
			style.Background(bg),
		).Children(func() {
			myui.Text(numStr).Style(
				style.Width(gutterW),
				style.NoShrink(true),
				style.TextAlign(style.End),
				style.Font(design.DefaultTypography.Mono),
				style.FontSize(design.DefaultTypography.Size2XS.Size),
				style.FixedLineHeight(17.5),
				style.TextColor(p.Faint),
				style.NoWrap(true),
			)
			myui.Text(txt).Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Font(design.DefaultTypography.Mono),
				style.FontSize(design.DefaultTypography.SizeXS.Size),
				style.FixedLineHeight(17.5),
				style.TextColor(p.Ink),
			).PreserveSpaces().Selectable()
		})
	}

	win := ComputeViewportWindow(len(pairs), scrollY, viewportH, diffViewEstRowH, codeViewportOverscan, false)
	RenderViewportSpacer(win.TopSpacerPx)
	for _, pair := range pairs[win.Start:win.End] {
		if pair.hunk != "" {
			myui.Row().Style(style.Width(style.Percent(100)), style.Padding(3, 10, 3, 10), style.Background(p.Side)).Children(func() {
				myui.Text(pair.hunk).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Water), style.NoWrap(true))
			})
			continue
		}
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Stretch)).Children(func() {
			renderHalf(pair.left, false)
			myui.Box().Style(style.Width(1), style.Background(p.Line), style.NoShrink(true))
			renderHalf(pair.right, true)
		})
	}
	RenderViewportSpacer(win.BottomSpacerPx)
}
