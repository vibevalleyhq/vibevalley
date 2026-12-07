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
		title := op.Title
		rt.doc.Title = &title
		if op.Subtitle != nil {
			sub := *op.Subtitle
			rt.doc.Subtitle = &sub
		}
		rt.doc.Generation++
		return PatchOutcome{Generation: rt.doc.Generation}, nil

	case OpStateInit:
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

	case OpSetNode:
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

	case OpAppendChild:
		parentOrig, ok := rt.doc.Nodes[op.ParentID]
		if !ok {
			return PatchOutcome{}, &GenUiError{Code: ErrCodeNodeNotFound, ID: op.ParentID}
		}
		if op.Node != nil {
			if op.Node.ID != op.ChildID {
				return PatchOutcome{}, &GenUiError{Code: ErrCodeChildIDMismatch, ChildID: op.ChildID, NodeID: op.Node.ID}
			}
			if err := validateNode(op.Node); err != nil {
				return PatchOutcome{}, err
			}
			if _, exists := rt.doc.Nodes[op.Node.ID]; !exists && len(rt.doc.Nodes) >= rt.limits.MaxNodes {
				return PatchOutcome{}, &GenUiError{Code: ErrCodeNodeLimitExceeded, Limit: rt.limits.MaxNodes}
			}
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

	case OpUpdateProps:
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

	case OpRemoveNode:
		if _, ok := rt.doc.Nodes[op.ID]; !ok {
			return PatchOutcome{}, &GenUiError{Code: ErrCodeNodeNotFound, ID: op.ID}
		}
		toRemove := make(map[string]struct{})
		if op.Recursive {
			queue := []string{op.ID}
			for len(queue) > 0 {
				cur := queue[0]
				queue = queue[1:]
				if _, seen := toRemove[cur]; seen {
					continue
				}
				toRemove[cur] = struct{}{}
				if n, ok := rt.doc.Nodes[cur]; ok {
					for _, child := range n.Kind.ChildIDs() {
						if _, seen := toRemove[child]; !seen {
							queue = append(queue, child)
						}
					}
				}
			}
		} else {
			toRemove[op.ID] = struct{}{}
		}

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

	case OpDone:
		rt.doc.Complete = true
		rt.doc.Generation++
		return PatchOutcome{Generation: rt.doc.Generation}, nil
	default:
		return PatchOutcome{}, &GenUiError{Code: ErrCodeInvalidPatchJSON, Message: fmt.Sprintf("unknown patch op %q", op.Op)}
	}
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
		Title:         rt.doc.Title,
		Subtitle:      rt.doc.Subtitle,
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

	if node.Visible != nil {
		val, err := rt.evalExprSource(*node.Visible)
		if err != nil {
			*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: id, Field: "visible", Error: *err})
		} else if !val.IsTruthy() {
			return nil
		}
	}

	k := node.Kind
	rk := ResolvedNodeKind{Kind: k.Kind}
	switch k.Kind {
	case KindStack:
		rk.Direction = k.Direction
		if rk.Direction == "" {
			rk.Direction = StackVertical
		}
		rk.Gap = 12.0
		if k.Gap != nil {
			rk.Gap = *k.Gap
		}
		rk.Align = AlignStretch
		if k.Align != nil {
			rk.Align = *k.Align
		}
		rk.Children = rt.resolveChildren(k.Children, depth+1, visited, diagnostics)
	case KindGrid:
		rk.Columns = k.Columns
		rk.Gap = 12.0
		if k.Gap != nil {
			rk.Gap = *k.Gap
		}
		rk.Children = rt.resolveChildren(k.Children, depth+1, visited, diagnostics)
	case KindCard:
		if k.Title != nil {
			t := rt.evalTextOrRecord(id, "title", *k.Title, diagnostics)
			rk.Title = &t
		}
		if k.Subtitle != nil {
			s := rt.evalTextOrRecord(id, "subtitle", *k.Subtitle, diagnostics)
			rk.Subtitle = &s
		}
		rk.Children = rt.resolveChildren(k.Children, depth+1, visited, diagnostics)
	case KindTabs:
		rk.Bind = k.Bind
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
				Label:    rt.evalTextOrRecord(id, "tabs.label", tab.Label, diagnostics),
				Active:   tab.ID == activeTab,
				Children: rt.resolveChildren(tab.Children, depth+1, visited, diagnostics),
			}
		}
	case KindDivider:
		if k.Label != nil {
			l := rt.evalTextOrRecord(id, "label", *k.Label, diagnostics)
			rk.LabelOpt = &l
		}
	case KindText:
		rk.ValueText = rt.evalTextOrRecord(id, "value", k.TextValue, diagnostics)
		rk.Tone = k.Tone
		if rk.Tone == "" {
			rk.Tone = ToneDefault
		}
		rk.Size = k.Size
		if rk.Size == "" {
			rk.Size = TextMd
		}
	case KindMarkdown:
		rk.Text = rt.evalTextOrRecord(id, "text", k.MarkdownText, diagnostics)
	case KindMetric:
		if k.Label != nil {
			rk.Label = rt.evalTextOrRecord(id, "label", *k.Label, diagnostics)
		}
		rawVal := rt.evalValueExprOrRecord(id, "value", k.ValueExpr, diagnostics)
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
		if k.Delta != nil {
			d := rt.evalTextOrRecord(id, "delta", *k.Delta, diagnostics)
			rk.Delta = &d
		}
	case KindBadge:
		if k.Label != nil {
			rk.Label = rt.evalTextOrRecord(id, "label", *k.Label, diagnostics)
		}
		rk.Tone = k.Tone
		if rk.Tone == "" {
			rk.Tone = ToneDefault
		}
	case KindProgress:
		rawVal := rt.evalValueExprOrRecord(id, "value", k.ValueExpr, diagnostics)
		rawMax := rt.evalValueExprOrRecord(id, "max", k.MaxExpr, diagnostics)
		numVal := extractNumericOrRecord(id, "value", rawVal, 0.0, diagnostics)
		numMax := extractNumericOrRecord(id, "max", rawMax, 100.0, diagnostics)
		ratio := 0.0
		if numMax > 0 {
			ratio = math.Min(1.0, math.Max(0.0, numVal/numMax))
		}
		rk.NumValue = numVal
		rk.Max = numMax
		rk.Ratio = ratio
		if k.Label != nil {
			l := rt.evalTextOrRecord(id, "label", *k.Label, diagnostics)
			rk.LabelOpt = &l
		}
	case KindCallout:
		rk.CalloutKind = k.CalloutKind
		if rk.CalloutKind == "" {
			rk.CalloutKind = CalloutInfo
		}
		if k.Title != nil {
			t := rt.evalTextOrRecord(id, "title", *k.Title, diagnostics)
			rk.Title = &t
		}
		rk.Body = rt.evalTextOrRecord(id, "body", k.Body, diagnostics)
	case KindTable:
		cols := make([]ResolvedTableColumn, len(k.TableColumns))
		for i, col := range k.TableColumns {
			align := TextAlignLeft
			if col.Align != nil {
				align = *col.Align
			}
			cols[i] = ResolvedTableColumn{
				Key:    col.Key,
				Label:  rt.evalTextOrRecord(id, "columns.label", col.Label, diagnostics),
				Align:  align,
				Format: col.Format,
			}
		}
		rk.TableColumns = cols
		rk.TableRows = rt.resolveTableRows(id, cols, k.TableRows, diagnostics)
	case KindSlider:
		rk.Bind = k.Bind
		if k.Label != nil {
			rk.Label = rt.evalTextOrRecord(id, "label", *k.Label, diagnostics)
		}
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
		rk.Bind = k.Bind
		if k.Label != nil {
			rk.Label = rt.evalTextOrRecord(id, "label", *k.Label, diagnostics)
		}
		if v, ok := rt.state.Get(k.Bind); ok {
			rk.Checked = v.IsTruthy()
		}
	case KindSelect:
		rk.Bind = k.Bind
		if k.Label != nil {
			rk.Label = rt.evalTextOrRecord(id, "label", *k.Label, diagnostics)
		}
		opts := make([]ResolvedSelectOption, len(k.Options))
		for i, o := range k.Options {
			opts[i] = ResolvedSelectOption{
				Value: o.Value,
				Label: rt.evalTextOrRecord(id, "options.label", o.Label, diagnostics),
			}
		}
		selected := ""
		if v, ok := rt.state.Get(k.Bind); ok {
			selected = v.ToDisplayString()
		} else if len(opts) > 0 {
			selected = opts[0].Value
		}
		rk.Selected = selected
		rk.Options = opts
	case KindChart:
		var title, subtitle *string
		if k.Title != nil {
			t := rt.evalTextOrRecord(id, "title", *k.Title, diagnostics)
			title = &t
		}
		if k.Subtitle != nil {
			s := rt.evalTextOrRecord(id, "subtitle", *k.Subtitle, diagnostics)
			subtitle = &s
		}
		rk.Chart = &ResolvedChart{
			Title:    title,
			Subtitle: subtitle,
			Width:    k.Width,
			Height:   k.Height,
			Content:  rt.resolveChartSource(id, k.ChartSource, diagnostics),
		}
	case KindDiagram:
		rk.Source = rt.evalTextOrRecord(id, "source", k.DiagramSource, diagnostics)
	case KindCanvas:
		rk.Data = rt.evalTextOrRecord(id, "data", k.CanvasData, diagnostics)
	case KindCodeBlock:
		rk.Code = rt.evalTextOrRecord(id, "code", k.Code, diagnostics)
		rk.Language = k.Language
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

func (rt *GenUiRuntime) resolveTableRows(nodeID string, columns []ResolvedTableColumn, rows TableRows, diagnostics *[]ResolveDiagnostic) []ResolvedTableRow {
	if !rows.IsExpr {
		out := make([]ResolvedTableRow, len(rows.Static))
		for i, row := range rows.Static {
			cells := make([]string, len(row))
			for j, cell := range row {
				cells[j] = rt.evalTextOrRecord(nodeID, "rows.cell", cell, diagnostics)
			}
			out[i] = ResolvedTableRow{Cells: cells}
		}
		return out
	}
	val, err := rt.evalExprSource(rows.Expr)
	if err != nil {
		*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: nodeID, Field: "rows", Error: *err})
		return nil
	}
	if val.Kind != ValueList {
		*diagnostics = append(*diagnostics, ResolveDiagnostic{
			NodeID: nodeID,
			Field:  "rows",
			Error:  GenUiError{Code: ErrCodeTypeMismatch, Context: "table rows", Expected: "list", Actual: val.TypeName()},
		})
		return nil
	}
	out := make([]ResolvedTableRow, 0, len(val.List))
	for _, item := range val.List {
		switch item.Kind {
		case ValueRecord:
			cells := make([]string, len(columns))
			for i, col := range columns {
				v, ok := item.GetField(col.Key)
				if !ok {
					v = NullValue()
				}
				cells[i] = formatTableCell(nodeID, col.Key, v, col.Format, diagnostics)
			}
			out = append(out, ResolvedTableRow{Cells: cells})
		case ValueList:
			cells := make([]string, len(columns))
			for i, col := range columns {
				v := NullValue()
				if i < len(item.List) {
					v = item.List[i]
				}
				cells[i] = formatTableCell(nodeID, col.Key, v, col.Format, diagnostics)
			}
			out = append(out, ResolvedTableRow{Cells: cells})
		default:
			if len(columns) > 0 {
				cells := make([]string, len(columns))
				cells[0] = formatTableCell(nodeID, columns[0].Key, item, columns[0].Format, diagnostics)
				out = append(out, ResolvedTableRow{Cells: cells})
			} else {
				out = append(out, ResolvedTableRow{Cells: []string{item.ToDisplayString()}})
			}
		}
	}
	return out
}

func (rt *GenUiRuntime) resolveChartSource(nodeID string, source ChartSource, diagnostics *[]ResolveDiagnostic) ResolvedChartContent {
	if source.Mode == ChartModeTemplate {
		return ResolvedChartContent{
			Mode:     "spec_json",
			SpecJSON: rt.evalTextOrRecord(nodeID, "source.template", source.Template, diagnostics),
		}
	}
	var cats []string
	if !source.Categories.IsExpr {
		cats = make([]string, len(source.Categories.Static))
		for i, c := range source.Categories.Static {
			cats[i] = rt.evalTextOrRecord(nodeID, "source.categories", c, diagnostics)
		}
	} else {
		val, err := rt.evalExprSource(source.Categories.Expr)
		if err != nil {
			*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: nodeID, Field: "source.categories", Error: *err})
		} else if val.Kind != ValueList {
			*diagnostics = append(*diagnostics, ResolveDiagnostic{
				NodeID: nodeID,
				Field:  "source.categories",
				Error:  GenUiError{Code: ErrCodeTypeMismatch, Context: "chart categories", Expected: "list", Actual: val.TypeName()},
			})
		} else {
			cats = make([]string, len(val.List))
			for i, item := range val.List {
				cats[i] = item.ToDisplayString()
			}
		}
	}

	resolvedSeries := make([]ResolvedChartSeries, len(source.Series))
	for si, s := range source.Series {
		name := rt.evalTextOrRecord(nodeID, "source.series.name", s.Name, diagnostics)
		var vals []*float64
		if !s.Values.IsExpr {
			vals = slices.Clone(s.Values.Static)
		} else {
			v, err := rt.evalExprSource(s.Values.Expr)
			if err != nil {
				*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: nodeID, Field: "source.series.values", Error: *err})
			} else if v.Kind != ValueList {
				*diagnostics = append(*diagnostics, ResolveDiagnostic{
					NodeID: nodeID,
					Field:  "source.series.values",
					Error:  GenUiError{Code: ErrCodeTypeMismatch, Context: "chart series values", Expected: "list", Actual: v.TypeName()},
				})
			} else {
				vals = make([]*float64, 0, len(v.List))
				for _, item := range v.List {
					switch item.Kind {
					case ValueNumber:
						if !math.IsNaN(item.Number) && !math.IsInf(item.Number, 0) {
							n := item.Number
							vals = append(vals, &n)
						} else {
							*diagnostics = append(*diagnostics, ResolveDiagnostic{
								NodeID: nodeID,
								Field:  "source.series.values",
								Error:  GenUiError{Code: ErrCodeTypeMismatch, Context: "chart series element", Expected: "number or null", Actual: item.TypeName()},
							})
							vals = append(vals, nil)
						}
					case ValueNull:
						vals = append(vals, nil)
					default:
						*diagnostics = append(*diagnostics, ResolveDiagnostic{
							NodeID: nodeID,
							Field:  "source.series.values",
							Error:  GenUiError{Code: ErrCodeTypeMismatch, Context: "chart series element", Expected: "number or null", Actual: item.TypeName()},
						})
						vals = append(vals, nil)
					}
				}
			}
		}
		resolvedSeries[si] = ResolvedChartSeries{Name: name, Values: vals, Color: s.Color}
	}

	var xLabel, yLabel *string
	if source.XLabel != nil {
		xl := rt.evalTextOrRecord(nodeID, "source.x_label", *source.XLabel, diagnostics)
		xLabel = &xl
	}
	if source.YLabel != nil {
		yl := rt.evalTextOrRecord(nodeID, "source.y_label", *source.YLabel, diagnostics)
		yLabel = &yl
	}
	return ResolvedChartContent{
		Mode: "reactive",
		Reactive: &ResolvedReactiveChart{
			ChartKind:  source.ChartKind,
			XLabel:     xLabel,
			YLabel:     yLabel,
			YFormat:    source.YFormat,
			Categories: cats,
			Series:     resolvedSeries,
		},
	}
}

func (rt *GenUiRuntime) evalExprSource(src ExprSource) (StateValue, *GenUiError) {
	expr, err := ParseExprWithLimits(string(src), rt.limits.Eval)
	if err != nil {
		return StateValue{}, err
	}
	return EvalExpr(expr, rt.state, rt.limits.Eval)
}

func (rt *GenUiRuntime) evalTextOrRecord(nodeID, field string, text TextExpr, diagnostics *[]ResolveDiagnostic) string {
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

func (rt *GenUiRuntime) evalValueExprOrRecord(nodeID, field string, expr ValueExpr, diagnostics *[]ResolveDiagnostic) StateValue {
	switch expr.Kind {
	case ValueExprLiteral:
		return expr.Literal.Clone()
	case ValueExprExpr:
		val, err := rt.evalExprSource(expr.Expr)
		if err != nil {
			*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: nodeID, Field: field, Error: *err})
			return NullValue()
		}
		return val
	case ValueExprTemplate:
		return TextValue(rt.evalTextOrRecord(nodeID, field, expr.Template, diagnostics))
	default:
		return NullValue()
	}
}

func extractNumericOrRecord(nodeID, field string, value StateValue, fallback float64, diagnostics *[]ResolveDiagnostic) float64 {
	if value.Kind == ValueNumber && !math.IsNaN(value.Number) && !math.IsInf(value.Number, 0) {
		return value.Number
	}
	if value.Kind == ValueNull {
		return fallback
	}
	*diagnostics = append(*diagnostics, ResolveDiagnostic{
		NodeID: nodeID,
		Field:  field,
		Error:  GenUiError{Code: ErrCodeTypeMismatch, Context: "progress " + field, Expected: "number", Actual: value.TypeName()},
	})
	return fallback
}

func formatTableCell(nodeID, colKey string, value StateValue, format *FormatKind, diagnostics *[]ResolveDiagnostic) string {
	if format == nil {
		return value.ToDisplayString()
	}
	rendered, err := FormatValue(value, *format, nil)
	if err != nil {
		*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: nodeID, Field: "table." + colKey, Error: *err})
		return value.ToDisplayString()
	}
	return rendered
}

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
	if node.Visible != nil {
		collectExprSourceDeps(*node.Visible, limits, keys)
	}
	k := node.Kind
	switch k.Kind {
	case KindCard:
		if k.Title != nil {
			collectTextExprDeps(*k.Title, limits, keys)
		}
		if k.Subtitle != nil {
			collectTextExprDeps(*k.Subtitle, limits, keys)
		}
	case KindTabs:
		keys[k.Bind] = struct{}{}
		for _, tab := range k.Tabs {
			collectTextExprDeps(tab.Label, limits, keys)
		}
	case KindDivider:
		if k.Label != nil {
			collectTextExprDeps(*k.Label, limits, keys)
		}
	case KindText:
		collectTextExprDeps(k.TextValue, limits, keys)
	case KindMarkdown:
		collectTextExprDeps(k.MarkdownText, limits, keys)
	case KindMetric:
		if k.Label != nil {
			collectTextExprDeps(*k.Label, limits, keys)
		}
		collectValueExprDeps(k.ValueExpr, limits, keys)
		if k.Delta != nil {
			collectTextExprDeps(*k.Delta, limits, keys)
		}
	case KindBadge:
		if k.Label != nil {
			collectTextExprDeps(*k.Label, limits, keys)
		}
	case KindProgress:
		collectValueExprDeps(k.ValueExpr, limits, keys)
		collectValueExprDeps(k.MaxExpr, limits, keys)
		if k.Label != nil {
			collectTextExprDeps(*k.Label, limits, keys)
		}
	case KindCallout:
		if k.Title != nil {
			collectTextExprDeps(*k.Title, limits, keys)
		}
		collectTextExprDeps(k.Body, limits, keys)
	case KindTable:
		for _, col := range k.TableColumns {
			collectTextExprDeps(col.Label, limits, keys)
		}
		if k.TableRows.IsExpr {
			collectExprSourceDeps(k.TableRows.Expr, limits, keys)
		} else {
			for _, row := range k.TableRows.Static {
				for _, cell := range row {
					collectTextExprDeps(cell, limits, keys)
				}
			}
		}
	case KindSlider, KindSwitch:
		keys[k.Bind] = struct{}{}
		if k.Label != nil {
			collectTextExprDeps(*k.Label, limits, keys)
		}
	case KindSelect:
		keys[k.Bind] = struct{}{}
		if k.Label != nil {
			collectTextExprDeps(*k.Label, limits, keys)
		}
		for _, opt := range k.Options {
			collectTextExprDeps(opt.Label, limits, keys)
		}
	case KindChart:
		if k.Title != nil {
			collectTextExprDeps(*k.Title, limits, keys)
		}
		if k.Subtitle != nil {
			collectTextExprDeps(*k.Subtitle, limits, keys)
		}
		if k.ChartSource.Mode == ChartModeTemplate {
			collectTextExprDeps(k.ChartSource.Template, limits, keys)
		} else {
			if k.ChartSource.XLabel != nil {
				collectTextExprDeps(*k.ChartSource.XLabel, limits, keys)
			}
			if k.ChartSource.YLabel != nil {
				collectTextExprDeps(*k.ChartSource.YLabel, limits, keys)
			}
			if k.ChartSource.Categories.IsExpr {
				collectExprSourceDeps(k.ChartSource.Categories.Expr, limits, keys)
			} else {
				for _, c := range k.ChartSource.Categories.Static {
					collectTextExprDeps(c, limits, keys)
				}
			}
			for _, s := range k.ChartSource.Series {
				collectTextExprDeps(s.Name, limits, keys)
				if s.Values.IsExpr {
					collectExprSourceDeps(s.Values.Expr, limits, keys)
				}
			}
		}
	case KindDiagram:
		collectTextExprDeps(k.DiagramSource, limits, keys)
	case KindCanvas:
		collectTextExprDeps(k.CanvasData, limits, keys)
	case KindCodeBlock:
		collectTextExprDeps(k.Code, limits, keys)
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

func applyPropsPatch(node *GenUiNode, patch PropsPatch) *GenUiError {
	if node.Kind.Kind != patch.Kind {
		return &GenUiError{
			Code:     ErrCodeNodeKindMismatch,
			ID:       node.ID,
			Expected: node.Kind.KindName(),
			Actual:   patch.KindName(),
		}
	}
	k := &node.Kind
	switch patch.Kind {
	case KindStack:
		if patch.Direction != nil {
			k.Direction = *patch.Direction
		}
		patch.Gap.Apply(&k.Gap)
		patch.Align.Apply(&k.Align)
		if patch.Children != nil {
			k.Children = slices.Clone(*patch.Children)
		}
	case KindGrid:
		if patch.Columns != nil {
			k.Columns = *patch.Columns
		}
		patch.Gap.Apply(&k.Gap)
		if patch.Children != nil {
			k.Children = slices.Clone(*patch.Children)
		}
	case KindCard:
		patch.Title.Apply(&k.Title)
		patch.Subtitle.Apply(&k.Subtitle)
		if patch.Children != nil {
			k.Children = slices.Clone(*patch.Children)
		}
	case KindTabs:
		if patch.Bind != nil {
			k.Bind = *patch.Bind
		}
		if patch.Tabs != nil {
			k.Tabs = slices.Clone(*patch.Tabs)
		}
	case KindDivider:
		patch.LabelPatch.Apply(&k.Label)
	case KindText:
		if patch.TextValue != nil {
			k.TextValue = *patch.TextValue
		}
		if patch.Tone != nil {
			k.Tone = *patch.Tone
		}
		if patch.Size != nil {
			k.Size = *patch.Size
		}
	case KindMarkdown:
		if patch.MarkdownText != nil {
			k.MarkdownText = *patch.MarkdownText
		}
	case KindMetric:
		if patch.LabelReq != nil {
			v := *patch.LabelReq
			k.Label = &v
		}
		if patch.ValueExpr != nil {
			k.ValueExpr = *patch.ValueExpr
		}
		patch.Delta.Apply(&k.Delta)
		patch.Format.Apply(&k.Format)
	case KindBadge:
		if patch.LabelReq != nil {
			v := *patch.LabelReq
			k.Label = &v
		}
		if patch.Tone != nil {
			k.Tone = *patch.Tone
		}
	case KindProgress:
		if patch.ValueExpr != nil {
			k.ValueExpr = *patch.ValueExpr
		}
		if patch.MaxExpr != nil {
			k.MaxExpr = *patch.MaxExpr
		}
		patch.LabelPatch.Apply(&k.Label)
	case KindCallout:
		if patch.CalloutKind != nil {
			k.CalloutKind = *patch.CalloutKind
		}
		patch.Title.Apply(&k.Title)
		if patch.Body != nil {
			k.Body = *patch.Body
		}
	case KindTable:
		if patch.TableColumns != nil {
			k.TableColumns = slices.Clone(*patch.TableColumns)
		}
		if patch.TableRows != nil {
			k.TableRows = *patch.TableRows
		}
	case KindSlider:
		if patch.Bind != nil {
			k.Bind = *patch.Bind
		}
		if patch.LabelReq != nil {
			v := *patch.LabelReq
			k.Label = &v
		}
		if patch.Min != nil {
			k.Min = *patch.Min
		}
		if patch.Max != nil {
			k.Max = *patch.Max
		}
		if patch.Step != nil {
			k.Step = *patch.Step
		}
		patch.Unit.Apply(&k.Unit)
	case KindSwitch:
		if patch.Bind != nil {
			k.Bind = *patch.Bind
		}
		if patch.LabelReq != nil {
			v := *patch.LabelReq
			k.Label = &v
		}
	case KindSelect:
		if patch.Bind != nil {
			k.Bind = *patch.Bind
		}
		if patch.LabelReq != nil {
			v := *patch.LabelReq
			k.Label = &v
		}
		if patch.Options != nil {
			k.Options = slices.Clone(*patch.Options)
		}
	case KindChart:
		patch.Title.Apply(&k.Title)
		patch.Subtitle.Apply(&k.Subtitle)
		patch.Width.Apply(&k.Width)
		patch.Height.Apply(&k.Height)
		if patch.ChartSource != nil {
			k.ChartSource = *patch.ChartSource
		}
	case KindDiagram:
		if patch.DiagramSrc != nil {
			k.DiagramSource = *patch.DiagramSrc
		}
	case KindCanvas:
		if patch.CanvasData != nil {
			k.CanvasData = *patch.CanvasData
		}
	case KindCodeBlock:
		if patch.Code != nil {
			k.Code = *patch.Code
		}
		patch.Language.Apply(&k.Language)
	}
	return nil
}

func detachChildren(kind *NodeKind, removed map[string]struct{}) bool {
	switch kind.Kind {
	case KindStack, KindGrid, KindCard:
		before := len(kind.Children)
		kind.Children = slices.DeleteFunc(slices.Clone(kind.Children), func(c string) bool {
			_, ok := removed[c]
			return ok
		})
		return len(kind.Children) != before
	case KindTabs:
		changed := false
		tabs := slices.Clone(kind.Tabs)
		for i := range tabs {
			before := len(tabs[i].Children)
			tabs[i].Children = slices.DeleteFunc(slices.Clone(tabs[i].Children), func(c string) bool {
				_, ok := removed[c]
				return ok
			})
			if len(tabs[i].Children) != before {
				changed = true
			}
		}
		if changed {
			kind.Tabs = tabs
		}
		return changed
	default:
		return false
	}
}

func cloneNode(n GenUiNode) GenUiNode {
	cp := n
	cp.Kind.Children = slices.Clone(n.Kind.Children)
	if n.Kind.Tabs != nil {
		cp.Kind.Tabs = make([]TabItem, len(n.Kind.Tabs))
		for i, t := range n.Kind.Tabs {
			cp.Kind.Tabs[i] = TabItem{ID: t.ID, Label: t.Label, Children: slices.Clone(t.Children)}
		}
	}
	return cp
}
