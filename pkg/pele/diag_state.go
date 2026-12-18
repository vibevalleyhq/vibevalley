package pele

import (
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func registerDiag_state() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramState,
		Section: "state",
		Math:    true,
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseStateDiagram(src, ctx)
		},
	})
}

type StateModel struct {
	Flow *FlowDb
}

func (m *StateModel) DiagramType() DiagramType {
	return DiagramState
}

func (m *StateModel) HitGraph() ExtractedModelGraph {
	return m.Flow.HitGraph()
}

func (m *StateModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	res := RenderFlowchart(m.Flow, ctx, nil)
	res.SVG = strings.Replace(res.SVG, `class="pele pele-flowchart"`, `class="pele pele-state"`, 1)
	res.SVG = strings.Replace(res.SVG, `aria-roledescription="flowchart"`, `aria-roledescription="state"`, 1)
	return res, nil
}

func parseStateDiagram(src string, ctx *ParseContext) (*StateModel, *PeleError) {
	db := NewFlowDb(DiagramState, ctx.MaxEdges, true)
	db.Title = ctx.Title

	lines := strings.Split(src, "\n")
	started := false
	var sgStack []*FlowSubgraph
	startCount := 0
	endCount := 0
	noteCount := 0

	ensureStateNode := func(id string, isStart bool, isEnd bool) string {
		if id == "[*]" {
			if isStart {
				startCount++
				sid := fmt.Sprintf("__start_%d", startCount)
				n := db.ensureNode(sid)
				n.ShapeType = "sm-circ"
				n.Text = ""
				n.HasText = true
				db.addNodeToActiveSubgraph(sid, sgStack)
				return sid
			}
			endCount++
			eid := fmt.Sprintf("__end_%d", endCount)
			n := db.ensureNode(eid)
			n.ShapeType = "fr-circ"
			n.Text = ""
			n.HasText = true
			db.addNodeToActiveSubgraph(eid, sgStack)
			return eid
		}
		n := db.ensureNode(id)
		if n.ShapeType == "rect" {
			n.ShapeType = "rounded"
		}
		db.addNodeToActiveSubgraph(id, sgStack)
		return id
	}

	for li := 0; li < len(lines); li++ {
		line := strings.TrimSpace(lines[li])
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(line, "stateDiagram") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramState, src, 0, "Expected stateDiagram header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				db.AccTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
				db.AccDescr = v
			}
			continue
		}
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
		if rest, ok := cutKeyword(line, "classDef"); ok {
			parseClassDef(strings.TrimSpace(rest), db)
			continue
		}
		if rest, ok := cutKeyword(line, "class"); ok {
			parseClassAssign(strings.TrimSpace(rest), db)
			continue
		}
		if rest, ok := cutKeyword(line, "style"); ok {
			parseStyleStmt(strings.TrimSpace(rest), db)
			continue
		}
		if rest, ok := cutKeyword(line, "click"); ok {
			parseClickStmt(strings.TrimSpace(rest), db)
			continue
		}
		if line == "}" {
			if len(sgStack) > 0 {
				sgStack = sgStack[:len(sgStack)-1]
			}
			continue
		}
		if line == "--" {
			// Concurrent region separator inside composite state
			continue
		}
		// Note: `note right of S1 : text` or multi-line `note right of S1\n...\nend note`
		if rest, ok := cutKeywordCI(line, "note"); ok {
			noteRest := strings.TrimSpace(rest)
			lower := strings.ToLower(noteRest)
			if strings.HasPrefix(lower, "right of ") {
				noteRest = strings.TrimSpace(noteRest[9:])
			} else if strings.HasPrefix(lower, "left of ") {
				noteRest = strings.TrimSpace(noteRest[8:])
			}
			target, noteText, hasColon := strings.Cut(noteRest, ":")
			target = strings.TrimSpace(target)
			if !hasColon {
				var body []string
				for li+1 < len(lines) {
					li++
					nl := strings.TrimSpace(lines[li])
					if strings.EqualFold(nl, "end note") {
						break
					}
					body = append(body, nl)
				}
				noteText = strings.Join(body, "\n")
			}
			noteCount++
			nid := fmt.Sprintf("__note_%d", noteCount)
			n := db.ensureNode(nid)
			n.ShapeType = "notch-rect"
			n.Text = strings.TrimSpace(noteText)
			n.HasText = true
			db.addNodeToActiveSubgraph(nid, sgStack)
			if target != "" {
				ensureStateNode(target, false, false)
				db.Edges = append(db.Edges, &FlowEdge{
					ID:        fmt.Sprintf("state-note-%d", noteCount),
					Start:     target,
					End:       nid,
					Thickness: "dotted",
					MinLen:    1,
				})
			}
			continue
		}

		// State declaration: `state "Desc" as id {` or `state id <<fork>>` or `state id {`
		if rest, ok := cutKeyword(line, "state"); ok {
			rest = strings.TrimSpace(rest)
			opensBrace := strings.HasSuffix(rest, "{")
			if opensBrace {
				rest = strings.TrimSpace(strings.TrimSuffix(rest, "{"))
			}
			// Stereotypes <<fork>>, <<join>>, <<choice>>
			shapeOverride := ""
			for _, stereo := range []struct {
				pat   string
				shape string
			}{
				{"<<fork>>", "fork"},
				{"[[fork]]", "fork"},
				{"<<join>>", "fork"},
				{"[[join]]", "fork"},
				{"<<choice>>", "diam"},
				{"[[choice]]", "diam"},
			} {
				if strings.Contains(rest, stereo.pat) {
					shapeOverride = stereo.shape
					rest = strings.TrimSpace(strings.ReplaceAll(rest, stereo.pat, ""))
				}
			}
			id := rest
			desc := ""
			if strings.HasPrefix(rest, "\"") {
				if closeQ := strings.IndexByte(rest[1:], '"'); closeQ >= 0 {
					desc = rest[1 : 1+closeQ]
					after := strings.TrimSpace(rest[closeQ+2:])
					if asRest, ok := cutKeyword(after, "as"); ok {
						id = strings.TrimSpace(asRest)
					} else if after != "" {
						id = after
					} else {
						id = desc
					}
				}
			}
			if opensBrace {
				title := desc
				if title == "" {
					title = id
				}
				sg := &FlowSubgraph{ID: id, Title: title, LabelType: FlowLabelText}
				if len(sgStack) > 0 {
					sg.ParentID = sgStack[len(sgStack)-1].ID
				}
				db.Subgraphs = append(db.Subgraphs, sg)
				db.SubgraphByID[id] = sg
				sgStack = append(sgStack, sg)
			} else if id != "" {
				n := db.ensureNode(id)
				if shapeOverride != "" {
					n.ShapeType = shapeOverride
				} else {
					n.ShapeType = "rounded"
				}
				if desc != "" {
					n.Text = desc
					n.HasText = true
				}
				db.addNodeToActiveSubgraph(id, sgStack)
			}
			continue
		}

		// Transition: `A --> B : label`
		if before, after, ok := strings.Cut(line, "-->"); ok {
			left := strings.TrimSpace(before)
			rightFull := strings.TrimSpace(after)
			right, lbl, _ := strings.Cut(rightFull, ":")
			right = strings.TrimSpace(right)
			lbl = strings.TrimSpace(lbl)
			srcID := ensureStateNode(left, true, false)
			dstID := ensureStateNode(right, false, true)
			if len(db.Edges) >= db.MaxEdges {
				return nil, NewPeleError(fmt.Sprintf("Maximum number of edges (%d) exceeded.", db.MaxEdges), ErrorLimit).WithDiagramType(DiagramState)
			}
			db.Edges = append(db.Edges, &FlowEdge{
				ID:        fmt.Sprintf("state-edge-%d", len(db.Edges)),
				Start:     srcID,
				End:       dstID,
				ArrowEnd:  "arrow_point",
				Text:      lbl,
				Thickness: "normal",
				MinLen:    1,
			})
			continue
		}

		// State description: `StateId : description`
		if colon := strings.IndexByte(line, ':'); colon > 0 && !strings.Contains(line, ":::") {
			id := strings.TrimSpace(line[:colon])
			desc := strings.TrimSpace(line[colon+1:])
			n := db.ensureNode(id)
			n.ShapeType = "rounded"
			if n.HasText && n.Text != "" && n.Text != id {
				n.Text += "\n" + desc
			} else {
				n.Text = id + "\n" + desc
			}
			n.HasText = true
			db.addNodeToActiveSubgraph(id, sgStack)
			continue
		}

		// Standalone state ID (with optional :::class)
		idPart, clsPart, hasCls := strings.Cut(line, ":::")
		id := strings.TrimSpace(idPart)
		if id != "" {
			n := db.ensureNode(id)
			n.ShapeType = "rounded"
			if hasCls {
				n.Classes = append(n.Classes, strings.TrimSpace(clsPart))
			}
			db.addNodeToActiveSubgraph(id, sgStack)
		}
	}

	return &StateModel{Flow: db}, nil
}

func registerDiag_swimlane() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramSwimlane,
		Section: "swimlane",
		Math:    true,
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			db, err := parseFlowchart(src, ctx, DiagramSwimlane)
			if err != nil {
				return nil, err
			}
			return &SwimlaneModel{Flow: db}, nil
		},
	})
}

const defaultSwimlaneID = "__swimlane_default__"

type SwimlaneModel struct {
	Flow *FlowDb
}

func (m *SwimlaneModel) DiagramType() DiagramType {
	return DiagramSwimlane
}

func (m *SwimlaneModel) HitGraph() ExtractedModelGraph {
	return m.Flow.HitGraph()
}

func (m *SwimlaneModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return RenderFlowchart(m.Flow, ctx, &swimlaneFlowVariant), nil
}

var swimlaneFlowVariant = FlowVariant{
	DiagramType:  "swimlane",
	PrepareNodes: prepareSwimlaneNodes,
	LayoutGraph:  layoutSwimlaneGraph,
	DrawGroup:    drawSwimlaneGroup,
	FilledBox:    swimlaneFilledBox,
}

func prepareSwimlaneNodes(nodes *[]flowGraphNode) {
	loose := false
	for i := range *nodes {
		if (*nodes)[i].IsGroup {
			(*nodes)[i].Dir = ""
		} else if (*nodes)[i].ParentID == "" {
			loose = true
		}
	}
	if !loose {
		return
	}
	for i := range *nodes {
		if !(*nodes)[i].IsGroup && (*nodes)[i].ParentID == "" {
			(*nodes)[i].ParentID = defaultSwimlaneID
		}
	}
	*nodes = append(*nodes, flowGraphNode{
		ID:        defaultSwimlaneID,
		LabelType: FlowLabelText,
		Shape:     "rect",
		IsGroup:   true,
	})
}

func layoutSwimlaneGraph(cnodes []layout.CNode, cedges []layout.CEdge, dir layout.Dir, opt layout.LayeredOptions, tight bool) layout.CompoundResult {
	var pad *float64
	if tight {
		v := 12.0
		pad = &v
	}
	return layout.LaneLayout(cnodes, cedges, dir, opt, pad)
}

func drawSwimlaneGroup(c *layout.CNode, label *Label, style ResolvedStyle, classes, id string, dir layout.Dir, theme *SvgTheme, icons IconResolver) (string, bool) {
	left := c.X - c.W/2.0
	top := c.Y - c.H/2.0
	sideways := dir == layout.DirLR || dir == layout.DirRL
	cx := c.X
	cy := top + c.PadTop/2.0
	if sideways {
		cx = left + c.PadTop/2.0
		cy = c.Y
	}
	ink := InkFill(style.Shape, style.Text, theme, theme.Muted())
	text := LabelSVG(label, cx, cy, fmt.Sprintf(` class="pele-cluster-label"%s%s`, ink, style.Text), theme, icons)
	titlePart := text
	if sideways && text != "" {
		titlePart = fmt.Sprintf(`<g transform="rotate(-90 %s %s)">%s</g>`, Num(cx), Num(cy), text)
	}
	bandW := c.W
	bandH := c.PadTop
	if sideways {
		bandW = c.PadTop
		bandH = c.H
	}
	return fmt.Sprintf(
		`<g class="pele-cluster pele-lane%s" data-id="%s"><rect %s fill="none" stroke="%s"/><rect %s width="%s" height="%s" fill="%s" stroke="%s"%s/>%s</g>`,
		classes, id, RectBox(left, top, c.W, c.H), theme.Border(),
		XYAttrs(left, top), Num(bandW), Num(bandH), theme.SurfaceAlt(), theme.Border(), style.Shape, titlePart,
	), true
}

func swimlaneFilledBox(c *layout.CNode, dir layout.Dir) ([4]float64, bool) {
	left := c.X - c.W/2.0
	top := c.Y - c.H/2.0
	if dir == layout.DirLR || dir == layout.DirRL {
		return [4]float64{left, top, left + c.PadTop, top + c.H}, true
	}
	return [4]float64{left, top, left + c.W, top + c.PadTop}, true
}

func registerDiag_agentflow() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramAgentflow,
		Section: "agentflow",
		Math:    true,
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseAgentflow(src, ctx)
		},
	})
}

type AgentVertexKind uint8

const (
	AgentKindTask AgentVertexKind = iota
	AgentKindTool
	AgentKindAction
	AgentKindInput
	AgentKindRefdoc
	AgentKindDecision
	AgentKindConnector
)

type AgentflowModel struct {
	Flow      *FlowDb
	NodeKinds map[string]AgentVertexKind
}

func (m *AgentflowModel) DiagramType() DiagramType {
	return DiagramAgentflow
}

func (m *AgentflowModel) HitGraph() ExtractedModelGraph {
	return m.Flow.HitGraph()
}

func (m *AgentflowModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	// Apply semantic series colors to typed agent nodes before delegating to flowchart renderer.
	for _, n := range m.Flow.Nodes {
		if len(n.Styles) > 0 {
			continue
		}
		if kind, ok := m.NodeKinds[n.ID]; ok {
			slot := agentKindColorSlot(kind)
			col := ctx.Theme.SeriesColor(slot, ctx.Palette)
			n.Styles = append(n.Styles, fmt.Sprintf("stroke:%s", col), "stroke-width:1.8")
		}
	}
	res := RenderFlowchart(m.Flow, ctx, nil)
	res.SVG = strings.Replace(res.SVG, `class="pele pele-flowchart"`, `class="pele pele-agentflow"`, 1)
	res.SVG = strings.Replace(res.SVG, `aria-roledescription="flowchart"`, `aria-roledescription="agentflow"`, 1)
	return res, nil
}

func agentKindColorSlot(kind AgentVertexKind) int {
	switch kind {
	case AgentKindTool:
		return 0
	case AgentKindTask:
		return 1
	case AgentKindDecision:
		return 2
	case AgentKindInput:
		return 3
	case AgentKindRefdoc:
		return 4
	case AgentKindConnector:
		return 5
	case AgentKindAction:
		return 6
	default:
		return 1
	}
}

func agentKindShape(kind AgentVertexKind) string {
	switch kind {
	case AgentKindTool:
		return "hex"
	case AgentKindAction:
		return "stadium"
	case AgentKindInput:
		return "lean-r"
	case AgentKindRefdoc:
		return "doc"
	case AgentKindDecision:
		return "diam"
	case AgentKindConnector:
		return "sm-circ"
	default:
		return "rounded"
	}
}

func parseAgentflow(src string, ctx *ParseContext) (*AgentflowModel, *PeleError) {
	// Preprocess agentflow-specific keywords (`agent`, `group`, `tool`, `action`, `input`, `refdoc`, `decision`, `task`, `connector`)
	// into flowchart-compatible statements while tracking semantic vertex kinds.
	kinds := make(map[string]AgentVertexKind)
	var rewritten strings.Builder
	lines := strings.Split(src, "\n")
	headerDone := false

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if !headerDone && (strings.HasPrefix(line, "agentflow-beta") || strings.HasPrefix(line, "agentflow")) {
			headerDone = true
			fields := strings.Fields(line)
			dir := "TD"
			if len(fields) >= 2 {
				if d := normalizeFlowDir(fields[1]); d != "" {
					dir = d
				}
			}
			rewritten.WriteString("flowchart " + dir + "\n")
			continue
		}
		// `agent id [Title]` or `group id [Title]` -> `subgraph id [Title]`
		if rest, ok := cutKeyword(line, "agent"); ok {
			rewritten.WriteString("subgraph " + rest + "\n")
			continue
		}
		if rest, ok := cutKeyword(line, "group"); ok {
			rewritten.WriteString("subgraph " + rest + "\n")
			continue
		}
		// Typed vertex keyword prefixes: `tool T1["Search"]`, `decision D1{Check}`, etc.
		if kind, rest, ok := cutAgentVertexKeyword(line); ok {
			id := extractLeadingIdent(strings.TrimSpace(rest))
			if id != "" {
				kinds[id] = kind
			}
			rewritten.WriteString(rest + "\n")
			continue
		}
		rewritten.WriteString(raw + "\n")
	}

	db, err := parseFlowchart(rewritten.String(), ctx, DiagramAgentflow)
	if err != nil {
		return nil, err
	}
	for id, kind := range kinds {
		if n, ok := db.NodeByID[id]; ok && n.ShapeType == "rect" {
			n.ShapeType = agentKindShape(kind)
		}
	}
	return &AgentflowModel{Flow: db, NodeKinds: kinds}, nil
}

func cutAgentVertexKeyword(line string) (AgentVertexKind, string, bool) {
	kws := []struct {
		kw   string
		kind AgentVertexKind
	}{
		{"tool", AgentKindTool},
		{"action", AgentKindAction},
		{"input", AgentKindInput},
		{"refdoc", AgentKindRefdoc},
		{"decision", AgentKindDecision},
		{"connector", AgentKindConnector},
		{"task", AgentKindTask},
	}
	for _, item := range kws {
		if rest, ok := cutKeyword(line, item.kw); ok {
			return item.kind, rest, true
		}
	}
	return AgentKindTask, "", false
}

func extractLeadingIdent(s string) string {
	i := 0
	for i < len(s) && (IsWord(rune(s[i])) || s[i] == '-') {
		i++
	}
	return s[:i]
}

func registerDiag_eventmodeling() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramEventModeling,
		Section: "eventmodeling",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseEventModelingModel(src, ctx)
		},
	})
}

type emBox struct {
	id       string
	frame    string // tf | rf
	kind     string // ui | cmd | evt | rmo | pcr
	entity   string
	name     string
	props    string
	dataRef  string
	targets  []string
	colIndex int
}

type emNote struct {
	targetID string
	body     string
}

type emGWT struct {
	targetID string
	given    []string
	when     []string
	then     []string
}

type eventModelingModel struct {
	title, accTitle, accDescr string
	entities                  []string
	boxes                     []*emBox
	byID                      map[string]*emBox
	dataBlocks                map[string]string
	notes                     []emNote
	gwts                      []*emGWT
}

func (m *eventModelingModel) DiagramType() DiagramType { return DiagramEventModeling }

func emStripBlockComments(src string) string {
	var out strings.Builder
	for i := 0; i < len(src); {
		if i+1 < len(src) && src[i] == '/' && src[i+1] == '*' {
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				break
			}
			// Preserve newlines for clean line scanning
			for _, ch := range src[i : i+2+end+2] {
				if ch == '\n' {
					out.WriteByte('\n')
				}
			}
			i += end + 4
			continue
		}
		out.WriteByte(src[i])
		i++
	}
	return out.String()
}

func parseEventModelingModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	clean := emStripBlockComments(src)
	m := &eventModelingModel{
		title:      ctx.Title,
		byID:       map[string]*emBox{},
		dataBlocks: map[string]string{},
	}

	lines := strings.Split(clean, "\n")
	started := false
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "eventmodeling") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramEventModeling, src, 0, "Expected eventmodeling header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
				m.accDescr = v
			}
			continue
		}

		fields := strings.Fields(line)
		kw := strings.ToLower(fields[0])
		switch kw {
		case "title":
			m.title = strings.Trim(strings.TrimSpace(line[len(fields[0]):]), `"`)
		case "entity":
			if len(fields) >= 2 && !slices.Contains(m.entities, fields[1]) {
				m.entities = append(m.entities, fields[1])
			}
		case "data":
			// `data Name [`lang`] { ... }`
			if len(fields) >= 2 {
				name := fields[1]
				var body strings.Builder
				if _, afterRaw, ok := strings.Cut(line, "{"); ok {
					after := strings.TrimSpace(afterRaw)
					if before, ok := strings.CutSuffix(after, "}"); ok {
						body.WriteString(strings.TrimSpace(before))
					} else {
						if after != "" {
							body.WriteString(after + "\n")
						}
						for i+1 < len(lines) {
							i++
							ln := strings.TrimSpace(lines[i])
							if ln == "}" {
								break
							}
							body.WriteString(ln + "\n")
						}
					}
				}
				m.dataBlocks[name] = strings.TrimSpace(body.String())
			}
		case "note":
			if len(fields) >= 2 {
				target := fields[1]
				var body strings.Builder
				if _, afterRaw, ok := strings.Cut(line, "{"); ok {
					after := strings.TrimSpace(afterRaw)
					if before, ok := strings.CutSuffix(after, "}"); ok {
						body.WriteString(strings.TrimSpace(before))
					} else {
						if after != "" {
							body.WriteString(after + "\n")
						}
						for i+1 < len(lines) {
							i++
							ln := strings.TrimSpace(lines[i])
							if ln == "}" {
								break
							}
							body.WriteString(ln + " ")
						}
					}
				}
				m.notes = append(m.notes, emNote{targetID: target, body: strings.TrimSpace(body.String())})
			}
		case "gwt":
			target := ""
			if len(fields) >= 2 {
				target = fields[1]
			}
			spec := &emGWT{targetID: target}
			for i+1 < len(lines) {
				next := strings.TrimSpace(lines[i+1])
				if next == "" {
					break
				}
				nf := strings.Fields(next)
				nkw := strings.ToLower(nf[0])
				if nkw == "given" || nkw == "when" || nkw == "then" {
					rest := strings.TrimSpace(next[len(nf[0]):])
					switch nkw {
					case "given":
						spec.given = append(spec.given, rest)
					case "when":
						spec.when = append(spec.when, rest)
					case "then":
						spec.then = append(spec.then, rest)
					}
					i++
					continue
				}
				break
			}
			m.gwts = append(m.gwts, spec)
		case "tf", "rf":
			if len(fields) < 3 {
				continue
			}
			id := fields[1]
			if _, dup := m.byID[id]; dup {
				return nil, NewPeleError("duplicate event modeling id: "+id, ErrorSemantic).WithDiagramType(DiagramEventModeling)
			}
			// Extract inline `{ props }` and `[[DataRef]]` before splitting tokens
			rest := strings.TrimSpace(line[strings.Index(line, id)+len(id):])
			props := ""
			if lb := strings.Index(rest, "{"); lb >= 0 {
				if rb := strings.LastIndex(rest, "}"); rb > lb {
					props = strings.TrimSpace(rest[lb+1 : rb])
					rest = strings.TrimSpace(rest[:lb] + " " + rest[rb+1:])
				}
			}
			dataRef := ""
			if lb := strings.Index(rest, "[["); lb >= 0 {
				if rb := strings.Index(rest[lb+2:], "]]"); rb >= 0 {
					dataRef = strings.TrimSpace(rest[lb+2 : lb+2+rb])
					rest = strings.TrimSpace(rest[:lb] + " " + rest[lb+2+rb+2:])
				}
			}
			// Split `->> target` relations
			parts := strings.Split(rest, "->>")
			headFields := strings.Fields(strings.TrimSpace(parts[0]))
			kind := "evt"
			rawName := ""
			if len(headFields) >= 2 {
				k := strings.ToLower(headFields[0])
				switch k {
				case "ui", "cmd", "evt", "rmo", "pcr":
					kind = k
					rawName = strings.Join(headFields[1:], " ")
				default:
					rawName = strings.Join(headFields, " ")
				}
			} else if len(headFields) == 1 {
				rawName = headFields[0]
			}
			entity, name := "", rawName
			if e, n, ok := strings.Cut(rawName, "."); ok {
				entity, name = e, n
			}
			var targets []string
			for _, p := range parts[1:] {
				for tf := range strings.FieldsSeq(p) {
					targets = append(targets, tf)
				}
			}
			box := &emBox{
				id:       id,
				frame:    kw,
				kind:     kind,
				entity:   entity,
				name:     name,
				props:    props,
				dataRef:  dataRef,
				targets:  targets,
				colIndex: len(m.boxes),
			}
			m.boxes = append(m.boxes, box)
			m.byID[id] = box
		}
	}
	if !started {
		return nil, SyntaxError(DiagramEventModeling, src, 0, "Expected eventmodeling header", false, ctx.Origin)
	}
	return m, nil
}

func emLaneForKind(kind string) (row int, label string) {
	switch kind {
	case "ui":
		return 0, "UI / Wireframes"
	case "cmd", "pcr":
		return 1, "Commands / Processors"
	case "rmo":
		return 2, "Read Models"
	default:
		return 3, "Domain Events"
	}
}

func emColorForKind(ctx *RenderContext, kind string) string {
	switch kind {
	case "ui":
		return ctx.Theme.Surface()
	case "cmd":
		return ctx.Theme.SeriesColor(0, ctx.Palette)
	case "evt":
		return ctx.Theme.SeriesColor(1, ctx.Palette)
	case "rmo":
		return ctx.Theme.SeriesColor(2, ctx.Palette)
	default:
		return ctx.Theme.SeriesColor(3, ctx.Palette)
	}
}

func (m *eventModelingModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.82
	pad := spOptFloat(ctx.Options.Padding, 16.0)

	laneLabels := []string{"UI / Wireframes", "Commands / Processors", "Read Models", "Domain Events"}
	laneLabelW := 136.0
	colW, colGap := 132.0, 28.0
	rowH := 78.0
	cols := max(1, len(m.boxes))

	gridX := pad + laneLabelW
	gridY := pad
	gridW := float64(cols)*colW + float64(cols-1)*colGap + 24.0
	gridH := float64(len(laneLabels)) * rowH

	type boxPos struct {
		x, y, w, h float64
	}
	posByID := make(map[string]boxPos, len(m.boxes))
	for i, b := range m.boxes {
		laneRow, _ := emLaneForKind(b.kind)
		bx := gridX + 12.0 + float64(i)*(colW+colGap)
		by := gridY + float64(laneRow)*rowH + 13.0
		posByID[b.id] = boxPos{x: bx, y: by, w: colW, h: rowH - 26.0}
	}

	// Extra height below swimlanes for notes & Given / When / Then specs
	extraY := gridY + gridH + 18.0
	extraH := 0.0
	if len(m.notes) > 0 {
		extraH += float64(len(m.notes))*36.0 + 12.0
	}
	if len(m.gwts) > 0 {
		for _, g := range m.gwts {
			linesCount := 1 + len(g.given) + len(g.when) + len(g.then)
			extraH += float64(linesCount)*18.0 + 24.0
		}
	}

	totalW := pad + laneLabelW + gridW + pad
	totalH := extraY + extraH + pad

	var out strings.Builder
	// Swimlane rows
	for r, lbl := range laneLabels {
		ry := gridY + float64(r)*rowH
		bg := ctx.Theme.Surface()
		if r%2 == 1 {
			bg = ctx.Theme.Bg()
		}
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" fill="%s" stroke="%s" stroke-width="1"/>`,
			Num(pad), Num(ry), Num(laneLabelW+gridW), Num(rowH), bg, ctx.Theme.Border()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="600" fill="%s" dominant-baseline="central">%s</text>`,
			Num(pad+10), Num(ry+rowH/2.0), Num(small), ctx.Theme.Muted(), EscText(lbl)))
	}

	// Relations (drawn under boxes)
	for _, b := range m.boxes {
		srcPos := posByID[b.id]
		for _, tid := range b.targets {
			dstPos, ok := posByID[tid]
			if !ok {
				continue
			}
			sx, sy := srcPos.x+srcPos.w/2.0, srcPos.y+srcPos.h/2.0
			ex, ey := dstPos.x+dstPos.w/2.0, dstPos.y+dstPos.h/2.0
			if ex < sx {
				sx = srcPos.x
				ex = dstPos.x + dstPos.w
			} else if ex > sx {
				sx = srcPos.x + srcPos.w
				ex = dstPos.x
			}
			mx := (sx + ex) / 2.0
			pathD := fmt.Sprintf("M %s %s C %s %s, %s %s, %s %s",
				Num(sx), Num(sy), Num(mx), Num(sy), Num(mx), Num(ey), Num(ex), Num(ey))
			out.WriteString(fmt.Sprintf(`<path d="%s" fill="none" stroke="%s" stroke-width="1.5"/>%s`,
				pathD, ctx.Theme.Line(), Marker("arrow", ex, ey, ex-mx, 0, ctx.Theme.Line(), ctx.Theme.Bg())))
		}
	}

	// Boxes
	for _, b := range m.boxes {
		p := posByID[b.id]
		fill := emColorForKind(ctx, b.kind)
		out.WriteString(fmt.Sprintf(`<g class="pele-em-box pele-em-%s" data-id="%s">`, EscText(b.kind), EscText(b.id)))
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" fill-opacity="0.28" stroke="%s" stroke-width="1.5"/>`,
			Num(p.x), Num(p.y), Num(p.w), Num(p.h), fill, ctx.Theme.Border()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">%s · %s</text>`,
			Num(p.x+8), Num(p.y+15), Num(small*0.85), ctx.Theme.Muted(), EscText(b.id), EscText(strings.ToUpper(b.kind))))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="600" fill="%s">%s</text>`,
			Num(p.x+8), Num(p.y+33), Num(small), ctx.Theme.Fg(), EscText(b.name)))
		if b.dataRef != "" {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">[%s]</text>`,
				Num(p.x+8), Num(p.y+46), Num(small*0.78), ctx.Theme.Accent(), EscText(b.dataRef)))
		}
		out.WriteString(`</g>`)
	}

	// Notes & Given / When / Then cards
	cy := extraY
	for _, n := range m.notes {
		out.WriteString(fmt.Sprintf(`<g class="pele-em-note"><rect x="%s" y="%s" width="%s" height="28" rx="4" fill="%s" stroke="%s" stroke-dasharray="4 2"/>`,
			Num(pad), Num(cy), Num(laneLabelW+gridW), ctx.Theme.Surface(), ctx.Theme.Border()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s" dominant-baseline="central">Note (%s): %s</text></g>`,
			Num(pad+10), Num(cy+14), Num(small), ctx.Theme.Fg(), EscText(n.targetID), EscText(n.body)))
		cy += 36.0
	}
	for _, g := range m.gwts {
		rows := 1 + len(g.given) + len(g.when) + len(g.then)
		h := float64(rows)*18.0 + 16.0
		out.WriteString(fmt.Sprintf(`<g class="pele-em-gwt"><rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" stroke="%s"/>`,
			Num(pad), Num(cy), Num(laneLabelW+gridW), Num(h), ctx.Theme.Surface(), ctx.Theme.Border()))
		ty := cy + 18.0
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="700" fill="%s">Given / When / Then (%s)</text>`,
			Num(pad+10), Num(ty), Num(small), ctx.Theme.Fg(), EscText(g.targetID)))
		ty += 18.0
		for _, s := range g.given {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">Given %s</text>`, Num(pad+18), Num(ty), Num(small*0.92), ctx.Theme.Muted(), EscText(s)))
			ty += 18.0
		}
		for _, s := range g.when {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">When %s</text>`, Num(pad+18), Num(ty), Num(small*0.92), ctx.Theme.Fg(), EscText(s)))
			ty += 18.0
		}
		for _, s := range g.then {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">Then %s</text>`, Num(pad+18), Num(ty), Num(small*0.92), ctx.Theme.Accent(), EscText(s)))
			ty += 18.0
		}
		out.WriteString(`</g>`)
		cy += h + 10.0
	}

	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("eventmodeling", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
