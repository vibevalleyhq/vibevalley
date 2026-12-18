package pele

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func registerDiag_usecase() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramUsecase,
		Section: "usecase",
		Math:    true,
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseUsecase(src, ctx.Title, ctx.Origin)
		},
	})
}

type ucNodeKind uint8

const (
	ucKindUsecase ucNodeKind = iota
	ucKindActor
	ucKindBoundary
	ucKindJSON
	ucKindNote
)

type ucNode struct {
	id         string
	kind       ucNodeKind
	label      string
	parentID   string
	shape      string // ellipse|rect for usecase; normal|hollow|awesome|icon for actor; rect|package for boundary
	business   bool
	stereotype string
	classes    []string
	styles     []string
	jsonRows   [][2]string
}

type ucEdge struct {
	id         string
	from       string
	to         string
	relType    string // association|include|extend|generalization|note
	label      string
	arrowStart string // none|arrow_point|arrow_circle|arrow_cross
	arrowEnd   string // none|arrow_point|arrow_circle|arrow_cross|generalization
	dashed     bool
}

type UsecaseModel struct {
	Title     string
	AccTitle  string
	AccDescr  string
	Direction string
	Nodes     []*ucNode
	NodeByID  map[string]*ucNode
	Edges     []ucEdge
	ClassDefs map[string][]string
}

func (m *UsecaseModel) DiagramType() DiagramType { return DiagramUsecase }

func (m *UsecaseModel) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(m.Nodes))
	for _, n := range m.Nodes {
		if n.kind == ucKindBoundary {
			continue
		}
		nodes[n.id] = ModelNodeMeta{ID: n.id, Label: n.label}
	}
	edges := make([]ModelEdgeMeta, 0, len(m.Edges))
	for _, e := range m.Edges {
		edges = append(edges, ModelEdgeMeta{ID: e.id, FromID: e.from, ToID: e.to, Label: e.label})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func (m *UsecaseModel) ensureNode(id string, kind ucNodeKind, parentID string) *ucNode {
	if existing, ok := m.NodeByID[id]; ok {
		if existing.parentID == "" && parentID != "" && existing.id != parentID {
			existing.parentID = parentID
		}
		return existing
	}
	shape := "rect"
	switch kind {
	case ucKindUsecase:
		shape = "ellipse"
	case ucKindActor:
		shape = "normal"
	}
	n := &ucNode{id: id, kind: kind, label: id, parentID: parentID, shape: shape}
	m.NodeByID[id] = n
	m.Nodes = append(m.Nodes, n)
	return n
}

func ucUnquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '`' && s[len(s)-1] == '`')) {
		return s[1 : len(s)-1]
	}
	return s
}

func ucExtractMeta(s string) (rest string, meta map[string]string) {
	idx := strings.Index(s, "@{")
	if idx < 0 {
		return strings.TrimSpace(s), nil
	}
	end := strings.LastIndex(s, "}")
	if end <= idx {
		return strings.TrimSpace(s), nil
	}
	meta = map[string]string{}
	inner := s[idx+2 : end]
	for part := range strings.SplitSeq(inner, ",") {
		k, v, ok := strings.Cut(part, ":")
		if ok {
			meta[strings.TrimSpace(k)] = ucUnquote(v)
		}
	}
	return strings.TrimSpace(s[:idx] + " " + s[end+1:]), meta
}

func ucStripClassShorthand(s string) (string, []string) {
	var cls []string
	if idx := strings.Index(s, ":::"); idx >= 0 {
		rest := strings.TrimSpace(s[idx+3:])
		if c := strings.Fields(rest); len(c) > 0 {
			cls = append(cls, strings.Split(c[0], ",")...)
		}
		s = strings.TrimSpace(s[:idx])
	}
	return s, cls
}

func ucParseIDLabel(s string) (id, label, shape string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", "", false
	}
	if idx := strings.IndexAny(s, "(["); idx > 0 {
		closeCh, sh := byte(')'), "ellipse"
		if s[idx] == '[' {
			closeCh, sh = ']', "rect"
		}
		if end := strings.LastIndexByte(s, closeCh); end > idx {
			id = strings.TrimSpace(s[:idx])
			if label = ucUnquote(s[idx+1 : end]); label == "" {
				label = id
			}
			return id, label, sh, id != ""
		}
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return "", "", "", false
	}
	if len(fields) >= 3 && strings.EqualFold(fields[1], "as") {
		return fields[0], ucUnquote(strings.Join(fields[2:], " ")), "", true
	}
	return fields[0], fields[0], "", true
}

func ucParseOrderedJSON(raw string) ([][2]string, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("expected JSON object")
	}
	var rows [][2]string
	if err := ucReadJSONObj(dec, "", &rows); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("unexpected trailing JSON content")
	}
	return rows, nil
}

func ucReadJSONObj(dec *json.Decoder, prefix string, rows *[][2]string) error {
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		key, ok := kt.(string)
		if !ok {
			return errors.New("expected string key")
		}
		fullKey := key
		if prefix != "" {
			fullKey = prefix + "." + key
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return err
		}
		trimmed := bytes.TrimSpace(val)
		if len(trimmed) > 0 && trimmed[0] == '{' {
			sub := json.NewDecoder(bytes.NewReader(trimmed))
			sub.UseNumber()
			_, _ = sub.Token()
			if err := ucReadJSONObj(sub, fullKey, rows); err != nil {
				return err
			}
		} else {
			*rows = append(*rows, [2]string{fullKey, ucFormatJSONVal(trimmed)})
		}
	}
	_, err := dec.Token() // closing '}'
	return err
}

func ucFormatJSONVal(raw []byte) string {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return string(raw)
	}
	switch x := v.(type) {
	case string:
		return `"` + x + `"`
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			b, _ := json.Marshal(item)
			parts[i] = string(b)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	default:
		return string(raw)
	}
}

func ucApplyMeta(n *ucNode, meta map[string]string) {
	if v := meta["type"]; v != "" {
		n.shape = strings.ToLower(v)
	}
	if v := meta["shape"]; v != "" {
		n.shape = strings.ToLower(v)
	}
	if strings.EqualFold(meta["business"], "true") {
		n.business = true
	}
	if v := meta["stereotype"]; v != "" {
		n.stereotype = v
	}
	if v := meta["label"]; v != "" {
		n.label = v
	}
}

type ucArrowSpec struct {
	tok        string
	relType    string
	arrowStart string
	arrowEnd   string
	dashed     bool
}

var ucArrows = []ucArrowSpec{
	{"..>", "include", "none", "arrow_point", true},
	{"--|", "generalization", "none", "generalization", false},
	{"-->", "association", "none", "arrow_point", false},
	{"<--", "association", "arrow_point", "none", false},
	{"--o", "association", "none", "arrow_circle", false},
	{"o--", "association", "arrow_circle", "none", false},
	{"--x", "association", "none", "arrow_cross", false},
	{"x--", "association", "arrow_cross", "none", false},
	{"---", "association", "none", "none", false},
}

type usecaseParser struct {
	m             *UsecaseModel
	src           string
	origin        *SourceMap
	boundaryStack []string
	noteIdx       int
}

func (p *usecaseParser) curParent() string {
	if len(p.boundaryStack) == 0 {
		return ""
	}
	return p.boundaryStack[len(p.boundaryStack)-1]
}

func (p *usecaseParser) handleMeta(line string, fields []string) bool {
	m := p.m
	switch strings.ToLower(fields[0]) {
	case "title":
		m.Title = strings.TrimSpace(line[len(fields[0]):])
	case "direction":
		if len(fields) >= 2 {
			d := strings.ToUpper(fields[1])
			if d == "TD" {
				d = "TB"
			}
			if d == "TB" || d == "BT" || d == "LR" || d == "RL" {
				m.Direction = d
			}
		}
	case "end":
		if len(p.boundaryStack) > 0 {
			p.boundaryStack = p.boundaryStack[:len(p.boundaryStack)-1]
		}
	case "classdef":
		if len(fields) >= 3 {
			name := fields[1]
			rest := strings.TrimSpace(line[strings.Index(line, name)+len(name):])
			m.ClassDefs[name] = append(m.ClassDefs[name], strings.Split(rest, ",")...)
		}
	case "class":
		if len(fields) >= 3 {
			clsName := fields[len(fields)-1]
			idsPart := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line[len(fields[0]):]), clsName))
			for id := range strings.SplitSeq(idsPart, ",") {
				if n, ok := m.NodeByID[strings.TrimSpace(id)]; ok {
					n.classes = append(n.classes, clsName)
				}
			}
		}
	case "style":
		if len(fields) >= 3 {
			id := fields[1]
			rest := strings.TrimSpace(line[strings.Index(line, id)+len(id):])
			if n, ok := m.NodeByID[id]; ok {
				n.styles = append(n.styles, strings.Split(rest, ",")...)
			}
		}
	default:
		return false
	}
	return true
}

func (p *usecaseParser) addShapedNode(rest string, kind ucNodeKind, shape string) string {
	rest, cls := ucStripClassShorthand(rest)
	rest, meta := ucExtractMeta(rest)
	id, lbl, _, ok := ucParseIDLabel(rest)
	if !ok {
		return ""
	}
	n := p.m.ensureNode(id, kind, p.curParent())
	n.kind = kind
	if shape != "" {
		n.shape = shape
	} else if n.shape == "" || n.shape == "ellipse" {
		n.shape = "normal"
	}
	n.label = lbl
	ucApplyMeta(n, meta)
	n.classes = append(n.classes, cls...)
	return id
}

func (p *usecaseParser) handleJSONLine(rest string, lines []string, li int) (int, *PeleError) {
	atIdx := strings.Index(rest, "@{")
	if atIdx <= 0 {
		return li, SyntaxError(DiagramUsecase, p.src, 0, "Expected json id@{...}", false, p.origin)
	}
	id := strings.TrimSpace(rest[:atIdx])
	var buf strings.Builder
	buf.WriteString(rest[atIdx+1:])
	depth := strings.Count(rest[atIdx+1:], "{") - strings.Count(rest[atIdx+1:], "}")
	for depth > 0 && li+1 < len(lines) {
		li++
		buf.WriteByte('\n')
		buf.WriteString(lines[li])
		depth += strings.Count(lines[li], "{") - strings.Count(lines[li], "}")
	}
	rows, err := ucParseOrderedJSON(buf.String())
	if err != nil {
		return li, NewPeleError(fmt.Sprintf("Invalid JSON object for %s: %v", id, err), ErrorSemantic).WithDiagramType(DiagramUsecase)
	}
	n := p.m.ensureNode(id, ucKindJSON, p.curParent())
	n.kind = ucKindJSON
	n.label = id
	n.jsonRows = rows
	return li, nil
}

func (p *usecaseParser) handleNoteLine(rest string, fields []string) {
	target := ""
	if len(fields) >= 3 && strings.EqualFold(fields[1], "for") {
		target = fields[2]
		pos := strings.Index(rest, target)
		rest = strings.TrimSpace(rest[pos+len(target):])
	}
	noteID := fmt.Sprintf("note-%d", p.noteIdx)
	p.noteIdx++
	n := p.m.ensureNode(noteID, ucKindNote, p.curParent())
	n.kind = ucKindNote
	n.label = ucUnquote(rest)
	if target != "" {
		p.m.Edges = append(p.m.Edges, ucEdge{
			id: fmt.Sprintf("L-%s-%s-%d", noteID, target, len(p.m.Edges)), from: noteID, to: target,
			relType: "note", arrowStart: "none", arrowEnd: "none", dashed: true,
		})
	}
}

func (p *usecaseParser) handleLine(line string, lines []string, li int) (int, *PeleError) {
	m := p.m
	if strings.HasPrefix(line, "accTitle") {
		if v := AccTitleValue(line); v != "" {
			m.AccTitle = v
		}
		return li, nil
	}
	if strings.HasPrefix(line, "accDescr") {
		if v := AccDescrValue(line); v != "" {
			m.AccDescr = v
		}
		return li, nil
	}
	fields := strings.Fields(line)
	kw := strings.ToLower(fields[0])
	if p.handleMeta(line, fields) {
		return li, nil
	}
	rest := strings.TrimSpace(line[len(fields[0]):])
	switch kw {
	case "actor":
		p.addShapedNode(rest, ucKindActor, "")
	case "systemboundary":
		if id := p.addShapedNode(rest, ucKindBoundary, "rect"); id != "" {
			p.boundaryStack = append(p.boundaryStack, id)
		}
	case "json":
		return p.handleJSONLine(rest, lines, li)
	case "note":
		p.handleNoteLine(rest, fields)
	default:
		if edge, matched, err := ucTryParseEdge(m, line, p.curParent()); err != nil {
			return li, err
		} else if matched {
			m.Edges = append(m.Edges, edge)
			return li, nil
		}
		clean, cls := ucStripClassShorthand(line)
		clean, meta := ucExtractMeta(clean)
		if id, lbl, shape, ok := ucParseIDLabel(clean); ok && shape != "" {
			n := m.ensureNode(id, ucKindUsecase, p.curParent())
			n.kind = ucKindUsecase
			n.label = lbl
			n.shape = shape
			ucApplyMeta(n, meta)
			n.classes = append(n.classes, cls...)
		}
	}
	return li, nil
}

func parseUsecase(src, title string, origin *SourceMap) (*UsecaseModel, *PeleError) {
	m := &UsecaseModel{
		Title:     title,
		Direction: "TB",
		NodeByID:  map[string]*ucNode{},
		ClassDefs: map[string][]string{},
	}
	p := &usecaseParser{m: m, src: src, origin: origin}
	lines := strings.Split(src, "\n")
	started := false

	for li := 0; li < len(lines); li++ {
		line := strings.TrimSpace(lines[li])
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "usecase") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramUsecase, src, 0, "Expected usecase header", false, origin)
		}
		nextLi, err := p.handleLine(line, lines, li)
		if err != nil {
			return nil, err
		}
		li = nextLi
	}
	if !started {
		return nil, SyntaxError(DiagramUsecase, src, 0, "Expected usecase header", false, origin)
	}
	return m, nil
}

func ucTryParseEdge(m *UsecaseModel, line, parentID string) (ucEdge, bool, *PeleError) {
	// Generalization: a --|> b
	if lhs, rhs, ok := strings.Cut(line, "--|>"); ok {
		return ucBuildEdge(m, lhs, rhs, ucArrowSpec{"--|>", "generalization", "none", "generalization", false}, parentID)
	}
	for _, spec := range ucArrows {
		if spec.tok == "--|" {
			continue
		}
		if lhs, rhs, ok := strings.Cut(line, spec.tok); ok {
			return ucBuildEdge(m, lhs, rhs, spec, parentID)
		}
	}
	return ucEdge{}, false, nil
}

func ucBuildEdge(m *UsecaseModel, lhs, rhs string, spec ucArrowSpec, parentID string) (ucEdge, bool, *PeleError) {
	fromID := strings.TrimSpace(lhs)
	rhs = strings.TrimSpace(rhs)
	label := ""
	toID := rhs
	relType := spec.relType

	if spec.tok == "..>" {
		// Supports `a ..> : include b` / `a ..> : extend b` and `a ..> b : <<include>>`
		if strings.HasPrefix(rhs, ":") {
			parts := strings.Fields(strings.TrimSpace(rhs[1:]))
			if len(parts) >= 2 {
				rel := strings.ToLower(parts[0])
				if rel == "include" || rel == "extend" {
					relType = rel
					label = "«" + rel + "»"
					toID = parts[1]
				}
			}
		} else if t, l, ok := strings.Cut(rhs, ":"); ok {
			toID = strings.TrimSpace(t)
			l = strings.TrimSpace(l)
			low := strings.ToLower(strings.Trim(l, "<>«» "))
			if low == "include" || low == "extend" {
				relType = low
				label = "«" + low + "»"
			} else {
				label = ucUnquote(l)
			}
		}
	} else if t, l, ok := strings.Cut(rhs, ":"); ok {
		toID = strings.TrimSpace(t)
		label = ucUnquote(l)
	}

	if fromID == "" || toID == "" {
		return ucEdge{}, false, nil
	}
	fromNode := m.ensureNode(fromID, ucKindUsecase, parentID)
	toNode := m.ensureNode(toID, ucKindUsecase, parentID)

	if relType == "include" || relType == "extend" {
		if fromNode.kind != ucKindUsecase || toNode.kind != ucKindUsecase {
			return ucEdge{}, false, NewPeleError(fmt.Sprintf("%s relationship must connect two use cases (%s -> %s)", relType, fromID, toID), ErrorSemantic).WithDiagramType(DiagramUsecase)
		}
	}
	if relType == "generalization" && fromNode.kind != toNode.kind {
		return ucEdge{}, false, NewPeleError(fmt.Sprintf("generalization must connect nodes of the same kind (%s -> %s)", fromID, toID), ErrorSemantic).WithDiagramType(DiagramUsecase)
	}

	return ucEdge{
		id:         fmt.Sprintf("L-%s-%s-%d", fromID, toID, len(m.Edges)),
		from:       fromID,
		to:         toID,
		relType:    relType,
		label:      label,
		arrowStart: spec.arrowStart,
		arrowEnd:   spec.arrowEnd,
		dashed:     spec.dashed,
	}, true, nil
}

func (m *UsecaseModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return drawUsecase(m, ctx), nil
}

func ucDir(s string) layout.Dir {
	switch s {
	case "BT":
		return layout.DirBT
	case "LR":
		return layout.DirLR
	case "RL":
		return layout.DirRL
	}
	return layout.DirTB
}

func ucMarkerSVG(kind string, x, y, dx, dy float64, color, bg string) string {
	if kind == "generalization" {
		nx, ny, bx, by := -dy, dx, x-dx*10.0, y-dy*10.0
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%sZ" fill="%s" stroke="%s"/>`, Num(x), Num(y), Num(bx+nx*5), Num(by+ny*5), Num(bx-nx*5), Num(by-ny*5), bg, color)
	}
	return Marker(kind, x, y, dx, dy, color, "none")
}

func ucMarkerTrim(kind string) float64 {
	if kind == "generalization" {
		return 10.0
	}
	return MarkerTrim(kind)
}

func drawUsecase(m *UsecaseModel, ctx *RenderContext) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	small := math.Round(size * 0.84)
	tiny := math.Round(size * 0.78)
	rootDir := ucDir(m.Direction)

	index := make(map[string]int, len(m.Nodes))
	cnodes := make([]layout.CNode, len(m.Nodes))
	labels := make([]Label, len(m.Nodes))
	styles := make([]ResolvedStyle, len(m.Nodes))

	for i, n := range m.Nodes {
		index[n.id] = i
		var rawStyles []string
		for _, c := range n.classes {
			rawStyles = append(rawStyles, m.ClassDefs[c]...)
		}
		rawStyles = append(rawStyles, n.styles...)
		styles[i] = ResolveStyle(rawStyles)

		lblSize := size
		if n.kind == ucKindNote {
			lblSize = small
		}
		lbl := LayoutLabel(n.label, false, ctx.Measurer, lblSize, 220.0, TextStyleNone, nil, nil)
		labels[i] = lbl

		switch n.kind {
		case ucKindBoundary:
			cnodes[i] = GroupCNode(nil, 24.0, math.Max(34.0, lbl.Height+18.0), 20.0, math.Max(120.0, lbl.Width+32.0))
		case ucKindActor:
			w := math.Max(64.0, lbl.Width+16.0)
			h := 56.0 + lbl.Height + 10.0
			cnodes[i] = layout.NewCNode(w, h, -1)
		case ucKindJSON:
			maxK, maxV := 40.0, 40.0
			for _, row := range n.jsonRows {
				maxK = math.Max(maxK, ctx.Measurer.Width(row[0], small, TextStyleBold))
				maxV = math.Max(maxV, ctx.Measurer.Width(row[1], small, TextStyleNone))
			}
			w := math.Max(lbl.Width+24.0, maxK+maxV+36.0)
			h := 28.0 + float64(max(len(n.jsonRows), 1))*20.0 + 10.0
			cnodes[i] = layout.NewCNode(w, h, -1)
		case ucKindNote:
			cnodes[i] = layout.NewCNode(math.Max(90.0, lbl.Width+28.0), math.Max(36.0, lbl.Height+20.0), -1)
		default: // usecase
			w := math.Max(110.0, lbl.Width+36.0)
			h := math.Max(48.0, lbl.Height+24.0)
			if n.shape == "ellipse" {
				w = math.Max(120.0, lbl.Width*1.28+32.0)
				h = math.Max(52.0, lbl.Height*1.35+22.0)
			}
			cnodes[i] = layout.NewCNode(w, h, -1)
		}
	}
	for i, n := range m.Nodes {
		if n.parentID != "" {
			if pIdx, ok := index[n.parentID]; ok && pIdx != i {
				cnodes[i].Parent = int32(pIdx)
			}
		}
	}

	cedges := make([]layout.CEdge, 0, len(m.Edges))
	drawnEdges := make([]ucEdge, 0, len(m.Edges))
	edgeLabels := make([]Label, 0, len(m.Edges))
	for _, e := range m.Edges {
		src, ok1 := index[e.from]
		dst, ok2 := index[e.to]
		if !ok1 || !ok2 {
			continue
		}
		var lbl Label
		if e.label != "" {
			lbl = LayoutLabel(e.label, false, ctx.Measurer, small, 200.0, TextStyleNone, nil, nil)
		}
		lw, lh := 0.0, 0.0
		if lbl.Width > 0 {
			lw, lh = lbl.Width+12.0, lbl.Height+4.0
		}
		drawnEdges = append(drawnEdges, e)
		edgeLabels = append(edgeLabels, lbl)
		cedges = append(cedges, layout.NewCEdge(src, dst, 1, lw, lh))
	}

	nodeSep, rankSep := 40.0, 56.0
	if ctx.Config != nil {
		nodeSep = ctx.Config.SectionFloatPos("usecase", "nodeSpacing", nodeSep, 2000.0)
		rankSep = ctx.Config.SectionFloatPos("usecase", "rankSpacing", rankSep, 2000.0)
	}
	res := layout.CompoundLayout(cnodes, cedges, rootDir, layout.LayeredOptions{
		NodeSep: nodeSep, EdgeSep: 16.0, RankSep: rankSep, PortSep: 20.0,
	})
	framed := FrameCompoundLayout(cnodes, cedges, res, m.Title, size, 4000.0, ctx)

	var clusters, nodesOut, edgesOut, labelsOut strings.Builder
	bg := ctx.Theme.Bg()
	surface := ctx.Theme.Surface()
	surfaceAlt := ctx.Theme.SurfaceAlt()
	border := ctx.Theme.Border()
	lineCol := ctx.Theme.Line()

	for i, n := range m.Nodes {
		c := &cnodes[i]
		lbl := &labels[i]
		st := styles[i]
		shapeAttrs := fmt.Sprintf(` fill="%s" stroke="%s"`, surface, border)
		color := InkFill(st.Shape, st.Text, ctx.Theme, "")
		idAttr := EscText(n.id)

		switch n.kind {
		case ucKindBoundary:
			x, y := c.X-c.W/2.0, c.Y-c.H/2.0
			fmt.Fprintf(&clusters, `<g class="pele-cluster pele-boundary" data-id="%s"><rect %s fill="%s" stroke="%s" stroke-dasharray="4 3"%s/>%s</g>`,
				idAttr, RectBox(x, y, c.W, c.H), surfaceAlt, border, st.Shape,
				LabelSVG(lbl, x+12.0+lbl.Width/2.0, y+14.0+lbl.Height/2.0, fmt.Sprintf(` class="pele-label" font-weight="%s"%s`, ctx.Theme.HeadingWeight(), color), ctx.Theme, ctx.Icons))
		case ucKindActor:
			top := -c.H / 2.0
			headFill := surface
			if n.shape == "awesome" {
				headFill = ctx.Theme.Accent()
			}
			body := fmt.Sprintf(
				`<circle cx="0" cy="%s" r="9" fill="%s" stroke="%s" stroke-width="1.5"%s/>`+
					`<path d="M0,%sV%sM-14,%sH14M0,%sL-11,%sM0,%sL11,%s" fill="none" stroke="%s" stroke-width="1.5" stroke-linecap="round"/>`,
				Num(top+12), headFill, border, st.Shape,
				Num(top+21), Num(top+40), Num(top+27), Num(top+40), Num(top+52), Num(top+40), Num(top+52), border,
			)
			body += LabelSVG(lbl, 0, c.H/2.0-lbl.Height/2.0-2.0, ` class="pele-label"`+color+st.Text, ctx.Theme, ctx.Icons)
			fmt.Fprintf(&nodesOut, `<g class="pele-node pele-actor" data-id="%s" %s>%s</g>`, idAttr, TranslateAttr(c.X, c.Y), body)
		case ucKindJSON:
			x, y := -c.W/2.0, -c.H/2.0
			headH := 26.0
			var rows strings.Builder
			for ri, row := range n.jsonRows {
				ry := y + headH + 14.0 + float64(ri)*20.0
				fmt.Fprintf(&rows, `<text x="%s" y="%s" font-weight="%s" font-size="%s">%s</text><text x="%s" y="%s" font-size="%s" text-anchor="end">%s</text>`,
					Num(x+10), Num(ry), ctx.Theme.BoldWeight(), Num(small), EscText(row[0]),
					Num(x+c.W-10), Num(ry), Num(small), EscText(row[1]))
			}
			body := fmt.Sprintf(`<rect %s%s/><line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>%s%s`,
				RectBox(x, y, c.W, c.H), ctx.Theme.Rounded(shapeAttrs+st.Shape),
				Num(x), Num(y+headH), Num(x+c.W), Num(y+headH), border,
				LabelSVG(lbl, 0, y+headH/2.0, fmt.Sprintf(` class="pele-label" font-weight="%s"%s`, ctx.Theme.HeadingWeight(), color), ctx.Theme, ctx.Icons),
				rows.String(),
			)
			fmt.Fprintf(&nodesOut, `<g class="pele-node pele-json" data-id="%s" %s>%s</g>`, idAttr, TranslateAttr(c.X, c.Y), body)
		case ucKindNote:
			r, b, fold := c.W/2.0, c.H/2.0, 10.0
			body := fmt.Sprintf(`<path d="M%s,%sH%sL%s,%sV%sH%sZ" fill="%s" stroke="%s"%s/><path d="M%s,%sV%sH%s" fill="none" stroke="%s"/>%s`,
				Num(-r), Num(-b), Num(r-fold), Num(r), Num(fold-b), Num(b), Num(-r), surfaceAlt, border, st.Shape,
				Num(r-fold), Num(-b), Num(fold-b), Num(r), border,
				LabelSVG(lbl, 0, 0, fmt.Sprintf(` class="pele-label" font-size="%s"%s%s`, Num(small), color, st.Text), ctx.Theme, ctx.Icons),
			)
			fmt.Fprintf(&nodesOut, `<g class="pele-node pele-note" data-id="%s" %s>%s</g>`, idAttr, TranslateAttr(c.X, c.Y), body)
		default:
			var outline string
			if n.shape == "ellipse" {
				outline = fmt.Sprintf(`<ellipse rx="%s" ry="%s"%s%s/>`, Num(c.W/2.0), Num(c.H/2.0), shapeAttrs, st.Shape)
				if n.business {
					outline += fmt.Sprintf(`<line class="pele-business" x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>`,
						Num(c.W/2.0-14), Num(c.H/2.0-8), Num(c.W/2.0-6), Num(-c.H/2.0+8), border)
				}
			} else {
				outline = fmt.Sprintf(`<rect %s%s/>`, RectBox(-c.W/2.0, -c.H/2.0, c.W, c.H), ctx.Theme.Rounded(shapeAttrs+st.Shape))
			}
			var stereo string
			if n.stereotype != "" {
				stLbl := LayoutLabel("«"+n.stereotype+"»", false, ctx.Measurer, tiny, c.W-12, TextStyleNone, nil, nil)
				stereo = LabelSVG(&stLbl, 0, -lbl.Height/2.0-4.0, fmt.Sprintf(` class="pele-stereotype" font-size="%s" fill="%s"`, Num(tiny), ctx.Theme.Muted()), ctx.Theme, ctx.Icons)
			}
			body := outline + stereo + LabelSVG(lbl, 0, 0, ` class="pele-label"`+color+st.Text, ctx.Theme, ctx.Icons)
			fmt.Fprintf(&nodesOut, `<g class="pele-node pele-usecase" data-id="%s" %s>%s</g>`, idAttr, TranslateAttr(c.X, c.Y), body)
		}
	}

	for i := range cedges {
		ce, e, lbl := &cedges[i], drawnEdges[i], &edgeLabels[i]
		if len(ce.Route) < 6 {
			continue
		}
		path := RoutePath(ce.Route, "", ucMarkerTrim(e.arrowStart), ucMarkerTrim(e.arrowEnd), nil, nil)
		dash := ""
		if e.dashed {
			dash = ` stroke-dasharray="5 4"`
		}
		marks := ucMarkerSVG(e.arrowStart, path.SX, path.SY, path.SDX, path.SDY, lineCol, bg) +
			ucMarkerSVG(e.arrowEnd, path.EX, path.EY, path.EDX, path.EDY, lineCol, bg)
		fmt.Fprintf(&edgesOut, `<g class="pele-edge pele-%s" data-id="%s"><path d="%s"%s/>%s</g>`, e.relType, EscText(e.id), path.D, dash, marks)
		if lbl.Width > 0 {
			fill := ""
			if e.relType == "include" || e.relType == "extend" {
				fill = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
			}
			labelsOut.WriteString(EdgeLabelSVG(e.id, lbl, ce.LabelX, ce.LabelY, fill, ctx.Theme, ctx.Icons))
		}
	}
	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))
	PushGroup(&content, "pele-clusters", clusters.String())
	AppendEdgeLayers(&content, "", edgesOut.String(), "", labelsOut.String(), &small, ctx.Theme)
	fmt.Fprintf(&content, `<g class="pele-nodes">%s</g>`, nodesOut.String())
	return ctx.Finish("usecase", framed.Width, framed.Height, size, Accessible{AccTitle: m.AccTitle, AccDescr: m.AccDescr}, content.String(), nil)
}
