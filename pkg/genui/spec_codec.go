package genui

import (
	"encoding/json"
	"fmt"
)

func marshalNodeWire(n GenUiNode) ([]byte, error) {
	k := n.Kind
	switch k.Kind {
	case KindStack:
		dir := k.Direction
		if dir == "" {
			dir = StackVertical
		}
		ch := nonNilStrings(k.Children)
		return json.Marshal(struct {
			ID         string         `json:"id"`
			Generation uint64         `json:"generation"`
			Visible    *ExprSource    `json:"visible,omitempty"`
			Kind       NodeKindTag    `json:"kind"`
			Direction  StackDirection `json:"direction"`
			Gap        *float32       `json:"gap,omitempty"`
			Align      *Align         `json:"align,omitempty"`
			Children   []string       `json:"children"`
		}{n.ID, n.Generation, n.Visible, KindStack, dir, k.Gap, k.Align, ch})
	case KindGrid:
		ch := nonNilStrings(k.Children)
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Columns    uint16      `json:"columns"`
			Gap        *float32    `json:"gap,omitempty"`
			Children   []string    `json:"children"`
		}{n.ID, n.Generation, n.Visible, KindGrid, k.Columns, k.Gap, ch})
	case KindCard:
		ch := nonNilStrings(k.Children)
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Title      *TextExpr   `json:"title,omitempty"`
			Subtitle   *TextExpr   `json:"subtitle,omitempty"`
			Children   []string    `json:"children"`
		}{n.ID, n.Generation, n.Visible, KindCard, k.Title, k.Subtitle, ch})
	case KindTabs:
		tabs := k.Tabs
		if tabs == nil {
			tabs = []TabItem{}
		}
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Bind       string      `json:"bind"`
			Tabs       []TabItem   `json:"tabs"`
		}{n.ID, n.Generation, n.Visible, KindTabs, k.Bind, tabs})
	case KindDivider:
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Label      *TextExpr   `json:"label,omitempty"`
		}{n.ID, n.Generation, n.Visible, KindDivider, k.Label})
	case KindText:
		tone := k.Tone
		if tone == "" {
			tone = ToneDefault
		}
		sz := k.Size
		if sz == "" {
			sz = TextMd
		}
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Value      TextExpr    `json:"value"`
			Tone       Tone        `json:"tone"`
			Size       TextSize    `json:"size"`
		}{n.ID, n.Generation, n.Visible, KindText, k.TextValue, tone, sz})
	case KindMarkdown:
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Text       TextExpr    `json:"text"`
		}{n.ID, n.Generation, n.Visible, KindMarkdown, k.MarkdownText})
	case KindMetric:
		var lbl TextExpr
		if k.Label != nil {
			lbl = *k.Label
		}
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Label      TextExpr    `json:"label"`
			Value      ValueExpr   `json:"value"`
			Delta      *TextExpr   `json:"delta,omitempty"`
			Format     *FormatKind `json:"format,omitempty"`
		}{n.ID, n.Generation, n.Visible, KindMetric, lbl, k.ValueExpr, k.Delta, k.Format})
	case KindBadge:
		var lbl TextExpr
		if k.Label != nil {
			lbl = *k.Label
		}
		tone := k.Tone
		if tone == "" {
			tone = ToneDefault
		}
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Label      TextExpr    `json:"label"`
			Tone       Tone        `json:"tone"`
		}{n.ID, n.Generation, n.Visible, KindBadge, lbl, tone})
	case KindProgress:
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Value      ValueExpr   `json:"value"`
			Max        ValueExpr   `json:"max"`
			Label      *TextExpr   `json:"label,omitempty"`
		}{n.ID, n.Generation, n.Visible, KindProgress, k.ValueExpr, k.MaxExpr, k.Label})
	case KindCallout:
		ck := k.CalloutKind
		if ck == "" {
			ck = CalloutInfo
		}
		return json.Marshal(struct {
			ID          string      `json:"id"`
			Generation  uint64      `json:"generation"`
			Visible     *ExprSource `json:"visible,omitempty"`
			Kind        NodeKindTag `json:"kind"`
			CalloutKind CalloutKind `json:"callout_kind"`
			Title       *TextExpr   `json:"title,omitempty"`
			Body        TextExpr    `json:"body"`
		}{n.ID, n.Generation, n.Visible, KindCallout, ck, k.Title, k.Body})
	case KindTable:
		cols := k.TableColumns
		if cols == nil {
			cols = []TableColumn{}
		}
		return json.Marshal(struct {
			ID         string        `json:"id"`
			Generation uint64        `json:"generation"`
			Visible    *ExprSource   `json:"visible,omitempty"`
			Kind       NodeKindTag   `json:"kind"`
			Columns    []TableColumn `json:"columns"`
			Rows       TableRows     `json:"rows"`
		}{n.ID, n.Generation, n.Visible, KindTable, cols, k.TableRows})
	case KindSlider:
		var lbl TextExpr
		if k.Label != nil {
			lbl = *k.Label
		}
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Bind       string      `json:"bind"`
			Label      TextExpr    `json:"label"`
			Min        float64     `json:"min"`
			Max        float64     `json:"max"`
			Step       float64     `json:"step"`
			Unit       *string     `json:"unit,omitempty"`
		}{n.ID, n.Generation, n.Visible, KindSlider, k.Bind, lbl, k.Min, k.Max, k.Step, k.Unit})
	case KindSwitch:
		var lbl TextExpr
		if k.Label != nil {
			lbl = *k.Label
		}
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Bind       string      `json:"bind"`
			Label      TextExpr    `json:"label"`
		}{n.ID, n.Generation, n.Visible, KindSwitch, k.Bind, lbl})
	case KindSelect:
		var lbl TextExpr
		if k.Label != nil {
			lbl = *k.Label
		}
		opts := k.Options
		if opts == nil {
			opts = []SelectOption{}
		}
		return json.Marshal(struct {
			ID         string         `json:"id"`
			Generation uint64         `json:"generation"`
			Visible    *ExprSource    `json:"visible,omitempty"`
			Kind       NodeKindTag    `json:"kind"`
			Bind       string         `json:"bind"`
			Label      TextExpr       `json:"label"`
			Options    []SelectOption `json:"options"`
		}{n.ID, n.Generation, n.Visible, KindSelect, k.Bind, lbl, opts})
	case KindChart:
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Title      *TextExpr   `json:"title,omitempty"`
			Subtitle   *TextExpr   `json:"subtitle,omitempty"`
			Width      *uint32     `json:"width,omitempty"`
			Height     *uint32     `json:"height,omitempty"`
			Source     ChartSource `json:"source"`
		}{n.ID, n.Generation, n.Visible, KindChart, k.Title, k.Subtitle, k.Width, k.Height, k.ChartSource})
	case KindDiagram:
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Source     TextExpr    `json:"source"`
		}{n.ID, n.Generation, n.Visible, KindDiagram, k.DiagramSource})
	case KindCanvas:
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Data       TextExpr    `json:"data"`
		}{n.ID, n.Generation, n.Visible, KindCanvas, k.CanvasData})
	case KindCodeBlock:
		return json.Marshal(struct {
			ID         string      `json:"id"`
			Generation uint64      `json:"generation"`
			Visible    *ExprSource `json:"visible,omitempty"`
			Kind       NodeKindTag `json:"kind"`
			Code       TextExpr    `json:"code"`
			Language   *string     `json:"language,omitempty"`
		}{n.ID, n.Generation, n.Visible, KindCodeBlock, k.Code, k.Language})
	default:
		return nil, fmt.Errorf("unknown node kind %q", k.Kind)
	}
}

func unmarshalNodeWire(data []byte) (GenUiNode, error) {
	var hdr struct {
		ID         *string     `json:"id"`
		Generation uint64      `json:"generation"`
		Visible    *ExprSource `json:"visible"`
		Kind       NodeKindTag `json:"kind"`
	}
	if err := json.Unmarshal(data, &hdr); err != nil {
		return GenUiNode{}, err
	}
	if hdr.ID == nil {
		return GenUiNode{}, fmt.Errorf("missing required field `id` on GenUiNode")
	}
	node := GenUiNode{
		ID:         *hdr.ID,
		Generation: hdr.Generation,
		Visible:    hdr.Visible,
		Kind:       NodeKind{Kind: hdr.Kind},
	}
	switch hdr.Kind {
	case KindStack:
		var w struct {
			Direction StackDirection `json:"direction"`
			Gap       *float32       `json:"gap"`
			Align     *Align         `json:"align"`
			Children  []string       `json:"children"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Direction == "" {
			w.Direction = StackVertical
		}
		node.Kind.Direction = w.Direction
		node.Kind.Gap = w.Gap
		node.Kind.Align = w.Align
		node.Kind.Children = nonNilStrings(w.Children)
	case KindGrid:
		var w struct {
			Columns  *uint16  `json:"columns"`
			Gap      *float32 `json:"gap"`
			Children []string `json:"children"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Columns == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `columns` on grid node")
		}
		node.Kind.Columns = *w.Columns
		node.Kind.Gap = w.Gap
		node.Kind.Children = nonNilStrings(w.Children)
	case KindCard:
		var w struct {
			Title    *TextExpr `json:"title"`
			Subtitle *TextExpr `json:"subtitle"`
			Children []string  `json:"children"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		node.Kind.Title = w.Title
		node.Kind.Subtitle = w.Subtitle
		node.Kind.Children = nonNilStrings(w.Children)
	case KindTabs:
		var w struct {
			Bind *string   `json:"bind"`
			Tabs []TabItem `json:"tabs"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Bind == nil || w.Tabs == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `bind` or `tabs` on tabs node")
		}
		node.Kind.Bind = *w.Bind
		node.Kind.Tabs = w.Tabs
	case KindDivider:
		var w struct {
			Label *TextExpr `json:"label"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		node.Kind.Label = w.Label
	case KindText:
		var w struct {
			Value *TextExpr `json:"value"`
			Tone  Tone      `json:"tone"`
			Size  TextSize  `json:"size"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Value == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `value` on text node")
		}
		if w.Tone == "" {
			w.Tone = ToneDefault
		}
		if w.Size == "" {
			w.Size = TextMd
		}
		node.Kind.TextValue = *w.Value
		node.Kind.Tone = w.Tone
		node.Kind.Size = w.Size
	case KindMarkdown:
		var w struct {
			Text *TextExpr `json:"text"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Text == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `text` on markdown node")
		}
		node.Kind.MarkdownText = *w.Text
	case KindMetric:
		var w struct {
			Label  *TextExpr   `json:"label"`
			Value  *ValueExpr  `json:"value"`
			Delta  *TextExpr   `json:"delta"`
			Format *FormatKind `json:"format"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Label == nil || w.Value == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `label` or `value` on metric node")
		}
		node.Kind.Label = w.Label
		node.Kind.ValueExpr = *w.Value
		node.Kind.Delta = w.Delta
		node.Kind.Format = w.Format
	case KindBadge:
		var w struct {
			Label *TextExpr `json:"label"`
			Tone  Tone      `json:"tone"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Label == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `label` on badge node")
		}
		if w.Tone == "" {
			w.Tone = ToneDefault
		}
		node.Kind.Label = w.Label
		node.Kind.Tone = w.Tone
	case KindProgress:
		var w struct {
			Value *ValueExpr `json:"value"`
			Max   *ValueExpr `json:"max"`
			Label *TextExpr  `json:"label"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Value == nil || w.Max == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `value` or `max` on progress node")
		}
		node.Kind.ValueExpr = *w.Value
		node.Kind.MaxExpr = *w.Max
		node.Kind.Label = w.Label
	case KindCallout:
		var w struct {
			CalloutKind CalloutKind `json:"callout_kind"`
			Title       *TextExpr   `json:"title"`
			Body        *TextExpr   `json:"body"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Body == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `body` on callout node")
		}
		if w.CalloutKind == "" {
			w.CalloutKind = CalloutInfo
		}
		node.Kind.CalloutKind = w.CalloutKind
		node.Kind.Title = w.Title
		node.Kind.Body = *w.Body
	case KindTable:
		var w struct {
			Columns []TableColumn `json:"columns"`
			Rows    *TableRows    `json:"rows"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Columns == nil || w.Rows == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `columns` or `rows` on table node")
		}
		node.Kind.TableColumns = w.Columns
		node.Kind.TableRows = *w.Rows
	case KindSlider:
		var w struct {
			Bind  *string   `json:"bind"`
			Label *TextExpr `json:"label"`
			Min   *float64  `json:"min"`
			Max   *float64  `json:"max"`
			Step  *float64  `json:"step"`
			Unit  *string   `json:"unit"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Bind == nil || w.Label == nil || w.Min == nil || w.Max == nil || w.Step == nil {
			return GenUiNode{}, fmt.Errorf("missing required field on slider node")
		}
		node.Kind.Bind = *w.Bind
		node.Kind.Label = w.Label
		node.Kind.Min = *w.Min
		node.Kind.Max = *w.Max
		node.Kind.Step = *w.Step
		node.Kind.Unit = w.Unit
	case KindSwitch:
		var w struct {
			Bind  *string   `json:"bind"`
			Label *TextExpr `json:"label"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Bind == nil || w.Label == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `bind` or `label` on switch node")
		}
		node.Kind.Bind = *w.Bind
		node.Kind.Label = w.Label
	case KindSelect:
		var w struct {
			Bind    *string        `json:"bind"`
			Label   *TextExpr      `json:"label"`
			Options []SelectOption `json:"options"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Bind == nil || w.Label == nil || w.Options == nil {
			return GenUiNode{}, fmt.Errorf("missing required field on select node")
		}
		node.Kind.Bind = *w.Bind
		node.Kind.Label = w.Label
		node.Kind.Options = w.Options
	case KindChart:
		var w struct {
			Title    *TextExpr    `json:"title"`
			Subtitle *TextExpr    `json:"subtitle"`
			Width    *uint32      `json:"width"`
			Height   *uint32      `json:"height"`
			Source   *ChartSource `json:"source"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Source == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `source` on chart node")
		}
		node.Kind.Title = w.Title
		node.Kind.Subtitle = w.Subtitle
		node.Kind.Width = w.Width
		node.Kind.Height = w.Height
		node.Kind.ChartSource = *w.Source
	case KindDiagram:
		var w struct {
			Source *TextExpr `json:"source"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Source == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `source` on diagram node")
		}
		node.Kind.DiagramSource = *w.Source
	case KindCanvas:
		var w struct {
			Data *TextExpr `json:"data"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Data == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `data` on canvas node")
		}
		node.Kind.CanvasData = *w.Data
	case KindCodeBlock:
		var w struct {
			Code     *TextExpr `json:"code"`
			Language *string   `json:"language"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return GenUiNode{}, err
		}
		if w.Code == nil {
			return GenUiNode{}, fmt.Errorf("missing required field `code` on code_block node")
		}
		node.Kind.Code = *w.Code
		node.Kind.Language = w.Language
	default:
		return GenUiNode{}, fmt.Errorf("unknown node kind %q", hdr.Kind)
	}
	return node, nil
}

func fpPtr[T any](fp FieldPatch[T]) *FieldPatch[T] {
	if fp.IsKeep() {
		return nil
	}
	cp := fp
	return &cp
}

func marshalPropsPatchWire(p PropsPatch) ([]byte, error) {
	switch p.Kind {
	case KindStack:
		return json.Marshal(struct {
			Kind      NodeKindTag          `json:"kind"`
			Direction *StackDirection      `json:"direction,omitempty"`
			Gap       *FieldPatch[float32] `json:"gap,omitempty"`
			Align     *FieldPatch[Align]   `json:"align,omitempty"`
			Children  *[]string            `json:"children,omitempty"`
		}{KindStack, p.Direction, fpPtr(p.Gap), fpPtr(p.Align), p.Children})
	case KindGrid:
		return json.Marshal(struct {
			Kind     NodeKindTag          `json:"kind"`
			Columns  *uint16              `json:"columns,omitempty"`
			Gap      *FieldPatch[float32] `json:"gap,omitempty"`
			Children *[]string            `json:"children,omitempty"`
		}{KindGrid, p.Columns, fpPtr(p.Gap), p.Children})
	case KindCard:
		return json.Marshal(struct {
			Kind     NodeKindTag           `json:"kind"`
			Title    *FieldPatch[TextExpr] `json:"title,omitempty"`
			Subtitle *FieldPatch[TextExpr] `json:"subtitle,omitempty"`
			Children *[]string             `json:"children,omitempty"`
		}{KindCard, fpPtr(p.Title), fpPtr(p.Subtitle), p.Children})
	case KindTabs:
		return json.Marshal(struct {
			Kind NodeKindTag `json:"kind"`
			Bind *string     `json:"bind,omitempty"`
			Tabs *[]TabItem  `json:"tabs,omitempty"`
		}{KindTabs, p.Bind, p.Tabs})
	case KindDivider:
		return json.Marshal(struct {
			Kind  NodeKindTag           `json:"kind"`
			Label *FieldPatch[TextExpr] `json:"label,omitempty"`
		}{KindDivider, fpPtr(p.LabelPatch)})
	case KindText:
		return json.Marshal(struct {
			Kind  NodeKindTag `json:"kind"`
			Value *TextExpr   `json:"value,omitempty"`
			Tone  *Tone       `json:"tone,omitempty"`
			Size  *TextSize   `json:"size,omitempty"`
		}{KindText, p.TextValue, p.Tone, p.Size})
	case KindMarkdown:
		return json.Marshal(struct {
			Kind NodeKindTag `json:"kind"`
			Text *TextExpr   `json:"text,omitempty"`
		}{KindMarkdown, p.MarkdownText})
	case KindMetric:
		return json.Marshal(struct {
			Kind   NodeKindTag             `json:"kind"`
			Label  *TextExpr               `json:"label,omitempty"`
			Value  *ValueExpr              `json:"value,omitempty"`
			Delta  *FieldPatch[TextExpr]   `json:"delta,omitempty"`
			Format *FieldPatch[FormatKind] `json:"format,omitempty"`
		}{KindMetric, p.LabelReq, p.ValueExpr, fpPtr(p.Delta), fpPtr(p.Format)})
	case KindBadge:
		return json.Marshal(struct {
			Kind  NodeKindTag `json:"kind"`
			Label *TextExpr   `json:"label,omitempty"`
			Tone  *Tone       `json:"tone,omitempty"`
		}{KindBadge, p.LabelReq, p.Tone})
	case KindProgress:
		return json.Marshal(struct {
			Kind  NodeKindTag           `json:"kind"`
			Value *ValueExpr            `json:"value,omitempty"`
			Max   *ValueExpr            `json:"max,omitempty"`
			Label *FieldPatch[TextExpr] `json:"label,omitempty"`
		}{KindProgress, p.ValueExpr, p.MaxExpr, fpPtr(p.LabelPatch)})
	case KindCallout:
		return json.Marshal(struct {
			Kind        NodeKindTag           `json:"kind"`
			CalloutKind *CalloutKind          `json:"callout_kind,omitempty"`
			Title       *FieldPatch[TextExpr] `json:"title,omitempty"`
			Body        *TextExpr             `json:"body,omitempty"`
		}{KindCallout, p.CalloutKind, fpPtr(p.Title), p.Body})
	case KindTable:
		return json.Marshal(struct {
			Kind    NodeKindTag    `json:"kind"`
			Columns *[]TableColumn `json:"columns,omitempty"`
			Rows    *TableRows     `json:"rows,omitempty"`
		}{KindTable, p.TableColumns, p.TableRows})
	case KindSlider:
		return json.Marshal(struct {
			Kind  NodeKindTag         `json:"kind"`
			Bind  *string             `json:"bind,omitempty"`
			Label *TextExpr           `json:"label,omitempty"`
			Min   *float64            `json:"min,omitempty"`
			Max   *float64            `json:"max,omitempty"`
			Step  *float64            `json:"step,omitempty"`
			Unit  *FieldPatch[string] `json:"unit,omitempty"`
		}{KindSlider, p.Bind, p.LabelReq, p.Min, p.Max, p.Step, fpPtr(p.Unit)})
	case KindSwitch:
		return json.Marshal(struct {
			Kind  NodeKindTag `json:"kind"`
			Bind  *string     `json:"bind,omitempty"`
			Label *TextExpr   `json:"label,omitempty"`
		}{KindSwitch, p.Bind, p.LabelReq})
	case KindSelect:
		return json.Marshal(struct {
			Kind    NodeKindTag     `json:"kind"`
			Bind    *string         `json:"bind,omitempty"`
			Label   *TextExpr       `json:"label,omitempty"`
			Options *[]SelectOption `json:"options,omitempty"`
		}{KindSelect, p.Bind, p.LabelReq, p.Options})
	case KindChart:
		return json.Marshal(struct {
			Kind     NodeKindTag           `json:"kind"`
			Title    *FieldPatch[TextExpr] `json:"title,omitempty"`
			Subtitle *FieldPatch[TextExpr] `json:"subtitle,omitempty"`
			Width    *FieldPatch[uint32]   `json:"width,omitempty"`
			Height   *FieldPatch[uint32]   `json:"height,omitempty"`
			Source   *ChartSource          `json:"source,omitempty"`
		}{KindChart, fpPtr(p.Title), fpPtr(p.Subtitle), fpPtr(p.Width), fpPtr(p.Height), p.ChartSource})
	case KindDiagram:
		return json.Marshal(struct {
			Kind   NodeKindTag `json:"kind"`
			Source *TextExpr   `json:"source,omitempty"`
		}{KindDiagram, p.DiagramSrc})
	case KindCanvas:
		return json.Marshal(struct {
			Kind NodeKindTag `json:"kind"`
			Data *TextExpr   `json:"data,omitempty"`
		}{KindCanvas, p.CanvasData})
	case KindCodeBlock:
		return json.Marshal(struct {
			Kind     NodeKindTag         `json:"kind"`
			Code     *TextExpr           `json:"code,omitempty"`
			Language *FieldPatch[string] `json:"language,omitempty"`
		}{KindCodeBlock, p.Code, fpPtr(p.Language)})
	default:
		return nil, fmt.Errorf("unknown props patch kind %q", p.Kind)
	}
}

func unmarshalPropsPatchWire(data []byte) (PropsPatch, error) {
	var hdr struct {
		Kind NodeKindTag `json:"kind"`
	}
	if err := json.Unmarshal(data, &hdr); err != nil {
		return PropsPatch{}, err
	}
	out := PropsPatch{Kind: hdr.Kind}
	switch hdr.Kind {
	case KindStack:
		var w struct {
			Direction *StackDirection     `json:"direction"`
			Gap       FieldPatch[float32] `json:"gap"`
			Align     FieldPatch[Align]   `json:"align"`
			Children  *[]string           `json:"children"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.Direction, out.Gap, out.Align, out.Children = w.Direction, w.Gap, w.Align, w.Children
	case KindGrid:
		var w struct {
			Columns  *uint16             `json:"columns"`
			Gap      FieldPatch[float32] `json:"gap"`
			Children *[]string           `json:"children"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.Columns, out.Gap, out.Children = w.Columns, w.Gap, w.Children
	case KindCard:
		var w struct {
			Title    FieldPatch[TextExpr] `json:"title"`
			Subtitle FieldPatch[TextExpr] `json:"subtitle"`
			Children *[]string            `json:"children"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.Title, out.Subtitle, out.Children = w.Title, w.Subtitle, w.Children
	case KindTabs:
		var w struct {
			Bind *string    `json:"bind"`
			Tabs *[]TabItem `json:"tabs"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.Bind, out.Tabs = w.Bind, w.Tabs
	case KindDivider:
		var w struct {
			Label FieldPatch[TextExpr] `json:"label"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.LabelPatch = w.Label
	case KindText:
		var w struct {
			Value *TextExpr `json:"value"`
			Tone  *Tone     `json:"tone"`
			Size  *TextSize `json:"size"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.TextValue, out.Tone, out.Size = w.Value, w.Tone, w.Size
	case KindMarkdown:
		var w struct {
			Text *TextExpr `json:"text"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.MarkdownText = w.Text
	case KindMetric:
		var w struct {
			Label  *TextExpr              `json:"label"`
			Value  *ValueExpr             `json:"value"`
			Delta  FieldPatch[TextExpr]   `json:"delta"`
			Format FieldPatch[FormatKind] `json:"format"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.LabelReq, out.ValueExpr, out.Delta, out.Format = w.Label, w.Value, w.Delta, w.Format
	case KindBadge:
		var w struct {
			Label *TextExpr `json:"label"`
			Tone  *Tone     `json:"tone"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.LabelReq, out.Tone = w.Label, w.Tone
	case KindProgress:
		var w struct {
			Value *ValueExpr           `json:"value"`
			Max   *ValueExpr           `json:"max"`
			Label FieldPatch[TextExpr] `json:"label"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.ValueExpr, out.MaxExpr, out.LabelPatch = w.Value, w.Max, w.Label
	case KindCallout:
		var w struct {
			CalloutKind *CalloutKind         `json:"callout_kind"`
			Title       FieldPatch[TextExpr] `json:"title"`
			Body        *TextExpr            `json:"body"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.CalloutKind, out.Title, out.Body = w.CalloutKind, w.Title, w.Body
	case KindTable:
		var w struct {
			Columns *[]TableColumn `json:"columns"`
			Rows    *TableRows     `json:"rows"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.TableColumns, out.TableRows = w.Columns, w.Rows
	case KindSlider:
		var w struct {
			Bind  *string            `json:"bind"`
			Label *TextExpr          `json:"label"`
			Min   *float64           `json:"min"`
			Max   *float64           `json:"max"`
			Step  *float64           `json:"step"`
			Unit  FieldPatch[string] `json:"unit"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.Bind, out.LabelReq, out.Min, out.Max, out.Step, out.Unit = w.Bind, w.Label, w.Min, w.Max, w.Step, w.Unit
	case KindSwitch:
		var w struct {
			Bind  *string   `json:"bind"`
			Label *TextExpr `json:"label"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.Bind, out.LabelReq = w.Bind, w.Label
	case KindSelect:
		var w struct {
			Bind    *string         `json:"bind"`
			Label   *TextExpr       `json:"label"`
			Options *[]SelectOption `json:"options"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.Bind, out.LabelReq, out.Options = w.Bind, w.Label, w.Options
	case KindChart:
		var w struct {
			Title    FieldPatch[TextExpr] `json:"title"`
			Subtitle FieldPatch[TextExpr] `json:"subtitle"`
			Width    FieldPatch[uint32]   `json:"width"`
			Height   FieldPatch[uint32]   `json:"height"`
			Source   *ChartSource         `json:"source"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.Title, out.Subtitle, out.Width, out.Height, out.ChartSource = w.Title, w.Subtitle, w.Width, w.Height, w.Source
	case KindDiagram:
		var w struct {
			Source *TextExpr `json:"source"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.DiagramSrc = w.Source
	case KindCanvas:
		var w struct {
			Data *TextExpr `json:"data"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.CanvasData = w.Data
	case KindCodeBlock:
		var w struct {
			Code     *TextExpr          `json:"code"`
			Language FieldPatch[string] `json:"language"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return PropsPatch{}, err
		}
		out.Code, out.Language = w.Code, w.Language
	default:
		return PropsPatch{}, fmt.Errorf("unknown props patch kind %q", hdr.Kind)
	}
	return out, nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
