package pele

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

type EmEntityKind uint8

const (
	EmEntityUI EmEntityKind = iota
	EmEntityProcessor
	EmEntityCommand
	EmEntityReadModel
	EmEntityEvent
)

func (k EmEntityKind) String() string {
	switch k {
	case EmEntityUI:
		return "ui"
	case EmEntityProcessor:
		return "processor"
	case EmEntityCommand:
		return "command"
	case EmEntityReadModel:
		return "readmodel"
	case EmEntityEvent:
		return "event"
	default:
		return "event"
	}
}

func (k EmEntityKind) seriesSlot() (int, bool) {
	switch k {
	case EmEntityCommand:
		return 0, true
	case EmEntityEvent:
		return 1, true
	case EmEntityReadModel:
		return 2, true
	case EmEntityProcessor:
		return 6, true
	default:
		return 0, false
	}
}

func emEntityFromKeyword(kw string) EmEntityKind {
	switch kw {
	case "ui":
		return EmEntityUI
	case "pcr", "processor":
		return EmEntityProcessor
	case "rmo", "readmodel":
		return EmEntityReadModel
	case "cmd", "command":
		return EmEntityCommand
	default:
		return EmEntityEvent
	}
}

type EmLaneGroup uint8

const (
	EmLaneTrigger EmLaneGroup = iota
	EmLaneState
	EmLaneStream
)

func (k EmEntityKind) laneGroup() EmLaneGroup {
	switch k {
	case EmEntityUI, EmEntityProcessor:
		return EmLaneTrigger
	case EmEntityCommand, EmEntityReadModel:
		return EmLaneState
	default:
		return EmLaneStream
	}
}

func (g EmLaneGroup) spec() (int, string, string) {
	switch g {
	case EmLaneTrigger:
		return 0, "UI/Automation", "UI/A: "
	case EmLaneState:
		return 100, "Command/Read Model", "C/RM: "
	default:
		return 200, "Events", "Stream: "
	}
}

func (g EmLaneGroup) key() string {
	switch g {
	case EmLaneTrigger:
		return "trigger"
	case EmLaneState:
		return "state"
	default:
		return "stream"
	}
}

type EmLane struct {
	Index     int
	Label     string
	Group     EmLaneGroup
	Namespace string
}

type EmBox struct {
	ID        string
	Kind      EmEntityKind
	Entity    string
	Name      string
	Namespace string
	Reset     bool
	LaneIndex int
	Data      string
	HasData   bool
	DataType  string
}

type EmRelation struct {
	SourceIndex int
	TargetIndex int
	SourceID    string
	TargetID    string
}

type EmNote struct {
	Frame    string
	Text     string
	DataType string
}

type EmSpecification struct {
	Frame string
	Given []string
	When  []string
	Then  []string
}

type EventModelingModel struct {
	Title          string
	AccTitle       string
	AccDescr       string
	Boxes          []EmBox
	Lanes          []EmLane
	Relations      []EmRelation
	Notes          []EmNote
	Specifications []EmSpecification
	Entities       []string
}

func (m *EventModelingModel) DiagramType() DiagramType { return DiagramEventModeling }

// --- Lexer & Parser ---

type emToken uint8

const (
	emTokEventmodeling emToken = iota
	emTokResetframe
	emTokReadmodel
	emTokProcessor
	emTokTimeframe
	emTokCommand
	emTokEntity
	emTokEvent
	emTokJsobj
	emTokFigma
	emTokGiven
	emTokJson
	emTokSalt
	emTokHtml
	emTokText
	emTokData
	emTokNote
	emTokWhen
	emTokThen
	emTokRmo
	emTokCmd
	emTokEvt
	emTokPcr
	emTokUri
	emTokArrow
	emTokGwt
	emTokUi
	emTokMd
	emTokTf
	emTokOpen
	emTokClose
	emTokRf
	emTokTick
	emTokDot
	emTokId
	emTokFrameId
	emTokInline
	emTokBlock
	emTokAccDescr
	emTokAccTitle
	emTokTitle
)

func emTokName(k emToken) string {
	switch k {
	case emTokEventmodeling:
		return "eventmodeling"
	case emTokResetframe:
		return "resetframe"
	case emTokReadmodel:
		return "readmodel"
	case emTokProcessor:
		return "processor"
	case emTokTimeframe:
		return "timeframe"
	case emTokCommand:
		return "command"
	case emTokEntity:
		return "entity"
	case emTokEvent:
		return "event"
	case emTokJsobj:
		return "jsobj"
	case emTokFigma:
		return "figma"
	case emTokGiven:
		return "given"
	case emTokJson:
		return "json"
	case emTokSalt:
		return "salt"
	case emTokHtml:
		return "html"
	case emTokText:
		return "text"
	case emTokData:
		return "data"
	case emTokNote:
		return "note"
	case emTokWhen:
		return "when"
	case emTokThen:
		return "then"
	case emTokRmo:
		return "rmo"
	case emTokCmd:
		return "cmd"
	case emTokEvt:
		return "evt"
	case emTokPcr:
		return "pcr"
	case emTokUri:
		return "uri"
	case emTokArrow:
		return "->>"
	case emTokGwt:
		return "gwt"
	case emTokUi:
		return "ui"
	case emTokMd:
		return "md"
	case emTokTf:
		return "tf"
	case emTokOpen:
		return "[["
	case emTokClose:
		return "]]"
	case emTokRf:
		return "rf"
	case emTokTick:
		return "`"
	case emTokDot:
		return "."
	case emTokId:
		return "EM_ID"
	case emTokFrameId:
		return "EM_FID"
	case emTokInline:
		return "EM_DATA_INLINE"
	case emTokBlock:
		return "EM_DATA_BLOCK"
	case emTokAccDescr:
		return "EM_ACC_DESCR"
	case emTokAccTitle:
		return "EM_ACC_TITLE"
	case emTokTitle:
		return "EM_TITLE"
	default:
		return ""
	}
}

func (k emToken) isTimeFrame() bool  { return k == emTokTf || k == emTokTimeframe }
func (k emToken) isResetFrame() bool { return k == emTokRf || k == emTokResetframe }
func (k emToken) isEntityType() bool {
	switch k {
	case emTokRmo, emTokReadmodel, emTokUi, emTokCmd, emTokCommand, emTokEvt, emTokEvent, emTokPcr, emTokProcessor:
		return true
	}
	return false
}
func (k emToken) isDataType() bool {
	switch k {
	case emTokJson, emTokJsobj, emTokFigma, emTokSalt, emTokUri, emTokMd, emTokHtml, emTokText:
		return true
	}
	return false
}

type emWordSpec struct {
	word string
	tok  emToken
}

var emWords = []emWordSpec{
	{"resetframe", emTokResetframe},
	{"readmodel", emTokReadmodel},
	{"processor", emTokProcessor},
	{"timeframe", emTokTimeframe},
	{"command", emTokCommand},
	{"entity", emTokEntity},
	{"event", emTokEvent},
	{"jsobj", emTokJsobj},
	{"figma", emTokFigma},
	{"given", emTokGiven},
	{"json", emTokJson},
	{"salt", emTokSalt},
	{"html", emTokHtml},
	{"text", emTokText},
	{"data", emTokData},
	{"note", emTokNote},
	{"when", emTokWhen},
	{"then", emTokThen},
	{"rmo", emTokRmo},
	{"cmd", emTokCmd},
	{"evt", emTokEvt},
	{"pcr", emTokPcr},
	{"uri", emTokUri},
}

var emShortWords = []emWordSpec{
	{"gwt", emTokGwt},
	{"ui", emTokUi},
	{"md", emTokMd},
	{"tf", emTokTf},
}

func emScanID(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	first := src[at]
	if first != '_' && !spIsASCIIAlpha(first) {
		return 0, false
	}
	p := at + 1
	for p < len(src) && IsWord(rune(src[p])) {
		p++
	}
	return p, true
}

func emScanFID(src string, at int) (int, bool) {
	if at >= len(src) || !IsDigit(rune(src[at])) {
		return 0, false
	}
	p := at + 1
	maxEnd := at + 3
	if maxEnd > len(src) {
		maxEnd = len(src)
	}
	for p < maxEnd && IsDigit(rune(src[p])) {
		p++
	}
	return p, true
}

func emScanDataInline(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	open := src[at]
	var closeCh byte
	switch open {
	case '{':
		closeCh = '}'
	case '"':
		closeCh = '"'
	case '\'':
		closeCh = '\''
	default:
		return 0, false
	}
	p := at + 1
	lastClose := -1
	for p < len(src) {
		b := src[p]
		if b == '\n' || b == '\r' {
			break
		}
		if b < 128 {
			if b == closeCh {
				lastClose = p + 1
			}
			p++
		} else {
			ch, sz := utf8.DecodeRuneInString(src[p:])
			if IsLineEnd(ch) {
				break
			}
			p += sz
		}
	}
	if lastClose < 0 {
		return 0, false
	}
	return lastClose, true
}

func emScanDataBlock(src string, at int, dead *bool) (int, bool) {
	if *dead || at >= len(src) || src[at] != '{' {
		return 0, false
	}
	p := at + 1
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	cur, ok := ScanNewline(src, p)
	if !ok {
		return 0, false
	}
	for cur < len(src) {
		if src[cur] == '}' {
			after := cur + 1
			if e, ok := ScanNewline(src, after); ok {
				return e, true
			}
			if after == len(src) || isFirstRuneSpace(src[after:]) {
				return after, true
			}
		}
		rel := strings.IndexByte(src[cur:], '\n')
		if rel < 0 {
			break
		}
		cur += rel + 1
	}
	*dead = true
	return 0, false
}

func emScanTitle(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if !strings.HasPrefix(src[p:], "title") {
		return 0, false
	}
	p += 5
	if p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
		for p < len(src) && src[p] != '\n' && src[p] != '\r' {
			if src[p] == '%' && p+1 < len(src) && src[p+1] == '%' {
				break
			}
			p++
		}
		return p, true
	}
	if p < len(src) && IsWord(rune(src[p])) {
		return 0, false
	}
	return p, true
}

func emScanWS(src string, at int) (int, bool) {
	end := SkipSpaces(src, at)
	return end, end > at
}

func emScanMLComment(src string, at int, dead *bool) (int, bool) {
	if *dead || !strings.HasPrefix(src[at:], "/*") {
		return 0, false
	}
	if rel := strings.Index(src[at+2:], "*/"); rel >= 0 {
		return at + 2 + rel + 2, true
	}
	*dead = true
	return 0, false
}

func emScanSLComment(src string, at int) (int, bool) {
	if !strings.HasPrefix(src[at:], "//") {
		return 0, false
	}
	p := at + 2
	for p < len(src) && src[p] != '\n' && src[p] != '\r' {
		p++
	}
	return p, true
}

func emMatchWordWithIDLonger(src string, at int, word string, kind emToken) (emToken, int, bool) {
	if !strings.HasPrefix(src[at:], word) {
		return 0, 0, false
	}
	end := at + len(word)
	if idEnd, ok := emScanID(src, at); ok && idEnd > end {
		return emTokId, idEnd, true
	}
	return kind, end, true
}

func tokenizeEventModeling(src string, origin *SourceMap) (spTokenStream[emToken], *PeleError) {
	tb := spNewTokenBuilder[emToken](src)
	unclosedDescr := false
	blockDead := false
	yamlDead := false
	dirDead := false
	mlDead := false

	n := len(src)
	p := 0
scan:
	for p < n {
		b := src[p]
		if b == 'e' {
			if end, ok := ScanKeyword(src, p, "eventmodeling"); ok {
				if idEnd, idOk := emScanID(src, p); idOk && idEnd > end {
					tb.push(emTokId, p, idEnd)
					p = idEnd
				} else {
					tb.push(emTokEventmodeling, p, end)
					p = end
				}
				continue
			}
		}
		if b >= 'a' && b <= 'z' {
			for _, ws := range emWords {
				if ws.word[0] == b {
					if resolved, end, ok := emMatchWordWithIDLonger(src, p, ws.word, ws.tok); ok {
						tb.push(resolved, p, end)
						p = end
						continue scan
					}
				}
			}
		}
		if b == '-' && strings.HasPrefix(src[p:], "->>") {
			tb.push(emTokArrow, p, p+3)
			p += 3
			continue
		}
		if b >= 'a' && b <= 'z' {
			for _, ws := range emShortWords {
				if ws.word[0] == b {
					if resolved, end, ok := emMatchWordWithIDLonger(src, p, ws.word, ws.tok); ok {
						tb.push(resolved, p, end)
						p = end
						continue scan
					}
				}
			}
		}
		if b == '[' && strings.HasPrefix(src[p:], "[[") {
			tb.push(emTokOpen, p, p+2)
			p += 2
			continue
		}
		if b == ']' && strings.HasPrefix(src[p:], "]]") {
			tb.push(emTokClose, p, p+2)
			p += 2
			continue
		}
		if b == 'r' {
			if resolved, end, ok := emMatchWordWithIDLonger(src, p, "rf", emTokRf); ok {
				tb.push(resolved, p, end)
				p = end
				continue
			}
		}
		if b == '`' {
			tb.push(emTokTick, p, p+1)
			p++
			continue
		}
		if b == '.' {
			tb.push(emTokDot, p, p+1)
			p++
			continue
		}
		if b == ' ' || b == '\t' || b == 'a' {
			if end, ok := spScanAccDescr(src, p, &unclosedDescr); tb.tryPush(emTokAccDescr, end, ok, &p) {
				continue
			}
			if end, ok := spScanAccTitle(src, p); tb.tryPush(emTokAccTitle, end, ok, &p) {
				continue
			}
		}
		if b == ' ' || b == '\t' || (b == 't' && (p == 0 || src[p-1] == '\n')) {
			if end, ok := emScanTitle(src, p); tb.tryPush(emTokTitle, end, ok, &p) {
				continue
			}
		}
		if end, ok := emScanID(src, p); tb.tryPush(emTokId, end, ok, &p) {
			continue
		}
		if end, ok := emScanFID(src, p); tb.tryPush(emTokFrameId, end, ok, &p) {
			continue
		}
		if end, ok := emScanDataInline(src, p); tb.tryPush(emTokInline, end, ok, &p) {
			continue
		}
		if end, ok := emScanDataBlock(src, p, &blockDead); tb.tryPush(emTokBlock, end, ok, &p) {
			continue
		}
		if end, ok := emScanWS(src, p); ok {
			p = end
			continue
		}
		if b == '-' {
			if end, ok := spScanYAMLBlock(src, p, &yamlDead); ok {
				p = end
				continue
			}
		}
		if b == '%' {
			if end, ok := spScanDirective(src, p, &dirDead); ok {
				p = end
				continue
			}
			if end, ok := ScanSingleLineComment(src, p); ok {
				p = end
				continue
			}
		}
		if b == '/' {
			if end, ok := emScanMLComment(src, p, &mlDead); ok {
				p = end
				continue
			}
			if end, ok := emScanSLComment(src, p); ok {
				p = end
				continue
			}
		}
		return spTokenStream[emToken]{}, SyntaxError(DiagramEventModeling, src, p, "", true, origin)
	}
	return tb.finish(), nil
}

type emFrameKind uint8

const (
	emFrameTime emFrameKind = iota
	emFrameReset
)

type emFrameAst struct {
	kind             emFrameKind
	name             string
	modelEntityType  string
	entityIdentifier string
	sourceFrames     []string
	dataReference    string
	dataType         string
	dataInlineValue  string
	hasInline        bool
	offset           int
}

type emDataEntityAst struct {
	name           string
	dataType       string
	dataBlockValue string
}

type emNoteEntityAst struct {
	sourceFrame    string
	dataType       string
	dataBlockValue string
}

type emGwtAst struct {
	sourceFrame     string
	givenStatements []string
	whenStatements  []string
	thenStatements  []string
}

type emAst struct {
	title         string
	accTitle      string
	accDescr      string
	modelEntities []string
	frames        []emFrameAst
	dataEntities  []emDataEntityAst
	noteEntities  []emNoteEntityAst
	gwtEntities   []emGwtAst
}

func parseEventModel(src string, origin *SourceMap) (emAst, *PeleError) {
	tokens, err := tokenizeEventModeling(src, origin)
	if err != nil {
		return emAst{}, err
	}
	r := spNewTokenReader(tokens, DiagramEventModeling, origin, emTokName)
	var ast emAst

	qualifiedName := func() (string, *PeleError) {
		name, err := r.expect(emTokId)
		if err != nil {
			return "", err
		}
		var out strings.Builder
		out.WriteString(name)
		for r.accept(emTokDot) {
			part, err := r.expect(emTokId)
			if err != nil {
				return "", err
			}
			out.WriteByte('.')
			out.WriteString(part)
		}
		return out.String(), nil
	}

	parseEntityType := func() (string, *PeleError) {
		if k, ok := r.kind(); ok && k.isEntityType() {
			return r.take(), nil
		}
		return "", r.fail("an entity type")
	}

	parseDataType := func() (string, *PeleError) {
		if !r.accept(emTokTick) {
			return "", nil
		}
		k, ok := r.kind()
		if !ok || !k.isDataType() {
			return "", r.fail("a data type")
		}
		dt := r.take()
		if _, err := r.expect(emTokTick); err != nil {
			return "", err
		}
		return dt, nil
	}

	parseStatements := func() ([]string, *PeleError) {
		var out []string
		for {
			if _, err := parseEntityType(); err != nil {
				return nil, err
			}
			id, err := r.expect(emTokId)
			if err != nil {
				return nil, err
			}
			out = append(out, id)
			if k, ok := r.kind(); !ok || !k.isEntityType() {
				break
			}
		}
		return out, nil
	}

	if _, err := r.expect(emTokEventmodeling); err != nil {
		return emAst{}, err
	}
	for {
		kind, ok := r.kind()
		if !ok {
			break
		}
		switch {
		case kind == emTokAccDescr:
			ast.accDescr = r.take()
		case kind == emTokAccTitle:
			ast.accTitle = r.take()
		case kind == emTokTitle:
			ast.title = r.take()
		case kind == emTokEntity:
			r.i++
			qn, err := qualifiedName()
			if err != nil {
				return emAst{}, err
			}
			ast.modelEntities = append(ast.modelEntities, qn)
		case kind.isTimeFrame() || kind.isResetFrame():
			fk := emFrameReset
			if kind.isTimeFrame() {
				fk = emFrameTime
			}
			offset := r.tokens.starts[r.i]
			r.i++
			name, err := r.expect(emTokFrameId)
			if err != nil {
				return emAst{}, err
			}
			entType, err := parseEntityType()
			if err != nil {
				return emAst{}, err
			}
			entID, err := qualifiedName()
			if err != nil {
				return emAst{}, err
			}
			var sourceFrames []string
			for r.accept(emTokArrow) {
				sf, err := r.expect(emTokFrameId)
				if err != nil {
					return emAst{}, err
				}
				sourceFrames = append(sourceFrames, sf)
			}
			dataRef := ""
			if r.accept(emTokOpen) {
				id, err := r.expect(emTokId)
				if err != nil {
					return emAst{}, err
				}
				if _, err := r.expect(emTokClose); err != nil {
					return emAst{}, err
				}
				dataRef = id
			}
			dataType := ""
			inlineVal := ""
			hasInline := false
			if r.hasKind(emTokTick) || r.hasKind(emTokInline) {
				dt, err := parseDataType()
				if err != nil {
					return emAst{}, err
				}
				val, err := r.expect(emTokInline)
				if err != nil {
					return emAst{}, err
				}
				dataType = dt
				inlineVal = val
				hasInline = true
			}
			ast.frames = append(ast.frames, emFrameAst{
				kind:             fk,
				name:             name,
				modelEntityType:  entType,
				entityIdentifier: entID,
				sourceFrames:     sourceFrames,
				dataReference:    dataRef,
				dataType:         dataType,
				dataInlineValue:  inlineVal,
				hasInline:        hasInline,
				offset:           offset,
			})
		case kind == emTokData:
			r.i++
			name, err := r.expect(emTokId)
			if err != nil {
				return emAst{}, err
			}
			dt, err := parseDataType()
			if err != nil {
				return emAst{}, err
			}
			blockVal, err := r.expect(emTokBlock)
			if err != nil {
				return emAst{}, err
			}
			ast.dataEntities = append(ast.dataEntities, emDataEntityAst{
				name:           name,
				dataType:       dt,
				dataBlockValue: blockVal,
			})
		case kind == emTokNote:
			r.i++
			sf, err := r.expect(emTokFrameId)
			if err != nil {
				return emAst{}, err
			}
			dt, err := parseDataType()
			if err != nil {
				return emAst{}, err
			}
			blockVal, err := r.expect(emTokBlock)
			if err != nil {
				return emAst{}, err
			}
			ast.noteEntities = append(ast.noteEntities, emNoteEntityAst{
				sourceFrame:    sf,
				dataType:       dt,
				dataBlockValue: blockVal,
			})
		case kind == emTokGwt:
			r.i++
			sf, err := r.expect(emTokFrameId)
			if err != nil {
				return emAst{}, err
			}
			if _, err := r.expect(emTokGiven); err != nil {
				return emAst{}, err
			}
			given, err := parseStatements()
			if err != nil {
				return emAst{}, err
			}
			var when []string
			if r.accept(emTokWhen) {
				when, err = parseStatements()
				if err != nil {
					return emAst{}, err
				}
			}
			if _, err := r.expect(emTokThen); err != nil {
				return emAst{}, err
			}
			then, err := parseStatements()
			if err != nil {
				return emAst{}, err
			}
			ast.gwtEntities = append(ast.gwtEntities, emGwtAst{
				sourceFrame:     sf,
				givenStatements: given,
				whenStatements:  when,
				thenStatements:  then,
			})
		default:
			return emAst{}, r.fail("a frame, an entity, a data block, a note, or a specification")
		}
	}
	return ast, nil
}

func emBlockText(raw string) string {
	open := strings.IndexByte(raw, '{')
	closeIdx := strings.LastIndexByte(raw, '}')
	inner := ""
	if open >= 0 && closeIdx > open {
		inner = raw[open+1 : closeIdx]
	} else if open < 0 && len(raw) >= 2 {
		inner = raw[1 : len(raw)-1]
	}
	clean := strings.ReplaceAll(inner, "\r", "")
	lines := strings.Split(clean, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	indent := math.MaxInt
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		leading := len(line) - len(strings.TrimLeftFunc(line, IsSpace))
		if leading < indent {
			indent = leading
		}
	}
	if indent == math.MaxInt {
		indent = 0
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		cut := indent
		if cut > len(line) {
			cut = len(line)
		}
		out[i] = strings.TrimRightFunc(line[cut:], IsSpace)
	}
	return strings.Join(out, "\n")
}

func buildEventModel(ast emAst, src, title string, origin *SourceMap) (*EventModelingModel, *PeleError) {
	ids := make(map[string]struct{}, len(ast.frames))
	for _, frame := range ast.frames {
		if _, dup := ids[frame.name]; dup {
			loc := Locate(src, frame.offset, origin)
			err := NewPeleError(fmt.Sprintf(`Duplicate event modeling frame ID "%s" on line %d`, frame.name, loc.Line), ErrorSemantic).
				WithDiagramType(DiagramEventModeling)
			err.Line = loc.Line
			return nil, err
		}
		ids[frame.name] = struct{}{}
	}

	dataMap := make(map[string]string, len(ast.dataEntities))
	for _, ent := range ast.dataEntities {
		if _, exists := dataMap[ent.name]; !exists {
			dataMap[ent.name] = ent.dataBlockValue
		}
	}

	laneOf := make(map[string]EmLane)
	nextIdx := make(map[EmLaneGroup]int)
	resolveLane := func(kind EmEntityKind, namespace string) int {
		group := kind.laneGroup()
		key := group.key()
		if namespace != "" {
			key = group.key() + " " + namespace
		}
		if found, ok := laneOf[key]; ok {
			return found.Index
		}
		first, label, prefix := group.spec()
		idx := first
		laneLabel := label
		if namespace != "" {
			cur, ok := nextIdx[group]
			if !ok {
				cur = first + 1
			}
			idx = cur
			nextIdx[group] = cur + 1
			laneLabel = prefix + namespace
		}
		laneOf[key] = EmLane{
			Index:     idx,
			Label:     laneLabel,
			Group:     group,
			Namespace: namespace,
		}
		return idx
	}

	boxes := make([]EmBox, 0, len(ast.frames))
	var relations []EmRelation
	for idx, frame := range ast.frames {
		parts := strings.Split(frame.entityIdentifier, ".")
		ns := ""
		name := frame.entityIdentifier
		if len(parts) == 2 {
			ns = parts[0]
			name = parts[1]
		}
		kind := emEntityFromKeyword(frame.modelEntityType)
		text := ""
		hasData := false
		if frame.hasInline {
			text = emBlockText(frame.dataInlineValue)
			hasData = true
		}
		if frame.dataReference != "" {
			if block, ok := dataMap[frame.dataReference]; ok {
				text = emBlockText(block)
				hasData = true
			}
		}
		laneIdx := resolveLane(kind, ns)
		reset := frame.kind == emFrameReset
		boxes = append(boxes, EmBox{
			ID:        frame.name,
			Kind:      kind,
			Entity:    frame.entityIdentifier,
			Name:      name,
			Namespace: ns,
			Reset:     reset,
			LaneIndex: laneIdx,
			Data:      text,
			HasData:   hasData,
			DataType:  frame.dataType,
		})

		if len(frame.sourceFrames) > 0 {
			wanted := make(map[string]struct{}, len(frame.sourceFrames))
			for _, sf := range frame.sourceFrames {
				wanted[sf] = struct{}{}
			}
			for srcIdx, srcBox := range boxes {
				if _, ok := wanted[srcBox.ID]; ok {
					relations = append(relations, EmRelation{
						SourceIndex: srcIdx,
						TargetIndex: idx,
						SourceID:    srcBox.ID,
						TargetID:    frame.name,
					})
				}
			}
		} else if idx > 0 && !reset {
			for i := idx - 1; i >= 0; i-- {
				if boxes[i].LaneIndex != laneIdx {
					relations = append(relations, EmRelation{
						SourceIndex: i,
						TargetIndex: idx,
						SourceID:    boxes[i].ID,
						TargetID:    frame.name,
					})
					break
				}
			}
		}
	}

	lanes := make([]EmLane, 0, len(laneOf))
	for _, l := range laneOf {
		lanes = append(lanes, l)
	}
	sort.Slice(lanes, func(i, j int) bool { return lanes[i].Index < lanes[j].Index })

	resolvedTitle := ""
	if ast.title != "" {
		resolvedTitle = TitleValue(ast.title)
	}
	if resolvedTitle == "" {
		resolvedTitle = title
	}
	accTitle := ""
	if ast.accTitle != "" {
		accTitle = TrimAccTitle(AccTitleValue(ast.accTitle))
	}
	accDescr := ""
	if ast.accDescr != "" {
		accDescr = CollapseNewlineWS(AccDescrValue(ast.accDescr))
	}

	notes := make([]EmNote, len(ast.noteEntities))
	for i, n := range ast.noteEntities {
		notes[i] = EmNote{
			Frame:    n.sourceFrame,
			Text:     emBlockText(n.dataBlockValue),
			DataType: n.dataType,
		}
	}
	specs := make([]EmSpecification, len(ast.gwtEntities))
	for i, g := range ast.gwtEntities {
		specs[i] = EmSpecification{
			Frame: g.sourceFrame,
			Given: g.givenStatements,
			When:  g.whenStatements,
			Then:  g.thenStatements,
		}
	}

	return &EventModelingModel{
		Title:          resolvedTitle,
		AccTitle:       accTitle,
		AccDescr:       accDescr,
		Boxes:          boxes,
		Lanes:          lanes,
		Relations:      relations,
		Notes:          notes,
		Specifications: specs,
		Entities:       ast.modelEntities,
	}, nil
}

// --- Renderer ---

const (
	emBoxPadX     = 12.0
	emBoxPadY     = 10.0
	emBoxMinWidth = 96.0
	emBoxGap      = 16.0
	emStagger     = 80.0
	emLanePad     = 12.0
	emLaneGap     = 8.0
	emDataColumns = 48
	emNoteColumns = 80
	emCardGap     = 8.0
	emRailGap     = 8.0
	emCardMin     = 120.0
	emArrowRoom   = 20.0
)

type emPlaced struct {
	boxIdx int
	name   Label
	data   []string
	x, y   float64
	w, h   float64
}

type emBand struct {
	lane  *EmLane
	label Label
	right float64
	y, h  float64
}

func emHardWrap(text string, columns int) []string {
	var out []string
	for _, line := range strings.Split(DecodeEntities(text), "\n") {
		chars := []rune(line)
		if len(chars) <= columns {
			out = append(out, line)
			continue
		}
		for i := 0; i < len(chars); i += columns {
			end := i + columns
			if end > len(chars) {
				end = len(chars)
			}
			out = append(out, string(chars[i:end]))
		}
	}
	return out
}

func emLinesSVG(rows []string, x, y, step float64, attrs string) string {
	var body strings.Builder
	for i, row := range rows {
		if row != "" {
			body.WriteString(fmt.Sprintf(`<tspan x="%s" y="%s">%s</tspan>`, Num(x), Num(y+float64(i)*step), Esc(row)))
		}
	}
	if body.Len() == 0 {
		return ""
	}
	return fmt.Sprintf(`<text%s xml:space="preserve">%s</text>`, attrs, body.String())
}

func emWidest(rows []string, measurer TextMeasurer, fontSize float64, style TextStyle) float64 {
	best := 0.0
	for _, row := range rows {
		if w := measurer.Width(row, fontSize, style); w > best {
			best = w
		}
	}
	return best
}

func (m *EventModelingModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return TurnToFit(ctx.Options, func(down bool) Rendered {
		if down {
			return m.drawVertical(ctx)
		}
		return m.drawHorizontal(ctx)
	}), nil
}

func (m *EventModelingModel) drawHorizontal(ctx *RenderContext) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	nameSize := math.Round(size * 0.875)
	small := math.Round(size * 0.8125)
	mono := math.Round(size * 0.75)
	monoStep := math.Round(mono * 1.4)
	smallStep := math.Round(small * 1.5)
	pad := spOptFloat(ctx.Options.Padding, 8.0)
	rounded := ctx.Theme.RoundedStandalone()

	bands := make([]emBand, len(m.Lanes))
	bandPos := make(map[int]int, len(m.Lanes))
	labelColumn := 0.0
	for pos := range m.Lanes {
		lane := &m.Lanes[pos]
		lbl := LayoutLabel(lane.Label, false, ctx.Measurer, small, 4000.0, TextStyleBold, nil, nil)
		if lbl.Width > labelColumn {
			labelColumn = lbl.Width
		}
		bandPos[lane.Index] = pos
		bands[pos] = emBand{
			lane:  lane,
			label: lbl,
			right: math.Inf(-1),
		}
	}
	labelColumn += 2.0 * emLanePad

	placed := make([]emPlaced, 0, len(m.Boxes))
	for boxIdx := range m.Boxes {
		b := &m.Boxes[boxIdx]
		bPos := bandPos[b.LaneIndex]
		name := LayoutLabel(b.Name, false, ctx.Measurer, nameSize, 4000.0, TextStyleBold, nil, nil)
		var data []string
		if b.HasData {
			data = emHardWrap(b.Data, emDataColumns)
		}
		w := math.Max(emBoxMinWidth, math.Max(name.Width, emWidest(data, ctx.Measurer, mono, TextStyleMono))+2.0*emBoxPadX)
		h := 2.0*emBoxPadY + name.Height
		if len(data) > 0 {
			h += 6.0 + float64(len(data))*monoStep
		}
		x := 0.0
		if len(placed) > 0 {
			prev := placed[len(placed)-1]
			stagger := prev.x + math.Max(prev.w/2.0, prev.w-emStagger)
			prevLane := m.Boxes[prev.boxIdx].LaneIndex
			if prevLane == b.LaneIndex {
				x = bands[bPos].right + emBoxGap
			} else {
				x = math.Max(stagger, bands[bPos].right+emBoxGap)
			}
		}
		bands[bPos].right = x + w
		if h > bands[bPos].h {
			bands[bPos].h = h
		}
		placed = append(placed, emPlaced{
			boxIdx: boxIdx,
			name:   name,
			data:   data,
			x:      x,
			w:      w,
			h:      h,
		})
	}

	contentRight := 0.0
	for _, p := range placed {
		if p.x+p.w > contentRight {
			contentRight = p.x + p.w
		}
	}
	laneWidth := labelColumn + contentRight + emLanePad

	title := LayoutLabel(m.Title, false, ctx.Measurer, size, 4000.0, TextStyleBold, nil, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	left := pad
	top := pad + titleHeight

	y := top
	var lanesSVG strings.Builder
	laneLabelAttrs := fmt.Sprintf(` class="pele-cluster-label" font-size="%s" font-weight="%s" fill="%s"`,
		Num(small), ctx.Theme.HeadingWeight(), ctx.Theme.Muted())
	for i := range bands {
		band := &bands[i]
		band.y = y
		band.h += 2.0 * emLanePad
		lanesSVG.WriteString(fmt.Sprintf(
			`<g class="pele-cluster pele-em-lane" data-id="%s"><rect %s fill="%s"%s/>%s</g>`,
			EscText(band.lane.Label),
			RectBox(left, y, laneWidth, band.h),
			ctx.Theme.Surface(), rounded,
			LabelSVG(&band.label, left+emLanePad+band.label.Width/2.0, y+band.h/2.0, laneLabelAttrs, ctx.Theme, nil),
		))
		y += band.h + emLaneGap
	}
	bottom := top
	if len(bands) > 0 {
		bottom = y - emLaneGap
	}

	var nodesSVG strings.Builder
	nameAttrs := fmt.Sprintf(` class="pele-label" font-size="%s" font-weight="%s"`, Num(nameSize), ctx.Theme.HeadingWeight())
	dataAttrs := fmt.Sprintf(` class="pele-em-data" font-family="%s" font-size="%s"`, ctx.Theme.FontMono(), Num(mono))
	for i := range placed {
		item := &placed[i]
		b := &m.Boxes[item.boxIdx]
		band := &bands[bandPos[b.LaneIndex]]
		item.x += left + labelColumn
		item.y = band.y + (band.h-item.h)/2.0
		frame := RectBox(item.x, item.y, item.w, item.h)
		var shape string
		if slot, ok := b.Kind.seriesSlot(); !ok {
			shape = fmt.Sprintf(`<rect %s fill="%s" stroke="%s"%s/>`, frame, ctx.Theme.Bg(), ctx.Theme.Border(), rounded)
		} else {
			color := ctx.Theme.SeriesColor(slot, ctx.Palette)
			shape = fmt.Sprintf(`<rect %s fill="%s"%s/><rect %s fill="%s" fill-opacity="0.22" stroke="%s"%s/>`,
				frame, ctx.Theme.Bg(), rounded, frame, color, color, rounded)
		}
		nameY := item.y + emBoxPadY + item.name.Height/2.0
		text := LabelSVG(&item.name, item.x+item.w/2.0, nameY, nameAttrs, ctx.Theme, nil) +
			emLinesSVG(item.data, item.x+emBoxPadX, item.y+emBoxPadY+item.name.Height+6.0+monoStep/2.0+mono*0.35, monoStep, dataAttrs)
		resetCls := ""
		if b.Reset {
			resetCls = " pele-em-reset"
		}
		nodesSVG.WriteString(fmt.Sprintf(
			`<g class="pele-node pele-em-%s%s" data-id="%s">%s%s</g>`,
			b.Kind.String(), resetCls, EscText(b.ID), shape, text,
		))
	}

	var edgesSVG strings.Builder
	trim := MarkerTrim("arrow_point")
	for _, rel := range m.Relations {
		if rel.SourceIndex == rel.TargetIndex {
			continue
		}
		s := &placed[rel.SourceIndex]
		t := &placed[rel.TargetIndex]
		sBox := &m.Boxes[rel.SourceIndex]
		tBox := &m.Boxes[rel.TargetIndex]
		var d, head string
		if sBox.LaneIndex == tBox.LaneIndex {
			forward := t.x >= s.x
			sx := s.x
			tx := t.x + t.w
			if forward {
				sx = s.x + s.w
				tx = t.x
			}
			sy := s.y + s.h/2.0
			ty := t.y + t.h/2.0
			dir := -1.0
			if tx >= sx {
				dir = 1.0
			}
			d = fmt.Sprintf("M%s,%sL%s,%s", Num(sx), Num(sy), Num(tx-dir*trim), Num(ty))
			head = Marker("arrow_point", tx, ty, dir, 0.0, ctx.Theme.Line(), "none")
		} else {
			goingDown := t.y > s.y
			from := math.Max(s.x, t.x)
			to := math.Min(s.x+s.w, t.x+t.w)
			inset := func(w float64) float64 { return math.Min(24.0, w/4.0) }
			var sx, tx float64
			if to-from >= 16.0 {
				sx = (from + to) / 2.0
				tx = sx
			} else if t.x > s.x {
				sx = s.x + s.w - inset(s.w)
				tx = t.x + inset(t.w)
			} else {
				sx = s.x + inset(s.w)
				tx = t.x + t.w - inset(t.w)
			}
			sy := s.y
			ty := t.y + t.h
			dir := -1.0
			if goingDown {
				sy = s.y + s.h
				ty = t.y
				dir = 1.0
			}
			end := ty - dir*trim
			mid := (sy + end) / 2.0
			if math.Abs(sx-tx) < 1e-12 {
				d = fmt.Sprintf("M%s,%sV%s", Num(sx), Num(sy), Num(end))
			} else {
				d = fmt.Sprintf("M%s,%sC%s,%s %s,%s %s,%s", Num(sx), Num(sy), Num(sx), Num(mid), Num(tx), Num(mid), Num(tx), Num(end))
			}
			head = Marker("arrow_point", tx, ty, 0.0, dir, ctx.Theme.Line(), "none")
		}
		edgesSVG.WriteString(fmt.Sprintf(
			`<g class="pele-edge" data-id="%s-%s"><path d="%s" fill="none" stroke="%s"/>%s</g>`,
			EscText(rel.SourceID), EscText(rel.TargetID), d, ctx.Theme.Line(), head,
		))
	}

	names := make(map[string]string, len(m.Boxes))
	for _, b := range m.Boxes {
		names[b.ID] = b.Name
	}
	var cardsSVG strings.Builder
	cardsRight := 0.0
	cardHeadAttrs := fmt.Sprintf(` font-size="%s" font-weight="%s"`, Num(small), ctx.Theme.HeadingWeight())
	cardBodyAttrs := fmt.Sprintf(` font-size="%s"`, Num(small))
	pushCard := func(kind, heading, frame string, rows []string) {
		headText := fmt.Sprintf("%s · %s", heading, frame)
		if n, ok := names[frame]; ok {
			headText = fmt.Sprintf("%s · %s %s", heading, frame, n)
		}
		head := LayoutLabel(headText, false, ctx.Measurer, small, 4000.0, TextStyleBold, nil, nil)
		w := math.Max(head.Width, emWidest(rows, ctx.Measurer, small, TextStyleNone)) + 2.0*emBoxPadX
		h := 2.0*emBoxPadY + head.Height + float64(len(rows))*smallStep
		cy := bottom
		if cardsSVG.Len() > 0 || len(bands) > 0 {
			cy += emCardGap
		}
		cardsSVG.WriteString(fmt.Sprintf(
			`<g class="pele-em-%s" data-id="%s"><rect %s fill="%s" stroke="%s"%s/>%s%s</g>`,
			kind, EscText(frame), RectBox(left, cy, w, h), ctx.Theme.Bg(), ctx.Theme.Border(), rounded,
			LabelSVG(&head, left+emBoxPadX+head.Width/2.0, cy+emBoxPadY+head.Height/2.0, cardHeadAttrs, ctx.Theme, nil),
			emLinesSVG(rows, left+emBoxPadX, cy+emBoxPadY+head.Height+smallStep/2.0+small*0.35, smallStep, cardBodyAttrs),
		))
		bottom = cy + h
		if w > cardsRight {
			cardsRight = w
		}
	}
	for _, note := range m.Notes {
		pushCard("note", "Note", note.Frame, emHardWrap(note.Text, emNoteColumns))
	}
	for _, spec := range m.Specifications {
		rows := []string{"Given  " + strings.Join(spec.Given, ", ")}
		if len(spec.When) > 0 {
			rows = append(rows, "When  "+strings.Join(spec.When, ", "))
		}
		rows = append(rows, "Then  "+strings.Join(spec.Then, ", "))
		var wrapped []string
		for _, r := range rows {
			wrapped = append(wrapped, emHardWrap(r, emNoteColumns)...)
		}
		pushCard("specification", "Given / When / Then", spec.Frame, wrapped)
	}

	width := cardsRight
	if len(bands) > 0 && laneWidth > width {
		width = laneWidth
	}
	if title.Width > width {
		width = title.Width
	}
	totalWidth := math.Ceil(width + 2.0*pad)
	totalHeight := math.Ceil(bottom + pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	content := LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, nil) +
		lanesSVG.String() + edgesSVG.String() + nodesSVG.String() + cardsSVG.String()
	return ctx.FinishPlain("eventmodeling", totalWidth, totalHeight, size, Accessible{
		AccTitle: m.AccTitle,
		AccDescr: m.AccDescr,
	}, content)
}

type emVPlaced struct {
	y, h, w float64
	index   int
	lane    float64
}

func (m *EventModelingModel) drawVertical(ctx *RenderContext) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	small := math.Round(size * 0.875)
	mono := math.Round(size * 0.75)
	pad := spOptFloat(ctx.Options.Padding, 8.0)
	rounded := ctx.Theme.RoundedStandalone()
	room := math.Max(160.0, spOptFloat(ctx.Options.MaxWidth, 320.0)-2.0*pad)

	laneLabels := make(map[int]string, len(m.Lanes))
	for _, l := range m.Lanes {
		laneLabels[l.Index] = l.Label
	}
	type runRange struct {
		target   int
		from, to int
	}
	runs := make(map[int][2]int)
	passed := make(map[int]bool)
	for _, rel := range m.Relations {
		s := rel.SourceIndex
		t := rel.TargetIndex
		if s == t {
			continue
		}
		diff := s - t
		if diff < 0 {
			diff = -diff
		}
		if diff < 2 {
			mx := s
			if t > mx {
				mx = t
			}
			passed[mx] = true
			continue
		}
		if cur, ok := runs[t]; ok {
			if s < cur[0] {
				cur[0] = s
			}
			if s > cur[1] {
				cur[1] = s
			}
			runs[t] = cur
		} else {
			lo, hi := s, t
			if lo > hi {
				lo, hi = hi, lo
			}
			runs[t] = [2]int{lo, hi}
		}
	}
	sortedRuns := make([]runRange, 0, len(runs))
	for t, r := range runs {
		sortedRuns = append(sortedRuns, runRange{target: t, from: r[0], to: r[1]})
	}
	sort.Slice(sortedRuns, func(i, j int) bool {
		if sortedRuns[i].from != sortedRuns[j].from {
			return sortedRuns[i].from < sortedRuns[j].from
		}
		return sortedRuns[i].target < sortedRuns[j].target
	})
	railOf := make(map[int]int)
	var railEnds []int
	for _, rr := range sortedRuns {
		rail := -1
		for idx, end := range railEnds {
			if end < rr.from {
				railEnds[idx] = rr.to
				rail = idx
				break
			}
		}
		if rail < 0 {
			rail = len(railEnds)
			railEnds = append(railEnds, rr.to)
		}
		railOf[rr.target] = rail
	}

	extraRails := len(railEnds) - 1
	if extraRails < 0 {
		extraRails = 0
	}
	gutter := 24.0 + emRailGap*float64(extraRails)
	cardWidth := math.Max(emCardMin, room-gutter)
	textRoom := cardWidth - 2.0*emBoxPadX
	title := LayoutLabel(m.Title, false, ctx.Measurer, size, room, TextStyleBold, nil, nil)
	y := pad
	if title.Height > 0 {
		y += title.Height + 12.0
	}
	bottom := pad + title.Height
	width := math.Max(title.Width, cardWidth+gutter)
	var nodesSVG, edgesSVG, cardsSVG strings.Builder
	placed := make([]emVPlaced, 0, len(m.Boxes))

	laneAttrs := fmt.Sprintf(` class="pele-cluster-label" font-size="%s" font-weight="%s" fill="%s"`,
		Num(small), ctx.Theme.HeadingWeight(), ctx.Theme.Muted())
	nameAttrs := fmt.Sprintf(` class="pele-label" font-size="%s" font-weight="%s"`, Num(small), ctx.Theme.HeadingWeight())
	dataAttrs := fmt.Sprintf(` class="pele-em-data" font-family="%s" font-size="%s"`, ctx.Theme.FontMono(), Num(mono))

	for idx := range m.Boxes {
		b := &m.Boxes[idx]
		laneText := laneLabels[b.LaneIndex]
		laneRoom := textRoom
		if passed[idx] {
			laneRoom -= emArrowRoom
		}
		lane := BreakLabel(LayoutLabel(laneText, false, ctx.Measurer, small, laneRoom, TextStyleBold, nil, nil), ctx.Measurer, laneRoom)
		name := LayoutLabel(b.Name, false, ctx.Measurer, small, textRoom-36.0, TextStyleBold, nil, nil)
		var dataLbl *Label
		if b.HasData {
			dl := LiteralLabel(DecodeEntities(b.Data), ctx.Measurer, mono, textRoom, TextStyleMono)
			dataLbl = &dl
		}
		dataW := 0.0
		dataH := 0.0
		if dataLbl != nil {
			dataW = dataLbl.Width
			dataH = dataLbl.Height + 6.0
		}
		w := math.Max(cardWidth, math.Max(lane.Width+2.0*emBoxPadX, math.Max(name.Width+2.0*emBoxPadX+36.0, dataW+2.0*emBoxPadX)))
		headH := lane.Height + 12.0
		h := 2.0*emBoxPadY + name.Height + dataH
		cy := y + headH
		frame := RectBox(pad, cy, w, h)
		overlay := ""
		if slot, ok := b.Kind.seriesSlot(); ok {
			color := ctx.Theme.SeriesColor(slot, ctx.Palette)
			overlay = fmt.Sprintf(`<rect %s fill="%s" fill-opacity="0.22" stroke="%s"%s/>`, frame, color, color, rounded)
		}
		dataSVG := ""
		if dataLbl != nil {
			rows := make([]string, len(dataLbl.Lines))
			for li, l := range dataLbl.Lines {
				var sb strings.Builder
				for _, sp := range l {
					sb.WriteString(sp.Text)
				}
				rows[li] = sb.String()
			}
			dataSVG = emLinesSVG(rows, pad+emBoxPadX, cy+emBoxPadY+name.Height+6.0+dataLbl.LineHeight/2.0+mono*0.35, dataLbl.LineHeight, dataAttrs)
		}
		resetCls := ""
		if b.Reset {
			resetCls = " pele-em-reset"
		}
		nodesSVG.WriteString(fmt.Sprintf(
			`<g class="pele-cluster pele-em-lane" data-id="%s">%s<g class="pele-node pele-em-%s%s" data-id="%s"><rect %s fill="%s" stroke="%s"%s/>%s%s<text class="pele-em-frame" %s text-anchor="end" font-size="%s" fill="%s">%s</text>%s</g></g>`,
			EscText(laneText), LeftLabelSVG(&lane, pad+emBoxPadX, y, laneAttrs, ctx.Theme),
			b.Kind.String(), resetCls, EscText(b.ID),
			frame, ctx.Theme.Bg(), ctx.Theme.Border(), rounded, overlay,
			LabelSVG(&name, pad+emBoxPadX+name.Width/2.0, cy+emBoxPadY+name.Height/2.0, nameAttrs, ctx.Theme, nil),
			XYAttrs(pad+w-emBoxPadX, cy+emBoxPadY+small), Num(mono), ctx.Theme.Muted(), Esc(b.ID), dataSVG,
		))
		placed = append(placed, emVPlaced{y: cy, h: h, w: w, index: idx, lane: lane.Width})
		if w+gutter > width {
			width = w + gutter
		}
		bottom = cy + h
		y = bottom + 28.0
	}

	trim := MarkerTrim("arrow_point")
	for _, rel := range m.Relations {
		if rel.SourceIndex == rel.TargetIndex {
			continue
		}
		s := placed[rel.SourceIndex]
		t := placed[rel.TargetIndex]
		goingDown := t.y > s.y
		dir := -1.0
		sy := s.y
		ty := t.y + t.h
		if goingDown {
			dir = 1.0
			sy = s.y + s.h
			ty = t.y
		}
		diff := s.index - t.index
		if diff < 0 {
			diff = -diff
		}
		var d, head string
		if diff == 1 {
			laneW := s.lane
			if goingDown {
				laneW = t.lane
			}
			cx := pad + math.Max(math.Min(s.w, t.w)/2.0, emBoxPadX+laneW+16.0)
			d = fmt.Sprintf("M%s,%sV%s", Num(cx), Num(sy), Num(ty-dir*trim))
			head = Marker("arrow_point", cx, ty, 0.0, dir, ctx.Theme.Line(), "none")
		} else {
			rail := pad + width - gutter + 12.0 + emRailGap*float64(railOf[rel.TargetIndex])
			from := s.y + s.h/2.0 - 5.0
			to := t.y + t.h/2.0 + 5.0
			d = fmt.Sprintf("M%s,%sH%sV%sH%s", Num(pad+s.w), Num(from), Num(rail), Num(to), Num(pad+t.w+trim))
			head = Marker("arrow_point", pad+t.w, to, -1.0, 0.0, ctx.Theme.Line(), "none")
		}
		edgesSVG.WriteString(fmt.Sprintf(
			`<g class="pele-edge" data-id="%s-%s"><path d="%s" fill="none" stroke="%s"/>%s</g>`,
			EscText(rel.SourceID), EscText(rel.TargetID), d, ctx.Theme.Line(), head,
		))
	}

	names := make(map[string]string, len(m.Boxes))
	for _, b := range m.Boxes {
		names[b.ID] = b.Name
	}
	cardHeadAttrs := fmt.Sprintf(` font-size="%s" font-weight="%s"`, Num(small), ctx.Theme.HeadingWeight())
	cardBodyAttrs := fmt.Sprintf(` font-size="%s"`, Num(small))
	pushCard := func(kind, heading, frame, raw string) {
		headText := fmt.Sprintf("%s · %s", heading, frame)
		if n, ok := names[frame]; ok {
			headText = fmt.Sprintf("%s · %s %s", heading, frame, n)
		}
		head := LayoutLabel(headText, false, ctx.Measurer, small, textRoom, TextStyleBold, nil, nil)
		body := LiteralLabel(DecodeEntities(raw), ctx.Measurer, small, textRoom, TextStyleNone)
		w := math.Max(cardWidth, math.Max(head.Width+2.0*emBoxPadX, body.Width+2.0*emBoxPadX))
		h := 2.0*emBoxPadY + head.Height + body.Height
		rows := make([]string, len(body.Lines))
		for li, l := range body.Lines {
			var sb strings.Builder
			for _, sp := range l {
				sb.WriteString(sp.Text)
			}
			rows[li] = sb.String()
		}
		cardsSVG.WriteString(fmt.Sprintf(
			`<g class="pele-em-%s" data-id="%s"><rect %s fill="%s" stroke="%s"%s/>%s%s</g>`,
			kind, EscText(frame), RectBox(pad, y, w, h), ctx.Theme.Bg(), ctx.Theme.Border(), rounded,
			LabelSVG(&head, pad+emBoxPadX+head.Width/2.0, y+emBoxPadY+head.Height/2.0, cardHeadAttrs, ctx.Theme, nil),
			emLinesSVG(rows, pad+emBoxPadX, y+emBoxPadY+head.Height+body.LineHeight/2.0+small*0.35, body.LineHeight, cardBodyAttrs),
		))
		bottom = y + h
		y = bottom + emCardGap
		if w > width {
			width = w
		}
	}
	for _, note := range m.Notes {
		pushCard("note", "Note", note.Frame, note.Text)
	}
	for _, spec := range m.Specifications {
		rows := []string{"Given  " + strings.Join(spec.Given, ", ")}
		if len(spec.When) > 0 {
			rows = append(rows, "When  "+strings.Join(spec.When, ", "))
		}
		rows = append(rows, "Then  "+strings.Join(spec.Then, ", "))
		pushCard("specification", "Given / When / Then", spec.Frame, strings.Join(rows, "\n"))
	}

	totalWidth := math.Ceil(width + 2.0*pad)
	totalHeight := math.Ceil(bottom + pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	content := LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, nil) +
		edgesSVG.String() + nodesSVG.String() + cardsSVG.String()
	return ctx.FinishPlain("eventmodeling", totalWidth, totalHeight, size, Accessible{
		AccTitle: m.AccTitle,
		AccDescr: m.AccDescr,
	}, content)
}

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramEventModeling,
		Section: "eventmodeling",
		Keep:    true,
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			ast, err := parseEventModel(src, ctx.Origin)
			if err != nil {
				return nil, err
			}
			return buildEventModel(ast, src, ctx.Title, ctx.Origin)
		},
	})
}
