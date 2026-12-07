package pele

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramGantt,
		Section: "gantt",
		ParseFn: parseGanttModel,
	})
}

// --- Gantt types ---

type gnRaw struct {
	data  string
	start *string
	end   string
}

type gnTask struct {
	id            string
	task          string
	section       string
	startTime     *int64
	endTime       *int64
	renderEndTime *int64
	manualEndTime bool
	processed     bool
	active        bool
	done          bool
	crit          bool
	milestone     bool
	vert          bool
	order         int
	classes       []string
	prevTaskID    *string
	raw           gnRaw
}

type gnLinkEntry struct {
	id  string
	url string
}

type gnDb struct {
	title             *string
	accTitle          *string
	accDescr          *string
	dateFormat        string
	axisFormat        string
	tickInterval      *string
	todayMarker       string
	includes          []string
	excludes          []string
	inclusiveEndDates bool
	topAxis           bool
	displayMode       string
	weekday           *string
	weekend           string
	sections          []string
	links             map[string]string
	tasks             []gnTask
	byID              map[string]int
	currentSection    string
	taskCount         int
	lastOrder         int
	lastTaskID        *string
}

func (db *gnDb) DiagramType() DiagramType { return DiagramGantt }

func (db *gnDb) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return gnTryRender(db, ctx)
}

func parseGanttModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	db := gnNewDb()
	if ctx.Title != "" {
		t := ctx.Title
		db.title = &t
	}
	if ctx.Config != nil && ctx.Config.Gantt.DisplayMode != nil {
		db.displayMode = *ctx.Config.Gantt.DisplayMode
	}
	if err := gnParse(src, db, ctx.Origin); err != nil {
		return nil, err
	}
	return db, nil
}

// --- Tokens ---

type gnToken uint8

const (
	gnTokEnd gnToken = iota
	gnTokError
	gnTokOpenDirective
	gnTokAccTitle
	gnTokAccTitleValue
	gnTokAccDescr
	gnTokAccDescrValue
	gnTokAccDescrMultilineValue
	gnTokNl
	gnTokHref
	gnTokCallbackName
	gnTokCallbackArgs
	gnTokClick
	gnTokGantt
	gnTokDateFormat
	gnTokInclusiveEndDates
	gnTokTopAxis
	gnTokAxisFormat
	gnTokTickInterval
	gnTokIncludes
	gnTokExcludes
	gnTokTodayMarker
	gnTokWeekdayMonday
	gnTokWeekdayTuesday
	gnTokWeekdayWednesday
	gnTokWeekdayThursday
	gnTokWeekdayFriday
	gnTokWeekdaySaturday
	gnTokWeekdaySunday
	gnTokWeekendFriday
	gnTokWeekendSaturday
	gnTokDate
	gnTokTitle
	gnTokAccDescription
	gnTokSection
	gnTokTaskTxt
	gnTokTaskData
	gnTokColon
	gnTokEof
)

func (t gnToken) name() string {
	switch t {
	case gnTokEnd:
		return "1"
	case gnTokError:
		return "INVALID"
	case gnTokOpenDirective:
		return "open_directive"
	case gnTokAccTitle:
		return "acc_title"
	case gnTokAccTitleValue:
		return "acc_title_value"
	case gnTokAccDescr:
		return "acc_descr"
	case gnTokAccDescrValue:
		return "acc_descr_value"
	case gnTokAccDescrMultilineValue:
		return "acc_descr_multiline_value"
	case gnTokNl:
		return "NL"
	case gnTokHref:
		return "href"
	case gnTokCallbackName:
		return "callbackname"
	case gnTokCallbackArgs:
		return "callbackargs"
	case gnTokClick:
		return "click"
	case gnTokGantt:
		return "gantt"
	case gnTokDateFormat:
		return "dateFormat"
	case gnTokInclusiveEndDates:
		return "inclusiveEndDates"
	case gnTokTopAxis:
		return "topAxis"
	case gnTokAxisFormat:
		return "axisFormat"
	case gnTokTickInterval:
		return "tickInterval"
	case gnTokIncludes:
		return "includes"
	case gnTokExcludes:
		return "excludes"
	case gnTokTodayMarker:
		return "todayMarker"
	case gnTokWeekdayMonday:
		return "weekday_monday"
	case gnTokWeekdayTuesday:
		return "weekday_tuesday"
	case gnTokWeekdayWednesday:
		return "weekday_wednesday"
	case gnTokWeekdayThursday:
		return "weekday_thursday"
	case gnTokWeekdayFriday:
		return "weekday_friday"
	case gnTokWeekdaySaturday:
		return "weekday_saturday"
	case gnTokWeekdaySunday:
		return "weekday_sunday"
	case gnTokWeekendFriday:
		return "weekend_friday"
	case gnTokWeekendSaturday:
		return "weekend_saturday"
	case gnTokDate:
		return "date"
	case gnTokTitle:
		return "title"
	case gnTokAccDescription:
		return "accDescription"
	case gnTokSection:
		return "section"
	case gnTokTaskTxt:
		return "taskTxt"
	case gnTokTaskData:
		return "taskData"
	case gnTokColon:
		return ":"
	case gnTokEof:
		return "EOF"
	default:
		return "INVALID"
	}
}

func (t gnToken) startsLine() bool {
	switch t {
	case gnTokEof, gnTokNl,
		gnTokWeekdayMonday, gnTokWeekdayTuesday, gnTokWeekdayWednesday,
		gnTokWeekdayThursday, gnTokWeekdayFriday, gnTokWeekdaySaturday, gnTokWeekdaySunday,
		gnTokWeekendFriday, gnTokWeekendSaturday,
		gnTokDateFormat, gnTokInclusiveEndDates, gnTokTopAxis,
		gnTokAxisFormat, gnTokTickInterval, gnTokExcludes, gnTokIncludes,
		gnTokTodayMarker, gnTokTitle, gnTokAccTitle, gnTokAccDescr,
		gnTokAccDescrMultilineValue, gnTokSection, gnTokTaskTxt, gnTokClick:
		return true
	default:
		return false
	}
}

// --- Lexer ---

type gnTokens struct {
	types  []gnToken
	texts  []string
	starts []int
}

type gnLexState uint8

const (
	gnStInitial gnLexState = iota
	gnStAccTitle
	gnStAccDescr
	gnStAccDescrMultiline
	gnStHref
	gnStCallbackName
	gnStCallbackArgs
	gnStClick
)

func gnStateAtEOF(st gnLexState) gnToken {
	switch st {
	case gnStInitial:
		return gnTokEof
	case gnStAccTitle:
		return gnTokAccTitleValue
	case gnStAccDescr:
		return gnTokAccDescrValue
	case gnStAccDescrMultiline:
		return gnTokAccDescrMultilineValue
	case gnStHref:
		return gnTokHref
	case gnStCallbackName:
		return gnTokCallbackName
	case gnStCallbackArgs:
		return gnTokCallbackArgs
	case gnStClick:
		return gnTokClick
	default:
		return gnTokEof
	}
}

func gnWordBoundary(src string, at int) bool {
	if at >= len(src) {
		return true
	}
	return !IsWord(rune(src[at]))
}

func gnSkipWS(src string, p int) int {
	for p < len(src) {
		ch, sz := utf8.DecodeRuneInString(src[p:])
		if sz == 0 || !IsSpace(ch) {
			break
		}
		p += sz
	}
	return p
}

func gnUntilByte(src string, needle byte, from int) int {
	for from < len(src) && src[from] != needle {
		from++
	}
	return from
}

func gnKeywordAt(src string, p int, word string) bool {
	end := p + len(word)
	return end <= len(src) && strings.EqualFold(src[p:end], word)
}

func gnMatchKwSepWS(src string, p int, word string, sep byte) (int, bool) {
	if !gnKeywordAt(src, p, word) {
		return 0, false
	}
	q := gnSkipWS(src, p+len(word))
	if q >= len(src) || src[q] != sep {
		return 0, false
	}
	return gnSkipWS(src, q+1), true
}

func gnMatchKwWS(src string, p int, word string, hasAfter bool, after byte) (int, bool) {
	if !gnKeywordAt(src, p, word) {
		return 0, false
	}
	start := p + len(word)
	q := gnSkipWS(src, start)
	if q == start {
		return 0, false
	}
	if !hasAfter {
		return q, true
	}
	if q < len(src) && src[q] == after {
		return q + 1, true
	}
	return 0, false
}

func gnMatchKwLine(src string, p int, word string, stopHash, stopSemi, horizOnly bool) (int, bool) {
	if !gnKeywordAt(src, p, word) {
		return 0, false
	}
	wsPos := p + len(word)
	if wsPos >= len(src) {
		return 0, false
	}
	ch, sz := utf8.DecodeRuneInString(src[wsPos:])
	if sz == 0 || !IsSpace(ch) {
		return 0, false
	}
	if horizOnly && (ch == '\r' || ch == '\n') {
		return 0, false
	}
	from := wsPos + sz
	q := from
	for q < len(src) {
		b := src[q]
		if b == '\n' || (stopHash && b == '#') || (stopSemi && b == ';') {
			break
		}
		q++
	}
	if q > from {
		return q, true
	}
	return 0, false
}

func gnMatchBareTitle(src string, p int) (int, bool) {
	if !gnKeywordAt(src, p, "title") {
		return 0, false
	}
	q := p + 5
	for q < len(src) {
		ch, sz := utf8.DecodeRuneInString(src[q:])
		if sz == 0 || ch == '\r' || ch == '\n' || !IsSpace(ch) {
			break
		}
		q += sz
	}
	if q == len(src) || src[q] == '\r' || src[q] == '\n' {
		return q, true
	}
	return 0, false
}

func gnMatchWeekday(src string, p int) (gnToken, int, bool) {
	q, ok := gnMatchKwWS(src, p, "weekday", false, 0)
	if !ok {
		return 0, 0, false
	}
	days := [7]struct {
		name string
		tok  gnToken
	}{
		{"monday", gnTokWeekdayMonday},
		{"tuesday", gnTokWeekdayTuesday},
		{"wednesday", gnTokWeekdayWednesday},
		{"thursday", gnTokWeekdayThursday},
		{"friday", gnTokWeekdayFriday},
		{"saturday", gnTokWeekdaySaturday},
		{"sunday", gnTokWeekdaySunday},
	}
	for _, d := range days {
		if gnKeywordAt(src, q, d.name) && gnWordBoundary(src, q+len(d.name)) {
			return d.tok, q + len(d.name), true
		}
	}
	return 0, 0, false
}

func gnMatchWeekend(src string, p int) (gnToken, int, bool) {
	q, ok := gnMatchKwWS(src, p, "weekend", false, 0)
	if !ok {
		return 0, 0, false
	}
	if gnKeywordAt(src, q, "friday") && gnWordBoundary(src, q+6) {
		return gnTokWeekendFriday, q + 6, true
	}
	if gnKeywordAt(src, q, "saturday") && gnWordBoundary(src, q+8) {
		return gnTokWeekendSaturday, q + 8, true
	}
	return 0, 0, false
}

func gnIsDigitByte(b byte) bool { return b >= '0' && b <= '9' }

func gnMatchISODate(src string, p int) bool {
	if p+10 > len(src) {
		return false
	}
	return gnIsDigitByte(src[p]) && gnIsDigitByte(src[p+1]) &&
		gnIsDigitByte(src[p+2]) && gnIsDigitByte(src[p+3]) &&
		src[p+4] == '-' &&
		gnIsDigitByte(src[p+5]) && gnIsDigitByte(src[p+6]) &&
		src[p+7] == '-' &&
		gnIsDigitByte(src[p+8]) && gnIsDigitByte(src[p+9]) &&
		gnWordBoundary(src, p+10)
}

func gnMatchEmptyCall(src string, p int) (int, bool) {
	if p >= len(src) || src[p] != '(' {
		return 0, false
	}
	q := gnSkipWS(src, p+1)
	if q < len(src) && src[q] == ')' {
		return q + 1, true
	}
	return 0, false
}

func gnTokenize(src string) gnTokens {
	n := len(src)
	var toks gnTokens
	state := gnStInitial
	p := 0

	emit := func(kind gnToken, s, e int) {
		toks.types = append(toks.types, kind)
		toks.texts = append(toks.texts, src[s:e])
		toks.starts = append(toks.starts, s)
		p = e
	}

	for {
		if p >= n {
			emit(gnStateAtEOF(state), n, n)
			break
		}
		b := src[p]
		switch state {
		case gnStInitial:
			if b == '%' {
				if p+1 >= n || src[p+1] != '%' {
					e := gnUntilByte(src, '\n', p+1)
					for e < n && src[e] == '\n' {
						e++
					}
					p = e
				} else if p+2 < n && src[p+2] == '{' {
					emit(gnTokOpenDirective, p, p+3)
					emit(gnTokError, p, p)
					return toks
				} else {
					p = gnUntilByte(src, '\n', p+2)
				}
				continue
			}
			if b == '\n' {
				e := p + 1
				for e < n && src[e] == '\n' {
					e++
				}
				emit(gnTokNl, p, e)
				continue
			}
			if ch, sz := utf8.DecodeRuneInString(src[p:]); sz > 0 && IsSpace(ch) {
				p = gnSkipWS(src, p+sz)
				continue
			}

			lower := b
			if lower >= 'A' && lower <= 'Z' {
				lower += 'a' - 'A'
			}
			matchedKw := false
			switch lower {
			case 'a':
				if e, ok := gnMatchKwSepWS(src, p, "acctitle", ':'); ok {
					state = gnStAccTitle
					emit(gnTokAccTitle, p, e)
					matchedKw = true
				} else if e, ok := gnMatchKwSepWS(src, p, "accdescr", ':'); ok {
					state = gnStAccDescr
					emit(gnTokAccDescr, p, e)
					matchedKw = true
				} else if e, ok := gnMatchKwSepWS(src, p, "accdescr", '{'); ok {
					state = gnStAccDescrMultiline
					p = e
					matchedKw = true
				} else if e, ok := gnMatchKwLine(src, p, "axisformat", true, true, false); ok {
					emit(gnTokAxisFormat, p, e)
					matchedKw = true
				} else if e, ok := gnMatchKwLine(src, p, "accdescription", true, true, false); ok {
					emit(gnTokAccDescription, p, e)
					matchedKw = true
				}
			case 'h':
				if e, ok := gnMatchKwWS(src, p, "href", true, '"'); ok {
					state = gnStHref
					p = e
					matchedKw = true
				}
			case 'c':
				if e, ok := gnMatchKwWS(src, p, "call", false, 0); ok {
					state = gnStCallbackName
					p = e
					matchedKw = true
				} else if e, ok := gnMatchKwWS(src, p, "click", false, 0); ok {
					state = gnStClick
					p = e
					matchedKw = true
				}
			case 't':
				if e, ok := gnMatchBareTitle(src, p); ok {
					p = e
					matchedKw = true
				} else if gnKeywordAt(src, p, "topaxis") && gnWordBoundary(src, p+7) {
					emit(gnTokTopAxis, p, p+7)
					matchedKw = true
				} else if e, ok := gnMatchKwLine(src, p, "tickinterval", true, true, false); ok {
					emit(gnTokTickInterval, p, e)
					matchedKw = true
				} else if e, ok := gnMatchKwLine(src, p, "todaymarker", false, true, false); ok {
					emit(gnTokTodayMarker, p, e)
					matchedKw = true
				} else if e, ok := gnMatchKwLine(src, p, "title", false, false, true); ok {
					emit(gnTokTitle, p, e)
					matchedKw = true
				}
			case 'w':
				if tok, e, ok := gnMatchWeekday(src, p); ok {
					emit(tok, p, e)
					matchedKw = true
				} else if tok, e, ok := gnMatchWeekend(src, p); ok {
					emit(tok, p, e)
					matchedKw = true
				}
			case 'g':
				if gnKeywordAt(src, p, "gantt") && gnWordBoundary(src, p+5) {
					emit(gnTokGantt, p, p+5)
					matchedKw = true
				}
			case 'd':
				if e, ok := gnMatchKwLine(src, p, "dateformat", true, true, false); ok {
					emit(gnTokDateFormat, p, e)
					matchedKw = true
				}
			case 'i':
				if gnKeywordAt(src, p, "inclusiveenddates") && gnWordBoundary(src, p+17) {
					emit(gnTokInclusiveEndDates, p, p+17)
					matchedKw = true
				} else if e, ok := gnMatchKwLine(src, p, "includes", true, true, false); ok {
					emit(gnTokIncludes, p, e)
					matchedKw = true
				}
			case 'e':
				if e, ok := gnMatchKwLine(src, p, "excludes", true, true, false); ok {
					emit(gnTokExcludes, p, e)
					matchedKw = true
				}
			case 's':
				if e, ok := gnMatchKwLine(src, p, "section", false, false, false); ok {
					emit(gnTokSection, p, e)
					matchedKw = true
				}
			}
			if matchedKw {
				continue
			}

			if gnIsDigitByte(b) && gnMatchISODate(src, p) {
				emit(gnTokDate, p, p+10)
			} else if b != ':' {
				_, firstLen := utf8.DecodeRuneInString(src[p:])
				if firstLen <= 0 {
					firstLen = 1
				}
				e := p + firstLen
				for e < n && src[e] != ':' && src[e] != '\n' {
					e++
				}
				emit(gnTokTaskTxt, p, e)
			} else {
				e := p + 1
				for e < n && src[e] != '#' && src[e] != '\n' && src[e] != ';' {
					e++
				}
				tok := gnTokColon
				if e > p+1 {
					tok = gnTokTaskData
				}
				emit(tok, p, e)
			}

		case gnStAccTitle, gnStAccDescr:
			tok := gnTokAccDescrValue
			if state == gnStAccTitle {
				tok = gnTokAccTitleValue
			}
			state = gnStInitial
			end := gnUntilByte(src, '\n', p)
			emit(tok, p, end)

		case gnStAccDescrMultiline:
			if b == '}' {
				state = gnStInitial
				p++
			} else {
				end := gnUntilByte(src, '}', p)
				emit(gnTokAccDescrMultilineValue, p, end)
			}

		case gnStHref:
			if b == '"' {
				state = gnStInitial
				p++
			} else {
				end := gnUntilByte(src, '"', p)
				emit(gnTokHref, p, end)
			}

		case gnStCallbackName:
			if b == '(' {
				if e, ok := gnMatchEmptyCall(src, p); ok {
					state = gnStInitial
					p = e
				} else {
					state = gnStCallbackArgs
					p++
				}
			} else {
				end := gnUntilByte(src, '(', p)
				emit(gnTokCallbackName, p, end)
			}

		case gnStCallbackArgs:
			if b == ')' {
				state = gnStInitial
				p++
			} else {
				end := gnUntilByte(src, ')', p)
				emit(gnTokCallbackArgs, p, end)
			}

		case gnStClick:
			if ch, sz := utf8.DecodeRuneInString(src[p:]); sz > 0 && IsSpace(ch) {
				state = gnStInitial
				p += sz
			} else {
				e := p
				for e < n {
					ch2, sz2 := utf8.DecodeRuneInString(src[e:])
					if sz2 == 0 || IsSpace(ch2) {
						break
					}
					e += sz2
				}
				emit(gnTokClick, p, e)
			}
		}
	}

	toks.types = append(toks.types, gnTokEnd)
	toks.texts = append(toks.texts, "")
	toks.starts = append(toks.starts, n)
	return toks
}

// --- Parser ---

const gnLineExpected = "'EOF', 'SPACE', 'NL', 'weekday_monday', 'weekday_tuesday', 'weekday_wednesday', " +
	"'weekday_thursday', 'weekday_friday', 'weekday_saturday', 'weekday_sunday', 'weekend_friday', " +
	"'weekend_saturday', 'dateFormat', 'inclusiveEndDates', 'topAxis', 'axisFormat', 'tickInterval', " +
	"'excludes', 'includes', 'todayMarker', 'title', 'acc_title', 'acc_descr', 'acc_descr_multiline_value', " +
	"'section', 'taskTxt', 'click'"

func gnStripKeywordSep(text string, prefixBytes int) string {
	if prefixBytes >= len(text) {
		return ""
	}
	rest := text[prefixBytes:]
	_, sz := utf8.DecodeRuneInString(rest)
	if sz <= 0 || sz > len(rest) {
		return ""
	}
	return rest[sz:]
}

func gnTrimLeadingWS(s string) string {
	i := 0
	for i < len(s) {
		ch, sz := utf8.DecodeRuneInString(s[i:])
		if sz == 0 || !IsSpace(ch) {
			break
		}
		i += sz
	}
	return s[i:]
}

func gnCollapseNewlineWS(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == '\n' {
			b.WriteByte('\n')
			i++
			for i < len(s) {
				ch, sz := utf8.DecodeRuneInString(s[i:])
				if sz == 0 || ch == '\n' || !IsSpace(ch) {
					break
				}
				i += sz
			}
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return strings.TrimSpace(b.String())
}

func gnParse(src string, db *gnDb, origin *SourceMap) *PeleError {
	tokens := gnTokenize(src)
	i := 0

	fail := func(at int, expected string) *PeleError {
		t := tokens.types[at]
		return SyntaxError(DiagramGantt, src, tokens.starts[at],
			fmt.Sprintf("Expecting %s, got '%s'", expected, t.name()), false, origin)
	}
	checkEnd := func(at int, also string) *PeleError {
		if !tokens.types[at].startsLine() {
			return fail(at, gnLineExpected+also)
		}
		return nil
	}

	if tokens.types[i] != gnTokGantt {
		return fail(i, "'gantt'")
	}
	i++

	for {
		t := tokens.types[i]
		text := tokens.texts[i]
		if !t.startsLine() {
			return fail(i, gnLineExpected)
		}
		i++
		switch t {
		case gnTokEof:
			if tokens.types[i] == gnTokEnd {
				return nil
			}
			if err := checkEnd(i, ""); err != nil {
				return err
			}
		case gnTokNl:
		case gnTokDateFormat:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			db.dateFormat = gnStripKeywordSep(text, 10)
		case gnTokInclusiveEndDates:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			db.inclusiveEndDates = true
		case gnTokTopAxis:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			db.topAxis = true
		case gnTokAxisFormat:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			db.axisFormat = gnStripKeywordSep(text, 10)
		case gnTokTickInterval:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := gnStripKeywordSep(text, 12)
			db.tickInterval = &v
		case gnTokExcludes:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			gnMergeTokens(&db.excludes, gnStripKeywordSep(text, 8))
		case gnTokIncludes:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			gnMergeTokens(&db.includes, gnStripKeywordSep(text, 8))
		case gnTokTodayMarker:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			db.todayMarker = gnStripKeywordSep(text, 11)
		case gnTokWeekendFriday:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			db.weekend = "friday"
		case gnTokWeekendSaturday:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			db.weekend = "saturday"
		case gnTokTitle:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := gnStripKeywordSep(text, 5)
			db.title = &v
		case gnTokAccTitle:
			if tokens.types[i] != gnTokAccTitleValue {
				return fail(i, "'acc_title_value'")
			}
			val := tokens.texts[i]
			i++
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := gnTrimLeadingWS(strings.TrimSpace(val))
			db.accTitle = &v
		case gnTokAccDescr:
			if tokens.types[i] != gnTokAccDescrValue {
				return fail(i, "'acc_descr_value'")
			}
			val := tokens.texts[i]
			i++
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := gnCollapseNewlineWS(strings.TrimSpace(val))
			db.accDescr = &v
		case gnTokAccDescrMultilineValue:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := gnCollapseNewlineWS(strings.TrimSpace(text))
			db.accDescr = &v
		case gnTokSection:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			sec := gnStripKeywordSep(text, 7)
			db.currentSection = sec
			db.sections = append(db.sections, sec)
		case gnTokTaskTxt:
			if tokens.types[i] != gnTokTaskData {
				return fail(i, "'taskData'")
			}
			data := tokens.texts[i]
			i++
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			if err := db.addTask(text, data); err != nil {
				return err
			}
		case gnTokClick:
			var cbName *string
			var cbArgs *string
			var href *string
			if tokens.types[i] == gnTokCallbackName {
				v := tokens.texts[i]
				cbName = &v
				i++
				if tokens.types[i] == gnTokCallbackArgs {
					a := tokens.texts[i]
					cbArgs = &a
					i++
				}
				if tokens.types[i] == gnTokHref {
					h := tokens.texts[i]
					href = &h
					i++
					if err := checkEnd(i, ""); err != nil {
						return err
					}
				} else {
					also := ", 'href'"
					if cbArgs == nil {
						also = ", 'callbackargs', 'href'"
					}
					if err := checkEnd(i, also); err != nil {
						return err
					}
				}
			} else if tokens.types[i] == gnTokHref {
				h := tokens.texts[i]
				href = &h
				i++
				if tokens.types[i] == gnTokCallbackName {
					v := tokens.texts[i]
					cbName = &v
					i++
					if tokens.types[i] == gnTokCallbackArgs {
						a := tokens.texts[i]
						cbArgs = &a
						i++
						if err := checkEnd(i, ""); err != nil {
							return err
						}
					} else if err := checkEnd(i, ", 'callbackargs'"); err != nil {
						return err
					}
				} else if err := checkEnd(i, ", 'callbackname'"); err != nil {
					return err
				}
			} else {
				return fail(i, "'callbackname', 'href'")
			}
			if cbName != nil {
				db.setClass(text, "clickable")
			}
			if href != nil {
				db.setLink(text, *href)
			}
		case gnTokWeekdayMonday:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := "monday"
			db.weekday = &v
		case gnTokWeekdayTuesday:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := "tuesday"
			db.weekday = &v
		case gnTokWeekdayWednesday:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := "wednesday"
			db.weekday = &v
		case gnTokWeekdayThursday:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := "thursday"
			db.weekday = &v
		case gnTokWeekdayFriday:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := "friday"
			db.weekday = &v
		case gnTokWeekdaySaturday:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := "saturday"
			db.weekday = &v
		case gnTokWeekdaySunday:
			if err := checkEnd(i, ""); err != nil {
				return err
			}
			v := "sunday"
			db.weekday = &v
		default:
			return fail(i-1, gnLineExpected)
		}
	}
}

// --- Calendar / Dates engine (100% parity with gantt/dates.rs) ---

var gnMonths = [12]string{
	"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December",
}

var gnWeekdays = [7]string{
	"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday",
}

const (
	gnSecondMs  int64 = 1_000
	gnMinuteMs  int64 = 60 * gnSecondMs
	gnHourMs    int64 = 60 * gnMinuteMs
	gnDayMs     int64 = 24 * gnHourMs
	gnWeekMs    int64 = 7 * gnDayMs
	gnMonthMs   int64 = 30 * gnDayMs
	gnYearMs    int64 = 365 * gnDayMs
	gnMaxDateMs int64 = 8_640_000_000_000_000
)

type gnDurationUnit uint8

const (
	gnDurMs gnDurationUnit = iota
	gnDurS
	gnDurM
	gnDurH
	gnDurD
	gnDurW
	gnDurMonth
	gnDurY
)

type gnDateParts struct {
	year    int64
	month   int
	day     int
	hour    int
	minute  int
	second  int
	ms      int
	weekday int // 0 = Sunday .. 6 = Saturday
}

func gnDivEuclid(a, b int64) int64 {
	q := a / b
	r := a % b
	if r < 0 {
		if b > 0 {
			q--
		} else {
			q++
		}
	}
	return q
}

func gnRemEuclid(a, b int64) int64 {
	r := a % b
	if r < 0 {
		if b > 0 {
			r += b
		} else {
			r -= b
		}
	}
	return r
}

func gnClipMs(ms int64) (int64, bool) {
	if ms >= -gnMaxDateMs && ms <= gnMaxDateMs {
		return ms, true
	}
	return 0, false
}

func gnDaysFromCivil(year, month, day int64) (int64, bool) {
	if year < -300_000 || year > 300_000 || month < -3_600_000 || month > 3_600_000 || day < -110_000_000 || day > 110_000_000 {
		return 0, false
	}
	totalMonths := year*12 + (month - 1)
	yNorm := gnDivEuclid(totalMonths, 12)
	mNorm := gnRemEuclid(totalMonths, 12) + 1
	y := yNorm
	if mNorm <= 2 {
		y--
	}
	era := gnDivEuclid(y, 400)
	yoe := y - era*400
	var adj int64 = 9
	if mNorm > 2 {
		adj = -3
	}
	doy := (153*(mNorm+adj) + 2) / 5
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146_097 + doe - 719_468 + (day - 1), true
}

func gnCivilFromDays(days int64) (int64, int, int) {
	z := days + 719_468
	era := gnDivEuclid(z, 146_097)
	doe := z - era*146_097
	yoe := (doe - doe/1460 + doe/36_524 - doe/146_096) / 365
	y := yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d := doy - (153*mp+2)/5 + 1
	m := mp - 9
	if mp < 10 {
		m = mp + 3
	}
	if m <= 2 {
		y++
	}
	return y, int(m), int(d)
}

func gnMakeDate(year, month, day, hour, minute, second, ms int64) (int64, bool) {
	days, ok := gnDaysFromCivil(year, month, day)
	if !ok || days < -105_000_000 || days > 105_000_000 {
		return 0, false
	}
	if hour < -1_000_000_000 || hour > 1_000_000_000 ||
		minute < -100_000_000_000 || minute > 100_000_000_000 {
		return 0, false
	}
	total := days*gnDayMs + hour*gnHourMs + minute*gnMinuteMs + second*gnSecondMs + ms
	return gnClipMs(total)
}

func gnMakeJSDate(year, month, day, hour, minute, second, ms int64) (int64, bool) {
	y := year
	if y >= 0 && y <= 99 {
		y += 1900
	}
	return gnMakeDate(y, month, day, hour, minute, second, ms)
}

func gnSplitDate(ms int64) gnDateParts {
	days := gnDivEuclid(ms, gnDayMs)
	rem := gnRemEuclid(ms, gnDayMs)
	year, month, day := gnCivilFromDays(days)
	hour := int(rem / gnHourMs)
	rem %= gnHourMs
	minute := int(rem / gnMinuteMs)
	rem %= gnMinuteMs
	second := int(rem / gnSecondMs)
	milli := int(rem % gnSecondMs)
	weekday := int(gnRemEuclid(days+4, 7))
	return gnDateParts{
		year: year, month: month, day: day,
		hour: hour, minute: minute, second: second, ms: milli,
		weekday: weekday,
	}
}

func gnWeekdayOf(ms int64) int {
	days := gnDivEuclid(ms, gnDayMs)
	return int(gnRemEuclid(days+4, 7))
}

func gnISOWeekday(ms int64) int64 {
	d := int64(gnWeekdayOf(ms))
	if d == 0 {
		return 7
	}
	return d
}

func gnStartOfDay(ms int64) int64 {
	return gnDivEuclid(ms, gnDayMs) * gnDayMs
}

func gnEndOfDay(ms int64) int64 {
	return gnDivEuclid(ms, gnDayMs)*gnDayMs + gnDayMs - 1
}

func gnDaysInMonth(year, month int64) int {
	d1, ok1 := gnDaysFromCivil(year, month+1, 1)
	d0, ok0 := gnDaysFromCivil(year, month, 1)
	if !ok1 || !ok0 {
		return 31
	}
	return int(d1 - d0)
}

func gnAddDays(ms int64, days int64) (int64, bool) {
	if days < -200_000_000 || days > 200_000_000 {
		return 0, false
	}
	return gnClipMs(ms + days*gnDayMs)
}

func gnSetCalendarMonth(ms, year, month int64) (int64, bool) {
	p := gnSplitDate(ms)
	totalMonths := year*12 + (month - 1)
	targetY := gnDivEuclid(totalMonths, 12)
	targetM := gnRemEuclid(totalMonths, 12) + 1
	if targetY < -300_000 || targetY > 300_000 {
		return 0, false
	}
	dim := gnDaysInMonth(targetY, targetM)
	day := p.day
	if day > dim {
		day = dim
	}
	return gnMakeDate(targetY, targetM, int64(day), int64(p.hour), int64(p.minute), int64(p.second), int64(p.ms))
}

func gnJSRound(x float64) (int64, bool) {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0, false
	}
	r := math.Floor(x + 0.5)
	if math.Abs(r) > 1e15 {
		return 0, false
	}
	return int64(r), true
}

func gnAdd(ms int64, amount float64, unit gnDurationUnit) (int64, bool) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return 0, false
	}
	switch unit {
	case gnDurMonth:
		if math.Abs(amount) > 1e8 {
			return 0, false
		}
		p := gnSplitDate(ms)
		return gnSetCalendarMonth(ms, p.year, int64(p.month)+int64(math.Trunc(amount)))
	case gnDurY:
		if math.Abs(amount) > 1e7 {
			return 0, false
		}
		p := gnSplitDate(ms)
		return gnSetCalendarMonth(ms, p.year+int64(math.Trunc(amount)), int64(p.month))
	case gnDurD:
		d, ok := gnJSRound(amount)
		if !ok {
			return 0, false
		}
		return gnAddDays(ms, d)
	case gnDurW:
		d, ok := gnJSRound(7.0 * amount)
		if !ok {
			return 0, false
		}
		return gnAddDays(ms, d)
	case gnDurH:
		delta := amount * float64(gnHourMs)
		if math.IsNaN(delta) || math.IsInf(delta, 0) || math.Abs(delta) > 2.0*float64(gnMaxDateMs) {
			return 0, false
		}
		return gnClipMs(ms + int64(math.Trunc(delta)))
	case gnDurM:
		delta := amount * float64(gnMinuteMs)
		if math.IsNaN(delta) || math.IsInf(delta, 0) || math.Abs(delta) > 2.0*float64(gnMaxDateMs) {
			return 0, false
		}
		return gnClipMs(ms + int64(math.Trunc(delta)))
	case gnDurS:
		delta := amount * float64(gnSecondMs)
		if math.IsNaN(delta) || math.IsInf(delta, 0) || math.Abs(delta) > 2.0*float64(gnMaxDateMs) {
			return 0, false
		}
		return gnClipMs(ms + int64(math.Trunc(delta)))
	case gnDurMs:
		if math.Abs(amount) > 2.0*float64(gnMaxDateMs) {
			return 0, false
		}
		return gnClipMs(ms + int64(math.Trunc(amount)))
	default:
		return 0, false
	}
}

func gnPadZero(value int64, length int) string {
	s := strconv.FormatInt(value, 10)
	if len(s) >= length {
		return s
	}
	return strings.Repeat("0", length-len(s)) + s
}

func gnOrdinal(n int) string {
	v := n % 100
	suffix := "th"
	if v >= 20 {
		switch v % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	} else {
		switch v {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(n) + suffix
}

func gnWeekThursday(ms int64) (int64, bool) {
	return gnAddDays(ms, 4-gnISOWeekday(ms))
}

func gnISOWeek(ms int64) int64 {
	thursday, ok := gnWeekThursday(ms)
	if !ok {
		return 1
	}
	thParts := gnSplitDate(thursday)
	jan1, ok := gnMakeDate(thParts.year, 1, 1, 0, 0, 0, 0)
	if !ok {
		return 1
	}
	wd := gnISOWeekday(jan1)
	extra := int64(0)
	if wd > 4 {
		extra = 7
	}
	first, ok := gnAddDays(jan1, 4-wd+extra)
	if !ok {
		return 1
	}
	weeks := float64(thursday-first) / float64(gnWeekMs)
	var whole int64
	if weeks < 0 {
		whole = int64(math.Ceil(weeks))
	} else {
		whole = int64(math.Floor(weeks))
	}
	return whole + 1
}

func gnISODate(ms int64) string {
	p := gnSplitDate(ms)
	var y string
	if p.year >= 1000 && p.year <= 9999 {
		y = strconv.FormatInt(p.year, 10)
	} else {
		y = gnPadZero(p.year, 4)
	}
	return fmt.Sprintf("%s-%02d-%02d", y, p.month, p.day)
}

const gnDefaultDateFormat = "YYYY-MM-DDTHH:mm:ssZ"

func gnFormatDate(ms *int64, template string) (string, bool) {
	if ms == nil {
		return "Invalid Date", true
	}
	val := *ms
	tpl := template
	if tpl == "" {
		tpl = gnDefaultDateFormat
	}
	if tpl == "YYYY-MM-DD" {
		return gnISODate(val), true
	}
	p := gnSplitDate(val)

	// Pass 1: advanced tokens
	var adv strings.Builder
	adv.Grow(len(tpl) + 16)
	i := 0
	for i < len(tpl) {
		rest := tpl[i:]
		if tpl[i] == '[' {
			if rel := strings.IndexByte(rest[1:], ']'); rel > 0 {
				adv.WriteString(rest[:rel+2])
				i += rel + 2
				continue
			}
		}
		if strings.HasPrefix(rest, "gggg") || strings.HasPrefix(rest, "zzz") {
			return "", false
		}
		switch {
		case strings.HasPrefix(rest, "GGGG"):
			y := p.year
			if th, ok := gnWeekThursday(val); ok {
				y = gnSplitDate(th).year
			}
			adv.WriteString(strconv.FormatInt(y, 10))
			i += 4
		case strings.HasPrefix(rest, "wo") || strings.HasPrefix(rest, "ww"):
			return "", false
		case strings.HasPrefix(rest, "WW"):
			adv.WriteString(gnPadZero(gnISOWeek(val), 2))
			i += 2
		case strings.HasPrefix(rest, "Do"):
			adv.WriteByte('[')
			adv.WriteString(gnOrdinal(p.day))
			adv.WriteByte(']')
			i += 2
		case strings.HasPrefix(rest, "kk"):
			h := p.hour
			if h == 0 {
				h = 24
			}
			adv.WriteString(gnPadZero(int64(h), 2))
			i += 2
		case tpl[i] == 'Q':
			adv.WriteString(strconv.Itoa((p.month-1)/3 + 1))
			i++
		case tpl[i] == 'W':
			adv.WriteString(strconv.FormatInt(gnISOWeek(val), 10))
			i++
		case tpl[i] == 'k':
			h := p.hour
			if h == 0 {
				h = 24
			}
			adv.WriteString(strconv.Itoa(h))
			i++
		case tpl[i] == 'X':
			adv.WriteString(strconv.FormatInt(gnDivEuclid(val, 1000), 10))
			i++
		case tpl[i] == 'x':
			adv.WriteString(strconv.FormatInt(val, 10))
			i++
		case tpl[i] == 'w' || tpl[i] == 'z':
			return "", false
		default:
			ch, sz := utf8.DecodeRuneInString(rest)
			if sz == 0 {
				i = len(tpl)
			} else {
				adv.WriteRune(ch)
				i += sz
			}
		}
	}

	// Pass 2: core format tokens
	advStr := adv.String()
	var out strings.Builder
	out.Grow(len(advStr) + 16)
	j := 0
	for j < len(advStr) {
		rest := advStr[j:]
		if advStr[j] == '[' {
			if rel := strings.IndexByte(rest[1:], ']'); rel > 0 {
				out.WriteString(rest[1 : 1+rel])
				j += rel + 2
				continue
			}
		}
		switch {
		case strings.HasPrefix(rest, "YYYY"):
			out.WriteString(gnPadZero(p.year, 4))
			j += 4
		case strings.HasPrefix(rest, "YY"):
			s := strconv.FormatInt(p.year, 10)
			if len(s) > 2 {
				s = s[len(s)-2:]
			}
			out.WriteString(s)
			j += 2
		case strings.HasPrefix(rest, "MMMM"):
			out.WriteString(gnMonths[p.month-1])
			j += 4
		case strings.HasPrefix(rest, "MMM"):
			out.WriteString(gnMonths[p.month-1][:3])
			j += 3
		case strings.HasPrefix(rest, "MM"):
			out.WriteString(gnPadZero(int64(p.month), 2))
			j += 2
		case advStr[j] == 'M':
			out.WriteString(strconv.Itoa(p.month))
			j++
		case strings.HasPrefix(rest, "DD"):
			out.WriteString(gnPadZero(int64(p.day), 2))
			j += 2
		case advStr[j] == 'D':
			out.WriteString(strconv.Itoa(p.day))
			j++
		case strings.HasPrefix(rest, "dddd"):
			out.WriteString(gnWeekdays[p.weekday])
			j += 4
		case strings.HasPrefix(rest, "ddd"):
			out.WriteString(gnWeekdays[p.weekday][:3])
			j += 3
		case strings.HasPrefix(rest, "dd"):
			out.WriteString(gnWeekdays[p.weekday][:2])
			j += 2
		case advStr[j] == 'd':
			out.WriteString(strconv.Itoa(p.weekday))
			j++
		case strings.HasPrefix(rest, "HH"):
			out.WriteString(gnPadZero(int64(p.hour), 2))
			j += 2
		case advStr[j] == 'H':
			out.WriteString(strconv.Itoa(p.hour))
			j++
		case strings.HasPrefix(rest, "hh"):
			h12 := p.hour % 12
			if h12 == 0 {
				h12 = 12
			}
			out.WriteString(gnPadZero(int64(h12), 2))
			j += 2
		case advStr[j] == 'h':
			h12 := p.hour % 12
			if h12 == 0 {
				h12 = 12
			}
			out.WriteString(strconv.Itoa(h12))
			j++
		case advStr[j] == 'a':
			if p.hour < 12 {
				out.WriteString("am")
			} else {
				out.WriteString("pm")
			}
			j++
		case advStr[j] == 'A':
			if p.hour < 12 {
				out.WriteString("AM")
			} else {
				out.WriteString("PM")
			}
			j++
		case strings.HasPrefix(rest, "mm"):
			out.WriteString(gnPadZero(int64(p.minute), 2))
			j += 2
		case advStr[j] == 'm':
			out.WriteString(strconv.Itoa(p.minute))
			j++
		case strings.HasPrefix(rest, "ss"):
			out.WriteString(gnPadZero(int64(p.second), 2))
			j += 2
		case advStr[j] == 's':
			out.WriteString(strconv.Itoa(p.second))
			j++
		case strings.HasPrefix(rest, "SSS"):
			out.WriteString(gnPadZero(int64(p.ms), 3))
			j += 3
		case strings.HasPrefix(rest, "ZZ"):
			out.WriteString("+0000")
			j += 2
		case advStr[j] == 'Z':
			out.WriteString("+00:00")
			j++
		default:
			ch, sz := utf8.DecodeRuneInString(rest)
			if sz == 0 {
				j = len(advStr)
			} else {
				out.WriteRune(ch)
				j += sz
			}
		}
	}
	return out.String(), true
}

// --- Strict dayjs-compatible date parser ---

type gnFields struct {
	year         *int64
	month        *int64
	day          *int64
	dayGiven     bool
	hours        *int64
	minutes      *int64
	seconds      *int64
	milliseconds *int64
	week         *int64
	offset       *int64
	afternoon    *bool
}

type gnReaderKind uint8

const (
	gnRdAmpUpper gnReaderKind = iota
	gnRdAmpLower
	gnRdQuarter
	gnRdMs1
	gnRdMs2
	gnRdMs3
	gnRdSec
	gnRdMin
	gnRdHour
	gnRdDay12
	gnRdDay2
	gnRdDayOrd
	gnRdWeek12
	gnRdWeek2
	gnRdMonth12
	gnRdMonth2
	gnRdMonthShort
	gnRdMonthFull
	gnRdYearSigned
	gnRdYear2
	gnRdYear4
	gnRdOffset
)

type gnStep struct {
	isLiteral bool
	litChars  int
	reader    gnReaderKind
}

func gnCompileTemplate(template string) ([]gnStep, bool) {
	// Reject localized tokens L / l outside [...]
	i := 0
	for i < len(template) {
		if template[i] == '[' {
			if rel := strings.IndexByte(template[i+1:], ']'); rel > 0 {
				i += rel + 2
				continue
			}
		}
		if template[i] == 'L' || template[i] == 'l' {
			return nil, false
		}
		i++
	}

	var steps []gnStep
	p := 0
	for p < len(template) {
		rest := template[p:]
		if template[p] == '[' {
			if closeIdx := strings.IndexByte(rest[1:], ']'); closeIdx >= 0 && !strings.ContainsRune(rest[1:1+closeIdx], '[') {
				innerLen := utf8.RuneCountInString(rest[1 : 1+closeIdx])
				steps = append(steps, gnStep{isLiteral: true, litChars: innerLen})
				p += closeIdx + 2
				continue
			}
		}
		sepEnd := p
		sepChars := 0
		for sepEnd < len(template) {
			ch, sz := utf8.DecodeRuneInString(template[sepEnd:])
			if sz == 0 {
				break
			}
			if ch == '-' || ch == '_' || ch == ':' || ch == '/' || ch == '.' || ch == ',' || ch == '(' || ch == ')' || IsSpace(ch) {
				sepEnd += sz
				sepChars++
			} else {
				break
			}
		}
		if sepChars > 0 {
			steps = append(steps, gnStep{isLiteral: true, litChars: sepChars})
			p = sepEnd
			continue
		}

		tokLen := 0
		var st gnStep
		switch {
		case strings.HasPrefix(rest, "YYYY"):
			tokLen, st = 4, gnStep{reader: gnRdYear4}
		case strings.HasPrefix(rest, "YY"):
			tokLen, st = 2, gnStep{reader: gnRdYear2}
		case template[p] == 'Y':
			tokLen, st = 1, gnStep{reader: gnRdYearSigned}
		case strings.HasPrefix(rest, "MMMM"):
			tokLen, st = 4, gnStep{reader: gnRdMonthFull}
		case strings.HasPrefix(rest, "MMM"):
			tokLen, st = 3, gnStep{reader: gnRdMonthShort}
		case strings.HasPrefix(rest, "MM"):
			tokLen, st = 2, gnStep{reader: gnRdMonth2}
		case template[p] == 'M':
			tokLen, st = 1, gnStep{reader: gnRdMonth12}
		case strings.HasPrefix(rest, "Do"):
			tokLen, st = 2, gnStep{reader: gnRdDayOrd}
		case strings.HasPrefix(rest, "DD"):
			tokLen, st = 2, gnStep{reader: gnRdDay2}
		case template[p] == 'D':
			tokLen, st = 1, gnStep{reader: gnRdDay12}
		case strings.HasPrefix(rest, "HH") || strings.HasPrefix(rest, "hh"):
			tokLen, st = 2, gnStep{reader: gnRdHour}
		case template[p] == 'H' || template[p] == 'h':
			tokLen, st = 1, gnStep{reader: gnRdHour}
		case strings.HasPrefix(rest, "mm"):
			tokLen, st = 2, gnStep{reader: gnRdMin}
		case template[p] == 'm':
			tokLen, st = 1, gnStep{reader: gnRdMin}
		case strings.HasPrefix(rest, "ss"):
			tokLen, st = 2, gnStep{reader: gnRdSec}
		case template[p] == 's':
			tokLen, st = 1, gnStep{reader: gnRdSec}
		case strings.HasPrefix(rest, "SSS"):
			tokLen, st = 3, gnStep{reader: gnRdMs3}
		case strings.HasPrefix(rest, "SS"):
			tokLen, st = 2, gnStep{reader: gnRdMs2}
		case template[p] == 'S':
			tokLen, st = 1, gnStep{reader: gnRdMs1}
		case strings.HasPrefix(rest, "ww"):
			tokLen, st = 2, gnStep{reader: gnRdWeek2}
		case template[p] == 'w':
			tokLen, st = 1, gnStep{reader: gnRdWeek12}
		case strings.HasPrefix(rest, "ZZ"):
			tokLen, st = 2, gnStep{reader: gnRdOffset}
		case template[p] == 'Z':
			tokLen, st = 1, gnStep{reader: gnRdOffset}
		case template[p] == 'A':
			tokLen, st = 1, gnStep{reader: gnRdAmpUpper}
		case template[p] == 'a':
			tokLen, st = 1, gnStep{reader: gnRdAmpLower}
		case template[p] == 'Q':
			tokLen, st = 1, gnStep{reader: gnRdQuarter}
		case template[p] == 'z':
			tokLen, st = 1, gnStep{isLiteral: true, litChars: 1}
		default:
			_, sz := utf8.DecodeRuneInString(rest)
			if sz == 0 {
				p = len(template)
			} else {
				p += sz
			}
			continue
		}
		steps = append(steps, st)
		p += tokLen
	}
	if len(steps) == 0 {
		return nil, false
	}
	return steps, true
}

func gnFindDigits(s string, minLen, maxLen int) (string, bool) {
	i := 0
	for i < len(s) {
		if gnIsDigitByte(s[i]) {
			start := i
			for i < len(s) && gnIsDigitByte(s[i]) && i-start < maxLen {
				i++
			}
			if i-start >= minLen {
				return s[start:i], true
			}
		} else {
			i++
		}
	}
	return "", false
}

func gnFindSignedDigits(s string) (string, bool) {
	i := 0
	for i < len(s) {
		start := i
		if (s[i] == '+' || s[i] == '-') && i+1 < len(s) && gnIsDigitByte(s[i+1]) {
			i++
		}
		if gnIsDigitByte(s[i]) {
			for i < len(s) && gnIsDigitByte(s[i]) {
				i++
			}
			return s[start:i], true
		}
		i++
	}
	return "", false
}

func gnIsWordBodyChar(ch rune) bool {
	if ch == '-' || ch == '_' || ch == ':' || ch == '/' || ch == ',' || ch == '(' || ch == ')' {
		return false
	}
	if IsSpace(ch) || (ch >= '0' && ch <= '9') {
		return false
	}
	return true
}

func gnFindWord(s string) (string, bool) {
	i := 0
	for i < len(s) {
		start := i
		for i < len(s) && gnIsDigitByte(s[i]) {
			i++
		}
		bodyStart := i
		for i < len(s) {
			ch, sz := utf8.DecodeRuneInString(s[i:])
			if sz == 0 || !gnIsWordBodyChar(ch) {
				break
			}
			i += sz
		}
		if i > bodyStart {
			return s[start:i], true
		}
		if i == start {
			_, sz := utf8.DecodeRuneInString(s[i:])
			if sz == 0 {
				break
			}
			i += sz
		}
	}
	return "", false
}

func gnFindOffset(s string) (string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == 'Z' {
			return s[i : i+1], true
		}
		if (s[i] == '+' || s[i] == '-') && i+2 < len(s) && gnIsDigitByte(s[i+1]) && gnIsDigitByte(s[i+2]) {
			end := i + 3
			if end < len(s) && s[end] == ':' {
				end++
			}
			if end+1 < len(s) && gnIsDigitByte(s[end]) && gnIsDigitByte(s[end+1]) {
				end += 2
			}
			return s[i:end], true
		}
	}
	return "", false
}

func gnInt64Ptr(v int64) *int64 { return &v }
func gnBoolPtr(v bool) *bool    { return &v }

func gnApplyReader(kind gnReaderKind, slice string, f *gnFields) (string, bool) {
	switch kind {
	case gnRdAmpUpper:
		m, ok := gnFindWord(slice)
		if !ok {
			return "", false
		}
		f.afternoon = gnBoolPtr(m == "PM")
		return m, true
	case gnRdAmpLower:
		m, ok := gnFindWord(slice)
		if !ok {
			return "", false
		}
		f.afternoon = gnBoolPtr(m == "pm")
		return m, true
	case gnRdQuarter:
		m, ok := gnFindDigits(slice, 1, 1)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.month = gnInt64Ptr((n-1)*3 + 1)
		return m, true
	case gnRdMs1:
		m, ok := gnFindDigits(slice, 1, 1)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.milliseconds = gnInt64Ptr(n * 100)
		return m, true
	case gnRdMs2:
		m, ok := gnFindDigits(slice, 2, 2)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.milliseconds = gnInt64Ptr(n * 10)
		return m, true
	case gnRdMs3:
		m, ok := gnFindDigits(slice, 3, 3)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.milliseconds = gnInt64Ptr(n)
		return m, true
	case gnRdSec:
		m, ok := gnFindDigits(slice, 1, 2)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.seconds = gnInt64Ptr(n)
		return m, true
	case gnRdMin:
		m, ok := gnFindDigits(slice, 1, 2)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.minutes = gnInt64Ptr(n)
		return m, true
	case gnRdHour:
		m, ok := gnFindDigits(slice, 1, 2)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.hours = gnInt64Ptr(n)
		return m, true
	case gnRdDay12:
		m, ok := gnFindDigits(slice, 1, 2)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.day = gnInt64Ptr(n)
		return m, true
	case gnRdDay2:
		m, ok := gnFindDigits(slice, 2, 2)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.day = gnInt64Ptr(n)
		return m, true
	case gnRdDayOrd:
		m, ok := gnFindWord(slice)
		if !ok {
			return "", false
		}
		digits, ok := gnFindDigits(m, 1, len(m))
		if !ok {
			return "", false
		}
		d, err := strconv.ParseInt(digits, 10, 64)
		if err != nil {
			return "", false
		}
		for cand := 1; cand <= 31; cand++ {
			if gnOrdinal(cand) == m {
				d = int64(cand)
				break
			}
		}
		f.day = gnInt64Ptr(d)
		f.dayGiven = true
		return m, true
	case gnRdWeek12:
		m, ok := gnFindDigits(slice, 1, 2)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.week = gnInt64Ptr(n)
		return m, true
	case gnRdWeek2:
		m, ok := gnFindDigits(slice, 2, 2)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.week = gnInt64Ptr(n)
		return m, true
	case gnRdMonth12:
		m, ok := gnFindDigits(slice, 1, 2)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.month = gnInt64Ptr(n)
		return m, true
	case gnRdMonth2:
		m, ok := gnFindDigits(slice, 2, 2)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.month = gnInt64Ptr(n)
		return m, true
	case gnRdMonthShort:
		m, ok := gnFindWord(slice)
		if !ok {
			return "", false
		}
		for idx, name := range gnMonths {
			if name[:3] == m {
				f.month = gnInt64Ptr(int64(idx + 1))
				return m, true
			}
		}
		return "", false
	case gnRdMonthFull:
		m, ok := gnFindWord(slice)
		if !ok {
			return "", false
		}
		for idx, name := range gnMonths {
			if name == m {
				f.month = gnInt64Ptr(int64(idx + 1))
				return m, true
			}
		}
		return "", false
	case gnRdYearSigned:
		m, ok := gnFindSignedDigits(slice)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.year = gnInt64Ptr(n)
		return m, true
	case gnRdYear2:
		m, ok := gnFindDigits(slice, 2, 2)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		if n > 68 {
			n += 1900
		} else {
			n += 2000
		}
		f.year = gnInt64Ptr(n)
		return m, true
	case gnRdYear4:
		m, ok := gnFindDigits(slice, 4, 4)
		if !ok {
			return "", false
		}
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil {
			return "", false
		}
		f.year = gnInt64Ptr(n)
		return m, true
	case gnRdOffset:
		m, ok := gnFindOffset(slice)
		if !ok {
			return "", false
		}
		if m == "Z" {
			f.offset = gnInt64Ptr(0)
			return m, true
		}
		sign := m[0]
		var digits strings.Builder
		for i := 1; i < len(m); i++ {
			if gnIsDigitByte(m[i]) {
				digits.WriteByte(m[i])
			}
		}
		ds := digits.String()
		if len(ds) < 2 {
			return "", false
		}
		hh, err := strconv.ParseInt(ds[0:2], 10, 64)
		if err != nil {
			return "", false
		}
		var mm int64
		if len(ds) >= 4 {
			if v, err2 := strconv.ParseInt(ds[2:4], 10, 64); err2 == nil {
				mm = v
			}
		}
		total := hh*60 + mm
		if total == 0 {
			f.offset = gnInt64Ptr(0)
		} else if sign == '+' {
			f.offset = gnInt64Ptr(-total)
		} else {
			f.offset = gnInt64Ptr(total)
		}
		return m, true
	default:
		return "", false
	}
}

func gnCharSliceFrom(s string, charStart int) string {
	idx := 0
	for pos := range s {
		if idx == charStart {
			return s[pos:]
		}
		idx++
	}
	return ""
}

func gnParseJSNumber(s string) float64 {
	trimmed := strings.TrimFunc(s, IsSpace)
	if trimmed == "" {
		return 0
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

func gnLooseParse(input, template string, nowMs int64) (int64, bool) {
	if template == "x" || template == "X" {
		trimmed := strings.TrimFunc(input, IsSpace)
		if trimmed == "" {
			return 0, true
		}
		n := gnParseJSNumber(trimmed)
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		mult := 1.0
		if template == "X" {
			mult = 1000.0
		}
		ms := n * mult
		if math.Abs(ms) > float64(gnMaxDateMs) {
			return 0, false
		}
		return gnClipMs(int64(math.Trunc(ms)))
	}

	steps, ok := gnCompileTemplate(template)
	if !ok {
		return 0, false
	}
	var f gnFields
	rest := input
	startChars := 0
	for _, st := range steps {
		if st.isLiteral {
			startChars += st.litChars
			continue
		}
		slice := gnCharSliceFrom(rest, startChars)
		matched, ok := gnApplyReader(st.reader, slice, &f)
		if !ok {
			return 0, false
		}
		if at := strings.Index(rest, matched); at >= 0 {
			rest = rest[:at] + rest[at+len(matched):]
		}
	}

	if f.afternoon != nil && f.hours != nil {
		h := *f.hours
		if *f.afternoon {
			if h < 12 {
				h += 12
				f.hours = &h
			}
		} else if h == 12 {
			h = 0
			f.hours = &h
		}
	}

	now := gnSplitDate(nowMs)
	hasYear := f.year != nil && *f.year != 0
	hasMonth := f.month != nil && *f.month != 0
	hasDay := f.dayGiven || (f.day != nil && *f.day != 0)

	var day int64
	if hasDay {
		if f.day != nil {
			day = *f.day
		}
	} else if !hasYear && !hasMonth {
		day = int64(now.day)
	} else {
		day = 1
	}

	year := now.year
	if hasYear && f.year != nil {
		year = *f.year
	}

	var month int64
	if hasYear && !hasMonth {
		month = 1
	} else if f.month != nil && *f.month > 0 {
		month = *f.month
	} else {
		month = int64(now.month)
	}

	var hours, minutes, seconds, ms int64
	if f.hours != nil {
		hours = *f.hours
	}
	if f.minutes != nil {
		minutes = *f.minutes
	}
	if f.seconds != nil {
		seconds = *f.seconds
	}
	if f.milliseconds != nil {
		ms = *f.milliseconds
	}
	if f.offset != nil {
		return gnMakeJSDate(year, month, day, hours, minutes, seconds, ms+(*f.offset)*60_000)
	}
	if f.week != nil && *f.week != 0 {
		return 0, false
	}
	return gnMakeJSDate(year, month, day, hours, minutes, seconds, ms)
}

func gnParseStrict(input, template string, nowMs int64) (int64, bool) {
	date, ok := gnLooseParse(input, template, nowMs)
	if !ok {
		return 0, false
	}
	formatted, ok := gnFormatDate(&date, template)
	if ok && formatted == input {
		return date, true
	}
	return 0, false
}

func gnParseTimeAndTZ(raw string) (hour, min, sec, ms, tzMin int64, ok bool) {
	timeStr := raw
	if strings.HasSuffix(raw, "Z") || strings.HasSuffix(raw, "z") {
		timeStr = raw[:len(raw)-1]
		tzMin = 0
	} else if pos := strings.LastIndexAny(raw, "+-"); pos > 0 {
		tz := raw[pos:]
		sign := int64(1)
		if tz[0] == '+' {
			sign = -1
		}
		var digits strings.Builder
		for i := 1; i < len(tz); i++ {
			if gnIsDigitByte(tz[i]) {
				digits.WriteByte(tz[i])
			}
		}
		ds := digits.String()
		if len(ds) != 4 {
			return 0, 0, 0, 0, 0, false
		}
		hh, err1 := strconv.ParseInt(ds[0:2], 10, 64)
		mm, err2 := strconv.ParseInt(ds[2:4], 10, 64)
		if err1 != nil || err2 != nil {
			return 0, 0, 0, 0, 0, false
		}
		timeStr = raw[:pos]
		tzMin = sign * (hh*60 + mm)
	}
	tparts := strings.Split(timeStr, ":")
	if len(tparts) < 2 || len(tparts) > 3 {
		return 0, 0, 0, 0, 0, false
	}
	var err error
	hour, err = strconv.ParseInt(tparts[0], 10, 64)
	if err != nil {
		return 0, 0, 0, 0, 0, false
	}
	min, err = strconv.ParseInt(tparts[1], 10, 64)
	if err != nil {
		return 0, 0, 0, 0, 0, false
	}
	if len(tparts) == 3 {
		if secS, fracS, hasDot := strings.Cut(tparts[2], "."); hasDot {
			sec, err = strconv.ParseInt(secS, 10, 64)
			if err != nil {
				return 0, 0, 0, 0, 0, false
			}
			padded := fracS + "000"
			ms, err = strconv.ParseInt(padded[:3], 10, 64)
			if err != nil {
				return 0, 0, 0, 0, 0, false
			}
		} else {
			sec, err = strconv.ParseInt(tparts[2], 10, 64)
			if err != nil {
				return 0, 0, 0, 0, 0, false
			}
		}
	}
	if hour < 0 || hour > 24 || min < 0 || min > 59 || sec < 0 || sec > 59 {
		return 0, 0, 0, 0, 0, false
	}
	return hour, min, sec, ms, tzMin, true
}

func gnAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !gnIsDigitByte(s[i]) {
			return false
		}
	}
	return true
}

func gnParseISOLike(s string) (int64, bool) {
	datePart := s
	timePart := ""
	hasTime := false
	if idx := strings.IndexAny(s, "Tt "); idx >= 0 {
		datePart = s[:idx]
		timePart = strings.TrimSpace(s[idx+1:])
		hasTime = true
	}
	parts := strings.Split(datePart, "-")
	if len(parts) == 0 || len(parts) > 3 {
		return 0, false
	}
	if len(parts) == 1 {
		if len(parts[0]) != 4 || !gnAllDigits(parts[0]) {
			return 0, false
		}
		y, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return 0, false
		}
		return gnMakeDate(y, 1, 1, 0, 0, 0, 0)
	}
	if len(parts[0]) < 4 || !gnAllDigits(parts[0]) {
		return 0, false
	}
	y, err1 := strconv.ParseInt(parts[0], 10, 64)
	m, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || m < 1 || m > 12 {
		return 0, false
	}
	var d int64 = 1
	if len(parts) == 3 {
		dv, err3 := strconv.ParseInt(parts[2], 10, 64)
		if err3 != nil {
			return 0, false
		}
		dim := int64(gnDaysInMonth(y, m))
		if dv < 1 || dv > dim {
			return 0, false
		}
		d = dv
	}
	var hour, min, sec, ms, tz int64
	if hasTime {
		var ok bool
		hour, min, sec, ms, tz, ok = gnParseTimeAndTZ(timePart)
		if !ok {
			return 0, false
		}
	}
	return gnMakeDate(y, m, d, hour, min, sec, ms+tz*60_000)
}

func gnParseSlashDate(s string) (int64, bool) {
	datePart := s
	timePart := ""
	hasTime := false
	if idx := strings.IndexByte(s, ' '); idx >= 0 {
		datePart = s[:idx]
		timePart = strings.TrimSpace(s[idx+1:])
		hasTime = true
	}
	parts := strings.Split(datePart, "/")
	if len(parts) != 3 {
		return 0, false
	}
	a, err1 := strconv.ParseInt(parts[0], 10, 64)
	b, err2 := strconv.ParseInt(parts[1], 10, 64)
	c, err3 := strconv.ParseInt(parts[2], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, false
	}
	var y, m, d int64
	if len(parts[0]) == 4 {
		y, m, d = a, b, c
	} else {
		y, m, d = c, a, b
	}
	if m < 1 || m > 12 || d < 1 || d > int64(gnDaysInMonth(y, m)) {
		return 0, false
	}
	var hour, min, sec, ms, tz int64
	if hasTime {
		var ok bool
		hour, min, sec, ms, tz, ok = gnParseTimeAndTZ(timePart)
		if !ok {
			return 0, false
		}
	}
	return gnMakeDate(y, m, d, hour, min, sec, ms+tz*60_000)
}

func gnParseMonthWord(w string) (int64, bool) {
	lower := strings.ToLower(w)
	for i, m := range gnMonths {
		ml := strings.ToLower(m)
		if lower == ml || (len(lower) == 3 && strings.HasPrefix(ml, lower)) {
			return int64(i + 1), true
		}
	}
	return 0, false
}

func gnParseEnglishDate(s string) (int64, bool) {
	clean := strings.ReplaceAll(s, ",", " ")
	tokens := strings.Fields(clean)
	if len(tokens) < 3 {
		return 0, false
	}
	start := 0
	firstLow := strings.ToLower(tokens[0])
	for _, w := range gnWeekdays {
		wl := strings.ToLower(w)
		if firstLow == wl || (len(firstLow) == 3 && strings.HasPrefix(wl, firstLow)) {
			start = 1
			break
		}
	}
	if len(tokens)-start < 3 {
		return 0, false
	}
	var m, d, y int64
	next := start + 3
	if month, ok := gnParseMonthWord(tokens[start]); ok {
		day, err1 := strconv.ParseInt(tokens[start+1], 10, 64)
		year, err2 := strconv.ParseInt(tokens[start+2], 10, 64)
		if err1 != nil || err2 != nil {
			return 0, false
		}
		m, d, y = month, day, year
	} else if month, ok := gnParseMonthWord(tokens[start+1]); ok {
		day, err1 := strconv.ParseInt(tokens[start], 10, 64)
		year, err2 := strconv.ParseInt(tokens[start+2], 10, 64)
		if err1 != nil || err2 != nil {
			return 0, false
		}
		m, d, y = month, day, year
	} else {
		return 0, false
	}
	if d < 1 || d > int64(gnDaysInMonth(y, m)) {
		return 0, false
	}
	var hour, min, sec, ms, tz int64
	if next < len(tokens) && strings.ContainsRune(tokens[next], ':') {
		var ok bool
		hour, min, sec, ms, tz, ok = gnParseTimeAndTZ(tokens[next])
		if !ok {
			return 0, false
		}
	}
	return gnMakeDate(y, m, d, hour, min, sec, ms+tz*60_000)
}

func gnParseJSDateFallback(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if ms, ok := gnParseISOLike(s); ok {
		p := gnSplitDate(ms)
		if p.year >= -10_000 && p.year <= 10_000 {
			return ms, true
		}
		return 0, false
	}
	if strings.ContainsRune(s, '/') {
		if ms, ok := gnParseSlashDate(s); ok {
			p := gnSplitDate(ms)
			if p.year >= -10_000 && p.year <= 10_000 {
				return ms, true
			}
			return 0, false
		}
	}
	if ms, ok := gnParseEnglishDate(s); ok {
		p := gnSplitDate(ms)
		if p.year >= -10_000 && p.year <= 10_000 {
			return ms, true
		}
	}
	return 0, false
}

// --- Gantt DB & Scheduler ---

const (
	gnWorkLimit  = 400_000_000
	gnDayStep    = 400
	gnDatedStep  = 200
	gnFormatStep = 400
)

func gnClock(nowMs *int64) int64 {
	if nowMs != nil {
		if ms, ok := gnClipMs(*nowMs); ok {
			return ms
		}
	}
	return time.Now().UnixMilli()
}

func gnParseDuration(raw string) (float64, gnDurationUnit, bool) {
	s := strings.TrimSpace(raw)
	if len(s) == 0 || !gnIsDigitByte(s[0]) {
		return 0, 0, false
	}
	i := 0
	for i < len(s) && gnIsDigitByte(s[i]) {
		i++
	}
	if i < len(s) && s[i] == '.' {
		i++
		frac := i
		for i < len(s) && gnIsDigitByte(s[i]) {
			i++
		}
		if i == frac {
			return 0, 0, false
		}
	}
	val, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0, 0, false
	}
	var unit gnDurationUnit
	switch s[i:] {
	case "ms":
		unit = gnDurMs
	case "s":
		unit = gnDurS
	case "m":
		unit = gnDurM
	case "h":
		unit = gnDurH
	case "d":
		unit = gnDurD
	case "w":
		unit = gnDurW
	case "M":
		unit = gnDurMonth
	case "y":
		unit = gnDurY
	default:
		return 0, 0, false
	}
	return val, unit, true
}

func gnIsNumericFormat(fmtStr string) bool {
	for i := 0; i < len(fmtStr); i++ {
		switch fmtStr[i] {
		case 'Y', 'M', 'D', 'H', 'h', 'm', 's', 'S', 'Z', 'X', 'x', '-', '/', '.', ':', ',', ' ', 'T':
		default:
			return false
		}
	}
	return true
}

func gnIsDayName(tok string) bool {
	switch tok {
	case "sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday":
		return true
	default:
		return false
	}
}

func gnMergeTokens(existing *[]string, txt string) {
	seen := make(map[string]struct{}, len(*existing))
	for _, s := range *existing {
		seen[s] = struct{}{}
	}
	low := strings.ToLower(txt)
	pieces := strings.FieldsFunc(low, func(r rune) bool {
		return IsSpace(r) || r == ','
	})
	for _, piece := range pieces {
		if piece == "" {
			continue
		}
		if _, dup := seen[piece]; !dup {
			seen[piece] = struct{}{}
			*existing = append(*existing, piece)
		}
	}
}

func gnExtractRefList(strVal, kw string) (string, bool) {
	if !strings.HasPrefix(strVal, kw) {
		return "", false
	}
	rest := strVal[len(kw):]
	trimmed := gnTrimLeadingWS(rest)
	if len(trimmed) == len(rest) {
		return "", false
	}
	end := 0
	for end < len(trimmed) && (IsWord(rune(trimmed[end])) || trimmed[end] == '-' || trimmed[end] == ' ') {
		end++
	}
	if end > 0 {
		return trimmed[:end], true
	}
	return "", false
}

func gnNewDb() *gnDb {
	return &gnDb{
		weekend: "saturday",
		links:   make(map[string]string),
		byID:    make(map[string]int),
	}
}

func (db *gnDb) addTask(descr, dataStr string) *PeleError {
	stripped := strings.TrimPrefix(dataStr, ":")
	data := strings.Split(stripped, ",")
	var active, done, crit, milestone, vert bool
	for len(data) > 0 {
		switch strings.TrimSpace(data[0]) {
		case "active":
			active = true
			data = data[1:]
		case "done":
			done = true
			data = data[1:]
		case "crit":
			crit = true
			data = data[1:]
		case "milestone":
			milestone = true
			data = data[1:]
		case "vert":
			vert = true
			data = data[1:]
		default:
			goto doneFlags
		}
	}
doneFlags:
	if len(data) == 0 {
		return NewPeleError(
			fmt.Sprintf(`Task "%s" needs a duration or an end date.`, strings.TrimSpace(descr)),
			ErrorSemantic,
		).WithDiagramType(DiagramGantt)
	}
	if len(data) > 3 {
		return NewPeleError(
			fmt.Sprintf(`Task "%s" has too many fields. A task takes an id, a start, and an end or duration.`, strings.TrimSpace(descr)),
			ErrorSemantic,
		).WithDiagramType(DiagramGantt)
	}
	fields := make([]string, len(data))
	for i, s := range data {
		fields[i] = strings.TrimSpace(s)
	}
	var id string
	if len(fields) == 3 {
		id = fields[0]
	} else {
		db.taskCount++
		id = fmt.Sprintf("task%d", db.taskCount)
	}
	var rawStart *string
	if len(fields) > 1 {
		s := fields[len(fields)-2]
		rawStart = &s
	}
	rawEnd := fields[len(fields)-1]
	order := -1
	if !vert {
		order = db.lastOrder
		db.lastOrder++
	}
	var prevCopy *string
	if db.lastTaskID != nil {
		p := *db.lastTaskID
		prevCopy = &p
	}
	idx := len(db.tasks)
	db.tasks = append(db.tasks, gnTask{
		id:         id,
		task:       descr,
		section:    db.currentSection,
		active:     active,
		done:       done,
		crit:       crit,
		milestone:  milestone,
		vert:       vert,
		order:      order,
		prevTaskID: prevCopy,
		raw: gnRaw{
			data:  dataStr,
			start: rawStart,
			end:   rawEnd,
		},
	})
	idCopy := id
	db.lastTaskID = &idCopy
	db.byID[id] = idx
	return nil
}

func (db *gnDb) setLink(ids, link string) {
	href := SafeURL(link)
	for _, id := range strings.Split(ids, ",") {
		if _, ok := db.byID[id]; ok {
			db.links[id] = href
		}
	}
	db.setClass(ids, "clickable")
}

func (db *gnDb) setClass(ids, className string) {
	for _, id := range strings.Split(ids, ",") {
		if idx, ok := db.byID[id]; ok {
			db.tasks[idx].classes = append(db.tasks[idx].classes, className)
		}
	}
}

type gnScheduleCtx struct {
	tasks        []gnTask
	dateFormat   string
	includeSet   map[string]struct{}
	excludeSet   map[string]struct{}
	excludedDays [7]bool
	datedTokens  bool
	work         int
}

func (sc *gnScheduleCtx) spend(units int) *PeleError {
	sc.work += units
	if sc.work > gnWorkLimit {
		return NewPeleError("The gantt chart takes too much work to schedule.", ErrorLimit).
			WithDiagramType(DiagramGantt)
	}
	return nil
}

func (sc *gnScheduleCtx) isInvalidDate(dateMs int64) (bool, *PeleError) {
	wd := sc.excludedDays[gnWeekdayOf(dateMs)]
	if !sc.datedTokens {
		return wd, nil
	}
	dateOnly := gnISODate(dateMs)
	formatted := dateOnly
	hasFormatted := true
	trimmedFmt := strings.TrimSpace(sc.dateFormat)
	if err := sc.spend(gnDatedStep); err != nil {
		return false, err
	}
	if trimmedFmt != "YYYY-MM-DD" {
		if err := sc.spend(gnFormatStep + len(trimmedFmt)*8); err != nil {
			return false, err
		}
		formatted, hasFormatted = gnFormatDate(&dateMs, trimmedFmt)
	}
	listed := func(set map[string]struct{}) bool {
		if _, ok := set[dateOnly]; ok {
			return true
		}
		if hasFormatted {
			if _, ok := set[formatted]; ok {
				return true
			}
		}
		return false
	}
	if listed(sc.includeSet) {
		return false, nil
	}
	return wd || listed(sc.excludeSet), nil
}

func (db *gnDb) schedule(nowMs *int64) (*gnScheduleCtx, *PeleError) {
	now := gnClock(nowMs)
	today := gnStartOfDay(now)
	includeSet := make(map[string]struct{}, len(db.includes))
	for _, s := range db.includes {
		includeSet[s] = struct{}{}
	}
	excludeSet := make(map[string]struct{}, len(db.excludes))
	for _, s := range db.excludes {
		excludeSet[s] = struct{}{}
	}
	weekendStart := int64(-1)
	switch db.weekend {
	case "friday":
		weekendStart = 5
	case "saturday":
		weekendStart = 6
	}
	_, weekends := excludeSet["weekends"]
	var excludedDays [7]bool
	for day, name := range gnWeekdays {
		iso := int64(day)
		if day == 0 {
			iso = 7
		}
		_, listed := excludeSet[strings.ToLower(name)]
		excludedDays[day] = (weekends && weekendStart > 0 && (iso == weekendStart || iso == weekendStart+1)) || listed
	}
	datedTokens := len(db.includes) > 0 || !gnIsNumericFormat(strings.TrimSpace(db.dateFormat))
	for _, tok := range db.excludes {
		if tok != "weekends" && !gnIsDayName(tok) {
			datedTokens = true
		}
	}

	tasks := make([]gnTask, len(db.tasks))
	copy(tasks, db.tasks)
	for i := range tasks {
		tasks[i].startTime = nil
		tasks[i].endTime = nil
		tasks[i].renderEndTime = nil
		tasks[i].processed = false
		tasks[i].manualEndTime = false
	}

	sched := &gnScheduleCtx{
		tasks:        tasks,
		dateFormat:   db.dateFormat,
		includeSet:   includeSet,
		excludeSet:   excludeSet,
		excludedDays: excludedDays,
		datedTokens:  datedTokens,
	}

	allDone, err := db.compileTasks(sched, now, today)
	if err != nil {
		return nil, err
	}
	for pass := 0; pass < 10 && !allDone; pass++ {
		allDone, err = db.compileTasks(sched, now, today)
		if err != nil {
			return nil, err
		}
	}
	return sched, nil
}

func (db *gnDb) parseDateWithBudget(sched *gnScheduleCtx, strVal, template string, now int64) (int64, bool, *PeleError) {
	if err := sched.spend((len(template) + 1) * (len(strVal) + 1)); err != nil {
		return 0, false, err
	}
	v, ok := gnParseStrict(strVal, template, now)
	return v, ok, nil
}

func (db *gnDb) compileTasks(sched *gnScheduleCtx, now, today int64) (bool, *PeleError) {
	allDone := true
	for idx := range sched.tasks {
		if err := db.compileTask(sched, idx, now, today); err != nil {
			return false, err
		}
		allDone = allDone && sched.tasks[idx].processed
	}
	return allDone, nil
}

func (db *gnDb) compileTask(sched *gnScheduleCtx, idx int, now, today int64) *PeleError {
	rawStart := sched.tasks[idx].raw.start
	rawEnd := sched.tasks[idx].raw.end
	prevID := sched.tasks[idx].prevTaskID

	if rawStart != nil {
		st, err := db.getStartDate(sched, *rawStart, now, today)
		if err != nil {
			return err
		}
		if st != nil {
			sched.tasks[idx].startTime = st
		}
	} else {
		var st *int64
		if prevID != nil {
			if prevIdx, ok := db.byID[*prevID]; ok {
				st = sched.tasks[prevIdx].endTime
			} else {
				t := today
				st = &t
			}
		} else {
			t := today
			st = &t
		}
		sched.tasks[idx].startTime = st
	}

	if sched.tasks[idx].startTime == nil {
		return nil
	}
	startTime := *sched.tasks[idx].startTime
	endTime, err := db.getEndDate(sched, startTime, rawEnd, now, today)
	if err != nil {
		return err
	}
	sched.tasks[idx].endTime = endTime
	if endTime == nil {
		return nil
	}
	sched.tasks[idx].processed = true
	_, isManual, err := db.parseDateWithBudget(sched, rawEnd, "YYYY-MM-DD", now)
	if err != nil {
		return err
	}
	sched.tasks[idx].manualEndTime = isManual
	return db.checkTaskDates(sched, idx)
}

func (db *gnDb) references(list string) []int {
	var found []int
	for _, id := range strings.Split(list, " ") {
		if id == "" {
			continue
		}
		if idx, ok := db.byID[id]; ok {
			found = append(found, idx)
		}
	}
	return found
}

func (db *gnDb) getStartDate(sched *gnScheduleCtx, raw string, now, today int64) (*int64, *PeleError) {
	s := strings.TrimSpace(raw)
	template := strings.TrimSpace(db.dateFormat)

	if (template == "x" || template == "X") && gnAllDigits(s) {
		num := gnParseJSNumber(s)
		if !math.IsNaN(num) && !math.IsInf(num, 0) {
			if ms, ok := gnClipMs(int64(math.Trunc(num))); ok {
				return &ms, nil
			}
		}
		return nil, NewPeleError("Invalid date:"+s, ErrorSemantic).WithDiagramType(DiagramGantt)
	}

	if afterList, ok := gnExtractRefList(s, "after"); ok {
		refs := db.references(afterList)
		latest := -1
		for _, tIdx := range refs {
			if latest < 0 {
				latest = tIdx
			} else if sched.tasks[tIdx].endTime != nil && sched.tasks[latest].endTime != nil &&
				*sched.tasks[tIdx].endTime > *sched.tasks[latest].endTime {
				latest = tIdx
			}
		}
		if latest >= 0 {
			return sched.tasks[latest].endTime, nil
		}
		t := today
		return &t, nil
	}

	if parsed, ok, err := db.parseDateWithBudget(sched, s, template, now); err != nil {
		return nil, err
	} else if ok {
		return &parsed, nil
	}

	if fallback, ok := gnParseJSDateFallback(s); ok {
		return &fallback, nil
	}
	return nil, NewPeleError("Invalid date:"+s, ErrorSemantic).WithDiagramType(DiagramGantt)
}

func (db *gnDb) getEndDate(sched *gnScheduleCtx, startTime int64, raw string, now, today int64) (*int64, *PeleError) {
	s := strings.TrimSpace(raw)

	if untilList, ok := gnExtractRefList(s, "until"); ok {
		refs := db.references(untilList)
		earliest := -1
		for _, tIdx := range refs {
			if earliest < 0 {
				earliest = tIdx
			} else if sched.tasks[tIdx].startTime != nil && sched.tasks[earliest].startTime != nil &&
				*sched.tasks[tIdx].startTime < *sched.tasks[earliest].startTime {
				earliest = tIdx
			}
		}
		if earliest >= 0 {
			return sched.tasks[earliest].startTime, nil
		}
		t := today
		return &t, nil
	}

	template := strings.TrimSpace(db.dateFormat)
	if parsed, ok, err := db.parseDateWithBudget(sched, s, template, now); err != nil {
		return nil, err
	} else if ok {
		if db.inclusiveEndDates {
			if next, ok2 := gnAddDays(parsed, 1); ok2 {
				return &next, nil
			}
			return nil, nil
		}
		return &parsed, nil
	}

	val, unit, ok := gnParseDuration(s)
	if !ok {
		st := startTime
		return &st, nil
	}
	res, ok := gnAdd(startTime, val, unit)
	if !ok {
		res = startTime
	}
	return &res, nil
}

func (db *gnDb) checkTaskDates(sched *gnScheduleCtx, idx int) *PeleError {
	if len(db.excludes) == 0 || sched.tasks[idx].manualEndTime {
		return nil
	}
	if sched.tasks[idx].startTime == nil || sched.tasks[idx].endTime == nil {
		return nil
	}
	startTime := *sched.tasks[idx].startTime
	endTime := *sched.tasks[idx].endTime
	cursor, ok := gnAddDays(startTime, 1)
	if !ok {
		return nil
	}
	maxEnd, hasMax := gnAddDays(endTime, 10_000)
	invalid := false
	var renderEnd *int64
	for cursor <= endTime {
		if err := sched.spend(gnDayStep); err != nil {
			return err
		}
		if !invalid {
			e := endTime
			renderEnd = &e
		}
		var err *PeleError
		invalid, err = sched.isInvalidDate(cursor)
		if err != nil {
			return err
		}
		if invalid {
			nextEnd, ok2 := gnAddDays(endTime, 1)
			if !ok2 {
				break
			}
			endTime = nextEnd
			if hasMax && endTime > maxEnd {
				return NewPeleError(
					"Failed to find a valid date that was not excluded by `excludes` after 10,000 iterations.",
					ErrorSemantic,
				).WithDiagramType(DiagramGantt)
			}
		}
		nextCursor, ok3 := gnAddDays(cursor, 1)
		if !ok3 {
			break
		}
		cursor = nextCursor
	}
	e := endTime
	sched.tasks[idx].endTime = &e
	sched.tasks[idx].renderEndTime = renderEnd
	return nil
}

// --- Axis Ticks & d3-time-format (100% parity with gantt/axis.rs) ---

type gnTickUnit uint8

const (
	gnTickMillisecond gnTickUnit = iota
	gnTickSecond
	gnTickMinute
	gnTickHour
	gnTickDay
	gnTickWeek
	gnTickMonth
	gnTickYear
)

type gnCalSpec struct {
	unit      gnTickUnit
	step      int64
	weekStart int
}

func (c gnCalSpec) baseMs() float64 {
	switch c.unit {
	case gnTickMillisecond:
		return 1.0
	case gnTickSecond:
		return float64(gnSecondMs)
	case gnTickMinute:
		return float64(gnMinuteMs)
	case gnTickHour:
		return float64(gnHourMs)
	case gnTickDay:
		return float64(gnDayMs)
	case gnTickWeek:
		return float64(gnWeekMs)
	case gnTickMonth:
		return float64(gnMonthMs)
	case gnTickYear:
		return float64(gnYearMs)
	default:
		return float64(gnDayMs)
	}
}

func (c gnCalSpec) cycle() float64 {
	switch c.unit {
	case gnTickMillisecond, gnTickWeek, gnTickYear:
		return math.Inf(1)
	case gnTickSecond, gnTickMinute:
		return 60.0
	case gnTickHour:
		return 24.0
	case gnTickDay:
		return 31.0
	case gnTickMonth:
		return 12.0
	default:
		return math.Inf(1)
	}
}

func (c gnCalSpec) baseFloor(ms int64, ok bool) (int64, bool) {
	if !ok {
		return 0, false
	}
	switch c.unit {
	case gnTickMillisecond:
		return ms, true
	case gnTickSecond:
		return gnDivEuclid(ms, gnSecondMs) * gnSecondMs, true
	case gnTickMinute:
		return gnDivEuclid(ms, gnMinuteMs) * gnMinuteMs, true
	case gnTickHour:
		return gnDivEuclid(ms, gnHourMs) * gnHourMs, true
	case gnTickDay:
		return gnStartOfDay(ms), true
	case gnTickWeek:
		wd := gnWeekdayOf(ms)
		back := (wd + 7 - c.weekStart) % 7
		return gnAddDays(gnStartOfDay(ms), -int64(back))
	case gnTickMonth:
		p := gnSplitDate(ms)
		return gnMakeDate(p.year, int64(p.month), 1, 0, 0, 0, 0)
	case gnTickYear:
		p := gnSplitDate(ms)
		return gnMakeDate(p.year, 1, 1, 0, 0, 0, 0)
	default:
		return 0, false
	}
}

func (c gnCalSpec) baseOffset(ms int64, ok bool, n int64) (int64, bool) {
	if !ok {
		return 0, false
	}
	switch c.unit {
	case gnTickMillisecond:
		return gnClipMs(ms + n)
	case gnTickSecond:
		if n < -10_000_000_000_000 || n > 10_000_000_000_000 {
			return 0, false
		}
		return gnClipMs(ms + n*gnSecondMs)
	case gnTickMinute:
		if n < -200_000_000_000 || n > 200_000_000_000 {
			return 0, false
		}
		return gnClipMs(ms + n*gnMinuteMs)
	case gnTickHour:
		if n < -3_000_000_000 || n > 3_000_000_000 {
			return 0, false
		}
		return gnClipMs(ms + n*gnHourMs)
	case gnTickDay:
		return gnAddDays(ms, n)
	case gnTickWeek:
		if n < -30_000_000 || n > 30_000_000 {
			return 0, false
		}
		return gnAddDays(ms, n*7)
	case gnTickMonth:
		p := gnSplitDate(ms)
		return gnMakeDate(p.year, int64(p.month)+n, int64(p.day), int64(p.hour), int64(p.minute), int64(p.second), int64(p.ms))
	case gnTickYear:
		p := gnSplitDate(ms)
		return gnMakeDate(p.year+n, int64(p.month), int64(p.day), int64(p.hour), int64(p.minute), int64(p.second), int64(p.ms))
	default:
		return 0, false
	}
}

func (c gnCalSpec) field(ms int64) int64 {
	p := gnSplitDate(ms)
	switch c.unit {
	case gnTickSecond:
		return int64(p.second)
	case gnTickMinute:
		return int64(p.minute)
	case gnTickHour:
		return int64(p.hour)
	case gnTickDay:
		return int64(p.day) - 1
	case gnTickMonth:
		return int64(p.month) - 1
	default:
		return 0
	}
}

func (c gnCalSpec) floor(ms int64, ok bool) (int64, bool) {
	if c.step <= 1 {
		return c.baseFloor(ms, ok)
	}
	if !ok {
		return 0, false
	}
	switch c.unit {
	case gnTickMillisecond:
		q := gnDivEuclid(ms, c.step) * c.step
		return gnClipMs(q)
	case gnTickYear:
		p := gnSplitDate(ms)
		y := gnDivEuclid(p.year, c.step) * c.step
		return gnMakeDate(y, 1, 1, 0, 0, 0, 0)
	case gnTickWeek:
		epoch, ok1 := c.baseFloor(0, true)
		floored, ok2 := c.baseFloor(ms, true)
		if !ok1 || !ok2 {
			return 0, false
		}
		weeks := gnDivEuclid(floored-epoch, gnWeekMs)
		rem := gnRemEuclid(weeks, c.step)
		return c.baseOffset(floored, true, -rem)
	default:
		cur, ok1 := c.baseFloor(ms, true)
		if !ok1 {
			return 0, false
		}
		for c.field(cur)%c.step != 0 {
			prev, ok2 := gnClipMs(cur - 1)
			if !ok2 {
				return 0, false
			}
			cur, ok1 = c.baseFloor(prev, true)
			if !ok1 {
				return 0, false
			}
		}
		return cur, true
	}
}

func (c gnCalSpec) offset(ms int64, ok bool, n int64) (int64, bool) {
	if c.step <= 1 {
		return c.baseOffset(ms, ok, n)
	}
	if !ok {
		return 0, false
	}
	switch c.unit {
	case gnTickMillisecond:
		return gnClipMs(ms + n*c.step)
	case gnTickYear:
		p := gnSplitDate(ms)
		dy := float64(n) * float64(c.step)
		if math.Abs(dy) > 1_000_000 {
			return 0, false
		}
		return gnMakeDate(p.year+int64(dy), int64(p.month), int64(p.day), int64(p.hour), int64(p.minute), int64(p.second), int64(p.ms))
	case gnTickWeek:
		if float64(n)*float64(c.step) > 30_000_000 || float64(n)*float64(c.step) < -30_000_000 {
			return 0, false
		}
		return c.baseOffset(ms, true, n*c.step)
	default:
		cur := ms
		for k := int64(0); k < n; k++ {
			for {
				var ok2 bool
				cur, ok2 = c.baseOffset(cur, true, 1)
				if !ok2 {
					return 0, false
				}
				if c.field(cur)%c.step == 0 {
					break
				}
			}
		}
		return cur, true
	}
}

func gnTickRange(cal gnCalSpec, start, stop int64, limit int) ([]int64, bool) {
	d, ok := gnClipMs(start - 1)
	d, ok = cal.floor(d, ok)
	d, ok = cal.offset(d, ok, 1)
	d, ok = cal.floor(d, ok)
	var out []int64
	previous := int64(math.MinInt64)
	for ok {
		if d > stop || d <= previous {
			break
		}
		if len(out) >= limit {
			return nil, false
		}
		previous = d
		out = append(out, d)
		d, ok = cal.offset(d, true, 1)
		d, ok = cal.floor(d, ok)
	}
	return out, true
}

func gnTickStep(start, stop float64, count int) float64 {
	step := (stop - start) / math.Max(float64(count), 0.0)
	power := math.Floor(math.Log10(step))
	errVal := step / math.Pow(10.0, power)
	factor := 1.0
	switch {
	case errVal >= math.Sqrt(50.0):
		factor = 10.0
	case errVal >= math.Sqrt(10.0):
		factor = 5.0
	case errVal >= math.Sqrt2:
		factor = 2.0
	}
	return math.Pow(10.0, power) * factor
}

var gnAutoIntervals = [18]struct {
	unit gnTickUnit
	step int64
	ms   int64
}{
	{gnTickSecond, 1, gnSecondMs},
	{gnTickSecond, 5, 5 * gnSecondMs},
	{gnTickSecond, 15, 15 * gnSecondMs},
	{gnTickSecond, 30, 30 * gnSecondMs},
	{gnTickMinute, 1, gnMinuteMs},
	{gnTickMinute, 5, 5 * gnMinuteMs},
	{gnTickMinute, 15, 15 * gnMinuteMs},
	{gnTickMinute, 30, 30 * gnMinuteMs},
	{gnTickHour, 1, gnHourMs},
	{gnTickHour, 3, 3 * gnHourMs},
	{gnTickHour, 6, 6 * gnHourMs},
	{gnTickHour, 12, 12 * gnHourMs},
	{gnTickDay, 1, gnDayMs},
	{gnTickDay, 2, 2 * gnDayMs},
	{gnTickWeek, 1, gnWeekMs},
	{gnTickMonth, 1, gnMonthMs},
	{gnTickMonth, 3, 3 * gnMonthMs},
	{gnTickYear, 1, gnYearMs},
}

func gnAutoTicks(start, stop int64, count int) []int64 {
	if count == 0 {
		return nil
	}
	target := float64(stop-start) / float64(count)
	i := 0
	for i < len(gnAutoIntervals) && float64(gnAutoIntervals[i].ms) <= target {
		i++
	}
	var cal gnCalSpec
	if i == len(gnAutoIntervals) {
		step := gnTickStep(float64(start)/float64(gnYearMs), float64(stop)/float64(gnYearMs), count)
		step = math.Max(1.0, math.Min(1e9, step))
		cal = gnCalSpec{unit: gnTickYear, step: int64(step)}
	} else if i == 0 {
		step := gnTickStep(float64(start), float64(stop), count)
		step = math.Max(1.0, math.Min(1e15, step))
		cal = gnCalSpec{unit: gnTickMillisecond, step: int64(step)}
	} else {
		prevMs := float64(gnAutoIntervals[i-1].ms)
		nextMs := float64(gnAutoIntervals[i].ms)
		pick := gnAutoIntervals[i]
		if target/prevMs < nextMs/target {
			pick = gnAutoIntervals[i-1]
		}
		cal = gnCalSpec{unit: pick.unit, step: pick.step}
	}
	out, _ := gnTickRange(cal, start, stop, 4*count+8)
	return out
}

func gnIntervalTicks(interval, weekday string, start, stop int64, limit int) ([]int64, bool) {
	if len(interval) == 0 || interval[0] < '1' || interval[0] > '9' {
		return nil, false
	}
	i := 1
	for i < len(interval) && gnIsDigitByte(interval[i]) {
		i++
	}
	step, err := strconv.ParseInt(interval[:i], 10, 64)
	if err != nil {
		return nil, false
	}
	var unit gnTickUnit
	switch interval[i:] {
	case "millisecond":
		unit = gnTickMillisecond
	case "second":
		unit = gnTickSecond
	case "minute":
		unit = gnTickMinute
	case "hour":
		unit = gnTickHour
	case "day":
		unit = gnTickDay
	case "week":
		unit = gnTickWeek
	case "month":
		unit = gnTickMonth
	default:
		return nil, false
	}
	weekStart := 0
	switch weekday {
	case "monday":
		weekStart = 1
	case "tuesday":
		weekStart = 2
	case "wednesday":
		weekStart = 3
	case "thursday":
		weekStart = 4
	case "friday":
		weekStart = 5
	case "saturday":
		weekStart = 6
	}
	cal := gnCalSpec{unit: unit, step: step, weekStart: weekStart}
	est := float64(stop-start) / (math.Min(float64(step), cal.cycle()) * cal.baseMs())
	if est > float64(limit) {
		return nil, false
	}
	return gnTickRange(cal, start, stop, limit)
}

func gnPadFmt(value int64, fill string, width int) string {
	sign := ""
	absVal := uint64(value)
	if value < 0 {
		sign = "-"
		absVal = uint64(-value)
	}
	digits := strconv.FormatUint(absVal, 10)
	if len(digits) < width && fill != "" {
		return sign + strings.Repeat(fill, width-len(digits)) + digits
	}
	return sign + digits
}

func gnWeekOfYear(ms int64, weekStart int) int64 {
	week := gnCalSpec{unit: gnTickWeek, step: 1, weekStart: weekStart}
	year := gnCalSpec{unit: gnTickYear, step: 1}
	yearStart, ok := year.floor(ms, true)
	if !ok {
		return 0
	}
	prev, ok := gnClipMs(yearStart - 1)
	if !ok {
		return 0
	}
	before, ok := week.floor(prev, true)
	if !ok {
		return 0
	}
	cur, ok := week.floor(ms, true)
	if !ok {
		return 0
	}
	return gnDivEuclid(cur-before, gnWeekMs)
}

func gnISOThursday(ms int64) int64 {
	thursday := gnCalSpec{unit: gnTickWeek, step: 1, weekStart: 4}
	day := gnWeekdayOf(ms)
	if day >= 4 || day == 0 {
		if v, ok := thursday.floor(ms, true); ok {
			return v
		}
		return ms
	}
	prev, ok := gnClipMs(ms - 1)
	f, ok := thursday.floor(prev, ok)
	o, ok := thursday.offset(f, ok, 1)
	if v, ok2 := thursday.floor(o, ok); ok2 {
		return v
	}
	return ms
}

func gnTimeFormat(specifier string, ms int64) string {
	var out strings.Builder
	out.Grow(len(specifier) + 8)
	n := len(specifier)
	from := 0
	i := 0
	for i < n {
		if specifier[i] != '%' {
			i++
			continue
		}
		out.WriteString(specifier[from:i])
		i++
		if i >= n {
			from = i
			break
		}
		ch, sz := utf8.DecodeRuneInString(specifier[i:])
		fill := "0"
		switch ch {
		case '-':
			i += sz
			fill = ""
			if i < n {
				ch, sz = utf8.DecodeRuneInString(specifier[i:])
			} else {
				ch, sz = 0, 0
			}
		case '_':
			i += sz
			fill = " "
			if i < n {
				ch, sz = utf8.DecodeRuneInString(specifier[i:])
			} else {
				ch, sz = 0, 0
			}
		case '0':
			i += sz
			fill = "0"
			if i < n {
				ch, sz = utf8.DecodeRuneInString(specifier[i:])
			} else {
				ch, sz = 0, 0
			}
		case 'e':
			fill = " "
		}
		if ch != 0 {
			out.WriteString(gnDirective(ch, ms, fill))
			i += sz
		}
		from = i
	}
	if from < n {
		out.WriteString(specifier[from:])
	}
	return out.String()
}

func gnDirective(c rune, ms int64, p string) string {
	d := gnSplitDate(ms)
	switch c {
	case 'a':
		return gnWeekdays[d.weekday][:3]
	case 'A':
		return gnWeekdays[d.weekday]
	case 'b':
		return gnMonths[d.month-1][:3]
	case 'B':
		return gnMonths[d.month-1]
	case 'c':
		return gnTimeFormat("%x, %X", ms)
	case 'd', 'e':
		return gnPadFmt(int64(d.day), p, 2)
	case 'f':
		return gnPadFmt(int64(d.ms), p, 3) + "000"
	case 'g':
		return gnPadFmt(gnSplitDate(gnISOThursday(ms)).year%100, p, 2)
	case 'G':
		return gnPadFmt(gnSplitDate(gnISOThursday(ms)).year%10_000, p, 4)
	case 'H':
		return gnPadFmt(int64(d.hour), p, 2)
	case 'I':
		h := int64(d.hour % 12)
		if h == 0 {
			h = 12
		}
		return gnPadFmt(h, p, 2)
	case 'j':
		ys, _ := gnMakeDate(d.year, 1, 1, 0, 0, 0, 0)
		ds := gnStartOfDay(ms)
		return gnPadFmt(1+gnDivEuclid(ds-ys, gnDayMs), p, 3)
	case 'L':
		return gnPadFmt(int64(d.ms), p, 3)
	case 'm':
		return gnPadFmt(int64(d.month), p, 2)
	case 'M':
		return gnPadFmt(int64(d.minute), p, 2)
	case 'p':
		if d.hour >= 12 {
			return "PM"
		}
		return "AM"
	case 'q':
		return strconv.Itoa(1 + (d.month-1)/3)
	case 'Q':
		return strconv.FormatInt(ms, 10)
	case 's':
		return strconv.FormatInt(gnDivEuclid(ms, 1000), 10)
	case 'S':
		return gnPadFmt(int64(d.second), p, 2)
	case 'u':
		if d.weekday == 0 {
			return "7"
		}
		return strconv.Itoa(d.weekday)
	case 'U':
		return gnPadFmt(gnWeekOfYear(ms, 0), p, 2)
	case 'V':
		thursday := gnISOThursday(ms)
		thParts := gnSplitDate(thursday)
		yearStart, _ := gnMakeDate(thParts.year, 1, 1, 0, 0, 0, 0)
		week4 := gnCalSpec{unit: gnTickWeek, step: 1, weekStart: 4}
		first, ok := week4.floor(yearStart, true)
		if !ok {
			first = yearStart
		}
		var extra int64
		if gnWeekdayOf(yearStart) == 4 {
			extra = 1
		}
		return gnPadFmt(gnDivEuclid(thursday-first, gnWeekMs)+extra, p, 2)
	case 'w':
		return strconv.Itoa(d.weekday)
	case 'W':
		return gnPadFmt(gnWeekOfYear(ms, 1), p, 2)
	case 'x':
		return gnTimeFormat("%-m/%-d/%Y", ms)
	case 'X':
		return gnTimeFormat("%-I:%M:%S %p", ms)
	case 'y':
		return gnPadFmt(d.year%100, p, 2)
	case 'Y':
		return gnPadFmt(d.year%10_000, p, 4)
	case 'Z':
		return "+0000"
	case '%':
		return "%"
	default:
		return string(c)
	}
}

// --- Renderer (100% parity with gantt/render.rs) ---

const (
	gnDefaultWidth = 800.0
	gnMinPlot      = 240.0
	gnLabelGap     = 8.0
)

func gnSetting(cfg *DiagramConfig, key string, minVal, maxVal float64) (float64, bool) {
	if cfg == nil {
		return 0, false
	}
	sec := cfg.Section("gantt")
	if sec == nil {
		return 0, false
	}
	v, ok := sec.Get(key)
	if !ok {
		return 0, false
	}
	f, ok := v.AsFloat()
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	if f < minVal {
		f = minVal
	}
	if f > maxVal {
		f = maxVal
	}
	return f, true
}

func gnTextCfg(cfg *DiagramConfig, key string) (string, bool) {
	if cfg == nil {
		return "", false
	}
	sec := cfg.Section("gantt")
	if sec == nil {
		return "", false
	}
	v, ok := sec.Get(key)
	if !ok {
		return "", false
	}
	return v.AsStr()
}

func gnFlagCfg(cfg *DiagramConfig, key string) bool {
	if cfg == nil {
		return false
	}
	sec := cfg.Section("gantt")
	if sec == nil {
		return false
	}
	v, ok := sec.Get(key)
	if !ok {
		return false
	}
	b, ok := v.AsBool()
	return ok && b
}

func gnStripBRTags(raw string) string {
	if !strings.ContainsRune(raw, '<') {
		return raw
	}
	var out strings.Builder
	out.Grow(len(raw))
	i := 0
	for i < len(raw) {
		if raw[i] == '<' && i+3 <= len(raw) && strings.EqualFold(raw[i+1:i+3], "br") {
			j := i + 3
			for j < len(raw) && (raw[j] == ' ' || raw[j] == '\t' || raw[j] == '\n' || raw[j] == '\r') {
				j++
			}
			if j < len(raw) && raw[j] == '/' {
				j++
			}
			if j < len(raw) && raw[j] == '>' {
				out.WriteByte(' ')
				i = j + 1
				continue
			}
		}
		ch, sz := utf8.DecodeRuneInString(raw[i:])
		if sz == 0 {
			break
		}
		out.WriteRune(ch)
		i += sz
	}
	return out.String()
}

func gnOneLine(raw string, measurer TextMeasurer, size float64) Label {
	cleaned := gnStripBRTags(raw)
	lbl := LayoutLabel(cleaned, false, measurer, size, 4000.0, TextStyleNone, nil, nil)
	if len(lbl.Lines) <= 1 {
		return lbl
	}
	return Label{
		Lines:      lbl.Lines[:1],
		Widths:     lbl.Widths[:1],
		Width:      lbl.Widths[0],
		Height:     lbl.LineHeight,
		Size:       lbl.Size,
		LineHeight: lbl.LineHeight,
	}
}

func gnScheduled(t *gnTask) bool {
	return t.startTime != nil && t.endTime != nil
}

func gnPackRows(taskIndices []int, tasks []gnTask, offset int, rowOf []int) int {
	var sorted []int
	for _, idx := range taskIndices {
		if gnScheduled(&tasks[idx]) {
			sorted = append(sorted, idx)
		}
	}
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		sa, sb := *tasks[a].startTime, *tasks[b].startTime
		if sa != sb {
			return sa < sb
		}
		return tasks[a].order < tasks[b].order
	})
	var free []int64
	for _, idx := range sorted {
		st, et := *tasks[idx].startTime, *tasks[idx].endTime
		row := 0
		for row < len(free) && st < free[row] {
			row++
		}
		if row == len(free) {
			free = append(free, et)
		} else {
			free[row] = et
		}
		rowOf[idx] = offset + row
	}
	rows := len(free)
	for _, idx := range taskIndices {
		if rowOf[idx] < 0 {
			rowOf[idx] = offset + rows
			rows++
		}
	}
	if rows < 1 {
		rows = 1
	}
	return rows
}

type gnBar struct {
	taskIdx int
	label   Label
	row     int
	x0      float64
	x1      float64
	labelX  float64
	inside  bool
}

type gnTaskState uint8

const (
	gnStateNormal gnTaskState = iota
	gnStateActive
	gnStateDone
)

func gnAcc(model *gnDb) Accessible {
	var acc Accessible
	if model.accTitle != nil {
		acc.AccTitle = *model.accTitle
	}
	if model.accDescr != nil {
		acc.AccDescr = *model.accDescr
	}
	return acc
}

func gnEmptyRender(model *gnDb, ctx *RenderContext) Rendered {
	size := 16.0
	if ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	pad := 8.0
	if ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	titleStr := ""
	if model.title != nil {
		titleStr = *model.title
	}
	title := LayoutLabel(titleStr, false, ctx.Measurer, size, 4000.0, TextStyleBold, nil, nil)
	width := math.Ceil(math.Max(title.Width, 1.0) + 2.0*pad)
	height := math.Ceil(math.Max(title.Height, 1.0) + 2.0*pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	content := LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, nil)
	return ctx.FinishPlain("gantt", width, height, size, gnAcc(model), content)
}

func gnTryRender(model *gnDb, ctx *RenderContext) (Rendered, *PeleError) {
	size := 16.0
	if ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	pad := 8.0
	if ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	now := gnClock(ctx.Options.NowMs)

	labelSize, ok := gnSetting(ctx.Config, "fontSize", 4.0, 72.0)
	if !ok {
		labelSize = math.Round(size * 0.8125)
	}
	sectionSize, ok := gnSetting(ctx.Config, "sectionFontSize", 4.0, 72.0)
	if !ok {
		sectionSize = labelSize
	}
	tickSize := math.Round(size * 0.75)
	barHeight, ok := gnSetting(ctx.Config, "barHeight", 4.0, 400.0)
	if !ok {
		barHeight = math.Round(labelSize * 1.85)
	}
	barGap, ok := gnSetting(ctx.Config, "barGap", 0.0, 400.0)
	if !ok {
		barGap = math.Round(barHeight / 4.0)
	}
	rowHeight := barHeight + barGap
	secStylesF, ok := gnSetting(ctx.Config, "numberSectionStyles", 1.0, 1000.0)
	sectionStyles := 4
	if ok {
		sectionStyles = int(math.Round(secStylesF))
	}
	compact := model.displayMode == "compact"
	topAxis := model.topAxis || gnFlagCfg(ctx.Config, "topAxis")

	nowCopy := now
	sched, err := model.schedule(&nowCopy)
	if err != nil {
		return Rendered{}, err
	}
	taskCount := len(sched.tasks)
	var rowTaskIndices []int
	var vertIndices []int
	for i := 0; i < taskCount; i++ {
		if sched.tasks[i].vert {
			if gnScheduled(&sched.tasks[i]) {
				vertIndices = append(vertIndices, i)
			}
		} else {
			rowTaskIndices = append(rowTaskIndices, i)
		}
	}

	categories := make(map[string]int)
	var catOrder []string
	for _, idx := range rowTaskIndices {
		sec := sched.tasks[idx].section
		if _, exists := categories[sec]; !exists {
			categories[sec] = len(catOrder)
			catOrder = append(catOrder, sec)
		}
	}

	rowOf := make([]int, taskCount)
	for i := range rowOf {
		rowOf[i] = -1
	}
	var rowSection []string
	if compact {
		groups := make(map[string][]int)
		var groupOrder []string
		for _, idx := range rowTaskIndices {
			sec := sched.tasks[idx].section
			if _, ok := groups[sec]; !ok {
				groupOrder = append(groupOrder, sec)
			}
			groups[sec] = append(groups[sec], idx)
		}
		for _, sec := range groupOrder {
			rows := gnPackRows(groups[sec], sched.tasks, len(rowSection), rowOf)
			for r := 0; r < rows; r++ {
				rowSection = append(rowSection, sec)
			}
		}
	} else {
		for _, idx := range rowTaskIndices {
			rowOf[idx] = len(rowSection)
			rowSection = append(rowSection, sched.tasks[idx].section)
		}
	}
	rowCount := len(rowSection)

	var startOpt, stopOpt *int64
	for i := range sched.tasks {
		t := &sched.tasks[i]
		if t.startTime != nil && t.endTime != nil {
			st, et := *t.startTime, *t.endTime
			if startOpt == nil || st < *startOpt {
				v := st
				startOpt = &v
			}
			if stopOpt == nil || et > *stopOpt {
				v := et
				stopOpt = &v
			}
		}
	}
	if startOpt == nil || stopOpt == nil || *startOpt > *stopOpt {
		return gnEmptyRender(model, ctx), nil
	}
	start, stop := *startOpt, *stopOpt

	titleStr := ""
	if model.title != nil {
		titleStr = *model.title
	}
	title := LayoutLabel(titleStr, false, ctx.Measurer, size, 4000.0, TextStyleBold, nil, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 16.0
	}

	sectionLabels := make(map[string]Label, len(catOrder))
	sectionWidth := 0.0
	for _, sec := range catOrder {
		lbl := LayoutLabel(sec, false, ctx.Measurer, sectionSize, 180.0, TextStyleNone, ctx.Icons, nil)
		if lbl.Width > sectionWidth {
			sectionWidth = lbl.Width
		}
		sectionLabels[sec] = lbl
	}

	axisFormat := "%Y-%m-%d"
	if model.axisFormat != "" {
		axisFormat = model.axisFormat
	} else if model.dateFormat == "D" {
		axisFormat = "%d"
	} else if cfgFmt, ok := gnTextCfg(ctx.Config, "axisFormat"); ok && cfgFmt != "" {
		axisFormat = cfgFmt
	}
	tickLabel := func(t int64) string { return gnTimeFormat(axisFormat, t) }
	sampleWidth := math.Max(
		ctx.Measurer.Width(tickLabel(start), tickSize, TextStyleNone),
		ctx.Measurer.Width(tickLabel(stop), tickSize, TextStyleNone),
	)

	leftPad, ok := gnSetting(ctx.Config, "leftPadding", 0.0, 2000.0)
	if !ok {
		secPad := 0.0
		if sectionWidth > 0 {
			secPad = sectionWidth + 24.0
		}
		leftPad = math.Max(secPad, sampleWidth/2.0)
	}
	left := pad + leftPad

	rightPadding, ok := gnSetting(ctx.Config, "rightPadding", 0.0, 2000.0)
	if !ok {
		rightPadding = math.Max(16.0, sampleWidth/2.0)
	}
	useWidth, ok := gnSetting(ctx.Config, "useWidth", 100.0, 20_000.0)
	if !ok {
		useWidth = gnDefaultWidth
	}
	target := CapWidth(ctx.Options, useWidth, 280.0, 0.0)
	plotWidth := math.Max(gnMinPlot, target-left-rightPadding-pad)
	right := left + plotWidth
	scale := 0.0
	if stop > start {
		scale = plotWidth / float64(stop-start)
	}
	xOf := func(t int64) float64 {
		if scale == 0.0 {
			return left + plotWidth/2.0
		}
		return left + float64(t-start)*scale
	}

	tickHeight := math.Round(tickSize * 1.75)
	topPadding, hasTopPad := gnSetting(ctx.Config, "topPadding", 0.0, 2000.0)
	gridStart, hasGridStart := gnSetting(ctx.Config, "gridLineStartPadding", 0.0, 2000.0)
	topAxisH := 0.0
	if topAxis {
		topAxisH = tickHeight
	}
	headHeight := pad + titleHeight + topAxisH
	plotTop := headHeight
	if hasTopPad && topPadding > plotTop {
		plotTop = topPadding
	}
	gridLead := 0.0
	if hasTopPad && hasGridStart {
		gridLead = math.Max(0.0, math.Min(topPadding-gridStart, plotTop-headHeight))
	}
	effRows := rowCount
	if effRows < 1 {
		effRows = 1
	}
	plotHeight := float64(effRows) * rowHeight
	plotBottom := plotTop + plotHeight

	bars := make([]gnBar, 0, len(rowTaskIndices))
	extent := right + rightPadding
	for _, idx := range rowTaskIndices {
		task := &sched.tasks[idx]
		lbl := gnOneLine(task.task, ctx.Measurer, labelSize)
		row := rowOf[idx]
		if row < 0 {
			row = 0
		}
		if !gnScheduled(task) {
			labelX := left + gnLabelGap + lbl.Width/2.0
			if labelX+lbl.Width/2.0 > extent {
				extent = labelX + lbl.Width/2.0
			}
			bars = append(bars, gnBar{
				taskIdx: idx, label: lbl, row: row,
				x0: math.NaN(), x1: math.NaN(), labelX: labelX, inside: false,
			})
			continue
		}
		st, et := *task.startTime, *task.endTime
		renderEnd := et
		if task.renderEndTime != nil {
			renderEnd = *task.renderEndTime
		}
		x0 := xOf(st)
		minW := 2.0
		if task.milestone {
			minW = 0.0
		}
		x1 := math.Max(xOf(renderEnd), x0+minW)
		if task.milestone {
			mid := x0 + (xOf(et)-x0)/2.0
			x0 = mid - barHeight/2.0
			x1 = mid + barHeight/2.0
		}
		inside := !task.milestone && lbl.Width+2.0*gnLabelGap <= x1-x0
		labelX := (x0 + x1) / 2.0
		if !inside {
			fitsRight := x1+gnLabelGap+lbl.Width <= right+rightPadding
			fitsLeft := x0-gnLabelGap-lbl.Width >= left
			if fitsRight || !fitsLeft {
				labelX = x1 + gnLabelGap + lbl.Width/2.0
			} else {
				labelX = x0 - gnLabelGap - lbl.Width/2.0
			}
			if labelX+lbl.Width/2.0 > extent {
				extent = labelX + lbl.Width/2.0
			}
		}
		bars = append(bars, gnBar{
			taskIdx: idx, label: lbl, row: row,
			x0: x0, x1: x1, labelX: labelX, inside: inside,
		})
	}

	interval := ""
	if model.tickInterval != nil && *model.tickInterval != "" {
		interval = *model.tickInterval
	} else if cfgInt, ok := gnTextCfg(ctx.Config, "tickInterval"); ok {
		interval = cfgInt
	}
	weekday := "sunday"
	if model.weekday != nil && *model.weekday != "" {
		weekday = *model.weekday
	} else if cfgWd, ok := gnTextCfg(ctx.Config, "weekday"); ok && cfgWd != "" {
		weekday = cfgWd
	}
	count := int(math.Floor(plotWidth / (sampleWidth + 24.0)))
	if count < 2 {
		count = 2
	}
	if count > 10 {
		count = 10
	}
	tickLimit := int(math.Max(1.0, math.Ceil(plotWidth/3.0)))
	ticks, ok := gnIntervalTicks(interval, weekday, start, stop, tickLimit)
	if !ok {
		ticks = gnAutoTicks(start, stop, count)
	}

	var grid, axisBottom, axisTop strings.Builder
	lastRight := math.Inf(-1)
	lastLabel := ""
	bottomY := plotBottom + tickHeight/2.0 + 2.0
	topY := plotTop - gridLead - tickHeight/2.0 - 2.0
	for _, t := range ticks {
		tx := xOf(t)
		grid.WriteString(fmt.Sprintf("M%s,%sV%s", Num(tx), Num(plotTop-gridLead), Num(plotBottom)))
		lbl := tickLabel(t)
		w := ctx.Measurer.Width(lbl, tickSize, TextStyleNone)
		if tx-w/2.0 < lastRight+8.0 || lbl == lastLabel {
			continue
		}
		lastRight = tx + w/2.0
		lastLabel = lbl
		if lastRight > extent {
			extent = lastRight
		}
		escaped := Esc(lbl)
		axisBottom.WriteString(fmt.Sprintf(`<text %s text-anchor="middle">%s</text>`,
			XYAttrs(tx, bottomY+tickSize*0.35), escaped))
		if topAxis {
			axisTop.WriteString(fmt.Sprintf(`<text %s text-anchor="middle">%s</text>`,
				XYAttrs(tx, topY+tickSize*0.35), escaped))
		}
	}

	sort.Slice(vertIndices, func(i, j int) bool {
		return *sched.tasks[vertIndices[i]].startTime < *sched.tasks[vertIndices[j]].startTime
	})
	var vertLines, vertLabels strings.Builder
	var vertEnds []float64
	vertTop := plotBottom + tickHeight + 4.0
	vertLine := math.Round(labelSize * 1.5)
	for _, idx := range vertIndices {
		task := &sched.tasks[idx]
		if task.startTime == nil {
			continue
		}
		vx := xOf(*task.startTime)
		lbl := gnOneLine(task.task, ctx.Measurer, labelSize)
		cx := math.Max(pad+lbl.Width/2.0, vx)
		line := 0
		for line < len(vertEnds) && cx-lbl.Width/2.0 < vertEnds[line]+8.0 {
			line++
		}
		endX := cx + lbl.Width/2.0
		if line == len(vertEnds) {
			vertEnds = append(vertEnds, endX)
		} else {
			vertEnds[line] = endX
		}
		if endX > extent {
			extent = endX
		}
		idEsc := EscText(task.id)
		vertLines.WriteString(fmt.Sprintf(`<path class="pele-vert" data-id="%s" d="M%s,%sV%s"/>`,
			idEsc, Num(vx), Num(plotTop-gridLead), Num(plotBottom)))
		vertLabels.WriteString(LabelSVG(&lbl, cx, vertTop+float64(line)*vertLine+vertLine/2.0,
			fmt.Sprintf(` class="pele-vert-label" data-id="%s"`, idEsc), ctx.Theme, nil))
	}

	width := math.Ceil(math.Max(extent, pad+title.Width) + pad)
	vertExtra := 0.0
	if len(vertEnds) > 0 {
		vertExtra = 4.0 + float64(len(vertEnds))*vertLine
	}
	height := math.Ceil(plotBottom + tickHeight + vertExtra + pad)

	var bands, sectionOut strings.Builder
	for row := 0; row < rowCount; {
		section := rowSection[row]
		end := row + 1
		for end < rowCount && rowSection[end] == section {
			end++
		}
		index := categories[section] % sectionStyles
		y := plotTop + float64(row)*rowHeight
		h := float64(end-row) * rowHeight
		if len(categories) > 1 || section != "" {
			fill := "none"
			if index%2 == 0 {
				fill = ctx.Theme.Surface()
			}
			bands.WriteString(fmt.Sprintf(
				`<rect class="pele-section pele-section-%d" x="0" y="%s" width="%s" height="%s" fill="%s"/>`,
				index, Num(y), Num(width), Num(h), fill))
		}
		if lbl, ok := sectionLabels[section]; ok {
			sectionOut.WriteString(LabelSVG(&lbl, pad+8.0+lbl.Width/2.0, y+h/2.0,
				fmt.Sprintf(` class="pele-section-label" data-id="%s"`, EscText(section)), ctx.Theme, ctx.Icons))
		}
		row = end
	}

	var excluded strings.Builder
	if len(model.excludes) > 0 || len(model.includes) > 0 {
		if lim, ok := gnAdd(start, 6.0, gnDurY); ok && lim > stop {
			var fromVal, toVal int64
			hasRange := false
			flush := func() {
				if !hasRange {
					return
				}
				ex0 := math.Max(left, xOf(gnStartOfDay(fromVal)))
				ex1 := math.Min(right, xOf(gnEndOfDay(toVal)))
				if ex1 > ex0 {
					excluded.WriteString(fmt.Sprintf(`<rect %s/>`, RectBox(ex0, plotTop, ex1-ex0, plotHeight)))
				}
				hasRange = false
			}
			day := start
			dayOk := true
			for dayOk && day <= stop {
				inv, err := sched.isInvalidDate(day)
				if err != nil {
					return Rendered{}, err
				}
				if inv {
					if !hasRange {
						fromVal = day
						hasRange = true
					}
					toVal = day
				} else {
					flush()
				}
				day, dayOk = gnAddDays(day, 1)
			}
			flush()
		}
	}

	rounded := ctx.Theme.RoundedStandalone()
	var links []LinkInfo
	var tasksOut strings.Builder
	for i := range bars {
		bar := &bars[i]
		task := &sched.tasks[bar.taskIdx]
		cy := plotTop + float64(bar.row)*rowHeight + rowHeight/2.0
		state := gnStateNormal
		if task.active {
			state = gnStateActive
		} else if task.done {
			state = gnStateDone
		}
		var classes strings.Builder
		classes.WriteString("pele-task")
		switch state {
		case gnStateActive:
			classes.WriteString(" pele-active")
		case gnStateDone:
			classes.WriteString(" pele-done")
		}
		if task.crit {
			classes.WriteString(" pele-crit")
		}
		if task.milestone {
			classes.WriteString(" pele-milestone")
		}
		for _, c := range task.classes {
			if c == "clickable" {
				classes.WriteString(" pele-clickable")
				break
			}
		}

		var shape, textFill string
		if math.IsNaN(bar.x0) {
			classes.WriteString(" pele-unscheduled")
			textFill = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
		} else {
			color := ctx.Theme.Accent()
			if task.crit {
				color = ctx.Theme.Critical()
			}
			var paint string
			switch state {
			case gnStateDone:
				paint = fmt.Sprintf(`fill="%s"`, ctx.Theme.SurfaceAlt())
			case gnStateActive:
				paint = fmt.Sprintf(`fill="%s" fill-opacity="0.25"`, color)
			default:
				paint = fmt.Sprintf(`fill="%s"`, color)
			}
			strokeCol := color
			if state == gnStateDone && !task.crit {
				strokeCol = ctx.Theme.Border()
			}
			stroke := fmt.Sprintf(`stroke="%s"`, strokeCol)
			if task.milestone {
				cx := (bar.x0 + bar.x1) / 2.0
				r := barHeight / 2.0
				shape = fmt.Sprintf(`<path d="M%s,%sL%s,%sL%s,%sL%s,%sZ" %s %s stroke-linejoin="round"/>`,
					Num(cx), Num(cy-r), Num(cx+r), Num(cy),
					Num(cx), Num(cy+r), Num(cx-r), Num(cy), paint, stroke)
			} else {
				shape = fmt.Sprintf(`<rect %s %s %s%s/>`,
					RectBox(bar.x0, cy-barHeight/2.0, bar.x1-bar.x0, barHeight), paint, stroke, rounded)
			}
			if bar.inside {
				if state == gnStateNormal {
					textFill = fmt.Sprintf(` fill="%s"`, ctx.Theme.Bg())
				}
			} else if state == gnStateDone {
				textFill = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
			}
		}

		body := shape + LabelSVG(&bar.label, bar.labelX, cy, fmt.Sprintf(` class="pele-label"%s`, textFill), ctx.Theme, nil)
		if url, ok := model.links[task.id]; ok {
			body = Linked(body, url, task.id, &links, ctx.Options, "")
		}
		tasksOut.WriteString(fmt.Sprintf(`<g class="%s" data-id="%s">%s</g>`, classes.String(), EscText(task.id), body))
	}

	today := ""
	if model.todayMarker != "off" && now >= start && now <= stop && stop > start {
		tx := xOf(now)
		top := plotTop - gridLead
		lineStyle := ""
		if model.todayMarker != "" {
			decls := strings.Split(model.todayMarker, ",")
			lineStyle = ResolveStyle(decls).Line
		}
		capStr := ""
		if lineStyle == "" {
			capStr = fmt.Sprintf(`<path d="M%s,%sH%sL%s,%sZ" fill="%s"/>`,
				Num(tx-4.0), Num(top-5.0), Num(tx+4.0), Num(tx), Num(top+1.0), ctx.Theme.Accent())
		}
		today = fmt.Sprintf(`<g class="pele-today"><path d="M%s,%sV%s" fill="none" stroke="%s" stroke-width="2"%s/>%s</g>`,
			Num(tx), Num(top), Num(plotBottom), ctx.Theme.Accent(), lineStyle, capStr)
	}

	axisLine := fmt.Sprintf("M%s,%sH%s", Num(left), Num(plotBottom), Num(right))
	if topAxis {
		axisLine += fmt.Sprintf("M%s,%sH%s", Num(left), Num(plotTop-gridLead), Num(right))
	}

	var content strings.Builder
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	content.WriteString(LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, nil))
	PushGroup(&content, "pele-sections", bands.String())
	if excluded.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-excluded" fill="%s">%s</g>`, ctx.Theme.SurfaceAlt(), excluded.String()))
	}
	content.WriteString(fmt.Sprintf(
		`<g class="pele-grid" fill="none"><path d="%s" stroke="%s" stroke-dasharray="1 3"/><path d="%s" stroke="%s"/></g>`,
		grid.String(), ctx.Theme.Border(), axisLine, ctx.Theme.Border()))
	if vertLines.Len() > 0 {
		content.WriteString(fmt.Sprintf(
			`<g class="pele-verts" fill="none" stroke="%s" stroke-width="1.5" stroke-dasharray="4 3">%s</g>`,
			ctx.Theme.Line(), vertLines.String()))
	}
	content.WriteString(today)
	content.WriteString(fmt.Sprintf(`<g class="pele-tasks" font-size="%s">%s</g>`, Num(labelSize), tasksOut.String()))
	content.WriteString(fmt.Sprintf(`<g class="pele-section-labels" font-size="%s">%s</g>`, Num(sectionSize), sectionOut.String()))
	content.WriteString(fmt.Sprintf(`<g class="pele-axis" font-size="%s" fill="%s">%s%s</g>`,
		Num(tickSize), ctx.Theme.Muted(), axisBottom.String(), axisTop.String()))
	if vertLabels.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-vert-labels" font-size="%s">%s</g>`, Num(labelSize), vertLabels.String()))
	}

	svg := ctx.SVGDoc("gantt", width, height, size, gnAcc(model), content.String())
	return Rendered{SVG: svg, Width: width, Height: height, Links: links}, nil
}
