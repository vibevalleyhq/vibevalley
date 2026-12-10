package widgets

import (
	"hash/maphash"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	"vibevalley.dev/vibevalley/pkg/cache"
	"vibevalley.dev/vibevalley/pkg/shiki"
)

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
