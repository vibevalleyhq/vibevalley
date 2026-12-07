package pele

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/kit/pele/layout"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramUsecase,
		Section: "usecase",
		Math:    true,
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseUsecase(src, ctx.Title, ctx.Origin)
		},
	})
}

// --- Types ---

type ucDirection int

const (
	ucDirTB ucDirection = iota
	ucDirBT
	ucDirLR
	ucDirRL
)

func (d ucDirection) str() string {
	switch d {
	case ucDirBT:
		return "BT"
	case ucDirLR:
		return "LR"
	case ucDirRL:
		return "RL"
	default:
		return "TB"
	}
}

type ucLabelType int

const (
	ucLabelText ucLabelType = iota
	ucLabelMarkdown
)

type ucActorType int

const (
	ucActorNormal ucActorType = iota
	ucActorHollow
	ucActorAwesome
	ucActorIcon
)

func (a ucActorType) str() string {
	switch a {
	case ucActorHollow:
		return "hollow"
	case ucActorAwesome:
		return "awesome"
	case ucActorIcon:
		return "icon"
	default:
		return "normal"
	}
}

type ucUseCaseShape int

const (
	ucShapeEllipse ucUseCaseShape = iota
	ucShapeRect
)

func (s ucUseCaseShape) str() string {
	if s == ucShapeRect {
		return "rect"
	}
	return "ellipse"
}

type ucBoundaryType int

const (
	ucBoundaryRect ucBoundaryType = iota
	ucBoundaryPackage
)

func (b ucBoundaryType) str() string {
	if b == ucBoundaryPackage {
		return "package"
	}
	return "rect"
}

type ucRelType int

const (
	ucRelAssociation ucRelType = iota
	ucRelInclude
	ucRelExtend
	ucRelGeneralization
)

func (r ucRelType) str() string {
	switch r {
	case ucRelInclude:
		return "include"
	case ucRelExtend:
		return "extend"
	case ucRelGeneralization:
		return "generalization"
	default:
		return "association"
	}
}

type ucArrow int

const (
	ucArrowSolid ucArrow = iota
	ucArrowBack
	ucArrowLineSolid
	ucArrowCircle
	ucArrowCircleRev
	ucArrowCross
	ucArrowCrossRev
)

func (a ucArrow) isJSONAllowed() bool {
	return a == ucArrowSolid || a == ucArrowBack || a == ucArrowLineSolid
}

func (a ucArrow) markers() (string, string) {
	switch a {
	case ucArrowSolid:
		return "none", "arrow_point"
	case ucArrowBack:
		return "arrow_point", "none"
	case ucArrowLineSolid:
		return "none", "none"
	case ucArrowCircle:
		return "none", "arrow_circle"
	case ucArrowCircleRev:
		return "arrow_circle", "none"
	case ucArrowCross:
		return "none", "arrow_cross"
	case ucArrowCrossRev:
		return "arrow_cross", "none"
	default:
		return "none", "none"
	}
}

type ucAnimation int

const (
	ucAnimNone ucAnimation = iota
	ucAnimFast
	ucAnimSlow
)

func (a ucAnimation) str() string {
	if a == ucAnimSlow {
		return "slow"
	}
	return "fast"
}

type ucSymbolKind int

const (
	ucSymActor ucSymbolKind = iota
	ucSymUsecase
	ucSymBoundary
	ucSymJSON
	ucSymEdge
)

func (k ucSymbolKind) str() string {
	switch k {
	case ucSymActor:
		return "actor"
	case ucSymUsecase:
		return "usecase"
	case ucSymBoundary:
		return "boundary"
	case ucSymJSON:
		return "json"
	case ucSymEdge:
		return "edge"
	default:
		return "unknown"
	}
}

type ucSpan struct {
	start int
	end   int
}

type ucJSONKind int

const (
	ucJSONNull ucJSONKind = iota
	ucJSONBool
	ucJSONNumber
	ucJSONString
	ucJSONArray
	ucJSONObject
)

type ucJSONEntry struct {
	key string
	val ucJSONVal
}

type ucJSONVal struct {
	kind   ucJSONKind
	b      bool
	num    float64
	str    string
	arr    []ucJSONVal
	obj    []ucJSONEntry
	objIdx map[string]int
}

func newUCJSONObj() ucJSONVal {
	return ucJSONVal{
		kind:   ucJSONObject,
		objIdx: make(map[string]int),
	}
}

func (v *ucJSONVal) setKey(k string, val ucJSONVal) {
	if v.objIdx == nil {
		v.objIdx = make(map[string]int)
	}
	if idx, ok := v.objIdx[k]; ok {
		v.obj[idx].val = val
		return
	}
	v.objIdx[k] = len(v.obj)
	v.obj = append(v.obj, ucJSONEntry{key: k, val: val})
}

func (v *ucJSONVal) getKey(k string) (ucJSONVal, bool) {
	if idx, ok := v.objIdx[k]; ok {
		return v.obj[idx].val, true
	}
	return ucJSONVal{}, false
}

type UsecaseActor struct {
	ID         string
	Label      string
	LabelType  ucLabelType
	ActorType  ucActorType
	Icon       string
	Business   bool
	Stereotype string
	ParentID   string
	Classes    []string
	Styles     []string
}

type UsecaseElement struct {
	ID         string
	Label      string
	LabelType  ucLabelType
	Shape      ucUseCaseShape
	Business   bool
	Stereotype string
	ParentID   string
	Classes    []string
	Styles     []string
}

type UsecaseBoundary struct {
	ID           string
	Label        string
	LabelType    ucLabelType
	BoundaryType ucBoundaryType
	Members      []string
	Classes      []string
	Styles       []string
}

type UsecaseNote struct {
	ID        string
	Target    string
	Label     string
	LabelType ucLabelType
}

type UsecaseJSONNode struct {
	ID            string
	Value         ucJSONVal
	PropertyOrder map[string][]string
	Classes       []string
	Styles        []string
}

type UsecaseRelationship struct {
	ID         string
	ExplicitID bool
	Source     string
	Target     string
	RelType    ucRelType
	ArrowType  ucArrow
	Label      string
	HasLabel   bool
	LabelType  ucLabelType
	MinLen     int
	Classes    []string
	Styles     []string
	Animate    bool
	Animation  ucAnimation
}

type UsecaseClassDef struct {
	ID     string
	Styles []string
}

type UsecaseModel struct {
	Direction    ucDirection
	ActorOrder   []string
	Actors       map[string]*UsecaseActor
	UseCaseOrder []string
	UseCases     map[string]*UsecaseElement
	BoundOrder   []string
	Boundaries   map[string]*UsecaseBoundary
	NoteOrder    []string
	Notes        map[string]*UsecaseNote
	JSONOrder    []string
	JSONNodes    map[string]*UsecaseJSONNode
	Rels         []UsecaseRelationship
	ClassDefs    map[string]UsecaseClassDef
	Title        string
	AccTitle     string
	AccDescr     string
}

func (m *UsecaseModel) DiagramType() DiagramType { return DiagramUsecase }

func (m *UsecaseModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderUsecase(m, ctx), nil
}

func (m *UsecaseModel) HitGraph() ExtractedModelGraph {
	graph := buildUsecaseGraph(m)
	nodes := make(map[string]ModelNodeMeta, len(graph.nodes))
	for _, n := range graph.nodes {
		if n.isGroup {
			continue
		}
		nodes[n.id] = ModelNodeMeta{
			ID:    n.id,
			Label: n.label,
		}
	}
	edges := make([]ModelEdgeMeta, 0, len(graph.edges))
	for _, e := range graph.edges {
		lbl := e.label
		if e.relKind == ucEdgeRel && (e.relType == ucRelInclude || e.relType == ucRelExtend) {
			lbl = "«" + lbl + "»"
		}
		edges = append(edges, ModelEdgeMeta{
			ID:     e.id,
			FromID: e.start,
			ToID:   e.end,
			Label:  lbl,
		})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

// --- Tokens ---

type ucTok int

const (
	ucTokEOF ucTok = iota
	ucTokNewline
	ucTokComment
	ucTokUsecase
	ucTokAccTitleLine
	ucTokAccDescrLine
	ucTokAccDescrBlock
	ucTokDirection
	ucTokTD
	ucTokTB
	ucTokBT
	ucTokLR
	ucTokRL
	ucTokActor
	ucTokSystemBoundary
	ucTokEnd
	ucTokNote
	ucTokFor
	ucTokJSONDeclStart
	ucTokJSONObjLit
	ucTokUnclosedJSONObjLit
	ucTokJSON
	ucTokClassDef
	ucTokClass
	ucTokStyle
	ucTokInclude
	ucTokExtend
	ucTokTrue
	ucTokFalse
	ucTokMarkdownString
	ucTokUnclosedMarkdownString
	ucTokPlainString
	ucTokStereotypeStart
	ucTokStereotypeText
	ucTokUnclosedStereotypeText
	ucTokStereotypeEnd
	ucTokMetadataStart
	ucTokClassSeparator
	ucTokDependencyArrow
	ucTokGeneralization
	ucTokForwardSolid
	ucTokBackwardSolid
	ucTokMarkerlessSolid
	ucTokForwardCircle
	ucTokBackwardCircle
	ucTokForwardCross
	ucTokBackwardCross
	ucTokLBrace
	ucTokRBrace
	ucTokLBracket
	ucTokRBracket
	ucTokLParen
	ucTokRParen
	ucTokColon
	ucTokComma
	ucTokAt
	ucTokHashColor
	ucTokNumber
	ucTokCSSIdentifier
	ucTokIdentifier
	ucTokCSSEscapedComma
	ucTokDash
	ucTokDot
	ucTokPercent
	ucTokCSSPunctuation
	ucTokLabelPunctuation
	ucTokLabelSymbol
)

func (t ucTok) name() string {
	switch t {
	case ucTokEOF:
		return "EOF"
	case ucTokNewline:
		return "NEWLINE"
	case ucTokComment:
		return "COMMENT"
	case ucTokUsecase:
		return "USECASE"
	case ucTokAccTitleLine:
		return "ACC_TITLE_LINE"
	case ucTokAccDescrLine:
		return "ACC_DESCR_LINE"
	case ucTokAccDescrBlock:
		return "ACC_DESCR_BLOCK"
	case ucTokDirection:
		return "DIRECTION"
	case ucTokTD:
		return "TD"
	case ucTokTB:
		return "TB"
	case ucTokBT:
		return "BT"
	case ucTokLR:
		return "LR"
	case ucTokRL:
		return "RL"
	case ucTokActor:
		return "ACTOR"
	case ucTokSystemBoundary:
		return "SYSTEM_BOUNDARY"
	case ucTokEnd:
		return "END"
	case ucTokNote:
		return "NOTE"
	case ucTokFor:
		return "FOR"
	case ucTokJSONDeclStart:
		return "JSON_DECLARATION_START"
	case ucTokJSONObjLit:
		return "JSON_OBJECT_LITERAL"
	case ucTokUnclosedJSONObjLit:
		return "UNCLOSED_JSON_OBJECT_LITERAL"
	case ucTokJSON:
		return "JSON"
	case ucTokClassDef:
		return "CLASS_DEF"
	case ucTokClass:
		return "CLASS"
	case ucTokStyle:
		return "STYLE"
	case ucTokInclude:
		return "INCLUDE"
	case ucTokExtend:
		return "EXTEND"
	case ucTokTrue:
		return "TRUE"
	case ucTokFalse:
		return "FALSE"
	case ucTokMarkdownString:
		return "MARKDOWN_STRING"
	case ucTokUnclosedMarkdownString:
		return "UNCLOSED_MARKDOWN_STRING"
	case ucTokPlainString:
		return "PLAIN_STRING"
	case ucTokStereotypeStart:
		return "STEREOTYPE_START"
	case ucTokStereotypeText:
		return "STEREOTYPE_TEXT"
	case ucTokUnclosedStereotypeText:
		return "UNCLOSED_STEREOTYPE_TEXT"
	case ucTokStereotypeEnd:
		return "STEREOTYPE_END"
	case ucTokMetadataStart:
		return "METADATA_START"
	case ucTokClassSeparator:
		return "CLASS_SEPARATOR"
	case ucTokDependencyArrow:
		return "DEPENDENCY_ARROW"
	case ucTokGeneralization:
		return "GENERALIZATION"
	case ucTokForwardSolid:
		return "FORWARD_SOLID"
	case ucTokBackwardSolid:
		return "BACKWARD_SOLID"
	case ucTokMarkerlessSolid:
		return "MARKERLESS_SOLID"
	case ucTokForwardCircle:
		return "FORWARD_CIRCLE"
	case ucTokBackwardCircle:
		return "BACKWARD_CIRCLE"
	case ucTokForwardCross:
		return "FORWARD_CROSS"
	case ucTokBackwardCross:
		return "BACKWARD_CROSS"
	case ucTokLBrace:
		return "LBRACE"
	case ucTokRBrace:
		return "RBRACE"
	case ucTokLBracket:
		return "LBRACKET"
	case ucTokRBracket:
		return "RBRACKET"
	case ucTokLParen:
		return "LPAREN"
	case ucTokRParen:
		return "RPAREN"
	case ucTokColon:
		return "COLON"
	case ucTokComma:
		return "COMMA"
	case ucTokAt:
		return "AT"
	case ucTokHashColor:
		return "HASH_COLOR"
	case ucTokNumber:
		return "NUMBER"
	case ucTokCSSIdentifier:
		return "CSS_IDENTIFIER"
	case ucTokIdentifier:
		return "IDENTIFIER"
	case ucTokCSSEscapedComma:
		return "CSS_ESCAPED_COMMA"
	case ucTokDash:
		return "DASH"
	case ucTokDot:
		return "DOT"
	case ucTokPercent:
		return "PERCENT"
	case ucTokCSSPunctuation:
		return "CSS_PUNCTUATION"
	case ucTokLabelPunctuation:
		return "LABEL_PUNCTUATION"
	case ucTokLabelSymbol:
		return "LABEL_SYMBOL"
	default:
		return "UNKNOWN"
	}
}

func (t ucTok) isWord() bool {
	switch t {
	case ucTokUsecase, ucTokDirection, ucTokTD, ucTokTB, ucTokBT, ucTokLR, ucTokRL,
		ucTokActor, ucTokSystemBoundary, ucTokEnd, ucTokNote, ucTokFor, ucTokJSON,
		ucTokClassDef, ucTokClass, ucTokStyle, ucTokInclude, ucTokExtend,
		ucTokTrue, ucTokFalse, ucTokIdentifier:
		return true
	}
	return false
}

func (t ucTok) isLabelText() bool {
	if t.isWord() {
		return true
	}
	switch t {
	case ucTokNumber, ucTokHashColor, ucTokCSSIdentifier, ucTokCSSEscapedComma,
		ucTokDash, ucTokDot, ucTokPercent, ucTokCSSPunctuation, ucTokLabelPunctuation,
		ucTokLabelSymbol, ucTokColon, ucTokComma, ucTokAt:
		return true
	}
	return false
}

func (t ucTok) isLabelItem() bool {
	return t.isLabelText() || t == ucTokPlainString || t == ucTokMarkdownString
}

// --- Lexer ---

type ucTokens struct {
	types  []ucTok
	starts []int
	ends   []int
}

func ucIsWord(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func ucIsBlank(b byte) bool {
	return b == ' ' || b == '\t'
}

func ucIsDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func ucIsHex(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func ucIsLetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func ucIsCSSPunct(b byte) bool {
	switch b {
	case '!', '#', '$', '&', '*', '+', '/', '=', '?', '^', '|', '~':
		return true
	}
	return false
}

func ucStartsWithCI(src string, at int, word string) bool {
	if len(src) < at+len(word) {
		return false
	}
	return strings.EqualFold(src[at:at+len(word)], word)
}

func ucKeywordAt(src string, at int, b byte) (ucTok, int, bool) {
	rest := src[at:]
	switch b {
	case 'a':
		if strings.HasPrefix(rest, "actor") {
			return ucTokActor, 5, true
		}
	case 's':
		if strings.HasPrefix(rest, "systemBoundary") {
			return ucTokSystemBoundary, 14, true
		}
		if strings.HasPrefix(rest, "style") {
			return ucTokStyle, 5, true
		}
	case 'e':
		if strings.HasPrefix(rest, "end") {
			return ucTokEnd, 3, true
		}
		if ucStartsWithCI(src, at, "extend") {
			return ucTokExtend, 6, true
		}
	case 'E':
		if ucStartsWithCI(src, at, "extend") {
			return ucTokExtend, 6, true
		}
	case 'd':
		if strings.HasPrefix(rest, "direction") {
			return ucTokDirection, 9, true
		}
	case 'T':
		if strings.HasPrefix(rest, "TD") {
			return ucTokTD, 2, true
		}
		if strings.HasPrefix(rest, "TB") {
			return ucTokTB, 2, true
		}
	case 'B':
		if strings.HasPrefix(rest, "BT") {
			return ucTokBT, 2, true
		}
	case 'L':
		if strings.HasPrefix(rest, "LR") {
			return ucTokLR, 2, true
		}
	case 'R':
		if strings.HasPrefix(rest, "RL") {
			return ucTokRL, 2, true
		}
	case 'n':
		if strings.HasPrefix(rest, "note") {
			return ucTokNote, 4, true
		}
	case 'f':
		if strings.HasPrefix(rest, "for") {
			return ucTokFor, 3, true
		}
		if strings.HasPrefix(rest, "false") {
			return ucTokFalse, 5, true
		}
	case 'j':
		if strings.HasPrefix(rest, "json") {
			return ucTokJSON, 4, true
		}
	case 'c':
		if strings.HasPrefix(rest, "classDef") {
			return ucTokClassDef, 8, true
		}
		if strings.HasPrefix(rest, "class") {
			return ucTokClass, 5, true
		}
	case 'i', 'I':
		if ucStartsWithCI(src, at, "include") {
			return ucTokInclude, 7, true
		}
	case 't':
		if strings.HasPrefix(rest, "true") {
			return ucTokTrue, 4, true
		}
	case 'u':
		if strings.HasPrefix(rest, "usecase-beta") {
			return ucTokUsecase, 12, true
		}
	}
	return 0, 0, false
}

func ucLineColumn(src string, offset int, origin *SourceMap) (int, int) {
	resolved := src
	off := offset
	if origin != nil {
		resolved, off = origin.Resolve(src, offset)
	}
	if off > len(resolved) {
		off = len(resolved)
	}
	for off > 0 && !utf8.RuneStart(resolved[off]) {
		off--
	}
	line := 1
	col := 1
	prevCR := false
	for _, ch := range resolved[:off] {
		if ch == '\r' {
			line++
			col = 1
			prevCR = true
		} else if ch == '\n' {
			if !prevCR {
				line++
				col = 1
			}
			prevCR = false
		} else {
			col++
			prevCR = false
		}
	}
	return line, col
}

func ucCharOffset(src string, offset int, origin *SourceMap) int {
	resolved := src
	off := offset
	if origin != nil {
		resolved, off = origin.Resolve(src, offset)
	}
	if off > len(resolved) {
		off = len(resolved)
	}
	for off > 0 && !utf8.RuneStart(resolved[off]) {
		off--
	}
	return utf8.RuneCountInString(resolved[:off])
}

func ucLocationText(src string, start, end int, origin *SourceMap) string {
	line, col := ucLineColumn(src, start, origin)
	from := ucCharOffset(src, start, origin)
	to := ucCharOffset(src, end, origin)
	return fmt.Sprintf("line %d, column %d [%d,%d)", line, col, from, to)
}

func ucStringEnd(src string, at int, quote byte) (int, bool) {
	for k := at + 1; k < len(src); k++ {
		c := src[k]
		if c == quote {
			return k + 1, true
		}
		if c == '\n' || c == '\r' {
			return 0, false
		}
	}
	return 0, false
}

func ucStartsToken(src string, at int) bool {
	c := src[at]
	if c != '"' && c != '\'' {
		return true
	}
	if c == '"' && at+1 < len(src) && src[at+1] == '`' {
		return true
	}
	_, ok := ucStringEnd(src, at, c)
	return ok
}

func ucLexError(src string, offset, length int, origin *SourceMap) *PeleError {
	line, col := ucLineColumn(src, offset, origin)
	from := ucCharOffset(src, offset, origin)
	to := ucCharOffset(src, offset+length, origin)
	ch := ""
	if offset < len(src) {
		r, _ := utf8.DecodeRuneInString(src[offset:])
		ch = string(r)
	}
	skipped := 0
	if to > from {
		skipped = to - from
	}
	return NewPeleError(
		fmt.Sprintf("Error lexing usecase diagram: unexpected character: ->%s<- at offset: %d, skipped %d characters. at line %d, column %d [%d,%d)",
			ch, from, skipped, line, col, from, to),
		ErrorSyntax,
	).WithDiagramType(DiagramUsecase).WithLocation(SourceLocation{Line: line, Column: col})
}

func ucTokenize(src string, origin *SourceMap) (ucTokens, *PeleError) {
	n := len(src)
	var types []ucTok
	var starts []int
	var ends []int
	i := 0
	lineStart := true
	noBrace := false

	for i < n {
		c := src[i]
		if c == ' ' || c == '\t' {
			i++
			continue
		}
		var tok ucTok
		hasTok := false
		end := i + 1
		fresh := false

		if c < 128 && ucIsWord(c) {
			if c == 'a' && lineStart && strings.HasPrefix(src[i:], "acc") {
				descr := len(src) >= i+8 && strings.HasPrefix(src[i+3:], "Descr")
				if descr || (len(src) >= i+8 && strings.HasPrefix(src[i+3:], "Title")) {
					j := i + 8
					for j < n && ucIsBlank(src[j]) {
						j++
					}
					if j < n && src[j] == ':' {
						if descr {
							tok = ucTokAccDescrLine
						} else {
							tok = ucTokAccTitleLine
						}
						hasTok = true
						end = j + 1
						for end < n && src[end] != '\n' && src[end] != '\r' {
							end++
						}
					} else if j < n && src[j] == '{' && descr && !noBrace {
						if rel := strings.IndexByte(src[j+1:], '}'); rel >= 0 {
							tok = ucTokAccDescrBlock
							hasTok = true
							end = j + 1 + rel + 1
						} else {
							noBrace = true
						}
					}
				}
			} else if c == 'j' && strings.HasPrefix(src[i:], "json") && i+4 < n && ucIsBlank(src[i+4]) {
				j := i + 5
				for j < n && ucIsBlank(src[j]) {
					j++
				}
				idStart := j
				for j < n && ucIsWord(src[j]) {
					j++
				}
				if j > idStart {
					for j < n && ucIsBlank(src[j]) {
						j++
					}
					if j < n && src[j] == '@' {
						j++
						for j < n && ucIsBlank(src[j]) {
							j++
						}
						if j < n && src[j] == '{' {
							types = append(types, ucTokJSONDeclStart)
							starts = append(starts, i)
							ends = append(ends, j)
							depth := 0
							quoted := false
							escaped := false
							k := j
							for k < n {
								ch := src[k]
								if quoted {
									if escaped {
										escaped = false
									} else if ch == '\\' {
										escaped = true
									} else if ch == '"' {
										quoted = false
									}
								} else if ch == '"' {
									quoted = true
								} else if ch == '{' {
									depth++
								} else if ch == '}' {
									depth--
									if depth == 0 {
										break
									}
								}
								k++
							}
							if k < n {
								types = append(types, ucTokJSONObjLit)
								starts = append(starts, j)
								i = k + 1
								ends = append(ends, i)
							} else {
								types = append(types, ucTokUnclosedJSONObjLit)
								starts = append(starts, j)
								i = n
								ends = append(ends, i)
							}
							lineStart = false
							continue
						}
					}
				}
			}

			if !hasTok {
				for end < n && ucIsWord(src[end]) {
					end++
				}
				if kw, kwLen, ok := ucKeywordAt(src, i, c); ok {
					if kw == ucTokUsecase || end-i == kwLen {
						tok = kw
						end = i + kwLen
					} else {
						tok = ucTokIdentifier
					}
					hasTok = true
				} else if (c == 'o' || c == 'x') && i+2 < n && src[i+1] == '-' && src[i+2] == '-' {
					if c == 'o' {
						tok = ucTokBackwardCircle
					} else {
						tok = ucTokBackwardCross
					}
					hasTok = true
					end = i + 3
				} else if ucIsDigit(c) {
					digits := i + 1
					for digits < n && ucIsDigit(src[digits]) {
						digits++
					}
					if digits+1 < n && src[digits] == '.' && ucIsDigit(src[digits+1]) {
						tok = ucTokNumber
						hasTok = true
						end = digits + 2
						for end < n && ucIsDigit(src[end]) {
							end++
						}
						for end < n && ucIsLetter(src[end]) {
							end++
						}
					} else {
						tok = ucTokIdentifier
						hasTok = true
					}
				} else {
					t := ucTokIdentifier
					for end+1 < n && src[end] == '-' && ucIsWord(src[end+1]) {
						t = ucTokCSSIdentifier
						end += 2
						for end < n && ucIsWord(src[end]) {
							end++
						}
					}
					tok = t
					hasTok = true
				}
			}
		} else if c == '\n' {
			tok = ucTokNewline
			hasTok = true
			fresh = true
		} else if c == '\r' {
			tok = ucTokNewline
			hasTok = true
			fresh = true
			if end < n && src[end] == '\n' {
				end++
			}
		} else if c == '"' || c == '\'' {
			if c == '"' && i+1 < n && src[i+1] == '`' {
				if rel := strings.Index(src[i+2:], "`\""); rel >= 0 {
					tok = ucTokMarkdownString
					end = i + 2 + rel + 2
				} else {
					tok = ucTokUnclosedMarkdownString
					end = n
				}
				hasTok = true
			} else {
				if e, ok := ucStringEnd(src, i, c); ok {
					tok = ucTokPlainString
					hasTok = true
					end = e
				} else {
					resume := i + 1
					for resume < n {
						if ucStartsToken(src, resume) {
							break
						}
						_, sz := utf8.DecodeRuneInString(src[resume:])
						resume += sz
					}
					return ucTokens{}, ucLexError(src, i, resume-i, origin)
				}
			}
		} else if c == '%' {
			if lineStart && end < n && src[end] == '%' {
				tok = ucTokComment
				for end < n && src[end] != '\n' && src[end] != '\r' {
					end++
				}
			} else {
				tok = ucTokPercent
			}
			hasTok = true
		} else if c == '-' {
			if end >= n || src[end] != '-' {
				tok = ucTokDash
			} else {
				for end < n && src[end] == '-' {
					end++
				}
				two := end-i == 2
				if two && end+1 < n && src[end] == '|' && src[end+1] == '>' {
					tok = ucTokGeneralization
					end += 2
				} else if end < n && src[end] == '>' {
					tok = ucTokForwardSolid
					end++
				} else if two && end < n && (src[end] == 'o' || src[end] == 'x') {
					if src[end] == 'o' {
						tok = ucTokForwardCircle
					} else {
						tok = ucTokForwardCross
					}
					end++
				} else {
					tok = ucTokMarkerlessSolid
				}
			}
			hasTok = true
		} else if c == '.' {
			if end+1 < n && src[end] == '.' && src[end+1] == '>' {
				tok = ucTokDependencyArrow
				end += 2
			} else if end < n && ucIsDigit(src[end]) {
				tok = ucTokNumber
				for end < n && ucIsDigit(src[end]) {
					end++
				}
				for end < n && ucIsLetter(src[end]) {
					end++
				}
			} else {
				tok = ucTokDot
			}
			hasTok = true
		} else if c == '<' {
			if end < n && src[end] == '<' {
				types = append(types, ucTokStereotypeStart)
				starts = append(starts, i)
				ends = append(ends, i+2)
				i += 2
				if i >= n {
					break
				}
				if i+1 < n && src[i] == '>' && src[i+1] == '>' {
					tok = ucTokStereotypeEnd
					hasTok = true
					end = i + 2
				} else {
					closeIdx := i
					found := false
					for closeIdx < n {
						ch := src[closeIdx]
						if ch == '\n' || ch == '\r' {
							break
						}
						if ch == '>' && closeIdx+1 < n && src[closeIdx+1] == '>' {
							found = true
							break
						}
						closeIdx++
					}
					if found && strings.TrimSpace(src[i:closeIdx]) != "" {
						types = append(types, ucTokStereotypeText)
						starts = append(starts, i)
						ends = append(ends, closeIdx)
						tok = ucTokStereotypeEnd
						hasTok = true
						i = closeIdx
						end = closeIdx + 2
					} else {
						for closeIdx < n && src[closeIdx] != '\n' && src[closeIdx] != '\r' {
							closeIdx++
						}
						if closeIdx == i {
							for closeIdx < n && (src[closeIdx] == '\n' || src[closeIdx] == '\r') {
								closeIdx++
							}
							return ucTokens{}, ucLexError(src, i, closeIdx-i, origin)
						}
						tok = ucTokUnclosedStereotypeText
						hasTok = true
						end = closeIdx
					}
				}
			} else if end+1 < n && src[end] == '-' && src[end+1] == '-' {
				tok = ucTokBackwardSolid
				hasTok = true
				end += 2
				for end < n && src[end] == '-' {
					end++
				}
			} else {
				tok = ucTokLabelPunctuation
				hasTok = true
			}
		} else if c == ':' {
			if end+1 < n && src[end] == ':' && src[end+1] == ':' {
				tok = ucTokClassSeparator
				end += 2
			} else {
				tok = ucTokColon
			}
			hasTok = true
		} else if c == '@' {
			if end < n && src[end] == '{' {
				tok = ucTokMetadataStart
				end++
			} else {
				tok = ucTokAt
			}
			hasTok = true
		} else if c == '{' {
			tok = ucTokLBrace
			hasTok = true
		} else if c == '}' {
			tok = ucTokRBrace
			hasTok = true
		} else if c == '[' {
			tok = ucTokLBracket
			hasTok = true
		} else if c == ']' {
			tok = ucTokRBracket
			hasTok = true
		} else if c == '(' {
			tok = ucTokLParen
			hasTok = true
		} else if c == ')' {
			tok = ucTokRParen
			hasTok = true
		} else if c == ',' {
			tok = ucTokComma
			hasTok = true
		} else if c == '#' {
			for end < n && ucIsHex(src[end]) {
				end++
			}
			if end > i+1 {
				tok = ucTokHashColor
			} else {
				tok = ucTokCSSPunctuation
			}
			hasTok = true
		} else if c == '\\' {
			if end < n && src[end] == ',' {
				tok = ucTokCSSEscapedComma
				end++
			} else {
				tok = ucTokLabelPunctuation
			}
			hasTok = true
		} else if c < 127 && c > 32 {
			if ucIsCSSPunct(c) {
				tok = ucTokCSSPunctuation
			} else {
				tok = ucTokLabelPunctuation
			}
			hasTok = true
		} else {
			tok = ucTokLabelSymbol
			hasTok = true
			_, sz := utf8.DecodeRuneInString(src[i:])
			end = i + sz
			for end < n {
				r, rsz := utf8.DecodeRuneInString(src[end:])
				if (r >= 32 && r < 127) || r == 9 || r == 10 || r == 13 {
					break
				}
				end += rsz
			}
		}

		if hasTok {
			types = append(types, tok)
			starts = append(starts, i)
			ends = append(ends, end)
		}
		i = end
		lineStart = fresh
	}

	for range 3 {
		types = append(types, ucTokEOF)
		starts = append(starts, n)
		ends = append(ends, n)
	}
	return ucTokens{types: types, starts: starts, ends: ends}, nil
}

// --- Ordered JSON Parser ---

type ucOrderedJSON struct {
	value         ucJSONVal
	propertyOrder map[string][]string
}

type ucJSONWalkErr struct {
	offset  int
	message string
}

type ucJSONFrame struct {
	isObj   bool
	pointer string
	objVal  ucJSONVal
	keys    []string
	ranges  map[string][2]int
	curKey  string
	from    int
	items   []ucJSONVal
	index   int
}

func ucEscapePointer(key string) string {
	if !strings.ContainsAny(key, "~/") {
		return key
	}
	return strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

func ucParseHex4(text string, at int) (uint16, *ucJSONWalkErr) {
	if at+4 > len(text) {
		return 0, &ucJSONWalkErr{offset: at, message: "Invalid Unicode escape"}
	}
	var val uint16
	for k := 0; k < 4; k++ {
		b := text[at+k]
		if !ucIsHex(b) {
			return 0, &ucJSONWalkErr{offset: at, message: "Invalid Unicode escape"}
		}
		var d uint16
		switch {
		case b >= '0' && b <= '9':
			d = uint16(b - '0')
		case b >= 'a' && b <= 'f':
			d = uint16(b - 'a' + 10)
		default:
			d = uint16(b - 'A' + 10)
		}
		val = (val << 4) | d
	}
	return val, nil
}

func ucParseJSONIter(text string) (ucJSONVal, map[string][]string, *ucJSONWalkErr) {
	n := len(text)
	order := make(map[string][]string)
	var created []string
	var stack []ucJSONFrame
	at := 0
	pointer := ""
	const (
		stValue = iota
		stKey
		stAfter
	)
	state := stValue
	var currentVal ucJSONVal
	hasCurrent := false

	skip := func() {
		for at < n && (text[at] == ' ' || text[at] == '\t' || text[at] == '\n' || text[at] == '\r') {
			at++
		}
	}

	readString := func() (string, *ucJSONWalkErr) {
		at++ // opening quote
		var out strings.Builder
		for at < n {
			start := at
			b := text[start]
			if b == '"' {
				at++
				return out.String(), nil
			}
			if b < 0x20 {
				return "", &ucJSONWalkErr{offset: start, message: "Bad control character in string literal"}
			}
			if b != '\\' {
				r, sz := utf8.DecodeRuneInString(text[start:])
				out.WriteRune(r)
				at += sz
				continue
			}
			at++
			escAt := at
			if escAt >= n {
				return "", &ucJSONWalkErr{offset: escAt, message: "Unterminated string escape"}
			}
			esc := text[escAt]
			at++
			switch esc {
			case '"':
				out.WriteByte('"')
			case '\\':
				out.WriteByte('\\')
			case '/':
				out.WriteByte('/')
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
			case 'u':
				u1, err := ucParseHex4(text, at)
				if err != nil {
					return "", err
				}
				at += 4
				if u1 >= 0xD800 && u1 <= 0xDBFF && at+6 <= n && text[at] == '\\' && text[at+1] == 'u' {
					if u2, err2 := ucParseHex4(text, at+2); err2 == nil && u2 >= 0xDC00 && u2 <= 0xDFFF {
						at += 6
						cp := rune(0x10000 + ((uint32(u1) - 0xD800) << 10) + (uint32(u2) - 0xDC00))
						out.WriteRune(cp)
						continue
					}
				}
				out.WriteRune(rune(u1))
			default:
				return "", &ucJSONWalkErr{offset: escAt, message: "Bad escaped character in JSON"}
			}
		}
		return "", &ucJSONWalkErr{offset: at, message: "Unterminated string in JSON"}
	}

	readLiteral := func(word string) *ucJSONWalkErr {
		for k := 0; k < len(word); k++ {
			if at+k >= n || text[at+k] != word[k] {
				return &ucJSONWalkErr{offset: at + k, message: "Unexpected token in JSON"}
			}
		}
		at += len(word)
		return nil
	}

	readNumber := func() (float64, *ucJSONWalkErr) {
		start := at
		if at < n && text[at] == '-' {
			at++
		}
		if at < n && text[at] == '0' {
			at++
		} else if at < n && ucIsDigit(text[at]) {
			for at < n && ucIsDigit(text[at]) {
				at++
			}
		} else {
			return 0, &ucJSONWalkErr{offset: at, message: "Invalid number in JSON"}
		}
		if at < n && text[at] == '.' {
			at++
			if at >= n || !ucIsDigit(text[at]) {
				return 0, &ucJSONWalkErr{offset: at, message: "Invalid fraction in JSON number"}
			}
			for at < n && ucIsDigit(text[at]) {
				at++
			}
		}
		if at < n && (text[at] == 'e' || text[at] == 'E') {
			at++
			if at < n && (text[at] == '+' || text[at] == '-') {
				at++
			}
			if at >= n || !ucIsDigit(text[at]) {
				return 0, &ucJSONWalkErr{offset: at, message: "Invalid exponent in JSON number"}
			}
			for at < n && ucIsDigit(text[at]) {
				at++
			}
		}
		v, err := strconv.ParseFloat(text[start:at], 64)
		if err != nil {
			return 0, &ucJSONWalkErr{offset: start, message: "Invalid number in JSON"}
		}
		return v, nil
	}

	skip()
	var rootVal ucJSONVal
	for {
		switch state {
		case stValue:
			skip()
			if at >= n {
				return ucJSONVal{}, nil, &ucJSONWalkErr{offset: at, message: "Unexpected end of JSON input"}
			}
			c := text[at]
			state = stAfter
			switch c {
			case '{':
				at++
				order[pointer] = nil
				created = append(created, pointer)
				skip()
				if at < n && text[at] == '}' {
					at++
					currentVal = newUCJSONObj()
					hasCurrent = true
				} else {
					stack = append(stack, ucJSONFrame{
						isObj:   true,
						pointer: pointer,
						objVal:  newUCJSONObj(),
						ranges:  make(map[string][2]int),
					})
					state = stKey
				}
			case '[':
				at++
				skip()
				if at < n && text[at] == ']' {
					at++
					currentVal = ucJSONVal{kind: ucJSONArray}
					hasCurrent = true
				} else {
					stack = append(stack, ucJSONFrame{
						isObj:   false,
						pointer: pointer,
					})
					pointer += "/0"
					state = stValue
				}
			case '"':
				s, err := readString()
				if err != nil {
					return ucJSONVal{}, nil, err
				}
				currentVal = ucJSONVal{kind: ucJSONString, str: s}
				hasCurrent = true
			case 't':
				if err := readLiteral("true"); err != nil {
					return ucJSONVal{}, nil, err
				}
				currentVal = ucJSONVal{kind: ucJSONBool, b: true}
				hasCurrent = true
			case 'f':
				if err := readLiteral("false"); err != nil {
					return ucJSONVal{}, nil, err
				}
				currentVal = ucJSONVal{kind: ucJSONBool, b: false}
				hasCurrent = true
			case 'n':
				if err := readLiteral("null"); err != nil {
					return ucJSONVal{}, nil, err
				}
				currentVal = ucJSONVal{kind: ucJSONNull}
				hasCurrent = true
			default:
				if c == '-' || ucIsDigit(c) {
					v, err := readNumber()
					if err != nil {
						return ucJSONVal{}, nil, err
					}
					currentVal = ucJSONVal{kind: ucJSONNumber, num: v}
					hasCurrent = true
				} else {
					return ucJSONVal{}, nil, &ucJSONWalkErr{offset: at, message: "Unexpected token in JSON"}
				}
			}
		case stKey:
			if at >= n || text[at] != '"' {
				return ucJSONVal{}, nil, &ucJSONWalkErr{offset: at, message: "Expected property name in JSON object"}
			}
			key, err := readString()
			if err != nil {
				return ucJSONVal{}, nil, err
			}
			fr := &stack[len(stack)-1]
			if rng, ok := fr.ranges[key]; ok {
				for _, ptr := range created[rng[0]:rng[1]] {
					delete(order, ptr)
				}
			} else {
				fr.keys = append(fr.keys, key)
			}
			fr.curKey = key
			fr.from = len(created)
			skip()
			if at >= n || text[at] != ':' {
				return ucJSONVal{}, nil, &ucJSONWalkErr{offset: at, message: "Expected ':' after property name in JSON"}
			}
			at++
			pointer = fr.pointer + "/" + ucEscapePointer(key)
			state = stValue
		case stAfter:
			val := currentVal
			hasCurrent = false
			if len(stack) == 0 {
				rootVal = val
				goto done
			}
			fr := &stack[len(stack)-1]
			var closeByte byte
			if fr.isObj {
				fr.objVal.setKey(fr.curKey, val)
				fr.ranges[fr.curKey] = [2]int{fr.from, len(created)}
				closeByte = '}'
			} else {
				fr.items = append(fr.items, val)
				fr.index++
				closeByte = ']'
			}
			skip()
			if at >= n {
				return ucJSONVal{}, nil, &ucJSONWalkErr{offset: at, message: "Unexpected end of JSON input"}
			}
			c := text[at]
			if c == closeByte {
				at++
				popped := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if popped.isObj {
					order[popped.pointer] = popped.keys
					currentVal = popped.objVal
				} else {
					currentVal = ucJSONVal{kind: ucJSONArray, arr: popped.items}
				}
				hasCurrent = true
			} else if c == ',' {
				at++
				skip()
				if fr.isObj {
					state = stKey
				} else {
					pointer = fmt.Sprintf("%s/%d", fr.pointer, fr.index)
					state = stValue
				}
			} else {
				return ucJSONVal{}, nil, &ucJSONWalkErr{offset: at, message: "Unexpected token in JSON"}
			}
		}
	}
done:
	_ = hasCurrent
	skip()
	if at != n {
		return ucJSONVal{}, nil, &ucJSONWalkErr{offset: at, message: "Unexpected non-whitespace character after JSON"}
	}
	return rootVal, order, nil
}

func ucJSONLocationAt(text string, offset, line, col int) (int, int) {
	if offset > len(text) {
		offset = len(text)
	}
	prevCR := false
	for _, ch := range text[:offset] {
		if ch == '\r' {
			line++
			col = 1
			prevCR = true
		} else if ch == '\n' {
			if !prevCR {
				line++
				col = 1
			}
			prevCR = false
		} else {
			col++
			prevCR = false
		}
	}
	return line, col
}

func ucJSONError(msg string, line, col int) *PeleError {
	return NewPeleError(fmt.Sprintf("%s (line %d, column %d)", msg, line, col), ErrorSyntax).
		WithDiagramType(DiagramUsecase).
		WithLocation(SourceLocation{Line: line, Column: col})
}

func ucParseOrderedJSON(text string, originFn func() (int, int)) (ucOrderedJSON, *PeleError) {
	root, propOrder, walkErr := ucParseJSONIter(text)
	if walkErr == nil {
		if root.kind == ucJSONObject {
			return ucOrderedJSON{value: root, propertyOrder: propOrder}, nil
		}
		line, col := originFn()
		return ucOrderedJSON{}, ucJSONError("JSON value must have an object root", line, col)
	}
	shown := WrittenCodes(text)
	err := walkErr
	if shown != text {
		if _, _, e2 := ucParseJSONIter(shown); e2 != nil {
			err = e2
		}
	}
	origLine, origCol := originFn()
	line, col := ucJSONLocationAt(shown, err.offset, origLine, origCol)
	return ucOrderedJSON{}, ucJSONError("Invalid JSON: "+err.message, line, col)
}

// --- Drafts & Resolver ---

type ucDraftLabel struct {
	text      string
	labelType ucLabelType
	span      ucSpan
}

type ucPropVal struct {
	isBool bool
	str    string
	b      bool
}

type ucDraftProp struct {
	key       string
	val       ucPropVal
	span      ucSpan
	keySpan   ucSpan
	valueSpan ucSpan
}

type ucElemKind int

const (
	ucElemActor ucElemKind = iota
	ucElemUsecase
)

func (k ucElemKind) symKind() ucSymbolKind {
	if k == ucElemActor {
		return ucSymActor
	}
	return ucSymUsecase
}

type ucDraftElement struct {
	id         string
	kind       ucElemKind
	label      ucDraftLabel
	span       ucSpan
	generated  bool
	parent     string
	parentSpan ucSpan
	hasParent  bool
	shape      *ucUseCaseShape
	metadata   []ucDraftProp
	hasMeta    bool
	stereotype string
	hasStereo  bool
	classes    []string
}

type ucDraftBoundary struct {
	id        string
	label     ucDraftLabel
	span      ucSpan
	generated bool
	classes   []string
}

type ucDraftJSON struct {
	id            string
	value         ucJSONVal
	propertyOrder map[string][]string
	span          ucSpan
	classes       []string
}

type ucDraftEndpoint struct {
	id        string
	label     ucDraftLabel
	span      ucSpan
	generated bool
	declares  bool
	classed   bool
}

type ucDraftRel struct {
	source    ucDraftEndpoint
	target    ucDraftEndpoint
	span      ucSpan
	id        string
	hasID     bool
	idSpan    ucSpan
	relType   ucRelType
	arrowType ucArrow
	label     *ucDraftLabel
	minLen    int
}

type ucDraftNote struct {
	target string
	span   ucSpan
	label  ucDraftLabel
}

type ucDraftMeta struct {
	target     string
	span       ucSpan
	properties []ucDraftProp
}

type ucDraftClassAssign struct {
	targets []ucTargetRef
	classes []string
}

type ucTargetRef struct {
	id   string
	span ucSpan
}

type ucDraftStyleAssign struct {
	target string
	span   ucSpan
	styles []string
}

type ucDraftClassDef struct {
	ids    []string
	styles []string
}

type ucDrafts struct {
	elements   []ucDraftElement
	boundaries []ucDraftBoundary
	jsons      []ucDraftJSON
	rels       []ucDraftRel
	notes      []ucDraftNote
	metadata   []ucDraftMeta
	classes    []ucDraftClassAssign
	styles     []ucDraftStyleAssign
	classDefs  []ucDraftClassDef
	direction  *ucDirection
	accTitle   string
	accDescr   string
}

type ucOrigin struct {
	kind      ucSymbolKind
	span      ucSpan
	generated bool
	label     string
	hasLabel  bool
}

type ucElemState struct {
	kind       ucElemKind
	id         string
	label      ucDraftLabel
	span       ucSpan
	parent     string
	parentSpan ucSpan
	hasParent  bool
	shape      *ucUseCaseShape
	stereotype string
	hasStereo  bool
	stereoSpan ucSpan
	classes    []string
	actorType  *ucActorType
	icon       *string
	business   *bool
}

type ucBoundState struct {
	id           string
	label        ucDraftLabel
	span         ucSpan
	classes      []string
	boundaryType *ucBoundaryType
	members      []string
}

func ucPushUnique(dst *[]string, vals []string) {
	if len(vals) == 0 {
		return
	}
	seen := make(map[string]struct{}, len(*dst))
	for _, s := range *dst {
		seen[s] = struct{}{}
	}
	for _, v := range vals {
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			*dst = append(*dst, v)
		}
	}
}

func ucInferKind(props []ucDraftProp) string {
	actor, usecase, boundary, edge := true, true, true, true
	for _, prop := range props {
		switch prop.key {
		case "icon":
			actor, usecase, boundary, edge = true, false, false, false
		case "animate", "animation":
			actor, usecase, boundary, edge = false, false, false, true
		case "type":
			actor, usecase, boundary, edge = false, false, false, false
			if !prop.val.isBool {
				switch prop.val.str {
				case "rect", "package":
					boundary = true
				case "normal", "hollow", "awesome":
					actor = true
				}
			}
		case "business":
			boundary, edge = false, false
		default:
			return ""
		}
	}
	count := 0
	for _, b := range [4]bool{actor, usecase, boundary, edge} {
		if b {
			count++
		}
	}
	if count != 1 {
		return ""
	}
	switch {
	case actor:
		return "actor"
	case usecase:
		return "usecase"
	case boundary:
		return "boundary"
	default:
		return "edge"
	}
}

func ucResolve(src string, drafts ucDrafts, title string, origin *SourceMap) (*UsecaseModel, *PeleError) {
	model := &UsecaseModel{
		Direction:  ucDirTB,
		Actors:     make(map[string]*UsecaseActor),
		UseCases:   make(map[string]*UsecaseElement),
		Boundaries: make(map[string]*UsecaseBoundary),
		Notes:      make(map[string]*UsecaseNote),
		JSONNodes:  make(map[string]*UsecaseJSONNode),
		ClassDefs:  make(map[string]UsecaseClassDef),
	}
	symbols := make(map[string]ucOrigin)
	var elemKeys []string
	elements := make(map[string]*ucElemState)
	var boundKeys []string
	boundaries := make(map[string]*ucBoundState)
	edgeIndex := make(map[string]int)
	first := make(map[string]int)

	at := func(sp ucSpan) string {
		return ucLocationText(src, sp.start, sp.end, origin)
	}
	makeErr := func(msg string, sp ucSpan) *PeleError {
		line, col := ucLineColumn(src, sp.start, origin)
		return NewPeleError(msg, ErrorSemantic).
			WithDiagramType(DiagramUsecase).
			WithLocation(SourceLocation{Line: line, Column: col})
	}
	fail := func(msg string, sp ucSpan) *PeleError {
		return makeErr(fmt.Sprintf("%s at %s", msg, at(sp)), sp)
	}
	conflict := func(msg string, cur, prev ucSpan, curLbl, prevLbl string, hasCurLbl, hasPrevLbl bool) *PeleError {
		curSuf := ""
		if hasCurLbl {
			curSuf = fmt.Sprintf(` (label "%s")`, curLbl)
		}
		prevSuf := ""
		if hasPrevLbl {
			prevSuf = fmt.Sprintf(` (label "%s")`, prevLbl)
		}
		return makeErr(fmt.Sprintf("%s at %s%s; previous declaration at %s%s", msg, at(cur), curSuf, at(prev), prevSuf), cur)
	}
	invalid := func(id, kind string, prop ucDraftProp) *PeleError {
		return fail(fmt.Sprintf("Metadata property '%s' is invalid for %s '%s'", prop.key, kind, id), prop.keySpan)
	}
	mention := func(id string, off int) {
		if prev, ok := first[id]; !ok || off < prev {
			first[id] = off
		}
	}
	claim := func(id string, sp ucSpan, generated bool, labelText string, kind ucSymbolKind) *PeleError {
		orig, ok := symbols[id]
		if !ok {
			return nil
		}
		if orig.kind != kind {
			return conflict(
				fmt.Sprintf("ID '%s' is declared as both %s and %s", id, orig.kind.str(), kind.str()),
				sp, orig.span, labelText, orig.label, generated, orig.generated && orig.hasLabel,
			)
		}
		if orig.generated || generated {
			return conflict(
				fmt.Sprintf("Generated ID '%s' collides with another declaration", id),
				sp, orig.span, labelText, orig.label, generated, orig.generated && orig.hasLabel,
			)
		}
		return nil
	}
	unique := func(id string, kind ucSymbolKind, sp ucSpan) *PeleError {
		if prev, ok := symbols[id]; ok {
			return conflict(
				fmt.Sprintf("ID '%s' is declared more than once (%s and %s)", id, prev.kind.str(), kind.str()),
				sp, prev.span, "", prev.label, false, prev.generated && prev.hasLabel,
			)
		}
		symbols[id] = ucOrigin{kind: kind, span: sp}
		return nil
	}

	applyActorProp := func(st *ucElemState, prop ucDraftProp, replace bool) *PeleError {
		switch {
		case prop.key == "type" && !prop.val.isBool && (prop.val.str == "normal" || prop.val.str == "hollow" || prop.val.str == "awesome"):
			parsed := ucActorNormal
			if prop.val.str == "hollow" {
				parsed = ucActorHollow
			} else if prop.val.str == "awesome" {
				parsed = ucActorAwesome
			}
			if !replace && st.actorType != nil && *st.actorType != parsed {
				return conflict(fmt.Sprintf("Actor '%s' has conflicting type metadata", st.id), prop.keySpan, st.span, "", "", false, false)
			}
			st.actorType = &parsed
		case prop.key == "icon" && !prop.val.isBool:
			if !replace && st.icon != nil && *st.icon != prop.val.str {
				return conflict(fmt.Sprintf("Actor '%s' has conflicting icon metadata", st.id), prop.keySpan, st.span, "", "", false, false)
			}
			s := prop.val.str
			st.icon = &s
		case prop.key == "business" && prop.val.isBool:
			if !replace && st.business != nil && *st.business != prop.val.b {
				return conflict(fmt.Sprintf("Actor '%s' has conflicting business metadata", st.id), prop.keySpan, st.span, "", "", false, false)
			}
			b := prop.val.b
			st.business = &b
		default:
			return invalid(st.id, "actor", prop)
		}
		return nil
	}

	applyElemMeta := func(st *ucElemState, props []ucDraftProp, replace bool) *PeleError {
		for _, prop := range props {
			if st.kind == ucElemActor {
				if err := applyActorProp(st, prop, replace); err != nil {
					return err
				}
			} else {
				if prop.key == "business" && prop.val.isBool {
					if !replace && st.business != nil && *st.business != prop.val.b {
						return conflict(fmt.Sprintf("Use case '%s' has conflicting business metadata", st.id), prop.keySpan, st.span, "", "", false, false)
					}
					b := prop.val.b
					st.business = &b
				} else {
					return invalid(st.id, "usecase", prop)
				}
			}
		}
		return nil
	}

	publish := func(st *ucElemState) {
		parentID := ""
		if st.hasParent && st.parent != "" {
			parentID = st.parent
		}
		if st.kind == ucElemActor {
			delete(model.UseCases, st.id)
			var styles []string
			if prev, ok := model.Actors[st.id]; ok {
				styles = prev.Styles
			} else {
				model.ActorOrder = append(model.ActorOrder, st.id)
			}
			hasIcon := st.icon != nil && *st.icon != ""
			atVal := ucActorNormal
			if hasIcon {
				atVal = ucActorIcon
			} else if st.actorType != nil {
				atVal = *st.actorType
			}
			iconStr := ""
			if hasIcon {
				iconStr = *st.icon
			}
			biz := st.business != nil && *st.business
			stereo := ""
			if st.hasStereo && st.stereotype != "" {
				stereo = st.stereotype
			}
			model.Actors[st.id] = &UsecaseActor{
				ID:         st.id,
				Label:      st.label.text,
				LabelType:  st.label.labelType,
				ActorType:  atVal,
				Icon:       iconStr,
				Business:   biz,
				Stereotype: stereo,
				ParentID:   parentID,
				Classes:    append([]string(nil), st.classes...),
				Styles:     styles,
			}
		} else {
			delete(model.Actors, st.id)
			var styles []string
			if prev, ok := model.UseCases[st.id]; ok {
				styles = prev.Styles
			} else {
				model.UseCaseOrder = append(model.UseCaseOrder, st.id)
			}
			sh := ucShapeEllipse
			if st.shape != nil {
				sh = *st.shape
			}
			biz := st.business != nil && *st.business
			stereo := ""
			if st.hasStereo && st.stereotype != "" {
				stereo = st.stereotype
			}
			model.UseCases[st.id] = &UsecaseElement{
				ID:         st.id,
				Label:      st.label.text,
				LabelType:  st.label.labelType,
				Shape:      sh,
				Business:   biz,
				Stereotype: stereo,
				ParentID:   parentID,
				Classes:    append([]string(nil), st.classes...),
				Styles:     styles,
			}
		}
	}

	type declRef struct {
		offset int
		kind   int // 0=elem, 1=boundary, 2=json, 3=edgeID
		idx    int
	}
	var decls []declRef
	for _, rel := range drafts.rels {
		mention(rel.source.id, rel.source.span.start)
		mention(rel.target.id, rel.target.span.start)
	}
	for idx, d := range drafts.elements {
		mention(d.id, d.span.start)
		decls = append(decls, declRef{offset: d.span.start, kind: 0, idx: idx})
	}
	for idx, d := range drafts.boundaries {
		mention(d.id, d.span.start)
		decls = append(decls, declRef{offset: d.span.start, kind: 1, idx: idx})
	}
	for idx, d := range drafts.jsons {
		mention(d.id, d.span.start)
		decls = append(decls, declRef{offset: d.span.start, kind: 2, idx: idx})
	}
	for idx, rel := range drafts.rels {
		if rel.hasID {
			decls = append(decls, declRef{offset: rel.idSpan.start, kind: 3, idx: idx})
		}
	}
	sort.SliceStable(decls, func(i, j int) bool { return decls[i].offset < decls[j].offset })

	for _, decl := range decls {
		switch decl.kind {
		case 0:
			d := &drafts.elements[decl.idx]
			if err := claim(d.id, d.span, d.generated, d.label.text, d.kind.symKind()); err != nil {
				return nil, err
			}
			hasNonEmptyParent := d.hasParent && d.parent != ""
			if existing, ok := elements[d.id]; ok {
				if existing.label.text != d.label.text || existing.label.labelType != d.label.labelType {
					return nil, conflict(fmt.Sprintf("ID '%s' has conflicting labels", d.id), d.span, existing.span, "", "", false, false)
				}
				if d.shape != nil && existing.shape != nil && *d.shape != *existing.shape {
					return nil, conflict(fmt.Sprintf("Use case '%s' has conflicting shapes", d.id), d.span, existing.span, "", "", false, false)
				}
				if hasNonEmptyParent && existing.hasParent && existing.parent != "" && d.parent != existing.parent {
					return nil, conflict(fmt.Sprintf("Element '%s' belongs to more than one system boundary", d.id), d.parentSpan, existing.parentSpan, "", "", false, false)
				}
				if d.hasStereo && existing.hasStereo && d.stereotype != existing.stereotype {
					return nil, conflict(fmt.Sprintf("Element '%s' has conflicting stereotypes", d.id), d.span, existing.stereoSpan, "", "", false, false)
				}
				if existing.shape == nil && d.shape != nil {
					sh := *d.shape
					existing.shape = &sh
				}
				if !existing.hasParent && hasNonEmptyParent {
					existing.hasParent = true
					existing.parent = d.parent
					existing.parentSpan = d.parentSpan
				}
				if !existing.hasStereo && d.hasStereo {
					existing.hasStereo = true
					existing.stereotype = d.stereotype
					existing.stereoSpan = d.span
				}
				ucPushUnique(&existing.classes, d.classes)
				if d.hasMeta {
					if err := applyElemMeta(existing, d.metadata, false); err != nil {
						return nil, err
					}
				}
			} else {
				var shPtr *ucUseCaseShape
				if d.shape != nil {
					sh := *d.shape
					shPtr = &sh
				}
				st := &ucElemState{
					kind:       d.kind,
					id:         d.id,
					label:      d.label,
					span:       d.span,
					parent:     d.parent,
					parentSpan: d.parentSpan,
					hasParent:  hasNonEmptyParent,
					shape:      shPtr,
					stereotype: d.stereotype,
					hasStereo:  d.hasStereo,
					stereoSpan: d.span,
					classes:    append([]string(nil), d.classes...),
				}
				if d.hasMeta {
					if err := applyElemMeta(st, d.metadata, false); err != nil {
						return nil, err
					}
				}
				elements[d.id] = st
				elemKeys = append(elemKeys, d.id)
				symbols[d.id] = ucOrigin{
					kind:      d.kind.symKind(),
					span:      d.span,
					generated: d.generated,
					label:     d.label.text,
					hasLabel:  true,
				}
			}
		case 1:
			d := &drafts.boundaries[decl.idx]
			if err := claim(d.id, d.span, d.generated, d.label.text, ucSymBoundary); err != nil {
				return nil, err
			}
			if existing, ok := boundaries[d.id]; ok {
				if existing.label.text != d.label.text || existing.label.labelType != d.label.labelType {
					return nil, conflict(fmt.Sprintf("Boundary '%s' has conflicting titles", d.id), d.span, existing.span, "", "", false, false)
				}
				ucPushUnique(&existing.classes, d.classes)
			} else {
				boundaries[d.id] = &ucBoundState{
					id:      d.id,
					label:   d.label,
					span:    d.span,
					classes: append([]string(nil), d.classes...),
				}
				boundKeys = append(boundKeys, d.id)
				symbols[d.id] = ucOrigin{
					kind:      ucSymBoundary,
					span:      d.span,
					generated: d.generated,
					label:     d.label.text,
					hasLabel:  true,
				}
			}
		case 2:
			d := &drafts.jsons[decl.idx]
			if err := unique(d.id, ucSymJSON, d.span); err != nil {
				return nil, err
			}
		case 3:
			rel := &drafts.rels[decl.idx]
			if rel.hasID {
				if err := unique(rel.id, ucSymEdge, rel.idSpan); err != nil {
					return nil, err
				}
			}
		}
	}

	sort.SliceStable(elemKeys, func(i, j int) bool { return first[elemKeys[i]] < first[elemKeys[j]] })
	for _, id := range elemKeys {
		publish(elements[id])
	}

	sort.SliceStable(boundKeys, func(i, j int) bool { return first[boundKeys[i]] < first[boundKeys[j]] })
	for _, id := range boundKeys {
		st := boundaries[id]
		model.BoundOrder = append(model.BoundOrder, st.id)
		model.Boundaries[st.id] = &UsecaseBoundary{
			ID:           st.id,
			Label:        st.label.text,
			LabelType:    st.label.labelType,
			BoundaryType: ucBoundaryRect,
		}
	}

	jsonOrder := make([]int, len(drafts.jsons))
	for i := range drafts.jsons {
		jsonOrder[i] = i
	}
	sort.SliceStable(jsonOrder, func(i, j int) bool {
		return first[drafts.jsons[jsonOrder[i]].id] < first[drafts.jsons[jsonOrder[j]].id]
	})
	for _, idx := range jsonOrder {
		d := &drafts.jsons[idx]
		model.JSONOrder = append(model.JSONOrder, d.id)
		model.JSONNodes[d.id] = &UsecaseJSONNode{
			ID:            d.id,
			Value:         d.value,
			PropertyOrder: d.propertyOrder,
			Classes:       d.classes,
		}
	}

	anonymous := 0
	for i := range drafts.rels {
		d := &drafts.rels[i]
		resolveEndpoint := func(end *ucDraftEndpoint) (ucSymbolKind, *PeleError) {
			if end.classed && !end.declares {
				return 0, fail(fmt.Sprintf("Relationship endpoint '%s' uses ::: without declaring the node", end.id), end.span)
			}
			if orig, ok := symbols[end.id]; ok {
				return orig.kind, nil
			}
			sh := ucShapeEllipse
			elements[end.id] = &ucElemState{
				kind:  ucElemUsecase,
				id:    end.id,
				label: end.label,
				span:  end.span,
				shape: &sh,
			}
			elemKeys = append(elemKeys, end.id)
			symbols[end.id] = ucOrigin{
				kind:      ucSymUsecase,
				span:      end.span,
				generated: end.generated,
				label:     end.label.text,
				hasLabel:  true,
			}
			mention(end.id, end.span.start)
			return ucSymUsecase, nil
		}
		srcKind, err := resolveEndpoint(&d.source)
		if err != nil {
			return nil, err
		}
		dstKind, err := resolveEndpoint(&d.target)
		if err != nil {
			return nil, err
		}
		isRelated := func(k ucSymbolKind) bool {
			return k == ucSymActor || k == ucSymUsecase || k == ucSymJSON
		}
		if !isRelated(srcKind) {
			return nil, conflict(fmt.Sprintf("Relationship source '%s' cannot be %s", d.source.id, srcKind.str()), d.source.span, symbols[d.source.id].span, "", "", false, false)
		}
		if !isRelated(dstKind) {
			return nil, conflict(fmt.Sprintf("Relationship target '%s' cannot be %s", d.target.id, dstKind.str()), d.target.span, symbols[d.target.id].span, "", "", false, false)
		}
		if (d.relType == ucRelInclude || d.relType == ucRelExtend) && (srcKind != ucSymUsecase || dstKind != ucSymUsecase) {
			return nil, fail(fmt.Sprintf("%s relationship requires use-case endpoints", d.relType.str()), d.span)
		}
		if d.relType == ucRelGeneralization && (srcKind == ucSymJSON || srcKind != dstKind) {
			return nil, fail("Generalization requires actor-to-actor or use-case-to-use-case endpoints", d.span)
		}
		if d.relType == ucRelAssociation && (srcKind == ucSymJSON || dstKind == ucSymJSON) && !d.arrowType.isJSONAllowed() {
			return nil, fail(fmt.Sprintf("JSON relationship '%s' to '%s' permits only point, reversed-point, or markerless solid association", d.source.id, d.target.id), d.span)
		}
		id := d.id
		if !d.hasID {
			id = fmt.Sprintf("edge-%d", anonymous)
			anonymous++
		}
		rel := UsecaseRelationship{
			ID:         id,
			ExplicitID: d.hasID,
			Source:     d.source.id,
			Target:     d.target.id,
			RelType:    d.relType,
			ArrowType:  d.arrowType,
			MinLen:     d.minLen,
		}
		if d.label != nil {
			rel.Label = d.label.text
			rel.HasLabel = true
			rel.LabelType = d.label.labelType
		}
		edgeIndex[id] = len(model.Rels)
		model.Rels = append(model.Rels, rel)
	}

	// Reorder actors and use cases by first mention after implicit endpoints were added.
	sort.SliceStable(elemKeys, func(i, j int) bool { return first[elemKeys[i]] < first[elemKeys[j]] })
	prevActors := model.Actors
	prevUCs := model.UseCases
	model.ActorOrder = nil
	model.Actors = make(map[string]*UsecaseActor)
	model.UseCaseOrder = nil
	model.UseCases = make(map[string]*UsecaseElement)
	for _, id := range elemKeys {
		if a, ok := prevActors[id]; ok {
			model.ActorOrder = append(model.ActorOrder, id)
			model.Actors[id] = a
		} else if u, ok := prevUCs[id]; ok {
			model.UseCaseOrder = append(model.UseCaseOrder, id)
			model.UseCases[id] = u
		} else {
			publish(elements[id])
		}
	}

	for _, meta := range drafts.metadata {
		orig, ok := symbols[meta.target]
		if !ok {
			suffix := ""
			if inf := ucInferKind(meta.properties); inf != "" {
				suffix = fmt.Sprintf(" (metadata implies %s)", inf)
			}
			return nil, fail(fmt.Sprintf("Metadata target '%s' is unresolved%s", meta.target, suffix), meta.span)
		}
		switch orig.kind {
		case ucSymActor, ucSymUsecase:
			if err := applyElemMeta(elements[meta.target], meta.properties, true); err != nil {
				return nil, err
			}
		case ucSymEdge:
			eIdx := edgeIndex[meta.target]
			edge := &model.Rels[eIdx]
			for _, prop := range meta.properties {
				switch {
				case prop.key == "animate" && prop.val.isBool:
					edge.Animate = prop.val.b
				case prop.key == "animation" && !prop.val.isBool && (prop.val.str == "fast" || prop.val.str == "slow"):
					if prop.val.str == "fast" {
						edge.Animation = ucAnimFast
					} else {
						edge.Animation = ucAnimSlow
					}
					edge.Animate = true
				default:
					return nil, invalid(meta.target, orig.kind.str(), prop)
				}
			}
		case ucSymBoundary:
			b := boundaries[meta.target]
			for _, prop := range meta.properties {
				if prop.key == "type" && !prop.val.isBool && (prop.val.str == "rect" || prop.val.str == "package") {
					bt := ucBoundaryRect
					if prop.val.str == "package" {
						bt = ucBoundaryPackage
					}
					b.boundaryType = &bt
				} else {
					return nil, invalid(meta.target, orig.kind.str(), prop)
				}
			}
		case ucSymJSON:
			if len(meta.properties) > 0 {
				return nil, invalid(meta.target, orig.kind.str(), meta.properties[0])
			}
		}
	}

	for i := range model.Rels {
		if model.Rels[i].Animation != ucAnimNone {
			model.Rels[i].Animate = true
		}
	}

	for _, id := range elemKeys {
		st := elements[id]
		if st.kind == ucElemActor {
			hasIcon := st.icon != nil && *st.icon != ""
			if hasIcon && st.actorType != nil && *st.actorType != ucActorNormal {
				return nil, fail(fmt.Sprintf("Actor '%s' cannot combine icon with type '%s'", st.id, st.actorType.str()), st.span)
			}
			if st.business != nil && *st.business && (hasIcon || (st.actorType != nil && *st.actorType == ucActorAwesome)) {
				return nil, fail(fmt.Sprintf("Business actor '%s' must use normal or hollow geometry", st.id), st.span)
			}
		} else {
			if st.shape != nil && *st.shape == ucShapeRect && st.business != nil && *st.business {
				return nil, fail(fmt.Sprintf("Rectangular use case '%s' cannot be a business use case", st.id), st.span)
			}
		}
		publish(st)
	}

	elemOrder := make([]int, len(drafts.elements))
	for i := range drafts.elements {
		elemOrder[i] = i
	}
	sort.SliceStable(elemOrder, func(i, j int) bool {
		return drafts.elements[elemOrder[i]].span.start < drafts.elements[elemOrder[j]].span.start
	})
	for _, idx := range elemOrder {
		d := &drafts.elements[idx]
		if d.hasParent && d.parent != "" {
			if b, ok := boundaries[d.parent]; ok {
				found := false
				for _, m := range b.members {
					if m == d.id {
						found = true
						break
					}
				}
				if !found {
					b.members = append(b.members, d.id)
				}
			}
		}
	}
	for _, id := range boundKeys {
		st := boundaries[id]
		if b, ok := model.Boundaries[st.id]; ok {
			if st.boundaryType != nil {
				b.BoundaryType = *st.boundaryType
			}
			b.Members = append([]string(nil), st.members...)
			b.Classes = append([]string(nil), st.classes...)
		}
	}

	for noteIdx, d := range drafts.notes {
		orig, ok := symbols[d.target]
		if !ok {
			return nil, fail(fmt.Sprintf("Note target '%s' is unresolved", d.target), d.span)
		}
		if orig.kind != ucSymActor && orig.kind != ucSymUsecase {
			return nil, conflict(fmt.Sprintf("Note target '%s' must be an actor or use case, not %s", d.target, orig.kind.str()), d.span, orig.span, "", "", false, false)
		}
		id := fmt.Sprintf("note-%d", noteIdx)
		model.NoteOrder = append(model.NoteOrder, id)
		model.Notes[id] = &UsecaseNote{
			ID:        id,
			Target:    d.target,
			Label:     d.label.text,
			LabelType: d.label.labelType,
		}
	}

	for _, def := range drafts.classDefs {
		for _, id := range def.ids {
			model.ClassDefs[id] = UsecaseClassDef{
				ID:     id,
				Styles: append([]string(nil), def.styles...),
			}
		}
	}

	applyClasses := func(id string, sp ucSpan, classes []string) *PeleError {
		orig, ok := symbols[id]
		if !ok {
			return fail(fmt.Sprintf("Class/style target '%s' is unresolved or anonymous", id), sp)
		}
		var target *[]string
		switch orig.kind {
		case ucSymActor:
			if a := model.Actors[id]; a != nil {
				target = &a.Classes
			}
		case ucSymUsecase:
			if u := model.UseCases[id]; u != nil {
				target = &u.Classes
			}
		case ucSymBoundary:
			if b := model.Boundaries[id]; b != nil {
				target = &b.Classes
			}
		case ucSymJSON:
			if j := model.JSONNodes[id]; j != nil {
				target = &j.Classes
			}
		case ucSymEdge:
			if idx, ok := edgeIndex[id]; ok {
				target = &model.Rels[idx].Classes
			}
		}
		if target == nil {
			return fail(fmt.Sprintf("Class/style target '%s' is unresolved or anonymous", id), sp)
		}
		ucPushUnique(target, classes)
		return nil
	}
	for _, assign := range drafts.classes {
		for _, t := range assign.targets {
			if err := applyClasses(t.id, t.span, assign.classes); err != nil {
				return nil, err
			}
		}
	}

	applyStyles := func(id string, sp ucSpan, styles []string) *PeleError {
		orig, ok := symbols[id]
		if !ok {
			return fail(fmt.Sprintf("Class/style target '%s' is unresolved or anonymous", id), sp)
		}
		var target *[]string
		switch orig.kind {
		case ucSymActor:
			if a := model.Actors[id]; a != nil {
				target = &a.Styles
			}
		case ucSymUsecase:
			if u := model.UseCases[id]; u != nil {
				target = &u.Styles
			}
		case ucSymBoundary:
			if b := model.Boundaries[id]; b != nil {
				target = &b.Styles
			}
		case ucSymJSON:
			if j := model.JSONNodes[id]; j != nil {
				target = &j.Styles
			}
		case ucSymEdge:
			if idx, ok := edgeIndex[id]; ok {
				target = &model.Rels[idx].Styles
			}
		}
		if target == nil {
			return fail(fmt.Sprintf("Class/style target '%s' is unresolved or anonymous", id), sp)
		}
		*target = append(*target, styles...)
		return nil
	}
	for _, assign := range drafts.styles {
		if err := applyStyles(assign.target, assign.span, assign.styles); err != nil {
			return nil, err
		}
	}

	if drafts.direction != nil {
		model.Direction = *drafts.direction
	}
	model.Title = title
	model.AccTitle = drafts.accTitle
	model.AccDescr = CollapseNewlineWS(drafts.accDescr)
	return model, nil
}

// --- Parser ---

func ucIsArrow(t ucTok) bool {
	switch t {
	case ucTokDependencyArrow, ucTokGeneralization, ucTokForwardSolid, ucTokBackwardSolid,
		ucTokMarkerlessSolid, ucTokForwardCircle, ucTokBackwardCircle, ucTokForwardCross, ucTokBackwardCross:
		return true
	}
	return false
}

func ucIsLine(t ucTok) bool {
	switch t {
	case ucTokNewline, ucTokComment, ucTokAccTitleLine, ucTokAccDescrLine, ucTokAccDescrBlock,
		ucTokDirection, ucTokActor, ucTokSystemBoundary, ucTokNote, ucTokJSONDeclStart,
		ucTokClassDef, ucTokClass, ucTokStyle, ucTokIdentifier, ucTokPlainString, ucTokMarkdownString:
		return true
	}
	return false
}

func ucIsRelation(t ucTok) bool {
	return t == ucTokIdentifier || ucIsArrow(t)
}

func ucIsStylePart(t ucTok) bool {
	if t.isWord() {
		return true
	}
	switch t {
	case ucTokPlainString, ucTokNumber, ucTokHashColor, ucTokCSSIdentifier, ucTokCSSEscapedComma,
		ucTokDash, ucTokDot, ucTokPercent, ucTokCSSPunctuation, ucTokColon, ucTokLParen,
		ucTokRParen, ucTokLBracket, ucTokRBracket, ucTokLBrace, ucTokRBrace, ucTokAt, ucTokMarkerlessSolid:
		return true
	}
	return false
}

func ucFollowsName(t ucTok) bool {
	switch t {
	case ucTokStereotypeStart, ucTokClassSeparator, ucTokIdentifier, ucTokNewline, ucTokEOF:
		return true
	}
	return ucIsArrow(t)
}

func ucIsBoundaryLine(t ucTok) bool {
	switch t {
	case ucTokNewline, ucTokComment, ucTokActor, ucTokIdentifier, ucTokPlainString, ucTokMarkdownString:
		return true
	}
	return false
}

func ucClosesLabel(t ucTok) bool {
	switch t {
	case ucTokForwardSolid, ucTokMarkerlessSolid, ucTokForwardCircle, ucTokForwardCross:
		return true
	}
	return false
}

func ucIsMetadataFirst(t ucTok) bool {
	return t == ucTokNewline || t == ucTokIdentifier || t == ucTokPlainString || t == ucTokRBrace
}

func ucIsKey(t ucTok) bool {
	return t == ucTokIdentifier || t == ucTokPlainString
}

func ucIsForbidden(word string) bool {
	switch strings.ToLower(word) {
	case "allowmixing", "newpage", "package", "rectangle", "skinparam":
		return true
	}
	return false
}

func ucGeneratedID(label string) string {
	var b strings.Builder
	b.Grow(len(label))
	for _, r := range label {
		if r < 128 && ucIsWord(byte(r)) {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

type ucItem struct {
	id         string
	label      ucDraftLabel
	span       ucSpan
	generated  bool
	shape      *ucUseCaseShape
	metadata   []ucDraftProp
	hasMeta    bool
	stereotype string
	hasStereo  bool
	classes    []string
	explicit   bool
}

type ucTail struct {
	explicitID     string
	hasExplicitID  bool
	explicitIDSpan ucSpan
	relType        ucRelType
	arrowType      ucArrow
	label          *ucDraftLabel
	minLen         int
	target         ucItem
	span           ucSpan
}

type ucParser struct {
	src         string
	origin      *SourceMap
	tokens      ucTokens
	p           int
	drafts      ucDrafts
	parent      string
	parentSpan  ucSpan
	hasParent   bool
	pendingJSON [][2]int
}

func (pr *ucParser) tok(k int) ucTok { return pr.tokens.types[k] }
func (pr *ucParser) cur() ucTok      { return pr.tokens.types[pr.p] }
func (pr *ucParser) image(k int) string {
	return pr.src[pr.tokens.starts[k]:pr.tokens.ends[k]]
}
func (pr *ucParser) span(k int) ucSpan {
	return ucSpan{pr.tokens.starts[k], pr.tokens.ends[k]}
}

func (pr *ucParser) fail(detail string) *PeleError {
	s := pr.tokens.starts[pr.p]
	e := pr.tokens.ends[pr.p]
	line, col := ucLineColumn(pr.src, s, pr.origin)
	return NewPeleError(
		fmt.Sprintf("Error parsing usecase diagram: %s at %s", detail, ucLocationText(pr.src, s, e, pr.origin)),
		ErrorSyntax,
	).WithDiagramType(DiagramUsecase).WithLocation(SourceLocation{Line: line, Column: col})
}

func (pr *ucParser) mismatch(name string) *PeleError {
	return pr.fail(fmt.Sprintf("Expecting token of type --> %s <-- but found --> '%s' <--", name, pr.image(pr.p)))
}

func (pr *ucParser) expect(t ucTok) (int, *PeleError) {
	if pr.cur() != t {
		return 0, pr.mismatch(t.name())
	}
	k := pr.p
	pr.p++
	return k, nil
}

func (pr *ucParser) noAlt(expected string) *PeleError {
	parts := strings.Split(expected, "|")
	list := make([]string, len(parts))
	for i, seq := range parts {
		list[i] = fmt.Sprintf("  %d. [%s]", i+1, seq)
	}
	return pr.fail(fmt.Sprintf("Expecting: one of these possible Token sequences:\n%s\nbut found: '%s'", strings.Join(list, "\n"), pr.image(pr.p)))
}

func (pr *ucParser) lineEnd() *PeleError {
	if pr.cur() == ucTokNewline {
		pr.p++
		return nil
	}
	if pr.cur() == ucTokEOF {
		return nil
	}
	return pr.noAlt("NEWLINE|EOF")
}

func (pr *ucParser) content(k int) ucSpan {
	trim := 0
	switch pr.tok(k) {
	case ucTokMarkdownString:
		trim = 2
	case ucTokPlainString:
		trim = 1
	}
	return ucSpan{pr.tokens.starts[k] + trim, pr.tokens.ends[k] - trim}
}

func (pr *ucParser) tokenLabel(k int) ucDraftLabel {
	at := pr.content(k)
	lt := ucLabelText
	if pr.tok(k) == ucTokMarkdownString {
		lt = ucLabelMarkdown
	}
	return ucDraftLabel{text: pr.src[at.start:at.end], labelType: lt, span: at}
}

func (pr *ucParser) parseLabel() (ucDraftLabel, *PeleError) {
	t := pr.cur()
	if t == ucTokPlainString || t == ucTokMarkdownString {
		k := pr.p
		pr.p++
		return pr.tokenLabel(k), nil
	}
	if !t.isLabelText() {
		return ucDraftLabel{}, pr.noAlt("PLAIN_STRING|MARKDOWN_STRING|LABEL_TEXT")
	}
	first := pr.p
	for pr.cur().isLabelText() {
		pr.p++
	}
	at := ucSpan{pr.tokens.starts[first], pr.tokens.ends[pr.p-1]}
	return ucDraftLabel{text: pr.src[at.start:at.end], labelType: ucLabelText, span: at}, nil
}

func (pr *ucParser) parseProperty() (ucDraftProp, *PeleError) {
	key := pr.p
	if !ucIsKey(pr.cur()) {
		return ucDraftProp{}, pr.noAlt("IDENTIFIER|PLAIN_STRING")
	}
	pr.p++
	if _, err := pr.expect(ucTokColon); err != nil {
		return ucDraftProp{}, err
	}
	valIdx := pr.p
	vt := pr.cur()
	if !ucIsKey(vt) && vt != ucTokTrue && vt != ucTokFalse {
		return ucDraftProp{}, pr.noAlt("IDENTIFIER|PLAIN_STRING|TRUE|FALSE")
	}
	pr.p++
	keySpan := pr.content(key)
	valSpan := pr.content(valIdx)
	var pv ucPropVal
	switch vt {
	case ucTokTrue:
		pv = ucPropVal{isBool: true, b: true}
	case ucTokFalse:
		pv = ucPropVal{isBool: true, b: false}
	default:
		pv = ucPropVal{str: pr.src[valSpan.start:valSpan.end]}
	}
	return ucDraftProp{
		key:       pr.src[keySpan.start:keySpan.end],
		val:       pv,
		span:      ucSpan{pr.tokens.starts[key], pr.tokens.ends[valIdx]},
		keySpan:   keySpan,
		valueSpan: valSpan,
	}, nil
}

func (pr *ucParser) separatorAhead() bool {
	a, b, c := pr.tok(pr.p), pr.tok(pr.p+1), pr.tok(pr.p+2)
	if a == ucTokComma {
		return ucIsKey(b) || (b == ucTokNewline && (c == ucTokNewline || ucIsKey(c)))
	}
	if a != ucTokNewline {
		return false
	}
	return b == ucTokComma || ucIsKey(b) || (b == ucTokNewline && (c == ucTokNewline || c == ucTokComma || ucIsKey(c)))
}

func (pr *ucParser) parseMetadata() ([]ucDraftProp, *PeleError) {
	if _, err := pr.expect(ucTokMetadataStart); err != nil {
		return nil, err
	}
	var props []ucDraftProp
	for pr.cur() == ucTokNewline {
		pr.p++
	}
	if ucIsKey(pr.cur()) {
		p, err := pr.parseProperty()
		if err != nil {
			return nil, err
		}
		props = append(props, p)
		for pr.separatorAhead() {
			if pr.cur() == ucTokComma {
				pr.p++
			} else {
				for pr.cur() == ucTokNewline {
					pr.p++
				}
				if pr.cur() == ucTokComma {
					pr.p++
				}
			}
			for pr.cur() == ucTokNewline {
				pr.p++
			}
			p, err := pr.parseProperty()
			if err != nil {
				return nil, err
			}
			props = append(props, p)
		}
		if pr.cur() == ucTokComma {
			pr.p++
		}
		for pr.cur() == ucTokNewline {
			pr.p++
		}
	}
	if _, err := pr.expect(ucTokRBrace); err != nil {
		return nil, err
	}
	return props, nil
}

func (pr *ucParser) parseClassSuffix(classes *[]string) *PeleError {
	for {
		pr.p++
		id, err := pr.expect(ucTokIdentifier)
		if err != nil {
			return err
		}
		*classes = append(*classes, pr.image(id))
		if pr.cur() != ucTokComma {
			break
		}
	}
	return nil
}

func (pr *ucParser) parseName(brackets bool) (ucItem, *PeleError) {
	k := pr.p
	t := pr.cur()
	itemSpan := pr.content(k)
	generated := t != ucTokIdentifier
	var id string
	var lbl ucDraftLabel
	var shape *ucUseCaseShape

	switch t {
	case ucTokIdentifier:
		pr.p++
		id = pr.image(k)
		open := pr.cur()
		if open == ucTokLParen || (brackets && open == ucTokLBracket) {
			pr.p++
			var err *PeleError
			lbl, err = pr.parseLabel()
			if err != nil {
				return ucItem{}, err
			}
			closeTok := ucTokRParen
			sh := ucShapeEllipse
			if open == ucTokLBracket {
				closeTok = ucTokRBracket
				sh = ucShapeRect
			}
			if _, err := pr.expect(closeTok); err != nil {
				return ucItem{}, err
			}
			shape = &sh
		} else {
			lbl = pr.tokenLabel(k)
		}
	case ucTokPlainString, ucTokMarkdownString:
		pr.p++
		lbl = pr.tokenLabel(k)
		id = ucGeneratedID(lbl.text)
	default:
		return ucItem{}, pr.noAlt("IDENTIFIER|PLAIN_STRING|MARKDOWN_STRING")
	}

	return ucItem{
		id:        id,
		label:     lbl,
		span:      itemSpan,
		generated: generated,
		shape:     shape,
	}, nil
}

func (pr *ucParser) parseElement(actor bool) (ucItem, *PeleError) {
	item, err := pr.parseName(!actor)
	if err != nil {
		return ucItem{}, err
	}
	if actor {
		item.shape = nil
	}
	if pr.cur() == ucTokMetadataStart {
		props, err := pr.parseMetadata()
		if err != nil {
			return ucItem{}, err
		}
		item.metadata = props
		item.hasMeta = true
	}
	if pr.cur() == ucTokStereotypeStart {
		pr.p++
		textTok, err := pr.expect(ucTokStereotypeText)
		if err != nil {
			return ucItem{}, err
		}
		if _, err := pr.expect(ucTokStereotypeEnd); err != nil {
			return ucItem{}, err
		}
		item.stereotype = strings.TrimSpace(pr.image(textTok))
		item.hasStereo = true
	}
	if pr.cur() == ucTokClassSeparator {
		if err := pr.parseClassSuffix(&item.classes); err != nil {
			return ucItem{}, err
		}
	}
	item.explicit = item.shape != nil || item.hasMeta || item.hasStereo
	return item, nil
}

func (pr *ucParser) draftElement(item *ucItem, kind ucElemKind) ucDraftElement {
	return ucDraftElement{
		id:         item.id,
		kind:       kind,
		label:      item.label,
		span:       item.span,
		generated:  item.generated,
		parent:     pr.parent,
		parentSpan: pr.parentSpan,
		hasParent:  pr.hasParent,
		shape:      item.shape,
		metadata:   item.metadata,
		hasMeta:    item.hasMeta,
		stereotype: item.stereotype,
		hasStereo:  item.hasStereo,
		classes:    item.classes,
	}
}

func ucDraftEndpointOf(item *ucItem, declares bool) ucDraftEndpoint {
	return ucDraftEndpoint{
		id:        item.id,
		label:     item.label,
		span:      item.span,
		generated: item.generated,
		declares:  declares,
		classed:   len(item.classes) > 0,
	}
}

func (pr *ucParser) labeledRight(allowForward bool) bool {
	if !pr.cur().isLabelItem() {
		return false
	}
	k := pr.p + 1
	for {
		t := pr.tok(k)
		if t == ucTokMarkerlessSolid || (allowForward && ucClosesLabel(t)) {
			return true
		}
		if !t.isLabelItem() {
			return false
		}
		k++
	}
}

func (pr *ucParser) minLen(k int) int {
	l := pr.tokens.ends[k] - pr.tokens.starts[k]
	dashes := l
	if pr.tok(k) != ucTokMarkerlessSolid {
		dashes = l - 1
	}
	if dashes-1 < 1 {
		return 1
	}
	return dashes - 1
}

func (pr *ucParser) parseRelationTail() (ucTail, *PeleError) {
	first := pr.p
	var explicitID string
	hasExplicitID := false
	var explicitIDSpan ucSpan
	if pr.cur() == ucTokIdentifier && pr.tok(pr.p+1) == ucTokAt {
		explicitID = pr.image(pr.p)
		hasExplicitID = true
		explicitIDSpan = pr.span(pr.p)
		pr.p += 2
	}
	k := pr.p
	t := pr.cur()
	pr.p++

	relType := ucRelAssociation
	arrowType := ucArrowSolid
	var lbl *ucDraftLabel
	minLen := 1

	switch t {
	case ucTokDependencyArrow:
		if _, err := pr.expect(ucTokColon); err != nil {
			return ucTail{}, err
		}
		kindTok := pr.cur()
		if kindTok != ucTokInclude && kindTok != ucTokExtend {
			return ucTail{}, pr.noAlt("INCLUDE|EXTEND")
		}
		if kindTok == ucTokInclude {
			relType = ucRelInclude
		} else {
			relType = ucRelExtend
		}
		l := ucDraftLabel{text: relType.str(), labelType: ucLabelText, span: pr.span(pr.p)}
		lbl = &l
		pr.p++
	case ucTokGeneralization:
		relType = ucRelGeneralization
	case ucTokForwardSolid:
		minLen = pr.minLen(k)
	case ucTokBackwardSolid:
		arrowType = ucArrowBack
		if pr.tokens.ends[k]-pr.tokens.starts[k] == 3 && pr.labeledRight(false) {
			l, err := pr.parseLabel()
			if err != nil {
				return ucTail{}, err
			}
			lbl = &l
			closeK, err := pr.expect(ucTokMarkerlessSolid)
			if err != nil {
				return ucTail{}, err
			}
			minLen = pr.minLen(closeK)
		} else {
			minLen = pr.minLen(k)
		}
	case ucTokMarkerlessSolid:
		arrowType = ucArrowLineSolid
		if pr.tokens.ends[k]-pr.tokens.starts[k] == 2 && pr.labeledRight(true) {
			l, err := pr.parseLabel()
			if err != nil {
				return ucTail{}, err
			}
			lbl = &l
			switch pr.cur() {
			case ucTokForwardSolid:
				arrowType = ucArrowSolid
			case ucTokForwardCircle:
				arrowType = ucArrowCircle
			case ucTokForwardCross:
				arrowType = ucArrowCross
			case ucTokMarkerlessSolid:
			default:
				return ucTail{}, pr.noAlt("FORWARD_SOLID|MARKERLESS_SOLID|FORWARD_CIRCLE|FORWARD_CROSS")
			}
			if arrowType == ucArrowSolid || arrowType == ucArrowLineSolid {
				minLen = pr.minLen(pr.p)
			}
			pr.p++
		} else {
			minLen = pr.minLen(k)
		}
	case ucTokForwardCircle:
		arrowType = ucArrowCircle
	case ucTokForwardCross:
		arrowType = ucArrowCross
	case ucTokBackwardCircle, ucTokBackwardCross:
		if t == ucTokBackwardCircle {
			arrowType = ucArrowCircleRev
		} else {
			arrowType = ucArrowCrossRev
		}
		if pr.labeledRight(false) {
			l, err := pr.parseLabel()
			if err != nil {
				return ucTail{}, err
			}
			lbl = &l
			if _, err := pr.expect(ucTokMarkerlessSolid); err != nil {
				return ucTail{}, err
			}
		}
	default:
		pr.p--
		return ucTail{}, pr.noAlt("DEPENDENCY_ARROW|GENERALIZATION|FORWARD_SOLID|BACKWARD_SOLID|MARKERLESS_SOLID|FORWARD_CIRCLE|BACKWARD_CIRCLE|FORWARD_CROSS|BACKWARD_CROSS")
	}

	target, err := pr.parseElement(false)
	if err != nil {
		return ucTail{}, err
	}
	return ucTail{
		explicitID:     explicitID,
		hasExplicitID:  hasExplicitID,
		explicitIDSpan: explicitIDSpan,
		relType:        relType,
		arrowType:      arrowType,
		label:          lbl,
		minLen:         minLen,
		target:         target,
		span:           ucSpan{pr.tokens.starts[first], pr.tokens.ends[pr.p-1]},
	}, nil
}

func (pr *ucParser) recordRel(source *ucItem, declaration bool, tail ucTail) {
	if tail.target.explicit {
		pr.drafts.elements = append(pr.drafts.elements, pr.draftElement(&tail.target, ucElemUsecase))
	}
	pr.drafts.rels = append(pr.drafts.rels, ucDraftRel{
		source:    ucDraftEndpointOf(source, declaration),
		target:    ucDraftEndpointOf(&tail.target, tail.target.explicit),
		span:      tail.span,
		id:        tail.explicitID,
		hasID:     tail.hasExplicitID,
		idSpan:    tail.explicitIDSpan,
		relType:   tail.relType,
		arrowType: tail.arrowType,
		label:     tail.label,
		minLen:    tail.minLen,
	})
}

func (pr *ucParser) parseActors(top bool) *PeleError {
	pr.p++
	first, err := pr.parseElement(true)
	if err != nil {
		return err
	}
	items := []ucItem{first}
	var tail *ucTail
	if pr.cur() == ucTokComma {
		for pr.cur() == ucTokComma {
			pr.p++
			it, err := pr.parseElement(true)
			if err != nil {
				return err
			}
			items = append(items, it)
		}
	} else if top && ucIsRelation(pr.cur()) {
		t, err := pr.parseRelationTail()
		if err != nil {
			return err
		}
		tail = &t
	}
	if err := pr.lineEnd(); err != nil {
		return err
	}
	for i := range items {
		pr.drafts.elements = append(pr.drafts.elements, pr.draftElement(&items[i], ucElemActor))
	}
	if tail != nil {
		pr.recordRel(&items[0], true, *tail)
	}
	return nil
}

func (pr *ucParser) parseEntity(top bool) *PeleError {
	source, err := pr.parseElement(false)
	if err != nil {
		return err
	}
	var tail *ucTail
	if top && ucIsRelation(pr.cur()) {
		t, err := pr.parseRelationTail()
		if err != nil {
			return err
		}
		tail = &t
	}
	if err := pr.lineEnd(); err != nil {
		return err
	}
	if tail == nil {
		source.explicit = true
		if source.shape == nil {
			sh := ucShapeEllipse
			source.shape = &sh
		}
	}
	if source.explicit {
		pr.drafts.elements = append(pr.drafts.elements, pr.draftElement(&source, ucElemUsecase))
	}
	if tail != nil {
		pr.recordRel(&source, source.explicit, *tail)
	}
	return nil
}

func (pr *ucParser) parseBoundary() *PeleError {
	pr.p++
	named, err := pr.parseName(true)
	if err != nil {
		return err
	}
	var inline []ucDraftProp
	hasInline := false
	if pr.cur() == ucTokMetadataStart {
		inline, err = pr.parseMetadata()
		if err != nil {
			return err
		}
		hasInline = true
	}
	if pr.cur() == ucTokClassSeparator {
		if err := pr.parseClassSuffix(&named.classes); err != nil {
			return err
		}
	}
	if err := pr.lineEnd(); err != nil {
		return err
	}
	groupID := named.id
	groupSpan := named.span
	pr.drafts.boundaries = append(pr.drafts.boundaries, ucDraftBoundary{
		id:        named.id,
		label:     named.label,
		span:      named.span,
		generated: named.generated,
		classes:   named.classes,
	})
	pr.parent = groupID
	pr.parentSpan = groupSpan
	pr.hasParent = true
	for ucIsBoundaryLine(pr.cur()) {
		if err := pr.parseLine(false); err != nil {
			return err
		}
	}
	pr.parent = ""
	pr.hasParent = false
	if _, err := pr.expect(ucTokEnd); err != nil {
		return err
	}
	if err := pr.lineEnd(); err != nil {
		return err
	}
	if hasInline {
		pr.drafts.metadata = append(pr.drafts.metadata, ucDraftMeta{
			target:     groupID,
			span:       groupSpan,
			properties: inline,
		})
	}
	return nil
}

func (pr *ucParser) parseStyle() (string, *PeleError) {
	first := pr.p
	t := pr.cur()
	if t.isWord() || t == ucTokCSSIdentifier {
		pr.p++
	} else if t == ucTokMarkerlessSolid {
		pr.p++
		if !pr.cur().isWord() {
			return "", pr.mismatch("WORD")
		}
		pr.p++
	} else {
		return "", pr.noAlt("WORD|CSS_IDENTIFIER|MARKERLESS_SOLID")
	}
	if _, err := pr.expect(ucTokColon); err != nil {
		return "", err
	}
	if !ucIsStylePart(pr.cur()) {
		return "", pr.fail(fmt.Sprintf("Expecting style value, but found: '%s'", pr.image(pr.p)))
	}
	for ucIsStylePart(pr.cur()) {
		pr.p++
	}
	raw := pr.src[pr.tokens.starts[first]:pr.tokens.ends[pr.p-1]]
	return strings.ReplaceAll(raw, `\,`, ","), nil
}

func (pr *ucParser) parseStyles() ([]string, *PeleError) {
	s, err := pr.parseStyle()
	if err != nil {
		return nil, err
	}
	out := []string{s}
	for pr.cur() == ucTokComma {
		pr.p++
		s, err := pr.parseStyle()
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (pr *ucParser) parseIdentifiers() ([]int, *PeleError) {
	id, err := pr.expect(ucTokIdentifier)
	if err != nil {
		return nil, err
	}
	out := []int{id}
	for pr.cur() == ucTokComma {
		pr.p++
		id, err := pr.expect(ucTokIdentifier)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func (pr *ucParser) parseTopStmt() *PeleError {
	k := pr.p
	t := pr.cur()
	switch t {
	case ucTokAccTitleLine:
		pr.p++
		text := pr.image(k)
		if colon := strings.IndexByte(text, ':'); colon >= 0 {
			pr.drafts.accTitle = strings.TrimSpace(text[colon+1:])
		}
	case ucTokAccDescrLine:
		pr.p++
		text := pr.image(k)
		if colon := strings.IndexByte(text, ':'); colon >= 0 {
			pr.drafts.accDescr = strings.TrimSpace(text[colon+1:])
		}
	case ucTokAccDescrBlock:
		pr.p++
		text := pr.image(k)
		open := strings.IndexByte(text, '{')
		closeIdx := strings.LastIndexByte(text, '}')
		if open >= 0 && closeIdx > open {
			pr.drafts.accDescr = strings.TrimSpace(text[open+1 : closeIdx])
		}
	case ucTokDirection:
		pr.p++
		var dir ucDirection
		switch pr.cur() {
		case ucTokTD, ucTokTB:
			dir = ucDirTB
		case ucTokBT:
			dir = ucDirBT
		case ucTokLR:
			dir = ucDirLR
		case ucTokRL:
			dir = ucDirRL
		default:
			return pr.noAlt("TD|TB|BT|LR|RL")
		}
		pr.drafts.direction = &dir
		pr.p++
	case ucTokActor:
		return pr.parseActors(true)
	case ucTokSystemBoundary:
		return pr.parseBoundary()
	case ucTokNote:
		pr.p++
		if _, err := pr.expect(ucTokFor); err != nil {
			return err
		}
		target, err := pr.expect(ucTokIdentifier)
		if err != nil {
			return err
		}
		lbl, err := pr.parseLabel()
		if err != nil {
			return err
		}
		pr.drafts.notes = append(pr.drafts.notes, ucDraftNote{
			target: pr.image(target),
			span:   pr.span(target),
			label:  lbl,
		})
	case ucTokJSONDeclStart:
		pr.p++
		lit, err := pr.expect(ucTokJSONObjLit)
		if err != nil {
			return err
		}
		var classes []string
		if pr.cur() == ucTokClassSeparator {
			if err := pr.parseClassSuffix(&classes); err != nil {
				return err
			}
		}
		from := pr.tokens.starts[k] + 4
		for from < len(pr.src) && ucIsBlank(pr.src[from]) {
			from++
		}
		to := from
		for to < len(pr.src) && ucIsWord(pr.src[to]) {
			to++
		}
		id := pr.src[from:to]
		jsonIdx := len(pr.drafts.jsons)
		pr.drafts.jsons = append(pr.drafts.jsons, ucDraftJSON{
			id:      id,
			span:    ucSpan{from, to},
			classes: classes,
		})
		pr.pendingJSON = append(pr.pendingJSON, [2]int{jsonIdx, lit})
	case ucTokClassDef:
		pr.p++
		ids, err := pr.parseIdentifiers()
		if err != nil {
			return err
		}
		styleList, err := pr.parseStyles()
		if err != nil {
			return err
		}
		idStrs := make([]string, len(ids))
		for i, id := range ids {
			idStrs[i] = pr.image(id)
		}
		pr.drafts.classDefs = append(pr.drafts.classDefs, ucDraftClassDef{ids: idStrs, styles: styleList})
	case ucTokClass:
		pr.p++
		targets, err := pr.parseIdentifiers()
		if err != nil {
			return err
		}
		classes, err := pr.parseIdentifiers()
		if err != nil {
			return err
		}
		tRefs := make([]ucTargetRef, len(targets))
		for i, tid := range targets {
			tRefs[i] = ucTargetRef{id: pr.image(tid), span: pr.span(tid)}
		}
		cStrs := make([]string, len(classes))
		for i, cid := range classes {
			cStrs[i] = pr.image(cid)
		}
		pr.drafts.classes = append(pr.drafts.classes, ucDraftClassAssign{targets: tRefs, classes: cStrs})
	case ucTokStyle:
		pr.p++
		target, err := pr.expect(ucTokIdentifier)
		if err != nil {
			return err
		}
		styleList, err := pr.parseStyles()
		if err != nil {
			return err
		}
		pr.drafts.styles = append(pr.drafts.styles, ucDraftStyleAssign{
			target: pr.image(target),
			span:   pr.span(target),
			styles: styleList,
		})
	default:
		next := pr.tok(pr.p + 1)
		if next == ucTokMetadataStart {
			if !ucIsMetadataFirst(pr.tok(pr.p + 2)) {
				return pr.noAlt("STATEMENT|METADATA")
			}
			pr.p++
			targetSpan := pr.content(k)
			targetID := pr.image(k)
			if t != ucTokIdentifier {
				targetID = ucGeneratedID(pr.src[targetSpan.start:targetSpan.end])
			}
			assigned, err := pr.parseMetadata()
			if err != nil {
				return err
			}
			pr.drafts.metadata = append(pr.drafts.metadata, ucDraftMeta{
				target:     targetID,
				span:       targetSpan,
				properties: assigned,
			})
		} else {
			follows := ucFollowsName(next) || (t == ucTokIdentifier && (next == ucTokLParen || next == ucTokLBracket))
			if !follows || (t == ucTokIdentifier && ucIsForbidden(pr.image(k))) {
				return pr.noAlt("STATEMENT|ENTITY")
			}
			return pr.parseEntity(true)
		}
	}
	return pr.lineEnd()
}

func (pr *ucParser) parseLine(top bool) *PeleError {
	t := pr.cur()
	if t == ucTokNewline {
		pr.p++
		return nil
	}
	if t == ucTokComment {
		pr.p++
		return pr.lineEnd()
	}
	if top {
		return pr.parseTopStmt()
	}
	if t == ucTokActor {
		return pr.parseActors(false)
	}
	return pr.parseEntity(false)
}

func parseUsecase(src, title string, origin *SourceMap) (*UsecaseModel, *PeleError) {
	tokens, err := ucTokenize(src, origin)
	if err != nil {
		return nil, err
	}
	pr := &ucParser{
		src:    src,
		origin: origin,
		tokens: tokens,
	}
	if _, err := pr.expect(ucTokUsecase); err != nil {
		return nil, err
	}
	if err := pr.lineEnd(); err != nil {
		return nil, err
	}
	for ucIsLine(pr.cur()) {
		if err := pr.parseLine(true); err != nil {
			return nil, err
		}
	}
	if pr.cur() != ucTokEOF {
		return nil, pr.fail(fmt.Sprintf("Redundant input, expecting EOF but found: %s", pr.image(pr.p)))
	}
	for _, pair := range pr.pendingJSON {
		jsonIdx, litTok := pair[0], pair[1]
		litStr := pr.image(litTok)
		litStart := pr.tokens.starts[litTok]
		parsed, err := ucParseOrderedJSON(litStr, func() (int, int) {
			return ucLineColumn(src, litStart, origin)
		})
		if err != nil {
			return nil, err
		}
		pr.drafts.jsons[jsonIdx].value = parsed.value
		pr.drafts.jsons[jsonIdx].propertyOrder = parsed.propertyOrder
	}
	return ucResolve(src, pr.drafts, title, origin)
}

// --- Graph Builder ---

type ucJSONRow struct {
	key   string
	value string
}

type ucNodeShape int

const (
	ucNSActor ucNodeShape = iota
	ucNSActorHollow
	ucNSActorAwesome
	ucNSActorIcon
	ucNSEllipse
	ucNSBusiness
	ucNSRect
	ucNSNote
	ucNSJSONTable
	ucNSBoundary
)

type ucGraphNode struct {
	id                string
	label             string
	labelType         ucLabelType
	shape             ucNodeShape
	isGroup           bool
	padding           float64
	cssClasses        string
	cssStyles         []string
	cssCompiledStyles []string
	actorType         *ucActorType
	business          bool
	icon              string
	stereotype        string
	parentID          string
	jsonRows          []ucJSONRow
	hasJSONRows       bool
	boundaryType      *ucBoundaryType
}

type ucEdgeKind int

const (
	ucEdgeRel ucEdgeKind = iota
	ucEdgeNote
)

type ucEdgePattern int

const (
	ucPatSolid ucEdgePattern = iota
	ucPatDotted
)

type ucGraphEdge struct {
	id                string
	start             string
	end               string
	relKind           ucEdgeKind
	relType           ucRelType
	pattern           ucEdgePattern
	arrowStart        string
	arrowEnd          string
	label             string
	hasLabel          bool
	labelType         ucLabelType
	classes           string
	style             []string
	cssCompiledStyles []string
	animate           bool
	minLen            int
	internal          bool
}

type ucGraph struct {
	nodes []ucGraphNode
	edges []ucGraphEdge
}

func ucFormatScalar(v ucJSONVal) string {
	switch v.kind {
	case ucJSONString:
		return v.str
	case ucJSONNull:
		return "null"
	case ucJSONBool:
		if v.b {
			return "true"
		}
		return "false"
	case ucJSONNumber:
		if v.num == 0 {
			return "0"
		}
		return strconv.FormatFloat(v.num, 'f', -1, 64)
	case ucJSONArray:
		return "[]"
	case ucJSONObject:
		return "{}"
	default:
		return ""
	}
}

func ucIsScalar(v ucJSONVal) bool {
	return v.kind == ucJSONNull || v.kind == ucJSONBool || v.kind == ucJSONNumber || v.kind == ucJSONString
}

func ucFlattenJSONRows(node *UsecaseJSONNode) []ucJSONRow {
	type stackItem struct {
		val     ucJSONVal
		path    string
		pointer string
	}
	var rows []ucJSONRow
	stack := []stackItem{{val: node.Value, path: "", pointer: ""}}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		var children []stackItem
		switch cur.val.kind {
		case ucJSONObject:
			var keys []string
			if ordered, ok := node.PropertyOrder[cur.pointer]; ok {
				keys = ordered
			} else {
				keys = make([]string, len(cur.val.obj))
				for i, e := range cur.val.obj {
					keys[i] = e.key
				}
			}
			if len(keys) == 0 {
				rows = append(rows, ucJSONRow{key: cur.path, value: "{}"})
			} else {
				for _, k := range keys {
					if v, ok := cur.val.getKey(k); ok {
						nextPath := k
						if cur.path != "" {
							nextPath = cur.path + "." + k
						}
						children = append(children, stackItem{
							val:     v,
							path:    nextPath,
							pointer: cur.pointer + "/" + ucEscapePointer(k),
						})
					}
				}
			}
		case ucJSONArray:
			if len(cur.val.arr) == 0 {
				rows = append(rows, ucJSONRow{key: cur.path, value: "[]"})
			} else {
				allScalar := true
				for _, it := range cur.val.arr {
					if !ucIsScalar(it) {
						allScalar = false
						break
					}
				}
				if allScalar {
					for i, it := range cur.val.arr {
						k := ""
						if i == 0 {
							k = cur.path
						}
						rows = append(rows, ucJSONRow{key: k, value: ucFormatScalar(it)})
					}
				} else {
					for i, it := range cur.val.arr {
						children = append(children, stackItem{
							val:     it,
							path:    fmt.Sprintf("%s[%d]", cur.path, i),
							pointer: fmt.Sprintf("%s/%d", cur.pointer, i),
						})
					}
				}
			}
		default:
			rows = append(rows, ucJSONRow{key: cur.path, value: ucFormatScalar(cur.val)})
		}
		for i := len(children) - 1; i >= 0; i-- {
			stack = append(stack, children[i])
		}
	}
	return rows
}

func ucJoinClasses(parts []string) string {
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(p)
	}
	return b.String()
}

func buildUsecaseGraph(model *UsecaseModel) ucGraph {
	var g ucGraph

	compiled := func(clsNames []string) []string {
		var order []string
		props := make(map[string]string)
		names := append([]string{"default"}, clsNames...)
		for _, name := range names {
			def, ok := model.ClassDefs[name]
			if !ok {
				continue
			}
			for _, raw := range def.Styles {
				st := strings.TrimSpace(raw)
				prop := st
				if colon := strings.IndexByte(st, ':'); colon >= 0 {
					prop = strings.TrimSpace(st[:colon])
				}
				if prop != "" {
					if _, exists := props[prop]; !exists {
						order = append(order, prop)
					}
					props[prop] = st
				}
			}
		}
		out := make([]string, len(order))
		for i, k := range order {
			out[i] = props[k]
		}
		return out
	}

	for _, id := range model.ActorOrder {
		a := model.Actors[id]
		if a == nil {
			continue
		}
		cls := []string{"default", "usecase-actor", "usecase-actor-" + a.ActorType.str()}
		if a.Business {
			cls = append(cls, "usecase-business")
		}
		cls = append(cls, a.Classes...)
		sh := ucNSActor
		switch a.ActorType {
		case ucActorHollow:
			sh = ucNSActorHollow
		case ucActorAwesome:
			sh = ucNSActorAwesome
		case ucActorIcon:
			sh = ucNSActorIcon
		}
		at := a.ActorType
		g.nodes = append(g.nodes, ucGraphNode{
			id:                a.ID,
			label:             a.Label,
			labelType:         a.LabelType,
			shape:             sh,
			padding:           10.0,
			cssClasses:        ucJoinClasses(cls),
			cssStyles:         a.Styles,
			cssCompiledStyles: compiled(a.Classes),
			actorType:         &at,
			business:          a.Business,
			icon:              a.Icon,
			stereotype:        a.Stereotype,
			parentID:          a.ParentID,
		})
	}

	for _, id := range model.UseCaseOrder {
		uc := model.UseCases[id]
		if uc == nil {
			continue
		}
		ellipse := uc.Shape == ucShapeEllipse
		sh := ucNSRect
		pad := 10.0
		if ellipse {
			pad = 20.0
			if uc.Business {
				sh = ucNSBusiness
			} else {
				sh = ucNSEllipse
			}
		}
		cls := []string{"default", "usecase-element", "usecase-" + uc.Shape.str()}
		if uc.Business {
			cls = append(cls, "usecase-business")
		}
		cls = append(cls, uc.Classes...)
		g.nodes = append(g.nodes, ucGraphNode{
			id:                uc.ID,
			label:             uc.Label,
			labelType:         uc.LabelType,
			shape:             sh,
			padding:           pad,
			cssClasses:        ucJoinClasses(cls),
			cssStyles:         uc.Styles,
			cssCompiledStyles: compiled(uc.Classes),
			business:          uc.Business,
			stereotype:        uc.Stereotype,
			parentID:          uc.ParentID,
		})
	}

	for _, id := range model.NoteOrder {
		note := model.Notes[id]
		if note == nil {
			continue
		}
		g.nodes = append(g.nodes, ucGraphNode{
			id:                note.ID,
			label:             note.Label,
			labelType:         note.LabelType,
			shape:             ucNSNote,
			padding:           10.0,
			cssClasses:        "default usecase-note",
			cssCompiledStyles: compiled(nil),
		})
	}

	for _, id := range model.JSONOrder {
		jn := model.JSONNodes[id]
		if jn == nil {
			continue
		}
		cls := append([]string{"default", "usecase-json-table"}, jn.Classes...)
		g.nodes = append(g.nodes, ucGraphNode{
			id:                jn.ID,
			label:             jn.ID,
			labelType:         ucLabelText,
			shape:             ucNSJSONTable,
			padding:           10.0,
			cssClasses:        ucJoinClasses(cls),
			cssStyles:         jn.Styles,
			cssCompiledStyles: compiled(jn.Classes),
			jsonRows:          ucFlattenJSONRows(jn),
			hasJSONRows:       true,
		})
	}

	for _, id := range model.BoundOrder {
		b := model.Boundaries[id]
		if b == nil {
			continue
		}
		cls := append([]string{"default", "system-boundary", "system-boundary-" + b.BoundaryType.str()}, b.Classes...)
		bt := b.BoundaryType
		g.nodes = append(g.nodes, ucGraphNode{
			id:                b.ID,
			label:             b.Label,
			labelType:         b.LabelType,
			shape:             ucNSBoundary,
			isGroup:           true,
			padding:           20.0,
			cssClasses:        ucJoinClasses(cls),
			cssStyles:         b.Styles,
			cssCompiledStyles: compiled(b.Classes),
			boundaryType:      &bt,
		})
	}

	for _, rel := range model.Rels {
		semantic := rel.RelType == ucRelInclude || rel.RelType == ucRelExtend
		var startM, endM string
		switch rel.RelType {
		case ucRelGeneralization:
			startM, endM = "none", "extension"
		case ucRelInclude, ucRelExtend:
			startM, endM = "none", "arrow_point"
		default:
			startM, endM = rel.ArrowType.markers()
		}
		animated := rel.Animate || rel.Animation != ucAnimNone
		cls := []string{"default", "relationship", "relationship-" + rel.RelType.str()}
		cls = append(cls, rel.Classes...)
		if animated {
			animName := "fast"
			if rel.Animation != ucAnimNone {
				animName = rel.Animation.str()
			}
			cls = append(cls, "edge-animation-"+animName)
		}
		lbl := ""
		hasLbl := false
		lblType := ucLabelText
		if semantic {
			lbl = rel.RelType.str()
			hasLbl = true
		} else if rel.RelType == ucRelAssociation && rel.HasLabel && rel.Label != "" {
			lbl = rel.Label
			hasLbl = true
			lblType = rel.LabelType
		}
		pat := ucPatSolid
		if semantic {
			pat = ucPatDotted
		}
		g.edges = append(g.edges, ucGraphEdge{
			id:                rel.ID,
			start:             rel.Source,
			end:               rel.Target,
			relKind:           ucEdgeRel,
			relType:           rel.RelType,
			pattern:           pat,
			arrowStart:        startM,
			arrowEnd:          endM,
			label:             lbl,
			hasLabel:          hasLbl,
			labelType:         lblType,
			classes:           ucJoinClasses(cls),
			style:             rel.Styles,
			cssCompiledStyles: compiled(rel.Classes),
			animate:           rel.Animate,
			minLen:            rel.MinLen,
		})
	}

	for _, id := range model.NoteOrder {
		note := model.Notes[id]
		if note == nil {
			continue
		}
		g.edges = append(g.edges, ucGraphEdge{
			id:                note.ID + "-edge",
			start:             note.ID,
			end:               note.Target,
			relKind:           ucEdgeNote,
			pattern:           ucPatDotted,
			arrowStart:        "none",
			arrowEnd:          "none",
			classes:           "default relationship relationship-note",
			cssCompiledStyles: compiled(nil),
			minLen:            1,
			internal:          true,
		})
	}

	return g
}

// --- Renderer ---

const (
	ucNodeSep   = 32.0
	ucEdgeSep   = 16.0
	ucRankSep   = 72.0
	ucGroupPad  = 20.0
	ucLoop      = 26.0
	ucFigureW   = 40.0
	ucFigureH   = 60.0
	ucFigureGap = 6.0
	ucTabPad    = 6.0
	ucCellPad   = 10.0
	ucRowPad    = 8.0
	ucFold      = 9.0
	ucExtension = 12.0
	ucPortGap   = 14.0
)

type ucViewKind int

const (
	ucViewActor ucViewKind = iota
	ucViewEllipse
	ucViewBox
	ucViewJSON
	ucViewBoundary
)

type ucView struct {
	node       ucGraphNode
	kind       ucViewKind
	style      ResolvedStyle
	label      Label
	stereotype Label
	w          float64
	h          float64
	rows       [][2]Label
	keyW       float64
	headH      float64
}

func ucLiteral(text string) string {
	if !strings.ContainsAny(text, `&<>\`) {
		return text
	}
	var out strings.Builder
	out.Grow(len(text) + 16)
	for _, ch := range text {
		switch ch {
		case '&':
			out.WriteString("&#38;")
		case '<':
			out.WriteString("&#60;")
		case '>':
			out.WriteString("&#62;")
		case '\\':
			out.WriteString("&#92;")
		default:
			out.WriteRune(ch)
		}
	}
	return out.String()
}

func ucTextLabel(raw string, hasRaw, markdown bool, ctx *RenderContext, size, wrap float64, base TextStyle) Label {
	if !hasRaw || raw == "" {
		return EmptyLabel()
	}
	input := raw
	if !markdown {
		input = ucLiteral(raw)
	}
	return LayoutLabel(input, markdown, ctx.Measurer, size, wrap, base, ctx.Icons, ctx.Math)
}

func ucAnchor(view *ucView, c *layout.CNode, side int, along float64) (float64, float64) {
	sign := -1.0
	if side == 1 || side == 2 {
		sign = 1.0
	}
	upright := side == 1 || side == 3
	reach := view.h / 2.0
	if upright {
		reach = view.w / 2.0
	}
	middle := 0.0
	switch view.kind {
	case ucViewActor:
		if upright {
			reach = ucFigureW/2.0 + 3.0
			middle = (ucFigureH - view.h) / 2.0
		} else {
			reach += 2.0
		}
	case ucViewEllipse:
		span := view.w / 2.0
		if upright {
			span = view.h / 2.0
		}
		if span > 0 {
			ratio := along / span
			v := 1.0 - ratio*ratio
			if v < 0 {
				v = 0
			}
			reach *= math.Sqrt(v)
		}
	}
	if upright {
		return c.X + sign*reach, c.Y + middle + along
	}
	return c.X + along, c.Y + sign*reach
}

func ucSideLength(view *ucView, side int) float64 {
	upright := side == 1 || side == 3
	if view.kind == ucViewActor {
		if upright {
			return ucFigureH * 0.5
		}
		return ucFigureW * 0.6
	}
	length := view.w
	if upright {
		length = view.h
	}
	if view.kind == ucViewEllipse {
		return length * 0.6
	}
	return length - 16.0
}

func ucAttachEnds(cedges []layout.CEdge, cnodes []layout.CNode, views []ucView) {
	type endItem struct {
		ei     int
		at     int
		toward float64
	}
	sides := make(map[int][]endItem)
	for ei := range cedges {
		e := &cedges[ei]
		if e.Src == e.Dst || len(e.Route) < 6 {
			continue
		}
		last := len(e.Route) - 3
		pairs := [2][3]int{{e.Src, 0, 3}, {e.Dst, last, last - 3}}
		for _, p := range pairs {
			nodeIdx, at, next := p[0], p[1], p[2]
			c := &cnodes[nodeIdx]
			if c.IsGroup {
				continue
			}
			dx := e.Route[at] - c.X
			dy := e.Route[at+1] - c.Y
			side := -1
			if math.Abs(math.Abs(dy)-c.H/2.0) < 0.5 {
				if dy < 0 {
					side = 0
				} else {
					side = 2
				}
			} else if math.Abs(math.Abs(dx)-c.W/2.0) < 0.5 {
				if dx < 0 {
					side = 3
				} else {
					side = 1
				}
			} else {
				continue
			}
			key := nodeIdx*4 + side
			toward := e.Route[next+(side&1)]
			sides[key] = append(sides[key], endItem{ei: ei, at: at, toward: toward})
		}
	}
	keys := make([]int, 0, len(sides))
	for k := range sides {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, key := range keys {
		ends := sides[key]
		idx := key >> 2
		side := key & 3
		view := &views[idx]
		step := 0.0
		if len(ends) > 1 {
			step = math.Min(ucPortGap, ucSideLength(view, side)/float64(len(ends)-1))
		}
		sort.SliceStable(ends, func(i, j int) bool { return ends[i].toward < ends[j].toward })
		for i, item := range ends {
			along := (float64(i) - float64(len(ends)-1)/2.0) * step
			x, y := ucAnchor(view, &cnodes[idx], side, along)
			cedges[item.ei].Route[item.at] = x
			cedges[item.ei].Route[item.at+1] = y
		}
	}
}

func ucExtensionMarker(x, y, dx, dy float64, color, bg string) string {
	bx := x - dx*ucExtension
	by := y - dy*ucExtension
	half := ucExtension * 0.5
	return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%sZ" fill="%s" stroke="%s" stroke-linejoin="round"/>`,
		Num(x), Num(y),
		Num(bx-dy*half), Num(by+dx*half),
		Num(bx+dy*half), Num(by-dx*half),
		bg, color,
	)
}

func ucTrim(markerType string) float64 {
	if markerType == "extension" {
		return ucExtension
	}
	return MarkerTrim(markerType)
}

func ucMark(markerType string, tipX, tipY, dirX, dirY float64, color, stroke, bg string) string {
	if markerType == "extension" {
		return ucExtensionMarker(tipX, tipY, dirX, dirY, color, bg)
	}
	return Marker(markerType, tipX, tipY, dirX, dirY, color, stroke)
}

func ucFigure(view *ucView, theme *SvgTheme, icons IconResolver) string {
	node := &view.node
	shape := view.style.Shape
	shapeAttrs := theme.ShapeAttrs()
	line := fmt.Sprintf(` fill="none" stroke="%s"%s`, theme.Border(), view.style.Line)
	head := -21.0
	radius := 9.0
	at := ucActorNormal
	if node.actorType != nil {
		at = *node.actorType
	}
	var out string
	switch at {
	case ucActorHollow:
		radius = 8.0
		out = fmt.Sprintf(
			`<circle cy="-21" r="8" fill="%s" stroke="%s"%s/><path d="M-20,-9H20V0H5.5L20,15.5L12,25.5L0,12L-12,25.5L-20,15.5L-5.5,0H-20Z" fill="%s" stroke="%s" stroke-linejoin="round"%s/>`,
			theme.Bg(), theme.Border(), shape, theme.Bg(), theme.Border(), shape,
		)
	case ucActorAwesome:
		out = fmt.Sprintf(
			`<path d="M0,-30A11,11 0 1 1 0,-8A11,11 0 1 1 0,-30ZM-20,25C-20,9 -12,-3 0,-3C12,-3 20,9 20,25C20,28 18,30 15,30H-15C-18,30 -20,28 -20,25Z" fill="%s"%s/>`,
			theme.Border(), shape,
		)
	case ucActorIcon:
		head = -14.0
		radius = 12.0
		inner := ""
		if icons != nil && node.icon != "" {
			inner = icons(node.icon)
		}
		out = fmt.Sprintf(
			`<rect x="-22" y="-26" width="44" height="44"%s/><svg class="pele-icon" data-icon="%s" x="-14" y="-18" width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="%s" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">%s</svg>`,
			theme.Rounded(shapeAttrs+shape), EscText(node.icon), theme.Fg(), inner,
		)
	default:
		out = fmt.Sprintf(
			`<circle cy="-21" r="9"%s%s/><path d="M0,-12V10M-14,-3H14M0,10L-12,30M0,10L12,30"%s/>`,
			shapeAttrs, shape, line,
		)
	}
	if node.business {
		out += fmt.Sprintf(`<path class="pele-business" d="M%s,%sL%s,%s"%s/>`,
			Num(0.12*radius), Num(head+0.99*radius),
			Num(0.92*radius), Num(head-0.39*radius),
			line,
		)
	}
	return out
}

func ucTitleX(c *layout.CNode, width float64, crossings Crossings) float64 {
	xs, ok := crossings[int64(math.Round(c.Y-c.H/2.0))]
	if !ok || width == 0 {
		return c.X
	}
	left := c.X - c.W/2.0 + 6.0
	right := c.X + c.W/2.0 - 6.0
	var cuts []float64
	for _, x := range xs {
		if x > left && x < right {
			cuts = append(cuts, x)
		}
	}
	sort.Float64s(cuts)
	cuts = append(cuts, right)
	need := width/2.0 + 6.0
	best := c.X
	bestOff := math.Inf(1)
	widest := 0.0
	from := left
	for _, cut := range cuts {
		if cut-from >= 2.0*need {
			x := math.Min(cut-need, math.Max(from+need, c.X))
			if math.Abs(x-c.X) < bestOff {
				bestOff = math.Abs(x - c.X)
				best = x
			}
		} else if math.IsInf(bestOff, 1) && cut-from > widest {
			widest = cut - from
			best = (from + cut) / 2.0
		}
		from = cut
	}
	return best
}

func ucStripEdgePrefix(classes string) string {
	const prefix = "default relationship relationship-"
	if !strings.HasPrefix(classes, prefix) {
		return classes
	}
	rest := classes[len(prefix):]
	end := strings.IndexFunc(rest, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' })
	if end < 0 {
		return ""
	}
	after := rest[end:]
	return strings.TrimPrefix(after, " ")
}

func renderUsecase(model *UsecaseModel, ctx *RenderContext) Rendered {
	if !RunsAcross(model.Direction.str()) {
		return drawUsecase(model, ctx, false)
	}
	return TurnToFit(ctx.Options, func(down bool) Rendered {
		return drawUsecase(model, ctx, down)
	})
}

func drawUsecase(model *UsecaseModel, ctx *RenderContext, turned bool) Rendered {
	graph := buildUsecaseGraph(model)
	size := 16.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	small := math.Round(size * 0.875)
	tiny := math.Round(size * 0.8125)
	rootDir := layout.Direction(model.Direction.str())
	if turned {
		rootDir = layout.DirTB
	}
	sideways := rootDir == layout.DirLR || rootDir == layout.DirRL
	shapeAttrs := ctx.Theme.ShapeAttrs()

	index := make(map[string]int, len(graph.nodes))
	for i, n := range graph.nodes {
		index[n.id] = i
	}

	views := make([]ucView, 0, len(graph.nodes))
	cnodes := make([]layout.CNode, 0, len(graph.nodes))

	for _, node := range graph.nodes {
		style := ResolveCombinedStyle(node.cssCompiledStyles, node.cssStyles)
		base := style.TextStyle()
		fontSize := size
		if style.FontSize != nil {
			fontSize = *style.FontSize
		}
		markdown := node.labelType == ucLabelMarkdown
		stereoText := ""
		if node.stereotype != "" {
			stereoText = "«" + node.stereotype + "»"
		}
		stereotype := ucTextLabel(stereoText, stereoText != "", false, ctx, tiny, 200.0, base)

		kind := ucViewBox
		var lbl Label
		var w, h, keyW, headH float64
		var rows [][2]Label
		var c layout.CNode

		if node.isGroup {
			kind = ucViewBoundary
			lbl = ucTextLabel(node.label, true, markdown, ctx, fontSize, 4000.0, base)
			titleH := lbl.Height
			c = layout.NewCNode(0, 0, -1)
			c.IsGroup = true
			c.PadX = ucGroupPad
			c.PadBottom = ucGroupPad
			if node.boundaryType != nil && *node.boundaryType == ucBoundaryPackage {
				c.PadTop = titleH + 2.0*ucTabPad + 16.0
			} else if titleH > 0 {
				c.PadTop = titleH + 16.0
			} else {
				c.PadTop = ucGroupPad
			}
			c.MinW = lbl.Width + 2.0*ucGroupPad
		} else {
			if node.hasJSONRows {
				kind = ucViewJSON
				lbl = ucTextLabel(node.label, true, false, ctx, fontSize, 4000.0, base|TextStyleBold)
				valueW := 0.0
				for _, r := range node.jsonRows {
					keyLbl := ucTextLabel(r.key, r.key != "", false, ctx, small, 4000.0, base)
					valLbl := ucTextLabel(r.value, r.value != "", false, ctx, small, 260.0, base)
					keyW = math.Max(keyW, keyLbl.Width)
					valueW = math.Max(valueW, valLbl.Width)
					h += math.Max(math.Max(keyLbl.Height, valLbl.Height), math.Round(small*1.5)) + ucRowPad
					rows = append(rows, [2]Label{keyLbl, valLbl})
				}
				if keyW > 0 {
					keyW += 2.0 * ucCellPad
				}
				headH = math.Max(lbl.Height, math.Round(fontSize*1.5)) + ucRowPad
				rowW := 0.0
				if len(rows) > 0 {
					rowW = keyW + valueW + 2.0*ucCellPad
				}
				w = math.Max(math.Max(lbl.Width+2.0*ucCellPad, rowW), 72.0)
				h += headH
			} else if node.actorType != nil {
				kind = ucViewActor
				lbl = ucTextLabel(node.label, true, markdown, ctx, fontSize, 140.0, base)
				w = math.Max(math.Max(ucFigureW, lbl.Width), stereotype.Width)
				h = ucFigureH + ucFigureGap + stereotype.Height + lbl.Height
			} else {
				lblSize := fontSize
				if node.shape == ucNSNote {
					lblSize = small
				}
				lbl = ucTextLabel(node.label, true, markdown, ctx, lblSize, 180.0, base)
				tw := math.Max(lbl.Width, stereotype.Width)
				th := lbl.Height + stereotype.Height
				switch node.shape {
				case ucNSEllipse, ucNSBusiness:
					kind = ucViewEllipse
					extra := 4.0
					if node.business {
						extra = 16.0
					}
					w = math.Max(tw+2.0*node.padding+extra, 88.0)
					h = math.Max(th+28.0, 48.0)
				case ucNSNote:
					w = tw + 2.0*node.padding + 6.0
					h = th + 18.0
				default:
					w = math.Max(tw+2.0*node.padding+12.0, 80.0)
					h = math.Max(th+24.0, 44.0)
				}
			}
			c = layout.NewCNode(w, h, -1)
		}
		c.Seq = len(views)
		views = append(views, ucView{
			node:       node,
			kind:       kind,
			style:      style,
			label:      lbl,
			stereotype: stereotype,
			w:          w,
			h:          h,
			rows:       rows,
			keyW:       keyW,
			headH:      headH,
		})
		cnodes = append(cnodes, c)
	}

	for i := range views {
		if pid := views[i].node.parentID; pid != "" {
			if pIdx, ok := index[pid]; ok {
				cnodes[i].Parent = int32(pIdx)
			}
		}
	}

	var cedges []layout.CEdge
	var edgeLabels []Label
	var drawn []ucGraphEdge
	for _, edge := range graph.edges {
		src, ok1 := index[edge.start]
		dst, ok2 := index[edge.end]
		if !ok1 || !ok2 {
			continue
		}
		semantic := edge.relKind == ucEdgeRel && (edge.relType == ucRelInclude || edge.relType == ucRelExtend)
		lblStr := edge.label
		hasLbl := edge.hasLabel
		if semantic {
			lblStr = "«" + edge.label + "»"
			hasLbl = true
		}
		lbl := ucTextLabel(lblStr, hasLbl, edge.labelType == ucLabelMarkdown, ctx, small, 200.0, TextStyleNone)
		if src == dst {
			ExpandSelfLoop(&cnodes[src], sideways, ucLoop, &lbl)
		}
		lw := 0.0
		lh := 0.0
		if lbl.Width > 0 {
			lw = lbl.Width + 12.0
		}
		if lbl.Height > 0 {
			lh = lbl.Height + 4.0
		}
		drawn = append(drawn, edge)
		edgeLabels = append(edgeLabels, lbl)
		cedges = append(cedges, layout.NewCEdge(src, dst, int32(edge.minLen), lw, lh))
	}

	nodeSep := ucNodeSep
	rankSep := ucRankSep
	if ctx.Config != nil {
		nodeSep = ctx.Config.SectionFloatPos("usecase", "nodeSpacing", ucNodeSep, 2000.0)
		rankSep = ctx.Config.SectionFloatPos("usecase", "rankSpacing", ucRankSep, 2000.0)
	}
	res := layout.CompoundLayout(cnodes, cedges, rootDir, layout.LayeredOptions{
		NodeSep: nodeSep,
		EdgeSep: ucEdgeSep,
		RankSep: rankSep,
		PortSep: 20.0,
	})

	framed := FrameCompoundLayout(cnodes, cedges, res, model.Title, size, 4000.0, ctx)

	crossings := make(Crossings)
	for i := range cedges {
		MarkCrossings(crossings, cedges[i].Route)
	}
	ucAttachEnds(cedges, cnodes, views)

	var clusters strings.Builder
	var fills []Fill
	var nodesOut strings.Builder

	for i := range views {
		view := &views[i]
		c := &cnodes[i]
		node := &view.node
		trimmedCls := StripDefaultClasses(node.cssClasses)
		classes := ClassNames(trimmedCls)
		id := EscText(node.id)
		textAttrs := view.style.Text
		shape := view.style.Shape
		color := InkFill(shape, textAttrs, ctx.Theme, "")
		muted := color
		if muted == "" {
			muted = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
		}
		w := view.w
		h := view.h

		if view.kind == ucViewBoundary {
			x := c.X - c.W/2.0
			y := c.Y - c.H/2.0
			if Paints(shape) {
				fills = append(fills, Fill{
					Bounds: [4]float64{x, y, x + c.W, y + c.H},
					Shape:  shape,
				})
			}
			fillOp := ` fill-opacity="0.5"`
			if SetsFill(shape) {
				fillOp = ""
			}
			boxAttrs := fmt.Sprintf(` fill="%s"%s stroke="%s"%s`, ctx.Theme.SurfaceAlt(), fillOp, ctx.Theme.Border(), shape)
			titleAttrs := fmt.Sprintf(` class="pele-cluster-label"%s%s`, muted, textAttrs)
			var body string
			if node.boundaryType != nil && *node.boundaryType == ucBoundaryPackage {
				tabW := math.Min(view.label.Width+2.0*ucTabPad+8.0, c.W)
				tabH := view.label.Height + 2.0*ucTabPad
				body = fmt.Sprintf(`<rect class="pele-boundary-tab" %s%s/><rect %s width="%s" height="%s"%s/>%s`,
					RectBox(x, y, tabW, tabH), boxAttrs,
					XYAttrs(x, y+tabH), Num(c.W), Num(c.H-tabH), boxAttrs,
					LabelSVG(&view.label, x+tabW/2.0, y+tabH/2.0, titleAttrs, ctx.Theme, ctx.Icons),
				)
			} else {
				body = fmt.Sprintf(`<rect %s%s/>%s`,
					RectBox(x, y, c.W, c.H),
					ctx.Theme.Rounded(boxAttrs),
					LabelSVG(&view.label, ucTitleX(c, view.label.Width, crossings), y+8.0+view.label.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons),
				)
			}
			clusters.WriteString(fmt.Sprintf(`<g class="pele-cluster pele-boundary%s" data-id="%s">%s</g>`, classes, id, body))
			continue
		}

		var kindCls, body string
		switch view.kind {
		case ucViewActor:
			top := -h / 2.0
			stereoY := top + ucFigureH + ucFigureGap + view.stereotype.Height/2.0
			kindCls = "pele-actor"
			body = fmt.Sprintf(`<g class="pele-actor-figure" transform="translate(0,%s)">%s</g>%s%s`,
				Num(top+ucFigureH/2.0),
				ucFigure(view, ctx.Theme, ctx.Icons),
				LabelSVG(&view.stereotype, 0, stereoY, fmt.Sprintf(` class="pele-stereotype" font-size="%s" fill="%s"`, Num(tiny), ctx.Theme.Muted()), ctx.Theme, ctx.Icons),
				LabelSVG(&view.label, 0, h/2.0-view.label.Height/2.0, fmt.Sprintf(` class="pele-label"%s`, textAttrs), ctx.Theme, ctx.Icons),
			)
		case ucViewJSON:
			x0 := -w / 2.0
			y := -h/2.0 + view.headH
			var cells strings.Builder
			var lines strings.Builder
			lines.WriteString(fmt.Sprintf("M%s,%sH%s", Num(x0), Num(y), Num(x0+w)))
			if view.keyW > 0 {
				lines.WriteString(fmt.Sprintf("M%s,%sV%s", Num(x0+view.keyW), Num(y), Num(h/2.0)))
			}
			for _, pair := range view.rows {
				keyLbl, valLbl := &pair[0], &pair[1]
				rowH := math.Max(math.Max(keyLbl.Height, valLbl.Height), math.Round(small*1.5)) + ucRowPad
				cells.WriteString(LabelSVG(keyLbl, x0+ucCellPad+keyLbl.Width/2.0, y+rowH/2.0, fmt.Sprintf(` class="pele-json-key"%s`, muted), ctx.Theme, ctx.Icons))
				cells.WriteString(LeftLabelSVG(valLbl, x0+view.keyW+ucCellPad, y+rowH/2.0, fmt.Sprintf(` class="pele-json-value"%s%s`, color, textAttrs), ctx.Theme))
				y += rowH
			}
			kindCls = "pele-json"
			body = fmt.Sprintf(`<rect %s%s/><path class="pele-json-lines" d="%s" fill="none" stroke="%s"%s/>%s<g font-size="%s">%s</g>`,
				RectBox(x0, -h/2.0, w, h),
				ctx.Theme.Rounded(shapeAttrs+shape),
				lines.String(),
				ctx.Theme.Border(),
				view.style.Line,
				LabelSVG(&view.label, 0, -h/2.0+view.headH/2.0, fmt.Sprintf(` class="pele-label" font-weight="%s"%s%s`, ctx.Theme.HeadingWeight(), color, textAttrs), ctx.Theme, ctx.Icons),
				Num(small),
				cells.String(),
			)
		default:
			labelY := view.stereotype.Height / 2.0
			var outline string
			if view.kind == ucViewEllipse {
				kindCls = "pele-usecase"
				outline = fmt.Sprintf(`<ellipse rx="%s" ry="%s"%s%s/>`, Num(w/2.0), Num(h/2.0), shapeAttrs, shape)
				if node.business {
					from := w/2.0 - 15.0
					to := w/2.0 - 5.0
					arc := func(at float64) float64 {
						r := at / (w / 2.0)
						v := 1.0 - r*r
						if v < 0 {
							v = 0
						}
						return (h / 2.0) * math.Sqrt(v)
					}
					outline += fmt.Sprintf(`<path class="pele-business" d="M%s,%sL%s,%s" fill="none" stroke="%s"%s/>`,
						Num(from), Num(arc(from)), Num(to), Num(-arc(to)), ctx.Theme.Border(), view.style.Line,
					)
				}
			} else if node.shape == ucNSNote {
				kindCls = "pele-note"
				r := w / 2.0
				b := h / 2.0
				outline = fmt.Sprintf(`<path d="M%s,%sH%sL%s,%sV%sH%sZ" fill="%s" stroke="%s" stroke-linejoin="round"%s/><path d="M%s,%sV%sH%s" fill="none" stroke="%s" stroke-linejoin="round"%s/>`,
					Num(-r), Num(-b), Num(r-ucFold), Num(r), Num(ucFold-b), Num(b), Num(-r),
					ctx.Theme.SurfaceAlt(), ctx.Theme.Border(), shape,
					Num(r-ucFold), Num(-b), Num(ucFold-b), Num(r),
					ctx.Theme.Border(), view.style.Line,
				)
			} else {
				kindCls = "pele-usecase"
				outline = fmt.Sprintf(`<rect %s%s/>`, RectBox(-w/2.0, -h/2.0, w, h), ctx.Theme.Rounded(shapeAttrs+shape))
			}
			noteSizeAttr := ""
			if node.shape == ucNSNote {
				noteSizeAttr = fmt.Sprintf(` font-size="%s"`, Num(small))
			}
			body = outline +
				LabelSVG(&view.stereotype, 0, -view.label.Height/2.0, fmt.Sprintf(` class="pele-stereotype" font-size="%s"%s`, Num(tiny), muted), ctx.Theme, ctx.Icons) +
				LabelSVG(&view.label, 0, labelY, fmt.Sprintf(` class="pele-label"%s%s%s`, noteSizeAttr, color, textAttrs), ctx.Theme, ctx.Icons)
		}

		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node %s%s" data-id="%s" %s>%s</g>`,
			kindCls, classes, id, TranslateAttr(c.X, c.Y), body,
		))
	}

	var casings strings.Builder
	var edgesOut strings.Builder
	var labelsOut strings.Builder
	loopSeen := make(map[int]int)
	bg := ctx.Theme.Bg()

	for i := range cedges {
		ce := &cedges[i]
		edge := &drawn[i]
		lbl := &edgeLabels[i]
		var edgeStyle *ResolvedStyle
		if len(edge.style) > 0 || len(edge.cssCompiledStyles) > 0 {
			combined := make([]string, 0, len(edge.cssCompiledStyles)+len(edge.style))
			combined = append(combined, edge.cssCompiledStyles...)
			combined = append(combined, edge.style...)
			rs := ResolveStyle(combined)
			edgeStyle = &rs
		}
		lineStyle := ""
		if edgeStyle != nil {
			lineStyle = edgeStyle.Line
		}
		startType := edge.arrowStart
		endType := edge.arrowEnd

		var path EdgePath
		if ce.Src == ce.Dst {
			c := &cnodes[ce.Src]
			view := &views[ce.Src]
			k := loopSeen[ce.Src]
			loopSeen[ce.Src] = k + 1
			side := 1
			if sideways {
				side = 2
			}
			spread := math.Min(ucSideLength(view, side)/2.0, 8.0+float64(k)*6.0)
			reach := ucLoop + float64(k)*8.0
			ax, ay := ucAnchor(view, c, side, -spread)
			bx, by := ucAnchor(view, c, side, spread)
			l := math.Hypot(reach, spread)
			if l == 0 {
				l = 1.0
			}
			ux := reach / l
			uy := spread / l
			if sideways {
				ux, uy = spread/l, reach/l
			}
			st := ucTrim(startType)
			et := ucTrim(endType)
			outPt := func(x, y, sign, far float64) string {
				sOff := 0.0
				if far != 0 {
					sOff = sign * spread
				}
				if sideways {
					return fmt.Sprintf("%s,%s", Num(x+sOff), Num(y+far))
				}
				return fmt.Sprintf("%s,%s", Num(x+far), Num(y+sOff))
			}
			sx, sy := ax+ux*st, ay-uy*st
			if sideways {
				sx, sy = ax-ux*st, ay+uy*st
			}
			ex, ey := bx+ux*et, by+uy*et
			if sideways {
				ce.LabelX = c.X
				ce.LabelY = math.Max(ay, by) + reach*0.75 + 6.0 + lbl.Height/2.0
			} else {
				ce.LabelX = math.Max(ax, bx) + reach*0.75 + 8.0 + lbl.Width/2.0
				ce.LabelY = c.Y
			}
			sdx, sdy := -ux, uy
			if sideways {
				sdx, sdy = ux, -uy
			}
			path = EdgePath{
				D: fmt.Sprintf("M%s,%sC%s %s %s,%s",
					Num(sx), Num(sy),
					outPt(ax, ay, -1, reach),
					outPt(bx, by, 1, reach),
					Num(ex), Num(ey),
				),
				SX: ax, SY: ay, SDX: sdx, SDY: sdy,
				EX: bx, EY: by, EDX: -ux, EDY: -uy,
			}
		} else {
			if len(ce.Route) < 6 {
				continue
			}
			path = RoutePath(ce.Route, "", ucTrim(startType), ucTrim(endType), nil, nil)
		}

		under := FillUnder(path.D, []float64{path.SX, path.SY, path.EX, path.EY}, fills, path.Tokens)
		overInk := ""
		var insideFill *Fill
		needsCasing := false
		switch under.Kind {
		case FillCrossesBorder:
			needsCasing = true
		case FillInside:
			insideFill = under.Fill
			if _, ok := ExtractCSSProp(lineStyle, "stroke"); ok {
				needsCasing = true
			} else if c, ok := Ink(under.Fill.Shape, "", ctx.Theme); ok {
				overInk = c
			} else {
				needsCasing = true
			}
		}

		defaultStroke := ctx.Theme.Line()
		if edgeStyle != nil && edgeStyle.Stroke != "" {
			defaultStroke = Esc(edgeStyle.Stroke)
		}
		color := defaultStroke
		if overInk != "" {
			color = overInk
		}
		if needsCasing {
			casingMarks := ucMark(startType, path.SX, path.SY, path.SDX, path.SDY, bg, bg, bg) +
				ucMark(endType, path.EX, path.EY, path.EDX, path.EDY, bg, bg, bg)
			casings.WriteString(Casing(path.D, casingMarks, lineStyle, false))
		}

		dashes := ""
		if edge.internal {
			dashes = "2 3"
		} else if edge.pattern == ucPatDotted {
			dashes = "5 4"
		} else if edge.animate {
			dashes = "9 5"
		}
		dashAttr := ""
		if dashes != "" {
			dashAttr = fmt.Sprintf(` stroke-dasharray="%s"`, dashes)
		}
		marks := ucMark(startType, path.SX, path.SY, path.SDX, path.SDY, color, "none", bg) +
			ucMark(endType, path.EX, path.EY, path.EDX, path.EDY, color, "none", bg)
		if insideFill != nil && overInk != "" {
			marks = HollowOn(marks, insideFill.Shape, bg)
		}
		strokeOverride := ""
		if overInk != "" {
			strokeOverride = fmt.Sprintf(` stroke="%s"`, overInk)
		}
		extraCls := ucStripEdgePrefix(edge.classes)
		relKindName := "note"
		if edge.relKind == ucEdgeRel {
			relKindName = edge.relType.str()
		}
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge pele-%s%s" data-id="%s"%s%s><path d="%s"%s/>%s</g>`,
			relKindName, ClassNames(extraCls), EscText(edge.id), strokeOverride, lineStyle, path.D, dashAttr, marks,
		))

		if lbl.Width > 0 {
			semantic := edge.relKind == ucEdgeRel && (edge.relType == ucRelInclude || edge.relType == ucRelExtend)
			lblFill := ""
			if semantic {
				lblFill = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
			}
			textStyle := ""
			if edgeStyle != nil {
				textStyle = edgeStyle.Text
			}
			labelsOut.WriteString(EdgeLabelSVG(edge.id, lbl, ce.LabelX, ce.LabelY, lblFill+textStyle, ctx.Theme, ctx.Icons))
		}
	}

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))
	PushGroup(&content, "pele-clusters", clusters.String())
	AppendEdgeLayers(&content, casings.String(), edgesOut.String(), "", labelsOut.String(), &small, ctx.Theme)
	content.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))

	return ctx.Finish(
		"usecase",
		framed.Width, framed.Height, size,
		Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr},
		content.String(),
		nil,
	)
}
