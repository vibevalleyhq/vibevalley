package whiteboard

import (
	"math"
	"strings"

	"vibevalley.dev/vibevalley/kit/canvas"
)

// ImportJSONCanvas converts a JSON Canvas 1.0 document into a BoardDoc with auto-parented group children.
func ImportJSONCanvas(c *canvas.Canvas, title string) BoardDoc {
	doc := NewBoardDoc(title)
	var zIdx int32 = 1

	for i := range c.Nodes {
		node := &c.Nodes[i]
		var el ElementRecord
		switch node.Type {
		case canvas.NodeTypeGroup:
			g := node.Group
			if g == nil {
				continue
			}
			lbl := ""
			if g.Label != nil {
				lbl = *g.Label
			}
			fill := FillSide
			if g.Color != nil {
				fill = mapCanvasColor(*g.Color)
			}
			el = NewElementRecord(ElementID(g.ID), &ContainerElement{
				X:         float64(g.X),
				Y:         float64(g.Y),
				W:         float64(g.Width),
				H:         float64(g.Height),
				Title:     lbl,
				Fill:      fill,
				Collapsed: false,
			})
		case canvas.NodeTypeText:
			t := node.Text
			if t == nil {
				continue
			}
			lines := strings.Split(t.Text, "\n")
			first := ""
			body := ""
			if len(lines) > 0 {
				first = lines[0]
				if len(lines) > 1 {
					body = strings.Join(lines[1:], "\n")
				}
			}
			fill := FillSun
			if t.Color != nil {
				fill = mapCanvasColor(*t.Color)
			}
			el = NewElementRecord(ElementID(t.ID), &ShapeElement{
				X:           float64(t.X),
				Y:           float64(t.Y),
				W:           float64(t.Width),
				H:           float64(t.Height),
				Shape:       ShapeCard,
				Title:       first,
				Body:        body,
				Fill:        fill,
				StrokeStyle: StrokeSolid,
				Align:       TextAlignCenter,
			})
		case canvas.NodeTypeFile:
			f := node.File
			if f == nil {
				continue
			}
			body := ""
			if f.Subpath != nil {
				body = *f.Subpath
			}
			fill := FillWater
			if f.Color != nil {
				fill = mapCanvasColor(*f.Color)
			}
			el = NewElementRecord(ElementID(f.ID), &ShapeElement{
				X:           float64(f.X),
				Y:           float64(f.Y),
				W:           float64(f.Width),
				H:           float64(f.Height),
				Shape:       ShapeCard,
				Title:       f.File,
				Body:        body,
				Fill:        fill,
				StrokeStyle: StrokeSolid,
				Sticker:     strPtr("chart-board"),
				Badge:       strPtr("FILE"),
				Align:       TextAlignCenter,
			})
		case canvas.NodeTypeLink:
			l := node.Link
			if l == nil {
				continue
			}
			fill := FillLavender
			if l.Color != nil {
				fill = mapCanvasColor(*l.Color)
			}
			el = NewElementRecord(ElementID(l.ID), &ShapeElement{
				X:           float64(l.X),
				Y:           float64(l.Y),
				W:           float64(l.Width),
				H:           float64(l.Height),
				Shape:       ShapeCard,
				Title:       l.URL,
				Fill:        fill,
				StrokeStyle: StrokeSolid,
				Badge:       strPtr("LINK"),
				Align:       TextAlignCenter,
			})
		default:
			continue
		}
		el.Z = zIdx
		zIdx++
		doc.Elements = append(doc.Elements, el)
	}

	for i := range c.Edges {
		edge := &c.Edges[i]
		var fromSide, toSide *AnchorSide
		if edge.FromSide != nil {
			s := mapCanvasSide(*edge.FromSide)
			fromSide = &s
		}
		if edge.ToSide != nil {
			s := mapCanvasSide(*edge.ToSide)
			toSide = &s
		}
		var stroke *string
		if edge.Color != nil {
			if edge.Color.IsPreset {
				switch edge.Color.Preset {
				case canvas.PresetRed:
					stroke = strPtr("#a83a2c")
				case canvas.PresetOrange:
					stroke = strPtr("#c96e52")
				case canvas.PresetYellow:
					stroke = strPtr("#c77c1e")
				case canvas.PresetGreen:
					stroke = strPtr("#4d7a2a")
				case canvas.PresetCyan:
					stroke = strPtr("#2f6fa8")
				case canvas.PresetPurple:
					stroke = strPtr("#7c5cdb")
				}
			} else if edge.Color.Hex != "" {
				stroke = strPtr(edge.Color.Hex)
			}
		}
		el := NewElementRecord(ElementID(edge.ID), &ArrowElement{
			From:        BoundEndpoint(ElementID(edge.FromNode), fromSide),
			To:          BoundEndpoint(ElementID(edge.ToNode), toSide),
			Curve:       ArrowSmooth,
			Style:       StrokeSolid,
			StartHead:   mapCanvasEnd(edge.FromEnd, ArrowHeadNone),
			EndHead:     mapCanvasEnd(edge.ToEnd, ArrowHeadArrow),
			Stroke:      stroke,
			StrokeWidth: 1.75,
			Label:       cloneStrPtr(edge.Label),
		})
		el.Z = zIdx
		zIdx++
		doc.Elements = append(doc.Elements, el)
	}

	lookup := doc.RectLookup()
	type contBox struct {
		id   ElementID
		rect Rect2
	}
	var containers []contBox
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if el.IsContainer() {
			if r, ok := lookup[el.ID]; ok {
				containers = append(containers, contBox{id: el.ID, rect: r})
			}
		}
	}
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if el.IsContainer() || el.IsArrow() {
			continue
		}
		if r, ok := lookup[el.ID]; ok {
			center := r.Center()
			for j := len(containers) - 1; j >= 0; j-- {
				if containers[j].rect.ContainsPoint(center) {
					cid := containers[j].id
					el.ParentID = &cid
					break
				}
			}
		}
	}

	return doc
}

// ExportJSONCanvas exports doc to a pretty-printed JSON Canvas 1.0 string.
func ExportJSONCanvas(doc *BoardDoc) (string, error) {
	c := canvas.NewCanvas()
	validNodes := make(map[ElementID]struct{}, len(doc.Elements))

	for i := range doc.Elements {
		el := &doc.Elements[i]
		switch k := el.Kind.(type) {
		case *ContainerElement:
			bounds := canvas.NewNodeBounds(
				int64(math.Round(k.X)),
				int64(math.Round(k.Y)),
				int64(math.Round(math.Max(k.W, 40.0))),
				int64(math.Round(math.Max(k.H, 40.0))),
			)
			var lbl *string
			if k.Title != "" {
				lbl = strPtr(k.Title)
			}
			node := canvas.NewGroupNode(canvas.NodeID(el.ID), bounds, lbl)
			if col, ok := wbFillToCanvas(k.Fill); ok {
				node = node.WithColor(col)
			}
			validNodes[el.ID] = struct{}{}
			c.Nodes = append(c.Nodes, node)
		case *ShapeElement:
			bounds := canvas.NewNodeBounds(
				int64(math.Round(k.X)),
				int64(math.Round(k.Y)),
				int64(math.Round(math.Max(k.W, 40.0))),
				int64(math.Round(math.Max(k.H, 40.0))),
			)
			hasTitle := strings.TrimSpace(k.Title) != ""
			hasBody := strings.TrimSpace(k.Body) != ""
			var text string
			switch {
			case hasTitle && hasBody:
				text = k.Title + "\n" + k.Body
			case hasTitle:
				text = k.Title
			case hasBody:
				text = k.Body
			}
			node := canvas.NewTextNode(canvas.NodeID(el.ID), bounds, text)
			if col, ok := wbFillToCanvas(k.Fill); ok {
				node = node.WithColor(col)
			}
			validNodes[el.ID] = struct{}{}
			c.Nodes = append(c.Nodes, node)
		case *TextElement:
			bounds := canvas.NewNodeBounds(
				int64(math.Round(k.X)),
				int64(math.Round(k.Y)),
				int64(math.Round(math.Max(k.W, 40.0))),
				int64(math.Round(math.Max(k.H, 32.0))),
			)
			node := canvas.NewTextNode(canvas.NodeID(el.ID), bounds, k.Label)
			if k.Fill != nil {
				if col, ok := wbFillToCanvas(*k.Fill); ok {
					node = node.WithColor(col)
				}
			}
			validNodes[el.ID] = struct{}{}
			c.Nodes = append(c.Nodes, node)
		case *TableElement:
			bounds := canvas.NewNodeBounds(
				int64(math.Round(k.X)),
				int64(math.Round(k.Y)),
				int64(math.Round(math.Max(k.W, 80.0))),
				int64(math.Round(math.Max(k.H, 60.0))),
			)
			var md strings.Builder
			md.WriteString(strings.Join(k.Headers, " | "))
			for _, row := range k.Rows {
				md.WriteByte('\n')
				md.WriteString(strings.Join(row, " | "))
			}
			node := canvas.NewTextNode(canvas.NodeID(el.ID), bounds, md.String())
			if col, ok := wbFillToCanvas(k.Fill); ok {
				node = node.WithColor(col)
			}
			validNodes[el.ID] = struct{}{}
			c.Nodes = append(c.Nodes, node)
		case *ClaimElement:
			bounds := canvas.NewNodeBounds(
				int64(math.Round(k.X)),
				int64(math.Round(k.Y)),
				int64(math.Round(math.Max(k.W, 40.0))),
				int64(math.Round(math.Max(k.H, 40.0))),
			)
			validNodes[el.ID] = struct{}{}
			node := canvas.NewTextNode(canvas.NodeID(el.ID), bounds, k.Label).
				WithColor(canvas.PresetCanvasColor(canvas.PresetRed))
			c.Nodes = append(c.Nodes, node)
		}
	}

	for i := range doc.Elements {
		el := &doc.Elements[i]
		arr, ok := el.Kind.(*ArrowElement)
		if !ok || !arr.From.Bound || !arr.To.Bound {
			continue
		}
		if _, hasFrom := validNodes[arr.From.ID]; !hasFrom {
			continue
		}
		if _, hasTo := validNodes[arr.To.ID]; !hasTo {
			continue
		}
		var fSide, tSide *canvas.Side
		if arr.From.Side != nil {
			s := mapAnchorSideToCanvas(*arr.From.Side)
			fSide = &s
		}
		if arr.To.Side != nil {
			s := mapAnchorSideToCanvas(*arr.To.Side)
			tSide = &s
		}
		fEnd := mapHeadToCanvas(arr.StartHead)
		tEnd := mapHeadToCanvas(arr.EndHead)
		edge := canvas.NewEdge(canvas.EdgeID(el.ID), canvas.NodeID(arr.From.ID), canvas.NodeID(arr.To.ID)).
			WithSides(fSide, tSide).
			WithEnds(&fEnd, &tEnd)
		if arr.Label != nil {
			edge = edge.WithLabel(*arr.Label)
		}
		c.Edges = append(c.Edges, edge)
	}

	return c.ToJSONPretty()
}

func mapCanvasColor(c canvas.CanvasColor) WbFill {
	if c.IsPreset {
		switch c.Preset {
		case canvas.PresetRed:
			return FillBerry
		case canvas.PresetOrange:
			return FillPeach
		case canvas.PresetYellow:
			return FillSun
		case canvas.PresetGreen:
			return FillLeaf
		case canvas.PresetCyan:
			return FillWater
		case canvas.PresetPurple:
			return FillLavender
		default:
			return FillDefault
		}
	}
	return WbFill(c.Hex)
}

func wbFillToCanvas(fill WbFill) (canvas.CanvasColor, bool) {
	switch fill {
	case FillBerry:
		return canvas.PresetCanvasColor(canvas.PresetRed), true
	case FillPeach:
		return canvas.PresetCanvasColor(canvas.PresetOrange), true
	case FillSun:
		return canvas.PresetCanvasColor(canvas.PresetYellow), true
	case FillLeaf:
		return canvas.PresetCanvasColor(canvas.PresetGreen), true
	case FillWater:
		return canvas.PresetCanvasColor(canvas.PresetCyan), true
	case FillLavender:
		return canvas.PresetCanvasColor(canvas.PresetPurple), true
	case "", FillDefault, FillSide:
		return canvas.CanvasColor{}, false
	default:
		c, err := canvas.HexCanvasColor(string(fill))
		if err != nil {
			return canvas.CanvasColor{}, false
		}
		return c, true
	}
}

func mapCanvasSide(s canvas.Side) AnchorSide {
	switch s {
	case canvas.SideTop:
		return AnchorN
	case canvas.SideRight:
		return AnchorE
	case canvas.SideBottom:
		return AnchorS
	case canvas.SideLeft:
		return AnchorW
	default:
		return AnchorE
	}
}

func mapAnchorSideToCanvas(side AnchorSide) canvas.Side {
	switch side {
	case AnchorN:
		return canvas.SideTop
	case AnchorE:
		return canvas.SideRight
	case AnchorS:
		return canvas.SideBottom
	case AnchorW:
		return canvas.SideLeft
	default:
		return canvas.SideRight
	}
}

func mapCanvasEnd(end *canvas.End, defaultHead ArrowHead) ArrowHead {
	if end == nil {
		return defaultHead
	}
	switch *end {
	case canvas.EndNone:
		return ArrowHeadNone
	case canvas.EndArrow:
		return ArrowHeadArrow
	default:
		return defaultHead
	}
}

func mapHeadToCanvas(h ArrowHead) canvas.End {
	if h == ArrowHeadNone {
		return canvas.EndNone
	}
	return canvas.EndArrow
}
