package pele

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

type WardleyStrategy uint8

const (
	WardleyStrategyNone WardleyStrategy = iota
	WardleyStrategyBuild
	WardleyStrategyBuy
	WardleyStrategyOutsource
	WardleyStrategyMarket
)

func (s WardleyStrategy) String() string {
	switch s {
	case WardleyStrategyBuild:
		return "build"
	case WardleyStrategyBuy:
		return "buy"
	case WardleyStrategyOutsource:
		return "outsource"
	case WardleyStrategyMarket:
		return "market"
	default:
		return ""
	}
}

func wardleyStrategyFromStr(s string) WardleyStrategy {
	switch s {
	case "build":
		return WardleyStrategyBuild
	case "buy":
		return WardleyStrategyBuy
	case "outsource":
		return WardleyStrategyOutsource
	case "market":
		return WardleyStrategyMarket
	default:
		return WardleyStrategyNone
	}
}

type WardleyFlow uint8

const (
	WardleyFlowNone WardleyFlow = iota
	WardleyFlowForward
	WardleyFlowBackward
	WardleyFlowBidirectional
)

type WardleyNodeClass uint8

const (
	WardleyClassNone WardleyNodeClass = iota
	WardleyClassAnchor
	WardleyClassComponent
	WardleyClassPipelineComponent
)

type WardleyCoord struct {
	X float64
	Y float64
}

type WardleySize struct {
	Width  float64
	Height float64
}

type WardleyNode struct {
	ID               string
	Label            string
	X                *float64
	Y                *float64
	ClassName        WardleyNodeClass
	LabelOffsetX     *float64
	LabelOffsetY     *float64
	InPipeline       bool
	IsPipelineParent bool
	Inertia          *bool
	SourceStrategy   WardleyStrategy
}

type WardleyLink struct {
	Source string
	Target string
	Dashed bool
	Label  string
	Flow   WardleyFlow
}

type WardleyTrend struct {
	NodeID  string
	TargetX float64
	TargetY float64
}

type WardleyPipeline struct {
	NodeID       string
	ComponentIDs []string
}

type WardleyAnnotation struct {
	Number      float64
	Coordinates []WardleyCoord
	Text        string
}

type WardleyNote struct {
	Text string
	X    float64
	Y    float64
}

type WardleyForce struct {
	Name string
	X    float64
	Y    float64
}

type WardleyAxesConfig struct {
	XLabel          string
	YLabel          string
	Stages          []string
	StageBoundaries []float64
}

type WardleyBuildResult struct {
	Nodes          []WardleyNode
	Links          []WardleyLink
	Trends         []WardleyTrend
	Pipelines      []WardleyPipeline
	Annotations    []WardleyAnnotation
	Notes          []WardleyNote
	Accelerators   []WardleyForce
	Deaccelerators []WardleyForce
	AnnotationsBox *WardleyCoord
	Axes           WardleyAxesConfig
	Size           *WardleySize
}

type WardleyModel struct {
	Title    string
	AccTitle string
	AccDescr string
	Data     WardleyBuildResult
}

func (m *WardleyModel) DiagramType() DiagramType { return DiagramWardley }

// --- Lexer & Parser ---

type wardleyTok uint8

const (
	wTokLBracket wardleyTok = iota
	wTokComma
	wTokRBracket
	wTokAt
	wTokSlash
	wTokLParen
	wTokRParen
	wTokMinus
	wTokLBrace
	wTokRBrace
	wTokNumber
	wTokArrow
	wTokLinkPort
	wTokLinkArrow
	wTokLinkLabel
	wTokStrategy
	wTokWardley
	wTokSize
	wTokEvolution
	wTokAnchor
	wTokComponent
	wTokLabel
	wTokInertia
	wTokEvolve
	wTokPipeline
	wTokNote
	wTokAnnotations
	wTokAnnotation
	wTokAccelerator
	wTokDeaccelerator
	wTokName
	wTokAccDescr
	wTokAccTitle
	wTokTitle
	wTokInt
	wTokString
	wTokId
	wTokNewline
)

func wardleyTokName(k wardleyTok) string {
	switch k {
	case wTokLBracket:
		return "["
	case wTokComma:
		return ","
	case wTokRBracket:
		return "]"
	case wTokAt:
		return "@"
	case wTokSlash:
		return "/"
	case wTokLParen:
		return "("
	case wTokRParen:
		return ")"
	case wTokMinus:
		return "-"
	case wTokLBrace:
		return "{"
	case wTokRBrace:
		return "}"
	case wTokNumber:
		return "WARDLEY_NUMBER"
	case wTokArrow:
		return "ARROW"
	case wTokLinkPort:
		return "LINK_PORT"
	case wTokLinkArrow:
		return "LINK_ARROW"
	case wTokLinkLabel:
		return "LINK_LABEL"
	case wTokStrategy:
		return "STRATEGY"
	case wTokWardley:
		return "KW_WARDLEY"
	case wTokSize:
		return "KW_SIZE"
	case wTokEvolution:
		return "KW_EVOLUTION"
	case wTokAnchor:
		return "KW_ANCHOR"
	case wTokComponent:
		return "KW_COMPONENT"
	case wTokLabel:
		return "KW_LABEL"
	case wTokInertia:
		return "KW_INERTIA"
	case wTokEvolve:
		return "KW_EVOLVE"
	case wTokPipeline:
		return "KW_PIPELINE"
	case wTokNote:
		return "KW_NOTE"
	case wTokAnnotations:
		return "KW_ANNOTATIONS"
	case wTokAnnotation:
		return "KW_ANNOTATION"
	case wTokAccelerator:
		return "KW_ACCELERATOR"
	case wTokDeaccelerator:
		return "KW_DEACCELERATOR"
	case wTokName:
		return "NAME_WITH_SPACES"
	case wTokAccDescr:
		return "ACC_DESCR"
	case wTokAccTitle:
		return "ACC_TITLE"
	case wTokTitle:
		return "TITLE"
	case wTokInt:
		return "INT"
	case wTokString:
		return "STRING"
	case wTokId:
		return "ID"
	case wTokNewline:
		return "NEWLINE"
	default:
		return ""
	}
}

type wardleyDigitCache struct {
	from int
	end  int
}

func (c *wardleyDigitCache) runEnd(src string, p int) int {
	if p < c.from || p >= c.end {
		c.from = p
		e := p
		for e < len(src) && IsDigit(rune(src[e])) {
			e++
		}
		c.end = e
	}
	return c.end
}

func (c *wardleyDigitCache) scanNumber(src string, p int) (int, bool) {
	end := c.runEnd(src, p)
	if end == p || end >= len(src) || src[end] != '.' {
		return 0, false
	}
	stop := end + 1
	for stop < len(src) && IsDigit(rune(src[stop])) {
		stop++
	}
	if stop > end+1 {
		return stop, true
	}
	return 0, false
}

func (c *wardleyDigitCache) scanInt(src string, p int) (int, bool) {
	if p >= len(src) {
		return 0, false
	}
	first := src[p]
	if first == '0' {
		return p + 1, true
	}
	if !IsDigit(rune(first)) {
		return 0, false
	}
	end := c.runEnd(src, p)
	if end >= len(src) || src[end] != '.' {
		return end, true
	}
	if end-1 > p {
		return end - 1, true
	}
	return 0, false
}

func wardleyScanLinkArrow(src string, p int, lastSingleQuote *int, computedLastQ *bool) (int, bool) {
	rest := src[p:]
	if strings.HasPrefix(rest, "-->") {
		return p + 3, true
	}
	if strings.HasPrefix(rest, "-.->") {
		return p + 4, true
	}
	if strings.HasPrefix(rest, ">") {
		return p + 1, true
	}
	if strings.HasPrefix(rest, "+'") {
		if !*computedLastQ {
			*lastSingleQuote = strings.LastIndexByte(src, '\'')
			*computedLastQ = true
		}
		if *lastSingleQuote < 0 || p+2 > *lastSingleQuote {
			return 0, false
		}
		rel := strings.IndexByte(src[p+2:], '\'')
		if rel < 0 {
			return 0, false
		}
		after := p + 2 + rel + 1
		tail := src[after:]
		if strings.HasPrefix(tail, "<>") {
			return after + 2, true
		}
		if strings.HasPrefix(tail, "<") || strings.HasPrefix(tail, ">") {
			return after + 1, true
		}
	}
	return 0, false
}

func wardleyScanNameWordTail(src string, i int) int {
	n := len(src)
	for i < n {
		b := src[i]
		if spIsASCIIAlnum(b) || b == '_' || b == '(' || b == ')' || b == '&' || (b == '-' && (i+1 >= n || src[i+1] != '>')) {
			i++
		} else {
			break
		}
	}
	return i
}

func wardleyScanNameWithSpaces(src string, p int) (int, bool) {
	if p >= len(src) || !spIsASCIIAlpha(src[p]) {
		return 0, false
	}
	rest := src[p:]
	if strings.HasPrefix(rest, "accTitle") || strings.HasPrefix(rest, "accDescr") {
		return 0, false
	}
	if strings.HasPrefix(rest, "title") && len(rest) > 5 && isFirstRuneSpace(rest[5:]) {
		return 0, false
	}
	i := wardleyScanNameWordTail(src, p+1)
	for {
		commit := i
		j := i
		for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
			j++
		}
		if j > commit && j < len(src) && (spIsASCIIAlpha(src[j]) || src[j] == '(') {
			i = wardleyScanNameWordTail(src, j+1)
		} else {
			return commit, true
		}
	}
}

func tokenizeWardley(src string, origin *SourceMap) (spTokenStream[wardleyTok], *PeleError) {
	tb := spNewTokenBuilder[wardleyTok](src)
	var digits wardleyDigitCache
	lastSQ := -1
	computedLastSQ := false
	unclosedDescr := false
	yamlDead := false
	dirDead := false
	seenHeader := false
	n := len(src)
	p := 0

	for p < n {
		b := src[p]
		switch b {
		case '[':
			tb.push(wTokLBracket, p, p+1)
			p++
			continue
		case ',':
			tb.push(wTokComma, p, p+1)
			p++
			continue
		case ']':
			tb.push(wTokRBracket, p, p+1)
			p++
			continue
		case '@':
			tb.push(wTokAt, p, p+1)
			p++
			continue
		case '/':
			tb.push(wTokSlash, p, p+1)
			p++
			continue
		case '(':
			tb.push(wTokLParen, p, p+1)
			p++
			continue
		case ')':
			tb.push(wTokRParen, p, p+1)
			p++
			continue
		case '-':
			if strings.HasPrefix(src[p:], "->") {
				tb.push(wTokArrow, p, p+2)
				p += 2
			} else if end, ok := wardleyScanLinkArrow(src, p, &lastSQ, &computedLastSQ); ok && end > p+1 {
				tb.push(wTokLinkArrow, p, end)
				p = end
			} else if end, ok := spScanYAMLBlock(src, p, &yamlDead); ok && end > p+1 {
				p = end
			} else {
				tb.push(wTokMinus, p, p+1)
				p++
			}
			continue
		case '{':
			tb.push(wTokLBrace, p, p+1)
			p++
			continue
		case '}':
			tb.push(wTokRBrace, p, p+1)
			p++
			continue
		}

		if IsDigit(rune(b)) {
			if end, ok := digits.scanNumber(src, p); ok {
				tb.push(wTokNumber, p, end)
				p = end
				continue
			}
		}
		if b == '+' {
			rest := src[p:]
			if strings.HasPrefix(rest, "+<>") {
				tb.push(wTokLinkPort, p, p+3)
				p += 3
				continue
			}
			if strings.HasPrefix(rest, "+>") || strings.HasPrefix(rest, "+<") {
				tb.push(wTokLinkPort, p, p+2)
				p += 2
				continue
			}
			if end, ok := wardleyScanLinkArrow(src, p, &lastSQ, &computedLastSQ); ok {
				tb.push(wTokLinkArrow, p, end)
				p = end
				continue
			}
		}
		if b == '>' {
			tb.push(wTokLinkArrow, p, p+1)
			p++
			continue
		}
		if b == ';' {
			end := p + 1
			for end < n && src[end] != '\n' && src[end] != '\r' {
				end++
			}
			if end > p+1 {
				tb.push(wTokLinkLabel, p, end)
				p = end
				continue
			}
		}

		rest := src[p:]
		if !seenHeader && (b == 'w' || b == 'W') {
			if startsWithASCIICI(rest, "wardley-beta") {
				tb.push(wTokWardley, p, p+12)
				p += 12
				seenHeader = true
				continue
			}
			if startsWithWordCI(rest, "wardley") {
				tb.push(wTokWardley, p, p+7)
				p += 7
				seenHeader = true
				continue
			}
		}

		var fixedTok wardleyTok
		fixedEnd := 0
		switch {
		case b == 'b' && strings.HasPrefix(rest, "build"):
			fixedTok, fixedEnd = wTokStrategy, p+5
		case b == 'b' && strings.HasPrefix(rest, "buy"):
			fixedTok, fixedEnd = wTokStrategy, p+3
		case b == 'o' && strings.HasPrefix(rest, "outsource"):
			fixedTok, fixedEnd = wTokStrategy, p+9
		case b == 'm' && strings.HasPrefix(rest, "market"):
			fixedTok, fixedEnd = wTokStrategy, p+6
		case b == 'w' && strings.HasPrefix(rest, "wardley-beta"):
			fixedTok, fixedEnd = wTokWardley, p+12
			seenHeader = true
		case b == 's' && strings.HasPrefix(rest, "size"):
			fixedTok, fixedEnd = wTokSize, p+4
		case b == 'e' && strings.HasPrefix(rest, "evolution"):
			fixedTok, fixedEnd = wTokEvolution, p+9
		case b == 'e' && strings.HasPrefix(rest, "evolve"):
			fixedTok, fixedEnd = wTokEvolve, p+6
		case b == 'a' && strings.HasPrefix(rest, "anchor"):
			fixedTok, fixedEnd = wTokAnchor, p+6
		case b == 'a' && strings.HasPrefix(rest, "annotations"):
			fixedTok, fixedEnd = wTokAnnotations, p+11
		case b == 'a' && strings.HasPrefix(rest, "annotation"):
			fixedTok, fixedEnd = wTokAnnotation, p+10
		case b == 'a' && strings.HasPrefix(rest, "accelerator"):
			fixedTok, fixedEnd = wTokAccelerator, p+11
		case b == 'c' && strings.HasPrefix(rest, "component"):
			fixedTok, fixedEnd = wTokComponent, p+9
		case b == 'l' && strings.HasPrefix(rest, "label"):
			fixedTok, fixedEnd = wTokLabel, p+5
		case b == 'i' && strings.HasPrefix(rest, "inertia"):
			fixedTok, fixedEnd = wTokInertia, p+7
		case b == 'p' && strings.HasPrefix(rest, "pipeline"):
			fixedTok, fixedEnd = wTokPipeline, p+8
		case b == 'n' && strings.HasPrefix(rest, "note"):
			fixedTok, fixedEnd = wTokNote, p+4
		case b == 'd' && strings.HasPrefix(rest, "deaccelerator"):
			fixedTok, fixedEnd = wTokDeaccelerator, p+13
		}
		if fixedEnd > 0 {
			tb.push(fixedTok, p, fixedEnd)
			p = fixedEnd
			continue
		}

		if spIsASCIIAlpha(b) {
			if end, ok := wardleyScanNameWithSpaces(src, p); ok {
				tb.push(wTokName, p, end)
				p = end
				continue
			}
		}
		if b == ' ' || b == '\t' {
			if end, ok := ScanWhitespace(src, p); ok {
				p = end
				continue
			}
		}
		if b == 'a' {
			if end, ok := spScanAccDescr(src, p, &unclosedDescr); ok {
				tb.push(wTokAccDescr, p, end)
				p = end
				continue
			}
			if end, ok := spScanAccTitle(src, p); ok {
				tb.push(wTokAccTitle, p, end)
				p = end
				continue
			}
		}
		if b == 't' {
			if end, ok := spScanTitle(src, p); ok {
				tb.push(wTokTitle, p, end)
				p = end
				continue
			}
		}
		if IsDigit(rune(b)) {
			if end, ok := digits.scanInt(src, p); ok {
				tb.push(wTokInt, p, end)
				p = end
				continue
			}
		}
		if b == '"' || b == '\'' {
			if end, ok := ScanString(src, p); ok {
				tb.push(wTokString, p, end)
				p = end
				continue
			}
		}
		if IsWord(rune(b)) {
			if end, ok := spScanIDHyphen(src, p); ok {
				tb.push(wTokId, p, end)
				p = end
				continue
			}
		}
		if b == '\r' || b == '\n' {
			if end, ok := ScanNewline(src, p); ok {
				tb.push(wTokNewline, p, end)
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
		return spTokenStream[wardleyTok]{}, SyntaxError(DiagramWardley, src, p, "", true, origin)
	}
	return tb.finish(), nil
}

type wardleyLabelAst struct {
	negX    bool
	offsetX float64
	negY    bool
	offsetY float64
}

type wardleyStageAst struct {
	name       string
	boundary   *float64
	secondName string
}

type wardleyComponentAst struct {
	name       string
	visibility float64
	evolution  float64
	label      *wardleyLabelAst
	decorator  string
	inertia    bool
}

type wardleyPipeCompAst struct {
	name      string
	evolution float64
	label     *wardleyLabelAst
}

type wardleyLinkAst struct {
	from      string
	fromPort  string
	arrow     string
	to        string
	toPort    string
	linkLabel string
}

type wardleyAst struct {
	title        string
	accTitle     string
	accDescr     string
	size         *WardleySize
	stages       []wardleyStageAst
	hasEvolution bool
	anchors      []struct {
		name     string
		vis, evo float64
	}
	components []wardleyComponentAst
	links      []wardleyLinkAst
	evolves    []struct {
		component string
		target    float64
	}
	pipelines []struct {
		parent     string
		components []wardleyPipeCompAst
	}
	notes []struct {
		text     string
		vis, evo float64
	}
	annotationsBox []WardleyCoord
	annotations    []struct {
		number, x, y float64
		text         string
	}
	accelerators   []WardleyForce
	deaccelerators []WardleyForce
}

func wardleyParseF64(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.Inf(1)
	}
	return v
}

func wardleyReadName(r *spTokenReader[wardleyTok]) (string, *PeleError) {
	if r.hasKind(wTokString) {
		return StringValue(r.take()), nil
	}
	if r.hasKind(wTokId) || r.hasKind(wTokName) {
		return r.take(), nil
	}
	return "", r.fail("a name")
}

func wardleyReadNumber(r *spTokenReader[wardleyTok]) (float64, *PeleError) {
	raw, err := r.expect(wTokNumber)
	if err != nil {
		return 0, err
	}
	return wardleyParseF64(raw), nil
}

func wardleyReadInt(r *spTokenReader[wardleyTok]) (float64, *PeleError) {
	raw, err := r.expect(wTokInt)
	if err != nil {
		return 0, err
	}
	return wardleyParseF64(raw), nil
}

func wardleyReadCoord(r *spTokenReader[wardleyTok]) (float64, *PeleError) {
	if r.hasKind(wTokNumber) {
		return wardleyParseF64(r.take()), nil
	}
	return wardleyReadInt(r)
}

func wardleyEndOfLine(r *spTokenReader[wardleyTok]) *PeleError {
	if _, ok := r.kind(); !ok {
		return nil
	}
	if !r.hasKind(wTokNewline) {
		return r.fail("a line break or the end of input")
	}
	for r.hasKind(wTokNewline) {
		r.i++
	}
	return nil
}

func wardleyReadPair(r *spTokenReader[wardleyTok], read func(*spTokenReader[wardleyTok]) (float64, *PeleError)) (float64, float64, *PeleError) {
	if _, err := r.expect(wTokLBracket); err != nil {
		return 0, 0, err
	}
	a, err := read(r)
	if err != nil {
		return 0, 0, err
	}
	if _, err := r.expect(wTokComma); err != nil {
		return 0, 0, err
	}
	b, err := read(r)
	if err != nil {
		return 0, 0, err
	}
	if _, err := r.expect(wTokRBracket); err != nil {
		return 0, 0, err
	}
	return a, b, nil
}

func wardleyReadLabel(r *spTokenReader[wardleyTok]) (*wardleyLabelAst, *PeleError) {
	if _, err := r.expect(wTokLabel); err != nil {
		return nil, err
	}
	if _, err := r.expect(wTokLBracket); err != nil {
		return nil, err
	}
	negX := r.accept(wTokMinus)
	ox, err := wardleyReadInt(r)
	if err != nil {
		return nil, err
	}
	if _, err := r.expect(wTokComma); err != nil {
		return nil, err
	}
	negY := r.accept(wTokMinus)
	oy, err := wardleyReadInt(r)
	if err != nil {
		return nil, err
	}
	if _, err := r.expect(wTokRBracket); err != nil {
		return nil, err
	}
	return &wardleyLabelAst{negX: negX, offsetX: ox, negY: negY, offsetY: oy}, nil
}

func wardleyReadStage(r *spTokenReader[wardleyTok]) (wardleyStageAst, *PeleError) {
	name, err := wardleyReadName(r)
	if err != nil {
		return wardleyStageAst{}, err
	}
	var boundary *float64
	if r.accept(wTokAt) {
		v, err := wardleyReadNumber(r)
		if err != nil {
			return wardleyStageAst{}, err
		}
		boundary = &v
	}
	second := ""
	if r.accept(wTokSlash) {
		s, err := wardleyReadName(r)
		if err != nil {
			return wardleyStageAst{}, err
		}
		second = s
	}
	return wardleyStageAst{name: name, boundary: boundary, secondName: second}, nil
}

func parseWardley(src string, origin *SourceMap) (wardleyAst, *PeleError) {
	tokens, err := tokenizeWardley(src, origin)
	if err != nil {
		return wardleyAst{}, err
	}
	r := spNewTokenReader(tokens, DiagramWardley, origin, wardleyTokName)
	var ast wardleyAst

	for r.hasKind(wTokNewline) {
		r.i++
	}
	if _, err := r.expect(wTokWardley); err != nil {
		return wardleyAst{}, err
	}

	for {
		k, ok := r.kind()
		if !ok {
			break
		}
		switch k {
		case wTokNewline:
			r.i++
		case wTokAccDescr:
			ast.accDescr = AccDescrValue(r.take())
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
		case wTokAccTitle:
			ast.accTitle = AccTitleValue(r.take())
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
		case wTokTitle:
			ast.title = TitleValue(r.take())
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
		case wTokSize:
			r.i++
			w, h, err := wardleyReadPair(r, wardleyReadInt)
			if err != nil {
				return wardleyAst{}, err
			}
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
			ast.size = &WardleySize{Width: w, Height: h}
		case wTokEvolution:
			r.i++
			s1, err := wardleyReadStage(r)
			if err != nil {
				return wardleyAst{}, err
			}
			if _, err := r.expect(wTokArrow); err != nil {
				return wardleyAst{}, err
			}
			s2, err := wardleyReadStage(r)
			if err != nil {
				return wardleyAst{}, err
			}
			stages := []wardleyStageAst{s1, s2}
			for r.accept(wTokArrow) {
				sn, err := wardleyReadStage(r)
				if err != nil {
					return wardleyAst{}, err
				}
				stages = append(stages, sn)
			}
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
			ast.stages = stages
			ast.hasEvolution = true
		case wTokAnchor:
			r.i++
			name, err := wardleyReadName(r)
			if err != nil {
				return wardleyAst{}, err
			}
			vis, evo, err := wardleyReadPair(r, wardleyReadNumber)
			if err != nil {
				return wardleyAst{}, err
			}
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
			ast.anchors = append(ast.anchors, struct {
				name     string
				vis, evo float64
			}{name, vis, evo})
		case wTokComponent:
			r.i++
			name, err := wardleyReadName(r)
			if err != nil {
				return wardleyAst{}, err
			}
			vis, evo, err := wardleyReadPair(r, wardleyReadNumber)
			if err != nil {
				return wardleyAst{}, err
			}
			var lbl *wardleyLabelAst
			if r.hasKind(wTokLabel) {
				lbl, err = wardleyReadLabel(r)
				if err != nil {
					return wardleyAst{}, err
				}
			}
			decorator := ""
			if r.hasKind(wTokLParen) {
				if nk, nok := r.peekKindAt(r.i + 1); nok && nk == wTokStrategy {
					r.i++
					decorator = r.take()
					if _, err := r.expect(wTokRParen); err != nil {
						return wardleyAst{}, err
					}
				}
			}
			inertia := false
			if r.accept(wTokInertia) {
				inertia = true
			} else if r.accept(wTokLParen) {
				if _, err := r.expect(wTokInertia); err != nil {
					return wardleyAst{}, err
				}
				if _, err := r.expect(wTokRParen); err != nil {
					return wardleyAst{}, err
				}
				inertia = true
			}
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
			ast.components = append(ast.components, wardleyComponentAst{
				name:       name,
				visibility: vis,
				evolution:  evo,
				label:      lbl,
				decorator:  decorator,
				inertia:    inertia,
			})
		case wTokEvolve:
			r.i++
			comp, err := wardleyReadName(r)
			if err != nil {
				return wardleyAst{}, err
			}
			target, err := wardleyReadNumber(r)
			if err != nil {
				return wardleyAst{}, err
			}
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
			ast.evolves = append(ast.evolves, struct {
				component string
				target    float64
			}{comp, target})
		case wTokPipeline:
			r.i++
			parent, err := wardleyReadName(r)
			if err != nil {
				return wardleyAst{}, err
			}
			if _, err := r.expect(wTokLBrace); err != nil {
				return wardleyAst{}, err
			}
			if _, err := r.expect(wTokNewline); err != nil {
				return wardleyAst{}, err
			}
			for r.hasKind(wTokNewline) {
				r.i++
			}
			var comps []wardleyPipeCompAst
			for {
				if _, err := r.expect(wTokComponent); err != nil {
					return wardleyAst{}, err
				}
				name, err := wardleyReadName(r)
				if err != nil {
					return wardleyAst{}, err
				}
				if _, err := r.expect(wTokLBracket); err != nil {
					return wardleyAst{}, err
				}
				evo, err := wardleyReadNumber(r)
				if err != nil {
					return wardleyAst{}, err
				}
				if _, err := r.expect(wTokRBracket); err != nil {
					return wardleyAst{}, err
				}
				var lbl *wardleyLabelAst
				if r.hasKind(wTokLabel) {
					lbl, err = wardleyReadLabel(r)
					if err != nil {
						return wardleyAst{}, err
					}
				}
				if err := wardleyEndOfLine(r); err != nil {
					return wardleyAst{}, err
				}
				comps = append(comps, wardleyPipeCompAst{name: name, evolution: evo, label: lbl})
				if !r.hasKind(wTokComponent) {
					break
				}
			}
			if _, err := r.expect(wTokRBrace); err != nil {
				return wardleyAst{}, err
			}
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
			ast.pipelines = append(ast.pipelines, struct {
				parent     string
				components []wardleyPipeCompAst
			}{parent, comps})
		case wTokNote:
			r.i++
			raw, err := r.expect(wTokString)
			if err != nil {
				return wardleyAst{}, err
			}
			vis, evo, err := wardleyReadPair(r, wardleyReadNumber)
			if err != nil {
				return wardleyAst{}, err
			}
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
			ast.notes = append(ast.notes, struct {
				text     string
				vis, evo float64
			}{StringValue(raw), vis, evo})
		case wTokAnnotations:
			r.i++
			x, y, err := wardleyReadPair(r, wardleyReadCoord)
			if err != nil {
				return wardleyAst{}, err
			}
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
			ast.annotationsBox = append(ast.annotationsBox, WardleyCoord{X: x, Y: y})
		case wTokAnnotation:
			r.i++
			numVal, err := wardleyReadInt(r)
			if err != nil {
				return wardleyAst{}, err
			}
			if _, err := r.expect(wTokComma); err != nil {
				return wardleyAst{}, err
			}
			x, y, err := wardleyReadPair(r, wardleyReadCoord)
			if err != nil {
				return wardleyAst{}, err
			}
			raw, err := r.expect(wTokString)
			if err != nil {
				return wardleyAst{}, err
			}
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
			ast.annotations = append(ast.annotations, struct {
				number, x, y float64
				text         string
			}{numVal, x, y, StringValue(raw)})
		case wTokAccelerator, wTokDeaccelerator:
			slow := k == wTokDeaccelerator
			r.i++
			name, err := wardleyReadName(r)
			if err != nil {
				return wardleyAst{}, err
			}
			x, y, err := wardleyReadPair(r, wardleyReadNumber)
			if err != nil {
				return wardleyAst{}, err
			}
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
			f := WardleyForce{Name: name, X: x, Y: y}
			if slow {
				ast.deaccelerators = append(ast.deaccelerators, f)
			} else {
				ast.accelerators = append(ast.accelerators, f)
			}
		case wTokString, wTokId, wTokName:
			from, err := wardleyReadName(r)
			if err != nil {
				return wardleyAst{}, err
			}
			fromPort := ""
			if r.hasKind(wTokLinkPort) {
				fromPort = r.take()
			}
			arrow := ""
			if r.hasKind(wTokLinkArrow) || r.hasKind(wTokArrow) {
				arrow = r.take()
			}
			to, err := wardleyReadName(r)
			if err != nil {
				return wardleyAst{}, err
			}
			toPort := ""
			if r.hasKind(wTokLinkPort) {
				toPort = r.take()
			}
			linkLabel := ""
			if r.hasKind(wTokLinkLabel) {
				raw := r.take()
				linkLabel = strings.TrimSpace(raw[1:])
			}
			if err := wardleyEndOfLine(r); err != nil {
				return wardleyAst{}, err
			}
			ast.links = append(ast.links, wardleyLinkAst{
				from:      from,
				fromPort:  fromPort,
				arrow:     arrow,
				to:        to,
				toPort:    toPort,
				linkLabel: linkLabel,
			})
		default:
			return wardleyAst{}, r.fail("a statement")
		}
	}
	return ast, nil
}

// --- Builder ---

type wardleyBuilder struct {
	nodeOrder      []string
	nodes          map[string]*WardleyNode
	labels         map[string]string
	links          []WardleyLink
	trendOrder     []string
	trends         map[string]WardleyTrend
	pipeOrder      []string
	pipelines      map[string]*WardleyPipeline
	annotations    []WardleyAnnotation
	notes          []WardleyNote
	accelerators   []WardleyForce
	deaccelerators []WardleyForce
	annotationsBox *WardleyCoord
	axes           WardleyAxesConfig
	size           *WardleySize
}

func newWardleyBuilder() *wardleyBuilder {
	return &wardleyBuilder{
		nodes:     make(map[string]*WardleyNode),
		trends:    make(map[string]WardleyTrend),
		pipelines: make(map[string]*WardleyPipeline),
	}
}

func (b *wardleyBuilder) addNode(node WardleyNode) {
	if existing, ok := b.nodes[node.ID]; ok {
		merged := node
		if merged.X == nil {
			merged.X = existing.X
		}
		if merged.Y == nil {
			merged.Y = existing.Y
		}
		if merged.ClassName == WardleyClassNone {
			merged.ClassName = existing.ClassName
		}
		if merged.LabelOffsetX == nil {
			merged.LabelOffsetX = existing.LabelOffsetX
		}
		if merged.LabelOffsetY == nil {
			merged.LabelOffsetY = existing.LabelOffsetY
		}
		merged.InPipeline = merged.InPipeline || existing.InPipeline
		merged.IsPipelineParent = merged.IsPipelineParent || existing.IsPipelineParent
		b.nodes[node.ID] = &merged
	} else {
		cp := node
		b.nodeOrder = append(b.nodeOrder, node.ID)
		b.nodes[node.ID] = &cp
	}
	b.labels = nil
}

func (b *wardleyBuilder) addTrend(tr WardleyTrend) {
	if _, ok := b.trends[tr.NodeID]; !ok {
		b.trendOrder = append(b.trendOrder, tr.NodeID)
	}
	b.trends[tr.NodeID] = tr
}

func (b *wardleyBuilder) startPipeline(nodeID string) {
	if _, ok := b.pipelines[nodeID]; !ok {
		b.pipeOrder = append(b.pipeOrder, nodeID)
	}
	b.pipelines[nodeID] = &WardleyPipeline{NodeID: nodeID}
	if n, ok := b.nodes[nodeID]; ok {
		n.IsPipelineParent = true
	}
}

func (b *wardleyBuilder) addPipelineComponent(parentID, compID string) {
	if p, ok := b.pipelines[parentID]; ok {
		p.ComponentIDs = append(p.ComponentIDs, compID)
	}
	if n, ok := b.nodes[compID]; ok {
		n.InPipeline = true
	}
}

func (b *wardleyBuilder) resolveNodeID(name string) string {
	if _, ok := b.nodes[name]; ok {
		return name
	}
	if b.labels == nil {
		b.labels = make(map[string]string, len(b.nodeOrder))
		for _, id := range b.nodeOrder {
			lbl := b.nodes[id].Label
			if _, exists := b.labels[lbl]; !exists {
				b.labels[lbl] = id
			}
		}
	}
	if id, ok := b.labels[name]; ok {
		return id
	}
	return name
}

func (b *wardleyBuilder) build() (WardleyBuildResult, *PeleError) {
	nodes := make([]WardleyNode, 0, len(b.nodeOrder))
	for _, id := range b.nodeOrder {
		n := b.nodes[id]
		if n.X == nil || n.Y == nil {
			return WardleyBuildResult{}, NewPeleError(fmt.Sprintf(`Node "%s" is missing coordinates`, n.Label), ErrorSemantic).WithDiagramType(DiagramWardley)
		}
		nodes = append(nodes, *n)
	}
	trends := make([]WardleyTrend, 0, len(b.trendOrder))
	for _, id := range b.trendOrder {
		trends = append(trends, b.trends[id])
	}
	pipes := make([]WardleyPipeline, 0, len(b.pipeOrder))
	for _, id := range b.pipeOrder {
		pipes = append(pipes, *b.pipelines[id])
	}
	return WardleyBuildResult{
		Nodes:          nodes,
		Links:          b.links,
		Trends:         trends,
		Pipelines:      pipes,
		Annotations:    b.annotations,
		Notes:          b.notes,
		Accelerators:   b.accelerators,
		Deaccelerators: b.deaccelerators,
		AnnotationsBox: b.annotationsBox,
		Axes:           b.axes,
		Size:           b.size,
	}, nil
}

func wardleyToPercent(value float64, context string) (float64, *PeleError) {
	normalized := value
	if value <= 1.0 {
		normalized = value * 100.0
	}
	if math.IsNaN(normalized) || normalized < 0.0 || normalized > 100.0 {
		return 0, NewPeleError(
			fmt.Sprintf("%s must be between 0-1 (decimal) or 0-100 (percentage). Received: %s", context, spJSNumberString(value)),
			ErrorSemantic,
		).WithDiagramType(DiagramWardley)
	}
	return normalized, nil
}

func wardleyToCoord(vis, evo float64, context string) (WardleyCoord, *PeleError) {
	x, err := wardleyToPercent(evo, context+" evolution")
	if err != nil {
		return WardleyCoord{}, err
	}
	y, err := wardleyToPercent(vis, context+" visibility")
	if err != nil {
		return WardleyCoord{}, err
	}
	return WardleyCoord{X: x, Y: y}, nil
}

func wardleyFlowFromPort(port string) WardleyFlow {
	switch port {
	case "+<>":
		return WardleyFlowBidirectional
	case "+<":
		return WardleyFlowBackward
	case "+>":
		return WardleyFlowForward
	default:
		return WardleyFlowNone
	}
}

func wardleyFlowFromArrow(arrow string) (WardleyFlow, string) {
	if !strings.HasPrefix(arrow, "+") {
		return WardleyFlowNone, ""
	}
	label := ""
	if len(arrow) > 1 && arrow[1] == '\'' {
		if rel := strings.IndexByte(arrow[2:], '\''); rel >= 0 {
			label = arrow[2 : 2+rel]
		}
	}
	flow := WardleyFlowNone
	if strings.Contains(arrow, "<>") {
		flow = WardleyFlowBidirectional
	} else if strings.ContainsRune(arrow, '<') {
		flow = WardleyFlowBackward
	} else if strings.ContainsRune(arrow, '>') {
		flow = WardleyFlowForward
	}
	return flow, label
}

func wardleyOffsets(lbl *wardleyLabelAst) (*float64, *float64) {
	if lbl == nil {
		return nil, nil
	}
	ox := lbl.offsetX
	if lbl.negX {
		ox = -ox
	}
	oy := lbl.offsetY
	if lbl.negY {
		oy = -oy
	}
	return &ox, &oy
}

func wardleyTrimMultilineIndent(text string) string {
	parts := strings.Split(text, "\n")
	for i := 1; i < len(parts); i++ {
		parts[i] = strings.TrimLeftFunc(parts[i], IsSpace)
	}
	return strings.Join(parts, "\n")
}

func buildWardley(ast wardleyAst, title string) (*WardleyModel, *PeleError) {
	db := newWardleyBuilder()
	if ast.size != nil {
		cp := *ast.size
		db.size = &cp
	}
	if ast.hasEvolution {
		stages := make([]string, len(ast.stages))
		var boundaries []float64
		for i, st := range ast.stages {
			if st.secondName != "" {
				stages[i] = strings.TrimSpace(st.name) + " / " + strings.TrimSpace(st.secondName)
			} else {
				stages[i] = strings.TrimSpace(st.name)
			}
			if st.boundary != nil {
				boundaries = append(boundaries, *st.boundary)
			}
		}
		db.axes.Stages = stages
		db.axes.StageBoundaries = boundaries
	}
	for _, a := range ast.anchors {
		at, err := wardleyToCoord(a.vis, a.evo, fmt.Sprintf(`Anchor "%s"`, a.name))
		if err != nil {
			return nil, err
		}
		x, y := at.X, at.Y
		db.addNode(WardleyNode{
			ID:        a.name,
			Label:     a.name,
			X:         &x,
			Y:         &y,
			ClassName: WardleyClassAnchor,
		})
	}
	for _, c := range ast.components {
		at, err := wardleyToCoord(c.visibility, c.evolution, fmt.Sprintf(`Component "%s"`, c.name))
		if err != nil {
			return nil, err
		}
		ox, oy := wardleyOffsets(c.label)
		x, y := at.X, at.Y
		inertia := c.inertia
		db.addNode(WardleyNode{
			ID:             c.name,
			Label:          c.name,
			X:              &x,
			Y:              &y,
			ClassName:      WardleyClassComponent,
			LabelOffsetX:   ox,
			LabelOffsetY:   oy,
			Inertia:        &inertia,
			SourceStrategy: wardleyStrategyFromStr(c.decorator),
		})
	}
	for _, n := range ast.notes {
		at, err := wardleyToCoord(n.vis, n.evo, fmt.Sprintf(`Note "%s"`, n.text))
		if err != nil {
			return nil, err
		}
		db.notes = append(db.notes, WardleyNote{Text: n.text, X: at.X, Y: at.Y})
	}
	for _, p := range ast.pipelines {
		parent, ok := db.nodes[p.parent]
		if !ok || parent.Y == nil {
			return nil, NewPeleError(
				fmt.Sprintf(`Pipeline "%s" must reference an existing component with coordinates.`, p.parent),
				ErrorSemantic,
			).WithDiagramType(DiagramWardley)
		}
		parentY := *parent.Y
		db.startPipeline(p.parent)
		for _, c := range p.components {
			id := p.parent + "_" + c.name
			ox, oy := wardleyOffsets(c.label)
			x, err := wardleyToPercent(c.evolution, fmt.Sprintf(`Pipeline component "%s" evolution`, c.name))
			if err != nil {
				return nil, err
			}
			xv, yv := x, parentY
			db.addNode(WardleyNode{
				ID:           id,
				Label:        c.name,
				X:            &xv,
				Y:            &yv,
				ClassName:    WardleyClassPipelineComponent,
				LabelOffsetX: ox,
				LabelOffsetY: oy,
			})
			db.addPipelineComponent(p.parent, id)
		}
	}
	for _, l := range ast.links {
		dashed := strings.Contains(l.arrow, "-.->") || strings.Contains(l.arrow, ".-.")
		arrowFlow, arrowLabel := wardleyFlowFromArrow(l.arrow)
		flow := wardleyFlowFromPort(l.fromPort)
		if flow == WardleyFlowNone {
			flow = wardleyFlowFromPort(l.toPort)
		}
		if flow == WardleyFlowNone {
			flow = arrowFlow
		}
		label := arrowLabel
		if label == "" {
			label = l.linkLabel
		}
		db.links = append(db.links, WardleyLink{
			Source: db.resolveNodeID(l.from),
			Target: db.resolveNodeID(l.to),
			Dashed: dashed,
			Label:  label,
			Flow:   flow,
		})
	}
	for _, ev := range ast.evolves {
		if n, ok := db.nodes[ev.component]; ok && n.Y != nil {
			tx, err := wardleyToPercent(ev.target, fmt.Sprintf(`Evolve target for "%s"`, ev.component))
			if err != nil {
				return nil, err
			}
			db.addTrend(WardleyTrend{NodeID: ev.component, TargetX: tx, TargetY: *n.Y})
		}
	}
	if len(ast.annotationsBox) > 0 {
		first := ast.annotationsBox[0]
		at, err := wardleyToCoord(first.X, first.Y, "Annotations box")
		if err != nil {
			return nil, err
		}
		db.annotationsBox = &at
	}
	for _, ann := range ast.annotations {
		at, err := wardleyToCoord(ann.x, ann.y, fmt.Sprintf("Annotation %s", spJSNumberString(ann.number)))
		if err != nil {
			return nil, err
		}
		db.annotations = append(db.annotations, WardleyAnnotation{
			Number:      ann.number,
			Coordinates: []WardleyCoord{at},
			Text:        ann.text,
		})
	}
	for _, acc := range ast.accelerators {
		at, err := wardleyToCoord(acc.X, acc.Y, fmt.Sprintf(`Accelerator "%s"`, acc.Name))
		if err != nil {
			return nil, err
		}
		db.accelerators = append(db.accelerators, WardleyForce{Name: acc.Name, X: at.X, Y: at.Y})
	}
	for _, deacc := range ast.deaccelerators {
		at, err := wardleyToCoord(deacc.X, deacc.Y, fmt.Sprintf(`Deaccelerator "%s"`, deacc.Name))
		if err != nil {
			return nil, err
		}
		db.deaccelerators = append(db.deaccelerators, WardleyForce{Name: deacc.Name, X: at.X, Y: at.Y})
	}

	data, err := db.build()
	if err != nil {
		return nil, err
	}
	resolvedTitle := ast.title
	if resolvedTitle == "" {
		resolvedTitle = title
	}
	accTitle := ""
	if ast.accTitle != "" {
		accTitle = strings.TrimLeftFunc(ast.accTitle, IsSpace)
	}
	accDescr := ""
	if ast.accDescr != "" {
		accDescr = wardleyTrimMultilineIndent(ast.accDescr)
	}
	return &WardleyModel{
		Title:    resolvedTitle,
		AccTitle: accTitle,
		AccDescr: accDescr,
		Data:     data,
	}, nil
}

// --- Renderer ---

var wardleyDefaultStages = []string{"Genesis", "Custom Built", "Product", "Commodity"}

const (
	wardleyCanvasMargin = 48.0
	wardleyR            = 6.0
	wardleySquare       = 10.0
	wardleyLabelOffset  = 8.0
	wardleyPipelinePad  = 15.0
	wardleyForceWidth   = 60.0
	wardleyForceHeight  = 30.0
	wardleyForceHead    = 20.0
)

type wardleyPlaced struct {
	x    float64
	y    float64
	node *WardleyNode
}

func wardleySetting(sec *YamlMap, key string, fallback, minVal, maxVal float64) float64 {
	if sec == nil {
		return fallback
	}
	if v, ok := getMapFloat(sec, key); ok && !math.IsNaN(v) && v >= minVal && v <= maxVal {
		return v
	}
	return fallback
}

func wardleyStartLabel(label *Label, x, y float64, attrs string, theme *SvgTheme) string {
	shared := SharedStyle(label)
	var body strings.Builder
	baseline := y
	for _, line := range label.Lines {
		first := true
		for _, span := range line {
			if span.Icon != "" {
				continue
			}
			style := SpanStyle(span.Style & ^shared, theme)
			pos := ""
			if first {
				pos = fmt.Sprintf(` x="%s" y="%s"`, Num(x), Num(baseline))
			}
			body.WriteString(fmt.Sprintf("<tspan%s%s>%s</tspan>", pos, style, Esc(span.Text)))
			first = false
		}
		baseline += label.LineHeight
	}
	if body.Len() == 0 {
		return ""
	}
	return fmt.Sprintf(`<text%s xml:space="preserve">%s</text>`, TextStyleAttrs(attrs, shared, theme), body.String())
}

func wardleyDimension(sec *YamlMap, given *float64, key string, fallback float64) float64 {
	val := wardleySetting(sec, key, fallback, 1.0, 1e6)
	if given != nil && !math.IsNaN(*given) && !math.IsInf(*given, 0) {
		val = *given
	}
	clamped := math.Max(200.0, math.Min(10000.0, val))
	return clamped - 2.0*wardleyCanvasMargin
}

func (m *WardleyModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	sec := ctx.Config.Section("wardley-beta")
	var givenW *float64
	if m.Data.Size != nil {
		w := m.Data.Size.Width
		givenW = &w
	}
	natural := wardleyDimension(sec, givenW, "width", 900.0)
	return FitWidth(ctx.Options, natural, 160.0, func(plotW float64, tight bool) Rendered {
		return m.draw(sec, ctx, plotW, natural, tight)
	}), nil
}

func (m *WardleyModel) draw(sec *YamlMap, ctx *RenderContext, plotW, naturalW float64, tight bool) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	small := math.Round(size * 0.8125)
	tiny := math.Round(size * 0.6875)
	pad := spOptFloat(ctx.Options.Padding, 8.0)
	accent := ctx.Theme.Accent()
	lineColor := ctx.Theme.Line()
	border := ctx.Theme.Border()
	muted := ctx.Theme.Muted()
	surface := ctx.Theme.Surface()
	surfaceAlt := ctx.Theme.SurfaceAlt()
	bg := ctx.Theme.Bg()
	rounded := ctx.Theme.RoundedStandalone()

	var givenH *float64
	if m.Data.Size != nil {
		h := m.Data.Size.Height
		givenH = &h
	}
	plotH := wardleyDimension(sec, givenH, "height", 600.0) * math.Max(0.75, plotW/naturalW)
	showGrid := false
	if sec != nil {
		if b, ok := getMapBool(sec, "showGrid"); ok && b {
			showGrid = true
		}
	}

	minX, minY, maxX, maxY := 0.0, 0.0, plotW, plotH
	grow := func(x0, y0, x1, y1 float64) {
		if x0 < minX {
			minX = x0
		}
		if y0 < minY {
			minY = y0
		}
		if x1 > maxX {
			maxX = x1
		}
		if y1 > maxY {
			maxY = y1
		}
	}

	defaultWrap := 4000.0
	if tight {
		defaultWrap = math.Max(64.0, math.Min(120.0, plotW/2.0))
	}
	text := func(raw string, fontSize, maxWidth float64, style TextStyle) Label {
		return LayoutLabel(raw, false, ctx.Measurer, fontSize, maxWidth, style, ctx.Icons, nil)
	}
	projectX := func(v float64) float64 { return (v / 100.0) * plotW }
	projectY := func(v float64) float64 { return plotH - (v/100.0)*plotH }

	stages := m.Data.Axes.Stages
	if len(stages) == 0 {
		stages = wardleyDefaultStages
	}
	boundaries := m.Data.Axes.StageBoundaries
	custom := len(boundaries) == len(stages)

	var frame, stageLabels strings.Builder
	stageBottom := plotH
	previous := 0.0
	for idx, stage := range stages {
		start := float64(idx) / float64(len(stages))
		end := float64(idx+1) / float64(len(stages))
		if custom {
			start = previous
			end = math.Max(0.0, math.Min(1.0, boundaries[idx]))
		}
		previous = end
		if idx > 0 {
			frame.WriteString(fmt.Sprintf(
				`<path class="pele-wardley-stage" d="M%s,0V%s" stroke="%s" stroke-dasharray="4 4"/>`,
				Num(start*plotW), Num(plotH), border,
			))
		}
		lbl := text(stage, small, math.Max(48.0, math.Abs(end-start)*plotW-12.0), TextStyleNone)
		cx := ((start + end) / 2.0) * plotW
		cy := plotH + 8.0 + lbl.Height/2.0
		grow(cx-lbl.Width/2.0, cy-lbl.Height/2.0, cx+lbl.Width/2.0, cy+lbl.Height/2.0)
		attrs := fmt.Sprintf(` class="pele-wardley-stage-label" font-size="%s" fill="%s"`, Num(small), muted)
		stageLabels.WriteString(LabelSVG(&lbl, cx, cy, attrs, ctx.Theme, ctx.Icons))
		if plotH+8.0+lbl.Height > stageBottom {
			stageBottom = plotH + 8.0 + lbl.Height
		}
	}

	if showGrid {
		for i := 1; i < 4; i++ {
			frame.WriteString(fmt.Sprintf(
				`<path class="pele-wardley-grid" d="M%s,0V%sM0,%sH%s" stroke="%s" stroke-dasharray="2 6"/>`,
				Num((plotW*float64(i))/4.0), Num(plotH), Num((plotH*float64(i))/4.0), Num(plotW), border,
			))
		}
	}
	frame.WriteString(fmt.Sprintf(`<path class="pele-wardley-axis" d="M0,0V%sH%s" stroke="%s"/>`, Num(plotH), Num(plotW), lineColor))

	xLabel := m.Data.Axes.XLabel
	if xLabel == "" {
		xLabel = "Evolution"
	}
	yLabel := m.Data.Axes.YLabel
	if yLabel == "" {
		yLabel = "Visibility"
	}
	xTitle := text(xLabel, small, defaultWrap, TextStyleNone)
	yTitle := text(yLabel, small, defaultWrap, TextStyleNone)
	axisAttrs := fmt.Sprintf(` class="pele-wardley-axis-label" font-size="%s" font-weight="%s"`, Num(small), ctx.Theme.HeadingWeight())
	xTitleCy := stageBottom + 6.0 + xTitle.Height/2.0
	grow(plotW/2.0-xTitle.Width/2.0, xTitleCy-xTitle.Height/2.0, plotW/2.0+xTitle.Width/2.0, xTitleCy+xTitle.Height/2.0)
	yAxisAttrs := fmt.Sprintf(`%s transform="rotate(-90 -16 %s)"`, axisAttrs, Num(plotH/2.0))
	axisLabels := LabelSVG(&xTitle, plotW/2.0, xTitleCy, axisAttrs, ctx.Theme, ctx.Icons) +
		LabelSVG(&yTitle, -16.0, plotH/2.0, yAxisAttrs, ctx.Theme, ctx.Icons)
	grow(-16.0-yTitle.Height/2.0, 0.0, 0.0, 0.0)
	legendTop := stageBottom + 6.0 + xTitle.Height + 10.0

	posOrder := make([]string, 0, len(m.Data.Nodes))
	positions := make(map[string]*wardleyPlaced, len(m.Data.Nodes))
	for i := range m.Data.Nodes {
		n := &m.Data.Nodes[i]
		xv := 0.0
		if n.X != nil {
			xv = *n.X
		}
		yv := 0.0
		if n.Y != nil {
			yv = *n.Y
		}
		posOrder = append(posOrder, n.ID)
		positions[n.ID] = &wardleyPlaced{x: projectX(xv), y: projectY(yv), node: n}
	}

	var pipelines strings.Builder
	members := make(map[string]map[string]struct{}, len(m.Data.Pipelines))
	for _, pipe := range m.Data.Pipelines {
		set := make(map[string]struct{}, len(pipe.ComponentIDs))
		var xs [][2]float64
		for _, id := range pipe.ComponentIDs {
			set[id] = struct{}{}
			if p, ok := positions[id]; ok {
				xs = append(xs, [2]float64{p.x, p.y})
			}
		}
		members[pipe.NodeID] = set
		if len(xs) == 0 {
			continue
		}
		sort.Slice(xs, func(i, j int) bool { return xs[i][0] < xs[j][0] })
		left := xs[0][0]
		right := xs[len(xs)-1][0]
		y := xs[0][1]
		top := y - 2.0*wardleyR
		if parent, ok := positions[pipe.NodeID]; ok {
			parent.x = (left + right) / 2.0
			parent.y = top - wardleySquare/6.0
		}
		grow(left-wardleyPipelinePad, top, right+wardleyPipelinePad, top+4.0*wardleyR)
		pipelines.WriteString(fmt.Sprintf(
			`<g class="pele-wardley-pipeline" data-id="%s"><rect %s fill="%s" stroke="%s"%s/>`,
			EscText(pipe.NodeID), RectBox(left-wardleyPipelinePad, top, right-left+2.0*wardleyPipelinePad, 4.0*wardleyR), surface, border, rounded,
		))
		if len(xs) > 1 {
			pipelines.WriteString(fmt.Sprintf(`<path d="M%s,%sH%s" stroke="%s" stroke-dasharray="4 4"/>`,
				Num(left), Num(y), Num(right), lineColor))
		}
		pipelines.WriteString("</g>")
	}

	anchorWrap := 4000.0
	if tight {
		anchorWrap = math.Max(64.0, plotW/2.0)
	}
	anchorLabels := make(map[string]Label)
	reach := func(node *WardleyNode, ux, uy float64) float64 {
		if node.ClassName == WardleyClassAnchor {
			lbl, ok := anchorLabels[node.ID]
			if !ok {
				lbl = text(node.Label, small, anchorWrap, TextStyleBold)
				anchorLabels[node.ID] = lbl
			}
			return 1.0 / math.Hypot(ux/(lbl.Width/2.0+5.0), uy/(small*0.8))
		}
		if node.IsPipelineParent {
			return wardleySquare / math.Sqrt2
		}
		if node.SourceStrategy != WardleyStrategyNone {
			return 2.0 * wardleyR
		}
		return wardleyR
	}

	taken := make(map[string]uint8)
	occupy := func(id string, ux, uy float64) {
		if math.Abs(ux) < 0.25 || math.Abs(uy) < 0.25 {
			return
		}
		var bit uint8
		if ux > 0 {
			if uy < 0 {
				bit = 1
			} else {
				bit = 2
			}
		} else if uy < 0 {
			bit = 4
		} else {
			bit = 8
		}
		taken[id] |= bit
	}

	var links strings.Builder
	trim := MarkerTrim("arrow_point")
	for _, link := range m.Data.Links {
		from, ok1 := positions[link.Source]
		to, ok2 := positions[link.Target]
		if !ok1 || !ok2 || link.Source == link.Target {
			continue
		}
		if set, ok := members[link.Target]; ok {
			if _, isMem := set[link.Source]; isMem {
				continue
			}
		}
		dx := to.x - from.x
		dy := to.y - from.y
		dist := math.Hypot(dx, dy)
		if dist < 0.01 {
			continue
		}
		ux := dx / dist
		uy := dy / dist
		start := reach(from.node, ux, uy)
		end := reach(to.node, ux, uy)
		if start+end >= dist {
			continue
		}
		occupy(from.node.ID, ux, uy)
		occupy(to.node.ID, -ux, -uy)
		x1 := from.x + ux*start
		y1 := from.y + uy*start
		x2 := to.x - ux*end
		y2 := to.y - uy*end
		var heads strings.Builder
		if link.Flow == WardleyFlowForward || link.Flow == WardleyFlowBidirectional {
			heads.WriteString(Marker("arrow_point", x2, y2, ux, uy, lineColor, "none"))
			x2 -= ux * trim
			y2 -= uy * trim
		}
		if link.Flow == WardleyFlowBackward || link.Flow == WardleyFlowBidirectional {
			heads.WriteString(Marker("arrow_point", x1, y1, -ux, -uy, lineColor, "none"))
			x1 += ux * trim
			y1 += uy * trim
		}
		caption := ""
		if link.Label != "" {
			lbl := text(link.Label, tiny+1.0, 200.0, TextStyleNone)
			side := -1.0
			if ux >= 0 {
				side = 1.0
			}
			px := uy * side
			py := -ux * side
			away := 5.0 + (math.Abs(px)*lbl.Width)/2.0 + (math.Abs(py)*lbl.Height)/2.0
			cx := (from.x+to.x)/2.0 + px*away
			cy := (from.y+to.y)/2.0 + py*away
			grow(cx-lbl.Width/2.0, cy-lbl.Height/2.0, cx+lbl.Width/2.0, cy+lbl.Height/2.0)
			attrs := fmt.Sprintf(` class="pele-edge-label" font-size="%s" fill="%s"`, Num(tiny+1.0), muted)
			caption = LabelSVG(&lbl, cx, cy, attrs, ctx.Theme, ctx.Icons)
		}
		cls := "pele-edge"
		dash := ""
		if link.Dashed {
			cls = "pele-edge pele-wardley-dashed"
			dash = ` stroke-dasharray="6 6"`
		}
		links.WriteString(fmt.Sprintf(
			`<g class="%s" data-id="%s-%s"><path d="M%s,%sL%s,%s" stroke="%s"%s/>%s%s</g>`,
			cls, EscText(link.Source), EscText(link.Target),
			Num(x1), Num(y1), Num(x2), Num(y2), lineColor, dash, heads.String(), caption,
		))
	}

	var trends strings.Builder
	for _, tr := range m.Data.Trends {
		origin, ok := positions[tr.NodeID]
		if !ok {
			continue
		}
		tx := projectX(tr.TargetX)
		ty := projectY(tr.TargetY)
		dx := tx - origin.x
		dy := ty - origin.y
		dist := math.Hypot(dx, dy)
		arrow := ""
		start := 0.0
		if dist > 0 {
			start = reach(origin.node, dx/dist, dy/dist)
		}
		if dist > start+wardleyR+4.0 {
			ux := dx / dist
			uy := dy / dist
			ex := tx - ux*(wardleyR+2.0)
			ey := ty - uy*(wardleyR+2.0)
			arrow = fmt.Sprintf(
				`<path d="M%s,%sL%s,%s" stroke="%s" stroke-dasharray="4 4"/>%s`,
				Num(origin.x+ux*start), Num(origin.y+uy*start), Num(ex-ux*trim), Num(ey-uy*trim), accent,
				Marker("arrow_point", ex, ey, ux, uy, accent, "none"),
			)
		}
		grow(tx-wardleyR, ty-wardleyR, tx+wardleyR, ty+wardleyR)
		trends.WriteString(fmt.Sprintf(
			`<g class="pele-wardley-trend" data-id="%s">%s<circle %s fill="%s" stroke="%s"/></g>`,
			EscText(tr.NodeID), arrow, CircleBox(tx, ty, wardleyR), bg, accent,
		))
	}

	var nodesOut strings.Builder
	tri := 1.2 * wardleyR
	dot := 0.7 * wardleyR
	for _, id := range posOrder {
		at := positions[id]
		node := at.node
		x, y := at.x, at.y
		anchor := node.ClassName == WardleyClassAnchor
		strategy := node.SourceStrategy
		var shape strings.Builder
		if strategy != WardleyStrategyNone {
			fill := bg
			switch strategy {
			case WardleyStrategyOutsource:
				fill = muted
			case WardleyStrategyBuy:
				fill = surfaceAlt
			case WardleyStrategyBuild:
				fill = surface
			}
			shape.WriteString(fmt.Sprintf(
				`<circle class="pele-wardley-%s" %s fill="%s" stroke="%s"/>`,
				strategy.String(), CircleBox(x, y, 2.0*wardleyR), fill, lineColor,
			))
		}
		if strategy == WardleyStrategyMarket {
			bx := tri * math.Cos(math.Pi/6.0)
			by := y + tri*math.Sin(math.Pi/6.0)
			shape.WriteString(fmt.Sprintf(`<path d="M%s,%sL%s,%sH%sZ" fill="none" stroke="%s"/>`,
				Num(x), Num(y-tri), Num(x-bx), Num(by), Num(x+bx), lineColor))
			for _, pt := range [3][2]float64{{x, y - tri}, {x - bx, by}, {x + bx, by}} {
				shape.WriteString(fmt.Sprintf(`<circle %s fill="%s" stroke="%s"/>`, CircleBox(pt[0], pt[1], dot), bg, lineColor))
			}
		} else if node.IsPipelineParent {
			shape.WriteString(fmt.Sprintf(`<rect %s fill="%s" stroke="%s"/>`,
				RectBox(x-wardleySquare/2.0, y-wardleySquare/2.0, wardleySquare, wardleySquare), bg, lineColor))
		} else if !anchor {
			shape.WriteString(fmt.Sprintf(`<circle %s fill="%s" stroke="%s"/>`, CircleBox(x, y, wardleyR), bg, lineColor))
		}
		if node.Inertia != nil && *node.Inertia {
			baseOff := wardleyR
			if node.IsPipelineParent {
				baseOff = wardleySquare / 2.0
			}
			offset := baseOff + 10.0
			if strategy != WardleyStrategyNone {
				offset += wardleyR + 4.0
			}
			shape.WriteString(fmt.Sprintf(`<rect class="pele-wardley-inertia" %s width="4" height="%s" fill="%s"/>`,
				XYAttrs(x+offset, y-wardleyR), Num(2.0*wardleyR), lineColor))
		}

		clampOff := func(p *float64) (float64, bool) {
			if p == nil {
				return 0, false
			}
			return math.Max(-5000.0, math.Min(5000.0, *p)), true
		}
		ox, hasOX := clampOff(node.LabelOffsetX)
		oy, hasOY := clampOff(node.LabelOffsetY)
		var caption string
		if anchor {
			lbl, ok := anchorLabels[node.ID]
			if !ok {
				lbl = text(node.Label, small, anchorWrap, TextStyleBold)
			}
			cx := x
			if hasOX {
				cx += ox
			}
			cy := y - 3.0
			if hasOY {
				cy = y + oy
			}
			grow(cx-lbl.Width/2.0, cy-lbl.Height/2.0, cx+lbl.Width/2.0, cy+lbl.Height/2.0)
			attrs := fmt.Sprintf(` class="pele-label" font-size="%s" font-weight="%s"`, Num(small), ctx.Theme.HeadingWeight())
			caption = LabelSVG(&lbl, cx, cy, attrs, ctx.Theme, ctx.Icons)
		} else {
			lbl := text(node.Label, small, defaultWrap, TextStyleNone)
			attrs := fmt.Sprintf(` class="pele-label" font-size="%s"`, Num(small))
			lift := wardleyLabelOffset
			if strategy != WardleyStrategyNone {
				lift += 10.0
			}
			if hasOX || hasOY {
				sx := x + lift
				if hasOX {
					sx = x + ox
				}
				sy := y - lift
				if hasOY {
					sy = y + oy
				}
				grow(sx, sy-lbl.Size, sx+lbl.Width, sy-lbl.Size+lbl.Height+4.0)
				caption = wardleyStartLabel(&lbl, sx, sy, attrs, ctx.Theme)
			} else if node.InPipeline {
				cy := y + 2.0*wardleyR + 4.0 + lbl.Height/2.0
				grow(x-lbl.Width/2.0, cy-lbl.Height/2.0, x+lbl.Width/2.0, cy+lbl.Height/2.0)
				caption = LabelSVG(&lbl, x, cy, attrs, ctx.Theme, ctx.Icons)
			} else {
				busy := taken[node.ID]
				corner := 1
				if (busy & 1) == 0 {
					corner = 1
				} else if (busy & 2) == 0 {
					corner = 2
				} else if (busy & 4) == 0 {
					corner = 4
				} else if (busy & 8) == 0 {
					corner = 8
				}
				right := corner == 1 || corner == 2
				up := corner == 1 || corner == 4
				sx := x - lift - lbl.Width
				if right {
					sx = x + lift
				}
				sy := y + lift + small*0.75
				if up {
					sy = y - lift
				}
				grow(sx, sy-lbl.Size, sx+lbl.Width, sy-lbl.Size+lbl.Height+4.0)
				caption = wardleyStartLabel(&lbl, sx, sy, attrs, ctx.Theme)
			}
		}
		grow(x-2.0*wardleyR, y-2.0*wardleyR, x+2.0*wardleyR+20.0, y+2.0*wardleyR)
		kindCls := "component"
		if anchor {
			kindCls = "anchor"
		} else if node.IsPipelineParent {
			kindCls = "pipeline-parent"
		} else if node.InPipeline {
			kindCls = "pipeline-component"
		}
		nodesOut.WriteString(fmt.Sprintf(
			`<g class="pele-node pele-wardley-%s" data-id="%s">%s%s</g>`,
			kindCls, EscText(node.ID), shape.String(), caption,
		))
	}

	var annotations strings.Builder
	for _, ann := range m.Data.Annotations {
		numStr := spJSNumberString(ann.Number)
		lbl := text(numStr, tiny, 4000.0, TextStyleBold)
		var marks strings.Builder
		markAttrs := fmt.Sprintf(` font-size="%s" font-weight="%s"`, Num(tiny), ctx.Theme.HeadingWeight())
		for _, coord := range ann.Coordinates {
			x := projectX(coord.X)
			y := projectY(coord.Y)
			r := math.Max(10.0, lbl.Width/2.0+4.0)
			grow(x-r, y-r, x+r, y+r)
			marks.WriteString(fmt.Sprintf(`<circle %s fill="%s" stroke="%s"/>%s`,
				CircleBox(x, y, r), bg, lineColor, LabelSVG(&lbl, x, y, markAttrs, ctx.Theme, ctx.Icons)))
		}
		annotations.WriteString(fmt.Sprintf(`<g class="pele-wardley-annotation" data-id="%s">%s</g>`, EscText(numStr), marks.String()))
	}

	var listed []WardleyAnnotation
	for _, ann := range m.Data.Annotations {
		if ann.Text != "" {
			listed = append(listed, ann)
		}
	}
	sort.Slice(listed, func(i, j int) bool { return listed[i].Number < listed[j].Number })
	if len(listed) > 0 {
		wrap := 320.0
		if tight {
			wrap = math.Max(80.0, plotW-20.0)
		}
		lines := make([]Label, len(listed))
		w, h := 0.0, 0.0
		for i, a := range listed {
			row := fmt.Sprintf("%s. %s", spJSNumberString(a.Number), a.Text)
			lines[i] = text(row, small, wrap, TextStyleNone)
			if lines[i].Width > w {
				w = lines[i].Width
			}
			h += lines[i].Height
		}
		w += 20.0
		h += 14.0
		bx, by := 0.0, legendTop
		if m.Data.AnnotationsBox != nil {
			bx = math.Max(0.0, math.Min(math.Max(0.0, plotW-w), projectX(m.Data.AnnotationsBox.X)))
			by = math.Max(0.0, math.Min(math.Max(0.0, plotH-h), projectY(m.Data.AnnotationsBox.Y)))
		}
		grow(bx, by, bx+w, by+h)
		var rows strings.Builder
		y := by + 7.0
		rowAttrs := fmt.Sprintf(` font-size="%s"`, Num(small))
		for i := range lines {
			rows.WriteString(wardleyStartLabel(&lines[i], bx+10.0, y+lines[i].LineHeight/2.0+small*0.35, rowAttrs, ctx.Theme))
			y += lines[i].Height
		}
		annotations.WriteString(fmt.Sprintf(
			`<g class="pele-wardley-annotations"><rect %s fill="%s" stroke="%s"%s/>%s</g>`,
			RectBox(bx, by, w, h), bg, border, rounded, rows.String(),
		))
	}

	var notesOut strings.Builder
	noteAttrs := fmt.Sprintf(` class="pele-wardley-note" font-size="%s" font-weight="%s"`, Num(small), ctx.Theme.HeadingWeight())
	for _, note := range m.Data.Notes {
		lbl := text(note.Text, small, math.Min(360.0, plotW*0.6), TextStyleBold)
		sx := projectX(note.X)
		sy := projectY(note.Y)
		grow(sx, sy-lbl.Size, sx+lbl.Width, sy-lbl.Size+lbl.Height+4.0)
		notesOut.WriteString(wardleyStartLabel(&lbl, sx, sy, noteAttrs, ctx.Theme))
	}

	var forces strings.Builder
	forceLabelAttrs := fmt.Sprintf(` font-size="%s" font-weight="%s"`, Num(tiny+1.0), ctx.Theme.HeadingWeight())
	drawForce := func(name string, px, py float64, forward bool) {
		x := projectX(px)
		y := projectY(py)
		half := wardleyForceHeight / 2.0
		tip, tail, neck := x, x+wardleyForceWidth, x+wardleyForceHead
		if forward {
			tip = x + wardleyForceWidth
			tail = x
			neck = x + wardleyForceWidth - wardleyForceHead
		}
		d := fmt.Sprintf("M%s,%sH%sV%sL%s,%sL%s,%sV%sH%sZ",
			Num(tail), Num(y-half), Num(neck), Num(y-half-8.0),
			Num(tip), Num(y), Num(neck), Num(y+half+8.0), Num(y+half), Num(tail))
		grow(x, y-half-8.0, x+wardleyForceWidth, y+half+8.0)
		lbl := text(name, tiny+1.0, 160.0, TextStyleBold)
		cx := x + wardleyForceWidth/2.0
		cy := y + half + 8.0 + 12.0
		grow(cx-lbl.Width/2.0, cy-lbl.Height/2.0, cx+lbl.Width/2.0, cy+lbl.Height/2.0)
		cls := "deaccelerator"
		if forward {
			cls = "accelerator"
		}
		forces.WriteString(fmt.Sprintf(
			`<g class="pele-wardley-%s" data-id="%s"><path d="%s" fill="%s" stroke="%s"/>%s</g>`,
			cls, EscText(name), d, surface, lineColor, LabelSVG(&lbl, cx, cy, forceLabelAttrs, ctx.Theme, ctx.Icons),
		))
	}
	for _, a := range m.Data.Accelerators {
		drawForce(a.Name, a.X, a.Y, true)
	}
	for _, d := range m.Data.Deaccelerators {
		drawForce(d.Name, d.X, d.Y, false)
	}

	titleWrap := 4000.0
	if tight {
		titleWrap = math.Max(80.0, plotW)
	}
	title := LayoutLabel(m.Title, false, ctx.Measurer, size, titleWrap, TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	left := math.Min(minX, plotW/2.0-title.Width/2.0)
	right := math.Max(maxX, plotW/2.0+title.Width/2.0)
	tx := pad - left
	ty := pad + titleHeight - minY
	totalWidth := math.Ceil(right - left + 2.0*pad)
	totalHeight := math.Ceil(maxY - minY + titleHeight + 2.0*pad)

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, tx+plotW/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	content.WriteString(fmt.Sprintf(`<g transform="translate(%s,%s)">`, Num(tx), Num(ty)))
	content.WriteString(fmt.Sprintf(`<g class="pele-wardley-frame" fill="none">%s</g>`, frame.String()))
	content.WriteString(stageLabels.String())
	content.WriteString(axisLabels)
	content.WriteString(pipelines.String())
	if links.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-edges" fill="none">%s</g>`, links.String()))
	}
	if trends.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-wardley-trends" fill="none">%s</g>`, trends.String()))
	}
	content.WriteString(nodesOut.String())
	content.WriteString(annotations.String())
	content.WriteString(notesOut.String())
	content.WriteString(forces.String())
	content.WriteString("</g>")

	return ctx.FinishPlain("wardley", totalWidth, totalHeight, size, Accessible{
		AccTitle: m.AccTitle,
		AccDescr: m.AccDescr,
	}, content.String())
}

func registerDiag_wardley() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramWardley,
		Section: "wardley-beta",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			ast, err := parseWardley(src, ctx.Origin)
			if err != nil {
				return nil, err
			}
			return buildWardley(ast, ctx.Title)
		},
	})
}
