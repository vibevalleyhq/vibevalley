package pele

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func registerDiag_requirement() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramRequirement,
		Section: "requirement",
		Math:    true,
		ParseFn: parseRequirementModel,
	})
}

const (
	reqMaxStyleCopies = 1_000_000
	reqRelContains    = "contains"
)

type Requirement struct {
	Name         string
	ReqType      string
	ReqID        string
	Text         string
	Risk         string
	VerifyMethod string
	CSSStyles    []string
	Classes      []string
}

type RequirementElement struct {
	Name      string
	ElemType  string
	DocRef    string
	CSSStyles []string
	Classes   []string
}

type RequirementRelation struct {
	RelType string
	Src     string
	Dst     string
}

type RequirementClass struct {
	ID         string
	Styles     []string
	TextStyles []string
}

type RequirementModel struct {
	Direction    string
	Requirements map[string]*Requirement
	ReqOrder     []string
	Elements     map[string]*RequirementElement
	ElemOrder    []string
	Relations    []RequirementRelation
	Classes      map[string]*RequirementClass
	Title        string
	AccTitle     string
	AccDescr     string

	newID           string
	newText         string
	newRisk         string
	newVerifyMethod string
	newElemType     string
	newDocRef       string
	styleCopies     int
}

func (m *RequirementModel) DiagramType() DiagramType { return DiagramRequirement }

func (m *RequirementModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderRequirement(m, ctx), nil
}

func (m *RequirementModel) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(m.Requirements)+len(m.Elements))
	for _, id := range m.ReqOrder {
		r := m.Requirements[id]
		nodes[id] = ModelNodeMeta{ID: id, Label: r.Name}
	}
	for _, id := range m.ElemOrder {
		e := m.Elements[id]
		if _, exists := nodes[id]; !exists {
			nodes[id] = ModelNodeMeta{ID: id, Label: e.Name}
		}
	}
	edges := make([]ModelEdgeMeta, 0, len(m.Relations))
	for idx, rel := range m.Relations {
		edges = append(edges, ModelEdgeMeta{
			ID:     fmt.Sprintf("%s-%s-%d", rel.Src, rel.Dst, idx),
			FromID: rel.Src,
			ToID:   rel.Dst,
			Label:  rel.RelType,
		})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *RequirementModel) copyStyles(target *[]string, styles []string) *PeleError {
	m.styleCopies += len(styles)
	if m.styleCopies > reqMaxStyleCopies {
		return NewPeleError("Requirement diagram applies too many style declarations.", ErrorLimit).WithDiagramType(DiagramRequirement)
	}
	*target = append(*target, styles...)
	return nil
}

func (m *RequirementModel) addRequirement(name, reqType string) {
	if _, exists := m.Requirements[name]; !exists {
		m.Requirements[name] = &Requirement{
			Name:         name,
			ReqType:      reqType,
			ReqID:        m.newID,
			Text:         m.newText,
			Risk:         m.newRisk,
			VerifyMethod: m.newVerifyMethod,
			Classes:      []string{"default"},
		}
		m.ReqOrder = append(m.ReqOrder, name)
	}
	m.newID = ""
	m.newText = ""
	m.newRisk = ""
	m.newVerifyMethod = ""
}

func (m *RequirementModel) addElement(name string) {
	if _, exists := m.Elements[name]; !exists {
		m.Elements[name] = &RequirementElement{
			Name:     name,
			ElemType: m.newElemType,
			DocRef:   m.newDocRef,
			Classes:  []string{"default"},
		}
		m.ElemOrder = append(m.ElemOrder, name)
	}
	m.newElemType = ""
	m.newDocRef = ""
}

func (m *RequirementModel) setCSSStyle(ids, styles []string) *PeleError {
	for _, id := range ids {
		var target *[]string
		if req, ok := m.Requirements[id]; ok {
			target = &req.CSSStyles
		} else if elem, ok := m.Elements[id]; ok {
			target = &elem.CSSStyles
		} else {
			return nil
		}
		for _, s := range styles {
			if strings.ContainsRune(s, ',') {
				if err := m.copyStyles(target, strings.Split(s, ",")); err != nil {
					return err
				}
			} else {
				if err := m.copyStyles(target, []string{s}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (m *RequirementModel) setClass(ids, classNames []string) *PeleError {
	for _, id := range ids {
		var classesVec, stylesVec *[]string
		if req, ok := m.Requirements[id]; ok {
			classesVec = &req.Classes
			stylesVec = &req.CSSStyles
		} else if elem, ok := m.Elements[id]; ok {
			classesVec = &elem.Classes
			stylesVec = &elem.CSSStyles
		} else {
			continue
		}
		for _, cname := range classNames {
			*classesVec = append(*classesVec, cname)
			if cls, ok := m.Classes[cname]; ok && len(cls.Styles) > 0 {
				if err := m.copyStyles(stylesVec, cls.Styles); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (m *RequirementModel) defineClass(ids, style []string) *PeleError {
	var split []string
	for _, s := range style {
		split = append(split, strings.Split(s, ",")...)
	}
	for _, id := range ids {
		cls, ok := m.Classes[id]
		if !ok {
			cls = &RequirementClass{ID: id}
			m.Classes[id] = cls
		}
		for _, s := range style {
			if strings.Contains(s, "color") {
				cls.TextStyles = append(cls.TextStyles, strings.Replace(s, "fill", "bgFill", 1))
			}
			cls.Styles = append(cls.Styles, s)
		}
		for _, rid := range m.ReqOrder {
			req := m.Requirements[rid]
			for _, c := range req.Classes {
				if c == id {
					if err := m.copyStyles(&req.CSSStyles, split); err != nil {
						return err
					}
					break
				}
			}
		}
		for _, eid := range m.ElemOrder {
			elem := m.Elements[eid]
			for _, c := range elem.Classes {
				if c == id {
					if err := m.copyStyles(&elem.CSSStyles, split); err != nil {
						return err
					}
					break
				}
			}
		}
	}
	return nil
}

// --- Requirement lexer & parser ---

type reqTok uint8

const (
	rtEnd reqTok = iota
	rtError
	rtTitle
	rtAccTitle
	rtAccTitleValue
	rtAccDescr
	rtAccDescrValue
	rtAccDescrMultilineValue
	rtDirTB
	rtDirBT
	rtDirRL
	rtDirLR
	rtNewline
	rtEof
	rtRD
	rtStructStart
	rtStructStop
	rtStyleSep
	rtColonSep
	rtID
	rtText
	rtRisk
	rtVerifyMthd
	rtRequirement
	rtFuncReq
	rtIfaceReq
	rtPerfReq
	rtPhysReq
	rtDesignConstr
	rtLowRisk
	rtMedRisk
	rtHighRisk
	rtVerifyAnalysis
	rtVerifyDemo
	rtVerifyInspect
	rtVerifyTest
	rtElement
	rtContains
	rtCopies
	rtDerives
	rtSatisfies
	rtVerifies
	rtRefines
	rtTraces
	rtType
	rtDocRef
	rtStyle
	rtClassDef
	rtClass
	rtAlpha
	rtColon
	rtSemicolon
	rtPercent
	rtMinus
	rtBrkt
	rtEndArrowL
	rtEndArrowR
	rtLine
	rtQString
	rtUnqString
	rtComma
)

func reqTokName(t reqTok) string {
	switch t {
	case rtEnd:
		return "$end"
	case rtError:
		return "INVALID"
	case rtTitle:
		return "title"
	case rtAccTitle:
		return "acc_title"
	case rtAccTitleValue:
		return "acc_title_value"
	case rtAccDescr:
		return "acc_descr"
	case rtAccDescrValue:
		return "acc_descr_value"
	case rtAccDescrMultilineValue:
		return "acc_descr_multiline_value"
	case rtDirTB:
		return "direction_tb"
	case rtDirBT:
		return "direction_bt"
	case rtDirRL:
		return "direction_rl"
	case rtDirLR:
		return "direction_lr"
	case rtNewline:
		return "NEWLINE"
	case rtEof:
		return "EOF"
	case rtRD:
		return "RD"
	case rtStructStart:
		return "STRUCT_START"
	case rtStructStop:
		return "STRUCT_STOP"
	case rtStyleSep:
		return "STYLE_SEPARATOR"
	case rtColonSep:
		return "COLONSEP"
	case rtID:
		return "ID"
	case rtText:
		return "TEXT"
	case rtRisk:
		return "RISK"
	case rtVerifyMthd:
		return "VERIFYMTHD"
	case rtRequirement:
		return "REQUIREMENT"
	case rtFuncReq:
		return "FUNCTIONAL_REQUIREMENT"
	case rtIfaceReq:
		return "INTERFACE_REQUIREMENT"
	case rtPerfReq:
		return "PERFORMANCE_REQUIREMENT"
	case rtPhysReq:
		return "PHYSICAL_REQUIREMENT"
	case rtDesignConstr:
		return "DESIGN_CONSTRAINT"
	case rtLowRisk:
		return "LOW_RISK"
	case rtMedRisk:
		return "MED_RISK"
	case rtHighRisk:
		return "HIGH_RISK"
	case rtVerifyAnalysis:
		return "VERIFY_ANALYSIS"
	case rtVerifyDemo:
		return "VERIFY_DEMONSTRATION"
	case rtVerifyInspect:
		return "VERIFY_INSPECTION"
	case rtVerifyTest:
		return "VERIFY_TEST"
	case rtElement:
		return "ELEMENT"
	case rtContains:
		return "CONTAINS"
	case rtCopies:
		return "COPIES"
	case rtDerives:
		return "DERIVES"
	case rtSatisfies:
		return "SATISFIES"
	case rtVerifies:
		return "VERIFIES"
	case rtRefines:
		return "REFINES"
	case rtTraces:
		return "TRACES"
	case rtType:
		return "TYPE"
	case rtDocRef:
		return "DOCREF"
	case rtStyle:
		return "STYLE"
	case rtClassDef:
		return "CLASSDEF"
	case rtClass:
		return "CLASS"
	case rtAlpha:
		return "ALPHA"
	case rtColon:
		return "COLON"
	case rtSemicolon:
		return "SEMICOLON"
	case rtPercent:
		return "PERCENT"
	case rtMinus:
		return "MINUS"
	case rtBrkt:
		return "BRKT"
	case rtEndArrowL:
		return "END_ARROW_L"
	case rtEndArrowR:
		return "END_ARROW_R"
	case rtLine:
		return "LINE"
	case rtQString:
		return "qString"
	case rtUnqString:
		return "unqString"
	case rtComma:
		return "COMMA"
	default:
		return "UNKNOWN"
	}
}

func reqLookupKeyword(word string) (reqTok, bool) {
	switch word {
	case "requirementdiagram":
		return rtRD, true
	case "id":
		return rtID, true
	case "text":
		return rtText, true
	case "risk":
		return rtRisk, true
	case "verifymethod":
		return rtVerifyMthd, true
	case "requirement":
		return rtRequirement, true
	case "functionalrequirement":
		return rtFuncReq, true
	case "interfacerequirement":
		return rtIfaceReq, true
	case "performancerequirement":
		return rtPerfReq, true
	case "physicalrequirement":
		return rtPhysReq, true
	case "designconstraint":
		return rtDesignConstr, true
	case "low":
		return rtLowRisk, true
	case "medium":
		return rtMedRisk, true
	case "high":
		return rtHighRisk, true
	case "analysis":
		return rtVerifyAnalysis, true
	case "demonstration":
		return rtVerifyDemo, true
	case "inspection":
		return rtVerifyInspect, true
	case "test":
		return rtVerifyTest, true
	case "element":
		return rtElement, true
	case "contains":
		return rtContains, true
	case "copies":
		return rtCopies, true
	case "derives":
		return rtDerives, true
	case "satisfies":
		return rtSatisfies, true
	case "verifies":
		return rtVerifies, true
	case "refines":
		return rtRefines, true
	case "traces":
		return rtTraces, true
	case "type":
		return rtType, true
	case "docref":
		return rtDocRef, true
	case "style":
		return rtStyle, true
	case "classdef":
		return rtClassDef, true
	case "class":
		return rtClass, true
	default:
		return 0, false
	}
}

type reqLexState uint8

const (
	rlInitial reqLexState = iota
	rlStringLit
	rlStyle
	rlAccTitle
	rlAccDescr
	rlAccDescrMulti
)

func reqIsStop(b byte) bool {
	return b == ':' || b == ',' || b == '\r' || b == '\n' || b == '{' || b == '<' || b == '>' || b == '-' || b == '='
}

func reqMatchCI(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func reqScanAccPrefix(src string, at int, word string, delim byte) (int, bool) {
	if !reqMatchCI(src[at:], word) {
		return 0, false
	}
	q := at + len(word)
	for q < len(src) {
		r, sz := utf8.DecodeRuneInString(src[q:])
		if IsSpace(r) {
			q += sz
		} else {
			break
		}
	}
	if q >= len(src) || src[q] != delim {
		return 0, false
	}
	q++
	for q < len(src) {
		r, sz := utf8.DecodeRuneInString(src[q:])
		if IsSpace(r) {
			q += sz
		} else {
			break
		}
	}
	return q, true
}

func reqScanDirections(src string) ([4][]int, [4][]int, bool) {
	var starts, ends [4][]int
	anyDir := false
	n := len(src)
	pos := 0
	for pos+12 <= n {
		if (src[pos]|32) == 'd' && reqMatchCI(src[pos:], "direction") {
			q := pos + 9
			spStart := q
			for q < n {
				r, sz := utf8.DecodeRuneInString(src[q:])
				if IsSpace(r) {
					q += sz
				} else {
					break
				}
			}
			if q > spStart && q+2 <= n {
				k := -1
				if reqMatchCI(src[q:], "tb") {
					k = 0
				} else if reqMatchCI(src[q:], "bt") {
					k = 1
				} else if reqMatchCI(src[q:], "rl") {
					k = 2
				} else if reqMatchCI(src[q:], "lr") {
					k = 3
				}
				if k >= 0 {
					starts[k] = append(starts[k], pos)
					ends[k] = append(ends[k], q+2)
					anyDir = true
					pos = q + 2
					continue
				}
			}
		}
		_, sz := utf8.DecodeRuneInString(src[pos:])
		pos += sz
	}
	return starts, ends, anyDir
}

func reqLineBreak(src string, from int) int {
	if rel := strings.IndexByte(src[from:], '\n'); rel >= 0 {
		return from + rel
	}
	return len(src)
}

type reqTokens struct {
	types  []reqTok
	texts  []string
	starts []int
}

func tokenizeRequirement(src string) reqTokens {
	n := len(src)
	var out reqTokens
	var stack []reqLexState
	state := rlInitial
	p := 0

	dirStarts, dirEnds, anyDir := reqScanDirections(src)
	var dirSeen [4]int
	lineEndKnown := false
	lineEnd := 0

	emit := func(tok reqTok, s, e int) {
		out.types = append(out.types, tok)
		out.texts = append(out.texts, src[s:e])
		out.starts = append(out.starts, s)
		p = e
	}
	popState := func() {
		if len(stack) > 0 {
			state = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
		}
	}
	dirToks := [4]reqTok{rtDirTB, rtDirBT, rtDirRL, rtDirLR}

	for p < n {
		r, sz := utf8.DecodeRuneInString(src[p:])
		ok := false
		switch state {
		case rlInitial:
			lower := r | 32
			if lower == 't' && reqMatchCI(src[p:], "title") && p+5 < n {
				sp, spSz := utf8.DecodeRuneInString(src[p+5:])
				if IsSpace(sp) {
					bodyStart := p + 5 + spSz
					q := bodyStart
					for q < n && src[q] != '#' && src[q] != '\n' && src[q] != ';' {
						q++
					}
					if q > bodyStart {
						emit(rtTitle, p, q)
						ok = true
					}
				}
			}
			if !ok && lower == 'a' && p+2 < n && (src[p+1]|32) == 'c' && (src[p+2]|32) == 'c' {
				if e, m := reqScanAccPrefix(src, p, "accTitle", ':'); m {
					stack = append(stack, state)
					state = rlAccTitle
					emit(rtAccTitle, p, e)
					ok = true
				} else if e, m := reqScanAccPrefix(src, p, "accDescr", ':'); m {
					stack = append(stack, state)
					state = rlAccDescr
					emit(rtAccDescr, p, e)
					ok = true
				} else if e, m := reqScanAccPrefix(src, p, "accDescr", '{'); m {
					stack = append(stack, state)
					state = rlAccDescrMulti
					p = e
					ok = true
				}
			}
			if !ok && anyDir && !IsLineEnd(r) {
				if !lineEndKnown || lineEnd < p {
					lineEnd = FindLineEnd(src, p)
					lineEndKnown = true
					for k := range 4 {
						list := dirStarts[k]
						j := dirSeen[k]
						for j < len(list) && list[j] <= lineEnd {
							j++
						}
						dirSeen[k] = j
					}
				}
				for k := range 4 {
					if dirSeen[k] > 0 {
						j := dirSeen[k] - 1
						if dirStarts[k][j] >= p {
							end := reqLineBreak(src, dirEnds[k][j])
							emit(dirToks[k], p, end)
							ok = true
							break
						}
					}
				}
			}
			if !ok {
				if r == '\n' || (r == '\r' && p+1 < n && src[p+1] == '\n') {
					q := p
					for q < n {
						if src[q] == '\n' {
							q++
						} else if src[q] == '\r' && q+1 < n && src[q+1] == '\n' {
							q += 2
						} else {
							break
						}
					}
					emit(rtNewline, p, q)
					ok = true
				} else if IsSpace(r) {
					p += sz
					for p < n {
						nr, nsz := utf8.DecodeRuneInString(src[p:])
						if IsSpace(nr) {
							p += nsz
						} else {
							break
						}
					}
					ok = true
				} else if r == '#' || r == '%' {
					p = reqLineBreak(src, p)
					ok = true
				} else if IsWord(r) {
					q := p + 1
					for q < n && IsWord(rune(src[q])) {
						q++
					}
					if q-p <= 22 {
						if kw, found := reqLookupKeyword(strings.ToLower(src[p:q])); found {
							if kw == rtStyle || kw == rtClassDef || kw == rtClass {
								stack = append(stack, state)
								state = rlStyle
							}
							emit(kw, p, q)
							ok = true
						}
					}
					if !ok {
						for q < n {
							d := src[q]
							if d < 128 && reqIsStop(d) {
								break
							}
							q++
						}
						out.types = append(out.types, rtUnqString)
						out.texts = append(out.texts, strings.TrimSpace(src[p:q]))
						out.starts = append(out.starts, p)
						p = q
						ok = true
					}
				} else {
					switch r {
					case '{':
						emit(rtStructStart, p, p+1)
						ok = true
					case '}':
						emit(rtStructStop, p, p+1)
						ok = true
					case ':':
						if p+2 < n && src[p+1] == ':' && src[p+2] == ':' {
							emit(rtStyleSep, p, p+3)
						} else {
							emit(rtColonSep, p, p+1)
						}
						ok = true
					case '<':
						if p+1 < n && src[p+1] == '-' {
							emit(rtEndArrowL, p, p+2)
							ok = true
						}
					case '-':
						if p+1 < n && src[p+1] == '>' {
							emit(rtEndArrowR, p, p+2)
						} else {
							emit(rtLine, p, p+1)
						}
						ok = true
					case '"':
						stack = append(stack, state)
						state = rlStringLit
						p++
						ok = true
					case ',':
						emit(rtComma, p, p+1)
						ok = true
					}
				}
			}
		case rlStyle:
			if IsWord(r) {
				q := p + 1
				for q < n && IsWord(rune(src[q])) {
					q++
				}
				emit(rtAlpha, p, q)
				ok = true
			} else {
				switch r {
				case ':':
					emit(rtColon, p, p+1)
					ok = true
				case ';':
					emit(rtSemicolon, p, p+1)
					ok = true
				case '%':
					emit(rtPercent, p, p+1)
					ok = true
				case '-':
					emit(rtMinus, p, p+1)
					ok = true
				case '#':
					emit(rtBrkt, p, p+1)
					ok = true
				case ' ':
					p++
					ok = true
				case '"':
					stack = append(stack, state)
					state = rlStringLit
					p++
					ok = true
				case '\n':
					popState()
					p++
					ok = true
				case ',':
					emit(rtComma, p, p+1)
					ok = true
				}
			}
		case rlStringLit:
			if r == '"' {
				popState()
				p++
			} else {
				e := n
				if rel := strings.IndexByte(src[p:], '"'); rel >= 0 {
					e = p + rel
				}
				emit(rtQString, p, e)
			}
			ok = true
		case rlAccTitle:
			popState()
			emit(rtAccTitleValue, p, reqLineBreak(src, p))
			ok = true
		case rlAccDescr:
			popState()
			emit(rtAccDescrValue, p, reqLineBreak(src, p))
			ok = true
		case rlAccDescrMulti:
			if r == '}' {
				popState()
				p++
			} else {
				e := n
				if rel := strings.IndexByte(src[p:], '}'); rel >= 0 {
					e = p + rel
				}
				emit(rtAccDescrMultilineValue, p, e)
			}
			ok = true
		}
		if !ok {
			out.types = append(out.types, rtError)
			out.texts = append(out.texts, "")
			out.starts = append(out.starts, p)
			return out
		}
	}

	switch state {
	case rlInitial:
		out.types = append(out.types, rtEof)
		out.texts = append(out.texts, "")
		out.starts = append(out.starts, n)
	case rlStringLit:
		out.types = append(out.types, rtQString)
		out.texts = append(out.texts, "")
		out.starts = append(out.starts, n)
	case rlAccTitle:
		out.types = append(out.types, rtAccTitleValue)
		out.texts = append(out.texts, "")
		out.starts = append(out.starts, n)
	case rlAccDescr:
		out.types = append(out.types, rtAccDescrValue)
		out.texts = append(out.texts, "")
		out.starts = append(out.starts, n)
	case rlAccDescrMulti:
		out.types = append(out.types, rtAccDescrMultilineValue)
		out.texts = append(out.texts, "")
		out.starts = append(out.starts, n)
	}
	out.types = append(out.types, rtEnd)
	out.texts = append(out.texts, "")
	out.starts = append(out.starts, n)
	return out
}

func reqTypeValue(t reqTok) (string, bool) {
	switch t {
	case rtRequirement:
		return "Requirement", true
	case rtFuncReq:
		return "Functional Requirement", true
	case rtIfaceReq:
		return "Interface Requirement", true
	case rtPerfReq:
		return "Performance Requirement", true
	case rtPhysReq:
		return "Physical Requirement", true
	case rtDesignConstr:
		return "Design Constraint", true
	default:
		return "", false
	}
}

func reqRiskValue(t reqTok) (string, bool) {
	switch t {
	case rtLowRisk:
		return "Low", true
	case rtMedRisk:
		return "Medium", true
	case rtHighRisk:
		return "High", true
	default:
		return "", false
	}
}

func reqVerifyValue(t reqTok) (string, bool) {
	switch t {
	case rtVerifyAnalysis:
		return "Analysis", true
	case rtVerifyDemo:
		return "Demonstration", true
	case rtVerifyInspect:
		return "Inspection", true
	case rtVerifyTest:
		return "Test", true
	default:
		return "", false
	}
}

func reqRelValue(t reqTok) (string, bool) {
	switch t {
	case rtContains:
		return "contains", true
	case rtCopies:
		return "copies", true
	case rtDerives:
		return "derives", true
	case rtSatisfies:
		return "satisfies", true
	case rtVerifies:
		return "verifies", true
	case rtRefines:
		return "refines", true
	case rtTraces:
		return "traces", true
	default:
		return "", false
	}
}

func reqIsStylePart(t reqTok) bool {
	return t == rtAlpha || t == rtColon || t == rtBrkt || t == rtMinus || t == rtSemicolon
}

type reqParser struct {
	src    string
	origin *SourceMap
	tokens reqTokens
	i      int
}

func (p *reqParser) peek() reqTok { return p.tokens.types[p.i] }

func (p *reqParser) takeText() string {
	s := p.tokens.texts[p.i]
	p.i++
	return s
}

func (p *reqParser) fail(expected ...reqTok) *PeleError {
	t := p.peek()
	if t == rtError {
		return SyntaxError(DiagramRequirement, p.src, p.tokens.starts[p.i], "", true, p.origin)
	}
	names := make([]string, len(expected))
	for i, tok := range expected {
		names[i] = "'" + reqTokName(tok) + "'"
	}
	return SyntaxError(DiagramRequirement, p.src, p.tokens.starts[p.i],
		fmt.Sprintf("Expecting %s, got '%s'", strings.Join(names, ", "), reqTokName(t)), false, p.origin)
}

func (p *reqParser) expect(tok reqTok) (string, *PeleError) {
	if p.peek() != tok {
		return "", p.fail(tok)
	}
	return p.takeText(), nil
}

func (p *reqParser) str() (string, *PeleError) {
	if p.peek() != rtUnqString && p.peek() != rtQString {
		return "", p.fail(rtQString, rtUnqString)
	}
	return p.takeText(), nil
}

func (p *reqParser) directive(db *RequirementModel) (bool, *PeleError) {
	switch p.peek() {
	case rtAccTitle:
		p.i++
		v, err := p.expect(rtAccTitleValue)
		if err != nil {
			return false, err
		}
		db.AccTitle = TrimAccTitle(strings.TrimSpace(v))
		return true, nil
	case rtAccDescr:
		p.i++
		v, err := p.expect(rtAccDescrValue)
		if err != nil {
			return false, err
		}
		db.AccDescr = CollapseNewlineWS(strings.TrimSpace(v))
		return true, nil
	case rtAccDescrMultilineValue:
		v := p.takeText()
		db.AccDescr = CollapseNewlineWS(strings.TrimSpace(v))
		return true, nil
	default:
		return false, nil
	}
}

func (p *reqParser) idList() ([]string, *PeleError) {
	var list []string
	for {
		t := p.peek()
		if t != rtAlpha && t != rtUnqString && t != rtQString {
			return nil, p.fail(rtQString, rtUnqString, rtAlpha)
		}
		list = append(list, p.takeText())
		if p.peek() != rtComma {
			return list, nil
		}
		p.i++
	}
}

func (p *reqParser) stylesOpt() ([]string, *PeleError) {
	var styles []string
	for {
		if !reqIsStylePart(p.peek()) {
			return nil, p.fail(rtAlpha, rtColon, rtSemicolon, rtMinus, rtBrkt)
		}
		var sb strings.Builder
		sb.WriteString(p.takeText())
		for reqIsStylePart(p.peek()) {
			sb.WriteString(p.takeText())
		}
		styles = append(styles, sb.String())
		if p.peek() != rtComma {
			return styles, nil
		}
		p.i++
	}
}

func (p *reqParser) classList() ([]string, *PeleError) {
	var classes []string
	switch p.peek() {
	case rtStyleSep:
		p.i++
		list, err := p.idList()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(rtStructStart); err != nil {
			return nil, err
		}
		classes = list
	case rtStructStart:
		p.i++
	default:
		return nil, p.fail(rtStructStart, rtStyleSep)
	}
	if _, err := p.expect(rtNewline); err != nil {
		return nil, err
	}
	return classes, nil
}

func (p *reqParser) body(requirement bool, db *RequirementModel) *PeleError {
	type fieldEntry struct {
		kind  reqTok
		value string
	}
	var entries []fieldEntry
	for {
		t := p.peek()
		if t == rtStructStop {
			p.i++
			break
		}
		if t == rtNewline {
			p.i++
			continue
		}
		valid := false
		if requirement {
			valid = t == rtID || t == rtText || t == rtRisk || t == rtVerifyMthd
		} else {
			valid = t == rtType || t == rtDocRef
		}
		if !valid {
			if requirement {
				return p.fail(rtID, rtText, rtRisk, rtVerifyMthd, rtNewline, rtStructStop)
			}
			return p.fail(rtType, rtDocRef, rtNewline, rtStructStop)
		}
		p.i++
		if _, err := p.expect(rtColonSep); err != nil {
			return err
		}
		var val string
		switch t {
		case rtRisk:
			s, ok := reqRiskValue(p.peek())
			if !ok {
				return p.fail(rtLowRisk, rtMedRisk, rtHighRisk)
			}
			p.i++
			val = s
		case rtVerifyMthd:
			s, ok := reqVerifyValue(p.peek())
			if !ok {
				return p.fail(rtVerifyAnalysis, rtVerifyDemo, rtVerifyInspect, rtVerifyTest)
			}
			p.i++
			val = s
		default:
			var err *PeleError
			val, err = p.str()
			if err != nil {
				return err
			}
		}
		entries = append(entries, fieldEntry{kind: t, value: val})
		if _, err := p.expect(rtNewline); err != nil {
			return err
		}
	}
	for _, e := range slices.Backward(entries) {

		switch e.kind {
		case rtID:
			db.newID = e.value
		case rtText:
			db.newText = e.value
		case rtRisk:
			db.newRisk = e.value
		case rtVerifyMthd:
			db.newVerifyMethod = e.value
		case rtType:
			db.newElemType = e.value
		case rtDocRef:
			db.newDocRef = e.value
		}
	}
	return nil
}

func parseRequirementModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	db := &RequirementModel{
		Direction:    "TB",
		Requirements: make(map[string]*Requirement),
		Elements:     make(map[string]*RequirementElement),
		Classes:      make(map[string]*RequirementClass),
		Title:        ctx.Title,
	}
	p := &reqParser{
		src:    src,
		origin: ctx.Origin,
		tokens: tokenizeRequirement(src),
	}
	for {
		ok, err := p.directive(db)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		if p.peek() == rtNewline {
			p.i++
		}
	}
	if p.peek() != rtRD {
		return nil, p.fail(rtRD, rtAccTitle, rtAccDescr, rtAccDescrMultilineValue)
	}
	p.i++
	if _, err := p.expect(rtNewline); err != nil {
		return nil, err
	}

	for {
		t := p.peek()
		if t == rtEof {
			return db, nil
		}
		if t == rtNewline {
			p.i++
			continue
		}
		if ok, err := p.directive(db); err != nil {
			return nil, err
		} else if ok {
			continue
		}
		switch t {
		case rtDirTB:
			p.i++
			db.Direction = "TB"
		case rtDirBT:
			p.i++
			db.Direction = "BT"
		case rtDirRL:
			p.i++
			db.Direction = "RL"
		case rtDirLR:
			p.i++
			db.Direction = "LR"
		case rtElement:
			p.i++
			name, err := p.str()
			if err != nil {
				return nil, err
			}
			cls, err := p.classList()
			if err != nil {
				return nil, err
			}
			if err := p.body(false, db); err != nil {
				return nil, err
			}
			db.addElement(name)
			if len(cls) > 0 {
				if err := db.setClass([]string{name}, cls); err != nil {
					return nil, err
				}
			}
		case rtStyle:
			p.i++
			ids, err := p.idList()
			if err != nil {
				return nil, err
			}
			styles, err := p.stylesOpt()
			if err != nil {
				return nil, err
			}
			if err := db.setCSSStyle(ids, styles); err != nil {
				return nil, err
			}
		case rtClassDef:
			p.i++
			ids, err := p.idList()
			if err != nil {
				return nil, err
			}
			styles, err := p.stylesOpt()
			if err != nil {
				return nil, err
			}
			if err := db.defineClass(ids, styles); err != nil {
				return nil, err
			}
		case rtClass:
			p.i++
			ids, err := p.idList()
			if err != nil {
				return nil, err
			}
			cls, err := p.idList()
			if err != nil {
				return nil, err
			}
			if err := db.setClass(ids, cls); err != nil {
				return nil, err
			}
		case rtUnqString, rtQString:
			id := p.takeText()
			next := p.peek()
			if next == rtStyleSep {
				p.i++
				cls, err := p.idList()
				if err != nil {
					return nil, err
				}
				if err := db.setClass([]string{id}, cls); err != nil {
					return nil, err
				}
			} else if next == rtEndArrowL || next == rtLine {
				p.i++
				relStr, ok := reqRelValue(p.peek())
				if !ok {
					return nil, p.fail(rtContains, rtCopies, rtDerives, rtSatisfies, rtVerifies, rtRefines, rtTraces)
				}
				p.i++
				endTok := rtLine
				if next == rtLine {
					endTok = rtEndArrowR
				}
				if _, err := p.expect(endTok); err != nil {
					return nil, err
				}
				other, err := p.str()
				if err != nil {
					return nil, err
				}
				if next == rtLine {
					db.Relations = append(db.Relations, RequirementRelation{RelType: relStr, Src: id, Dst: other})
				} else {
					db.Relations = append(db.Relations, RequirementRelation{RelType: relStr, Src: other, Dst: id})
				}
			} else {
				return nil, p.fail(rtStyleSep, rtEndArrowL, rtLine)
			}
		default:
			if reqType, ok := reqTypeValue(t); ok {
				p.i++
				name, err := p.str()
				if err != nil {
					return nil, err
				}
				cls, err := p.classList()
				if err != nil {
					return nil, err
				}
				if err := p.body(true, db); err != nil {
					return nil, err
				}
				db.addRequirement(name, reqType)
				if len(cls) > 0 {
					if err := db.setClass([]string{name}, cls); err != nil {
						return nil, err
					}
				}
				continue
			}
			return nil, p.fail(
				rtNewline, rtEof, rtAccTitle, rtAccDescr, rtAccDescrMultilineValue,
				rtDirTB, rtDirBT, rtDirRL, rtDirLR,
				rtRequirement, rtFuncReq, rtIfaceReq, rtPerfReq, rtPhysReq, rtDesignConstr,
				rtElement, rtClassDef, rtClass, rtStyle, rtUnqString, rtQString,
			)
		}
	}
}

// --- Requirement renderer ---

const (
	reqNodeSep        = 40.0
	reqEdgeSep        = 16.0
	reqRankSep        = 56.0
	reqPadX           = 14.0
	reqPadY           = 10.0
	reqRowGap         = 2.0
	reqColGap         = 12.0
	reqMinWidth       = 120.0
	reqNameWrap       = 280.0
	reqValueWrap      = 240.0
	reqLoop           = 26.0
	reqContainsRadius = 6.0
	reqArrowLength    = 9.0
	reqArrowHalf      = 4.5
	reqEndStep        = 28.0
	reqEndMargin      = 14.0
)

type reqRow struct {
	key    Label
	value  Label
	height float64
}

type reqNodeView struct {
	id         string
	isReq      bool
	cssClasses string
	style      ResolvedStyle
	kind       Label
	name       Label
	rows       []reqRow
	keyWidth   float64
	headHeight float64
	w          float64
	h          float64
}

func reqRestyle(label Label, bits TextStyle, measurer TextMeasurer) Label {
	if bits.IsEmpty() || len(label.Lines) == 0 {
		return label
	}
	width := 0.0
	widths := make([]float64, len(label.Lines))
	for i := range label.Lines {
		total := 0.0
		for j := range label.Lines[i] {
			sp := &label.Lines[i][j]
			st := sp.Style | bits
			w := sp.Width
			if sp.Icon == "" && sp.Math == nil {
				w = measurer.Width(sp.Text, label.Size, st)
			}
			sp.Style = st
			sp.Width = w
			total += w
		}
		widths[i] = total
		if total > width {
			width = total
		}
	}
	label.Widths = widths
	label.Width = width
	return label
}

func reqStartText(label *Label, x, top float64, attrs string, theme *SvgTheme) string {
	shared := SharedStyle(label)
	var body, mathOut strings.Builder
	for i, line := range label.Lines {
		mid := top + label.LineMiddle(i)
		hasMath := false
		for _, s := range line {
			if s.Math != nil {
				hasMath = true
				break
			}
		}
		if hasMath {
			single := label.SingleLine(i)
			mathOut.WriteString(LabelSVG(&single, x+label.Widths[i]/2.0, mid, attrs, theme, nil))
			continue
		}
		y := mid + label.Size*0.35
		first := true
		for _, span := range line {
			if span.Icon != "" || span.Text == "" {
				continue
			}
			pos := ""
			if first {
				pos = fmt.Sprintf(` x="%s" y="%s"`, Num(x), Num(y))
				first = false
			}
			body.WriteString(fmt.Sprintf("<tspan%s%s>%s</tspan>", pos, SpanStyle(span.Style & ^shared, theme), Esc(span.Text)))
		}
	}
	var out strings.Builder
	if body.Len() > 0 {
		out.WriteString(fmt.Sprintf(`<text%s text-anchor="start" xml:space="preserve">%s</text>`,
			TextStyleAttrs(attrs, shared, theme), body.String()))
	}
	out.WriteString(mathOut.String())
	return out.String()
}

func reqContainsMarker(x, y, dx, dy float64) string {
	r := reqContainsRadius
	cx := x - dx*r
	cy := y - dy*r
	return fmt.Sprintf(`<circle class="pele-marker" %s/><path class="pele-marker" d="M%s,%sL%s,%sM%s,%sL%s,%s"/>`,
		CircleBox(cx, cy, r),
		Num(cx-dx*r), Num(cy-dy*r), Num(cx+dx*r), Num(cy+dy*r),
		Num(cx+dy*r), Num(cy-dx*r), Num(cx-dy*r), Num(cy+dx*r),
	)
}

func reqArrowMarker(x, y, dx, dy float64) string {
	bx := x - dx*reqArrowLength
	by := y - dy*reqArrowLength
	return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%s" stroke-linejoin="round"/>`,
		Num(bx-dy*reqArrowHalf), Num(by+dx*reqArrowHalf),
		Num(x), Num(y),
		Num(bx+dy*reqArrowHalf), Num(by-dx*reqArrowHalf),
	)
}

func renderRequirement(model *RequirementModel, ctx *RenderContext) Rendered {
	if !RunsAcross(model.Direction) {
		return drawRequirement(model, ctx, false)
	}
	return TurnToFit(ctx.Options, func(down bool) Rendered {
		return drawRequirement(model, ctx, down)
	})
}

func drawRequirement(model *RequirementModel, ctx *RenderContext, turned bool) Rendered {
	size := 16.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	small := math.Round(size * 0.875)
	pad := 8.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}

	totalNodes := len(model.ReqOrder) + len(model.ElemOrder)
	index := make(map[string]int, totalNodes)
	views := make([]reqNodeView, 0, totalNodes)
	cnodes := make([]layout.CNode, 0, totalNodes)

	addView := func(id string, isReq bool, kindStr string, fields [][2]string, cssStyles, classes []string) {
		style := ResolveStyle(cssStyles)
		base := style.TextStyle()
		nameSize := size
		bodySize := small
		if style.FontSize != nil {
			nameSize = *style.FontSize
			bodySize = *style.FontSize
		}
		kindLbl := reqRestyle(LayoutLabel(kindStr, false, ctx.Measurer, bodySize, 4000.0, TextStyleNone, nil, ctx.Math), base, ctx.Measurer)
		nameLbl := reqRestyle(LayoutLabel(id, true, ctx.Measurer, nameSize, reqNameWrap, TextStyleNone, nil, ctx.Math), base|TextStyleBold, ctx.Measurer)

		var rows []reqRow
		keyW, valW, bodyH := 0.0, 0.0, 0.0
		for _, f := range fields {
			if f[1] == "" {
				continue
			}
			kLbl := reqRestyle(LayoutLabel(f[0], false, ctx.Measurer, bodySize, 4000.0, TextStyleNone, nil, ctx.Math), base, ctx.Measurer)
			vLbl := reqRestyle(LayoutLabel(f[1], true, ctx.Measurer, bodySize, reqValueWrap, TextStyleNone, nil, ctx.Math), base, ctx.Measurer)
			h := math.Max(kLbl.Height, vLbl.Height)
			keyW = math.Max(keyW, kLbl.Width)
			valW = math.Max(valW, vLbl.Width)
			bodyH += h + reqRowGap
			rows = append(rows, reqRow{key: kLbl, value: vLbl, height: h})
		}
		if len(rows) > 0 {
			bodyH += 2.0*reqPadY - reqRowGap
		}
		headH := 2.0*reqPadY + kindLbl.Height + nameLbl.Height
		w := math.Max(reqMinWidth, math.Max(kindLbl.Width, nameLbl.Width)+2.0*reqPadX)
		if len(rows) > 0 {
			w = math.Max(w, keyW+reqColGap+valW+2.0*reqPadX)
		}
		h := headH + bodyH
		if _, exists := index[id]; !exists {
			index[id] = len(views)
		}
		c := layout.NewCNode(w, h, -1)
		c.Seq = len(views)
		views = append(views, reqNodeView{
			id:         id,
			isReq:      isReq,
			cssClasses: strings.Join(classes, " "),
			style:      style,
			kind:       kindLbl,
			name:       nameLbl,
			rows:       rows,
			keyWidth:   keyW,
			headHeight: headH,
			w:          w,
			h:          h,
		})
		cnodes = append(cnodes, c)
	}

	for _, id := range model.ReqOrder {
		r := model.Requirements[id]
		addView(r.Name, true, "«"+r.ReqType+"»", [][2]string{
			{"ID", r.ReqID},
			{"Text", r.Text},
			{"Risk", r.Risk},
			{"Verification", r.VerifyMethod},
		}, r.CSSStyles, r.Classes)
	}
	for _, id := range model.ElemOrder {
		e := model.Elements[id]
		addView(e.Name, false, "«Element»", [][2]string{
			{"Type", e.ElemType},
			{"Doc Ref", e.DocRef},
		}, e.CSSStyles, e.Classes)
	}

	rootDir := layout.Direction(model.Direction)
	if turned {
		rootDir = layout.DirTB
	}
	sideways := rootDir == layout.DirLR || rootDir == layout.DirRL

	type drawnReqEdge struct {
		id       string
		relType  string
		contains bool
	}
	var cedges []layout.CEdge
	var edgeLabels []Label
	var drawn []drawnReqEdge

	for idx, rel := range model.Relations {
		src, ok1 := index[rel.Src]
		dst, ok2 := index[rel.Dst]
		if !ok1 || !ok2 {
			continue
		}
		lbl := LayoutLabel("«"+rel.RelType+"»", false, ctx.Measurer, small, 4000.0, TextStyleNone, nil, ctx.Math)
		if src == dst {
			if sideways {
				cnodes[src].H += 2.0 * (reqLoop + lbl.Height + 8.0)
			} else {
				cnodes[src].W += 2.0 * (reqLoop + lbl.Width + 12.0)
			}
		}
		drawn = append(drawn, drawnReqEdge{
			id:       fmt.Sprintf("%s-%s-%d", rel.Src, rel.Dst, idx),
			relType:  rel.RelType,
			contains: rel.RelType == reqRelContains,
		})
		edgeLabels = append(edgeLabels, lbl)
		cedges = append(cedges, layout.NewCEdge(src, dst, 1, lbl.Width+12.0, lbl.Height+4.0))
	}

	res := layout.CompoundLayout(cnodes, cedges, rootDir, layout.LayeredOptions{
		NodeSep: reqNodeSep,
		EdgeSep: reqEdgeSep,
		RankSep: reqRankSep,
		PortSep: 20.0,
	})
	SpreadRouteEnds(cnodes, cedges, func(i int) (float64, float64) { return views[i].w, views[i].h }, reqEndMargin, reqEndStep)

	title := TitleLabel(model.Title, ctx.Measurer, size, 4000.0)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	inner := math.Max(res.Width, title.Width)
	ox := pad + (inner-res.Width)/2.0
	oy := pad + titleHeight
	width := math.Ceil(inner + 2.0*pad)
	height := math.Ceil(res.Height + titleHeight + 2.0*pad)

	var nodesOut strings.Builder
	for i := range views {
		v := &views[i]
		w, h := v.w, v.h
		color := InkFill(v.style.Shape, v.style.Text, ctx.Theme, "")
		muted := color
		if muted == "" {
			muted = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
		}
		left, top := -w/2.0, -h/2.0
		var body strings.Builder
		body.WriteString(fmt.Sprintf(`<rect %s fill="%s" stroke="%s"%s/>`,
			RectBox(left, top, w, h), ctx.Theme.Surface(), ctx.Theme.Border(), ctx.Theme.Rounded(v.style.Shape)))
		body.WriteString(LabelSVG(&v.kind, 0, top+reqPadY+v.kind.Height/2.0,
			fmt.Sprintf(` class="pele-stereotype" font-size="%s"%s%s`, Num(v.kind.Size), muted, v.style.Text), ctx.Theme, nil))
		body.WriteString(LabelSVG(&v.name, 0, top+reqPadY+v.kind.Height+v.name.Height/2.0,
			fmt.Sprintf(` class="pele-label" font-size="%s" font-weight="%s"%s%s`, Num(v.name.Size), ctx.Theme.HeadingWeight(), color, v.style.Text), ctx.Theme, nil))
		if len(v.rows) > 0 {
			divider := top + v.headHeight
			body.WriteString(fmt.Sprintf(`<path class="pele-divider" d="M%s,%sH%s" stroke="%s"%s/>`,
				Num(left), Num(divider), Num(-left), ctx.Theme.Border(), v.style.Line))
			y := divider + reqPadY
			var rowsSVG strings.Builder
			for ri := range v.rows {
				row := &v.rows[ri]
				rowsSVG.WriteString(reqStartText(&row.key, left+reqPadX, y, fmt.Sprintf(` class="pele-field"%s%s`, muted, v.style.Text), ctx.Theme))
				rowsSVG.WriteString(reqStartText(&row.value, left+reqPadX+v.keyWidth+reqColGap, y, fmt.Sprintf(` class="pele-value"%s%s`, color, v.style.Text), ctx.Theme))
				y += row.height + reqRowGap
			}
			body.WriteString(fmt.Sprintf(`<g class="pele-fields" font-size="%s">%s</g>`, Num(v.rows[0].key.Size), rowsSVG.String()))
		}
		kindCls := "pele-element"
		if v.isReq {
			kindCls = "pele-requirement"
		}
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node %s%s" data-id="%s" %s>%s</g>`,
			kindCls, StripDefaultClasses(v.cssClasses), EscText(v.id), TranslateAttr(cnodes[i].X+ox, cnodes[i].Y+oy), body.String()))
	}

	var edgesOut, labelsOut strings.Builder
	loopSeen := make(map[int]int)
	for i := range cedges {
		ce := &cedges[i]
		edge := &drawn[i]
		lbl := &edgeLabels[i]
		startTrim := 0.0
		if edge.contains {
			startTrim = 2.0 * reqContainsRadius
		}
		labelX := ce.LabelX + ox
		labelY := ce.LabelY + oy
		var path EdgePath
		if ce.Src == ce.Dst {
			v := &views[ce.Src]
			cx := cnodes[ce.Src].X + ox
			cy := cnodes[ce.Src].Y + oy
			k := loopSeen[ce.Src]
			loopSeen[ce.Src] = k + 1
			half := v.h / 2.0
			if sideways {
				half = v.w / 2.0
			}
			spread := math.Min(half-4.0, 12.0+float64(k)*6.0)
			reach := reqLoop + float64(k)*8.0
			at := func(out, along float64) string {
				if sideways {
					return fmt.Sprintf("%s,%s", Num(cx+along), Num(cy+v.h/2.0+out))
				}
				return fmt.Sprintf("%s,%s", Num(cx+v.w/2.0+out), Num(cy+along))
			}
			pull := reach / 0.75
			if sideways {
				labelX = cx
				labelY = cy + v.h/2.0 + reach + 4.0 + ce.LabelH/2.0
				path = EdgePath{
					D:  fmt.Sprintf("M%sC%s %s %s", at(startTrim, -spread), at(pull, -spread), at(pull, spread), at(0, spread)),
					SX: cx - spread, SY: cy + v.h/2.0, SDX: 0, SDY: -1,
					EX: cx + spread, EY: cy + v.h/2.0, EDX: 0, EDY: -1,
				}
			} else {
				labelX = cx + v.w/2.0 + reach + 4.0 + ce.LabelW/2.0
				labelY = cy
				path = EdgePath{
					D:  fmt.Sprintf("M%sC%s %s %s", at(startTrim, -spread), at(pull, -spread), at(pull, spread), at(0, spread)),
					SX: cx + v.w/2.0, SY: cy - spread, SDX: -1, SDY: 0,
					EX: cx + v.w/2.0, EY: cy + spread, EDX: -1, EDY: 0,
				}
			}
		} else {
			route := make([]float64, len(ce.Route))
			copy(route, ce.Route)
			for k := 0; k+1 < len(route); k += 3 {
				route[k] += ox
				route[k+1] += oy
			}
			path = RoutePath(route, "", startTrim, 0, nil, nil)
		}
		relCls := "arrow"
		dash := ` stroke-dasharray="5 4"`
		mark := reqArrowMarker(path.EX, path.EY, path.EDX, path.EDY)
		if edge.contains {
			relCls = "contains"
			dash = ""
			mark = reqContainsMarker(path.SX, path.SY, path.SDX, path.SDY)
		}
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge pele-relationship-%s" data-id="%s"><path d="%s"%s/>%s</g>`,
			relCls, EscText(edge.id), path.D, dash, mark))
		labelsOut.WriteString(EdgeLabelSVG(edge.id, lbl, labelX, labelY, "", ctx.Theme, nil))
	}

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, nil))
	if edgesOut.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-edges" fill="none" stroke="%s" stroke-linecap="round">%s</g>`,
			ctx.Theme.Line(), edgesOut.String()))
	}
	if labelsOut.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-edge-labels" font-size="%s" fill="%s">%s</g>`,
			Num(small), ctx.Theme.Muted(), labelsOut.String()))
	}
	content.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))

	return ctx.FinishPlain("requirement", width, height, size, Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr}, content.String())
}
