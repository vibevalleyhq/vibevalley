package genui

// ComponentStream consumes complete lines of an assistant's ui fence. It owns
// the unfinished suffix and open container stack. The runtime owns all nodes and user edits.
type ComponentStream struct {
	pending     string
	line, count int
	bytes       int
	stack       []componentFrame
}

// ErrorCode identifies the machine-readable GenUI error variant.
type ErrorCode string

const (
	ErrCodeExprParse               ErrorCode = "expr_parse"
	ErrCodeUnknownFunction         ErrorCode = "unknown_function"
	ErrCodeArityMismatch           ErrorCode = "arity_mismatch"
	ErrCodeUndefinedVariable       ErrorCode = "undefined_variable"
	ErrCodeTypeMismatch            ErrorCode = "type_mismatch"
	ErrCodeDivisionByZero          ErrorCode = "division_by_zero"
	ErrCodeNonFiniteResult         ErrorCode = "non_finite_result"
	ErrCodeStepLimitExceeded       ErrorCode = "step_limit_exceeded"
	ErrCodeDepthLimitExceeded      ErrorCode = "depth_limit_exceeded"
	ErrCodeCollectionLimitExceeded ErrorCode = "collection_limit_exceeded"
	ErrCodeStringLimitExceeded     ErrorCode = "string_limit_exceeded"
	ErrCodeInvalidRange            ErrorCode = "invalid_range"
	ErrCodeUnknownFormat           ErrorCode = "unknown_format"
	ErrCodeNodeNotFound            ErrorCode = "node_not_found"
	ErrCodeNotAContainer           ErrorCode = "not_a_container"
	ErrCodeTabNotFound             ErrorCode = "tab_not_found"
	ErrCodeCycleDetected           ErrorCode = "cycle_detected"
	ErrCodeInvalidNodeProp         ErrorCode = "invalid_node_prop"
	ErrCodeNodeLimitExceeded       ErrorCode = "node_limit_exceeded"
)

// Error represents a structured error produced by the GenUI expression or runtime engine.
type Error struct {
	Code     ErrorCode `json:"code"`
	Pos      int       `json:"pos,omitempty"`
	Message  string    `json:"message,omitempty"`
	Name     string    `json:"name,omitempty"`
	Function string    `json:"function,omitempty"`
	Expected string    `json:"expected,omitempty"`
	Actual   string    `json:"actual,omitempty"`
	ActualN  int       `json:"actual_count,omitempty"`
	Context  string    `json:"context,omitempty"`
	Limit    int       `json:"limit,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	ID       string    `json:"id,omitempty"`
	NodeID   string    `json:"node_id,omitempty"`
	TabID    string    `json:"tab_id,omitempty"`
}

// ResolveDiagnostic records an evaluation or type error encountered while resolving a node field.
type ResolveDiagnostic struct {
	NodeID string
	Field  string
	Error  Error
}

// ResolvedDoc is the evaluated snapshot of an interactive UI document for a given state revision.
type ResolvedDoc struct {
	IsComplete    bool
	DocGeneration uint64
	StateRevision uint64
	Root          *ResolvedNode
	Diagnostics   []ResolveDiagnostic
}

// ResolvedNode is a single evaluated node in the resolved UI tree.
type ResolvedNode struct {
	ID         string
	Generation uint64
	Kind       ResolvedNodeKind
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

// Doc stores the mutable interactive UI document graph inside Runtime.
type Doc struct {
	RootID     *string
	Nodes      map[string]Node
	Generation uint64
	Complete   bool
}

// Runtime maintains a reactive interactive UI document, state store, and dependency graph.
type Runtime struct {
	doc              Doc
	state            *StateStore
	stateRevision    uint64
	userModifiedKeys map[string]struct{}
	nodeDeps         map[string]map[string]struct{}
	keyDependents    map[string]map[string]struct{}
	limits           runtimeLimits
}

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

// Node represents one node in the interactive UI document tree.
type Node struct {
	ID         string
	Generation uint64
	Kind       NodeKind
}

// ValueKind discriminates the six GenUI StateValue variants.
type ValueKind uint8

const (
	ValueNull ValueKind = iota
	ValueBool
	ValueNumber
	ValueText
	ValueList
	ValueRecord
)

// RecordEntry is an ordered key-value pair inside a StateValue record.
type RecordEntry struct {
	Key   string
	Value StateValue
}

// StateValue is the dynamically-typed runtime value used by GenUI state and expressions.
type StateValue struct {
	Kind   ValueKind
	Bool   bool
	Number float64
	Text   string
	List   []StateValue
	Record []RecordEntry
}

// StateStore holds the reactive key-value state table of a GenUI document.
type StateStore struct {
	values map[string]StateValue
}

// FormatKind enumerates supported GenUI display formatting modes.
type FormatKind string

const (
	FormatKindNumber        FormatKind = "number"
	FormatKindInteger       FormatKind = "integer"
	FormatKindCurrency      FormatKind = "currency"
	FormatKindPercent       FormatKind = "percent"
	FormatKindPercentPoints FormatKind = "percent_points"
	FormatKindCompact       FormatKind = "compact"
	FormatKindDecimal       FormatKind = "decimal"
	FormatKindDuration      FormatKind = "duration"
)

// InteractivePrompt returns the canonical model system instructions derived directly from
// ComponentCatalog so the model prompt and ComponentStream parser cannot drift.
func InteractivePrompt() string {
	return interactivePromptImpl()
}

// NewRuntime creates an empty Runtime with default limits.
func NewRuntime() *Runtime {
	return newRuntimeImpl()
}

// BoolValue constructs a boolean StateValue.
func BoolValue(v bool) StateValue {
	return boolValueImpl(v)
}

// MustNumberValue constructs a numeric StateValue normalizing -0 to 0.
func MustNumberValue(v float64) StateValue {
	return mustNumberValueImpl(v)
}

// TextValue constructs a text StateValue.
func TextValue(s string) StateValue {
	return textValueImpl(s)
}
