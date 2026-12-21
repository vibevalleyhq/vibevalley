package chart

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf16"
)

// TextMetrics is the measured bounding box of a single line of text in CSS/SVG pixels.
type TextMetrics struct {
	Width  float64
	Height float64
}

// TextMeasurer is a pluggable text measurement hook so callers (e.g. mygo/ui Painter)
// can supply exact shaped font metrics while keeping a deterministic pure-Go default.
type TextMeasurer interface {
	Measure(text string, fontSize float64, bold bool) TextMetrics
}

// DefaultTextMeasurer is a deterministic pure-Go ASCII + CJK text measurer.
type DefaultTextMeasurer struct{}

// Measure estimates text width and height for ASCII and CJK strings.
func (DefaultTextMeasurer) Measure(text string, fontSize float64, bold bool) TextMetrics {
	units := 0.0
	for _, r := range text {
		units += charEmWidth(r)
	}
	weightFactor := 1.0
	if bold {
		weightFactor = 1.05
	}
	return TextMetrics{
		Width:  units * fontSize * weightFactor,
		Height: fontSize * 1.25,
	}
}

// IsWideChar returns whether a rune occupies a full-width CJK/wide cell.
func IsWideChar(r rune) bool {
	cp := uint32(r)
	return (cp >= 0x1100 && cp <= 0x115F) ||
		(cp >= 0x2329 && cp <= 0x232A) ||
		(cp >= 0x2E80 && cp <= 0x303E) ||
		(cp >= 0x3040 && cp <= 0x33FF) ||
		(cp >= 0x3400 && cp <= 0x4DBF) ||
		(cp >= 0x4E00 && cp <= 0xA4CF) ||
		(cp >= 0xA960 && cp <= 0xA97F) ||
		(cp >= 0xAC00 && cp <= 0xD7A3) ||
		(cp >= 0xF900 && cp <= 0xFAFF) ||
		(cp >= 0xFE10 && cp <= 0xFE19) ||
		(cp >= 0xFE30 && cp <= 0xFE6F) ||
		(cp >= 0xFF00 && cp <= 0xFF60) ||
		(cp >= 0xFFE0 && cp <= 0xFFE6) ||
		(cp >= 0x1F300 && cp <= 0x1FAFF) ||
		(cp >= 0x20000 && cp <= 0x3FFFD)
}

const (
	inlineNarrowChars = " iljtfrI.,:;'|!()[]`"
	inlineBroadChars  = "mwMW@%"
)

func inlineCharWidthXHeight(r rune) float64 {
	if IsWideChar(r) {
		return 2.0
	}
	if strings.ContainsRune(inlineNarrowChars, r) {
		return 0.55
	}
	if strings.ContainsRune(inlineBroadChars, r) {
		return 1.5
	}
	if r >= 'A' && r <= 'Z' {
		return 1.25
	}
	return 1.0
}

// BoundaryAtX returns the UTF-16 code-unit boundary in line nearest to x points
// from its start, given a font's xHeight.
func BoundaryAtX(line string, x, xHeight float64) uint32 {
	if !isFinite(x) || !isFinite(xHeight) || x <= 0.0 || xHeight <= 0.0 {
		return 0
	}
	walked := 0.0
	var index uint32
	for _, r := range line {
		width := inlineCharWidthXHeight(r) * xHeight
		if walked+width/2.0 >= x {
			return index
		}
		walked += width
		u16Len := uint32(utf16.RuneLen(r))
		if u16Len == 0 {
			u16Len = 1
		}
		if math.MaxUint32-index < u16Len {
			index = math.MaxUint32
		} else {
			index += u16Len
		}
	}
	return index
}

func charEmWidth(r rune) float64 {
	if unicode.IsControl(r) {
		return 0.0
	}
	if IsWideChar(r) {
		cp := uint32(r)
		if cp >= 0x1F300 && cp <= 0x1FAFF {
			return 1.15
		}
		return 1.02
	}
	switch r {
	case ' ', 'i', 'l', 'I', '|', '!', '.', ',', ':', ';', '\'', '`':
		return 0.28
	case 'f', 'j', 'r', 't', '(', ')', '[', ']', '{', '}', '/', '\\', '-':
		return 0.36
	case 'm', 'w', 'M', 'W', '@', '%', '&', 'Q', 'G', 'O':
		return 0.80
	default:
		switch {
		case r >= '0' && r <= '9':
			return 0.58
		case r >= 'A' && r <= 'Z':
			return 0.68
		case r >= 'a' && r <= 'z':
			return 0.54
		default:
			return 0.58
		}
	}
}

func isKinsokuNoLineStart(r rune) bool {
	switch r {
	case '，', '。', '、', '！', '？', '：', '；', '）', '】', '》', '」', '』',
		',', '.', '!', '?', ':', ';', ')', ']', '}':
		return true
	default:
		return false
	}
}

// WrapText wraps text to fit maxWidth, breaking on spaces for Latin text and
// per-character (with kinsoku punctuation rules) for CJK text.
func WrapText(text string, maxWidth, fontSize float64, bold bool, measurer TextMeasurer) []string {
	if measurer == nil {
		measurer = DefaultTextMeasurer{}
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	if maxWidth <= fontSize || measurer.Measure(trimmed, fontSize, bold).Width <= maxWidth {
		return []string{trimmed}
	}

	var lines []string
	for rawLine := range strings.SplitSeq(trimmed, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		wrapParagraph(line, maxWidth, fontSize, bold, measurer, &lines)
	}
	return lines
}

func wrapParagraph(text string, maxWidth, fontSize float64, bold bool, measurer TextMeasurer, out *[]string) {
	var tokens []string
	var current strings.Builder
	for _, r := range text {
		if unicode.IsSpace(r) {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
			tokens = append(tokens, " ")
		} else if IsWideChar(r) {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
			if isKinsokuNoLineStart(r) && len(tokens) > 0 && tokens[len(tokens)-1] != " " {
				tokens[len(tokens)-1] += string(r)
			} else {
				tokens = append(tokens, string(r))
			}
		} else {
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}

	line := ""
	for _, token := range tokens {
		if token == " " {
			if line != "" && !strings.HasSuffix(line, " ") {
				line += " "
			}
			continue
		}

		candidate := token
		if line != "" {
			candidate = line + token
		}

		if measurer.Measure(candidate, fontSize, bold).Width <= maxWidth {
			line = candidate
			continue
		}

		trimmedLine := strings.TrimRightFunc(line, unicode.IsSpace)
		if trimmedLine != "" {
			*out = append(*out, trimmedLine)
			line = ""
		}

		// Single token wider than maxWidth: hard-wrap by rune.
		if measurer.Measure(token, fontSize, bold).Width > maxWidth {
			chunk := ""
			for _, r := range token {
				next := chunk + string(r)
				if chunk != "" && measurer.Measure(next, fontSize, bold).Width > maxWidth {
					*out = append(*out, chunk)
					chunk = string(r)
				} else {
					chunk = next
				}
			}
			line = chunk
		} else {
			line = token
		}
	}

	finalLine := strings.TrimSpace(line)
	if finalLine != "" {
		*out = append(*out, finalLine)
	}
}

// TruncateText truncates text with an ellipsis (`…`) so it fits within maxWidth.
func TruncateText(text string, maxWidth, fontSize float64, bold bool, measurer TextMeasurer) string {
	if measurer == nil {
		measurer = DefaultTextMeasurer{}
	}
	if measurer.Measure(text, fontSize, bold).Width <= maxWidth {
		return text
	}
	const ellipsis = "…"
	ellipsisW := measurer.Measure(ellipsis, fontSize, bold).Width
	if maxWidth <= ellipsisW {
		return ellipsis
	}
	kept := ""
	for _, r := range text {
		next := kept + string(r)
		if measurer.Measure(next, fontSize, bold).Width+ellipsisW > maxWidth {
			break
		}
		kept = next
	}
	return strings.TrimRightFunc(kept, unicode.IsSpace) + ellipsis
}
