package pele

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func signZero(v float64) float64 {
	if v > 0 {
		return 1.0
	}
	if v < 0 {
		return -1.0
	}
	return 0.0
}

func clampPositiveOpt(value *float64, fallback float64) float64 {
	if value != nil && *value > 0 {
		return math.Min(*value, 2000.0)
	}
	return fallback
}

func groupCNode(dir *layout.Dir, padX, padTop, padBottom, minW float64) layout.CNode {
	c := layout.NewCNode(0, 0, -1)
	c.IsGroup = true
	c.Dir = dir
	c.PadX = padX
	c.PadTop = padTop
	c.PadBottom = padBottom
	c.MinW = minW
	return c
}

func flowDirOf(cnodes []layout.CNode, i int, rootDir layout.Dir) layout.Dir {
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

func flowsSideways(cnodes []layout.CNode, i int, rootDir layout.Dir) bool {
	return !flowDirOf(cnodes, i, rootDir).IsVertical()
}

func expandSelfLoop(c *layout.CNode, sideways bool, loopPad float64, label *intLabel) {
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

type framedLayout struct {
	Width  float64
	Height float64
	Pad    float64
	Title  intLabel
}

func (f *framedLayout) TitleSVG(ctx *renderContext) string {
	return titleSVG(&f.Title, f.Width/2.0, f.Pad+f.Title.Height/2.0, ctx.Theme, ctx.Icons)
}

func frameCompoundLayout(cnodes []layout.CNode, cedges []layout.CEdge, res layout.CompoundResult, titleText string, size, maxTitleW float64, ctx *renderContext) framedLayout {
	pad := 8.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	title := titleLabel(titleText, ctx.Measurer, size, maxTitleW)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	inner := math.Max(res.Width, title.Width)
	ox := pad + (inner-res.Width)/2.0
	oy := pad + titleHeight
	layout.ShiftLayout(cnodes, cedges, ox, oy)
	return framedLayout{
		Width:  math.Ceil(inner + 2.0*pad),
		Height: math.Ceil(res.Height + titleHeight + 2.0*pad),
		Pad:    pad,
		Title:  title,
	}
}

func collectCrossings(cnodes []layout.CNode, cedges []layout.CEdge) intCrossings {
	crossings := make(intCrossings)
	hasGroup := false
	for i := range cnodes {
		if cnodes[i].IsGroup {
			hasGroup = true
			break
		}
	}
	if hasGroup {
		for i := range cedges {
			markCrossings(crossings, cedges[i].Route)
		}
	}
	return crossings
}

func pushClusterFill(fills *[]intFill, c *layout.CNode, shapeStyle string) {
	if paints(shapeStyle) {
		*fills = append(*fills, intFill{
			Bounds: [4]float64{c.X - c.W/2.0, c.Y - c.H/2.0, c.X + c.W/2.0, c.Y + c.H/2.0},
			Shape:  shapeStyle,
		})
	}
}

func stripDefaultClasses(cssClasses string) string {
	trimmed := strings.TrimPrefix(cssClasses, "default ")
	if trimmed == cssClasses {
		trimmed = strings.TrimPrefix(cssClasses, "default")
	}
	return classNames(trimmed)
}

func filterFlowEdgeClasses(classes string) string {
	var kept []string
	for c := range strings.FieldsSeq(classes) {
		if c != "edge-thickness-normal" && c != "edge-pattern-solid" && c != "flowchart-link" {
			kept = append(kept, c)
		}
	}
	return classNames(strings.Join(kept, " "))
}

func resolveEdgeStyle(compiled, inline []string) *resolvedStyle {
	if len(inline) == 0 && len(compiled) == 0 {
		return nil
	}
	combined := make([]string, 0, len(compiled)+len(inline))
	combined = append(combined, compiled...)
	combined = append(combined, inline...)
	res := resolveStyle(combined)
	return &res
}

type nodeInteraction struct {
	ID         string
	Label      string
	Classes    string
	Tooltip    string
	Link       string
	LinkTarget string
}

func wrapNodeInteractive(inner, text string, info nodeInteraction, links *[]LinkInfo, options *RenderOptions) string {
	isInternal := slices.Contains(strings.Fields(info.Classes), "internal-link")
	if isInternal && info.Label != "" && options.LinksEnabled() {
		name := decodeEntities(info.Label)
		text = linkedInternal(text, name, info.ID, links, options)
	}
	body := inner + text
	if info.Tooltip != "" {
		body = fmt.Sprintf("<title>%s</title>%s", escText(info.Tooltip), body)
	}
	if info.Link != "" {
		targetAttr := ""
		if info.LinkTarget != "" {
			targetAttr = fmt.Sprintf(` target="%s"`, intEsc(info.LinkTarget))
		}
		body = linked(body, info.Link, info.ID, links, options, targetAttr)
	}
	return body
}
