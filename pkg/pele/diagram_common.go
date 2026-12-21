package pele

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

const defaultDirectionBreakpoint = 640.0

// FitWidth draws a chart whose plot can be any width so the whole diagram fits max_width.
func FitWidth(options *RenderOptions, natural, least float64, draw func(plot float64, fitted bool) Rendered) Rendered {
	result := draw(natural, false)
	if options == nil || options.MaxWidth == nil {
		return result
	}
	available := *options.MaxWidth
	if math.IsNaN(available) || available <= 0 || result.Width <= available {
		return result
	}
	floor := math.Min(least, natural)
	plot := natural
	result = draw(plot, true)
	for range 3 {
		if result.Width <= available || plot <= floor {
			break
		}
		plot = math.Max(floor, plot-(result.Width-available))
		result = draw(plot, true)
	}
	return result
}

func TitleRoom(options *RenderOptions) float64 {
	if options != nil && options.MaxWidth != nil && *options.MaxWidth > 0 {
		pad := 8.0
		if options.Padding != nil {
			pad = *options.Padding
		}
		return math.Max(80.0, *options.MaxWidth-2.0*pad)
	}
	return 4000.0
}

func TurnToFit(options *RenderOptions, draw func(turnDown bool) Rendered) Rendered {
	across := draw(false)
	if options == nil || options.MaxWidth == nil {
		return across
	}
	available := *options.MaxWidth
	if (options.AutoDirection != nil && !*options.AutoDirection) || math.IsNaN(available) || available <= 0 || across.Width <= available {
		return across
	}
	bp := defaultDirectionBreakpoint
	if options.DirectionBreakpoint != nil && *options.DirectionBreakpoint > 0 {
		bp = *options.DirectionBreakpoint
	}
	if available >= bp {
		return across
	}
	down := draw(true)
	if down.Width < across.Width {
		return down
	}
	return across
}

func RunsAcross(dir string) bool {
	return dir == "LR" || dir == "RL"
}

func Tighten(options *RenderOptions, draw func(tight bool) Rendered) Rendered {
	loose := draw(false)
	if options == nil || options.MaxWidth == nil {
		return loose
	}
	available := *options.MaxWidth
	if math.IsNaN(available) || available <= 0 || loose.Width <= available {
		return loose
	}
	tight := draw(true)
	if tight.Width < loose.Width {
		return tight
	}
	return loose
}

func isBrTagAt(s string, at int) (int, bool) {
	rest := s[at:]
	if len(rest) < 4 || !strings.EqualFold(rest[:3], "<br") {
		return 0, false
	}
	i := 3
	for i < len(rest) && (rest[i] == ' ' || rest[i] == '\t' || rest[i] == '\n' || rest[i] == '\r') {
		i++
	}
	if i < len(rest) && rest[i] == '/' {
		i++
	}
	if i < len(rest) && rest[i] == '>' {
		return at + i + 1, true
	}
	return 0, false
}

func PlainLabel(raw string, measurer TextMeasurer, size, maxW float64, base TextStyle) Label {
	if raw == "" {
		return EmptyLabel()
	}
	text := raw
	if strings.ContainsRune(raw, '<') || strings.Contains(raw, ":fa-") {
		var b strings.Builder
		b.Grow(len(raw) + 16)
		for i := 0; i < len(raw); {
			if raw[i] == '<' {
				if end, ok := isBrTagAt(raw, i); ok {
					b.WriteString(raw[i:end])
					i = end
					continue
				}
				b.WriteString("&lt;")
				i++
			} else if strings.HasPrefix(raw[i:], ":fa-") {
				b.WriteString("&colon;fa-")
				i += 4
			} else {
				r, sz := utf8.DecodeRuneInString(raw[i:])
				b.WriteRune(r)
				i += sz
			}
		}
		text = b.String()
	}
	return LayoutLabel(text, false, measurer, size, maxW, base, nil, nil)
}

func pairTildes(text string) string {
	count := strings.Count(text, "~")
	if count <= 1 {
		return text
	}
	lead := count%2 == 1 && strings.HasPrefix(text, "~")
	chars := []rune(text)
	var at []int
	start := 0
	if lead {
		start = 1
	}
	for i := start; i < len(chars); i++ {
		if chars[i] == '~' {
			at = append(at, i)
		}
	}
	lo, hi := 0, len(at)-1
	for lo < hi {
		chars[at[lo]] = '<'
		chars[at[hi]] = '>'
		lo++
		hi--
	}
	return string(chars)
}

func ParseGenericTypes(input string) string {
	if !strings.ContainsRune(input, '~') {
		return input
	}
	var sets []string
	start := 0
	for i := 0; i < len(input); i++ {
		if input[i] == ',' {
			sets = append(sets, input[start:i], ",")
			start = i + 1
		}
	}
	sets = append(sets, input[start:])
	var output []string
	for i := 0; i < len(sets); {
		if sets[i] == "," && i > 0 && i+1 < len(sets) && strings.Count(sets[i-1], "~") == 1 && strings.Count(sets[i+1], "~") == 1 {
			combined := sets[i-1] + "," + sets[i+1]
			output = output[:len(output)-1]
			output = append(output, pairTildes(combined))
			i += 2
			continue
		}
		output = append(output, pairTildes(sets[i]))
		i++
	}
	return strings.Join(output, "")
}

func IconSVG(name string, x, y, side float64, icons IconResolver) string {
	inner := ""
	if icons != nil {
		inner = icons(name)
	}
	return fmt.Sprintf(`<svg class="pele-icon" data-icon="%s" %s viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">%s</svg>`,
		EscText(name), RectBox(x, y, side, side), inner)
}

// --- Shared lexer helpers (ported from diagram/common/lex.rs) ---

func collapseSingleSpace(text string) string {
	trimmed := strings.TrimSpace(text)
	var out strings.Builder
	out.Grow(len(trimmed))
	inSpace := false
	for _, ch := range trimmed {
		if ch == ' ' || ch == '\t' {
			if !inSpace {
				out.WriteByte(' ')
				inSpace = true
			}
		} else {
			inSpace = false
			out.WriteRune(ch)
		}
	}
	return out.String()
}

func TitleValue(text string) string {
	if _, after, ok := strings.Cut(text, "title"); ok {
		return collapseSingleSpace(after)
	}
	return ""
}

func AccTitleValue(text string) string {
	if _, after, ok := strings.Cut(text, "accTitle"); ok {
		rest := after
		if _, after, ok := strings.Cut(rest, ":"); ok {
			return collapseSingleSpace(after)
		}
	}
	return ""
}

func AccDescrValue(text string) string {
	_, after, ok := strings.Cut(text, "accDescr")
	if !ok {
		return ""
	}
	rest := after
	p := 0
	for p < len(rest) && (rest[p] == ' ' || rest[p] == '\t') {
		p++
	}
	if p < len(rest) && rest[p] == ':' {
		return collapseSingleSpace(rest[p+1:])
	}
	if open := strings.IndexByte(rest, '{'); open >= 0 {
		if closeRel := strings.IndexByte(rest[open+1:], '}'); closeRel >= 0 {
			inner := rest[open+1 : open+1+closeRel]
			var lines []string
			for _, line := range strings.FieldsFunc(inner, func(r rune) bool { return r == '\n' || r == '\r' }) {
				trimmed := strings.TrimSpace(line)
				if trimmed != "" {
					lines = append(lines, collapseSingleSpace(trimmed))
				}
			}
			return strings.Join(lines, "\n")
		}
	}
	return ""
}

func SkipSpaces(src string, p int) int {
	n := len(src)
	for p < n {
		b := src[p]
		if b < 128 {
			if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == 0x0b || b == 0x0c {
				p++
			} else {
				break
			}
		} else {
			r, sz := utf8.DecodeRuneInString(src[p:])
			if IsSpace(r) {
				p += sz
			} else {
				break
			}
		}
	}
	return p
}
