package dolly

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
)

// PatchKind classifies an incremental structural mutation between two DollySceneSpecs.
type PatchKind string

const (
	PatchRootProp        PatchKind = "rootProp"
	PatchNodeAdded       PatchKind = "nodeAdded"
	PatchNodeRemoved     PatchKind = "nodeRemoved"
	PatchNodeUpdated     PatchKind = "nodeUpdated"
	PatchTrackChanged    PatchKind = "trackChanged"
	PatchGradientChanged PatchKind = "gradientChanged"
)

// Patch describes one minimal incremental change between two Dolly scene documents.
type Patch struct {
	Kind     PatchKind `json:"kind"`
	NodeID   string    `json:"nodeId,omitempty"`
	Path     string    `json:"path"`
	Property string    `json:"property,omitempty"`
	OldValue string    `json:"oldValue,omitempty"`
	NewValue string    `json:"newValue,omitempty"`
}

// DiffDocuments computes minimal incremental patches from prev to next so GPU/frame
// pipelines can re-render only when visual state actually changed.
func DiffDocuments(prev, next *DollySceneSpec) []Patch {
	if prev == nil && next == nil {
		return nil
	}
	var patches []Patch
	if prev == nil {
		return []Patch{{Kind: PatchNodeAdded, NodeID: next.Root.ID, Path: "root", NewValue: next.Root.Kind}}
	}
	if next == nil {
		return []Patch{{Kind: PatchNodeRemoved, NodeID: prev.Root.ID, Path: "root", OldValue: prev.Root.Kind}}
	}

	compareFloatPtr := func(prop string, a, b *float64) {
		av := "nil"
		bv := "nil"
		if a != nil {
			av = fmt.Sprintf("%g", *a)
		}
		if b != nil {
			bv = fmt.Sprintf("%g", *b)
		}
		if av != bv {
			patches = append(patches, Patch{Kind: PatchRootProp, Path: prop, Property: prop, OldValue: av, NewValue: bv})
		}
	}
	compareFloatPtr("width", prev.Width, next.Width)
	compareFloatPtr("height", prev.Height, next.Height)
	compareFloatPtr("fps", prev.FPS, next.FPS)
	compareFloatPtr("duration", prev.Duration, next.Duration)
	if prev.Background != next.Background {
		patches = append(patches, Patch{
			Kind:     PatchRootProp,
			Path:     "background",
			Property: "background",
			OldValue: prev.Background,
			NewValue: next.Background,
		})
	}
	if !jsonEqual(prev.Camera, next.Camera) {
		patches = append(patches, Patch{Kind: PatchRootProp, Path: "camera", Property: "camera"})
	}
	if !jsonEqual(prev.PostFX, next.PostFX) {
		patches = append(patches, Patch{Kind: PatchRootProp, Path: "postFx", Property: "postFx"})
	}

	diffNode(&prev.Root, &next.Root, "root", &patches)

	if !jsonEqual(prev.Tracks, next.Tracks) {
		patches = append(patches, Patch{
			Kind:     PatchTrackChanged,
			Path:     "tracks",
			OldValue: fmt.Sprintf("%d", len(prev.Tracks)),
			NewValue: fmt.Sprintf("%d", len(next.Tracks)),
		})
	}
	if !jsonEqual(prev.Gradients, next.Gradients) {
		patches = append(patches, Patch{
			Kind:     PatchGradientChanged,
			Path:     "gradients",
			OldValue: fmt.Sprintf("%d", len(prev.Gradients)),
			NewValue: fmt.Sprintf("%d", len(next.Gradients)),
		})
	}
	return patches
}

func diffNode(a, b *DollyNode, path string, out *[]Patch) {
	if a.Kind != b.Kind || a.ID != b.ID {
		*out = append(*out, Patch{
			Kind:     PatchNodeUpdated,
			NodeID:   b.ID,
			Path:     path,
			Property: "kind",
			OldValue: a.Kind + "#" + a.ID,
			NewValue: b.Kind + "#" + b.ID,
		})
	}
	if a.Text != b.Text {
		*out = append(*out, Patch{Kind: PatchNodeUpdated, NodeID: b.ID, Path: path, Property: "text", OldValue: a.Text, NewValue: b.Text})
	}
	if a.Label != b.Label {
		*out = append(*out, Patch{Kind: PatchNodeUpdated, NodeID: b.ID, Path: path, Property: "label", OldValue: a.Label, NewValue: b.Label})
	}
	if a.D != b.D {
		*out = append(*out, Patch{Kind: PatchNodeUpdated, NodeID: b.ID, Path: path, Property: "d", OldValue: a.D, NewValue: b.D})
	}
	if !jsonEqual(a.X, b.X) || !jsonEqual(a.Y, b.Y) || !jsonEqual(a.Width, b.Width) || !jsonEqual(a.Height, b.Height) ||
		!jsonEqual(a.Radius, b.Radius) || !jsonEqual(a.R, b.R) || !jsonEqual(a.Scale, b.Scale) || !jsonEqual(a.Rotation, b.Rotation) {
		*out = append(*out, Patch{Kind: PatchNodeUpdated, NodeID: b.ID, Path: path, Property: "geometry"})
	}
	if !jsonEqual(a.Fill, b.Fill) || !jsonEqual(a.Stroke, b.Stroke) || !jsonEqual(a.Opacity, b.Opacity) || !jsonEqual(a.Shadows, b.Shadows) {
		*out = append(*out, Patch{Kind: PatchNodeUpdated, NodeID: b.ID, Path: path, Property: "style"})
	}

	minKids := min(len(a.Children), len(b.Children))
	for i := range minKids {
		diffNode(&a.Children[i], &b.Children[i], fmt.Sprintf("%s.children[%d]", path, i), out)
	}
	for i := minKids; i < len(b.Children); i++ {
		*out = append(*out, Patch{
			Kind:     PatchNodeAdded,
			NodeID:   b.Children[i].ID,
			Path:     fmt.Sprintf("%s.children[%d]", path, i),
			NewValue: b.Children[i].Kind,
		})
	}
	for i := minKids; i < len(a.Children); i++ {
		*out = append(*out, Patch{
			Kind:     PatchNodeRemoved,
			NodeID:   a.Children[i].ID,
			Path:     fmt.Sprintf("%s.children[%d]", path, i),
			OldValue: a.Children[i].Kind,
		})
	}
}

func jsonEqual(a, b any) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return string(ab) == string(bb)
}

// --- Pixel RGBA Diff (exact port of v/dolly/src/core/diff.rs) ---

// DiffRect is a bounding box of a connected changed pixel region.
type DiffRect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// DiffOutcome summarizes pixel-level RGBA diff metrics, connected regions, and a visual heatmap.
type DiffOutcome struct {
	Differing     int        `json:"differing"`
	MaxDifference int        `json:"maxDifference"`
	RMSE          float64    `json:"rmse"`
	PSNR          float64    `json:"psnr"`
	Regions       []DiffRect `json:"regions"`
	TotalRegions  int        `json:"totalRegions"`
	Heat          []byte     `json:"-"`
}

// DiffRGBA compares two tightly packed width*height*4 RGBA8 buffers.
func DiffRGBA(a, b []byte, width, height, threshold int) (*DiffOutcome, bool) {
	if width < 0 || height < 0 {
		return nil, false
	}
	expectedLen := width * height * 4
	if len(a) < expectedLen || len(b) < expectedLen {
		return nil, false
	}
	const cell = 16
	gw := (width + cell - 1) / cell
	gh := (height + cell - 1) / cell
	changed := make([]bool, gw*gh)
	heat := make([]byte, expectedLen)
	for i := range heat {
		heat[i] = 255
	}

	differing := 0
	maxDiff := 0
	squares := 0.0

	for y := range height {
		for x := range width {
			i := (y*width + x) * 4
			d := 0
			for c := range 3 {
				v := int(a[i+c]) - int(b[i+c])
				if v < 0 {
					v = -v
				}
				if v > d {
					d = v
				}
				squares += float64(v * v)
			}
			alphaD := int(a[i+3]) - int(b[i+3])
			if alphaD < 0 {
				alphaD = -alphaD
			}
			if alphaD > d {
				d = alphaD
			}

			luma := (int(a[i])*3 + int(a[i+1])*6 + int(a[i+2])) / 10
			grey := byte(170 + luma*85/255)
			if d > threshold {
				differing++
				if d > maxDiff {
					maxDiff = d
				}
				changed[(y/cell)*gw+x/cell] = true
				s := min(255, 80+d*2)
				heat[i] = 255
				heat[i+1] = byte(255 - s)
				heat[i+2] = byte(255 - s)
			} else {
				heat[i] = grey
				heat[i+1] = grey
				heat[i+2] = grey
			}
		}
	}

	channelSamples := width * height * 3
	mse := 0.0
	if channelSamples > 0 {
		mse = squares / float64(channelSamples)
	}
	rmse := math.Sqrt(mse)
	psnr := math.Inf(1)
	if mse > 0 {
		psnr = 10.0 * math.Log10(255.0*255.0/mse)
	}

	seen := make([]bool, gw*gh)
	var boxes []DiffRect
	stack := make([]int, 0, 32)
	for start := range gw * gh {
		if !changed[start] || seen[start] {
			continue
		}
		stack = append(stack[:0], start)
		seen[start] = true
		x0, y0, x1, y1 := gw, gh, 0, 0
		for len(stack) > 0 {
			k := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			cx, cy := k%gw, k/gw
			x0 = min(x0, cx)
			y0 = min(y0, cy)
			x1 = max(x1, cx)
			y1 = max(y1, cy)
			neighbors := [4][3]int{
				{cx - 1, cy, boolToInt(cx > 0)},
				{cx + 1, cy, boolToInt(cx+1 < gw)},
				{cx, cy - 1, boolToInt(cy > 0)},
				{cx, cy + 1, boolToInt(cy+1 < gh)},
			}
			for _, nb := range neighbors {
				if nb[2] == 1 {
					idx := nb[1]*gw + nb[0]
					if changed[idx] && !seen[idx] {
						seen[idx] = true
						stack = append(stack, idx)
					}
				}
			}
		}
		boxes = append(boxes, DiffRect{
			X:      x0 * cell,
			Y:      y0 * cell,
			Width:  min(width, (x1+1)*cell) - x0*cell,
			Height: min(height, (y1+1)*cell) - y0*cell,
		})
	}

	totalRegions := len(boxes)
	sort.Slice(boxes, func(i, j int) bool {
		return boxes[i].Width*boxes[i].Height > boxes[j].Width*boxes[j].Height
	})
	if len(boxes) > 12 {
		boxes = boxes[:12]
	}
	for _, r := range boxes {
		outlineHeatRect(heat, width, height, r)
	}
	return &DiffOutcome{
		Differing:     differing,
		MaxDifference: maxDiff,
		RMSE:          rmse,
		PSNR:          psnr,
		Regions:       boxes,
		TotalRegions:  totalRegions,
		Heat:          heat,
	}, true
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func outlineHeatRect(heat []byte, width, height int, r DiffRect) {
	xEnd := r.X + r.Width
	yEnd := r.Y + r.Height
	for y := r.Y; y < yEnd; y++ {
		for x := r.X; x < xEnd; x++ {
			edge := x-r.X < 2 || xEnd-x <= 2 || y-r.Y < 2 || yEnd-y <= 2
			if !edge || x >= width || y >= height {
				continue
			}
			i := (y*width + x) * 4
			heat[i] = 40
			heat[i+1] = 110
			heat[i+2] = 255
		}
	}
}
