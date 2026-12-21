package pele

import (
	"fmt"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func (m *UsecaseModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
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
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%sZ" fill="%s" stroke="%s"/>`, Num(x), Num(y), Num(bx+nx*5), Num(by+ny*5), Num(bx-nx*5), Num(by-ny*5), bg, color)
	}
	return Marker(kind, x, y, dx, dy, color, "none")
}

func ucMarkerTrim(kind string) float64 {
	if kind == "generalization" {
		return 10.0
	}
	return MarkerTrim(kind)
}

func drawUsecase(m *UsecaseModel, ctx *RenderContext) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	small := math.Round(size * 0.84)
	tiny := math.Round(size * 0.78)
	rootDir := ucDir(m.Direction)

	index := make(map[string]int, len(m.Nodes))
	cnodes := make([]layout.CNode, len(m.Nodes))
	labels := make([]Label, len(m.Nodes))
	styles := make([]ResolvedStyle, len(m.Nodes))

	for i, n := range m.Nodes {
		index[n.id] = i
		var rawStyles []string
		for _, c := range n.classes {
			rawStyles = append(rawStyles, m.ClassDefs[c]...)
		}
		rawStyles = append(rawStyles, n.styles...)
		styles[i] = ResolveStyle(rawStyles)

		lblSize := size
		if n.kind == ucKindNote {
			lblSize = small
		}
		lbl := LayoutLabel(n.label, false, ctx.Measurer, lblSize, 220.0, TextStyleNone, nil, nil)
		labels[i] = lbl

		switch n.kind {
		case ucKindBoundary:
			cnodes[i] = GroupCNode(nil, 24.0, math.Max(34.0, lbl.Height+18.0), 20.0, math.Max(120.0, lbl.Width+32.0))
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
	edgeLabels := make([]Label, 0, len(m.Edges))
	for _, e := range m.Edges {
		src, ok1 := index[e.from]
		dst, ok2 := index[e.to]
		if !ok1 || !ok2 {
			continue
		}
		var lbl Label
		if e.label != "" {
			lbl = LayoutLabel(e.label, false, ctx.Measurer, small, 200.0, TextStyleNone, nil, nil)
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
	framed := FrameCompoundLayout(cnodes, cedges, res, m.Title, size, 4000.0, ctx)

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
		color := InkFill(st.Shape, st.Text, ctx.Theme, "")
		idAttr := EscText(n.id)

		switch n.kind {
		case ucKindBoundary:
			x, y := c.X-c.W/2.0, c.Y-c.H/2.0
			clusters.WriteString(fmt.Sprintf(`<g class="pele-cluster pele-boundary" data-id="%s"><rect %s fill="%s" stroke="%s" stroke-dasharray="4 3"%s/>%s</g>`,
				idAttr, RectBox(x, y, c.W, c.H), surfaceAlt, border, st.Shape,
				LabelSVG(lbl, x+12.0+lbl.Width/2.0, y+14.0+lbl.Height/2.0, fmt.Sprintf(` class="pele-label" font-weight="%s"%s`, ctx.Theme.HeadingWeight(), color), ctx.Theme, ctx.Icons),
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
				Num(top+12), headFill, border, st.Shape,
				Num(top+21), Num(top+40), Num(top+27), Num(top+40), Num(top+52), Num(top+40), Num(top+52), border,
			)
			body += LabelSVG(lbl, 0, c.H/2.0-lbl.Height/2.0-2.0, ` class="pele-label"`+color+st.Text, ctx.Theme, ctx.Icons)
			nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-actor" data-id="%s" %s>%s</g>`, idAttr, TranslateAttr(c.X, c.Y), body))
		case ucKindJSON:
			x, y := -c.W/2.0, -c.H/2.0
			headH := 26.0
			var rows strings.Builder
			for ri, row := range n.jsonRows {
				ry := y + headH + 14.0 + float64(ri)*20.0
				rows.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-weight="%s" font-size="%s">%s</text><text x="%s" y="%s" font-size="%s" text-anchor="end">%s</text>`,
					Num(x+10), Num(ry), ctx.Theme.BoldWeight(), Num(small), EscText(row[0]),
					Num(x+c.W-10), Num(ry), Num(small), EscText(row[1]),
				))
			}
			body := fmt.Sprintf(`<rect %s%s/><line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>%s%s`,
				RectBox(x, y, c.W, c.H), ctx.Theme.Rounded(shapeAttrs+st.Shape),
				Num(x), Num(y+headH), Num(x+c.W), Num(y+headH), border,
				LabelSVG(lbl, 0, y+headH/2.0, fmt.Sprintf(` class="pele-label" font-weight="%s"%s`, ctx.Theme.HeadingWeight(), color), ctx.Theme, ctx.Icons),
				rows.String(),
			)
			nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-json" data-id="%s" %s>%s</g>`, idAttr, TranslateAttr(c.X, c.Y), body))
		case ucKindNote:
			r, b, fold := c.W/2.0, c.H/2.0, 10.0
			body := fmt.Sprintf(`<path d="M%s,%sH%sL%s,%sV%sH%sZ" fill="%s" stroke="%s"%s/><path d="M%s,%sV%sH%s" fill="none" stroke="%s"/>%s`,
				Num(-r), Num(-b), Num(r-fold), Num(r), Num(fold-b), Num(b), Num(-r), surfaceAlt, border, st.Shape,
				Num(r-fold), Num(-b), Num(fold-b), Num(r), border,
				LabelSVG(lbl, 0, 0, fmt.Sprintf(` class="pele-label" font-size="%s"%s%s`, Num(small), color, st.Text), ctx.Theme, ctx.Icons),
			)
			nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-note" data-id="%s" %s>%s</g>`, idAttr, TranslateAttr(c.X, c.Y), body))
		default:
			var outline string
			if n.shape == "ellipse" {
				outline = fmt.Sprintf(`<ellipse rx="%s" ry="%s"%s%s/>`, Num(c.W/2.0), Num(c.H/2.0), shapeAttrs, st.Shape)
				if n.business {
					outline += fmt.Sprintf(`<line class="pele-business" x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>`,
						Num(c.W/2.0-14), Num(c.H/2.0-8), Num(c.W/2.0-6), Num(-c.H/2.0+8), border)
				}
			} else {
				outline = fmt.Sprintf(`<rect %s%s/>`, RectBox(-c.W/2.0, -c.H/2.0, c.W, c.H), ctx.Theme.Rounded(shapeAttrs+st.Shape))
			}
			var stereo string
			if n.stereotype != "" {
				stLbl := LayoutLabel("«"+n.stereotype+"»", false, ctx.Measurer, tiny, c.W-12, TextStyleNone, nil, nil)
				stereo = LabelSVG(&stLbl, 0, -lbl.Height/2.0-4.0, fmt.Sprintf(` class="pele-stereotype" font-size="%s" fill="%s"`, Num(tiny), ctx.Theme.Muted()), ctx.Theme, ctx.Icons)
			}
			body := outline + stereo + LabelSVG(lbl, 0, 0, ` class="pele-label"`+color+st.Text, ctx.Theme, ctx.Icons)
			nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-usecase" data-id="%s" %s>%s</g>`, idAttr, TranslateAttr(c.X, c.Y), body))
		}
	}

	for i := range cedges {
		ce, e, lbl := &cedges[i], drawnEdges[i], &edgeLabels[i]
		if len(ce.Route) < 6 {
			continue
		}
		path := RoutePath(ce.Route, "", ucMarkerTrim(e.arrowStart), ucMarkerTrim(e.arrowEnd), nil, nil)
		dash := ""
		if e.dashed {
			dash = ` stroke-dasharray="5 4"`
		}
		marks := ucMarkerSVG(e.arrowStart, path.SX, path.SY, path.SDX, path.SDY, lineCol, bg) +
			ucMarkerSVG(e.arrowEnd, path.EX, path.EY, path.EDX, path.EDY, lineCol, bg)
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge pele-%s" data-id="%s"><path d="%s"%s/>%s</g>`, e.relType, EscText(e.id), path.D, dash, marks))
		if lbl.Width > 0 {
			fill := ""
			if e.relType == "include" || e.relType == "extend" {
				fill = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
			}
			labelsOut.WriteString(EdgeLabelSVG(e.id, lbl, ce.LabelX, ce.LabelY, fill, ctx.Theme, ctx.Icons))
		}
	}
	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))
	PushGroup(&content, "pele-clusters", clusters.String())
	AppendEdgeLayers(&content, "", edgesOut.String(), "", labelsOut.String(), &small, ctx.Theme)
	content.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))
	return ctx.Finish("usecase", framed.Width, framed.Height, size, Accessible{AccTitle: m.AccTitle, AccDescr: m.AccDescr}, content.String(), nil)
}
