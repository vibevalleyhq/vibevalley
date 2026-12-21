package motion

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"vibevalley.dev/vibevalley/pkg/shiki"
)

type shikiTokenOut struct {
	Content string `json:"content"`
	Color   string `json:"color,omitempty"`
}

// TextRunMetric is one kerning-preserved word or character box inside a laid-out block.
type TextRunMetric struct {
	Text  string  `json:"text"`
	X     float64 `json:"x"`     // left edge relative to line start [0..LineW]
	Y     float64 `json:"y"`     // top edge relative to block top [0..Height]
	W     float64 `json:"w"`     // advance width of this run
	H     float64 `json:"h"`     // line height
	LineW float64 `json:"lineW"` // total width of this run's line
	Line  int     `json:"line"`  // 0-based line index
	Index int     `json:"index"` // 0-based visible run index
}

// TextRunLayout is the measured block returned by __vvLayoutTextRuns.
type TextRunLayout struct {
	Width     float64         `json:"width"`
	Height    float64         `json:"height"`
	LineCount int             `json:"lineCount"`
	Runs      []TextRunMetric `json:"runs"`
}

var (
	shikiHostMu    sync.RWMutex
	shikiHostCache = make(map[string]string, 256)

	textRunMu    sync.RWMutex
	textRunCache = make(map[string]string, 256)
)

func resolveShikiThemeName(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "dark", "vitesse-dark":
		return shiki.ThemeVitesseDark
	case "light", "warm-light", "vitesse-light":
		return shiki.ThemeWarmLight
	case "warm-dark":
		return "vibevalley-warm-dark"
	default:
		return strings.TrimSpace(raw)
	}
}

func measureAdvanceFallback(text, fontSpec string, tracking float64) float64 {
	if text == "" {
		return 0
	}
	if w, ok := coreTextMeasure(text, fontSpec, tracking); ok && w >= 0 {
		return w
	}
	_, sz, _, _ := parseCSSFont(fontSpec)
	if sz <= 0 {
		sz = 28
	}
	lower := strings.ToLower(fontSpec)
	isMono := strings.Contains(lower, "mono") || strings.Contains(lower, "code") || strings.Contains(lower, "consolas")
	var sum float64
	runes := []rune(text)
	for i, r := range runes {
		switch {
		case isMono:
			if r >= 0x2E80 {
				sum += sz * 1.0
			} else {
				sum += sz * 0.60
			}
		case r == ' ':
			sum += sz * 0.27
		case r >= 0x2E80:
			sum += sz * 1.0
		case strings.ContainsRune("ilI1.,:;'|!jft", r):
			sum += sz * 0.31
		case strings.ContainsRune("mwMW@%", r):
			sum += sz * 0.84
		case unicode.IsUpper(r):
			sum += sz * 0.66
		default:
			sum += sz * 0.54
		}
		if i+1 < len(runes) {
			sum += tracking
		}
	}
	return sum
}

type textUnitSpan struct {
	start int
	end   int
	space bool
}

func splitIntoUnits(line string, charMode bool) []textUnitSpan {
	var out []textUnitSpan
	if line == "" {
		return out
	}
	if charMode {
		for idx, r := range line {
			end := idx + len(string(r))
			out = append(out, textUnitSpan{start: idx, end: end, space: unicode.IsSpace(r)})
		}
		return out
	}
	// Word mode: keep contiguous non-space words and contiguous whitespace tokens.
	curStart := 0
	curSpace := false
	for idx, r := range line {
		sp := unicode.IsSpace(r)
		if idx == 0 {
			curSpace = sp
			continue
		}
		if sp != curSpace {
			out = append(out, textUnitSpan{start: curStart, end: idx, space: curSpace})
			curStart = idx
			curSpace = sp
		}
	}
	out = append(out, textUnitSpan{start: curStart, end: len(line), space: curSpace})
	return out
}

func wrapParagraphLines(para, fontSpec string, maxWidth, tracking float64) []string {
	if maxWidth <= 0 || para == "" {
		return []string{para}
	}
	words := strings.Fields(para)
	if len(words) <= 1 {
		return []string{para}
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		cand := cur + " " + w
		if measureAdvanceFallback(cand, fontSpec, tracking) <= maxWidth {
			cur = cand
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	lines = append(lines, cur)
	return lines
}

func computeTextRunLayout(text, fontSpec, mode string, maxWidth, lineHeight, tracking float64) TextRunLayout {
	registerMotionBuiltinFonts()
	_, sz, _, _ := parseCSSFont(fontSpec)
	if sz <= 0 {
		sz = 36
	}
	if lineHeight <= 0 {
		lineHeight = math.Round(sz * 1.28)
	}
	charMode := strings.EqualFold(strings.TrimSpace(mode), "char") || strings.EqualFold(strings.TrimSpace(mode), "chars")

	var wrapped []string
	for para := range strings.SplitSeq(text, "\n") {
		wrapped = append(wrapped, wrapParagraphLines(para, fontSpec, maxWidth, tracking)...)
	}
	if len(wrapped) == 0 {
		wrapped = []string{""}
	}

	var runs []TextRunMetric
	var maxLineW float64
	runIdx := 0

	for lineNo, ln := range wrapped {
		lineW := measureAdvanceFallback(ln, fontSpec, tracking)
		if lineW > maxLineW {
			maxLineW = lineW
		}
		spans := splitIntoUnits(ln, charMode)
		prevAdv := 0.0
		for _, sp := range spans {
			endAdv := measureAdvanceFallback(ln[:sp.end], fontSpec, tracking)
			w := max(0, endAdv-prevAdv)
			if !sp.space {
				runs = append(runs, TextRunMetric{
					Text:  ln[sp.start:sp.end],
					X:     prevAdv,
					Y:     float64(lineNo) * lineHeight,
					W:     w,
					H:     lineHeight,
					LineW: lineW,
					Line:  lineNo,
					Index: runIdx,
				})
				runIdx++
			}
			prevAdv = endAdv
		}
	}

	return TextRunLayout{
		Width:     maxLineW,
		Height:    float64(len(wrapped)) * lineHeight,
		LineCount: len(wrapped),
		Runs:      runs,
	}
}

func installDesignHostGlobals(rt *moejs.Runtime) {
	shikiFn := rt.Function("__vvShikiTokens", 3, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) < 1 {
			return rt.ParseJSONString("[]")
		}
		code := args[0].String()
		lang := "ts"
		if len(args) >= 2 && !args[1].IsUndefined() {
			if s := strings.TrimSpace(args[1].String()); s != "" {
				lang = s
			}
		}
		rawTheme := ""
		if len(args) >= 3 && !args[2].IsUndefined() {
			rawTheme = args[2].String()
		}
		theme := resolveShikiThemeName(rawTheme)
		cacheKey := theme + "\x00" + lang + "\x00" + code

		shikiHostMu.RLock()
		cached, ok := shikiHostCache[cacheKey]
		shikiHostMu.RUnlock()
		if ok {
			return rt.ParseJSONString(cached)
		}

		hc, _ := shiki.DefaultHighlighter().Highlight(code, lang, theme)
		if hc == nil && theme != shiki.ThemeVitesseDark {
			hc, _ = shiki.DefaultHighlighter().Highlight(code, lang, shiki.ThemeVitesseDark)
		}
		var out [][]shikiTokenOut
		if hc == nil {
			for ln := range strings.SplitSeq(code, "\n") {
				if ln == "" {
					out = append(out, []shikiTokenOut{})
				} else {
					out = append(out, []shikiTokenOut{{Content: ln}})
				}
			}
		} else {
			out = make([][]shikiTokenOut, len(hc.Lines))
			for i, ln := range hc.Lines {
				row := make([]shikiTokenOut, 0, len(ln.Tokens))
				for _, tok := range ln.Tokens {
					col := ""
					if tok.HasColor {
						col = fmt.Sprintf("#%02x%02x%02x", tok.Color.R, tok.Color.G, tok.Color.B)
					}
					row = append(row, shikiTokenOut{Content: tok.Text, Color: col})
				}
				out[i] = row
			}
		}
		b, err := json.Marshal(out)
		if err != nil {
			return rt.ParseJSONString("[]")
		}
		s := string(b)
		shikiHostMu.Lock()
		if len(shikiHostCache) > 4000 {
			clear(shikiHostCache)
		}
		shikiHostCache[cacheKey] = s
		shikiHostMu.Unlock()
		return rt.ParseJSONString(s)
	})
	_ = rt.SetGlobal("__vvShikiTokens", shikiFn)

	layoutRunsFn := rt.Function("__vvLayoutTextRuns", 6, func(_ *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		if len(args) < 2 {
			return rt.ParseJSONString(`{"width":0,"height":0,"lineCount":0,"runs":[]}`)
		}
		text := args[0].String()
		fontSpec := args[1].String()
		mode := "word"
		if len(args) >= 3 && !args[2].IsUndefined() {
			mode = args[2].String()
		}
		parseOpt := func(idx int) float64 {
			if len(args) <= idx || args[idx].IsUndefined() {
				return 0
			}
			v, _ := strconv.ParseFloat(strings.TrimSpace(args[idx].String()), 64)
			return v
		}
		maxW := parseOpt(3)
		lh := parseOpt(4)
		tracking := parseOpt(5)

		key := fmt.Sprintf("%s\x00%s\x00%.1f\x00%.1f\x00%.2f\x00%s", fontSpec, mode, maxW, lh, tracking, text)
		textRunMu.RLock()
		cached, hit := textRunCache[key]
		textRunMu.RUnlock()
		if hit {
			return rt.ParseJSONString(cached)
		}

		res := computeTextRunLayout(text, fontSpec, mode, maxW, lh, tracking)
		b, err := json.Marshal(res)
		if err != nil {
			return rt.ParseJSONString(`{"width":0,"height":0,"lineCount":0,"runs":[]}`)
		}
		s := string(b)
		textRunMu.Lock()
		if len(textRunCache) >= 4096 {
			clear(textRunCache)
		}
		textRunCache[key] = s
		textRunMu.Unlock()
		return rt.ParseJSONString(s)
	})
	_ = rt.SetGlobal("__vvLayoutTextRuns", layoutRunsFn)
}
