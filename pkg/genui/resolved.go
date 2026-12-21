package genui

// ResolveDiagnostic records an evaluation or type error encountered while resolving a node field.
type ResolveDiagnostic struct {
	NodeID string
	Field  string
	Error  GenUiError
}

// ResolvedDoc is the evaluated snapshot of an interactive UI document for a given state revision.
type ResolvedDoc struct {
	IsComplete    bool
	DocGeneration uint64
	StateRevision uint64
	Root          *ResolvedNode
	Diagnostics   []ResolveDiagnostic
}

// FindNode searches the resolved tree for a node with matching id.
func (d *ResolvedDoc) FindNode(id string) *ResolvedNode {
	if d == nil || d.Root == nil {
		return nil
	}
	return d.Root.FindByID(id)
}

// ResolvedNode is a single evaluated node in the resolved UI tree.
type ResolvedNode struct {
	ID         string
	Generation uint64
	Kind       ResolvedNodeKind
}

// FindByID searches n and its descendants for a node with matching id.
func (n *ResolvedNode) FindByID(id string) *ResolvedNode {
	if n == nil {
		return nil
	}
	if n.ID == id {
		return n
	}
	switch n.Kind.Kind {
	case KindStack, KindGrid:
		for i := range n.Kind.Children {
			if found := n.Kind.Children[i].FindByID(id); found != nil {
				return found
			}
		}
	case KindTabs:
		for i := range n.Kind.Tabs {
			for j := range n.Kind.Tabs[i].Children {
				if found := n.Kind.Tabs[i].Children[j].FindByID(id); found != nil {
					return found
				}
			}
		}
	}
	return nil
}

// ResolvedTab is an evaluated tab page inside a resolved Tabs node.
type ResolvedTab struct {
	ID       string
	Label    string
	Active   bool
	Children []ResolvedNode
}

// ResolvedTableRow is an evaluated row of formatted cell strings.
type ResolvedTableRow struct {
	Cells []string
}

// ResolvedChartChoice holds the evaluated categories, numeric values, and active selection.
type ResolvedChartChoice struct {
	Label      string
	Bind       string
	Selected   string
	Categories []string
	Values     []float64
}

// ResolvedDiff holds the evaluated review choice state and inert before/after excerpts.
type ResolvedDiff struct {
	Label   string
	Bind    string
	Checked bool
	Before  string
	After   string
}

// ResolvedNodeKind holds the evaluated props for any first-class interactive UI node.
type ResolvedNodeKind struct {
	Kind NodeKindTag

	// Layout containers
	Columns  uint16
	Children []ResolvedNode

	// Tabs / Controls
	Bind      string
	Label     string
	ActiveTab string
	Tabs      []ResolvedTab
	Checked   bool
	Selected  string
	Options   []SelectOption

	// Metric
	RawValue  StateValue
	ValueText string
	Format    *FormatKind

	// Progress / Slider
	NumValue float64
	Min      float64
	Max      float64
	Ratio    float64
	Step     float64
	Unit     string

	// Table
	TableColumns []TableColumn
	TableRows    []ResolvedTableRow

	// First-class ChartChoice & Diff
	Chart *ResolvedChartChoice
	Diff  *ResolvedDiff
}
