package pele

import (
	"slices"
	"sync"
)

func registerDiag_flowchart() {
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
		if slices.Contains(sg.Nodes, id) {
			return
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
