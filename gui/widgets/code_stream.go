package widgets

import (
	"github.com/egoist/mygo/style"
	"vibevalley.dev/vibevalley/pkg/shiki"
)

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
