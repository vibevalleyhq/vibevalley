package widgets

import (
	"fmt"
	"hash/maphash"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/cache"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type codeBlockUIState struct {
	folded  *myui.Signal[bool]
	wrapped *myui.Signal[bool]
}

const (
	codeBlockStateCacheCap = 256
	diffLineCacheMaxEntry  = 64
	diffLineCacheMaxBytes  = 16 << 20
	defaultCodeViewportH   = 640
	codeBlockEstRowH       = 18
	diffViewEstRowH        = 21.5
	codeViewportOverscan   = 8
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
	codeHashSeedA       = maphash.MakeSeed()
	codeHashSeedB       = maphash.MakeSeed()
	codeBlockStateMu    sync.Mutex
	codeBlockStateCache = cache.NewLRU[uint64, codeBlockUIState](codeBlockStateCacheCap)
	diffLineCache       = cache.NewSyncByteWeightedLRU[diffCacheKey, []DiffLine](diffLineCacheMaxEntry, diffLineCacheMaxBytes)
)

func hashCodeBlockOptions(opts CodeBlockOptions) uint64 {
	var h maphash.Hash
	h.SetSeed(codeHashSeedA)
	_, _ = h.WriteString(opts.Language)
	_ = h.WriteByte(0)
	_, _ = h.WriteString(opts.Code)
	_ = h.WriteByte(0)
	var nums [16]byte
	uStart := uint64(opts.StartLine)
	uFold := uint64(opts.FoldLines)
	for i := range 8 {
		nums[i] = byte(uStart >> (i * 8))
		nums[8+i] = byte(uFold >> (i * 8))
	}
	_, _ = h.Write(nums[:])
	return h.Sum64()
}

func persistentCodeBlockState(opts CodeBlockOptions, defaultFold bool) (folded, wrapped *myui.Signal[bool]) {
	key := hashCodeBlockOptions(opts)

	codeBlockStateMu.Lock()
	defer codeBlockStateMu.Unlock()
	if st, ok := codeBlockStateCache.Get(key); ok {
		return st.folded, st.wrapped
	}
	st := codeBlockUIState{
		folded:  myui.NewSignal(defaultFold),
		wrapped: myui.NewSignal(opts.Wrap),
	}
	codeBlockStateCache.Insert(key, st)
	return st.folded, st.wrapped
}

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
	ScrollY         float32
	ViewportHeight  float32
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
	folded, wrapped := persistentCodeBlockState(opts, canFold)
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
				style.Overflow(style.Clip),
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
				viewportH := opts.ViewportHeight
				if viewportH <= 0 {
					viewportH = defaultCodeViewportH
				}
				win := ComputeViewportWindow(len(visible), opts.ScrollY, viewportH, codeBlockEstRowH, codeViewportOverscan, false)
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
					RenderViewportSpacer(win.BottomSpacerPx)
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

// ComputeLineDiff computes a clean deterministic line diff (LCS-based) between oldText and newText,
// guarding against O(m*n) memory blowups on very large files and caching results in a bounded LRU.
func ComputeLineDiff(oldText, newText string) []DiffLine {
	key := diffCacheKey{
		oldH1:  maphash.String(codeHashSeedA, oldText),
		oldH2:  maphash.String(codeHashSeedB, oldText),
		newH1:  maphash.String(codeHashSeedA, newText),
		newH2:  maphash.String(codeHashSeedB, newText),
		oldLen: len(oldText),
		newLen: len(newText),
	}
	if cached, ok := diffLineCache.Get(key); ok {
		return cached
	}
	out := computeLineDiffUncached(oldText, newText)
	diffLineCache.Insert(key, out, estimateDiffLinesBytes(out))
	return out
}

func computeLineDiffUncached(oldText, newText string) []DiffLine {
	a := splitLinesKeepNonEmpty(oldText)
	b := splitLinesKeepNonEmpty(newText)
	m, n := len(a), len(b)

	// Guard against O(m*n) memory spikes on huge files.
	if m*n > 250_000 {
		out := make([]DiffLine, 0, m+n)
		common := 0
		for common < m && common < n && a[common] == b[common] {
			out = append(out, DiffLine{Kind: DiffContext, OldLine: common + 1, NewLine: common + 1, Text: a[common]})
			common++
		}
		tail := 0
		for tail < m-common && tail < n-common && a[m-1-tail] == b[n-1-tail] {
			tail++
		}
		for i := common; i < m-tail; i++ {
			out = append(out, DiffLine{Kind: DiffRemoved, OldLine: i + 1, Text: a[i]})
		}
		for j := common; j < n-tail; j++ {
			out = append(out, DiffLine{Kind: DiffAdded, NewLine: j + 1, Text: b[j]})
		}
		for k := 0; k < tail; k++ {
			oi := m - tail + k
			ni := n - tail + k
			out = append(out, DiffLine{Kind: DiffContext, OldLine: oi + 1, NewLine: ni + 1, Text: a[oi]})
		}
		return out
	}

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

// CollapseDiffContext folds unchanged context stretches longer than 2*radius+2 lines
// into compact hunk-separator lines so large file diffs stay scannable.
func CollapseDiffContext(lines []DiffLine, radius int) []DiffLine {
	if radius <= 0 || len(lines) <= radius*2+4 {
		return lines
	}
	keep := make([]bool, len(lines))
	for i, l := range lines {
		if l.Kind != DiffContext {
			lo := max(0, i-radius)
			hi := min(len(lines)-1, i+radius)
			for k := lo; k <= hi; k++ {
				keep[k] = true
			}
		}
	}
	out := make([]DiffLine, 0, len(lines))
	hidden := 0
	flushHidden := func() {
		if hidden > 0 {
			out = append(out, DiffLine{Kind: DiffHunkHeader, Text: fmt.Sprintf("··· %d unchanged lines ···", hidden)})
			hidden = 0
		}
	}
	for i, l := range lines {
		if keep[i] {
			flushHidden()
			out = append(out, l)
		} else {
			hidden++
		}
	}
	flushHidden()
	return out
}

func splitLinesKeepNonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// DiffView renders a GPU-accelerated unified or split side-by-side code diff widget.
func DiffView(p components.Palette, opts DiffViewOptions) myui.Element {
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
		style.Radius(components.DefaultRadii.MD),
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
				components.Icon("diff", 14, p.Muted)
				myui.Text(opts.Title).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Overflow(style.Clip),
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(components.DefaultTypography.SizeXS.Size),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
				if added > 0 {
					myui.Textf("+%d", added).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11),
						style.TextColor(p.OkInk),
						style.NoWrap(true),
					)
				}
				if removed > 0 {
					myui.Textf("−%d", removed).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11),
						style.TextColor(p.Berry),
						style.NoWrap(true),
					)
				}
				if opts.OnCopy != nil {
					components.CompactIconButton("copy", "Copy diff", components.CompactToneDefault, p).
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
			components.Divider(p)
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
						style.Font(components.DefaultTypography.Mono),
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
				oldStr, newStr := "", ""
				if l.OldLine > 0 {
					oldStr = itoa(uint64(l.OldLine))
				}
				if l.NewLine > 0 {
					newStr = itoa(uint64(l.NewLine))
				}
				myui.Text(oldStr).Style(
					style.Width(gutterW),
					style.NoShrink(true),
					style.TextAlign(style.End),
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(components.DefaultTypography.Size2XS.Size),
					style.FixedLineHeight(17.5),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
				myui.Text(newStr).Style(
					style.Width(gutterW),
					style.NoShrink(true),
					style.TextAlign(style.End),
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(components.DefaultTypography.Size2XS.Size),
					style.FixedLineHeight(17.5),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
				myui.Text(prefix).Style(
					style.Width(12),
					style.NoShrink(true),
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(components.DefaultTypography.SizeXS.Size),
					style.FixedLineHeight(17.5),
					style.TextColor(prefixColor),
					style.NoWrap(true),
				)
				myui.Text(txt).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(components.DefaultTypography.SizeXS.Size),
					style.FixedLineHeight(17.5),
					style.TextColor(p.Ink),
				).PreserveSpaces().Selectable()
			})
		}
		RenderViewportSpacer(win.BottomSpacerPx)
	})
}

func renderSplitDiffRows(p components.Palette, lines []DiffLine, gutterW, scrollY, viewportH float32) {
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
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(components.DefaultTypography.Size2XS.Size),
				style.FixedLineHeight(17.5),
				style.TextColor(p.Faint),
				style.NoWrap(true),
			)
			myui.Text(txt).Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(components.DefaultTypography.SizeXS.Size),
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
				myui.Text(pair.hunk).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Water), style.NoWrap(true))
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
