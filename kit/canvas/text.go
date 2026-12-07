package canvas

import (
	"strings"
	"unicode"
)

// StyledLine represents a wrapped text line with heading/bold styling.
type StyledLine struct {
	Text     string
	FontSize float64
	Bold     bool
}

// LayoutMarkdownLines splits and wraps simplified Markdown text for card rendering.
func LayoutMarkdownLines(text string, maxWidth, baseFontSize float64) []StyledLine {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	rawLines := strings.Split(normalized, "\n")
	out := make([]StyledLine, 0, len(rawLines))
	for _, raw := range rawLines {
		trimmed := strings.TrimRightFunc(raw, unicode.IsSpace)
		if trimmed == "" {
			out = append(out, StyledLine{
				Text:     "",
				FontSize: baseFontSize * 0.7,
				Bold:     false,
			})
			continue
		}
		var clean string
		fontSize := baseFontSize
		bold := false
		switch {
		case strings.HasPrefix(trimmed, "### "):
			clean = SimplifyMarkdownInline(trimmed[4:])
			fontSize = baseFontSize * 1.05
			bold = true
		case strings.HasPrefix(trimmed, "## "):
			clean = SimplifyMarkdownInline(trimmed[3:])
			fontSize = baseFontSize * 1.15
			bold = true
		case strings.HasPrefix(trimmed, "# "):
			clean = SimplifyMarkdownInline(trimmed[2:])
			fontSize = baseFontSize * 1.28
			bold = true
		case strings.HasPrefix(trimmed, "- "):
			clean = "• " + SimplifyMarkdownInline(trimmed[2:])
		case strings.HasPrefix(trimmed, "* "):
			clean = "• " + SimplifyMarkdownInline(trimmed[2:])
		default:
			clean = SimplifyMarkdownInline(trimmed)
		}

		for _, wrapped := range WrapText(clean, maxWidth, fontSize) {
			out = append(out, StyledLine{
				Text:     wrapped,
				FontSize: fontSize,
				Bold:     bold,
			})
		}
	}
	return out
}

// SimplifyMarkdownInline replaces inline Markdown [label](url) links with label.
func SimplifyMarkdownInline(input string) string {
	var out strings.Builder
	out.Grow(len(input))
	rest := input
	for {
		openBracket := strings.IndexByte(rest, '[')
		if openBracket < 0 {
			out.WriteString(rest)
			break
		}
		out.WriteString(rest[:openBracket])
		afterOpen := rest[openBracket+1:]
		if closeBracket := strings.Index(afterOpen, "]("); closeBracket >= 0 {
			label := afterOpen[:closeBracket]
			afterMid := afterOpen[closeBracket+2:]
			if closeParen := strings.IndexByte(afterMid, ')'); closeParen >= 0 {
				out.WriteString(label)
				rest = afterMid[closeParen+1:]
				continue
			}
		}
		out.WriteByte('[')
		rest = afterOpen
	}
	return out.String()
}

func charWidthFactor(ch rune) float64 {
	if ch < 128 {
		switch ch {
		case 'i', 'l', 'I', '!', '.', ',', ':', ';', '|', '\'':
			return 0.32
		case 'm', 'w', 'M', 'W':
			return 0.85
		default:
			return 0.56
		}
	}
	return 1.0
}

// EstimateTextWidth approximates the rendered width of text at fontSize.
func EstimateTextWidth(text string, fontSize float64) float64 {
	var total float64
	for _, ch := range text {
		total += charWidthFactor(ch)
	}
	return total * fontSize
}

func splitInclusiveWhitespace(s string) []string {
	var parts []string
	start := 0
	for i, r := range s {
		if unicode.IsSpace(r) {
			end := i + len(string(r))
			parts = append(parts, s[start:end])
			start = end
		}
	}
	if start < len(s) {
		parts = append(parts, s[start:])
	}
	return parts
}

// WrapText wraps text to fit within maxWidth at fontSize, breaking long tokens at rune boundaries.
func WrapText(text string, maxWidth, fontSize float64) []string {
	if text == "" {
		return []string{""}
	}
	var lines []string
	var current strings.Builder
	var currentW float64

	for _, word := range splitInclusiveWhitespace(text) {
		wordW := EstimateTextWidth(word, fontSize)
		if current.Len() > 0 && currentW+wordW > maxWidth {
			lines = append(lines, strings.TrimRightFunc(current.String(), unicode.IsSpace))
			current.Reset()
			currentW = 0
		}
		if wordW <= maxWidth {
			current.WriteString(word)
			currentW += wordW
		} else {
			for _, ch := range word {
				cw := charWidthFactor(ch) * fontSize
				if current.Len() > 0 && currentW+cw > maxWidth {
					lines = append(lines, strings.TrimRightFunc(current.String(), unicode.IsSpace))
					current.Reset()
					currentW = 0
				}
				current.WriteRune(ch)
				currentW += cw
			}
		}
	}

	if current.Len() > 0 || len(lines) == 0 {
		lines = append(lines, strings.TrimRightFunc(current.String(), unicode.IsSpace))
	}
	return lines
}

// ExtractURLHost extracts the host[:port] from an authority URI, or returns ("", false).
func ExtractURLHost(rawURL string) (string, bool) {
	_, afterScheme, ok := strings.Cut(rawURL, "://")
	if !ok {
		return "", false
	}
	hostPort := afterScheme
	if idx := strings.IndexAny(hostPort, "/?#"); idx >= 0 {
		hostPort = hostPort[:idx]
	}
	host := hostPort
	if idx := strings.LastIndexByte(hostPort, '@'); idx >= 0 {
		host = hostPort[idx+1:]
	}
	if host == "" {
		return "", false
	}
	return host, true
}

// EscapeXML escapes XML special characters for safe SVG text/attribute embedding.
func EscapeXML(input string) string {
	var b strings.Builder
	b.Grow(len(input))
	for i := 0; i < len(input); i++ {
		switch input[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			b.WriteByte(input[i])
		}
	}
	return b.String()
}
