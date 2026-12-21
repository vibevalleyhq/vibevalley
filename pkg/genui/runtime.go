package genui

import (
	"math"
	"slices"
)

// RuntimeLimits configures expression evaluation, node count, and tree depth limits.
type RuntimeLimits struct {
	Eval         EvalLimits
	MaxNodes     int
	MaxTreeDepth int
}

// DefaultRuntimeLimits returns standard interactive UI runtime limits.
func DefaultRuntimeLimits() RuntimeLimits {
	return RuntimeLimits{
		Eval:         DefaultEvalLimits(),
		MaxNodes:     maxComponents + 8,
		MaxTreeDepth: 16,
	}
}

// GenUiDoc stores the mutable interactive UI document graph inside GenUiRuntime.
type GenUiDoc struct {
	RootID     *string
	Nodes      map[string]GenUiNode
	Generation uint64
	Complete   bool
}

// Node retrieves a pointer to a copy of the node with matching id.
func (d *GenUiDoc) Node(id string) (*GenUiNode, bool) {
	if d == nil {
		return nil, false
	}
	n, ok := d.Nodes[id]
	if !ok {
		return nil, false
	}
	return &n, true
}

// IsComplete reports whether the document stream has finished.
func (d *GenUiDoc) IsComplete() bool {
	return d != nil && d.Complete
}

// GenUiRuntime maintains a reactive interactive UI document, state store, and dependency graph.
type GenUiRuntime struct {
	doc              GenUiDoc
	state            *StateStore
	stateRevision    uint64
	userModifiedKeys map[string]struct{}
	nodeDeps         map[string]map[string]struct{}
	keyDependents    map[string]map[string]struct{}
	limits           RuntimeLimits
}

// NewRuntime creates an empty GenUiRuntime with default limits.
func NewRuntime() *GenUiRuntime {
	return NewRuntimeWithLimits(DefaultRuntimeLimits())
}

// NewRuntimeWithLimits creates an empty GenUiRuntime with custom limits.
func NewRuntimeWithLimits(limits RuntimeLimits) *GenUiRuntime {
	return &GenUiRuntime{
		doc:              GenUiDoc{Nodes: make(map[string]GenUiNode)},
		state:            NewStateStore(),
		userModifiedKeys: make(map[string]struct{}),
		nodeDeps:         make(map[string]map[string]struct{}),
		keyDependents:    make(map[string]map[string]struct{}),
		limits:           limits,
	}
}

// Doc returns the underlying document graph.
func (rt *GenUiRuntime) Doc() *GenUiDoc { return &rt.doc }

// State returns the reactive StateStore.
func (rt *GenUiRuntime) State() *StateStore { return rt.state }

// IsComplete reports whether the document stream is finished.
func (rt *GenUiRuntime) IsComplete() bool { return rt.doc.Complete }

// StateRevision returns the monotonically increasing state change counter.
func (rt *GenUiRuntime) StateRevision() uint64 { return rt.stateRevision }

// DependentNodes returns the sorted node IDs that depend on state key.
func (rt *GenUiRuntime) DependentNodes(key string) []string {
	deps, ok := rt.keyDependents[key]
	if !ok {
		return nil
	}
	return sortedMapKeys(deps)
}

// SetState updates a state key from user interaction, protecting it from later initializers.
func (rt *GenUiRuntime) SetState(key string, value StateValue) ([]string, *GenUiError) {
	if err := validateStateValue(value); err != nil {
		return nil, err
	}
	changed := rt.state.Set(key, value)
	rt.userModifiedKeys[key] = struct{}{}
	if !changed {
		return nil, nil
	}
	rt.stateRevision++
	return rt.DependentNodes(key), nil
}

func (rt *GenUiRuntime) initState(key string, value StateValue) *GenUiError {
	if err := validateStateValue(value); err != nil {
		return err
	}
	if _, modified := rt.userModifiedKeys[key]; modified {
		return nil
	}
	if rt.state.Set(key, value) {
		rt.stateRevision++
	}
	return nil
}

func (rt *GenUiRuntime) ensureRoot() {
	if rt.doc.RootID != nil {
		return
	}
	rt.doc.Generation++
	root := GenUiNode{
		ID:         "root",
		Generation: rt.doc.Generation,
		Kind:       NodeKind{Kind: KindStack},
	}
	id := root.ID
	rt.doc.RootID = &id
	rt.doc.Nodes[id] = root
}

func (rt *GenUiRuntime) appendChild(parentID string, tabID *string, node GenUiNode) *GenUiError {
	parent, ok := rt.doc.Nodes[parentID]
	if !ok {
		return &GenUiError{Code: ErrCodeNodeNotFound, ID: parentID}
	}
	if _, exists := rt.doc.Nodes[node.ID]; !exists && len(rt.doc.Nodes) >= rt.limits.MaxNodes {
		return &GenUiError{Code: ErrCodeNodeLimitExceeded, Limit: rt.limits.MaxNodes}
	}
	switch parent.Kind.Kind {
	case KindStack, KindGrid:
		if !slices.Contains(parent.Kind.Children, node.ID) {
			parent.Kind.Children = append(slices.Clone(parent.Kind.Children), node.ID)
		}
	case KindTabs:
		if tabID == nil {
			return &GenUiError{Code: ErrCodeTabNotFound, NodeID: parentID}
		}
		tabs := slices.Clone(parent.Kind.Tabs)
		found := false
		for i := range tabs {
			if tabs[i].ID == *tabID {
				tabs[i].Children = append(slices.Clone(tabs[i].Children), node.ID)
				found = true
				break
			}
		}
		if !found {
			return &GenUiError{Code: ErrCodeTabNotFound, NodeID: parentID, TabID: *tabID}
		}
		parent.Kind.Tabs = tabs
	default:
		return &GenUiError{Code: ErrCodeNotAContainer, ID: parentID, Kind: parent.Kind.KindName()}
	}

	rt.doc.Generation++
	node.Generation = rt.doc.Generation
	parent.Generation = rt.doc.Generation
	rt.doc.Nodes[node.ID] = node
	rt.doc.Nodes[parentID] = parent
	rt.reindexNodeDeps(&node)
	return nil
}

func (rt *GenUiRuntime) appendTab(tabsID string, tab TabItem) *GenUiError {
	parent, ok := rt.doc.Nodes[tabsID]
	if !ok {
		return &GenUiError{Code: ErrCodeNodeNotFound, ID: tabsID}
	}
	if parent.Kind.Kind != KindTabs {
		return &GenUiError{Code: ErrCodeNotAContainer, ID: tabsID, Kind: parent.Kind.KindName()}
	}
	parent.Kind.Tabs = append(slices.Clone(parent.Kind.Tabs), tab)
	rt.doc.Generation++
	parent.Generation = rt.doc.Generation
	rt.doc.Nodes[tabsID] = parent
	return nil
}

func (rt *GenUiRuntime) appendTableRow(tableID string, row TableRow) *GenUiError {
	parent, ok := rt.doc.Nodes[tableID]
	if !ok {
		return &GenUiError{Code: ErrCodeNodeNotFound, ID: tableID}
	}
	if parent.Kind.Kind != KindTable {
		return &GenUiError{Code: ErrCodeNotAContainer, ID: tableID, Kind: parent.Kind.KindName()}
	}
	parent.Kind.TableRows = append(slices.Clone(parent.Kind.TableRows), row)
	rt.doc.Generation++
	parent.Generation = rt.doc.Generation
	rt.doc.Nodes[tableID] = parent
	rt.reindexNodeDeps(&parent)
	return nil
}

func (rt *GenUiRuntime) markComplete() {
	rt.doc.Complete = true
	rt.doc.Generation++
}

func (rt *GenUiRuntime) reindexNodeDeps(node *GenUiNode) {
	if oldDeps, ok := rt.nodeDeps[node.ID]; ok {
		delete(rt.nodeDeps, node.ID)
		for key := range oldDeps {
			if nodes := rt.keyDependents[key]; nodes != nil {
				delete(nodes, node.ID)
				if len(nodes) == 0 {
					delete(rt.keyDependents, key)
				}
			}
		}
	}
	deps := collectNodeDependencies(node, rt.limits.Eval)
	for key := range deps {
		if rt.keyDependents[key] == nil {
			rt.keyDependents[key] = make(map[string]struct{})
		}
		rt.keyDependents[key][node.ID] = struct{}{}
	}
	rt.nodeDeps[node.ID] = deps
}

func collectNodeDependencies(node *GenUiNode, limits EvalLimits) map[string]struct{} {
	keys := make(map[string]struct{})
	addExpr := func(src ExprSource) {
		if ex, err := ParseExprWithLimits(string(src), limits); err == nil {
			for _, k := range ReferencedKeys(ex) {
				keys[k] = struct{}{}
			}
		}
	}
	k := node.Kind
	if k.Bind != "" {
		keys[k.Bind] = struct{}{}
	}
	switch k.Kind {
	case KindMetric, KindProgress:
		addExpr(k.ValueExpr)
	case KindChartChoice:
		for _, ex := range k.ChartExprs {
			addExpr(ex)
		}
	case KindTable:
		for _, row := range k.TableRows {
			for _, cell := range row.Cells {
				if tpl, err := ParseTemplateWithLimits(string(cell), limits); err == nil {
					for _, dep := range TemplateReferencedKeys(tpl) {
						keys[dep] = struct{}{}
					}
				}
			}
		}
	}
	return keys
}

func validateStateValue(v StateValue) *GenUiError {
	switch v.Kind {
	case ValueNumber:
		if math.IsNaN(v.Number) || math.IsInf(v.Number, 0) {
			return &GenUiError{Code: ErrCodeNonFiniteResult, Context: "state value"}
		}
	case ValueList:
		for _, item := range v.List {
			if err := validateStateValue(item); err != nil {
				return err
			}
		}
	case ValueRecord:
		for _, entry := range v.Record {
			if err := validateStateValue(entry.Value); err != nil {
				return err
			}
		}
	}
	return nil
}

// ResolveTree evaluates all expressions/templates and builds a concrete ResolvedDoc snapshot.
func (rt *GenUiRuntime) ResolveTree() ResolvedDoc {
	var diagnostics []ResolveDiagnostic
	var root *ResolvedNode
	if rt.doc.RootID != nil {
		visited := make(map[string]struct{})
		root = rt.resolveNode(*rt.doc.RootID, 0, visited, &diagnostics)
	}
	return ResolvedDoc{
		IsComplete:    rt.doc.Complete,
		DocGeneration: rt.doc.Generation,
		StateRevision: rt.stateRevision,
		Root:          root,
		Diagnostics:   diagnostics,
	}
}

// TryResolveTree resolves the tree and returns the first diagnostic error if any occurred.
func (rt *GenUiRuntime) TryResolveTree() (ResolvedDoc, *GenUiError) {
	doc := rt.ResolveTree()
	if len(doc.Diagnostics) > 0 {
		errCopy := doc.Diagnostics[0].Error
		return doc, &errCopy
	}
	return doc, nil
}

func (rt *GenUiRuntime) resolveNode(id string, depth int, visited map[string]struct{}, diagnostics *[]ResolveDiagnostic) *ResolvedNode {
	if depth > rt.limits.MaxTreeDepth {
		*diagnostics = append(*diagnostics, ResolveDiagnostic{
			NodeID: id,
			Field:  "tree",
			Error:  GenUiError{Code: ErrCodeDepthLimitExceeded, Limit: rt.limits.MaxTreeDepth},
		})
		return nil
	}
	node, ok := rt.doc.Nodes[id]
	if !ok {
		return nil
	}
	if _, seen := visited[id]; seen {
		*diagnostics = append(*diagnostics, ResolveDiagnostic{
			NodeID: id,
			Field:  "tree",
			Error:  GenUiError{Code: ErrCodeCycleDetected, NodeID: id},
		})
		return nil
	}
	visited[id] = struct{}{}
	defer delete(visited, id)

	k := node.Kind
	rk := ResolvedNodeKind{Kind: k.Kind, Label: k.Label, Bind: k.Bind}
	switch k.Kind {
	case KindStack:
		rk.Children = rt.resolveChildren(k.Children, depth+1, visited, diagnostics)
	case KindGrid:
		rk.Columns = k.Columns
		rk.Children = rt.resolveChildren(k.Children, depth+1, visited, diagnostics)
	case KindTabs:
		activeTab := ""
		if boundVal, ok := rt.state.Get(k.Bind); ok {
			candidate := boundVal.ToDisplayString()
			for _, tab := range k.Tabs {
				if tab.ID == candidate {
					activeTab = candidate
					break
				}
			}
		}
		if activeTab == "" && len(k.Tabs) > 0 {
			activeTab = k.Tabs[0].ID
		}
		rk.ActiveTab = activeTab
		rk.Tabs = make([]ResolvedTab, len(k.Tabs))
		for i, tab := range k.Tabs {
			rk.Tabs[i] = ResolvedTab{
				ID:       tab.ID,
				Label:    tab.Label,
				Active:   tab.ID == activeTab,
				Children: rt.resolveChildren(tab.Children, depth+1, visited, diagnostics),
			}
		}
	case KindMetric:
		rawVal := rt.evalExprOrRecord(id, "value", k.ValueExpr, diagnostics)
		rk.RawValue = rawVal
		if k.Format != nil {
			formatted, err := FormatValue(rawVal, *k.Format, nil)
			if err != nil {
				*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: id, Field: "format", Error: *err})
				rk.ValueText = rawVal.ToDisplayString()
			} else {
				rk.ValueText = formatted
			}
			rk.Format = k.Format
		} else {
			rk.ValueText = rawVal.ToDisplayString()
		}
	case KindProgress:
		rawVal := rt.evalExprOrRecord(id, "value", k.ValueExpr, diagnostics)
		numVal := 0.0
		if rawVal.Kind == ValueNumber && !math.IsNaN(rawVal.Number) && !math.IsInf(rawVal.Number, 0) {
			numVal = rawVal.Number
		} else if rawVal.Kind != ValueNull {
			*diagnostics = append(*diagnostics, ResolveDiagnostic{
				NodeID: id,
				Field:  "value",
				Error:  GenUiError{Code: ErrCodeTypeMismatch, Context: "progress value", Expected: "number", Actual: rawVal.TypeName()},
			})
		}
		ratio := 0.0
		if k.MaxValue > 0 {
			ratio = math.Min(1.0, math.Max(0.0, numVal/k.MaxValue))
		}
		rk.NumValue = numVal
		rk.Max = k.MaxValue
		rk.Ratio = ratio
	case KindTable:
		rk.TableColumns = slices.Clone(k.TableColumns)
		rk.TableRows = make([]ResolvedTableRow, len(k.TableRows))
		for i, row := range k.TableRows {
			cells := make([]string, len(row.Cells))
			for j, cell := range row.Cells {
				cells[j] = rt.evalTemplateOrRecord(id, "rows.cell", cell, diagnostics)
			}
			rk.TableRows[i] = ResolvedTableRow{Cells: cells}
		}
	case KindSlider:
		cur := k.Min
		if v, ok := rt.state.Get(k.Bind); ok {
			if n, ok := v.AsFloat64(); ok {
				cur = math.Min(k.Max, math.Max(k.Min, n))
			}
		}
		rk.NumValue = cur
		rk.Min = k.Min
		rk.Max = k.Max
		rk.Step = k.Step
		rk.Unit = k.Unit
	case KindSwitch:
		if v, ok := rt.state.Get(k.Bind); ok {
			rk.Checked = v.IsTruthy()
		}
	case KindSelect:
		selected := ""
		if v, ok := rt.state.Get(k.Bind); ok {
			selected = v.ToDisplayString()
		} else if len(k.Options) > 0 {
			selected = k.Options[0].Value
		}
		rk.Selected = selected
		rk.Options = slices.Clone(k.Options)
	case KindChartChoice:
		selected := ""
		if v, ok := rt.state.Get(k.Bind); ok {
			selected = v.ToDisplayString()
		} else if len(k.Categories) > 0 {
			selected = k.Categories[0]
		}
		values := make([]float64, len(k.ChartExprs))
		for i, exprSrc := range k.ChartExprs {
			val := rt.evalExprOrRecord(id, "values", exprSrc, diagnostics)
			if val.Kind == ValueNumber && !math.IsNaN(val.Number) && !math.IsInf(val.Number, 0) {
				values[i] = val.Number
			} else {
				*diagnostics = append(*diagnostics, ResolveDiagnostic{
					NodeID: id,
					Field:  "values",
					Error:  GenUiError{Code: ErrCodeTypeMismatch, Context: "chart choice value", Expected: "number", Actual: val.TypeName()},
				})
			}
		}
		rk.Selected = selected
		rk.Chart = &ResolvedChartChoice{
			Label:      k.Label,
			Bind:       k.Bind,
			Selected:   selected,
			Categories: slices.Clone(k.Categories),
			Values:     values,
		}
	case KindDiff:
		checked := false
		if v, ok := rt.state.Get(k.Bind); ok {
			checked = v.IsTruthy()
		}
		rk.Checked = checked
		rk.Diff = &ResolvedDiff{
			Label:   k.Label,
			Bind:    k.Bind,
			Checked: checked,
			Before:  k.Before,
			After:   k.After,
		}
	}

	return &ResolvedNode{
		ID:         node.ID,
		Generation: node.Generation,
		Kind:       rk,
	}
}

func (rt *GenUiRuntime) resolveChildren(childIDs []string, depth int, visited map[string]struct{}, diagnostics *[]ResolveDiagnostic) []ResolvedNode {
	out := make([]ResolvedNode, 0, len(childIDs))
	for _, cid := range childIDs {
		if child := rt.resolveNode(cid, depth, visited, diagnostics); child != nil {
			out = append(out, *child)
		}
	}
	return out
}

func (rt *GenUiRuntime) evalExprOrRecord(nodeID, field string, src ExprSource, diagnostics *[]ResolveDiagnostic) StateValue {
	ex, err := ParseExprWithLimits(string(src), rt.limits.Eval)
	if err != nil {
		*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: nodeID, Field: field, Error: *err})
		return NullValue()
	}
	val, err := EvalExpr(ex, rt.state, rt.limits.Eval)
	if err != nil {
		*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: nodeID, Field: field, Error: *err})
		return NullValue()
	}
	return val
}

func (rt *GenUiRuntime) evalTemplateOrRecord(nodeID, field string, text TextExpr, diagnostics *[]ResolveDiagnostic) string {
	tpl, err := ParseTemplateWithLimits(string(text), rt.limits.Eval)
	if err != nil {
		*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: nodeID, Field: field, Error: *err})
		return string(text)
	}
	rendered, err := EvalTemplate(tpl, rt.state, rt.limits.Eval)
	if err != nil {
		*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: nodeID, Field: field, Error: *err})
		return string(text)
	}
	return rendered
}
