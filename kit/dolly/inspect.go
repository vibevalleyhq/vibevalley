package dolly

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// InspectedBounds represents a node's evaluated world-space bounding box.
type InspectedBounds struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Contains reports whether canvas point (px, py) lies inside b.
func (b InspectedBounds) Contains(px, py float64) bool {
	return px >= b.X && px <= b.X+b.W && py >= b.Y && py <= b.Y+b.H
}

// InspectedProp describes one evaluated property on an inspected scene node.
type InspectedProp struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Source   string `json:"source"` // "set" | "timeline" | "default"
	Animated bool   `json:"animated"`
}

// InspectedNode is a flattened inspector record with world bounds, hierarchy depth, and evaluated props.
type InspectedNode struct {
	Index    int             `json:"index"`
	ID       string          `json:"id,omitempty"`
	ParentID string          `json:"parentId,omitempty"`
	Depth    int             `json:"depth"`
	Kind     string          `json:"kind"`
	Bounds   InspectedBounds `json:"bounds"`
	Opacity  float64         `json:"opacity"`
	Props    []InspectedProp `json:"props"`
}

// InspectScene evaluates spec at tSecs and returns the full inspector node tree with world bounds.
func InspectScene(spec *DollySceneSpec, tSecs float64, allProps bool) []InspectedNode {
	if spec == nil {
		return nil
	}
	t := UseTime(tSecs)
	w := defaultWidth
	if spec.Width != nil && *spec.Width > 0 {
		w = *spec.Width
	}
	h := defaultHeight
	if spec.Height != nil && *spec.Height > 0 {
		h = *spec.Height
	}
	var out []InspectedNode
	inspectWalk(&spec.Root, spec.Tracks, t, "", 0, w, h, 0, 0, nil, allProps, &out)
	return out
}

func inspectWalk(
	node *DollyNode,
	tracks []DollyTrack,
	t float64,
	parentID string,
	depth int,
	availW, availH, originX, originY float64,
	sizeOverride *[2]float64,
	allProps bool,
	out *[]InspectedNode,
) {
	mw, mh := MeasureNode(node, tracks, t)
	if sizeOverride != nil {
		mw, mh = sizeOverride[0], sizeOverride[1]
	}
	tx := originX + resolveProp(tracks, node.ID, "x", node.X, t, 0)
	ty := originY + resolveProp(tracks, node.ID, "y", node.Y, t, 0)
	op := max(0.0, min(1.0, resolveProp(tracks, node.ID, "opacity", node.Opacity, t, 1.0)))

	bounds := InspectedBounds{X: tx, Y: ty, W: mw, H: mh}
	if node.Kind == "circle" {
		radAnim := node.Radius
		if radAnim == nil {
			radAnim = node.R
		}
		r := max(0.0, resolveProp(tracks, node.ID, "radius", radAnim, t, 24))
		cx := tx + resolveProp(tracks, node.ID, "cx", node.CX, t, r)
		cy := ty + resolveProp(tracks, node.ID, "cy", node.CY, t, r)
		bounds = InspectedBounds{X: cx - r, Y: cy - r, W: r * 2, H: r * 2}
	}

	var props []InspectedProp
	addNumProp := func(name string, inline *AnimNumber, def float64) {
		hasTrack := hasTrackFor(tracks, node.ID, name)
		animated := hasTrack || (inline != nil && (inline.Spring != nil || len(inline.Keyframes) > 0))
		src := "default"
		if hasTrack || animated {
			src = "timeline"
		} else if inline != nil {
			src = "set"
		}
		if !allProps && src == "default" {
			return
		}
		v := resolveProp(tracks, node.ID, name, inline, t, def)
		props = append(props, InspectedProp{
			Name:     name,
			Value:    formatInspectNum(v),
			Source:   src,
			Animated: animated,
		})
	}
	addNumProp("x", node.X, 0)
	addNumProp("y", node.Y, 0)
	addNumProp("opacity", node.Opacity, 1)
	addNumProp("scale", node.Scale, 1)
	addNumProp("rotation", node.Rotation, 0)
	if node.Width != nil || allProps {
		props = append(props, InspectedProp{Name: "width", Value: formatInspectNum(mw), Source: propSource(node.Width != nil)})
	}
	if node.Height != nil || allProps {
		props = append(props, InspectedProp{Name: "height", Value: formatInspectNum(mh), Source: propSource(node.Height != nil)})
	}
	if node.Text != "" {
		props = append(props, InspectedProp{Name: "text", Value: node.Text, Source: "set"})
	}
	if node.Label != "" {
		props = append(props, InspectedProp{Name: "label", Value: node.Label, Source: "set"})
	}

	kind := node.Kind
	if kind == "" {
		kind = "node"
	}
	*out = append(*out, InspectedNode{
		Index:    len(*out),
		ID:       node.ID,
		ParentID: parentID,
		Depth:    depth,
		Kind:     kind,
		Bounds:   bounds,
		Opacity:  op,
		Props:    props,
	})

	nextParent := node.ID
	if nextParent == "" {
		nextParent = fmt.Sprintf("%s#%d", kind, len(*out)-1)
	}
	if kind == "layout" {
		cw, ch := availW, availH
		if node.Width != nil {
			cw = *node.Width
		}
		if node.Height != nil {
			ch = *node.Height
		}
		boxes := ComputeFlexChildren(node, cw, ch, tracks, t)
		for i := range node.Children {
			b := boxes[i]
			sz := [2]float64{b.W, b.H}
			inspectWalk(&node.Children[i], tracks, t, nextParent, depth+1, b.W, b.H, tx+b.X, ty+b.Y, &sz, allProps, out)
		}
		return
	}
	for i := range node.Children {
		inspectWalk(&node.Children[i], tracks, t, nextParent, depth+1, mw, mh, tx, ty, nil, allProps, out)
	}
}

func hasTrackFor(tracks []DollyTrack, id, prop string) bool {
	if id == "" {
		return false
	}
	for i := range tracks {
		if tracks[i].Target == id && tracks[i].Property == prop {
			return true
		}
	}
	return false
}

func propSource(isSet bool) string {
	if isSet {
		return "set"
	}
	return "default"
}

func formatInspectNum(x float64) string {
	if !isFinite(x) {
		return "null"
	}
	if x == math.Trunc(x) && math.Abs(x) < 1e15 {
		return fmt.Sprintf("%d", int64(x))
	}
	return fmt.Sprintf("%g", x)
}

// HitTestScene returns the top-most visible non-container node containing canvas point (px, py).
func HitTestScene(spec *DollySceneSpec, tSecs, px, py float64) *InspectedNode {
	nodes := InspectScene(spec, tSecs, false)
	for _, n := range slices.Backward(nodes) {
		if n.Opacity <= 0.001 || n.Bounds.W <= 0 || n.Bounds.H <= 0 {
			continue
		}
		if (n.Kind == "node" || n.Kind == "group") && n.ID == "" {
			continue
		}
		if n.Bounds.Contains(px, py) {
			return &n
		}
	}
	return nil
}

// ApplyPropertyOverride resolves "<nodeId>.<prop>" and overrides that numeric property in-place.
func ApplyPropertyOverride(spec *DollySceneSpec, keyPath string, val float64) error {
	if spec == nil {
		return &DollyError{Kind: "override", Message: "nil scene spec"}
	}
	nodeID, prop, ok := strings.Cut(strings.TrimSpace(keyPath), ".")
	if !ok || nodeID == "" || prop == "" {
		return &DollyError{Kind: "override", Message: fmt.Sprintf("invalid override key %q (expected <nodeId>.<prop>)", keyPath)}
	}
	target := findNodeByID(&spec.Root, nodeID)
	if target == nil {
		return &DollyError{Kind: "override", Message: fmt.Sprintf("no node with id %q", nodeID)}
	}
	switch prop {
	case "x":
		target.X = StaticNum(val)
	case "y":
		target.Y = StaticNum(val)
	case "width":
		target.Width = new(val)
	case "height":
		target.Height = new(val)
	case "scale":
		target.Scale = StaticNum(val)
	case "scaleX":
		target.ScaleX = StaticNum(val)
	case "scaleY":
		target.ScaleY = StaticNum(val)
	case "rotation":
		target.Rotation = StaticNum(val)
	case "opacity":
		target.Opacity = StaticNum(val)
	case "radius", "r":
		target.Radius = StaticNum(val)
	case "fontSize":
		target.FontSize = StaticNum(val)
	case "strokeWidth":
		target.StrokeWidth = StaticNum(val)
	default:
		return &DollyError{Kind: "override", Message: fmt.Sprintf("node %q (%s) has no numeric property %q", nodeID, target.Kind, prop)}
	}
	return nil
}

func findNodeByID(node *DollyNode, id string) *DollyNode {
	if node == nil {
		return nil
	}
	if node.ID == id {
		return node
	}
	for i := range node.Children {
		if found := findNodeByID(&node.Children[i], id); found != nil {
			return found
		}
	}
	return nil
}
