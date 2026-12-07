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
		Type:    DiagramC4,
		Section: "c4",
		ParseFn: parseC4Model,
	})
}

type C4Named struct {
	Key   string
	Value string
}

type C4Attr struct {
	IsNamed bool
	Pos     string
	Named   C4Named
}

type C4Element struct {
	Alias        string
	Label        string
	AliasAttr    *C4Named
	LabelAttr    *C4Named
	Parent       int // -1 for root
	ElemType     string
	HasElemType  bool
	Descr        string
	HasDescr     bool
	Techn        string
	HasTechn     bool
	Sprite       string
	Tags         string
	Link         string
	BgColor      string
	FontColor    string
	BorderColor  string
	Shadowing    string
	Shape        string
	LegendText   string
	LegendSprite string
	Extra        map[string]string
}

type C4Shape struct {
	Kind string
	El   C4Element
}

type C4Boundary struct {
	NodeType string
	El       C4Element
}

type C4RelKind uint8

const (
	C4RelNormal C4RelKind = iota
	C4RelBi
	C4RelU
	C4RelD
	C4RelL
	C4RelR
	C4RelB
)

type C4Rel struct {
	RelType   C4RelKind
	From      string
	To        string
	Label     string
	FromAttr  *C4Named
	ToAttr    *C4Named
	LabelAttr *C4Named
	Techn     string
	HasTechn  bool
	Descr     string
	HasDescr  bool
	Sprite    string
	Tags      string
	Link      string
	TextColor string
	LineColor string
	OffsetX   *float64
	OffsetY   *float64
	Extra     map[string]string
}

type c4ElemRef struct {
	isBoundary bool
	idx        int
}

type c4RelKey struct {
	from, to string
}

type C4Model struct {
	C4Type        string
	Title         string
	AccTitle      string
	AccDescr      string
	Shapes        []C4Shape
	Boundaries    []C4Boundary
	Rels          []C4Rel
	ShapeInRow    int
	BoundaryInRow int
	shapeIndex    map[string]int
	boundaryIndex map[string]int
	relIndex      map[c4RelKey]int
	current       int
	stack         []int
}

func (m *C4Model) DiagramType() DiagramType { return DiagramC4 }

func (m *C4Model) Render(ctx *RenderContext) (Rendered, *PeleError) {
	if err := m.validateRels(); err != nil {
		return Rendered{}, err
	}
	return renderC4(m, ctx), nil
}

func (m *C4Model) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(m.Shapes))
	for _, s := range m.Shapes {
		lbl := s.El.Label
		if lbl == "" {
			lbl = s.El.Alias
		}
		nodes[s.El.Alias] = ModelNodeMeta{
			ID:    s.El.Alias,
			Label: lbl,
			Link:  s.El.Link,
		}
	}
	edges := make([]ModelEdgeMeta, 0, len(m.Rels))
	for _, r := range m.Rels {
		edges = append(edges, ModelEdgeMeta{
			ID:     r.From + "-" + r.To,
			FromID: r.From,
			ToID:   r.To,
			Label:  r.Label,
		})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func c4JSParseInt(raw string) (float64, bool) {
	s := strings.TrimLeftFunc(raw, IsSpace)
	if s == "" {
		return 0, false
	}
	i := 0
	neg := false
	if s[0] == '-' {
		neg = true
		i = 1
	} else if s[0] == '+' {
		i = 1
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0, false
	}
	v, err := strconv.ParseFloat(s[start:i], 64)
	if err != nil {
		return 0, false
	}
	if neg {
		v = -v
	}
	return v, true
}

func c4SetElField(el *C4Element, field, val string) {
	switch field {
	case "label":
		el.Label = val
	case "type":
		el.ElemType = val
		el.HasElemType = true
	case "descr":
		el.Descr = val
		el.HasDescr = true
	case "techn":
		el.Techn = val
		el.HasTechn = true
	case "sprite":
		el.Sprite = val
	case "tags":
		el.Tags = val
	case "link":
		el.Link = val
	case "bgColor":
		el.BgColor = val
	case "fontColor":
		el.FontColor = val
	case "borderColor":
		el.BorderColor = val
	case "shadowing":
		el.Shadowing = val
	case "shape":
		el.Shape = val
	case "legendText":
		el.LegendText = val
	case "legendSprite":
		el.LegendSprite = val
	default:
		if el.Extra == nil {
			el.Extra = make(map[string]string)
		}
		el.Extra[field] = val
	}
}

func c4PutEl(el *C4Element, field string, attrs []C4Attr, idx int) {
	if idx >= len(attrs) {
		return
	}
	a := attrs[idx]
	if a.IsNamed {
		c4SetElField(el, a.Named.Key, a.Named.Value)
	} else {
		c4SetElField(el, field, a.Pos)
	}
}

func c4TextEl(el *C4Element, field string, attrs []C4Attr, idx int) {
	if idx >= len(attrs) {
		if field == "descr" && !el.HasDescr {
			el.HasDescr = true
		} else if field == "techn" && !el.HasTechn {
			el.HasTechn = true
		}
		return
	}
	c4PutEl(el, field, attrs, idx)
}

func c4LabelEl(el *C4Element, attrs []C4Attr, idx int) {
	el.LabelAttr = nil
	if idx >= len(attrs) {
		el.Label = ""
		return
	}
	a := attrs[idx]
	if a.IsNamed {
		el.Label = ""
		cp := a.Named
		el.LabelAttr = &cp
		c4SetElField(el, a.Named.Key, a.Named.Value)
	} else {
		el.Label = a.Pos
	}
}

func c4SetRelField(rel *C4Rel, field, val string) {
	switch field {
	case "label":
		rel.Label = val
	case "descr":
		rel.Descr = val
		rel.HasDescr = true
	case "techn":
		rel.Techn = val
		rel.HasTechn = true
	case "sprite":
		rel.Sprite = val
	case "tags":
		rel.Tags = val
	case "link":
		rel.Link = val
	case "textColor":
		rel.TextColor = val
	case "lineColor":
		rel.LineColor = val
	case "offsetX":
		if v, ok := c4JSParseInt(val); ok {
			rel.OffsetX = &v
		} else {
			rel.OffsetX = nil
		}
	case "offsetY":
		if v, ok := c4JSParseInt(val); ok {
			rel.OffsetY = &v
		} else {
			rel.OffsetY = nil
		}
	default:
		if rel.Extra == nil {
			rel.Extra = make(map[string]string)
		}
		rel.Extra[field] = val
	}
}

func c4PutRel(rel *C4Rel, field string, attrs []C4Attr, idx int) {
	if idx >= len(attrs) {
		return
	}
	a := attrs[idx]
	if a.IsNamed {
		c4SetRelField(rel, a.Named.Key, a.Named.Value)
	} else {
		c4SetRelField(rel, field, a.Pos)
	}
}

func c4TextRel(rel *C4Rel, field string, attrs []C4Attr, idx int) {
	if idx >= len(attrs) {
		if field == "descr" && !rel.HasDescr {
			rel.HasDescr = true
		} else if field == "techn" && !rel.HasTechn {
			rel.HasTechn = true
		}
		return
	}
	c4PutRel(rel, field, attrs, idx)
}

func (m *C4Model) getShape(alias string) (c4ElemRef, bool) {
	if idx, ok := m.shapeIndex[alias]; ok {
		return c4ElemRef{isBoundary: false, idx: idx}, true
	}
	if idx, ok := m.boundaryIndex[alias]; ok {
		return c4ElemRef{isBoundary: true, idx: idx}, true
	}
	return c4ElemRef{}, false
}

func (m *C4Model) ensureShape(attrs []C4Attr) int {
	alias := attrs[0]
	var idx int
	if !alias.IsNamed {
		if existing, ok := m.shapeIndex[alias.Pos]; ok {
			idx = existing
		} else {
			idx = len(m.Shapes)
			m.Shapes = append(m.Shapes, C4Shape{El: C4Element{Alias: alias.Pos, Parent: -1}})
			m.shapeIndex[alias.Pos] = idx
		}
	} else {
		idx = len(m.Shapes)
		cp := alias.Named
		el := C4Element{AliasAttr: &cp, Parent: -1}
		c4SetElField(&el, cp.Key, cp.Value)
		m.Shapes = append(m.Shapes, C4Shape{El: el})
	}
	c4LabelEl(&m.Shapes[idx].El, attrs, 1)
	return idx
}

func (m *C4Model) ensureBoundary(attrs []C4Attr, fallback string, typeIdx int) int {
	alias := attrs[0]
	var idx int
	if !alias.IsNamed {
		if existing, ok := m.boundaryIndex[alias.Pos]; ok {
			idx = existing
		} else {
			idx = len(m.Boundaries)
			m.Boundaries = append(m.Boundaries, C4Boundary{El: C4Element{Alias: alias.Pos, Parent: -1}})
			m.boundaryIndex[alias.Pos] = idx
		}
	} else {
		idx = len(m.Boundaries)
		cp := alias.Named
		el := C4Element{AliasAttr: &cp, Parent: -1}
		c4SetElField(&el, cp.Key, cp.Value)
		m.Boundaries = append(m.Boundaries, C4Boundary{El: el})
	}
	c4LabelEl(&m.Boundaries[idx].El, attrs, 1)
	if typeIdx >= len(attrs) {
		m.Boundaries[idx].El.ElemType = fallback
		m.Boundaries[idx].El.HasElemType = true
	} else {
		c4PutEl(&m.Boundaries[idx].El, "type", attrs, typeIdx)
	}
	return idx
}

func (m *C4Model) finishShape(idx int, kind string, attrs []C4Attr, at int) {
	sh := &m.Shapes[idx]
	c4PutEl(&sh.El, "sprite", attrs, at)
	c4PutEl(&sh.El, "tags", attrs, at+1)
	c4PutEl(&sh.El, "link", attrs, at+2)
	sh.Kind = kind
	sh.El.Parent = m.current
}

func (m *C4Model) addPersonOrSystem(kind string, attrs []C4Attr) {
	if len(attrs) == 0 {
		return
	}
	idx := m.ensureShape(attrs)
	c4TextEl(&m.Shapes[idx].El, "descr", attrs, 2)
	m.finishShape(idx, kind, attrs, 3)
}

func (m *C4Model) addContainer(kind string, attrs []C4Attr) {
	if len(attrs) == 0 {
		return
	}
	idx := m.ensureShape(attrs)
	c4TextEl(&m.Shapes[idx].El, "techn", attrs, 2)
	c4TextEl(&m.Shapes[idx].El, "descr", attrs, 3)
	m.finishShape(idx, kind, attrs, 4)
}

func (m *C4Model) openBoundary(idx int) {
	m.Boundaries[idx].El.Parent = m.current
	m.stack = append(m.stack, m.current)
	m.current = idx
}

func (m *C4Model) addBoundary(attrs []C4Attr, fallback string) {
	if len(attrs) == 0 {
		return
	}
	idx := m.ensureBoundary(attrs, fallback, 2)
	c4PutEl(&m.Boundaries[idx].El, "tags", attrs, 3)
	c4PutEl(&m.Boundaries[idx].El, "link", attrs, 4)
	m.openBoundary(idx)
}

func (m *C4Model) addDeploymentNode(nodeType string, attrs []C4Attr) {
	if len(attrs) == 0 {
		return
	}
	idx := m.ensureBoundary(attrs, "node", 2)
	c4TextEl(&m.Boundaries[idx].El, "descr", attrs, 3)
	c4PutEl(&m.Boundaries[idx].El, "sprite", attrs, 4)
	c4PutEl(&m.Boundaries[idx].El, "tags", attrs, 5)
	c4PutEl(&m.Boundaries[idx].El, "link", attrs, 6)
	m.Boundaries[idx].NodeType = nodeType
	m.openBoundary(idx)
}

func (m *C4Model) popBoundary() {
	if len(m.stack) > 0 {
		m.current = m.stack[len(m.stack)-1]
		m.stack = m.stack[:len(m.stack)-1]
	} else {
		m.current = 0
	}
}

func (m *C4Model) addRel(relType C4RelKind, attrs []C4Attr) {
	if len(attrs) < 3 {
		return
	}
	from, to, lbl := attrs[0], attrs[1], attrs[2]
	var idx int
	if !from.IsNamed && !to.IsNamed {
		key := c4RelKey{from.Pos, to.Pos}
		if existing, ok := m.relIndex[key]; ok {
			idx = existing
		} else {
			idx = len(m.Rels)
			m.Rels = append(m.Rels, C4Rel{RelType: relType, From: from.Pos, To: to.Pos})
			m.relIndex[key] = idx
		}
	} else {
		idx = len(m.Rels)
		r := C4Rel{RelType: relType}
		if from.IsNamed {
			cp := from.Named
			r.FromAttr = &cp
		} else {
			r.From = from.Pos
		}
		if to.IsNamed {
			cp := to.Named
			r.ToAttr = &cp
		} else {
			r.To = to.Pos
		}
		m.Rels = append(m.Rels, r)
	}
	rel := &m.Rels[idx]
	rel.RelType = relType
	rel.LabelAttr = nil
	if lbl.IsNamed {
		rel.Label = ""
		cp := lbl.Named
		rel.LabelAttr = &cp
		c4SetRelField(rel, cp.Key, cp.Value)
	} else {
		rel.Label = lbl.Pos
	}
	c4TextRel(rel, "techn", attrs, 3)
	c4TextRel(rel, "descr", attrs, 4)
	c4PutRel(rel, "sprite", attrs, 5)
	c4PutRel(rel, "tags", attrs, 6)
	c4PutRel(rel, "link", attrs, 7)
}

func (m *C4Model) updateElStyle(attrs []C4Attr) {
	if len(attrs) == 0 || attrs[0].IsNamed {
		return
	}
	ref, ok := m.getShape(attrs[0].Pos)
	if !ok {
		return
	}
	var el *C4Element
	if ref.isBoundary {
		el = &m.Boundaries[ref.idx].El
	} else {
		el = &m.Shapes[ref.idx].El
	}
	c4PutEl(el, "bgColor", attrs, 1)
	c4PutEl(el, "fontColor", attrs, 2)
	c4PutEl(el, "borderColor", attrs, 3)
	c4PutEl(el, "shadowing", attrs, 4)
	c4PutEl(el, "shape", attrs, 5)
	c4PutEl(el, "sprite", attrs, 6)
	c4PutEl(el, "techn", attrs, 7)
	c4PutEl(el, "legendText", attrs, 8)
	c4PutEl(el, "legendSprite", attrs, 9)
}

func (m *C4Model) updateRelStyle(attrs []C4Attr) {
	if len(attrs) < 2 || attrs[0].IsNamed || attrs[1].IsNamed {
		return
	}
	idx, ok := m.relIndex[c4RelKey{attrs[0].Pos, attrs[1].Pos}]
	if !ok {
		return
	}
	rel := &m.Rels[idx]
	c4PutRel(rel, "textColor", attrs, 2)
	c4PutRel(rel, "lineColor", attrs, 3)
	if len(attrs) > 4 {
		if attrs[4].IsNamed {
			c4SetRelField(rel, attrs[4].Named.Key, attrs[4].Named.Value)
		} else if v, ok := c4JSParseInt(attrs[4].Pos); ok {
			rel.OffsetX = &v
		} else {
			rel.OffsetX = nil
		}
	}
	if len(attrs) > 5 {
		if attrs[5].IsNamed {
			c4SetRelField(rel, attrs[5].Named.Key, attrs[5].Named.Value)
		} else if v, ok := c4JSParseInt(attrs[5].Pos); ok {
			rel.OffsetY = &v
		} else {
			rel.OffsetY = nil
		}
	}
}

func (m *C4Model) updateLayoutConfig(attrs []C4Attr) {
	count := func(idx int) (int, bool) {
		if idx >= len(attrs) {
			return 0, false
		}
		s := attrs[idx].Pos
		if attrs[idx].IsNamed {
			s = attrs[idx].Named.Value
		}
		v, ok := c4JSParseInt(s)
		if !ok || v < 1 || math.IsInf(v, 0) || math.IsNaN(v) {
			return 0, false
		}
		if v > 1_000_000 {
			return 1_000_000, true
		}
		return int(v), true
	}
	if n, ok := count(0); ok {
		m.ShapeInRow = n
	}
	if n, ok := count(1); ok {
		m.BoundaryInRow = n
	}
}

func (m *C4Model) validateRels() *PeleError {
	kids := make([][]int, len(m.Boundaries))
	for i, b := range m.Boundaries {
		if b.El.Parent >= 0 && b.El.Parent < len(kids) {
			kids[b.El.Parent] = append(kids[b.El.Parent], i)
		}
	}
	reachable := map[int]bool{0: true}
	queue := []int{0}
	for head := 0; head < len(queue); head++ {
		for _, kid := range kids[queue[head]] {
			if !reachable[kid] {
				reachable[kid] = true
				queue = append(queue, kid)
			}
		}
	}
	isReachable := func(ref c4ElemRef) bool {
		if ref.isBoundary {
			return ref.idx != 0 && reachable[ref.idx]
		}
		p := m.Shapes[ref.idx].El.Parent
		return p >= 0 && reachable[p]
	}
	for _, rel := range m.Rels {
		var fromRef, toRef c4ElemRef
		var ok1, ok2 bool
		if rel.FromAttr == nil {
			fromRef, ok1 = m.getShape(rel.From)
		}
		if rel.ToAttr == nil {
			toRef, ok2 = m.getShape(rel.To)
		}
		if !ok1 || !ok2 || !isReachable(fromRef) || !isReachable(toRef) {
			return NewPeleError(fmt.Sprintf(`C4 rel "%s" -> "%s" references an unknown shape or boundary`, rel.From, rel.To), ErrorSemantic).WithDiagramType(DiagramC4)
		}
	}
	return nil
}

// --- C4 lexer & parser ---

type c4Tok uint8

const (
	c4End c4Tok = iota
	c4Error
	c4DirTB
	c4DirBT
	c4DirRL
	c4DirLR
	c4Title
	c4AccDescription
	c4AccTitle
	c4AccTitleValue
	c4AccDescr
	c4AccDescrValue
	c4AccDescrMulti
	c4Newline
	c4Context
	c4Container
	c4Component
	c4Dynamic
	c4Deployment
	c4Person
	c4PersonExt
	c4System
	c4SystemDb
	c4SystemQueue
	c4SystemExt
	c4SystemExtDb
	c4SystemExtQueue
	c4ContainerNode
	c4ContainerDb
	c4ContainerQueue
	c4ContainerExt
	c4ContainerExtDb
	c4ContainerExtQueue
	c4ComponentNode
	c4ComponentDb
	c4ComponentQueue
	c4ComponentExt
	c4ComponentExtDb
	c4ComponentExtQueue
	c4EnterpriseBoundary
	c4SystemBoundary
	c4Boundary
	c4ContainerBoundary
	c4Node
	c4NodeL
	c4NodeR
	c4Rel
	c4BiRel
	c4RelU
	c4RelD
	c4RelL
	c4RelR
	c4RelB
	c4RelIndex
	c4UpdateElStyle
	c4UpdateRelStyle
	c4UpdateLayoutConfig
	c4EofInStruct
	c4AttrEmpty
	c4Str
	c4StrKey
	c4StrValue
	c4LBrace
	c4RBrace
	c4Eof
)

func (t c4Tok) isHeader() bool {
	return t >= c4Context && t <= c4Deployment
}

func (t c4Tok) isOther() bool {
	return t == c4Title || t == c4AccDescription || t == c4AccTitle || t == c4AccDescr || t == c4AccDescrMulti
}

func (t c4Tok) isDiagram() bool {
	return t >= c4Person && t <= c4UpdateLayoutConfig
}

func c4KeywordToken(word string) (c4Tok, bool) {
	switch word {
	case "C4Context":
		return c4Context, true
	case "C4Container":
		return c4Container, true
	case "C4Component":
		return c4Component, true
	case "C4Dynamic":
		return c4Dynamic, true
	case "C4Deployment":
		return c4Deployment, true
	case "Person":
		return c4Person, true
	case "Person_Ext":
		return c4PersonExt, true
	case "System":
		return c4System, true
	case "SystemDb":
		return c4SystemDb, true
	case "SystemQueue":
		return c4SystemQueue, true
	case "System_Ext":
		return c4SystemExt, true
	case "SystemDb_Ext":
		return c4SystemExtDb, true
	case "SystemQueue_Ext":
		return c4SystemExtQueue, true
	case "Container":
		return c4ContainerNode, true
	case "ContainerDb":
		return c4ContainerDb, true
	case "ContainerQueue":
		return c4ContainerQueue, true
	case "Container_Ext":
		return c4ContainerExt, true
	case "ContainerDb_Ext":
		return c4ContainerExtDb, true
	case "ContainerQueue_Ext":
		return c4ContainerExtQueue, true
	case "Component":
		return c4ComponentNode, true
	case "ComponentDb":
		return c4ComponentDb, true
	case "ComponentQueue":
		return c4ComponentQueue, true
	case "Component_Ext":
		return c4ComponentExt, true
	case "ComponentDb_Ext":
		return c4ComponentExtDb, true
	case "ComponentQueue_Ext":
		return c4ComponentExtQueue, true
	case "Enterprise_Boundary":
		return c4EnterpriseBoundary, true
	case "System_Boundary":
		return c4SystemBoundary, true
	case "Boundary":
		return c4Boundary, true
	case "Container_Boundary":
		return c4ContainerBoundary, true
	case "Deployment_Node", "Node":
		return c4Node, true
	case "Node_L":
		return c4NodeL, true
	case "Node_R":
		return c4NodeR, true
	case "Rel":
		return c4Rel, true
	case "BiRel":
		return c4BiRel, true
	case "Rel_Up", "Rel_U":
		return c4RelU, true
	case "Rel_Down", "Rel_D":
		return c4RelD, true
	case "Rel_Left", "Rel_L":
		return c4RelL, true
	case "Rel_Right", "Rel_R":
		return c4RelR, true
	case "Rel_Back":
		return c4RelB, true
	case "RelIndex":
		return c4RelIndex, true
	case "UpdateElementStyle":
		return c4UpdateElStyle, true
	case "UpdateRelStyle":
		return c4UpdateRelStyle, true
	case "UpdateLayoutConfig":
		return c4UpdateLayoutConfig, true
	default:
		return 0, false
	}
}

func c4ShapeKindStr(t c4Tok) string {
	switch t {
	case c4Person:
		return "person"
	case c4PersonExt:
		return "external_person"
	case c4System:
		return "system"
	case c4SystemDb:
		return "system_db"
	case c4SystemQueue:
		return "system_queue"
	case c4SystemExt:
		return "external_system"
	case c4SystemExtDb:
		return "external_system_db"
	case c4SystemExtQueue:
		return "external_system_queue"
	case c4ContainerNode:
		return "container"
	case c4ContainerDb:
		return "container_db"
	case c4ContainerQueue:
		return "container_queue"
	case c4ContainerExt:
		return "external_container"
	case c4ContainerExtDb:
		return "external_container_db"
	case c4ContainerExtQueue:
		return "external_container_queue"
	case c4ComponentNode:
		return "component"
	case c4ComponentDb:
		return "component_db"
	case c4ComponentQueue:
		return "component_queue"
	case c4ComponentExt:
		return "external_component"
	case c4ComponentExtDb:
		return "external_component_db"
	case c4ComponentExtQueue:
		return "external_component_queue"
	default:
		return ""
	}
}

type c4LexState uint8

const (
	c4lInitial c4LexState = iota
	c4lStruct
	c4lAttribute
	c4lString
	c4lStringKV
	c4lStringKVKey
	c4lStringKVVal
	c4lAcc
	c4lAccDescrMulti
)

func c4UpTo(src string, ch byte, from int) int {
	if rel := strings.IndexByte(src[from:], ch); rel >= 0 {
		return from + rel
	}
	return len(src)
}

func c4MatchDirection(src string, p, lineEnd int) (c4Tok, int, bool) {
	dirs := [4]struct {
		code string
		tok  c4Tok
	}{
		{"TB", c4DirTB}, {"BT", c4DirBT}, {"RL", c4DirRL}, {"LR", c4DirLR},
	}
	slice := src[p:lineEnd]
	for _, d := range dirs {
		search := 0
		matchedEnd := -1
		for {
			rel := strings.Index(slice[search:], "direction")
			if rel < 0 {
				break
			}
			pos := p + search + rel
			q := SkipSpaces(src, pos+9)
			if q > pos+9 && strings.HasPrefix(src[q:], d.code) {
				matchedEnd = c4UpTo(src, '\n', q+2)
			}
			search += rel + 1
		}
		if matchedEnd >= 0 {
			return d.tok, matchedEnd, true
		}
	}
	return 0, 0, false
}

func c4MatchBareTitle(src string, p int) (int, bool) {
	if !strings.HasPrefix(src[p:], "title") {
		return 0, false
	}
	q := SkipHSpaces(src, p+5)
	if q < len(src) && src[q] != '\r' && src[q] != '\n' {
		return 0, false
	}
	return SkipSpaces(src, q), true
}

type c4Tokens struct {
	types  []c4Tok
	starts []int
	ends   []int
}

func tokenizeC4(src string) c4Tokens {
	n := len(src)
	var out c4Tokens
	state := c4lInitial
	accValue := c4AccTitleValue
	p := 0
	done := false
	dirNext := -1
	dirExhausted := false
	lineEnd := 0
	lineEndValid := false
	dirFailed := 0

	emit := func(k c4Tok, s, e int) {
		out.types = append(out.types, k)
		out.starts = append(out.starts, s)
		out.ends = append(out.ends, e)
		p = e
	}

	matchStmt := func(word string, at int) (int, bool) {
		if !strings.HasPrefix(src[at:], word) {
			return 0, false
		}
		wsPos := at + len(word)
		if wsPos >= n {
			return 0, false
		}
		r, sz := utf8.DecodeRuneInString(src[wsPos:])
		if !IsSpace(r) {
			return 0, false
		}
		from := wsPos + sz
		q := from
		for q < n && src[q] != '#' && src[q] != '\n' && src[q] != ';' {
			q++
		}
		return q, q > from
	}

	for {
		if done {
			emit(c4End, n, n)
			break
		}
		if p >= n {
			done = true
		}
		var b byte
		hasB := p < n
		if hasB {
			b = src[p]
		}

		switch state {
		case c4lInitial:
			if !hasB {
				emit(c4Eof, n, n)
				continue
			}
			if !dirExhausted && p >= dirFailed {
				if dirNext < p {
					if rel := strings.Index(src[p:], "direction"); rel >= 0 {
						dirNext = p + rel
					} else {
						dirExhausted = true
					}
				}
				if !dirExhausted && dirNext >= p {
					if !lineEndValid || lineEnd < p {
						lineEnd = FindLineEnd(src, p)
						lineEndValid = true
					}
					if dirNext < lineEnd {
						if tok, end, ok := c4MatchDirection(src, p, lineEnd); ok {
							emit(tok, p, end)
							continue
						}
						dirFailed = lineEnd
					}
				}
			}
			if b == 't' {
				if end, ok := c4MatchBareTitle(src, p); ok {
					p = end
					continue
				}
				if end, ok := matchStmt("title", p); ok {
					emit(c4Title, p, end)
					continue
				}
			}
			if b == 'a' {
				if end, ok := matchStmt("accDescription", p); ok {
					emit(c4AccDescription, p, end)
					continue
				}
				isTitle := strings.HasPrefix(src[p:], "accTitle")
				if isTitle || strings.HasPrefix(src[p:], "accDescr") {
					q := SkipSpaces(src, p+8)
					if q < n && src[q] == ':' {
						after := SkipSpaces(src, q+1)
						if isTitle {
							emit(c4AccTitle, p, after)
							accValue = c4AccTitleValue
						} else {
							emit(c4AccDescr, p, after)
							accValue = c4AccDescrValue
						}
						state = c4lAcc
						continue
					} else if q < n && src[q] == '{' && !isTitle {
						p = SkipSpaces(src, q+1)
						state = c4lAccDescrMulti
						continue
					}
				}
			}
			if b == '%' && p+1 < n && src[p+1] == '%' {
				q := c4UpTo(src, '\n', p+2)
				for q < n && (src[q] == '\n' || src[q] == '\r') {
					q++
				}
				p = q
				continue
			}
			r0, _ := utf8.DecodeRuneInString(src[p:])
			if IsSpace(r0) {
				q := p
				lastNL := -1
				for q < n {
					dr, dsz := utf8.DecodeRuneInString(src[q:])
					if !IsSpace(dr) {
						break
					}
					if dr == '\n' {
						lastNL = q
					}
					q += dsz
				}
				if lastNL >= 0 {
					emit(c4Newline, p, lastNL+1)
				} else {
					p = q
				}
				continue
			}
			if b == '{' {
				emit(c4LBrace, p, p+1)
				continue
			}
			if b == '}' {
				emit(c4RBrace, p, p+1)
				continue
			}
			if IsWord(rune(b)) {
				q := p + 1
				for q < n && IsWord(rune(src[q])) {
					q++
				}
				if q-p <= 19 {
					if k, ok := c4KeywordToken(src[p:q]); ok {
						if !k.isHeader() {
							state = c4lStruct
						}
						emit(k, p, q)
						continue
					}
				}
			}
			emit(c4Error, p, p)
			return out

		case c4lStruct:
			if !hasB {
				emit(c4EofInStruct, n, n)
			} else if b == '(' {
				q := p + 1
				for q < n && src[q] == ' ' {
					q++
				}
				if q < n && src[q] == ',' {
					emit(c4AttrEmpty, p, q+1)
				} else {
					p++
				}
				state = c4lAttribute
			} else if b == ')' {
				p++
				state = c4lInitial
			} else {
				emit(c4Error, p, p)
				return out
			}

		case c4lAttribute:
			if !hasB {
				continue
			}
			if b == ')' {
				p++
				state = c4lInitial
			} else if b == ',' {
				if p+1 < n && src[p+1] == ',' {
					emit(c4AttrEmpty, p, p+2)
				} else {
					p++
				}
			} else {
				q := p
				for q < n && src[q] == ' ' {
					q++
				}
				if q < n && src[q] == '"' {
					if q+1 < n && src[q+1] == '"' {
						emit(c4AttrEmpty, p, q+2)
					} else {
						p = q + 1
						state = c4lString
					}
				} else if q < n && src[q] == '$' {
					p = q + 1
					state = c4lStringKV
				} else {
					emit(c4Str, p, c4UpTo(src, ',', p))
				}
			}

		case c4lString:
			if hasB && b == '"' {
				p++
				state = c4lAttribute
			} else {
				emit(c4Str, p, c4UpTo(src, '"', p))
			}

		case c4lStringKV:
			emit(c4StrKey, p, c4UpTo(src, '=', p))
			state = c4lStringKVKey

		case c4lStringKVKey:
			if !hasB {
				continue
			}
			q := p + 1
			if b == '=' {
				for q < n && src[q] == ' ' {
					q++
				}
			}
			if b != '=' || q >= n || src[q] != '"' {
				emit(c4Error, p, p)
				return out
			}
			p = q + 1
			state = c4lStringKVVal

		case c4lStringKVVal:
			if !hasB {
				continue
			}
			if b == '"' {
				p++
				state = c4lAttribute
			} else {
				emit(c4StrValue, p, c4UpTo(src, '"', p))
			}

		case c4lAcc:
			emit(accValue, p, c4UpTo(src, '\n', p))
			state = c4lInitial

		case c4lAccDescrMulti:
			if hasB && b == '}' {
				p++
				state = c4lInitial
			} else {
				emit(c4AccDescrMulti, p, c4UpTo(src, '}', p))
			}
		}
	}
	return out
}

func c4StripKeywordSep(text string, prefixBytes int) string {
	if len(text) <= prefixBytes {
		return ""
	}
	rest := text[prefixBytes:]
	_, sz := utf8.DecodeRuneInString(rest)
	return rest[sz:]
}

func parseC4Model(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	db := &C4Model{
		Title: ctx.Title,
		Boundaries: []C4Boundary{{
			El: C4Element{Alias: "global", Label: "global", ElemType: "global", HasElemType: true, Parent: -1},
		}},
		ShapeInRow:    4,
		BoundaryInRow: 2,
		shapeIndex:    make(map[string]int),
		boundaryIndex: make(map[string]int),
		relIndex:      make(map[c4RelKey]int),
	}
	tokens := tokenizeC4(src)
	i := 0
	textAt := func(at int) string { return src[tokens.starts[at]:tokens.ends[at]] }
	fail := func(at int, expected string) *PeleError {
		if tokens.types[at] == c4Error {
			return SyntaxError(DiagramC4, src, tokens.starts[at], "", true, ctx.Origin)
		}
		return SyntaxError(DiagramC4, src, tokens.starts[at], fmt.Sprintf("Expecting %s", expected), false, ctx.Origin)
	}
	expect := func(k c4Tok) *PeleError {
		if tokens.types[i] != k {
			return fail(i, "expected token")
		}
		i++
		return nil
	}
	readAttrs := func() ([]C4Attr, *PeleError) {
		var attrs []C4Attr
		for {
			switch tokens.types[i] {
			case c4Str:
				attrs = append(attrs, C4Attr{Pos: strings.TrimSpace(textAt(i))})
				i++
			case c4AttrEmpty:
				attrs = append(attrs, C4Attr{})
				i++
			case c4StrKey:
				kIdx := i
				i++
				if tokens.types[i] != c4StrValue {
					return nil, fail(i, "'STR_VALUE'")
				}
				attrs = append(attrs, C4Attr{IsNamed: true, Named: C4Named{Key: strings.TrimSpace(textAt(kIdx)), Value: strings.TrimSpace(textAt(i))}})
				i++
			default:
				if len(attrs) == 0 {
					return nil, fail(i, "'STR', 'STR_KEY', 'ATTRIBUTE_EMPTY'")
				}
				return attrs, nil
			}
		}
	}

	if !tokens.types[i].isHeader() {
		return nil, fail(i, "C4 header")
	}
	i++
	if err := expect(c4Newline); err != nil {
		return nil, err
	}

	const (
		psItem = iota
		psDiagram
		psItemOrEnd
		psAfterOther
		psAfterDiagram
	)
	depth := 0
	state := psItem

	for {
		t := tokens.types[i]
		if state == psAfterOther || state == psAfterDiagram {
			if t == c4Newline {
				i++
				state = psItemOrEnd
				continue
			}
			if state == psAfterOther && t.isDiagram() {
				state = psDiagram
				continue
			}
		} else if t.isDiagram() {
			i++
			attrs, err := readAttrs()
			if err != nil {
				return nil, err
			}
			opensBoundary := false
			switch {
			case t >= c4Person && t <= c4SystemExtQueue:
				db.addPersonOrSystem(c4ShapeKindStr(t), attrs)
			case t >= c4ContainerNode && t <= c4ComponentExtQueue:
				db.addContainer(c4ShapeKindStr(t), attrs)
			case t == c4EnterpriseBoundary:
				pos := min(len(attrs), 2)
				attrs = append(attrs[:pos], append([]C4Attr{{Pos: "ENTERPRISE"}}, attrs[pos:]...)...)
				db.addBoundary(attrs, "system")
				opensBoundary = true
			case t == c4SystemBoundary:
				pos := min(len(attrs), 2)
				attrs = append(attrs[:pos], append([]C4Attr{{Pos: "SYSTEM"}}, attrs[pos:]...)...)
				db.addBoundary(attrs, "system")
				opensBoundary = true
			case t == c4Boundary:
				db.addBoundary(attrs, "system")
				opensBoundary = true
			case t == c4ContainerBoundary:
				pos := min(len(attrs), 2)
				attrs = append(attrs[:pos], append([]C4Attr{{Pos: "CONTAINER"}}, attrs[pos:]...)...)
				db.addBoundary(attrs, "container")
				opensBoundary = true
			case t == c4Node:
				db.addDeploymentNode("node", attrs)
				opensBoundary = true
			case t == c4NodeL:
				db.addDeploymentNode("nodeL", attrs)
				opensBoundary = true
			case t == c4NodeR:
				db.addDeploymentNode("nodeR", attrs)
				opensBoundary = true
			case t == c4Rel:
				db.addRel(C4RelNormal, attrs)
			case t == c4BiRel:
				db.addRel(C4RelBi, attrs)
			case t == c4RelU:
				db.addRel(C4RelU, attrs)
			case t == c4RelD:
				db.addRel(C4RelD, attrs)
			case t == c4RelL:
				db.addRel(C4RelL, attrs)
			case t == c4RelR:
				db.addRel(C4RelR, attrs)
			case t == c4RelB:
				db.addRel(C4RelB, attrs)
			case t == c4RelIndex:
				if len(attrs) > 0 {
					attrs = attrs[1:]
				}
				db.addRel(C4RelNormal, attrs)
			case t == c4UpdateElStyle:
				db.updateElStyle(attrs)
			case t == c4UpdateRelStyle:
				db.updateRelStyle(attrs)
			case t == c4UpdateLayoutConfig:
				db.updateLayoutConfig(attrs)
			}
			if opensBoundary {
				if tokens.types[i] == c4LBrace {
					i++
					if err := expect(c4Newline); err != nil {
						return nil, err
					}
				} else if tokens.types[i] == c4Newline {
					i++
					if err := expect(c4LBrace); err != nil {
						return nil, err
					}
					if tokens.types[i] == c4Newline {
						i++
					}
				} else {
					return nil, fail(i, "'NEWLINE', 'LBRACE'")
				}
				depth++
				state = psDiagram
			} else {
				state = psAfterDiagram
			}
			continue
		} else if t.isOther() && state != psDiagram {
			switch t {
			case c4Title:
				db.Title = c4StripKeywordSep(textAt(i), 5)
				i++
			case c4AccDescription:
				db.AccDescr = CollapseNewlineWS(c4StripKeywordSep(textAt(i), 14))
				i++
			case c4AccDescrMulti:
				db.AccDescr = CollapseNewlineWS(strings.TrimSpace(textAt(i)))
				i++
			case c4AccTitle:
				i++
				if tokens.types[i] != c4AccTitleValue {
					return nil, fail(i, "'acc_title_value'")
				}
				db.Title = strings.TrimSpace(textAt(i))
				i++
			case c4AccDescr:
				i++
				if tokens.types[i] != c4AccDescrValue {
					return nil, fail(i, "'acc_descr_value'")
				}
				db.AccDescr = CollapseNewlineWS(strings.TrimSpace(textAt(i)))
				i++
			}
			state = psAfterOther
			continue
		} else if state != psItemOrEnd {
			return nil, fail(i, "C4 statement")
		}

		if depth > 0 {
			if t != c4RBrace {
				return nil, fail(i, "'NEWLINE', 'RBRACE'")
			}
			i++
			db.popBoundary()
			depth--
			state = psAfterDiagram
		} else {
			if t != c4Eof {
				return nil, fail(i, "'NEWLINE', 'EOF'")
			}
			i++
			if err := expect(c4End); err != nil {
				return nil, err
			}
			db.C4Type = textAt(0)
			return db, nil
		}
	}
}

// --- C4 geometry, routing & layout ---

type c4Form uint8

const (
	c4FormRect c4Form = iota
	c4FormPerson
	c4FormCyl
	c4FormHCyl
)

func (f c4Form) str() string {
	switch f {
	case c4FormPerson:
		return "person"
	case c4FormCyl:
		return "cyl"
	case c4FormHCyl:
		return "h-cyl"
	default:
		return "rect"
	}
}

func (f c4Form) shapeKind() ShapeKind {
	switch f {
	case c4FormPerson:
		return ShapePerson
	case c4FormCyl:
		return ShapeCyl
	case c4FormHCyl:
		return ShapeHCyl
	default:
		return ShapeRect
	}
}

type c4Box struct {
	id         int
	x, y, w, h float64
	form       c4Form
}

type c4Route struct {
	sx, sy, sdx, sdy float64
	ex, ey, edx, edy float64
	x0, y0, x1, y1   float64
	nx, ny           float64
	lean, room       float64
	points           []float64
	isLoop           bool
	startTrim        float64
	endTrim          float64
	loopA            c4Box
}

const (
	c4Loop       = 28.0
	c4Lane       = 20.0
	c4LaneStep   = 7.0
	c4Corner     = 8.0
	c4Lean       = 30.0
	c4Narrow     = 88.0
	c4Wide       = 160.0
	c4LabelPad   = 8.0
	c4Head       = 26.0
	c4Near       = 6.0
	c4FrameNear  = 3.0
	c4PortStep   = 12.0
	c4ShapeW     = 216.0
	c4ShapeMinH  = 64.0
	c4PadX       = 14.0
	c4PadY       = 12.0
	c4GapX       = c4Narrow + c4LabelPad + 3.0*EdgeArrow
	c4GapY       = 88.0
	c4GroupPad   = c4Lane + 8.0
	c4GroupGap   = 48.0
	c4HeadLeft   = 16.0
	c4HeadTop    = 10.0
	c4PairShift  = 7.0
	c4NarrowGap  = 36.0
	c4Widen      = 24.0
	c4MaxOffset  = 2000.0
	c4Edge       = 8.0
	c4CareBudget = 2_000_000
)

var c4Slide = [7]float64{0.5, 0.4, 0.6, 0.3, 0.7, 0.2, 0.8}

func c4CylRY(w float64) float64   { return math.Min(12.0, math.Max(6.0, w/14.0)) }
func c4QueueRX(h float64) float64 { return math.Min(12.0, h/4.0) }

func c4HitRect(x0, y0, x1, y1, px, py, dx, dy float64) float64 {
	enter, leave := 0.0, 1.0
	if dx == 0 {
		if px < x0 || px > x1 {
			return math.Inf(1)
		}
	} else {
		a, b := (x0-px)/dx, (x1-px)/dx
		enter = math.Max(enter, math.Min(a, b))
		leave = math.Min(leave, math.Max(a, b))
	}
	if dy == 0 {
		if py < y0 || py > y1 {
			return math.Inf(1)
		}
	} else {
		a, b := (y0-py)/dy, (y1-py)/dy
		enter = math.Max(enter, math.Min(a, b))
		leave = math.Min(leave, math.Max(a, b))
	}
	if enter <= leave {
		return enter
	}
	return math.Inf(1)
}

func c4HitEllipse(cx, cy, rx, ry, px, py, dx, dy float64) float64 {
	ux, uy := dx/rx, dy/ry
	vx, vy := (px-cx)/rx, (py-cy)/ry
	a := ux*ux + uy*uy
	b := 2.0 * (ux*vx + uy*vy)
	c := vx*vx + vy*vy - 1.0
	disc := b*b - 4.0*a*c
	if a == 0 || disc < 0 {
		return math.Inf(1)
	}
	t := (-b - math.Sqrt(disc)) / (2.0 * a)
	if t >= 0 && t <= 1 {
		return t
	}
	if c <= 0 {
		return 0
	}
	return math.Inf(1)
}

func c4Hit(b c4Box, px, py, qx, qy float64) float64 {
	dx, dy := qx-px, qy-py
	switch b.form {
	case c4FormPerson:
		return math.Min(
			c4HitRect(b.x, b.y+c4Head, b.x+b.w, b.y+b.h, px, py, dx, dy),
			c4HitEllipse(b.x+b.w/2.0, b.y+14.0, 13.0, 13.0, px, py, dx, dy),
		)
	case c4FormCyl:
		ry := c4CylRY(b.w)
		return math.Min(
			c4HitRect(b.x, b.y+ry, b.x+b.w, b.y+b.h-ry, px, py, dx, dy),
			math.Min(
				c4HitEllipse(b.x+b.w/2.0, b.y+ry, b.w/2.0, ry, px, py, dx, dy),
				c4HitEllipse(b.x+b.w/2.0, b.y+b.h-ry, b.w/2.0, ry, px, py, dx, dy),
			),
		)
	case c4FormHCyl:
		rx := c4QueueRX(b.h)
		return math.Min(
			c4HitRect(b.x+rx, b.y, b.x+b.w-rx, b.y+b.h, px, py, dx, dy),
			math.Min(
				c4HitEllipse(b.x+rx, b.y+b.h/2.0, rx, b.h/2.0, px, py, dx, dy),
				c4HitEllipse(b.x+b.w-rx, b.y+b.h/2.0, rx, b.h/2.0, px, py, dx, dy),
			),
		)
	default:
		return c4HitRect(b.x, b.y, b.x+b.w, b.y+b.h, px, py, dx, dy)
	}
}

func c4Crosses(pts []float64, x0, y0, x1, y1 float64) bool {
	for i := 2; i+1 < len(pts); i += 2 {
		px, py := pts[i-2], pts[i-1]
		if c4HitRect(x0, y0, x1, y1, px, py, pts[i]-px, pts[i+1]-py) <= 1.0 {
			return true
		}
	}
	return false
}

func c4Contains(outer, inner c4Box) bool {
	return outer.x <= inner.x && outer.y <= inner.y && outer.x+outer.w >= inner.x+inner.w && outer.y+outer.h >= inner.y+inner.h
}

func c4Connect(a, b c4Box, shift float64) [4]float64 {
	ax, ay := a.x+a.w/2.0, a.y+a.h/2.0
	bx, by := b.x+b.w/2.0, b.y+b.h/2.0
	down := c4Contains(a, b)
	if down || c4Contains(b, a) {
		outer, inner := b, a
		if down {
			outer, inner = a, b
		}
		ix, iy := inner.x+inner.w/2.0, inner.y+inner.h/2.0
		left := inner.x - outer.x
		right := outer.x + outer.w - inner.x - inner.w
		top := inner.y - outer.y
		bottom := outer.y + outer.h - inner.y - inner.h
		least := math.Min(math.Min(left, right), math.Min(top, bottom))
		ox, oy := ix, outer.y
		if least == left {
			ox, oy = outer.x, iy
		} else if least == right {
			ox, oy = outer.x+outer.w, iy
		} else if least == bottom {
			oy = outer.y + outer.h
		}
		t := math.Min(c4Hit(inner, ox, oy, ix, iy), 1.0)
		mx, my := ox+(ix-ox)*t, oy+(iy-oy)*t
		if down {
			return [4]float64{ox, oy, mx, my}
		}
		return [4]float64{mx, my, ox, oy}
	}
	px, py, qx, qy := ax, ay, bx, by
	x0, x1 := math.Max(a.x, b.x), math.Min(a.x+a.w, b.x+b.w)
	y0, y1 := math.Max(a.y, b.y), math.Min(a.y+a.h, b.y+b.h)
	if x0 < x1 {
		mid := (x0 + x1) / 2.0
		px, qx = mid, mid
	} else if y0 < y1 {
		mid := (y0 + y1) / 2.0
		py, qy = mid, mid
	}
	l := math.Hypot(qx-px, qy-py)
	if l == 0 {
		l = 1.0
	}
	nx := (-(qy - py) / l) * shift
	ny := ((qx - px) / l) * shift
	ta := c4Hit(a, qx+nx, qy+ny, px+nx, py+ny)
	tb := c4Hit(b, px+nx, py+ny, qx+nx, qy+ny)
	if ta <= 1.0 && tb <= 1.0 {
		px += nx
		py += ny
		qx += nx
		qy += ny
	} else {
		px, py, qx, qy = ax, ay, bx, by
		ta = math.Min(c4Hit(a, qx, qy, px, py), 1.0)
		tb = math.Min(c4Hit(b, px, py, qx, qy), 1.0)
	}
	return [4]float64{qx + (px-qx)*ta, qy + (py-qy)*ta, px + (qx-px)*tb, py + (qy-py)*tb}
}

type c4PortEntry struct {
	side uint8
	pos  float64
}

type c4Lanes struct {
	upright  []float64
	level    []float64
	framesV  []float64
	framesH  []float64
	taken    map[int][]c4PortEntry
	squeezed int
}

func newC4Lanes() *c4Lanes {
	return &c4Lanes{taken: make(map[int][]c4PortEntry)}
}

func (l *c4Lanes) free(upright bool, at, a0, a1 float64) bool {
	lo, hi := math.Min(a0, a1), math.Max(a0, a1)
	near := func(list []float64, gap float64) bool {
		for i := 0; i+2 < len(list); i += 3 {
			if math.Abs(list[i]-at) < gap && list[i+1] < hi && list[i+2] > lo {
				return true
			}
		}
		return false
	}
	if upright {
		return !near(l.upright, c4Near) && !near(l.framesV, c4FrameNear)
	}
	return !near(l.level, c4Near) && !near(l.framesH, c4FrameNear)
}

func (l *c4Lanes) crossings(pts []float64) int {
	count := 0
	for i := 2; i+1 < len(pts); i += 2 {
		upright := pts[i] == pts[i-2]
		var at, a, b float64
		var list []float64
		if upright {
			at, a, b = pts[i], pts[i-1], pts[i+1]
			list = l.level
		} else {
			at, a, b = pts[i+1], pts[i-2], pts[i]
			list = l.upright
		}
		lo, hi := math.Min(a, b), math.Max(a, b)
		for j := 0; j+2 < len(list); j += 3 {
			if list[j] > lo && list[j] < hi && list[j+1] < at && list[j+2] > at {
				count++
			}
		}
	}
	return count
}

func (l *c4Lanes) frame(b c4Box) {
	l.framesV = append(l.framesV, b.x, b.y, b.y+b.h, b.x+b.w, b.y, b.y+b.h)
	l.framesH = append(l.framesH, b.y, b.x, b.x+b.w, b.y+b.h, b.x, b.x+b.w)
}

func (l *c4Lanes) take(pts []float64) {
	for i := 2; i+1 < len(pts); i += 2 {
		if pts[i] == pts[i-2] {
			l.upright = append(l.upright, pts[i], math.Min(pts[i-1], pts[i+1]), math.Max(pts[i-1], pts[i+1]))
		} else if pts[i+1] == pts[i-1] {
			l.level = append(l.level, pts[i+1], math.Min(pts[i-2], pts[i]), math.Max(pts[i-2], pts[i]))
		}
	}
}

func (l *c4Lanes) ports(boxID int, side uint8, want, lo, hi float64) []float64 {
	used := l.taken[boxID]
	var out []float64
	for k := 0; k < 9 && len(out) < 4; k++ {
		dir := -1.0
		if k&1 != 0 {
			dir = 1.0
		}
		at := want + dir*float64((k+1)/2)*c4PortStep
		if at < lo || at > hi {
			continue
		}
		clear := true
		for _, u := range used {
			if u.side == side && math.Abs(u.pos-at) < c4PortStep {
				clear = false
				break
			}
		}
		if clear {
			out = append(out, at)
		}
	}
	if len(out) == 0 {
		return []float64{want}
	}
	return out
}

func (l *c4Lanes) claim(boxID int, side uint8, at float64) {
	l.taken[boxID] = append(l.taken[boxID], c4PortEntry{side: side, pos: at})
}

func c4BuildPath(pts []float64, startTrim, endTrim, ox, oy float64) string {
	n := len(pts)
	if n == 4 && pts[0] != pts[2] && pts[1] != pts[3] {
		sx, sy, ex, ey := pts[0]+ox, pts[1]+oy, pts[2]+ox, pts[3]+oy
		l := math.Hypot(ex-sx, ey-sy)
		if l == 0 {
			l = 1.0
		}
		dx, dy := (ex-sx)/l, (ey-sy)/l
		return fmt.Sprintf("M%s,%sL%s,%s", Num(sx+dx*startTrim), Num(sy+dy*startTrim), Num(ex-dx*endTrim), Num(ey-dy*endTrim))
	}
	ux := SignZero(pts[2] - pts[0])
	uy := SignZero(pts[3] - pts[1])
	var d strings.Builder
	d.WriteString(fmt.Sprintf("M%s,%s", Num(pts[0]+ox+ux*startTrim), Num(pts[1]+oy+uy*startTrim)))
	for i := 2; i < n-2; i += 2 {
		x, y := pts[i]+ox, pts[i+1]+oy
		ix := SignZero(pts[i] - pts[i-2])
		iy := SignZero(pts[i+1] - pts[i-1])
		oxDir := SignZero(pts[i+2] - pts[i])
		oyDir := SignZero(pts[i+3] - pts[i+1])
		r := math.Min(c4Corner, math.Min(math.Abs(pts[i]-pts[i-2]+pts[i+1]-pts[i-1])/2.0, math.Abs(pts[i+2]-pts[i]+pts[i+3]-pts[i+1])/2.0))
		if ix != 0 {
			d.WriteByte('H')
			d.WriteString(Num(x - ix*r))
		} else {
			d.WriteByte('V')
			d.WriteString(Num(y - iy*r))
		}
		d.WriteString(fmt.Sprintf("Q%s,%s %s,%s", Num(x), Num(y), Num(x+oxDir*r), Num(y+oyDir*r)))
	}
	lx := SignZero(pts[n-2] - pts[n-4])
	ly := SignZero(pts[n-1] - pts[n-3])
	if lx != 0 {
		d.WriteByte('H')
		d.WriteString(Num(pts[n-2] + ox - lx*endTrim))
	} else {
		d.WriteByte('V')
		d.WriteString(Num(pts[n-1] + oy - ly*endTrim))
	}
	return d.String()
}

func (r *c4Route) pathString(ox, oy float64) string {
	if r.isLoop {
		a := r.loopA
		spread := math.Min(a.h/2.0-4.0, 10.0)
		l := math.Hypot(c4Loop, spread)
		x := a.x + a.w + ox
		cy := a.y + a.h/2.0 + oy
		ux, uy := c4Loop/l, spread/l
		return fmt.Sprintf("M%s,%sC%s,%s %s,%s %s,%s",
			Num(x+ux*r.startTrim), Num(cy-spread-uy*r.startTrim),
			Num(x+c4Loop), Num(cy-spread*2.0),
			Num(x+c4Loop), Num(cy+spread*2.0),
			Num(x+ux*r.endTrim), Num(cy+spread+uy*r.endTrim))
	}
	return c4BuildPath(r.points, r.startTrim, r.endTrim, ox, oy)
}

func c4ClearOf(pts []float64, others []c4Box, aID, bID int) bool {
	for _, o := range others {
		if o.id != aID && o.id != bID && c4Crosses(pts, o.x, o.y, o.x+o.w, o.y+o.h) {
			return false
		}
	}
	return true
}

func c4BentRoute(pts []float64, along int, startTrim, endTrim, nx, ny, lean, room float64) c4Route {
	n := len(pts)
	return c4Route{
		sx: pts[0], sy: pts[1],
		sdx: -SignZero(pts[2] - pts[0]), sdy: -SignZero(pts[3] - pts[1]),
		ex: pts[n-2], ey: pts[n-1],
		edx: SignZero(pts[n-2] - pts[n-4]), edy: SignZero(pts[n-1] - pts[n-3]),
		x0: pts[along], y0: pts[along+1], x1: pts[along+2], y1: pts[along+3],
		nx: nx, ny: ny, lean: lean, room: room,
		points: pts, startTrim: startTrim, endTrim: endTrim,
	}
}

func c4Across(lo, hi float64) []float64 {
	var out []float64
	mid := (lo + hi) / 2.0
	step := math.Max(c4LaneStep, (hi-lo)/4.0)
	for k := 0; k < 9; k++ {
		dir := -1.0
		if k&1 != 0 {
			dir = 1.0
		}
		at := mid + dir*float64((k+1)/2)*step
		if at >= lo+c4Near && at <= hi-c4Near {
			out = append(out, at)
		}
	}
	return out
}

func c4Elbow(a, b c4Box, others []c4Box, lanes *c4Lanes, startTrim, endTrim float64) (c4Route, bool) {
	ax, ay := a.x+a.w/2.0, a.y+a.h/2.0
	bx, by := b.x+b.w/2.0, b.y+b.h/2.0
	hasBest := false
	var bestPts []float64
	bestCost := math.Inf(1)
	bestUpright := false
	var bestSides [2]uint8

	consider := func(pts []float64, upright bool, sides [2]uint8) bool {
		if !c4ClearOf(pts, others, a.id, b.id) {
			return false
		}
		for i := 2; i+1 < len(pts); i += 2 {
			up := pts[i] == pts[i-2]
			var at, p0, p1 float64
			if up {
				at, p0, p1 = pts[i], pts[i-1], pts[i+1]
			} else {
				at, p0, p1 = pts[i+1], pts[i-2], pts[i]
			}
			if !lanes.free(up, at, p0, p1) {
				return false
			}
		}
		cost := float64(lanes.crossings(pts)) * 1e6
		for i := 2; i+1 < len(pts); i += 2 {
			cost += math.Abs(pts[i]-pts[i-2]) + math.Abs(pts[i+1]-pts[i-1])
		}
		if !hasBest || cost < bestCost {
			hasBest = true
			bestPts = pts
			bestCost = cost
			bestUpright = upright
			bestSides = sides
			return true
		}
		return false
	}

	if a.x+a.w <= b.x || b.x+b.w <= a.x {
		right := bx > ax
		down := SignZero(by - ay)
		sides := [2]uint8{0, 1}
		lo, hi := b.x+b.w, a.x
		if right {
			sides = [2]uint8{1, 0}
			lo, hi = a.x+a.w, b.x
		}
		lanesAcross := c4Across(lo, hi)
		portsA := lanes.ports(a.id, sides[0], ay+(down*a.h)/4.0, a.y+8.0, a.y+a.h-8.0)
		portsB := lanes.ports(b.id, sides[1], by-(down*b.h)/4.0, b.y+8.0, b.y+b.h-8.0)
	searchH:
		for _, y0 := range portsA {
			for _, y1 := range portsB {
				for _, lane := range lanesAcross {
					x0 := lane + (ax-lane)*math.Min(c4Hit(a, lane, y0, ax, y0), 1.0)
					x1 := lane + (bx-lane)*math.Min(c4Hit(b, lane, y1, bx, y1), 1.0)
					if consider([]float64{x0, y0, lane, y0, lane, y1, x1, y1}, true, sides) {
						break searchH
					}
				}
			}
		}
	}
	if a.y+a.h <= b.y || b.y+b.h <= a.y {
		below := by > ay
		sideways := SignZero(bx - ax)
		sides := [2]uint8{2, 3}
		lo, hi := b.y+b.h, a.y
		if below {
			sides = [2]uint8{3, 2}
			lo, hi = a.y+a.h, b.y
		}
		lanesAcross := c4Across(lo, hi)
		portsA := lanes.ports(a.id, sides[0], ax+(sideways*a.w)/4.0, a.x+8.0, a.x+a.w-8.0)
		portsB := lanes.ports(b.id, sides[1], bx-(sideways*b.w)/4.0, b.x+8.0, b.x+b.w-8.0)
	searchV:
		for _, x0 := range portsA {
			for _, x1 := range portsB {
				for _, lane := range lanesAcross {
					y0 := lane + (ay-lane)*math.Min(c4Hit(a, x0, lane, x0, ay), 1.0)
					y1 := lane + (by-lane)*math.Min(c4Hit(b, x1, lane, x1, by), 1.0)
					if consider([]float64{x0, y0, x0, lane, x1, lane, x1, y1}, false, sides) {
						break searchV
					}
				}
			}
		}
	}

	if !hasBest {
		return c4Route{}, false
	}
	lanes.take(bestPts)
	if bestUpright {
		lanes.claim(a.id, bestSides[0], bestPts[1])
		lanes.claim(b.id, bestSides[1], bestPts[7])
		return c4BentRoute(bestPts, 2, startTrim, endTrim, 0, 0, 0, c4Narrow), true
	}
	lanes.claim(a.id, bestSides[0], bestPts[0])
	lanes.claim(b.id, bestSides[1], bestPts[6])
	return c4BentRoute(bestPts, 2, startTrim, endTrim, 0, 0, 0, c4Wide), true
}

func c4RouteRel(a, b c4Box, shift float64, others []c4Box, useOthers bool, lanes *c4Lanes, startTrim, endTrim float64) c4Route {
	if a.id == b.id {
		spread := math.Min(a.h/2.0-4.0, 10.0)
		l := math.Hypot(c4Loop, spread)
		x := a.x + a.w
		cy := a.y + a.h/2.0
		ux, uy := c4Loop/l, spread/l
		return c4Route{
			sx: x, sy: cy - spread, sdx: -ux, sdy: uy,
			ex: x, ey: cy + spread, edx: -ux, edy: -uy,
			x0: x + c4Loop + 4.0, y0: cy, x1: x + c4Loop + 4.0, y1: cy,
			nx: 1, ny: 0, room: 64.0,
			isLoop: true, startTrim: startTrim, endTrim: endTrim, loopA: a,
		}
	}

	pts4 := c4Connect(a, b, shift)
	sx, sy, ex, ey := pts4[0], pts4[1], pts4[2], pts4[3]
	upright := sx == ex
	blocked := false
	if useOthers && !c4Contains(a, b) && !c4Contains(b, a) {
		for _, o := range others {
			if o.id != a.id && o.id != b.id && c4HitRect(o.x, o.y, o.x+o.w, o.y+o.h, sx, sy, ex-sx, ey-sy) <= 1.0 {
				blocked = true
				break
			}
		}
	}
	if useOthers && blocked && !upright && sy != ey {
		if around, ok := c4Elbow(a, b, others, lanes, startTrim, endTrim); ok {
			return around
		}
		lanes.squeezed++
	}
	if useOthers && blocked && (upright || sy == ey) {
		laneOn := func(forward bool) float64 {
			lane := math.Inf(1)
			if forward {
				lane = math.Inf(-1)
			}
			widen := func(bx c4Box) {
				if upright {
					if forward {
						lane = math.Max(lane, bx.x+bx.w)
					} else {
						lane = math.Min(lane, bx.x)
					}
				} else {
					if forward {
						lane = math.Max(lane, bx.y+bx.h)
					} else {
						lane = math.Min(lane, bx.y)
					}
				}
			}
			widen(a)
			widen(b)
			for _, o := range others {
				if o.id != a.id && o.id != b.id && c4HitRect(o.x, o.y, o.x+o.w, o.y+o.h, sx, sy, ex-sx, ey-sy) <= 1.0 {
					widen(o)
				}
			}
			return lane
		}
		var lo, hi float64
		if upright {
			lo, hi = math.Min(a.y, b.y), math.Max(a.y+a.h, b.y+b.h)
		} else {
			lo, hi = math.Min(a.x, b.x), math.Max(a.x+a.w, b.x+b.w)
		}
		outside := func(forward bool, lane float64) bool {
			for _, o := range others {
				if o.id == a.id || o.id == b.id {
					continue
				}
				var near bool
				var st, en float64
				if upright {
					near = o.y < hi && o.y+o.h > lo
					st, en = o.x, o.x+o.w
				} else {
					near = o.x < hi && o.x+o.w > lo
					st, en = o.y, o.y+o.h
				}
				if near && ((forward && en > lane) || (!forward && st < lane)) {
					return false
				}
			}
			return true
		}
		ax, ay := a.x+a.w/2.0, a.y+a.h/2.0
		bx, by := b.x+b.w/2.0, b.y+b.h/2.0
		towards := SignZero(bx - ax)
		if upright {
			towards = SignZero(by - ay)
		}
		type way struct {
			pts  []float64
			side uint8
			p0   float64
			p1   float64
			step int
		}
		along := func(forward bool) way {
			lane := laneOn(forward)
			sign := -1.0
			if forward {
				sign = 1.0
			}
			var side uint8
			if upright {
				if forward {
					side = 1
				} else {
					side = 0
				}
			} else if forward {
				side = 3
			} else {
				side = 2
			}
			var p0, p1 float64
			if upright {
				p0 = lanes.ports(a.id, side, ay+(towards*a.h)/4.0, a.y+8.0, a.y+a.h-8.0)[0]
				p1 = lanes.ports(b.id, side, by-(towards*b.h)/4.0, b.y+8.0, b.y+b.h-8.0)[0]
			} else {
				p0 = lanes.ports(a.id, side, ax+(towards*a.w)/4.0, a.x+8.0, a.x+a.w-8.0)[0]
				p1 = lanes.ports(b.id, side, bx-(towards*b.w)/4.0, b.x+8.0, b.x+b.w-8.0)[0]
			}
			ptsAt := func(at float64) []float64 {
				if upright {
					x0 := at + (ax-at)*math.Min(c4Hit(a, at, p0, ax, p0), 1.0)
					x1 := at + (bx-at)*math.Min(c4Hit(b, at, p1, bx, p1), 1.0)
					return []float64{x0, p0, at, p0, at, p1, x1, p1}
				}
				y0 := at + (ay-at)*math.Min(c4Hit(a, p0, at, p0, ay), 1.0)
				y1 := at + (by-at)*math.Min(c4Hit(b, p1, at, p1, by), 1.0)
				return []float64{p0, y0, p0, at, p1, at, p1, y1}
			}
			pts := ptsAt(lane + sign*c4Lane)
			for k := 0; k <= 4; k++ {
				at := lane + sign*(c4Lane+float64(k)*c4LaneStep)
				tried := ptsAt(at)
				if !c4ClearOf(tried, others, a.id, b.id) {
					continue
				}
				pts = tried
				if lanes.free(upright, at, p0, p1) {
					return way{pts: pts, side: side, p0: p0, p1: p1, step: k}
				}
			}
			return way{pts: pts, side: side, p0: p0, p1: p1, step: 5}
		}

		natural := ex < sx
		if upright {
			natural = ey > sy
		}
		outF := outside(natural, laneOn(natural))
		backF := outside(!natural, laneOn(!natural))
		first := along(natural)
		var other way
		hasOther := false
		if outF == backF {
			other = along(!natural)
			hasOther = true
		}
		costOf := func(w way) int { return lanes.crossings(w.pts)*8 + w.step }
		forward := natural
		if (backF && !outF) || (hasOther && costOf(other) < costOf(first)) {
			forward = !natural
		}
		chosen := first
		if forward != natural {
			if hasOther {
				chosen = other
			} else {
				chosen = along(!natural)
			}
		}
		sign := -1.0
		if forward {
			sign = 1.0
		}
		if chosen.step > 4 {
			lanes.squeezed++
		}
		lanes.take(chosen.pts)
		lanes.claim(a.id, chosen.side, chosen.p0)
		lanes.claim(b.id, chosen.side, chosen.p1)
		if upright {
			return c4BentRoute(chosen.pts, 2, startTrim, endTrim, sign, 0, c4Lean, c4Narrow)
		}
		return c4BentRoute(chosen.pts, 2, startTrim, endTrim, 0, 0, 0, c4Wide)
	}

	l := math.Hypot(ex-sx, ey-sy)
	if l == 0 {
		l = 1.0
	}
	dx, dy := (ex-sx)/l, (ey-sy)/l
	if upright || sy == ey {
		lanes.take([]float64{sx, sy, ex, ey})
	}
	nx, ny := 0.0, 0.0
	if shift != 0 {
		nx, ny = -dy, dx
	}
	room := c4Wide
	if math.Abs(dx) > math.Abs(dy) {
		room = c4Narrow
	}
	return c4Route{
		sx: sx, sy: sy, sdx: -dx, sdy: -dy,
		ex: ex, ey: ey, edx: dx, edy: dy,
		x0: sx, y0: sy, x1: ex, y1: ey,
		nx: nx, ny: ny, room: room,
		points: []float64{sx, sy, ex, ey}, startTrim: startTrim, endTrim: endTrim,
	}
}

func c4ParseForm(word string) (c4Form, bool) {
	switch word {
	case "person":
		return c4FormPerson, true
	case "box", "rounded", "component":
		return c4FormRect, true
	case "cylinder", "database", "db":
		return c4FormCyl, true
	case "queue", "pipe":
		return c4FormHCyl, true
	default:
		return 0, false
	}
}

func c4FormOf(sh *C4Shape) c4Form {
	if sh.El.Shape != "" {
		if f, ok := c4ParseForm(strings.ToLower(sh.El.Shape)); ok {
			return f
		}
	}
	if sh.El.Sprite != "" {
		if f, ok := c4ParseForm(strings.ToLower(sh.El.Sprite)); ok {
			return f
		}
	}
	if sh.El.Tags != "" {
		for _, tag := range strings.Split(sh.El.Tags, ",") {
			if f, ok := c4ParseForm(strings.ToLower(strings.TrimSpace(tag))); ok {
				return f
			}
		}
	}
	if strings.HasSuffix(sh.Kind, "person") {
		return c4FormPerson
	}
	if strings.HasSuffix(sh.Kind, "_db") {
		return c4FormCyl
	}
	if strings.HasSuffix(sh.Kind, "_queue") {
		return c4FormHCyl
	}
	return c4FormRect
}

type c4LayoutNode struct {
	shapeIdx int
	boxRect  c4Box
	labels   [4]Label
	textH    float64
}

type c4Group struct {
	boundaryIdx int
	kids        []int
	nodes       []c4LayoutNode
	labels      []Label
	head        float64
	headW       float64
	headX       float64
	boxRect     c4Box
}

type c4LayoutResult struct {
	groups []c4Group
	order  []int
	boxes  map[c4ElemRef]c4Box
}

func c4PlaceRows(boxes []*c4Box, perRow int, gapX, gapY float64, stretch bool) (float64, float64) {
	width, y := 0.0, 0.0
	for from := 0; from < len(boxes); from += perRow {
		to := min(len(boxes), from+perRow)
		x, rowH := 0.0, 0.0
		for _, b := range boxes[from:to] {
			if b.h > rowH {
				rowH = b.h
			}
		}
		for _, b := range boxes[from:to] {
			b.x = x
			b.y = y
			if stretch {
				b.h = rowH
			}
			x += b.w + gapX
		}
		if x-gapX > width {
			width = x - gapX
		}
		y += rowH + gapY
	}
	if len(boxes) == 0 {
		return 0, 0
	}
	return width, y - gapY
}

func layoutC4(db *C4Model, measurer TextMeasurer, size, small float64, room *float64, gap float64) c4LayoutResult {
	groupPad := c4GroupPad
	labelRoom := 4000.0
	if room != nil {
		groupPad = 12.0
		labelRoom = math.Max(80.0, *room-2.0*c4HeadLeft-4.0*c4GroupPad)
	}
	shapeCount := len(db.Shapes)
	groups := make([]c4Group, len(db.Boundaries))
	for idx, b := range db.Boundaries {
		var lbls []Label
		if b.El.Parent >= 0 {
			typeTxt := ""
			if b.El.ElemType != "" {
				typeTxt = "[" + b.El.ElemType + "]"
			}
			lbls = []Label{
				LayoutLabel(b.El.Label, false, measurer, size, labelRoom, TextStyleBold, nil, nil),
				LayoutLabel(typeTxt, false, measurer, small, labelRoom, TextStyleNone, nil, nil),
				LayoutLabel(b.El.Descr, false, measurer, small, labelRoom, TextStyleNone, nil, nil),
			}
		}
		head, headW := 0.0, 0.0
		for _, l := range lbls {
			head += l.Height
			if l.Width > headW {
				headW = l.Width
			}
		}
		headVal := groupPad
		if head > 0 {
			headVal = head + c4HeadTop + 6.0 + c4Lane
		}
		groups[idx] = c4Group{
			boundaryIdx: idx,
			labels:      lbls,
			head:        headVal,
			headW:       headW,
			headX:       c4HeadLeft,
			boxRect:     c4Box{id: shapeCount + idx, form: c4FormRect},
		}
	}
	for idx, b := range db.Boundaries {
		if b.El.Parent >= 0 && b.El.Parent < len(groups) {
			groups[b.El.Parent].kids = append(groups[b.El.Parent].kids, idx)
		}
	}

	order := []int{0}
	visited := map[int]bool{0: true}
	depths := map[int]int{0: 0}
	for cur := 0; cur < len(order); cur++ {
		g := order[cur]
		d := depths[g]
		for _, kid := range groups[g].kids {
			if !visited[kid] {
				visited[kid] = true
				depths[kid] = d + 1
				order = append(order, kid)
			}
		}
	}

	for sIdx := range db.Shapes {
		sh := &db.Shapes[sIdx]
		if sh.El.Parent < 0 || sh.El.Parent >= len(groups) {
			continue
		}
		nodeW := c4ShapeW
		if room != nil {
			nodeW = math.Max(100.0, math.Min(c4ShapeW, *room-2.0*float64(depths[sh.El.Parent])*groupPad-32.0))
		}
		form := c4FormOf(sh)
		capW, capH := 0.0, 0.0
		if form == c4FormHCyl {
			capW = 36.0
		}
		switch form {
		case c4FormPerson:
			capH = c4Head
		case c4FormCyl:
			capH = 24.0
		}
		inner := nodeW - 2.0*c4PadX - capW
		kindTxt := "«" + strings.ReplaceAll(sh.Kind, "_", " ") + "»"
		technTxt := ""
		if sh.El.Techn != "" {
			technTxt = "[" + sh.El.Techn + "]"
		}
		lbls := [4]Label{
			LayoutLabel(kindTxt, false, measurer, small-1.0, inner, TextStyleNone, nil, nil),
			LayoutLabel(sh.El.Label, false, measurer, size, inner, TextStyleBold, nil, nil),
			LayoutLabel(technTxt, false, measurer, small, inner, TextStyleNone, nil, nil),
			LayoutLabel(sh.El.Descr, false, measurer, small, inner, TextStyleNone, nil, nil),
		}
		tw, textH := 0.0, 0.0
		if lbls[3].Height > 0 {
			textH = 4.0
		}
		for _, l := range lbls {
			if l.Width > tw {
				tw = l.Width
			}
			textH += l.Height
		}
		groups[sh.El.Parent].nodes = append(groups[sh.El.Parent].nodes, c4LayoutNode{
			shapeIdx: sIdx,
			boxRect: c4Box{
				id:   sIdx,
				w:    math.Max(nodeW, tw+2.0*c4PadX+capW),
				h:    math.Max(c4ShapeMinH, textH+2.0*c4PadY+capH),
				form: form,
			},
			labels: lbls,
			textH:  textH,
		})
	}

	perRow := max(db.ShapeInRow, 1)
	groupsPerRow := max(db.BoundaryInRow, 1)
	kidsTop := make(map[int]float64, len(order))

	for oi := len(order) - 1; oi >= 0; oi-- {
		gIdx := order[oi]
		gapX := c4GapX
		if room != nil {
			gapX = gap
		}
		nodeCount := perRow
		if room != nil {
			widest := 1.0
			for _, nd := range groups[gIdx].nodes {
				if nd.boxRect.w > widest {
					widest = nd.boxRect.w
				}
			}
			fit := int(math.Floor((*room + gapX - 2.0*groupPad) / (widest + gapX)))
			nodeCount = max(min(fit, perRow), 1)
		}
		nodeRefs := make([]*c4Box, len(groups[gIdx].nodes))
		for k := range groups[gIdx].nodes {
			nodeRefs[k] = &groups[gIdx].nodes[k].boxRect
		}
		gridW, gridH := c4PlaceRows(nodeRefs, nodeCount, gapX, c4GapY, true)

		kidCount := groupsPerRow
		if room != nil {
			widest := 1.0
			for _, k := range groups[gIdx].kids {
				if groups[k].boxRect.w > widest {
					widest = groups[k].boxRect.w
				}
			}
			fit := int(math.Floor((*room + c4GroupGap - 2.0*groupPad) / (widest + c4GroupGap)))
			kidCount = max(min(fit, groupsPerRow), 1)
		}
		kidRefs := make([]*c4Box, len(groups[gIdx].kids))
		for i, k := range groups[gIdx].kids {
			kidRefs[i] = &groups[k].boxRect
		}
		kidsW, kidsH := c4PlaceRows(kidRefs, kidCount, c4GroupGap, c4GroupGap, false)

		between := 0.0
		if gridH > 0 && kidsH > 0 {
			between = c4GroupGap
		}
		frame := groupPad
		if gIdx == 0 {
			frame = 0
		}
		kidsTop[gIdx] = gridH + between
		headTerm := 0.0
		if frame != 0 {
			headTerm = groups[gIdx].head
		}
		groups[gIdx].boxRect.w = math.Max(math.Max(gridW, kidsW), groups[gIdx].headW+2.0*c4HeadLeft-2.0*frame) + 2.0*frame
		groups[gIdx].boxRect.h = headTerm + gridH + between + kidsH + frame
	}

	boxes := make(map[c4ElemRef]c4Box)
	for _, gIdx := range order {
		gx, gy := groups[gIdx].boxRect.x, groups[gIdx].boxRect.y
		left, top := gx, gy
		if gIdx != 0 {
			left += groupPad
			top += groups[gIdx].head
		}
		for i := range groups[gIdx].nodes {
			nd := &groups[gIdx].nodes[i]
			nd.boxRect.x += left
			nd.boxRect.y += top
			boxes[c4ElemRef{isBoundary: false, idx: nd.shapeIdx}] = nd.boxRect
		}
		kt := kidsTop[gIdx]
		for _, k := range groups[gIdx].kids {
			groups[k].boxRect.x += left
			groups[k].boxRect.y += top + kt
		}
		if gIdx != 0 {
			boxes[c4ElemRef{isBoundary: true, idx: gIdx}] = groups[gIdx].boxRect
		}
	}
	return c4LayoutResult{groups: groups, order: order, boxes: boxes}
}

// --- C4 renderer ---

func c4UserStyle(fill, stroke, color string) ResolvedStyle {
	var decls []string
	if fill != "" {
		decls = append(decls, "fill:"+fill)
	}
	if stroke != "" {
		decls = append(decls, "stroke:"+stroke)
	}
	if color != "" {
		decls = append(decls, "color:"+color)
	}
	return ResolveStyle(decls)
}

func c4WrapLink(body, url, id string, links *[]LinkInfo, options *RenderOptions) string {
	if url == "" {
		return body
	}
	restored := url
	if strings.Contains(url, "¶ß") {
		restored = strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(url, "ﬂ°°", "#"), "ﬂ°", "#"), "¶ß", ";")
	}
	clean := SanitizeURL(restored)
	return Linked(body, clean, id, links, options, "")
}

func renderC4(db *C4Model, ctx *RenderContext) Rendered {
	return Tighten(ctx.Options, func(tight bool) Rendered {
		if !tight {
			r, _ := drawC4(db, ctx, false, c4NarrowGap)
			return r
		}
		best, squeezed := drawC4(db, ctx, true, c4NarrowGap)
		for gap := c4NarrowGap + c4Widen; squeezed > 0 && gap <= c4NarrowGap+3.0*c4Widen; gap += c4Widen {
			wider, left := drawC4(db, ctx, true, gap)
			if left < squeezed {
				best = wider
				squeezed = left
			}
		}
		return best
	})
}

func drawC4(db *C4Model, ctx *RenderContext, tight bool, gap float64) (Rendered, int) {
	size := 16.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	small := math.Round(size * 0.8125)
	pad := 8.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	var links []LinkInfo
	var room *float64
	if tight {
		mw := 320.0
		if ctx.Options != nil && ctx.Options.MaxWidth != nil {
			mw = *ctx.Options.MaxWidth
		}
		r := math.Max(80.0, mw-2.0*pad)
		room = &r
	}
	lay := layoutC4(db, ctx.Measurer, size, small, room, gap)

	rootRect := lay.groups[0].boxRect
	minX, minY, maxX, maxY := 0.0, 0.0, rootRect.w, rootRect.h
	grow := func(x0, y0, x1, y1 float64) {
		minX = math.Min(minX, x0)
		minY = math.Min(minY, y0)
		maxX = math.Max(maxX, x1)
		maxY = math.Max(maxY, y1)
	}

	type relEnd struct {
		relIdx int
		a, b   c4Box
	}
	var ends []relEnd
	pairs := make(map[int]map[int]bool)
	for idx, rel := range db.Rels {
		if rel.FromAttr != nil || rel.ToAttr != nil {
			continue
		}
		fr, ok1 := db.getShape(rel.From)
		tr, ok2 := db.getShape(rel.To)
		if !ok1 || !ok2 {
			continue
		}
		a, okA := lay.boxes[fr]
		b, okB := lay.boxes[tr]
		if !okA || !okB {
			continue
		}
		ends = append(ends, relEnd{relIdx: idx, a: a, b: b})
		if pairs[a.id] == nil {
			pairs[a.id] = make(map[int]bool)
		}
		pairs[a.id][b.id] = true
	}

	var nodes []c4Box
	var taken [][4]float64
	for _, gIdx := range lay.order {
		for _, nd := range lay.groups[gIdx].nodes {
			b := nd.boxRect
			nodes = append(nodes, b)
			taken = append(taken, [4]float64{b.x + c4Edge, b.y + c4Edge, b.x + b.w - c4Edge, b.y + b.h - c4Edge})
		}
	}
	careful := len(db.Rels)*(len(nodes)+len(lay.order)+3*len(db.Rels)) <= c4CareBudget
	covered := func(x0, y0, x1, y1 float64) float64 {
		area := 0.0
		for _, t := range taken {
			w := math.Min(x1, t[2]) - math.Max(x0, t[0])
			if w <= 0 {
				continue
			}
			h := math.Min(y1, t[3]) - math.Max(y0, t[1])
			if h > 0 {
				area += w * h
			}
		}
		return area
	}
	clampOffset := func(v *float64) float64 {
		if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || *v == 0 {
			return 0
		}
		return math.Max(-c4MaxOffset, math.Min(c4MaxOffset, *v))
	}

	trim := MarkerTrim("arrow_point")
	lanes := newC4Lanes()
	for _, gIdx := range lay.order {
		if gIdx != 0 {
			lanes.frame(lay.groups[gIdx].boxRect)
		}
	}

	type routedC4 struct {
		relIdx     int
		r          c4Route
		startArrow bool
		endArrow   bool
		style      ResolvedStyle
	}
	routes := make([]routedC4, 0, len(ends))
	for _, e := range ends {
		rel := &db.Rels[e.relIdx]
		st := c4UserStyle("", rel.LineColor, "")
		startArrow := rel.RelType == C4RelBi || rel.RelType == C4RelB
		endArrow := rel.RelType != C4RelB
		reverse := e.a.id != e.b.id && pairs[e.b.id][e.a.id]
		shift := 0.0
		if reverse {
			shift = c4PairShift
		}
		sTrim, eTrim := 0.0, 0.0
		if startArrow {
			sTrim = trim
		}
		if endArrow {
			eTrim = trim
		}
		r := c4RouteRel(e.a, e.b, shift, nodes, careful, lanes, sTrim, eTrim)
		grow(math.Min(r.x0, r.x1), math.Min(r.y0, r.y1), math.Max(r.x0, r.x1), math.Max(r.y0, r.y1))
		if startArrow && careful {
			taken = append(taken, [4]float64{r.sx - EdgeArrow, r.sy - EdgeArrow, r.sx + EdgeArrow, r.sy + EdgeArrow})
		}
		if endArrow && careful {
			taken = append(taken, [4]float64{r.ex - EdgeArrow, r.ey - EdgeArrow, r.ex + EdgeArrow, r.ey + EdgeArrow})
		}
		routes = append(routes, routedC4{relIdx: e.relIdx, r: r, startArrow: startArrow, endArrow: endArrow, style: st})
	}

	for _, gIdx := range lay.order {
		if !careful || lay.groups[gIdx].headW == 0 {
			continue
		}
		b := lay.groups[gIdx].boxRect
		head := lay.groups[gIdx].head
		headW := lay.groups[gIdx].headW
		top := b.y + c4HeadTop
		bottom := b.y + head - c4Lane
		fewest := math.MaxInt
		chosen := lay.groups[gIdx].headX
		for _, x := range [3]float64{c4HeadLeft, (b.w - headW) / 2.0, b.w - c4HeadLeft - headW} {
			cnt := 0
			for i := range routes {
				if c4Crosses(routes[i].r.points, b.x+x-4.0, top, b.x+x+headW+4.0, bottom) {
					cnt++
				}
			}
			if cnt < fewest {
				fewest = cnt
				chosen = x
			}
			if cnt == 0 {
				break
			}
		}
		lay.groups[gIdx].headX = chosen
		taken = append(taken, [4]float64{b.x + chosen - 4.0, top, b.x + chosen + headW + 4.0, bottom})
	}

	type placedLabel struct {
		relIdx int
		label  Label
		techn  Label
		style  ResolvedStyle
		cx     float64
		top    float64
		lw, lh float64
	}
	isDynamic := db.C4Type == "C4Dynamic"
	var placedLabels []placedLabel
	for i := range routes {
		rt := &routes[i]
		rel := &db.Rels[rt.relIdx]
		st := c4UserStyle("", "", rel.TextColor)
		text := rel.Label
		if isDynamic {
			text = fmt.Sprintf("%d: %s", rt.relIdx+1, rel.Label)
		}
		lbl := LayoutLabel(text, false, ctx.Measurer, small, rt.r.room, TextStyleNone, nil, nil)
		technTxt := ""
		if rel.Techn != "" {
			technTxt = "[" + rel.Techn + "]"
		}
		techn := LayoutLabel(technTxt, false, ctx.Measurer, small, rt.r.room, TextStyleItalic, nil, nil)
		lw := math.Max(lbl.Width, techn.Width) + c4LabelPad
		lh := lbl.Height + techn.Height
		if lh == 0 {
			continue
		}
		beside := math.Abs(rt.r.nx)*(lw/2.0) + math.Abs(rt.r.ny)*(lh/2.0) + 2.0
		aside := beside
		if rt.r.lean != 0 {
			aside = math.Max(0, math.Min(rt.r.lean, beside-14.0))
		}
		dx := rt.r.nx * aside
		dy := rt.r.ny * aside
		if !tight {
			dx += clampOffset(rel.OffsetX)
			dy += clampOffset(rel.OffsetY)
		}
		at := 0.5
		if careful {
			least := math.Inf(1)
			moved := dx != rt.r.nx*aside || dy != rt.r.ny*aside
			passes := 1
			if moved {
				passes = 2
			}
			for pass := 0; pass < passes && least > 0; pass++ {
				px, py := dx, dy
				if pass != 0 {
					px, py = rt.r.nx*aside, rt.r.ny*aside
				}
				for _, t := range c4Slide {
					cx := rt.r.x0 + (rt.r.x1-rt.r.x0)*t + px
					cy := rt.r.y0 + (rt.r.y1-rt.r.y0)*t + py
					area := covered(cx-lw/2.0, cy-lh/2.0, cx+lw/2.0, cy+lh/2.0)
					if area < least {
						least = area
						at = t
						dx, dy = px, py
					}
					if area == 0 {
						break
					}
				}
			}
		}
		cx := rt.r.x0 + (rt.r.x1-rt.r.x0)*at + dx
		top := rt.r.y0 + (rt.r.y1-rt.r.y0)*at + dy - lh/2.0
		if careful {
			taken = append(taken, [4]float64{cx - lw/2.0, top, cx + lw/2.0, top + lh})
		}
		grow(cx-lw/2.0, top, cx+lw/2.0, top+lh)
		placedLabels = append(placedLabels, placedLabel{relIdx: rt.relIdx, label: lbl, techn: techn, style: st, cx: cx, top: top, lw: lw, lh: lh})
	}

	titleMaxW := 4000.0
	if tight {
		titleMaxW = TitleRoom(ctx.Options)
	}
	title := LayoutLabel(db.Title, false, ctx.Measurer, size, titleMaxW, TextStyleBold, nil, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	inner := math.Max(maxX-minX, title.Width)
	width := math.Ceil(inner + 2.0*pad)
	height := math.Ceil(maxY - minY + titleHeight + 2.0*pad)
	ox := pad - minX + (inner-(maxX-minX))/2.0
	oy := pad + titleHeight - minY

	var fills []Fill
	for _, gIdx := range lay.order {
		if gIdx == 0 {
			continue
		}
		g := &lay.groups[gIdx]
		sh := c4UserStyle(db.Boundaries[g.boundaryIdx].El.BgColor, "", "").Shape
		if Paints(sh) {
			b := g.boxRect
			fills = append(fills, Fill{Bounds: [4]float64{b.x + ox, b.y + oy, b.x + b.w + ox, b.y + b.h + oy}, Shape: sh})
		}
	}

	var casings, edgesOut strings.Builder
	for i := range routes {
		rt := &routes[i]
		rel := &db.Rels[rt.relIdx]
		d := rt.r.pathString(ox, oy)
		sx, sy := rt.r.sx+ox, rt.r.sy+oy
		ex, ey := rt.r.ex+ox, rt.r.ey+oy
		ep := EdgePath{D: d, SX: sx, SY: sy, SDX: rt.r.sdx, SDY: rt.r.sdy, EX: ex, EY: ey, EDX: rt.r.edx, EDY: rt.r.edy}
		startMarkType, endMarkType := "none", "none"
		if rt.startArrow {
			startMarkType = "arrow_point"
		}
		if rt.endArrow {
			endMarkType = "arrow_point"
		}
		color, strokeAttr := ResolveEdgePaint(&ep, []float64{sx, sy, ex, ey}, fills, rt.style.Line, rt.style.Stroke, startMarkType, endMarkType, false, ctx.Theme, &casings)
		id := rel.From + "-" + rel.To
		sMark, eMark := "", ""
		if rt.startArrow {
			sMark = Marker("arrow_point", sx, sy, rt.r.sdx, rt.r.sdy, color, "none")
		}
		if rt.endArrow {
			eMark = Marker("arrow_point", ex, ey, rt.r.edx, rt.r.edy, color, "none")
		}
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge" data-id="%s"%s%s><path d="%s"/>%s%s</g>`,
			EscText(id), strokeAttr, rt.style.Line, d, sMark, eMark))
	}

	var labelsOut strings.Builder
	for i := range placedLabels {
		pl := &placedLabels[i]
		rel := &db.Rels[pl.relIdx]
		id := rel.From + "-" + rel.To
		tip := ""
		if rel.Descr != "" {
			tip = fmt.Sprintf("<title>%s</title>", EscText(rel.Descr))
		}
		cx, top := pl.cx+ox, pl.top+oy
		technAttrs := fmt.Sprintf(` class="pele-c4-techn" fill="%s"%s`, ctx.Theme.Muted(), pl.style.Text)
		innerLbl := LabelSVG(&pl.label, cx, top+pl.label.Height/2.0, pl.style.Text, ctx.Theme, nil) +
			LabelSVG(&pl.techn, cx, top+pl.label.Height+pl.techn.Height/2.0, technAttrs, ctx.Theme, nil)
		labelsOut.WriteString(fmt.Sprintf(`<g class="pele-edge-label" data-id="%s">%s<rect %s rx="3" fill="%s"/>%s</g>`,
			EscText(id), tip, RectBox(cx-pl.lw/2.0, top, pl.lw, pl.lh), ctx.Theme.Bg(),
			c4WrapLink(innerLbl, rel.Link, id, &links, ctx.Options)))
	}

	var clusters, nodesOut strings.Builder
	for _, gIdx := range lay.order {
		grp := &lay.groups[gIdx]
		if gIdx != 0 {
			b := &db.Boundaries[grp.boundaryIdx]
			st := c4UserStyle(b.El.BgColor, b.El.BorderColor, b.El.FontColor)
			x := grp.boxRect.x + grp.headX + ox
			y := grp.boxRect.y + c4HeadTop + oy
			color := InkFill(st.Shape, st.Text, ctx.Theme, "") + st.Text
			muted := InkFill(st.Shape, st.Text, ctx.Theme, ctx.Theme.Muted()) + st.Text
			var txt strings.Builder
			txt.WriteString(LeftLabelSVG(&grp.labels[0], x, y, fmt.Sprintf(` class="pele-cluster-label" font-weight="%s"%s`, ctx.Theme.HeadingWeight(), color), ctx.Theme))
			y += grp.labels[0].Height
			txt.WriteString(LeftLabelSVG(&grp.labels[1], x, y, fmt.Sprintf(` class="pele-c4-type" font-size="%s"%s`, Num(small), muted), ctx.Theme))
			y += grp.labels[1].Height
			txt.WriteString(LeftLabelSVG(&grp.labels[2], x, y, fmt.Sprintf(` class="pele-c4-descr" font-size="%s"%s`, Num(small), muted), ctx.Theme))
			kindCls := "boundary"
			dash := ` stroke-dasharray="6 4"`
			if b.NodeType != "" {
				kindCls = "node"
				dash = ""
			}
			clusters.WriteString(fmt.Sprintf(`<g class="pele-cluster pele-c4-%s" data-id="%s"><rect %s fill="none" stroke="%s"%s%s/>%s</g>`,
				kindCls, EscText(b.El.Alias), RectBox(grp.boxRect.x+ox, grp.boxRect.y+oy, grp.boxRect.w, grp.boxRect.h),
				ctx.Theme.Border(), dash, ctx.Theme.Rounded(st.Shape),
				c4WrapLink(txt.String(), b.El.Link, b.El.Alias, &links, ctx.Options)))
		}
		for ni := range grp.nodes {
			nd := &grp.nodes[ni]
			sh := &db.Shapes[nd.shapeIdx]
			external := strings.HasPrefix(sh.Kind, "external")
			st := c4UserStyle(sh.El.BgColor, sh.El.BorderColor, sh.El.FontColor)
			dash := ""
			if external {
				dash = ` stroke-dasharray="4 3"`
			}
			stroke := fmt.Sprintf(` stroke="%s"%s`, ctx.Theme.Border(), dash)
			b := nd.boxRect
			dx, dy := 0.0, 0.0
			if b.form == c4FormHCyl {
				dx = -c4QueueRX(b.h) / 2.0
			}
			switch b.form {
			case c4FormPerson:
				dy = c4Head / 2.0
			case c4FormCyl:
				dy = c4CylRY(b.w) / 2.0
			}
			color := InkFill(st.Shape, st.Text, ctx.Theme, "") + st.Text
			muted := InkFill(st.Shape, st.Text, ctx.Theme, ctx.Theme.Muted()) + st.Text
			y := dy - nd.textH/2.0
			var txt strings.Builder
			txt.WriteString(LabelSVG(&nd.labels[0], dx, y+nd.labels[0].Height/2.0, fmt.Sprintf(` class="pele-c4-type" font-size="%s"%s`, Num(small-1.0), muted), ctx.Theme, nil))
			y += nd.labels[0].Height
			txt.WriteString(LabelSVG(&nd.labels[1], dx, y+nd.labels[1].Height/2.0, fmt.Sprintf(` class="pele-label" font-weight="%s"%s`, ctx.Theme.HeadingWeight(), color), ctx.Theme, nil))
			y += nd.labels[1].Height
			txt.WriteString(LabelSVG(&nd.labels[2], dx, y+nd.labels[2].Height/2.0, fmt.Sprintf(` class="pele-c4-techn" font-size="%s"%s`, Num(small), muted), ctx.Theme, nil))
			y += nd.labels[2].Height + 4.0
			txt.WriteString(LabelSVG(&nd.labels[3], dx, y+nd.labels[3].Height/2.0, fmt.Sprintf(` class="pele-c4-descr" font-size="%s"%s`, Num(small), color), ctx.Theme, nil))
			baseFill := ctx.Theme.Surface()
			if external {
				baseFill = ctx.Theme.Bg()
			}
			shapeAttrs := fmt.Sprintf(` fill="%s"%s%s`, baseFill, stroke, st.Shape)
			lineAttrs := stroke + st.Line
			innerNode := DrawShape(b.form.shapeKind(), b.w, b.h, shapeAttrs, lineAttrs, ctx.Theme) + txt.String()
			extCls := ""
			if external {
				extCls = " pele-c4-external"
			}
			nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-shape-%s pele-c4-%s%s" data-id="%s" %s>%s</g>`,
				b.form.str(), sh.Kind, extCls, EscText(sh.El.Alias),
				TranslateAttr(b.x+b.w/2.0+ox, b.y+b.h/2.0+oy),
				c4WrapLink(innerNode, sh.El.Link, sh.El.Alias, &links, ctx.Options)))
		}
	}

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, nil))
	PushGroup(&content, "pele-clusters", clusters.String())
	content.WriteString(CasingsSVG(casings.String(), ctx.Theme))
	if edgesOut.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-edges" fill="none" stroke="%s" stroke-linecap="round">%s</g>`, ctx.Theme.Line(), edgesOut.String()))
	}
	PushGroup(&content, "pele-nodes", nodesOut.String())
	if labelsOut.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-edge-labels" font-size="%s">%s</g>`, Num(small), labelsOut.String()))
	}

	return ctx.Finish("c4", width, height, size, Accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, content.String(), links), lanes.squeezed
}
