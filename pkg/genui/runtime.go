package genui

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// RuntimeLimits configures evaluation, stream, node count, and tree depth limits.
type RuntimeLimits struct {
	Eval         EvalLimits
	Stream       StreamLimits
	MaxNodes     int
	MaxTreeDepth int
}

// DefaultRuntimeLimits returns standard GenUI runtime limits.
func DefaultRuntimeLimits() RuntimeLimits {
	return RuntimeLimits{
		Eval:         DefaultEvalLimits(),
		Stream:       DefaultStreamLimits(),
		MaxNodes:     2_048,
		MaxTreeDepth: 64,
	}
}

// GenUiDoc stores the mutable document graph inside GenUiRuntime.
type GenUiDoc struct {
	Title      *string
	Subtitle   *string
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

// NodeGeneration returns the generation counter of node id.
func (d *GenUiDoc) NodeGeneration(id string) (uint64, bool) {
	if d == nil {
		return 0, false
	}
	n, ok := d.Nodes[id]
	if !ok {
		return 0, false
	}
	return n.Generation, true
}

// IsComplete reports whether the document stream has finished.
func (d *GenUiDoc) IsComplete() bool {
	return d != nil && d.Complete
}

// ToSpec exports a deterministic GenUiSpec snapshot paired with state.
func (d *GenUiDoc) ToSpec(state *StateStore) GenUiSpec {
	ids := make([]string, 0, len(d.Nodes))
	for id := range d.Nodes {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	nodes := make([]GenUiNode, 0, len(ids))
	for _, id := range ids {
		nodes = append(nodes, d.Nodes[id])
	}
	return GenUiSpec{
		Title:    d.Title,
		Subtitle: d.Subtitle,
		RootID:   d.RootID,
		State:    state.Entries(),
		Nodes:    nodes,
	}
}

// PatchOutcome summarizes the effect of applying a single PatchOp.
type PatchOutcome struct {
	Generation uint64
	DirtyNodes []string
}

// RuntimeEventKind discriminates events produced by streaming into GenUiRuntime.
type RuntimeEventKind uint8

const (
	RuntimeEventPatchApplied RuntimeEventKind = iota
	RuntimeEventComplete
	RuntimeEventError
)

// RuntimeEvent describes the result of processing a single streamed JSONL event.
type RuntimeEvent struct {
	Kind       RuntimeEventKind
	Line       int
	Generation uint64
	DirtyNodes []string
	Error      *GenUiError
}

// GenUiRuntime maintains a reactive GenUI document, state store, dependency graph, and JSONL stream.
type GenUiRuntime struct {
	doc              GenUiDoc
	state            *StateStore
	stateRevision    uint64
	userModifiedKeys map[string]struct{}
	nodeDeps         map[string]map[string]struct{}
	keyDependents    map[string]map[string]struct{}
	stream           *GenUiStream
	limits           RuntimeLimits
}

// NewRuntime creates an empty GenUiRuntime with default limits.
func NewRuntime() *GenUiRuntime {
	return NewRuntimeWithLimits(DefaultRuntimeLimits())
}

// NewRuntimeWithLimits creates an empty GenUiRuntime with custom limits.
func NewRuntimeWithLimits(limits RuntimeLimits) *GenUiRuntime {
	return &GenUiRuntime{
		doc: GenUiDoc{
			Nodes: make(map[string]GenUiNode),
		},
		state:            NewStateStore(),
		userModifiedKeys: make(map[string]struct{}),
		nodeDeps:         make(map[string]map[string]struct{}),
		keyDependents:    make(map[string]map[string]struct{}),
		stream:           NewStreamWithLimits(limits.Stream),
		limits:           limits,
	}
}

// FromSpec constructs a completed GenUiRuntime from a GenUiSpec.
func FromSpec(spec GenUiSpec) (*GenUiRuntime, *GenUiError) {
	return FromSpecWithLimits(spec, DefaultRuntimeLimits())
}

// FromSpecWithLimits constructs a completed GenUiRuntime from a GenUiSpec under custom limits.
func FromSpecWithLimits(spec GenUiSpec, limits RuntimeLimits) (*GenUiRuntime, *GenUiError) {
	rt := NewRuntimeWithLimits(limits)
	if spec.Title != nil {
		if _, err := rt.ApplyPatch(PatchOp{Op: OpTitle, Title: *spec.Title, Subtitle: spec.Subtitle}); err != nil {
			return nil, err
		}
	} else {
		rt.doc.Subtitle = spec.Subtitle
	}
	if len(spec.State) > 0 {
		if _, err := rt.ApplyPatch(PatchOp{Op: OpStateInit, State: spec.State, Overwrite: true}); err != nil {
			return nil, err
		}
	}
	for i := range spec.Nodes {
		node := spec.Nodes[i]
		isRoot := spec.RootID != nil && *spec.RootID == node.ID
		if _, err := rt.ApplyPatch(PatchOp{Op: OpSetNode, Node: &node, Root: isRoot}); err != nil {
			return nil, err
		}
	}
	if _, err := rt.ApplyPatch(PatchOp{Op: OpDone}); err != nil {
		return nil, err
	}
	return rt, nil
}

// Doc returns the underlying document graph.
func (rt *GenUiRuntime) Doc() *GenUiDoc { return &rt.doc }

// State returns the reactive StateStore.
func (rt *GenUiRuntime) State() *StateStore { return rt.state }

// IsComplete reports whether the document stream is finished.
func (rt *GenUiRuntime) IsComplete() bool { return rt.doc.Complete }

// StateRevision returns the monotonically increasing state change counter.
func (rt *GenUiRuntime) StateRevision() uint64 { return rt.stateRevision }

// NodeDependencies returns the sorted state keys that nodeID depends on.
func (rt *GenUiRuntime) NodeDependencies(nodeID string) ([]string, bool) {
	deps, ok := rt.nodeDeps[nodeID]
	if !ok {
		return nil, false
	}
	return sortedMapKeys(deps), true
}

// DependentNodes returns the sorted node IDs that depend on state key.
func (rt *GenUiRuntime) DependentNodes(key string) []string {
	deps, ok := rt.keyDependents[key]
	if !ok {
		return nil
	}
	return sortedMapKeys(deps)
}

// PushChunk feeds a UTF-8 JSONL string chunk and applies all decoded patches.
func (rt *GenUiRuntime) PushChunk(delta string) []RuntimeEvent {
	return rt.ingestStreamEvents(rt.stream.PushChunk(delta))
}

// PushBytes feeds raw JSONL bytes and applies all decoded patches.
func (rt *GenUiRuntime) PushBytes(data []byte) []RuntimeEvent {
	return rt.ingestStreamEvents(rt.stream.PushBytes(data))
}

// FinishStream flushes trailing stream buffers and applies any final patch.
func (rt *GenUiRuntime) FinishStream() []RuntimeEvent {
	return rt.ingestStreamEvents(rt.stream.Finish())
}

func (rt *GenUiRuntime) ingestStreamEvents(events []StreamEvent) []RuntimeEvent {
	out := make([]RuntimeEvent, 0, len(events))
	for _, ev := range events {
		switch ev.Kind {
		case StreamEventPatch:
			outcome, err := rt.ApplyPatch(ev.Op)
			if err != nil {
				out = append(out, RuntimeEvent{Kind: RuntimeEventError, Line: ev.Line, Error: err})
			} else {
				out = append(out, RuntimeEvent{
					Kind:       RuntimeEventPatchApplied,
					Line:       ev.Line,
					Generation: outcome.Generation,
					DirtyNodes: outcome.DirtyNodes,
				})
			}
		case StreamEventComplete:
			out = append(out, RuntimeEvent{
				Kind:       RuntimeEventComplete,
				Line:       ev.Line,
				Generation: rt.doc.Generation,
			})
		case StreamEventError:
			out = append(out, RuntimeEvent{
				Kind:  RuntimeEventError,
				Line:  ev.Line,
				Error: ev.Error,
			})
		}
	}
	return out
}

// SetState updates a state key from user interaction, protecting it from non-overwrite state_init patches.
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

// ApplyPatch applies a single PatchOp to the document and updates dependency indices.
func (rt *GenUiRuntime) ApplyPatch(op PatchOp) (PatchOutcome, *GenUiError) {
	switch op.Op {
	case OpTitle:
		return applyTitlePatch(rt, op), nil
	case OpStateInit:
		return applyStateInitPatch(rt, op)
	case OpSetNode:
		return applySetNodePatch(rt, op)
	case OpAppendChild:
		return applyAppendChildPatch(rt, op)
	case OpUpdateProps:
		return applyUpdatePropsPatch(rt, op)
	case OpRemoveNode:
		return applyRemoveNodePatch(rt, op)
	case OpDone:
		rt.doc.Complete = true
		rt.doc.Generation++
		return PatchOutcome{Generation: rt.doc.Generation}, nil
	default:
		return PatchOutcome{}, &GenUiError{Code: ErrCodeInvalidPatchJSON, Message: fmt.Sprintf("unknown patch op %q", op.Op)}
	}
}

func applyTitlePatch(rt *GenUiRuntime, op PatchOp) PatchOutcome {
	title := op.Title
	rt.doc.Title = &title
	if op.Subtitle != nil {
		sub := *op.Subtitle
		rt.doc.Subtitle = &sub
	}
	rt.doc.Generation++
	return PatchOutcome{Generation: rt.doc.Generation}
}

func applyStateInitPatch(rt *GenUiRuntime, op PatchOp) (PatchOutcome, *GenUiError) {
	for _, v := range op.State {
		if err := validateStateValue(v); err != nil {
			return PatchOutcome{}, err
		}
	}
	dirty := make(map[string]struct{})
	anyChanged := false
	for key, val := range op.State {
		if !op.Overwrite {
			if _, modified := rt.userModifiedKeys[key]; modified {
				continue
			}
		}
		if rt.state.Set(key, val) {
			anyChanged = true
			for dep := range rt.keyDependents[key] {
				dirty[dep] = struct{}{}
			}
		}
	}
	if anyChanged {
		rt.stateRevision++
	}
	rt.doc.Generation++
	return PatchOutcome{Generation: rt.doc.Generation, DirtyNodes: sortedMapKeys(dirty)}, nil
}

func applySetNodePatch(rt *GenUiRuntime, op PatchOp) (PatchOutcome, *GenUiError) {
	if op.Node == nil {
		return PatchOutcome{}, &GenUiError{Code: ErrCodeInvalidPatchJSON, Message: "missing node in set_node"}
	}
	node := *op.Node
	if err := validateNode(&node); err != nil {
		return PatchOutcome{}, err
	}
	if _, exists := rt.doc.Nodes[node.ID]; !exists && len(rt.doc.Nodes) >= rt.limits.MaxNodes {
		return PatchOutcome{}, &GenUiError{Code: ErrCodeNodeLimitExceeded, Limit: rt.limits.MaxNodes}
	}
	if err := rt.ensureAcyclic(node.ID, node.Kind.ChildIDs()); err != nil {
		return PatchOutcome{}, err
	}
	rt.doc.Generation++
	node.Generation = rt.doc.Generation
	if op.Root || rt.doc.RootID == nil {
		id := node.ID
		rt.doc.RootID = &id
	}
	rt.reindexNodeDeps(&node)
	rt.doc.Nodes[node.ID] = node
	return PatchOutcome{Generation: rt.doc.Generation, DirtyNodes: []string{node.ID}}, nil
}

func applyAppendChildPatch(rt *GenUiRuntime, op PatchOp) (PatchOutcome, *GenUiError) {
	parentOrig, ok := rt.doc.Nodes[op.ParentID]
	if !ok {
		return PatchOutcome{}, &GenUiError{Code: ErrCodeNodeNotFound, ID: op.ParentID}
	}
	if err := validateInlineChildNode(rt, op); err != nil {
		return PatchOutcome{}, err
	}

	parentClone := cloneNode(parentOrig)
	if err := appendChildToKind(&parentClone, op.ChildID, op.TabID); err != nil {
		return PatchOutcome{}, err
	}
	if op.Node != nil {
		if err := rt.ensureAcyclic(op.Node.ID, op.Node.Kind.ChildIDs()); err != nil {
			return PatchOutcome{}, err
		}
	}
	if err := rt.ensureAcyclicWithOverride(op.ParentID, parentClone.Kind.ChildIDs(), op.Node); err != nil {
		return PatchOutcome{}, err
	}

	rt.doc.Generation++
	gen := rt.doc.Generation
	var dirty []string
	if op.Node != nil {
		inline := *op.Node
		inline.Generation = gen
		rt.reindexNodeDeps(&inline)
		dirty = append(dirty, inline.ID)
		rt.doc.Nodes[inline.ID] = inline
	}
	parentClone.Generation = gen
	rt.reindexNodeDeps(&parentClone)
	rt.doc.Nodes[op.ParentID] = parentClone
	dirty = append(dirty, op.ParentID)
	return PatchOutcome{Generation: gen, DirtyNodes: dirty}, nil
}

func validateInlineChildNode(rt *GenUiRuntime, op PatchOp) *GenUiError {
	if op.Node == nil {
		return nil
	}
	if op.Node.ID != op.ChildID {
		return &GenUiError{Code: ErrCodeChildIDMismatch, ChildID: op.ChildID, NodeID: op.Node.ID}
	}
	if err := validateNode(op.Node); err != nil {
		return err
	}
	if _, exists := rt.doc.Nodes[op.Node.ID]; !exists && len(rt.doc.Nodes) >= rt.limits.MaxNodes {
		return &GenUiError{Code: ErrCodeNodeLimitExceeded, Limit: rt.limits.MaxNodes}
	}
	return nil
}

func applyUpdatePropsPatch(rt *GenUiRuntime, op PatchOp) (PatchOutcome, *GenUiError) {
	orig, ok := rt.doc.Nodes[op.ID]
	if !ok {
		return PatchOutcome{}, &GenUiError{Code: ErrCodeNodeNotFound, ID: op.ID}
	}
	if op.Props == nil {
		return PatchOutcome{}, &GenUiError{Code: ErrCodeInvalidPatchJSON, Message: "missing props in update_props"}
	}
	updated := cloneNode(orig)
	op.Visible.Apply(&updated.Visible)
	if err := applyPropsPatch(&updated, *op.Props); err != nil {
		return PatchOutcome{}, err
	}
	if err := validateNode(&updated); err != nil {
		return PatchOutcome{}, err
	}
	if err := rt.ensureAcyclic(updated.ID, updated.Kind.ChildIDs()); err != nil {
		return PatchOutcome{}, err
	}
	rt.doc.Generation++
	updated.Generation = rt.doc.Generation
	rt.reindexNodeDeps(&updated)
	rt.doc.Nodes[op.ID] = updated
	return PatchOutcome{Generation: rt.doc.Generation, DirtyNodes: []string{op.ID}}, nil
}

func applyRemoveNodePatch(rt *GenUiRuntime, op PatchOp) (PatchOutcome, *GenUiError) {
	if _, ok := rt.doc.Nodes[op.ID]; !ok {
		return PatchOutcome{}, &GenUiError{Code: ErrCodeNodeNotFound, ID: op.ID}
	}
	toRemove := collectRemovableNodes(rt.doc.Nodes, op.ID, op.Recursive)

	rt.doc.Generation++
	gen := rt.doc.Generation
	for deadID := range toRemove {
		delete(rt.doc.Nodes, deadID)
		rt.removeNodeDeps(deadID)
	}
	if rt.doc.RootID != nil {
		if _, removed := toRemove[*rt.doc.RootID]; removed {
			rt.doc.RootID = nil
		}
	}

	var dirty []string
	for id, n := range rt.doc.Nodes {
		if detachChildren(&n.Kind, toRemove) {
			n.Generation = gen
			rt.doc.Nodes[id] = n
			dirty = append(dirty, id)
		}
	}
	slices.Sort(dirty)
	return PatchOutcome{Generation: gen, DirtyNodes: dirty}, nil
}

func collectRemovableNodes(nodes map[string]GenUiNode, rootID string, recursive bool) map[string]struct{} {
	toRemove := make(map[string]struct{})
	if !recursive {
		toRemove[rootID] = struct{}{}
		return toRemove
	}
	queue := []string{rootID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if _, seen := toRemove[cur]; seen {
			continue
		}
		toRemove[cur] = struct{}{}
		n, ok := nodes[cur]
		if !ok {
			continue
		}
		for _, child := range n.Kind.ChildIDs() {
			if _, seen := toRemove[child]; !seen {
				queue = append(queue, child)
			}
		}
	}
	return toRemove
}

// ResolveTree evaluates all expressions/templates and builds a concrete ResolvedDoc snapshot.

func (rt *GenUiRuntime) reindexNodeDeps(node *GenUiNode) {
	rt.removeNodeDeps(node.ID)
	deps := collectNodeDependencies(node, rt.limits.Eval)
	for key := range deps {
		if rt.keyDependents[key] == nil {
			rt.keyDependents[key] = make(map[string]struct{})
		}
		rt.keyDependents[key][node.ID] = struct{}{}
	}
	rt.nodeDeps[node.ID] = deps
}

func (rt *GenUiRuntime) removeNodeDeps(nodeID string) {
	oldDeps, ok := rt.nodeDeps[nodeID]
	if !ok {
		return
	}
	delete(rt.nodeDeps, nodeID)
	for key := range oldDeps {
		if nodes := rt.keyDependents[key]; nodes != nil {
			delete(nodes, nodeID)
			if len(nodes) == 0 {
				delete(rt.keyDependents, key)
			}
		}
	}
}

func (rt *GenUiRuntime) ensureAcyclic(nodeID string, candidateChildren []string) *GenUiError {
	return rt.ensureAcyclicWithOverride(nodeID, candidateChildren, nil)
}

func (rt *GenUiRuntime) ensureAcyclicWithOverride(nodeID string, candidateChildren []string, extraNode *GenUiNode) *GenUiError {
	visited := make(map[string]struct{})
	stack := slices.Clone(candidateChildren)
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == nodeID {
			return &GenUiError{Code: ErrCodeCycleDetected, NodeID: nodeID}
		}
		if _, seen := visited[cur]; seen {
			continue
		}
		visited[cur] = struct{}{}
		if extraNode != nil && extraNode.ID == cur {
			stack = append(stack, extraNode.Kind.ChildIDs()...)
			continue
		}
		if existing, ok := rt.doc.Nodes[cur]; ok {
			stack = append(stack, existing.Kind.ChildIDs()...)
		}
	}
	return nil
}

func collectNodeDependencies(node *GenUiNode, limits EvalLimits) map[string]struct{} {
	keys := make(map[string]struct{})
	addExpr := func(src ExprSource) { collectExprSourceDeps(src, limits, keys) }
	addText := func(t TextExpr) { collectTextExprDeps(t, limits, keys) }
	addOptText := func(p *TextExpr) {
		if p != nil {
			addText(*p)
		}
	}
	if node.Visible != nil {
		addExpr(*node.Visible)
	}
	k := node.Kind
	if k.Bind != "" {
		keys[k.Bind] = struct{}{}
	}
	addOptText(k.Title)
	addOptText(k.Subtitle)
	addOptText(k.Label)
	addOptText(k.Delta)
	switch k.Kind {
	case KindTabs:
		for _, tab := range k.Tabs {
			addText(tab.Label)
		}
	case KindText:
		addText(k.TextValue)
	case KindMarkdown:
		addText(k.MarkdownText)
	case KindMetric:
		collectValueExprDeps(k.ValueExpr, limits, keys)
	case KindProgress:
		collectValueExprDeps(k.ValueExpr, limits, keys)
		collectValueExprDeps(k.MaxExpr, limits, keys)
	case KindCallout:
		addText(k.Body)
	case KindTable:
		for _, col := range k.TableColumns {
			addText(col.Label)
		}
		if k.TableRows.IsExpr {
			addExpr(k.TableRows.Expr)
		} else {
			for _, row := range k.TableRows.Static {
				for _, cell := range row {
					addText(cell)
				}
			}
		}
	case KindSelect:
		for _, opt := range k.Options {
			addText(opt.Label)
		}
	case KindChart:
		if k.ChartSource.Mode == ChartModeTemplate {
			addText(k.ChartSource.Template)
		} else {
			addOptText(k.ChartSource.XLabel)
			addOptText(k.ChartSource.YLabel)
			if k.ChartSource.Categories.IsExpr {
				addExpr(k.ChartSource.Categories.Expr)
			} else {
				for _, c := range k.ChartSource.Categories.Static {
					addText(c)
				}
			}
			for _, s := range k.ChartSource.Series {
				addText(s.Name)
				if s.Values.IsExpr {
					addExpr(s.Values.Expr)
				}
			}
		}
	case KindDiagram:
		addText(k.DiagramSource)
	case KindCanvas:
		addText(k.CanvasData)
	case KindCodeBlock:
		addText(k.Code)
	}
	return keys
}

func collectExprSourceDeps(src ExprSource, limits EvalLimits, keys map[string]struct{}) {
	if expr, err := ParseExprWithLimits(string(src), limits); err == nil {
		for _, k := range ReferencedKeys(expr) {
			keys[k] = struct{}{}
		}
	}
}

func collectTextExprDeps(text TextExpr, limits EvalLimits, keys map[string]struct{}) {
	if tpl, err := ParseTemplateWithLimits(string(text), limits); err == nil {
		for _, k := range TemplateReferencedKeys(tpl) {
			keys[k] = struct{}{}
		}
	}
}

func collectValueExprDeps(val ValueExpr, limits EvalLimits, keys map[string]struct{}) {
	switch val.Kind {
	case ValueExprExpr:
		collectExprSourceDeps(val.Expr, limits, keys)
	case ValueExprTemplate:
		collectTextExprDeps(val.Template, limits, keys)
	}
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

func validateNode(node *GenUiNode) *GenUiError {
	if strings.TrimSpace(node.ID) == "" {
		return &GenUiError{Code: ErrCodeInvalidNodeProp, ID: node.ID, Message: "node id must not be empty"}
	}
	k := node.Kind
	switch k.Kind {
	case KindStack:
		if k.Gap != nil && (math.IsNaN(float64(*k.Gap)) || math.IsInf(float64(*k.Gap), 0) || *k.Gap < 0) {
			return &GenUiError{Code: ErrCodeInvalidNodeProp, ID: node.ID, Message: "stack gap must be finite and non-negative"}
		}
	case KindGrid:
		if k.Columns == 0 {
			return &GenUiError{Code: ErrCodeInvalidNodeProp, ID: node.ID, Message: "grid columns must be >= 1"}
		}
		if k.Gap != nil && (math.IsNaN(float64(*k.Gap)) || math.IsInf(float64(*k.Gap), 0) || *k.Gap < 0) {
			return &GenUiError{Code: ErrCodeInvalidNodeProp, ID: node.ID, Message: "grid gap must be finite and non-negative"}
		}
	case KindTabs, KindSwitch, KindSelect:
		if strings.TrimSpace(k.Bind) == "" {
			return &GenUiError{Code: ErrCodeInvalidNodeProp, ID: node.ID, Message: "control `bind` key must not be empty"}
		}
	case KindSlider:
		if strings.TrimSpace(k.Bind) == "" {
			return &GenUiError{Code: ErrCodeInvalidNodeProp, ID: node.ID, Message: "slider `bind` key must not be empty"}
		}
		if math.IsNaN(k.Min) || math.IsInf(k.Min, 0) || math.IsNaN(k.Max) || math.IsInf(k.Max, 0) || math.IsNaN(k.Step) || math.IsInf(k.Step, 0) || k.Min > k.Max || k.Step <= 0 {
			return &GenUiError{Code: ErrCodeInvalidNodeProp, ID: node.ID, Message: fmt.Sprintf("invalid slider bounds min=%g, max=%g, step=%g", k.Min, k.Max, k.Step)}
		}
	}
	return nil
}

func appendChildToKind(parent *GenUiNode, childID string, tabID *string) *GenUiError {
	switch parent.Kind.Kind {
	case KindStack, KindGrid, KindCard:
		if !slices.Contains(parent.Kind.Children, childID) {
			parent.Kind.Children = append(parent.Kind.Children, childID)
		}
		return nil
	case KindTabs:
		var target *TabItem
		if tabID != nil {
			for i := range parent.Kind.Tabs {
				if parent.Kind.Tabs[i].ID == *tabID {
					target = &parent.Kind.Tabs[i]
					break
				}
			}
			if target == nil {
				return &GenUiError{Code: ErrCodeTabNotFound, NodeID: parent.ID, TabID: *tabID}
			}
		} else {
			if len(parent.Kind.Tabs) == 0 {
				return &GenUiError{Code: ErrCodeTabNotFound, NodeID: parent.ID, TabID: ""}
			}
			target = &parent.Kind.Tabs[0]
		}
		if !slices.Contains(target.Children, childID) {
			target.Children = append(target.Children, childID)
		}
		return nil
	default:
		return &GenUiError{Code: ErrCodeNotAContainer, ID: parent.ID, Kind: parent.Kind.KindName()}
	}
}
