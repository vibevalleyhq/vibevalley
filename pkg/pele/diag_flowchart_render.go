package pele

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

// --- Flowchart Renderer (shared with Swimlane via FlowVariant) ---

type FlowVariant struct {
	DiagramType  string
	PrepareNodes func(nodes *[]flowGraphNode)
	LayoutGraph  func(cnodes []layout.CNode, cedges []layout.CEdge, dir layout.Dir, opt layout.LayeredOptions, tight bool) layout.CompoundResult
	DrawGroup    func(c *layout.CNode, label *Label, style ResolvedStyle, classes, id string, dir layout.Dir, theme *SvgTheme, icons IconResolver) (string, bool)
	FilledBox    func(c *layout.CNode, dir layout.Dir) ([4]float64, bool)
}

type flowGraphNode struct {
	ID                string
	Label             string
	HasLabel          bool
	LabelType         FlowLabelType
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
	style     ResolvedStyle
	label     Label
	shape     ShapeKind
	shapeName string
	w, h, dy  float64
}

func (db *FlowDb) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return RenderFlowchart(db, ctx, nil), nil
}

func RenderFlowchart(db *FlowDb, ctx *RenderContext, variant *FlowVariant) Rendered {
	fitted := func(down bool) Rendered {
		return Tighten(ctx.Options, func(tight bool) Rendered {
			return drawFlowchart(db, ctx, variant, down, tight)
		})
	}
	if RunsAcross(db.Direction) {
		return TurnToFit(ctx.Options, fitted)
	}
	return fitted(false)
}

func flowAssetSize(v *float64, fallback float64) float64 {
	if v != nil && *v > 0 && *v <= 4000.0 {
		return *v
	}
	return fallback
}

type flowRenderPlan struct {
	size           float64
	edgeSize       float64
	wrapWidth      float64
	groupPad       float64
	curveOpt       string
	wrappingOpt    *float64
	nodeSpacingOpt *float64
	rankSpacingOpt *float64
	tight          bool
}

const flowLoopPad = 26.0

func newFlowRenderPlan(ctx *RenderContext, variant *FlowVariant, tight bool) flowRenderPlan {
	plan := flowRenderPlan{size: 16.0, tight: tight, groupPad: 20.0}
	if tight {
		plan.groupPad = 12.0
	}
	if variant != nil {
		if sec := ctx.Config.Section(variant.DiagramType); sec != nil {
			plan.curveOpt, _ = getMapStr(sec, "curve")
			if v, ok := getMapFloat(sec, "wrappingWidth"); ok {
				plan.wrappingOpt = &v
			}
			if v, ok := getMapFloat(sec, "nodeSpacing"); ok {
				plan.nodeSpacingOpt = &v
			}
			if v, ok := getMapFloat(sec, "rankSpacing"); ok {
				plan.rankSpacingOpt = &v
			}
		}
	} else {
		if ctx.Config.Flowchart.Curve != nil {
			plan.curveOpt = *ctx.Config.Flowchart.Curve
		}
		plan.wrappingOpt = ctx.Config.Flowchart.WrappingWidth
		plan.nodeSpacingOpt = ctx.Config.Flowchart.NodeSpacing
		plan.rankSpacingOpt = ctx.Config.Flowchart.RankSpacing
	}
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		plan.size = *ctx.Options.FontSize
	}
	plan.edgeSize = math.Round(plan.size * 0.875)
	plan.wrapWidth = ClampPositiveOpt(plan.wrappingOpt, 200.0)
	if variant != nil && tight && plan.wrapWidth > 100.0 {
		plan.wrapWidth = 100.0
	}
	return plan
}

func buildFlowGraphNodes(db *FlowDb, variant *FlowVariant) []flowGraphNode {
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
			ID: sg.ID, Label: sg.Title, HasLabel: sg.Title != "", LabelType: sg.LabelType,
			Shape: "rect", IsGroup: true, ParentID: sg.ParentID,
			CSSStyles: sg.Styles, CSSCompiledStyles: compiled, CSSClasses: strings.Join(sg.Classes, " "), Dir: sg.Dir,
		})
	}
	for _, n := range db.Nodes {
		compiled := compileFlowClasses(n.Classes, db.ClassDefs)
		lbl := n.Text
		if !n.HasText && lbl == "" {
			lbl = n.ID
		}
		gnodes = append(gnodes, flowGraphNode{
			ID: n.ID, Label: lbl, HasLabel: true, LabelType: n.LabelType,
			Shape: n.ShapeType, IsGroup: false, ParentID: parentOf[n.ID],
			CSSStyles: n.Styles, CSSCompiledStyles: compiled, CSSClasses: strings.Join(n.Classes, " "), Dir: n.Dir,
			Link: n.Link, LinkTarget: n.LinkTarget, Tooltip: n.Tooltip, Icon: n.Icon, Pos: n.Pos,
			Img: n.Img, AssetWidth: n.AssetWidth, AssetHeight: n.AssetHeight, Constraint: n.Constraint,
		})
	}
	if variant != nil {
		variant.PrepareNodes(&gnodes)
	}
	return gnodes
}

func buildFlowGroupView(node flowGraphNode, style ResolvedStyle, markdown bool, fontSize, groupPad float64, plan flowRenderPlan, variant *FlowVariant, ctx *RenderContext) (flowNodeView, layout.CNode) {
	maxW := 4000.0
	if variant != nil && plan.tight {
		maxW = math.Max(80.0, TitleRoom(ctx.Options)/2.0)
	}
	label := LayoutLabel(node.Label, markdown, ctx.Measurer, fontSize, maxW, style.TextStyle(), ctx.Icons, ctx.Math)
	padTop := flowGroupPadConst()
	if label.Height > 0 {
		padTop = label.Height + 16.0
	}
	var dirPtr *layout.Dir
	if node.Dir != "" {
		d := layout.Direction(node.Dir)
		dirPtr = &d
	}
	c := GroupCNode(dirPtr, groupPad, padTop, groupPad, label.Width+2.0*groupPad-12.0)
	return flowNodeView{node: node, style: style, label: label, shape: ShapeRect, shapeName: "group"}, c
}

func flowGroupPadConst() float64 { return 20.0 }

func flowAssetLabelPos(node flowGraphNode, labelH, ah, h float64) (top, dy float64) {
	top = -ah / 2.0
	if labelH > 0 {
		if node.Pos == "t" {
			top = h/2.0 - ah
			dy = -ah / 2.0
		} else {
			top = -h / 2.0
			dy = ah / 2.0
		}
	}
	return top, dy
}

func buildFlowLeafView(node flowGraphNode, style ResolvedStyle, markdown bool, fontSize float64, plan flowRenderPlan, ctx *RenderContext) (flowNodeView, layout.CNode) {
	shapeName := CanonicalFlowShape(node.Shape)
	shape := ShapeKindFromCanonical(shapeName)
	text := ""
	if node.Img != "" || node.Icon != "" || ShapeHasLabel(shape) {
		text = node.Label
	}
	label := LayoutLabel(text, markdown, ctx.Measurer, fontSize, plan.wrapWidth, style.TextStyle(), ctx.Icons, ctx.Math)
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
		_, dy = flowAssetLabelPos(node, label.Height, ah, h)
		if label.Height > 0 {
			h += label.Height + 6.0
		}
	} else {
		sz := CalcShapeSize(shape, label.Width, label.Height)
		w, h, dy = sz.W, sz.H, sz.DY
	}
	return flowNodeView{node: node, style: style, label: label, shape: shape, shapeName: shapeName, w: w, h: h, dy: dy}, layout.NewCNode(w, h, -1)
}

func buildFlowNodesAndCNodes(gnodes []flowGraphNode, plan flowRenderPlan, variant *FlowVariant, rootDir layout.Dir, ctx *RenderContext) ([]flowNodeView, []layout.CNode, map[string]int) {
	index := make(map[string]int, len(gnodes))
	views := make([]flowNodeView, 0, len(gnodes))
	cnodes := make([]layout.CNode, 0, len(gnodes))
	for i, node := range gnodes {
		index[node.ID] = i
		style := ResolveCombinedStyle(node.CSSCompiledStyles, node.CSSStyles)
		fontSize := plan.size
		if style.FontSize != nil {
			fontSize = *style.FontSize
		}
		markdown := node.LabelType == FlowLabelMarkdown
		var view flowNodeView
		var c layout.CNode
		if node.IsGroup {
			view, c = buildFlowGroupView(node, style, markdown, fontSize, plan.groupPad, plan, variant, ctx)
		} else {
			view, c = buildFlowLeafView(node, style, markdown, fontSize, plan, ctx)
		}
		c.Seq = len(views)
		views = append(views, view)
		cnodes = append(cnodes, c)
	}
	for i, view := range views {
		if pid, ok := index[view.node.ParentID]; view.node.ParentID != "" && ok {
			cnodes[i].Parent = int32(pid)
		}
	}
	return views, cnodes, index
}

func buildFlowCEdges(db *FlowDb, index map[string]int, cnodes []layout.CNode, plan flowRenderPlan, rootDir layout.Dir, ctx *RenderContext) (cedges []layout.CEdge, edgeLabels []Label, drawn []*FlowEdge) {
	for ei, edge := range db.Edges {
		src, ok1 := index[edge.Start]
		dst, ok2 := index[edge.End]
		if !ok1 || !ok2 {
			continue
		}
		label := LayoutLabel(edge.Text, edge.LabelType == FlowLabelMarkdown, ctx.Measurer, plan.edgeSize, plan.wrapWidth, TextStyleNone, ctx.Icons, ctx.Math)
		if src == dst {
			ExpandSelfLoop(&cnodes[src], FlowsSideways(cnodes, src, rootDir), flowLoopPad, &label)
		}
		lw, lh := 0.0, 0.0
		if label.Width > 0 {
			lw = label.Width + 12.0
		}
		if label.Height > 0 {
			lh = label.Height + 4.0
		}
		minlen := max(edge.MinLen, 1)
		edgeCopy := *edge
		if ls, ok := db.LinkStyles[ei]; ok {
			edgeCopy.Style = append(append([]string{}, db.DefaultLinkStyle...), ls...)
		} else if len(db.DefaultLinkStyle) > 0 {
			edgeCopy.Style = append([]string{}, db.DefaultLinkStyle...)
		}
		if edgeCopy.Curve == "" {
			edgeCopy.Curve = plan.curveOpt
		}
		drawn = append(drawn, &edgeCopy)
		edgeLabels = append(edgeLabels, label)
		cedges = append(cedges, layout.NewCEdge(src, dst, minlen, lw, lh))
	}
	return cedges, edgeLabels, drawn
}

func drawFlowClustersAndNodes(views []flowNodeView, cnodes []layout.CNode, crossings Crossings, plan flowRenderPlan, variant *FlowVariant, rootDir layout.Dir, ctx *RenderContext) (string, string, string, []Fill, []LinkInfo) {
	var clusters, struckTitles, nodesOut strings.Builder
	var fills []Fill
	var links []LinkInfo
	shapeAttrs := ctx.Theme.ShapeAttrs()
	lineAttrs := ctx.Theme.LineAttrs()

	for i := range views {
		view := &views[i]
		c := &cnodes[i]
		node := &view.node
		classes := StripDefaultClasses(node.CSSClasses)
		id := EscText(node.ID)

		if c.IsGroup {
			customDone := false
			if c.Parent < 0 && variant != nil {
				if custom, ok := variant.DrawGroup(c, &view.label, view.style, classes, id, rootDir, ctx.Theme, ctx.Icons); ok {
					if Paints(view.style.Shape) {
						if bounds, ok := variant.FilledBox(c, rootDir); ok {
							fills = append(fills, Fill{Bounds: bounds, Shape: view.style.Shape})
						}
					}
					clusters.WriteString(custom)
					customDone = true
				}
			}
			if customDone {
				continue
			}
			PushClusterFill(&fills, c, view.style.Shape)
			titleX := ClusterTitleX(c, view.label.Width, crossings, plan.groupPad)
			titleY := c.Y - c.H/2.0 + 8.0 + view.label.Height/2.0
			struck := TitleCrossed(c, view.label.Width, titleX, crossings)
			var titleFill string
			if struck {
				titleFill = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
			} else {
				titleFill = InkFill(view.style.Shape, view.style.Text, ctx.Theme, ctx.Theme.Muted())
			}
			titleAttrs := fmt.Sprintf(` class="pele-cluster-label"%s%s`, titleFill, view.style.Text)
			if struck {
				struckTitles.WriteString(StruckTitle(&view.label, titleX, titleY, titleAttrs, id, cnodes, i, ctx.Theme, ctx.Icons))
			}
			fillOp := ` fill-opacity="0.5"`
			if SetsFill(view.style.Shape) {
				fillOp = ""
			}
			labelPart := ""
			if !struck {
				labelPart = LabelSVG(&view.label, titleX, titleY, titleAttrs, ctx.Theme, ctx.Icons)
			}
			fmt.Fprintf(&clusters, `<g class="pele-cluster%s" data-id="%s"><rect %s fill="%s"%s stroke="%s"%s/>%s</g>`,
				classes, id, RectBox(c.X-c.W/2.0, c.Y-c.H/2.0, c.W, c.H),
				ctx.Theme.SurfaceAlt(), fillOp, ctx.Theme.Border(), ctx.Theme.Rounded(view.style.Shape), labelPart)
			continue
		}

		inner, inkStr := flowNodeInnerSVG(view, shapeAttrs, lineAttrs, ctx)
		text := LabelSVG(&view.label, 0, view.dy, fmt.Sprintf(` class="pele-label"%s%s`, inkStr, view.style.Text), ctx.Theme, ctx.Icons)
		body := WrapNodeInteractive(inner, text, NodeInteraction{
			ID: node.ID, Label: node.Label, Classes: classes, Tooltip: node.Tooltip, Link: node.Link, LinkTarget: node.LinkTarget,
		}, &links, ctx.Options)
		fmt.Fprintf(&nodesOut, `<g class="pele-node pele-shape-%s%s" data-id="%s" %s>%s</g>`,
			view.shapeName, classes, id, TranslateAttr(c.X, c.Y), body)
	}
	return clusters.String(), struckTitles.String(), nodesOut.String(), fills, links
}

func flowNodeInnerSVG(view *flowNodeView, shapeAttrs, lineAttrs string, ctx *RenderContext) (inner, inkStr string) {
	node := view.node
	if node.Img != "" {
		aw := flowAssetSize(node.AssetWidth, 80.0)
		ah := flowAssetSize(node.AssetHeight, 80.0)
		top, _ := flowAssetLabelPos(node, view.label.Height, ah, view.h)
		if srcURL, ok := ImageURL(SafeURL(node.Img), ctx.Options); ok {
			par := "none"
			if node.Constraint == "on" {
				par = "xMidYMid meet"
			}
			return fmt.Sprintf(`<image href="%s" %s preserveAspectRatio="%s"/>`, Esc(srcURL), RectBox(-aw/2.0, top, aw, ah), par), ""
		}
		return "", ""
	}
	if node.Icon != "" {
		boxSz := flowAssetSize(node.AssetHeight, 48.0)
		top, _ := flowAssetLabelPos(node, view.label.Height, boxSz, view.h)
		var frame string
		switch node.Shape {
		case "icon":
			frame = ""
		case "iconCircle":
			frame = fmt.Sprintf(`<circle cy="%s" r="%s"%s%s/>`, Num(top+boxSz/2.0), Num(boxSz/2.0), shapeAttrs, view.style.Shape)
		default:
			rx := "0"
			if node.Shape == "iconRounded" {
				rx = "8"
			}
			frame = fmt.Sprintf(`<rect %s rx="%s"%s%s/>`, RectBox(-boxSz/2.0, top, boxSz, boxSz), rx, shapeAttrs, view.style.Shape)
		}
		glyph := boxSz * 0.6
		return frame + IconSVG(node.Icon, -glyph/2.0, top+(boxSz-glyph)/2.0, glyph, ctx.Icons), ""
	}
	if ShapeFilled(view.shape) {
		inkStr = InkFill(view.style.Shape, view.style.Text, ctx.Theme, "")
	}
	return DrawShape(view.shape, view.w, view.h, shapeAttrs+view.style.Shape, lineAttrs+view.style.Line, ctx.Theme), inkStr
}

func flowEdgePathAttrs(thickness string) string {
	switch thickness {
	case "thick":
		return ` stroke-width="2.5"`
	case "dotted":
		return ` stroke-dasharray="3 4"`
	}
	return ""
}

func drawFlowEdgesAndLabels(cnodes []layout.CNode, cedges []layout.CEdge, drawn []*FlowEdge, edgeLabels []Label, views []flowNodeView, fills []Fill, rootDir layout.Dir, ctx *RenderContext) (string, string, string) {
	var reach SideReach
	for i := range cedges {
		ce := &cedges[i]
		if ce.Src == ce.Dst || drawn[i].Thickness == "invisible" || len(ce.Route) < 6 {
			continue
		}
		reach.Add(ce.Src, EndSide(ce.Route, 0, &cnodes[ce.Src]), drawn[i].ArrowStart)
		reach.Add(ce.Dst, EndSide(ce.Route, len(ce.Route)-3, &cnodes[ce.Dst]), drawn[i].ArrowEnd)
	}

	var casings, edgesOut, labelsOut strings.Builder
	loopSeen := make(map[int]int)
	for i := range cedges {
		ce := &cedges[i]
		edge := drawn[i]
		label := &edgeLabels[i]
		style := ResolveEdgeStyle(nil, edge.Style)
		lineStyle, strokeOpt, textStyle := "", "", ""
		if style != nil {
			lineStyle, strokeOpt, textStyle = style.Line, style.Stroke, style.Text
		}
		if edge.Thickness != "invisible" {
			startType, endType := edge.ArrowStart, edge.ArrowEnd
			var path EdgePath
			if ce.Src == ce.Dst {
				view := &views[ce.Src]
				k := loopSeen[ce.Src]
				loopSeen[ce.Src] = k + 1
				path = LoopPath(cnodes[ce.Src].X, cnodes[ce.Src].Y, view.w, view.h, k,
					FlowsSideways(cnodes, ce.Src, rootDir), flowLoopPad, MarkerTrim(endType),
					ce.LabelW, ce.LabelH, &ce.LabelX, &ce.LabelY)
			} else if len(ce.Route) >= 6 {
				route := slices.Clone(ce.Route)
				leaves := reach.Of(ce.Src, EndSide(route, 0, &cnodes[ce.Src]))
				arrives := reach.Of(ce.Dst, EndSide(route, len(route)-3, &cnodes[ce.Dst]))
				InsetRoute(route, 0, views[ce.Src].shape, views[ce.Src].w, views[ce.Src].h, &cnodes[ce.Src])
				InsetRoute(route, len(route)-3, views[ce.Dst].shape, views[ce.Dst].w, views[ce.Dst].h, &cnodes[ce.Dst])
				path = RoutePath(route, edge.Curve, MarkerTrim(startType), MarkerTrim(endType), &leaves, &arrives)
			}
			if path.D != "" {
				color, strokeOverride := ResolveEdgePaint(&path, []float64{path.SX, path.SY, path.EX, path.EY}, fills, lineStyle, strokeOpt, startType, endType, edge.Thickness == "thick", ctx.Theme, &casings)
				classes := FilterFlowEdgeClasses(strings.Join(edge.Classes, " "))
				bg := ctx.Theme.Bg()
				fmt.Fprintf(&edgesOut, `<g class="pele-edge%s" data-id="%s"%s%s><path d="%s"%s/>%s%s</g>`,
					classes, EscText(edge.ID), strokeOverride, lineStyle, path.D, flowEdgePathAttrs(edge.Thickness),
					Marker(startType, path.SX, path.SY, path.SDX, path.SDY, color, bg),
					Marker(endType, path.EX, path.EY, path.EDX, path.EDY, color, bg))
			}
		}
		if label.Width > 0 {
			labelsOut.WriteString(EdgeLabelSVG(edge.ID, label, ce.LabelX, ce.LabelY, textStyle, ctx.Theme, ctx.Icons))
		}
	}
	return casings.String(), edgesOut.String(), labelsOut.String()
}

func drawFlowchart(db *FlowDb, ctx *RenderContext, variant *FlowVariant, turned, tight bool) Rendered {
	plan := newFlowRenderPlan(ctx, variant, tight)
	gnodes := buildFlowGraphNodes(db, variant)

	rootDir := layout.Direction(db.Direction)
	if turned {
		rootDir = layout.DirTB
	}
	views, cnodes, index := buildFlowNodesAndCNodes(gnodes, plan, variant, rootDir, ctx)
	var edgeEnds [][2]int
	for _, e := range db.Edges {
		s, ok1 := index[e.Start]
		d, ok2 := index[e.End]
		if ok1 && ok2 {
			edgeEnds = append(edgeEnds, [2]int{s, d})
		}
	}
	layout.InheritCrossedDirections(cnodes, edgeEnds)
	for i, view := range views {
		if view.node.IsGroup {
			cnodes[i].Span = math.Inf(1)
		} else if view.node.Img == "" && view.node.Icon == "" {
			cnodes[i].Span = ShapeSpan(view.shape, view.w, view.h, FlowsSideways(cnodes, i, rootDir))
		}
	}

	cedges, edgeLabels, drawn := buildFlowCEdges(db, index, cnodes, plan, rootDir, ctx)
	tightNodeFactor, tightRankFactor := 1.0, 1.0
	if tight {
		tightNodeFactor, tightRankFactor = 0.5, 0.75
	}
	layoutOpts := layout.LayeredOptions{
		NodeSep:  ClampPositiveOpt(plan.nodeSpacingOpt, 40.0) * tightNodeFactor,
		EdgeSep:  16.0,
		RankSep:  ClampPositiveOpt(plan.rankSpacingOpt, 48.0) * tightRankFactor,
		PortSep:  20.0,
		Tracks:   strings.HasPrefix(plan.curveOpt, "step"),
		Straight: plan.curveOpt == "linear",
		HeadRoom: MarkerTrim("arrow_point"),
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
		maxTitleW = TitleRoom(ctx.Options)
	}
	framed := FrameCompoundLayout(cnodes, cedges, res, db.Title, plan.size, maxTitleW, ctx)
	crossings := CollectCrossings(cnodes, cedges)
	clusters, struckTitles, nodesOut, fills, links := drawFlowClustersAndNodes(views, cnodes, crossings, plan, variant, rootDir, ctx)
	casings, edgesOut, labelsOut := drawFlowEdgesAndLabels(cnodes, cedges, drawn, edgeLabels, views, fills, rootDir, ctx)

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))
	PushGroup(&content, "pele-clusters", clusters)
	AppendEdgeLayers(&content, casings, edgesOut, struckTitles, labelsOut, &plan.edgeSize, ctx.Theme)
	fmt.Fprintf(&content, `<g class="pele-nodes">%s</g>`, nodesOut)

	kind := "flowchart"
	if variant != nil {
		kind = variant.DiagramType
	}
	return ctx.Finish(kind, framed.Width, framed.Height, plan.size, Accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, content.String(), links)
}

func compileFlowClasses(classes []string, defs map[string]*FlowClassDef) []string {
	var out []string
	for _, cls := range classes {
		if cd, ok := defs[cls]; ok {
			out = append(out, cd.Styles...)
			out = append(out, cd.TextStyles...)
		}
	}
	return out
}
