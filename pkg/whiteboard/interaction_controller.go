package whiteboard

import "fmt"

// WhiteboardController is the headless interaction, history, camera, and animation state machine.
type WhiteboardController struct {
	Doc               BoardDoc
	Spatial           SpatialIndex
	Lookup            map[ElementID]Rect2
	Camera            Camera
	ViewportW         float64
	ViewportH         float64
	Tool              Tool
	Mode              InteractionMode
	Selection         []ElementID
	Hovered           *ElementID
	ActiveGuides      []SnapGuide
	SnapConfig        SnapConfig
	History           UndoHistory
	Clipboard         []ElementRecord
	ActiveFill        WbFill
	ActiveInkColor    string
	ActiveStrokeWidth float32
	FollowActor       *string
	PresencePoses     map[string]AnimatedPresencePose
	presenceGlides    map[string]presenceGlide
	ElementAppear     map[ElementID]ElementAppearState
	SmoothAnimations  bool
	SketchMode        bool
	cameraTarget      *Camera
	nextIDSeq         uint64
	gestureSeq        uint64
	userMovedCamera   bool
}

// NewWhiteboardController initializes a controller for doc.
func NewWhiteboardController(doc BoardDoc) *WhiteboardController {
	lookup := doc.RectLookup()
	spatial := BuildSpatialIndex(&doc)
	poses := make(map[string]AnimatedPresencePose, len(doc.Presences))
	for i := range doc.Presences {
		p := &doc.Presences[i]
		poses[p.ID] = AnimatedPresencePoseFromPresence(p)
	}
	return &WhiteboardController{
		Doc:               doc,
		Spatial:           spatial,
		Lookup:            lookup,
		Camera:            DefaultCamera(),
		ViewportW:         1100.0,
		ViewportH:         720.0,
		Tool:              SelectTool(),
		Mode:              InteractionMode{Kind: ModeIdle},
		SnapConfig:        DefaultSnapConfig(),
		History:           DefaultUndoHistory(),
		ActiveFill:        FillSun,
		ActiveInkColor:    "#a83a2c",
		ActiveStrokeWidth: 3.0,
		PresencePoses:     poses,
		presenceGlides:    make(map[string]presenceGlide),
		ElementAppear:     make(map[ElementID]ElementAppearState),
		nextIDSeq:         1,
		gestureSeq:        1,
	}
}

// MarkUserMovedCamera records that the user manually adjusted the camera so remote deltas won't auto-refit.
func (c *WhiteboardController) MarkUserMovedCamera() {
	c.userMovedCamera = true
}

// RebuildIndex refreshes Lookup and Spatial from c.Doc.
func (c *WhiteboardController) RebuildIndex() {
	c.Lookup = c.Doc.RectLookup()
	c.Spatial = BuildSpatialIndex(&c.Doc)
}

// SetTool switches the active tool and resets any in-flight gesture.
func (c *WhiteboardController) SetTool(tool Tool) []ControllerEffect {
	c.Mode = InteractionMode{Kind: ModeIdle}
	c.ActiveGuides = nil
	c.Tool = tool
	return []ControllerEffect{{Kind: EffectToolChanged, Tool: tool}}
}

func (c *WhiteboardController) pruneEphemeralRefs(effects *[]ControllerEffect) {
	existing := make(map[ElementID]struct{}, len(c.Doc.Elements))
	for i := range c.Doc.Elements {
		existing[c.Doc.Elements[i].ID] = struct{}{}
	}
	prevLen := len(c.Selection)
	kept := c.Selection[:0]
	for _, id := range c.Selection {
		if _, ok := existing[id]; ok {
			kept = append(kept, id)
		}
	}
	c.Selection = kept
	if len(c.Selection) != prevLen {
		*effects = append(*effects, ControllerEffect{
			Kind:      EffectSelectionChanged,
			Selection: append([]ElementID(nil), c.Selection...),
		})
	}
	if c.Hovered != nil {
		if _, ok := existing[*c.Hovered]; !ok {
			c.Hovered = nil
		}
	}
}

// HitTestScreen runs read-only hit testing at screenPos (for hover cursor feedback).
func (c *WhiteboardController) HitTestScreen(screenPos Point2) HitTarget {
	worldPt := c.Camera.ScreenToWorld(screenPos)
	return HitTest(&c.Doc, c.Lookup, c.Selection, c.Hovered, worldPt, c.hitCfg())
}

// SelectionBBox computes the combined bounding box of ids.
func (c *WhiteboardController) SelectionBBox(ids []ElementID) (Rect2, bool) {
	found := false
	var acc Rect2
	for _, id := range ids {
		r, ok := c.Lookup[id]
		if !ok {
			continue
		}
		if !found {
			acc = r
			found = true
		} else {
			acc = acc.Union(r)
		}
	}
	return acc, found
}

func (c *WhiteboardController) freshID(prefix string) ElementID {
	for {
		cand := ElementID(fmt.Sprintf("%s-%d", prefix, c.nextIDSeq))
		c.nextIDSeq++
		if c.Doc.Element(cand) == nil {
			return cand
		}
	}
}

func (c *WhiteboardController) nextCoalesceKey(kind string) string {
	k := fmt.Sprintf("%s-%d", kind, c.gestureSeq)
	c.gestureSeq++
	return k
}

func (c *WhiteboardController) hitCfg() HitConfig {
	cfg := DefaultHitConfig()
	cfg.Zoom = c.Camera.Zoom
	cfg.ShowPorts = c.Tool.Kind == ToolSelect || c.Tool.Kind == ToolArrow
	return cfg
}
