package pele

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type VennSubset struct {
	Sets  []string
	Size  float64
	Label string
}

type VennText struct {
	Sets  []string
	ID    string
	Label string
}

type VennStyleProp struct {
	Key   string
	Value string
}

type VennStyle struct {
	Targets []string
	Styles  []VennStyleProp
}

type VennModel struct {
	Title     string
	Subsets   []VennSubset
	TextNodes []VennText
	Styles    []VennStyle
}

func (m *VennModel) DiagramType() DiagramType { return DiagramVenn }

// --- Normalization & DB ---

func vennNormalizeText(text string) string {
	trimmed := strings.TrimFunc(text, IsSpace)
	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		return trimmed[1 : len(trimmed)-1]
	}
	return trimmed
}

func vennNormalizeIDs(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = vennNormalizeText(id)
	}
	sort.Strings(out)
	return out
}

func vennKey(sets []string) string {
	return strings.Join(sets, "\x00")
}

type vennDb struct {
	title     string
	subsets   []VennSubset
	textNodes []VennText
	styles    []VennStyle
	known     map[string]struct{}
	current   []string
	hasCur    bool
	indent    bool
}

func newVennDb() *vennDb {
	return &vennDb{
		known: make(map[string]struct{}),
	}
}

func (db *vennDb) addSubset(ids []string, label string, size *float64) {
	sets := vennNormalizeIDs(ids)
	cp := make([]string, len(sets))
	copy(cp, sets)
	db.current = cp
	db.hasCur = true
	if len(sets) == 1 {
		db.known[sets[0]] = struct{}{}
	}
	n := float64(len(ids))
	sz := 10.0 / (n * n)
	if size != nil {
		sz = *size
	}
	normLabel := ""
	if label != "" {
		normLabel = vennNormalizeText(label)
	}
	db.subsets = append(db.subsets, VennSubset{
		Sets:  sets,
		Size:  sz,
		Label: normLabel,
	})
}

func (db *vennDb) addText(ids []string, id, label string) {
	normLabel := ""
	if label != "" {
		normLabel = vennNormalizeText(label)
	}
	db.textNodes = append(db.textNodes, VennText{
		Sets:  vennNormalizeIDs(ids),
		ID:    vennNormalizeText(id),
		Label: normLabel,
	})
}

func (db *vennDb) addStyle(ids []string, data []VennStyleProp) {
	var props []VennStyleProp
	idxByKey := make(map[string]int, len(data))
	for _, p := range data {
		val := ""
		if p.Value != "" {
			val = vennNormalizeText(p.Value)
		}
		if idx, ok := idxByKey[p.Key]; ok {
			props[idx].Value = val
		} else {
			idxByKey[p.Key] = len(props)
			props = append(props, VennStyleProp{Key: p.Key, Value: val})
		}
	}
	db.styles = append(db.styles, VennStyle{
		Targets: vennNormalizeIDs(ids),
		Styles:  props,
	})
}

func (db *vennDb) validateUnionIDs(ids []string) *PeleError {
	var unknown []string
	for _, id := range ids {
		norm := vennNormalizeText(id)
		if _, ok := db.known[norm]; !ok {
			unknown = append(unknown, norm)
		}
	}
	if len(unknown) > 0 {
		return NewPeleError("unknown set identifier: "+strings.Join(unknown, ", "), ErrorSemantic).WithDiagramType(DiagramVenn)
	}
	return nil
}

// --- Lexer & Parser ---

type vennToken uint8

const (
	vennTokEnd vennToken = iota
	vennTokError
	vennTokEof
	vennTokNewline
	vennTokVenn
	vennTokTitle
	vennTokSet
	vennTokUnion
	vennTokText
	vennTokIndentText
	vennTokStyle
	vennTokBracketLabel
	vennTokNumeric
	vennTokHexColor
	vennTokRgbColor
	vennTokRgbaColor
	vennTokIdentifier
	vennTokString
	vennTokComma
	vennTokColon
)

func vennTokName(t vennToken) string {
	switch t {
	case vennTokEnd:
		return "$end"
	case vennTokError:
		return "INVALID"
	case vennTokEof:
		return "EOF"
	case vennTokNewline:
		return "NEWLINE"
	case vennTokVenn:
		return "VENN"
	case vennTokTitle:
		return "TITLE"
	case vennTokSet:
		return "SET"
	case vennTokUnion:
		return "UNION"
	case vennTokText:
		return "TEXT"
	case vennTokIndentText:
		return "INDENT_TEXT"
	case vennTokStyle:
		return "STYLE"
	case vennTokBracketLabel:
		return "BRACKET_LABEL"
	case vennTokNumeric:
		return "NUMERIC"
	case vennTokHexColor:
		return "HEXCOLOR"
	case vennTokRgbColor:
		return "RGBCOLOR"
	case vennTokRgbaColor:
		return "RGBACOLOR"
	case vennTokIdentifier:
		return "IDENTIFIER"
	case vennTokString:
		return "STRING"
	case vennTokComma:
		return "COMMA"
	case vennTokColon:
		return "COLON"
	default:
		return ""
	}
}

func (t vennToken) isStyleValuePart() bool {
	switch t {
	case vennTokIdentifier, vennTokNumeric, vennTokHexColor, vennTokRgbColor, vennTokRgbaColor:
		return true
	}
	return false
}

type vennKW struct {
	word string
	tok  vennToken
}

var vennKeywords = []vennKW{
	{"venn-beta", vennTokVenn},
	{"venn", vennTokVenn},
	{"set", vennTokSet},
	{"union", vennTokUnion},
	{"text", vennTokText},
	{"style", vennTokStyle},
}

type vennLexer struct {
	src       string
	text      string
	start     int
	at        int
	lineStart bool
	ended     bool
}

func (l *vennLexer) byteAt(idx int) byte {
	if idx < 0 || idx >= len(l.src) {
		return 0
	}
	return l.src[idx]
}

func (l *vennLexer) keyword(at int, word string) bool {
	return WordAt(l.src, at, word) && !IsWord(rune(l.byteAt(at+len(word))))
}

func (l *vennLexer) color(at, parts int) (int, bool) {
	i := at + 1
	n := len(l.src)
	for part := 0; part < parts; part++ {
		i = SkipSpaces(l.src, i)
		from := i
		for i < n && (IsDigit(rune(l.src[i])) || l.src[i] == '.') {
			i++
		}
		if i == from {
			return 0, false
		}
		i = SkipSpaces(l.src, i)
		expected := byte(',')
		if part == parts-1 {
			expected = ')'
		}
		if l.byteAt(i) != expected {
			return 0, false
		}
		i++
	}
	return i, true
}

func (l *vennLexer) afterLineFeed(at int) bool {
	k := at
	for k > 0 && (l.src[k-1] == ' ' || l.src[k-1] == '\t') {
		k--
	}
	return k > 0 && l.src[k-1] == '\n'
}

func (l *vennLexer) lineEnd(from int) int {
	if rel := strings.IndexByte(l.src[from:], '\n'); rel >= 0 {
		return from + rel
	}
	return len(l.src)
}

func (l *vennLexer) emit(kind vennToken, end int) vennToken {
	l.text = l.src[l.at:end]
	l.at = end
	return kind
}

func (l *vennLexer) next(db *vennDb) vennToken {
	n := len(l.src)
	for {
		i := l.at
		l.start = i
		l.text = ""
		if i >= n {
			if l.ended {
				return vennTokEnd
			}
			l.ended = true
			return vennTokEof
		}
		c := l.src[i]
		if c == '%' && l.byteAt(i+1) == '%' && l.byteAt(i+2) != '{' {
			l.at = l.lineEnd(i + 2)
			continue
		}
		if l.lineStart && WordAt(l.src, i, "title") && l.afterLineFeed(i) &&
			strings.TrimFunc(l.src[i+5:l.lineEnd(i+5)], IsSpace) == "" {
			j := l.lineEnd(i + 5)
			for j < n && (l.src[j] == '\n' || l.src[j] == '\r') {
				j++
			}
			l.at = j
			continue
		}
		if l.lineStart {
			if c == ' ' || c == '\t' {
				j := i + 1
				for j < n && (l.src[j] == ' ' || l.src[j] == '\t') {
					j++
				}
				l.at = j
				if l.keyword(j, "text") && db.indent {
					l.at = j + 4
					l.lineStart = false
					l.text = l.src[i:j]
					return vennTokIndentText
				}
				continue
			}
			if c != '\n' && c != '\r' {
				db.indent = false
				l.lineStart = false
			}
		}
		if c == '\n' || c == '\r' {
			i++
			for i < n && (l.src[i] == '\n' || l.src[i] == '\r') {
				i++
			}
			l.lineStart = true
			return l.emit(vennTokNewline, i)
		}
		if c == '%' && l.byteAt(i+1) == '%' {
			l.at = l.lineEnd(i)
			continue
		}
		if c == ' ' || c == '\t' {
			i++
			for i < n && (l.src[i] == ' ' || l.src[i] == '\t') {
				i++
			}
			l.at = i
			continue
		}

		if ((c|32) >= 'a' && (c|32) <= 'z') || c == '_' {
			if WordAt(l.src, i, "title") && i+5 < n {
				sep, sepSz := utf8.DecodeRuneInString(l.src[i+5:])
				if IsSpace(sep) && sep != '\n' && sep != '\r' {
					startBody := i + 5 + sepSz
					end := startBody
					for end < n {
						ch := l.src[end]
						if ch == '#' || ch == '\n' || ch == ';' {
							break
						}
						end++
					}
					if end > startBody {
						return l.emit(vennTokTitle, end)
					}
				}
			}
			for _, kw := range vennKeywords {
				if l.keyword(i, kw.word) && l.byteAt(i+len(kw.word)) != '-' {
					return l.emit(kw.tok, i+len(kw.word))
				}
			}
			if WordAt(l.src, i, "rgb") {
				alpha := (l.byteAt(i+3) | 32) == 'a'
				open := i + 3
				parts := 3
				if alpha {
					open = i + 4
					parts = 4
				}
				if l.byteAt(open) == '(' {
					if end, ok := l.color(open, parts); ok {
						if alpha {
							return l.emit(vennTokRgbaColor, end)
						}
						return l.emit(vennTokRgbColor, end)
					}
				}
			}
			i++
			for i < n && (IsWord(rune(l.src[i])) || l.src[i] == '-') {
				i++
			}
			return l.emit(vennTokIdentifier, i)
		}

		if c == '[' {
			if l.byteAt(i+1) == '"' {
				rel := strings.IndexByte(l.src[i+2:], '"')
				if rel < 0 {
					return vennTokError
				}
				quote := i + 2 + rel
				if l.byteAt(quote+1) != ']' {
					return vennTokError
				}
				l.at = quote + 2
				l.text = l.src[i+2 : quote]
				return vennTokBracketLabel
			}
			end := i + 1
			for end < n && l.src[end] != ']' && l.src[end] != '"' {
				end++
			}
			if end == i+1 || l.byteAt(end) != ']' {
				return vennTokError
			}
			l.at = end + 1
			l.text = strings.TrimFunc(l.src[i+1:end], IsSpace)
			return vennTokBracketLabel
		}

		if IsDigit(rune(c)) || c == '.' || c == '+' || c == '-' {
			if c == '+' || c == '-' {
				i++
			}
			from := i
			for i < n && IsDigit(rune(l.src[i])) {
				i++
			}
			if i > from {
				if l.byteAt(i) == '.' && IsDigit(rune(l.byteAt(i+1))) {
					i += 2
					for i < n && IsDigit(rune(l.src[i])) {
						i++
					}
				}
			} else if l.byteAt(i) == '.' && IsDigit(rune(l.byteAt(i+1))) {
				i += 2
				for i < n && IsDigit(rune(l.src[i])) {
					i++
				}
			} else {
				return vennTokError
			}
			return l.emit(vennTokNumeric, i)
		}

		if c == '#' {
			end := i + 1
			for end < n && end < i+9 && IsHex(rune(l.src[end])) {
				end++
			}
			if end >= i+4 {
				return l.emit(vennTokHexColor, end)
			}
			return vennTokError
		}

		if c == '"' {
			rel := strings.IndexByte(l.src[i+1:], '"')
			if rel < 0 {
				return vennTokError
			}
			return l.emit(vennTokString, i+1+rel+1)
		}

		if c == ',' {
			return l.emit(vennTokComma, i+1)
		}
		if c == ':' {
			return l.emit(vennTokColon, i+1)
		}
		return vennTokError
	}
}

const (
	vennStmtExpected  = "'EOF', 'NEWLINE', 'TITLE', 'SET', 'UNION', 'TEXT', 'INDENT_TEXT', 'STYLE'"
	vennValueExpected = "'NUMERIC', 'IDENTIFIER', 'STRING', 'HEXCOLOR', 'RGBCOLOR', 'RGBACOLOR'"
)

type vennParser struct {
	src       string
	lexer     vennLexer
	origin    *SourceMap
	lookahead vennToken
	hasLA     bool
}

func (p *vennParser) peek(db *vennDb) vennToken {
	if !p.hasLA {
		p.lookahead = p.lexer.next(db)
		p.hasLA = true
	}
	return p.lookahead
}

func (p *vennParser) fail(db *vennDb, expected string) *PeleError {
	tok := p.peek(db)
	if tok == vennTokError {
		return SyntaxError(DiagramVenn, p.src, p.lexer.start, "", true, p.origin)
	}
	return SyntaxError(
		DiagramVenn, p.src, p.lexer.start,
		fmt.Sprintf("Expecting %s, got '%s'", expected, vennTokName(tok)),
		false, p.origin,
	)
}

func (p *vennParser) take() string {
	p.hasLA = false
	return p.lexer.text
}

func (p *vennParser) expect(db *vennDb, wanted vennToken) (string, *PeleError) {
	if p.peek(db) != wanted {
		return "", p.fail(db, fmt.Sprintf("'%s'", vennTokName(wanted)))
	}
	return p.take(), nil
}

func (p *vennParser) identifier(db *vennDb) (string, *PeleError) {
	tok := p.peek(db)
	if tok != vennTokIdentifier && tok != vennTokString {
		return "", p.fail(db, "'IDENTIFIER', 'STRING'")
	}
	return p.take(), nil
}

func (p *vennParser) identifiers(db *vennDb) ([]string, *PeleError) {
	first, err := p.identifier(db)
	if err != nil {
		return nil, err
	}
	list := []string{first}
	for p.peek(db) == vennTokComma {
		p.take()
		next, err := p.identifier(db)
		if err != nil {
			return nil, err
		}
		list = append(list, next)
	}
	return list, nil
}

func (p *vennParser) subset(db *vennDb, ids []string, isUnion bool) *PeleError {
	label := ""
	if p.peek(db) == vennTokBracketLabel {
		label = p.take()
	}
	var size *float64
	if p.peek(db) == vennTokColon {
		p.take()
		raw, err := p.expect(db, vennTokNumeric)
		if err != nil {
			return err
		}
		v, perr := strconv.ParseFloat(raw, 64)
		if perr != nil {
			v = math.NaN()
		}
		size = &v
	}
	if isUnion {
		if len(ids) < 2 {
			return NewPeleError("union requires multiple identifiers", ErrorSemantic).WithDiagramType(DiagramVenn)
		}
		if err := db.validateUnionIDs(ids); err != nil {
			return err
		}
	}
	db.addSubset(ids, label, size)
	db.indent = true
	return nil
}

func (p *vennParser) readText(db *vennDb, sets []string, hasSets bool) *PeleError {
	kind := p.peek(db)
	if kind != vennTokIdentifier && kind != vennTokString && kind != vennTokNumeric {
		return p.fail(db, "'NUMERIC', 'IDENTIFIER', 'STRING'")
	}
	id := p.take()
	label := ""
	if kind != vennTokNumeric && p.peek(db) == vennTokBracketLabel {
		label = p.take()
	}
	targetSets := sets
	if !hasSets {
		if !db.hasCur {
			return NewPeleError("text requires set", ErrorSemantic).WithDiagramType(DiagramVenn)
		}
		targetSets = db.current
	}
	db.addText(targetSets, id, label)
	return nil
}

func (p *vennParser) readStyle(db *vennDb) *PeleError {
	ids, err := p.identifiers(db)
	if err != nil {
		return err
	}
	var styles []VennStyleProp
	for {
		key, err := p.expect(db, vennTokIdentifier)
		if err != nil {
			return err
		}
		if _, err := p.expect(db, vennTokColon); err != nil {
			return err
		}
		var val string
		if p.peek(db) == vennTokString {
			val = p.take()
		} else {
			var parts []string
			for p.peek(db).isStyleValuePart() {
				parts = append(parts, p.take())
			}
			if len(parts) == 0 {
				return p.fail(db, vennValueExpected)
			}
			val = strings.Join(parts, " ")
		}
		styles = append(styles, VennStyleProp{Key: key, Value: val})
		if p.peek(db) != vennTokComma {
			break
		}
		p.take()
	}
	db.addStyle(ids, styles)
	return nil
}

func parseVenn(src string, db *vennDb, origin *SourceMap) *PeleError {
	p := &vennParser{src: src, lexer: vennLexer{src: src}, origin: origin}
	for p.peek(db) == vennTokNewline {
		p.take()
	}
	if _, err := p.expect(db, vennTokVenn); err != nil {
		return err
	}
	for {
		stmt := p.peek(db)
		if stmt == vennTokEof {
			return nil
		}
		switch stmt {
		case vennTokNewline:
			p.take()
		case vennTokTitle:
			raw := p.take()
			_, sepSz := utf8.DecodeRuneInString(raw[5:])
			db.title = raw[5+sepSz:]
		case vennTokSet:
			p.take()
			id, err := p.identifier(db)
			if err != nil {
				return err
			}
			if err := p.subset(db, []string{id}, false); err != nil {
				return err
			}
		case vennTokUnion:
			p.take()
			ids, err := p.identifiers(db)
			if err != nil {
				return err
			}
			if err := p.subset(db, ids, true); err != nil {
				return err
			}
		case vennTokText:
			p.take()
			ids, err := p.identifiers(db)
			if err != nil {
				return err
			}
			if err := p.readText(db, ids, true); err != nil {
				return err
			}
		case vennTokIndentText:
			p.take()
			if err := p.readText(db, nil, false); err != nil {
				return err
			}
		case vennTokStyle:
			p.take()
			if err := p.readStyle(db); err != nil {
				return err
			}
		default:
			return p.fail(db, vennStmtExpected)
		}
	}
}

// --- Geometry & Layout ---

type vennCircle struct {
	id string
	x  float64
	y  float64
	r  float64
}

type vennSpot struct {
	x      float64
	y      float64
	margin float64
}

func vennEnsurePairwiseSubsets(subsets []VennSubset) []VennSubset {
	present := make(map[string]struct{}, len(subsets))
	sizes := make(map[string]float64)
	for _, s := range subsets {
		cp := make([]string, len(s.Sets))
		copy(cp, s.Sets)
		sort.Strings(cp)
		present[vennKey(cp)] = struct{}{}
		if len(s.Sets) == 1 {
			sizes[s.Sets[0]] = s.Size
		}
	}
	var added []VennSubset
	for _, s := range subsets {
		if len(s.Sets) < 3 {
			continue
		}
		members := make([]string, len(s.Sets))
		copy(members, s.Sets)
		sort.Strings(members)
		for i := 0; i < len(members)-1; i++ {
			for j := i + 1; j < len(members); j++ {
				pair := []string{members[i], members[j]}
				pk := vennKey(pair)
				if _, ok := present[pk]; ok {
					continue
				}
				present[pk] = struct{}{}
				sz := 2.5
				if a, ok1 := sizes[pair[0]]; ok1 {
					if b, ok2 := sizes[pair[1]]; ok2 {
						sz = math.Min(a, b) / 4.0
					}
				}
				added = append(added, VennSubset{Sets: pair, Size: sz})
			}
		}
	}
	if len(added) == 0 {
		return subsets
	}
	combined := make([]VennSubset, 0, len(subsets)+len(added))
	combined = append(combined, subsets...)
	combined = append(combined, added...)
	return combined
}

func vennLensArea(r1, r2, d float64) float64 {
	if d >= r1+r2 {
		return 0.0
	}
	small := math.Min(r1, r2)
	if d <= math.Abs(r1-r2) {
		return math.Pi * small * small
	}
	c1 := math.Max(-1.0, math.Min(1.0, (d*d+r1*r1-r2*r2)/(2.0*d*r1)))
	c2 := math.Max(-1.0, math.Min(1.0, (d*d+r2*r2-r1*r1)/(2.0*d*r2)))
	a1 := r1 * r1 * math.Acos(c1)
	a2 := r2 * r2 * math.Acos(c2)
	rad := (-d + r1 + r2) * (d + r1 - r2) * (d - r1 + r2) * (d + r1 + r2)
	a3 := 0.5 * math.Sqrt(math.Max(0.0, rad))
	return a1 + a2 - a3
}

func vennDistanceForOverlap(r1, r2, area float64) float64 {
	low := math.Abs(r1 - r2)
	high := r1 + r2
	if math.IsNaN(area) || area <= 0.0 {
		return high
	}
	small := math.Min(r1, r2)
	if area >= math.Pi*small*small {
		return low
	}
	for k := 0; k < 48; k++ {
		mid := (low + high) / 2.0
		if vennLensArea(r1, r2, mid) > area {
			low = mid
		} else {
			high = mid
		}
	}
	return (low + high) / 2.0
}

func vennMargin(circles []vennCircle, inside, outside []int, x, y, floor float64) float64 {
	best := math.Inf(1)
	for _, i := range inside {
		c := circles[i]
		dx := x - c.x
		dy := y - c.y
		room := c.r - math.Sqrt(dx*dx+dy*dy)
		if room < best {
			if room < floor {
				return room
			}
			best = room
		}
	}
	for _, i := range outside {
		c := circles[i]
		dx := x - c.x
		dy := y - c.y
		room := math.Sqrt(dx*dx+dy*dy) - c.r
		if room < best {
			if room < floor {
				return room
			}
			best = room
		}
	}
	return best
}

func vennFindSpot(circles []vennCircle, inside, outside []int) vennSpot {
	cx, cy := 0.0, 0.0
	smallest := circles[inside[0]]
	for _, i := range inside {
		c := circles[i]
		cx += c.x / float64(len(inside))
		cy += c.y / float64(len(inside))
		if c.r < smallest.r {
			smallest = c
		}
	}
	r := smallest.r
	x, y := cx, cy
	best := vennMargin(circles, inside, outside, x, y, math.Inf(-1))
	off := 0.0

	tryPoint := func(px, py float64) bool {
		m := vennMargin(circles, inside, outside, px, py, best-r*1e-9)
		if math.IsNaN(m) || m <= best-r*1e-9 {
			return false
		}
		dist := math.Hypot(px-cx, py-cy)
		if m > best+r*1e-9 || dist < off-r*1e-9 {
			best = m
			off = dist
			x = px
			y = py
			return true
		}
		return false
	}

	const grid = 10
	for gy := -grid; gy <= grid; gy++ {
		for gx := -grid; gx <= grid; gx++ {
			if gx*gx+gy*gy <= grid*grid {
				tryPoint(smallest.x+(float64(gx)*r)/float64(grid), smallest.y+(float64(gy)*r)/float64(grid))
			}
		}
	}

	step := r / float64(grid)
	for round := 0; round < 40; round++ {
		if step <= r*1e-6 {
			break
		}
		moved := false
		for k := 0; k < 8; k++ {
			angle := (float64(k) * 2.0 * math.Pi) / 8.0
			if tryPoint(x+math.Cos(angle)*step, y+math.Sin(angle)*step) {
				moved = true
			}
		}
		if !moved {
			step /= 2.0
		}
	}
	return vennSpot{x: x, y: y, margin: best}
}

func vennLayoutCircles(subsets []VennSubset) []vennCircle {
	var order []string
	sizes := make(map[string]float64)
	for _, s := range subsets {
		for _, id := range s.Sets {
			if _, ok := sizes[id]; !ok {
				order = append(order, id)
				sizes[id] = 10.0
			}
		}
	}
	for _, s := range subsets {
		if len(s.Sets) == 1 {
			sizes[s.Sets[0]] = s.Size
		}
	}

	index := make(map[string]int, len(order))
	circles := make([]vennCircle, 0, len(order))
	largest := 0.0
	for _, id := range order {
		sz := sizes[id]
		if !math.IsNaN(sz) && !math.IsInf(sz, 0) && sz > largest {
			largest = sz
		}
	}
	if largest == 0.0 {
		largest = 10.0
	}
	widest := math.Sqrt(largest / math.Pi)
	for _, id := range order {
		sz := sizes[id]
		index[id] = len(circles)
		r := 0.0
		if !math.IsNaN(sz) && !math.IsInf(sz, 0) && sz > 0.0 {
			r = math.Sqrt(sz / math.Pi)
		}
		circles = append(circles, vennCircle{
			id: id,
			r:  math.Max(r, widest*0.3),
		})
	}
	n := len(circles)
	if n < 2 {
		return circles
	}

	type pairKey struct{ a, b int }
	overlaps := make(map[pairKey]float64)
	for _, s := range vennEnsurePairwiseSubsets(subsets) {
		if len(s.Sets) != 2 {
			continue
		}
		a := index[s.Sets[0]]
		b := index[s.Sets[1]]
		if a != b {
			if a > b {
				a, b = b, a
			}
			overlaps[pairKey{a, b}] = s.Size
		}
	}
	wanted := make(map[pairKey]float64, len(overlaps))
	for k, area := range overlaps {
		wanted[k] = vennDistanceForOverlap(circles[k.a].r, circles[k.b].r, area)
	}
	gap := widest * 0.15
	distance := func(a, b int) float64 {
		if d, ok := wanted[pairKey{a, b}]; ok {
			return d
		}
		return circles[a].r + circles[b].r + gap
	}

	if n == 2 {
		circles[1].x = distance(0, 1)
		return circles
	}

	if n == 3 {
		ab := distance(0, 1)
		ac := distance(0, 2)
		bc := distance(1, 2)
		triple := false
		for _, s := range subsets {
			uniq := make(map[string]struct{}, len(s.Sets))
			for _, id := range s.Sets {
				uniq[id] = struct{}{}
			}
			if len(uniq) == 3 {
				triple = true
				break
			}
		}
		for attempt := 0; attempt < 40; attempt++ {
			x := 0.0
			if ab > 0 {
				x = (ab*ab + ac*ac - bc*bc) / (2.0 * ab)
			}
			circles[1].x = ab
			circles[2].x = math.Max(-ac, math.Min(ac, x))
			circles[2].y = math.Sqrt(math.Max(0.0, ac*ac-x*x))
			if !triple || vennFindSpot(circles, []int{0, 1, 2}, nil).margin > widest*0.12 {
				break
			}
			ab *= 0.94
			ac *= 0.94
			bc *= 0.94
		}
		return circles
	}

	total := 0.0
	for _, c := range circles {
		total += 2.0*c.r + gap
	}
	rounds := int(math.Floor(3_000_000.0 / float64(n*n)))
	if rounds > 300 {
		rounds = 300
	}
	if n <= 64 {
		ring := total / (2.0 * math.Pi)
		for i := range circles {
			angle := (float64(i)*2.0*math.Pi)/float64(n) - math.Pi/2.0
			circles[i].x = math.Cos(angle) * ring
			circles[i].y = math.Sin(angle) * ring
		}
	} else {
		cols := int(math.Ceil(math.Sqrt(float64(n))))
		cell := 2.0*widest + gap
		for i := range circles {
			circles[i].x = float64(i%cols) * cell
			circles[i].y = float64(i/cols) * cell
		}
	}

	dx := make([]float64, n)
	dy := make([]float64, n)
	pulls := make([]int, n)
	for round := 0; round < rounds; round++ {
		for i := range dx {
			dx[i] = 0
			dy[i] = 0
			pulls[i] = 0
		}
		for a := 0; a < n; a++ {
			for b := a + 1; b < n; b++ {
				overlap, hasOverlap := wanted[pairKey{a, b}]
				apart := circles[a].r + circles[b].r + gap
				ux := circles[b].x - circles[a].x
				uy := circles[b].y - circles[a].y
				length := math.Hypot(ux, uy)
				if !hasOverlap && length >= apart {
					continue
				}
				var nx, ny float64
				if length < widest*1e-9 {
					nx = math.Cos(float64(a + b))
					ny = math.Sin(float64(a + b))
				} else {
					nx = ux / length
					ny = uy / length
				}
				target := apart
				if hasOverlap {
					target = overlap
				}
				mv := (length - target) / 2.0
				dx[a] += nx * mv
				dy[a] += ny * mv
				dx[b] -= nx * mv
				dy[b] -= ny * mv
				pulls[a]++
				pulls[b]++
			}
		}
		for i := 0; i < n; i++ {
			if pulls[i] == 0 {
				continue
			}
			circles[i].x += dx[i] / float64(pulls[i])
			circles[i].y += dy[i] / float64(pulls[i])
		}
	}
	return circles
}

type vennCorner struct {
	x, y float64
	a, b int
}

func vennRegionPath(circles []vennCircle) string {
	whole := func(c vennCircle) string {
		r := Num(c.r)
		left := Num(c.x - c.r)
		right := Num(c.x + c.r)
		cy := Num(c.y)
		return fmt.Sprintf("M%s,%sA%s,%s 0 1 1 %s,%sA%s,%s 0 1 1 %s,%sZ", left, cy, r, r, right, cy, r, r, left, cy)
	}
	if len(circles) == 0 {
		return ""
	}
	if len(circles) == 1 {
		return whole(circles[0])
	}
	within := func(x, y float64, skip, other int) bool {
		for idx, c := range circles {
			if idx != skip && idx != other && math.Hypot(x-c.x, y-c.y) > c.r*(1.0+1e-9) {
				return false
			}
		}
		return true
	}

	var corners []vennCorner
	for i := 0; i < len(circles); i++ {
		for j := i + 1; j < len(circles); j++ {
			a := circles[i]
			b := circles[j]
			d := math.Hypot(b.x-a.x, b.y-a.y)
			if d >= a.r+b.r || d <= math.Abs(a.r-b.r) || d == 0.0 {
				continue
			}
			along := (a.r*a.r - b.r*b.r + d*d) / (2.0 * d)
			up := math.Sqrt(math.Max(0.0, a.r*a.r-along*along))
			mx := a.x + ((b.x-a.x)*along)/d
			my := a.y + ((b.y-a.y)*along)/d
			for _, sign := range [2]float64{1.0, -1.0} {
				x := mx + (sign*up*(b.y-a.y))/d
				y := my - (sign*up*(b.x-a.x))/d
				if within(x, y, i, j) {
					corners = append(corners, vennCorner{x: x, y: y, a: i, b: j})
				}
			}
		}
	}

	if len(corners) < 2 {
		smallestIdx := 0
		for idx, c := range circles {
			if c.r < circles[smallestIdx].r {
				smallestIdx = idx
			}
		}
		smallest := circles[smallestIdx]
		for idx, c := range circles {
			if idx != smallestIdx && math.Hypot(c.x-smallest.x, c.y-smallest.y)+smallest.r > c.r*(1.0+1e-9) {
				return ""
			}
		}
		return whole(smallest)
	}

	cx, cy := 0.0, 0.0
	for _, p := range corners {
		cx += p.x
		cy += p.y
	}
	cx /= float64(len(corners))
	cy /= float64(len(corners))
	sort.Slice(corners, func(i, j int) bool {
		return math.Atan2(corners[i].y-cy, corners[i].x-cx) < math.Atan2(corners[j].y-cy, corners[j].x-cx)
	})

	var d strings.Builder
	for i := range corners {
		from := corners[i]
		to := corners[(i+1)%len(corners)]
		if i == 0 {
			d.WriteString(fmt.Sprintf("M%s,%s", Num(from.x), Num(from.y)))
		}
		var arc *vennCircle
		large := 0
		narrowest := math.Inf(1)
		for _, cid := range [2]int{from.a, from.b} {
			if cid != to.a && cid != to.b {
				continue
			}
			c := circles[cid]
			start := math.Atan2(from.y-c.y, from.x-c.x)
			sweep := math.Atan2(to.y-c.y, to.x-c.x) - start
			if sweep <= 0 {
				sweep += 2.0 * math.Pi
			}
			mx := c.x + c.r*math.Cos(start+sweep/2.0)
			my := c.y + c.r*math.Sin(start+sweep/2.0)
			w := math.Hypot(mx-(from.x+to.x)/2.0, my-(from.y+to.y)/2.0)
			if w < narrowest {
				narrowest = w
				cp := c
				arc = &cp
				if sweep > math.Pi {
					large = 1
				} else {
					large = 0
				}
			}
		}
		if arc == nil {
			d.WriteString(fmt.Sprintf("L%s,%s", Num(to.x), Num(to.y)))
		} else {
			r := Num(arc.r)
			d.WriteString(fmt.Sprintf("A%s,%s 0 %d 1 %s,%s", r, r, large, Num(to.x), Num(to.y)))
		}
	}
	d.WriteByte('Z')
	return d.String()
}

// --- Renderer ---

const (
	vennRadius    = 100.0
	vennMaxGrowth = 1.6
)

type vennRegionLine struct {
	id    string
	hasID bool
	raw   string
	size  float64
	base  TextStyle
	label Label
}

type vennRegion struct {
	key    string
	sets   []string
	inside []int
	spot   vennSpot
	lines  []vennRegionLine
	style  ResolvedStyle
	across bool
}

func (m *VennModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	small := math.Round(size * 0.875)
	tiny := math.Round(size * 0.8125)
	pad := spOptFloat(ctx.Options.Padding, 8.0)

	circles := vennLayoutCircles(m.Subsets)
	index := make(map[string]int, len(circles))
	for i, c := range circles {
		index[c.id] = i
	}

	styleMap := make(map[string][]VennStyleProp)
	for _, entry := range m.Styles {
		k := vennKey(entry.Targets)
		cur := styleMap[k]
		for _, prop := range entry.Styles {
			replaced := false
			for j := range cur {
				if cur[j].Key == prop.Key {
					cur[j].Value = prop.Value
					replaced = true
					break
				}
			}
			if !replaced {
				cur = append(cur, prop)
			}
		}
		styleMap[k] = cur
	}
	styleOf := func(targets []string) ResolvedStyle {
		props, ok := styleMap[vennKey(targets)]
		if !ok || len(props) == 0 {
			return ResolvedStyle{}
		}
		list := make([]string, len(props))
		for i, p := range props {
			list[i] = p.Key + ":" + p.Value
		}
		return ResolveStyle(list)
	}

	neighbors := make([][]int, len(circles))
	for a := 0; a < len(circles); a++ {
		for b := a + 1; b < len(circles); b++ {
			if math.Hypot(circles[a].x-circles[b].x, circles[a].y-circles[b].y) < circles[a].r+circles[b].r {
				neighbors[a] = append(neighbors[a], b)
				neighbors[b] = append(neighbors[b], a)
			}
		}
	}

	var statedOrder []string
	statedMap := make(map[string]*VennSubset)
	for i := range m.Subsets {
		k := vennKey(m.Subsets[i].Sets)
		if _, ok := statedMap[k]; !ok {
			statedOrder = append(statedOrder, k)
		}
		statedMap[k] = &m.Subsets[i]
	}

	regions := make([]*vennRegion, 0, len(statedOrder))
	regionByKey := make(map[string]*vennRegion, len(statedOrder))
	for _, k := range statedOrder {
		subset := statedMap[k]
		seen := make(map[string]struct{}, len(subset.Sets))
		var sets []string
		for _, id := range subset.Sets {
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				sets = append(sets, id)
			}
		}
		inside := make([]int, len(sets))
		within := make(map[int]struct{}, len(sets))
		for i, id := range sets {
			ci := index[id]
			inside[i] = ci
			within[ci] = struct{}{}
		}
		smallest := inside[0]
		for _, i := range inside {
			if circles[i].r < circles[smallest].r {
				smallest = i
			}
		}
		style := styleOf(subset.Sets)
		text := subset.Label
		if text == "" && len(subset.Sets) == 1 {
			text = subset.Sets[0]
		}
		base := style.TextStyle()
		var others []int
		for _, i := range neighbors[smallest] {
			if _, ok := within[i]; !ok {
				others = append(others, i)
			}
		}
		spot := vennFindSpot(circles, inside, others)
		across := len(others) > 0 && spot.margin < circles[smallest].r*0.2
		if across {
			spot = vennFindSpot(circles, inside, nil)
		}
		var lines []vennRegionLine
		if text != "" {
			fs := small
			if len(sets) == 1 {
				fs = size
			}
			lbl := LayoutLabel(text, false, ctx.Measurer, fs, 4000.0, base, ctx.Icons, nil)
			lines = append(lines, vennRegionLine{
				raw:   text,
				size:  fs,
				base:  base,
				label: lbl,
			})
		}
		reg := &vennRegion{
			key:    k,
			sets:   sets,
			inside: inside,
			spot:   spot,
			lines:  lines,
			style:  style,
			across: across,
		}
		regions = append(regions, reg)
		regionByKey[k] = reg
	}

	for _, node := range m.TextNodes {
		if reg, ok := regionByKey[vennKey(node.Sets)]; ok {
			raw := node.Label
			if raw == "" {
				raw = node.ID
			}
			lbl := LayoutLabel(raw, false, ctx.Measurer, tiny, 4000.0, TextStyleNone, ctx.Icons, nil)
			reg.lines = append(reg.lines, vennRegionLine{
				id:    node.ID,
				hasID: true,
				raw:   raw,
				size:  tiny,
				base:  TextStyleNone,
				label: lbl,
			})
		}
	}

	largest := 0.0
	for _, c := range circles {
		if c.r > largest {
			largest = c.r
		}
	}
	scale := 1.0
	if largest > 0 {
		scale = vennRadius / largest
	}
	growth := 1.0
	for _, reg := range regions {
		if reg.spot.margin <= 0 {
			continue
		}
		w, h := 0.0, 0.0
		for _, line := range reg.lines {
			if line.label.Width > w {
				w = line.label.Width
			}
			h += line.label.Height
		}
		need := math.Hypot(w, h)/2.0 + 4.0
		g := math.Min(need/(reg.spot.margin*scale), vennMaxGrowth)
		if g > growth {
			growth = g
		}
	}
	scale *= growth

	for _, reg := range regions {
		room := math.Max(reg.spot.margin*scale*1.8, 72.0)
		for i := range reg.lines {
			if reg.lines[i].label.Width > room {
				reg.lines[i].label = LayoutLabel(reg.lines[i].raw, false, ctx.Measurer, reg.lines[i].size, room, reg.lines[i].base, ctx.Icons, nil)
			}
		}
	}

	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, c := range circles {
		minX = math.Min(minX, (c.x-c.r)*scale)
		minY = math.Min(minY, (c.y-c.r)*scale)
		maxX = math.Max(maxX, (c.x+c.r)*scale)
		maxY = math.Max(maxY, (c.y+c.r)*scale)
	}
	for _, reg := range regions {
		wide, tall := 0.0, 0.0
		for _, line := range reg.lines {
			if line.label.Width > wide {
				wide = line.label.Width
			}
			tall += line.label.Height
		}
		minX = math.Min(minX, reg.spot.x*scale-wide/2.0)
		maxX = math.Max(maxX, reg.spot.x*scale+wide/2.0)
		minY = math.Min(minY, reg.spot.y*scale-tall/2.0)
		maxY = math.Max(maxY, reg.spot.y*scale+tall/2.0)
	}
	if len(circles) == 0 {
		minX, minY, maxX, maxY = 0, 0, 0, 0
	}

	titleNorm := ""
	if m.Title != "" {
		titleNorm = vennNormalizeText(m.Title)
	}
	title := LayoutLabel(titleNorm, false, ctx.Measurer, size, 4000.0, TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	inner := math.Max(maxX-minX, title.Width)
	ox := pad + (inner-(maxX-minX))/2.0 - minX
	oy := pad + titleHeight - minY
	width := math.Ceil(inner + 2.0*pad)
	height := math.Ceil(maxY - minY + titleHeight + 2.0*pad)

	placed := make([]vennCircle, len(circles))
	for i, c := range circles {
		placed[i] = vennCircle{
			id: c.id,
			x:  c.x*scale + ox,
			y:  c.y*scale + oy,
			r:  c.r * scale,
		}
	}

	var setsOut strings.Builder
	for i, c := range placed {
		color := ctx.Theme.SeriesColor(i, ctx.Palette)
		shapeStyle := ""
		if reg, ok := regionByKey[c.id]; ok {
			shapeStyle = reg.style.Shape
		}
		setsOut.WriteString(fmt.Sprintf(
			`<circle class="pele-venn-set" data-id="%s" %s fill="%s" fill-opacity="0.2" stroke="%s"%s/>`,
			EscText(c.id), CircleBox(c.x, c.y, c.r), color, color, shapeStyle,
		))
	}

	var painted []*vennRegion
	for _, r := range regions {
		if len(r.sets) > 1 && r.style.Shape != "" {
			painted = append(painted, r)
		}
	}

	containsAll := func(haystack, needles []string) bool {
		for _, n := range needles {
			found := false
			for _, h := range haystack {
				if h == n {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	}

	var overlaps, labels strings.Builder
	for _, reg := range regions {
		id := EscText(strings.Join(reg.sets, "|"))
		if len(reg.sets) > 1 && reg.style.Shape != "" {
			rc := make([]vennCircle, len(reg.inside))
			for i, idx := range reg.inside {
				rc[i] = placed[idx]
			}
			if d := vennRegionPath(rc); d != "" {
				overlaps.WriteString(fmt.Sprintf(
					`<path class="pele-venn-overlap" data-id="%s" d="%s" fill="none"%s/>`,
					id, d, reg.style.Shape,
				))
			}
		}
		total := 0.0
		for _, l := range reg.lines {
			total += l.label.Height
		}
		if total == 0 {
			continue
		}
		x := reg.spot.x*scale + ox
		y := reg.spot.y*scale + oy - total/2.0
		fill := ""
		if !reg.across {
			if len(reg.sets) == 1 && (strings.Contains(reg.style.Shape, `"fill-opacity:`) || strings.Contains(reg.style.Shape, `;fill-opacity:`)) {
				fill = reg.style.Shape
			}
			for _, other := range painted {
				if containsAll(reg.sets, other.sets) {
					fill = other.style.Shape
				}
			}
		}
		var content strings.Builder
		for i := range reg.lines {
			line := &reg.lines[i]
			ownStyle := reg.style.Text
			if line.hasID {
				ownStyle = styleOf([]string{line.id}).Text
			}
			color, hasColor := Ink(fill, ownStyle, ctx.Theme)
			var attrs string
			if !line.hasID {
				sz := ""
				if line.size != size {
					sz = fmt.Sprintf(` font-size="%s"`, Num(line.size))
				}
				fillAttr := ""
				if hasColor {
					fillAttr = fmt.Sprintf(` fill="%s"`, color)
				}
				attrs = fmt.Sprintf(` class="pele-label"%s%s%s`, sz, fillAttr, ownStyle)
			} else {
				fillColor := ctx.Theme.Muted()
				if hasColor {
					fillColor = color
				}
				attrs = fmt.Sprintf(` class="pele-venn-text" data-id="%s" font-size="%s" fill="%s"%s`,
					EscText(line.id), Num(tiny), fillColor, ownStyle)
			}
			content.WriteString(LabelSVG(&line.label, x, y+line.label.Height/2.0, attrs, ctx.Theme, ctx.Icons))
			y += line.label.Height
		}
		labels.WriteString(fmt.Sprintf(`<g class="pele-venn-region" data-id="%s">%s</g>`, id, content.String()))
	}

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	content.WriteString(fmt.Sprintf(`<g class="pele-venn-sets">%s</g>`, setsOut.String()))
	PushGroup(&content, "pele-venn-overlaps", overlaps.String())
	PushGroup(&content, "pele-venn-labels", labels.String())

	return ctx.FinishPlain("venn", width, height, size, Accessible{}, content.String()), nil
}

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramVenn,
		Section: "venn",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			db := newVennDb()
			if ctx.Title != "" {
				db.title = ctx.Title
			}
			if err := parseVenn(src, db, ctx.Origin); err != nil {
				return nil, err
			}
			return &VennModel{
				Title:     db.title,
				Subsets:   db.subsets,
				TextNodes: db.textNodes,
				Styles:    db.styles,
			}, nil
		},
	})
}
