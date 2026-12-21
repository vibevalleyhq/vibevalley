package genui

// TextExpr is a template-capable string expression (`${...}`).
type TextExpr string

// ExprSource is a formula expression string (optionally starting with `=`).
type ExprSource string

// NodeKindTag identifies the first-class interactive UI node kinds.
type NodeKindTag string

const (
	KindStack       NodeKindTag = "stack"
	KindGrid        NodeKindTag = "grid"
	KindTabs        NodeKindTag = "tabs"
	KindMetric      NodeKindTag = "metric"
	KindProgress    NodeKindTag = "progress"
	KindTable       NodeKindTag = "table"
	KindSlider      NodeKindTag = "slider"
	KindSwitch      NodeKindTag = "switch"
	KindSelect      NodeKindTag = "select"
	KindChartChoice NodeKindTag = "chart_choice"
	KindDiff        NodeKindTag = "diff"
)

// TabItem defines a single tab page inside a Tabs node.
type TabItem struct {
	ID       string
	Label    string
	Children []string
}

// SelectOption represents one choice inside a Select node.
type SelectOption struct {
	Value string
	Label string
}

// TableColumn defines one column header in a Table node.
type TableColumn struct {
	Label string
}

// TableRow defines one row of template/plain cells in a Table node.
type TableRow struct {
	Cells []TextExpr
}

// NodeKind is the tagged configuration for an interactive UI node.
type NodeKind struct {
	Kind NodeKindTag

	// Containers (Stack / Grid / Tabs)
	Children []string
	Columns  uint16
	Tabs     []TabItem

	// Common control metadata
	Label string
	Bind  string

	// Metric / Progress
	ValueExpr ExprSource
	MaxValue  float64
	Format    *FormatKind

	// Slider
	Min  float64
	Max  float64
	Step float64
	Unit string

	// Select
	Options []SelectOption

	// ChartChoice
	Categories []string
	ChartExprs []ExprSource

	// Diff (inert model-supplied before/after excerpts; never a template or path)
	Before string
	After  string

	// Table
	TableColumns []TableColumn
	TableRows    []TableRow
}

// KindName returns the canonical snake_case kind name.
func (k *NodeKind) KindName() string {
	return string(k.Kind)
}

// ChildIDs returns all child node IDs owned by this node.
func (k *NodeKind) ChildIDs() []string {
	switch k.Kind {
	case KindStack, KindGrid:
		out := make([]string, len(k.Children))
		copy(out, k.Children)
		return out
	case KindTabs:
		var out []string
		for _, tab := range k.Tabs {
			out = append(out, tab.Children...)
		}
		return out
	default:
		return nil
	}
}

// GenUiNode represents one node in the interactive UI document tree.
type GenUiNode struct {
	ID         string
	Generation uint64
	Kind       NodeKind
}

// NewNode constructs a GenUiNode with generation 0.
func NewNode(id string, kind NodeKind) GenUiNode {
	return GenUiNode{ID: id, Kind: kind}
}
