package pele

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramArchitecture,
		Section: "architecture",
		ParseFn: parseArchitectureModel,
	})
}

type ArchSide uint8

const (
	ArchSideL ArchSide = iota
	ArchSideR
	ArchSideT
	ArchSideB
)

func archSideFromStr(s string) (ArchSide, bool) {
	switch s {
	case "L":
		return ArchSideL, true
	case "R":
		return ArchSideR, true
	case "T":
		return ArchSideT, true
	case "B":
		return ArchSideB, true
	default:
		return 0, false
	}
}

type ArchAlignDir uint8

const (
	ArchAlignRow ArchAlignDir = iota
	ArchAlignColumn
)

func (d ArchAlignDir) String() string {
	if d == ArchAlignColumn {
		return "column"
	}
	return "row"
}

type ArchNodeKind uint8

const (
	ArchNodeService ArchNodeKind = iota
	ArchNodeJunction
)

type ArchNode struct {
	Kind     ArchNodeKind
	ID       string
	Icon     string
	IconText string
	Title    string
	InGroup  string
}

type ArchGroup struct {
	ID      string
	Icon    string
	Title   string
	InGroup string
}

type ArchEdge struct {
	LhsID    string
	LhsDir   ArchSide
	LhsInto  bool
	LhsGroup bool
	RhsID    string
	RhsDir   ArchSide
	RhsInto  bool
	RhsGroup bool
	Title    string
}

type ArchLayoutHint struct {
	Direction ArchAlignDir
	Members   []string
}

type ArchitectureModel struct {
	Title       string
	AccTitle    string
	AccDescr    string
	Nodes       map[string]*ArchNode
	NodeOrder   []string
	Groups      map[string]*ArchGroup
	GroupOrder  []string
	Edges       []ArchEdge
	LayoutHints []ArchLayoutHint
	registered  map[string]uint8 // 1 = node, 2 = group
}

func (m *ArchitectureModel) DiagramType() DiagramType { return DiagramArchitecture }

func (m *ArchitectureModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderArchitecture(m, ctx), nil
}

func (m *ArchitectureModel) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(m.NodeOrder))
	for _, id := range m.NodeOrder {
		n := m.Nodes[id]
		lbl := n.Title
		if lbl == "" {
			lbl = n.ID
		}
		nodes[id] = ModelNodeMeta{ID: id, Label: lbl}
	}
	edges := make([]ModelEdgeMeta, 0, len(m.Edges))
	for _, e := range m.Edges {
		edges = append(edges, ModelEdgeMeta{
			ID:     e.LhsID + "-" + e.RhsID,
			FromID: e.LhsID,
			ToID:   e.RhsID,
			Label:  e.Title,
		})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func archSemErr(msg string) *PeleError {
	return NewPeleError(msg, ErrorSemantic).WithDiagramType(DiagramArchitecture)
}

func (m *ArchitectureModel) register(kindName string, regKind uint8, id, parent string) *PeleError {
	if existing, ok := m.registered[id]; ok {
		exStr := "node"
		if existing == 2 {
			exStr = "group"
		}
		return archSemErr(fmt.Sprintf("The %s id [%s] is already in use by another %s", kindName, id, exStr))
	}
	if parent != "" {
		if id == parent {
			return archSemErr(fmt.Sprintf("The %s [%s] cannot be placed within itself", kindName, id))
		}
		pKind, ok := m.registered[parent]
		if !ok {
			return archSemErr(fmt.Sprintf("The %s [%s]'s parent does not exist. Please make sure the parent is created before this %s", kindName, id, kindName))
		}
		if pKind == 1 {
			return archSemErr(fmt.Sprintf("The %s [%s]'s parent is not a group", kindName, id))
		}
	}
	m.registered[id] = regKind
	return nil
}

func (m *ArchitectureModel) addGroup(g ArchGroup) *PeleError {
	if err := m.register("group", 2, g.ID, g.InGroup); err != nil {
		return err
	}
	cp := g
	m.Groups[g.ID] = &cp
	m.GroupOrder = append(m.GroupOrder, g.ID)
	return nil
}

func (m *ArchitectureModel) addNode(n ArchNode) *PeleError {
	kindName := "service"
	if n.Kind == ArchNodeJunction {
		kindName = "junction"
	}
	if err := m.register(kindName, 1, n.ID, n.InGroup); err != nil {
		return err
	}
	cp := n
	m.Nodes[n.ID] = &cp
	m.NodeOrder = append(m.NodeOrder, n.ID)
	return nil
}

func (m *ArchitectureModel) addEdge(e ArchEdge) *PeleError {
	ends := [2]struct {
		side    string
		id      string
		crosses bool
	}{
		{"left", e.LhsID, e.LhsGroup},
		{"right", e.RhsID, e.RhsGroup},
	}
	for _, end := range ends {
		if _, ok := m.registered[end.id]; !ok {
			return archSemErr(fmt.Sprintf("The %s-hand id [%s] does not yet exist. Please create the service/group before declaring an edge to it.", end.side, end.id))
		}
	}
	for _, end := range ends {
		if _, ok := m.Nodes[end.id]; !ok {
			return archSemErr(fmt.Sprintf("The %s-hand id [%s] is a group. Add {group} to a service inside it instead.", end.side, end.id))
		}
	}
	lhsParent := m.Nodes[e.LhsID].InGroup
	rhsParent := m.Nodes[e.RhsID].InGroup
	if lhsParent != "" && lhsParent == rhsParent {
		for _, end := range ends {
			if end.crosses {
				return archSemErr(fmt.Sprintf("The %s-hand id [%s] is modified to traverse the group boundary, but the edge does not pass through two groups.", end.side, end.id))
			}
		}
	}
	m.Edges = append(m.Edges, e)
	return nil
}

func (m *ArchitectureModel) addLayoutHint(h ArchLayoutHint) *PeleError {
	if len(h.Members) < 2 {
		return archSemErr(fmt.Sprintf("An align directive requires at least two members; got %d", len(h.Members)))
	}
	seen := make(map[string]struct{}, len(h.Members))
	for _, id := range h.Members {
		if m.registered[id] != 1 {
			return archSemErr(fmt.Sprintf("align %s references [%s], which is not a service or junction", h.Direction.String(), id))
		}
		if _, dup := seen[id]; dup {
			return archSemErr(fmt.Sprintf("align %s lists [%s] more than once", h.Direction.String(), id))
		}
		seen[id] = struct{}{}
	}
	m.LayoutHints = append(m.LayoutHints, h)
	return nil
}

// --- Architecture lexer & parser ---

type archTok uint8

const (
	atEOF archTok = iota
	atHeader
	atJunction
	atService
	atColumn
	atGroup
	atAlign
	atRow
	atDashes
	atIn
	atColon
	atDash
	atDirection
	atArrowGroup
	atInto
	atAccDescr
	atAccTitle
	atTitle
	atStringLit
	atID
	atNewline
	atIcon
	atLabel
)

func archTokName(t archTok) string {
	switch t {
	case atHeader:
		return "architecture-beta"
	case atJunction:
		return "junction"
	case atService:
		return "service"
	case atColumn:
		return "column"
	case atGroup:
		return "group"
	case atAlign:
		return "align"
	case atRow:
		return "row"
	case atDashes:
		return "--"
	case atIn:
		return "in"
	case atColon:
		return ":"
	case atDash:
		return "-"
	case atDirection:
		return "ARROW_DIRECTION"
	case atArrowGroup:
		return "ARROW_GROUP"
	case atInto:
		return "ARROW_INTO"
	case atAccDescr:
		return "ACC_DESCR"
	case atAccTitle:
		return "ACC_TITLE"
	case atTitle:
		return "TITLE"
	case atStringLit:
		return "STRING"
	case atID:
		return "ID"
	case atNewline:
		return "NEWLINE"
	case atIcon:
		return "ARCH_ICON"
	case atLabel:
		return "ARCH_TITLE"
	default:
		return "EOF"
	}
}

func archScanID(src string, at int) (int, bool) {
	if at >= len(src) || !IsWord(rune(src[at])) {
		return 0, false
	}
	p := at + 1
	lastWord := p
	for p < len(src) && (IsWord(rune(src[p])) || src[p] == '-') {
		if IsWord(rune(src[p])) {
			lastWord = p + 1
		}
		p++
	}
	return lastWord, true
}

func archScanTitleBeforeID(src string, at int) (int, bool) {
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
	r := p
	for r < len(src) && src[r] == '-' {
		r++
	}
	if r < len(src) && IsWord(rune(src[r])) {
		return 0, false
	}
	return p, true
}

func archScanIcon(src string, at int) (int, bool) {
	if at >= len(src) || src[at] != '(' {
		return 0, false
	}
	p := at + 1
	for p < len(src) && (IsWord(rune(src[p])) || src[p] == '-' || src[p] == ':') {
		p++
	}
	if p > at+1 && p < len(src) && src[p] == ')' {
		return p + 1, true
	}
	return 0, false
}

func archScanTitle(src string, at int) (int, bool) {
	if at >= len(src) || src[at] != '[' {
		return 0, false
	}
	if at+1 < len(src) && (src[at+1] == '"' || src[at+1] == '\'') {
		if strEnd, ok := ScanString(src, at+1); ok && strEnd < len(src) && src[strEnd] == ']' {
			return strEnd + 1, true
		}
	}
	p := at + 1
	for p < len(src) && src[p] != '[' && src[p] != ']' && src[p] != '\r' && src[p] != '\n' {
		p++
	}
	if p > at+1 && p < len(src) && src[p] == ']' {
		return p + 1, true
	}
	return 0, false
}

func archLabelValue(text string) string {
	res := strings.TrimSpace(text[1 : len(text)-1])
	if len(res) >= 2 && ((res[0] == '"' && res[len(res)-1] == '"') || (res[0] == '\'' && res[len(res)-1] == '\'')) {
		inner := res[1 : len(res)-1]
		inner = strings.ReplaceAll(inner, `\"`, `"`)
		inner = strings.ReplaceAll(inner, `\'`, `'`)
		res = inner
	}
	return strings.TrimSpace(res)
}

type archTokenStream struct {
	kinds  []archTok
	starts []int
	ends   []int
	src    string
}

func tokenizeArch(src string, origin *SourceMap) (archTokenStream, *PeleError) {
	ts := archTokenStream{src: src}
	push := func(k archTok, s, e int) {
		ts.kinds = append(ts.kinds, k)
		ts.starts = append(ts.starts, s)
		ts.ends = append(ts.ends, e)
	}
	words := [7]struct {
		kw  string
		tok archTok
	}{
		{"architecture-beta", atHeader},
		{"junction", atJunction},
		{"service", atService},
		{"column", atColumn},
		{"group", atGroup},
		{"align", atAlign},
		{"row", atRow},
	}

	yamlDead := false
	dirDead := false
	accUnclosed := false
	n := len(src)
	p := 0

	for p < n {
		b := src[p]
		rest := src[p:]

		matchedWord := false
		for _, w := range words {
			if strings.HasPrefix(rest, w.kw) {
				tok := w.tok
				end := p + len(w.kw)
				if idEnd, ok := archScanID(src, p); ok && idEnd > end {
					tok = atID
					end = idEnd
				}
				push(tok, p, end)
				p = end
				matchedWord = true
				break
			}
		}
		if matchedWord {
			continue
		}

		if strings.HasPrefix(rest, "--") {
			if ye, ok := gitScanYAMLBlock(src, p, &yamlDead); ok && ye > p+2 {
				p = ye
				continue
			}
			push(atDashes, p, p+2)
			p += 2
			continue
		}

		if strings.HasPrefix(rest, "in") {
			tok := atIn
			end := p + 2
			if idEnd, ok := archScanID(src, p); ok && idEnd > end {
				tok = atID
				end = idEnd
			}
			push(tok, p, end)
			p = end
			continue
		}

		if b == ':' {
			push(atColon, p, p+1)
			p++
			continue
		}

		if b == '-' {
			if ye, ok := gitScanYAMLBlock(src, p, &yamlDead); ok && ye > p+1 {
				p = ye
				continue
			}
			push(atDash, p, p+1)
			p++
			continue
		}

		if b == 'L' || b == 'R' || b == 'T' || b == 'B' {
			push(atDirection, p, p+1)
			p++
			continue
		}

		if strings.HasPrefix(rest, "{group}") {
			push(atArrowGroup, p, p+7)
			p += 7
			continue
		}

		if b == '<' || b == '>' {
			push(atInto, p, p+1)
			p++
			continue
		}

		if b == ' ' || b == '\t' || b == 'a' {
			if e, ok := gitScanAccDescr(src, p, &accUnclosed); ok {
				push(atAccDescr, p, e)
				p = e
				continue
			}
			if e, ok := gitScanAccTitle(src, p); ok {
				push(atAccTitle, p, e)
				p = e
				continue
			}
		}
		if b == ' ' || b == '\t' || b == 't' {
			if e, ok := archScanTitleBeforeID(src, p); ok {
				push(atTitle, p, e)
				p = e
				continue
			}
		}

		if b == '"' || b == '\'' {
			if e, ok := ScanString(src, p); ok {
				push(atStringLit, p, e)
				p = e
				continue
			}
		}

		if e, ok := archScanID(src, p); ok {
			push(atID, p, e)
			p = e
			continue
		}

		if e, ok := ScanNewline(src, p); ok {
			push(atNewline, p, e)
			p = e
			continue
		}

		if e, ok := ScanWhitespace(src, p); ok {
			p = e
			continue
		}
		if e, ok := gitScanYAMLBlock(src, p, &yamlDead); ok {
			p = e
			continue
		}
		if e, ok := gitScanDirective(src, p, &dirDead); ok {
			p = e
			continue
		}
		if e, ok := ScanSingleLineComment(src, p); ok {
			p = e
			continue
		}

		if e, ok := archScanIcon(src, p); ok {
			push(atIcon, p, e)
			p = e
			continue
		}

		if e, ok := archScanTitle(src, p); ok {
			push(atLabel, p, e)
			p = e
			continue
		}

		return ts, SyntaxError(DiagramArchitecture, src, p, "", true, origin)
	}
	return ts, nil
}

func parseArchitectureModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	ts, err := tokenizeArch(src, ctx.Origin)
	if err != nil {
		return nil, err
	}
	i := 0
	n := len(ts.kinds)
	kind := func() archTok {
		if i < n {
			return ts.kinds[i]
		}
		return atEOF
	}
	take := func() string {
		s := ts.src[ts.starts[i]:ts.ends[i]]
		i++
		return s
	}
	accept := func(k archTok) bool {
		if kind() == k {
			i++
			return true
		}
		return false
	}
	fail := func(expected string) *PeleError {
		off := len(src)
		got := "EOF"
		if i < n {
			off = ts.starts[i]
			got = archTokName(ts.kinds[i])
		}
		return SyntaxError(DiagramArchitecture, src, off, fmt.Sprintf("Expecting %s, got '%s'", expected, got), false, ctx.Origin)
	}
	expect := func(k archTok) (string, *PeleError) {
		if kind() != k {
			return "", fail("'" + archTokName(k) + "'")
		}
		return take(), nil
	}
	endOfLine := func() *PeleError {
		if kind() == atEOF {
			return nil
		}
		if kind() != atNewline {
			return fail("a line break or the end of input")
		}
		for kind() == atNewline {
			i++
		}
		return nil
	}

	var (
		title      string
		accTitle   string
		accDescr   string
		groups     []ArchGroup
		services   []ArchNode
		junctions  []ArchNode
		edges      []ArchEdge
		alignments []ArchLayoutHint
	)

	for kind() == atNewline {
		i++
	}
	if _, err := expect(atHeader); err != nil {
		return nil, err
	}

	for kind() != atEOF {
		switch kind() {
		case atNewline:
			i++
			continue
		case atAccDescr:
			accDescr = AccDescrValue(take())
		case atAccTitle:
			accTitle = AccTitleValue(take())
		case atTitle:
			title = TitleValue(take())
		case atGroup:
			i++
			id, err := expect(atID)
			if err != nil {
				return nil, err
			}
			icon := ""
			if kind() == atIcon {
				s := take()
				icon = s[1 : len(s)-1]
			}
			lbl := ""
			if kind() == atLabel {
				lbl = archLabelValue(take())
			}
			inGroup := ""
			if accept(atIn) {
				inGroup, err = expect(atID)
				if err != nil {
					return nil, err
				}
			}
			groups = append(groups, ArchGroup{ID: id, Icon: icon, Title: lbl, InGroup: inGroup})
		case atService:
			i++
			id, err := expect(atID)
			if err != nil {
				return nil, err
			}
			icon, iconText := "", ""
			if kind() == atStringLit {
				iconText = StringValue(take())
			} else if kind() == atIcon {
				s := take()
				icon = s[1 : len(s)-1]
			}
			lbl := ""
			if kind() == atLabel {
				lbl = archLabelValue(take())
			}
			inGroup := ""
			if accept(atIn) {
				inGroup, err = expect(atID)
				if err != nil {
					return nil, err
				}
			}
			services = append(services, ArchNode{Kind: ArchNodeService, ID: id, Icon: icon, IconText: iconText, Title: lbl, InGroup: inGroup})
		case atJunction:
			i++
			id, err := expect(atID)
			if err != nil {
				return nil, err
			}
			inGroup := ""
			if accept(atIn) {
				inGroup, err = expect(atID)
				if err != nil {
					return nil, err
				}
			}
			junctions = append(junctions, ArchNode{Kind: ArchNodeJunction, ID: id, InGroup: inGroup})
		case atID:
			lhsID := take()
			lhsGroup := accept(atArrowGroup)
			if _, err := expect(atColon); err != nil {
				return nil, err
			}
			dirStr, err := expect(atDirection)
			if err != nil {
				return nil, err
			}
			lhsDir, _ := archSideFromStr(dirStr)
			lhsInto := accept(atInto)
			edgeTitle := ""
			if !accept(atDashes) {
				if kind() != atDash {
					return nil, fail("'--' or '-'")
				}
				i++
				lblTok, err := expect(atLabel)
				if err != nil {
					return nil, err
				}
				edgeTitle = archLabelValue(lblTok)
				if _, err := expect(atDash); err != nil {
					return nil, err
				}
			}
			rhsInto := accept(atInto)
			rDirStr, err := expect(atDirection)
			if err != nil {
				return nil, err
			}
			rhsDir, _ := archSideFromStr(rDirStr)
			if _, err := expect(atColon); err != nil {
				return nil, err
			}
			rhsID, err := expect(atID)
			if err != nil {
				return nil, err
			}
			rhsGroup := accept(atArrowGroup)
			edges = append(edges, ArchEdge{
				LhsID: lhsID, LhsGroup: lhsGroup, LhsDir: lhsDir, LhsInto: lhsInto,
				Title:   edgeTitle,
				RhsInto: rhsInto, RhsDir: rhsDir, RhsID: rhsID, RhsGroup: rhsGroup,
			})
		case atAlign:
			i++
			var dir ArchAlignDir
			switch kind() {
			case atRow:
				i++
				dir = ArchAlignRow
			case atColumn:
				i++
				dir = ArchAlignColumn
			default:
				return nil, fail("'row' or 'column'")
			}
			m1, err := expect(atID)
			if err != nil {
				return nil, err
			}
			m2, err := expect(atID)
			if err != nil {
				return nil, err
			}
			members := []string{m1, m2}
			for kind() == atID {
				members = append(members, take())
			}
			alignments = append(alignments, ArchLayoutHint{Direction: dir, Members: members})
		default:
			return nil, fail("a group, a service, a junction, an edge, an alignment, a title, or a line break")
		}
		if err := endOfLine(); err != nil {
			return nil, err
		}
	}

	db := &ArchitectureModel{
		Title:      ctx.Title,
		Nodes:      make(map[string]*ArchNode),
		Groups:     make(map[string]*ArchGroup),
		registered: make(map[string]uint8),
	}
	if accDescr != "" {
		db.AccDescr = CollapseNewlineWS(accDescr)
	}
	if accTitle != "" {
		db.AccTitle = TrimAccTitle(accTitle)
	}
	if title != "" {
		db.Title = title
	}
	for _, g := range groups {
		if err := db.addGroup(g); err != nil {
			return nil, err
		}
	}
	for _, s := range services {
		if err := db.addNode(s); err != nil {
			return nil, err
		}
	}
	for _, j := range junctions {
		if err := db.addNode(j); err != nil {
			return nil, err
		}
	}
	for _, e := range edges {
		if err := db.addEdge(e); err != nil {
			return nil, err
		}
	}
	for _, a := range alignments {
		if err := db.addLayoutHint(a); err != nil {
			return nil, err
		}
	}
	return db, nil
}

// --- Architecture grid placement ---

type archGrid struct {
	col         []int
	row         []int
	groupCol    []int
	groupRow    []int
	groupCols   []int
	groupRows   []int
	groupParent []int
	groupEmpty  []bool
	nodeParent  []int
}

var (
	archGridDX = [4]int{-1, 1, 0, 0}
	archGridDY = [4]int{0, 0, -1, 1}
)

type archCellKey struct{ x, y int }
type archReachKey struct{ rx, ry, rw, rh, sx, sy int }

type archGridSolver struct {
	n         int
	parent    []int
	linkA     []int
	linkB     []int
	sideA     []int
	sideB     []int
	itemA     []int
	itemB     []int
	hintLinks [][]int
	edgeLinks [][]int
	x, y      []int
	w, h      []int
	placed    []bool
	order     []int
	cells     map[archCellKey]int
	large     []int
	reach     map[archReachKey]int
	first     int
}

const archGridSmall = 64

func (s *archGridSolver) anchor(node, item int) (int, int) {
	ax, ay := 0, 0
	cur := node
	for cur != item {
		ax += s.x[cur]
		ay += s.y[cur]
		cur = s.n + s.parent[cur]
	}
	return ax, ay
}

func (s *archGridSolver) put(item, px, py int) {
	s.x[item] = px
	s.y[item] = py
	s.placed[item] = true
	s.order = append(s.order, item)
	if s.w[item]*s.h[item] > archGridSmall {
		s.large = append(s.large, item)
		return
	}
	for cy := py; cy < py+s.h[item]; cy++ {
		for cx := px; cx < px+s.w[item]; cx++ {
			s.cells[archCellKey{cx, cy}] = item
		}
	}
}

func (s *archGridSolver) overlaps(item, rx, ry, rw, rh int) bool {
	return s.x[item] < rx+rw && rx < s.x[item]+s.w[item] && s.y[item] < ry+rh && ry < s.y[item]+s.h[item]
}

func (s *archGridSolver) collide(rx, ry, rw, rh int) (int, bool) {
	if rw*rh > archGridSmall {
		for _, item := range s.order[s.first:] {
			if s.overlaps(item, rx, ry, rw, rh) {
				return item, true
			}
		}
		return 0, false
	}
	for cy := ry; cy < ry+rh; cy++ {
		for cx := rx; cx < rx+rw; cx++ {
			if hit, ok := s.cells[archCellKey{cx, cy}]; ok {
				return hit, true
			}
		}
	}
	for _, item := range s.large {
		if s.overlaps(item, rx, ry, rw, rh) {
			return item, true
		}
	}
	return 0, false
}

func (s *archGridSolver) slide(rx, ry, rw, rh, sx, sy int) int {
	key := archReachKey{rx, ry, rw, rh, sx, sy}
	k := s.reach[key]
	for {
		hit, ok := s.collide(rx+k*sx, ry+k*sy, rw, rh)
		if !ok {
			break
		}
		if sx > 0 {
			k = s.x[hit] + s.w[hit] - rx
		} else if sx < 0 {
			k = rx + rw - s.x[hit]
		} else if sy > 0 {
			k = s.y[hit] + s.h[hit] - ry
		} else {
			k = ry + rh - s.y[hit]
		}
	}
	s.reach[key] = k
	return k
}

func (s *archGridSolver) follow(from, k int) {
	forward := s.itemA[k] == from
	to := s.itemA[k]
	if forward {
		to = s.itemB[k]
	}
	if s.placed[to] {
		return
	}
	sp, sq := s.sideB[k], s.sideA[k]
	la, lb := s.linkB[k], s.linkA[k]
	if forward {
		sp, sq = s.sideA[k], s.sideB[k]
		la, lb = s.linkA[k], s.linkB[k]
	}
	pax, pay := s.anchor(la, from)
	ax, ay := s.anchor(lb, to)
	dx, dy := archGridDX[sp], archGridDY[sp]
	shiftX, shiftY := 0, 0
	facing := archGridDX[sp]+archGridDX[sq] == 0 && archGridDY[sp]+archGridDY[sq] == 0
	if sp == sq {
		if archGridDX[sp] == 0 {
			dx = 1
		} else {
			dx = 0
		}
		dy = 1 - dx
	} else if !facing {
		shiftX = -archGridDX[sq]
		shiftY = -archGridDY[sq]
	}
	var bx, by int
	if dx != 0 {
		if dx > 0 {
			bx = s.x[from] + s.w[from]
		} else {
			bx = s.x[from] - s.w[to]
		}
		by = s.y[from] + pay + shiftY - ay
	} else {
		if dy > 0 {
			by = s.y[from] + s.h[from]
		} else {
			by = s.y[from] - s.h[to]
		}
		bx = s.x[from] + pax + shiftX - ax
	}
	if facing {
		if len(s.edgeLinks[to]) > 1 {
			var wanted []int
			for _, j := range s.edgeLinks[to] {
				toIsB := s.itemB[j] == to
				other := s.itemB[j]
				otherS, toS := s.sideB[j], s.sideA[j]
				ola, olb := s.linkB[j], s.linkA[j]
				if toIsB {
					other = s.itemA[j]
					otherS, toS = s.sideA[j], s.sideB[j]
					ola, olb = s.linkA[j], s.linkB[j]
				}
				if !s.placed[other] || otherS != sp || toS != sq {
					continue
				}
				oax, oay := s.anchor(ola, other)
				tax, tay := s.anchor(olb, to)
				if dx != 0 {
					wanted = append(wanted, s.y[other]+oay-tay)
				} else {
					wanted = append(wanted, s.x[other]+oax-tax)
				}
			}
			if len(wanted) > 1 {
				sort.Ints(wanted)
				mid := wanted[(len(wanted)-1)>>1]
				if dx != 0 {
					by = mid
				} else {
					bx = mid
				}
			}
		}
		px := 0
		if dx == 0 {
			px = 1
		}
		py := 1 - px
		forth := s.slide(bx, by, s.w[to], s.h[to], px, py)
		back := 0
		if forth != 0 {
			back = s.slide(bx, by, s.w[to], s.h[to], -px, -py)
		}
		near := -back
		if forth <= back {
			near = forth
		}
		bx += px * near
		by += py * near
	} else {
		far := s.slide(bx, by, s.w[to], s.h[to], dx, dy)
		bx += dx * far
		by += dy * far
	}
	s.put(to, bx, by)
}

func (s *archGridSolver) layoutContainer(c int, items []int, gCount int) {
	if len(items) == 0 {
		return
	}
	s.order = s.order[:0]
	var starts []int
	for _, start := range items {
		if s.placed[start] {
			continue
		}
		s.first = len(s.order)
		starts = append(starts, s.first)
		clear(s.cells)
		s.large = s.large[:0]
		clear(s.reach)
		s.put(start, 0, 0)
		hintAt := s.first
		edgeAt := s.first
		linkAt := 0
		for {
			if hintAt < len(s.order) {
				from := s.order[hintAt]
				hintAt++
				for _, k := range s.hintLinks[from] {
					s.follow(from, k)
				}
				continue
			}
			if edgeAt >= len(s.order) {
				break
			}
			cur := s.order[edgeAt]
			if linkAt >= len(s.edgeLinks[cur]) {
				edgeAt++
				linkAt = 0
				continue
			}
			k := s.edgeLinks[cur][linkAt]
			linkAt++
			s.follow(cur, k)
		}
	}
	starts = append(starts, len(s.order))

	count := len(starts) - 1
	minX := make([]int, count)
	minY := make([]int, count)
	partW := make([]int, count)
	partH := make([]int, count)
	var area int64
	widest := 0
	for p := 0; p < count; p++ {
		x0, y0 := math.MaxInt, math.MaxInt
		x1, y1 := math.MinInt, math.MinInt
		for _, item := range s.order[starts[p]:starts[p+1]] {
			if s.x[item] < x0 {
				x0 = s.x[item]
			}
			if s.y[item] < y0 {
				y0 = s.y[item]
			}
			if s.x[item]+s.w[item] > x1 {
				x1 = s.x[item] + s.w[item]
			}
			if s.y[item]+s.h[item] > y1 {
				y1 = s.y[item] + s.h[item]
			}
		}
		minX[p] = x0
		minY[p] = y0
		partW[p] = x1 - x0
		partH[p] = y1 - y0
		area += int64(partW[p]) * int64(partH[p])
		if partW[p] > widest {
			widest = partW[p]
		}
	}
	limit := max(widest, int(math.Ceil(math.Sqrt(float64(area)*2.0))))
	cx, cy, shelf, width := 0, 0, 0, 0
	for p := 0; p < count; p++ {
		if cx > 0 && cx+partW[p] > limit {
			cy += shelf
			cx = 0
			shelf = 0
		}
		for _, item := range s.order[starts[p]:starts[p+1]] {
			s.x[item] += cx - minX[p]
			s.y[item] += cy - minY[p]
		}
		cx += partW[p]
		if partH[p] > shelf {
			shelf = partH[p]
		}
		if cx > width {
			width = cx
		}
	}
	if c < gCount {
		s.w[s.n+c] = width
		s.h[s.n+c] = cy + shelf
	}
}

func archPlaceOnGrid(nodes []*ArchNode, groups []*ArchGroup, edges []ArchEdge, hints []ArchLayoutHint) archGrid {
	n := len(nodes)
	gCount := len(groups)
	root := gCount
	nodeIdx := make(map[string]int, n)
	groupIdx := make(map[string]int, gCount)
	parent := make([]int, n+gCount)
	for i := range parent {
		parent[i] = root
	}
	depth := make([]int, gCount+1)
	kids := make([][]int, gCount+1)

	for g, grp := range groups {
		groupIdx[grp.ID] = g
		if grp.InGroup != "" {
			if p, ok := groupIdx[grp.InGroup]; ok && p != g {
				parent[n+g] = p
				depth[g] = depth[p] + 1
				continue
			}
		}
		depth[g] = 1
	}
	for i, nd := range nodes {
		nodeIdx[nd.ID] = i
		if nd.InGroup != "" {
			if p, ok := groupIdx[nd.InGroup]; ok {
				parent[i] = p
			}
		}
		kids[parent[i]] = append(kids[parent[i]], i)
	}
	for g := 0; g < gCount; g++ {
		kids[parent[n+g]] = append(kids[parent[n+g]], n+g)
	}

	solver := &archGridSolver{
		n:         n,
		parent:    parent,
		hintLinks: make([][]int, n+gCount),
		edgeLinks: make([][]int, n+gCount),
		x:         make([]int, n+gCount),
		y:         make([]int, n+gCount),
		w:         make([]int, n+gCount),
		h:         make([]int, n+gCount),
		placed:    make([]bool, n+gCount),
		cells:     make(map[archCellKey]int),
		reach:     make(map[archReachKey]int),
	}
	for i := range solver.w {
		solver.w[i] = 1
		solver.h[i] = 1
	}

	addLink := func(a, b, sa, sb int, isHint bool) {
		if a == b {
			return
		}
		ia, ib := a, b
		ca, cb := parent[a], parent[b]
		for ca != cb {
			if depth[ca] >= depth[cb] {
				ia = n + ca
				ca = parent[ia]
			} else {
				ib = n + cb
				cb = parent[ib]
			}
		}
		k := len(solver.linkA)
		solver.linkA = append(solver.linkA, a)
		solver.linkB = append(solver.linkB, b)
		solver.sideA = append(solver.sideA, sa)
		solver.sideB = append(solver.sideB, sb)
		solver.itemA = append(solver.itemA, ia)
		solver.itemB = append(solver.itemB, ib)
		if isHint {
			solver.hintLinks[ia] = append(solver.hintLinks[ia], k)
			solver.hintLinks[ib] = append(solver.hintLinks[ib], k)
		} else {
			solver.edgeLinks[ia] = append(solver.edgeLinks[ia], k)
			solver.edgeLinks[ib] = append(solver.edgeLinks[ib], k)
		}
	}

	for _, hint := range hints {
		isRow := hint.Direction == ArchAlignRow
		sa, sb := 3, 2
		if isRow {
			sa, sb = 1, 0
		}
		for i := 0; i+1 < len(hint.Members); i++ {
			a, okA := nodeIdx[hint.Members[i]]
			b, okB := nodeIdx[hint.Members[i+1]]
			if okA && okB {
				addLink(a, b, sa, sb, true)
			}
		}
	}
	for _, likeSides := range [2]bool{false, true} {
		for _, e := range edges {
			if (e.LhsDir == e.RhsDir) != likeSides {
				continue
			}
			a, okA := nodeIdx[e.LhsID]
			b, okB := nodeIdx[e.RhsID]
			if okA && okB {
				addLink(a, b, int(e.LhsDir), int(e.RhsDir), false)
			}
		}
	}

	for c := gCount - 1; c >= 0; c-- {
		solver.layoutContainer(c, kids[c], gCount)
	}
	solver.layoutContainer(root, kids[root], gCount)

	g := archGrid{
		col:         make([]int, n),
		row:         make([]int, n),
		groupCol:    make([]int, gCount),
		groupRow:    make([]int, gCount),
		groupCols:   append([]int(nil), solver.w[n:]...),
		groupRows:   append([]int(nil), solver.h[n:]...),
		groupParent: make([]int, gCount),
		groupEmpty:  make([]bool, gCount),
		nodeParent:  make([]int, n),
	}
	for gi := 0; gi < gCount; gi++ {
		p := solver.parent[n+gi]
		if p == root {
			g.groupParent[gi] = -1
			g.groupCol[gi] = solver.x[n+gi]
			g.groupRow[gi] = solver.y[n+gi]
		} else {
			g.groupParent[gi] = p
			g.groupCol[gi] = solver.x[n+gi] + g.groupCol[p]
			g.groupRow[gi] = solver.y[n+gi] + g.groupRow[p]
		}
		g.groupEmpty[gi] = len(kids[gi]) == 0
	}
	for i := 0; i < n; i++ {
		p := solver.parent[i]
		if p == root {
			g.nodeParent[i] = -1
			g.col[i] = solver.x[i]
			g.row[i] = solver.y[i]
		} else {
			g.nodeParent[i] = p
			g.col[i] = solver.x[i] + g.groupCol[p]
			g.row[i] = solver.y[i] + g.groupRow[p]
		}
	}
	return g
}

// --- Architecture renderer ---

const (
	archStub     = 12.0
	archCorner   = 6.0
	archLabelGap = 4.0
	archDot      = 3.0
)

var (
	archDX = [4]float64{-1, 1, 0, 0}
	archDY = [4]float64{0, 0, -1, 1}
)

func archBuiltinIcon(name string, theme *SvgTheme) string {
	var d string
	switch name {
	case "database":
		d = "M4 6a8 3 0 1 0 16 0a8 3 0 1 0-16 0M4 6v12a8 3 0 0 0 16 0V6M4 12a8 3 0 0 0 16 0"
	case "server":
		d = "M3 4h18v7H3zM3 13h18v7H3zM7 7.5h.01M7 16.5h.01M11 7.5h6M11 16.5h6"
	case "disk":
		d = "M5 3h14v18H5zM12 6.5a4 4 0 1 0 0 8a4 4 0 1 0 0-8M12 10.5h.01M8 18h3"
	case "internet":
		d = "M3 12a9 9 0 1 0 18 0a9 9 0 1 0-18 0M3 12h18M12 3a13 13 0 0 0 0 18M12 3a13 13 0 0 1 0 18"
	case "cloud":
		d = "M7 18a4 4 0 0 1-.5-7.97A6 6 0 0 1 18 9.5a4.25 4.25 0 0 1-.5 8.5z"
	default:
		return ""
	}
	return fmt.Sprintf(`<path d="%s" stroke="%s" stroke-width="1.5"/>`, d, theme.Fg())
}

func archIconSlot(name string, x, y, side float64, theme *SvgTheme, icons IconResolver) string {
	inner := ""
	if icons != nil {
		inner = icons(name)
	}
	if inner == "" {
		inner = archBuiltinIcon(name, theme)
	}
	return fmt.Sprintf(`<svg class="pele-icon" data-icon="%s" %s viewBox="0 0 24 24" fill="none" stroke="%s" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">%s</svg>`,
		EscText(name), RectBox(x, y, side, side), theme.Fg(), inner)
}

func archRank(values []int) map[int]int {
	sort.Ints(values)
	out := make(map[int]int, len(values))
	for _, v := range values {
		if _, ok := out[v]; !ok {
			out[v] = len(out)
		}
	}
	return out
}

func archFitLabel(label *Label, maxWidth float64, maxLines int, measurer TextMeasurer) Label {
	cut := len(label.Lines) > maxLines
	if !cut && label.Width <= maxWidth {
		return *label
	}
	dots := measurer.Width("…", label.Size, TextStyleNone)
	take := min(maxLines, len(label.Lines))
	lines := make([][]Span, 0, take)
	widths := make([]float64, 0, take)
	widest := 0.0
	for i := 0; i < take; i++ {
		line := append([]Span(nil), label.Lines[i]...)
		width := label.Widths[i]
		if width > maxWidth || (cut && i == maxLines-1) {
			for {
				if len(line) == 0 {
					line = append(line, PlainSpan("…", TextStyleNone, dots))
					width = dots
					break
				}
				last := &line[len(line)-1]
				rest := width - last.Width
				if last.Icon == "" && rest+dots < maxWidth {
					chars := []rune(last.Text)
					lo, hi := 0, len(chars)
					for lo < hi {
						mid := (lo + hi + 1) >> 1
						if rest+measurer.Width(string(chars[:mid]), label.Size, last.Style)+dots <= maxWidth {
							lo = mid
						} else {
							hi = mid - 1
						}
					}
					trimmed := strings.TrimRight(string(chars[:lo]), " \t") + "…"
					w := measurer.Width(trimmed, label.Size, last.Style)
					last.Text = trimmed
					last.Width = w
					width = rest + w
					break
				}
				line = line[:len(line)-1]
				width = rest
			}
		}
		lines = append(lines, line)
		widths = append(widths, width)
		if width > widest {
			widest = width
		}
	}
	return Label{
		Lines:      lines,
		Widths:     widths,
		Width:      widest,
		Height:     float64(len(lines)) * label.LineHeight,
		Size:       label.Size,
		LineHeight: label.LineHeight,
	}
}

type archPort struct {
	x, y, dx, dy   float64
	x0, y0, x1, y1 float64
	gap            float64
	wire           bool
}

func archRoute(s, e archPort) []float64 {
	sx, sy, sdx, sdy := s.x, s.y, s.dx, s.dy
	ex, ey, edx, edy := e.x, e.y, e.dx, e.dy
	s1x, s1y := sx+sdx*archStub, sy+sdy*archStub
	e1x, e1y := ex+edx*archStub, ey+edy*archStub
	if sdx*edx+sdy*edy == 0 {
		cx, cy := sx, ey
		if sdx != 0 {
			cx, cy = ex, sy
		}
		if (cx-sx)*sdx+(cy-sy)*sdy > 0 && (cx-ex)*edx+(cy-ey)*edy > 0 {
			return []float64{sx, sy, cx, cy, ex, ey}
		}
		if sdx != 0 {
			return []float64{sx, sy, s1x, s1y, s1x, e1y, e1x, e1y, ex, ey}
		}
		return []float64{sx, sy, s1x, s1y, e1x, s1y, e1x, e1y, ex, ey}
	}
	sideways := sdx != 0
	offset := ex - sx
	if sideways {
		offset = ey - sy
	}
	if sdx == -edx && sdy == -edy {
		ahead := (ex-sx)*sdx + (ey-sy)*sdy
		if ahead > 0 {
			if math.Abs(offset) < 0.5 {
				return []float64{sx, sy, ex, ey}
			}
			if sideways {
				lo, hi := e.x1, s.x0
				if sdx > 0 {
					lo, hi = s.x1, e.x0
				}
				mx := (sx + ex) / 2.0
				if lo < hi {
					mx = (lo + hi) / 2.0
				}
				return []float64{sx, sy, mx, sy, mx, ey, ex, ey}
			}
			lo, hi := e.y1, s.y0
			if sdy > 0 {
				lo, hi = s.y1, e.y0
			}
			my := (sy + ey) / 2.0
			if lo < hi {
				my = (lo + hi) / 2.0
			}
			return []float64{sx, sy, sx, my, ex, my, ex, ey}
		}
	} else if math.Abs(offset) >= 1.0 {
		if sideways {
			x := math.Min(sx, ex) - archStub
			if sdx > 0 {
				x = math.Max(sx, ex) + archStub
			}
			return []float64{sx, sy, x, sy, x, ey, ex, ey}
		}
		y := math.Min(sy, ey) - archStub
		if sdy > 0 {
			y = math.Max(sy, ey) + archStub
		}
		return []float64{sx, sy, sx, y, ex, y, ex, ey}
	}
	if sideways {
		var lane float64
		if s.y1+archStub <= e.y0 {
			lane = (s.y1 + e.y0) / 2.0
		} else if e.y1+archStub <= s.y0 {
			lane = (e.y1 + s.y0) / 2.0
		} else {
			lane = math.Max(s.y1, e.y1) + archStub
		}
		return []float64{sx, sy, s1x, sy, s1x, lane, e1x, lane, e1x, ey, ex, ey}
	}
	var lane float64
	if s.x1+archStub <= e.x0 {
		lane = (s.x1 + e.x0) / 2.0
	} else if e.x1+archStub <= s.x0 {
		lane = (e.x1 + s.x0) / 2.0
	} else {
		lane = math.Max(s.x1, e.x1) + archStub
	}
	return []float64{sx, sy, sx, s1y, lane, s1y, lane, e1y, ex, e1y, ex, ey}
}

func archSimplify(p []float64) []float64 {
	if len(p) < 2 {
		return nil
	}
	out := []float64{p[0], p[1]}
	for i := 2; i+1 < len(p); i += 2 {
		x, y := p[i], p[i+1]
		n := len(out)
		sameX := math.Abs(x-out[n-2]) < 0.01
		sameY := math.Abs(y-out[n-1]) < 0.01
		if sameX && sameY {
			continue
		}
		if n >= 4 && ((sameX && math.Abs(out[n-4]-out[n-2]) < 0.01) || (sameY && math.Abs(out[n-3]-out[n-1]) < 0.01)) {
			out[n-2] = x
			out[n-1] = y
		} else {
			out = append(out, x, y)
		}
	}
	return out
}

func archPathData(p []float64, startTrim, endTrim, ox, oy float64) string {
	n := len(p) / 2
	xs := make([]float64, n)
	ys := make([]float64, n)
	for i := 0; i < n; i++ {
		xs[i] = p[i*2] + ox
		ys[i] = p[i*2+1] + oy
	}
	trim := func(at, toward int, amount float64) {
		l := math.Hypot(xs[toward]-xs[at], ys[toward]-ys[at])
		t := math.Min(amount, math.Max(l-1.0, 0))
		if l > 0 && t > 0 {
			xs[at] += ((xs[toward] - xs[at]) / l) * t
			ys[at] += ((ys[toward] - ys[at]) / l) * t
		}
	}
	trim(0, 1, startTrim)
	trim(n-1, n-2, endTrim)
	var d strings.Builder
	d.WriteString(fmt.Sprintf("M%s,%s", Num(xs[0]), Num(ys[0])))
	for i := 1; i < n-1; i++ {
		before := math.Hypot(xs[i]-xs[i-1], ys[i]-ys[i-1])
		after := math.Hypot(xs[i+1]-xs[i], ys[i+1]-ys[i])
		r := math.Min(archCorner, math.Min(before/2.0, after/2.0))
		if r < 0.5 {
			d.WriteString(fmt.Sprintf("L%s,%s", Num(xs[i]), Num(ys[i])))
			continue
		}
		inX := xs[i] - ((xs[i]-xs[i-1])/before)*r
		inY := ys[i] - ((ys[i]-ys[i-1])/before)*r
		outX := xs[i] + ((xs[i+1]-xs[i])/after)*r
		outY := ys[i] + ((ys[i+1]-ys[i])/after)*r
		d.WriteString(fmt.Sprintf("L%s,%sQ%s,%s %s,%s", Num(inX), Num(inY), Num(xs[i]), Num(ys[i]), Num(outX), Num(outY)))
	}
	d.WriteString(fmt.Sprintf("L%s,%s", Num(xs[n-1]), Num(ys[n-1])))
	return d.String()
}

func renderArchitecture(model *ArchitectureModel, ctx *RenderContext) Rendered {
	return Tighten(ctx.Options, func(tight bool) Rendered {
		return drawArchitecture(model, ctx, tight)
	})
}

func drawArchitecture(model *ArchitectureModel, ctx *RenderContext, tight bool) Rendered {
	defaultFS := 16.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		defaultFS = *ctx.Options.FontSize
	}
	iconSize := ctx.Config.SectionFloatClamped("architecture", "iconSize", 48.0, 8.0, 512.0)
	size := ctx.Config.SectionFloatClamped("architecture", "fontSize", defaultFS, 4.0, 128.0)
	groupPad := ctx.Config.SectionFloatClamped("architecture", "padding", 20.0, 0.0, 256.0)
	if tight && groupPad > 12.0 {
		groupPad = 12.0
	}
	small := math.Round(size * 0.875)
	pad := 8.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	half := iconSize / 2.0

	nodes := make([]*ArchNode, len(model.NodeOrder))
	for i, id := range model.NodeOrder {
		nodes[i] = model.Nodes[id]
	}
	groups := make([]*ArchGroup, len(model.GroupOrder))
	for i, id := range model.GroupOrder {
		groups[i] = model.Groups[id]
	}
	n := len(nodes)
	gCount := len(groups)
	grid := archPlaceOnGrid(nodes, groups, model.Edges, model.LayoutHints)
	index := make(map[string]int, n)
	for i, nd := range nodes {
		index[nd.ID] = i
	}

	labels := make([]Label, n)
	boxW := make([]float64, n)
	boxH := make([]float64, n)
	wrap := math.Max(iconSize*2.25, 96.0)
	if tight {
		wrap = math.Max(iconSize, 64.0)
	}
	for i, nd := range nodes {
		titleStr := ""
		if nd.Kind == ArchNodeService {
			titleStr = nd.Title
		}
		lbl := LayoutLabel(titleStr, true, ctx.Measurer, size, wrap, TextStyleNone, ctx.Icons, nil)
		boxW[i] = math.Max(iconSize, 2.0*math.Ceil(lbl.Width/2.0))
		boxH[i] = iconSize
		if lbl.Height > 0 {
			boxH[i] += archLabelGap + lbl.Height
		}
		labels[i] = lbl
	}

	colVals := make([]int, 0, n+gCount)
	rowVals := make([]int, 0, n+gCount)
	for i := 0; i < n; i++ {
		colVals = append(colVals, grid.col[i])
		rowVals = append(rowVals, grid.row[i])
	}
	for g := 0; g < gCount; g++ {
		if grid.groupEmpty[g] {
			colVals = append(colVals, grid.groupCol[g])
			rowVals = append(rowVals, grid.groupRow[g])
		}
	}
	colOf := archRank(colVals)
	rowOf := archRank(rowVals)
	cols := len(colOf)
	rows := len(rowOf)
	colW := make([]float64, cols)
	rowH := make([]float64, rows)
	gap := math.Max(40.0, math.Round(iconSize*0.75))
	if tight {
		gap = math.Max(24.0, 2.0*archStub)
	}
	gapX := make([]float64, cols)
	gapY := make([]float64, rows)
	for i := range gapX {
		gapX[i] = gap
	}
	for i := range gapY {
		gapY[i] = gap
	}
	nodeCol := make([]int, n)
	nodeRow := make([]int, n)
	for i := 0; i < n; i++ {
		c := colOf[grid.col[i]]
		r := rowOf[grid.row[i]]
		nodeCol[i] = c
		nodeRow[i] = r
		colW[c] = math.Max(colW[c], boxW[i])
		rowH[r] = math.Max(rowH[r], boxH[i])
	}
	for g := 0; g < gCount; g++ {
		if !grid.groupEmpty[g] {
			continue
		}
		c := colOf[grid.groupCol[g]]
		r := rowOf[grid.groupRow[g]]
		colW[c] = math.Max(colW[c], iconSize)
		rowH[r] = math.Max(rowH[r], half)
	}

	eCount := len(model.Edges)
	edgeLabels := make([]Label, eCount)
	endsA := make([]int, eCount)
	endsB := make([]int, eCount)
	for k, e := range model.Edges {
		a, okA := index[e.LhsID]
		b, okB := index[e.RhsID]
		if !okA {
			a = -1
		}
		if !okB {
			b = -1
		}
		endsA[k] = a
		endsB[k] = b
		lbl := LayoutLabel(e.Title, true, ctx.Measurer, small, 160.0, TextStyleNone, ctx.Icons, nil)
		if lbl.Width > 0 && a >= 0 && b >= 0 {
			if nodeCol[a] != nodeCol[b] {
				c := min(nodeCol[a], nodeCol[b])
				gapX[c] = math.Max(gapX[c], math.Ceil(lbl.Width)+28.0)
			} else {
				colW[nodeCol[a]] = math.Max(colW[nodeCol[a]], 2.0*math.Ceil(lbl.Width/2.0)+8.0)
				if nodeRow[a] != nodeRow[b] {
					r := min(nodeRow[a], nodeRow[b])
					gapY[r] = math.Max(gapY[r], math.Ceil(lbl.Height)+24.0)
				}
			}
		}
		edgeLabels[k] = lbl
	}

	groupLabels := make([]Label, gCount)
	c0, c1 := make([]int, gCount), make([]int, gCount)
	r0, r1 := make([]int, gCount), make([]int, gCount)
	insL, insR := make([]float64, gCount), make([]float64, gCount)
	insT, insB := make([]float64, gCount), make([]float64, gCount)
	headW, headH := make([]float64, gCount), make([]float64, gCount)
	colL, colR := make([]float64, cols), make([]float64, cols)
	rowT, rowB := make([]float64, rows), make([]float64, rows)
	badge := math.Round(size * 1.25)
	groupMaxW := 320.0
	if tight {
		groupMaxW = math.Max(80.0, TitleRoom(ctx.Options)/2.0)
	}
	for g := 0; g < gCount; g++ {
		c0[g] = colOf[grid.groupCol[g]]
		c1[g] = colOf[grid.groupCol[g]+grid.groupCols[g]-1]
		r0[g] = rowOf[grid.groupRow[g]]
		r1[g] = rowOf[grid.groupRow[g]+grid.groupRows[g]-1]
		lbl := LayoutLabel(groups[g].Title, true, ctx.Measurer, size, groupMaxW, TextStyleNone, ctx.Icons, nil)
		ic := 0.0
		if groups[g].Icon != "" {
			ic = badge
		}
		hw := lbl.Width + ic
		if lbl.Width > 0 && ic > 0 {
			hw += 6.0
		}
		headW[g] = hw
		headH[g] = math.Max(lbl.Height, ic)
		groupLabels[g] = lbl
	}
	for g := gCount - 1; g >= 0; g-- {
		leftPad := groupPad + insL[g]
		rightPad := groupPad + insR[g]
		topBase := groupPad
		if headH[g] > 0 {
			topBase = math.Max(groupPad, headH[g]+12.0)
		}
		topPad := topBase + insT[g]
		bottomPad := groupPad + insB[g]
		if headW[g] > 0 {
			inner := leftPad + rightPad
			for c := c0[g]; c <= c1[g]; c++ {
				inner += colW[c]
				if c < c1[g] {
					inner += colR[c] + gapX[c] + colL[c+1]
				}
			}
			if headW[g]+20.0 > inner {
				rightPad += math.Ceil(headW[g] + 20.0 - inner)
			}
		}
		insL[g], insR[g], insT[g], insB[g] = leftPad, rightPad, topPad, bottomPad
		colL[c0[g]] = math.Max(colL[c0[g]], leftPad)
		colR[c1[g]] = math.Max(colR[c1[g]], rightPad)
		rowT[r0[g]] = math.Max(rowT[r0[g]], topPad)
		rowB[r1[g]] = math.Max(rowB[r1[g]], bottomPad)
		p := grid.groupParent[g]
		if p < 0 {
			continue
		}
		if c0[p] == c0[g] {
			insL[p] = math.Max(insL[p], leftPad)
		}
		if c1[p] == c1[g] {
			insR[p] = math.Max(insR[p], rightPad)
		}
		if r0[p] == r0[g] {
			insT[p] = math.Max(insT[p], topPad)
		}
		if r1[p] == r1[g] {
			insB[p] = math.Max(insB[p], bottomPad)
		}
	}

	xPos := make([]float64, cols)
	yPos := make([]float64, rows)
	innerW := 0.0
	for c := 0; c < cols; c++ {
		xPos[c] = innerW + colL[c]
		innerW = xPos[c] + colW[c] + colR[c]
		if c+1 < cols {
			innerW += gapX[c]
		}
	}
	innerH := 0.0
	for r := 0; r < rows; r++ {
		yPos[r] = innerH + rowT[r]
		innerH = yPos[r] + rowH[r] + rowB[r]
		if r+1 < rows {
			innerH += gapY[r]
		}
	}

	minX, minY, maxX, maxY := 0.0, 0.0, innerW, innerH
	leftOf := func(g int) float64 { return xPos[c0[g]] - insL[g] }
	rightOf := func(g int) float64 { return xPos[c1[g]] + colW[c1[g]] + insR[g] }
	topOf := func(g int) float64 { return yPos[r0[g]] - insT[g] }
	bottomOf := func(g int) float64 { return yPos[r1[g]] + rowH[r1[g]] + insB[g] }
	centerX := func(i int) float64 { return xPos[nodeCol[i]] + colW[nodeCol[i]]/2.0 }

	port := func(i int, side int, viaGroup bool) archPort {
		dx, dy := archDX[side], archDY[side]
		cx := centerX(i)
		y := yPos[nodeRow[i]]
		p := archPort{
			x: cx, y: y + half, dx: dx, dy: dy,
			x0: cx - boxW[i]/2.0, y0: y, x1: cx + boxW[i]/2.0, y1: y + boxH[i],
		}
		if nodes[i].Kind == ArchNodeJunction {
			p.x0, p.x1, p.y0, p.y1, p.gap = cx, cx, p.y, p.y, archDot
		} else if dx != 0 {
			p.x = cx + dx*half
		} else if dy < 0 {
			p.y = y
		} else {
			p.y = y + boxH[i]
			if labels[i].Height > 0 {
				p.y += 2.0
			}
		}
		if viaGroup && grid.nodeParent[i] >= 0 {
			gu := grid.nodeParent[i]
			p.x0, p.x1, p.y0, p.y1 = leftOf(gu), rightOf(gu), topOf(gu), bottomOf(gu)
			p.gap = 0
			p.wire = nodes[i].Kind == ArchNodeJunction
			if dx != 0 {
				if dx < 0 {
					p.x = p.x0
				} else {
					p.x = p.x1
				}
			} else if dy < 0 {
				p.y = p.y0
			} else {
				p.y = p.y1
			}
		}
		return p
	}

	// Pass 1: route all edges and compute bounding box so we can bake (ox, oy) directly for HitMap accuracy.
	type routedArchEdge struct {
		edgeID   string
		points   []float64
		s, e     archPort
		lhsInto  bool
		rhsInto  bool
		hasLabel bool
		labelIdx int
		lx, ly   float64
	}
	var routedEdges []routedArchEdge
	var runs [][3]float64

	for k, e := range model.Edges {
		a, b := endsA[k], endsB[k]
		if a < 0 || b < 0 {
			continue
		}
		s := port(a, int(e.LhsDir), e.LhsGroup)
		ep := port(b, int(e.RhsDir), e.RhsGroup)
		if s.x == ep.x && s.y == ep.y && s.dx == ep.dx {
			s.x -= 8.0 * math.Abs(s.dy)
			s.y -= 8.0 * math.Abs(s.dx)
			ep.x += 8.0 * math.Abs(s.dy)
			ep.y += 8.0 * math.Abs(s.dx)
		}
		rt := archRoute(s, ep)
		if s.wire {
			rt = append([]float64{centerX(a), yPos[nodeRow[a]] + half}, rt...)
		}
		if ep.wire {
			rt = append(rt, centerX(b), yPos[nodeRow[b]]+half)
		}
		pts := archSimplify(rt)
		if len(pts) < 4 {
			continue
		}
		for pi := 0; pi+1 < len(pts); pi += 2 {
			minX = math.Min(minX, pts[pi]-4.0)
			maxX = math.Max(maxX, pts[pi]+4.0)
			minY = math.Min(minY, pts[pi+1]-4.0)
			maxY = math.Max(maxY, pts[pi+1]+4.0)
		}
		best, flat := 0, 0
		bestLen, flatLen := -1.0, -1.0
		for pi := 0; pi+3 < len(pts); pi += 2 {
			horiz := math.Abs(pts[pi+1]-pts[pi+3]) < 0.01
			segLen := math.Abs(pts[pi]-pts[pi+2]) + math.Abs(pts[pi+1]-pts[pi+3])
			if !horiz {
				runs = append(runs, [3]float64{pts[pi], math.Min(pts[pi+1], pts[pi+3]), math.Max(pts[pi+1], pts[pi+3])})
			}
			if segLen > bestLen {
				best = pi
				bestLen = segLen
			}
			if horiz && segLen > flatLen {
				flat = pi
				flatLen = segLen
			}
		}
		re := routedArchEdge{
			edgeID:   e.LhsID + "-" + e.RhsID,
			points:   pts,
			s:        s,
			e:        ep,
			lhsInto:  e.LhsInto,
			rhsInto:  e.RhsInto,
			labelIdx: k,
		}
		lbl := &edgeLabels[k]
		if lbl.Width > 0 {
			at := best
			if flatLen >= lbl.Width+8.0 {
				at = flat
			}
			lx := (pts[at] + pts[at+2]) / 2.0
			ly := (pts[at+1] + pts[at+3]) / 2.0
			lw := lbl.Width + 8.0
			upright := math.Abs(pts[at]-pts[at+2]) < 0.01
			for _, prt := range [2]archPort{s, ep} {
				if lx+lw/2.0 <= prt.x0 || lx-lw/2.0 >= prt.x1 || ly+lbl.Height/2.0 <= prt.y0 || ly-lbl.Height/2.0 >= prt.y1 {
					continue
				}
				if upright {
					if lx >= (prt.x0+prt.x1)/2.0 {
						lx = prt.x1 + lw/2.0 + 4.0
					} else {
						lx = prt.x0 - lw/2.0 - 4.0
					}
				} else {
					if ly >= (prt.y0+prt.y1)/2.0 {
						ly = prt.y1 + lbl.Height/2.0 + 4.0
					} else {
						ly = prt.y0 - lbl.Height/2.0 - 4.0
					}
				}
			}
			minX = math.Min(minX, lx-lw/2.0)
			maxX = math.Max(maxX, lx+lw/2.0)
			minY = math.Min(minY, ly-lbl.Height/2.0)
			maxY = math.Max(maxY, ly+lbl.Height/2.0)
			re.hasLabel = true
			re.lx = lx
			re.ly = ly
		}
		routedEdges = append(routedEdges, re)
	}

	titleMaxW := 4000.0
	if tight {
		titleMaxW = TitleRoom(ctx.Options)
	}
	title := LayoutLabel(model.Title, false, ctx.Measurer, size, titleMaxW, TextStyleBold, nil, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	width := math.Ceil(math.Max(maxX-minX, title.Width) + 2.0*pad)
	height := math.Ceil(maxY - minY + titleHeight + 2.0*pad)
	ox := math.Round((width-(maxX-minX))/2.0 - minX)
	oy := math.Round(pad + titleHeight - minY)

	trimLen := MarkerTrim("arrow_point")
	lineColor := ctx.Theme.Line()
	bgColor := ctx.Theme.Bg()

	var edgesOut, labelsOut strings.Builder
	for _, re := range routedEdges {
		startTrim, endTrim := 0.0, 0.0
		if re.lhsInto && !re.s.wire {
			startTrim = trimLen + re.s.gap
		}
		if re.rhsInto && !re.e.wire {
			endTrim = trimLen + re.e.gap
		}
		lhsMark, rhsMark := "", ""
		if re.lhsInto {
			lhsMark = Marker("arrow_point", re.s.x+re.s.dx*re.s.gap+ox, re.s.y+re.s.dy*re.s.gap+oy, -re.s.dx, -re.s.dy, lineColor, bgColor)
		}
		if re.rhsInto {
			rhsMark = Marker("arrow_point", re.e.x+re.e.dx*re.e.gap+ox, re.e.y+re.e.dy*re.e.gap+oy, -re.e.dx, -re.e.dy, lineColor, bgColor)
		}
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge" data-id="%s"><path d="%s"/>%s%s</g>`,
			EscText(re.edgeID), archPathData(re.points, startTrim, endTrim, ox, oy), lhsMark, rhsMark))
		if re.hasLabel {
			labelsOut.WriteString(EdgeLabelSVG(re.edgeID, &edgeLabels[re.labelIdx], re.lx+ox, re.ly+oy, "", ctx.Theme, ctx.Icons))
		}
	}

	rounded := ctx.Theme.RoundedStandalone()
	var clusters strings.Builder
	for g, grp := range groups {
		gx, gy := leftOf(g), topOf(g)
		gw := rightOf(g) - gx
		lbl := &groupLabels[g]
		var head strings.Builder
		if headW[g] > 0 {
			band := gy + headH[g] + 12.0
			var crossings []float64
			for _, run := range runs {
				if run[1] < band && run[2] > gy && run[0] > gx && run[0] < gx+gw {
					crossings = append(crossings, run[0])
				}
			}
			sort.Float64s(crossings)
			crossings = append(crossings, gx+gw-4.0)
			start := gx + 10.0
			for _, cr := range crossings {
				if cr-6.0-start >= headW[g] {
					break
				}
				start = math.Max(start, cr+6.0)
			}
			if start+headW[g] > gx+gw-4.0 {
				start = gx + 10.0
			}
			cy := gy + 6.0 + headH[g]/2.0
			textX := start
			if grp.Icon != "" {
				head.WriteString(archIconSlot(grp.Icon, start+ox, cy-badge/2.0+oy, badge, ctx.Theme, ctx.Icons))
				textX += badge + 6.0
			}
			lblAttrs := fmt.Sprintf(` class="pele-cluster-label" fill="%s"`, ctx.Theme.Muted())
			head.WriteString(LabelSVG(lbl, textX+lbl.Width/2.0+ox, cy+oy, lblAttrs, ctx.Theme, ctx.Icons))
		}
		clusters.WriteString(fmt.Sprintf(`<g class="pele-cluster" data-id="%s"><rect %s fill="%s" fill-opacity="0.5" stroke="%s"%s/>%s</g>`,
			EscText(grp.ID), RectBox(gx+ox, gy+oy, gw, bottomOf(g)-gy), ctx.Theme.SurfaceAlt(), ctx.Theme.Border(), rounded, head.String()))
	}

	var nodesOut strings.Builder
	glyph := iconSize * 0.5
	textSize := math.Max(6.0, math.Round(size*0.75))
	for i, nd := range nodes {
		at := fmt.Sprintf(`data-id="%s" %s`, EscText(nd.ID), TranslateAttr(centerX(i)+ox, yPos[nodeRow[i]]+oy))
		if nd.Kind == ArchNodeJunction {
			nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-junction" %s><circle cy="%s" r="%s" fill="%s"/></g>`,
				at, Num(half), Num(archDot), ctx.Theme.Line()))
		} else {
			inner := ""
			if nd.Icon != "" {
				inner = archIconSlot(nd.Icon, -glyph/2.0, (iconSize-glyph)/2.0, glyph, ctx.Theme, ctx.Icons)
			} else if nd.IconText != "" {
				txt := LayoutLabel(nd.IconText, false, ctx.Measurer, textSize, iconSize-8.0, TextStyleNone, ctx.Icons, nil)
				lh := txt.LineHeight
				if lh <= 0 {
					lh = 1.0
				}
				maxLines := max(int(math.Floor((iconSize-4.0)/lh)), 1)
				fitted := archFitLabel(&txt, iconSize-8.0, maxLines, ctx.Measurer)
				inner = LabelSVG(&fitted, 0, half, fmt.Sprintf(` class="pele-icon-text" font-size="%s"`, Num(textSize)), ctx.Theme, ctx.Icons)
			}
			nodesOut.WriteString(fmt.Sprintf(
				`<g class="pele-node pele-service" %s><rect x="%s" y="0" width="%s" height="%s" fill="%s" stroke="%s"%s/>%s%s</g>`,
				at, Num(-half), Num(iconSize), Num(iconSize), ctx.Theme.Surface(), ctx.Theme.Border(), rounded, inner,
				LabelSVG(&labels[i], 0, iconSize+archLabelGap+labels[i].Height/2.0, ` class="pele-label"`, ctx.Theme, ctx.Icons),
			))
		}
	}

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, nil))
	PushGroup(&content, "pele-clusters", clusters.String())
	if edgesOut.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-edges" fill="none" stroke="%s" stroke-linecap="round" stroke-linejoin="round">%s</g>`,
			ctx.Theme.Line(), edgesOut.String()))
	}
	if labelsOut.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-edge-labels" font-size="%s">%s</g>`, Num(small), labelsOut.String()))
	}
	PushGroup(&content, "pele-nodes", nodesOut.String())

	return ctx.FinishPlain("architecture", width, height, size, Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr}, content.String())
}
