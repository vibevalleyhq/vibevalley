package canvas

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
)

// ImportJSONCanvas converts a JSON Canvas 1.0 document into a BoardDoc with auto-parented group children.
func importJSONCanvas(c *intCanvas, title string) BoardDoc {
	doc := NewBoardDoc(title)
	var zIdx int32 = 1

	for i := range c.Nodes {
		node := &c.Nodes[i]
		var el ElementRecord
		switch node.Type {
		case nodeTypeGroup:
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
		case nodeTypeText:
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
		case nodeTypeFile:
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
				Sticker:     new("chart-board"),
				Badge:       new("FILE"),
				Align:       TextAlignCenter,
			})
		case nodeTypeLink:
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
				Badge:       new("LINK"),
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
				case presetRed:
					stroke = new("#a83a2c")
				case presetOrange:
					stroke = new("#c96e52")
				case presetYellow:
					stroke = new("#c77c1e")
				case presetGreen:
					stroke = new("#4d7a2a")
				case presetCyan:
					stroke = new("#2f6fa8")
				case presetPurple:
					stroke = new("#7c5cdb")
				}
			} else if edge.Color.Hex != "" {
				stroke = new(edge.Color.Hex)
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
			for _, container := range slices.Backward(containers) {
				if container.rect.ContainsPoint(center) {
					cid := container.id
					el.ParentID = &cid
					break
				}
			}
		}
	}

	return doc
}

// ExportJSONCanvas exports doc to a pretty-printed JSON Canvas 1.0 string.
func exportJSONCanvas(doc *BoardDoc) (string, error) {
	c := newCanvas()
	validNodes := make(map[ElementID]struct{}, len(doc.Elements))

	for i := range doc.Elements {
		el := &doc.Elements[i]
		switch k := el.Kind.(type) {
		case *ContainerElement:
			bounds := newNodeBounds(
				int64(math.Round(k.X)),
				int64(math.Round(k.Y)),
				int64(math.Round(math.Max(k.W, 40.0))),
				int64(math.Round(math.Max(k.H, 40.0))),
			)
			var lbl *string
			if k.Title != "" {
				lbl = new(k.Title)
			}
			node := newGroupNode(intNodeID(el.ID), bounds, lbl)
			if col, ok := wbFillToCanvas(k.Fill); ok {
				node = node.WithColor(col)
			}
			validNodes[el.ID] = struct{}{}
			c.Nodes = append(c.Nodes, node)
		case *ShapeElement:
			bounds := newNodeBounds(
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
			node := newTextNode(intNodeID(el.ID), bounds, text)
			if col, ok := wbFillToCanvas(k.Fill); ok {
				node = node.WithColor(col)
			}
			validNodes[el.ID] = struct{}{}
			c.Nodes = append(c.Nodes, node)
		case *TextElement:
			bounds := newNodeBounds(
				int64(math.Round(k.X)),
				int64(math.Round(k.Y)),
				int64(math.Round(math.Max(k.W, 40.0))),
				int64(math.Round(math.Max(k.H, 32.0))),
			)
			node := newTextNode(intNodeID(el.ID), bounds, k.Label)
			if k.Fill != nil {
				if col, ok := wbFillToCanvas(*k.Fill); ok {
					node = node.WithColor(col)
				}
			}
			validNodes[el.ID] = struct{}{}
			c.Nodes = append(c.Nodes, node)
		case *TableElement:
			bounds := newNodeBounds(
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
			node := newTextNode(intNodeID(el.ID), bounds, md.String())
			if col, ok := wbFillToCanvas(k.Fill); ok {
				node = node.WithColor(col)
			}
			validNodes[el.ID] = struct{}{}
			c.Nodes = append(c.Nodes, node)
		case *ClaimElement:
			bounds := newNodeBounds(
				int64(math.Round(k.X)),
				int64(math.Round(k.Y)),
				int64(math.Round(math.Max(k.W, 40.0))),
				int64(math.Round(math.Max(k.H, 40.0))),
			)
			validNodes[el.ID] = struct{}{}
			node := newTextNode(intNodeID(el.ID), bounds, k.Label).
				WithColor(presetCanvasColor(presetRed))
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
		var fSide, tSide *intSide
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
		edge := newEdge(edgeID(el.ID), intNodeID(arr.From.ID), intNodeID(arr.To.ID)).
			WithSides(fSide, tSide).
			WithEnds(&fEnd, &tEnd)
		if arr.Label != nil {
			edge = edge.WithLabel(*arr.Label)
		}
		c.Edges = append(c.Edges, edge)
	}

	return c.ToJSONPretty()
}

func mapCanvasColor(c canvasColor) WbFill {
	if c.IsPreset {
		switch c.Preset {
		case presetRed:
			return FillBerry
		case presetOrange:
			return FillPeach
		case presetYellow:
			return FillSun
		case presetGreen:
			return FillLeaf
		case presetCyan:
			return FillWater
		case presetPurple:
			return FillLavender
		default:
			return FillDefault
		}
	}
	return WbFill(c.Hex)
}

func wbFillToCanvas(fill WbFill) (canvasColor, bool) {
	switch fill {
	case FillBerry:
		return presetCanvasColor(presetRed), true
	case FillPeach:
		return presetCanvasColor(presetOrange), true
	case FillSun:
		return presetCanvasColor(presetYellow), true
	case FillLeaf:
		return presetCanvasColor(presetGreen), true
	case FillWater:
		return presetCanvasColor(presetCyan), true
	case FillLavender:
		return presetCanvasColor(presetPurple), true
	case "", FillDefault, FillSide:
		return canvasColor{}, false
	default:
		c, err := hexCanvasColor(string(fill))
		if err != nil {
			return canvasColor{}, false
		}
		return c, true
	}
}

func mapCanvasSide(s intSide) AnchorSide {
	switch s {
	case sideTop:
		return AnchorN
	case sideRight:
		return AnchorE
	case sideBottom:
		return AnchorS
	case sideLeft:
		return AnchorW
	default:
		return AnchorE
	}
}

func mapAnchorSideToCanvas(side AnchorSide) intSide {
	switch side {
	case AnchorN:
		return sideTop
	case AnchorE:
		return sideRight
	case AnchorS:
		return sideBottom
	case AnchorW:
		return sideLeft
	default:
		return sideRight
	}
}

func mapCanvasEnd(end *intEnd, defaultHead ArrowHead) ArrowHead {
	if end == nil {
		return defaultHead
	}
	switch *end {
	case endNone:
		return ArrowHeadNone
	case endArrow:
		return ArrowHeadArrow
	default:
		return defaultHead
	}
}

func mapHeadToCanvas(h ArrowHead) intEnd {
	if h == ArrowHeadNone {
		return endNone
	}
	return endArrow
}

// ParseAnyBoardJSON parses either a JSON Canvas 1.0 document ({"nodes":[...],"edges":[...]})
// or a native VibeValley BoardDoc ({"version":1,"elements":{...}}) into a unified BoardDoc.
func parseAnyBoardJSONImpl(raw []byte) (BoardDoc, error) {
	var probe struct {
		Nodes    json.RawMessage `json:"nodes"`
		Edges    json.RawMessage `json:"edges"`
		Elements json.RawMessage `json:"elements"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return BoardDoc{}, err
	}
	if len(probe.Elements) == 0 && (len(probe.Nodes) > 0 || len(probe.Edges) > 0) {
		cv, err := parseCanvas(raw)
		if err != nil {
			return BoardDoc{}, err
		}
		return importJSONCanvas(cv, ""), nil
	}
	return ParseBoardJSON(string(raw))
}
