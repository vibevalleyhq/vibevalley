package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramXyChart,
		Section: "xyChart",
		ParseFn: parseXyChartModel,
	})
}

type XyOrientation uint8

const (
	XyOrientationUnset XyOrientation = iota
	XyOrientationVertical
	XyOrientationHorizontal
)

type XyPlotKind uint8

const (
	XyPlotLine XyPlotKind = iota
	XyPlotBar
)

type XyAxisKind uint8

const (
	XyAxisBand XyAxisKind = iota
	XyAxisLinear
)

type XyAxis struct {
	Kind       XyAxisKind
	Title      string
	Categories []string
	Min        float64
	Max        float64
}

type XyDataPoint struct {
	Value float64
	Label string
}

type XyPlotEntry struct {
	Key      string
	HasValue bool
	Value    float64
}

type XyPlot struct {
	Kind        XyPlotKind
	Title       string
	Data        []XyPlotEntry
	PointLabels []string
}

type XyChartModel struct {
	Title       string
	AccTitle    string
	AccDescr    string
	Orientation XyOrientation
	XAxis       XyAxis
	YAxisTitle  string
	YMin        float64
	YMax        float64
	HasSetXAxis bool
	HasSetYAxis bool
	Plots       []XyPlot
}

func (m *XyChartModel) DiagramType() DiagramType { return DiagramXyChart }

func (m *XyChartModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderXyChart(m, ctx)
}

func xyJSNumberString(value float64) string {
	if math.IsNaN(value) {
		return "NaN"
	}
	if math.IsInf(value, 0) {
		if math.Signbit(value) {
			return "-Infinity"
		}
		return "Infinity"
	}
	if value == 0 {
		return "0"
	}
	abs := math.Abs(value)
	if abs < 1e-6 || abs >= 1e21 {
		s := strconv.FormatFloat(value, 'e', -1, 64)
		if mant, exp, ok := strings.Cut(s, "e"); ok {
			sign := "+"
			if strings.HasPrefix(exp, "-") {
				sign = "-"
				exp = exp[1:]
			} else if strings.HasPrefix(exp, "+") {
				exp = exp[1:]
			}
			exp = strings.TrimLeft(exp, "0")
			if exp == "" {
				exp = "0"
			}
			return mant + "e" + sign + exp
		}
		return s
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func (m *XyChartModel) plotData(values []float64) []XyPlotEntry {
	if len(values) == 0 {
		return nil
	}
	if !m.HasSetXAxis {
		title := m.XAxis.Title
		m.XAxis = XyAxis{Kind: XyAxisLinear, Title: title, Min: 1.0, Max: float64(len(values))}
		m.HasSetXAxis = true
	}
	if m.XAxis.Kind == XyAxisBand && len(values) > len(m.XAxis.Categories) {
		values = values[:len(m.XAxis.Categories)]
	}
	if !m.HasSetYAxis {
		for _, v := range values {
			if v < m.YMin {
				m.YMin = v
			}
			if v > m.YMax {
				m.YMax = v
			}
		}
	}
	if m.XAxis.Kind == XyAxisBand {
		out := make([]XyPlotEntry, len(m.XAxis.Categories))
		for i, cat := range m.XAxis.Categories {
			if i < len(values) {
				out[i] = XyPlotEntry{Key: cat, HasValue: true, Value: values[i]}
			} else {
				out[i] = XyPlotEntry{Key: cat}
			}
		}
		return out
	}
	if len(values) == 1 {
		return []XyPlotEntry{{Key: xyJSNumberString(m.XAxis.Min), HasValue: true, Value: values[0]}}
	}
	step := (m.XAxis.Max - m.XAxis.Min) / float64(len(values)-1)
	out := make([]XyPlotEntry, len(values))
	for i, v := range values {
		out[i] = XyPlotEntry{Key: xyJSNumberString(m.XAxis.Min + float64(i)*step), HasValue: true, Value: v}
	}
	return out
}

func (m *XyChartModel) addPlot(kind XyPlotKind, title string, data []XyDataPoint) {
	values := make([]float64, len(data))
	hasPointLabel := false
	for i, d := range data {
		values[i] = d.Value
		if strings.TrimSpace(d.Label) != "" {
			hasPointLabel = true
		}
	}
	plotData := m.plotData(values)
	var pointLabels []string
	if kind == XyPlotLine && hasPointLabel {
		pointLabels = make([]string, len(data))
		for i, d := range data {
			pointLabels[i] = strings.TrimSpace(d.Label)
		}
	}
	m.Plots = append(m.Plots, XyPlot{
		Kind:        kind,
		Title:       strings.TrimSpace(title),
		Data:        plotData,
		PointLabels: pointLabels,
	})
}

// --- XYChart Lexer & Parser ---

type xyTokKind uint8

const (
	xyTokEnd xyTokKind = iota
	xyTokError
	xyTokNewline
	xyTokTitle
	xyTokAccTitle
	xyTokAccTitleValue
	xyTokAccDescr
	xyTokAccDescrValue
	xyTokAccDescrMultiline
	xyTokXyChart
	xyTokChartOrientation
	xyTokXAxis
	xyTokYAxis
	xyTokArrowDelimiter
	xyTokLine
	xyTokBar
	xyTokNumberWithDecimal
	xyTokSquareBracesStart
	xyTokSquareBracesEnd
	xyTokStr
	xyTokAlpha
	xyTokColon
	xyTokPlus
	xyTokComma
	xyTokEquals
	xyTokMult
	xyTokBrkt
	xyTokUnderscore
	xyTokDot
	xyTokAmp
	xyTokMinus
	xyTokNum
	xyTokSemi
	xyTokEOF
)

func xyTokName(k xyTokKind) string {
	switch k {
	case xyTokEnd:
		return "$end"
	case xyTokError:
		return "INVALID"
	case xyTokNewline:
		return "NEWLINE"
	case xyTokTitle:
		return "title"
	case xyTokAccTitle:
		return "acc_title"
	case xyTokAccTitleValue:
		return "acc_title_value"
	case xyTokAccDescr:
		return "acc_descr"
	case xyTokAccDescrValue:
		return "acc_descr_value"
	case xyTokAccDescrMultiline:
		return "acc_descr_multiline_value"
	case xyTokXyChart:
		return "XYCHART"
	case xyTokChartOrientation:
		return "CHART_ORIENTATION"
	case xyTokXAxis:
		return "X_AXIS"
	case xyTokYAxis:
		return "Y_AXIS"
	case xyTokArrowDelimiter:
		return "ARROW_DELIMITER"
	case xyTokLine:
		return "LINE"
	case xyTokBar:
		return "BAR"
	case xyTokNumberWithDecimal:
		return "NUMBER_WITH_DECIMAL"
	case xyTokSquareBracesStart:
		return "SQUARE_BRACES_START"
	case xyTokSquareBracesEnd:
		return "SQUARE_BRACES_END"
	case xyTokStr:
		return "STR"
	case xyTokAlpha:
		return "ALPHA"
	case xyTokColon:
		return "COLON"
	case xyTokPlus:
		return "PLUS"
	case xyTokComma:
		return "COMMA"
	case xyTokEquals:
		return "EQUALS"
	case xyTokMult:
		return "MULT"
	case xyTokBrkt:
		return "BRKT"
	case xyTokUnderscore:
		return "UNDERSCORE"
	case xyTokDot:
		return "DOT"
	case xyTokAmp:
		return "AMP"
	case xyTokMinus:
		return "MINUS"
	case xyTokNum:
		return "NUM"
	case xyTokSemi:
		return "SEMI"
	case xyTokEOF:
		return "EOF"
	default:
		return "INVALID"
	}
}

func (k xyTokKind) isWord() bool {
	switch k {
	case xyTokAmp, xyTokNum, xyTokAlpha, xyTokPlus, xyTokEquals, xyTokMult,
		xyTokDot, xyTokBrkt, xyTokMinus, xyTokUnderscore:
		return true
	}
	return false
}

func (k xyTokKind) isEOL() bool {
	return k == xyTokNewline || k == xyTokSemi || k == xyTokEOF
}

func (k xyTokKind) isText() bool {
	return k == xyTokStr || k.isWord()
}

type xyLexState uint8

const (
	xyStateInitial xyLexState = iota
	xyStateAxisData
	xyStateAxisBandData
	xyStateData
	xyStateDataInner
	xyStateString
	xyStateAccTitle
	xyStateAccDescr
	xyStateAccDescrMultiline
)

func (s xyLexState) atEnd() xyTokKind {
	switch s {
	case xyStateString:
		return xyTokStr
	case xyStateAccTitle:
		return xyTokAccTitleValue
	case xyStateAccDescr:
		return xyTokAccDescrValue
	case xyStateAccDescrMultiline:
		return xyTokAccDescrMultiline
	default:
		return xyTokEOF
	}
}

func xySingleToken(b byte) (xyTokKind, bool) {
	switch b {
	case ':':
		return xyTokColon, true
	case '+':
		return xyTokPlus, true
	case ',':
		return xyTokComma, true
	case '=':
		return xyTokEquals, true
	case '*':
		return xyTokMult, true
	case '#':
		return xyTokBrkt, true
	case '_':
		return xyTokUnderscore, true
	case '.':
		return xyTokDot, true
	case '&':
		return xyTokAmp, true
	case '-':
		return xyTokMinus, true
	case ';':
		return xyTokSemi, true
	}
	return xyTokError, false
}

func xyRunDigits(src string, q int) int {
	for q < len(src) && IsDigit(rune(src[q])) {
		q++
	}
	return q
}

type xyToken struct {
	kind  xyTokKind
	text  string
	start int
}

func tokenizeXyChart(src string) []xyToken {
	n := len(src)
	var out []xyToken
	var stack []xyLexState
	state := xyStateInitial
	p := 0

	emit := func(tok xyTokKind, s, e int) {
		out = append(out, xyToken{tok, src[s:e], s})
		p = e
	}
	push := func(s xyLexState) {
		stack = append(stack, state)
		state = s
	}
	pop := func() {
		if len(stack) > 0 {
			state = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
		}
	}
	keyword := func(at int, word string) bool {
		return WordAt(src, at, word) && !IsWord(rune(qByteAt(src, at+len(word))))
	}

	for p < n {
		c := src[p]

		if state == xyStateString {
			if c == '"' {
				p++
				pop()
			} else {
				e := n
				if rel := strings.IndexByte(src[p:], '"'); rel >= 0 {
					e = p + rel
				}
				emit(xyTokStr, p, e)
			}
			continue
		}
		if state == xyStateAccTitle || state == xyStateAccDescr {
			e := tlLineEnd(src, p)
			emit(state.atEnd(), p, e)
			pop()
			continue
		}
		if state == xyStateAccDescrMultiline {
			if c == '}' {
				p++
				pop()
			} else {
				e := n
				if rel := strings.IndexByte(src[p:], '}'); rel >= 0 {
					e = p + rel
				}
				emit(xyTokAccDescrMultiline, p, e)
			}
			continue
		}

		next := qByteAt(src, p+1)
		if c == '%' && next == '%' {
			p = tlLineEnd(src, p+2)
			continue
		}
		if c == '\n' || c == '\r' {
			if (state == xyStateAxisData || state == xyStateData) && (c == '\n' || next == '\n') {
				e := p + 1
				if c != '\n' {
					e = p + 2
				}
				emit(xyTokNewline, p, e)
				pop()
				continue
			}
			e := p + 1
			for e < n && (src[e] == '\n' || src[e] == '\r') {
				e++
			}
			emit(xyTokNewline, p, e)
			continue
		}

		switch c | 32 {
		case 't':
			if keyword(p, "title") {
				emit(xyTokTitle, p, p+5)
				continue
			}
		case 'a':
			if WordAt(src, p, "acc") {
				descr := WordAt(src, p+3, "descr")
				if descr || WordAt(src, p+3, "title") {
					k := SkipSpaces(src, p+8)
					d := qByteAt(src, k)
					if d == ':' {
						e := SkipSpaces(src, k+1)
						if descr {
							emit(xyTokAccDescr, p, e)
							push(xyStateAccDescr)
						} else {
							emit(xyTokAccTitle, p, e)
							push(xyStateAccTitle)
						}
						continue
					}
					if d == '{' && descr {
						p = SkipSpaces(src, k+1)
						push(xyStateAccDescrMultiline)
						continue
					}
				}
			}
		case 'x':
			if keyword(p, "xychart-beta") {
				emit(xyTokXyChart, p, p+12)
				continue
			}
			if keyword(p, "xychart") {
				emit(xyTokXyChart, p, p+7)
				continue
			}
			if keyword(p, "x-axis") {
				emit(xyTokXAxis, p, p+6)
				push(xyStateAxisData)
				continue
			}
		case 'y':
			if keyword(p, "y-axis") {
				emit(xyTokYAxis, p, p+6)
				push(xyStateAxisData)
				continue
			}
		case 'v':
			if WordAt(src, p, "vertical") {
				emit(xyTokChartOrientation, p, p+8)
				continue
			}
		case 'h':
			if WordAt(src, p, "horizontal") {
				emit(xyTokChartOrientation, p, p+10)
				continue
			}
		case 'l':
			if keyword(p, "line") {
				emit(xyTokLine, p, p+4)
				push(xyStateData)
				continue
			}
		case 'b':
			if keyword(p, "bar") {
				emit(xyTokBar, p, p+3)
				push(xyStateData)
				continue
			}
		}

		if c == '[' {
			if state == xyStateAxisData {
				push(xyStateAxisBandData)
			} else if state == xyStateData {
				push(xyStateDataInner)
			}
			emit(xyTokSquareBracesStart, p, p+1)
			continue
		}
		if c == ']' {
			if state == xyStateDataInner || state == xyStateAxisBandData {
				pop()
			}
			emit(xyTokSquareBracesEnd, p, p+1)
			continue
		}
		if state == xyStateAxisData && c == '-' && next == '-' && qByteAt(src, p+2) == '>' {
			emit(xyTokArrowDelimiter, p, p+3)
			continue
		}
		if state == xyStateAxisData || state == xyStateDataInner {
			q := p
			if c == '+' || c == '-' {
				q = p + 1
			}
			d := qByteAt(src, q)
			end := 0
			if IsDigit(rune(d)) {
				e := xyRunDigits(src, q+1)
				if qByteAt(src, e) == '.' && IsDigit(rune(qByteAt(src, e+1))) {
					e = xyRunDigits(src, e+2)
				}
				end = e
			} else if d == '.' && IsDigit(rune(qByteAt(src, q+1))) {
				end = xyRunDigits(src, q+2)
			}
			if end > 0 {
				emit(xyTokNumberWithDecimal, p, end)
				continue
			}
		}
		if c == '"' {
			p++
			push(xyStateString)
			continue
		}
		if IsLetter(rune(c)) {
			e := p + 1
			for e < n && IsLetter(rune(src[e])) {
				e++
			}
			emit(xyTokAlpha, p, e)
			continue
		}
		if IsDigit(rune(c)) {
			e := xyRunDigits(src, p+1)
			emit(xyTokNum, p, e)
			continue
		}
		if c < 128 {
			if IsSpace(rune(c)) {
				p = SkipSpaces(src, p+1)
				continue
			}
			if tok, ok := xySingleToken(c); ok {
				emit(tok, p, p+1)
				continue
			}
		} else {
			r, sz := utf8.DecodeRuneInString(src[p:])
			if IsSpace(r) {
				p = SkipSpaces(src, p+sz)
				continue
			}
		}
		break
	}

	if p < n {
		out = append(out, xyToken{xyTokError, "", p})
		return out
	}
	out = append(out, xyToken{state.atEnd(), "", n}, xyToken{xyTokEnd, "", n})
	return out
}

func parseXyChartModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	db := &XyChartModel{
		Title: ctx.Title,
		XAxis: XyAxis{Kind: XyAxisBand},
		YMin:  math.Inf(1),
		YMax:  math.Inf(-1),
	}
	tokens := tokenizeXyChart(src)
	i := 0

	fail := func(idx int, expected string) *PeleError {
		t := tokens[idx].kind
		if t == xyTokError {
			return SyntaxError(DiagramXyChart, src, tokens[idx].start, "", true, ctx.Origin)
		}
		return SyntaxError(DiagramXyChart, src, tokens[idx].start,
			fmt.Sprintf("Expecting %s, got '%s'", expected, xyTokName(t)), false, ctx.Origin)
	}
	expect := func(expected xyTokKind) (string, *PeleError) {
		if tokens[i].kind != expected {
			return "", fail(i, fmt.Sprintf("'%s'", xyTokName(expected)))
		}
		s := tokens[i].text
		i++
		return s, nil
	}
	readText := func() (string, *PeleError) {
		if !tokens[i].kind.isText() {
			return "", fail(i, "'STR', 'ALPHA', 'NUM'")
		}
		first := tokens[i].kind
		var b strings.Builder
		b.WriteString(tokens[i].text)
		i++
		if first != xyTokStr {
			for tokens[i].kind.isWord() {
				b.WriteString(tokens[i].text)
				i++
			}
		}
		return b.String(), nil
	}
	readRange := func() (float64, float64, *PeleError) {
		minStr, err := expect(xyTokNumberWithDecimal)
		if err != nil {
			return 0, 0, err
		}
		if _, err := expect(xyTokArrowDelimiter); err != nil {
			return 0, 0, err
		}
		maxStr, err := expect(xyTokNumberWithDecimal)
		if err != nil {
			return 0, 0, err
		}
		lo, e1 := strconv.ParseFloat(minStr, 64)
		if e1 != nil {
			lo = math.NaN()
		}
		hi, e2 := strconv.ParseFloat(maxStr, 64)
		if e2 != nil {
			hi = math.NaN()
		}
		return lo, hi, nil
	}
	readPoints := func() ([]XyDataPoint, *PeleError) {
		var out []XyDataPoint
		if _, err := expect(xyTokSquareBracesStart); err != nil {
			return nil, err
		}
		for {
			valStr, err := expect(xyTokNumberWithDecimal)
			if err != nil {
				return nil, err
			}
			val, perr := strconv.ParseFloat(valStr, 64)
			if perr != nil {
				val = math.NaN()
			}
			lbl := ""
			if tokens[i].kind == xyTokStr {
				lbl = tokens[i].text
				i++
			}
			out = append(out, XyDataPoint{Value: val, Label: lbl})
			if tokens[i].kind != xyTokComma {
				break
			}
			i++
		}
		if _, err := expect(xyTokSquareBracesEnd); err != nil {
			return nil, err
		}
		return out, nil
	}

	for {
		if tokens[i].kind.isEOL() {
			i++
		} else if tokens[i].kind != xyTokXyChart {
			break
		} else {
			i++
			if tokens[i].kind == xyTokChartOrientation {
				if tokens[i].text == "horizontal" {
					db.Orientation = XyOrientationHorizontal
				} else {
					db.Orientation = XyOrientationVertical
				}
				i++
			}
		}
	}

	for tokens[i].kind != xyTokEnd {
		t := tokens[i].kind
		i++
		switch t {
		case xyTokTitle:
			txt, err := readText()
			if err != nil {
				return nil, err
			}
			db.Title = strings.TrimSpace(txt)
		case xyTokXAxis, xyTokYAxis:
			hasTitle := false
			title := ""
			if tokens[i].kind.isText() {
				var err *PeleError
				title, err = readText()
				if err != nil {
					return nil, err
				}
				hasTitle = true
			}
			if t == xyTokXAxis && tokens[i].kind == xyTokSquareBracesStart {
				var cats []string
				for {
					i++
					cat, err := readText()
					if err != nil {
						return nil, err
					}
					cats = append(cats, strings.TrimSpace(cat))
					if tokens[i].kind != xyTokComma {
						break
					}
				}
				if _, err := expect(xyTokSquareBracesEnd); err != nil {
					return nil, err
				}
				db.XAxis = XyAxis{Kind: XyAxisBand, Title: db.XAxis.Title, Categories: cats}
				db.HasSetXAxis = true
			} else if tokens[i].kind == xyTokNumberWithDecimal || !hasTitle {
				lo, hi, err := readRange()
				if err != nil {
					return nil, err
				}
				if t == xyTokXAxis {
					db.XAxis = XyAxis{Kind: XyAxisLinear, Title: db.XAxis.Title, Min: lo, Max: hi}
					db.HasSetXAxis = true
				} else {
					db.YMin = lo
					db.YMax = hi
					db.HasSetYAxis = true
				}
			}
			trimmed := strings.TrimSpace(title)
			if t == xyTokXAxis {
				db.XAxis.Title = trimmed
			} else {
				db.YAxisTitle = trimmed
			}
		case xyTokLine, xyTokBar:
			title := ""
			if tokens[i].kind != xyTokSquareBracesStart {
				var err *PeleError
				title, err = readText()
				if err != nil {
					return nil, err
				}
			}
			pts, err := readPoints()
			if err != nil {
				return nil, err
			}
			if t == xyTokLine {
				db.addPlot(XyPlotLine, title, pts)
			} else {
				db.addPlot(XyPlotBar, title, pts)
			}
		case xyTokAccTitle:
			v, err := expect(xyTokAccTitleValue)
			if err != nil {
				return nil, err
			}
			db.AccTitle = TrimAccTitle(strings.TrimSpace(v))
		case xyTokAccDescr:
			v, err := expect(xyTokAccDescrValue)
			if err != nil {
				return nil, err
			}
			db.AccDescr = CollapseNewlineWS(strings.TrimSpace(v))
		case xyTokAccDescrMultiline:
			db.AccDescr = CollapseNewlineWS(strings.TrimSpace(tokens[i-1].text))
		default:
			i--
			return nil, fail(i, "'title', 'X_AXIS', 'Y_AXIS', 'LINE', 'BAR', 'acc_title', 'acc_descr', 'acc_descr_multiline_value'")
		}
		for tokens[i].kind.isEOL() {
			i++
		}
	}
	return db, nil
}

// --- XYChart Ticks ---

func xyTickStep(span, count float64) float64 {
	raw := span / math.Max(count, 1.0)
	power := math.Floor(math.Log10(raw))
	pow10 := math.Pow(10.0, power)
	unit := raw / pow10
	factor := 1.0
	if unit >= 7.07 {
		factor = 10.0
	} else if unit >= 3.16 {
		factor = 5.0
	} else if unit >= 1.41 {
		factor = 2.0
	}
	if power < 0 {
		return -math.Pow(10.0, -power) / factor
	}
	return factor * pow10
}

func xyTickIndex(step, value float64) float64 {
	if step > 0 {
		return value / step
	}
	return value * -step
}

func xyTickValue(step, index float64) float64 {
	var v float64
	if step > 0 {
		v = index * step
	} else {
		v = index / -step
	}
	if v == 0 {
		return 0.0
	}
	return v
}

func xyTicksBetween(lo, hi, step float64) []float64 {
	first := math.Round(xyTickIndex(step, lo))
	if xyTickValue(step, first) < lo {
		first += 1.0
	}
	last := math.Round(xyTickIndex(step, hi))
	if xyTickValue(step, last) > hi {
		last -= 1.0
	}
	var out []float64
	for idx := first; idx <= last && len(out) < 100; idx += 1.0 {
		out = append(out, xyTickValue(step, idx))
	}
	return out
}

// --- XYChart Rendering ---

const (
	xyTick      = 4.0
	xySwatch    = 12.0
	xyRow       = 26.0
	xyLegendGap = 24.0
	xyLimit     = 1e300
)

type xyMark struct {
	at    float64
	label Label
}

func xyOptOn(sec *YamlMap, key string, fallback bool) bool {
	if sec == nil {
		return fallback
	}
	if v, ok := getMapBool(sec, key); ok {
		return v
	}
	return fallback
}

func xyDimension(sec *YamlMap, key string, fallback float64) float64 {
	if sec == nil {
		return fallback
	}
	if v, ok := getMapFloat(sec, key); ok && v > 0 {
		return math.Round(math.Max(100.0, math.Min(4000.0, v)))
	}
	return fallback
}

func xyFinite(has bool, value float64) (float64, bool) {
	if !has || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return math.Max(-xyLimit, math.Min(xyLimit, value)), true
}

func xyWidest(marks []xyMark) float64 {
	w := 0.0
	for i := range marks {
		if marks[i].label.Width > w {
			w = marks[i].label.Width
		}
	}
	return w
}

func xyAligned(label *Label, x, y float64, anchor string, ctx *RenderContext) string {
	if len(label.Lines) == 1 && len(label.Lines[0]) == 1 {
		only := label.Lines[0][0]
		if only.Icon == "" && only.Math == nil && only.Style.IsEmpty() {
			return fmt.Sprintf(`<text %s text-anchor="%s">%s</text>`,
				XYAttrs(x, y+label.Size*0.35), anchor, Esc(only.Text))
		}
	}
	dx := 0.0
	if anchor == "start" {
		dx = label.Width / 2.0
	} else if anchor == "end" {
		dx = -label.Width / 2.0
	}
	return LabelSVG(label, x+dx, y, "", ctx.Theme, ctx.Icons)
}

func renderXyChart(model *XyChartModel, ctx *RenderContext) (Rendered, *PeleError) {
	if len(model.Plots) == 0 {
		return Rendered{}, NewPeleError("No Plot to render, please provide a plot with some data", ErrorSemantic).WithDiagramType(DiagramXyChart)
	}
	var chart *YamlMap
	if ctx.Config != nil {
		chart = ctx.Config.Section("xyChart")
	}
	size := 16.0
	pad := 8.0
	if ctx.Options != nil {
		if ctx.Options.FontSize != nil {
			size = *ctx.Options.FontSize
		}
		if ctx.Options.Padding != nil {
			pad = *ctx.Options.Padding
		}
	}
	small := math.Round(size * 0.875)
	tiny := math.Round(size * 0.75)
	natural := xyDimension(chart, "width", 700.0)
	width := CapWidth(ctx.Options, natural, 240.0, 0.0)
	height := math.Round(xyDimension(chart, "height", 500.0) * math.Max(width/natural, 0.6))

	cfgHorizontal := false
	if chart != nil {
		if s, ok := getMapStr(chart, "chartOrientation"); ok && s == "horizontal" {
			cfgHorizontal = true
		}
	}
	horizontal := cfgHorizontal
	if model.Orientation == XyOrientationHorizontal {
		horizontal = true
	} else if model.Orientation == XyOrientationVertical {
		horizontal = false
	}
	showValues := xyOptOn(chart, "showDataLabel", false)
	xAxis := &model.XAxis
	plots := model.Plots

	makeText := func(raw string, fontSize, maxW float64) Label {
		return LayoutLabel(raw, false, ctx.Measurer, fontSize, maxW, TextStyleNone, ctx.Icons, nil)
	}
	lineHeight := makeText("0", small, 4000.0).Height
	tinyHeight := makeText("0", tiny, 4000.0).Height

	titleRaw := ""
	if xyOptOn(chart, "showTitle", true) {
		titleRaw = model.Title
	}
	title := LayoutLabel(titleRaw, false, ctx.Measurer, size, width-2.0*pad, TextStyleBold, ctx.Icons, nil)
	titleSpace := 0.0
	if title.Height > 0 {
		titleSpace = title.Height + 12.0
	}

	type legendItem struct {
		index int
		label Label
	}
	var legend []legendItem
	legendWidth := 0.0
	if xyOptOn(chart, "showLegend", true) {
		for idx, p := range plots {
			if p.Title == "" {
				continue
			}
			lbl := makeText(p.Title, small, width*0.3)
			if lbl.Width+xySwatch+8.0 > legendWidth {
				legendWidth = lbl.Width + xySwatch + 8.0
			}
			legend = append(legend, legendItem{idx, lbl})
		}
	}
	legendSpace := 0.0
	if len(legend) > 0 {
		legendSpace = legendWidth + xyLegendGap
	}

	bars := 0
	for _, p := range plots {
		if p.Kind == XyPlotBar {
			bars++
		}
	}
	lo, loOK := xyFinite(true, model.YMin)
	if !loOK {
		lo = math.Inf(1)
	}
	hi, hiOK := xyFinite(true, model.YMax)
	if !hiOK {
		hi = math.Inf(-1)
	}
	exact := model.HasSetYAxis && !math.IsInf(lo, 0) && !math.IsInf(hi, 0) && lo != hi
	if !exact {
		lo = math.Inf(1)
		hi = math.Inf(-1)
		for _, p := range plots {
			for _, pt := range p.Data {
				v, ok := xyFinite(pt.HasValue, pt.Value)
				if !ok {
					continue
				}
				if v < lo {
					lo = v
				}
				if v > hi {
					hi = v
				}
			}
		}
		if lo > hi {
			lo, hi = 0.0, 0.0
		}
		if bars > 0 {
			lo = math.Min(lo, 0.0)
			hi = math.Max(hi, 0.0)
		}
		if lo == hi {
			if lo == 0 {
				hi = 1.0
			} else {
				half := math.Abs(lo) / 2.0
				lo -= half
				hi += half
			}
		}
	}

	valueMarks := func(length, spacing float64) []xyMark {
		cnt := math.Max(2.0, math.Min(10.0, math.Floor(length/spacing)))
		step := xyTickStep(math.Abs(hi-lo), cnt)
		if !exact {
			lo = xyTickValue(step, math.Floor(xyTickIndex(step, lo)+1e-9))
			hi = xyTickValue(step, math.Ceil(xyTickIndex(step, hi)-1e-9))
		}
		ticks := xyTicksBetween(math.Min(lo, hi), math.Max(lo, hi), step)
		marks := make([]xyMark, len(ticks))
		for i, v := range ticks {
			marks[i] = xyMark{
				at:    (v - lo) / (hi - lo),
				label: makeText(xyJSNumberString(v), small, 4000.0),
			}
		}
		return marks
	}

	isBand := xAxis.Kind == XyAxisBand
	count := 1
	if isBand {
		if len(xAxis.Categories) > count {
			count = len(xAxis.Categories)
		}
	} else {
		for _, p := range plots {
			if len(p.Data) > count {
				count = len(p.Data)
			}
		}
	}
	slot := 1.0 / float64(count)
	inset := 0.0
	if isBand || bars > 0 {
		inset = slot / 2.0
	}
	x0, x0OK := xyFinite(!isBand, xAxis.Min)
	x1, x1OK := xyFinite(!isBand, xAxis.Max)
	ranged := x0OK && x1OK && x0 != x1
	place := func(i, n int) float64 {
		if isBand {
			return (float64(i) + 0.5) * slot
		}
		frac := 0.5
		if n > 1 {
			frac = float64(i) / float64(n-1)
		} else if ranged {
			frac = 0.0
		}
		return inset + frac*(1.0-2.0*inset)
	}

	var categoryConf, valueConf *YamlMap
	if chart != nil {
		if v, ok := chart.Get("xAxis"); ok {
			categoryConf, _ = v.AsMap()
		}
		if v, ok := chart.Get("yAxis"); ok {
			valueConf, _ = v.AsMap()
		}
	}
	leftConf, bottomConf := valueConf, categoryConf
	if horizontal {
		leftConf, bottomConf = categoryConf, valueConf
	}

	leftTitleRaw := ""
	if xyOptOn(leftConf, "showTitle", true) {
		if horizontal {
			leftTitleRaw = xAxis.Title
		} else {
			leftTitleRaw = model.YAxisTitle
		}
	}
	bottomTitleRaw := ""
	if xyOptOn(bottomConf, "showTitle", true) {
		if horizontal {
			bottomTitleRaw = model.YAxisTitle
		} else {
			bottomTitleRaw = xAxis.Title
		}
	}
	leftTitle := makeText(leftTitleRaw, small, height*0.8)
	bottomTitle := makeText(bottomTitleRaw, small, width*0.8)
	leftTick := 0.0
	if xyOptOn(leftConf, "showTick", true) {
		leftTick = xyTick
	}
	bottomTick := 0.0
	if xyOptOn(bottomConf, "showTick", true) {
		bottomTick = xyTick
	}
	leftLabels := xyOptOn(leftConf, "showLabel", true)
	bottomLabels := xyOptOn(bottomConf, "showLabel", true)

	wrapAt := math.Max(48.0, (width-2.0*pad-64.0-legendSpace)*slot-8.0)
	if horizontal {
		wrapAt = width * 0.3
	}
	var categories []Label
	categoryWidth, categoryHeight := 0.0, 0.0
	if isBand && xyOptOn(categoryConf, "showLabel", true) {
		categories = make([]Label, len(xAxis.Categories))
		for i, c := range xAxis.Categories {
			lbl := makeText(c, small, wrapAt)
			categories[i] = lbl
			if lbl.Width > categoryWidth {
				categoryWidth = lbl.Width
			}
			if lbl.Height > categoryHeight {
				categoryHeight = lbl.Height
			}
		}
	}

	categoryMarks := func(length float64) []xyMark {
		var marks []xyMark
		if isBand {
			need := categoryWidth + 12.0
			if len(categories) == 0 {
				need = 8.0
			} else if horizontal {
				need = categoryHeight
			}
			every := int(math.Ceil(need / (length * slot)))
			if every < 1 {
				every = 1
			}
			for i := 0; i < len(xAxis.Categories); i += every {
				lbl := EmptyLabel()
				if i < len(categories) {
					lbl = categories[i]
				}
				marks = append(marks, xyMark{at: (float64(i) + 0.5) * slot, label: lbl})
			}
		} else if x0OK && x1OK {
			if x0 != x1 {
				spacing := 80.0
				if horizontal {
					spacing = 32.0
				}
				cnt := math.Max(2.0, math.Min(10.0, math.Floor(length/spacing)))
				step := xyTickStep(math.Abs(x1-x0), cnt)
				for _, v := range xyTicksBetween(math.Min(x0, x1), math.Max(x0, x1), step) {
					marks = append(marks, xyMark{
						at:    inset + ((v-x0)/(x1-x0))*(1.0-2.0*inset),
						label: makeText(xyJSNumberString(v), small, 4000.0),
					})
				}
			} else {
				marks = append(marks, xyMark{at: 0.5, label: makeText(xyJSNumberString(x0), small, 4000.0)})
			}
		}
		return marks
	}

	pointLabelWidth := 0.0
	valueWidth := 0.0
	for _, p := range plots {
		for _, lbl := range p.PointLabels {
			if w := ctx.Measurer.Width(lbl, tiny, TextStyleNone); w > pointLabelWidth {
				pointLabelWidth = w
			}
		}
		if showValues && horizontal && p.Kind == XyPlotBar {
			for _, pt := range p.Data {
				if v, ok := xyFinite(pt.HasValue, pt.Value); ok {
					s := xyJSNumberString(v)
					if w := ctx.Measurer.Width(s, tiny, TextStyleNone); w > valueWidth {
						valueWidth = w
					}
				}
			}
		}
	}

	bottomLabelHeight := 0.0
	if bottomLabels {
		if horizontal || !isBand {
			bottomLabelHeight = lineHeight
		} else {
			bottomLabelHeight = categoryHeight
		}
	}
	bottomSpace := bottomTick
	if bottomLabelHeight > 0 {
		bottomSpace += bottomLabelHeight + 4.0
	}
	if bottomTitle.Height > 0 {
		bottomSpace += bottomTitle.Height + 4.0
	}
	headroom := 0.0
	if !horizontal {
		if pointLabelWidth > 0 || showValues {
			headroom = tinyHeight + 4.0
		} else if leftLabels {
			headroom = lineHeight / 2.0
		}
	}
	top := pad + titleSpace + headroom
	plotHeight := math.Max(height-pad-bottomSpace-top, 1.0)
	bottom := top + plotHeight

	var leftMarks []xyMark
	if horizontal {
		leftMarks = categoryMarks(plotHeight)
	} else {
		leftMarks = valueMarks(plotHeight, 56.0)
	}
	leftLabelWidth := 0.0
	if leftLabels {
		leftLabelWidth = xyWidest(leftMarks)
	}
	left := pad + leftTick
	if leftTitle.Height > 0 {
		left += leftTitle.Height + 6.0
	}
	if leftLabelWidth > 0 {
		left += leftLabelWidth + 6.0
	}
	besideA := 0.0
	if pointLabelWidth > 0 {
		besideA = pointLabelWidth + 12.0
	}
	besideB := 0.0
	if valueWidth > 0 {
		besideB = valueWidth + 8.0
	}
	reach := 0.0
	if horizontal {
		reach = math.Min(width*0.25, math.Max(besideA, besideB))
	}
	plotWidth := math.Max(width-pad-left-legendSpace-reach, 1.0)
	var bottomMarks []xyMark
	if horizontal {
		bottomMarks = valueMarks(plotWidth, 80.0)
	} else {
		bottomMarks = categoryMarks(plotWidth)
	}
	if bottomLabels && legendSpace+reach == 0 {
		over := 0.0
		for _, m := range bottomMarks {
			if o := m.at*plotWidth + m.label.Width/2.0 - plotWidth; o > over {
				over = o
			}
		}
		plotWidth = math.Max(plotWidth-over, 1.0)
	}
	right := left + plotWidth

	px := func(c, v float64) float64 {
		if horizontal {
			return left + v*plotWidth
		}
		return left + c*plotWidth
	}
	py := func(c, v float64) float64 {
		if horizontal {
			return top + c*plotHeight
		}
		return bottom - v*plotHeight
	}
	scale := func(val float64) float64 { return (val - lo) / (hi - lo) }
	clamp01 := func(v float64) float64 { return math.Max(0.0, math.Min(1.0, v)) }

	rule := func(v float64) string {
		if horizontal {
			return fmt.Sprintf("M%s,%sV%s", Num(px(0, v)), Num(top), Num(bottom))
		}
		return fmt.Sprintf("M%s,%sH%s", Num(left), Num(py(0, v)), Num(right))
	}

	var grid strings.Builder
	gridMarks := leftMarks
	if horizontal {
		gridMarks = bottomMarks
	}
	for _, m := range gridMarks {
		grid.WriteString(rule(m.at))
	}

	var axis, labels strings.Builder
	if xyOptOn(leftConf, "showAxisLine", true) {
		axis.WriteString(fmt.Sprintf("M%s,%sV%s", Num(left), Num(top), Num(bottom)))
	}
	if xyOptOn(bottomConf, "showAxisLine", true) {
		axis.WriteString(fmt.Sprintf("M%s,%sH%s", Num(left), Num(bottom), Num(right)))
	}
	for i := range leftMarks {
		m := &leftMarks[i]
		y := bottom - m.at*plotHeight
		if horizontal {
			y = top + m.at*plotHeight
		}
		if leftTick > 0 {
			axis.WriteString(fmt.Sprintf("M%s,%sh%s", Num(left), Num(y), Num(-leftTick)))
		}
		if leftLabels {
			labels.WriteString(xyAligned(&m.label, left-leftTick-6.0, y, "end", ctx))
		}
	}
	for i := range bottomMarks {
		m := &bottomMarks[i]
		at := left + m.at*plotWidth
		if bottomTick > 0 {
			axis.WriteString(fmt.Sprintf("M%s,%sv%s", Num(at), Num(bottom), Num(bottomTick)))
		}
		if bottomLabels {
			labels.WriteString(xyAligned(&m.label, at, bottom+bottomTick+4.0+m.label.Height/2.0, "middle", ctx))
		}
	}

	span := plotWidth * slot
	if horizontal {
		span = plotHeight * slot
	}
	group := span * 0.7
	barsDenom := bars
	if barsDenom < 1 {
		barsDenom = 1
	}
	thickness := group / float64(barsDenom)
	gap := 0.0
	if bars > 1 {
		gap = math.Min(2.0, thickness*0.2)
	}
	base := clamp01(scale(0.0))
	if bars > 0 && base > 0 && base < 1 {
		axis.WriteString(rule(base))
	}

	var series, lines, outside, pointLabels strings.Builder
	barIdx := 0

	for idx, plot := range plots {
		color := ctx.Theme.SeriesColor(idx, ctx.Palette)
		idAttr := ""
		if plot.Title != "" {
			idAttr = fmt.Sprintf(` data-id="%s"`, EscText(plot.Title))
		}
		n := len(plot.Data)
		if isBand && count < n {
			n = count
		}
		if plot.Kind == XyPlotBar {
			offset := (float64(barIdx)-float64(bars-1)/2.0)*thickness - (thickness-gap)/2.0
			barIdx++
			var rects strings.Builder
			for i := 0; i < n; i++ {
				vVal, ok := xyFinite(plot.Data[i].HasValue, plot.Data[i].Value)
				if !ok {
					continue
				}
				c := place(i, n)
				v := clamp01(scale(vVal))
				from := math.Min(base, v)
				to := math.Max(base, v)
				var bx, by, bw, bh float64
				if horizontal {
					bx, by, bw, bh = px(c, from), py(c, 0)+offset, (to-from)*plotWidth, thickness-gap
				} else {
					bx, by, bw, bh = px(c, 0)+offset, py(c, to), thickness-gap, (to-from)*plotHeight
				}
				rects.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s"/>`, Num(bx), Num(by), Num(bw), Num(bh)))
				if !showValues {
					continue
				}
				lbl := xyJSNumberString(vVal)
				w := ctx.Measurer.Width(lbl, tiny, TextStyleNone)
				outDir := 1.0
				if v < base {
					outDir = -1.0
				}
				tx := bx + bw/2.0
				ty := by + bh/2.0
				anchor := "middle"
				if horizontal {
					if bh < tiny {
						continue
					}
					if outDir > 0 {
						tx = bx + bw + 6.0
						anchor = "start"
					} else {
						tx = bx - 6.0
						anchor = "end"
					}
				} else {
					if w+2.0 > span/float64(bars) {
						continue
					}
					if outDir > 0 {
						ty = by - (tinyHeight/2.0 + 2.0)
					} else {
						ty = by + bh + (tinyHeight/2.0 + 2.0)
					}
				}
				outside.WriteString(fmt.Sprintf(`<text %s text-anchor="%s">%s</text>`, XYAttrs(tx, ty+tiny*0.35), anchor, lbl))
			}
			series.WriteString(fmt.Sprintf(`<g class="pele-series pele-bars"%s fill="%s">%s</g>`, idAttr, color, rects.String()))
		} else {
			var d, dots strings.Builder
			pen := false
			pc := 0.0
			pv := math.NaN()
			for i := 0; i < n; i++ {
				vVal, ok := xyFinite(plot.Data[i].HasValue, plot.Data[i].Value)
				if !ok {
					pv = math.NaN()
					continue
				}
				c := place(i, n)
				v := scale(vVal)
				visible := v >= 0.0 && v <= 1.0
				if math.IsNaN(pv) {
					if visible {
						d.WriteString(fmt.Sprintf("M%s,%s", Num(px(c, v)), Num(py(c, v))))
					}
					pen = visible
				} else {
					dv := v - pv
					t0, t1 := 0.0, 1.0
					if dv != 0 {
						a := -pv / dv
						b := (1.0 - pv) / dv
						t0 = math.Max(t0, math.Min(a, b))
						t1 = math.Min(t1, math.Max(a, b))
					} else if !visible {
						t0 = 2.0
					}
					if t0 <= t1 {
						c0 := pc + (c-pc)*t0
						v0 := pv + dv*t0
						c1 := pc + (c-pc)*t1
						v1 := pv + dv*t1
						if !pen || t0 > 0 {
							d.WriteString(fmt.Sprintf("M%s,%s", Num(px(c0, v0)), Num(py(c0, v0))))
						}
						d.WriteString(fmt.Sprintf("L%s,%s", Num(px(c1, v1)), Num(py(c1, v1))))
					}
					pen = visible
				}
				pc, pv = c, v
				if !visible {
					continue
				}
				cx := px(c, v)
				cy := py(c, v)
				if span >= 12.0 {
					dots.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="3"/>`, Num(cx), Num(cy)))
				}
				if i < len(plot.PointLabels) && plot.PointLabels[i] != "" {
					lbl := makeText(plot.PointLabels[i], tiny, 4000.0)
					if lbl.Height > 0 {
						half := lbl.Width / 2.0
						if horizontal {
							pointLabels.WriteString(xyAligned(&lbl, cx+10.0, cy, "start", ctx))
						} else {
							clampedX := math.Max(left+half, math.Min(right-half, cx))
							pointLabels.WriteString(xyAligned(&lbl, clampedX, cy-6.0-lbl.Height/2.0, "middle", ctx))
						}
					}
				}
			}
			lines.WriteString(fmt.Sprintf(`<g class="pele-series pele-line"%s fill="%s">`, idAttr, color))
			if d.Len() > 0 {
				lines.WriteString(fmt.Sprintf(`<path d="%s" fill="none" stroke="%s" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>`, d.String(), color))
			}
			lines.WriteString(dots.String())
			lines.WriteString("</g>")
		}
	}

	var titles strings.Builder
	if leftTitle.Height > 0 {
		titles.WriteString(fmt.Sprintf(`<g transform="translate(%s,%s) rotate(-90)">%s</g>`,
			Num(pad+leftTitle.Height/2.0), Num(top+plotHeight/2.0), LabelSVG(&leftTitle, 0, 0, "", ctx.Theme, ctx.Icons)))
	}
	titles.WriteString(LabelSVG(&bottomTitle, left+plotWidth/2.0, height-pad-bottomTitle.Height/2.0, "", ctx.Theme, ctx.Icons))

	var legendOut strings.Builder
	legendHeight := 0.0
	for i := range legend {
		legendHeight += math.Max(xyRow, legend[i].label.Height+6.0)
	}
	ly := top + math.Max(plotHeight-legendHeight, 0.0)/2.0
	lx := right + reach + xyLegendGap
	for i := range legend {
		item := &legend[i]
		row := math.Max(xyRow, item.label.Height+6.0)
		if ly+row > height {
			break
		}
		y := ly + row/2.0
		color := ctx.Theme.SeriesColor(item.index, ctx.Palette)
		legendOut.WriteString(fmt.Sprintf(`<g class="pele-legend-item" data-id="%s">`, EscText(plots[item.index].Title)))
		if plots[item.index].Kind == XyPlotBar {
			legendOut.WriteString(fmt.Sprintf(`<rect %s rx="2" fill="%s"/>`, RectBox(lx, y-xySwatch/2.0, xySwatch, xySwatch), color))
		} else {
			legendOut.WriteString(fmt.Sprintf(`<path d="M%s,%sh%s" stroke="%s" stroke-width="2" stroke-linecap="round"/>`,
				Num(lx), Num(y), Num(xySwatch), color))
		}
		legendOut.WriteString(LabelSVG(&item.label, lx+xySwatch+8.0+item.label.Width/2.0, y, "", ctx.Theme, ctx.Icons))
		legendOut.WriteString("</g>")
		ly += row
	}

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	if grid.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<path class="pele-grid" d="%s" stroke="%s"/>`, grid.String(), ctx.Theme.SurfaceAlt()))
	}
	content.WriteString(fmt.Sprintf(`<g class="pele-plot">%s%s</g>`, series.String(), lines.String()))
	if axis.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<path class="pele-axis" d="%s" fill="none" stroke="%s"/>`, axis.String(), ctx.Theme.Border()))
	}
	if labels.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-axis-labels" font-size="%s" fill="%s">%s</g>`, Num(small), ctx.Theme.Muted(), labels.String()))
	}
	if titles.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-axis-titles" font-size="%s">%s</g>`, Num(small), titles.String()))
	}
	if outside.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-data-labels" font-size="%s">%s</g>`, Num(tiny), outside.String()))
	}
	if pointLabels.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-point-labels" font-size="%s">%s</g>`, Num(tiny), pointLabels.String()))
	}
	if legendOut.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-legend" font-size="%s">%s</g>`, Num(small), legendOut.String()))
	}

	return ctx.FinishPlain(
		"xychart",
		width, height, size,
		Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr},
		content.String(),
	), nil
}
