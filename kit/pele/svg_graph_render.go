package pele

import (
	"fmt"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/kit/pele/layout"
)

func SignZero(v float64) float64 {
	if v > 0 {
		return 1.0
	}
	if v < 0 {
		return -1.0
	}
	return 0.0
}

func ClampPositiveOpt(value *float64, fallback float64) float64 {
	if value != nil && *value > 0 {
		return math.Min(*value, 2000.0)
	}
	return fallback
}

func HollowOn(markers, fillShape, bg string) string {
	color, ok := ExtractCSSProp(fillShape, "fill")
	color = strings.TrimSpace(color)
	if !ok || color == "" {
		return markers
	}
	return strings.ReplaceAll(markers, fmt.Sprintf(` fill="%s"`, bg), fmt.Sprintf(` fill="%s"`, color))
}

func GroupCNode(dir *layout.Dir, padX, padTop, padBottom, minW float64) layout.CNode {
	c := layout.NewCNode(0, 0, -1)
	c.IsGroup = true
	c.Dir = dir
	c.PadX = padX
	c.PadTop = padTop
	c.PadBottom = padBottom
	c.MinW = minW
	return c
}

func FlowDirOf(cnodes []layout.CNode, i int, rootDir layout.Dir) layout.Dir {
	var dir *layout.Dir
	p := cnodes[i].Parent
	for hops := 0; p >= 0 && dir == nil && hops < 10_000; hops++ {
		dir = cnodes[p].Dir
		p = cnodes[p].Parent
	}
	if dir != nil {
		return *dir
	}
	return rootDir
}

func FlowsSideways(cnodes []layout.CNode, i int, rootDir layout.Dir) bool {
	return !FlowDirOf(cnodes, i, rootDir).IsVertical()
}

func ExpandSelfLoop(c *layout.CNode, sideways bool, loopPad float64, label *Label) {
	if sideways {
		extra := 0.0
		if label.Height > 0 {
			extra = label.Height + 8.0
		}
		c.H += 2.0 * (loopPad + extra)
	} else {
		extra := 0.0
		if label.Width > 0 {
			extra = label.Width + 12.0
		}
		c.W += 2.0 * (loopPad + extra)
	}
}

type FramedLayout struct {
	Width  float64
	Height float64
	Pad    float64
	Title  Label
}

func (f *FramedLayout) TitleSVG(ctx *RenderContext) string {
	return TitleSVG(&f.Title, f.Width/2.0, f.Pad+f.Title.Height/2.0, ctx.Theme, ctx.Icons)
}

func FrameCompoundLayout(cnodes []layout.CNode, cedges []layout.CEdge, res layout.CompoundResult, titleText string, size, maxTitleW float64, ctx *RenderContext) FramedLayout {
	pad := 8.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	title := TitleLabel(titleText, ctx.Measurer, size, maxTitleW)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	inner := math.Max(res.Width, title.Width)
	ox := pad + (inner-res.Width)/2.0
	oy := pad + titleHeight
	layout.ShiftLayout(cnodes, cedges, ox, oy)
	return FramedLayout{
		Width:  math.Ceil(inner + 2.0*pad),
		Height: math.Ceil(res.Height + titleHeight + 2.0*pad),
		Pad:    pad,
		Title:  title,
	}
}

func CollectCrossings(cnodes []layout.CNode, cedges []layout.CEdge) Crossings {
	crossings := make(Crossings)
	hasGroup := false
	for i := range cnodes {
		if cnodes[i].IsGroup {
			hasGroup = true
			break
		}
	}
	if hasGroup {
		for i := range cedges {
			MarkCrossings(crossings, cedges[i].Route)
		}
	}
	return crossings
}

func PushClusterFill(fills *[]Fill, c *layout.CNode, shapeStyle string) {
	if Paints(shapeStyle) {
		*fills = append(*fills, Fill{
			Bounds: [4]float64{c.X - c.W/2.0, c.Y - c.H/2.0, c.X + c.W/2.0, c.Y + c.H/2.0},
			Shape:  shapeStyle,
		})
	}
}

func StripDefaultClasses(cssClasses string) string {
	trimmed := strings.TrimPrefix(cssClasses, "default ")
	if trimmed == cssClasses {
		trimmed = strings.TrimPrefix(cssClasses, "default")
	}
	return ClassNames(trimmed)
}

func FilterFlowEdgeClasses(classes string) string {
	var kept []string
	for _, c := range strings.Fields(classes) {
		if c != "edge-thickness-normal" && c != "edge-pattern-solid" && c != "flowchart-link" {
			kept = append(kept, c)
		}
	}
	return ClassNames(strings.Join(kept, " "))
}

func ResolveEdgeStyle(compiled, inline []string) *ResolvedStyle {
	if len(inline) == 0 && len(compiled) == 0 {
		return nil
	}
	combined := make([]string, 0, len(compiled)+len(inline))
	combined = append(combined, compiled...)
	combined = append(combined, inline...)
	res := ResolveStyle(combined)
	return &res
}

type NodeInteraction struct {
	ID         string
	Label      string
	Classes    string
	Tooltip    string
	Link       string
	LinkTarget string
}

func WrapNodeInteractive(inner, text string, info NodeInteraction, links *[]LinkInfo, options *RenderOptions) string {
	isInternal := false
	for _, c := range strings.Fields(info.Classes) {
		if c == "internal-link" {
			isInternal = true
			break
		}
	}
	if isInternal && info.Label != "" && options.LinksEnabled() {
		name := DecodeEntities(info.Label)
		text = LinkedInternal(text, name, info.ID, links, options)
	}
	body := inner + text
	if info.Tooltip != "" {
		body = fmt.Sprintf("<title>%s</title>%s", EscText(info.Tooltip), body)
	}
	if info.Link != "" {
		targetAttr := ""
		if info.LinkTarget != "" {
			targetAttr = fmt.Sprintf(` target="%s"`, Esc(info.LinkTarget))
		}
		body = Linked(body, info.Link, info.ID, links, options, targetAttr)
	}
	return body
}
