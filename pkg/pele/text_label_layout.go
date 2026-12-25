package pele

import (
	"fmt"
	"math"
	"strings"
	"unicode"
)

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

func measureSpanLine(line []intSpan, measurer TextMeasurer, size float64) float64 {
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

func wrapSpanLine(line []intSpan, measurer TextMeasurer, size, maxW float64, out *[][]intSpan, widths *[]float64) {
	var current []intSpan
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
				current = append(current, plainSpan(part, span.Style, w))
				width += w
			}
		}
	}
	if len(current) > 0 || len(*out) == 0 {
		commit(false)
	}
}

func layoutLabel(raw string, markdown bool, measurer TextMeasurer, size, maxWidth float64, base TextStyle, icons IconResolver, mathRes MathResolver) intLabel {
	if raw == "" {
		return emptyLabel()
	}
	if measurer == nil {
		measurer = defaultMeasurer
	}
	lineHeight := math.Round(size * lineHeightRatio)

	if mathRes != nil {
		if marked, found, ok := replaceMathMarkers(raw, size, mathRes); ok {
			lbl := layoutLabelLines(marked, markdown, measurer, size, maxWidth, base, lineHeight, found, icons)
			return withHeights(lbl)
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
			return intLabel{
				Lines:      [][]intSpan{{plainSpan(text, base, width)}},
				Widths:     []float64{width},
				Width:      width,
				Height:     lineHeight,
				Size:       size,
				LineHeight: lineHeight,
			}
		}
		var lines [][]intSpan
		var widths []float64
		wrapSpanLine([]intSpan{plainSpan(text, base, width)}, measurer, size, maxWidth, &lines, &widths)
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
		return intLabel{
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

func layoutLabelLines(raw string, markdown bool, measurer TextMeasurer, size, maxWidth float64, base TextStyle, lineHeight float64, marks *mathMarks, icons IconResolver) intLabel {
	source := strings.TrimSpace(raw)
	if markdown {
		source = strings.TrimSpace(dedentText(normalizeLineBreaks(raw)))
	}
	var lines [][]intSpan
	var widths []float64
	open := &openInlineState{style: base}
	for _, part := range splitLabelBreaks(source) {
		var line []intSpan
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
	return intLabel{
		Lines:      lines,
		Widths:     widths,
		Width:      widest,
		Height:     float64(len(lines)) * snug,
		Size:       size,
		LineHeight: snug,
	}
}

func withHeights(label intLabel) intLabel {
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

func leftLabelSVG(label *intLabel, x, top float64, attrs string, theme *SvgTheme) string {
	shared := sharedStyle(label)
	open := fmt.Sprintf("<text%s", textStyleAttrs(attrs, shared, theme))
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
			body.WriteString(labelSVG(&single, x+single.Width/2.0, cy, attrs, theme, nil))
			continue
		}
		var text strings.Builder
		for _, span := range spans {
			own := spanStyle(span.Style & ^shared, theme)
			if own == "" {
				text.WriteString(intEsc(span.Text))
			} else {
				text.WriteString(fmt.Sprintf("<tspan%s>%s</tspan>", own, intEsc(span.Text)))
			}
		}
		if text.Len() > 0 {
			body.WriteString(fmt.Sprintf(`%s %s text-anchor="start" xml:space="preserve">%s</text>`, open, xyAttrs(x, cy+label.Size*0.35), text.String()))
		}
	}
	return body.String()
}
