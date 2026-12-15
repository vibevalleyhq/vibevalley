package widgets

import (
	"fmt"
	"hash/maphash"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/cache"
)

const (
	diffLineCacheMaxEntry = 64
	diffLineCacheMaxBytes = 16 << 20
	defaultCodeViewportH  = 640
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
	Title           string
	FilePath        string
	Language        string
	Code            string
	StateKey        string
	Lines           []CodeLine
	Highlight       LineHighlighter
	ShowLineNumbers bool
	StartLine       int
	FocusLine       int
	FoldLines       int
	Wrap            bool
	Flush           bool
	CopyTooltip     string
	ScrollY         float32
	ViewportHeight  float32
	OnCopy          func(code string)
}

func codeBlockSourceText(opts CodeBlockOptions) string {
	if opts.Code != "" || len(opts.Lines) == 0 {
		return opts.Code
	}
	var b strings.Builder
	for i, line := range opts.Lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		for _, tok := range line.Tokens {
			b.WriteString(tok.Text)
		}
	}
	return b.String()
}

func countSourceLines(code string) int {
	if code == "" {
		return 0
	}
	return strings.Count(code, "\n") + 1
}

func sliceFirstNLines(code string, n int) string {
	if n <= 0 || code == "" {
		return ""
	}
	idx := 0
	lines := 0
	for idx < len(code) {
		nl := strings.IndexByte(code[idx:], '\n')
		if nl < 0 {
			return code
		}
		lines++
		if lines >= n {
			return code[:idx+nl]
		}
		idx += nl + 1
	}
	return code
}

func codeEditorTheme(p design.Palette, bg style.Color) *editor.Theme {
	return &editor.Theme{
		Background: bg,
		Text:       p.CodeInk,
		LineNumber: p.Faint,
		Selection:  p.Selected,
		Added:      p.OkInk,
		Deleted:    p.Berry,
		Modified:   p.Accent,
	}
}

func resolveEditorLanguage(filePath, langLabel string) *editor.Language {
	if filePath != "" {
		if lang := editor.LanguageFor(filePath); lang != nil {
			return lang
		}
	}
	if langLabel != "" {
		if lang := editor.LanguageNamed(langLabel); lang != nil {
			return lang
		}
	}
	return nil
}

// CodeBlock renders a syntax-highlighted read-only code block backed by MyGo's native ui/editor.View:
// hairline header with `lang · N lines`, wrap toggle, copy button with feedback,
// 12pt/18pt mono body, and collapsible fold for long blocks.
func CodeBlock(p design.Palette, opts CodeBlockOptions) myui.Element {
	rawCode := codeBlockSourceText(opts)
	totalLines := countSourceLines(rawCode)
	langLabel := strings.TrimSpace(opts.Language)
	linesText := fmt.Sprintf("%d lines", totalLines)
	if totalLines == 1 {
		linesText = "1 line"
	}
	headerText := linesText
	switch {
	case opts.Title != "" && langLabel != "":
		headerText = opts.Title + " · " + langLabel + " · " + linesText
	case opts.Title != "":
		headerText = opts.Title + " · " + linesText
	case langLabel != "":
		headerText = langLabel + " · " + linesText
	}
	if opts.FocusLine > 0 {
		headerText += fmt.Sprintf(" · L%d", opts.FocusLine)
	}

	canFold := !opts.Flush && opts.FoldLines > 0 && totalLines > opts.FoldLines
	uiState := persistentCodeBlockState(opts, canFold)
	folded, wrapped, edState := uiState.folded, uiState.wrapped, uiState.edState
	copied := myui.NewSignal(false)
	copyTip := opts.CopyTooltip
	if copyTip == "" {
		copyTip = "Copy code"
	}

	outerAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Background(p.CodeBg),
		style.Overflow(style.Clip),
	}
	headerBg := p.CodeBg
	headerPad := style.Padding(5, 8, 4, 10)
	if opts.Flush {
		outerAttrs = append(outerAttrs,
			style.Grow(1),
			style.MinHeight(0),
			style.Height(style.Percent(100)),
		)
		headerBg = p.Side
		headerPad = style.Padding(4, 6, 4, 8)
	} else {
		outerAttrs = append(outerAttrs,
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(design.DefaultRadii.LG),
		)
	}

	return myui.Column().Style(outerAttrs...).Children(func() {
		myui.Row().Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			headerPad,
			style.Gap(6),
			style.Align(style.Center),
			style.Background(headerBg),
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
				style.Overflow(style.Clip),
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
				Tooltip(copyTip).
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
						opts.OnCopy(rawCode)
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

		type codeViewMode struct {
			folded  bool
			wrapped bool
		}
		myui.DynamicOn(func() codeViewMode {
			return codeViewMode{
				folded:  canFold && folded.Get(),
				wrapped: wrapped.Get(),
			}
		}, func(mode codeViewMode) {
			displayCode := rawCode
			visibleCount := totalLines
			if mode.folded && totalLines > opts.FoldLines {
				displayCode = sliceFirstNLines(rawCode, opts.FoldLines)
				visibleCount = opts.FoldLines
			}
			resolvedLang := resolveEditorLanguage(opts.FilePath, langLabel)
			buf := uiState.buf
			if buf == nil || uiState.bufCode != displayCode {
				buf = editor.NewBuffer(displayCode)
				if resolvedLang != nil {
					buf.SetLanguage(resolvedLang)
				}
				uiState.buf = buf
				uiState.bufCode = displayCode
				uiState.bufLang = resolvedLang
			} else if uiState.bufLang != resolvedLang {
				buf.SetLanguage(resolvedLang)
				uiState.bufLang = resolvedLang
			}

			viewportH := opts.ViewportHeight
			useInternalScroll := opts.Flush || (viewportH > 0) || (opts.ScrollY == 0 && visibleCount > 53)
			if useInternalScroll && !opts.Flush && viewportH <= 0 {
				viewportH = defaultCodeViewportH
			}

			edState.Buffer = buf
			edState.Font = editor.Font{Family: design.DefaultTypography.Mono, Size: 12}
			edState.LineHeight = 1.5
			edState.ReadOnly = true
			edState.SoftWrap = mode.wrapped
			edState.NoIndentGuides = true
			edState.NoFolding = true
			edState.NoActiveLine = true
			edState.NoScrollPastEnd = true
			edState.CursorShape = editor.CursorNone
			edState.FitContent = !useInternalScroll
			edState.Theme = codeEditorTheme(p, p.CodeBg)
			edState.Label = "code-block"
			if opts.FocusLine > 0 && opts.FocusLine <= visibleCount {
				lineIdx := opts.FocusLine - 1
				edState.LineBackgrounds = []editor.LineBackground{{
					First: lineIdx,
					Last:  lineIdx,
					Color: p.WarnSoft,
				}}
			} else {
				edState.LineBackgrounds = nil
			}
			if opts.ShowLineNumbers {
				edState.LineNumbers = editor.LineNumbersOn
			} else {
				edState.LineNumbers = editor.LineNumbersOff
			}
			if opts.ScrollY > 0 {
				edState.SetScrollY(float64(opts.ScrollY))
			} else if opts.FocusLine > 0 && uiState.appliedFocus != opts.FocusLine {
				uiState.appliedFocus = opts.FocusLine
				edState.SetScrollY(float64(max(0, opts.FocusLine-8)) * 18)
			}

			viewAttrs := []style.Attr{
				style.Width(style.Percent(100)),
			}
			if opts.Flush {
				viewAttrs = append(viewAttrs,
					style.Grow(1),
					style.MinHeight(0),
					style.Height(style.Percent(100)),
					style.Padding(4, 0, 4, 0),
				)
			} else {
				viewAttrs = append(viewAttrs, style.Padding(6, 8, 6, 8))
				if useInternalScroll {
					viewAttrs = append(viewAttrs, style.Height(viewportH))
				}
			}
			editor.View(edState).Style(viewAttrs...)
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
	StateKey       string
	Mode           DiffMode
	Wrap           bool
	Lines          []DiffLine
	ContextLines   int // >0 collapses long unchanged runs to ±ContextLines around edits
	Flush          bool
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

func diffLinesToFilePatch(title string, lines []DiffLine) editor.FilePatch {
	patch := editor.FilePatch{
		OldName: title,
		NewName: title,
	}
	var cur *editor.PatchHunk
	flush := func() {
		if cur == nil || len(cur.Lines) == 0 {
			cur = nil
			return
		}
		if cur.OldStart <= 0 {
			cur.OldStart = 1
		}
		if cur.NewStart <= 0 {
			cur.NewStart = 1
		}
		patch.Hunks = append(patch.Hunks, *cur)
		cur = nil
	}
	for _, l := range lines {
		if l.Kind == DiffHunkHeader {
			flush()
			continue
		}
		if cur == nil {
			cur = &editor.PatchHunk{}
		}
		switch l.Kind {
		case DiffRemoved:
			if cur.OldStart == 0 && l.OldLine > 0 {
				cur.OldStart = l.OldLine
			}
			cur.OldLines++
			cur.Lines = append(cur.Lines, "-"+l.Text)
		case DiffAdded:
			if cur.NewStart == 0 && l.NewLine > 0 {
				cur.NewStart = l.NewLine
			}
			cur.NewLines++
			cur.Lines = append(cur.Lines, "+"+l.Text)
		default:
			if cur.OldStart == 0 && l.OldLine > 0 {
				cur.OldStart = l.OldLine
			}
			if cur.NewStart == 0 && l.NewLine > 0 {
				cur.NewStart = l.NewLine
			}
			cur.OldLines++
			cur.NewLines++
			cur.Lines = append(cur.Lines, " "+l.Text)
		}
	}
	flush()
	return patch
}

// DiffView renders a GPU-accelerated unified or split side-by-side code diff widget
// backed synchronously by MyGo's native ui/editor.DiffView via SetPatch.
func DiffView(p design.Palette, opts DiffViewOptions) myui.Element {
	lines := opts.Lines
	if opts.ContextLines > 0 {
		lines = CollapseDiffContext(lines, opts.ContextLines)
	}
	added, removed := 0, 0
	for _, l := range opts.Lines {
		if l.Kind == DiffAdded {
			added++
		} else if l.Kind == DiffRemoved {
			removed++
		}
	}
	outerAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Background(p.Page),
		style.Overflow(style.Clip),
	}
	if opts.Flush {
		outerAttrs = append(outerAttrs,
			style.Grow(1),
			style.MinHeight(0),
			style.Height(style.Percent(100)),
		)
	} else {
		outerAttrs = append(outerAttrs,
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(design.DefaultRadii.MD),
		)
	}
	return myui.Column().Style(outerAttrs...).Children(func() {
		if !opts.Flush && (opts.Title != "" || added > 0 || removed > 0) {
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

		layout := editor.DiffUnified
		if opts.Mode == DiffSplit {
			layout = editor.DiffSplit
		}
		viewportH := opts.ViewportHeight
		fitContent := !opts.Flush && viewportH <= 0 && len(lines) <= 40
		if !opts.Flush && !fitContent && viewportH <= 0 {
			viewportH = defaultCodeViewportH
		}

		diffState := persistentDiffViewState(opts, lines)
		diffState.Layout = layout
		diffState.Wrap = opts.Wrap
		diffState.Indicators = editor.DiffClassic
		diffState.ExpandUnchanged = opts.ContextLines <= 0
		diffState.FitContent = fitContent
		diffState.Font = editor.Font{Family: design.DefaultTypography.Mono, Size: 12}
		diffState.LineHeight = 1.5
		diffState.Theme = codeEditorTheme(p, p.Page)
		if opts.ScrollY > 0 {
			diffState.SetScrollY(float64(opts.ScrollY))
		}

		diffAttrs := []style.Attr{
			style.Width(style.Percent(100)),
		}
		if opts.Flush {
			diffAttrs = append(diffAttrs,
				style.Grow(1),
				style.MinHeight(0),
				style.Height(style.Percent(100)),
			)
		} else if !fitContent {
			diffAttrs = append(diffAttrs, style.Height(viewportH))
		}
		editor.DiffView(diffState).Style(diffAttrs...)
	})
}
