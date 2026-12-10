package exporthtml

import (
	"fmt"
	"html"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/shiki"
)

const exportPrintThemeName = "vv-print-light"

var (
	exportHighlighterOnce sync.Once
	exportHighlighterInst *shiki.Highlighter
)

func getExportHighlighter() *shiki.Highlighter {
	exportHighlighterOnce.Do(func() {
		hl := shiki.NewHighlighter()
		_, _ = hl.RegisterThemePalette(shiki.ThemePalette{
			Name:           exportPrintThemeName,
			DisplayName:    "VibeValley Print Light",
			Mode:           shiki.ModeLight,
			EditorFg:       "#1F1914",
			EditorBg:       "#F6F4F0",
			Comment:        "#7A7067",
			Keyword:        "#A83A2C",
			Operator:       "#5E5852",
			String:         "#3B6E24",
			Escape:         "#9A5B13",
			Constant:       "#9A5B13",
			Function:       "#2C6AA3",
			Type:           "#6E56CF",
			Tag:            "#4D7A2A",
			Attribute:      "#7A7067",
			LanguageVar:    "#9A5B13",
			MarkupText:     "#1F1914",
			MarkupCode:     "#4D7A2A",
			MarkupInserted: "#3B6E24",
			MarkupDeleted:  "#A83A2C",
			MarkupChanged:  "#2C6AA3",
			Invalid:        "#A83A2C",
		})
		exportHighlighterInst = hl
	})
	return exportHighlighterInst
}

// RenderCodeHTML renders a code block as <pre class="code"> with syntax-highlighted inline spans
// via kit/shiki using the light print theme; unknown or plain languages render as escaped plain text.
func RenderCodeHTML(language *string, code string) string {
	lang := "plaintext"
	if language != nil {
		if t := strings.TrimSpace(*language); t != "" {
			lang = t
		}
	}

	var out strings.Builder
	out.Grow(len(code) + 128)
	out.WriteString(`<pre class="code">`)
	if lang != "" && !strings.EqualFold(lang, "plaintext") {
		fmt.Fprintf(&out, `<span class="lang">%s</span>`, html.EscapeString(lang))
	}
	out.WriteString("<code>")

	hl := getExportHighlighter()
	highlighted, err := hl.Highlight(code, lang, exportPrintThemeName)
	if err == nil && highlighted != nil && highlighted.Highlighted {
		for idx, line := range highlighted.Lines {
			if idx > 0 {
				out.WriteByte('\n')
			}
			if len(line.Tokens) == 0 {
				out.WriteString(html.EscapeString(line.Text))
				continue
			}
			for _, tok := range line.Tokens {
				text := html.EscapeString(tok.Text)
				if tok.HasColor && !tok.Color.IsZero() {
					fmt.Fprintf(&out, `<span style="color:%s">%s</span>`, tok.Color.Hex(), text)
				} else {
					out.WriteString(text)
				}
			}
		}
	} else {
		out.WriteString(html.EscapeString(code))
	}

	out.WriteString("</code></pre>")
	return out.String()
}
