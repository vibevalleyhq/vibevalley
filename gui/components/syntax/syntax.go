// Package syntax bridges pkg/shiki syntax highlighting into gui/widgets CodeLine
// slices with bounded caching and incremental streaming support.
package syntax

import (
	"hash/maphash"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/pkg/shiki"
)

const shikiLineCacheMaxEntries = 512

type shikiCacheKey struct {
	h1     uint64
	h2     uint64
	length int
	lang   string
	dark   bool
}

var (
	codeHashSeedA = maphash.MakeSeed()
	codeHashSeedB = maphash.MakeSeed()

	shikiCacheMu   sync.RWMutex
	shikiLineCache = make(map[shikiCacheKey][]widgets.CodeLine, 64)
	shikiCacheHits uint64
	shikiCacheMiss uint64
)

// ShikiHighlight highlights source code using pkg/shiki's VibeValley warm light/dark theme
// and converts tokens into widgets.CodeLines for GPU rendering in CodeBlock.
func ShikiHighlight(lang, code string, dark bool) []widgets.CodeLine {
	key := shikiCacheKey{
		h1:     maphash.String(codeHashSeedA, code),
		h2:     maphash.String(codeHashSeedB, code),
		length: len(code),
		lang:   lang,
		dark:   dark,
	}
	shikiCacheMu.RLock()
	if cached, ok := shikiLineCache[key]; ok {
		shikiCacheMu.RUnlock()
		shikiCacheMu.Lock()
		shikiCacheHits++
		shikiCacheMu.Unlock()
		return cached
	}
	shikiCacheMu.RUnlock()

	hc := shiki.HighlightMode(code, lang, dark)
	if hc == nil || len(hc.Lines) == 0 {
		return nil
	}
	lines := ConvertShikiHighlightedCode(hc)
	shikiCacheMu.Lock()
	shikiCacheMiss++
	if len(shikiLineCache) >= shikiLineCacheMaxEntries {
		clear(shikiLineCache)
	}
	shikiLineCache[key] = lines
	shikiCacheMu.Unlock()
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

// ConvertShikiHighlightedCode converts a pkg/shiki HighlightedCode into widget CodeLines.
func ConvertShikiHighlightedCode(hc *shiki.HighlightedCode) []widgets.CodeLine {
	if hc == nil || len(hc.Lines) == 0 {
		return nil
	}
	defaultFG := style.RGBA(hc.Foreground.R, hc.Foreground.G, hc.Foreground.B, float32(hc.Foreground.A)/255.0)
	lines := make([]widgets.CodeLine, len(hc.Lines))
	for i, hl := range hc.Lines {
		lines[i] = convertShikiLine(i+1, hl, defaultFG)
	}
	return lines
}

func convertShikiLine(num int, hl shiki.HighlightedLine, defaultFG style.Color) widgets.CodeLine {
	tokens := make([]widgets.CodeToken, len(hl.Tokens))
	for j, tok := range hl.Tokens {
		fg := defaultFG
		if tok.HasColor {
			fg = style.RGBA(tok.Color.R, tok.Color.G, tok.Color.B, float32(tok.Color.A)/255.0)
		}
		tokens[j] = widgets.CodeToken{
			Text:      tok.Text,
			Color:     fg,
			Bold:      tok.FontStyle.IsBold(),
			Italic:    tok.FontStyle.IsItalic(),
			Underline: tok.FontStyle.IsUnderline(),
		}
	}
	return widgets.CodeLine{Number: num, Tokens: tokens}
}

// StreamCodeHighlighter wraps shiki.StreamHighlighter and caches converted CodeLine
// prefixes so streaming code fences highlight in O(delta) without polluting shikiLineCache.
type StreamCodeHighlighter struct {
	sh             *shiki.StreamHighlighter
	lang           string
	dark           bool
	convertedLines []widgets.CodeLine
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

// Update incrementally highlights code and returns the full []widgets.CodeLine slice, reusing
// already-converted committed lines whenever code grows monotonically.
func (s *StreamCodeHighlighter) Update(lang, code string, dark bool) []widgets.CodeLine {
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
	reuse := max(0, len(s.convertedLines)-1)
	if reuse > n {
		reuse = 0
	}
	if cap(s.convertedLines) < n {
		grown := make([]widgets.CodeLine, n, max(n*2, 32))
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
