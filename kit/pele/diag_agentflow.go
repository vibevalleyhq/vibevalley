package pele

import (
	"fmt"
	"strings"
)

func registerDiag_agentflow() {
	RegisterBuiltin(FuncDiagramSpec{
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
