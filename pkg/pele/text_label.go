package pele

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	lineHeightRatio        = 1.5
	wrappedLineHeightRatio = 1.3
)

type intSpan struct {
	Text  string
	Style TextStyle
	Icon  string
	Math  *MathSvg
	Width float64
}

func plainSpan(text string, style TextStyle, width float64) intSpan {
	return intSpan{Text: text, Style: style, Width: width}
}

func (s intSpan) IsPlain() bool {
	return s.Icon == "" && s.Math == nil
}

type intLabel struct {
	Lines      [][]intSpan
	Widths     []float64
	Width      float64
	Height     float64
	Size       float64
	LineHeight float64
	Heights    []float64
}

func emptyLabel() intLabel {
	return intLabel{}
}

func (l *intLabel) SingleLine(i int) intLabel {
	w := l.Widths[i]
	h := l.LineHeight
	if len(l.Heights) > i {
		h = l.Heights[i]
	}
	var hs []float64
	if math.Abs(h-l.LineHeight) > 1e-12 {
		hs = []float64{h}
	}
	lineCopy := make([]intSpan, len(l.Lines[i]))
	copy(lineCopy, l.Lines[i])
	return intLabel{
		Lines:      [][]intSpan{lineCopy},
		Widths:     []float64{w},
		Width:      w,
		Height:     h,
		Size:       l.Size,
		LineHeight: l.LineHeight,
		Heights:    hs,
	}
}

func htmlTagStyle(tag string) TextStyle {
	switch tag {
	case "b", "strong":
		return TextStyleBold
	case "i", "em", "cite", "dfn", "var":
		return TextStyleItalic
	case "code", "kbd", "samp", "tt":
		return TextStyleMono
	case "sub":
		return TextStyleSub
	case "sup":
		return TextStyleSup
	case "u", "ins":
		return TextStyleUnderline
	default:
		return TextStyleNone
	}
}

var knownHTMLTags = map[string]struct{}{
	"a": {}, "abbr": {}, "address": {}, "article": {}, "aside": {}, "audio": {}, "b": {}, "bdi": {}, "bdo": {},
	"big": {}, "blockquote": {}, "body": {}, "br": {}, "button": {}, "caption": {}, "center": {}, "cite": {},
	"code": {}, "col": {}, "colgroup": {}, "data": {}, "dd": {}, "del": {}, "details": {}, "dfn": {}, "dialog": {},
	"div": {}, "dl": {}, "dt": {}, "em": {}, "embed": {}, "fieldset": {}, "figcaption": {}, "figure": {}, "font": {},
	"footer": {}, "form": {}, "h1": {}, "h2": {}, "h3": {}, "h4": {}, "h5": {}, "h6": {}, "head": {}, "header": {},
	"hr": {}, "html": {}, "i": {}, "iframe": {}, "img": {}, "input": {}, "ins": {}, "kbd": {}, "label": {},
	"legend": {}, "li": {}, "link": {}, "main": {}, "map": {}, "mark": {}, "meta": {}, "meter": {}, "nav": {},
	"noscript": {}, "object": {}, "ol": {}, "optgroup": {}, "option": {}, "output": {}, "p": {}, "picture": {},
	"pre": {}, "progress": {}, "q": {}, "rp": {}, "rt": {}, "ruby": {}, "s": {}, "samp": {}, "script": {},
	"section": {}, "select": {}, "small": {}, "source": {}, "span": {}, "strike": {}, "strong": {}, "style": {},
	"sub": {}, "summary": {}, "sup": {}, "table": {}, "tbody": {}, "td": {}, "template": {}, "textarea": {},
	"tfoot": {}, "th": {}, "thead": {}, "time": {}, "title": {}, "tr": {}, "track": {}, "tt": {}, "u": {},
	"ul": {}, "var": {}, "video": {}, "wbr": {},
}

const (
	mathMarkBase = 0xe000
	mathMaxMarks = 0x1900
)

type mathMarks struct {
	tex  []string
	math []*MathSvg
}

func hasMathMark(s string) bool {
	for _, c := range s {
		if c >= 0xe000 && c <= 0xf8ff {
			return true
		}
	}
	return false
}

func dedentText(text string) string {
	lines := strings.Split(text, "\n")
	minIndent := math.MaxInt
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeftFunc(line, unicode.IsSpace))
		if indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent == math.MaxInt || minIndent == 0 {
		return text
	}
	for i, line := range lines {
		leading := len(line) - len(strings.TrimLeftFunc(line, unicode.IsSpace))
		cut := min(leading, minIndent)
		lines[i] = line[cut:]
	}
	return strings.Join(lines, "\n")
}

func pushPlainSpan(line *[]intSpan, text string, style TextStyle) {
	decoded := decodeEntities(text)
	if len(*line) > 0 {
		last := &(*line)[len(*line)-1]
		if last.IsPlain() && last.Style == style {
			last.Text += decoded
			return
		}
	}
	*line = append(*line, plainSpan(decoded, style, 0))
}

func pushTextSpans(line *[]intSpan, text string, style TextStyle, marks *mathMarks) {
	if text == "" {
		return
	}
	if marks != nil && hasMathMark(text) {
		last := 0
		for idx, ch := range text {
			if ch >= 0xe000 && ch <= 0xf8ff {
				if idx > last {
					pushPlainSpan(line, text[last:idx], style)
				}
				at := int(ch - mathMarkBase)
				if at < len(marks.math) && marks.math[at] != nil {
					m := marks.math[at]
					*line = append(*line, intSpan{
						Style: style,
						Math:  m,
						Width: m.Width,
					})
				} else if at < len(marks.tex) {
					pushPlainSpan(line, "$$"+marks.tex[at]+"$$", style)
				}
				last = idx + utf8.RuneLen(ch)
			}
		}
		if last < len(text) {
			pushPlainSpan(line, text[last:], style)
		}
		return
	}
	pushPlainSpan(line, text, style)
}

func matchFAIcon(text string, from int) (int, string, bool) {
	rest := text[from:]
	if len(rest) < 7 || rest[0] != 'f' || rest[1] != 'a' {
		return 0, "", false
	}
	colonAt := -1
	if rest[2] == ':' {
		colonAt = 2
	} else if (rest[2] == 'b' || rest[2] == 'k' || rest[2] == 'l' || rest[2] == 'r' || rest[2] == 's') && len(rest) > 3 && rest[3] == ':' {
		colonAt = 3
	} else {
		return 0, "", false
	}
	if !strings.HasPrefix(rest[colonAt+1:], "fa-") {
		return 0, "", false
	}
	nameStart := colonAt + 4
	end := nameStart
	for end < len(rest) && (isWord(rune(rest[end])) || rest[end] == '-') {
		end++
	}
	if end == nameStart {
		return 0, "", false
	}
	return from + end, rest[:end], true
}

func pushIconSpans(line *[]intSpan, text string, style TextStyle, marks *mathMarks, icons IconResolver) {
	if !strings.Contains(text, ":fa-") {
		pushTextSpans(line, text, style, marks)
		return
	}
	last := 0
	for i := 0; i < len(text); {
		if text[i] == 'f' {
			if end, icon, ok := matchFAIcon(text, i); ok {
				pushTextSpans(line, text[last:i], style, marks)
				last = end
				markup := ""
				if icons != nil {
					markup = icons(icon)
				}
				if markup != "" {
					*line = append(*line, intSpan{Style: style, Icon: icon})
				} else if last < len(text) && text[last] == ' ' {
					last++
				} else if last == len(text) && len(*line) > 0 && (*line)[len(*line)-1].IsPlain() {
					(*line)[len(*line)-1].Text = strings.TrimRightFunc((*line)[len(*line)-1].Text, unicode.IsSpace)
				}
				i = last
				continue
			}
		}
		i++
	}
	pushTextSpans(line, text[last:], style, marks)
}

type openInlineState struct {
	style  TextStyle
	shifts []TextStyle
}

func matchHTMLTag(source string, at int) (int, string, bool, bool) {
	if at >= len(source) || source[at] != '<' {
		return 0, "", false, false
	}
	i := at + 1
	closing := i < len(source) && source[i] == '/'
	if closing {
		i++
	}
	nameStart := i
	if i >= len(source) || !isLetter(rune(source[i])) {
		return 0, "", false, false
	}
	i++
	for i < len(source) && (isWord(rune(source[i])) || source[i] == '-') {
		i++
	}
	name := source[nameStart:i]
	if i < len(source) {
		next := source[i]
		if next == ' ' || next == '\t' || next == '\n' || next == '\r' {
			for i < len(source) && source[i] != '<' && source[i] != '>' {
				i++
			}
		} else if next == '/' {
			i++
		}
	}
	if i >= len(source) || source[i] != '>' {
		return 0, "", false, false
	}
	return i + 1, name, closing, true
}

func parseInlineSpans(line *[]intSpan, source string, markdown bool, base TextStyle, open *openInlineState, marks *mathMarks, icons IconResolver) {
	shiftMask := TextStyleSub | TextStyleSup
	style := open.style
	marked := TextStyleNone
	var text strings.Builder
	n := len(source)

	flush := func() {
		if text.Len() > 0 {
			shift := TextStyleNone
			if len(open.shifts) > 0 {
				shift = open.shifts[len(open.shifts)-1]
			}
			pushIconSpans(line, text.String(), style|shift, marks, icons)
			text.Reset()
		}
	}

	for i := 0; i < n; {
		b := source[i]
		if b == '<' {
			if next, ok := consumeInlineHTMLTag(source, i, base, shiftMask, open, &style, flush); ok {
				i = next
				continue
			}
		} else if markdown && (b == '*' || b == '_') {
			if next, ok := consumeInlineMarkdownMarker(source, i, b, base, &marked, &style, flush); ok {
				i = next
				continue
			}
		}
		r, sz := utf8.DecodeRuneInString(source[i:])
		text.WriteRune(r)
		i += sz
	}
	flush()
}

func consumeInlineHTMLTag(source string, i int, base, shiftMask TextStyle, open *openInlineState, style *TextStyle, flush func()) (int, bool) {
	end, tagRaw, closing, ok := matchHTMLTag(source, i)
	if !ok {
		return 0, false
	}
	tag := strings.ToLower(tagRaw)
	bit := htmlTagStyle(tag)
	if bit.Intersects(shiftMask) {
		flush()
		applyShiftTag(open, bit, closing)
	} else if !bit.IsEmpty() {
		flush()
		if closing {
			open.style = (open.style & ^bit) | (base & bit)
			*style = (*style & ^bit) | (base & bit)
		} else {
			open.style |= bit
			*style |= bit
		}
	}
	_, known := knownHTMLTags[tag]
	if !bit.IsEmpty() || known {
		return end, true
	}
	return 0, false
}

func applyShiftTag(open *openInlineState, bit TextStyle, closing bool) {
	if !closing {
		open.shifts = append(open.shifts, bit)
		return
	}
	for idx, v := range slices.Backward(open.shifts) {
		if v == bit {
			open.shifts = append(open.shifts[:idx], open.shifts[idx+1:]...)
			break
		}
	}
}

func consumeInlineMarkdownMarker(source string, i int, b byte, base TextStyle, marked, style *TextStyle, flush func()) (int, bool) {
	n := len(source)
	double := i+1 < n && source[i+1] == b
	bit := TextStyleItalic
	tokLen := 1
	needle := string(b)
	if double {
		bit = TextStyleBold
		tokLen = 2
		needle = string([]byte{b, b})
	}
	isOpen := !marked.Intersects(bit)
	prev := ' '
	if i > 0 {
		prev, _ = utf8.DecodeLastRuneInString(source[:i])
	}
	next := ' '
	if i+tokLen < n {
		next, _ = utf8.DecodeRuneInString(source[i+tokLen:])
	}
	canOpen := isOpen && !unicode.IsSpace(next) && strings.Contains(source[i+tokLen:], needle)
	canClose := !isOpen && !unicode.IsSpace(prev)
	wordy := b == '_' && isWord(prev) && isWord(next)
	if (!canOpen && !canClose) || wordy {
		return 0, false
	}
	flush()
	if canOpen {
		*marked |= bit
		*style |= bit
	} else {
		*marked &= ^bit
		*style = (*style & ^bit) | (base & bit)
	}
	return i + tokLen, true
}

func splitLabelBreaks(source string) []string {
	var parts []string
	n := len(source)
	start := 0
	for i := 0; i < n; {
		if source[i] == '\n' {
			parts = append(parts, source[start:i])
			i++
			start = i
			continue
		}
		if source[i] == '\\' && i+1 < n && source[i+1] == 'n' {
			parts = append(parts, source[start:i])
			i += 2
			start = i
			continue
		}
		if source[i] == '<' && i+3 < n && (source[i+1] == 'b' || source[i+1] == 'B') && (source[i+2] == 'r' || source[i+2] == 'R') {
			j := i + 3
			for j < n && (source[j] == ' ' || source[j] == '\t' || source[j] == '\n' || source[j] == '\r') {
				j++
			}
			if j < n && source[j] == '/' {
				j++
			}
			if j < n && source[j] == '>' {
				parts = append(parts, source[start:i])
				i = j + 1
				start = i
				continue
			}
		}
		i++
	}
	parts = append(parts, source[start:])
	return parts
}

func hasLabelMarkup(raw string) bool {
	return strings.ContainsAny(raw, "<\\\n*_") || strings.Contains(raw, ":fa-")
}

func replaceMathMarkers(raw string, size float64, mathRes MathResolver) (string, *mathMarks, bool) {
	if !strings.Contains(raw, "$$") || hasMathMark(raw) {
		return "", nil, false
	}
	found := &mathMarks{}
	var out strings.Builder
	out.Grow(len(raw))
	cursor := 0
	for {
		rel := strings.Index(raw[cursor:], "$$")
		if rel < 0 {
			break
		}
		open := cursor + rel
		innerStart := open + 2
		if closeRel := strings.Index(raw[innerStart:], "$$"); closeRel > 0 && len(found.tex) < mathMaxMarks {
			tex := raw[innerStart : innerStart+closeRel]
			if !strings.ContainsRune(tex, '\n') {
				out.WriteString(raw[cursor:open])
				idx := len(found.tex)
				found.tex = append(found.tex, tex)
				out.WriteRune(rune(mathMarkBase + idx))
				cursor = innerStart + closeRel + 2
				continue
			}
		}
		out.WriteString(raw[cursor:innerStart])
		cursor = innerStart
	}
	if len(found.tex) == 0 {
		return "", nil, false
	}
	out.WriteString(raw[cursor:])
	for _, tex := range found.tex {
		m := mathRes(decodeEntities(tex), size)
		if m != nil && (math.IsNaN(m.Width) || math.IsInf(m.Width, 0) || m.Width <= 0 || math.IsNaN(m.Height) || math.IsInf(m.Height, 0) || m.Height <= 0) {
			m = nil
		}
		found.math = append(found.math, m)
	}
	return out.String(), found, true
}
