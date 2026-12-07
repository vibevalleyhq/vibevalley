package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/kit/pele/layout"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramFlowchart,
		Section: "flowchart",
		Math:    true,
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			db, err := parseFlowchart(src, ctx, DiagramFlowchart)
			if err != nil {
				return nil, err
			}
			return db, nil
		},
	})
}

// --- Canonical shape table ---

var flowShapeAliases = [][]string{
	{"rect", "proc", "process", "rectangle", "squareRect", "square"},
	{"rounded", "event", "roundedRect", "round"},
	{"stadium", "terminal", "pill"},
	{"fr-rect", "subprocess", "subproc", "framed-rectangle", "subroutine"},
	{"cyl", "db", "database", "cylinder"},
	{"datastore", "data-store"},
	{"folder", "directory"},
	{"bucket"},
	{"console"},
	{"browser"},
	{"person"},
	{"circle", "circ"},
	{"bang"},
	{"cloud"},
	{"diam", "decision", "diamond", "question"},
	{"hex", "hexagon", "prepare"},
	{"lean-r", "lean-right", "in-out", "lean_right"},
	{"lean-l", "lean-left", "out-in", "lean_left"},
	{"trap-b", "priority", "trapezoid-bottom", "trapezoid"},
	{"trap-t", "manual", "trapezoid-top", "inv-trapezoid", "inv_trapezoid"},
	{"dbl-circ", "double-circle", "doublecircle"},
	{"ellipse"},
	{"text"},
	{"notch-rect", "card", "notched-rectangle"},
	{"lin-rect", "lined-rectangle", "lined-process", "lin-proc", "shaded-process"},
	{"sm-circ", "start", "small-circle", "stateStart"},
	{"fr-circ", "stop", "framed-circle", "stateEnd"},
	{"fork", "join", "forkJoin"},
	{"hourglass", "collate"},
	{"brace", "comment", "brace-l"},
	{"brace-r"},
	{"braces"},
	{"bolt", "com-link", "lightning-bolt"},
	{"doc", "document"},
	{"delay", "half-rounded-rectangle"},
	{"h-cyl", "das", "horizontal-cylinder"},
	{"lin-cyl", "disk", "lined-cylinder"},
	{"curv-trap", "curved-trapezoid", "display"},
	{"div-rect", "div-proc", "divided-rectangle", "divided-process"},
	{"tri", "extract", "triangle"},
	{"win-pane", "internal-storage", "window-pane"},
	{"f-circ", "junction", "filled-circle"},
	{"notch-pent", "loop-limit", "notched-pentagon"},
	{"flip-tri", "manual-file", "flipped-triangle"},
	{"sl-rect", "manual-input", "sloped-rectangle"},
	{"docs", "documents", "st-doc", "stacked-document"},
	{"st-rect", "procs", "processes", "stacked-rectangle"},
	{"bow-rect", "stored-data", "bow-tie-rectangle"},
	{"cross-circ", "summary", "crossed-circle"},
	{"tag-doc", "tagged-document"},
	{"tag-rect", "tagged-rectangle", "tag-proc", "tagged-process"},
	{"flag", "paper-tape"},
	{"odd", "rect_left_inv_arrow"},
	{"lin-doc", "lined-document"},
	{"collapsedGroup"},
}

var (
	canonicalShapeOnce sync.Once
	canonicalShapeMap  map[string]string
)

func CanonicalFlowShape(name string) string {
	if name == "" {
		return "rect"
	}
	canonicalShapeOnce.Do(func() {
		canonicalShapeMap = make(map[string]string, 128)
		for _, group := range flowShapeAliases {
			for _, alias := range group {
				canonicalShapeMap[alias] = group[0]
			}
		}
	})
	if c, ok := canonicalShapeMap[name]; ok {
		return c
	}
	return "rect"
}

// --- Flowchart data structures ---

type FlowLabelType uint8

const (
	FlowLabelText FlowLabelType = iota
	FlowLabelString
	FlowLabelMarkdown
)

type FlowNode struct {
	ID          string
	Text        string
	HasText     bool
	LabelType   FlowLabelType
	ShapeType   string
	Styles      []string
	Classes     []string
	Dir         string
	Link        string
	LinkTarget  string
	Tooltip     string
	Icon        string
	Form        string
	Pos         string
	Img         string
	Constraint  string
	AssetWidth  *float64
	AssetHeight *float64
}

type FlowEdge struct {
	ID              string
	Start           string
	End             string
	ArrowStart      string
	ArrowEnd        string
	Text            string
	LabelType       FlowLabelType
	Thickness       string // "normal", "thick", "dotted", "invisible"
	MinLen          int32
	Style           []string
	Classes         []string
	Curve           string
	IsUserDefinedID bool
}

type FlowClassDef struct {
	ID         string
	Styles     []string
	TextStyles []string
}

type FlowSubgraph struct {
	ID        string
	Title     string
	Nodes     []string
	Classes   []string
	Styles    []string
	Dir       string
	LabelType FlowLabelType
	ParentID  string
}

type FlowDb struct {
	diagType         DiagramType
	Direction        string
	Title            string
	AccTitle         string
	AccDescr         string
	Nodes            []*FlowNode
	NodeByID         map[string]*FlowNode
	Edges            []*FlowEdge
	Subgraphs        []*FlowSubgraph
	SubgraphByID     map[string]*FlowSubgraph
	ClassDefs        map[string]*FlowClassDef
	DefaultLinkStyle []string
	LinkStyles       map[int][]string
	MaxEdges         int
	InheritDir       bool
}

func NewFlowDb(dt DiagramType, maxEdges int, inheritDir bool) *FlowDb {
	if maxEdges <= 0 {
		maxEdges = DefaultMaxEdges
	}
	return &FlowDb{
		diagType:     dt,
		Direction:    "TB",
		NodeByID:     make(map[string]*FlowNode),
		SubgraphByID: make(map[string]*FlowSubgraph),
		ClassDefs:    make(map[string]*FlowClassDef),
		LinkStyles:   make(map[int][]string),
		MaxEdges:     maxEdges,
		InheritDir:   inheritDir,
	}
}

func (db *FlowDb) DiagramType() DiagramType {
	return db.diagType
}

func (db *FlowDb) ensureNode(id string) *FlowNode {
	if n, ok := db.NodeByID[id]; ok {
		return n
	}
	n := &FlowNode{
		ID:        id,
		Text:      id,
		LabelType: FlowLabelText,
		ShapeType: "rect",
	}
	db.Nodes = append(db.Nodes, n)
	db.NodeByID[id] = n
	return n
}

func (db *FlowDb) addNodeToActiveSubgraph(id string, sgStack []*FlowSubgraph) {
	if len(sgStack) == 0 {
		return
	}
	// Only add if node is not already inside another subgraph.
	for _, sg := range db.Subgraphs {
		for _, member := range sg.Nodes {
			if member == id {
				return
			}
		}
	}
	top := sgStack[len(sgStack)-1]
	if top.ID == id {
		return
	}
	top.Nodes = append(top.Nodes, id)
}

func (db *FlowDb) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(db.Nodes))
	for _, n := range db.Nodes {
		lbl := n.Text
		if lbl == "" {
			lbl = n.ID
		}
		nodes[n.ID] = ModelNodeMeta{ID: n.ID, Label: lbl, Link: n.Link}
	}
	edges := make([]ModelEdgeMeta, 0, len(db.Edges))
	for _, e := range db.Edges {
		edges = append(edges, ModelEdgeMeta{
			ID:     e.ID,
			FromID: e.Start,
			ToID:   e.End,
			Label:  e.Text,
		})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

// --- Flowchart Parser ---

func parseFlowchart(src string, ctx *ParseContext, dt DiagramType) (*FlowDb, *PeleError) {
	db := NewFlowDb(dt, ctx.MaxEdges, ctx.Config.Flowchart.InheritDir)
	if ctx.Title != "" {
		db.Title = ctx.Title
	}

	lines := splitFlowStatements(src)
	if len(lines) == 0 {
		return nil, SyntaxError(dt, src, 0, "Empty diagram", false, ctx.Origin)
	}

	headerIdx := -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "%%") {
			continue
		}
		headerIdx = i
		break
	}
	if headerIdx < 0 {
		return nil, SyntaxError(dt, src, 0, "Missing diagram header", false, ctx.Origin)
	}

	header := strings.TrimSpace(lines[headerIdx])
	headerFields := strings.Fields(header)
	if len(headerFields) >= 2 {
		dir := normalizeFlowDir(headerFields[1])
		if dir != "" {
			db.Direction = dir
		}
	}

	var sgStack []*FlowSubgraph
	sgAutoIdx := 0

	for li := headerIdx + 1; li < len(lines); li++ {
		raw := lines[li]
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		// Accessibility directives
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				db.AccTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if strings.Contains(line, "{") && !strings.Contains(line, "}") {
				var accBuf strings.Builder
				accBuf.WriteString(line)
				for li+1 < len(lines) {
					li++
					accBuf.WriteByte('\n')
					accBuf.WriteString(lines[li])
					if strings.Contains(lines[li], "}") {
						break
					}
				}
				if v := AccDescrValue(accBuf.String()); v != "" {
					db.AccDescr = v
				}
			} else if v := AccDescrValue(line); v != "" {
				db.AccDescr = v
			}
			continue
		}
		// Direction statement inside subgraph or root
		if rest, ok := cutKeyword(line, "direction"); ok {
			if dir := normalizeFlowDir(strings.TrimSpace(rest)); dir != "" {
				if len(sgStack) > 0 {
					sgStack[len(sgStack)-1].Dir = dir
				} else {
					db.Direction = dir
				}
			}
			continue
		}
		// Subgraph opening
		if rest, ok := cutKeyword(line, "subgraph"); ok {
			sgID, sgTitle := parseSubgraphHeader(strings.TrimSpace(rest), &sgAutoIdx)
			sg := &FlowSubgraph{
				ID:        sgID,
				Title:     sgTitle,
				LabelType: FlowLabelText,
			}
			if len(sgStack) > 0 {
				sg.ParentID = sgStack[len(sgStack)-1].ID
			}
			db.Subgraphs = append(db.Subgraphs, sg)
			db.SubgraphByID[sgID] = sg
			sgStack = append(sgStack, sg)
			continue
		}
		if strings.EqualFold(line, "end") {
			if len(sgStack) > 0 {
				sgStack = sgStack[:len(sgStack)-1]
			}
			continue
		}
		// classDef
		if rest, ok := cutKeyword(line, "classDef"); ok {
			parseClassDef(strings.TrimSpace(rest), db)
			continue
		}
		// class a,b cls
		if rest, ok := cutKeyword(line, "class"); ok {
			parseClassAssign(strings.TrimSpace(rest), db)
			continue
		}
		// style id prop:val,...
		if rest, ok := cutKeyword(line, "style"); ok {
			parseStyleStmt(strings.TrimSpace(rest), db)
			continue
		}
		// linkStyle
		if rest, ok := cutKeyword(line, "linkStyle"); ok {
			parseLinkStyleStmt(strings.TrimSpace(rest), db)
			continue
		}
		// click
		if rest, ok := cutKeyword(line, "click"); ok {
			parseClickStmt(strings.TrimSpace(rest), db)
			continue
		}

		// Node / Edge statement (may span chained edges & `&` parallel groups)
		if err := parseFlowEdgeOrNodeLine(line, db, sgStack, dt); err != nil {
			return nil, err
		}
	}

	return db, nil
}

func splitFlowStatements(src string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	quoteChar := byte(0)
	braceDepth := 0
	bracketDepth := 0
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inQuote {
			cur.WriteByte(c)
			if c == '\\' && i+1 < len(src) {
				i++
				cur.WriteByte(src[i])
			} else if c == quoteChar {
				inQuote = false
			}
			continue
		}
		if c == '"' || c == '`' {
			inQuote = true
			quoteChar = c
			cur.WriteByte(c)
			continue
		}
		if c == '{' {
			braceDepth++
			cur.WriteByte(c)
			continue
		}
		if c == '}' {
			if braceDepth > 0 {
				braceDepth--
			}
			cur.WriteByte(c)
			continue
		}
		if c == '[' {
			bracketDepth++
			cur.WriteByte(c)
			continue
		}
		if c == ']' {
			if bracketDepth > 0 {
				bracketDepth--
			}
			cur.WriteByte(c)
			continue
		}
		if c == '\n' && braceDepth == 0 {
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		if c == ';' && braceDepth == 0 && bracketDepth == 0 {
			// Check if inside style/classDef/linkStyle — those use commas or semicolons; keep semicolons inside style lines
			trimmed := strings.TrimSpace(cur.String())
			if strings.HasPrefix(trimmed, "style ") || strings.HasPrefix(trimmed, "classDef ") || strings.HasPrefix(trimmed, "linkStyle ") {
				cur.WriteByte(c)
				continue
			}
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func cutKeyword(line, kw string) (string, bool) {
	if !strings.HasPrefix(line, kw) {
		return "", false
	}
	if len(line) == len(kw) {
		return "", true
	}
	next := line[len(kw)]
	if next == ' ' || next == '\t' {
		return line[len(kw)+1:], true
	}
	return "", false
}

func normalizeFlowDir(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "TB", "TD":
		return "TB"
	case "BT":
		return "BT"
	case "LR":
		return "LR"
	case "RL":
		return "RL"
	default:
		return ""
	}
}

func parseSubgraphHeader(rest string, autoIdx *int) (string, string) {
	if rest == "" {
		*autoIdx++
		id := fmt.Sprintf("subGraph%d", *autoIdx)
		return id, ""
	}
	// Pattern: id [Title] or id["Title"]
	if idx := strings.IndexByte(rest, '['); idx > 0 && strings.HasSuffix(rest, "]") {
		id := strings.TrimSpace(rest[:idx])
		title := unquoteFlowText(strings.TrimSpace(rest[idx+1 : len(rest)-1]))
		return id, title
	}
	// Quoted title only: subgraph "My Title"
	if strings.HasPrefix(rest, "\"") && strings.HasSuffix(rest, "\"") && len(rest) >= 2 {
		title := unquoteFlowText(rest)
		return title, title
	}
	// Single identifier or title
	fields := strings.Fields(rest)
	if len(fields) == 1 {
		return fields[0], fields[0]
	}
	return rest, rest
}

func parseClassDef(rest string, db *FlowDb) {
	idx := strings.IndexAny(rest, " \t")
	if idx <= 0 {
		return
	}
	names := strings.Split(strings.TrimSpace(rest[:idx]), ",")
	styles := splitStyleDecls(strings.TrimSpace(rest[idx+1:]))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		cd, ok := db.ClassDefs[name]
		if !ok {
			cd = &FlowClassDef{ID: name}
			db.ClassDefs[name] = cd
		}
		cd.Styles = append(cd.Styles, styles...)
	}
}

func parseClassAssign(rest string, db *FlowDb) {
	idx := strings.LastIndexAny(rest, " \t")
	if idx <= 0 {
		return
	}
	nodeIDs := strings.Split(strings.TrimSpace(rest[:idx]), ",")
	className := strings.TrimSpace(rest[idx+1:])
	if className == "" {
		return
	}
	for _, id := range nodeIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if sg, ok := db.SubgraphByID[id]; ok {
			sg.Classes = append(sg.Classes, className)
			continue
		}
		n := db.ensureNode(id)
		n.Classes = append(n.Classes, className)
	}
}

func parseStyleStmt(rest string, db *FlowDb) {
	idx := strings.IndexAny(rest, " \t")
	if idx <= 0 {
		return
	}
	id := strings.TrimSpace(rest[:idx])
	styles := splitStyleDecls(strings.TrimSpace(rest[idx+1:]))
	if sg, ok := db.SubgraphByID[id]; ok {
		sg.Styles = append(sg.Styles, styles...)
		return
	}
	n := db.ensureNode(id)
	n.Styles = append(n.Styles, styles...)
}

func parseLinkStyleStmt(rest string, db *FlowDb) {
	idx := strings.IndexAny(rest, " \t")
	if idx <= 0 {
		return
	}
	target := strings.TrimSpace(rest[:idx])
	styles := splitStyleDecls(strings.TrimSpace(rest[idx+1:]))
	if strings.EqualFold(target, "default") {
		db.DefaultLinkStyle = append(db.DefaultLinkStyle, styles...)
		return
	}
	for _, part := range strings.Split(target, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n >= 0 {
			db.LinkStyles[n] = append(db.LinkStyles[n], styles...)
		}
	}
}

func parseClickStmt(rest string, db *FlowDb) {
	// click nodeId "url" "tooltip" _blank
	// click nodeId href "url" "tooltip" _blank
	tokens := splitClickTokens(rest)
	if len(tokens) < 2 {
		return
	}
	nodeID := tokens[0]
	n := db.ensureNode(nodeID)
	i := 1
	if i < len(tokens) && strings.EqualFold(tokens[i], "href") {
		i++
	} else if i < len(tokens) && (strings.EqualFold(tokens[i], "call") || !strings.HasPrefix(tokens[i], "\"")) {
		// Callback click handler without URL; optional tooltip follows.
		if strings.EqualFold(tokens[i], "call") {
			i += 2
		} else {
			i++
		}
		if i < len(tokens) && strings.HasPrefix(tokens[i], "\"") {
			n.Tooltip = unquoteFlowText(tokens[i])
		}
		return
	}
	if i < len(tokens) {
		n.Link = SafeURL(unquoteFlowText(tokens[i]))
		i++
	}
	if i < len(tokens) && strings.HasPrefix(tokens[i], "\"") {
		n.Tooltip = unquoteFlowText(tokens[i])
		i++
	}
	if i < len(tokens) && strings.HasPrefix(tokens[i], "_") {
		n.LinkTarget = tokens[i]
	}
}

func splitClickTokens(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == '"' {
			start := i
			i++
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				if s[i] == '"' {
					i++
					break
				}
				i++
			}
			out = append(out, s[start:i])
		} else {
			start := i
			for i < len(s) && s[i] != ' ' && s[i] != '\t' {
				i++
			}
			out = append(out, s[start:i])
		}
	}
	return out
}

func splitStyleDecls(s string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '(' {
			depth++
			cur.WriteByte(c)
		} else if c == ')' {
			if depth > 0 {
				depth--
			}
			cur.WriteByte(c)
		} else if (c == ',' || c == ';') && depth == 0 {
			if t := strings.TrimSpace(cur.String()); t != "" {
				out = append(out, t)
			}
			cur.Reset()
		} else {
			cur.WriteByte(c)
		}
	}
	if t := strings.TrimSpace(cur.String()); t != "" {
		out = append(out, t)
	}
	return out
}

type parsedArrow struct {
	id         string
	arrowStart string
	arrowEnd   string
	thickness  string
	minLen     int32
	label      string
	labelType  FlowLabelType
	endIdx     int
}

func parseFlowEdgeOrNodeLine(line string, db *FlowDb, sgStack []*FlowSubgraph, dt DiagramType) *PeleError {
	pos := 0
	leftIDs, nextPos := parseFlowNodeGroup(line, pos, db, sgStack)
	if len(leftIDs) == 0 {
		return nil
	}
	pos = nextPos
	for {
		pos = skipFlowWS(line, pos)
		if pos >= len(line) {
			break
		}
		arr, ok := scanFlowArrow(line, pos)
		if !ok {
			break
		}
		pos = skipFlowWS(line, arr.endIdx)
		// Optional pipe label: -->|label|
		if pos < len(line) && line[pos] == '|' {
			if closeRel := strings.IndexByte(line[pos+1:], '|'); closeRel >= 0 {
				lbl, lt := decodeFlowLabel(strings.TrimSpace(line[pos+1 : pos+1+closeRel]))
				arr.label = lbl
				arr.labelType = lt
				pos = skipFlowWS(line, pos+1+closeRel+1)
			}
		}
		rightIDs, nextPos := parseFlowNodeGroup(line, pos, db, sgStack)
		if len(rightIDs) == 0 {
			break
		}
		for _, srcID := range leftIDs {
			for _, dstID := range rightIDs {
				if len(db.Edges) >= db.MaxEdges {
					return NewPeleError(fmt.Sprintf("Maximum number of edges (%d) exceeded.", db.MaxEdges), ErrorLimit).WithDiagramType(dt)
				}
				edgeID := arr.id
				userID := edgeID != ""
				if edgeID == "" {
					edgeID = fmt.Sprintf("L_%s_%s_%d", srcID, dstID, len(db.Edges))
				}
				db.Edges = append(db.Edges, &FlowEdge{
					ID:              edgeID,
					Start:           srcID,
					End:             dstID,
					ArrowStart:      arr.arrowStart,
					ArrowEnd:        arr.arrowEnd,
					Text:            arr.label,
					LabelType:       arr.labelType,
					Thickness:       arr.thickness,
					MinLen:          arr.minLen,
					IsUserDefinedID: userID,
				})
			}
		}
		leftIDs = rightIDs
		pos = nextPos
	}
	return nil
}

func skipFlowWS(s string, p int) int {
	for p < len(s) && (s[p] == ' ' || s[p] == '\t') {
		p++
	}
	return p
}

func parseFlowNodeGroup(line string, pos int, db *FlowDb, sgStack []*FlowSubgraph) ([]string, int) {
	var ids []string
	for {
		pos = skipFlowWS(line, pos)
		if pos >= len(line) {
			break
		}
		id, nextPos, ok := parseFlowNodeAtom(line, pos, db, sgStack)
		if !ok {
			break
		}
		ids = append(ids, id)
		pos = skipFlowWS(line, nextPos)
		if pos < len(line) && line[pos] == '&' {
			pos++
			continue
		}
		break
	}
	return ids, pos
}

func parseFlowNodeAtom(line string, pos int, db *FlowDb, sgStack []*FlowSubgraph) (string, int, bool) {
	start := pos
	for pos < len(line) {
		c := line[pos]
		if c == ' ' || c == '\t' || c == '[' || c == '(' || c == '{' || c == '>' ||
			c == '&' || c == ';' || c == ':' || c == '@' || c == '|' || c == '<' {
			break
		}
		// Stop before arrow sequences (`--`, `==`, `-.`, `~~`, `o-`, `x-`).
		if pos > start && ((c == '-' && pos+1 < len(line) && (line[pos+1] == '-' || line[pos+1] == '.' || line[pos+1] == '>')) ||
			(c == '=' && pos+1 < len(line) && line[pos+1] == '=') ||
			(c == '~' && pos+1 < len(line) && line[pos+1] == '~')) {
			break
		}
		pos++
	}
	if pos == start {
		return "", start, false
	}
	id := line[start:pos]
	// Edge ID prefix like `e1@-->` should not be consumed as a node atom if immediately followed by `@` + arrow.
	if pos < len(line) && line[pos] == '@' && (pos+1 >= len(line) || line[pos+1] != '{') {
		return "", start, false
	}

	node := db.ensureNode(id)
	db.addNodeToActiveSubgraph(id, sgStack)

	// Optional shape & label bracket immediately following ID
	if pos < len(line) {
		if shape, label, lt, endPos, ok := scanFlowNodeShape(line, pos); ok {
			node.ShapeType = shape
			node.Text = label
			node.HasText = true
			node.LabelType = lt
			pos = endPos
		} else if strings.HasPrefix(line[pos:], "@{") {
			if endPos, ok := applyFlowNodeMetadata(line, pos, node); ok {
				pos = endPos
			}
		}
	}

	// Optional :::className suffix
	if strings.HasPrefix(line[pos:], ":::") {
		cStart := pos + 3
		cEnd := cStart
		for cEnd < len(line) && (IsWord(rune(line[cEnd])) || line[cEnd] == '-' || line[cEnd] == ',') {
			cEnd++
		}
		for _, cls := range strings.Split(line[cStart:cEnd], ",") {
			if cls = strings.TrimSpace(cls); cls != "" {
				node.Classes = append(node.Classes, cls)
			}
		}
		pos = cEnd
	}
	return id, pos, true
}

func scanFlowNodeShape(s string, pos int) (string, string, FlowLabelType, int, bool) {
	type delim struct {
		open  string
		close string
		shape string
	}
	delims := []delim{
		{"(((", ")))", "dbl-circ"},
		{"((", "))", "circle"},
		{"([", "])", "stadium"},
		{"[[", "]]", "fr-rect"},
		{"[(", ")]", "cyl"},
		{"{{", "}}", "hex"},
		{"[/", "/]", "lean-r"},
		{"[\\", "\\]", "lean-l"},
		{"[/", "\\]", "trap-b"},
		{"[\\", "/]", "trap-t"},
		{"[", "]", "rect"},
		{"(", ")", "rounded"},
		{"{", "}", "diam"},
		{">", "]", "odd"},
	}
	for _, d := range delims {
		if !strings.HasPrefix(s[pos:], d.open) {
			continue
		}
		innerStart := pos + len(d.open)
		// Find matching close, respecting quotes and nested parens/brackets.
		closeIdx := findMatchingFlowClose(s, innerStart, d.open, d.close)
		if closeIdx < 0 {
			continue
		}
		raw := strings.TrimSpace(s[innerStart:closeIdx])
		lbl, lt := decodeFlowLabel(raw)
		return d.shape, lbl, lt, closeIdx + len(d.close), true
	}
	return "", "", FlowLabelText, pos, false
}

func findMatchingFlowClose(s string, start int, open, close string) int {
	inQuote := false
	var q byte
	depth := 1
	openLast := open[len(open)-1]
	closeFirst := close[0]
	for i := start; i < len(s); i++ {
		c := s[i]
		if inQuote {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == q {
				inQuote = false
			}
			continue
		}
		if c == '"' || c == '`' {
			inQuote = true
			q = c
			continue
		}
		if strings.HasPrefix(s[i:], close) {
			depth--
			if depth == 0 {
				return i
			}
		}
		if openLast != closeFirst && c == openLast && len(open) == 1 {
			depth++
		}
	}
	return -1
}

func applyFlowNodeMetadata(line string, pos int, node *FlowNode) (int, bool) {
	// Starts with "@{"
	depth := 0
	inQuote := false
	var q byte
	end := -1
	for i := pos + 1; i < len(line); i++ {
		c := line[i]
		if inQuote {
			if c == '\\' && i+1 < len(line) {
				i++
				continue
			}
			if c == q {
				inQuote = false
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = true
			q = c
			continue
		}
		if c == '{' {
			depth++
		} else if c == '}' {
			depth--
			if depth == 0 {
				end = i + 1
				break
			}
		}
	}
	if end < 0 {
		return pos, false
	}
	val, err := ParseYAML(line[pos+1 : end])
	if err != nil {
		return end, true
	}
	m, ok := val.AsMap()
	if !ok {
		return end, true
	}
	if s, ok := getMapStr(m, "shape"); ok {
		node.ShapeType = CanonicalFlowShape(s)
	}
	if s, ok := getMapStr(m, "label"); ok {
		lbl, lt := decodeFlowLabel(s)
		node.Text = lbl
		node.HasText = true
		node.LabelType = lt
	}
	if s, ok := getMapStr(m, "icon"); ok {
		node.Icon = s
		if node.ShapeType == "rect" {
			node.ShapeType = "icon"
		}
	}
	if s, ok := getMapStr(m, "form"); ok {
		node.Form = s
		switch s {
		case "circle":
			node.ShapeType = "iconCircle"
		case "rounded":
			node.ShapeType = "iconRounded"
		case "square":
			node.ShapeType = "iconSquare"
		}
	}
	if s, ok := getMapStr(m, "pos"); ok {
		node.Pos = s
	}
	if s, ok := getMapStr(m, "img"); ok {
		node.Img = s
	}
	if s, ok := getMapStr(m, "constraint"); ok {
		node.Constraint = s
	}
	if f, ok := getMapFloat(m, "w"); ok {
		node.AssetWidth = &f
	}
	if f, ok := getMapFloat(m, "h"); ok {
		node.AssetHeight = &f
	}
	return end, true
}

func decodeFlowLabel(raw string) (string, FlowLabelType) {
	if strings.HasPrefix(raw, "\"`") && strings.HasSuffix(raw, "`\"") && len(raw) >= 4 {
		return raw[2 : len(raw)-2], FlowLabelMarkdown
	}
	if strings.HasPrefix(raw, "\"") && strings.HasSuffix(raw, "\"") && len(raw) >= 2 {
		return unquoteFlowText(raw), FlowLabelString
	}
	return raw, FlowLabelText
}

func unquoteFlowText(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return strings.ReplaceAll(s[1:len(s)-1], `\"`, `"`)
	}
	return s
}

func scanFlowArrow(line string, pos int) (parsedArrow, bool) {
	arr := parsedArrow{thickness: "normal", minLen: 1}
	p := pos

	// Optional edge ID prefix: `e1@-->`
	if idEnd := p; idEnd < len(line) && IsWord(rune(line[idEnd])) {
		for idEnd < len(line) && (IsWord(rune(line[idEnd])) || line[idEnd] == '-') {
			idEnd++
		}
		if idEnd < len(line) && line[idEnd] == '@' && (idEnd+1 >= len(line) || line[idEnd+1] != '{') {
			arr.id = line[p:idEnd]
			p = idEnd + 1
		}
	}

	if p >= len(line) {
		return arr, false
	}

	// Invisible link: ~~~
	if strings.HasPrefix(line[p:], "~~~") {
		j := p
		for j < len(line) && line[j] == '~' {
			j++
		}
		arr.thickness = "invisible"
		arr.minLen = int32(j - p - 2)
		if arr.minLen < 1 {
			arr.minLen = 1
		}
		arr.endIdx = j
		return arr, true
	}

	// Optional start marker: <, o, x
	switch line[p] {
	case '<':
		arr.arrowStart = "arrow_point"
		p++
	case 'o':
		if p+1 < len(line) && (line[p+1] == '-' || line[p+1] == '=') {
			arr.arrowStart = "arrow_circle"
			p++
		}
	case 'x':
		if p+1 < len(line) && (line[p+1] == '-' || line[p+1] == '=') {
			arr.arrowStart = "arrow_cross"
			p++
		}
	}

	if p >= len(line) {
		return arr, false
	}

	// Dotted arrow: -.- / -.-> / -. text .-> / -. text .-
	if strings.HasPrefix(line[p:], "-.") {
		arr.thickness = "dotted"
		j := p + 2
		// Inline label: -. text .-> or -. text .-
		if j < len(line) && line[j] != '-' && line[j] != '.' && line[j] != '>' {
			dotRel := strings.Index(line[j:], ".-")
			if dotRel < 0 {
				return arr, false
			}
			lbl, lt := decodeFlowLabel(strings.TrimSpace(line[j : j+dotRel]))
			arr.label = lbl
			arr.labelType = lt
			j = j + dotRel + 2
		} else {
			for j < len(line) && (line[j] == '.' || line[j] == '-') {
				j++
			}
		}
		if j < len(line) {
			switch line[j] {
			case '>':
				arr.arrowEnd = "arrow_point"
				j++
			case 'o':
				arr.arrowEnd = "arrow_circle"
				j++
			case 'x':
				arr.arrowEnd = "arrow_cross"
				j++
			}
		}
		arr.endIdx = j
		return arr, true
	}

	// Thick arrow: ==>, ===, == text ==>
	if strings.HasPrefix(line[p:], "==") {
		arr.thickness = "thick"
		j := p
		for j < len(line) && line[j] == '=' {
			j++
		}
		stemLen := j - p
		// Inline label: == text ==> or == text ===
		if j < len(line) && line[j] != '>' && line[j] != 'o' && line[j] != 'x' && stemLen == 2 {
			eqRel := strings.Index(line[j:], "==")
			if eqRel >= 0 && !strings.ContainsAny(line[j:j+eqRel], "[](){}") {
				lbl, lt := decodeFlowLabel(strings.TrimSpace(line[j : j+eqRel]))
				arr.label = lbl
				arr.labelType = lt
				j = j + eqRel
				for j < len(line) && line[j] == '=' {
					j++
				}
			}
		}
		if j < len(line) {
			switch line[j] {
			case '>':
				arr.arrowEnd = "arrow_point"
				j++
			case 'o':
				arr.arrowEnd = "arrow_circle"
				j++
			case 'x':
				arr.arrowEnd = "arrow_cross"
				j++
			}
		}
		if stemLen >= 3 {
			arr.minLen = int32(stemLen - 1)
		}
		arr.endIdx = j
		return arr, true
	}

	// Normal arrow: -->, ---, --o, --x, -- text -->, -- text ---
	if strings.HasPrefix(line[p:], "--") {
		j := p
		for j < len(line) && line[j] == '-' {
			j++
		}
		stemLen := j - p
		// Check for inline text `-- text -->` or `-- text ---`
		if j < len(line) && line[j] != '>' && line[j] != 'o' && line[j] != 'x' && stemLen == 2 && line[j] == ' ' {
			if dashRel := strings.Index(line[j:], "--"); dashRel > 0 {
				candidate := strings.TrimSpace(line[j : j+dashRel])
				if candidate != "" && !strings.Contains(candidate, "-->") {
					lbl, lt := decodeFlowLabel(candidate)
					arr.label = lbl
					arr.labelType = lt
					j = j + dashRel
					for j < len(line) && line[j] == '-' {
						j++
					}
				}
			}
		}
		hasEnd := false
		if j < len(line) {
			switch line[j] {
			case '>':
				arr.arrowEnd = "arrow_point"
				j++
				hasEnd = true
			case 'o':
				arr.arrowEnd = "arrow_circle"
				j++
				hasEnd = true
			case 'x':
				arr.arrowEnd = "arrow_cross"
				j++
				hasEnd = true
			}
		}
		if !hasEnd && stemLen < 3 && arr.label == "" && arr.arrowStart == "" {
			return arr, false
		}
		if stemLen >= 3 {
			if hasEnd {
				arr.minLen = int32(stemLen - 1)
			} else {
				arr.minLen = int32(stemLen - 2)
			}
			if arr.minLen < 1 {
				arr.minLen = 1
			}
		}
		arr.endIdx = j
		return arr, true
	}

	return arr, false
}

// --- Flowchart Renderer (shared with Swimlane via FlowVariant) ---

type FlowVariant interface {
	VariantDiagramType() string
	PrepareNodes(nodes *[]flowGraphNode)
	LayoutGraph(cnodes []layout.CNode, cedges []layout.CEdge, dir layout.Dir, opt layout.LayeredOptions, tight bool) layout.CompoundResult
	DrawGroup(c *layout.CNode, label *Label, style ResolvedStyle, classes, id string, dir layout.Dir, theme *SvgTheme, icons IconResolver) (string, bool)
	FilledBox(c *layout.CNode, dir layout.Dir) ([4]float64, bool)
}

type flowGraphNode struct {
	ID                string
	Label             string
	HasLabel          bool
	LabelType         FlowLabelType
	Shape             string
	IsGroup           bool
	ParentID          string
	CSSStyles         []string
	CSSCompiledStyles []string
	CSSClasses        string
	Dir               string
	Link              string
	LinkTarget        string
	Tooltip           string
	Icon              string
	Pos               string
	Img               string
	AssetWidth        *float64
	AssetHeight       *float64
	Constraint        string
}

type flowNodeView struct {
	node      flowGraphNode
	style     ResolvedStyle
	label     Label
	shape     ShapeKind
	shapeName string
	w, h, dy  float64
}

func (db *FlowDb) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return RenderFlowchart(db, ctx, nil), nil
}

func RenderFlowchart(db *FlowDb, ctx *RenderContext, variant FlowVariant) Rendered {
	fitted := func(down bool) Rendered {
		return Tighten(ctx.Options, func(tight bool) Rendered {
			return drawFlowchart(db, ctx, variant, down, tight)
		})
	}
	if RunsAcross(db.Direction) {
		return TurnToFit(ctx.Options, fitted)
	}
	return fitted(false)
}

func flowAssetSize(v *float64, fallback float64) float64 {
	if v != nil && *v > 0 && *v <= 4000.0 {
		return *v
	}
	return fallback
}

func drawFlowchart(db *FlowDb, ctx *RenderContext, variant FlowVariant, turned, tight bool) Rendered {
	const (
		flowNodeSep  = 40.0
		flowEdgeSep  = 16.0
		flowRankSep  = 48.0
		flowGroupPad = 20.0
		flowLoopPad  = 26.0
	)
	groupPad := flowGroupPad
	if tight {
		groupPad = 12.0
	}

	var curveOpt string
	var wrappingOpt, nodeSpacingOpt, rankSpacingOpt *float64
	if variant != nil {
		if sec := ctx.Config.Section(variant.VariantDiagramType()); sec != nil {
			curveOpt, _ = getMapStr(sec, "curve")
			if v, ok := getMapFloat(sec, "wrappingWidth"); ok {
				wrappingOpt = &v
			}
			if v, ok := getMapFloat(sec, "nodeSpacing"); ok {
				nodeSpacingOpt = &v
			}
			if v, ok := getMapFloat(sec, "rankSpacing"); ok {
				rankSpacingOpt = &v
			}
		}
	} else {
		if ctx.Config.Flowchart.Curve != nil {
			curveOpt = *ctx.Config.Flowchart.Curve
		}
		wrappingOpt = ctx.Config.Flowchart.WrappingWidth
		nodeSpacingOpt = ctx.Config.Flowchart.NodeSpacing
		rankSpacingOpt = ctx.Config.Flowchart.RankSpacing
	}

	// Build unified node list (groups + leaf nodes).
	var gnodes []flowGraphNode
	parentOf := make(map[string]string)
	for _, sg := range db.Subgraphs {
		for _, member := range sg.Nodes {
			parentOf[member] = sg.ID
		}
	}
	// List groups last-declared first (matching v/pele graph.rs + lanes.rs).
	for i := len(db.Subgraphs) - 1; i >= 0; i-- {
		sg := db.Subgraphs[i]
		compiled := compileFlowClasses(sg.Classes, db.ClassDefs)
		gnodes = append(gnodes, flowGraphNode{
			ID:                sg.ID,
			Label:             sg.Title,
			HasLabel:          sg.Title != "",
			LabelType:         sg.LabelType,
			Shape:             "rect",
			IsGroup:           true,
			ParentID:          sg.ParentID,
			CSSStyles:         sg.Styles,
			CSSCompiledStyles: compiled,
			CSSClasses:        strings.Join(sg.Classes, " "),
			Dir:               sg.Dir,
		})
	}
	for _, n := range db.Nodes {
		compiled := compileFlowClasses(n.Classes, db.ClassDefs)
		lbl := n.Text
		if !n.HasText && lbl == "" {
			lbl = n.ID
		}
		gnodes = append(gnodes, flowGraphNode{
			ID:                n.ID,
			Label:             lbl,
			HasLabel:          true,
			LabelType:         n.LabelType,
			Shape:             n.ShapeType,
			IsGroup:           false,
			ParentID:          parentOf[n.ID],
			CSSStyles:         n.Styles,
			CSSCompiledStyles: compiled,
			CSSClasses:        strings.Join(n.Classes, " "),
			Dir:               n.Dir,
			Link:              n.Link,
			LinkTarget:        n.LinkTarget,
			Tooltip:           n.Tooltip,
			Icon:              n.Icon,
			Pos:               n.Pos,
			Img:               n.Img,
			AssetWidth:        n.AssetWidth,
			AssetHeight:       n.AssetHeight,
			Constraint:        n.Constraint,
		})
	}

	if variant != nil {
		variant.PrepareNodes(&gnodes)
	}

	size := 16.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	edgeSize := math.Round(size * 0.875)
	wrapWidth := ClampPositiveOpt(wrappingOpt, 200.0)
	if variant != nil && tight && wrapWidth > 100.0 {
		wrapWidth = 100.0
	}
	shapeAttrs := ctx.Theme.ShapeAttrs()
	lineAttrs := ctx.Theme.LineAttrs()

	index := make(map[string]int, len(gnodes))
	for i, n := range gnodes {
		index[n.ID] = i
	}

	views := make([]flowNodeView, 0, len(gnodes))
	cnodes := make([]layout.CNode, 0, len(gnodes))

	for _, node := range gnodes {
		style := ResolveCombinedStyle(node.CSSCompiledStyles, node.CSSStyles)
		textStyle := style.TextStyle()
		markdown := node.LabelType == FlowLabelMarkdown
		fontSize := size
		if style.FontSize != nil {
			fontSize = *style.FontSize
		}

		var view flowNodeView
		var c layout.CNode
		if node.IsGroup {
			maxW := 4000.0
			if variant != nil && tight {
				maxW = math.Max(80.0, TitleRoom(ctx.Options)/2.0)
			}
			label := LayoutLabel(node.Label, markdown, ctx.Measurer, fontSize, maxW, textStyle, ctx.Icons, ctx.Math)
			padTop := flowGroupPad
			if label.Height > 0 {
				padTop = label.Height + 16.0
			}
			var dirPtr *layout.Dir
			if node.Dir != "" {
				d := layout.Direction(node.Dir)
				dirPtr = &d
			}
			c = GroupCNode(dirPtr, groupPad, padTop, groupPad, label.Width+2.0*groupPad-12.0)
			view = flowNodeView{node: node, style: style, label: label, shape: ShapeRect, shapeName: "group"}
		} else {
			shapeName := CanonicalFlowShape(node.Shape)
			shape := ShapeKindFromCanonical(shapeName)
			hasText := node.Img != "" || node.Icon != "" || ShapeHasLabel(shape)
			text := ""
			if hasText {
				text = node.Label
			}
			label := LayoutLabel(text, markdown, ctx.Measurer, fontSize, wrapWidth, textStyle, ctx.Icons, ctx.Math)
			var w, h, dy float64
			if node.Img != "" || node.Icon != "" {
				boxSz := 48.0
				if node.Img != "" {
					boxSz = 80.0
				}
				aw := flowAssetSize(node.AssetWidth, boxSz)
				ah := flowAssetSize(node.AssetHeight, boxSz)
				w = math.Max(aw, label.Width+8.0)
				h = ah
				if label.Height > 0 {
					h += label.Height + 6.0
					if node.Pos == "t" {
						dy = -ah / 2.0
					} else {
						dy = ah / 2.0
					}
				}
			} else {
				sz := CalcShapeSize(shape, label.Width, label.Height)
				w, h, dy = sz.W, sz.H, sz.DY
			}
			c = layout.NewCNode(w, h, -1)
			view = flowNodeView{node: node, style: style, label: label, shape: shape, shapeName: shapeName, w: w, h: h, dy: dy}
		}
		c.Seq = len(views)
		views = append(views, view)
		cnodes = append(cnodes, c)
	}

	for i, view := range views {
		if view.node.ParentID != "" {
			if pid, ok := index[view.node.ParentID]; ok {
				cnodes[i].Parent = int32(pid)
			}
		}
	}

	var edgeEnds [][2]int
	for _, e := range db.Edges {
		s, ok1 := index[e.Start]
		d, ok2 := index[e.End]
		if ok1 && ok2 {
			edgeEnds = append(edgeEnds, [2]int{s, d})
		}
	}
	layout.InheritCrossedDirections(cnodes, edgeEnds)

	rootDir := layout.Direction(db.Direction)
	if turned {
		rootDir = layout.DirTB
	}

	for i, view := range views {
		if view.node.IsGroup {
			cnodes[i].Span = math.Inf(1)
		} else if view.node.Img == "" && view.node.Icon == "" {
			cnodes[i].Span = ShapeSpan(view.shape, view.w, view.h, FlowsSideways(cnodes, i, rootDir))
		}
	}

	cedges := make([]layout.CEdge, 0, len(db.Edges))
	edgeLabels := make([]Label, 0, len(db.Edges))
	drawn := make([]*FlowEdge, 0, len(db.Edges))

	for ei, edge := range db.Edges {
		src, ok1 := index[edge.Start]
		dst, ok2 := index[edge.End]
		if !ok1 || !ok2 {
			continue
		}
		label := LayoutLabel(edge.Text, edge.LabelType == FlowLabelMarkdown, ctx.Measurer, edgeSize, wrapWidth, TextStyleNone, ctx.Icons, ctx.Math)
		if src == dst {
			ExpandSelfLoop(&cnodes[src], FlowsSideways(cnodes, src, rootDir), flowLoopPad, &label)
		}
		lw, lh := 0.0, 0.0
		if label.Width > 0 {
			lw = label.Width + 12.0
		}
		if label.Height > 0 {
			lh = label.Height + 4.0
		}
		minlen := edge.MinLen
		if minlen <= 0 {
			minlen = 1
		}
		edgeCopy := *edge
		if ls, ok := db.LinkStyles[ei]; ok {
			edgeCopy.Style = append(append([]string{}, db.DefaultLinkStyle...), ls...)
		} else if len(db.DefaultLinkStyle) > 0 {
			edgeCopy.Style = append([]string{}, db.DefaultLinkStyle...)
		}
		if edgeCopy.Curve == "" {
			edgeCopy.Curve = curveOpt
		}
		drawn = append(drawn, &edgeCopy)
		edgeLabels = append(edgeLabels, label)
		cedges = append(cedges, layout.NewCEdge(src, dst, minlen, lw, lh))
	}

	tightNodeFactor := 1.0
	tightRankFactor := 1.0
	if tight {
		tightNodeFactor = 0.5
		tightRankFactor = 0.75
	}
	layoutOpts := layout.LayeredOptions{
		NodeSep:  ClampPositiveOpt(nodeSpacingOpt, flowNodeSep) * tightNodeFactor,
		EdgeSep:  flowEdgeSep,
		RankSep:  ClampPositiveOpt(rankSpacingOpt, flowRankSep) * tightRankFactor,
		PortSep:  20.0,
		Tracks:   strings.HasPrefix(curveOpt, "step"),
		Straight: curveOpt == "linear",
		HeadRoom: MarkerTrim("arrow_point"),
	}

	var res layout.CompoundResult
	if variant != nil {
		res = variant.LayoutGraph(cnodes, cedges, rootDir, layoutOpts, tight)
	} else {
		res = layout.CompoundLayout(cnodes, cedges, rootDir, layoutOpts)
		if ctx.Options != nil && ctx.Options.MaxWidth != nil && *ctx.Options.MaxWidth > 0 {
			if wrapped, ok := layout.WrapComponents(cnodes, cedges, *ctx.Options.MaxWidth, layoutOpts.NodeSep); ok {
				res = wrapped
			}
		}
	}

	maxTitleW := 4000.0
	if tight {
		maxTitleW = TitleRoom(ctx.Options)
	}
	framed := FrameCompoundLayout(cnodes, cedges, res, db.Title, size, maxTitleW, ctx)
	var links []LinkInfo
	crossings := CollectCrossings(cnodes, cedges)

	var clusters, struckTitles, nodesOut strings.Builder
	var fills []Fill

	for i, view := range views {
		c := &cnodes[i]
		node := &view.node
		x, y := c.X, c.Y
		classes := StripDefaultClasses(node.CSSClasses)
		id := EscText(node.ID)

		if c.IsGroup && c.Parent < 0 && variant != nil {
			if custom, ok := variant.DrawGroup(c, &view.label, view.style, classes, id, rootDir, ctx.Theme, ctx.Icons); ok {
				if Paints(view.style.Shape) {
					if bounds, ok := variant.FilledBox(c, rootDir); ok {
						fills = append(fills, Fill{Bounds: bounds, Shape: view.style.Shape})
					}
				}
				clusters.WriteString(custom)
				continue
			}
		}

		if c.IsGroup {
			PushClusterFill(&fills, c, view.style.Shape)
			titleX := ClusterTitleX(c, view.label.Width, crossings, groupPad)
			titleY := y - c.H/2.0 + 8.0 + view.label.Height/2.0
			struck := TitleCrossed(c, view.label.Width, titleX, crossings)
			var titleFill string
			if struck {
				titleFill = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
			} else {
				titleFill = InkFill(view.style.Shape, view.style.Text, ctx.Theme, ctx.Theme.Muted())
			}
			titleAttrs := fmt.Sprintf(` class="pele-cluster-label"%s%s`, titleFill, view.style.Text)
			if struck {
				struckTitles.WriteString(StruckTitle(&view.label, titleX, titleY, titleAttrs, id, cnodes, i, ctx.Theme, ctx.Icons))
			}
			fillOp := ` fill-opacity="0.5"`
			if SetsFill(view.style.Shape) {
				fillOp = ""
			}
			labelPart := ""
			if !struck {
				labelPart = LabelSVG(&view.label, titleX, titleY, titleAttrs, ctx.Theme, ctx.Icons)
			}
			clusters.WriteString(fmt.Sprintf(
				`<g class="pele-cluster%s" data-id="%s"><rect %s fill="%s"%s stroke="%s"%s/>%s</g>`,
				classes, id, RectBox(x-c.W/2.0, y-c.H/2.0, c.W, c.H),
				ctx.Theme.SurfaceAlt(), fillOp, ctx.Theme.Border(), ctx.Theme.Rounded(view.style.Shape), labelPart,
			))
			continue
		}

		w, h := view.w, view.h
		inkStr := ""
		var inner string
		if node.Img != "" {
			aw := flowAssetSize(node.AssetWidth, 80.0)
			ah := flowAssetSize(node.AssetHeight, 80.0)
			top := -ah / 2.0
			if view.label.Height > 0 {
				if node.Pos == "t" {
					top = h/2.0 - ah
				} else {
					top = -h / 2.0
				}
			}
			safe := SafeURL(node.Img)
			if srcURL, ok := ImageURL(safe, ctx.Options); ok {
				par := "none"
				if node.Constraint == "on" {
					par = "xMidYMid meet"
				}
				inner = fmt.Sprintf(`<image href="%s" %s preserveAspectRatio="%s"/>`, Esc(srcURL), RectBox(-aw/2.0, top, aw, ah), par)
			}
		} else if node.Icon != "" {
			boxSz := flowAssetSize(node.AssetHeight, 48.0)
			top := -boxSz / 2.0
			if view.label.Height > 0 {
				if node.Pos == "t" {
					top = h/2.0 - boxSz
				} else {
					top = -h / 2.0
				}
			}
			var frame string
			switch node.Shape {
			case "icon":
				frame = ""
			case "iconCircle":
				frame = fmt.Sprintf(`<circle cy="%s" r="%s"%s%s/>`, Num(top+boxSz/2.0), Num(boxSz/2.0), shapeAttrs, view.style.Shape)
			default:
				rx := "0"
				if node.Shape == "iconRounded" {
					rx = "8"
				}
				frame = fmt.Sprintf(`<rect %s rx="%s"%s%s/>`, RectBox(-boxSz/2.0, top, boxSz, boxSz), rx, shapeAttrs, view.style.Shape)
			}
			glyph := boxSz * 0.6
			inner = frame + IconSVG(node.Icon, -glyph/2.0, top+(boxSz-glyph)/2.0, glyph, ctx.Icons)
		} else {
			shapeFull := shapeAttrs + view.style.Shape
			lineFull := lineAttrs + view.style.Line
			if ShapeFilled(view.shape) {
				inkStr = InkFill(view.style.Shape, view.style.Text, ctx.Theme, "")
			}
			inner = DrawShape(view.shape, w, h, shapeFull, lineFull, ctx.Theme)
		}

		text := LabelSVG(&view.label, 0, view.dy, fmt.Sprintf(` class="pele-label"%s%s`, inkStr, view.style.Text), ctx.Theme, ctx.Icons)
		body := WrapNodeInteractive(inner, text, NodeInteraction{
			ID: node.ID, Label: node.Label, Classes: classes, Tooltip: node.Tooltip, Link: node.Link, LinkTarget: node.LinkTarget,
		}, &links, ctx.Options)
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-shape-%s%s" data-id="%s" %s>%s</g>`,
			view.shapeName, classes, id, TranslateAttr(x, y), body))
	}

	var reach SideReach
	for i := range cedges {
		ce := &cedges[i]
		if ce.Src == ce.Dst || drawn[i].Thickness == "invisible" || len(ce.Route) < 6 {
			continue
		}
		reach.Add(ce.Src, EndSide(ce.Route, 0, &cnodes[ce.Src]), drawn[i].ArrowStart)
		reach.Add(ce.Dst, EndSide(ce.Route, len(ce.Route)-3, &cnodes[ce.Dst]), drawn[i].ArrowEnd)
	}

	var casings, edgesOut, labelsOut strings.Builder
	loopSeen := make(map[int]int)

	for i := range cedges {
		ce := &cedges[i]
		edge := drawn[i]
		label := &edgeLabels[i]
		style := ResolveEdgeStyle(nil, edge.Style)
		lineStyle := ""
		strokeOpt := ""
		textStyle := ""
		if style != nil {
			lineStyle = style.Line
			strokeOpt = style.Stroke
			textStyle = style.Text
		}
		if edge.Thickness != "invisible" {
			startType := edge.ArrowStart
			endType := edge.ArrowEnd
			var path EdgePath
			if ce.Src == ce.Dst {
				view := &views[ce.Src]
				k := loopSeen[ce.Src]
				loopSeen[ce.Src] = k + 1
				path = LoopPath(cnodes[ce.Src].X, cnodes[ce.Src].Y, view.w, view.h, k,
					FlowsSideways(cnodes, ce.Src, rootDir), flowLoopPad, MarkerTrim(endType),
					ce.LabelW, ce.LabelH, &ce.LabelX, &ce.LabelY)
			} else if len(ce.Route) >= 6 {
				route := make([]float64, len(ce.Route))
				copy(route, ce.Route)
				leaves := reach.Of(ce.Src, EndSide(route, 0, &cnodes[ce.Src]))
				arrives := reach.Of(ce.Dst, EndSide(route, len(route)-3, &cnodes[ce.Dst]))
				InsetRoute(route, 0, views[ce.Src].shape, views[ce.Src].w, views[ce.Src].h, &cnodes[ce.Src])
				InsetRoute(route, len(route)-3, views[ce.Dst].shape, views[ce.Dst].w, views[ce.Dst].h, &cnodes[ce.Dst])
				path = RoutePath(route, edge.Curve, MarkerTrim(startType), MarkerTrim(endType), &leaves, &arrives)
			}
			if path.D != "" {
				color, strokeOverride := ResolveEdgePaint(&path, []float64{path.SX, path.SY, path.EX, path.EY}, fills, lineStyle, strokeOpt, startType, endType, edge.Thickness == "thick", ctx.Theme, &casings)
				pathAttrs := ""
				switch edge.Thickness {
				case "thick":
					pathAttrs = ` stroke-width="2.5"`
				case "dotted":
					pathAttrs = ` stroke-dasharray="3 4"`
				}
				classes := FilterFlowEdgeClasses(strings.Join(edge.Classes, " "))
				bg := ctx.Theme.Bg()
				edgesOut.WriteString(fmt.Sprintf(
					`<g class="pele-edge%s" data-id="%s"%s%s><path d="%s"%s/>%s%s</g>`,
					classes, EscText(edge.ID), strokeOverride, lineStyle, path.D, pathAttrs,
					Marker(startType, path.SX, path.SY, path.SDX, path.SDY, color, bg),
					Marker(endType, path.EX, path.EY, path.EDX, path.EDY, color, bg),
				))
			}
		}
		if label.Width > 0 {
			labelsOut.WriteString(EdgeLabelSVG(edge.ID, label, ce.LabelX, ce.LabelY, textStyle, ctx.Theme, ctx.Icons))
		}
	}

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))
	PushGroup(&content, "pele-clusters", clusters.String())
	AppendEdgeLayers(&content, casings.String(), edgesOut.String(), struckTitles.String(), labelsOut.String(), &edgeSize, ctx.Theme)
	content.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))

	kind := "flowchart"
	if variant != nil {
		kind = variant.VariantDiagramType()
	}
	return ctx.Finish(kind, framed.Width, framed.Height, size, Accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, content.String(), links)
}

func compileFlowClasses(classes []string, defs map[string]*FlowClassDef) []string {
	var out []string
	for _, cls := range classes {
		if cd, ok := defs[cls]; ok {
			out = append(out, cd.Styles...)
			out = append(out, cd.TextStyles...)
		}
	}
	return out
}
