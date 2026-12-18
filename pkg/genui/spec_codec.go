package genui

import (
	"encoding/json"
	"errors"
	"fmt"
)

// nodeWire handles flat JSON wire encoding/decoding for all 17 GenUiNode kinds.
type nodeWireRaw struct {
	ID          *string         `json:"id"`
	Generation  uint64          `json:"generation"`
	Visible     *ExprSource     `json:"visible,omitempty"`
	Kind        NodeKindTag     `json:"kind"`
	Direction   StackDirection  `json:"direction,omitempty"`
	Columns     json.RawMessage `json:"columns,omitempty"`
	Gap         *float32        `json:"gap,omitempty"`
	Align       *Align          `json:"align,omitempty"`
	Children    *[]string       `json:"children,omitempty"`
	Title       *TextExpr       `json:"title,omitempty"`
	Subtitle    *TextExpr       `json:"subtitle,omitempty"`
	Bind        *string         `json:"bind,omitempty"`
	Tabs        *[]TabItem      `json:"tabs,omitempty"`
	Label       *TextExpr       `json:"label,omitempty"`
	Value       json.RawMessage `json:"value,omitempty"`
	Tone        Tone            `json:"tone,omitempty"`
	Size        TextSize        `json:"size,omitempty"`
	Text        *TextExpr       `json:"text,omitempty"`
	Delta       *TextExpr       `json:"delta,omitempty"`
	Format      *FormatKind     `json:"format,omitempty"`
	Max         json.RawMessage `json:"max,omitempty"`
	CalloutKind CalloutKind     `json:"callout_kind,omitempty"`
	Body        *TextExpr       `json:"body,omitempty"`
	Rows        *TableRows      `json:"rows,omitempty"`
	Min         *float64        `json:"min,omitempty"`
	Step        *float64        `json:"step,omitempty"`
	Unit        *string         `json:"unit,omitempty"`
	Options     *[]SelectOption `json:"options,omitempty"`
	Width       *uint32         `json:"width,omitempty"`
	Height      *uint32         `json:"height,omitempty"`
	Source      json.RawMessage `json:"source,omitempty"`
	Data        *TextExpr       `json:"data,omitempty"`
	Code        *TextExpr       `json:"code,omitempty"`
	Language    *string         `json:"language,omitempty"`
}

func rawJSON(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	return json.RawMessage(b), err
}

func decodeRaw[T any](raw json.RawMessage) (*T, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

func defaultStr[T ~string](v, fallback T) T {
	if v == "" {
		return fallback
	}
	return v
}

func reqLabel(p *TextExpr) *TextExpr {
	if p != nil {
		return p
	}
	var zero TextExpr
	return &zero
}

func nonNilSlice[T any](s []T) *[]T {
	if s == nil {
		s = []T{}
	}
	return &s
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func marshalNodeWire(n GenUiNode) ([]byte, error) {
	k := n.Kind
	id := n.ID
	w := nodeWireRaw{ID: &id, Generation: n.Generation, Visible: n.Visible, Kind: k.Kind}
	var err error
	switch k.Kind {
	case KindStack:
		w.Direction, w.Gap, w.Align, w.Children = defaultStr(k.Direction, StackVertical), k.Gap, k.Align, nonNilSlice(k.Children)
	case KindGrid:
		if w.Columns, err = rawJSON(k.Columns); err != nil {
			return nil, err
		}
		w.Gap, w.Children = k.Gap, nonNilSlice(k.Children)
	case KindCard:
		w.Title, w.Subtitle, w.Children = k.Title, k.Subtitle, nonNilSlice(k.Children)
	case KindTabs:
		w.Bind, w.Tabs = &k.Bind, nonNilSlice(k.Tabs)
	case KindDivider:
		w.Label = k.Label
	case KindText:
		if w.Value, err = rawJSON(k.TextValue); err != nil {
			return nil, err
		}
		w.Tone, w.Size = defaultStr(k.Tone, ToneDefault), defaultStr(k.Size, TextMd)
	case KindMarkdown:
		w.Text = &k.MarkdownText
	case KindMetric:
		if w.Value, err = rawJSON(k.ValueExpr); err != nil {
			return nil, err
		}
		w.Label, w.Delta, w.Format = reqLabel(k.Label), k.Delta, k.Format
	case KindBadge:
		w.Label, w.Tone = reqLabel(k.Label), defaultStr(k.Tone, ToneDefault)
	case KindProgress:
		if w.Value, err = rawJSON(k.ValueExpr); err != nil {
			return nil, err
		}
		if w.Max, err = rawJSON(k.MaxExpr); err != nil {
			return nil, err
		}
		w.Label = k.Label
	case KindCallout:
		w.CalloutKind, w.Title, w.Body = defaultStr(k.CalloutKind, CalloutInfo), k.Title, &k.Body
	case KindTable:
		if w.Columns, err = rawJSON(*nonNilSlice(k.TableColumns)); err != nil {
			return nil, err
		}
		w.Rows = &k.TableRows
	case KindSlider:
		if w.Max, err = rawJSON(k.Max); err != nil {
			return nil, err
		}
		w.Bind, w.Label, w.Min, w.Step, w.Unit = &k.Bind, reqLabel(k.Label), &k.Min, &k.Step, k.Unit
	case KindSwitch:
		w.Bind, w.Label = &k.Bind, reqLabel(k.Label)
	case KindSelect:
		w.Bind, w.Label, w.Options = &k.Bind, reqLabel(k.Label), nonNilSlice(k.Options)
	case KindChart:
		if w.Source, err = rawJSON(k.ChartSource); err != nil {
			return nil, err
		}
		w.Title, w.Subtitle, w.Width, w.Height = k.Title, k.Subtitle, k.Width, k.Height
	case KindDiagram:
		if w.Source, err = rawJSON(k.DiagramSource); err != nil {
			return nil, err
		}
	case KindCanvas:
		w.Data = &k.CanvasData
	case KindCodeBlock:
		w.Code, w.Language = &k.Code, k.Language
	default:
		return nil, fmt.Errorf("unknown node kind %q", k.Kind)
	}
	return json.Marshal(w)
}

func unmarshalNodeWire(data []byte) (GenUiNode, error) {
	var w nodeWireRaw
	if err := json.Unmarshal(data, &w); err != nil {
		return GenUiNode{}, err
	}
	if w.ID == nil {
		return GenUiNode{}, errors.New("missing required field `id` on GenUiNode")
	}
	node := GenUiNode{ID: *w.ID, Generation: w.Generation, Visible: w.Visible, Kind: NodeKind{Kind: w.Kind}}
	k := &node.Kind
	children := func() []string {
		if w.Children == nil {
			return []string{}
		}
		return nonNilStrings(*w.Children)
	}
	switch w.Kind {
	case KindStack:
		k.Direction, k.Gap, k.Align, k.Children = defaultStr(w.Direction, StackVertical), w.Gap, w.Align, children()
	case KindGrid:
		cols, err := decodeRaw[uint16](w.Columns)
		if err != nil {
			return GenUiNode{}, err
		}
		if cols == nil {
			return GenUiNode{}, errors.New("missing required field `columns` on grid node")
		}
		k.Columns, k.Gap, k.Children = *cols, w.Gap, children()
	case KindCard:
		k.Title, k.Subtitle, k.Children = w.Title, w.Subtitle, children()
	case KindTabs:
		if w.Bind == nil || w.Tabs == nil || *w.Tabs == nil {
			return GenUiNode{}, errors.New("missing required field `bind` or `tabs` on tabs node")
		}
		k.Bind, k.Tabs = *w.Bind, *w.Tabs
	case KindDivider:
		k.Label = w.Label
	case KindText:
		val, err := decodeRaw[TextExpr](w.Value)
		if err != nil {
			return GenUiNode{}, err
		}
		if val == nil {
			return GenUiNode{}, errors.New("missing required field `value` on text node")
		}
		k.TextValue, k.Tone, k.Size = *val, defaultStr(w.Tone, ToneDefault), defaultStr(w.Size, TextMd)
	case KindMarkdown:
		if w.Text == nil {
			return GenUiNode{}, errors.New("missing required field `text` on markdown node")
		}
		k.MarkdownText = *w.Text
	case KindMetric:
		val, err := decodeRaw[ValueExpr](w.Value)
		if err != nil {
			return GenUiNode{}, err
		}
		if w.Label == nil || val == nil {
			return GenUiNode{}, errors.New("missing required field `label` or `value` on metric node")
		}
		k.Label, k.ValueExpr, k.Delta, k.Format = w.Label, *val, w.Delta, w.Format
	case KindBadge:
		if w.Label == nil {
			return GenUiNode{}, errors.New("missing required field `label` on badge node")
		}
		k.Label, k.Tone = w.Label, defaultStr(w.Tone, ToneDefault)
	case KindProgress:
		val, err := decodeRaw[ValueExpr](w.Value)
		if err != nil {
			return GenUiNode{}, err
		}
		mx, err := decodeRaw[ValueExpr](w.Max)
		if err != nil {
			return GenUiNode{}, err
		}
		if val == nil || mx == nil {
			return GenUiNode{}, errors.New("missing required field `value` or `max` on progress node")
		}
		k.ValueExpr, k.MaxExpr, k.Label = *val, *mx, w.Label
	case KindCallout:
		if w.Body == nil {
			return GenUiNode{}, errors.New("missing required field `body` on callout node")
		}
		k.CalloutKind, k.Title, k.Body = defaultStr(w.CalloutKind, CalloutInfo), w.Title, *w.Body
	case KindTable:
		cols, err := decodeRaw[[]TableColumn](w.Columns)
		if err != nil {
			return GenUiNode{}, err
		}
		if cols == nil || *cols == nil || w.Rows == nil {
			return GenUiNode{}, errors.New("missing required field `columns` or `rows` on table node")
		}
		k.TableColumns, k.TableRows = *cols, *w.Rows
	case KindSlider:
		mx, err := decodeRaw[float64](w.Max)
		if err != nil {
			return GenUiNode{}, err
		}
		if w.Bind == nil || w.Label == nil || w.Min == nil || mx == nil || w.Step == nil {
			return GenUiNode{}, errors.New("missing required field on slider node")
		}
		k.Bind, k.Label, k.Min, k.Max, k.Step, k.Unit = *w.Bind, w.Label, *w.Min, *mx, *w.Step, w.Unit
	case KindSwitch:
		if w.Bind == nil || w.Label == nil {
			return GenUiNode{}, errors.New("missing required field `bind` or `label` on switch node")
		}
		k.Bind, k.Label = *w.Bind, w.Label
	case KindSelect:
		if w.Bind == nil || w.Label == nil || w.Options == nil || *w.Options == nil {
			return GenUiNode{}, errors.New("missing required field on select node")
		}
		k.Bind, k.Label, k.Options = *w.Bind, w.Label, *w.Options
	case KindChart:
		src, err := decodeRaw[ChartSource](w.Source)
		if err != nil {
			return GenUiNode{}, err
		}
		if src == nil {
			return GenUiNode{}, errors.New("missing required field `source` on chart node")
		}
		k.Title, k.Subtitle, k.Width, k.Height, k.ChartSource = w.Title, w.Subtitle, w.Width, w.Height, *src
	case KindDiagram:
		src, err := decodeRaw[TextExpr](w.Source)
		if err != nil {
			return GenUiNode{}, err
		}
		if src == nil {
			return GenUiNode{}, errors.New("missing required field `source` on diagram node")
		}
		k.DiagramSource = *src
	case KindCanvas:
		if w.Data == nil {
			return GenUiNode{}, errors.New("missing required field `data` on canvas node")
		}
		k.CanvasData = *w.Data
	case KindCodeBlock:
		if w.Code == nil {
			return GenUiNode{}, errors.New("missing required field `code` on code_block node")
		}
		k.Code, k.Language = *w.Code, w.Language
	default:
		return GenUiNode{}, fmt.Errorf("unknown node kind %q", w.Kind)
	}
	return node, nil
}

type propsPatchWire struct {
	Kind        NodeKindTag            `json:"kind"`
	Direction   *StackDirection        `json:"direction,omitempty"`
	Columns     json.RawMessage        `json:"columns,omitempty"`
	Gap         FieldPatch[float32]    `json:"gap,omitzero"`
	Align       FieldPatch[Align]      `json:"align,omitzero"`
	Children    *[]string              `json:"children,omitempty"`
	Title       FieldPatch[TextExpr]   `json:"title,omitzero"`
	Subtitle    FieldPatch[TextExpr]   `json:"subtitle,omitzero"`
	Bind        *string                `json:"bind,omitempty"`
	Tabs        *[]TabItem             `json:"tabs,omitempty"`
	Label       json.RawMessage        `json:"label,omitempty"`
	Value       json.RawMessage        `json:"value,omitempty"`
	Tone        *Tone                  `json:"tone,omitempty"`
	Size        *TextSize              `json:"size,omitempty"`
	Text        *TextExpr              `json:"text,omitempty"`
	Delta       FieldPatch[TextExpr]   `json:"delta,omitzero"`
	Format      FieldPatch[FormatKind] `json:"format,omitzero"`
	Max         json.RawMessage        `json:"max,omitempty"`
	CalloutKind *CalloutKind           `json:"callout_kind,omitempty"`
	Body        *TextExpr              `json:"body,omitempty"`
	Rows        *TableRows             `json:"rows,omitempty"`
	Min         *float64               `json:"min,omitempty"`
	Step        *float64               `json:"step,omitempty"`
	Unit        FieldPatch[string]     `json:"unit,omitzero"`
	Options     *[]SelectOption        `json:"options,omitempty"`
	Width       FieldPatch[uint32]     `json:"width,omitzero"`
	Height      FieldPatch[uint32]     `json:"height,omitzero"`
	Source      json.RawMessage        `json:"source,omitempty"`
	Data        *TextExpr              `json:"data,omitempty"`
	Code        *TextExpr              `json:"code,omitempty"`
	Language    FieldPatch[string]     `json:"language,omitzero"`
}

func marshalPropsPatchWire(p PropsPatch) ([]byte, error) {
	w := propsPatchWire{Kind: p.Kind}
	var err error
	setRaw := func(dst *json.RawMessage, cond bool, v any) {
		if err == nil && cond {
			*dst, err = rawJSON(v)
		}
	}
	switch p.Kind {
	case KindStack:
		w.Direction, w.Gap, w.Align, w.Children = p.Direction, p.Gap, p.Align, p.Children
	case KindGrid:
		setRaw(&w.Columns, p.Columns != nil, p.Columns)
		w.Gap, w.Children = p.Gap, p.Children
	case KindCard:
		w.Title, w.Subtitle, w.Children = p.Title, p.Subtitle, p.Children
	case KindTabs:
		w.Bind, w.Tabs = p.Bind, p.Tabs
	case KindDivider:
		setRaw(&w.Label, !p.LabelPatch.IsKeep(), p.LabelPatch)
	case KindText:
		setRaw(&w.Value, p.TextValue != nil, p.TextValue)
		w.Tone, w.Size = p.Tone, p.Size
	case KindMarkdown:
		w.Text = p.MarkdownText
	case KindMetric:
		setRaw(&w.Label, p.LabelReq != nil, p.LabelReq)
		setRaw(&w.Value, p.ValueExpr != nil, p.ValueExpr)
		w.Delta, w.Format = p.Delta, p.Format
	case KindBadge:
		setRaw(&w.Label, p.LabelReq != nil, p.LabelReq)
		w.Tone = p.Tone
	case KindProgress:
		setRaw(&w.Value, p.ValueExpr != nil, p.ValueExpr)
		setRaw(&w.Max, p.MaxExpr != nil, p.MaxExpr)
		setRaw(&w.Label, !p.LabelPatch.IsKeep(), p.LabelPatch)
	case KindCallout:
		w.CalloutKind, w.Title, w.Body = p.CalloutKind, p.Title, p.Body
	case KindTable:
		setRaw(&w.Columns, p.TableColumns != nil, p.TableColumns)
		w.Rows = p.TableRows
	case KindSlider:
		setRaw(&w.Label, p.LabelReq != nil, p.LabelReq)
		setRaw(&w.Max, p.Max != nil, p.Max)
		w.Bind, w.Min, w.Step, w.Unit = p.Bind, p.Min, p.Step, p.Unit
	case KindSwitch:
		setRaw(&w.Label, p.LabelReq != nil, p.LabelReq)
		w.Bind = p.Bind
	case KindSelect:
		setRaw(&w.Label, p.LabelReq != nil, p.LabelReq)
		w.Bind, w.Options = p.Bind, p.Options
	case KindChart:
		setRaw(&w.Source, p.ChartSource != nil, p.ChartSource)
		w.Title, w.Subtitle, w.Width, w.Height = p.Title, p.Subtitle, p.Width, p.Height
	case KindDiagram:
		setRaw(&w.Source, p.DiagramSrc != nil, p.DiagramSrc)
	case KindCanvas:
		w.Data = p.CanvasData
	case KindCodeBlock:
		w.Code, w.Language = p.Code, p.Language
	default:
		return nil, fmt.Errorf("unknown props patch kind %q", p.Kind)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(w)
}

func unmarshalPropsPatchWire(data []byte) (PropsPatch, error) {
	var w propsPatchWire
	if err := json.Unmarshal(data, &w); err != nil {
		return PropsPatch{}, err
	}
	out := PropsPatch{Kind: w.Kind}
	var err error
	decodeLabelPatch := func(raw json.RawMessage) (FieldPatch[TextExpr], error) {
		if len(raw) == 0 {
			return KeepField[TextExpr](), nil
		}
		var fp FieldPatch[TextExpr]
		return fp, json.Unmarshal(raw, &fp)
	}
	switch w.Kind {
	case KindStack:
		out.Direction, out.Gap, out.Align, out.Children = w.Direction, w.Gap, w.Align, w.Children
	case KindGrid:
		if out.Columns, err = decodeRaw[uint16](w.Columns); err != nil {
			return PropsPatch{}, err
		}
		out.Gap, out.Children = w.Gap, w.Children
	case KindCard:
		out.Title, out.Subtitle, out.Children = w.Title, w.Subtitle, w.Children
	case KindTabs:
		out.Bind, out.Tabs = w.Bind, w.Tabs
	case KindDivider:
		if out.LabelPatch, err = decodeLabelPatch(w.Label); err != nil {
			return PropsPatch{}, err
		}
	case KindText:
		if out.TextValue, err = decodeRaw[TextExpr](w.Value); err != nil {
			return PropsPatch{}, err
		}
		out.Tone, out.Size = w.Tone, w.Size
	case KindMarkdown:
		out.MarkdownText = w.Text
	case KindMetric:
		if out.LabelReq, err = decodeRaw[TextExpr](w.Label); err != nil {
			return PropsPatch{}, err
		}
		if out.ValueExpr, err = decodeRaw[ValueExpr](w.Value); err != nil {
			return PropsPatch{}, err
		}
		out.Delta, out.Format = w.Delta, w.Format
	case KindBadge:
		if out.LabelReq, err = decodeRaw[TextExpr](w.Label); err != nil {
			return PropsPatch{}, err
		}
		out.Tone = w.Tone
	case KindProgress:
		if out.ValueExpr, err = decodeRaw[ValueExpr](w.Value); err != nil {
			return PropsPatch{}, err
		}
		if out.MaxExpr, err = decodeRaw[ValueExpr](w.Max); err != nil {
			return PropsPatch{}, err
		}
		if out.LabelPatch, err = decodeLabelPatch(w.Label); err != nil {
			return PropsPatch{}, err
		}
	case KindCallout:
		out.CalloutKind, out.Title, out.Body = w.CalloutKind, w.Title, w.Body
	case KindTable:
		if out.TableColumns, err = decodeRaw[[]TableColumn](w.Columns); err != nil {
			return PropsPatch{}, err
		}
		out.TableRows = w.Rows
	case KindSlider:
		if out.LabelReq, err = decodeRaw[TextExpr](w.Label); err != nil {
			return PropsPatch{}, err
		}
		if out.Max, err = decodeRaw[float64](w.Max); err != nil {
			return PropsPatch{}, err
		}
		out.Bind, out.Min, out.Step, out.Unit = w.Bind, w.Min, w.Step, w.Unit
	case KindSwitch:
		if out.LabelReq, err = decodeRaw[TextExpr](w.Label); err != nil {
			return PropsPatch{}, err
		}
		out.Bind = w.Bind
	case KindSelect:
		if out.LabelReq, err = decodeRaw[TextExpr](w.Label); err != nil {
			return PropsPatch{}, err
		}
		out.Bind, out.Options = w.Bind, w.Options
	case KindChart:
		if out.ChartSource, err = decodeRaw[ChartSource](w.Source); err != nil {
			return PropsPatch{}, err
		}
		out.Title, out.Subtitle, out.Width, out.Height = w.Title, w.Subtitle, w.Width, w.Height
	case KindDiagram:
		if out.DiagramSrc, err = decodeRaw[TextExpr](w.Source); err != nil {
			return PropsPatch{}, err
		}
	case KindCanvas:
		out.CanvasData = w.Data
	case KindCodeBlock:
		out.Code, out.Language = w.Code, w.Language
	default:
		return PropsPatch{}, fmt.Errorf("unknown props patch kind %q", w.Kind)
	}
	return out, nil
}

type patchOpWire struct {
	Op        PatchOpKind            `json:"op"`
	Title     *string                `json:"title,omitempty"`
	Subtitle  *string                `json:"subtitle,omitempty"`
	State     *map[string]StateValue `json:"state,omitempty"`
	Overwrite bool                   `json:"overwrite,omitempty"`
	Node      *GenUiNode             `json:"node,omitempty"`
	Root      bool                   `json:"root,omitempty"`
	ParentID  *string                `json:"parent_id,omitempty"`
	ChildID   *string                `json:"child_id,omitempty"`
	TabID     *string                `json:"tab_id,omitempty"`
	ID        *string                `json:"id,omitempty"`
	Visible   FieldPatch[ExprSource] `json:"visible,omitzero"`
	Props     *PropsPatch            `json:"props,omitempty"`
	Recursive bool                   `json:"recursive,omitempty"`
}

func marshalPatchOpWire(op PatchOp) ([]byte, error) {
	w := patchOpWire{Op: op.Op}
	switch op.Op {
	case OpTitle:
		w.Title, w.Subtitle = &op.Title, op.Subtitle
	case OpStateInit:
		st := op.State
		if st == nil {
			st = map[string]StateValue{}
		}
		w.State, w.Overwrite = &st, op.Overwrite
	case OpSetNode:
		w.Node, w.Root = op.Node, op.Root
	case OpAppendChild:
		w.ParentID, w.ChildID, w.TabID, w.Node = &op.ParentID, &op.ChildID, op.TabID, op.Node
	case OpUpdateProps:
		w.ID, w.Visible, w.Props = &op.ID, op.Visible, op.Props
	case OpRemoveNode:
		w.ID, w.Recursive = &op.ID, op.Recursive
	case OpDone:
	default:
		return nil, fmt.Errorf("unknown patch op %q", op.Op)
	}
	return json.Marshal(w)
}

func unmarshalPatchOpWire(data []byte, op *PatchOp) error {
	var w patchOpWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	*op = PatchOp{Op: w.Op}
	switch w.Op {
	case OpTitle:
		if w.Title == nil {
			return errors.New("missing required field `title`")
		}
		op.Title, op.Subtitle = *w.Title, w.Subtitle
	case OpStateInit:
		if w.State == nil || *w.State == nil {
			return errors.New("missing required field `state`")
		}
		op.State, op.Overwrite = *w.State, w.Overwrite
	case OpSetNode:
		if w.Node == nil {
			return errors.New("missing required field `node`")
		}
		op.Node, op.Root = w.Node, w.Root
	case OpAppendChild:
		if w.ParentID == nil || w.ChildID == nil {
			return errors.New("missing required field `parent_id` or `child_id`")
		}
		op.ParentID, op.ChildID, op.TabID, op.Node = *w.ParentID, *w.ChildID, w.TabID, w.Node
	case OpUpdateProps:
		if w.ID == nil || w.Props == nil {
			return errors.New("missing required field `id` or `props`")
		}
		op.ID, op.Visible, op.Props = *w.ID, w.Visible, w.Props
	case OpRemoveNode:
		if w.ID == nil {
			return errors.New("missing required field `id`")
		}
		op.ID, op.Recursive = *w.ID, w.Recursive
	case OpDone:
	default:
		return fmt.Errorf("unknown patch op %q", w.Op)
	}
	return nil
}
