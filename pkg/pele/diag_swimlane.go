package pele

import (
	"fmt"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func registerDiag_swimlane() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramSwimlane,
		Section: "swimlane",
		Math:    true,
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			db, err := parseFlowchart(src, ctx, DiagramSwimlane)
			if err != nil {
				return nil, err
			}
			return &SwimlaneModel{Flow: db}, nil
		},
	})
}

const defaultSwimlaneID = "__swimlane_default__"

type SwimlaneModel struct {
	Flow *FlowDb
}

func (m *SwimlaneModel) DiagramType() DiagramType {
	return DiagramSwimlane
}

func (m *SwimlaneModel) HitGraph() ExtractedModelGraph {
	return m.Flow.HitGraph()
}

func (m *SwimlaneModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return RenderFlowchart(m.Flow, ctx, swimlaneVariant{}), nil
}

type swimlaneVariant struct{}

func (swimlaneVariant) VariantDiagramType() string { return "swimlane" }

func (swimlaneVariant) PrepareNodes(nodes *[]flowGraphNode) {
	loose := false
	for i := range *nodes {
		if (*nodes)[i].IsGroup {
			(*nodes)[i].Dir = ""
		} else if (*nodes)[i].ParentID == "" {
			loose = true
		}
	}
	if !loose {
		return
	}
	for i := range *nodes {
		if !(*nodes)[i].IsGroup && (*nodes)[i].ParentID == "" {
			(*nodes)[i].ParentID = defaultSwimlaneID
		}
	}
	*nodes = append(*nodes, flowGraphNode{
		ID:        defaultSwimlaneID,
		LabelType: FlowLabelText,
		Shape:     "rect",
		IsGroup:   true,
	})
}

func (swimlaneVariant) LayoutGraph(cnodes []layout.CNode, cedges []layout.CEdge, dir layout.Dir, opt layout.LayeredOptions, tight bool) layout.CompoundResult {
	var pad *float64
	if tight {
		v := 12.0
		pad = &v
	}
	return layout.LaneLayout(cnodes, cedges, dir, opt, pad)
}

func (swimlaneVariant) DrawGroup(c *layout.CNode, label *Label, style ResolvedStyle, classes, id string, dir layout.Dir, theme *SvgTheme, icons IconResolver) (string, bool) {
	left := c.X - c.W/2.0
	top := c.Y - c.H/2.0
	sideways := dir == layout.DirLR || dir == layout.DirRL
	cx := c.X
	cy := top + c.PadTop/2.0
	if sideways {
		cx = left + c.PadTop/2.0
		cy = c.Y
	}
	ink := InkFill(style.Shape, style.Text, theme, theme.Muted())
	text := LabelSVG(label, cx, cy, fmt.Sprintf(` class="pele-cluster-label"%s%s`, ink, style.Text), theme, icons)
	titlePart := text
	if sideways && text != "" {
		titlePart = fmt.Sprintf(`<g transform="rotate(-90 %s %s)">%s</g>`, Num(cx), Num(cy), text)
	}
	bandW := c.W
	bandH := c.PadTop
	if sideways {
		bandW = c.PadTop
		bandH = c.H
	}
	return fmt.Sprintf(
		`<g class="pele-cluster pele-lane%s" data-id="%s"><rect %s fill="none" stroke="%s"/><rect %s width="%s" height="%s" fill="%s" stroke="%s"%s/>%s</g>`,
		classes, id, RectBox(left, top, c.W, c.H), theme.Border(),
		XYAttrs(left, top), Num(bandW), Num(bandH), theme.SurfaceAlt(), theme.Border(), style.Shape, titlePart,
	), true
}

func (swimlaneVariant) FilledBox(c *layout.CNode, dir layout.Dir) ([4]float64, bool) {
	left := c.X - c.W/2.0
	top := c.Y - c.H/2.0
	if dir == layout.DirLR || dir == layout.DirRL {
		return [4]float64{left, top, left + c.PadTop, top + c.H}, true
	}
	return [4]float64{left, top, left + c.W, top + c.PadTop}, true
}
