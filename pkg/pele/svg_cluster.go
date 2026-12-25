package pele

import (
	"fmt"
	"math"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

type intCrossings map[int64][]float64

func markCrossings(crossings intCrossings, route []float64) {
	for k := 0; k+2 < len(route); k += 3 {
		key := int64(math.Round(route[k+1]))
		crossings[key] = append(crossings[key], route[k])
	}
}

func clusterTitleX(c *layout.CNode, width float64, crossings intCrossings, pad float64) float64 {
	if width == 0 {
		return c.X
	}
	top := c.Y - c.H/2.0
	left := c.X - c.W/2.0
	half := width / 2.0
	candidates := [3]float64{left + pad - 6.0 + half, c.X, left + c.W - pad + 6.0 - half}
	xs, ok := crossings[int64(math.Round(top))]
	if !ok {
		return candidates[0]
	}
	best := candidates[0]
	bestGap := -1.0
	for _, x := range candidates {
		gap := math.Inf(1)
		for _, cx := range xs {
			if cx > left && cx < left+c.W {
				d := math.Abs(cx-x) - half
				if d < gap {
					gap = d
				}
			}
		}
		if gap >= 6.0 {
			return x
		}
		if gap > bestGap+0.5 {
			bestGap = gap
			best = x
		}
	}
	return best
}

func titleCrossed(c *layout.CNode, width, x float64, crossings intCrossings) bool {
	if width <= 0 {
		return false
	}
	xs, ok := crossings[int64(math.Round(c.Y-c.H/2.0))]
	if !ok {
		return false
	}
	left := c.X - c.W/2.0
	for _, cx := range xs {
		if cx > left && cx < left+c.W && math.Abs(cx-x) < width/2.0+4.0 {
			return true
		}
	}
	return false
}

func struckTitle(label *intLabel, x, y float64, attrs, id string, nodes []layout.CNode, index int, theme *SvgTheme, icons IconResolver) string {
	depth := 1
	p := nodes[index].Parent
	for p >= 0 && depth < 8 {
		depth++
		p = nodes[p].Parent
	}
	halo := theme.ClusterHalo(depth)
	outlineAttrs := fmt.Sprintf(` fill="none" stroke="%s" stroke-width="5" stroke-linejoin="round"`, halo)
	return fmt.Sprintf(`<g class="pele-cluster-title" data-id="%s">%s%s</g>`,
		id,
		labelSVG(label, x, y, outlineAttrs, theme, icons),
		labelSVG(label, x, y, attrs, theme, icons),
	)
}
