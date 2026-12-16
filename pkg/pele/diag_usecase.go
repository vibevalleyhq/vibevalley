package pele

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

func registerDiag_usecase() {
	RegisterBuiltin(FuncDiagramSpec{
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
	if kind == ucKindUsecase {
		shape = "ellipse"
	} else if kind == ucKindActor {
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
		return nil, fmt.Errorf("expected JSON object")
	}
	var rows [][2]string
	if err := ucReadJSONObj(dec, "", &rows); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected trailing JSON content")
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
			return fmt.Errorf("expected string key")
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

func parseUsecase(src, title string, origin *SourceMap) (*UsecaseModel, *PeleError) {
	m := &UsecaseModel{
		Title:     title,
		Direction: "TB",
		NodeByID:  map[string]*ucNode{},
		ClassDefs: map[string][]string{},
	}
	lines := strings.Split(src, "\n")
	var boundaryStack []string
	started := false
	noteIdx := 0

	curParent := func() string {
		if len(boundaryStack) == 0 {
			return ""
		}
		return boundaryStack[len(boundaryStack)-1]
	}

	for li := 0; li < len(lines); li++ {
		rawLine := lines[li]
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "usecase") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramUsecase, src, 0, "Expected usecase header", false, origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				m.AccTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
				m.AccDescr = v
			}
			continue
		}
		fields := strings.Fields(line)
		kw := strings.ToLower(fields[0])
		switch kw {
		case "title":
			m.Title = strings.TrimSpace(line[len(fields[0]):])
			continue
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
			continue
		case "end":
			if len(boundaryStack) > 0 {
				boundaryStack = boundaryStack[:len(boundaryStack)-1]
			}
			continue
		case "classdef":
			if len(fields) >= 3 {
				name := fields[1]
				rest := strings.TrimSpace(line[strings.Index(line, name)+len(name):])
				m.ClassDefs[name] = append(m.ClassDefs[name], strings.Split(rest, ",")...)
			}
			continue
		case "class":
			if len(fields) >= 3 {
				clsName := fields[len(fields)-1]
				idsPart := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line[len(fields[0]):]), clsName))
				for id := range strings.SplitSeq(idsPart, ",") {
					id = strings.TrimSpace(id)
					if n, ok := m.NodeByID[id]; ok {
						n.classes = append(n.classes, clsName)
					}
				}
			}
			continue
		case "style":
			if len(fields) >= 3 {
				id := fields[1]
				rest := strings.TrimSpace(line[strings.Index(line, id)+len(id):])
				if n, ok := m.NodeByID[id]; ok {
					n.styles = append(n.styles, strings.Split(rest, ",")...)
				}
			}
			continue
		case "actor":
			rest := strings.TrimSpace(line[len(fields[0]):])
			rest, cls := ucStripClassShorthand(rest)
			rest, meta := ucExtractMeta(rest)
			if id, lbl, _, ok := ucParseIDLabel(rest); ok {
				n := m.ensureNode(id, ucKindActor, curParent())
				n.kind = ucKindActor
				if n.shape == "" || n.shape == "ellipse" {
					n.shape = "normal"
				}
				n.label = lbl
				ucApplyMeta(n, meta)
				n.classes = append(n.classes, cls...)
			}
			continue
		case "systemboundary":
			rest := strings.TrimSpace(line[len(fields[0]):])
			rest, cls := ucStripClassShorthand(rest)
			rest, meta := ucExtractMeta(rest)
			if id, lbl, _, ok := ucParseIDLabel(rest); ok {
				n := m.ensureNode(id, ucKindBoundary, curParent())
				n.kind = ucKindBoundary
				n.shape = "rect"
				n.label = lbl
				ucApplyMeta(n, meta)
				n.classes = append(n.classes, cls...)
				boundaryStack = append(boundaryStack, id)
			}
			continue
		case "json":
			rest := strings.TrimSpace(line[len(fields[0]):])
			atIdx := strings.Index(rest, "@{")
			if atIdx <= 0 {
				return nil, SyntaxError(DiagramUsecase, src, 0, "Expected json id@{...}", false, origin)
			}
			id := strings.TrimSpace(rest[:atIdx])
			buf := strings.Builder{}
			buf.WriteString(rest[atIdx+1:]) // starts with '{'
			depth := strings.Count(rest[atIdx+1:], "{") - strings.Count(rest[atIdx+1:], "}")
			for depth > 0 && li+1 < len(lines) {
				li++
				buf.WriteByte('\n')
				buf.WriteString(lines[li])
				depth += strings.Count(lines[li], "{") - strings.Count(lines[li], "}")
			}
			rows, err := ucParseOrderedJSON(buf.String())
			if err != nil {
				return nil, NewPeleError(fmt.Sprintf("Invalid JSON object for %s: %v", id, err), ErrorSemantic).WithDiagramType(DiagramUsecase)
			}
			n := m.ensureNode(id, ucKindJSON, curParent())
			n.kind = ucKindJSON
			n.label = id
			n.jsonRows = rows
			continue
		case "note":
			rest := strings.TrimSpace(line[len(fields[0]):])
			target := ""
			if len(fields) >= 3 && strings.EqualFold(fields[1], "for") {
				target = fields[2]
				pos := strings.Index(rest, target)
				rest = strings.TrimSpace(rest[pos+len(target):])
			}
			noteID := fmt.Sprintf("note-%d", noteIdx)
			noteIdx++
			n := m.ensureNode(noteID, ucKindNote, curParent())
			n.kind = ucKindNote
			n.label = ucUnquote(rest)
			if target != "" {
				m.Edges = append(m.Edges, ucEdge{
					id: fmt.Sprintf("L-%s-%s-%d", noteID, target, len(m.Edges)), from: noteID, to: target,
					relType: "note", arrowStart: "none", arrowEnd: "none", dashed: true,
				})
			}
			continue
		}

		// Check relationship lines before standalone usecase declarations.
		if edge, matched, err := ucTryParseEdge(m, line, curParent()); err != nil {
			return nil, err
		} else if matched {
			m.Edges = append(m.Edges, edge)
			continue
		}

		// Standalone usecase declaration: id(label) or id[label]
		clean, cls := ucStripClassShorthand(line)
		clean, meta := ucExtractMeta(clean)
		if id, lbl, shape, ok := ucParseIDLabel(clean); ok && shape != "" {
			n := m.ensureNode(id, ucKindUsecase, curParent())
			n.kind = ucKindUsecase
			n.label = lbl
			n.shape = shape
			ucApplyMeta(n, meta)
			n.classes = append(n.classes, cls...)
		}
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
