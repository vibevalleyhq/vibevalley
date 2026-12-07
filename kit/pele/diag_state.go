package pele

import (
	"fmt"
	"strings"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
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
		if arrowIdx := strings.Index(line, "-->"); arrowIdx >= 0 {
			left := strings.TrimSpace(line[:arrowIdx])
			rightFull := strings.TrimSpace(line[arrowIdx+3:])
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
