package pele

import (
	"fmt"
	"math"
	"strings"
	"unicode"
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
	for round := 0; round < 3; round++ {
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

func CapWidth(options *RenderOptions, natural, least, around float64) float64 {
	if options != nil && options.MaxWidth != nil && *options.MaxWidth > 0 {
		return math.Max(math.Min(least, natural), math.Min(natural, *options.MaxWidth-around))
	}
	return natural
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

type Fitted struct {
	Text  string
	Size  float64
	Width float64
}

func FitText(text string, maxW, size, minSize float64, measurer TextMeasurer, style TextStyle) (Fitted, bool) {
	if text == "" || maxW <= 0 {
		return Fitted{}, false
	}
	if measurer == nil {
		measurer = DefaultMeasurer
	}
	w := measurer.Width(text, size, style)
	if w <= maxW {
		return Fitted{Text: text, Size: size, Width: w}, true
	}
	fitted := math.Max(minSize, math.Floor((size*maxW)/w))
	for fitted >= minSize {
		w = measurer.Width(text, fitted, style)
		if w <= maxW {
			return Fitted{Text: text, Size: fitted, Width: w}, true
		}
		fitted -= 1.0
	}
	chars := []rune(text)
	lo := 0
	hi := len(chars) - 1
	if hi < 0 {
		hi = 0
	}
	for lo < hi {
		mid := (lo + hi + 1) >> 1
		cand := strings.TrimRightFunc(string(chars[:mid]), unicode.IsSpace) + "…"
		if measurer.Width(cand, minSize, style) <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo == 0 {
		return Fitted{}, false
	}
	cut := strings.TrimRightFunc(string(chars[:lo]), unicode.IsSpace) + "…"
	w = measurer.Width(cut, minSize, style)
	if w <= maxW {
		return Fitted{Text: cut, Size: minSize, Width: w}, true
	}
	return Fitted{}, false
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

func FitLabel(raw string, measurer TextMeasurer, size, maxW float64, base TextStyle) Label {
	label := PlainLabel(raw, measurer, size, maxW, base)
	if raw == "" || label.Width <= maxW {
		return label
	}
	if measurer == nil {
		measurer = DefaultMeasurer
	}
	var out strings.Builder
	out.Grow(len(raw) + 16)
	width := 0.0
	for i := 0; i < len(raw); {
		var unitEnd int
		if end, ok := isBrTagAt(raw, i); ok {
			unitEnd = end
		} else if end, ok := encodedPlaceholderEnd(raw, i); ok {
			unitEnd = end
		} else if end, ok := htmlEntityEnd(raw, i); ok {
			unitEnd = end
		} else {
			_, sz := utf8.DecodeRuneInString(raw[i:])
			unitEnd = i + sz
		}
		unit := raw[i:unitEnd]
		if strings.TrimSpace(unit) == "" || (len(unit) > 2 && strings.HasPrefix(unit, "<")) {
			width = 0.0
		} else {
			sample := unit
			if len(unit) > 2 && utf8.RuneCountInString(unit) > 1 {
				sample = "x"
			}
			w := measurer.Width(sample, size, base)
			if width > 0 && width+w > maxW {
				out.WriteByte('\n')
				width = 0.0
			}
			width += w
		}
		out.WriteString(unit)
		i = unitEnd
	}
	return PlainLabel(out.String(), measurer, size, maxW, base)
}

func encodedPlaceholderEnd(s string, at int) (int, bool) {
	rest, ok := strings.CutPrefix(s[at:], entityOpen)
	if !ok {
		return 0, false
	}
	rest = strings.TrimPrefix(rest, entityDegree)
	wordLen := 0
	for wordLen < len(rest) && IsWord(rune(rest[wordLen])) {
		wordLen++
	}
	if wordLen == 0 {
		return 0, false
	}
	after := rest[wordLen:]
	if strings.HasPrefix(after, entityClose) {
		consumed := len(s[at:]) - len(after) + len(entityClose)
		return at + consumed, true
	}
	return 0, false
}

func htmlEntityEnd(s string, at int) (int, bool) {
	rest, ok := strings.CutPrefix(s[at:], "&")
	if !ok {
		return 0, false
	}
	rest = strings.TrimPrefix(rest, "#")
	wordLen := 0
	for wordLen < len(rest) && IsWord(rune(rest[wordLen])) {
		wordLen++
	}
	if wordLen == 0 {
		return 0, false
	}
	if wordLen < len(rest) && rest[wordLen] == ';' {
		consumed := len(s[at:]) - len(rest) + wordLen + 1
		return at + consumed, true
	}
	return 0, false
}

func WordAt(src string, at int, word string) bool {
	if at+len(word) > len(src) {
		return false
	}
	for k := 0; k < len(word); k++ {
		c := src[at+k]
		w := word[k]
		if c != w && !(w >= 'a' && w <= 'z' && c == w-32) {
			return false
		}
	}
	return true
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
	if idx := strings.Index(text, "title"); idx >= 0 {
		return collapseSingleSpace(text[idx+5:])
	}
	return ""
}

func AccTitleValue(text string) string {
	if idx := strings.Index(text, "accTitle"); idx >= 0 {
		rest := text[idx+8:]
		if colon := strings.IndexByte(rest, ':'); colon >= 0 {
			return collapseSingleSpace(rest[colon+1:])
		}
	}
	return ""
}

func AccDescrValue(text string) string {
	idx := strings.Index(text, "accDescr")
	if idx < 0 {
		return ""
	}
	rest := text[idx+8:]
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

func StringValue(text string) string {
	if len(text) < 2 {
		return ""
	}
	inner := text[1 : len(text)-1]
	if !strings.ContainsRune(inner, '\\') {
		return inner
	}
	var out strings.Builder
	out.Grow(len(inner))
	for i := 0; i < len(inner); {
		if inner[i] == '\\' && i+1 < len(inner) {
			i++
			r, sz := utf8.DecodeRuneInString(inner[i:])
			switch r {
			case 'b':
				out.WriteByte('\b')
			case 'f':
				out.WriteByte('\f')
			case 'n':
				out.WriteByte('\n')
			case 'r':
				out.WriteByte('\r')
			case 't':
				out.WriteByte('\t')
			case 'v':
				out.WriteByte('\v')
			case '0':
				out.WriteByte(0)
			default:
				out.WriteRune(r)
			}
			i += sz
		} else {
			r, sz := utf8.DecodeRuneInString(inner[i:])
			out.WriteRune(r)
			i += sz
		}
	}
	return out.String()
}

func ScanKeyword(src string, at int, word string) (int, bool) {
	if !strings.HasPrefix(src[at:], word) {
		return 0, false
	}
	end := at + len(word)
	rest := src[end:]
	if rest == "" || strings.HasPrefix(rest, "%%") || isFirstRuneSpace(rest) {
		return end, true
	}
	return 0, false
}

func ScanWhitespace(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	return p, p > at
}

func ScanNewline(src string, at int) (int, bool) {
	if at+1 < len(src) && src[at] == '\r' && src[at+1] == '\n' {
		return at + 2, true
	}
	if at < len(src) && src[at] == '\n' {
		return at + 1, true
	}
	return 0, false
}

func ScanSingleLineComment(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if p+1 < len(src) && src[p] == '%' && src[p+1] == '%' {
		p += 2
		for p < len(src) && src[p] != '\n' && src[p] != '\r' {
			p++
		}
		return p, true
	}
	return 0, false
}

func ScanString(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	quote := src[at]
	if quote != '"' && quote != '\'' {
		return 0, false
	}
	p := at + 1
	for p < len(src) {
		b := src[p]
		if b == quote {
			return p + 1, true
		}
		if b == '\\' {
			if p+1 >= len(src) || src[p+1] == '\n' || src[p+1] == '\r' {
				return 0, false
			}
			_, sz := utf8.DecodeRuneInString(src[p+1:])
			p += 1 + sz
		} else {
			p++
		}
	}
	return 0, false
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

func SkipHSpaces(src string, p int) int {
	n := len(src)
	for p < n {
		b := src[p]
		if b < 128 {
			if b == ' ' || b == '\t' || b == 0x0b || b == 0x0c {
				p++
			} else {
				break
			}
		} else {
			r, sz := utf8.DecodeRuneInString(src[p:])
			if IsSpace(r) && r != '\n' && r != '\r' {
				p += sz
			} else {
				break
			}
		}
	}
	return p
}

func FindLineEnd(src string, p int) int {
	n := len(src)
	for p < n {
		b := src[p]
		if b == '\n' || b == '\r' {
			break
		}
		if b >= 128 {
			r, sz := utf8.DecodeRuneInString(src[p:])
			if r == '\u2028' || r == '\u2029' {
				break
			}
			p += sz
			continue
		}
		p++
	}
	return p
}

func TrimAccTitle(text string) string {
	return strings.TrimLeftFunc(text, IsSpace)
}

func CollapseNewlineWS(text string) string {
	if !strings.ContainsRune(text, '\n') {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); {
		r, sz := utf8.DecodeRuneInString(text[i:])
		out.WriteRune(r)
		i += sz
		if r == '\n' {
			for i < len(text) {
				nr, nsz := utf8.DecodeRuneInString(text[i:])
				if IsSpace(nr) {
					i += nsz
				} else {
					break
				}
			}
		}
	}
	return out.String()
}

func ReplaceNLSpaces(s string) string {
	if !strings.ContainsRune(s, '\n') {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '\n' {
			out.WriteString("<br/>")
			i = SkipSpaces(s, i+1)
		} else {
			r, sz := utf8.DecodeRuneInString(s[i:])
			out.WriteRune(r)
			i += sz
		}
	}
	return out.String()
}
