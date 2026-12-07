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
		Type:    DiagramBlock,
		Section: "block",
		Math:    true,
		ParseFn: parseBlockModel,
	})
}

const (
	blockMaxSpaces = 100_000
	blockMaxSpan   = 1000
)

type BlockNode struct {
	ID             string
	HasID          bool
	BlockType      string
	Label          string
	Children       []int
	rawChildren    []blockStmt
	Columns        *float64
	WidthInColumns int
	Width          int
	Directions     []string
	Classes        []string
	Styles         []string
	ColorIndex     *int
	Start          string
	End            string
	ArrowTypeStart string
	ArrowTypeEnd   string
	Thickness      string
	Pattern        string
	CSS            string
	StyleClass     string
	StylesStr      string
}

type blockStmt struct {
	isChain bool
	single  *BlockNode
	chain   []BlockNode
}

type BlockClassDef struct {
	ID         string
	Styles     []string
	TextStyles []string
}

type BlockModel struct {
	Title     string
	AccTitle  string
	AccDescr  string
	Nodes     []BlockNode
	Edges     []BlockNode
	Classes   map[string]*BlockClassDef
	ByID      map[string]int
	Warnings  []string
	pending   map[string]struct{}
	edgeCount map[string]int
	ids       int
	colors    int
	spaces    int
}

func (m *BlockModel) DiagramType() DiagramType { return DiagramBlock }

func (m *BlockModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderBlock(m, ctx), nil
}

func (m *BlockModel) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(m.ByID))
	for id, idx := range m.ByID {
		b := &m.Nodes[idx]
		if b.BlockType == "space" || b.BlockType == "composite" {
			continue
		}
		lbl := b.Label
		if lbl == "" {
			lbl = b.ID
		}
		nodes[id] = ModelNodeMeta{ID: id, Label: lbl}
	}
	edges := make([]ModelEdgeMeta, 0, len(m.Edges))
	for _, e := range m.Edges {
		edges = append(edges, ModelEdgeMeta{
			ID:     e.ID,
			FromID: e.Start,
			ToID:   e.End,
			Label:  e.Label,
		})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func blockTypeFromStr(s string) string {
	switch s {
	case "[]":
		return "square"
	case "()":
		return "round"
	case "(())":
		return "circle"
	case ">]":
		return "rect_left_inv_arrow"
	case "{}":
		return "diamond"
	case "{{}}":
		return "hexagon"
	case "([])":
		return "stadium"
	case "[[]]":
		return "subroutine"
	case "[()]":
		return "cylinder"
	case "((()))":
		return "doublecircle"
	case "[//]":
		return "lean_right"
	case `[\\]`:
		return "lean_left"
	case `[/\]`:
		return "trapezoid"
	case `[\/]`:
		return "inv_trapezoid"
	case "<[]>":
		return "block_arrow"
	default:
		return "na"
	}
}

func blockEdgeEndType(s string) string {
	t := strings.TrimSpace(s)
	if len(t) == 0 {
		return ""
	}
	switch t[len(t)-1] {
	case 'x':
		return "arrow_cross"
	case 'o':
		return "arrow_circle"
	case '>':
		return "arrow_point"
	default:
		return ""
	}
}

func blockEdgeStartType(s string) string {
	t := strings.TrimSpace(s)
	if len(t) == 0 {
		return "arrow_open"
	}
	switch t[0] {
	case 'x':
		return "arrow_cross"
	case 'o':
		return "arrow_circle"
	case '<':
		return "arrow_point"
	default:
		return "arrow_open"
	}
}

func blockEdgeThickness(s string) string {
	if strings.Contains(s, "==") {
		return "thick"
	}
	return "normal"
}

func blockEdgePattern(s string) string {
	if strings.Contains(s, ".-") {
		return "dotted"
	}
	return "solid"
}

func (m *BlockModel) generateID() string {
	m.ids++
	return fmt.Sprintf("id-%d", m.ids)
}

func (m *BlockModel) named(id string) int {
	if idx, ok := m.ByID[id]; ok {
		return idx
	}
	idx := len(m.Nodes)
	m.Nodes = append(m.Nodes, BlockNode{ID: id, HasID: true, BlockType: "na"})
	m.ByID[id] = idx
	m.pending[id] = struct{}{}
	return idx
}

func (m *BlockModel) addStyleClass(id, styleAttrs string) {
	cls, ok := m.Classes[id]
	if !ok {
		cls = &BlockClassDef{ID: id}
		m.Classes[id] = cls
	}
	for _, attr := range strings.Split(styleAttrs, ",") {
		fixed := strings.TrimSpace(strings.Replace(attr, ";", "", 1))
		if strings.Contains(attr, "color") {
			t := strings.Replace(fixed, "fill", "bgFill", 1)
			t = strings.Replace(t, "color", "fill", 1)
			cls.TextStyles = append(cls.TextStyles, t)
		}
		cls.Styles = append(cls.Styles, fixed)
	}
}

func (m *BlockModel) addStyleToNode(id, styles string) {
	idx := m.named(id)
	m.Nodes[idx].Styles = strings.Split(styles, ",")
}

func (m *BlockModel) setCSSClass(itemIDs, clsName string) {
	for _, id := range strings.Split(itemIDs, ",") {
		idx := m.named(strings.TrimSpace(id))
		m.Nodes[idx].Classes = append(m.Nodes[idx].Classes, clsName)
	}
}

type blockHierarchyFrame struct {
	list      []BlockNode
	at        int
	parentIdx int
	children  []int
	columns   float64
}

func makeBlockHFrame(stmts []blockStmt, parentIdx int) blockHierarchyFrame {
	var list []BlockNode
	for _, st := range stmts {
		if st.isChain {
			list = append(list, st.chain...)
		} else if st.single != nil {
			list = append(list, *st.single)
		}
	}
	cols := -1.0
	for _, b := range list {
		if b.BlockType == "column-setting" {
			if b.Columns != nil {
				cols = *b.Columns
			}
			break
		}
	}
	return blockHierarchyFrame{list: list, parentIdx: parentIdx, columns: cols}
}

func (m *BlockModel) setHierarchy(stmts []blockStmt) *PeleError {
	stack := []blockHierarchyFrame{makeBlockHFrame(stmts, 0)}
	for len(stack) > 0 {
		f := &stack[len(stack)-1]
		if f.at == len(f.list) {
			finished := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			m.Nodes[finished.parentIdx].Children = finished.children
			continue
		}
		block := f.list[f.at]
		f.at++
		frameCols := f.columns
		frameParent := f.parentIdx

		if frameCols > 0 && block.BlockType != "column-setting" && block.WidthInColumns > 0 && float64(block.WidthInColumns) > frameCols {
			colsDisp := strconv.FormatFloat(frameCols, 'g', -1, 64)
			if math.Trunc(frameCols) == frameCols && math.Abs(frameCols) < 1e16 {
				colsDisp = strconv.FormatInt(int64(frameCols), 10)
			}
			m.Warnings = append(m.Warnings, fmt.Sprintf("Block %s width %d exceeds configured column width %s", block.ID, block.WidthInColumns, colsDisp))
		}

		switch block.BlockType {
		case "classDef":
			m.addStyleClass(block.ID, block.CSS)
			continue
		case "applyClass":
			m.setCSSClass(block.ID, block.StyleClass)
			continue
		case "applyStyles":
			if block.StylesStr != "" {
				m.addStyleToNode(block.ID, block.StylesStr)
			}
			continue
		case "column-setting":
			c := -1.0
			if block.Columns != nil {
				c = *block.Columns
			}
			m.Nodes[frameParent].Columns = &c
			continue
		case "edge":
			cnt := m.edgeCount[block.ID] + 1
			m.edgeCount[block.ID] = cnt
			block.ID = fmt.Sprintf("%d-%s", cnt, block.ID)
			m.Edges = append(m.Edges, block)
			continue
		}

		if !block.HasID {
			block.ID = m.generateID()
			block.HasID = true
		}
		if block.Label == "" {
			if block.BlockType != "composite" {
				block.Label = block.ID
			}
		}

		inner := block.rawChildren
		block.rawChildren = nil
		block.Children = nil

		knownIdx, hasKnown := m.ByID[block.ID]
		_, wasPending := m.pending[block.ID]
		if wasPending {
			delete(m.pending, block.ID)
		}
		fresh := !hasKnown || wasPending

		var blockArenaIdx int
		if !fresh {
			idx := knownIdx
			if block.BlockType != "na" && block.BlockType != "" {
				m.Nodes[idx].BlockType = block.BlockType
			}
			if block.Label != block.ID {
				m.Nodes[idx].Label = block.Label
			}
			if len(inner) > 0 {
				blockArenaIdx = len(m.Nodes)
				m.Nodes = append(m.Nodes, block)
			} else {
				blockArenaIdx = idx
			}
		} else {
			if hasKnown {
				block.Classes = m.Nodes[knownIdx].Classes
				block.Styles = m.Nodes[knownIdx].Styles
			}
			if block.BlockType == "composite" {
				ci := m.colors
				block.ColorIndex = &ci
				m.colors++
			}
			if hasKnown {
				m.Nodes[knownIdx] = block
				blockArenaIdx = knownIdx
			} else {
				blockArenaIdx = len(m.Nodes)
				m.ByID[block.ID] = blockArenaIdx
				m.Nodes = append(m.Nodes, block)
			}
		}

		if m.Nodes[blockArenaIdx].BlockType == "space" {
			w := m.Nodes[blockArenaIdx].Width
			if w <= 0 {
				w = 1
			}
			if w > blockMaxSpaces-m.spaces {
				return NewPeleError(fmt.Sprintf("A block diagram can hold at most %d space blocks.", blockMaxSpaces), ErrorLimit).WithDiagramType(DiagramBlock)
			}
			m.spaces += w
			base := m.Nodes[blockArenaIdx]
			for j := 0; j < w; j++ {
				cp := base
				cp.ID = fmt.Sprintf("%s-%d", base.ID, j)
				cp.Children = nil
				cp.rawChildren = nil
				copyIdx := len(m.Nodes)
				m.ByID[cp.ID] = copyIdx
				m.Nodes = append(m.Nodes, cp)
				stack[len(stack)-1].children = append(stack[len(stack)-1].children, copyIdx)
			}
		} else if fresh {
			stack[len(stack)-1].children = append(stack[len(stack)-1].children, blockArenaIdx)
		}

		if len(inner) > 0 {
			stack = append(stack, makeBlockHFrame(inner, blockArenaIdx))
		}
	}
	return nil
}

func (m *BlockModel) validateColumns() *PeleError {
	stack := []int{0}
	for len(stack) > 0 {
		idx := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		b := &m.Nodes[idx]
		if len(b.Children) > 0 {
			cols := -1.0
			if b.Columns != nil {
				cols = *b.Columns
			}
			if cols == 0 || math.IsNaN(cols) || math.IsInf(cols, 0) || math.Trunc(cols) != cols {
				return NewPeleError("Columns must be an integer !== 0.", ErrorSemantic).WithDiagramType(DiagramBlock)
			}
			stack = append(stack, b.Children...)
		}
	}
	return nil
}

// --- Block lexer & parser ---

type blockTok uint8

const (
	btEnd blockTok = iota
	btError
	btKey
	btIDBlock
	btColumns
	btMdStr
	btStr
	btSpaceBlock
	btDefault
	btLinkStyle
	btInterpolate
	btClassDef
	btDefaultClassDefID
	btClassDefID
	btClassDefStyleOpts
	btClass
	btClassEntityIDs
	btStyleClass
	btStyle
	btStyleEntityIDs
	btStyleDefData
	btAccTitle
	btAccTitleValue
	btAccDescr
	btAccDescrValue
	btAccDescrMulti
	btEndKw
	btNodeDStart
	btNodeDEnd
	btBlockArrowStart
	btBlockArrowEnd
	btDir
	btNodeID
	btLink
	btStartLink
	btLinkLabel
	btSize
	btEof
)

func blockTokName(t blockTok) string {
	switch t {
	case btEnd:
		return "$end"
	case btError:
		return "INVALID"
	case btKey:
		return "BLOCK_DIAGRAM_KEY"
	case btIDBlock:
		return "id-block"
	case btColumns:
		return "COLUMNS"
	case btMdStr:
		return "MD_STR"
	case btStr:
		return "STR"
	case btSpaceBlock:
		return "SPACE_BLOCK"
	case btDefault:
		return "DEFAULT"
	case btLinkStyle:
		return "LINKSTYLE"
	case btInterpolate:
		return "INTERPOLATE"
	case btClassDef:
		return "classDef"
	case btDefaultClassDefID:
		return "DEFAULT_CLASSDEF_ID"
	case btClassDefID:
		return "CLASSDEF_ID"
	case btClassDefStyleOpts:
		return "CLASSDEF_STYLEOPTS"
	case btClass:
		return "class"
	case btClassEntityIDs:
		return "CLASSENTITY_IDS"
	case btStyleClass:
		return "STYLECLASS"
	case btStyle:
		return "style"
	case btStyleEntityIDs:
		return "STYLE_ENTITY_IDS"
	case btStyleDefData:
		return "STYLE_DEFINITION_DATA"
	case btAccTitle:
		return "acc_title"
	case btAccTitleValue:
		return "acc_title_value"
	case btAccDescr:
		return "acc_descr"
	case btAccDescrValue:
		return "acc_descr_value"
	case btAccDescrMulti:
		return "acc_descr_multiline_value"
	case btEndKw:
		return "end"
	case btNodeDStart:
		return "NODE_DSTART"
	case btNodeDEnd:
		return "NODE_DEND"
	case btBlockArrowStart:
		return "BLOCK_ARROW_START"
	case btBlockArrowEnd:
		return "BLOCK_ARROW_END"
	case btDir:
		return "DIR"
	case btNodeID:
		return "NODE_ID"
	case btLink:
		return "LINK"
	case btStartLink:
		return "START_LINK"
	case btLinkLabel:
		return "LINK_LABEL"
	case btSize:
		return "SIZE"
	case btEof:
		return "EOF"
	default:
		return "UNKNOWN"
	}
}

type blockLexState uint8

const (
	blInitial blockLexState = iota
	blStringLit
	blMdString
	blNode
	blBlockArrow
	blArrowDir
	blLLabel
	blClassDef
	blClassDefID
	blClass
	blClassStyle
	blStyleStmnt
	blStyleDef
	blAccTitle
	blAccDescr
	blAccDescrMulti
)

var blockDirections = [6]string{"right", "left", "x", "y", "up", "down"}

func blockIsIDStop(b byte) bool {
	switch b {
	case '\t', '\n', '\v', '\f', '\r', ' ', '(', ')', '-', ':', '<', '=', '>', '[', '{', '}':
		return true
	}
	return false
}

func blockDigits(src string, q int) int {
	for q < len(src) && src[q] >= '0' && src[q] <= '9' {
		q++
	}
	return q
}

func blockWord(src string, q int) int {
	for q < len(src) && IsWord(rune(src[q])) {
		q++
	}
	return q
}

func blockKeywordAt(src string, p int, text string) bool {
	if !strings.HasPrefix(src[p:], text) {
		return false
	}
	end := p + len(text)
	return end >= len(src) || !IsWord(rune(src[end]))
}

func blockDotted(src string, q int) (int, bool) {
	if q >= len(src) || src[q] != '.' {
		return 0, false
	}
	q++
	for q < len(src) && src[q] == '.' {
		q++
	}
	if q >= len(src) || src[q] != '-' {
		return 0, false
	}
	if q+1 < len(src) && (src[q+1] == 'x' || src[q+1] == 'o' || src[q+1] == '>') {
		return q + 2, true
	}
	return q + 1, true
}

func blockLinkEnd(src string, q int) (int, bool) {
	if q < len(src) && (src[q] == 'x' || src[q] == 'o' || src[q] == '<') {
		q++
	}
	if q >= len(src) {
		return 0, false
	}
	line := src[q]
	if line == '.' {
		return blockDotted(src, q)
	}
	if line != '-' && line != '=' {
		return 0, false
	}
	k := q + 1
	for k < len(src) && src[k] == line {
		k++
	}
	if k-q == 1 {
		if line == '-' {
			return blockDotted(src, k)
		}
		return 0, false
	}
	if k < len(src) && (src[k] == 'x' || src[k] == 'o' || src[k] == '>') {
		return k + 1, true
	}
	if k-q >= 3 {
		return k, true
	}
	return 0, false
}

type blockTokens struct {
	types  []blockTok
	texts  []string
	starts []int
}

func tokenizeBlock(src string) blockTokens {
	n := len(src)
	var out blockTokens
	var stack []blockLexState
	state := blInitial
	p := 0

	put := func(k blockTok, text string, end int) {
		out.types = append(out.types, k)
		out.texts = append(out.texts, text)
		out.starts = append(out.starts, p)
		p = end
	}
	emit := func(k blockTok, end int) {
		put(k, src[p:end], end)
	}
	pushState := func(s blockLexState) {
		stack = append(stack, state)
		state = s
	}
	popState := func() {
		if len(stack) > 0 {
			state = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
		}
	}
	quote := func() {
		if p+1 < n && src[p+1] == '`' {
			pushState(blMdString)
			p += 2
		} else {
			pushState(blStringLit)
			p++
		}
	}
	lineState := func(k blockTok) {
		end := n
		if rel := strings.IndexByte(src[p:], '\n'); rel >= 0 {
			end = p + rel
		}
		popState()
		emit(k, end)
	}

	for {
		if p >= n {
			var eofTok blockTok
			hasEof := true
			switch state {
			case blInitial:
				eofTok = btEof
			case blStringLit:
				eofTok = btStr
			case blClassDefID:
				eofTok = btClassDefStyleOpts
			case blClassStyle:
				eofTok = btStyleClass
			case blStyleDef:
				eofTok = btStyleDefData
			case blAccTitle:
				eofTok = btAccTitleValue
			case blAccDescr:
				eofTok = btAccDescrValue
			case blAccDescrMulti:
				eofTok = btAccDescrMulti
			default:
				hasEof = false
			}
			if hasEof {
				out.types = append(out.types, eofTok)
				out.texts = append(out.texts, "")
				out.starts = append(out.starts, n)
			}
			break
		}

		b := src[p]
		ok := true

		switch state {
		case blInitial:
			r0, sz0 := utf8.DecodeRuneInString(src[p:])
			if IsSpace(r0) {
				p = SkipSpaces(src, p+sz0)
				continue
			}
			handled := false
			switch b {
			case 'b':
				if strings.HasPrefix(src[p:], "block") {
					if blockKeywordAt(src, p, "block-beta") {
						emit(btKey, p+10)
						handled = true
					} else if p+5 < n && src[p+5] == ':' {
						emit(btIDBlock, p+6)
						handled = true
					} else if p+5 >= n || !IsWord(rune(src[p+5])) {
						emit(btKey, p+5)
						handled = true
					}
				}
			case 'c':
				if strings.HasPrefix(src[p:], "columns") {
					q := SkipSpaces(src, p+7)
					if q > p+7 {
						if blockKeywordAt(src, q, "auto") {
							put(btColumns, "-1", q+4)
							handled = true
						} else if e := blockDigits(src, q); e > q {
							put(btColumns, src[q:e], e)
							handled = true
						}
					}
				} else if strings.HasPrefix(src[p:], "class") {
					def := strings.HasPrefix(src[p+5:], "Def")
					from := p + 5
					if def {
						from = p + 8
					}
					q := SkipSpaces(src, from)
					if q > from {
						if def {
							pushState(blClassDef)
							emit(btClassDef, q)
						} else {
							pushState(blClass)
							emit(btClass, q)
						}
						handled = true
					}
				}
			case '"':
				quote()
				handled = true
			case 's':
				if strings.HasPrefix(src[p:], "space") {
					if p+5 < n && src[p+5] == ':' {
						if e := blockDigits(src, p+6); e > p+6 {
							put(btSpaceBlock, src[p+6:e], e)
							handled = true
						}
					}
					if !handled && (p+5 >= n || !IsWord(rune(src[p+5]))) {
						put(btSpaceBlock, "1", p+5)
						handled = true
					}
				} else if strings.HasPrefix(src[p:], "style") {
					q := SkipSpaces(src, p+5)
					if q > p+5 {
						pushState(blStyleStmnt)
						emit(btStyle, q)
						handled = true
					}
				}
			case 'd':
				if blockKeywordAt(src, p, "default") {
					emit(btDefault, p+7)
					handled = true
				}
			case 'l':
				if blockKeywordAt(src, p, "linkStyle") {
					emit(btLinkStyle, p+9)
					handled = true
				}
			case 'i':
				if blockKeywordAt(src, p, "interpolate") {
					emit(btInterpolate, p+11)
					handled = true
				}
			case 'a':
				if strings.HasPrefix(src[p:], "accTitle") {
					q := SkipSpaces(src, p+8)
					if q < n && src[q] == ':' {
						pushState(blAccTitle)
						emit(btAccTitle, SkipSpaces(src, q+1))
						handled = true
					}
				} else if strings.HasPrefix(src[p:], "accDescr") {
					q := SkipSpaces(src, p+8)
					if q < n && src[q] == ':' {
						pushState(blAccDescr)
						emit(btAccDescr, SkipSpaces(src, q+1))
						handled = true
					} else if q < n && src[q] == '{' {
						pushState(blAccDescrMulti)
						p = SkipSpaces(src, q+1)
						handled = true
					}
				}
			case 'e':
				if blockKeywordAt(src, p, "end") {
					emit(btEndKw, SkipSpaces(src, p+3))
					handled = true
				}
			case '-':
				if p+1 < n && src[p+1] == ')' {
					pushState(blNode)
					emit(btNodeDStart, p+2)
					handled = true
				} else if e, matched := blockLinkEnd(src, p); matched {
					emit(btLink, SkipSpaces(src, e))
					handled = true
				} else if p+1 < n && (src[p+1] == '-' || src[p+1] == '.') {
					pushState(blLLabel)
					emit(btStartLink, SkipSpaces(src, p+2))
					handled = true
				} else {
					ok = false
					handled = true
				}
			case '=':
				if e, matched := blockLinkEnd(src, p); matched {
					emit(btLink, SkipSpaces(src, e))
					handled = true
				} else if p+1 < n && src[p+1] == '=' {
					pushState(blLLabel)
					emit(btStartLink, SkipSpaces(src, p+2))
					handled = true
				} else {
					ok = false
					handled = true
				}
			case '<':
				if p+1 < n && src[p+1] == '[' {
					pushState(blBlockArrow)
					emit(btBlockArrowStart, p+2)
					handled = true
				} else if e, matched := blockLinkEnd(src, p); matched {
					emit(btLink, SkipSpaces(src, e))
					handled = true
				} else if p+2 < n && ((src[p+1] == '-' && (src[p+2] == '-' || src[p+2] == '.')) || (src[p+1] == '=' && src[p+2] == '=')) {
					pushState(blLLabel)
					emit(btStartLink, SkipSpaces(src, p+3))
					handled = true
				} else {
					ok = false
					handled = true
				}
			case '(':
				sz := 1
				if p+1 < n && (src[p+1] == '-' || src[p+1] == '[') {
					sz = 2
				} else if p+1 < n && src[p+1] == '(' {
					if p+2 < n && src[p+2] == '(' {
						sz = 3
					} else {
						sz = 2
					}
				}
				pushState(blNode)
				emit(btNodeDStart, p+sz)
				handled = true
			case ')', '{':
				pushState(blNode)
				end := p + 1
				if p+1 < n && src[p+1] == b {
					end = p + 2
				}
				emit(btNodeDStart, end)
				handled = true
			case '>':
				pushState(blNode)
				emit(btNodeDStart, p+1)
				handled = true
			case '[':
				pushState(blNode)
				end := p + 1
				if p+1 < n && (src[p+1] == '[' || src[p+1] == '|' || src[p+1] == '(' || src[p+1] == '\\' || src[p+1] == '/') {
					end = p + 2
				}
				emit(btNodeDStart, end)
				handled = true
			case ':':
				if e := blockDigits(src, p+1); e > p+1 {
					put(btSize, src[p+1:e], e)
				} else {
					ok = false
				}
				handled = true
			}

			if !handled {
				q := p
				for q < n {
					ch := src[q]
					if ch < 128 {
						if blockIsIDStop(ch) {
							break
						}
						q++
					} else {
						r, sz := utf8.DecodeRuneInString(src[q:])
						if IsSpace(r) {
							break
						}
						q += sz
					}
				}
				if q > p {
					emit(btNodeID, q)
				} else {
					ok = false
				}
			}

		case blStringLit:
			if b == '"' {
				popState()
				p++
			} else {
				end := n
				if rel := strings.IndexByte(src[p:], '"'); rel >= 0 {
					end = p + rel
				}
				emit(btStr, end)
			}

		case blMdString:
			if b == '`' {
				ok = p+1 < n && src[p+1] == '"'
				if ok {
					popState()
					p += 2
				}
			} else if b == '"' {
				ok = false
			} else {
				q := p + 1
				for q < n && src[q] != '`' && src[q] != '"' {
					q++
				}
				emit(btMdStr, q)
			}

		case blNode:
			if b == '"' {
				quote()
			} else {
				var d byte
				if p+1 < n {
					d = src[p+1]
				}
				sz := 0
				switch b {
				case '(':
					if d == '-' {
						sz = 2
					} else if d == '(' {
						if p+2 < n && src[p+2] == '(' {
							sz = 3
						} else {
							sz = 2
						}
					} else {
						sz = 1
					}
				case ')':
					if d == ')' {
						if p+2 < n && src[p+2] == ')' {
							sz = 3
						} else {
							sz = 2
						}
					} else if d == ']' {
						sz = 2
					} else {
						sz = 1
					}
				case '}':
					if d == '}' {
						sz = 2
					} else {
						sz = 1
					}
				case '-':
					if d == ')' {
						sz = 2
					}
				case ']':
					if d == ']' || d == ')' || d == '>' {
						sz = 2
					} else {
						sz = 1
					}
				case '\\', '/':
					if d == ']' {
						sz = 2
					}
				}
				if sz == 0 {
					ok = false
				} else {
					popState()
					emit(btNodeDEnd, p+sz)
				}
			}

		case blBlockArrow:
			if b == '"' {
				quote()
			} else if b == ']' && p+1 < n && src[p+1] == '>' {
				q := SkipSpaces(src, p+2)
				ok = q < n && src[q] == '('
				if ok {
					pushState(blArrowDir)
					p = q + 1
				}
			} else {
				ok = false
			}

		case blArrowDir:
			if b == ')' {
				popState()
				popState()
				put(btBlockArrowEnd, "]>", SkipSpaces(src, p+1))
			} else {
				from := p
				if b == ',' {
					from = p + 1
				}
				from = SkipSpaces(src, from)
				matched := false
				for _, dir := range blockDirections {
					if strings.HasPrefix(src[from:], dir) {
						e := SkipSpaces(src, from+len(dir))
						startSlice := p
						if b == ',' {
							startSlice = from
						}
						put(btDir, src[startSlice:e], e)
						matched = true
						break
					}
				}
				if !matched {
					ok = false
				}
			}

		case blLLabel:
			if b == '"' {
				if p+1 < n && src[p+1] == '`' {
					quote()
				} else {
					emit(btLinkLabel, p+1)
					pushState(blStringLit)
				}
			} else if e, matched := blockLinkEnd(src, SkipSpaces(src, p)); matched {
				popState()
				emit(btLink, SkipSpaces(src, e))
			} else {
				ok = false
			}

		case blClassDef:
			kTok := btDefaultClassDefID
			k := p
			if strings.HasPrefix(src[p:], "DEFAULT") {
				k = p + 7
			}
			q := SkipSpaces(src, k)
			if k == p || q == k {
				kTok = btClassDefID
				k = blockWord(src, p)
				q = SkipSpaces(src, k)
			}
			ok = k > p && q > k
			if ok {
				state = blClassDefID
				emit(kTok, q)
			}

		case blClassDefID:
			lineState(btClassDefStyleOpts)

		case blClass:
			k := blockWord(src, p)
			if k == p {
				ok = false
			} else {
				for k < n && src[k] == ',' {
					from := SkipSpaces(src, k+1)
					to := blockWord(src, from)
					if to == from {
						break
					}
					k = to
				}
				state = blClassStyle
				emit(btClassEntityIDs, k)
			}

		case blClassStyle:
			lineState(btStyleClass)

		case blStyleStmnt:
			k := blockWord(src, p)
			if k == p {
				ok = false
			} else {
				for k < n && src[k] == ',' {
					from := SkipSpaces(src, k+1)
					to := blockWord(src, from)
					if to == from {
						break
					}
					k = to
				}
				state = blStyleDef
				emit(btStyleEntityIDs, k)
			}

		case blStyleDef:
			lineState(btStyleDefData)

		case blAccTitle:
			lineState(btAccTitleValue)

		case blAccDescr:
			lineState(btAccDescrValue)

		case blAccDescrMulti:
			if b == '}' {
				popState()
				p++
			} else {
				end := n
				if rel := strings.IndexByte(src[p:], '}'); rel >= 0 {
					end = p + rel
				}
				emit(btAccDescrMulti, end)
			}
		}

		if !ok {
			out.types = append(out.types, btError)
			out.texts = append(out.texts, "")
			out.starts = append(out.starts, p)
			return out
		}
	}

	out.types = append(out.types, btEnd)
	out.texts = append(out.texts, "")
	out.starts = append(out.starts, n)
	return out
}

func blockCloseDoc(list []blockStmt) []blockStmt {
	if len(list) > 0 && list[len(list)-1].isChain {
		chain := list[len(list)-1].chain
		list = list[:len(list)-1]
		for i := range chain {
			cp := chain[i]
			list = append(list, blockStmt{single: &cp})
		}
	}
	return list
}

func parseBlockModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	negOne := -1.0
	db := &BlockModel{
		Title:     ctx.Title,
		Nodes:     []BlockNode{{ID: "root", HasID: true, BlockType: "composite", Columns: &negOne}},
		Classes:   make(map[string]*BlockClassDef),
		ByID:      make(map[string]int),
		pending:   make(map[string]struct{}),
		edgeCount: make(map[string]int),
	}

	tokens := tokenizeBlock(src)
	types := tokens.types
	texts := tokens.texts
	starts := tokens.starts
	i := 0

	const stmtStart = "'NODE_ID', 'COLUMNS', 'SPACE_BLOCK', 'BLOCK_DIAGRAM_KEY', 'id-block', 'classDef', 'class', 'style'"

	fail := func(idx int, expected string) *PeleError {
		t := types[idx]
		if t == btError {
			return SyntaxError(DiagramBlock, src, starts[idx], "", true, ctx.Origin)
		}
		return SyntaxError(DiagramBlock, src, starts[idx], fmt.Sprintf("Expecting %s, got '%s'", expected, blockTokName(t)), false, ctx.Origin)
	}
	expect := func(k blockTok) (string, *PeleError) {
		if types[i] != k {
			return "", fail(i, "'"+blockTokName(k)+"'")
		}
		s := texts[i]
		i++
		return s, nil
	}

	type nodeInfo struct {
		id         string
		label      string
		typeStr    string
		directions []string
	}
	parseNode := func() (nodeInfo, *PeleError) {
		if types[i] != btNodeID {
			return nodeInfo{}, fail(i, "'NODE_ID'")
		}
		id := texts[i]
		i++
		if types[i] == btNodeDStart {
			open := texts[i]
			i++
			if types[i] != btStr {
				return nodeInfo{}, fail(i, "'STR'")
			}
			lbl := texts[i]
			i++
			if types[i] != btNodeDEnd {
				return nodeInfo{}, fail(i, "'NODE_DEND'")
			}
			cl := texts[i]
			i++
			return nodeInfo{id: id, label: lbl, typeStr: open + cl}, nil
		}
		if types[i] == btBlockArrowStart {
			open := texts[i]
			i++
			if types[i] != btStr {
				return nodeInfo{}, fail(i, "'STR'")
			}
			lbl := texts[i]
			i++
			if types[i] != btDir {
				return nodeInfo{}, fail(i, "'DIR'")
			}
			dirs := []string{texts[i]}
			i++
			for types[i] == btDir {
				dirs = append(dirs, texts[i])
				i++
			}
			if types[i] != btBlockArrowEnd {
				return nodeInfo{}, fail(i, "'BLOCK_ARROW_END'")
			}
			cl := texts[i]
			i++
			return nodeInfo{id: id, label: lbl, typeStr: open + cl, directions: dirs}, nil
		}
		return nodeInfo{id: id}, nil
	}

	parseNodeStmt := func() (blockStmt, *PeleError) {
		first, err := parseNode()
		if err != nil {
			return blockStmt{}, err
		}
		sz := 1
		if types[i] == btSize {
			if parsed, perr := strconv.Atoi(texts[i]); perr == nil && parsed > 0 {
				sz = parsed
			} else {
				sz = blockMaxSpan
			}
			i++
		}
		from := BlockNode{
			ID:             first.id,
			HasID:          true,
			Label:          first.label,
			BlockType:      blockTypeFromStr(first.typeStr),
			Directions:     first.directions,
			WidthInColumns: sz,
		}
		var chain []BlockNode
		for types[i] == btLink || types[i] == btStartLink {
			lbl := ""
			wasStart := types[i] == btStartLink
			i++
			if wasStart {
				if types[i] != btLinkLabel {
					return blockStmt{}, fail(i, "'LINK_LABEL'")
				}
				i++
				if types[i] != btStr {
					return blockStmt{}, fail(i, "'STR'")
				}
				lbl = texts[i]
				i++
				if types[i] != btLink {
					return blockStmt{}, fail(i, "'LINK'")
				}
				i++
			}
			link := texts[i-1]
			to, err := parseNode()
			if err != nil {
				return blockStmt{}, err
			}
			if chain == nil {
				chain = []BlockNode{{
					ID:         from.ID,
					HasID:      true,
					Label:      from.Label,
					BlockType:  from.BlockType,
					Directions: from.Directions,
				}}
			}
			prevID := chain[len(chain)-1].ID
			edgeBlock := BlockNode{
				ID:             prevID + "-" + to.id,
				HasID:          true,
				Start:          prevID,
				End:            to.id,
				Label:          lbl,
				BlockType:      "edge",
				Thickness:      blockEdgeThickness(link),
				Pattern:        blockEdgePattern(link),
				Directions:     to.directions,
				ArrowTypeEnd:   blockEdgeEndType(link),
				ArrowTypeStart: blockEdgeStartType(link),
			}
			from = BlockNode{
				ID:         to.id,
				HasID:      true,
				Label:      to.label,
				BlockType:  blockTypeFromStr(to.typeStr),
				Directions: to.directions,
			}
			chain = append(chain, edgeBlock, from)
		}
		if chain != nil {
			return blockStmt{isChain: true, chain: chain}, nil
		}
		cp := from
		return blockStmt{single: &cp}, nil
	}

	if _, err := expect(btKey); err != nil {
		return nil, err
	}

	type parseFrame struct {
		list   []blockStmt
		header *blockStmt
	}
	var open []parseFrame
	var list []blockStmt

	for {
		switch types[i] {
		case btNodeID:
			st, err := parseNodeStmt()
			if err != nil {
				return nil, err
			}
			list = append(list, st)
		case btColumns:
			cols, perr := strconv.ParseFloat(texts[i], 64)
			if perr != nil {
				cols = math.Inf(1)
			}
			i++
			list = append(list, blockStmt{single: &BlockNode{BlockType: "column-setting", Columns: &cols}})
		case btSpaceBlock:
			w, perr := strconv.Atoi(texts[i])
			if perr != nil {
				w = blockMaxSpaces + 1
			}
			i++
			list = append(list, blockStmt{single: &BlockNode{ID: db.generateID(), HasID: true, BlockType: "space", Width: w}})
		case btKey:
			i++
			open = append(open, parseFrame{list: list})
			list = nil
		case btIDBlock:
			i++
			if types[i] != btNodeID {
				return nil, fail(i, "'NODE_ID'")
			}
			hdr, err := parseNodeStmt()
			if err != nil {
				return nil, err
			}
			open = append(open, parseFrame{list: list, header: &hdr})
			list = nil
		case btEndKw:
			if len(open) == 0 || len(list) == 0 {
				return nil, fail(i, stmtStart)
			}
			frame := open[len(open)-1]
			open = open[:len(open)-1]
			i++
			id := db.generateID()
			children := blockCloseDoc(list)
			list = frame.list
			var comp BlockNode
			if frame.header == nil {
				comp = BlockNode{ID: id, HasID: true, BlockType: "composite", rawChildren: children}
			} else if !frame.header.isChain && frame.header.single != nil {
				comp = *frame.header.single
				comp.BlockType = "composite"
				comp.rawChildren = children
			} else {
				comp = BlockNode{BlockType: "composite", rawChildren: children}
			}
			list = append(list, blockStmt{single: &comp})
		case btClassDef:
			i++
			id, err := expect(btClassDefID)
			if err != nil {
				return nil, err
			}
			css, err := expect(btClassDefStyleOpts)
			if err != nil {
				return nil, err
			}
			list = append(list, blockStmt{single: &BlockNode{ID: strings.TrimSpace(id), HasID: true, BlockType: "classDef", CSS: strings.TrimSpace(css)}})
		case btClass:
			i++
			id, err := expect(btClassEntityIDs)
			if err != nil {
				return nil, err
			}
			cls, err := expect(btStyleClass)
			if err != nil {
				return nil, err
			}
			list = append(list, blockStmt{single: &BlockNode{ID: strings.TrimSpace(id), HasID: true, BlockType: "applyClass", StyleClass: strings.TrimSpace(cls)}})
		case btStyle:
			i++
			id, err := expect(btStyleEntityIDs)
			if err != nil {
				return nil, err
			}
			st, err := expect(btStyleDefData)
			if err != nil {
				return nil, err
			}
			list = append(list, blockStmt{single: &BlockNode{ID: strings.TrimSpace(id), HasID: true, BlockType: "applyStyles", StylesStr: strings.TrimSpace(st)}})
		case btEof:
			if len(open) > 0 {
				return nil, fail(i, stmtStart+", 'end'")
			}
			if len(list) == 0 {
				return nil, fail(i, stmtStart)
			}
			if err := db.setHierarchy(blockCloseDoc(list)); err != nil {
				return nil, err
			}
			if err := db.validateColumns(); err != nil {
				return nil, err
			}
			return db, nil
		default:
			exp := stmtStart
			if len(list) > 0 {
				if len(open) > 0 {
					exp = stmtStart + ", 'end'"
				} else {
					exp = stmtStart + ", 'EOF'"
				}
			}
			return nil, fail(i, exp)
		}
	}
}

// --- Block arrows ---

const (
	blockArrowRight    uint8 = 1
	blockArrowLeft     uint8 = 2
	blockArrowUp       uint8 = 4
	blockArrowDown     uint8 = 8
	blockArrowOverhang       = 7.0
	blockArrowMaxDepth       = 20.0
	blockArrowNub            = 12.0
)

type blockArrowAxis uint8

const (
	blockAxisX blockArrowAxis = iota
	blockAxisY
	blockAxisBoth
)

func blockArrowMask(dirs []string) uint8 {
	var mask uint8
	for _, d := range dirs {
		switch strings.TrimSpace(d) {
		case "right":
			mask |= blockArrowRight
		case "left":
			mask |= blockArrowLeft
		case "up":
			mask |= blockArrowUp
		case "down":
			mask |= blockArrowDown
		case "x":
			mask |= blockArrowRight | blockArrowLeft
		case "y":
			mask |= blockArrowUp | blockArrowDown
		}
	}
	return mask
}

func blockArrowAxisOf(mask uint8) blockArrowAxis {
	if mask != 0 && (mask&(blockArrowUp|blockArrowDown)) == 0 {
		return blockAxisX
	}
	if mask != 0 && (mask&(blockArrowRight|blockArrowLeft)) == 0 {
		return blockAxisY
	}
	return blockAxisBoth
}

func blockBit(mask, flag uint8) float64 {
	if (mask & flag) != 0 {
		return 1.0
	}
	return 0.0
}

func blockArrowSize(mask uint8, tw, th float64) (w, h, dx, dy float64) {
	axis := blockArrowAxisOf(mask)
	across := blockBit(mask, blockArrowLeft) - blockBit(mask, blockArrowRight)
	along := blockBit(mask, blockArrowUp) - blockBit(mask, blockArrowDown)
	switch axis {
	case blockAxisX:
		h = math.Max(th+8.0, 14.0) + 2.0*blockArrowOverhang
		depth := math.Min(h/2.0, blockArrowMaxDepth)
		heads := 1.0
		if mask == (blockArrowRight | blockArrowLeft) {
			heads = 2.0
		}
		return math.Max(tw+12.0, 16.0) + depth*heads, h, (across * depth) / 2.0, 0
	case blockAxisY:
		w = math.Max(tw+16.0, 14.0) + 2.0*blockArrowOverhang
		depth := math.Min(w/2.0, blockArrowMaxDepth)
		heads := 1.0
		if mask == (blockArrowUp | blockArrowDown) {
			heads = 2.0
		}
		return w, math.Max(th+8.0, 16.0) + depth*heads, 0, (along * depth) / 2.0
	default:
		w = math.Max(tw+16.0, 24.0) + blockArrowNub*(blockBit(mask, blockArrowLeft)+blockBit(mask, blockArrowRight))
		h = math.Max(th+8.0, 24.0) + blockArrowNub*(blockBit(mask, blockArrowUp)+blockBit(mask, blockArrowDown))
		return w, h, (across * blockArrowNub) / 2.0, (along * blockArrowNub) / 2.0
	}
}

func blockDrawArrow(mask uint8, w, h float64, attrs string) string {
	axis := blockArrowAxisOf(mask)
	x, y := w/2.0, h/2.0
	var p []float64
	switch axis {
	case blockAxisX:
		depth := math.Min(y, blockArrowMaxDepth)
		s := y - blockArrowOverhang
		x0, x1 := -x, x
		if (mask & blockArrowLeft) != 0 {
			x0 = -x + depth
		}
		if (mask & blockArrowRight) != 0 {
			x1 = x - depth
		}
		p = append(p, x0, -s, x1, -s)
		if (mask & blockArrowRight) != 0 {
			p = append(p, x1, -y, x, 0, x1, y)
		}
		p = append(p, x1, s, x0, s)
		if (mask & blockArrowLeft) != 0 {
			p = append(p, x0, y, -x, 0, x0, -y)
		}
	case blockAxisY:
		depth := math.Min(x, blockArrowMaxDepth)
		s := x - blockArrowOverhang
		y0, y1 := -y, y
		if (mask & blockArrowUp) != 0 {
			y0 = -y + depth
		}
		if (mask & blockArrowDown) != 0 {
			y1 = y - depth
		}
		p = append(p, s, y0, s, y1)
		if (mask & blockArrowDown) != 0 {
			p = append(p, x, y1, 0, y, -x, y1)
		}
		p = append(p, -s, y1, -s, y0)
		if (mask & blockArrowUp) != 0 {
			p = append(p, -x, y0, 0, -y, x, y0)
		}
	default:
		x0, x1, y0, y1 := -x, x, -y, y
		if (mask & blockArrowLeft) != 0 {
			x0 = -x + blockArrowNub
		}
		if (mask & blockArrowRight) != 0 {
			x1 = x - blockArrowNub
		}
		if (mask & blockArrowUp) != 0 {
			y0 = -y + blockArrowNub
		}
		if (mask & blockArrowDown) != 0 {
			y1 = y - blockArrowNub
		}
		cx, cy := (x0+x1)/2.0, (y0+y1)/2.0
		kx, ky := math.Min(10.0, (x1-x0)/2.0), math.Min(10.0, (y1-y0)/2.0)
		p = append(p, x0, y0)
		if (mask & blockArrowUp) != 0 {
			p = append(p, cx-kx, y0, cx, -y, cx+kx, y0)
		}
		p = append(p, x1, y0)
		if (mask & blockArrowRight) != 0 {
			p = append(p, x1, cy-ky, x, cy, x1, cy+ky)
		}
		p = append(p, x1, y1)
		if (mask & blockArrowDown) != 0 {
			p = append(p, cx+kx, y1, cx, y, cx-kx, y1)
		}
		p = append(p, x0, y1)
		if (mask & blockArrowLeft) != 0 {
			p = append(p, x0, cy+ky, -x, cy, x0, cy-ky)
		}
	}
	var pts strings.Builder
	for i := 0; i+1 < len(p); i += 2 {
		if i > 0 {
			pts.WriteByte(' ')
		}
		pts.WriteString(Num(p[i]))
		pts.WriteByte(',')
		pts.WriteString(Num(p[i+1]))
	}
	return fmt.Sprintf(`<polygon points="%s" stroke-linejoin="round"%s/>`, pts.String(), attrs)
}

// --- Block layout ---

type blockCell struct {
	children []int
	columns  float64
	span     int
	space    bool
	head     float64
	nw, nh   float64
	col, row int
	cols     int
	heights  []float64
	rowGaps  []float64
	colGaps  []float64
	x, y     float64
	w, h     float64
}

func blockSum(s []float64) float64 {
	sum := 0.0
	for _, v := range s {
		sum += v
	}
	return sum
}

func blockCalcPos(columns float64, pos int) (int, int) {
	if columns < 0 {
		return pos, 0
	}
	c := int(columns)
	if c <= 0 {
		return pos, 0
	}
	return pos % c, pos / c
}

func blockLayoutCells(cells []blockCell, rootIdx int, gap float64) (float64, float64) {
	order := []int{rootIdx}
	for i := 0; i < len(order); i++ {
		order = append(order, cells[order[i]].children...)
	}
	for pos := len(order) - 1; pos >= 0; pos-- {
		idx := order[pos]
		if len(cells[idx].children) == 0 {
			continue
		}
		inset := gap
		if pos == 0 {
			inset = 0
		}
		colsCfg := cells[idx].columns
		var heights []float64
		p := 0
		cols := 0
		cw, tallest := 0.0, 0.0
		for _, childIdx := range cells[idx].children {
			px, py := blockCalcPos(colsCfg, p)
			span := cells[childIdx].span
			if span < 1 {
				span = 1
			}
			if span > blockMaxSpan {
				span = blockMaxSpan
			}
			if colsCfg > 0 {
				rem := max(int(colsCfg)-px, 0)
				if span > rem {
					span = rem
				}
			}
			cells[childIdx].span = span
			cells[childIdx].col = px
			cells[childIdx].row = py
			p += span
			if px+span > cols {
				cols = px + span
			}
			for py >= len(heights) {
				heights = append(heights, 0)
			}
			if len(cells[childIdx].children) == 0 {
				heights[py] = -1
			} else if heights[py] >= 0 && cells[childIdx].nh > heights[py] {
				heights[py] = cells[childIdx].nh
			}
			if cells[childIdx].space {
				continue
			}
			spDiv := float64(max(span, 1))
			w := (cells[childIdx].nw - gap*float64(max(span-1, 0))) / spDiv
			if w > cw {
				cw = w
			}
			if cells[childIdx].nh > tallest {
				tallest = cells[childIdx].nh
			}
		}
		h := float64(max(len(heights)-1, 0))*gap + blockSum(cells[idx].rowGaps)
		for hi := range heights {
			if heights[hi] < 0 {
				heights[hi] = tallest
			}
			h += heights[hi]
		}
		colGapSum := blockSum(cells[idx].colGaps)
		b := &cells[idx]
		b.cols = cols
		b.heights = heights
		neededW := float64(cols)*cw + float64(max(cols-1, 0))*gap + colGapSum + 2.0*inset
		b.nw = math.Max(b.nw, neededW)
		b.nh = h + 2.0*inset + b.head
	}

	cells[rootIdx].w = cells[rootIdx].nw
	cells[rootIdx].h = cells[rootIdx].nh
	cells[rootIdx].x = cells[rootIdx].w / 2.0
	cells[rootIdx].y = cells[rootIdx].h / 2.0

	for pos, idx := range order {
		if len(cells[idx].children) == 0 {
			continue
		}
		inset := gap
		if pos == 0 {
			inset = 0
		}
		b := &cells[idx]
		cols := b.cols
		rows := len(b.heights)
		if cols == 0 || rows == 0 {
			continue
		}
		cw := (b.w - 2.0*inset - float64(cols-1)*gap - blockSum(b.colGaps)) / float64(cols)
		room := b.h - 2.0*inset - b.head - float64(rows-1)*gap - blockSum(b.rowGaps)
		var offsets []float64
		if len(b.colGaps) > 0 {
			offsets = make([]float64, cols)
			sum := 0.0
			for col := 0; col < cols; col++ {
				offsets[col] = sum
				if col < len(b.colGaps) {
					sum += b.colGaps[col]
				}
			}
		}
		needed := blockSum(b.heights)
		scale, share := 0.0, 0.0
		if needed > 0 {
			scale = room / needed
		} else {
			share = room / float64(rows)
		}
		left := b.x - b.w/2.0 + inset
		top := b.y - b.h/2.0 + inset + b.head
		row := 0
		for _, childIdx := range b.children {
			cRow := cells[childIdx].row
			for row < cRow {
				rg := 0.0
				if row < len(b.rowGaps) {
					rg = b.rowGaps[row]
				}
				top += b.heights[row]*scale + share + gap + rg
				row++
			}
			col := cells[childIdx].col
			span := cells[childIdx].span
			before, endOff := 0.0, 0.0
			if col < len(offsets) {
				before = offsets[col]
			}
			if col+span-1 < len(offsets) {
				endOff = offsets[col+span-1]
			}
			w := cw*float64(span) + gap*float64(max(span-1, 0)) + endOff - before
			h := b.heights[row]*scale + share
			cells[childIdx].w = w
			cells[childIdx].h = h
			cells[childIdx].x = left + float64(col)*(cw+gap) + before + w/2.0
			cells[childIdx].y = top + h/2.0
		}
	}
	return cells[rootIdx].w, cells[rootIdx].h
}

// --- Block renderer ---

const (
	blockGap            = 12.0
	blockWrap           = 200.0
	blockCorner         = 8.0
	blockObstacleBudget = 2_000_000
	blockLabelGap       = 4.0
)

var blockSpots = [5]float64{0.5, 0.3, 0.7, 0.15, 0.85}

func blockShapeKind(t string) ShapeKind {
	switch t {
	case "square":
		return ShapeRect
	case "round":
		return ShapeRounded
	case "circle":
		return ShapeCircle
	case "doublecircle":
		return ShapeDblCirc
	case "diamond":
		return ShapeDiam
	case "hexagon":
		return ShapeHex
	case "stadium":
		return ShapeStadium
	case "subroutine":
		return ShapeFrRect
	case "cylinder":
		return ShapeCyl
	case "rect_left_inv_arrow":
		return ShapeOdd
	case "lean_right":
		return ShapeLeanR
	case "lean_left":
		return ShapeLeanL
	case "trapezoid":
		return ShapeTrapB
	case "inv_trapezoid":
		return ShapeTrapT
	default:
		return ShapeRect
	}
}

func blockShapeName(s ShapeKind) string {
	switch s {
	case ShapeRounded:
		return "rounded"
	case ShapeCircle:
		return "circle"
	case ShapeDblCirc:
		return "dbl-circ"
	case ShapeDiam:
		return "diam"
	case ShapeHex:
		return "hex"
	case ShapeStadium:
		return "stadium"
	case ShapeFrRect:
		return "fr-rect"
	case ShapeCyl:
		return "cyl"
	case ShapeOdd:
		return "odd"
	case ShapeLeanR:
		return "lean-r"
	case ShapeLeanL:
		return "lean-l"
	case ShapeTrapB:
		return "trap-b"
	case ShapeTrapT:
		return "trap-t"
	default:
		return "rect"
	}
}

func blockIsFixed(s ShapeKind) bool {
	return s == ShapeCircle || s == ShapeDblCirc || s == ShapeDiam
}

func blockIsWide(s ShapeKind) bool {
	return s == ShapeStadium || s == ShapeHex || s == ShapeOdd || s == ShapeLeanR || s == ShapeLeanL || s == ShapeTrapB || s == ShapeTrapT
}

type blockViewKind uint8

const (
	bkLeaf blockViewKind = iota
	bkArrow
	bkComposite
	bkSpace
)

type blockView struct {
	blockIdx int
	kind     blockViewKind
	shape    ShapeKind
	label    Label
	style    ResolvedStyle
	mask     uint8
	dx, dy   float64
	bw, bh   float64
}

type blockBoxBounds struct {
	owner  int // -1 for none
	x, y   float64
	bw, bh float64
}

type blockRoute struct {
	edgeIdx int
	points  []float64
	loopK   int
	label   Label
	lx, ly  float64
}

func blockIsRound(v *blockView) bool {
	return v.kind == bkLeaf && (v.shape == ShapeCircle || v.shape == ShapeDblCirc)
}

func blockEdgeY(v *blockView, c *blockCell, x, sign float64) float64 {
	hw, hh := v.bw/2.0, v.bh/2.0
	dx := math.Abs(x - c.x)
	var reach float64
	if blockIsRound(v) {
		reach = math.Sqrt(math.Max(hw*hw-dx*dx, 0))
	} else if v.kind == bkLeaf && v.shape == ShapeDiam {
		if hw != 0 {
			reach = hh * math.Max(1.0-dx/hw, 0)
		}
	} else if v.kind == bkLeaf {
		side := int32(0)
		if sign > 0 {
			side = 2
		}
		reach = hh - ShapeInset(v.shape, v.bw, v.bh, side, 0)
	} else if v.kind == bkArrow && blockArrowAxisOf(v.mask) == blockAxisX {
		reach = hh - blockArrowOverhang
	} else {
		reach = hh
	}
	return c.y + sign*reach
}

func blockEdgeX(v *blockView, c *blockCell, y, sign float64) float64 {
	hw, hh := v.bw/2.0, v.bh/2.0
	dy := math.Abs(y - c.y)
	var reach float64
	if blockIsRound(v) {
		reach = math.Sqrt(math.Max(hh*hh-dy*dy, 0))
	} else if v.kind == bkLeaf && v.shape == ShapeDiam {
		if hh != 0 {
			reach = hw * math.Max(1.0-dy/hh, 0)
		}
	} else if v.kind == bkLeaf {
		side := int32(3)
		if sign > 0 {
			side = 1
		}
		reach = hw - ShapeInset(v.shape, v.bw, v.bh, side, 0)
	} else if v.kind == bkArrow && blockArrowAxisOf(v.mask) == blockAxisY {
		reach = hw - blockArrowOverhang
	} else {
		reach = hw
	}
	return c.x + sign*reach
}

func blockBorderPt(v *blockView, c *blockCell, tx, ty float64) (float64, float64) {
	dx, dy := tx-c.x, ty-c.y
	hw, hh := v.bw/2.0, v.bh/2.0
	var k float64
	if blockIsRound(v) {
		l := math.Hypot(dx, dy)
		if l == 0 {
			l = 1.0
		}
		k = hw / l
	} else if v.kind == bkLeaf && v.shape == ShapeDiam {
		denom := 1.0
		if hw != 0 && hh != 0 {
			sum := math.Abs(dx)/hw + math.Abs(dy)/hh
			if sum != 0 {
				denom = sum
			}
		}
		k = 1.0 / denom
	} else {
		kx, ky := math.Inf(1), math.Inf(1)
		if dx != 0 {
			kx = hw / math.Abs(dx)
		}
		if dy != 0 {
			ky = hh / math.Abs(dy)
		}
		k = math.Min(kx, ky)
	}
	if math.IsInf(k, 0) || math.IsNaN(k) {
		k = 0
	}
	return c.x + dx*k, c.y + dy*k
}

func blockCrossesBox(x1, y1, x2, y2 float64, b *blockBoxBounds) bool {
	l, r := b.x-b.bw/2.0+1.0, b.x+b.bw/2.0-1.0
	t, bot := b.y-b.bh/2.0+1.0, b.y+b.bh/2.0-1.0
	if (x1 < l && x2 < l) || (x1 > r && x2 > r) || (y1 < t && y2 < t) || (y1 > bot && y2 > bot) {
		return false
	}
	if x1 == x2 || y1 == y2 {
		return true
	}
	dx, dy := x2-x1, y2-y1
	side := func(x, y float64) float64 { return SignZero(dx*(y-y1) - dy*(x-x1)) }
	first := side(l, t)
	return first == 0 || side(r, t) != first || side(r, bot) != first || side(l, bot) != first
}

func blockHits(pts []float64, sIdx, tIdx int, obs []blockBoxBounds) int {
	count := 0
	for i := range obs {
		b := &obs[i]
		if b.owner == sIdx || b.owner == tIdx {
			continue
		}
		for k := 0; k+3 < len(pts); k += 2 {
			if blockCrossesBox(pts[k], pts[k+1], pts[k+2], pts[k+3], b) {
				count++
				break
			}
		}
	}
	return count
}

func blockRouteEdge(views []blockView, cells []blockCell, sIdx, tIdx int, shift float64, obs []blockBoxBounds, useObs bool) []float64 {
	sv, sc := &views[sIdx], &cells[sIdx]
	tv, tc := &views[tIdx], &cells[tIdx]
	sl, sr := sc.x-sv.bw/2.0, sc.x+sv.bw/2.0
	st, sb := sc.y-sv.bh/2.0, sc.y+sv.bh/2.0
	tl, tr := tc.x-tv.bw/2.0, tc.x+tv.bw/2.0
	tt, tb := tc.y-tv.bh/2.0, tc.y+tv.bh/2.0
	x1, x2 := math.Max(sl, tl), math.Min(sr, tr)
	y1, y2 := math.Max(st, tt), math.Min(sb, tb)
	overX := x2-x1 > 6.0
	overY := y2-y1 > 6.0

	if overX && overY {
		sInner := sv.bw*sv.bh <= tv.bw*tv.bh
		iv, ic, ov, oc := tv, tc, sv, sc
		if sInner {
			iv, ic, ov, oc = sv, sc, tv, tc
		}
		up := (ic.y - iv.bh/2.0) - (oc.y - ov.bh/2.0)
		down := (oc.y + ov.bh/2.0) - (ic.y + iv.bh/2.0)
		left := (ic.x - iv.bw/2.0) - (oc.x - ov.bw/2.0)
		right := (oc.x + ov.bw/2.0) - (ic.x + iv.bw/2.0)
		least := math.Min(math.Min(up, down), math.Min(left, right))
		var pts []float64
		if least == down {
			pts = []float64{ic.x, blockEdgeY(iv, ic, ic.x, 1), ic.x, oc.y + ov.bh/2.0}
		} else if least == up {
			pts = []float64{ic.x, blockEdgeY(iv, ic, ic.x, -1), ic.x, oc.y - ov.bh/2.0}
		} else if least == right {
			pts = []float64{blockEdgeX(iv, ic, ic.y, 1), ic.y, oc.x + ov.bw/2.0, ic.y}
		} else {
			pts = []float64{blockEdgeX(iv, ic, ic.y, -1), ic.y, oc.x - ov.bw/2.0, ic.y}
		}
		if sInner {
			return pts
		}
		return []float64{pts[2], pts[3], pts[0], pts[1]}
	}
	if overX {
		margin := math.Min(6.0, (x2-x1)/2.0)
		x := math.Max(x1+margin, math.Min(x2-margin, (x1+x2)/2.0+shift))
		down := -1.0
		if tc.y > sc.y {
			down = 1.0
		}
		return []float64{x, blockEdgeY(sv, sc, x, down), x, blockEdgeY(tv, tc, x, -down)}
	}
	if overY {
		margin := math.Min(6.0, (y2-y1)/2.0)
		y := math.Max(y1+margin, math.Min(y2-margin, (y1+y2)/2.0+shift))
		right := -1.0
		if tc.x > sc.x {
			right = 1.0
		}
		return []float64{blockEdgeX(sv, sc, y, right), y, blockEdgeX(tv, tc, y, -right), y}
	}

	right, down := -1.0, -1.0
	if tc.x > sc.x {
		right = 1.0
	}
	if tc.y > sc.y {
		down = 1.0
	}
	across := []float64{blockEdgeX(sv, sc, sc.y, right), sc.y, tc.x, sc.y, tc.x, blockEdgeY(tv, tc, tc.x, -down)}
	along := []float64{sc.x, blockEdgeY(sv, sc, sc.x, down), sc.x, tc.y, blockEdgeX(tv, tc, tc.y, -right), tc.y}
	best, other := along, across
	if math.Abs(tc.x-sc.x) >= math.Abs(tc.y-sc.y) {
		best, other = across, along
	}
	if !useObs {
		return best
	}
	least := blockHits(best, sIdx, tIdx, obs)
	if least == 0 {
		return best
	}
	if cnt := blockHits(other, sIdx, tIdx, obs); cnt < least {
		best = other
		least = cnt
	}
	if least == 0 {
		return best
	}
	bx1, by1 := blockBorderPt(sv, sc, tc.x, tc.y)
	bx2, by2 := blockBorderPt(tv, tc, sc.x, sc.y)
	direct := []float64{bx1, by1, bx2, by2}
	if blockHits(direct, sIdx, tIdx, obs) < least {
		return direct
	}
	return best
}

func blockTrace(p []float64, startTrim, endTrim float64) EdgePath {
	n := len(p)
	sx, sy := p[0], p[1]
	ex, ey := p[n-2], p[n-1]
	ax, ay := p[2]-sx, p[3]-sy
	first := math.Hypot(ax, ay)
	if first != 0 {
		ax /= first
		ay /= first
	}
	bx, by := ex-p[n-4], ey-p[n-3]
	last := math.Hypot(bx, by)
	if last != 0 {
		bx /= last
		by /= last
	}
	if n == 4 && startTrim+endTrim > first && startTrim+endTrim > 0 {
		sc := first / (startTrim + endTrim)
		startTrim *= sc
		endTrim *= sc
	}
	startTrim = math.Min(startTrim, first)
	endTrim = math.Min(endTrim, last)
	var d strings.Builder
	d.WriteString(fmt.Sprintf("M%s,%s", Num(sx+ax*startTrim), Num(sy+ay*startTrim)))
	if n == 6 {
		r := math.Max(0, math.Min(blockCorner, math.Min(first-startTrim, last-endTrim)))
		d.WriteString(fmt.Sprintf("L%s,%sQ%s,%s %s,%s",
			Num(p[2]-ax*r), Num(p[3]-ay*r), Num(p[2]), Num(p[3]), Num(p[2]+bx*r), Num(p[3]+by*r)))
	}
	d.WriteString(fmt.Sprintf("L%s,%s", Num(ex-bx*endTrim), Num(ey-by*endTrim)))
	return EdgePath{
		D:  d.String(),
		SX: sx, SY: sy, SDX: -ax, SDY: -ay,
		EX: ex, EY: ey, EDX: bx, EDY: by,
	}
}

func blockLoopArc(v *blockView, c *blockCell, k int) (px, py, r, a1, a2 float64) {
	hw, hh := v.bw/2.0, v.bh/2.0
	r = math.Max(1.0, math.Min(10.0+5.0*float64(k-1), math.Min(hw, hh)))
	if blockIsRound(v) {
		invS2 := 1.0 / math.Sqrt2
		px = c.x + hw*invS2
		py = c.y - hw*invS2
		ratio := 1.0
		if hw != 0 {
			ratio = math.Min(r/(2.0*hw), 1.0)
		}
		half := 2.0 * math.Asin(ratio)
		angle := func(at float64) float64 {
			return math.Atan2(c.y-hw*math.Sin(at)-py, c.x+hw*math.Cos(at)-px)
		}
		return px, py, r, angle(math.Pi/4.0 + half), angle(math.Pi/4.0 - half)
	}
	if v.kind == bkLeaf && v.shape == ShapeDiam {
		slope := math.Atan2(hh, hw)
		return c.x + hw/2.0, c.y - hh/2.0, r, slope + math.Pi, slope
	}
	return c.x + hw, c.y - hh, r, math.Pi, math.Pi / 2.0
}

func blockLoopPath(v *blockView, c *blockCell, k int, startTrim, endTrim float64) EdgePath {
	px, py, r, a1, a2 := blockLoopArc(v, c, k)
	from := a1 + startTrim/r
	to := a2 - endTrim/r
	sweep := math.Mod(to-from, 2.0*math.Pi)
	if sweep <= 0 {
		sweep += 2.0 * math.Pi
	}
	x1, y1 := px+r*math.Cos(from), py+r*math.Sin(from)
	x2, y2 := px+r*math.Cos(to), py+r*math.Sin(to)
	sx, sy := px+r*math.Cos(a1), py+r*math.Sin(a1)
	ex, ey := px+r*math.Cos(a2), py+r*math.Sin(a2)
	sl := math.Hypot(sx-x1, sy-y1)
	el := math.Hypot(ex-x2, ey-y2)
	large := 0
	if sweep > math.Pi {
		large = 1
	}
	sdx, sdy := math.Sin(a1), -math.Cos(a1)
	if sl > 0 {
		sdx, sdy = (sx-x1)/sl, (sy-y1)/sl
	}
	edx, edy := -math.Sin(a2), math.Cos(a2)
	if el > 0 {
		edx, edy = (ex-x2)/el, (ey-y2)/el
	}
	return EdgePath{
		D:  fmt.Sprintf("M%s,%sA%s,%s 0 %d 1 %s,%s", Num(x1), Num(y1), Num(r), Num(r), large, Num(x2), Num(y2)),
		SX: sx, SY: sy, SDX: sdx, SDY: sdy,
		EX: ex, EY: ey, EDX: edx, EDY: edy,
	}
}

func blockCovers(x, y, w, h float64, sIdx, tIdx int, obs []blockBoxBounds, useObs bool) bool {
	if !useObs {
		return false
	}
	for i := range obs {
		v := &obs[i]
		if v.owner != sIdx && v.owner != tIdx && math.Abs(x-v.x) < (w+v.bw)/2.0 && math.Abs(y-v.y) < (h+v.bh)/2.0 {
			return true
		}
	}
	return false
}

func blockLabelSpot(p []float64, at int, w, h float64, sIdx, tIdx int, obs []blockBoxBounds, useObs bool) float64 {
	if !useObs {
		return 0.5
	}
	for _, spot := range blockSpots {
		x := p[at] + (p[at+2]-p[at])*spot
		y := p[at+1] + (p[at+3]-p[at+1])*spot
		if !blockCovers(x, y, w, h, sIdx, tIdx, obs, useObs) {
			return spot
		}
	}
	return 0.5
}

func blockStyleOf(model *BlockModel, b *BlockNode) ResolvedStyle {
	var decls []string
	add := func(styles []string) {
		for _, s := range styles {
			decls = append(decls, strings.Split(s, ";")...)
		}
	}
	if len(b.Classes) == 0 {
		if def, ok := model.Classes["default"]; ok {
			add(def.Styles)
		}
	} else {
		for _, name := range b.Classes {
			if def, ok := model.Classes[name]; ok {
				add(def.Styles)
			}
		}
	}
	if len(b.Styles) > 0 {
		add(b.Styles)
	}
	return ResolveStyle(decls)
}

func renderBlock(model *BlockModel, ctx *RenderContext) Rendered {
	return Tighten(ctx.Options, func(tight bool) Rendered {
		return drawBlock(model, ctx, tight)
	})
}

func drawBlock(model *BlockModel, ctx *RenderContext, tight bool) Rendered {
	size := 16.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	edgeSize := math.Round(size * 0.875)
	pad := 8.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	baseGap := blockGap
	if sec := ctx.Config.Section("block"); sec != nil {
		if v, ok := sec.Get("padding"); ok {
			if f, ok := v.AsFloat(); ok && f >= 0 {
				baseGap = math.Min(f, 200.0)
			}
		}
	}
	gap := baseGap
	wrap := blockWrap
	if tight {
		gap = math.Min(baseGap, 6.0)
		wrap = 80.0
	}

	makeView := func(blockIdx int) (blockView, blockCell) {
		b := &model.Nodes[blockIdx]
		btype := b.BlockType
		var style ResolvedStyle
		if btype != "space" {
			style = blockStyleOf(model, b)
		}
		textStyle := style.TextStyle()
		fontSize := size
		if style.FontSize != nil {
			fontSize = *style.FontSize
		}
		kind := bkLeaf
		shape := ShapeRect
		var lbl Label
		var nw, nh, head, dx, dy float64
		var mask uint8

		switch btype {
		case "space":
			kind = bkSpace
		case "composite":
			kind = bkComposite
			maxW := 4000.0
			if tight {
				maxW = TitleRoom(ctx.Options)
			}
			lbl = LayoutLabel(b.Label, false, ctx.Measurer, fontSize, maxW, textStyle, ctx.Icons, ctx.Math)
			if lbl.Height > 0 {
				head = lbl.Height + 4.0
			}
			nw = lbl.Width + 2.0*gap
			nh = head + 2.0*gap
		case "block_arrow":
			kind = bkArrow
			lbl = LayoutLabel(b.Label, false, ctx.Measurer, fontSize, wrap, textStyle, ctx.Icons, ctx.Math)
			blank := true
			for _, line := range lbl.Lines {
				for _, part := range line {
					if part.Icon != "" || strings.TrimSpace(part.Text) != "" {
						blank = false
					}
				}
			}
			mask = blockArrowMask(b.Directions)
			if blank {
				nw, nh, dx, dy = blockArrowSize(mask, 0, 0)
			} else {
				nw, nh, dx, dy = blockArrowSize(mask, lbl.Width, lbl.Height)
			}
		default:
			shape = blockShapeKind(btype)
			lbl = LayoutLabel(b.Label, false, ctx.Measurer, fontSize, wrap, textStyle, ctx.Icons, ctx.Math)
			s := CalcShapeSize(shape, lbl.Width, lbl.Height)
			nw = s.W
			nh = s.H
			if shape == ShapeCyl {
				nh = math.Max(s.H, lbl.Height+40.0)
			}
			dy = s.DY
		}

		span := b.WidthInColumns
		if kind == bkSpace || span <= 0 {
			span = 1
		}
		cols := -1.0
		if kind == bkComposite && b.Columns != nil {
			cols = *b.Columns
		}
		c := blockCell{columns: cols, span: span, space: kind == bkSpace, head: head, nw: nw, nh: nh}
		return blockView{blockIdx: blockIdx, kind: kind, shape: shape, label: lbl, style: style, mask: mask, dx: dx, dy: dy}, c
	}

	rootView, rootCell := makeView(0)
	rootCell.nw, rootCell.nh = 0, 0
	views := []blockView{rootView}
	cells := []blockCell{rootCell}
	parents := []int{-1}
	byID := make(map[string]int)

	for i := 0; i < len(views); i++ {
		if views[i].kind != bkComposite {
			continue
		}
		bIdx := views[i].blockIdx
		for _, childBIdx := range model.Nodes[bIdx].Children {
			v, c := makeView(childBIdx)
			vIdx := len(views)
			views = append(views, v)
			cells = append(cells, c)
			parents = append(parents, i)
			cells[i].children = append(cells[i].children, vIdx)
			if v.kind != bkSpace {
				byID[model.Nodes[childBIdx].ID] = vIdx
			}
		}
	}

	widths := make([]float64, len(cells))
	for i := range cells {
		widths[i] = cells[i].nw
	}
	var obstacles, titles []blockBoxBounds

	place := func() (float64, float64) {
		for idx, w := range widths {
			cells[idx].nw = w
		}
		cw, ch := blockLayoutCells(cells, 0, gap)
		obstacles = obstacles[:0]
		titles = titles[:0]
		for idx := range views {
			c := &cells[idx]
			v := &views[idx]
			if v.kind == bkLeaf && blockIsFixed(v.shape) {
				v.bw, v.bh = c.nw, c.nh
			} else if v.kind == bkArrow {
				if c.span > 1 {
					v.bw = c.w
				} else {
					v.bw = c.nw
				}
				v.bh = c.nh
			} else {
				v.bw = c.w
				if v.kind == bkLeaf && blockIsWide(v.shape) {
					v.bh = c.nh
				} else {
					v.bh = c.h
				}
			}
			if v.kind == bkLeaf && v.shape == ShapeCyl {
				v.dy = math.Max(6.0, math.Min(12.0, v.bw/14.0)) / 2.0
			}
			if v.kind == bkLeaf || v.kind == bkArrow {
				obstacles = append(obstacles, blockBoxBounds{owner: idx, x: c.x, y: c.y, bw: v.bw, bh: v.bh})
			} else if c.head > 0 {
				titles = append(titles, blockBoxBounds{
					owner: -1, x: c.x, y: c.y - c.h/2.0 + (c.head+gap)/2.0 + 2.0,
					bw: v.label.Width, bh: v.label.Height,
				})
			}
		}
		return cw, ch
	}

	contentW, contentH := place()

	pairs := make(map[int]int)
	labelled := make(map[int]bool)
	var ends [][2]int
	var drawn []int
	orderLen := len(views)
	for eIdx, e := range model.Edges {
		s, okS := byID[e.Start]
		t, okT := byID[e.End]
		if !okS || !okT {
			continue
		}
		key := min(s, t)*orderLen + max(s, t)
		pairs[key]++
		if e.Label != "" {
			labelled[key] = true
		}
		ends = append(ends, [2]int{s, t})
		drawn = append(drawn, eIdx)
	}

	useCheck := len(drawn)*len(obstacles) <= blockObstacleBudget
	var routes []blockRoute
	var stackOrder []int
	stacks := make(map[int][]int)
	legs := make([][4]float64, len(drawn))
	hasLeg := make([]bool, len(drawn))

	computeRoutes := func() {
		seen := make(map[int]int)
		routes = routes[:0]
		stackOrder = stackOrder[:0]
		clear(stacks)
		for i := range hasLeg {
			hasLeg[i] = false
		}
		for i := range drawn {
			s, t := ends[i][0], ends[i][1]
			edge := &model.Edges[drawn[i]]
			key := min(s, t)*orderLen + max(s, t)
			totalPair := max(pairs[key], 1)
			k := seen[key]
			seen[key] = k + 1
			lbl := LayoutLabel(edge.Label, false, ctx.Measurer, edgeSize, blockWrap, TextStyleNone, ctx.Icons, ctx.Math)
			var pts []float64
			var lx, ly float64
			loopK := 0
			if s == t {
				loopK = k + 1
				px, py, rad, _, _ := blockLoopArc(&views[s], &cells[s], loopK)
				lx = px + rad + 6.0 + lbl.Width/2.0
				ly = py - rad/2.0
			} else {
				step := 14.0
				if labelled[key] {
					step = math.Round(edgeSize*1.5) + 2.0
				}
				shift := (float64(k) - float64(totalPair-1)/2.0) * step
				pts = blockRouteEdge(views, cells, s, t, shift, obstacles, useCheck)
				pn := len(pts)
				firstLeg := math.Abs(pts[2]-pts[0]) + math.Abs(pts[3]-pts[1])
				lastLeg := math.Abs(pts[pn-2]-pts[pn-4]) + math.Abs(pts[pn-1]-pts[pn-3])
				at := 0
				if pn == 6 && lastLeg > firstLeg {
					at = 2
				}
				spot := 0.5
				if lbl.Width > 0 {
					spot = blockLabelSpot(pts, at, lbl.Width+8.0, lbl.Height, s, t, obstacles, useCheck)
				}
				lx = pts[at] + (pts[at+2]-pts[at])*spot
				ly = pts[at+1] + (pts[at+3]-pts[at+1])*spot
				if lbl.Width > 0 && totalPair > 1 {
					legs[i] = [4]float64{pts[at], pts[at+1], pts[at+2], pts[at+3]}
					hasLeg[i] = true
					if _, exists := stacks[key]; !exists {
						stackOrder = append(stackOrder, key)
					}
					stacks[key] = append(stacks[key], i)
				}
			}
			routes = append(routes, blockRoute{edgeIdx: drawn[i], points: pts, loopK: loopK, label: lbl, lx: lx, ly: ly})
		}
	}

	stackLabels := func(stack []int, sIdx, tIdx int, blocked []blockBoxBounds) float64 {
		firstLeg := legs[stack[0]]
		vertical := firstLeg[0] == firstLeg[2]
		lo, hi := math.Inf(-1), math.Inf(1)
		need := -blockLabelGap
		crowded := false
		for a := 0; a < len(stack); a++ {
			leg := legs[stack[a]]
			if (vertical && leg[0] != leg[2]) || (!vertical && leg[1] != leg[3]) {
				return 0
			}
			if vertical {
				lo = math.Max(lo, math.Min(leg[1], leg[3]))
				hi = math.Min(hi, math.Max(leg[1], leg[3]))
				need += routes[stack[a]].label.Height + blockLabelGap
			} else {
				lo = math.Max(lo, math.Min(leg[0], leg[2]))
				hi = math.Min(hi, math.Max(leg[0], leg[2]))
				need += routes[stack[a]].label.Width + 8.0 + blockLabelGap
			}
			p := &routes[stack[a]]
			for b := 0; b < a; b++ {
				q := &routes[stack[b]]
				if math.Abs(p.lx-q.lx) < (p.label.Width+q.label.Width)/2.0+8.0 && math.Abs(p.ly-q.ly) < (p.label.Height+q.label.Height)/2.0 {
					crowded = true
				}
			}
		}
		if !crowded {
			return 0
		}
		if need > hi-lo-2.0*EdgeArrow {
			return need - (hi - lo - 2.0*EdgeArrow)
		}
		along := make([]float64, 0, len(stack))
		next := (lo + hi - need) / 2.0
		for _, idx := range stack {
			r := &routes[idx]
			sz := r.label.Width + 8.0
			if vertical {
				sz = r.label.Height
			}
			at := next + sz/2.0
			cx, cy := at, r.ly
			if vertical {
				cx, cy = r.lx, at
			}
			if blockCovers(cx, cy, r.label.Width+8.0, r.label.Height, sIdx, tIdx, blocked, useCheck) {
				return 0
			}
			along = append(along, at)
			next += sz + blockLabelGap
		}
		for k, idx := range stack {
			if vertical {
				routes[idx].ly = along[k]
			} else {
				routes[idx].lx = along[k]
			}
		}
		return 0
	}

	type widenKey struct {
		boxIdx   int
		vertical bool
	}
	widen := func(sIdx, tIdx int, vertical bool, short float64, base map[widenKey][]float64) bool {
		chain := make(map[int]struct{})
		for cur := sIdx; cur >= 0; cur = parents[cur] {
			chain[cur] = struct{}{}
		}
		tb, boxIdx := -1, -1
		for b := tIdx; b >= 0; b = parents[b] {
			if _, ok := chain[b]; ok {
				boxIdx = b
				break
			}
			tb = b
		}
		if boxIdx < 0 || tb < 0 || boxIdx == sIdx {
			return false
		}
		sb := sIdx
		for parents[sb] != boxIdx {
			if parents[sb] < 0 {
				return false
			}
			sb = parents[sb]
		}
		var at int
		if vertical {
			if cells[sb].row == cells[tb].row {
				return false
			}
			at = max(cells[sb].row, cells[tb].row) - 1
		} else {
			l, r := sb, tb
			if cells[sb].col > cells[tb].col {
				l, r = tb, sb
			}
			if cells[r].col < cells[l].col+cells[l].span {
				return false
			}
			at = cells[r].col - 1
		}
		gaps := &cells[boxIdx].colGaps
		if vertical {
			gaps = &cells[boxIdx].rowGaps
		}
		wk := widenKey{boxIdx, vertical}
		baseSlice, ok := base[wk]
		if !ok {
			baseSlice = append([]float64(nil), (*gaps)...)
			base[wk] = baseSlice
		}
		baseVal := 0.0
		if at < len(baseSlice) {
			baseVal = baseSlice[at]
		}
		for len(*gaps) <= at {
			*gaps = append(*gaps, 0)
		}
		(*gaps)[at] = math.Max((*gaps)[at], baseVal+short)
		return true
	}

	settle := func(grow bool) bool {
		computeRoutes()
		var blocked []blockBoxBounds
		if useCheck {
			blocked = make([]blockBoxBounds, 0, len(obstacles)+len(titles))
			blocked = append(blocked, obstacles...)
			blocked = append(blocked, titles...)
		}
		base := make(map[widenKey][]float64)
		grown := false
		for _, key := range stackOrder {
			st := stacks[key]
			if len(st) < 2 {
				continue
			}
			s, t := ends[st[0]][0], ends[st[0]][1]
			short := stackLabels(st, s, t, blocked)
			leg0 := legs[st[0]]
			vertical := leg0[0] == leg0[2]
			if grow && short > 0 && (vertical || !tight) && widen(s, t, vertical, math.Ceil(short), base) {
				grown = true
			}
		}
		return grown
	}

	overlap := func() float64 {
		area := 0.0
		for i := range routes {
			p := &routes[i]
			if p.label.Width <= 0 {
				continue
			}
			pw := (p.label.Width + 8.0) / 2.0
			for j := i + 1; j < len(routes); j++ {
				q := &routes[j]
				if q.label.Width <= 0 {
					continue
				}
				qw := (q.label.Width + 8.0) / 2.0
				w := math.Min(p.lx+pw, q.lx+qw) - math.Max(p.lx-pw, q.lx-qw)
				h := math.Min(p.ly+p.label.Height/2.0, q.ly+q.label.Height/2.0) - math.Max(p.ly-p.label.Height/2.0, q.ly-q.label.Height/2.0)
				if w > 0 && h > 0 {
					area += w * h
				}
			}
		}
		return area
	}

	bound := func(cw, ch float64) (minX, minY, maxX, maxY float64) {
		minX, minY, maxX, maxY = 0, 0, cw, ch
		growBox := func(x, y, w, h float64) {
			minX = math.Min(minX, x-w/2.0)
			maxX = math.Max(maxX, x+w/2.0)
			minY = math.Min(minY, y-h/2.0)
			maxY = math.Max(maxY, y+h/2.0)
		}
		for i := range routes {
			r := &routes[i]
			if r.loopK > 0 {
				s := ends[i][0]
				px, py, rad, _, _ := blockLoopArc(&views[s], &cells[s], r.loopK)
				growBox(px, py, 2.0*rad+2.0, 2.0*rad+2.0)
			}
			if r.label.Width > 0 {
				growBox(r.lx, r.ly, r.label.Width+8.0, r.label.Height)
			}
		}
		return
	}

	canGrow := len(drawn)*len(drawn) <= blockObstacleBudget
	if settle(canGrow) {
		before := overlap()
		bMinX, _, bMaxX, _ := bound(contentW, contentH)
		narrow := bMaxX - bMinX
		grown := true
		for round := 0; round < 3 && grown; round++ {
			contentW, contentH = place()
			grown = settle(round < 2)
		}
		wMinX, _, wMaxX, _ := bound(contentW, contentH)
		wide := wMaxX - wMinX
		room := math.Inf(1)
		if ctx.Options != nil && ctx.Options.MaxWidth != nil && *ctx.Options.MaxWidth > 0 {
			room = *ctx.Options.MaxWidth
		}
		if overlap() > before-1.0 || (wide > narrow && math.Ceil(wide+2.0*pad) > room) {
			for i := range cells {
				cells[i].rowGaps = nil
				cells[i].colGaps = nil
			}
			contentW, contentH = place()
			settle(false)
		}
	}

	minX, minY, maxX, maxY := bound(contentW, contentH)
	titleMaxW := 4000.0
	if tight {
		titleMaxW = TitleRoom(ctx.Options)
	}
	title := TitleLabel(model.Title, ctx.Measurer, size, titleMaxW)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	inner := math.Max(maxX-minX, title.Width)
	ox := pad - minX + (inner-(maxX-minX))/2.0
	oy := pad + titleHeight - minY
	for i := range cells {
		cells[i].x += ox
		cells[i].y += oy
	}
	width := math.Ceil(inner + 2.0*pad)
	height := math.Ceil(maxY - minY + titleHeight + 2.0*pad)

	shapeAttrs := ctx.Theme.ShapeAttrs()
	lineAttrs := ctx.Theme.LineAttrs()
	var clusters, nodesOut strings.Builder
	var fills []Fill

	for idx := 1; idx < len(views); idx++ {
		v := &views[idx]
		if v.kind == bkSpace {
			continue
		}
		c := &cells[idx]
		b := &model.Nodes[v.blockIdx]
		classes := ClassNames(strings.Join(b.Classes, " "))
		id := EscText(b.ID)

		if v.kind == bkComposite {
			top := c.y - c.h/2.0
			if Paints(v.style.Shape) {
				fills = append(fills, Fill{Bounds: [4]float64{c.x - c.w/2.0, top, c.x + c.w/2.0, top + c.h}, Shape: v.style.Shape})
			}
			fillOp := ` fill-opacity="0.5"`
			if SetsFill(v.style.Shape) {
				fillOp = ""
			}
			titleFill := InkFill(v.style.Shape, v.style.Text, ctx.Theme, ctx.Theme.Muted())
			clusters.WriteString(fmt.Sprintf(`<g class="pele-cluster%s" data-id="%s"><rect %s fill="%s"%s stroke="%s"%s/>%s</g>`,
				classes, id, RectBox(c.x-c.w/2.0, top, c.w, c.h), ctx.Theme.SurfaceAlt(), fillOp, ctx.Theme.Border(), ctx.Theme.Rounded(v.style.Shape),
				LabelSVG(&v.label, c.x, top+(c.head+gap)/2.0+2.0, fmt.Sprintf(` class="pele-cluster-label"%s%s`, titleFill, v.style.Text), ctx.Theme, ctx.Icons)))
			continue
		}

		arrow := v.kind == bkArrow
		drawnLbl := &v.label
		if c.span > 1 && v.label.Width > 0 && len(v.label.Lines) > 1 && v.bw > c.nw && (arrow || !blockIsFixed(v.shape)) {
			ts := v.style.TextStyle()
			room := v.label.Width + (v.bw - c.nw)
			rewrapped := LayoutLabel(b.Label, false, ctx.Measurer, v.label.Size, room, ts, ctx.Icons, ctx.Math)
			drawnLbl = &rewrapped
		}
		shapeFull := shapeAttrs + v.style.Shape
		lineFull := lineAttrs + v.style.Line
		var shapeSVG string
		if arrow {
			shapeSVG = blockDrawArrow(v.mask, v.bw, v.bh, shapeFull)
		} else {
			shapeSVG = DrawShape(v.shape, v.bw, v.bh, shapeFull, lineFull, ctx.Theme)
		}
		ink := ""
		if arrow || ShapeFilled(v.shape) {
			ink = InkFill(v.style.Shape, v.style.Text, ctx.Theme, "")
		}
		shapeName := blockShapeName(v.shape)
		if arrow {
			shapeName = "block-arrow"
		}
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-shape-%s%s" data-id="%s" %s>%s%s</g>`,
			shapeName, classes, id, TranslateAttr(c.x, c.y), shapeSVG,
			LabelSVG(drawnLbl, v.dx, v.dy, fmt.Sprintf(` class="pele-label"%s%s`, ink, v.style.Text), ctx.Theme, ctx.Icons)))
	}

	var casings, edgesOut, labelsOut strings.Builder
	for i := range routes {
		r := &routes[i]
		edge := &model.Edges[r.edgeIdx]
		startType := edge.ArrowTypeStart
		endType := edge.ArrowTypeEnd
		var path EdgePath
		if r.loopK > 0 {
			s := ends[i][0]
			path = blockLoopPath(&views[s], &cells[s], r.loopK, MarkerTrim(startType), MarkerTrim(endType))
		} else {
			pts := make([]float64, len(r.points))
			for k := 0; k+1 < len(r.points); k += 2 {
				pts[k] = r.points[k] + ox
				pts[k+1] = r.points[k+1] + oy
			}
			path = blockTrace(pts, MarkerTrim(startType), MarkerTrim(endType))
		}
		thick := edge.Thickness == "thick"
		color, strokeOv := ResolveEdgePaint(&path, []float64{path.SX, path.SY, path.EX, path.EY}, fills, "", "", startType, endType, thick, ctx.Theme, &casings)
		thickAttr := ""
		if thick {
			thickAttr = ` stroke-width="2.5"`
		}
		dashAttr := ""
		if edge.Pattern == "dotted" {
			dashAttr = ` stroke-dasharray="3 4"`
		}
		bg := ctx.Theme.Bg()
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge" data-id="%s"%s><path d="%s"%s%s/>%s%s</g>`,
			EscText(edge.ID), strokeOv, path.D, thickAttr, dashAttr,
			Marker(startType, path.SX, path.SY, path.SDX, path.SDY, color, bg),
			Marker(endType, path.EX, path.EY, path.EDX, path.EDY, color, bg)))
		if r.label.Width > 0 {
			labelsOut.WriteString(EdgeLabelSVG(edge.ID, &r.label, r.lx+ox, r.ly+oy, "", ctx.Theme, ctx.Icons))
		}
	}

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var svgBody strings.Builder
	svgBody.WriteString(LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	PushGroup(&svgBody, "pele-clusters", clusters.String())
	svgBody.WriteString(CasingsSVG(casings.String(), ctx.Theme))
	if edgesOut.Len() > 0 {
		svgBody.WriteString(fmt.Sprintf(`<g class="pele-edges" fill="none" stroke="%s" stroke-linecap="round">%s</g>`, ctx.Theme.Line(), edgesOut.String()))
	}
	svgBody.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))
	if labelsOut.Len() > 0 {
		svgBody.WriteString(fmt.Sprintf(`<g class="pele-edge-labels" font-size="%s">%s</g>`, Num(edgeSize), labelsOut.String()))
	}

	return ctx.FinishPlain("block", width, height, size, Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr}, svgBody.String())
}
