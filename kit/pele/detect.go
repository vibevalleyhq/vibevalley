package pele

import "strings"

// DiagramType enumerates all 33 supported Mermaid diagram families.
type DiagramType int

const (
	DiagramFlowchart DiagramType = iota
	DiagramSequence
	DiagramClass
	DiagramState
	DiagramEr
	DiagramPie
	DiagramGantt
	DiagramGitGraph
	DiagramMindmap
	DiagramTimeline
	DiagramJourney
	DiagramXyChart
	DiagramQuadrantChart
	DiagramRequirement
	DiagramC4
	DiagramSankey
	DiagramBlock
	DiagramPacket
	DiagramKanban
	DiagramArchitecture
	DiagramRadar
	DiagramTreemap
	DiagramInfo
	DiagramAgentflow
	DiagramUsecase
	DiagramRailroad
	DiagramTreeView
	DiagramVenn
	DiagramCynefin
	DiagramWardley
	DiagramSwimlane
	DiagramIshikawa
	DiagramEventModeling
)

func (d DiagramType) String() string {
	switch d {
	case DiagramFlowchart:
		return "flowchart"
	case DiagramSequence:
		return "sequence"
	case DiagramClass:
		return "class"
	case DiagramState:
		return "state"
	case DiagramEr:
		return "er"
	case DiagramPie:
		return "pie"
	case DiagramGantt:
		return "gantt"
	case DiagramGitGraph:
		return "gitGraph"
	case DiagramMindmap:
		return "mindmap"
	case DiagramTimeline:
		return "timeline"
	case DiagramJourney:
		return "journey"
	case DiagramXyChart:
		return "xychart"
	case DiagramQuadrantChart:
		return "quadrantChart"
	case DiagramRequirement:
		return "requirement"
	case DiagramC4:
		return "c4"
	case DiagramSankey:
		return "sankey"
	case DiagramBlock:
		return "block"
	case DiagramPacket:
		return "packet"
	case DiagramKanban:
		return "kanban"
	case DiagramArchitecture:
		return "architecture"
	case DiagramRadar:
		return "radar"
	case DiagramTreemap:
		return "treemap"
	case DiagramInfo:
		return "info"
	case DiagramAgentflow:
		return "agentflow"
	case DiagramUsecase:
		return "usecase"
	case DiagramRailroad:
		return "railroad"
	case DiagramTreeView:
		return "treeView"
	case DiagramVenn:
		return "venn"
	case DiagramCynefin:
		return "cynefin"
	case DiagramWardley:
		return "wardley"
	case DiagramSwimlane:
		return "swimlane"
	case DiagramIshikawa:
		return "ishikawa"
	case DiagramEventModeling:
		return "eventmodeling"
	default:
		return "unknown"
	}
}

// MermaidType preserves the specific Mermaid syntax variant detected.
type MermaidType int

const (
	MermaidFlowchartElk MermaidType = iota
	MermaidFlowchartV2
	MermaidMindmap
	MermaidArchitecture
	MermaidAgentflow
	MermaidC4
	MermaidKanban
	MermaidClassDiagram
	MermaidEr
	MermaidGantt
	MermaidInfo
	MermaidPie
	MermaidRequirement
	MermaidSequence
	MermaidSwimlane
	MermaidTimeline
	MermaidGitGraph
	MermaidStateDiagram
	MermaidJourney
	MermaidQuadrantChart
	MermaidSankey
	MermaidPacket
	MermaidXyChart
	MermaidBlock
	MermaidEventModeling
	MermaidTreeView
	MermaidRadar
	MermaidIshikawa
	MermaidTreemap
	MermaidRailroad
	MermaidRailroadEbnf
	MermaidRailroadAbnf
	MermaidRailroadPeg
	MermaidVenn
	MermaidWardley
	MermaidCynefin
	MermaidUsecase
)

func (m MermaidType) String() string {
	switch m {
	case MermaidFlowchartElk:
		return "flowchart-elk"
	case MermaidFlowchartV2:
		return "flowchart-v2"
	case MermaidMindmap:
		return "mindmap"
	case MermaidArchitecture:
		return "architecture"
	case MermaidAgentflow:
		return "agentflow"
	case MermaidC4:
		return "c4"
	case MermaidKanban:
		return "kanban"
	case MermaidClassDiagram:
		return "classDiagram"
	case MermaidEr:
		return "er"
	case MermaidGantt:
		return "gantt"
	case MermaidInfo:
		return "info"
	case MermaidPie:
		return "pie"
	case MermaidRequirement:
		return "requirement"
	case MermaidSequence:
		return "sequence"
	case MermaidSwimlane:
		return "swimlane"
	case MermaidTimeline:
		return "timeline"
	case MermaidGitGraph:
		return "gitGraph"
	case MermaidStateDiagram:
		return "stateDiagram"
	case MermaidJourney:
		return "journey"
	case MermaidQuadrantChart:
		return "quadrantChart"
	case MermaidSankey:
		return "sankey"
	case MermaidPacket:
		return "packet"
	case MermaidXyChart:
		return "xychart"
	case MermaidBlock:
		return "block"
	case MermaidEventModeling:
		return "eventmodeling"
	case MermaidTreeView:
		return "treeView"
	case MermaidRadar:
		return "radar"
	case MermaidIshikawa:
		return "ishikawa"
	case MermaidTreemap:
		return "treemap"
	case MermaidRailroad:
		return "railroad"
	case MermaidRailroadEbnf:
		return "railroadEbnf"
	case MermaidRailroadAbnf:
		return "railroadAbnf"
	case MermaidRailroadPeg:
		return "railroadPeg"
	case MermaidVenn:
		return "venn"
	case MermaidWardley:
		return "wardley"
	case MermaidCynefin:
		return "cynefin"
	case MermaidUsecase:
		return "usecase"
	default:
		return "unknown"
	}
}

type Detected struct {
	DiagramType DiagramType
	MermaidType MermaidType
}

func startsWithWord(s, prefix string) bool {
	if !strings.HasPrefix(s, prefix) {
		return false
	}
	return len(s) == len(prefix) || !IsWord(rune(s[len(prefix)]))
}

func startsWithASCIICI(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func startsWithWordCI(s, prefix string) bool {
	if !startsWithASCIICI(s, prefix) {
		return false
	}
	return len(s) == len(prefix) || !IsWord(rune(s[len(prefix)]))
}

// DetectDiagram runs Mermaid's detectors in registration order so the first match wins.
func DetectDiagram(cleaned string) (Detected, bool) {
	s := strings.TrimLeftFunc(cleaned, IsSpace)
	if strings.HasPrefix(s, "flowchart-elk") {
		return Detected{DiagramFlowchart, MermaidFlowchartElk}, true
	}
	if strings.HasPrefix(s, "mindmap") {
		return Detected{DiagramMindmap, MermaidMindmap}, true
	}
	if strings.HasPrefix(s, "architecture") {
		return Detected{DiagramArchitecture, MermaidArchitecture}, true
	}
	if startsWithWord(s, "agentflow-beta") || startsWithWord(s, "agentflow") {
		return Detected{DiagramAgentflow, MermaidAgentflow}, true
	}
	if strings.HasPrefix(s, "C4Context") || strings.HasPrefix(s, "C4Container") ||
		strings.HasPrefix(s, "C4Component") || strings.HasPrefix(s, "C4Dynamic") ||
		strings.HasPrefix(s, "C4Deployment") {
		return Detected{DiagramC4, MermaidC4}, true
	}
	if strings.HasPrefix(s, "kanban") {
		return Detected{DiagramKanban, MermaidKanban}, true
	}
	if strings.HasPrefix(s, "classDiagram") {
		return Detected{DiagramClass, MermaidClassDiagram}, true
	}
	if strings.HasPrefix(s, "erDiagram") {
		return Detected{DiagramEr, MermaidEr}, true
	}
	if strings.HasPrefix(s, "gantt") {
		return Detected{DiagramGantt, MermaidGantt}, true
	}
	if strings.HasPrefix(s, "info") {
		return Detected{DiagramInfo, MermaidInfo}, true
	}
	if strings.HasPrefix(s, "pie") {
		return Detected{DiagramPie, MermaidPie}, true
	}
	if strings.HasPrefix(s, "requirement") {
		return Detected{DiagramRequirement, MermaidRequirement}, true
	}
	if strings.HasPrefix(s, "sequenceDiagram") {
		return Detected{DiagramSequence, MermaidSequence}, true
	}
	if startsWithWord(s, "swimlane-beta") || startsWithWord(s, "swimlane") {
		return Detected{DiagramSwimlane, MermaidSwimlane}, true
	}
	if strings.HasPrefix(s, "graph") || strings.HasPrefix(s, "flowchart") {
		return Detected{DiagramFlowchart, MermaidFlowchartV2}, true
	}
	if strings.HasPrefix(s, "timeline") {
		return Detected{DiagramTimeline, MermaidTimeline}, true
	}
	if strings.HasPrefix(s, "gitGraph") {
		return Detected{DiagramGitGraph, MermaidGitGraph}, true
	}
	if strings.HasPrefix(s, "stateDiagram") {
		return Detected{DiagramState, MermaidStateDiagram}, true
	}
	if strings.HasPrefix(s, "journey") {
		return Detected{DiagramJourney, MermaidJourney}, true
	}
	if strings.HasPrefix(s, "quadrantChart") {
		return Detected{DiagramQuadrantChart, MermaidQuadrantChart}, true
	}
	if strings.HasPrefix(s, "sankey") {
		return Detected{DiagramSankey, MermaidSankey}, true
	}
	if strings.HasPrefix(s, "packet") {
		return Detected{DiagramPacket, MermaidPacket}, true
	}
	if strings.HasPrefix(s, "xychart") {
		return Detected{DiagramXyChart, MermaidXyChart}, true
	}
	if strings.HasPrefix(s, "block") {
		return Detected{DiagramBlock, MermaidBlock}, true
	}
	if strings.HasPrefix(s, "eventmodeling") {
		return Detected{DiagramEventModeling, MermaidEventModeling}, true
	}
	if strings.HasPrefix(s, "treeView-beta") || strings.HasPrefix(s, "treeView") {
		return Detected{DiagramTreeView, MermaidTreeView}, true
	}
	if strings.HasPrefix(s, "radar-beta") || strings.HasPrefix(s, "radar") {
		return Detected{DiagramRadar, MermaidRadar}, true
	}
	if startsWithWordCI(s, "ishikawa-beta") || startsWithWordCI(s, "ishikawa") {
		return Detected{DiagramIshikawa, MermaidIshikawa}, true
	}
	if strings.HasPrefix(s, "treemap") {
		return Detected{DiagramTreemap, MermaidTreemap}, true
	}
	if startsWithASCIICI(s, "railroad-ebnf-beta") {
		return Detected{DiagramRailroad, MermaidRailroadEbnf}, true
	}
	if startsWithASCIICI(s, "railroad-abnf-beta") {
		return Detected{DiagramRailroad, MermaidRailroadAbnf}, true
	}
	if startsWithASCIICI(s, "railroad-peg-beta") {
		return Detected{DiagramRailroad, MermaidRailroadPeg}, true
	}
	if startsWithASCIICI(s, "railroad-beta") || startsWithWordCI(s, "railroad") {
		return Detected{DiagramRailroad, MermaidRailroad}, true
	}
	if strings.HasPrefix(s, "venn-beta") || startsWithWord(s, "venn") {
		return Detected{DiagramVenn, MermaidVenn}, true
	}
	if startsWithASCIICI(s, "wardley-beta") || startsWithWordCI(s, "wardley") {
		return Detected{DiagramWardley, MermaidWardley}, true
	}
	if rest, ok := strings.CutPrefix(s, "cynefin-beta"); ok {
		if rest == "" || strings.HasPrefix(rest, ":") || isFirstRuneSpace(rest) {
			return Detected{DiagramCynefin, MermaidCynefin}, true
		}
	}
	if rest, ok := strings.CutPrefix(s, "usecase-beta"); ok {
		if rest == "" || isFirstRuneSpace(rest) {
			return Detected{DiagramUsecase, MermaidUsecase}, true
		}
	}
	return Detected{}, false
}

func isFirstRuneSpace(s string) bool {
	for _, r := range s {
		return IsSpace(r)
	}
	return false
}

// Detect returns the detected DiagramType for cleaned Mermaid text.
func Detect(cleaned string) (DiagramType, bool) {
	d, ok := DetectDiagram(cleaned)
	return d.DiagramType, ok
}
