package pele

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	LineHeightRatio        = 1.5
	wrappedLineHeightRatio = 1.3
)

type Span struct {
	Text  string
	Style TextStyle
	Icon  string
	Math  *MathSvg
	Width float64
}

func PlainSpan(text string, style TextStyle, width float64) Span {
	return Span{Text: text, Style: style, Width: width}
}

func (s Span) IsPlain() bool {
	return s.Icon == "" && s.Math == nil
}

type Label struct {
	Lines      [][]Span
	Widths     []float64
	Width      float64
	Height     float64
	Size       float64
	LineHeight float64
	Heights    []float64
}

func EmptyLabel() Label {
	return Label{}
}

func (l *Label) LineMiddle(i int) float64 {
	if len(l.Heights) == 0 {
		return (float64(i) + 0.5) * l.LineHeight
	}
	top := 0.0
	for k := 0; k < i && k < len(l.Heights); k++ {
		top += l.Heights[k]
	}
	return top + l.Heights[i]/2.0
}

func (l *Label) SingleLine(i int) Label {
	w := l.Widths[i]
	h := l.LineHeight
	if len(l.Heights) > i {
		h = l.Heights[i]
	}
	var hs []float64
	if math.Abs(h-l.LineHeight) > 1e-12 {
		hs = []float64{h}
	}
	lineCopy := make([]Span, len(l.Lines[i]))
	copy(lineCopy, l.Lines[i])
	return Label{
		Lines:      [][]Span{lineCopy},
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

func pushPlainSpan(line *[]Span, text string, style TextStyle) {
	decoded := DecodeEntities(text)
	if len(*line) > 0 {
		last := &(*line)[len(*line)-1]
		if last.IsPlain() && last.Style == style {
			last.Text += decoded
			return
		}
	}
	*line = append(*line, PlainSpan(decoded, style, 0))
}

func pushTextSpans(line *[]Span, text string, style TextStyle, marks *mathMarks) {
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
					*line = append(*line, Span{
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
	for end < len(rest) && (IsWord(rune(rest[end])) || rest[end] == '-') {
		end++
	}
	if end == nameStart {
		return 0, "", false
	}
	return from + end, rest[:end], true
}

func pushIconSpans(line *[]Span, text string, style TextStyle, marks *mathMarks, icons IconResolver) {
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
					*line = append(*line, Span{Style: style, Icon: icon})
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
	if i >= len(source) || !IsLetter(rune(source[i])) {
		return 0, "", false, false
	}
	i++
	for i < len(source) && (IsWord(rune(source[i])) || source[i] == '-') {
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

func parseInlineSpans(line *[]Span, source string, markdown bool, base TextStyle, open *openInlineState, marks *mathMarks, icons IconResolver) {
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
			if end, tagRaw, closing, ok := matchHTMLTag(source, i); ok {
				tag := strings.ToLower(tagRaw)
				bit := htmlTagStyle(tag)
				if bit.Intersects(shiftMask) {
					flush()
					if !closing {
						open.shifts = append(open.shifts, bit)
					} else {
						for idx, v := range slices.Backward(open.shifts) {
							if v == bit {
								open.shifts = append(open.shifts[:idx], open.shifts[idx+1:]...)
								break
							}
						}
					}
				} else if !bit.IsEmpty() {
					flush()
					if closing {
						open.style = (open.style & ^bit) | (base & bit)
						style = (style & ^bit) | (base & bit)
					} else {
						open.style |= bit
						style |= bit
					}
				}
				_, known := knownHTMLTags[tag]
				if !bit.IsEmpty() || known {
					i = end
					continue
				}
			}
		} else if markdown && (b == '*' || b == '_') {
			double := i+1 < n && source[i+1] == b
			bit := TextStyleItalic
			tokLen := 1
			if double {
				bit = TextStyleBold
				tokLen = 2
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
			needle := string(b)
			if double {
				needle = string([]byte{b, b})
			}
			canOpen := isOpen && !unicode.IsSpace(next) && strings.Contains(source[i+tokLen:], needle)
			canClose := !isOpen && !unicode.IsSpace(prev)
			wordy := b == '_' && IsWord(prev) && IsWord(next)
			if (canOpen || canClose) && !wordy {
				flush()
				if canOpen {
					marked |= bit
					style |= bit
				} else {
					marked &= ^bit
					style = (style & ^bit) | (base & bit)
				}
				i += tokLen
				continue
			}
		}
		r, sz := utf8.DecodeRuneInString(source[i:])
		text.WriteRune(r)
		i += sz
	}
	flush()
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
		m := mathRes(DecodeEntities(tex), size)
		if m != nil && (math.IsNaN(m.Width) || math.IsInf(m.Width, 0) || m.Width <= 0 || math.IsNaN(m.Height) || math.IsInf(m.Height, 0) || m.Height <= 0) {
			m = nil
		}
		found.math = append(found.math, m)
	}
	return out.String(), found, true
}

func isCJK(c rune) bool {
	return (c >= 0x2e80 && c <= 0x9fff) || (c >= 0xf900 && c <= 0xfaff) || (c >= 0xff00 && c <= 0xff60)
}

func isClosePunct(c rune) bool {
	switch c {
	case '、', '。', '，', '．', '：', '；', '！', '？', '）', '］', '｝', '」', '』', '】', '〕', '〉', '》', '〙', '〗',
		'ー', '…', '‥', '・', 'ゝ', 'ゞ', 'ぁ', 'ぃ', 'ぅ', 'ぇ', 'ぉ', 'っ', 'ゃ', 'ゅ', 'ょ', 'ゎ',
		'ァ', 'ィ', 'ゥ', 'ェ', 'ォ', 'ッ', 'ャ', 'ュ', 'ョ', 'ヮ', ',', '.', ':', ';', '!', '?', ')', ']', '}':
		return true
	}
	return false
}

func isOpenPunct(c rune) bool {
	switch c {
	case '（', '［', '｛', '「', '『', '【', '〔', '〈', '《', '〘', '〖', '(', '[', '{':
		return true
	}
	return false
}

func isWrapHint(c rune) bool {
	return c == '\u200b' || c == '\u00ad'
}

type charAt struct {
	off int
	ch  rune
}

func splitWrapPieces(text string) []string {
	var out []string
	var chars []charAt
	for i, r := range text {
		chars = append(chars, charAt{i, r})
	}
	n := len(chars)
	idx := 0
	for idx < n {
		start := chars[idx].off
		wsEnd := idx
		for wsEnd < n && unicode.IsSpace(chars[wsEnd].ch) {
			wsEnd++
		}
		if wsEnd == n {
			out = append(out, text[start:])
			break
		}
		j := wsEnd
		k := j
		for k < n && isOpenPunct(chars[k].ch) {
			k++
		}
		if k < n && isCJK(chars[k].ch) {
			k++
			for k < n && isClosePunct(chars[k].ch) {
				k++
			}
			j = k
		} else if !unicode.IsSpace(chars[j].ch) && !isCJK(chars[j].ch) && !isWrapHint(chars[j].ch) {
			for j < n && !unicode.IsSpace(chars[j].ch) && !isCJK(chars[j].ch) && !isWrapHint(chars[j].ch) {
				j++
			}
			for j < n && isWrapHint(chars[j].ch) {
				j++
			}
			for j < n && isClosePunct(chars[j].ch) {
				j++
			}
		} else if isWrapHint(chars[j].ch) {
			for j < n && isWrapHint(chars[j].ch) {
				j++
			}
		} else {
			j = wsEnd + 1
		}
		for j < n && unicode.IsSpace(chars[j].ch) {
			j++
		}
		end := len(text)
		if j < n {
			end = chars[j].off
		}
		out = append(out, text[start:end])
		idx = j
	}
	return out
}

func measureSpanLine(line []Span, measurer TextMeasurer, size float64) float64 {
	total := 0.0
	for i := range line {
		if line[i].Icon != "" {
			line[i].Width = size * 1.25
		} else if line[i].Math != nil {
			line[i].Width = line[i].Math.Width
		} else {
			line[i].Width = measurer.Width(line[i].Text, size, line[i].Style)
		}
		total += line[i].Width
	}
	return total
}

func wrapSpanLine(line []Span, measurer TextMeasurer, size, maxW float64, out *[][]Span, widths *[]float64) {
	var current []Span
	width := 0.0

	commit := func(hyphen bool) {
		if len(current) > 0 && current[len(current)-1].IsPlain() {
			last := &current[len(current)-1]
			trimmed := strings.TrimRightFunc(last.Text, unicode.IsSpace)
			if hyphen && strings.HasSuffix(last.Text, "\u00ad") {
				trimmed = strings.TrimSuffix(trimmed, "\u00ad") + "-"
			}
			if trimmed != last.Text {
				last.Text = trimmed
				w := measurer.Width(last.Text, size, last.Style)
				width += w - last.Width
				last.Width = w
			}
		}
		*out = append(*out, current)
		*widths = append(*widths, width)
		current = nil
		width = 0.0
	}

	for spanIdx, span := range line {
		if span.Icon != "" || span.Math != nil {
			w := size * 1.25
			if span.Math != nil {
				w = span.Math.Width
			}
			if width > 0 && width+w > maxW {
				commit(false)
			}
			cloned := span
			cloned.Width = w
			current = append(current, cloned)
			width += w
			continue
		}
		pieces := splitWrapPieces(span.Text)
		soft := strings.ContainsRune(span.Text, '\u00ad')
		var own, rest []float64
		if soft {
			n := len(pieces)
			own = make([]float64, n)
			rest = make([]float64, n+1)
			for q := n - 1; q >= 0; q-- {
				shy := strings.HasSuffix(pieces[q], "\u00ad")
				end := strings.TrimRightFunc(pieces[q], unicode.IsSpace)
				clean := end
				if shy {
					clean = strings.TrimSuffix(end, "\u00ad")
				}
				own[q] = measurer.Width(clean, size, span.Style)
				if !shy {
					rest[q] = own[q]
				} else if q == n-1 {
					if spanIdx+1 == len(line) {
						rest[q] = own[q]
					} else {
						rest[q] = math.Inf(1)
					}
				} else {
					rest[q] = own[q] + rest[q+1]
				}
			}
		}
		for p, rawPart := range pieces {
			part := rawPart
			var partWidth float64
			if soft {
				partWidth = own[p]
			} else {
				partWidth = measurer.Width(strings.TrimRightFunc(part, unicode.IsSpace), size, span.Style)
			}
			fits := width+partWidth <= maxW
			if soft && strings.HasSuffix(part, "\u00ad") {
				withHyphen := strings.TrimSuffix(part, "\u00ad") + "-"
				fits = width+measurer.Width(withHyphen, size, span.Style) <= maxW || width+rest[p] <= maxW
			}
			if width > 0 && !fits {
				commit(strings.TrimLeftFunc(part, unicode.IsSpace) == part)
				part = strings.TrimLeftFunc(part, unicode.IsSpace)
			}
			if len(current) > 0 && current[len(current)-1].IsPlain() && current[len(current)-1].Style == span.Style {
				last := &current[len(current)-1]
				last.Text += part
				if partWidth > 0 || strings.TrimRightFunc(part, unicode.IsSpace) != part {
					before := last.Width
					last.Width = measurer.Width(last.Text, size, last.Style)
					width += last.Width - before
				}
			} else {
				w := measurer.Width(part, size, span.Style)
				current = append(current, PlainSpan(part, span.Style, w))
				width += w
			}
		}
	}
	if len(current) > 0 || len(*out) == 0 {
		commit(false)
	}
}

func LayoutLabel(raw string, markdown bool, measurer TextMeasurer, size, maxWidth float64, base TextStyle, icons IconResolver, mathRes MathResolver) Label {
	if raw == "" {
		return EmptyLabel()
	}
	if measurer == nil {
		measurer = DefaultMeasurer
	}
	lineHeight := math.Round(size * LineHeightRatio)

	if mathRes != nil {
		if marked, found, ok := replaceMathMarkers(raw, size, mathRes); ok {
			lbl := layoutLabelLines(marked, markdown, measurer, size, maxWidth, base, lineHeight, found, icons)
			return WithHeights(lbl)
		}
	}

	if !hasLabelMarkup(raw) && !strings.ContainsRune(raw, '&') && !strings.ContainsRune(raw, 'ﬂ') {
		text := strings.TrimSpace(raw)
		width := measurer.Width(text, size, base)
		canWrap := strings.ContainsRune(text, ' ')
		if !canWrap {
			for _, c := range text {
				if isCJK(c) || isWrapHint(c) {
					canWrap = true
					break
				}
			}
		}
		if width <= maxWidth || !canWrap {
			return Label{
				Lines:      [][]Span{{PlainSpan(text, base, width)}},
				Widths:     []float64{width},
				Width:      width,
				Height:     lineHeight,
				Size:       size,
				LineHeight: lineHeight,
			}
		}
		var lines [][]Span
		var widths []float64
		wrapSpanLine([]Span{PlainSpan(text, base, width)}, measurer, size, maxWidth, &lines, &widths)
		widest := 0.0
		for _, w := range widths {
			if w > widest {
				widest = w
			}
		}
		snug := lineHeight
		if len(lines) > 1 {
			snug = math.Round(size * wrappedLineHeightRatio)
		}
		return Label{
			Lines:      lines,
			Widths:     widths,
			Width:      widest,
			Height:     float64(len(lines)) * snug,
			Size:       size,
			LineHeight: snug,
		}
	}

	return layoutLabelLines(raw, markdown, measurer, size, maxWidth, base, lineHeight, nil, icons)
}

func layoutLabelLines(raw string, markdown bool, measurer TextMeasurer, size, maxWidth float64, base TextStyle, lineHeight float64, marks *mathMarks, icons IconResolver) Label {
	source := strings.TrimSpace(raw)
	if markdown {
		source = strings.TrimSpace(dedentText(NormalizeLineBreaks(raw)))
	}
	var lines [][]Span
	var widths []float64
	open := &openInlineState{style: base}
	for _, part := range splitLabelBreaks(source) {
		var line []Span
		parseInlineSpans(&line, strings.TrimSpace(part), markdown, base, open, marks, icons)
		w := measureSpanLine(line, measurer, size)
		if w > maxWidth {
			wrapSpanLine(line, measurer, size, maxWidth, &lines, &widths)
		} else {
			lines = append(lines, line)
			widths = append(widths, w)
		}
	}
	widest := 0.0
	for _, w := range widths {
		if w > widest {
			widest = w
		}
	}
	snug := lineHeight
	if len(lines) > 1 {
		snug = math.Round(size * wrappedLineHeightRatio)
	}
	return Label{
		Lines:      lines,
		Widths:     widths,
		Width:      widest,
		Height:     float64(len(lines)) * snug,
		Size:       size,
		LineHeight: snug,
	}
}

func WithHeights(label Label) Label {
	var heights []float64
	for i, line := range label.Lines {
		h := label.LineHeight
		for _, span := range line {
			if span.Math != nil {
				mh := math.Ceil(span.Math.Height + label.Size/4.0)
				if mh > h {
					h = mh
				}
			}
		}
		if math.Abs(h-label.LineHeight) > 1e-12 && heights == nil {
			heights = make([]float64, len(label.Lines))
			for k := range heights {
				heights[k] = label.LineHeight
			}
		}
		if heights != nil {
			heights[i] = h
		}
	}
	if heights == nil {
		label.Heights = nil
		label.Height = float64(len(label.Lines)) * label.LineHeight
		return label
	}
	sum := 0.0
	for _, h := range heights {
		sum += h
	}
	label.Heights = heights
	label.Height = sum
	return label
}

// LiteralLabel wraps literal text while preserving every non-breaking character.
func LiteralLabel(text string, measurer TextMeasurer, size, room float64, style TextStyle) Label {
	if measurer == nil {
		measurer = DefaultMeasurer
	}
	lh := math.Round(size * LineHeightRatio)
	if text == "" {
		return Label{Size: size, LineHeight: lh}
	}
	var linesText []string
	for raw := range strings.SplitSeq(text, "\n") {
		chars := []rune(raw)
		if len(chars) == 0 {
			linesText = append(linesText, "")
		}
		from := 0
		for from < len(chars) {
			fits := func(n int) bool {
				return measurer.Width(string(chars[from:from+n]), size, style) <= room
			}
			hi := 1
			for hi < len(chars)-from && fits(hi) {
				next := min(hi*2, len(chars)-from)
				hi = next
			}
			lo := 1
			for lo < hi {
				mid := (lo + hi + 1) / 2
				if fits(mid) {
					lo = mid
				} else {
					hi = mid - 1
				}
			}
			take := lo
			wraps := from+take < len(chars)
			if wraps && !unicode.IsSpace(chars[from+take]) {
				for i := take - 1; i >= 1; i-- {
					if unicode.IsSpace(chars[from+i]) {
						take = i + 1
						break
					}
				}
			}
			line := string(chars[from : from+take])
			if wraps {
				trimmed := strings.TrimRightFunc(line, unicode.IsSpace)
				if trimmed == "" {
					linesText = append(linesText, line)
				} else {
					linesText = append(linesText, trimmed)
				}
			} else {
				linesText = append(linesText, line)
			}
			from += take
			for wraps && from < len(chars) && unicode.IsSpace(chars[from]) {
				from++
			}
		}
	}
	widths := make([]float64, len(linesText))
	lines := make([][]Span, len(linesText))
	maxW := 0.0
	for i, l := range linesText {
		w := measurer.Width(l, size, style)
		widths[i] = w
		if w > maxW {
			maxW = w
		}
		lines[i] = []Span{PlainSpan(l, style, w)}
	}
	return Label{
		Lines:      lines,
		Widths:     widths,
		Width:      maxW,
		Height:     float64(len(lines)) * lh,
		Size:       size,
		LineHeight: lh,
	}
}

// BreakLabel hard-breaks any line in label that exceeds room between code points.
func BreakLabel(label Label, measurer TextMeasurer, room float64) Label {
	if label.Width <= room {
		return label
	}
	if measurer == nil {
		measurer = DefaultMeasurer
	}
	hasHeights := len(label.Heights) > 0
	var lines [][]Span
	var widths []float64
	for i, line := range label.Lines {
		if label.Widths[i] <= room {
			cp := make([]Span, len(line))
			copy(cp, line)
			lines = append(lines, cp)
			widths = append(widths, label.Widths[i])
			continue
		}
		var current []Span
		width := 0.0
		commit := func() {
			lines = append(lines, current)
			widths = append(widths, width)
			current = nil
			width = 0.0
		}
		for _, span := range line {
			if span.Icon != "" || span.Math != nil {
				if len(current) > 0 && width+span.Width > room {
					commit()
				}
				width += span.Width
				current = append(current, span)
				continue
			}
			for _, ch := range span.Text {
				joined := len(current) > 0 && current[len(current)-1].IsPlain() && current[len(current)-1].Style == span.Style
				var added float64
				if joined {
					last := &current[len(current)-1]
					nextW := measurer.Width(last.Text+string(ch), label.Size, span.Style)
					added = nextW - last.Width
				} else {
					added = measurer.Width(string(ch), label.Size, span.Style)
				}
				if len(current) > 0 && width+added > room {
					commit()
					added = measurer.Width(string(ch), label.Size, span.Style)
				}
				if len(current) > 0 && current[len(current)-1].IsPlain() && current[len(current)-1].Style == span.Style {
					last := &current[len(current)-1]
					last.Text += string(ch)
					last.Width += added
				} else {
					current = append(current, PlainSpan(string(ch), span.Style, added))
				}
				width += added
			}
		}
		if len(current) > 0 || len(line) == 0 {
			commit()
		}
	}
	maxW := 0.0
	for _, w := range widths {
		if w > maxW {
			maxW = w
		}
	}
	broken := Label{
		Lines:      lines,
		Widths:     widths,
		Width:      maxW,
		Height:     float64(len(lines)) * label.LineHeight,
		Size:       label.Size,
		LineHeight: label.LineHeight,
	}
	if hasHeights {
		return WithHeights(broken)
	}
	return broken
}

func LeftLabelSVG(label *Label, x, top float64, attrs string, theme *SvgTheme) string {
	shared := SharedStyle(label)
	open := fmt.Sprintf("<text%s", TextStyleAttrs(attrs, shared, theme))
	var body strings.Builder
	for i, spans := range label.Lines {
		cy := top + (float64(i)+0.5)*label.LineHeight
		hasIcon := false
		for _, s := range spans {
			if s.Icon != "" {
				hasIcon = true
				break
			}
		}
		if hasIcon {
			single := label.SingleLine(i)
			body.WriteString(LabelSVG(&single, x+single.Width/2.0, cy, attrs, theme, nil))
			continue
		}
		var text strings.Builder
		for _, span := range spans {
			own := SpanStyle(span.Style & ^shared, theme)
			if own == "" {
				text.WriteString(Esc(span.Text))
			} else {
				text.WriteString(fmt.Sprintf("<tspan%s>%s</tspan>", own, Esc(span.Text)))
			}
		}
		if text.Len() > 0 {
			body.WriteString(fmt.Sprintf(`%s %s text-anchor="start" xml:space="preserve">%s</text>`, open, XYAttrs(x, cy+label.Size*0.35), text.String()))
		}
	}
	return body.String()
}

const namedEntitiesList = "amp:38,lt:60,gt:62,quot:34,apos:39,nbsp:160,shy:173,iexcl:161,cent:162,pound:163,curren:164,yen:165,sect:167," +
	"copy:169,laquo:171,not:172,reg:174,deg:176,plusmn:177,sup2:178,sup3:179,micro:181,para:182,middot:183," +
	"sup1:185,raquo:187,frac14:188,frac12:189,frac34:190,iquest:191,times:215,divide:247,ndash:8211,mdash:8212," +
	"lsquo:8216,rsquo:8217,sbquo:8218,ldquo:8220,rdquo:8221,bdquo:8222,dagger:8224,Dagger:8225,bull:8226," +
	"hellip:8230,permil:8240,prime:8242,Prime:8243,lsaquo:8249,rsaquo:8250,euro:8364,trade:8482,larr:8592," +
	"uarr:8593,rarr:8594,darr:8595,harr:8596,lArr:8656,uArr:8657,rArr:8658,dArr:8659,hArr:8660,forall:8704," +
	"part:8706,exist:8707,empty:8709,nabla:8711,isin:8712,notin:8713,ni:8715,prod:8719,sum:8721,minus:8722," +
	"radic:8730,infin:8734,and:8743,or:8744,cap:8745,cup:8746,int:8747,there4:8756,sim:8764,cong:8773," +
	"asymp:8776,ne:8800,equiv:8801,le:8804,ge:8805,sub:8834,sup:8835,sube:8838,supe:8839,oplus:8853,otimes:8855," +
	"perp:8869,sdot:8901,loz:9674,spades:9824,clubs:9827,hearts:9829,diams:9830,check:10003,cross:10007," +
	"AMP:38,LT:60,GT:62,QUOT:34,lsqb:91,rsqb:93,lcub:123,rcub:125,verbar:124,VerticalLine:124,midast:42," +
	"DiacriticalGrave:96,Hat:94,UnderBar:95," +
	"equals:61,colon:58,semi:59,num:35,percnt:37,lpar:40,rpar:41,lbrack:91,rbrack:93,lbrace:123,rbrace:125," +
	"vert:124,sol:47,bsol:92,quest:63,excl:33,ast:42,plus:43,comma:44,period:46,dollar:36,commat:64,grave:96," +
	"hat:94,lowbar:95,tilde:126,Alpha:913,Beta:914,Gamma:915,Delta:916,Epsilon:917,Zeta:918,Eta:919,Theta:920," +
	"Iota:921,Kappa:922,Lambda:923,Mu:924,Nu:925,Xi:926,Omicron:927,Pi:928,Rho:929,Sigma:931,Tau:932," +
	"Upsilon:933,Phi:934,Chi:935,Psi:936,Omega:937,alpha:945,beta:946,gamma:947,delta:948,epsilon:949,zeta:950," +
	"eta:951,theta:952,iota:953,kappa:954,lambda:955,mu:956,nu:957,xi:958,omicron:959,pi:960,rho:961,sigmaf:962," +
	"sigma:963,tau:964,upsilon:965,phi:966,chi:967,psi:968,omega:969"

var (
	namedEntitiesOnce sync.Once
	namedEntitiesMap  map[string]rune
)

func lookupNamedEntity(name string) (rune, bool) {
	namedEntitiesOnce.Do(func() {
		m := make(map[string]rune, 160)
		for pair := range strings.SplitSeq(namedEntitiesList, ",") {
			if k, v, ok := strings.Cut(pair, ":"); ok {
				if code, err := strconv.ParseUint(v, 10, 32); err == nil {
					m[k] = rune(code)
				}
			}
		}
		namedEntitiesMap = m
	})
	ch, ok := namedEntitiesMap[name]
	return ch, ok
}

func decodeCodepoint(n uint64) (rune, bool) {
	if n > 0 && n <= 0x10ffff && !(n >= 0xd800 && n <= 0xdfff) {
		return rune(n), true
	}
	return 0, false
}

const (
	entityOpen   = "ﬂ°"
	entityClose  = "¶ß"
	entityDegree = "°"
)

func restorePlaceholders(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	last := 0
	search := 0
	pilcrowLen := len("¶")
	sharpSLen := len("ß")
	for {
		rel := strings.Index(text[search:], entityOpen)
		if rel < 0 {
			break
		}
		from := search + rel
		afterOpen := from + len(entityOpen)
		stopRel := strings.Index(text[afterOpen:], "¶")
		if stopRel < 0 {
			break
		}
		stop := afterOpen + stopRel
		afterPilcrow := stop + pilcrowLen
		if strings.HasPrefix(text[afterPilcrow:], "ß") {
			numeric := strings.HasPrefix(text[afterOpen:], entityDegree)
			innerStart := afterOpen
			if numeric {
				innerStart += len(entityDegree)
			}
			out.WriteString(text[last:from])
			if numeric {
				out.WriteString("&#")
			} else {
				out.WriteByte('&')
			}
			out.WriteString(text[innerStart:stop])
			out.WriteByte(';')
			last = afterPilcrow + sharpSLen
		}
		search = afterPilcrow
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

// WrittenCodes restores encoded placeholder codes back to `#name;` syntax for error messages.
func WrittenCodes(text string) string {
	if !strings.Contains(text, entityClose) {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	last := 0
	search := 0
	for {
		rel := strings.Index(text[search:], entityOpen)
		if rel < 0 {
			break
		}
		from := search + rel
		afterOpen := from + len(entityOpen)
		innerStart := afterOpen
		if strings.HasPrefix(text[afterOpen:], entityDegree) {
			innerStart += len(entityDegree)
		}
		end := innerStart
		for end < len(text) && IsWord(rune(text[end])) {
			end++
		}
		if end > innerStart && strings.HasPrefix(text[end:], entityClose) {
			out.WriteString(text[last:from])
			out.WriteByte('#')
			out.WriteString(text[innerStart:end])
			out.WriteByte(';')
			last = end + len(entityClose)
			search = last
		} else {
			search = afterOpen
		}
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

// DecodeEntities decodes Mermaid `#35;` / `#quot;` placeholders and HTML entities in a single pass.
func DecodeEntities(text string) string {
	src := text
	if strings.Contains(src, entityClose) {
		src = restorePlaceholders(src)
	}
	if !strings.ContainsRune(src, '&') {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	i := 0
	for i < len(src) {
		if src[i] == '&' {
			if decoded, nextI, ok := tryDecodeEntity(src, i); ok {
				out.WriteRune(decoded)
				i = nextI
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(src[i:])
		out.WriteRune(r)
		i += size
	}
	return out.String()
}

func tryDecodeEntity(src string, amp int) (rune, int, bool) {
	start := amp + 1
	if start >= len(src) {
		return 0, 0, false
	}
	if src[start] == '#' {
		afterHash := start + 1
		if afterHash >= len(src) {
			return 0, 0, false
		}
		if src[afterHash] == 'x' || src[afterHash] == 'X' {
			hexStart := afterHash + 1
			j := hexStart
			for j < len(src) && IsHex(rune(src[j])) {
				j++
			}
			if j > hexStart && j < len(src) && src[j] == ';' {
				if code, err := strconv.ParseUint(src[hexStart:j], 16, 32); err == nil {
					if r, ok := decodeCodepoint(code); ok {
						return r, j + 1, true
					}
				}
			}
		} else {
			j := afterHash
			for j < len(src) && IsDigit(rune(src[j])) {
				j++
			}
			if j > afterHash && j < len(src) && src[j] == ';' {
				if code, err := strconv.ParseUint(src[afterHash:j], 10, 32); err == nil {
					if r, ok := decodeCodepoint(code); ok {
						return r, j + 1, true
					}
				}
			}
		}
		return 0, 0, false
	}
	j := start
	for j < len(src) && IsWord(rune(src[j])) {
		j++
	}
	if j > start && j < len(src) && src[j] == ';' {
		if r, ok := lookupNamedEntity(src[start:j]); ok {
			return r, j + 1, true
		}
	}
	return 0, 0, false
}
