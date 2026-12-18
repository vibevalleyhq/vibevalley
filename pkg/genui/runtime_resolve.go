package genui

import (
	"math"
	"slices"
)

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

	if !isNodeVisible(rt, id, node.Visible, diagnostics) {
		return nil
	}

	return &ResolvedNode{
		ID:         node.ID,
		Generation: node.Generation,
		Kind:       resolveNodeKind(rt, id, node.Kind, depth, visited, diagnostics),
	}
}

func isNodeVisible(rt *GenUiRuntime, id string, visible *ExprSource, diagnostics *[]ResolveDiagnostic) bool {
	if visible == nil {
		return true
	}
	val, err := rt.evalExprSource(*visible)
	if err != nil {
		*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: id, Field: "visible", Error: *err})
		return true
	}
	return val.IsTruthy()
}

func resolveNodeKind(rt *GenUiRuntime, id string, k NodeKind, depth int, visited map[string]struct{}, diagnostics *[]ResolveDiagnostic) ResolvedNodeKind {
	switch k.Kind {
	case KindStack, KindGrid, KindCard, KindTabs, KindDivider:
		return resolveLayoutKind(rt, id, k, depth, visited, diagnostics)
	case KindText, KindMarkdown, KindMetric, KindBadge, KindProgress, KindCallout, KindTable:
		return resolveDisplayKind(rt, id, k, diagnostics)
	case KindSlider, KindSwitch, KindSelect:
		return resolveInputKind(rt, id, k, diagnostics)
	case KindChart, KindDiagram, KindCanvas, KindCodeBlock:
		return resolveRichKind(rt, id, k, diagnostics)
	default:
		return ResolvedNodeKind{Kind: k.Kind}
	}
}

func evalOptText(rt *GenUiRuntime, id, field string, src *TextExpr, diagnostics *[]ResolveDiagnostic) *string {
	if src == nil {
		return nil
	}
	s := rt.evalTextOrRecord(id, field, *src, diagnostics)
	return &s
}

func evalOptLabel(rt *GenUiRuntime, id string, src *TextExpr, diagnostics *[]ResolveDiagnostic) string {
	if src == nil {
		return ""
	}
	return rt.evalTextOrRecord(id, "label", *src, diagnostics)
}

func resolveLayoutKind(rt *GenUiRuntime, id string, k NodeKind, depth int, visited map[string]struct{}, diagnostics *[]ResolveDiagnostic) ResolvedNodeKind {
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
		rk.Title = evalOptText(rt, id, "title", k.Title, diagnostics)
		rk.Subtitle = evalOptText(rt, id, "subtitle", k.Subtitle, diagnostics)
		rk.Children = rt.resolveChildren(k.Children, depth+1, visited, diagnostics)
	case KindTabs:
		return resolveTabsKind(rt, id, k, depth, visited, diagnostics)
	case KindDivider:
		rk.LabelOpt = evalOptText(rt, id, "label", k.Label, diagnostics)
	}
	return rk
}

func resolveTabsKind(rt *GenUiRuntime, id string, k NodeKind, depth int, visited map[string]struct{}, diagnostics *[]ResolveDiagnostic) ResolvedNodeKind {
	activeTab := resolveActiveTabID(rt, k.Bind, k.Tabs)
	tabs := make([]ResolvedTab, len(k.Tabs))
	for i, tab := range k.Tabs {
		tabs[i] = ResolvedTab{
			ID:       tab.ID,
			Label:    rt.evalTextOrRecord(id, "tabs.label", tab.Label, diagnostics),
			Active:   tab.ID == activeTab,
			Children: rt.resolveChildren(tab.Children, depth+1, visited, diagnostics),
		}
	}
	return ResolvedNodeKind{
		Kind:      KindTabs,
		Bind:      k.Bind,
		ActiveTab: activeTab,
		Tabs:      tabs,
	}
}

func resolveActiveTabID(rt *GenUiRuntime, bind string, tabs []TabItem) string {
	if boundVal, ok := rt.state.Get(bind); ok {
		candidate := boundVal.ToDisplayString()
		for _, tab := range tabs {
			if tab.ID == candidate {
				return candidate
			}
		}
	}
	if len(tabs) > 0 {
		return tabs[0].ID
	}
	return ""
}

func resolveDisplayKind(rt *GenUiRuntime, id string, k NodeKind, diagnostics *[]ResolveDiagnostic) ResolvedNodeKind {
	rk := ResolvedNodeKind{Kind: k.Kind}
	switch k.Kind {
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
		return resolveMetricKind(rt, id, k, diagnostics)
	case KindBadge:
		rk.Label = evalOptLabel(rt, id, k.Label, diagnostics)
		rk.Tone = k.Tone
		if rk.Tone == "" {
			rk.Tone = ToneDefault
		}
	case KindProgress:
		return resolveProgressKind(rt, id, k, diagnostics)
	case KindCallout:
		rk.CalloutKind = k.CalloutKind
		if rk.CalloutKind == "" {
			rk.CalloutKind = CalloutInfo
		}
		rk.Title = evalOptText(rt, id, "title", k.Title, diagnostics)
		rk.Body = rt.evalTextOrRecord(id, "body", k.Body, diagnostics)
	case KindTable:
		return resolveTableKind(rt, id, k, diagnostics)
	}
	return rk
}

func resolveMetricKind(rt *GenUiRuntime, id string, k NodeKind, diagnostics *[]ResolveDiagnostic) ResolvedNodeKind {
	rawVal := rt.evalValueExprOrRecord(id, "value", k.ValueExpr, diagnostics)
	valueText := rawVal.ToDisplayString()
	if k.Format != nil {
		if formatted, err := FormatValue(rawVal, *k.Format, nil); err != nil {
			*diagnostics = append(*diagnostics, ResolveDiagnostic{NodeID: id, Field: "format", Error: *err})
		} else {
			valueText = formatted
		}
	}
	return ResolvedNodeKind{
		Kind:      KindMetric,
		Label:     evalOptLabel(rt, id, k.Label, diagnostics),
		RawValue:  rawVal,
		ValueText: valueText,
		Format:    k.Format,
		Delta:     evalOptText(rt, id, "delta", k.Delta, diagnostics),
	}
}

func resolveProgressKind(rt *GenUiRuntime, id string, k NodeKind, diagnostics *[]ResolveDiagnostic) ResolvedNodeKind {
	rawVal := rt.evalValueExprOrRecord(id, "value", k.ValueExpr, diagnostics)
	rawMax := rt.evalValueExprOrRecord(id, "max", k.MaxExpr, diagnostics)
	numVal := extractNumericOrRecord(id, "value", rawVal, 0.0, diagnostics)
	numMax := extractNumericOrRecord(id, "max", rawMax, 100.0, diagnostics)
	ratio := 0.0
	if numMax > 0 {
		ratio = min(1.0, max(0.0, numVal/numMax))
	}
	return ResolvedNodeKind{
		Kind:     KindProgress,
		NumValue: numVal,
		Max:      numMax,
		Ratio:    ratio,
		LabelOpt: evalOptText(rt, id, "label", k.Label, diagnostics),
	}
}

func resolveTableKind(rt *GenUiRuntime, id string, k NodeKind, diagnostics *[]ResolveDiagnostic) ResolvedNodeKind {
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
	return ResolvedNodeKind{
		Kind:         KindTable,
		TableColumns: cols,
		TableRows:    rt.resolveTableRows(id, cols, k.TableRows, diagnostics),
	}
}

func resolveInputKind(rt *GenUiRuntime, id string, k NodeKind, diagnostics *[]ResolveDiagnostic) ResolvedNodeKind {
	rk := ResolvedNodeKind{
		Kind:  k.Kind,
		Bind:  k.Bind,
		Label: evalOptLabel(rt, id, k.Label, diagnostics),
	}
	switch k.Kind {
	case KindSlider:
		cur := k.Min
		if v, ok := rt.state.Get(k.Bind); ok {
			if n, ok := v.AsFloat64(); ok {
				cur = min(k.Max, max(k.Min, n))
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
	}
	return rk
}

func resolveRichKind(rt *GenUiRuntime, id string, k NodeKind, diagnostics *[]ResolveDiagnostic) ResolvedNodeKind {
	rk := ResolvedNodeKind{Kind: k.Kind}
	switch k.Kind {
	case KindChart:
		rk.Chart = &ResolvedChart{
			Title:    evalOptText(rt, id, "title", k.Title, diagnostics),
			Subtitle: evalOptText(rt, id, "subtitle", k.Subtitle, diagnostics),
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
	return rk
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

func setIf[T any](dst, src *T) {
	if src != nil {
		*dst = *src
	}
}

func setSliceIf[T any](dst, src *[]T) {
	if src != nil {
		*dst = slices.Clone(*src)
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
	setIf(&k.Direction, patch.Direction)
	setIf(&k.Columns, patch.Columns)
	setIf(&k.Bind, patch.Bind)
	setIf(&k.TextValue, patch.TextValue)
	setIf(&k.Tone, patch.Tone)
	setIf(&k.Size, patch.Size)
	setIf(&k.MarkdownText, patch.MarkdownText)
	setIf(&k.ValueExpr, patch.ValueExpr)
	setIf(&k.MaxExpr, patch.MaxExpr)
	setIf(&k.CalloutKind, patch.CalloutKind)
	setIf(&k.Body, patch.Body)
	setIf(&k.TableRows, patch.TableRows)
	setIf(&k.Min, patch.Min)
	setIf(&k.Max, patch.Max)
	setIf(&k.Step, patch.Step)
	setIf(&k.ChartSource, patch.ChartSource)
	setIf(&k.DiagramSource, patch.DiagramSrc)
	setIf(&k.CanvasData, patch.CanvasData)
	setIf(&k.Code, patch.Code)
	if patch.LabelReq != nil {
		v := *patch.LabelReq
		k.Label = &v
	}
	setSliceIf(&k.Children, patch.Children)
	setSliceIf(&k.Tabs, patch.Tabs)
	setSliceIf(&k.TableColumns, patch.TableColumns)
	setSliceIf(&k.Options, patch.Options)
	patch.Gap.Apply(&k.Gap)
	patch.Align.Apply(&k.Align)
	patch.Title.Apply(&k.Title)
	patch.Subtitle.Apply(&k.Subtitle)
	patch.LabelPatch.Apply(&k.Label)
	patch.Delta.Apply(&k.Delta)
	patch.Format.Apply(&k.Format)
	patch.Unit.Apply(&k.Unit)
	patch.Width.Apply(&k.Width)
	patch.Height.Apply(&k.Height)
	patch.Language.Apply(&k.Language)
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
