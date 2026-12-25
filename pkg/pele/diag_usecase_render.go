package pele

import (
	"fmt"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func (m *usecaseModel) Render(ctx *renderContext) (intRendered, *Error) {
	return drawUsecase(m, ctx), nil
}

func ucDir(s string) layout.Dir {
	switch s {
	case "BT":
		return layout.DirBT
	case "LR":
		return layout.DirLR
	case "RL":
		return layout.DirRL
	}
	return layout.DirTB
}

func ucMarkerSVG(kind string, x, y, dx, dy float64, color, bg string) string {
	if kind == "generalization" {
		nx, ny, bx, by := -dy, dx, x-dx*10.0, y-dy*10.0
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%sZ" fill="%s" stroke="%s"/>`, intNum(x), intNum(y), intNum(bx+nx*5), intNum(by+ny*5), intNum(bx-nx*5), intNum(by-ny*5), bg, color)
	}
	return marker(kind, x, y, dx, dy, color, "none")
}

func ucMarkerTrim(kind string) float64 {
	if kind == "generalization" {
		return 10.0
	}
	return markerTrim(kind)
}

func drawUsecase(m *usecaseModel, ctx *renderContext) intRendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	small := math.Round(size * 0.84)
	tiny := math.Round(size * 0.78)
	rootDir := ucDir(m.Direction)

	index := make(map[string]int, len(m.Nodes))
	cnodes := make([]layout.CNode, len(m.Nodes))
	labels := make([]intLabel, len(m.Nodes))
	styles := make([]resolvedStyle, len(m.Nodes))

	for i, n := range m.Nodes {
		index[n.id] = i
		var rawStyles []string
		for _, c := range n.classes {
			rawStyles = append(rawStyles, m.ClassDefs[c]...)
		}
		rawStyles = append(rawStyles, n.styles...)
		styles[i] = resolveStyle(rawStyles)

		lblSize := size
		if n.kind == ucKindNote {
			lblSize = small
		}
		lbl := layoutLabel(n.label, false, ctx.Measurer, lblSize, 220.0, TextStyleNone, nil, nil)
		labels[i] = lbl

		switch n.kind {
		case ucKindBoundary:
			cnodes[i] = groupCNode(nil, 24.0, math.Max(34.0, lbl.Height+18.0), 20.0, math.Max(120.0, lbl.Width+32.0))
		case ucKindActor:
			w := math.Max(64.0, lbl.Width+16.0)
			h := 56.0 + lbl.Height + 10.0
			cnodes[i] = layout.NewCNode(w, h, -1)
		case ucKindJSON:
			maxK, maxV := 40.0, 40.0
			for _, row := range n.jsonRows {
				maxK = math.Max(maxK, ctx.Measurer.Width(row[0], small, TextStyleBold))
				maxV = math.Max(maxV, ctx.Measurer.Width(row[1], small, TextStyleNone))
			}
			w := math.Max(lbl.Width+24.0, maxK+maxV+36.0)
			h := 28.0 + float64(max(len(n.jsonRows), 1))*20.0 + 10.0
			cnodes[i] = layout.NewCNode(w, h, -1)
		case ucKindNote:
			cnodes[i] = layout.NewCNode(math.Max(90.0, lbl.Width+28.0), math.Max(36.0, lbl.Height+20.0), -1)
		default: // usecase
			w := math.Max(110.0, lbl.Width+36.0)
			h := math.Max(48.0, lbl.Height+24.0)
			if n.shape == "ellipse" {
				w = math.Max(120.0, lbl.Width*1.28+32.0)
				h = math.Max(52.0, lbl.Height*1.35+22.0)
			}
			cnodes[i] = layout.NewCNode(w, h, -1)
		}
	}
	for i, n := range m.Nodes {
		if n.parentID != "" {
			if pIdx, ok := index[n.parentID]; ok && pIdx != i {
				cnodes[i].Parent = int32(pIdx)
			}
		}
	}

	cedges := make([]layout.CEdge, 0, len(m.Edges))
	drawnEdges := make([]ucEdge, 0, len(m.Edges))
	edgeLabels := make([]intLabel, 0, len(m.Edges))
	for _, e := range m.Edges {
		src, ok1 := index[e.from]
		dst, ok2 := index[e.to]
		if !ok1 || !ok2 {
			continue
		}
		var lbl intLabel
		if e.label != "" {
			lbl = layoutLabel(e.label, false, ctx.Measurer, small, 200.0, TextStyleNone, nil, nil)
		}
		lw, lh := 0.0, 0.0
		if lbl.Width > 0 {
			lw, lh = lbl.Width+12.0, lbl.Height+4.0
		}
		drawnEdges = append(drawnEdges, e)
		edgeLabels = append(edgeLabels, lbl)
		cedges = append(cedges, layout.NewCEdge(src, dst, 1, lw, lh))
	}

	nodeSep, rankSep := 40.0, 56.0
	if ctx.Config != nil {
		nodeSep = ctx.Config.SectionFloatPos("usecase", "nodeSpacing", nodeSep, 2000.0)
		rankSep = ctx.Config.SectionFloatPos("usecase", "rankSpacing", rankSep, 2000.0)
	}
	res := layout.CompoundLayout(cnodes, cedges, rootDir, layout.LayeredOptions{
		NodeSep: nodeSep, EdgeSep: 16.0, RankSep: rankSep, PortSep: 20.0,
	})
	framed := frameCompoundLayout(cnodes, cedges, res, m.Title, size, 4000.0, ctx)

	var clusters, nodesOut, edgesOut, labelsOut strings.Builder
	bg := ctx.Theme.Bg()
	surface := ctx.Theme.Surface()
	surfaceAlt := ctx.Theme.SurfaceAlt()
	border := ctx.Theme.Border()
	lineCol := ctx.Theme.Line()

	for i, n := range m.Nodes {
		c := &cnodes[i]
		lbl := &labels[i]
		st := styles[i]
		shapeAttrs := fmt.Sprintf(` fill="%s" stroke="%s"`, surface, border)
		color := inkFill(st.Shape, st.Text, ctx.Theme, "")
		idAttr := escText(n.id)

		switch n.kind {
		case ucKindBoundary:
			x, y := c.X-c.W/2.0, c.Y-c.H/2.0
			clusters.WriteString(fmt.Sprintf(`<g class="pele-cluster pele-boundary" data-id="%s"><rect %s fill="%s" stroke="%s" stroke-dasharray="4 3"%s/>%s</g>`,
				idAttr, rectBox(x, y, c.W, c.H), surfaceAlt, border, st.Shape,
				labelSVG(lbl, x+12.0+lbl.Width/2.0, y+14.0+lbl.Height/2.0, fmt.Sprintf(` class="pele-label" font-weight="%s"%s`, ctx.Theme.HeadingWeight(), color), ctx.Theme, ctx.Icons),
			))
		case ucKindActor:
			top := -c.H / 2.0
			headFill := surface
			if n.shape == "awesome" {
				headFill = ctx.Theme.Accent()
			}
			body := fmt.Sprintf(
				`<circle cx="0" cy="%s" r="9" fill="%s" stroke="%s" stroke-width="1.5"%s/>`+
					`<path d="M0,%sV%sM-14,%sH14M0,%sL-11,%sM0,%sL11,%s" fill="none" stroke="%s" stroke-width="1.5" stroke-linecap="round"/>`,
				intNum(top+12), headFill, border, st.Shape,
				intNum(top+21), intNum(top+40), intNum(top+27), intNum(top+40), intNum(top+52), intNum(top+40), intNum(top+52), border,
			)
			body += labelSVG(lbl, 0, c.H/2.0-lbl.Height/2.0-2.0, ` class="pele-label"`+color+st.Text, ctx.Theme, ctx.Icons)
			nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-actor" data-id="%s" %s>%s</g>`, idAttr, translateAttr(c.X, c.Y), body))
		case ucKindJSON:
			x, y := -c.W/2.0, -c.H/2.0
			headH := 26.0
			var rows strings.Builder
			for ri, row := range n.jsonRows {
				ry := y + headH + 14.0 + float64(ri)*20.0
				rows.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-weight="%s" font-size="%s">%s</text><text x="%s" y="%s" font-size="%s" text-anchor="end">%s</text>`,
					intNum(x+10), intNum(ry), ctx.Theme.BoldWeight(), intNum(small), escText(row[0]),
					intNum(x+c.W-10), intNum(ry), intNum(small), escText(row[1]),
				))
			}
			body := fmt.Sprintf(`<rect %s%s/><line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>%s%s`,
				rectBox(x, y, c.W, c.H), ctx.Theme.Rounded(shapeAttrs+st.Shape),
				intNum(x), intNum(y+headH), intNum(x+c.W), intNum(y+headH), border,
				labelSVG(lbl, 0, y+headH/2.0, fmt.Sprintf(` class="pele-label" font-weight="%s"%s`, ctx.Theme.HeadingWeight(), color), ctx.Theme, ctx.Icons),
				rows.String(),
			)
			nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-json" data-id="%s" %s>%s</g>`, idAttr, translateAttr(c.X, c.Y), body))
		case ucKindNote:
			r, b, fold := c.W/2.0, c.H/2.0, 10.0
			body := fmt.Sprintf(`<path d="M%s,%sH%sL%s,%sV%sH%sZ" fill="%s" stroke="%s"%s/><path d="M%s,%sV%sH%s" fill="none" stroke="%s"/>%s`,
				intNum(-r), intNum(-b), intNum(r-fold), intNum(r), intNum(fold-b), intNum(b), intNum(-r), surfaceAlt, border, st.Shape,
				intNum(r-fold), intNum(-b), intNum(fold-b), intNum(r), border,
				labelSVG(lbl, 0, 0, fmt.Sprintf(` class="pele-label" font-size="%s"%s%s`, intNum(small), color, st.Text), ctx.Theme, ctx.Icons),
			)
			nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-note" data-id="%s" %s>%s</g>`, idAttr, translateAttr(c.X, c.Y), body))
		default:
			var outline string
			if n.shape == "ellipse" {
				outline = fmt.Sprintf(`<ellipse rx="%s" ry="%s"%s%s/>`, intNum(c.W/2.0), intNum(c.H/2.0), shapeAttrs, st.Shape)
				if n.business {
					outline += fmt.Sprintf(`<line class="pele-business" x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>`,
						intNum(c.W/2.0-14), intNum(c.H/2.0-8), intNum(c.W/2.0-6), intNum(-c.H/2.0+8), border)
				}
			} else {
				outline = fmt.Sprintf(`<rect %s%s/>`, rectBox(-c.W/2.0, -c.H/2.0, c.W, c.H), ctx.Theme.Rounded(shapeAttrs+st.Shape))
			}
			var stereo string
			if n.stereotype != "" {
				stLbl := layoutLabel("«"+n.stereotype+"»", false, ctx.Measurer, tiny, c.W-12, TextStyleNone, nil, nil)
				stereo = labelSVG(&stLbl, 0, -lbl.Height/2.0-4.0, fmt.Sprintf(` class="pele-stereotype" font-size="%s" fill="%s"`, intNum(tiny), ctx.Theme.Muted()), ctx.Theme, ctx.Icons)
			}
			body := outline + stereo + labelSVG(lbl, 0, 0, ` class="pele-label"`+color+st.Text, ctx.Theme, ctx.Icons)
			nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-usecase" data-id="%s" %s>%s</g>`, idAttr, translateAttr(c.X, c.Y), body))
		}
	}

	for i := range cedges {
		ce, e, lbl := &cedges[i], drawnEdges[i], &edgeLabels[i]
		if len(ce.Route) < 6 {
			continue
		}
		path := routePath(ce.Route, "", ucMarkerTrim(e.arrowStart), ucMarkerTrim(e.arrowEnd), nil, nil)
		dash := ""
		if e.dashed {
			dash = ` stroke-dasharray="5 4"`
		}
		marks := ucMarkerSVG(e.arrowStart, path.SX, path.SY, path.SDX, path.SDY, lineCol, bg) +
			ucMarkerSVG(e.arrowEnd, path.EX, path.EY, path.EDX, path.EDY, lineCol, bg)
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge pele-%s" data-id="%s"><path d="%s"%s/>%s</g>`, e.relType, escText(e.id), path.D, dash, marks))
		if lbl.Width > 0 {
			fill := ""
			if e.relType == "include" || e.relType == "extend" {
				fill = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
			}
			labelsOut.WriteString(edgeLabelSVG(e.id, lbl, ce.LabelX, ce.LabelY, fill, ctx.Theme, ctx.Icons))
		}
	}
	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))
	pushGroup(&content, "pele-clusters", clusters.String())
	appendEdgeLayers(&content, "", edgesOut.String(), "", labelsOut.String(), &small, ctx.Theme)
	content.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))
	return ctx.Finish("usecase", framed.Width, framed.Height, size, accessible{AccTitle: m.AccTitle, AccDescr: m.AccDescr}, content.String(), nil)
}
