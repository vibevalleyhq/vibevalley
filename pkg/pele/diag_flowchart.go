package pele

import (
	"slices"
	"sync"
)

func registerDiag_flowchart() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramFlowchart,
		Section: "flowchart",
		Math:    true,
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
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

func canonicalFlowShape(name string) string {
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

type flowLabelType uint8

const (
	flowLabelText flowLabelType = iota
	flowLabelString
	flowLabelMarkdown
)

type flowNode struct {
	ID          string
	Text        string
	HasText     bool
	LabelType   flowLabelType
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

type flowEdge struct {
	ID              string
	Start           string
	End             string
	ArrowStart      string
	ArrowEnd        string
	Text            string
	LabelType       flowLabelType
	Thickness       string // "normal", "thick", "dotted", "invisible"
	MinLen          int32
	Style           []string
	Classes         []string
	Curve           string
	IsUserDefinedID bool
}

type flowClassDef struct {
	ID         string
	Styles     []string
	TextStyles []string
}

type flowSubgraph struct {
	ID        string
	Title     string
	Nodes     []string
	Classes   []string
	Styles    []string
	Dir       string
	LabelType flowLabelType
	ParentID  string
}

type flowDb struct {
	diagType         DiagramType
	Direction        string
	Title            string
	AccTitle         string
	AccDescr         string
	Nodes            []*flowNode
	NodeByID         map[string]*flowNode
	Edges            []*flowEdge
	Subgraphs        []*flowSubgraph
	SubgraphByID     map[string]*flowSubgraph
	ClassDefs        map[string]*flowClassDef
	DefaultLinkStyle []string
	LinkStyles       map[int][]string
	MaxEdges         int
	InheritDir       bool
}

func newFlowDb(dt DiagramType, maxEdges int, inheritDir bool) *flowDb {
	if maxEdges <= 0 {
		maxEdges = defaultMaxEdges
	}
	return &flowDb{
		diagType:     dt,
		Direction:    "TB",
		NodeByID:     make(map[string]*flowNode),
		SubgraphByID: make(map[string]*flowSubgraph),
		ClassDefs:    make(map[string]*flowClassDef),
		LinkStyles:   make(map[int][]string),
		MaxEdges:     maxEdges,
		InheritDir:   inheritDir,
	}
}

func (db *flowDb) DiagramType() DiagramType {
	return db.diagType
}

func (db *flowDb) ensureNode(id string) *flowNode {
	if n, ok := db.NodeByID[id]; ok {
		return n
	}
	n := &flowNode{
		ID:        id,
		Text:      id,
		LabelType: flowLabelText,
		ShapeType: "rect",
	}
	db.Nodes = append(db.Nodes, n)
	db.NodeByID[id] = n
	return n
}

func (db *flowDb) addNodeToActiveSubgraph(id string, sgStack []*flowSubgraph) {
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

func (db *flowDb) HitGraph() extractedModelGraph {
	nodes := make(map[string]modelNodeMeta, len(db.Nodes))
	for _, n := range db.Nodes {
		lbl := n.Text
		if lbl == "" {
			lbl = n.ID
		}
		nodes[n.ID] = modelNodeMeta{ID: n.ID, Label: lbl, Link: n.Link}
	}
	edges := make([]modelEdgeMeta, 0, len(db.Edges))
	for _, e := range db.Edges {
		edges = append(edges, modelEdgeMeta{
			ID:     e.ID,
			FromID: e.Start,
			ToID:   e.End,
			Label:  e.Text,
		})
	}
	return extractedModelGraph{Nodes: nodes, Edges: edges}
}
