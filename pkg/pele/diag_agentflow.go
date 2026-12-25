package pele

import (
	"fmt"
	"strings"
)

func registerDiag_agentflow() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramAgentflow,
		Section: "agentflow",
		Math:    true,
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
			return parseAgentflow(src, ctx)
		},
	})
}

type agentVertexKind uint8

const (
	agentKindTask agentVertexKind = iota
	agentKindTool
	agentKindAction
	agentKindInput
	agentKindRefdoc
	agentKindDecision
	agentKindConnector
)

type agentflowModel struct {
	Flow      *flowDb
	NodeKinds map[string]agentVertexKind
}

func (m *agentflowModel) DiagramType() DiagramType {
	return DiagramAgentflow
}

func (m *agentflowModel) HitGraph() extractedModelGraph {
	return m.Flow.HitGraph()
}

func (m *agentflowModel) Render(ctx *renderContext) (intRendered, *Error) {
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
	res := renderFlowchart(m.Flow, ctx, nil)
	res.SVG = strings.Replace(res.SVG, `class="pele pele-flowchart"`, `class="pele pele-agentflow"`, 1)
	res.SVG = strings.Replace(res.SVG, `aria-roledescription="flowchart"`, `aria-roledescription="agentflow"`, 1)
	return res, nil
}

func agentKindColorSlot(kind agentVertexKind) int {
	switch kind {
	case agentKindTool:
		return 0
	case agentKindTask:
		return 1
	case agentKindDecision:
		return 2
	case agentKindInput:
		return 3
	case agentKindRefdoc:
		return 4
	case agentKindConnector:
		return 5
	case agentKindAction:
		return 6
	default:
		return 1
	}
}

func agentKindShape(kind agentVertexKind) string {
	switch kind {
	case agentKindTool:
		return "hex"
	case agentKindAction:
		return "stadium"
	case agentKindInput:
		return "lean-r"
	case agentKindRefdoc:
		return "doc"
	case agentKindDecision:
		return "diam"
	case agentKindConnector:
		return "sm-circ"
	default:
		return "rounded"
	}
}

func parseAgentflow(src string, ctx *parseContext) (*agentflowModel, *Error) {
	// Preprocess agentflow-specific keywords (`agent`, `group`, `tool`, `action`, `input`, `refdoc`, `decision`, `task`, `connector`)
	// into flowchart-compatible statements while tracking semantic vertex kinds.
	kinds := make(map[string]agentVertexKind)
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
	return &agentflowModel{Flow: db, NodeKinds: kinds}, nil
}

func cutAgentVertexKeyword(line string) (agentVertexKind, string, bool) {
	kws := []struct {
		kw   string
		kind agentVertexKind
	}{
		{"tool", agentKindTool},
		{"action", agentKindAction},
		{"input", agentKindInput},
		{"refdoc", agentKindRefdoc},
		{"decision", agentKindDecision},
		{"connector", agentKindConnector},
		{"task", agentKindTask},
	}
	for _, item := range kws {
		if rest, ok := cutKeyword(line, item.kw); ok {
			return item.kind, rest, true
		}
	}
	return agentKindTask, "", false
}

func extractLeadingIdent(s string) string {
	i := 0
	for i < len(s) && (isWord(rune(s[i])) || s[i] == '-') {
		i++
	}
	return s[:i]
}
