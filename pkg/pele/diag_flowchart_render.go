package pele

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

// --- Flowchart Renderer (shared with Swimlane via FlowVariant) ---

type flowVariant interface {
	VariantDiagramType() string
	PrepareNodes(nodes *[]flowGraphNode)
	LayoutGraph(cnodes []layout.CNode, cedges []layout.CEdge, dir layout.Dir, opt layout.LayeredOptions, tight bool) layout.CompoundResult
	DrawGroup(c *layout.CNode, label *intLabel, style resolvedStyle, classes, id string, dir layout.Dir, theme *SvgTheme, icons IconResolver) (string, bool)
	FilledBox(c *layout.CNode, dir layout.Dir) ([4]float64, bool)
}

type flowGraphNode struct {
	ID                string
	Label             string
	HasLabel          bool
	LabelType         flowLabelType
	Shape             string
	IsGroup           bool
	ParentID          string
	CSSStyles         []string
	CSSCompiledStyles []string
	CSSClasses        string
	Dir               string
	Link              string
	LinkTarget        string
	Tooltip           string
	Icon              string
	Pos               string
	Img               string
	AssetWidth        *float64
	AssetHeight       *float64
	Constraint        string
}

type flowNodeView struct {
	node      flowGraphNode
	style     resolvedStyle
	label     intLabel
	shape     shapeKind
	shapeName string
	w, h, dy  float64
}

func (db *flowDb) Render(ctx *renderContext) (intRendered, *Error) {
	return renderFlowchart(db, ctx, nil), nil
}

func renderFlowchart(db *flowDb, ctx *renderContext, variant flowVariant) intRendered {
	fitted := func(down bool) intRendered {
		return tighten(ctx.Options, func(tight bool) intRendered {
			return drawFlowchart(db, ctx, variant, down, tight)
		})
	}
	if runsAcross(db.Direction) {
		return turnToFit(ctx.Options, fitted)
	}
	return fitted(false)
}

func flowAssetSize(v *float64, fallback float64) float64 {
	if v != nil && *v > 0 && *v <= 4000.0 {
		return *v
	}
	return fallback
}

func drawFlowchart(db *flowDb, ctx *renderContext, variant flowVariant, turned, tight bool) intRendered {
	const (
		flowNodeSep  = 40.0
		flowEdgeSep  = 16.0
		flowRankSep  = 48.0
		flowGroupPad = 20.0
		flowLoopPad  = 26.0
	)
	groupPad := flowGroupPad
	if tight {
		groupPad = 12.0
	}

	var curveOpt string
	var wrappingOpt, nodeSpacingOpt, rankSpacingOpt *float64
	if variant != nil {
		if sec := ctx.Config.Section(variant.VariantDiagramType()); sec != nil {
			curveOpt, _ = getMapStr(sec, "curve")
			if v, ok := getMapFloat(sec, "wrappingWidth"); ok {
				wrappingOpt = &v
			}
			if v, ok := getMapFloat(sec, "nodeSpacing"); ok {
				nodeSpacingOpt = &v
			}
			if v, ok := getMapFloat(sec, "rankSpacing"); ok {
				rankSpacingOpt = &v
			}
		}
	} else {
		if ctx.Config.Flowchart.Curve != nil {
			curveOpt = *ctx.Config.Flowchart.Curve
		}
		wrappingOpt = ctx.Config.Flowchart.WrappingWidth
		nodeSpacingOpt = ctx.Config.Flowchart.NodeSpacing
		rankSpacingOpt = ctx.Config.Flowchart.RankSpacing
	}

	// Build unified node list (groups + leaf nodes).
	var gnodes []flowGraphNode
	parentOf := make(map[string]string)
	for _, sg := range db.Subgraphs {
		for _, member := range sg.Nodes {
			parentOf[member] = sg.ID
		}
	}
	// List groups last-declared first (matching v/pele graph.rs + lanes.rs).
	for _, sg := range slices.Backward(db.Subgraphs) {
		compiled := compileFlowClasses(sg.Classes, db.ClassDefs)
		gnodes = append(gnodes, flowGraphNode{
			ID:                sg.ID,
			Label:             sg.Title,
			HasLabel:          sg.Title != "",
			LabelType:         sg.LabelType,
			Shape:             "rect",
			IsGroup:           true,
			ParentID:          sg.ParentID,
			CSSStyles:         sg.Styles,
			CSSCompiledStyles: compiled,
			CSSClasses:        strings.Join(sg.Classes, " "),
			Dir:               sg.Dir,
		})
	}
	for _, n := range db.Nodes {
		compiled := compileFlowClasses(n.Classes, db.ClassDefs)
		lbl := n.Text
		if !n.HasText && lbl == "" {
			lbl = n.ID
		}
		gnodes = append(gnodes, flowGraphNode{
			ID:                n.ID,
			Label:             lbl,
			HasLabel:          true,
			LabelType:         n.LabelType,
			Shape:             n.ShapeType,
			IsGroup:           false,
			ParentID:          parentOf[n.ID],
			CSSStyles:         n.Styles,
			CSSCompiledStyles: compiled,
			CSSClasses:        strings.Join(n.Classes, " "),
			Dir:               n.Dir,
			Link:              n.Link,
			LinkTarget:        n.LinkTarget,
			Tooltip:           n.Tooltip,
			Icon:              n.Icon,
			Pos:               n.Pos,
			Img:               n.Img,
			AssetWidth:        n.AssetWidth,
			AssetHeight:       n.AssetHeight,
			Constraint:        n.Constraint,
		})
	}

	if variant != nil {
		variant.PrepareNodes(&gnodes)
	}

	size := 16.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	edgeSize := math.Round(size * 0.875)
	wrapWidth := clampPositiveOpt(wrappingOpt, 200.0)
	if variant != nil && tight && wrapWidth > 100.0 {
		wrapWidth = 100.0
	}
	shapeAttrs := ctx.Theme.ShapeAttrs()
	lineAttrs := ctx.Theme.LineAttrs()

	index := make(map[string]int, len(gnodes))
	for i, n := range gnodes {
		index[n.ID] = i
	}

	views := make([]flowNodeView, 0, len(gnodes))
	cnodes := make([]layout.CNode, 0, len(gnodes))

	for _, node := range gnodes {
		style := resolveCombinedStyle(node.CSSCompiledStyles, node.CSSStyles)
		textStyle := style.TextStyle()
		markdown := node.LabelType == flowLabelMarkdown
		fontSize := size
		if style.FontSize != nil {
			fontSize = *style.FontSize
		}

		var view flowNodeView
		var c layout.CNode
		if node.IsGroup {
			maxW := 4000.0
			if variant != nil && tight {
				maxW = math.Max(80.0, titleRoom(ctx.Options)/2.0)
			}
			label := layoutLabel(node.Label, markdown, ctx.Measurer, fontSize, maxW, textStyle, ctx.Icons, ctx.Math)
			padTop := flowGroupPad
			if label.Height > 0 {
				padTop = label.Height + 16.0
			}
			var dirPtr *layout.Dir
			if node.Dir != "" {
				d := layout.Direction(node.Dir)
				dirPtr = &d
			}
			c = groupCNode(dirPtr, groupPad, padTop, groupPad, label.Width+2.0*groupPad-12.0)
			view = flowNodeView{node: node, style: style, label: label, shape: shapeRect, shapeName: "group"}
		} else {
			shapeName := canonicalFlowShape(node.Shape)
			shape := shapeKindFromCanonical(shapeName)
			hasText := node.Img != "" || node.Icon != "" || shapeHasLabel(shape)
			text := ""
			if hasText {
				text = node.Label
			}
			label := layoutLabel(text, markdown, ctx.Measurer, fontSize, wrapWidth, textStyle, ctx.Icons, ctx.Math)
			var w, h, dy float64
			if node.Img != "" || node.Icon != "" {
				boxSz := 48.0
				if node.Img != "" {
					boxSz = 80.0
				}
				aw := flowAssetSize(node.AssetWidth, boxSz)
				ah := flowAssetSize(node.AssetHeight, boxSz)
				w = math.Max(aw, label.Width+8.0)
				h = ah
				if label.Height > 0 {
					h += label.Height + 6.0
					if node.Pos == "t" {
						dy = -ah / 2.0
					} else {
						dy = ah / 2.0
					}
				}
			} else {
				sz := calcShapeSize(shape, label.Width, label.Height)
				w, h, dy = sz.W, sz.H, sz.DY
			}
			c = layout.NewCNode(w, h, -1)
			view = flowNodeView{node: node, style: style, label: label, shape: shape, shapeName: shapeName, w: w, h: h, dy: dy}
		}
		c.Seq = len(views)
		views = append(views, view)
		cnodes = append(cnodes, c)
	}

	for i, view := range views {
		if view.node.ParentID != "" {
			if pid, ok := index[view.node.ParentID]; ok {
				cnodes[i].Parent = int32(pid)
			}
		}
	}

	var edgeEnds [][2]int
	for _, e := range db.Edges {
		s, ok1 := index[e.Start]
		d, ok2 := index[e.End]
		if ok1 && ok2 {
			edgeEnds = append(edgeEnds, [2]int{s, d})
		}
	}
	layout.InheritCrossedDirections(cnodes, edgeEnds)

	rootDir := layout.Direction(db.Direction)
	if turned {
		rootDir = layout.DirTB
	}

	for i, view := range views {
		if view.node.IsGroup {
			cnodes[i].Span = math.Inf(1)
		} else if view.node.Img == "" && view.node.Icon == "" {
			cnodes[i].Span = shapeSpan(view.shape, view.w, view.h, flowsSideways(cnodes, i, rootDir))
		}
	}

	cedges := make([]layout.CEdge, 0, len(db.Edges))
	edgeLabels := make([]intLabel, 0, len(db.Edges))
	drawn := make([]*flowEdge, 0, len(db.Edges))

	for ei, edge := range db.Edges {
		src, ok1 := index[edge.Start]
		dst, ok2 := index[edge.End]
		if !ok1 || !ok2 {
			continue
		}
		label := layoutLabel(edge.Text, edge.LabelType == flowLabelMarkdown, ctx.Measurer, edgeSize, wrapWidth, TextStyleNone, ctx.Icons, ctx.Math)
		if src == dst {
			expandSelfLoop(&cnodes[src], flowsSideways(cnodes, src, rootDir), flowLoopPad, &label)
		}
		lw, lh := 0.0, 0.0
		if label.Width > 0 {
			lw = label.Width + 12.0
		}
		if label.Height > 0 {
			lh = label.Height + 4.0
		}
		minlen := edge.MinLen
		if minlen <= 0 {
			minlen = 1
		}
		edgeCopy := *edge
		if ls, ok := db.LinkStyles[ei]; ok {
			edgeCopy.Style = append(append([]string{}, db.DefaultLinkStyle...), ls...)
		} else if len(db.DefaultLinkStyle) > 0 {
			edgeCopy.Style = append([]string{}, db.DefaultLinkStyle...)
		}
		if edgeCopy.Curve == "" {
			edgeCopy.Curve = curveOpt
		}
		drawn = append(drawn, &edgeCopy)
		edgeLabels = append(edgeLabels, label)
		cedges = append(cedges, layout.NewCEdge(src, dst, minlen, lw, lh))
	}

	tightNodeFactor := 1.0
	tightRankFactor := 1.0
	if tight {
		tightNodeFactor = 0.5
		tightRankFactor = 0.75
	}
	layoutOpts := layout.LayeredOptions{
		NodeSep:  clampPositiveOpt(nodeSpacingOpt, flowNodeSep) * tightNodeFactor,
		EdgeSep:  flowEdgeSep,
		RankSep:  clampPositiveOpt(rankSpacingOpt, flowRankSep) * tightRankFactor,
		PortSep:  20.0,
		Tracks:   strings.HasPrefix(curveOpt, "step"),
		Straight: curveOpt == "linear",
		HeadRoom: markerTrim("arrow_point"),
	}

	var res layout.CompoundResult
	if variant != nil {
		res = variant.LayoutGraph(cnodes, cedges, rootDir, layoutOpts, tight)
	} else {
		res = layout.CompoundLayout(cnodes, cedges, rootDir, layoutOpts)
		if ctx.Options != nil && ctx.Options.MaxWidth != nil && *ctx.Options.MaxWidth > 0 {
			if wrapped, ok := layout.WrapComponents(cnodes, cedges, *ctx.Options.MaxWidth, layoutOpts.NodeSep); ok {
				res = wrapped
			}
		}
	}

	maxTitleW := 4000.0
	if tight {
		maxTitleW = titleRoom(ctx.Options)
	}
	framed := frameCompoundLayout(cnodes, cedges, res, db.Title, size, maxTitleW, ctx)
	var links []LinkInfo
	crossings := collectCrossings(cnodes, cedges)

	var clusters, struckTitles, nodesOut strings.Builder
	var fills []intFill

	for i, view := range views {
		c := &cnodes[i]
		node := &view.node
		x, y := c.X, c.Y
		classes := stripDefaultClasses(node.CSSClasses)
		id := escText(node.ID)

		if c.IsGroup && c.Parent < 0 && variant != nil {
			if custom, ok := variant.DrawGroup(c, &view.label, view.style, classes, id, rootDir, ctx.Theme, ctx.Icons); ok {
				if paints(view.style.Shape) {
					if bounds, ok := variant.FilledBox(c, rootDir); ok {
						fills = append(fills, intFill{Bounds: bounds, Shape: view.style.Shape})
					}
				}
				clusters.WriteString(custom)
				continue
			}
		}

		if c.IsGroup {
			pushClusterFill(&fills, c, view.style.Shape)
			titleX := clusterTitleX(c, view.label.Width, crossings, groupPad)
			titleY := y - c.H/2.0 + 8.0 + view.label.Height/2.0
			struck := titleCrossed(c, view.label.Width, titleX, crossings)
			var titleFill string
			if struck {
				titleFill = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
			} else {
				titleFill = inkFill(view.style.Shape, view.style.Text, ctx.Theme, ctx.Theme.Muted())
			}
			titleAttrs := fmt.Sprintf(` class="pele-cluster-label"%s%s`, titleFill, view.style.Text)
			if struck {
				struckTitles.WriteString(struckTitle(&view.label, titleX, titleY, titleAttrs, id, cnodes, i, ctx.Theme, ctx.Icons))
			}
			fillOp := ` fill-opacity="0.5"`
			if setsFill(view.style.Shape) {
				fillOp = ""
			}
			labelPart := ""
			if !struck {
				labelPart = labelSVG(&view.label, titleX, titleY, titleAttrs, ctx.Theme, ctx.Icons)
			}
			clusters.WriteString(fmt.Sprintf(
				`<g class="pele-cluster%s" data-id="%s"><rect %s fill="%s"%s stroke="%s"%s/>%s</g>`,
				classes, id, rectBox(x-c.W/2.0, y-c.H/2.0, c.W, c.H),
				ctx.Theme.SurfaceAlt(), fillOp, ctx.Theme.Border(), ctx.Theme.Rounded(view.style.Shape), labelPart,
			))
			continue
		}

		w, h := view.w, view.h
		inkStr := ""
		var inner string
		if node.Img != "" {
			aw := flowAssetSize(node.AssetWidth, 80.0)
			ah := flowAssetSize(node.AssetHeight, 80.0)
			top := -ah / 2.0
			if view.label.Height > 0 {
				if node.Pos == "t" {
					top = h/2.0 - ah
				} else {
					top = -h / 2.0
				}
			}
			safe := safeURL(node.Img)
			if srcURL, ok := imageURL(safe, ctx.Options); ok {
				par := "none"
				if node.Constraint == "on" {
					par = "xMidYMid meet"
				}
				inner = fmt.Sprintf(`<image href="%s" %s preserveAspectRatio="%s"/>`, intEsc(srcURL), rectBox(-aw/2.0, top, aw, ah), par)
			}
		} else if node.Icon != "" {
			boxSz := flowAssetSize(node.AssetHeight, 48.0)
			top := -boxSz / 2.0
			if view.label.Height > 0 {
				if node.Pos == "t" {
					top = h/2.0 - boxSz
				} else {
					top = -h / 2.0
				}
			}
			var frame string
			switch node.Shape {
			case "icon":
				frame = ""
			case "iconCircle":
				frame = fmt.Sprintf(`<circle cy="%s" r="%s"%s%s/>`, intNum(top+boxSz/2.0), intNum(boxSz/2.0), shapeAttrs, view.style.Shape)
			default:
				rx := "0"
				if node.Shape == "iconRounded" {
					rx = "8"
				}
				frame = fmt.Sprintf(`<rect %s rx="%s"%s%s/>`, rectBox(-boxSz/2.0, top, boxSz, boxSz), rx, shapeAttrs, view.style.Shape)
			}
			glyph := boxSz * 0.6
			inner = frame + iconSVG(node.Icon, -glyph/2.0, top+(boxSz-glyph)/2.0, glyph, ctx.Icons)
		} else {
			shapeFull := shapeAttrs + view.style.Shape
			lineFull := lineAttrs + view.style.Line
			if shapeFilled(view.shape) {
				inkStr = inkFill(view.style.Shape, view.style.Text, ctx.Theme, "")
			}
			inner = drawShape(view.shape, w, h, shapeFull, lineFull, ctx.Theme)
		}

		text := labelSVG(&view.label, 0, view.dy, fmt.Sprintf(` class="pele-label"%s%s`, inkStr, view.style.Text), ctx.Theme, ctx.Icons)
		body := wrapNodeInteractive(inner, text, nodeInteraction{
			ID: node.ID, Label: node.Label, Classes: classes, Tooltip: node.Tooltip, Link: node.Link, LinkTarget: node.LinkTarget,
		}, &links, ctx.Options)
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-shape-%s%s" data-id="%s" %s>%s</g>`,
			view.shapeName, classes, id, translateAttr(x, y), body))
	}

	var reach sideReach
	for i := range cedges {
		ce := &cedges[i]
		if ce.Src == ce.Dst || drawn[i].Thickness == "invisible" || len(ce.Route) < 6 {
			continue
		}
		reach.Add(ce.Src, endSide(ce.Route, 0, &cnodes[ce.Src]), drawn[i].ArrowStart)
		reach.Add(ce.Dst, endSide(ce.Route, len(ce.Route)-3, &cnodes[ce.Dst]), drawn[i].ArrowEnd)
	}

	var casings, edgesOut, labelsOut strings.Builder
	loopSeen := make(map[int]int)

	for i := range cedges {
		ce := &cedges[i]
		edge := drawn[i]
		label := &edgeLabels[i]
		style := resolveEdgeStyle(nil, edge.Style)
		lineStyle := ""
		strokeOpt := ""
		textStyle := ""
		if style != nil {
			lineStyle = style.Line
			strokeOpt = style.Stroke
			textStyle = style.Text
		}
		if edge.Thickness != "invisible" {
			startType := edge.ArrowStart
			endType := edge.ArrowEnd
			var path edgePath
			if ce.Src == ce.Dst {
				view := &views[ce.Src]
				k := loopSeen[ce.Src]
				loopSeen[ce.Src] = k + 1
				path = loopPath(cnodes[ce.Src].X, cnodes[ce.Src].Y, view.w, view.h, k,
					flowsSideways(cnodes, ce.Src, rootDir), flowLoopPad, markerTrim(endType),
					ce.LabelW, ce.LabelH, &ce.LabelX, &ce.LabelY)
			} else if len(ce.Route) >= 6 {
				route := make([]float64, len(ce.Route))
				copy(route, ce.Route)
				leaves := reach.Of(ce.Src, endSide(route, 0, &cnodes[ce.Src]))
				arrives := reach.Of(ce.Dst, endSide(route, len(route)-3, &cnodes[ce.Dst]))
				insetRoute(route, 0, views[ce.Src].shape, views[ce.Src].w, views[ce.Src].h, &cnodes[ce.Src])
				insetRoute(route, len(route)-3, views[ce.Dst].shape, views[ce.Dst].w, views[ce.Dst].h, &cnodes[ce.Dst])
				path = routePath(route, edge.Curve, markerTrim(startType), markerTrim(endType), &leaves, &arrives)
			}
			if path.D != "" {
				color, strokeOverride := resolveEdgePaint(&path, []float64{path.SX, path.SY, path.EX, path.EY}, fills, lineStyle, strokeOpt, startType, endType, edge.Thickness == "thick", ctx.Theme, &casings)
				pathAttrs := ""
				switch edge.Thickness {
				case "thick":
					pathAttrs = ` stroke-width="2.5"`
				case "dotted":
					pathAttrs = ` stroke-dasharray="3 4"`
				}
				classes := filterFlowEdgeClasses(strings.Join(edge.Classes, " "))
				bg := ctx.Theme.Bg()
				edgesOut.WriteString(fmt.Sprintf(
					`<g class="pele-edge%s" data-id="%s"%s%s><path d="%s"%s/>%s%s</g>`,
					classes, escText(edge.ID), strokeOverride, lineStyle, path.D, pathAttrs,
					marker(startType, path.SX, path.SY, path.SDX, path.SDY, color, bg),
					marker(endType, path.EX, path.EY, path.EDX, path.EDY, color, bg),
				))
			}
		}
		if label.Width > 0 {
			labelsOut.WriteString(edgeLabelSVG(edge.ID, label, ce.LabelX, ce.LabelY, textStyle, ctx.Theme, ctx.Icons))
		}
	}

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))
	pushGroup(&content, "pele-clusters", clusters.String())
	appendEdgeLayers(&content, casings.String(), edgesOut.String(), struckTitles.String(), labelsOut.String(), &edgeSize, ctx.Theme)
	content.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))

	kind := "flowchart"
	if variant != nil {
		kind = variant.VariantDiagramType()
	}
	return ctx.Finish(kind, framed.Width, framed.Height, size, accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, content.String(), links)
}

func compileFlowClasses(classes []string, defs map[string]*flowClassDef) []string {
	var out []string
	for _, cls := range classes {
		if cd, ok := defs[cls]; ok {
			out = append(out, cd.Styles...)
			out = append(out, cd.TextStyles...)
		}
	}
	return out
}
