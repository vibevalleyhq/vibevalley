package widgets

import (
	"fmt"
	"hash/maphash"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/cache"
	"vibevalley.dev/vibevalley/pkg/shiki"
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

type codeBlockUIState struct {
	folded       *myui.Signal[bool]
	wrapped      *myui.Signal[bool]
	edState      *editor.State
	buf          *editor.Buffer
	bufCode      string
	bufLang      *editor.Language
	appliedFocus int
}

type diffViewUIState struct {
	diffState *editor.DiffState
	patchHash uint64
	patchLen  int
	context   int
}

const (
	codeBlockStateCacheCap = 256
	diffViewStateCacheCap  = 128
)

var (
	codeBlockStateMu    sync.Mutex
	codeBlockStateCache = cache.NewLRU[uint64, *codeBlockUIState](codeBlockStateCacheCap)
	diffViewStateMu     sync.Mutex
	diffViewStateCache  = cache.NewLRU[uint64, *diffViewUIState](diffViewStateCacheCap)
)

func hashCodeBlockOptions(opts CodeBlockOptions) uint64 {
	var h maphash.Hash
	h.SetSeed(codeHashSeedA)
	_, _ = h.WriteString(opts.Language)
	_ = h.WriteByte(0)
	if opts.StateKey != "" {
		_, _ = h.WriteString(opts.StateKey)
	} else {
		_, _ = h.WriteString(opts.Code)
	}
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

func persistentCodeBlockState(opts CodeBlockOptions, defaultFold bool) *codeBlockUIState {
	key := hashCodeBlockOptions(opts)

	codeBlockStateMu.Lock()
	defer codeBlockStateMu.Unlock()
	if st, ok := codeBlockStateCache.Get(key); ok && st != nil {
		return st
	}
	st := &codeBlockUIState{
		folded:  myui.NewSignal(defaultFold),
		wrapped: myui.NewSignal(opts.Wrap),
		edState: &editor.State{},
	}
	codeBlockStateCache.Insert(key, st)
	return st
}

func hashDiffLines(title string, lines []DiffLine) (uint64, int) {
	var h maphash.Hash
	h.SetSeed(codeHashSeedB)
	_, _ = h.WriteString(title)
	_ = h.WriteByte(0)
	totalLen := len(lines)
	for _, l := range lines {
		_ = h.WriteByte(byte(l.Kind))
		_, _ = h.WriteString(l.Text)
		_ = h.WriteByte('\n')
		totalLen += len(l.Text)
	}
	return h.Sum64(), totalLen
}

func persistentDiffViewState(opts DiffViewOptions, lines []DiffLine) *editor.DiffState {
	patchHash, patchLen := hashDiffLines(opts.Title, lines)
	var kh maphash.Hash
	kh.SetSeed(codeHashSeedA)
	if opts.StateKey != "" {
		_, _ = kh.WriteString(opts.StateKey)
	} else {
		_, _ = kh.WriteString(opts.Title)
		_ = kh.WriteByte(0)
		var b [8]byte
		for i := range 8 {
			b[i] = byte(patchHash >> (i * 8))
		}
		_, _ = kh.Write(b[:])
	}
	key := kh.Sum64()

	diffViewStateMu.Lock()
	st, ok := diffViewStateCache.Get(key)
	if !ok || st == nil {
		st = &diffViewUIState{diffState: &editor.DiffState{}}
		diffViewStateCache.Insert(key, st)
	}
	needPatch := st.patchHash != patchHash || st.patchLen != patchLen || st.context != opts.ContextLines
	if needPatch {
		st.patchHash = patchHash
		st.patchLen = patchLen
		st.context = opts.ContextLines
	}
	ds := st.diffState
	diffViewStateMu.Unlock()

	if needPatch {
		ds.SetPatch(diffLinesToFilePatch(opts.Title, lines))
	}
	return ds
}

const (
	shikiLineCacheMaxEntries = 256
	shikiLineCacheMaxBytes   = 32 << 20
)

type shikiCacheKey struct {
	h1     uint64
	h2     uint64
	length int
	lang   string
	dark   bool
}

var shikiLineCache = cache.NewSyncByteWeightedLRU[shikiCacheKey, []CodeLine](shikiLineCacheMaxEntries, shikiLineCacheMaxBytes)

func estimateCodeLinesBytes(lines []CodeLine) int {
	total := len(lines)*32 + 64
	for _, l := range lines {
		total += len(l.Tokens) * 40
		for _, tok := range l.Tokens {
			total += len(tok.Text)
		}
	}
	return total
}

// ShikiHighlight highlights source code using kit/shiki's VibeValley warm light/dark theme
// and converts tokens into CodeLines for GPU rendering in CodeBlock. Results are cached in
// a bounded byte-weighted LRU keyed by zero-copy maphash digests.
func ShikiHighlight(lang, code string, dark bool) []CodeLine {
	key := shikiCacheKey{
		h1:     maphash.String(codeHashSeedA, code),
		h2:     maphash.String(codeHashSeedB, code),
		length: len(code),
		lang:   lang,
		dark:   dark,
	}
	if cached, ok := shikiLineCache.Get(key); ok {
		return cached
	}
	hc := shiki.HighlightMode(code, lang, dark)
	if hc == nil || len(hc.Lines) == 0 {
		return nil
	}
	defaultFG := style.RGBA(hc.Foreground.R, hc.Foreground.G, hc.Foreground.B, float32(hc.Foreground.A)/255.0)
	lines := make([]CodeLine, len(hc.Lines))
	for i, hl := range hc.Lines {
		tokens := make([]CodeToken, 0, len(hl.Tokens))
		for _, tok := range hl.Tokens {
			fg := defaultFG
			if tok.HasColor {
				fg = style.RGBA(tok.Color.R, tok.Color.G, tok.Color.B, float32(tok.Color.A)/255.0)
			}
			tokens = append(tokens, CodeToken{
				Text:      tok.Text,
				Color:     fg,
				Bold:      tok.FontStyle.IsBold(),
				Italic:    tok.FontStyle.IsItalic(),
				Underline: tok.FontStyle.IsUnderline(),
			})
		}
		lines[i] = CodeLine{
			Number: i + 1,
			Tokens: tokens,
		}
	}
	shikiLineCache.Insert(key, lines, estimateCodeLinesBytes(lines))
	return lines
}

// DetectCodeLanguage infers a Shiki syntax-highlighting language name from a file path.
func DetectCodeLanguage(path string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext == "" || shiki.IsPlainLang(ext) {
		return "text"
	}
	switch ext {
	case "go", "json", "yaml", "yml", "toml", "sh", "bash", "zsh", "sql", "html", "css", "py", "python":
		return ext
	case "ts", "tsx":
		return "typescript"
	case "js", "jsx", "mjs":
		return "javascript"
	case "md", "markdown":
		return "markdown"
	case "rs":
		return "rust"
	default:
		return "go"
	}
}

// ConvertShikiHighlightedCode converts a kit/shiki HighlightedCode into widget CodeLines.
func ConvertShikiHighlightedCode(hc *shiki.HighlightedCode) []CodeLine {
	if hc == nil || len(hc.Lines) == 0 {
		return nil
	}
	defaultFG := style.RGBA(hc.Foreground.R, hc.Foreground.G, hc.Foreground.B, float32(hc.Foreground.A)/255.0)
	lines := make([]CodeLine, len(hc.Lines))
	for i, hl := range hc.Lines {
		lines[i] = convertShikiLine(i+1, hl, defaultFG)
	}
	return lines
}

func convertShikiLine(num int, hl shiki.HighlightedLine, defaultFG style.Color) CodeLine {
	tokens := make([]CodeToken, len(hl.Tokens))
	for j, tok := range hl.Tokens {
		fg := defaultFG
		if tok.HasColor {
			fg = style.RGBA(tok.Color.R, tok.Color.G, tok.Color.B, float32(tok.Color.A)/255.0)
		}
		tokens[j] = CodeToken{
			Text:      tok.Text,
			Color:     fg,
			Bold:      tok.FontStyle.IsBold(),
			Italic:    tok.FontStyle.IsItalic(),
			Underline: tok.FontStyle.IsUnderline(),
		}
	}
	return CodeLine{Number: num, Tokens: tokens}
}

// StreamCodeHighlighter wraps shiki.StreamHighlighter and caches converted CodeLine
// prefixes so streaming code fences highlight in O(delta) without polluting shikiLineCache.
type StreamCodeHighlighter struct {
	sh             *shiki.StreamHighlighter
	lang           string
	dark           bool
	convertedLines []CodeLine
	lastCodeLen    int
}

// NewStreamCodeHighlighter constructs an incremental streaming highlighter for lang and theme mode.
func NewStreamCodeHighlighter(lang string, dark bool) *StreamCodeHighlighter {
	return &StreamCodeHighlighter{
		sh:   shiki.NewStreamHighlighterForMode(lang, dark),
		lang: lang,
		dark: dark,
	}
}

// Update incrementally highlights code and returns the full []CodeLine slice, reusing
// already-converted committed lines whenever code grows monotonically.
func (s *StreamCodeHighlighter) Update(lang, code string, dark bool) []CodeLine {
	if s.lang != lang || s.dark != dark || len(code) < s.lastCodeLen {
		s.lang = lang
		s.dark = dark
		s.sh = shiki.NewStreamHighlighterForMode(lang, dark)
		s.convertedLines = s.convertedLines[:0]
		s.lastCodeLen = 0
	}
	hc := s.sh.Update(code)
	s.lastCodeLen = len(code)
	if hc == nil || len(hc.Lines) == 0 {
		return nil
	}
	defaultFG := style.RGBA(hc.Foreground.R, hc.Foreground.G, hc.Foreground.B, float32(hc.Foreground.A)/255.0)
	n := len(hc.Lines)
	// Reuse all committed lines before the last previously-seen line (which may have grown).
	reuse := max(0, len(s.convertedLines)-1)
	if reuse > n {
		reuse = 0
	}
	if cap(s.convertedLines) < n {
		grown := make([]CodeLine, n, max(n*2, 32))
		copy(grown, s.convertedLines[:reuse])
		s.convertedLines = grown
	} else {
		s.convertedLines = s.convertedLines[:n]
	}
	for i := reuse; i < n; i++ {
		s.convertedLines[i] = convertShikiLine(i+1, hc.Lines[i], defaultFG)
	}
	return s.convertedLines
}

// ComputeLineDiff computes a line-level unified diff between oldText and newText.
// Results are memoized in a bounded byte-weighted LRU cache so render frames never
// re-run diffing on unchanged inputs.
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

func splitLinesKeepNonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// computeLineDiffUncached uses common prefix/suffix trimming plus Patience unique-line
// anchors so multi-hunk edits in large files (>500 lines) preserve unchanged middle
// stretches as DiffContext rather than collapsing into a single giant replace block.
func computeLineDiffUncached(oldText, newText string) []DiffLine {
	a := splitLinesKeepNonEmpty(oldText)
	b := splitLinesKeepNonEmpty(newText)
	out := make([]DiffLine, 0, len(a)+len(b))
	diffSliceAnchored(a, 0, b, 0, &out)
	return out
}

func diffSliceAnchored(a []string, baseA int, b []string, baseB int, out *[]DiffLine) {
	m, n := len(a), len(b)
	commonHead := 0
	for commonHead < m && commonHead < n && a[commonHead] == b[commonHead] {
		*out = append(*out, DiffLine{
			Kind:    DiffContext,
			OldLine: baseA + commonHead + 1,
			NewLine: baseB + commonHead + 1,
			Text:    a[commonHead],
		})
		commonHead++
	}
	if commonHead == m && commonHead == n {
		return
	}

	commonTail := 0
	for commonTail < m-commonHead && commonTail < n-commonHead && a[m-1-commonTail] == b[n-1-commonTail] {
		commonTail++
	}

	midA := a[commonHead : m-commonTail]
	midB := b[commonHead : n-commonTail]
	midBaseA := baseA + commonHead
	midBaseB := baseB + commonHead

	switch {
	case len(midA) == 0:
		for j, line := range midB {
			*out = append(*out, DiffLine{Kind: DiffAdded, NewLine: midBaseB + j + 1, Text: line})
		}
	case len(midB) == 0:
		for i, line := range midA {
			*out = append(*out, DiffLine{Kind: DiffRemoved, OldLine: midBaseA + i + 1, Text: line})
		}
	case len(midA)*len(midB) <= 250_000:
		diffSliceExactDP(midA, midBaseA, midB, midBaseB, out)
	default:
		anchors := patienceUniqueAnchors(midA, midB)
		if len(anchors) == 0 {
			for i, line := range midA {
				*out = append(*out, DiffLine{Kind: DiffRemoved, OldLine: midBaseA + i + 1, Text: line})
			}
			for j, line := range midB {
				*out = append(*out, DiffLine{Kind: DiffAdded, NewLine: midBaseB + j + 1, Text: line})
			}
		} else {
			prevA, prevB := 0, 0
			for _, anc := range anchors {
				diffSliceAnchored(midA[prevA:anc[0]], midBaseA+prevA, midB[prevB:anc[1]], midBaseB+prevB, out)
				*out = append(*out, DiffLine{
					Kind:    DiffContext,
					OldLine: midBaseA + anc[0] + 1,
					NewLine: midBaseB + anc[1] + 1,
					Text:    midA[anc[0]],
				})
				prevA = anc[0] + 1
				prevB = anc[1] + 1
			}
			diffSliceAnchored(midA[prevA:], midBaseA+prevA, midB[prevB:], midBaseB+prevB, out)
		}
	}

	for k := 0; k < commonTail; k++ {
		oi := m - commonTail + k
		ni := n - commonTail + k
		*out = append(*out, DiffLine{
			Kind:    DiffContext,
			OldLine: baseA + oi + 1,
			NewLine: baseB + ni + 1,
			Text:    a[oi],
		})
	}
}

func diffSliceExactDP(a []string, baseA int, b []string, baseB int, out *[]DiffLine) {
	m, n := len(a), len(b)
	dp := make([]int, (m+1)*(n+1))
	stride := n + 1
	for i := m - 1; i >= 0; i-- {
		row := i * stride
		nextRow := (i + 1) * stride
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[row+j] = dp[nextRow+j+1] + 1
			} else if dp[nextRow+j] >= dp[row+j+1] {
				dp[row+j] = dp[nextRow+j]
			} else {
				dp[row+j] = dp[row+j+1]
			}
		}
	}
	i, j := 0, 0
	for i < m && j < n {
		if a[i] == b[j] {
			*out = append(*out, DiffLine{Kind: DiffContext, OldLine: baseA + i + 1, NewLine: baseB + j + 1, Text: a[i]})
			i++
			j++
		} else if dp[(i+1)*stride+j] >= dp[i*stride+j+1] {
			*out = append(*out, DiffLine{Kind: DiffRemoved, OldLine: baseA + i + 1, Text: a[i]})
			i++
		} else {
			*out = append(*out, DiffLine{Kind: DiffAdded, NewLine: baseB + j + 1, Text: b[j]})
			j++
		}
	}
	for ; i < m; i++ {
		*out = append(*out, DiffLine{Kind: DiffRemoved, OldLine: baseA + i + 1, Text: a[i]})
	}
	for ; j < n; j++ {
		*out = append(*out, DiffLine{Kind: DiffAdded, NewLine: baseB + j + 1, Text: b[j]})
	}
}

// patienceUniqueAnchors finds the longest increasing subsequence of non-blank lines
// that appear exactly once in a and once in b.
func patienceUniqueAnchors(a, b []string) [][2]int {
	countA := make(map[string]int, len(a))
	posA := make(map[string]int, len(a))
	for i, s := range a {
		if strings.TrimSpace(s) == "" {
			continue
		}
		countA[s]++
		posA[s] = i
	}
	countB := make(map[string]int, len(b))
	posB := make(map[string]int, len(b))
	for j, s := range b {
		if countA[s] != 1 {
			continue
		}
		countB[s]++
		posB[s] = j
	}

	var pairs [][2]int
	for i, s := range a {
		if countA[s] == 1 && countB[s] == 1 {
			pairs = append(pairs, [2]int{i, posB[s]})
		}
	}
	if len(pairs) == 0 {
		return nil
	}

	// Longest Increasing Subsequence on pairs[*][1] (since pairs[*][0] is strictly increasing).
	tails := make([]int, 0, len(pairs))
	prev := make([]int, len(pairs))
	for k := range prev {
		prev[k] = -1
	}
	for k, p := range pairs {
		idx := sort.Search(len(tails), func(t int) bool {
			return pairs[tails[t]][1] >= p[1]
		})
		if idx > 0 {
			prev[k] = tails[idx-1]
		}
		if idx == len(tails) {
			tails = append(tails, k)
		} else {
			tails[idx] = k
		}
	}
	res := make([][2]int, len(tails))
	cur := tails[len(tails)-1]
	for t := len(tails) - 1; t >= 0; t-- {
		res[t] = pairs[cur]
		cur = prev[cur]
	}
	return res
}

// CollapseDiffContext folds unchanged context stretches longer than 2*radius+2 lines
// into compact hunk-separator lines so large file diffs stay scannable.
func CollapseDiffContext(lines []DiffLine, radius int) []DiffLine {
	if radius <= 0 || len(lines) <= radius*2+4 {
		return lines
	}
	hasChange := false
	keep := make([]bool, len(lines))
	for i, l := range lines {
		if l.Kind != DiffContext {
			hasChange = true
			lo := max(0, i-radius)
			hi := min(len(lines)-1, i+radius)
			for k := lo; k <= hi; k++ {
				keep[k] = true
			}
		}
	}
	if !hasChange {
		return lines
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
