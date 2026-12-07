package widgets

import (
	"github.com/egoist/mygo/style"
	"vibevalley.dev/vibevalley/kit/shiki"
)

// ShikiHighlight highlights source code using kit/shiki's VibeValley warm light/dark theme
// and converts tokens into CodeLines for GPU rendering in CodeBlock and MarkdownView.
func ShikiHighlight(lang, code string, dark bool) []CodeLine {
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
	return lines
}
