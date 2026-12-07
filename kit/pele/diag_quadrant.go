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
		Type:    DiagramQuadrantChart,
		Section: "quadrantChart",
		ParseFn: parseQuadrantModel,
	})
}

type QuadrantTextKind uint8

const (
	QuadrantTextPlain QuadrantTextKind = iota
	QuadrantTextMarkdown
)

type QuadrantText struct {
	Text string
	Kind QuadrantTextKind
}

func (qt QuadrantText) trimmed() QuadrantText {
	return QuadrantText{Text: strings.TrimSpace(qt.Text), Kind: qt.Kind}
}

type PointStyle struct {
	Radius      *float64
	Color       string
	StrokeColor string
	StrokeWidth string
}

type QuadrantPoint struct {
	X         float64
	Y         float64
	Text      QuadrantText
	ClassName string
	Style     PointStyle
}

type QuadrantModel struct {
	Title       string
	AccTitle    string
	AccDescr    string
	Quadrants   [4]*QuadrantText
	XAxisLeft   *QuadrantText
	XAxisRight  *QuadrantText
	YAxisBottom *QuadrantText
	YAxisTop    *QuadrantText
	Points      []QuadrantPoint
	Classes     map[string]PointStyle
}

func (m *QuadrantModel) DiagramType() DiagramType { return DiagramQuadrantChart }

func (m *QuadrantModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderQuadrant(m, ctx), nil
}

func qIsDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func qIsHexCode(s string) bool {
	digits := strings.TrimPrefix(s, "#")
	if len(digits) != 3 && len(digits) != 6 {
		return false
	}
	for i := 0; i < len(digits); i++ {
		if !IsHex(rune(digits[i])) {
			return false
		}
	}
	return true
}

func qIsPixels(s string) bool {
	if !strings.HasSuffix(s, "px") {
		return false
	}
	return qIsDigits(s[:len(s)-2])
}

func qInvalidStyle(style, value, kind string) *PeleError {
	return NewPeleError(
		fmt.Sprintf("value for %s %s is invalid, please use a valid %s", style, value, kind),
		ErrorSemantic,
	).WithDiagramType(DiagramQuadrantChart)
}

func qKeyValue(style string) (string, string) {
	s := strings.TrimSpace(style)
	colon := strings.IndexByte(s, ':')
	if colon < 0 {
		return s, "undefined"
	}
	key := strings.TrimRight(s[:colon], " \t\r\n")
	rest := strings.TrimLeft(s[colon+1:], " \t\r\n")
	if next := strings.IndexByte(rest, ':'); next >= 0 {
		return key, strings.TrimRight(rest[:next], " \t\r\n")
	}
	return key, rest
}

func qParseStyles(styles []string) (PointStyle, *PeleError) {
	var out PointStyle
	for _, st := range styles {
		key, val := qKeyValue(st)
		switch key {
		case "radius":
			if !qIsDigits(val) {
				return out, qInvalidStyle(key, val, "number")
			}
			v, err := strconv.ParseFloat(val, 64)
			if err != nil {
				v = math.Inf(1)
			}
			out.Radius = &v
		case "color":
			if !qIsHexCode(val) {
				return out, qInvalidStyle(key, val, "hex code")
			}
			out.Color = val
		case "stroke-color":
			if !qIsHexCode(val) {
				return out, qInvalidStyle(key, val, "hex code")
			}
			out.StrokeColor = val
		case "stroke-width":
			if !qIsPixels(val) {
				return out, qInvalidStyle(key, val, "number of pixels (eg. 10px)")
			}
			out.StrokeWidth = val
		default:
			return out, NewPeleError(fmt.Sprintf("style named %s is not supported.", key), ErrorSemantic).WithDiagramType(DiagramQuadrantChart)
		}
	}
	return out, nil
}

func qJSNumber(raw string) float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0.0
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		if v, err := strconv.ParseUint(s[2:], 16, 64); err == nil {
			return float64(v)
		}
		return math.NaN()
	}
	if strings.HasPrefix(s, "0b") || strings.HasPrefix(s, "0B") {
		if v, err := strconv.ParseUint(s[2:], 2, 64); err == nil {
			return float64(v)
		}
		return math.NaN()
	}
	if strings.HasPrefix(s, "0o") || strings.HasPrefix(s, "0O") {
		if v, err := strconv.ParseUint(s[2:], 8, 64); err == nil {
			return float64(v)
		}
		return math.NaN()
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

type qTokKind uint8

const (
	qTokEnd qTokKind = iota
	qTokError
	qTokNewline
	qTokTitle
	qTokTitleValue
	qTokAccTitle
	qTokAccTitleValue
	qTokAccDescr
	qTokAccDescrValue
	qTokAccDescrMultiline
	qTokXAxis
	qTokYAxis
	qTokDelimiter
	qTokQuadrant1
	qTokQuadrant2
	qTokQuadrant3
	qTokQuadrant4
	qTokClassDef
	qTokMdStr
	qTokStr
	qTokClassName
	qTokPointStart
	qTokPointX
	qTokPointY
	qTokQuadrant
	qTokAlpha
	qTokUnicodeText
	qTokColon
	qTokPlus
	qTokComma
	qTokEquals
	qTokMult
	qTokBrkt
	qTokUnderscore
	qTokDot
	qTokAmp
	qTokMinus
	qTokNum
	qTokSpace
	qTokSemi
	qTokPunctuation
	qTokEOF
)

func qTokName(k qTokKind) string {
	switch k {
	case qTokEnd:
		return "$end"
	case qTokError:
		return "INVALID"
	case qTokNewline:
		return "NEWLINE"
	case qTokTitle:
		return "title"
	case qTokTitleValue:
		return "title_value"
	case qTokAccTitle:
		return "acc_title"
	case qTokAccTitleValue:
		return "acc_title_value"
	case qTokAccDescr:
		return "acc_descr"
	case qTokAccDescrValue:
		return "acc_descr_value"
	case qTokAccDescrMultiline:
		return "acc_descr_multiline_value"
	case qTokXAxis:
		return "X-AXIS"
	case qTokYAxis:
		return "Y-AXIS"
	case qTokDelimiter:
		return "AXIS-TEXT-DELIMITER"
	case qTokQuadrant1:
		return "QUADRANT_1"
	case qTokQuadrant2:
		return "QUADRANT_2"
	case qTokQuadrant3:
		return "QUADRANT_3"
	case qTokQuadrant4:
		return "QUADRANT_4"
	case qTokClassDef:
		return "CLASSDEF"
	case qTokMdStr:
		return "MD_STR"
	case qTokStr:
		return "STR"
	case qTokClassName:
		return "class_name"
	case qTokPointStart:
		return "point_start"
	case qTokPointX:
		return "point_x"
	case qTokPointY:
		return "point_y"
	case qTokQuadrant:
		return "QUADRANT"
	case qTokAlpha:
		return "ALPHA"
	case qTokUnicodeText:
		return "UNICODE_TEXT"
	case qTokColon:
		return "COLON"
	case qTokPlus:
		return "PLUS"
	case qTokComma:
		return "COMMA"
	case qTokEquals:
		return "EQUALS"
	case qTokMult:
		return "MULT"
	case qTokBrkt:
		return "BRKT"
	case qTokUnderscore:
		return "UNDERSCORE"
	case qTokDot:
		return "DOT"
	case qTokAmp:
		return "AMP"
	case qTokMinus:
		return "MINUS"
	case qTokNum:
		return "NUM"
	case qTokSpace:
		return "SPACE"
	case qTokSemi:
		return "SEMI"
	case qTokPunctuation:
		return "PUNCTUATION"
	case qTokEOF:
		return "EOF"
	default:
		return "INVALID"
	}
}

func (k qTokKind) isWord() bool {
	switch k {
	case qTokPunctuation, qTokAmp, qTokNum, qTokAlpha, qTokComma, qTokPlus,
		qTokEquals, qTokMult, qTokDot, qTokBrkt, qTokUnderscore, qTokUnicodeText:
		return true
	}
	return false
}

func (k qTokKind) isID() bool {
	switch k {
	case qTokAlpha, qTokNum, qTokMinus, qTokComma, qTokColon, qTokAmp, qTokBrkt, qTokMult, qTokUnicodeText:
		return true
	}
	return false
}

func (k qTokKind) isStyle() bool {
	switch k {
	case qTokAlpha, qTokNum, qTokColon, qTokSpace, qTokBrkt, qTokMinus:
		return true
	}
	return false
}

func (k qTokKind) isEOL() bool {
	return k == qTokNewline || k == qTokSemi || k == qTokEOF
}

func (k qTokKind) isText() bool {
	return k == qTokStr || k == qTokMdStr || k.isWord()
}

type qLexState uint8

const (
	qStateInitial qLexState = iota
	qStateTitle
	qStateAccTitle
	qStateAccDescr
	qStateAccDescrMultiline
	qStateString
	qStateMdString
	qStateClassName
	qStatePointStart
	qStatePointX
	qStatePointY
)

func (s qLexState) atEnd() (qTokKind, bool) {
	switch s {
	case qStateInitial:
		return qTokEOF, true
	case qStateTitle:
		return qTokTitleValue, true
	case qStateAccTitle:
		return qTokAccTitleValue, true
	case qStateAccDescr:
		return qTokAccDescrValue, true
	case qStateAccDescrMultiline:
		return qTokAccDescrMultiline, true
	case qStateString:
		return qTokStr, true
	default:
		return qTokEnd, false
	}
}

func qSingleToken(b byte) (qTokKind, bool) {
	switch b {
	case ':':
		return qTokColon, true
	case '+':
		return qTokPlus, true
	case ',':
		return qTokComma, true
	case '=':
		return qTokEquals, true
	case '*':
		return qTokMult, true
	case '#':
		return qTokBrkt, true
	case '_':
		return qTokUnderscore, true
	case '.':
		return qTokDot, true
	case '&':
		return qTokAmp, true
	case '-':
		return qTokMinus, true
	case ' ', '\t', 0x0b, 0x0c:
		return qTokSpace, true
	case ';':
		return qTokSemi, true
	case '!', '$', '%', '\'', '`', '?', '\\', '/':
		return qTokPunctuation, true
	}
	return qTokError, false
}

func qByteAt(src string, i int) byte {
	if i < len(src) {
		return src[i]
	}
	return 0
}

func qRunASCIISpaces(src string, q int) int {
	for q < len(src) && src[q] == ' ' {
		q++
	}
	return q
}

func qIsSpaceAt(src string, p int) bool {
	if p >= len(src) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(src[p:])
	return IsSpace(r)
}

func qScanCoordinate(src string, q int) (int, bool) {
	c := qByteAt(src, q)
	if c == '1' {
		return q + 1, true
	}
	if c != '0' {
		return 0, false
	}
	e := q + 1
	if e < len(src) {
		ch, sz := utf8.DecodeRuneInString(src[e:])
		if !IsLineEnd(ch) {
			afterDot := e + sz
			if IsDigit(rune(qByteAt(src, afterDot))) {
				e = afterDot + 1
				for e < len(src) && IsDigit(rune(src[e])) {
					e++
				}
			}
		}
	}
	return e, true
}

type qToken struct {
	kind  qTokKind
	text  string
	start int
}

func tokenizeQuadrant(src string) []qToken {
	n := len(src)
	var out []qToken
	var stack []qLexState
	state := qStateInitial
	p := 0

	spaceFrom, spaceTo := 0, 0
	dashFrom, dashTo := 0, 0
	wsFrom, wsTo := 0, 0
	gapFrom, gapTo := 0, 0

	emit := func(tok qTokKind, s, e int) {
		out = append(out, qToken{tok, src[s:e], s})
		p = e
	}
	push := func(s qLexState) {
		stack = append(stack, state)
		state = s
	}
	pop := func() {
		if len(stack) > 0 {
			state = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
		}
	}

	for p < n {
		c := src[p]
		next := qByteAt(src, p+1)

		switch state {
		case qStateInitial:
		case qStateTitle, qStateAccTitle, qStateAccDescr:
			e := tlLineEnd(src, p)
			tok, _ := state.atEnd()
			emit(tok, p, e)
			pop()
			continue
		case qStateAccDescrMultiline:
			if c == '}' {
				p++
				pop()
			} else {
				e := n
				if rel := strings.IndexByte(src[p:], '}'); rel >= 0 {
					e = p + rel
				}
				emit(qTokAccDescrMultiline, p, e)
			}
			continue
		case qStateString:
			if c == '"' {
				p++
				pop()
			} else {
				e := n
				if rel := strings.IndexByte(src[p:], '"'); rel >= 0 {
					e = p + rel
				}
				emit(qTokStr, p, e)
			}
			continue
		case qStateMdString:
			if c == '`' && next == '"' {
				p += 2
				pop()
				continue
			}
			if c != '`' && c != '"' {
				e := p + 1
				for e < n && src[e] != '`' && src[e] != '"' {
					e++
				}
				emit(qTokMdStr, p, e)
				continue
			}
			goto done
		case qStateClassName:
			if IsWord(rune(c)) {
				e := p + 1
				for e < n && IsWord(rune(src[e])) {
					e++
				}
				emit(qTokClassName, p, e)
				pop()
				continue
			}
			goto done
		case qStatePointStart:
			if e, ok := qScanCoordinate(src, p); ok {
				emit(qTokPointX, p, e)
				push(qStatePointX)
				continue
			}
			k := SkipSpaces(src, p)
			if qByteAt(src, k) == ']' {
				p = qRunASCIISpaces(src, k+1)
				pop()
				continue
			}
			goto done
		case qStatePointX:
			k := SkipSpaces(src, p)
			if qByteAt(src, k) == ',' {
				p = SkipSpaces(src, k+1)
				state = qStatePointY
				continue
			}
			goto done
		case qStatePointY:
			if e, ok := qScanCoordinate(src, p); ok {
				emit(qTokPointY, p, e)
				pop()
				continue
			}
			goto done
		}

		if c == '%' && next == '%' {
			p = tlLineEnd(src, p+2)
			continue
		}
		if c == '\n' || c == '\r' {
			e := p + 1
			for e < n && (src[e] == '\n' || src[e] == '\r') {
				e++
			}
			emit(qTokNewline, p, e)
			continue
		}

		lower := c | 32
		if lower == 't' && WordAt(src, p, "title") && !IsWord(rune(qByteAt(src, p+5))) {
			emit(qTokTitle, p, p+5)
			push(qStateTitle)
			continue
		}
		if lower == 'a' && WordAt(src, p, "acc") {
			descr := WordAt(src, p+3, "descr")
			if descr || WordAt(src, p+3, "title") {
				k := SkipSpaces(src, p+8)
				d := qByteAt(src, k)
				if d == ':' {
					e := SkipSpaces(src, k+1)
					if descr {
						emit(qTokAccDescr, p, e)
						push(qStateAccDescr)
					} else {
						emit(qTokAccTitle, p, e)
						push(qStateAccTitle)
					}
					continue
				}
				if d == '{' && descr {
					p = SkipSpaces(src, k+1)
					push(qStateAccDescrMultiline)
					continue
				}
			}
		}

		j := p
		if c == ' ' {
			if p < spaceFrom || p >= spaceTo {
				spaceFrom = p
				spaceTo = qRunASCIISpaces(src, p)
			}
			j = spaceTo
		}
		d := qByteAt(src, j)
		dl := d | 32
		var kwTok qTokKind
		kwEnd := 0
		hasKW := false
		if dl == 'x' && WordAt(src, j, "x-axis") {
			kwTok, kwEnd, hasKW = qTokXAxis, j+6, true
		} else if dl == 'y' && WordAt(src, j, "y-axis") {
			kwTok, kwEnd, hasKW = qTokYAxis, j+6, true
		} else if d == '-' {
			if j < dashFrom || j >= dashTo {
				dashFrom = j
				dashTo = j
				for dashTo < n && src[dashTo] == '-' {
					dashTo++
				}
			}
			if dashTo-j >= 2 && qByteAt(src, dashTo) == '>' {
				kwTok, kwEnd, hasKW = qTokDelimiter, dashTo+1, true
			}
		} else if dl == 'q' && WordAt(src, j, "quadrant") {
			q := qByteAt(src, j+9)
			if qByteAt(src, j+8) == '-' && q >= '1' && q <= '4' {
				switch q {
				case '1':
					kwTok = qTokQuadrant1
				case '2':
					kwTok = qTokQuadrant2
				case '3':
					kwTok = qTokQuadrant3
				default:
					kwTok = qTokQuadrant4
				}
				kwEnd, hasKW = j+10, true
			} else if WordAt(src, j+8, "chart") {
				kwTok, kwEnd, hasKW = qTokQuadrant, j+13, true
			}
		}
		if hasKW {
			emit(kwTok, p, qRunASCIISpaces(src, kwEnd))
			continue
		}

		if lower == 'c' && WordAt(src, p, "classdef") && !IsWord(rune(qByteAt(src, p+8))) {
			emit(qTokClassDef, p, p+8)
			continue
		}
		if c == '"' {
			if next == '`' {
				p += 2
				push(qStateMdString)
			} else {
				p++
				push(qStateString)
			}
			continue
		}
		if c == ':' && next == ':' && qByteAt(src, p+2) == ':' {
			p += 3
			push(qStateClassName)
			continue
		}
		if c == ':' || qIsSpaceAt(src, p) {
			k := p
			if c != ':' {
				if p < wsFrom || p >= wsTo {
					wsFrom = p
					wsTo = SkipSpaces(src, p)
				}
				k = wsTo
			}
			if qByteAt(src, k) == ':' {
				if k+1 < gapFrom || k+1 >= gapTo {
					gapFrom = k + 1
					gapTo = SkipSpaces(src, k+1)
				}
				if qByteAt(src, gapTo) == '[' {
					e := SkipSpaces(src, gapTo+1)
					emit(qTokPointStart, p, e)
					push(qStatePointStart)
					continue
				}
			}
		}

		if IsLetter(rune(c)) {
			e := p + 1
			for e < n && IsLetter(rune(src[e])) {
				e++
			}
			emit(qTokAlpha, p, e)
			continue
		}
		if c >= 128 {
			e := p + 1
			for e < n && src[e] >= 128 {
				e++
			}
			emit(qTokUnicodeText, p, e)
			continue
		}
		if IsDigit(rune(c)) {
			e := p + 1
			for e < n && IsDigit(rune(src[e])) {
				e++
			}
			emit(qTokNum, p, e)
			continue
		}
		if tok, ok := qSingleToken(c); ok {
			emit(tok, p, p+1)
			continue
		}
		break
	}
done:
	if p < n {
		out = append(out, qToken{qTokError, "", p})
		return out
	}
	if endTok, ok := state.atEnd(); ok {
		out = append(out, qToken{endTok, "", n})
	}
	out = append(out, qToken{qTokEnd, "", n})
	return out
}

const quadrantTextExpected = "'STR', 'MD_STR', 'ALPHA', 'NUM', 'UNICODE_TEXT', 'PUNCTUATION'"

func parseQuadrantModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	db := &QuadrantModel{
		Title:   ctx.Title,
		Classes: make(map[string]PointStyle),
	}
	tokens := tokenizeQuadrant(src)
	i := 0

	fail := func(idx int, expected string) *PeleError {
		t := tokens[idx].kind
		if t == qTokError {
			return SyntaxError(DiagramQuadrantChart, src, tokens[idx].start, "", true, ctx.Origin)
		}
		return SyntaxError(DiagramQuadrantChart, src, tokens[idx].start,
			fmt.Sprintf("Expecting %s, got '%s'", expected, qTokName(t)), false, ctx.Origin)
	}
	expect := func(expected qTokKind) (string, *PeleError) {
		if tokens[i].kind != expected {
			return "", fail(i, fmt.Sprintf("'%s'", qTokName(expected)))
		}
		s := tokens[i].text
		i++
		return s, nil
	}
	readText := func() (QuadrantText, *PeleError) {
		first := tokens[i].kind
		if !first.isText() {
			return QuadrantText{}, fail(i, quadrantTextExpected)
		}
		var b strings.Builder
		b.WriteString(tokens[i].text)
		i++
		for tokens[i].kind.isWord() || tokens[i].kind == qTokSpace || tokens[i].kind == qTokMinus {
			b.WriteString(tokens[i].text)
			i++
		}
		k := QuadrantTextPlain
		if first == qTokMdStr {
			k = QuadrantTextMarkdown
		}
		return QuadrantText{Text: b.String(), Kind: k}, nil
	}
	readStyles := func() ([]string, *PeleError) {
		var out []string
		for {
			if !tokens[i].kind.isStyle() {
				return nil, fail(i, "'ALPHA', 'NUM', 'COLON', 'SPACE', 'BRKT', 'MINUS'")
			}
			var b strings.Builder
			b.WriteString(tokens[i].text)
			i++
			for tokens[i].kind.isStyle() {
				b.WriteString(tokens[i].text)
				i++
			}
			out = append(out, strings.TrimSpace(b.String()))
			if tokens[i].kind != qTokComma {
				return out, nil
			}
			i++
		}
	}

	for tokens[i].kind.isEOL() || tokens[i].kind == qTokSpace {
		i++
	}
	if _, err := expect(qTokQuadrant); err != nil {
		return nil, err
	}

	for tokens[i].kind != qTokEnd {
		for tokens[i].kind == qTokSpace {
			i++
		}
		t := tokens[i].kind
		switch {
		case t == qTokClassDef:
			i++
			if _, err := expect(qTokSpace); err != nil {
				return nil, err
			}
			if !tokens[i].kind.isID() {
				return nil, fail(i, "'ALPHA', 'NUM', 'UNICODE_TEXT'")
			}
			var idB strings.Builder
			idB.WriteString(tokens[i].text)
			i++
			for tokens[i].kind.isID() {
				idB.WriteString(tokens[i].text)
				i++
			}
			if _, err := expect(qTokSpace); err != nil {
				return nil, err
			}
			styles, err := readStyles()
			if err != nil {
				return nil, err
			}
			ps, err := qParseStyles(styles)
			if err != nil {
				return nil, err
			}
			db.Classes[idB.String()] = ps
		case t == qTokXAxis || t == qTokYAxis:
			i++
			from, err := readText()
			if err != nil {
				return nil, err
			}
			var to *QuadrantText
			if tokens[i].kind == qTokDelimiter {
				i++
				if tokens[i].kind.isText() {
					v, err := readText()
					if err != nil {
						return nil, err
					}
					v = v.trimmed()
					to = &v
				} else {
					from.Text += " ⟶ "
				}
			}
			trimmedFrom := from.trimmed()
			if t == qTokXAxis {
				db.XAxisLeft = &trimmedFrom
				if to != nil {
					db.XAxisRight = to
				}
			} else {
				db.YAxisBottom = &trimmedFrom
				if to != nil {
					db.YAxisTop = to
				}
			}
		case t == qTokQuadrant1 || t == qTokQuadrant2 || t == qTokQuadrant3 || t == qTokQuadrant4:
			idx := int(t - qTokQuadrant1)
			i++
			lbl, err := readText()
			if err != nil {
				return nil, err
			}
			tr := lbl.trimmed()
			db.Quadrants[idx] = &tr
		case t == qTokTitle:
			i++
			v, err := expect(qTokTitleValue)
			if err != nil {
				return nil, err
			}
			db.Title = strings.TrimSpace(v)
		case t == qTokAccTitle:
			i++
			v, err := expect(qTokAccTitleValue)
			if err != nil {
				return nil, err
			}
			db.AccTitle = TrimAccTitle(strings.TrimSpace(v))
		case t == qTokAccDescr:
			i++
			v, err := expect(qTokAccDescrValue)
			if err != nil {
				return nil, err
			}
			db.AccDescr = CollapseNewlineWS(strings.TrimSpace(v))
		case t == qTokAccDescrMultiline:
			db.AccDescr = CollapseNewlineWS(strings.TrimSpace(tokens[i].text))
			i++
		case t.isText():
			lbl, err := readText()
			if err != nil {
				return nil, err
			}
			className := ""
			if tokens[i].kind == qTokClassName {
				className = tokens[i].text
				i++
			}
			if _, err := expect(qTokPointStart); err != nil {
				return nil, err
			}
			xStr, err := expect(qTokPointX)
			if err != nil {
				return nil, err
			}
			yStr, err := expect(qTokPointY)
			if err != nil {
				return nil, err
			}
			var styles []string
			if tokens[i].kind.isStyle() {
				styles, err = readStyles()
				if err != nil {
					return nil, err
				}
			}
			ps, err := qParseStyles(styles)
			if err != nil {
				return nil, err
			}
			db.Points = append(db.Points, QuadrantPoint{
				X:         qJSNumber(xStr),
				Y:         qJSNumber(yStr),
				Text:      lbl.trimmed(),
				ClassName: className,
				Style:     ps,
			})
		}
		if !tokens[i].kind.isEOL() {
			return nil, fail(i, "'NEWLINE', 'SEMI', 'EOF'")
		}
		i++
	}
	return db, nil
}

// --- Quadrant Rendering ---

const (
	qGap     = 4.0
	qCareful = 300
)

type qDot struct {
	cx, cy float64
	reach  float64
	text   Label
}

func qSectionLength(sec *YamlMap, key string, fallback, maxVal float64) float64 {
	if sec == nil {
		return fallback
	}
	if v, ok := getMapFloat(sec, key); ok && v >= 0 {
		return math.Min(v, maxVal)
	}
	return fallback
}

func qSectionTextSize(sec *YamlMap, key string, fallback float64) float64 {
	if sec == nil {
		return fallback
	}
	if v, ok := getMapFloat(sec, key); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return math.Max(4.0, math.Min(72.0, v))
	}
	return fallback
}

func qHexColor(c string) string {
	if strings.HasPrefix(c, "#") {
		return c
	}
	return "#" + c
}

func qSizeAttr(own, inherited float64) string {
	if own == inherited {
		return ""
	}
	return fmt.Sprintf(` font-size="%s"`, Num(own))
}

func renderQuadrant(model *QuadrantModel, ctx *RenderContext) Rendered {
	var sec *YamlMap
	if ctx.Config != nil {
		sec = ctx.Config.Section("quadrantChart")
	}
	size := 16.0
	optPad := 8.0
	if ctx.Options != nil {
		if ctx.Options.FontSize != nil {
			size = *ctx.Options.FontSize
		}
		if ctx.Options.Padding != nil {
			optPad = *ctx.Options.Padding
		}
	}
	titleSize := qSectionTextSize(sec, "titleFontSize", size)
	quadrantSize := qSectionTextSize(sec, "quadrantLabelFontSize", size)
	xAxisSize := qSectionTextSize(sec, "xAxisLabelFontSize", math.Round(size*0.875))
	yAxisSize := qSectionTextSize(sec, "yAxisLabelFontSize", math.Round(size*0.875))
	pointSize := qSectionTextSize(sec, "pointLabelFontSize", math.Round(size*0.75))

	natural := math.Round(math.Max(qSectionLength(sec, "chartWidth", 500.0, 4000.0), 100.0))
	width := math.Round(CapWidth(ctx.Options, natural, 280.0, 0.0))
	height := math.Round((math.Max(qSectionLength(sec, "chartHeight", 500.0, 4000.0), 100.0) * width) / natural)
	outer := qSectionLength(sec, "quadrantPadding", optPad, 200.0)
	xPad := qSectionLength(sec, "xAxisLabelPadding", 5.0, 200.0)
	yPad := qSectionLength(sec, "yAxisLabelPadding", 5.0, 200.0)
	hasPoints := len(model.Points) > 0

	makeLabel := func(text *QuadrantText, fontSize, maxW float64) Label {
		raw := ""
		md := false
		if text != nil {
			raw = text.Text
			md = text.Kind == QuadrantTextMarkdown
		}
		return LayoutLabel(raw, md, ctx.Measurer, fontSize, math.Max(maxW, 40.0), TextStyleNone, ctx.Icons, nil)
	}

	title := LayoutLabel(model.Title, false, ctx.Measurer, titleSize, math.Max(width-2.0*outer, 40.0), TextStyleBold, ctx.Icons, nil)
	titlePad := qSectionLength(sec, "titlePadding", 10.0, 200.0)
	titleSpace := 0.0
	if title.Height > 0 {
		titleSpace = title.Height + titlePad
	}

	hasX := (model.XAxisLeft != nil && model.XAxisLeft.Text != "") || (model.XAxisRight != nil && model.XAxisRight.Text != "")
	hasY := (model.YAxisBottom != nil && model.YAxisBottom.Text != "") || (model.YAxisTop != nil && model.YAxisTop.Text != "")
	xPos := ""
	yPos := ""
	if sec != nil {
		xPos, _ = getMapStr(sec, "xAxisPosition")
		yPos, _ = getMapStr(sec, "yAxisPosition")
	}
	xBelow := hasPoints || xPos == "bottom"
	yRight := yPos == "right"

	side := width - 2.0*outer
	xLeftMax := side
	if model.XAxisRight != nil {
		xLeftMax = side/2.0 - 16.0
	}
	xLeft := makeLabel(model.XAxisLeft, xAxisSize, xLeftMax)
	xRight := makeLabel(model.XAxisRight, xAxisSize, side/2.0-16.0)
	xHeight := math.Max(xLeft.Height, xRight.Height)
	xSpace := 0.0
	if hasX {
		xSpace = xHeight + xPad
	}
	tall := height - 2.0*outer - titleSpace - xSpace
	yBottomMax := tall
	if model.YAxisTop != nil {
		yBottomMax = tall/2.0 - 16.0
	}
	yBottom := makeLabel(model.YAxisBottom, yAxisSize, yBottomMax)
	yTop := makeLabel(model.YAxisTop, yAxisSize, tall/2.0-16.0)
	yHeight := math.Max(yBottom.Height, yTop.Height)
	ySpace := 0.0
	if hasY {
		ySpace = yHeight + yPad
	}

	left := outer
	if !yRight {
		left += ySpace
	}
	top := outer + titleSpace
	if !xBelow {
		top += xSpace
	}
	w := math.Max(side-ySpace, 0.0)
	h := math.Max(tall, 0.0)
	tileW := math.Max((w-qGap)/2.0, 0.0)
	tileH := math.Max((h-qGap)/2.0, 0.0)

	taken := []float64{left + tileW, top, left + w - tileW, top + h, left, top + tileH, left + w, top + h - tileH}
	isClear := func(from int, x0, y0, x1, y1 float64) bool {
		for k := from; k+3 < len(taken); k += 4 {
			if taken[k] < taken[k+2] && taken[k+1] < taken[k+3] &&
				x0 < taken[k+2] && x1 > taken[k] && y0 < taken[k+3] && y1 > taken[k+1] {
				return false
			}
		}
		return true
	}

	textTop := qSectionLength(sec, "quadrantTextTopPadding", 5.0, 200.0)
	rounded := ctx.Theme.RoundedStandalone()
	quadLabelAttrs := fmt.Sprintf(` class="pele-label"%s fill="%s" stroke="none"`, qSizeAttr(quadrantSize, size), ctx.Theme.Fg())
	var quadrants strings.Builder
	for k, quad := range model.Quadrants {
		x := left
		if k == 0 || k == 3 {
			x = left + w - tileW
		}
		y := top
		if k >= 2 {
			y = top + h - tileH
		}
		text := makeLabel(quad, quadrantSize, tileW-16.0)
		cx := x + tileW/2.0
		cy := y + tileH/2.0
		if hasPoints {
			cy = y + textTop + text.Height/2.0
		}
		taken = append(taken, cx-text.Width/2.0, cy-text.Height/2.0, cx+text.Width/2.0, cy+text.Height/2.0)
		quadrants.WriteString(fmt.Sprintf(
			`<g class="pele-quadrant" data-id="%d"><rect %s%s/>%s</g>`,
			k+1, RectBox(x, y, tileW, tileH), rounded,
			LabelSVG(&text, cx, cy, quadLabelAttrs, ctx.Theme, ctx.Icons),
		))
	}

	var axes strings.Builder
	if hasX {
		y := top - xPad - xHeight/2.0
		if xBelow {
			y = top + h + xPad + xHeight/2.0
		}
		lx := left + xLeft.Width/2.0
		if xRight.Height > 0 {
			lx = left + w/4.0
		}
		axes.WriteString(LabelSVG(&xLeft, lx, y, "", ctx.Theme, ctx.Icons))
		axes.WriteString(LabelSVG(&xRight, left+(w*3.0)/4.0, y, "", ctx.Theme, ctx.Icons))
	}
	if hasY {
		x := left - yPad - yHeight/2.0
		if yRight {
			x = left + w + yPad + yHeight/2.0
		}
		ySizeAttr := qSizeAttr(yAxisSize, xAxisSize)
		turned := func(lbl *Label, y float64) string {
			if lbl.Height <= 0 {
				return ""
			}
			return fmt.Sprintf(`<g transform="translate(%s,%s) rotate(-90)"%s>%s</g>`,
				Num(x), Num(y), ySizeAttr, LabelSVG(lbl, 0.0, 0.0, "", ctx.Theme, ctx.Icons))
		}
		by := top + h - yBottom.Width/2.0
		if yTop.Height > 0 {
			by = top + (h*3.0)/4.0
		}
		axes.WriteString(turned(&yBottom, by))
		axes.WriteString(turned(&yTop, top+h/4.0))
	}

	radius := qSectionLength(sec, "pointRadius", 5.0, 200.0)
	textPad := qSectionLength(sec, "pointTextPadding", 5.0, 200.0)
	fill := ctx.Theme.SeriesColor(0, ctx.Palette)
	var dots []qDot
	var circles []string

	for _, pt := range model.Points {
		if !(pt.X >= 0 && pt.X <= 1 && pt.Y >= 0 && pt.Y <= 1) {
			continue
		}
		shared, hasShared := model.Classes[pt.ClassName]
		r := radius
		if pt.Style.Radius != nil {
			r = *pt.Style.Radius
		} else if hasShared && shared.Radius != nil {
			r = *shared.Radius
		}
		r = math.Min(r, 2000.0)

		color := pt.Style.Color
		if color == "" && hasShared {
			color = shared.Color
		}
		strokeColor := pt.Style.StrokeColor
		if strokeColor == "" && hasShared {
			strokeColor = shared.StrokeColor
		}
		strokeWidth := pt.Style.StrokeWidth
		if strokeWidth == "" && hasShared {
			strokeWidth = shared.StrokeWidth
		}

		var styles []string
		if color != "" {
			styles = append(styles, "fill:"+qHexColor(color))
		}
		if strokeWidth != "" {
			if strokeColor != "" {
				styles = append(styles, "stroke:"+qHexColor(strokeColor))
			}
			styles = append(styles, "stroke-width:"+strokeWidth)
		}
		cx := left + pt.X*w
		cy := top + (1.0-pt.Y)*h
		swReach := 0.0
		if strings.HasSuffix(strokeWidth, "px") {
			if px, err := strconv.ParseFloat(strokeWidth[:len(strokeWidth)-2], 64); err == nil {
				swReach = math.Min(px, 400.0) / 2.0
			}
		}
		ptText := pt.Text
		dots = append(dots, qDot{
			cx:    cx,
			cy:    cy,
			reach: r + swReach,
			text:  makeLabel(&ptText, pointSize, w),
		})
		strokeAttr := ""
		if strokeWidth != "" && strokeColor == "" {
			strokeAttr = fmt.Sprintf(` stroke="%s"`, fill)
		}
		circles = append(circles, fmt.Sprintf(
			`<circle class="pele-point%s" data-id="%s" %s%s%s/>`,
			ClassNames(pt.ClassName), EscText(pt.Text.Text), CircleBox(cx, cy, r), strokeAttr, ResolveStyle(styles).Shape,
		))
	}

	careful := len(dots) <= qCareful
	if careful {
		for _, dot := range dots {
			taken = append(taken, dot.cx-dot.reach, dot.cy-dot.reach, dot.cx+dot.reach, dot.cy+dot.reach)
		}
	}
	var labels strings.Builder
	for di := range dots {
		dot := &dots[di]
		halfW := dot.text.Width / 2.0
		halfH := dot.text.Size*0.6 + (dot.text.Height-dot.text.LineHeight)/2.0
		away := dot.reach + textPad
		inset := math.Min(away, math.Max((tileW-dot.text.Width)/2.0, 0.0))
		quad := 3
		if dot.cx < left+w/2.0 {
			if dot.cy < top+h/2.0 {
				quad = 1
			} else {
				quad = 2
			}
		} else if dot.cy < top+h/2.0 {
			quad = 0
		}
		heading := 8 + 4*quad
		below := math.Max(dot.cy+away, taken[heading+3]+textPad) + halfH
		spots := [10]float64{
			dot.cx, dot.cy + away + halfH,
			dot.cx, dot.cy - away - halfH,
			dot.cx + away + halfW, dot.cy,
			dot.cx - away - halfW, dot.cy,
			dot.cx, below,
		}
		tx := dot.cx
		ty := spots[1]
		found := false
		for k := 0; k < 20; k += 2 {
			spot := k % 10
			margin := 0.0
			if spot == 8 {
				margin = inset
			}
			x := spots[spot]
			if (spot < 4 || spot == 8) && dot.text.Width < w {
				x = math.Max(left+halfW+margin, math.Min(left+w-halfW-margin, x))
			}
			y := spots[spot+1]
			if x-halfW >= left && x+halfW <= left+w && y-halfH >= top && y+halfH <= top+h {
				fromIdx := 0
				if k >= 10 {
					fromIdx = 8
				}
				free := !careful || isClear(fromIdx, x-halfW, y-halfH, x+halfW, y+halfH)
				if !found || free {
					tx = x
					ty = y
					found = true
				}
				if free {
					break
				}
			}
		}
		if careful {
			taken = append(taken, tx-halfW, ty-halfH, tx+halfW, ty+halfH)
		}
		labels.WriteString(LabelSVG(&dot.text, tx, ty, ` class="pele-label"`, ctx.Theme, ctx.Icons))
	}

	for l, r := 0, len(circles)-1; l < r; l, r = l+1, r-1 {
		circles[l], circles[r] = circles[r], circles[l]
	}

	titleAttrs := fmt.Sprintf(` class="pele-title"%s font-weight="%s"`, qSizeAttr(titleSize, size), ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, width/2.0, titlePad/2.0+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	content.WriteString(fmt.Sprintf(`<g class="pele-quadrants" fill="%s" stroke="%s">%s</g>`,
		ctx.Theme.Surface(), ctx.Theme.Border(), quadrants.String()))
	if axes.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-axis-labels" font-size="%s" fill="%s">%s</g>`,
			Num(xAxisSize), ctx.Theme.Muted(), axes.String()))
	}
	if len(dots) > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-points" fill="%s">%s</g>`, fill, strings.Join(circles, "")))
		content.WriteString(fmt.Sprintf(`<g class="pele-point-labels" font-size="%s">%s</g>`, Num(pointSize), labels.String()))
	}

	return ctx.FinishPlain(
		"quadrantChart",
		width, height, size,
		Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr},
		content.String(),
	)
}
